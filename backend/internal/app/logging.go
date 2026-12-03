package app

import (
	"io"
	"regexp"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/logger"
)

// tokenPath matches URL path segments that carry a bearer token: public share links,
// iCal feeds, invitations, and the frontend routes that open them.
var tokenPath = regexp.MustCompile(`(/api/v1/public/(?:share|ical)/|/api/v1/invites/|(?:^|\s)/(?:s|invite)/)[^/?#\s]+`)

// RedactTokens replaces bearer tokens in a URL path or log text with "[redacted]".
func RedactTokens(s string) string {
	return tokenPath.ReplaceAllString(s, "${1}[redacted]")
}

// requestLogger is Fiber's default logger with tokens removed from paths and errors.
func requestLogger(out io.Writer) fiber.Handler {
	return logger.New(logger.Config{
		Output: out,
		Format: "${time} | ${status} | ${latency} | ${ip} | ${method} | ${safePath} | ${safeError}\n",
		CustomTags: map[string]logger.LogFunc{
			"safePath": func(out logger.Buffer, c *fiber.Ctx, _ *logger.Data, _ string) (int, error) {
				return out.WriteString(RedactTokens(c.Path()))
			},
			"safeError": func(out logger.Buffer, _ *fiber.Ctx, data *logger.Data, _ string) (int, error) {
				if data.ChainErr == nil {
					return 0, nil
				}
				return out.WriteString(RedactTokens(data.ChainErr.Error()))
			},
		},
	})
}
