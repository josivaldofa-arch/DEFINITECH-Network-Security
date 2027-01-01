package intercept

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/Autumn-27/artex/db"
)

func TestTraceExactCorrelationAndSnapshot(t *testing.T) {
	ctx, trace := WithTrace(context.Background(), "save report", []db.InterceptContextEntry{{Kind: "user", Text: "prior message"}})
	trace.Start("call-a", "Write", []byte(`{"path":"a","n":12345678901234567890}`))
	trace.Append(db.InterceptContextEntry{Kind: "text", Text: "later context"})
	callCtx := WithCall(ctx, "Write", []byte(`{ "n":12345678901234567890, "path":"a" }`))
	// "pending" (the ask path) keeps the full snapshot; see TestAuditAllowDropsSnapshot
	// for why a routine allow does not.
	a := auditFor(callCtx, Decision{Action: "ask"}, 0, "Write", nil, "pending")
	if a.Correlation != "exact" || a.ToolUseID != "call-a" || len(a.Context) != 1 || a.Context[0].Text != "prior message" {
		t.Fatalf("wrong snapshot: %+v", a)
	}
	var got string
	trace.bind("call-a", func(status, output string, cut bool) { got = status + ":" + output })
	trace.Complete("different-call", "wrong", false)
	if got != "" {
		t.Fatal("unrelated result attached")
	}
	trace.Complete("call-a", "written", false)
	trace.Finish()
	if got != "succeeded:written" {
		t.Fatalf("result %q", got)
	}
}

// A rule allow is logged for auditability but must not carry the replay
// snapshot: with the fallback judge on those rows are emitted per tool call, and
// keeping 24×8KiB of context plus a 32KiB prompt each would put hundreds of MB
// into intercept_pending (and from there into the task archive). Decision
// metadata and correlation must survive so the execution result still binds.
func TestAuditAllowDropsSnapshot(t *testing.T) {
	ctx, trace := WithTrace(context.Background(), "a long user prompt", []db.InterceptContextEntry{{Kind: "user", Text: "prior message"}})
	input := []byte(`{"path":"a"}`)
	trace.Start("call-a", "Write", input)
	a := auditFor(WithCall(ctx, "Write", input), Decision{Action: "allow", RuleName: "auto"}, 0, "Write", input, "allowed")
	if a.UserMessage != "" || a.UserTruncated || a.Context != nil || a.ContextTruncated {
		t.Fatalf("allow kept the replay snapshot: %+v", a)
	}
	if a.Correlation != "exact" || a.ToolUseID != "call-a" || a.EffectiveAction != "allow" ||
		a.ExecutionStatus != "awaiting_result" || a.RuleName != "auto" || a.InputDigest == "" {
		t.Fatalf("allow lost decision metadata: %+v", a)
	}

	// A denial is rare and worth the full context, so it keeps its snapshot.
	denied := []byte(`{"path":"b"}`)
	trace.Start("call-b", "Write", denied)
	d := auditFor(WithCall(ctx, "Write", denied), Decision{Action: "deny"}, 0, "Write", denied, "denied")
	if len(d.Context) == 0 || d.Context[0].Text != "prior message" || d.UserMessage == "" {
		t.Fatalf("deny lost the snapshot: %+v", d)
	}
}

func TestTraceIdenticalParallelCallsAreNeverGuessed(t *testing.T) {
	ctx, trace := WithTrace(context.Background(), "test", nil)
	input := []byte(`{"command":"pwd"}`)
	trace.Start("first", "Bash", input)
	trace.Start("second", "Bash", input)
	for range 2 {
		a := auditFor(WithCall(ctx, "Bash", input), Decision{}, 0, "Bash", input, "pending")
		if a.Correlation != "ambiguous" || a.ToolUseID != "" {
			t.Fatalf("guessed identity: %+v", a)
		}
	}
	trace.Complete("first", "first-result", false)
	a := auditFor(WithCall(ctx, "Bash", input), Decision{}, 0, "Bash", input, "pending")
	if a.Correlation != "ambiguous" {
		t.Fatal("ambiguity must survive the other call completing")
	}
}

func TestTraceSequentialIdenticalCallsAndRunIsolation(t *testing.T) {
	ctx, trace := WithTrace(context.Background(), "test", nil)
	input := []byte(`{}`)
	trace.Start("a", "Read", input)
	a := auditFor(WithCall(ctx, "Read", input), Decision{}, 0, "Read", input, "pending")
	trace.Start("b", "Read", input)
	b := auditFor(WithCall(ctx, "Read", input), Decision{}, 0, "Read", input, "pending")
	other, next := WithTrace(context.Background(), "next run", nil)
	next.Start("a", "Read", input)
	c := auditFor(WithCall(other, "Read", input), Decision{}, 0, "Read", input, "pending")
	if a.ToolUseID != "a" || b.ToolUseID != "b" || a.RunID == c.RunID {
		t.Fatal("run or call identities overlap")
	}
}

