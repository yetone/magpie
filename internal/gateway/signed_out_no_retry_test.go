package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// signedOutAsks are one request in each protocol an agent speaks, for
// model.
func signedOutAsks(model string) map[string][2]string {
	return map[string][2]string{
		"messages":  {"/v1/messages", `{"model":"` + model + `","max_tokens":50,"messages":[{"role":"user","content":"hi"}]}`},
		"stream":    {"/v1/messages", `{"model":"` + model + `","max_tokens":50,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		"responses": {"/v1/responses", `{"model":"` + model + `","stream":true,"input":"hi"}`},
		"chat":      {"/v1/chat/completions", `{"model":"` + model + `","stream":true,"messages":[{"role":"user","content":"hi"}]}`},
	}
}

func askedAndTold(s *Server, path, auth, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// toldNoRetry checks a refusal's status and whether it says not to ask again.
func toldNoRetry(t *testing.T, name string, rec *httptest.ResponseRecorder, status int, stop bool) {
	t.Helper()
	want := ""
	if stop {
		want = "false"
	}
	if got := rec.Header().Get("X-Should-Retry"); rec.Code != status || got != want {
		t.Errorf("%s: told %d with X-Should-Retry %q, want %d with %q: %.300s", name, rec.Code, got, status, want, rec.Body.String())
	}
}

// chatGPTRefuses stands in for the ChatGPT backend with every access token
// refused, said so in reply; tokens answers the refreshes.
func chatGPTRefuses(t *testing.T, reply string, tokens http.HandlerFunc) {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, reply)
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	tk := httptest.NewServer(tokens)
	t.Cleanup(tk.Close)
	t.Cleanup(provider.CodexTokenURLForTest(tk.URL))
}

const chatGPTRevoked = `{"error":{"message":"Encountered invalidated oauth token for user, failing request","code":"token_revoked"},"status":401}`

func refreshSays(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

// zhao_jiaxi_3261 on X: with an account's token revoked, Claude Code sent
// one request 21 times. Once every account of the model is signed out, the
// 401 says not to send it again, in every protocol, that time and the next,
// and each account's row says to sign in again. Claude Code signed in to
// claude.ai is told it as a 502 (keepsSignIn), and not to send it again
// either.
func TestEveryAccountSignedOutSaysNotToRetry(t *testing.T) {
	for name, ask := range signedOutAsks("codex/gpt-5.5") {
		t.Run(name, func(t *testing.T) {
			codexSignedIn(t, "spare@example.com")
			chatGPTRefuses(t, chatGPTRevoked, refreshSays(401, `{"error":{"message":"Your refresh token has been invalidated.","code":"refresh_token_invalidated"}}`))
			s := New()
			toldNoRetry(t, "first", askedAndTold(s, ask[0], "", ask[1]), 401, true)
			toldNoRetry(t, "second", askedAndTold(s, ask[0], "", ask[1]), 401, true)
			for _, user := range []string{"me@example.com", "spare@example.com"} {
				if why := codexLapsed(t, user); !strings.Contains(why, "sign in again") {
					t.Errorf("%s's row says %q, want it to say to sign in again", user, why)
				}
			}
			if ask[0] == "/v1/messages" {
				toldNoRetry(t, "with a Claude sign-in", askedAndTold(s, ask[0], "Bearer sk-ant-oat01-"+strings.Repeat("a", 24), ask[1]), 502, true)
			}
		})
	}
}

// An account the next request may be answered on is not said to be out for
// good: its token was renewed after the refusal, or the renewal got no
// answer and says nothing of the sign-in.
func TestSignInThatMayComeBackIsAskedAgain(t *testing.T) {
	fresh := `{"id_token":"","access_token":"h.eyJleHAiOjQxMDI0NDQ4MDB9.s","refresh_token":"r-new"}`
	for _, c := range []struct {
		name, reply string
		tokens      http.HandlerFunc
	}{
		{"revoked and refreshed", chatGPTRevoked, refreshSays(200, fresh)},
		{"revoked, the refresh unanswered", chatGPTRevoked, refreshSays(503, `{}`)},
		{"expired", `{"error":{"message":"Provided authentication token is expired. Please try signing in again.","code":"token_expired"},"status":401}`, refreshSays(200, fresh)},
	} {
		t.Run(c.name, func(t *testing.T) {
			codexSignedIn(t)
			chatGPTRefuses(t, c.reply, c.tokens)
			ask := signedOutAsks("codex/gpt-5.5")["messages"]
			rec := askedAndTold(New(), ask[0], "", ask[1])
			toldNoRetry(t, "told", rec, 401, false)
			if why := codexLapsed(t, "me@example.com"); why != "" {
				t.Errorf("its row says %q, want nothing", why)
			}
		})
	}
}

// A provider's key refused with a 401 is the user's to change: the agent is
// told not to send the request again, with every key of it refused, and on
// the requests after, which ask only one of those resting. Not where
// another key or member failed for a moment, or answers; nor where the user
// has the vendor's errors come as they are.
func TestRefusedKeySaysNotToRetry(t *testing.T) {
	const bad = `{"error":{"message":"Incorrect API key provided","type":"invalid_request_error","code":"invalid_api_key"}}`
	refuse := func(asked *atomic.Int32) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			asked.Add(1)
			refreshSays(401, bad)(w, r)
		}
	}
	for name, ask := range signedOutAsks("a/m") {
		t.Run(name, func(t *testing.T) {
			fresh(t)
			var asked atomic.Int32
			serveOn(t, "a", "k1", []string{"m"}, refuse(&asked), "k2", "k3")
			s := New()
			toldNoRetry(t, "first", askedAndTold(s, ask[0], "", ask[1]), 401, true)
			if asked.Load() < 3 {
				t.Errorf("asked %d times, want each key", asked.Load())
			}
			toldNoRetry(t, "second", askedAndTold(s, ask[0], "", ask[1]), 401, true)
		})
	}
	ask := signedOutAsks("group/g")["messages"]
	group := func(t *testing.T) {
		if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("another answers", func(t *testing.T) {
		fresh(t)
		var asked atomic.Int32
		serveOn(t, "a", "k", []string{"m"}, refuse(&asked))
		serveOn(t, "b", "k", []string{"m"}, &keyed{})
		group(t)
		toldNoRetry(t, "told", askedAndTold(New(), ask[0], "", ask[1]), 200, false)
	})
	t.Run("another is resting", func(t *testing.T) {
		fresh(t)
		fastPauses(t)
		var asked, busy atomic.Int32
		serveOn(t, "a", "k", []string{"m"}, refuse(&asked))
		serveOn(t, "b", "k", []string{"m"}, vendorSays(&busy, 503, "upstream unavailable"))
		group(t)
		s := New()
		for range 3 {
			rec := askedAndTold(s, ask[0], "", ask[1])
			if got := rec.Header().Get("X-Should-Retry"); rec.Code < 400 || got != "" {
				t.Errorf("told %d with X-Should-Retry %q while b is only down: %.200s", rec.Code, got, rec.Body.String())
			}
		}
	})
	t.Run("errors as they come", func(t *testing.T) {
		fresh(t)
		up := httptest.NewServer(refuse(new(atomic.Int32)))
		t.Cleanup(up.Close)
		if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Chat: up.URL + "/v1", PassErrors: true}); err != nil {
			t.Fatal(err)
		}
		ask := signedOutAsks("a/m")["chat"]
		toldNoRetry(t, "told", askedAndTold(New(), ask[0], "", ask[1]), 401, false)
	})
	t.Run("counting tokens", func(t *testing.T) {
		fresh(t)
		up := httptest.NewServer(refuse(new(atomic.Int32)))
		t.Cleanup(up.Close)
		if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Anthropic: up.URL}); err != nil {
			t.Fatal(err)
		}
		toldNoRetry(t, "told", askedAndTold(New(), "/v1/messages/count_tokens", "", `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`), 401, true)
	})
}

// A Remote magpie's 401 may be an account's of its own that it renews for
// the next request: it is told not to be asked again only when that magpie
// said so.
func TestRemoteMagpies401SaysWhatItSaid(t *testing.T) {
	for _, said := range []string{"", "false"} {
		t.Run("said "+said, func(t *testing.T) {
			fresh(t)
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if said != "" {
					w.Header().Set("X-Should-Retry", said)
				}
				refreshSays(401, `{"type":"error","error":{"type":"authentication_error","message":"token expired"}}`)(w, r)
			}))
			t.Cleanup(up.Close)
			if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: "k", Models: []string{"m"},
				Chat: up.URL + "/v1", Anthropic: up.URL, Responses: up.URL + "/v1"}); err != nil {
				t.Fatal(err)
			}
			ask := signedOutAsks("office/m")["messages"]
			toldNoRetry(t, "told", askedAndTold(New(), ask[0], "", ask[1]), 401, said != "")
		})
	}
}

// A Claude account whose sign-in is gone: Claude Code using magpie is told
// not to send the request again, and the account's row says to sign in
// again. One Claude Code fails on for a moment is asked again as before.
func TestClaudeAccountSignedOutSaysNotToRetry(t *testing.T) {
	for _, c := range []struct {
		words string
		gone  bool
	}{
		{"OAuth token revoked · Please run /login", true},
		{"Authentication error · This may be a temporary network issue, please try again", false},
	} {
		t.Run(c.words, func(t *testing.T) {
			claudeMadeFirst(t, false)
			claudeAlone(t)
			fastPauses(t)
			claudeSaysAuth(t, filepath.Join(t.TempDir(), "calls"), "authentication_failed", c.words)
			s := New()
			t.Cleanup(s.subscription.abortAll)
			want := ""
			if c.gone {
				want = "false"
			}
			for _, turn := range []string{"first", "second"} {
				rec := askClaudeModel(s, turn)
				if got := rec.Header().Get("X-Should-Retry"); rec.Code < 400 || got != want {
					t.Errorf("%s: told %d with X-Should-Retry %q, want %q: %.300s", turn, rec.Code, got, want, rec.Body.String())
				}
			}
			lapsed := false
			for _, l := range provider.Logins("claude") {
				lapsed = lapsed || l.User == "a@example.com" && l.Lapsed != ""
			}
			if lapsed != c.gone {
				t.Errorf("the account's row says signed out: %v, want %v", lapsed, c.gone)
			}
		})
	}
}

// A plugin's account, signed out by its plugin, is told the same.
func TestPluginAccountSignedOutSaysNotToRetry(t *testing.T) {
	bun := testenv.Bun(t)
	fresh(t)
	t.Setenv("MAGPIE_BUN", bun)
	var asked atomic.Int32
	signedOutMember(t, &asked)
	ask := signedOutAsks("fakeco/fake-1")["messages"]
	s := New()
	toldNoRetry(t, "first", askedAndTold(s, ask[0], "", ask[1]), 401, true)
	toldNoRetry(t, "second", askedAndTold(s, ask[0], "", ask[1]), 401, true)
}
