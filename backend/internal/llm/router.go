package llm

import (
	"errors"
	"fmt"
	"sync"
)

// ErrNotConfigured is wrapped by every error of an unconfigured router or
// client, so handlers can answer "feature unavailable" instead of failing.
var ErrNotConfigured = errors.New("llm: no model configured")

// Binding is the provider and model chosen to serve a role.
type Binding struct {
	Provider Provider
	Model    ModelInfo
	reg      *Registry
}

// Ref is the "provider/model" reference of the binding.
func (b Binding) Ref() string { return b.Provider.Name() + "/" + b.Model.ID }

// Caps returns the model's capabilities, minus any the provider rejected at
// runtime.
func (b Binding) Caps() Caps {
	if b.reg == nil {
		return b.Model.Caps
	}
	return b.reg.caps(b.Ref(), b.Model.Caps)
}

func (b Binding) downgrade(mode jsonMode) {
	if b.reg == nil {
		return
	}
	b.reg.disable(b.Ref(), mode)
}

// Prepare fills a request for the bound model: its ID, and the model's
// reasoning effort when the request sets none.
func (b Binding) Prepare(req *Request) {
	req.Model = b.Model.ID
	if req.ReasoningEffort == "" {
		req.ReasoningEffort = b.Model.ReasoningEffort
	}
}

// Registry remembers capabilities learned at runtime: a model that rejected
// native structured output is not asked for it again.
type Registry struct {
	mu      sync.Mutex
	learned map[string]Caps
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{learned: map[string]Caps{}} }

func (r *Registry) caps(ref string, declared Caps) Caps {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.learned[ref]; ok {
		return c
	}
	return declared
}

func (r *Registry) disable(ref string, mode jsonMode) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.learned[ref]
	if !ok {
		c = Caps{JSONSchema: true, JSONMode: true}
	}
	switch mode {
	case modeSchema:
		c.JSONSchema = false
	case modeObject:
		c.JSONSchema, c.JSONMode = false, false
	}
	r.learned[ref] = c
}

// Router maps roles to models of one provider. It does not change after
// it is built.
type Router struct {
	provider Provider
	models   map[Role]ModelInfo
	reg      *Registry
	// missing explains why no model is configured (Unconfigured).
	missing error
}

// NewRouter builds a router serving each role in models with provider p.
// RoleDefault is required; RoleVision falls back to it.
func NewRouter(p Provider, models map[Role]ModelInfo) (*Router, error) {
	if p == nil {
		return nil, errors.New("llm: router needs a provider")
	}
	r := &Router{provider: p, models: map[Role]ModelInfo{}, reg: NewRegistry()}
	for role, m := range models {
		switch role {
		case RoleDefault, RoleVision:
		default:
			return nil, fmt.Errorf("llm: unknown role %q", role)
		}
		if m.ID == "" {
			continue
		}
		r.models[role] = m
	}
	if _, ok := r.models[RoleDefault]; !ok {
		return nil, errors.New("llm: no model for the default role")
	}
	return r, nil
}

// Unconfigured returns a router without models whose every lookup fails
// with an error wrapping ErrNotConfigured and why, so the server can run
// without a model.
func Unconfigured(why error) *Router {
	if why == nil {
		why = errors.New("no provider configured")
	}
	return &Router{models: map[Role]ModelInfo{}, reg: NewRegistry(), missing: why}
}

// Configured reports whether the router has a model.
func (r *Router) Configured() bool { return r != nil && r.provider != nil && len(r.models) > 0 }

// Why explains why the router is not configured, or returns nil.
func (r *Router) Why() error {
	if r.Configured() {
		return nil
	}
	if r == nil || r.missing == nil {
		return ErrNotConfigured
	}
	return fmt.Errorf("%w: %w", ErrNotConfigured, r.missing)
}

// Binding returns the provider and model serving role. RoleVision falls
// back to the default model.
func (r *Router) Binding(role Role) (Binding, error) {
	if !r.Configured() {
		return Binding{}, r.Why()
	}
	m, ok := r.models[role]
	if !ok {
		switch role {
		case RoleVision:
			m = r.models[RoleDefault]
		default:
			return Binding{}, fmt.Errorf("llm: unknown role %q", role)
		}
	}
	return Binding{Provider: r.provider, Model: m, reg: r.reg}, nil
}
