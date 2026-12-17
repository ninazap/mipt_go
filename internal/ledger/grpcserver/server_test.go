package grpcserver

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ninazap/mipt_go/contracts/ledgerpb"
	"github.com/ninazap/mipt_go/internal/ledger/domain"
	"github.com/ninazap/mipt_go/internal/ledger/service"
)

// stubService - реализация service.Service с настраиваемыми ответами.
type stubService struct {
	setBudgetErr      error
	listBudgets       []domain.Budget
	listBudgetsErr    error
	addTransaction    domain.Transaction
	addTransactionErr error
	transactions      []domain.Transaction
	listTxsErr        error
	summary           *domain.ReportSummary
	summaryErr        error
	exportData        []byte
	exportErr         error
	importResult      *domain.ImportResult
	importErr         error
}

func (s *stubService) SetBudget(_ context.Context, _ domain.Budget) error {
	return s.setBudgetErr
}

func (s *stubService) ListBudgets(_ context.Context) ([]domain.Budget, error) {
	return s.listBudgets, s.listBudgetsErr
}

func (s *stubService) AddTransaction(_ context.Context, _ domain.Transaction) (domain.Transaction, error) {
	return s.addTransaction, s.addTransactionErr
}

func (s *stubService) ListTransactions(_ context.Context) ([]domain.Transaction, error) {
	return s.transactions, s.listTxsErr
}

func (s *stubService) GetReportSummary(_ context.Context, _, _ string) (*domain.ReportSummary, error) {
	return s.summary, s.summaryErr
}

func (s *stubService) ExportTransactionsCSV(_ context.Context) ([]byte, error) {
	return s.exportData, s.exportErr
}

func (s *stubService) ImportTransactionsCSV(_ context.Context, _ []byte) (*domain.ImportResult, error) {
	return s.importResult, s.importErr
}

var _ service.Service = (*stubService)(nil)

// userCtx имитирует входящий gRPC-контекст от Gateway с идентификатором пользователя.
func userCtx() context.Context {
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-user-id", "1"))
}

func TestToStatusError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantCode codes.Code
		wantMsg  string
	}{
		{
			name:     "validation",
			err:      errors.Join(domain.NewValidationError("transaction amount must be greater than zero")),
			wantCode: codes.InvalidArgument,
			wantMsg:  "transaction amount must be greater than zero",
		},
		{
			name:     "budget exceeded",
			err:      domain.ErrBudgetExceeded,
			wantCode: codes.FailedPrecondition,
			wantMsg:  "budget exceeded",
		},
		{
			name:     "budget not found",
			err:      domain.ErrBudgetNotFound,
			wantCode: codes.NotFound,
			wantMsg:  "budget not found",
		},
		{
			name:     "payload too large",
			err:      domain.ErrPayloadTooLarge,
			wantCode: codes.ResourceExhausted,
			wantMsg:  "csv file is too large",
		},
		{
			name:     "context canceled",
			err:      context.Canceled,
			wantCode: codes.Canceled,
			wantMsg:  "request canceled",
		},
		{
			name:     "internal",
			err:      errors.New("sql: database is closed"),
			wantCode: codes.Internal,
			wantMsg:  "internal server error",
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			statusErr := toStatusError(tt.err)
			statusValue, ok := status.FromError(statusErr)
			if !ok {
				t.Fatalf("expected gRPC status error, got %v", statusErr)
			}
			if statusValue.Code() != tt.wantCode {
				t.Errorf("expected code %v, got %v", tt.wantCode, statusValue.Code())
			}
			if statusValue.Message() != tt.wantMsg {
				t.Errorf("expected message %q, got %q", tt.wantMsg, statusValue.Message())
			}
		})
	}
}

