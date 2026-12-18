package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ninazap/mipt_go/internal/ledger/domain"
)

const (
	// maxImportErrors - сколько ошибок строк возвращать в ответе (счётчик failed полный).
	maxImportErrors = 100
	csvHeaderDate   = "date"
	csvHeaderAmount = "amount"
	csvHeaderCat    = "category"
	csvHeaderDesc   = "description"
)

// csvRow - результат разбора одной строки CSV.
type csvRow struct {
	line        int
	transaction domain.Transaction
	err         error
}

// ExportTransactionsCSV выгружает транзакции в CSV (id,date,amount,category,description).
func (s *ledgerService) ExportTransactionsCSV(ctx context.Context) ([]byte, error) {
	if _, err := domain.RequireUserID(ctx); err != nil {
		return nil, err
	}
	transactions, err := s.transactions.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list transactions: %w", err)
	}

	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	if err := writer.Write([]string{"id", csvHeaderDate, csvHeaderAmount, csvHeaderCat, csvHeaderDesc}); err != nil {
		return nil, fmt.Errorf("failed to export transactions: %w", err)
	}
	for _, transaction := range transactions {
		record := []string{
			strconv.FormatInt(transaction.ID, 10),
			formatCSVDate(transaction.Date),
			strconv.FormatFloat(transaction.Amount, 'f', -1, 64),
			transaction.Category,
			transaction.Description,
		}
		if err := writer.Write(record); err != nil {
			return nil, fmt.Errorf("failed to export transactions: %w", err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, fmt.Errorf("failed to export transactions: %w", err)
	}
	return buffer.Bytes(), nil
}

// ImportTransactionsCSV загружает транзакции из CSV.
//
// Разбор и валидация строк идут в worker-pool (CSVWorkers горутин) с учётом
// отмены контекста, затем валидные строки последовательно сохраняются, чтобы
// правило бюджета проверялось на актуальных данных. Строки с ошибками
// не сохраняются и попадают в отчёт с номерами строк.
func (s *ledgerService) ImportTransactionsCSV(ctx context.Context, data []byte) (*domain.ImportResult, error) {
	if _, err := domain.RequireUserID(ctx); err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("invalid csv: %w", domain.NewValidationError("csv file is empty"))
	}
	if int64(len(data)) > s.options.CSVMaxBytes {
		return nil, fmt.Errorf("%w: maximum size is %d bytes", domain.ErrPayloadTooLarge, s.options.CSVMaxBytes)
	}

	rows, err := s.parseTransactionsCSV(ctx, data)
	if err != nil {
		return nil, err
	}

	result := &domain.ImportResult{Errors: make([]domain.ImportError, 0)}
	batchCtx := domain.WithDeferredVersionBump(ctx)
	savedAny := false
	defer func() {
		// Версия кэша увеличивается один раз после импорта, даже если он
		// прервался после нескольких сохранённых строк.
		if savedAny {
			if invalidator, ok := s.transactions.(domain.TransactionVersionInvalidator); ok {
				invalidator.InvalidateTransactions(context.WithoutCancel(ctx))
			}
		}
	}()
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if row.err != nil {
			addImportError(result, row.line, row.err.Error())
			continue
		}
		if _, err := s.transactions.Add(batchCtx, row.transaction); err != nil {
			if errors.Is(err, domain.ErrBudgetExceeded) {
				addImportError(result, row.line, "budget exceeded")
				continue
			}
			return nil, fmt.Errorf("failed to add transaction: %w", err)
		}
		result.Imported++
		savedAny = true
	}
	return result, nil
}

// addImportError увеличивает счётчик ошибок и добавляет строку в отчёт
// (не больше maxImportErrors, чтобы ответ не разрастался).
func addImportError(result *domain.ImportResult, line int, message string) {
	result.Failed++
	if len(result.Errors) < maxImportErrors {
		result.Errors = append(result.Errors, domain.ImportError{Line: line, Message: message})
	}
}

