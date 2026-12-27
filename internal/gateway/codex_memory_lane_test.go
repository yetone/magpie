package gateway

import (
	"cmp"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// sideRelay is a Responses provider that keeps the models it was asked for, out
// of its allowance when full is set.
type sideRelay struct {
	mu   sync.Mutex
	got  []string
	full bool
}

func (l *sideRelay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	l.mu.Lock()
	l.got = append(l.got, modelOf(b))
	full := l.full
	l.mu.Unlock()
	if full {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "7200")
		w.WriteHeader(429)
		io.WriteString(w, `{"error":{"type":"insufficient_quota","message":"You exceeded your current quota, please check your plan and billing details."}}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, sse(
		`data: {"type":"response.output_text.delta","delta":"ok"}`,
		`data: {"type":"response.completed","response":{"id":"r1","status":"completed","output":[],"usage":{"input_tokens":3,"output_tokens":1}}}`))
}

// asked is the models it was asked for since the last look.
func (l *sideRelay) asked() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	got := l.got
	l.got = nil
	return got
}

func (l *sideRelay) out(full bool) {
	l.mu.Lock()
	l.full = full
	l.mu.Unlock()
}

// sideRelayOf is a relay saved as id, serving models.
func sideRelayOf(t *testing.T, id string, models ...string) *sideRelay {
	t.Helper()
	l := &sideRelay{}
	up := httptest.NewServer(l)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "sk-" + id, Models: models, Responses: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	return l
}

// sideRelays: Codex signed in to ChatGPT, whose backend serves gpt-6-luna, and
// three relays: small and small2 serve gpt-6-luna beside gpt-6-astra,
// big only gpt-6-astra. Codex's config names no model for its memories.
func sideRelays(t *testing.T) (own func() []string, small, small2, big *sideRelay) {
	t.Helper()
	own = tierAccounts(t, nil, nil)
	small = sideRelayOf(t, "small", "gpt-6-astra", "gpt-6-luna")
	small2 = sideRelayOf(t, "small2", "gpt-6-astra", "gpt-6-luna")
	big = sideRelayOf(t, "big", "gpt-6-astra")
	was, set := CodexSideSet, SetToGroup
	CodexSideSet = func(string) bool { return false }
	t.Cleanup(func() { CodexSideSet, SetToGroup = was, set })
	return own, small, small2, big
}

// JJasonsun, #11625: a conversation on the ChatGPT subscription, and
// Codex's memory call for gpt-6.1-terra by its bare name, which magpie had
// put on the group it found for that model, all relays, went there: the
// group's id passed for the user's own pick. The bare name follows the
// conversation, and no move is said, the model being the one asked for.
func TestCodexMemoryStaysOnTheSubscriptionItsConversationIsOn(t *testing.T) {
	own, small, small2, big := sideRelays(t)
	SetToGroup = func(agent, gid string) bool { return agent == "codex" }
	s := New()
	if rec := codexCall(t, s, "codex/gpt-6-luna", ""); rec.Code != 200 {
		t.Fatalf("the turn: %d %s", rec.Code, rec.Body)
	}
	own()
	if rec := codexCall(t, s, "gpt-6-luna", "memory_consolidation"); rec.Code != 200 {
		t.Fatalf("memory: %d %s", rec.Code, rec.Body)
	}
	if a, b, c := small.asked(), small2.asked(), big.asked(); len(a)+len(b)+len(c) != 0 {
		t.Errorf("the relays were asked for %v, %v and %v", a, b, c)
	}
	if len(own()) != 1 {
		t.Error("the subscription wasn't asked")
	}
	if r := lastRoute(s); r.Provider != "codex" || r.Moved != nil {
		t.Errorf("trace: provider %q moved %+v", r.Provider, r.Moved)
	}
}

// JJasonsun, #11624: a conversation on a relay, or on a group of relays,
// and the memory call for a model Codex's own subscription serves too went
// to the subscription. It stays with the conversation's providers: the
// first of a group's members that serves the model, one out of its
// allowance after the others, and the conversation's own model when none
// does.
func TestCodexMemoryStaysOnTheRelaysItsConversationIsOn(t *testing.T) {
	for _, tc := range []struct {
		name, conv string
		members    []string
		full       string // the relay out of its allowance
		to, model  string // where the memory call goes
		moved      *ModelMove
	}{
		{name: "a relay", conv: "small/gpt-6-astra", to: "small", model: "gpt-6-luna"},
		{name: "a group whose first member lacks it", conv: "group/mine",
			members: []string{"big/gpt-6-astra", "small2/gpt-6-astra", "small/gpt-6-astra"}, to: "small2", model: "gpt-6-luna"},
		{name: "a member out of its allowance", conv: "group/mine", full: "small",
			members: []string{"small/gpt-6-astra", "small2/gpt-6-astra"}, to: "small2", model: "gpt-6-luna"},
		{name: "a relay without it", conv: "big/gpt-6-astra", to: "big", model: "gpt-6-astra",
			moved: &ModelMove{To: "big/gpt-6-astra", Why: movedCodexFollow}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			own, small, small2, big := sideRelays(t)
			relays := map[string]*sideRelay{"small": small, "small2": small2, "big": big}
			if tc.members != nil {
				if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "Mine", Members: tc.members}); err != nil {
					t.Fatal(err)
				}
			}
			s := New()
			if tc.full != "" {
				relays[tc.full].out(true)
				codexCall(t, s, tc.full+"/gpt-6-luna", "")
			}
			if rec := codexCall(t, s, tc.conv, ""); rec.Code != 200 {
				t.Fatalf("the turn: %d %s", rec.Code, rec.Body)
			}
			own()
			for _, l := range relays {
				l.asked()
			}
			if rec := codexCall(t, s, "gpt-6-luna", "memory_consolidation"); rec.Code != 200 {
				t.Fatalf("memory: %d %s", rec.Code, rec.Body)
			}
			if got := own(); len(got) != 0 {
				t.Errorf("the subscription was asked: %v", got)
			}
			for id, l := range relays {
				got, want := l.asked(), []string(nil)
				if id == tc.to {
					want = []string{tc.model}
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s was asked for %v, want %v", id, got, want)
				}
			}
			r := lastRoute(s)
			if (r.Moved == nil) != (tc.moved == nil) || r.Moved != nil && *r.Moved != *tc.moved {
				t.Errorf("trace: moved %+v, want %+v", r.Moved, tc.moved)
			}
		})
	}
}

// JJasonSun, #11624: the memory call is the first one a gateway just started
// gets, before any turn it could follow. With magpie as Codex's provider it
// follows the model Codex's config names (StandIn): the subscription's, or
// the relays', and theirs when they lack the model asked for. A turn, once
// one has come, goes before the config, a call from another computer isn't
// put on this one's, and a config on a model magpie doesn't serve changes
// nothing.
func TestCodexMemoryBeforeAnyTurnFollowsTheConfig(t *testing.T) {
	for _, tc := range []struct {
		name, config, turn, from string
		group                    []string // group/mine's members
		to, model                string   // "" for the subscription
	}{
		{name: "the subscription", config: "codex/gpt-6-luna"},
		{name: "a relay that serves it", config: "small/gpt-6-astra", to: "small", model: "gpt-6-luna"},
		{name: "a group of relays without it", config: "group/mine", group: []string{"big/gpt-6-astra"}, to: "big", model: "gpt-6-astra"},
		{name: "a turn goes before the config", config: "codex/gpt-6-luna", turn: "small2/gpt-6-astra", to: "small2", model: "gpt-6-luna"},
		{name: "another computer", config: "small/gpt-6-astra", from: "192.0.2.7:4000"},
		{name: "a config magpie doesn't serve", config: "gone/gpt-6-astra"},
		{name: "no config of magpie's", config: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			own, small, small2, big := sideRelays(t)
			relays := map[string]*sideRelay{"small": small, "small2": small2, "big": big}
			if tc.group != nil {
				if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "Mine", Members: tc.group}); err != nil {
					t.Fatal(err)
				}
			}
			stand, side := StandIn, CodexSideModel
			StandIn = func(agent, model string) string {
				if agent != "codex" {
					return ""
				}
				return tc.config
			}
			// SideModel names none with magpie as Codex's provider
			CodexSideModel = func() string { return "" }
			t.Cleanup(func() { StandIn, CodexSideModel = stand, side })
			// a bare name goes to the subscription, or with this to the
			// group of relays: the one it isn't to end on
			SetToGroup = func(agent, gid string) bool { return agent == "codex" && tc.config == "codex/gpt-6-luna" }
			s := New()
			if tc.turn != "" {
				if rec := codexCall(t, s, tc.turn, ""); rec.Code != 200 {
					t.Fatalf("the turn: %d %s", rec.Code, rec.Body)
				}
				own()
				for _, l := range relays {
					l.asked()
				}
			}
			req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"gpt-6-luna","stream":true,"input":"hi"}`))
			req.RemoteAddr = cmp.Or(tc.from, "127.0.0.1:4000")
			req.Header.Set("Authorization", "Bearer "+TokenFor("codex"))
			req.Header.Set("x-codex-turn-metadata", `{"thread_source":"memory_consolidation"}`)
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatalf("memory: %d %s", rec.Code, rec.Body)
			}
			if got := len(own()); got != 0 != (tc.to == "") {
				t.Errorf("the subscription was asked %d times", got)
			}
			for id, l := range relays {
				got, want := l.asked(), []string(nil)
				if id == tc.to {
					want = []string{tc.model}
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s was asked for %v, want %v", id, got, want)
				}
			}
		})
	}
}

