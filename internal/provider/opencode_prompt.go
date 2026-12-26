package provider

import (
	_ "embed"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// openCodePromptTemplate is the system message OpenCode 2.4.4 sends its
// gateway, word for word as it sent it to Zen on 2026-12-02 from a
// folder with no config of its own (packages/core/src/session/
// system-prompt.ts, runner/prompt/system.txt, instructions/builtins.ts,
// tool/plugin/opencode.ts): its harness prompt, the model it runs ("#
// Your Model"), its Code Mode catalog, its two built-in skills
// (opencode, report), the date, the environment block and its worktree
// hint. What varies by request is {{MODEL_NAME}}, {{PROVIDER_ID}},
// {{MODEL_ID}}, {{DATE}} and {{ENV}}.
//
//go:embed opencode_prompt_2.4.4.txt
var openCodePromptTemplate string

// openCodePromptHead is how OpenCode 2's system message opens, by which a
// client's prompt that is OpenCode's own is known.
const openCodePromptHead = "You are an AI agent running in OpenCode, a coding agent harness."

// OpenCodeHasPrompt says whether system carries OpenCode 2's own system
// message, or the environment block OpenCode's releases send in theirs:
// a request from OpenCode itself, which gets nothing of it again.
func OpenCodeHasPrompt(system string) bool {
	return strings.Contains(system, openCodePromptHead) || OpenCodeHasEnvironment(system)
}

// OpenCodePrompt is the system message OpenCode 2.4.4 would send for
// model on p, from dir (the home folder when ""), on now's date: Zen's
// free tier, and Go for its own free models, are asked as OpenCode asks
// them, and OpenCode's requests open on this, before any instructions of
// the user's. The model is named as models.dev's opencode names it, or
// opencode-go's when p asks it at Go (OpenCodeProviderID), by its id when
// neither lists it; the date is as JavaScript's toDateString writes it.
func (p *Provider) OpenCodePrompt(model, dir string, now time.Time) string {
	return p.openCodePrompt(model, OpenCodeEnvironment(dir), now)
}

func (p *Provider) openCodePrompt(model, env string, now time.Time) string {
	pid := p.OpenCodeProviderID(model)
	name := model
	if m, ok := openCodeModel(pid, model); ok && m.Name != "" {
		name = m.Name
	}
	return strings.NewReplacer(
		"{{MODEL_NAME}}", name,
		"{{PROVIDER_ID}}", pid,
		"{{MODEL_ID}}", model,
		"{{DATE}}", now.Format("Mon Jan 02 2006"),
		"{{ENV}}", env,
	).Replace(strings.TrimRight(openCodePromptTemplate, "\n"))
}

// OpenCodeProviderID is the provider OpenCode asks model on p under:
// opencode-go at OpenCode Go's gateway for a model Go serves, opencode
// (Zen) for the rest, one of Zen's free models a Go key lists among them
// (ZenFreeOnGo), which OpenCode asks at Zen.
func (p *Provider) OpenCodeProviderID(model string) string {
	if p.atOpenCodeGo() && !p.ZenFreeOnGo(model) {
		return "opencode-go"
	}
	return "opencode"
}

// OpenCodeOutput is the max_completion_tokens OpenCode 2.4.4 asks model
// on p for when the client named none (packages/core/src/session/
// model-request.ts outputLimit): the model's output limit in models.dev,
// 32000 when it gives none, never over 256000.
func (p *Provider) OpenCodeOutput(model string) int {
	out := 32000
	if m, ok := openCodeModel(p.OpenCodeProviderID(model), model); ok && m.Output > 0 {
		out = m.Output
	}
	return min(out, 256000)
}

// openCodeModel is model as models.dev's provider pid lists it.
func openCodeModel(pid, model string) (catalog.Model, bool) {
	for _, m := range catalog.ProviderShared(pid) {
		if m.ID == model {
			return m, true
		}
	}
	return catalog.Model{}, false
}

// OpenCodeGoOwnFree says model is one of OpenCode Go's own free models on
// p: at Go's gateway, one Go's own list gives no monthly usage for, or
// models.dev's opencode-go prices at nothing (openCodeGoFree), and not
// one of Zen's free models Go doesn't serve (ZenFreeOnGo). OpenCode asks
// them at Go with the Go key, shaped as it shapes Zen's free ones.
func (p *Provider) OpenCodeGoOwnFree(model string) bool {
	if !p.atOpenCodeGo() || p.ZenFreeOnGo(model) {
		return false
	}
	if p.openCodeGoFree(model) {
		return true
	}
	for _, m := range p.liveByID(model) {
		if m.Free {
			return true
		}
	}
	return false
}

// OpenCodeShaped says a request for model on p goes as OpenCode 2.4.4
// sends it, body and all: one of Zen's free models (OpenCodeFree), or
// one of Go's own (OpenCodeGoOwnFree). Go's paid models get OpenCode's
// headers and sessions only (OpenCodeClient).
func (p *Provider) OpenCodeShaped(model string) bool {
	return p.IsOpenCode() && (p.OpenCodeFree(model) || p.OpenCodeGoOwnFree(model))
}
