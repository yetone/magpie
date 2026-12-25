package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/testenv"
)

// probeTimeout is a folder with a timeout(1), which a distro has
// (coreutils) and macOS before 27 hasn't: the probe asks versions under it.
func probeTimeout(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if _, err := os.Stat("/usr/bin/timeout"); err != nil {
		testenv.Program(t, filepath.Join(d, "timeout"), "#!/bin/sh\nshift\nexec \"$@\"\n")
	}
	return d
}

// The Pi of Pi's own install script is found in a WSL distro, with its
// version (huoxin on X). With none of the home's bin folders on PATH, as in
// a new Ubuntu, its pi is in ~/.pi/agent/bin alone, and the PATH line the
// script offers goes in ~/.bashrc, which the probe's shell doesn't read.
func TestWSLProbeFindsPiInstallers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the probe runs in a Linux distro")
	}
	// the release's pi is a node script: with a node of nvm's, which that
	// shell hasn't on PATH either, it can't be run for its version
	const script = "#!/usr/bin/env magpie-test-no-node\n"
	const own = "#!/bin/sh\necho 0.73.1\n"
	for _, sh := range []string{"/bin/sh", "/bin/dash"} {
		if _, err := os.Stat(sh); err != nil {
			continue
		}
		for _, c := range []struct {
			name string
			// lay sets home up, and gives the pi to find, its version and
			// PI_CODING_AGENT_DIR
			lay func(home string) (bin, version, dir string)
		}{
			{"as installed", func(home string) (string, string, string) {
				return testenv.LayPi(t, filepath.Join(home, ".pi", "agent"), "1.11.0", script), "1.11.0", ""
			}},
			{"PI_CODING_AGENT_DIR", func(home string) (string, string, string) {
				d := filepath.Join(home, "my pi")
				return testenv.LayPi(t, d, "1.11.0", script), "1.11.0", d
			}},
			{"PI_CODING_AGENT_DIR from ~", func(home string) (string, string, string) {
				return testenv.LayPi(t, filepath.Join(home, "pi"), "1.11.0", script), "1.11.0", "~/pi"
			}},
			{"a link in ~/.local/bin", func(home string) (string, string, string) {
				bin := testenv.LayPi(t, filepath.Join(home, ".pi", "agent"), "1.11.0", script)
				at := filepath.Join(home, ".local", "bin", "pi")
				link(t, bin, at)
				return at, "1.11.0", ""
			}},
			{"the user's own first", func(home string) (string, string, string) {
				testenv.LayPi(t, filepath.Join(home, ".pi", "agent"), "1.11.0", script)
				at := filepath.Join(home, ".bun", "bin", "pi")
				testenv.Program(t, at, own)
				return at, "0.73.1", ""
			}},
			{"a folder that isn't the script's", func(home string) (string, string, string) {
				bin := testenv.LayPi(t, filepath.Join(home, ".pi", "agent"), "1.11.0", own)
				os.Remove(filepath.Join(home, ".pi", "agent", "install", "managed-install.json"))
				return bin, "0.73.1", "" // asked of it, as of any other
			}},
			{"a version that is a path", func(home string) (string, string, string) {
				bin := testenv.LayPi(t, filepath.Join(home, ".pi", "agent"), "1.11.0", script)
				file(t, filepath.Join(home, ".pi", "agent", "install", "current-version"), "../releases/1.11.0\n")
				return bin, "", ""
			}},
			{"on a Windows drive", func(home string) (string, string, string) {
				testenv.LayPi(t, filepath.Join(home, "winc", "Users", "me", ".pi", "agent"), "1.11.0", script)
				link(t, filepath.Join(home, "winc", "Users", "me", ".pi"), filepath.Join(home, ".pi"))
				return "", "", ""
			}},
		} {
			t.Run(filepath.Base(sh)+"/"+c.name, func(t *testing.T) {
				home, _ := filepath.EvalSymlinks(t.TempDir())
				bin, version, dir := c.lay(home)
				mounts := file(t, filepath.Join(t.TempDir(), "mounts"), "/dev/sdc / ext4 rw 0 0\nC:\\134 "+filepath.Join(home, "winc")+" 9p rw 0 0\n")
				cmd := exec.Command(sh, "-c", strings.ReplaceAll(wslProbeScript(), "/proc/mounts", mounts))
				cmd.Env = []string{"HOME=" + home, "PATH=" + probeTimeout(t) + ":/usr/bin:/bin"}
				if dir != "" {
					cmd.Env = append(cmd.Env, "PI_CODING_AGENT_DIR="+dir)
				}
				out, err := cmd.Output()
				if err != nil {
					t.Fatalf("%v: %s", err, out)
				}
				d := parseProbe("U", string(out))
				if d == nil {
					t.Fatalf("not read:\n%s", out)
				}
				if d.Paths["pi"] != bin || d.Versions["pi"] != version || d.Has["bin:pi"] != (bin != "") {
					t.Fatalf("pi %q %q, want %q %q; the probe said:\n%s", d.Paths["pi"], d.Versions["pi"], bin, version, out)
				}
			})
		}
	}
}

