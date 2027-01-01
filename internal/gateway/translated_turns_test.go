package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// A translated reply holds its request's body while it streams, and not the
// conversation parsed from it beside that, once it has said something. One a
// provider may go on with after a cut does until it makes a call.
func TestTranslatedRepliesLetTheirTurnsGo(t *testing.T) {
	if inOwnProcess(t) {
		return
	}
	const n = 4
	turn := strings.Repeat("some text of the conversation, ", 1200)
	data := func(s string) string { return "data: " + s + "\n\n" }
	named := func(s string) string {
		var ev struct{ Type string }
		if err := json.Unmarshal([]byte(s), &ev); err != nil {
			t.Fatal(err)
		}
		return "event: " + ev.Type + "\n" + data(s)
	}
	chat := func(s string) string {
		return data(`{"id":"c","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":"` + s + `"}}]}`)
	}
	responses := func(s string) string {
		return named(`{"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"content_index":0,"delta":"` + s + `"}`)
	}
	responsesBegin := named(`{"type":"response.created","response":{"id":"resp_1","object":"response","status":"in_progress","model":"m1","output":[]}}`) +
		named(`{"type":"response.output_item.added","output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","status":"in_progress","content":[]}}`)
	anthropic := func(s string) string {
		return named(`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"` + s + `"}}`)
	}
	anthropicBegin := named(`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[],"usage":{"input_tokens":9,"output_tokens":1}}}`) +
		named(`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"look","input":{}}}`)
	for _, c := range []struct {
		from, to provider.Protocol
		begin    string
		piece    func(string) string
		void     bool // thought its limit out first, and asked again with more room
	}{
		{provider.Anthropic, provider.Chat, "", chat, false},
		{provider.Anthropic, provider.Chat, "", chat, true},
		{provider.Responses, provider.Chat, "", chat, false},
		{provider.Anthropic, provider.Responses, responsesBegin, responses, false},
		{provider.Chat, provider.Anthropic, anthropicBegin, anthropic, false},
	} {
		name := string(c.from) + " to " + string(c.to)
		if c.void {
			name += ", asked again"
		}
		t.Run(name, func(t *testing.T) {
			fresh(t)
			said, release := make(chan struct{}), make(chan struct{})
			var voids atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asked, _ := io.ReadAll(r.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				if c.void && gjson.GetBytes(asked, "max_tokens").Int() == 8192 {
					voids.Add(1)
					io.WriteString(w, data(`{"choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"thinking"}}]}`)+
						data(`{"choices":[{"index":0,"delta":{},"finish_reason":"length"}],"usage":{"prompt_tokens":1000,"completion_tokens":8192,"completion_tokens_details":{"reasoning_tokens":8192}}}`)+data("[DONE]"))
					return
				}
				io.WriteString(w, c.begin+c.piece("first words"))
				w.(http.Flusher).Flush()
				<-said
				io.WriteString(w, c.piece("second words"))
				w.(http.Flusher).Flush()
				<-release
			}))
			t.Cleanup(up.Close)
			pr := provider.Provider{ID: "up", Name: "Up", Key: "k", Models: []string{"m1"}}
			switch c.to {
			case provider.Anthropic:
				pr.Anthropic = up.URL + "/v1"
			case provider.Responses:
				pr.Responses = up.URL + "/v1"
			default:
				pr.Chat = up.URL + "/v1"
			}
			if err := provider.Save(pr); err != nil {
				t.Fatal(err)
			}
			path, list, head := "/v1/messages", "messages", `"max_tokens":8192`
			tool := `{"name":"look","input_schema":{"type":"object"}}`
			switch c.from {
			case provider.Responses:
				path, list, head = "/v1/responses", "input", `"store":false`
				tool = `{"type":"function","name":"look","parameters":{"type":"object"}}`
			case provider.Chat:
				path = "/v1/chat/completions"
				tool = `{"type":"function","function":{"name":"look","parameters":{"type":"object"}}}`
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, `{"model":"up/m1","stream":true,%s,"tools":[%s],%q:[`, head, tool, list)
			for i := range 40 {
				fmt.Fprintf(&sb, `{"role":%q,"content":%q},`, []string{"user", "assistant"}[i%2], fmt.Sprint(i, turn))
			}
			sb.WriteString(`{"role":"user","content":"go on"}]}`)
			body := sb.String()
			h := New().Handler()
			first, second := make(chan struct{}, n), make(chan struct{}, n)
			before := heapAtRest()
			var wg sync.WaitGroup
			defer wg.Wait()
			once := sync.OnceFunc(func() { close(release) })
			defer once()
			for i := range n {
				wg.Go(func() {
					pr, pw := io.Pipe()
					go func() {
						saw(t, pr, "first words", first)
						saw(t, pr, "second words", second)
						io.Copy(io.Discard, pr)
					}()
					req := httptest.NewRequest("POST", path, strings.NewReader(body))
					req.Header.Set("x-session-id", fmt.Sprint("session-", i))
					h.ServeHTTP(&streamingHold{h: http.Header{}, w: pw}, req)
					pw.Close()
				})
			}
			for range n {
				<-first
			}
			close(said)
			for range n {
				<-second
			}
			most := int64(len(body)) * 8 / 5
			held := heapDownTo(before+n*most) - before
			t.Logf("%.2f times the body each", float64(held)/n/float64(len(body)))
			if got := voids.Load(); c.void && got != n {
				t.Errorf("%d replies were asked again, want %d", got, n)
			}
			if held/n > most {
				t.Errorf("%d replies to requests of %d KB hold %d KB, %.1f times the body each", n, len(body)>>10, held>>10, float64(held)/n/float64(len(body)))
			}
		})
	}
}

