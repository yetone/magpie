package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// claudeRefuses has the fake Claude Code fail as Claude Code does on a
// sign-in Anthropic refused, on the accounts whose token is one of toks
// (all of them with none), and answer on the others.
func claudeRefuses(t *testing.T, calls string, toks ...string) {
	t.Helper()
	claudeRefusesThen(t, calls, "", toks...)
}

// claudeRefusesThen is claudeRefuses with then, a shell line, run between
// the end of an answer and the turn's result.
func claudeRefusesThen(t *testing.T, calls, then string, toks ...string) {
	t.Helper()
	refused := `[ -z "` + strings.Join(toks, "") + `" ]`
	for _, tok := range toks {
		refused += ` || [ "$tok" = "` + tok + `" ]`
	}
	script := `#!/bin/sh
case "$1" in auth) exit 1;; esac
` + fakeClaudeCreds + `while read -r line; do
  tok=$(grep -o 'tok-[a-z]*' "$creds" | head -1)
  echo "$tok" >> '` + calls + `'
  if ` + refused + `; then
    echo '{"type":"result","is_error":true,"result":"Failed to authenticate: OAuth session expired and could not be refreshed"}'
  else
    echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
    echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"healthy account"}}}'
    echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}}'
    echo '{"type":"stream_event","event":{"type":"message_stop"}}'
    ` + then + `
    echo '{"type":"result","is_error":false,"result":""}'
  fi
done
`
	binary := strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))[0]
	testenv.Program(t, filepath.Join(binary, "claude"), script)
}

func askClaudeModel(s *Server, text string) *httptest.ResponseRecorder {
	body := `{"model":"claude/claude-sonnet-5","max_tokens":100,"messages":[{"role":"user","content":"` + text + `"}]}`
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)))
	return rec
}

// An account Anthropic refused goes to the next one at once, with no rest
// to wait out and then fail again: its sign-in is not run again.
func TestClaudeAuthFailureFallsBackWithoutRetryingTheLogin(t *testing.T) {
	claudeMadeFirst(t, false)
	s := New()
	t.Cleanup(s.subscription.abortAll)
	calls := filepath.Join(t.TempDir(), "calls")
	claudeRefuses(t, calls, "tok-a")
	for _, text := range []string{"first", "second"} {
		if rec := askClaudeModel(s, text); rec.Code != 200 || !strings.Contains(rec.Body.String(), "healthy account") {
			t.Fatalf("%s: %d %s", text, rec.Code, rec.Body.String())
		}
	}
	if b, _ := os.ReadFile(calls); strings.Count(string(b), "tok-a\n") != 1 {
		t.Fatalf("refused login run again: %s", b)
	}
	routes := s.Trace(context.Background(), 0, 0).Routes
	slices.SortFunc(routes, func(a, b Route) int { return int(a.Seq - b.Seq) })
	for i, route := range routes {
		if len(route.Tries) != 2 || route.Tries[0].Fail != failAuth || route.Tries[0].Rest != nil {
			t.Fatalf("request %d: the refusal not told as one, or rested: %+v", i, route.Tries)
		}
	}
	if !strings.Contains(routes[0].Tries[0].Error, "OAuth session expired") || !strings.Contains(routes[1].Tries[0].Error, "sign in again") {
		t.Fatalf("errors told: %q, %q", routes[0].Tries[0].Error, routes[1].Tries[0].Error)
	}
}

// With every account refused, the agent is told to sign in again, not that
// nothing is ready.
func TestClaudeAllRefusedSaysSignInAgain(t *testing.T) {
	claudeMadeFirst(t, false)
	loginFile := filepath.Join(filepath.Dir(provider.Path()), "logins.json")
	var logins []map[string]any
	raw, _ := os.ReadFile(loginFile)
	if err := json.Unmarshal(raw, &logins); err != nil {
		t.Fatal(err)
	}
	for _, l := range logins {
		l["on"] = false
	}
	if err := os.WriteFile(loginFile, mustJSON(logins), 0o600); err != nil {
		t.Fatal(err)
	}
	claudeRefuses(t, filepath.Join(t.TempDir(), "calls"))
	s := New()
	t.Cleanup(s.subscription.abortAll)
	askClaudeModel(s, "first")
	if rec := askClaudeModel(s, "second"); rec.Code == 200 || !strings.Contains(rec.Body.String(), "sign in again") {
		t.Fatalf("not told to sign in again: %d %s", rec.Code, rec.Body.String())
	}
}

