package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// The page's list of every agent's sessions (eachg0 on X) is searched as one
// agent's is: sessions/search?agent=* finds what was said in each agent's
// own files and in what magpie recorded of those only its gateway saw, and
// says whose each hit is. What the gateway recorded of a session its agent
// keeps too is not searched: the row shows the agent's file.
func TestSessionsSearchEveryAgent(t *testing.T) {
	h := sandboxHome(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(h, ".claude"))
	t.Setenv("CODEX_HOME", filepath.Join(h, ".codex"))
	now := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now, now); err != nil {
			t.Fatal(err)
		}
	}
	ts := now.Format(time.RFC3339)
	const cl, cx = "11111111-1111-2222-3333-444444444444", "01a1e000-0000-7000-8000-000000000001"
	write(filepath.Join(h, ".claude", "projects", "-work-db", cl+".jsonl"), fmt.Sprintf(`{"type":"user","uuid":"u1","sessionId":%[1]q,"timestamp":%[2]q,"cwd":"/work/db","message":{"role":"user","content":"size the connection pool"}}
{"type":"assistant","uuid":"a1","parentUuid":"u1","sessionId":%[1]q,"timestamp":%[2]q,"cwd":"/work/db","requestId":"r1","message":{"id":"m1","role":"assistant","model":"claude-sonnet-5","content":[{"type":"text","text":"ten is enough"}],"usage":{"input_tokens":10,"output_tokens":5}}}
`, cl, ts))
	write(filepath.Join(h, ".codex", "sessions", now.Format("2006/01/02"), "rollout-"+now.Format("2006-01-02T15-04-05")+"-"+cx+".jsonl"), fmt.Sprintf(`{"timestamp":%[1]q,"type":"session_meta","payload":{"id":%[2]q,"session_id":%[2]q,"source":"cli","cwd":"/work/app"}}
{"timestamp":%[1]q,"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"the Connection pool ran dry"}]}}
`, ts, cx))
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	mux := http.NewServeMux()
	sessionRoutes(mux, folderOnly{})
	sessionManageRoutes(mux, folderOnly{})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/sessions/recording", strings.NewReader(`{"on":true}`)))
	if w.Code != 200 {
		t.Fatalf("consent: %d %s", w.Code, w.Body)
	}
	for _, g := range [][3]string{{"pi", "ses_1", "a connection pool per tenant"}, {"claude", cl, "a connection pool of moonstone"}} {
		usage.Append(usage.Record{Time: now, Agent: g[0], Session: g[1], Provider: "fake", Model: "m", Status: 200})
		if err := sessions.SaveGatewayTurn(sessions.GatewayTurn{Agent: g[0], Session: g[1], Time: now,
			Input:  []sessions.Part{{Role: "user", Kind: "text", Text: g[2]}},
			Output: []sessions.Part{{Role: "assistant", Kind: "text", Text: "Done."}}}); err != nil {
			t.Fatal(err)
		}
	}
	search := func(q string) []string {
		t.Helper()
		// asked again while the index is still being made, as the page does
		for deadline := time.Now().Add(time.Minute); ; time.Sleep(50 * time.Millisecond) {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/sessions/search?agent=*&q="+q, nil))
			var out searchJSON
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
				t.Fatalf("search %q: %d %s", q, w.Code, w.Body)
			}
			if (out.Listing || out.Indexed < out.Listed || out.Listed == 0) && time.Now().Before(deadline) {
				continue
			}
			if out.Listed != 2 || out.Total != 3 || out.Searched != 3 || out.Cut || out.Unread {
				t.Fatalf("search %q: %+v", q, out)
			}
			var hits []string
			for _, h := range out.Hits {
				hits = append(hits, h.Agent+" "+h.ID)
			}
			slices.Sort(hits)
			return hits
		}
	}
	usage.ForgetGatewaySessions()
	if got, want := search("connection+pool"), []string{"claude " + cl, "codex " + cx, "pi ses_1"}; !slices.Equal(got, want) {
		t.Fatalf("every agent's: %v, want %v", got, want)
	}
	if got := search("tenant"); !slices.Equal(got, []string{"pi ses_1"}) {
		t.Fatalf("what the gateway recorded: %v", got)
	}
	if got := search("moonstone"); len(got) != 0 {
		t.Fatalf("the gateway's record of a session Claude Code keeps: %v", got)
	}
	// a search, of every agent or one, and a delete find the gateway's
	// sessions without building, and then keeping, every one's days and costs
	for _, r := range []struct{ method, path, body, want string }{
		{"GET", "/api/sessions/search?agent=pi&q=tenant", "", "ses_1"},
		{"POST", "/api/sessions/delete", `{"agent":"pi","ids":["ses_1"]}`, "ses_1"},
		{"GET", "/api/sessions/search?agent=*&q=tenant", "", `"total":2`},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(r.method, r.path, strings.NewReader(r.body)))
		if w.Code != 200 || !strings.Contains(w.Body.String(), r.want) {
			t.Fatalf("%s: %d %s", r.path, w.Code, w.Body)
		}
	}
	if usage.GatewaySessionsKept() {
		t.Fatal("searching built the gateway sessions' projection and kept it")
	}
}
