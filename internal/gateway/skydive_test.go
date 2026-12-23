package gateway

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// skydiveAsk is an offer as a client writes it, spaced so that a body
// written again by magpie would show.
const skydiveAsk = `{ "session": {"type":"skydive", "model":"sd-fast", "context":"be brief"},  "transport":{"type":"webrtc","sdp":"v=0\r\n"} }`

const skydiveSays = `{"session":{"id":"sess_1"},"transport":{"type":"webrtc","sdp":"v=0 answer"}}`

type skydiveSeen struct {
	path, acct, body string
	header           http.Header
}

// skydiveUp stands in for ChatGPT's backend: answer gives the account's
// status and body, nil for the 201 a session gets.
func skydiveUp(t *testing.T, answer func(acct string) (int, string)) func() []skydiveSeen {
	t.Helper()
	var mu sync.Mutex
	var seen []skydiveSeen
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		acct := r.Header.Get("Chatgpt-Account-Id")
		mu.Lock()
		seen = append(seen, skydiveSeen{r.Method + " " + r.URL.Path, acct, string(b), r.Header.Clone()})
		mu.Unlock()
		code, said := http.StatusCreated, skydiveSays
		if answer != nil {
			code, said = answer(acct)
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		io.WriteString(w, said)
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	return func() []skydiveSeen {
		mu.Lock()
		defer mu.Unlock()
		var out []skydiveSeen
		for _, s := range seen {
			if strings.HasSuffix(s.path, "/realtime/sd") {
				out = append(out, s)
			}
		}
		return out
	}
}

func skydiveOn(t *testing.T) {
	t.Helper()
	if err := settings.SetSkydive(true); err != nil {
		t.Fatal(err)
	}
}

func skydiveSend(path, body, secret string) *httptest.ResponseRecorder {
	return skydiveSendOn("", path, body, secret)
}

// skydiveSendOn names the account too, as AccountHeader does.
func skydiveSendOn(account, path, body, secret string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	if account != "" {
		r.Header.Set(AccountHeader, account)
	}
	r.RemoteAddr = "127.0.0.1:50123"
	r.Header.Set("User-Agent", "a-client/2")
	r.Header.Set("X-Other", "its own")
	if secret != "" {
		r.Header.Set("Authorization", "Bearer "+secret)
	}
	w := httptest.NewRecorder()
	New().Handler().ServeHTTP(w, r)
	return w
}

// An offer reaches ChatGPT as the client wrote it, at the origin's own
// path, with the account's sign-in and nothing that names magpie or
// passes for Codex; the answer comes back as ChatGPT gave it.
func TestSkydiveOffer(t *testing.T) {
	for _, path := range []string{"/realtime/sd", "/v1/realtime/sd"} {
		codexSignedIn(t)
		seen := skydiveUp(t, nil)
		skydiveOn(t)
		w := skydiveSend(path, skydiveAsk, "")
		if w.Code != http.StatusCreated || w.Body.String() != skydiveSays || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
			t.Fatalf("%s: %d %q %s", path, w.Code, w.Header().Get("Content-Type"), w.Body)
		}
		got := seen()
		if len(got) != 1 {
			t.Fatalf("%s: ChatGPT was asked %d times", path, len(got))
		}
		if got[0].path != "POST /realtime/sd" || got[0].acct != "acct-1" || got[0].body != skydiveAsk {
			t.Errorf("%s: sent %+v", path, got[0])
		}
		var names []string
		for k, vs := range got[0].header {
			names = append(names, k)
			if strings.Contains(strings.ToLower(k+" "+strings.Join(vs, " ")), "magpie") {
				t.Errorf("%s: %s names magpie: %q", path, k, vs)
			}
		}
		slices.Sort(names)
		// Accept-Encoding and Content-Length are Go's transport's
		if want := []string{"Accept-Encoding", "Authorization", "Chatgpt-Account-Id", "Content-Length", "Content-Type", "User-Agent", "X-Skydive-Preview"}; !slices.Equal(names, want) {
			t.Errorf("%s: headers %v, want %v", path, names, want)
		}
		if a := got[0].header.Get("Authorization"); !strings.HasPrefix(a, "Bearer h.") {
			t.Errorf("%s: signed %.12q", path, a)
		}
		if ua := got[0].header.Get("User-Agent"); ua != "skydive-client/1.0" {
			t.Errorf("%s: User-Agent %q", path, ua)
		}
		if pin := w.Header().Get(AccountHeader); !strings.HasPrefix(pin, "codex/") || len(pin) == len("codex/") {
			t.Errorf("%s: the user's own client isn't told the account: %q", path, pin)
		}
	}
}

