package provider

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// A draft is a routing group a model makes of the user's own models from
// what the user says they want, in their words (owner, 12-04: users find
// the group editor hard; "写代码用最强的，简单问题用便宜的" should be
// enough). The model is given the models there are and what a group can
// say, and answers with a group; the group is checked by the rules a
// saved one is (CheckGroup), and when it is refused the model is told why
// and asked again. Nothing is saved: the user is shown the draft, and
// saves it themselves.

// DraftTries is how many answers a draft asks the model for at most: the
// first, and one more for each refused, with why.
const DraftTries = 3

// DraftAsk is what a draft is made from.
type DraftAsk struct {
	// Text is what the user wants, in their words.
	Text string `json:"text"`
	// Lang is the language the user reads (the GUI's: "zh", "en" …): the
	// group's name, summary and roles are written in it.
	Lang string `json:"lang,omitempty"`
	// Zone is the user's time zone (IANA), for a rule of hours.
	Zone string `json:"zone,omitempty"`
	// Before is the draft being changed, or the saved group (Smart edit),
	// when Text is a change to it ("cheaper", "add Kimi") rather than a
	// new ask. The draft keeps its id.
	Before *Group `json:"before,omitempty"`
	// Agents are the agents a rule may name, as id and name.
	Agents [][2]string `json:"-"`
	// Step, when set, hears each ask as it starts, by its number from 1:
	// past 1, the answer before it was refused and the model is asked
	// again (the GUI says so while it waits).
	Step func(try int) `json:"-"`
}

// Draft is a drafted group, as the user is shown it before saving.
type Draft struct {
	// Group as CheckGroup cleans it, with a name and id no group has.
	Group Group `json:"group"`
	// Summary says in a sentence or two how the group routes, in the
	// user's language.
	Summary string `json:"summary"`
	// Roles are what each member is there for, in a few words.
	Roles map[string]string `json:"roles,omitempty"`
	// Unmet are what the user asked that these models can't do.
	Unmet []string `json:"unmet,omitempty"`
	// Tries is how many answers it took.
	Tries int `json:"tries"`
}

// DraftAnswer is what the model answers with.
type DraftAnswer struct {
	Name string `json:"name"`
	// ID is the group's id in English words: a name in Chinese makes none
	ID         string             `json:"id,omitempty"`
	Summary    string             `json:"summary"`
	Members    []string           `json:"members"`
	Routing    string             `json:"routing,omitempty"`
	Weights    map[string]float64 `json:"weights,omitempty"`
	Rules      []Rule             `json:"rules,omitempty"`
	Classifier string             `json:"classifier,omitempty"`
	Roles      map[string]string  `json:"roles,omitempty"`
	Unmet      []string           `json:"unmet,omitempty"`
}

// ErrDraftNoModels is the error of a draft with no model to make it of.
var ErrDraftNoModels = errors.New("no model to make a group of: add a provider first")

// draftMost is how many models the model is shown at most; past it, a
// provider with many (a router's hundreds) shows its strongest and those
// the user's words name.
const (
	draftMost        = 160
	draftPerProvider = 12
)

// draftModels are the models a draft may be made of: templateModels,
// strongest first, cut to draftMost as draftMost says.
func draftModels(text string) []rated {
	ms := strongest(templateModels())
	return cutDraftModels(slices.DeleteFunc(ms, func(m rated) bool { return m.e.Provider == nil || m.e.Provider.DecideOnly() }), text)
}

// cutDraftModels is ms, strongest first, cut as draftModels says.
func cutDraftModels(ms []rated, text string) []rated {
	if len(ms) <= draftMost {
		return ms
	}
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '.' && r != '-'
	})
	named := func(m rated) bool {
		id := strings.ToLower(m.e.ID + " " + m.e.Name)
		for _, w := range words {
			if len(w) >= 3 && strings.Contains(id, w) {
				return true
			}
		}
		return false
	}
	per := map[string]int{}
	var out []rated
	for _, m := range ms {
		pid := m.e.Provider.ID
		if per[pid] < draftPerProvider || named(m) {
			per[pid]++
			out = append(out, m)
		}
	}
	if len(out) > draftMost {
		out = out[:draftMost]
	}
	return out
}

