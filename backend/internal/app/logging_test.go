package app

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func TestRequestLogRedactsTokens(t *testing.T) {
	const token = "s3cr3tT0kenValue"
	var buf bytes.Buffer
	app := fiber.New()
	app.Use(requestLogger(&buf))
	app.Get("/api/v1/public/share/:token", func(c *fiber.Ctx) error { return c.SendString("ok") })
	app.Get("/api/v1/public/ical/:token", func(c *fiber.Ctx) error { return fiber.ErrNotFound })
	app.Post("/api/v1/invites/:token/accept", func(c *fiber.Ctx) error { return c.SendStatus(204) })
	for _, req := range []struct{ method, path string }{
		{"GET", "/api/v1/public/share/" + token},
		{"GET", "/api/v1/public/ical/" + token + ".ics"},
		{"POST", "/api/v1/invites/" + token + "/accept"},
		{"GET", "/api/v1/invites/" + token}, // unknown route: the error text names the path
		{"GET", "/s/" + token},
	} {
		if _, err := app.Test(httptest.NewRequest(req.method, req.path, nil)); err != nil {
			t.Fatal(err)
		}
	}
	logs := buf.String()
	if strings.Contains(logs, token) {
		t.Fatalf("token in request log:\n%s", logs)
	}
	if strings.Count(logs, "[redacted]") < 5 {
		t.Fatalf("expected redacted paths:\n%s", logs)
	}
}

func TestRedactTokens(t *testing.T) {
	cases := map[string]string{
		"/api/v1/public/share/abc":   "/api/v1/public/share/[redacted]",
		"/api/v1/invites/abc/accept": "/api/v1/invites/[redacted]/accept",
		"Cannot GET /invite/abc":     "Cannot GET /invite/[redacted]",
		"/api/v1/events":             "/api/v1/events",
		"/assets/s/abc.js":           "/assets/s/abc.js",
	}
	for in, want := range cases {
		if got := RedactTokens(in); got != want {
			t.Errorf("RedactTokens(%q) = %q, want %q", in, got, want)
		}
	}
}
