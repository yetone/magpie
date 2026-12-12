package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// thinking stands in for a vendor that reasons before its stream shows
// anything: its headers at once, then lead, then the paced events.
type thinking struct {
	lead time.Duration
	paced
}

func (t *thinking) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.ReadAll(r.Body)
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	w.(http.Flusher).Flush()
	time.Sleep(t.lead)
	t.paced.ServeHTTP(w, r)
}

// unseenLead is how long the fake vendor reasons before its first event.
const unseenLead = 800 * time.Millisecond

// A reply whose reasoning its stream didn't show being written has its
// speed counted from when its request went to the vendor, the earliest
// it could have begun to reason (Anotiaww on X): counted from its first
// visible event, every output token over a window that left out the
// reasoning written before it read many times its pace, and one that
// showed no sign of it and no text, a tool call after hidden reasoning,
// told no speed at all, over half of a hidden-reasoning model's replies.
// A reply that showed its reasoning as it went, or none, is timed as
// before: from its first sign, or its first content.
func TestUnseenReasoningTimedFromTheRequest(t *testing.T) {
	// a tool call written over seven gaps, ~1s: a window under
	// usage.HeldWindowMs and under a quarter of the lead before it reads
	// as held back, and with two gaps (~300ms) a first event read 80ms
	// late on a busy machine did (#9911)
	chatTool := func(details string) []string {
		s := []string{`~data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"check","arguments":""}}]}}]}`}
		for _, a := range []string{`{`, `\"pa`, `th\"`, `:`, `\"a`, `.go\"`, `}`} {
			s = append(s, `~data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"`+a+`"}}]}}]}`)
		}
		return append(s,
			`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":5,"completion_tokens":420`+details+`}}`,
			`data: [DONE]`,
		)
	}
	// reasoning deltas, then an answer: thought is each delta's text
	chatThought := func(thought string, reasoning int) []string {
		return []string{
			`~data: {"choices":[{"delta":{"reasoning_content":"` + thought + `"}}]}`,
			`~data: {"choices":[{"delta":{"reasoning_content":"` + thought + `"}}]}`,
			`~data: {"choices":[{"delta":{"reasoning_content":"` + thought + `"}}]}`,
			`~data: {"choices":[{"delta":{"content":"Hello"}}]}`,
			`~data: {"choices":[{"delta":{"content":" there"}}]}`,
			`~data: {"choices":[{"delta":{"content":" friend"}}]}`,
			`data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":` + strconv.Itoa(reasoning+100) + `,"completion_tokens_details":{"reasoning_tokens":` + strconv.Itoa(reasoning) + `}}}`,
			`data: [DONE]`,
		}
	}
	// first is the block before the answer, its deltas after its start
	anthropic := func(first string, deltas ...string) []string {
		s := []string{
			`data: {"type":"message_start","message":{"id":"m","role":"assistant","model":"m1","content":[],"usage":{"input_tokens":5,"output_tokens":0}}}`,
			`~data: {"type":"content_block_start","index":0,"content_block":` + first + `}`,
		}
		for _, d := range deltas {
			s = append(s, `~data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"`+d+`"}}`)
		}
		return append(s,
			`data: {"type":"content_block_stop","index":0}`,
			`~data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Hello"}}`,
			`~data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":" there"}}`,
			`~data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":" friend"}}`,
			`data: {"type":"content_block_stop","index":1}`,
			`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":300}}`,
			`data: {"type":"message_stop"}`,
		)
	}
	// a real raw thought runs about 3 bytes a token (shownPerToken); a
	// summary a fraction of one
	raw := strings.Repeat("checking the path again ", 3) // 72 bytes a delta
	for _, c := range []struct {
		name   string
		proto  provider.Protocol
		events []string
		out    int
		// unseen: timed from the request; else from the first sign
		// (sign) or the first content
		unseen, sign bool
	}{
		{"hidden reasoning, then a tool call", provider.Chat, chatTool(`,"completion_tokens_details":{"reasoning_tokens":400}`), 420, true, false},
		{"a summary passed on as plain reasoning", provider.Chat, chatThought("first I look", 1400), 1500, true, false},
		{"sealed thinking first", provider.Anthropic, anthropic(`{"type":"redacted_thinking","data":"sealed-test"}`), 300, true, false},
		{"raw reasoning streamed whole", provider.Chat, chatThought(raw, 60), 160, false, true},
		{"a thinking block's start", provider.Anthropic, anthropic(`{"type":"thinking","thinking":""}`, raw, raw), 300, false, true},
		{"no reasoning", provider.Chat, chatTool(""), 420, false, false},
	} {
		for _, path := range []string{"/v1/chat/completions", "/v1/messages", "/v1/responses"} {
			t.Run(c.name+" "+path, func(t *testing.T) {
				fresh(t)
				up := httptest.NewServer(&thinking{lead: unseenLead, paced: paced{events: c.events, gap: 150 * time.Millisecond}})
				t.Cleanup(up.Close)
				p := provider.Provider{ID: "fake", Name: "Fake", Key: "k", Models: []string{"m1"}}
				if c.proto == provider.Anthropic {
					p.Anthropic = up.URL
				} else {
					p.Chat = up.URL + "/v1"
				}
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
				body := `{"model":"fake/m1","stream":true,"max_tokens":300,"messages":[{"role":"user","content":"hi"}]}`
				if path == "/v1/responses" {
					body = `{"model":"fake/m1","stream":true,"input":"hi"}`
				}
				s := New()
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
				u := lastUsage(t)
				if rec.Code != 200 || u.Output != c.out || u.TTFT < unseenLead.Milliseconds()*3/4 {
					t.Fatalf("%d %+v %s", rec.Code, u, rec.Body)
				}
				lead := unseenLead.Milliseconds() / 2
				n, w := u.Decode()
				switch {
				case c.unseen:
					// from the request going out, before the vendor's lead
					if u.FirstReasoning <= 0 || u.FirstReasoning > u.TTFT-lead {
						t.Fatalf("reasoning the stream didn't show timed from %d ms, the first content %d: %+v", u.FirstReasoning, u.TTFT, u)
					}
					if n != c.out || w != u.Millis-u.FirstReasoning {
						t.Fatalf("speed %d/%d; want all %d tokens over the %d ms from the request: %+v", n, w, c.out, u.Millis-u.FirstReasoning, u)
					}
				case c.sign:
					// its first sign, after the vendor's lead
					if u.FirstReasoning < unseenLead.Milliseconds()*3/4 || u.FirstReasoning > u.TTFT {
						t.Fatalf("reasoning the stream showed timed from %d ms; want its first sign, after the %v lead, by the first content %d: %+v", u.FirstReasoning, unseenLead, u.TTFT, u)
					}
					if n != c.out || w != u.Millis-u.FirstReasoning {
						t.Fatalf("speed %d/%d; want all %d from the first sign: %+v", n, w, c.out, u)
					}
				default:
					if u.FirstReasoning != 0 || n != c.out || w != u.Millis-u.TTFT {
						t.Fatalf("a reply with no reasoning: %d/%d, first reasoning %d; want all %d from its first content: %+v", n, w, u.FirstReasoning, c.out, u)
					}
				}
				r := lastRoute(s)
				if r.FirstReasoning != u.FirstReasoning || len(r.Tries) != 1 {
					t.Fatalf("the trace's first reasoning %d, the record's %d: %+v", r.FirstReasoning, u.FirstReasoning, r)
				}
				// the try's, from its own start, as the live speed reads it
				if try := r.Tries[0]; (try.FirstReasoning > 0) != (u.FirstReasoning > 0) || try.FirstReasoning > u.FirstReasoning {
					t.Fatalf("the try's first reasoning %d, the record's %d", try.FirstReasoning, u.FirstReasoning)
				}
			})
		}
	}
}

