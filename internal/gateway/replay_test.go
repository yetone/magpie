package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// replayMembers are a/small and b/big as a group has them.
func replayMembers() []provider.Member {
	return []provider.Member{
		{ID: "a/small", Path: []string{"a/small"}, Provider: provider.Provider{ID: "a"}, Model: "small", At: 0},
		{ID: "b/big", Path: []string{"b/big"}, Provider: provider.Provider{ID: "b"}, Model: "big", At: 1},
	}
}

// pastRoute is a request the routing history kept: its agent, session,
// turn and prompt's length, with what else is set.
func pastRoute(at time.Time, session string, turn, tokens int) Route {
	return Route{Time: at, Agent: "claude", Session: session, Prompt: &Prompt{Tokens: tokens, Turns: turn}}
}

// A group run over past requests sends each where its rules would: long
// ones and those with an image to the big member, the rest to no rule —
// the group's routing, which in order is its first member.
func TestReplayCountsRulesAndFallback(t *testing.T) {
	g := provider.Group{ID: "g", Routing: provider.Ordered, Members: []string{"a/small", "b/big"}, Rules: []provider.Rule{
		{Use: "b/big", Tokens: 50_000},
		{Use: "b/big", Images: true},
	}}
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)
	img := pastRoute(at.Add(2*time.Minute), "s3", 1, 2_000)
	img.Prompt.Parts = []PromptPart{{Kind: PartFiles, Tokens: 1500, Items: []PromptItem{{Name: "image", Tag: "image", Tokens: 1500}}}}
	out := Replay(g, replayMembers(), []Route{
		pastRoute(at, "s1", 1, 3_000),
		pastRoute(at.Add(time.Minute), "s2", 1, 80_000),
		img,
	})
	if out.Requests != 3 || out.Fallback != 1 || out.FallbackTo != "a/small" {
		t.Fatalf("requests %d, fallback %d to %q; want 3, 1 to a/small", out.Requests, out.Fallback, out.FallbackTo)
	}
	if !slices.Equal(out.Members, []ReplayCount{{"b/big", 2}}) {
		t.Fatalf("members %+v, want b/big 2", out.Members)
	}
	// newest first: the image, by rule 2; the long one, by rule 1
	if r := out.Rows[0]; r.Rule != 2 || r.Use != "b/big" || !r.Images {
		t.Errorf("image row %+v, want rule 2 to b/big", r)
	}
	if r := out.Rows[1]; r.Rule != 1 || r.Use != "b/big" || r.Tokens != 80_000 {
		t.Errorf("long row %+v, want rule 1 to b/big", r)
	}
	if r := out.Rows[2]; r.Rule != 0 || r.Use != "" {
		t.Errorf("short row %+v, want no rule", r)
	}
}

// Within a turn a request goes where the turn's first did, as the gateway
// holds it (ruleFor): the agent's tool results growing the conversation
// past a rule's length don't move it. The next turn is looked at afresh.
func TestReplayHoldsTheTurn(t *testing.T) {
	g := provider.Group{ID: "g", Routing: provider.Ordered, Members: []string{"a/small", "b/big"}, Rules: []provider.Rule{{Use: "b/big", Tokens: 50_000}}}
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)
	out := Replay(g, replayMembers(), []Route{
		pastRoute(at, "s1", 1, 40_000),
		pastRoute(at.Add(time.Second), "s1", 1, 60_000), // a tool's result
		pastRoute(at.Add(time.Minute), "s1", 2, 61_000), // the user's next message
		pastRoute(at.Add(2*time.Minute), "s2", 1, 60_000),
	})
	rows := out.Rows
	slices.Reverse(rows)
	if rows[1].Rule != 0 || !rows[1].Held {
		t.Errorf("the turn's second request %+v, want held with no rule", rows[1])
	}
	if rows[2].Rule != 1 || rows[2].Held || rows[2].Use != "b/big" {
		t.Errorf("the next turn %+v, want rule 1 afresh", rows[2])
	}
	if rows[3].Rule != 1 || rows[3].Held {
		t.Errorf("another conversation %+v, want rule 1, not held", rows[3])
	}
	if out.Fallback != 2 || !slices.Equal(out.Members, []ReplayCount{{"b/big", 2}}) {
		t.Errorf("fallback %d, members %+v; want 2, b/big 2", out.Fallback, out.Members)
	}
	// a group no rule decides holds nothing: ruleFor returns nil for it
	g.Rules = nil
	for _, r := range Replay(g, replayMembers(), []Route{pastRoute(at, "s1", 1, 40_000), pastRoute(at.Add(time.Second), "s1", 1, 60_000)}).Rows {
		if r.Held {
			t.Errorf("%+v held in a group with no rules", r)
		}
	}
}

