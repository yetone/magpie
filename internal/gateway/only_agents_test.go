package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/memdistill"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// onlyFor keeps provider id to agents.
func onlyFor(t *testing.T, id string, agents ...string) {
	t.Helper()
	if err := provider.SetOnlyAgents(id, agents); err != nil {
		t.Fatal(err)
	}
}

// noFallback takes provider id's fallbacks away.
func noFallback(t *testing.T, id string) {
	t.Helper()
	p, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	p.Fallback = nil
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
}

// claudeUA is what Claude Code sends as its User-Agent.
const claudeUA = "claude-cli/2.1.336 (external, cli)"

// agentCall is a request of agent's from this computer, "" one that says
// nothing of who sent it. A Claude Code folder's ("claude#work") is told
// by its User-Agent, as the real one's is: its key names the folder.
func agentCall(h http.Handler, agent, method, path, ctype, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Content-Type", ctype)
	if agent != "" {
		r.Header.Set("Authorization", "Bearer "+TokenFor(agent))
	}
	if strings.HasPrefix(agent, "claude") {
		r.Header.Set("User-Agent", claudeUA)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const keptToOthers = "is kept to other agents"

// A provider kept to Claude Code (CyberCaius on Discord: only Claude Code
// may use their own subscription, no other agent) serves it on every route
// that picks an account; any other agent, and a caller magpie can't tell
// the agent of, never reaches it: the request goes to the model's fallback,
// and with none it is refused, saying which provider and where that is set.
// Kept to nobody, everyone is served as before.
func TestOnlyAgentsServesThemAlone(t *testing.T) {
	got, _ := agentRelay(t)
	knowClaudeCode(t)
	h := New().Handler()
	for _, agent := range []string{"claude", "codex", ""} {
		if w := agentCall(h, agent, "POST", agentRoutes[0].path, "application/json", agentRoutes[0].body); w.Code != 200 || !slices.Equal(got(), []string{"sk-0"}) {
			t.Fatalf("%q before: %d %s", agent, w.Code, w.Body.String())
		}
	}
	onlyFor(t, "relay", "claude")
	for _, rt := range agentRoutes {
		t.Run(rt.name, func(t *testing.T) {
			for _, agent := range []string{"claude", "claude#work"} {
				if w := agentCall(h, agent, "POST", rt.path, "application/json", rt.body); w.Code != 200 || !strings.Contains(w.Body.String(), rt.want) || !slices.Equal(got(), []string{"sk-0"}) {
					t.Fatalf("%s: %d %s", agent, w.Code, w.Body.String())
				}
			}
			for _, agent := range []string{"codex", "opencode", ""} {
				w := agentCall(h, agent, "POST", rt.path, "application/json", rt.body)
				if keys := got(); len(relayKeys(slices.Clone(keys))) != 0 {
					t.Fatalf("%q went on %v: %d %s", agent, keys, w.Code, w.Body.String())
				} else if rt.name != "count_tokens" && (w.Code != 200 || !slices.Equal(keys, []string{"sk-S"})) {
					t.Fatalf("%q isn't on the fallback: %v %d %s", agent, keys, w.Code, w.Body.String())
				}
			}
		})
	}
	noFallback(t, "relay")
	for _, rt := range agentRoutes[:3] {
		for agent, says := range map[string]string{"codex": "codex may not use it", "": "can't tell which agent"} {
			w := agentCall(h, agent, "POST", rt.path, "application/json", rt.body)
			said := strings.ToLower(w.Body.String())
			if keys := got(); w.Code != 403 || !strings.Contains(said, "relay "+keptToOthers) || !strings.Contains(said, says) || !strings.Contains(said, "allowed agents") || len(keys) != 0 {
				t.Fatalf("%s for %q with no fallback: %d %s (%v)", rt.name, agent, w.Code, w.Body.String(), keys)
			}
		}
	}
	onlyFor(t, "relay")
	if w := agentCall(h, "codex", "POST", agentRoutes[0].path, "application/json", agentRoutes[0].body); w.Code != 200 || !slices.Equal(got(), []string{"sk-0"}) {
		t.Fatalf("codex, kept to nobody again: %d %s", w.Code, w.Body.String())
	}
}

// An account set for an agent on a provider it is kept from is passed
// over, and the agent's accounts on other providers still hold it.
func TestOnlyAgentsOverAccountsByAgent(t *testing.T) {
	got, _ := agentRelay(t)
	if err := provider.SetAgentAccount("relay", "codex", provider.KeyID("sk-B")); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAgentAccount("relay", "claude", provider.KeyID("sk-A")); err != nil {
		t.Fatal(err)
	}
	onlyFor(t, "relay", "claude")
	h := New().Handler()
	for agent, want := range map[string]string{"codex": "sk-S", "claude": "sk-A"} {
		if w := agentAsk(t, h, agent, agentRoutes[0].path, agentRoutes[0].body); w.Code != 200 || !slices.Equal(got(), []string{want}) {
			t.Fatalf("%s: %d %s, want %s", agent, w.Code, w.Body.String(), want)
		}
	}
}

// The agent is the one the request's own User-Agent says when it comes
// with a gateway key, and a key held to some of the provider's accounts is
// still held to them.
func TestOnlyAgentsWithAGatewayKey(t *testing.T) {
	got, _ := agentRelay(t)
	knowClaudeCode(t)
	keys, secrets := newCaller(t, "Free", "Held")
	if _, err := access.Update("accounts-key", access.Change{Key: keys[1].ID, Accounts: []string{"relay/" + provider.KeyID("sk-A")}}); err != nil {
		t.Fatal(err)
	}
	onlyFor(t, "relay", "claude")
	noFallback(t, "relay")
	h := lanGuard(New().Handler())
	for i, want := range []string{"sk-0", "sk-A"} {
		w := keysCall(h, "POST", agentRoutes[2].path, fromThere, secrets[i], agentRoutes[2].body, "User-Agent", claudeUA)
		if k := got(); w.Code != 200 || !slices.Equal(k, []string{want}) {
			t.Fatalf("key %d as Claude Code: %d %s (%v)", i, w.Code, w.Body.String(), k)
		}
		w = keysCall(h, "POST", agentRoutes[2].path, fromThere, secrets[i], agentRoutes[2].body, "User-Agent", "curl/8.0")
		if k := got(); w.Code != 403 || len(k) != 0 {
			t.Fatalf("key %d as curl: %d %s (%v)", i, w.Code, w.Body.String(), k)
		}
	}
}

// A model list an agent reads leaves out the models of a provider kept
// from it, on every list there is, and a routing group none of whose
// members it may use.
func TestOnlyAgentsListsTheirModelsAlone(t *testing.T) {
	agentRelay(t)
	for id, members := range map[string][]string{"kept": {"relay/m"}, "both": {"relay/m", "spare/m"}} {
		if err := provider.SaveGroup(provider.Group{ID: id, Name: id, Members: members}); err != nil {
			t.Fatal(err)
		}
	}
	onlyFor(t, "relay", "claude")
	h := New().Handler()
	for _, path := range []string{"/v1/models", "/api/tags", "/v1beta/models"} {
		for agent, listed := range map[string]bool{"claude": true, "codex": false, "": false} {
			w := agentCall(h, agent, "GET", path, "application/json", "")
			body := w.Body.String()
			if w.Code != 200 || !strings.Contains(body, "spare/m") || !strings.Contains(body, "group/both") {
				t.Fatalf("%s for %q: %d %.600s", path, agent, w.Code, body)
			}
			for _, id := range []string{"relay/m", "group/kept"} {
				if strings.Contains(body, id) != listed {
					t.Errorf("%s for %q lists %s: %v, want %v", path, agent, id, !listed, listed)
				}
			}
		}
	}
	if w := agentCall(h, "codex", "GET", "/v1/models/relay/m", "application/json", ""); w.Code == 200 {
		t.Errorf("/v1/models/relay/m for codex: %d %s", w.Code, w.Body.String())
	}
}

// A routing group passes over its members on a provider kept from the
// agent asking.
func TestOnlyAgentsSkippedInAGroup(t *testing.T) {
	got, _ := agentRelay(t)
	if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: []string{"relay/m", "spare/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	onlyFor(t, "relay", "claude")
	h := New().Handler()
	body := strings.ReplaceAll(agentRoutes[0].body, "relay/m", "group/g")
	for agent, want := range map[string]string{"claude": "sk-0", "codex": "sk-S", "": "sk-S"} {
		if w := agentCall(h, agent, "POST", agentRoutes[0].path, "application/json", body); w.Code != 200 || !slices.Equal(got(), []string{want}) {
			t.Fatalf("%q: %d %s, want %s", agent, w.Code, w.Body.String(), want)
		}
	}
}

// What isn't chat asks for an account in its own places: embeddings,
// rerank, speech, transcription, images, a realtime session and the native
// route each serve the agents the provider is kept to and refuse the
// others with nothing sent.
func TestOnlyAgentsOnEveryOtherRoute(t *testing.T) {
	both := func(t *testing.T, id string, h http.Handler, sent func() int, method, path, ctype, body string) {
		t.Helper()
		onlyFor(t, id, "claude")
		for _, agent := range []string{"codex", ""} {
			if w := agentCall(h, agent, method, path, ctype, body); w.Code != 403 || !strings.Contains(w.Body.String(), keptToOthers) || sent() != 0 {
				t.Fatalf("%q: %d %s, %d sent", agent, w.Code, w.Body.String(), sent())
			}
		}
		if w := agentCall(h, "claude", method, path, ctype, body); w.Code/100 != 2 || sent() == 0 {
			t.Fatalf("claude: %d %s, %d sent", w.Code, w.Body.String(), sent())
		}
	}
	t.Run("embeddings", func(t *testing.T) {
		s, l := shelved(t)
		both(t, "lib", s.Handler(), func() int { return len(l.got("/v1/embeddings")) }, "POST", "/v1/embeddings", "application/json", `{"model":"lib/embed-1","input":"hello"}`)
	})
	t.Run("rerank", func(t *testing.T) {
		s, l := shelved(t)
		both(t, "lib", s.Handler(), func() int { return len(l.got("/v1/rerank")) }, "POST", "/v1/rerank", "application/json", `{"model":"lib/rerank-1","query":"q","documents":["a","b"]}`)
	})
	t.Run("speech", func(t *testing.T) {
		s, sp := speakerUp(t)
		both(t, "voice", s.Handler(), func() int { n, _ := sp.got(); return len(n) }, "POST", "/v1/audio/speech", "application/json", `{"model":"voice/gpt-4o-mini-tts","input":"hi","voice":"alloy"}`)
	})
	t.Run("transcriptions", func(t *testing.T) {
		s, sc := scribed(t)
		form, ctype := audioFormBody(t, "model", "ears/whisper-1")
		both(t, "ears", s.Handler(), func() int { n, _ := sc.got("/v1/audio/transcriptions"); return len(n) }, "POST", "/v1/audio/transcriptions", ctype, string(form))
	})
	t.Run("images", func(t *testing.T) {
		s, e := easeled(t)
		both(t, "art", s.Handler(), func() int { return len(e.got("/v1/images/generations")) }, "POST", "/v1/images/generations", "application/json", `{"model":"art/gpt-image-1","prompt":"a cat"}`)
	})
	t.Run("native", func(t *testing.T) {
		v := newVendorAPI(t)
		saveVendor(t, provider.Provider{ID: "acme", Name: "Acme", Chat: v.URL + "/v1", Key: "sk-acme", Models: []string{"m"}})
		both(t, "acme", nativeServe(t), func() int { return len(v.asked()) }, "POST", NativePath+"acme/v1/things", "application/json", `{}`)
	})
	t.Run("realtime", func(t *testing.T) {
		u, _, ts := rtServe(t)
		onlyFor(t, "oa", "claude")
		for _, agent := range []string{"codex", ""} {
			hd := http.Header{}
			if agent != "" {
				hd.Set("Authorization", "Bearer "+TokenFor(agent))
			}
			if _, res, err := rtDial(t, ts, "/v1/realtime?model=oa/gpt-realtime", hd); err == nil || res == nil || res.StatusCode != 403 || u.sessions() != 0 {
				t.Fatalf("%q: %v, %d sessions", agent, err, u.sessions())
			}
		}
		if _, _, err := rtDial(t, ts, "/v1/realtime?model=oa/gpt-realtime", http.Header{"Authorization": {"Bearer " + TokenFor("claude")}}); err != nil {
			t.Fatalf("claude: %v", err)
		}
	})
}

// A provider with no key and no account (a local ollama) is kept to its
// agents too: there is no account of it to hold a request off.
func TestOnlyAgentsOfAKeylessProvider(t *testing.T) {
	got, _ := agentRelay(t)
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "local", Name: "Local", Chat: p.Chat, Models: []string{"m", "embed-1", "gpt-image-1"}}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	asks := map[string]string{
		"/v1/chat/completions":   `{"model":"local/m","messages":[{"role":"user","content":"hi"}]}`,
		"/v1/embeddings":         `{"model":"local/embed-1","input":"hi"}`,
		"/v1/images/generations": `{"model":"local/gpt-image-1","prompt":"a cat"}`,
	}
	for path, body := range asks {
		agentAsk(t, h, "codex", path, body)
		if keys := got(); len(keys) == 0 {
			t.Fatalf("%s before: nothing sent", path)
		}
	}
	onlyFor(t, "local", "claude")
	for path, body := range asks {
		if w := agentAsk(t, h, "codex", path, body); w.Code != 403 || !strings.Contains(w.Body.String(), keptToOthers) || len(got()) != 0 {
			t.Fatalf("%s for codex: %d %s", path, w.Code, w.Body.String())
		}
		agentAsk(t, h, "claude", path, body)
		if keys := got(); len(keys) == 0 {
			t.Fatalf("%s for claude: nothing sent", path)
		}
	}
}

// What magpie asks for an agent while serving it (a search, an image read,
// a group's classifier) is on a provider kept to that agent, and never for
// another; with magpie's own requests among those it is kept to, for any.
// What it asks for itself (Memory) needs it named, and a check the user
// runs of a route is no agent's use and is let through.
func TestOnlyAgentsAndMagpiesOwnRequests(t *testing.T) {
	got, _ := agentRelay(t)
	s := New()
	h := s.Handler()
	inProcess := map[string]func(context.Context){
		"search": func(ctx context.Context) { s.searchWith(ctx, provider.Provider{ID: "relay"}, "m", "q", "") },
		"vision": func(ctx context.Context) {
			r := httptest.NewRequestWithContext(ownAsk(magpieChose(ctx)), "POST", "http://magpie/v1/chat/completions", nil)
			r.Header.Set("User-Agent", VisionAgent)
			s.serve(httptest.NewRecorder(), r, provider.Chat, []byte(agentRoutes[0].body))
		},
		"classifier": func(ctx context.Context) {
			s.askWaited(ctx)(access.Identity{}, "relay/m", []string{"code", "chat"}, before{}, false, "hi")
		},
	}
	try := func(when string, served map[string]bool, memory bool) {
		t.Helper()
		for name, ask := range inProcess {
			for agent, want := range served {
				noRests()
				ask(heldCtx(t, agent))
				if keys := relayKeys(got()); (len(keys) > 0) != want {
					t.Errorf("%s: %s for %s went on %v, want served %v", when, name, agent, keys, want)
				}
			}
		}
		noRests()
		agentAsk(t, h, memdistill.Agent, "/v1/messages", agentRoutes[2].body)
		if keys := relayKeys(got()); (len(keys) > 0) != memory {
			t.Errorf("%s: memory went on %v, want served %v", when, keys, memory)
		}
	}
	try("kept to nobody", map[string]bool{"claude": true, "codex": true}, true)
	onlyFor(t, "relay", "claude")
	try("kept to claude", map[string]bool{"claude": true, "codex": false}, false)
	noRests()
	if w := agentAsk(t, h, CheckAgent, agentRoutes[0].path, agentRoutes[0].body); w.Code != 200 || !slices.Equal(got(), []string{"sk-0"}) {
		t.Errorf("a check: %d %s", w.Code, w.Body.String())
	}
	onlyFor(t, "relay", "claude", OwnAgent)
	try("kept to claude and magpie", map[string]bool{"claude": true, "codex": true}, true)

	// a plan's own search service is asked with the plan's key by the same
	// rule
	p, err := provider.Find("relay")
	if err != nil {
		t.Fatal(err)
	}
	onlyFor(t, "relay", "claude")
	for agent, want := range map[string]bool{"claude": true, "codex": false} {
		if q, err := ownAccountOn(heldCtx(t, agent), *p); (err == nil) != want || want && q.Key != "sk-0" {
			t.Errorf("a plan's search for %s: %v, want served %v", agent, err, want)
		}
	}
	if _, err := ownAccountOn(t.Context(), *p); err == nil {
		t.Error("a plan's search for no agent's request was served")
	}
}

// Codex's own calls, sent to magpie's Codex path with its sign-in, don't
// spend the ChatGPT subscription when it is kept to other agents: a turn,
// an image and a native compaction are each refused with nothing asked of
// the backend, and with Codex among the agents, or nobody named, go as they
// did. The image and the compaction are relayed on the sign-in as they
// come, past the routing a turn takes, with one account and with a spare.
func TestOnlyAgentsHoldCodexsOwnSignIn(t *testing.T) {
	// package agent lists the agents and isn't linked here (knowClaudeCode)
	was := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "codex", Names: []string{"codex"}, UA: []string{"codex"}}}
	}
	t.Cleanup(func() { usage.PluginAgents = was })
	calls := []struct{ path, body string }{
		{"/responses", `{"model":"gpt-5.5","stream":true,"input":[{"type":"message","role":"user","content":"ping"}]}`},
		{"/images/generations", `{"model":"gpt-image-2","prompt":"a magpie"}`},
		{"/responses/compact", `{"model":"gpt-5.5","input":[{"type":"message","role":"user","content":"ping"}]}`},
	}
	for _, spares := range [][]string{nil, {"spare@example.com"}} {
		codexSignedIn(t, spares...)
		var asked []string
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body)
			asked = append(asked, strings.TrimPrefix(r.URL.Path, "/backend-api/codex"))
			switch {
			case strings.HasSuffix(r.URL.Path, "/images/generations"):
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"created":1,"data":[{"b64_json":"`+base64.StdEncoding.EncodeToString(pngBytes)+`"}]}`)
			case strings.HasSuffix(r.URL.Path, "/compact"):
				io.WriteString(w, `{"output":[{"type":"compaction","encrypted_content":"gAAAAAx"}]}`)
			default:
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, sse(
					`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`,
					`data: {"type":"response.output_text.delta","delta":"pong"}`,
					`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
			}
		}))
		t.Cleanup(up.Close)
		was := provider.CodexBase
		provider.CodexBase = up.URL + "/backend-api/codex"
		t.Cleanup(func() { provider.CodexBase = was })
		for _, only := range [][]string{nil, {"claude"}, {"claude", "codex"}} {
			onlyFor(t, "codex", only...)
			kept := len(only) == 1
			for _, c := range calls {
				for _, pinned := range []bool{false, true} {
					if pinned && !kept {
						continue
					}
					asked = nil
					req := httptest.NewRequest("POST", CodexPath+c.path, strings.NewReader(c.body))
					req.Header.Set("Authorization", "Bearer chatgpt-token")
					req.Header.Set("User-Agent", "codex_cli_rs/0.150.0 (Mac OS 26.2.0; arm64)")
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("chatgpt-account-id", "acct-1")
					if pinned {
						req.Header.Set(AccountHeader, "me@example.com")
					}
					rec := httptest.NewRecorder()
					New().Handler().ServeHTTP(rec, req)
					said := strings.ReplaceAll(rec.Body.String(), "\n", " ")
					switch {
					case kept && (len(asked) != 0 || rec.Code == 200 || !pinned && !strings.Contains(said, "codex "+keptToOthers)):
						t.Errorf("%d spares, kept to %v, pinned %v: %s went on %v: %d %s", len(spares), only, pinned, c.path, asked, rec.Code, said)
					case !kept && (rec.Code != 200 || !slices.Contains(asked, c.path)):
						t.Errorf("%d spares, kept to %v: %s asked %v: %d %s", len(spares), only, c.path, asked, rec.Code, said)
					}
				}
			}
		}
	}
}