// What the user picked for Codex's memories stays where they picked it: a
// provider's model or a group by its id, a group of theirs by its bare
// name, and a model set for them in Codex's config.
func TestCodexMemoryStaysWhereTheUserPutIt(t *testing.T) {
	for _, tc := range []struct {
		name, asked, group string
		set                bool
		own                bool // the subscription answers, else small2
	}{
		{name: "a provider's model", asked: "codex/gpt-6-luna", own: true},
		{name: "a group by its id", asked: "group/side", group: "side"},
		{name: "a group by its bare name", asked: "gpt-6-luna", group: "gpt-6-luna"},
		{name: "the config's model", asked: "gpt-6-luna", set: true, own: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			own, small, small2, _ := sideRelays(t)
			if tc.group != "" {
				if err := provider.SaveGroup(provider.Group{ID: tc.group, Name: tc.group, Members: []string{"small2/gpt-6-luna"}}); err != nil {
					t.Fatal(err)
				}
			}
			CodexSideSet = func(k string) bool { return tc.set && k == "memories" }
			s := New()
			if rec := codexCall(t, s, "small/gpt-6-astra", ""); rec.Code != 200 {
				t.Fatalf("the turn: %d %s", rec.Code, rec.Body)
			}
			own()
			small.asked()
			if rec := codexCall(t, s, tc.asked, "memory_consolidation"); rec.Code != 200 {
				t.Fatalf("memory: %d %s", rec.Code, rec.Body)
			}
			if got := small.asked(); len(got) != 0 {
				t.Errorf("it followed the conversation: %v", got)
			}
			if a, b := len(own()), len(small2.asked()); (a == 1) != tc.own || (b == 1) == tc.own {
				t.Errorf("the subscription was asked %d times, small2 %d", a, b)
			}
			if r := lastRoute(s); r.Moved != nil {
				t.Errorf("trace: moved %+v", r.Moved)
			}
		})
	}
}

