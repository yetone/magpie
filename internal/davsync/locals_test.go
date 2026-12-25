package davsync

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// localsDAV is a server the computers of a test sync their plugins added
// from a folder through.
type localsDAV struct {
	*usageDAV
	t   *testing.T
	cfg Config
}

func newLocalsDAV(t *testing.T) *localsDAV {
	t.Helper()
	localsSkipped = false
	t.Cleanup(func() { localsSkipped = true })
	t.Cleanup(plugin.Settle)
	d := &localsDAV{t: t, usageDAV: &usageDAV{fakeDAV: &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}}}
	srv := httptest.NewServer(d)
	t.Cleanup(srv.Close)
	d.cfg = Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse"}
	return d
}

// computer is a new computer that syncs with d, set as c says.
func (d *localsDAV) computer(c Config) computer {
	d.t.Helper()
	pc := newComputer(d.t)
	pc.use(d.t)
	if err := Configure(c); err != nil {
		d.t.Fatal(err)
	}
	return pc
}

// sync is a sync asked for on c, and what its status says of the plugins.
func (d *localsDAV) sync(c computer) LocalPlugins {
	d.t.Helper()
	c.use(d.t)
	if err := SyncNow(context.Background()); err != nil {
		d.t.Fatal(err)
	}
	if v := Status(); v.Plugins != nil {
		return *v.Plugins
	}
	return LocalPlugins{}
}

// records are the names of the plugin files on the server.
func (d *localsDAV) records(ext string) []string {
	return slices.DeleteFunc(d.usageFiles(), func(f string) bool { return !strings.HasSuffix(f, ext) })
}