// draftSystem is what the model is told a group is and how to answer.
const draftSystem = `You make a routing group for magpie, a local LLM gateway. An agent (Claude Code, Codex, …) picks the group as if it were one model; magpie sends each request to one of the group's members.

How a group routes:
- "members": the models, in order. The first is the default; when one fails (rate limit, quota used up, error) the next is asked, so the agent never sees the error.
- "routing" picks the order members are tried in for each request:
  "" (smart, the default: the account whose quota resets soonest first, then fall back),
  "order" (the first always, the next only when it fails),
  "rotate" (each request to the next member in turn),
  "usage" (the member with most quota left first),
  "weight" (spread by "weights", e.g. {"a/x":3,"b/y":1}),
  "cheap" (the cheapest member by price first),
  "fast" (the fastest lately first),
  "free" (free quota first),
  "expiring" (free quota that expires soonest first),
  "fit" (the member with the smallest context window that holds the request).
- "rules" send matching requests to a member first, before the group's order; the first rule that matches decides. Each rule has "use" (a member), optional "more" (further members to try, in order), and conditions, all of which must hold:
  "intent": a short description of the kind of user message ("a quick question", "writing or fixing tests"); a small "classifier" model judges each turn's first message. Intents need "classifier".
  "compact": true for the agent compacting its conversation (summarising it).
  "images": true for a request with an image.
  "effort": the agent asked for at least this reasoning level ("low","medium","high","xhigh","max", or "on").
  "tokens": the request is at least this many tokens long.
  "agents": request from these agents (ids below).
  "time": {"from":"HH:MM","to":"HH:MM","days":["mon",…]} hours of the day.
  "useEffort": the reasoning level the member is asked for on this rule's requests.
  "pause": true with "time"/"agents": keep "use" OUT of the group while it holds (e.g. a vendor's peak hours).
  "after": {"tokens": 100000000} with "pause" only: a limit of tokens on "use"; it is kept out once it has used that many since the "time" began (of the day, with no "time"), and the other members take over.
- "classifier": a model ("provider/model") asked which intent a turn is. Only with intent rules. When you are given decision models, pick one of them: they are made to judge a turn. Else pick a fast, cheap model that does not reason.

Rules of the answer:
- Use only model ids from the lists you are given, exactly as written. A decision model may only be the "classifier", never a member or a rule's model. Every model a rule or the classifier names that the group should send to must be in "members" (the classifier need not be).
- Keep it as simple as the ask allows: no rule the user did not ask for, fewest members that do it, but give a fallback from another provider when the user wants it never to stop.
- When the user names a vendor or model they don't have, leave it out and say so in "unmet".
- Answer with one JSON object and nothing else:
{"name": "short group name", "id": "the name in 1-3 lowercase English words joined by -", "summary": "how it routes, one or two plain sentences", "members": [...], "routing": "...", "weights": {...}, "rules": [...], "classifier": "...", "roles": {"<member>": "what it is for, 2-6 words"}, "unmet": ["..."]}
Write name, summary, roles and unmet in the user's language.`

// draftLangs are the languages the GUI speaks, by the name a model knows.
var draftLangs = map[string]string{
	"en": "English", "zh": "Simplified Chinese", "zh-TW": "Traditional Chinese",
	"ja": "Japanese", "de": "German", "ko": "Korean", "fr": "French", "es": "Spanish",
	"ru": "Russian", "pt": "Portuguese", "it": "Italian", "vi": "Vietnamese",
}

// draftUser is the user message: the models, the decision models a
// classifier may be (ds), the groups there are, the agents, the decision
// providers the user names that aren't set up (missing), and what the
// user wants.
func draftUser(ask DraftAsk, ms []rated, ds []Entry, missing []string, groups []Group) string {
	st := heldSettings()
	var b strings.Builder
	b.WriteString("Models you may use (id | name | provider | $ in/out per million tokens | context | traits):\n")
	for _, m := range ms {
		e := m.e
		fmt.Fprintf(&b, "%s | %s | %s", e.ID, cmp.Or(e.Name, e.Model), e.Provider.Name)
		in, out := 0.0, m.out
		if pr, ok := makerPriceIn(*st, e.Provider.ID, e.Model); ok {
			in = pr.Input
		} else if pr, ok := priceOf(*st, *e.Provider, true, e.Model, time.Time{}); ok {
			in = pr.Input
		}
		if out > 0 {
			fmt.Fprintf(&b, " | $%g/$%g", in, out)
		} else {
			b.WriteString(" | price unknown")
		}
		if e.Context > 0 {
			fmt.Fprintf(&b, " | %dK", e.Context/1000)
		} else {
			b.WriteString(" | ?")
		}
		var tr []string
		if e.Reasoning {
			tr = append(tr, "reasons")
		}
		if e.Images {
			tr = append(tr, "images")
		}
		if m.small {
			tr = append(tr, "small")
		}
		if len(e.Released) >= 7 {
			tr = append(tr, "released "+e.Released[:7])
		}
		fmt.Fprintf(&b, " | %s\n", strings.Join(tr, ", "))
	}
	if len(ds) > 0 {
		b.WriteString("\nDecision models, for \"classifier\" only (id | name | provider):\n")
		for _, e := range ds {
			fmt.Fprintf(&b, "%s | %s | %s\n", e.ID, cmp.Or(e.Name, e.Model), e.Provider.Name)
		}
	}
	if len(missing) > 0 {
		b.WriteString("\nThe user names " + strings.Join(missing, ", ") + ", which is not a decision model they have set up: it can't be the classifier; say so in \"unmet\".\n")
	}
	var own []string
	for _, g := range groups {
		// the group being changed (Smart edit) is not its own member
		if !g.Auto && !g.Hidden && !g.Disabled && (ask.Before == nil || g.ID != ask.Before.ID) {
			own = append(own, fmt.Sprintf("group/%s (%s)", g.ID, g.Name))
		}
	}
	if len(own) > 0 {
		b.WriteString("\nThe user's groups, which a member may also be: " + strings.Join(own, ", ") + "\n")
	}
	if len(ask.Agents) > 0 {
		var as []string
		for _, a := range ask.Agents {
			as = append(as, a[0]+" ("+a[1]+")")
		}
		b.WriteString("\nAgent ids for \"agents\": " + strings.Join(as, ", ") + "\n")
	}
	lang := draftLangs[ask.Lang]
	if lang == "" {
		lang = "the language the user writes in"
	}
	b.WriteString("\nThe user reads " + lang + ".")
	if ask.Zone != "" {
		b.WriteString(" Their time zone is " + ask.Zone + ".")
	}
	b.WriteString("\n")
	if ask.Before != nil {
		was, _ := json.Marshal(draftOf(*ask.Before))
		b.WriteString("\nThe group as it is now:\n" + string(was) + "\n\nChange it as the user asks, keeping the rest:\n")
	} else {
		b.WriteString("\nWhat the user wants:\n")
	}
	b.WriteString(strings.TrimSpace(ask.Text))
	return b.String()
}