func TestUserMetadataRequired(t *testing.T) {
	server := New(&stubService{})
	cases := []struct {
		name string
		ctx  context.Context
	}{
		{name: "missing metadata", ctx: context.Background()},
		{name: "empty user id", ctx: metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-user-id", ""))},
		{name: "zero user id", ctx: metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-user-id", "0"))},
		{name: "invalid user id", ctx: metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-user-id", "abc"))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := server.ListBudgets(tc.ctx, &ledgerpb.ListBudgetsRequest{})
			statusValue, ok := status.FromError(err)
			if !ok || statusValue.Code() != codes.Unauthenticated {
				t.Fatalf("expected Unauthenticated, got %v", err)
			}
		})
	}
}

func TestSetBudgetValidationMapping(t *testing.T) {
	server := New(&stubService{
		setBudgetErr: errors.Join(domain.NewValidationError("budget limit must be positive")),
	})

	_, err := server.SetBudget(userCtx(), &ledgerpb.SetBudgetRequest{
		Budget: &ledgerpb.Budget{Category: "Food", Limit: 0},
	})
	statusValue, ok := status.FromError(err)
	if !ok || statusValue.Code() != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
	if statusValue.Message() != "budget limit must be positive" {
		t.Errorf("unexpected message: %q", statusValue.Message())
	}
}

func TestAddTransactionSuccessMapping(t *testing.T) {
	server := New(&stubService{
		addTransaction: domain.Transaction{ID: 42, Amount: 100, Category: "Food", Description: "Lunch", Date: "2026-10-10"},
	})

	response, err := server.AddTransaction(userCtx(), &ledgerpb.AddTransactionRequest{
		Transaction: &ledgerpb.Transaction{Amount: 100, Category: "Food", Description: "Lunch", Date: "2026-10-10"},
	})
	if err != nil {
		t.Fatalf("AddTransaction failed: %v", err)
	}
	if response.GetTransaction().GetId() != 42 {
		t.Errorf("expected id 42, got %d", response.GetTransaction().GetId())
	}
	if response.GetTransaction().GetCategory() != "Food" {
		t.Errorf("unexpected category: %q", response.GetTransaction().GetCategory())
	}
}

func TestGetReportSummaryMapping(t *testing.T) {
	server := New(&stubService{
		summary: &domain.ReportSummary{
			TotalAmount: 1000,
			ByCategory:  map[string]float64{"Food": 1000},
			From:        "2026-10-01",
			To:          "2026-10-30",
			Budgets: []domain.BudgetUsage{
				{Category: "Food", Limit: 5000, Spent: 1000, Percent: 20},
			},
		},
	})

	response, err := server.GetReportSummary(userCtx(), &ledgerpb.GetReportSummaryRequest{
		From: "2026-10-01",
		To:   "2026-10-30",
	})
	if err != nil {
		t.Fatalf("GetReportSummary failed: %v", err)
	}
	if response.GetSummary().GetTotalAmount() != 1000 {
		t.Errorf("unexpected total: %v", response.GetSummary().GetTotalAmount())
	}
	if len(response.GetSummary().GetBudgets()) != 1 || response.GetSummary().GetBudgets()[0].GetPercent() != 20 {
		t.Errorf("unexpected budgets: %+v", response.GetSummary().GetBudgets())
	}
}

func TestImportTransactionsCSVMapping(t *testing.T) {
	server := New(&stubService{
		importResult: &domain.ImportResult{
			Imported: 2,
			Failed:   1,
			Errors:   []domain.ImportError{{Line: 4, Message: "budget exceeded"}},
		},
	})

	response, err := server.ImportTransactionsCSV(userCtx(), &ledgerpb.ImportTransactionsCSVRequest{
		Data: []byte("date,amount,category,description\n"),
	})
	if err != nil {
		t.Fatalf("ImportTransactionsCSV failed: %v", err)
	}
	if response.GetImported() != 2 || response.GetFailed() != 1 {
		t.Errorf("unexpected summary: %+v", response)
	}
	if len(response.GetErrors()) != 1 || response.GetErrors()[0].GetLine() != 4 {
		t.Errorf("unexpected row errors: %+v", response.GetErrors())
	}
}