// A call repeating an id of the conversation goes under one of its own after
// the conversation is let go as before it.
func TestCallIDsKnownOnceTheTurnsAreLetGo(t *testing.T) {
	msgs := []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "go"}}}}
	for i := range 3 {
		msgs = append(msgs, Message{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: fmt.Sprintf("call_%d", i)}}})
	}
	for _, looked := range []int{0, scanFew} {
		ids := replyCallIDs{msgs: msgs, looked: looked}
		if looked > 0 {
			ids.distinct("call_9") // makes held
		}
		ids.say("call_8")
		ids.letTurns()
		if ids.msgs != nil {
			t.Fatal("the conversation is still held")
		}
		for id, same := range map[string]bool{"call_0": false, "call_2": false, "call_8": false, "call_5": true} {
			if got := ids.distinct(id); (got == id) != same {
				t.Errorf("after %d looks %q went as %q", looked, id, got)
			}
		}
	}
	// and the encoder's own, which is what a reply asks with
	var out bytes.Buffer
	req := &Request{Model: "m", Messages: msgs}
	enc, let := encoderLetting(provider.Chat, newSSEWriter(&streamingHold{h: http.Header{}, w: &out}), req)
	let()
	if req.Messages != nil {
		t.Error("the encoder's request still holds the conversation")
	}
	enc.event(Event{Kind: KToolStart, ID: "call_1", Name: "look"})
	enc.event(Event{Kind: KToolArgs, Text: "{}"})
	enc.event(Event{Kind: KToolStart, ID: "call_7", Name: "look"})
	if s := out.String(); strings.Contains(s, `"call_1"`) || !strings.Contains(s, distinctMark) || !strings.Contains(s, `"call_7"`) {
		t.Errorf("the calls went as %s", s)
	}
}

// Memory handed back before a reply's first word is looked at again when its
// conversation goes: what that leaves is handed back a minute later.
func TestTurnsLetGoAreSettled(t *testing.T) {
	const size = 40 << 20
	s, heap, gave := settling(t, time.Hour)
	// before all that follows, also by a clock that hasn't moved since:
	// Windows' can stand still for longer than this test takes
	began := monoNow() - 1
	heap.Store(300 << 20)
	readLong(t, s, longRequest)
	s.longLet(size, began)
	if s.settled.base != 300<<20 {
		t.Fatalf("base %d MB before memory was handed back", s.settled.base>>20)
	}
	s.settled.base = 100 << 20
	settleNow(s, 0)
	if gave.Load() != 1 || dueIn(s) {
		t.Fatalf("handed back %d times, looks again %v", gave.Load(), dueIn(s))
	}
	settleAfter = time.Hour
	// a short one's, and one begun since
	s.longLet(longRequest-1, began)
	s.longLet(size, monoNow())
	if dueIn(s) || s.settled.base != 100<<20 {
		t.Fatalf("looks again %v, base %d MB", dueIn(s), s.settled.base>>20)
	}
	s.longLet(size, began)
	if !dueIn(s) || s.settled.base != 60<<20 {
		t.Fatalf("looks again %v, base %d MB", dueIn(s), s.settled.base>>20)
	}
	settleNow(s, 0)
	if gave.Load() != 1 || !dueIn(s) {
		t.Fatal("handed back twice in a minute")
	}
	s.settled.mu.Lock()
	s.settled.gave -= settleApart
	s.settled.mu.Unlock()
	settleNow(s, 0)
	if gave.Load() != 2 {
		t.Fatalf("handed back %d times", gave.Load())
	}
	// a base smaller than what goes is none below zero, and not no base
	began = s.settled.gave - 1
	s.settled.base = 1 << 20
	s.longLet(size, began)
	if s.settled.base != 1 {
		t.Fatalf("base %d", s.settled.base)
	}
}

