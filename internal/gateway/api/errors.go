package api

import (
	"encoding/json"
	"log"
	"net/http"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	// serviceLedger - имя сервиса в текстах ошибок 503.
	serviceLedger = "ledger"
	// serviceAuth - имя сервиса в текстах ошибок 503.
	serviceAuth = "auth"
)

// writeJSON отправляет JSON-ответ с заданным HTTP-статусом.
func writeJSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("gateway: failed to encode json response: %v", err)
	}
}

// writeError отправляет ошибку в едином формате {"error": "..."}.
func writeError(w http.ResponseWriter, statusCode int, message string) {
	writeJSON(w, statusCode, ErrorResponse{Error: message})
}

// writeGRPCError переводит gRPC-код в HTTP-статус и единый формат ошибки.
//
// service нужен для текста 503, importRequest - чтобы отличить превышение
// лимита CSV (413) от прочих ResourceExhausted (500).
func writeGRPCError(w http.ResponseWriter, err error, service string, importRequest bool) {
	grpcStatus := status.Convert(err)
	switch grpcStatus.Code() {
	case codes.InvalidArgument:
		writeError(w, http.StatusBadRequest, nonEmpty(grpcStatus.Message(), "invalid argument"))
	case codes.Unauthenticated:
		writeError(w, http.StatusUnauthorized, nonEmpty(grpcStatus.Message(), "unauthorized"))
	case codes.NotFound:
		writeError(w, http.StatusNotFound, nonEmpty(grpcStatus.Message(), "not found"))
	case codes.FailedPrecondition:
		// Единственное доменное условие FailedPrecondition в контракте -
		// превышение бюджета (docs/api-contract.md).
		writeError(w, http.StatusConflict, "budget exceeded")
	case codes.AlreadyExists:
		if service == serviceAuth {
			writeError(w, http.StatusConflict, "email already registered")
			return
		}
		writeError(w, http.StatusConflict, nonEmpty(grpcStatus.Message(), "conflict"))
	case codes.ResourceExhausted:
		if importRequest {
			writeError(w, http.StatusRequestEntityTooLarge, nonEmpty(grpcStatus.Message(), "csv file too large"))
			return
		}
		writeError(w, http.StatusInternalServerError, "internal server error")
	case codes.Unavailable:
		writeError(w, http.StatusServiceUnavailable, service+" service unavailable")
	case codes.DeadlineExceeded:
		writeError(w, http.StatusGatewayTimeout, "deadline exceeded")
	default:
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

// writeLedgerError логирует ошибку вызова Ledger и отдаёт HTTP-ответ
// по gRPC-коду.
func writeLedgerError(w http.ResponseWriter, r *http.Request, err error, importRequest bool) {
	log.Printf("gateway: ledger %s %s failed: %v", r.Method, r.URL.Path, err)
	writeGRPCError(w, err, serviceLedger, importRequest)
}

// writeAuthError логирует ошибку вызова Auth и отдаёт HTTP-ответ по gRPC-коду.
func writeAuthError(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("gateway: auth %s %s failed: %v", r.Method, r.URL.Path, err)
	writeGRPCError(w, err, serviceAuth, false)
}

// nonEmpty возвращает value, если оно непустое, иначе fallback.
func nonEmpty(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
