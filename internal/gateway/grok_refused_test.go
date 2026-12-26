package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// What xAI answers with a 403, as its users' reports have the bodies
// (CLIProxyAPI, sub2api, inspect_ai), but for xaiOdd's sentence, which is
// one magpie doesn't know, and xaiOut's, whose code alone is the
// reporter's (IAn2018cs on X).
const (
	xaiCant    = `{"code":"permission-denied","error":"I'm sorry, I can't help with that request."}`
	xaiGuide   = `{"code":"permission-denied","error":"Content violates usage guidelines. "}`
	xaiBio     = `{"code":"The caller does not have permission to execute the specified operation","error":"Content violates usage guidelines. Team: 1f0a, API key ID: 2b3c, Model: grok-4.7, Failed check: SAFETY_CHECK_TYPE_BIO"}`
	xaiOdd     = `{"code":"permission-denied","error":"This request is not permitted."}`
	xaiOut     = `{"code":"personal-team-blocked:suspended","error":"Your team is suspended."}`
	xaiAway    = `{"code":"permission-denied","error":"Access to the chat endpoint is denied. Please ensure you're using the correct credentials. If you believe this is a mistake, please log into console.x.ai and update the permissions, or contact support."}`
	xaiSpent   = `{"code":"personal-team-blocked:spending-limit","error":"You have run out of credits or need a Grok subscription. Add credits at https://grok.com/?_s=usage or upgrade at https://grok.com/supergrok. [WKE=personal-team-blocked:spending-limit]"}`
	xaiNothing = `{"code":"permission-denied","error":"You have either run out of available resources or do not have an active Grok subscription. Manage subscriptions at https://grok.com"}`
	xaiStale   = `{"code":"permission-denied","error":"The OAuth2 access token could not be validated. [WKE=unauthenticated:bad-credentials]"}`
)

const grokFound = `{"type":"response.completed","response":{"id":"r1","object":"response","status":"completed","model":"grok-4.7","output":[{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"Found by grok.","annotations":[]}]}],"usage":{"input_tokens":5,"output_tokens":3,"total_tokens":8}}}`

// grokFake is xAI behind the Grok plugin's wire: what it answers each
// account (its key) for a body, and who was asked.
type grokFake struct {
	mu    sync.Mutex
	pid   string
	names map[string]string             // each account's key → k1, k2, … in the order they are asked
	ids   map[string]string             // k1, k2, … → the account's name
	said  func(key, body string) string // an error body (a 403's, or after its status: "402 {…}"), a stream's events ("event: …"), or "" to answer
	asked []string
	other *scripted
}

func (f *grokFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	f.mu.Lock()
	if k := f.names[key]; k != "" {
		key = k
	}
	f.asked = append(f.asked, key)
	out := f.said(key, string(b))
	f.mu.Unlock()
	switch {
	case strings.HasPrefix(out, "event: "):
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, out)
	case out != "":
		status := http.StatusForbidden
		if n, rest, ok := strings.Cut(out, " "); ok && len(n) == 3 {
			if code, err := strconv.Atoi(n); err == nil {
				status, out = code, rest
			}
		}
		kind := "application/json"
		if strings.HasPrefix(out, "<") {
			kind = "text/html; charset=utf-8"
		}
		w.Header().Set("Content-Type", kind)
		w.WriteHeader(status)
		io.WriteString(w, out)
	default:
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: response.completed\ndata: "+grokFound+"\n\n")
	}
}

// says sets what the fake answers.
func (f *grokFake) says(said func(key, body string) string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.said = said
}

// since is who was asked since the last look.
func (f *grokFake) since() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := strings.Join(f.asked, " ")
	f.asked = nil
	return out
}

// again forgets what was refused and rests, for a test's next case on the
// same accounts.
func (f *grokFake) again() {
	noRests()
	xaiRefusals.Lock()
	xaiRefusals.convs, xaiRefusals.rows = map[string]*xaiConv{}, map[string]*xaiRow{}
	xaiRefusals.Unlock()
	f.since()
	f.other.n = 0
}

// grokGroup is the group G: a Grok subscription of so many accounts (k1,
// k2, …), served by a plugin as its own is, then, with other, another
// provider that answers.
func grokGroup(t *testing.T, accounts int, other bool) *grokFake {
	t.Helper()
	return pluginGroup(t, "grok", accounts, other)
}

