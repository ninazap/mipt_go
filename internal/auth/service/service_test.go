package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/ninazap/mipt_go/internal/auth/domain"
	"github.com/ninazap/mipt_go/internal/auth/repository"
	"github.com/ninazap/mipt_go/internal/auth/service"
	"github.com/ninazap/mipt_go/internal/token"
)

const (
	testJWTSecret = "test-secret"
	testJWTTTL    = time.Hour
)

// fakeUserRepository - in-memory реализация repository.UserRepository.
// Хранит пароль в том виде, в каком его передал сервис, то есть хеш bcrypt.
type fakeUserRepository struct {
	users       map[string]domain.User
	nextID      int64
	createErr   error
	getErr      error
	createCalls int
	getCalls    int
}

func newFakeUserRepository() *fakeUserRepository {
	return &fakeUserRepository{users: make(map[string]domain.User)}
}

func (r *fakeUserRepository) Create(_ context.Context, user domain.User) (domain.User, error) {
	r.createCalls++
	if r.createErr != nil {
		return domain.User{}, r.createErr
	}
	if _, exists := r.users[user.Email]; exists {
		return domain.User{}, domain.ErrEmailAlreadyExists
	}
	r.nextID++
	user.ID = r.nextID
	user.CreatedAt = time.Now().UTC()
	r.users[user.Email] = user
	return user, nil
}

func (r *fakeUserRepository) GetByEmail(_ context.Context, email string) (domain.User, error) {
	r.getCalls++
	if r.getErr != nil {
		return domain.User{}, r.getErr
	}
	user, ok := r.users[email]
	if !ok {
		return domain.User{}, repository.ErrUserNotFound
	}
	return user, nil
}

// testService собирает сервис с фейковым репозиторием и настоящим
// провайдером токенов: JWT-раунд-трип проверяется без подмены подписи.
type testService struct {
	service service.Service
	repo    *fakeUserRepository
	tokens  *token.Provider
}

func newTestService(t *testing.T) *testService {
	t.Helper()

	provider, err := token.NewProvider(testJWTSecret, testJWTTTL)
	if err != nil {
		t.Fatalf("token.NewProvider: %v", err)
	}
	repo := newFakeUserRepository()
	return &testService{
		service: service.New(repo, provider, bcrypt.MinCost),
		repo:    repo,
		tokens:  provider,
	}
}

func TestRegisterSuccess(t *testing.T) {
	ts := newTestService(t)
	ctx := context.Background()

	user, err := ts.service.Register(ctx, "  User@Example.COM  ", "secret123")
	if err != nil {
		t.Fatalf("Register вернул ошибку: %v", err)
	}
	if user.ID <= 0 {
		t.Errorf("ID = %d, ожидали положительный идентификатор", user.ID)
	}
	if user.Email != "user@example.com" {
		t.Errorf("Email = %q, ожидали нормализованный %q", user.Email, "user@example.com")
	}
	if user.CreatedAt.IsZero() {
		t.Error("CreatedAt не заполнен")
	}
	if user.PasswordHash == "" || user.PasswordHash == "secret123" {
		t.Error("пароль сохранён не в виде bcrypt-хеша")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte("secret123")); err != nil {
		t.Errorf("bcrypt-хеш не соответствует паролю: %v", err)
	}

	stored, err := ts.repo.GetByEmail(ctx, "user@example.com")
	if err != nil {
		t.Fatalf("пользователь не сохранён в репозитории: %v", err)
	}
	if stored.Email != "user@example.com" {
		t.Errorf("email в репозитории = %q, ожидали %q", stored.Email, "user@example.com")
	}
}

func TestRegisterDuplicateEmail(t *testing.T) {
	ts := newTestService(t)
	ctx := context.Background()

	if _, err := ts.service.Register(ctx, "user@example.com", "secret123"); err != nil {
		t.Fatalf("первая регистрация: %v", err)
	}
	_, err := ts.service.Register(ctx, "USER@Example.COM", "secret456")
	if !errors.Is(err, domain.ErrEmailAlreadyExists) {
		t.Fatalf("ожидали domain.ErrEmailAlreadyExists, получили %v", err)
	}
}

func TestRegisterValidation(t *testing.T) {
	tests := []struct {
		name        string
		email       string
		password    string
		wantMessage string
	}{
		{"пустой email", "", "secret123", "email is invalid"},
		{"email без собаки", "usermail.com", "secret123", "email is invalid"},
		{"email составной формы", "User <user@example.com>", "secret123", "email is invalid"},
		{"короткий пароль", "user@example.com", "1234567", "password must be at least 8 characters"},
		{"пустой пароль", "user@example.com", "", "password must be at least 8 characters"},
		{"слишком длинный пароль", "user@example.com", strings.Repeat("a", 73), "password must be at most 72 bytes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts := newTestService(t)

			user, err := ts.service.Register(context.Background(), tt.email, tt.password)
			if err == nil {
				t.Fatalf("Register вернул nil-ошибку, ожидали ValidationError %q", tt.wantMessage)
			}
			if user != (domain.User{}) {
				t.Errorf("при ошибке валидации вернулся пользователь: %+v", user)
			}

			var validationErr *domain.ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("ожидали *domain.ValidationError, получили %T: %v", err, err)
			}
			if validationErr.Message != tt.wantMessage {
				t.Errorf("сообщение = %q, ожидали %q", validationErr.Message, tt.wantMessage)
			}
			if ts.repo.createCalls != 0 {
				t.Errorf("репозиторий вызван %d раз при ошибке валидации", ts.repo.createCalls)
			}
		})
	}
}

