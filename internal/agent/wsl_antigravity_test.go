package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
)

// A distro with no agent magpie sets up, only the data of the Antigravity
// app connected to it from Windows (its language server runs there and
// keeps ~/.gemini/antigravity in the distro; @guyng35955 on X), is kept,
// so internal/sessions reads its conversations; one with neither isn't.
func TestWSLAntigravityHome(t *testing.T) {
	syncHome(t)
	for _, dir := range []string{".gemini/antigravity", ".gemini/antigravity-insiders"} {
		if want := `[ -d "$HOME/` + dir + `" ] && echo dir:` + dir + `; `; !strings.Contains(wslProbeScript(), want) {
			t.Fatalf("the probe doesn't look for %s:\n%s", dir, wslProbeScript())
		}
	}
	root := t.TempDir()
	t.Cleanup(FakeWSL(
		map[string]string{"Ubuntu": "home:/home/me\ndir:.gemini/antigravity\n", "Debian": "home:/home/me\n"},
		map[string]string{"Ubuntu": root, "Debian": t.TempDir()}))

	hs := wslHomes()
	if len(hs) != 1 || hs[0].Distro != "Ubuntu" || hs[0].Home != filepath.Join(root, "home", "me") || !hs[0].Running {
		t.Fatalf("homes %+v, want Ubuntu's alone", hs)
	}
	if len(wslAgents()) != 0 {
		t.Fatalf("the Antigravity app's data made an agent row: %v", wslAgents())
	}
}

// The Antigravity app's WSL mode (leezi52033 on X): the app stays on
// Windows and runs its language server in the distro, installed at
// $HOME/.antigravity-server/bin/<version>/language_server (its
// dist/wsl.js, 2.35.1). The probe finds the app by that server, run here
// in a real sh over a home with it, with Antigravity IDE's remote server
// beside it, and with a server that can't be run; and ~/.gemini, or the
// app's data alone, makes no row.
func TestWSLAntigravityFound(t *testing.T) {
	k := wslKindOf("antigravity")
	if k.in == nil || k.file != ".antigravity-server/bin/*/language_server" {
		t.Fatalf("no Antigravity kind: %+v", k)
	}
	if d := parseProbe("U", "home:/home/me\nfile:.antigravity-server/bin/*/language_server\n"); d == nil || !k.found(*d) {
		t.Fatal("not found by its language server")
	}
	for _, p := range []string{"dir:.gemini\n", "dir:.gemini/antigravity\n", "dir:.gemini/antigravity-cli\n", "bin:agy /home/me/.local/bin/agy\n"} {
		if d := parseProbe("U", "home:/home/me\n"+p); d != nil && k.found(*d) {
			t.Errorf("found by %q", p)
		}
	}
	if runtime.GOOS == "windows" {
		return // the probe's sh is the distro's
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	probe := func(home string) bool {
		t.Helper()
		cmd := exec.Command(sh, "-c", wslProbeScript())
		cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
		out, _ := cmd.CombinedOutput()
		d := parseProbe("U", string(out))
		return d != nil && k.found(*d)
	}
	ide, bad, app := t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(ide, ".antigravity-server", "bin", "1a2b3c", "node"), "")
	os.Chmod(filepath.Join(ide, ".antigravity-server", "bin", "1a2b3c", "node"), 0o755)
	writeFile(t, filepath.Join(ide, ".gemini", "antigravity", "x.pb"), "")
	writeFile(t, filepath.Join(bad, ".antigravity-server", "bin", "2.35.1", "language_server"), "")
	writeFile(t, filepath.Join(app, ".antigravity-server", "bin", "2.35.1", "language_server"), "")
	os.Chmod(filepath.Join(app, ".antigravity-server", "bin", "2.35.1", "language_server"), 0o755)
	if probe(ide) || probe(bad) || !probe(app) {
		t.Fatalf("IDE's %v, unrunnable %v, the app's %v", probe(ide), probe(bad), probe(app))
	}
}

