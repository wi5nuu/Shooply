package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
	"golang.org/x/crypto/bcrypt"

	"github.com/shopee-clone/backend/internal/auth/domain"
	"github.com/shopee-clone/backend/internal/auth/repository"
	"github.com/shopee-clone/backend/pkg/cache"
	"github.com/shopee-clone/backend/pkg/config"
	apperrors "github.com/shopee-clone/backend/pkg/errors"
	"github.com/shopee-clone/backend/pkg/queue"
)

const (
	maxFailedAttempts = 5
	lockoutDuration   = 15 * time.Minute
	bcryptCost        = 12
)

//go:generate mockery --name=AuthService --outpkg=mocks --output=../mocks
type AuthService interface {
	Register(ctx context.Context, req *domain.RegisterRequest) (*domain.UserProfile, error)
	Login(ctx context.Context, req *domain.LoginRequest, ipAddr string) (*domain.TokenPair, error)
	RefreshToken(ctx context.Context, req *domain.RefreshRequest) (*domain.TokenPair, error)
	Logout(ctx context.Context, userID, jti string) error
	GetProfile(ctx context.Context, userID string) (*domain.UserProfile, error)
	ChangePassword(ctx context.Context, userID string, req *domain.ChangePasswordRequest) error
}

type authService struct {
	userRepo  repository.UserRepository
	tokenRepo repository.TokenRepository
	cache     *cache.Client
	mq        *queue.Client
	cfg       config.JWTConfig
}

func NewAuthService(
	userRepo repository.UserRepository,
	tokenRepo repository.TokenRepository,
	cache *cache.Client,
	mq *queue.Client,
	cfg config.JWTConfig,
) AuthService {
	return &authService{
		userRepo:  userRepo,
		tokenRepo: tokenRepo,
		cache:     cache,
		mq:        mq,
		cfg:       cfg,
	}
}

func (s *authService) Register(ctx context.Context, req *domain.RegisterRequest) (*domain.UserProfile, error) {
	// Check if email already exists
	existing, err := s.userRepo.FindByEmail(ctx, req.Email)
	if err == nil && existing != nil {
		return nil, apperrors.New(apperrors.ErrCodeEmailTaken, "Email is already registered")
	}

	// Hash password with bcrypt cost 12
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcryptCost)
	if err != nil {
		return nil, apperrors.Wrap(apperrors.ErrCodeInternal, "Failed to hash password", err)
	}

	role := domain.RoleUser
	if req.Role == string(domain.RoleSeller) {
		role = domain.RoleSeller
	}

	now := time.Now().UTC()
	user := &domain.User{
		ID:           uuid.New().String(),
		Email:        req.Email,
		PasswordHash: string(hash),
		FullName:     req.FullName,
		Phone:        req.Phone,
		Role:         role,
		IsVerified:   false, // requires email verification
		IsActive:     true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if err := s.userRepo.Create(ctx, user); err != nil {
		return nil, err
	}

	// Publish async email verification event
	go func() {
		bgCtx := context.Background()
		msg := queue.Message{
			ID:          uuid.New().String(),
			Type:        queue.EventUserRegistered,
			AggregateID: user.ID,
			Payload: map[string]any{
				"user_id":   user.ID,
				"email":     user.Email,
				"full_name": user.FullName,
			},
		}
		if err := s.mq.Publish(bgCtx, "user.registered", msg); err != nil {
			log.Error().Err(err).Str("user_id", user.ID).Msg("Failed to publish user registered event")
		}
	}()

	return user.ToProfile(), nil
}

func (s *authService) Login(ctx context.Context, req *domain.LoginRequest, ipAddr string) (*domain.TokenPair, error) {
	// Rate limit check is done at middleware, but check account-level lock here
	user, err := s.userRepo.FindByEmail(ctx, req.Email)
	if err != nil {
		// Don't reveal if email exists or not
		return nil, apperrors.New(apperrors.ErrCodeInvalidCredentials, "Invalid email or password")
	}

	if user.IsLocked() {
		return nil, apperrors.New(apperrors.ErrCodeAccountLocked,
			fmt.Sprintf("Account is locked. Try again after %s", user.LockedUntil.Format(time.RFC3339)))
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		// Increment failed attempts and potentially lock account
		_ = s.userRepo.IncrementFailedAttempts(ctx, user.ID)
		if user.FailedAttempts+1 >= maxFailedAttempts {
			lockUntil := time.Now().Add(lockoutDuration)
			_ = s.userRepo.LockUntil(ctx, user.ID, lockUntil)
			return nil, apperrors.New(apperrors.ErrCodeAccountLocked,
				"Too many failed attempts. Account locked for 15 minutes.")
		}
		return nil, apperrors.New(apperrors.ErrCodeInvalidCredentials, "Invalid email or password")
	}

	if !user.IsActive {
		return nil, apperrors.New(apperrors.ErrCodeForbidden, "Account has been deactivated")
	}

	// Reset failed attempts on successful login
	_ = s.userRepo.ResetFailedAttempts(ctx, user.ID)
	_ = s.userRepo.UpdateLastLogin(ctx, user.ID)

	return s.issueTokenPair(ctx, user)
}

