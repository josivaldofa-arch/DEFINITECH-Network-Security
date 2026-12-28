package server

import (
	"context"
	"encoding/json"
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
