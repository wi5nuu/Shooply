package service

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/shopee-clone/backend/internal/tracking/domain"
	"github.com/shopee-clone/backend/internal/tracking/repository"
	"github.com/shopee-clone/backend/pkg/telemetry"
)

// TrackerService receives events from handlers via a buffered channel
// and batch-inserts them to avoid blocking HTTP handlers.
type TrackerService struct {
	repo       repository.TrackingRepository
	buffer     chan *domain.Event
	batchSize  int
	flushEvery time.Duration
	done       chan struct{}
}

func NewTrackerService(repo repository.TrackingRepository) *TrackerService {
	svc := &TrackerService{
		repo:       repo,
		buffer:     make(chan *domain.Event, 1000),
		batchSize:  100,
		flushEvery: 5 * time.Second,
		done:       make(chan struct{}),
	}
	go svc.runWorker()
	return svc
}

// Track enqueues an event to the buffer — never blocks the HTTP handler.
func (s *TrackerService) Track(ctx context.Context, req *domain.TrackRequest, userID, ip, userAgent string) {
	event := &domain.Event{
		ID:        uuid.New().String(),
		UserID:    userID,
		SessionID: req.SessionID,
		EventType: req.EventType,
		Properties: req.Properties,
		Timestamp: time.Now().UTC(),
		IP:        ip,
		UserAgent: userAgent,
	}

	select {
	case s.buffer <- event:
		telemetry.SetEventBufferSize(float64(len(s.buffer)))
	default:
		// Buffer full — drop event (loss-tolerant per spec)
		log.Warn().Str("event_type", string(req.EventType)).Msg("Event buffer full, dropping event")
	}
}

// runWorker processes the buffer in batches or on a timer.
func (s *TrackerService) runWorker() {
	ticker := time.NewTicker(s.flushEvery)
	defer ticker.Stop()

	var batch []*domain.Event

	flush := func() {
		if len(batch) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.repo.BatchInsert(ctx, batch); err != nil {
			log.Error().Err(err).Int("count", len(batch)).Msg("Failed to flush event batch")
		} else {
			log.Debug().Int("count", len(batch)).Msg("Event batch flushed")
		}
		batch = batch[:0]
		telemetry.SetEventBufferSize(float64(len(s.buffer)))
	}

	for {
		select {
		case event := <-s.buffer:
			batch = append(batch, event)
			if len(batch) >= s.batchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-s.done:
			// Graceful shutdown: drain remaining events
			for {
				select {
				case event := <-s.buffer:
					batch = append(batch, event)
				default:
					flush()
					return
				}
			}
		}
	}
}

// Shutdown signals the worker to flush remaining events and stop.
func (s *TrackerService) Shutdown() {
	close(s.done)
}

// GetTopProducts returns the top N viewed products in a time range.
func (s *TrackerService) GetTopProducts(ctx context.Context, limit int, since time.Time) ([]domain.TopProduct, error) {
	return s.repo.GetTopProducts(ctx, limit, since)
}
