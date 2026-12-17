package domain

import (
	"context"
	"errors"
)

// ErrUserIDRequired - в контексте нет идентификатора пользователя.
var ErrUserIDRequired = errors.New("user_id is required")

type userIDKey struct{}

// WithUserID кладёт идентификатор пользователя в контекст запроса.
//
// Ledger получает его из gRPC-metadata x-user-id, которую выставляет Gateway
// после проверки JWT. Доменные репозитории читают user_id только из контекста,
// поэтому забыть передать владельца данных нельзя: запрос без него отклоняется.
func WithUserID(ctx context.Context, userID int64) context.Context {
	return context.WithValue(ctx, userIDKey{}, userID)
}

// UserIDFromContext возвращает идентификатор владельца данных из контекста.
func UserIDFromContext(ctx context.Context) (int64, bool) {
	userID, ok := ctx.Value(userIDKey{}).(int64)
	if !ok || userID <= 0 {
		return 0, false
	}
	return userID, true
}

// RequireUserID возвращает user_id или ErrUserIDRequired.
func RequireUserID(ctx context.Context) (int64, error) {
	userID, ok := UserIDFromContext(ctx)
	if !ok {
		return 0, ErrUserIDRequired
	}
	return userID, nil
}
