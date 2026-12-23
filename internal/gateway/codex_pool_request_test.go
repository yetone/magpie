package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// poolHeard is what the stand-in ChatGPT backend got: each turn's
// headers and its body, decoded.
type poolHeard struct {
	mu     sync.Mutex
	header []http.Header
	body   [][]byte
	// refuses is a model the upstream says it doesn't serve
	refuses string
}

func (h *poolHeard) forget() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.header, h.body = nil, nil
}

func (h *poolHeard) last(t *testing.T) (http.Header, []byte) {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.body) == 0 {
		t.Fatal("the backend was never asked")
	}
	return h.header[len(h.header)-1], h.body[len(h.body)-1]
}

// heardBackend stands in for the ChatGPT backend: it keeps every turn and
// answers with reply's headers set.
func heardBackend(t *testing.T, reply http.Header) *poolHeard {
	t.Helper()
	heard, url := heardUpstream(t, reply)
	was := provider.CodexBase
	provider.CodexBase = url + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	return heard
}

// heardUpstream is a Responses upstream that keeps every turn it is sent
// and answers "pong", with reply's headers set, at the address it gives.
func heardUpstream(t *testing.T, reply http.Header) (*poolHeard, string) {
	t.Helper()
	heard := &poolHeard{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Header.Get("Content-Encoding") == "zstd" {
			d, _ := zstd.NewReader(nil)
			b, _ = d.DecodeAll(b, nil)
			d.Close()
		}
		if !strings.HasSuffix(r.URL.Path, "/responses") {
			w.WriteHeader(404)
			return
		}
		heard.mu.Lock()
		heard.header = append(heard.header, r.Header.Clone())
		heard.body = append(heard.body, b)
		refuses := heard.refuses
		heard.mu.Unlock()
		if refuses != "" && refuses == modelOf(b) {
			w.WriteHeader(400)
			io.WriteString(w, `{"detail":"The '`+refuses+`' model is not supported when using Codex with a ChatGPT account."}`)
			return
		}
		for k, vs := range reply {
			w.Header()[k] = vs
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"`+modelOf(b)+`"}}`,
			`data: {"type":"response.output_text.delta","delta":"pong"}`,
			`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","role":"assistant","id":"msg_1","status":"completed","content":[{"type":"output_text","text":"pong"}]}}`,
			`data: {"type":"response.completed","response":{"id":"r1","model":"`+modelOf(b)+`","usage":{"input_tokens":7,"output_tokens":1}}}`))
	}))
	t.Cleanup(up.Close)
	return heard, up.URL
}

// codexHistory is a conversation as Codex 0.179 sends it on its next
// turn: the items it was answered with keep their ids (msg_, fc_), the
// one it made itself has none (prepare_response_items_for_request).
const codexHistory = `{"type":"message","role":"user","content":[{"type":"input_text","text":"list the files"}]},` +
	`{"type":"message","role":"assistant","id":"msg_0a1b","status":"completed","content":[{"type":"output_text","text":"running ls"}]},` +
	`{"type":"function_call","id":"fc_0a1b","call_id":"call_1","name":"shell","arguments":"{\"command\":\"ls\"}"},` +
	`{"type":"function_call_output","call_id":"call_1","output":"README.md"},` + userPing

// codexPoolTurn is a Codex 0.179 turn on gpt-5.5 with codexHistory, its
// client_metadata naming its installation as Codex's always does.
func codexPoolTurn(t *testing.T, s *Server) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	body := `{"model":"gpt-5.5","stream":true,"store":false,"client_metadata":{"x-codex-installation-id":"11111111-2222-3333-4444-555555555555"},"input":[` + codexHistory + `]}`
	req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "acct-1")
	req.Header.Set("User-Agent", "codex_cli_rs/0.179.0 (Mac OS 26.2.0; arm64) Apple_Terminal/455")
	req.Header.Set("originator", "codex_cli_rs")
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	return rec
}

