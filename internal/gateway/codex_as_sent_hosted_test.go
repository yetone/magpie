package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// orcaCodexHeaders are the headers Codex puts on every Responses turn
// when an app (Orca) runs it under the app's own name.
func orcaCodexHeaders(req *http.Request, turn bool) {
	req.Header.Set("User-Agent", "orca_desktop/0.172.0")
	req.Header.Set("Originator", "orca_desktop")
	req.Header.Set(liteHeader, "true")
	if turn {
		req.Header.Set("X-Codex-Window-Id", "test-window")
		req.Header.Set("X-Codex-Turn-Metadata", `{"turn_id":"test"}`)
	}
}

// #10447: a Codex turn an app runs under its own name (Orca) that carries
// Codex's turn headers goes to a codex=as-sent relay as Codex sent it too,
// its Lite header included. The default fitting, and an ordinary Orca
// request without the turn headers, stay as they were.
func TestCodexAsSentHostedByOrca(t *testing.T) {
	f := &fake{t: t, reply: sse(
		`data: {"type":"response.created","response":{"id":"r1","model":"m1"}}`,
		`data: {"type":"response.completed","response":{"id":"r1","output":[],"usage":{"input_tokens":5,"output_tokens":2}}}`)}
	setup(t, provider.Responses, f)
	body := strings.Replace(liteRequest, `"model":"fake/m1",`,
		`"model":"fake/m1","reasoning":{"effort":"xhigh","context":"all_turns"},`, 1)
	ask := func(turn bool) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
		orcaCodexHeaders(req, turn)
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
	}
	converted := func() bool {
		return !strings.Contains(string(f.got), `"additional_tools"`) &&
			!strings.Contains(string(f.got), `"context":"all_turns"`) && f.head.Get(liteHeader) == ""
	}
	ask(true)
	if !converted() {
		t.Fatalf("by default the request isn't fitted as before: %s (headers %v)", f.got, f.head)
	}

	p, err := provider.Find("fake")
	if err != nil {
		t.Fatal(err)
	}
	p.CodexAsSent = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	// an Orca request without Codex's turn headers is no Codex turn
	ask(false)
	if !converted() {
		t.Fatalf("an ordinary Orca request wasn't fitted: %s (headers %v)", f.got, f.head)
	}
	ask(true)
	var sent, got map[string]any
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Fatal(err)
	}
	sent["model"] = "m1"
	if err := json.Unmarshal(f.got, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, sent) {
		t.Fatalf("as sent, the relay got\n%s\nwant Codex's request with model m1", f.got)
	}
	if f.head.Get(liteHeader) == "" || f.head.Get("X-Codex-Turn-Metadata") == "" {
		t.Errorf("Lite and turn headers not sent on: %v", f.head)
	}
}

// #10447 (the reporter's route): the same Orca turn to a Remote Magpie
// provider set codex=as-sent keeps its Lite body and Lite header.
func TestCodexAsSentHostedByOrcaRemoteMagpie(t *testing.T) {
	f := &fake{t: t, reply: sse(
		`data: {"type":"response.created","response":{"id":"r1","model":"m1"}}`,
		`data: {"type":"response.completed","response":{"id":"r1","output":[],"usage":{"input_tokens":5,"output_tokens":2}}}`)}
	fresh(t)
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: "sk-office",
		Responses: up.URL, Models: []string{"auto/m1"}, CodexAsSent: true}); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(liteRequest, `"model":"fake/m1",`,
		`"model":"office/auto/m1","reasoning":{"effort":"xhigh","context":"all_turns"},`, 1)
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
	orcaCodexHeaders(req, true)
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if !strings.Contains(string(f.got), `"additional_tools"`) || !strings.Contains(string(f.got), `"context":"all_turns"`) {
		t.Fatalf("the Lite body wasn't kept: %s", f.got)
	}
	if f.head.Get(liteHeader) == "" {
		t.Fatalf("the Lite header was dropped: %v", f.head)
	}
}
