package server

import (
	"strings"
	"testing"
)

func TestMCPServerAuthorizationRequiresAdminEnablementAndVisibility(t *testing.T) {
	cases := []struct {
		name string
		enabled, direct, skill bool
		want bool
	}{
		{name: "disabled", enabled: false, direct: true, want: false},
		{name: "not-visible", enabled: true, direct: false, skill: false, want: false},
		{name: "direct-visible", enabled: true, direct: true, want: true},
		{name: "skill-gated", enabled: true, skill: true, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mcpServerAuthorized(tc.enabled, tc.direct, tc.skill)
			if got != tc.want {
				t.Fatalf("authorization=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestMCPServerSecuritySnapshotBindsConfigAndRedactsSecrets(t *testing.T) {
	config := map[string]any{
		"name": "scanner",
		"enabled": true,
		"command": "nmap",
		"args": []any{"-sV", "--target=host", "--token", "topsecret"},
		"env": map[string]any{"API_TOKEN": "topsecret"},
		"headers": map[string]any{"Authorization": "Bearer topsecret"},
		"url": "https://example.test/api?token=topsecret",
		"body": "topsecret",
	}
	d1, summary, complete := mcpServerSecuritySnapshot(config, "C:/tasks/41")
	if !complete || d1 == "" || strings.Contains(summary, "topsecret") {
		t.Fatalf("MCP summary incomplete or leaked a secret: digest=%s complete=%v summary=%s", d1, complete, summary)
	}
	config["command"] = "curl"
	d2, _, complete2 := mcpServerSecuritySnapshot(config, "C:/tasks/41")
	d3, _, complete3 := mcpServerSecuritySnapshot(config, "C:/tasks/42")
	if !complete2 || !complete3 || d1 == d2 || d1 == d3 {
		t.Fatalf("MCP digest did not change with execution configuration: first=%s second=%s", d1, d2)
	}
}

func TestMCPServerSecuritySnapshotBlocksOversizedConfig(t *testing.T) {
	config := map[string]any{"name": "large", "script": strings.Repeat("x", customToolApprovalSummaryLimit+1)}
	digest, _, complete := mcpServerSecuritySnapshot(config, "")
	if digest == "" || complete {
		t.Fatalf("oversized MCP config should be incomplete: digest=%s complete=%v", digest, complete)
	}
}