// claudeSaysAuth has the fake Claude Code fail every turn as Claude Code
// 2.1 does on a sign-in it can't use: its assistant line's error kind
// (authentication_failed) and words, with no status, as it says "Not
// logged in · Please run /login" for a sign-in it doesn't have. Each turn
// it is asked is a line in calls.
func claudeSaysAuth(t *testing.T, calls, kind, words string) {
	t.Helper()
	script := `#!/bin/sh
case "$1" in auth) exit 1;; esac
if [ "$2" = "/usage" ]; then exit 1; fi
while read -r line; do
  echo turn >> '` + calls + `'
  echo '{"type":"assistant","message":{"id":"x","model":"<synthetic>","role":"assistant","content":[{"type":"text","text":"` + words + `"}]},"error":"` + kind + `"}'
  echo '{"type":"result","subtype":"success","is_error":true,"result":"` + words + `"}'
done
`
	binary := strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))[0]
	testenv.Program(t, filepath.Join(binary, "claude"), script)
}

// claudeAlone leaves Claude Code's own account the only Claude account on.
func claudeAlone(t *testing.T) {
	t.Helper()
	loginFile := filepath.Join(filepath.Dir(provider.Path()), "logins.json")
	var logins []map[string]any
	raw, _ := os.ReadFile(loginFile)
	if err := json.Unmarshal(raw, &logins); err != nil {
		t.Fatal(err)
	}
	for _, l := range logins {
		l["on"] = false
	}
	if err := os.WriteFile(loginFile, mustJSON(logins), 0o600); err != nil {
		t.Fatal(err)
	}
}

// gakiclin1 on X: Claude Code said "Not logged in · Please run /login"
// (authentication_failed, no status), which was told as a 502 and asked
// of the same account again after a pause, six times in a minute, and
// each request after did the same. A sign-in Claude Code doesn't have
// isn't a moment's failure: the account is asked once, the agent is told
// to sign in again in magpie, and the next request doesn't run Claude
// Code on it at all. Words Claude Code may say of it later count by its
// kind too.
func TestClaudeCodeNotLoggedInIsNotAskedAgain(t *testing.T) {
	for _, words := range []string{
		"Not logged in · Please run /login",
		"Login expired · Please run /login",
		"Words a later Claude Code says of a sign-in",
	} {
		t.Run(words, func(t *testing.T) {
			claudeMadeFirst(t, false)
			claudeAlone(t)
			calls := filepath.Join(t.TempDir(), "calls")
			claudeSaysAuth(t, calls, "authentication_failed", words)
			s := New()
			t.Cleanup(s.subscription.abortAll)
			rec := askClaudeModel(s, "first")
			if rec.Code == 200 || !strings.Contains(rec.Body.String(), "sign in to this account again in magpie") {
				t.Fatalf("first: %d %s", rec.Code, rec.Body.String())
			}
			if b, _ := os.ReadFile(calls); strings.Count(string(b), "turn\n") != 1 {
				t.Fatalf("the account was asked %d times for one request", strings.Count(string(b), "turn\n"))
			}
			r := lastRoute(s)
			if len(r.Tries) != 1 || r.Tries[0].Fail != failAuth || r.Tries[0].Again != 0 || r.Tries[0].Rest != nil {
				t.Fatalf("tries: %+v", r.Tries)
			}
			if rec := askClaudeModel(s, "second"); rec.Code == 200 || !strings.Contains(rec.Body.String(), "sign in again") {
				t.Fatalf("second: %d %s", rec.Code, rec.Body.String())
			}
			if b, _ := os.ReadFile(calls); strings.Count(string(b), "turn\n") != 1 {
				t.Fatalf("Claude Code run again on a sign-in it doesn't have: %d turns", strings.Count(string(b), "turn\n"))
			}
		})
	}
}

