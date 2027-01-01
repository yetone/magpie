package gateway

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// turnstile stands in for the allowances: each agent's first reading is
// out until every one of agents has been asked for. Asked one after
// another they never all are, and the first says so.
type turnstile struct {
	sync.Mutex
	agents []string
	asked  []string // in the order first asked
	all    chan struct{}
	late   string // the one asked while the others weren't
}

// turnstileWait is how long an agent's reading waits for the others to be
// asked for.
const turnstileWait = 10 * time.Second

func turnstileOf(t *testing.T, agents ...string) *turnstile {
	t.Helper()
	provider.ForgetAllowances()
	chainsAsked.Lock()
	clear(chainsAsked.m)
	chainsAsked.Unlock()
	s := &turnstile{agents: agents, all: make(chan struct{})}
	old := allowances
	t.Cleanup(func() { allowances = old })
	allowances = s.read
	return s
}

func (s *turnstile) read(agent string) map[string]provider.Allowance {
	s.Lock()
	if !slices.Contains(s.asked, agent) {
		s.asked = append(s.asked, agent)
		if len(s.asked) == len(s.agents) {
			close(s.all)
		}
	}
	all := s.all
	s.Unlock()
	select {
	case <-all:
	case <-time.After(turnstileWait):
		s.Lock()
		if s.late == "" {
			s.late = agent
		}
		s.Unlock()
	}
	return nil
}

func (s *turnstile) together(t *testing.T) {
	t.Helper()
	s.Lock()
	defer s.Unlock()
	if s.late != "" {
		t.Fatalf("%s's allowance was waited for with only %v asked for, want %v at once", s.late, s.asked, s.agents)
	}
	got := slices.Sorted(slices.Values(s.asked))
	if want := slices.Sorted(slices.Values(s.agents)); !slices.Equal(got, want) {
		t.Fatalf("asked for %v, want %v", got, want)
	}
}

// planOf is a member served by agent's account.
func allowanceOf(agent, model string) provider.Member {
	return provider.Member{Provider: provider.Provider{ID: agent, Name: agent, Chat: "http://" + agent + ".invalid/v1",
		Account: &provider.Account{Agent: agent, User: "me@example.com"}}, Model: model}
}

// Right after magpie started a group's first request waited for each
// provider's allowances in turn, up to three seconds each: 33s over eight
// (#6227). They are asked for at once.
func TestGroupAsksItsAllowancesTogether(t *testing.T) {
	ms := []provider.Member{allowanceOf("one", "m"), allowanceOf("two", "m"), allowanceOf("two", "n"), allowanceOf("three", "m")}
	g := provider.Group{ID: "g", Name: "g"}
	for _, routing := range []string{"", provider.Ordered} {
		t.Run("group "+routing, func(t *testing.T) {
			fresh(t)
			g.Routing = routing
			s := turnstileOf(t, "one", "two", "three")
			if cs, _ := planGroupAs(g, ms, provider.Chat, false); len(cs) != len(ms) {
				t.Fatalf("planned %d of %d members", len(cs), len(ms))
			}
			s.together(t)
		})
		t.Run("fallback group "+routing, func(t *testing.T) {
			fresh(t)
			g.Routing = routing
			s := turnstileOf(t, "one", "two", "three")
			if cs := planFallbackGroup(g, ms, provider.Chat, &planned{}); len(cs) != len(ms) {
				t.Fatalf("planned %d of %d members", len(cs), len(ms))
			}
			s.together(t)
		})
	}
}