// Skydive is off until the user turns it on, and nothing is sent then.
func TestSkydiveOffAsksNobody(t *testing.T) {
	codexSignedIn(t)
	seen := skydiveUp(t, nil)
	if w := skydiveSend("/realtime/sd", skydiveAsk, ""); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "Skydive is off") {
		t.Errorf("off: %d %s", w.Code, w.Body)
	}
	skydiveOn(t)
	if err := os.WriteFile(settings.Path(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := skydiveSend("/realtime/sd", skydiveAsk, ""); w.Code != http.StatusForbidden {
		t.Errorf("unread settings: %d %s", w.Code, w.Body)
	}
	if n := len(seen()); n != 0 {
		t.Errorf("ChatGPT was asked %d times", n)
	}
}

// Only ChatGPT's desktop models go this way, named in the offer.
func TestSkydiveModelNamed(t *testing.T) {
	codexSignedIn(t)
	seen := skydiveUp(t, nil)
	skydiveOn(t)
	for _, body := range []string{``, `{`, `{}`, `{"model":"sd-fast"}`, `{"session":{"model":7}}`, `{"session":{"model":"gpt-5.5"}}`, `{"session":{"model":"sd-"}}`, `{"session":{"model":"plan/sd-fast"}}`} {
		if w := skydiveSend("/realtime/sd", body, ""); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "sd-fast") {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	// named twice, what is checked here may not be what ChatGPT reads
	for _, body := range []string{
		`{"session":{"model":"sd-fast","model":"gpt-5.5"}}`, `{"session":{"model":"gpt-5.5","model":"sd-fast"}}`,
		`{"session":{"model":"sd-fast"},"session":{"model":"gpt-5.5"}}`,
		`{"session":{"model":"gpt-5.5","mod\u0065l":"sd-fast"}}`, `{"session":{"mod\u0065l":"gpt-5.5","model":"sd-fast"}}`,
		`{"session":{"model":"sd-fast"},"s\u0065ssion":{"model":"gpt-5.5"}}`, `{"session":{"model":["gpt-5.5"],"model":"sd-fast"}}`,
	} {
		if w := skydiveSend("/realtime/sd", body, ""); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if n := len(seen()); n != 0 {
		t.Errorf("ChatGPT was asked %d times", n)
	}
	// a session named twice goes on once, the one that was read (onceNamed)
	w := skydiveSend("/realtime/sd", `{"session":{"model":"gpt-5.5"},"session":{"model":"sd-fast"}}`, "")
	if got := seen(); w.Code != http.StatusCreated || len(got) != 1 || got[0].body != `{"session":{"model":"sd-fast"}}` {
		t.Errorf("two sessions: %d, sent %+v", w.Code, got)
	}
	// and no list of models names one: a chat can't ask for it
	for _, path := range []string{"/v1/models", "/v1/models?kind=all"} {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "127.0.0.1:50123"
		w := httptest.NewRecorder()
		New().Handler().ServeHTTP(w, r)
		if w.Code != 200 || strings.Contains(w.Body.String(), "sd-fast") {
			t.Errorf("%s: %d, lists sd-fast: %v", path, w.Code, strings.Contains(w.Body.String(), "sd-fast"))
		}
	}
}

// With no ChatGPT account, the user is told that is what it takes.
func TestSkydiveNeedsAnAccount(t *testing.T) {
	fresh(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	skydiveOn(t)
	if w := skydiveSend("/realtime/sd", skydiveAsk, ""); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "ChatGPT account") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

// What is about the account goes on to the next one; what is about the
// offer is answered at once, since every account would say it.
func TestSkydiveNextAccount(t *testing.T) {
	for _, c := range []struct {
		code int
		next bool
	}{{401, true}, {403, true}, {429, true}, {500, true}, {503, true}, {400, false}, {404, false}, {413, false}, {422, false}} {
		codexSignedIn(t, "spare@example.com")
		seen := skydiveUp(t, func(acct string) (int, string) {
			if acct == "acct-1" {
				return c.code, `{"detail":"no session for you"}`
			}
			return http.StatusCreated, skydiveSays
		})
		skydiveOn(t)
		w := skydiveSend("/realtime/sd", skydiveAsk, "")
		got := seen()
		var accts []string
		for _, s := range got {
			accts = append(accts, s.acct)
		}
		if c.next {
			if w.Code != http.StatusCreated || !slices.Equal(accts, []string{"acct-1", "acct-2"}) {
				t.Errorf("%d: %d after %v: %s", c.code, w.Code, accts, w.Body)
			}
			continue
		}
		if w.Code != c.code || !slices.Equal(accts, []string{"acct-1"}) || !strings.Contains(w.Body.String(), "no session for you") {
			t.Errorf("%d: %d after %v: %s", c.code, w.Code, accts, w.Body)
		}
	}
}

// Refused by every account, the last one's reason is told with those
// before it, and a 403 says what it may be about.
func TestSkydiveRefusedByAll(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	skydiveUp(t, func(acct string) (int, string) {
		return http.StatusForbidden, `{"detail":"Forbidden for ` + acct + `"}`
	})
	skydiveOn(t)
	w := skydiveSend("/realtime/sd", skydiveAsk, "")
	for _, want := range []string{"Forbidden for acct-2", "tried first", "Forbidden for acct-1", "plan or region"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("no %q in %s", want, w.Body)
		}
	}
	if w.Code != http.StatusForbidden || w.Header().Get(AccountHeader) != "" {
		t.Errorf("%d, account %q", w.Code, w.Header().Get(AccountHeader))
	}
}

// An account whose plan has Skydive is asked before the others.
func TestSkydivePlanFirst(t *testing.T) {
	codexSignedIn(t)
	claims := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	auth := func(email, acct, plan string) map[string]any {
		return map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
			"id_token":      claims(map[string]any{"email": email, "https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": plan}}),
			"access_token":  claims(map[string]any{"exp": time.Now().Add(time.Hour).Unix(), "who": acct}),
			"refresh_token": "r-" + acct, "account_id": acct}}
	}
	home, _ := os.UserHomeDir()
	os.WriteFile(filepath.Join(home, ".codex", "auth.json"), mustJSON(auth("me@example.com", "acct-1", "plus")), 0o600)
	var saved []map[string]any
	for i, plan := range []string{"team", "pro"} {
		user := plan + "@example.com"
		saved = append(saved, map[string]any{"agent": "codex", "user": user, "on": true, "seen": time.Now(), "plan": plan,
			"auth": auth(user, "acct-"+string(rune('2'+i)), plan)})
	}
	os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "logins.json"), mustJSON(saved), 0o600)
	provider.ForgetAccounts()
	seen := skydiveUp(t, func(string) (int, string) { return http.StatusForbidden, `{}` })
	skydiveOn(t)
	skydiveSend("/realtime/sd", skydiveAsk, "")
	var accts []string
	for _, s := range seen() {
		accts = append(accts, s.acct)
	}
	if !slices.Equal(accts, []string{"acct-3", "acct-2", "acct-1"}) {
		t.Errorf("asked %v, want Pro's, the workspace's, then Plus's", accts)
	}
}