// The agents whose install script puts the command in a folder of its own,
// on PATH from ~/.bashrc alone, are found in a WSL distro too: OpenCode with
// its version, which its config goes by, and each after one the user put
// elsewhere.
func TestWSLProbeFindsInstallersOwnFolders(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the probe runs in a Linux distro")
	}
	for _, sh := range []string{"/bin/sh", "/bin/dash"} {
		if _, err := os.Stat(sh); err != nil {
			continue
		}
		t.Run(filepath.Base(sh), func(t *testing.T) {
			home, _ := filepath.EvalSymlinks(t.TempDir())
			probe := func() *distro {
				t.Helper()
				cmd := exec.Command(sh, "-c", wslProbeScript())
				cmd.Env = []string{"HOME=" + home, "PATH=" + probeTimeout(t) + ":/usr/bin:/bin"}
				out, err := cmd.Output()
				if err != nil {
					t.Fatalf("%v: %s", err, out)
				}
				d := parseProbe("U", string(out))
				if d == nil {
					t.Fatalf("not read:\n%s", out)
				}
				return d
			}
			kinds := map[string]string{"opencode": ".opencode", "mimo": ".mimocode", "kimi": ".kimi-code"}
			at := map[string]string{}
			for name, dir := range kinds {
				at[name] = filepath.Join(home, dir, "bin", name)
				testenv.Program(t, at[name], "#!/bin/sh\necho 2.4.4\n")
			}
			d := probe()
			for name := range kinds {
				if d.Paths[name] != at[name] || !d.Has["bin:"+name] {
					t.Errorf("%s found at %q, want its installer's %q", name, d.Paths[name], at[name])
				}
			}
			if d.Versions["opencode"] != "2.4.4" {
				t.Errorf("OpenCode's version read as %q, want 2.4.4", d.Versions["opencode"])
			}
			for name := range kinds {
				at[name] = filepath.Join(home, ".bun", "bin", name)
				testenv.Program(t, at[name], "#!/bin/sh\necho 1.18.32\n")
			}
			d = probe()
			for name := range kinds {
				if d.Paths[name] != at[name] {
					t.Errorf("%s found at %q, want the user's own %q", name, d.Paths[name], at[name])
				}
			}
		})
	}
}

// piReleased serves v as the newest Pi of pi.dev, and has npm's registry
// say another, which an update of Pi's install script's Pi isn't to.
func piReleased(t *testing.T, v string) {
	t.Helper()
	pi := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"ok":true,"version":"` + v + `","packageName":"@earendil-works/pi-coding-agent"}`))
	}))
	npm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"version":"9.9.9"}`))
	}))
	useRegistry(t, npm.URL)
	was := piReleases
	piReleases = pi.URL
	versions, latests, wslProbes = memo{}, memo{}, memo{}
	t.Cleanup(func() {
		pi.Close()
		npm.Close()
		piReleases = was
		versions, latests, wslProbes = memo{}, memo{}, memo{}
	})
}