// The embedding models an agent is handed for its own settings (Alma's
// Memory) leave out those of a provider kept to others.
func TestOnlyAgentsEmbeddingModels(t *testing.T) {
	fresh(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"object":"list","data":[{"id":"qwen3.7-max"},{"id":"text-embedding-v4"}]}`)
	}))
	t.Cleanup(up.Close)
	saveFetched(t, provider.Provider{ID: "relay", Name: "Relay", Chat: up.URL + "/v1", Key: "k"})
	for _, c := range []struct {
		only []string
		want int
	}{{nil, 1}, {[]string{"claude"}, 0}, {[]string{"alma"}, 1}} {
		onlyFor(t, "relay", c.only...)
		if ms := EmbeddingModelsFor("alma"); len(ms) != c.want {
			t.Errorf("kept to %v: Alma is given %+v, want %d", c.only, ms, c.want)
		}
	}
}

// The refusal is the same JSON error every other of magpie's is, so an
// agent shows its words.
func TestOnlyAgentsRefusalIsAnError(t *testing.T) {
	agentRelay(t)
	noFallback(t, "relay")
	onlyFor(t, "relay", "claude")
	w := agentAsk(t, New().Handler(), "codex", agentRoutes[1].path, agentRoutes[1].body)
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(w.Body.Bytes(), &e) != nil || !strings.Contains(e.Error.Message, "relay "+keptToOthers) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

// What magpie picks by itself for every agent (image recognition, web
// search, drawing) goes to a provider kept to some of them last, though it
// is the one held to: the others would be refused there. Its hold stays,
// and with no other provider it is still the pick, for the agents that may
// use it.
func TestOnlyAgentsPickedLast(t *testing.T) {
	fresh(t)
	seeing(t, provider.Provider{ID: "oai", Responses: "https://api.openai.com/v1"}, 1)
	seeing(t, provider.Provider{ID: "anth", Anthropic: "https://api.anthropic.com"}, 5)
	for id, cost := range map[string]float64{"cheap": 1, "dear": 9} {
		p := provider.Provider{ID: id, Name: id, Chat: "http://127.0.0.1:9/" + id, Key: "k"}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(id, p.Chat, []catalog.Model{{ID: "flux-" + id, Draws: true, Price: &catalog.Price{Input: cost}}}); err != nil {
			t.Fatal(err)
		}
	}
	writeAutoPicks(autoPicksFile{Seeded: true, Vision: "oai", Searcher: "oai", Drawer: "cheap"})
	picks := func() [3]string { return [3]string{AutoVision(), autoSearcherID(), AutoDrawer()} }
	first := [3]string{"oai/eye", "oai", "cheap/flux-cheap"}
	second := [3]string{"anth/eye", "anth", "dear/flux-dear"}
	if got := picks(); got != first {
		t.Fatalf("with none kept: %v, want %v", got, first)
	}
	onlyFor(t, "oai", "claude")
	onlyFor(t, "cheap", "claude")
	if got := picks(); got != second {
		t.Errorf("with oai and cheap kept to Claude: %v, want %v", got, second)
	}
	if turn := searchTurn(); len(turn) != 2 || turn[0].Provider.ID != "anth" {
		t.Errorf("searches go on in turn %v, want anth's first", turn)
	}
	if f := heldFile(t); f.Drawer != "cheap" {
		t.Errorf("drawing is held to %q, want cheap still", f.Drawer)
	}
	onlyFor(t, "anth", "claude")
	onlyFor(t, "dear", "claude")
	if got := picks(); got[0] == "" || got[1] == "" || got[2] != "cheap/flux-cheap" {
		t.Errorf("with every provider kept: %v, want one picked of each", got)
	}
	for _, id := range []string{"oai", "anth", "cheap", "dear"} {
		onlyFor(t, id)
	}
	if got := picks(); got != first {
		t.Errorf("with none kept again: %v, want %v", got, first)
	}
}

// A searcher picked in Settings and kept to other agents than the one
// that searches is asked nothing: the next searcher takes the search, as
// when a plan is out of its allowance. The agent it is kept to searches on
// it.
func TestOnlyAgentsSearcherHandsOn(t *testing.T) {
	ds, next, result := pickedSearchSetup(t, false, provider.Responses)
	ds.mu.Lock()
	ds.blind = false
	ds.mu.Unlock()
	st := settings.Load()
	st.Searcher = "ds/deepseek-flash"
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	onlyFor(t, "ds", "claude")
	searchForGLM(t, New())
	if a, b := ds.searches(), next.searches(); len(a) != 0 || len(b) != 1 {
		t.Fatalf("kept to Claude: the picked searcher asked %q, the next %q", a, b)
	}
	if r := result(); !strings.Contains(r, "22/17℃") {
		t.Fatalf("the model was told %q", r)
	}
	onlyFor(t, "ds", "claude", "other")
	searchForGLM(t, New())
	if a, b := ds.searches(), next.searches(); len(a) != 1 || len(b) != 1 {
		t.Fatalf("the agent among its agents: the picked searcher asked %q, the next %q", a, b)
	}
}

// An image model asked for without its provider is drawn by one the agent
// may use, whichever comes first, and an agent's own list of image models
// names none it may not draw with.
func TestOnlyAgentsImageModelByName(t *testing.T) {
	fresh(t)
	for _, id := range []string{"first", "second"} {
		p := provider.Provider{ID: id, Name: id, Responses: "https://" + id + ".example/v1", Key: "key"}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(id, p.Responses, []catalog.Model{{ID: "gpt-image-2", Draws: true}}); err != nil {
			t.Fatal(err)
		}
	}
	draws := func() string {
		r := httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
		p, _, _ := New().drawingModel(r, "gpt-image-2")
		return p.ID
	}
	listed := func(agent string) (ids []string) {
		for _, m := range ImageModelsFor(agent) {
			ids = append(ids, m.ID)
		}
		slices.Sort(ids)
		return ids
	}
	both := []string{"first/gpt-image-2", "second/gpt-image-2"}
	if got := draws(); got != "first" {
		t.Fatalf("with none kept, drawn by %q", got)
	}
	if got := listed("pi"); !slices.Equal(got, both) {
		t.Fatalf("with none kept, Pi's list is %q", got)
	}
	onlyFor(t, "first", "claude")
	if got := draws(); got != "second" {
		t.Errorf("with first kept to Claude, drawn by %q", got)
	}
	if got := listed("pi"); !slices.Equal(got, both[1:]) {
		t.Errorf("with first kept to Claude, Pi's list is %q", got)
	}
	if got := listed("claude"); !slices.Equal(got, both) {
		t.Errorf("Claude's list is %q", got)
	}
	// none left: the first is found all the same, and its refusal says why
	onlyFor(t, "second", "claude")
	if got := draws(); got != "first" {
		t.Errorf("with both kept to Claude, drawn by %q", got)
	}
}

// A Skydive session whose model is of a provider kept to other agents is
// refused as it opens, ChatGPT's own model and another's alike, and an
// agent it is kept to has one. What becomes kept meanwhile works no
// further step.
func TestOnlyAgentsSkydive(t *testing.T) {
	s, eye := skydiveEyed(t, func(int, string) ([]string, int, string) { return []string{skydiveDone}, 0, "" })
	noFallback(t, "plan")
	as := func(offer, agent string) *httptest.ResponseRecorder {
		return skydivePost(s, offer, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+TokenFor(agent)) })
	}
	onlyFor(t, "plan", "claude")
	_, offer := skydiveAsksModel(t, "plan/m1", true)
	if w := as(offer, "pi"); w.Code != 403 || !strings.Contains(w.Body.String(), "plan "+keptToOthers) {
		t.Errorf("a session of a provider kept to others: %d %s", w.Code, w.Body)
	}
	if n := len(eye.all()); n != 0 {
		t.Errorf("its model was asked %d times", n)
	}
	end, offer := skydiveAsksModel(t, "plan/m1", true)
	m := skydiveMacs(t, end, as(offer, "claude"))
	skydiveTypes(t, m, "open the mail")
	skydiveGets(t, m.said, "It is open.")
	onlyFor(t, "plan", "pi")
	skydiveTypes(t, m, "and the calendar")
	skydiveGets(t, m.said, keptToOthers)
	if n := len(eye.all()); n != 1 {
		t.Errorf("the model was asked %d times, want once", n)
	}

	codexSignedIn(t)
	seen := skydiveUp(t, nil)
	skydiveOn(t)
	onlyFor(t, "codex", "claude")
	if w := skydiveSendOn("", "/realtime/sd", skydiveAsk, TokenFor("pi")); w.Code != 403 || !strings.Contains(w.Body.String(), "codex "+keptToOthers) || len(seen()) != 0 {
		t.Errorf("ChatGPT's own model: %d %s, asked %d times", w.Code, w.Body, len(seen()))
	}
	if w := skydiveSendOn("", "/realtime/sd", skydiveAsk, TokenFor("claude")); w.Code != http.StatusCreated || len(seen()) != 1 {
		t.Errorf("ChatGPT's own model, for an agent it is kept to: %d %s, asked %d times", w.Code, w.Body, len(seen()))
	}
}