// skydiveAccts are the accounts asked, in order.
func skydiveAccts(seen []skydiveSeen) (accts []string) {
	for _, s := range seen {
		accts = append(accts, s.acct)
	}
	return accts
}

// skydiveRests has the ChatGPT account user sit out the next hour.
func skydiveRests(user string) {
	key := "codex@" + user
	restingUntil.Lock()
	defer restingUntil.Unlock()
	restingUntil.m[key] = time.Now().Add(time.Hour)
	restingUntil.note[key] = Rest{Why: failQuota, Status: http.StatusTooManyRequests, Key: key}
}

// The account an offer names is the only one asked, whatever ChatGPT says,
// one Codex passes over too. One that can't be used now is a refusal, not
// a session on another's allowance.
func TestSkydiveOnTheAccountNamed(t *testing.T) {
	codexSignedIn(t, "two@example.com", "three@example.com")
	code := http.StatusCreated
	seen := skydiveUp(t, func(string) (int, string) { return code, skydiveSays })
	skydiveOn(t)
	id := func(user string) string { return "codex/" + provider.LoginID("codex", user) }
	if err := provider.SetLoginOn("codex", "three@example.com", false); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ named, acct string }{
		{id("two@example.com"), "acct-2"}, {id("me@example.com"), "acct-1"}, {"two@example.com", "acct-2"}, {id("three@example.com"), "acct-3"},
	} {
		before := len(seen())
		w := skydiveSendOn(c.named, "/realtime/sd", skydiveAsk, "")
		if got := skydiveAccts(seen()[before:]); w.Code != http.StatusCreated || !slices.Equal(got, []string{c.acct}) {
			t.Errorf("%s: %d, asked %v, want %s: %s", c.named, w.Code, got, c.acct, w.Body)
		}
		if strings.HasPrefix(c.named, "codex/") && w.Header().Get(AccountHeader) != c.named {
			t.Errorf("%s: told it is on %q", c.named, w.Header().Get(AccountHeader))
		}
	}
	for _, s := range seen() {
		if s.header.Get(AccountHeader) != "" {
			t.Error("ChatGPT was sent the name of the account")
		}
	}
	for _, code = range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusInternalServerError} {
		before := len(seen())
		w := skydiveSendOn(id("two@example.com"), "/realtime/sd", skydiveAsk, "")
		if got := skydiveAccts(seen()[before:]); w.Code != code || !slices.Equal(got, []string{"acct-2"}) {
			t.Errorf("ChatGPT said %d: %d, asked %v", code, w.Code, got)
		}
	}
	code = http.StatusCreated
	before := len(seen())
	skydiveRests("two@example.com")
	for named, want := range map[string]int{"codex/gone": http.StatusNotFound, id("two@example.com"): http.StatusTooManyRequests} {
		w := skydiveSendOn(named, "/realtime/sd", skydiveAsk, "")
		// "X-Magpie-Account:" is how Skydive's window knows this no
		if w.Code != want || !strings.Contains(w.Body.String(), AccountHeader+": ") {
			t.Errorf("%s: %d %s, want %d", named, w.Code, w.Body, want)
		}
	}
	if got := skydiveAccts(seen()[before:]); len(got) != 0 {
		t.Errorf("asked %v in its place", got)
	}
}

