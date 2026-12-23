package provider

// An account signed in to again, or removed, while a refresh of its old
// sign-in is out: a sign-in doesn't wait for the refresh, so what the
// refresh gives back, new tokens or a refusal, is the old sign-in's alone
// and never goes over the new one. Every account here is made up and
// every token endpoint a fake; nothing reaches OpenAI, Kiro or Google.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// refreshHeld is a fake token endpoint for ChatGPT's two sign-ins. The
// first refresh asked of it runs during before it is answered, as one
// that takes a while to come back; refused, each is turned down for good.
type refreshHeld struct {
	mu      sync.Mutex
	sent    []string // the refresh tokens it was asked with
	during  func()
	refused bool
}

func (h *refreshHeld) asked() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return strings.Join(h.sent, ",")
}

func holdRefresh(t *testing.T, refused bool, during func()) *refreshHeld {
	t.Helper()
	h := &refreshHeld{during: during, refused: refused}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rt string
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			var body map[string]string
			json.NewDecoder(r.Body).Decode(&body)
			rt = body["refresh_token"]
		} else {
			rt = r.FormValue("refresh_token")
		}
		h.mu.Lock()
		h.sent = append(h.sent, rt)
		during := h.during
		h.during = nil
		h.mu.Unlock()
		if during != nil {
			during()
		}
		if h.refused {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"access_token":  fakeJWT(map[string]any{"exp": float64(time.Now().Add(time.Hour).Unix()), "of": rt}),
			"refresh_token": rt + "-2", "expires_in": 3600, "scope": siwcDirectScope})
	}))
	t.Cleanup(srv.Close)
	old := codexTokenURL
	codexTokenURL = srv.URL
	t.Cleanup(func() { codexTokenURL = old })
	t.Cleanup(SIWCForTest(srv.URL, srv.URL+"/v1"))
	return h
}

// refreshedAccount is a saved account whose access token is due for a
// refresh, and what a user can do to it meanwhile.
type refreshedAccount struct {
	name, agent, user string
	old               string // the refresh token it has
	save              func(t *testing.T)
	again             func(t *testing.T) // signs in to it again: againAccess, againRefresh
	remove            func() error
	renew             func() (tok string, err error)
	next              func() (tok string, err error) // a request later, the token not due
}

const againRefresh = "r-again"

// againAccess is the access token of the sign-in made meanwhile, the
// same in this magpie and in another.
var againAccess = fakeJWT(map[string]any{"exp": float64(4102444800), "of": "the new sign-in"})

func againCodex(user, workspace string) error {
	l, err := codexLogin(fakeJWT(map[string]any{"email": user, "https://api.openai.com/auth": map[string]any{
		"chatgpt_plan_type": "plus", "chatgpt_account_id": workspace}}), againAccess, againRefresh, workspace)
	if err != nil {
		return err
	}
	_, err = addLogin(l)
	return err
}

func refreshedAccounts() []refreshedAccount {
	codexRenew := func(user string, force bool) func() (string, error) {
		return func() (string, error) {
			tok, _, err := renewSavedLogin(context.Background(), "codex", user, force)
			return tok, err
		}
	}
	const api = "api@example.com"
	apiRenew := func() (string, error) {
		c, err := siwcFresh(context.Background(), api, false)
		return c.Access, err
	}
	return []refreshedAccount{{
		name: "a saved ChatGPT account", agent: "codex", user: "old@example.com", old: "r-old",
		save: func(t *testing.T) {
			savedCodexAccount(t, fakeJWT(map[string]any{"exp": float64(time.Now().Add(time.Minute).Unix()), "of": "the old sign-in"}))
		},
		again: func(t *testing.T) {
			if err := againCodex("old@example.com", "acct-old"); err != nil {
				t.Error(err)
			}
		},
		remove: func() error { return ForgetLogin("codex", "old@example.com") },
		renew:  codexRenew("old@example.com", true),
		next:   codexRenew("old@example.com", false),
	}, {
		name: "the account Pi uses", agent: "codex", user: "me@example.com", old: "r",
		save: func(t *testing.T) {
			piFakes(t)
			if err := SetPiLogin("me@example.com", true); err != nil {
				t.Fatal(err)
			}
			if l, _ := piSavedOf(t, "me@example.com"); !l.Pi {
				t.Fatal("Pi isn't on the account")
			}
		},
		again: func(t *testing.T) {
			if err := againCodex("me@example.com", "acct-1"); err != nil {
				t.Error(err)
			}
		},
		remove: func() error { return ForgetLogin("codex", "me@example.com") },
		renew:  codexRenew("me@example.com", true),
		next:   codexRenew("me@example.com", false),
	}, {
		name: "a ChatGPT API account", agent: ChatGPTAPIID, user: api, old: "r-api",
		save: func(t *testing.T) {
			signIn(t)
			auth, _ := json.Marshal(siwcCreds{ClientID: "c", HostID: "h", Email: api, Access: "at-old", Refresh: "r-api", Expires: time.Now().Add(time.Second)})
			if err := writeLogins([]savedLogin{{Agent: ChatGPTAPIID, User: api, Auth: auth}}); err != nil {
				t.Fatal(err)
			}
		},
		again: func(t *testing.T) {
			auth, _ := json.Marshal(siwcCreds{ClientID: "c", HostID: "h", Email: api, Access: againAccess, Refresh: againRefresh, Expires: time.Now().Add(time.Hour)})
			if err := addSideLogin(savedLogin{Agent: ChatGPTAPIID, User: api, Auth: auth}, "", func(savedLogin) {}); err != nil {
				t.Error(err)
			}
		},
		remove: func() error { return forgetSideLogin(ChatGPTAPIID, api, siwcSide(), func(savedLogin) {}) },
		renew:  apiRenew,
		next:   apiRenew,
	}}
}