// An intent rule waits on the group's classifier, which a replay never
// asks: the row says it is decided as the request comes, by which model,
// among which intents — unless the classifier was asked among the same
// intents then, whose answer it goes by.
func TestReplayIntentWaitsOnClassifier(t *testing.T) {
	g := provider.Group{ID: "g", Routing: provider.Ordered, Classifier: "c/cls", Members: []string{"a/small", "b/big"}, Rules: []provider.Rule{
		{Use: "b/big", Intent: "hard"},
		{Use: "a/small", Intent: "easy"},
	}}
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)
	said := pastRoute(at.Add(time.Minute), "s2", 1, 5_000)
	said.Rule = &RuleHit{Tokens: 5_000, Classified: &Classified{By: "c/old", Intents: []string{"Easy", "hard"}, Intent: "hard"}}
	other := pastRoute(at.Add(2*time.Minute), "s3", 1, 5_000)
	other.Rule = &RuleHit{Tokens: 5_000, Classified: &Classified{By: "c/old", Intents: []string{"hard", "chat"}, Intent: "hard"}}
	failed := pastRoute(at.Add(3*time.Minute), "s4", 1, 5_000)
	failed.Rule = &RuleHit{Tokens: 5_000, Classified: &Classified{By: "c/old", Intents: []string{"hard", "easy"}, Intent: "easy", Fallback: "previous", Error: "timed out"}}
	out := Replay(g, replayMembers(), []Route{pastRoute(at, "s1", 1, 5_000), said, other, failed})
	rows := out.Rows
	slices.Reverse(rows)
	if r := rows[0]; r.Unsure != "intent" || r.By != "c/cls" || !slices.Equal(r.Intents, []string{"hard", "easy"}) || r.Use != "" {
		t.Errorf("unasked row %+v, want decided by c/cls among hard, easy", r)
	}
	if r := rows[1]; r.Unsure != "" || !r.Said || r.By != "c/old" || r.Use != "b/big" || r.Rule != 1 {
		t.Errorf("said row %+v, want rule 1 to b/big as c/old said", r)
	}
	if r := rows[2]; r.Unsure != "intent" {
		t.Errorf("asked among other intents %+v, want decided at request time", r)
	}
	if r := rows[3]; r.Unsure != "intent" {
		t.Errorf("an answer it couldn't give %+v, want decided at request time", r)
	}
	if out.Decided != 3 || out.Classifier != "c/cls" || !slices.Equal(out.Members, []ReplayCount{{"b/big", 1}}) {
		t.Errorf("decided %d by %q, members %+v; want 3 by c/cls, b/big 1", out.Decided, out.Classifier, out.Members)
	}
	// with no classifier, the gateway's intent is none: no intent rule
	// matches, and nothing waits
	g.Classifier = ""
	out = Replay(g, replayMembers(), []Route{pastRoute(at, "s1", 1, 5_000)})
	if out.Decided != 0 || out.Fallback != 1 {
		t.Errorf("no classifier: decided %d, fallback %d; want 0, 1", out.Decided, out.Fallback)
	}
}

