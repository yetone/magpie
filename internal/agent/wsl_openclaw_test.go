package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/gateway"
)

// EKvan on Discord: Windows magpie listed Hermes Agent in WSL Ubuntu-24.04
// but not the OpenClaw beside it. In a NAT distro OpenClaw is given
// magpie's provider at Windows' address on the WSL network with the WSL
// key, its openclaw.json is made owner-only from inside the distro (a file
// written through \\wsl.localhost is 0644 there, and OpenClaw's security
// audit calls a config others can read critical), its notice names the
// distro, and Disconnect gives the user's file back byte for byte. This
// machine's ~/.openclaw is never made.
func TestWSLOpenClawConnectDisconnect(t *testing.T) {
	home := syncHome(t)
	moveHostDirs(t)
	fakeWSLNet(t, "172.20.0.1/20")
	root := t.TempDir()
	path := filepath.Join(root, "home", "me", ".openclaw", "openclaw.json")
	writeFile(t, path, openClawConfig)
	var ran []string
	run := wslRun
	wslRun = func(_ time.Duration, args ...string) ([]byte, error) {
		ran = append(ran, strings.Join(args, " "))
		return nil, nil
	}
	t.Cleanup(func() { wslRun = run })
	d := distro{Name: "Ubuntu", Root: root, Home: "/home/me", Has: map[string]bool{"dir:.openclaw": true, "bin:openclaw": true},
		Gateway: "172.20.0.1", Running: true}
	a := wslAgent(wslKindOf("openclaw"), d)
	if a.ID != "openclaw@wsl:Ubuntu" || a.Name != "OpenClaw · WSL Ubuntu" || a.Path != path {
		t.Fatalf("%s %q %s", a.ID, a.Name, a.Path)
	}
	if got := a.Field("model").Get(); got != "deepseek/deepseek-v4-pro" {
		t.Fatalf("model before: %q", got)
	}
	if err := a.Pick("model", "magpie/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	nat := "http://172.20.0.1:" + gateway.Port()
	s := readFile(path)
	p := gjson.Get(s, openClawProvider)
	if p.Get("baseUrl").String() != nat+"/v1" || p.Get("apiKey").String() != agentKeyAt("openclaw", nat) ||
		!strings.HasPrefix(p.Get("apiKey").String(), "wsl-") || strings.Contains(s, "127.0.0.1") {
		t.Fatalf("magpie's provider in the distro:\n%s", p.Raw)
	}
	if got := gjson.Get(s, "agents.defaults.model.primary").String(); got != "magpie/relay/glm-4.6" {
		t.Fatalf("primary %q", got)
	}
	if want := "-d Ubuntu -e chmod go-rwx /home/me/.openclaw/openclaw.json"; !strings.Contains(strings.Join(ran, "\n"), want) {
		t.Fatalf("wsl.exe ran %q, not %q", ran, want)
	}
	if msg := a.Check(); msg != "" {
		t.Fatal(msg)
	}
	// under NAT the notice is about the address it was given
	if n := a.Notice(); !strings.Contains(n, "its OpenClaw was pointed at Windows ("+nat+")") {
		t.Errorf("notice: %s", n)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(path); got != openClawConfig {
		t.Fatalf("Disconnect left:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(home, ".openclaw")); !os.IsNotExist(err) {
		t.Fatalf("this machine's ~/.openclaw: %v", err)
	}
}

// A config with no agents or models of its own, as `openclaw config set`
// leaves one: Disconnect's last write takes out the objects magpie made
// there, and is made owner-only too (seen on a real distro: 600 after
// Connect, 644 after Disconnect).
func TestWSLOpenClawDisconnectOwnerOnly(t *testing.T) {
	syncHome(t)
	moveHostDirs(t)
	root := t.TempDir()
	path := filepath.Join(root, "home", "me", ".openclaw", "openclaw.json")
	const own = "{\n  \"gateway\": {\n    \"mode\": \"local\"\n  }\n}\n"
	writeFile(t, path, own)
	// the file as it was each time it was made owner-only
	var chmodded []string
	run := wslRun
	wslRun = func(_ time.Duration, args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "-d Ubuntu -e chmod go-rwx /home/me/.openclaw/openclaw.json" {
			chmodded = append(chmodded, readFile(path))
		}
		return nil, nil
	}
	t.Cleanup(func() { wslRun = run })
	d := distro{Name: "Ubuntu", Root: root, Home: "/home/me", Has: map[string]bool{"dir:.openclaw": true},
		Gateway: "172.20.0.1", Mirrored: true, Running: true}
	a := wslAgent(wslKindOf("openclaw"), d)
	if err := a.Pick("model", "magpie/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	chmodded = nil
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(path); got != own {
		t.Fatalf("Disconnect left:\n%s", got)
	}
	if len(chmodded) == 0 || chmodded[len(chmodded)-1] != own {
		t.Fatalf("the file Disconnect left isn't made owner-only; it was made so as:\n%s", strings.Join(chmodded, "\n---\n"))
	}
}

// One with no ~/.openclaw yet, found by its command: magpie makes the
// folder and the file, owner-only from inside the distro as OpenClaw makes
// them, and takes the file away again on Disconnect.
func TestWSLOpenClawMadeOwnerOnly(t *testing.T) {
	syncHome(t)
	moveHostDirs(t)
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "home", "me"), 0o755)
	var ran []string
	run := wslRun
	wslRun = func(_ time.Duration, args ...string) ([]byte, error) {
		ran = append(ran, strings.Join(args, " "))
		return nil, nil
	}
	t.Cleanup(func() { wslRun = run })
	d := distro{Name: "Ubuntu", Root: root, Home: "/home/me", Has: map[string]bool{"bin:openclaw": true},
		Gateway: "172.20.0.1", Mirrored: true, Running: true}
	a := wslAgent(wslKindOf("openclaw"), d)
	if err := a.Pick("model", "magpie/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/home/me/.openclaw", "/home/me/.openclaw/openclaw.json"} {
		if !slices.Contains(ran, "-d Ubuntu -e chmod go-rwx "+p) {
			t.Errorf("%s not made owner-only: %q", p, ran)
		}
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.Path); !os.IsNotExist(err) {
		t.Fatalf("the file magpie made is left: %v\n%s", err, readFile(a.Path))
	}
}

// ~/.openclaw in the distro that is a link to C: (#4502's case) is read
// and written where it leads.
func TestWSLOpenClawFolderIsALink(t *testing.T) {
	syncHome(t)
	root, drive := t.TempDir(), t.TempDir()
	home := filepath.Join(root, "home", "me")
	c := filepath.Join(drive, "Users", "me", ".openclaw")
	os.MkdirAll(home, 0o755)
	writeFile(t, filepath.Join(c, "openclaw.json"), openClawConfig)
	if err := os.Symlink("/mnt/c/Users/me/.openclaw", filepath.Join(home, ".openclaw")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	t.Cleanup(FakeWSL(map[string]string{"Ubuntu": "home:/home/me\ndir:.openclaw\nlink:.openclaw /mnt/c/Users/me/.openclaw\nwin:/mnt/c C:\n"},
		map[string]string{"Ubuntu": root}))
	t.Cleanup(FakeWSLDrives(map[string]string{"C:": drive}))
	a := wslAgentByID(t, "openclaw@wsl:Ubuntu")
	if a.Unreached() != nil || a.Path != filepath.Join(c, "openclaw.json") {
		t.Fatalf("path %q, unreached %v", a.Path, a.Unreached())
	}
	if err := a.Pick("model", "magpie/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	if got := gjson.Get(readFile(filepath.Join(c, "openclaw.json")), "agents.defaults.model.primary").String(); got != "magpie/relay/glm-4.6" {
		t.Fatalf("primary on C: %q", got)
	}
}