func TestRegisterRepositoryError(t *testing.T) {
	ts := newTestService(t)
	storageErr := errors.New("database is down")
	ts.repo.createErr = storageErr

	_, err := ts.service.Register(context.Background(), "user@example.com", "secret123")
	if err == nil {
		t.Fatal("Register не вернул ошибку хранилища")
	}
	if !errors.Is(err, storageErr) {
		t.Errorf("ожидали обёрнутую ошибку хранилища, получили %v", err)
	}
	if errors.Is(err, domain.ErrEmailAlreadyExists) {
		t.Errorf("ошибка хранилища ошибочно распознана как дубликат email: %v", err)
	}
}

func TestLoginSuccess(t *testing.T) {
	ts := newTestService(t)
	ctx := context.Background()

	registered, err := ts.service.Register(ctx, "user@example.com", "secret123")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	rawToken, expiresAt, err := ts.service.Login(ctx, "  USER@Example.COM ", "secret123")
	if err != nil {
		t.Fatalf("Login вернул ошибку: %v", err)
	}
	if rawToken == "" {
		t.Error("Login вернул пустой токен")
	}
	if !expiresAt.After(time.Now()) {
		t.Errorf("expiresAt = %v, ожидали время в будущем", expiresAt)
	}
	wantExpiresAt := time.Now().Add(testJWTTTL)
	if diff := expiresAt.Sub(wantExpiresAt); diff > time.Minute || diff < -time.Minute {
		t.Errorf("expiresAt = %v, ожидали примерно %v", expiresAt, wantExpiresAt)
	}
	if registered.ID <= 0 {
		t.Errorf("зарегистрированный пользователь без ID: %+v", registered)
	}
}

// TestLoginJWTClaimsRoundTrip проверяет полный цикл: Login выпускает токен,
// token.Provider.Verify читает его и возвращает user_id и email из claims.
func TestLoginJWTClaimsRoundTrip(t *testing.T) {
	ts := newTestService(t)
	ctx := context.Background()

	registered, err := ts.service.Register(ctx, "User@Example.com", "secret123")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	rawToken, expiresAt, err := ts.service.Login(ctx, "user@example.com", "secret123")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}

	claims, err := ts.tokens.Verify(rawToken)
	if err != nil {
		t.Fatalf("Verify выпущенного токена: %v", err)
	}
	if claims.UserID != registered.ID {
		t.Errorf("user_id = %d, ожидали %d", claims.UserID, registered.ID)
	}
	if claims.Email != registered.Email {
		t.Errorf("email = %q, ожидали %q", claims.Email, registered.Email)
	}
	if claims.Issuer != token.Issuer {
		t.Errorf("iss = %q, ожидали %q", claims.Issuer, token.Issuer)
	}
	if claims.ExpiresAt == nil {
		t.Fatal("в токене нет срока действия exp")
	}
	if claims.ExpiresAt.Unix() != expiresAt.Unix() {
		t.Errorf("exp в токене = %d, Login вернул %d", claims.ExpiresAt.Unix(), expiresAt.Unix())
	}
}

func TestLoginWrongPassword(t *testing.T) {
	ts := newTestService(t)
	ctx := context.Background()

	if _, err := ts.service.Register(ctx, "user@example.com", "secret123"); err != nil {
		t.Fatalf("Register: %v", err)
	}

	_, _, err := ts.service.Login(ctx, "user@example.com", "wrong-password")
	if !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("ожидали domain.ErrInvalidCredentials, получили %v", err)
	}
}

func TestLoginUnknownUser(t *testing.T) {
	ts := newTestService(t)

	_, _, err := ts.service.Login(context.Background(), "unknown@example.com", "secret123")
	if !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("ожидали domain.ErrInvalidCredentials, получили %v", err)
	}
	if ts.repo.getCalls != 1 {
		t.Errorf("GetByEmail вызван %d раз, ожидали 1", ts.repo.getCalls)
	}
}

func TestLoginEmptyCredentials(t *testing.T) {
	tests := []struct {
		name     string
		email    string
		password string
	}{
		{"пустой email", "", "secret123"},
		{"пустой пароль", "user@example.com", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts := newTestService(t)
			_, _, err := ts.service.Login(context.Background(), tt.email, tt.password)
			if !errors.Is(err, domain.ErrInvalidCredentials) {
				t.Fatalf("ожидали domain.ErrInvalidCredentials, получили %v", err)
			}
			if ts.repo.getCalls != 0 {
				t.Errorf("при пустых данных репозиторий вызван %d раз", ts.repo.getCalls)
			}
		})
	}
}

func TestLoginRepositoryError(t *testing.T) {
	ts := newTestService(t)
	storageErr := errors.New("connection reset")
	ts.repo.getErr = storageErr

	_, _, err := ts.service.Login(context.Background(), "user@example.com", "secret123")
	if !errors.Is(err, storageErr) {
		t.Errorf("ожидали обёрнутую ошибку хранилища, получили %v", err)
	}
	if errors.Is(err, domain.ErrInvalidCredentials) {
		t.Errorf("сбой хранилища ошибочно распознан как неверные данные: %v", err)
	}
}

func TestLoginCorruptedPasswordHash(t *testing.T) {
	ts := newTestService(t)
	ts.repo.users["user@example.com"] = domain.User{
		ID:           1,
		Email:        "user@example.com",
		PasswordHash: "not-a-bcrypt-hash",
		CreatedAt:    time.Now().UTC(),
	}

	_, _, err := ts.service.Login(context.Background(), "user@example.com", "secret123")
	if !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("ожидали domain.ErrInvalidCredentials, получили %v", err)
	}
}