// A condition on the words, which magpie doesn't keep, or a folder kept
// only by its last two names, leaves the row unsure of the rule that may
// send it — but not where the rest of the rule rules it out.
func TestReplayUnknownWordsAndFolder(t *testing.T) {
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)
	words := provider.Group{ID: "g", Routing: provider.Ordered, Members: []string{"a/small", "b/big"}, Rules: []provider.Rule{
		{Use: "b/big", Tokens: 50_000, Where: []provider.Cond{{Field: "message", Op: "contains", Value: "refactor"}}},
		{Use: "a/small", Where: []provider.Cond{{Field: "system", Op: "contains", Value: "title"}}},
	}}
	out := Replay(words, replayMembers(), []Route{pastRoute(at, "s1", 1, 80_000), pastRoute(at.Add(time.Minute), "s2", 1, 3_000)})
	rows := out.Rows
	slices.Reverse(rows)
	if r := rows[0]; r.Unsure != "words" || r.Rule != 1 {
		t.Errorf("long row %+v, want unsure of rule 1 by the words", r)
	}
	if r := rows[1]; r.Unsure != "words" || r.Rule != 2 {
		t.Errorf("short row %+v, want unsure of rule 2 (rule 1's length rules it out)", r)
	}
	if out.Unsure != 2 || out.Fallback != 0 {
		t.Errorf("unsure %d, fallback %d; want 2, 0", out.Unsure, out.Fallback)
	}

	byFolder := provider.Group{ID: "g", Routing: provider.Ordered, Members: []string{"a/small", "b/big"}, Rules: []provider.Rule{{Use: "b/big", Folders: []string{"/work/magpie"}}}}
	short := pastRoute(at, "s1", 1, 3_000)
	short.Folder = "work/magpie"
	full := pastRoute(at.Add(time.Minute), "s2", 1, 3_000)
	full.Folder = "work/magpie"
	full.Rule = &RuleHit{Tokens: 3_000, Folder: "/work/magpie"}
	none := pastRoute(at.Add(2*time.Minute), "s3", 1, 3_000)
	out = Replay(byFolder, replayMembers(), []Route{short, full, none})
	rows = out.Rows
	slices.Reverse(rows)
	if rows[0].Unsure != "folder" || rows[1].Unsure != "" || rows[1].Use != "b/big" || rows[2].Unsure != "" || rows[2].Use != "" {
		t.Errorf("folder rows %+v, want unsure, b/big by the kept folder, and no rule for none said", rows)
	}
}

// A rule whose member isn't served sends the request to the next it
// names, as applyRule does, and the row says which it named; a compaction
// passes over a member known to take less than it is long.
func TestReplayRuleMemberGoneAndCompactionFit(t *testing.T) {
	fresh(t)
	no := false
	for _, x := range []struct {
		id, model string
		ctx       int
	}{{"a", "small", 128_000}, {"b", "big", 1_000_000}} {
		if err := provider.Save(provider.Provider{ID: x.id, Name: x.id, Key: "k" + x.id, Models: []string{x.model}, Chat: "http://127.0.0.1:9/v1"}); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(x.id, "http://127.0.0.1:9/v1", []catalog.Model{{ID: x.model, Context: x.ctx, ImageInput: &no}}); err != nil {
			t.Fatal(err)
		}
	}
	g := provider.Group{ID: "g", Routing: provider.Ordered, Members: []string{"a/small", "b/big", "x/gone"}, Rules: []provider.Rule{
		{Use: "a/small", More: []string{"b/big"}, Compact: true},
		{Use: "x/gone", More: []string{"b/big"}, Tokens: 50_000},
	}}
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)
	compact := pastRoute(at, "s1", 3, 300_000)
	compact.Kind = KindCompact
	out := Replay(g, replayMembers(), []Route{compact, pastRoute(at.Add(time.Minute), "s2", 1, 60_000)})
	rows := out.Rows
	slices.Reverse(rows)
	if r := rows[0]; !r.Compact || r.Rule != 1 || r.Use != "b/big" || !slices.Equal(r.Small, []string{"a/small"}) {
		t.Errorf("compaction %+v, want rule 1 to b/big, a/small too small", r)
	}
	if r := rows[1]; r.Rule != 2 || r.Use != "b/big" || r.Named != "x/gone" {
		t.Errorf("long row %+v, want rule 2 to b/big, x/gone named", r)
	}
}

