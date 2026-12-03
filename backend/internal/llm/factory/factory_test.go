package factory

import (
	"context"
	"errors"
	"testing"
	"time"

	"familyjournal/backend/internal/llm"
	"familyjournal/backend/internal/llm/anthropic"
)

func env(vars map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := vars[k]
		return v, ok
	}
}

func TestConfigFromLookup(t *testing.T) {
	cases := []struct {
		name string
		vars map[string]string
		want Config
	}{
		{"nothing", nil, Config{}},
		{"explicit", map[string]string{
			"LLM_PROVIDER": "OpenAI", "LLM_BASE_URL": "http://h/v1", "LLM_API_KEY": "k", "LLM_MODEL": "m",
			"LLM_VISION_MODEL": "v", "LLM_TIMEOUT_SECONDS": "30", "LLM_REASONING_EFFORT": "low",
			"OPENAI_API_KEY": "ignored",
		}, Config{Provider: "openai", BaseURL: "http://h/v1", APIKey: "k", Model: "m", VisionModel: "v", Timeout: 30 * time.Second, ReasoningEffort: "low"}},
		{"detect anthropic first", map[string]string{"ANTHROPIC_API_KEY": "a", "ANTHROPIC_BASE_URL": "http://a", "OPENAI_API_KEY": "o"},
			Config{Provider: "anthropic", APIKey: "a", BaseURL: "http://a"}},
		{"detect openai", map[string]string{"OPENAI_API_KEY": "o", "LLM_MODEL": "gpt"},
			Config{Provider: "openai", APIKey: "o", Model: "gpt"}},
		{"provider borrows its key", map[string]string{"LLM_PROVIDER": "anthropic", "ANTHROPIC_API_KEY": "a", "OPENAI_API_KEY": "o"},
			Config{Provider: "anthropic", APIKey: "a"}},
		{"base URL alone wins over detection", map[string]string{"LLM_BASE_URL": "http://ollama/v1", "LLM_MODEL": "q", "ANTHROPIC_API_KEY": "a"},
			Config{BaseURL: "http://ollama/v1", Model: "q"}},
		{"bad timeout ignored", map[string]string{"LLM_TIMEOUT_SECONDS": "soon"}, Config{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ConfigFromLookup(env(tc.vars)); got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestRouterChoosesProviderAndModels(t *testing.T) {
	cases := []struct {
		cfg                     Config
		provider, model, vision string
	}{
		{Config{Provider: "anthropic", APIKey: "a"}, "anthropic", anthropic.DefaultModel, anthropic.DefaultModel},
		{Config{APIKey: "sk-ant-xyz", VisionModel: "eyes"}, "anthropic", anthropic.DefaultModel, "eyes"},
		{Config{APIKey: "sk-123", Model: "gpt"}, "openai", "gpt", "gpt"},
		{Config{BaseURL: "http://ollama/v1", Model: "qwen", VisionModel: "llava"}, "openai", "qwen", "llava"},
		{Config{Provider: "mock"}, "mock", "mock", "mock"},
	}
	for _, tc := range cases {
		r, err := Router(tc.cfg)
		if err != nil {
			t.Errorf("%+v: %v", tc.cfg, err)
			continue
		}
		b, _ := r.Binding(llm.RoleDefault)
		v, _ := r.Binding(llm.RoleVision)
		if b.Provider.Name() != tc.provider || b.Model.ID != tc.model || v.Model.ID != tc.vision {
			t.Errorf("%+v: got %s / %s / %s", tc.cfg, b.Provider.Name(), b.Model.ID, v.Model.ID)
		}
	}
}

func TestNewNeverFails(t *testing.T) {
	for _, cfg := range []Config{
		{},
		{Provider: "openai", APIKey: "k"}, // no model
		{Provider: "anthropic"},           // no key
		{Provider: "gemini", APIKey: "k"}, // unknown
	} {
		c := New(cfg)
		if c == nil || c.Configured() {
			t.Errorf("%+v: configured", cfg)
			continue
		}
		_, _, err := c.Text(context.Background(), llm.RoleDefault, "", []llm.Message{llm.User("x")}, 0)
		if !errors.Is(err, llm.ErrNotConfigured) {
			t.Errorf("%+v: err = %v", cfg, err)
		}
	}
	if c := New(Config{Provider: "mock"}); !c.Configured() {
		t.Error("mock not configured")
	}
}

func TestReasoningEffortReachesModels(t *testing.T) {
	r, err := Router(Config{Provider: "mock", VisionModel: "v", ReasoningEffort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []llm.Role{llm.RoleDefault, llm.RoleVision} {
		if b, _ := r.Binding(role); b.Model.ReasoningEffort != "high" {
			t.Errorf("%s: effort %q", role, b.Model.ReasoningEffort)
		}
	}
}
