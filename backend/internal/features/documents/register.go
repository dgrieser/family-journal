// Package documents implements the document vault: a folder tree per family (a root
// folder per child and a family-wide parents-only folder, both created lazily),
// documents backed by the files store, saving journal attachments to the vault, and
// merging scanned pages into a PDF. See docs/plans/coparently-features-and-contact-campaigns.md (8.1).
//
// Permissions: documents.read lists and opens, documents.write changes, and
// documents.parents is needed for parents-only folders (also hidden from listings).
package documents

import (
	"fmt"
	"io"
	"mime/multipart"
	"strconv"
	"strings"

	"familyjournal/backend/internal/files"
	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/platform"

	"github.com/gofiber/fiber/v2"
)

type handler struct {
	s        *Service
	maxBytes int64
}

// Register adds the routes of this feature.
func Register(d *platform.Deps) {
	h := &handler{
		s:        &Service{DB: d.DB, Files: d.Files, Notify: d.Notify, Core: d.Service, UploadDir: d.Config.UploadDir},
		maxBytes: d.Config.MaxUploadMB * 1024 * 1024,
	}
	d.API.Get("/document-folders", h.listFolders)
	d.API.Post("/document-folders", h.createFolder)
	d.API.Put("/document-folders/:id", h.updateFolder)
	d.API.Delete("/document-folders/:id", h.deleteFolder)

	d.API.Get("/documents", h.list)
	d.API.Post("/documents", h.upload)
	d.API.Post("/documents/from-attachment", h.fromAttachment)
	d.API.Post("/documents/scan", h.scan)
	d.API.Get("/documents/:id", h.get)
	d.API.Put("/documents/:id", h.update)
	d.API.Delete("/documents/:id", h.delete)
	d.API.Get("/documents/:id/file", h.file)
}

func (h *handler) listFolders(c *fiber.Ctx) error {
	out, err := h.s.ListFolders(middleware.Scope(c))
	if err != nil {
		return httpx.Error(err, "failed to list folders")
	}
	return c.JSON(out)
}

func (h *handler) createFolder(c *fiber.Ctx) error {
	var in FolderInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.CreateFolder(middleware.Scope(c), in)
	if err != nil {
		return httpx.Error(err, "failed to create folder")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func (h *handler) updateFolder(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in FolderInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.UpdateFolder(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to update folder")
	}
	return c.JSON(out)
}

func (h *handler) deleteFolder(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.DeleteFolder(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete folder")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) list(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	f := Filter{Query: c.Query("q"), Category: c.Query("category"), Tag: c.Query("tag")}
	if v := c.QueryInt("folder_id"); v > 0 {
		id := int64(v)
		f.FolderID = &id
	}
	for name, dst := range map[string]*string{"from": &f.From, "to": &f.To} {
		t, err := httpx.QueryDate(c, name, scope.Location())
		if err != nil {
			return err
		}
		if t != nil {
			*dst = t.Format("2006-01-02")
		}
	}
	out, err := h.s.List(scope, f)
	if err != nil {
		return httpx.Error(err, "failed to list documents")
	}
	return c.JSON(out)
}

func (h *handler) get(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	out, err := h.s.Get(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load document")
	}
	return c.JSON(out)
}

// formInput reads the metadata fields of a multipart request.
func formInput(c *fiber.Ctx) Input {
	in := Input{Title: c.FormValue("title"), Category: c.FormValue("category")}
	in.FolderID, _ = strconv.ParseInt(c.FormValue("folder_id"), 10, 64)
	if v := c.FormValue("document_date"); v != "" {
		in.DocumentDate = &v
	}
	if v := c.FormValue("notes"); v != "" {
		in.Notes = &v
	}
	if v := c.FormValue("tags"); v != "" {
		in.Tags = strings.Split(v, ",")
	}
	return in
}

func (h *handler) upload(c *fiber.Ctx) error {
	fh, err := c.FormFile("file")
	if err != nil {
		return httpx.Error(httpx.Invalid("file is required"), "")
	}
	in := formInput(c)
	if strings.TrimSpace(in.Title) == "" {
		in.Title = strings.TrimSuffix(fh.Filename, extOf(fh.Filename))
	}
	out, err := h.s.Create(middleware.Scope(c), in, func(meta files.Meta) (*files.File, error) {
		return h.s.Files.SaveUpload(fh, meta)
	})
	if err != nil {
		return httpx.Error(err, "failed to upload document")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func extOf(name string) string {
	if i := strings.LastIndex(name, "."); i > 0 {
		return name[i:]
	}
	return ""
}

func (h *handler) fromAttachment(c *fiber.Ctx) error {
	var req struct {
		AttachmentID int64 `json:"attachment_id"`
		Input
	}
	if err := httpx.Body(c, &req); err != nil {
		return err
	}
	if req.AttachmentID <= 0 {
		return httpx.Error(httpx.Invalid("attachment_id is required"), "")
	}
	out, err := h.s.FromAttachment(middleware.Scope(c), req.AttachmentID, req.Input)
	if err != nil {
		return httpx.Error(err, "failed to save attachment")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func (h *handler) scan(c *fiber.Ctx) error {
	form, err := c.MultipartForm()
	if err != nil {
		return httpx.Error(httpx.Invalid("invalid form"), "")
	}
	headers := form.File["files[]"]
	if len(headers) == 0 {
		headers = form.File["files"]
	}
	if len(headers) > MaxScanPages {
		return httpx.Error(httpx.Invalid(fmt.Sprintf("at most %d pages", MaxScanPages)), "")
	}
	pages := make([][]byte, 0, len(headers))
	for _, fh := range headers {
		data, err := h.readPart(fh)
		if err != nil {
			return httpx.Error(err, "failed to read page")
		}
		pages = append(pages, data)
	}
	in := formInput(c)
	out, err := h.s.Scan(middleware.Scope(c), in, pages)
	if err != nil {
		return httpx.Error(err, "failed to store scan")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func (h *handler) readPart(fh *multipart.FileHeader) ([]byte, error) {
	if fh.Size > h.maxBytes {
		return nil, httpx.Invalid(files.ErrTooLarge.Error())
	}
	r, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(io.LimitReader(r, h.maxBytes))
}

func (h *handler) update(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in Input
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.Update(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to update document")
	}
	return c.JSON(out)
}

func (h *handler) delete(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.Delete(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete document")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// inlineTypes may be shown in the browser (preview); everything else downloads.
var inlineTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true, "application/pdf": true}

func (h *handler) file(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	path, f, err := h.s.FilePath(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load file")
	}
	httpx.Attachment(c, f.OriginalName, f.FileType)
	if inlineTypes[f.FileType] && !c.QueryBool("download") {
		c.Set(fiber.HeaderContentDisposition, strings.Replace(string(c.Response().Header.Peek(fiber.HeaderContentDisposition)), "attachment", "inline", 1))
	}
	c.Set(fiber.HeaderCacheControl, "private, no-store")
	if err := c.SendFile(path); err != nil {
		return err
	}
	// SendFile derives the type from the extension; keep the sniffed type instead.
	c.Set(fiber.HeaderContentType, f.FileType)
	return nil
}
