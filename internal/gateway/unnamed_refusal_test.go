package gateway

import (
	"cmp"
	"crypto/sha256"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// unnamedRefusals are Command Code's ways to refuse a request without a
// word of what is wrong with it: as #11530 shows it, as its Responses
// endpoint sends it, and as an older plugin worded it.
var unnamedRefusals = []string{
	`{"error":{"message":"The provider rejected this request.","type":"invalid_request_error"}}`,
	`{"error":{"message":"Command Code Plan: The provider rejected this request. (type: invalid_request_error)","type":"invalid_request_error"}}`,
	`{"error":{"message":"The provider rejected this request","type":"invalid_request_error","param":"input"}}`,
	commandCodeInputOnly,
	commandCodeInputValue,
}

// refuser is a Responses upstream answering every request, or each with
// sealed reasoning of another's in it (foreign, a's unless set), with err
// as a 400, or, begun, as the end of a reply it had begun.
type refuser struct {
	always  bool
	begun   bool
	foreign string
	err     string
	mu      sync.Mutex
	bodies  []string
}

func (f *refuser) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.bodies = append(f.bodies, string(b))
	f.mu.Unlock()
	if f.always || strings.Contains(string(b), cmp.Or(f.foreign, "sealed-by-a")) {
		if f.begun {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(
				`data: {"type":"response.created","response":{"id":"r1","model":"m"}}`,
				`data: {"type":"response.output_text.delta","delta":"half of it"}`,
				`data: {"type":"response.failed","response":{"id":"r1","status":"failed",`+strings.TrimPrefix(f.err, "{")+`}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		io.WriteString(w, f.err)
		return
	}
	(&sealer{name: "b"}).ServeHTTP(w, r)
}

func (f *refuser) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.bodies
	f.bodies = nil
	return out
}

// movedToB is a conversation a answered two turns of, a down now, so that
// b, answering as f does, is asked next.
func movedToB(t *testing.T, f *refuser) (*Server, *sealer) {
	t.Helper()
	fresh(t)
	a := &sealer{name: "a"}
	stayUpstreams(t, a)
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "b", Name: "B", Key: "k-b", Models: []string{"m"}, Responses: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	stayGroup(t, provider.Group{ID: "r", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered})
	s := New()
	first := rUser("count the lines")
	if who, _ := stayAsk(t, s, "one", piPreamble, first); who != "a" {
		t.Fatalf("first on %s", who)
	}
	if who, _ := stayAsk(t, s, "one", piPreamble, first, rSeal("a"), rCalled("c1")); who != "a" {
		t.Fatalf("second on %s", who)
	}
	a.down = true
	return s, a
}

func postR(s *Server, items ...string) (int, string) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"group/r","stream":true,"instructions":`+quote(piPreamble)+`,"input":[`+join(items...)+`]}`))
	req.Header.Set("session_id", "one")
	s.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// Command Code refuses another provider's sealed reasoning without saying
// so, "The provider rejected this request. (type: invalid_request_error)",
// and each resend of the session was refused the same (netfishx on X,
// #11530). A 400 that names nothing, of a request known to carry what
// another sealed, is asked once more without it; the conversation's later
// turns leave it out from the start, and the account doesn't rest.
func TestUnnamedRefusalOfForeignSeals(t *testing.T) {
	for _, refusal := range unnamedRefusals {
		f := &refuser{err: refusal}
		s, _ := movedToB(t, f)
		moved := []string{rUser("count the lines"), rSeal("a"), rCalled("c1"), rSeal("a"), rCalled("c2")}
		code, body := postR(s, moved...)
		if code != 200 || !strings.Contains(body, "from b") {
			t.Errorf("%s\nafter the move: %d %s", refusal, code, body)
			continue
		}
		if got := f.sent(); len(got) != 2 || strings.Count(got[0], "sealed-by-a") != 2 || strings.Contains(got[1], "sealed-by-") {
			t.Errorf("%s\nb was sent %q", refusal, got)
		}
		r := lastRoute(s)
		if n := len(r.Tries); n < 2 || r.Tries[n-2].Fail != failForeign || r.Tries[n-1].Status != 200 {
			t.Errorf("%s\ntries: %+v", refusal, r.Tries)
		}
		if code, body := postR(s, append(moved, rSeal("b"), rCalled("c3"))...); code != 200 || !strings.Contains(body, "from b") {
			t.Errorf("%s\nthe next turn: %d %s", refusal, code, body)
		}
		if got := f.sent(); len(got) != 1 || strings.Contains(got[0], "sealed-by-a") || !strings.Contains(got[0], "sealed-by-b") {
			t.Errorf("%s\nb was then sent %q", refusal, got)
		}
	}
}

// Asked again only for that: a 400 that names a cause goes back at once,
// and so does an unnamed one of a request with no other's seal in it, or
// with one not known to be another's; refused again without them, the
// refusal goes back too, and the seals go along again next time.
func TestUnnamedRefusalAskedAgainOnlyForSeals(t *testing.T) {
	moved := []string{rUser("count the lines"), rSeal("a"), rCalled("c1"), rSeal("a"), rCalled("c2")}
	for _, named := range []string{
		`{"error":{"message":"The provider rejected this request (type: invalid_request_error, param: tools[3].parameters).","type":"invalid_request_error"}}`,
		`{"error":{"message":"The provider rejected this request.","type":"invalid_request_error","param":"temperature"}}`,
		`{"error":{"message":"The provider rejected this request.","type":"invalid_request_error","code":"context_length_exceeded"}}`,
		`{"error":{"message":"The provider rejected this request: the prompt is too long","type":"invalid_request_error"}}`,
		`{"error":{"message":"Invalid value for reasoning.effort","type":"invalid_request_error"}}`,
	} {
		f := &refuser{always: true, err: named}
		s, _ := movedToB(t, f)
		// its words reach the agent as they came
		if code, body := postR(s, moved...); code != 400 || !strings.Contains(body, gjson.Get(named, "error.message").String()) {
			t.Errorf("%s\n%d %s", named, code, body)
		}
		if got := f.sent(); len(got) != 1 || strings.Count(got[0], "sealed-by-a") != 2 {
			t.Errorf("%s\nb was sent %q", named, got)
		}
	}

	f := &refuser{always: true, err: unnamedRefusals[0]}
	s, _ := movedToB(t, f)
	if code, body := postR(s, rUser("count the lines"), rCalled("c1")); code != 400 || !strings.Contains(body, "The provider rejected this request") {
		t.Errorf("no seals: %d %s", code, body)
	}
	if got := f.sent(); len(got) != 1 {
		t.Errorf("no seals: b was asked %d times", len(got))
	}
	for range 2 {
		if code, body := postR(s, moved...); code != 400 || !strings.Contains(body, "The provider rejected this request") {
			t.Errorf("refused again: %d %s", code, body)
		}
		if got := f.sent(); len(got) != 2 || strings.Count(got[0], "sealed-by-a") != 2 || strings.Contains(got[1], "sealed-by-") {
			t.Errorf("refused again: b was sent %q", got)
		}
	}

	// what it sealed itself is no reason to ask again
	f = &refuser{err: unnamedRefusals[0]}
	s, _ = movedToB(t, f)
	if code, body := postR(s, moved...); code != 200 {
		t.Fatalf("after the move: %d %s", code, body)
	}
	f.sent()
	f.always = true
	if code, body := postR(s, append(moved, rSeal("b"), rCalled("c3"))...); code != 400 || !strings.Contains(body, "The provider rejected this request") {
		t.Errorf("its own seal: %d %s", code, body)
	}
	if got := f.sent(); len(got) != 1 || !strings.Contains(got[0], "sealed-by-b") {
		t.Errorf("its own seal: b was sent %q", got)
	}

	f = &refuser{always: true, err: unnamedRefusals[0]}
	s, _ = movedToB(t, f)
	sticks.Lock()
	sticks.m = map[string]stick{}
	sticks.Unlock()
	if code, _ := postR(s, rUser("count the lines"), rSeal("someone"), rCalled("c1")); code != 400 {
		t.Errorf("a seal nobody is known to have made: %d", code)
	}
	if got := f.sent(); len(got) != 1 {
		t.Errorf("a seal nobody is known to have made: b was asked %d times", len(got))
	}
}

// A reply that ends so once it has begun has reached the agent, and been
// paid for: nobody is asked again, whatever the request carries.
func TestUnnamedRefusalOfABegunReply(t *testing.T) {
	f := &refuser{begun: true, err: unnamedRefusals[0]}
	s, _ := movedToB(t, f)
	_, body := postR(s, rUser("count the lines"), rSeal("a"), rCalled("c1"), rSeal("a"), rCalled("c2"))
	if strings.Count(body, "half of it") != 1 || !strings.Contains(body, "The provider rejected this request") {
		t.Errorf("the agent got %s", body)
	}
	if got := f.sent(); len(got) != 1 {
		t.Errorf("b was asked %d times", len(got))
	}
}

// magpieRestarted forgets what magpie keeps in memory alone of who sealed what
// and who refused it, and reads who answered from disk, as a start does.
func magpieRestarted() {
	flushSticks()
	sticks.Lock()
	sticks.m, sticks.from, sticks.mod = map[string]stick{}, "", time.Time{}
	sticks.Unlock()
	sealedWho.Lock()
	sealedWho.m = map[[sha256.Size]byte]sealing{}
	sealedWho.Unlock()
	refusedSeals.Lock()
	refusedSeals.m = map[string]sealsRefused{}
	refusedSeals.Unlock()
}

// Who sealed what is kept in memory: magpie started again (each update
// does) between the two providers' answers, or after them, still finds
// what the first one sealed, and takes the second's own for nobody else's.
func TestUnnamedRefusalAfterARestart(t *testing.T) {
	moved := []string{rUser("count the lines"), rSeal("a"), rCalled("c1"), rSeal("a"), rCalled("c2")}
	f := &refuser{err: unnamedRefusals[0]}
	s, _ := movedToB(t, f)
	magpieRestarted()
	if code, body := postR(s, moved...); code != 200 || !strings.Contains(body, "from b") {
		t.Fatalf("started again before the move: %d %s", code, body)
	}
	if got := f.sent(); len(got) != 2 || strings.Contains(got[1], "sealed-by-") {
		t.Errorf("started again before the move: b was sent %q", got)
	}
	moved = append(moved, rSeal("b"), rCalled("c3"))
	magpieRestarted()
	if code, body := postR(s, moved...); code != 200 || !strings.Contains(body, "from b") {
		t.Fatalf("started again after it: %d %s", code, body)
	}
	if got := f.sent(); len(got) != 2 || strings.Contains(got[1], "sealed-by-a") || !strings.Contains(got[1], "sealed-by-b") {
		t.Errorf("started again after it: b was sent %q", got)
	}
}

// A client of another API carries sealed reasoning in its calls' ids (Grok's
// alone, carryReasoning): a provider refusing it without saying so is asked
// again without it too, and its next turns leave it out.
func TestUnnamedRefusalOfCarriedReasoning(t *testing.T) {
	reply, err := os.ReadFile(grokReasonedCallFile)
	if err != nil {
		t.Fatal(err)
	}
	item := grokReasoningItem(t, reply)
	paths := map[provider.Protocol]string{provider.Anthropic: "/v1/messages", provider.Chat: "/v1/chat/completions"}
	var mu sync.Mutex
	down := false
	grok := &grokCallUp{reply: reply}
	pid := besideFake(t, "grok", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		out := down
		mu.Unlock()
		if out {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(429)
			io.WriteString(w, `{"error":{"message":"slow down"}}`)
			return
		}
		grok.ServeHTTP(w, r)
	}))
	sealed := quote(item["encrypted_content"].(string))
	f := &refuser{err: unnamedRefusals[0], foreign: sealed}
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "b", Name: "B", Key: "k-b", Models: []string{"m"}, Responses: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	stayGroup(t, provider.Group{ID: "r", Members: []string{pid + "/fake-resp", "b/m"}, Routing: provider.Ordered})
	s := New()
	for _, from := range []provider.Protocol{provider.Anthropic, provider.Chat} {
		ask := func(id string) []byte {
			t.Helper()
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", paths[from], strings.NewReader(grokAsk(from, "group/r", id, true)))
			req.Header.Set("session_id", string(from))
			s.Handler().ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatalf("%s: %d %s", from, rec.Code, rec.Body)
			}
			return rec.Body.Bytes()
		}
		mu.Lock()
		down = false
		mu.Unlock()
		noRests()
		id := askedCallID(t, from, ask(""), true)
		mu.Lock()
		down = true
		mu.Unlock()
		if body := ask(id); !strings.Contains(string(body), "from b") {
			t.Fatalf("%s: %s", from, body)
		}
		if got := f.sent(); len(got) != 2 || !strings.Contains(got[0], sealed) || strings.Contains(got[1], sealed) {
			t.Errorf("%s: b was sent %q", from, got)
		}
		ask(id)
		if got := f.sent(); len(got) != 1 || strings.Contains(got[0], sealed) {
			t.Errorf("%s: b was then sent %q", from, got)
		}
	}
}

