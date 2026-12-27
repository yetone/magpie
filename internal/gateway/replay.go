package gateway

// Replay is the routing groups page's "Try on recent requests"
// (sunruichao on X): a group, drafted or saved, run over the user's own
// recent requests as the routing history kept them, to show which member
// each would go to first and which would fall to the group's routing
// with no rule to send it. It decides each with the gateway's own pieces
// — the pauses (provider.PausedOut), the rules' order and the intents
// they wait on (provider.Intents, provider.MatchRule, provider.ThenUses),
// a compaction's fit (compactFit) and a turn outgrowing its model
// (outgrown) — and asks nobody: no vendor, no classifier. What a kept
// route can't say is said, not guessed: an intent the group's classifier
// would decide as the turn comes (unless it said so of the same choice
// then), a condition on the words, which magpie doesn't keep, and a
// folder kept only by its last two names. Rests, limits and a
// conversation's cache are the moment's, and can still move a request.

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// replayMax is how many recent requests a replay looks at, and
// replayDays how many days back of the history it reads for them.
const (
	replayMax  = 300
	replayDays = 7
)

// ReplayRow is one past request, and where the group would send it.
type ReplayRow struct {
	Time    time.Time `json:"time"`
	Agent   string    `json:"agent"`
	Tokens  int       `json:"tokens"`
	Images  bool      `json:"images,omitempty"`
	Effort  string    `json:"effort,omitempty"` // as the agent asked: a level, "on", or "none"
	Compact bool      `json:"compact,omitempty"`
	Sub     bool      `json:"sub,omitempty"` // a subagent's
	// Rule: the rule, from 1, it goes by; 0 for none, the group's routing
	// deciding
	Rule int `json:"rule,omitempty"`
	// Use: the member it goes to first, by the rule; "" when no rule sends
	// it, or the members the rule names are paused or gone (Named)
	Use string `json:"use,omitempty"`
	// Named: the member the rule names, where the request goes elsewhere
	// as it is paused at the request's time or no longer served
	Named string `json:"named,omitempty"`
	// Held: within a turn, kept where the turn's first request went, as
	// the gateway keeps it; Grown, moved as it outgrew that model
	Held  bool `json:"held,omitempty"`
	Grown bool `json:"grown,omitempty"`
	// Small: members the rule names that take less than the compaction is
	// long, passed over
	Small []string `json:"small,omitempty"`
	// Unsure: what the row's member waits on that a kept route doesn't
	// say: "intent", the classifier (By) decides as the turn comes among
	// Intents; "words", a condition on the words, which magpie doesn't
	// keep; "folder", a rule by folder, the folder kept only in short.
	// Rule then is the first rule that may send it.
	Unsure  string   `json:"unsure,omitempty"`
	Intents []string `json:"intents,omitempty"`
	By      string   `json:"by,omitempty"`
	// Said: the intent the classifier (By) said the turn was then, asked
	// among the same intents, which the row goes by
	Said bool `json:"said,omitempty"`
	// Paused: every member paused at its time: turned away
	Paused bool `json:"paused,omitempty"`
}

// ReplayCount is how many requests a member would be sent first.
type ReplayCount struct {
	Member string `json:"member"`
	N      int    `json:"n"`
}

// ReplayResult is a replay: its counts, then its rows, newest first.
type ReplayResult struct {
	Requests int `json:"requests"`
	// Scope: "group", the requests the group itself had; "all", every
	// recent request
	Scope   string        `json:"scope"`
	Members []ReplayCount `json:"members"` // most first
	// Fallback: the requests no rule sends, which the group's routing
	// (Routing) spreads; FallbackTo, the member they go to first where
	// that is known now (in order, or the one picked)
	Fallback   int    `json:"fallback"`
	FallbackTo string `json:"fallbackTo,omitempty"`
	Routing    string `json:"routing"`
	// Decided: the requests the classifier decides as they come
	Decided    int    `json:"decided,omitempty"`
	Classifier string `json:"classifier,omitempty"`
	// Unsure: the requests a condition on the words or the folder decides
	Unsure int         `json:"unsure,omitempty"`
	Paused int         `json:"paused,omitempty"`
	Rows   []ReplayRow `json:"rows"`
}

