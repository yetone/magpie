package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// magpie search add, with a key and an address in either order, and rm.
func TestSearchCLI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := searchCmd([]string{"add", "tavily"}); err == nil {
		t.Error("tavily added without a key")
	}
	if err := searchCmd([]string{"add", "google", "k"}); err == nil {
		t.Error("an unknown search API added")
	}
	if err := searchCmd([]string{"add", "searxng"}); err == nil {
		t.Error("SearXNG added without its address")
	}
	for _, args := range [][]string{{"add", "Tavily", "tvly-1"}, {"add", "searxng", "url=https://sx.example.com"}, {"add", "brave", "url=https://brave.example.com", "b-1"}} {
		if err := searchCmd(args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	// a new address alone keeps the key
	if err := searchCmd([]string{"add", "brave", "url=https://brave2.example.com"}); err != nil {
		t.Fatal(err)
	}
	as := provider.SearchAPIs()
	if len(as) != 3 || !reflect.DeepEqual(as[0], provider.SearchAPI{Vendor: "tavily", Key: "tvly-1"}) || as[1].URL != "https://sx.example.com" ||
		!reflect.DeepEqual(as[2], provider.SearchAPI{Vendor: "brave", Key: "b-1", URL: "https://brave2.example.com"}) {
		t.Fatalf("%+v", as)
	}
	// a new key alone keeps the base URL the user set (#1580); url= with
	// nothing puts the vendor's own back
	if err := searchCmd([]string{"add", "brave", "b-2"}); err != nil {
		t.Fatal(err)
	}
	if as := provider.SearchAPIs(); !reflect.DeepEqual(as[2], provider.SearchAPI{Vendor: "brave", Key: "b-2", URL: "https://brave2.example.com"}) {
		t.Fatalf("a new key took the base URL away: %+v", as[2])
	}
	if err := searchCmd([]string{"add", "brave", "url="}); err != nil {
		t.Fatal(err)
	}
	if as := provider.SearchAPIs(); !reflect.DeepEqual(as[2], provider.SearchAPI{Vendor: "brave", Key: "b-2"}) || as[2].Base() != "https://api.search.brave.com" {
		t.Fatalf("url= kept the base URL: %+v", as[2])
	}
	for _, bad := range []string{"url=ftp://x.example.com", "url=https://x.example.com/?k=1", "url=https://x.example.com/#a", "url=x.example.com"} {
		if err := searchCmd([]string{"add", "tavily", "tvly-2", bad}); err == nil {
			t.Errorf("%s taken", bad)
		}
	}
	if err := searchCmd(nil); err != nil {
		t.Fatal(err)
	}
	if err := searchCmd([]string{"rm", "tavily"}); err != nil {
		t.Fatal(err)
	}
	if err := searchCmd([]string{"rm", "tavily"}); err == nil {
		t.Error("removed twice")
	}
	if as := provider.SearchAPIs(); len(as) != 2 || as[0].Vendor != "searxng" {
		t.Fatalf("after rm %+v", as)
	}
}

// magpie search add you, with no key, adds You.com's free search (#1626).
func TestSearchCLIYouWithoutKey(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := searchCmd([]string{"add", "you"}); err != nil {
		t.Fatal(err)
	}
	if as := provider.SearchAPIs(); len(as) != 1 || !reflect.DeepEqual(as[0], provider.SearchAPI{Vendor: "you"}) {
		t.Fatalf("%+v", as)
	}
}

// Ollama is named by both help pages and the empty list, and add and rm
// take it through the same path as magpie's other keyed search APIs.
func TestSearchCLIOllama(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for name, text := range map[string]string{"search help": searchUsage, "root help": usage} {
		if !strings.Contains(strings.ToLower(text), "ollama") {
			t.Errorf("%s doesn't name Ollama", name)
		}
	}
	out, err := stdoutOf(t, func() error { return searchCmd(nil) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "ollama") {
		t.Fatalf("the empty list doesn't name Ollama:\n%s", out)
	}

	if err := searchCmd([]string{"add", "ollama", "ollama-key"}); err != nil {
		t.Fatal(err)
	}
	if as := provider.StoredSearchAPIs(); len(as) != 1 ||
		!reflect.DeepEqual(as[0], provider.SearchAPI{Vendor: "ollama", Key: "ollama-key"}) {
		t.Fatalf("after add %+v", as)
	}
	if err := searchCmd([]string{"rm", "ollama"}); err != nil {
		t.Fatal(err)
	}
	if as := provider.StoredSearchAPIs(); len(as) != 0 {
		t.Fatalf("after rm %+v", as)
	}
}

// Context.dev (#9260) is named by both help pages and the empty list; add
// with no key gives its keyless search, and a key given later is kept.
func TestSearchCLIContextDev(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for name, text := range map[string]string{"search help": searchUsage, "root help": usage} {
		if !strings.Contains(text, "Context.dev") {
			t.Errorf("%s doesn't name Context.dev", name)
		}
	}
	if !strings.Contains(searchUsage, "contextdev, keenable, searxng") {
		t.Errorf("search help's apis don't list contextdev")
	}
	out, err := stdoutOf(t, func() error { return searchCmd(nil) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "contextdev") {
		t.Fatalf("the empty list doesn't name contextdev:\n%s", out)
	}

	if err := searchCmd([]string{"add", "contextdev"}); err != nil {
		t.Fatal(err)
	}
	if as := provider.SearchAPIs(); len(as) != 1 || !reflect.DeepEqual(as[0], provider.SearchAPI{Vendor: "contextdev"}) {
		t.Fatalf("after keyless add %+v", as)
	}
	if err := searchCmd([]string{"add", "contextdev", "ctxt_secret_k"}); err != nil {
		t.Fatal(err)
	}
	if as := provider.SearchAPIs(); len(as) != 1 || as[0].Key != "ctxt_secret_k" {
		t.Fatalf("after add with a key %+v", as)
	}
}

// Keenable (xMopf7RF on X) is named by both help pages and the empty
// list; add with no key gives its keyless search, and a key given later
// is kept.
func TestSearchCLIKeenable(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for name, text := range map[string]string{"search help": searchUsage, "root help": usage} {
		if !strings.Contains(text, "Keenable") {
			t.Errorf("%s doesn't name Keenable", name)
		}
	}
	if !strings.Contains(searchUsage, "keenable, searxng") {
		t.Errorf("search help's apis don't list keenable")
	}
	out, err := stdoutOf(t, func() error { return searchCmd(nil) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "keenable") {
		t.Fatalf("the empty list doesn't name keenable:\n%s", out)
	}

	if err := searchCmd([]string{"add", "keenable"}); err != nil {
		t.Fatal(err)
	}
	if as := provider.SearchAPIs(); len(as) != 1 || !reflect.DeepEqual(as[0], provider.SearchAPI{Vendor: "keenable"}) {
		t.Fatalf("after keyless add %+v", as)
	}
	if err := searchCmd([]string{"add", "keenable", "keen_secret_k"}); err != nil {
		t.Fatal(err)
	}
	if as := provider.SearchAPIs(); len(as) != 1 || as[0].Key != "keen_secret_k" {
		t.Fatalf("after add with a key %+v", as)
	}
}

// magpie search off keeps an API, key and all, out of every search, on
// puts it back, and move puts it at another place in the order (#2286).
func TestSearchCLIOffAndMove(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, args := range [][]string{{"add", "tavily", "tvly-1"}, {"add", "exa", "e-1"}, {"add", "brave", "b-1"}} {
		if err := searchCmd(args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	vendors := func(as []provider.SearchAPI) (vs []string) {
		for _, a := range as {
			vs = append(vs, a.Vendor)
		}
		return vs
	}
	if err := searchCmd([]string{"off", "exa"}); err != nil {
		t.Fatal(err)
	}
	if got := vendors(provider.SearchAPIs()); !slices.Equal(got, []string{"tavily", "brave"}) {
		t.Fatalf("exa off, asked %v", got)
	}
	if s := provider.StoredSearchAPIs(); len(s) != 3 || s[1].Key != "e-1" {
		t.Fatalf("off lost the key: %+v", s)
	}
	// a new key leaves it off
	if err := searchCmd([]string{"add", "exa", "e-2"}); err != nil {
		t.Fatal(err)
	}
	if got := vendors(provider.SearchAPIs()); !slices.Equal(got, []string{"tavily", "brave"}) {
		t.Fatalf("a new key switched exa on: %v", got)
	}
	if err := searchCmd([]string{"off", "google"}); err == nil {
		t.Error("switched off one not set up")
	}
	if err := searchCmd([]string{"on", "exa"}); err != nil {
		t.Fatal(err)
	}
	if err := searchCmd([]string{"move", "brave", "1"}); err != nil {
		t.Fatal(err)
	}
	if got := vendors(provider.SearchAPIs()); !slices.Equal(got, []string{"brave", "tavily", "exa"}) {
		t.Fatalf("after move %v", got)
	}
	if err := searchCmd([]string{"move", "brave", "3"}); err != nil {
		t.Fatal(err)
	}
	if got := vendors(provider.SearchAPIs()); !slices.Equal(got, []string{"tavily", "exa", "brave"}) {
		t.Fatalf("after move to last %v", got)
	}
	for _, bad := range [][]string{{"move", "brave", "4"}, {"move", "brave", "0"}, {"move", "brave"}, {"move", "google", "1"}} {
		if err := searchCmd(bad); err == nil {
			t.Errorf("%v taken", bad)
		}
	}
}

// magpie search count (#5545, mdwsk88): a number from 1 to 20 is written,
// "default" puts 6 back, and a flag, a word or a number out of range is
// refused with nothing written.
func TestSearchCLICount(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := searchCmd([]string{"count"}); err != nil {
		t.Fatal(err)
	}
	if n := settings.Load().SearchPages(); n != 6 {
		t.Fatalf("by default %d", n)
	}
	for _, c := range []struct {
		arg  string
		want int
	}{{"12", 12}, {"20", 20}, {"1", 1}, {"6", 6}, {"default", 0}} {
		if err := searchCmd([]string{"count", c.arg}); err != nil {
			t.Fatalf("%s: %v", c.arg, err)
		}
		if got := settings.Load().SearchCount; got != c.want {
			t.Errorf("count %s wrote %d, want %d", c.arg, got, c.want)
		}
	}
	if err := searchCmd([]string{"count", "9"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{"count", "0"}, {"count", "21"}, {"count", "-3"}, {"count", "--help"}, {"count", "many"}, {"count", "7.5"}, {"count", "8", "9"}} {
		if err := searchCmd(bad); err == nil {
			t.Errorf("%v taken", bad)
		}
		if got := settings.Load().SearchCount; got != 9 {
			t.Fatalf("%v wrote %d", bad, got)
		}
	}
	s := settings.Load()
	s.SearchCount = 21
	if err := settings.Save(s); err == nil {
		t.Error("settings took a count of 21")
	}
}

// magpie search mix names two or more search APIs to ask together, and
// off puts them back in order (#2845).
func TestSearchCLIMix(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, args := range [][]string{{"add", "brave", "b-1"}, {"add", "exa", "e-1"}, {"add", "you"}} {
		if err := searchCmd(args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	for _, bad := range [][]string{{"mix"}, {"mix", "brave"}, {"mix", "brave,google"}, {"mix", "brave,brave"}} {
		if err := searchCmd(bad); err == nil {
			t.Errorf("%v taken", bad)
		}
	}
	mixed := func() (out []string) {
		for _, a := range provider.StoredSearchAPIs() {
			if a.Mix {
				out = append(out, a.Vendor)
			}
		}
		return out
	}
	if err := searchCmd([]string{"mix", "You, Brave"}); err != nil {
		t.Fatal(err)
	}
	if got := mixed(); !slices.Equal(got, []string{"brave", "you"}) {
		t.Fatalf("mixed %v", got)
	}
	if err := searchCmd(nil); err != nil {
		t.Fatal(err)
	}
	if err := searchCmd([]string{"mix", "off"}); err != nil {
		t.Fatal(err)
	}
	if got := mixed(); len(got) != 0 {
		t.Fatalf("after mix off %v", got)
	}
}

// A plugin's search API is named by its plugin's short name or its own id
// alone when that names one API (Kayphoon, #7632): magpie search add
// agy-cli adds agy-cli:agy, and on, off, move, mix and rm take the same
// word. A word two plugins' APIs share names neither, and says which; the
// empty list names the plugins' APIs beside magpie's own.
func TestSearchCLIPluginShortName(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const agy, mo, mo2 = "@magpie-community/opencode-agy-cli-auth@0.1.136", "@acme/opencode-mojeek-search@1.0.0", "@other/opencode-mojeek@1.0.0"
	write("plugins.json", `{"plugins":[{"spec":"`+agy+`"},{"spec":"`+mo+`"},{"spec":"`+mo2+`"}]}`)
	write("plugin-searches.json", `{"`+agy+`":[{"id":"agy","name":"Antigravity (agy)","auth":"agy-cli"}],`+
		`"`+mo+`":[{"id":"mojeek","name":"Mojeek","keyOptional":true}],"`+mo2+`":[{"id":"mojeek","name":"Mojeek","keyOptional":true}]}`)

	out, err := stdoutOf(t, func() error { return searchCmd(nil) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "magpie search add <agy-cli:agy|mojeek-search:mojeek|mojeek:mojeek>") {
		t.Fatalf("the empty list names no plugin's API:\n%s", out)
	}
	for _, w := range []string{"agy-cli", "AGY"} {
		if err := searchCmd([]string{"add", w}); err != nil {
			t.Fatalf("add %s: %v", w, err)
		}
	}
	if err := searchCmd([]string{"add", "mojeek-search"}); err != nil {
		t.Fatal(err)
	}
	if as := provider.StoredSearchAPIs(); len(as) != 2 || as[0].Vendor != "agy-cli:agy" || as[1].Vendor != "mojeek-search:mojeek" {
		t.Fatalf("%+v", as)
	}
	err = searchCmd([]string{"add", "mojeek"})
	if err == nil || !strings.Contains(err.Error(), "mojeek-search:mojeek, mojeek:mojeek") {
		t.Fatalf("a word two APIs share: %v", err)
	}
	if err := searchCmd([]string{"off", "agy"}); err != nil {
		t.Fatal(err)
	}
	if err := searchCmd([]string{"move", "agy-cli", "2"}); err != nil {
		t.Fatal(err)
	}
	if as := provider.StoredSearchAPIs(); as[1].Vendor != "agy-cli:agy" || !as[1].Off {
		t.Fatalf("off and move: %+v", as)
	}
	if err := searchCmd([]string{"mix", "agy,mojeek-search"}); err != nil {
		t.Fatal(err)
	}
	if err := searchCmd([]string{"rm", "agy"}); err != nil {
		t.Fatal(err)
	}
	if as := provider.StoredSearchAPIs(); len(as) != 1 || as[0].Vendor != "mojeek-search:mojeek" {
		t.Fatalf("after rm: %+v", as)
	}
	// an unknown word is still refused with every API named
	if err := searchCmd([]string{"add", "google", "k"}); err == nil || !strings.Contains(err.Error(), "agy-cli:agy") {
		t.Fatalf("unknown: %v", err)
	}
}

// magpie search add tavily ... depth= sets Tavily's search depth mode (#10799),
// keeps existing key and custom URL on update, shows non-default depth in the
// list, resets with depth= or depth=basic, and rejects bad values or other APIs.
func TestSearchCLITavilyDepth(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if !strings.Contains(searchUsage, "depth=basic|auto|advanced|fast|ultra-fast") {
		t.Errorf("searchUsage missing depth= help")
	}
	if err := searchCmd([]string{"add", "tavily", "tvly-1", "url=https://t.example.com", "depth=auto"}); err != nil {
		t.Fatal(err)
	}
	as := provider.StoredSearchAPIs()
	if len(as) != 1 || as[0].Depth != provider.SearchDepthAuto || as[0].URL != "https://t.example.com" || as[0].Key != "tvly-1" {
		t.Fatalf("after add: %+v", as)
	}
	out, err := stdoutOf(t, func() error { return searchCmd(nil) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "depth=auto") {
		t.Fatalf("list missing depth=auto:\n%s", out)
	}
	// updating depth alone keeps key and custom URL
	if err := searchCmd([]string{"add", "tavily", "depth=ultra-fast"}); err != nil {
		t.Fatal(err)
	}
	if as := provider.StoredSearchAPIs(); len(as) != 1 || as[0].Depth != provider.SearchDepthUltraFast || as[0].URL != "https://t.example.com" || as[0].Key != "tvly-1" {
		t.Fatalf("after depth update: %+v", as)
	}
	// depth= resets back to basic (default, omitted from list)
	if err := searchCmd([]string{"add", "tavily", "depth="}); err != nil {
		t.Fatal(err)
	}
	if as := provider.StoredSearchAPIs(); len(as) != 1 || as[0].Depth != provider.SearchDepthBasic || as[0].URL != "https://t.example.com" {
		t.Fatalf("after reset: %+v", as)
	}
	out, err = stdoutOf(t, func() error { return searchCmd(nil) })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "depth=") {
		t.Fatalf("basic depth should be omitted from list:\n%s", out)
	}
	for _, bad := range [][]string{
		{"add", "tavily", "depth=bogus"},
		{"add", "exa", "e-1", "depth=auto"},
		{"add", "exa", "e-1", "depth="},
	} {
		if err := searchCmd(bad); err == nil {
			t.Errorf("expected error for %v", bad)
		}
	}
}
