package timetable

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"familyjournal/backend/internal/httpx"
	"familyjournal/backend/internal/llm"
	"familyjournal/backend/internal/platform"
	"familyjournal/backend/internal/services"
)

// imageLesson is one lesson as read by the model.
type imageLesson struct {
	Weekday int    `json:"weekday"`
	Period  *int   `json:"period"`
	Starts  string `json:"starts"`
	Ends    string `json:"ends"`
	Subject string `json:"subject"`
	Teacher string `json:"teacher"`
	Room    string `json:"room"`
}

type imageResult struct {
	Lessons []imageLesson `json:"lessons"`
}

var imageSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["lessons"],
  "properties": {
    "lessons": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["weekday", "period", "starts", "ends", "subject", "teacher", "room"],
        "properties": {
          "weekday": {"type": "integer", "minimum": 1, "maximum": 7},
          "period": {"type": ["integer", "null"]},
          "starts": {"type": "string", "description": "HH:MM, 24-hour clock"},
          "ends": {"type": "string", "description": "HH:MM, 24-hour clock"},
          "subject": {"type": "string"},
          "teacher": {"type": "string"},
          "room": {"type": "string"}
        }
      }
    }
  }
}`)

const imageSystem = `You read school timetables from photos, scans and PDFs.
Return every weekly lesson as one entry: weekday 1 = Monday to 5 = Friday (6/7 only if the timetable has weekend lessons),
period number if shown (else null), start and end time as HH:MM in 24-hour format, subject as written (abbreviation if
that is what the timetable shows), teacher and room ("" when not shown). If the timetable shows only period numbers,
use the period times printed on it; if no times are printed at all, use typical German school times
(1: 07:45-08:30, 2: 08:35-09:20, 3: 09:40-10:25, 4: 10:30-11:15, 5: 11:35-12:20, 6: 12:25-13:10, 7: 13:30-14:15, 8: 14:15-15:00).
A double lesson becomes two entries. Ignore breaks, headers and notes.`

func validateImageResult(r *imageResult) error {
	if len(r.Lessons) == 0 {
		return errors.New("no lessons found: return at least one lesson")
	}
	lessons := toLessons(r.Lessons)
	return ValidateLessons(lessons, ModeNone)
}

func toLessons(in []imageLesson) []Lesson {
	out := make([]Lesson, 0, len(in))
	for _, l := range in {
		out = append(out, Lesson{Weekday: l.Weekday, Period: l.Period, Starts: l.Starts, Ends: l.Ends, Subject: l.Subject, Teacher: l.Teacher, Room: l.Room, Week: WeekAll})
	}
	return out
}

// ImportImage reads a timetable photo, scan or PDF with the vision model and returns
// a preview. AI availability errors are mapped with platform.AIError.
func ImportImage(ctx context.Context, d *platform.Deps, scope services.AccessScope, filename string, data []byte) (*Preview, error) {
	if err := scope.Require(services.CapTimetableWrite); err != nil {
		return nil, err
	}
	part, err := llm.MediaPart(filename, data)
	if err != nil {
		return nil, httpx.Invalid("upload a JPEG, PNG, WebP or PDF file")
	}
	client, err := d.AI(scope)
	if err != nil {
		return nil, platform.AIError(err)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	var res imageResult
	usage, err := llm.JSON(ctx, client, llm.RoleVision, imageSystem,
		[]llm.Message{llm.UserWith("Read this timetable.", part)}, "timetable", imageSchema, &res, validateImageResult)
	d.RecordAI(scope, "timetable.image", usage, err)
	if err != nil {
		var pe *llm.ParseError
		if errors.As(err, &pe) {
			return nil, httpx.Invalid("the timetable could not be read from this file")
		}
		return nil, platform.AIError(err)
	}
	lessons := toLessons(res.Lessons)
	if err := ValidateLessons(lessons, ModeNone); err != nil {
		return nil, err
	}
	return &Preview{Source: "image", WeekMode: ModeNone, Lessons: lessons, Weeks: 1}, nil
}