// A reply that lets its conversation go after memory was handed back has
// that looked at again. One that didn't outlast a look leaves it alone.
func TestTurnsLetGoLookedAtAgain(t *testing.T) {
	for _, back := range []bool{true, false} {
		t.Run(fmt.Sprintf("handed back %v", back), func(t *testing.T) {
			fresh(t)
			const base = 100 << 20
			_, heap, _ := settling(t, time.Hour)
			s := New()
			m := &s.settled
			m.held = heap.Load
			unarm := func() {
				if m.due != nil {
					m.due.Stop()
				}
				m.due = nil
			}
			var armed atomic.Bool
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				m.mu.Lock()
				armed.Store(m.due != nil) // the request's own look
				unarm()
				m.base = base
				if back {
					m.gave = monoNow() + time.Hour
				}
				m.mu.Unlock()
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", chatText("plain-lab", "there"), chatStop("plain-lab"))
			}))
			t.Cleanup(up.Close)
			if err := provider.Save(provider.Provider{ID: "od", Name: "OD", Key: "k", Models: []string{"plain-lab"}, Chat: up.URL + "/v1"}); err != nil {
				t.Fatal(err)
			}
			said := strings.Repeat("look at file 12 ", (longRequest+1<<10)/16)
			code, out := askTurn(s, "one", "/v1/messages",
				`{"model":"od/plain-lab","max_tokens":4000,"stream":true,"messages":[{"role":"user","content":"`+said+`"}]}`)
			if code != 200 || !strings.Contains(out, "there") || !armed.Load() {
				t.Fatalf("%d, asked %v: %s", code, armed.Load(), out)
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			looks, now := m.due != nil, m.base
			unarm()
			if looks != back || (now < base-longRequest) != back {
				t.Fatalf("looks again %v, base %d KB of %d", looks, now>>10, base>>10)
			}
		})
	}
}

// A reply that said nothing is asked for again with the whole conversation:
// it goes only once there is something said.
func TestVoidReplyAskedAgainWithItsConversation(t *testing.T) {
	for _, a := range voidPaths() {
		if !a.stream || strings.HasPrefix(a.name, "chat") || strings.HasPrefix(a.name, "gemini") {
			continue
		}
		// one goes on from a reply cut short, the other can't
		for _, model := range []string{"kimi-k9-lab", "plain-lab"} {
			t.Run(a.name+"/"+model, func(t *testing.T) {
				fresh(t)
				v := &spender{needs: 32768}
				var mu sync.Mutex
				var turns []string
				up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					b, _ := io.ReadAll(r.Body)
					mu.Lock()
					turns = append(turns, gjson.GetBytes(b, "messages").Raw)
					mu.Unlock()
					r.Body = io.NopCloser(bytes.NewReader(b))
					v.ServeHTTP(w, r)
				}))
				t.Cleanup(up.Close)
				if err := provider.Save(provider.Provider{ID: "od", Name: "OD", Key: "k", Models: []string{model}, Chat: up.URL + "/v1"}); err != nil {
					t.Fatal(err)
				}
				list := `[{"role":"user","content":"draw the page"},{"role":"assistant","content":"which one"},{"role":"user","content":"the first"}]`
				body := strings.NewReplacer(`[{"role":"user","content":"draw the page"}]`, list, `"draw the page"`, list).Replace(a.body("od/"+model, 8192))
				code, out := askTurn(New(), "one", a.path("od/"+model), body)
				if code != 200 || !strings.Contains(out, spenderSays) {
					t.Fatalf("%d, not answered: %s", code, out)
				}
				if len(turns) != 2 || turns[0] != turns[1] || !strings.Contains(turns[1], "which one") {
					t.Errorf("asked with %q", turns)
				}
			})
		}
	}
}
