package gateway

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// signedOutMember is a plugin's account in a group whose vendor refuses its
// sign-in with a 401 its plugin marks it signed out for.
func signedOutMember(t *testing.T, asked *atomic.Int32) {
	t.Helper()
	t.Cleanup(plugin.Settle)
	up := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		asked.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"type":"expired","message":"74410: Trae Global's sign-in has expired (Token invalid: refresh token is invalid.); sign in again"}}`)
	}))
	t.Cleanup(up.Close)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, err := filepath.Abs("../plugin/testdata/fake/index.js")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := provider.StartPluginSignIn("fakeco", 1, map[string]string{"where": "work", "team": "a"})
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.SubmitSignInCallback(st.ID, "good"); err != nil {
		t.Fatal(err)
	}
}

// vendorSays answers every request with status and an error saying said.
func vendorSays(asked *atomic.Int32, status int, said string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		asked.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"error":{"message":%q}}`, said)
	}
}

// A group's member that is signed out is asked last, when nothing else is
// left. Its 401 isn't what the agent is told when the others were only out
// of an allowance or down for a moment: dsh took it for its own key's
// ("API key invalid") and stopped (cxzlw on Discord, a DeepSeek group with
// a Trae Global sign-in that had expired in it).
func TestSignedOutLastIsNotTold(t *testing.T) {
	bun := testenv.Bun(t)
	for _, c := range []struct {
		name   string
		status int
		said   string
	}{
		{"quota", 429, "usage limit reached: your plan's allowance is used up"},
		{"rate", 429, "too many requests, slow down"},
		{"down", 503, "upstream unavailable"},
		{"credit", 402, "insufficient balance"},
	} {
		for _, order := range [][]string{{"fakeco/fake-1", "other/m"}, {"other/m", "fakeco/fake-1"}} {
			for _, aff := range []string{"", provider.AffinityStrict} {
				t.Run(c.name+"/"+strings.Split(order[0], "/")[0]+"-first/"+aff, func(t *testing.T) {
					fresh(t)
					t.Setenv("MAGPIE_BUN", bun)
					var gone, other atomic.Int32
					signedOutMember(t, &gone)
					serveOn(t, "other", "sk-other", []string{"m"}, vendorSays(&other, c.status, c.said))
					if err := provider.SaveGroup(provider.Group{Name: "G", Members: order, Affinity: aff, Routing: provider.Ordered}); err != nil {
						t.Fatal(err)
					}
					s := New()
					// the first finds the member signed out, the next ones
					// know it is
					for n := range 3 {
						code, body := postAs(t, s, "", fmt.Sprintf(`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"q %d"}]}`, n))
						if code != c.status || !strings.Contains(body, c.said) || strings.Contains(body, "sign in again") {
							t.Errorf("request %d told %d %.200s, want the other member's %d", n, code, body, c.status)
						}
					}
					if gone.Load() == 0 || other.Load() == 0 {
						t.Fatalf("asked the signed-out one %d times, the other %d, want both", gone.Load(), other.Load())
					}
					rs := s.Trace(context.Background(), 0, 0).Routes
					r := slices.MaxFunc(rs, func(a, b Route) int { return cmp.Compare(a.Seq, b.Seq) })
					last := r.Tries[len(r.Tries)-1]
					if c.status != 503 && c.name != "rate" { // (those are asked again, last)
						if !strings.Contains(last.Error, "sign in again") || last.Fail != failAuth || !last.Earlier {
							t.Errorf("the last try is %s, fail %q, earlier %v, want the signed-out one's, told as the earlier one's", last.Error, last.Fail, last.Earlier)
						}
						if r.Fail != c.name {
							t.Errorf("the route's failure is %q, want what the agent was told", r.Fail)
						}
					} else if last.Fail == failAuth {
						t.Errorf("the last try is the signed-out one's, want the busy one asked again")
					}
				})
			}
		}
	}
}

