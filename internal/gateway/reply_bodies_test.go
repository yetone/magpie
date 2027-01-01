package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"weak"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// A reply streams for minutes, and once it has spoken nothing asks with its
// request again: another member of a group, or the model again after a
// loop, would have been asked before. Its body was held to its end all the
// same, and the agent's own from before its key was masked, the one with the
// note of what the placeholders are and the one with the vendor's name for
// the model beside it, four conversations in memory for each reply. Now none
// is, but what a turn kept for a previous_response_id is made of.
func TestStreamingRepliesKeepNoBody(t *testing.T) {
	const n = 4
	turn := strings.Repeat("some text of the conversation, ", 1200)
	for _, c := range []struct {
		proto             provider.Protocol
		path, list, begin string
		piece             func(string) string
	}{
		{provider.Anthropic, "/v1/messages", "messages",
			"event: message_start\ndata: " + `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m1","content":[],"usage":{"input_tokens":3,"cache_read_input_tokens":90000,"output_tokens":1}}}` + "\n\n" +
				"event: content_block_start\ndata: " + `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n",
			func(s string) string {
				return "event: content_block_delta\ndata: " + `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"` + s + `"}}` + "\n\n"
			}},
		{provider.Responses, "/v1/responses", "input",
			"event: response.created\ndata: " + `{"type":"response.created","response":{"id":"resp_1","object":"response","status":"in_progress","model":"m1","output":[]}}` + "\n\n" +
				"event: response.output_item.added\ndata: " + `{"type":"response.output_item.added","output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","content":[]}}` + "\n\n",
			func(s string) string {
				return "event: response.output_text.delta\ndata: " + `{"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"content_index":0,"delta":"` + s + `"}` + "\n\n"
			}},
		{provider.Chat, "/v1/chat/completions", "messages", "",
			func(s string) string {
				return "data: " + `{"id":"c","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":"` + s + `"}}]}` + "\n\n"
			}},
	} {
		for _, how := range []string{"as sent", "masked", "a name twice", "estimated", "kept", "kept masked", "resent", "resent masked", "in a group kept to its session"} {
			// kept for a previous_response_id, once it was answered; resent:
			// all but its end is in a turn kept already
			resent := strings.HasPrefix(how, "resent")
			kept := resent || strings.HasPrefix(how, "kept")
			if kept && c.proto != provider.Responses {
				continue
			}
			masked := strings.HasSuffix(how, "masked")
			t.Run(string(c.proto)+" "+how, func(t *testing.T) {
				fresh(t)
				// said: the first words of every reply were read. A reader
				// letting whichever reply go on let one whose first words
				// were still on their way, which then came with the second
				// as one piece: its reader waited for the second for good
				said, release := make(chan struct{}), make(chan struct{})
				up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					b, _ := io.ReadAll(r.Body)
					if got := bytes.Contains(b, []byte("{{API_KEY_")); got != masked {
						t.Errorf("sent masked %v, want %v", got, masked)
					}
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, c.begin+c.piece("first words"))
					w.(http.Flusher).Flush()
					<-said
					io.WriteString(w, c.piece("second words"))
					w.(http.Flusher).Flush()
					<-release
				}))
				t.Cleanup(up.Close)
				pr := provider.Provider{ID: "up", Name: "Up", Key: "k", Models: []string{"m1"}}
				switch c.proto {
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
				if how == "in a group kept to its session" { // nestedStays reads the request as written
					stayGroup(t, provider.Group{ID: "in", Members: []string{"up/m1"}, Affinity: provider.AffinitySession})
					stayGroup(t, provider.Group{ID: "out", Members: []string{"group/in"}})
				}
				if err := settings.Save(settings.Settings{Redact: masked}); err != nil {
					t.Fatal(err)
				}
				s := New()
				if c.proto == provider.Anthropic {
					// known to count its cache apart, as a vendor is from
					// its first reply on: the body isn't read for it
					s.cacheApart.Store("up\x00m1", true)
				}
				var sb strings.Builder
				fmt.Fprintf(&sb, `{"model":"up/m1","max_tokens":100,"stream":true,%q:[`, c.list)
				for i := range 40 {
					fmt.Fprintf(&sb, `{"role":%q,"content":%q},`, []string{"user", "assistant"}[i%2], fmt.Sprint(i, turn))
				}
				sb.WriteString(`{"role":"user","content":"my key is sk-proj-abcdEFGH1234ijklMNOP5678qrst"}]}`)
				body := sb.String()
				if how == "in a group kept to its session" {
					body = strings.Replace(body, `"model":"up/m1"`, `"model":"group/out"`, 1)
				}
				if c.proto == provider.Responses {
					// not kept for a previous_response_id, as Codex asks
					store := `"store":false,`
					if kept {
						store = ""
					}
					body = strings.Replace(body, `"max_tokens"`, store+`"max_output_tokens"`, 1)
				}
				if how == "a name twice" {
					body = strings.Replace(body, `"stream":true`, `"stream":false,"stream":true`, 1)
				}
				h := s.Handler()
				first, second := make(chan struct{}, n), make(chan struct{}, n)
				ask := func() {
					pr, pw := io.Pipe()
					go func() {
						saw(t, pr, "first words", first)
						saw(t, pr, "second words", second)
						io.Copy(io.Discard, pr)
					}()
					req := httptest.NewRequest("POST", c.path, strings.NewReader(body))
					if how == "estimated" {
						// one that reads its usage from the stream's start,
						// which is given the prompt's estimate (startFill)
						req.Header.Set(grokSessionHeader, "s")
					}
					h.ServeHTTP(&streamingHold{h: http.Header{}, w: pw}, req)
					pw.Close()
				}
				if resent {
					var q struct{ Input []json.RawMessage }
					if err := json.Unmarshal([]byte(body), &q); err != nil {
						t.Fatal(err)
					}
					scope := prevScope(httptest.NewRequest("POST", c.path, nil))
					last := prevResponses.kept(scope, nil, q.Input[:len(q.Input)-1])
					last.key = prevKey{scope, "resp_0"}
					prevResponses.put(last)
				}
				before := heapAtRest()
				var wg sync.WaitGroup
				defer wg.Wait()
				once := sync.OnceFunc(func() { close(release) })
				defer once()
				for range n {
					wg.Go(ask)
				}
				for range n {
					<-first
				}
				close(said)
				for range n {
					<-second
				}
				most := int64(len(body)) * 3 / 5
				switch {
				case how == "kept masked":
					// as it goes out, and as it came for the turn kept
					most = int64(len(body)) * 12 / 5
				case kept:
					most = int64(len(body)) * 8 / 5
				}
				held := heapDownTo(before+n*most) - before
				once()
				t.Logf("%.2f times the body each", float64(held)/n/float64(len(body)))
				if held/n > most {
					t.Errorf("%d replies to requests of %d KB hold %d KB, %.1f times the body each", n, len(body)>>10, held>>10, float64(held)/n/float64(len(body)))
				}
			})
		}
	}
}

