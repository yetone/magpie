package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// leftFixtures adds, in a sandbox HOME, two plugins from folders that both
// sign in to fakeco (the fake) around a page-only one, and gives back
// their specs: first, mine, page, last.
func leftFixtures(t *testing.T, ctx context.Context) (first, mine, page, last string) {
	t.Helper()
	sandbox(t)
	src, err := os.ReadFile("testdata/fake/index.js")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := func(name string) string {
		f := filepath.Join(dir, name, "index.js")
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, src, 0o644); err != nil {
			t.Fatal(err)
		}
		return f
	}
	first, mine, last = file("first"), file("mine"), file("last")
	page = filepath.Join(dir, "page-only")
	if err := os.MkdirAll(filepath.Join(page, "page"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(page, "page", "index.html"), []byte("<p>hi</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(page, "package.json"), []byte(`{"name":"left-page-only","magpie":{"page":{"title":"P","file":"page/index.html"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{first, mine, page, last} {
		if _, err := Add(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	return
}

// rawList is plugins.json as written, every key in it.
func rawList(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile(listPath())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// A plugin removed by mistake costs nothing (chen on Discord: "插件被不小心
// 卸载的后果很严重"): installed again, its entry in plugins.json is what it
// was, its options (a page-only plugin's own too), on or off, the provider
// it was picked for and its place among the others, which is the
// sidebar's order of their pages. Only its install date is new.
func TestReinstallGivesBackItsEntry(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	first, mine, page, last := leftFixtures(t, ctx)
	if err := SetOptions(mine, map[string]any{"model": "m-1", "n": float64(3)}); err != nil {
		t.Fatal(err)
	}
	if err := SetOff(mine, true); err != nil {
		t.Fatal(err)
	}
	// last, added after it, serves fakeco until the user picks mine
	if err := Prefer(mine, "fakeco"); err != nil {
		t.Fatal(err)
	}
	if err := SetPageOptions(page, map[string]any{"city": "Hangzhou"}); err != nil {
		t.Fatal(err)
	}
	// installed long ago, so a new date shows
	l, err := LoadNow()
	if err != nil {
		t.Fatal(err)
	}
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for i := range l.Plugins {
		l.Plugins[i].AddedAt = old
	}
	if err := save(l); err != nil {
		t.Fatal(err)
	}
	before := rawList(t)

	for _, s := range []string{mine, page} {
		if err := Remove(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	gone := Load()
	if specs := specsOf(gone); !slices.Equal(specs, []string{first, last}) {
		t.Fatalf("after the removals plugins.json lists %v", specs)
	}
	if _, ok := gone.Prefer["fakeco"]; ok {
		t.Fatalf("fakeco is still picked for a removed plugin: %v", gone.Prefer)
	}
	// installed again the other way round: each to its own place
	for _, s := range []string{page, mine} {
		if _, err := Add(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	after := rawList(t)
	ps, _ := after["plugins"].([]any)
	if len(ps) != 4 {
		t.Fatalf("plugins.json after the reinstall: %v", after)
	}
	for i, p := range ps {
		e := p.(map[string]any)
		at, err := time.Parse(time.RFC3339Nano, e["addedAt"].(string))
		if err != nil {
			t.Fatal(err)
		}
		switch s := e["spec"]; s {
		case mine, page:
			if !at.After(old.AddDate(1, 0, 0)) {
				t.Fatalf("%s installed again keeps the old date %v", s, at)
			}
		default:
			if !at.Equal(old) {
				t.Fatalf("%s, never removed, has a new date %v", s, at)
			}
		}
		delete(e, "addedAt")
		delete(before["plugins"].([]any)[i].(map[string]any), "addedAt")
	}
	if !reflect.DeepEqual(after, before) {
		a, _ := json.MarshalIndent(after, "", " ")
		b, _ := json.MarshalIndent(before, "", " ")
		t.Fatalf("plugins.json installed again, dates aside:\n%s\nwant as before the removal:\n%s", a, b)
	}
}

// RemoveAll leaves nothing of the plugin's: a key typed on its page is in
// neither plugins.json nor its .bak, one Remove set aside before included,
// and the plugin installed again starts with no options. Remove keeps them,
// and the other plugins stay as they were either way.
func TestRemoveAllLeavesNoOptions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	first, mine, page, last := leftFixtures(t, ctx)
	const key = "sk-typed-on-the-page"
	holding := func() (in []string) {
		t.Helper()
		for _, p := range []string{listPath(), listPath() + ".bak"} {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), key) {
				in = append(in, filepath.Base(p))
			}
		}
		return in
	}
	for _, s := range []string{page, mine} {
		if err := SetOptions(s, map[string]any{"keys": map[string]any{"tavily": key}}); err != nil {
			t.Fatal(err)
		}
		if err := Remove(ctx, s); err != nil {
			t.Fatal(err)
		}
		if got := holding(); !slices.Equal(got, []string{"plugins.json", "plugins.json.bak"}) {
			t.Fatalf("Remove keeps the options for the next install; the key is in %v", got)
		}
		if _, err := Add(ctx, s); err != nil {
			t.Fatal(err)
		}
		if err := RemoveAll(ctx, s); err != nil {
			t.Fatal(err)
		}
		if got := holding(); got != nil {
			t.Fatalf("the key is still in %v", got)
		}
		if l := Load(); l.Left != nil || slices.Contains(specsOf(l), s) {
			t.Fatalf("after RemoveAll: %+v", l)
		}
		if _, err := Add(ctx, s); err != nil {
			t.Fatal(err)
		}
		if l := Load(); l.Plugins[indexOf(l, s)].Options != nil {
			t.Fatalf("installed again with options: %+v", l.Plugins)
		}
	}
	got := specsOf(Load())
	slices.Sort(got)
	want := []string{first, mine, page, last}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("the plugins: %v, want %v", got, want)
	}
}

func specsOf(l List) []string {
	var out []string
	for _, e := range l.Plugins {
		out = append(out, e.Spec)
	}
	return out
}

// What was set aside never overrides what the user set since: fakeco,
// picked for another plugin while this one was gone, stays that one's.
// The record is used up by the reinstall, so options cleared after it
// stay cleared through an update.
func TestReinstallLeavesWhatWasSetSince(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	first, mine, _, _ := leftFixtures(t, ctx)
	if err := SetOptions(mine, map[string]any{"a": float64(1)}); err != nil {
		t.Fatal(err)
	}
	if err := Prefer(mine, "fakeco"); err != nil {
		t.Fatal(err)
	}
	if err := Remove(ctx, mine); err != nil {
		t.Fatal(err)
	}
	if err := Prefer(first, "fakeco"); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(ctx, mine); err != nil {
		t.Fatal(err)
	}
	l := Load()
	if got := l.Prefer["fakeco"]; got != first {
		t.Fatalf("fakeco, picked for %s meanwhile, went to %s", first, got)
	}
	if l.Left != nil {
		t.Fatalf("the reinstall left %+v set aside", l.Left)
	}
	if i := indexOf(l, mine); i < 0 || !reflect.DeepEqual(l.Plugins[i].Options, map[string]any{"a": float64(1)}) {
		t.Fatalf("mine installed again: %+v", l.Plugins)
	}
	if err := SetOptions(mine, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(ctx, mine); err != nil {
		t.Fatal(err)
	}
	if l := Load(); l.Plugins[indexOf(l, mine)].Options != nil {
		t.Fatalf("options cleared after the reinstall came back: %+v", l.Plugins[indexOf(l, mine)])
	}
}

// What is set aside goes with the package, not the version: an npm
// plugin's automatic updates and pick come back on another version of it.
// One package is kept once, its last removal, and leftKeep packages are
// kept, the newest.
func TestLeftByPackage(t *testing.T) {
	l := List{
		Plugins: []Entry{{Spec: "left-a@1.0.0"}, {Spec: "left-pkg@1.0.0", AutoUpdate: AutoUpdateOff, Options: map[string]any{"x": "y"}}},
		Prefer:  map[string]string{"p2": "left-pkg@1.0.0", "p1": "left-pkg@1.0.0", "other": "left-a@1.0.0"},
	}
	setLeft(&l, l.Plugins[0], 0)
	setLeft(&l, l.Plugins[1], 1)
	setLeft(&l, Entry{Spec: "left-a@1.0.0", Off: true}, 0)
	if len(l.Left) != 2 || l.Left[0].Package != "left-pkg" || l.Left[1].Package != "left-a" || !l.Left[1].Off {
		t.Fatalf("set aside: %+v", l.Left)
	}
	if !slices.Equal(l.Left[0].Prefer, []string{"p1", "p2"}) {
		t.Fatalf("picks set aside: %v", l.Left[0].Prefer)
	}
	l.Plugins = l.Plugins[:1]
	l.Prefer = map[string]string{"other": "left-a@1.0.0"}
	e := Entry{Spec: "left-pkg@2.0.0"}
	if at := takeLeft(&l, &e, e.Spec, PackageName(e.Spec)); at != 1 {
		t.Fatalf("its place: %d, want 1", at)
	}
	if e.AutoUpdate != AutoUpdateOff || !reflect.DeepEqual(e.Options, map[string]any{"x": "y"}) {
		t.Fatalf("given back: %+v", e)
	}
	if l.Prefer["p1"] != "left-pkg@2.0.0" || l.Prefer["p2"] != "left-pkg@2.0.0" {
		t.Fatalf("picks given back: %v", l.Prefer)
	}
	for i := range leftKeep + 5 {
		setLeft(&l, Entry{Spec: "many-" + strconv.Itoa(i)}, 0)
	}
	if len(l.Left) != leftKeep || l.Left[len(l.Left)-1].Package != "many-"+strconv.Itoa(leftKeep+4) {
		t.Fatalf("kept %d, last %+v", len(l.Left), l.Left[len(l.Left)-1])
	}
	if slices.ContainsFunc(l.Left, func(x Left) bool { return x.Package == "left-a" }) {
		t.Fatal("the oldest is kept past leftKeep")
	}
}
