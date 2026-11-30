package llm

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// Client is the façade features build on (tone check, receipt OCR,
// timetables from images, incident text factualizer, contact list parser).
//
// # Getting a client
//
// Build it once at startup from the environment; it never fails, and an
// unconfigured client simply reports Configured() == false:
//
//	import "familyjournal/backend/internal/llm/factory"
//
//	ai := factory.New(factory.ConfigFromEnv()) // *llm.Client
//	if !ai.Configured() { /* hide or disable AI features */ }
//
// Environment (see factory.ConfigFromEnv): LLM_PROVIDER (openai | anthropic
// | mock, empty = auto-detect), LLM_BASE_URL, LLM_API_KEY, LLM_MODEL,
// LLM_VISION_MODEL, LLM_TIMEOUT_SECONDS, LLM_REASONING_EFFORT; without
// those, ANTHROPIC_API_KEY (+ ANTHROPIC_BASE_URL) or OPENAI_API_KEY
// (+ OPENAI_BASE_URL) are picked up.
//
// In tests, script a mock provider and wrap it:
//
//	import "familyjournal/backend/internal/llm/mock"
//
//	m := mock.New("mock")
//	m.Reply(`{"tone":"friendly"}`)                 // canned replies, in order
//	m.Fail(errors.New("boom"))                     // or a queued error
//	m.Handle(func(req *llm.Request) (string, error) { ... }) // or a hook
//	ai := m.Client()                               // *llm.Client
//	_ = m.Calls()                                  // requests received
//
// # Calls
//
//	func (c *Client) Configured() bool
//	func (c *Client) Text(ctx context.Context, role Role, system string, msgs []Message, maxTokens int) (string, Usage, error)
//	func JSON[T any](ctx context.Context, c *Client, role Role, system string, msgs []Message,
//		schemaName string, schema json.RawMessage, out *T, validate ...func(*T) error) (Usage, error)
//
// Roles are RoleDefault (text) and RoleVision (images and PDFs; it uses
// the default model when no vision model is configured).
//
// Messages: User(text), Assistant(text), and UserWith(text, parts...) for
// multimodal input with ImagePart(mediaType, data) (image/jpeg, image/png,
// image/webp, image/gif), PDFPart(filename, data), TextPart(text), or
// MediaPart(filename, data), which sniffs an upload's bytes and returns an
// image or PDF part. Data is raw bytes; providers base64-encode it.
//
// JSON takes a JSON schema for out (written by hand; there is no schema
// generator). It uses native structured output where the model supports
// it, else JSON mode or schema-in-prompt, decodes leniently, and sends
// unusable replies back for repair up to four times. If *T has a
// Validate() error method, or validate functions are passed, their errors
// trigger the same repair. A reply that never decodes returns *ParseError.
//
// Errors: every call on an unconfigured client returns an error wrapping
// ErrNotConfigured (errors.Is). Provider failures are *Error (HTTP status,
// message with credentials redacted). Rate limits and 5xx are retried
// inside the provider, bounded by the request context.
//
// Lower level: Client.Binding(role) returns the provider and model, and
// CompleteJSON(ctx, binding, Request, out) or binding.Provider.Complete
// take a full Request (temperature, Extra, Tag, max tokens for JSON).
// RenderPrompt / RenderPromptFS render text/template prompts.
//
// A nil *Client behaves as unconfigured.
type Client struct {
	r *Router
}

// NewClient wraps a router; a nil router gives an unconfigured client.
func NewClient(r *Router) *Client {
	if r == nil {
		r = Unconfigured(nil)
	}
	return &Client{r: r}
}

// Router returns the client's router.
func (c *Client) Router() *Router {
	if c == nil {
		return Unconfigured(nil)
	}
	return c.r
}

// Configured reports whether calls can reach a model.
func (c *Client) Configured() bool { return c.Router().Configured() }

// Binding returns the provider and model serving role.
func (c *Client) Binding(role Role) (Binding, error) { return c.Router().Binding(role) }

// Text sends system and msgs to the role's model and returns its reply
// text. maxTokens bounds the reply; 0 lets the provider choose.
func (c *Client) Text(ctx context.Context, role Role, system string, msgs []Message, maxTokens int) (string, Usage, error) {
	b, err := c.Binding(role)
	if err != nil {
		return "", Usage{}, err
	}
	if err := checkMessages(msgs); err != nil {
		return "", Usage{}, err
	}
	req := Request{System: system, Messages: msgs, MaxTokens: maxTokens, Tag: string(role)}
	b.Prepare(&req)
	resp, err := b.Provider.Complete(ctx, &req)
	if err != nil {
		return "", Usage{}, err
	}
	return strings.TrimSpace(StripThinking(resp.Text)), resp.Usage, nil
}

// JSON asks the role's model for a reply following schema and decodes it
// into out. out is only written when a reply decodes and validates.
func JSON[T any](ctx context.Context, c *Client, role Role, system string, msgs []Message, schemaName string, schema json.RawMessage, out *T, validate ...func(*T) error) (Usage, error) {
	b, err := c.Binding(role)
	if err != nil {
		return Usage{}, err
	}
	if err := checkMessages(msgs); err != nil {
		return Usage{}, err
	}
	if len(schema) == 0 || !json.Valid(schema) {
		return Usage{}, errors.New("llm: JSON needs a valid JSON schema")
	}
	req := Request{System: system, Messages: msgs, Tag: schemaName, Schema: &Schema{Name: schemaName, JSON: schema}}
	return CompleteJSON(ctx, b, req, out, validate...)
}

func checkMessages(msgs []Message) error {
	if len(msgs) == 0 {
		return errors.New("llm: no messages")
	}
	return ValidateMessages(msgs)
}
