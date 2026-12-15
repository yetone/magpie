package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// magpie claude-desktop display_name says it takes effect when Desktop
// next starts, as the Agents page does, and never Desktop's connect
// advice: set before a connect, that told the user to sign in with
// Anthropic again; set after, to import their chats.
func TestDesktopDisplayNameNotice(t *testing.T) {
	cliHome(t)
	a, err := agent.Find("claude-desktop")
	if err != nil {
		t.Fatal(err)
	}
	call := func(field, value, want string) string {
		t.Helper()
		out, err := stdoutOf(t, func() error { return set(a, field, value) })
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, want) {
			t.Fatalf("%s %q printed %q, want %q", field, value, out, want)
		}
		return out
	}
	const next = "takes effect when Claude Desktop next starts"
	if out := call("display_name", "Studio", next); strings.Contains(out, a.Notice()) {
		t.Fatalf("unwired: the connect notice: %q", out)
	}
	if a.Wired() {
		t.Fatal("a display name connected Desktop")
	}
	// the pick that connects it says so, as before
	call("subagent_model", "a/m", "quit and reopen it to run on magpie")
	if !a.Wired() {
		t.Fatal("not connected")
	}
	if out := call("display_name", "Mini", next); strings.Contains(out, a.Notice()) {
		t.Fatalf("wired: the connect notice: %q", out)
	}
	call("display_name", "", next)
}