// A key held to some accounts names one of those, and none of the others:
// not one it may not use, nor one Codex passes over.
func TestSkydiveKeyNamesItsOwnAccounts(t *testing.T) {
	codexSignedIn(t, "two@example.com", "three@example.com")
	seen := skydiveUp(t, nil)
	skydiveOn(t)
	id := func(user string) string { return "codex/" + provider.LoginID("codex", user) }
	keys, secrets := newCaller(t, "Held")
	if _, err := access.Update("accounts-key", access.Change{Key: keys[0].ID, Accounts: []string{id("two@example.com"), id("three@example.com")}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetLoginOn("codex", "three@example.com", false); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		named string
		code  int
	}{{"", http.StatusCreated}, {id("two@example.com"), http.StatusCreated}, {id("me@example.com"), 0}, {id("three@example.com"), 0}} {
		w := skydiveSendOn(c.named, "/realtime/sd", skydiveAsk, secrets[0])
		if c.code != 0 && w.Code != c.code || c.code == 0 && (w.Code < 400 || strings.Contains(w.Body.String(), "me@example.com")) {
			t.Errorf("%q: %d %s", c.named, w.Code, w.Body)
		}
	}
	if got := skydiveAccts(seen()); !slices.Equal(got, []string{"acct-2", "acct-2"}) {
		t.Errorf("asked %v, want its own account twice", got)
	}
}

// A gateway key opens a session only when it holds nothing magpie can't
// hold a session to, and isn't told the account.
func TestSkydiveKeys(t *testing.T) {
	codexSignedIn(t)
	seen := skydiveUp(t, nil)
	skydiveOn(t)
	keys, secrets := newCaller(t, "Open", "Spends", "Masked", "Models")
	set := func(action string, c access.Change) {
		t.Helper()
		if _, err := access.Update(action, c); err != nil {
			t.Fatal(err)
		}
	}
	set("limit-key", access.Change{Key: keys[1].ID, Limit: &access.Limit{Tokens: 1 << 40, Period: "day"}})
	set("redact-key", access.Change{Key: keys[2].ID, Redact: access.RedactOn})
	set("models-key", access.Change{Key: keys[3].ID, Models: []string{"codex/gpt-5.5"}})
	if w := skydiveSend("/realtime/sd", skydiveAsk, secrets[0]); w.Code != http.StatusCreated || w.Header().Get(AccountHeader) != "" {
		t.Errorf("an open key: %d, account %q: %s", w.Code, w.Header().Get(AccountHeader), w.Body)
	}
	if a := seen()[0].header.Get("Authorization"); strings.Contains(a, secrets[0]) {
		t.Error("the caller's key reached ChatGPT")
	}
	for i, want := range map[int]string{1: "can't count", 2: "can't mask", 3: "may not use"} {
		if w := skydiveSend("/realtime/sd", skydiveAsk, secrets[i]); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), want) {
			t.Errorf("key %d: %d %s, want %q", i, w.Code, w.Body, want)
		}
	}
	if n := len(seen()); n != 1 {
		t.Errorf("ChatGPT was asked %d times, once by a key that may", n)
	}
}

