package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// Anifalak on Discord: a group of two Remote Magpie providers, each
// pinned to one account on the same remote by its X-Magpie-Account
// header, set to Stays: Strict. Once the account a conversation is on is
// gone (switched off, deleted, taken out of the group, or its member
// pinned to another account), Strict routed the conversation anew, and
// the same session id went on with another account. Set to refuse
// (Group.NoReroute), the conversation is refused with a 400 that says to
// start a new one, which the group routes as usual.

// goneVendor answers each request "from <who>", who being the account a
// request pins by X-Magpie-Account, else its key, and keeps who it was
// asked by.
type goneVendor struct {
	srv   *httptest.Server
	mu    sync.Mutex
	tried []string
}

func newGoneVendor(t *testing.T) *goneVendor {
	v := &goneVendor{}
	v.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"object":"list","data":[{"id":"m","object":"model"}]}`)
			return
		}
		who := r.Header.Get(AccountHeader)
		if who == "" {
			who = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		}
		v.mu.Lock()
		v.tried = append(v.tried, who)
		v.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","content":"from `+who+`"}}]}`,
			`data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
			`data: [DONE]`))
	}))
	t.Cleanup(v.srv.Close)
	return v
}

// post sends a turn of the conversation session to group g, and says the
// status, the body and who the vendor was asked by.
func (v *goneVendor) post(t *testing.T, s *Server, session string) (int, string, string) {
	t.Helper()
	v.mu.Lock()
	v.tried = nil
	v.mu.Unlock()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi `+session+`"}]}`))
	req.Header.Set("x-session-id", session)
	s.Handler().ServeHTTP(rec, req)
	v.mu.Lock()
	defer v.mu.Unlock()
	return rec.Code, rec.Body.String(), strings.Join(v.tried, ",")
}

// remotePinned saves id, a Remote Magpie provider on v pinned to account.
func remotePinned(t *testing.T, v *goneVendor, id, account string) {
	t.Helper()
	if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id[:1]) + id[1:], Preset: provider.RemoteMagpiePreset, Key: "sk-office", Chat: v.srv.URL,
		Models: []string{"m"}, Headers: map[string]string{"X-Magpie-Account": account}}); err != nil {
		t.Fatal(err)
	}
}

func goneGroup(t *testing.T, refuse bool, members ...string) provider.Group {
	t.Helper()
	g := provider.Group{ID: "g", Name: "G", Members: members, Routing: provider.Ordered, Affinity: provider.AffinityStrict, NoReroute: refuse}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	for _, got := range provider.Groups() {
		if got.ID == "g" {
			if got.NoReroute != refuse {
				t.Fatalf("saved as %+v", got)
			}
			return got
		}
	}
	t.Fatal("group g not saved")
	return g
}

// isGone checks a strict conversation refused as its account is gone: a
// 400 nobody was asked for, its message saying so and naming who.
func isGone(t *testing.T, s *Server, what string, code int, body, tried string, names ...string) {
	t.Helper()
	if code != 400 || tried != "" || !strings.Contains(body, "Start a new conversation") || !strings.Contains(body, "Stays: Strict") || !strings.Contains(body, "invalid_request_error") {
		t.Fatalf("%s: %d %s tried %q, want a 400 refusal asking nobody", what, code, body, tried)
	}
	for _, n := range names {
		if !strings.Contains(body, n) {
			t.Fatalf("%s: the refusal doesn't name %q: %s", what, n, body)
		}
	}
	if why := lastWhy(t, s); why != "gone" {
		t.Fatalf("%s: traced as %q, want gone", what, why)
	}
}

