package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// arkOnly is Volcengine Ark's refusal of a request that doesn't carry
// field at the one value it takes, word for word (#5877).
func arkOnly(field, value string) string {
	return "{\"error\":{\"type\":\"invalid_request_error\",\"message\":\"`" + field + "` only " + value + " is allowed for this model\"}}"
}

// atSampling is the value a body on any API asks a sampling field at, ""
// when it leaves it out.
func atSampling(b []byte, field string) string {
	if gc := gjson.GetBytes(b, "contents"); gc.Exists() {
		field = "generationConfig." + geminiSampling[field]
	}
	return gjson.GetBytes(b, field).Raw
}

// thinksIn is whether a body on any API leaves thinking on.
func thinksIn(b []byte) bool {
	return gjson.GetBytes(b, "thinking.type").String() != "disabled" &&
		gjson.GetBytes(b, "reasoning.effort").String() != "none" &&
		gjson.GetBytes(b, "generationConfig.thinkingConfig.thinkingBudget").Raw != "0"
}

// arkKimi refuses as Ark's kimi-k3.1-pro does (#5877): with thinking off a
// request must say temperature 0.6, and one that leaves it out, or says
// null or 1, is turned away; while it thinks it may be left out, or be 1.
func arkKimi(b []byte) string {
	at := atSampling(b, "temperature")
	switch {
	case !thinksIn(b) && at != "0.6":
		return arkOnly("temperature", "0.6")
	case thinksIn(b) && at != "" && at != "1":
		return arkOnly("temperature", "1")
	}
	return ""
}

// tookAt is the temperature of each body asked since the last look, "-"
// for one that leaves it out.
func (v *fixedVendor) tookAt() string {
	var out []string
	for _, b := range v.took() {
		at := atSampling([]byte(b), "temperature")
		if at == "" {
			at = "-"
		}
		out = append(out, at)
	}
	return strings.Join(out, " | ")
}

// onlyAsk is a client's request on proto's own API, with thinking off or
// on, temperature at (a JSON value, "" to leave it out), streamed or not.
func onlyAsk(proto provider.Protocol, model, at string, off, stream bool) (path, body string) {
	member := func(name string) string {
		if at == "" {
			return ""
		}
		return `"` + name + `":` + at + `,`
	}
	thinking := map[bool]string{true: `"thinking":{"type":"disabled"}`, false: `"thinking":{"type":"enabled","budget_tokens":2000}`}[off]
	tail := fmt.Sprintf(`,"stream":%v}`, stream)
	switch proto {
	case provider.Responses:
		effort := map[bool]string{true: "none", false: "high"}[off]
		return "/v1/responses", `{"model":"` + model + `",` + member("temperature") + `"reasoning":{"effort":"` + effort + `"},"input":"hi"` + tail
	case provider.Anthropic:
		return "/v1/messages", `{"model":"` + model + `","max_tokens":4000,` + member("temperature") + thinking + `,"messages":[{"role":"user","content":"hi"}]` + tail
	case provider.Gemini:
		budget := map[bool]string{true: "0", false: "2000"}[off]
		verb := map[bool]string{true: ":streamGenerateContent?alt=sse", false: ":generateContent"}[stream]
		return "/v1beta/models/" + model + verb, `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{` + member("temperature") + `"thinkingConfig":{"thinkingBudget":` + budget + `}}}`
	}
	return "/v1/chat/completions", `{"model":"` + model + `",` + member("temperature") + thinking + `,"messages":[{"role":"user","content":"hi"}]` + tail
}

