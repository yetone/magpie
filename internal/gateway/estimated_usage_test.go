package gateway

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// The Cursor plugin's "Estimate tool steps" option (plugins#1615): a tool
// step Cursor sends no count for tells the client an estimate of its
// prompt, marked magpie_estimated, so a client that compacts by
// prompt_tokens (OpenCode) sees how full its context is. magpie books
// only Cursor's real counts, which come later as a step's magpie_deferred.

const estimatedJSON = `{"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":1100,"completion_tokens":0,"total_tokens":1100,"prompt_tokens_details":{"cached_tokens":0,"cache_write_tokens":0},"magpie_native":{"accounting":"pending"},"magpie_estimated":{"prompt_tokens":1100,"completion_tokens":0}}}`

func TestEstimatedUsageToldNotBooked(t *testing.T) {
	s := newSniffer(provider.Chat, "text/event-stream")
	s.write([]byte("data: " + estimatedJSON + "\n\ndata: [DONE]\n\n"))
	u := s.usage()
	if u.prompt() != 1100 || u.Estimated == nil || u.Estimated.Input != 1100 {
		t.Fatalf("told %+v estimated %+v", u, u.Estimated)
	}
	if b := u.billed(); b.Input+b.Output+b.CacheRead+b.CacheWrite != 0 || b.Estimated != nil {
		t.Fatalf("billed %+v", b)
	}
	if rs := routeUsage("cursor", "m", "", u, "", ""); len(rs) != 0 {
		t.Fatalf("priced %+v", rs)
	}
	// a translated client is told the estimate
	d := &chatDecoder{}
	var c collector
	if err := d.decode(estimatedJSON, c.add); err != nil {
		t.Fatal(err)
	}
	res := c.finish()
	if a := res.Usage.anthropic(); a.InputTokens != 1100 {
		t.Fatalf("told Claude Code %+v", a)
	}
	if ch := res.Usage.chat(); ch["prompt_tokens"] != 1100 {
		t.Fatalf("told %v", ch)
	}
}

// with real counts and an estimate in the same usage, only the estimate
// comes off
func TestEstimatedUsageKeepsTheRealRest(t *testing.T) {
	u := Usage{Input: 1500, Output: 40, CacheRead: 300, Estimated: &Usage{Input: 1100}}
	if r := u.real(); r != (Usage{Input: 400, Output: 40, CacheRead: 300}) {
		t.Fatalf("real %+v", r)
	}
	// never below zero
	if r := (Usage{Input: 10, Estimated: &Usage{Input: 1100, Output: 5}}).real(); r != (Usage{}) {
		t.Fatalf("real %+v", r)
	}
}

