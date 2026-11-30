package gui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/update"
)

// A magpie in a container with an update webhook set (Sunwuyuan on
// Discord): the version row's Update and the header's ask the webhook for
// the version out instead of saying to pull the image, the page is told
// the webhook's host and never its path or token, and the clock doesn't
// ask again for a version sent. With no webhook it says to pull the image
// as before.
func TestUpdateInContainerAsksTheWebhook(t *testing.T) {
	sandboxHome(t)
	const path, token = "/api/deploy/s3cr3t-path", "s3cr3t-token"
	asked := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		asked <- r.Header.Get("Authorization") + " " + r.URL.Path + " " + string(b)
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	s := settings.Load()
	s.UpdateHook, s.UpdateHookToken = srv.URL+path, token
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	wasC := inContainer
	t.Cleanup(func() { inContainer = wasC })
	inContainer = func() bool { return true }

	u := freshUpdater(t, false)
	u.state, u.latest, u.stuck, u.asked = "available", &update.Release{Version: "0.1.5001", URL: "https://github.com/yetone/magpie/releases/tag/v0.1.5001"}, "container", time.Now()
	j := u.json()
	if j.Hook == nil || j.Hook.Host != host || j.Hook.State != "" || j.Stuck != "" || j.URL != "" {
		t.Fatalf("with a webhook: %+v (hook %+v)", j, j.Hook)
	}
	noSecret := func(what string, b []byte) {
		t.Helper()
		for _, v := range []string{"s3cr3t-path", token} {
			if strings.Contains(string(b), v) {
				t.Fatalf("%s carries %q: %s", what, v, b)
			}
		}
	}
	b, _ := json.Marshal(j)
	noSecret("/api/update", b)

	j = postInstall(t, &openedURLs{})
	if j.Hook == nil {
		t.Fatalf("install: %+v", j)
	}
	select {
	case got := <-asked:
		if !strings.HasPrefix(got, "Bearer "+token+" "+path+" ") || !strings.Contains(got, `"version":"0.1.5001"`) {
			t.Fatalf("the webhook got %q", got)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Update didn't ask the webhook")
	}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if j = u.json(); j.Hook != nil && j.Hook.State == "sent" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("never sent: %+v", j.Hook)
		}
	}
	// automatic updates with Restart automatically on: sent already
	s.AutoRestart = true
	was := update.HookNow()
	u.autoTick(s)
	if now := update.HookNow(); now != was {
		t.Fatalf("the clock asked again for a version sent: %+v", now)
	}
	// and asks for a newer one by itself
	u.mu.Lock()
	u.latest = &update.Release{Version: "0.1.5002"}
	u.mu.Unlock()
	u.autoTick(s)
	select {
	case got := <-asked:
		if !strings.Contains(got, `"version":"0.1.5002"`) {
			t.Fatalf("the clock asked %q", got)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the clock didn't ask for a newer version")
	}
	for deadline := time.Now().Add(30 * time.Second); update.HookNow().State == "sending"; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the clock's ask never ended")
		}
	}

	// the settings page says the host and that a token is set, never either
	st := settingsState()
	if st.UpdateHookHost != host || !st.UpdateHookTokenSet || st.UpdateHookEnv || !st.UpdateHookShow {
		t.Fatalf("settings: %q %v %v %v", st.UpdateHookHost, st.UpdateHookTokenSet, st.UpdateHookEnv, st.UpdateHookShow)
	}
	b, _ = json.Marshal(st)
	noSecret("/api/settings", b)

	// no webhook: pull the image, as before
	s = settings.Load()
	s.UpdateHook, s.UpdateHookToken = "", ""
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if j := u.json(); j.Hook != nil || j.Stuck != "container" {
		t.Fatalf("without a webhook: %+v", j)
	}
}

// The webhook is set on its own route, refused when it isn't an address,
// and taken away with its token; a page's whole-settings save neither
// writes nor clears it.
func TestUpdateHookRoute(t *testing.T) {
	sandboxHome(t)
	h := Handler(nil, nil)
	call := func(path, body string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	if code, body := call("/api/settings/update-hook", `{"hook":"watchtower:8080/s3cr3t-path","token":"s3cr3t-token"}`); code == 200 || strings.Contains(body, "s3cr3t") {
		t.Fatalf("a bad address: %d %s", code, body)
	}
	code, body := call("/api/settings/update-hook", `{"hook":"http://watchtower:8080/v1/update?key=s3cr3t-path","token":"s3cr3t-token"}`)
	if code != 200 || strings.Contains(body, "s3cr3t") || !strings.Contains(body, `"updateHookHost":"watchtower:8080"`) || !strings.Contains(body, `"updateHookTokenSet":true`) {
		t.Fatalf("set: %d %s", code, body)
	}
	// the whole page saved, as savePrefs sends it: kept
	code, body = call("/api/settings", body)
	if s := settings.Load(); code != 200 || s.UpdateHook != "http://watchtower:8080/v1/update?key=s3cr3t-path" || s.UpdateHookToken != "s3cr3t-token" {
		t.Fatalf("a page's save: %d %s, hook %q", code, body, s.UpdateHook)
	}
	if code, body := call("/api/settings/update-hook", `{"hook":""}`); code != 200 || strings.Contains(body, "updateHookHost") {
		t.Fatalf("removed: %d %s", code, body)
	}
	if s := settings.Load(); s.UpdateHook != "" || s.UpdateHookToken != "" {
		t.Fatalf("removed, yet %q %q", s.UpdateHook, s.UpdateHookToken)
	}
}
