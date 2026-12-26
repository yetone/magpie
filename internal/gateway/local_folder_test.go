package gateway

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// localFolderFake is besideFake with a package.json that says the plugin's
// provider works in a folder on this computer
// (magpie.providers.<id>.localFolder), or, not marked, says nothing of it.
func localFolderFake(t *testing.T, id string, marked bool, up http.Handler) string {
	t.Helper()
	js, err := os.ReadFile("../plugin/testdata/fake/index.js")
	if err != nil {
		t.Fatal(err)
	}
	pkg := `{"name":"fixture-cli","version":"1.0.0","type":"module"}`
	if marked {
		pkg = `{"name":"fixture-cli","version":"1.0.0","type":"module","magpie":{"providers":{"` + id + `":{"localFolder":true}}}}`
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "index.js")
	for name, b := range map[string][]byte{file: js, filepath.Join(dir, "package.json"): []byte(pkg)} {
		if err := os.WriteFile(name, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return besideFakeAt(t, id, file, up)
}

// countedReply answers every request with text, counting them: streamed
// when it is asked for so, as a plugin's provider always is.
func countedReply(asked *atomic.Int32, text string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked.Add(1)
		if strings.Contains(string(body), `"stream":true`) {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(`data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"`+text+`"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`, "data: [DONE]"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"c","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"`+text+`"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	})
}

// callersFrom are the ways a request comes in, and whether its agent is
// connected to magpie directly on this computer (agentElsewhere).
var callersFrom = []struct {
	name, from, key, value string
	direct                 bool
}{
	{"loopback", "127.0.0.1:1", "User-Agent", "pi/0.9", true},
	{"this computer's own address", "192.168.50.7:1", "User-Agent", "pi/0.9", true},
	{"WSL here", "172.28.85.4:1", "User-Agent", "pi/0.9", true},
	{"another computer", "192.168.50.8:1", "User-Agent", "pi/0.9", false},
	{"Tailscale Serve", "127.0.0.1:1", "Tailscale-User-Login", "x", false},
	{"a proxy", "127.0.0.1:1", "X-Forwarded-For", "10.0.0.8", false},
}

// restsOfProvider is every rest kept for the provider id, whichever of its
// accounts or models it is by.
func restsOfProvider(id string) []string {
	restingUntil.Lock()
	defer restingUntil.Unlock()
	var out []string
	for k := range restingUntil.m {
		if strings.HasPrefix(k, id) {
			out = append(out, k)
		}
	}
	return out
}

func askFrom(s *Server, path, body, from, key, value string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.RemoteAddr = from
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(key, value)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// A provider that works in a folder on the computer magpie runs on, picked
// by its own model, answers the agents connected to magpie directly there
// and no other: those are told why, whatever protocol they speak, and the
// provider is asked nothing. One that doesn't say so answers them all.
func TestLocalFolderAnswersDirectAgentsOnly(t *testing.T) {
	for _, marked := range []bool{true, false} {
		t.Run(map[bool]string{true: "marked", false: "not marked"}[marked], func(t *testing.T) {
			ownAndWSL(t)
			var asked atomic.Int32
			pid := localFolderFake(t, "fakeco", marked, countedReply(&asked, "from the cli"))
			s := New()
			for _, c := range callersFrom {
				for path, body := range map[string]string{
					"/v1/chat/completions": `{"model":"` + pid + `/fake-1","messages":[{"role":"user","content":"hi"}]}`,
					"/v1/messages":         `{"model":"` + pid + `/fake-1","max_tokens":9,"messages":[{"role":"user","content":"hi"}]}`,
					"/v1/responses":        `{"model":"` + pid + `/fake-1","input":"hi"}`,
				} {
					was := asked.Load()
					rec := askFrom(s, path, body, c.from, c.key, c.value)
					got, reached := rec.Body.String(), asked.Load() > was
					if c.direct || !marked {
						if rec.Code != 200 || !strings.Contains(got, "from the cli") || !reached {
							t.Errorf("%s, %s: %d %s", c.name, path, rec.Code, got)
						}
						continue
					}
					if rec.Code != 403 || reached {
						t.Errorf("%s, %s: %d, asked %v: %s", c.name, path, rec.Code, reached, got)
					}
					for _, w := range []string{
						"The model " + pid + "/fake-1 is not available to this request: ",
						" works in a folder on the computer magpie runs on, so it only answers agents that connect to magpie directly on that computer.",
						" This request came from another computer or through a proxy. Choose another model or provider.",
					} {
						if !strings.Contains(got, w) {
							t.Errorf("%s, %s: not told %q: %s", c.name, path, w, got)
						}
					}
					if r := restsOfProvider(pid); len(r) > 0 {
						t.Fatalf("%s, %s: the provider rests: %v", c.name, path, r)
					}
				}
			}
		})
	}
}

// A group passes over a member that works in a folder on this computer for
// an agent that isn't connected directly here: the next one answers, the
// call's record says why, and the member neither rests nor counts a failure,
// so the next agent here gets it.
func TestLocalFolderMemberPassedOver(t *testing.T) {
	ownAndWSL(t)
	var cli, other atomic.Int32
	pid := localFolderFake(t, "fakeco", true, countedReply(&cli, "from the cli"))
	serveOn(t, "other", "sk-other", []string{"m"}, countedReply(&other, "from the other"))
	if err := provider.SaveGroup(provider.Group{Name: "Pair", Members: []string{pid + "/fake-1", "other/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	const body = `{"model":"group/pair","messages":[{"role":"user","content":"hi"}]}`
	for _, c := range callersFrom {
		cli.Store(0)
		other.Store(0)
		rec := askFrom(s, "/v1/chat/completions", body, c.from, c.key, c.value)
		log := s.Recent()[0]
		if c.direct {
			if rec.Code != 200 || cli.Load() != 1 || other.Load() != 0 || log.Fallback != "" {
				t.Errorf("%s: %d, asked the cli %d and the other %d times, log %q: %s", c.name, rec.Code, cli.Load(), other.Load(), log.Fallback, rec.Body)
			}
			continue
		}
		if rec.Code != 200 || cli.Load() != 0 || other.Load() != 1 {
			t.Errorf("%s: %d, asked the cli %d and the other %d times: %s", c.name, rec.Code, cli.Load(), other.Load(), rec.Body)
		}
		p, err := provider.Find(pid)
		if err != nil {
			t.Fatal(err)
		}
		if want := pid + ": " + provider.LocalFolderSkip(*p); log.Fallback != want {
			t.Errorf("%s: the call's record says %q, want %q", c.name, log.Fallback, want)
		}
		if tries := s.trace.routes[len(s.trace.routes)-1].Tries; len(tries) != 1 {
			t.Errorf("%s: %d tries, want the other's alone: %+v", c.name, len(tries), tries)
		}
		if r := restsOfProvider(pid); len(r) > 0 {
			t.Errorf("%s: the member rests: %v", c.name, r)
		}
	}

	// with no other member left, the group says why too
	if err := provider.SaveGroup(provider.Group{Name: "Alone", Members: []string{pid + "/fake-1"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	cli.Store(0)
	rec := askFrom(s, "/v1/chat/completions", strings.Replace(body, "group/pair", "group/alone", 1), "192.168.50.8:1", "User-Agent", "pi/0.9")
	if rec.Code != 403 || cli.Load() != 0 || !strings.Contains(rec.Body.String(), "Choose another model or provider.") {
		t.Errorf("a group of it alone: %d, asked %d times: %s", rec.Code, cli.Load(), rec.Body)
	}
}

// The routes beside chat hold to it too: a token count is the local
// estimate, and a picture is refused.
func TestLocalFolderOtherRoutes(t *testing.T) {
	ownAndWSL(t)
	var asked atomic.Int32
	pid := localFolderFake(t, "grok", true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		asked.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"b64_json":"`+base64.StdEncoding.EncodeToString(pngBytes)+`"}]}`)
	}))
	s := New()
	for _, c := range callersFrom {
		asked.Store(0)
		rec := askFrom(s, "/v1/images/generations", `{"model":"`+pid+`/grok-imagine-image","prompt":"a magpie"}`, c.from, c.key, c.value)
		if c.direct {
			if rec.Code != 200 || asked.Load() != 1 {
				t.Errorf("%s: a picture: %d, asked %d times: %s", c.name, rec.Code, asked.Load(), rec.Body)
			}
			continue
		}
		if rec.Code != 403 || asked.Load() != 0 || !strings.Contains(rec.Body.String(), "works in a folder on the computer magpie runs on") {
			t.Errorf("%s: a picture: %d, asked %d times: %s", c.name, rec.Code, asked.Load(), rec.Body)
		}
		rec = askFrom(s, "/v1/messages/count_tokens", `{"model":"`+pid+`/fake-1","messages":[{"role":"user","content":"hi"}]}`, c.from, c.key, c.value)
		if rec.Code != 200 || asked.Load() != 0 || !strings.Contains(rec.Body.String(), `"input_tokens"`) {
			t.Errorf("%s: a count: %d, asked %d times: %s", c.name, rec.Code, asked.Load(), rec.Body)
		}
	}
}

// Every request to a plugin's account is held to it where it goes out, for
// a route that picks its own providers. magpie's own work, which no agent
// asked for, is asked from here.
func TestLocalFolderHeldWhereItGoesOut(t *testing.T) {
	ownAndWSL(t)
	var asked atomic.Int32
	pid := localFolderFake(t, "fakeco", true, countedReply(&asked, "from the cli"))
	p, err := provider.Find(pid)
	if err != nil {
		t.Fatal(err)
	}
	in := func(from string) context.Context {
		r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
		r.RemoteAddr = from
		r.Header.Set("User-Agent", "pi/0.9")
		return context.WithValue(r.Context(), callerCtx{}, callerFrom(r))
	}
	for _, c := range []struct {
		name string
		ctx  context.Context
		want int
	}{
		{"an agent here", in("127.0.0.1:1"), 200},
		{"magpie's own", t.Context(), 200},
		{"an agent elsewhere", in("192.168.50.8:1"), 403},
	} {
		asked.Store(0)
		req, _ := http.NewRequestWithContext(c.ctx, "POST", p.Chat+"/chat/completions", strings.NewReader(`{"model":"fake-1","messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Content-Type", "application/json")
		res, err := p.Do(http.DefaultClient, req)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != c.want || (asked.Load() > 0) != (c.want == 200) {
			t.Errorf("%s: %d, asked %d times, want %d: %s", c.name, res.StatusCode, asked.Load(), c.want, b)
		}
		if c.want == 403 && !provider.LocalFolderRefused(res.StatusCode, b) {
			t.Errorf("%s: not known as magpie's own refusal: %s", c.name, b)
		}
	}
}

// Another magpie's refusal of the kind says who asked, nothing of the
// provider that passed the request on: nothing rests and no failure is
// counted. Its words read as nothing else: no quota, no lack of credit, no
// conversation too long. A magpie from before it sets aside the model
// alone.
func TestLocalFolderRefusalRestsNothing(t *testing.T) {
	fresh(t)
	serveOn(t, "remote", "sk-remote", []string{"m"}, http.NotFoundHandler())
	p, err := provider.Find("remote")
	if err != nil {
		t.Fatal(err)
	}
	msg := provider.LocalFolderError(provider.Provider{ID: "cli", Name: "Some CLI"}, "cli/m")
	said := httptest.NewRecorder()
	writeError(said, provider.Chat, http.StatusForbidden, msg)
	body := said.Body.Bytes()
	s := New()
	c := candidate{p: *p, model: "m", rest: "remote"}
	if r := s.restAfter(&c, http.StatusForbidden, http.Header{}, body); r.By != "off" {
		t.Errorf("the refusal rests the provider: %+v", r)
	}
	if r := s.restAfter(&c, http.StatusForbidden, http.Header{}, []byte(`{"error":{"message":"Forbidden"}}`)); r.By == "off" {
		t.Error("any 403 rests nothing: the test says nothing")
	}
	// a magpie from before this, passing the request on, doesn't know the
	// words: it reads a model that isn't served there and sets aside that
	// one alone, the other models of the magpie that refused asked as ever
	before := []byte(strings.Replace(string(body), "works in a folder on the computer", "works in some folder on the computer", 1))
	if provider.LocalFolderRefused(http.StatusForbidden, before) {
		t.Fatal("still known by its words: the test says nothing of a magpie from before")
	}
	older := candidate{p: *p, model: "m", rest: "older"}
	if r := s.restAfter(&older, http.StatusForbidden, http.Header{}, before); r.By == "off" || r.Model != "m" {
		t.Errorf("on a magpie from before this: %+v, want its model alone at rest", r)
	}
	other := older
	other.model = "m2"
	if !resting(older) || resting(other) {
		t.Errorf("on a magpie from before this: the model rests %v, want true; another of its models %v, want false (rests %v)", resting(older), resting(other), restsOfProvider("older"))
	}
	if quotaSaid(msg) || creditWords.MatchString(msg) || refusedWords.MatchString(msg) || tooLong(http.StatusForbidden, msg) {
		t.Errorf("read as something else: %s", msg)
	}
}