// saw reads a stream as its agent does and says on seen when what has
// come of it.
func saw(t *testing.T, r io.Reader, what string, seen chan<- struct{}) {
	var got []byte
	buf := make([]byte, 4096)
	for !bytes.Contains(got, []byte(what)) {
		k, err := r.Read(buf)
		got = append(got, buf[:k]...)
		if err != nil {
			t.Errorf("the stream ended before %q: %q", what, got)
			break
		}
	}
	seen <- struct{}{}
}

// A body's hold ends once, early or as its request ends, and what ends it
// keeps none of its memory: run again after another body was held at the
// same place, it doesn't end that one's.
func TestHoldEndsOnce(t *testing.T) {
	body := func() []byte { return []byte(`{"messages":"` + strings.Repeat("a", validMemoMin) + `"}`) }
	isHeld := func(b []byte) bool {
		l := heldBodies.list.Load()
		return l != nil && slices.ContainsFunc(*l, func(h []byte) bool { return sameSlice(h, b) })
	}

	b := body()
	end := holdBodyScoped(b, nil)
	if end == nil || !isHeld(b) {
		t.Fatal("a long body isn't held")
	}
	endHold(b)
	if isHeld(b) {
		t.Error("a body is held after endHold")
	}
	again := holdBodyScoped(b, nil)
	if again == nil || !isHeld(b) {
		t.Fatal("a body whose hold ended isn't held again")
	}
	end()
	if !isHeld(b) {
		t.Error("the first hold's end, run after endHold, ended the second's")
	}
	again()
	again()
	if isHeld(b) {
		t.Error("a body is held after its hold's end")
	}
	endHold(b)       // held by nobody
	endHold(nil)     // nor these
	endHold(b[:100]) // too short to be

	at := weak.Make(&b[0])
	b = nil
	runtime.GC()
	runtime.GC()
	if at.Value() != nil {
		t.Error("the ends of holds that ended keep the body")
	}
	runtime.KeepAlive(end)
	runtime.KeepAlive(again)

	// ended by endHold alone, as the agent's own body is, its end waiting
	// for the request's
	b = body()
	end = holdBodyScoped(b, nil)
	at = weak.Make(&b[0])
	endHold(b)
	b = nil
	runtime.GC()
	runtime.GC()
	if at.Value() != nil {
		t.Error("the end of a hold endHold ended keeps the body")
	}
	runtime.KeepAlive(end)
}

