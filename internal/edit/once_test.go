package edit

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// writesOf counts what fn writes through this package, by the file's name.
func writesOf(t *testing.T, fn func() error) map[string]int {
	t.Helper()
	n := map[string]int{}
	if err := Filtered(func(p string, b []byte) []byte { n[filepath.Base(p)]++; return b }, fn); err != nil {
		t.Fatal(err)
	}
	return n
}

// Several edits of a file, of every kind this package has, end as one
// write, with the text the same edits made one by one leave.
func TestOnceWritesOnce(t *testing.T) {
	for _, c := range []struct {
		name, had string
		edits     func(file string) error
	}{
		{"a.json", "{\n  // mine\n  \"keep\": 1,\n  \"old\": true\n}\n", func(f string) error {
			if err := SetJSON(f, KV{"model", "x"}); err != nil {
				return err
			}
			if v, _ := GetJSON(f, "model"); v != "x" || !HasJSON(f, "model") {
				t.Errorf("read back %q", v)
			}
			if err := SetJSON(f, KV{"p.magpie.url", "u"}); err != nil {
				return err
			}
			return DelJSON(f, "old")
		}},
		{"a.toml", "# mine\nmodel = \"a\"\n\n[p.old]\nk = 1\n", func(f string) error {
			if err := SetTOMLTop(f, KV{"model", "x"}); err != nil {
				return err
			}
			if v, _ := GetTOMLTop(f, "model"); v != "x" {
				t.Errorf("read back %q", v)
			}
			if err := SetTOMLKey(f, "p.magpie", "url", "u"); err != nil {
				return err
			}
			if m, err := GetTOMLTable(f, "p.magpie"); err != nil || m["url"] != "u" {
				t.Errorf("read back %v %v", m, err)
			}
			if err := SetTOMLKey(f, "p.magpie", "n", Raw("3")); err != nil {
				return err
			}
			names, err := TOMLTables(f)
			if err != nil || !slices.Contains(names, "p.magpie") {
				t.Errorf("tables %q %v", names, err)
			}
			return SetTOMLTablesMatching(f, []string{"p.old"}, nil, nil)
		}},
		{"a.yaml", "# mine\nmodel: a\nold: 1\n", func(f string) error {
			if err := SetYAML(f, KV{"model", "x"}); err != nil {
				return err
			}
			if v, _ := GetYAML(f, "model"); v != "x" {
				t.Errorf("read back %q", v)
			}
			if err := SetYAML(f, KV{"p.url", "u"}); err != nil {
				return err
			}
			if v, _ := GetYAML(f, "p.url"); v != "u" {
				t.Errorf("read back %q", v)
			}
			return DelYAML(f, "old")
		}},
		{".env", "# mine\nA=1\nOLD=2\n", func(f string) error {
			if err := SetEnvFile(f, KV{"B", "x"}); err != nil {
				return err
			}
			if v, _ := GetEnvFile(f, "B"); v != "x" {
				t.Errorf("read back %q", v)
			}
			if err := SetEnvFile(f, KV{"C", "y"}); err != nil {
				return err
			}
			return DelEnvFile(f, "OLD")
		}},
	} {
		for _, form := range []struct {
			name string
			of   func(string) string
		}{
			{"LF", func(s string) string { return s }},
			{"CRLF", func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }},
			{"BOM", func(s string) string { return "\ufeff" + s }},
			{"missing", nil},
		} {
			t.Run(c.name+" "+form.name, func(t *testing.T) {
				one, many := filepath.Join(t.TempDir(), c.name), filepath.Join(t.TempDir(), c.name)
				if form.of != nil {
					for _, p := range []string{one, many} {
						if err := os.WriteFile(p, []byte(form.of(c.had)), 0o600); err != nil {
							t.Fatal(err)
						}
					}
				}
				if n := writesOf(t, func() error { return c.edits(many) }); n[c.name] < 2 {
					t.Fatalf("one by one: %v writes, so this shows nothing", n)
				}
				n := writesOf(t, func() error {
					return Once(one, func(f string) error {
						if err := c.edits(f); err != nil {
							return err
						}
						b, err := os.ReadFile(one)
						if form.of == nil {
							if !errors.Is(err, fs.ErrNotExist) {
								t.Errorf("made before the last edit: %q %v", b, err)
							}
						} else if err != nil || string(b) != form.of(c.had) {
							t.Errorf("changed before the last edit: %q %v", b, err)
						}
						return nil
					})
				})
				if len(n) != 1 || n[c.name] != 1 {
					t.Errorf("writes: %v", n)
				}
				got, err := os.ReadFile(one)
				want, werr := os.ReadFile(many)
				if err != nil || werr != nil || string(got) != string(want) {
					t.Errorf("in one write:\n%q %v\none by one:\n%q %v", got, err, want, werr)
				}
				if st, err := os.Stat(one); err == nil && form.of != nil && runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
					t.Errorf("mode %v", st.Mode())
				}
				if ents, _ := os.ReadDir(filepath.Dir(one)); len(ents) != 1 {
					t.Errorf("left beside it: %v", ents)
				}
			})
		}
	}
}

