package library

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/testenv"
)

// The distro's Claude Code, as its probe found it: in an nvm folder a
// login shell's PATH doesn't reach.
const wslClaudeBin = "/home/me/.nvm/versions/node/v22.11.0/bin/claude"

// biliDistro is a WSL distro, Ubuntu-24.04, for billion-context: Claude
// Code, Pi and Hermes Agent in it, at home (returned) under root. Its
// shell is this machine's /bin/sh with the home as HOME, and on PATH a
// node that says what <home>/.fake-node holds (nothing: no node) and an
// npm that puts fakeDistroBili where its --prefix says, never fetching it
// (a test never reaches the network). The distro's bili records each
// plugin install and remove with the PATH it was run with, which the fake
// bili of bili_test.go then does to the distro's files; bili plugin list
// prints what that fake says. ran counts what ran in each distro.
type biliDistroFake struct {
	home, sys string
	bili      *fakeBili
	ran       *sync.Map
	paths     []string // the PATH of each install and remove
}

const fakeDistroBili = `#!/bin/sh
case "$1" in
--version) echo "0.1.218 (bb21f0c4)";;
plugin)
  case "$2" in
  list) cat "$HOME/.fake-bili-list";;
  install|remove) printf '%s %s|%s\n' "$2" "$3" "$PATH" >> "$HOME/.fake-bili-runs"; echo done;;
  esac;;
esac
`

func newBiliDistro(t *testing.T) *biliDistroFake {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake distro runs sh")
	}
	sandbox(t)
	root := t.TempDir()
	home := filepath.Join(root, "home", "me")
	write(t, filepath.Join(home, ".claude", "settings.json"), "{}\n")
	write(t, filepath.Join(home, ".pi", "agent", "settings.json"), "{}\n")
	write(t, filepath.Join(home, ".hermes", "config.yaml"), "model: {}\n")
	t.Cleanup(agent.FakeWSL(map[string]string{
		"Ubuntu-24.04": "home:/home/me\ndir:.claude\ndir:.pi\ndir:.hermes\nbin:claude " + wslClaudeBin + "\n",
	}, map[string]string{"Ubuntu-24.04": root}))
	f := &biliDistroFake{home: home, sys: t.TempDir(), ran: &sync.Map{}}
	f.bili = &fakeBili{t: t, h: home, on: map[string]bool{}, last: map[string]string{}, proxy: "http://127.0.0.1:18787/bili/"}
	testenv.Program(t, filepath.Join(f.sys, "node"), "#!/bin/sh\n[ -s \"$HOME/.fake-node\" ] || exit 127\ncat \"$HOME/.fake-node\"\n")
	testenv.Program(t, filepath.Join(f.sys, "npm"), `#!/bin/sh
for a in "$@"; do case "$a" in --prefix=*) p=${a#--prefix=};; esac; done
[ -n "$p" ] || { echo "no prefix" >&2; exit 1; }
mkdir -p "$p/bin" && cp "$HOME/.fake-bili-src" "$p/bin/bili" && chmod +x "$p/bin/bili" && echo "added 1 package"
`)
	write(t, filepath.Join(home, ".fake-bili-src"), fakeDistroBili)
	f.list()
	// this computer has no bili: the distro's is its own
	path, run := biliPath, biliRun
	biliPath = func() string { return "" }
	biliRun = func(string, []string, time.Duration, ...string) (string, error) {
		t.Fatal("this computer's bili ran for an agent in WSL")
		return "", nil
	}
	old := biliWSLRun
	biliWSLRun = func(_ time.Duration, args ...string) ([]byte, error) {
		if len(args) != 6 || args[0] != "-d" || args[2] != "-e" || args[3] != "sh" || args[4] != "-lc" {
			t.Fatalf("unexpected wsl.exe %q", args)
		}
		n, _ := f.ran.LoadOrStore(args[1], new(int))
		*n.(*int)++
		runs := filepath.Join(home, ".fake-bili-runs")
		os.Remove(runs)
		cmd := exec.Command("/bin/sh", "-c", args[5])
		cmd.Env = []string{"HOME=" + home, "PATH=" + f.sys + ":/usr/bin:/bin"}
		out, err := cmd.CombinedOutput()
		b, _ := os.ReadFile(runs)
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if l == "" {
				continue
			}
			do, p, _ := strings.Cut(l, "|")
			f.paths = append(f.paths, p)
			if _, err := f.bili.run(append([]string{"plugin"}, strings.Fields(do)...)...); err != nil {
				t.Fatal(err)
			}
			f.list()
		}
		return out, err
	}
	forget := func() {
		biliDistros_.Lock()
		biliDistros_.at, biliDistros_.got = nil, nil
		biliDistros_.Unlock()
	}
	forget()
	t.Cleanup(func() { biliWSLRun, biliPath, biliRun = old, path, run; forget() })
	return f
}

