package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	actool "github.com/Autumn-27/norma/tool"
)

func TestDedupeToolNamesKeepsBaseRegistration(t *testing.T) {
	build := func(description string) actool.CoreTool {
		return actool.Build(actool.Spec{
			Name:        strings.ToLower(description),
			Description: description,
			Schema:      map[string]any{"type": "object", "properties": map[string]any{}},
			Run: func(context.Context, json.RawMessage, *actool.ToolContext) (actool.Result, error) {
				return actool.Result{}, nil
			},
		})
	}
	got := dedupeToolNames([]actool.CoreTool{build("Read")}, []actool.CoreTool{build("read")})
	if len(got) != 1 {
		t.Fatalf("got %d tools, want 1", len(got))
	}
	if got[0].Description() != "Read" {
		t.Fatalf("supplemental tool shadowed base registration: %q", got[0].Description())
	}
}