// replayableRoute is a route a replay looks at: an agent's request, not
// magpie's own work nor a classifier's ask, with a prompt it knows the
// length of.
func replayableRoute(r Route) bool {
	if r.Agent == OwnAgent || r.Agent == RouterAgent || r.Kind == "routing" {
		return false
	}
	return r.Rule != nil && r.Rule.Tokens > 0 || r.Prompt != nil && r.Prompt.Tokens > 0
}

// RecentRequests are the latest replayMax requests the routing history
// has from the last replayDays days, oldest first: those the group id
// had, when it had any, else every one (scope says which).
func RecentRequests(group string) (routes []Route, scope string) {
	var all, own []Route
	days, _, _ := History("")
	for i, d := range days {
		if i >= replayDays || len(own) >= replayMax {
			break
		}
		_, rs, _ := History(d.Day)
		var a, o []Route
		for _, r := range rs {
			if !replayableRoute(r) {
				continue
			}
			a = append(a, r)
			if group != "" && r.Group != nil && r.Group.ID == group {
				o = append(o, r)
			}
		}
		if len(all) < replayMax {
			all = append(a, all...)
		}
		own = append(o, own...)
	}
	if len(own) > 0 {
		return own[max(0, len(own)-replayMax):], "group"
	}
	return all[max(0, len(all)-replayMax):], "all"
}

// Replay runs g, with its members ms (provider.MembersOf), over routes,
// oldest first.
func Replay(g provider.Group, ms []provider.Member, routes []Route) ReplayResult {
	g = g.Live() // a manual group's rules wait, as the gateway's do
	out := ReplayResult{Routing: g.Routing, Rows: []ReplayRow{}, Members: []ReplayCount{}}
	if cls := g.Classifiers(); len(cls) > 0 {
		out.Classifier = cls[0]
	}
	ctx := memberContexts(ms)
	// a conversation's turn, and the row its first request made
	type turn struct {
		n   int
		row ReplayRow
		hit *RuleHit
	}
	turns := map[string]turn{}
	counts := map[string]int{}
	for _, r := range routes {
		r = r.NamedLevels() // as the rules read Codex's Persistent live
		q, folderKnown := replayAsk(r)
		row := ReplayRow{Time: r.Time, Agent: r.Agent, Tokens: q.Tokens, Images: q.Images, Effort: r.Effort, Compact: q.Compact, Sub: q.Subagent}
		if row.Effort == "" && q.Thinking {
			row.Effort = "on"
		}
		// the pauses at its time, as the gateway reads them before the
		// rules; one by folder needs the folder, and one with an amount
		// is let be, as what was used by then isn't known here
		folder := ""
		if provider.PausesByFolder(g, ms) {
			if !folderKnown {
				row.Unsure = "folder"
			}
			folder = q.Folder
		}
		live, _ := provider.PausedOut(g, ms, strings.ToLower(r.Agent), folder, r.Time, nil)
		if len(live) == 0 && len(ms) > 0 {
			row.Paused = true
			out.Paused++
			out.Rows = append(out.Rows, row)
			continue
		}
		key := replayConv(r)
		var hit *RuleHit
		if t, ok := turns[key]; ok && key != "" && !q.Compact && r.Prompt != nil && t.n == r.Prompt.Turns && t.n > 0 {
			// the same turn: where its first request went, unless it has
			// outgrown that model
			row.Rule, row.Unsure, row.Intents, row.By, row.Said = t.row.Rule, cmp.Or(t.row.Unsure, row.Unsure), t.row.Intents, t.row.By, t.row.Said
			row.Held = g.Ruled() // ruleFor holds nothing for a group no rule decides
			hit = t.hit
			if hit != nil && row.Unsure == "" {
				if grown, ok := outgrown(g, ctx, hit, q); ok {
					hit, row.Held, row.Grown = grown, false, true
					row.Rule = hit.N
				}
			}
		} else {
			hit = replayRule(g, ctx, r, q, folderKnown, &row)
			if key != "" && !q.Compact && r.Prompt != nil {
				turns[key] = turn{n: r.Prompt.Turns, row: row, hit: hit}
			}
		}
		if hit != nil && hit.Use != "" && row.Unsure == "" {
			// the first of the rule's members, and the rules' after it
			// that match too, that is served and not paused (applyRule)
			for _, id := range append(hit.uses(), provider.ThenUses(g.Rules, q, hit.N, hit.uses())...) {
				if len(membersNamed(id, live)) > 0 {
					row.Use = id
					break
				}
			}
			if row.Use != hit.Use {
				row.Named = hit.Use
			}
			row.Small = hit.Small
		}
		switch {
		case row.Unsure == "intent":
			out.Decided++
		case row.Unsure != "":
			out.Unsure++
		case row.Use != "":
			counts[row.Use]++
		default:
			out.Fallback++
		}
		out.Rows = append(out.Rows, row)
	}
	out.Requests = len(out.Rows)
	for _, id := range g.Members {
		if n := counts[id]; n > 0 {
			out.Members = append(out.Members, ReplayCount{id, n})
			delete(counts, id)
		}
	}
	for id, n := range counts { // a member a nested group has, named by a rule
		out.Members = append(out.Members, ReplayCount{id, n})
	}
	slices.SortStableFunc(out.Members, func(a, b ReplayCount) int { return b.N - a.N })
	switch g.Routing {
	case provider.Manual:
		out.FallbackTo = g.Picked()
	case provider.Ordered:
		if ms, _ := provider.RuleOnlyOut(g, ms, provider.NoRules); len(ms) > 0 && len(ms[0].Path) > 0 {
			out.FallbackTo = ms[0].Path[0]
		}
	}
	slices.Reverse(out.Rows)
	return out
}

