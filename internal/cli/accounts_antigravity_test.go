package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// addAntigravityWith runs `magpie accounts add <name>` with answer typed
// at the risk question, agy-tui's plugin installed or not, and returns
// what was added, what was signed in to and what it printed (#7828).
func addAntigravityWith(t *testing.T, name, answer string, installed bool) (added bool, login string, out string, err error) {
	t.Helper()
	old := agyTUI
	t.Cleanup(func() { agyTUI = old })
	agyTUI.installed = func() bool { return installed }
	agyTUI.add = func(context.Context) error { added = true; return nil }
	agyTUI.login = func(_ context.Context, id, method string) error {
		login = id + ":" + method
		return nil
	}
	inR, inW, perr := os.Pipe()
	if perr != nil {
		t.Fatal(perr)
	}
	outR, outW, perr := os.Pipe()
	if perr != nil {
		t.Fatal(perr)
	}
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = inR, outW
	defer func() { os.Stdin, os.Stdout = oldIn, oldOut }()
	go func() { io.WriteString(inW, answer); inW.Close() }()
	got := make(chan string)
	go func() { b, _ := io.ReadAll(outR); got <- string(b) }()
	err = accountsCmd([]string{"accounts", "add", name})
	outW.Close()
	inR.Close()
	return added, login, <-got, err
}

// The account card sends a personal Google account to `magpie accounts add
// antigravity`, which looked for a plugin of the withdrawn id and failed
// (#7828). It signs in through agy-tui's plugin, adding it first: the only
// plugin magpie suggests for Antigravity (the owner, 12-11: 只建议用
// agy-tui), never agy-cli's, which npm doesn't have. The ids are written
// out, so the test doesn't follow a constant pointed back at agy-cli.
func TestAccountsAddAntigravityAddsAgyTUI(t *testing.T) {
	added, login, out, err := addAntigravityWith(t, "antigravity", "y\n", false)
	if err != nil {
		t.Fatal(err)
	}
	if !added || login != "agy-tui:" {
		t.Fatalf("added %v, signed in to %q, want agy-tui", added, login)
	}
	if !strings.Contains(out, provider.AntigravityRisk) || !strings.Contains(out, "@magpie-community/opencode-agy-tui-auth") || strings.Contains(out, "agy-cli") {
		t.Fatalf("printed %q, want agy-tui's package and not agy-cli's", out)
	}
	// installed already, it is signed in to as it is; "ag" names it too
	added, login, _, err = addAntigravityWith(t, "ag", "y\n", true)
	if err != nil || added || login != "agy-tui:" {
		t.Fatalf("installed: added %v, signed in to %q, %v", added, login, err)
	}
}

// agy-cli's plugin on its own is not agy-tui's: a user who has agy-cli
// still gets agy-tui added for a new Antigravity sign-in, and one with
// agy-tui isn't given it again.
func TestAccountsAddAntigravityLooksForAgyTUI(t *testing.T) {
	groupsHome(t)
	list := func(specs ...string) {
		t.Helper()
		var l plugin.List
		for _, s := range specs {
			l.Plugins = append(l.Plugins, plugin.Entry{Spec: s})
		}
		b, _ := json.Marshal(l)
		os.MkdirAll(settings.Dir(), 0o755)
		if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	list("@magpie-community/opencode-agy-cli-auth@latest")
	if agyTUI.installed() {
		t.Fatal("agy-cli's plugin read as the one Antigravity is added through")
	}
	list("@magpie-community/opencode-agy-cli-auth@latest", "@magpie-community/opencode-agy-tui-auth@latest")
	if !agyTUI.installed() {
		t.Fatal("agy-tui's plugin not found")
	}
}

// A no to the risk adds nothing and signs in to nothing.
func TestAccountsAddAntigravityAsksFirst(t *testing.T) {
	added, login, _, err := addAntigravityWith(t, "antigravity", "n\n", false)
	if err == nil || added || login != "" {
		t.Fatalf("a no: added %v, signed in to %q, %v", added, login, err)
	}
}
