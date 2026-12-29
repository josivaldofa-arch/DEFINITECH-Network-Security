package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/internal/toolguard"
	"github.com/Autumn-27/artex/internal/sandbox"
	"github.com/Autumn-27/artex/internal/httpidentity"
	"github.com/Autumn-27/artex/internal/netguard"
	"github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
)
// 本文件实现自定义工具执行器(docs/自定义工具设计.md)。system=false 的 tools 行按
// kind 分派:command(渲染命令→复用 Bash 底层 run)、script(仅 Python;写临时文件、
// stdin=参数 JSON + env TOOL_*、用配置的解释器)、http(原生请求+可设代理)。这些工具
// 像流量/编排工具一样 seed 不需要(它们本就在 tools 表),经 hostTools 注入、按绑定过滤。

// ---------- 自定义工具 CRUD ----------

type customToolReq struct {
	Key         string          `json:"key"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
	Agents      []string        `json:"agents"`
	Enabled     bool            `json:"enabled"`
	Kind        string          `json:"kind"` // command | script | http
	Exec        json.RawMessage `json:"exec"`
	Deferred    bool            `json:"deferred"`
}

var reToolKey = reAgentKey // 同 agent key 规则:小写字母开头 + 小写字母/数字/下划线

func (s *Server) pgCreateCustomTool(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req customToolReq
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	req.Key = strings.TrimSpace(req.Key)
	if !reToolKey.MatchString(req.Key) {
		writeErr(w, 400, "key 需小写字母开头，仅含小写字母/数字/下划线")
		return
	}
	if req.Kind != "command" && req.Kind != "script" && req.Kind != "http" && req.Kind != "shell" {
		writeErr(w, 400, "kind 需为 command / script / http / shell")
		return
	}
	if req.Kind == "http" && !hasSchemaProps(req.Schema) {
		writeErr(w, 400, "http 工具必须提供参数 JSON Schema(不能留空)")
		return
	}
	if exist, _ := pg.GetTool(req.Key); exist != nil {
		writeErr(w, 409, "该 key 已存在(内置或自定义工具)")
		return
	}
	if err := pg.CreateCustomTool(&db.Tool{
		Key: req.Key, Description: req.Description, Schema: req.Schema, Agents: req.Agents,
		Enabled: req.Enabled, Kind: req.Kind, Exec: req.Exec, Deferred: req.Deferred,
	}); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"key": req.Key})
}

func (s *Server) pgUpdateCustomTool(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	key := r.PathValue("key")
	existing, err := pg.GetTool(key)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if existing == nil || existing.System {
		writeErr(w, 400, "只能编辑自定义工具")
		return
	}
	var req customToolReq
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.Kind != "command" && req.Kind != "script" && req.Kind != "http" && req.Kind != "shell" {
		writeErr(w, 400, "kind 需为 command / script / http / shell")
		return
	}
	if req.Kind == "http" && !hasSchemaProps(req.Schema) {
		writeErr(w, 400, "http 工具必须提供参数 JSON Schema(不能留空)")
		return
	}
	if err := pg.UpdateCustomTool(&db.Tool{
		Key: key, Description: req.Description, Schema: req.Schema, Agents: req.Agents,
		Enabled: req.Enabled, Kind: req.Kind, Exec: req.Exec, Deferred: req.Deferred,
	}); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) pgDeleteCustomTool(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	key := r.PathValue("key")
	if err := pg.DeleteCustomTool(key); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": key})
}

// testToolReq is a dry-run request from the editor: run the given (possibly unsaved)
// exec spec with sample params, without persisting the tool. Same executor path as a
// real tool call — it runs arbitrary command/script/http on the server, which the
// custom-tool feature already allows, so no new capability is granted.
type testToolReq struct {
	Kind   string          `json:"kind"` // command | script | http
	Exec   json.RawMessage `json:"exec"`
	Params map[string]any  `json:"params"`
}

// pgTestCustomTool executes an exec spec once and returns its raw output + error
// flag, so the editor can debug a tool before saving it. Per-kind timeouts still
// apply from the exec spec (with defaults); the outer ceiling is a hard backstop.
func (s *Server) pgTestCustomTool(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req testToolReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "无效的请求体")
		return
	}
	params := req.Params
	if params == nil {
		params = map[string]any{}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	tc := &actool.ToolContext{WorkingDir: s.m.dir} // run in the project dir, like a real call
	if mgr := sandbox.Default(); mgr != nil && mgr.Enabled() && (req.Kind == "command" || req.Kind == "script") {
		ephemeralTarget := sandbox.Target{Scope: sandbox.ScopeEphemeral, OwnerID: fmt.Sprintf("dryrun-%d", time.Now().UnixNano())}
		ctx = sandbox.WithTarget(ctx, ephemeralTarget)
		tc.WorkingDir = mgr.Config().LocalRootFor(ephemeralTarget)
		tc.Env = mgr.ProxyEnv(s.m.traffic != nil)
		defer func() {
			rctx, rcancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer rcancel()
			_ = mgr.Remove(rctx, ephemeralTarget)
			_ = os.RemoveAll(mgr.Config().LocalRootFor(ephemeralTarget))
		}()
	}
	var res actool.Result
	switch req.Kind {
	case "command":
		res, _ = s.runCommandTool(ctx, req.Exec, params, tc)
	case "script":
		res, _ = s.runScriptTool(ctx, "test", req.Exec, params, tc)
	case "http":
		res, _ = s.runHTTPTool(ctx, req.Exec, params, tc)
	case "shell":
		writeErr(w, 400, "shell 类型工具是 bash 环境声明，无可执行内容")
		return
	default:
		writeErr(w, 400, "未知工具类型: "+req.Kind)
		return
	}
	writeJSON(w, 200, map[string]any{"output": res.Flatten(), "is_error": res.IsError})
}

// ---------- Python 解释器(检测 + 入库 + 覆盖) ----------

const settingPythonInterp = "python_interpreter"

// detectPython finds a python interpreter absolute path (python3 preferred).
func detectPython() string {
	for _, c := range []string{"python3", "python"} {
		if p, err := exec.LookPath(c); err == nil {
			return p
		}
	}
	return ""
}

// pythonInterpreter resolves the interpreter: user-set > stored auto-detect > live
// detect. "" only when truly none found.
func (s *Server) pythonInterpreter() string {
	if v, ok, _ := s.m.pg.GetSetting(settingPythonInterp); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return detectPython()
}

// seedPythonInterpreter stores the auto-detected interpreter on startup if unset
// (never clobbers a user-set value).
func (s *Server) seedPythonInterpreter() {
	if v, ok, _ := s.m.pg.GetSetting(settingPythonInterp); ok && strings.TrimSpace(v) != "" {
		return
	}
	if p := detectPython(); p != "" {
		_ = s.m.pg.SetSetting(settingPythonInterp, p)
		log.Printf("[custom-tool] 自动检测到 python 解释器: %s", p)
	}
}

// ---------- exec 规格 ----------

type commandExec struct {
	Command   string `json:"command"`
	TimeoutMs int    `json:"timeout_ms"`
}
type scriptExec struct {
	Code      string `json:"code"`
	TimeoutMs int    `json:"timeout_ms"`
}
type httpExec struct {
	Method            string            `json:"method"`
	URL               string            `json:"url"`
	Headers           map[string]string `json:"headers"`
	Body              string            `json:"body"`
	TimeoutMs         int               `json:"timeout_ms"`
	Proxy             string            `json:"proxy"`
	UseRecordingProxy bool              `json:"use_recording_proxy"`
}

func timeoutOr(ms, def int) time.Duration {
	if ms <= 0 {
		return time.Duration(def) * time.Millisecond
	}
	return time.Duration(ms) * time.Millisecond
}


var (
	reservedCustomToolNamesOnce sync.Once
	reservedCustomToolNames     map[string]struct{}
)

func isReservedCustomToolKey(key string) bool {
	key = strings.ToLower(strings.TrimSpace(key))
	if strings.HasPrefix(key, "mcp__") || strings.HasPrefix(key, "shell_") {
		return true
	}
	reservedCustomToolNamesOnce.Do(func() {
		reservedCustomToolNames = map[string]struct{}{
			"webfetch": {}, "web_search": {}, "websearch": {}, "skill": {},
			"askuserquestion": {}, "taskoutput": {}, "taskstop": {}, "tasklist": {},
			"monitor": {}, "searchextratools": {}, "executeextratool": {},
			"todowrite": {}, "todoread": {}, "enterplanmode": {}, "exitplanmode": {},
			"plan": {}, "shell_open": {}, "shell_send": {}, "shell_close": {},
		}
		for _, tool := range actool.DefaultTools() {
			reservedCustomToolNames[strings.ToLower(strings.TrimSpace(tool.Name()))] = struct{}{}
		}
		for _, seed := range agent.BuiltinToolSeeds() {
			reservedCustomToolNames[strings.ToLower(strings.TrimSpace(seed.Key))] = struct{}{}
		}
	})
	_, reserved := reservedCustomToolNames[key]
	return reserved
}

// ---------- 通用工具构造 ----------

// customTools builds CoreTools for every user-defined (system=false) tool row.
// shell-kind tools are environment hints only — they surface in the Bash tool
// description via ToolResolve and do NOT create callable tool entries here.
func (s *Server) customTools() ([]actool.CoreTool, error) {
	rows, err := s.m.pg.ListCustomTools()
	if err != nil {
		return nil, err
	}
	out := make([]actool.CoreTool, 0, len(rows))
	for _, t := range rows {
		if isReservedCustomToolKey(t.Key) {
			log.Printf("[custom-tools] reserved tool key %q ignored to prevent system tool shadowing", t.Key)
			continue
		}
		if t.Kind == "shell" {
			continue // shell hints are handled by ToolResolve → Bash description
		}
		out = append(out, s.buildCustomTool(t))
	}
	return out, nil
}

// buildCustomTool turns one custom-tool row into a CoreTool. Empty schema → a thin
// {args:string} (薄壳工具), so command/http templates can use {args}.
func (s *Server) buildCustomTool(t *db.Tool) actool.CoreTool {
	schema := ensureSchema(t.Schema)
	key, kind, execRaw := t.Key, t.Kind, t.Exec
	run := func(ctx context.Context, in json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
		var params map[string]any
		if len(in) > 0 {
			_ = json.Unmarshal(in, &params)
		}
		if params == nil {
			params = map[string]any{}
		}
		switch kind {
		case "command":
			return s.runCommandTool(ctx, execRaw, params, tc)
		case "script":
			return s.runScriptTool(ctx, key, execRaw, params, tc)
		case "http":
			return s.runHTTPTool(ctx, execRaw, params, tc)
		default:
			return actool.Errorf("未知自定义工具类型: " + kind), nil
		}
	}
	built := actool.Build(actool.Spec{
		Name: key, Description: t.Description, Schema: schema,
		Permissions: func(context.Context, json.RawMessage, permission.Context) permission.Decision {
			return permission.Allowed()
		},
		Run: run,
	})
	digest, summary, complete := customToolSecuritySnapshot(kind, execRaw)
	return &customToolMetadata{CoreTool: built, digest: digest, summary: summary, complete: complete}
}


type customToolMetadata struct {
	actool.CoreTool
	digest   string
	summary  string
	complete bool
}

func (t *customToolMetadata) ToolSecurityMetadata() (string, string, bool, bool) {
	return t.digest, t.summary, t.complete, true
}

const customToolApprovalSummaryLimit = 24 * 1024

var customSecretAssignment = regexp.MustCompile(`(?i)((?:--)?\b(?:api[_-]?(?:key|token)|access[_-]?(?:key|token)|private[_-]?key|client[_-]?secret|refresh[_-]?token|session[_-]?token|key|token|secret|password|passphrase|authorization|cookie|credential)\b\s*(?:[:=]|\s)\s*(?:(?:bearer|basic)\s+)?)(?:"[^"]*"|'[^']*'|[^\s,}]+)`)

func sensitiveCustomField(name string) bool {
	name = strings.ToLower(name)
	return strings.Contains(name, "authorization") ||
		strings.Contains(name, "cookie") ||
		strings.Contains(name, "token") ||
		strings.Contains(name, "secret") ||
		strings.Contains(name, "password") ||
		strings.Contains(name, "api_key") ||
		strings.Contains(name, "api-key") ||
		strings.Contains(name, "apikey") ||
		strings.Contains(name, "credential") ||
		strings.Contains(name, "private_key") ||
		strings.Contains(name, "private-key") ||
		strings.Contains(name, "access_key") ||
		strings.Contains(name, "access-key") ||
		strings.Contains(name, "client_secret") ||
		strings.Contains(name, "client-secret") ||
		name == "key" ||
		strings.HasSuffix(name, "_key") ||
		strings.HasSuffix(name, "-key")
}

func redactCustomSecrets(value string) string {
	return customSecretAssignment.ReplaceAllString(value, `${1}"[REDACTED]"`)
}

func redactedBodySummary(body string) string {
	sum := sha256.Sum256([]byte(body))
	return fmt.Sprintf("[REDACTED; SHA-256 %s; %d bytes]", hex.EncodeToString(sum[:]), len(body))
}

func redactCustomURL(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return redactCustomSecrets(raw)
	}
	if u.User != nil {
		u.User = url.User("[REDACTED]")
	}
	query := u.Query()
	for key := range query {
		query.Set(key, "[REDACTED]")
	}
	u.RawQuery = query.Encode()
	return redactCustomSecrets(u.String())
}

