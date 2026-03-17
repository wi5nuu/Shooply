package domain

import (
	"time"
)

// OrderStatus defines the state machine for order lifecycle.
type OrderStatus string

const (
	OrderStatusPending        OrderStatus = "PENDING"
	OrderStatusPaymentPending OrderStatus = "PAYMENT_PENDING"
	OrderStatusPaid           OrderStatus = "PAID"
	OrderStatusProcessing     OrderStatus = "PROCESSING"
	OrderStatusShipped        OrderStatus = "SHIPPED"
	OrderStatusDelivered      OrderStatus = "DELIVERED"
	OrderStatusCompleted      OrderStatus = "COMPLETED"
	OrderStatusCancelled      OrderStatus = "CANCELLED"
	OrderStatusRefundPending  OrderStatus = "REFUND_PENDING"
	OrderStatusRefunded       OrderStatus = "REFUNDED"
)

// validTransitions defines allowed state transitions.
var validTransitions = map[OrderStatus][]OrderStatus{
	OrderStatusPending:        {OrderStatusPaymentPending, OrderStatusCancelled},
	OrderStatusPaymentPending: {OrderStatusPaid, OrderStatusCancelled},
	OrderStatusPaid:           {OrderStatusProcessing, OrderStatusRefundPending},
	OrderStatusProcessing:     {OrderStatusShipped, OrderStatusCancelled},
	OrderStatusShipped:        {OrderStatusDelivered},
	OrderStatusDelivered:      {OrderStatusCompleted, OrderStatusRefundPending},
	OrderStatusCompleted:      {},
	OrderStatusCancelled:      {},
	OrderStatusRefundPending:  {OrderStatusRefunded},
	OrderStatusRefunded:       {},
}

// CanTransition checks if a state transition is valid.
func (s OrderStatus) CanTransition(next OrderStatus) bool {
	for _, allowed := range validTransitions[s] {
		if allowed == next {
			return true
		}
	}
	return false
}

// Order is the order aggregate root.
type Order struct {
	ID             string      `db:"id"`
	UserID         string      `db:"user_id"`
	SellerID       string      `db:"seller_id"`
	ParentOrderID  *string     `db:"parent_order_id"` // for multi-seller splits
	Status         OrderStatus `db:"status"`
	SubTotal       float64     `db:"sub_total"`
	ShippingFee    float64     `db:"shipping_fee"`
	DiscountAmount float64     `db:"discount_amount"`
	TotalAmount    float64     `db:"total_amount"`
	VoucherCode    *string     `db:"voucher_code"`
	CancelReason   *string     `db:"cancel_reason"`
	IdempotencyKey string      `db:"idempotency_key"`
	CreatedAt      time.Time   `db:"created_at"`
	UpdatedAt      time.Time   `db:"updated_at"`
	PaidAt         *time.Time  `db:"paid_at"`
	ShippedAt      *time.Time  `db:"shipped_at"`
	DeliveredAt    *time.Time  `db:"delivered_at"`
	CompletedAt    *time.Time  `db:"completed_at"`
	CancelledAt    *time.Time  `db:"cancelled_at"`

	// Relations
	Items []OrderItem `db:"-"`
}

// Transition moves the order to a new status with validation.
func (o *Order) Transition(next OrderStatus) error {
	if !o.Status.CanTransition(next) {
		return newInvalidTransitionError(o.Status, next)
	}
	o.Status = next
	o.UpdatedAt = time.Now().UTC()
	return nil
}

// OrderItem is a snapshot of a product variant at checkout time.
type OrderItem struct {
	ID          string    `db:"id"`
	OrderID     string    `db:"order_id"`
	ProductID   string    `db:"product_id"`
	VariantID   string    `db:"variant_id"`
	ProductName string    `db:"product_name"`
	VariantName string    `db:"variant_name"`
	Quantity    int       `db:"quantity"`
	UnitPrice   float64   `db:"unit_price"` // price snapshot at checkout
	TotalPrice  float64   `db:"total_price"`
	CreatedAt   time.Time `db:"created_at"`
}

// CartItem is a Redis-backed cart entry.
type CartItem struct {
	ProductID   string  `json:"product_id"`
	VariantID   string  `json:"variant_id"`
	ProductName string  `json:"product_name"`
	VariantName string  `json:"variant_name"`
	Quantity    int     `json:"quantity"`
	UnitPrice   float64 `json:"unit_price"`
	SellerID    string  `json:"seller_id"`
	ImageURL    string  `json:"image_url,omitempty"`
}

// Cart is the Redis-backed cart aggregate.
type Cart struct {
	UserID    string     `json:"user_id"`
	Items     []CartItem `json:"items"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// Total calculates the cart subtotal.
func (c *Cart) Total() float64 {
	var total float64
	for _, item := range c.Items {
		total += item.UnitPrice * float64(item.Quantity)
	}
	return total
}

// CheckoutRequest is the input for creating an order from a cart.
type CheckoutRequest struct {
	VoucherCode    *string `json:"voucher_code"`
	PaymentMethod  string  `json:"payment_method" validate:"required,oneof=credit_card e_wallet cod bank_transfer"`
	ShippingFee    float64 `json:"shipping_fee" validate:"gte=0"`
}

// AddToCartRequest is the input for adding an item to the cart.
type AddToCartRequest struct {
	ProductID string `json:"product_id" validate:"required,uuid4"`
	VariantID string `json:"variant_id" validate:"required,uuid4"`
	Quantity  int    `json:"quantity" validate:"required,gte=1,lte=100"`
}

// OrderEvent is published to the message queue on every state transition.
type OrderEvent struct {
	OrderID   string      `json:"order_id"`
	UserID    string      `json:"user_id"`
	Status    OrderStatus `json:"status"`
	Timestamp time.Time   `json:"timestamp"`
}

// OrderFilter defines filtering options for listing orders.
type OrderFilter struct {
	UserID   string
	SellerID string
	Status   string
	Cursor   string
	Limit    int
}

// OrderListResult is the paginated result of an order list query.
type OrderListResult struct {
	Orders     []*Order
	NextCursor string
	HasMore    bool
}

func newInvalidTransitionError(from, to OrderStatus) error {
	return &invalidTransitionError{from: from, to: to}
}

type invalidTransitionError struct {
	from OrderStatus
	to   OrderStatus
}

func (e *invalidTransitionError) Error() string {
	return "invalid order status transition from " + string(e.from) + " to " + string(e.to)
}
