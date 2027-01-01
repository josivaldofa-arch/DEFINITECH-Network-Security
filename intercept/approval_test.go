package intercept

import (
	"context"
	"database/sql"
	"testing"

	"github.com/Autumn-27/artex/db"
)

func openApprovalTestDB(t *testing.T) *db.DB {
	t.Helper()
	dsn, _, err := db.DSN()
	if err != nil {
		t.Skip("no test database configured")
	}
	d, err := db.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestHandleAskDatabaseUnavailableFailsClosed(t *testing.T) {
	raw, err := sql.Open("pgx", "postgres://localhost:5432/unused?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	i := New(&db.DB{DB: raw})
	if i.HandleAsk(context.Background(), 0, Decision{
		Action: "ask", TimeoutEnabled: true, TimeoutSeconds: 1, TimeoutAction: "allow",
	}, "Bash", []byte(`{"command":"whoami"}`)) {
		t.Fatal("approval was allowed while the database was unavailable")
	}
}

func TestHandleAskTimeoutDenies(t *testing.T) {
	d := openApprovalTestDB(t)
	taskID := "broker-timeout-" + t.Name()
	_, _ = d.Exec(`DELETE FROM intercept_pending WHERE task_id=$1`, taskID)
	t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM intercept_pending WHERE task_id=$1`, taskID) })

	ctx := WithTaskContext(context.Background(), taskID, "test-agent", nil)
	i := New(d)
	if i.HandleAsk(ctx, 0, Decision{
		Action: "ask", TimeoutEnabled: true, TimeoutSeconds: 1, TimeoutAction: "deny",
	}, "Bash", []byte(`{"command":"whoami"}`)) {
		t.Fatal("approval timeout was allowed")
	}
	rows, err := d.ListTaskIntercepts(taskID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("approval rows=%d err=%v", len(rows), err)
	}
	detail, err := d.GetInterceptDetail(rows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Status != "timeout" || detail.Audit == nil ||
		detail.Audit.EffectiveAction != "deny" || detail.Audit.ExecutionStatus != "not_executed" {
		t.Fatalf("timeout was not recorded as denied: row=%+v audit=%+v", detail.Status, detail.Audit)
	}
}

func TestHandleAskCancellationDenies(t *testing.T) {
	d := openApprovalTestDB(t)
	taskID := "broker-cancel-" + t.Name()
	_, _ = d.Exec(`DELETE FROM intercept_pending WHERE task_id=$1`, taskID)
	t.Cleanup(func() { _, _ = d.Exec(`DELETE FROM intercept_pending WHERE task_id=$1`, taskID) })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx = WithTaskContext(ctx, taskID, "test-agent", func(a db.Activity) {
		if a.Kind == "intercept_request" {
			cancel()
		}
	})
	i := New(d)
	if i.HandleAsk(ctx, 0, Decision{
		Action: "ask", TimeoutEnabled: true, TimeoutSeconds: 30, TimeoutAction: "allow",
	}, "Bash", []byte(`{"command":"whoami"}`)) {
		t.Fatal("cancelled approval was allowed")
	}
	rows, err := d.ListTaskIntercepts(taskID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("approval rows=%d err=%v", len(rows), err)
	}
	detail, err := d.GetInterceptDetail(rows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Status != "denied" || detail.Audit == nil ||
		detail.Audit.EffectiveAction != "deny" || detail.Audit.ExecutionStatus != "not_executed" {
		t.Fatalf("cancellation was not recorded as denied: row=%+v audit=%+v", detail.Status, detail.Audit)
	}
}