// replayRule is the rule a past request at its turn's start goes by, as
// ruleFor decides it — the classifier not asked: an intent it would decide
// is said in row (Unsure "intent"), unless it decided it among the same
// intents then (row.Said). nil when no rule sends it, or row says what it
// waits on.
func replayRule(g provider.Group, ctx map[string]int, r Route, q provider.RuleRequest, folderKnown bool, row *ReplayRow) *RuleHit {
	if !g.Ruled() {
		return nil
	}
	hit := &RuleHit{Tokens: q.Tokens, Images: q.Images, Folder: q.Folder}
	if q.Compact && slices.ContainsFunc(g.Rules, func(r provider.Rule) bool { return r.Compact }) {
		hit.Compact = true
		if n := unknownBefore(g.Rules, q, len(g.Rules), folderKnown); n != nil {
			row.Unsure, row.Rule = n.why, n.rule
			return nil
		}
		compactFit(g.Rules, ctx, q, hit)
		row.Rule = hit.N
		return hit
	}
	q.Compact = false
	if intents := provider.Intents(g.Rules, q); len(intents) > 0 && len(g.Classifiers()) > 0 {
		said, by, ok := saidThen(r, intents)
		if !ok {
			row.Unsure, row.Intents, row.By = "intent", intents, g.Classifiers()[0]
			return nil
		}
		q.Intent, row.Said, row.By, row.Intents = said, true, by, intents
	}
	i := provider.MatchRule(g.Rules, q)
	upTo := i
	if i < 0 {
		upTo = len(g.Rules) - 1
	}
	if n := unknownBefore(g.Rules, q, upTo+1, folderKnown); n != nil {
		row.Unsure, row.Rule = n.why, n.rule
		return nil
	}
	if i < 0 {
		return nil
	}
	hit.N, hit.Use, hit.More, hit.When = i+1, g.Rules[i].Use, g.Rules[i].More, g.Rules[i].Conditions()
	row.Rule = hit.N
	return hit
}

