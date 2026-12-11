package api

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc"

	"github.com/ninazap/mipt_go/contracts/authpb"
	"github.com/ninazap/mipt_go/contracts/ledgerpb"
	"github.com/ninazap/mipt_go/internal/token"
)

const (
	// testJWTSecret - секрет тестового провайдера токенов.
	testJWTSecret = "test-jwt-secret"
	// testJWTEmail - email в тестовых токенах.
	testJWTEmail = "user@example.com"
	// testJWTUserID - идентификатор пользователя в тестовых токенах.
	testJWTUserID = int64(1)
)

// TestMain отключает вывод логов, чтобы строки middleware не засоряли
// вывод тестов.
func TestMain(m *testing.M) {
	log.SetOutput(io.Discard)
	code := m.Run()
	log.SetOutput(os.Stderr)
	os.Exit(code)
}

// fakeLedgerClient - тестовая реализация LedgerClient.
// Если функция для метода не задана, фейк отвечает успешным результатом.
type fakeLedgerClient struct {
	ping                  func(context.Context, *ledgerpb.PingRequest) (*ledgerpb.PingResponse, error)
	setBudget             func(context.Context, *ledgerpb.SetBudgetRequest) (*ledgerpb.SetBudgetResponse, error)
	listBudgets           func(context.Context, *ledgerpb.ListBudgetsRequest) (*ledgerpb.ListBudgetsResponse, error)
	addTransaction        func(context.Context, *ledgerpb.AddTransactionRequest) (*ledgerpb.AddTransactionResponse, error)
	listTransactions      func(context.Context, *ledgerpb.ListTransactionsRequest) (*ledgerpb.ListTransactionsResponse, error)
	getReportSummary      func(context.Context, *ledgerpb.GetReportSummaryRequest) (*ledgerpb.GetReportSummaryResponse, error)
	exportTransactionsCSV func(context.Context, *ledgerpb.ExportTransactionsCSVRequest) (*ledgerpb.ExportTransactionsCSVResponse, error)
	importTransactionsCSV func(context.Context, *ledgerpb.ImportTransactionsCSVRequest) (*ledgerpb.ImportTransactionsCSVResponse, error)
}

func (fake *fakeLedgerClient) Ping(ctx context.Context, in *ledgerpb.PingRequest, _ ...grpc.CallOption) (*ledgerpb.PingResponse, error) {
	if fake.ping != nil {
		return fake.ping(ctx, in)
	}
	return &ledgerpb.PingResponse{Status: "ok"}, nil
}

func (fake *fakeLedgerClient) SetBudget(ctx context.Context, in *ledgerpb.SetBudgetRequest, _ ...grpc.CallOption) (*ledgerpb.SetBudgetResponse, error) {
	if fake.setBudget != nil {
		return fake.setBudget(ctx, in)
	}
	return &ledgerpb.SetBudgetResponse{Budget: in.GetBudget()}, nil
}

func (fake *fakeLedgerClient) ListBudgets(ctx context.Context, in *ledgerpb.ListBudgetsRequest, _ ...grpc.CallOption) (*ledgerpb.ListBudgetsResponse, error) {
	if fake.listBudgets != nil {
		return fake.listBudgets(ctx, in)
	}
	return &ledgerpb.ListBudgetsResponse{}, nil
}

func (fake *fakeLedgerClient) AddTransaction(ctx context.Context, in *ledgerpb.AddTransactionRequest, _ ...grpc.CallOption) (*ledgerpb.AddTransactionResponse, error) {
	if fake.addTransaction != nil {
		return fake.addTransaction(ctx, in)
	}
	return &ledgerpb.AddTransactionResponse{Transaction: in.GetTransaction()}, nil
}

func (fake *fakeLedgerClient) ListTransactions(ctx context.Context, in *ledgerpb.ListTransactionsRequest, _ ...grpc.CallOption) (*ledgerpb.ListTransactionsResponse, error) {
	if fake.listTransactions != nil {
		return fake.listTransactions(ctx, in)
	}
	return &ledgerpb.ListTransactionsResponse{}, nil
}

func (fake *fakeLedgerClient) GetReportSummary(ctx context.Context, in *ledgerpb.GetReportSummaryRequest, _ ...grpc.CallOption) (*ledgerpb.GetReportSummaryResponse, error) {
	if fake.getReportSummary != nil {
		return fake.getReportSummary(ctx, in)
	}
	return &ledgerpb.GetReportSummaryResponse{Summary: &ledgerpb.ReportSummary{
		From:       in.GetFrom(),
		To:         in.GetTo(),
		ByCategory: map[string]float64{},
	}}, nil
}

func (fake *fakeLedgerClient) ExportTransactionsCSV(ctx context.Context, in *ledgerpb.ExportTransactionsCSVRequest, _ ...grpc.CallOption) (*ledgerpb.ExportTransactionsCSVResponse, error) {
	if fake.exportTransactionsCSV != nil {
		return fake.exportTransactionsCSV(ctx, in)
	}
	return &ledgerpb.ExportTransactionsCSVResponse{
		Data:     []byte("id,date,amount,category,description\n"),
		Filename: defaultCSVFilename,
	}, nil
}

