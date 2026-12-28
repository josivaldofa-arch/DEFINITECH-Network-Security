package agent

import (
	"context"

	"github.com/Autumn-27/norma/harness"
	"github.com/Autumn-27/norma/llm"
)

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
}

func chainSessionHooks(mandatory, extra harness.HookRunner) harness.HookRunner {
	if mandatory == nil {
		mandatory = unconfiguredSessionHooks{}
	}
	if extra == nil {
		return mandatory
	}
	return chainedSessionHooks{mandatory: mandatory, extra: extra}
}

func (h chainedSessionHooks) PreToolUse(ctx context.Context, name string, input []byte) (block bool, message string, updated []byte) {
	defer func() {
		if recover() != nil {
			block = true
			message = "Execução bloqueada: falha interna em um hook de segurança."
			updated = nil
		}
	}()
	// Auxiliary hooks run first because they may rewrite arguments. The mandatory
	// broker runs last, so it approves the exact bytes that CoreTool.Call receives.
	block, message, updated := h.extra.PreToolUse(ctx, name, input)
	if block {
		return true, message, updated
	}
	nextInput := input
	if updated != nil {
		nextInput = updated
	}
	block, message, mandatoryUpdated := h.mandatory.PreToolUse(ctx, name, nextInput)
	if mandatoryUpdated == nil {
		mandatoryUpdated = updated
	}
	return block, message, mandatoryUpdated
}

func (h chainedSessionHooks) PostToolUse(ctx context.Context, name string, input, result []byte, isErr bool) {
	h.mandatory.PostToolUse(ctx, name, input, result, isErr)
	h.extra.PostToolUse(ctx, name, input, result, isErr)
}

func (h chainedSessionHooks) Stop(ctx context.Context, messages []llm.Message) (bool, []string, string) {
	prevent, blocking, message := h.mandatory.Stop(ctx, messages)
	extraPrevent, extraBlocking, extraMessage := h.extra.Stop(ctx, messages)
	blocking = append(blocking, extraBlocking...)
	if message == "" {
		message = extraMessage
	}
	return prevent || extraPrevent, blocking, message
}