// A manual group's rules wait, as the gateway's do: every request goes to
// the member picked.
func TestReplayManual(t *testing.T) {
	g := provider.Group{ID: "g", Routing: provider.Manual, Pick: "b/big", Members: []string{"a/small", "b/big"}, Rules: []provider.Rule{{Use: "a/small", Tokens: 1}}}
	out := Replay(g, replayMembers(), []Route{pastRoute(time.Now(), "s1", 1, 3_000)})
	if out.Fallback != 1 || out.FallbackTo != "b/big" || len(out.Members) != 0 {
		t.Errorf("fallback %d to %q, members %+v; want 1 to b/big", out.Fallback, out.FallbackTo, out.Members)
	}
}

// The requests replayed are the history's latest, magpie's own work and
// its classifiers' asks left out; a group that had requests of its own
// is replayed on those.
func TestRecentRequests(t *testing.T) {
	fresh(t)
	dir := HistoryDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	write := func(day time.Time, rs ...Route) {
		var b []byte
		for _, r := range rs {
			line, _ := json.Marshal(r)
			b = append(append(b, line...), '\n')
		}
		if err := os.WriteFile(filepath.Join(dir, day.Format(dayForm)+".jsonl"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	yesterday := now.AddDate(0, 0, -1)
	own := pastRoute(yesterday, "s1", 1, 1_000)
	own.Group = &GroupRef{ID: "mine"}
	write(yesterday, own, pastRoute(yesterday.Add(time.Second), "s2", 1, 2_000))
	magpie := pastRoute(now, "s3", 1, 3_000)
	magpie.Agent = OwnAgent
	classifier := pastRoute(now.Add(time.Second), "s4", 1, 4_000)
	classifier.Kind = "routing"
	write(now, magpie, classifier, pastRoute(now.Add(2*time.Second), "s5", 1, 5_000), Route{Time: now, Agent: "claude"})

	rs, scope := RecentRequests("")
	var tokens []int
	for _, r := range rs {
		tokens = append(tokens, r.Prompt.Tokens)
	}
	if scope != "all" || !slices.Equal(tokens, []int{1_000, 2_000, 5_000}) {
		t.Errorf("all: %s %v, want all [1000 2000 5000]", scope, tokens)
	}
	rs, scope = RecentRequests("mine")
	if scope != "group" || len(rs) != 1 || rs[0].Prompt.Tokens != 1_000 {
		t.Errorf("mine: %s %d, want the group's one", scope, len(rs))
	}
	if _, scope = RecentRequests("other"); scope != "all" {
		t.Errorf("a group with none of its own: %s, want all", scope)
	}
}

// A member a pause rule holds for the request's agent is passed over for
// the next the rule names, as the gateway's PausedOut leaves it out; a
// request every member is paused for says so.
func TestReplayPaused(t *testing.T) {
	g := provider.Group{ID: "g", Routing: provider.Ordered, Members: []string{"a/small", "b/big"}, Rules: []provider.Rule{
		{Use: "a/small", Pause: true, Agents: []string{"codex"}},
		{Use: "a/small", More: []string{"b/big"}, Tokens: 50_000},
	}}
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)
	codex := pastRoute(at.Add(time.Minute), "s2", 1, 60_000)
	codex.Agent = "Codex"
	out := Replay(g, replayMembers(), []Route{pastRoute(at, "s1", 1, 60_000), codex})
	rows := out.Rows
	slices.Reverse(rows)
	if r := rows[0]; r.Use != "a/small" || r.Named != "" || r.Rule != 2 {
		t.Errorf("claude's %+v, want rule 2 to a/small", r)
	}
	if r := rows[1]; r.Use != "b/big" || r.Named != "a/small" || r.Rule != 2 {
		t.Errorf("codex's %+v, want rule 2 to b/big, a/small named", r)
	}
	g.Rules = append(g.Rules, provider.Rule{Use: "b/big", Pause: true, Agents: []string{"codex"}})
	out = Replay(g, replayMembers(), []Route{codex})
	if out.Paused != 1 || !out.Rows[0].Paused {
		t.Errorf("every member paused: %+v, want the row paused", out)
	}
}
