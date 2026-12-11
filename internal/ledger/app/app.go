// Package app - слой сборки зависимостей Ledger.
//
// Фабрика получает конфигурацию, создаёт подключение к базе, репозитории,
// кэш и собирает готовый сервис. Транспорт (gRPC-сервер) и HTTP-Gateway
// не знают, как устроено хранение внутри.
package app

import (
	"context"
	"errors"
	"log"

	"github.com/ninazap/mipt_go/internal/config"
	"github.com/ninazap/mipt_go/internal/ledger/cache"
	"github.com/ninazap/mipt_go/internal/ledger/domain"
	"github.com/ninazap/mipt_go/internal/ledger/repository/cached"
	"github.com/ninazap/mipt_go/internal/ledger/repository/pg"
	"github.com/ninazap/mipt_go/internal/ledger/service"
	"github.com/ninazap/mipt_go/internal/storage"
)

// New собирает Ledger: открывает подключение к PostgreSQL, создаёт репозитории,
// опционально подключает Redis-кэш и возвращает готовый сервис, функцию
// закрытия ресурсов и ошибку.
//
// Миграции внутри фабрики не выполняются: их применяет отдельный шаг (goose).
func New(ctx context.Context, cfg config.Ledger) (service.Service, func() error, error) {
	log.Println("Connecting to database...")
	database, err := storage.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, err
	}
	log.Println("Successfully connected to database")

	var budgets domain.BudgetRepository = pg.NewBudgetRepository(database)
	var transactions domain.TransactionRepository = pg.NewTransactionRepository(database)

	closers := make([]func() error, 0, 1)
	redisClient, err := cache.New(ctx, cfg.RedisAddr, cfg.RedisDB, cfg.RedisPassword)
	if err != nil {
		// Кэш опционален: без Redis сервис продолжает работать с базой.
		log.Printf("Warning: Failed to connect to Redis: %v", err)
		log.Println("Running without cache...")
	} else {
		budgets = cached.NewBudgetRepository(budgets, redisClient, cfg.ReportCacheTTL)
		transactions = cached.NewTransactionRepository(transactions, redisClient, cfg.ReportCacheTTL)
		closers = append(closers, redisClient.Close)
	}

	ledgerService := service.New(budgets, transactions, service.Options{
		CSVWorkers:  cfg.CSVWorkers,
		CSVMaxBytes: cfg.CSVMaxBytes,
	})

	closeFn := func() error {
		closeErrors := make([]error, 0, len(closers)+1)
		for _, closeResource := range closers {
			if err := closeResource(); err != nil {
				closeErrors = append(closeErrors, err)
			}
		}
		if err := database.Close(); err != nil {
			closeErrors = append(closeErrors, err)
		}
		return errors.Join(closeErrors...)
	}
	return ledgerService, closeFn, nil
}
