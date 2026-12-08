package memory

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// bodyOf is a digest without its header: what allBudget holds.
func bodyOf(d string) string {
	if d == "" {
		return ""
	}
	return strings.SplitN(d, "\n\n", 3)[2]
}

// What confirms a memory notes its day once (#8875): a search returning
// it, the same text saved again, a second conversation, the tidy keeping
// it. The same day again adds nothing, and a conversation read again
// isn't one. The days are kept beside Used, never in the memory's file.
func TestReinforcedOncePerDay(t *testing.T) {
	at := fresh(t)
	m := save(t, "Deploys need the VPN", Fact, Global)
	if got := get(t, m.ID); len(got.Reinforced) != 0 {
		t.Fatalf("a new memory is reinforced already: %v", got.Reinforced)
	}
	file := readFile(t, mdOf(m.ID))
	day1 := localDay(*at)
	for range 3 {
		*at = at.Add(2 * time.Minute)
		if hits, err := Search(Query{Text: "VPN"}); err != nil || len(hits) != 1 {
			t.Fatalf("%v %v", hits, err)
		}
	}
	got := get(t, m.ID)
	if !slices.Equal(got.Reinforced, []string{day1}) || got.Uses != 3 {
		t.Fatalf("three searches in a day: %v, %d uses", got.Reinforced, got.Uses)
	}
	if readFile(t, mdOf(m.ID)) != file {
		t.Fatal("the memory's file was rewritten for a search")
	}
	*at = at.Add(24 * time.Hour)
	save(t, "deploys need the VPN.", Fact, Global) // the same text
	if got := get(t, m.ID); !slices.Equal(got.Reinforced, []string{day1, localDay(*at)}) {
		t.Fatalf("the same text saved the next day: %v", got.Reinforced)
	}

	// a conversation read again confirms nothing; another one does
	cand, k, g := Candidate, Preference, Global
	propose := func(session string) *Memory {
		t.Helper()
		text := "Uses pnpm for now."
		m, _, err := Save(Input{Text: &text, Kind: &k, Scope: &g, Status: &cand}, FromInferred, &Source{Agent: "codex", Session: session, Project: "github.com/a/" + session}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	p := propose("s1")
	*at = at.Add(24 * time.Hour)
	propose("s1")
	if got := get(t, p.ID); len(got.Reinforced) != 0 {
		t.Fatalf("a conversation read again reinforced it: %v", got.Reinforced)
	}
	propose("s2")
	if got := get(t, p.ID); got.Status != Active || !slices.Equal(got.Reinforced, []string{localDay(*at)}) {
		t.Fatalf("a second conversation: %s %v", got.Status, got.Reinforced)
	}

	// the tidy keeping the user's own as the one kept
	mine, _, err := Save(Input{Text: str("Deploy from main only"), Kind: str(Rule), Scope: str(Global)}, FromUser, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	dup := save(t, "Only main is deployed", Rule, Global)
	*at = at.Add(24 * time.Hour)
	if _, err := Tidy(Plan{Merges: []Merge{{IDs: []string{mine.ID, dup.ID}}}}); err != nil {
		t.Fatal(err)
	}
	if got := get(t, mine.ID); !slices.Equal(got.Reinforced, []string{localDay(*at)}) {
		t.Fatalf("kept by the tidy: %v", got.Reinforced)
	}
}

// The days kept are the last keepReinforced, in order.
func TestReinforcedDaysTrimmed(t *testing.T) {
	at := fresh(t)
	m := &Memory{}
	for i := range keepReinforced + 5 {
		reinforce(m, at.AddDate(0, 0, i))
		reinforce(m, at.AddDate(0, 0, i).Add(time.Hour))
	}
	if len(m.Reinforced) != keepReinforced || m.Reinforced[0] != localDay(at.AddDate(0, 0, 5)) || !slices.IsSorted(m.Reinforced) {
		t.Fatalf("kept %d days from %s", len(m.Reinforced), m.Reinforced[0])
	}
}

// A memory searches returned before days were kept starts from its Uses,
// so the upgrade doesn't put the most used last, and its first new day
// adds to that count instead of starting it again.
func TestOldUsesCarried(t *testing.T) {
	at := fresh(t)
	used := &Memory{Kind: Fact, Updated: at.AddDate(0, -1, 0), Uses: 20, Used: at.AddDate(0, 0, -2)}
	unused := &Memory{Kind: Fact, Updated: at.AddDate(0, -1, 0)}
	before := Strength(used, *at)
	if before <= Strength(unused, *at)+10 {
		t.Fatalf("20 uses count %.2f, none %.2f", before, Strength(unused, *at))
	}
	reinforce(used, *at)
	if used.Prior != 20 || !used.PriorAt.Equal(at.AddDate(0, 0, -2)) {
		t.Fatalf("started from %d at %v", used.Prior, used.PriorAt)
	}
	if after := Strength(used, *at); after <= before {
		t.Fatalf("reinforced, it went from %.2f to %.2f", before, after)
	}
}

// A new memory isn't buried under one that was popular long ago: what was
// reinforced lately counts more than what was reinforced half a year ago.
func TestNewMemoryNotBuried(t *testing.T) {
	at := fresh(t)
	stale := &Memory{Kind: Preference, Updated: at.AddDate(-1, 0, 0)}
	for i := range 40 {
		reinforce(stale, at.AddDate(0, -8, i))
	}
	young := &Memory{Kind: Preference, Updated: *at}
	lately := &Memory{Kind: Preference, Updated: at.AddDate(0, -2, 0)}
	for i := range 10 {
		reinforce(lately, at.AddDate(0, 0, -3*i))
	}
	s, f, l := Strength(stale, *at), Strength(young, *at), Strength(lately, *at)
	if !(l > f && f > s) {
		t.Fatalf("reinforced lately %.2f, just saved %.2f, popular long ago %.2f", l, f, s)
	}
}

// The digest keeps what searches and saves keep coming back to (#8875):
// of two facts of which only one fits, the one returned on more days stays,
// though the other changed later. Before, the later one did.
func TestDigestRanksByReinforcement(t *testing.T) {
	at := fresh(t)
	old := allBudget
	t.Cleanup(func() { allBudget = old })

	often := save(t, "Staging is at staging.internal:8443", Fact, Global)
	for range 5 {
		*at = at.Add(24 * time.Hour)
		if _, err := Search(Query{Text: "staging"}); err != nil {
			t.Fatal(err)
		}
	}
	*at = at.Add(time.Hour)
	save(t, "The office closes at seven", Fact, Global)
	allBudget = utf8.RuneCountInString("Facts:\n- "+often.Text) + 5
	if _, err := Publish(); err != nil {
		t.Fatal(err)
	}
	d, _ := Digest("codex")
	if !strings.Contains(d, often.Text) || strings.Contains(d, "office") {
		t.Fatalf("the digest:\n%s", bodyOf(d))
	}
}

// The parts are fitted together, not to a cap each (#8875): room a part
// doesn't use goes to another, so a project's memories can take more than
// 1500 characters and global ones more than 4000. The whole stays within
// what the parts could take before (a global part and one project's 5500,
// at most allBudget), measured with every heading, so no one's
// instructions grow. Before, each part stopped at its own cap however
// little the others took.
func TestDigestFitsTheWholeBudget(t *testing.T) {
	at := fresh(t)
	globals := []string{}
	for i := range 120 {
		*at = at.Add(time.Minute)
		text := fmt.Sprintf("Global fact %03d: %s", i, strings.Repeat("x", 80))
		save(t, text, Fact, Global)
		globals = append(globals, text)
	}
	roots := map[string]string{"small": t.TempDir(), "big": t.TempDir(), "third": t.TempDir()}
	saveIn := func(key, text string) {
		t.Helper()
		*at = at.Add(time.Minute)
		p := &Project{Key: "github.com/u/" + key, Name: key, Roots: []string{roots[key]}}
		if _, _, err := Save(Input{Text: str(text), Kind: str(Fact), Scope: str(ScopeOf(p))}, FromAgent, nil, p); err != nil {
			t.Fatal(err)
		}
	}
	saveIn("small", "The small project builds with make")
	took := func(texts []string, body string) (n int) {
		for _, s := range texts {
			if strings.Contains(body, "- "+s+"\n") || strings.HasSuffix(body, "- "+s) {
				n += utf8.RuneCountInString("- " + s)
			}
		}
		return n
	}

	// a global part and one small project's: the project leaves room
	if _, err := Publish(); err != nil {
		t.Fatal(err)
	}
	d, _ := Digest("codex")
	body := bodyOf(d)
	if n := utf8.RuneCountInString(body); n > 5500 || n < 5300 {
		t.Fatalf("one project: the body is %d characters, the room 5500", n)
	}
	if g := took(globals, body); g <= 4000 {
		t.Fatalf("one project: global memories took %d, held to their old 4000", g)
	}

	// three projects, one with much to say: the whole 8000
	big := []string{}
	for i := range 30 {
		text := fmt.Sprintf("Project fact %02d: %s", i, strings.Repeat("y", 80))
		saveIn("big", text)
		big = append(big, text)
	}
	saveIn("third", "The third project is archived")
	if _, err := Publish(); err != nil {
		t.Fatal(err)
	}
	d, _ = Digest("codex")
	body = bodyOf(d)
	if n := utf8.RuneCountInString(body); n > allBudget || n < allBudget-200 {
		t.Fatalf("three projects: the body is %d characters, the budget %d", n, allBudget)
	}
	if p := took(big, body); p <= 1500 {
		t.Fatalf("a project with much to say took %d, held to its old 1500:\n%s", p, body)
	}
	for _, s := range []string{"The small project builds with make", "The third project is archived"} {
		if !strings.Contains(body, s) {
			t.Fatalf("lacks %q", s)
		}
	}
}

// fit measures what it renders: whatever the memories, the digest is
// within allBudget, every memory in it is whole, and none left out would
// have fitted beside the ones taken (what fit counts is what is rendered).
func TestFitIsMeasured(t *testing.T) {
	at := fresh(t)
	old := allBudget
	t.Cleanup(func() { allBudget = old })
	r := rand.New(rand.NewPCG(1, 2))
	f := &file{Projects: map[string]*Project{
		"a": {Key: "a", Roots: []string{"/w/a", "/w/a2"}},
		"b": {Key: "b"},
	}}
	scopes := []string{Global, "project:a", "project:b", "agent:codex", "agent:claude"}
	for i := range 60 {
		m := &Memory{
			ID: fmt.Sprintf("m%02d", i), Text: fmt.Sprintf("m%02d %s", i, strings.Repeat("w", r.IntN(90))), Kind: Kinds[r.IntN(len(Kinds))],
			Scope: scopes[r.IntN(len(scopes))], Status: Active, Updated: at.Add(-time.Duration(r.IntN(1000)) * time.Hour),
			Pinned: r.IntN(10) == 0,
		}
		if r.IntN(3) == 0 {
			m.Text += "\n  second line"
		}
		if r.IntN(3) == 0 {
			m.Why = "because " + strings.Repeat("z", r.IntN(30))
		}
		f.Memories = append(f.Memories, m)
	}
	pool := ranked(f.Memories, *at)
	for _, budget := range []int{40, 150, 400, 900, 2500, 100000} {
		allBudget = budget
		for _, agent := range []string{"", "codex"} {
			for _, omitWhy := range []bool{false, true} {
				secs := fit(f, pool, agent, omitWhy)
				body := strings.Join(compose(f, secs, agent), "\n\n")
				// a global part, project a's and b's, and codex's own
				was := 4000 + 1500 + 1500
				if agent != "" {
					was += 1000
				}
				budget := min(budget, was)
				if n := utf8.RuneCountInString(body); n > budget {
					t.Fatalf("budget %d, %q: %d characters", budget, agent, n)
				}
				taken := map[*Memory]bool{}
				for _, m := range pool {
					if strings.Contains(secs[m.Scope], itemOf(m, omitWhy)) {
						taken[m] = true
					} else if strings.Contains(body, "- "+m.ID+" ") {
						t.Fatalf("budget %d: %s cut:\n%s", budget, m.ID, body)
					}
				}
				for _, m := range pool {
					if taken[m] || strings.HasPrefix(m.Scope, "agent:") && m.Scope != "agent:"+agent {
						continue
					}
					// left out: beside what was taken, it would be over
					items := map[string][]string{}
					for _, o := range pool {
						if o.Scope == m.Scope && (taken[o] || o == m) {
							items[o.Kind] = append(items[o.Kind], itemOf(o, omitWhy))
						}
					}
					with := maps.Clone(secs)
					with[m.Scope] = render(items)
					if n := utf8.RuneCountInString(strings.Join(compose(f, with, agent), "\n\n")); n <= budget {
						t.Fatalf("budget %d, %q: %s left out though it fits (%d)", budget, agent, m.ID, n)
					}
				}
			}
		}
	}
}

// A sync keeps the days of both copies, and they are no change to push.
func TestSyncKeepsReinforcedDays(t *testing.T) {
	at := fresh(t)
	m := save(t, "Deploys need the VPN", Fact, Global)
	a, b := *m, *m
	a.Reinforced = []string{"2026-11-01", "2026-11-03"}
	b.Reinforced = []string{"2026-11-02", "2026-11-03"}
	b.Prior, b.PriorAt = 7, at.AddDate(0, -1, 0)
	got := Combine(&Bundle{Memories: []*Memory{&a}}, &Bundle{Memories: []*Memory{&b}})
	if c := got.Memories[0]; !slices.Equal(c.Reinforced, []string{"2026-11-01", "2026-11-02", "2026-11-03"}) || c.Prior != 7 {
		t.Fatalf("combined: %v, prior %d", c.Reinforced, c.Prior)
	}
	plain := *m
	if (&Bundle{Memories: []*Memory{&a}}).Hash() != (&Bundle{Memories: []*Memory{&plain}}).Hash() {
		t.Fatal("days reinforced changed the sync's hash")
	}
}
