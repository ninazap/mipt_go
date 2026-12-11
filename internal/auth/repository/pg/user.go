// Package pg - реализация repository.UserRepository поверх PostgreSQL.
//
// Таблица users и уникальность email описаны миграцией
// migrations/00003_create_users.sql; миграции применяются отдельным шагом
// (goose), репозиторий только читает и пишет данные.
package pg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ninazap/mipt_go/internal/auth/domain"
	"github.com/ninazap/mipt_go/internal/auth/repository"
)

// uniqueViolationCode - код ошибки PostgreSQL при нарушении уникальности.
const uniqueViolationCode = "23505"

// UserRepository - реализация repository.UserRepository поверх PostgreSQL.
type UserRepository struct {
	db *sql.DB
}

// UserRepository реализует контракт хранения пользователей.
var _ repository.UserRepository = (*UserRepository)(nil)

// NewUserRepository создаёт репозиторий пользователей.
func NewUserRepository(database *sql.DB) *UserRepository {
	return &UserRepository{db: database}
}

// Create вставляет пользователя и возвращает его с ID и CreatedAt,
// сгенерированными базой. Нарушение уникальности email превращается
// в domain.ErrEmailAlreadyExists.
func (r *UserRepository) Create(ctx context.Context, user domain.User) (domain.User, error) {
	const query = `
		INSERT INTO users (email, password_hash)
		VALUES ($1, $2)
		RETURNING id, email, password_hash, created_at
	`
	created := user
	err := r.db.QueryRowContext(ctx, query, user.Email, user.PasswordHash).
		Scan(&created.ID, &created.Email, &created.PasswordHash, &created.CreatedAt)
	if err != nil {
		return domain.User{}, mapCreateError(err)
	}
	return created, nil
}

// GetByEmail возвращает пользователя по email или repository.ErrUserNotFound.
// Email в базе хранится в нижнем регистре: нормализацию выполняет сервис.
func (r *UserRepository) GetByEmail(ctx context.Context, email string) (domain.User, error) {
	const query = `
		SELECT id, email, password_hash, created_at
		FROM users
		WHERE email = $1
	`
	var user domain.User
	err := r.db.QueryRowContext(ctx, query, email).
		Scan(&user.ID, &user.Email, &user.PasswordHash, &user.CreatedAt)
	if err != nil {
		return domain.User{}, mapGetError(err)
	}
	return user, nil
}

// mapCreateError переводит нарушение уникальности email в доменную ошибку,
// а остальные ошибки вставки оставляет внутренними для сервиса.
func mapCreateError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolationCode {
		return domain.ErrEmailAlreadyExists
	}
	return fmt.Errorf("failed to create user: %w", err)
}

// mapGetError переводит отсутствие строки в repository.ErrUserNotFound,
// а остальные ошибки чтения оставляет внутренними для сервиса.
func mapGetError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return repository.ErrUserNotFound
	}
	return fmt.Errorf("failed to get user by email: %w", err)
}
