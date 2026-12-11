// Package domain содержит доменные сущности сервиса Auth и правила
// валидации учётных данных.
//
// Пакет не зависит от транспорта и хранилища: им пользуются слой сервиса
// и gRPC-транспорт, а реализация хранения находится в
// internal/auth/repository/pg.
package domain

import "time"

// User - зарегистрированный пользователь сервиса аутентификации.
//
// Поле PasswordHash хранит bcrypt-хеш пароля; сам пароль в доменной
// сущности не сохраняется.
type User struct {
	ID           int64
	Email        string
	PasswordHash string
	CreatedAt    time.Time
}
