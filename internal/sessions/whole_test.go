package sessions

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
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

	now := time.Now().UTC().Truncate(time.Second)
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
	v := Manage(nil, func([]AgentCount, map[string]map[string]bool) string { return "codex" })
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
	ov := st.Overview("", "", "", 10)
	if ov.Count != 6 {
		t.Fatalf("the overview counts %d sessions, want 6", ov.Count)
	}
	for _, s := range ov.Top["tokens"] {
		for _, l := range list {
			if l.Agent == "codex" && l.ID == s.ID && s.Tokens.Spent() != l.Tokens.Spent() {
				t.Fatalf("the overview's top %s spent %d, its own %d", s.ID, s.Tokens.Spent(), l.Tokens.Spent())
			}
		}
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