// saved is the account's row: its refresh token, and what it says of a
// lapsed sign-in.
func (a refreshedAccount) saved(t *testing.T) (refresh, lapsed string, found bool) {
	t.Helper()
	ls, err := readLoginsFile()
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range ls {
		if l.Agent != a.agent || l.User != a.user {
			continue
		}
		if a.agent == ChatGPTAPIID {
			c, _ := siwcSaved(l)
			return c.Refresh, l.Lapsed, true
		}
		return savedRefreshToken(t, l), l.Lapsed, true
	}
	return "", "", false
}

// keepsTheNewSignIn renews a with h, during which it is signed in to
// again: the request goes with the new sign-in, as the next one does, the
// account has it and isn't said to be expired, and the old refresh token,
// spent, was sent once.
func (a refreshedAccount) keepsTheNewSignIn(t *testing.T, h *refreshHeld) {
	t.Helper()
	tok, err := a.renew()
	if err != nil || tok != againAccess {
		t.Errorf("the request goes with %q (%v), not the new sign-in", tok, err)
	}
	if rt, lapsed, _ := a.saved(t); rt != againRefresh || lapsed != "" {
		t.Errorf("the account has refresh token %q, lapsed %q: the new sign-in is lost", rt, lapsed)
	}
	forgetAccountCaches()
	for _, l := range Logins(a.agent) { // the list a page shows, read again
		if l.User == a.user && l.Lapsed != "" {
			t.Errorf("its row says %q", l.Lapsed)
		}
	}
	if tok, err := a.next(); err != nil || tok != againAccess {
		t.Errorf("the next request goes with %q (%v), not the new sign-in", tok, err)
	}
	if got := h.asked(); got != a.old {
		t.Errorf("refreshed with %s, want %s once", got, a.old)
	}
}

// Signed in to again while the refresh of its old sign-in is out, the
// account keeps the new sign-in, whatever comes back: tokens don't go over
// it and a refusal doesn't mark it expired.
func TestSignInDuringARefreshStays(t *testing.T) {
	for _, a := range refreshedAccounts() {
		for _, refused := range []bool{false, true} {
			name := a.name + ", refreshed"
			if refused {
				name = a.name + ", refused"
			}
			t.Run(name, func(t *testing.T) {
				a.save(t)
				h := holdRefresh(t, refused, func() { a.again(t) })
				a.keepsTheNewSignIn(t, h)
			})
		}
	}
}

// TestSignsInAgainForAnotherMagpie is the other magpie of
// TestSignInByAnotherMagpieDuringARefreshStays.
func TestSignsInAgainForAnotherMagpie(t *testing.T) {
	which := os.Getenv("MAGPIE_SIGNS_IN_AGAIN")
	if which == "" {
		t.Skip("run by TestSignInByAnotherMagpieDuringARefreshStays")
	}
	for _, a := range refreshedAccounts() {
		if a.name == which {
			a.again(t)
		}
	}
}

// The same with the new sign-in made by another magpie, as one run from a
// terminal beside the gateway: nothing in this process is told of it.
func TestSignInByAnotherMagpieDuringARefreshStays(t *testing.T) {
	for _, a := range refreshedAccounts() {
		for _, refused := range []bool{false, true} {
			name := a.name + ", refreshed"
			if refused {
				name = a.name + ", refused"
			}
			t.Run(name, func(t *testing.T) {
				a.save(t)
				h := holdRefresh(t, refused, func() {
					other := exec.Command(os.Args[0], "-test.run=^TestSignsInAgainForAnotherMagpie$", "-test.count=1")
					other.Env = append(os.Environ(), "MAGPIE_SIGNS_IN_AGAIN="+a.name)
					if out, err := other.CombinedOutput(); err != nil {
						t.Errorf("the other magpie: %v\n%s", err, out)
					}
				})
				a.keepsTheNewSignIn(t, h)
			})
		}
	}
}

