package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// codexFingerprintRelay serves Codex alone, as sub2api's codex_cli_only
// does with every engine-fingerprint signal ticked: an official
// User-Agent and originator, an x-codex- header, the session and thread
// headers, and client_metadata's window and installation in the body
// ("This account only allows Codex official clients"). It keeps each
// request it was sent.
type codexFingerprintRelay struct {
	mu   sync.Mutex
	seen []codexRelayed
}

type codexRelayed struct {
	head http.Header
	body map[string]json.RawMessage
	ok   bool
}

func (f *codexFingerprintRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var body map[string]json.RawMessage
	json.Unmarshal(b, &body)
	var meta map[string]string
	json.Unmarshal(body["client_metadata"], &meta)
	xcodex := false
	for k := range r.Header {
		xcodex = xcodex || strings.HasPrefix(strings.ToLower(k), "x-codex-")
	}
	ok := regexp.MustCompile(`^codex_(cli_rs|exec|vscode)/\d+\.\d+\.\d+`).MatchString(r.Header.Get("User-Agent")) &&
		strings.HasPrefix(r.Header.Get("Originator"), "codex_") && xcodex &&
		r.Header.Get("Session-Id") != "" && r.Header.Get("Thread-Id") != "" &&
		meta["x-codex-window-id"] != "" && meta["x-codex-installation-id"] != ""
	f.mu.Lock()
	f.seen = append(f.seen, codexRelayed{r.Header.Clone(), body, ok})
	f.mu.Unlock()
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(403)
		io.WriteString(w, `{"error":{"message":"This account only allows Codex official clients","type":"forbidden"}}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hi\"}\n\n"+
		"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"r\",\"status\":\"completed\",\"output\":[],\"usage\":{\"input_tokens\":3,\"output_tokens\":1,\"total_tokens\":4}}}\n\n")
}

func (f *codexFingerprintRelay) last() codexRelayed {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.seen[len(f.seen)-1]
}

// A test asked as Codex goes to a relay that serves Codex alone as the
// gateway relays Codex's own request there: every header the gateway let
// go on, the session's, thread's, window's and turn's among them, and
// client_metadata, each id of the conversation made anew and the same
// wherever it is named, the installation's kept. Before, its headers were
// those the same on every request alone, its body had no client_metadata,
// and the relay that served Codex through magpie turned the test away
// with 403 (char1es_lu on X).
func TestTestAsCodexAsTheGatewayRelaysCodex(t *testing.T) {
	fresh(t)
	f := &codexFingerprintRelay{}
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: []string{"gpt-5.5"},
		Responses: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	test := func() provider.Result {
		t.Helper()
		return p.TestModels(provider.TestAs(context.Background(), provider.ClientCodex), []string{"gpt-5.5"})[0]
	}

	// before Codex has come through: a conversation of the test's own
	if r := test(); !r.OK {
		t.Fatalf("as Codex before it came: %+v\n%v", r, f.last().head)
	}
	first := f.last()

	// Codex itself, through magpie
	h, body, _ := codexFixture(t)
	body["model"] = json.RawMessage(`"relay/gpt-5.5"`)
	b, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(string(b)))
	for k, v := range h {
		req.Header[k] = v
	}
	req.Header.Set("Authorization", "Bearer "+Token)
	New().Handler().ServeHTTP(rec, req)
	codex := f.last()
	if rec.Code != 200 || !codex.ok {
		t.Fatalf("Codex through magpie: %d %s\n%v", rec.Code, rec.Body.String(), codex.head)
	}

	r := test()
	asked := f.last()
	if !r.OK {
		t.Fatalf("as Codex after it came: %+v\n%v", r, asked.head)
	}
	for k, vs := range codex.head {
		switch k {
		case "Content-Length", "Accept-Encoding":
			continue
		}
		got := asked.head.Values(k)
		if len(got) == 0 {
			t.Errorf("%s went with Codex's request, not the test's", k)
			continue
		}
		switch k {
		case "Session-Id", "Thread-Id", "X-Client-Request-Id", "X-Codex-Window-Id", "X-Codex-Turn-Metadata":
			if slices.Equal(got, vs) {
				t.Errorf("%s is Codex's conversation's: %q", k, got)
			}
		default:
			if !slices.Equal(got, vs) {
				t.Errorf("%s: %q, Codex's %q", k, got, vs)
			}
		}
	}
	var codexMeta, meta map[string]string
	json.Unmarshal(codex.body["client_metadata"], &codexMeta)
	json.Unmarshal(asked.body["client_metadata"], &meta)
	for k := range codexMeta {
		if meta[k] == "" {
			t.Errorf("client_metadata.%s went with Codex's request, not the test's: %v", k, meta)
		}
	}
	sid := asked.head.Get("Session-Id")
	var turn map[string]any
	json.Unmarshal([]byte(asked.head.Get("X-Codex-Turn-Metadata")), &turn)
	var key string
	json.Unmarshal(asked.body["prompt_cache_key"], &key)
	if sid == "" || asked.head.Get("Thread-Id") != sid || asked.head.Get("X-Codex-Window-Id") != sid+":0" ||
		meta["session_id"] != sid || meta["x-codex-window-id"] != sid+":0" || turn["session_id"] != sid || key != sid {
		t.Errorf("the test's session isn't one: %s\n%v\n%v\n%v", sid, asked.head, meta, turn)
	}
	if meta["turn_id"] == "" || meta["turn_id"] != turn["turn_id"] || meta["turn_id"] == codexMeta["turn_id"] {
		t.Errorf("the test's turn: %v, Codex's %v", meta, codexMeta)
	}
	if meta["x-codex-installation-id"] != codexMeta["x-codex-installation-id"] || turn["installation_id"] != codexMeta["x-codex-installation-id"] {
		t.Errorf("the installation: %v, Codex's %v", meta, codexMeta)
	}
	if meta["x-codex-turn-metadata"] != asked.head.Get("X-Codex-Turn-Metadata") {
		t.Errorf("client_metadata's turn metadata is not the header's:\n%s\n%s", meta["x-codex-turn-metadata"], asked.head.Get("X-Codex-Turn-Metadata"))
	}
	// a second test is a conversation of its own
	if r := test(); !r.OK || f.last().head.Get("Session-Id") == sid || first.head.Get("Session-Id") == sid {
		t.Errorf("a second test: %+v, session %q", r, f.last().head.Get("Session-Id"))
	}
	// only what is the same on each of Codex's requests is never made up
	var store bool
	if json.Unmarshal(asked.body["store"], &store) != nil || store || string(asked.body["stream"]) != "true" {
		t.Errorf("body: %v", asked.body)
	}
}
