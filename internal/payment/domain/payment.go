package domain

import (
	"time"
)

// PaymentStatus tracks the payment lifecycle.
type PaymentStatus string

const (
	PaymentStatusPending  PaymentStatus = "PENDING"
	PaymentStatusSuccess  PaymentStatus = "SUCCESS"
	PaymentStatusFailed   PaymentStatus = "FAILED"
	PaymentStatusExpired  PaymentStatus = "EXPIRED"
	PaymentStatusRefunded PaymentStatus = "REFUNDED"
)

// PaymentMethod enumerates supported payment providers.
type PaymentMethod string

const (
	MethodCreditCard   PaymentMethod = "credit_card"
	MethodEWallet      PaymentMethod = "e_wallet"
	MethodCOD          PaymentMethod = "cod"
	MethodBankTransfer PaymentMethod = "bank_transfer"
)

// Payment is the payment aggregate.
type Payment struct {
	ID              string        `db:"id"`
	OrderID         string        `db:"order_id"`
	UserID          string        `db:"user_id"`
	Amount          float64       `db:"amount"`
	Method          PaymentMethod `db:"method"`
	Status          PaymentStatus `db:"status"`
	GatewayRef      *string       `db:"gateway_ref"`       // external payment gateway transaction ID
	GatewayResponse *string       `db:"gateway_response"`  // raw webhook response
	FailureReason   *string       `db:"failure_reason"`
	IdempotencyKey  string        `db:"idempotency_key"`
	CreatedAt       time.Time     `db:"created_at"`
	UpdatedAt       time.Time     `db:"updated_at"`
	PaidAt          *time.Time    `db:"paid_at"`
	ExpiresAt       *time.Time    `db:"expires_at"`
}

// WebhookPayload is the incoming payment gateway callback.
type WebhookPayload struct {
	OrderID     string `json:"order_id"`
	GatewayRef  string `json:"gateway_ref"`
	Status      string `json:"status"` // "success" | "failed" | "expired"
	Amount      float64 `json:"amount"`
	Timestamp   string `json:"timestamp"`
	Signature   string `json:"signature"` // HMAC for validation
}

// CreatePaymentRequest is the input for initiating a payment.
type CreatePaymentRequest struct {
	OrderID  string        `json:"order_id" validate:"required,uuid4"`
	Method   PaymentMethod `json:"method" validate:"required,oneof=credit_card e_wallet cod bank_transfer"`
}

// Transaction is a double-entry bookkeeping ledger record.
type Transaction struct {
	ID          string    `db:"id"`
	PaymentID   string    `db:"payment_id"`
	EntryType   string    `db:"entry_type"` // "debit" | "credit"
	Account     string    `db:"account"`    // e.g. "payable", "revenue"
	Amount      float64   `db:"amount"`
	Description string    `db:"description"`
	CreatedAt   time.Time `db:"created_at"`
}
