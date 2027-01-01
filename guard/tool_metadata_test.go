package guard

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/intercept"
	"github.com/Autumn-27/norma/hook"
)

func TestIncompleteCustomToolMetadataBlocksBeforeApproval(t *testing.T) {
	raw, err := sql.Open("pgx", "postgres://localhost:5432/unused?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	ic := intercept.New(&db.DB{DB: raw})
	g := NewWithInterceptor(ic)
	ctx := intercept.WithToolSecurityMetadata(context.Background(), intercept.ToolSecurityMetadata{
		Digest: "config-sha256",
		Summary: "command template omitted",
		Complete: false,
	})
	result := g.requireHumanApproval(ctx, hook.Event{
		ToolName: "custom_command",
		Input: []byte(`{}`),
	}, "")
	if result.Decision != "block" || !strings.Contains(result.Message, "definição do custom tool incompleta") {
		t.Fatalf("incomplete custom-tool definition was not explicitly blocked: %+v", result)
	}
}
