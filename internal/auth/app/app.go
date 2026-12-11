// Package app - слой сборки зависимостей сервиса Auth.
//
// Фабрика получает конфигурацию, проверяет параметры безопасности, открывает
// подключение к базе, создаёт репозиторий и провайдер токенов и собирает
// готовый сервис. Транспорт (gRPC-сервер) не знает, как устроено хранение
// внутри.
package app

import (
	"context"
	"fmt"

	"golang.org/x/crypto/bcrypt"

	"github.com/ninazap/mipt_go/internal/auth/repository/pg"
	"github.com/ninazap/mipt_go/internal/auth/service"
	"github.com/ninazap/mipt_go/internal/config"
	"github.com/ninazap/mipt_go/internal/storage"
	"github.com/ninazap/mipt_go/internal/token"
)

// New собирает сервис Auth: проверяет параметры безопасности, открывает
// подключение к PostgreSQL, создаёт репозиторий и провайдер токенов.
// Возвращает готовый сервис, функцию закрытия ресурсов и ошибку.
//
// Миграции внутри фабрики не выполняются: их применяет отдельный шаг (goose).
func New(ctx context.Context, cfg config.Auth) (service.Service, func() error, error) {
	if err := validateSecurityConfig(cfg); err != nil {
		return nil, nil, err
	}

	tokenProvider, err := token.NewProvider(cfg.JWTSecret, cfg.JWTTTL)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create token provider: %w", err)
	}

	database, err := storage.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, err
	}

	users := pg.NewUserRepository(database)
	authService := service.New(users, tokenProvider, cfg.BcryptCost)
	return authService, database.Close, nil
}

// validateSecurityConfig проверяет параметры, от которых зависит безопасность
// учётных данных: секрет и срок жизни JWT, стоимость bcrypt.
func validateSecurityConfig(cfg config.Auth) error {
	if cfg.JWTSecret == "" {
		return fmt.Errorf("JWT_SECRET must not be empty")
	}
	if cfg.JWTTTL <= 0 {
		return fmt.Errorf("JWT_TTL must be positive")
	}
	if cfg.BcryptCost < bcrypt.MinCost || cfg.BcryptCost > bcrypt.MaxCost {
		return fmt.Errorf("BCRYPT_COST must be between %d and %d", bcrypt.MinCost, bcrypt.MaxCost)
	}
	return nil
}