func (s *authService) RefreshToken(ctx context.Context, req *domain.RefreshRequest) (*domain.TokenPair, error) {
	// Parse the refresh token to get the token ID
	claims := &refreshClaims{}
	token, err := jwt.ParseWithClaims(req.RefreshToken, claims, func(t *jwt.Token) (interface{}, error) {
		return []byte(s.cfg.RefreshSecret), nil
	})
	if err != nil || !token.Valid {
		return nil, apperrors.New(apperrors.ErrCodeInvalidToken, "Invalid refresh token")
	}

	// Fetch stored token record
	storedToken, err := s.tokenRepo.FindRefreshToken(ctx, claims.TokenID)
	if err != nil {
		return nil, apperrors.New(apperrors.ErrCodeInvalidToken, "Refresh token not found")
	}

	// Token rotation: detect reuse attack — revoke entire family
	if storedToken.UsedAt != nil {
		log.Warn().
			Str("token_id", claims.TokenID).
			Str("family_id", storedToken.FamilyID).
			Msg("Refresh token reuse detected — revoking token family")
		_ = s.tokenRepo.RevokeFamily(ctx, storedToken.FamilyID)
		return nil, apperrors.New(apperrors.ErrCodeInvalidToken, "Refresh token has already been used")
	}

	if storedToken.IsRevoked || storedToken.IsExpired() {
		return nil, apperrors.New(apperrors.ErrCodeTokenExpired, "Refresh token has expired or been revoked")
	}

	// Mark as used and get user
	_ = s.tokenRepo.MarkTokenUsed(ctx, claims.TokenID)

	user, err := s.userRepo.FindByID(ctx, storedToken.UserID)
	if err != nil {
		return nil, err
	}

	return s.issueTokenPair(ctx, user)
}

func (s *authService) Logout(ctx context.Context, userID, jti string) error {
	// Blacklist the access token JTI in Redis until its natural expiry
	key := cache.TokenBlacklistKey(jti)
	return s.cache.Set(ctx, key, true, s.cfg.AccessExpiry)
}

func (s *authService) GetProfile(ctx context.Context, userID string) (*domain.UserProfile, error) {
	user, err := s.userRepo.FindByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return user.ToProfile(), nil
}

func (s *authService) ChangePassword(ctx context.Context, userID string, req *domain.ChangePasswordRequest) error {
	user, err := s.userRepo.FindByID(ctx, userID)
	if err != nil {
		return err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.CurrentPassword)); err != nil {
		return apperrors.New(apperrors.ErrCodeInvalidCredentials, "Current password is incorrect")
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcryptCost)
	if err != nil {
		return apperrors.Wrap(apperrors.ErrCodeInternal, "Failed to hash password", err)
	}

	user.PasswordHash = string(newHash)
	user.UpdatedAt = time.Now()
	return s.userRepo.Update(ctx, user)
}

// issueTokenPair creates a new access + refresh token pair.
func (s *authService) issueTokenPair(ctx context.Context, user *domain.User) (*domain.TokenPair, error) {
	jti := uuid.New().String()
	now := time.Now().UTC()
	accessExpiry := now.Add(s.cfg.AccessExpiry)

	// Access token
	accessToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id": user.ID,
		"email":   user.Email,
		"role":    string(user.Role),
		"jti":     jti,
		"iss":     s.cfg.Issuer,
		"exp":     accessExpiry.Unix(),
		"iat":     now.Unix(),
	}).SignedString([]byte(s.cfg.AccessSecret))
	if err != nil {
		return nil, apperrors.Wrap(apperrors.ErrCodeInternal, "Failed to sign access token", err)
	}

	// Refresh token
	tokenID := uuid.New().String()
	familyID := uuid.New().String()
	refreshExpiry := now.Add(s.cfg.RefreshExpiry)

	refreshTokenStr, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"token_id": tokenID,
		"user_id":  user.ID,
		"exp":      refreshExpiry.Unix(),
		"iat":      now.Unix(),
	}).SignedString([]byte(s.cfg.RefreshSecret))
	if err != nil {
		return nil, apperrors.Wrap(apperrors.ErrCodeInternal, "Failed to sign refresh token", err)
	}

	// Hash the refresh token before storing (never store raw token)
	h := sha256.Sum256([]byte(refreshTokenStr))
	tokenHash := hex.EncodeToString(h[:])

	storedToken := &domain.RefreshToken{
		ID:        tokenID,
		UserID:    user.ID,
		TokenHash: tokenHash,
		FamilyID:  familyID,
		IsRevoked: false,
		ExpiresAt: refreshExpiry,
		CreatedAt: now,
	}

	if err := s.tokenRepo.CreateRefreshToken(ctx, storedToken); err != nil {
		return nil, apperrors.Wrap(apperrors.ErrCodeInternal, "Failed to store refresh token", err)
	}

	return &domain.TokenPair{
		AccessToken:  accessToken,
		RefreshToken: refreshTokenStr,
		ExpiresAt:    accessExpiry,
		TokenType:    "Bearer",
	}, nil
}

// refreshClaims parses refresh token JWT claims.
type refreshClaims struct {
	TokenID string `json:"token_id"`
	UserID  string `json:"user_id"`
	jwt.RegisteredClaims
}

// IsTokenBlacklisted checks if a JTI has been blacklisted (for logout).
func IsTokenBlacklisted(ctx context.Context, rdb *cache.Client, jti string) (bool, error) {
	_, err := rdb.Raw().Get(ctx, cache.TokenBlacklistKey(jti)).Result()
	if err == redis.Nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