func TestTraceBoundsAndMissingResult(t *testing.T) {
	ctx, trace := WithTrace(context.Background(), strings.Repeat("中文", promptLimit), nil)
	for range contextLimit + 5 {
		trace.Append(db.InterceptContextEntry{Kind: "text", Text: strings.Repeat("中", entryLimit)})
	}
	trace.Start("a", "Read", []byte(`{}`))
	a := auditFor(WithCall(ctx, "Read", []byte(`{}`)), Decision{}, 0, "Read", nil, "pending")
	if !a.UserTruncated || !a.ContextTruncated || len(a.Context) != contextLimit || !utf8.ValidString(a.UserMessage) {
		t.Fatal("unbounded/invalid snapshot")
	}
	for _, e := range a.Context {
		if len(e.Text) > entryLimit || !utf8.ValidString(e.Text) {
			t.Fatal("invalid entry bound")
		}
	}
	got := ""
	trace.bind("a", func(status, _ string, _ bool) { got = status })
	trace.Finish()
	if got != "unknown" {
		t.Fatalf("missing result presented as %q", got)
	}
}

func TestTraceConcurrentDistinctCalls(t *testing.T) {
	ctx, trace := WithTrace(context.Background(), "test", nil)
	var wg sync.WaitGroup
	for _, id := range []string{"a", "b", "c", "d"} {
		wg.Go(func() {
			input := []byte(`{"path":"` + id + `"}`)
			trace.Start(id, "Read", input)
			a := auditFor(WithCall(ctx, "Read", input), Decision{}, 0, "Read", input, "allowed")
			if a.ToolUseID != id {
				t.Errorf("got %s for %s", a.ToolUseID, id)
			}
			trace.Complete(id, "ok", false)
		})
	}
	wg.Wait()
}

func TestTraceCorrelatesOriginalButAuditsEffectiveToolInput(t *testing.T) {
	ctx, trace := WithTrace(context.Background(), "set task policy", nil)
	original := []byte(`{}`)
	effective := []byte(`{"type":"allow"}`)
	trace.Start("call-defaulted", "set_constraints", original)
	ctx = WithOriginalToolInput(ctx, original)
	a := auditFor(WithCall(ctx, "set_constraints", effective), Decision{Action: "ask"}, 0, "set_constraints", effective, "pending")
	if a.Correlation != "exact" || a.ToolUseID != "call-defaulted" {
		t.Fatalf("normalized input lost original SDK correlation: %+v", a)
	}
	if a.InputDigest != digestInput(effective) {
		t.Fatalf("audit digest %q does not bind effective arguments", a.InputDigest)
	}
}

func TestTraceActionDigestBindsToolAndContext(t *testing.T) {
	input := []byte(`{"command":"systemctl restart sshd","target":"host-1"}`)
	ctx := WithTaskContext(context.Background(), "task-1", "worker", nil)
	ctx, trace := WithTrace(ctx, "review context", nil)
	ctx = WithToolSecurityMetadata(ctx, ToolSecurityMetadata{Digest: "config-v1", Summary: "command template", Complete: true})
	ctx = WithActionContext(ctx, db.InterceptActionContext{TaskID: 17, ExplorationID: 5, IntentID: 9, SessionID: "chat-1", WorkDir: "C:\\tasks\\17", TmpDir: "C:\\temp"})
	trace.Start("tool-use-1", "Bash", input)
	audit := auditFor(WithCall(ctx, "Bash", input), Decision{Action: "ask"}, 42, "Bash", input, "pending")
	if audit.ActionDigest == "" || audit.ToolConfigDigest != "config-v1" || audit.ToolConfigSummary != "command template" {
		t.Fatalf("action/config digest metadata missing: %+v", audit)
	}
	base := audit.ActionDigest
	changed := []string{
		digestAction(43, "task-1", "worker", "Bash", audit.RunID, audit.ToolUseID, audit.ToolConfigDigest, actionContextValue(audit.ActionContext), audit.InputDigest),
		digestAction(42, "task-2", "worker", "Bash", audit.RunID, audit.ToolUseID, audit.ToolConfigDigest, actionContextValue(audit.ActionContext), audit.InputDigest),
		digestAction(42, "task-1", "planner", "Bash", audit.RunID, audit.ToolUseID, audit.ToolConfigDigest, actionContextValue(audit.ActionContext), audit.InputDigest),
		digestAction(42, "task-1", "worker", "Write", audit.RunID, audit.ToolUseID, audit.ToolConfigDigest, actionContextValue(audit.ActionContext), audit.InputDigest),
		digestAction(42, "task-1", "worker", "Bash", audit.RunID, "tool-use-2", audit.ToolConfigDigest, actionContextValue(audit.ActionContext), audit.InputDigest),
		digestAction(42, "task-1", "worker", "Bash", audit.RunID, audit.ToolUseID, audit.ToolConfigDigest, actionContextValue(audit.ActionContext), digestInput([]byte(`{"command":"whoami"}`))),
		digestAction(42, "task-1", "worker", "Bash", audit.RunID, audit.ToolUseID, "config-v2", actionContextValue(audit.ActionContext), audit.InputDigest),
		func() string { changed := actionContextValue(audit.ActionContext); changed.WorkDir += "-changed"; return digestAction(42, "task-1", "worker", "Bash", audit.RunID, audit.ToolUseID, audit.ToolConfigDigest, changed, audit.InputDigest) }(),
	}
	for index, digest := range changed {
		if digest == base {
			t.Fatalf("action digest did not bind changed field %d", index)
		}
	}
}

