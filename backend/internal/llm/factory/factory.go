// Package factory builds the llm.Client from a plain configuration,
// detecting the provider from well-known environment variables when none
// is named. It never fails: without a usable configuration the client is
// unconfigured, and the reason is logged.
package factory

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"familyjournal/backend/internal/llm"
	"familyjournal/backend/internal/llm/anthropic"
	"familyjournal/backend/internal/llm/mock"
	"familyjournal/backend/internal/llm/openai"
)

// The providers.
const (
	ProviderOpenAI    = "openai"
	ProviderAnthropic = "anthropic"
	ProviderMock      = "mock"
)

// Config selects and configures the provider.
type Config struct {
	// Provider is "openai" (any OpenAI-compatible API), "anthropic",
	// "mock", or "" to infer it: a BaseURL means OpenAI-compatible, an
	// APIKey starting with "sk-ant-" means Anthropic, any other APIKey
	// means OpenAI.
	Provider string
	// BaseURL is the API root; empty uses the provider's own.
	BaseURL string
	APIKey  string
	// Model serves RoleDefault. Anthropic defaults to
	// anthropic.DefaultModel; OpenAI-compatible providers need one.
	Model string
	// VisionModel serves RoleVision; empty uses Model.
	VisionModel string
	// Timeout bounds one attempt of a request; 0 uses the provider's
	// default (2 minutes).
	Timeout time.Duration
	// ReasoningEffort ("low", "medium", "high") is sent with every call.
	ReasoningEffort string
}

// ConfigFromEnv reads the configuration from the environment:
//
//	LLM_PROVIDER          openai | anthropic | mock | empty (auto-detect)
//	LLM_BASE_URL          API root (OpenAI-compatible servers: Ollama, vLLM, …)
//	LLM_API_KEY           API key
//	LLM_MODEL             model for text tasks
//	LLM_VISION_MODEL      model for images and PDFs (default: LLM_MODEL)
//	LLM_TIMEOUT_SECONDS   per-attempt timeout
//	LLM_REASONING_EFFORT  low | medium | high
//
// Without LLM_PROVIDER, LLM_BASE_URL and LLM_API_KEY, it detects
// ANTHROPIC_API_KEY (with ANTHROPIC_BASE_URL), then OPENAI_API_KEY (with
// OPENAI_BASE_URL). With LLM_PROVIDER set but no LLM_API_KEY, the
// provider's own variables fill in the key and base URL.
func ConfigFromEnv() Config { return ConfigFromLookup(os.LookupEnv) }

// ConfigFromLookup is ConfigFromEnv reading variables through lookup.
func ConfigFromLookup(lookup func(string) (string, bool)) Config {
	get := func(k string) string {
		v, _ := lookup(k)
		return strings.TrimSpace(v)
	}
	cfg := Config{
		Provider:        strings.ToLower(get("LLM_PROVIDER")),
		BaseURL:         get("LLM_BASE_URL"),
		APIKey:          get("LLM_API_KEY"),
		Model:           get("LLM_MODEL"),
		VisionModel:     get("LLM_VISION_MODEL"),
		ReasoningEffort: get("LLM_REASONING_EFFORT"),
	}
	if s := get("LLM_TIMEOUT_SECONDS"); s != "" {
		if n, err := strconv.ParseFloat(s, 64); err == nil && n > 0 {
			cfg.Timeout = time.Duration(n * float64(time.Second))
		} else {
			slog.Warn("llm: ignoring invalid LLM_TIMEOUT_SECONDS", "value", s)
		}
	}
	fromProvider := func(keyEnv, baseEnv string) {
		if cfg.APIKey == "" {
			cfg.APIKey = get(keyEnv)
			cfg.BaseURL = cmp.Or(cfg.BaseURL, get(baseEnv))
		}
	}
	switch cfg.Provider {
	case ProviderAnthropic:
		fromProvider("ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL")
	case ProviderOpenAI:
		fromProvider("OPENAI_API_KEY", "OPENAI_BASE_URL")
	case "":
		if cfg.BaseURL != "" || cfg.APIKey != "" {
			break // inferred from these in New
		}
		if get("ANTHROPIC_API_KEY") != "" {
			cfg.Provider = ProviderAnthropic
			fromProvider("ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL")
		} else if get("OPENAI_API_KEY") != "" {
			cfg.Provider = ProviderOpenAI
			fromProvider("OPENAI_API_KEY", "OPENAI_BASE_URL")
		}
	}
	return cfg
}