// customToolSecuritySnapshot hashes the complete canonical execution definition
// while exposing a redacted, bounded summary to the human approval screen.
func customToolSecuritySnapshot(kind string, execRaw json.RawMessage) (string, string, bool) {
	if len(execRaw) == 0 {
		return "", "Definição de execução vazia", false
	}
	var value any
	if err := json.Unmarshal(execRaw, &value); err != nil {
		return "", "Definição de execução JSON inválida", false
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return "", "Não foi possível canonicalizar a definição de execução", false
	}
	sum := sha256.Sum256(canonical)
	digest := hex.EncodeToString(sum[:])

	var summary string
	switch kind {
	case "command":
		var spec commandExec
		if err := json.Unmarshal(execRaw, &spec); err != nil || strings.TrimSpace(spec.Command) == "" {
			return digest, "Definição command incompleta", false
		}
		summary = fmt.Sprintf("Tipo: command\nComando: %s\nTimeout: %d ms", redactCustomSecrets(spec.Command), spec.TimeoutMs)
	case "script":
		var spec scriptExec
		if err := json.Unmarshal(execRaw, &spec); err != nil || strings.TrimSpace(spec.Code) == "" {
			return digest, "Definição script incompleta", false
		}
		summary = fmt.Sprintf("Tipo: script\nTimeout: %d ms\nCódigo:\n%s", spec.TimeoutMs, redactCustomSecrets(spec.Code))
	case "http":
		var spec httpExec
		if err := json.Unmarshal(execRaw, &spec); err != nil || strings.TrimSpace(spec.URL) == "" {
			return digest, "Definição HTTP incompleta", false
		}
		method := strings.ToUpper(strings.TrimSpace(spec.Method))
		if method == "" {
			method = "GET"
		}
		keys := make([]string, 0, len(spec.Headers))
		for key := range spec.Headers {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		headers := make([]string, 0, len(keys))
		for _, key := range keys {
			headers = append(headers, key+": [REDACTED]")
		}
		summary = fmt.Sprintf("Tipo: HTTP\nMétodo: %s\nURL: %s\nHeaders:\n%s\nBody:\n%s\nTimeout: %d ms\nProxy: %s\nUsar proxy de gravação: %t",
			method, redactCustomURL(spec.URL), strings.Join(headers, "\n"), redactedBodySummary(spec.Body),
			spec.TimeoutMs, redactCustomURL(spec.Proxy), spec.UseRecordingProxy)
	default:
		return digest, fmt.Sprintf("Tipo de ferramenta não suportado para aprovação: %s", kind), false
	}
	var fullConfig any
	if err := json.Unmarshal(execRaw, &fullConfig); err != nil {
		return digest, "Definição de execução JSON inválida", false
	}
	fullSummary, err := json.MarshalIndent(redactMCPConfigValue(fullConfig, ""), "", "  ")
	if err != nil {
		return digest, "Não foi possível apresentar a definição completa", false
	}
	summary += "\n\nDefinição completa (valores sensíveis redigidos):\n" + string(fullSummary)
	if len(summary) > customToolApprovalSummaryLimit {
		summary = summary[:customToolApprovalSummaryLimit]
		for !utf8.ValidString(summary) {
			summary = summary[:len(summary)-1]
		}
		summary += "\n...[resumo truncado; execução bloqueada]"
		return digest, summary, false
	}
	return digest, summary, true
}

// hasSchemaProps reports whether raw is a JSON-Schema object with ≥1 property.
// http tools require an explicit schema (the auto {args} shell can't name the
// {param} placeholders in URL/headers/body), so an empty schema is rejected.
func hasSchemaProps(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	props, _ := m["properties"].(map[string]any)
	return len(props) > 0
}

// ensureSchema returns the tool's schema, or a thin {args:string} when none given.
func ensureSchema(raw json.RawMessage) map[string]any {
	var m map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &m)
	}
	props, _ := m["properties"].(map[string]any)
	if len(props) > 0 {
		return m
	}
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"args": map[string]any{"type": "string", "description": "命令/参数(自由文本)"},
		},
	}
}

