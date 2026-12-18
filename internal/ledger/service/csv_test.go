package service_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ninazap/mipt_go/internal/ledger/domain"
	"github.com/ninazap/mipt_go/internal/ledger/service"
)

func TestExportTransactionsCSV(t *testing.T) {
	ctx := testCtx()
	ledgerService, _, _ := newTestService()

	for _, tx := range []domain.Transaction{
		{Amount: 1000, Category: "Food", Description: "Lunch", Date: "2026-10-10"},
		{Amount: 1500.5, Category: "Transport", Description: "Taxi, evening", Date: "2026-10-11"},
	} {
		if _, err := ledgerService.AddTransaction(ctx, tx); err != nil {
			t.Fatalf("AddTransaction failed: %v", err)
		}
	}

	data, err := ledgerService.ExportTransactionsCSV(ctx)
	if err != nil {
		t.Fatalf("ExportTransactionsCSV failed: %v", err)
	}
	content := string(data)
	lines := strings.Split(strings.TrimSpace(content), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 CSV lines, got %d: %q", len(lines), content)
	}
	if lines[0] != "id,date,amount,category,description" {
		t.Errorf("unexpected header: %q", lines[0])
	}
	if !strings.HasPrefix(lines[1], "1,2026-10-10,1000,Food,Lunch") {
		t.Errorf("unexpected first row: %q", lines[1])
	}
	if !strings.Contains(lines[2], "2026-10-11,1500.5,Transport") {
		t.Errorf("unexpected second row: %q", lines[2])
	}
}

func TestImportTransactionsCSV(t *testing.T) {
	ctx := testCtx()
	ledgerService, _, repo := newTestService()

	if err := ledgerService.SetBudget(ctx, domain.Budget{Category: "Food", Limit: 100}); err != nil {
		t.Fatalf("SetBudget failed: %v", err)
	}

	data := "date,amount,category,description\n" +
		"2026-01-01,60,Food,ok\n" +
		"2026-01-02,abc,Food,bad amount\n" +
		"2026-01-03,50,Food,over limit\n"

	result, err := ledgerService.ImportTransactionsCSV(ctx, []byte(data))
	if err != nil {
		t.Fatalf("ImportTransactionsCSV failed: %v", err)
	}
	if result.Imported != 1 {
		t.Errorf("expected 1 imported, got %d", result.Imported)
	}
	if result.Failed != 2 {
		t.Errorf("expected 2 failed, got %d", result.Failed)
	}
	if len(result.Errors) != 2 {
		t.Fatalf("expected 2 errors, got %d: %+v", len(result.Errors), result.Errors)
	}

	byLine := make(map[int]string)
	for _, rowError := range result.Errors {
		byLine[rowError.Line] = rowError.Message
	}
	if byLine[3] != "amount must be a number" {
		t.Errorf("unexpected error for line 3: %q", byLine[3])
	}
	if byLine[4] != "budget exceeded" {
		t.Errorf("unexpected error for line 4: %q", byLine[4])
	}
	if len(repo.transactions) != 1 {
		t.Errorf("expected only valid row to be stored, got %d", len(repo.transactions))
	}
}

func TestImportTransactionsCSVHeaderError(t *testing.T) {
	ctx := testCtx()
	ledgerService, _, _ := newTestService()

	_, err := ledgerService.ImportTransactionsCSV(ctx, []byte("date,amount\n2026-01-01,10\n"))
	if err == nil {
		t.Fatal("expected header validation error, got nil")
	}
	var validationErr *domain.ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("expected domain.ValidationError, got %T: %v", err, err)
	}
	if !strings.Contains(validationErr.Error(), "csv header must contain columns") {
		t.Errorf("unexpected header error: %v", validationErr)
	}
}

func TestImportTransactionsCSVTooLarge(t *testing.T) {
	ctx := testCtx()
	ledgerService, _, _ := newTestService(service.Options{CSVWorkers: 2, CSVMaxBytes: 10})

	_, err := ledgerService.ImportTransactionsCSV(ctx, []byte("date,amount,category,description\n2026-01-01,1,Food,ok\n"))
	if !errors.Is(err, domain.ErrPayloadTooLarge) {
		t.Fatalf("expected domain.ErrPayloadTooLarge, got %v", err)
	}
}

func TestImportTransactionsCSVEmpty(t *testing.T) {
	ctx := testCtx()
	ledgerService, _, _ := newTestService()

	_, err := ledgerService.ImportTransactionsCSV(ctx, nil)
	if err == nil {
		t.Fatal("expected validation error for empty file, got nil")
	}
	var validationErr *domain.ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("expected domain.ValidationError, got %T: %v", err, err)
	}
}

func TestImportTransactionsCSVContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(testCtx())
	cancel()

	ledgerService, _, repo := newTestService()
	var builder strings.Builder
	builder.WriteString("date,amount,category,description\n")
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&builder, "2026-01-%02d,1,Food,row\n", i+1)
	}
	_, err := ledgerService.ImportTransactionsCSV(ctx, []byte(builder.String()))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if len(repo.transactions) != 0 {
		t.Errorf("no transactions must be stored on canceled context, got %d", len(repo.transactions))
	}
}

