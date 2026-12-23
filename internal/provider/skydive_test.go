package provider

import (
	"strings"
	"testing"
)

func TestSkydiveModel(t *testing.T) {
	for id, want := range map[string]bool{"sd-fast": true, "sd-ultrafast": true, "sd-next": true,
		"": false, "sd-": false, "sd": false, "gpt-5.5": false, "codex/sd-fast": false, "xsd-fast": false} {
		if SkydiveModel(id) != want {
			t.Errorf("SkydiveModel(%q) = %v", id, !want)
		}
	}
}

// The offer goes to the origin ChatGPT's backend is at, not under the
// backend, and only a ChatGPT account has one.
func TestSkydiveURL(t *testing.T) {
	codex := Provider{ID: "codex", Responses: CodexBase, Account: &Account{Agent: "codex"}}
	if got := codex.SkydiveURL(); got != "https://chatgpt.com/realtime/sd" {
		t.Errorf("a ChatGPT account's: %q", got)
	}
	for name, p := range map[string]Provider{
		"a key's provider": {ID: "openai", Chat: "https://api.openai.com/v1", Responses: "https://api.openai.com/v1", Key: "k"},
		"another account":  {ID: "claude", Account: &Account{Agent: "claude"}},
	} {
		if got := p.SkydiveURL(); got != "" {
			t.Errorf("%s has %q", name, got)
		}
		if p.skydives("sd-fast") {
			t.Errorf("%s serves sd-fast", name)
		}
	}
	if !codex.skydives("sd-fast") || codex.skydives("gpt-5.5") {
		t.Error("a ChatGPT account serves sd-fast by its name, and only the desktop models so")
	}
	for _, m := range codex.Available() {
		if strings.HasPrefix(m.ID, "sd-") {
			t.Errorf("%s is listed", m.ID)
		}
	}
}