// fakeAgyRelay is the relay script's runs in distros (wslRelayRun), each
// "<distro> <port> <to> <file> <others>", and none seen before.
func fakeAgyRelay(t *testing.T, fails string) *[]string {
	t.Helper()
	var runs []string
	was, again := wslRelayRun, antigravityRelayAgain
	wslRelayRun = func(name string, args ...string) ([]byte, error) {
		runs = append(runs, name+" "+strings.Join(args, " "))
		if fails != "" {
			return []byte(fails + "\n"), &os.PathError{Op: "wsl", Path: name, Err: os.ErrInvalid}
		}
		return nil, nil
	}
	antigravityRelays.Lock()
	antigravityRelays.m = map[string]relayRun{}
	antigravityRelays.Unlock()
	antigravityHooks.Lock()
	antigravityHooks.m = map[string]string{}
	antigravityHooks.Unlock()
	t.Cleanup(func() {
		wslRelayRun, antigravityRelayAgain = was, again
		antigravityRelays.Lock()
		antigravityRelays.m = map[string]relayRun{}
		antigravityRelays.Unlock()
		antigravityHooks.Lock()
		antigravityHooks.m = map[string]string{}
		antigravityHooks.Unlock()
	})
	return &runs
}

// The path the app's language server reads its gateway from, with both
// values: on this machine, ~/.gemini/config/config.json (and 2.29's
// ~/.antigravity/settings.json) at the gateway's own address with
// Antigravity's key; in WSL mode, the distro's ~/.gemini/config/config.json
// with the WSL key — what was never written, so the app asked for a Google
// sign-in. Under NAT its gateway is a relay at 127.0.0.1 there, which
// magpie starts: the 2.40.0 server ignores one at Windows' address on the
// WSL network ("uses plain http to a non-loopback host", CyberCaius with
// both rows on magpie). An organisation's admin file and
// AGY_LLM_GATEWAY_URL are each system's own.
func TestWSLAntigravityPick(t *testing.T) {
	home := antigravityHome(t)
	fakeWSLNet(t, "172.20.0.1/20")
	relays := fakeAgyRelay(t, "")
	native := antigravity(home)
	if err := native.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(home, ".gemini", "config", "config.json"), filepath.Join(home, ".antigravity", "settings.json")} {
		if u, _ := edit.GetJSON(p, "gateway.url"); u != gateway.URL() {
			t.Fatalf("%s: url %q", p, u)
		}
		if k, _ := edit.GetJSON(p, "gateway.apiKey"); k != agentKey("antigravity") {
			t.Fatalf("%s: key %q", p, k)
		}
	}
	mine := readFile(filepath.Join(home, ".gemini", "config", "config.json"))

	d, dhome := agyDistro(t, "")
	d.Has = map[string]bool{"file:.antigravity-server/bin/*/language_server": true}
	a := wslAgent(wslKindOf("antigravity"), d)
	if a.ID != "antigravity@wsl:Ubuntu" || a.ListsFor() != "antigravity" || a.Path != filepath.Join(dhome, ".gemini", "config", "config.json") {
		t.Fatalf("%s %s %s", a.ID, a.ListsFor(), a.Path)
	}
	if err := a.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	gw := "http://127.0.0.1:" + gateway.Port()
	key := agentKeyAt("antigravity", "http://172.20.0.1:"+gateway.Port())
	if !strings.HasPrefix(key, "wsl-") || !strings.HasSuffix(key, "-antigravity") || key == agentKey("antigravity") {
		t.Fatalf("key %q", key)
	}
	relay := "Ubuntu " + gateway.Port() + " 172.20.0.1:" + gateway.Port() + " " + antigravityRelayFile + " " + scienceRelayFile
	if len(*relays) == 0 || (*relays)[0] != relay {
		t.Fatalf("relays %q, want %q", *relays, relay)
	}
	cfg := filepath.Join(dhome, ".gemini", "config", "config.json")
	for k, want := range map[string]string{"gateway.enabled": "true", "gateway.url": gw, "gateway.apiKey": key, "gateway.wireProtocol": "openai",
		"models.listSource": gw + "/v1/models?format=" + gateway.AntigravityFormat} {
		if v, _ := edit.GetJSON(cfg, k); v != want {
			t.Fatalf("%s = %q, want %q:\n%s", k, v, want, readFile(cfg))
		}
	}
	if m, _ := edit.GetJSON(cfg, "models.defaultModelId"); !strings.Contains(m, "claude-sonnet-5") {
		t.Fatalf("model %q", m)
	}
	if _, err := os.Stat(filepath.Join(dhome, ".antigravity")); !os.IsNotExist(err) {
		t.Fatal("a ~/.antigravity in the distro, which no WSL-mode app reads")
	}
	if got := a.Field("model").Get(); got != "magpie/anth/claude-sonnet-5" {
		t.Fatalf("model %q", got)
	}
	if readFile(filepath.Join(home, ".gemini", "config", "config.json")) != mine {
		t.Fatal("this machine's config.json was written for the distro")
	}
	if c := a.Check(); c != "" {
		t.Fatal(c)
	}
	if c := native.Check(); c != "" {
		t.Fatal(c)
	}

	// each system's admin file and variable are its own
	admin := filepath.Join(t.TempDir(), "admin_settings.json")
	was := antigravityAdminPath
	antigravityAdminPath = func() string { return admin }
	t.Cleanup(func() { antigravityAdminPath = was })
	writeFile(t, admin, `{"gateway":{"url":"https://gateway.cymbal.com"}}`)
	t.Setenv("AGY_LLM_GATEWAY_URL", "https://env.cymbal.com")
	if c := native.Check(); !strings.Contains(c, "admin_settings.json") {
		t.Fatalf("native with an admin gateway: %q", c)
	}
	if c := a.Check(); c != "" {
		t.Fatalf("Windows' admin file or variable read for the distro: %q", c)
	}
	if agyThroughApp(d.place("agy@wsl:Ubuntu"))() != "Antigravity" {
		t.Fatal("the distro's agy isn't through its app")
	}
	writeFile(t, filepath.Join(d.Root, "etc", "antigravity", "admin_settings.json"), `{"gateway":{"url":"https://gateway.cymbal.com"}}`)
	if c := a.Check(); !strings.Contains(c, "/etc/antigravity/admin_settings.json") {
		t.Fatalf("the distro's admin file: %q", c)
	}
	if agyThroughApp(d.place("agy@wsl:Ubuntu"))() != "" {
		t.Fatal("the distro's agy through an app its admin file takes elsewhere")
	}
	os.Remove(filepath.Join(d.Root, "etc", "antigravity", "admin_settings.json"))

	// WSL restarted on another address: Check says the relay leads to the
	// old one, and a sync starts it to the new; the file stays
	fakeWSLNet(t, "172.20.5.1/20")
	d.Gateway = "172.20.5.1"
	a = wslAgent(wslKindOf("antigravity"), d)
	if c := a.Check(); !strings.Contains(c, "172.20.0.1") {
		t.Fatalf("the old address passes: %q", c)
	}
	n := len(*relays)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if len(*relays) != n+1 || !strings.Contains((*relays)[n], " 172.20.5.1:"+gateway.Port()+" ") {
		t.Fatalf("relays after the move %q", *relays)
	}
	if u, _ := edit.GetJSON(cfg, "gateway.url"); u != gw {
		t.Fatalf("url after the move %q", u)
	}
	if s, _ := edit.GetJSON(cfg, "models.listSource"); !strings.HasPrefix(s, gw+"/") {
		t.Fatalf("catalog after the move %q", s)
	}
	if c := a.Check(); c != "" {
		t.Fatal(c)
	}
	// seen running a moment ago: a sync doesn't run wsl.exe again
	if err := a.Sync(); err != nil || len(*relays) != n+1 {
		t.Fatalf("relays %q (%v)", *relays, err)
	}

	// off magpie: the distro's gateway off, this machine's still on
	if err := a.Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	if on, _ := edit.GetJSON(cfg, "gateway.enabled"); on == "true" {
		t.Fatalf("still on:\n%s", readFile(cfg))
	}
	if !newAgyFile(filepath.Join(home, ".gemini", "config", "config.json")).wired() {
		t.Fatal("this machine's went off with the distro's")
	}
}