// The member a conversation is on goes, each way it can: the conversation
// is refused, never sent to the other member, while a new conversation
// goes to the other member. Without the setting, Strict routes it anew,
// as it did.
func TestStrictGoneRefused(t *testing.T) {
	for _, c := range []struct {
		name string
		gone func(t *testing.T, g provider.Group)
	}{
		{"taken out of the group", func(t *testing.T, g provider.Group) {
			g.Members = []string{"office-b/m"}
			if err := provider.SaveGroup(g); err != nil {
				t.Fatal(err)
			}
		}},
		{"switched off in the group", func(t *testing.T, g provider.Group) {
			g.Off = []string{"office-a/m"}
			if err := provider.SaveGroup(g); err != nil {
				t.Fatal(err)
			}
		}},
		{"its provider switched off", func(t *testing.T, g provider.Group) {
			if err := provider.SetOff("office-a", true); err != nil {
				t.Fatal(err)
			}
		}},
		{"its provider deleted", func(t *testing.T, g provider.Group) {
			if err := provider.Delete("office-a"); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		for _, refuse := range []bool{true, false} {
			t.Run(c.name+map[bool]string{true: ", refused", false: ", routed anew"}[refuse], func(t *testing.T) {
				fresh(t)
				v := newGoneVendor(t)
				remotePinned(t, v, "office-a", "a@example.com")
				remotePinned(t, v, "office-b", "b@example.com")
				g := goneGroup(t, refuse, "office-a/m", "office-b/m")
				s := New()
				if code, body, tried := v.post(t, s, "s1"); code != 200 || !strings.Contains(body, "from a@example.com") || tried != "a@example.com" {
					t.Fatalf("first turn: %d %s tried %s", code, body, tried)
				}
				c.gone(t, g)
				code, body, tried := v.post(t, s, "s1")
				if !refuse {
					if code != 200 || tried != "b@example.com" {
						t.Fatalf("Strict alone routes it anew: %d %s tried %s", code, body, tried)
					}
					return
				}
				isGone(t, s, "its account gone", code, body, tried, "G")
				// asked again, it is refused again: the conversation is
				// not given to the other member by the refusal
				code, body, tried = v.post(t, s, "s1")
				isGone(t, s, "asked again", code, body, tried)
				if code, body, tried := v.post(t, s, "s2"); code != 200 || tried != "b@example.com" {
					t.Fatalf("a new conversation: %d %s tried %s", code, body, tried)
				}
			})
		}
	}
}

// A member pinned to another account since the conversation was answered
// is that account gone, under Strict, not the same member: the
// conversation went on with the new account, as the key it is sent with
// is the same. Kept across a restart, the pin read back from disk.
func TestStrictRepinnedMemberIsGone(t *testing.T) {
	for _, restart := range []bool{false, true} {
		t.Run(map[bool]string{false: "running", true: "after a restart"}[restart], func(t *testing.T) {
			fresh(t)
			v := newGoneVendor(t)
			remotePinned(t, v, "office-a", "a@example.com")
			remotePinned(t, v, "office-b", "b@example.com")
			goneGroup(t, true, "office-a/m", "office-b/m")
			s := New()
			if code, body, tried := v.post(t, s, "s1"); code != 200 || tried != "a@example.com" {
				t.Fatalf("first turn: %d %s tried %s", code, body, tried)
			}
			if code, body, tried := v.post(t, s, "s1"); code != 200 || tried != "a@example.com" || lastWhy(t, s) != "strict" {
				t.Fatalf("its second turn: %d %s tried %s (%s)", code, body, tried, lastWhy(t, s))
			}
			if restart {
				saveSticks()
				sticks.Lock()
				sticks.m, sticks.from, sticks.mod = map[string]stick{}, "", time.Time{}
				sticks.Unlock()
				s = New()
			}
			// the expired account replaced in the member's header
			remotePinned(t, v, "office-a", "c@example.com")
			code, body, tried := v.post(t, s, "s1")
			isGone(t, s, "re-pinned", code, body, tried, "X-Magpie-Account: a@example.com")
			if code, body, tried := v.post(t, s, "s2"); code != 200 || tried != "c@example.com" {
				t.Fatalf("a new conversation: %d %s tried %s", code, body, tried)
			}
		})
	}
}

// Strict without the setting: a re-pinned member is gone too, and the
// conversation routed anew, the trace saying so where it said "strict".
// A member's pin unchanged keeps it; a stick from before pins were kept
// is judged by its key alone.
func TestStrictRepinnedRoutedAnew(t *testing.T) {
	fresh(t)
	v := newGoneVendor(t)
	remotePinned(t, v, "office-a", "a@example.com")
	remotePinned(t, v, "office-b", "b@example.com")
	goneGroup(t, false, "office-b/m", "office-a/m")
	s := New()
	if code, body, tried := v.post(t, s, "s1"); code != 200 || tried != "b@example.com" {
		t.Fatalf("first turn: %d %s tried %s", code, body, tried)
	}
	remotePinned(t, v, "office-b", "c@example.com")
	if code, body, tried := v.post(t, s, "s1"); code != 200 || tried != "c@example.com" || lastWhy(t, s) != "gone" {
		t.Fatalf("re-pinned: %d %s tried %s (%s), want gone", code, body, tried, lastWhy(t, s))
	}
	// kept on c now, as a new answer
	if code, _, tried := v.post(t, s, "s1"); code != 200 || tried != "c@example.com" || lastWhy(t, s) != "strict" {
		t.Fatalf("on c: %d tried %s (%s)", code, tried, lastWhy(t, s))
	}
	// a stick with no pin, as one written before pins were kept
	sticks.Lock()
	for k, st := range sticks.m {
		st.pin = ""
		sticks.m[k] = st
	}
	sticks.Unlock()
	remotePinned(t, v, "office-b", "d@example.com")
	if code, _, tried := v.post(t, s, "s1"); code != 200 || tried != "d@example.com" || lastWhy(t, s) != "strict" {
		t.Fatalf("a stick from before pins: %d tried %s (%s)", code, tried, lastWhy(t, s))
	}
}

func TestPinOf(t *testing.T) {
	for _, c := range []struct {
		h    map[string]string
		want string
	}{
		{nil, ""},
		{map[string]string{"X-Magpie-Account": " a@example.com "}, "a@example.com"},
		{map[string]string{"x-magpie-account": "b"}, "b"},
		{map[string]string{"X-Other": "c"}, ""},
	} {
		if got := pinOf(provider.Provider{Headers: c.h}); got != c.want {
			t.Errorf("pinOf(%v) = %q, want %q", c.h, got, c.want)
		}
	}
}
