package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// A request one magpie passes on to another computer's (a Remote magpie
// provider) is recorded there as the agent's that made it, by the computer
// it came through, not as "magpie"'s (Jorben on Discord). The names go in
// headers of magpie's own, which a vendor never sees, and which a request
// that isn't magpie's can't use to pass itself off as another agent.
func TestRemoteMagpieAgent(t *testing.T) {
	var mu sync.Mutex
	var leaked []string // magpie's own headers as the vendor saw them
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		for k := range r.Header {
			if strings.HasPrefix(strings.ToLower(k), "x-magpie-") {
				leaked = append(leaked, k)
			}
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","model":"m1","usage":{"input_tokens":7}}}`,
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello"}}`,
			`data: {"type":"content_block_stop","index":0}`,
			`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}`,
			`data: {"type":"message_stop"}`))
	}))
	t.Cleanup(up.Close)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Anthropic: up.URL}); err != nil {
		t.Fatal(err)
	}
	remote := httptest.NewServer(New().Handler())
	t.Cleanup(remote.Close)
	id, err := provider.Add(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Chat: strings.TrimPrefix(remote.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	office, _ := provider.Find(id)
	if _, err := office.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}

	// the record the remote magpie (the one that asked the vendor) kept of
	// the request this one passed on
	there := func(n int) usage.Record {
		t.Helper()
		for range 100 {
			var rs []usage.Record
			for _, r := range usage.Load(time.Time{}) {
				if r.Provider == "fake" {
					rs = append(rs, r)
				}
			}
			if len(rs) >= n {
				return rs[n-1]
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("no record %d of the remote's", n)
		return usage.Record{}
	}
	send := func(path, body string, h map[string]string) {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		for k, v := range h {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "hello") {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}

	// an agent known by its token, on Chat; one known by its User-Agent,
	// on Messages; each a request this magpie passes on
	send("/v1/chat/completions", `{"model":"office/fake/m1","messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"Authorization": "Bearer " + TokenFor("alma")})
	if r := there(1); r.Agent != "alma" || r.Via == "" {
		t.Errorf("remote recorded the token's agent as %q via %q; want alma, via this computer", r.Agent, r.Via)
	}
	send("/v1/messages", `{"model":"office/fake/m1","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"User-Agent": "opencode/1.2.3"})
	if r := there(2); r.Agent != "opencode" || r.Via == "" {
		t.Errorf("remote recorded the User-Agent's agent as %q via %q; want opencode", r.Agent, r.Via)
	}
	// this computer's own record of it is the agent's, not passed on
	for _, r := range usage.Load(time.Time{}) {
		if r.Provider == "office" && r.Via != "" {
			t.Errorf("the request was made here, not passed on: %+v", r)
		}
	}

	// a request that isn't a magpie's names no one but itself (including ViaIDHeader)
	send("/v1/chat/completions", `{"model":"fake/m1","messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"User-Agent": "curl/8.0", AgentHeader: "codex", ViaHeader: "elsewhere", ViaIDHeader: "abcdef1234567890"})
	if r := there(3); r.Agent != "curl" || r.Via != "" {
		t.Errorf("a client's own %s was taken: %q via %q", AgentHeader, r.Agent, r.Via)
	}
	if x := usage.ExtraLookup()(usage.Row{Record: there(3)}); x.ViaID != "" {
		t.Errorf("a client's own %s was taken: %q", ViaIDHeader, x.ViaID)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(leaked) > 0 {
		t.Errorf("the vendor was sent magpie's headers: %v", leaked)
	}
}

// A record kept for an agent on another computer, passed on by its magpie,
// says nothing of whether this computer's agent of the name reached magpie.
func TestLastSeenNotVia(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	usage.Append(usage.Record{Agent: "remote-only-agent", Provider: "fake", Via: "office", Status: 200})
	if !usage.LastSeen("remote-only-agent").IsZero() {
		t.Error("an agent on another computer counted as this one's")
	}
}

// #10790: a real Remote magpie pair forwards X-Magpie-Via-ID even when
// hostName() is empty (so Via falls back to the caller's IP address) and
// the sender's display name contains spaces; once the sender's shared day is
// kept, the serving magpie deduplicates its IP-Via row without leaking
// X-Magpie-Via-ID to the vendor.
func TestRemoteMagpieViaIDAndIPFallback(t *testing.T) {
	var mu sync.Mutex
	var leaked []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		for k := range r.Header {
			if strings.HasPrefix(strings.ToLower(k), "x-magpie-") {
				leaked = append(leaked, k)
			}
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","model":"m1","usage":{"input_tokens":11}}}`,
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
			`data: {"type":"content_block_stop","index":0}`,
			`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`,
			`data: {"type":"message_stop"}`))
	}))
	t.Cleanup(up.Close)

	// Force hostName() == "" and give this computer a hand-set name with a space
	// so X-Magpie-Via is omitted and the remote falls back to caller IP.
	oldHost := hostName
	hostName = func() string { return "" }
	t.Cleanup(func() { hostName = oldHost })

	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}, Anthropic: up.URL}); err != nil {
		t.Fatal(err)
	}
	// Pre-write a custom computer name with a space; Computer() assigns a stable id.
	compID := "a1b2c3d4e5f60708"
	if err := writeComputerFile(t, compID, "Work Mac"); err != nil {
		t.Fatal(err)
	}
	remote := httptest.NewServer(New().Handler())
	t.Cleanup(remote.Close)
	id, err := provider.Add(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Chat: strings.TrimPrefix(remote.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	office, _ := provider.Find(id)
	if _, err := office.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"office/fake/m1","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer "+TokenFor("alma"))
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "ok") {
		t.Fatalf("forwarded request failed: %d %s", rec.Code, rec.Body.String())
	}

	var served usage.Record
	for range 100 {
		for _, r := range usage.Load(time.Time{}) {
			if r.Provider == "fake" {
				served = r
				break
			}
		}
		if served.Provider == "fake" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if served.Provider != "fake" {
		t.Fatal("remote magpie did not record forwarded call")
	}
	if served.Via != "127.0.0.1" && served.Via != "::1" {
		t.Fatalf("expected IP fallback Via when hostName is empty and Name has spaces, got %q", served.Via)
	}
	if got := usage.ExtraLookup()(usage.Row{Record: served}).ViaID; got != compID {
		t.Fatalf("remote Extra.ViaID = %q, want %q", got, compID)
	}
	// Now switch this computer's id to the serving computer's id and bring in
	// the sender's shared day: QueryPage must drop the IP-Via duplicate row
	// (provider="fake") and count only the sender's synced row.
	if err := writeComputerFile(t, "f0e1d2c3b4a59687", "Serving Box"); err != nil {
		t.Fatal(err)
	}
	if err := usage.KeepShared(usage.SharedDay{
		Computer: compID,
		Name:     "Work Mac",
		Day:      served.Time.Local().Format(time.DateOnly),
		Calls: []usage.SharedCall{{Record: usage.Record{
			Time: served.Time.Add(-time.Second), Agent: "alma", Provider: "office", Model: "fake/m1", Input: 11, Output: 5, Status: 200,
		}}},
	}); err != nil {
		t.Fatal(err)
	}
	page := usage.QueryPage(usage.All, usage.Filter{}, 0, 100)
	for _, row := range page.Rows {
		if row.Provider == "fake" && row.Via != "" {
			t.Fatalf("serving magpie's IP-Via row was not deduplicated after KeepShared: %+v", row)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(leaked) > 0 {
		t.Fatalf("vendor saw magpie headers: %v", leaked)
	}
}

func writeComputerFile(t *testing.T, id, name string) error {
	t.Helper()
	p := filepath.Join(filepath.Dir(provider.Path()), "usage-computer.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(map[string]string{"id": id, "name": name})
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}
