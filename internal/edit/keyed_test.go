//go:build !windows

package edit

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const hex48 = "0123456789abcdef0123456789abcdef0123456789abcdef"

func modeOf(t *testing.T, p string) os.FileMode {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st.Mode().Perm()
}

// put makes a file of mode, whatever the umask, in the user's own group (a
// Mac gives a new one its folder's).
func put(t *testing.T, p, text string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(p, -1, os.Getgid()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
}

func TestHoldsKey(t *testing.T) {
	for in, want := range map[string]bool{
		"":                                      false,
		`"apiKey": "magpie"`:                    false,
		"Bearer local-" + hex48:                 true,
		"local-" + hex48 + "-codex":             true,
		"sk-magpie-key-" + hex48:                true,
		"sk-magpie-" + hex48:                    true,
		"/local-" + hex48 + "/v1":               true,
		"local-" + hex48[1:]:                    false,
		"local-model local-" + hex48:            true,
		"sk-magpie-revoked-" + hex48:            false,
		"local-" + strings.ToUpper(hex48):       false,
		"a local-first app, sk-magpie-key-…":    false,
		"local-" + hex48[1:] + "\nlocal-abcdef": false,
	} {
		if got := holdsKey([]byte(in)); got != want {
			t.Errorf("holdsKey(%q) = %v", in, got)
		}
	}
}

// A config with a key to magpie's gateway in it is its user's alone to
// read, however it is written; one without keeps the mode it had.
func TestKeyedFileIsItsUsers(t *testing.T) {
	keyed, plain := `{"key":"local-`+hex48+`"}`, `{"key":"magpie"}`
	for name, tc := range map[string]struct {
		had  string // "" for none
		mode os.FileMode
		text string
		want os.FileMode
	}{
		"new with a key":         {text: keyed, want: 0o600},
		"new without":            {text: plain, want: 0o644},
		"key put in":             {had: plain, mode: 0o644, text: keyed, want: 0o600},
		"key put in, group's":    {had: plain, mode: 0o664, text: keyed, want: 0o600},
		"key there already":      {had: keyed, mode: 0o644, text: keyed, want: 0o600},
		"key taken out":          {had: keyed, mode: 0o600, text: plain, want: 0o600},
		"no key, anyone's":       {had: `{}`, mode: 0o644, text: plain, want: 0o644},
		"read only, key put in":  {had: plain, mode: 0o444, text: keyed, want: 0o400},
		"runnable, key put in":   {had: plain, mode: 0o755, text: keyed, want: 0o700},
		"its user's, key put in": {had: plain, mode: 0o600, text: keyed, want: 0o600},
	} {
		t.Run(name, func(t *testing.T) {
			write := map[string]func(p string) error{
				"WriteAtomic": func(p string) error { return WriteAtomic(p, []byte(tc.text)) },
				"Batch":       func(p string) error { return new(Batch).WriteAtomic(p, []byte(tc.text)) },
				"Once": func(p string) error {
					return Once(p, func(p string) error { return WriteAtomic(p, []byte(tc.text)) })
				},
			}
			for how, w := range write {
				p := filepath.Join(t.TempDir(), "config.json")
				if tc.had != "" {
					put(t, p, tc.had, tc.mode)
				}
				if err := w(p); err != nil {
					t.Fatalf("%s: %v", how, err)
				}
				if b, _ := os.ReadFile(p); string(b) != tc.text {
					t.Fatalf("%s wrote %q", how, b)
				}
				if m := modeOf(t, p); m != tc.want {
					t.Errorf("%s: %o, want %o", how, m, tc.want)
				}
			}
		})
	}
}

// One written in place, its other name with it, is its user's alone before
// the key is in it.
func TestKeyedHardLink(t *testing.T) {
	dir := t.TempDir()
	p, other := filepath.Join(dir, "a.json"), filepath.Join(dir, "b.json")
	put(t, p, "{}", 0o644)
	if err := os.Link(p, other); err != nil {
		t.Skip(err)
	}
	if err := WriteAtomic(p, []byte("local-"+hex48)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(other); string(b) != "local-"+hex48 {
		t.Fatalf("the other name has %q", b)
	}
	if m := modeOf(t, other); m != 0o600 {
		t.Errorf("written in place: %o, want 600", m)
	}
}

// A change that failed puts a file back with the key it had, and as its
// user's alone, not as the anyone's it was.
func TestKeyedFilePutBack(t *testing.T) {
	failed := errors.New("failed")
	for how, change := range map[string]func(p string) error{
		"OnceEach": func(p string) error {
			other := filepath.Join(filepath.Dir(p), "other.json")
			return OnceEach([]string{p, other}, func(files []string) error {
				return errors.Join(WriteAtomic(files[0], []byte("changed")), WriteAtomic(files[1], []byte("x")))
			}, func(i int) error {
				if i == 1 {
					return failed
				}
				return nil
			})
		},
		"Atomically": func(p string) error {
			return Atomically(func() error { return errors.Join(WriteAtomic(p, []byte("changed")), failed) }, p)
		},
	} {
		p := filepath.Join(t.TempDir(), "config.json")
		put(t, p, "local-"+hex48, 0o644)
		if err := change(p); !errors.Is(err, failed) {
			t.Fatalf("%s: %v", how, err)
		}
		if b, _ := os.ReadFile(p); string(b) != "local-"+hex48 {
			t.Fatalf("%s: not put back: %q", how, b)
		}
		if m := modeOf(t, p); m != 0o600 {
			t.Errorf("%s: put back as %o, want 600", how, m)
		}
	}
}

// WritePrivate is for a file of magpie's own: a new one, the folder made
// for it, and one there already are the user's alone, key or none.
func TestWritePrivate(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "magpie", "library.json")
	if err := WritePrivate(p, []byte("a")); err != nil {
		t.Fatal(err)
	}
	if m, d := modeOf(t, p), modeOf(t, filepath.Dir(p)); m != 0o600 || d != 0o700 {
		t.Errorf("new: %o in %o, want 600 in 700", m, d)
	}
	for _, text := range []string{"a", "b"} { // the same, and changed
		put(t, p, "a", 0o644)
		if err := WritePrivate(p, []byte(text)); err != nil {
			t.Fatal(err)
		}
		if m := modeOf(t, p); m != 0o600 {
			t.Errorf("%q over a 644 file: %o, want 600", text, m)
		}
	}
}

// KeepKeyed takes a file with a key in it from everyone else, one that got
// its key since it was last looked at too, and leaves one without.
func TestKeepKeyed(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	KeepKeyed(p) // not there
	put(t, p, "KEY=magpie", 0o644)
	KeepKeyed(p)
	if m := modeOf(t, p); m != 0o644 {
		t.Fatalf("no key in it: %o", m)
	}
	put(t, p, "KEY=local-"+hex48, 0o644)
	KeepKeyed(p)
	if m := modeOf(t, p); m != 0o600 {
		t.Errorf("a key in it: %o, want 600", m)
	}
}

// A file the user gave another group stays that group's to read and
// write (Aside's models.json, #1499), and nobody else's.
func TestKeyedFileKeepsItsGroup(t *testing.T) {
	p := filepath.Join(t.TempDir(), "models.json")
	put(t, p, "{}", 0o664)
	groups, _ := os.Getgroups()
	for _, g := range groups {
		if g == os.Getgid() || os.Chown(p, -1, g) != nil {
			continue
		}
		if err := os.Chmod(p, 0o664); err != nil {
			t.Fatal(err)
		}
		if err := WriteAtomic(p, []byte("local-"+hex48)); err != nil {
			t.Fatal(err)
		}
		if m := modeOf(t, p); m != 0o660 {
			t.Errorf("group %d's file is %o, want 660", g, m)
		}
		return
	}
	t.Skip("this user has no second group")
}
