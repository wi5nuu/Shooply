package errors

import (
	"errors"
	"fmt"
	"net/http"
)

// ErrorCode represents a machine-readable error identifier.
type ErrorCode string

const (
	// Auth errors
	ErrCodeUnauthorized      ErrorCode = "UNAUTHORIZED"
	ErrCodeForbidden         ErrorCode = "FORBIDDEN"
	ErrCodeInvalidToken      ErrorCode = "INVALID_TOKEN"
	ErrCodeTokenExpired      ErrorCode = "TOKEN_EXPIRED"
	ErrCodeInvalidCredentials ErrorCode = "INVALID_CREDENTIALS"
	ErrCodeAccountLocked     ErrorCode = "ACCOUNT_LOCKED"
	ErrCodeEmailNotVerified  ErrorCode = "EMAIL_NOT_VERIFIED"
	ErrCodeEmailTaken        ErrorCode = "EMAIL_TAKEN"
	ErrCodeUserNotFound      ErrorCode = "USER_NOT_FOUND"

	// Resource errors
	ErrCodeNotFound      ErrorCode = "NOT_FOUND"
	ErrCodeAlreadyExists ErrorCode = "ALREADY_EXISTS"
	ErrCodeConflict      ErrorCode = "CONFLICT"

	// Validation errors
	ErrCodeValidation    ErrorCode = "VALIDATION_ERROR"
	ErrCodeBadRequest    ErrorCode = "BAD_REQUEST"
	ErrCodeInvalidInput  ErrorCode = "INVALID_INPUT"

	// Business logic errors
	ErrCodeInsufficientStock     ErrorCode = "INSUFFICIENT_STOCK"
	ErrCodeStockReservationFailed ErrorCode = "STOCK_RESERVATION_FAILED"
	ErrCodeOrderNotCancellable   ErrorCode = "ORDER_NOT_CANCELLABLE"
	ErrCodeInvalidOrderState     ErrorCode = "INVALID_ORDER_STATE"
	ErrCodePaymentFailed         ErrorCode = "PAYMENT_FAILED"
	ErrCodeVoucherInvalid        ErrorCode = "VOUCHER_INVALID"
	ErrCodeVoucherExpired        ErrorCode = "VOUCHER_EXPIRED"
	ErrCodeCartEmpty             ErrorCode = "CART_EMPTY"
	ErrCodePriceMismatch         ErrorCode = "PRICE_MISMATCH"
	ErrCodeOwnershipViolation    ErrorCode = "OWNERSHIP_VIOLATION"

	// Rate limiting
	ErrCodeRateLimitExceeded ErrorCode = "RATE_LIMIT_EXCEEDED"

	// System errors
	ErrCodeInternal        ErrorCode = "INTERNAL_ERROR"
	ErrCodeServiceUnavailable ErrorCode = "SERVICE_UNAVAILABLE"
	ErrCodeTimeout         ErrorCode = "TIMEOUT"
	ErrCodeIdempotencyConflict ErrorCode = "IDEMPOTENCY_CONFLICT"
)

// HTTPStatus maps error codes to HTTP status codes deterministically.
var httpStatusMap = map[ErrorCode]int{
	ErrCodeUnauthorized:           http.StatusUnauthorized,
	ErrCodeForbidden:              http.StatusForbidden,
	ErrCodeInvalidToken:           http.StatusUnauthorized,
	ErrCodeTokenExpired:           http.StatusUnauthorized,
	ErrCodeInvalidCredentials:     http.StatusUnauthorized,
	ErrCodeAccountLocked:          http.StatusForbidden,
	ErrCodeEmailNotVerified:       http.StatusForbidden,
	ErrCodeEmailTaken:             http.StatusConflict,
	ErrCodeUserNotFound:           http.StatusNotFound,
	ErrCodeNotFound:               http.StatusNotFound,
	ErrCodeAlreadyExists:          http.StatusConflict,
	ErrCodeConflict:               http.StatusConflict,
	ErrCodeValidation:             http.StatusUnprocessableEntity,
	ErrCodeBadRequest:             http.StatusBadRequest,
	ErrCodeInvalidInput:           http.StatusBadRequest,
	ErrCodeInsufficientStock:      http.StatusConflict,
	ErrCodeStockReservationFailed: http.StatusConflict,
	ErrCodeOrderNotCancellable:    http.StatusConflict,
	ErrCodeInvalidOrderState:      http.StatusConflict,
	ErrCodePaymentFailed:          http.StatusPaymentRequired,
	ErrCodeVoucherInvalid:         http.StatusBadRequest,
	ErrCodeVoucherExpired:         http.StatusBadRequest,
	ErrCodeCartEmpty:              http.StatusBadRequest,
	ErrCodePriceMismatch:          http.StatusConflict,
	ErrCodeOwnershipViolation:     http.StatusForbidden,
	ErrCodeRateLimitExceeded:      http.StatusTooManyRequests,
	ErrCodeInternal:               http.StatusInternalServerError,
	ErrCodeServiceUnavailable:     http.StatusServiceUnavailable,
	ErrCodeTimeout:                http.StatusGatewayTimeout,
	ErrCodeIdempotencyConflict:    http.StatusConflict,
}

// AppError is the standard application error type.
type AppError struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
	Details any       `json:"details,omitempty"`
	Err     error     `json:"-"` // Internal cause, never exposed to clients
}

func (e *AppError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("[%s] %s: %v", e.Code, e.Message, e.Err)
	}
	return fmt.Sprintf("[%s] %s", e.Code, e.Message)
}

func (e *AppError) Unwrap() error {
	return e.Err
}

// HTTPStatus returns the appropriate HTTP status code for this error.
func (e *AppError) HTTPStatus() int {
	if status, ok := httpStatusMap[e.Code]; ok {
		return status
	}
	return http.StatusInternalServerError
}

// New creates a new AppError.
func New(code ErrorCode, message string) *AppError {
	return &AppError{Code: code, Message: message}
}

// Wrap wraps an existing error into an AppError.
func Wrap(code ErrorCode, message string, err error) *AppError {
	return &AppError{Code: code, Message: message, Err: err}
}

// WithDetails attaches structured details to an AppError.
func (e *AppError) WithDetails(details any) *AppError {
	e.Details = details
	return e
}

// ValidationError creates a validation error with field-level details.
type ValidationDetail struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func NewValidationError(details []ValidationDetail) *AppError {
	return &AppError{
		Code:    ErrCodeValidation,
		Message: "Request validation failed",
		Details: details,
	}
}

// IsAppError checks if an error is an AppError with the given code.
func IsAppError(err error, code ErrorCode) bool {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr.Code == code
	}
	return false
}

// As extracts the AppError from the error chain.
func As(err error) (*AppError, bool) {
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr, true
	}
	return nil, false
}

// Common constructors for frequently used errors.
var (
	ErrNotFound           = New(ErrCodeNotFound, "Resource not found")
	ErrUnauthorized       = New(ErrCodeUnauthorized, "Authentication required")
	ErrForbidden          = New(ErrCodeForbidden, "Access denied")
	ErrInternal           = New(ErrCodeInternal, "Internal server error")
	ErrRateLimitExceeded  = New(ErrCodeRateLimitExceeded, "Too many requests, please try again later")
	ErrInsufficientStock  = New(ErrCodeInsufficientStock, "Insufficient stock available")
	ErrCartEmpty          = New(ErrCodeCartEmpty, "Cart is empty")
)
