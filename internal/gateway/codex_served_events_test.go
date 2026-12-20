package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// eventsBackend stands in for the ChatGPT backend, which names the model
// that ran a turn in its stream's events too: ran(sent) for a turn sent
// on model sent, in the response's headers and in a metadata event's
// own, as its socket's frames name it.
func eventsBackend(t *testing.T, ran func(sent string) string) {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if !strings.HasSuffix(r.URL.Path, "/responses") {
			w.WriteHeader(404)
			return
		}
		m := ran(modelOf(b))
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"`+modelOf(b)+`","headers":{"openai-model":"`+m+`"}}}`,
			`data: {"type":"codex.response.metadata","headers":{"OpenAI-Model":"`+m+`","x-codex-turn-state":"ts-1"}}`,
			`data: {"type":"response.output_text.delta","delta":"pong"}`,
			`data: {"type":"response.completed","response":{"id":"r1","model":"`+modelOf(b)+`","usage":{"input_tokens":7,"output_tokens":1}}}`))
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
}

// eventModels is every served model the stream's events name, and the
// turn state its metadata event kept.
func eventModels(body string) (models []string, state string) {
	for line := range strings.Lines(body) {
		data, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "data: ")
		if !ok {
			continue
		}
		if m := servedInEvent([]byte(data)); m != "" {
			models = append(models, m)
		}
		if s := gjson.Get(data, `headers.x-codex-turn-state`).String(); s != "" {
			state = s
		}
	}
	return models, state
}

// Mashiro77777777 and Archivemylife on X: Codex reads the model that ran
// a turn off the stream's events as it does off the reply's openai-model
// header, and warns its user that the account was flagged when it isn't
// the one asked for. A subagent magpie put on another model (its lead's,
// or the one set for Codex's subagents) had the header kept off the
// reply, but the events still named that model, so Codex warned of a
// move that was magpie's. The events lose it now, on
// magpie's ChatGPT accounts and Codex's own sign-in alike; a model the
// backend moved the turn to is still named, and the rest of the event
// goes as it came.
func TestCodexEventsNotToldOfAMoveOfMagpies(t *testing.T) {
	for _, tc := range []struct {
		name   string
		spares []string
		set    string // the model set for Codex's subagents
		asked  string // the one the subagent asks for
		to     string // the one it goes on
		via    string
	}{
		{"magpie's account", []string{"spare@example.com"}, "codex/gpt-6-astra", "gpt-5.5", "codex/gpt-6-astra", "codex"},
		{"Codex's own sign-in", nil, provider.CodexSubagentLead, "gpt-5.6-luna", "gpt-5.5", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			codexSignedIn(t, tc.spares...)
			// the account's models, as its list names them
			home, _ := os.UserHomeDir()
			os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"), []byte(`{"etag":"\"v1\"","models":[
				{"slug":"gpt-5.5","display_name":"GPT-5.5","visibility":"list","priority":1,"context_window":272000},
				{"slug":"gpt-6-astra","display_name":"GPT-6 Astra","visibility":"list","priority":2,"context_window":272000}]}`), 0o644)
			provider.ForgetAccounts()
			moved := false
			eventsBackend(t, func(sent string) string {
				if moved {
					return "gpt-5.2"
				}
				return sent
			})
			if err := provider.SetCodexSubagentModel(tc.set); err != nil {
				t.Fatal(err)
			}
			s := New()
			if rec := codexSubTurn(s, "gpt-5.5", "lead-1", "", leadAsk); rec.Code != 200 {
				t.Fatalf("lead: %d %s", rec.Code, rec.Body.String())
			}
			rec := codexAsksIn(s, "worker-2", tc.asked, "collab_spawn", plainTask)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
				t.Fatalf("subagent: %d %s", rec.Code, rec.Body.String())
			}
			if r := lastRoute(s); r.Subagent == nil || r.Subagent.To != tc.to {
				t.Fatalf("subagent not put on %s: %+v", tc.to, r.Subagent)
			}
			if tc.via != "" && rec.Header().Get("X-Magpie-Provider") != tc.via {
				t.Fatalf("not served on magpie's account: %v", rec.Header())
			}
			models, state := eventModels(rec.Body.String())
			if len(models) != 0 {
				t.Fatalf("a subagent magpie put on %s was told, in its events, it ran on %q:\n%s", tc.to, models, rec.Body.String())
			}
			if state != "ts-1" {
				t.Fatalf("the metadata event lost the rest of its headers:\n%s", rec.Body.String())
			}

			// the backend moved it: said, as it came
			moved = true
			rec = codexAsksIn(s, "worker-2", tc.asked, "collab_spawn", plainTask)
			if models, _ := eventModels(rec.Body.String()); len(models) != 2 || models[0] != "gpt-5.2" || models[1] != "gpt-5.2" {
				t.Fatalf("a turn the backend moved named %q in its events, want gpt-5.2 twice:\n%s", models, rec.Body.String())
			}

			// a turn sent as asked: its stream as the backend wrote it
			moved = false
			rec = codexTurnAs(t, s, "gpt-5.5")
			if models, _ := eventModels(rec.Body.String()); len(models) != 2 || models[0] != "gpt-5.5" {
				t.Fatalf("a turn sent as asked named %q in its events, want gpt-5.5:\n%s", models, rec.Body.String())
			}
		})
	}
}

// The filter changes a line that names magpie's model alone, and passes
// every other byte as the backend wrote it, its line endings too.
func TestServedEventsFilterKeepsTheRest(t *testing.T) {
	in := "event: response.created\r\n" +
		`data: {"type":"response.created","response":{"id":"r1","headers":{"openai-model":"gpt-5.5"}}}` + "\r\n\r\n" +
		`data: {"type":"x","headers":{"openai-model":"gpt-5.2","a":"b"}}` + "\n\n" +
		`data: {"type":"y","text":"says openai-model in its text"}` + "\n\n" +
		"data: [DONE]"
	res := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(in))}
	codexEventsOnlyMoved(res, "gpt-6-astra", "gpt-5.5")
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	want := "event: response.created\r\n" +
		`data: {"response":{"headers":{},"id":"r1"},"type":"response.created"}` + "\r\n\r\n" +
		`data: {"type":"x","headers":{"openai-model":"gpt-5.2","a":"b"}}` + "\n\n" +
		`data: {"type":"y","text":"says openai-model in its text"}` + "\n\n" +
		"data: [DONE]"
	if string(b) != want {
		t.Fatalf("got\n%q\nwant\n%q", b, want)
	}
	// sent as asked: not wrapped at all
	res = &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(in))}
	body := res.Body
	codexEventsOnlyMoved(res, "gpt-5.5", "gpt-5.5")
	if res.Body != body {
		t.Fatal("a turn sent as asked had its stream filtered")
	}
}
