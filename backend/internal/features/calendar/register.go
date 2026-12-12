// Package calendar implements the calendar feature: events with series, exceptions,
// participants, confirmations, reminders and attachments; public and school holidays;
// ICS export, subscription feeds, external calendars and .ics import.
// See docs/plans/coparently-features-and-contact-campaigns.md, section 6.
package calendar

import (
	"time"

	"familyjournal/backend/internal/platform"
)

// NewService builds the calendar service from the platform dependencies.
func NewService(d *platform.Deps) *Service {
	return &Service{
		DB:       d.DB,
		Files:    d.Files,
		Notify:   d.Notify,
		BaseURL:  d.Config.PublicBaseURL,
		Holidays: NewHolidayClient(d.Config.HolidaysAPIURL),
		Fetch:    GuardedClient(),
		CheckURL: CheckExternalURL,
	}
}

// Register adds the routes and jobs of this feature.
func Register(d *platform.Deps) {
	svc := NewService(d)
	h := &handler{svc: svc}

	// Fixed paths first: "/events/:id" would match them otherwise.
	d.API.Get("/events/export.ics", h.exportICS)
	d.API.Get("/events/confirmations/pending", h.pendingConfirmations)
	d.API.Post("/events/import", h.importICS)
	d.API.Get("/events", h.list)
	d.API.Post("/events", h.create)
	d.API.Get("/events/:id", h.get)
	d.API.Put("/events/:id", h.update)
	d.API.Delete("/events/:id", h.remove)
	d.API.Post("/events/:id/confirmations", h.requestConfirmations)
	d.API.Put("/events/:id/confirmations/me", h.respondConfirmation)
	d.API.Delete("/events/:id/confirmations/:userId", h.withdrawConfirmation)
	d.API.Post("/events/:id/attachments", h.uploadAttachment)
	d.API.Get("/events/:id/attachments/:fileId", h.downloadAttachment)
	d.API.Delete("/events/:id/attachments/:fileId", h.deleteAttachment)

	d.API.Get("/holidays", h.holidays)

	d.API.Get("/calendar/feeds", h.listFeeds)
	d.API.Post("/calendar/feeds", h.createFeed)
	d.API.Post("/calendar/feeds/:id/rotate", h.rotateFeed)
	d.API.Delete("/calendar/feeds/:id", h.deleteFeed)
	d.Public.Get("/ical/:token", h.publicFeed)

	d.API.Get("/calendar/external", h.listExternal)
	d.API.Post("/calendar/external", h.createExternal)
	d.API.Post("/calendar/external/:id/sync", h.syncExternal)
	d.API.Delete("/calendar/external/:id", h.deleteExternal)

	// The scheduler ticks once a minute; an interval below one tick runs the job on
	// every tick (job_runs stores whole seconds, so a 60 s interval could skip ticks).
	d.Scheduler.Register("calendar.reminders", 30*time.Second, svc.SendDueReminders)
	d.Scheduler.Register("calendar.holidays", 7*24*time.Hour, svc.RefreshAllHolidays)
	d.Scheduler.Register("calendar.external", 30*time.Minute, svc.SyncAllExternal)
}