// The relay the distro's file names under NAT (wslrelay.go): none in a
// mirrored distro, whose 127.0.0.1 is Windows' already; one that can't be
// started leaves the file on it all the same (Windows' address is ignored
// there too), says why on the row and is tried again at the next pick, not
// at each sync; a stopped distro isn't started for it; and the watch
// starts it again while the row is on magpie (a restart of WSL ended it).
func TestWSLAntigravityRelay(t *testing.T) {
	antigravityHome(t)
	fakeWSLNet(t, "172.20.0.1/20")
	gw := "http://127.0.0.1:" + gateway.Port()

	t.Run("mirrored", func(t *testing.T) {
		relays := fakeAgyRelay(t, "")
		d, dhome := agyDistro(t, "")
		d.Mirrored, d.Net = true, "mirrored"
		d.Has = map[string]bool{"file:.antigravity-server/bin/*/language_server": true}
		a := wslAgent(wslKindOf("antigravity"), d)
		if err := a.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
			t.Fatal(err)
		}
		cfg := filepath.Join(dhome, ".gemini", "config", "config.json")
		if u, _ := edit.GetJSON(cfg, "gateway.url"); u != d.base() || u != gateway.URL() {
			t.Fatalf("url %q", u)
		}
		if len(*relays) != 0 {
			t.Fatalf("a relay in a mirrored distro: %q", *relays)
		}
	})

	t.Run("can't start", func(t *testing.T) {
		const why = "neither socat nor perl is installed in the distro (sudo apt install socat)"
		relays := fakeAgyRelay(t, why)
		d, dhome := agyDistro(t, "")
		d.Has = map[string]bool{"file:.antigravity-server/bin/*/language_server": true}
		a := wslAgent(wslKindOf("antigravity"), d)
		if err := a.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
			t.Fatal(err)
		}
		cfg := filepath.Join(dhome, ".gemini", "config", "config.json")
		if u, _ := edit.GetJSON(cfg, "gateway.url"); u != gw {
			t.Fatalf("url %q", u)
		}
		if c := a.Check(); !strings.Contains(c, why) || !strings.Contains(c, "Ubuntu") {
			t.Fatalf("check %q", c)
		}
		n := len(*relays)
		if err := a.Sync(); err != nil || len(*relays) != n {
			t.Fatalf("a sync right after tried again: %q (%v)", *relays, err)
		}
		if err := a.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil || len(*relays) != n+1 {
			t.Fatalf("a pick didn't try again: %q (%v)", *relays, err)
		}
	})

	t.Run("stopped", func(t *testing.T) {
		relays := fakeAgyRelay(t, "")
		d, dhome := agyDistro(t, "")
		d.Has = map[string]bool{"file:.antigravity-server/bin/*/language_server": true}
		writeFile(t, filepath.Join(dhome, ".gemini", "config", "config.json"), `{"gateway":{"enabled":true,"url":"http://172.20.0.1:`+gateway.Port()+`"}}`)
		d.Running = false
		_ = wslKindOf("antigravity").in(d.place("antigravity@wsl:Ubuntu")).Sync()
		if len(*relays) != 0 {
			t.Fatalf("a stopped distro started for its relay: %q", *relays)
		}
	})
}

