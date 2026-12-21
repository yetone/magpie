package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// lixiaoshuang15 on X: the one line the user wrote for a model leads its
// description in Claude Desktop's /v1/models, before what magpie says of
// it, and is shown only: another model's row, another agent's list and
// every request Desktop then sends for that model go without it.
func TestClaudeDesktopModelNote(t *testing.T) {
	fresh(t)
	up := &bodies{}
	srv := httptest.NewServer(up.vendor(provider.Anthropic))
	t.Cleanup(srv.Close)
	p := provider.Provider{ID: "fake", Name: "Fake", Key: "sk-upstream-0123456789", Anthropic: srv.URL, Models: []string{"claude-opus-5-5", "sol", "luna"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelEfforts("fake/claude-opus-5-5", []string{"low", "medium", "high", "max"}); err != nil {
		t.Fatal(err)
	}
	// the provider said after the name, so the opus row's description
	// has magpie's part too
	if err := provider.SetSuffixMode(provider.SuffixOn); err != nil {
		t.Fatal(err)
	}
	const note = "For long refactors"
	for ref, text := range map[string]string{"fake/sol": "  For long\n  refactors ", "fake/claude-opus-5-5": note} {
		if err := provider.SetModelNote(ref, text); err != nil {
			t.Fatal(err)
		}
	}
	if got := provider.ModelNote("fake", "sol"); got != note {
		t.Fatalf("sol's note kept as %q, want it on one line, %q", got, note)
	}

	list := func(key string) (map[string]desktopRow, string) {
		t.Helper()
		req := httptest.NewRequest("GET", "/v1/models?limit=1000", nil)
		if key != "" {
			req.Header.Set("x-api-key", key)
		}
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("/v1/models: %d %s", rec.Code, rec.Body)
		}
		var out struct {
			Data []struct {
				desktopRow
				OwnedBy string `json:"owned_by"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		got := map[string]desktopRow{}
		for _, d := range out.Data {
			if d.OwnedBy == "fake" {
				got[d.DisplayName] = d.desktopRow
			}
		}
		return got, rec.Body.String()
	}
	rows, _ := list(TokenFor("claude-desktop"))
	var sol, opus, luna desktopRow
	for name, r := range rows {
		switch {
		case strings.Contains(strings.ToLower(name), "opus"):
			opus = r
		case strings.HasPrefix(strings.ToLower(name), "sol"):
			sol = r
		case strings.HasPrefix(strings.ToLower(name), "luna"):
			luna = r
		}
	}
	if sol.ID == "" || opus.ID == "" || luna.ID == "" {
		t.Fatalf("Desktop is not shown every model of fake: %+v", rows)
	}
	if sol.Description != note {
		t.Errorf("sol described %q, want its note %q", sol.Description, note)
	}
	if want := note + " · Fake"; opus.Description != want {
		t.Errorf("opus described %q, want its note before the provider, %q", opus.Description, want)
	}
	if luna.Description != "" {
		t.Errorf("luna, with no note, described %q", luna.Description)
	}
	// another agent's list, and one asked with no key, has none
	for _, key := range []string{"", TokenFor("claude-code"), TokenFor("codex")} {
		if _, body := list(key); strings.Contains(body, "refactors") {
			t.Errorf("the list for key %q carries the note:\n%s", key, body)
		}
	}

	// a caller the gateway is shared with (Claude Desktop on another
	// computer, with a gateway key) is told no note, as it isn't a
	// routing group's (notesUntold)
	_, secrets := newCaller(t, "Mem")
	lan := lanServer(t, New())
	req, _ := http.NewRequest("GET", lan.URL+"/v1/models?limit=1000", nil)
	req.Header.Set("Authorization", "Bearer "+secrets[0])
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Claude/1.3109.0 Chrome/140.0.0.0 Electron/38.2.0 Safari/537.36")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	shared, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(shared), `"display_name"`) || !strings.Contains(string(shared), "claude-opus-5-5") {
		t.Fatalf("Desktop's list from the LAN: %d %s", res.StatusCode, shared)
	}
	if strings.Contains(string(shared), "refactors") {
		t.Errorf("Desktop's list from the LAN carries the note:\n%s", shared)
	}

	// what Desktop sends for the model, by the id it was listed under or
	// magpie's, on each API it may use, reaches the vendor without it
	for _, c := range []struct{ path, body string }{
		{"/v1/messages", `{"model":"MODEL","max_tokens":10,"system":"AGENT","messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/messages?beta=true", `{"model":"MODEL","max_tokens":10,"stream":true,"system":[{"type":"text","text":"AGENT"}],"messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/messages/count_tokens", `{"model":"MODEL","system":"AGENT","messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/chat/completions", `{"model":"MODEL","messages":[{"role":"user","content":"hi"}]}`},
	} {
		for _, model := range []string{sol.ID, opus.ID, "fake/sol", "fake/claude-opus-5-5"} {
			before := len(up.seen)
			rec := httptest.NewRecorder()
			r := httptest.NewRequest("POST", c.path, strings.NewReader(strings.Replace(c.body, "MODEL", model, 1)))
			r.Header.Set("x-api-key", TokenFor("claude-desktop"))
			New().Handler().ServeHTTP(rec, r)
			if rec.Code != 200 {
				t.Fatalf("%s %s: %d %s", c.path, model, rec.Code, rec.Body)
			}
			up.mu.Lock()
			sent := append([]string(nil), up.seen[before:]...)
			up.mu.Unlock()
			if len(sent) == 0 {
				t.Fatalf("%s %s: the vendor was sent nothing", c.path, model)
			}
			for _, b := range sent {
				if strings.Contains(b, "refactors") || strings.Contains(rec.Body.String(), "refactors") {
					t.Errorf("%s %s: the note went with the request:\n%s", c.path, model, b)
				}
			}
		}
	}

	// taken away, the row says magpie's part alone
	if err := provider.SetModelNote("fake/claude-opus-5-5", ""); err != nil {
		t.Fatal(err)
	}
	rows, _ = list(TokenFor("claude-desktop"))
	for _, r := range rows {
		if r.ID == opus.ID && r.Description != "Fake" {
			t.Errorf("opus with its note taken away described %q, want %q", r.Description, "Fake")
		}
	}
}

// A note is one line within its bound, for a model the provider serves.
func TestModelNoteKeptAsALine(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Anthropic: "http://127.0.0.1:9", Models: []string{"sol"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelNote("fake/nope", "x"); err == nil {
		t.Error("a note was kept for a model fake doesn't serve")
	}
	if err := provider.SetModelNote("fake/sol", strings.Repeat("长", 161)); err == nil {
		t.Error("a note of 161 characters was kept")
	}
	if err := provider.SetModelNote("fake/sol", strings.Repeat("长", 160)); err != nil {
		t.Errorf("a note of 160 characters: %v", err)
	}
	if err := provider.SetModelNote("fake/sol", " \n\t"); err != nil {
		t.Fatal(err)
	}
	if got := provider.ModelNote("fake", "sol"); got != "" {
		t.Errorf("a blank note left %q", got)
	}
}