// New builds the client for cfg. It never fails: a configuration that
// names no usable provider gives an unconfigured client, and the reason is
// logged.
func New(cfg Config) *llm.Client {
	r, err := Router(cfg)
	if err != nil {
		slog.Warn("llm: AI features disabled", "reason", err.Error())
		return llm.NewClient(llm.Unconfigured(err))
	}
	b, _ := r.Binding(llm.RoleDefault)
	v, _ := r.Binding(llm.RoleVision)
	slog.Info("llm: configured", "provider", b.Provider.Name(), "model", b.Model.ID, "vision_model", v.Model.ID)
	return llm.NewClient(r)
}

// Router builds the router for cfg, or returns why it cannot.
func Router(cfg Config) (*llm.Router, error) {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "" {
		switch {
		case cfg.BaseURL != "":
			provider = ProviderOpenAI
		case strings.HasPrefix(cfg.APIKey, "sk-ant-"):
			provider = ProviderAnthropic
		case cfg.APIKey != "":
			provider = ProviderOpenAI
		default:
			return nil, errors.New("no LLM provider configured: set LLM_PROVIDER/LLM_API_KEY/LLM_MODEL, ANTHROPIC_API_KEY or OPENAI_API_KEY")
		}
	}
	var (
		p    llm.Provider
		caps llm.Caps
	)
	model := cfg.Model
	switch provider {
	case ProviderMock:
		p, caps = mock.New(ProviderMock), llm.Caps{JSONSchema: true, JSONMode: true}
		model = cmp.Or(model, mock.Model)
	case ProviderAnthropic:
		if cfg.APIKey == "" {
			return nil, errors.New("anthropic needs an API key (LLM_API_KEY or ANTHROPIC_API_KEY)")
		}
		p = anthropic.New(anthropic.Config{Name: ProviderAnthropic, APIKey: cfg.APIKey, BaseURL: cfg.BaseURL, Timeout: cfg.Timeout})
		caps = llm.Caps{JSONSchema: true}
		model = cmp.Or(model, anthropic.DefaultModel)
	case ProviderOpenAI:
		if model == "" {
			return nil, errors.New("an OpenAI-compatible provider needs a model (LLM_MODEL)")
		}
		if cfg.APIKey == "" && cfg.BaseURL == "" {
			return nil, errors.New("openai needs an API key (LLM_API_KEY or OPENAI_API_KEY) or a base URL (LLM_BASE_URL)")
		}
		p = openai.New(openai.Config{Name: ProviderOpenAI, BaseURL: cfg.BaseURL, APIKey: cfg.APIKey, Timeout: cfg.Timeout})
		caps = llm.Caps{JSONSchema: true, JSONMode: true}
	default:
		return nil, fmt.Errorf("unknown LLM provider %q (openai, anthropic or mock)", cfg.Provider)
	}
	models := map[llm.Role]llm.ModelInfo{
		llm.RoleDefault: {ID: model, Caps: caps, ReasoningEffort: cfg.ReasoningEffort},
	}
	if cfg.VisionModel != "" {
		models[llm.RoleVision] = llm.ModelInfo{ID: cfg.VisionModel, Caps: caps, ReasoningEffort: cfg.ReasoningEffort}
	}
	return llm.NewRouter(p, models)
}
