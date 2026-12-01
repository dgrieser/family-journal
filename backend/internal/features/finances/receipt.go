package finances

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime/multipart"
	"slices"
	"strings"
	"time"

	"familyjournal/backend/internal/files"
	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/llm"
	"familyjournal/backend/internal/platform"
	"familyjournal/backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

var receiptTypes = []string{"image/jpeg", "image/png", "image/webp", "image/gif", "application/pdf"}

var receiptSchema = json.RawMessage(fmt.Sprintf(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["merchant", "date", "total_cents", "currency", "category_guess"],
  "properties": {
    "merchant": {"type": "string", "description": "Shop or provider name, empty if unreadable"},
    "date": {"type": "string", "description": "Purchase date as YYYY-MM-DD, empty if unreadable"},
    "total_cents": {"type": "integer", "minimum": 0, "description": "Total amount paid in minor units (cents), 0 if unreadable"},
    "currency": {"type": "string", "description": "ISO 4217 code such as EUR, empty if unknown"},
    "category_guess": {"type": "string", "enum": %s}
  }
}`, mustJSON(append(DefaultCategoryKeys(), ""))))

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

const receiptSystem = `You read receipts and invoices for a family expense book.
Return the merchant, the purchase date, the total amount actually paid (including tax) in cents,
the currency and the best fitting category. Categories: clothing, school, kindergarten, health,
therapy, leisure, sports, holidays, mobility, other. Use an empty string or 0 when a value is not readable.
Do not guess numbers that are not printed on the document.`

// validateSuggestion normalises and checks a model reply.
func validateSuggestion(s *ReceiptSuggestion) error {
	s.Merchant = strings.TrimSpace(s.Merchant)
	if len([]rune(s.Merchant)) > 255 {
		s.Merchant = string([]rune(s.Merchant)[:255])
	}
	s.Currency = strings.ToUpper(strings.TrimSpace(s.Currency))
	if s.Currency != "" && !currencyRe.MatchString(s.Currency) {
		return errors.New("currency must be an ISO 4217 code or empty")
	}
	s.Date = strings.TrimSpace(s.Date)
	if s.Date != "" {
		if _, err := time.Parse("2006-01-02", s.Date); err != nil {
			return errors.New("date must be YYYY-MM-DD or empty")
		}
	}
	if s.TotalCents < 0 {
		return errors.New("total_cents must not be negative")
	}
	if s.CategoryGuess != "" && !slices.Contains(DefaultCategoryKeys(), s.CategoryGuess) {
		return errors.New("category_guess must be one of the listed categories or empty")
	}
	return nil
}

// aiErrorCode turns an AI availability error into a short code for the UI.
func aiErrorCode(err error) string {
	if errors.Is(err, services.ErrPermission) {
		return "forbidden"
	}
	var fe *fiber.Error
	if errors.As(platform.AIError(err), &fe) {
		switch fe.Code {
		case fiber.StatusServiceUnavailable:
			return "unavailable"
		case fiber.StatusForbidden:
			return "disabled"
		case fiber.StatusTooManyRequests:
			return "rate_limited"
		}
	}
	return "failed"
}

// UploadReceipt stores a receipt (image or PDF) and, when AI is available, reads
// merchant, date, total and category from it. The file is kept even when the AI is
// unavailable or fails, so the user can fill in the form by hand.
func (s *Service) UploadReceipt(ctx context.Context, scope services.AccessScope, fh *multipart.FileHeader) (*ReceiptResult, error) {
	if err := scope.Require(services.CapFinances); err != nil {
		return nil, err
	}
	// Answer before the proxy gives up (300 s), so the client gets the stored file ID
	// and can fill in the form by hand when the AI is slow.
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	f, err := s.d.Files.SaveUpload(fh, files.Meta{FamilyID: scope.FamilyID, OwnerType: "receipt", UserID: scope.UserID, AllowedTypes: receiptTypes})
	if err != nil {
		if files.IsClientError(err) {
			return nil, httpx.Invalid("receipt must be an image (JPEG, PNG, WebP, GIF) or a PDF within the size limit")
		}
		return nil, err
	}
	res := &ReceiptResult{FileID: f.ID}
	client, err := s.d.AI(scope)
	if err != nil {
		code := aiErrorCode(err)
		res.AIError = &code
		return res, nil
	}
	data, _, err := s.d.Files.Read(f.ID, scope.FamilyID)
	if err != nil {
		return nil, err
	}
	part, err := llm.MediaPart(f.OriginalName, data)
	if err != nil {
		code := "failed"
		res.AIError = &code
		return res, nil
	}
	var out ReceiptSuggestion
	usage, err := llm.JSON(ctx, client, llm.RoleVision, receiptSystem,
		[]llm.Message{llm.UserWith("Read this receipt.", part)}, "receipt", receiptSchema, &out, validateSuggestion)
	s.d.RecordAI(scope, "receipt", usage, err)
	if err != nil {
		log.Printf("receipt %d: AI: %v", f.ID, err)
		code := aiErrorCode(err)
		res.AIError = &code
		return res, nil
	}
	if out.CategoryGuess != "" {
		if err := s.ensureDefaults(scope.FamilyID); err != nil {
			return nil, err
		}
		var id int64
		if err := s.db.Get(&id, `SELECT id FROM expense_categories WHERE family_id = ? AND default_key = ?`, scope.FamilyID, out.CategoryGuess); err == nil {
			out.CategoryID = &id
		}
	}
	res.Suggestion = &out
	return res, nil
}
