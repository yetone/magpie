package agent

import (
	"cmp"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/wslrun"
)

// cyberCaiusProbe is what the probe reads in CyberCaius's distro (Discord,
// Windows 11, Clash Verge in TUN mode on Windows, nothing in WSL), from
// the output they pasted with TUN on: `ip route`'s default route, the
// first nameserver of /etc/resolv.conf (WSL's DNS tunneling address) and
// `wslinfo --networking-mode`.
const cyberCaiusProbe = "home:/home/me\n" +
	"route:default via 172.25.160.1 dev eth0 proto kernel onlink\n" +
	"ns:nameserver 10.255.255.254\n" +
	"net:nat\n"

// cyberCaiusDistro is a distro of home's with what CyberCaius's probe
// says of its network, on Windows' vEthernet (WSL) 172.25.160.1/20.
func cyberCaiusDistro(t *testing.T, home string) distro {
	t.Helper()
	fakeWSLNet(t, "172.25.160.1/20")
	p := parseProbe("Ubuntu-24.04", cyberCaiusProbe)
	if p == nil || p.Gateway != "172.25.160.1" || p.Net != "nat" {
		t.Fatalf("probe read as %+v", p)
	}
	d := fakeDistro(home, false)
	d.Gateway, d.Net = p.Gateway, p.Net
	return d
}

// fakeVias serves the WSL vias from magpie's folder (wsl-via), held is the
// one held now, and candidates are Windows' other addresses; the distro
// answers each URL as answers says, under mu.
func fakeVias(t *testing.T, held []string, candidates []string, answers map[string]string) *sync.Mutex {
	t.Helper()
	oldVia := gateway.WSLVia
	gateway.WSLVia = func() []net.IP { v, _ := wslrun.Via(); return v }
	t.Cleanup(func() { gateway.WSLVia = oldVia; gateway.SetWSLVia(nil, nil) })
	if err := gateway.SetWSLVia(held, nil); err != nil {
		t.Fatal(err)
	}
	oldC, oldL := wslViaCandidates, wslViaListening
	wslViaCandidates = func() []string { return candidates }
	wslViaListening = func(string) bool { return true }
	t.Cleanup(func() { wslViaCandidates, wslViaListening = oldC, oldL })
	var mu sync.Mutex
	was := wslRun
	wslRun = func(_ time.Duration, args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		if slices.Contains(args, wslReachScript) {
			return []byte(cmp.Or(answers[args[len(args)-3]], "no") + "\n"), nil
		}
		return nil, nil
	}
	t.Cleanup(func() { wslRun = was })
	return &mu
}

// seeDistro makes d the one distro magpie has seen, with its agents on
// magpie those wslOnGateway gives.
func seeDistro(t *testing.T, d *distro) {
	t.Helper()
	wsl.Lock()
	seen := wsl.seen
	wsl.seen = map[string]*distro{d.Name: d}
	wsl.Unlock()
	t.Cleanup(func() { wsl.Lock(); wsl.seen = seen; wsl.Unlock() })
	oldOn := wslOnGateway
	wslOnGateway = func() []*Agent { return []*Agent{wslCodex(*d)} }
	t.Cleanup(func() { wslOnGateway = oldOn })
}

// CyberCaius on Discord: Codex in WSL under NAT, whose default route is
// Windows' vEthernet (WSL) 172.25.160.1, was pointed at magpie at
// http://198.18.0.1:3425, Clash Verge's TUN adapter on Windows, which an
// older magpie had taken as the WSL via. Both answered. The via is let go
// and Codex is moved back to 172.25.160.1, though the TUN address answers.
func TestWSLFakeIPViaLetGo(t *testing.T) {
	home, read := codexHome(t, `{"OPENAI_API_KEY":"sk-x"}`, "model = \"gpt-5.5\"\n")
	d := cyberCaiusDistro(t, home)
	nat, tun := "http://172.25.160.1:"+gateway.Port(), "http://198.18.0.1:"+gateway.Port()
	fakeReach(t, map[string]bool{gateway.URL(): true, nat: true, tun: true})
	fakeVias(t, []string{"198.18.0.1"}, nil, map[string]string{nat: "ok", tun: "ok"})
	seeDistro(t, &d)
	a := wslCodex(d)
	if err := a.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `base_url = "`+tun+`/v1"`) {
		t.Fatalf("not on the via as the user had it:\n%s", cfg)
	}

	driftSettled(t, a)
	if cfg := read(); !strings.Contains(cfg, `base_url = "`+nat+`/v1"`) || strings.Contains(cfg, "198.18.") {
		t.Fatalf("still on the TUN adapter:\n%s", cfg)
	}
	if v, _ := wslrun.Via(); len(v) != 0 {
		t.Errorf("via kept: %v", v)
	}
	if b := d.base(); b != nat {
		t.Errorf("base %s", b)
	}
}

