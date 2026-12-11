package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/ninazap/mipt_go/internal/auth/app"
	"github.com/ninazap/mipt_go/internal/config"
)

// validConfig возвращает конфигурацию Auth, проходящую проверку фабрики.
// DatabaseURL намеренно указывает на несуществующую базу: тесты ниже
// проверяют ошибки параметров, до подключения к PostgreSQL дело не доходит.
func validConfig() config.Auth {
	return config.Auth{
		GRPCListenAddr: ":50052",
		DatabaseURL:    "postgres://user:pass@127.0.0.1:5432/cashapp?sslmode=disable",
		JWTSecret:      "test-secret",
		JWTTTL:         time.Hour,
		BcryptCost:     bcrypt.MinCost,
	}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	tests := []struct {
		name        string
		mutate      func(*config.Auth)
		wantInError string
	}{
		{
			name:        "пустой JWT_SECRET",
			mutate:      func(cfg *config.Auth) { cfg.JWTSecret = "" },
			wantInError: "JWT_SECRET must not be empty",
		},
		{
			name:        "нулевой JWT_TTL",
			mutate:      func(cfg *config.Auth) { cfg.JWTTTL = 0 },
			wantInError: "JWT_TTL must be positive",
		},
		{
			name:        "отрицательный JWT_TTL",
			mutate:      func(cfg *config.Auth) { cfg.JWTTTL = -time.Hour },
			wantInError: "JWT_TTL must be positive",
		},
		{
			name:        "BCRYPT_COST ниже минимума",
			mutate:      func(cfg *config.Auth) { cfg.BcryptCost = bcrypt.MinCost - 1 },
			wantInError: "BCRYPT_COST must be between",
		},
		{
			name:        "BCRYPT_COST выше максимума",
			mutate:      func(cfg *config.Auth) { cfg.BcryptCost = bcrypt.MaxCost + 1 },
			wantInError: "BCRYPT_COST must be between",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validConfig()
			tt.mutate(&cfg)

			authService, closeFn, err := app.New(context.Background(), cfg)
			if err == nil {
				t.Fatal("app.New вернул nil-ошибку для некорректной конфигурации")
			}
			if authService != nil {
				t.Error("app.New вернул сервис вместе с ошибкой")
			}
			if closeFn != nil {
				t.Error("app.New вернул функцию закрытия вместе с ошибкой")
			}
			if !strings.Contains(err.Error(), tt.wantInError) {
				t.Errorf("текст ошибки %q не содержит %q", err.Error(), tt.wantInError)
			}
		})
	}
}