// The watch starts the relay of the distro the app is in again, once its
// row is on magpie, and not before.
func TestAntigravityWSLModeKeepsRelay(t *testing.T) {
	home := antigravityHome(t)
	state, _ := antigravityWSLMode(t, "file:.antigravity-server/bin/*/language_server\n")
	relays := fakeAgyRelay(t, "")
	writeFile(t, state, `{"distro":"Ubuntu"}`)
	antigravityWSLKeepRelay()
	if len(*relays) != 0 {
		t.Fatalf("a relay for a row not on magpie: %q", *relays)
	}
	if err := antigravity(home).Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if done, err := antigravityFollowWSL(false, ""); !done || err != nil {
		t.Fatalf("%v %v", done, err)
	}
	n := len(*relays)
	if n == 0 {
		t.Fatal("following the app started no relay")
	}
	antigravityRelayAgain = 0
	antigravityWSLKeepRelay()
	if len(*relays) != n+1 {
		t.Fatalf("the watch didn't start it again: %q", *relays)
	}
}

// After WSL or the computer restarts, the app starts its language server
// in the distro before magpie's watch starts the relay again, and the
// server stays on its built-in models (CyberCaius on Discord). So a
// relay started there leaves its start in the distro: a script beside
// the relay's file, run from the block magpie puts in the shells'
// profiles only as the app reads the login shell's environment before
// starting its server (ANTIGRAVITY_RESOLVING_ENVIRONMENT=1), and only
// while the distro's config.json names the relay. Under NAT it takes
// Windows' address from the default route then, which a restart of WSL
// can move. Stepping out, or a move to mirrored networking, takes it out,
// the user's lines as they were.
func TestWSLAntigravityRelayHook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runs the script with sh")
	}
	antigravityHome(t)
	fakeWSLNet(t, "172.20.0.1/20")
	fakeAgyRelay(t, "")
	mine := "alias ll='ls -l'\n"
	d, dhome := agyDistro(t, mine)
	d.Has = map[string]bool{"file:.antigravity-server/bin/*/language_server": true}
	a := wslAgent(wslKindOf("antigravity"), d)
	if err := a.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(dhome, ".antigravity-server", "magpie-relay.sh")
	script := readFile(hook)
	port := gateway.Port()
	if !strings.Contains(script, "port='"+port+"'; to='172.20.0.1:"+port+"'") || !strings.Contains(script, "ip route show default") || !strings.Contains(script, wslRelayScript) {
		t.Fatalf("script:\n%s", script)
	}
	bashrc, zshrc := filepath.Join(dhome, ".bashrc"), filepath.Join(dhome, ".zshrc")
	for _, p := range []string{bashrc, zshrc} {
		if b := readFile(p); !strings.Contains(b, "# >>> magpie antigravity-relay >>>\n"+antigravityHookBlock("posix")+"\n# <<< magpie antigravity-relay <<<") {
			t.Fatalf("%s:\n%s", p, b)
		}
	}
	if !strings.HasPrefix(readFile(bashrc), mine) {
		t.Fatalf("the user's lines: %q", readFile(bashrc))
	}

	// what the block runs, with socat, setsid and ip stood in for: the
	// relay starts only under the app's reading, to the route's address
	bin := t.TempDir()
	args := filepath.Join(dhome, "socat.args")
	for name, body := range map[string]string{
		"setsid": `exec "$@"`,
		"socat":  `echo "$@" >> "$HOME/socat.args"`,
		"ip":     `echo "default via 172.30.0.1 dev eth0 proto kernel"`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// started says whether the block started the relay, and with what:
	// the script starts it in the background, so a start is waited for
	// (the state, not a duration), and a gate that turned it away has
	// started nothing by the time the block returns
	run := func(started bool, env ...string) string {
		t.Helper()
		os.Remove(args)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, "sh", "-c", antigravityHookBlock("posix"))
		c.WaitDelay = time.Second
		c.Env = append([]string{"HOME=" + dhome, "PATH=" + bin + string(os.PathListSeparator) + "/usr/bin:/bin"}, env...)
		// the stand-in socat is gone by the time the script looks for it
		// in /proc, which it then says it couldn't start: what it was
		// given is what counts
		c.Run()
		if ctx.Err() != nil {
			ps, _ := exec.Command("ps", "-A", "-o", "pid,ppid,stat,command").Output()
			t.Fatalf("the block ran past 30s (the app's probe waits 10s):\n%s", ps)
		}
		for deadline := time.Now().Add(30 * time.Second); started && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if b, _ := os.ReadFile(args); strings.HasSuffix(string(b), "\n") {
				break
			}
		}
		b, _ := os.ReadFile(args)
		return strings.TrimSpace(string(b))
	}
	if got := run(false); got != "" {
		t.Fatalf("a shell the app didn't start ran the relay: %q", got)
	}
	want := "TCP-LISTEN:" + port + ",bind=127.0.0.1,reuseaddr,fork TCP:172.30.0.1:" + port + ",connect-timeout=5,retry=" + wslRelayRetries + ",interval=0.5"
	if got := run(true, "ANTIGRAVITY_RESOLVING_ENVIRONMENT=1"); got != want {
		t.Fatalf("socat %q, want %q", got, want)
	}
	cfg := filepath.Join(dhome, ".gemini", "config", "config.json")
	kept := readFile(cfg)
	writeFile(t, cfg, `{"gateway":{"enabled":true,"url":"https://gateway.cymbal.com"}}`)
	if got := run(false, "ANTIGRAVITY_RESOLVING_ENVIRONMENT=1"); got != "" {
		t.Fatalf("a relay for a config.json that names none: %q", got)
	}
	writeFile(t, cfg, kept)

	// a move to mirrored networking takes it out at the next sync
	m := d
	m.Mirrored, m.Net = true, "mirrored"
	if err := wslAgent(wslKindOf("antigravity"), m).Sync(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(hook); !os.IsNotExist(err) || strings.Contains(readFile(zshrc), "antigravity-relay") {
		t.Fatalf("left in a mirrored distro:\n%s", readFile(zshrc))
	}

	// back under NAT, then stepping out takes it out
	if err := wslAgent(wslKindOf("antigravity"), d).Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readFile(bashrc), "antigravity-relay") {
		t.Fatal("not put back")
	}
	if err := wslAgent(wslKindOf("antigravity"), d).Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(hook); !os.IsNotExist(err) || readFile(bashrc) != mine || strings.Contains(readFile(zshrc), "antigravity-relay") {
		t.Fatalf("left after stepping out:\n%s", readFile(bashrc))
	}
}

