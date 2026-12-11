package domain

import "errors"

var (
	// ErrEmailAlreadyExists - email уже зарегистрирован другим пользователем.
	ErrEmailAlreadyExists = errors.New("email already exists")

	// ErrInvalidCredentials - неверная пара email/пароль при входе.
	ErrInvalidCredentials = errors.New("invalid credentials")
)

// ValidationError - ошибка валидации учётных данных.
//
// Error возвращает текст правила без служебных префиксов: gRPC-слой
// передаёт его клиенту как сообщение InvalidArgument, чтобы Gateway отдал
// в HTTP поле error с понятным текстом.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// newValidationError создаёт ошибку валидации с текстом нарушенного правила.
func newValidationError(message string) error {
	return &ValidationError{Message: message}
}
