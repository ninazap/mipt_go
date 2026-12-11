package api

import (
	"context"

	"google.golang.org/grpc"

	"github.com/ninazap/mipt_go/contracts/authpb"
	"github.com/ninazap/mipt_go/contracts/ledgerpb"
)

// LedgerClient - часть gRPC-контракта Ledger, которая нужна Gateway.
//
// Сигнатуры совпадают с ledgerpb.LedgerServiceClient, поэтому сгенерированный
// клиент удовлетворяет интерфейсу без адаптера, а тесты подменяют его фейком.
type LedgerClient interface {
	Ping(ctx context.Context, in *ledgerpb.PingRequest, opts ...grpc.CallOption) (*ledgerpb.PingResponse, error)
	SetBudget(ctx context.Context, in *ledgerpb.SetBudgetRequest, opts ...grpc.CallOption) (*ledgerpb.SetBudgetResponse, error)
	ListBudgets(ctx context.Context, in *ledgerpb.ListBudgetsRequest, opts ...grpc.CallOption) (*ledgerpb.ListBudgetsResponse, error)
	AddTransaction(ctx context.Context, in *ledgerpb.AddTransactionRequest, opts ...grpc.CallOption) (*ledgerpb.AddTransactionResponse, error)
	ListTransactions(ctx context.Context, in *ledgerpb.ListTransactionsRequest, opts ...grpc.CallOption) (*ledgerpb.ListTransactionsResponse, error)
	GetReportSummary(ctx context.Context, in *ledgerpb.GetReportSummaryRequest, opts ...grpc.CallOption) (*ledgerpb.GetReportSummaryResponse, error)
	ExportTransactionsCSV(ctx context.Context, in *ledgerpb.ExportTransactionsCSVRequest, opts ...grpc.CallOption) (*ledgerpb.ExportTransactionsCSVResponse, error)
	ImportTransactionsCSV(ctx context.Context, in *ledgerpb.ImportTransactionsCSVRequest, opts ...grpc.CallOption) (*ledgerpb.ImportTransactionsCSVResponse, error)
}

// AuthClient - часть gRPC-контракта Auth, которая нужна Gateway.
type AuthClient interface {
	Register(ctx context.Context, in *authpb.RegisterRequest, opts ...grpc.CallOption) (*authpb.RegisterResponse, error)
	Login(ctx context.Context, in *authpb.LoginRequest, opts ...grpc.CallOption) (*authpb.LoginResponse, error)
}

// Компиляционная проверка: конструкторы сгенерированных gRPC-клиентов
// возвращают типы, удовлетворяющие узким интерфейсам Gateway.
var (
	_ LedgerClient = ledgerpb.NewLedgerServiceClient(nil)
	_ AuthClient   = authpb.NewAuthServiceClient(nil)
)