// Only a 400 that says nothing of its cause is unnamed, whatever else says
// so and in whatever shape.
func TestUnnamedRefusalWords(t *testing.T) {
	for b, want := range map[string]bool{
		``:                                    true,
		`{}`:                                  true,
		`Bad Request`:                         true,
		`{"error":{"message":"Bad Request"}}`: true,
		`{"error":{"message":"Invalid request.","type":"invalid_request_error","code":"invalid_request_error"}}`:            true,
		`{"error":{"message":"The provider rejected this request.","param":"input[3].encrypted_content"}}`:                  true,
		`{"error":{"message":"my-relay: Command Code: The provider rejected this request (HTTP 400)"}}`:                     true,
		`{"error":{"message":"another-relay: Bad request"}}`:                                                                false,
		`{"error":{"message":"messages.3.content: Invalid request"}}`:                                                       false,
		`{"error":{"message":"The provider rejected this request.","param":"input[3].content"}}`:                            false,
		`{"error":{"message":"The provider rejected this request.","param":"tools"}}`:                                       false,
		`{"error":{"message":"The provider rejected this request.","code":"context_length_exceeded"}}`:                      false,
		`{"error":{"message":"The provider rejected this request.","type":"image_error"}}`:                                  false,
		`{"error":{"message":"The provider rejected this request. (type: image_error)"}}`:                                   false,
		`{"error":{"message":"The provider rejected this request because the model isn't available"}}`:                      false,
		`{"error":{"message":"Invalid request: temperature must be 1"}}`:                                                    false,
		`{"error":{"message":"Your account isn't allowed to use this model","type":"invalid_request_error"}}`:               false,
		`{"error":{"message":"prompt is too long: 210000 tokens > 200000 maximum","type":"invalid_request_error"}}`:         false,
		`{"error":{"message":"No tool output found for function call c1.","type":"invalid_request_error","param":"input"}}`: false,
	} {
		if got := unnamedRefusal("my-relay", []byte(b)); got != want {
			t.Errorf("%s: %v", b, got)
		}
	}
}
