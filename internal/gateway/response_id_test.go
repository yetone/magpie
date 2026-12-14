package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func clientResponseID(t *testing.T, proto provider.Protocol, body string, stream bool) string {
	t.Helper()
	id := ""
	see := func(data string) {
		var obj map[string]json.RawMessage
		if json.Unmarshal([]byte(data), &obj) != nil {
			return
		}
		if stream {
			if proto == provider.Responses {
				if json.Unmarshal(obj["response"], &obj) != nil {
					return
				}
			}
			if proto == provider.Anthropic {
				if json.Unmarshal(obj["message"], &obj) != nil {
					return
				}
			}
		}
		key := "id"
		if proto == provider.Gemini {
			key = "responseId"
		}
		var got string
		json.Unmarshal(obj[key], &got)
		if got != "" {
			if id != "" && got != id {
				t.Fatalf("client received inconsistent IDs %q %q", id, got)
			}
			id = got
		}
	}
	if stream {
		if err := readSSE(strings.NewReader(body), func(_, data string) error { see(data); return nil }); err != nil {
			t.Fatal(err)
		}
	} else {
		see(body)
	}
	if id == "" {
		t.Fatalf("client response ID missing in %s", body)
	}
	return id
}

func TestEncoderUsageKeepsActualClientResponseID(t *testing.T) {
	for _, proto := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic, provider.Gemini} {
		for _, upstreamID := range []string{"", "upstream", "resp_original"} {
			for _, stream := range []bool{false, true} {
				t.Run(string(proto)+"/"+upstreamID+"/"+map[bool]string{true: "stream", false: "json"}[stream], func(t *testing.T) {
					req := &Request{Model: "model", Stream: stream}
					u := Usage{RequestID: "request-header"}
					rec := httptest.NewRecorder()
					if stream {
						enc := encoder(proto, newSSEWriter(rec), req, &u)
						enc.event(Event{Kind: KStart, MsgID: upstreamID})
						enc.event(Event{Kind: KText, Text: "answer"})
						enc.event(Event{Kind: KUsage, Usage: Usage{Input: 10, Output: 2}})
						enc.finish()
					} else {
						rec.Write(renderUsage(proto, Result{ID: upstreamID, Model: "model", Parts: []Part{{Kind: Text, Text: "answer"}}}, req, &u))
					}
					want := clientResponseID(t, proto, rec.Body.String(), stream)
					if u.ResponseID != want || u.RequestID != "request-header" {
						t.Fatalf("usage %+v, client %q", u, want)
					}
					if upstreamID == "upstream" && proto == provider.Responses && want != "resp_upstream" {
						t.Fatal(want)
					}
				})
			}
		}
	}
}

func TestSnifferResponseIDIgnoresItemIDs(t *testing.T) {
	for _, tt := range []struct {
		name           string
		proto          provider.Protocol
		ct, body, want string
	}{
		{"response JSON", provider.Responses, "application/json", `{"id":"resp_a","output":[{"id":"msg_tool"}],"usage":{"input_tokens":10,"output_tokens":2}}`, "resp_a"},
		{"response multiline truncated SSE", provider.Responses, "text/event-stream", "data: {\"type\":\"response.created\",\n" + "data: \"response\":{\"id\":\"resp_a\"}}\n\n" + "data: {\"type\":\"response.output_item.added\",\"id\":\"item_event\",\"item\":{\"id\":\"msg_tool\"}}\n", "resp_a"},
		{"response error terminal", provider.Responses, "text/event-stream", "data: {\"type\":\"response.failed\",\"response\":{\"id\":\"resp_failed\",\"error\":{\"message\":\"failed\"}}}\n\n", "resp_failed"},
		{"response only item", provider.Responses, "text/event-stream", "data: {\"type\":\"response.output_item.added\",\"id\":\"item_event\",\"item\":{\"id\":\"msg_tool\"}}\n\n", ""},
		{"Claude blocks", provider.Anthropic, "text/event-stream", "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_a\"}}\n\ndata: {\"type\":\"content_block_start\",\"id\":\"block\",\"content_block\":{\"id\":\"tool_b\"}}\n\n", "msg_a"},
		{"chat error ID", provider.Chat, "text/event-stream", "data: {\"id\":\"error-event\",\"error\":{\"message\":\"failed\"}}\n\n", ""},
		{"chat JSON", provider.Chat, "application/json", `{"id":"chatcmpl_a","choices":[{"message":{"tool_calls":[{"id":"tool_b"}]}}]}`, "chatcmpl_a"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSniffer(tt.proto, tt.ct)
			for _, b := range []byte(tt.body) {
				s.write([]byte{b})
			}
			if u := s.usage(); u.ResponseID != tt.want {
				t.Fatalf("response ID %q want %q", u.ResponseID, tt.want)
			}
		})
	}
}