// The Pi of Pi's install script, in its own folder alone, is on the Agents
// page with its version and pi.dev's newest, and is updated by pi update
// through its launcher, never by npm beside it (huoxin on X). An npm Pi on
// PATH comes before it and is npm's to update.
func TestPiInstallersUpdate(t *testing.T) {
	home := syncHome(t)
	home, _ = filepath.EvalSymlinks(home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PI_CODING_AGENT_DIR", "")
	t.Setenv("PATH", t.TempDir())
	piReleased(t, "1.12.0")
	dir := filepath.Join(home, ".pi", "agent")
	bin := testenv.LayPi(t, dir, "1.11.0", "#!/bin/sh\necho 1.11.0\n")
	proc.Forget()
	t.Cleanup(proc.Forget)

	oldVer, oldRun, oldCheck := runVersion, runUpdate, runCheck
	t.Cleanup(func() { runVersion, runUpdate, runCheck = oldVer, oldRun, oldCheck })
	runVersion = func(bin string) string {
		t.Errorf("%s was run for its version", bin)
		return ""
	}
	runCheck = func(context.Context, string, []string) (string, int, error) { return "1.12.0", 0, nil }
	var ran [][]string
	runUpdate = func(_ context.Context, u *updater) ([]byte, error) {
		ran = append(ran, u.cmd)
		testenv.LayPi(t, dir, "1.12.0", "#!/bin/sh\necho 1.12.0\n") // the launcher is written as it was
		return []byte("Updated pi to 1.12.0"), nil
	}

	a := pi(home)
	if got := a.BinPath(); got != bin {
		t.Fatalf("BinPath() = %q, want the installer's %q", got, bin)
	}
	shown := filepath.Base(bin) + " update"
	c, ok := a.CLI()
	if !ok || c.Path != bin || c.Version != "1.11.0" || c.Latest != "1.12.0" || !c.Update || c.Via != "self" || c.Command != shown {
		t.Fatalf("before: %+v %v", c, ok)
	}
	if c, err := a.UpdateCLI(); err != nil || c.Version != "1.12.0" || c.Update {
		t.Fatalf("after: %+v, %v", c, err)
	}
	if want := [][]string{{bin, "update"}}; !reflect.DeepEqual(ran, want) {
		t.Fatalf("ran %q, want %q", ran, want)
	}
	if runtime.GOOS == "windows" {
		return // links; the installer puts its folder on the user's PATH there
	}

	// the installer's link to it in a folder of PATH
	local := filepath.Join(home, ".local", "bin")
	at := link(t, bin, filepath.Join(local, "pi"))
	t.Setenv("PATH", local)
	proc.Forget()
	if c, ok := a.CLI(); !ok || c.Path != at || c.Version != "1.12.0" || c.Via != "self" || c.Command != "pi update" {
		t.Errorf("linked: %+v %v", c, ok)
	}

	// npm's on PATH
	runVersion = func(string) string { return "0.73.1" }
	npm := filepath.Join(home, "npm")
	file(t, filepath.Join(npm, "bin", "npm"), "#!/bin/sh\n")
	mine := fakePiInstall(t, npm)
	t.Setenv("PATH", filepath.Dir(mine))
	proc.Forget()
	if c, ok := a.CLI(); !ok || c.Path != mine || c.Version != "0.73.1" || c.Latest != "9.9.9" || c.Via != "npm" || !strings.HasPrefix(c.Command, "npm install -g ") {
		t.Errorf("npm's: %+v %v", c, ok)
	}
}

// The same in a WSL distro: what is asked of it is run here, by sh, in a
// home that has Node from nvm, which no PATH there has.
func TestWSLPiInstallersUpdate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the script runs in a Linux distro")
	}
	piReleased(t, "1.12.0")
	home, _ := filepath.EvalSymlinks(t.TempDir())
	dir := filepath.Join(home, ".pi", "agent")
	ran := filepath.Join(home, "ran")
	bin := testenv.LayPi(t, dir, "1.11.0", "#!/bin/sh\ntouch '"+ran+"'\n")
	node := filepath.Join(home, ".nvm", "versions", "node", "v24.1.0", "bin")
	file(t, filepath.Join(node, "npm"), "#!/bin/sh\n")
	sh := func(script string, args ...string) string {
		cmd := exec.Command("/bin/sh", append([]string{"-c", script}, args...)...)
		cmd.Env = []string{"HOME=" + home, "PATH=" + probeTimeout(t) + ":/usr/bin:/bin"}
		out, err := cmd.Output()
		if err != nil {
			t.Errorf("%v: %s", err, out)
		}
		return string(out)
	}
	fakeWSL(t, "Ubuntu\r\n", "Ubuntu\r\n", map[string]string{"Ubuntu": sh(wslProbeScript())}, map[string]string{"Ubuntu": t.TempDir()})
	probe := wslRun
	wslRun = func(d time.Duration, args ...string) ([]byte, error) {
		if len(args) > 6 && args[3] == "sh" && args[5] == wslCLIScript {
			return []byte(sh(wslCLIScript, args[6:]...)), nil
		}
		return probe(d, args...)
	}
	oldRun := wslRunUpdate
	t.Cleanup(func() { wslRunUpdate = oldRun })
	var did []string
	wslRunUpdate = func(_ time.Duration, u *updater) ([]byte, error) {
		did = append([]string{u.wsl, u.path}, u.cmd...)
		testenv.LayPi(t, dir, "1.12.0", "#!/bin/sh\n")
		return nil, nil
	}

	var d distro
	for _, x := range wslDistros() {
		if x.Name == "Ubuntu" {
			d = x
		}
	}
	a := wslAgent(wslKindOf("pi"), d)
	c, ok := a.CLI()
	if !ok || c.Path != bin || c.Version != "1.11.0" || c.Latest != "1.12.0" || !c.Update || c.Via != "self" || c.Command != "pi update" {
		t.Fatalf("before: %+v %v", c, ok)
	}
	if c, err := a.UpdateCLI(); err != nil || c.Version != "1.12.0" || c.Update {
		t.Fatalf("after: %+v, %v", c, err)
	}
	if want := []string{"Ubuntu", node, bin, "update"}; !reflect.DeepEqual(did, want) {
		t.Fatalf("ran %q, want %q", did, want)
	}
	if isFile(ran) {
		t.Error("pi was run to say its version")
	}

	// its sessions are resumed by its path: a terminal there may not have it
	if got := wslPiOffPath("Ubuntu"); got != bin {
		t.Errorf("wslPiOffPath = %q, want %q", got, bin)
	}
	wsl.Lock()
	wsl.seen["Ubuntu"].Paths["pi"] = home + "/.local/bin/pi"
	wsl.Unlock()
	if got := wslPiOffPath("Ubuntu"); got != "" {
		t.Errorf("one in ~/.local/bin: %q", got)
	}
	if got := wslPiOffPath("Debian"); got != "" {
		t.Errorf("a distro never probed: %q", got)
	}
}

// Pi's own model registry is read from the release Pi's install script put
// in, which its launcher, no link into it, starts.
func TestPiInstallersModels(t *testing.T) {
	home, dir := piNativeHome(t)
	t.Setenv("PATH", t.TempDir())
	testenv.LayPi(t, dir, "1.11.0", "#!/bin/sh\n")
	proc.Forget()
	t.Cleanup(proc.Forget)
	data := filepath.Join("node_modules", "@earendil-works", "pi-ai", "dist", "providers", "data", "openai-codex.json")
	writeFile(t, filepath.Join(dir, "install", "releases", "1.11.0", data), `{"openai-codex-responses": {
	  "chat:gpt-6-astra": {"id":"gpt-6-astra","name":"GPT-6 Astra","provider":"openai-codex","input":["text"],"type":"chat"}}}`)
	nodeModulesOf = findNodeModules
	t.Cleanup(func() { nodeModulesOf = func(string, []string) []string { return nil } })
	if got := pickRows(pi(home).Field("model").Options(map[string]string{}), "openai-codex/"); len(got) != 1 || got[0].value != "openai-codex/gpt-6-astra" {
		t.Fatalf("its own models: %+v", got)
	}
}
