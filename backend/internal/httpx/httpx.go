// Package httpx holds small helpers shared by all HTTP handlers.
package httpx

import (
	"database/sql"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"

	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// ErrValidation marks errors whose message is safe to show to the client (400).
type ErrValidation struct{ Msg string }

func (e ErrValidation) Error() string { return e.Msg }

// Invalid returns a validation error with a client-visible message.
func Invalid(msg string) error { return ErrValidation{Msg: msg} }

// Error maps service and repository errors to HTTP errors:
// permission errors to 403, missing rows to 404, duplicates to 409, validation errors
// to 400. Other errors are logged with the context text and become 500.
func Error(err error, context string) error {
	if err == nil {
		return nil
	}
	var fe *fiber.Error
	if errors.As(err, &fe) {
		return fe
	}
	var ve ErrValidation
	switch {
	case errors.As(err, &ve):
		return fiber.NewError(fiber.StatusBadRequest, ve.Msg)
	case errors.Is(err, services.ErrPermission), errors.Is(err, models.ErrForbidden):
		return fiber.NewError(fiber.StatusForbidden, "forbidden")
	case errors.Is(err, sql.ErrNoRows):
		return fiber.NewError(fiber.StatusNotFound, "not found")
	case errors.Is(err, models.ErrDuplicate):
		return fiber.NewError(fiber.StatusConflict, "already exists")
	}
	log.Printf("%s: %v", context, err)
	return fiber.NewError(fiber.StatusInternalServerError, context)
}

// ID parses a positive integer route parameter.
func ID(c *fiber.Ctx, name string) (int64, error) {
	v, err := strconv.ParseInt(c.Params(name), 10, 64)
	if err != nil || v <= 0 {
		return 0, fiber.NewError(fiber.StatusBadRequest, "invalid "+name)
	}
	return v, nil
}

// QueryIDs parses a comma separated list of integer IDs from a query parameter.
func QueryIDs(c *fiber.Ctx, name string) []int64 {
	var out []int64
	for _, part := range strings.Split(c.Query(name), ",") {
		if v, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && v > 0 {
			out = append(out, v)
		}
	}
	return out
}

// QueryIDList parses a comma-separated ID list that restricts what a request touches.
// Unlike QueryIDs, an invalid, empty or repeated parameter is an error, so a broken
// filter never widens to "everything".
func QueryIDList(c *fiber.Ctx, name string) ([]int64, error) {
	values := c.Request().URI().QueryArgs().PeekMulti(name)
	if len(values) == 0 {
		return nil, nil
	}
	invalid := fiber.NewError(fiber.StatusBadRequest, "invalid "+name)
	if len(values) != 1 {
		return nil, invalid
	}
	var out []int64
	for _, part := range strings.Split(string(values[0]), ",") {
		v, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || v <= 0 {
			return nil, invalid
		}
		out = append(out, v)
	}
	return out, nil
}

// Body parses the JSON body into v.
func Body(c *fiber.Ctx, v any) error {
	if err := c.BodyParser(v); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid payload")
	}
	return nil
}

// QueryDate parses an optional YYYY-MM-DD query parameter in loc.
func QueryDate(c *fiber.Ctx, name string, loc *time.Location) (*time.Time, error) {
	v := strings.TrimSpace(c.Query(name))
	if v == "" {
		return nil, nil
	}
	t, err := time.ParseInLocation("2006-01-02", v, loc)
	if err != nil {
		return nil, fiber.NewError(fiber.StatusBadRequest, "invalid "+name)
	}
	return &t, nil
}

// QueryTime parses an optional RFC 3339 or YYYY-MM-DD query parameter.
func QueryTime(c *fiber.Ctx, name string, loc *time.Location) (*time.Time, error) {
	v := strings.TrimSpace(c.Query(name))
	if v == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return &t, nil
	}
	return QueryDate(c, name, loc)
}

// Attachment sets headers for a file download with a safe file name.
func Attachment(c *fiber.Ctx, fileName, contentType string) {
	safe := strings.Map(func(r rune) rune {
		if r == '"' || r == '\\' || r < 0x20 || r == 0x7f || r == '/' {
			return '_'
		}
		return r
	}, fileName)
	c.Set(fiber.HeaderXContentTypeOptions, "nosniff")
	c.Set(fiber.HeaderContentDisposition, `attachment; filename="`+safe+`"`)
	c.Type(strings.TrimPrefix(contentType, "."))
	c.Set(fiber.HeaderContentType, contentType)
}
