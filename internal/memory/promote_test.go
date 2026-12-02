package memory

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

func uses(t *testing.T, id string, n int) {
	t.Helper()
	if err := change(func(f *file) error { find(f, id).Uses = n; return nil }); err != nil {
		t.Fatal(err)
	}
}

func suggested(t *testing.T) []Suggestion {
	t.Helper()
	s, err := Suggest()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A memory learned in two projects is suggested to hold everywhere: the
// same text, or the same words in another order; one project's memories
// alone, or two short ones sharing words, are not.
func TestSuggestGlobalAcrossProjects(t *testing.T) {
	fresh(t)
	a := save(t, "Commits list explicit filenames, never git add -A.", Rule, "project:a")
	b := save(t, "commits list explicit filenames never git add -A", Rule, "project:b")
	c := save(t, "Never git add -A: commits list explicit filenames.", Rule, "project:c")
	save(t, "Builds run on mote.", Rule, "project:a")
	save(t, "Builds run on CI.", Rule, "project:b") // short, alike in words: another fact
	save(t, "Tests run with -race.", Rule, "project:a")
	save(t, "Tests run with -race.", Rule, "agent:codex")
	got := suggested(t)
	if len(got) != 1 || got[0].To != ToGlobal || !slices.Equal(got[0].Projects, []string{"a", "b", "c"}) {
		t.Fatalf("suggested %+v, want the one rule of three projects", got)
	}
	ids := slices.Sorted(slices.Values(got[0].IDs))
	if want := slices.Sorted(slices.Values([]string{a.ID, b.ID, c.ID})); !slices.Equal(ids, want) {
		t.Fatalf("ids %v, want %v", ids, want)
	}
}

// One project's memory whose sources were in another project's folder
// was learned in both.
func TestSuggestGlobalBySourceFolder(t *testing.T) {
	fresh(t)
	NoteProject(&Project{Key: "a", Name: "a", Roots: []string{"/src/a"}})
	NoteProject(&Project{Key: "b", Name: "b", Roots: []string{"/src/b"}})
	k, s := Preference, "project:a"
	text := "Replies are short."
	Save(Input{Text: &text, Kind: &k, Scope: &s}, FromAgent, &Source{Agent: "codex", Dir: "/src/a"}, nil)
	if got := suggested(t); len(got) != 0 {
		t.Fatalf("one project's: %+v", got)
	}
	Save(Input{Text: &text, Kind: &k, Scope: &s}, FromAgent, &Source{Agent: "codex", Dir: "/src/b/web"}, nil)
	if got := suggested(t); len(got) != 1 || !slices.Equal(got[0].Projects, []string{"a", "b"}) {
		t.Fatalf("suggested %+v, want it from a and b", got)
	}
}

// Taken, the one kept holds everywhere, carrying the others' sources and
// uses, and they are superseded by it; the user's own is the one kept,
// as written. It is the user's change, and isn't suggested again.
func TestPromoteKeepsTheUsersOwn(t *testing.T) {
	at := fresh(t)
	a := save(t, "Use pnpm, not npm.", Preference, "project:a")
	uses(t, a.ID, 4)
	text, k, s := "use pnpm, not npm", Preference, "project:b"
	b, _, _ := Save(Input{Text: &text, Kind: &k, Scope: &s}, FromUser, nil, nil)
	*at = at.Add(time.Hour)
	m, err := Promote([]string{a.ID, b.ID})
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != b.ID || m.Scope != Global || m.Text != "use pnpm, not npm" || m.Uses != 4 || !byUser(m) {
		t.Fatalf("kept %+v, want the user's own, global", m)
	}
	o, _ := Get(a.ID)
	if o.Status != Superseded || o.SupersededBy != b.ID {
		t.Fatalf("the other: %+v", o)
	}
	if got := suggested(t); len(got) != 0 {
		t.Fatalf("suggested again: %+v", got)
	}
	// a memory no longer in a project is no promotion
	if _, err := Promote([]string{a.ID}); err != ErrNotSuggested {
		t.Fatalf("promoted a superseded one: %v", err)
	}
}

// The same text global already: the project ones go into it.
func TestPromoteIntoTheGlobalOne(t *testing.T) {
	fresh(t)
	g := save(t, "Dates are ISO 8601.", Rule, Global)
	a := save(t, "Dates are ISO 8601.", Rule, "project:a")
	b := save(t, "Dates are ISO 8601.", Rule, "project:b")
	m, err := Promote([]string{a.ID, b.ID})
	if err != nil || m.ID != g.ID || m.Scope != Global {
		t.Fatalf("kept %+v, %v; want the global one", m, err)
	}
	for _, id := range []string{a.ID, b.ID} {
		if o, _ := Get(id); o.Status != Superseded || o.SupersededBy != g.ID || o.Scope == Global {
			t.Fatalf("%+v", o)
		}
	}
}

// A procedure searched for often is suggested as a skill until it is
// one, and a suggestion turned down stays down, on another computer too.
func TestSuggestSkillAndDecline(t *testing.T) {
	a, b, _ := twoComputers(t)
	a.use(t)
	p := save(t, "To release: tag, wait for the assets, then post.", Procedure, Global)
	r := save(t, "Never force-push main.", Rule, Global)
	uses(t, p.ID, skillUses-1)
	uses(t, r.ID, 50)
	if got := suggested(t); len(got) != 0 {
		t.Fatalf("suggested %+v before it was used enough", got)
	}
	uses(t, p.ID, skillUses)
	got := suggested(t)
	if len(got) != 1 || got[0].To != ToSkill || got[0].IDs[0] != p.ID || got[0].Uses != skillUses {
		t.Fatalf("suggested %+v, want the procedure", got)
	}
	if err := Decline(got[0].Key); err != nil {
		t.Fatal(err)
	}
	if got := suggested(t); len(got) != 0 {
		t.Fatalf("declined, still suggested: %+v", got)
	}
	carry(t, a, b)
	b.use(t)
	if got := suggested(t); len(got) != 0 {
		t.Fatalf("declined on a, suggested on b: %+v", got)
	}
	// made a skill: archived, noted, not suggested
	a.use(t)
	q := save(t, "To deploy the site: wrangler deploy, then curl it.", Procedure, Global)
	uses(t, q.ID, skillUses)
	if err := MadeSkill(q.ID, "deploy-site"); err != nil {
		t.Fatal(err)
	}
	if m, _ := Get(q.ID); m.Status != Archived || m.Skill != "deploy-site" {
		t.Fatalf("%+v", m)
	}
	if got := suggested(t); len(got) != 0 {
		t.Fatalf("a skill already, suggested: %+v", got)
	}
}

// Suggest compares only the pairs that share a rare word, not every pair
// (18,750 imported memories in use took minutes, ApocalypseYun on X):
// it joins the same memories every pair compared would, the same text
// and alike words, across random pools of few words and many.
func TestSuggestJoinsWhatEveryPairWould(t *testing.T) {
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 7))
		vocab := make([]string, 8+r.IntN(40))
		for i := range vocab {
			vocab[i] = fmt.Sprintf("w%d", i)
		}
		f := &file{}
		for i := range 200 + r.IntN(200) {
			var text string
			if i > 0 && r.IntN(6) == 0 { // the same text, written another way
				text = strings.ToUpper(f.Memories[r.IntN(i)].Text) + "."
			} else {
				ws := make([]string, 3+r.IntN(10))
				for k := range ws {
					ws[k] = vocab[r.IntN(len(vocab))]
				}
				text = strings.Join(ws, " ")
			}
			st := Active
			if r.IntN(8) == 0 {
				st = Candidate
			}
			sc := fmt.Sprintf("project:p%d", r.IntN(4))
			if r.IntN(10) == 0 {
				sc = Global
			}
			f.Memories = append(f.Memories, &Memory{ID: fmt.Sprintf("m%d", i), Text: text, Scope: sc, Status: st})
		}
		var want [][]string
		for _, g := range everyPair(f) {
			ps := map[string]bool{}
			var ids []string
			for _, m := range g {
				ps[m.Scope] = true
				ids = append(ids, m.ID)
			}
			if len(ps) >= 2 {
				want = append(want, slices.Sorted(slices.Values(ids)))
			}
		}
		var got [][]string
		for _, s := range globalSuggestions(f) {
			got = append(got, slices.Sorted(slices.Values(s.IDs)))
		}
		order := func(a, b []string) int { return strings.Compare(strings.Join(a, ","), strings.Join(b, ",")) }
		slices.SortFunc(want, order)
		slices.SortFunc(got, order)
		if !slices.EqualFunc(got, want, slices.Equal) {
			t.Fatalf("seed %d: joined %v, every pair compared joins %v", seed, got, want)
		}
		if seed == 0 && len(want) == 0 {
			t.Fatal("no pool to join")
		}
	}
}

