package mock

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"familyjournal/backend/internal/llm"
)

func TestQueueHandlerAndDefault(t *testing.T) {
	m := New("")
	c := m.Client()
	ctx := context.Background()
	m.Reply("first")
	m.Fail(errors.New("boom"))
	m.Handle(func(req *llm.Request) (string, error) { return "handled: " + LastUser(req), nil })

	if got, _, err := c.Text(ctx, llm.RoleDefault, "sys", []llm.Message{llm.User("a")}, 0); err != nil || got != "first" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if _, _, err := c.Text(ctx, llm.RoleDefault, "", []llm.Message{llm.User("b")}, 0); err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v", err)
	}
	if got, _, _ := c.Text(ctx, llm.RoleVision, "", []llm.Message{llm.UserWith("c", llm.ImagePart(llm.MediaPNG, []byte{1}))}, 0); got != "handled: c" {
		t.Fatalf("got = %q", got)
	}
	m.Handle(nil)
	if got, _, _ := c.Text(ctx, llm.RoleDefault, "", []llm.Message{llm.User("d")}, 0); got != "mock reply: d" {
		t.Fatalf("default = %q", got)
	}
	calls := m.Calls()
	if len(calls) != 4 || calls[0].System != "sys" || !calls[2].Messages[0].HasMedia() || calls[0].Model != Model {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestJSONThroughClient(t *testing.T) {
	m := New("mock")
	m.Reply("not json", "```json\n{\"tone\": \"calm\",}\n```")
	var out struct {
		Tone string `json:"tone"`
	}
	schema := json.RawMessage(`{"type":"object","properties":{"tone":{"type":"string"}},"required":["tone"]}`)
	u, err := llm.JSON(context.Background(), m.Client(), llm.RoleDefault, "Rate the tone.", []llm.Message{llm.User("hi")}, "tone", schema, &out)
	if err != nil || out.Tone != "calm" || u.Calls != 2 {
		t.Fatalf("out=%+v usage=%+v err=%v", out, u, err)
	}
	calls := m.Calls()
	if calls[0].Schema == nil || calls[0].Schema.Name != "tone" {
		t.Errorf("schema not sent: %+v", calls[0])
	}
	if len(calls[1].Messages) != 3 {
		t.Errorf("repair turn missing: %+v", calls[1].Messages)
	}
	m.Reset()
	if len(m.Calls()) != 0 {
		t.Error("reset kept calls")
	}
}
