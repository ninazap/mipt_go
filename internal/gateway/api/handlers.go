package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/ninazap/mipt_go/contracts/authpb"
	"github.com/ninazap/mipt_go/contracts/ledgerpb"
)

const (
	// dateLayout - формат дат в HTTP API (YYYY-MM-DD).
	dateLayout = "2006-01-02"
	// defaultBudgetPeriod - период бюджета по умолчанию (docs/api-contract.md).
	defaultBudgetPeriod = "month"
	// maxCSVBodyBytes - предельный размер тела запроса на импорт CSV (10 MiB).
	maxCSVBodyBytes = 10 << 20
	// defaultCSVFilename - имя CSV-файла по умолчанию.
	defaultCSVFilename = "transactions.csv"
	// csvContentType - Content-Type экспортируемого CSV.
	csvContentType = "text/csv; charset=utf-8"
)

// errCSVFileMissing - в multipart-запросе нет поля file.
var errCSVFileMissing = errors.New(`multipart field "file" is missing`)

// API - HTTP-слой Gateway.
//
// Зависимости ограничены gRPC-клиентами Ledger и Auth и проверкой JWT,
// поэтому обработчики не знают о базах данных и доменных пакетах.
type API struct {
	ledger LedgerClient
	auth   AuthClient
	tokens TokenVerifier
}

// NewAPI собирает HTTP-слой из gRPC-клиентов и провайдера проверки токенов.
func NewAPI(ledger LedgerClient, authClient AuthClient, tokens TokenVerifier) *API {
	return &API{ledger: ledger, auth: authClient, tokens: tokens}
}

// handlePing отдаёт состояние Gateway. Ledger не вызывается: это проверка
// живости самого Gateway для Docker healthcheck.
func (api *API) handlePing(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleRegister регистрирует пользователя через Auth.
func (api *API) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req RegisterRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if message := validateCredentials(req.Email, req.Password); message != "" {
		writeError(w, http.StatusBadRequest, message)
		return
	}
	response, err := api.auth.Register(r.Context(), &authpb.RegisterRequest{
		Email:    req.Email,
		Password: req.Password,
	})
	if err != nil {
		writeAuthError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, RegisterResponse{
		UserID: response.GetUserId(),
		Email:  response.GetEmail(),
	})
}

// handleLogin выполняет вход через Auth и возвращает JWT.
func (api *API) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if message := validateCredentials(req.Email, req.Password); message != "" {
		writeError(w, http.StatusBadRequest, message)
		return
	}
	response, err := api.auth.Login(r.Context(), &authpb.LoginRequest{
		Email:    req.Email,
		Password: req.Password,
	})
	if err != nil {
		writeAuthError(w, r, err)
		return
	}
	expiresAt := time.Unix(response.GetExpiresAtUnix(), 0).UTC().Format(time.RFC3339)
	writeJSON(w, http.StatusOK, LoginResponse{
		Token:     response.GetToken(),
		ExpiresAt: expiresAt,
	})
}

// handleSetBudget создаёт или обновляет бюджет категории (upsert в Ledger).
func (api *API) handleSetBudget(w http.ResponseWriter, r *http.Request) {
	var req BudgetRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Limit <= 0 {
		writeError(w, http.StatusBadRequest, "budget limit must be positive")
		return
	}
	if strings.TrimSpace(req.Category) == "" {
		writeError(w, http.StatusBadRequest, "budget category cannot be empty")
		return
	}
	period := strings.TrimSpace(req.Period)
	if period == "" {
		period = defaultBudgetPeriod
	}
	response, err := api.ledger.SetBudget(ledgerContext(r.Context()), req.toProto(period))
	if err != nil {
		writeLedgerError(w, r, err, false)
		return
	}
	budget := response.GetBudget()
	if budget == nil {
		budget = &ledgerpb.Budget{Category: req.Category, Limit: req.Limit, Period: period}
	}
	writeJSON(w, http.StatusCreated, budgetResponse(budget))
}

// handleListBudgets отдаёт список бюджетов пользователя.
func (api *API) handleListBudgets(w http.ResponseWriter, r *http.Request) {
	response, err := api.ledger.ListBudgets(ledgerContext(r.Context()), &ledgerpb.ListBudgetsRequest{})
	if err != nil {
		writeLedgerError(w, r, err, false)
		return
	}
	writeJSON(w, http.StatusOK, budgetsResponse(response.GetBudgets()))
}

// handleAddTransaction добавляет транзакцию; превышение бюджета Ledger
// возвращает как FailedPrecondition (HTTP 409).
func (api *API) handleAddTransaction(w http.ResponseWriter, r *http.Request) {
	var req TransactionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Amount <= 0 {
		writeError(w, http.StatusBadRequest, "transaction amount must be greater than zero")
		return
	}
	if strings.TrimSpace(req.Category) == "" {
		writeError(w, http.StatusBadRequest, "transaction category cannot be empty")
		return
	}
	response, err := api.ledger.AddTransaction(ledgerContext(r.Context()), req.toProto())
	if err != nil {
		writeLedgerError(w, r, err, false)
		return
	}
	transaction := response.GetTransaction()
	if transaction == nil {
		transaction = &ledgerpb.Transaction{
			Amount:      req.Amount,
			Category:    req.Category,
			Description: req.Description,
			Date:        req.Date,
		}
	}
	writeJSON(w, http.StatusCreated, transactionResponse(transaction))
}

