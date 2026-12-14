package agent

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
)

// almaDistro is a NAT distro "Ubuntu" with an Alma whose data folder
// keeps the device id id, its files under a temp root.
func almaDistro(t *testing.T, id string) distro {
	t.Helper()
	root := t.TempDir()
	if id != "" {
		writeFile(t, filepath.Join(root, "home", "me", ".config", "alma", "device-id"), id+"\n")
	} else if err := os.MkdirAll(filepath.Join(root, "home", "me", ".config", "alma"), 0o755); err != nil {
		t.Fatal(err)
	}
	almaWSLFound.Lock()
	almaWSLFound.at = nil
	almaWSLFound.Unlock()
	t.Cleanup(func() {
		almaWSLFound.Lock()
		almaWSLFound.at = nil
		almaWSLFound.Unlock()
	})
	return distro{Name: "Ubuntu", Root: root, Home: "/home/me", Has: map[string]bool{"dir:.config/alma": true},
		Gateway: "172.20.0.1", Running: true}
}

// Oxidane1 on X: magpie on Windows didn't manage the Alma installed in a
// WSL distro. An Alma there (desktop or alma-server, found by its folder
// or alma-server on PATH) is a twin of its own, reached through the API
// Windows' localhost forwards to it, and told from Windows' own Alma by
// the device id its /api/health gives. Choosing magpie's model gives it
// magpie's provider at Windows' address on the WSL network with the WSL
// key, never 127.0.0.1, which a NAT distro doesn't reach Windows at; going
// back to Alma's model takes it out again.
func TestWSLAlma(t *testing.T) {
	syncHome(t)
	moveHostDirs(t)
	fakeWSLNet(t, "172.20.0.1/20")
	f := startAlma(t)
	f.health = map[string]any{"status": "ok", "deviceId": "dev-ubuntu", "uid": 1000}
	d := almaDistro(t, "dev-ubuntu")

	a := wslAgent(wslKindOf("alma"), d)
	if a.ID != "alma@wsl:Ubuntu" || a.Name != "Alma · WSL Ubuntu" || a.Dir != filepath.Join(d.Root, "home", "me", ".config", "alma") {
		t.Fatalf("%s %q %s", a.ID, a.Name, a.Dir)
	}
	fl := a.Field("model")
	if got := fl.Get(); got != "own:gpt-4o" {
		t.Fatalf("get: %q", got)
	}
	var ref string
	for _, o := range fl.Options(a.Values()) {
		if o.Ref != "" {
			ref = o.Ref
			break
		}
	}
	if ref == "" {
		t.Fatal("no magpie model offered")
	}
	if err := a.Pick("model", "magpie/"+ref); err != nil {
		t.Fatal(err)
	}
	nat := "http://172.20.0.1:" + gateway.Port()
	var p map[string]any
	for _, x := range f.providers {
		if x["name"] == "magpie" {
			p = x
		}
	}
	if p == nil || p["baseURL"] != nat+"/v1" || len(f.keys) != 1 || f.keys[0] != agentKeyAt("alma", nat) || !strings.HasPrefix(f.keys[0], "wsl-") {
		t.Fatalf("magpie's provider in the distro's Alma: %v keys %v", p, f.keys)
	}
	if chat := f.settings["chat"].(map[string]any); chat["defaultModel"] != p["id"].(string)+":"+ref {
		t.Fatalf("settings: %v", f.settings)
	}
	if got := fl.Get(); got != "magpie/"+ref {
		t.Fatalf("get: %q", got)
	}
	if msg := a.Check(); msg != "" {
		t.Fatal(msg)
	}
	f.takeWrites()
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if w := f.takeWrites(); len(w) != 0 {
		t.Fatalf("sync wrote %v", w)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if len(f.providers) != 1 || f.providers[0]["id"] != "own" {
		t.Fatalf("Disconnect left %v", f.providers)
	}
}

// The Alma answering at Windows' localhost is another's: Windows' own (no
// uid, no device id of the distro's) or another distro's. The distro's
// twin reads nothing from it and writes nothing to it, and says its Alma
// isn't answering.
func TestWSLAlmaNotAnother(t *testing.T) {
	syncHome(t)
	moveHostDirs(t)
	fakeWSLNet(t, "172.20.0.1/20")
	f := startAlma(t)
	for _, h := range []map[string]any{
		{"status": "ok", "deviceId": "dev-windows"},
		{"status": "ok", "deviceId": "dev-debian", "uid": 1000},
	} {
		f.health = h
		d := almaDistro(t, "dev-ubuntu")
		a := wslAgent(wslKindOf("alma"), d)
		if got := a.Field("model").Get(); got != "" {
			t.Errorf("%v: read %q from another Alma", h, got)
		}
		err := a.Pick("model", "")
		if err == nil || !strings.Contains(err.Error(), "Alma in WSL Ubuntu isn't answering") {
			t.Errorf("%v: pick: %v", h, err)
		}
		if w := f.takeWrites(); len(w) != 0 {
			t.Errorf("%v: wrote %v", h, w)
		}
	}
	// an Alma from before device ids is the distro's by its uid, which
	// Windows' own has none of
	f.health = map[string]any{"status": "ok", "uid": 1000}
	a := wslAgent(wslKindOf("alma"), almaDistro(t, ""))
	if got := a.Field("model").Get(); got != "own:gpt-4o" {
		t.Errorf("an Alma without device id: %q", got)
	}
	f.health = map[string]any{"status": "ok"}
	a = wslAgent(wslKindOf("alma"), almaDistro(t, ""))
	if got := a.Field("model").Get(); got != "" {
		t.Errorf("Windows' own Alma read as the distro's: %q", got)
	}
}

// While the distro is stopped its Alma isn't asked (nor its files read,
// which would start it), and magpie's models are still offered.
func TestWSLAlmaAsleep(t *testing.T) {
	syncHome(t)
	moveHostDirs(t)
	f := startAlma(t)
	f.health = map[string]any{"status": "ok", "uid": 1000}
	var asked sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Lock()
		n++
		asked.Unlock()
		f.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	almaAPI = srv.URL // startAlma puts it back
	d := almaDistro(t, "")
	d.Running = false
	a := wslAgent(wslKindOf("alma"), d)
	fl := a.Field("model")
	fl.Get()
	if len(fl.Options(a.Values())) == 0 {
		t.Error("no magpie models offered while the distro is stopped")
	}
	// the agent as made for a distro the probe found stopped
	d.Running, d.up = true, func() bool { return false }
	if err := almaIn(d.place("alma@wsl:Ubuntu")).Sync(); err != nil {
		t.Fatal(err)
	}
	asked.Lock()
	defer asked.Unlock()
	if n != 0 {
		t.Fatalf("asked a stopped distro's Alma %d times", n)
	}
}

// On Windows, an Alma at localhost that says it has a uid is a WSL
// distro's, forwarded there: this machine's Alma doesn't take it for its
// own, and wire it with 127.0.0.1, which a NAT distro doesn't reach
// Windows at. When Windows' own Alma took the next port while WSL's held
// 23001, each side reaches its own instance.
func TestAlmaHereNotWSL(t *testing.T) {
	syncHome(t)
	moveHostDirs(t)
	fakeWSLNet(t, "172.20.0.1/20")
	f := startAlma(t)
	was := almaWSLVet
	almaWSLVet = true
	t.Cleanup(func() { almaWSLVet = was })
	f.health = map[string]any{"status": "ok", "deviceId": "dev-ubuntu", "uid": 1000}
	if got := alma().Field("model").Get(); got != "" {
		t.Fatalf("this machine's Alma read a distro's: %q", got)
	}
	// Windows' Alma on the second port while WSL's holds the first
	win := &fakeAlma{
		providers: []map[string]any{{"id": "win-own", "name": "WinOpenAI", "type": "openai", "enabled": true}},
		settings:  map[string]any{"chat": map[string]any{"defaultModel": "win-own:gpt-5"}},
		health:    map[string]any{"status": "ok", "deviceId": "dev-windows"},
	}
	winSrv := httptest.NewServer(win)
	t.Cleanup(winSrv.Close)
	wasAPIs := almaWSLAPIs
	almaWSLAPIs = func() []string { return []string{almaAPI, winSrv.URL} }
	t.Cleanup(func() { almaWSLAPIs = wasAPIs })
	if got := alma().Field("model").Get(); got != "win-own:gpt-5" {
		t.Fatalf("this machine's Alma on the second port: %q", got)
	}
	d := almaDistro(t, "dev-ubuntu")
	if got := wslAgent(wslKindOf("alma"), d).Field("model").Get(); got != "own:gpt-4o" {
		t.Fatalf("distro's Alma on the first port: %q", got)
	}
	almaWSLAPIs = wasAPIs
	f.health = map[string]any{"status": "ok", "deviceId": "dev-windows"}
	if got := alma().Field("model").Get(); got != "own:gpt-4o" {
		t.Fatalf("this machine's own Alma: %q", got)
	}
}

// A cached miss while Alma in WSL wasn't running yet doesn't keep an
// explicit Pick from reaching Alma once the user starts it.
func TestWSLAlmaStartsAfterCachedMiss(t *testing.T) {
	syncHome(t)
	moveHostDirs(t)
	fakeWSLNet(t, "172.20.0.1/20")
	f := startAlma(t)
	wasFor := almaReadFor
	almaReadFor = time.Minute
	t.Cleanup(func() { almaReadFor = wasFor })
	// First poll: Windows' Alma (not Ubuntu's) answers on localhost -> cached miss
	f.health = map[string]any{"status": "ok", "deviceId": "dev-windows"}
	d := almaDistro(t, "dev-ubuntu")
	a := wslAgent(wslKindOf("alma"), d)
	if got := a.Field("model").Get(); got != "" {
		t.Fatalf("before Ubuntu's Alma started: %q", got)
	}
	// Now Ubuntu's Alma answers on localhost: an explicit Pick bypasses the cached miss
	f.health = map[string]any{"status": "ok", "deviceId": "dev-ubuntu", "uid": 1000}
	var ref string
	for _, o := range a.Field("model").Options(a.Values()) {
		if o.Ref != "" {
			ref = o.Ref
			break
		}
	}
	if ref == "" {
		t.Fatal("no magpie model offered")
	}
	if err := a.Pick("model", "magpie/"+ref); err != nil {
		t.Fatalf("Pick after Alma started failed on stale cache: %v", err)
	}
}

// A distro with Alma's folder (.config/alma or alma-server's
// .local/share/alma), or alma-server on its PATH, lists an Alma twin.
func TestWSLAlmaFound(t *testing.T) {
	syncHome(t)
	if !strings.Contains(wslProbeScript(), `[ -d "$HOME/.local/share/alma" ] && echo dir:.local/share/alma; `) {
		t.Fatalf("probe doesn't look for alma-server's data folder:\n%s", wslProbeScript())
	}
	for _, has := range []string{"dir:.config/alma\n", "dir:.local/share/alma\n", "bin:alma-server /usr/local/bin/alma-server\n"} {
		root := t.TempDir()
		undo := FakeWSL(map[string]string{"Ubuntu": "home:/home/me\n" + has}, map[string]string{"Ubuntu": root})
		var ids []string
		for _, a := range wslAgents() {
			ids = append(ids, a.ID)
		}
		undo()
		if !slices.Contains(ids, "alma@wsl:Ubuntu") {
			t.Errorf("%q: %v", has, ids)
		}
	}
}
