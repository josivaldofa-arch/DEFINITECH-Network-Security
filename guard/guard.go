// Package guard implements the mandatory pre-execution safety boundary,
// user-configured intercept rules, audit logging, and Observer/G5 attribution.
// Unknown, MCP and shell tools are gated independently of optional DB rules;
// application-owned domain tools and confined workspace tools use the trusted list.
// Every tool call passes through PreToolUse before CoreTool.Call.
package guard

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/artex/intercept"
	"github.com/Autumn-27/norma/hook"
)
// AuditEntry records one gated tool call.
type AuditEntry struct {
	TS      int64  `json:"ts"`
	Tool    string `json:"tool"`
	Action  string `json:"action"` // allow|block
	Reason  string `json:"reason,omitempty"`
	Command string `json:"command,omitempty"`
}

// Guard enforces the side-effect policy via agent-core hooks.
type Guard struct {
	mu          sync.Mutex
	audit       []AuditEntry
	attrib      map[string]int // failure attribution counts (Observer / G5)
	reg         *hook.Registry
	interceptor *intercept.Interceptor
	trustedTools map[string]struct{}
}

// New creates a Guard without optional intercept rules. External and unknown tools
// remain blocked because no approval broker is available.
func New() *Guard { return newGuard(nil, nil) }

// NewWithInterceptor creates a Guard with user-configured intercept rules.
func NewWithInterceptor(ic *intercept.Interceptor) *Guard { return newGuard(ic, nil) }

// NewWithInterceptorAndTrustedTools marks application-owned domain tools as
// trusted. Unknown, MCP and shell tools still require a fresh human approval.
func NewWithInterceptorAndTrustedTools(ic *intercept.Interceptor, trustedTools ...string) *Guard {
	return newGuard(ic, trustedTools)
}

func newGuard(ic *intercept.Interceptor, trustedTools []string) *Guard {
	trusted := map[string]struct{}{}
	for _, name := range []string{"Read", "Write", "Edit", "MultiEdit", "LS", "Glob", "Grep", "WebFetch", "web_search", "WebSearch", "TodoWrite", "TodoRead", "Skill", "AskUserQuestion", "TaskOutput", "TaskStop", "TaskList", "Monitor", "SearchExtraTools"} {
		trusted[name] = struct{}{}
	}
	for _, name := range trustedTools {
		if name != "" {
			trusted[name] = struct{}{}
		}
	}
	g := &Guard{attrib: map[string]int{}, interceptor: ic, trustedTools: trusted}
	g.reg = hook.NewRegistry().
		On(hook.PreToolUse, g.preToolUse).
		On(hook.PostToolUse, g.postToolUse)
	return g
}

// Hooks returns the hook registry to attach to an agent session.
func (g *Guard) Hooks() *hook.Registry { return g.reg }

func (g *Guard) preToolUse(ctx context.Context, ev hook.Event) (result hook.Result) {
	defer func() {
		if recover() != nil {
			result = g.block(ev.ToolName, systemBlockMessage("falha interna do broker; execução negada por segurança"), "")
		}
	}()
	var cmd string
	switch ev.ToolName {
	case "Bash", "shell_open":
		var in struct { Command string `json:"command"` }
		_ = json.Unmarshal(ev.Input, &in)
		cmd = in.Command
	case "shell_send":
		var in struct { Text string `json:"text"` }
		_ = json.Unmarshal(ev.Input, &in)
		cmd = in.Text
	}

	// Interactive shell sessions are outside the approved first-version scope.
	if ev.ToolName == "shell_open" || ev.ToolName == "shell_send" {
		return g.block(ev.ToolName, systemBlockMessage("shell interativo está desabilitado pela política de segurança"), cmd)
	}
	if g.requiresHumanApproval(ev.ToolName, ev.Input) {
		return g.requireHumanApproval(ctx, ev, cmd)
	}

	result = g.applyIntercept(ctx, ev)
	if result.Decision != "block" {
		g.record(ev.ToolName, "allow", "", cmd)
	}
	return result
}