func TestGatewayPersistsTranslatedClientResponseID(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(map[bool]string{true: "stream", false: "json"}[stream], func(t *testing.T) {
			fresh(t)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("X-Request-Id", "req-header")
				w.Write([]byte("data: {\"id\":\"chatcmpl-upstream\",\"model\":\"model\",\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\ndata: {\"id\":\"chatcmpl-upstream\",\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n"))
			}))
			defer up.Close()
			if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: up.URL + "/v1", Models: []string{"model"}}); err != nil {
				t.Fatal(err)
			}
			body := `{"model":"fake/model","input":"hi","stream":` + map[bool]string{true: "true", false: "false"}[stream] + `}`
			rec := httptest.NewRecorder()
			New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body)))
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			id := clientResponseID(t, provider.Responses, rec.Body.String(), stream)
			got := lastRecord(t)
			if got.ResponseID != id || got.RequestID != "req-header" || id != "resp_chatcmpl-upstream" {
				t.Fatalf("record %+v client %s", got, id)
			}
		})
	}
}

// Claude Code on a translated path writes the message id it was given on
// each line of the reply, and names no request id: the record keeps that
// id, which is all usage pairs the call with its session file's by
// (#9098).
func TestGatewayPersistsTranslatedMessageID(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(map[bool]string{true: "stream", false: "json"}[stream], func(t *testing.T) {
			fresh(t)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Write([]byte("data: {\"id\":\"chatcmpl-upstream\",\"model\":\"model\",\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\ndata: {\"id\":\"chatcmpl-upstream\",\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n"))
			}))
			defer up.Close()
			if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: up.URL + "/v1", Models: []string{"model"}}); err != nil {
				t.Fatal(err)
			}
			body := `{"model":"fake/model","max_tokens":64,"messages":[{"role":"user","content":"hi"}],"stream":` + map[bool]string{true: "true", false: "false"}[stream] + `}`
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
			req.Header.Set("anthropic-version", "2023-06-01")
			New().Handler().ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			id := clientResponseID(t, provider.Anthropic, rec.Body.String(), stream)
			if got := lastRecord(t); got.ResponseID != id || !strings.HasPrefix(id, "msg_") {
				t.Fatalf("record's ResponseID %q, the client was given %q", got.ResponseID, id)
			}
		})
	}
}

// The same through a plugin's fetch on chat completions, as Qoder's is.
func TestPluginPersistsTranslatedMessageID(t *testing.T) {
	t.Setenv("FAKE_ALSO", "1")
	up := &alsoUp{}
	pid := besideFake(t, "alsoco", up)
	for _, stream := range []bool{false, true} {
		body := `{"model":"` + pid + `/fake-1","max_tokens":64,"messages":[{"role":"user","content":"hi"}],"stream":` + map[bool]string{true: "true", false: "false"}[stream] + `}`
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
		req.Header.Set("anthropic-version", "2023-06-01")
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if got := up.last(t); !strings.HasSuffix(got, "/chat/completions") {
			t.Fatalf("the plugin was asked at %s, want chat completions", got)
		}
		id := clientResponseID(t, provider.Anthropic, rec.Body.String(), stream)
		if got := lastRecord(t); got.ResponseID != id || !strings.HasPrefix(id, "msg_") {
			t.Errorf("stream %v: record's ResponseID %q, the client was given %q", stream, got.ResponseID, id)
		}
	}
}

// A done route keeps the id of the reply the client was given: the agent
// stores that id with the reply it keeps (dsh's replay state), so the
// session that made the request can be found again after the fact even
// when its conversation opening is one a fork copied.
func TestDoneRouteKeepsTheClientResponseID(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(map[bool]string{true: "stream", false: "json"}[stream], func(t *testing.T) {
			fresh(t)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Write([]byte("data: {\"id\":\"chatcmpl-upstream\",\"model\":\"model\",\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\ndata: {\"id\":\"chatcmpl-upstream\",\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n"))
			}))
			defer up.Close()
			if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: up.URL + "/v1", Models: []string{"model"}}); err != nil {
				t.Fatal(err)
			}
			body := `{"model":"fake/model","input":"hi","stream":` + map[bool]string{true: "true", false: "false"}[stream] + `}`
			s := New()
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body)))
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			id := clientResponseID(t, provider.Responses, rec.Body.String(), stream)
			s.trace.mu.Lock()
			got := ""
			if n := len(s.trace.routes); n > 0 {
				got = s.trace.routes[n-1].ResponseID
			}
			s.trace.mu.Unlock()
			if got == "" || got != id {
				t.Fatalf("route's reply id %q, the client's %q", got, id)
			}
		})
	}
}

// Some Chat streams name every turn "chatcmpl". A follow-up by id
// must still name just one of those turns (#10199).
func TestTranslatedPlaceholderResponseID(t *testing.T) {
	fresh(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte(strings.ReplaceAll(chatSSEReply("answer"), `"c1"`, `"chatcmpl"`)))
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: up.URL + "/v1", Models: []string{"model"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	seen := map[string]bool{}
	for _, stream := range []bool{false, true} {
		for _, input := range []string{"first", "second"} {
			b, _ := json.Marshal(map[string]any{"model": "fake/model", "input": input, "stream": stream})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(string(b))))
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			id := clientResponseID(t, provider.Responses, rec.Body.String(), stream)
			if !strings.HasPrefix(id, "resp_") || seen[id] {
				t.Errorf("stream=%t input=%s: missing or reused response id %q", stream, input, id)
			}
			seen[id] = true
		}
	}
}
