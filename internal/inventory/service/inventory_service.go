package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/shopee-clone/backend/internal/inventory/domain"
	"github.com/shopee-clone/backend/internal/inventory/repository"
	"github.com/shopee-clone/backend/pkg/cache"
	apperrors "github.com/shopee-clone/backend/pkg/errors"
	"github.com/shopee-clone/backend/pkg/queue"
	"github.com/shopee-clone/backend/pkg/telemetry"
)

// atomicDecrScript: Lua script for atomic Redis stock decrement.
// Returns 1 on success, 0 if insufficient stock.
const atomicDecrScript = `
local key = KEYS[1]
local qty = tonumber(ARGV[1])
local current = tonumber(redis.call('GET', key) or '0')
if current < qty then
    return 0
end
redis.call('DECRBY', key, qty)
return 1
`

//go:generate mockery --name=InventoryService --outpkg=mocks --output=../mocks
type InventoryService interface {
	Reserve(ctx context.Context, req *domain.ReserveRequest) (*domain.StockReservation, error)
	Commit(ctx context.Context, req *domain.CommitRequest) error
	Release(ctx context.Context, req *domain.ReleaseRequest) error
	GetStock(ctx context.Context, variantID string) (*domain.Stock, error)
	AdjustStock(ctx context.Context, req *domain.AdjustStockRequest, actorID string) error
	ExpireReservations(ctx context.Context) error
	PrewarmFlashSale(ctx context.Context, variantIDs []string) error
}

type inventoryService struct {
	repo  repository.InventoryRepository
	cache *cache.Client
	mq    *queue.Client
}

func NewInventoryService(
	repo repository.InventoryRepository,
	cache *cache.Client,
	mq *queue.Client,
) InventoryService {
	return &inventoryService{repo: repo, cache: cache, mq: mq}
}

// Reserve implements 3-layer oversell prevention:
// 1. Redis atomic Lua script (fastest check)
// 2. PostgreSQL SELECT FOR UPDATE with advisory lock (ACID guarantee)
// 3. Business layer reservation record with TTL
func (s *inventoryService) Reserve(ctx context.Context, req *domain.ReserveRequest) (*domain.StockReservation, error) {
	ctx, span := telemetry.StartSpan(ctx, "InventoryService.Reserve")
	defer span.End()

	// LAYER 1: Redis atomic check + decrement (prevents hot-path DB pressure)
	stockKey := cache.StockKey(req.VariantID)

	result, err := s.cache.EvalScript(ctx, atomicDecrScript, []string{stockKey}, req.Quantity)
	if err != nil {
		// Redis error: fall through to DB (degraded mode)
		log.Warn().Err(err).Str("variant_id", req.VariantID).Msg("Redis stock check failed, falling back to DB")
	} else {
		allowed, _ := result.(int64)
		if allowed == 0 {
			telemetry.RecordStockReservation("failed_redis")
			return nil, apperrors.ErrInsufficientStock
		}
	}

	// LAYER 2: PostgreSQL SELECT FOR UPDATE + advisory lock (strong consistency)
	reservation, err := s.repo.ReserveWithLock(ctx, req)
	if err != nil {
		// Roll back Redis decrement if DB failed
		_, _ = s.cache.IncrBy(ctx, stockKey, int64(req.Quantity))
		telemetry.RecordStockReservation("failed_db")
		return nil, err
	}

	telemetry.RecordStockReservation("success")

	// Publish low stock alert if applicable
	go func() {
		stock, err := s.repo.GetStock(context.Background(), req.VariantID)
		if err == nil && stock.Available() <= domain.LowStockThreshold {
			msg := queue.Message{
				ID:          uuid.New().String(),
				Type:        queue.EventLowStockAlert,
				AggregateID: req.VariantID,
				Payload: map[string]any{
					"variant_id": req.VariantID,
					"available":  stock.Available(),
					"threshold":  domain.LowStockThreshold,
				},
			}
			if err := s.mq.Publish(context.Background(), "inventory.low_stock", msg); err != nil {
				log.Error().Err(err).Msg("Failed to publish low stock alert")
			}
		}
	}()

	return reservation, nil
}