// The Codex app's prompt suggestions and their safety check, with no model
// set for them, went to the ChatGPT account while every turn went to a
// relay (JJasonsun, #11624). They take the model they ask for from the
// conversation's provider. One without it leaves them where they went: a
// suggestion is a long turn, not put on the conversation's bigger model
// unasked. A model named by its provider, and one set for them, are kept.
func TestCodexSuggestionsStayOnTheConversationsProvider(t *testing.T) {
	for _, tc := range []struct {
		name, conv, asked, set string
		to, model              string // "" the subscription
		moved                  *ModelMove
	}{
		{name: "a relay", conv: "small/gpt-6-astra", asked: "gpt-6-luna", to: "small", model: "gpt-6-luna"},
		{name: "a relay without it", conv: "big/gpt-6-astra", asked: "gpt-6-luna"},
		{name: "the subscription", conv: "codex/gpt-6-luna", asked: "gpt-6-luna"},
		{name: "named by its provider", conv: "small/gpt-6-astra", asked: "small2/gpt-6-luna", to: "small2", model: "gpt-6-luna"},
		{name: "a model set for them", conv: "small/gpt-6-astra", asked: "gpt-6-luna", set: "big/gpt-6-astra", to: "big", model: "gpt-6-astra",
			moved: &ModelMove{To: "big/gpt-6-astra", Why: movedCodexSuggestions}},
	} {
		for _, kind := range []string{"ambient_suggestions", "ambient_suggestion_safety"} {
			t.Run(tc.name+" "+kind, func(t *testing.T) {
				own, small, small2, big := sideRelays(t)
				if err := provider.SetCodexSuggestionsModel(tc.set); err != nil {
					t.Fatal(err)
				}
				s := New()
				if rec := codexCall(t, s, tc.conv, ""); rec.Code != 200 {
					t.Fatalf("the turn: %d %s", rec.Code, rec.Body)
				}
				own()
				relays := map[string]*sideRelay{"small": small, "small2": small2, "big": big}
				for _, l := range relays {
					l.asked()
				}
				if rec := codexSuggests(t, s, TokenFor("codex"), tc.asked, kind); rec.Code != 200 {
					t.Fatalf("suggestions: %d %s", rec.Code, rec.Body)
				}
				if got := own(); (len(got) == 1) != (tc.to == "") {
					t.Errorf("the subscription was asked: %v", got)
				}
				for id, l := range relays {
					got, want := l.asked(), []string(nil)
					if id == tc.to {
						want = []string{tc.model}
					}
					if !slices.Equal(got, want) {
						t.Errorf("%s was asked for %v, want %v", id, got, want)
					}
				}
				r := lastRoute(s)
				if (r.Moved == nil) != (tc.moved == nil) || r.Moved != nil && *r.Moved != *tc.moved {
					t.Errorf("trace: moved %+v, want %+v", r.Moved, tc.moved)
				}
			})
		}
	}
}

