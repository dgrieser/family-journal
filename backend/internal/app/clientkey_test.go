package app

import (
	"io"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// X-Real-IP names the client only when the connection comes from a trusted proxy.
func TestClientKeyTrustsOnlyConfiguredProxies(t *testing.T) {
	key := func(trusted []string) string {
		t.Helper()
		app := fiber.New()
		keyOf := clientKeyFunc(trusted)
		app.Get("/", func(c *fiber.Ctx) error { return c.SendString(keyOf(c)) })
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Real-IP", "203.0.113.7")
		req.Header.Set("X-Forwarded-For", "198.51.100.1")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		return string(body)
	}
	// app.Test connects from 0.0.0.0.
	if got := key([]string{"0.0.0.0"}); got != "203.0.113.7" {
		t.Fatalf("trusted peer: key = %q", got)
	}
	if got := key([]string{"10.0.0.0/8"}); got != "0.0.0.0" {
		t.Fatalf("untrusted peer: key = %q", got)
	}
}