// Removed while its refresh is out, the account stays removed, and the
// others beside it are as they were.
func TestRemovedDuringARefreshStaysRemoved(t *testing.T) {
	for _, a := range refreshedAccounts() {
		for _, refused := range []bool{false, true} {
			name := a.name + ", refreshed"
			if refused {
				name = a.name + ", refused"
			}
			t.Run(name, func(t *testing.T) {
				a.save(t)
				others := func() (us []string) {
					ls, err := readLoginsFile()
					if err != nil {
						t.Fatal(err)
					}
					for _, l := range ls {
						if l.Agent != a.agent || l.User != a.user {
							us = append(us, l.Agent+" "+l.User+" "+l.Lapsed)
						}
					}
					return us
				}
				before := others()
				h := holdRefresh(t, refused, func() {
					if err := a.remove(); err != nil {
						t.Errorf("removing it: %v", err)
					}
				})
				_, _ = a.renew()
				if rt, _, found := a.saved(t); found {
					t.Errorf("the account is back, with refresh token %q", rt)
				}
				if now := others(); !slices.Equal(now, before) {
					t.Errorf("the other accounts are %q, were %q", now, before)
				}
				if got := h.asked(); got != a.old {
					t.Errorf("refreshed with %s, want %s once", got, a.old)
				}
			})
		}
	}
}

// Two requests that find one account's token due refresh it once: its
// refresh token is spent by the first, and the second goes with what that
// one got.
func TestTwoRefreshesOfOneAccountAskOnce(t *testing.T) {
	for _, a := range refreshedAccounts() {
		t.Run(a.name, func(t *testing.T) {
			a.save(t)
			renew := a.renew
			if a.agent == "codex" { // both turned away with the token it has
				stale := a.access(t)
				renew = func() (string, error) {
					tok, _, err := renewSavedLoginFrom(context.Background(), "codex", a.user, stale)
					return tok, err
				}
			}
			type answer struct {
				tok string
				err error
			}
			second := make(chan answer, 1)
			h := holdRefresh(t, false, func() {
				go func() { tok, err := renew(); second <- answer{tok, err} }()
				time.Sleep(100 * time.Millisecond) // time for it to ask as well, were it let to
			})
			tok, err := renew()
			if err != nil {
				t.Fatal(err)
			}
			two := <-second
			if two.err != nil || two.tok != tok {
				t.Errorf("the second goes with %q (%v), the first with %q", two.tok, two.err, tok)
			}
			if rt, lapsed, _ := a.saved(t); rt != a.old+"-2" || lapsed != "" {
				t.Errorf("the account has refresh token %q, lapsed %q", rt, lapsed)
			}
			if got := h.asked(); got != a.old {
				t.Errorf("refreshed with %s, want %s once", got, a.old)
			}
		})
	}
}

// access is the access token the account is saved with.
func (a refreshedAccount) access(t *testing.T) string {
	t.Helper()
	for _, l := range readLogins() {
		if l.Agent == a.agent && l.User == a.user {
			var c codexAuth
			if err := json.Unmarshal(l.Auth, &c); err != nil {
				t.Fatal(err)
			}
			return c.Tokens.AccessToken
		}
	}
	t.Fatalf("no saved %s", a.user)
	return ""
}

// With no new sign-in a refusal still marks the account, whose row then
// offers Sign in again.
func TestRefusedRefreshStillMarksTheAccount(t *testing.T) {
	for _, a := range refreshedAccounts() {
		t.Run(a.name, func(t *testing.T) {
			a.save(t)
			holdRefresh(t, true, nil)
			if tok, err := a.renew(); err == nil {
				t.Fatalf("refused, and the request goes with %q", tok)
			}
			if rt, lapsed, _ := a.saved(t); rt != a.old || !strings.Contains(lapsed, "sign-in has expired") {
				t.Fatalf("the account has refresh token %q, lapsed %q", rt, lapsed)
			}
		})
	}
}

