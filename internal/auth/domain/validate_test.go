package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/ninazap/mipt_go/internal/auth/domain"
)

func TestNormalizeEmail(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"регистр приводится к нижнему", "User@Example.COM", "user@example.com"},
		{"пробелы по краям обрезаются", "  user@example.com\t\n", "user@example.com"},
		{"нормализованный адрес не меняется", "user@example.com", "user@example.com"},
		{"строка из пробелов", "   ", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := domain.NormalizeEmail(tt.input); got != tt.want {
				t.Errorf("NormalizeEmail(%q) = %q, ожидали %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestValidateEmail(t *testing.T) {
	tests := []struct {
		name        string
		email       string
		wantMessage string
	}{
		{"корректный адрес", "user@example.com", ""},
		{"поддомен в адресе", "user@mail.example.com", ""},
		{"точка и плюс в локальной части", "first.last+tag@example.com", ""},
		{"пустой адрес", "", "email is invalid"},
		{"нет символа @", "usermail.com", "email is invalid"},
		{"нет домена", "user@", "email is invalid"},
		{"составной адрес с именем", "User <user@example.com>", "email is invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := domain.ValidateEmail(tt.email)
			if tt.wantMessage == "" {
				if err != nil {
					t.Fatalf("ValidateEmail(%q) вернул ошибку: %v", tt.email, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ValidateEmail(%q) не вернул ошибку, ожидали %q", tt.email, tt.wantMessage)
			}

			var validationErr *domain.ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("ожидали *domain.ValidationError, получили %T: %v", err, err)
			}
			if validationErr.Message != tt.wantMessage {
				t.Errorf("сообщение = %q, ожидали %q", validationErr.Message, tt.wantMessage)
			}
			if err.Error() != tt.wantMessage {
				t.Errorf("Error() = %q, ожидали %q", err.Error(), tt.wantMessage)
			}
		})
	}
}

func TestValidatePassword(t *testing.T) {
	tests := []struct {
		name        string
		password    string
		wantMessage string
	}{
		{"ровно восемь символов", "12345678", ""},
		{"пароль длиннее минимума", "secret123", ""},
		{"юникодный пароль", "пароль123", ""},
		{"максимальная длина bcrypt", strings.Repeat("a", 72), ""},
		{"пустой пароль", "", "password must be at least 8 characters"},
		{"семь символов", "1234567", "password must be at least 8 characters"},
		{"длиннее лимита bcrypt", strings.Repeat("a", 73), "password must be at most 72 bytes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := domain.ValidatePassword(tt.password)
			if tt.wantMessage == "" {
				if err != nil {
					t.Fatalf("ValidatePassword длина %d вернул ошибку: %v", len(tt.password), err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ValidatePassword длина %d не вернул ошибку, ожидали %q", len(tt.password), tt.wantMessage)
			}
			if err.Error() != tt.wantMessage {
				t.Errorf("сообщение = %q, ожидали %q", err.Error(), tt.wantMessage)
			}
		})
	}
}

// TestNormalizedEmailPassesValidation проверяет связку нормализации
// и валидации: email в произвольном регистре и с пробелами по краям
// после нормализации считается корректным.
func TestNormalizedEmailPassesValidation(t *testing.T) {
	normalized := domain.NormalizeEmail("  User@Example.COM ")
	if err := domain.ValidateEmail(normalized); err != nil {
		t.Fatalf("ValidateEmail(NormalizeEmail(...)) вернул ошибку: %v", err)
	}
}
