package gateway

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// wbInvalidParams is WorkBuddy's 400 11133 as the reporter's route had it
// (#8096, aEgoist): its msg, code and request id. No whole body is on
// record (plugins#1697), so the envelope is WorkBuddy's own {code, msg,
// requestId}, which the plugin passes as it came when extError adds
// nothing.
const wbInvalidParams = `{"code":11133,"msg":"Invalid request parameters","requestId":"c80aae1d690abd7a4ea25ed6125b1aa8"}`

// WorkBuddy's 400 11133 is read as its model's state in each envelope it
// comes in, from a WorkBuddy account only; another vendor's, another
// code, or another status is not.
func TestWBModelStateScoped(t *testing.T) {
	wb := provider.Provider{ID: provider.WorkBuddyAIID, Account: &provider.Account{Agent: provider.WorkBuddyAIID, User: "u1"}}
	cn := provider.Provider{ID: "workbuddy", Account: &provider.Account{Agent: "workbuddy", User: "u1"}}
	for _, body := range []string{
		wbInvalidParams,
		`{"code":"11133","msg":"Invalid request parameters"}`,
		`{"error":{"code":"400001","internal_code":"11133","message":"thinking_signature_invalid"}}`,
		`{"data":{"code":11133,"msg":"Invalid request parameters"}}`,
		`{"error":{"code":11133,"message":"Invalid request parameters"}}`,
	} {
		if !wbModelState(wb, 400, []byte(body)) || !wbModelState(cn, 400, []byte(body)) {
			t.Fatalf("WorkBuddy's 400 %s not read as the model's state", body)
		}
	}
	for _, body := range []string{
		`{"code":11128,"msg":"Illegal API invocation from an unapproved channel"}`,
		`{"code":111330,"msg":"Invalid request parameters"}`,
		`{"msg":"Invalid request parameters"}`,
		`Invalid request parameters (11133)`,
	} {
		if wbModelState(wb, 400, []byte(body)) {
			t.Fatalf("WorkBuddy's 400 %s read as 11133", body)
		}
	}
	if wbModelState(wb, 403, []byte(wbInvalidParams)) || wbModelState(wb, 500, []byte(wbInvalidParams)) {
		t.Fatal("a status other than 400 read as 11133")
	}
	for _, p := range []provider.Provider{
		{ID: "acme", Name: "Acme", Key: "k"},
		{ID: "fakeco", Account: &provider.Account{Agent: "plugin", User: "u1"}},
	} {
		if wbModelState(p, 400, []byte(wbInvalidParams)) {
			t.Fatalf("%s's 400 11133 read as WorkBuddy's", p.ID)
		}
	}
	// nobody rests for it; another vendor's same 400 rests as before
	fresh(t)
	s := New()
	c := candidate{p: wb, model: "hy4flash-free", rest: wb.ID + "#u1"}
	if r := s.restAfter(&c, 400, nil, []byte(wbInvalidParams)); r.By != "off" {
		t.Fatalf("WorkBuddy's 11133 rests %+v", r)
	}
	other := candidate{p: provider.Provider{ID: "acme", Name: "Acme", Key: "k"}, model: "m", rest: "acme"}
	if r := s.restAfter(&other, 400, nil, []byte(wbInvalidParams)); r.By == "off" {
		t.Fatalf("another vendor's 400 11133 rests %+v, as WorkBuddy's", r)
	}
}

