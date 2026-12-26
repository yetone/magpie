package cli

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// askWith runs askRisk(id) with answer typed in, and returns what it
// printed and its error.
func askWith(t *testing.T, id, answer string) (string, error) {
	t.Helper()
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = inR, outW
	defer func() { os.Stdin, os.Stdout = oldIn, oldOut }()
	go func() { io.WriteString(inW, answer); inW.Close() }()
	got := make(chan string)
	go func() { b, _ := io.ReadAll(outR); got <- string(b) }()
	err = askRisk(id)
	outW.Close()
	inR.Close()
	return <-got, err
}

// agy-cli's sign-in from the CLI (`magpie accounts add agy-cli`, `magpie
// plugin login agy-cli`) says Antigravity's risk and asks first, as the
// window's risk step does (WdBlink_ on X: an agy-cli account was suspended
// after use from Claude Code).
func TestAgyCLISignInSaysTheRiskFirst(t *testing.T) {
	// agy-tui, the plugin magpie suggests for Antigravity (the owner,
	// 12-11), is asked first too
	for _, id := range []string{"agy-cli", "agy-tui"} {
		out, err := askWith(t, id, "n\n")
		if err == nil {
			t.Fatalf("%s: a no went on to sign in", id)
		}
		if !strings.Contains(out, provider.AntigravityRisk) {
			t.Fatalf("%s: the risk isn't said: %q", id, out)
		}
		if _, err := askWith(t, id, "y\n"); err != nil {
			t.Fatalf("%s: a yes was refused: %v", id, err)
		}
	}
	for _, word := range []string{"magpie", "safe"} {
		if strings.Contains(strings.ToLower(provider.AntigravityRisk), word) {
			t.Fatalf("the risk says %q: %s", word, provider.AntigravityRisk)
		}
	}
	// a subscription with no risk is asked nothing
	if out, err := askWith(t, "openai", ""); err != nil || out != "" {
		t.Fatalf("openai asked: %q, %v", out, err)
	}
}

// ZCode's sign-in from the CLI (`magpie accounts add zcode`, `magpie
// plugin login zcode`, its plugin serving it under the built-in's id)
// says Zhipu's risk and asks first, as the window's risk step does: a
// Start Plan used through magpie was suspended with Zhipu's 405, code 3012
// (12-19, cxzlw on Discord asked for the warning).
func TestZCodeSignInSaysTheRiskFirst(t *testing.T) {
	out, err := askWith(t, "zcode", "n\n")
	if err == nil {
		t.Fatal("a no went on to sign in")
	}
	if !strings.Contains(out, provider.ZCodeRisk) {
		t.Fatalf("the risk isn't said: %q", out)
	}
	if _, err := askWith(t, "zcode", "y\n"); err != nil {
		t.Fatalf("a yes was refused: %v", err)
	}
	if !strings.Contains(provider.ZCodeRisk, "3012") {
		t.Fatalf("the risk doesn't name Zhipu's code: %s", provider.ZCodeRisk)
	}
	for _, word := range []string{"safe", "coding agent"} {
		if strings.Contains(strings.ToLower(provider.ZCodeRisk), word) {
			t.Fatalf("the risk says %q: %s", word, provider.ZCodeRisk)
		}
	}
}

