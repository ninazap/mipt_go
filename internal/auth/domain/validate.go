package domain

import (
	"net/mail"
	"strings"
)

// Ограничения длины пароля.
//
// Максимум в 72 байта задаёт bcrypt: более длинный пароль
// bcrypt.GenerateFromPassword не принимает.
const (
	minPasswordLength = 8
	maxPasswordLength = 72
)

// NormalizeEmail приводит email к каноническому виду: убирает пробельные
// символы по краям и переводит в нижний регистр. В этом же виде email
// сохраняется в базе, поэтому уникальность адреса не зависит от регистра.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// ValidateEmail проверяет, что email непустой и похож на адрес электронной
// почты. Проверка намеренно простая: адрес разбирается через net/mail и
// должен совпадать с исходной строкой, что отсекает формы вида
// "Имя <user@example.com>" и прочие составные записи.
func ValidateEmail(email string) error {
	if email == "" {
		return newValidationError("email is invalid")
	}
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email {
		return newValidationError("email is invalid")
	}
	return nil
}

// ValidatePassword проверяет длину пароля: не короче восьми символов и не
// длиннее 72 байт (ограничение bcrypt).
func ValidatePassword(password string) error {
	if len(password) < minPasswordLength {
		return newValidationError("password must be at least 8 characters")
	}
	if len(password) > maxPasswordLength {
		return newValidationError("password must be at most 72 bytes")
	}
	return nil
}