// The groups kept between reads follow a change: a memory edited to
// say something else is no longer suggested with the one it matched,
// and edited back it is again.
func TestSuggestFollowsAnEdit(t *testing.T) {
	fresh(t)
	save(t, "Commits list explicit filenames, never git add -A.", Rule, "project:a")
	b := save(t, "commits list explicit filenames never git add -A", Rule, "project:b")
	if got := suggested(t); len(got) != 1 {
		t.Fatalf("suggested %+v, want one", got)
	}
	for _, text := range []string{"Releases are tagged from main only.", "commits list explicit filenames never git add -A"} {
		if _, err := Edit(b.ID, Input{Text: &text}, true); err != nil {
			t.Fatal(err)
		}
		if got, want := len(suggested(t)), map[bool]int{true: 1, false: 0}[strings.HasPrefix(text, "commits")]; got != want {
			t.Fatalf("after %q: %d suggested, want %d", text, got, want)
		}
	}
}

// everyPair is the project memories in use joined as Suggest did before
// it filtered: every pair compared.
func everyPair(f *file) map[int][]*Memory {
	var pool []*Memory
	for _, m := range f.Memories {
		if m.Status == Active && projectOfScope(m.Scope) != "" {
			pool = append(pool, m)
		}
	}
	up := make([]int, len(pool))
	for i := range up {
		up[i] = i
	}
	root := func(i int) int {
		for up[i] != i {
			i = up[i]
		}
		return i
	}
	words := make([][]string, len(pool))
	for i, m := range pool {
		w := Words(m.Text)
		slices.Sort(w)
		words[i] = slices.Compact(w)
	}
	for i := range pool {
		for j := i + 1; j < len(pool); j++ {
			if pool[i].Scope != pool[j].Scope && (norm(pool[i].Text) == norm(pool[j].Text) || sameWords(words[i], words[j])) {
				up[root(j)] = root(i)
			}
		}
	}
	groups := map[int][]*Memory{}
	for i, m := range pool {
		groups[root(i)] = append(groups[root(i)], m)
	}
	return groups
}
