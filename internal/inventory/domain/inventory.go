package domain

import (
	"time"
)

// StockReservationStatus tracks the lifecycle of a stock reservation.
type StockReservationStatus string

const (
	ReservationStatusReserved  StockReservationStatus = "RESERVED"
	ReservationStatusCommitted StockReservationStatus = "COMMITTED"
	ReservationStatusReleased  StockReservationStatus = "RELEASED"
	ReservationStatusExpired   StockReservationStatus = "EXPIRED"
)

// StockChangeReason enumerates why stock changed.
type StockChangeReason string

const (
	ReasonPurchase   StockChangeReason = "PURCHASE"
	ReasonRestock    StockChangeReason = "RESTOCK"
	ReasonAdjustment StockChangeReason = "ADJUSTMENT"
	ReasonReturned   StockChangeReason = "RETURNED"
	ReasonExpired    StockChangeReason = "RESERVATION_EXPIRED"
)

// Stock tracks the current inventory for a variant SKU.
type Stock struct {
	ID        string    `db:"id"`
	VariantID string    `db:"variant_id"`
	Quantity  int       `db:"quantity"`
	Reserved  int       `db:"reserved"`
	UpdatedAt time.Time `db:"updated_at"`
}

// Available returns the quantity available for purchase.
func (s *Stock) Available() int {
	avail := s.Quantity - s.Reserved
	if avail < 0 {
		return 0
	}
	return avail
}

// StockReservation tracks a reservation associated with a cart or order.
type StockReservation struct {
	ID         string                 `db:"id"`
	VariantID  string                 `db:"variant_id"`
	OrderID    string                 `db:"order_id"`
	Quantity   int                    `db:"quantity"`
	Status     StockReservationStatus `db:"status"`
	ExpiresAt  time.Time              `db:"expires_at"`
	CreatedAt  time.Time              `db:"created_at"`
	UpdatedAt  time.Time              `db:"updated_at"`
}

// IsExpired checks if the reservation TTL has elapsed.
func (r *StockReservation) IsExpired() bool {
	return time.Now().After(r.ExpiresAt)
}

// StockHistory is the immutable audit log for every stock movement.
type StockHistory struct {
	ID        string            `db:"id"`
	VariantID string            `db:"variant_id"`
	Delta     int               `db:"delta"` // positive = increase, negative = decrease
	Reason    StockChangeReason `db:"reason"`
	Reference string            `db:"reference"` // order_id, restock_id etc.
	CreatedAt time.Time         `db:"created_at"`
	CreatedBy string            `db:"created_by"`
}

// ReserveRequest is the input for reserving stock (add-to-cart).
type ReserveRequest struct {
	VariantID string `json:"variant_id" validate:"required,uuid4"`
	OrderID   string `json:"order_id" validate:"required,uuid4"`
	Quantity  int    `json:"quantity" validate:"required,gte=1"`
}

// CommitRequest confirms a reservation (on payment success).
type CommitRequest struct {
	ReservationID string `json:"reservation_id" validate:"required,uuid4"`
}

// ReleaseRequest releases a reservation (on cancellation).
type ReleaseRequest struct {
	ReservationID string `json:"reservation_id" validate:"required,uuid4"`
	Reason        StockChangeReason
}

// AdjustStockRequest is the input for manual stock adjustment.
type AdjustStockRequest struct {
	VariantID string `json:"variant_id" validate:"required,uuid4"`
	Delta     int    `json:"delta" validate:"required"`
	Reason    string `json:"reason" validate:"required"`
}

// LowStockThreshold triggers an alert event when stock falls below this.
const LowStockThreshold = 10

// ReservationTTL is the duration a stock reservation is held (add-to-cart).
const ReservationTTL = 15 * time.Minute
