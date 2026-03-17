package handler

import (
	"github.com/gofiber/fiber/v2"
	"github.com/shopee-clone/backend/internal/auth/domain"
	"github.com/shopee-clone/backend/internal/auth/service"
	apperrors "github.com/shopee-clone/backend/pkg/errors"
	"github.com/shopee-clone/backend/pkg/middleware"
	"github.com/shopee-clone/backend/pkg/response"
	"github.com/shopee-clone/backend/pkg/validator"
)

// AuthHandler handles all auth HTTP endpoints.
type AuthHandler struct {
	svc service.AuthService
}

func NewAuthHandler(svc service.AuthService) *AuthHandler {
	return &AuthHandler{svc: svc}
}

// Register godoc
// @Summary Register a new user
// @Tags auth
// @Accept json
// @Produce json
// @Param body body domain.RegisterRequest true "Registration payload"
// @Success 201 {object} response.Envelope{data=domain.UserProfile}
// @Router /api/v1/auth/register [post]
func (h *AuthHandler) Register(c *fiber.Ctx) error {
	var req domain.RegisterRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Invalid request body"))
	}
	if err := validator.Validate(&req); err != nil {
		return response.Err(c, err)
	}

	profile, err := h.svc.Register(c.UserContext(), &req)
	if err != nil {
		return response.Err(c, err)
	}

	return response.Created(c, profile)
}

// Login godoc
// @Summary Authenticate and receive tokens
// @Tags auth
// @Accept json
// @Produce json
// @Param body body domain.LoginRequest true "Login credentials"
// @Success 200 {object} response.Envelope{data=domain.TokenPair}
// @Router /api/v1/auth/login [post]
func (h *AuthHandler) Login(c *fiber.Ctx) error {
	var req domain.LoginRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Invalid request body"))
	}
	if err := validator.Validate(&req); err != nil {
		return response.Err(c, err)
	}

	pair, err := h.svc.Login(c.UserContext(), &req, c.IP())
	if err != nil {
		return response.Err(c, err)
	}

	return response.Success(c, pair)
}

// RefreshToken godoc
// @Summary Rotate access and refresh tokens
// @Tags auth
// @Accept json
// @Produce json
// @Param body body domain.RefreshRequest true "Refresh token"
// @Success 200 {object} response.Envelope{data=domain.TokenPair}
// @Router /api/v1/auth/refresh [post]
func (h *AuthHandler) RefreshToken(c *fiber.Ctx) error {
	var req domain.RefreshRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Invalid request body"))
	}
	if err := validator.Validate(&req); err != nil {
		return response.Err(c, err)
	}

	pair, err := h.svc.RefreshToken(c.UserContext(), &req)
	if err != nil {
		return response.Err(c, err)
	}

	return response.Success(c, pair)
}

// Logout godoc
// @Summary Revoke current access token
// @Tags auth
// @Security BearerAuth
// @Success 204
// @Router /api/v1/auth/logout [post]
func (h *AuthHandler) Logout(c *fiber.Ctx) error {
	userID := middleware.GetUserID(c)
	jti := middleware.GetTokenJTI(c)

	if err := h.svc.Logout(c.UserContext(), userID, jti); err != nil {
		return response.Err(c, err)
	}

	return response.NoContent(c)
}

// GetProfile godoc
// @Summary Get current user profile
// @Tags auth
// @Security BearerAuth
// @Success 200 {object} response.Envelope{data=domain.UserProfile}
// @Router /api/v1/auth/me [get]
func (h *AuthHandler) GetProfile(c *fiber.Ctx) error {
	userID := middleware.GetUserID(c)

	profile, err := h.svc.GetProfile(c.UserContext(), userID)
	if err != nil {
		return response.Err(c, err)
	}

	return response.Success(c, profile)
}

// ChangePassword godoc
// @Summary Change user password
// @Tags auth
// @Security BearerAuth
// @Param body body domain.ChangePasswordRequest true "Password change payload"
// @Success 204
// @Router /api/v1/auth/password [put]
func (h *AuthHandler) ChangePassword(c *fiber.Ctx) error {
	var req domain.ChangePasswordRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Invalid request body"))
	}
	if err := validator.Validate(&req); err != nil {
		return response.Err(c, err)
	}

	userID := middleware.GetUserID(c)
	if err := h.svc.ChangePassword(c.UserContext(), userID, &req); err != nil {
		return response.Err(c, err)
	}

	return response.NoContent(c)
}