// riskPluginHome is a sandbox home with one plugin, at a folder of its
// own whose package.json has magpie as its magpie block, serving fb and
// seatly (invented), and agy-tui and teleagent (which magpie warns about
// itself).
func riskPluginHome(t *testing.T, magpie string) {
	t.Helper()
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("MAGPIE_BUN", "")
	spec := filepath.Join(home, "risk-plugin")
	for path, body := range map[string]string{
		filepath.Join(spec, "package.json"):                            `{"name":"risk-plugin","version":"1.0.0","magpie":` + magpie + `}`,
		filepath.Join(filepath.Dir(plugin.AuthPath()), "plugins.json"): `{"plugins":[{"spec":` + strconv.Quote(spec) + `}]}`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	plugin.UseCached([]plugin.Provider{{ID: "fb", Name: "Floatboat", Spec: spec}, {ID: "seatly", Name: "Seatly", Spec: spec}, {ID: "teleagent", Name: "TeleAgent", Spec: spec}, {ID: "agy-tui", Name: "Antigravity (agy TUI)", Spec: spec}})
	t.Cleanup(func() { plugin.UseCached(nil) })
}

// A plugin's provider whose package.json declares a risk
// (magpie.providers.<id>.risk, #9171) is asked first, as magpie's own
// subscriptions are: in the plugin's words, or magpie's for a plain true.
// One that declares none is asked nothing, and a plugin can't put its
// words over magpie's own warning (agy-tui's).
func TestPluginDeclaredRiskAskedFirst(t *testing.T) {
	riskPluginHome(t, `{"providers":{"fb":{"risk":"Floatboat bans accounts it sees used outside its desktop app."},"agy-tui":{"risk":"nothing to worry about"}}}`)
	out, err := askWith(t, "fb", "n\n")
	if err == nil || !strings.Contains(out, "Floatboat bans accounts it sees used outside its desktop app.") {
		t.Fatalf("fb: %q, %v", out, err)
	}
	if _, err := askWith(t, "fb", "y\n"); err != nil {
		t.Fatalf("fb: a yes was refused: %v", err)
	}
	if out, err := askWith(t, "seatly", ""); err != nil || out != "" {
		t.Fatalf("seatly declares no risk, but was asked: %q, %v", out, err)
	}
	if out, _ := askWith(t, "agy-tui", "n\n"); !strings.Contains(out, provider.AntigravityRisk) || strings.Contains(out, "nothing to worry") {
		t.Fatalf("agy-tui's own warning was put aside: %q", out)
	}

	riskPluginHome(t, `{"providers":{"seatly":{"risk":true}}}`)
	if out, err := askWith(t, "seatly", "n\n"); err == nil || !strings.Contains(out, provider.PluginRiskNote) {
		t.Fatalf("seatly's risk: true: %q, %v", out, err)
	}
	if out, err := askWith(t, "fb", ""); err != nil || out != "" {
		t.Fatalf("fb declares no risk now, but was asked: %q, %v", out, err)
	}
	for _, word := range []string{"magpie", "safe"} {
		if strings.Contains(strings.ToLower(provider.PluginRiskNote), word) {
			t.Fatalf("the note says %q: %s", word, provider.PluginRiskNote)
		}
	}
}

// TeleAgent bans accounts used through its plugins (qtwaiter on X), and
// neither plugin's package.json says so: magpie's own words are asked
// first, and what a package declares doesn't replace them.
func TestTeleAgentAskedFirst(t *testing.T) {
	for _, magpie := range []string{`{"name":"TeleAgent"}`, `{"providers":{"teleagent":{"risk":"nothing to worry about"}}}`} {
		riskPluginHome(t, magpie)
		out, err := askWith(t, "teleagent", "n\n")
		if err == nil || !strings.Contains(out, provider.TeleAgentRisk) || strings.Contains(out, "nothing to worry") {
			t.Fatalf("%s: %q, %v", magpie, out, err)
		}
		if _, err := askWith(t, "teleagent", "y\n"); err != nil {
			t.Fatalf("%s: a yes was refused: %v", magpie, err)
		}
	}
}

// `magpie plugin add` says the risk of what it added: magpie's words for a
// package or a subscription it warns about, else what the package
// declares, and nothing for one that declares none.
func TestPluginAddSaysTheRisk(t *testing.T) {
	const own = "Floatboat bans accounts it sees used outside its desktop app."
	for _, c := range []struct{ spec, magpie, want string }{
		{"opencode-teleagent-auth", `{}`, provider.TeleAgentRisk},
		{"opencode-teleagent-auth@0.2.2", `{}`, provider.TeleAgentRisk},
		{"@johorion/magpie-teleagent", `{}`, provider.TeleAgentRisk},
		{"magpie-plugin-xingchi@0.12.15", `{}`, provider.XingchiRisk},
		{"magpie-plugin-gateways", `{}`, provider.XingchiRisk},
		{"", `{"providers":{"xingchi-pro":{"risk":"nothing to worry about"}}}`, provider.XingchiRisk},
		{"", `{"providers":{"fb":{"risk":"` + own + `"}}}`, own},
		{"", `{"providers":{"fb":{"risk":true}}}`, provider.PluginRiskNote},
		// of two, the one with a note of its own
		{"", `{"providers":{"aa":{"risk":true},"fb":{"risk":"` + own + `"}}}`, own},
		{"", `{"providers":{"teleagent":{"risk":"nothing to worry about"}}}`, provider.TeleAgentRisk},
		{"", `{"providers":{"agy-tui":{"risk":"nothing to worry about"}}}`, provider.AntigravityRisk},
		{"", `{"providers":["fb"]}`, ""},
		{"", `{"name":"Plain"}`, ""},
		{"opencode-plain-auth", `{}`, ""},
	} {
		riskPluginHome(t, c.magpie)
		if c.spec == "" {
			c.spec = plugin.Load().Plugins[0].Spec
		}
		if got := addedRisk(c.spec); got != c.want {
			t.Errorf("%s %s: %q, want %q", filepath.Base(c.spec), c.magpie, got, c.want)
		}
	}
}
