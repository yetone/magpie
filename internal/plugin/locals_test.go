package plugin

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// localHome gives the test a computer of its own: magpie's folders under a
// new home, no plugin on the list. use goes back to one made before.
func localHome(t *testing.T) (dir string, use func()) {
	t.Helper()
	dir = t.TempDir()
	use = func() {
		t.Setenv("HOME", dir)
		t.Setenv("USERPROFILE", dir)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
		t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	}
	use()
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(Settle)
	return dir, use
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, s := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func readTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(root, p)
		out[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return out
}

func localsNow(t *testing.T) []LocalHere {
	t.Helper()
	out, err := Locals("computer-a")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func oneLocal(t *testing.T) LocalHere {
	t.Helper()
	ls := localsNow(t)
	if len(ls) != 1 {
		t.Fatalf("%d local plugins, want one: %+v", len(ls), ls)
	}
	return ls[0]
}

func names(files map[string][]byte) []string { return slices.Sorted(maps.Keys(files)) }

// A plugin added by its folder is read as its source: what it is built
// from, without its dependencies, its repository, what it writes as it
// runs, and any file that holds secrets by its name, which is named.
func TestLocalsReadsTheSource(t *testing.T) {
	home, _ := localHome(t)
	dir := filepath.Join(home, "code", "greeter")
	writeTree(t, dir, map[string]string{
		"package.json":              `{"name":"opencode-greeter","main":"index.ts"}`,
		"index.ts":                  `import { hi } from "./lib/hi"`,
		"lib/hi.ts":                 "export const hi = 1",
		"lib/credentials.ts":        "export const from = 'the keychain'",
		"config.json":               `{"a":1}`,
		"dist/index.js":             "built",
		"node_modules/zod/index.js": "zod",
		".git/config":               "[core]",
		".venv/x.py":                "x",
		"cache/CACHEDIR.TAG":        "Signature",
		"cache/big":                 "cached",
		"debug.log":                 "log",
		"state.sqlite-wal":          "db",
		".DS_Store":                 "x",
		".env":                      "KEY=1",
		".env.example":              "KEY=",
		"conf/credentials.json":     `{"key":"s"}`,
		"server.pem":                "-----",
	})
	secret := filepath.Join(home, "outside.ts")
	writeTree(t, home, map[string]string{"outside.ts": "mine"})
	if err := os.Symlink(secret, filepath.Join(dir, "link.ts")); err != nil && runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	before := readTree(t, dir)
	at := time.Date(2026, 12, 1, 2, 3, 4, 5, time.UTC)
	if err := save(List{Plugins: []Entry{{Spec: "opencode-npm@1.0.0"}, {Spec: dir, Off: true, AddedAt: at, Options: map[string]any{"n": 1}}}}); err != nil {
		t.Fatal(err)
	}
	h := oneLocal(t)
	if h.Err != nil || h.TooBig {
		t.Fatalf("%+v", h)
	}
	if got, want := names(h.Files), []string{".env.example", "config.json", "dist/index.js", "index.ts", "lib/credentials.ts", "lib/hi.ts", "package.json"}; !slices.Equal(got, want) {
		t.Errorf("carried %q, want %q", got, want)
	}
	if want := []string{".env", "conf/credentials.json", "server.pem"}; !slices.Equal(h.Secret, want) {
		t.Errorf("left out as secrets %q, want %q", h.Secret, want)
	}
	if want := []string{"link.ts"}; runtime.GOOS != "windows" && !slices.Equal(h.Skipped, want) {
		t.Errorf("left out as links %q, want %q", h.Skipped, want)
	}
	if h.Name != "opencode-greeter" || h.Folder != "greeter" || !h.Off || h.Computer != "computer-a" || h.Got || h.Spec != dir {
		t.Errorf("read as %+v", h)
	}
	if again := oneLocal(t); again.ID != h.ID || again.Sum() != h.Sum() {
		t.Error("read again, it is another plugin")
	}
	// removed and added again is another plugin: the removal is of the first
	if err := save(List{Plugins: []Entry{{Spec: dir, AddedAt: at.Add(time.Second)}}}); err != nil {
		t.Fatal(err)
	}
	if again := oneLocal(t); again.ID == h.ID {
		t.Error("added again, it has the id it had before it was removed")
	}
	if !reflect.DeepEqual(readTree(t, dir), before) {
		t.Error("reading it changed the folder")
	}
}

// What can't be read is unknown, never a plugin with less in it, and a
// list that can't be read is no answer at all.
func TestLocalsUnread(t *testing.T) {
	home, _ := localHome(t)
	dir := filepath.Join(home, "p")
	writeTree(t, dir, map[string]string{"index.ts": "1", "lib/a.ts": "2"})
	if err := save(List{Plugins: []Entry{{Spec: dir}, {Spec: filepath.Join(home, "gone")}}}); err != nil {
		t.Fatal(err)
	}
	ls := localsNow(t)
	if len(ls) != 2 || ls[0].Err != nil || ls[1].Err == nil || ls[1].Files != nil {
		t.Fatalf("a folder that isn't there: %+v", ls)
	}
	if runtime.GOOS != "windows" && os.Getuid() != 0 {
		for _, p := range []string{filepath.Join(dir, "lib", "a.ts"), filepath.Join(dir, "lib")} {
			if err := os.Chmod(p, 0); err != nil {
				t.Fatal(err)
			}
			if h := localsNow(t)[0]; h.Err == nil || h.Files != nil {
				t.Errorf("%s unreadable: err %v, files %q", filepath.Base(p), h.Err, names(h.Files))
			}
			if err := os.Chmod(p, 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), []byte("{half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ls, err := Locals("computer-a"); err == nil {
		t.Fatalf("a list that can't be read gave %+v", ls)
	}
}

// A picture too big to carry stays and is named; a file of code that is,
// or a folder with more files than a plugin has, keeps the whole home.
func TestLocalsTooBig(t *testing.T) {
	home, _ := localHome(t)
	dir := filepath.Join(home, "p")
	big := strings.Repeat("x", maxLocalFile+1)
	writeTree(t, dir, map[string]string{"index.ts": "1", "film.mov": big})
	if err := save(List{Plugins: []Entry{{Spec: dir}}}); err != nil {
		t.Fatal(err)
	}
	if h := oneLocal(t); h.TooBig || !slices.Equal(h.Left, []string{"film.mov"}) || !slices.Equal(names(h.Files), []string{"index.ts"}) {
		t.Fatalf("a big picture: too big %v, left %q, files %q", h.TooBig, h.Left, names(h.Files))
	}
	writeTree(t, dir, map[string]string{"model.wasm": big})
	if h := oneLocal(t); !h.TooBig || h.Files != nil {
		t.Fatalf("big code: too big %v, files %q", h.TooBig, names(h.Files))
	}
	if err := os.Remove(filepath.Join(dir, "model.wasm")); err != nil {
		t.Fatal(err)
	}
	for i := range maxLocalFiles + 1 {
		if err := os.WriteFile(filepath.Join(dir, "n"+strings.Repeat("a", i%50)+string(rune('a'+i%26))+time.Duration(i).String()), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if h := oneLocal(t); !h.TooBig || h.Files != nil {
		t.Fatalf("too many files: too big %v, %d files", h.TooBig, len(h.Files))
	}
}

// A plugin that is one file goes with the files it imports, from the
// folder that holds them all, and with a package.json that says what it
// needs, as nothing else does there.
func TestLocalsOneFile(t *testing.T) {
	home, _ := localHome(t)
	writeTree(t, home, map[string]string{
		"code/tools/plug.ts":                     "import { z } from \"zod\"\nimport fs from 'node:fs'\nimport { s } from \"../shared/util.js\"\nexport default s",
		"code/shared/util.ts":                    "export { t as s } from './deep'",
		"code/shared/deep/index.ts":              "export const t = 1",
		"code/shared/private.ts":                 "not imported",
		"code/node_modules/zod/package.json":     `{"version":"3.2.1"}`,
		"code/tools/node_modules/x/package.json": `{"version":"9.9.9"}`,
	})
	spec := filepath.Join(home, "code", "tools", "plug.ts")
	if err := save(List{Plugins: []Entry{{Spec: spec}}}); err != nil {
		t.Fatal(err)
	}
	h := oneLocal(t)
	if h.Err != nil {
		t.Fatal(h.Err)
	}
	if want := []string{"package.json", "shared/deep/index.ts", "shared/util.ts", "tools/plug.ts"}; !slices.Equal(names(h.Files), want) || h.Entry != "tools/plug.ts" || h.Name != "plug.ts" {
		t.Fatalf("carried %q by %q as %q, want %q", names(h.Files), h.Entry, h.Name, want)
	}
	if s := string(h.Files["package.json"]); !strings.Contains(s, `"zod": "3.2.1"`) || strings.Contains(s, "9.9.9") {
		t.Fatalf("package.json %s", s)
	}
}

func local(id string, files map[string]string) Local {
	l := Local{ID: strings.Repeat(id, 16), Computer: "computer-b", Name: "greeter", Files: map[string][]byte{}}
	for rel, s := range files {
		l.Files[rel] = []byte(s)
	}
	return l
}

func putLocal(t *testing.T, l Local, force bool) bool {
	t.Helper()
	added, err := PutLocal(context.Background(), l, force)
	if err != nil {
		t.Fatal(err)
	}
	return added
}

// Another computer's plugin gets a folder of its own in magpie's, and a
// newer version of it takes that one's place there: files that are gone
// go, ones the plugin wrote itself stay, and so do the switch and the
// options this computer gave it.
func TestPutLocal(t *testing.T) {
	localHome(t)
	l := local("a", map[string]string{"index.ts": "1", "old/x.ts": "x", "run.sh": "#!/bin/sh", "state.json": "{}"})
	l.Exec, l.Options = []string{"run.sh"}, map[string]any{"n": float64(1)}
	if !putLocal(t, l, false) {
		t.Error("not said to be new on the list")
	}
	root := filepath.Join(Dir(), "synced", l.ID, "greeter")
	if got := Load().Plugins; len(got) != 1 || got[0].Spec != root || got[0].Off || got[0].Options["n"] != float64(1) || got[0].AddedAt.IsZero() {
		t.Fatalf("on the list as %+v", got)
	}
	if fi, err := os.Stat(filepath.Join(root, "run.sh")); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm()&0o100 == 0 {
		t.Errorf("run.sh %v %v, want it to run", fi, err)
	}
	h := oneLocal(t)
	if !h.Got || !h.Whole || h.Done != l.Sum() || h.Sum() != l.Sum() || len(h.Edited) > 0 || h.Computer != "computer-b" {
		t.Fatalf("read back as %+v, sum %s want %s", h, h.Sum(), l.Sum())
	}
	if putLocal(t, l, false) {
		t.Error("the same again is new on the list")
	}

	if err := SetOff(root, true); err != nil {
		t.Fatal(err)
	}
	writeTree(t, root, map[string]string{"state.json": `{"runs":2}`, "cache.json": "its own"})
	next := local("a", map[string]string{"index.ts": "2", "run.sh": "#!/bin/sh", "state.json": `{"v":2}`, "new.ts": "n"})
	next.Options = map[string]any{"n": float64(2)}
	if putLocal(t, next, false) {
		t.Error("a newer version is new on the list")
	}
	want := map[string]string{"index.ts": "2", "run.sh": "#!/bin/sh", "state.json": `{"runs":2}`, "new.ts": "n", "cache.json": "its own"}
	if got := readTree(t, root); !maps.Equal(got, want) {
		t.Errorf("files %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(root, "old")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the empty folder of a file that is gone: %v", err)
	}
	if got := Load().Plugins; len(got) != 1 || !got[0].Off || got[0].Options["n"] != float64(1) {
		t.Errorf("on the list as %+v, want it off with this computer's options", got)
	}
	if h := oneLocal(t); h.Done != next.Sum() || h.Whole || len(h.Edited) > 0 {
		t.Errorf("done %v whole %v edited %q", h.Done == next.Sum(), h.Whole, h.Edited)
	}
}

// A copy whose code was changed here is never written over by itself; when
// the user asks for the synced one, theirs is kept first.
func TestPutLocalEdited(t *testing.T) {
	localHome(t)
	l := local("a", map[string]string{"index.ts": "1", "lib/a.ts": "a", "gone.ts": "g"})
	putLocal(t, l, false)
	root := filepath.Join(Dir(), "synced", l.ID, "greeter")
	writeTree(t, root, map[string]string{"index.ts": "mine", "new.ts": "my new one"})
	if err := os.Remove(filepath.Join(root, "gone.ts")); err != nil {
		t.Fatal(err)
	}
	if h := oneLocal(t); h.Whole || !slices.Equal(h.Edited, []string{"gone.ts", "index.ts"}) {
		t.Fatalf("whole %v, edited %q", h.Whole, h.Edited)
	}
	before := readTree(t, root)
	next := local("a", map[string]string{"index.ts": "2", "lib/a.ts": "b", "new.ts": "theirs", "gone.ts": "g"})
	if _, err := PutLocal(context.Background(), next, false); !errors.Is(err, ErrEdited) {
		t.Fatalf("put over a changed copy: %v", err)
	}
	if got := readTree(t, root); !maps.Equal(got, before) {
		t.Fatalf("a changed copy was written to: %q", got)
	}
	if h := oneLocal(t); !slices.Equal(h.Edited, []string{"gone.ts", "index.ts"}) {
		t.Fatalf("after a put that left it, edited %q", h.Edited)
	}
	putLocal(t, next, true)
	if got, want := readTree(t, root), map[string]string{"index.ts": "2", "lib/a.ts": "b", "new.ts": "theirs", "gone.ts": "g"}; !maps.Equal(got, want) {
		t.Errorf("files %q, want %q", got, want)
	}
	kept, _ := filepath.Glob(filepath.Join(LocalsKept(), "*"))
	if len(kept) != 1 {
		t.Fatalf("kept %q", kept)
	}
	if got, want := readTree(t, kept[0]), map[string]string{"index.ts": "mine", "new.ts": "my new one"}; !maps.Equal(got, want) {
		t.Errorf("kept %q, want %q", got, want)
	}
	if h := oneLocal(t); !h.Whole || h.Done != next.Sum() {
		t.Errorf("after, whole %v done %v", h.Whole, h.Done == next.Sum())
	}
}

// TestPutLocalStopped: a version that can't be written to its end leaves
// files of two versions, none of which counts as changed here: the next
// one goes over them.
func TestPutLocalStopped(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("a folder can't be closed to writing here")
	}
	localHome(t)
	a := local("a", map[string]string{"1.ts": "a", "sub/2.ts": "a"})
	putLocal(t, a, false)
	metas, err := syncedMetas()
	if err != nil {
		t.Fatal(err)
	}
	root := metas[a.ID].root()
	sub := filepath.Join(root, "sub")
	if err := os.Chmod(sub, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(sub, 0o755)
	b := local("a", map[string]string{"1.ts": "b", "sub/2.ts": "b"})
	if _, err := PutLocal(context.Background(), b, false); err == nil {
		t.Fatal("written to a folder closed to writing")
	}
	if got := readTree(t, root); got["1.ts"] != "b" || got["sub/2.ts"] != "a" {
		t.Fatalf("files %q: not stopped half way", got)
	}
	if h := oneLocal(t); h.Whole || h.Done != "" || len(h.Edited) > 0 {
		t.Errorf("half written, read as whole %v, done %q, edited %q", h.Whole, h.Done, h.Edited)
	}
	if err := os.Chmod(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	putLocal(t, local("a", map[string]string{"1.ts": "c", "sub/2.ts": "c"}), false)
	if got := readTree(t, root); got["1.ts"] != "c" || got["sub/2.ts"] != "c" {
		t.Errorf("files %q after the next version", got)
	}
}

// Cut off while it was writing, a sync's own half-written files aren't
// taken for the user's, whether the same version comes again or another.
func TestPutLocalCutOff(t *testing.T) {
	a := local("a", map[string]string{"1.ts": "a", "2.ts": "a", "gone.ts": "a"})
	b := local("a", map[string]string{"1.ts": "b", "2.ts": "b", "new.ts": "b"})
	for name, half := range map[string]map[string]string{
		"nothing written":   {},
		"one file written":  {"1.ts": "b"},
		"all but the drop":  {"1.ts": "b", "2.ts": "b", "new.ts": "b"},
		"the drop done too": {"1.ts": "b", "2.ts": "b", "new.ts": "b", "gone.ts": ""},
	} {
		for to, l := range map[string]Local{"the same": b, "the one before": a, "a third": local("a", map[string]string{"1.ts": "c", "gone.ts": "c"})} {
			t.Run(name+", then "+to, func(t *testing.T) {
				localHome(t)
				putLocal(t, a, false)
				metas, err := syncedMetas()
				if err != nil {
					t.Fatal(err)
				}
				m := metas[a.ID]
				m.Local, m.Sum, m.Next = b, "", map[string]string{}
				for rel, f := range b.Files {
					m.Next[rel] = fileSum(f)
				}
				if err := m.save(); err != nil {
					t.Fatal(err)
				}
				writeTree(t, m.root(), half)
				if s, ok := half["gone.ts"]; ok && s == "" {
					if err := os.Remove(filepath.Join(m.root(), "gone.ts")); err != nil {
						t.Fatal(err)
					}
				}
				if h := oneLocal(t); h.Whole || h.Done != "" || len(h.Edited) > 0 {
					t.Errorf("half written, read as whole %v, done %q, edited %q", h.Whole, h.Done, h.Edited)
				}
				putLocal(t, l, false)
				want := map[string]string{}
				for rel, f := range l.Files {
					want[rel] = string(f)
				}
				if got := readTree(t, m.root()); !maps.Equal(got, want) {
					t.Errorf("files %q, want %q", got, want)
				}
			})
		}
	}
}

// One whose name is a plugin's that is here already comes switched off,
// and that one stays as it is.
func TestPutLocalSameName(t *testing.T) {
	home, _ := localHome(t)
	mine := filepath.Join(home, "mine")
	writeTree(t, mine, map[string]string{"package.json": `{"name":"greeter","main":"index.ts"}`, "index.ts": "mine"})
	if err := save(List{Plugins: []Entry{{Spec: mine}}}); err != nil {
		t.Fatal(err)
	}
	putLocal(t, local("a", map[string]string{"package.json": `{"name":"greeter","main":"index.ts"}`, "index.ts": "theirs"}), false)
	ls := localsNow(t)
	if len(ls) != 2 || ls[0].Spec != mine || ls[0].Off || !ls[1].Got || !ls[1].Twin {
		t.Fatalf("%+v", ls)
	}
	if got := Load().Plugins; got[0].Off || !got[1].Off {
		t.Fatalf("on the list %+v, want mine on and the synced one off", got)
	}
	if got := readTree(t, mine); got["index.ts"] != "mine" {
		t.Error("the one here was written to")
	}
	// the user picks: once the other one is gone, nothing is said of it
	if err := Remove(context.Background(), mine); err != nil {
		t.Fatal(err)
	}
	if h := oneLocal(t); h.Twin {
		t.Error("still said to be off for the plugin that was removed")
	}
}

// Its dependencies are installed in its own folder, again when they
// change, and one that wouldn't install is said, and tried again each time.
func TestPutLocalDependencies(t *testing.T) {
	localHome(t)
	var ran []string
	fails := false
	orig := bunCommand
	bunCommand = func(ctx context.Context, bun, dir string, args ...string) *exec.Cmd {
		ran = append(ran, filepath.Base(dir)+": "+strings.Join(args, " "))
		if fails {
			return exec.CommandContext(ctx, filepath.Join(dir, "no-such-bun"))
		}
		if err := os.MkdirAll(filepath.Join(dir, "node_modules", "zod"), 0o755); err != nil {
			t.Error(err)
		}
		return exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	}
	t.Cleanup(func() { bunCommand = orig })
	t.Setenv("MAGPIE_BUN", os.Args[0])

	with := func(pj, code string) Local {
		return local("a", map[string]string{"package.json": pj, "index.ts": code})
	}
	l := with(`{"name":"greeter","main":"index.ts","dependencies":{"zod":"3"},"devDependencies":{"typescript":"5"}}`, `import "zod"`)
	putLocal(t, l, false)
	if want := []string{"greeter: install --ignore-scripts --no-save --omit=dev"}; !slices.Equal(ran, want) {
		t.Fatalf("ran %q, want %q", ran, want)
	}
	if h := oneLocal(t); h.Done != l.Sum() {
		t.Fatal("not done once installed")
	}
	// code alone changed: nothing to install
	putLocal(t, with(string(l.Files["package.json"]), `import "zod" // 2`), false)
	if len(ran) != 1 {
		t.Fatalf("ran %q for a change of its code", ran[1:])
	}
	fails = true
	l = with(`{"name":"greeter","main":"index.ts","dependencies":{"zod":"4"},"devDependencies":{"typescript":"5"}}`, `import "typescript"`)
	for range 2 { // tried each time it is asked for
		if _, err := PutLocal(context.Background(), l, false); err == nil || !strings.Contains(err.Error(), "bun install") {
			t.Fatalf("a failed install: %v", err)
		}
	}
	if want := "greeter: install --ignore-scripts --no-save"; len(ran) != 3 || ran[1] != want || ran[2] != want {
		t.Fatalf("ran %q, want two more, %q", ran, want)
	}
	if h := oneLocal(t); h.Done != "" || len(h.Edited) > 0 {
		t.Fatalf("done %q edited %q with its dependencies missing", h.Done, h.Edited)
	}
	fails = false
	putLocal(t, l, false)
	if h := oneLocal(t); h.Done != l.Sum() {
		t.Fatal("not done once it installed")
	}
}

// What Bun 1.5.0 printed for package.json files it couldn't install, and
// the line of it that says why.
var bunFailures = []struct{ name, out, said string }{
	{"no such package", "bun install v1.5.0 (9749a871a)\nResolving dependencies\nResolved, downloaded and extracted [1]\n" +
		"error: GET https://registry.npmjs.org/magpie-no-such-package-xyzzy - 404\nerror: magpie-no-such-package-xyzzy@^1.0.0 failed to resolve\n",
		"GET https://registry.npmjs.org/magpie-no-such-package-xyzzy - 404"},
	{"no such version", "bun install v1.5.0 (9749a871a)\nResolving dependencies\nResolved, downloaded and extracted [2]\n" +
		"error: No version matching \"^99.0.0\" found for specifier \"is-odd\" (but package exists)\nerror: is-odd@^99.0.0 failed to resolve\n",
		`No version matching "^99.0.0" found for specifier "is-odd" (but package exists)`},
	{"no name server", "bun install v1.5.0 (9749a871a)\nResolving dependencies\nResolved, downloaded and extracted [6]\n" +
		"error: DNSResolveFailed downloading package manifest is-odd\nerror: is-odd@^3.0.0 failed to resolve\n",
		"no network"},
	{"no route", "bun install v1.5.0 (9749a871a)\nResolving dependencies\nResolved, downloaded and extracted [6]\n" +
		"error: FailedToOpenSocket downloading package manifest is-odd\nerror: is-odd@^3.0.0 failed to resolve\n",
		"no network"},
	{"the registry sends nothing", "bun install v1.5.0 (9749a871a)\nResolving dependencies\n" +
		"error: Timeout downloading package manifest is-odd\nerror: is-odd@^3.0.0 failed to resolve\n",
		"timed out"},
	{"refused", "bun install v1.5.0 (9749a871a)\nResolving dependencies\nResolved, downloaded and extracted [12]\n" +
		"error: ConnectionRefused downloading tarball is-odd@3.0.1\n\nerror: ConnectionRefused downloading package manifest is-number\nerror: is-number@^6.0.0 failed to resolve\n",
		"ConnectionRefused downloading package manifest is-number"},
	{"a package.json cut off", "bun install v1.5.0 (9749a871a)\n1 | {\"name\":\"a\",\"dependencies\":{\"is-odd\":}\n                                         ^\n" +
		"error: Unexpected }\n    at /x/package.json:1:38\nParserError: failed to parse '/x/package.json'\n",
		"ParserError: failed to parse '/x/package.json'"},
	{"git has no host", "bun install v1.5.0 (9749a871a)\nResolving dependencies\ngit clone https://registry.invalid/x.git\n" +
		"fatal: unable to access 'https://registry.invalid/x.git/': Could not resolve host: registry.invalid\nerror: git failed with exit code 128\n" +
		"error: \"git clone\" for \"x\" failed\nResolved, downloaded and extracted [1]\nerror: InstallFailed cloning repository for x\nerror: x@git+https://registry.invalid/x.git failed to resolve\n",
		"no network"},
	{"git has no repository", "bun install v1.5.0 (9749a871a)\nResolving dependencies\ngit clone https://git.test/x.git\n" +
		"fatal: repository 'https://git.test/x.git/' not found\nerror: git failed with exit code 128\n" +
		"error: \"git clone\" for \"x\" failed\nResolved, downloaded and extracted [1]\nerror: InstallFailed cloning repository for x\nerror: x@git+https://git.test/x.git failed to resolve\n",
		"repository 'https://git.test/x.git/' not found"},
	{"no such workspace", "bun install v1.5.0 (9749a871a)\nerror: Workspace dependency \"x\" not found\n\nSearched in \"./*\"\n\n" +
		"Workspace documentation: https://bun.com/docs/install/workspaces\n\n\nerror: x@workspace:* failed to resolve\n",
		`Workspace dependency "x" not found`},
	{"in colour", "\x1b[0m\x1b[1mbun install \x1b[0m\x1b[2mv1.5.0\x1b[0m\r\n\x1b[0m\x1b[31merror\x1b[0m\x1b[2m:\x1b[0m Workspace dependency \"x\" not found\r\n",
		`Workspace dependency "x" not found`},
	{"only that it failed", "bun install v1.5.0 (9749a871a)\nerror: x@workspace:* failed to resolve\n",
		"x@workspace:* failed to resolve"},
	{"no error", "bun install v1.5.0 (9749a871a)\nResolving dependencies\nKilled by the system\n",
		"Killed by the system"},
	{"nothing", "", "bun install: exit status 1"},
	{"its name alone", "bun install v1.5.0 (9749a871a)\n", "bun install: exit status 1"},
	{"a line without an end", "error: Unexpected " + strings.Repeat("é", 300) + "\n",
		"Unexpected " + strings.Repeat("é", 188) + "…"},
}

func init() {
	if f := os.Getenv("MAGPIE_TEST_BUN_SAYS"); f != "" {
		b, _ := os.ReadFile(f)
		os.Stderr.Write(b)
		if os.Getenv("MAGPIE_TEST_BUN_HANGS") != "" {
			os.WriteFile(f+".ran", nil, 0o600)
			time.Sleep(time.Minute)
		}
		os.Exit(1)
	}
}

// Sync's status has one line for a copy whose dependencies didn't install:
// the one in which Bun says why, and Bun's exit status only when it said
// nothing.
func TestPutLocalInstallSaid(t *testing.T) {
	localHome(t)
	says := filepath.Join(t.TempDir(), "says")
	hangs := ""
	orig := bunCommand
	bunCommand = func(ctx context.Context, bun, dir string, args ...string) *exec.Cmd {
		c := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
		c.Env = append(os.Environ(), "MAGPIE_TEST_BUN_SAYS="+says, "MAGPIE_TEST_BUN_HANGS="+hangs)
		return c
	}
	t.Cleanup(func() { bunCommand = orig })
	t.Setenv("MAGPIE_BUN", os.Args[0])
	say := func(s string) {
		t.Helper()
		if err := os.WriteFile(says, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	l := local("a", map[string]string{"package.json": `{"name":"greeter","main":"index.ts","dependencies":{"zod":"3"}}`, "index.ts": `import "zod"`})
	fail := func(ctx context.Context) string {
		t.Helper()
		_, err := PutLocal(ctx, l, false)
		if err == nil {
			t.Fatal("installed")
		}
		return err.Error()
	}
	for _, c := range bunFailures {
		say(c.out)
		if got := fail(context.Background()); got != c.said {
			t.Errorf("%s: %q, want %q", c.name, got, c.said)
		}
	}

	// one that hangs: too long is said as that, whatever Bun had printed,
	// and one stopped with the sync isn't kept as a failure
	say("error: Unexpected }\n")
	hangs = "1"
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if got := fail(ctx); got != "timed out" {
		t.Errorf("out of time: %q", got)
	}
	os.Remove(says + ".ran")
	ctx, cancel = context.WithCancel(context.Background())
	go func() {
		defer cancel()
		for range 3000 {
			if _, err := os.Stat(says + ".ran"); err == nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	if _, err := PutLocal(ctx, l, true); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
	hangs = ""
	say("error: Unexpected }\n")
	if got := fail(context.Background()); got != "Unexpected }" {
		t.Errorf("after one that was stopped: %q", got)
	}
}

// A copy's tools and page are named as on the computer it comes from, and
// the terminal finds it by the same word: its folder has that one's name,
// or one made of the plugin's when that can't be a folder's everywhere.
func TestPutLocalNamed(t *testing.T) {
	localHome(t)
	for i, c := range []struct{ folder, want string }{
		{"tools-calc", "tools-calc"}, {"计算 2", "计算 2"}, {"", "me-calc"}, {".", "me-calc"}, {"..", "me-calc"},
		{"a/b", "me-calc"}, {`a\b`, "me-calc"}, {"C:", "me-calc"}, {"what?", "me-calc"}, {"end.", "me-calc"}, {"two\nlines", "me-calc"},
	} {
		l := local(fmt.Sprintf("%x", i), map[string]string{"index.ts": "1"})
		l.Name, l.Folder = "@me/calc", c.folder
		putLocal(t, l, false)
		got := Load().Plugins[i].Spec
		if want := filepath.Join(Dir(), "synced", l.ID, c.want); got != want {
			t.Errorf("folder %q: listed as %s, want %s", c.folder, got, want)
		}
		if c.folder == "tools-calc" && (ShortName(got) != "calc" || !Called(Name(got), "tools-calc")) {
			t.Errorf("called %q here", ShortName(got))
		}
	}
}

// Removed where it is from, a copy goes; what was written in its folder
// here isn't the sync's to take away.
func TestDropLocal(t *testing.T) {
	localHome(t)
	l := local("a", map[string]string{"index.ts": "1", "lib/a.ts": "a", "state.json": "{}"})
	putLocal(t, l, false)
	root := filepath.Join(Dir(), "synced", l.ID, "greeter")
	if err := Remove(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	if h := oneLocal(t); h.Spec != "" || !h.Got {
		t.Fatalf("off the list, read as %+v", h)
	}
	if err := DropLocal(l.ID); err != nil {
		t.Fatal(err)
	}
	if ls := localsNow(t); len(ls) > 0 {
		t.Fatalf("still there: %+v", ls)
	}
	if es, err := os.ReadDir(filepath.Join(Dir(), "synced")); err != nil || len(es) > 0 {
		t.Fatalf("left behind %v %v", es, err)
	}

	putLocal(t, l, false)
	writeTree(t, root, map[string]string{"state.json": "mine", "lib/b.ts": "mine too"})
	if err := DropLocal(l.ID); err != nil {
		t.Fatal(err)
	}
	if got, want := readTree(t, filepath.Join(Dir(), "synced")), (map[string]string{l.ID + "/greeter/state.json": "mine", l.ID + "/greeter/lib/b.ts": "mine too"}); !maps.Equal(got, want) {
		t.Fatalf("left %q, want %q", got, want)
	}
}

// Let go, a copy is this computer's own: it is on the list, no sync's.
func TestLetGoLocal(t *testing.T) {
	localHome(t)
	l := local("a", map[string]string{"index.ts": "1"})
	putLocal(t, l, false)
	if err := LetGoLocal(l.ID); err != nil {
		t.Fatal(err)
	}
	if ls := localsNow(t); len(ls) > 0 {
		t.Fatalf("a sync still sees it: %+v", ls)
	}
	if got := Load().Plugins; len(got) != 1 || !IsPath(got[0].Spec) {
		t.Fatalf("on the list %+v", got)
	}
}

// A sync writes in the copy's own folder only: not where a name in the
// file leads out of it, nor through a link the user put in its place.
func TestPutLocalStaysInItsFolder(t *testing.T) {
	home, _ := localHome(t)
	for _, rel := range []string{"../x.ts", "a/../../x.ts", "/x.ts", "C:/x.ts", `..\x.ts`, ""} {
		if _, err := PutLocal(context.Background(), local("a", map[string]string{"index.ts": "1", rel: "x"}), true); err == nil {
			t.Errorf("%q was written", rel)
		}
	}
	bad := local("a", map[string]string{"index.ts": "1"})
	bad.ID = "../../x"
	if _, err := PutLocal(context.Background(), bad, true); err == nil {
		t.Error("an id that is a path was taken")
	}
	if got := Load().Plugins; len(got) > 0 {
		t.Fatalf("on the list %+v", got)
	}
	if runtime.GOOS == "windows" {
		return
	}
	l := local("a", map[string]string{"index.ts": "1", "lib/a.ts": "a"})
	putLocal(t, l, false)
	root := filepath.Join(Dir(), "synced", l.ID, "greeter")
	theirs := filepath.Join(home, "mine")
	writeTree(t, theirs, map[string]string{"a.ts": "a"})
	if err := os.RemoveAll(filepath.Join(root, "lib")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(theirs, filepath.Join(root, "lib")); err != nil {
		t.Fatal(err)
	}
	if _, err := PutLocal(context.Background(), local("a", map[string]string{"index.ts": "1", "lib/a.ts": "b"}), true); !errors.Is(err, ErrEdited) {
		t.Errorf("put through a link: %v", err)
	}
	if err := DropLocal(l.ID); err != nil {
		t.Fatal(err)
	}
	if got := readTree(t, theirs); got["a.ts"] != "a" {
		t.Errorf("the folder linked to has %q", got)
	}
}