// claudeBesideCodex signs in a ChatGPT account and a Claude one.
func claudeBesideCodex(t *testing.T) {
	t.Helper()
	codexSignedIn(t)
	home := os.Getenv("HOME")
	far := time.Now().Add(24 * time.Hour).UnixMilli()
	auth := map[string]any{"claudeAiOauth": map[string]any{"accessToken": "tok", "refreshToken": "r", "expiresAt": far, "subscriptionType": "max"}}
	for path, v := range map[string]any{
		filepath.Join(home, ".claude", ".credentials.json"): auth,
		filepath.Join(home, ".claude.json"):                 map[string]any{"oauthAccount": map[string]any{"emailAddress": "me@example.com", "accountUuid": "u-me"}},
		filepath.Join(filepath.Dir(provider.Path()), "logins.json"): []map[string]any{
			{"agent": "claude", "user": "me@example.com", "plan": "max", "on": true, "seen": time.Now(), "auth": auth}},
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, mustJSON(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	provider.ForgetAccounts()
	for _, id := range []string{"codex", "claude"} {
		if signedInAs(t, id).Account == nil {
			t.Fatalf("%s isn't signed in", id)
		}
	}
}

func signedInAs(t *testing.T, id string) provider.Provider {
	t.Helper()
	p, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	return *p
}

// saveSeeing leaves id one enabled model, which sees images.
func saveSeeing(t *testing.T, id, model string) {
	t.Helper()
	if err := provider.Save(provider.Provider{ID: id, Models: []string{model}}); err != nil {
		t.Fatal(err)
	}
	yes := true
	if err := provider.SetModelImage(id+"/"+model, &yes); err != nil {
		t.Fatal(err)
	}
}

// The same for a provider and what it falls back to, which are planned,
// and asked for, one after another; and once: a request isn't held for the
// chain again.
func TestFallbacksAskTheirAllowancesTogether(t *testing.T) {
	claudeBesideCodex(t)
	if err := provider.Save(provider.Provider{ID: "codex", Fallback: []string{"claude/claude-opus-5-5"}}); err != nil {
		t.Fatal(err)
	}
	p := signedInAs(t, "codex")
	if !slices.Equal(provider.Fallbacks(p), []string{"claude/claude-opus-5-5"}) {
		t.Fatalf("codex falls back to %v", provider.Fallbacks(p))
	}
	s := turnstileOf(t, "codex", "claude")
	// a page that looks at the chain first waits for none, and leaves the
	// asking together to the first request
	release := provider.Unwaited()
	askChain(&p, "gpt-5.5", nil)
	release()
	if len(s.asked) != 0 {
		t.Fatalf("asked for %v while nobody waits", s.asked)
	}
	srv := New()
	var ids []string
	cs, _ := srv.plan(p, "gpt-5.5", provider.Responses)
	for _, c := range cs {
		ids = append(ids, c.p.ID)
	}
	if !slices.Contains(ids, "codex") || !slices.Contains(ids, "claude") {
		t.Fatalf("planned %v, want codex and claude", ids)
	}
	s.together(t)
}

// One that stops at its own accounts doesn't ask for its fallbacks'.
func TestCapStopAsksNoFallbacksAllowance(t *testing.T) {
	claudeBesideCodex(t)
	if err := provider.Save(provider.Provider{ID: "codex", Fallback: []string{"claude/claude-opus-5-5"}}); err != nil {
		t.Fatal(err)
	}
	p := signedInAs(t, "codex")
	p.CapStop = true
	s := turnstileOf(t, "codex")
	askChain(&p, "gpt-5.5", nil)
	if len(s.asked) != 0 {
		t.Fatalf("asked for %v ahead of a plan that may not reach its fallbacks", s.asked)
	}
}

// Image recognition left to magpie weighs every subscription that sees.
func TestAutoVisionAsksItsAllowancesTogether(t *testing.T) {
	claudeBesideCodex(t)
	saveSeeing(t, "codex", "gpt-6-luna")
	saveSeeing(t, "claude", "claude-haiku-5-5")
	s := turnstileOf(t, "codex", "claude")
	if r := seersRanked(nil); len(r) != 2 {
		t.Fatalf("seersRanked = %+v, want both subscriptions", r)
	}
	s.together(t)
}

// Only those a plan asks for are asked ahead of it: not one alone, whom
// the plan asks itself, not an account whose model is off, and nobody
// while the answer is for display, which waits for none.
func TestAskTogetherLeavesTheRest(t *testing.T) {
	one, two, three := allowanceOf("one", "m"), allowanceOf("two", "m"), allowanceOf("three", "off")
	relay := provider.Member{Provider: provider.Provider{ID: "relay", Key: "k"}, Model: "m"}
	for _, c := range []struct {
		name string
		ms   []provider.Member
		want []string
	}{
		{"one alone", []provider.Member{one, one, relay}, nil},
		{"with one whose model is off", []provider.Member{one, three}, nil},
		{"two and one whose model is off", []provider.Member{three, one, relay, two}, []string{"one", "two"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			if err := provider.SetDisabledModels([]string{"three/off"}); err != nil {
				t.Fatal(err)
			}
			s := turnstileOf(t, c.want...)
			askTogether(c.ms)
			if got := slices.Sorted(slices.Values(s.asked)); !slices.Equal(got, c.want) {
				t.Fatalf("asked for %v, want %v", got, c.want)
			}
		})
	}
	t.Run("for display", func(t *testing.T) {
		fresh(t)
		s := turnstileOf(t, "one", "two")
		defer provider.Unwaited()()
		askTogether([]provider.Member{one, two})
		if len(s.asked) != 0 {
			t.Fatalf("asked for %v while nobody waits", s.asked)
		}
	})
}
