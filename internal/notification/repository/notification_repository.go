package repository

import (
	"context"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/shopee-clone/backend/internal/notification/domain"
)

type NotificationRepository interface {
	Create(ctx context.Context, notif *domain.Notification) error
	FindByUserID(ctx context.Context, userID string, limit int, cursor string) ([]*domain.Notification, error)
	MarkRead(ctx context.Context, userID string, ids []string) error
}

type notificationRepository struct {
	db *sqlx.DB
}

func NewNotificationRepository(db *sqlx.DB) NotificationRepository {
	return &notificationRepository{db: db}
}

func (r *notificationRepository) Create(ctx context.Context, notif *domain.Notification) error {
	_, err := r.db.NamedExecContext(ctx, `
		INSERT INTO notifications (id, user_id, type, title, body, reference, is_read, created_at)
		VALUES (:id, :user_id, :type, :title, :body, :reference, :is_read, :created_at)
	`, notif)
	return err
}

func (r *notificationRepository) FindByUserID(ctx context.Context, userID string, limit int, cursor string) ([]*domain.Notification, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	query := `
		SELECT id, user_id, type, title, body, reference, is_read, created_at, read_at
		FROM notifications
		WHERE user_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2
	`
	args := []any{userID, limit}

	var notifs []*domain.Notification
	if err := r.db.SelectContext(ctx, &notifs, query, args...); err != nil {
		return nil, fmt.Errorf("notificationRepository.FindByUserID: %w", err)
	}
	return notifs, nil
}

func (r *notificationRepository) MarkRead(ctx context.Context, userID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	query, args, err := sqlx.In(
		`UPDATE notifications SET is_read = TRUE, read_at = NOW() WHERE user_id = ? AND id IN (?)`,
		userID, ids,
	)
	if err != nil {
		return err
	}
	query = r.db.Rebind(query)
	_, err = r.db.ExecContext(ctx, query, args...)
	return err
}
