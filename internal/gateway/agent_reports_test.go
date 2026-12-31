package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// reportCall posts body to the report route as adminCall does.
func reportCall(h http.Handler, from, host, key, body string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", provider.RemoteAgentReportPath, strings.NewReader(body))
	r.RemoteAddr = from
	r.Host = "127.0.0.1:3425"
	if host != "" {
		r.Host = host
	}
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func reportBody(secret, device string, agents ...provider.ReportedAgent) string {
	if agents == nil {
		agents = []provider.ReportedAgent{}
	}
	b, _ := json.Marshal(provider.AgentReport{ID: secret, Device: device, User: "ops", OS: "linux", Version: "v0.1.1", Agents: agents})
	return string(b)
}

const (
	secretA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	secretB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func reportedNow(t *testing.T) []ReportedDevice {
	t.Helper()
	list, err := ReportedDevices(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// TestAgentReportGuards holds the report route (#8318) to another
// computer's magpie with a gateway key: no request without a key (from
// this computer too), no web page, no rebound Host, no read-only key and
// no other machine while magpie isn't shared writes a computer into the
// Agents page.
func TestAgentReportGuards(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	keys, secrets := newCaller(t, "plain", "held", "display")
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{"a/*"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("access-key", access.Change{Key: keys[2].ID, ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	plain, held, display := secrets[0], secrets[1], secrets[2]
	h := lanGuard(New().Handler())
	const loop, lan = "127.0.0.1:50000", "192.0.2.7:50000"
	body := reportBody(secretA, "srv-1", provider.ReportedAgent{Agent: "claude", Model: "sonnet"})
	refused := func(t *testing.T, w *httptest.ResponseRecorder, code int, what string) {
		t.Helper()
		if w.Code != code {
			t.Errorf("%s: %d %s, want %d", what, w.Code, w.Body, code)
		}
	}
	t.Run("no key", func(t *testing.T) {
		refused(t, reportCall(h, loop, "", "", body, nil), 401, "from this computer with no key")
		refused(t, reportCall(h, loop, "", "not-a-key", body, nil), 401, "with a key magpie doesn't know")
		refused(t, reportCall(h, lan, "", "", body, nil), 401, "from the network with no key")
	})
	t.Run("a web page", func(t *testing.T) {
		for _, from := range []string{loop, lan} {
			for _, hdr := range []map[string]string{
				{"Origin": "null"},
				{"Origin": "https://attacker.example"},
				{"Origin": "http://127.0.0.1:3425"},
				{"Sec-Fetch-Site": "same-origin"},
				{"Sec-Fetch-Mode": "cors"},
			} {
				refused(t, reportCall(h, from, "", plain, body, hdr), 403, from+" with a key and "+mapString(hdr))
			}
		}
	})
	t.Run("a rebound Host", func(t *testing.T) {
		for _, host := range []string{"attacker.example", "attacker.example:3425", "rebind.localhost:3425"} {
			refused(t, reportCall(h, loop, host, plain, body, nil), 403, "loopback reached as "+host)
		}
	})
	t.Run("a read-only key", func(t *testing.T) {
		refused(t, reportCall(h, loop, "", display, body, nil), 403, "a read-only key from this computer")
		refused(t, reportCall(h, lan, "", display, body, nil), 403, "a read-only key from the network")
	})
	t.Run("not shared", func(t *testing.T) {
		s := settings.Load()
		s.LAN = false
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			s := settings.Load()
			s.LAN = true
			settings.Save(s)
		})
		refused(t, reportCall(h, lan, "", plain, body, nil), 403, "from the network while magpie isn't shared")
	})
	if list := reportedNow(t); len(list) != 0 {
		t.Fatalf("a refused report was kept: %+v", list)
	}
	t.Run("a key", func(t *testing.T) {
		w := reportCall(h, lan, "", plain, body, nil)
		if w.Code != 204 {
			t.Fatalf("a plain key from the network: %d %s", w.Code, w.Body)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("Cache-Control %q", w.Header().Get("Cache-Control"))
		}
		if w := reportCall(h, loop, "localhost:3425", held, reportBody(secretB, "srv-2"), nil); w.Code != 204 {
			t.Errorf("a held key as localhost: %d %s", w.Code, w.Body)
		}
		list := reportedNow(t)
		if len(list) != 2 {
			t.Fatalf("kept %+v", list)
		}
		d := list[1]
		if d.Device != "srv-1" || d.KeyID != keys[0].ID || d.KeyName != "plain" || d.User != "ops" || len(d.Agents) != 1 || d.Agents[0].Model != "sonnet" {
			t.Errorf("kept %+v", d)
		}
		raw, err := os.ReadFile(reportsPath())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), secretA) {
			t.Error("the computer's secret was kept as it came")
		}
		if fi, err := os.Stat(reportsPath()); err == nil && runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s is %v", reportsPath(), fi.Mode().Perm())
		}
	})
	t.Run("bad", func(t *testing.T) {
		for what, b := range map[string]string{
			"no JSON":    "nope",
			"no secret":  reportBody("", "srv-1"),
			"a short id": reportBody("abc", "srv-1"),
			"no device":  reportBody(secretA, "  \t"),
		} {
			refused(t, reportCall(h, loop, "", plain, b, nil), 400, what)
		}
		r := httptest.NewRequest("POST", provider.RemoteAgentReportPath, io.LimitReader(zeros{}, reportBodyMost+1))
		r.RemoteAddr = loop
		r.Host = "127.0.0.1:3425"
		r.Header.Set("Authorization", "Bearer "+plain)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		refused(t, w, http.StatusRequestEntityTooLarge, "a body over the most")
	})
}

// TestAgentReportsApart: a report is kept under its key and the computer's
// own secret, so two computers of one name with one key stay two, a
// computer can't write over or remove one with another key, and the one
// that turns its switch off removes itself alone.
func TestAgentReportsApart(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	_, secrets := newCaller(t, "one", "two")
	one, two := secrets[0], secrets[1]
	h := lanGuard(New().Handler())
	const lan = "192.0.2.7:50000"
	ok := func(key, body string) {
		t.Helper()
		if w := reportCall(h, lan, "", key, body, nil); w.Code != 204 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	ok(one, reportBody(secretA, "srv", provider.ReportedAgent{Agent: "codex", Model: "gpt-5"}))
	ok(one, reportBody(secretB, "srv", provider.ReportedAgent{Agent: "codex", Model: "gpt-4"}))
	// the same secret with another key: a computer that knows another's
	// secret still can't write over it without that key
	ok(two, reportBody(secretA, "srv", provider.ReportedAgent{Agent: "codex", Model: "evil"}))
	list := reportedNow(t)
	if len(list) != 3 {
		t.Fatalf("kept %d: %+v", len(list), list)
	}
	ids := map[string]string{}
	for _, d := range list {
		ids[d.ID] = d.Agents[0].Model
	}
	if len(ids) != 3 {
		t.Fatalf("two reports under one id: %+v", list)
	}
	// a new report from the first replaces its own entry alone
	ok(one, reportBody(secretA, "srv", provider.ReportedAgent{Agent: "codex", Model: "gpt-5.1"}))
	models := map[string]bool{}
	for _, d := range reportedNow(t) {
		models[d.Agents[0].Model] = true
	}
	if len(models) != 3 || !models["gpt-5.1"] || !models["gpt-4"] || !models["evil"] || models["gpt-5"] {
		t.Errorf("after a second report: %v", models)
	}
	// off from the second key with the first's secret removes its own only
	off, _ := json.Marshal(provider.AgentReport{ID: secretA, Off: true})
	ok(two, string(off))
	models = map[string]bool{}
	for _, d := range reportedNow(t) {
		models[d.Agents[0].Model] = true
	}
	if len(models) != 2 || models["evil"] {
		t.Errorf("after off: %v", models)
	}
	// an off for a computer never kept writes nothing
	before, _ := os.ReadFile(reportsPath())
	off, _ = json.Marshal(provider.AgentReport{ID: strings.Repeat("c", 64), Off: true})
	ok(two, string(off))
	if after, _ := os.ReadFile(reportsPath()); string(after) != string(before) {
		t.Error("an off for no computer wrote the file")
	}
}

// TestAgentReportKept: control characters and long names are cut, a
// computer past reportKeep is dropped, one key keeps reportsPerKey
// computers, and a file that can't be parsed is never taken for none.
func TestAgentReportKept(t *testing.T) {
	fresh(t)
	now := time.Now()
	d := ReportedDevice{ID: "x", KeyID: "k", Device: cleanReport("srv\n\x1b[31m "+strings.Repeat("é", 200), 100), Agents: []provider.ReportedAgent{}}
	if strings.ContainsAny(d.Device, "\n\x1b ") || len([]rune(d.Device)) != 100 {
		t.Errorf("cleaned %q", d.Device)
	}
	if err := keepReport("old", &ReportedDevice{ID: "old", KeyID: "k", Device: "old"}, now.Add(-reportKeep-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if list, _ := ReportedDevices(now); len(list) != 0 {
		t.Errorf("past reportKeep: %+v", list)
	}
	for i := range reportsPerKey + 3 {
		id := "d" + string(rune('A'+i/26)) + string(rune('a'+i%26))
		if err := keepReport(id, &ReportedDevice{ID: id, KeyID: "k", Device: id}, now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if err := keepReport("other", &ReportedDevice{ID: "other", KeyID: "k2", Device: "other"}, now); err != nil {
		t.Fatal(err)
	}
	list, err := ReportedDevices(now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, d := range list {
		if d.KeyID == "k" {
			n++
		}
		if d.ID == "dAa" {
			t.Error("the one heard from longest ago was kept over the limit")
		}
	}
	if n != reportsPerKey || len(list) != reportsPerKey+1 {
		t.Errorf("kept %d of key k, %d in all", n, len(list))
	}
	if err := os.WriteFile(reportsPath(), []byte("{half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReportedDevices(now); err == nil {
		t.Error("a file that can't be parsed read as none")
	}
	if err := keepReport("new", &ReportedDevice{ID: "new", KeyID: "k2", Device: "new"}, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if list, _ := ReportedDevices(now.Add(2 * time.Hour)); len(list) != reportsPerKey+2 {
		t.Errorf("written over a bad file from %d computers, want the last good read and the new one", len(list))
	}
}