// A distro found off vEthernet (WSL) never takes a TUN proxy's address
// (198.18.0.0/15) as its via, though it answers from WSL: Windows' LAN
// address that answers is taken, and with none, no via.
func TestWSLViaNeverFakeIP(t *testing.T) {
	home, read := codexHome(t, `{"OPENAI_API_KEY":"sk-x"}`, "model = \"gpt-5.5\"\n")
	d := cyberCaiusDistro(t, home)
	port := gateway.Port()
	nat, tun, lan := "http://172.25.160.1:"+port, "http://198.18.0.1:"+port, "http://192.168.1.20:"+port
	fakeReach(t, map[string]bool{gateway.URL(): true, nat: true, tun: true, lan: true})
	answers := map[string]string{nat: "no", tun: "ok", lan: "ok"}
	mu := fakeVias(t, nil, []string{"198.18.0.1", "192.168.1.20"}, answers)
	seeDistro(t, &d)
	a := wslCodex(d)
	if err := a.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	driftSettled(t, a)
	if cfg := read(); !strings.Contains(cfg, `base_url = "`+lan+`/v1"`) || strings.Contains(cfg, "198.18.") {
		t.Fatalf("not on the LAN's address:\n%s", cfg)
	}
	if v, _ := wslrun.Via(); len(v) != 1 || v[0].String() != "192.168.1.20" {
		t.Errorf("via %v", v)
	}

	// the TUN adapter alone answers: no via, the agent stays on vEthernet
	// (WSL), where the firewall's notice says what to do
	gateway.SetWSLVia(nil, nil)
	mu.Lock()
	answers[lan] = "no"
	mu.Unlock()
	wslViaCandidates = func() []string { return []string{"198.18.0.1"} }
	wslFindVia(d, nat)
	if v, tr := wslrun.Via(); len(v) != 0 || len(tr) != 0 {
		t.Errorf("via %v, trying %v", v, tr)
	}
}

// A distro with no default route (no ip(8) in it) took its first
// nameserver as Windows. Under WSL's DNS tunneling that is 10.255.255.254,
// the distro's own, as in CyberCaius's /etc/resolv.conf: never Windows.
// Windows' address on vEthernet (WSL), which WSL writes there without DNS
// tunneling, still is.
func TestWSLNameserverOnlyWhereWindows(t *testing.T) {
	fakeWSLNet(t, "172.25.160.1/20")
	noRoute := strings.Replace(cyberCaiusProbe, "route:default via 172.25.160.1 dev eth0 proto kernel onlink\n", "", 1)
	if d := parseProbe("Ubuntu-24.04", noRoute); d == nil || d.Gateway != "" {
		t.Fatalf("DNS tunneling's nameserver taken: %+v", d)
	}
	for _, ns := range []string{"127.0.0.53", "198.18.0.2", "0.0.0.0"} {
		out := "home:/home/me\nns:nameserver " + ns + "\nnet:nat\n"
		if d := parseProbe("U", out); d == nil || d.Gateway != "" {
			t.Errorf("%s taken: %+v", ns, d)
		}
	}
	out := "home:/home/me\nns:nameserver 172.25.160.1\nnet:nat\n"
	if d := parseProbe("U", out); d == nil || d.Gateway != "172.25.160.1" {
		t.Errorf("vEthernet (WSL)'s nameserver not taken: %+v", d)
	}
}

// Codex in CyberCaius's distro, found shut at vEthernet (WSL) once (the
// gateway not listening there yet), is asked again once the gateway
// listens there, and stays on 172.25.160.1 when it answers: no address of
// Windows' LAN is taken as a via over it.
func TestWSLNetAskedAgainBeforeAVia(t *testing.T) {
	home, read := codexHome(t, `{"OPENAI_API_KEY":"sk-x"}`, "model = \"gpt-5.5\"\n")
	d := cyberCaiusDistro(t, home)
	port := gateway.Port()
	nat, lan := "http://172.25.160.1:"+port, "http://192.168.1.20:"+port
	fakeReach(t, map[string]bool{gateway.URL(): true, nat: true, lan: true})
	fakeVias(t, nil, []string{"192.168.1.20"}, map[string]string{lan: "ok"})
	var mu sync.Mutex
	asked, waited := 0, []string{}
	was := wslRun
	wslRun = func(dur time.Duration, args ...string) ([]byte, error) {
		if slices.Contains(args, wslReachScript) && args[len(args)-3] == nat {
			mu.Lock()
			defer mu.Unlock()
			asked++
			if asked == 1 {
				return []byte("no\n"), nil
			}
			return []byte("ok\n"), nil
		}
		return was(dur, args...)
	}
	t.Cleanup(func() { wslRun = was })
	oldN := wslNetListening
	wslNetListening = func(ip string) bool {
		mu.Lock()
		defer mu.Unlock()
		waited = append(waited, ip)
		return true
	}
	t.Cleanup(func() { wslNetListening = oldN })
	seeDistro(t, &d)
	a := wslCodex(d)
	if err := a.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	if dr := driftSettled(t, a); dr != nil {
		t.Errorf("answered when asked again, still %+v", dr)
	}
	if cfg := read(); !strings.Contains(cfg, `base_url = "`+nat+`/v1"`) || strings.Contains(cfg, "192.168.1.20") {
		t.Fatalf("moved off vEthernet (WSL):\n%s", cfg)
	}
	if v, tr := wslrun.Via(); len(v) != 0 || len(tr) != 0 {
		t.Errorf("via %v, trying %v", v, tr)
	}
	mu.Lock()
	defer mu.Unlock()
	if asked != 2 || !slices.Equal(waited, []string{"172.25.160.1"}) {
		t.Errorf("asked %d times, waited for %v", asked, waited)
	}
}
