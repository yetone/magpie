package gateway

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// JJasonsun, #11705: a conversation on a relay that has no gpt-6-luna had
// every memory extraction (180K tokens and more, uncached) on its own big
// model, and its prompt suggestions on the ChatGPT account. The stand-in
// set for Codex's small model takes both where no provider of the
// conversation's serves it. A provider that serves it still does, the
// subscription's conversations included, and so does a model the user
// named; one that can't be used, or none set, leaves them as they were.
func TestCodexSmallModelStandsIn(t *testing.T) {
	small := &ModelMove{To: "cheap/flash", Why: movedCodexSmall}
	for _, tc := range []struct {
		name, set, conv, asked string
		memory, suggest        string // relay/model asked, "" the subscription
		movedMem, movedSug     *ModelMove
		off                    bool // the stand-in switched off in magpie
	}{
		{name: "a relay without it", set: "cheap/flash", conv: "big/gpt-6-astra", asked: "gpt-6-luna",
			memory: "cheap/flash", suggest: "cheap/flash", movedMem: small, movedSug: small},
		{name: "a group for it", set: "group/spare", conv: "big/gpt-6-astra", asked: "gpt-6-luna",
			memory: "cheap/flash", suggest: "cheap/flash",
			movedMem: &ModelMove{To: "group/spare", Why: movedCodexSmall}, movedSug: &ModelMove{To: "group/spare", Why: movedCodexSmall}},
		{name: "a group's members without it", set: "cheap/flash", conv: "group/bigs", asked: "gpt-6-luna",
			memory: "cheap/flash", suggest: "cheap/flash", movedMem: small, movedSug: small},
		{name: "a relay that serves it", set: "cheap/flash", conv: "small/gpt-6-astra", asked: "gpt-6-luna",
			memory: "small/gpt-6-luna", suggest: "small/gpt-6-luna"},
		{name: "the subscription", set: "cheap/flash", conv: "codex/gpt-6-luna", asked: "gpt-6-luna"},
		{name: "named by its provider", set: "cheap/flash", conv: "big/gpt-6-astra", asked: "small2/gpt-6-luna",
			memory: "small2/gpt-6-luna", suggest: "small2/gpt-6-luna"},
		{name: "none set", conv: "big/gpt-6-astra", asked: "gpt-6-luna",
			memory: "big/gpt-6-astra", movedMem: &ModelMove{To: "big/gpt-6-astra", Why: movedCodexFollow}},
		{name: "one switched off", set: "cheap/flash", off: true, conv: "big/gpt-6-astra", asked: "gpt-6-luna",
			memory: "big/gpt-6-astra", movedMem: &ModelMove{To: "big/gpt-6-astra", Why: movedCodexFollow}},
		{name: "one no longer served", set: "gone/flash", conv: "big/gpt-6-astra", asked: "gpt-6-luna",
			memory: "big/gpt-6-astra", movedMem: &ModelMove{To: "big/gpt-6-astra", Why: movedCodexFollow}},
	} {
		for _, kind := range []string{"memory_consolidation", "ambient_suggestions", "ambient_suggestion_safety"} {
			t.Run(tc.name+" "+kind, func(t *testing.T) {
				own, s1, s2, big := sideRelays(t)
				relays := map[string]*sideRelay{"small": s1, "small2": s2, "big": big, "cheap": sideRelayOf(t, "cheap", "flash")}
				for id, m := range map[string]string{"bigs": "big/gpt-6-astra", "spare": "cheap/flash"} {
					if err := provider.SaveGroup(provider.Group{ID: id, Name: id, Members: []string{m}}); err != nil {
						t.Fatal(err)
					}
				}
				if err := provider.SetCodexSmallModel(tc.set); err != nil {
					t.Fatal(err)
				}
				if tc.off {
					if err := provider.DisableModels(tc.set); err != nil {
						t.Fatal(err)
					}
				}
				s := New()
				if rec := codexCall(t, s, tc.conv, ""); rec.Code != 200 {
					t.Fatalf("the turn: %d %s", rec.Code, rec.Body)
				}
				own()
				for _, l := range relays {
					l.asked()
				}
				to, moved := tc.suggest, tc.movedSug
				if kind == "memory_consolidation" {
					to, moved = tc.memory, tc.movedMem
					if rec := codexCall(t, s, tc.asked, kind); rec.Code != 200 {
						t.Fatalf("memory: %d %s", rec.Code, rec.Body)
					}
				} else if rec := codexSuggests(t, s, TokenFor("codex"), tc.asked, kind); rec.Code != 200 {
					t.Fatalf("suggestions: %d %s", rec.Code, rec.Body)
				}
				if got := own(); (len(got) == 1) != (to == "") {
					t.Errorf("the subscription was asked: %v", got)
				}
				id, model, _ := strings.Cut(to, "/")
				for r, l := range relays {
					got, want := l.asked(), []string(nil)
					if r == id {
						want = []string{model}
					}
					if !slices.Equal(got, want) {
						t.Errorf("%s was asked for %v, want %v", r, got, want)
					}
				}
				r := lastRoute(s)
				if (r.Moved == nil) != (moved == nil) || r.Moved != nil && *r.Moved != *moved {
					t.Errorf("trace: moved %+v, want %+v", r.Moved, moved)
				}
			})
		}
	}
}

