package agent

import (
	"strings"
	"testing"
)

// A model's name comes from the provider that serves it. PowerShell ends a
// '…' string at a curly quote too, so each is doubled in the line that
// starts an agent (#8048).
func TestLaunchQuotesTheModel(t *testing.T) {
	const model = "it's a’;calc;‘‚‛"
	l := &launchSpec{id: "x", bin: "x", flag: "--model"}
	if got, want := l.command("http://127.0.0.1:1", "k", model, true), `x --model 'it''s a’’;calc;‘‘‚‚‛‛'`; !strings.HasSuffix(got, want) {
		t.Errorf("PowerShell: %s, want %s", got, want)
	}
	if got, want := l.command("http://127.0.0.1:1", "k", model, false), `x --model 'it'\''s a’;calc;‘‚‛'`; !strings.HasSuffix(got, want) {
		t.Errorf("sh: %s, want %s", got, want)
	}
}
