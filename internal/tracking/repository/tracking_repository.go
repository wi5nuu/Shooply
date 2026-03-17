package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopee-clone/backend/internal/tracking/domain"
)

type TrackingRepository interface {
	BatchInsert(ctx context.Context, events []*domain.Event) error
	GetTopProducts(ctx context.Context, limit int, since time.Time) ([]domain.TopProduct, error)
}

type trackingRepository struct {
	db *sqlx.DB
}

func NewTrackingRepository(db *sqlx.DB) TrackingRepository {
	return &trackingRepository{db: db}
}

func (r *trackingRepository) BatchInsert(ctx context.Context, events []*domain.Event) error {
	if len(events) == 0 {
		return nil
	}

	query := `INSERT INTO analytics_events (id, user_id, session_id, event_type, properties, timestamp, ip, user_agent) VALUES `
	args := make([]any, 0, len(events)*8)
	valueStrings := make([]string, 0, len(events))

	for i, e := range events {
		base := i * 8
		valueStrings = append(valueStrings, fmt.Sprintf("($%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d)",
			base+1, base+2, base+3, base+4, base+5, base+6, base+7, base+8))
		args = append(args, e.ID, e.UserID, e.SessionID, string(e.EventType), e.Properties, e.Timestamp, e.IP, e.UserAgent)
	}

	query += fmt.Sprintf("%s ON CONFLICT (id) DO NOTHING", joinStrings(valueStrings, ","))
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *trackingRepository) GetTopProducts(ctx context.Context, limit int, since time.Time) ([]domain.TopProduct, error) {
	var results []domain.TopProduct
	err := r.db.SelectContext(ctx, &results, `
		SELECT properties->>'product_id' AS product_id, COUNT(*) AS views
		FROM analytics_events
		WHERE event_type = 'PRODUCT_VIEW'
		  AND timestamp >= $1
		  AND properties->>'product_id' IS NOT NULL
		GROUP BY product_id
		ORDER BY views DESC
		LIMIT $2
	`, since, limit)
	return results, err
}

func joinStrings(strs []string, sep string) string {
	result := ""
	for i, s := range strs {
		if i > 0 {
			result += sep
		}
		result += s
	}
	return result
}