// #5877 (dake2482): Ark's kimi-k3.1-pro with thinking off takes temperature
// 0.6 said, and answers a request without it 400, so leaving a refused
// temperature out failed every one. The value the refusal names is what it
// is asked at, once, before the client hears anything, on every API that
// carries the field, streamed and whole; the next request says it from the
// start. While the model thinks it is asked at 1, and a request that leaves
// the field out, which it takes then, goes on without.
func TestOnlySamplingAskedAgainAtIt(t *testing.T) {
	for _, proto := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic, provider.Gemini} {
		for _, stream := range []bool{true, false} {
			for _, c := range []struct {
				name, at    string
				off         bool
				first, next string
			}{
				{"off, left out", "", true, "- | 0.6", "0.6"},
				{"off, at null", "null", true, "null | 0.6", "0.6"},
				{"off, at 1", "1", true, "1 | 0.6", "0.6"},
				{"off, at it", "0.6", true, "0.6", "0.6"},
				{"on, left out", "", false, "-", "-"},
				{"on, at 1", "1", false, "1", "1"},
				{"on, at 0.3", "0.3", false, "0.3 | 1", "1"},
			} {
				if proto == provider.Gemini && c.at == "null" {
					continue // Gemini's clients leave a field out
				}
				if proto == provider.Gemini && !stream && c.off {
					// a whole reply is read from a streamed one, translated,
					// and a translation doesn't carry a budget of 0
					continue
				}
				t.Run(fmt.Sprintf("%s/stream=%v/%s", proto, stream, c.name), func(t *testing.T) {
					v := &fixedVendor{also: arkKimi}
					s := fixedRelay(t, proto, v, "kimi-k3.1-pro")
					path, body := onlyAsk(proto, "relay/kimi-k3.1-pro", c.at, c.off, stream)
					for i, want := range []string{c.first, c.next} {
						if code, reply := sampledAsk(t, s, path, body); code != 200 || strings.Contains(reply, "is allowed") {
							t.Fatalf("%d %s, sent %s", code, reply, v.tookAt())
						}
						if got := v.tookAt(); got != want {
							t.Errorf("request %d asked at %q, want %q", i+1, got, want)
						}
					}
				})
			}
		}
	}
}

// ZCode's own request in #5877, to a routing group whose member is Ark's
// Coding Plan: effort max, and nothing said of thinking or temperature.
// magpie says thinking is off for it (thinkingOffUnlessAsked), which is
// what Ark wants 0.6 with. The same request saying it itself, by the
// model's own name, goes the same way.
func TestOnlySamplingArkFromZCode(t *testing.T) {
	const zcode = `{"model":"group/kimi-k3","max_tokens":128000,"output_config":{"effort":"max"},"messages":[{"role":"user","content":"Reply OK."}],"stream":true}`
	off := strings.NewReplacer("group/kimi-k3", "ark/kimi-k3.1-pro", `"messages"`, `"thinking":{"type":"disabled"},"messages"`).Replace(zcode)
	for _, body := range []string{zcode, off, strings.Replace(zcode, `"stream":true`, `"stream":false`, 1)} {
		s, u := arkSetup(t, provider.Provider{ID: "ark", Name: "Ark", Key: "k", Anthropic: "http://ark.cn-beijing.volces.com/api/coding", Models: []string{"kimi-k3.1-pro"}})
		if err := provider.SaveGroup(provider.Group{ID: "kimi-k3", Name: "kimi-k3", Members: []string{"ark/kimi-k3.1-pro"}}); err != nil {
			t.Fatal(err)
		}
		u.refuse = func(b string) (int, string) {
			if refusal := arkKimi([]byte(b)); refusal != "" {
				return 400, refusal
			}
			return 0, ""
		}
		for i, want := range []string{"- 0.6", "- 0.6 0.6"} {
			if code, reply := sampledAsk(t, s, "/v1/messages", body); code != 200 {
				t.Fatalf("%s: %d %s", body, code, reply)
			}
			var at []string
			for _, b := range u.all("/api/coding/v1/messages") {
				if gjson.Get(b, "thinking.type").String() != "disabled" {
					t.Errorf("thinking isn't off: %s", b)
				}
				one := atSampling([]byte(b), "temperature")
				if one == "" {
					one = "-"
				}
				at = append(at, one)
			}
			if got := strings.Join(at, " "); got != want {
				t.Errorf("%s: after request %d asked at %q, want %q", body, i+1, got, want)
			}
		}
	}
}

// Every client API over every API the vendor speaks, translated or not, by
// name or in a routing group: a vendor that wants the value said gets it.
func TestOnlySamplingOnEveryRoute(t *testing.T) {
	wants := func(b []byte) string {
		if atSampling(b, "temperature") != "0.6" {
			return arkOnly("temperature", "0.6")
		}
		return ""
	}
	for _, proto := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic, provider.Gemini} {
		for _, path := range []string{"/v1/chat/completions", "/v1/responses", "/v1/messages"} {
			for _, model := range []string{"relay/kimi-k3.1-pro", "group/grouped"} {
				for _, sampling := range []string{`"n":1`, `"temperature":0.3`} {
					t.Run(fmt.Sprintf("%s%s/%s/%s", proto, path, model, sampling), func(t *testing.T) {
						v := &fixedVendor{also: wants}
						s := fixedRelay(t, proto, v, "kimi-k3.1-pro")
						if err := provider.SaveGroup(provider.Group{ID: "grouped", Name: "grouped", Members: []string{"relay/kimi-k3.1-pro"}}); err != nil {
							t.Fatal(err)
						}
						first := map[bool]string{true: "0.3 | 0.6", false: "- | 0.6"}[strings.Contains(sampling, "temperature")]
						for i, want := range []string{first, "0.6"} {
							if code, reply := sampledAsk(t, s, path, fixedAsk(path, model, sampling)); code != 200 || !strings.Contains(reply, "hello") {
								t.Fatalf("%d %s, asked at %s", code, reply, v.tookAt())
							}
							if got := v.tookAt(); got != want {
								t.Errorf("request %d asked at %q, want %q", i+1, got, want)
							}
						}
					})
				}
			}
		}
	}
}

