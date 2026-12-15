package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/wslrun"
)

// CyberCaius on Discord, after 0.1.5454: Claude Code in WSL (NAT, default
// route 172.25.160.1) stayed on http://192.18.0.0:3425 after an update, a
// restart and the Agents page. 192.18.0.0 is no 198.18 address, so the
// fake-ip let-go never matched it: it is Clash Verge's TUN adapter's own
// address when its fake-ip range is set to 192.18.0.0/16 (Mihomo puts the
// TUN at the range's first address, /30), which an older magpie took as the
// WSL via. It answers from WSL as the WSL network's address does. A via is
// only for a distro that can't reach Windows there: once that answers, the
// via is let go and every agent on it is moved back, whatever the via's
// address, for each kind of agent (Claude Code's env as Codex's URLs).
func TestWSLViaLetGoOnceWSLNetAnswers(t *testing.T) {
	for _, kind := range []string{"claude", "codex"} {
		t.Run(kind, func(t *testing.T) {
			var d distro
			var read func() string
			var a func(distro) *Agent
			model := "relay/glm-4.6"
			switch kind {
			case "claude":
				root, home := claudeDistroHome(t, `{"env":{"DISABLE_TELEMETRY":"1","CLAUDE_CODE_MAX_OUTPUT_TOKENS":"128000"}}`)
				d = distro{Name: "Ubuntu-24.04", Root: root, Home: "/home/me", Has: map[string]bool{"dir:.claude": true}, Running: true}
				read = func() string { return readFile(filepath.Join(home, ".claude", "settings.json")) }
				a = func(d distro) *Agent { return wslAgent(wslKindOf("claude"), d) }
			case "codex":
				var home string
				home, read = codexHome(t, `{"OPENAI_API_KEY":"sk-x"}`, "model = \"gpt-5.5\"\n")
				d = fakeDistro(home, false)
				a = wslCodex
				model = "fake/m1"
			}
			fakeWSLNet(t, "172.25.160.1/20")
			p := parseProbe(d.Name, cyberCaiusProbe)
			d.Gateway, d.Net = p.Gateway, p.Net
			port := gateway.Port()
			nat, tun := "http://172.25.160.1:"+port, "http://192.18.0.0:"+port
			fakeReach(t, map[string]bool{gateway.URL(): true, nat: true, tun: true})
			fakeVias(t, []string{"192.18.0.0"}, nil, map[string]string{nat: "ok", tun: "ok"})
			seeDistroWith(t, &d, a)
			ag := a(d)
			if err := ag.Fields[0].Set(model); err != nil {
				t.Fatal(err)
			}
			if cfg := read(); !strings.Contains(cfg, tun) {
				t.Fatalf("not on the via as the user had it:\n%s", cfg)
			}

			driftSettled(t, ag)
			if cfg := read(); !strings.Contains(cfg, nat) || strings.Contains(cfg, "192.18.") {
				t.Fatalf("still on the TUN adapter:\n%s", cfg)
			}
			if kind == "claude" {
				if v, _ := edit.GetJSON(filepath.Join(d.Root, "home", "me", ".claude", "settings.json"), "env.ANTHROPIC_BASE_URL"); v != nat {
					t.Errorf("ANTHROPIC_BASE_URL %q", v)
				}
			}
			if v, _ := wslrun.Via(); len(v) != 0 {
				t.Errorf("via kept: %v", v)
			}
			if b := d.base(); b != nat {
				t.Errorf("base %s", b)
			}
			wsl.Lock()
			was := wsl.seen[d.Name].Was
			wsl.Unlock()
			if !slices.Contains(was, "192.18.0.0") {
				t.Errorf("the via let go isn't among where WSL reached Windows before: %v", was)
			}
		})
	}
}

