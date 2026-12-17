package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	"github.com/ninazap/mipt_go/contracts/ledgerpb"
	"github.com/ninazap/mipt_go/internal/config"
	"github.com/ninazap/mipt_go/internal/ledger/app"
	"github.com/ninazap/mipt_go/internal/ledger/grpcserver"
)

func main() {
	cfg, err := config.LoadLedger()
	if err != nil {
		log.Fatalf("ledger: failed to load configuration: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ledgerService, metrics, closeFn, err := app.NewWithMetrics(ctx, cfg)
	if err != nil {
		log.Fatalf("ledger: failed to initialize service: %v", err)
	}
	defer func() {
		if err := closeFn(); err != nil {
			log.Printf("ledger: failed to close resources: %v", err)
		}
	}()

	if cfg.MetricsAddr != "" {
		metricsServer := &http.Server{
			Addr:              cfg.MetricsAddr,
			Handler:           metrics.Handler(),
			ReadHeaderTimeout: 2 * time.Second,
		}
		go func() {
			<-ctx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = metricsServer.Shutdown(shutdownCtx)
		}()
		go func() {
			log.Printf("ledger: metrics server started on %s", cfg.MetricsAddr)
			if err := metricsServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("ledger: metrics server failed: %v", err)
			}
		}()
	}

	server := grpc.NewServer(
		grpc.ChainUnaryInterceptor(loggingInterceptor),
		grpc.ChainStreamInterceptor(loggingStreamInterceptor),
	)
	ledgerpb.RegisterLedgerServiceServer(server, grpcserver.New(ledgerService))
	reflection.Register(server)

	listener, err := net.Listen("tcp", cfg.GRPCListenAddr)
	if err != nil {
		log.Fatalf("ledger: failed to listen on %s: %v", cfg.GRPCListenAddr, err)
	}

	go func() {
		<-ctx.Done()
		log.Println("ledger: shutting down gRPC server...")
		stopped := make(chan struct{})
		go func() {
			server.GracefulStop()
			close(stopped)
		}()
		select {
		case <-stopped:
		case <-time.After(10 * time.Second):
			log.Println("ledger: graceful shutdown timed out, forcing stop")
			server.Stop()
		}
	}()

	log.Printf("ledger: gRPC server started on %s", cfg.GRPCListenAddr)
	if err := server.Serve(listener); err != nil {
		// GracefulStop закрывает listener, Serve возвращает ошибку - это нормальная остановка.
		if !errors.Is(err, grpc.ErrServerStopped) && ctx.Err() == nil {
			log.Fatalf("ledger: gRPC server failed: %v", err)
		}
	}
	log.Println("ledger: stopped")
}

func loggingInterceptor(ctx context.Context, request any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	startedAt := time.Now()
	response, err := handler(ctx, request)
	if err != nil {
		log.Printf("ledger: %s failed in %v: %v", info.FullMethod, time.Since(startedAt), err)
	} else {
		log.Printf("ledger: %s completed in %v", info.FullMethod, time.Since(startedAt))
	}
	return response, err
}

func loggingStreamInterceptor(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	startedAt := time.Now()
	err := handler(srv, stream)
	if err != nil {
		log.Printf("ledger: %s failed in %v: %v", info.FullMethod, time.Since(startedAt), err)
	}
	return err
}