// What was learned is one provider's, one model's and one thinking
// setting's: another vendor of the model, the relay's other model and the
// same one while it thinks are asked as the request came.
func TestOnlySamplingLearnedForOneAlone(t *testing.T) {
	v := &fixedVendor{also: arkKimi}
	s := fixedRelay(t, provider.Anthropic, v, "kimi-k3.1-pro", "glm-5.3")
	relay, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	other := *relay
	other.ID, other.Name = "other", "Other"
	if err := provider.Save(other); err != nil {
		t.Fatal(err)
	}
	ask := func(model string, off bool) string {
		t.Helper()
		path, body := onlyAsk(provider.Anthropic, model, "", off, true)
		if code, reply := sampledAsk(t, s, path, body); code != 200 {
			t.Fatalf("%s: %d %s", model, code, reply)
		}
		return v.tookAt()
	}
	for _, c := range []struct {
		model string
		off   bool
		want  string
	}{
		{"relay/kimi-k3.1-pro", true, "- | 0.6"},
		{"relay/kimi-k3.1-pro", false, "-"},
		{"relay/kimi-k3.1-pro", true, "0.6"},
		{"other/kimi-k3.1-pro", true, "- | 0.6"},
		{"relay/glm-5.3", true, "- | 0.6"},
	} {
		if got := ask(c.model, c.off); got != c.want {
			t.Errorf("%s (off %v) asked at %q, want %q", c.model, c.off, got, c.want)
		}
	}
}

// A server that takes one value, or none said, as Moonshot's: the value is
// put in a request that carries another, and one that leaves the field out
// goes as it came, byte for byte.
func TestOnlySamplingLeftOutStaysOut(t *testing.T) {
	v := &fixedVendor{refuse: moonshotFixed, fixed: map[string][][2]string{"kimi-k3.2-flash": {{"temperature", "1"}}}}
	s := fixedRelay(t, provider.Chat, v, "kimi-k3.2-flash")
	const bare = `{"model":"kimi-k3.2-flash","messages":[{"role":"user","content":"hi"}],"stream":true}`
	for _, want := range []string{"0.3 | 1", "1"} {
		if code, reply := sampledAsk(t, s, "/v1/chat/completions", fixedAsk("/v1/chat/completions", "relay/kimi-k3.2-flash", `"temperature":0.3`)); code != 200 {
			t.Fatalf("%d %s", code, reply)
		}
		if got := v.tookAt(); got != want {
			t.Errorf("asked at %q, want %q", got, want)
		}
	}
	if code, reply := sampledAsk(t, s, "/v1/chat/completions", strings.Replace(bare, "kimi", "relay/kimi", 1)); code != 200 {
		t.Fatalf("%d %s", code, reply)
	}
	if got := v.took(); len(got) != 1 || got[0] != bare {
		t.Errorf("sent %q, want %s", got, bare)
	}
}