// Codex's own models through the ChatGPT backend: a turn whose reasoning
// is sealed and unsummarized, then a tool call, is timed from the request
// too, where before it told no speed.
func TestCodexBackendUnseenReasoningTimedFromTheRequest(t *testing.T) {
	setup(t, provider.Chat, &fake{t: t})
	v := &thinking{lead: unseenLead, paced: paced{events: []string{
		`~data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"c1","name":"check"}}`,
		`~data: {"type":"response.function_call_arguments.delta","delta":"{\"path\":"}`,
		`~data: {"type":"response.function_call_arguments.delta","delta":"\"a.go\"}"}`,
		`data: {"type":"response.completed","response":{"id":"r1","status":"completed","output":[],"usage":{"input_tokens":5,"output_tokens":420,"output_tokens_details":{"reasoning_tokens":400}}}}`,
	}, gap: 150 * time.Millisecond}}
	chatgpt(t, v.ServeHTTP)
	if code, body := codexPost(t, `{"model":"gpt-5.5","stream":true,"input":"hi"}`); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	u := lastUsage(t)
	if u.TTFT < unseenLead.Milliseconds()*3/4 || u.Reasoning != 400 {
		t.Fatalf("%+v", u)
	}
	if u.FirstReasoning <= 0 || u.FirstReasoning > u.TTFT-unseenLead.Milliseconds()/2 {
		t.Fatalf("sealed reasoning timed from %d ms, the first content %d: %+v", u.FirstReasoning, u.TTFT, u)
	}
	if n, w := u.Decode(); n != 420 || w != u.Millis-u.FirstReasoning {
		t.Fatalf("speed %d/%d; want all 420 over the %d ms from the request: %+v", n, w, u.Millis-u.FirstReasoning, u)
	}
}