// pluginGroup is grokGroup for the subscription another plugin serves.
func pluginGroup(t *testing.T, plug string, accounts int, other bool) *grokFake {
	t.Helper()
	t.Setenv("FAKE_GROK", "1")
	f := &grokFake{said: func(string, string) string { return xaiOdd }}
	f.pid = besideFake(t, plug, f)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// the first is kept as "api key", the rest after it by a random name,
	// and they are asked in the order of their names
	f.names, f.ids = map[string]string{"k1": "k1"}, map[string]string{"k1": "api key"}
	var more []string
	keys := map[string]string{}
	for i := 2; i <= accounts; i++ {
		key := fmt.Sprintf("more%d", i)
		saved, err := plugin.APIKey(ctx, plug, 0, nil, key, plugin.NewAccount)
		if err != nil {
			t.Fatal(err)
		}
		more, keys[saved.Account] = append(more, saved.Account), key
	}
	slices.Sort(more)
	for i, id := range more {
		k := fmt.Sprintf("k%d", i+2)
		_, slot, _ := strings.Cut(id, "#")
		f.names[keys[id]], f.ids[k] = k, "api key ("+slot+")"
	}
	plugin.WaitListed(ctx)
	f.other = &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
	members := []string{f.pid + "/grok-4.7"}
	if other {
		scriptedOn(t, "o", provider.Anthropic, f.other)
		members = append(members, "o/m")
	}
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: members, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	return f
}

// turns asks n turns of a conversation, each longer than the one before,
// and gives who of Grok's was asked on each and the last answer.
func (f *grokFake) turns(t *testing.T, s *Server, conv string, n int, want int) (asked []string, last string) {
	t.Helper()
	var said []string
	for i := range n {
		said = append(said, fmt.Sprintf("%s turn %d", conv, i))
		code, out := askConv(s, conv, said...)
		if code != want {
			t.Fatalf("%s turn %d: %d %s, want %d", conv, i, code, out, want)
		}
		asked, last = append(asked, f.since()), out
	}
	return asked, last
}

func wantAsked(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: Grok's accounts asked, turn by turn: %q, want %q", what, got, want)
	}
}

// grokRest is the rest of the Grok account k's, if any.
func grokRest(t *testing.T, f *grokFake, k string) (Rest, bool) {
	t.Helper()
	restingUntil.Lock()
	defer restingUntil.Unlock()
	id := f.pid + "@" + strings.ToLower(f.ids[k])
	until, ok := restingUntil.m[id]
	if !ok || !time.Now().Before(until) {
		return Rest{}, false
	}
	r := restingUntil.note[id]
	r.Until = until
	return r, true
}

// IAn2018cs on X (Grok plugin 0.2.18): a conversation xAI refused with a
// 403 was sent to it again on every turn, seconds apart, each handed on to
// another provider, until xAI suspended the account, and then went on
// being sent. Both of a subscription's accounts refusing it alike took
// back each other's rest; one account's own was lifted by whatever other
// conversation it answered.
func TestGrokRefusedConversationIsHeld(t *testing.T) {
	t.Run("two accounts", func(t *testing.T) {
		f := grokGroup(t, 2, true)
		s := New()
		got, _ := f.turns(t, s, "conv-1", 5, 200)
		wantAsked(t, "refused alike by both", got, "k1 k2", "", "", "", "")
		if r := lastRoute(s); !slices.ContainsFunc(r.Left, func(w Weighed) bool { return w.Refused }) {
			t.Errorf("the turn's route left out %+v, want Grok's accounts, refused", r.Left)
		}
		// the accounts themselves are fit to answer another conversation
		f.says(func(string, string) string { return "" })
		got, out := f.turns(t, s, "conv-2", 1, 200)
		if got[0] == "" || !strings.Contains(out, "Found by grok") {
			t.Errorf("another conversation asked %q and got %s, want Grok's answer", got[0], out)
		}
	})
	t.Run("one account, answering another conversation", func(t *testing.T) {
		f := grokGroup(t, 1, true)
		f.says(func(_, body string) string {
			if strings.Contains(body, "conv-1") {
				return xaiOdd
			}
			return ""
		})
		s := New()
		var got []string
		var said, fine []string
		for i := range 5 {
			said = append(said, fmt.Sprintf("conv-1 turn %d", i))
			if code, out := askConv(s, "conv-1", said...); code != 200 {
				t.Fatalf("turn %d: %d %s", i, code, out)
			}
			got = append(got, f.since())
			fine = append(fine, fmt.Sprintf("please %d", i))
			if code, out := askConv(s, "conv-2", fine...); code != 200 {
				t.Fatalf("the other conversation's turn %d: %d %s", i, code, out)
			}
			if i > 0 && f.since() != "k1" {
				t.Errorf("the other conversation's turn %d wasn't answered by Grok", i)
			}
			f.since()
			// what the other conversation's success did: ended the rest
			// the refusal took, as an answer under way through it does
			if r, ok := grokRest(t, f, "k1"); ok {
				clearRest(r.Key)
			}
		}
		wantAsked(t, "refused by the one account", got, "k1", "", "", "", "")
	})
}