// draftOf is g as the model answers a group, for a change to it.
func draftOf(g Group) DraftAnswer {
	return DraftAnswer{Name: g.Name, ID: g.ID, Members: g.Members, Routing: g.Routing, Weights: joinWeights(g.Weights, g.WeightTenths), Rules: g.Rules, Classifier: g.Classifier}
}

// errDraftEmpty is an answer with no words in it: a model that spent its
// whole reply on thinking.
var errDraftEmpty = errors.New("the answer is empty")

// readDraftAnswer is the JSON object in a model's answer: fenced or not,
// with words around it or not.
func readDraftAnswer(answer string) (DraftAnswer, error) {
	var a DraftAnswer
	s := strings.TrimSpace(answer)
	if i := strings.Index(s, "</think>"); i >= 0 {
		s = s[i+len("</think>"):]
	}
	if strings.TrimSpace(s) == "" {
		return a, errDraftEmpty
	}
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j < i {
		return a, errors.New("the answer has no JSON object")
	}
	if err := json.Unmarshal([]byte(s[i:j+1]), &a); err != nil {
		return a, fmt.Errorf("the answer is not the JSON asked for: %v", err)
	}
	return a, nil
}

// groupOfDraft is the group an answer makes, checked: every member and
// rule's model one of known (models and the user's groups by group/<id>),
// the classifier one of known or of classifiers (decision models, never
// members), a name and id no group has, the user's zone on a rule's hours,
// then CheckGroup.
func groupOfDraft(a DraftAnswer, ask DraftAsk, known, classifiers map[string]bool, groups []Group) (Group, error) {
	clean := func(id string) string { return strings.TrimPrefix(strings.TrimSpace(id), "magpie/") }
	var unknown, deciding []string
	check := func(id string) {
		base, _ := memberEffortIn(nil, id)
		switch {
		case id == "" || known[base] || slices.Contains(unknown, id) || slices.Contains(deciding, id):
		case classifiers[base]:
			deciding = append(deciding, id)
		default:
			unknown = append(unknown, id)
		}
	}
	g := Group{Name: strings.TrimSpace(a.Name), Routing: strings.TrimSpace(a.Routing), Classifier: clean(a.Classifier)}
	for _, m := range a.Members {
		m = clean(m)
		check(m)
		if m != "" && !slices.Contains(g.Members, m) {
			g.Members = append(g.Members, m)
		}
	}
	for _, r := range a.Rules {
		r.MapUses(clean)
		for _, u := range r.Uses() {
			check(u)
		}
		if r.After != nil && r.Time == nil && ask.Zone != "" {
			w := r.amountWindow() // the day is the user's too
			r.Time = &w
		}
		if r.Time != nil && r.Time.Zone == "" {
			r.Time.Zone = ask.Zone
		}
		g.Rules = append(g.Rules, r)
	}
	if g.Classifier != "" && !known[g.Classifier] && !classifiers[g.Classifier] && !slices.Contains(unknown, g.Classifier) {
		unknown = append(unknown, g.Classifier)
	}
	if len(unknown) > 0 {
		return Group{}, fmt.Errorf("these are not ids from the list: %s", strings.Join(unknown, ", "))
	}
	if len(deciding) > 0 {
		return Group{}, fmt.Errorf("%s is a decision model: it may only be the classifier", strings.Join(deciding, ", "))
	}
	if len(a.Weights) > 0 {
		ws := make(map[string]float64, len(a.Weights))
		for k, v := range a.Weights {
			if v != 0 && !weightOK(v) {
				return Group{}, fmt.Errorf("%s weighs %v: a member's weight is %v to %d", k, v, MinWeight, MaxKeyWeight)
			}
			ws[clean(k)] = cmp.Or(v, 1)
		}
		g.Weights, g.WeightTenths = splitWeights(ws)
	}
	if g.Routing == "smart" {
		g.Routing = ""
	}
	if g.Routing != "" && !GroupRouting(g.Routing) {
		return Group{}, fmt.Errorf("%q is not a routing: use one of the list", g.Routing)
	}
	if g.Name == "" {
		g.Name = "Group"
	}
	if ask.Before != nil && ask.Before.ID != "" {
		// a change keeps the draft's own id: a new draft's, which no saved
		// group has, or the saved group's it changes (Smart edit), with
		// the name the model gives it
		g.ID = ask.Before.ID
	} else {
		g.Name, g.ID = freeGroupName(groups, g.Name, GroupSlug(a.ID))
	}
	return CheckGroup(g)
}

