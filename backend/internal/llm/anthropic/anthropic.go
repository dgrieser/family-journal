// Package anthropic is the native provider for Claude, built on the
// official Anthropic Go SDK. It uses structured outputs for JSON calls,
// caches the system prompt, sends images and PDFs as base64 content
// blocks, streams thinking separately from the answer, and turns on
// server-side refusal fallbacks for the models that support them.
package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	sdk "github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	"familyjournal/backend/internal/llm"
)

// DefaultModel is used when no model is configured. It reads images and
// PDFs, so it serves the vision role as well.
const DefaultModel = "claude-sonnet-5-5"

// Config configures the provider.
type Config struct {
	// Name is the provider's name in errors and logs.
	Name    string
	APIKey  string
	BaseURL string
	Headers map[string]string
	// NoFallbacks turns off server-side refusal fallbacks, which are on by
	// default for the models that support them.
	NoFallbacks bool
	// Timeout bounds one attempt (default 2 minutes).
	Timeout    time.Duration
	HTTPClient *http.Client
	MaxRetries int
}

// Client is the Anthropic provider.
type Client struct {
	cfg Config
	c   sdk.Client
}

// New returns a client.
func New(cfg Config) *Client {
	if cfg.Name == "" {
		cfg.Name = "anthropic"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 2 * time.Minute
	}
	if cfg.MaxRetries <= 0 {
		cfg.MaxRetries = llm.DefaultMaxAttempts - 1
	}
	opts := []option.RequestOption{option.WithAPIKey(cfg.APIKey), option.WithMaxRetries(cfg.MaxRetries)}
	if cfg.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(cfg.BaseURL))
	}
	if cfg.HTTPClient != nil {
		opts = append(opts, option.WithHTTPClient(cfg.HTTPClient))
	}
	for k, v := range cfg.Headers {
		opts = append(opts, option.WithHeader(k, v))
	}
	return &Client{cfg: cfg, c: sdk.NewClient(opts...)}
}

// Name implements llm.Provider.
func (c *Client) Name() string { return c.cfg.Name }

// Complete implements llm.Provider (streaming under the hood, which keeps
// long replies clear of HTTP timeouts).
func (c *Client) Complete(ctx context.Context, req *llm.Request) (*llm.Response, error) {
	return c.Stream(ctx, req, nil)
}

// Stream implements llm.Provider.
func (c *Client) Stream(ctx context.Context, req *llm.Request, on func(llm.Chunk) error) (*llm.Response, error) {
	params, err := c.params(req)
	if err != nil {
		return nil, err
	}
	// the timeout bounds each attempt; the caller's context bounds them all
	opts := []option.RequestOption{option.WithRequestTimeout(c.cfg.Timeout)}
	if c.fallbacks(req.Model) {
		opts = append(opts, option.WithHeaderAdd("anthropic-beta", "server-side-fallback-2026-07-01"), option.WithJSONSet("fallbacks", "default"))
	}
	stream := c.c.Messages.NewStreaming(ctx, params, opts...)
	defer func() { _ = stream.Close() }()
	var msg sdk.Message
	for stream.Next() {
		ev := stream.Current()
		if err := msg.Accumulate(ev); err != nil {
			return nil, &llm.Error{Provider: c.cfg.Name, Message: "stream: " + err.Error()}
		}
		if on == nil {
			continue
		}
		if d, ok := ev.AsAny().(sdk.ContentBlockDeltaEvent); ok {
			switch delta := d.Delta.AsAny().(type) {
			case sdk.TextDelta:
				if err := on(llm.Chunk{Text: delta.Text}); err != nil {
					return nil, err
				}
			case sdk.ThinkingDelta:
				if err := on(llm.Chunk{Reasoning: delta.Thinking}); err != nil {
					return nil, err
				}
			}
		}
	}
	if err := stream.Err(); err != nil {
		return nil, c.mapError(err)
	}
	if msg.StopReason == "" {
		// the stream closed without its final events
		return nil, &llm.Error{Provider: c.cfg.Name, Message: "stream ended before the reply was complete", Internal: true}
	}
	if msg.StopReason == sdk.StopReasonRefusal {
		reason := string(msg.StopDetails.Category)
		if reason == "" {
			reason = "unspecified"
		}
		return nil, &llm.Error{Provider: c.cfg.Name, Message: "the model declined to answer (refusal: " + reason + ")", Internal: true}
	}
	var text, reasoning strings.Builder
	for _, block := range msg.Content {
		switch b := block.AsAny().(type) {
		case sdk.TextBlock:
			text.WriteString(b.Text)
		case sdk.ThinkingBlock:
			reasoning.WriteString(b.Thinking)
		}
	}
	u := msg.Usage
	return &llm.Response{
		Text:      strings.TrimSpace(text.String()),
		Reasoning: strings.TrimSpace(reasoning.String()),
		Finish:    string(msg.StopReason),
		Model:     string(msg.Model),
		Usage: llm.Usage{
			InputTokens:       int(u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens),
			OutputTokens:      int(u.OutputTokens),
			CachedInputTokens: int(u.CacheReadInputTokens),
			ReasoningTokens:   int(u.OutputTokensDetails.ThinkingTokens),
			Calls:             1,
		},
	}, nil
}

