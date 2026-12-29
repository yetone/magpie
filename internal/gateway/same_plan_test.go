package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

const astra = "gpt-6.3-astra"

// astraPool signs Codex in to accounts, of which one is at its usage limit
// and alone in having GPT-6.3 Astra on its own list.
func astraPool(t *testing.T, accounts ...string) *chatgptPool {
	t.Helper()
	own := map[string][]string{}
	for _, a := range accounts {
		name, _, _ := strings.Cut(a, " ")
		own[name] = []string{"gpt-6-sol", "gpt-6-luna"}
	}
	own["one"] = append(own["one"], astra)
	f := codexPoolOwn(t, own, accounts...)
	f.set(func() { f.spent = map[string]bool{"one": true} })
	return f
}

// Kautism on Discord: two ChatGPT Plus accounts, the first at its limit,
// the second with its allowance left but without GPT-6.3 Astra on its own
// list. The second was never asked, "its plan doesn't include the model".
func TestCodexSamePlanAskedWhenTheListingAccountIsSpent(t *testing.T) {
	f := astraPool(t, "one plus", "two plus")
	f.set(func() { f.serves["two"][astra] = true })
	s := New()
	if rec := askCodex(s, "codex/"+astra); rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body)
	}
	if got, want := f.tried(), "one:"+astra+",two:"+astra; got != want {
		t.Fatalf("tried %s, want %s", got, want)
	}
	// the first rests at its limit: the next goes to the second at once
	if rec := askCodex(s, "codex/"+astra); rec.Code != 200 {
		t.Fatalf("the next was answered %d: %s", rec.Code, rec.Body)
	}
	if got, want := f.tried(), "two:"+astra; got != want {
		t.Fatalf("the next tried %s, want %s", got, want)
	}
}

// The account that lists the model is asked first while it can answer.
func TestCodexSamePlanWaitsBehindTheListingAccount(t *testing.T) {
	f := astraPool(t, "two plus", "one plus")
	f.set(func() { f.spent["one"], f.serves["two"][astra] = false, true })
	if rec := askCodex(New(), "codex/"+astra); rec.Code != 200 {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body)
	}
	if got, want := f.tried(), "one:"+astra; got != want {
		t.Fatalf("tried %s, want %s", got, want)
	}
}

// A second account that turns the model down is asked once, not at every
// request, and the agent is told of the limit, not of its refusal. (The
// first rests at its limit at the next request.)
func TestCodexSamePlanThatRefusesIsAskedOnce(t *testing.T) {
	f := astraPool(t, "one plus", "two plus")
	s := New()
	for i, want := range []string{"one:" + astra + ",two:" + astra, ""} {
		rec := askCodex(s, "codex/"+astra)
		if rec.Code != 429 || strings.Contains(rec.Body.String(), "not supported") {
			t.Errorf("request %d answered %d: %s", i+1, rec.Code, rec.Body)
		}
		if got := f.tried(); got != want {
			t.Errorf("request %d tried %s, want %s", i+1, got, want)
		}
	}
}

// So it is when the account at its limit rests already, and the second
// turns the model down later on.
func TestCodexSamePlanRefusesWhileTheListingAccountRests(t *testing.T) {
	f := astraPool(t, "one plus", "two plus")
	f.set(func() { f.serves["two"][astra] = true })
	s := New()
	if rec := askCodex(s, "codex/"+astra); rec.Code != 200 {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body)
	}
	f.set(func() { f.serves["two"][astra] = false })
	f.tried()
	rec := askCodex(s, "codex/"+astra)
	if got := f.tried(); !strings.HasPrefix(got, "two:"+astra) {
		t.Errorf("tried %s", got)
	}
	if rec.Code != 429 || strings.Contains(rec.Body.String(), "not supported") {
		t.Errorf("answered %d: %s", rec.Code, rec.Body)
	}
}

// An account on another plan isn't asked: its list is what its plan has.
func TestCodexSamePlanIsNotAnotherPlan(t *testing.T) {
	f := astraPool(t, "one plus", "two free")
	f.set(func() { f.serves["two"][astra] = true })
	if rec := askCodex(New(), "codex/"+astra); rec.Code != 429 {
		t.Errorf("answered %d: %s", rec.Code, rec.Body)
	}
	if got, want := f.tried(), "one:"+astra; got != want {
		t.Errorf("tried %s, want %s", got, want)
	}
}

// In a group too, whatever its routing: in order, before the group's next
// model.
func TestCodexSamePlanInAGroup(t *testing.T) {
	for _, routing := range []string{provider.Ordered, "", provider.Weighted} {
		t.Run("routing "+routing, func(t *testing.T) {
			f := astraPool(t, "one plus", "two plus")
			f.set(func() { f.serves["two"][astra] = true })
			g := provider.Group{ID: "work", Name: "Work", Routing: routing, Members: []string{"codex/" + astra}}
			want := "one:" + astra + ",two:" + astra
			if routing == provider.Ordered {
				g.Members = append(g.Members, "codex/gpt-6-luna")
			}
			if err := provider.SaveGroup(g); err != nil {
				t.Fatal(err)
			}
			if rec := askCodex(New(), "group/work"); rec.Code != 200 {
				t.Fatalf("answered %d: %s", rec.Code, rec.Body)
			}
			if got := f.tried(); got != want {
				t.Fatalf("tried %s, want %s", got, want)
			}
		})
	}
}
