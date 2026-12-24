package edit

import (
	"bytes"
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

// A change to several files writes each once, in the order they are named,
// with nothing written while it is being made. One that can't be written
// puts back those written before it, one made for the change taken away
// again, and those after it aren't written.
func TestOnceEach(t *testing.T) {
	dir := t.TempDir()
	path := func(n string) string { return filepath.Join(dir, n) }
	paths := []string{path("b.json"), path("a.json"), path("same.json"), path("new.json")}
	had := map[string]string{"a.json": `{"a":1}`, "b.json": `{"b":1}`, "same.json": `{"s":1}`}
	for n, text := range had {
		if err := os.WriteFile(path(n), []byte(text), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	unchanged := func(when string) {
		t.Helper()
		for n, text := range had {
			if b, _ := os.ReadFile(path(n)); string(b) != text {
				t.Errorf("%s: %s is %s", when, n, b)
			}
		}
		if _, err := os.Stat(path("new.json")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: new.json: %v", when, err)
		}
	}
	change := func(files []string) error {
		err := errors.Join(SetJSON(files[1], KV{"x", 1}), SetJSON(files[0], KV{"x", 1}), SetJSON(files[3], KV{"x", 1}), SetJSON(files[1], KV{"y", 2}))
		if _, ok := GetJSON(files[2], "s"); !ok {
			t.Error("the change can't read the file it leaves alone")
		}
		unchanged("while it is made")
		return err
	}
	fail := errors.New("no")
	if err := OnceEach(paths, func(files []string) error { return errors.Join(change(files), fail) }, nil); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	unchanged("given up")

	// the last can't be written: something is in the way of its folder
	blocked := append(slices.Clone(paths), filepath.Join(dir, "sub", "z.json"))
	if err := OnceEach(blocked, func(files []string) error {
		if err := os.WriteFile(path("sub"), nil, 0o644); err != nil {
			return err
		}
		return errors.Join(change(files[:4]), SetJSON(files[4], KV{"x", 1}))
	}, nil); err == nil {
		t.Fatal("the last file was written, so this shows nothing")
	}
	unchanged("the last not written")

	var order []string
	if err := Filtered(func(p string, b []byte) []byte { order = append(order, filepath.Base(p)); return b }, func() error {
		return OnceEach(paths, change, nil)
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(order, []string{"b.json", "a.json", "new.json"}) {
		t.Errorf("wrote %v", order)
	}
	if b, _ := os.ReadFile(path("a.json")); !strings.Contains(string(b), `"x"`) || !strings.Contains(string(b), `"y"`) {
		t.Errorf("a.json is %s", b)
	}
}

// What a change takes away with RemoveLast goes from the disk after the
// files it writes, the last first: the config that named it is written
// without the name before it is gone.
func TestOnceEachRemovesLast(t *testing.T) {
	dir := t.TempDir()
	list, other, config := filepath.Join(dir, "list.json"), filepath.Join(dir, "other.json"), filepath.Join(dir, "config.toml")
	put := func() {
		t.Helper()
		for p, text := range map[string]string{list: `{"l":1}`, other: `{"o":1}`, config: "list = \"list.json\"\n"} {
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	put()
	there := func() string {
		var out []string
		for _, p := range []string{list, other} {
			if _, err := os.Lstat(p); err == nil {
				out = append(out, filepath.Base(p))
			}
		}
		return strings.Join(out, " ")
	}
	drop := func(files []string) error {
		if err := errors.Join(RemoveLast(files[0]), RemoveLast(files[1])); err != nil {
			return err
		}
		if !Gone(files[0]) || Gone(files[2]) || Gone(list) {
			t.Errorf("gone, as the change has it: %v, config %v, on the disk %v", Gone(files[0]), Gone(files[2]), Gone(list))
		}
		return SetTOMLTop(files[2], KV{"list", nil})
	}
	var at string
	if err := Filtered(func(p string, b []byte) []byte { at = there(); return b }, func() error {
		return OnceEach([]string{list, other, config}, drop, nil)
	}); err != nil {
		t.Fatal(err)
	}
	if at != "list.json other.json" || there() != "" {
		t.Errorf("with the config written: %q; at the end: %q", at, there())
	}

	// a file taken away and made again in the same change is written
	put()
	if err := OnceEach([]string{list, config}, func(files []string) error {
		return errors.Join(RemoveLast(files[0]), WriteAtomic(files[0], []byte(`{"l":2}`)))
	}, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(list); string(b) != `{"l":2}` {
		t.Errorf("made again: %q", b)
	}

	// a link goes itself, a dangling one too; what it names stays
	aim, link := filepath.Join(dir, "aim.json"), filepath.Join(dir, "link.json")
	if err := os.WriteFile(aim, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{aim, filepath.Join(dir, "none.json")} {
		if err := os.Symlink(to, link); err != nil {
			t.Skip(err)
		}
		if err := OnceEach([]string{link, config}, func(files []string) error { return RemoveLast(files[0]) }, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(link); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the link to %s is left: %v", filepath.Base(to), err)
		}
	}
	if _, err := os.Stat(aim); err != nil {
		t.Errorf("what it named: %v", err)
	}
}

// ReadNow of a file a change edits is what the change has written so far.
func TestReadNowOfADraft(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.json")
	parse := func(b []byte) (string, error) { return string(b), nil }
	if err := Once(path, func(file string) error {
		if _, err := ReadNow("test", file, parse); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a file not there: %v", err)
		}
		for _, want := range []string{"1", "2"} {
			if err := WriteAtomic(file, []byte(want)); err != nil {
				return err
			}
			for range 2 {
				if got, err := ReadNow("test", file, parse); got != want || err != nil {
					t.Errorf("read %q, %v; want %s", got, err, want)
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadNow("test", path, parse); got != "2" || err != nil {
		t.Errorf("read %q, %v", got, err)
	}
}

// A change reads its file with the parse and the text kept of it, not made
// again: a sync with nothing to change parsed a config of 11k tables and
// copied it several times over each time.
func TestOnceReadsWhatIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	top := func(file, key, want string) {
		t.Helper()
		if v, _ := GetTOMLTop(file, key); v != want {
			t.Errorf("%s is %q, want %q", key, v, want)
		}
	}
	const text = "model = \"a\"\neffort = \"low\"\n\n[tools]\nweb = \"on\"\n"
	write(text)
	top(path, "model", "a")
	if err := Once(path, func(file string) error {
		n := tomlParses.Load()
		top(file, "effort", "low")
		if tools, _ := GetTOMLTable(file, "tools"); tools["web"] != "on" {
			t.Errorf("tools: %v", tools)
		}
		if WrittenSince(file) {
			t.Error("nothing wrote it")
		}
		if got := tomlParses.Load() - n; got != 0 {
			t.Errorf("read, the file is parsed %d times more", got)
		}
		// what Read gives is the caller's own
		mine, _ := Read(file)
		mine[0] = 'M'
		top(file, "model", "a")
		if err := SetTOMLTop(file, KV{"model", "b"}); err != nil {
			return err
		}
		top(file, "model", "b")
		top(path, "model", "a")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, path), strings.Replace(text, `"a"`, `"b"`, 1); got != want {
		t.Errorf("written %q, want %q", got, want)
	}

	// written while the change goes on, the change still reads what it began with
	write(text)
	if err := Once(path, func(file string) error {
		write("model = \"theirs\"\n")
		top(file, "model", "a")
		top(file, "effort", "low")
		top(path, "model", "theirs")
		if !WrittenSince(file) {
			t.Error("written since, it isn't said so")
		}
		write(text)
		if WrittenSince(file) {
			t.Error("it says what it said")
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		if !WrittenSince(file) {
			t.Error("gone, it isn't said so")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := Once(path, func(file string) error {
		if WrittenSince(file) {
			t.Error("there was none, and is none")
		}
		write("")
		if !WrittenSince(file) {
			t.Error("made, it isn't said so")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A file marked Private is made for its user alone, with the folder it
// needs, and one that is there keeps its mode.
func TestOncePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no such modes there")
	}
	home := t.TempDir()
	mode := func(p string) os.FileMode {
		t.Helper()
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return st.Mode().Perm()
	}
	set := func(file string) error {
		defer Private(file)
		return SetJSON(file, KV{Path: "key", Value: "k"})
	}
	alone, inner, open := filepath.Join(home, "a", "s.json"), filepath.Join(home, "b", "s.json"), filepath.Join(home, "c.json")
	if err := os.WriteFile(open, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		Once(alone, set),
		Once(inner, func(file string) error { return Once(file, set) }),
		Once(open, set),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for p, want := range map[string]os.FileMode{
		alone: 0o600, filepath.Dir(alone): 0o700,
		inner: 0o600, filepath.Dir(inner): 0o700,
		open: 0o644,
	} {
		if got := mode(p); got != want {
			t.Errorf("%s is %o, want %o", p, got, want)
		}
	}
}

// A change whose last file can't be written is taken back out of the ones
// written before it, each only while it says exactly what it was given: one
// another app wrote meanwhile stays as that app left it, told as such, and
// with it those before it, which it may name.
func TestOnceEachPutsBackItsOwn(t *testing.T) {
	const a, b, c, z = `{"a":1}`, `{"b":1}`, `{"c":1}`, `{"z":1}`
	for _, tc := range []struct {
		name      string
		meanwhile func(path func(string) string) error // with the last about to be written
		want      map[string]string                    // "" for one not there; what isn't named is as it was
		left      string
	}{
		{name: "nothing else wrote"},
		{"the first written by its app", func(path func(string) string) error {
			return os.WriteFile(path("a.json"), []byte(`{"a":1,"x":1,"app":1}`), 0o640)
		}, map[string]string{"a.json": `{"a":1,"x":1,"app":1}`}, "a.json"},
		{"the third written by its app", func(path func(string) string) error {
			return os.WriteFile(path("c.json"), []byte(`{"app":1}`), 0o640)
		}, map[string]string{"a.json": "changed", "new.json": "changed", "c.json": `{"app":1}`}, "c.json"},
		{"the third deleted by its app", func(path func(string) string) error {
			return os.Remove(path("c.json"))
		}, map[string]string{"a.json": "changed", "new.json": "changed", "c.json": ""}, "c.json"},
		{"the new one deleted already", func(path func(string) string) error {
			return os.Remove(path("new.json"))
		}, nil, ""},
		{"the first as it was already", func(path func(string) string) error {
			return os.WriteFile(path("a.json"), []byte(a), 0o640)
		}, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := func(n string) string { return filepath.Join(dir, n) }
			// a.json is a link into another folder, b.json has a second name
			had := map[string]string{"dot/a.json": a, "b.json": b, "c.json": c, "z.json": z}
			if err := os.Mkdir(path("dot"), 0o755); err != nil {
				t.Fatal(err)
			}
			for n, text := range had {
				if err := os.WriteFile(path(n), []byte(text), 0o640); err != nil {
					t.Fatal(err)
				}
			}
			if err := errors.Join(os.Symlink(path("dot/a.json"), path("a.json")), os.Link(path("b.json"), path("b2.json"))); err != nil {
				t.Skip(err)
			}
			real, err := filepath.EvalSymlinks(path("z.json"))
			if err != nil {
				t.Fatal(err)
			}
			names := []string{"a.json", "new.json", "b.json", "c.json", "z.json"}
			var paths []string
			for _, n := range names {
				paths = append(paths, path(n))
			}
			changed := map[string]string{}
			err = Filtered(func(p string, data []byte) []byte {
				if p == real {
					for _, n := range names[:4] {
						text, _ := os.ReadFile(path(n))
						changed[n] = string(text)
					}
					if tc.meanwhile != nil {
						if err := tc.meanwhile(path); err != nil {
							t.Error(err)
						}
					}
					// a folder is in the way until it has been tried
					if err := errors.Join(os.Rename(path("z.json"), path("held")), os.Mkdir(path("z.json"), 0o755)); err != nil {
						t.Error(err)
					}
				}
				if bytes.Contains(data, []byte(`"x"`)) {
					data = append(data, '\n', '\n') // what is written isn't what the change made
				}
				return data
			}, func() error {
				return OnceEach(paths, func(files []string) error {
					var errs []error
					for _, f := range files {
						errs = append(errs, SetJSON(f, KV{"x", 1}))
					}
					return errors.Join(errs...)
				}, nil)
			})
			if err == nil || len(changed) != 4 || changed["new.json"] == "" || !strings.Contains(changed["a.json"], `"x"`) {
				t.Fatalf("the last was written, or the others not before it: %v, %v", err, changed)
			}
			var is *LeftError
			if tc.left == "" && errors.As(err, &is) || tc.left != "" && (!errors.As(err, &is) || filepath.Base(is.Path) != tc.left || is.Err != nil) {
				t.Errorf("the error: %v; want one that leaves %q", err, tc.left)
			}
			if err := errors.Join(os.Remove(path("z.json")), os.Rename(path("held"), path("z.json"))); err != nil {
				t.Fatal(err)
			}
			was := map[string]string{"a.json": a, "new.json": "", "b.json": b, "c.json": c, "z.json": z}
			if tc.left == "c.json" { // those before it are left as well
				tc.want["b.json"] = "changed"
			}
			for n, want := range was {
				if w, ok := tc.want[n]; ok {
					want = w
				}
				if want == "changed" {
					want = changed[n]
				}
				got, err := os.ReadFile(path(n))
				if string(got) != want || (err == nil) != (want != "") {
					t.Errorf("%s is %q (%v), want %q", n, got, err, want)
				}
				if st, err := os.Stat(path(n)); err == nil && runtime.GOOS != "windows" && n != "new.json" && st.Mode().Perm() != 0o640 {
					t.Errorf("%s is %v", n, st.Mode())
				}
			}
			if !IsLink(path("a.json")) {
				t.Error("a.json is no link any more")
			}
			if one, two := readText(t, path("b.json")), readText(t, path("b2.json")); one != two {
				t.Errorf("b.json's two names say %q and %q", one, two)
			}
		})
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
	}
	return string(b)
}

// What a write in place leaves when it stops part way is told from what
// another app wrote.
func TestPartWritten(t *testing.T) {
	for _, tc := range []struct {
		now, data, had string
		want           bool
	}{
		{"new", "new", "old text", false}, // whole, but had's end not cut off: that isn't in place's order
		{"new text", "new", "old text", true},
		{"nld text", "new", "old text", true},
		{"old text", "new", "old text", true},
		{"newer", "newer still", "old", true},
		{"mine", "new", "old text", false},
		{"new text and mine", "new", "old text", false},
		{"", "new", "old", false},
	} {
		if got := partWritten([]byte(tc.now), []byte(tc.data), []byte(tc.had)); got != tc.want {
			t.Errorf("%q, writing %q over %q: %v", tc.now, tc.data, tc.had, got)
		}
	}
}

// A file whose own write failed gets its text back when it holds the
// change or a part of it, and is left when it holds none: another app's.
func TestTakeBackOfAFailedWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.json")
	for now, want := range map[string]string{
		"new text and more": "old text", // written whole
		"new text":          "old text", // the head of it
		"old text":          "old text", // nothing
		"the app's own":     "the app's own",
		"":                  "",
	} {
		if err := os.WriteFile(path, []byte(now), 0o644); err != nil {
			t.Fatal(err)
		}
		c := &change{name: path, path: path, was: true, had: []byte("old text"), mode: 0o644, wrote: []byte("new text and more"), failed: true}
		if err := c.takeBack(); err != nil {
			t.Errorf("%q: %v", now, err)
		}
		if got := readText(t, path); got != want {
			t.Errorf("%q was made %q, want %q", now, got, want)
		}
	}
}

// still is asked before each write, and its no ends the change there, the
// ones written put back.
func TestOnceEachStill(t *testing.T) {
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "a.json"), filepath.Join(dir, "same.json"), filepath.Join(dir, "b.json"), filepath.Join(dir, "c.json")}
	for _, p := range paths {
		if err := os.WriteFile(p, []byte(`{"was":1}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	no := errors.New("no")
	for stop, want := range [][]int{{0}, {0, 2}, {0, 2}, {0, 2, 3}, {0, 2, 3}} {
		var asked []int
		n := writesOf(t, func() error {
			err := OnceEach(paths, func(files []string) error {
				return errors.Join(SetJSON(files[0], KV{"x", 1}), SetJSON(files[2], KV{"x", 1}), SetJSON(files[3], KV{"x", 1}))
			}, func(i int) error {
				asked = append(asked, i)
				if text := readText(t, paths[i]); text != `{"was":1}` {
					t.Errorf("asked of %s with %s in it", filepath.Base(paths[i]), text)
				}
				if i >= stop && stop < 4 {
					return no
				}
				return nil
			})
			if stop < 4 && !errors.Is(err, no) || stop == 4 && err != nil {
				t.Errorf("stopped at %d: %v", stop, err)
			}
			return nil
		})
		if !slices.Equal(asked, want) {
			t.Errorf("stopped at %d: asked of %v, want %v", stop, asked, want)
		}
		if stop < 4 {
			for _, p := range paths {
				if text := readText(t, p); text != `{"was":1}` {
					t.Errorf("stopped at %d: %s is %s", stop, filepath.Base(p), text)
				}
			}
			if n["c.json"] != 0 {
				t.Errorf("stopped at %d: c.json written", stop)
			}
		}
	}
}

// A file of magpie's own that can't be deleted after the config that named
// it is written fails nothing: nothing names it any more. One taken away in
// its turn (RemoveName) fails the change, and comes back, a link as a link,
// when a later file can't be written.
func TestOnceEachRemovals(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder nothing can be deleted from")
	}
	dir := t.TempDir()
	shut, list, config := filepath.Join(dir, "shut"), filepath.Join(dir, "shut", "list.json"), filepath.Join(dir, "config.toml")
	if err := errors.Join(os.Mkdir(shut, 0o755), os.WriteFile(list, []byte("{}"), 0o644), os.WriteFile(config, []byte("list = 1\n"), 0o644), os.Chmod(shut, 0o500)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(shut, 0o755) })
	edits := func(remove func(string) error) func(files []string) error {
		return func(files []string) error {
			return errors.Join(DelTOMLTop(files[0], "list"), remove(files[1]))
		}
	}
	if err := OnceEach([]string{config, list}, edits(RemoveName), nil); err == nil {
		t.Error("the list can't be deleted, and nothing was said")
	}
	if got := readText(t, config); got != "list = 1\n" {
		t.Errorf("config.toml is %q", got)
	}
	if err := OnceEach([]string{config, list}, edits(RemoveLast), nil); err != nil {
		t.Error(err)
	}
	if got := readText(t, config); strings.Contains(got, "list") {
		t.Errorf("config.toml is %q", got)
	}

	aim, link, bad := filepath.Join(dir, "aim.json"), filepath.Join(dir, "link.json"), filepath.Join(shut, "bad.json")
	if err := errors.Join(os.WriteFile(aim, []byte(`{"aim":1}`), 0o644), os.Symlink("aim.json", link)); err != nil {
		t.Fatal(err)
	}
	if err := OnceEach([]string{link, bad}, func(files []string) error {
		return errors.Join(RemoveName(files[0]), SetJSON(files[1], KV{"x", 1}))
	}, nil); err == nil {
		t.Fatal("bad.json was written, so this shows nothing")
	}
	if to, err := os.Readlink(link); to != "aim.json" {
		t.Errorf("the link names %q (%v)", to, err)
	}
	if got := readText(t, aim); got != `{"aim":1}` {
		t.Errorf("what it names is %s", got)
	}
}