// Codex signed in to ChatGPT sends both kinds of call to magpie's ChatGPT
// backend route. With the conversation on a group there, they go to the
// first of its providers that serves the model asked for, and ChatGPT
// isn't asked.
func TestCodexSideCallsOffChatGPTStayOnTheConversationsGroup(t *testing.T) {
	up := codexSubagentSetup(t)
	big := sideRelayOf(t, "big", "gpt-6-astra")
	small := sideRelayOf(t, "small", "gpt-6-astra", "gpt-5.5", "gpt-6-luna")
	if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "mine", Members: []string{"big/gpt-6-astra", "small/gpt-6-astra"}}); err != nil {
		t.Fatal(err)
	}
	was := CodexSideSet
	CodexSideSet = func(string) bool { return false }
	t.Cleanup(func() { CodexSideSet = was })
	s := New()
	if rec := codexSubTurn(s, "group/mine", "lead-1", "", leadAsk); rec.Code != 200 {
		t.Fatalf("lead: %d %s", rec.Code, rec.Body)
	}
	big.asked()
	small.asked()
	for _, tc := range []struct{ kind, model string }{
		{"memgen", "gpt-5.5"},
		{"ambient_suggestions", "gpt-6-luna"},
		{"ambient_suggestion_safety", "gpt-6-luna"},
	} {
		if tc.kind == "memgen" {
			codexSide(t, s, tc.kind, leadAsk)
		} else {
			req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"`+tc.model+`","stream":true,"input":[`+leadAsk+`]}`))
			req.Header.Set("Authorization", "Bearer chatgpt-token")
			req.Header.Set("chatgpt-account-id", "acct-1")
			req.Header.Set("User-Agent", "Codex Desktop/26.1106.0 (Mac OS 26.2.0; arm64)")
			req.Header.Set("session_id", "side-"+tc.kind)
			req.Header.Set("x-codex-turn-metadata", `{"thread_source":"`+tc.kind+`"}`)
			s.Handler().ServeHTTP(httptest.NewRecorder(), req)
		}
		if got := up.asked(); len(got) != 0 {
			t.Errorf("%s: ChatGPT was asked for %v", tc.kind, got)
		}
		if a, b := big.asked(), small.asked(); len(a) != 0 || !slices.Equal(b, []string{tc.model}) {
			t.Errorf("%s: big was asked for %v, small for %v, want [%s] of small", tc.kind, a, b, tc.model)
		}
		if r := lastRoute(s); r.Moved != nil {
			t.Errorf("%s: trace moved %+v", tc.kind, r.Moved)
		}
	}
}
