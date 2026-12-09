package gateway

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// tuiUsage is a message's usage as Claude Code tells it: in the
// transcript's form, the status line's (claudetui's status) the same.
type tuiUsage struct{ in, read, write, out int }

func (u tuiUsage) json() string {
	return fmt.Sprintf(`{"input_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d,"output_tokens":%d}`, u.in, u.read, u.write, u.out)
}

// status is a line the helper tells what Claude Code's status line said
// on (claudetui.StatusSubtype).
func (u tuiUsage) status() string {
	return `{"type":"system","subtype":"magpie_status","usage":` + u.json() + `}`
}

func tuiRowUsed(id, block, stop string, u tuiUsage) string {
	return `{"type":"assistant","message":{"id":"` + id + `","model":"claude-haiku-5-5","role":"assistant","content":[` + block + `],"stop_reason":"` + stop + `","usage":` + u.json() + `}}`
}

// replyIn is one reply as a client of proto is told it: the prompt it was
// told (input with the cache's reads and writes, as each protocol counts
// it), and what the ledger records.
func (c *tuiCalls) replyIn(proto provider.Protocol, seg chan Event) (prompt int, ledger Usage, raw string) {
	c.t.Helper()
	path := map[provider.Protocol]string{provider.Anthropic: "/v1/messages", provider.Chat: "/v1/chat/completions", provider.Responses: "/v1/responses"}[proto]
	done := make(chan struct{})
	rec := httptest.NewRecorder()
	go func() {
		defer close(done)
		relay(rec, httptest.NewRequest("POST", path, nil), proto, "Claude Code", &Request{Model: "claude-haiku-5-5", Stream: true}, seg, &ledger,
			func() {}, nil, func(string, string, bool) {})
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		c.t.Fatal("the reply never ended")
	}
	raw = rec.Body.String()
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if u, ok := v["usage"].(map[string]any); ok {
				n := func(k string) int { f, _ := u[k].(float64); return int(f) }
				p := 0
				switch proto {
				case provider.Anthropic:
					p = n("input_tokens") + n("cache_read_input_tokens") + n("cache_creation_input_tokens")
				case provider.Chat:
					p = n("prompt_tokens")
				case provider.Responses:
					p = n("input_tokens")
				}
				prompt = max(prompt, p)
			}
			for _, x := range v {
				walk(x)
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	for _, l := range strings.Split(raw, "\n") {
		data, ok := strings.CutPrefix(l, "data: ")
		var v any
		if ok && json.Unmarshal([]byte(data), &v) == nil {
			walk(v)
		}
	}
	return prompt, ledger, raw
}

// Claude Code 2.1.339 writes a message calling a client's tool only once
// the call is answered (#9441), and loads no tap (#9445): each call tells
// the client itself, before anything in the transcript says what its
// message cost. Such a reply went out with no usage at all, 0 tokens,
// no cache and no cost in the Requests list, and New-API counted its
// prompt itself; the message's counts came a reply later, as that one's
// Deferred, its output added to that one's (ZoeCats on Discord). The
// status line says them as the message ends, before it is written: each
// call's reply tells its own message's usage, in every protocol, whether
// the status line spoke before its call or while the call waited, and
// the answer's reply only the answer's, nothing deferred.
func TestClaudeTUICallToldWithItsUsage(t *testing.T) {
	for _, proto := range []provider.Protocol{provider.Anthropic, provider.Chat, provider.Responses} {
		for _, when := range []string{"before its call", "while its call waits"} {
			t.Run(string(proto)+"/"+when, func(t *testing.T) {
				c := newTUICalls(t)
				was, gap := statusWait, sameMessageGap
				statusWait = 10 * time.Second // the status line comes well within it
				sameMessageGap = 50 * time.Millisecond
				t.Cleanup(func() { statusWait, sameMessageGap = was, gap })
				seg := c.run.segment
				c.write(tuiUsage{}.status()) // as Claude Code starts: no message yet
				for i := 1; i <= 3; i++ {
					id, args := "toolu_"+itoa(i), `{"p":`+itoa(i)+`}`
					u := tuiUsage{in: 100 * i, read: 300000 * i, write: 1000 * i, out: 20 + i}
					time.Sleep(3 * sameMessageGap) // Anthropic's round trip after the last result
					if when == "before its call" {
						c.write(u.status())
						c.call(id, args)
					} else {
						c.call(id, args)
						time.Sleep(callFirst * 3) // the call waits on the status line now
						c.write(u.status())
					}
					prompt, ledger, raw := c.replyIn(proto, seg)
					b := ledger.billed()
					if prompt != u.in+u.read+u.write || ledger.Deferred != nil ||
						b.Input != u.in || b.CacheRead != u.read || b.CacheWrite != u.write || b.Output != u.out {
						t.Fatalf("call %d's reply told prompt %d, recorded %+v (deferred %+v); want its message's %+v:\n%s", i, prompt, b, ledger.Deferred, u, raw)
					}
					seg = c.answer(id)
					c.write(
						tuiRowUsed("msg_"+itoa(i), tuiCall(id, i), "tool_use", u),
						`{}`,
					)
				}
				ans := tuiUsage{in: 7, read: 1200000, write: 500, out: 9}
				c.write(ans.status(), tuiRowUsed("msg_ans", `{"type":"text","text":"done"}`, "end_turn", ans), tuiDone)
				prompt, ledger, raw := c.replyIn(proto, seg)
				b := ledger.billed()
				if prompt != ans.in+ans.read+ans.write || ledger.Deferred != nil ||
					b.Input != ans.in || b.CacheRead != ans.read || b.CacheWrite != ans.write || b.Output != ans.out {
					t.Fatalf("the answer's reply told prompt %d, recorded %+v (deferred %+v); want only its own %+v:\n%s", prompt, b, ledger.Deferred, ans, raw)
				}
			})
		}
	}
}

// A status line that says nothing new within statusWait (a Claude Code
// that runs none tells nothing at all) leaves the call's usage to the
// next reply, as before: it is never another message's, and never lost.
func TestClaudeTUICallUsageLateStatus(t *testing.T) {
	logs := keepLog(t)
	c := newTUICalls(t)
	was := statusWait
	statusWait = 100 * time.Millisecond
	t.Cleanup(func() { statusWait = was })
	prev := tuiUsage{in: 5, read: 1000, write: 10, out: 4}
	seg := c.run.segment
	// the message before, told and written: its status line says it again
	c.write(prev.status(), tuiRowUsed("msg_0", `{"type":"text","text":"hi"}`, "end_turn", prev), tuiDone)
	if _, ledger, raw := c.replyIn(provider.Anthropic, seg); ledger.billed().Input != prev.in {
		t.Fatalf("first reply %+v:\n%s", ledger, raw)
	}
	seg = c.run.attach()
	c.write(prev.status())
	c.call("toolu_1", `{"p":1}`)
	prompt, ledger, raw := c.replyIn(provider.Anthropic, seg)
	if prompt != 0 || ledger.billed().Input != 0 {
		t.Fatalf("the call was told the message before's usage: prompt %d, %+v:\n%s", prompt, ledger, raw)
	}
	if !strings.Contains(logs.String(), "status line told no usage") {
		t.Fatalf("no word of the wait:\n%s", logs.String())
	}
	late := tuiUsage{in: 6, read: 2000, write: 20, out: 8}
	seg = c.answer("toolu_1")
	c.write(late.status(), tuiRowUsed("msg_1", tuiCall("toolu_1", 1), "tool_use", late), `{}`)
	ans := tuiUsage{in: 7, read: 3000, write: 30, out: 9}
	c.write(ans.status(), tuiRowUsed("msg_ans", `{"type":"text","text":"done"}`, "end_turn", ans), tuiDone)
	_, ledger, raw = c.replyIn(provider.Anthropic, seg)
	b := ledger.billed()
	if b.Input != late.in+ans.in || b.CacheRead != late.read+ans.read || b.Output != late.out+ans.out {
		t.Fatalf("the late message's usage wasn't billed with the next reply: %+v:\n%s", b, raw)
	}
}

// A message's second call is made once its first is answered, and
// Claude Code writes the message a line a block, each line with the
// message's usage (2.1.339 against a stand-in, MAGPIE_REAL_PACE): the
// line with the first call before the second is made, the second's
// after. The status line drew the message as it streamed, with no output
// yet, and the first call took that; it said the output once the message
// ended, after the call was told. The second call waits for no status
// line and tells no prompt again (the first told the message's); the
// output the first call's reply didn't have is told with the next reply,
// so nothing is lost and nothing counted twice.
func TestClaudeTUISecondCallNoStatusWait(t *testing.T) {
	c := newTUICalls(t)
	was := statusWait
	statusWait = 10 * time.Second
	t.Cleanup(func() { statusWait = was })
	u := tuiUsage{in: 100, read: 300000, write: 1000, out: 40}
	streaming := u
	streaming.out = 0
	seg := c.run.segment
	c.write(tuiUsage{}.status(), streaming.status())
	c.call("toolu_1", `{"p":1}`)
	prompt, ledger, raw := c.replyIn(provider.Responses, seg)
	if prompt != u.in+u.read+u.write {
		t.Fatalf("the first call's reply told prompt %d:\n%s", prompt, raw)
	}
	told := ledger.billed().Output
	c.write(u.status()) // drawn again as the message ended
	seg = c.answer("toolu_1")
	c.write(
		tuiRowUsed("msg_1", `{"type":"text","text":"reading two"}`, "tool_use", u),
		tuiRowUsed("msg_1", tuiCall("toolu_1", 1), "tool_use", u),
	)
	began := time.Now()
	c.call("toolu_2", `{"p":2}`)
	prompt, ledger, raw = c.replyIn(provider.Responses, seg)
	if took := time.Since(began); took > statusWait/2 {
		t.Fatalf("the second call waited %v for a status line", took)
	}
	if b := ledger.billed(); prompt != 0 || b.Input+b.CacheRead+b.CacheWrite != 0 {
		t.Fatalf("the second call told the message's prompt again: prompt %d, %+v:\n%s", prompt, b, raw)
	}
	told += ledger.billed().Output
	seg = c.answer("toolu_2")
	c.write(tuiRowUsed("msg_1", tuiCall("toolu_2", 2), "tool_use", u), `{}`)
	ans := tuiUsage{in: 7, read: 301500, write: 20, out: 9}
	c.write(ans.status(), tuiRowUsed("msg_ans", `{"type":"text","text":"done"}`, "end_turn", ans), tuiDone)
	_, ledger, raw = c.replyIn(provider.Responses, seg)
	b := ledger.billed()
	if b.Input != ans.in || b.CacheRead != ans.read || b.CacheWrite != ans.write {
		t.Fatalf("the answer's reply recorded %+v (deferred %+v); want only its own prompt %+v:\n%s", b, ledger.Deferred, ans, raw)
	}
	if told+b.Output != u.out+ans.out {
		t.Fatalf("output billed %d over the replies, want %d (%d and %d)", told+b.Output, u.out+ans.out, u.out, ans.out)
	}
}
