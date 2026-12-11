// Package token выпускает и проверяет JWT-токены доступа.
//
// Пакет используется сервисом Auth (выпуск токена) и Gateway (middleware
// проверки), поэтому секрет передаётся снаружи из конфигурации.
package token

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Issuer - значение поля iss в выпускаемых токенах.
const Issuer = "mipt-go-auth"

// ErrInvalidToken - токен отсутствует, повреждён, просрочен или подписан чужим ключом.
var ErrInvalidToken = errors.New("invalid token")

// Claims - полезная нагрузка токена доступа.
type Claims struct {
	UserID int64  `json:"user_id"`
	Email  string `json:"email"`
	jwt.RegisteredClaims
}

// Provider выпускает и проверяет токены с секретом и временем жизни из конфигурации.
type Provider struct {
	secret []byte
	ttl    time.Duration
}

// NewProvider создаёт провайдер токенов. Секрет обязателен.
func NewProvider(secret string, ttl time.Duration) (*Provider, error) {
	if secret == "" {
		return nil, errors.New("JWT secret must not be empty")
	}
	if ttl <= 0 {
		return nil, errors.New("JWT TTL must be positive")
	}
	return &Provider{secret: []byte(secret), ttl: ttl}, nil
}

// Issue выпускает подписанный HS256-токен для пользователя.
func (p *Provider) Issue(userID int64, email string) (string, time.Time, error) {
	now := time.Now()
	expiresAt := now.Add(p.ttl)
	claims := Claims{
		UserID: userID,
		Email:  email,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    Issuer,
			Subject:   strconv.FormatInt(userID, 10),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(p.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("failed to sign token: %w", err)
	}
	return raw, expiresAt, nil
}

// Verify проверяет подпись, срок действия и издателя токена.
func (p *Provider) Verify(raw string) (*Claims, error) {
	if raw == "" {
		return nil, ErrInvalidToken
	}
	claims := &Claims{}
	parsed, err := jwt.ParseWithClaims(raw, claims,
		func(t *jwt.Token) (any, error) {
			if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, fmt.Errorf("unexpected signing method %q", t.Method.Alg())
			}
			return p.secret, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(Issuer),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	if !parsed.Valid {
		return nil, ErrInvalidToken
	}
	return claims, nil
}
