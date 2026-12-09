// Package openai talks to any OpenAI-compatible chat completions API:
// OpenAI itself, OpenRouter, Groq, Together, Mistral, DeepSeek, Ollama, vLLM,
// LM Studio, llama.cpp, LiteLLM, Azure OpenAI and many more.
//
// The client is hand-written rather than built on an SDK because compatible
// servers differ in small ways (reasoning fields, think tags, which
// response_format types they accept, max_tokens naming) that an SDK for one
// vendor does not anticipate.
package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	"familyjournal/backend/internal/llm"
)

// DefaultBaseURL is OpenAI's own API.
const DefaultBaseURL = "https://api.openai.com/v1"

// Config configures one OpenAI-compatible endpoint.
type Config struct {
	// Name is the provider's name in errors and logs.
	Name string
	// BaseURL is the API root, such as https://api.openai.com/v1.
	BaseURL string
	APIKey  string
	// AuthStyle is "bearer" (default), "api-key" (Azure) or "none".
	AuthStyle string
	// APIVersion is sent as ?api-version= (Azure).
	APIVersion string
	Headers    map[string]string
	// Extra is merged into every request body.
	Extra map[string]any
	// MaxTokensField is "max_tokens" or "max_completion_tokens" (default
	// for api.openai.com, which wants it for reasoning models; others
	// default to "max_tokens").
	MaxTokensField string
	// NoStreamUsage omits stream_options for servers that reject it.
	NoStreamUsage bool
	// Timeout bounds one attempt of a request (default 2 minutes).
	Timeout time.Duration
	// IdleTimeout aborts a stream that sends nothing for this long
	// (default 1 minute).
	IdleTimeout time.Duration
	HTTPClient  *http.Client
	Retrier     *llm.Retrier
}

// Client is an OpenAI-compatible provider.
type Client struct {
	cfg Config
	hc  *http.Client
}

// New returns a client for cfg.
func New(cfg Config) *Client {
	if cfg.AuthStyle == "" {
		cfg.AuthStyle = "bearer"
	}
	if cfg.Name == "" {
		cfg.Name = "openai"
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.MaxTokensField == "" {
		cfg.MaxTokensField = "max_tokens"
		if strings.Contains(cfg.BaseURL, "api.openai.com") {
			cfg.MaxTokensField = "max_completion_tokens"
		}
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 2 * time.Minute
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = time.Minute
	}
	if cfg.Retrier == nil {
		cfg.Retrier = llm.DefaultRetrier()
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			ResponseHeaderTimeout: 2 * time.Minute,
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConnsPerHost:   16,
		}}
	}
	return &Client{cfg: cfg, hc: hc}
}

// Name returns the configured provider name.
func (c *Client) Name() string { return c.cfg.Name }

// Complete returns the full reply. It streams under the hood, which keeps
// long generations clear of proxy and server timeouts.
func (c *Client) Complete(ctx context.Context, req *llm.Request) (*llm.Response, error) {
	return c.Stream(ctx, req, nil)
}

// Stream sends the request and calls on for every chunk. Each attempt has
// the client's timeout; waiting out a rate limit between attempts does not
// count against it.
func (c *Client) Stream(ctx context.Context, req *llm.Request, on func(llm.Chunk) error) (*llm.Response, error) {
	rt := c.cfg.Retrier
	r := *req
	retries, limited := 0, 0 // failures retried, rate limits waited out
	var waited time.Duration
	for {
		resp, err := c.attempt(ctx, &r, on)
		if err == nil {
			return resp, nil
		}
		var cb *callbackError
		if errors.As(err, &cb) {
			return nil, cb.err // the caller aborted: never retried
		}
		var le *llm.Error
		if errors.As(err, &le) {
			// a server that rejects reasoning_effort gets the request without it
			if le.Status == http.StatusBadRequest && r.ReasoningEffort != "" && mentions(le.Message, "reasoning") {
				slog.InfoContext(ctx, "llm: reasoning_effort rejected, retrying without it", "provider", c.cfg.Name, "error", err.Error())
				r.ReasoningEffort = ""
				continue
			}
			if le.Status == http.StatusTooManyRequests {
				wait := rt.RateLimitBackoff(limited, le)
				if !rt.KeepWaiting(limited, waited, wait) {
					if waited > 0 {
						return nil, fmt.Errorf("%w (still rate limited after waiting %s)", err, waited.Round(time.Second))
					}
					return nil, err
				}
				limited++
				waited += wait
				if werr := llm.WaitRateLimit(ctx, llm.RateLimit{Provider: c.cfg.Name, Wait: wait}); werr != nil {
					return nil, fmt.Errorf("%w (while waiting to retry after: %w)", werr, err)
				}
				continue
			}
			if llm.Retryable(le.Status) && retries < rt.MaxRetries {
				wait := rt.Backoff(retries, le.Response())
				slog.WarnContext(ctx, "llm: retrying", "provider", c.cfg.Name, "attempt", retries+1, "error", err.Error(), "wait", wait)
				if werr := llm.Wait(ctx, wait); werr != nil {
					return nil, fmt.Errorf("%w (while waiting to retry after: %w)", werr, err)
				}
				retries++
				continue
			}
		}
		var se *streamError
		if errors.As(err, &se) && !se.started && retries < rt.MaxRetries && ctx.Err() == nil {
			// the connection failed before any output: safe to retry
			wait := rt.Backoff(retries, nil)
			slog.WarnContext(ctx, "llm: retrying", "provider", c.cfg.Name, "attempt", retries+1, "error", err.Error(), "wait", wait)
			if werr := llm.Wait(ctx, wait); werr != nil {
				return nil, fmt.Errorf("%w (while waiting to retry after: %w)", werr, err)
			}
			retries++
			continue
		}
		return nil, err
	}
}

