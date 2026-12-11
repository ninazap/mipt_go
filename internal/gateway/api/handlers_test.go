package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ninazap/mipt_go/contracts/authpb"
	"github.com/ninazap/mipt_go/contracts/ledgerpb"
)

func TestPing_Public(t *testing.T) {
	env := newTestEnv(t)

	recorder := env.do(t, http.MethodGet, "/ping", nil, "")
	assertStatus(t, recorder, http.StatusOK)

	payload := decodeJSONBody[map[string]string](t, recorder)
	if payload["status"] != "ok" {
		t.Fatalf("expected status ok, got %q", payload["status"])
	}
}

func TestProtectedEndpoints_RequireToken(t *testing.T) {
	env := newTestEnv(t)

	cases := []struct {
		name   string
		method string
		target string
	}{
		{"list budgets", http.MethodGet, "/api/budgets"},
		{"set budget", http.MethodPost, "/api/budgets"},
		{"list transactions", http.MethodGet, "/api/transactions"},
		{"add transaction", http.MethodPost, "/api/transactions"},
		{"report summary", http.MethodGet, "/api/reports/summary?from=2026-10-01&to=2026-10-30"},
		{"export csv", http.MethodGet, "/api/transactions/export.csv"},
		{"import csv", http.MethodPost, "/api/transactions/import"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := env.do(t, testCase.method, testCase.target, nil, "")
			assertStatus(t, recorder, http.StatusUnauthorized)
			if got := recorder.Header().Get("WWW-Authenticate"); got != "Bearer" {
				t.Errorf("expected WWW-Authenticate Bearer, got %q", got)
			}
			assertErrorBody(t, recorder, "unauthorized")
		})
	}
}

func TestProtected_InvalidToken(t *testing.T) {
	env := newTestEnv(t)

	recorder := env.do(t, http.MethodGet, "/api/budgets", nil, "not-a-valid-token")
	assertStatus(t, recorder, http.StatusUnauthorized)
	assertErrorBody(t, recorder, "unauthorized")
}

func TestProtected_ValidToken(t *testing.T) {
	env := newTestEnv(t)

	var metadataUserID string
	env.ledger.listBudgets = func(ctx context.Context, _ *ledgerpb.ListBudgetsRequest) (*ledgerpb.ListBudgetsResponse, error) {
		if outgoing, ok := metadata.FromOutgoingContext(ctx); ok {
			if values := outgoing.Get(metadataUserIDKey); len(values) > 0 {
				metadataUserID = values[0]
			}
		}
		return &ledgerpb.ListBudgetsResponse{Budgets: []*ledgerpb.Budget{
			{Category: "Food", Limit: 5000, Period: "month"},
		}}, nil
	}

	recorder := env.doAuthorized(t, http.MethodGet, "/api/budgets", nil)
	assertStatus(t, recorder, http.StatusOK)

	budgets := decodeJSONBody[[]BudgetResponse](t, recorder)
	if len(budgets) != 1 || budgets[0].Category != "Food" || budgets[0].Limit != 5000 || budgets[0].Period != "month" {
		t.Fatalf("unexpected budgets: %+v", budgets)
	}
	if metadataUserID != "1" {
		t.Errorf("expected x-user-id metadata 1, got %q", metadataUserID)
	}
}

func TestProtected_ValidToken_EmptyList(t *testing.T) {
	env := newTestEnv(t)

	recorder := env.doAuthorized(t, http.MethodGet, "/api/budgets", nil)
	assertStatus(t, recorder, http.StatusOK)
	if body := strings.TrimSpace(recorder.Body.String()); body != "[]" {
		t.Fatalf("expected empty JSON array, got %q", body)
	}
}

func TestRegister_Success(t *testing.T) {
	env := newTestEnv(t)
	env.auth.register = func(_ context.Context, in *authpb.RegisterRequest) (*authpb.RegisterResponse, error) {
		return &authpb.RegisterResponse{UserId: 7, Email: in.GetEmail()}, nil
	}

	recorder := env.do(t, http.MethodPost, "/api/auth/register",
		strings.NewReader(`{"email":"user@example.com","password":"secret123"}`), "")
	assertStatus(t, recorder, http.StatusCreated)

	response := decodeJSONBody[RegisterResponse](t, recorder)
	if response.UserID != 7 || response.Email != "user@example.com" {
		t.Fatalf("unexpected register response: %+v", response)
	}
}

