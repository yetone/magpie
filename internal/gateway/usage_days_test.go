package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// #6211: a computer's usage is told to the key its owner let see it, and to
// nothing else: not to another key, the default for each, nor to a request
// with no key, from this computer too, nor to a web page, whatever key it
// has. What is refused is told nothing of this computer, its name either.
func TestUsageDaysGuards(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	keys, secrets := newCaller(t, "Air", "Colleague", "Held", "Reader")
	for _, i := range []int{0, 2} {
		if _, err := access.Update("usage-key", access.Change{Key: keys[i].ID, Usage: true}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := access.Update("models-key", access.Change{Key: keys[2].ID, Models: []string{"plan/m1"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("access-key", access.Change{Key: keys[3].ID, ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	usage.Append(usage.Record{Time: time.Now(), Agent: "claude", Provider: "plan", Model: "m-of-another-key", CallerKeyID: keys[1].ID, Input: 30, Status: 200})
	h := lanGuard(New().Handler())
	const path = provider.RemoteUsagePath
	const loop, lan = "127.0.0.1:50000", "192.0.2.7:50000"
	id, name := usage.Computer()
	refused := func(what string, w *httptest.ResponseRecorder, code int, says string) {
		t.Helper()
		body := w.Body.String()
		if w.Code != code || !strings.Contains(body, says) {
			t.Errorf("%s: %d %s, want %d %q", what, w.Code, body, code, says)
		}
		for _, no := range []string{"m-of-another-key", `"days"`, id, `"` + name + `"`} {
			if strings.Contains(body, no) {
				t.Errorf("%s is told %q: %s", what, no, body)
			}
		}
	}
	for _, from := range []string{loop, lan} {
		refused("no key from "+from, adminCall(h, "GET", path, from, "", "", nil), 401, "key")
		refused("an unknown key from "+from, adminCall(h, "GET", path, from, "", "not-a-key", nil), 401, "")
		refused("a key without it from "+from, adminCall(h, "GET", path, from, "", secrets[1], nil), 403, provider.KeyUsageCode)
		refused("a read-only key from "+from, adminCall(h, "GET", path, from, "", secrets[3], nil), 403, "")
		// each header a page's request has on its own, with the key that may
		for _, hdr := range []map[string]string{{"Origin": "null"}, {"Origin": "http://localhost:3000"}, {"Origin": "https://evil.example"},
			{"Sec-Fetch-Site": "same-origin"}, {"Sec-Fetch-Mode": "navigate"}} {
			refused("a page from "+from, adminCall(h, "GET", path, from, "", secrets[0], hdr), 403, "")
		}
		for _, i := range []int{0, 2} { // one held to some models may be let too
			w := adminCall(h, "GET", path, from, "", secrets[i], nil)
			var a usage.RemoteAnswer
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &a) != nil || a.Computer != id || len(a.Days) != 1 || a.Days[0].Calls[0].Input != 30 {
				t.Errorf("%s from %s: %d %s", keys[i].Name, from, w.Code, w.Body)
			}
			if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("headers: %v", w.Header())
			}
		}
	}
	// a page that had its own name turned to this computer, over plain http,
	// carries neither
	refused("a rebound page", adminCall(h, "GET", path, loop, "evil.example:3425", "", map[string]string{"User-Agent": "Mozilla/5.0"}), 403, "evil.example:3425")
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		if w := adminCall(h, method, path, loop, "", secrets[0], nil); w.Code == 200 {
			t.Errorf("%s is answered: %s", method, w.Body)
		}
	}
	for q, code := range map[string]int{"?from=yesterday": 400, "?to=2026-13-01": 400, "?from=2026-12-02&to=2026-12-01": 400, "?from=2000-01-01&to=2099-01-01": 200} {
		if w := adminCall(h, "GET", path+q, loop, "", secrets[0], nil); w.Code != code {
			t.Errorf("%s: %d %s, want %d", q, w.Code, w.Body, code)
		}
	}
	// turned off, the next request is refused
	if _, err := access.Update("usage-key", access.Change{Key: keys[0].ID}); err != nil {
		t.Fatal(err)
	}
	refused("turned off again", adminCall(h, "GET", path, lan, "", secrets[0], nil), 403, provider.KeyUsageCode)
	// not shared any more: a key from elsewhere is told nothing
	if err := access.ConfigureLAN(false, false); err != nil {
		t.Fatal(err)
	}
	refused("not shared", adminCall(h, "GET", path, lan, "", secrets[2], nil), 403, "")
}

// The whole way: a real request through this gateway, read by the magpie
// on the other computer with its key. A request the other one passed on
// itself (ViaHeader) isn't told back to it: it counts its own.
func TestUsageDaysToARemoteMagpie(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"words of the answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":30,"completion_tokens":5}}`)
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "plan", Name: "The plan", Key: "upstream-secret", Chat: up.URL + "/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Air", "Desk")
	srv := httptest.NewServer(lanGuard(New().Handler()))
	defer srv.Close()
	ask := func(secret string, hdr map[string]string) {
		t.Helper()
		r, _ := http.NewRequest("POST", srv.URL+"/v1/chat/completions", strings.NewReader(chatReq))
		r.Header.Set("Authorization", "Bearer "+secret)
		r.Header.Set("X-Session-Id", "a-session")
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatal(res.StatusCode, string(b))
		}
	}
	ask(secrets[1], nil)
	ask(secrets[0], map[string]string{"User-Agent": "magpie/1", AgentHeader: "claude", ViaHeader: "Air"})
	if n := len(usage.Load(time.Time{})); n != 2 {
		t.Fatalf("%d calls logged, want 2", n)
	}
	remote := provider.Provider{ID: "studio", Name: "Studio", Preset: provider.RemoteMagpiePreset, Anthropic: srv.URL, Key: secrets[0]}
	day := time.Now().Format(time.DateOnly)
	if _, err := provider.RemoteUsage(t.Context(), remote, day, day); err != provider.ErrRemoteUsageOff {
		t.Fatalf("before the key may: %v", err)
	}
	if _, err := access.Update("usage-key", access.Change{Key: keys[0].ID, Usage: true}); err != nil {
		t.Fatal(err)
	}
	b, err := provider.RemoteUsage(t.Context(), remote, day, day)
	if err != nil {
		t.Fatal(err)
	}
	var a usage.RemoteAnswer
	if err := json.Unmarshal(b, &a); err != nil || len(a.Days) != 1 || len(a.Days[0].Calls) != 1 {
		t.Fatalf("%v %s", err, b)
	}
	if c := a.Days[0].Calls[0]; c.Provider != "plan" || c.Model != "m1" || c.Input != 30 || c.Output != 5 || c.Status != 200 {
		t.Errorf("the call is told as %+v", c)
	}
	if f := a.Providers["plan"]; f.Name != "The plan" || len(a.Providers) != 1 {
		t.Errorf("its provider is told as %+v", a.Providers)
	}
	for _, no := range []string{keys[1].ID, "upstream-secret", up.URL, strings.TrimPrefix(up.URL, "http://"), "a-session", "words of the answer", "127.0.0.1"} {
		if strings.Contains(string(b), no) {
			t.Errorf("the answer says %q: %s", no, b)
		}
	}
}

// A key made before magpie had the permission has it off (#6211): told
// nothing by the new route, the plan of a group as it was, and the other
// routes answer it as they did.
func TestKeyFromBeforeUsagePermission(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	if err := provider.Save(provider.Provider{ID: "ra", Name: "RA", Key: "k-a", Models: []string{"m"}, Chat: "http://127.0.0.1:9/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "R", Members: []string{"ra/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	_, _ = newCaller(t, "Now") // shares magpie; its key goes with the file
	const secret = "sk-magpie-key-00000000000000000000000000000000"
	// caller-keys.json as an earlier magpie wrote it
	if err := os.WriteFile(access.Path(), []byte(`[{"id":"00000000000000aa","name":"Old","secret":"`+secret+`"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	usage.Append(usage.Record{Time: time.Now(), Agent: "claude", Provider: "ra", Model: "m", Input: 30, Status: 200})
	h := lanGuard(New().Handler())
	get := func(path string) *httptest.ResponseRecorder {
		return adminCall(h, "GET", path, "192.0.2.7:50000", "", secret, nil)
	}
	if w := get("/v1/models"); w.Code != 200 {
		t.Fatalf("the key isn't known: %d %s", w.Code, w.Body)
	}
	if w := get(provider.RemoteUsagePath); w.Code != 403 || !strings.Contains(w.Body.String(), provider.KeyUsageCode) || strings.Contains(w.Body.String(), `"days"`) {
		t.Errorf("the usage: %d %s", w.Code, w.Body)
	}
	if w := get(provider.RemotePlanPath + "?model=group/r"); w.Code != 200 || strings.Contains(w.Body.String(), "rest") {
		t.Errorf("the plan: %d %s", w.Code, w.Body)
	}
	keys, err := access.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if k.Usage {
			t.Errorf("%s has it on", k.Name)
		}
	}
}

// Nobody and no place is named in what a key that may see the usage is
// told, whatever a call was made with (#6211): an account's e-mail, a
// key's name, a folder, a provider's address, a word of a conversation.
func TestUsageDaysNameNobody(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"model":"/srv/zoe-folder/m1.gguf","choices":[{"message":{"role":"assistant","content":"zoe-answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":30,"completion_tokens":5}}`)
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "127-0-0-1", Name: "127.0.0.1", Key: "zoe-upstream", Chat: up.URL + "/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "R", Members: []string{"127-0-0-1/m1"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Air", "Zoe Desk")
	if _, err := access.Update("usage-key", access.Change{Key: keys[0].ID, Usage: true}); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"127-0-0-1/m1","messages":[{"role":"user","content":"zoe-question"}]}`))
	r.RemoteAddr = "192.0.2.7:50000"
	r.Header.Set("Authorization", "Bearer "+secrets[1])
	r.Header.Set("X-Session-Id", "zoe-session")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if rec := lastUsage(t); rec.Agent != "Zoe-Desk" { // the client named by its key, as the Usage page here has it
		t.Fatalf("the call's client is %q: this test says nothing", rec.Agent)
	}
	usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Provider: "codex", Model: "gpt-6", Requested: "codex/gpt-6#zoe@example.org", ProviderAccount: "zoe@example.org",
		ProviderKeyName: "zoe-key", CallerKeyName: "Zoe Desk", Host: "zoe.example.org", Error: "zoe@example.org is over its limit", Status: 429})
	d := adminCall(h, "GET", provider.RemoteUsagePath, "192.0.2.7:50000", "", secrets[0], nil)
	var a usage.RemoteAnswer
	if d.Code != 200 || json.Unmarshal(d.Body.Bytes(), &a) != nil || len(a.Days) != 1 || len(a.Days[0].Calls) != 2 {
		t.Fatalf("%d %s", d.Code, d.Body)
	}
	nobody := func(what string, body []byte, words ...string) {
		t.Helper()
		testenv.EachString(t, body, func(at, s string) {
			for _, no := range words {
				if strings.Contains(strings.ToLower(s), strings.ToLower(no)) {
					t.Errorf("%s says %q at %s: %s", what, no, at, s)
				}
			}
		})
	}
	nobody("the answer", d.Body.Bytes(), "zoe", "example.org", "127.0.0.1", "127-0-0-1", "/srv", keys[1].ID, secrets[1])
	// what a member of a group waits for is told beside its plan
	p := adminCall(h, "GET", provider.RemotePlanPath+"?model=group/r", "192.0.2.7:50000", "", secrets[0], nil)
	if p.Code != 200 || !strings.Contains(p.Body.String(), `"rests":true`) {
		t.Fatalf("the plan: %d %s", p.Code, p.Body)
	}
	nobody("the plan", p.Body.Bytes(), "zoe", "example.org", up.URL, "/srv", keys[1].ID, secrets[1])
}

