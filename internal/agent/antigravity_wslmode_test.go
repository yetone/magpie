package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// antigravityWSLMode is a Windows with the Antigravity app's state file
// (none yet) and a running NAT distro, Ubuntu, whose probe says probe; it
// gives the state file, and the distro's config.json as magpie opens it.
func antigravityWSLMode(t *testing.T, probe string) (state, cfg string) {
	t.Helper()
	fakeWSLNet(t, "172.20.0.1/20")
	root := t.TempDir()
	t.Cleanup(FakeWSL(map[string]string{"Ubuntu": "home:/home/me\n" + probe + "route:default via 172.20.0.1 dev eth0\n"},
		map[string]string{"Ubuntu": root}))
	state = filepath.Join(t.TempDir(), "Antigravity", "wsl_state.json")
	was := antigravityWSLStates
	antigravityWSLStates = func() []string { return []string{state} }
	t.Cleanup(func() { antigravityWSLStates = was })
	t.Setenv("ANTIGRAVITY_WSL_DISTRO", "")
	fakeAgyRelay(t, "")
	return state, filepath.Join(root, "home", "me", ".gemini", "config", "config.json")
}

// gatewayIn says what the distro's config.json has of the gateway.
func gatewayIn(cfg string) (on, url, key string) {
	on, _ = edit.GetJSON(cfg, "gateway.enabled")
	url, _ = edit.GetJSON(cfg, "gateway.url")
	key, _ = edit.GetJSON(cfg, "gateway.apiKey")
	return
}

// CyberCaius on Discord: Antigravity on magpie on Windows, switched to
// "Connect WSL distro", came up on Google's sign-in after its restart, and
// again each time it was connected: its language server runs in the
// distro and reads the distro's ~/.gemini/config/config.json, which only
// the distro's own row wrote. The app's switch (wsl_state.json) is
// followed: the watch wires the distro's file at the relay to the gateway
// (wslrelay.go), with the WSL key, the model this machine's row is on; and
// a pick on this machine's row is made there too, off included.
func TestAntigravityFollowsWSLMode(t *testing.T) {
	home := antigravityHome(t)
	if err := provider.Save(provider.Provider{ID: "anth", Name: "Anth", Key: "k", Anthropic: "http://127.0.0.1:1", Models: []string{"claude-sonnet-5", "claude-opus-5"}}); err != nil {
		t.Fatal(err)
	}
	state, cfg := antigravityWSLMode(t, "file:.antigravity-server/bin/*/language_server\n")
	relays := fakeAgyRelay(t, "")
	native := antigravity(home)

	// on Windows, nothing of WSL's is touched
	if err := native.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cfg); !os.IsNotExist(err) {
		t.Fatalf("the distro's config.json written while the app is on Windows:\n%s", readFile(cfg))
	}
	writeFile(t, state, `{"distro":""}`)
	if done, err := antigravityFollowWSL(false, ""); !done || err != nil {
		t.Fatalf("on Windows: %v %v", done, err)
	}
	if _, err := os.Stat(cfg); !os.IsNotExist(err) {
		t.Fatal("the distro's config.json written for the app on Windows")
	}

	// the app switched into WSL mode: the watch's first look wires the
	// distro's file
	writeFile(t, state, `{"distro":"Ubuntu"}`)
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { KeepAntigravityWSLFollowed(ctx); close(ended) }()
	gw := "http://127.0.0.1:" + gateway.Port()
	waitUntil(t, func() bool { _, u, _ := gatewayIn(cfg); return u == gw })
	cancel()
	<-ended
	if on, _, key := gatewayIn(cfg); on != "true" || key != agentKeyAt("antigravity", "http://172.20.0.1:"+gateway.Port()) || !strings.HasPrefix(key, "wsl-") {
		t.Fatalf("enabled %q key %q:\n%s", on, key, readFile(cfg))
	}
	if len(*relays) == 0 || !strings.HasPrefix((*relays)[0], "Ubuntu "+gateway.Port()+" 172.20.0.1:"+gateway.Port()+" ") {
		t.Fatalf("relays %q", *relays)
	}
	if m, _ := edit.GetJSON(cfg, "models.defaultModelId"); !strings.Contains(m, "claude-sonnet-5") {
		t.Fatalf("model %q", m)
	}
	row := wslAgentByID(t, "antigravity@wsl:Ubuntu")
	if got := row.Field("model").Get(); got != "magpie/anth/claude-sonnet-5" {
		t.Fatalf("the distro's row is on %q", got)
	}

	// another model picked on this machine's row is the distro's too
	if err := native.Field("model").Set("magpie/anth/claude-opus-5"); err != nil {
		t.Fatal(err)
	}
	if m, _ := edit.GetJSON(cfg, "models.defaultModelId"); !strings.Contains(m, "claude-opus-5") {
		t.Fatalf("model after the pick %q", m)
	}
	// and off: the distro magpie put on goes off with it
	if err := native.Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	if on, _, _ := gatewayIn(cfg); on == "true" {
		t.Fatalf("the distro's gateway still on:\n%s", readFile(cfg))
	}
}