func TestRegister_Validation(t *testing.T) {
	env := newTestEnv(t)

	cases := []struct {
		name string
		body string
		want string
	}{
		{"empty email", `{"email":"","password":"secret123"}`, "email is invalid"},
		{"empty password", `{"email":"user@example.com","password":""}`, "password must be at least 8 characters"},
		{"invalid json", `{`, "invalid request body"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := env.do(t, http.MethodPost, "/api/auth/register",
				strings.NewReader(testCase.body), "")
			assertStatus(t, recorder, http.StatusBadRequest)
			assertErrorBody(t, recorder, testCase.want)
		})
	}
}

func TestLogin_Success(t *testing.T) {
	env := newTestEnv(t)
	expiresAt := time.Date(2026, 12, 11, 18, 0, 0, 0, time.UTC)
	env.auth.login = func(_ context.Context, _ *authpb.LoginRequest) (*authpb.LoginResponse, error) {
		return &authpb.LoginResponse{Token: "signed.jwt.value", ExpiresAtUnix: expiresAt.Unix()}, nil
	}

	recorder := env.do(t, http.MethodPost, "/api/auth/login",
		strings.NewReader(`{"email":"user@example.com","password":"secret123"}`), "")
	assertStatus(t, recorder, http.StatusOK)

	response := decodeJSONBody[LoginResponse](t, recorder)
	if response.Token != "signed.jwt.value" {
		t.Errorf("unexpected token: %q", response.Token)
	}
	if response.ExpiresAt != "2026-12-11T18:00:00Z" {
		t.Errorf("unexpected expires_at: %q", response.ExpiresAt)
	}
}

func TestLogin_Unauthenticated(t *testing.T) {
	env := newTestEnv(t)
	env.auth.login = func(_ context.Context, _ *authpb.LoginRequest) (*authpb.LoginResponse, error) {
		return nil, status.Error(codes.Unauthenticated, "invalid email or password")
	}

	recorder := env.do(t, http.MethodPost, "/api/auth/login",
		strings.NewReader(`{"email":"user@example.com","password":"wrong-pass"}`), "")
	assertStatus(t, recorder, http.StatusUnauthorized)
	assertErrorBody(t, recorder, "invalid email or password")
}

func TestLogin_AuthServiceUnavailable(t *testing.T) {
	env := newTestEnv(t)
	env.auth.login = func(_ context.Context, _ *authpb.LoginRequest) (*authpb.LoginResponse, error) {
		return nil, status.Error(codes.Unavailable, "connection refused")
	}

	recorder := env.do(t, http.MethodPost, "/api/auth/login",
		strings.NewReader(`{"email":"user@example.com","password":"secret123"}`), "")
	assertStatus(t, recorder, http.StatusServiceUnavailable)
	assertErrorBody(t, recorder, "auth service unavailable")
}

func TestCreateBudget_Success(t *testing.T) {
	env := newTestEnv(t)
	var received *ledgerpb.SetBudgetRequest
	env.ledger.setBudget = func(_ context.Context, in *ledgerpb.SetBudgetRequest) (*ledgerpb.SetBudgetResponse, error) {
		received = in
		return &ledgerpb.SetBudgetResponse{Budget: in.GetBudget()}, nil
	}

	recorder := env.doAuthorized(t, http.MethodPost, "/api/budgets",
		strings.NewReader(`{"category":"Food","limit":5000}`))
	assertStatus(t, recorder, http.StatusCreated)

	response := decodeJSONBody[BudgetResponse](t, recorder)
	if response.Category != "Food" || response.Limit != 5000 || response.Period != "month" {
		t.Fatalf("unexpected budget response: %+v", response)
	}
	if received.GetBudget().GetPeriod() != "month" {
		t.Errorf("expected default period month, got %q", received.GetBudget().GetPeriod())
	}
}

func TestCreateBudget_Validation(t *testing.T) {
	env := newTestEnv(t)

	cases := []struct {
		name string
		body string
		want string
	}{
		{"zero limit", `{"category":"Food","limit":0}`, "budget limit must be positive"},
		{"empty category", `{"category":"","limit":5000}`, "budget category cannot be empty"},
		{"invalid json", ``, "invalid request body"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := env.doAuthorized(t, http.MethodPost, "/api/budgets",
				strings.NewReader(testCase.body))
			assertStatus(t, recorder, http.StatusBadRequest)
			assertErrorBody(t, recorder, testCase.want)
		})
	}
}

