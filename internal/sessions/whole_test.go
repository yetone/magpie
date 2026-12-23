package sessions

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// wholeRollout writes a Codex rollout as Codex 0.117 writes one: its
// session_meta (a subagent's source names the thread that spawned it), a
// turn's context, the prompt, and the token_count that ends the turn.
func wholeRollout(t *testing.T, codex string, at time.Time, id, source, fork string, in, cached, out int) {
	t.Helper()
	meta := map[string]any{
		"id": id, "timestamp": at.Format(time.RFC3339Nano), "cwd": "/work/app",
		"originator": "codex_cli_rs", "cli_version": "0.117.0",
		"source": json.RawMessage(source), "model_provider": "openai",
		"base_instructions": map[string]string{"text": "You are Codex."},
	}
	if fork != "" {
		meta["forked_from_id"] = fork
	}
	b, err := json.Marshal(map[string]any{"timestamp": at.Format("2006-01-02T15:04:05.000Z"), "type": "session_meta", "payload": meta})
	if err != nil {
		t.Fatal(err)
	}
	ts := at.Add(time.Second).Format("2006-01-02T15:04:05.000Z")
	use := fmt.Sprintf(`{"input_tokens":%d,"cached_input_tokens":%d,"output_tokens":%d,"reasoning_output_tokens":0,"total_tokens":%d}`, in, cached, out, in+out)
	path := filepath.Join(codex, "sessions", at.Format("2006"), at.Format("01"), at.Format("02"),
		"rollout-"+at.Format("2006-01-02T15-04-05")+"-"+id+".jsonl")
	writeLines(t, path, string(b),
		`{"timestamp":"`+ts+`","type":"turn_context","payload":{"turn_id":"t-`+id+`","cwd":"/work/app","approval_policy":"on-request","sandbox_policy":{"type":"workspace-write"},"model":"gpt-5.4","effort":"high","summary":"auto"}}`,
		`{"timestamp":"`+ts+`","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"work on `+id+`"}]}}`,
		`{"timestamp":"`+ts+`","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":`+use+`,"last_token_usage":`+use+`,"model_context_window":258400},"rate_limits":{}}}`,
	)
}