// A via held where the WSL network's address stays shut (a firewall keeps
// WSL off vEthernet (WSL), H1_B1_K1 on X) is kept, and the WSL network's
// address is asked again at most once in wslBackAge, not on every probe.
func TestWSLViaKeptWhileWSLNetShut(t *testing.T) {
	home, read := codexHome(t, `{"OPENAI_API_KEY":"sk-x"}`, "model = \"gpt-5.5\"\n")
	d := cyberCaiusDistro(t, home)
	port := gateway.Port()
	nat, lan := "http://172.25.160.1:"+port, "http://192.168.1.20:"+port
	fakeReach(t, map[string]bool{gateway.URL(): true, nat: true, lan: true})
	fakeVias(t, []string{"192.168.1.20"}, []string{"192.168.1.20"}, map[string]string{nat: "no", lan: "ok"})
	var mu sync.Mutex
	asked := 0
	was := wslRun
	wslRun = func(dur time.Duration, args ...string) ([]byte, error) {
		if slices.Contains(args, wslReachScript) && args[len(args)-3] == nat {
			mu.Lock()
			asked++
			mu.Unlock()
		}
		return was(dur, args...)
	}
	t.Cleanup(func() { wslRun = was })
	seeDistro(t, &d)
	a := wslCodex(d)
	if err := a.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		reachForget()
		driftSettled(t, a)
	}
	if cfg := read(); !strings.Contains(cfg, `base_url = "`+lan+`/v1"`) {
		t.Fatalf("moved off the via that answers:\n%s", cfg)
	}
	if v, _ := wslrun.Via(); len(v) != 1 || v[0].String() != "192.168.1.20" {
		t.Errorf("via %v", v)
	}
	mu.Lock()
	defer mu.Unlock()
	if asked != 1 {
		t.Errorf("the WSL network's address asked %d times in wslBackAge", asked)
	}
}

// seeDistroWith is seeDistro with the distro's agent on magpie made by a.
func seeDistroWith(t *testing.T, d *distro, a func(distro) *Agent) {
	t.Helper()
	seeDistro(t, d)
	wslOnGateway = func() []*Agent { return []*Agent{a(*d)} }
}

// CyberCaius again: in Debian-Trixie (NAT, TUN on the whole time) none of
// Claude Code, Codex, Antigravity, CodeBuddy or opencode was moved off
// 192.18.0.0. Every kind magpie wires in a distro is set on the via, the
// via is let go once the WSL network's address answers, and no file in
// the distro's home names the via after, nor Alma's provider, which its
// API keeps.
func TestWSLViaLetGoEveryKind(t *testing.T) {
	root, home := claudeDistroHome(t, "")
	d := distro{Name: "Debian-Trixie", Root: root, Home: "/home/me", Has: map[string]bool{}, Running: true,
		Versions: map[string]string{"reasonix": "2.0.0"}}
	for _, k := range wslKinds {
		if k.dir != "" {
			os.MkdirAll(filepath.Join(home, filepath.FromSlash(k.dir)), 0o755)
			d.Has["dir:"+k.dir] = true
		}
		if k.bin != "" {
			d.Has["bin:"+k.bin] = true
		}
	}
	fakeWSLNet(t, "172.25.160.1/20")
	p := parseProbe(d.Name, cyberCaiusProbe)
	d.Gateway, d.Net = p.Gateway, p.Net
	port := gateway.Port()
	nat, tun := "http://172.25.160.1:"+port, "http://192.18.0.0:"+port
	fakeReach(t, map[string]bool{gateway.URL(): true, nat: true, tun: true})
	fakeVias(t, []string{"192.18.0.0"}, nil, map[string]string{nat: "ok", tun: "ok"})
	seeDistro(t, &d)
	// the distro's Alma, wired through its API, not a file: it answers
	// at Windows' localhost as the distro's (a uid, no device id file)
	fa := startAlma(t)
	fa.health = map[string]any{"status": "ok", "uid": 1000}
	almaWSLFound.Lock()
	almaWSLFound.at = nil
	almaWSLFound.Unlock()
	t.Cleanup(func() {
		almaWSLFound.Lock()
		almaWSLFound.at = nil
		almaWSLFound.Unlock()
	})
	almaOn := func() string {
		for _, p := range fa.providers {
			if p["name"] == magpieID {
				u, _ := p["baseURL"].(string)
				return u
			}
		}
		return ""
	}
	// the agents on magpie in the distro, as magpie finds them
	wslOnGateway = func() []*Agent { return wslOnGatewayOf(wslAgentsOf([]distro{d})) }
	// what names the via, by file
	onTun := func() map[string]bool {
		out := map[string]bool{}
		filepath.WalkDir(home, func(path string, e os.DirEntry, err error) error {
			if err == nil && !e.IsDir() && strings.Contains(readFile(path), "192.18.") {
				rel, _ := filepath.Rel(home, path)
				out[filepath.ToSlash(rel)] = true
			}
			return nil
		})
		return out
	}
	// each kind on one of magpie's models, as it spells it (opencode's
	// magpie/<model>), applied as the Agents page does; Claude Science,
	// connected by its own command, is the one left out
	var set, unset []string
	for _, a := range wslAgentsOf([]distro{d}) {
		id := a.ListsFor()
	pick:
		for _, f := range a.Fields {
			for _, m := range []string{"relay/glm-4.6", "magpie/relay/glm-4.6"} {
				if err := a.Apply(f.Key, m); err == nil && a.Wired() {
					set = append(set, id)
					break pick
				}
			}
		}
		if !slices.Contains(set, id) {
			unset = append(unset, id)
		}
	}
	if !slices.Equal(unset, []string{"claude-science"}) {
		t.Errorf("not set on the via to begin with: %v", unset)
	}
	if len(onTun()) == 0 {
		t.Fatal("nothing on the via to begin with")
	}
	if !strings.Contains(almaOn(), "192.18.") {
		t.Errorf("Alma's magpie provider not on the via to begin with: %q", almaOn())
	}

	// as magpie comes to it: a look at Codex asks whether WSL reaches
	// magpie at the via, and the WSL network's address is asked too
	reachForget()
	driftSettled(t, wslCodex(d))
	if left := onTun(); len(left) > 0 {
		t.Errorf("still naming the via after it was let go: %v", left)
	}
	if u := almaOn(); u != nat+"/v1" {
		t.Errorf("Alma's magpie provider after the via was let go: %q", u)
	}
	if n := len(fa.providers); n != 2 {
		t.Errorf("Alma has %d providers, not its own and magpie's: %v", n, fa.providers)
	}
	if v, _ := wslrun.Via(); len(v) != 0 {
		t.Errorf("via kept: %v", v)
	}
}