// What a server takes can change. A refusal of the value magpie put in
// forgets it: another one it names is asked at, and in words that name
// none the request is asked once as it came.
func TestOnlySamplingForgotten(t *testing.T) {
	refusal := arkOnly("temperature", "0.6")
	takes := "0.6"
	v := &fixedVendor{also: func(b []byte) string {
		if at := atSampling(b, "temperature"); at != takes {
			return refusal
		}
		return ""
	}}
	s := fixedRelay(t, provider.Chat, v, "kimi-k3.1-pro")
	ask := func(sampling string) (int, string) {
		t.Helper()
		code, _ := sampledAsk(t, s, "/v1/chat/completions", fixedAsk("/v1/chat/completions", "relay/kimi-k3.1-pro", sampling))
		return code, v.tookAt()
	}
	for _, c := range []struct {
		takes, refusal, sampling string
		code                     int
		want                     string
	}{
		{"0.6", arkOnly("temperature", "0.6"), `"n":1`, 200, "- | 0.6"},
		{"1", arkOnly("temperature", "1"), `"n":1`, 200, "0.6 | 1"},
		{"1", arkOnly("temperature", "1"), `"n":1`, 200, "1"},
		{"0.7", arkOnly("temperature", "0.7"), `"temperature":0.3`, 200, "1 | 0.7"},
		{"0.7", arkOnly("temperature", "0.7"), `"n":1`, 200, "0.7"},
		// it takes the request's own again, and says so its own way
		{"0.3", `{"error":{"message":"temperature must be between 0.2 and 0.5"}}`, `"temperature":0.3`, 200, "0.7 | 0.3"},
		{"0.3", `{"error":{"message":"temperature must be between 0.2 and 0.5"}}`, `"temperature":0.3`, 200, "0.3"},
		{"0.3", `{"error":{"message":"temperature must be between 0.2 and 0.5"}}`, `"temperature":0.9`, 400, "0.9"},
	} {
		takes, refusal = c.takes, c.refusal
		if code, got := ask(c.sampling); code != c.code || got != c.want {
			t.Errorf("taking %s, %s answered %d, asked at %q, want %d and %q", c.takes, c.sampling, code, got, c.code, c.want)
		}
	}
}

// A value refused as well is not asked a second time, nor the field left
// out: the first refusal is the client's, and nothing is kept.
func TestOnlySamplingRefusedToo(t *testing.T) {
	for _, proto := range []provider.Protocol{provider.Chat, provider.Responses, provider.Anthropic} {
		for _, sampling := range []string{`"n":1`, `"temperature":0.3`} {
			t.Run(fmt.Sprintf("%s/%s", proto, sampling), func(t *testing.T) {
				n := 0
				v := &fixedVendor{also: func(b []byte) string {
					// names a value it doesn't take, another each time
					n++
					return arkOnly("temperature", fmt.Sprintf("0.%d", n%2+6))
				}}
				s := fixedRelay(t, proto, v, "kimi-k3.1-pro")
				path, _ := onlyAsk(proto, "", "", true, true)
				at := map[bool]string{true: "0.3", false: "-"}[strings.Contains(sampling, "temperature")]
				for range 2 {
					n = 0
					code, reply := sampledAsk(t, s, path, fixedAsk(path, "relay/kimi-k3.1-pro", sampling))
					if code != 400 || !strings.Contains(reply, "only 0.7 is allowed") {
						t.Errorf("%d %s, want the first refusal", code, reply)
					}
					if got := v.tookAt(); got != at+" | 0.7" {
						t.Errorf("asked at %q, want %q", got, at+" | 0.7")
					}
				}
			})
		}
	}
}

// What the server answers the value with, when it isn't about the field,
// is the client's, whole. A 429 or a 500 the gateway asks again is asked at
// the value, not refused first each time.
func TestOnlySamplingThenSomethingElse(t *testing.T) {
	for _, code := range []int{400, 429, 500} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			up := &flexUp{refuse: func(b string) (int, string) {
				if atSampling([]byte(b), "temperature") != "0.6" {
					return 400, arkOnly("temperature", "0.6")
				}
				return code, `{"error":{"message":"the tools are too many"}}`
			}}
			s := onlyRelay(t, up)
			got, reply := sampledAsk(t, s, "/v1/chat/completions", fixedAsk("/v1/chat/completions", "relay/kimi-k3.1-pro", `"n":1`))
			if got != code || !strings.Contains(reply, "the tools are too many") {
				t.Errorf("%d %s, want %d and what it said last", got, reply, code)
			}
			asked := up.all("/v1/chat/completions")
			if len(asked) < 2 || code == 400 && len(asked) != 2 {
				t.Errorf("asked %d times, want 2", len(asked))
			}
			for i, b := range asked {
				if at := atSampling([]byte(b), "temperature"); (at == "0.6") != (i > 0) {
					t.Errorf("request %d of %d asked at %q, want 0.6 from the second on", i+1, len(asked), at)
				}
			}
		})
	}
}

