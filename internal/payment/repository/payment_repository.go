package repository

import (
	"context"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/shopee-clone/backend/internal/payment/domain"
	apperrors "github.com/shopee-clone/backend/pkg/errors"
)

type PaymentRepository interface {
	Create(ctx context.Context, payment *domain.Payment) error
	FindByOrderID(ctx context.Context, orderID string) (*domain.Payment, error)
	Update(ctx context.Context, payment *domain.Payment) error
	RecordTransaction(ctx context.Context, tx *domain.Transaction) error
}

type paymentRepository struct {
	db *sqlx.DB
}

func NewPaymentRepository(db *sqlx.DB) PaymentRepository {
	return &paymentRepository{db: db}
}

func (r *paymentRepository) Create(ctx context.Context, p *domain.Payment) error {
	_, err := r.db.NamedExecContext(ctx, `
		INSERT INTO payments (id, order_id, user_id, amount, method, status, idempotency_key, created_at, updated_at, expires_at)
		VALUES (:id, :order_id, :user_id, :amount, :method, :status, :idempotency_key, :created_at, :updated_at, :expires_at)
	`, p)
	return err
}

func (r *paymentRepository) FindByOrderID(ctx context.Context, orderID string) (*domain.Payment, error) {
	var p domain.Payment
	err := r.db.GetContext(ctx, &p,
		`SELECT id, order_id, user_id, amount, method, status, gateway_ref, failure_reason,
		  idempotency_key, created_at, updated_at, paid_at, expires_at
		FROM payments WHERE order_id = $1 ORDER BY created_at DESC LIMIT 1`, orderID)
	if err != nil {
		if isNotFound(err) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("paymentRepository.FindByOrderID: %w", err)
	}
	return &p, nil
}

func (r *paymentRepository) Update(ctx context.Context, p *domain.Payment) error {
	_, err := r.db.NamedExecContext(ctx, `
		UPDATE payments SET status = :status, gateway_ref = :gateway_ref,
		  failure_reason = :failure_reason, updated_at = :updated_at, paid_at = :paid_at
		WHERE id = :id
	`, p)
	return err
}

func (r *paymentRepository) RecordTransaction(ctx context.Context, tx *domain.Transaction) error {
	_, err := r.db.NamedExecContext(ctx, `
		INSERT INTO payment_transactions (id, payment_id, entry_type, account, amount, description, created_at)
		VALUES (:id, :payment_id, :entry_type, :account, :amount, :description, :created_at)
	`, tx)
	return err
}

func isNotFound(err error) bool {
	return err != nil && err.Error() == "sql: no rows in result set"
}