// The app in WSL mode reads the distro's config.json, not Windows', so
// the gateway learns the model it starts on there, to list that model's
// levels first (gateway.antigravityFit) when a long list leaves room for
// few (CyberCaius on Discord: most models had no level to pick). Only a
// running distro is read: a read of a stopped one's files would start it.
func TestAntigravityStartInWSL(t *testing.T) {
	antigravityHome(t)
	up, down := t.TempDir(), t.TempDir()
	// Debian was found running before, and is stopped now
	writeFile(t, wslStatePath(), `{"Debian":{"name":"Debian","home":"/home/me","root":`+strconv.Quote(down)+
		`,"has":{"file:.antigravity-server/bin/*/language_server":true}}}`)
	probe := "home:/home/me\nfile:.antigravity-server/bin/*/language_server\n"
	fakeWSL(t, "Ubuntu\r\nDebian\r\n", "Ubuntu\r\n",
		map[string]string{"Ubuntu": probe, "Debian": probe}, map[string]string{"Ubuntu": up, "Debian": down})
	if ds := wslDistros(); len(ds) != 2 {
		t.Fatalf("distros %+v", ds)
	}
	wired := func(root, model string) {
		writeFile(t, filepath.Join(root, "home", "me", ".gemini", "config", "config.json"),
			`{"gateway":{"enabled":true,"url":"http://127.0.0.1:`+gateway.Port()+`","apiKey":"`+agentKey("antigravity")+`"},"models":{"defaultModelId":"`+model+`"}}`)
	}
	wired(down, "anth/stopped")
	if got := gateway.AntigravityStartWSL(); got != "" {
		t.Fatalf("start %q read from a stopped distro", got)
	}
	wired(up, "anth/claude-sonnet-5")
	if got := gateway.AntigravityStartWSL(); got != "anth/claude-sonnet-5" {
		t.Fatalf("start %q, want the running distro's anth/claude-sonnet-5", got)
	}
	if got := gateway.AntigravityStart(); got != "" {
		t.Fatalf("Windows' own start %q, from a distro's file", got)
	}
}
