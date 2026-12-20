package cli

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
)

// flagLiteral is a string a parser compares a word to: a flag, maybe with
// the "=" its value follows.
var flagLiteral = regexp.MustCompile(`^--?[A-Za-z][A-Za-z0-9-]*=?$`)

// parsedFlags is every flag the parsers in these files compare a word
// to; a folder stands for its files but its tests.
func parsedFlags(t *testing.T, paths ...string) map[string]string {
	t.Helper()
	var files []string
	for _, p := range paths {
		if !strings.HasSuffix(p, ".go") {
			m, err := filepath.Glob(filepath.Join(p, "*.go"))
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range m {
				if !strings.HasSuffix(f, "_test.go") {
					files = append(files, f)
				}
			}
			continue
		}
		files = append(files, p)
	}
	out := map[string]string{}
	for _, name := range files {
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err == nil && flagLiteral.MatchString(s) {
				out[strings.TrimSuffix(s, "=")] = name
			}
			return true
		})
	}
	return out
}

// Every flag a command's parser takes is one the gate in run lets
// through: a flag missing from knownFlags would be refused as unknown
// before its command read it. The library's MCP server words (--local)
// are parsed in internal/library's mcp_options.go.
func TestKnownFlagsCoverParsers(t *testing.T) {
	flags := parsedFlags(t, ".", "../library/mcp_options.go")
	if len(flags) < 100 {
		t.Fatalf("read %d flags from the parsers: %v", len(flags), flags)
	}
	var missing []string
	for f, file := range flags {
		if !knownFlags()[f] {
			missing = append(missing, f+" ("+file+")")
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("flags parsed but not in knownFlags, so refused as unknown: %s", strings.Join(missing, ", "))
	}
}

// The reporter's cases (#8932, ManTouMT) and every other command: a flag
// no magpie command takes, anywhere past the command, is refused with
// the command's usage, and nothing under the home is written. An agent's
// form already refused one (#1457); a provider key, a gateway key's name
// and a profile's name took it as data.
func TestEveryCommandRefusesUnknownFlags(t *testing.T) {
	root := helpHome(t)
	cmds := runCommands(t)
	for _, a := range agent.All() {
		cmds = append(cmds, a.ID)
	}
	before := tree(t, root)
	tried := 0
	for _, c := range cmds {
		if strings.HasPrefix(c, "-") || passesWords([]string{c}) {
			continue
		}
		t.Run(c, func(t *testing.T) {
			for _, args := range [][]string{
				{c, "--bogus-flag"}, {c, "x", "--readonly"}, {c, "x", "y", "--stdin-please"},
				{c, "--force-it=1", "x"}, {c, "add", "-Z"},
			} {
				_, err := runOut(t, args...)
				if err == nil || !strings.Contains(err.Error(), "unknown flag") || !strings.Contains(err.Error(), "nothing was changed") {
					t.Errorf("magpie %s: %v; want the unknown flag refused", strings.Join(args, " "), err)
				}
				if got := tree(t, root); !reflect.DeepEqual(got, before) {
					t.Fatalf("magpie %s wrote under the home:\nbefore %v\nafter  %v", strings.Join(args, " "), before, got)
				}
			}
		})
		tried++
	}
	if tried < 40 {
		t.Fatalf("tried %d commands", tried)
	}
}

// What stays a value: "-" (stdin), a number, a word after "--", and the
// words of a command that passes them on to another program, a tool or a
// provider's model edits (-id takes one out).
func TestStrayFlagLeavesValues(t *testing.T) {
	for _, args := range [][]string{
		{"provider", "key", "fake", "-"},
		{"provider", "key", "fake", "--stdin"},
		{"gateway-key", "limit", "k", "day", "--cost", "-1"},
		{"sessions", "search", "--", "--literal"},
		{"provider", "models", "fake", "-m1", "+m2"},
		{"library", "mcp", "add", "fs", "npx", "-y", "@modelcontextprotocol/server-filesystem", "--root"},
		{"library", "mcp", "here", "fs", "npx", "-y", "server", "--port"},
		{"tool", "generate_image", "--whatever", "x"},
		{"mcp", "browser", "--anything"},
		{"-Embedding"},
		{"gateway-key", "add", "work", "--key=sk-1"},
	} {
		if f := strayFlag(args); f != "" {
			t.Errorf("magpie %s: %s refused", strings.Join(args, " "), f)
		}
	}
}

// A flag magpie knows, typed where a command takes a name, a key or a
// value it saves, is refused too, and nothing is written: the gate lets
// it through as a flag some command takes.
func TestKnownFlagNeverSavedAsValue(t *testing.T) {
	root := helpHome(t)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "sk-real-key-0123456789", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	call := func(args []string) error {
		switch args[0] {
		case "save", "rename":
			return profiles(args)
		case "provider":
			return providerCmd(args)
		case "gateway-key":
			return gatewayKeysTo(io.Discard, args[1:])
		case "group":
			return groupCmd(args)
		case "library":
			return libraryCmd(args)
		case "search":
			return searchCmd(args[1:])
		case "settings":
			return settingsCmd(args[1:])
		case "model":
			return modelCmd(args[1:])
		case "accounts":
			return accountsCmd(args)
		}
		t.Fatalf("no call for %v", args)
		return nil
	}
	before := tree(t, root)
	for _, args := range [][]string{
		{"save", "--force"},
		{"save", "--json"},
		{"rename", "a", "--json"},
		{"provider", "key", "fake", "--json"},
		{"provider", "key", "fake", "--force"},
		{"provider", "add", "--json", "url=http://127.0.0.1:1/v1", "models=m1"},
		{"gateway-key", "add", "--json"},
		{"gateway-key", "add", "--json", "--read-only"},
		{"gateway-key", "add", "work", "--key", "--json"},
		{"gateway-key", "groups", "add", "--json", "fake/a"},
		{"group", "add", "--json", "models=fake/m1"},
		{"library", "mcp", "add", "--json", "npx", "server"},
		{"search", "add", "tavily", "--json"},
		{"settings", "set", "lang", "--json"},
		{"model", "name", "fake/m1", "--json"},
		{"model", "wire", "fake/m1", "--json"},
		{"model", "id", "fake/m1", "--json"},
		{"model", "alias", "fake/m1", "--json"},
		{"accounts", "alias", "claude", "a@example.com", "--json"},
		{"accounts", "project", "gemini", "a@example.com", "--json"},
	} {
		_, err := stdoutOf(t, func() error { return call(args) })
		if err == nil {
			t.Errorf("magpie %s took the flag as a value", strings.Join(args, " "))
		}
		if got := tree(t, root); !reflect.DeepEqual(got, before) {
			t.Errorf("magpie %s wrote under the home:\nbefore %v\nafter  %v", strings.Join(args, " "), before, got)
			before = got
		}
	}
	if p, err := provider.Find("fake"); err != nil || p.Key != "sk-real-key-0123456789" {
		t.Fatalf("fake's key after the refusals: %v %v", p, err)
	}
}

// `magpie provider add <preset> -` and `--stdin` read the key from stdin,
// as `magpie provider key <id> -` does: neither is saved as the key.
func TestProviderAddReadsKeyFromStdin(t *testing.T) {
	for _, word := range []string{"-", "--stdin"} {
		t.Run(word, func(t *testing.T) {
			helpHome(t)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, `{"data":[{"id":"lib/m1"}]}`)
			}))
			t.Cleanup(up.Close)
			swapStdin(t, "rk-from-stdin\n")
			if _, err := stdoutOf(t, func() error {
				return providerCmd([]string{"provider", "add", "remote-magpie", word, "url=" + up.URL, "id=office"})
			}); err != nil {
				t.Fatal(err)
			}
			p, err := provider.Find("office")
			if err != nil || p.Key != "rk-from-stdin" {
				t.Fatalf("office's key = %v %v; want rk-from-stdin", p, err)
			}
		})
	}
	t.Run("empty", func(t *testing.T) {
		helpHome(t)
		swapStdin(t, "\n")
		if err := providerCmd([]string{"provider", "add", "remote-magpie", "-", "url=http://127.0.0.1:1", "id=office"}); err == nil {
			t.Fatal("an empty stdin taken as a key")
		}
		if _, err := provider.Find("office"); err == nil {
			t.Fatal("added with no key")
		}
	})
}