func TestCreateTransaction_Success(t *testing.T) {
	env := newTestEnv(t)
	env.ledger.addTransaction = func(_ context.Context, in *ledgerpb.AddTransactionRequest) (*ledgerpb.AddTransactionResponse, error) {
		transaction := in.GetTransaction()
		return &ledgerpb.AddTransactionResponse{Transaction: &ledgerpb.Transaction{
			Id:          42,
			Amount:      transaction.GetAmount(),
			Category:    transaction.GetCategory(),
			Description: transaction.GetDescription(),
			Date:        transaction.GetDate(),
		}}, nil
	}

	recorder := env.doAuthorized(t, http.MethodPost, "/api/transactions",
		strings.NewReader(`{"amount":1000,"category":"Food","description":"Lunch","date":"2026-10-10"}`))
	assertStatus(t, recorder, http.StatusCreated)

	response := decodeJSONBody[TransactionResponse](t, recorder)
	if response.ID != 42 || response.Amount != 1000 || response.Category != "Food" ||
		response.Description != "Lunch" || response.Date != "2026-10-10" {
		t.Fatalf("unexpected transaction response: %+v", response)
	}
}

func TestCreateTransaction_Validation(t *testing.T) {
	env := newTestEnv(t)

	cases := []struct {
		name string
		body string
		want string
	}{
		{
			"zero amount",
			`{"amount":0,"category":"Food","description":"Lunch","date":"2026-10-10"}`,
			"transaction amount must be greater than zero",
		},
		{
			"empty category",
			`{"amount":100,"category":"","description":"Lunch","date":"2026-10-10"}`,
			"transaction category cannot be empty",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := env.doAuthorized(t, http.MethodPost, "/api/transactions",
				strings.NewReader(testCase.body))
			assertStatus(t, recorder, http.StatusBadRequest)
			assertErrorBody(t, recorder, testCase.want)
		})
	}
}

func TestCreateTransaction_BudgetExceeded(t *testing.T) {
	env := newTestEnv(t)
	env.ledger.addTransaction = func(_ context.Context, _ *ledgerpb.AddTransactionRequest) (*ledgerpb.AddTransactionResponse, error) {
		return nil, status.Error(codes.FailedPrecondition, "budget exceeded")
	}

	recorder := env.doAuthorized(t, http.MethodPost, "/api/transactions",
		strings.NewReader(`{"amount":5000,"category":"Food","description":"TooMuch","date":"2026-10-11"}`))
	assertStatus(t, recorder, http.StatusConflict)
	assertErrorBody(t, recorder, "budget exceeded")
}

func TestCreateTransaction_InvalidArgument(t *testing.T) {
	env := newTestEnv(t)
	env.ledger.addTransaction = func(_ context.Context, _ *ledgerpb.AddTransactionRequest) (*ledgerpb.AddTransactionResponse, error) {
		return nil, status.Error(codes.InvalidArgument, "transaction date must be in YYYY-MM-DD format")
	}

	recorder := env.doAuthorized(t, http.MethodPost, "/api/transactions",
		strings.NewReader(`{"amount":5000,"category":"Food","description":"Bad","date":"11.10.2026"}`))
	assertStatus(t, recorder, http.StatusBadRequest)
	assertErrorBody(t, recorder, "transaction date must be in YYYY-MM-DD format")
}

func TestListTransactions(t *testing.T) {
	env := newTestEnv(t)
	env.ledger.listTransactions = func(_ context.Context, _ *ledgerpb.ListTransactionsRequest) (*ledgerpb.ListTransactionsResponse, error) {
		return &ledgerpb.ListTransactionsResponse{Transactions: []*ledgerpb.Transaction{
			{Id: 1, Amount: 1000, Category: "Food", Description: "Lunch", Date: "2026-10-10"},
			{Id: 2, Amount: 500, Category: "Transport", Description: "Metro", Date: "2026-10-11"},
		}}, nil
	}

	recorder := env.doAuthorized(t, http.MethodGet, "/api/transactions", nil)
	assertStatus(t, recorder, http.StatusOK)

	transactions := decodeJSONBody[[]TransactionResponse](t, recorder)
	if len(transactions) != 2 {
		t.Fatalf("expected 2 transactions, got %d", len(transactions))
	}
	if transactions[0].ID != 1 || transactions[0].Category != "Food" || transactions[1].Date != "2026-10-11" {
		t.Fatalf("unexpected transactions: %+v", transactions)
	}
}