// A gateway key's usage answers cover this computer's own calls: what a
// Remote magpie told its owner is that computer's.
func TestToldDaysAreNotToldOn(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	_, secrets := newCaller(t, "Friend")
	now := time.Now()
	usage.Append(usage.Record{Time: now, Agent: "claude", Provider: "plan", Model: "made-here", Input: 30, Status: 200})
	h := lanGuard(New().Handler())
	paths := []string{"/v1/magpie/usage", "/v1/magpie/usage/requests", "/v1/magpie/usage/requests?computer=others", "/v1/magpie/usage/requests?computer=bbbb0000bbbb0000"}
	read := func(path, secret string) (string, map[string]any) {
		t.Helper()
		w := adminCall(h, "GET", path, "192.0.2.7:50000", "", secret, nil)
		var m map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &m) != nil {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String(), m
	}
	total := map[string]any{}
	for _, p := range paths {
		_, m := read(p, secrets[0])
		total[p] = m["total"]
	}
	_, feed := read("/v1/magpie/usage/requests?cursor=start", secrets[0])
	day := now.Format(time.DateOnly)
	a := usage.RemoteAnswer{Computer: "bbbb0000bbbb0000", Name: "Studio", From: day, To: day, Days: []usage.RemoteDay{{Day: day, Calls: []usage.RemoteCall{{Time: now, Agent: "claude", Provider: "there", Model: "made-there", Input: 7, Status: 200}}}}}
	if _, err := usage.KeepRemote("studio", "", day, a, now); err != nil {
		t.Fatal(err)
	}
	if n := usage.QueryPage(usage.All, usage.Filter{}, 0, 10).Total; n != 2 {
		t.Fatalf("the owner sees %d calls, want 2", n)
	}
	for _, p := range append(paths, "/v1/magpie/usage/requests?cursor=start") {
		body, m := read(p, secrets[0])
		for _, no := range []string{"made-there", "bbbb0000bbbb0000", "Studio", `"there"`} {
			if strings.Contains(body, no) {
				t.Errorf("%s tells a key %q: %s", p, no, body)
			}
		}
		if want, was := total[p]; was && m["total"] != want {
			t.Errorf("%s: %v calls, was %v", p, m["total"], want)
		}
		if rows, _ := m["rows"].([]any); strings.HasSuffix(p, "start") && len(rows) != len(feed["rows"].([]any)) {
			t.Errorf("the feed has %d rows, had %v", len(rows), feed["rows"])
		}
	}
}

