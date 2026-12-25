package domain

import (
	"errors"
	"fmt"
	"maps"
)

// Standard API error codes matching PROJECT.md §3.
const (
	CodeInvalidJSON          = "INVALID_JSON"
	CodeBadRequest           = "BAD_REQUEST"
	CodeUnauthorized         = "UNAUTHORIZED"
	CodeInvalidCredentials   = "INVALID_CREDENTIALS"
	CodeSessionExpired       = "SESSION_EXPIRED"
	CodeForbidden            = "FORBIDDEN"
	CodeNotFound             = "NOT_FOUND"
	CodeEmailAlreadyExists   = "EMAIL_ALREADY_EXISTS"
	CodeDuplicateRelation    = "DUPLICATE_RELATION"
	CodePayloadTooLarge      = "PAYLOAD_TOO_LARGE"
	CodeUnsupportedImageType = "UNSUPPORTED_IMAGE_TYPE"
	CodeValidationError      = "VALIDATION_ERROR"
	CodeInvalidURL           = "INVALID_URL"
	CodeRelationCycle        = "RELATION_CYCLE"
	CodeTaskCycle            = "TASK_CYCLE"
	CodeRateLimited          = "RATE_LIMITED"
	CodeInternalError        = "INTERNAL_ERROR"
)

// AppError represents a structured domain/API error mapped to an HTTP status and error code.
type AppError struct {
	Status  int               `json:"-"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Details map[string]string `json:"details,omitempty"`
	Cause   error             `json:"-"`
}

// Error implements the error interface.
func (e *AppError) Error() string {
	if e == nil {
		return ""
	}
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Unwrap returns the underlying internal error cause for errors.Is / errors.As.
func (e *AppError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// WithDetail attaches a field-level validation detail and returns e.
func (e *AppError) WithDetail(field, reason string) *AppError {
	if e.Details == nil {
		e.Details = make(map[string]string)
	}
	e.Details[field] = reason
	return e
}

// WithCause attaches an internal cause error (never serialized in HTTP JSON) and returns e.
func (e *AppError) WithCause(err error) *AppError {
	e.Cause = err
	return e
}

// AsAppError extracts an *AppError from err if present in the error chain.
func AsAppError(err error) (*AppError, bool) {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr, true
	}
	return nil, false
}

func cloneDetails(details map[string]string) map[string]string {
	if len(details) == 0 {
		return nil
	}
	return maps.Clone(details)
}

func defaultMsg(msg, fallback string) string {
	if msg == "" {
		return fallback
	}
	return msg
}

func ErrInvalidJSON(msg string) *AppError {
	return &AppError{
		Status:  400,
		Code:    CodeInvalidJSON,
		Message: defaultMsg(msg, "El cuerpo JSON no es válido"),
	}
}

func ErrBadRequest(msg string, details map[string]string) *AppError {
	return &AppError{
		Status:  400,
		Code:    CodeBadRequest,
		Message: defaultMsg(msg, "Solicitud inválida"),
		Details: cloneDetails(details),
	}
}

func ErrUnauthorized(msg string) *AppError {
	return &AppError{
		Status:  401,
		Code:    CodeUnauthorized,
		Message: defaultMsg(msg, "Autenticación requerida"),
	}
}

func ErrInvalidCredentials() *AppError {
	return &AppError{
		Status:  401,
		Code:    CodeInvalidCredentials,
		Message: "Credenciales inválidas",
	}
}

func ErrSessionExpired() *AppError {
	return &AppError{
		Status:  401,
		Code:    CodeSessionExpired,
		Message: "La sesión ha expirado por inactividad",
	}
}

func ErrForbidden(msg string) *AppError {
	return &AppError{
		Status:  403,
		Code:    CodeForbidden,
		Message: defaultMsg(msg, "Acceso denegado"),
	}
}

func ErrNotFound(msg string) *AppError {
	return &AppError{
		Status:  404,
		Code:    CodeNotFound,
		Message: defaultMsg(msg, "Recurso no encontrado"),
	}
}

func ErrEmailAlreadyExists() *AppError {
	return &AppError{
		Status:  409,
		Code:    CodeEmailAlreadyExists,
		Message: "Ya existe una cuenta registrada con este correo electrónico",
		Details: map[string]string{"email": "already_exists"},
	}
}

func ErrDuplicateRelation() *AppError {
	return &AppError{
		Status:  409,
		Code:    CodeDuplicateRelation,
		Message: "La relación entre estas tarjetas ya existe",
	}
}

func ErrPayloadTooLarge(msg string) *AppError {
	return &AppError{
		Status:  413,
		Code:    CodePayloadTooLarge,
		Message: defaultMsg(msg, "El contenido excede el tamaño máximo permitido"),
	}
}

func ErrUnsupportedImageType(msg string) *AppError {
	return &AppError{
		Status:  415,
		Code:    CodeUnsupportedImageType,
		Message: defaultMsg(msg, "Tipo de imagen no soportado; usa PNG, JPEG, GIF o WEBP"),
	}
}

func ErrValidation(msg string, details map[string]string) *AppError {
	return &AppError{
		Status:  422,
		Code:    CodeValidationError,
		Message: defaultMsg(msg, "Error de validación"),
		Details: cloneDetails(details),
	}
}

func ErrInvalidURL(msg string, details map[string]string) *AppError {
	return &AppError{
		Status:  422,
		Code:    CodeInvalidURL,
		Message: defaultMsg(msg, "La URL proporcionada no es válida"),
		Details: cloneDetails(details),
	}
}

func ErrRelationCycle(msg string) *AppError {
	return &AppError{
		Status:  422,
		Code:    CodeRelationCycle,
		Message: defaultMsg(msg, "La relación crearía un ciclo no permitido"),
	}
}

func ErrTaskCycle(msg string) *AppError {
	return &AppError{
		Status:  422,
		Code:    CodeTaskCycle,
		Message: defaultMsg(msg, "La jerarquía de tareas no es válida o excede la profundidad máxima"),
	}
}

func ErrRateLimited(msg string) *AppError {
	return &AppError{
		Status:  429,
		Code:    CodeRateLimited,
		Message: defaultMsg(msg, "Demasiados intentos; inténtalo de nuevo más tarde"),
	}
}

func ErrInternal(cause error) *AppError {
	return &AppError{
		Status:  500,
		Code:    CodeInternalError,
		Message: "Error interno del servidor",
		Cause:   cause,
	}
}
