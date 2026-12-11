package grpcserver_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ninazap/mipt_go/contracts/authpb"
	"github.com/ninazap/mipt_go/internal/auth/domain"
	"github.com/ninazap/mipt_go/internal/auth/grpcserver"
	"github.com/ninazap/mipt_go/internal/auth/service"
)

// fakeAuthService - управляемая реализация service.Service для проверки
// конвертации protobuf и домен, и маппинга ошибок.
type fakeAuthService struct {
	registeredUser domain.User
	rawToken       string
	expiresAt      time.Time
	registerErr    error
	loginErr       error
}

var _ service.Service = (*fakeAuthService)(nil)

func (f *fakeAuthService) Register(_ context.Context, _, _ string) (domain.User, error) {
	if f.registerErr != nil {
		return domain.User{}, f.registerErr
	}
	return f.registeredUser, nil
}

func (f *fakeAuthService) Login(_ context.Context, _, _ string) (string, time.Time, error) {
	if f.loginErr != nil {
		return "", time.Time{}, f.loginErr
	}
	return f.rawToken, f.expiresAt, nil
}

// newTestServer создаёт сервер с логгером в буфер: тесты проверяют,
// что подробности внутренних ошибок не утекают клиенту, но попадают в лог.
func newTestServer(t *testing.T, authService service.Service) (*grpcserver.Server, *bytes.Buffer) {
	t.Helper()

	var logs bytes.Buffer
	return grpcserver.New(authService, log.New(&logs, "", 0)), &logs
}

func TestRegisterSuccess(t *testing.T) {
	srv, logs := newTestServer(t, &fakeAuthService{
		registeredUser: domain.User{ID: 42, Email: "user@example.com"},
	})

	response, err := srv.Register(context.Background(), &authpb.RegisterRequest{
		Email:    "  User@Example.com ",
		Password: "secret123",
	})
	if err != nil {
		t.Fatalf("Register вернул ошибку: %v", err)
	}
	if response.GetUserId() != 42 {
		t.Errorf("user_id = %d, ожидали 42", response.GetUserId())
	}
	if response.GetEmail() != "user@example.com" {
		t.Errorf("email = %q, ожидали %q", response.GetEmail(), "user@example.com")
	}
	if logs.Len() != 0 {
		t.Errorf("успешный вызов написал в лог: %q", logs.String())
	}
}

func TestRegisterErrorMapping(t *testing.T) {
	tests := []struct {
		name        string
		serviceErr  error
		wantCode    codes.Code
		wantMessage string
		wantInLog   string
	}{
		{
			name:        "ошибка валидации",
			serviceErr:  &domain.ValidationError{Message: "email is invalid"},
			wantCode:    codes.InvalidArgument,
			wantMessage: "email is invalid",
		},
		{
			name:        "email уже занят",
			serviceErr:  fmt.Errorf("failed to create user: %w", domain.ErrEmailAlreadyExists),
			wantCode:    codes.AlreadyExists,
			wantMessage: "email already registered",
		},
		{
			name:        "внутренняя ошибка",
			serviceErr:  errors.New("database is down"),
			wantCode:    codes.Internal,
			wantMessage: "internal server error",
			wantInLog:   "database is down",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, logs := newTestServer(t, &fakeAuthService{registerErr: tt.serviceErr})

			response, err := srv.Register(context.Background(), &authpb.RegisterRequest{
				Email:    "user@example.com",
				Password: "secret123",
			})
			if err == nil {
				t.Fatal("Register не вернул gRPC-ошибку")
			}
			if response != nil {
				t.Errorf("при ошибке вернулся ответ: %v", response)
			}
			if got := status.Code(err); got != tt.wantCode {
				t.Errorf("код = %v, ожидали %v (ошибка: %v)", got, tt.wantCode, err)
			}
			if got := status.Convert(err).Message(); got != tt.wantMessage {
				t.Errorf("сообщение = %q, ожидали %q", got, tt.wantMessage)
			}

			if tt.wantInLog == "" {
				if logs.Len() != 0 {
					t.Errorf("ожидаемая ошибка попала в лог: %q", logs.String())
				}
				return
			}
			if !strings.Contains(logs.String(), tt.wantInLog) {
				t.Errorf("в логе %q нет подробностей %q", logs.String(), tt.wantInLog)
			}
		})
	}
}

func TestLoginSuccess(t *testing.T) {
	expiresAt := time.Now().Add(time.Hour).Truncate(time.Second)
	srv, logs := newTestServer(t, &fakeAuthService{
		rawToken:  "signed-token",
		expiresAt: expiresAt,
	})

	response, err := srv.Login(context.Background(), &authpb.LoginRequest{
		Email:    "user@example.com",
		Password: "secret123",
	})
	if err != nil {
		t.Fatalf("Login вернул ошибку: %v", err)
	}
	if response.GetToken() != "signed-token" {
		t.Errorf("token = %q, ожидали %q", response.GetToken(), "signed-token")
	}
	if response.GetExpiresAtUnix() != expiresAt.Unix() {
		t.Errorf("expires_at_unix = %d, ожидали %d", response.GetExpiresAtUnix(), expiresAt.Unix())
	}
	if logs.Len() != 0 {
		t.Errorf("успешный вызов написал в лог: %q", logs.String())
	}
}

func TestLoginErrorMapping(t *testing.T) {
	tests := []struct {
		name        string
		serviceErr  error
		wantCode    codes.Code
		wantMessage string
		wantInLog   string
	}{
		{
			name:        "неверные email или пароль",
			serviceErr:  fmt.Errorf("login failed: %w", domain.ErrInvalidCredentials),
			wantCode:    codes.Unauthenticated,
			wantMessage: "invalid email or password",
		},
		{
			name:        "ошибка валидации",
			serviceErr:  &domain.ValidationError{Message: "password must be at least 8 characters"},
			wantCode:    codes.InvalidArgument,
			wantMessage: "password must be at least 8 characters",
		},
		{
			name:        "внутренняя ошибка",
			serviceErr:  errors.New("token provider is broken"),
			wantCode:    codes.Internal,
			wantMessage: "internal server error",
			wantInLog:   "token provider is broken",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, logs := newTestServer(t, &fakeAuthService{loginErr: tt.serviceErr})

			response, err := srv.Login(context.Background(), &authpb.LoginRequest{
				Email:    "user@example.com",
				Password: "secret123",
			})
			if err == nil {
				t.Fatal("Login не вернул gRPC-ошибку")
			}
			if response != nil {
				t.Errorf("при ошибке вернулся ответ: %v", response)
			}
			if got := status.Code(err); got != tt.wantCode {
				t.Errorf("код = %v, ожидали %v (ошибка: %v)", got, tt.wantCode, err)
			}
			if got := status.Convert(err).Message(); got != tt.wantMessage {
				t.Errorf("сообщение = %q, ожидали %q", got, tt.wantMessage)
			}

			if tt.wantInLog == "" {
				if logs.Len() != 0 {
					t.Errorf("ожидаемая ошибка попала в лог: %q", logs.String())
				}
				return
			}
			if !strings.Contains(logs.String(), tt.wantInLog) {
				t.Errorf("в логе %q нет подробностей %q", logs.String(), tt.wantInLog)
			}
		})
	}
}
