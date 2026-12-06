package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
)

// agy takes its gateway from the Antigravity app's config.json and has no
// setting of its own to stay off it (agy 1.5.20, in a sandbox HOME), so
// with the app on magpie an agy not connected on its own row is on magpie
// too. Its row said "Not connected" while `agy models` listed magpie's
// (KorwinTeo on X): it names the app it goes through, and stops once the
// app is off magpie, an organisation's or the variable's gateway wins, or
// only the legacy file, which agy doesn't read, is wired.
func TestAgyThroughApp(t *testing.T) {
	home := antigravityHome(t)
	was := antigravityAdminPath
	admin := filepath.Join(t.TempDir(), "admin_settings.json")
	antigravityAdminPath = func() string { return admin }
	t.Cleanup(func() { antigravityAdminPath = was })

	b := agy(home)
	if b.ThroughApp == nil {
		t.Fatal("agy has no ThroughApp")
	}
	if got := b.ThroughApp(); got != "" {
		t.Fatalf("through with the app off magpie: %q", got)
	}
	app := antigravity(home)
	if err := app.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if b.Wired() {
		t.Fatal("agy reads as connected on its own row")
	}
	if got := b.ThroughApp(); got != "Antigravity" {
		t.Fatalf("through with the app on magpie: %q", got)
	}
	if s := b.ThroughSaid(); !strings.Contains(s, "through the Antigravity app") || !strings.Contains(s, "only with Antigravity") {
		t.Fatalf("CLI/TUI line: %q", s)
	}

	// an organisation's gateway, or the variable's, wins over the file
	os.WriteFile(admin, []byte(`{"gateway":{"url":"https://gateway.cymbal.com"}}`), 0o644)
	if got := b.ThroughApp(); got != "" {
		t.Fatalf("through with an admin gateway: %q", got)
	}
	os.WriteFile(admin, []byte(`{"gateway":{"url":"`+gateway.URL()+`"}}`), 0o644)
	if got := b.ThroughApp(); got != "Antigravity" {
		t.Fatalf("an admin gateway naming magpie: %q", got)
	}
	os.Remove(admin)
	t.Setenv("AGY_LLM_GATEWAY_URL", "https://gateway.cymbal.com")
	if got := b.ThroughApp(); got != "" {
		t.Fatalf("through with AGY_LLM_GATEWAY_URL: %q", got)
	}
	t.Setenv("AGY_LLM_GATEWAY_URL", "")

	// connected on its own row, the row says so, not this
	if err := b.Apply("model", "magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if !b.Wired() || b.ThroughSaid() != "" {
		t.Fatalf("connected on its own row: wired %v, %q", b.Wired(), b.ThroughSaid())
	}
	if err := b.Apply("model", ""); err != nil {
		t.Fatal(err)
	}

	// only ~/.antigravity/settings.json on magpie: agy doesn't read it
	cfg := filepath.Join(home, ".gemini", "config", "config.json")
	keep := readFile(cfg)
	os.WriteFile(cfg, []byte(`{}`), 0o600)
	if got := b.ThroughApp(); got != "" {
		t.Fatalf("through the legacy file alone: %q", got)
	}
	os.WriteFile(cfg, []byte(keep), 0o600)

	// the app taken off magpie takes agy off with it
	if err := app.Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	if got := b.ThroughApp(); got != "" || b.ThroughSaid() != "" {
		t.Fatalf("through after the app's disconnect: %q %q", got, b.ThroughSaid())
	}
}
