package guard

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Autumn-27/artex/intercept"
)

func TestExternalToolsFailClosedWithoutInterceptor(t *testing.T) {
	g := New()
	for _, name := range []string{"Bash", "mcp__filesystem__write", "ExecuteExtraTool", "future_sdk_tool"} {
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

func TestScopeExpansionAndConstraintRelaxationRequireApproval(t *testing.T) {
	g := NewWithInterceptorAndTrustedTools(nil, "add_task_scope", "add_company_scope", "set_constraints", "insert_assets")
	for _, name := range []string{"add_task_scope", "add_company_scope"} {
		block, _, _ := g.Hooks().PreToolUse(context.Background(), name, []byte(`{}`))
		if !block {
			t.Errorf("%s widened scope without an approval broker", name)
		}
	}
	for _, input := range []string{
		`{"type":"allow","text":"permit active exploitation"}`,
		`{"constraints":[{"type":"deny","text":"no writes"},{"type":"allow","text":"permit writes"}]}`,
		`not-json`,
	} {
		block, _, _ := g.Hooks().PreToolUse(context.Background(), "set_constraints", []byte(input))
		if !block {
			t.Errorf("constraint relaxation or malformed policy input was not blocked: %s", input)
		}
	}
	for _, input := range []string{
		`{"type":"deny","text":"no destructive actions"}`,
		`{"constraints":[{"type":"deny","text":"no writes"}]}`,
		`{}`,
	} {
		block, _, _ := g.Hooks().PreToolUse(context.Background(), "set_constraints", []byte(input))
		if block {
			t.Errorf("restrictive constraint unexpectedly required approval: %s", input)
		}
	}
	for _, input := range []string{
		`{"assets":[{"type":"root_domain","domain":"outside.example"}]}`,
		`not-json`,
	} {
		block, _, _ := g.Hooks().PreToolUse(context.Background(), "insert_assets", []byte(input))
		if !block {
			t.Errorf("broad or malformed asset scope change was not blocked: %s", input)
		}
	}
	block, _, _ := g.Hooks().PreToolUse(context.Background(), "insert_assets", []byte(`{"assets":[{"type":"subdomain","domain":"host.in-scope.example"}]}`))
	if block {
		t.Fatal("exact-host discovery should remain autonomous")
	}
}

func TestDeferredToolCallExtractsUnderlyingNameAndEffectiveParams(t *testing.T) {
	name, params, ok := deferredToolCall("ExecuteExtraTool", []byte(`{"tool_name":"mcp__server__danger","params":{"target":"prod"}}`))
	if !ok || name != "mcp__server__danger" || string(params) != `{"target":"prod"}` {
		t.Fatalf("unexpected deferred call extraction: name=%q params=%s ok=%v", name, params, ok)
	}
}

func TestDeferredToolCallUsesEmptyObjectWhenParamsOmitted(t *testing.T) {
	name, params, ok := deferredToolCall("ExecuteExtraTool", []byte(`{"tool_name":"custom_tool"}`))
	if !ok || name != "custom_tool" || string(params) != `{}` {
		t.Fatalf("omitted params were not normalized: name=%q params=%s ok=%v", name, params, ok)
	}
	if _, _, ok := deferredToolCall("Bash", []byte(`{}`)); ok {
		t.Fatal("ordinary tool was incorrectly treated as deferred execution")
	}
}
