package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// flexUp stands for Ark and every other host the tests send to: it keeps
// what each path was sent, and turns away what refuse says.
type flexUp struct {
	mu   sync.Mutex
	sent map[string][]string
	// refuse, when set, is the status and body a request gets that it
	// matches
	refuse func(body string) (int, string)
}

func (u *flexUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	u.mu.Lock()
	if u.sent == nil {
		u.sent = map[string][]string{}
	}
	u.sent[r.URL.Path] = append(u.sent[r.URL.Path], string(b))
	refuse := u.refuse
	u.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if refuse != nil {
		if code, msg := refuse(string(b)); code != 0 {
			w.WriteHeader(code)
			w.Write([]byte(msg))
			return
		}
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/chat/completions") && gjson.GetBytes(b, "stream").Bool():
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte(chatStreamOK))
	case strings.HasSuffix(r.URL.Path, "/chat/completions"):
		w.Write([]byte(chatWholeOK))
	case strings.HasSuffix(r.URL.Path, "/responses"):
		w.Write([]byte(responsesWholeOK))
	default:
		w.Write([]byte(anthropicWholeOK))
	}
}

func (u *flexUp) all(path string) []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.sent[path]...)
}

func (u *flexUp) last(path string) string {
	s := u.all(path)
	if len(s) == 0 {
		return ""
	}
	return s[len(s)-1]
}

func arkSetup(t *testing.T, ps ...provider.Provider) (*Server, *flexUp) {
	t.Helper()
	noRests()
	t.Cleanup(noRests)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	u := &flexUp{}
	up := httptest.NewServer(u)
	t.Cleanup(up.Close)
	for _, p := range ps {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	addr := strings.TrimPrefix(up.URL, "http://")
	s.client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}}
	return s, u
}

const arkModel = "doubao-seed-2-0-lite-260428"

// arkPayg is a Volcengine provider at Ark's pay as you go, every API.
func arkPayg(id string, flex bool) provider.Provider {
	return provider.Provider{ID: id, Name: id, Preset: "volcengine", Key: "k1", Models: []string{arkModel}, Flex: flex,
		Chat: "http://ark.cn-beijing.volces.com/api/v3", Responses: "http://ark.cn-beijing.volces.com/api/v3", Anthropic: "http://ark.cn-beijing.volces.com/api/compatible"}
}

func arkTier(body string) gjson.Result { return gjson.Get(body, "service_tier") }

// A Volcengine provider set to Flex asks Ark's pay as you go at Flex on
// every route that reaches it: Chat and Responses relayed, Messages
// relayed to its Messages API, and Messages and Responses translated to
// its Chat Completions (AMC_Azi on Discord).
func TestArkFlexEveryRoute(t *testing.T) {
	chatOnly := arkPayg("arkchat", true)
	chatOnly.Responses, chatOnly.Anthropic = "", ""
	s, u := arkSetup(t, arkPayg("ark", true), chatOnly)
	for _, c := range []struct{ name, path, body, up string }{
		{"chat", "/v1/chat/completions", `{"model":"ark/` + arkModel + `","stream":false,"messages":[{"role":"user","content":"hi"}]}`, "/api/v3/chat/completions"},
		{"responses", "/v1/responses", `{"model":"ark/` + arkModel + `","stream":false,"input":"hi"}`, "/api/v3/responses"},
		{"messages", "/v1/messages", `{"model":"ark/` + arkModel + `","max_tokens":100,"stream":false,"messages":[{"role":"user","content":"hi"}]}`, "/api/compatible/v1/messages"},
		{"messages to chat", "/v1/messages", `{"model":"arkchat/` + arkModel + `","max_tokens":100,"stream":false,"messages":[{"role":"user","content":"hi"}]}`, "/api/v3/chat/completions"},
		{"responses to chat", "/v1/responses", `{"model":"arkchat/` + arkModel + `","stream":false,"input":"hi"}`, "/api/v3/chat/completions"},
	} {
		if code, reply := postTo(t, s, c.path, c.body); code != 200 {
			t.Fatalf("%s: %d %s", c.name, code, reply)
		}
		got := u.last(c.up)
		if arkTier(got).String() != "flex" {
			t.Errorf("%s: sent %s, want service_tier flex", c.name, got)
		}
		if !gjson.Get(got, "messages").Exists() && !gjson.Get(got, "input").Exists() {
			t.Errorf("%s: the body lost its turns: %s", c.name, got)
		}
	}
}

