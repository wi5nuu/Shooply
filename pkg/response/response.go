package response

import (
	"time"

	"github.com/gofiber/fiber/v2"
	apperrors "github.com/shopee-clone/backend/pkg/errors"
	"github.com/shopee-clone/backend/pkg/logger"
)

// Envelope is the standard API response wrapper.
type Envelope struct {
	Success   bool   `json:"success"`
	Data      any    `json:"data,omitempty"`
	Error     *Error `json:"error,omitempty"`
	Meta      *Meta  `json:"meta,omitempty"`
	RequestID string `json:"request_id,omitempty"`
}

// Error is the structured error response — safe for client consumption.
type Error struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Details   any    `json:"details,omitempty"`
	Timestamp string `json:"timestamp"`
}

// Meta carries pagination metadata.
type Meta struct {
	Page       int    `json:"page,omitempty"`
	Limit      int    `json:"limit,omitempty"`
	Total      int64  `json:"total,omitempty"`
	NextCursor string `json:"next_cursor,omitempty"`
	HasMore    bool   `json:"has_more"`
}

// CursorMeta carries cursor-based pagination metadata.
type CursorMeta struct {
	NextCursor string `json:"next_cursor,omitempty"`
	HasMore    bool   `json:"has_more"`
	Limit      int    `json:"limit"`
}

// Success writes a 200 OK with data payload.
func Success(c *fiber.Ctx, data any) error {
	return c.Status(fiber.StatusOK).JSON(Envelope{
		Success:   true,
		Data:      data,
		RequestID: requestID(c),
	})
}

// Created writes a 201 Created with data payload.
func Created(c *fiber.Ctx, data any) error {
	return c.Status(fiber.StatusCreated).JSON(Envelope{
		Success:   true,
		Data:      data,
		RequestID: requestID(c),
	})
}

// NoContent writes a 204 No Content.
func NoContent(c *fiber.Ctx) error {
	return c.SendStatus(fiber.StatusNoContent)
}

// Paginated writes a 200 OK with data payload and pagination metadata.
func Paginated(c *fiber.Ctx, data any, meta *Meta) error {
	return c.Status(fiber.StatusOK).JSON(Envelope{
		Success:   true,
		Data:      data,
		Meta:      meta,
		RequestID: requestID(c),
	})
}

// CursorPaginated writes a 200 OK with cursor-based pagination metadata.
func CursorPaginated(c *fiber.Ctx, data any, cursor *CursorMeta) error {
	return c.Status(fiber.StatusOK).JSON(Envelope{
		Success: true,
		Data:    data,
		Meta: &Meta{
			NextCursor: cursor.NextCursor,
			HasMore:    cursor.HasMore,
			Limit:      cursor.Limit,
		},
		RequestID: requestID(c),
	})
}

// Err writes an error response based on AppError type.
func Err(c *fiber.Ctx, err error) error {
	reqID := requestID(c)
	log := logger.FromContext(c.UserContext())

	if appErr, ok := apperrors.As(err); ok {
		// Log with full context at service level — internal cause is logged but not exposed
		log.Error().
			Err(appErr.Err).
			Str("error_code", string(appErr.Code)).
			Str("request_id", reqID).
			Msg(appErr.Message)

		return c.Status(appErr.HTTPStatus()).JSON(Envelope{
			Success: false,
			Error: &Error{
				Code:      string(appErr.Code),
				Message:   appErr.Message,
				Details:   appErr.Details,
				Timestamp: time.Now().UTC().Format(time.RFC3339),
			},
			RequestID: reqID,
		})
	}

	// Unknown error — log internally, return generic 500 to client
	log.Error().Err(err).Str("request_id", reqID).Msg("Unhandled internal error")
	return c.Status(fiber.StatusInternalServerError).JSON(Envelope{
		Success: false,
		Error: &Error{
			Code:      string(apperrors.ErrCodeInternal),
			Message:   "An internal error occurred",
			Timestamp: time.Now().UTC().Format(time.RFC3339),
		},
		RequestID: reqID,
	})
}

func requestID(c *fiber.Ctx) string {
	reqID, _ := c.Locals("request_id").(string)
	return reqID
}