// A suspended account is out until it is checked again, whatever else its
// words say ("suspended" is credit's most often, creditWords), and with
// Rests: Never, which is about limits. Two of them saying so alike don't
// take back each other's rest.
func TestGrokSuspendedAccountStaysOut(t *testing.T) {
	f := grokGroup(t, 2, true)
	set, err := provider.Find(f.pid)
	if err != nil {
		t.Fatal(err)
	}
	for _, never := range []bool{false, true} {
		t.Run(fmt.Sprintf("rests never %v", never), func(t *testing.T) {
			set.LimitRestOff = never
			if err := provider.Save(*set); err != nil {
				t.Fatal(err)
			}
			f.again()
			f.says(func(string, string) string { return xaiOut })
			s := New()
			got, _ := f.turns(t, s, "conv-1", 4, 200)
			wantAsked(t, "both suspended", got, "k1 k2", "", "", "")
			got, _ = f.turns(t, s, "conv-2", 2, 200)
			wantAsked(t, "both suspended, another conversation", got, "", "")
			for _, k := range []string{"k1", "k2"} {
				r, ok := grokRest(t, f, k)
				if !ok || r.Why != failRestricted || r.By != "disabled" || r.Vendor != "xAI" || time.Until(r.Until) < 29*24*time.Hour {
					t.Errorf("%s rests %v %+v, want out as disabled by xAI", k, ok, r)
				}
			}
			// checked again by the user, it is asked again
			r, _ := grokRest(t, f, "k1")
			New().Unrest(r.Key)
			f.says(func(string, string) string { return "" })
			got, _ = f.turns(t, s, "conv-3", 1, 200)
			wantAsked(t, "checked again", got, "k1")
		})
	}
	set.LimitRestOff = false
	if err := provider.Save(*set); err != nil {
		t.Fatal(err)
	}

	t.Run("kept over a restart", func(t *testing.T) {
		f.again()
		f.says(func(string, string) string { return xaiOut })
		f.turns(t, New(), "conv-1", 1, 200)
		saveRests()
		restingUntil.Lock()
		clear(restingUntil.m)
		clear(restingUntil.note)
		restingUntil.Unlock()
		restsLoaded.Lock()
		restsLoaded.from = map[string]bool{}
		restsLoaded.Unlock()
		loadRests()
		if r, ok := grokRest(t, f, "k1"); !ok || r.By != "disabled" || r.Vendor != "xAI" {
			t.Errorf("after a restart k1 rests %v %+v, want still disabled by xAI", ok, r)
		}
	})
}

// Kiro and AutoClaw say it of an account of theirs in their own words, each
// as its plugin passes them on. Kiro's "suspended" read as credit used up,
// asked again every half hour, and on every request with "Rests: Never";
// AutoClaw's ban read as any 403, which two accounts saying it alike took
// back.
func TestSuspendedByTheirOwnWords(t *testing.T) {
	for _, c := range []struct{ plug, vendor, body string }{
		{"kiro", "Kiro", `{"type":"error","error":{"type":"permission_error","message":"Your User ID (d-1234567890.00000000-0000-0000-0000-000000000000) temporarily is suspended. We detected unusual user activity and locked it as a security precaution. To restore your access, please contact our support team to verify your identity: https://support.aws.amazon.com/#/contacts/kiro (TEMPORARILY_SUSPENDED)"}}`},
		{"autoclaw", "AutoClaw", `{"error":{"message":"AutoClaw: The account has been banned","type":"permission_error","code":410004}}`},
	} {
		t.Run(c.plug, func(t *testing.T) {
			f := pluginGroup(t, c.plug, 2, true)
			set, err := provider.Find(f.pid)
			if err != nil {
				t.Fatal(err)
			}
			for _, never := range []bool{false, true} {
				set.LimitRestOff = never
				if err := provider.Save(*set); err != nil {
					t.Fatal(err)
				}
				f.again()
				f.says(func(string, string) string { return c.body })
				s := New()
				got, _ := f.turns(t, s, "conv-1", 4, 200)
				wantAsked(t, fmt.Sprintf("both suspended, rests never %v", never), got, "k1 k2", "", "", "")
				for _, k := range []string{"k1", "k2"} {
					if r, ok := grokRest(t, f, k); !ok || r.Why != failRestricted || r.By != "disabled" || r.Vendor != c.vendor {
						t.Errorf("%s rests %v %+v, want out as disabled by %s", k, ok, r, c.vendor)
					}
				}
				r, _ := grokRest(t, f, "k1")
				s.Unrest(r.Key)
				f.says(func(string, string) string { return "" })
				got, _ = f.turns(t, s, "conv-3", 1, 200)
				wantAsked(t, "checked again", got, "k1")
			}
		})
	}
}