// A Codex conversation's subagents are threads of their own: its row
// showed the lead thread's spend alone (shangyuan0818 on X). The listing
// sums each subagent into the conversation, at every depth, while every
// session keeps its own; the totals of the day, the folder and the
// overview count each thread once, as before.
func TestCodexConversationIsSummedWhole(t *testing.T) {
	d := setupCalls(t)
	was := PriceOf
	PriceOf = func(settings.Settings, string) (catalog.Price, bool) {
		return catalog.Price{Input: 2, Output: 8, CacheRead: 0.2}, true
	}
	t.Cleanup(func() { PriceOf = was })

	// The rollouts sit around noon of yesterday, local time: written at
	// time.Now() minus up to 50 minutes, the lead conversation fell on two
	// days in the first 50 minutes after local midnight, and the overview
	// counted it on both (#8606, after qq01-hub's fork commit 05575e5c).
	// Yesterday is always inside StatsFor's seven days.
	y := time.Now().AddDate(0, 0, -1)
	now := time.Date(y.Year(), y.Month(), y.Day(), 12, 0, 0, 0, y.Location()).UTC()
	spawn := func(parent string, depth int) string {
		return fmt.Sprintf(`{"subagent":{"thread_spawn":{"parent_thread_id":%q,"depth":%d}}}`, parent, depth)
	}
	const (
		lead    = "019d186b-a100-7aaa-8bbb-cccdddeeef01"
		kidA    = "019d186b-a100-7aaa-8bbb-cccdddeeef02"
		kidB    = "019d186b-a100-7aaa-8bbb-cccdddeeef03"
		grand   = "019d186b-a100-7aaa-8bbb-cccdddeeef04"
		fork    = "019d186b-a100-7aaa-8bbb-cccdddeeef05"
		another = "019d186b-a100-7aaa-8bbb-cccdddeeef06"
	)
	wholeRollout(t, d.codex, now.Add(-50*time.Minute), lead, `"vscode"`, "", 1000, 400, 100)
	wholeRollout(t, d.codex, now.Add(-40*time.Minute), kidA, spawn(lead, 1), "", 2000, 1500, 200)
	wholeRollout(t, d.codex, now.Add(-30*time.Minute), kidB, spawn(lead, 1), "", 3000, 1000, 300)
	wholeRollout(t, d.codex, now.Add(-20*time.Minute), grand, spawn(kidB, 2), "", 4000, 3500, 400)
	// a fork of the lead thread is a conversation of its own
	wholeRollout(t, d.codex, now.Add(-10*time.Minute), fork, `"cli"`, lead, 50, 0, 5)
	wholeRollout(t, d.codex, now.Add(-5*time.Minute), another, `"cli"`, "", 70, 0, 7)

	check := func(name string, list []Session) {
		t.Helper()
		by := map[string]Session{}
		for _, s := range list {
			if s.Agent == "codex" {
				by[s.ID] = s
			}
		}
		for _, id := range []string{lead, kidA, kidB, grand, fork, another} {
			if _, ok := by[id]; !ok {
				t.Fatalf("%s: %s is not listed: %+v", name, id, list)
			}
		}
		if by[kidB].ParentSession != lead || by[grand].ParentSession != kidB || by[grand].Role != codexRoleSubagent {
			t.Fatalf("%s: the threads aren't linked: %+v / %+v", name, by[kidB], by[grand])
		}
		own := func(id string) Tokens { return by[id].Tokens }
		if own(lead) != (Tokens{Input: 600, Output: 100, CacheRead: 400}) {
			t.Fatalf("%s: the lead thread's own tokens are %+v", name, own(lead))
		}
		var want Tokens
		cost := 0.0
		for _, id := range []string{lead, kidA, kidB, grand} {
			want.add(own(id))
			cost += by[id].Cost
		}
		w := by[lead].Whole
		if w == nil {
			t.Fatalf("%s: the conversation has no whole", name)
		}
		if w.Tokens != want || w.Subagents != 3 || math.Abs(w.Cost-cost) > 1e-12 || w.Cost <= by[lead].Cost {
			t.Fatalf("%s: the whole is %+v, want %+v, $%v over 3 subagents", name, *w, want, cost)
		}
		if len(w.Models) != 1 || w.Models[0].Tokens != want || !w.Models[0].Priced || w.Unpriced != 0 {
			t.Fatalf("%s: the whole's models are %+v", name, w.Models)
		}
		if got := by[lead].Conversation(); got.Tokens != want {
			t.Fatalf("%s: the row would show %+v", name, got.Tokens)
		}
		// a subagent with one of its own is summed with it
		sub := by[kidB].Whole
		var subWant Tokens
		subWant.add(own(kidB))
		subWant.add(own(grand))
		if sub == nil || sub.Tokens != subWant || sub.Subagents != 1 {
			t.Fatalf("%s: the middle subagent's whole is %+v, want %+v", name, sub, subWant)
		}
		for _, id := range []string{kidA, grand, fork, another} {
			if by[id].Whole != nil {
				t.Fatalf("%s: %s has a whole of %+v with no subagent under it", name, id, *by[id].Whole)
			}
			if got := by[id].Conversation(); got.Tokens != own(id) || got.Cost != by[id].Cost {
				t.Fatalf("%s: %s's row would show %+v, its own %+v", name, id, got, own(id))
			}
		}
		js, err := json.Marshal(by[lead])
		if err != nil {
			t.Fatal(err)
		}
		var back struct {
			Whole *struct {
				Input     int `json:"input"`
				CacheRead int `json:"cache_read"`
				Subagents int `json:"subagents"`
			} `json:"whole"`
			Input int `json:"input"`
		}
		if err := json.Unmarshal(js, &back); err != nil || back.Whole == nil || back.Whole.Input != want.Input ||
			back.Whole.CacheRead != want.CacheRead || back.Whole.Subagents != 3 || back.Input != own(lead).Input {
			t.Fatalf("%s: the page reads %s", name, js)
		}
		back.Whole = nil
		if js, _ := json.Marshal(by[another]); json.Unmarshal(js, &back) == nil && back.Whole != nil {
			t.Fatalf("%s: a session alone sends a whole: %s", name, js)
		}
	}
	list := List(All)
	check("List", list)
	var managed []Session
	for _, m := range ListAgent("codex") {
		managed = append(managed, m.Session)
	}
	check("ListAgent", managed)
	v := manageAll(nil, func([]AgentCount, map[string]map[string]bool) string { return "codex" })
	managed = managed[:0]
	for _, m := range v.Sessions {
		managed = append(managed, m.Session)
	}
	check("Manage", managed)

	// nothing that counts a day, a folder or the overview adds a whole:
	// each thread is counted once, as itself
	var each Tokens
	cost := 0.0
	for _, s := range list {
		if s.Agent == "codex" {
			each.add(s.Tokens)
			cost += s.Cost
		}
	}
	st := StatsFor(7)
	r := st.Sum("", "")
	if r.Tokens != each || math.Abs(r.Cost-cost) > 1e-9 {
		t.Fatalf("the range sums %+v $%v, the sessions' own %+v $%v", r.Tokens, r.Cost, each, cost)
	}
	var days Tokens
	for _, d := range r.Days {
		days.add(d.Tokens)
	}
	if days != each {
		t.Fatalf("the days sum %+v, the sessions' own %+v", days, each)
	}
	for _, f := range r.Folders {
		if f.Name == "/work/app" && f.Tokens != each {
			t.Fatalf("the folder sums %+v, the sessions' own %+v", f.Tokens, each)
		}
	}
	// the overview counts conversations: the lead with its three
	// subagents is one, the fork and the other two more (shangyuan0818 on
	// X), and its top shows the conversation as the row does
	ov := st.Overview("", "", "", 10)
	if ov.Count != 3 {
		t.Fatalf("the overview counts %d sessions, want 3 conversations", ov.Count)
	}
	at := 0
	for _, n := range ov.Days {
		at += n
	}
	if at != 3 {
		t.Fatalf("the overview's days count %v, want 3 at work", ov.Days)
	}
	var top []string
	for _, s := range ov.Top["tokens"] {
		top = append(top, s.ID)
		for _, l := range list {
			if l.Agent == "codex" && l.ID == s.ID && s.Tokens.Spent() != l.Conversation().Tokens.Spent() {
				t.Fatalf("the overview's top %s spent %d, its row %d", s.ID, s.Tokens.Spent(), l.Conversation().Tokens.Spent())
			}
		}
	}
	if len(top) != 3 || top[0] != lead {
		t.Fatalf("the overview's top is %v, want the conversation %s first of 3", top, lead)
	}
	if p := ov.Shape["messages"].Total; p != 3 {
		t.Fatalf("the overview's shape counts %d sessions, want 3", p)
	}

	// so does every agent count: the picker's and the shown agent's
	codexCount := func(name string, list []AgentCount) {
		t.Helper()
		for _, a := range list {
			if a.Agent == "codex" {
				if a.Count != 3 {
					t.Fatalf("%s counts %d Codex sessions, want 3 conversations", name, a.Count)
				}
				return
			}
		}
		t.Fatalf("%s has no Codex: %+v", name, list)
	}
	codexCount("Agents", Agents())
	codexCount("Manage", v.Agents)
	if n := CountConversations(len(managed), func(i int) *Session { return &managed[i] }); n != 3 {
		t.Fatalf("the shown agent counts %d, want 3", n)
	}
	var ids []string
	for _, s := range Conversations(managed) {
		ids = append(ids, s.ID)
	}
	if len(ids) != 3 || slices.Contains(ids, kidA) || slices.Contains(ids, kidB) || slices.Contains(ids, grand) {
		t.Fatalf("the conversations listed are %v", ids)
	}
}