// With no other that could have answered, the sign-in is what to mend: the
// member's own words go to the agent as they came.
func TestSignedOutAloneIsTold(t *testing.T) {
	bun := testenv.Bun(t)
	fresh(t)
	t.Setenv("MAGPIE_BUN", bun)
	var gone atomic.Int32
	signedOutMember(t, &gone)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"fakeco/fake-1"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	code, body := postAs(t, New(), "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"q"}]}`)
	if code != 401 || !strings.Contains(body, "sign in again") {
		t.Errorf("told %d %.200s, want the member's own 401", code, body)
	}
}

// A plain provider's refused key is told no more than a sign-in is, first
// or last: an agent reads any 401 as its own key's.
func TestRefusedKeyIsNotToldForAnother(t *testing.T) {
	for _, order := range [][]string{{"dead/m", "other/m"}, {"other/m", "dead/m"}} {
		t.Run(strings.Split(order[0], "/")[0]+"-first", func(t *testing.T) {
			fresh(t)
			var dead, other atomic.Int32
			serveOn(t, "dead", "sk-dead", []string{"m"}, vendorSays(&dead, 401, "Incorrect API key provided"))
			serveOn(t, "other", "sk-other", []string{"m"}, vendorSays(&other, 429, "usage limit reached: your plan's allowance is used up"))
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: order, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			code, body := postAs(t, New(), "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"q"}]}`)
			if code != 429 || !strings.Contains(body, "allowance is used up") {
				t.Errorf("told %d %.200s, want the other's 429", code, body)
			}
			if dead.Load() == 0 || other.Load() == 0 {
				t.Fatalf("asked %d and %d times, want both", dead.Load(), other.Load())
			}
		})
	}
}

// One the plan left out at its usage cap, or that serves no more
// conversations, isn't asked before the signed-out one: the agent is told
// that cap, which it can wait out, and not the 401.
func TestSignedOutLastTellsTheOthersCap(t *testing.T) {
	bun := testenv.Bun(t)
	setup := func(t *testing.T, change func(*provider.Provider)) (*Server, *atomic.Int32) {
		fresh(t)
		t.Setenv("MAGPIE_BUN", bun)
		var gone atomic.Int32
		signedOutMember(t, &gone)
		serveOn(t, "other", "sk-other", []string{"m"}, http.HandlerFunc(streamed))
		p, err := provider.Find("other")
		if err != nil {
			t.Fatal(err)
		}
		change(p)
		if err := provider.Save(*p); err != nil {
			t.Fatal(err)
		}
		if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"other/m", "fakeco/fake-1"}, Routing: provider.Ordered}); err != nil {
			t.Fatal(err)
		}
		return New(), &gone
	}
	const ask = `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"q"}]}`
	t.Run("usage", func(t *testing.T) {
		now := time.Now()
		keyWindows(t, map[string]provider.Allowance{"sk-other": {{Name: "5 hours", Used: 99, Resets: now.Add(2 * time.Hour), Span: 5 * time.Hour}}})
		s, gone := setup(t, func(p *provider.Provider) { p.AccountCaps = map[string]int{provider.KeyID("sk-other"): 90} })
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(ask)))
		code, body := rec.Code, rec.Body.String()
		if wait, _ := strconv.Atoi(rec.Header().Get("Retry-After")); wait < 7000 || wait > 7200 {
			t.Errorf("Retry-After %q, want until the other's window renews", rec.Header().Get("Retry-After"))
		}
		if code != 429 || !strings.Contains(body, "90%") || strings.Contains(body, "sign in again") {
			t.Errorf("told %d %.300s, want the other's cap", code, body)
		}
		if gone.Load() == 0 {
			t.Error("the signed-out one wasn't asked, though nothing else was left")
		}
	})
	t.Run("sessions", func(t *testing.T) {
		s, gone := setup(t, func(p *provider.Provider) { p.MaxSessions = 1 })
		if code, body := postAs(t, s, "first", ask); code != 200 {
			t.Fatalf("the first conversation: %d %.200s", code, body)
		}
		code, body := postAs(t, s, "second", ask)
		if code != 429 || !strings.Contains(body, "conversations already") {
			t.Errorf("told %d %.300s, want the other's limit of conversations", code, body)
		}
		if gone.Load() == 0 {
			t.Error("the signed-out one wasn't asked, though nothing else was left")
		}
	})
}

// Busy for as many asks as it gets and refused at the last of them, its 401
// is still held back, for what the other said or the cap it is left out at,
// in a group set not to wait too.
func TestRefusedKeyAfterBusyIsNotTold(t *testing.T) {
	for _, capped := range []bool{false, true} {
		t.Run(fmt.Sprintf("capped=%v", capped), func(t *testing.T) {
			if capped {
				keyWindows(t, map[string]provider.Allowance{"sk-other": {{Name: "5 hours", Used: 99, Resets: time.Now().Add(2 * time.Hour), Span: 5 * time.Hour}}})
			}
			fresh(t)
			var dead, other atomic.Int32
			busy, refused := vendorSays(&dead, 429, "too many requests, slow down"), vendorSays(&dead, 401, "Incorrect API key provided")
			serveOn(t, "dead", "sk-dead", []string{"m"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if int(dead.Load()) < rateRetries {
					busy(w, r)
				} else {
					refused(w, r)
				}
			}))
			serveOn(t, "other", "sk-other", []string{"m"}, vendorSays(&other, 429, "usage limit reached: your plan's allowance is used up"))
			if capped {
				p, err := provider.Find("other")
				if err != nil {
					t.Fatal(err)
				}
				p.AccountCaps = map[string]int{provider.KeyID("sk-other"): 90}
				if err := provider.Save(*p); err != nil {
					t.Fatal(err)
				}
			}
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"other/m", "dead/m"}, Routing: provider.Ordered, Patience: -1}); err != nil {
				t.Fatal(err)
			}
			code, body := postAs(t, New(), "", `{"model":"group/g","messages":[{"role":"user","content":"q"}]}`)
			if code != 429 || strings.Contains(body, "Incorrect API key") {
				t.Errorf("told %d %.200s, want the other's 429", code, body)
			}
			if n := int(dead.Load()); n != 1+rateRetries {
				t.Errorf("the refused one was asked %d times, want %d", n, 1+rateRetries)
			}
		})
	}
}
