package gateway

import (
	"cmp"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// levelVendor answers a request of any of the four APIs and keeps what each
// one was asked with.
type levelVendor struct {
	*httptest.Server
	mu   sync.Mutex
	seen []heldAsk
}

type heldAsk struct{ path, body string }

func newLevelVendor(t *testing.T) *levelVendor {
	t.Helper()
	v := &levelVendor{}
	v.Server = httptest.NewServer(v)
	t.Cleanup(v.Close)
	return v
}

func (v *levelVendor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	v.mu.Lock()
	v.seen = append(v.seen, heldAsk{r.URL.Path, string(b)})
	v.mu.Unlock()
	whole, stream := `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":5}}`, sse(
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"hi"}}]}`,
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`data: [DONE]`)
	switch p := r.URL.Path; {
	case strings.HasSuffix(p, "/count_tokens"):
		whole = `{"input_tokens":3}`
	case strings.HasSuffix(p, "/responses"), strings.HasSuffix(p, "/responses/compact"):
		whole = `{"id":"resp_1","object":"response","status":"completed","output":[{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"hi"}]}],"usage":{"input_tokens":3,"output_tokens":5}}`
		stream = sse(`data: {"type":"response.created","response":{"id":"resp_1","object":"response","status":"in_progress","output":[]}}`,
			`data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"item_id":"msg_1","delta":"hi"}`,
			`data: {"type":"response.completed","response":`+whole+`}`)
	case strings.HasSuffix(p, "/messages"):
		whole = `{"id":"m","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":5}}`
		stream = sse(`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","content":[],"usage":{"input_tokens":3,"output_tokens":0}}}`,
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}`,
			`data: {"type":"content_block_stop","index":0}`,
			`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`,
			`data: {"type":"message_stop"}`)
	case strings.HasSuffix(p, ":countTokens"):
		whole = `{"totalTokens":3}`
	case strings.Contains(p, "enerateContent"):
		whole = `{"candidates":[{"content":{"role":"model","parts":[{"text":"hi"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":5}}`
		stream = sse(`data: ` + whole)
	}
	if gjson.GetBytes(b, "stream").Bool() || strings.HasSuffix(r.URL.Path, ":streamGenerateContent") {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, stream)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, whole)
}

// took is what the requests since the last took were asked with.
func (v *levelVendor) took() []heldAsk {
	v.mu.Lock()
	defer v.mu.Unlock()
	seen := v.seen
	v.seen = nil
	return seen
}

// one is the one request made since the last took.
func (v *levelVendor) one(t *testing.T) heldAsk {
	t.Helper()
	seen := v.took()
	if len(seen) != 1 {
		t.Fatalf("%d requests reached the vendor, want one: %+v", len(seen), seen)
	}
	return seen[0]
}

// wiresLevel is every place body says how much to think, in one line.
func wiresLevel(body string) string {
	var out []string
	for _, at := range []string{"reasoning_effort", "reasoning.effort", "output_config.effort", "think", "thinking.type", "thinking.budget_tokens", "enable_thinking", "chat_template_kwargs.enable_thinking",
		"generationConfig.thinkingConfig.thinkingLevel", "generationConfig.thinkingConfig.thinkingBudget"} {
		if v := gjson.Get(body, at); v.Exists() {
			out = append(out, at[strings.LastIndexByte(at, '.')+1:]+"="+v.String())
		}
	}
	return strings.Join(out, " ")
}

// levelled saves v as four providers, one an API, whose models think at low,
// medium and high, and makes a gateway key.
func heldAtLevels(t *testing.T, v *levelVendor) (id, secret string) {
	t.Helper()
	for _, p := range []provider.Provider{
		{ID: "c", Name: "C", Key: "k", Models: []string{"m1"}, Chat: v.URL + "/v1"},
		{ID: "r", Name: "R", Key: "k", Models: []string{"m1"}, Responses: v.URL + "/v1"},
		{ID: "a", Name: "A", Key: "k", Models: []string{"claude-opus-4-8"}, Anthropic: v.URL},
		{ID: "g", Name: "G", Key: "k", Models: []string{"gemini-4-argon"}, Gemini: v.URL + "/v1beta"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		if err := provider.SetModelEfforts(p.ID+"/"+p.Models[0], []string{"low", "medium", "high"}); err != nil {
			t.Fatal(err)
		}
	}
	keys, secrets := newCaller(t, "Held")
	return keys[0].ID, secrets[0]
}

func holdLevels(t *testing.T, id, lowest, highest string) {
	t.Helper()
	if _, err := access.Update("efforts-key", access.Change{Key: id, EffortMin: lowest, EffortMax: highest}); err != nil {
		t.Fatal(err)
	}
}

// levelClients are the APIs a client asks in, with a level each names.
var levelClients = []struct {
	name, path, body string // %[1]s the model, %[2]s the level
	bare             string // naming no level
}{
	{"Chat", "/v1/chat/completions", `{"model":"%[1]s","reasoning_effort":"%[2]s","messages":[{"role":"user","content":"hi"}]}`,
		`{"model":"%[1]s","messages":[{"role":"user","content":"hi"}]}`},
	{"Responses", "/v1/responses", `{"model":"%[1]s","reasoning":{"effort":"%[2]s","summary":"auto"},"input":"hi"}`,
		`{"model":"%[1]s","input":"hi"}`},
	{"Messages", "/v1/messages", `{"model":"%[1]s","max_tokens":64000,"thinking":{"type":"adaptive"},"output_config":{"effort":"%[2]s"},"messages":[{"role":"user","content":"hi"}]}`,
		`{"model":"%[1]s","max_tokens":64000,"messages":[{"role":"user","content":"hi"}]}`},
	{"Gemini", "/v1beta/models/%[1]s:generateContent", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":{"thinkingLevel":"%[2]s"}}}`,
		`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`},
	{"Ollama", "/api/chat", `{"model":"%[1]s","stream":false,"think":"%[2]s","messages":[{"role":"user","content":"hi"}]}`,
		`{"model":"%[1]s","stream":false,"messages":[{"role":"user","content":"hi"}]}`},
}

func levelBody(s, model, level string) string {
	if strings.Contains(s, "%[2]s") {
		return fmt.Sprintf(s, model, level)
	}
	if strings.Contains(s, "%[1]s") {
		return fmt.Sprintf(s, model)
	}
	return s
}

// Yi_timeL on X: a key held to a range of thinking levels has its requests
// go at one inside it, whatever API the client asks in and whatever API the
// model is served in. None is refused.
func TestKeyLevelsHoldEveryAPI(t *testing.T) {
	fresh(t)
	v := newLevelVendor(t)
	id, secret := heldAtLevels(t, v)
	h := New().Handler()
	models := []struct{ model, at string }{
		{"c/m1", "reasoning_effort"}, {"r/m1", "reasoning.effort"}, {"a/claude-opus-4-8", "output_config.effort"},
		{"g/gemini-4-argon", "generationConfig.thinkingConfig.thinkingLevel"}}
	for _, c := range levelClients {
		for _, m := range models {
			for _, k := range []struct{ lowest, highest, asked, want string }{
				{"", "", "high", "high"}, {"", "", "low", "low"},
				{"", "medium", "high", "medium"}, {"", "medium", "medium", "medium"}, {"", "medium", "low", "low"},
				{"medium", "", "low", "medium"}, {"medium", "", "high", "high"},
				{"medium", "medium", "low", "medium"}, {"medium", "medium", "high", "medium"},
			} {
				holdLevels(t, id, k.lowest, k.highest)
				for _, stream := range []bool{false, true} {
					path, body := levelBody(c.path, m.model, ""), levelBody(c.body, m.model, k.asked)
					switch {
					case !stream:
					case c.name == "Gemini":
						path = strings.Replace(path, ":generate", ":streamGenerate", 1)
					case c.name == "Ollama":
						body = strings.Replace(body, `"stream":false`, `"stream":true`, 1)
					default:
						body = strings.Replace(body, "{", `{"stream":true,`, 1)
					}
					name := fmt.Sprintf("%s to %s, stream %v, %q to %q, asked %s", c.name, m.model, stream, k.lowest, k.highest, k.asked)
					if w := keyDo(h, secret, "POST", path, body); w.Code != 200 {
						t.Fatalf("%s: %d %s", name, w.Code, w.Body)
					}
					ask := v.one(t)
					if got := strings.ToLower(gjson.Get(ask.body, m.at).String()); got != k.want {
						t.Errorf("%s: went at %q, want %q: %s", name, got, k.want, ask.body)
					}
				}
			}
		}
	}
}

// Thinking off is below every level: a key with a lowest has it on, at the
// lowest, and one with only a highest leaves it off. A level the model
// doesn't have goes at the nearest inside, and a request naming none is
// asked at the top only where the model would think above it by itself.
func TestKeyLevelsOffAndUnasked(t *testing.T) {
	fresh(t)
	v := newLevelVendor(t)
	id, secret := heldAtLevels(t, v)
	h := New().Handler()
	send := func(path, body string) string {
		t.Helper()
		if w := keyDo(h, secret, "POST", path, body); w.Code != 200 {
			t.Fatalf("%s %s: %d %s", path, body, w.Code, w.Body)
		}
		return strings.ToLower(wiresLevel(v.one(t).body))
	}
	for _, c := range levelClients {
		for _, m := range []struct{ model, low, top string }{
			// what each goes with off at a lowest of medium, and naming no
			// level at a highest of low
			{"c/m1", "reasoning_effort=medium", ""},
			{"r/m1", "effort=medium", ""},
			{"a/claude-opus-4-8", "effort=medium type=adaptive", ""},
			{"g/gemini-4-argon", "thinkinglevel=medium", "thinkinglevel=low"},
		} {
			off := levelBody(c.body, m.model, "none")
			switch c.name {
			case "Messages":
				off = strings.Replace(levelBody(c.bare, m.model, ""), `"messages"`, `"thinking":{"type":"disabled"},"messages"`, 1)
			case "Gemini":
				off = strings.Replace(c.bare, `]}]}`, `]}],"generationConfig":{"thinkingConfig":{"thinkingBudget":0}}}`, 1)
			case "Ollama":
				off = strings.Replace(levelBody(c.body, m.model, ""), `"think":""`, `"think":false`, 1)
			}
			path := levelBody(c.path, m.model, "")
			holdLevels(t, id, "", "")
			bare, wasOff := send(path, levelBody(c.bare, m.model, "")), send(path, off)
			// Ollama's think:false only hides the thoughts: the model isn't
			// told, so it is asked as naming no level is
			low, topped := m.low, wasOff
			if c.name == "Ollama" {
				if low = bare; wasOff != bare {
					t.Fatalf("Ollama's think:false went to %s as %q", m.model, wasOff)
				}
			}
			if wasOff == bare {
				topped = cmp.Or(m.top, bare)
			}
			holdLevels(t, id, "medium", "")
			if got := send(path, off); got != low {
				t.Errorf("%s to %s, off, lowest medium: %q, want %q", c.name, m.model, got, low)
			}
			holdLevels(t, id, "", "low")
			if got := send(path, off); got != topped {
				t.Errorf("%s to %s, off, highest low: %q, want %q", c.name, m.model, got, topped)
			}
			if got := send(path, levelBody(c.bare, m.model, "")); got != cmp.Or(m.top, bare) {
				t.Errorf("%s to %s, no level, highest low: %q, want %q", c.name, m.model, got, cmp.Or(m.top, bare))
			}
			holdLevels(t, id, "medium", "")
			if got := send(path, levelBody(c.bare, m.model, "")); got != bare {
				t.Errorf("%s to %s, no level, lowest medium: %q, want %q as with no range", c.name, m.model, got, bare)
			}
		}
	}
	// Levels the model doesn't have, "max" on one that stops at high: the
	// nearest it has inside the range, and its lowest where it has none
	// that low.
	for _, k := range []struct{ lowest, highest, asked, want string }{
		{"", "xhigh", "max", "high"}, {"xhigh", "", "low", "high"}, {"", "minimal", "high", "low"},
	} {
		holdLevels(t, id, k.lowest, k.highest)
		if got := send("/v1/chat/completions", levelBody(levelClients[0].body, "c/m1", k.asked)); got != "reasoning_effort="+k.want {
			t.Errorf("%q to %q, asked %s: %s, want %s", k.lowest, k.highest, k.asked, got, k.want)
		}
	}
}