// The same on magpie's ChatGPT backend route, where a Codex signed in to
// ChatGPT sends both: the trace keeps the model asked for and says the
// stand-in took it.
func TestCodexSmallModelStandsInOffChatGPT(t *testing.T) {
	up := codexSubagentSetup(t)
	big := sideRelayOf(t, "big", "gpt-6-astra")
	cheap := sideRelayOf(t, "cheap", "flash")
	was := CodexSideSet
	CodexSideSet = func(string) bool { return false }
	t.Cleanup(func() { CodexSideSet = was })
	if err := provider.SetCodexSmallModel("cheap/flash"); err != nil {
		t.Fatal(err)
	}
	s := New()
	if rec := codexSubTurn(s, "big/gpt-6-astra", "lead-1", "", leadAsk); rec.Code != 200 {
		t.Fatalf("lead: %d %s", rec.Code, rec.Body)
	}
	big.asked()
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
		if a, b := big.asked(), cheap.asked(); len(a) != 0 || !slices.Equal(b, []string{"flash"}) {
			t.Errorf("%s: big was asked for %v, cheap for %v, want [flash] of cheap", tc.kind, a, b)
		}
		r := lastRoute(s)
		if want := (ModelMove{To: "cheap/flash", Why: movedCodexSmall}); r.Moved == nil || *r.Moved != want || r.Model != tc.model {
			t.Errorf("%s: trace: model %q moved %+v, want %s %+v", tc.kind, r.Model, r.Moved, tc.model, want)
		}
	}
}

// A bare name, which every provider of that model may answer, is no model
// to stand in.
func TestCodexSmallModelRefusesBareName(t *testing.T) {
	sideRelays(t)
	for _, bad := range []string{"gpt-6-luna", "cheap/", "/flash"} {
		if err := provider.SetCodexSmallModel(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if m := provider.CodexSmallModel(); m != "" {
		t.Errorf("set to %q", m)
	}
}

// With no ChatGPT account anywhere, Codex's own sign-in included, magpie
// serves nothing for gpt-6-luna: on this computer's /v1 a suggestion was a
// 404 and a memory went on the conversation's model. The stand-in answers
// both.
func TestCodexSmallModelStandsInWithNoChatGPTAccount(t *testing.T) {
	dshSetup(t)
	big := sideRelayOf(t, "big", "gpt-6-astra")
	cheap := sideRelayOf(t, "cheap", "flash")
	was := CodexSideSet
	CodexSideSet = func(string) bool { return false }
	t.Cleanup(func() { CodexSideSet = was })
	if err := provider.SetCodexSmallModel("cheap/flash"); err != nil {
		t.Fatal(err)
	}
	s := New()
	if rec := codexSuggests(t, s, TokenFor("codex"), "big/gpt-6-astra", "user"); rec.Code != 200 {
		t.Fatalf("the turn: %d %s", rec.Code, rec.Body)
	}
	big.asked()
	for _, kind := range []string{"memory_consolidation", "ambient_suggestions", "ambient_suggestion_safety"} {
		rec := codexSuggests(t, s, TokenFor("codex"), "gpt-6-luna", kind)
		if a, b := big.asked(), cheap.asked(); rec.Code != 200 || len(a) != 0 || !slices.Equal(b, []string{"flash"}) {
			t.Errorf("%s: %d %.200s: big was asked for %v, cheap for %v", kind, rec.Code, rec.Body, a, b)
		}
	}
}

// The same where gpt-6-luna is known for one of Codex's own, as it is
// wherever Codex or models.dev has been read: both calls were answered 404,
// to add Codex's ChatGPT account, before the stand-in was looked at. A
// memory goes on its conversation's model with none set.
func TestCodexSmallModelStandsInForCodexsOwn(t *testing.T) {
	dshSetup(t)
	dir := filepath.Join(os.Getenv("HOME"), ".codex")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models_cache.json"),
		[]byte(`{"etag":"e1","models":[{"slug":"gpt-6-luna","display_name":"gpt-6-luna","priority":1}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	big := sideRelayOf(t, "big", "gpt-6-astra")
	cheap := sideRelayOf(t, "cheap", "flash")
	was := CodexSideSet
	CodexSideSet = func(string) bool { return false }
	t.Cleanup(func() { CodexSideSet = was })
	if !codexOwnModel("gpt-6-luna") {
		t.Fatal("gpt-6-luna isn't known for Codex's own: the test tests nothing")
	}
	s := New()
	if rec := codexSuggests(t, s, TokenFor("codex"), "big/gpt-6-astra", "user"); rec.Code != 200 {
		t.Fatalf("the turn: %d %s", rec.Code, rec.Body)
	}
	big.asked()
	if rec := codexSuggests(t, s, TokenFor("codex"), "gpt-6-luna", "memory_consolidation"); rec.Code != 200 || !slices.Equal(big.asked(), []string{"gpt-6-astra"}) {
		t.Errorf("a memory with no stand-in: %d %.300s", rec.Code, rec.Body)
	}
	if rec := codexSuggests(t, s, TokenFor("codex"), "gpt-6-luna", "ambient_suggestions"); rec.Code != 404 || !strings.Contains(rec.Body.String(), "ChatGPT account") {
		t.Errorf("a suggestion with no stand-in: %d %.300s", rec.Code, rec.Body)
	}
	if err := provider.SetCodexSmallModel("cheap/flash"); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"memory_consolidation", "ambient_suggestions", "ambient_suggestion_safety"} {
		rec := codexSuggests(t, s, TokenFor("codex"), "gpt-6-luna", kind)
		if a, b := big.asked(), cheap.asked(); rec.Code != 200 || len(a) != 0 || !slices.Equal(b, []string{"flash"}) {
			t.Errorf("%s: %d %.300s: big was asked for %v, cheap for %v", kind, rec.Code, rec.Body, a, b)
		}
	}
}