// The distro's row is the user's after magpie followed the app into it
// once: disconnected there, it stays off through the watch and a sync of
// this machine's row; picking a model on this machine's row puts it on
// again.
func TestAntigravityWSLModeKeepsUsersSay(t *testing.T) {
	home := antigravityHome(t)
	state, cfg := antigravityWSLMode(t, "file:.antigravity-server/bin/*/language_server\n")
	native := antigravity(home)
	if err := native.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, state, `{"distro":"Ubuntu"}`)
	if done, err := antigravityFollowWSL(false, ""); !done || err != nil {
		t.Fatalf("%v %v", done, err)
	}
	if on, _, _ := gatewayIn(cfg); on != "true" {
		t.Fatalf("not followed:\n%s", readFile(cfg))
	}
	if err := wslAgentByID(t, "antigravity@wsl:Ubuntu").Disconnect(); err != nil {
		t.Fatal(err)
	}
	if on, _, _ := gatewayIn(cfg); on == "true" {
		t.Fatal("the disconnect left it on")
	}
	if done, err := antigravityFollowWSL(false, ""); !done || err != nil {
		t.Fatalf("%v %v", done, err)
	}
	if err := native.Sync(); err != nil {
		t.Fatal(err)
	}
	if on, _, _ := gatewayIn(cfg); on == "true" {
		t.Fatal("the watch put back a distro the user disconnected")
	}
	if err := native.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if on, _, _ := gatewayIn(cfg); on != "true" {
		t.Fatal("a pick on this machine's row left the distro off")
	}
	if wslAgentByID(t, "antigravity@wsl:Ubuntu").Disconnected() {
		t.Fatal("still marked disconnected after the pick")
	}
}

// agy in the distro reads the same config.json: while it isn't on magpie
// the watch leaves the file alone (agy would lose its Google sign-in with
// nothing said), and the user's pick on this machine's row wires it. A
// stopped distro isn't started to be looked at: the watch tries again.
func TestAntigravityWSLModeHeldByAgy(t *testing.T) {
	home := antigravityHome(t)
	state, cfg := antigravityWSLMode(t, "file:.antigravity-server/bin/*/language_server\nbin:agy /home/me/.local/bin/agy\n")
	native := antigravity(home)
	writeFile(t, state, `{"distro":"Ubuntu"}`)
	StopFakeWSL("Ubuntu")
	if err := native.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if done, _ := antigravityFollowWSL(false, ""); done {
		t.Fatal("done with a stopped distro")
	}
	if _, err := os.Stat(cfg); !os.IsNotExist(err) {
		t.Fatal("a stopped distro's file written")
	}
	StartFakeWSL("Ubuntu")
	if done, err := antigravityFollowWSL(false, ""); !done || err != nil {
		t.Fatalf("%v %v", done, err)
	}
	if on, _, _ := gatewayIn(cfg); on == "true" {
		t.Fatal("the watch wired the file the distro's agy reads")
	}
	if err := native.Field("model").Set("magpie/anth/claude-sonnet-5"); err != nil {
		t.Fatal(err)
	}
	if on, _, _ := gatewayIn(cfg); on != "true" {
		t.Fatal("the pick didn't wire it")
	}
}

// waitUntil waits for ok, up to 10s.
func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	end := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(end) {
			t.Fatal("timed out")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