func (fake *fakeLedgerClient) ImportTransactionsCSV(ctx context.Context, in *ledgerpb.ImportTransactionsCSVRequest, _ ...grpc.CallOption) (*ledgerpb.ImportTransactionsCSVResponse, error) {
	if fake.importTransactionsCSV != nil {
		return fake.importTransactionsCSV(ctx, in)
	}
	return &ledgerpb.ImportTransactionsCSVResponse{}, nil
}

// fakeAuthClient - тестовая реализация AuthClient.
type fakeAuthClient struct {
	register func(context.Context, *authpb.RegisterRequest) (*authpb.RegisterResponse, error)
	login    func(context.Context, *authpb.LoginRequest) (*authpb.LoginResponse, error)
}

func (fake *fakeAuthClient) Register(ctx context.Context, in *authpb.RegisterRequest, _ ...grpc.CallOption) (*authpb.RegisterResponse, error) {
	if fake.register != nil {
		return fake.register(ctx, in)
	}
	return &authpb.RegisterResponse{UserId: 1, Email: in.GetEmail()}, nil
}

func (fake *fakeAuthClient) Login(ctx context.Context, in *authpb.LoginRequest, _ ...grpc.CallOption) (*authpb.LoginResponse, error) {
	if fake.login != nil {
		return fake.login(ctx, in)
	}
	return &authpb.LoginResponse{Token: "test-token", ExpiresAtUnix: time.Now().Add(time.Hour).Unix()}, nil
}

// testEnv - окружение HTTP-теста: фейковые gRPC-клиенты, провайдер токенов
// и собранный handler Gateway.
type testEnv struct {
	handler  http.Handler
	ledger   *fakeLedgerClient
	auth     *fakeAuthClient
	provider *token.Provider
}

// newTestEnv собирает Gateway с фейковыми клиентами и настоящим провайдером JWT.
func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	provider, err := token.NewProvider(testJWTSecret, time.Hour)
	if err != nil {
		t.Fatalf("token.NewProvider: %v", err)
	}
	env := &testEnv{
		ledger:   &fakeLedgerClient{},
		auth:     &fakeAuthClient{},
		provider: provider,
	}
	env.handler = NewAPI(env.ledger, env.auth, provider).Handler()
	return env
}

// accessToken выпускает валидный JWT тестового пользователя.
func (env *testEnv) accessToken(t *testing.T) string {
	t.Helper()
	raw, _, err := env.provider.Issue(testJWTUserID, testJWTEmail)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	return raw
}

// serve выполняет готовый HTTP-запрос через handler Gateway.
func (env *testEnv) serve(request *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	env.handler.ServeHTTP(recorder, request)
	return recorder
}

// do выполняет HTTP-запрос; accessToken пустой, если токен не нужен.
func (env *testEnv) do(t *testing.T, method, target string, body io.Reader, accessToken string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, target, body)
	if accessToken != "" {
		request.Header.Set("Authorization", "Bearer "+accessToken)
	}
	return env.serve(request)
}

// doAuthorized выполняет HTTP-запрос с валидным токеном.
func (env *testEnv) doAuthorized(t *testing.T, method, target string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	return env.do(t, method, target, body, env.accessToken(t))
}

// assertStatus проверяет HTTP-статус ответа.
func assertStatus(t *testing.T, recorder *httptest.ResponseRecorder, want int) {
	t.Helper()
	if recorder.Code != want {
		t.Fatalf("expected status %d, got %d: %s", want, recorder.Code, recorder.Body.String())
	}
}

// decodeJSONBody декодирует JSON-тело ответа в payload.
func decodeJSONBody[T any](t *testing.T, recorder *httptest.ResponseRecorder) T {
	t.Helper()
	var payload T
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode json response %q: %v", recorder.Body.String(), err)
	}
	return payload
}

// assertErrorBody проверяет единый формат ошибки {"error": "..."}.
func assertErrorBody(t *testing.T, recorder *httptest.ResponseRecorder, want string) {
	t.Helper()
	payload := decodeJSONBody[ErrorResponse](t, recorder)
	if payload.Error != want {
		t.Fatalf("expected error %q, got %q", want, payload.Error)
	}
}

// signExpiredToken подписывает просроченный JWT тем же секретом,
// что использует Provider, - для проверки 401 на истёкшем токене.
func signExpiredToken(t *testing.T) string {
	t.Helper()
	claims := token.Claims{
		UserID: testJWTUserID,
		Email:  testJWTEmail,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    token.Issuer,
			Subject:   strconv.FormatInt(testJWTUserID, 10),
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-2 * time.Hour)),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour)),
		},
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testJWTSecret))
	if err != nil {
		t.Fatalf("sign expired token: %v", err)
	}
	return raw
}
