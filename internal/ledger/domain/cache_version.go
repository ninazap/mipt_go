package domain

import "context"

type deferredVersionBumpKey struct{}

// WithDeferredVersionBump помечает контекст пакетной операции: Add не должен
// увеличивать версию кэша на каждой строке. Вызывающий код обязан один раз
// вызвать TransactionVersionInvalidator.InvalidateTransactions после пакета.
func WithDeferredVersionBump(ctx context.Context) context.Context {
	return context.WithValue(ctx, deferredVersionBumpKey{}, true)
}

// DeferredVersionBump сообщает, что версию нужно увеличить один раз после пакета.
func DeferredVersionBump(ctx context.Context) bool {
	deferred, _ := ctx.Value(deferredVersionBumpKey{}).(bool)
	return deferred
}

// TransactionVersionInvalidator реализуют репозитории с кэшем отчёта.
// Вызывается один раз после успешного пакетного импорта.
type TransactionVersionInvalidator interface {
	InvalidateTransactions(ctx context.Context)
}
