package service

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	orderDomain "github.com/shopee-clone/backend/internal/order/domain"
	orderSvc "github.com/shopee-clone/backend/internal/order/service"
	"github.com/shopee-clone/backend/internal/payment/domain"
	"github.com/shopee-clone/backend/internal/payment/repository"
	apperrors "github.com/shopee-clone/backend/pkg/errors"
	"github.com/shopee-clone/backend/pkg/queue"
)

//go:generate mockery --name=PaymentService --outpkg=mocks --output=../mocks
type PaymentService interface {
	CreatePayment(ctx context.Context, userID string, req *domain.CreatePaymentRequest) (*domain.Payment, error)
	HandleWebhook(ctx context.Context, payload *domain.WebhookPayload) error
	GetPaymentByOrderID(ctx context.Context, orderID string) (*domain.Payment, error)
}

type paymentService struct {
	repo     repository.PaymentRepository
	orderSvc orderSvc.OrderService
	mq       *queue.Client
}

func NewPaymentService(
	repo repository.PaymentRepository,
	orderSvc orderSvc.OrderService,
	mq *queue.Client,
) PaymentService {
	return &paymentService{repo: repo, orderSvc: orderSvc, mq: mq}
}

func (s *paymentService) CreatePayment(ctx context.Context, userID string, req *domain.CreatePaymentRequest) (*domain.Payment, error) {
	// Check idempotency — one payment per order
	if existing, err := s.repo.FindByOrderID(ctx, req.OrderID); err == nil {
		return existing, nil
	}

	order, err := s.orderSvc.GetOrder(ctx, req.OrderID, userID)
	if err != nil {
		return nil, err
	}

	if order.UserID != userID {
		return nil, apperrors.ErrForbidden
	}

	now := time.Now().UTC()
	expiresAt := now.Add(30 * time.Minute)
	payment := &domain.Payment{
		ID:             uuid.New().String(),
		OrderID:        req.OrderID,
		UserID:         userID,
		Amount:         order.TotalAmount,
		Method:         req.Method,
		Status:         domain.PaymentStatusPending,
		IdempotencyKey: req.OrderID, // one payment per order
		CreatedAt:      now,
		UpdatedAt:      now,
		ExpiresAt:      &expiresAt,
	}

	if err := s.repo.Create(ctx, payment); err != nil {
		return nil, err
	}

	// Transition order to payment_pending
	_ = s.orderSvc.UpdateStatus(ctx, req.OrderID, orderDomain.OrderStatusPaymentPending, nil)

	return payment, nil
}

// HandleWebhook processes a payment gateway callback — idempotent processing.
func (s *paymentService) HandleWebhook(ctx context.Context, payload *domain.WebhookPayload) error {
	payment, err := s.repo.FindByOrderID(ctx, payload.OrderID)
	if err != nil {
		return apperrors.New(apperrors.ErrCodeNotFound, "Payment not found for order")
	}

	// Idempotency: skip if already processed
	if payment.Status != domain.PaymentStatusPending {
		log.Info().Str("order_id", payload.OrderID).Str("status", string(payment.Status)).
			Msg("Webhook received for already-processed payment, skipping")
		return nil
	}

	now := time.Now().UTC()
	switch payload.Status {
	case "success":
		payment.Status = domain.PaymentStatusSuccess
		payment.GatewayRef = &payload.GatewayRef
		payment.PaidAt = &now

		// Transition order to PAID
		if err := s.orderSvc.UpdateStatus(ctx, payment.OrderID, orderDomain.OrderStatusPaid, nil); err != nil {
			log.Error().Err(err).Str("order_id", payment.OrderID).Msg("Failed to update order status on payment success")
		}

		// Record double-entry ledger
		go func() {
			_ = s.repo.RecordTransaction(context.Background(), &domain.Transaction{
				ID:          uuid.New().String(),
				PaymentID:   payment.ID,
				EntryType:   "credit",
				Account:     "revenue",
				Amount:      payment.Amount,
				Description: "Payment received for order " + payment.OrderID,
				CreatedAt:   now,
			})
		}()

		// Publish event
		go func() {
			_ = s.mq.Publish(context.Background(), "payment.received", queue.Message{
				ID:          uuid.New().String(),
				Type:        queue.EventPaymentReceived,
				AggregateID: payment.OrderID,
				Payload: map[string]any{
					"payment_id": payment.ID,
					"order_id":   payment.OrderID,
					"amount":     payment.Amount,
				},
				Timestamp: now,
			})
		}()

	case "failed":
		payment.Status = domain.PaymentStatusFailed
		reason := payload.GatewayRef
		payment.FailureReason = &reason

		go func() {
			_ = s.mq.Publish(context.Background(), "payment.failed", queue.Message{
				ID:          uuid.New().String(),
				Type:        queue.EventPaymentFailed,
				AggregateID: payment.OrderID,
				Payload:     payload,
				Timestamp:   now,
			})
		}()

	case "expired":
		payment.Status = domain.PaymentStatusExpired
		cancelReason := "Payment expired"
		_ = s.orderSvc.UpdateStatus(ctx, payment.OrderID, orderDomain.OrderStatusCancelled, &cancelReason)
	}

	payment.UpdatedAt = now
	return s.repo.Update(ctx, payment)
}

func (s *paymentService) GetPaymentByOrderID(ctx context.Context, orderID string) (*domain.Payment, error) {
	return s.repo.FindByOrderID(ctx, orderID)
}