// parseTransactionsCSV читает CSV, валидирует строки в worker-pool и возвращает
// результаты в исходном порядке. Ошибки заголовка/структуры файла возвращаются
// как ошибка уровня файла (gRPC InvalidArgument).
func (s *ledgerService) parseTransactionsCSV(ctx context.Context, data []byte) ([]csvRow, error) {
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("invalid csv: %w", domain.NewValidationError("csv header is missing or unreadable"))
	}
	columns, err := csvColumnIndexes(header)
	if err != nil {
		return nil, fmt.Errorf("invalid csv: %w", err)
	}

	type rawRow struct {
		index  int
		line   int
		fields []string
	}
	rawRows := make([]rawRow, 0, 64)
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			// При ошибке разбора до первого поля reader.FieldPos(0) паникует,
			// поэтому номер строки берём из csv.ParseError.
			line := 1
			var parseErr *csv.ParseError
			if errors.As(err, &parseErr) && parseErr.Line > 0 {
				line = parseErr.Line
			}
			return nil, fmt.Errorf("invalid csv: %w",
				domain.NewValidationError(fmt.Sprintf("cannot read line %d: %v", line, err)))
		}
		line, _ := reader.FieldPos(0)
		rawRows = append(rawRows, rawRow{index: len(rawRows), line: line, fields: record})
	}

	if len(rawRows) == 0 {
		return []csvRow{}, nil
	}

	results := make([]csvRow, len(rawRows))
	jobs := make(chan rawRow)
	workers := s.options.CSVWorkers
	if workers > len(rawRows) {
		workers = len(rawRows)
	}

	var waitGroup sync.WaitGroup
	waitGroup.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer waitGroup.Done()
			for job := range jobs {
				transaction, buildErr := buildCSVTransaction(columns, job.fields)
				results[job.index] = csvRow{line: job.line, transaction: transaction, err: buildErr}
			}
		}()
	}

sendLoop:
	for _, row := range rawRows {
		select {
		case <-ctx.Done():
			break sendLoop
		case jobs <- row:
		}
	}
	close(jobs)
	waitGroup.Wait()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

// csvColumnIndexes строит карту «имя колонки - индекс» и проверяет обязательные колонки.
func csvColumnIndexes(header []string) (map[string]int, error) {
	columns := make(map[string]int, len(header))
	for index, name := range header {
		key := strings.ToLower(strings.TrimSpace(name))
		if key != "" {
			columns[key] = index
		}
	}
	for _, required := range []string{csvHeaderDate, csvHeaderAmount, csvHeaderCat} {
		if _, ok := columns[required]; !ok {
			return nil, domain.NewValidationError(
				fmt.Sprintf("csv header must contain columns date, amount, category; got %q", strings.Join(header, ",")))
		}
	}
	return columns, nil
}

// buildCSVTransaction собирает и валидирует транзакцию из строки CSV.
func buildCSVTransaction(columns map[string]int, fields []string) (domain.Transaction, error) {
	value := func(name string) (string, error) {
		index, ok := columns[name]
		if !ok {
			return "", nil
		}
		if index >= len(fields) {
			return "", domain.NewValidationError(
				fmt.Sprintf("expected %d columns, got %d", len(columns), len(fields)))
		}
		return strings.TrimSpace(fields[index]), nil
	}

	date, err := value(csvHeaderDate)
	if err != nil {
		return domain.Transaction{}, err
	}
	amountRaw, err := value(csvHeaderAmount)
	if err != nil {
		return domain.Transaction{}, err
	}
	category, err := value(csvHeaderCat)
	if err != nil {
		return domain.Transaction{}, err
	}
	description, err := value(csvHeaderDesc)
	if err != nil {
		return domain.Transaction{}, err
	}

	amount, err := parseCSVAmount(amountRaw)
	if err != nil {
		return domain.Transaction{}, domain.NewValidationError("amount must be a number")
	}
	transaction := domain.Transaction{
		Amount:      amount,
		Category:    category,
		Description: description,
		Date:        date,
	}
	if err := validateTransaction(transaction); err != nil {
		return domain.Transaction{}, err
	}
	return transaction, nil
}

// parseCSVAmount принимает «1000.50» и «1000,50» (выгрузки банков).
func parseCSVAmount(value string) (float64, error) {
	normalized := strings.ReplaceAll(strings.TrimSpace(value), " ", "")
	if strings.Count(normalized, ",") == 1 && !strings.Contains(normalized, ".") {
		normalized = strings.Replace(normalized, ",", ".", 1)
	}
	return strconv.ParseFloat(normalized, 64)
}

// formatCSVDate приводит дату из PostgreSQL (RFC3339) к формату YYYY-MM-DD.
func formatCSVDate(value string) string {
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed.Format(domain.DateLayout)
	}
	if parsed, err := domain.ParseDate(value); err == nil {
		return parsed.Format(domain.DateLayout)
	}
	return value
}
