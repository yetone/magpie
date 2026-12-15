package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// pplxGate stands in for api.perplexity.ai and integrate.api.nvidia.com,
// in process, as their docs give them: POST /v1/decisions with System
// One's body. Perplexity refuses a top-level field it doesn't know with a
// 400 (so magpie's "images" can't go as they are); NVIDIA's hosted API
// takes a text state alone. It keeps each request's host, path and body.
type pplxGate struct {
	mu    sync.Mutex
	asked []string
	body  []map[string]any
}

const pplxReply = `{"model":"pplx-decider-v1.3","answers":{"refunded":{"type":"noul","noul":0.97}},"usage":{"input_tokens":64,"output_tokens":0}}`

func (u *pplxGate) RoundTrip(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	var q map[string]any
	json.Unmarshal(b, &q)
	u.mu.Lock()
	u.asked = append(u.asked, r.URL.Host+r.URL.Path)
	u.body = append(u.body, q)
	u.mu.Unlock()
	reply := func(code int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	if r.Method != http.MethodPost || r.URL.Path != "/v1/decisions" {
		return reply(404, `{"detail":"Not Found"}`)
	}
	switch r.URL.Host {
	case "api.perplexity.ai":
		for k := range q {
			if !slices.Contains([]string{"model", "state", "questions", "mode", "max_staleness"}, k) {
				return reply(400, `{"error":{"message":"Extra inputs are not permitted","param":"`+k+`"}}`)
			}
		}
	case "integrate.api.nvidia.com":
		if _, text := q["state"].(string); !text {
			return reply(422, `{"status":422,"detail":"state: Input should be a valid string"}`)
		}
	default:
		return reply(404, ``)
	}
	return reply(200, pplxReply)
}

func (u *pplxGate) got() ([]string, []map[string]any) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.asked), slices.Clone(u.body)
}

func pplxServer(t *testing.T) (*Server, *pplxGate) {
	t.Helper()
	up := &pplxGate{}
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = up
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	s := New()
	s.client = &http.Client{Transport: up}
	return s, up
}

const refundedQ = `"questions":{"refunded":{"type":"noul","instructions":"Was the order refunded?"}}`

// leon38998 on Discord (#4157): magpie's /v1/systemone, asked for a
// Perplexity decider, reaches Perplexity's /v1/decisions with System
// One's body, a request's images as image_url parts of its state, and
// gives its answer back. Its /v1/decisions takes System One's body too,
// as Perplexity's own does and its SDK sends it, where it was a 400
// ("state" has no counterpart).
func TestPerplexityDecider(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "perplexity-decision", Name: "Perplexity Decider", Preset: "perplexity-decision",
		Key: "pplx-1", Decide: "https://api.perplexity.ai/v1"}); err != nil {
		t.Fatal(err)
	}
	s, up := pplxServer(t)
	code, out := sendTo(s, "/v1/systemone", `{"model":"perplexity-decision/pplx-decider-v1.3","state":{"order":"refunded"},"images":["data:image/png;base64,iVBORw0KGgo="],`+refundedQ+`}`)
	if code != 200 || !strings.Contains(out, `"noul":0.97`) {
		t.Fatalf("System One: %d %s", code, out)
	}
	code, out = sendTo(s, "/v1/decisions", `{"model":"perplexity-decision/pplx-decider-flash-v1.3","state":"The order was refunded.",`+refundedQ+`}`)
	if code != 200 || !strings.Contains(out, `"refunded":{"type":"noul","noul":0.97}`) {
		t.Fatalf("Decisions, as System One asks: %d %s", code, out)
	}
	asked, bodies := up.got()
	if !slices.Equal(asked, []string{"api.perplexity.ai/v1/decisions", "api.perplexity.ai/v1/decisions"}) {
		t.Fatalf("Perplexity asked: %v", asked)
	}
	st, _ := json.Marshal(bodies[0]["state"])
	if bodies[0]["model"] != provider.PerplexityDecision || string(st) != `["{\"order\":\"refunded\"}",{"image_url":{"url":"data:image/png;base64,iVBORw0KGgo="},"type":"image_url"}]` {
		t.Fatalf("Perplexity was sent %v, state %s", bodies[0], st)
	}
	if bodies[1]["model"] != provider.PerplexityDecisionFlash || bodies[1]["state"] != "The order was refunded." {
		t.Fatalf("Perplexity was sent %v", bodies[1])
	}
}

// #9634: an NVIDIA NIM provider, with no decision URL typed, answers
// System One with Perplexity's decider at NVIDIA's /v1/decisions, an
// object state (as magpie's classifiers ask) sent as its text.
func TestNVIDIADecider(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "nvidia", Name: "NVIDIA NIM", Preset: "nvidia",
		Key: "nvapi-1", Chat: "https://integrate.api.nvidia.com/v1", Models: []string{"moonshotai/kimi-k2.6"}}); err != nil {
		t.Fatal(err)
	}
	s, up := pplxServer(t)
	code, out := sendTo(s, "/v1/systemone", `{"model":"nvidia/perplexity-ai/pplx-decider-v1.3","state":{"kinds":["refund","chat"]},`+refundedQ+`}`)
	if code != 200 || !strings.Contains(out, `"noul":0.97`) {
		t.Fatalf("System One: %d %s", code, out)
	}
	asked, bodies := up.got()
	if !slices.Equal(asked, []string{"integrate.api.nvidia.com/v1/decisions"}) || bodies[0]["model"] != provider.NVIDIADecision || bodies[0]["state"] != `{"kinds":["refund","chat"]}` {
		t.Fatalf("NVIDIA asked %v: %v", asked, bodies)
	}
}

// An OpenAI Decisions body at /v1/decisions is still OpenAI's: only one
// with a state, or its questions a map, and no input is System One's.
func TestSystemOneShaped(t *testing.T) {
	for body, want := range map[string]bool{
		`{"model":"m","state":"x","questions":{}}`:                     true,
		`{"model":"m","questions":{"q":{"type":"noul"}}}`:              true,
		`{"model":"m","input":"x","questions":[{"type":"predicate"}]}`: false,
		`{"model":"m","input":"x","state":"y","questions":[]}`:         false,
		`{"model":"m","questions":[]}`:                                 false,
	} {
		var req map[string]json.RawMessage
		json.Unmarshal([]byte(body), &req)
		if got := systemOneShaped(req); got != want {
			t.Errorf("%s: System One's %v", body, got)
		}
	}
}