func TestReportSummary_Success(t *testing.T) {
	env := newTestEnv(t)
	env.ledger.getReportSummary = func(_ context.Context, in *ledgerpb.GetReportSummaryRequest) (*ledgerpb.GetReportSummaryResponse, error) {
		if in.GetFrom() != "2026-10-01" || in.GetTo() != "2026-10-30" {
			t.Errorf("unexpected period: %q - %q", in.GetFrom(), in.GetTo())
		}
		return &ledgerpb.GetReportSummaryResponse{Summary: &ledgerpb.ReportSummary{
			TotalAmount: 1000,
			ByCategory:  map[string]float64{"Food": 1000},
			From:        "2026-10-01",
			To:          "2026-10-30",
			Budgets: []*ledgerpb.BudgetUsage{
				{Category: "Food", Limit: 5000, Spent: 1000, Percent: 20},
			},
		}}, nil
	}

	recorder := env.doAuthorized(t, http.MethodGet,
		"/api/reports/summary?from=2026-10-01&to=2026-10-30", nil)
	assertStatus(t, recorder, http.StatusOK)

	raw := decodeJSONBody[map[string]json.RawMessage](t, recorder)
	for _, key := range []string{"total_amount", "by_category", "from", "to", "budgets"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("missing field %q in report summary", key)
		}
	}

	summary := decodeJSONBody[ReportSummaryResponse](t, recorder)
	if summary.TotalAmount != 1000 || summary.ByCategory["Food"] != 1000 {
		t.Errorf("unexpected summary amounts: %+v", summary)
	}
	if summary.From != "2026-10-01" || summary.To != "2026-10-30" {
		t.Errorf("unexpected summary period: %+v", summary)
	}
	if len(summary.Budgets) != 1 {
		t.Fatalf("expected 1 budget usage, got %d", len(summary.Budgets))
	}
	usage := summary.Budgets[0]
	if usage.Category != "Food" || usage.Limit != 5000 || usage.Spent != 1000 || usage.Percent != 20 {
		t.Errorf("unexpected budget usage: %+v", usage)
	}
}

func TestReportSummary_Validation(t *testing.T) {
	env := newTestEnv(t)

	cases := []struct {
		name   string
		target string
		want   string
	}{
		{"missing params", "/api/reports/summary", "from and to query parameters are required"},
		{"invalid from", "/api/reports/summary?from=10.10.2026&to=2026-10-30", "from must be in YYYY-MM-DD format"},
		{"invalid to", "/api/reports/summary?from=2026-10-01&to=30.10.2026", "to must be in YYYY-MM-DD format"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := env.doAuthorized(t, http.MethodGet, testCase.target, nil)
			assertStatus(t, recorder, http.StatusBadRequest)
			assertErrorBody(t, recorder, testCase.want)
		})
	}
}

func TestExportCSV(t *testing.T) {
	env := newTestEnv(t)
	csvData := "id,date,amount,category,description\n1,2026-10-10,1000,Food,Lunch\n"
	env.ledger.exportTransactionsCSV = func(_ context.Context, _ *ledgerpb.ExportTransactionsCSVRequest) (*ledgerpb.ExportTransactionsCSVResponse, error) {
		return &ledgerpb.ExportTransactionsCSVResponse{Data: []byte(csvData), Filename: "transactions.csv"}, nil
	}

	recorder := env.doAuthorized(t, http.MethodGet, "/api/transactions/export.csv", nil)
	assertStatus(t, recorder, http.StatusOK)

	if got := recorder.Header().Get("Content-Type"); got != csvContentType {
		t.Errorf("unexpected Content-Type: %q", got)
	}
	if got := recorder.Header().Get("Content-Disposition"); got != `attachment; filename="transactions.csv"` {
		t.Errorf("unexpected Content-Disposition: %q", got)
	}
	if got := recorder.Body.String(); got != csvData {
		t.Errorf("unexpected csv body: %q", got)
	}
}

