// Package config читает конфигурацию сервисов из переменных окружения.
//
// Секреты (JWT_SECRET, пароли) и параметры подключения не хранятся в коде:
// они задаются через env и docker-compose (.env).
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

const (
	defaultHTTPAddr       = ":8080"
	defaultLedgerGRPCAddr = "localhost:50051"
	defaultAuthGRPCAddr   = "localhost:50052"
	defaultGRPCListen     = ":50051"
	defaultAuthListen     = ":50052"
	defaultRedisAddr      = "localhost:6379"
	defaultRedisTimeout   = 200 * time.Millisecond
	defaultMetricsAddr    = ":9090"
	defaultReportTTL      = 30 * time.Second
	defaultJWTTTL         = 24 * time.Hour
	defaultCSVMaxBytes    = 5 << 20 // 5 MiB
	defaultCSVWorkers     = 4
	defaultBcryptCost     = 10
)

// Gateway - конфигурация HTTP-Gateway.
type Gateway struct {
	HTTPAddr       string
	LedgerGRPCAddr string
	AuthGRPCAddr   string
	JWTSecret      string
	JWTTTL         time.Duration
}

// Ledger - конфигурация бизнес-сервиса Ledger.
type Ledger struct {
	GRPCListenAddr string
	DatabaseURL    string
	RedisAddr      string
	RedisDB        int
	RedisPassword  string
	RedisTimeout   time.Duration
	MetricsAddr    string
	ReportCacheTTL time.Duration
	CSVMaxBytes    int64
	CSVWorkers     int
}

// Auth - конфигурация сервиса аутентификации.
type Auth struct {
	GRPCListenAddr string
	DatabaseURL    string
	JWTSecret      string
	JWTTTL         time.Duration
	BcryptCost     int
}

// LoadGateway собирает конфигурацию Gateway и проверяет обязательные параметры.
func LoadGateway() (Gateway, error) {
	ttl, err := durationEnv("JWT_TTL", defaultJWTTTL)
	if err != nil {
		return Gateway{}, err
	}
	secret, err := requiredEnv("JWT_SECRET")
	if err != nil {
		return Gateway{}, err
	}
	return Gateway{
		HTTPAddr:       getEnv("HTTP_ADDR", defaultHTTPAddr),
		LedgerGRPCAddr: getEnv("LEDGER_GRPC_ADDR", defaultLedgerGRPCAddr),
		AuthGRPCAddr:   getEnv("AUTH_GRPC_ADDR", defaultAuthGRPCAddr),
		JWTSecret:      secret,
		JWTTTL:         ttl,
	}, nil
}

// LoadLedger собирает конфигурацию Ledger.
func LoadLedger() (Ledger, error) {
	ttl, err := durationEnv("REPORT_CACHE_TTL", defaultReportTTL)
	if err != nil {
		return Ledger{}, err
	}
	redisTimeout, err := durationEnv("REDIS_TIMEOUT", defaultRedisTimeout)
	if err != nil {
		return Ledger{}, err
	}
	maxBytes, err := int64Env("CSV_MAX_BYTES", defaultCSVMaxBytes)
	if err != nil {
		return Ledger{}, err
	}
	workers, err := intEnv("CSV_WORKERS", defaultCSVWorkers)
	if err != nil {
		return Ledger{}, err
	}
	if workers <= 0 {
		return Ledger{}, fmt.Errorf("CSV_WORKERS must be positive")
	}
	return Ledger{
		GRPCListenAddr: getEnv("LEDGER_GRPC_LISTEN", defaultGRPCListen),
		DatabaseURL:    databaseURL(),
		RedisAddr:      getEnv("REDIS_ADDR", defaultRedisAddr),
		RedisDB:        intEnvOrZero("REDIS_DB"),
		RedisPassword:  os.Getenv("REDIS_PASSWORD"),
		RedisTimeout:   redisTimeout,
		MetricsAddr:    getEnv("METRICS_ADDR", defaultMetricsAddr),
		ReportCacheTTL: ttl,
		CSVMaxBytes:    maxBytes,
		CSVWorkers:     workers,
	}, nil
}

// LoadAuth собирает конфигурацию сервиса аутентификации.
func LoadAuth() (Auth, error) {
	ttl, err := durationEnv("JWT_TTL", defaultJWTTTL)
	if err != nil {
		return Auth{}, err
	}
	secret, err := requiredEnv("JWT_SECRET")
	if err != nil {
		return Auth{}, err
	}
	bcryptCost, err := intEnv("BCRYPT_COST", defaultBcryptCost)
	if err != nil {
		return Auth{}, err
	}
	return Auth{
		GRPCListenAddr: getEnv("AUTH_GRPC_LISTEN", defaultAuthListen),
		DatabaseURL:    databaseURL(),
		JWTSecret:      secret,
		JWTTTL:         ttl,
		BcryptCost:     bcryptCost,
	}, nil
}

// databaseURL отдаёт DATABASE_URL, если он задан, иначе собирает DSN из DB_*.
func databaseURL() string {
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		return dsn
	}
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s",
		getEnv("DB_USER", "postgres"),
		getEnv("DB_PASS", "postgres"),
		getEnv("DB_HOST", "localhost"),
		getEnv("DB_PORT", "5432"),
		getEnv("DB_NAME", "cashapp"),
		getEnv("DB_SSLMODE", "disable"),
	)
}

func requiredEnv(key string) (string, error) {
	value := os.Getenv(key)
	if value == "" {
		return "", fmt.Errorf("%s is required", key)
	}
	return value, nil
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func intEnv(key string, defaultValue int) (int, error) {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", key, err)
	}
	return parsed, nil
}

func intEnvOrZero(key string) int {
	parsed, err := intEnv(key, 0)
	if err != nil {
		return 0
	}
	return parsed
}

func int64Env(key string, defaultValue int64) (int64, error) {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue, nil
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", key, err)
	}
	return parsed, nil
}

func durationEnv(key string, defaultValue time.Duration) (time.Duration, error) {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s must be a duration (например, 30s, 5m): %w", key, err)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("%s must be positive", key)
	}
	return parsed, nil
}