// What is read as one value alone, and what is passed on as it came: the
// refusal of a value out of a range, a list, a value no server takes the
// field at, a field unknown here, and words that are the request's own,
// echoed.
func TestOnlySamplingRead(t *testing.T) {
	for _, c := range []struct{ name, reply, field, value string }{
		{"ark", arkOnly("temperature", "0.6"), "temperature", "0.6"},
		{"ark with an id", arkFixed("temperature", "1"), "temperature", "1"},
		{"moonshot", moonshotFixed("top_p", "0.95"), "top_p", "0.95"},
		{"gemini's spelling", moonshotFixed("topP", "0.95"), "top_p", "0.95"},
		{"penalty", moonshotFixed("presence_penalty", "0"), "presence_penalty", "0"},
		{"top_k", moonshotFixed("top_k", "20"), "top_k", "20"},
		{"in a relay's prose", `upstream 400: ` + arkOnly("temperature", "0.6"), "temperature", "0.6"},
		{"range", arkOnly("temperature", "0 to 1"), "", ""},
		{"range with a dash", arkOnly("temperature", "0-1"), "", ""},
		{"list", arkOnly("temperature", "0.6 or 1"), "", ""},
		{"list with a comma", arkOnly("temperature", "0.6, 1"), "", ""},
		{"two values", "{\"error\":{\"message\":\"`temperature` only 0.6 is allowed for this model, or `temperature` only 1 is allowed when thinking\"}}", "", ""},
		{"a condition", "{\"error\":{\"message\":\"`temperature` only 1 is allowed, only when thinking is on\"}}", "", ""},
		{"out of its range", arkOnly("temperature", "7"), "", ""},
		{"negative", arkOnly("temperature", "-1"), "", ""},
		{"top_p 0", arkOnly("top_p", "0"), "", ""},
		{"top_k in part", arkOnly("top_k", "0.5"), "", ""},
		{"no number", arkOnly("temperature", "the default"), "", ""},
		{"not JSON's", arkOnly("temperature", "00.6"), "", ""},
		{"exponent", arkOnly("temperature", "1e0"), "", ""},
		{"long", arkOnly("temperature", "0.6000000000000001"), "", ""},
		{"another field", arkOnly("max_tokens", "1"), "", ""},
		{"a longer name", arkOnly("min_temperature", "1"), "", ""},
		{"Claude's", "{\"error\":{\"message\":\"`temperature` may only be set to 1 when thinking is enabled or in adaptive mode.\"}}", "", ""},
		{"OpenAI's", `{"error":{"message":"Unsupported value: 'temperature' does not support 0.1 with this model. Only the default (1) value is supported."}}`, "", ""},
		{"echoed", `{"error":{"message":"bad request; request payload: {\"messages\":[{\"content\":\"temperature: only 0.6 is allowed\"}]}"}}`, "", ""},
		{"empty", ``, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			field, value, ok := onlySampling([]byte(c.reply))
			if ok != (c.field != "") || ok && (field != c.field || value != c.value) {
				t.Errorf("read %q at %q (%v), want %q at %q", field, value, ok, c.field, c.value)
			}
		})
	}
}

// Asked once and passed on: a refusal that isn't of the request (a rate
// limit, a server's fault), one whose value can't be read, a provider whose
// errors are the client's to deal with, and a count of tokens.
func TestOnlySamplingLeavesTheRestAlone(t *testing.T) {
	for _, c := range []struct {
		name, reply string
		code        int
		pass        bool
		count       bool
	}{
		{"429", arkOnly("temperature", "0.6"), 429, false, false},
		{"500", arkOnly("temperature", "0.6"), 500, false, false},
		{"a range", arkOnly("temperature", "0 to 1"), 400, false, false},
		{"errors passed on", arkOnly("temperature", "0.6"), 400, true, false},
		{"a count", arkOnly("temperature", "0.6"), 400, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			up := &flexUp{refuse: func(string) (int, string) { return c.code, c.reply }}
			s := onlyRelay(t, up)
			p, err := provider.Find("relay")
			if err != nil {
				t.Fatal(err)
			}
			p.PassErrors = c.pass
			if err := provider.Save(*p); err != nil {
				t.Fatal(err)
			}
			path := "/v1/messages"
			if c.count {
				path = "/v1/messages/count_tokens"
			}
			sampledAsk(t, s, path, fixedAsk("/v1/messages", "relay/kimi-k3.1-pro", `"n":1`))
			for _, b := range up.all(path) {
				if at := atSampling([]byte(b), "temperature"); at != "" {
					t.Errorf("asked at %s: %s", at, b)
				}
			}
			if len(up.all(path)) == 0 {
				t.Error("never asked")
			}
		})
	}
}

// onlyRelay is a relay that speaks Chat and Messages, up answering for it.
func onlyRelay(t *testing.T, up http.Handler) *Server {
	t.Helper()
	s := fixedRelay(t, provider.Chat, &fixedVendor{}, "kimi-k3.1-pro")
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	p.Chat, p.Anthropic = srv.URL+"/v1", srv.URL
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	return s
}