func writePlugin(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, s := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

var added int // how many addLocal did

// addLocal has the plugin in dir on the list of the computer in use, as the
// Plugins page adds one.
func addLocal(t *testing.T, dir string, opts map[string]any) {
	t.Helper()
	added++
	l := plugin.Load()
	l.Plugins = append(l.Plugins, plugin.Entry{Spec: dir, Options: opts, AddedAt: time.Date(2026, 12, 1, 0, 0, added, 0, time.UTC)})
	b, _ := json.Marshal(l)
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugin.ListPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func removeLocal(t *testing.T, spec string) {
	t.Helper()
	if err := removePlugin(spec); err != nil {
		t.Fatal(err)
	}
}

// greeter is a plugin that greets as said.
func greeter(hello string) map[string]string {
	return map[string]string{"package.json": `{"name":"greeter","main":"index.ts"}`, "index.ts": hello}
}

// the one plugin on the list, which is where its entry is, and its index.ts.
func onlyPlugin(t *testing.T) (e plugin.Entry, code string) {
	t.Helper()
	l := plugin.Load().Plugins
	if len(l) != 1 {
		t.Fatalf("on the list: %+v, want one", l)
	}
	b, err := os.ReadFile(filepath.Join(l[0].Spec, "index.ts"))
	if err != nil {
		t.Fatal(err)
	}
	return l[0], string(b)
}

// cheez_ai on X: a plugin added from a folder is on the other computer after
// its next sync, a copy in magpie's own folder there; its author's edits
// follow, and removed on either it goes from the other, the author's folder
// as it was. A computer that was away meanwhile brings nothing back.
func TestSyncLocalPlugin(t *testing.T) {
	d := newLocalsDAV(t)
	a := d.computer(d.cfg)
	src := filepath.Join(string(a), "work", "greeter")
	writePlugin(t, src, greeter("hello"))
	writePlugin(t, src, map[string]string{".env": "KEY=1", "node_modules/x/index.js": "x", ".git/HEAD": "ref"})
	addLocal(t, src, map[string]any{"style": "warm"})
	if say := d.sync(a); len(say.Stays) != 1 || say.Stays[0].Name != "greeter" || !slices.Equal(say.Stays[0].Files, []string{".env"}) {
		t.Errorf("a's status %+v, want .env named as staying", say)
	}
	rec := d.records(pluginExt)
	if len(rec) != 1 {
		t.Fatalf("on the server: %v", rec)
	}

	b, away := d.computer(d.cfg), d.computer(d.cfg)
	d.sync(away)
	if say := d.sync(b); !say.none() {
		t.Errorf("b's status %+v", say)
	}
	e, code := onlyPlugin(t)
	if code != "hello" || e.Options["style"] != "warm" || !strings.HasPrefix(e.Spec, filepath.Join(plugin.Dir(), "synced")) {
		t.Fatalf("b has %+v, %q", e, code)
	}
	for _, rel := range []string{".env", "node_modules", ".git"} {
		if _, err := os.Stat(filepath.Join(e.Spec, rel)); err == nil {
			t.Errorf("%s came too", rel)
		}
	}
	d.sync(b)
	if got := d.records(pluginExt); !slices.Equal(got, rec) {
		t.Errorf("b put a record for its copy: %v", got)
	}

	// an edit follows, with no sync asked for once it is time
	a.use(t)
	writePlugin(t, src, map[string]string{"index.ts": "hi"})
	d.sync(a)
	d.sync(b)
	if _, code := onlyPlugin(t); code != "hi" {
		t.Errorf("b has %q after a's edit", code)
	}

	// b removes it: a's list loses it, its folder nothing
	removeLocal(t, e.Spec)
	d.sync(b)
	if _, err := os.Stat(e.Spec); err == nil {
		t.Error("the copy's folder is still there")
	}
	d.sync(a)
	if l := pluginsHere(); len(l) != 0 {
		t.Errorf("a still lists %v", l)
	}
	if s, _ := os.ReadFile(filepath.Join(src, "index.ts")); string(s) != "hi" {
		t.Errorf("a's folder was written to: %q", s)
	}
	if s, _ := os.ReadFile(filepath.Join(src, ".env")); string(s) != "KEY=1" {
		t.Error("a's .env went")
	}
	if got := d.records(pluginExt); len(got) != 0 {
		t.Errorf("its record stays on the server: %v", got)
	}
	d.sync(away)
	if l := pluginsHere(); len(l) != 0 {
		t.Errorf("the computer that was away still lists %v", l)
	}
	d.sync(b)
	if l := pluginsHere(); len(l) != 0 {
		t.Errorf("it is back on b: %v", l)
	}

	// added again, it is a new one, and goes round again
	a.use(t)
	addLocal(t, src, nil)
	d.sync(a)
	d.sync(b)
	if _, code := onlyPlugin(t); code != "hi" {
		t.Errorf("b has %q once it was added again", code)
	}
	// and taken away by its author it goes from the others
	a.use(t)
	removeLocal(t, src)
	d.sync(a)
	d.sync(b)
	if l := pluginsHere(); len(l) != 0 {
		t.Errorf("b still lists %v", l)
	}
}

// A copy changed here isn't written over by a newer version: Sync says so,
// and takes it once asked, what was changed kept.
func TestSyncLocalPluginEdited(t *testing.T) {
	d := newLocalsDAV(t)
	a := d.computer(d.cfg)
	src := filepath.Join(string(a), "greeter")
	writePlugin(t, src, greeter("one"))
	addLocal(t, src, nil)
	d.sync(a)
	b := d.computer(d.cfg)
	d.sync(b)
	e, _ := onlyPlugin(t)
	writePlugin(t, e.Spec, map[string]string{"index.ts": "mine"})
	if say := d.sync(b); !say.none() {
		t.Errorf("said of a copy with nothing newer: %+v", say)
	}
	if err := TakePlugin(context.Background(), "0123456789abcdef"); err == nil {
		t.Error("took a newer version of one that has none waiting")
	}
	a.use(t)
	writePlugin(t, src, map[string]string{"index.ts": "two"})
	d.sync(a)
	for range 2 { // the second reads nothing again, and says it still
		say := d.sync(b)
		if _, code := onlyPlugin(t); code != "mine" || len(say.Edited) != 1 || say.Edited[0].Name != "greeter" {
			t.Fatalf("b has %q, said %+v", code, say)
		}
	}
	if err := TakePlugin(context.Background(), Status().Plugins.Edited[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, code := onlyPlugin(t); code != "two" || Status().Plugins != nil {
		t.Fatalf("b has %q, said %+v", code, Status().Plugins)
	}
	kept, _ := filepath.Glob(filepath.Join(plugin.LocalsKept(), "*", "index.ts"))
	if len(kept) != 1 {
		t.Fatalf("kept: %v", kept)
	}
	if s, _ := os.ReadFile(kept[0]); string(s) != "mine" {
		t.Errorf("kept %q", s)
	}
	// put back as the sync had it, it takes the next one by itself
	writePlugin(t, e.Spec, map[string]string{"index.ts": "mine again"})
	a.use(t)
	writePlugin(t, src, map[string]string{"index.ts": "three"})
	d.sync(a)
	d.sync(b)
	writePlugin(t, e.Spec, map[string]string{"index.ts": "two"})
	d.sync(b)
	if _, code := onlyPlugin(t); code != "three" {
		t.Errorf("b has %q once its change was undone", code)
	}
	// removed on a, the one changed on b stays there, b's own
	writePlugin(t, e.Spec, map[string]string{"index.ts": "mine for good"})
	a.use(t)
	removeLocal(t, src)
	d.sync(a)
	d.sync(b)
	if _, code := onlyPlugin(t); code != "mine for good" {
		t.Errorf("b has %q", code)
	}
	d.sync(b)
	if got := d.records(pluginExt); len(got) != 0 {
		t.Errorf("the one kept on b was put on the server: %v", got)
	}
}

// Two plugins of one name on two computers: the same code isn't copied, and
// another's comes switched off beside the one that is here, till they are
// the same again.
func TestSyncLocalPluginSameName(t *testing.T) {
	d := newLocalsDAV(t)
	a, b := d.computer(d.cfg), d.computer(d.cfg)
	src := func(c computer) string { return filepath.Join(string(c), "greeter") }
	for _, c := range []computer{a, b} {
		c.use(t)
		writePlugin(t, src(c), greeter("same"))
		addLocal(t, src(c), nil)
	}
	settle := func() (onA, onB LocalPlugins) {
		d.sync(a)
		d.sync(b)
		return d.sync(a), d.sync(b)
	}
	if onA, onB := settle(); !onA.none() || !onB.none() {
		t.Errorf("said %+v and %+v", onA, onB)
	}
	for _, c := range []computer{a, b} {
		c.use(t)
		if l := pluginsHere(); !slices.Equal(l, []string{src(c)}) {
			t.Errorf("listed: %v", l)
		}
	}
	a.use(t)
	writePlugin(t, src(a), map[string]string{"index.ts": "changed"})
	onA, onB := settle()
	if !slices.Equal(onA.Off, []string{"greeter"}) || !slices.Equal(onB.Off, []string{"greeter"}) {
		t.Errorf("said %+v and %+v", onA, onB)
	}
	for _, c := range []computer{a, b} {
		c.use(t)
		if l := plugin.Load().Plugins; len(l) != 2 || l[0].Spec != src(c) || l[0].Off || !l[1].Off {
			t.Errorf("listed: %+v", l)
		}
	}
	b.use(t)
	writePlugin(t, src(b), map[string]string{"index.ts": "changed"})
	if onA, onB := settle(); !onA.none() || !onB.none() {
		t.Errorf("said %+v and %+v", onA, onB)
	}
	for _, c := range []computer{a, b} {
		c.use(t)
		if l := pluginsHere(); !slices.Equal(l, []string{src(c)}) {
			t.Errorf("listed: %v", l)
		}
	}
	if got := d.records(pluginGoneExt); len(got) != 0 {
		t.Errorf("a copy that went for being the same was told as removed: %v", got)
	}
	// its folder away for a while (a drive unplugged), nothing takes its place
	if err := os.Rename(src(b), src(b)+"-away"); err != nil {
		t.Fatal(err)
	}
	a.use(t)
	writePlugin(t, src(a), map[string]string{"index.ts": "newer"})
	d.sync(a)
	if say := d.sync(b); len(say.Failed) != 1 || len(pluginsHere()) != 1 {
		t.Errorf("said %+v, listed %v", say, pluginsHere())
	}
	if got := d.records(pluginExt); len(got) != 2 {
		t.Errorf("on the server: %v", got)
	}
}

// The copy that came switched off beside this computer's own of the same
// name, removed here, is gone here alone: the computer it is from uses it.
func TestSyncLocalPluginSameNameRemoved(t *testing.T) {
	d := newLocalsDAV(t)
	a, b := d.computer(d.cfg), d.computer(d.cfg)
	src := func(c computer) string { return filepath.Join(string(c), "greeter") }
	for _, c := range []computer{a, b} {
		c.use(t)
		writePlugin(t, src(c), greeter("from "+filepath.Base(string(c))))
		addLocal(t, src(c), nil)
	}
	d.sync(a)
	d.sync(b)
	l := plugin.Load().Plugins
	if len(l) != 2 || !l[1].Off {
		t.Fatalf("b lists %+v, want its own and a's, off", l)
	}
	removeLocal(t, l[1].Spec)
	for range 2 {
		if say := d.sync(b); !say.none() {
			t.Errorf("b says %+v", say)
		}
		if l := pluginsHere(); !slices.Equal(l, []string{src(b)}) {
			t.Errorf("b lists %v, want its own alone", l)
		}
		d.sync(a)
		if l := plugin.Load().Plugins; len(l) != 2 || l[0].Spec != src(a) || l[0].Off || !l[1].Off {
			t.Errorf("a lists %+v, want its own, on, and b's, off", l)
		}
	}
	if got := d.records(pluginGoneExt); len(got) != 0 {
		t.Errorf("told as removed: %v", got)
	}
	// a's own removed there is still gone, and b's stays
	removeLocal(t, src(a))
	d.sync(a)
	d.sync(b)
	if l := pluginsHere(); !slices.Equal(l, []string{src(b)}) || len(d.records(pluginGoneExt)) != 1 {
		t.Errorf("b lists %v, told %v", l, d.records(pluginGoneExt))
	}
}

// A computer that follows the server brings the others' plugins in and puts
// nothing: not its own, nor that it removed one.
func TestSyncLocalPluginFollowing(t *testing.T) {
	d := newLocalsDAV(t)
	a := d.computer(d.cfg)
	src := filepath.Join(string(a), "greeter")
	writePlugin(t, src, greeter("hello"))
	addLocal(t, src, nil)
	d.sync(a)
	b := d.computer(d.cfg)
	if err := SetFollowServer(true); err != nil {
		t.Fatal(err)
	}
	d.sync(b)
	e, _ := onlyPlugin(t)
	mine := filepath.Join(string(b), "mine")
	writePlugin(t, mine, map[string]string{"package.json": `{"name":"mine","main":"index.ts"}`, "index.ts": "x"})
	addLocal(t, mine, nil)
	d.sync(b)
	removeLocal(t, e.Spec)
	d.sync(b)
	d.sync(b)
	if l := pluginsHere(); !slices.Equal(l, []string{mine}) {
		t.Errorf("b lists %v", l)
	}
	if got := d.usageFiles(); len(d.records(pluginExt)) != 1 || len(d.records(pluginGoneExt)) != 0 {
		t.Errorf("on the server: %v", got)
	}
	d.sync(a)
	onlyPlugin(t)
}

// What the server doesn't list, or can't be read, takes nothing away; a
// record it lost is put again.
func TestSyncLocalPluginUnknown(t *testing.T) {
	d := newLocalsDAV(t)
	a := d.computer(d.cfg)
	src := filepath.Join(string(a), "greeter")
	writePlugin(t, src, greeter("hello"))
	addLocal(t, src, nil)
	d.sync(a)
	b := d.computer(d.cfg)
	d.sync(b)
	rec := "/dav/magpie/usage/" + d.records(pluginExt)[0]
	was := d.files[rec]

	// a gone file nobody can open says nothing
	gone := strings.TrimSuffix(rec, pluginExt) + pluginGoneExt
	d.files[gone], d.etags[gone] = []byte("junk"), "junk"
	for _, c := range []computer{a, b} {
		if say := d.sync(c); len(say.Failed) != 1 || say.Failed[0].Name != "greeter" {
			t.Errorf("said %+v", say)
		}
		onlyPlugin(t)
	}
	delete(d.files, gone)
	// nor one that names another plugin
	other, err := sealedJSON(gonePlugin{ID: "0123456789abcdef"}, d.cfg.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	d.files[gone], d.etags[gone] = other, "other"
	d.sync(b)
	onlyPlugin(t)
	delete(d.files, gone)

	d.files[rec], d.etags[rec] = []byte("junk"), "junk2"
	if say := d.sync(b); len(say.Failed) != 1 {
		t.Errorf("said %+v", say)
	}
	onlyPlugin(t)

	delete(d.files, rec)
	d.sync(b)
	onlyPlugin(t)
	d.sync(a)
	onlyPlugin(t)
	if len(d.records(pluginExt)) != 1 {
		t.Error("the record the server lost wasn't put again")
	}
	if string(d.files[rec]) == string(was) {
		t.Error("the record wasn't sealed anew")
	}
	if say := d.sync(b); !say.none() {
		t.Errorf("said %+v", say)
	}
}

// With the providers kept here nothing of them is sent or brought in, and
// without keys an option that looks like one stays.
func TestSyncLocalPluginParts(t *testing.T) {
	d := newLocalsDAV(t)
	no := false
	off := d.cfg
	off.Providers = &no
	a := d.computer(off)
	src := filepath.Join(string(a), "greeter")
	writePlugin(t, src, greeter("hello"))
	addLocal(t, src, map[string]any{"apiKey": "sk-1", "style": "warm"})
	d.sync(a)
	if got := d.records(pluginExt); len(got) != 0 {
		t.Fatalf("sent with the providers kept here: %v", got)
	}
	for _, keys := range []bool{false, true} {
		on := d.cfg
		on.Keys = keys
		a.use(t)
		if err := Configure(on); err != nil {
			t.Fatal(err)
		}
		d.sync(a)
		d.computer(on)
		if err := SyncNow(context.Background()); err != nil {
			t.Fatal(err)
		}
		e, _ := onlyPlugin(t)
		if _, has := e.Options["apiKey"]; has != keys || e.Options["style"] != "warm" {
			t.Errorf("keys %v: options %v", keys, e.Options)
		}
	}
	if b, _ := os.ReadFile(plugin.ListPath()); len(b) == 0 {
		t.Error("no list")
	}
}

// One too big to go is said, and what the server has of it stays.
func TestSyncLocalPluginTooBig(t *testing.T) {
	d := newLocalsDAV(t)
	a := d.computer(d.cfg)
	src := filepath.Join(string(a), "greeter")
	writePlugin(t, src, greeter("hello"))
	addLocal(t, src, nil)
	d.sync(a)
	rec := d.records(pluginExt)
	writePlugin(t, src, map[string]string{"big.js": strings.Repeat("x", 17<<20)})
	if say := d.sync(a); !slices.Equal(say.TooBig, []string{"greeter"}) {
		t.Errorf("said %+v", say)
	}
	if got := d.records(pluginExt); !slices.Equal(got, rec) {
		t.Errorf("on the server: %v, want %v", got, rec)
	}
}

// The synced backup, all that an older magpie reads, is as it is without
// them: a magpie that knows none of this neither gets nor loses anything.
func TestSyncLocalPluginNotInTheBackup(t *testing.T) {
	d := newLocalsDAV(t)
	a := d.computer(d.cfg)
	d.sync(a)
	const at = "/dav/magpie/magpie.magpie-backup"
	was := d.etags[at]
	src := filepath.Join(string(a), "greeter")
	writePlugin(t, src, greeter("hello"))
	addLocal(t, src, nil)
	d.sync(a)
	if len(d.records(pluginExt)) != 1 {
		t.Fatalf("on the server: %v", d.usageFiles())
	}
	if d.etags[at] != was {
		t.Error("the backup was written again for a plugin it doesn't hold")
	}
	in, err := backup.Open(d.files[at], d.cfg.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(in); strings.Contains(string(b), "greeter") {
		t.Errorf("the backup names it: %s", b)
	}
}

// Preview says nothing of them and brings none, and undoing the sync one
// came with leaves it on.
func TestSyncLocalPluginPreviewUndo(t *testing.T) {
	d := newLocalsDAV(t)
	a := d.computer(d.cfg)
	d.sync(a)
	b := d.computer(d.cfg)
	d.sync(b)

	a.use(t)
	src := filepath.Join(string(a), "greeter")
	writePlugin(t, src, greeter("hello"))
	addLocal(t, src, nil)
	if err := provider.Save(provider.Provider{ID: "pz", Name: "Z", Chat: "https://z/v1", Key: "kz"}); err != nil {
		t.Fatal(err)
	}
	d.sync(a)

	b.use(t)
	p, err := Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if j, _ := json.Marshal(p); !strings.Contains(string(j), `"Z"`) || strings.Contains(string(j), "greeter") {
		t.Errorf("the preview says %s", j)
	}
	if l := plugin.Load().Plugins; len(l) != 0 {
		t.Errorf("the preview brought %+v", l)
	}
	d.sync(b)
	if back, err := UndoSync(false); err != nil || !slices.Equal(back, []string{"providers"}) {
		t.Fatalf("undo: %v, %v", back, err)
	}
	if e, code := onlyPlugin(t); code != "hello" || e.Off {
		t.Errorf("after the undo b has %+v, %q", e, code)
	}
	if len(ids()) != 0 {
		t.Errorf("after the undo b still has %v", ids())
	}
}

// bunRan is the file a stand-in for Bun, this test binary, writes a line to
// each time it installs, and fails while the file's .fails is there. It does
// nothing else a Bun is run for: not the tests again.
const bunRan = "MAGPIE_TEST_BUN_RAN"

func init() {
	f := os.Getenv(bunRan)
	if f == "" {
		return
	}
	if len(os.Args) < 2 || os.Args[1] != "install" {
		os.Exit(1)
	}
	w, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		w.WriteString("install\n")
		w.Close()
	}
	if _, err := os.Stat(f + ".fails"); err == nil {
		os.Stderr.WriteString("error: GET https://registry.npmjs.org/zod - 404\nerror: zod@3 failed to resolve\n")
		os.Exit(1)
	}
	os.Mkdir("node_modules", 0o755)
	os.Exit(0)
}

// A plugin whose dependencies didn't install is said with Bun's reason, and
// isn't tried at every look, but is on a sync the user asks for, and an hour
// later by itself.
func TestSyncLocalPluginInstallRetried(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	t.Setenv(bunRan, ran)
	t.Setenv("MAGPIE_BUN", os.Args[0])
	installs := func() int {
		b, _ := os.ReadFile(ran)
		return strings.Count(string(b), "\n")
	}
	fails := ran + ".fails"
	if err := os.WriteFile(fails, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	every := localsEvery
	localsEvery = 0 // every sync looks
	t.Cleanup(func() { localsEvery = every })

	d := newLocalsDAV(t)
	a := d.computer(d.cfg)
	src := filepath.Join(string(a), "greeter")
	writePlugin(t, src, map[string]string{"package.json": `{"name":"greeter","main":"index.ts","dependencies":{"zod":"3"}}`, "index.ts": `import "zod"`})
	addLocal(t, src, nil)
	d.sync(a)
	b := d.computer(d.cfg)

	want := []PluginFailed{{Name: "greeter", Why: "GET https://registry.npmjs.org/zod - 404"}}
	byItself := func() LocalPlugins {
		t.Helper()
		b.use(t)
		if err := Now(context.Background()); err != nil {
			t.Fatal(err)
		}
		return *Status().Plugins
	}
	for i, c := range []struct {
		name string
		sync func() LocalPlugins
		runs int
	}{
		{"the first", func() LocalPlugins { return d.sync(b) }, 1},
		{"one by itself soon after", byItself, 1},
		{"one asked for", func() LocalPlugins { return d.sync(b) }, 2},
	} {
		if got := c.sync(); !slices.Equal(got.Failed, want) {
			t.Errorf("%d, %s: %+v, want %+v", i, c.name, got.Failed, want)
		}
		if n := installs(); n != c.runs {
			t.Errorf("%d, %s: %d installs, want %d", i, c.name, n, c.runs)
		}
	}
	if err := os.Remove(fails); err != nil {
		t.Fatal(err)
	}
	retry := localsRetry
	localsRetry = 0
	t.Cleanup(func() { localsRetry = retry })
	b.use(t)
	if err := Now(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v := Status(); v.Plugins != nil && len(v.Plugins.Failed) > 0 {
		t.Errorf("an hour later, with the package there: %+v", v.Plugins.Failed)
	}
	if n := installs(); n != 3 {
		t.Errorf("an hour later: %d installs, want 3", n)
	}
	if _, code := onlyPlugin(t); code != `import "zod"` {
		t.Errorf("on the list: %q", code)
	}
}

// Between syncs asked for they are looked at every localsEvery, but at once
// after one was added or removed here; a look with nothing new writes
// nothing.
func TestSyncLocalPluginWhen(t *testing.T) {
	d := newLocalsDAV(t)
	a := d.computer(d.cfg)
	d.sync(a)
	now := func() (finds, puts int) {
		t.Helper()
		finds, puts = d.finds, d.puts
		if err := Now(context.Background()); err != nil {
			t.Fatal(err)
		}
		return d.finds - finds, d.puts - puts
	}
	if f, p := now(); f != 0 || p != 0 {
		t.Errorf("looked again at once: %d lists, %d writes", f, p)
	}
	src := filepath.Join(string(a), "greeter")
	writePlugin(t, src, greeter("hello"))
	addLocal(t, src, nil)
	if f, p := now(); f == 0 || p == 0 {
		t.Errorf("not looked at once one was added: %d lists, %d writes", f, p)
	}
	if f, p := now(); f != 0 || p != 0 {
		t.Errorf("looked again at once: %d lists, %d writes", f, p)
	}
	old := localsEvery
	localsEvery = 0
	t.Cleanup(func() { localsEvery = old })
	if f, p := now(); f != 1 || p != 0 {
		t.Errorf("with nothing new: %d lists, %d writes, want 1 and 0", f, p)
	}
}