// Claude Code's own word for a moment's failure of its sign-in check,
// told as authentication_failed too, is a moment's: the account is asked
// again after a pause, as before, and kept. So it is with a 5-hour window
// kept for the account, as Claude Code tells one on every answer: its
// reply says the window's reset (limitHeaders), which is when the window
// renews, not when to try again (#8824: red in every full run, after an
// earlier test's answer on a@example.com had kept one).
func TestClaudeCodeTemporaryAuthErrorIsAskedAgain(t *testing.T) {
	for _, kept := range []string{"none", "allowed", "allowed_warning", "no status"} {
		t.Run(kept, func(t *testing.T) {
			claudeMadeFirst(t, false)
			claudeAlone(t)
			provider.ForgetClaudeLimitsForTest("a@example.com")
			t.Cleanup(func() { provider.ForgetClaudeLimitsForTest("a@example.com") })
			if kept != "none" {
				status := kept
				if kept == "no status" {
					status = ""
				}
				provider.NoteClaudeLimits("a@example.com", []provider.ClaudeLimit{{Kind: "five_hour", Used: 0.1, ResetsAt: time.Now().Add(3 * time.Hour).Unix(), Status: status}})
			}
			calls := filepath.Join(t.TempDir(), "calls")
			claudeSaysAuth(t, calls, "authentication_failed", "Authentication error · This may be a temporary network issue, please try again")
			s := New()
			t.Cleanup(s.subscription.abortAll)
			if rec := askClaudeModel(s, "first"); rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "sign in") {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
			if b, _ := os.ReadFile(calls); strings.Count(string(b), "turn\n") < 2 {
				t.Fatalf("a moment's failure not asked again: %s; tries %+v", b, lastRoute(s).Tries)
			}
			if r := lastRoute(s); r.Tries[0].Fail == failAuth {
				t.Fatalf("told as the sign-in: %+v", r.Tries)
			}
		})
	}
}

// Another vendor saying a Claude sign-in's words (an OpenCode plugin on
// Anthropic's OAuth: "OAuth access token has been revoked") isn't a Claude
// account Anthropic refused: it rests as any failure does, and isn't told
// as needing a sign-in that magpie would never try again (#716 review).
// Claude Code's own words (gakiclin1 on X) are a Claude account's alone too.
func TestSignInWordsFromAnotherVendorRest(t *testing.T) {
	for _, words := range []string{"OAuth access token has been revoked", "Not logged in · Please run /login"} {
		t.Run(words, func(t *testing.T) {
			fresh(t)
			revoked := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				io.WriteString(w, `{"error":{"message":"`+words+`"}}`)
			})
			serveOn(t, "a", "ka", []string{"m"}, revoked)
			serveOn(t, "b", "kb", []string{"m"}, &keyed{})
			if err := provider.SaveGroup(provider.Group{Name: "Two", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			s := New()
			if code, body := postAs(t, s, "", `{"model":"group/two","messages":[{"role":"user","content":"hi"}]}`); code != 200 || !strings.Contains(body, "from kb") {
				t.Fatalf("%d %s", code, body)
			}
			if r := lastRoute(s); len(r.Tries) != 2 || r.Tries[0].Fail == failAuth || r.Tries[0].Rest == nil {
				t.Fatalf("not rested as before: %+v", r.Tries)
			}
		})
	}
}