// DraftGroup drafts a group as ask says, asking with ask: a model's
// answer to the system prompt and the user message. A refused answer is
// sent back with why, up to DraftTries answers in all; the last refusal
// is the error.
func DraftGroup(ctx context.Context, ask DraftAsk, model func(ctx context.Context, system, user string) (string, error)) (Draft, error) {
	if strings.TrimSpace(ask.Text) == "" {
		return Draft{}, errors.New("say what the group is for")
	}
	ms := draftModels(ask.Text)
	if len(ms) == 0 {
		return Draft{}, ErrDraftNoModels
	}
	groups := Groups()
	offered := OfferedDeciders(nil)
	ds := draftDeciders(offered, ask.Text)
	// set up or not is of every one offered, not those the draft is shown
	missing := missingDeciders(ask.Text, offered)
	known, classifiers := map[string]bool{}, map[string]bool{}
	for _, m := range ms {
		known[m.e.ID] = true
	}
	for _, e := range ds {
		classifiers[e.ID] = true
	}
	for _, g := range groups {
		if !g.Auto && !g.Hidden && !g.Disabled && (ask.Before == nil || g.ID != ask.Before.ID) {
			known[GroupPrefix+g.ID] = true
		}
	}
	if ask.Before != nil {
		// a change keeps what the draft had, shown or not
		for _, m := range ask.Before.Members {
			if base, _ := memberEffortIn(nil, m); base != "" {
				known[base] = true
			}
		}
		for _, c := range ask.Before.Classifiers() {
			classifiers[c] = true
		}
	}
	user := draftUser(ask, ms, ds, missing, groups)
	var why error
	for try := 1; try <= DraftTries; try++ {
		if ask.Step != nil {
			ask.Step(try)
		}
		answer, err := model(ctx, draftSystem, user)
		if err != nil {
			return Draft{}, err
		}
		a, err := readDraftAnswer(answer)
		var g Group
		if err == nil {
			g, err = groupOfDraft(a, ask, known, classifiers, groups)
		}
		if err == nil {
			roles := map[string]string{}
			for k, v := range a.Roles {
				if k = strings.TrimPrefix(strings.TrimSpace(k), "magpie/"); slices.Contains(g.Members, k) && strings.TrimSpace(v) != "" {
					roles[k] = strings.TrimSpace(v)
				}
			}
			unmet := unmetWithDeciders(a.Unmet, missing, ask.Lang)
			return Draft{Group: g, Summary: strings.TrimSpace(a.Summary), Roles: roles, Unmet: unmet, Tries: try}, nil
		}
		why = err
		if ctx.Err() != nil {
			return Draft{}, ctx.Err()
		}
		user = draftUser(ask, ms, ds, missing, groups) + "\n\nYour answer was:\n" + strings.TrimSpace(answer) +
			"\n\nmagpie refused it: " + err.Error() + "\nAnswer again with the whole JSON object, fixed."
	}
	if errors.Is(why, errDraftEmpty) {
		// nothing of the group was refused: what helps is another model
		return Draft{}, fmt.Errorf("the model answered with nothing, asked %d times; try another model, or less thinking", DraftTries)
	}
	return Draft{}, fmt.Errorf("the model's group was refused %d times: %w", DraftTries, why)
}
