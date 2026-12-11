// Command gateway - HTTP-Gateway «Системы аналитики личных трат».
//
// Gateway проверяет JWT, валидирует HTTP-запросы и вызывает внутренние
// gRPC-сервисы Ledger и Auth. Пакеты Ledger и Auth не импортируются:
// связь идёт только через контракты contracts/ledgerpb и contracts/authpb.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/ninazap/mipt_go/contracts/authpb"
	"github.com/ninazap/mipt_go/contracts/ledgerpb"
	"github.com/ninazap/mipt_go/internal/config"
	"github.com/ninazap/mipt_go/internal/gateway/api"
	"github.com/ninazap/mipt_go/internal/token"
)

const (
	// readHeaderTimeout ограничивает время чтения заголовков запроса.
	readHeaderTimeout = 5 * time.Second
	// readTimeout ограничивает время чтения тела запроса.
	readTimeout = 30 * time.Second
	// writeTimeout ограничивает время записи ответа (включая CSV-экспорт).
	writeTimeout = 60 * time.Second
	// idleTimeout ограничивает время простоя keep-alive соединения.
	idleTimeout = 60 * time.Second
	// maxHeaderBytes ограничивает размер заголовков запроса.
	maxHeaderBytes = 1 << 20
	// shutdownTimeout - время на graceful shutdown.
	shutdownTimeout = 10 * time.Second
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("gateway: %v", err)
	}
}

// run собирает зависимости, запускает HTTP-сервер и корректно останавливает
// его по SIGINT/SIGTERM.
func run() error {
	cfg, err := config.LoadGateway()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	tokens, err := token.NewProvider(cfg.JWTSecret, cfg.JWTTTL)
	if err != nil {
		return fmt.Errorf("create token provider: %w", err)
	}

	// grpc.NewClient неблокирующий: соединение устанавливается при первом
	// вызове, поэтому недоступность Ledger/Auth не мешает старту Gateway.
	ledgerConn, err := grpc.NewClient(cfg.LedgerGRPCAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return fmt.Errorf("connect to ledger: %w", err)
	}
	defer func() {
		if err := ledgerConn.Close(); err != nil {
			log.Printf("gateway: failed to close ledger connection: %v", err)
		}
	}()

	authConn, err := grpc.NewClient(cfg.AuthGRPCAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return fmt.Errorf("connect to auth: %w", err)
	}
	defer func() {
		if err := authConn.Close(); err != nil {
			log.Printf("gateway: failed to close auth connection: %v", err)
		}
	}()

	handler := api.NewAPI(
		ledgerpb.NewLedgerServiceClient(ledgerConn),
		authpb.NewAuthServiceClient(authConn),
		tokens,
	).Handler()

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serverErr := make(chan error, 1)
	go func() {
		log.Printf("gateway: listening on %s (ledger=%s, auth=%s)",
			cfg.HTTPAddr, cfg.LedgerGRPCAddr, cfg.AuthGRPCAddr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
			return
		}
		serverErr <- nil
	}()

	select {
	case err := <-serverErr:
		return err
	case <-ctx.Done():
		log.Println("gateway: shutdown signal received")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	log.Println("gateway: stopped")
	return nil
}
