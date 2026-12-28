package agent

import (
	"context"
	"testing"

	"github.com/Autumn-27/norma/harness"
	"github.com/Autumn-27/norma/llm"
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
