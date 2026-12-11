package domain

import (
	"strings"
	"testing"
)

func TestTransactionValidate(t *testing.T) {
	tests := []struct {
		name    string
		tx      Transaction
		wantErr bool
		errMsg  string
	}{
		{"valid transaction", Transaction{Amount: 100.0, Category: "Food", Description: "Lunch"}, false, ""},
		{"zero amount", Transaction{Amount: 0, Category: "Food", Description: "Test"}, true, "transaction amount must be greater than zero"},
		{"negative amount", Transaction{Amount: -50.0, Category: "Food", Description: "Test"}, true, "transaction amount must be greater than zero"},
		{"empty category", Transaction{Amount: 100.0, Category: "", Description: "Test"}, true, "transaction category cannot be empty"},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.tx.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr && err != nil && !strings.Contains(err.Error(), tt.errMsg) {
				t.Errorf("Validate() error = %v, want error containing %q", err, tt.errMsg)
			}
		})
	}
}

func TestBudgetValidate(t *testing.T) {
	tests := []struct {
		name    string
		budget  Budget
		wantErr bool
		errMsg  string
	}{
		{"valid budget", Budget{Category: "Food", Limit: 5000.0, Period: "month"}, false, ""},
		{"zero limit", Budget{Category: "Food", Limit: 0, Period: "month"}, true, "budget limit must be positive"},
		{"negative limit", Budget{Category: "Food", Limit: -100.0, Period: "month"}, true, "budget limit must be positive"},
		{"empty category", Budget{Category: "", Limit: 5000.0, Period: "month"}, true, "budget category cannot be empty"},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.budget.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr && err != nil && !strings.Contains(err.Error(), tt.errMsg) {
				t.Errorf("Validate() error = %v, want error containing %q", err, tt.errMsg)
			}
		})
	}
}
