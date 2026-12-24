package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// AriesZhou's two calls (X, on #9429), Claude Code on the agy-cli plugin:
// the first took 9,038 new and 127,057 cached tokens, the next is a tool
// step of the same generation, which counts the whole context as read.
// magpie's estimate of the second request, 108,722, was message_start's
// input, and Claude Code added the two: 244,817 of a 200k window.
const (
	ariesIn, ariesRead, ariesOut = 9038, 127057, 893
	ariesContext                 = ariesIn + ariesRead
	ariesEstimate                = 108722
)

type toldCounts struct{ in, read, write, out float64 }

func countsOf(u map[string]any) toldCounts {
	n := func(k string) float64 { f, _ := u[k].(float64); return f }
	return toldCounts{n("input_tokens"), n("cache_read_input_tokens"), n("cache_creation_input_tokens"), n("output_tokens")}
}

// How a client puts message_start's usage and message_delta's together:
// the context it then holds the conversation to be.

// claudeCodeContext: Claude Code keeps message_delta's value of an input
// field when it is above 0, message_start's otherwise, and adds output.
func claudeCodeContext(start, end toldCounts) float64 {
	or := func(e, s float64) float64 {
		if e > 0 {
			return e
		}
		return s
	}
	return or(end.in, start.in) + or(end.read, start.read) + or(end.write, start.write) + end.out
}

// cindyContext: Cindy Desktop takes the larger of the two (#9530).
func cindyContext(start, end toldCounts) float64 {
	return max(start.in, end.in) + max(start.read, end.read) + max(start.write, end.write) + max(start.out, end.out)
}

// sdkContext: the SDKs' MessageStream, Pi, Goose and OpenCode take what
// message_delta names, a 0 too.
func sdkContext(_, end toldCounts) float64 { return end.in + end.read + end.write + end.out }

// ariesRequest is a streamed Messages request magpie estimates at
// ariesEstimate, as the model id model.
func ariesRequest(t *testing.T, model string) string {
	t.Helper()
	body := func(n int) string {
		b, _ := json.Marshal(map[string]any{
			"model": model, "max_tokens": 64, "stream": true,
			"messages": []any{map[string]any{"role": "user", "content": strings.Repeat("abcd", n)}},
		})
		return string(b)
	}
	est := func(b string) int {
		req, err := parseIn(provider.Anthropic, []byte(b), false)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := estimateWithImages(req)
		return n
	}
	b := body(ariesEstimate - (est(body(ariesEstimate)) - ariesEstimate))
	if n := est(b); n != ariesEstimate {
		t.Fatalf("the request is estimated at %d, want %d", n, ariesEstimate)
	}
	return b
}

// ariesReply is an upstream's reply in proto that counts in, read and out
// at its end alone.
func ariesReply(proto provider.Protocol, in, read, out int, marks string) string {
	switch proto {
	case provider.Chat:
		return `data: {"id":"c1","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"}}]}` + "\n\n" +
			`data: {"id":"c1","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\n" +
			fmt.Sprintf(`data: {"id":"c1","model":"m1","choices":[],"usage":{"prompt_tokens":%d,"completion_tokens":%d,"prompt_tokens_details":{"cached_tokens":%d}}}`, in+read, out, read) + "\n\n" +
			"data: [DONE]\n\n"
	case provider.Responses:
		return "event: response.created\n" + `data: {"type":"response.created","response":{"id":"resp_1","status":"in_progress","model":"m1","output":[]}}` + "\n\n" +
			"event: response.output_text.delta\n" + `data: {"type":"response.output_text.delta","item_id":"m","output_index":0,"content_index":0,"delta":"ok"}` + "\n\n" +
			"event: response.completed\n" + fmt.Sprintf(`data: {"type":"response.completed","response":{"id":"resp_1","status":"completed","model":"m1","output":[{"type":"message","id":"m","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":%d,"input_tokens_details":{"cached_tokens":%d},"output_tokens":%d}}}`, in+read, read, out) + "\n\n"
	}
	return "event: message_start\n" + `data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"fake-claude","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":0,"output_tokens":0}}}` + "\n\n" +
		"event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
		"event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}` + "\n\n" +
		"event: content_block_stop\n" + `data: {"type":"content_block_stop","index":0}` + "\n\n" +
		"event: message_delta\n" + fmt.Sprintf(`data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"input_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":0,"output_tokens":%d%s}}`, in, read, out, marks) + "\n\n" +
		"event: message_stop\n" + `data: {"type":"message_stop"}` + "\n\n"
}