// requiresHumanApproval is deliberately conservative: confined workspace/read tools and
// application-owned domain tools are trusted, except explicit scope/policy relaxations.
// Bash, every MCP tool and every unrecognized SDK/host tool require human approval.
func (g *Guard) requiresHumanApproval(toolName string, input []byte) bool {
	switch toolName {
	case "Bash", "add_task_scope", "add_company_scope":
		// Bash may execute arbitrary commands. These two domain tools explicitly
		// widen the authorized target scope and must never be auto-approved.
		return true
	case "set_constraints":
		// Adding an allow constraint can relax the task's operation boundary.
		// Deny-only constraints are restrictive and remain autonomous.
		return containsAllowConstraint(input)
	case "insert_assets":
		// A root_domain insert auto-adds the entire root domain to task scope.
		// Exact-host discoveries remain autonomous; broad root additions do not.
		return containsRootDomainAsset(input)
	}
	if strings.HasPrefix(toolName, "mcp__") {
		return true
	}
	_, trusted := g.trustedTools[toolName]
	return !trusted
}

func containsAllowConstraint(input []byte) bool {
	var args struct {
		Type string `json:"type"`
		Constraints []struct {
			Type string `json:"type"`
		} `json:"constraints"`
	}
	if err := json.Unmarshal(input, &args); err != nil {
		return true // malformed policy input fails closed
	}
	if len(args.Constraints) > 0 {
		for _, item := range args.Constraints {
			if strings.EqualFold(strings.TrimSpace(item.Type), "allow") {
				return true
			}
		}
		return false
	}
	return strings.EqualFold(strings.TrimSpace(args.Type), "allow")
}