// An account kept by an access token alone, whose token ran out and was
// brought in again meanwhile, isn't marked for the one before.
func TestAccessOnlyLapseIsOfItsToken(t *testing.T) {
	savedCodexAccount(t, fakeJWT(map[string]any{"exp": float64(time.Now().Add(-time.Minute).Unix()), "of": "the old sign-in"}))
	var before codexAuth
	if err := json.Unmarshal(savedCodexLogin(t, "old@example.com").Auth, &before); err != nil {
		t.Fatal(err)
	}
	if err := againCodex("old@example.com", "acct-old"); err != nil {
		t.Fatal(err)
	}
	if tok, _, err := accessOnlyToken("old@example.com", "", before, "acct-old", false, ""); err == nil {
		t.Fatalf("a token that ran out is given: %q", tok)
	}
	if l := savedCodexLogin(t, "old@example.com"); l.Lapsed != "" {
		t.Fatalf("the token brought in since is said expired: %q", l.Lapsed)
	}
}

// Kiro signed in to again while magpie refreshes the sign-in kiro-cli's
// database, or the IDE's file, had: the new one stays there.
func TestKiroSignInDuringARefreshStays(t *testing.T) {
	social := func(access, refresh, expires string) map[string]any {
		return map[string]any{"access_token": access, "refresh_token": refresh, "expires_at": expires,
			"provider": "google", "profile_arn": "arn:aws:codewhisperer:us-east-1:1:profile/P"}
	}
	ide := func(access, refresh, expires string) map[string]any {
		return map[string]any{"accessToken": access, "refreshToken": refresh, "expiresAt": expires,
			"authMethod": "social", "provider": "Google", "profileArn": "arn:aws:codewhisperer:us-east-1:1:profile/P"}
	}
	const gone, far = "2020-01-01T00:00:00Z", "2099-01-01T00:00:00Z"
	for _, c := range []struct {
		name  string
		write func(t *testing.T, access, refresh, expires string)
		read  func(t *testing.T) (access, refresh any)
	}{
		{"kiro-cli", func(t *testing.T, access, refresh, expires string) {
			writeKiroCLI(t, map[string]any{"kirocli:social:token": social(access, refresh, expires)})
		}, func(t *testing.T) (any, any) {
			m := readKiroRow(t, "kirocli:social:token")
			return m["access_token"], m["refresh_token"]
		}},
		{"the IDE", func(t *testing.T, access, refresh, expires string) {
			writeFile(t, kiroIDEDir()+"/kiro-auth-token.json", ide(access, refresh, expires))
		}, func(t *testing.T) (any, any) {
			var m map[string]any
			readJSON(kiroIDEDir()+"/kiro-auth-token.json", &m)
			return m["accessToken"], m["refreshToken"]
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			kiroSandbox(t)
			c.write(t, "old", "rt", gone)
			var sent []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]string
				json.NewDecoder(r.Body).Decode(&body)
				sent = append(sent, body["refreshToken"])
				c.write(t, "again", "rt-again", far)
				w.Write([]byte(`{"accessToken":"new","refreshToken":"rt2","expiresIn":3600}`))
			}))
			defer srv.Close()
			was := kiroRefreshURL
			kiroRefreshURL = func(string) string { return srv.URL }
			defer func() { kiroRefreshURL = was }()

			if _, err := KiroAuthOf(context.Background(), "", "", false); err != nil {
				t.Fatal(err)
			}
			if access, refresh := c.read(t); access != "again" || refresh != "rt-again" {
				t.Fatalf("Kiro is signed in with %v, %v: the new sign-in is lost", access, refresh)
			}
			a, err := KiroAuthOf(context.Background(), "", "", false)
			if err != nil || a.Token != "again" {
				t.Fatalf("the next request goes with %q (%v)", a.Token, err)
			}
			if len(sent) != 1 || sent[0] != "rt" {
				t.Fatalf("refreshed with %v", sent)
			}
		})
	}
}

// An Antigravity CLI account signed in to again in its home while a switch
// to it renews the sign-in read before: the new one stays, agy stays on
// the account it had, and the switch says to be made again.
func TestAgySignInDuringASwitchStays(t *testing.T) {
	w := agyWorld(t, true)
	was := w.kr.value
	again := agyValue("b@x.com", "rb-again", "acc-again", time.Now().Add(time.Hour))
	google := googleTokenURL
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if err := os.WriteFile(agyTokenFile(w.bHome), []byte(again), 0o600); err != nil {
			t.Error(err)
		}
		rw.Write([]byte(`{"access_token":"fresh-b","expires_in":3599,"token_type":"Bearer"}`))
	}))
	defer srv.Close()
	googleTokenURL = srv.URL
	err := SwitchLogin(agyCLIID, "b@x.com")
	googleTokenURL = google
	if err == nil || !strings.Contains(err.Error(), "switch to it again") {
		t.Fatalf("the switch: %v", err)
	}
	if got, _ := agyFileSlots(w.bHome).Read(); got != again {
		t.Fatalf("b's home holds %s: the new sign-in is lost", got)
	}
	if w.kr.value != was {
		t.Fatalf("agy was given %s", w.kr.value)
	}
}
