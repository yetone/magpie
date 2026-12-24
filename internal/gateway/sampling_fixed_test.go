package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// samplingNames are the sampling fields a vendor can fix.
var samplingNames = []string{"temperature", "top_p", "top_k", "presence_penalty", "frequency_penalty"}

// moonshotFixed is Moonshot's refusal of a field it fixes, word for word
// (#4495), as a relay in front of it passes it on.
func moonshotFixed(field, value string) string {
	return `{"error":{"message":"invalid ` + field + `: only ` + value + ` is allowed for this model","type":"invalid_request_error"}}`
}

// arkFixed is Volcengine Ark's (#4495).
func arkFixed(field, value string) string {
	return `{"error":{"code":"InvalidParameter","message":"Volcengine Ark: ` + "`" + field + "`" + ` only ` + value + ` is allowed for this model Request id: 021793393435561bb3fbf3dab","type":"invalid_request_error"}}`
}

// fixedVendor answers as a relay in front of vendors that fix some
// models' sampling: fixed has each such model's fields and the one value
// taken, in the order the vendor checks them, one named a refusal. It
// speaks Chat, Responses and Messages, streamed and whole.
type fixedVendor struct {
	t      *testing.T
	fixed  map[string][][2]string
	refuse func(field, value string) string
	// also refuses a body for something else, after the sampling
	also func(body []byte) string

	mu   sync.Mutex
	sent []string
}

