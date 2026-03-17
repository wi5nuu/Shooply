package service

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/shopee-clone/backend/internal/notification/domain"
	"github.com/shopee-clone/backend/internal/notification/repository"
	"github.com/shopee-clone/backend/pkg/cache"
	"github.com/shopee-clone/backend/pkg/queue"
)

//go:generate mockery --name=NotificationService --outpkg=mocks --output=../mocks
type NotificationService interface {
	Send(ctx context.Context, userID string, notifType domain.NotificationType, title, body string, ref *string) error
	List(ctx context.Context, userID string, limit int, cursor string) ([]*domain.Notification, error)
	MarkRead(ctx context.Context, userID string, ids []string) error
	HandleOrderEvent(ctx context.Context, msg queue.Message) error
}

type notificationService struct {
	repo  repository.NotificationRepository
	cache *cache.Client
}

func NewNotificationService(repo repository.NotificationRepository, cache *cache.Client) NotificationService {
	return &notificationService{repo: repo, cache: cache}
}

func (s *notificationService) Send(ctx context.Context, userID string, notifType domain.NotificationType, title, body string, ref *string) error {
	// Deduplication: check if identical notification was sent recently
	dedupKey := cache.NotifDedupKey(userID + ":" + string(notifType) + ":" + title)
	exists, _ := s.cache.Exists(ctx, dedupKey)
	if exists {
		log.Debug().Str("user_id", userID).Str("type", string(notifType)).Msg("Duplicate notification suppressed")
		return nil
	}

	notif := &domain.Notification{
		ID:        uuid.New().String(),
		UserID:    userID,
		Type:      notifType,
		Title:     title,
		Body:      body,
		Reference: ref,
		IsRead:    false,
		CreatedAt: time.Now().UTC(),
	}

	if err := s.repo.Create(ctx, notif); err != nil {
		return err
	}

	// Set dedup key with 5m TTL to prevent duplicate sends
	_ = s.cache.Set(ctx, dedupKey, true, 5*time.Minute)

	return nil
}

func (s *notificationService) List(ctx context.Context, userID string, limit int, cursor string) ([]*domain.Notification, error) {
	return s.repo.FindByUserID(ctx, userID, limit, cursor)
}

func (s *notificationService) MarkRead(ctx context.Context, userID string, ids []string) error {
	return s.repo.MarkRead(ctx, userID, ids)
}

// HandleOrderEvent processes order events from RabbitMQ and dispatches notifications.
func (s *notificationService) HandleOrderEvent(ctx context.Context, msg queue.Message) error {
	payload, ok := msg.Payload.(map[string]any)
	if !ok {
		return nil
	}

	userID, _ := payload["user_id"].(string)
	orderID, _ := payload["order_id"].(string)
	if userID == "" || orderID == "" {
		return nil
	}

	var title, body string
	var notifType domain.NotificationType

	switch msg.Type {
	case queue.EventOrderCreated:
		notifType = domain.NotifOrderConfirmed
		title = "Order Confirmed!"
		body = "Your order has been confirmed and will be processed shortly."
	case queue.EventOrderPaid:
		notifType = domain.NotifOrderConfirmed
		title = "Payment Received"
		body = "We have received your payment. Your order is being processed."
	case queue.EventOrderShipped:
		notifType = domain.NotifOrderShipped
		title = "Your Order Shipped!"
		body = "Your order is on the way."
	case queue.EventPaymentReceived:
		notifType = domain.NotifPaymentReceived
		title = "Payment Successful"
		body = "Your payment has been successfully processed."
	case queue.EventLowStockAlert:
		notifType = domain.NotifLowStockAlert
		variantID, _ := payload["variant_id"].(string)
		title = "Low Stock Alert"
		body = "Stock for variant " + variantID + " is running low."
	default:
		return nil
	}

	return s.Send(ctx, userID, notifType, title, body, &orderID)
}
