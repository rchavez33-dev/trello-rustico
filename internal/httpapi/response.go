package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"trello-rustico/internal/domain"
)

// ErrorEnvelope is the uniform JSON error response wrapper matching PROJECT.md §3.
type ErrorEnvelope struct {
	Error ErrorBody `json:"error"`
}

// ErrorBody holds the machine-readable error code, message, optional field details, and request ID.
type ErrorBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Details   any    `json:"details,omitempty"`
	RequestID string `json:"request_id"`
}

// WriteJSON marshals payload before writing HTTP headers so encoding errors never corrupt status.
func WriteJSON(w http.ResponseWriter, status int, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"code":"INTERNAL_ERROR","message":"Error interno del servidor","request_id":""}}` + "\n"))
		return
	}
	data = append(data, '\n')
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// WriteError writes a sanitized uniform JSON error envelope for err.
// Non-AppError errors are never exposed and always return 500 INTERNAL_ERROR.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	reqID := ""
	if r != nil {
		reqID = RequestIDFromContext(r.Context())
	}

	status := http.StatusInternalServerError
	body := ErrorBody{
		Code:      domain.CodeInternalError,
		Message:   "Error interno del servidor",
		RequestID: reqID,
	}

	if appErr, ok := domain.AsAppError(err); ok {
		status = appErr.Status
		if status < 400 || status > 599 {
			status = http.StatusInternalServerError
		}
		body.Code = appErr.Code
		body.Message = appErr.Message
		if len(appErr.Details) > 0 {
			body.Details = appErr.Details
		}
	}

	WriteJSON(w, status, ErrorEnvelope{Error: body})
}

// DecodeJSON strictly decodes a single JSON value from r.Body enforcing maxBytes
// and rejecting empty bodies, syntax/type errors, and trailing garbage.
func DecodeJSON(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) error {
	if r == nil || r.Body == nil {
		return domain.ErrInvalidJSON("El cuerpo JSON no puede estar vacío")
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxJSONBytes
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)

	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return domain.ErrPayloadTooLarge("El cuerpo excede el tamaño máximo permitido")
		}
		return domain.ErrInvalidJSON("El cuerpo JSON no es válido")
	}

	// Ensure there are no trailing JSON tokens or garbage after the primary value.
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return domain.ErrPayloadTooLarge("El cuerpo excede el tamaño máximo permitido")
		}
		return domain.ErrInvalidJSON("El cuerpo JSON contiene contenido adicional no permitido")
	}

	return nil
}
