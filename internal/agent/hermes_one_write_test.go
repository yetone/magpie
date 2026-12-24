package agent

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// Hermes with a bot of its own beside the profile magpie connects, both on
// models of the user's.
func hermesWithBot(t *testing.T) (a *Agent, main, bot string) {
	t.Helper()
	home := syncHome(t)
	t.Setenv("HERMES_HOME", "")
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro", "flash"}}); err != nil {
		t.Fatal(err)
	}
	root := appdir.HermesHomeIn(home)
	main, bot = filepath.Join(root, "config.yaml"), filepath.Join(root, "profiles", "coder", "config.yaml")
	writeFile(t, main, "# mine\nmodel:\n  default: glm-4.6\n  provider: zai\n")
	writeFile(t, bot, "# coder\nmodel:\n  default: kimi-k3\n  provider: moonshot\n")
	return hermes(home), main, bot
}

// Each profile's config is written once by Disconnect, the connected one
// first: its default named magpie's provider for a moment after that was
// gone, and each bot's did.
func TestHermesDisconnectsInOneWrite(t *testing.T) {
	a, main, bot := hermesWithBot(t)
	if err := a.Apply("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("profile:coder", "magpie/deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	var wrote []string
	if err := edit.Filtered(func(p string, data []byte) []byte {
		if filepath.Base(p) == "config.yaml" {
			wrote = append(wrote, filepath.Base(filepath.Dir(p)))
			if s := string(data); strings.Contains(s, magpieID) {
				t.Errorf("magpie is left in what Disconnect wrote:\n%s", s)
			}
		}
		return data
	}, a.Disconnect); err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Base(filepath.Dir(main)), "coder"}; !slices.Equal(wrote, want) {
		t.Errorf("Disconnect wrote %v, want %v", wrote, want)
	}
	for p, want := range map[string]hermesModel{main: {Provider: "zai", Default: "glm-4.6"}, bot: {Provider: "moonshot", Default: "kimi-k3"}} {
		if got := hermesModelOf(p); got.Provider != want.Provider || got.Default != want.Default {
			t.Errorf("%s is on %+v", p, got)
		}
	}
}

// A Disconnect whose write of the connected config fails leaves Hermes and
// its bots on magpie, and says so.
func TestHermesDisconnectFailsWhole(t *testing.T) {
	a, main, bot := hermesWithBot(t)
	if err := a.Apply("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if err := a.Apply("profile:coder", "magpie/deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	wasMain, wasBot := readFile(main), readFile(bot)
	injected, err := failRestoreOnce(t, main, "glm-4.6", a.Disconnect)
	if !injected || err == nil {
		t.Fatalf("the write failed: %v; Disconnect said %v", injected, err)
	}
	if strings.Contains(err.Error(), "\x00") {
		t.Errorf("the error names a file in memory: %q", err)
	}
	if readFile(main) != wasMain || readFile(bot) != wasBot || !a.Wired() || a.Check() != "" {
		t.Errorf("wired: %v, Check: %q, the files are\n%s\n%s", a.Wired(), a.Check(), readFile(main), readFile(bot))
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := hermesModelOf(main); got.Provider != "zai" || got.Default != "glm-4.6" {
		t.Errorf("disconnected later, Hermes is on %+v", got)
	}
	if got := hermesModelOf(bot); got.Provider != "moonshot" || got.Default != "kimi-k3" {
		t.Errorf("and its bot on %+v", got)
	}
}
