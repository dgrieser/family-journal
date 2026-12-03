package calendar

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"familyjournal/backend/internal/config"
	"familyjournal/backend/internal/handlers"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/platform"
	"familyjournal/backend/internal/scheduler"
	"familyjournal/backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

func TestHandlers(t *testing.T) {
	e := newEnv(t)
	f := e.family("")
	parent := e.member(f, models.MemberParent)
	viewer := e.member(f, models.MemberViewer)
	current := parent

	app := fiber.New(fiber.Config{ErrorHandler: handlers.JSONErrorHandler})
	api := app.Group("/api/v1")
	d := &platform.Deps{
		DB: e.db, Files: e.svc.Files, Notify: e.svc.Notify, Scheduler: scheduler.New(e.db),
		Config: config.Config{PublicBaseURL: "https://fj.example"},
		API: platform.NewRouter(api, func(c *fiber.Ctx) error {
			middleware.SetScope(c, current)
			return c.Next()
		}),
		Public: platform.NewRouter(api.Group("/public")),
	}
	Register(d)

	do := func(method, path string, body io.Reader, contentType string) (*http.Response, string) {
		t.Helper()
		req := httptest.NewRequest(method, path, body)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	jsonBody := func(v any) io.Reader {
		b, _ := json.Marshal(v)
		return bytes.NewReader(b)
	}

	res, body := do("POST", "/api/v1/events", jsonBody(EventInput{Title: "Zahnarzt", Start: "2026-12-03T09:00", End: "2026-12-03T09:30"}), "application/json")
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %s", res.StatusCode, body)
	}
	var ev EventDetail
	_ = json.Unmarshal([]byte(body), &ev)
	if !strings.Contains(body, `"start":"2026-12-03T08:00:00Z"`) {
		t.Fatalf("start not returned in UTC: %s", body)
	}

	res, body = do("GET", "/api/v1/events?from=2026-12-01&to=2026-12-31", nil, "")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "Zahnarzt") {
		t.Fatalf("list: %d %s", res.StatusCode, body)
	}
	res, body = do("GET", "/api/v1/events/export.ics?from=2026-12-01&to=2026-12-31", nil, "")
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/calendar") || !strings.Contains(body, "SUMMARY:Zahnarzt") {
		t.Fatalf("export: %d %s", res.StatusCode, body)
	}
	if res, body = do("GET", "/api/v1/events/confirmations/pending", nil, ""); res.StatusCode != http.StatusOK || body != "[]" {
		t.Fatalf("pending: %d %s", res.StatusCode, body)
	}
	// An invalid persons filter is rejected instead of being ignored (which would widen it).
	for _, path := range []string{"/api/v1/events", "/api/v1/events/export.ics"} {
		if res, _ = do("GET", path+"?from=2026-12-01&to=2026-12-31&persons=1,x", nil, ""); res.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s invalid persons: %d", path, res.StatusCode)
		}
	}
	if res, _ = do("GET", "/api/v1/events?from=2026-12-01", nil, ""); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing to: %d", res.StatusCode)
	}

	// Attachment upload and download.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "befund.pdf")
	_, _ = fw.Write([]byte("%PDF-1.4 test"))
	_ = mw.Close()
	res, body = do("POST", "/api/v1/events/"+itoa(ev.ID)+"/attachments", &buf, mw.FormDataContentType())
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("upload: %d %s", res.StatusCode, body)
	}
	var file struct{ ID int64 }
	_ = json.Unmarshal([]byte(body), &file)
	res, body = do("GET", "/api/v1/events/"+itoa(ev.ID)+"/attachments/"+itoa(file.ID), nil, "")
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(body, "%PDF") {
		t.Fatalf("download: %d", res.StatusCode)
	}

	// Feed through the public route, with and without the .ics suffix.
	res, body = do("POST", "/api/v1/calendar/feeds", jsonBody(FeedInput{Name: "Alle"}), "application/json")
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create feed: %d %s", res.StatusCode, body)
	}
	var created struct{ URL string }
	_ = json.Unmarshal([]byte(body), &created)
	path := strings.TrimPrefix(created.URL, "https://fj.example")
	res, body = do("GET", path, nil, "")
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/calendar") || !strings.Contains(body, "BEGIN:VCALENDAR") {
		t.Fatalf("public feed: %d %s", res.StatusCode, body)
	}
	if res, _ = do("GET", strings.TrimSuffix(path, ".ics"), nil, ""); res.StatusCode != http.StatusOK {
		t.Fatalf("feed without suffix: %d", res.StatusCode)
	}
	if res, _ = do("GET", "/api/v1/public/ical/"+strings.Repeat("a", 48)+".ics", nil, ""); res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown feed: %d", res.StatusCode)
	}

	// Viewers cannot write.
	current = viewer
	if res, _ = do("POST", "/api/v1/events", jsonBody(EventInput{Title: "x", Start: "2026-12-03T09:00"}), "application/json"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer create: %d", res.StatusCode)
	}
	if res, _ = do("DELETE", "/api/v1/events/"+itoa(ev.ID), nil, ""); res.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer delete: %d", res.StatusCode)
	}
	current = services.AccessScope{UserID: parent.UserID, FamilyID: parent.FamilyID + 1000, MemberRole: models.MemberOwner, Family: f}
	if res, _ = do("GET", "/api/v1/events/"+itoa(ev.ID), nil, ""); res.StatusCode != http.StatusNotFound {
		t.Fatalf("other family get: %d", res.StatusCode)
	}
}

func itoa(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
