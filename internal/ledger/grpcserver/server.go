// Package grpcserver - gRPC-транспорт бизнес-сервиса Ledger.
//
// Пакет переводит protobuf-сообщения в доменные сущности, вызывает сервис
// и сопоставляет доменные ошибки с gRPC-кодами, чтобы Gateway мог вернуть
// клиенту прежние HTTP-коды.
package grpcserver

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ninazap/mipt_go/contracts/ledgerpb"
	"github.com/ninazap/mipt_go/internal/ledger/domain"
	"github.com/ninazap/mipt_go/internal/ledger/service"
)

// metadataUserIDKey - ключ gRPC-metadata с идентификатором пользователя.
// Gateway выставляет его после проверки JWT.
const metadataUserIDKey = "x-user-id"

// userContext извлекает x-user-id из входящей metadata и кладёт его в контекст.
// Без идентификатора пользователя Ledger не отдаёт и не меняет данные.
func userContext(ctx context.Context) (context.Context, error) {
	incoming, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "x-user-id metadata is required")
	}
	values := incoming.Get(metadataUserIDKey)
	if len(values) == 0 || strings.TrimSpace(values[0]) == "" {
		return nil, status.Error(codes.Unauthenticated, "x-user-id metadata is required")
	}
	userID, err := strconv.ParseInt(strings.TrimSpace(values[0]), 10, 64)
	if err != nil || userID <= 0 {
		return nil, status.Error(codes.Unauthenticated, "x-user-id metadata is invalid")
	}
	return domain.WithUserID(ctx, userID), nil
}

// Server реализует ledgerpb.LedgerServiceServer поверх service.Service.
type Server struct {
	ledgerpb.UnimplementedLedgerServiceServer
	service service.Service
}

// New создаёт gRPC-сервер Ledger.
func New(ledgerService service.Service) *Server {
	return &Server{service: ledgerService}
}

// Ping - проверка живости сервиса.
func (s *Server) Ping(_ context.Context, _ *ledgerpb.PingRequest) (*ledgerpb.PingResponse, error) {
	return &ledgerpb.PingResponse{Status: "ok"}, nil
}

// SetBudget создаёт или обновляет бюджет категории.
func (s *Server) SetBudget(ctx context.Context, request *ledgerpb.SetBudgetRequest) (*ledgerpb.SetBudgetResponse, error) {
	ctx, err := userContext(ctx)
	if err != nil {
		return nil, err
	}
	budget := domain.Budget{
		Category: request.GetBudget().GetCategory(),
		Limit:    request.GetBudget().GetLimit(),
		Period:   request.GetBudget().GetPeriod(),
	}
	if err := s.service.SetBudget(ctx, budget); err != nil {
		return nil, toStatusError(err)
	}
	return &ledgerpb.SetBudgetResponse{Budget: toProtoBudget(budget)}, nil
}

// ListBudgets возвращает все бюджеты.
func (s *Server) ListBudgets(ctx context.Context, _ *ledgerpb.ListBudgetsRequest) (*ledgerpb.ListBudgetsResponse, error) {
	ctx, err := userContext(ctx)
	if err != nil {
		return nil, err
	}
	budgets, err := s.service.ListBudgets(ctx)
	if err != nil {
		return nil, toStatusError(err)
	}
	response := &ledgerpb.ListBudgetsResponse{Budgets: make([]*ledgerpb.Budget, 0, len(budgets))}
	for _, budget := range budgets {
		response.Budgets = append(response.Budgets, toProtoBudget(budget))
	}
	return response, nil
}

// AddTransaction валидирует транзакцию, проверяет бюджет и сохраняет её.
func (s *Server) AddTransaction(ctx context.Context, request *ledgerpb.AddTransactionRequest) (*ledgerpb.AddTransactionResponse, error) {
	ctx, err := userContext(ctx)
	if err != nil {
		return nil, err
	}
	transaction := fromProtoTransaction(request.GetTransaction())
	saved, err := s.service.AddTransaction(ctx, transaction)
	if err != nil {
		return nil, toStatusError(err)
	}
	return &ledgerpb.AddTransactionResponse{Transaction: toProtoTransaction(saved)}, nil
}

// ListTransactions возвращает все транзакции.
func (s *Server) ListTransactions(ctx context.Context, _ *ledgerpb.ListTransactionsRequest) (*ledgerpb.ListTransactionsResponse, error) {
	ctx, err := userContext(ctx)
	if err != nil {
		return nil, err
	}
	transactions, err := s.service.ListTransactions(ctx)
	if err != nil {
		return nil, toStatusError(err)
	}
	response := &ledgerpb.ListTransactionsResponse{Transactions: make([]*ledgerpb.Transaction, 0, len(transactions))}
	for _, transaction := range transactions {
		response.Transactions = append(response.Transactions, toProtoTransaction(transaction))
	}
	return response, nil
}

