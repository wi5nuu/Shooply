package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopee-clone/backend/internal/inventory/domain"
	apperrors "github.com/shopee-clone/backend/pkg/errors"
	"github.com/google/uuid"
)

//go:generate mockery --name=InventoryRepository --outpkg=mocks --output=../mocks
type InventoryRepository interface {
	GetStock(ctx context.Context, variantID string) (*domain.Stock, error)
	ReserveWithLock(ctx context.Context, req *domain.ReserveRequest) (*domain.StockReservation, error)
	FindReservation(ctx context.Context, reservationID string) (*domain.StockReservation, error)
	CommitReservation(ctx context.Context, reservationID string) error
	ReleaseReservation(ctx context.Context, reservationID string, reason domain.StockChangeReason) error
	AdjustStock(ctx context.Context, req *domain.AdjustStockRequest, actorID string) error
	FindExpiredReservations(ctx context.Context) ([]*domain.StockReservation, error)
	AppendHistory(ctx context.Context, history *domain.StockHistory) error
}

type inventoryRepository struct {
	db *sqlx.DB
}

func NewInventoryRepository(db *sqlx.DB) InventoryRepository {
	return &inventoryRepository{db: db}
}

func (r *inventoryRepository) GetStock(ctx context.Context, variantID string) (*domain.Stock, error) {
	var s domain.Stock
	err := r.db.GetContext(ctx, &s,
		`SELECT id, variant_id, quantity, reserved, updated_at FROM stocks WHERE variant_id = $1`,
		variantID)
	if err != nil {
		if isNotFound(err) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("inventoryRepository.GetStock: %w", err)
	}
	return &s, nil
}