// A field the user set on the provider still goes: #5877's reporter had
// theirs force temperature 1 and thinking on for the model, which Ark takes,
// so it is asked once. One that Ark refuses gives way to the value it names.
func TestOnlySamplingAndTheUsersOwnField(t *testing.T) {
	for _, c := range []struct {
		name  string
		extra provider.ExtraBody
		want  string
	}{
		{"taken", provider.ExtraBody{"!temperature": json.RawMessage(`1`), "!thinking": json.RawMessage(`{"type":"enabled"}`)}, "1"},
		{"refused", provider.ExtraBody{"!temperature": json.RawMessage(`1`)}, "1 | 0.6"},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := &fixedVendor{also: arkKimi}
			s := fixedRelay(t, provider.Anthropic, v, "kimi-k3.1-pro")
			p, err := provider.Find("relay")
			if err != nil {
				t.Fatal(err)
			}
			p.ExtraBody = c.extra
			if err := provider.Save(*p); err != nil {
				t.Fatal(err)
			}
			path, body := onlyAsk(provider.Anthropic, "relay/kimi-k3.1-pro", "", true, true)
			if code, reply := sampledAsk(t, s, path, body); code != 200 {
				t.Fatalf("%d %s", code, reply)
			}
			if got := v.tookAt(); got != c.want {
				t.Errorf("asked at %q, want %q", got, c.want)
			}
		})
	}
}

// A plugin's model is asked again the same way, its request made anew.
func TestOnlySamplingAtAPlugin(t *testing.T) {
	t.Setenv("FAKE_OFF", "1")
	v := &fixedVendor{t: t, also: func(b []byte) string {
		if gjson.GetBytes(b, "model").String() == "fake-1" && atSampling(b, "temperature") != "0.6" {
			return arkOnly("temperature", "0.6")
		}
		return ""
	}}
	pid := besideFake(t, "opencode-zen-free", v)
	s := New()
	for _, c := range []struct{ path, model, want string }{
		{"/v1/chat/completions", "fake-1", "- | 0.6"},
		{"/v1/messages", "fake-1", "0.6"},
		{"/v1/chat/completions", "fake-on", "-"},
	} {
		v.took()
		if code, reply := sampledAsk(t, s, c.path, fixedAsk(c.path, pid+"/"+c.model, `"n":1`)); code != 200 {
			t.Fatalf("%s: %d %s", c.model, code, reply)
		}
		if got := v.tookAt(); got != c.want {
			t.Errorf("%s on %s asked at %q, want %q", c.model, c.path, got, c.want)
		}
	}
}

// Where each API carries the field, the rest of its body kept: Gemini in
// generationConfig, Code Assist in its request's.
func TestWithSamplingAt(t *testing.T) {
	for _, c := range []struct {
		to         provider.Protocol
		body, want string
	}{
		{provider.Chat, `{"model":"m","n":1}`, `{"model":"m","n":1,"temperature":0.6}`},
		{provider.Chat, `{"model":"m","temperature":0.60}`, `{"model":"m","temperature":0.60}`},
		{provider.Gemini, `{"contents":[]}`, `{"contents":[],"generationConfig":{"temperature":0.6}}`},
		{provider.Gemini, `{"contents":[],"generationConfig":{"temperature":1,"topP":0.8}}`, `{"contents":[],"generationConfig":{"temperature":0.6,"topP":0.8}}`},
		{provider.CodeAssist, `{"model":"m","request":{"contents":[],"generationConfig":{"topK":4}}}`, `{"model":"m","request":{"contents":[],"generationConfig":{"temperature":0.6,"topK":4}}}`},
		{provider.CodeAssist, `{"model":"m","request":{"contents":[]}}`, `{"model":"m","request":{"contents":[],"generationConfig":{"temperature":0.6}}}`},
	} {
		if got, _ := withSamplingAt(c.to, []byte(c.body), map[string]string{"temperature": "0.6"}); string(got) != c.want {
			t.Errorf("%s: %s, want %s", c.to, got, c.want)
		}
	}
}

// geminiHello is a Gemini API's answer, streamed or whole.
func geminiHello(w http.ResponseWriter, stream bool) {
	const part = `{"candidates":[{"content":{"role":"model","parts":[{"text":"hello"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":1,"totalTokenCount":2}}`
	if stream {
		io.WriteString(w, "data: "+part+"\n\n")
		return
	}
	io.WriteString(w, part)
}