// A 3-step turn (two tool steps, then the answer) as the plugin sends it,
// with the option off and on, on its native path (a retained Run: the
// final step bills both tool steps as magpie_deferred) and its stateless
// path (each step collects the one before). The ledger's totals are
// Cursor's real counts either way; with the option on the client is told
// the estimate on each tool step.
func TestEstimatedUsageThreeStepTurnBooksTheSame(t *testing.T) {
	believeMarks(t)
	const (
		zero  = `"prompt_tokens":0,"completion_tokens":0,"total_tokens":0,"prompt_tokens_details":{"cached_tokens":0,"cache_write_tokens":0}`
		real3 = `"prompt_tokens":1400,"completion_tokens":70,"total_tokens":1470,"prompt_tokens_details":{"cached_tokens":1200,"cache_write_tokens":0}`
		def1  = `"magpie_deferred":{"prompt_tokens":1000,"completion_tokens":50,"cached_tokens":800,"cache_write_tokens":0}`
		def2  = `"magpie_deferred":{"prompt_tokens":1200,"completion_tokens":60,"cached_tokens":1000,"cache_write_tokens":0}`
		def12 = `"magpie_deferred":{"prompt_tokens":2200,"completion_tokens":110,"cached_tokens":1800,"cache_write_tokens":0}`
		pend  = `"magpie_native":{"accounting":"pending"}`
	)
	est := func(n string) string {
		return `"prompt_tokens":` + n + `,"completion_tokens":0,"total_tokens":` + n + `,"prompt_tokens_details":{"cached_tokens":0,"cache_write_tokens":0},"magpie_estimated":{"prompt_tokens":` + n + `,"completion_tokens":0}`
	}
	turns := map[string]map[bool][3]string{
		"native": {
			false: {zero + "," + pend, zero + "," + pend, real3 + "," + def12},
			true:  {est("1100") + "," + pend, est("1300") + "," + pend, real3 + "," + def12},
		},
		"stateless": {
			false: {zero, zero + "," + def1, real3 + "," + def2},
			true:  {est("1100"), est("1300") + "," + def1, real3 + "," + def2},
		},
	}
	call := `{"index":0,"id":"call_1","type":"function","function":{"name":"read","arguments":"{}"}}`
	streamed := func(step int, u string) string {
		if step < 2 {
			return sse(`data: {"id":"c","model":"m1","choices":[{"index":0,"delta":{"tool_calls":[`+call+`]}}]}`,
				`data: {"id":"c","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{`+u+`}}`, "data: [DONE]")
		}
		return sse(`data: {"id":"c","model":"m1","choices":[{"index":0,"delta":{"content":"ok"}}]}`,
			`data: {"id":"c","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{`+u+`}}`, "data: [DONE]")
	}
	whole := func(step int, u string) string {
		if step < 2 {
			return `{"id":"c","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[` + call + `]},"finish_reason":"tool_calls"}],"usage":{` + u + `}}`
		}
		return `{"id":"c","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{` + u + `}}`
	}
	const (
		chatTools = `"tools":[{"type":"function","function":{"name":"read","parameters":{"type":"object"}}}]`
		msgTools  = `"tools":[{"name":"read","input_schema":{"type":"object"}}]`
	)
	routes := []struct {
		name, ctype, path, request, told string
		reply                            func(int, string) string
	}{
		{"chat reply", "application/json", "/v1/chat/completions", `{"model":"m1",` + chatTools + `,"messages":[{"role":"user","content":"hi"}]}`, `"prompt_tokens":%s`, whole},
		{"chat stream", "", "/v1/chat/completions", `{"model":"m1","stream":true,` + chatTools + `,"messages":[{"role":"user","content":"hi"}]}`, `"prompt_tokens":%s`, streamed},
		{"translated for Claude Code", "", "/v1/messages", `{"model":"m1","max_tokens":10,"stream":true,` + msgTools + `,"messages":[{"role":"user","content":"hi"}]}`, `"input_tokens":%s`, streamed},
	}
	type totals struct{ in, out, read, write int }
	for _, path := range []string{"native", "stateless"} {
		for _, rt := range routes {
			t.Run(path+"/"+rt.name, func(t *testing.T) {
				booked := map[bool]totals{}
				for _, on := range []bool{false, true} {
					f := &fake{ctype: rt.ctype}
					setup(t, provider.Chat, f)
					start := time.Now()
					for step, u := range turns[path][on] {
						f.reply = rt.reply(step, u)
						code, body := post(t, rt.path, rt.request)
						if code != 200 {
							t.Fatalf("step %d: %d %s", step+1, code, body)
						}
						if on && step < 2 {
							n := []string{"1100", "1300"}[step]
							if want := strings.Replace(rt.told, "%s", n, 1); !strings.Contains(body, want) {
								t.Errorf("on, step %d: the client wasn't told %s: %s", step+1, want, body)
							}
						}
					}
					var got totals
					recs := usage.Load(time.Time{})
					n := 0
					for _, r := range recs {
						if r.Time.Before(start.Add(-time.Second)) {
							continue
						}
						n++
						got.in += r.Input
						got.out += r.Output
						got.read += r.CacheRead
						got.write += r.CacheWrite
					}
					if n != 3 {
						t.Fatalf("on=%v: %d records %+v", on, n, recs)
					}
					booked[on] = got
				}
				// Cursor's real counts: 1000/800/50, 1200/1000/60, 1400/1200/70
				want := totals{in: 600, out: 180, read: 3000}
				if booked[false] != want || booked[true] != want {
					t.Fatalf("booked off %+v on %+v, want %+v", booked[false], booked[true], want)
				}
			})
		}
	}
}