// list writes what the distro's bili plugin list prints.
func (f *biliDistroFake) list() {
	out, _ := f.bili.run("plugin", "list")
	f.bili.runs = f.bili.runs[:len(f.bili.runs)-1]
	write(f.bili.t, filepath.Join(f.home, ".fake-bili-list"), out)
}

func (f *biliDistroFake) node(v string) {
	write(f.bili.t, filepath.Join(f.home, ".fake-node"), v)
	biliDistros_.Lock()
	biliDistros_.at, biliDistros_.got = nil, nil
	biliDistros_.Unlock()
}

func biliRow(t *testing.T, v *BiliView, id string) BiliAgent {
	t.Helper()
	for _, a := range v.Agents {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("%s isn't on the billion-context card: %+v", id, v.Agents)
	return BiliAgent{}
}

const (
	wslDistro = "Ubuntu-24.04"
	wslHermes = "hermes@wsl:Ubuntu-24.04"
)

// Claude Code in WSL gets billion-context (Oxidane1 on X): listed, with
// the distro's own bili, installed there by billion-context's npm install
// and run there with the agent's own folder on PATH, so its plugin lands
// in the distro's ~/.claude, and switched off again byte for byte.
func TestBiliWSL(t *testing.T) {
	f := newBiliDistro(t)
	f.node("v22.11.0\n")
	cc := filepath.Join(f.home, ".claude", "settings.json")
	ccWas := "{\"model\":\"opus\",\n \"env\": {\"ANTHROPIC_BASE_URL\": \"http://172.20.0.1:3425\", \"ANTHROPIC_AUTH_TOKEN\": \"magpie\"}}"
	write(t, cc, ccWas)

	v := ReadBili()
	if a := biliRow(t, v, wslClaude); a.WSL != wslDistro || a.On || a.Asleep || a.NoLane {
		t.Fatalf("WSL Claude Code's row: %+v", a)
	}
	biliRow(t, v, wslPi)
	if a := biliRow(t, v, wslHermes); !a.NoLane || a.On {
		t.Fatalf("WSL Hermes, whose lane is this computer's bili start: %+v", a)
	}
	if len(v.WSL) != 1 || v.WSL[0].Name != wslDistro || v.WSL[0].Path != "" || v.WSL[0].Node != "22.11.0" || v.WSL[0].Need != "" || !strings.HasPrefix(v.WSL[0].Install, "npm install -g billion-context --prefix=~/.local") {
		t.Fatalf("the distro's bili, none installed: %+v", v.WSL)
	}
	if _, err := SetBili(wslClaude, true); err == nil || !strings.Contains(err.Error(), "isn't installed in WSL "+wslDistro) {
		t.Fatalf("switched on with no bili in the distro: %v", err)
	}
	if _, err := SetBili(wslHermes, true); err == nil || !strings.Contains(err.Error(), "can't switch it on there") {
		t.Fatalf("WSL Hermes switched: %v", err)
	}
	if _, err := InstallBiliIn("no-such-distro"); err == nil {
		t.Fatal("installed in a distro no agent is in")
	}
	v, err := InstallBiliIn(strings.ToLower(wslDistro))
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(f.home, ".local", "bin", "bili")
	if d := v.WSL[0]; d.Path != bin || d.Version != "0.1.218" || d.Install != "" || d.ListErr != "" {
		t.Fatalf("the distro's bili after the install: %+v", d)
	}
	if v.Path != "" {
		t.Fatalf("this computer's bili: %q", v.Path)
	}
	v, err = SetBili(wslClaude, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(v.Restart, []string{wslClaude}) || !biliRow(t, v, wslClaude).On {
		t.Fatalf("switched on: restart %v, row %+v", v.Restart, biliRow(t, v, wslClaude))
	}
	if got := read(t, cc); !strings.Contains(got, "/bili/http://172.20.0.1:3425") || !strings.Contains(got, `"DISABLE_AUTO_COMPACT": "0"`) {
		t.Fatalf("the distro's Claude Code isn't sent through bili, compacting:\n%s", got)
	}
	if exists(filepath.Join(os.Getenv("HOME"), ".claude", "settings.json")) && strings.Contains(read(t, filepath.Join(os.Getenv("HOME"), ".claude", "settings.json")), "bili") {
		t.Fatal("the plugin went into this computer's Claude Code")
	}
	if len(f.paths) != 1 || !strings.HasPrefix(f.paths[0], filepath.Dir(wslClaudeBin)+":"+filepath.Join(f.home, ".local", "bin")+":") {
		t.Fatalf("bili ran without Claude Code's folder first on PATH: %q", f.paths)
	}
	// this computer's Claude Code is its own
	if a := biliRow(t, ReadBili(), "claude"); a.On || a.WSL != "" {
		t.Fatalf("this computer's Claude Code: %+v", a)
	}
	if _, err := SetBili(wslClaude, false); err != nil {
		t.Fatal(err)
	}
	if got := read(t, cc); got != ccWas {
		t.Fatalf("the distro's settings.json:\n%s\nwant\n%s", got, ccWas)
	}
	for _, p := range []string{cc + ".bili-bak", cc + ".bili-last", filepath.Join(f.home, ".claude", "commands", "acp-cache.md")} {
		if exists(p) {
			t.Fatalf("%s left behind", p)
		}
	}
	if biliRow(t, ReadBili(), wslClaude).On {
		t.Fatal("switched off, still on")
	}
	if want := []string{"plugin install claude", "plugin remove claude"}; !slices.Equal(filter(f.bili.runs, "plugin install", "plugin remove"), want) {
		t.Fatalf("ran %v, want %v", f.bili.runs, want)
	}
}

// What the user clicks waits for wsl.exe: on a busy Windows the page's 2s
// for "which distros run" ran out after npm's minute-long install, and the
// live run on xiaomi-gpu said "npm installed billion-context, but bili
// still isn't found" with bili installed (Oxidane1 on X).
func TestBiliWSLClickWaitsForWSL(t *testing.T) {
	f := newBiliDistro(t)
	f.node("v22.11.0\n")
	cc := filepath.Join(f.home, ".claude", "settings.json")
	write(t, cc, `{"env":{"ANTHROPIC_BASE_URL":"http://172.20.0.1:3425"}}`)
	was := biliWSLUp
	// wsl.exe answers later than a page read waits
	biliWSLUp = func(string) bool { return false }
	t.Cleanup(func() { biliWSLUp = was })
	v, err := InstallBiliIn(wslDistro)
	if err != nil {
		t.Fatal("install: ", err)
	}
	// the page shows the view a click answers with: the distro just used,
	// with its bili, not asleep
	if len(v.WSL) != 1 || v.WSL[0].Asleep || v.WSL[0].Path == "" {
		t.Fatalf("after the install: %+v", v.WSL)
	}
	if v, err = SetBili(wslClaude, true); err != nil {
		t.Fatal("on: ", err)
	}
	if !strings.Contains(read(t, cc), "/bili/") {
		t.Fatalf("not switched on:\n%s", read(t, cc))
	}
	if a := biliRow(t, v, wslClaude); a.Asleep || !a.On {
		t.Fatalf("after switching on: %+v", a)
	}
	// a page read on its own still gives wsl.exe its 2s
	if a := biliRow(t, ReadBili(), wslClaude); !a.Asleep {
		t.Fatalf("a page read waited on a late wsl.exe: %+v", a)
	}
}

// A distro billion-context can't run in says why on its card, and isn't
// offered an install: no Node.js, a Node.js older than 20, or no npm.
func TestBiliWSLNeedsNode(t *testing.T) {
	f := newBiliDistro(t)
	for _, c := range []struct{ node, need, says string }{
		{"", "node", "has no Node.js"},
		{"v18.19.1\n", "node-old", "has Node.js 18.19.1"},
	} {
		f.node(c.node)
		v := ReadBili()
		if len(v.WSL) != 1 || v.WSL[0].Need != c.need || v.WSL[0].Install != "" {
			t.Fatalf("node %q: %+v", c.node, v.WSL)
		}
		if _, err := InstallBiliIn(wslDistro); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Fatalf("node %q: installed anyway, or said %v", c.node, err)
		}
	}
	f.node("v22.11.0\n")
	os.Remove(filepath.Join(f.sys, "npm"))
	if v := ReadBili(); v.WSL[0].Need != "npm" || v.WSL[0].Install != "" {
		t.Fatalf("no npm: %+v", v.WSL)
	}
	if _, err := InstallBiliIn(wslDistro); err == nil || !strings.Contains(err.Error(), "no npm") {
		t.Fatalf("no npm, installed anyway: %v", err)
	}
	if exists(filepath.Join(f.home, ".local", "bin", "bili")) {
		t.Fatal("bili was installed")
	}
}

// A stopped distro is never started for billion-context (#3896): its
// agents are listed asleep, and switching or installing says to start it.
func TestBiliWSLAsleep(t *testing.T) {
	f := newBiliDistro(t)
	f.node("v22.11.0\n")
	if a := biliRow(t, ReadBili(), wslClaude); a.Asleep {
		t.Fatalf("running, yet asleep: %+v", a)
	}
	agent.StopFakeWSL(wslDistro)
	before := runsIn(f.ran, wslDistro)
	v := ReadBili()
	if a := biliRow(t, v, wslClaude); !a.Asleep || a.On {
		t.Fatalf("a stopped distro's Claude Code: %+v", a)
	}
	if len(v.WSL) != 1 || !v.WSL[0].Asleep || v.WSL[0].Install != "" {
		t.Fatalf("a stopped distro's bili: %+v", v.WSL)
	}
	if _, err := SetBili(wslClaude, true); err == nil || !strings.Contains(err.Error(), "isn't running") {
		t.Fatalf("switched in a stopped distro: %v", err)
	}
	if _, err := InstallBiliIn(wslDistro); err == nil || !strings.Contains(err.Error(), "isn't running") {
		t.Fatalf("installed in a stopped distro: %v", err)
	}
	if n := runsIn(f.ran, wslDistro) - before; n != 0 {
		t.Fatalf("%d commands ran in the stopped distro, each starting it", n)
	}
}

// A distro's row and its card come from one ask of whether it runs: on a
// busy machine wsl.exe can be late for the second ask of a read, and the
// live run on xiaomi-gpu showed Claude Code awake beside its distro's card
// asleep.
func TestBiliWSLOneAskARead(t *testing.T) {
	f := newBiliDistro(t)
	f.node("v22.11.0\n")
	asks := 0
	was := biliWSLUp
	biliWSLUp = func(d string) bool { asks++; return asks == 1 && was(d) }
	t.Cleanup(func() { biliWSLUp = was })
	v := ReadBili()
	if a := biliRow(t, v, wslClaude); a.Asleep {
		t.Fatalf("first ask said running, yet the row is asleep: %+v", a)
	}
	if len(v.WSL) != 1 || v.WSL[0].Asleep || v.WSL[0].Install == "" {
		t.Fatalf("the card disagrees with its row: %+v", v.WSL)
	}
	if asks != 1 {
		t.Fatalf("whether %s runs was asked %d times in one read", wslDistro, asks)
	}
}

func TestParseBiliDistro(t *testing.T) {
	out := "node:v20.0.0\nnpm:/usr/bin/npm\nbin:/home/me/.local/bin/bili\n--version\n2026-11-09T23:44:06.211 [warn] x\n0.1.218 (abc)\n--list\nagent  status  version  updates via\nclaude  installed (0.1.218)  -  npm\npi  not installed  -  npm\n"
	d := parseBiliDistro("D", out)
	if d.Path != "/home/me/.local/bin/bili" || d.Version != "0.1.218" || d.Node != "20.0.0" || d.Need != "" || !biliOn(d.list["claude"]) || biliOn(d.list["pi"]) {
		t.Fatalf("%+v", d)
	}
	if d := parseBiliDistro("D", "node:v22.1.0\nnpm:\n"); d.Need != "npm" || d.Install != "" {
		t.Fatalf("no npm: %+v", d)
	}
	if d := parseBiliDistro("D", "node:v22.1.0\nnpm:/mnt/c/Program Files/nodejs/npm\n"); d.Need != "npm" {
		t.Fatalf("Windows' npm counted as the distro's: %+v", d)
	}
}
