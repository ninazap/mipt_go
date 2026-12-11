package api

import "github.com/ninazap/mipt_go/contracts/ledgerpb"

// ErrorResponse - единый формат ошибок HTTP API: {"error": "..."}.
type ErrorResponse struct {
	Error string `json:"error"`
}

// RegisterRequest - тело POST /api/auth/register.
type RegisterRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// RegisterResponse - ответ 201 на успешную регистрацию.
type RegisterResponse struct {
	UserID int64  `json:"user_id"`
	Email  string `json:"email"`
}

// LoginRequest - тело POST /api/auth/login.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// LoginResponse - ответ 200 на успешный вход.
type LoginResponse struct {
	Token     string `json:"token"`
	ExpiresAt string `json:"expires_at"`
}

// BudgetRequest - тело POST /api/budgets.
type BudgetRequest struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
	Period   string  `json:"period,omitempty"`
}

// BudgetResponse - бюджет в ответах Gateway.
type BudgetResponse struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
	Period   string  `json:"period"`
}

// TransactionRequest - тело POST /api/transactions.
type TransactionRequest struct {
	Amount      float64 `json:"amount"`
	Category    string  `json:"category"`
	Description string  `json:"description"`
	Date        string  `json:"date"`
}

// TransactionResponse - транзакция в ответах Gateway.
type TransactionResponse struct {
	ID          int64   `json:"id"`
	Amount      float64 `json:"amount"`
	Category    string  `json:"category"`
	Description string  `json:"description"`
	Date        string  `json:"date"`
}

// BudgetUsageResponse - выполнение бюджета в отчёте.
type BudgetUsageResponse struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
	Spent    float64 `json:"spent"`
	Percent  float64 `json:"percent"`
}

// ReportSummaryResponse - ответ GET /api/reports/summary.
type ReportSummaryResponse struct {
	TotalAmount float64               `json:"total_amount"`
	ByCategory  map[string]float64    `json:"by_category"`
	From        string                `json:"from"`
	To          string                `json:"to"`
	Budgets     []BudgetUsageResponse `json:"budgets"`
}

// ImportError - ошибка одной строки CSV-импорта.
type ImportError struct {
	Line    int32  `json:"line"`
	Message string `json:"message"`
}

// ImportSummaryResponse - ответ POST /api/transactions/import.
type ImportSummaryResponse struct {
	Imported int32         `json:"imported"`
	Failed   int32         `json:"failed"`
	Errors   []ImportError `json:"errors"`
}

// toProto переводит запрос бюджета в gRPC-сообщение; period уже подставлен.
func (r BudgetRequest) toProto(period string) *ledgerpb.SetBudgetRequest {
	return &ledgerpb.SetBudgetRequest{
		Budget: &ledgerpb.Budget{
			Category: r.Category,
			Limit:    r.Limit,
			Period:   period,
		},
	}
}

// toProto переводит запрос транзакции в gRPC-сообщение.
func (r TransactionRequest) toProto() *ledgerpb.AddTransactionRequest {
	return &ledgerpb.AddTransactionRequest{
		Transaction: &ledgerpb.Transaction{
			Amount:      r.Amount,
			Category:    r.Category,
			Description: r.Description,
			Date:        r.Date,
		},
	}
}

// budgetResponse переводит бюджет из gRPC в HTTP-DTO.
func budgetResponse(budget *ledgerpb.Budget) BudgetResponse {
	return BudgetResponse{
		Category: budget.GetCategory(),
		Limit:    budget.GetLimit(),
		Period:   budget.GetPeriod(),
	}
}

// budgetsResponse переводит список бюджетов; пустой список остаётся [] в JSON.
func budgetsResponse(budgets []*ledgerpb.Budget) []BudgetResponse {
	result := make([]BudgetResponse, 0, len(budgets))
	for _, budget := range budgets {
		result = append(result, budgetResponse(budget))
	}
	return result
}

// transactionResponse переводит транзакцию из gRPC в HTTP-DTO.
func transactionResponse(transaction *ledgerpb.Transaction) TransactionResponse {
	return TransactionResponse{
		ID:          transaction.GetId(),
		Amount:      transaction.GetAmount(),
		Category:    transaction.GetCategory(),
		Description: transaction.GetDescription(),
		Date:        transaction.GetDate(),
	}
}

// transactionsResponse переводит список транзакций; пустой список остаётся [].
func transactionsResponse(transactions []*ledgerpb.Transaction) []TransactionResponse {
	result := make([]TransactionResponse, 0, len(transactions))
	for _, transaction := range transactions {
		result = append(result, transactionResponse(transaction))
	}
	return result
}

// reportSummaryResponse переводит отчёт из gRPC в HTTP-DTO.
//
// from и to - параметры исходного запроса: если Ledger не вернул их,
// в ответе остаются запрошенные значения.
func reportSummaryResponse(summary *ledgerpb.ReportSummary, from, to string) ReportSummaryResponse {
	result := ReportSummaryResponse{
		From:       from,
		To:         to,
		ByCategory: make(map[string]float64),
		Budgets:    make([]BudgetUsageResponse, 0),
	}
	if summary == nil {
		return result
	}
	result.TotalAmount = summary.GetTotalAmount()
	for category, amount := range summary.GetByCategory() {
		result.ByCategory[category] = amount
	}
	if summary.GetFrom() != "" {
		result.From = summary.GetFrom()
	}
	if summary.GetTo() != "" {
		result.To = summary.GetTo()
	}
	for _, usage := range summary.GetBudgets() {
		result.Budgets = append(result.Budgets, BudgetUsageResponse{
			Category: usage.GetCategory(),
			Limit:    usage.GetLimit(),
			Spent:    usage.GetSpent(),
			Percent:  usage.GetPercent(),
		})
	}
	return result
}

// importSummaryResponse переводит итог импорта; пустой список ошибок остаётся [].
func importSummaryResponse(response *ledgerpb.ImportTransactionsCSVResponse) ImportSummaryResponse {
	result := ImportSummaryResponse{
		Imported: response.GetImported(),
		Failed:   response.GetFailed(),
		Errors:   make([]ImportError, 0, len(response.GetErrors())),
	}
	for _, rowError := range response.GetErrors() {
		result.Errors = append(result.Errors, ImportError{
			Line:    rowError.GetLine(),
			Message: rowError.GetMessage(),
		})
	}
	return result
}
