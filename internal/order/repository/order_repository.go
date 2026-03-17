package repository

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopee-clone/backend/internal/order/domain"
	apperrors "github.com/shopee-clone/backend/pkg/errors"
)

//go:generate mockery --name=OrderRepository --outpkg=mocks --output=../mocks
type OrderRepository interface {
	Create(ctx context.Context, order *domain.Order) error
	FindByID(ctx context.Context, id string) (*domain.Order, error)
	FindByIdempotencyKey(ctx context.Context, key string) ([]*domain.Order, error)
	List(ctx context.Context, filter domain.OrderFilter) (*domain.OrderListResult, error)
	UpdateStatus(ctx context.Context, order *domain.Order) error
	FindPendingExpired(ctx context.Context, ttl time.Duration) ([]*domain.Order, error)
}

type orderRepository struct {
	db *sqlx.DB
}

func NewOrderRepository(db *sqlx.DB) OrderRepository {
	return &orderRepository{db: db}
}

func (r *orderRepository) Create(ctx context.Context, order *domain.Order) error {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.NamedExecContext(ctx, `
		INSERT INTO orders (id, user_id, seller_id, parent_order_id, status, sub_total, shipping_fee,
		  discount_amount, total_amount, voucher_code, idempotency_key, created_at, updated_at)
		VALUES (:id, :user_id, :seller_id, :parent_order_id, :status, :sub_total, :shipping_fee,
		  :discount_amount, :total_amount, :voucher_code, :idempotency_key, :created_at, :updated_at)
	`, order)
	if err != nil {
		return fmt.Errorf("orderRepository.Create: insert order: %w", err)
	}

	for _, item := range order.Items {
		if _, err := tx.NamedExecContext(ctx, `
			INSERT INTO order_items (id, order_id, product_id, variant_id, product_name, variant_name,
			  quantity, unit_price, total_price, created_at)
			VALUES (:id, :order_id, :product_id, :variant_id, :product_name, :variant_name,
			  :quantity, :unit_price, :total_price, :created_at)
		`, item); err != nil {
			return fmt.Errorf("orderRepository.Create: insert item: %w", err)
		}
	}

	return tx.Commit()
}

func (r *orderRepository) FindByID(ctx context.Context, id string) (*domain.Order, error) {
	var order domain.Order
	if err := r.db.GetContext(ctx, &order, `
		SELECT id, user_id, seller_id, parent_order_id, status, sub_total, shipping_fee,
		  discount_amount, total_amount, voucher_code, cancel_reason, idempotency_key,
		  created_at, updated_at, paid_at, shipped_at, delivered_at, completed_at, cancelled_at
		FROM orders WHERE id = $1
	`, id); err != nil {
		if isNotFound(err) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("orderRepository.FindByID: %w", err)
	}

	var items []domain.OrderItem
	if err := r.db.SelectContext(ctx, &items, `
		SELECT id, order_id, product_id, variant_id, product_name, variant_name,
		  quantity, unit_price, total_price, created_at
		FROM order_items WHERE order_id = $1
	`, id); err != nil {
		return nil, err
	}
	order.Items = items

	return &order, nil
}

func (r *orderRepository) FindByIdempotencyKey(ctx context.Context, key string) ([]*domain.Order, error) {
	var orders []*domain.Order
	if err := r.db.SelectContext(ctx, &orders, `
		SELECT id, user_id, seller_id, status, total_amount, idempotency_key, created_at, updated_at
		FROM orders WHERE idempotency_key = $1
	`, key); err != nil {
		return nil, err
	}
	if len(orders) == 0 {
		return nil, apperrors.ErrNotFound
	}
	return orders, nil
}

func (r *orderRepository) List(ctx context.Context, filter domain.OrderFilter) (*domain.OrderListResult, error) {
	if filter.Limit <= 0 || filter.Limit > 100 {
		filter.Limit = 20
	}

	var conditions []string
	var args []any
	idx := 1

	if filter.UserID != "" {
		conditions = append(conditions, fmt.Sprintf("user_id = $%d", idx))
		args = append(args, filter.UserID)
		idx++
	}
	if filter.SellerID != "" {
		conditions = append(conditions, fmt.Sprintf("seller_id = $%d", idx))
		args = append(args, filter.SellerID)
		idx++
	}
	if filter.Status != "" {
		conditions = append(conditions, fmt.Sprintf("status = $%d", idx))
		args = append(args, filter.Status)
		idx++
	}
	if filter.Cursor != "" {
		t, id, err := decodeCursor(filter.Cursor)
		if err == nil {
			conditions = append(conditions, fmt.Sprintf("(created_at, id) < ($%d, $%d)", idx, idx+1))
			args = append(args, t, id)
			idx += 2
		}
	}

	where := ""
	if len(conditions) > 0 {
		where = "WHERE " + strings.Join(conditions, " AND ")
	}

	args = append(args, filter.Limit+1)
	query := fmt.Sprintf(`
		SELECT id, user_id, seller_id, status, sub_total, total_amount, created_at, updated_at
		FROM orders %s ORDER BY created_at DESC, id DESC LIMIT $%d
	`, where, idx)

	var orders []*domain.Order
	if err := r.db.SelectContext(ctx, &orders, query, args...); err != nil {
		return nil, err
	}

	hasMore := len(orders) > filter.Limit
	if hasMore {
		orders = orders[:filter.Limit]
	}

	var nextCursor string
	if hasMore && len(orders) > 0 {
		last := orders[len(orders)-1]
		nextCursor = encodeCursor(last.CreatedAt, last.ID)
	}

	return &domain.OrderListResult{Orders: orders, NextCursor: nextCursor, HasMore: hasMore}, nil
}

func (r *orderRepository) UpdateStatus(ctx context.Context, order *domain.Order) error {
	_, err := r.db.NamedExecContext(ctx, `
		UPDATE orders SET status = :status, cancel_reason = :cancel_reason, updated_at = :updated_at,
		  paid_at = :paid_at, shipped_at = :shipped_at, delivered_at = :delivered_at,
		  completed_at = :completed_at, cancelled_at = :cancelled_at
		WHERE id = :id
	`, order)
	return err
}

func (r *orderRepository) FindPendingExpired(ctx context.Context, ttl time.Duration) ([]*domain.Order, error) {
	cutoff := time.Now().Add(-ttl)
	var orders []*domain.Order
	err := r.db.SelectContext(ctx, &orders, `
		SELECT id, user_id, seller_id, status, created_at, updated_at
		FROM orders WHERE status = 'PENDING' AND created_at < $1 LIMIT 500
	`, cutoff)
	return orders, err
}

func isNotFound(err error) bool {
	return err != nil && err.Error() == "sql: no rows in result set"
}

func encodeCursor(t time.Time, id string) string {
	raw := fmt.Sprintf("%s|%s", t.UTC().Format(time.RFC3339Nano), id)
	return base64.URLEncoding.EncodeToString([]byte(raw))
}

func decodeCursor(cursor string) (time.Time, string, error) {
	data, err := base64.URLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", err
	}
	parts := strings.SplitN(string(data), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, "", fmt.Errorf("invalid cursor")
	}
	t, err := time.Parse(time.RFC3339Nano, parts[0])
	return t, parts[1], err
}