// GetReportSummary возвращает отчёт по расходам и бюджетам за период.
func (s *Server) GetReportSummary(ctx context.Context, request *ledgerpb.GetReportSummaryRequest) (*ledgerpb.GetReportSummaryResponse, error) {
	ctx, err := userContext(ctx)
	if err != nil {
		return nil, err
	}
	summary, err := s.service.GetReportSummary(ctx, request.GetFrom(), request.GetTo())
	if err != nil {
		return nil, toStatusError(err)
	}
	response := &ledgerpb.ReportSummary{
		TotalAmount: summary.TotalAmount,
		ByCategory:  summary.ByCategory,
		From:        summary.From,
		To:          summary.To,
		Budgets:     make([]*ledgerpb.BudgetUsage, 0, len(summary.Budgets)),
	}
	for _, usage := range summary.Budgets {
		response.Budgets = append(response.Budgets, &ledgerpb.BudgetUsage{
			Category: usage.Category,
			Limit:    usage.Limit,
			Spent:    usage.Spent,
			Percent:  usage.Percent,
		})
	}
	return &ledgerpb.GetReportSummaryResponse{Summary: response}, nil
}

// ExportTransactionsCSV выгружает транзакции в CSV.
func (s *Server) ExportTransactionsCSV(ctx context.Context, _ *ledgerpb.ExportTransactionsCSVRequest) (*ledgerpb.ExportTransactionsCSVResponse, error) {
	ctx, err := userContext(ctx)
	if err != nil {
		return nil, err
	}
	data, err := s.service.ExportTransactionsCSV(ctx)
	if err != nil {
		return nil, toStatusError(err)
	}
	return &ledgerpb.ExportTransactionsCSVResponse{Data: data, Filename: "transactions.csv"}, nil
}

// ImportTransactionsCSV загружает транзакции из CSV.
func (s *Server) ImportTransactionsCSV(ctx context.Context, request *ledgerpb.ImportTransactionsCSVRequest) (*ledgerpb.ImportTransactionsCSVResponse, error) {
	ctx, err := userContext(ctx)
	if err != nil {
		return nil, err
	}
	result, err := s.service.ImportTransactionsCSV(ctx, request.GetData())
	if err != nil {
		return nil, toStatusError(err)
	}
	response := &ledgerpb.ImportTransactionsCSVResponse{
		Imported: int32(result.Imported),
		Failed:   int32(result.Failed),
		Errors:   make([]*ledgerpb.RowError, 0, len(result.Errors)),
	}
	for _, rowError := range result.Errors {
		response.Errors = append(response.Errors, &ledgerpb.RowError{
			Line:    int32(rowError.Line),
			Message: rowError.Message,
		})
	}
	return response, nil
}

// toStatusError сопоставляет доменную ошибку с gRPC-кодом.
func toStatusError(err error) error {
	var validationError *domain.ValidationError
	switch {
	case errors.As(err, &validationError):
		return status.Error(codes.InvalidArgument, validationError.Error())
	case errors.Is(err, domain.ErrBudgetExceeded):
		return status.Error(codes.FailedPrecondition, "budget exceeded")
	case errors.Is(err, domain.ErrBudgetNotFound):
		return status.Error(codes.NotFound, "budget not found")
	case errors.Is(err, domain.ErrUserIDRequired):
		return status.Error(codes.Unauthenticated, "user_id is required")
	case errors.Is(err, domain.ErrPayloadTooLarge):
		return status.Error(codes.ResourceExhausted, "csv file is too large")
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "deadline exceeded")
	default:
		log.Printf("ledger: internal error: %v", err)
		return status.Error(codes.Internal, "internal server error")
	}
}

func toProtoBudget(budget domain.Budget) *ledgerpb.Budget {
	return &ledgerpb.Budget{
		Category: budget.Category,
		Limit:    budget.Limit,
		Period:   budget.Period,
	}
}

func toProtoTransaction(transaction domain.Transaction) *ledgerpb.Transaction {
	return &ledgerpb.Transaction{
		Id:          transaction.ID,
		Amount:      transaction.Amount,
		Category:    transaction.Category,
		Description: transaction.Description,
		Date:        transaction.Date,
	}
}

func fromProtoTransaction(transaction *ledgerpb.Transaction) domain.Transaction {
	return domain.Transaction{
		ID:          transaction.GetId(),
		Amount:      transaction.GetAmount(),
		Category:    transaction.GetCategory(),
		Description: transaction.GetDescription(),
		Date:        transaction.GetDate(),
	}
}