// Mashiro77777777 and Archivemylife on X asked whether a Codex turn on
// one of magpie's ChatGPT accounts looks to the backend like Codex's own.
// It didn't: every input item lost its id, where Codex 0.179 keeps the
// ids the backend gave it, and the turn carried an OpenAI-Beta header
// Codex sends on its socket's handshake alone. Codex's own turn now goes
// with its ids and no OpenAI-Beta; another agent's turn has its ids
// dropped as before, as it never had Codex's.
func TestCodexPoolTurnSentAsCodexSendsIt(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	heard := heardBackend(t, nil)
	s := New()
	rec := codexPoolTurn(t, s)
	if rec.Header().Get("X-Magpie-Provider") != "codex" {
		t.Fatalf("not served on magpie's account: %v", rec.Header())
	}
	h, b := heard.last(t)
	if vs := h.Values("OpenAI-Beta"); len(vs) != 0 {
		t.Errorf("the turn went with OpenAI-Beta %q, which Codex sends over HTTP never", vs)
	}
	var ids []string
	for _, it := range gjson.GetBytes(b, "input").Array() {
		ids = append(ids, it.Get("id").String())
	}
	if want := []string{"", "msg_0a1b", "fc_0a1b", "", ""}; strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Errorf("input ids %q, want Codex's own %q: %s", ids, want, b)
	}
	if got := gjson.GetBytes(b, "input.1.status").String(); got != "completed" {
		t.Errorf("the answered message's status %q, want completed as Codex sends it", got)
	}

	// another agent's request on the same account: its items' ids are
	// none of Codex's, and go as before
	other := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"codex/gpt-5.5","stream":true,"input":[`+codexHistory+`]}`))
	req.Header.Set("User-Agent", "opencode/1.0")
	s.Handler().ServeHTTP(other, req)
	if other.Code != 200 {
		t.Fatalf("%d %s", other.Code, other.Body.String())
	}
	_, b = heard.last(t)
	for i, it := range gjson.GetBytes(b, "input").Array() {
		if it.Get("id").Exists() {
			t.Errorf("another agent's item %d went with id %s", i, it.Get("id"))
		}
	}
}

// A routing group's turn reached its ChatGPT member with Codex's prompt
// twice: Codex 0.162 on puts it first in the input, and codexBody put it in
// instructions as well (sleepy_bin_cat on X's token counts led to it). It
// goes as Codex sent it now, on a first turn, a later one, one after a
// compaction and in the summary asked for one, and a member that isn't
// ChatGPT is sent what it was.
func TestGroupTurnCarriesCodexPromptOnce(t *testing.T) {
	const prompt = "You are Codex, an agent based on GPT-5. You and the user share a workspace."
	const base = `{"type":"message","role":"developer","id":"msg_0a","content":[{"type":"input_text","text":"` + prompt + `\nMore."}]},` +
		`{"type":"message","role":"developer","content":[{"type":"input_text","text":"<skills_instructions>\nNone."},{"type":"input_text","text":"<tools>\nNone."}]},`
	const summary = `{"type":"message","role":"user","content":[{"type":"input_text","text":"Another language model started to solve this problem"}]},`
	codexSignedIn(t, "spare@example.com")
	os.WriteFile(filepath.Join(os.Getenv("HOME"), ".codex", "models_cache.json"), []byte(`{"models":[
	  {"slug":"gpt-5.6-sol","model_messages":{"instructions_template":"`+prompt+`\nMore."}},
	  {"slug":"gpt-6.2-sol","model_messages":{"instructions_template":"`+prompt+`\nMore."}}]}`), 0o600)
	heard := heardBackend(t, nil)
	other, url := heardUpstream(t, nil)
	if err := provider.Save(provider.Provider{ID: "other", Name: "Other", Responses: url, Key: "sk-any", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	for id, members := range map[string][]string{"sol": {"codex/gpt-5.6-sol", "other/m"}, "new": {"codex/gpt-6.2-sol", "other/m"}, "far": {"other/m", "codex/gpt-5.6-sol"}} {
		if err := provider.SaveGroup(provider.Group{ID: id, Name: id, Members: members, Routing: provider.Ordered}); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	for _, group := range []string{"sol", "new", "far"} {
		for name, input := range map[string]string{
			"first":     base + userPing,
			"later":     base + codexHistory,
			"compacted": base + summary + userPing,
			"summary":   base + codexHistory + `,{"type":"compaction_trigger"}`,
		} {
			req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"group/`+group+`","stream":true,"store":false,`+
				`"client_metadata":{"x-codex-installation-id":"11111111-2222-3333-4444-555555555555"},"input":[`+input+`]}`))
			req.Header.Set("Authorization", "Bearer chatgpt-token")
			req.Header.Set("chatgpt-account-id", "acct-1")
			req.Header.Set("User-Agent", "codex_cli_rs/0.177.4 (Mac OS 26.2.0; arm64) Apple_Terminal/455")
			req.Header.Set("originator", "codex_cli_rs")
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatalf("%s, %s: %d %s", group, name, rec.Code, rec.Body)
			}
			went := heard
			if group == "far" {
				went = other
			}
			_, b := went.last(t)
			if n := strings.Count(string(b), prompt); n != 1 {
				t.Errorf("%s, %s: Codex's prompt went %d times: %s", group, name, n, b)
			}
			if got := gjson.GetBytes(b, "instructions"); got.Exists() {
				t.Errorf("%s, %s: instructions %q, and Codex sent none", group, name, got)
			}
			if got := gjson.GetBytes(b, "input.0.content.0.text").String(); !strings.HasPrefix(got, prompt) {
				t.Errorf("%s, %s: the input opens with %q, not Codex's prompt", group, name, got)
			}
		}
	}
}
