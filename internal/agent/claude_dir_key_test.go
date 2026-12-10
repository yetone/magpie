package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// claudeWorkRow is a sandbox home with Claude Code in ~/.claude and in
// ~/.claude-work, and the claude#work row of the second.
func claudeWorkRow(t *testing.T) (home string, work *Agent) {
	t.Helper()
	home, _ = claudeDottedHome(t, provider.Provider{ID: "relay", Name: "Relay", Anthropic: "https://example.test", Key: "k",
		Models: []string{"claude-sonnet-4.5"}}, `{}`)
	writeFile(t, filepath.Join(home, ".claude-work", "settings.json"), `{"theme": "dark"}`)
	t.Setenv("PATH", t.TempDir())
	for _, a := range claudeDirAgents(home) {
		if a.ID == "claude#work" {
			return home, a
		}
	}
	t.Fatal("no claude#work row")
	return
}

// FremontDango on Discord: Claude Code run in several config folders, each
// set to a Claude subscription account of its own in the provider's
// Accounts by agent, all went on one account: every folder was wired with
// the plain token, which the gateway can't tell from the claude row's. A
// folder's row writes the key naming it; the claude row keeps the plain one.
func TestClaudeFolderRowWritesItsOwnKey(t *testing.T) {
	home, work := claudeWorkRow(t)
	if err := work.Field("model").Set("relay/claude-sonnet-4.5"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude-work", "settings.json")
	if v, _ := edit.GetJSON(path, "env.ANTHROPIC_AUTH_TOKEN"); v != gateway.TokenFor("claude#work") {
		b, _ := os.ReadFile(path)
		t.Fatalf("the folder's key is %q, want %q:\n%s", v, gateway.TokenFor("claude#work"), b)
	}
	if d := work.Check(); d != "" {
		t.Fatalf("the folder's own key is drift: %s", d)
	}

	main := claude(home)
	if err := main.Field("model").Set("relay/claude-sonnet-4.5"); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(filepath.Join(home, ".claude", "settings.json"), "env.ANTHROPIC_AUTH_TOKEN"); v != gateway.Token {
		t.Fatalf("the claude row's key is %q, want the plain %q", v, gateway.Token)
	}
	if d := main.Check(); d != "" {
		t.Fatalf("claude row: %s", d)
	}

	// turned off, the folder's key goes with magpie's other values
	if err := work.Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	if v, has := edit.GetJSON(path, "env.ANTHROPIC_AUTH_TOKEN"); has {
		b, _ := os.ReadFile(path)
		t.Fatalf("the folder's key %q stayed after it was turned off:\n%s", v, b)
	}
	if v, _ := edit.GetJSON(path, "theme"); v != "dark" {
		t.Fatalf("the user's theme is %q", v)
	}
}

// A folder an older magpie wired with the plain token still reaches it
// (Check says nothing is off), and its next sync writes the folder's key.
func TestClaudeFolderRowSyncsThePlainKeyToItsOwn(t *testing.T) {
	home, work := claudeWorkRow(t)
	if err := work.Field("model").Set("relay/claude-sonnet-4.5"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude-work", "settings.json")
	// as an older magpie left it
	if err := edit.SetJSON(path, edit.KV{Path: "env.ANTHROPIC_AUTH_TOKEN", Value: gateway.Token}); err != nil {
		t.Fatal(err)
	}
	if d := work.Check(); d != "" {
		t.Fatalf("the plain key an older magpie wrote is drift: %s", d)
	}
	if err := work.Sync(); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(path, "env.ANTHROPIC_AUTH_TOKEN"); v != gateway.TokenFor("claude#work") {
		b, _ := os.ReadFile(path)
		t.Fatalf("after a sync the folder's key is %q:\n%s", v, b)
	}
	if d := work.Check(); d != "" {
		t.Fatalf("after a sync: %s", d)
	}
	// the claude row's plain key is its own, and a sync leaves it
	main := claude(home)
	if err := main.Field("model").Set("relay/claude-sonnet-4.5"); err != nil {
		t.Fatal(err)
	}
	if err := main.Sync(); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(filepath.Join(home, ".claude", "settings.json"), "env.ANTHROPIC_AUTH_TOKEN"); v != gateway.Token {
		t.Fatalf("a sync gave the claude row %q", v)
	}
}

// A gateway key of the user's own in a folder's settings stays through a
// model pick and a sync (#2545), and is no drift.
func TestClaudeFolderRowKeepsTheUsersKey(t *testing.T) {
	home, work := claudeWorkRow(t)
	if err := work.Field("model").Set("relay/claude-sonnet-4.5"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude-work", "settings.json")
	secret, err := access.Update("add-key", access.Change{Name: "work"})
	if err != nil {
		t.Fatal(err)
	}
	if err := edit.SetJSON(path, edit.KV{Path: "env.ANTHROPIC_AUTH_TOKEN", Value: secret}); err != nil {
		t.Fatal(err)
	}
	if err := work.Field("model").Set("relay/claude-sonnet-4.5"); err != nil {
		t.Fatal(err)
	}
	if err := work.Sync(); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(path, "env.ANTHROPIC_AUTH_TOKEN"); v != secret {
		b, _ := os.ReadFile(path)
		t.Fatalf("the user's key was written over:\n%s", b)
	}
	if d := work.Check(); d != "" {
		t.Fatalf("the user's key is drift: %s", d)
	}
}

// A folder wired in, then the gateway moved without magpie following: a
// model picked at the older address takes the folder's key there as
// magpie's, not as the user's own (keyOurs), and turned off, the folder
// gets its own endpoint and key back alone.
func TestClaudeFolderAtAnOlderGatewayAddress(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	for _, off := range []string{"disconnect", "default"} {
		home, work := claudeWorkRow(t)
		path := filepath.Join(home, ".claude-work", "settings.json")
		writeFile(t, path, `{"theme":"dark","env":{"ANTHROPIC_BASE_URL":"https://relay.example","ANTHROPIC_AUTH_TOKEN":"sk-relay"}}`)
		setPort(t, 3591)
		if err := work.Apply("model", "relay/claude-sonnet-4.5"); err != nil {
			t.Fatal(err)
		}
		if v, _ := edit.GetJSON(path, "env.ANTHROPIC_AUTH_TOKEN"); v != gateway.TokenFor("claude#work") {
			t.Fatalf("%s: the folder's key is %q", off, v)
		}
		setPort(t, 3592)
		if err := work.Apply("model", "relay/claude-sonnet-4.5"); err != nil {
			t.Fatal(err)
		}
		if u, _ := edit.GetJSON(path, "env.ANTHROPIC_BASE_URL"); u != "http://127.0.0.1:3592" {
			t.Fatalf("%s: not at the new address:\n%s", off, readFile(path))
		}
		var err error
		if off == "disconnect" {
			err = work.Disconnect()
		} else {
			err = work.Field("model").Set("")
		}
		if err != nil {
			t.Fatal(err)
		}
		want := `"env":{"ANTHROPIC_AUTH_TOKEN":"sk-relay","ANTHROPIC_BASE_URL":"https://relay.example"}`
		if got := readFile(path); !strings.Contains(strings.Join(strings.Fields(got), ""), want) {
			t.Fatalf("%s: want the relay back alone, got\n%s", off, got)
		}
	}
}

// What a folder's Claude Code sends with its own key is for magpie
// (claudeKeyed), as with the plain token: an address in front of the
// gateway is asked whether it is magpie behind a proxy (#1985), never
// told as the user's own endpoint.
func TestClaudeFolderKeyIsForMagpie(t *testing.T) {
	home, work := claudeWorkRow(t)
	if err := work.Field("model").Set("relay/claude-sonnet-4.5"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".claude-work")
	at := place{home: home, id: "claude#work", dir: dir}
	path := filepath.Join(dir, "settings.json")
	if !claudeKeyed(at, path) {
		t.Fatalf("the folder's own key is read as the user's:\n%s", readFile(path))
	}
	if err := edit.SetJSON(path, edit.KV{Path: "env.ANTHROPIC_AUTH_TOKEN", Value: "sk-relay"}); err != nil {
		t.Fatal(err)
	}
	if claudeKeyed(at, path) {
		t.Fatal("a key of the user's own is read as magpie's")
	}
}