// An Ultra run's subagents, 86 of them at three depths, are one
// conversation in every count (shangyuan0818 on X: it counted 87).
func TestCodexSubagentsCountOnce(t *testing.T) {
	list := []Session{{Agent: "codex", ID: "lead"}}
	for i := range 86 {
		parent := "lead"
		if i >= 6 {
			parent = fmt.Sprintf("k%d", i%6)
		}
		if i >= 40 {
			parent = fmt.Sprintf("k%d", 6+i%30)
		}
		list = append(list, Session{Agent: "codex", ID: fmt.Sprintf("k%d", i), Role: codexRoleSubagent, ParentSession: parent})
	}
	list = append(list, Session{Agent: "codex", ID: "other"})
	at := func(i int) *Session { return &list[i] }
	if n := CountConversations(len(list), at); n != 2 {
		t.Fatalf("%d sessions counted, want 2 conversations", n)
	}
	if c := Conversations(list); len(c) != 2 || c[0].ID != "lead" || c[1].ID != "other" {
		t.Fatalf("the conversations are %+v", c)
	}
	// a subagent whose conversation isn't listed (a search found it) is a row
	alone := list[50:52]
	if c := Conversations(alone); len(c) != 2 {
		t.Fatalf("subagents listed alone: %+v", c)
	}
}

