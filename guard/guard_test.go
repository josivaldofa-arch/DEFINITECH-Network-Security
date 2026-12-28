package guard

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Autumn-27/artex/intercept"
)

func TestExternalToolsFailClosedWithoutInterceptor(t *testing.T) {
	g := New()
	for _, name := range []string{"Bash", "mcp__filesystem__write", "future_sdk_tool"} {
		input, _ := json.Marshal(map[string]string{"command": "echo test"})
		block, message, _ := g.Hooks().PreToolUse(context.Background(), name, input)
		if !block || message == "" {
			t.Errorf("%s: expected fail-closed block, got block=%v message=%q", name, block, message)
		}
	}
}

func TestInteractiveShellIsAlwaysDenied(t *testing.T) {
	g := NewWithInterceptor(nil)
	for _, name := range []string{"shell_open", "shell_send"} {
		block, message, _ := g.Hooks().PreToolUse(context.Background(), name, []byte(`{}`))
		if !block || message == "" {
			t.Errorf("%s: expected unconditional block, got block=%v message=%q", name, block, message)
		}
	}
}

func TestTrustedWorkspaceAndDomainToolsDoNotRequireMandatoryApproval(t *testing.T) {
	g := NewWithInterceptorAndTrustedTools(nil, "record_fact")
	for _, name := range []string{"Read", "Write", "Grep", "record_fact"} {
		block, message, _ := g.Hooks().PreToolUse(context.Background(), name, []byte(`{}`))
		if block {
			t.Errorf("%s: trusted tool unexpectedly blocked: %s", name, message)
		}
	}
}

func TestMandatoryApprovalCannotInheritAutomaticAllowOrTimeoutAllow(t *testing.T) {
	got := mandatoryApprovalDecision(intercept.Decision{
		Action: "allow", RuleID: 42, Message: "allow rule", TimeoutEnabled: false,
		TimeoutSeconds: 1, TimeoutAction: "allow",
	})
	if got.Action != "ask" || got.RuleID != 0 || !got.TimeoutEnabled || got.TimeoutSeconds != 300 || got.TimeoutAction != "deny" {
		t.Fatalf("mandatory approval inherited an automatic allow or unsafe timeout: %+v", got)
	}
}