// With nobody else to ask, the agent is told why without xAI asked again:
// the conversation refused, until when and what to do, or the account
// suspended.
func TestGrokRefusedAloneIsToldHere(t *testing.T) {
	f := grokGroup(t, 1, false)
	scriptedOn(t, "o", provider.Anthropic, f.other)
	s := New()
	model := "group/g"
	header := func(conv, turn string) (int, http.Header, string) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":`+quote(model)+`,"max_tokens":10,"stream":true,"messages":[{"role":"user","content":`+quote(turn)+`}]}`))
		req.Header.Set("x-claude-code-session-id", conv)
		s.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Header(), rec.Body.String()
	}
	for _, c := range []struct {
		body, reason, words string
	}{
		{xaiOdd, "(permission-denied)", "This request is not permitted."},
		{xaiCant, "(safety filter: permission-denied)", "I'm sorry, I can't help with that request."},
	} {
		f.again()
		f.says(func(string, string) string { return c.body })
		who := "to this xAI account again"
		if c.body == xaiCant {
			who = "to xAI again"
		}
		code, _, out := header("conv-1", "hello")
		if code != 400 || !strings.Contains(out, "xAI refused this conversation "+c.reason+" via") && c.body == xaiOdd ||
			!strings.Contains(out, c.words) || !strings.Contains(out, "This conversation isn't sent "+who+" before ") {
			t.Errorf("the refusal is told %d %s", code, out)
		}
		if strings.Contains(out, "safety filter") != (c.body == xaiCant) {
			t.Errorf("told of a safety filter it didn't name, or not of the one it did: %s", out)
		}
		f.since()
		code, h, out := header("conv-1", "hello again")
		if asked := f.since(); asked != "" {
			t.Errorf("the refused conversation went to %s again", asked)
		}
		if code != 400 || h.Get("Retry-After") == "" || !strings.Contains(out, c.words) ||
			!strings.Contains(out, "xAI refused this conversation "+c.reason+" via") ||
			!strings.Contains(out, "earlier, so this request wasn't sent") || !strings.Contains(out, "start a new conversation, use another provider's model, or press Try now in magpie's Providers page") {
			t.Errorf("held, it is told %d Retry-After %q %s", code, h.Get("Retry-After"), out)
		}
		if r := lastRoute(s); len(r.Tries) == 0 || r.Tries[len(r.Tries)-1].Status != 400 {
			t.Errorf("the held turn's tries: %+v", r.Tries)
		}
		// each way out it names works: another provider's model answers
		// the same conversation, a new conversation is asked, and so is
		// this one after Try now
		model = "o/m"
		if code, _, out := header("conv-1", "hello again"); code != 200 || f.since() != "" {
			t.Errorf("another provider's model told the held conversation %d %s", code, out)
		}
		model = "group/g"
		if code, _, out := header("conv-1", "hello again"); code != 400 || f.since() != "" {
			t.Errorf("back on Grok's it is told %d %s, want it held still", code, out)
		}
		f.says(func(string, string) string { return "" })
		if code, _, out := header("conv-2", "hello"); code != 200 || f.since() != "k1" {
			t.Errorf("a new conversation is told %d %s", code, out)
		}
		s.Unrest(f.pid + "@" + f.ids["k1"])
		if code, _, out := header("conv-1", "hello again"); code != 200 || f.since() != "k1" {
			t.Errorf("after Try now it is told %d %s", code, out)
		}
	}

	f.again()
	f.says(func(string, string) string { return xaiOut })
	header("conv-1", "hello")
	f.since()
	code, _, out := header("conv-2", "hello")
	if asked := f.since(); asked != "" || code != 403 || !strings.Contains(out, "xAI has suspended this account") || strings.Contains(out, "conversation") {
		t.Errorf("a suspended account left alone asked %q and told %d %s", asked, code, out)
	}
}

