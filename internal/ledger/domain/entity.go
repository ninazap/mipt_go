// Package domain содержит доменные сущности Ledger и контракты доступа к данным.
//
// Пакет не зависит от SQL, HTTP, gRPC, Redis и других деталей инфраструктуры:
// им пользуются слой сервиса и транспорты (gRPC-сервер), а реализации хранения
// находятся в internal-пакетах модуля.
package domain

// Transaction - доменная сущность расходной операции.
type Transaction struct {
	ID          int64   `json:"id"`
	Amount      float64 `json:"amount"`
	Category    string  `json:"category"`
	Description string  `json:"description"`
	Date        string  `json:"date"`
}

// Budget - доменная сущность лимита расходов по категории.
type Budget struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
	Period   string  `json:"period"`
}

// BudgetUsage - выполнение бюджета категории за период отчёта.
type BudgetUsage struct {
	Category string  `json:"category"`
	Limit    float64 `json:"limit"`
	Spent    float64 `json:"spent"`
	Percent  float64 `json:"percent"`
}

// ReportSummary - агрегированный отчёт по категориям за период.
type ReportSummary struct {
	TotalAmount float64            `json:"total_amount"`
	ByCategory  map[string]float64 `json:"by_category"`
	From        string             `json:"from"`
	To          string             `json:"to"`
	Budgets     []BudgetUsage      `json:"budgets"`
}

// CategoryTotal - сумма расходов по одной категории, результат агрегатного запроса.
type CategoryTotal struct {
	Category string
	Amount   float64
}

// PeriodMonth - период бюджета по умолчанию, который отдаёт сервис.
const PeriodMonth = "month"