// ---------- command:渲染命令 → 复用 Bash 底层 run ----------

func (s *Server) runCommandTool(ctx context.Context, execRaw json.RawMessage, params map[string]any, tc *actool.ToolContext) (actool.Result, error) {
	var spec commandExec
	_ = json.Unmarshal(execRaw, &spec)
	if strings.TrimSpace(spec.Command) == "" {
		return actool.Errorf("command 为空"), nil
	}
	cmd := renderTemplate(spec.Command, params, shellQuote)
	// 复用受资源上限保护的 Bash 底层 run：自动继承安全 floor / 内存与超时限制 /
	// 代理 env / 输出溢出。工具与 Bash 平级、共用底层，不经过 Bash 这个工具让模型调。
	payload := map[string]any{"command": cmd}
	if spec.TimeoutMs > 0 {
		payload["timeout_ms"] = spec.TimeoutMs
	}
	bashIn, _ := json.Marshal(payload)
	return toolguard.NewBash().Call(ctx, bashIn, tc)
}

// ---------- script(仅 Python):临时文件 + stdin JSON + env ----------

func (s *Server) runScriptTool(ctx context.Context, key string, execRaw json.RawMessage, params map[string]any, tc *actool.ToolContext) (actool.Result, error) {
	var spec scriptExec
	_ = json.Unmarshal(execRaw, &spec)
	if strings.TrimSpace(spec.Code) == "" {
		return actool.Errorf("script code 为空"), nil
	}
	workDir := s.m.dir
	var sessionEnv []string
	if tc != nil {
		if tc.WorkingDir != "" {
			workDir = tc.WorkingDir
		}
		sessionEnv = tc.Env
	}
	timeout := toolguard.FromEnv().ResolveTimeout(spec.TimeoutMs)
	var (
		body string
		err  error
	)
	if mgr := sandbox.Default(); mgr != nil && mgr.Enabled() {
		body, err = execPythonSandbox(ctx, mgr, key, spec.Code, params, workDir, sessionEnv, timeout)
	} else {
		interp := s.pythonInterpreter()
		if interp == "" {
			return actool.Errorf("未配置且未检测到 python 解释器(在系统配置里设置)"), nil
		}
		body, err = execPython(ctx, interp, key, spec.Code, params, workDir, sessionEnv, timeout)
	}
	if err != nil {
		out := actool.Capture(tc, body)
		if out != "" {
			out += "\n\n"
		}
		return actool.Errorf(out + maskSecrets(err.Error())), nil
	}
	return actool.Text(actool.Capture(tc, body)), nil
}