// A key held to some models names no other one in its offer; what else is
// in the offer goes as it came, and so does an open key's whole offer.
func TestSkydiveHeldKeyNamesNoOtherModel(t *testing.T) {
	codexSignedIn(t)
	seen := skydiveUp(t, nil)
	skydiveOn(t)
	keys, secrets := newCaller(t, "Open", "Held")
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{"codex/sd-fast"}}); err != nil {
		t.Fatal(err)
	}
	const (
		more = `{"session":{"type":"skydive","model":"sd-fast","helper":{"model":"gpt-5.5","n":1},"fallbacks":["sd-ultrafast"]},"transport":{"type":"webrtc","sdp":"v=0\r\n"}}`
		held = `{"session":{"type":"skydive","model":"sd-fast","helper":{"n":1}},"transport":{"type":"webrtc","sdp":"v=0\r\n"}}`
	)
	for i, c := range []struct{ secret, body, want string }{
		{secrets[0], more, more},
		{secrets[1], more, held},
		{secrets[1], skydiveAsk, skydiveAsk},
	} {
		if w := skydiveSend("/realtime/sd", c.body, c.secret); w.Code != http.StatusCreated {
			t.Fatalf("%d: %d %s", i, w.Code, w.Body)
		}
		if got := seen()[i].body; got != c.want {
			t.Errorf("%d: sent\n%s\nwant\n%s", i, got, c.want)
		}
	}
}

// A session's start is in the ledger, on the account that serves it.
func TestSkydiveInTheLedger(t *testing.T) {
	codexSignedIn(t)
	skydiveUp(t, nil)
	skydiveOn(t)
	start := time.Now().Add(-time.Minute)
	skydiveSend("/realtime/sd", skydiveAsk, "")
	rows := usage.Load(start)
	if len(rows) != 1 {
		t.Fatalf("%d rows", len(rows))
	}
	if r := rows[0]; r.Operation != "skydive" || r.Provider != "codex" || r.Model != "sd-fast" || r.Requested != "codex/sd-fast" || r.Status != http.StatusCreated || r.ProviderAccount == "" {
		t.Errorf("%+v", r)
	}
}
