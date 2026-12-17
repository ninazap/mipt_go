package api

import (
	"context"
	"log"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/metadata"

	"github.com/ninazap/mipt_go/internal/token"
)

// TokenVerifier проверяет JWT и возвращает claims.
//
// Интерфейс реализует *token.Provider, поэтому HTTP-слой не зависит
// от конкретной реализации выпуска токенов.
type TokenVerifier interface {
	Verify(raw string) (*token.Claims, error)
}

// Компиляционная проверка: token.Provider удовлетворяет TokenVerifier.
var _ TokenVerifier = (*token.Provider)(nil)

// contextKey - тип ключей контекста запроса, чтобы избежать совпадений.
type contextKey int

const (
	contextKeyUserID contextKey = iota + 1
	contextKeyEmail
)

// metadataUserIDKey - ключ gRPC-metadata с идентификатором пользователя.
const metadataUserIDKey = "x-user-id"

// UserIDFromContext возвращает идентификатор пользователя из проверенного JWT.
func UserIDFromContext(ctx context.Context) (int64, bool) {
	userID, ok := ctx.Value(contextKeyUserID).(int64)
	return userID, ok
}

// EmailFromContext возвращает email пользователя из проверенного JWT.
func EmailFromContext(ctx context.Context) (string, bool) {
	email, ok := ctx.Value(contextKeyEmail).(string)
	return email, ok
}

// ledgerContext дополняет контекст gRPC-metadata идентификатором
// пользователя. Ledger использует его как владельца бюджетов, трат и отчётов.
func ledgerContext(ctx context.Context) context.Context {
	userID, ok := UserIDFromContext(ctx)
	if !ok {
		return ctx
	}
	return metadata.AppendToOutgoingContext(ctx, metadataUserIDKey, strconv.FormatInt(userID, 10))
}

// requireAuth проверяет Bearer-токен: без валидного токена запрос получает
// 401, иначе claims попадают в контекст запроса.
func (api *API) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := bearerToken(r.Header.Get("Authorization"))
		if !ok {
			writeUnauthorized(w)
			return
		}
		claims, err := api.tokens.Verify(raw)
		if err != nil {
			writeUnauthorized(w)
			return
		}
		ctx := context.WithValue(r.Context(), contextKeyUserID, claims.UserID)
		ctx = context.WithValue(ctx, contextKeyEmail, claims.Email)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// writeUnauthorized отдаёт 401 в едином формате и заголовок WWW-Authenticate.
func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeError(w, http.StatusUnauthorized, "unauthorized")
}

// bearerToken выделяет токен из заголовка Authorization: Bearer <token>.
func bearerToken(header string) (string, bool) {
	scheme, value, found := strings.Cut(strings.TrimSpace(header), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", false
	}
	return value, true
}

// loggingMiddleware логирует метод, путь, статус ответа и длительность запроса.
func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(recorder, r)
		statusCode := recorder.status
		if statusCode == 0 {
			statusCode = http.StatusOK
		}
		log.Printf("gateway: %s %s %d %s",
			r.Method, r.URL.RequestURI(), statusCode, time.Since(start))
	})
}

// statusRecorder запоминает HTTP-статус ответа для логирующего middleware.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

// WriteHeader запоминает первый отправленный статус.
func (rec *statusRecorder) WriteHeader(statusCode int) {
	if rec.status == 0 {
		rec.status = statusCode
	}
	rec.ResponseWriter.WriteHeader(statusCode)
}

// Write запоминает неявный статус 200 и передаёт тело дальше.
func (rec *statusRecorder) Write(data []byte) (int, error) {
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	return rec.ResponseWriter.Write(data)
}

// recoveryMiddleware перехватывает panic обработчиков и отдаёт 500 в JSON.
func recoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}
			log.Printf("gateway: panic on %s %s: %v\n%s",
				r.Method, r.URL.Path, recovered, debug.Stack())
			if recorder, ok := w.(*statusRecorder); ok && recorder.status != 0 {
				// Ответ уже начат: дописать корректный JSON невозможно.
				return
			}
			writeError(w, http.StatusInternalServerError, "internal server error")
		}()
		next.ServeHTTP(w, r)
	})
}
