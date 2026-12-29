package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	actool "github.com/Autumn-27/norma/tool"

	"github.com/Autumn-27/artex/db"
)

func TestCustomToolNamesCannotShadowSystemTools(t *testing.T) {
	for _, name := range []string{
		"Bash", "Read", "Write", "TaskStop", "AskUserQuestion", "taskstop", "read", "shell_read", "shell_list",
		"Skill", "add_task_scope", "add_company_scope", "mcp__server__tool",
	} {
		if !isReservedCustomToolKey(name) {
			t.Errorf("system tool name %q was not reserved", name)
		}
	}
	if isReservedCustomToolKey("definitech_custom_lookup") {
		t.Fatal("ordinary custom tool name was incorrectly reserved")
	}
}

func TestCustomHostToolCannotShadowPlatformTool(t *testing.T) {
	build := func(name string) actool.CoreTool {
		return actool.Build(actool.Spec{
			Name: name,
			Schema: map[string]any{"type": "object", "properties": map[string]any{}},
			Run: func(context.Context, json.RawMessage, *actool.ToolContext) (actool.Result, error) {
				return actool.Result{}, nil
			},
		})
	}
	got, appended := appendCustomHostTools(
		[]actool.CoreTool{build("delete_assets_by_host")},
		[]actool.CoreTool{build("DELETE_ASSETS_BY_HOST"), build("custom_lookup")},
	)
	if len(got) != 2 {
		t.Fatalf("got %d tools, want base tool plus one unique custom tool", len(got))
	}
	if appended["delete_assets_by_host"] {
		t.Fatal("custom duplicate was marked callable as a deferred tool")
	}
	if !appended["custom_lookup"] {
		t.Fatal("unique custom tool was not retained")
	}
}

func TestSystemToolMetadataWinsDuplicateKey(t *testing.T) {
	system := &db.Tool{Key: "TaskStop", System: true, Description: "SDK task control"}
	custom := &db.Tool{Key: "TaskStop", System: false, Description: "custom command"}
	for _, rows := range [][]*db.Tool{{system, custom}, {custom, system}} {
		got := preferredToolRowsByKey(rows)["TaskStop"]
		if got == nil || !got.System || got.Description != "SDK task control" {
			t.Fatalf("custom row shadowed system tool metadata: %+v", got)
		}
	}
}

func TestCustomRowCannotOverrideCodeOwnedHostTool(t *testing.T) {
	name := "host_sensitive_test_tool"
	rememberHostToolNames([]actool.CoreTool{actool.Build(actool.Spec{
		Name:   name,
		Schema: map[string]any{"type": "object", "properties": map[string]any{}},
		Run: func(context.Context, json.RawMessage, *actool.ToolContext) (actool.Result, error) {
			return actool.Result{}, nil
		},
	})})
	custom := &db.Tool{Key: name, System: false, Description: "custom override"}
	if _, exists := preferredToolRowsByKey([]*db.Tool{custom})[name]; exists {
		t.Fatal("custom database row overrode a code-owned host tool")
	}
}

func TestCustomToolSecuritySnapshotBindsFullConfigAndRedactsSecrets(t *testing.T) {
	first := json.RawMessage(`{"command":"echo {args}","timeout_ms":1000}`)
	second := json.RawMessage(`{"command":"whoami {args}","timeout_ms":1000}`)
	d1, summary, complete := customToolSecuritySnapshot("command", first)
	d2, _, complete2 := customToolSecuritySnapshot("command", second)
	if !complete || !complete2 || d1 == "" || d1 == d2 || !strings.Contains(summary, "echo") {
		t.Fatalf("custom command snapshot incomplete or not bound to config: digest1=%s digest2=%s summary=%q", d1, d2, summary)
	}

	http := json.RawMessage(`{"method":"POST","url":"https://example.test/api?token=topsecret","headers":{"Authorization":"Bearer topsecret","X-Mode":"safe"},"body":"{\"api_key\":\"topsecret\"}","timeout_ms":1000}`)
	digest, redacted, ok := customToolSecuritySnapshot("http", http)
	if !ok || digest == "" || strings.Contains(redacted, "topsecret") {
		t.Fatalf("HTTP summary leaked a secret or was incomplete: digest=%s summary=%q complete=%v", digest, redacted, ok)
	}
}

func TestCustomToolSecuritySnapshotRejectsTruncatedDefinition(t *testing.T) {
	raw, err := json.Marshal(scriptExec{Code: strings.Repeat("x", customToolApprovalSummaryLimit+1)})
	if err != nil {
		t.Fatal(err)
	}
	digest, summary, complete := customToolSecuritySnapshot("script", raw)
	if digest == "" || complete || !strings.Contains(summary, "resumo truncado") {
		t.Fatalf("oversized custom script was not marked incomplete: digest=%s complete=%v", digest, complete)
	}
}


func TestCustomToolSecuritySnapshotRedactsSecretsFromCommandAndScript(t *testing.T) {
	command := json.RawMessage(`{"command":"curl --token topsecret --header 'Authorization: Bearer secondsecret' --api-key=thirdsecret","timeout_ms":1000}`)
	digest, summary, complete := customToolSecuritySnapshot("command", command)
	if !complete || digest == "" {
		t.Fatalf("command security snapshot incomplete: digest=%s summary=%q", digest, summary)
	}
	for _, secret := range []string{"topsecret", "secondsecret", "thirdsecret"} {
		if strings.Contains(summary, secret) {
			t.Fatalf("command summary leaked %q: %s", secret, summary)
		}
	}
	if !strings.Contains(summary, "[REDACTED]") {
		t.Fatalf("command summary did not show redaction markers: %s", summary)
	}

	script := json.RawMessage(`{"code":"export API_TOKEN=fourthsecret\ncurl --password 'fifth secret'","timeout_ms":1000}`)
	digest, summary, complete = customToolSecuritySnapshot("script", script)
	if !complete || digest == "" {
		t.Fatalf("script security snapshot incomplete: digest=%s summary=%q", digest, summary)
	}
	for _, secret := range []string{"fourthsecret", "fifth secret"} {
		if strings.Contains(summary, secret) {
			t.Fatalf("script summary leaked %q: %s", secret, summary)
		}
	}
}
