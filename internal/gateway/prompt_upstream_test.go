package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// piFirstBody is a first request from Pi: its own system prompt as Pi 0.73.1
// writes it, its four tools, and the user's words.
func piFirstBody(t *testing.T, model string) []byte {
	t.Helper()
	sys, err := os.ReadFile("testdata/context/pi-0.73.1-system.txt")
	if err != nil {
		t.Fatal(err)
	}
	tool := func(name, desc string, props ...string) map[string]any {
		ps := map[string]any{}
		for _, p := range props {
			ps[p] = map[string]any{"type": "string", "description": "The " + p}
		}
		return map[string]any{"name": name, "description": desc,
			"input_schema": map[string]any{"type": "object", "properties": ps, "required": props}}
	}
	b, err := json.Marshal(map[string]any{
		"model": model, "max_tokens": 32000, "stream": false,
		"system": []any{map[string]any{"type": "text", "text": string(sys)}},
		"tools": []any{
			tool("read", "Read the contents of a file. Supports text files and images (jpg, png, gif, webp). Images are sent as attachments. For text files, output is truncated to 2000 lines or 50KB (whichever is hit first). Use offset/limit for large files.", "path", "offset", "limit"),
			tool("bash", "Execute a bash command in the current working directory. Returns stdout and stderr. Output is truncated to last 2000 lines or 50KB (whichever is hit first). If truncated, full output is saved to a temp file. Optionally provide a timeout in seconds.", "command", "timeout"),
			tool("edit", "Edit a file by replacing exact text. The oldText must match exactly (including whitespace). Use this for precise, surgical edits. Several disjoint edits can be made in one call.", "path", "oldText", "newText"),
			tool("write", "Write content to a file. Creates the file if it doesn't exist, overwrites if it does. Automatically creates parent directories.", "path", "content"),
		},
		"messages": []any{map[string]any{"role": "user", "content": "你好"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func partsOf(p *Prompt) map[string]int {
	m := map[string]int{}
	for _, x := range p.Parts {
		m[x.Kind] = x.Tokens
	}
	return m
}

func sumParts(p *Prompt) int {
	n := 0
	for _, x := range p.Parts {
		n += x.Tokens
	}
	return n
}

// supermc5657 on Discord: Pi through the agy-cli plugin, whose agy puts
// its own system prompt and tools before Pi's, was counted 11.3K where
// Pi alone is 1.5K, and the card spread the 11.3K over Pi's parts: its
// 651-token prompt showed as 5K. Counted at more than the estimate can
// be off by, Pi's parts keep their size and the rest is its own part.
func TestPromptAddedUpstreamKeepsTheAgentsParts(t *testing.T) {
	p := promptOf(provider.Anthropic, piFirstBody(t, "agy-cli/gemini-3.5-pro"))
	if p == nil {
		t.Fatal("no prompt")
	}
	est := partsOf(p)
	counted := p.Tokens * 113 / 15 // the reporter's 11.3K against 1.5K
	c := p.calibrated(counted, 1_048_576)
	if !c.Counted || c.Tokens != counted || sumParts(c) != counted {
		t.Fatalf("counted %d: %+v (parts add up to %d)", counted, c, sumParts(c))
	}
	got := partsOf(c)
	for k, n := range est {
		if got[k] != n {
			t.Errorf("%s: %d, want its estimate %d (the agent sent no more)", k, got[k], n)
		}
	}
	if got[PartUpstream] != counted-p.Tokens || c.Upstream() != counted-p.Tokens || c.Sent() != p.Tokens {
		t.Fatalf("added upstream %d (Sent %d), want %d", got[PartUpstream], c.Sent(), counted-p.Tokens)
	}
	if last := c.Parts[len(c.Parts)-1]; last.Kind != PartUpstream || len(last.Items) != 0 {
		t.Fatalf("the part added upstream goes last, with no items: %+v", last)
	}
	// counted once: the same prompt counted again stays as it is
	if again := c.calibrated(counted*2, 0); again.Tokens != counted || again.Upstream() != counted-p.Tokens {
		t.Fatalf("counted twice: %+v", again)
	}
}

// What tokenizers alone make of the estimate (0.74x to 1.73x), a small
// request's vendor overhead, and a held previous response's turns are no
// part added upstream: the parts are scaled to the count, as before.
func TestPromptNothingAddedUpstreamScalesAsBefore(t *testing.T) {
	p := promptOf(provider.Anthropic, piFirstBody(t, "fake/m1"))
	for _, counted := range []int{p.Tokens * 74 / 100, p.Tokens, p.Tokens * 173 / 100, p.Tokens*2 - 1} {
		c := p.calibrated(counted, 0)
		if c.Upstream() != 0 || c.Tokens != counted || sumParts(c) != counted || c.Sent() != counted {
			t.Fatalf("counted %d of %d: %+v", counted, p.Tokens, c)
		}
	}
	// over twice, but by less than upstreamMin: Anthropic's 346-token
	// tool-use prompt on a short request
	small := promptOf(provider.Anthropic, []byte(`{"model":"m","max_tokens":5,"tools":[{"name":"t","description":"Looks up a word.","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"define tacit"}]}`))
	if c := small.calibrated(small.Tokens*3+346, 0); c.Upstream() != 0 {
		t.Fatalf("a short request's %d counted as %d took a part added upstream: %+v", small.Tokens, c.Tokens, c)
	}
	held := promptOf(provider.Responses, []byte(`{"model":"m","previous_response_id":"resp_1","input":"and then?"}`))
	held.Tokens, held.est = 2000, 2000
	held.Parts = []PromptPart{{Kind: PartChat, Tokens: 2000}}
	if c := held.calibrated(40_000, 0); c.Upstream() != 0 || partsOf(c)[PartChat] != 40_000 {
		t.Fatalf("a held conversation's turns were taken for a part added upstream: %+v", c)
	}
}

// The part added upstream goes on with the conversation: anchored to the
// step before, a request that has grown past twice it (where the ratio
// alone can't tell it apart) still shows it, the agent's parts going on
// from that step's.
func TestPromptAddedUpstreamCarriedAlong(t *testing.T) {
	first := promptOf(provider.Anthropic, piFirstBody(t, "agy-cli/m"))
	const added = 9800
	prev := &Route{Agent: "pi", Session: "s1", Model: "agy-cli/m", Done: true, Prompt: first.calibrated(first.Tokens+added, 1_048_576)}
	if prev.Prompt.Upstream() != added {
		t.Fatalf("first request: %+v", prev.Prompt)
	}
	// later, a long conversation: the agent's own estimate is over 20K
	var turns []any
	for i := range 60 {
		turns = append(turns, map[string]any{"role": "user", "content": fmt.Sprintf("step %d: %s", i, strings.Repeat("read the file and fix the failing test ", 40))},
			map[string]any{"role": "assistant", "content": "done"})
	}
	turns = append(turns, map[string]any{"role": "user", "content": "next"})
	var req map[string]any
	json.Unmarshal(piFirstBody(t, "agy-cli/m"), &req)
	req["messages"] = turns
	body, _ := json.Marshal(req)
	p := promptOf(provider.Anthropic, body)
	if p.est < 2*added {
		t.Fatalf("the conversation is %d, want past twice the %d added", p.est, added)
	}
	cur := &Route{Agent: "pi", Session: "s1", Model: "agy-cli/m"}
	live := anchored([]*Route{prev, cur}, cur, p)
	if live.Upstream() != added || live.Tokens != first.Tokens+(p.est-first.est)+added || sumParts(live) != live.Tokens {
		t.Fatalf("anchored: %+v (parts %d)", live, sumParts(live))
	}
	// counted, all of it scaled as one: the part added keeps its share
	counted := live.Tokens * 102 / 100
	done := live.calibrated(counted, 1_048_576)
	if done.Tokens != counted || sumParts(done) != counted || done.Upstream() < added || done.Upstream() > added*103/100 {
		t.Fatalf("counted %d: %+v", counted, done)
	}
}

// Through the gateway: the route's card has Pi's parts at their size and
// what the vendor counted over them apart, and the text a part opens to
// lists its items at the sizes the card shows, not scaled by the part
// added upstream.
func TestRouteShowsWhatWasAddedUpstream(t *testing.T) {
	body := piFirstBody(t, "fake/m1")
	est := promptOf(provider.Anthropic, body)
	counted := est.Tokens * 113 / 15
	f := &fake{ctype: "application/json", reply: fmt.Sprintf(`{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[{"type":"text","text":"你好！"}],"stop_reason":"end_turn","usage":{"input_tokens":%d,"cache_read_input_tokens":%d,"output_tokens":4}}`, counted-4096, 4096)}
	setup(t, provider.Anthropic, f)
	s := New()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(string(body))))
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	rs := s.Trace(context.Background(), 0, 0).Routes
	if len(rs) != 1 || rs[0].Prompt == nil {
		t.Fatalf("%+v", rs)
	}
	p := rs[0].Prompt
	if p.Tokens != counted || p.Upstream() != counted-est.Tokens || partsOf(p)[PartSystem] != partsOf(est)[PartSystem] {
		t.Fatalf("route prompt %+v, want %d counted, %d of them added upstream, the system prompt at %d", p, counted, counted-est.Tokens, partsOf(est)[PartSystem])
	}
	pt, ok := s.PromptText(rs[0].ID, PartTools, false)
	if !ok {
		t.Fatal("tools not kept")
	}
	n := 0
	for _, it := range pt.Items {
		n += it.Tokens
	}
	if want := partsOf(est)[PartTools]; n < want-len(pt.Items) || n > want+len(pt.Items) {
		t.Fatalf("the tools' text lists %d tokens, the card %d", n, want)
	}
	if _, ok := s.PromptText(rs[0].ID, PartUpstream, false); ok {
		t.Fatal("the part added upstream has text")
	}
}