// k0255947 on X, after v0.1.6886: the account Claude Code itself holds,
// as one signed in through magpie while Claude Code had none is, said
// "sign in again" for good after one refresh failed for the moment. Its
// refusal is held a while, then one request runs on it again; that turn
// going through clears it, so the requests after aren't refused between
// tries.
func TestClaudeOwnRefusalAfterAFailedRefreshServesAgain(t *testing.T) {
	claudeMadeFirst(t, false)
	claudeAlone(t)
	calls := filepath.Join(t.TempDir(), "calls")
	claudeRefuses(t, calls, "tok-a")
	s := New()
	t.Cleanup(s.subscription.abortAll)
	if rec := askClaudeModel(s, "first"); rec.Code == 200 {
		t.Fatalf("first: %d %s", rec.Code, rec.Body.String())
	}
	if rec := askClaudeModel(s, "second"); rec.Code == 200 || !strings.Contains(rec.Body.String(), "sign in again") {
		t.Fatalf("second, held off: %d %s", rec.Code, rec.Body.String())
	}
	if b, _ := os.ReadFile(calls); strings.Count(string(b), "tok-a\n") != 1 {
		t.Fatalf("run again at once after the refusal: %s", b)
	}
	// Claude Code's refresh works again, and the try is due
	claudeRefuses(t, calls, "tok-none")
	claudeTryDue(t)
	for _, text := range []string{"third", "fourth"} {
		if rec := askClaudeModel(s, text); rec.Code != 200 || !strings.Contains(rec.Body.String(), "healthy account") {
			t.Fatalf("%s: %d %s", text, rec.Code, rec.Body.String())
		}
		claudeNotRefused(t, text)
	}
}

// #11012: a turn's result comes after its reply ended, and after a reply
// that calls the agent's tools not until they are all answered, minutes on.
// The account that serves again isn't refused to the requests made
// meanwhile, another conversation's or the agent's own side requests: its
// refusal is gone by the time the reply is.
func TestClaudeRefusalIsGoneBeforeTheTurnEnds(t *testing.T) {
	claudeMadeFirst(t, false)
	claudeAlone(t)
	calls := filepath.Join(t.TempDir(), "calls")
	claudeRefuses(t, calls, "tok-a")
	s := New()
	t.Cleanup(s.subscription.abortAll)
	if rec := askClaudeModel(s, "first"); rec.Code == 200 {
		t.Fatalf("first: %d %s", rec.Code, rec.Body.String())
	}
	// each turn's result waits for a line no one writes, as one waits for
	// its tools' results
	claudeRefusesThen(t, calls, "read -r line || exit 0", "tok-none")
	claudeTryDue(t)
	for _, text := range []string{"the try", "another conversation"} {
		if rec := askClaudeModel(s, text); rec.Code != 200 || !strings.Contains(rec.Body.String(), "healthy account") {
			t.Fatalf("%s: %d %s", text, rec.Code, rec.Body.String())
		}
		claudeNotRefused(t, text)
	}
}

// claudeLogins are the saved logins as kept in file, and own is
// a@example.com's among them, Claude Code's own.
func claudeLogins(t *testing.T) (file string, logins []map[string]any, own map[string]any) {
	t.Helper()
	file = filepath.Join(filepath.Dir(provider.Path()), "logins.json")
	raw, _ := os.ReadFile(file)
	if err := json.Unmarshal(raw, &logins); err != nil {
		t.Fatal(err)
	}
	for _, l := range logins {
		if l["user"] == "a@example.com" {
			own = l
		}
	}
	if own == nil {
		t.Fatalf("Claude Code's own account isn't saved: %s", raw)
	}
	return file, logins, own
}

// claudeTryDue has the next try of the account's refusal due now.
func claudeTryDue(t *testing.T) {
	t.Helper()
	file, logins, own := claudeLogins(t)
	if own["retryAt"] == nil {
		t.Fatal("the refusal has no try to come")
	}
	own["retryAt"] = time.Now().Add(-time.Second).UTC()
	if err := os.WriteFile(file, mustJSON(logins), 0o600); err != nil {
		t.Fatal(err)
	}
}

// claudeNotRefused fails where the account's refusal is kept after it
// answered.
func claudeNotRefused(t *testing.T, after string) {
	t.Helper()
	if _, _, own := claudeLogins(t); own["lapsed"] != nil || own["retryAt"] != nil {
		t.Errorf("%s: worked, refusal kept: %v, tried again at %v", after, own["lapsed"], own["retryAt"])
	}
}
