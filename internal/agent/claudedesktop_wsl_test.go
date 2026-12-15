package agent

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/desktopdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

// CyberCaius on Discord: Claude Desktop on Windows on magpie, its Code tab
// with WSL as its host, a distro under NAT, every turn "Credentials
// rejected" with 403 "magpie isn't shared on the local network", sharing
// off. Desktop 2.7032 runs such a session in the distro with its
// profile's address and key (its WSL sessions skip the provider_loopback
// refusal SSH ones meet), and the relay there leads 127.0.0.1 to Windows'
// address on the WSL network. The profile's key was the shared
// TokenFor("claude-desktop"), which the gateway can't take from a network
// a Docker container shares. On Windows it is now magpie's WSL key with
// Desktop's id after it, and such a request from the WSL network is
// served; a profile written before gets it on the next sync.
func TestDesktopKeyServedFromWSL(t *testing.T) {
	old := desktopdir.OS
	desktopdir.OS = "windows"
	t.Cleanup(func() { desktopdir.OS = old })
	home, _ := desktopSandbox(t)
	t.Setenv("MAGPIE_ADDR", "")
	p := desktopPathsOf(desktopDirs("windows", home, os.Getenv))
	_, wslNet, _ := net.ParseCIDR("172.17.32.1/20")
	wslNet.IP = net.ParseIP("172.17.32.1")
	oldNets := gateway.WSLNets
	gateway.WSLNets = func() []*net.IPNet { return []*net.IPNet{wslNet} }
	t.Cleanup(func() { gateway.WSLNets = oldNets })

	a := claudeDesktop(home)
	if err := a.Field("provider").Set("magpie"); err != nil {
		t.Fatal(err)
	}
	key, _ := edit.GetJSON(p.prof, "inferenceGatewayApiKey")
	if wk := gateway.WSLKeyMade(); wk == "" || key != wk+"-claude-desktop" {
		t.Fatalf("Desktop's key %q, want the WSL key %q with its id", key, wk)
	}
	if c := a.Check(); c != "" {
		t.Errorf("check: %s", c)
	}

	front := gateway.New().Front()
	call := func(auth string) (int, string) {
		r := httptest.NewRequest("GET", "http://127.0.0.1:3425/v1/models", nil)
		r.RemoteAddr = "172.17.38.240:51000"
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: wslNet.IP, Port: 3425}))
		r.Header.Set("Authorization", "Bearer "+auth)
		r.Header.Set("anthropic-version", "2023-06-01")
		w := httptest.NewRecorder()
		front.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if code, body := call(key); code != http.StatusOK {
		t.Errorf("Desktop's key from WSL: %d %s", code, body)
	}
	if code, body := call(gateway.TokenFor("claude-desktop")); code != http.StatusForbidden || !strings.Contains(body, "WSL key") {
		t.Errorf("the shared token from WSL: %d %s, want refused", code, body)
	}

	// a profile written with the shared token, before: not called
	// changed, and a sync writes the WSL key's form
	if err := edit.SetJSON(p.prof, edit.KV{Path: "inferenceGatewayApiKey", Value: gateway.TokenFor("claude-desktop")}); err != nil {
		t.Fatal(err)
	}
	if c := a.Check(); c != "" {
		t.Errorf("check with the shared token: %s", c)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(p.prof, "inferenceGatewayApiKey"); v != key {
		t.Errorf("after a sync %q, want %q", v, key)
	}
	// a key of the user's own the gateway takes stays
	if err := edit.SetJSON(p.prof, edit.KV{Path: "inferenceGatewayApiKey", Value: "my-own"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(p.prof, "inferenceGatewayApiKey"); v != "my-own" {
		t.Errorf("the user's key after a sync: %q", v)
	}
}

// Off Windows, Desktop has no WSL sessions, and its key is the token
// naming it, as before.
func TestDesktopKeyOffWindows(t *testing.T) {
	old := desktopdir.OS
	desktopdir.OS = "darwin"
	t.Cleanup(func() { desktopdir.OS = old })
	desktopSandbox(t)
	t.Setenv("MAGPIE_ADDR", "")
	if k := desktopKey(gateway.URL()); k != gateway.TokenFor("claude-desktop") {
		t.Errorf("key %q", k)
	}
}

// mrchi110108 on X (#10253): with Settings → Network and sharing →
// Advanced → Require a key on this computer on, Claude Desktop on Windows
// was given the local key's form, which the gateway never takes from WSL,
// so its Code tab's WSL sessions were refused. It keeps the WSL key's form
// then too, which passes from WSL and, while a key is asked here, on
// loopback; a profile written with the local key's form before is not
// called changed, and a sync writes the WSL key's form over it. Turned
// off, the key is the same.
func TestDesktopKeyServedFromWSLWhileAKeyIsAskedHere(t *testing.T) {
	old := desktopdir.OS
	desktopdir.OS = "windows"
	t.Cleanup(func() { desktopdir.OS = old })
	home, _ := desktopSandbox(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	p := desktopPathsOf(desktopDirs("windows", home, os.Getenv))
	_, wslNet, _ := net.ParseCIDR("172.17.32.1/20")
	wslNet.IP = net.ParseIP("172.17.32.1")
	oldNets := gateway.WSLNets
	gateway.WSLNets = func() []*net.IPNet { return []*net.IPNet{wslNet} }
	t.Cleanup(func() { gateway.WSLNets = oldNets })
	if gateway.LocalKey() == "" {
		t.Fatal("no local key made")
	}
	if err := settings.SetLocalKey(true); err != nil || !gateway.KeyHere() {
		t.Fatalf("a key asked here: %v, %v", err, gateway.KeyHere())
	}

	a := claudeDesktop(home)
	if err := a.Field("provider").Set("magpie"); err != nil {
		t.Fatal(err)
	}
	key, _ := edit.GetJSON(p.prof, "inferenceGatewayApiKey")
	if wk := gateway.WSLKeyMade(); wk == "" || key != wk+"-claude-desktop" {
		t.Fatalf("Desktop's key %q with a key asked here, want the WSL key %q with its id", key, wk)
	}
	if c := a.Check(); c != "" {
		t.Errorf("check: %s", c)
	}

	front := gateway.New().Front()
	call := func(peer string, at net.IP, auth string) (int, string) {
		r := httptest.NewRequest("GET", "http://127.0.0.1:3425/v1/models", nil)
		r.RemoteAddr = peer
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: at, Port: 3425}))
		r.Header.Set("Authorization", "Bearer "+auth)
		r.Header.Set("anthropic-version", "2023-06-01")
		w := httptest.NewRecorder()
		front.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if code, body := call("172.17.38.240:51000", wslNet.IP, key); code != http.StatusOK {
		t.Errorf("Desktop's key from WSL: %d %s", code, body)
	}
	if code, body := call("127.0.0.1:51000", net.ParseIP("127.0.0.1"), key); code != http.StatusOK {
		t.Errorf("Desktop's key on loopback: %d %s", code, body)
	}
	local := gateway.LocalKeyMade() + "-claude-desktop"
	if code, body := call("172.17.38.240:51000", wslNet.IP, local); code != http.StatusForbidden {
		t.Errorf("the local key's form from WSL: %d %s, want refused", code, body)
	}

	// a profile written with the local key's form (v0.1.6499): not called
	// changed, and a sync writes the WSL key's form
	if err := edit.SetJSON(p.prof, edit.KV{Path: "inferenceGatewayApiKey", Value: local}); err != nil {
		t.Fatal(err)
	}
	if c := a.Check(); c != "" {
		t.Errorf("check with the local key's form: %s", c)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(p.prof, "inferenceGatewayApiKey"); v != key {
		t.Errorf("after a sync %q, want %q", v, key)
	}

	// turned off, the same key, which still passes from WSL and here
	if err := settings.SetLocalKey(false); err != nil || gateway.KeyHere() {
		t.Fatalf("off: %v, %v", err, gateway.KeyHere())
	}
	if k := desktopKey(desktopGateway()); k != key {
		t.Errorf("off: %q, want %q", k, key)
	}
	if code, body := call("127.0.0.1:51000", net.ParseIP("127.0.0.1"), key); code != http.StatusOK {
		t.Errorf("off, on loopback: %d %s", code, body)
	}
}
