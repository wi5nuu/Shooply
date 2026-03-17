package domain

import "time"

// NotificationType defines the type of notification.
type NotificationType string

const (
	NotifOrderConfirmed  NotificationType = "order_confirmed"
	NotifOrderShipped    NotificationType = "order_shipped"
	NotifPaymentReceived NotificationType = "payment_received"
	NotifLowStockAlert   NotificationType = "low_stock_alert"
	NotifFlashSaleStart  NotificationType = "flash_sale_start"
)

// Notification is the in-app notification stored per user.
type Notification struct {
	ID        string           `db:"id"`
	UserID    string           `db:"user_id"`
	Type      NotificationType `db:"type"`
	Title     string           `db:"title"`
	Body      string           `db:"body"`
	Reference *string          `db:"reference"` // order_id, product_id etc.
	IsRead    bool             `db:"is_read"`
	CreatedAt time.Time        `db:"created_at"`
	ReadAt    *time.Time       `db:"read_at"`
}
