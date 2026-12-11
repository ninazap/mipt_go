// Package service содержит интерфейс приложения Auth и его реализацию.
//
// Сервис знает только доменные сущности, контракт хранения
// repository.UserRepository и провайдер токенов token.Provider: нормализация
// email, проверка пароля и выпуск JWT выполняются здесь, а не в gRPC-транспорте.
package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/ninazap/mipt_go/internal/auth/domain"
	"github.com/ninazap/mipt_go/internal/auth/repository"
	"github.com/ninazap/mipt_go/internal/token"
)

// Service - интерфейс приложения, который использует gRPC-транспорт.
type Service interface {
	// Register проверяет учётные данные, хеширует пароль и сохраняет пользователя.
	Register(ctx context.Context, email, password string) (domain.User, error)
	// Login проверяет пару email/пароль и выпускает JWT.
	Login(ctx context.Context, email, password string) (token string, expiresAt time.Time, err error)
}

// authService - реализация Service поверх репозитория пользователей
// и провайдера токенов.
type authService struct {
	users      repository.UserRepository
	tokens     *token.Provider
	bcryptCost int
}

var _ Service = (*authService)(nil)

// New собирает сервис аутентификации.
//
// bcryptCost задаёт стоимость хеширования пароля и берётся из конфигурации
// (BCRYPT_COST); допустимый диапазон проверяет фабрика приложения.
func New(users repository.UserRepository, tokens *token.Provider, bcryptCost int) Service {
	return &authService{
		users:      users,
		tokens:     tokens,
		bcryptCost: bcryptCost,
	}
}

// Register нормализует email, проверяет email и пароль, хеширует пароль
// и сохраняет пользователя через репозиторий.
func (s *authService) Register(ctx context.Context, email, password string) (domain.User, error) {
	normalizedEmail := domain.NormalizeEmail(email)
	if err := domain.ValidateEmail(normalizedEmail); err != nil {
		return domain.User{}, err
	}
	if err := domain.ValidatePassword(password); err != nil {
		return domain.User{}, err
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), s.bcryptCost)
	if err != nil {
		return domain.User{}, fmt.Errorf("failed to hash password: %w", err)
	}

	user, err := s.users.Create(ctx, domain.User{
		Email:        normalizedEmail,
		PasswordHash: string(passwordHash),
	})
	if err != nil {
		return domain.User{}, fmt.Errorf("failed to create user: %w", err)
	}
	return user, nil
}

// Login находит пользователя по нормализованному email, сверяет пароль
// с сохранённым bcrypt-хешем и выпускает JWT.
//
// Любая проблема с парой email/пароль даёт domain.ErrInvalidCredentials:
// клиент не должен узнать, существует ли аккаунт.
func (s *authService) Login(ctx context.Context, email, password string) (string, time.Time, error) {
	normalizedEmail := domain.NormalizeEmail(email)
	if normalizedEmail == "" || password == "" {
		return "", time.Time{}, domain.ErrInvalidCredentials
	}

	user, err := s.users.GetByEmail(ctx, normalizedEmail)
	if errors.Is(err, repository.ErrUserNotFound) {
		return "", time.Time{}, domain.ErrInvalidCredentials
	}
	if err != nil {
		return "", time.Time{}, fmt.Errorf("failed to get user: %w", err)
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return "", time.Time{}, domain.ErrInvalidCredentials
	}

	rawToken, expiresAt, err := s.tokens.Issue(user.ID, user.Email)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("failed to issue token: %w", err)
	}
	return rawToken, expiresAt, nil
}
