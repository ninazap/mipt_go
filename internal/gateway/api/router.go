package api

import "net/http"

// knownPaths - пути API. Нужны, чтобы на неподдерживаемый метод для известного
// пути отвечать JSON-ом, а не служебным текстом http.ServeMux.
var knownPaths = []string{
	"/ping",
	"/api/auth/register",
	"/api/auth/login",
	"/api/budgets",
	"/api/transactions",
	"/api/reports/summary",
	"/api/transactions/export.csv",
	"/api/transactions/import",
}

// Handler собирает HTTP-маршруты Gateway.
//
// Публичные маршруты: GET /ping, POST /api/auth/register, POST /api/auth/login.
// Остальные маршруты защищены JWT-middleware. Начиная с Go 1.22 шаблон
// маршрута содержит HTTP-метод, поэтому каждый метод описан отдельно.
func (api *API) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /ping", api.handlePing)
	mux.HandleFunc("POST /api/auth/register", api.handleRegister)
	mux.HandleFunc("POST /api/auth/login", api.handleLogin)

	mux.Handle("POST /api/budgets", api.requireAuth(http.HandlerFunc(api.handleSetBudget)))
	mux.Handle("GET /api/budgets", api.requireAuth(http.HandlerFunc(api.handleListBudgets)))
	mux.Handle("POST /api/transactions", api.requireAuth(http.HandlerFunc(api.handleAddTransaction)))
	mux.Handle("GET /api/transactions", api.requireAuth(http.HandlerFunc(api.handleListTransactions)))
	mux.Handle("GET /api/reports/summary", api.requireAuth(http.HandlerFunc(api.handleReportSummary)))
	mux.Handle("GET /api/transactions/export.csv", api.requireAuth(http.HandlerFunc(api.handleExportCSV)))
	mux.Handle("POST /api/transactions/import", api.requireAuth(http.HandlerFunc(api.handleImportCSV)))

	for _, path := range knownPaths {
		mux.HandleFunc(path, handleMethodNotAllowed)
	}
	mux.HandleFunc("/", handleNotFound)

	// Panic ловим внутри: тогда логирующий middleware успевает записать
	// код ответа 500.
	return loggingMiddleware(recoveryMiddleware(mux))
}

// handleMethodNotAllowed отдаёт 405 в едином формате ошибок.
func handleMethodNotAllowed(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
}

// handleNotFound отдаёт 404 в едином формате ошибок.
func handleNotFound(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, "not found")
}