func TestImportCSV_Multipart(t *testing.T) {
	env := newTestEnv(t)
	var received []byte
	var receivedFilename string
	env.ledger.importTransactionsCSV = func(_ context.Context, in *ledgerpb.ImportTransactionsCSVRequest) (*ledgerpb.ImportTransactionsCSVResponse, error) {
		received = in.GetData()
		receivedFilename = in.GetFilename()
		return &ledgerpb.ImportTransactionsCSVResponse{
			Imported: 1,
			Failed:   1,
			Errors:   []*ledgerpb.RowError{{Line: 4, Message: "budget exceeded"}},
		}, nil
	}

	csvData := []byte("date,amount,category,description\n2026-10-10,100,Food,Lunch\n")
	body, contentType := multipartCSVBody(t, "file", "import.csv", csvData)
	request := httptest.NewRequest(http.MethodPost, "/api/transactions/import", body)
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Authorization", "Bearer "+env.accessToken(t))

	recorder := env.serve(request)
	assertStatus(t, recorder, http.StatusOK)

	if string(received) != string(csvData) {
		t.Errorf("unexpected csv passed to ledger: %q", string(received))
	}
	if receivedFilename != "import.csv" {
		t.Errorf("unexpected filename: %q", receivedFilename)
	}

	summary := decodeJSONBody[ImportSummaryResponse](t, recorder)
	if summary.Imported != 1 || summary.Failed != 1 {
		t.Fatalf("unexpected import summary: %+v", summary)
	}
	if len(summary.Errors) != 1 || summary.Errors[0].Line != 4 || summary.Errors[0].Message != "budget exceeded" {
		t.Fatalf("unexpected import errors: %+v", summary.Errors)
	}
}

func TestImportCSV_MissingFileField(t *testing.T) {
	env := newTestEnv(t)

	body, contentType := multipartCSVBody(t, "other", "import.csv", []byte("date,amount\n"))
	request := httptest.NewRequest(http.MethodPost, "/api/transactions/import", body)
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Authorization", "Bearer "+env.accessToken(t))

	recorder := env.serve(request)
	assertStatus(t, recorder, http.StatusBadRequest)
	assertErrorBody(t, recorder, `multipart field "file" is required`)
}

func TestImportCSV_RawBody(t *testing.T) {
	env := newTestEnv(t)
	var received []byte
	env.ledger.importTransactionsCSV = func(_ context.Context, in *ledgerpb.ImportTransactionsCSVRequest) (*ledgerpb.ImportTransactionsCSVResponse, error) {
		received = in.GetData()
		return &ledgerpb.ImportTransactionsCSVResponse{Imported: 2}, nil
	}

	csvData := "date,amount,category,description\n2026-10-10,100,Food,Lunch\n2026-10-11,200,Food,Dinner\n"
	request := httptest.NewRequest(http.MethodPost, "/api/transactions/import", strings.NewReader(csvData))
	request.Header.Set("Content-Type", "text/csv")
	request.Header.Set("Authorization", "Bearer "+env.accessToken(t))

	recorder := env.serve(request)
	assertStatus(t, recorder, http.StatusOK)
	if string(received) != csvData {
		t.Errorf("unexpected csv passed to ledger: %q", string(received))
	}

	summary := decodeJSONBody[ImportSummaryResponse](t, recorder)
	if summary.Imported != 2 {
		t.Fatalf("unexpected import summary: %+v", summary)
	}
}

func TestImportCSV_TooLarge(t *testing.T) {
	env := newTestEnv(t)

	request := httptest.NewRequest(http.MethodPost, "/api/transactions/import",
		bytes.NewReader(make([]byte, maxCSVBodyBytes+1)))
	request.Header.Set("Content-Type", "text/csv")
	request.Header.Set("Authorization", "Bearer "+env.accessToken(t))

	recorder := env.serve(request)
	assertStatus(t, recorder, http.StatusRequestEntityTooLarge)
	assertErrorBody(t, recorder, "csv file too large")
}

func TestImportCSV_Empty(t *testing.T) {
	env := newTestEnv(t)

	request := httptest.NewRequest(http.MethodPost, "/api/transactions/import", strings.NewReader(""))
	request.Header.Set("Content-Type", "text/csv")
	request.Header.Set("Authorization", "Bearer "+env.accessToken(t))

	recorder := env.serve(request)
	assertStatus(t, recorder, http.StatusBadRequest)
	assertErrorBody(t, recorder, "csv file is empty")
}

