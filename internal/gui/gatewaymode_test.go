package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// Gateway mode (Player on Discord): magpie web with no agents on its
// machine is in it by itself, and so is one started with --gateway;
// Settings' On or Off wins over both, and the Settings page's own save
// leaves it as it is. The app's windows are never in it. The page is told
// before it paints (boot.js), and the settings say why.
func TestGatewayMode(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	here := false
	was, wasBox := agentsHere, containerKept
	agentsHere = func() bool { return here }
	containerKept = func() bool { return false }
	t.Cleanup(func() { agentsHere, containerKept = was, wasBox; WebGateway.Store(false); webPage.Store(false) })

	srv := webPageHandler(t, webHost{func() {}}, nil)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	type state struct {
		GatewayMode string
		GatewayOn   bool
		GatewayWhy  string
		Web         bool
	}
	check := func(when string, on bool, why string) {
		t.Helper()
		var s state
		if rec := do("GET", "/api/settings", ""); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &s) != nil {
			t.Fatalf("%s: settings %d %s", when, rec.Code, rec.Body)
		}
		if !s.Web || s.GatewayOn != on || s.GatewayWhy != why {
			t.Fatalf("%s: settings say %+v, want on=%v why=%q", when, s, on, why)
		}
		boot := do("GET", "/boot.js", "").Body.String()
		if strings.Contains(boot, `"gateway":true`) != on {
			t.Fatalf("%s: boot.js %s", when, boot)
		}
		// and why, which keeps the Agents page with no agent here
		if on && !strings.Contains(boot, `"gatewayWhy":"`+why+`"`) || !on && strings.Contains(boot, `"gatewayWhy"`) {
			t.Fatalf("%s: boot.js doesn't say why (%q): %s", when, why, boot)
		}
	}
	set := func(mode string) {
		t.Helper()
		if rec := do("POST", "/api/settings/gateway-mode", `{"mode":"`+mode+`"}`); rec.Code != http.StatusOK {
			t.Fatalf("set %q: %d %s", mode, rec.Code, rec.Body)
		}
	}

	check("no agents here", true, "no-agents")
	here = true
	check("an agent here", false, "")
	WebGateway.Store(true)
	check("--gateway", true, "flag")
	set("off")
	check("turned off with --gateway", false, "off")
	if settings.Load().GatewayMode != "off" {
		t.Fatalf("saved %q", settings.Load().GatewayMode)
	}
	// the Settings page's save, which sends what it was drawn with, leaves it
	if rec := do("POST", "/api/settings", `{"theme":"dark","lang":"en","gatewayMode":"on"}`); rec.Code != http.StatusOK {
		t.Fatalf("settings save: %d %s", rec.Code, rec.Body)
	}
	check("after the Settings page's save", false, "off")
	WebGateway.Store(false)
	set("on")
	check("turned on with agents here", true, "on")
	set("")
	check("automatic again", false, "")
	if rec := do("POST", "/api/settings/gateway-mode", `{"mode":"maybe"}`); rec.Code == http.StatusOK || settings.Load().GatewayMode != "" {
		t.Fatalf("a mode not offered was taken: %d", rec.Code)
	}

	// the app's windows: never, whatever Settings says
	set("on")
	rec := httptest.NewRecorder()
	Handler(&zoomWindows{}, nil).ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
	if strings.Contains(rec.Body.String(), `"gateway":true`) {
		t.Fatalf("the app's window was told gateway mode: %s", rec.Body)
	}
	if on, _ := gatewayMode(false); on {
		t.Fatal("gatewayMode(false) is on")
	}

	// a sync or a restored backup never brings it from another computer
	in := settings.Settings{GatewayMode: "off"}
	in.KeepOwn(settings.Settings{GatewayMode: "on"})
	if in.GatewayMode != "on" {
		t.Fatalf("KeepOwn: %q", in.GatewayMode)
	}
}