// A sentence magpie doesn't know may be about the account: one more of
// xAI's is asked, and what it says tells which.
func TestGrokUnknownRefusalAsksOneMore(t *testing.T) {
	f := grokGroup(t, 3, true)
	s := New()

	// answered by another: the account's, which rests; the conversation
	// stays with xAI
	f.says(func(key, _ string) string {
		if key == "k1" {
			return xaiOdd
		}
		return ""
	})
	got, out := f.turns(t, s, "conv-1", 2, 200)
	if got[0] != "k1 k2" || !strings.Contains(out, "Found by grok") || strings.Contains(got[1], "k1") || got[1] == "" {
		t.Errorf("answered by another account: asked %q, last %s", got, out)
	}
	if r, ok := grokRest(t, f, "k1"); !ok || r.By != byTurnedAway || r.Vendor != "xAI" || r.Status != 403 || time.Until(r.Until) < 14*time.Minute || time.Until(r.Until) > 15*time.Minute {
		t.Errorf("k1 rests %v %+v, want turned away for 15 min", ok, r)
	}

	// refused alike by the second: the conversation's, and no third is
	// asked
	f.again()
	f.says(func(string, string) string { return xaiOdd })
	got, _ = f.turns(t, s, "conv-2", 3, 200)
	wantAsked(t, "refused alike by two", got, "k1 k2", "", "")

	// a sentence about the content asks no other of xAI's
	for i, body := range []string{xaiCant, xaiGuide, xaiBio} {
		f.again()
		f.says(func(string, string) string { return body })
		got, _ = f.turns(t, s, fmt.Sprintf("conv-c%d", i), 3, 200)
		wantAsked(t, body, got, "k1", "", "")
	}

	// denied the chat endpoint, the account rests, and its mates are asked
	// for the same conversation
	f.again()
	f.says(func(key, _ string) string {
		if key == "k1" {
			return xaiAway
		}
		return ""
	})
	got, _ = f.turns(t, s, "conv-3", 2, 200)
	if got[0] != "k1 k2" || got[1] == "" || strings.Contains(got[1], "k1") {
		t.Errorf("k1 denied its chat endpoint: asked %q", got)
	}
	if r, ok := grokRest(t, f, "k1"); !ok || r.By != byTurnedAway || r.Why != failRestricted || time.Until(r.Until) < 14*time.Minute || time.Until(r.Until) > 15*time.Minute {
		t.Errorf("k1 rests %v %+v, want turned away for 15 min", ok, r)
	}

	// two denied alike both stay out: neither takes back the other's rest
	f.again()
	f.says(func(string, string) string { return xaiAway })
	got, _ = f.turns(t, s, "conv-4", 3, 200)
	wantAsked(t, "all denied the chat endpoint", got, "k1 k2 k3", "", "")
}

// An account or key that refused a conversation still held from it is given
// by its rest key, for its row in the GUI: none before, none once Try now
// lifted it, and none for one that never refused.
func TestGrokHeldConversationsAreShown(t *testing.T) {
	f := grokGroup(t, 2, true)
	s := New()
	key := func(k string) string { return f.pid + "@" + f.ids[k] }
	if got := ConversationHoldsUnder(f.pid + "@"); len(got) != 0 {
		t.Fatalf("before any refusal: %+v", got)
	}

	f.says(func(string, string) string { return xaiCant })
	f.turns(t, s, "conv-1", 2, 200)
	got := ConversationHoldsUnder(f.pid + "@")
	if len(got) != 1 {
		t.Fatalf("refused by k1 alone: %+v", got)
	}
	if r := got[0]; r.Key != key("k1") || r.By != "conversation" || r.Conversations != 1 || r.Vendor != "xAI" || r.Status != 403 || r.Why == "" || r.Error != "I'm sorry, I can't help with that request." || time.Until(r.Until) < 29*time.Minute || time.Until(r.Until) > 30*time.Minute {
		t.Errorf("k1's: %+v", r)
	}
	if _, ok := grokRest(t, f, "k1"); ok {
		t.Error("k1 rests too")
	}
	if r, ok := ConversationHoldOf(key("k1")); !ok || !reflect.DeepEqual(r, got[0]) {
		t.Errorf("k1 by its key: %v %+v", ok, r)
	}
	if r, ok := ConversationHoldOf(key("k2")); ok {
		t.Errorf("k2 refused nothing: %+v", r)
	}
	// a key's own prefix is no match for another's
	if r, ok := ConversationHoldOf(strings.TrimSuffix(key("k1"), "y")); ok {
		t.Errorf("half a key: %+v", r)
	}

	// of two, the one that ends first says till when
	f.turns(t, s, "conv-2", 1, 200)
	if again := ConversationHoldsUnder(f.pid + "@"); len(again) != 1 || again[0].Conversations != 2 || !again[0].Until.Equal(got[0].Until) {
		t.Errorf("a second conversation: %+v, want two until %s", again, got[0].Until)
	}

	s.Unrest(key("k1"))
	if got := ConversationHoldsUnder(f.pid + "@"); len(got) != 0 {
		t.Errorf("after Try now: %+v", got)
	}
	f.since()
	f.turns(t, s, "conv-1", 1, 200)
	if got := ConversationHoldsUnder(f.pid + "@"); len(got) != 1 {
		t.Errorf("asked and refused again: %+v", got)
	}
}

// Three refusals in a row, of different conversations, rest the account.
func TestGrokRefusedInARowRests(t *testing.T) {
	f := grokGroup(t, 1, true)
	s := New()
	var got []string
	for i := range 5 {
		one, _ := f.turns(t, s, fmt.Sprintf("conv-%d", i), 1, 200)
		got = append(got, one[0])
	}
	wantAsked(t, "five conversations refused", got, "k1", "k1", "k1", "", "")
	r, ok := grokRest(t, f, "k1")
	if !ok || r.By != byTurnedAway || r.Failures != 3 {
		t.Fatalf("k1 rests %v %+v, want after 3 in a row", ok, r)
	}
	// lifted by hand, its count and the conversations it refused go
	New().Unrest(r.Key)
	f.says(func(string, string) string { return "" })
	one, out := f.turns(t, s, "conv-0", 1, 200)
	if one[0] != "k1" || !strings.Contains(out, "Found by grok") {
		t.Errorf("after Try now the refused conversation asked %q: %s", one[0], out)
	}
}

