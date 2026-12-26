package gateway

import (
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// nimScreenedBody is NVIDIA NIM's 422 as its gateway words an error
// (application/problem+json), with the words till on Discord saw after
// magpie's "NVIDIA NIM: ": "input rejected by content safety screening".
const nimScreenedBody = `{"type":"about:blank","title":"Unprocessable Entity","status":422,"detail":"input rejected by content safety screening"}`

// NVIDIA NIM's content safety screening refuses the request's input with
// a 422 (till on Discord: a speed group's NIM member
// thinkingmachines/finkling-2-small at high effort). The refusal is the
// request's: the group's next member is asked and nobody rests. Before,
// the 422 went to the agent (WorkBuddy) with the next member unasked.
func TestNIMContentSafetyScreeningFailsOver(t *testing.T) {
	for _, routing := range []string{provider.Ordered, provider.Fastest} {
		for _, ask := range []struct{ name, body string }{
			{"whole", `{"model":"group/g","reasoning_effort":"high","messages":[{"role":"user","content":"hi"}]}`},
			{"stream", `{"model":"group/g","reasoning_effort":"high","stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		} {
			t.Run(routing+"/"+ask.name, func(t *testing.T) {
				fresh(t)
				a := &scripted{replies: []reply{{422, "", nimScreenedBody}}}
				b := &scripted{replies: []reply{{200, "", chatOK}}}
				scriptedOn(t, "a", provider.Chat, a)
				scriptedOn(t, "b", provider.Chat, b)
				if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: routing}); err != nil {
					t.Fatal(err)
				}
				s := New()
				code, body := sendTo(s, "/v1/chat/completions", ask.body)
				if code != 200 || !strings.Contains(body, "hello") || strings.Contains(body, "screening") || b.n != 1 {
					t.Fatalf("%d %s (a %d, b %d)", code, body, a.n, b.n)
				}
				if a.n == 0 {
					// the speed order asked b first: nothing to check of a's refusal
					return
				}
				r := s.trace.routes[len(s.trace.routes)-1]
				if len(r.Tries) != 2 || r.Tries[0].Fail != failRefused || r.Tries[0].Rest != nil || r.Status != 200 {
					t.Fatalf("tries: %+v", r.Tries)
				}
				if s.resting("a") {
					t.Fatal("a content safety refusal set the member aside")
				}
			})
		}
	}
}

// Read from the error's own message, whole, in the shapes a NIM error
// comes in; another 422, or the words quoted elsewhere, is not it.
func TestNIMContentSafetyScreeningIsAPolicyRefusal(t *testing.T) {
	for _, c := range []struct {
		name, body string
		refused    bool
	}{
		{"problem+json", nimScreenedBody, true},
		{"fastapi detail", `{"detail":"input rejected by content safety screening"}`, true},
		{"openai object", `{"error":{"message":"input rejected by content safety screening","type":"invalid_request_error"}}`, true},
		{"error string", `{"error":"Input rejected by content safety screening."}`, true},
		{"other 422", `{"type":"about:blank","title":"Unprocessable Entity","status":422,"detail":"Inference error"}`, false},
		{"validation 422", `{"detail":[{"loc":["body","messages"],"msg":"field required","type":"value_error.missing"}]}`, false},
		{"input echo", `{"detail":[{"loc":["body","metadata"],"type":"dict_type","input":"input rejected by content safety screening"}]}`, false},
		{"longer message", `{"detail":"output rejected by content safety screening"}`, false},
		{"answer quoting it", `{"choices":[{"message":{"role":"assistant","content":"input rejected by content safety screening"}}]}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			note, ok := policyRefusal([]byte(c.body))
			if ok != c.refused {
				t.Fatalf("policyRefusal = %v (%q), want %v", ok, note, c.refused)
			}
			if ok && !strings.Contains(note, "content_safety") {
				t.Fatalf("note %q", note)
			}
		})
	}
}

// Any route that rests a candidate after a failure leaves it be for
// NIM's 422 screening refusal, as for a 400 one.
func TestNIMContentSafetyScreeningRestsNobody(t *testing.T) {
	fresh(t)
	s := &Server{}
	p := provider.Provider{ID: "nim", Name: "NVIDIA NIM", Preset: "nvidia", Chat: "https://integrate.api.nvidia.com/v1", Key: "k"}
	c := candidate{p: p, model: "thinkingmachines/finkling-2-small", rest: p.ID}
	if r := s.restAfter(&c, 422, http.Header{}, []byte(nimScreenedBody)); r.Why != failRefused || r.By != "off" {
		t.Errorf("rests as %s by %s, want %s by off", r.Why, r.By, failRefused)
	}
}
