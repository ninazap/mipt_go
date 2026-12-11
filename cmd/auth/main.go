// Package main - точка входа gRPC-сервиса аутентификации (Auth).
//
// Сервис регистрации и входа: Gateway вызывает его по gRPC, сам Auth
// не знает про HTTP и отдаёт клиенту JWT, подписанный общим JWT_SECRET.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"

	"github.com/ninazap/mipt_go/contracts/authpb"
	"github.com/ninazap/mipt_go/internal/auth/app"
	"github.com/ninazap/mipt_go/internal/auth/grpcserver"
	"github.com/ninazap/mipt_go/internal/config"
)

const (
	// startupTimeout ограничивает время подключения к базе при старте.
	startupTimeout = 15 * time.Second
	// shutdownTimeout ограничивает время ожидания активных RPC при остановке.
	shutdownTimeout = 10 * time.Second
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("Auth service failed: %v", err)
	}
}

// run поднимает gRPC-сервер Auth и ждёт сигнал остановки.
func run() error {
	cfg, err := config.LoadAuth()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	startupCtx, cancelStartup := context.WithTimeout(context.Background(), startupTimeout)
	defer cancelStartup()

	authService, closeFn, err := app.New(startupCtx, cfg)
	if err != nil {
		return fmt.Errorf("failed to initialize auth service: %w", err)
	}
	defer func() {
		if err := closeFn(); err != nil {
			log.Printf("Failed to close auth service resources: %v", err)
		}
	}()

	grpcServer := grpc.NewServer(grpc.UnaryInterceptor(loggingInterceptor))
	authpb.RegisterAuthServiceServer(grpcServer, grpcserver.New(authService, log.Default()))
	reflection.Register(grpcServer)

	listener, err := net.Listen("tcp", cfg.GRPCListenAddr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", cfg.GRPCListenAddr, err)
	}
	log.Printf("Auth service started on %s", cfg.GRPCListenAddr)

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- grpcServer.Serve(listener)
	}()

	signalCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			return fmt.Errorf("gRPC server failed: %w", err)
		}
		return nil
	case <-signalCtx.Done():
		log.Println("Shutdown signal received, stopping Auth service...")
	}

	gracefulStop(grpcServer)
	if err := <-serveErr; err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		return fmt.Errorf("gRPC server failed: %w", err)
	}
	log.Println("Auth service stopped")
	return nil
}

// gracefulStop дожидается завершения активных RPC, но не дольше shutdownTimeout.
// Если клиенты не отпускают соединения, сервер останавливается принудительно.
func gracefulStop(server *grpc.Server) {
	stopped := make(chan struct{})
	go func() {
		server.GracefulStop()
		close(stopped)
	}()

	select {
	case <-stopped:
	case <-time.After(shutdownTimeout):
		log.Printf("Graceful shutdown timed out after %s, forcing stop", shutdownTimeout)
		server.Stop()
		<-stopped
	}
}

// loggingInterceptor пишет в лог метод и gRPC-код каждого вызова.
func loggingInterceptor(ctx context.Context, request any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	startedAt := time.Now()
	response, err := handler(ctx, request)

	code := codes.OK
	if err != nil {
		code = status.Code(err)
	}
	log.Printf("gRPC %s code=%s duration=%s", info.FullMethod, code, time.Since(startedAt))
	return response, err
}