// A chain of parents that loops, a thread its own parent, a branch and
// another agent's id each count as a conversation of its own.
func TestConversationsOddParents(t *testing.T) {
	list := []Session{
		{Agent: "codex", ID: "a", Role: codexRoleSubagent, ParentSession: "c"},
		{Agent: "codex", ID: "b", Role: codexRoleSubagent, ParentSession: "a"},
		{Agent: "codex", ID: "c", Role: codexRoleSubagent, ParentSession: "b"},
		{Agent: "codex", ID: "self", Role: codexRoleSubagent, ParentSession: "self"},
		{Agent: "claude", ID: "fork", Role: "branch", ParentSession: "root"},
		{Agent: "claude", ID: "root"},
		{Agent: "codex", ID: "root"},
		{Agent: "grok", ID: "g", Role: codexRoleSubagent, ParentSession: "root"},
		{Agent: "codex", ID: "wsl", WSL: "Ubuntu", Role: codexRoleSubagent, ParentSession: "root"},
	}
	if n := CountConversations(len(list), func(i int) *Session { return &list[i] }); n != len(list) {
		t.Fatalf("%d counted, want every one of %d", n, len(list))
	}
	if c := Conversations(list); len(c) != len(list) {
		t.Fatalf("the conversations are %+v", c)
	}
}