func (c *Client) attempt(ctx context.Context, req *llm.Request, on func(llm.Chunk) error) (*llm.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	return c.streamOnce(ctx, req, on)
}

// callbackError carries an error returned by the caller's chunk callback,
// which aborts the request without a retry.
type callbackError struct{ err error }

func (e *callbackError) Error() string { return e.err.Error() }
func (e *callbackError) Unwrap() error { return e.err }

// streamError is a transport failure; started tells whether any chunk had
// already been delivered (then a retry would duplicate output).
type streamError struct {
	err     error
	started bool
}

func (e *streamError) Error() string { return e.err.Error() }
func (e *streamError) Unwrap() error { return e.err }

func (c *Client) streamOnce(ctx context.Context, req *llm.Request, on func(llm.Chunk) error) (*llm.Response, error) {
	body, err := c.body(req)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint("/chat/completions"), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	c.headers(hreq)
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Accept", "text/event-stream")
	hresp, err := c.hc.Do(hreq)
	if err != nil {
		return nil, &streamError{err: fmt.Errorf("%s: %w", c.cfg.Name, err)}
	}
	defer hresp.Body.Close()
	if hresp.StatusCode/100 != 2 {
		return nil, c.httpError(hresp)
	}
	mt, _, _ := mime.ParseMediaType(hresp.Header.Get("Content-Type"))
	if mt == "application/json" {
		// the server ignored stream:true
		return c.decodeWhole(hresp.Body, on)
	}

	idle := time.AfterFunc(c.cfg.IdleTimeout, func() {
		cancel(fmt.Errorf("%s: no data for %s", c.cfg.Name, c.cfg.IdleTimeout))
	})
	defer idle.Stop()

	var (
		out     llm.Response
		text    strings.Builder
		reason  strings.Builder
		split   thinkSplitter
		started bool
		// complete is set by [DONE] or a finish reason; a stream that ends
		// without either was cut off
		complete bool
	)
	emit := func(ch llm.Chunk) error {
		if ch.Text == "" && ch.Reasoning == "" {
			return nil
		}
		started = true
		text.WriteString(ch.Text)
		reason.WriteString(ch.Reasoning)
		if on != nil {
			if err := on(ch); err != nil {
				return &callbackError{err}
			}
		}
		return nil
	}
	sc := bufio.NewScanner(hresp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 16<<20)
	for sc.Scan() {
		idle.Reset(c.cfg.IdleTimeout)
		line := sc.Text()
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue // comments (": keep-alive"), event: lines, blank separators
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			complete = true
			break
		}
		var ev chunkEvent
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			continue // tolerate junk lines some proxies inject
		}
		if ev.Error != nil {
			return nil, &llm.Error{Provider: c.cfg.Name, Message: ev.Error.Message, Unsupported: unsupported(ev.Error.Message)}
		}
		if ev.Model != "" {
			out.Model = ev.Model
		}
		if ev.Usage != nil {
			out.Usage = ev.Usage.toUsage()
		}
		for _, ch := range ev.Choices {
			if ch.FinishReason != "" {
				out.Finish = ch.FinishReason
				complete = true
			}
			r := ch.Delta.ReasoningContent + ch.Delta.Reasoning
			t, tr := split.feed(ch.Delta.Content)
			if err := emit(llm.Chunk{Text: t, Reasoning: r + tr}); err != nil {
				return nil, err
			}
		}
	}
	if err := sc.Err(); err != nil {
		if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
			err = cause
		}
		return nil, &streamError{err: fmt.Errorf("%s: stream: %w", c.cfg.Name, err), started: started}
	}
	if ctx.Err() != nil {
		return nil, &streamError{err: context.Cause(ctx), started: started}
	}
	if !complete {
		return nil, &streamError{err: fmt.Errorf("%s: stream ended before the reply was complete", c.cfg.Name), started: started}
	}
	t, tr := split.flush()
	if err := emit(llm.Chunk{Text: t, Reasoning: tr}); err != nil {
		return nil, err
	}
	out.Text = strings.TrimSpace(text.String())
	out.Reasoning = strings.TrimSpace(reason.String())
	out.Usage.Calls = 1
	if out.Model == "" {
		out.Model = req.Model
	}
	return &out, nil
}