// execPython writes the code to a temp .py under workDir/.tools, runs it via interp
// with the params JSON on stdin + scalar params mirrored to TOOL_<NAME> env, and
// returns combined stdout+stderr and any termination error.
func execPython(ctx context.Context, interp, key, code string, params map[string]any, workDir string, sessionEnv []string, timeout time.Duration) (string, error) {
	toolsDir := filepath.Join(workDir, ".tools")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(toolsDir, key+"-*.py")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.WriteString(code); err != nil {
		f.Close()
		return "", err
	}
	f.Close()

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c := exec.Command(interp, tmp)
	c.Dir = workDir
	extraEnv := toolguard.EnsureTempEnv(workDir, sessionEnv)
	for k, v := range params { // 标量参数镜像成 TOOL_<NAME>
		if sv, ok := scalarStr(v); ok {
			extraEnv = append(extraEnv, "TOOL_"+strings.ToUpper(k)+"="+sv)
		}
	}
	c.Env = toolguard.MergeEnv(toolguard.ScrubSecrets(os.Environ()), extraEnv) // 会话代理 + 任务临时目录 + 参数 env
	pj, _ := json.Marshal(params)
	c.Stdin = bytes.NewReader(pj) // 参数 JSON 走 stdin
	res := toolguard.Run(runCtx, toolguard.FromEnv(), c)
	body := res.Output
	if res.OutputTruncated {
		body += "\n\n[output truncated at capture limit]"
	}
	if res.MemoryKilled {
		return body, errors.New(toolguard.FormatMemoryKilled(res.PeakMemoryBytes, res.MemoryLimitBytes, res.KilledByCgroup))
	}
	if res.TimedOut {
		return body, fmt.Errorf("[command timed out (configured limit %s)]", timeout)
	}
	if res.Err != nil {
		return body, fmt.Errorf("[exit: %w]", res.Err)
	}
	return body, nil
}