// What a try was asked with is let go only once its reply is the agent's
// for good: not while it is held, nor while what passes is still read for
// a refusal another candidate would be asked over.
func TestOnceKept(t *testing.T) {
	for _, c := range []struct {
		name string
		over *refusalHandover
	}{{"the only candidate", nil}, {"another behind it", &refusalHandover{}}} {
		t.Run(c.name, func(t *testing.T) {
			h := newHoldWriter(httptest.NewRecorder(), true)
			h.over = c.over
			ran := [2]int{}
			h.onceKept(func() { ran[0]++ })
			h.onceKept(func() { ran[1]++ })
			h.Header().Set("Content-Type", "text/event-stream")
			h.WriteHeader(http.StatusOK)
			// held back yet: another try may still need what is let go
			h.Write([]byte(": ping\n\n"))
			if h.passing || ran != [2]int{} {
				t.Fatal("run before anything of the reply went through")
			}
			h.mu.Lock()
			h.passing = true
			h.mu.Unlock()
			if c.over != nil {
				h.Write([]byte(": ping\n\n"))
				if ran != [2]int{} {
					t.Fatal("run while the reply may yet be handed over")
				}
				c.over.spoke = true
			}
			for range 3 {
				h.Write([]byte(": ping\n\n"))
			}
			if ran != [2]int{1, 1} {
				t.Errorf("run %v times, want once each", ran)
			}
		})
	}
}

// A turn kept for a previous_response_id holds its own items once its reply
// ended, not the request's whole body they were read from: here as much
// again in its instructions.
func TestKeptTurnHoldsItsItemsOnly(t *testing.T) {
	// In a process of its own: what earlier tests left behind goes while this
	// one measures, and is counted as held or hides what is.
	const child = "MAGPIE_TEST_KEPT_TURN_HOLDS"
	if os.Getenv(child) != "1" {
		cmd := proc.CommandContext(t.Context(), os.Args[0], "-test.run=^TestKeptTurnHoldsItsItemsOnly$", "-test.v")
		cmd.Env = append(os.Environ(), child+"=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("what a kept turn holds: %v\n%s", err, out)
		}
		if !bytes.Contains(out, []byte("times the body each")) {
			t.Fatalf("nothing was measured:\n%s", out)
		}
		return
	}
	fresh(t)
	const n = 8
	var replies atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":%q,"object":"response","status":"completed","model":"m1","output":[{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"done","annotations":[]}]}],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}`, fmt.Sprint("resp_items_", replies.Add(1)))
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "up", Name: "Up", Key: "k", Models: []string{"m1"}, Responses: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	size := 0
	ask := func(i int) {
		text := strings.Repeat(fmt.Sprintf("some text of conversation %d, ", i), 36_000)
		body := fmt.Sprintf(`{"model":"up/m1","instructions":%q,"input":[{"role":"user","content":%q}]}`, text[:len(text)*9/10], text)
		size = len(body)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("status %d: %s", w.Code, w.Body)
		}
	}
	ask(0) // what a first request leaves for good
	turns := func() int {
		prevResponses.mu.Lock()
		defer prevResponses.mu.Unlock()
		return prevResponses.order.Len()
	}
	kept := turns()
	for i := range n {
		ask(i + 1)
	}
	if got := turns() - kept; got != n {
		t.Fatalf("%d turns kept, want %d", got, n)
	}
	// what goes when the turns do
	most, with := int64(size)*5/8, heapAtRest()
	prevResponses.mu.Lock()
	for range n {
		prevResponses.drop(prevResponses.order.Front())
	}
	prevResponses.mu.Unlock()
	held := with - heapAtRest()
	t.Logf("%.2f times the body each", float64(held)/n/float64(size))
	if held/n > most {
		t.Errorf("%d turns of requests of %d KB hold %d KB, %.1f times the body each", n, size>>10, held>>10, float64(held)/n/float64(size))
	}
}