func containsRootDomainAsset(input []byte) bool {
	var args struct {
		Assets []struct {
			Type string `json:"type"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(input, &args); err != nil {
		return true
	}
	for _, asset := range args.Assets {
		if strings.EqualFold(strings.TrimSpace(asset.Type), "root_domain") {
			return true
		}
	}
	return false
}


func deferredToolCall(toolName string, input []byte) (string, []byte, bool) {
	if toolName != "ExecuteExtraTool" {
		return "", nil, false
	}
	var args struct {
		ToolName string          `json:"tool_name"`
		Params   json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(input, &args); err != nil || args.ToolName == "" {
		return "", nil, false
	}
	if len(args.Params) == 0 {
		args.Params = json.RawMessage("{}")
	}
	return args.ToolName, args.Params, true
}

func mandatoryApprovalDecision(dec intercept.Decision) intercept.Decision {
	if dec.Message == "" || dec.Action == "allow" {
		dec.Message = "Esta ferramenta pode produzir efeitos externos; é necessária aprovação humana para esta chamada exata."
	}
	if dec.Action == "allow" {
		// Do not attribute a human approval to an automatic allow rule.
		dec.RuleID = 0
	}
	dec.Action = "ask"
	dec.TimeoutEnabled = true
	dec.TimeoutSeconds = 300
	dec.TimeoutAction = "deny"
	return dec
}

// requireHumanApproval cannot be bypassed by ModeBypass, disabled optional rules,
// an automatic allow rule, or an LLM judge. The pending record stores the exact
// tool input digest and this invocation waits on its own one-shot decision.
func (g *Guard) requireHumanApproval(ctx context.Context, ev hook.Event, cmd string) hook.Result {
	if g.interceptor == nil {
		return g.block(ev.ToolName, systemBlockMessage("broker de aprovação indisponível; execução negada por segurança"), cmd)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return g.block(ev.ToolName, systemBlockMessage("execução cancelada antes da aprovação"), cmd)
	}
	baseCtx := ctx
	ctx = intercept.WithCall(ctx, ev.ToolName, ev.Input)
	if innerName, innerInput, ok := deferredToolCall(ev.ToolName, ev.Input); ok {
		if strings.EqualFold(innerName, "shell_open") || strings.EqualFold(innerName, "shell_send") {
			return g.block(ev.ToolName, systemBlockMessage("shell interativo está desabilitado; execução negada"), cmd)
		}
		if innerDecision, innerMatched := g.interceptor.Match(innerName, innerInput); innerMatched && strings.EqualFold(innerDecision.Action, "deny") {
			g.interceptor.Log(baseCtx, intercept.ConvIDFromContext(baseCtx), innerDecision, innerName, innerInput, "denied")
			return g.block(ev.ToolName, systemBlockMessage(fmt.Sprintf("ferramenta adiada %q bloqueada por regra explícita: %s", innerName, innerDecision.Message)), cmd)
		}
	}
	dec, matched := g.interceptor.Match(ev.ToolName, ev.Input)
	if matched && dec.Action == "deny" {
		g.interceptor.Log(ctx, intercept.ConvIDFromContext(ctx), dec, ev.ToolName, ev.Input, "denied")
		return g.block(ev.ToolName, systemBlockMessage(dec.Message), cmd)
	}
	dec = mandatoryApprovalDecision(dec)
	if metadata, ok := intercept.ToolSecurityMetadataFromContext(ctx); ok {
		if !metadata.Complete || metadata.Digest == "" || strings.TrimSpace(metadata.Summary) == "" {
			return g.block(ev.ToolName, systemBlockMessage("definição do custom tool incompleta; execução negada até que a configuração possa ser apresentada integralmente"), cmd)
		}
		dec.Message = strings.TrimSpace(dec.Message + "\n\nDefinição efetiva da ferramenta (SHA-256 " + metadata.Digest + "):\n" + metadata.Summary)
	}
	if actionContext, ok := intercept.ActionContextFromContext(ctx); ok {
		contextLines := make([]string, 0, 5)
		if actionContext.TaskID > 0 {
			contextLines = append(contextLines, fmt.Sprintf("Tarefa: %d", actionContext.TaskID))
		}
		if actionContext.ExplorationID > 0 {
			contextLines = append(contextLines, fmt.Sprintf("Exploração: %d", actionContext.ExplorationID))
		}
		if actionContext.IntentID > 0 {
			contextLines = append(contextLines, fmt.Sprintf("Intenção: %d", actionContext.IntentID))
		}
		if actionContext.SessionID != "" {
			contextLines = append(contextLines, "Sessão: "+actionContext.SessionID)
		}
		if actionContext.WorkDir != "" {
			contextLines = append(contextLines, "Diretório de execução: "+actionContext.WorkDir)
		}
		if len(contextLines) > 0 {
			dec.Message = strings.TrimSpace(dec.Message + "\n\nContexto vinculado à aprovação:\n" + strings.Join(contextLines, "\n"))
		}
	}
	if !g.interceptor.HandleAsk(ctx, intercept.ConvIDFromContext(ctx), dec, ev.ToolName, ev.Input) {
		return g.block(ev.ToolName, systemBlockMessage("aprovação humana não concedida; recusa, cancelamento, timeout ou falha do broker"), cmd)
	}
	g.record(ev.ToolName, "allow", "aprovado pelo usuário para esta chamada", cmd)
	return hook.Result{}
}

// applyIntercept evaluates user-configured intercept rules against the tool call.
// Both rules and the fallback judge receive the complete tool input.
func (g *Guard) applyIntercept(ctx context.Context, ev hook.Event) hook.Result {
	if g.interceptor == nil {
		return hook.Result{}
	}
	if !g.interceptor.IsToolEnabled(ev.ToolName) {
		return hook.Result{}
	}
	ctx = intercept.WithCall(ctx, ev.ToolName, ev.Input)
	dec, matched := g.interceptor.Match(ev.ToolName, ev.Input)
	if !matched {
		// No rule matched. Ask the LLM fallback judge (if enabled); when it is off
		// or unwired, keep current behavior and allow.
		d, judged := g.interceptor.Judge(ctx, ev.ToolName, ev.Input)
		if !judged {
			return hook.Result{}
		}
		dec = d
	}
	switch dec.Action {
	case "deny":
		// 观测:deny 命中不阻塞审批,直接记一条 denied（历史/任务拦截页可见）。
		g.interceptor.Log(ctx, intercept.ConvIDFromContext(ctx), dec, ev.ToolName, ev.Input, "denied")
		return g.block(ev.ToolName, systemBlockMessage(dec.Message), "")
	case "allow":
		// Record explicit rule and model approvals so review details remain auditable.
		g.interceptor.Log(ctx, intercept.ConvIDFromContext(ctx), dec, ev.ToolName, ev.Input, "allowed")
		return hook.Result{}
	case "ask":
		// If the worker context is already cancelled (task stopped / killed), block
		// immediately without creating a pending record — avoids orphaned DB entries
		// and makes execOne complete fast, reducing the race against drainSynthetic.
		if ctx.Err() != nil {
			return g.block(ev.ToolName, systemBlockMessage("工作已取消，平台安全管控阻止执行"), "")
		}
		convID := intercept.ConvIDFromContext(ctx)
		if !g.interceptor.HandleAsk(ctx, convID, dec, ev.ToolName, ev.Input) {
			return g.block(ev.ToolName, systemBlockMessage("人工审批未通过（用户拒绝或审批超时）"), "")
		}
		return hook.Result{}
	}
	return hook.Result{}
}

// systemBlockMessage frames an intercept block as an ARTEX platform-governance
// decision so the agent does not mistake it for a target-side defense.
//
// The bare reasons ("禁止执行此工具" / "用户拒绝") read exactly like a WAF/403 on
// the target, so a pentest agent's instinct is to bypass them — rewrite the
// command, swap the payload, re-encode, retry. That is both futile (the platform
// blocks the class of action, not one string) and wrong (it's a policy decision,
// not an obstacle to defeat). This prefix states plainly that the block comes
// from the platform, is not the target's protection, and that the operation is
// forbidden — so the agent pivots to another approach instead of evading it.
// Audit/history rows keep the raw reason (see Interceptor.Log); only the
// model-facing tool_result carries this framing.
func systemBlockMessage(reason string) string {
	return "【ARTEX 平台管控·非目标防御】此调用被平台拦截。" +
		"原因：" + reason + "。此操作被禁止。"
}

var reBlocked = regexp.MustCompile(`(?i)\b(403|forbidden|waf|blocked|rate.?limit|429|captcha|denied)\b`)

// postToolUse is the Observer failure-attribution hook (G5): it classifies tool
// results into blocked / error / ok so the planner can change strategy instead
// of giving up at a WAF.
func (g *Guard) postToolUse(_ context.Context, ev hook.Event) hook.Result {
	if ev.ToolName != "Bash" {
		return hook.Result{}
	}
	class := "ok"
	switch {
	case reBlocked.Match(ev.Result):
		class = "blocked"
	case ev.IsError:
		class = "error"
	}
	g.mu.Lock()
	g.attrib[class]++
	g.mu.Unlock()
	return hook.Result{}
}

// Attributions returns failure-attribution counts (Observer / G5).
func (g *Guard) Attributions() map[string]int {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make(map[string]int, len(g.attrib))
	for k, v := range g.attrib {
		out[k] = v
	}
	return out
}

func (g *Guard) block(tool, reason, cmd string) hook.Result {
	g.record(tool, "block", reason, cmd)
	return hook.Result{Decision: "block", Message: reason}
}

func (g *Guard) record(tool, action, reason, cmd string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.audit = append(g.audit, AuditEntry{TS: time.Now().Unix(), Tool: tool, Action: action, Reason: reason, Command: cmd})
	if len(g.audit) > 2000 {
		g.audit = g.audit[len(g.audit)-2000:]
	}
}

// Audit returns a snapshot of recent gated calls (most recent last).
func (g *Guard) Audit() []AuditEntry {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]AuditEntry, len(g.audit))
	copy(out, g.audit)
	return out
}