// meili145 on X: the Docker image's page showed Agents, which can do
// nothing in a container. A sign-in that installs its vendor's CLI there
// (Cursor's cursor-agent, Devin's) makes an agent be found, and gateway
// mode, which waited for none to be found, stayed off. A container is a
// gateway by itself now, agents found or not: the page is told before it
// paints, the settings say why, and Sessions lists only the gateway's
// sessions. --gateway still names itself, Off still wins, and the app's
// windows are never in it.
func TestGatewayModeInAContainer(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	box := true
	was, wasBox := agentsHere, containerKept
	agentsHere = func() bool { return true } // a CLI a sign-in installed
	containerKept = func() bool { return box }
	t.Cleanup(func() { agentsHere, containerKept = was, wasBox; WebGateway.Store(false); webPage.Store(false) })

	srv := webPageHandler(t, webHost{func() {}}, nil)
	do := func(method, path, body string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	check := func(when string, on bool, why string) {
		t.Helper()
		var s struct {
			GatewayOn  bool
			GatewayWhy string
		}
		if err := json.Unmarshal([]byte(do("GET", "/api/settings", "")), &s); err != nil {
			t.Fatal(err)
		}
		if s.GatewayOn != on || s.GatewayWhy != why {
			t.Fatalf("%s: settings say on=%v why=%q, want on=%v why=%q", when, s.GatewayOn, s.GatewayWhy, on, why)
		}
		if boot := do("GET", "/boot.js", ""); strings.Contains(boot, `"gateway":true`) != on {
			t.Fatalf("%s: boot.js %s", when, boot)
		}
		if ownSessionsOff() != on {
			t.Fatalf("%s: Sessions lists this computer's agents' files: %v", when, !on)
		}
	}

	check("in a container with an agent found", true, "container")
	box = false
	check("the same agent, no container", false, "")
	box = true
	WebGateway.Store(true)
	check("--gateway in a container", true, "flag")
	WebGateway.Store(false)
	do("POST", "/api/settings/gateway-mode", `{"mode":"off"}`)
	check("turned off in a container", false, "off")
	do("POST", "/api/settings/gateway-mode", `{"mode":""}`)
	check("automatic again", true, "container")

	rec := httptest.NewRecorder()
	Handler(&zoomWindows{}, nil).ServeHTTP(rec, httptest.NewRequest("GET", "/boot.js", nil))
	if strings.Contains(rec.Body.String(), `"gateway":true`) {
		t.Fatalf("the app's window was told gateway mode: %s", rec.Body)
	}
}

// sppp on Discord: magpie web opened on a server before DeepSeek Harness
// was installed there stayed in gateway mode with it installed, no Agents
// tab, while the terminal opened after listed it: only Settings' read said
// gateway mode had turned. Every state read of magpie web's own page says
// it now, as that read finds the agents; the app's windows' reads don't.
func TestStateSaysGatewayMode(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(h, ".local", "share"))
	t.Setenv("PATH", t.TempDir())
	here := false
	was, wasBox := agentsHere, containerKept
	agentsHere = func() bool { return here }
	containerKept = func() bool { return false }
	t.Cleanup(func() { agentsHere, containerKept = was, wasBox; WebGateway.Store(false); webPage.Store(false) })

	read := func(srv http.Handler, when string) map[string]json.RawMessage {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest("GET", "/api/state", nil))
		var s map[string]json.RawMessage
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &s) != nil {
			t.Fatalf("%s: state %d %s", when, rec.Code, rec.Body)
		}
		return s
	}
	srv := webPageHandler(t, webHost{func() {}}, nil)
	// why: what the read says gateway mode is on for, which the page keeps
	// the Agents page by ("no-agents"); none while off
	check := func(when, want, why string) {
		t.Helper()
		s := read(srv, when)
		if string(s["agents"]) != "[]" && string(s["agents"]) != "null" {
			t.Fatalf("%s: the sandbox found agents: %s", when, s["agents"])
		}
		if got := string(s["gatewayMode"]); got != want {
			t.Fatalf("%s: state says gatewayMode %q, want %q", when, got, want)
		}
		if got, _ := strconv.Unquote(string(s["gatewayWhy"])); got != why {
			t.Fatalf("%s: state says gatewayWhy %s, want %q", when, s["gatewayWhy"], why)
		}
	}
	check("no agents here", "true", "no-agents")
	here = true
	check("dsh installed", "false", "")
	here = false
	check("the last one gone", "true", "no-agents")
	WebGateway.Store(true)
	here = true
	check("--gateway", "true", "flag")
	WebGateway.Store(false)

	// an agent the read itself found (a WSL one on Windows, which the
	// boot's look doesn't wait for) counts as here
	if on, why := stateGatewayMode(true, 1); on == nil || *on || why != "" {
		t.Fatalf("an agent the read found: %v %q", on, why)
	}
	if on, why := stateGatewayMode(false, 0); on != nil || why != "" {
		t.Fatalf("not web: %v %q", *on, why)
	}

	// the app's window: never said
	here = false
	if s := read(Handler(&zoomWindows{}, nil), "the app's window"); s["gatewayMode"] != nil {
		t.Fatalf("the app's window was told gatewayMode %s", s["gatewayMode"])
	}
}
