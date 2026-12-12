package llm

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// nameOnly is a provider that answers everything with an empty reply.
type nameOnly string

func (n nameOnly) Name() string { return string(n) }
func (nameOnly) Complete(context.Context, *Request) (*Response, error) {
	return &Response{}, nil
}
func (nameOnly) Stream(context.Context, *Request, func(Chunk) error) (*Response, error) {
	return &Response{}, nil
}

func TestRouterVisionFallsBackToDefault(t *testing.T) {
	r, err := NewRouter(nameOnly("p"), map[Role]ModelInfo{RoleDefault: {ID: "text"}})
	if err != nil || !r.Configured() {
		t.Fatal(err)
	}
	b, err := r.Binding(RoleVision)
	if err != nil || b.Ref() != "p/text" {
		t.Fatalf("binding=%v err=%v", b, err)
	}
	r, _ = NewRouter(nameOnly("p"), map[Role]ModelInfo{RoleDefault: {ID: "text"}, RoleVision: {ID: "eyes"}})
	if b, _ := r.Binding(RoleVision); b.Model.ID != "eyes" {
		t.Errorf("vision model = %q", b.Model.ID)
	}
	if _, err := r.Binding("planner"); err == nil {
		t.Error("unknown role accepted")
	}
}

func TestNewRouterNeedsDefault(t *testing.T) {
	if _, err := NewRouter(nameOnly("p"), map[Role]ModelInfo{RoleVision: {ID: "eyes"}}); err == nil {
		t.Error("router without default model")
	}
	if _, err := NewRouter(nil, map[Role]ModelInfo{RoleDefault: {ID: "x"}}); err == nil {
		t.Error("router without provider")
	}
}

func TestUnconfiguredRouterAndClient(t *testing.T) {
	why := errors.New("no key")
	c := NewClient(Unconfigured(why))
	if c.Configured() {
		t.Fatal("unconfigured client reports configured")
	}
	_, _, err := c.Text(context.Background(), RoleDefault, "", []Message{User("x")}, 0)
	if !errors.Is(err, ErrNotConfigured) || !errors.Is(err, why) {
		t.Errorf("err = %v", err)
	}
	var out struct{}
	if _, err := JSON(context.Background(), c, RoleVision, "", []Message{User("x")}, "s", json.RawMessage(`{}`), &out); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("JSON err = %v", err)
	}
	var nilClient *Client
	if nilClient.Configured() {
		t.Error("nil client configured")
	}
	if _, _, err := nilClient.Text(context.Background(), RoleDefault, "", []Message{User("x")}, 0); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("nil client err = %v", err)
	}
}

func TestRegistryRemembersRejectedModes(t *testing.T) {
	r, _ := NewRouter(nameOnly("p"), map[Role]ModelInfo{RoleDefault: {ID: "m", Caps: Caps{JSONSchema: true, JSONMode: true}}})
	b, _ := r.Binding(RoleDefault)
	b.downgrade(modeSchema)
	b, _ = r.Binding(RoleDefault)
	if c := b.Caps(); c.JSONSchema || !c.JSONMode {
		t.Errorf("caps = %+v", c)
	}
}

func TestPrepareFillsModelAndEffort(t *testing.T) {
	b := Binding{Provider: nameOnly("p"), Model: ModelInfo{ID: "m", ReasoningEffort: "low"}}
	req := Request{}
	b.Prepare(&req)
	if req.Model != "m" || req.ReasoningEffort != "low" {
		t.Errorf("req = %+v", req)
	}
	req = Request{ReasoningEffort: "high"}
	b.Prepare(&req)
	if req.ReasoningEffort != "high" {
		t.Error("request effort overwritten")
	}
}

func TestMessageParts(t *testing.T) {
	m := UserWith("look", ImagePart(MediaPNG, []byte{1}), TextPart("and this"))
	if len(m.AllParts()) != 3 || !m.HasMedia() || m.Text() != "look\n\nand this" {
		t.Errorf("message = %+v", m)
	}
	if User("x").HasMedia() || len(User("").AllParts()) != 0 {
		t.Error("plain message")
	}
	for _, bad := range []Part{ImagePart("image/tiff", []byte{1}), ImagePart(MediaPNG, nil), PDFPart("a.pdf", nil), {Type: "audio"}} {
		if err := (Message{Parts: []Part{bad}}).Validate(); err == nil {
			t.Errorf("part %+v accepted", bad)
		}
	}
	if p := ImagePart(MediaJPEG, []byte{0xff}); p.DataURL() != "data:image/jpeg;base64,/w==" {
		t.Errorf("data URL = %s", p.DataURL())
	}
}

func TestMediaPartSniffs(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	if p, err := MediaPart("x", png); err != nil || p.Type != PartImage || p.MediaType != MediaPNG {
		t.Errorf("png: %+v %v", p, err)
	}
	if p, err := MediaPart("plan.pdf", []byte("%PDF-1.7\n...")); err != nil || p.Type != PartPDF || p.Filename != "plan.pdf" {
		t.Errorf("pdf: %+v %v", p, err)
	}
	if _, err := MediaPart("x", []byte("just text")); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Errorf("text accepted: %v", err)
	}
}

func TestRenderPrompt(t *testing.T) {
	out, err := RenderPrompt("  {{range $i, $v := .Items}}{{inc $i}}. {{$v}}\n{{end}}{{json .Obj}}  ", map[string]any{
		"Items": []string{"a", "b"}, "Obj": map[string]int{"n": 1},
	})
	if err != nil || out != "1. a\n2. b\n{\n  \"n\": 1\n}" {
		t.Errorf("out=%q err=%v", out, err)
	}
}