func TestLedgerServiceUnavailable(t *testing.T) {
	env := newTestEnv(t)
	env.ledger.listBudgets = func(_ context.Context, _ *ledgerpb.ListBudgetsRequest) (*ledgerpb.ListBudgetsResponse, error) {
		return nil, status.Error(codes.Unavailable, "connection refused")
	}

	recorder := env.doAuthorized(t, http.MethodGet, "/api/budgets", nil)
	assertStatus(t, recorder, http.StatusServiceUnavailable)
	assertErrorBody(t, recorder, "ledger service unavailable")
}

func TestLedgerDeadlineExceeded(t *testing.T) {
	env := newTestEnv(t)
	env.ledger.listTransactions = func(_ context.Context, _ *ledgerpb.ListTransactionsRequest) (*ledgerpb.ListTransactionsResponse, error) {
		return nil, status.Error(codes.DeadlineExceeded, "context deadline exceeded")
	}

	recorder := env.doAuthorized(t, http.MethodGet, "/api/transactions", nil)
	assertStatus(t, recorder, http.StatusGatewayTimeout)
	assertErrorBody(t, recorder, "deadline exceeded")
}

func TestLedgerInternalError(t *testing.T) {
	env := newTestEnv(t)
	env.ledger.listBudgets = func(_ context.Context, _ *ledgerpb.ListBudgetsRequest) (*ledgerpb.ListBudgetsResponse, error) {
		return nil, status.Error(codes.Internal, "query failed: secret details")
	}

	recorder := env.doAuthorized(t, http.MethodGet, "/api/budgets", nil)
	assertStatus(t, recorder, http.StatusInternalServerError)
	assertErrorBody(t, recorder, "internal server error")
}

func TestAuthAlreadyExists(t *testing.T) {
	env := newTestEnv(t)
	env.auth.register = func(_ context.Context, _ *authpb.RegisterRequest) (*authpb.RegisterResponse, error) {
		return nil, status.Error(codes.AlreadyExists, "email already registered")
	}

	recorder := env.do(t, http.MethodPost, "/api/auth/register",
		strings.NewReader(`{"email":"user@example.com","password":"secret123"}`), "")
	assertStatus(t, recorder, http.StatusConflict)
	assertErrorBody(t, recorder, "email already registered")
}

func TestImportResourceExhausted(t *testing.T) {
	env := newTestEnv(t)
	env.ledger.importTransactionsCSV = func(_ context.Context, _ *ledgerpb.ImportTransactionsCSVRequest) (*ledgerpb.ImportTransactionsCSVResponse, error) {
		return nil, status.Error(codes.ResourceExhausted, "csv exceeds max size")
	}

	request := httptest.NewRequest(http.MethodPost, "/api/transactions/import",
		strings.NewReader("date,amount,category,description\n2026-10-10,100,Food,Lunch\n"))
	request.Header.Set("Content-Type", "text/csv")
	request.Header.Set("Authorization", "Bearer "+env.accessToken(t))

	recorder := env.serve(request)
	assertStatus(t, recorder, http.StatusRequestEntityTooLarge)
	assertErrorBody(t, recorder, "csv exceeds max size")
}

func TestMethodNotAllowed(t *testing.T) {
	env := newTestEnv(t)

	recorder := env.doAuthorized(t, http.MethodPut, "/api/budgets", nil)
	assertStatus(t, recorder, http.StatusMethodNotAllowed)
	assertErrorBody(t, recorder, "method not allowed")
}

func TestUnknownRoute(t *testing.T) {
	env := newTestEnv(t)

	recorder := env.do(t, http.MethodGet, "/api/unknown", nil, "")
	assertStatus(t, recorder, http.StatusNotFound)
	assertErrorBody(t, recorder, "not found")
}

func TestRecoveryMiddleware(t *testing.T) {
	env := newTestEnv(t)
	env.ledger.listBudgets = func(_ context.Context, _ *ledgerpb.ListBudgetsRequest) (*ledgerpb.ListBudgetsResponse, error) {
		panic("boom")
	}

	recorder := env.doAuthorized(t, http.MethodGet, "/api/budgets", nil)
	assertStatus(t, recorder, http.StatusInternalServerError)
	assertErrorBody(t, recorder, "internal server error")
}

// multipartCSVBody собирает multipart/form-data с одним файловым полем
// и возвращает тело вместе с Content-Type (boundary).
func multipartCSVBody(t *testing.T, fieldName, filename string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	part, err := writer.CreateFormFile(fieldName, filename)
	if err != nil {
		t.Fatalf("create multipart part: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write multipart part: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	return &buffer, writer.FormDataContentType()
}
