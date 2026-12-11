package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// senseTimeRefused is the 400 SenseTime's content safety check answers at
// Raccoon (商汤小浣熊) and SenseNova, as the vendor sends it: the bytes of
// #7050's report, with magpie's "商汤小浣熊: " left off its message.
const senseTimeRefused = `{"error":{"code":100041,"message":"Inappropriate input/output rejected for security reasons","param":null,"type":"invalid_request_error"},"raccoon_request_id":"..."}`

// senseTimeRefusedKept is the same error as #7050's reporter saw it in the
// Usage row and the agent was handed it: magpie's provider name before the
// vendor's words (writeKeptError).
const senseTimeRefusedKept = `{"error":{"code":100041,"message":"商汤小浣熊: Inappropriate input/output rejected for security reasons","param":null,"type":"invalid_request_error"},"raccoon_request_id":"..."}`

// The refusal is read from the error object's own code and words: the
// number 100041 with SenseTime's words in its message. Another vendor's
// 100041, the words under another code or none, or a body quoting them
// outside its error, is no refusal.
func TestSenseTimeRefusalIsAPolicyRefusal(t *testing.T) {
	for _, c := range []struct {
		name, body string
		refused    bool
	}{
		{"as the vendor sends it", senseTimeRefused, true},
		{"as magpie keeps it", senseTimeRefusedKept, true},
		{"code as a string", `{"error":{"code":"100041","message":"Inappropriate input/output rejected for security reasons","type":"invalid_request_error"}}`, true},
		{"unenveloped", `{"code":100041,"message":"Inappropriate input/output rejected for security reasons"}`, true},
		{"another vendor's 100041", `{"error":{"code":100041,"message":"Invalid parameter: temperature must be between 0 and 2","type":"invalid_request_error"}}`, false},
		{"the words with no code", `{"error":{"message":"Inappropriate input/output rejected for security reasons","type":"invalid_request_error"}}`, false},
		{"the words under another code", `{"error":{"code":"invalid_value","message":"Inappropriate input/output rejected for security reasons","type":"invalid_request_error"}}`, false},
		{"a 400 quoting them", `{"error":{"code":"invalid_request_error","message":"messages[2].content: the text \"code 100041: Inappropriate input/output rejected for security reasons\" is not a valid stop sequence","type":"invalid_request_error"}}`, false},
		{"echoed outside the error", `{"error":{"message":"Invalid request","type":"invalid_request_error"},"echo":{"code":100041,"message":"Inappropriate input/output rejected for security reasons"}}`, false},
		{"an answer quoting them", `{"choices":[{"index":0,"message":{"role":"assistant","content":"{\"code\":100041,\"message\":\"Inappropriate input/output rejected for security reasons\"}"},"finish_reason":"stop"}]}`, false},
		{"a fraction", `{"error":{"code":100041.5,"message":"Inappropriate input/output rejected for security reasons"}}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			note, ok := policyRefusal([]byte(c.body))
			if ok != c.refused {
				t.Fatalf("policyRefusal = %v (%q), want %v", ok, note, c.refused)
			}
			if ok && (!strings.Contains(note, "100041") || !strings.Contains(note, "Inappropriate input/output")) {
				t.Fatalf("note %q names neither the code nor the vendor's words", note)
			}
		})
	}
}

// In a stream's error frame the refusal is one too, and the code it keeps
// is the vendor's number, not its type (invalid_request_error), which says
// nothing of a refusal.
func TestSenseTimeRefusalInAStreamFrame(t *testing.T) {
	data := `{"error":{"code":100041,"message":"Inappropriate input/output rejected for security reasons","param":null,"type":"invalid_request_error"}}`
	kind, status, msg := streamEvent([]byte("data: " + data))
	if kind != eventRefusalError || status != refusedStatus || !strings.Contains(msg, "100041") {
		t.Fatalf("streamEvent = %d, %d, %q", kind, status, msg)
	}
	if code, st, said := filterRefused(data); code != "100041" || st != refusedStatus || len(said) == 0 {
		t.Fatalf("filterRefused = %q, %d, %s", code, st, said)
	}
}

// chatAnswer answers a Chat request with "hello", as an event stream when
// the request asked for one; it counts the requests.
func chatAnswer(n *atomic.Int32) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		n.Add(1)
		if strings.Contains(string(b), `"stream":true`) {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hello\"}}]}\n\n"+
				"data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2}}\n\n"+
				"data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"c","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	})
}

// senseTimeGroup is a group whose first member is Raccoon (named as the
// plugin names it), answering every request with status, content type
// and body, and whose second is another provider, which answers.
func senseTimeGroup(t *testing.T, status int, ctype, body string) (*Server, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	fresh(t)
	var raccoon, other atomic.Int32
	r := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		raccoon.Add(1)
		w.Header().Set("Content-Type", ctype)
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(r.Close)
	o := httptest.NewServer(chatAnswer(&other))
	t.Cleanup(o.Close)
	if err := provider.Save(provider.Provider{ID: "raccoon", Name: "商汤小浣熊", Models: []string{"sn-glm-5-3"}, Chat: r.URL + "/v1", Key: "k1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "other", Name: "Other", Models: []string{"glm-5-3"}, Chat: o.URL + "/v1", Key: "k"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "China", Members: []string{"raccoon/sn-glm-5-3", "other/glm-5-3"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	return New(), &raccoon, &other
}

// senseTimeAsks are the same turn asked of the group by each client
// protocol, whole and streamed: Chat relayed as it is, Anthropic's
// messages (ZCode, QingLong-C's case) and Responses translated to Chat.
var senseTimeAsks = []struct{ name, path, body string }{
	{"chat", "/v1/chat/completions", `{"model":"group/china","messages":[{"role":"user","content":"hi"}]}`},
	{"chat stream", "/v1/chat/completions", `{"model":"group/china","stream":true,"messages":[{"role":"user","content":"hi"}]}`},
	{"messages", "/v1/messages", `{"model":"group/china","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`},
	{"messages stream", "/v1/messages", `{"model":"group/china","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
	{"responses", "/v1/responses", `{"model":"group/china","input":"hi"}`},
	{"responses stream", "/v1/responses", `{"model":"group/china","stream":true,"input":"hi"}`},
}

// SenseTime's refusal goes to the group's next member, on every client
// protocol, whole and streamed, and from an HTTP 400 or a stream's error
// frame; Raccoon is asked once and rests for nothing (#7050). Before, the
// 400 went to the agent and the next member was never asked.
func TestSenseTimeRefusalFailsOverEveryRoute(t *testing.T) {
	sseFrame := "data: " + strings.Replace(senseTimeRefused, `,"raccoon_request_id":"..."`, "", 1) + "\n\n"
	for _, from := range []struct {
		name          string
		status        int
		ctype, body   string
		streamOnly    bool
		wantRefusedAs int
	}{
		{"400", http.StatusBadRequest, "application/json", senseTimeRefused, false, http.StatusBadRequest},
		{"400 named", http.StatusBadRequest, "application/json", strings.Replace(senseTimeRefused, `"Inappropriate`, `"商汤小浣熊: Inappropriate`, 1), false, http.StatusBadRequest},
		{"error frame", http.StatusOK, "text/event-stream", sseFrame, true, 0},
	} {
		for _, ask := range senseTimeAsks {
			if from.streamOnly && !strings.Contains(ask.body, `"stream":true`) && ask.path == "/v1/chat/completions" {
				// a Chat request asked whole is asked whole of the
				// upstream, which then doesn't answer in a stream
				continue
			}
			t.Run(from.name+"/"+ask.name, func(t *testing.T) {
				s, raccoon, other := senseTimeGroup(t, from.status, from.ctype, from.body)
				code, got := sendTo(s, ask.path, ask.body)
				if code != http.StatusOK || !strings.Contains(got, "hello") || raccoon.Load() != 1 || other.Load() != 1 {
					t.Fatalf("status %d (raccoon %d, other %d): %s", code, raccoon.Load(), other.Load(), got)
				}
				route := lastRoute(s)
				if len(route.Tries) != 2 || route.Tries[0].Fail != failRefused || route.Tries[0].Rest != nil || route.Status != http.StatusOK {
					t.Fatalf("tries: %+v", route.Tries)
				}
				if s.resting("raccoon") {
					t.Fatal("SenseTime's refusal set Raccoon aside")
				}
			})
		}
	}
}

// A plugin's fetch answering SenseTime's refusal (the raccoon and
// sensenova plugins pass the vendor's 400 on as it came) goes to the
// group's member on another provider, which answers.
func TestSenseTimeRefusalThroughAPlugin(t *testing.T) {
	s, plugin, other := mixedGroup(t, http.StatusBadRequest, senseTimeRefused)
	status, got := sendTo(s, "/v1/chat/completions", mixedAsk)
	if status != http.StatusOK || !strings.Contains(got, "from other") {
		t.Fatalf("status %d: %s", status, got)
	}
	if plugin.Load() != 1 || other.Load() != 1 {
		t.Fatalf("the plugin was asked %d times, the other provider %d; want 1 and 1", plugin.Load(), other.Load())
	}
	route := lastRoute(s)
	if len(route.Tries) != 2 || route.Tries[0].Fail != failRefused || route.Tries[0].Rest != nil {
		t.Fatalf("tries: %+v", route.Tries)
	}
}

// Another 400 stays the request's fault, as before: one with the code and
// other words (another vendor's 100041), and a generic 400 that only
// quotes SenseTime's sentence. The group ends at it and the next member
// isn't asked.
func TestSenseTimeLookalike400sAreUnchanged(t *testing.T) {
	for _, c := range []struct{ name, body string }{
		{"another vendor's 100041", `{"error":{"code":100041,"message":"Invalid parameter: temperature must be between 0 and 2","param":"temperature","type":"invalid_request_error"}}`},
		{"quoting the sentence", `{"error":{"code":"invalid_request_error","message":"Invalid parameter: stop must not contain \"Inappropriate input/output rejected for security reasons\"","param":"stop","type":"invalid_request_error"}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, raccoon, other := senseTimeGroup(t, http.StatusBadRequest, "application/json", c.body)
			code, got := sendTo(s, "/v1/chat/completions", senseTimeAsks[0].body)
			if code != http.StatusBadRequest || raccoon.Load() != 1 || other.Load() != 0 {
				t.Fatalf("status %d (raccoon %d, other %d): %s", code, raccoon.Load(), other.Load(), got)
			}
			if route := lastRoute(s); len(route.Tries) != 1 || route.Tries[0].Fail == failRefused {
				t.Fatalf("tries: %+v", route.Tries)
			}
		})
	}
}
