package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// T3 Code runs Codex under its own name ("T3 Code": its clientInfo, and
// CODEX_INTERNAL_ORIGINATOR_OVERRIDE for `codex exec`), so its Codex turns
// were counted under T3 Code in Routing and Usage, while the OpenCode and
// Pi it runs were counted as themselves (eerttreeeert on X: "t3 code选择
// codex的模型的时候运行路由和用量都会将其计入t3 code"). They are Codex's.
// The headers are the ones codex-cli 0.172.0 sent to a capturing server
// as T3 runs it: `codex app-server` initialized with T3's clientInfo
// ("T3 Code", 0.0.24), and `codex exec` with T3's originator override. The Claude Code T3 runs
// (Anthropic's Agent SDK) stays Claude Code's, and the T3 name without
// Codex's turn headers stays T3 Code's.
func TestT3CodeCodexIsCodex(t *testing.T) {
	setHome(t, t.TempDir())
	f := &fake{t: t, reply: sse(
		`data: {"type":"response.created","response":{"id":"r1","model":"m1"}}`,
		`data: {"type":"response.completed","response":{"id":"r1","output":[],"usage":{"input_tokens":5,"output_tokens":2}}}`)}
	setup(t, provider.Responses, f)
	const (
		exec      = "T3 Code/0.172.0 (Mac OS 26.2.0; arm64) ghostty (codex_exec; 0.172.0)"
		appServer = "T3 Code/0.172.0 (Mac OS 26.2.0; arm64) ghostty (T3 Code; 0.0.24)"
		sdk       = "claude-cli/2.1.300 (external, sdk-ts)"
	)
	turn := map[string]string{
		"X-Codex-Window-Id":     "01a23189-3181-7c10-a5ed-0077f5ada75d:0",
		"X-Codex-Turn-Metadata": `{"session_id":"01a23189-3181-7c10-a5ed-0077f5ada75d","thread_id":"01a23189-3181-7c10-a5ed-0077f5ada75d","turn_id":"01a23189-31e9-7402-89f2-cb0ee6cf5f1f","window_id":"01a23189-3181-7c10-a5ed-0077f5ada75d:0","request_kind":"turn","turn_trigger":"exec","model":"m1"}`,
	}
	for i, c := range []struct {
		name, ua, originator string
		codexTurn            bool
		want                 string
	}{
		{"t3's codex app-server", appServer, "T3 Code", true, "codex"},
		{"t3's codex exec", exec, "T3 Code", true, "codex"},
		{"originator only", "", "T3 Code", true, "codex"},
		{"t3's claude code", sdk, "", false, usage.AgentOf(sdk)},
		{"the name without codex's turn", appServer, "", false, usage.AgentOf(appServer)},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"fake/m1","stream":true,"input":"hi"}`))
		req.Header.Set("Authorization", "Bearer "+Token)
		req.Header.Set("User-Agent", c.ua)
		if c.originator != "" {
			req.Header.Set("Originator", c.originator)
		}
		if c.codexTurn {
			for k, v := range turn {
				req.Header.Set(k, v)
			}
		}
		s := New()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", c.name, rec.Code, rec.Body.String())
		}
		route, err := json.Marshal(lastRoute(s))
		if err != nil {
			t.Fatal(err)
		}
		var source struct{ Agent, AgentHost string }
		if err := json.Unmarshal(route, &source); err != nil {
			t.Fatal(err)
		}
		wantHost := ""
		if c.codexTurn {
			wantHost = "t3code"
		}
		if source.Agent != c.want || source.AgentHost != wantHost {
			t.Errorf("%s: route agent %q, host %q; want %q, %q", c.name, source.Agent, source.AgentHost, c.want, wantHost)
		}
		var got []usage.Record
		for range 100 {
			if got = usage.Load(time.Time{}); len(got) > i {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if len(got) <= i || got[i].Agent != c.want {
			var agent string
			if len(got) > i {
				agent = got[i].Agent
			}
			t.Fatalf("%s: recorded as %q, want %q", c.name, agent, c.want)
		}
	}
	if a := usage.AgentOf(appServer); a == "codex" {
		t.Fatalf("T3 Code's name alone reads as %q: the test can't tell the cases apart", a)
	}
}