// What Once does to the file when fn removes it, writes nothing, or fails.
func TestOnceEnds(t *testing.T) {
	boom := errors.New("boom")
	set := func(f string) error { return SetJSON(f, KV{"k", 1}) }
	for _, c := range []struct {
		name, had string // had "-": no file
		fn        func(f string) error
		want      string // "-": no file
		err       error
	}{
		{"removed", `{"a":1}`, func(f string) error { return errors.Join(set(f), Remove(f)) }, "-", nil},
		{"removed and written again", `{"a":1}`, func(f string) error { return errors.Join(Remove(f), WriteAtomic(f, []byte("{}"))) }, "{}", nil},
		{"made and removed", "-", func(f string) error { return errors.Join(set(f), Remove(f)) }, "-", nil},
		{"nothing edited", `{"a":1}`, func(string) error { return nil }, `{"a":1}`, nil},
		{"nothing made", "-", func(string) error { return nil }, "-", nil},
		{"left with no text", `{"a":1}`, func(f string) error { return WriteAtomic(f, nil) }, "", nil},
		{"had no text", "", set, "{\n  \"k\": 1\n}\n", nil},
		{"failed", `{"a":1}`, func(f string) error { return errors.Join(set(f), boom) }, `{"a":1}`, boom},
		{"failed, none there", "-", func(f string) error { return errors.Join(set(f), boom) }, "-", boom},
	} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "a.json")
			if c.had != "-" {
				if err := os.WriteFile(path, []byte(c.had), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := Once(path, c.fn); !errors.Is(err, c.err) {
				t.Fatalf("error %v, want %v", err, c.err)
			}
			b, err := os.ReadFile(path)
			if c.want == "-" {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("still there: %q %v", b, err)
				}
			} else if err != nil || string(b) != c.want {
				t.Errorf("%q %v, want %q", b, err, c.want)
			}
			left := 0
			drafts.Range(func(any, any) bool { left++; return true })
			if left != 0 {
				t.Errorf("%d drafts kept", left)
			}
		})
	}
}

// An edit refused inside Once says the file it is about, and what was
// wrong with it can still be asked.
func TestOnceErrorNamesTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.toml")
	const bad = "model = \"a\n[p]\n"
	if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	set := func(f string) error { return SetTOMLKey(f, "p", "k", "v") }
	plain := set(path)
	if plain == nil {
		t.Fatal("the edit isn't refused, so this shows nothing")
	}
	err := Once(path, func(f string) error {
		if e := set(f); e != nil {
			return e
		}
		return set(f)
	})
	if err == nil || err.Error() != plain.Error() {
		t.Errorf("in one write: %v\none by one: %v", err, plain)
	}
	if b, _ := os.ReadFile(path); string(b) != bad {
		t.Errorf("written: %q", b)
	}
	err = Once(path, func(f string) error { return &fs.PathError{Op: "open", Path: f, Err: fs.ErrPermission} })
	if err == nil || strings.Contains(err.Error(), draftMark) || !strings.Contains(err.Error(), path) || !errors.Is(err, fs.ErrPermission) {
		t.Errorf("error %q", err)
	}
}

// A file reached through a link is written where it is, and the link
// stays; so do both names of a hard link.
func TestOnceThroughLinks(t *testing.T) {
	for name, link := range map[string]func(string, string) error{"symlink": os.Symlink, "hard link": os.Link} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			real, path := filepath.Join(dir, "real.json"), filepath.Join(dir, "a.json")
			if err := os.WriteFile(real, []byte(`{"a":1}`), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := link(real, path); err != nil {
				t.Skip(err)
			}
			err := Once(path, func(f string) error { return errors.Join(SetJSON(f, KV{"b", 2}), DelJSON(f, "a")) })
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{real, path} {
				if HasJSON(p, "a") || !HasJSON(p, "b") {
					b, _ := os.ReadFile(p)
					t.Errorf("%s: %s", p, b)
				}
			}
			if (name == "symlink") != IsLink(path) {
				t.Error("the link is gone")
			}
		})
	}
}

// One change made of others, each a Once of its own, is one write too.
func TestOnceInOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.json")
	n := writesOf(t, func() error {
		return Once(path, func(f string) error {
			for _, k := range []string{"a", "b"} {
				if err := Once(f, func(f string) error { return errors.Join(SetJSON(f, KV{k, 1}), SetJSON(f, KV{k + "2", 1})) }); err != nil {
					return err
				}
			}
			if !HasJSON(f, "a") || !HasJSON(f, "b2") {
				t.Error("the inner changes aren't in the outer's")
			}
			return nil
		})
	})
	if n["a.json"] != 1 || len(n) != 1 {
		t.Errorf("writes: %v", n)
	}
}