func TestApprovalMatchesExactCallAndRejectsMutation(t *testing.T) {
	input := []byte(`{"command":"systemctl restart sshd","target":"host-1"}`)
	convID := int64(42)
	taskID := "task-1"
	ctx := WithTaskContext(context.Background(), taskID, "worker", nil)
	ctx, trace := WithTrace(ctx, "review context", nil)
	ctx = WithToolSecurityMetadata(ctx, ToolSecurityMetadata{Digest: "config-v1", Summary: "command template", Complete: true})
	ctx = WithActionContext(ctx, db.InterceptActionContext{TaskID: 17, ExplorationID: 5, IntentID: 9, SessionID: "chat-1", WorkDir: "C:\\tasks\\17", TmpDir: "C:\\temp"})
	trace.Start("tool-use-1", "Bash", input)
	audit := auditFor(WithCall(ctx, "Bash", input), Decision{Action: "ask"}, convID, "Bash", input, "pending")
	detail := &db.InterceptDetail{
		InterceptApprovalRow: db.InterceptApprovalRow{
			InterceptPending: db.InterceptPending{
				ConversationID: &convID,
				TaskID:         &taskID,
				AgentName:      "worker",
				ToolName:       "Bash",
				ToolInput:      json.RawMessage(input),
				Status:         "allowed",
				DecisionSource: "manual",
			},
		},
		Audit: audit,
	}
	if !approvalMatches(detail, audit, convID, taskID, "worker", "Bash", input) {
		t.Fatal("unchanged manually approved call did not match")
	}
	mutated := *detail
	tamperedAudit := *audit
	tamperedAudit.ToolConfigDigest = "different-config"
	mutated.Audit = &tamperedAudit
	if approvalMatches(&mutated, audit, convID, taskID, "worker", "Bash", input) {
		t.Fatal("changed custom-tool config digest retained approval")
	}
	mutated = *detail
	tamperedAudit = *audit
	tamperedAudit.ToolConfigSummary = "different summary"
	mutated.Audit = &tamperedAudit
	if approvalMatches(&mutated, audit, convID, taskID, "worker", "Bash", input) {
		t.Fatal("changed custom-tool config summary retained approval")
	}
	mutated = *detail
	tamperedAudit = *audit
	tamperedAudit.ToolConfigSummary = audit.ToolConfigSummary
	tamperedAudit.ActionContext = &db.InterceptActionContext{TaskID: 17, WorkDir: "changed"}
	mutated.Audit = &tamperedAudit
	if approvalMatches(&mutated, audit, convID, taskID, "worker", "Bash", input) {
		t.Fatal("changed execution context retained approval")
	}
	mutated = *detail
	mutated.ToolInput = json.RawMessage(`{"command":"whoami","target":"host-1"}`)
	if approvalMatches(&mutated, audit, convID, taskID, "worker", "Bash", input) {
		t.Fatal("mutated tool parameters retained approval")
	}
	mutated = *detail
	otherTask := "task-2"
	mutated.TaskID = &otherTask
	if approvalMatches(&mutated, audit, convID, taskID, "worker", "Bash", input) {
		t.Fatal("changed task context retained approval")
	}
	mutated = *detail
	mutated.ToolName = "Write"
	if approvalMatches(&mutated, audit, convID, taskID, "worker", "Bash", input) {
		t.Fatal("changed tool name retained approval")
	}
	mutated = *detail
	ambiguous := *audit
	ambiguous.Correlation = "ambiguous"
	mutated.Audit = &ambiguous
	if approvalMatches(&mutated, audit, convID, taskID, "worker", "Bash", input) {
		t.Fatal("ambiguous SDK correlation was approved")
	}
}