func (c *Client) decodeWhole(r io.Reader, on func(llm.Chunk) error) (*llm.Response, error) {
	var whole struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				Reasoning        string `json:"reasoning"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *usage `json:"usage"`
	}
	if err := json.NewDecoder(io.LimitReader(r, 64<<20)).Decode(&whole); err != nil {
		return nil, fmt.Errorf("%s: decode response: %w", c.cfg.Name, err)
	}
	if len(whole.Choices) == 0 {
		return nil, &llm.Error{Provider: c.cfg.Name, Message: "response has no choices", Internal: true}
	}
	ch := whole.Choices[0]
	var split thinkSplitter
	t, tr := split.feed(ch.Message.Content)
	t2, tr2 := split.flush()
	out := &llm.Response{
		Text:      strings.TrimSpace(t + t2),
		Reasoning: strings.TrimSpace(ch.Message.ReasoningContent + ch.Message.Reasoning + tr + tr2),
		Finish:    ch.FinishReason,
		Model:     whole.Model,
	}
	if whole.Usage != nil {
		out.Usage = whole.Usage.toUsage()
	}
	out.Usage.Calls = 1
	if on != nil {
		if err := on(llm.Chunk{Text: out.Text, Reasoning: out.Reasoning}); err != nil {
			return nil, &callbackError{err}
		}
	}
	return out, nil
}

func (c *Client) body(req *llm.Request) ([]byte, error) {
	msgs := make([]map[string]any, 0, len(req.Messages)+1)
	if req.System != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": req.System})
	}
	for i, m := range req.Messages {
		content, err := messageContent(m)
		if err != nil {
			return nil, fmt.Errorf("%s: message %d: %w", c.cfg.Name, i, err)
		}
		msgs = append(msgs, map[string]any{"role": m.Role, "content": content})
	}
	b := map[string]any{"model": req.Model, "messages": msgs, "stream": true}
	if !c.cfg.NoStreamUsage {
		b["stream_options"] = map[string]any{"include_usage": true}
	}
	if req.MaxTokens > 0 {
		b[c.cfg.MaxTokensField] = req.MaxTokens
	}
	if req.Temperature != nil {
		b["temperature"] = *req.Temperature
	}
	if req.ReasoningEffort != "" {
		b["reasoning_effort"] = req.ReasoningEffort
	}
	switch {
	case req.Schema != nil:
		b["response_format"] = map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name":   schemaName(req.Schema.Name),
				"schema": req.Schema.JSON,
				// strict mode demands every property be required; our schemas
				// have optional fields, so validation happens on our side
				"strict": false,
			},
		}
	case req.JSONMode:
		b["response_format"] = map[string]any{"type": "json_object"}
	}
	maps.Copy(b, c.cfg.Extra)
	maps.Copy(b, req.Extra)
	return json.Marshal(b)
}

// messageContent is a message's content on the wire: a plain string for a
// text-only message, else a list of typed parts (text, image_url with a
// data URL, file with a base64 PDF).
func messageContent(m llm.Message) (any, error) {
	if len(m.Parts) == 0 {
		return m.Content, nil
	}
	parts := make([]map[string]any, 0, len(m.Parts)+1)
	for _, p := range m.AllParts() {
		if err := p.Validate(); err != nil {
			return nil, err
		}
		switch p.Type {
		case llm.PartText:
			parts = append(parts, map[string]any{"type": "text", "text": p.Text})
		case llm.PartImage:
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": p.DataURL()}})
		case llm.PartPDF:
			name := p.Filename
			if name == "" {
				name = "document.pdf"
			}
			parts = append(parts, map[string]any{"type": "file", "file": map[string]any{"filename": name, "file_data": p.DataURL()}})
		}
	}
	return parts, nil
}

var schemaNameRe = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

func schemaName(n string) string {
	n = schemaNameRe.ReplaceAllString(n, "_")
	if n == "" {
		return "response"
	}
	return n
}

func (c *Client) endpoint(path string) string {
	u := c.cfg.BaseURL + path
	if c.cfg.APIVersion != "" {
		u += "?api-version=" + c.cfg.APIVersion
	}
	return u
}

func (c *Client) headers(r *http.Request) {
	switch c.cfg.AuthStyle {
	case "bearer":
		if c.cfg.APIKey != "" {
			r.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
		}
	case "api-key":
		r.Header.Set("api-key", c.cfg.APIKey)
	}
	for k, v := range c.cfg.Headers {
		r.Header.Set(k, v)
	}
}

func (c *Client) httpError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	msg := strings.TrimSpace(string(raw))
	var env struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(raw, &env) == nil && len(env.Error) > 0 {
		var obj struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(env.Error, &obj) == nil && obj.Message != "" {
			msg = obj.Message
		} else {
			var s string
			if json.Unmarshal(env.Error, &s) == nil && s != "" {
				msg = s
			}
		}
	}
	if msg == "" {
		msg = resp.Status
	}
	e := &llm.Error{Provider: c.cfg.Name, Status: resp.StatusCode, Message: msg}
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity {
		e.Unsupported = unsupported(msg)
	}
	e.SetResponse(resp)
	return e
}

func unsupported(msg string) bool {
	return mentions(msg, "response_format", "json_schema", "json_object", "structured output", "schema")
}

func mentions(msg string, words ...string) bool {
	m := strings.ToLower(msg)
	for _, w := range words {
		if strings.Contains(m, w) {
			return true
		}
	}
	return false
}

type chunkEvent struct {
	Model   string `json:"model"`
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *usage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type usage struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	PromptTokensDetails struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

func (u *usage) toUsage() llm.Usage {
	return llm.Usage{
		InputTokens:       u.PromptTokens,
		OutputTokens:      u.CompletionTokens,
		CachedInputTokens: u.PromptTokensDetails.CachedTokens,
		ReasoningTokens:   u.CompletionTokensDetails.ReasoningTokens,
	}
}

// thinkSplitter routes <think>…</think> spans in streamed content to the
// reasoning channel, coping with tags split across chunks.
type thinkSplitter struct {
	inThink bool
	// seenText is set once answer text came; later tags are answer content
	seenText bool
	pending  string // a possible partial tag held back from the last chunk
}

const (
	openTag  = "<think>"
	closeTag = "</think>"
)

func (s *thinkSplitter) feed(in string) (text, reasoning string) {
	buf := s.pending + in
	s.pending = ""
	var t, r strings.Builder
	for buf != "" {
		if s.inThink {
			if i := strings.Index(buf, closeTag); i >= 0 {
				r.WriteString(buf[:i])
				buf = buf[i+len(closeTag):]
				s.inThink = false
				continue
			}
			// hold back a suffix that could be the start of the tag
			keep := partialSuffix(buf, closeTag)
			r.WriteString(buf[:len(buf)-keep])
			s.pending = buf[len(buf)-keep:]
			break
		}
		if s.seenText {
			t.WriteString(buf)
			break
		}
		// before any answer text, a think block may open
		trimmed := strings.TrimLeft(buf, " \t\r\n")
		if strings.HasPrefix(trimmed, openTag) {
			buf = trimmed[len(openTag):]
			s.inThink = true
			continue
		}
		if strings.HasPrefix(openTag, trimmed) {
			s.pending = buf // whitespace or a partial tag: wait for more
			break
		}
		s.seenText = true
		t.WriteString(buf)
		break
	}
	return t.String(), r.String()
}

func (s *thinkSplitter) flush() (text, reasoning string) {
	var t, r strings.Builder
	s.write(&t, &r, s.pending)
	s.pending = ""
	return t.String(), r.String()
}

func (s *thinkSplitter) write(t, r *strings.Builder, part string) {
	if s.inThink {
		r.WriteString(part)
	} else {
		t.WriteString(part)
	}
}

func partialSuffix(s, tag string) int {
	for n := min(len(tag)-1, len(s)); n > 0; n-- {
		if strings.HasSuffix(s, tag[:n]) {
			return n
		}
	}
	return 0
}