func (v *fixedVendor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	v.mu.Lock()
	v.sent = append(v.sent, string(b))
	v.mu.Unlock()
	model := gjson.GetBytes(b, "model").String()
	refuse := func(reply string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, reply)
	}
	for _, f := range v.fixed[model] {
		if got := gjson.GetBytes(b, f[0]); got.Exists() && got.Raw != f[1] {
			refuse(v.refuse(f[0], f[1]))
			return
		}
	}
	if v.also != nil {
		if reply := v.also(b); reply != "" {
			refuse(reply)
			return
		}
	}
	stream := gjson.GetBytes(b, "stream").Bool() || strings.Contains(r.URL.Path, ":stream")
	w.Header().Set("Content-Type", map[bool]string{true: "text/event-stream", false: "application/json"}[stream])
	switch {
	case strings.Contains(r.URL.Path, "enerateContent"):
		geminiHello(w, stream)
	case strings.HasSuffix(r.URL.Path, "/messages") && stream:
		io.WriteString(w, sse(
			"event: message_start\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"`+model+`","content":[],"usage":{"input_tokens":1,"output_tokens":0}}}`,
			"event: content_block_start\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			"event: content_block_delta\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello"}}`,
			"event: content_block_stop\n"+`data: {"type":"content_block_stop","index":0}`,
			"event: message_delta\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
			"event: message_stop\n"+`data: {"type":"message_stop"}`))
	case strings.HasSuffix(r.URL.Path, "/messages"):
		io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"`+model+`","content":[{"type":"text","text":"hello"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
	case strings.HasSuffix(r.URL.Path, "/responses"):
		io.WriteString(w, sse(
			"event: response.output_text.delta\n"+`data: {"type":"response.output_text.delta","delta":"hello"}`,
			"event: response.completed\n"+`data: {"type":"response.completed","response":{"id":"r1","model":"`+model+`","status":"completed","usage":{"input_tokens":1,"output_tokens":1}}}`))
	case stream:
		io.WriteString(w, sse(
			`data: {"id":"c1","model":"`+model+`","choices":[{"index":0,"delta":{"content":"hello"},"finish_reason":null}]}`,
			`data: {"id":"c1","model":"`+model+`","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
			`data: [DONE]`))
	default:
		io.WriteString(w, `{"id":"c1","object":"chat.completion","model":"`+model+`","choices":[{"index":0,"message":{"role":"assistant","content":"1"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}`)
	}
}

// took is the bodies asked since the last look.
func (v *fixedVendor) took() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := v.sent
	v.sent = nil
	return out
}

// tookSampling is took as the sampling each body carried, "-" for none.
func (v *fixedVendor) tookSampling() string {
	var out []string
	for _, b := range v.took() {
		var had []string
		for _, f := range samplingNames {
			if got := gjson.Get(b, f); got.Exists() {
				had = append(had, f+"="+got.Raw)
			}
		}
		if len(had) == 0 {
			had = []string{"-"}
		}
		out = append(out, strings.Join(had, " "))
	}
	return strings.Join(out, " | ")
}

// fixedRelay is a relay the user added by its address, on one API, which
// v answers for: nothing magpie has says what its models take.
func fixedRelay(t *testing.T, proto provider.Protocol, v *fixedVendor, models ...string) *Server {
	t.Helper()
	fresh(t)
	v.t = t
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	p := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: models}
	switch proto {
	case provider.Chat:
		p.Chat = up.URL + "/v1"
	case provider.Responses:
		p.Responses = up.URL + "/v1"
	case provider.Anthropic:
		p.Anthropic = up.URL
	case provider.Gemini:
		p.Gemini = up.URL + "/v1beta"
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	return New()
}

// fixedAsk is a streamed request for model with sampling (JSON members)
// on the API path is.
func fixedAsk(path, model, sampling string) string {
	switch path {
	case "/v1/responses":
		return `{"model":"` + model + `",` + sampling + `,"input":"hi","stream":true}`
	case "/v1/messages":
		return `{"model":"` + model + `","max_tokens":100,` + sampling + `,"messages":[{"role":"user","content":"hi"}],"stream":true}`
	}
	return `{"model":"` + model + `",` + sampling + `,"messages":[{"role":"user","content":"hi"}],"stream":true}`
}

// heliar126 on X: Kimi K3.2 Flash takes temperature at one value and an
// agent's own failed every request. Behind a relay nothing says so before
// the refusal does, so the request is asked again at the value it names
// (only_sampling.go), on every API the relay speaks and the client does,
// before the client hears anything, and the next one says it from the
// start. The relay's other model, which takes them, keeps both.
func TestFixedSamplingAskedAgain(t *testing.T) {
	for _, words := range []struct {
		name   string
		refuse func(field, value string) string
	}{{"moonshot", moonshotFixed}, {"ark", arkFixed}} {
		for _, proto := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
			for _, path := range []string{"/v1/chat/completions", "/v1/responses", "/v1/messages"} {
				t.Run(fmt.Sprintf("%s/%s%s", words.name, proto, path), func(t *testing.T) {
					v := &fixedVendor{refuse: words.refuse, fixed: map[string][][2]string{
						"kimi-k3.2-flash": {{"temperature", "1"}, {"top_p", "0.95"}}}}
					s := fixedRelay(t, proto, v, "kimi-k3.2-flash", "glm-5.3")
					ask := func(model string) {
						t.Helper()
						if code, reply := sampledAsk(t, s, path, fixedAsk(path, "relay/"+model, `"temperature":0.3,"top_p":0.8`)); code != 200 || !strings.Contains(reply, "hello") || strings.Contains(reply, "is allowed") {
							t.Fatalf("%s: %d %s", model, code, reply)
						}
					}
					taken, first := "temperature=0.3 top_p=0.8", "temperature=0.3 top_p=0.8 | temperature=1 top_p=0.8 | temperature=1 top_p=0.95"
					then := "temperature=1 top_p=0.95"
					if proto == provider.Anthropic && path != "/v1/messages" {
						// a request translated to Messages names one of the
						// two, as Claude wants
						taken, first, then = "temperature=0.3", "temperature=0.3 | temperature=1", "temperature=1"
					}
					ask("kimi-k3.2-flash")
					if got := v.tookSampling(); got != first {
						t.Errorf("first request sent %q, want %q", got, first)
					}
					ask("kimi-k3.2-flash")
					if got := v.tookSampling(); got != then {
						t.Errorf("second request sent %q, want %q", got, then)
					}
					ask("glm-5.3")
					if got := v.tookSampling(); got != taken {
						t.Errorf("the relay's other model was sent %q, want %q", got, taken)
					}
				})
			}
		}
	}
}

// Only what is refused changes: the fields a server takes are sent as they
// came, in the first try after the refusal and from then on. The refused
// one goes at the value named, or is left out when no server takes it at
// that (a top_p or top_k of 0).
func TestFixedSamplingChangesOnlyTheFieldRefused(t *testing.T) {
	values := map[string]string{"temperature": "0.3", "top_p": "0.8", "top_k": "20", "presence_penalty": "0.5", "frequency_penalty": "0.4"}
	for _, proto := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
		for _, field := range samplingNames {
			t.Run(fmt.Sprintf("%s/%s", proto, field), func(t *testing.T) {
				v := &fixedVendor{refuse: moonshotFixed, fixed: map[string][][2]string{"kimi-k3.2-flash": {{field, "0"}}}}
				s := fixedRelay(t, proto, v, "kimi-k3.2-flash")
				var all, kept, members []string
				for _, f := range samplingNames {
					members = append(members, `"`+f+`":`+values[f])
					all = append(all, f+"="+values[f])
					switch {
					case f != field:
						kept = append(kept, f+"="+values[f])
					case f != "top_p" && f != "top_k":
						kept = append(kept, f+"=0")
					}
				}
				path := map[provider.Protocol]string{provider.Chat: "/v1/chat/completions", provider.Responses: "/v1/responses", provider.Anthropic: "/v1/messages"}[proto]
				body := fixedAsk(path, "relay/kimi-k3.2-flash", strings.Join(members, ","))
				if code, reply := sampledAsk(t, s, path, body); code != 200 {
					t.Fatalf("%d %s", code, reply)
				}
				if got, want := v.tookSampling(), strings.Join(all, " ")+" | "+strings.Join(kept, " "); got != want {
					t.Errorf("sent %q, want %q", got, want)
				}
				sampledAsk(t, s, path, body)
				if got, want := v.tookSampling(), strings.Join(kept, " "); got != want {
					t.Errorf("then sent %q, want %q", got, want)
				}
			})
		}
	}
}

// What is read as a server fixing a field, and what isn't: a range or a
// list of values is the value's refusal (#9114), and Anthropic's rule on
// temperature while a Claude thinks is about the thinking.
func TestFixedSamplingRead(t *testing.T) {
	request := []byte(`{"model":"kimi-k3.2-flash","temperature":0.1,"top_p":0.8,"top_k":20,"presence_penalty":0.5}`)
	for _, tt := range []struct {
		name, reply string
		want        []string
	}{
		{"moonshot", moonshotFixed("temperature", "1"), []string{"temperature"}},
		{"moonshot thinking off", moonshotFixed("temperature", "0.6"), []string{"temperature"}},
		{"moonshot top_p", moonshotFixed("top_p", "0.95"), []string{"top_p"}},
		{"moonshot penalty", moonshotFixed("presence_penalty", "0"), []string{"presence_penalty"}},
		{"ark", arkFixed("temperature", "1"), []string{"temperature"}},
		{"in a relay's prose", `upstream 400: {"error":{"message":"invalid temperature: only 1 is allowed for this model"}}`, []string{"temperature"}},
		{"in a relay's JSON", `{"error":{"message":"bad_response_status_code: {\"error\":{\"message\":\"\"temperature\" only 1 is allowed for this model\"}}"}}`, []string{"temperature"}},
		{"claude", "{\"error\":{\"message\":\"`temperature` is deprecated for this model.\"}}", []string{"temperature", "top_p", "top_k"}},
		{"not sent", moonshotFixed("frequency_penalty", "0"), nil},
		{"range", outOfRangeTemperature, nil},
		{"range in Moonshot's words", moonshotFixed("temperature", "0 to 1"), nil},
		{"list", moonshotFixed("temperature", "0.6 or 1"), nil},
		{"another field", moonshotFixed("max_temperature", "1"), nil},
		{"thinking", "{\"error\":{\"message\":\"`temperature` may only be set to 1 when thinking is enabled or in adaptive mode.\"}}", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := refusedSampling(400, []byte(tt.reply), request); !slices.Equal(got, tt.want) {
				t.Errorf("refused %v, want %v", got, tt.want)
			}
			if got := refusedSampling(429, []byte(tt.reply), request); got != nil {
				t.Errorf("a 429 refused %v", got)
			}
		})
	}
}

// A Messages relay names one fault at a time: sampling it fixes and then
// thinking turned off, or the other way round, both answered before the
// client hears of either. What it refused while thinking was off says
// nothing of a turn that thinks, whose value goes until it is refused too.
func TestFixedSamplingBesideThinkingRefused(t *testing.T) {
	for _, samplingFirst := range []bool{true, false} {
		t.Run(fmt.Sprint(samplingFirst), func(t *testing.T) {
			v := &fixedVendor{refuse: moonshotFixed}
			noThinkingOff := func(b []byte) string {
				if gjson.GetBytes(b, "thinking.type").String() == "disabled" {
					return `{"error":{"type":"invalid_request_error","message":"\"thinking.type.disabled\" is not supported for this model."}}`
				}
				return ""
			}
			fixed := func(b []byte) string {
				if at := gjson.GetBytes(b, "temperature"); at.Exists() && at.Num != 1 && gjson.GetBytes(b, "thinking.type").String() != "enabled" {
					return moonshotFixed("temperature", "1")
				}
				return ""
			}
			v.also = func(b []byte) string {
				order := []func([]byte) string{fixed, noThinkingOff}
				if !samplingFirst {
					order[0], order[1] = order[1], order[0]
				}
				for _, f := range order {
					if reply := f(b); reply != "" {
						return reply
					}
				}
				return ""
			}
			s := fixedRelay(t, provider.Anthropic, v, "kimi-k3.2-flash")
			off := fixedAsk("/v1/messages", "relay/kimi-k3.2-flash", `"temperature":0.3,"thinking":{"type":"disabled"}`)
			if code, reply := sampledAsk(t, s, "/v1/messages", off); code != 200 {
				t.Fatalf("%d %s", code, reply)
			}
			got := v.took()
			if last := got[len(got)-1]; len(got) > 4 || gjson.Get(last, "temperature").Raw != "1" || gjson.Get(last, "thinking.type").String() == "disabled" {
				t.Errorf("sent %q, want what each refusal asks", got)
			}
			on := fixedAsk("/v1/messages", "relay/kimi-k3.2-flash", `"temperature":0.3,"thinking":{"type":"enabled","budget_tokens":2000}`)
			if code, reply := sampledAsk(t, s, "/v1/messages", on); code != 200 {
				t.Fatalf("%d %s", code, reply)
			}
			if got := v.tookSampling(); got != "temperature=0.3" {
				t.Errorf("a turn that thinks was sent %q, want its temperature", got)
			}
		})
	}
}

// A model the provider's own list says takes no temperature goes without
// from the first request on Messages too, relayed and translated, as on
// Chat and Responses: MiniMax fixes it on its Anthropic endpoint, where
// its presets are asked, and models.dev says so. A model the list says
// takes one keeps it, and so does the same model at a relay whose list
// says nothing.
func TestListedFixedSamplingOnMessages(t *testing.T) {
	v := &fixedVendor{refuse: moonshotFixed}
	s := fixedRelay(t, provider.Anthropic, v, "MiniMax-M4", "MiniMax-M2.7")
	writeCatalog(t, `{"minimax":{"id":"minimax","name":"MiniMax","models":{
	  "MiniMax-M4":{"id":"MiniMax-M4","name":"MiniMax M4","reasoning":true,"temperature":false},
	  "MiniMax-M2.7":{"id":"MiniMax-M2.7","name":"MiniMax M2.7","reasoning":true,"temperature":true}}}}`)
	relay, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	listed := *relay
	listed.ID, listed.Name, listed.Catalog = "listed", "Listed", "minimax"
	if err := provider.Save(listed); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		model string
		taken bool
	}{
		{"listed/MiniMax-M4", false},
		{"listed/MiniMax-M2.7", true},
		{"relay/MiniMax-M4", true},
	} {
		for _, path := range []string{"/v1/messages", "/v1/chat/completions", "/v1/responses"} {
			t.Run(c.model+path, func(t *testing.T) {
				if code, reply := sampledAsk(t, s, path, fixedAsk(path, c.model, `"temperature":0.3,"top_p":0.8`)); code != 200 {
					t.Fatalf("%d %s", code, reply)
				}
				want := "-"
				switch {
				case c.taken && path == "/v1/messages":
					want = "temperature=0.3 top_p=0.8"
				case c.taken: // translated, Messages gets one of the two
					want = "temperature=0.3"
				}
				if got := v.tookSampling(); got != want {
					t.Errorf("sent %q, want %q", got, want)
				}
			})
		}
	}
}

// magpie's own requests go the same way: the routing classifier's
// temperature 0 to a relay's Kimi is refused once, and the next goes at
// the value it takes.
func TestOwnSamplingFixedAskedAgain(t *testing.T) {
	v := &fixedVendor{refuse: moonshotFixed, fixed: map[string][][2]string{"kimi-k3.2-flash": {{"temperature", "1"}}}}
	s := fixedRelay(t, provider.Chat, v, "kimi-k3.2-flash")
	for _, want := range []string{"temperature=0 | temperature=1", "temperature=1"} {
		got, err := s.askClassifier("relay/kimi-k3.2-flash", []string{"code", "chat"}, before{}, false, "hi")
		if err != nil || got.Intent != "code" {
			t.Fatalf("%+v %v", got, err)
		}
		if sent := v.tookSampling(); sent != want {
			t.Errorf("sent %q, want %q", sent, want)
		}
	}
}

// A plugin's model whose vendor fixes temperature is asked again at its
// value, and its other model keeps the client's.
func TestPluginFixedSamplingAskedAgain(t *testing.T) {
	t.Setenv("FAKE_OFF", "1")
	v := &fixedVendor{t: t, refuse: moonshotFixed, fixed: map[string][][2]string{"fake-1": {{"temperature", "1"}}}}
	pid := besideFake(t, "opencode-zen-free", v)
	s := New()
	for _, c := range []struct{ path, model, want string }{
		{"/v1/chat/completions", "fake-1", "temperature=0.3 | temperature=1"},
		{"/v1/messages", "fake-1", "temperature=1"},
		{"/v1/chat/completions", "fake-on", "temperature=0.3"},
	} {
		v.took()
		if code, reply := sampledAsk(t, s, c.path, fixedAsk(c.path, pid+"/"+c.model, `"temperature":0.3`)); code != 200 {
			t.Fatalf("%s: %d %s", c.model, code, reply)
		}
		if got := v.tookSampling(); got != c.want {
			t.Errorf("%s on %s sent %q, want %q", c.model, c.path, got, c.want)
		}
	}
}

// Kimi's servers fix the penalties too, on the models they fix
// temperature on ("presence_penalty=0, and frequency_penalty=0 are fixed;
// omit them from requests"). Ark's docs say nothing of them, and a model
// that takes a range, or a relay's, keeps all four.
func TestKimiLockedPenalties(t *testing.T) {
	const sampling = `"temperature":0.3,"top_p":0.8,"presence_penalty":0.5,"frequency_penalty":0.4`
	for _, c := range []struct {
		name, model, want string
		p                 provider.Provider
	}{
		{"moonshot", "kimi-k3.1-pro", `{"model":"kimi-k3.1-pro","n":1}`, provider.Provider{ID: "a", Chat: "https://api.moonshot.cn/v1"}},
		{"kimi code", "k3.2-flash", `{"model":"k3.2-flash","n":1}`, provider.Provider{ID: "b", Chat: "https://api.kimi.com/coding/v1"}},
		{"ark", "kimi-k3.2-flash", `{"frequency_penalty":0.4,"model":"kimi-k3.2-flash","n":1,"presence_penalty":0.5}`, provider.Provider{ID: "c", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3"}},
		{"a range", "moonshot-v1-8k", `{"model":"moonshot-v1-8k",` + sampling + `,"n":1}`, provider.Provider{ID: "d", Chat: "https://api.moonshot.cn/v1"}},
		{"a relay", "kimi-k3.2-flash", `{"model":"kimi-k3.2-flash",` + sampling + `,"n":1}`, provider.Provider{ID: "e", Chat: "https://relay.example/v1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := string(kimiLockedSampling(c.p, provider.Chat, []byte(`{"model":"`+c.model+`",`+sampling+`,"n":1}`))); got != c.want {
				t.Errorf("sent %s, want %s", got, c.want)
			}
		})
	}
}

// Models that take the sampling they are sent get the request they got
// before any of this, byte for byte, on each API: the bodies here are what
// magpie sent at 9d2e293f9e.
func TestSamplingTakenGoesAsItWent(t *testing.T) {
	for _, proto := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
		for _, model := range []string{"gpt-4.1", "claude-haiku-4-5", "deepseek-v4.1-flash"} {
			for _, path := range []string{"/v1/chat/completions", "/v1/responses", "/v1/messages"} {
				name := fmt.Sprintf("%s/%s%s", proto, model, path)
				t.Run(name, func(t *testing.T) {
					v := &fixedVendor{refuse: moonshotFixed}
					s := fixedRelay(t, proto, v, model)
					if code, reply := sampledAsk(t, s, path, fixedAsk(path, "relay/"+model, `"temperature":0.3,"top_p":0.8`)); code != 200 {
						t.Fatalf("%d %s", code, reply)
					}
					got := v.took()
					want := sentBefore[name]
					if len(got) != 1 || got[0] != want {
						b, _ := json.Marshal(got)
						t.Errorf("sent %s\nwant %s", b, want)
					}
				})
			}
		}
	}
}

// sentBefore is TestSamplingTakenGoesAsItWent's bodies.
var sentBefore = map[string]string{
	"chat/gpt-4.1/v1/chat/completions":                  `{"model":"gpt-4.1","temperature":0.3,"top_p":0.8,"messages":[{"role":"user","content":"hi"}],"stream":true}`,
	"chat/gpt-4.1/v1/responses":                         `{"messages":[{"content":"hi","role":"user"}],"model":"gpt-4.1","prompt_cache_key":"d0c9d795-a36f-be73-74c2-70b82e693633","stream":true,"stream_options":{"include_usage":true},"temperature":0.3,"top_p":0.8}`,
	"chat/gpt-4.1/v1/messages":                          `{"max_tokens":100,"messages":[{"content":"hi","role":"user"}],"model":"gpt-4.1","prompt_cache_key":"d0c9d795-a36f-be73-74c2-70b82e693633","stream":true,"stream_options":{"include_usage":true},"temperature":0.3,"top_p":0.8}`,
	"chat/claude-haiku-4-5/v1/chat/completions":         `{"model":"claude-haiku-4-5","temperature":0.3,"top_p":0.8,"messages":[{"role":"user","content":"hi"}],"stream":true}`,
	"chat/claude-haiku-4-5/v1/responses":                `{"messages":[{"content":"hi","role":"user"}],"model":"claude-haiku-4-5","prompt_cache_key":"d0c9d795-a36f-be73-74c2-70b82e693633","stream":true,"stream_options":{"include_usage":true},"temperature":0.3,"top_p":0.8}`,
	"chat/claude-haiku-4-5/v1/messages":                 `{"max_tokens":100,"messages":[{"content":"hi","role":"user"}],"model":"claude-haiku-4-5","prompt_cache_key":"d0c9d795-a36f-be73-74c2-70b82e693633","stream":true,"stream_options":{"include_usage":true},"temperature":0.3,"top_p":0.8}`,
	"chat/deepseek-v4.1-flash/v1/chat/completions":      `{"model":"deepseek-v4.1-flash","temperature":0.3,"top_p":0.8,"messages":[{"role":"user","content":"hi"}],"stream":true}`,
	"chat/deepseek-v4.1-flash/v1/responses":             `{"messages":[{"content":"hi","role":"user"}],"model":"deepseek-v4.1-flash","prompt_cache_key":"d0c9d795-a36f-be73-74c2-70b82e693633","stream":true,"stream_options":{"include_usage":true},"temperature":0.3,"top_p":0.8}`,
	"chat/deepseek-v4.1-flash/v1/messages":              `{"max_tokens":100,"messages":[{"content":"hi","role":"user"}],"model":"deepseek-v4.1-flash","prompt_cache_key":"d0c9d795-a36f-be73-74c2-70b82e693633","stream":true,"stream_options":{"include_usage":true},"temperature":0.3,"top_p":0.8}`,
	"responses/gpt-4.1/v1/chat/completions":             `{"input":[{"content":[{"text":"hi","type":"input_text"}],"role":"user","type":"message"}],"model":"gpt-4.1","prompt_cache_key":"d0c9d795-a36f-be73-74c2-70b82e693633","store":false,"stream":true,"temperature":0.3,"top_p":0.8}`,
	"responses/gpt-4.1/v1/responses":                    `{"model":"gpt-4.1","temperature":0.3,"top_p":0.8,"input":"hi","stream":true}`,
	"responses/gpt-4.1/v1/messages":                     `{"input":[{"content":[{"text":"hi","type":"input_text"}],"role":"user","type":"message"}],"max_output_tokens":100,"model":"gpt-4.1","prompt_cache_key":"d0c9d795-a36f-be73-74c2-70b82e693633","store":false,"stream":true,"temperature":0.3,"top_p":0.8}`,
	"responses/claude-haiku-4-5/v1/chat/completions":    `{"input":[{"content":[{"text":"hi","type":"input_text"}],"role":"user","type":"message"}],"model":"claude-haiku-4-5","prompt_cache_key":"d0c9d795-a36f-be73-74c2-70b82e693633","store":false,"stream":true,"temperature":0.3,"top_p":0.8}`,
	"responses/claude-haiku-4-5/v1/responses":           `{"model":"claude-haiku-4-5","temperature":0.3,"top_p":0.8,"input":"hi","stream":true}`,
	"responses/claude-haiku-4-5/v1/messages":            `{"input":[{"content":[{"text":"hi","type":"input_text"}],"role":"user","type":"message"}],"max_output_tokens":100,"model":"claude-haiku-4-5","prompt_cache_key":"d0c9d795-a36f-be73-74c2-70b82e693633","store":false,"stream":true,"temperature":0.3,"top_p":0.8}`,
	"responses/deepseek-v4.1-flash/v1/chat/completions": `{"input":[{"content":[{"text":"hi","type":"input_text"}],"role":"user","type":"message"}],"model":"deepseek-v4.1-flash","prompt_cache_key":"d0c9d795-a36f-be73-74c2-70b82e693633","store":false,"stream":true,"temperature":0.3,"top_p":0.8}`,
	"responses/deepseek-v4.1-flash/v1/responses":        `{"model":"deepseek-v4.1-flash","temperature":0.3,"top_p":0.8,"input":"hi","stream":true}`,
	"responses/deepseek-v4.1-flash/v1/messages":         `{"input":[{"content":[{"text":"hi","type":"input_text"}],"role":"user","type":"message"}],"max_output_tokens":100,"model":"deepseek-v4.1-flash","prompt_cache_key":"d0c9d795-a36f-be73-74c2-70b82e693633","store":false,"stream":true,"temperature":0.3,"top_p":0.8}`,
	"anthropic/gpt-4.1/v1/chat/completions":             `{"max_tokens":16384,"messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}],"model":"gpt-4.1","stream":true,"temperature":0.3}`,
	"anthropic/gpt-4.1/v1/responses":                    `{"max_tokens":16384,"messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}],"model":"gpt-4.1","stream":true,"temperature":0.3}`,
	"anthropic/gpt-4.1/v1/messages":                     `{"model":"gpt-4.1","max_tokens":100,"temperature":0.3,"top_p":0.8,"messages":[{"role":"user","content":"hi"}],"stream":true,"thinking":{"type":"disabled"}}`,
	"anthropic/claude-haiku-4-5/v1/chat/completions":    `{"max_tokens":16384,"messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}],"model":"claude-haiku-4-5","stream":true,"temperature":0.3}`,
	"anthropic/claude-haiku-4-5/v1/responses":           `{"max_tokens":16384,"messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"ttl":"1h","type":"ephemeral"}}]}],"model":"claude-haiku-4-5","stream":true,"temperature":0.3}`,
	"anthropic/claude-haiku-4-5/v1/messages":            `{"model":"claude-haiku-4-5","max_tokens":100,"temperature":0.3,"top_p":0.8,"messages":[{"role":"user","content":"hi"}],"stream":true}`,
	"anthropic/deepseek-v4.1-flash/v1/chat/completions": `{"max_tokens":16384,"messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}],"model":"deepseek-v4.1-flash","stream":true,"temperature":0.3}`,
	"anthropic/deepseek-v4.1-flash/v1/responses":        `{"max_tokens":16384,"messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}],"model":"deepseek-v4.1-flash","stream":true,"temperature":0.3}`,
	"anthropic/deepseek-v4.1-flash/v1/messages":         `{"model":"deepseek-v4.1-flash","max_tokens":100,"temperature":0.3,"top_p":0.8,"messages":[{"role":"user","content":"hi"}],"stream":true,"thinking":{"type":"disabled"}}`,
}
