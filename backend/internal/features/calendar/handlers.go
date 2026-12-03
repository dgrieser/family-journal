package calendar

import (
	"io"
	"strings"
	"time"

	"familyjournal/backend/internal/files"
	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

type handler struct{ svc *Service }

// queryRange reads the required from/to parameters (RFC 3339 or YYYY-MM-DD in the family timezone).
func queryRange(c *fiber.Ctx, loc *time.Location) (time.Time, time.Time, error) {
	from, err := httpx.QueryTime(c, "from", loc)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	to, err := httpx.QueryTime(c, "to", loc)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if from == nil || to == nil {
		return time.Time{}, time.Time{}, httpx.Invalid("from and to are required")
	}
	return from.UTC(), to.UTC(), nil
}

// queryFilter reads the persons and categories filter. An invalid persons list is
// rejected instead of being dropped, so it never widens the result.
func queryFilter(c *fiber.Ctx) (ListFilter, error) {
	persons, err := httpx.QueryIDList(c, "persons")
	if err != nil {
		return ListFilter{}, err
	}
	f := ListFilter{PersonIDs: persons}
	for _, v := range strings.Split(c.Query("categories"), ",") {
		if v = strings.TrimSpace(v); v != "" {
			f.Categories = append(f.Categories, v)
		}
	}
	return f, nil
}

func (h *handler) list(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	from, to, err := queryRange(c, scope.Location())
	if err != nil {
		return httpx.Error(err, "")
	}
	filter, err := queryFilter(c)
	if err != nil {
		return httpx.Error(err, "")
	}
	items, err := h.svc.List(scope, from, to, filter)
	if err != nil {
		return httpx.Error(err, "failed to list events")
	}
	return c.JSON(items)
}

func (h *handler) get(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	ev, err := h.svc.Get(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load event")
	}
	return c.JSON(ev)
}

func (h *handler) create(c *fiber.Ctx) error {
	var in EventInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	ev, err := h.svc.Create(middleware.Scope(c), in)
	if err != nil {
		return httpx.Error(err, "failed to create event")
	}
	return c.Status(fiber.StatusCreated).JSON(ev)
}

func (h *handler) update(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in EventInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	ev, err := h.svc.Update(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to update event")
	}
	return c.JSON(ev)
}

func (h *handler) remove(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(middleware.Scope(c), id, c.Query("scope"), c.Query("occurrence_start")); err != nil {
		return httpx.Error(err, "failed to delete event")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) requestConfirmations(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var req struct {
		UserIDs []int64 `json:"user_ids"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	scope := middleware.Scope(c)
	if err := h.svc.RequestConfirmations(scope, id, req.UserIDs); err != nil {
		return httpx.Error(err, "failed to request confirmations")
	}
	ev, err := h.svc.Get(scope, id)
	if err != nil {
		return httpx.Error(err, "failed to load event")
	}
	return c.JSON(ev)
}

func (h *handler) respondConfirmation(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var req struct {
		Status  string  `json:"status"`
		Comment *string `json:"comment"`
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	scope := middleware.Scope(c)
	if err := h.svc.RespondConfirmation(scope, id, req.Status, req.Comment); err != nil {
		return httpx.Error(err, "failed to answer confirmation")
	}
	ev, err := h.svc.Get(scope, id)
	if err != nil {
		return httpx.Error(err, "failed to load event")
	}
	return c.JSON(ev)
}

func (h *handler) withdrawConfirmation(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	userID, err := httpx.ID(c, "userId")
	if err != nil {
		return err
	}
	if err := h.svc.WithdrawConfirmation(middleware.Scope(c), id, userID); err != nil {
		return httpx.Error(err, "failed to withdraw confirmation")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) pendingConfirmations(c *fiber.Ctx) error {
	items, err := h.svc.PendingConfirmations(middleware.Scope(c))
	if err != nil {
		return httpx.Error(err, "failed to list confirmations")
	}
	return c.JSON(items)
}

func (h *handler) uploadAttachment(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	scope := middleware.Scope(c)
	ev, err := h.svc.loadEditable(scope, id)
	if err != nil {
		return httpx.Error(err, "failed to load event")
	}
	fh, err := c.FormFile("file")
	if err != nil {
		return httpx.Error(httpx.Invalid("file is required"), "")
	}
	f, err := h.svc.Files.SaveUpload(fh, files.Meta{FamilyID: scope.FamilyID, OwnerType: "event", OwnerID: &ev.ID, UserID: scope.UserID})
	if err != nil {
		if files.IsClientError(err) {
			return httpx.Error(httpx.Invalid(files.Describe(err)), "")
		}
		return httpx.Error(err, "failed to store file")
	}
	return c.Status(fiber.StatusCreated).JSON(f)
}

// eventFile returns a file that belongs to a visible event.
func (h *handler) eventFile(c *fiber.Ctx, write bool) (services.AccessScope, *files.File, error) {
	scope := middleware.Scope(c)
	id, err := httpx.ID(c, "id")
	if err != nil {
		return scope, nil, err
	}
	fileID, err := httpx.ID(c, "fileId")
	if err != nil {
		return scope, nil, err
	}
	if write {
		_, err = h.svc.loadEditable(scope, id)
	} else {
		if err = scope.Require(services.CapCalendarRead); err == nil {
			_, err = h.svc.loadEvent(scope, id)
		}
	}
	if err != nil {
		return scope, nil, err
	}
	f, err := h.svc.Files.Get(fileID, scope.FamilyID)
	if err != nil {
		return scope, nil, err
	}
	if f.OwnerType != "event" || f.OwnerID == nil || *f.OwnerID != id {
		return scope, nil, errNotFound
	}
	return scope, f, nil
}

func (h *handler) downloadAttachment(c *fiber.Ctx) error {
	scope, f, err := h.eventFile(c, false)
	if err != nil {
		return httpx.Error(err, "failed to load file")
	}
	data, _, err := h.svc.Files.Read(f.ID, scope.FamilyID)
	if err != nil {
		return httpx.Error(err, "failed to read file")
	}
	httpx.Attachment(c, f.OriginalName, f.FileType)
	return c.Send(data)
}

func (h *handler) deleteAttachment(c *fiber.Ctx) error {
	scope, f, err := h.eventFile(c, true)
	if err != nil {
		return httpx.Error(err, "failed to load file")
	}
	if err := h.svc.Files.Delete(f.ID, scope.FamilyID); err != nil {
		return httpx.Error(err, "failed to delete file")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) exportICS(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	from, to, err := queryRange(c, scope.Location())
	if err != nil {
		return httpx.Error(err, "")
	}
	filter, err := queryFilter(c)
	if err != nil {
		return httpx.Error(err, "")
	}
	body, err := h.svc.Export(scope, from, to, filter)
	if err != nil {
		return httpx.Error(err, "failed to export events")
	}
	httpx.Attachment(c, "calendar.ics", "text/calendar; charset=utf-8")
	return c.SendString(body)
}

func (h *handler) importICS(c *fiber.Ctx) error {
	fh, err := c.FormFile("file")
	if err != nil {
		return httpx.Error(httpx.Invalid("file is required"), "")
	}
	if fh.Size > maxICSBytes {
		return httpx.Error(httpx.Invalid("file too large"), "")
	}
	r, err := fh.Open()
	if err != nil {
		return httpx.Error(err, "failed to read file")
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, maxICSBytes+1))
	if err != nil {
		return httpx.Error(err, "failed to read file")
	}
	res, err := h.svc.Import(middleware.Scope(c), data)
	if err != nil {
		return httpx.Error(err, "failed to import events")
	}
	return c.JSON(res)
}

func (h *handler) holidays(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	loc := scope.Location()
	from, err := httpx.QueryDate(c, "from", loc)
	if err != nil {
		return err
	}
	to, err := httpx.QueryDate(c, "to", loc)
	if err != nil {
		return err
	}
	if from == nil || to == nil {
		return httpx.Error(httpx.Invalid("from and to are required"), "")
	}
	items, err := h.svc.ListHolidays(c.UserContext(), scope, *from, *to)
	if err != nil {
		return httpx.Error(err, "failed to list holidays")
	}
	return c.JSON(items)
}

func (h *handler) listFeeds(c *fiber.Ctx) error {
	items, err := h.svc.ListFeeds(middleware.Scope(c))
	if err != nil {
		return httpx.Error(err, "failed to list feeds")
	}
	return c.JSON(items)
}

func (h *handler) createFeed(c *fiber.Ctx) error {
	var in FeedInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	feed, url, err := h.svc.CreateFeed(middleware.Scope(c), in)
	if err != nil {
		return httpx.Error(err, "failed to create feed")
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"feed": feed, "url": url})
}

func (h *handler) rotateFeed(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	feed, url, err := h.svc.RotateFeed(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to rotate feed")
	}
	return c.JSON(fiber.Map{"feed": feed, "url": url})
}

func (h *handler) deleteFeed(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteFeed(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete feed")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) publicFeed(c *fiber.Ctx) error {
	body, err := h.svc.FeedICS(c.Params("token"))
	if err != nil {
		if isNoRows(err) {
			return fiber.NewError(fiber.StatusNotFound, "not found")
		}
		return httpx.Error(err, "failed to render feed")
	}
	c.Set(fiber.HeaderCacheControl, "private, max-age=300")
	c.Set(fiber.HeaderXContentTypeOptions, "nosniff")
	c.Set(fiber.HeaderContentType, "text/calendar; charset=utf-8")
	return c.SendString(body)
}

func (h *handler) listExternal(c *fiber.Ctx) error {
	items, err := h.svc.ListExternal(middleware.Scope(c))
	if err != nil {
		return httpx.Error(err, "failed to list external calendars")
	}
	return c.JSON(items)
}

func (h *handler) createExternal(c *fiber.Ctx) error {
	var in ExternalInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	cal, err := h.svc.CreateExternal(c.UserContext(), middleware.Scope(c), in)
	if err != nil {
		return httpx.Error(err, "failed to add external calendar")
	}
	return c.Status(fiber.StatusCreated).JSON(cal)
}

func (h *handler) syncExternal(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	cal, err := h.svc.SyncExternalNow(c.UserContext(), middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to sync external calendar")
	}
	return c.JSON(cal)
}

func (h *handler) deleteExternal(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteExternal(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete external calendar")
	}
	return c.SendStatus(fiber.StatusNoContent)
}
