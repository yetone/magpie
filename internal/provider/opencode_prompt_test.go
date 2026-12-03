package provider

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// OpenCode 2.4.4 opens every request with its own system message (as it
// sent deepseek-v4.1-flash-free's to Zen on 2026-12-02): its harness
// prompt, the model by models.dev's name under the provider it asks it on,
// Code Mode, its skills, the date as toDateString writes it, the
// environment block and its worktree hint, in that order and joined as
// OpenCode joins them. CorrectRoad on X: Zen's free models told magpie's
// requests, which carried the environment block alone, from OpenCode's.
func TestOpenCodePromptAsOpenCode244(t *testing.T) {
	autolistHome(t)
	modelsDevZenFree(t)
	zen := Provider{Chat: "https://opencode.ai/zen/v1"}
	dir := t.TempDir()
	day := time.Date(2026, 12, 2, 9, 0, 0, 0, time.Local)
	got := zen.OpenCodePrompt("deepseek-v4.1-flash-free", dir, day)
	for i, want := range []string{
		"You are an AI agent running in OpenCode, a coding agent harness. Help the user accomplish their goals using the tools you have available.\n\n# Harness\n",
		"\n# Your Model\n- Name: DeepSeek V4.1 Flash Free\n- Provider ID: opencode\n- Model ID: deepseek-v4.1-flash-free\n# Code Mode\n",
		"\n<available_skills>\n  <skill>\n    <id>opencode</id>",
		"<id>report</id>",
		"</available_skills>\n\nToday's date: Wed Dec 02 2026\n\n" + OpenCodeEnvironment(dir) + "\nWhen you create a worktree outside the current working directory",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("part %d %q not in\n%s", i, want, got)
		}
	}
	if !strings.HasSuffix(got, "make the worktree the session's working directory.") || strings.Contains(got, "{{") ||
		strings.Count(got, "<skill>") != 2 || !OpenCodeHasPrompt(got) {
		t.Fatalf("prompt:\n%s", got)
	}
	// a model models.dev doesn't name goes by its id
	if got := zen.OpenCodePrompt("nobody-knows-free", dir, day); !strings.Contains(got, "- Name: nobody-knows-free\n") {
		t.Fatalf("an unknown model: %.2000s", got)
	}
	// on an OpenCode Go key, Zen's free model goes under opencode, Go's
	// own under opencode-go
	goKey := Provider{ID: "go", Preset: "opencode-go", Key: "sk-go", Chat: OpenCodeGoChat}
	if got := goKey.OpenCodePrompt("deepseek-v4.1-flash-free", dir, day); !strings.Contains(got, "- Provider ID: opencode\n") {
		t.Fatalf("Zen's free model on Go: %.2000s", got)
	}
	if got := goKey.OpenCodePrompt("beam-free", dir, day); !strings.Contains(got, "- Provider ID: opencode-go\n- Model ID: beam-free\n") {
		t.Fatalf("Go's own free model: %.2000s", got)
	}
	if OpenCodeHasPrompt("You are Claude Code.") {
		t.Fatal("Claude Code's prompt passes for OpenCode's")
	}
}

// OpenCode asks a model's output limit, 32000 when models.dev gives none,
// never over 256000 (model-request.ts outputLimit).
func TestOpenCodeOutputLimit(t *testing.T) {
	autolistHome(t)
	modelsDevZenFree(t)
	zen := Provider{Chat: "https://opencode.ai/zen/v1"}
	for model, want := range map[string]int{"deepseek-v4.1-flash-free": 32000, "hy4-flash-free": 65536, "nobody-knows-free": 32000} {
		if got := zen.OpenCodeOutput(model); got != want {
			t.Errorf("%s: %d, want %d", model, got, want)
		}
	}
}

// A child session goes under its own id, with its parent's beside it and
// as its affinity, as OpenCode sends a subagent's; a parent of the same
// conversation is no parent.
func TestOpenCodeClientChildSession(t *testing.T) {
	h := http.Header{"X-Parent-Session-Id": {"left-over"}}
	OpenCodeClient(h, "conversation-p", "", "")
	parent := h.Get("x-opencode-session-id")
	if h.Get("x-parent-session-id") != "" || h.Get("x-opencode-parent-session-id") != "" {
		t.Fatalf("a root session named a parent: %v", h)
	}
	c := http.Header{}
	OpenCodeClient(c, "conversation-p\x00agent\x00a", "conversation-p", "")
	id := c.Get("x-opencode-session-id")
	if id == parent || !openCodeRealSession(id) {
		t.Fatalf("child %q, parent %q", id, parent)
	}
	for _, k := range []string{"x-opencode-parent-session-id", "x-parent-session-id", "x-opencode-session", "x-session-affinity", "x-session-id"} {
		if c.Get(k) != parent {
			t.Errorf("%s %q, want the parent's %q", k, c.Get(k), parent)
		}
	}
	same := http.Header{}
	OpenCodeClient(same, "conversation-p", "conversation-p", "")
	if same.Get("x-opencode-session-id") != parent || same.Get("x-parent-session-id") != "" {
		t.Fatalf("its own parent: %v", same)
	}
}
