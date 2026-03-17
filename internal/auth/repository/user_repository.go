package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopee-clone/backend/internal/auth/domain"
	apperrors "github.com/shopee-clone/backend/pkg/errors"
)

//go:generate mockery --name=UserRepository --outpkg=mocks --output=../mocks
type UserRepository interface {
	Create(ctx context.Context, user *domain.User) error
	FindByID(ctx context.Context, id string) (*domain.User, error)
	FindByEmail(ctx context.Context, email string) (*domain.User, error)
	Update(ctx context.Context, user *domain.User) error
	IncrementFailedAttempts(ctx context.Context, userID string) error
	LockUntil(ctx context.Context, userID string, until time.Time) error
	ResetFailedAttempts(ctx context.Context, userID string) error
	UpdateLastLogin(ctx context.Context, userID string) error
}

//go:generate mockery --name=TokenRepository --outpkg=mocks --output=../mocks
type TokenRepository interface {
	CreateRefreshToken(ctx context.Context, token *domain.RefreshToken) error
	FindRefreshToken(ctx context.Context, tokenID string) (*domain.RefreshToken, error)
	RevokeToken(ctx context.Context, tokenID string) error
	RevokeFamily(ctx context.Context, familyID string) error
	MarkTokenUsed(ctx context.Context, tokenID string) error
	CleanExpiredTokens(ctx context.Context) error
}

// userRepository is the PostgreSQL implementation of UserRepository.
type userRepository struct {
	db *sqlx.DB
}

func NewUserRepository(db *sqlx.DB) UserRepository {
	return &userRepository{db: db}
}

func (r *userRepository) Create(ctx context.Context, user *domain.User) error {
	query := `
		INSERT INTO users (id, email, password_hash, full_name, phone, role, is_verified, is_active, created_at, updated_at)
		VALUES (:id, :email, :password_hash, :full_name, :phone, :role, :is_verified, :is_active, :created_at, :updated_at)
	`
	_, err := r.db.NamedExecContext(ctx, query, user)
	if err != nil {
		if isUniqueConstraintError(err) {
			return apperrors.New(apperrors.ErrCodeEmailTaken, "Email address is already registered")
		}
		return fmt.Errorf("userRepository.Create: %w", err)
	}
	return nil
}

func (r *userRepository) FindByID(ctx context.Context, id string) (*domain.User, error) {
	query := `
		SELECT id, email, password_hash, full_name, phone, role, is_verified, is_active,
		       failed_attempts, locked_until, last_login_at, created_at, updated_at, deleted_at
		FROM users
		WHERE id = $1 AND deleted_at IS NULL
	`
	var user domain.User
	if err := r.db.GetContext(ctx, &user, query, id); err != nil {
		if isNotFound(err) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("userRepository.FindByID: %w", err)
	}
	return &user, nil
}

func (r *userRepository) FindByEmail(ctx context.Context, email string) (*domain.User, error) {
	query := `
		SELECT id, email, password_hash, full_name, phone, role, is_verified, is_active,
		       failed_attempts, locked_until, last_login_at, created_at, updated_at, deleted_at
		FROM users
		WHERE email = $1 AND deleted_at IS NULL
	`
	var user domain.User
	if err := r.db.GetContext(ctx, &user, query, email); err != nil {
		if isNotFound(err) {
			return nil, apperrors.New(apperrors.ErrCodeUserNotFound, "User not found")
		}
		return nil, fmt.Errorf("userRepository.FindByEmail: %w", err)
	}
	return &user, nil
}

func (r *userRepository) Update(ctx context.Context, user *domain.User) error {
	query := `
		UPDATE users
		SET full_name = :full_name, phone = :phone, is_verified = :is_verified,
		    is_active = :is_active, updated_at = :updated_at
		WHERE id = :id AND deleted_at IS NULL
	`
	user.UpdatedAt = time.Now()
	_, err := r.db.NamedExecContext(ctx, query, user)
	return err
}

func (r *userRepository) IncrementFailedAttempts(ctx context.Context, userID string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE users SET failed_attempts = failed_attempts + 1, updated_at = NOW() WHERE id = $1`,
		userID,
	)
	return err
}

func (r *userRepository) LockUntil(ctx context.Context, userID string, until time.Time) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE users SET locked_until = $1, updated_at = NOW() WHERE id = $2`,
		until, userID,
	)
	return err
}

func (r *userRepository) ResetFailedAttempts(ctx context.Context, userID string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE users SET failed_attempts = 0, locked_until = NULL, updated_at = NOW() WHERE id = $1`,
		userID,
	)
	return err
}

func (r *userRepository) UpdateLastLogin(ctx context.Context, userID string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE users SET last_login_at = NOW(), updated_at = NOW() WHERE id = $1`,
		userID,
	)
	return err
}

// tokenRepository is the PostgreSQL implementation of TokenRepository.
type tokenRepository struct {
	db *sqlx.DB
}

func NewTokenRepository(db *sqlx.DB) TokenRepository {
	return &tokenRepository{db: db}
}

func (r *tokenRepository) CreateRefreshToken(ctx context.Context, token *domain.RefreshToken) error {
	query := `
		INSERT INTO refresh_tokens (id, user_id, token_hash, family_id, is_revoked, expires_at, created_at)
		VALUES (:id, :user_id, :token_hash, :family_id, :is_revoked, :expires_at, :created_at)
	`
	_, err := r.db.NamedExecContext(ctx, query, token)
	return err
}

func (r *tokenRepository) FindRefreshToken(ctx context.Context, tokenID string) (*domain.RefreshToken, error) {
	query := `
		SELECT id, user_id, token_hash, family_id, is_revoked, expires_at, created_at, used_at
		FROM refresh_tokens WHERE id = $1
	`
	var token domain.RefreshToken
	if err := r.db.GetContext(ctx, &token, query, tokenID); err != nil {
		if isNotFound(err) {
			return nil, apperrors.New(apperrors.ErrCodeInvalidToken, "Refresh token not found")
		}
		return nil, fmt.Errorf("tokenRepository.FindRefreshToken: %w", err)
	}
	return &token, nil
}

func (r *tokenRepository) RevokeToken(ctx context.Context, tokenID string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE refresh_tokens SET is_revoked = TRUE WHERE id = $1`, tokenID)
	return err
}

func (r *tokenRepository) RevokeFamily(ctx context.Context, familyID string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE refresh_tokens SET is_revoked = TRUE WHERE family_id = $1`, familyID)
	return err
}

func (r *tokenRepository) MarkTokenUsed(ctx context.Context, tokenID string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE refresh_tokens SET used_at = NOW() WHERE id = $1`, tokenID)
	return err
}

func (r *tokenRepository) CleanExpiredTokens(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx,
		`DELETE FROM refresh_tokens WHERE expires_at < NOW()`)
	return err
}

// helpers
func isNotFound(err error) bool {
	return err != nil && err.Error() == "sql: no rows in result set"
}

func isUniqueConstraintError(err error) bool {
	return err != nil && (contains(err.Error(), "unique constraint") || contains(err.Error(), "duplicate key"))
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsStr(s, substr))
}

func containsStr(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
