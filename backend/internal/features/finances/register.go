// Package finances implements shared child expenses: categories with default split,
// expenses with split between parents, recurring plans, receipt OCR, reports with a
// read-only balance and PDF/CSV exports. Only owners and parents have access.
// See docs/plans/coparently-features-and-contact-campaigns.md, section 11.
package finances

import (
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/platform"
	"familyjournal/backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

type handler struct{ s *Service }

// Register adds the routes and jobs of this feature.
func Register(d *platform.Deps) {
	s := NewService(d)
	h := &handler{s: s}
	d.API.Get("/expense-categories", h.categories)
	d.API.Post("/expense-categories", h.createCategory)
	d.API.Put("/expense-categories/:id", h.updateCategory)
	d.API.Delete("/expense-categories/:id", h.deleteCategory)

	d.API.Get("/expenses", h.expenses)
	d.API.Post("/expenses", h.createExpense)
	d.API.Post("/expenses/receipt", h.uploadReceipt)
	d.API.Get("/expenses/:id", h.expense)
	d.API.Put("/expenses/:id", h.updateExpense)
	d.API.Delete("/expenses/:id", h.deleteExpense)
	d.API.Get("/expenses/:id/receipt", h.receipt)

	d.API.Get("/expense-plans", h.plans)
	d.API.Post("/expense-plans", h.createPlan)
	d.API.Put("/expense-plans/:id", h.updatePlan)
	d.API.Delete("/expense-plans/:id", h.deletePlan)

	d.API.Get("/finances/report", h.report)
	d.API.Get("/finances/export.pdf", h.exportPDF)
	d.API.Get("/finances/export.csv", h.exportCSV)

	d.Scheduler.Register("finances.plans", time.Hour, s.RunPlans)
	d.Scheduler.Register("finances.receipt-cleanup", 24*time.Hour, s.CleanupReceipts)
}

func (h *handler) categories(c *fiber.Ctx) error {
	out, err := h.s.Categories(middleware.Scope(c))
	if err != nil {
		return httpx.Error(err, "failed to list categories")
	}
	return c.JSON(out)
}

func (h *handler) createCategory(c *fiber.Ctx) error {
	var in CategoryInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.CreateCategory(middleware.Scope(c), in)
	if err != nil {
		return httpx.Error(err, "failed to create category")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func (h *handler) updateCategory(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in CategoryInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.UpdateCategory(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to update category")
	}
	return c.JSON(out)
}

func (h *handler) deleteCategory(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.DeleteCategory(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete category")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) expenses(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	if err := scope.Require(services.CapFinances); err != nil {
		return httpx.Error(err, "")
	}
	from, err := httpx.QueryDate(c, "from", time.UTC)
	if err != nil {
		return err
	}
	to, err := httpx.QueryDate(c, "to", time.UTC)
	if err != nil {
		return err
	}
	f := ExpenseFilter{
		From: from, To: to, CategoryID: int64(c.QueryInt("category_id")), PersonID: int64(c.QueryInt("person_id")),
		PaidBy: int64(c.QueryInt("paid_by")), Limit: c.QueryInt("limit"),
	}
	// paged=true returns a page with offset, count and per-currency sums of the whole
	// filter; without it the plain list of the newest expenses stays as before.
	if c.QueryBool("paged") {
		f.Offset = c.QueryInt("offset")
		page, err := h.s.ExpensePage(scope, f)
		if err != nil {
			return httpx.Error(err, "failed to list expenses")
		}
		return c.JSON(page)
	}
	out, err := h.s.Expenses(scope, f)
	if err != nil {
		return httpx.Error(err, "failed to list expenses")
	}
	return c.JSON(out)
}

func (h *handler) expense(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	out, err := h.s.Expense(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load expense")
	}
	return c.JSON(out)
}

func (h *handler) createExpense(c *fiber.Ctx) error {
	var in ExpenseInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.CreateExpense(middleware.Scope(c), in)
	if err != nil {
		return httpx.Error(err, "failed to create expense")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func (h *handler) updateExpense(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in ExpenseInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.UpdateExpense(middleware.Scope(c), id, in)
	if err != nil {
		return httpx.Error(err, "failed to update expense")
	}
	return c.JSON(out)
}

func (h *handler) deleteExpense(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.DeleteExpense(middleware.Scope(c), id); err != nil {
		return httpx.Error(err, "failed to delete expense")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) receipt(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	path, name, contentType, err := h.s.ReceiptPath(middleware.Scope(c), id)
	if err != nil {
		return httpx.Error(err, "failed to load receipt")
	}
	httpx.Attachment(c, name, contentType)
	if c.QueryBool("inline") {
		c.Set(fiber.HeaderContentDisposition, "inline")
	}
	return c.SendFile(path)
}

func (h *handler) uploadReceipt(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	if err := scope.Require(services.CapFinances); err != nil {
		return httpx.Error(err, "")
	}
	fh, err := c.FormFile("file")
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "file is required")
	}
	out, err := h.s.UploadReceipt(c.UserContext(), scope, fh)
	if err != nil {
		return httpx.Error(err, "failed to store receipt")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func (h *handler) plans(c *fiber.Ctx) error {
	out, err := h.s.Plans(middleware.Scope(c))
	if err != nil {
		return httpx.Error(err, "failed to list plans")
	}
	return c.JSON(out)
}

func (h *handler) createPlan(c *fiber.Ctx) error {
	var in PlanInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.CreatePlan(middleware.Scope(c), in, time.Now())
	if err != nil {
		return httpx.Error(err, "failed to create plan")
	}
	return c.Status(fiber.StatusCreated).JSON(out)
}

func (h *handler) updatePlan(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	var in PlanInput
	if err := httpx.Body(c, &in); err != nil {
		return err
	}
	out, err := h.s.UpdatePlan(middleware.Scope(c), id, in, time.Now())
	if err != nil {
		return httpx.Error(err, "failed to update plan")
	}
	return c.JSON(out)
}

func (h *handler) deletePlan(c *fiber.Ctx) error {
	id, err := httpx.ID(c, "id")
	if err != nil {
		return err
	}
	if err := h.s.DeletePlan(middleware.Scope(c), id, c.QueryBool("delete_expenses")); err != nil {
		return httpx.Error(err, "failed to delete plan")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// period reads from/to (YYYY-MM-DD); the default is the current year up to today.
func period(c *fiber.Ctx, scope services.AccessScope) (time.Time, time.Time, error) {
	now := time.Now().In(scope.Location())
	from := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if f, err := httpx.QueryDate(c, "from", time.UTC); err != nil {
		return from, to, err
	} else if f != nil {
		from = *f
	}
	if t, err := httpx.QueryDate(c, "to", time.UTC); err != nil {
		return from, to, err
	} else if t != nil {
		to = *t
	}
	return from, to, nil
}

func (h *handler) report(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	from, to, err := period(c, scope)
	if err != nil {
		return err
	}
	out, err := h.s.BuildReport(scope, from, to, c.Query("group"), c.Query("mode"))
	if err != nil {
		return httpx.Error(err, "failed to build report")
	}
	return c.JSON(out)
}

func (h *handler) exportPDF(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	from, to, err := period(c, scope)
	if err != nil {
		return err
	}
	data, name, err := h.s.ExportPDF(scope, from, to)
	if err != nil {
		return httpx.Error(err, "failed to export expenses")
	}
	httpx.Attachment(c, name, "application/pdf")
	return c.Send(data)
}

func (h *handler) exportCSV(c *fiber.Ctx) error {
	scope := middleware.Scope(c)
	from, to, err := period(c, scope)
	if err != nil {
		return err
	}
	data, name, err := h.s.ExportCSV(scope, from, to)
	if err != nil {
		return httpx.Error(err, "failed to export expenses")
	}
	httpx.Attachment(c, name, "text/csv; charset=utf-8")
	return c.Send(data)
}
