// Package repository объявляет контракт хранения пользователей сервиса Auth.
//
// Интерфейс описывает доменные операции, а не SQL: реализация может быть
// в PostgreSQL, в памяти или в другом хранилище. Конкретная реализация
// для PostgreSQL находится в подпакете pg.
package repository

import (
	"context"
	"errors"

	"github.com/ninazap/mipt_go/internal/auth/domain"
)

// ErrUserNotFound - пользователь с запрошенным email не найден.
//
// Ошибка доменная: сервис отличает её от сбоя хранилища и в Login
// превращает в domain.ErrInvalidCredentials, чтобы не раскрывать клиенту
// существование аккаунта.
var ErrUserNotFound = errors.New("user not found")

// UserRepository - контракт хранения пользователей, необходимый бизнес-логике.
type UserRepository interface {
	// Create сохраняет пользователя и возвращает его с заполненными
	// ID и CreatedAt из хранилища.
	Create(ctx context.Context, user domain.User) (domain.User, error)
	// GetByEmail возвращает пользователя по email или ErrUserNotFound.
	GetByEmail(ctx context.Context, email string) (domain.User, error)
}
