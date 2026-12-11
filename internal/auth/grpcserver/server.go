// Package grpcserver реализует gRPC-транспорт сервиса Auth.
//
// Пакет переводит protobuf-сообщения в вызовы service.Service и обратно,
// а доменные ошибки - в gRPC-коды: ValidationError - InvalidArgument,
// ErrEmailAlreadyExists - AlreadyExists, ErrInvalidCredentials - Unauthenticated,
// остальные ошибки - Internal без подробностей для клиента (подробности
// пишутся в лог).
package grpcserver

import (
	"context"
	"errors"
	"log"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ninazap/mipt_go/contracts/authpb"
	"github.com/ninazap/mipt_go/internal/auth/domain"
	"github.com/ninazap/mipt_go/internal/auth/service"
)

// Server - gRPC-сервер AuthService поверх прикладного сервиса.
type Server struct {
	authpb.UnimplementedAuthServiceServer

	service service.Service
	logger  *log.Logger
}

// Server реализует сгенерированный контракт gRPC-сервиса.
var _ authpb.AuthServiceServer = (*Server)(nil)

// New создаёт gRPC-сервер поверх сервиса аутентификации.
// Если logger не задан, используется стандартный логгер.
func New(authService service.Service, logger *log.Logger) *Server {
	if logger == nil {
		logger = log.Default()
	}
	return &Server{
		service: authService,
		logger:  logger,
	}
}

// Register регистрирует пользователя по email и паролю.
func (s *Server) Register(ctx context.Context, request *authpb.RegisterRequest) (*authpb.RegisterResponse, error) {
	user, err := s.service.Register(ctx, request.GetEmail(), request.GetPassword())
	if err != nil {
		return nil, s.toStatusError("Register", err)
	}
	return &authpb.RegisterResponse{
		UserId: user.ID,
		Email:  user.Email,
	}, nil
}

// Login проверяет учётные данные и выпускает JWT.
func (s *Server) Login(ctx context.Context, request *authpb.LoginRequest) (*authpb.LoginResponse, error) {
	rawToken, expiresAt, err := s.service.Login(ctx, request.GetEmail(), request.GetPassword())
	if err != nil {
		return nil, s.toStatusError("Login", err)
	}
	return &authpb.LoginResponse{
		Token:         rawToken,
		ExpiresAtUnix: expiresAt.Unix(),
	}, nil
}

// toStatusError переводит доменную ошибку в gRPC-статус.
//
// Текст ValidationError передаётся клиенту как есть: это правило валидации,
// которое Gateway покажет в HTTP-ответе. Для внутренних ошибок клиент
// получает фиксированное сообщение, а подробности остаются в логе сервиса.
func (s *Server) toStatusError(method string, err error) error {
	var validationErr *domain.ValidationError
	switch {
	case errors.As(err, &validationErr):
		return status.Error(codes.InvalidArgument, validationErr.Message)
	case errors.Is(err, domain.ErrEmailAlreadyExists):
		return status.Error(codes.AlreadyExists, "email already registered")
	case errors.Is(err, domain.ErrInvalidCredentials):
		return status.Error(codes.Unauthenticated, "invalid email or password")
	default:
		s.logger.Printf("auth: %s failed: %v", method, err)
		return status.Error(codes.Internal, "internal server error")
	}
}
