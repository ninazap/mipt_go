package domain

import "time"

// DateLayout - формат дат в HTTP API, CSV и отчётах.
const DateLayout = "2006-01-02"

// ParseDate разбирает дату в формате YYYY-MM-DD.
func ParseDate(value string) (time.Time, error) {
	return time.Parse(DateLayout, value)
}