// xAI's error said in its stream, before any of the reply or part way
// through it, is read as its status' is.
func TestGrokRefusedInItsStream(t *testing.T) {
	f := grokGroup(t, 1, true)
	event := func(name string, v any) string {
		b, _ := json.Marshal(v)
		return "event: " + name + "\ndata: " + string(b) + "\n\n"
	}
	split := func(body string) (code, msg string) {
		var v struct{ Code, Error string }
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatal(err)
		}
		return v.Code, v.Error
	}
	failed := func(body string) string {
		code, msg := split(body)
		return event("response.failed", map[string]any{"type": "response.failed", "response": map[string]any{"id": "r1", "status": "failed", "error": map[string]string{"code": code, "message": msg}}})
	}
	bare := func(body string) string {
		code, msg := split(body)
		return event("error", map[string]string{"type": "error", "code": code, "message": msg})
	}
	begun := event("response.created", map[string]any{"type": "response.created", "response": map[string]any{"id": "r1", "status": "in_progress"}}) +
		event("response.output_text.delta", map[string]any{"type": "response.output_text.delta", "item_id": "msg_1", "output_index": 0, "content_index": 0, "delta": "Well, "})
	s := New()
	n := 0
	for _, c := range []struct {
		what, events string
		held         bool // the conversation, else the account rests
	}{
		{"failed, unknown", failed(xaiOdd), true},
		{"failed, content", failed(xaiCant), true},
		{"error event, unknown", bare(xaiOdd), true},
		{"error event, content", bare(xaiGuide), true},
		{"suspended", failed(xaiOut), false},
		{"denied", bare(xaiAway), false},
		{"part way, content", begun + failed(xaiCant), true},
		{"part way, unknown", begun + failed(xaiOdd), true},
		{"part way, suspended", begun + failed(xaiOut), false},
	} {
		for _, how := range []struct{ path, body string }{
			{"/v1/messages", `{"model":"group/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":%s}]}`},
			{"/v1/messages", `{"model":"group/g","max_tokens":10,"stream":false,"messages":[{"role":"user","content":%s}]}`},
			{"/v1/responses", `{"model":"group/g","stream":true,"input":%s}`},
			{"/v1/responses", `{"model":"group/g","stream":false,"input":%s}`},
		} {
			t.Run(fmt.Sprintf("%s %s %v", c.what, how.path, strings.Contains(how.body, `"stream":true`)), func(t *testing.T) {
				f.again()
				f.says(func(string, string) string { return c.events })
				n++
				conv := fmt.Sprintf("conv-s%d", n)
				ask := func(text string) {
					rec := httptest.NewRecorder()
					req := httptest.NewRequest("POST", how.path, strings.NewReader(fmt.Sprintf(how.body, quote(text))))
					req.Header.Set("x-claude-code-session-id", conv)
					s.Handler().ServeHTTP(rec, req)
				}
				ask("one")
				if got := f.since(); got != "k1" {
					t.Fatalf("the first turn asked %q", got)
				}
				r, rests := grokRest(t, f, "k1")
				if held := refusedByXAI("refused|"+conv, time.Now()); held != c.held || rests == c.held {
					t.Errorf("the conversation held %v, the account resting %v %+v; want held %v", held, rests, r, c.held)
				}
				ask("two")
				if got := f.since(); got != "" {
					t.Errorf("the next turn asked %q", got)
				}
			})
		}
	}
}