// CyberCaius's Codex in Debian-Trixie (NAT) had openai_base_url at
// http://127.0.0.1:3425/backend-api/codex, the distro's own loopback, beside
// a base_url on the via: a sync puts magpie's address there, as it does for
// one on an address the distro reached Windows at before. A base URL of the
// user's own (another host, a proxy's path), and 127.0.0.1 where WSL relays
// it to Windows, stay.
func TestWSLCodexBaseURLFollows(t *testing.T) {
	port := gateway.Port()
	for _, c := range []struct {
		name, was string
		mirrored  bool
		moved     bool
	}{
		{"loopback under NAT", "http://127.0.0.1:" + port, false, true},
		{"localhost under NAT", "http://localhost:" + port, false, true},
		{"a via let go", "http://192.18.0.0:" + port, false, true},
		{"another host", "http://10.9.9.9:" + port, false, false},
		{"a proxy's path", "http://127.0.0.1:8788/route", false, false},
		{"another port on loopback", "http://127.0.0.1:9999", false, false},
		{"mirrored", "http://127.0.0.1:" + port, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, read := codexHome(t, `{"OPENAI_API_KEY":"sk-x"}`, "model = \"gpt-5.5\"\n")
			d := cyberCaiusDistro(t, home)
			d.Was = []string{"192.18.0.0"}
			if c.mirrored {
				d.Mirrored, d.Net, d.Gateway = true, "mirrored", ""
			}
			seeDistro(t, &d)
			a := wslCodex(d)
			if err := a.Fields[0].Set("fake/m1"); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(home, ".codex", "config.toml")
			was := c.was + gateway.CodexPath
			if err := edit.SetTOMLTop(path, edit.KV{Path: "openai_base_url", Value: was}); err != nil {
				t.Fatal(err)
			}
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			got, _ := edit.GetTOMLTop(path, "openai_base_url")
			want := was
			if c.moved {
				want = d.base() + gateway.CodexPath
			}
			if got != want {
				t.Errorf("openai_base_url %q, want %q\n%s", got, want, read())
			}
		})
	}
}