// A tier the request names already goes as it came: the agent's own on a
// relayed request, and the user's extra body's.
func TestArkFlexKeepsOwnTier(t *testing.T) {
	extra := arkPayg("arkx", true)
	extra.ExtraBody = provider.ExtraBody{"service_tier": json.RawMessage(`"auto"`)}
	s, u := arkSetup(t, arkPayg("ark", true), extra)
	if code, reply := postTo(t, s, "/v1/chat/completions", `{"model":"ark/`+arkModel+`","stream":false,"service_tier":"default","messages":[{"role":"user","content":"hi"}]}`); code != 200 {
		t.Fatalf("%d %s", code, reply)
	}
	if got := arkTier(u.last("/api/v3/chat/completions")).String(); got != "default" {
		t.Errorf("the agent's tier went as %q, want default", got)
	}
	if code, reply := postTo(t, s, "/v1/chat/completions", `{"model":"arkx/`+arkModel+`","stream":false,"messages":[{"role":"user","content":"hi"}]}`); code != 200 {
		t.Fatalf("%d %s", code, reply)
	}
	if got := arkTier(u.last("/api/v3/chat/completions")).String(); got != "auto" {
		t.Errorf("the extra body's tier went as %q, want auto", got)
	}
}

// Flex off, the default, another vendor's provider with the switch set
// (it has no effect there), and a key on Ark's Coding Plan all go as
// before, with no tier.
func TestArkFlexNowhereElse(t *testing.T) {
	off := arkPayg("arkoff", false)
	other := provider.Provider{ID: "ds", Name: "ds", Key: "k1", Models: []string{arkModel}, Flex: true, Chat: "http://api.deepseek.com/v1", Responses: "http://api.deepseek.com/v1", Anthropic: "http://api.deepseek.com/anthropic"}
	relay := provider.Provider{ID: "relay", Name: "relay", Key: "k1", Models: []string{arkModel}, Flex: true, Chat: "http://relay.example.com/api/v3"}
	// a key on the Coding Plan, at a mirror of Ark's host so it is asked
	// here too (atKeyPlan keeps a host that isn't the preset's)
	coding := arkPayg("arkcoding", true)
	coding.Chat, coding.Responses, coding.Anthropic = "http://ark.mirror.example/api/v3", "http://ark.mirror.example/api/v3", ""
	coding.KeyPlan = "coding"
	s, u := arkSetup(t, off, other, relay, coding)
	for _, c := range []struct{ name, path, body, up string }{
		{"off chat", "/v1/chat/completions", `{"model":"arkoff/` + arkModel + `","stream":false,"messages":[{"role":"user","content":"hi"}]}`, "/api/v3/chat/completions"},
		{"off messages", "/v1/messages", `{"model":"arkoff/` + arkModel + `","max_tokens":100,"stream":false,"messages":[{"role":"user","content":"hi"}]}`, "/api/compatible/v1/messages"},
		{"deepseek chat", "/v1/chat/completions", `{"model":"ds/` + arkModel + `","stream":false,"messages":[{"role":"user","content":"hi"}]}`, "/v1/chat/completions"},
		{"deepseek messages", "/v1/messages", `{"model":"ds/` + arkModel + `","max_tokens":100,"stream":false,"messages":[{"role":"user","content":"hi"}]}`, "/anthropic/v1/messages"},
		{"relay at /api/v3", "/v1/chat/completions", `{"model":"relay/` + arkModel + `","stream":false,"messages":[{"role":"user","content":"hi"}]}`, "/api/v3/chat/completions"},
		{"coding plan key", "/v1/chat/completions", `{"model":"arkcoding/` + arkModel + `","stream":false,"messages":[{"role":"user","content":"hi"}]}`, "/api/coding/v3/chat/completions"},
	} {
		if code, reply := postTo(t, s, c.path, c.body); code != 200 {
			t.Fatalf("%s: %d %s", c.name, code, reply)
		}
		got := u.last(c.up)
		if got == "" {
			t.Fatalf("%s: nothing reached %s: %v", c.name, c.up, u.sent)
		}
		if arkTier(got).Exists() {
			t.Errorf("%s: sent a tier: %s", c.name, got)
		}
	}
}

