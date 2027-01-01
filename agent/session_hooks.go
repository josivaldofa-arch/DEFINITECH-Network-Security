package agent

import (
	"context"
	"encoding/json"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/Autumn-27/norma/harness"
	"github.com/Autumn-27/norma/llm"

	"github.com/Autumn-27/artex/intercept"
)

// ToolSecurityMetadataProvider exposes the immutable execution definition of a
// host-managed tool so the broker can show and hash it before human approval.
type ToolSecurityMetadataProvider interface {
	ToolSecurityMetadata() (digest, summary string, complete, applies bool)
}

type sessionToolSecurityMetadata struct {
	digest   string
	summary  string
	complete bool
}

type sessionHooksContextKey struct{}

// WithSessionHooks attaches the task or conversation's mandatory security hooks
// to a context used to create an agent session.
func WithSessionHooks(ctx context.Context, hooks harness.HookRunner) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, sessionHooksContextKey{}, hooks)
}

func sessionHooksFromContext(ctx context.Context) harness.HookRunner {
	if ctx == nil {
		return nil
	}
	hooks, _ := ctx.Value(sessionHooksContextKey{}).(harness.HookRunner)
	return hooks
}

// unconfiguredSessionHooks is deliberately fail-closed. A session created
// outside the server's guarded entry points may still answer with text, but it
// cannot invoke any tool until its host supplies a security hook.
type unconfiguredSessionHooks struct{}

func (unconfiguredSessionHooks) PreToolUse(context.Context, string, []byte) (bool, string, []byte) {
	return true, "Execução bloqueada: o broker de segurança não foi configurado para esta sessão.", nil
}

func (unconfiguredSessionHooks) PostToolUse(context.Context, string, []byte, []byte, bool) {}

func (unconfiguredSessionHooks) Stop(context.Context, []llm.Message) (bool, []string, string) {
	return false, nil, ""
}

type chainedSessionHooks struct {
	mandatory harness.HookRunner
	extra     harness.HookRunner
	schemas   map[string]map[string]any
	security  map[string]sessionToolSecurityMetadata
}

func chainSessionHooks(mandatory, extra harness.HookRunner) harness.HookRunner {
	return chainSessionHooksWithTools(mandatory, extra, nil)
}

func chainSessionHooksWithTools(mandatory, extra harness.HookRunner, tools []actool.CoreTool) harness.HookRunner {
	if mandatory == nil {
		mandatory = unconfiguredSessionHooks{}
	}
	h := chainedSessionHooks{mandatory: mandatory, extra: extra}
	for _, tool := range tools {
		if tool == nil {
			continue
		}
		if provider, ok := tool.(ToolSecurityMetadataProvider); ok {
			digest, summary, complete, applies := provider.ToolSecurityMetadata()
			if applies {
				if h.security == nil {
					h.security = make(map[string]sessionToolSecurityMetadata)
				}
				h.security[tool.Name()] = sessionToolSecurityMetadata{digest: digest, summary: summary, complete: complete}
			}
		}
		schema := tool.InputSchema()
		if len(scalarDefaults(schema)) > 0 {
			if h.schemas == nil {
				h.schemas = make(map[string]map[string]any)
			}
			h.schemas[tool.Name()] = schema
		}
	}
	return h
}

func (h chainedSessionHooks) PreToolUse(ctx context.Context, name string, input []byte) (block bool, message string, updated []byte) {
	defer func() {
		if recover() != nil {
			block = true
			message = "Execução bloqueada: falha interna em um hook de segurança."
			updated = nil
		}
	}()
	ctx = intercept.WithOriginalToolInput(ctx, input)
	nextInput := input
	if h.extra != nil {
		block, message, updated = h.extra.PreToolUse(ctx, name, input)
		if block {
			return block, message, updated
		}
		if updated != nil {
			nextInput = updated
		}
	}
	// ToolResolve/DecorateTool injects schema defaults inside CoreTool.Call.
	// Apply the same defaults here, before approval, so the broker hashes and
	// approves the exact arguments that the decorated handler will receive.
	nextInput = normalizeSessionToolInput(name, nextInput, h.schemas)
	securityName := name
	if name == "ExecuteExtraTool" {
		var deferred struct {
			ToolName string `json:"tool_name"`
		}
		if json.Unmarshal(nextInput, &deferred) == nil && deferred.ToolName != "" {
			securityName = deferred.ToolName
		}
	}
	if metadata, ok := h.security[securityName]; ok {
		ctx = intercept.WithToolSecurityMetadata(ctx, intercept.ToolSecurityMetadata{
			Digest: metadata.digest, Summary: metadata.summary, Complete: metadata.complete,
		})
	}
	block, message, mandatoryUpdated := h.mandatory.PreToolUse(ctx, name, nextInput)
	if mandatoryUpdated != nil {
		return block, message, mandatoryUpdated
	}
	return block, message, nextInput
}

func normalizeSessionToolInput(name string, input []byte, schemas map[string]map[string]any) []byte {
	if schema, ok := schemas[name]; ok {
		return injectDefaults(input, schema)
	}
	// The SDK's ExecuteExtraTool calls a deferred CoreTool internally, without
	// invoking the harness hook a second time. Normalize its nested params here
	// so the approval covers the deferred tool's effective arguments as well.
	if name != "ExecuteExtraTool" {
		return input
	}
	var args struct {
		ToolName string          `json:"tool_name"`
		Params   json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(input, &args); err != nil {
		return input
	}
	if len(args.Params) == 0 {
		args.Params = json.RawMessage("{}")
	}
	if schema, ok := schemas[args.ToolName]; ok {
		args.Params = injectDefaults(args.Params, schema)
	}
	out, err := json.Marshal(args)
	if err != nil {
		return input
	}
	return out
}

func (h chainedSessionHooks) PostToolUse(ctx context.Context, name string, input, result []byte, isErr bool) {
	h.mandatory.PostToolUse(ctx, name, input, result, isErr)
	if h.extra != nil {
		h.extra.PostToolUse(ctx, name, input, result, isErr)
	}
}

func (h chainedSessionHooks) Stop(ctx context.Context, messages []llm.Message) (bool, []string, string) {
	prevent, blocking, message := h.mandatory.Stop(ctx, messages)
	if h.extra == nil {
		return prevent, blocking, message
	}
	extraPrevent, extraBlocking, extraMessage := h.extra.Stop(ctx, messages)
	blocking = append(blocking, extraBlocking...)
	if message == "" {
		message = extraMessage
	}
	return prevent || extraPrevent, blocking, message
}
