package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/provider"
)

// localFolderPage is a page that may ask a model and hold AI threads,
// beside a provider that works in a folder on this computer (cli) and one
// that doesn't (other). ask posts a call of the page's to _api/<name>, from
// a browser on this computer or, signed in to magpie web, on another one.
func localFolderPage(t *testing.T) (id, pid string, cli, other *atomic.Int32, ask func(away bool, name string, call map[string]any) *httptest.ResponseRecorder) {
	t.Helper()
	ownAndWSL(t)
	cli, other = new(atomic.Int32), new(atomic.Int32)
	pid = localFolderFake(t, "fakeco", true, countedReply(cli, "from the cli"))
	serveOn(t, "other", "sk-other", []string{"m"}, countedReply(other, "from the other"))
	dir, was := t.TempDir(), artifact.Dir
	artifact.Dir = func() string { return dir }
	t.Cleanup(func() { endPageWork(t); artifact.CloseDBs(); artifact.Dir = was })
	a, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>Chat</title><p>chat</p>"),
		Capabilities: artifact.Capabilities{"sample": json.RawMessage(`{}`), "session": json.RawMessage(`{}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := New()
	h := lanGuard(s.Handler())
	const host = "192.168.50.7:3430"
	v := ArtifactViewer{Base: "/_magpie/a/wt/", At: "/m/_magpie/a/wt/", Origin: "http://" + host}
	send := func(away bool, method, name, body string, hdr ...string) *httptest.ResponseRecorder {
		base := ArtifactPagePath
		if away {
			base = v.Base
		}
		r := httptest.NewRequest(method, base+a.ID+"/"+name, strings.NewReader(body))
		r.RemoteAddr, r.Host = "127.0.0.1:50001", "127.0.0.1:3425"
		r.Header.Set("User-Agent", "Mozilla/5.0")
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		if away {
			r.RemoteAddr, r.Host = "192.168.50.8:50000", host
			s.ServeArtifactSignedIn(w, r, v, a.ID, name)
			return w
		}
		h.ServeHTTP(w, r)
		return w
	}
	toks := map[bool]string{}
	for _, away := range []bool{false, true} {
		w := send(away, "GET", "", "", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "iframe")
		m := tokenRe.FindStringSubmatch(w.Body.String())
		if w.Code != 200 || m == nil || m[1] == "" {
			t.Fatalf("away %v: %d, no token in %.300s", away, w.Code, w.Body)
		}
		toks[away] = m[1]
	}
	return a.ID, pid, cli, other, func(away bool, name string, call map[string]any) *httptest.ResponseRecorder {
		call["t"] = toks[away]
		b, _ := json.Marshal(call)
		return send(away, "POST", "_api/"+name, string(b), "Origin", "null", "Content-Type", "text/plain;charset=UTF-8", "Sec-Fetch-Mode", "cors")
	}
}

// A page asks a model for whoever has it open: a browser on another
// computer, signed in to magpie web, isn't answered by a provider that
// works in a folder here, whichever model the page names, as an agent there
// isn't; another provider answers. On this computer the one it names does.
func TestLocalFolderPageAsksForItsViewer(t *testing.T) {
	id, pid, cli, other, ask := localFolderPage(t)
	for _, away := range []bool{false, true} {
		want, where := "from the cli", "a browser here"
		if away {
			want, where = "from the other", "a browser elsewhere"
		}
		asked := func(what, got string) {
			t.Helper()
			if (cli.Load() > 0) == away || (other.Load() > 0) != away || !strings.Contains(got, want) {
				t.Errorf("%s, %s: asked the cli %d and the other %d times: %s", where, what, cli.Load(), other.Load(), got)
			}
			if r := restsOfProvider(pid); len(r) > 0 {
				t.Errorf("%s, %s: the provider rests: %v", where, what, r)
			}
			cli.Store(0)
			other.Store(0)
		}
		// each its own question: a page's answers are kept, and asked again
		// come from there
		w := ask(away, "sample", map[string]any{"model": pid + "/fake-1", "messages": []any{map[string]any{"role": "user", "content": "hi from " + where}}})
		asked("a sample", w.Body.String())

		// the turn goes on after the page's request, and is still its viewer's
		thread := "here"
		if away {
			thread = "away"
		}
		if w := ask(away, "session", map[string]any{"op": "warm", "thread": thread, "model": pid + "/fake-1"}); w.Code != 200 || strings.Contains(w.Body.String(), pid) == away {
			t.Errorf("%s, warm: %d %s", where, w.Code, w.Body)
		}
		if w := ask(away, "session", map[string]any{"op": "send", "thread": thread, "text": "hi", "model": pid + "/fake-1"}); w.Code != 200 {
			t.Fatalf("%s, a thread's turn: %d %s", where, w.Code, w.Body)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		still := artifactWork.wait(ctx)
		cancel()
		if still != nil {
			t.Fatalf("%s: still going: %v", where, still)
		}
		msgs, err := artifact.SessionMessages(id, thread)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(msgs)
		asked("a thread's turn", string(b))
	}

	// with nothing else to answer with, a page elsewhere is told there is
	// no model, and the provider isn't asked
	if err := provider.Delete("other"); err != nil {
		t.Fatal(err)
	}
	if w := ask(true, "sample", map[string]any{"messages": []any{map[string]any{"role": "user", "content": "hi"}}}); w.Code != http.StatusServiceUnavailable || cli.Load() != 0 {
		t.Errorf("nothing else: %d, asked the cli %d times: %s", w.Code, cli.Load(), w.Body)
	}
}

// The request a page's call is made as says where the page's viewer is,
// which is also what keeps a folder it names from being read as one of this
// computer's (callerOf(…).elsewhere).
func TestSampleAsksFromItsViewer(t *testing.T) {
	ownAndWSL(t)
	for _, c := range callersFrom {
		r := httptest.NewRequest("POST", "/_magpie/a/wt/x/_api/sample", nil)
		r.RemoteAddr = c.from
		r.Header.Set(c.key, c.value)
		if got := callerOf(sampleInner(r, nil)).elsewhere; got == c.direct {
			t.Errorf("%s: elsewhere %v", c.name, got)
		}
	}
}

// What a stranger wrote on a shared page is not given to a provider that
// works in a folder on this computer, though Claude Code, which carries it
// out, asks from here.
func TestLocalFolderNotForAVisitor(t *testing.T) {
	p := newVisitorPage(t, "Bigger")
	var cli atomic.Int32
	pid := localFolderFake(t, "fakeco", true, countedReply(&cli, "from the cli"))
	ClaudeWired = func() (string, bool) { return pid + "/fake-1", true }
	var code int
	var said string
	p.hand = func(_ context.Context, v *visitorHand) error {
		v.begins()
		w := v.ask(userTurn(plainText(v.stdin)))
		code, said = w.Code, w.Body.String()
		return v.says(map[string]any{"type": "result", "is_error": true, "result": "held"})
	}
	p.send()
	if code != http.StatusForbidden || cli.Load() != 0 || !strings.Contains(said, "works in a folder on the computer magpie runs on") {
		t.Errorf("%d, asked %d times: %s", code, cli.Load(), said)
	}
	if r := restsOfProvider(pid); len(r) > 0 {
		t.Errorf("the provider rests: %v", r)
	}
}

// A group's classifier is told the user's message: one whose provider works
// in a folder on this computer is asked for the agents connected directly
// here, and for no other. A turn from elsewhere goes on unjudged, and the
// classifier doesn't rest for it.
func TestLocalFolderClassifier(t *testing.T) {
	for _, decide := range []bool{false, true} {
		for _, group := range []bool{false, true} {
			if group && !decide {
				continue // a classifier that is a group is one of decision models
			}
			name := map[bool]string{false: "a chat model", true: "a decision model"}[decide]
			if group {
				name = "a decision group"
			}
			t.Run(name, func(t *testing.T) {
				resetClassified(t)
				ownAndWSL(t)
				var cli, small, big atomic.Int32
				up, cls := countedReply(&cli, "1"), "fake-1"
				if decide {
					t.Setenv("FAKE_DECIDE", "1")
					vendor := &decideUp{}
					up = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { cli.Add(1); vendor.ServeHTTP(w, r) })
					cls = "fake-clef"
				}
				pid := localFolderFake(t, "fakeco", true, up)
				serveOn(t, "a", "sk-a", []string{"small"}, countedReply(&small, "from small"))
				serveOn(t, "b", "sk-b", []string{"big"}, countedReply(&big, "from big"))
				classifier := pid + "/" + cls
				if group {
					if err := provider.SaveGroup(provider.Group{ID: "d", Name: "D", Members: []string{classifier}}); err != nil {
						t.Fatal(err)
					}
					classifier = "group/d"
				}
				if err := provider.SaveGroup(provider.Group{ID: "r", Name: "R", Members: []string{"a/small", "b/big"}, Routing: provider.Ordered,
					Classifier: classifier, Rules: []provider.Rule{{Use: "b/big", Intent: "bug"}}}); err != nil {
					t.Fatal(err)
				}
				s := New()
				for i, c := range callersFrom {
					cli.Store(0)
					small.Store(0)
					big.Store(0)
					body := `{"model":"group/r","messages":[{"role":"user","content":"fix the bug number ` + string(rune('a'+i)) + `"}]}`
					rec := askFrom(s, "/v1/chat/completions", body, c.from, c.key, c.value)
					r := lastRoute(s)
					if rec.Code != 200 {
						t.Fatalf("%s: %d %s", c.name, rec.Code, rec.Body)
					}
					if c.direct {
						if cli.Load() == 0 || big.Load() != 1 || r.Rule == nil || r.Rule.N != 1 {
							t.Errorf("%s: asked the classifier %d times, small %d, big %d: %+v", c.name, cli.Load(), small.Load(), big.Load(), r.Rule)
						}
						continue
					}
					if cli.Load() != 0 || small.Load() != 1 {
						t.Errorf("%s: asked the classifier %d times, small %d, big %d", c.name, cli.Load(), small.Load(), big.Load())
					}
					if r.Rule == nil || r.Rule.Classified == nil || !strings.Contains(r.Rule.Classified.Error, "works in a folder on the computer magpie runs on") {
						t.Errorf("%s: the turn's record doesn't say why: %+v", c.name, r.Rule)
					}
					classified.Lock()
					rests := len(classified.failed)
					classified.Unlock()
					if rests != 0 || len(restsOfProvider(pid)) != 0 {
						t.Errorf("%s: the classifier rests: %d, %v", c.name, rests, restsOfProvider(pid))
					}
				}
				// and an agent here is judged right after
				cli.Store(0)
				big.Store(0)
				if rec := askFrom(s, "/v1/chat/completions", `{"model":"group/r","messages":[{"role":"user","content":"fix one more bug"}]}`, "127.0.0.1:1", "User-Agent", "pi/0.9"); rec.Code != 200 || cli.Load() == 0 || big.Load() != 1 {
					t.Errorf("here, after: %d, asked the classifier %d times, big %d: %s", rec.Code, cli.Load(), big.Load(), rec.Body)
				}
			})
		}
	}
}

// An agent here that asks what one elsewhere is asking already doesn't take
// the refusal, which is that one's: it asks the classifier itself.
func TestClassificationRefusedToOneIsAskedForAnother(t *testing.T) {
	resetClassified(t)
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		want := verdict{Intent: "bug"}
		ask := func(who access.Identity, _ string, _ []string, _ before, _ bool, _ string) (verdict, error) {
			if who.Elsewhere() {
				<-release
				return verdict{}, notForAsker{errors.New("not for you")}
			}
			return want, nil
		}
		run := func(who access.Identity) chan classifyResult {
			out := make(chan classifyResult, 1)
			go func() {
				v, cached, err := classify(ask, who, t.Name(), []string{"bug"}, before{}, false, "fix this")
				out <- classifyResult{v, cached, err}
			}()
			synctest.Wait()
			return out
		}
		away := run(access.Identity{}.FromElsewhere())
		here := run(access.Identity{})
		close(release)
		if got := <-away; !errors.As(got.err, new(notForAsker)) {
			t.Errorf("elsewhere: %+v", got)
		}
		if got := <-here; got.err != nil || got.v != want {
			t.Errorf("here: %+v, want %+v", got, want)
		}
	})
}
