package gateway

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// What a caller calls itself, the model it names and the effort and tier
// it asks for are its own words, and each request leaves them in the usage
// log for good, on the Routing page and among the recent calls. A name of
// a megabyte left a megabyte there each time, a refused request's too, so
// a key held to one model could fill the disk.
func TestNamesACallerGivesAreBounded(t *testing.T) {
	setup(t, provider.Chat, &fake{})
	keys, secrets := newCaller(t, "Held")
	if _, err := access.Update("models-key", access.Change{Key: keys[0].ID, Models: []string{"fake/m1"}}); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", 1<<19)
	srv := New()
	h := lanGuard(srv.Handler())
	send := func(path, ua, body string) int {
		t.Helper()
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.RemoteAddr, r.Host = "192.168.1.9:5000", "192.168.1.2:3425"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("User-Agent", ua)
		r.Header.Set("Authorization", "Bearer "+secrets[0])
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	const msgs = `"messages":[{"role":"user","content":"hi"}]`
	for _, c := range []struct{ what, path, ua, body string }{
		{"agent", "/v1/chat/completions", long + "/1.0", `{"model":"fake/m1",` + msgs + `}`},
		{"agent in a word", "/v1/chat/completions", "Mozilla/5.0 " + long + "/1.0", `{"model":"fake/m1",` + msgs + `}`},
		{"model", "/v1/chat/completions", "tester/1.0", `{"model":"` + long + `",` + msgs + `}`},
		{"provider/model", "/v1/chat/completions", "tester/1.0", `{"model":"fake/` + long + `",` + msgs + `}`},
		{"model of Messages", "/v1/messages", "tester/1.0", `{"max_tokens":8,"model":"` + long + `",` + msgs + `}`},
		{"model of Responses", "/v1/responses", "tester/1.0", `{"model":"` + long + `","input":"hi"}`},
		{"model of a path", "/v1beta/models/" + long + ":generateContent", "tester/1.0", `{"contents":[{"parts":[{"text":"hi"}]}]}`},
		{"model of embeddings", "/v1/embeddings", "tester/1.0", `{"model":"` + long + `","input":"hi"}`},
		{"model of images", "/v1/images/generations", "tester/1.0", `{"model":"` + long + `","prompt":"hi"}`},
		{"model of a rerank", "/v1/rerank", "tester/1.0", `{"model":"` + long + `","query":"hi","documents":["a"]}`},
		{"model of speech", "/v1/audio/speech", "tester/1.0", `{"model":"` + long + `","input":"hi","voice":"a"}`},
		{"model of a video", "/v1/videos", "tester/1.0", `{"model":"` + long + `","prompt":"hi"}`},
		{"model of a decision", "/v1/systemone", "tester/1.0", `{"model":"` + long + `","input":"hi"}`},
		{"effort", "/v1/chat/completions", "tester/1.0", `{"model":"fake/m1","reasoning_effort":"` + long + `",` + msgs + `}`},
		{"tier", "/v1/chat/completions", "tester/1.0", `{"model":"fake/m1","service_tier":"` + long + `",` + msgs + `}`},
	} {
		t.Run(c.what, func(t *testing.T) {
			before := logSize()
			code := send(c.path, c.ua, c.body)
			t.Logf("answered %d", code)
			if grew := logSize() - before; grew > 32<<10 {
				t.Errorf("one request left %d bytes in the usage log", grew)
			}
			srv.trace.mu.Lock()
			for _, r := range srv.trace.routes {
				if b, _ := json.Marshal(r); len(b) > 16<<10 {
					t.Errorf("a route keeps %d bytes", len(b))
				}
			}
			srv.trace.routes = nil
			srv.trace.mu.Unlock()
			srv.mu.Lock()
			for _, r := range srv.recent {
				if n := len(r.Agent) + len(r.Model) + len(r.Error); n > 16<<10 {
					t.Errorf("a recent call keeps %d bytes of names", n)
				}
			}
			srv.recent = nil
			srv.mu.Unlock()
		})
	}
}

// logSize is the usage log's size, 0 with none.
func logSize() int64 {
	st, err := os.Stat(usage.Path())
	if err != nil {
		return 0
	}
	return st.Size()
}

// A name as clients have them stays as it is.
func TestShortNamesStayAsTheyAre(t *testing.T) {
	for _, n := range []string{"tester", "my-own-agent", "Größe", "助手", strings.Repeat("a", 64)} {
		r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
		r.Header.Set("User-Agent", n+"/1.0")
		if got := agentOf(r); got != n {
			t.Errorf("agentOf(%q) = %q", n, got)
		}
	}
}

// Failures already logged are remembered not to be logged again, a
// refusal for an hour: a client that names a new model each time has a few
// hundred remembered, not all of them, and the next doesn't look through
// them all.
func TestFailuresRememberedAreBounded(t *testing.T) {
	clearFailedLog()
	t.Cleanup(clearFailedLog)
	now := time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)
	call := func(i int) Call {
		return Call{Agent: "tester", Model: fmt.Sprintf("none/m%d", i), Status: 404, Error: "no such model", refused: true}
	}
	for i := range 3000 {
		if _, ok := failedCallLine(call(i), now); !ok {
			t.Fatalf("failure %d, a new one, wasn't logged", i)
		}
	}
	if _, ok := failedCallLine(call(2999), now); ok {
		t.Error("the last failure was logged again")
	}
	failedLog.Lock()
	defer failedLog.Unlock()
	if n := len(failedLog.last); n > 300 {
		t.Errorf("%d failures are remembered", n)
	}
}

// A vendor may say the request back in its error, up to the 1 MB of it
// that is read: a route, its history and the recent calls keep the start.
func TestAVendorsErrorIsKeptShort(t *testing.T) {
	long := "bad value: " + strings.Repeat("many words ", 1<<16)
	setup(t, provider.Chat, &fake{code: 400, ctype: "application/json", reply: `{"error":{"message":"` + long + `"}}`})
	srv := New()
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"fake/m1","messages":[{"role":"user","content":"hi"}]}`))
	r.RemoteAddr = "127.0.0.1:5000"
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("answered %d", w.Code)
	}
	srv.trace.mu.Lock()
	defer srv.trace.mu.Unlock()
	if len(srv.trace.routes) == 0 {
		t.Fatal("no route")
	}
	for _, r := range srv.trace.routes {
		if !strings.HasPrefix(r.Error, "Fake: bad value: many words") {
			t.Errorf("the route says %.60q", r.Error)
		}
		if b, _ := json.Marshal(r); len(b) > 32<<10 {
			t.Errorf("a route keeps %d bytes", len(b))
		}
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	for _, c := range srv.recent {
		if n := len(c.Error) + len(c.Fallback); n > 32<<10 {
			t.Errorf("a recent call keeps %d bytes of its error", n)
		}
	}
}
