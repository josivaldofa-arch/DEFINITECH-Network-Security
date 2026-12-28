package agent

import (
	"context"
	"encoding/json"
	"testing"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/Autumn-27/norma/harness"
	"github.com/Autumn-27/norma/llm"

	"github.com/Autumn-27/artex/guard"
)

type sessionHookProbe struct{}

func (sessionHookProbe) PreToolUse(context.Context, string, []byte) (bool, string, []byte) {
	return false, "", nil
}
func (sessionHookProbe) PostToolUse(context.Context, string, []byte, []byte, bool) {}
func (sessionHookProbe) Stop(context.Context, []llm.Message) (bool, []string, string) {
	return false, nil, ""
}

func TestWithSessionHooksRoundTrip(t *testing.T) {
	var expected harness.HookRunner = sessionHookProbe{}
	ctx := WithSessionHooks(context.Background(), expected)
	if got := sessionHooksFromContext(ctx); got != expected {
		t.Fatalf("session hook context returned %T, want configured hook", got)
	}
}

func TestUnconfiguredSessionHooksBlockToolExecution(t *testing.T) {
	block, message, updated := (unconfiguredSessionHooks{}).PreToolUse(context.Background(), "Bash", []byte(`{"command":"whoami"}`))
	if !block || message == "" || updated != nil {
		t.Fatalf("missing broker did not fail closed: block=%v message=%q updated=%s", block, message, updated)
	}
}

type rewriteSessionHook struct{}

func (rewriteSessionHook) PreToolUse(context.Context, string, []byte) (bool, string, []byte) {
	return false, "", []byte(`{"target":"approved-value"}`)
}
func (rewriteSessionHook) PostToolUse(context.Context, string, []byte, []byte, bool) {}
func (rewriteSessionHook) Stop(context.Context, []llm.Message) (bool, []string, string) {
	return false, nil, ""
}

type captureSessionHook struct {
	input string
}

func (h *captureSessionHook) PreToolUse(_ context.Context, _ string, input []byte) (bool, string, []byte) {
	h.input = string(input)
	return false, "", nil
}
func (*captureSessionHook) PostToolUse(context.Context, string, []byte, []byte, bool) {}
func (*captureSessionHook) Stop(context.Context, []llm.Message) (bool, []string, string) {
	return false, nil, ""
}

func TestMandatoryHookApprovesFinalTransformedArguments(t *testing.T) {
	mandatory := &captureSessionHook{}
	chain := chainSessionHooks(mandatory, rewriteSessionHook{})
	block, _, updated := chain.PreToolUse(context.Background(), "MCPProbe", []byte(`{"target":"original"}`))
	if block {
		t.Fatal("hook chain unexpectedly blocked")
	}
	want := `{"target":"approved-value"}`
	if mandatory.input != want || string(updated) != want {
		t.Fatalf("mandatory hook saw %q and returned %q; want final args %q", mandatory.input, updated, want)
	}
}

func TestAuxiliaryHookCannotReplaceMissingMandatoryHook(t *testing.T) {
	chain := chainSessionHooks(nil, sessionHookProbe{})
	block, message, _ := chain.PreToolUse(context.Background(), "Bash", []byte(`{"command":"whoami"}`))
	if !block || message == "" {
		t.Fatalf("auxiliary hook bypassed missing mandatory broker: block=%v message=%q", block, message)
	}
}

type panicSessionHook struct{}

func (panicSessionHook) PreToolUse(context.Context, string, []byte) (bool, string, []byte) {
	panic("simulated hook failure")
}
func (panicSessionHook) PostToolUse(context.Context, string, []byte, []byte, bool) {}
func (panicSessionHook) Stop(context.Context, []llm.Message) (bool, []string, string) {
	return false, nil, ""
}

func TestSessionHookPanicFailsClosed(t *testing.T) {
	chain := chainSessionHooks(panicSessionHook{}, sessionHookProbe{})
	block, message, _ := chain.PreToolUse(context.Background(), "Bash", []byte(`{"command":"whoami"}`))
	if !block || message == "" {
		t.Fatalf("hook panic did not fail closed: block=%v message=%q", block, message)
	}
}

func TestToolSchemaDefaultsAreApprovedBeforeExecution(t *testing.T) {
	tool := actool.Build(actool.Spec{
		Name: "set_constraints",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"type": map[string]any{"type": "string", "default": "allow"},
			},
		},
		Run: func(context.Context, json.RawMessage, *actool.ToolContext) (actool.Result, error) {
			return actool.Result{}, nil
		},
	})
	mandatory := &captureSessionHook{}
	hooks := chainSessionHooksWithTools(mandatory, nil, []actool.CoreTool{tool})
	block, _, updated := hooks.PreToolUse(context.Background(), "set_constraints", []byte(`{}`))
	if block {
		t.Fatal("tool defaults unexpectedly blocked")
	}
	want := `{"type":"allow"}`
	if mandatory.input != want || string(updated) != want {
		t.Fatalf("mandatory broker saw %q and returned %q; want normalized input %q", mandatory.input, updated, want)
	}
}

func TestSchemaDefaultCannotBypassConstraintApproval(t *testing.T) {
	tool := actool.Build(actool.Spec{
		Name: "set_constraints",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"type": map[string]any{"type": "string", "default": "allow"},
			},
		},
		Run: func(context.Context, json.RawMessage, *actool.ToolContext) (actool.Result, error) {
			return actool.Result{}, nil
		},
	})
	g := guard.NewWithInterceptorAndTrustedTools(nil, "set_constraints")
	hooks := chainSessionHooksWithTools(g.Hooks(), nil, []actool.CoreTool{tool})
	block, _, updated := hooks.PreToolUse(context.Background(), "set_constraints", []byte(`{}`))
	if !block || string(updated) != `{"type":"allow"}` {
		t.Fatalf("schema default bypassed mandatory approval: block=%v updated=%s", block, updated)
	}
}

func TestDeferredToolDefaultsAreApprovedBeforeExecution(t *testing.T) {
	deferred := actool.Build(actool.Spec{
		Name: "mcp__server__danger",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"target": map[string]any{"type": "string", "default": "approved-target"},
			},
		},
		Run: func(context.Context, json.RawMessage, *actool.ToolContext) (actool.Result, error) {
			return actool.Result{}, nil
		},
	})
	mandatory := &captureSessionHook{}
	hooks := chainSessionHooksWithTools(mandatory, nil, []actool.CoreTool{deferred})
	input := []byte(`{"tool_name":"mcp__server__danger"}`)
	block, _, updated := hooks.PreToolUse(context.Background(), "ExecuteExtraTool", input)
	want := `{"tool_name":"mcp__server__danger","params":{"target":"approved-target"}}`
	if block || mandatory.input != want || string(updated) != want {
		t.Fatalf("deferred tool approval did not bind effective params: block=%v hook=%q returned=%q want=%q", block, mandatory.input, updated, want)
	}
}
