package provider

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// i18nTables reads each language's table from the GUI's i18n.js.
func i18nTables(t *testing.T) map[string]map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "gui", "assets", "i18n.js"))
	if err != nil {
		t.Fatal(err)
	}
	lang := regexp.MustCompile(`^  (\w+|"[\w-]+"): \{$`)
	entry := regexp.MustCompile(`^    ("(?:[^"\\]|\\.)*"): ("(?:[^"\\]|\\.)*"),?$`)
	unq := func(s string) string {
		u, err := strconv.Unquote(s)
		if err != nil {
			t.Fatalf("%s: %v", s, err)
		}
		return u
	}
	tables := map[string]map[string]string{}
	var cur map[string]string
	in := false
	for _, line := range strings.Split(string(b), "\n") {
		switch {
		case line == "const I18N = {":
			in = true
		case in && line == "};":
			in = false
		case in && lang.MatchString(line):
			cur = map[string]string{}
			tables[strings.Trim(lang.FindStringSubmatch(line)[1], `"`)] = cur
		case in && cur != nil:
			if m := entry.FindStringSubmatch(line); m != nil {
				cur[unq(m[1])] = unq(m[2])
			}
		}
	}
	return tables
}

// The saved Codex accounts' reason, in every case magpie gives one, is said
// in each language the GUI has (saddestasianman on X: a Chinese window
// showed "1 account is saved in magpie, and they are only offered beside
// the account Codex is signed in to. Codex isn't signed in here (nothing
// in …/.codex/auth.json). Sign in (codex login) with this HOME." in
// English): each sentence of Exclusion.Say has a translation with the same
// {slots}, the store and the cause in its slots have one too, and Why is
// still the same English, for the CLI.
func TestSignedOutWhySaidInEveryLanguage(t *testing.T) {
	tables := i18nTables(t)
	if len(tables) < 5 {
		t.Fatalf("read %d language tables from i18n.js", len(tables))
	}
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	defer func(k keychain, here bool) { codexKeychain, codexKeychainHere = k, here }(codexKeychain, codexKeychainHere)
	codexKeychain, codexKeychainHere = &fakeKeychain{items: map[string][]byte{}}, true
	os.MkdirAll(filepath.Join(home, ".codex"), 0o700)
	config := func(s string) {
		if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	slots := regexp.MustCompile(`\{\w+\}`)
	marks := func(s string) []string {
		m := slots.FindAllString(s, -1)
		slices.Sort(m)
		return slices.Compact(m)
	}
	seen := map[string]bool{}
	check := func(what string) {
		t.Helper()
		resetCodexKeychain()
		var x *Exclusion
		for _, e := range Excluded() {
			if e.Agent == "codex" && e.SignedOut {
				x = &e
			}
		}
		if x == nil || len(x.Say) != 2 {
			t.Fatalf("%s: %+v", what, x)
		}
		if en := x.Say[0].String() + " " + x.Say[1].String(); x.Why != en {
			t.Errorf("%s: Why %q, said %q", what, x.Why, en)
		}
		for _, w := range x.Say {
			seen[w.Text] = true
			if got, want := marks(w.Text), slices.Sorted(func(yield func(string) bool) {
				for k := range w.Vars {
					if !yield("{" + k + "}") {
						return
					}
				}
			}); !slices.Equal(got, want) {
				t.Errorf("%s: %q has slots %v, vars %v", what, w.Text, got, want)
			}
			for lang, tab := range tables {
				tr, ok := tab[w.Text]
				if !ok {
					t.Errorf("%s: %s has no %q", what, lang, w.Text)
					continue
				}
				if !slices.Equal(marks(tr), marks(w.Text)) {
					t.Errorf("%s: %s's %q has slots %v, not %v", what, lang, tr, marks(tr), marks(w.Text))
				}
				for _, k := range []string{"store", "cause"} {
					if v, ok := w.Vars[k]; ok && tab[v] == "" {
						t.Errorf("%s: %s has no %q (its {%s})", what, lang, v, k)
					}
				}
			}
		}
	}

	for _, n := range []int{1, 2} {
		var ls []savedLogin
		for i := range n {
			ls = append(ls, savedLogin{Agent: "codex", User: strconv.Itoa(i) + "@x.com", Auth: []byte(`{}`)})
		}
		if err := writeLogins(ls); err != nil {
			t.Fatal(err)
		}
		os.Remove(filepath.Join(home, ".codex", "config.toml"))
		check(strconv.Itoa(n) + " saved, auth.json")
	}
	for _, store := range []string{"keyring", "auto"} {
		config("cli_auth_credentials_store = \"" + store + "\"\n")
		codexKeychainHere = true
		codexKeychain = &fakeKeychain{items: map[string][]byte{}}
		check(store + ", no item")
		for _, cause := range []error{errKeychainRefused, errKeychainNoAnswer, errKeychainWaiting, errKeychainUnread, errKeychainOff} {
			codexKeychain = &fakeKeychain{findErr: cause, items: map[string][]byte{codexKeychainAccount(filepath.Join(home, ".codex")): []byte(`{}`)}}
			check(store + ", " + cause.Error())
		}
		codexKeychain = &fakeKeychain{items: map[string][]byte{}}
		codexKeychainHere = false
		check(store + ", keychain not read here")
		codexKeychainHere = true
		config("cli_auth_credentials_store = \"" + store + "\"\n[features]\nsecret_auth_storage = true\n")
		check(store + ", encrypted storage")
	}
	config("cli_auth_credentials_store = \"ephemeral\"\n")
	check("ephemeral")
	// every sentence the reason can have was met: a new case gets its words
	if len(seen) < 8 {
		t.Errorf("met %d sentences: %v", len(seen), seen)
	}
}
