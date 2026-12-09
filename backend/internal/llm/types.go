// Package llm is the backend's provider-neutral interface to language models.
//
// Providers (OpenAI-compatible, Anthropic, mock) live in subpackages and only
// translate between these types and their wire format. Everything above them
// (roles, JSON output with fallbacks, retries) is shared. Most callers only
// need the Client façade in client.go.
package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// Role is the kind of job a call does. Each role can use its own model.
type Role string

// The roles.
const (
	// RoleDefault serves text tasks: tone checks, rewriting, parsing.
	RoleDefault Role = "default"
	// RoleVision serves tasks with images or PDFs: receipt OCR, timetables
	// from photos. It falls back to the default model when no vision model
	// is configured.
	RoleVision Role = "vision"
)

// Message is one turn of a conversation. Content is its plain text; Parts
// holds further content (images, PDFs, more text) sent after Content. A
// message with only Content is plain text.
type Message struct {
	Role    string `json:"role"` // "user" or "assistant"
	Content string `json:"content"`
	Parts   []Part `json:"parts,omitempty"`
}

// User returns a plain-text user message.
func User(content string) Message { return Message{Role: "user", Content: content} }

// UserWith returns a user message with text followed by parts such as
// images or PDFs. text may be empty.
func UserWith(text string, parts ...Part) Message {
	return Message{Role: "user", Content: text, Parts: parts}
}

// Assistant returns a plain-text assistant message.
func Assistant(content string) Message { return Message{Role: "assistant", Content: content} }

// AllParts returns the message as a list of parts: Content as a text part
// (when not empty), then Parts.
func (m Message) AllParts() []Part {
	out := make([]Part, 0, len(m.Parts)+1)
	if m.Content != "" {
		out = append(out, TextPart(m.Content))
	}
	return append(out, m.Parts...)
}

// HasMedia reports whether the message carries an image or a document.
func (m Message) HasMedia() bool {
	for _, p := range m.Parts {
		if p.Type != PartText {
			return true
		}
	}
	return false
}

// Text returns the message's text: Content and its text parts, joined by
// blank lines.
func (m Message) Text() string {
	s := m.Content
	for _, p := range m.Parts {
		if p.Type == PartText && p.Text != "" {
			if s != "" {
				s += "\n\n"
			}
			s += p.Text
		}
	}
	return s
}

// Validate checks every part of the message.
func (m Message) Validate() error {
	for i, p := range m.Parts {
		if err := p.Validate(); err != nil {
			return fmt.Errorf("message part %d: %w", i, err)
		}
	}
	return nil
}

// ValidateMessages checks the parts of every message.
func ValidateMessages(msgs []Message) error {
	for i, m := range msgs {
		if err := m.Validate(); err != nil {
			return fmt.Errorf("message %d: %w", i, err)
		}
	}
	return nil
}

// Schema names a JSON schema the response must follow.
type Schema struct {
	Name string
	JSON json.RawMessage
}

// Request is a provider-neutral completion request.
type Request struct {
	Model    string
	System   string
	Messages []Message
	// MaxTokens bounds the output; 0 lets the provider adapter choose.
	MaxTokens   int
	Temperature *float64
	// ReasoningEffort is "low", "medium" or "high" for models that think.
	ReasoningEffort string
	// Schema asks for JSON following the schema (native structured output).
	Schema *Schema
	// JSONMode asks for a JSON object without enforcing a schema.
	JSONMode bool
	// Extra is merged into the provider's request body (OpenAI-compatible
	// providers only).
	Extra map[string]any
	// Tag labels the call in logs.
	Tag string
}

// Usage counts tokens.
type Usage struct {
	InputTokens       int `json:"input_tokens"`
	OutputTokens      int `json:"output_tokens"`
	ReasoningTokens   int `json:"reasoning_tokens,omitempty"`
	CachedInputTokens int `json:"cached_input_tokens,omitempty"`
	Calls             int `json:"calls"`
}

// Add accumulates o into u.
func (u *Usage) Add(o Usage) {
	u.InputTokens += o.InputTokens
	u.OutputTokens += o.OutputTokens
	u.ReasoningTokens += o.ReasoningTokens
	u.CachedInputTokens += o.CachedInputTokens
	u.Calls += o.Calls
}

// Total is input plus output tokens.
func (u Usage) Total() int { return u.InputTokens + u.OutputTokens }

// Response is a completed model reply.
type Response struct {
	Text      string
	Reasoning string
	// Finish is the provider's stop reason ("stop", "length", "end_turn", …).
	Finish string
	Model  string
	Usage  Usage
}

// Chunk is a streamed piece of a reply.
type Chunk struct {
	Text      string
	Reasoning string
}

// Provider is one configured LLM endpoint.
type Provider interface {
	// Name is the provider's name, used in errors and logs.
	Name() string
	// Complete returns the full reply.
	Complete(ctx context.Context, req *Request) (*Response, error)
	// Stream calls on for each chunk and returns the full reply at the end.
	// An error from on aborts the request.
	Stream(ctx context.Context, req *Request, on func(Chunk) error) (*Response, error)
}

// Caps are what a model supports.
type Caps struct {
	// JSONSchema: native structured output against a schema.
	JSONSchema bool `json:"json_schema"`
	// JSONMode: "reply with a JSON object" without a schema.
	JSONMode bool `json:"json_mode"`
}

// ModelInfo describes a model.
type ModelInfo struct {
	ID   string `json:"id"`
	Caps Caps   `json:"caps"`
	// ReasoningEffort is sent with every request that sets none itself.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
}

// Error is a failed provider call.
type Error struct {
	Provider string
	Status   int
	Message  string
	// Unsupported marks a rejection of a request feature (structured output,
	// reasoning effort), so callers can retry without it.
	Unsupported bool
	// Internal marks a Message written by this code (not the provider), which
	// Error may include. Provider messages can echo private input and stay out
	// of Error (and so out of logs); callers can still inspect Message.
	Internal bool

	header http.Header
}

// SetResponse keeps the response headers (for Retry-After).
func (e *Error) SetResponse(r *http.Response) {
	if r != nil {
		e.header = r.Header.Clone()
	}
}

// Response returns a stub response carrying the kept headers, or nil.
func (e *Error) Response() *http.Response {
	if e.header == nil {
		return nil
	}
	return &http.Response{StatusCode: e.Status, Header: e.header}
}

func (e *Error) Error() string {
	if e.Status == http.StatusTooManyRequests {
		return fmt.Sprintf("%s: HTTP %d: rate limited", e.Provider, e.Status)
	}
	if e.Status > 0 {
		return fmt.Sprintf("%s: HTTP %d", e.Provider, e.Status)
	}
	if e.Internal {
		return fmt.Sprintf("%s: %s", e.Provider, Redact(e.Message))
	}
	return fmt.Sprintf("%s: provider request failed", e.Provider)
}