// knowsGrok has Grok Build and Kigi known by their User-Agents, as package
// agent lists them (usage.Agents), which isn't linked here.
func knowsGrok(t *testing.T) {
	was := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{
			{ID: "grok", Names: []string{"grok", "grok-build", "grok-cli"}, UA: []string{"grok-shell", "grok-pager", "xai-grok-build"}},
			{ID: "kigi", Names: []string{"kigi"}, UA: []string{"kigi"}},
		}
	}
	t.Cleanup(func() { usage.PluginAgents = was })
}

// askedBy posts body to /v1/messages with the client's headers.
func askedBy(t *testing.T, h http.Handler, body string, head map[string]string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
	for k, v := range head {
		r.Header.Set(k, v)
	}
	h.ServeHTTP(rec, r)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	return rec.Body.String()
}

// A reply that counts its prompt at its end, on every way it reaches a
// Messages client: a client that reads both message_start and
// message_delta holds the context to be what the upstream counted, both
// when some of the prompt was new and when all of it was read from the
// cache, or nothing when it counted nothing, and one that reads
// message_start alone is still told magpie's estimate there. The ledger
// books the same whoever asked.
func TestStartEstimateNeverAddedUp(t *testing.T) {
	knowsGrok(t)
	type reply struct{ in, read, out int }
	// the last counts nothing at all: a client that reads both is told so,
	// not given a number no one counted, which it would keep as a count
	turns := []reply{{ariesIn, ariesRead, ariesOut}, {0, ariesContext, 0}, {}}
	readers := []struct {
		name string
		head map[string]string
		sum  func(start, end toldCounts) float64
	}{
		{"claude code", ccAsSentHeaders, claudeCodeContext},
		{"cindy", map[string]string{"User-Agent": "Anthropic/JS 0.82.0"}, cindyContext},
		{"pi", map[string]string{"User-Agent": "pi/0.80.1"}, sdkContext},
		{"a client not known, read as claude code reads", map[string]string{"User-Agent": "some-agent/1.0"}, claudeCodeContext},
		{"no User-Agent, read as cindy reads", nil, cindyContext},
	}
	alone := map[string]map[string]string{
		"grok build":       {"User-Agent": "xai-grok-build/2.0.14"},
		"cursor's runtime": {"User-Agent": "Cursor-CLI/unknown"},
	}
	for _, route := range []struct {
		name string
		// ask is the reply to the client of head when the upstream counts r
		ask func(t *testing.T, r reply, head map[string]string) string
		// booked is what the ledger holds of r, nil when the route has none
		booked func(r reply) reply
	}{
		{"messages relayed", func(t *testing.T, r reply, head map[string]string) string {
			setup(t, provider.Anthropic, &fake{reply: ariesReply(provider.Anthropic, r.in, r.read, r.out, "")})
			return askedBy(t, New().Handler(), ariesRequest(t, "fake/m1"), head)
		}, func(r reply) reply { return r }},
		{"chat translated", func(t *testing.T, r reply, head map[string]string) string {
			setup(t, provider.Chat, &fake{reply: ariesReply(provider.Chat, r.in, r.read, r.out, "")})
			return askedBy(t, New().Handler(), ariesRequest(t, "fake/m1"), head)
		}, func(r reply) reply { return r }},
		{"responses translated", func(t *testing.T, r reply, head map[string]string) string {
			setup(t, provider.Responses, &fake{reply: ariesReply(provider.Responses, r.in, r.read, r.out, "")})
			return askedBy(t, New().Handler(), ariesRequest(t, "fake/m1"), head)
		}, func(r reply) reply { return r }},
		{"claude bridge", func(t *testing.T, r reply, head map[string]string) string {
			req, err := parseIn(provider.Anthropic, []byte(ariesRequest(t, "m1")), false)
			if err != nil {
				t.Fatal(err)
			}
			ch := make(chan Event, 4)
			for _, ev := range []Event{{Kind: KStart, MsgID: "msg_1"}, {Kind: KText, Text: "ok"},
				{Kind: KUsage, Usage: Usage{Input: r.in, CacheRead: r.read, Output: r.out}}, {Kind: KStop, Stop: "stop"}} {
				ch <- ev
			}
			close(ch)
			hr := httptest.NewRequest("POST", "/v1/messages", nil)
			for k, v := range head {
				hr.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			code, msg := relayFailing(rec, hr, provider.Anthropic, "Claude Code", req, ch, &Usage{}, func(int, string) {}, func() {}, func(string, string, bool) {})
			if code != 200 || msg != "" {
				t.Fatalf("%d %s", code, msg)
			}
			return rec.Body.String()
		}, nil},
		{"plugin, the request as sent", func(t *testing.T, r reply, head map[string]string) string {
			marks := ""
			if r.in == 0 {
				// the agy-cli plugin's, on a step of a generation booked before
				marks = fmt.Sprintf(`,"magpie_estimated":{"input_tokens":0,"cache_read_input_tokens":%d,"cache_creation_input_tokens":0,"output_tokens":0}`, r.read)
			}
			pid, _ := asSentFake(t, true, "text/event-stream", ariesReply(provider.Anthropic, r.in, r.read, r.out, marks))
			return askedBy(t, New().Handler(), ariesRequest(t, pid+"/fake-claude"), head)
		}, func(r reply) reply {
			if r.in == 0 {
				return reply{}
			}
			return r
		}},
	} {
		check := func(t *testing.T, r reply, head map[string]string) (start, end toldCounts) {
			body := route.ask(t, r, head)
			s, e := startAndEnd(t, body)
			start, end = countsOf(s), countsOf(e)
			if want := (toldCounts{float64(r.in), float64(r.read), 0, float64(r.out)}); end != want {
				t.Errorf("message_delta told %+v, want the upstream's %+v", end, want)
			}
			if !strings.Contains(body, `"text":"ok"`) {
				t.Errorf("the reply's text is gone: %s", body)
			}
			if route.booked != nil {
				b := route.booked(r)
				wantBooked(t, b.in, b.read, 0, b.out)
			}
			return start, end
		}
		t.Run(route.name, func(t *testing.T) {
			for _, c := range readers {
				t.Run(c.name, func(t *testing.T) {
					for i, r := range turns {
						start, end := check(t, r, c.head)
						if start != (toldCounts{}) {
							t.Errorf("reply %d: message_start told %+v, want nothing: this client reads message_delta", i+1, start)
						}
						if got, want := c.sum(start, end), float64(r.in+r.read+r.out); got != want {
							t.Errorf("reply %d: the client holds a context of %.0f, the upstream counted %.0f", i+1, got, want)
						}
					}
				})
			}
			for name, head := range alone {
				t.Run(name, func(t *testing.T) {
					for i, r := range turns {
						if start, _ := check(t, r, head); start != (toldCounts{in: ariesEstimate}) {
							t.Errorf("reply %d: message_start told %+v, want the estimate %d: this client reads nothing else", i+1, start, ariesEstimate)
						}
					}
				})
			}
		})
	}
}

// Who is told an estimate: the clients known to read message_start alone,
// on whatever key they ask with, and nobody else.
func TestReadsStartAlone(t *testing.T) {
	setup(t, provider.Anthropic, &fake{})
	knowsGrok(t)
	for _, c := range []struct {
		name, key, ua string
		head          [2]string
		want          bool
	}{
		{name: "grok build", key: Token, ua: "xai-grok-build/2.0.14", want: true},
		{name: "grok build's shell", key: Token, ua: "grok-shell/1.0.105 (macos; arm64)", want: true},
		{name: "grok build's pager", ua: "grok-pager/0.2.1", want: true},
		{name: "grok build in an app with a key of its own", key: TokenFor("openmausbot"), ua: "grok-shell/1.0.105", want: true},
		{name: "grok build's key, a library's User-Agent", key: TokenFor("grok"), ua: "node", want: true},
		{name: "grok build's session header", ua: "node", head: [2]string{grokSessionHeader, "s1"}, want: true},
		{name: "grok build's conversation header", ua: "node", head: [2]string{"X-Grok-Conv-Id", "c1"}, want: true},
		{name: "grok build's agent host", key: TokenFor("grok"), ua: "Cursor-CLI/unknown", want: true},
		{name: "kigi", key: Token, ua: "kigi/0.1.22 (macos; aarch64)", want: true},
		{name: "kigi's key", key: TokenFor("kigi"), want: true},
		{name: "grok app", key: TokenFor("grok-app"), want: true},
		{name: "cursor private inference", key: TokenFor("cursor-local"), ua: "Cursor-CLI/unknown", want: true},
		{name: "cursor private inference, a plain key", key: "sk-lan", ua: "Cursor/3.12.6", want: true},
		{name: "cursor's runtime in an app with a key of its own", key: TokenFor("openmausbot"), ua: "Cursor-CLI/unknown", want: true},

		{name: "claude code", key: Token, ua: "claude-cli/2.1.356 (external, cli)"},
		{name: "claude code on another agent's key", key: TokenFor("grok"), ua: "claude-cli/2.1.356 (external, cli)"},
		{name: "claude code in an app", key: TokenFor("openmausbot"), ua: "claude-cli/2.1.356 (external, sdk-ts)"},
		{name: "another magpie", key: TokenFor("grok"), ua: "magpie/v0.1.7187"},
		{name: "another magpie, a grok session", ua: "magpie/v0.1.7187", head: [2]string{grokSessionHeader, "s1"}},
		{name: "codex", key: Token, ua: "codex_cli_rs/0.170.0"},
		{name: "opencode", key: TokenFor("opencode"), ua: "opencode/2.3.2"},
		{name: "an anthropic sdk", key: Token, ua: "Anthropic/JS 0.82.0"},
		{name: "a client not known", key: "sk-lan", ua: "some-agent/1.0"},
		{name: "nothing said"},
	} {
		r := httptest.NewRequest("POST", "/v1/messages", nil)
		if c.key != "" {
			r.Header.Set("Authorization", "Bearer "+c.key)
		}
		if c.ua != "" {
			r.Header.Set("User-Agent", c.ua)
		}
		if c.head[0] != "" {
			r.Header.Set(c.head[0], c.head[1])
		}
		if got := readsStartAlone(r); got != c.want {
			t.Errorf("%s: readsStartAlone = %t, want %t", c.name, got, c.want)
		}
	}
	if readsStartAlone(nil) {
		t.Error("no request reads message_start")
	}
}

// Grok Build is told, byte for byte, what it was told before other clients
// stopped being told the estimate: a relayed stream as the upstream sent it
// with message_start's usage alone filled in, and the two events that carry
// usage in a translated one.
func TestGrokBuildToldAsBefore(t *testing.T) {
	request, est := grokRequest(t)
	for _, c := range []struct {
		proto      provider.Protocol
		start, end string
	}{
		{provider.Anthropic,
			`data: {"message":{"content":[],"id":"msg_1","model":"fake/m1","role":"assistant","stop_reason":null,"stop_sequence":null,"type":"message","usage":{"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"input_tokens":EST,"output_tokens":0}},"type":"message_start"}`,
			`data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"input_tokens":37,"cache_read_input_tokens":40000,"cache_creation_input_tokens":0,"output_tokens":7}}`},
		{provider.Chat,
			`data: {"message":{"content":[],"id":"msg_c1","model":"fake/m1","role":"assistant","stop_reason":null,"stop_sequence":null,"type":"message","usage":{"input_tokens":EST,"output_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}},"type":"message_start"}`,
			`data: {"delta":{"stop_reason":"end_turn","stop_sequence":null},"type":"message_delta","usage":{"input_tokens":37,"output_tokens":7,"cache_read_input_tokens":40000,"cache_creation_input_tokens":0}}`},
	} {
		t.Run(string(c.proto), func(t *testing.T) {
			setup(t, c.proto, &fake{reply: ariesReply(c.proto, grokIn, grokRead, grokOut, "")})
			got := askedBy(t, New().Handler(), request, asGrokBuild)
			// every line but the two that carry usage is the upstream's own
			// event, or the one magpie writes for it
			var lines []string
			for _, l := range strings.Split(got, "\n") {
				if strings.Contains(l, `"usage"`) {
					lines = append(lines, l)
				}
			}
			want := []string{strings.ReplaceAll(c.start, "EST", fmt.Sprint(est)), c.end}
			if strings.Join(lines, "\n") != strings.Join(want, "\n") {
				t.Errorf("Grok Build was told\n%s\nwant\n%s", got, strings.Join(want, "\n"))
			}
			if c.proto == provider.Anthropic {
				up := ariesReply(c.proto, grokIn, grokRead, grokOut, "")
				first, _, _ := strings.Cut(strings.TrimPrefix(up, "event: message_start\n"), "\n")
				if as := strings.Replace(up, first, want[0], 1); got != as {
					t.Errorf("Grok Build was told\n%s\nwant\n%s", got, as)
				}
			}
		})
	}
}