// unknown is a rule a past request may match on what its route doesn't
// keep.
type unknown struct {
	rule int // from 1
	why  string
}

// unknownBefore is the first of rules[:n] q may match on what its route
// doesn't keep: a condition on the words, or a folder known only in
// short; nil when what is kept decides it. Such a rule may match when
// the rest of it does, or it has no condition besides those.
func unknownBefore(rules []provider.Rule, q provider.RuleRequest, n int, folderKnown bool) *unknown {
	for i, r := range rules[:min(n, len(rules))] {
		if r.Pause {
			continue
		}
		why := ""
		rest := r
		if slices.ContainsFunc(r.Where, func(c provider.Cond) bool { return provider.TextField(c.Field) }) {
			why = "words"
			rest.Where = slices.DeleteFunc(slices.Clone(r.Where), func(c provider.Cond) bool { return provider.TextField(c.Field) })
		}
		if !folderKnown && r.ByFolder() {
			why = cmp.Or(why, "folder")
			rest.Folders, rest.ExceptFolders = nil, nil
		}
		if why == "" {
			continue
		}
		if len(rest.Conditions()) == 0 && (r.Intent == "" || strings.EqualFold(r.Intent, q.Intent)) || rest.Matches(q) {
			return &unknown{i + 1, why}
		}
	}
	return nil
}

// saidThen is the intent the group's classifier said a past turn was,
// when it was asked among the same intents (the route's own group's
// rules, or a group's in it), and answered.
func saidThen(r Route, intents []string) (intent, by string, ok bool) {
	hits := []*RuleHit{r.Rule}
	for _, n := range r.Nested {
		hits = append(hits, n.Rule)
	}
	same := func(a []string) bool {
		return len(a) == len(intents) && !slices.ContainsFunc(a, func(s string) bool {
			return !slices.ContainsFunc(intents, func(t string) bool { return strings.EqualFold(s, t) })
		})
	}
	for _, h := range hits {
		if h == nil || h.Classified == nil {
			continue
		}
		c := h.Classified
		if c.Error != "" || c.Fallback != "" || !same(c.Intents) {
			continue
		}
		return c.Intent, c.By, true
	}
	return "", "", false
}

// replayConv is the conversation a past request's turn is held in: its
// agent, session or conversation, and subagent; "" when it has none.
func replayConv(r Route) string {
	if r.Session == "" && r.Conv == "" {
		return ""
	}
	return r.Agent + "|" + r.Session + "|" + r.Conv + "|" + r.Sub + "|" + r.SubagentID
}

// replayAsk is a past request as a group's rules read it (ruleFor's q),
// from what its route kept: the rules' own record of it where its group
// had rules, else its prompt. folderKnown is whether its folder is known
// in full: kept only in short (Route.Folder), it isn't.
func replayAsk(r Route) (q provider.RuleRequest, folderKnown bool) {
	q.Agent, q.At = r.Agent, r.Time
	raw := strings.TrimSpace(r.Effort)
	q.Effort = effortOf(raw)
	q.Thinking = q.Effort != ""
	q.Off = strings.EqualFold(raw, "none")
	q.Subagent = r.Sub != "" || r.Agent == "codex" && usage.PurposeOf(r.Kind) == "kind:collab_spawn"
	q.Compact = r.Kind == KindCompact
	if p := r.Prompt; p != nil {
		q.Tokens = p.Tokens
		for _, part := range p.Parts {
			if slices.ContainsFunc(part.Items, func(it PromptItem) bool { return it.Tag == "image" }) {
				q.Images = true
			}
		}
	}
	folderKnown = r.Folder == ""
	if h := r.Rule; h != nil {
		q.Tokens = cmp.Or(h.Tokens, q.Tokens)
		q.Images = q.Images || h.Images
		q.Compact = q.Compact || h.Compact
		if h.Effort == "on" {
			q.Thinking = true
		}
		if h.Folder != "" {
			q.Folder, folderKnown = h.Folder, true
		}
	}
	return q, folderKnown
}