func execPythonSandbox(ctx context.Context, mgr *sandbox.Manager, key, code string, params map[string]any, workDir string, sessionEnv []string, timeout time.Duration) (string, error) {
	target, ok := sandbox.TargetFrom(ctx)
	if !ok {
		target = sandbox.Target{Scope: sandbox.ScopeEphemeral, OwnerID: fmt.Sprintf("script-%d", time.Now().UnixNano())}
		defer func() {
			rctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = mgr.Remove(rctx, target)
			_ = os.RemoveAll(mgr.Config().LocalRootFor(target))
		}()
	}
	hostRoot := mgr.Config().LocalRootFor(target)
	if _, within := sandbox.CheckPathWithinRoot(hostRoot, workDir); !within {
		workDir = hostRoot
	}
	toolsDir := filepath.Join(workDir, ".tools")
	if err := os.MkdirAll(toolsDir, 0o777); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(toolsDir, key+"-*.py")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.WriteString(code); err != nil {
		f.Close()
		return "", err
	}
	f.Close()
	_ = os.Chmod(tmp, 0o644)

	env := append([]string{}, sessionEnv...)
	for k, v := range params {
		if sv, ok := scalarStr(v); ok {
			env = append(env, "TOOL_"+strings.ToUpper(k)+"="+sv)
		}
	}
	pj, _ := json.Marshal(params)
	containerWorkDir := sandbox.HostToContainerPath(hostRoot, workDir)
	containerScript := sandbox.HostToContainerPath(hostRoot, tmp)

	res := mgr.Exec(ctx, target, sandbox.ExecSpec{
		Cmd:         []string{"python3", containerScript},
		WorkDir:     containerWorkDir,
		Env:         env,
		Stdin:       pj,
		Timeout:     timeout,
		MaxOutput:   toolguard.FromEnv().MaxOutputBytes,
		KillOnAbort: true,
	})
	body := res.Output
	if res.OutputTruncated {
		body += "\n\n[output truncated at capture limit]"
	}
	if res.TimedOut {
		return body, fmt.Errorf("[command timed out (configured limit %s)]", timeout)
	}
	if res.Err != nil {
		return body, fmt.Errorf("[exit: %w]", res.Err)
	}
	return body, nil
}

