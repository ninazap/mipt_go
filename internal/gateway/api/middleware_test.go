package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/ninazap/mipt_go/contracts/ledgerpb"
)

func TestBearerToken(t *testing.T) {
	cases := []struct {
		name      string
		header    string
		wantToken string
		wantOK    bool
	}{
		{"valid", "Bearer token-value", "token-value", true},
		{"lowercase scheme", "bearer token-value", "token-value", true},
		{"surrounding spaces", "  Bearer   token-value  ", "token-value", true},
		{"wrong scheme", "Basic token-value", "", false},
		{"missing token", "Bearer", "", false},
		{"empty token", "Bearer   ", "", false},
		{"empty header", "", "", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			tokenValue, ok := bearerToken(testCase.header)
			if ok != testCase.wantOK {
				t.Fatalf("expected ok=%v, got %v", testCase.wantOK, ok)
			}
			if tokenValue != testCase.wantToken {
				t.Errorf("expected token %q, got %q", testCase.wantToken, tokenValue)
			}
		})
	}
}

func TestRequireAuth_ExpiredToken(t *testing.T) {
	env := newTestEnv(t)

	recorder := env.do(t, http.MethodGet, "/api/budgets", nil, signExpiredToken(t))
	assertStatus(t, recorder, http.StatusUnauthorized)
	assertErrorBody(t, recorder, "unauthorized")
}

func TestRequireAuth_ClaimsInContext(t *testing.T) {
	env := newTestEnv(t)
	var gotUserID int64
	var gotEmail string
	env.ledger.listBudgets = func(ctx context.Context, _ *ledgerpb.ListBudgetsRequest) (*ledgerpb.ListBudgetsResponse, error) {
		gotUserID, _ = UserIDFromContext(ctx)
		gotEmail, _ = EmailFromContext(ctx)
		return &ledgerpb.ListBudgetsResponse{}, nil
	}

	recorder := env.doAuthorized(t, http.MethodGet, "/api/budgets", nil)
	assertStatus(t, recorder, http.StatusOK)
	if gotUserID != testJWTUserID {
		t.Errorf("expected user id %d in context, got %d", testJWTUserID, gotUserID)
	}
	if gotEmail != testJWTEmail {
		t.Errorf("expected email %q in context, got %q", testJWTEmail, gotEmail)
	}
}