// handleListTransactions отдаёт список транзакций пользователя.
func (api *API) handleListTransactions(w http.ResponseWriter, r *http.Request) {
	response, err := api.ledger.ListTransactions(ledgerContext(r.Context()), &ledgerpb.ListTransactionsRequest{})
	if err != nil {
		writeLedgerError(w, r, err, false)
		return
	}
	writeJSON(w, http.StatusOK, transactionsResponse(response.GetTransactions()))
}

// handleReportSummary отдаёт отчёт за период; from и to обязательны.
func (api *API) handleReportSummary(w http.ResponseWriter, r *http.Request) {
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	if from == "" || to == "" {
		writeError(w, http.StatusBadRequest, "from and to query parameters are required")
		return
	}
	if _, err := time.Parse(dateLayout, from); err != nil {
		writeError(w, http.StatusBadRequest, "from must be in YYYY-MM-DD format")
		return
	}
	if _, err := time.Parse(dateLayout, to); err != nil {
		writeError(w, http.StatusBadRequest, "to must be in YYYY-MM-DD format")
		return
	}
	response, err := api.ledger.GetReportSummary(ledgerContext(r.Context()), &ledgerpb.GetReportSummaryRequest{
		From: from,
		To:   to,
	})
	if err != nil {
		writeLedgerError(w, r, err, false)
		return
	}
	writeJSON(w, http.StatusOK, reportSummaryResponse(response.GetSummary(), from, to))
}

// handleExportCSV отдаёт CSV-экспорт транзакций от Ledger как файл.
func (api *API) handleExportCSV(w http.ResponseWriter, r *http.Request) {
	response, err := api.ledger.ExportTransactionsCSV(ledgerContext(r.Context()), &ledgerpb.ExportTransactionsCSVRequest{})
	if err != nil {
		writeLedgerError(w, r, err, false)
		return
	}
	filename := sanitizeFilename(response.GetFilename())
	if filename == "" {
		filename = defaultCSVFilename
	}
	w.Header().Set("Content-Type", csvContentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(response.GetData()); err != nil {
		log.Printf("gateway: failed to write csv export: %v", err)
	}
}

// handleImportCSV принимает CSV как multipart-поле file или как тело text/csv
// и передаёт его Ledger. Итог импорта возвращается в JSON.
func (api *API) handleImportCSV(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > maxCSVBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "csv file too large")
		return
	}
	data, filename, err := readCSVPayload(w, r)
	if err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, "csv file too large")
		case errors.Is(err, errCSVFileMissing):
			writeError(w, http.StatusBadRequest, `multipart field "file" is required`)
		default:
			writeError(w, http.StatusBadRequest, "failed to read csv body")
		}
		return
	}
	if len(bytes.TrimSpace(data)) == 0 {
		writeError(w, http.StatusBadRequest, "csv file is empty")
		return
	}
	filename = sanitizeFilename(filename)
	if filename == "" {
		filename = defaultCSVFilename
	}
	response, err := api.ledger.ImportTransactionsCSV(ledgerContext(r.Context()), &ledgerpb.ImportTransactionsCSVRequest{
		Data:     data,
		Filename: filename,
	})
	if err != nil {
		writeLedgerError(w, r, err, true)
		return
	}
	writeJSON(w, http.StatusOK, importSummaryResponse(response))
}

// readCSVPayload читает CSV из multipart-поля file или из тела запроса.
// Ограничение размера задаётся через http.MaxBytesReader.
func readCSVPayload(w http.ResponseWriter, r *http.Request) ([]byte, string, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxCSVBodyBytes)

	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err == nil && mediaType == "multipart/form-data" {
		reader, err := r.MultipartReader()
		if err != nil {
			return nil, "", err
		}
		for {
			part, err := reader.NextPart()
			if errors.Is(err, io.EOF) {
				return nil, "", errCSVFileMissing
			}
			if err != nil {
				return nil, "", err
			}
			if part.FormName() != "file" {
				_ = part.Close()
				continue
			}
			data, err := io.ReadAll(part)
			_ = part.Close()
			if err != nil {
				return nil, "", err
			}
			return data, part.FileName(), nil
		}
	}

	data, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, "", err
	}
	return data, defaultCSVFilename, nil
}

// decodeJSON разбирает JSON-тело запроса; при ошибке отдаёт 400.
func decodeJSON(w http.ResponseWriter, r *http.Request, payload any) bool {
	if err := json.NewDecoder(r.Body).Decode(payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

// validateCredentials проверяет обязательные поля регистрации и входа.
// Формат email и длину пароля окончательно проверяет Auth.
func validateCredentials(email, password string) string {
	if strings.TrimSpace(email) == "" {
		return "email is invalid"
	}
	if strings.TrimSpace(password) == "" {
		return "password must be at least 8 characters"
	}
	return ""
}

// sanitizeFilename убирает из имени файла символы, опасные для заголовка
// Content-Disposition.
func sanitizeFilename(filename string) string {
	return strings.Map(func(symbol rune) rune {
		switch symbol {
		case '"', '\r', '\n', '\\', '/':
			return -1
		default:
			return symbol
		}
	}, strings.TrimSpace(filename))
}