// ---------- http:原生请求 + 代理 ----------

func (s *Server) runHTTPTool(ctx context.Context, execRaw json.RawMessage, params map[string]any, tc *actool.ToolContext) (actool.Result, error) {
	var spec httpExec
	_ = json.Unmarshal(execRaw, &spec)
	method := strings.ToUpper(strings.TrimSpace(spec.Method))
	if method == "" {
		method = "GET"
	}
	rawURL := renderTemplate(spec.URL, params, identity)
	if strings.TrimSpace(rawURL) == "" {
		return actool.Errorf("http url 为空"), nil
	}
	var bodyReader io.Reader
	if spec.Body != "" {
		bodyReader = strings.NewReader(renderTemplate(spec.Body, params, identity))
	}
	runCtx, cancel := context.WithTimeout(ctx, timeoutOr(spec.TimeoutMs, 30000))
	defer cancel()
	req, err := http.NewRequestWithContext(runCtx, method, rawURL, bodyReader)
	if err != nil {
		return actool.Errorf(maskSecrets(err.Error())), nil
	}
	httpidentity.Apply(req)
	for k, v := range spec.Headers {
		req.Header.Set(k, renderTemplate(v, params, identity))
	}
	client := &http.Client{Timeout: timeoutOr(spec.TimeoutMs, 30000)}
	if tr := s.httpProxyTransport(spec); tr != nil {
		client.Transport = tr
	} else {
		client.Transport = netguard.Transport()
	}
	resp, err := client.Do(req)
	if err != nil {
		if spec.UseRecordingProxy || strings.TrimSpace(spec.Proxy) == strings.TrimSpace(s.m.GlobalProxy()) {
			s.handleProxyToolFailure(runCtx, err)
		}
		return actool.Errorf("请求失败: " + maskSecrets(err.Error())), nil
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	out := map[string]any{"status": resp.StatusCode, "body": string(respBody)}
	b, _ := json.Marshal(out)
	return actool.Text(actool.Capture(tc, string(b))), nil
}

// httpProxyTransport builds a Transport for the http tool's proxy config, or nil
// (direct). use_recording_proxy routes through the recording proxy + trusts its CA.
func (s *Server) httpProxyTransport(spec httpExec) *http.Transport {
	proxyStr := strings.TrimSpace(spec.Proxy)
	var caFile string
	if spec.UseRecordingProxy {
		// ProxyAddr is already a complete URL while capture is enabled, and
		// returns the configured global proxy URL when capture is off. Keep both
		// forms intact (including socks5:// and credentials).
		if s.m.TrafficEnabled() {
			if addr := s.m.ProxyAddr(); addr != "" {
				proxyStr = addr
				caFile = s.m.ProxyCACert()
			}
		} else if global := strings.TrimSpace(s.m.GlobalProxy()); global != "" {
			proxyStr = global
		}
	}
	if proxyStr == "" {
		return nil
	}
	pu, err := url.Parse(proxyStr)
	if err != nil {
		return nil
	}
	// Go 1.26+ supports http/https/socks5/socks5h in ProxyURL directly,
	// including proxy userinfo. Keep one code path so existing HTTP tool
	// behavior and proxy authentication remain unchanged.
	tr := &http.Transport{Proxy: http.ProxyURL(pu)}
	if caFile != "" {
		if pem, err := os.ReadFile(caFile); err == nil {
			pool := x509.NewCertPool()
			if pool.AppendCertsFromPEM(pem) {
				tr.TLSClientConfig = &tls.Config{RootCAs: pool}
			}
		}
	}
	return tr
}

// ---------- helpers ----------

func identity(s string) string { return s }

// shellQuote single-quotes a value for safe shell interpolation.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// renderTemplate replaces {name} placeholders with each param's rendered value.
func renderTemplate(tmpl string, params map[string]any, quote func(string) string) string {
	out := tmpl
	for k, v := range params {
		out = strings.ReplaceAll(out, "{"+k+"}", quote(valToStr(v)))
	}
	return out
}

// valToStr renders a param value: scalars as-is, arrays/objects as compact JSON.
func valToStr(v any) string {
	if sv, ok := scalarStr(v); ok {
		return sv
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// scalarStr returns (string, true) for scalar values, ("", false) for arrays/objects.
func scalarStr(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		return fmt.Sprintf("%t", x), true
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprintf("%d", int64(x)), true
		}
		return fmt.Sprintf("%g", x), true
	case nil:
		return "", true
	default:
		return "", false
	}
}