func TestImportTransactionsCSVMalformedQuoteDoesNotPanic(t *testing.T) {
	ctx := testCtx()
	ledgerService, _, _ := newTestService()

	// Незакрытая кавычка в первом поле: раньше FieldPos(0) паниковал.
	data := "date,amount,category\n\"oops,10,Food\n"
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("ImportTransactionsCSV panicked: %v", recovered)
		}
	}()
	_, err := ledgerService.ImportTransactionsCSV(ctx, []byte(data))
	if err == nil {
		t.Fatal("expected validation error for malformed CSV, got nil")
	}
	var validationErr *domain.ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("expected domain.ValidationError, got %T: %v", err, err)
	}
	if !strings.Contains(validationErr.Error(), "cannot read line") {
		t.Errorf("unexpected malformed csv error: %v", validationErr)
	}
}

func TestImportTransactionsCSVNaNRejected(t *testing.T) {
	ctx := testCtx()
	ledgerService, _, repo := newTestService()

	data := "date,amount,category,description\n" +
		"2026-01-01,NaN,Food,nan\n" +
		"2026-01-02,10,Food,ok\n"
	result, err := ledgerService.ImportTransactionsCSV(ctx, []byte(data))
	if err != nil {
		t.Fatalf("ImportTransactionsCSV failed: %v", err)
	}
	if result.Imported != 1 || result.Failed != 1 {
		t.Fatalf("expected imported=1 failed=1, got %d/%d (%+v)", result.Imported, result.Failed, result.Errors)
	}
	if len(result.Errors) != 1 || result.Errors[0].Line != 2 || !strings.Contains(result.Errors[0].Message, "finite") {
		t.Errorf("unexpected error for NaN row: %+v", result.Errors)
	}
	for _, transaction := range repo.transactions {
		if transaction.Amount != 10 {
			t.Errorf("NaN must not be stored, got transaction %+v", transaction)
		}
	}
}

// invalidatingTransactionRepository считает вызовы пакетной инвалидации.
type invalidatingTransactionRepository struct {
	*fakeTransactionRepository
	invalidations int
}

func (r *invalidatingTransactionRepository) InvalidateTransactions(_ context.Context) {
	r.invalidations++
}

func TestImportTransactionsCSVBumpsVersionOnce(t *testing.T) {
	ctx := testCtx()
	budgets := newFakeBudgetRepository()
	repo := &invalidatingTransactionRepository{
		fakeTransactionRepository: &fakeTransactionRepository{budgets: budgets},
	}
	ledgerService := service.New(budgets, repo, service.Options{CSVWorkers: 2, CSVMaxBytes: 1 << 20})

	data := "date,amount,category,description\n" +
		"2026-01-01,10,Food,one\n" +
		"2026-01-02,20,Food,two\n"
	result, err := ledgerService.ImportTransactionsCSV(ctx, []byte(data))
	if err != nil {
		t.Fatalf("ImportTransactionsCSV failed: %v", err)
	}
	if result.Imported != 2 {
		t.Fatalf("expected 2 imported, got %d", result.Imported)
	}
	if repo.invalidations != 1 {
		t.Errorf("expected one version bump for the whole import, got %d", repo.invalidations)
	}

	// Импорт без сохранённых строк не должен увеличивать версию.
	bad := "date,amount,category\n2026-01-03,abc,Food\n"
	result, err = ledgerService.ImportTransactionsCSV(ctx, []byte(bad))
	if err != nil {
		t.Fatalf("ImportTransactionsCSV with bad rows failed: %v", err)
	}
	if result.Imported != 0 || result.Failed != 1 {
		t.Fatalf("unexpected result for bad import: %+v", result)
	}
	if repo.invalidations != 1 {
		t.Errorf("empty import must not bump version, got %d calls", repo.invalidations)
	}
}

func TestImportTransactionsCSVConcurrent(t *testing.T) {
	ctx := testCtx()
	ledgerService, _, repo := newTestService(service.Options{CSVWorkers: 8, CSVMaxBytes: 1 << 20})

	var builder strings.Builder
	builder.WriteString("date,amount,category,description\n")
	const rows = 50
	for i := 0; i < rows; i++ {
		fmt.Fprintf(&builder, "2026-02-%02d,%d,Food,row-%d\n", i%28+1, i+1, i)
	}

	result, err := ledgerService.ImportTransactionsCSV(ctx, []byte(builder.String()))
	if err != nil {
		t.Fatalf("ImportTransactionsCSV failed: %v", err)
	}
	if result.Imported != rows {
		t.Errorf("expected %d imported, got %d", rows, result.Imported)
	}
	if result.Failed != 0 {
		t.Errorf("expected no failed rows, got %d (%+v)", result.Failed, result.Errors)
	}
	if len(repo.transactions) != rows {
		t.Errorf("expected %d stored transactions, got %d", rows, len(repo.transactions))
	}
}
