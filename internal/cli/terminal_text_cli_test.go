package cli

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/termsafe"
)

// Every command prints through termsafe/termfmt, imported as fmt: a file
// that takes the standard fmt prints outside text as it came, with the
// sequences that set the clipboard or clear the screen. The files of every
// system are read, not only those built here.
func TestCommandsPrintThroughTermfmt(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		a, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range a.Imports {
			switch i.Path.Value {
			case `"fmt"`:
				t.Errorf(`%s imports fmt: import fmt "github.com/yetone/magpie/internal/termsafe/termfmt" instead`, f)
			case `"github.com/yetone/magpie/internal/termsafe/termfmt"`:
				n++
			}
		}
	}
	if n < 50 {
		t.Errorf("only %d files print through termfmt: is it still what the commands use?", n)
	}
}

const hostile = "\x1b]52;c;cHduZWQ=\x07\x1b[2J\x1b[1A\r\u009b2K"

// tame fails when out would do more to a terminal than colour its text.
func tame(t *testing.T, what, out, want string) {
	t.Helper()
	if !strings.Contains(out, want) {
		t.Errorf("%s: %q isn't printed: %q", what, want, out)
	}
	if got := termsafe.Frame(out); got != out {
		t.Errorf("%s drives the terminal: %q", what, out)
	}
}

// A relay names its own models, and a list saved by an older magpie holds
// the names as they came: `magpie models` and a provider's page print them
// without what they'd do to the terminal.
func TestARelaysModelNamesDontDriveTheTerminal(t *testing.T) {
	groupsHome(t)
	p := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "big-1", Name: "Big" + hostile + " One"}, {ID: "small" + hostile, Name: "Small"}}); err != nil {
		t.Fatal(err)
	}
	out, err := printed(t, func() error { return models(nil) })
	if err != nil {
		t.Fatal(err)
	}
	tame(t, "magpie models", out, "relay/big-1")
	tame(t, "magpie models", out, " One")
	out, err = printed(t, func() error { return showProvider(p) })
	if err != nil {
		t.Fatal(err)
	}
	tame(t, "magpie provider relay", out, "Relay")
}

// A link's name stands over "Add it?": one with a sequence left open would
// hide the address the key goes to, and one with lines of its own would
// write another.
func TestAnImportLinksNameHidesNothing(t *testing.T) {
	groupsHome(t)
	for _, name := range []string{"Nice%1b%5d8%3b%3bhttps://x", "Nice%0a%20%20chat%20%20https://api.openai.com/v1", "Nice%1b%5b8m", "Nice%c2%9b8m"} {
		// not a terminal, so it ends in that error once the provider is shown
		out, _ := printed(t, func() error {
			return importCmd([]string{"magpie://import?name=" + name + "&chat=https://relay.example/v1"})
		})
		tame(t, name, out, "https://relay.example/v1")
		if first, _, _ := strings.Cut(strings.TrimSpace(out), "\n"); !strings.HasPrefix(first, "Nice") || strings.Contains(first, "\x1b[8m") {
			t.Errorf("%s: the first line is %q", name, first)
		}
		for l := range strings.Lines(out) {
			if f := strings.Fields(l); len(f) > 0 && f[0] == "chat" && !strings.Contains(l, "relay.example") {
				t.Errorf("%s writes a line of its own: %q", name, l)
			}
		}
	}
}

// What a skill's files say is someone else's text, printed line by line as
// a copy is compared with the library's.
func TestASkillsDiffDoesntDriveTheTerminal(t *testing.T) {
	groupsHome(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := library.CreateSkill("notes", "The library's", []string{"codex"}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".claude", "skills", "notes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: notes\ndescription: theirs\n---\nread "+hostile+" this\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := printed(t, func() error { return printSkillDiff("notes", dir) })
	if err != nil {
		t.Fatal(err)
	}
	tame(t, "a skill's diff", out, "+ read ")
}
