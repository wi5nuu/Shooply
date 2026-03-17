package domain

import (
	"encoding/json"
	"time"
)

// EventType enumerates tracked event types.
type EventType string

const (
	EventPageView      EventType = "PAGE_VIEW"
	EventProductView   EventType = "PRODUCT_VIEW"
	EventAddToCart     EventType = "ADD_TO_CART"
	EventCheckoutStart EventType = "CHECKOUT_START"
	EventPurchase      EventType = "PURCHASE"
	EventSearch        EventType = "SEARCH"
	EventClick         EventType = "CLICK"
)

// Event is the raw analytics event stored in the database.
type Event struct {
	ID         string    `db:"id"`
	UserID     string    `db:"user_id"`
	SessionID  string    `db:"session_id"`
	EventType  EventType `db:"event_type"`
	Properties *json.RawMessage `db:"properties"` // JSONB
	Timestamp  time.Time `db:"timestamp"`
	IP         string    `db:"ip"`
	UserAgent  string    `db:"user_agent"`
}

// TrackRequest is the handler input for event tracking.
type TrackRequest struct {
	SessionID  string    `json:"session_id" validate:"required"`
	EventType  EventType `json:"event_type" validate:"required,oneof=PAGE_VIEW PRODUCT_VIEW ADD_TO_CART CHECKOUT_START PURCHASE SEARCH CLICK"`
	Properties *json.RawMessage `json:"properties"` // JSON string
}

// TopProduct is a read model for analytics.
type TopProduct struct {
	ProductID string `db:"product_id" json:"product_id"`
	Views     int64  `db:"views" json:"views"`
}