// ReserveWithLock uses SELECT FOR UPDATE + PostgreSQL advisory lock for strong consistency.
// This ensures that under any concurrency level, stock is never oversold.
func (r *inventoryRepository) ReserveWithLock(ctx context.Context, req *domain.ReserveRequest) (*domain.StockReservation, error) {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("inventoryRepository.ReserveWithLock: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Acquire PostgreSQL advisory lock per variant to serialize concurrent reservations
	var locked bool
	if err := tx.QueryRowContext(ctx,
		`SELECT pg_try_advisory_xact_lock(hashtext($1))`, req.VariantID,
	).Scan(&locked); err != nil {
		return nil, fmt.Errorf("advisory lock error: %w", err)
	}
	if !locked {
		return nil, apperrors.New(apperrors.ErrCodeConflict, "Could not acquire stock lock, please retry")
	}

	// SELECT FOR UPDATE — reads committed stock with row-level lock
	var s domain.Stock
	if err := tx.GetContext(ctx, &s,
		`SELECT id, variant_id, quantity, reserved, updated_at FROM stocks WHERE variant_id = $1 FOR UPDATE`,
		req.VariantID,
	); err != nil {
		if isNotFound(err) {
			return nil, apperrors.New(apperrors.ErrCodeNotFound, "Stock record not found for variant")
		}
		return nil, fmt.Errorf("inventoryRepository.ReserveWithLock: select: %w", err)
	}

	if s.Available() < req.Quantity {
		return nil, apperrors.New(apperrors.ErrCodeInsufficientStock,
			fmt.Sprintf("Only %d items available, requested %d", s.Available(), req.Quantity))
	}

	now := time.Now().UTC()
	reservation := &domain.StockReservation{
		ID:        uuid.New().String(),
		VariantID: req.VariantID,
		OrderID:   req.OrderID,
		Quantity:  req.Quantity,
		Status:    domain.ReservationStatusReserved,
		ExpiresAt: now.Add(domain.ReservationTTL),
		CreatedAt: now,
		UpdatedAt: now,
	}

	if _, err := tx.NamedExecContext(ctx, `
		INSERT INTO stock_reservations (id, variant_id, order_id, quantity, status, expires_at, created_at, updated_at)
		VALUES (:id, :variant_id, :order_id, :quantity, :status, :expires_at, :created_at, :updated_at)
	`, reservation); err != nil {
		return nil, fmt.Errorf("inventoryRepository.ReserveWithLock: insert reservation: %w", err)
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE stocks SET reserved = reserved + $1, updated_at = NOW() WHERE variant_id = $2`,
		req.Quantity, req.VariantID,
	); err != nil {
		return nil, fmt.Errorf("inventoryRepository.ReserveWithLock: update reserved: %w", err)
	}

	// Append history entry
	history := &domain.StockHistory{
		ID:        uuid.New().String(),
		VariantID: req.VariantID,
		Delta:     -req.Quantity,
		Reason:    domain.ReasonPurchase,
		Reference: req.OrderID,
		CreatedAt: now,
		CreatedBy: "system",
	}
	if _, err := tx.NamedExecContext(ctx, `
		INSERT INTO stock_history (id, variant_id, delta, reason, reference, created_at, created_by)
		VALUES (:id, :variant_id, :delta, :reason, :reference, :created_at, :created_by)
	`, history); err != nil {
		return nil, fmt.Errorf("inventoryRepository.ReserveWithLock: insert history: %w", err)
	}

	return reservation, tx.Commit()
}

func (r *inventoryRepository) FindReservation(ctx context.Context, reservationID string) (*domain.StockReservation, error) {
	var res domain.StockReservation
	err := r.db.GetContext(ctx, &res,
		`SELECT id, variant_id, order_id, quantity, status, expires_at, created_at, updated_at
		 FROM stock_reservations WHERE id = $1`, reservationID)
	if err != nil {
		if isNotFound(err) {
			return nil, apperrors.ErrNotFound
		}
		return nil, err
	}
	return &res, nil
}

func (r *inventoryRepository) CommitReservation(ctx context.Context, reservationID string) error {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var res domain.StockReservation
	if err := tx.GetContext(ctx, &res,
		`SELECT variant_id, quantity FROM stock_reservations WHERE id = $1 FOR UPDATE`, reservationID); err != nil {
		return apperrors.ErrNotFound
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE stock_reservations SET status = 'COMMITTED', updated_at = NOW() WHERE id = $1`, reservationID); err != nil {
		return err
	}

	// Deduct from actual quantity and release reserved slot
	if _, err := tx.ExecContext(ctx,
		`UPDATE stocks SET quantity = quantity - $1, reserved = reserved - $1, updated_at = NOW() WHERE variant_id = $2`,
		res.Quantity, res.VariantID); err != nil {
		return err
	}

	return tx.Commit()
}

func (r *inventoryRepository) ReleaseReservation(ctx context.Context, reservationID string, reason domain.StockChangeReason) error {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var res domain.StockReservation
	if err := tx.GetContext(ctx, &res,
		`SELECT variant_id, quantity FROM stock_reservations WHERE id = $1 FOR UPDATE`, reservationID); err != nil {
		return apperrors.ErrNotFound
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE stock_reservations SET status = 'RELEASED', updated_at = NOW() WHERE id = $1`, reservationID); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE stocks SET reserved = reserved - $1, updated_at = NOW() WHERE variant_id = $2`,
		res.Quantity, res.VariantID); err != nil {
		return err
	}

	// Audit history for the release
	history := &domain.StockHistory{
		ID:        uuid.New().String(),
		VariantID: res.VariantID,
		Delta:     res.Quantity, // positive = stock restored
		Reason:    reason,
		Reference: reservationID,
		CreatedAt: time.Now().UTC(),
		CreatedBy: "system",
	}
	if _, err := tx.NamedExecContext(ctx, `
		INSERT INTO stock_history (id, variant_id, delta, reason, reference, created_at, created_by)
		VALUES (:id, :variant_id, :delta, :reason, :reference, :created_at, :created_by)
	`, history); err != nil {
		return err
	}

	return tx.Commit()
}

func (r *inventoryRepository) AdjustStock(ctx context.Context, req *domain.AdjustStockRequest, actorID string) error {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`UPDATE stocks SET quantity = quantity + $1, updated_at = NOW() WHERE variant_id = $2`,
		req.Delta, req.VariantID); err != nil {
		return err
	}

	history := &domain.StockHistory{
		ID:        uuid.New().String(),
		VariantID: req.VariantID,
		Delta:     req.Delta,
		Reason:    domain.StockChangeReason(req.Reason),
		CreatedAt: time.Now().UTC(),
		CreatedBy: actorID,
	}
	if _, err := tx.NamedExecContext(ctx, `
		INSERT INTO stock_history (id, variant_id, delta, reason, reference, created_at, created_by)
		VALUES (:id, :variant_id, :delta, :reason, :reference, :created_at, :created_by)
	`, history); err != nil {
		return err
	}

	return tx.Commit()
}

func (r *inventoryRepository) FindExpiredReservations(ctx context.Context) ([]*domain.StockReservation, error) {
	var reservations []*domain.StockReservation
	err := r.db.SelectContext(ctx, &reservations,
		`SELECT id, variant_id, order_id, quantity, status, expires_at, created_at, updated_at
		 FROM stock_reservations
		 WHERE status = 'RESERVED' AND expires_at < NOW()
		 LIMIT 500`)
	return reservations, err
}

func (r *inventoryRepository) AppendHistory(ctx context.Context, history *domain.StockHistory) error {
	_, err := r.db.NamedExecContext(ctx, `
		INSERT INTO stock_history (id, variant_id, delta, reason, reference, created_at, created_by)
		VALUES (:id, :variant_id, :delta, :reason, :reference, :created_at, :created_by)
	`, history)
	return err
}

func isNotFound(err error) bool {
	return err != nil && err.Error() == "sql: no rows in result set"
}