// A model Ark doesn't serve at Flex (a fine-tuned one) is turned away
// over the parameter: the request is asked again at the default tier and
// answered, and the model's next request goes at the default tier at
// once. Another 400 is not asked again, and Flex's own 429 is never
// asked again at the default tier.
func TestArkFlexRefused(t *testing.T) {
	ftRefusal := `{"error":{"code":"InvalidParameter.UnsupportedParameter","message":"The parameter ` + "`service_tier`" + ` specified in the request is not valid: flex is not supported by this model.","param":"service_tier","type":"BadRequest"}}`
	ark := arkPayg("ark", true)
	ark.Models = append(ark.Models, "ft", "long", "busy")
	s, u := arkSetup(t, ark)
	u.refuse = func(body string) (int, string) {
		model := gjson.Get(body, "model").String()
		switch {
		case model == "ft" && arkTier(body).String() == "flex":
			return 400, ftRefusal
		case model == "long":
			return 400, `{"error":{"code":"InvalidParameter","message":"Total tokens of image and text exceed max message tokens.","param":"messages","type":"BadRequest"}}`
		case model == "busy":
			return 429, `{"error":{"code":"TooManyRequests.ModelAccountFlexTpmRateLimitExceeded","message":"Your account has exceeded the flex TPM limit for this model. Please try again later.","type":"TooManyRequests"}}`
		}
		return 0, ""
	}
	chat := func(model string) (int, string) {
		return postTo(t, s, "/v1/chat/completions", `{"model":"ark/`+model+`","stream":false,"messages":[{"role":"user","content":"hi"}]}`)
	}
	byModel := func(model string) (flex, plain int) {
		for _, b := range u.all("/api/v3/chat/completions") {
			if gjson.Get(b, "model").String() != model {
				continue
			}
			if arkTier(b).String() == "flex" {
				flex++
			} else {
				plain++
			}
		}
		return
	}
	if code, reply := chat("ft"); code != 200 {
		t.Fatalf("ft: %d %s", code, reply)
	}
	if f, p := byModel("ft"); f != 1 || p != 1 {
		t.Fatalf("ft: %d at flex, %d at default; want one of each", f, p)
	}
	if code, reply := chat("ft"); code != 200 {
		t.Fatalf("ft again: %d %s", code, reply)
	}
	if f, p := byModel("ft"); f != 1 || p != 2 {
		t.Errorf("ft again: %d at flex, %d at default; want it at the default tier at once", f, p)
	}
	if code, _ := chat(arkModel); code != 200 {
		t.Fatalf("%s: %d", arkModel, code)
	}
	if f, _ := byModel(arkModel); f != 1 {
		t.Errorf("another model not asked at flex after ft's refusal")
	}
	if code, _ := chat("long"); code != 400 {
		t.Errorf("long: %d, want its 400", code)
	}
	if _, p := byModel("long"); p != 0 {
		t.Errorf("long asked again at the default tier %d times over a refusal of something else", p)
	}
	chat("busy")
	if _, p := byModel("busy"); p != 0 {
		t.Errorf("Flex's 429 asked again at the default tier %d times", p)
	}
}
