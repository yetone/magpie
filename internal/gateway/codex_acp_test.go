package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// What the official ACP adapter, @agentclientprotocol/codex-acp 2.12.1,
// makes Codex send: it initializes `codex app-server` with its package
// name as clientInfo.name (dist/index.js defaultClientInfo), which Codex
// takes for its originator and the head and tail of its User-Agent
// (codex-rs default_client.rs get_codex_user_agent). GokoShiki on Discord.
const codexACPUA = "@agentclientprotocol/codex-acp/0.172.0 (Mac OS 26.2.0; arm64) unknown (@agentclientprotocol/codex-acp; 2.12.1)"

const codexACPOriginator = "@agentclientprotocol/codex-acp"

// codexACPTurn is the headers a turn of Codex under the official adapter
// comes to magpie with.
func codexACPTurn() http.Header {
	return http.Header{
		"User-Agent":            {codexACPUA},
		"Originator":            {codexACPOriginator},
		"Version":               {"0.172.0"},
		"Session_id":            {"ses-acp"},
		"X-Client-Request-Id":   {"ses-acp"},
		"X-Codex-Window-Id":     {"ses-acp:0"},
		"X-Codex-Turn-Metadata": {`{"session_id":"ses-acp","turn_id":"t1"}`},
		"X-Openai-Subagent":     {"review"},
		"Authorization":         {"Bearer " + Token},
	}
}

func TestCodexACPIsCodex(t *testing.T) {
	for _, h := range []http.Header{
		{"User-Agent": {codexACPUA}},
		{"Originator": {codexACPOriginator}},
	} {
		if !fromCodex(h) {
			t.Errorf("fromCodex(%v) = false", h)
		}
	}
	agent := func(h http.Header) string {
		req := httptest.NewRequest("POST", "/v1/responses", nil)
		for k, v := range h {
			req.Header[k] = v
		}
		return agentOf(req)
	}
	if got := agent(codexACPTurn()); got != "codex" {
		t.Errorf("agentOf = %q, want codex", got)
	}
	// another magpie passing the adapter's originator on is still asked
	// as magpie, as it was for Codex CLI's
	if got := agent(http.Header{"User-Agent": {magpieUA()}, "Originator": {codexACPOriginator}}); got != "magpie" {
		t.Errorf("another magpie's: agentOf = %q, want magpie", got)
	}
	// another package of the same scope is not Codex
	other := http.Header{"User-Agent": {"@agentclientprotocol/other-acp/1.0.0"}}
	if fromCodex(other) {
		t.Errorf("fromCodex(%v) = true", other)
	}
}

// The reporter's chain: codex-acp → this magpie → a Remote Magpie. Codex's
// own headers go on to the other magpie, as they do from Codex CLI, and the
// agent is named Codex there; the key never goes.
func TestCodexACPHeadersReachRemoteMagpie(t *testing.T) {
	f := &fake{t: t, ctype: "application/json", reply: `{"id":"r","object":"response","status":"completed","output":[]}`}
	fresh(t)
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: "sk-office", Responses: up.URL, Models: []string{"vendor/m"}}); err != nil {
		t.Fatal(err)
	}
	send := func(h http.Header) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"office/vendor/m","input":"hi","stream":false}`))
		for k, v := range h {
			req.Header[k] = v
		}
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || f.calls == 0 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
	}

	in := codexACPTurn()
	send(in)
	for _, k := range []string{"Originator", "Version", "Session_id", "X-Client-Request-Id", "X-Codex-Window-Id", "X-Codex-Turn-Metadata", "X-Openai-Subagent"} {
		if got := f.head.Get(k); got != in.Get(k) {
			t.Errorf("codex-acp: %s: got %q, want %q", k, got, in.Get(k))
		}
	}
	if got := f.head.Get(AgentHeader); got != "codex" {
		t.Errorf("codex-acp: agent %q, want codex", got)
	}
	if got := f.head.Get(ClientUAHeader); got != codexACPUA {
		t.Errorf("codex-acp: agent's User-Agent %q", got)
	}
	if a := f.head.Get("Authorization"); a != "Bearer sk-office" {
		t.Errorf("codex-acp: auth %q", a)
	}

	// Codex run by an app under the app's own name (an ACP client's
	// clientInfo, LobeHub's): named for the app, but its turn's headers
	// go on, as they would had it asked the other magpie itself
	hosted := codexACPTurn()
	hosted.Set("User-Agent", "lobehub-desktop/0.169.0 (Mac OS 26.2.0; arm64) unknown (lobehub-desktop; 2.1.0)")
	hosted.Set("Originator", "lobehub-desktop")
	send(hosted)
	for _, k := range []string{"Session_id", "X-Codex-Window-Id", "X-Codex-Turn-Metadata", "X-Openai-Subagent"} {
		if got := f.head.Get(k); got != hosted.Get(k) {
			t.Errorf("hosted: %s: got %q, want %q", k, got, hosted.Get(k))
		}
	}
	if a := f.head.Get("Authorization"); a != "Bearer sk-office" {
		t.Errorf("hosted: auth %q", a)
	}

	// another agent's x-openai- header, with no turn of Codex's, doesn't
	send(http.Header{"User-Agent": {"opencode/1.0"}, "X-Openai-Subagent": {"review"}, "Version": {"9"}})
	if f.head.Get("X-Openai-Subagent") != "" || f.head.Get("Version") != "" {
		t.Errorf("other agent: %v", f.head)
	}
}

// A key+URL relay that serves only Codex gets the adapter's turn as Codex
// sent it, as it does Codex CLI's (TestCodexHeadersReachKeyedRelay).
func TestCodexACPHeadersReachKeyedRelay(t *testing.T) {
	f := &fake{t: t, ctype: "application/json", reply: `{"id":"r","object":"response","status":"completed","output":[]}`}
	setup(t, provider.Responses, f)
	in := codexACPTurn()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"fake/m1","input":"hi","stream":false}`))
	for k, v := range in {
		req.Header[k] = v
	}
	New().Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || f.calls == 0 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	for _, k := range []string{"User-Agent", "Originator", "Version", "X-Codex-Window-Id", "X-Codex-Turn-Metadata"} {
		if got := f.head.Get(k); got != in.Get(k) {
			t.Errorf("%s: got %q, want %q", k, got, in.Get(k))
		}
	}
}
