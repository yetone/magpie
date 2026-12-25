package plugin

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// exitPlugin is a plugin folder named name whose index.js is js, with
// files beside it, or in place of its package.json, by their names.
func exitPlugin(t *testing.T, name, js string, files ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	files = append([]string{"package.json", `{"name":"` + name + `","version":"1.0.0","main":"./index.js"}`, "index.js", js}, files...)
	for i := 0; i < len(files); i += 2 {
		p := filepath.Join(dir, filepath.FromSlash(files[i]))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(files[i+1]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// hostWith puts the plugins at specs on the list, testdata/fake last,
// and gives how each loaded, by its folder's name. fakeco has to be
// there: one plugin's end is never another's.
func hostWith(t *testing.T, ctx context.Context, specs ...string) map[string]Loaded {
	t.Helper()
	fake, _ := filepath.Abs("testdata/fake/index.js")
	l := List{}
	for _, s := range append(specs, fake) {
		l.Plugins = append(l.Plugins, Entry{Spec: s})
	}
	if err := save(l); err != nil {
		t.Fatal(err)
	}
	Restart()
	return loadedNow(t, ctx)
}

func loadedNow(t *testing.T, ctx context.Context) map[string]Loaded {
	t.Helper()
	ps, err := Providers(ctx)
	if err != nil {
		t.Fatalf("no plugin starts: %v", err)
	}
	if !slices.ContainsFunc(ps, func(p Provider) bool { return p.ID == "fakeco" }) {
		t.Errorf("the plugin beside them gives no provider: %+v", ps)
	}
	ls, err := Plugins(ctx)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Loaded{}
	for _, x := range ls {
		by[filepath.Base(x.Spec)] = x
	}
	return by
}

// A plugin that ends its process as it loads ended every plugin's: npm's
// orca, a command and no plugin, calls process.exit(1) as it is imported,
// and no plugin started, no sign-in opened, until it was removed
// (meetingzw on X). Each way to ask for it is that plugin's error alone,
// one caught by the plugin's own code or asked for in a dependency too.
func TestPluginExitEndsOnlyItself(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	hooks := "module.exports.P = async () => ({})\n"
	in := func(body string) string { return "module.exports.P = async () => {\n" + body + "\nreturn {} }\n" }
	want := map[string]string{} // plugin → the call its error names
	var specs []string
	add := func(name, how, js string, files ...string) {
		want[name] = how
		specs = append(specs, exitPlugin(t, name, js, files...))
	}
	add("command", "process.exit(1)", "console.log('Unrecognized command. Run `command --help`')\nprocess.exit(1)\n")
	add("esm", "process.exit(0)", "import { exit } from 'node:process'\nexit(0)\nexport const P = async () => ({})\n")
	add("after-await", "process.exit(2)", "await Bun.sleep(5)\nprocess.exit(2)\nexport const P = async () => ({})\n")
	add("dep", "process.exit(1)", "require('./node_modules/quits')\n"+hooks, "node_modules/quits/index.js", "process.exit(1)\n")
	add("in-function", "process.exit()", in("await Bun.sleep(5); process.exit()"))
	add("caught", "process.exit(1)", in("for (let i = 0; i < 3; i++) try { process.exit(1) } catch {}"))
	add("timer", "process.exit(1)", in("await new Promise(() => setTimeout(() => process.exit(1), 5))"))
	add("really", "process.reallyExit(1)", in("process.reallyExit(1)"))
	add("abort", "process.abort()", in("process.abort()"))
	add("kill", `process.kill(process.pid, "SIGTERM")`, in("process.kill(process.pid)"))
	add("kill9", `process.kill(process.pid, "SIGKILL")`, in("process.kill(process.pid, 9)"))
	add("config", "process.exit(1)", "module.exports.P = async () => ({ config: async () => process.exit(1) })\n")
	// what ends nothing goes as ever
	fine := exitPlugin(t, "fine", in(`
  process.kill(process.pid, 0)
  if (process.platform !== "win32") {
    const heard = new Promise((r) => process.once("SIGUSR2", r))
    process.kill(process.pid, "SIGUSR2")
    await heard
    const term = new Promise((r) => process.once("SIGTERM", r))
    process.kill(process.pid)
    await term
  }
  let gone = ""
  try { process.kill(2 ** 30, 0) } catch (e) { gone = e.code }
  if (gone !== "ESRCH") throw new Error("kill of another: " + gone)`))
	got := hostWith(t, ctx, append(specs, fine)...)
	for name, how := range want {
		x := got[name]
		if x.Ended != how || !strings.Contains(x.Error, name+" called "+how+" while loading") || !strings.Contains(x.Error, "Plugins › Installed") || x.Crashed {
			t.Errorf("%s = %+v, want its end %s", name, x, how)
		}
	}
	for _, name := range []string{"fine", "index.js"} {
		if x, ok := got[name]; !ok || x.Error != "" || x.Ended != "" {
			t.Errorf("%s = %+v, want it loaded", name, x)
		}
	}
}

// One that ends its process once it is loaded, in a call or on a timer:
// the call is answered with an error that names it, and every plugin
// stays up, on the same host. The host itself still leaves when magpie
// closes its input, whatever the plugin does as it goes.
func TestPluginExitAfterItLoaded(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	left := filepath.Join(t.TempDir(), "left")
	late := exitPlugin(t, "late", `
const fs = require("node:fs")
let ticks = 0
process.on("exit", (code) => {
  fs.writeFileSync(process.env.LATE_LEFT, String(code))
  try { process.exit(7) } catch { fs.writeFileSync(process.env.LATE_LEFT, "an end refused") }
})
module.exports.P = async () => {
  setInterval(() => { ticks++; process.exit(1) }, 5)
  return { tool: {
    quit: { description: "Ends the process.", args: {}, execute: async () => { process.exit(1) } },
    ticks: { description: "Counts.", args: {}, execute: async () => String(ticks) },
  } }
}
`)
	t.Setenv("LATE_LEFT", left)
	if x := hostWith(t, ctx, late)["late"]; x.Error != "" {
		t.Fatalf("late = %+v, want it loaded", x)
	}
	hostMu.Lock()
	h := current
	hostMu.Unlock()
	_, err := RunTool(ctx, late, "quit", nil, "claude")
	if err == nil || !strings.Contains(err.Error(), "late called process.exit(1)") || !strings.Contains(err.Error(), "Plugins › Installed") || strings.Contains(err.Error(), "magpie ") {
		t.Fatalf("quit = %v, want an error that names the plugin", err)
	}
	for {
		a, err := RunTool(ctx, late, "ticks", nil, "claude")
		if err != nil {
			t.Fatal(err)
		}
		if a.Text != "0" && a.Text != "1" && a.Text != "2" {
			break // its timer goes on asking
		}
		time.Sleep(5 * time.Millisecond)
	}
	loadedNow(t, ctx)
	hostMu.Lock()
	same := h != nil && current == h
	hostMu.Unlock()
	if !same || !h.alive() {
		t.Fatal("the host ended with the plugin's exit")
	}
	Restart()
	select {
	case <-h.dead:
	case <-ctx.Done():
		t.Fatal("the host doesn't leave")
	}
	if b, _ := os.ReadFile(left); string(b) != "0" {
		t.Fatalf("the host left with %q, want its own exit 0", b)
	}
}

// Code that asks to end the process over and over, never letting the
// event loop turn, would hold every plugin up: the host does end then,
// and is started without the plugin.
func TestPluginExitForever(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	spin := exitPlugin(t, "spin", "for (;;) try { process.exit(1) } catch {}\n")
	x := hostWith(t, ctx, spin)["spin"]
	if !x.Crashed || !strings.Contains(x.Error, "called process.exit(1) over and over") {
		t.Fatalf("spin = %+v", x)
	}
}

// A plugin the host dies loading, by a crash host.js can't stop, is left
// out and named, and the others start. The one blamed is the one that did
// it, wherever it is on the list, and when what it began kills the host
// as another loads.
func TestPluginThatCrashesTheHostIsLeftOut(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	ok := "module.exports.P = async () => ({})\n"
	a := exitPlugin(t, "a", ok)
	crash := exitPlugin(t, "crash", "console.error('native binding: bad magic')\n"+dieJS+"\n"+ok)
	later := exitPlugin(t, "later", "module.exports.P = async () => { setTimeout(() => {"+dieJS+"}, 20); return {} }\n")
	slow := exitPlugin(t, "slow", "module.exports.P = async () => { await Bun.sleep(500); return {} }\n")
	got := hostWith(t, ctx, a, crash, later, slow)
	for _, name := range []string{"crash", "later"} {
		x := got[name]
		if !x.Crashed || !strings.Contains(x.Error, name+" ended the process every plugin runs in while it loaded") || !strings.Contains(x.Error, "Plugins › Installed") {
			t.Errorf("%s = %+v, want it left out", name, x)
		}
	}
	if !strings.Contains(got["crash"].Error, "native binding: bad magic") {
		t.Errorf("crash's error has not what it said: %s", got["crash"].Error)
	}
	for _, name := range []string{"a", "slow", "index.js"} {
		if x, ok := got[name]; !ok || x.Error != "" {
			t.Errorf("%s = %+v, want it loaded", name, x)
		}
	}
	if n := len(Load().Plugins); n != 5 {
		t.Fatalf("%d plugins on the list, want all 5 kept", n)
	}
}

// crashing is a plugin's index.js that notes each of its loads in the
// file CRASH_LOADS names and then ends the host as a native crash does,
// for as long as the file CRASH_MENDED names isn't there. loads counts
// them, and mend writes that file.
func crashing(t *testing.T) (js string, loads func() int, mend func()) {
	t.Helper()
	dir := t.TempDir()
	tried, mended := filepath.Join(dir, "loads"), filepath.Join(dir, "mended")
	t.Setenv("CRASH_LOADS", tried)
	t.Setenv("CRASH_MENDED", mended)
	js = `const fs = require("node:fs")
fs.appendFileSync(process.env.CRASH_LOADS, "x")
if (!fs.existsSync(process.env.CRASH_MENDED)) ` + dieJS + `
module.exports.P = async () => ({})
`
	return js, func() int {
			b, err := os.ReadFile(tried)
			if err != nil {
				t.Fatal(err)
			}
			return len(b)
		}, func() {
			if err := os.WriteFile(mended, nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
}

// TestLeftOutOtherMagpie is the next magpie of
// TestPluginLeftOutStaysOutAcrossRestarts: it starts the plugins and says
// how each loaded.
func TestLeftOutOtherMagpie(t *testing.T) {
	if os.Getenv("MAGPIE_LEFT_OUT_OTHER") == "" {
		t.Skip("run by TestPluginLeftOutStaysOutAcrossRestarts")
	}
	t.Cleanup(Settle)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	b, err := json.Marshal(loadedNow(t, ctx))
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout.WriteString("loaded " + string(b) + "\n")
}

// A plugin left out is never loaded by a restart alone, of the host or of
// magpie: the crash isn't run again to find it, and no other plugin is
// left out for it. Even what made it crash being gone is the user's to
// say: they switch it off and on, and it is loaded.
func TestPluginLeftOutStaysOutAcrossRestarts(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	js, loads, mend := crashing(t)
	a := exitPlugin(t, "a", "module.exports.P = async () => ({})\n")
	crash := exitPlugin(t, "crash", js)
	check := func(when string, got map[string]Loaded, out bool) {
		t.Helper()
		for _, name := range []string{"a", "crash", "index.js"} {
			x, ok := got[name]
			if want := out && name == "crash"; !ok || x.Crashed != want || (x.Error != "") != want {
				t.Errorf("%s: %s = %+v, want it left out: %v", when, name, x, want)
			}
		}
	}
	check("found", hostWith(t, ctx, a, crash), true)
	n := loads()
	Restart()
	check("the host started again", loadedNow(t, ctx), true)

	mend()
	other := exec.Command(os.Args[0], "-test.run=^TestLeftOutOtherMagpie$", "-test.count=1", "-test.v")
	other.Env = append(os.Environ(), "MAGPIE_LEFT_OUT_OTHER=1")
	out, err := other.CombinedOutput()
	if err != nil {
		t.Fatalf("the next magpie: %v\n%s", err, out)
	}
	var next map[string]Loaded
	for l := range strings.Lines(string(out)) {
		if b, ok := strings.CutPrefix(l, "loaded "); ok {
			if err := json.Unmarshal([]byte(b), &next); err != nil {
				t.Fatal(err)
			}
		}
	}
	check("the next magpie", next, true)
	if got := loads(); got != n {
		t.Errorf("loaded %d times more by a restart alone", got-n)
	}

	for _, off := range []bool{true, false} {
		if err := SetOff(crash, off); err != nil {
			t.Fatal(err)
		}
	}
	check("switched off and on", loadedNow(t, ctx), false)
	if got := loads(); got != n+1 {
		t.Errorf("switched off and on, it was loaded %d times, want once", got-n)
	}
}

// One left out is loaded again when the user switches it off and, with
// hosts started in between, on again; crashing still, it is left out
// again and the others start. A file of a plugin in a folder changed is
// another try too.
func TestPluginLeftOutIsTriedAgain(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	js, loads, _ := crashing(t)
	crash := exitPlugin(t, "crash", js)
	if x := hostWith(t, ctx, crash)["crash"]; !x.Crashed {
		t.Fatalf("crash = %+v, want it left out", x)
	}
	n := loads()
	if err := SetOff(crash, true); err != nil {
		t.Fatal(err)
	}
	if x, ok := loadedNow(t, ctx)["crash"]; ok {
		t.Errorf("switched off, it is a row still: %+v", x)
	}
	if err := SetOff(crash, false); err != nil {
		t.Fatal(err)
	}
	if x := loadedNow(t, ctx)["crash"]; !x.Crashed {
		t.Errorf("switched on, crashing still = %+v, want it left out", x)
	}
	if loads() == n {
		t.Error("switched off and on, it wasn't tried again")
	}

	// plugins.json written by something else says the same
	n = loads()
	for _, off := range []bool{true, false} {
		l := Load()
		for i := range l.Plugins {
			l.Plugins[i].Off = off && l.Plugins[i].Spec == crash
		}
		if err := save(l); err != nil {
			t.Fatal(err)
		}
		Restart()
		loadedNow(t, ctx)
	}
	if loads() == n {
		t.Error("written off and on in plugins.json, it wasn't tried again")
	}

	if err := os.WriteFile(filepath.Join(crash, "index.js"), []byte("module.exports.P = async () => ({})\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	Restart()
	if x := loadedNow(t, ctx)["crash"]; x.Error != "" {
		t.Errorf("with its file mended = %+v, want it loaded", x)
	}
}

// Installing a new version of one left out loads it, by Update on its row
// and by another magpie's.
func TestPluginLeftOutLoadsItsNewVersion(t *testing.T) {
	const pkg = "opencode-crash-auth"
	js, loads, _ := crashing(t)
	at := time.Now().Add(-72 * time.Hour)
	for how, install := range map[string]func(context.Context) error{
		"Update":         func(ctx context.Context) error { return Upgrade(ctx, pkg) },
		"another magpie": func(ctx context.Context) error { return installAt(ctx, pkg, "1.0.1") },
	} {
		t.Run(how, func(t *testing.T) {
			sandbox(t)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			versions := func(newest string, vs ...string) {
				published := map[string]time.Time{}
				for _, v := range vs {
					published[v] = at
				}
				registryOf(t, pkg, published, newest, map[string]string{"1.0.0": js})
			}
			versions("1.0.0", "1.0.0")
			e, err := Add(ctx, "npm:"+pkg)
			if err != nil {
				t.Fatal(err)
			}
			row := func() Loaded {
				t.Helper()
				ls, err := Plugins(ctx)
				if err != nil {
					t.Fatal(err)
				}
				i := slices.IndexFunc(ls, func(x Loaded) bool { return x.Spec == e.Spec })
				if i < 0 {
					t.Fatalf("no row for %s: %+v", e.Spec, ls)
				}
				return ls[i]
			}
			if x := row(); !x.Crashed {
				t.Fatalf("1.0.0 = %+v, want it left out", x)
			}
			n := loads()
			versions("1.0.1", "1.0.0", "1.0.1")
			if err := install(ctx); err != nil {
				t.Fatal(err)
			}
			Restart()
			if x := row(); x.Error != "" || x.Crashed || Installed(pkg) != "1.0.1" {
				t.Errorf("%s installed = %+v, want it loaded", Installed(pkg), x)
			}
			if got := loads(); got != n {
				t.Errorf("1.0.0 was loaded %d times more", got-n)
			}
		})
	}
}

// A host that died in one plugin's load by what isn't the plugin's (the
// system out of memory) leaves no plugin out: it didn't die in that load
// again.
func TestPluginHostDeathOnceLeavesNoneOut(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	js, loads, _ := crashing(t)
	// the first host's load of it, side by side, and the next one's
	js = strings.Replace(js, "if (!fs.existsSync(process.env.CRASH_MENDED))", `if (fs.readFileSync(process.env.CRASH_LOADS).length <= 2)`, 1)
	for name, x := range hostWith(t, ctx, exitPlugin(t, "unlucky", js)) {
		if x.Error != "" || x.Crashed {
			t.Errorf("%s = %+v, want it loaded", name, x)
		}
	}
	if n := loads(); n != 3 {
		t.Errorf("loaded %d times, want 3", n)
	}
	if m := leftOuts(); len(m) != 0 {
		t.Errorf("left out: %v", m)
	}
}

// A search whose caller has no more time goes on where it was with the
// next one: the plugin it suspected is loaded first then, not after every
// other plugin again.
func TestPluginCrashSearchGoesOn(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	js, loads, _ := crashing(t)
	slow := exitPlugin(t, "slow", "module.exports.P = async () => { await Bun.sleep(1000); return {} }\n")
	crash := exitPlugin(t, "crash", js)
	hostMu.Lock()
	suspects = []string{crash} // what a search that ran out of time leaves
	hostMu.Unlock()
	if x := hostWith(t, ctx, slow, crash)["crash"]; !x.Crashed {
		t.Fatalf("crash = %+v, want it left out", x)
	}
	if n := loads(); n != 2 { // side by side, then first and alone
		t.Errorf("loaded %d times, want 2: the search began again", n)
	}
	hostMu.Lock()
	defer hostMu.Unlock()
	if len(suspects) != 0 {
		t.Errorf("the search ended and leaves %v", suspects)
	}
}