// The overview's conversation adds up what each of its threads spent,
// said and called, as a Claude Code session's subagent files are, and
// leaves the stats' own summaries as they were.
func TestOverviewFoldsSubagents(t *testing.T) {
	lead := &Summary{Agent: "codex", ID: "lead", Tokens: Tokens{Input: 10, Output: 1}, Cost: 1, Priced: true, Active: 60,
		Models: []string{"gpt-5.4"}, Days: []int{2}, Prompts: 1, Replies: 2, ToolCalls: 3,
		tools: counts{{name: "exec", n: 3}}, perDay: []summaryDay{{day: 2, messages: 3, output: 1, tools: counts{{name: "exec", n: 3}}}}}
	kid := &Summary{Agent: "codex", ID: "kid", Role: codexRoleSubagent, ParentSession: "lead", Tokens: Tokens{Input: 20, Output: 2}, Cost: 2, Priced: false, Active: 30,
		Models: []string{"gpt-5.4-mini"}, Days: []int{1, 2}, Prompts: 1, Replies: 1, ToolCalls: 4,
		tools: counts{{name: "apply_patch", n: 1}, {name: "exec", n: 3}}, skills: counts{{name: "review", n: 1, last: "2026-11-30"}},
		perDay: []summaryDay{{day: 1, messages: 1, output: 1}, {day: 2, messages: 1, output: 1, tools: counts{{name: "exec", n: 3}}}}}
	other := &Summary{Agent: "claude", ID: "kid", Tokens: Tokens{Input: 5}}
	out := conversationsOf([]*Summary{kid, lead, other})
	if len(out) != 2 || out[1] != other {
		t.Fatalf("the conversations are %+v", out)
	}
	c := out[0]
	if c == lead || c.ID != "lead" || c.Tokens != (Tokens{Input: 30, Output: 3}) || c.Cost != 3 || c.Priced || c.Active != 90 ||
		c.Prompts != 2 || c.Replies != 3 || c.ToolCalls != 7 || !slices.Equal(c.Models, []string{"gpt-5.4", "gpt-5.4-mini"}) ||
		!slices.Equal(c.Days, []int{1, 2}) {
		t.Fatalf("the conversation is %+v", *c)
	}
	if want := (counts{{name: "apply_patch", n: 1}, {name: "exec", n: 6}}); !slices.Equal(c.tools, want) {
		t.Fatalf("its tools are %+v", c.tools)
	}
	if len(c.skills) != 1 || c.skills[0] != (nameCount{name: "review", n: 1, last: "2026-11-30"}) {
		t.Fatalf("its skills are %+v", c.skills)
	}
	if len(c.perDay) != 2 || c.perDay[0].day != 1 || c.perDay[0].messages != 1 || c.perDay[1].messages != 4 || c.perDay[1].output != 2 ||
		!slices.Equal(c.perDay[1].tools, counts{{name: "exec", n: 6}}) {
		t.Fatalf("its days are %+v", c.perDay)
	}
	if lead.Tokens.Input != 10 || len(lead.Models) != 1 || len(lead.Days) != 1 || len(lead.perDay) != 1 || lead.perDay[0].messages != 3 || lead.tools[0].n != 3 {
		t.Fatalf("the stats' own summary changed: %+v", *lead)
	}
}

// A chain of parents that loops back counts each thread once, and stops.
func TestWholeParentsThatLoop(t *testing.T) {
	list := []Session{
		{Agent: "codex", ID: "a", Role: codexRoleSubagent, ParentSession: "c", Tokens: Tokens{Input: 1}},
		{Agent: "codex", ID: "b", Role: codexRoleSubagent, ParentSession: "a", Tokens: Tokens{Input: 10}},
		{Agent: "codex", ID: "c", Role: codexRoleSubagent, ParentSession: "b", Tokens: Tokens{Input: 100}},
		{Agent: "codex", ID: "self", Role: codexRoleSubagent, ParentSession: "self", Tokens: Tokens{Input: 5}},
		// a Claude branch is a conversation of its own
		{Agent: "claude", ID: "fork", Role: "branch", ParentSession: "root", Tokens: Tokens{Input: 7}},
		{Agent: "claude", ID: "root", Tokens: Tokens{Input: 3}},
		// the same id under another agent is another session
		{Agent: "codex", ID: "root", Tokens: Tokens{Input: 9}},
		{Agent: "grok", ID: "g", Role: codexRoleSubagent, ParentSession: "root", Tokens: Tokens{Input: 4}},
	}
	rollUpSessions(list)
	for _, s := range list[:3] {
		if s.Whole == nil || s.Whole.Input != 111 || s.Whole.Subagents != 2 {
			t.Fatalf("%s's whole is %+v", s.ID, s.Whole)
		}
	}
	for _, s := range list[3:] {
		if s.Whole != nil {
			t.Fatalf("%s:%s has a whole of %+v", s.Agent, s.ID, *s.Whole)
		}
	}
}
