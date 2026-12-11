package pg

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ninazap/mipt_go/internal/auth/domain"
	"github.com/ninazap/mipt_go/internal/auth/repository"
)

func TestMapCreateError(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantErr    error
		wantInText string
	}{
		{
			name:    "нарушение уникальности email",
			err:     &pgconn.PgError{Code: uniqueViolationCode},
			wantErr: domain.ErrEmailAlreadyExists,
		},
		{
			name:    "обёрнутое нарушение уникальности email",
			err:     fmt.Errorf("insert user: %w", &pgconn.PgError{Code: uniqueViolationCode}),
			wantErr: domain.ErrEmailAlreadyExists,
		},
		{
			name:       "другая ошибка PostgreSQL",
			err:        &pgconn.PgError{Code: "23503"},
			wantInText: "failed to create user",
		},
		{
			name:       "ошибка соединения",
			err:        errors.New("connection refused"),
			wantInText: "failed to create user",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := mapCreateError(tt.err)
			if err == nil {
				t.Fatal("mapCreateError вернул nil")
			}
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ожидали %v, получили %v", tt.wantErr, err)
				}
				return
			}
			if errors.Is(err, domain.ErrEmailAlreadyExists) {
				t.Errorf("ошибка ошибочно распознана как дубликат email: %v", err)
			}
			if !strings.Contains(err.Error(), tt.wantInText) {
				t.Errorf("в тексте ошибки %q нет %q", err.Error(), tt.wantInText)
			}
			if !errors.Is(err, tt.err) {
				t.Errorf("исходная ошибка не сохранена в цепочке: %v", err)
			}
		})
	}
}

func TestMapGetError(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantErr    error
		wantInText string
	}{
		{
			name:    "строка не найдена",
			err:     sql.ErrNoRows,
			wantErr: repository.ErrUserNotFound,
		},
		{
			name:    "обёрнутая ошибка отсутствия строки",
			err:     fmt.Errorf("scan user: %w", sql.ErrNoRows),
			wantErr: repository.ErrUserNotFound,
		},
		{
			name:       "ошибка соединения",
			err:        errors.New("connection reset"),
			wantInText: "failed to get user by email",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := mapGetError(tt.err)
			if err == nil {
				t.Fatal("mapGetError вернул nil")
			}
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ожидали %v, получили %v", tt.wantErr, err)
				}
				return
			}
			if errors.Is(err, repository.ErrUserNotFound) {
				t.Errorf("ошибка ошибочно распознана как отсутствие пользователя: %v", err)
			}
			if !strings.Contains(err.Error(), tt.wantInText) {
				t.Errorf("в тексте ошибки %q нет %q", err.Error(), tt.wantInText)
			}
			if !errors.Is(err, tt.err) {
				t.Errorf("исходная ошибка не сохранена в цепочке: %v", err)
			}
		})
	}
}