// xAI's refusals, told apart: what is about the conversation, and what
// stays as it was read.
func TestXAIRefusalTellsApart(t *testing.T) {
	f := grokGroup(t, 1, false)
	grok, err := provider.Find(f.pid)
	if err != nil {
		t.Fatal(err)
	}
	key := provider.Provider{ID: "xai", Name: "xAI", Key: "k", Chat: "https://api.x.ai/v1"}
	relay := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "https://relay.example.com/v1"}
	remote := provider.Provider{ID: "remote", Name: "Office", Key: "k", Chat: "http://office.local:3425/v1", Preset: provider.RemoteMagpiePreset}
	for _, c := range []struct {
		what          string
		p             provider.Provider
		status        int
		body          string
		held, content bool
		fail          string
	}{
		{"can't help", *grok, 403, xaiCant, true, true, failOther},
		{"guidelines", *grok, 403, xaiGuide, true, true, failOther},
		{"its own code", *grok, 403, xaiBio, true, true, failOther},
		{"unknown", *grok, 403, xaiOdd, true, false, failOther},
		{"unknown, naming its code again", *grok, 403, `{"code":"permission-denied","error":"Not allowed. [WKE=permission-denied]"}`, true, false, failOther},
		{"code alone", *grok, 403, `{"code":"permission-denied"}`, true, false, failOther},
		{"suspended", *grok, 403, xaiOut, false, false, failRestricted},
		{"chat endpoint", *grok, 403, xaiAway, false, false, failRestricted},
		{"spending limit", *grok, 403, xaiSpent, false, false, failCredit},
		{"no resources", *grok, 403, xaiNothing, false, false, failureOf(&candidate{p: relay}, 403, []byte(xaiNothing))},
		{"stale token", *grok, 403, xaiStale, false, false, failureOf(&candidate{p: relay}, 403, []byte(xaiStale))},
		{"empty", *grok, 403, "", false, false, failOther},
		{"401", *grok, 401, `{"code":"unauthenticated","error":"No credentials"}`, false, false, failOther},
		// a key on api.x.ai: its permission-denied is most often what the
		// key may do, so only a sentence about the content is read
		{"a key, content", key, 403, xaiGuide, true, true, failOther},
		{"a key, unknown", key, 403, xaiOdd, false, false, failOther},
		{"a key, suspended", key, 403, xaiOut, false, false, failRestricted},
		// another vendor's words are its own
		{"a relay, content", relay, 403, xaiCant, false, false, failOther},
		{"a relay, unknown", relay, 403, xaiOdd, false, false, failOther},
		{"a relay, suspended", relay, 403, xaiOut, false, false, failCredit},
		{"a relay, chat endpoint", relay, 403, xaiAway, false, false, failOther},
		{"a remote, unknown", remote, 403, xaiOdd, false, false, failOther},
	} {
		said := xaiRefusal(c.p, c.status, []byte(c.body))
		if said.refused() != c.held || said.content != c.content {
			t.Errorf("%s: xaiRefusal = %+v, want held %v content %v", c.what, said, c.held, c.content)
		}
		if got := failureOf(&candidate{p: c.p}, c.status, []byte(c.body)); got != c.fail {
			t.Errorf("%s: failureOf = %q, want %q", c.what, got, c.fail)
		}
	}
}

// How long a conversation is held, and an account rests.
func TestXAIHoldsClimb(t *testing.T) {
	fresh(t)
	now := time.Now()
	at := func(user string) candidate {
		return candidate{p: provider.Provider{ID: "g", Name: "Grok", Account: &provider.Account{User: user}}, model: "grok-4.7"}
	}
	a, b := at("a@x.com"), at("b@x.com")
	odd := xaiSaid{code: "permission-denied", words: "This request is not permitted."}
	content := xaiSaid{content: true, code: "permission-denied", words: "I can't help with that request."}
	hold := func(conv string) (all, own time.Duration) {
		xaiRefusals.Lock()
		defer xaiRefusals.Unlock()
		v := xaiRefusals.convs[conv]
		if v == nil {
			return 0, 0
		}
		return v.all.until.Sub(now), v.by[a.restKey()].until.Sub(now)
	}

	for i, want := range []time.Duration{30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 6 * time.Hour, 6 * time.Hour} {
		if _, _, all := noteXAIRefused("c1", &a, 403, content, now); !all {
			t.Fatal("a sentence about the content isn't held from all of xAI")
		}
		// another request that was under way is the same refusal
		noteXAIRefused("c1", &a, 403, content, now.Add(time.Second))
		if all, _ := hold("c1"); all != want {
			t.Errorf("hold %d: %v, want %v", i+1, all, want)
		}
		xaiServed(a.restKey())
		now = now.Add(want + time.Second)
	}
	// long after its last hold, it begins anew
	now = now.Add(xaiForget + time.Second)
	noteXAIRefused("c1", &a, 403, content, now)
	if all, _ := hold("c1"); all != 30*time.Minute {
		t.Errorf("held %v after being forgotten, want 30m", all)
	}
	xaiServed(a.restKey())

	if _, _, all := noteXAIRefused("c2", &a, 403, odd, now); all {
		t.Error("a sentence magpie doesn't know is held from all of xAI at once")
	}
	if _, _, all := noteXAIRefused("c2", &b, 403, xaiSaid{code: odd.code, words: "Another thing."}, now); all {
		t.Error("two accounts saying two things are read as alike")
	}
	if _, _, all := noteXAIRefused("c3", &a, 403, xaiSaid{code: odd.code, words: "Denied (request 3f2a9c1e-0b7d-4c55-9a11-1c2d3e4f5a6b)."}, now); all {
		t.Error("held from all of xAI at once")
	}
	if _, _, all := noteXAIRefused("c3", &b, 403, xaiSaid{code: odd.code, words: "Denied (request 77aa9c1e-1b7d-4c55-8a11-1c2d3e4f5a99)."}, now); !all {
		t.Error("the same sentence with another request's id isn't alike")
	}

	// in a row, only those within six hours
	xaiServed(a.restKey())
	noRests()
	for i := range 3 {
		if _, rested, _ := noteXAIRefused("", &a, 403, odd, now.Add(time.Duration(i)*7*time.Hour)); rested {
			t.Errorf("refusal %d, seven hours after the one before, rests the account", i+1)
		}
	}
	now = now.Add(48 * time.Hour)
	for i, want := range []time.Duration{0, 0, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 6 * time.Hour, 6 * time.Hour} {
		noRests()
		r, rested, _ := noteXAIRefused("", &a, 403, odd, now)
		if rested != (want > 0) || rested && r.Until.Sub(now).Round(time.Second) != want {
			t.Errorf("refusal %d in a row: rests %v %v, want %v", i+1, rested, r.Until.Sub(now), want)
		}
		now = now.Add(max(want, time.Minute) + time.Second)
	}
	// it answered: the row begins anew
	xaiServed(a.restKey())
	if _, rested, _ := noteXAIRefused("", &a, 403, odd, now); rested {
		t.Error("the first refusal after an answer rests the account")
	}

	// a request nothing tells from another's has no conversation to hold
	for key, want := range map[string]string{"refused|": "", "refused||agent:x": "", "refused|c": "refused|c", "refused|c|agent:x": "refused|c|agent:x"} {
		if got := xaiConvKey(key); got != want {
			t.Errorf("xaiConvKey(%q) = %q, want %q", key, got, want)
		}
	}
}