// Commit finalizes a reservation on payment success.
func (s *inventoryService) Commit(ctx context.Context, req *domain.CommitRequest) error {
	reservation, err := s.repo.FindReservation(ctx, req.ReservationID)
	if err != nil {
		return err
	}
	if reservation.Status != domain.ReservationStatusReserved {
		return apperrors.New(apperrors.ErrCodeConflict,
			fmt.Sprintf("Reservation is in state %s, cannot commit", reservation.Status))
	}
	return s.repo.CommitReservation(ctx, req.ReservationID)
}

// Release cancels a reservation and restores stock.
func (s *inventoryService) Release(ctx context.Context, req *domain.ReleaseRequest) error {
	reservation, err := s.repo.FindReservation(ctx, req.ReservationID)
	if err != nil {
		return err
	}
	if reservation.Status == domain.ReservationStatusReleased {
		return nil // idempotent
	}

	if err := s.repo.ReleaseReservation(ctx, req.ReservationID, req.Reason); err != nil {
		return err
	}

	// Restore Redis stock counter
	stockKey := cache.StockKey(reservation.VariantID)
	_, _ = s.cache.IncrBy(ctx, stockKey, int64(reservation.Quantity))

	return nil
}

func (s *inventoryService) GetStock(ctx context.Context, variantID string) (*domain.Stock, error) {
	return s.repo.GetStock(ctx, variantID)
}

func (s *inventoryService) AdjustStock(ctx context.Context, req *domain.AdjustStockRequest, actorID string) error {
	if err := s.repo.AdjustStock(ctx, req, actorID); err != nil {
		return err
	}
	// Refresh Redis cache to reflect new stock
	stock, err := s.repo.GetStock(ctx, req.VariantID)
	if err == nil {
		_ = s.cache.Raw().Set(ctx, cache.StockKey(req.VariantID), stock.Available(), 0).Err()
	}
	return nil
}

// ExpireReservations is called by the scheduler to release timed-out reservations.
func (s *inventoryService) ExpireReservations(ctx context.Context) error {
	expired, err := s.repo.FindExpiredReservations(ctx)
	if err != nil {
		return err
	}

	for _, r := range expired {
		if err := s.repo.ReleaseReservation(ctx, r.ID, domain.ReasonExpired); err != nil {
			log.Error().Err(err).Str("reservation_id", r.ID).Msg("Failed to expire reservation")
			continue
		}
		// Restore Redis
		_, _ = s.cache.IncrBy(ctx, cache.StockKey(r.VariantID), int64(r.Quantity))
		log.Info().Str("reservation_id", r.ID).Msg("Reservation expired and stock restored")
	}

	return nil
}

// PrewarmFlashSale loads exact stock counts into Redis before a flash sale starts.
func (s *inventoryService) PrewarmFlashSale(ctx context.Context, variantIDs []string) error {
	for _, id := range variantIDs {
		stock, err := s.repo.GetStock(ctx, id)
		if err != nil {
			return fmt.Errorf("prewarm: failed to get stock for %s: %w", id, err)
		}
		key := cache.StockKey(id)
		if err := s.cache.Raw().Set(ctx, key, stock.Available(), 0).Err(); err != nil {
			return fmt.Errorf("prewarm: failed to set Redis key for %s: %w", id, err)
		}
		log.Info().
			Str("variant_id", id).
			Int("available", stock.Available()).
			Msg("Flash sale stock pre-warmed in Redis")
	}
	return nil
}

// WarmCacheForVariant syncs DB stock to Redis (called after restock).
func WarmCacheForVariant(ctx context.Context, c *cache.Client, variantID string, available int) {
	ttl := time.Duration(0) // persist indefinitely for flash sales
	if err := c.Raw().Set(ctx, cache.StockKey(variantID), available, ttl).Err(); err != nil {
		log.Warn().Err(err).Str("variant_id", variantID).Msg("Failed to warm stock cache")
	}
}
