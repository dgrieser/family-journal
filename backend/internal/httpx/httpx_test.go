package httpx

import (
	"io"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func TestQueryIDList(t *testing.T) {
	app := fiber.New()
	app.Get("/", func(c *fiber.Ctx) error {
		ids, err := QueryIDList(c, "ids")
		if err != nil {
			return err
		}
		return c.JSON(ids)
	})
	cases := map[string]struct {
		status int
		body   string
	}{
		"/":             {200, "null"},
		"/?ids=1,2":     {200, "[1,2]"},
		"/?ids=":        {400, ""},
		"/?ids=1,x":     {400, ""},
		"/?ids=1,-2":    {400, ""},
		"/?ids=1&ids=2": {400, ""},
		"/?ids=1,,2":    {400, ""},
	}
	for url, want := range cases {
		res, err := app.Test(httptest.NewRequest("GET", url, nil))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != want.status || (want.body != "" && string(body) != want.body) {
			t.Errorf("%s: %d %s, want %d %s", url, res.StatusCode, body, want.status, want.body)
		}
	}
}
