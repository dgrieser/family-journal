package core

import (
	"fmt"
	"strings"
	"time"

	"familyjournal/backend/internal/export"
	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

const maxExportPosts = 5000

type journalQuery struct {
	filter   services.DateFilter
	hashtags []string
	persons  []string
	search   string
}

func parseJournalQuery(c *fiber.Ctx, loc *time.Location) (journalQuery, error) {
	var q journalQuery
	from, err := httpx.QueryDate(c, "startDate", time.UTC)
	if err != nil {
		return q, err
	}
	to, err := httpx.QueryDate(c, "endDate", time.UTC)
	if err != nil {
		return q, err
	}
	q.filter = services.DateFilter{Start: from, End: to}
	q.hashtags = splitList(c.Query("hashtags"))
	q.persons = splitList(c.Query("persons"))
	q.search = strings.TrimSpace(c.Query("search"))
	return q, nil
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (h *handler) journalPosts(c *fiber.Ctx) (services.AccessScope, journalQuery, []models.Post, error) {
	scope := middleware.Scope(c)
	if err := scope.Require(services.CapJournalRead); err != nil {
		return scope, journalQuery{}, nil, httpx.Error(err, "")
	}
	q, err := parseJournalQuery(c, scope.Location())
	if err != nil {
		return scope, q, nil, err
	}
	posts, err := h.d.Service.ListAllPosts(scope, q.filter, q.hashtags, q.persons, q.search, maxExportPosts+1)
	if err != nil {
		return scope, q, nil, httpx.Error(err, "failed to load posts")
	}
	if len(posts) > maxExportPosts {
		return scope, q, nil, fiber.NewError(fiber.StatusBadRequest, fmt.Sprintf("more than %d entries match; narrow the period or filters", maxExportPosts))
	}
	// Oldest first reads better in a protocol.
	for i, j := 0, len(posts)-1; i < j; i, j = i+1, j-1 {
		posts[i], posts[j] = posts[j], posts[i]
	}
	return scope, q, posts, nil
}

func authorName(u *models.PostUser) string {
	if u == nil {
		return ""
	}
	if u.DisplayName != nil && *u.DisplayName != "" {
		return *u.DisplayName
	}
	return u.Email
}

func tagNames(tags []models.Hashtag) string {
	names := make([]string, 0, len(tags))
	for _, t := range tags {
		names = append(names, "#"+t.Name)
	}
	return strings.Join(names, " ")
}

func personNames(persons []models.Person) string {
	names := make([]string, 0, len(persons))
	for _, p := range persons {
		names = append(names, p.Name)
	}
	return strings.Join(names, ", ")
}

// Post dates are stored as wall-clock values (no timezone), so they are formatted as is.
func postDate(p models.Post, locale string) string {
	if p.Date.Hour() == 0 && p.Date.Minute() == 0 {
		return export.FormatDate(p.Date, locale)
	}
	return export.FormatDateTime(p.Date, locale)
}

func (h *handler) journalPDF(c *fiber.Ctx) error {
	scope, q, posts, err := h.journalPosts(c)
	if err != nil {
		return err
	}
	loc := scope.Location()
	locale := scope.Locale
	title := map[string]string{"de": "Tagebuch", "en": "Journal"}[locale]
	if title == "" {
		title = "Journal"
	}
	subtitle := ""
	if scope.Family != nil {
		subtitle = scope.Family.Name
	}
	author := ""
	if u, err := h.d.Service.GetUserByID(scope.UserID); err == nil {
		author = u.Email
		if u.DisplayName != nil && *u.DisplayName != "" {
			author = *u.DisplayName
		}
	}
	doc := export.NewPDF(export.Options{Title: title, Subtitle: subtitle, Locale: locale, Location: loc, Author: author})
	period := ""
	if len(posts) > 0 {
		period = export.Period(posts[0].Date, posts[len(posts)-1].Date, locale)
	}
	labels := exportLabels(locale)
	doc.Meta([][2]string{
		{export.T(locale, "period"), period},
		{labels["persons"], strings.Join(q.persons, ", ")},
		{labels["tags"], prefixAll(q.hashtags, "#")},
		{labels["search"], q.search},
		{labels["entries"], fmt.Sprint(len(posts))},
		{export.T(locale, "author"), author},
	})
	withComments := c.QueryBool("comments", true)
	for _, p := range posts {
		head := postDate(p, locale) + " · " + authorName(p.User)
		if names := personNames(p.Persons); names != "" {
			head += " · " + names
		}
		doc.Heading(head)
		doc.Paragraph(p.Text)
		if len(p.Attachments) > 0 {
			var files []string
			for _, a := range p.Attachments {
				files = append(files, a.FileName)
			}
			doc.Small(labels["attachments"] + ": " + strings.Join(files, ", "))
		}
		if withComments {
			for _, cm := range p.Comments {
				name := cm.User.Email
				if cm.User.DisplayName != nil && *cm.User.DisplayName != "" {
					name = *cm.User.DisplayName
				}
				doc.Small("↳ " + export.FormatDateTime(cm.CreatedAt.In(loc), locale) + " " + name + ": " + cm.Text)
			}
		}
	}
	if c.QueryBool("signature") {
		doc.Signature()
	}
	data, err := doc.Bytes()
	if err != nil {
		return httpx.Error(err, "failed to render PDF")
	}
	httpx.Attachment(c, "journal-"+time.Now().In(loc).Format("2006-01-02")+".pdf", "application/pdf")
	return c.Send(data)
}

func (h *handler) journalCSV(c *fiber.Ctx) error {
	scope, _, posts, err := h.journalPosts(c)
	if err != nil {
		return err
	}
	locale := scope.Locale
	l := exportLabels(locale)
	rows := make([][]string, 0, len(posts))
	for _, p := range posts {
		rows = append(rows, []string{postDate(p, locale), authorName(p.User), personNames(p.Persons), tagNames(p.Hashtags), p.Text, fmt.Sprint(len(p.Comments)), fmt.Sprint(len(p.Attachments))})
	}
	data, err := export.CSV([]string{l["date"], l["author"], l["persons"], l["tags"], l["text"], l["comments"], l["attachments"]}, rows, export.Separator(locale))
	if err != nil {
		return httpx.Error(err, "failed to render CSV")
	}
	httpx.Attachment(c, "journal-"+time.Now().In(scope.Location()).Format("2006-01-02")+".csv", "text/csv; charset=utf-8")
	return c.Send(data)
}

func prefixAll(v []string, p string) string {
	out := make([]string, len(v))
	for i, s := range v {
		out[i] = p + s
	}
	return strings.Join(out, " ")
}

func exportLabels(locale string) map[string]string {
	if locale == "en" {
		return map[string]string{"date": "Date", "author": "Author", "persons": "Persons", "tags": "Tags", "text": "Text", "comments": "Comments", "attachments": "Attachments", "search": "Search", "entries": "Entries"}
	}
	return map[string]string{"date": "Datum", "author": "Autor", "persons": "Personen", "tags": "Tags", "text": "Text", "comments": "Kommentare", "attachments": "Anhänge", "search": "Suche", "entries": "Einträge"}
}