// Another magpie's line is read as a refusal of the request there, for its
// content or not, whatever account answered it.
func TestXAIRefusalReadFromARemote(t *testing.T) {
	c := candidate{p: provider.Provider{ID: "g", Name: "Grok"}, model: "grok-4.7"}
	now := time.Now()
	for _, said := range []xaiSaid{
		{code: "permission-denied", words: "This request is not permitted."},
		{content: true, code: "permission-denied", words: "I'm sorry, I can't help with that request."},
	} {
		held := xaiHeldError(&c, xaiMark{until: now.Add(time.Hour), said: said}, true, now)
		first := refusalTold(c.p, c.model, 403, "", said.note(), true)
		for _, told := range []string{held, first} {
			for _, body := range []string{
				`{"error":{"message":` + quote(told) + `,"type":"invalid_request_error"}}`,
				`{"type":"error","error":{"type":"invalid_request_error","message":` + quote(told) + `}}`,
			} {
				note, ok := policyRefusal([]byte(body))
				if !ok || !strings.Contains(note, said.words) || strings.Contains(note, "magpie:") || (refusalFail(note) == failRefused) != said.content {
					t.Errorf("read %v %q from %s", ok, note, body)
				}
			}
		}
	}
}

// Through another computer's magpie, the one that has the Grok account
// holds the conversation: this one asks it, is told so, and xAI isn't sent
// it. Nothing is held here, where whose account answers isn't known.
func TestGrokRefusedThroughARemoteMagpie(t *testing.T) {
	for _, c := range []struct {
		what, body, said string
		own              bool // the refusal is the conversation's
	}{
		{"unknown", xaiOdd, "xAI refused this conversation (permission-denied", true},
		{"content", xaiCant, "safety filter: permission-denied", true},
		{"unknown, in its stream", "event: response.failed\ndata: " + `{"type":"response.failed","response":{"id":"r1","object":"response","status":"failed","error":{"code":"permission-denied","message":"This request is not permitted."}}}` + "\n\n", "permission-denied", true},
		{"suspended", xaiOut, provider.SuspendedHint("xAI"), false},
	} {
		t.Run(c.what, func(t *testing.T) {
			f := grokGroup(t, 1, false)
			there := httptest.NewServer(New().Handler())
			t.Cleanup(there.Close)
			if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: "k",
				Chat: there.URL + "/v1", Anthropic: there.URL, Models: []string{f.pid + "/grok-4.7"}}); err != nil {
				t.Fatal(err)
			}
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"office/" + f.pid + "/grok-4.7"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			f.says(func(string, string) string { return c.body })
			s := New()
			var asked []string
			for i, words := range [][]string{{"first"}, {"first", "second"}, {"first", "second", "third"}} {
				code, out := askConv(s, "conv-1", words...)
				if code < 400 || !strings.Contains(out, c.said) {
					t.Errorf("turn %d: %d %s, want it refused with %q", i, code, out, c.said)
				}
				asked = append(asked, f.since())
			}
			wantAsked(t, "through the other magpie", asked, "k1", "", "")
			if _, all, ok := xaiHeld(xaiConvKey("refused|office"), &candidate{p: provider.Provider{ID: "office", Preset: provider.RemoteMagpiePreset}}, time.Now()); ok || all {
				t.Error("held here too")
			}
			f.says(func(string, string) string { return "" })
			if code, out := askConv(s, "conv-2", "hello"); c.own && (code != 200 || f.since() != "k1") {
				t.Errorf("another conversation: %d %s, want Grok's answer", code, out)
			}
		})
	}
}