func (c *Client) params(req *llm.Request) (sdk.MessageNewParams, error) {
	maxTokens := int64(req.MaxTokens)
	if maxTokens <= 0 {
		maxTokens = 16000
	}
	p := sdk.MessageNewParams{Model: sdk.Model(req.Model), MaxTokens: maxTokens}
	if req.System != "" {
		// the system prompt is the stable prefix of every call in a run:
		// caching it saves most of the input cost of repeated steps
		p.System = []sdk.TextBlockParam{{Text: req.System, CacheControl: sdk.NewCacheControlEphemeralParam()}}
	}
	for i, m := range req.Messages {
		blocks, err := contentBlocks(m)
		if err != nil {
			return p, fmt.Errorf("%s: message %d: %w", c.cfg.Name, i, err)
		}
		switch m.Role {
		case "assistant":
			p.Messages = append(p.Messages, sdk.NewAssistantMessage(blocks...))
		default:
			p.Messages = append(p.Messages, sdk.NewUserMessage(blocks...))
		}
	}
	if req.ReasoningEffort != "" {
		p.OutputConfig.Effort = sdk.OutputConfigEffort(req.ReasoningEffort)
	}
	if req.Schema != nil {
		var schema map[string]any
		if err := json.Unmarshal(req.Schema.JSON, &schema); err != nil {
			return p, fmt.Errorf("schema %s: %w", req.Schema.Name, err)
		}
		p.OutputConfig.Format = sdk.JSONOutputFormatParam{Schema: strictSchema(schema)}
	}
	// Temperature is deliberately not sent: current Claude models reject
	// non-default sampling parameters.
	return p, nil
}

// contentBlocks turns a message into content blocks: text, base64 images
// and base64 PDF documents.
func contentBlocks(m llm.Message) ([]sdk.ContentBlockParamUnion, error) {
	var blocks []sdk.ContentBlockParamUnion
	for _, part := range m.AllParts() {
		if err := part.Validate(); err != nil {
			return nil, err
		}
		switch part.Type {
		case llm.PartText:
			if part.Text != "" {
				blocks = append(blocks, sdk.NewTextBlock(part.Text))
			}
		case llm.PartImage:
			blocks = append(blocks, sdk.NewImageBlockBase64(part.MediaType, part.Base64()))
		case llm.PartPDF:
			doc := sdk.NewDocumentBlock(sdk.Base64PDFSourceParam{Data: part.Base64()})
			if part.Filename != "" {
				doc.OfDocument.Title = sdk.String(part.Filename)
			}
			blocks = append(blocks, doc)
		}
	}
	if len(blocks) == 0 {
		// the API wants at least one block per message
		blocks = append(blocks, sdk.NewTextBlock(m.Content))
	}
	return blocks, nil
}

// fallbacks reports whether to request server-side refusal fallbacks: on
// the first-party API for the models that accept the "default" form.
func (c *Client) fallbacks(model string) bool {
	if c.cfg.NoFallbacks || (c.cfg.BaseURL != "" && !strings.Contains(c.cfg.BaseURL, "api.anthropic.com")) {
		return false
	}
	for _, prefix := range []string{"claude-opus-5", "claude-sonnet-5-5", "claude-fable-5"} {
		if strings.HasPrefix(model, prefix) {
			return true
		}
	}
	return false
}

func (c *Client) mapError(err error) error {
	var apiErr *sdk.Error
	if errors.As(err, &apiErr) {
		msg := apiErr.RawJSON()
		var env struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(msg), &env) == nil && env.Error.Message != "" {
			msg = env.Error.Message
		}
		if msg == "" {
			msg = apiErr.Error()
		}
		e := &llm.Error{Provider: c.cfg.Name, Status: apiErr.StatusCode, Message: msg}
		if apiErr.StatusCode == http.StatusBadRequest {
			lower := strings.ToLower(msg)
			e.Unsupported = strings.Contains(lower, "output_config") || strings.Contains(lower, "schema") || strings.Contains(lower, "format")
		}
		e.SetResponse(apiErr.Response)
		return e
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		// keep the context error recognizable for callers
		return fmt.Errorf("%s: %w", c.cfg.Name, err)
	}
	return &llm.Error{Provider: c.cfg.Name, Message: err.Error()}
}

// strictSchema adapts a JSON schema to structured outputs: every object
// without its own additionalProperties gets additionalProperties:false, and length/count constraints the
// grammar compiler does not support are dropped (the caller's validator
// checks those).
func strictSchema(v map[string]any) map[string]any {
	out := map[string]any{}
	for k, val := range v {
		switch k {
		case "minItems", "maxItems", "minLength", "maxLength", "pattern", "format", "minimum", "maximum":
			continue
		case "enum", "const", "default", "examples":
			// literal values, not schemas
			out[k] = val
			continue
		case "properties", "$defs", "definitions", "patternProperties":
			// maps of name to schema: the names are not keywords
			if m, ok := val.(map[string]any); ok {
				named := map[string]any{}
				for name, sub := range m {
					named[name] = strictValue(sub)
				}
				out[k] = named
				continue
			}
		}
		out[k] = strictValue(val)
	}
	if _, set := out["additionalProperties"]; !set && out["type"] == "object" {
		// a schema that sets it (a dictionary) keeps its meaning; should
		// the API reject that, the call falls back to the prompt
		out["additionalProperties"] = false
	}
	return out
}

// strictValue adapts a schema-bearing value: a nested schema, or a list of
// them (anyOf, oneOf, allOf, prefixItems).
func strictValue(val any) any {
	switch x := val.(type) {
	case map[string]any:
		return strictSchema(x)
	case []any:
		items := make([]any, len(x))
		for i, item := range x {
			items[i] = strictValue(item)
		}
		return items
	}
	return val
}
