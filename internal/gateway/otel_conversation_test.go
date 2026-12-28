package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Every span of a request says the session it belongs to by OpenTelemetry's
// name for it, which Phoenix groups traces by: the session the agent sends,
// or, for agy, which sends none, one id for the turns of a conversation. Only
// with conversation tracing on: without it no conversation's ID is exported.
func TestOTelSpansSayTheirSession(t *testing.T) {
	for _, tracing := range []string{"true", "false"} {
		t.Run("conversation tracing "+tracing, func(t *testing.T) { otelSpansSayTheirSession(t, tracing) })
	}
}

func otelSpansSayTheirSession(t *testing.T, tracing string) {
	f := &fake{ctype: "application/json", reply: `{"id":"ok","choices":[{"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`}
	setup(t, provider.Chat, f)
	received := make(chan []byte, 256)
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		received <- b
		io.WriteString(w, `{}`)
	}))
	defer collector.Close()
	t.Setenv("MAGPIE_OTEL_ENABLED", "true")
	t.Setenv("MAGPIE_OTEL_ENDPOINT", collector.URL)
	t.Setenv("MAGPIE_OTEL_HEADERS", "")
	t.Setenv("MAGPIE_OTEL_METRICS", "true")
	t.Setenv("MAGPIE_OTEL_BODIES", "false")
	t.Setenv("MAGPIE_OTEL_SESSIONS", tracing)
	fastOTel(t)
	// package agent lists the agents (usage.Agents), and isn't linked here
	was := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "antigravity", Names: []string{"antigravity"}}, {ID: "pi", Names: []string{"pi"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = was })
	stop := startOTel()
	t.Cleanup(stop)
	h := New().Handler()
	traces := map[string]string{} // the trace each request asked for, by its name here
	ask := func(name, trace, ua, path, body string, header ...string) {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("User-Agent", ua)
		traces[name] = strings.Repeat(trace, 32)
		req.Header.Set("traceparent", "00-"+traces[name]+"-"+strings.Repeat("b", 16)+"-01")
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	const agy = "antigravity/cli/1.5.24 (aidev_client; os_type=linux; arch=arm64; cl=1; auth_method=gateway)"
	const gemini = "/v1beta/models/m1:generateContent"
	user := func(s string) string { return `{"role":"user","parts":[{"text":"` + s + `"}]}` }
	first, reply, second := user("PRIVATE-OPENING"), `{"role":"model","parts":[{"text":"PRIVATE-ANSWER"}]}`, user("PRIVATE-NEXT")
	ask("agy's first turn", "1", agy, gemini, `{"contents":[`+first+`]}`)
	ask("agy's second turn", "2", agy, gemini, `{"contents":[`+first+`,`+reply+`,`+second+`]}`)
	ask("agy's other conversation", "3", agy, gemini, `{"contents":[`+second+`]}`)
	chat := `{"model":"m1","messages":[{"role":"user","content":"PRIVATE-OPENING"}]}`
	ask("an agent that names its session", "4", "pi/1.0", "/v1/chat/completions", chat, "X-Session-Id", "s1")
	ask("an SDK's call", "5", "OpenAI/Python 1.2.3", "/v1/chat/completions", chat)
	ask("an unknown client's call", "6", "somebody/1.0", "/v1/chat/completions", chat)
	stop()

	exported, metrics := otelExports(received)
	spans, session := map[string]int{}, map[string]string{}
	for _, b := range exported {
		if strings.Contains(string(b), "PRIVATE-") {
			t.Fatalf("the conversation's text was exported: %s", b)
		}
		var wire struct {
			ResourceSpans []struct {
				ScopeSpans []struct {
					Spans []struct {
						TraceID    string `json:"traceId"`
						Attributes []struct {
							Key   string
							Value struct{ StringValue string }
						}
					}
				}
			}
		}
		if err := json.Unmarshal(b, &wire); err != nil {
			t.Fatal(err)
		}
		for _, rs := range wire.ResourceSpans {
			for _, ss := range rs.ScopeSpans {
				for _, sp := range ss.Spans {
					id, n := "", 0
					for _, a := range sp.Attributes {
						if a.Key == "session.id" {
							id, n = a.Value.StringValue, n+1
						}
					}
					if n > 1 {
						t.Errorf("a span says its session %d times", n)
					}
					if spans[sp.TraceID] > 0 && session[sp.TraceID] != id {
						t.Errorf("a request's spans say sessions %q and %q", session[sp.TraceID], id)
					}
					spans[sp.TraceID]++
					session[sp.TraceID] = id
				}
			}
		}
	}
	for name, trace := range traces {
		if spans[trace] != 2 {
			t.Errorf("%s: %d spans, want its root and its attempt", name, spans[trace])
		}
	}
	of := func(name string) string { return session[traces[name]] }
	if tracing == "false" {
		for name := range traces {
			if id := of(name); id != "" {
				t.Errorf("%s says session %q without conversation tracing", name, id)
			}
		}
		return
	}
	if id := of("agy's first turn"); !strings.HasPrefix(id, "magpie-") || of("agy's second turn") != id {
		t.Errorf("agy's turns of one conversation say %q and %q", id, of("agy's second turn"))
	}
	if id := of("agy's other conversation"); !strings.HasPrefix(id, "magpie-") || id == of("agy's first turn") {
		t.Errorf("agy's other conversation says %q", id)
	}
	if id := of("an agent that names its session"); id != "s1" {
		t.Errorf("a named session is said as %q", id)
	}
	for _, name := range []string{"an SDK's call", "an unknown client's call"} {
		if id := of(name); id != "" {
			t.Errorf("%s says session %q", name, id)
		}
	}
	if len(metrics) == 0 {
		t.Fatal("no metrics exported")
	}
	for _, m := range metrics {
		if strings.Contains(string(m), "session.id") {
			t.Fatalf("a metric is split by session: %s", m)
		}
	}
}