// A log whose calls of the days asked for can't be read here is said to be
// that: a day answered without its calls would be kept there as one with
// none. A part broken before those days holds nothing back.
func TestUsageDaysOfAnUnreadLog(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	keys, secrets := newCaller(t, "Air")
	if _, err := access.Update("usage-key", access.Change{Key: keys[0].ID, Usage: true}); err != nil {
		t.Fatal(err)
	}
	usage.Append(usage.Record{Time: time.Now(), Agent: "claude", Provider: "plan", Model: "m1", Input: 30, Status: 200})
	part := filepath.Join(filepath.Dir(usage.Path()), "usage-archive", "usage-000001.jsonl.gz")
	if err := os.MkdirAll(filepath.Dir(part), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(part, []byte("not gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	ask := func() *httptest.ResponseRecorder {
		return adminCall(h, "GET", provider.RemoteUsagePath, "192.0.2.7:50000", "", secrets[0], nil)
	}
	if w := ask(); w.Code != 503 || strings.Contains(w.Body.String(), `"days"`) || strings.Contains(w.Body.String(), "usage-000001") {
		t.Errorf("unread: %d %s", w.Code, w.Body)
	}
	// broken before the days asked for began, it has none of their calls
	old := time.Now().AddDate(0, 0, -60)
	if err := os.Chtimes(part, old, old); err != nil {
		t.Fatal(err)
	}
	if w := ask(); w.Code != 200 || !strings.Contains(w.Body.String(), `"in":30`) {
		t.Errorf("broken long ago: %d %s", w.Code, w.Body)
	}
}