// What a stream showed of its reasoning, in every protocol, beside what
// its vendor counted (unseenReasoning).
func TestUnseenReasoningEvidence(t *testing.T) {
	raw := strings.Repeat("a thought ", 6) // 60 bytes
	for _, c := range []struct {
		name    string
		events  []string
		counted int
		want    bool
	}{
		{"chat raw", []string{`data: {"choices":[{"delta":{"reasoning_content":"` + raw + `"}}]}`}, 20, false},
		{"chat summary", []string{`data: {"choices":[{"delta":{"reasoning":"` + raw + `"}}]}`}, 400, true},
		{"anthropic raw", []string{`data: {"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"` + raw + `"}}`}, 20, false},
		{"anthropic summary", []string{`data: {"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"` + raw + `"}}`}, 400, true},
		{"responses reasoning text", []string{`data: {"type":"response.reasoning_text.delta","delta":"` + raw + `"}`}, 20, false},
		{"responses reasoning text, a part", []string{`data: {"type":"response.reasoning_text.delta","delta":"` + raw + `"}`}, 400, true},
		// a Gemini thought is a summary however long (summaryPart)
		{"gemini thought", []string{`data: {"candidates":[{"content":{"parts":[{"text":"` + raw + `","thought":true}]}}]}`}, 20, true},
		// begun before its deltas: told by the start, however little shows
		{"thinking block, then a summary", []string{
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
			`data: {"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"brief"}}`,
		}, 400, false},
		{"reasoning item, then a summary", []string{
			`data: {"type":"response.output_item.added","item":{"type":"reasoning","summary":[]}}`,
			`data: {"type":"response.reasoning_summary_text.delta","delta":"brief"}`,
		}, 400, false},
		{"sealed first", []string{`data: {"type":"content_block_start","index":0,"content_block":{"type":"redacted_thinking","data":"sealed-test"}}`}, 0, true},
		{"sealed after a thinking block", []string{
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
			`data: {"type":"content_block_start","index":1,"content_block":{"type":"redacted_thinking","data":"sealed-test"}}`,
		}, 0, false},
		{"counted, none shown", []string{`data: {"choices":[{"delta":{"content":"hi"}}]}`}, 400, true},
		{"none", []string{`data: {"choices":[{"delta":{"content":"hi"}}]}`}, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := firstToken{start: time.Now().Add(-time.Second)}
			// paced over 150 ms each, so only what they show tells
			for i, ev := range c.events {
				f.start = time.Now().Add(-time.Second - time.Duration(i)*150*time.Millisecond)
				f.see([]byte(ev + "\n\n"))
				f.start = time.Now().Add(-time.Second - time.Duration(i)*150*time.Millisecond - 120*time.Millisecond)
				f.see([]byte(ev + "\n\n"))
			}
			if got := f.unseenReasoning(c.counted); got != c.want {
				t.Fatalf("unseen=%v; want %v (shown %d bytes, counted %d, sign %d, marked %v, sealed %v)", got, c.want, f.shown, c.counted, f.reasoningMs(), f.marked, f.sealed)
			}
		})
	}
}
