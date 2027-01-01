package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// endpointRelay answers OpenAI's Responses and chat completions and
// Anthropic's messages under /v1 alone, as most relays do, and a 404 for
// any other path; it records every path it was asked.
func endpointRelay(t *testing.T) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		asked = append(asked, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/responses":
			io.WriteString(w, `{"id":"r","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hi"}]}]}`)
		case "POST /v1/chat/completions":
			io.WriteString(w, `{"id":"c","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}]}`)
		case "POST /v1/messages":
			io.WriteString(w, `{"id":"m","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn"}`)
		case "GET /v1/models":
			io.WriteString(w, `{"object":"list","data":[{"id":"gpt-6.2-soll","object":"model"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":{"message":"not found"}}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := asked
		asked = nil
		return out
	}
}

// @roeaeor on X: a custom provider on OpenAI's Responses API, and its model
// check asked POST /v1/responses/responses (a 404) "whatever was typed":
// a base given as the endpoint itself (…/v1/responses) was kept whole and
// the endpoint joined to it again. Every form of the base is now asked
// once at …/v1/responses — saved, and typed in the editor and asked
// unsaved — and so is Base, which the gateway's requests and the model
// list join their paths to. Chat's …/v1/chat/completions and Anthropic's
// …/v1/messages are the same class.
func TestEndpointGivenWholeIsAskedOnce(t *testing.T) {
	crsHome(t)
	srv, asked := endpointRelay(t)
	const model = "gpt-6.2-soll"
	type form struct {
		name  string
		proto Protocol
		typed string
		want  string // the POST the probe answers at
		base  string // Base(proto) as it is asked
	}
	h := srv.URL
	var forms []form
	for _, f := range []struct{ name, typed, base string }{
		{"host", h, h},
		{"host/", h + "/", h},
		{"v1", h + "/v1", h + "/v1"},
		{"v1/", h + "/v1/", h + "/v1"},
		{"v1/responses", h + "/v1/responses", h + "/v1"},
		{"v1/responses/", h + "/v1/responses/", h + "/v1"},
		{"v1/Responses", h + "/v1/Responses", h + "/v1"},
		{"v1/chat/completions", h + "/v1/chat/completions", h + "/v1"},
	} {
		forms = append(forms, form{"responses " + f.name, Responses, f.typed, "POST /v1/responses", f.base})
	}
	for _, f := range []struct{ name, typed, base string }{
		{"v1", h + "/v1", h + "/v1"},
		{"v1/chat/completions", h + "/v1/chat/completions", h + "/v1"},
		{"v1/chat/completions/", h + "/v1/chat/completions/", h + "/v1"},
		{"v1/responses", h + "/v1/responses", h + "/v1"},
	} {
		forms = append(forms, form{"chat " + f.name, Chat, f.typed, "POST /v1/chat/completions", f.base})
	}
	for _, f := range []struct{ name, typed string }{
		{"host", h}, {"v1", h + "/v1"}, {"v1/messages", h + "/v1/messages"}, {"v1/messages/", h + "/v1/messages/"},
	} {
		forms = append(forms, form{"anthropic " + f.name, Anthropic, f.typed, "POST /v1/messages", h})
	}
	with := func(f form) Provider {
		p := Provider{ID: "my-gpt", Name: "My GPT", Key: "sk-1", Models: []string{model}, ListOff: true}
		switch f.proto {
		case Chat:
			p.Chat = f.typed
		case Responses:
			p.Responses = f.typed
		case Anthropic:
			p.Anthropic = f.typed
		}
		return p
	}
	check := func(t *testing.T, how string, p Provider, f form) {
		t.Helper()
		asked()
		rs := p.TestModels(context.Background(), []string{model})
		got := asked()
		if len(rs) != 1 || !rs[0].OK {
			t.Fatalf("%s: %+v, asked %v", how, rs, got)
		}
		if !slices.Contains(got, f.want) {
			t.Fatalf("%s: asked %v, not %s", how, got, f.want)
		}
		for _, a := range got {
			if strings.Contains(a, "/responses/") || strings.Contains(a, "completions/") || strings.Count(a, "/v1") > 1 || strings.Contains(a, "messages/") {
				t.Fatalf("%s: asked %s", how, a)
			}
		}
	}
	for _, f := range forms {
		t.Run(f.name, func(t *testing.T) {
			// typed in the editor and asked unsaved (a Test or a Detect
			// with the form as it stands): the URL as it was typed
			typed := with(f)
			if got := typed.Base(f.proto); got != f.base {
				t.Fatalf("typed Base(%s) %q, want %q", f.proto, got, f.base)
			}
			check(t, "typed", typed, f)

			// saved, and read back as the gateway and the lists read it
			if err := Save(with(f)); err != nil {
				t.Fatal(err)
			}
			defer Delete("my-gpt")
			p, err := Find("my-gpt")
			if err != nil {
				t.Fatal(err)
			}
			if got := p.Base(f.proto); got != f.base && got != h+"/v1" {
				t.Fatalf("saved Base(%s) %q, want %q", f.proto, got, f.base)
			}
			check(t, "saved", *p, f)
		})
	}
}

// The model list is asked at Base too: a Responses base given whole lists
// at …/v1/models, not …/v1/responses/models.
func TestEndpointGivenWholeListsAtBase(t *testing.T) {
	crsHome(t)
	srv, asked := endpointRelay(t)
	p := Provider{ID: "my-gpt", Name: "My GPT", Key: "sk-1", Responses: srv.URL + "/v1/responses"}
	ms, err := p.Fetch(context.Background())
	got := asked()
	if err != nil || len(ms) != 1 || ms[0].ID != "gpt-6.2-soll" {
		t.Fatalf("%v %v, asked %v", ms, err, got)
	}
	for _, a := range got {
		if strings.Contains(a, "/responses") {
			t.Fatalf("listed at %s", a)
		}
	}
}

// A base right already is given back as it is, without allocating: Base
// is asked on every look (TestHostBuildsNoList).
func TestEndpointBaseKeptAsIs(t *testing.T) {
	for _, u := range []string{"", "https://api.example.com/v1", "https://api.example.com", "https://chatgpt.com/backend-api/codex", "https://x.example/openai/v1/responses-api", "https://", "/responses"} {
		if got := openAIBase(u); got != u {
			t.Fatalf("openAIBase(%q) = %q", u, got)
		}
	}
	for _, u := range []string{"", "https://api.anthropic.com", "https://", "/v1"} {
		if got := anthropicBase(u); got != u {
			t.Fatalf("anthropicBase(%q) = %q", u, got)
		}
	}
	p := Provider{Chat: "https://api.example.com/v1", Responses: "https://api.example.com/v1", Anthropic: "https://api.example.com"}
	if n := testenv.AllocsPerRun(100, func() { p.Base(Chat); p.Base(Responses); p.Base(Anthropic) }); n != 0 {
		t.Fatalf("Base allocates %v", n)
	}
}