// The reporter's case (#8096, aEgoist, on workbuddy/hy4flash-free): a
// group whose WorkBuddy member, served by its plugin, answers 400 11133
// "Invalid request parameters" ended the route there, with members left.
// Now the next member answers, and the WorkBuddy account doesn't rest.
func TestWorkBuddyInvalidParamsGroupGoesOn(t *testing.T) {
	for _, id := range []string{"workbuddy", provider.WorkBuddyAIID} {
		t.Run(id, func(t *testing.T) {
			var mu sync.Mutex
			asked := 0
			movedFake(t, id, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.ReadAll(r.Body)
				mu.Lock()
				asked++
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				io.WriteString(w, wbInvalidParams)
			}))
			b := &scripted{replies: []reply{{200, "", chatOK}}}
			scriptedOn(t, "b", provider.Chat, b)
			if err := provider.SaveGroup(provider.Group{Name: "smart", Members: []string{id + "/fake-1", "b/m"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			s := New()
			code, body := postAs(t, s, "", `{"model":"group/smart","messages":[{"role":"user","content":"hi"}]}`)
			mu.Lock()
			n := asked
			mu.Unlock()
			if code != http.StatusOK || b.n != 1 || n != 1 {
				t.Fatalf("group: %d %s (WorkBuddy asked %d, b %d)", code, body, n, b.n)
			}
			r := lastRoute(s)
			if len(r.Tries) != 2 || r.Tries[0].Status != http.StatusBadRequest || r.Status != http.StatusOK {
				t.Fatalf("route %d, tries %+v", r.Status, r.Tries)
			}
			if f := r.Tries[0]; f.Rest != nil && f.Rest.By != "off" {
				t.Fatalf("WorkBuddy's try rested %+v", f.Rest)
			}
			for _, rid := range restingNow(t) {
				if _, ok := restOf(rid); ok && strings.HasPrefix(rid, "workbuddy") {
					t.Fatalf("WorkBuddy resting after its 11133: %s", rid)
				}
			}
		})
	}
}

// Another vendor's 400 "Invalid request parameters", with WorkBuddy's code
// or without, is the request's fault as before: the group ends at it, and
// the next member is never asked.
func TestOtherInvalidParamsGroupEnds(t *testing.T) {
	for name, said := range map[string]string{
		"WorkBuddy's code": wbInvalidParams,
		"OpenAI's shape":   `{"error":{"message":"Invalid request parameters","type":"invalid_request_error","param":null,"code":null}}`,
	} {
		t.Run(name, func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{400, "application/json", said}}}
			b := &scripted{replies: []reply{{200, "", chatOK}}}
			scriptedOn(t, "a", provider.Chat, a)
			scriptedOn(t, "b", provider.Chat, b)
			if err := provider.SaveGroup(provider.Group{Name: "smart", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			s := New()
			code, body := postAs(t, s, "", `{"model":"group/smart","messages":[{"role":"user","content":"hi"}]}`)
			if code != http.StatusBadRequest || a.n != 1 || b.n != 0 {
				t.Fatalf("%d %s (a asked %d, b %d)", code, body, a.n, b.n)
			}
			if r := lastRoute(s); len(r.Tries) != 1 {
				t.Fatalf("tries %+v", r.Tries)
			}
		})
	}
}

// A conversation kept strictly on one WorkBuddy account (#1797) has its
// 400 11133 told to the agent, as any failure there is, but the account
// doesn't rest for it: a new conversation still goes to it first.
func TestWorkBuddyInvalidParamsStrictNobodyRests(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	bad := false
	movedFake(t, provider.WorkBuddyAIID, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		fail := bad
		mu.Unlock()
		if fail {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, wbInvalidParams)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","content":"hello"},"finish_reason":null}]}`+"\n\n")
		io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := plugin.APIKey(ctx, provider.WorkBuddyAIID, 0, nil, "k2", plugin.NewAccount); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetRouting(provider.WorkBuddyAIID, provider.Ordered); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAffinity(provider.WorkBuddyAIID, provider.AffinityStrict); err != nil {
		t.Fatal(err)
	}
	sticks.Lock()
	sticks.m, sticks.opening, sticks.from = map[string]stick{}, map[string]stick{}, ""
	sticks.Unlock()
	t.Cleanup(func() {
		sticks.Lock()
		sticks.m, sticks.opening, sticks.from = map[string]stick{}, map[string]stick{}, ""
		sticks.Unlock()
	})
	s := New()
	turn := func(session string) (int, string, string) {
		mu.Lock()
		asked = nil
		mu.Unlock()
		code, body := postAs(t, s, session, `{"model":"`+provider.WorkBuddyAIID+`/fake-1","messages":[{"role":"user","content":"hi `+session+`"}]}`)
		mu.Lock()
		defer mu.Unlock()
		return code, body, strings.Join(asked, ",")
	}
	if code, body, who := turn("s1"); code != http.StatusOK || who != "k1" {
		t.Fatalf("first turn: %d %s, asked %s", code, body, who)
	}
	mu.Lock()
	bad = true
	mu.Unlock()
	if code, body, who := turn("s1"); code != http.StatusBadRequest || who != "k1" {
		t.Fatalf("strict, 11133: %d %s, asked %s", code, body, who)
	}
	for _, id := range restingNow(t) {
		if _, ok := restOf(id); ok && strings.HasPrefix(id, provider.WorkBuddyAIID) {
			t.Fatalf("WorkBuddy resting after its 11133: %s", id)
		}
	}
	mu.Lock()
	bad = false
	mu.Unlock()
	if code, body, who := turn("s2"); code != http.StatusOK || who != "k1" {
		t.Fatalf("a new conversation: %d %s, asked %s", code, body, who)
	}
}
