package sessions

import (
	"cmp"
	"maps"
	"slices"
	"sort"
	"strings"
)

// Whole is a conversation summed whole: the session and every subagent
// under it that is a session of its own, at any depth. Codex runs each
// subagent (spawn_agent, Ultra's) as a thread of its own, a rollout whose
// session_meta names the thread that started it (source.subagent.
// thread_spawn.parent_thread_id, Session.ParentSession). Its row showed
// the lead thread's spend alone, a few billion cache reads short of the
// conversation with 86 subagents (shangyuan0818 on X). Subagents kept in
// the session's own files (Claude Code's, Qoder's, OpenCode's, Kimi
// Code's, agy's, Grok's, Droid's, dsh's, Pi's, WorkBuddy's) are counted
// in the session already, and a Claude branch (role "branch") is a
// conversation of its own, not one the session started: neither is
// summed here.
//
// It is what a list shows for the session; the session's own Tokens,
// Cost and Models stay its own, and nothing that counts a day, a folder
// or the overview reads it: each subagent's calls are counted there once,
// as its own session's.
type Whole struct {
	Tokens
	Cost     float64 `json:"cost"`
	Unpriced int     `json:"unpriced"`
	Models   []Model `json:"models"`
	// Subagents is how many sessions were summed in beside its own
	Subagents int `json:"subagents"`
}

// Conversation is what a list shows the session spent: Whole when it has
// subagents that are sessions of their own, else its own.
func (s Session) Conversation() Whole {
	if s.Whole != nil {
		return *s.Whole
	}
	return Whole{Tokens: s.Tokens, Cost: s.Cost, Unpriced: s.Unpriced, Models: s.Models}
}

// wholeDepth is how deep a chain of subagents is followed: Codex's own
// limit (agents.max_depth) is far under it, and a longer chain is a loop
// the parents' ids made.
const wholeDepth = 64

// rollUp sets Whole on each of the n sessions at(i) gives that has a
// subagent among them (Role "subagent", its ParentSession the session's
// id, on the same agent and computer), and takes it off every other. A
// subagent's own subagents are summed into it and into the session over
// it. A session is counted once in a Whole however its parents loop.
func rollUp(n int, at func(int) *Session) {
	type key struct{ agent, wsl, id string }
	byID := make(map[key]int, n)
	for i := range n {
		s := at(i)
		s.Whole = nil
		byID[key{s.Agent, s.WSL, s.ID}] = i
	}
	var kids map[int][]int
	for i := range n {
		s := at(i)
		if s.Role != codexRoleSubagent || s.ParentSession == "" || s.ParentSession == s.ID {
			continue
		}
		p, ok := byID[key{s.Agent, s.WSL, s.ParentSession}]
		if !ok {
			continue
		}
		if kids == nil {
			kids = map[int][]int{}
		}
		kids[p] = append(kids[p], i)
	}
	for p := range kids {
		seen := map[int]bool{p: true}
		var under []int
		var walk func(int, int)
		walk = func(i, depth int) {
			if depth > wholeDepth {
				return
			}
			for _, k := range kids[i] {
				if !seen[k] {
					seen[k] = true
					under = append(under, k)
					walk(k, depth+1)
				}
			}
		}
		walk(p, 1)
		if len(under) == 0 {
			continue
		}
		s := at(p)
		w := &Whole{Subagents: len(under)}
		models := map[string]*Model{}
		for _, i := range append([]int{p}, under...) {
			o := at(i)
			w.add(o.Tokens)
			w.Cost += o.Cost
			for _, m := range o.Models {
				t := models[m.Model]
				if t == nil {
					t = &Model{Model: m.Model}
					models[m.Model] = t
				}
				t.add(m.Tokens)
				t.Cost += m.Cost
				t.Priced = t.Priced || m.Priced
			}
		}
		w.Models = make([]Model, 0, len(models))
		for _, name := range slices.Sorted(maps.Keys(models)) {
			w.Models = append(w.Models, *models[name])
			if !models[name].Priced {
				w.Unpriced++
			}
		}
		sort.SliceStable(w.Models, func(i, j int) bool {
			a, b := w.Models[i], w.Models[j]
			return a.Input+a.Output > b.Input+b.Output
		})
		s.Whole = w
	}
}

// rollUpSessions is rollUp over a list.
func rollUpSessions(out []Session) {
	rollUp(len(out), func(i int) *Session { return &out[i] })
}

// rollUpManaged is rollUp over the management page's list.
func rollUpManaged(out []Managed) {
	rollUp(len(out), func(i int) *Session { return &out[i].Session })
}

// tops gives each of n sessions the one whose conversation it is part of:
// itself, or, for a subagent that is a session of its own (Codex's
// threads), the session at the top of its chain of parents among the n.
// of gives a session's key and its parent's ("" for a session that is no
// such subagent). A chain that loops, or is longer than wholeDepth, leaves
// each of its sessions a conversation of its own, as the Sessions page
// leaves such a chain on top.
func tops(n int, of func(int) (key, parent string)) []int {
	out := make([]int, n)
	var at map[string]int
	for i := range n {
		out[i] = i
		if _, p := of(i); p != "" && at == nil {
			at = make(map[string]int, n)
		}
	}
	if at == nil {
		return out
	}
	for i := range n {
		k, _ := of(i)
		at[k] = i
	}
	for i := range n {
		j := i
		for depth := 0; ; depth++ {
			k, p := of(j)
			up, ok := at[p]
			if p == "" || p == k || !ok {
				out[i] = j
				break
			}
			if depth >= wholeDepth {
				break // a loop: i stays its own
			}
			j = up
		}
	}
	return out
}

// sessionKey and sessionParent are a listed session's, for tops: the
// parent only for a subagent that is a session of its own, linked as
// rollUp links it, by agent, WSL distro and id.
func sessionKey(s *Session) string { return s.Agent + "\x00" + s.WSL + "\x00" + s.ID }

func sessionParent(s *Session) string {
	if s.Role != codexRoleSubagent || s.ParentSession == "" {
		return ""
	}
	return s.Agent + "\x00" + s.WSL + "\x00" + s.ParentSession
}

// CountConversations is how many conversations the n sessions at(i) gives
// are: a subagent that is a session of its own (Codex's threads) is part of
// the conversation over it when that one is among them, as a Claude Code
// subagent is part of its session (shangyuan0818 on X: the Sessions page's
// agent and folder counts said a Codex conversation with 86 subagents was
// 87 sessions).
func CountConversations(n int, at func(int) *Session) int {
	c := 0
	for i, top := range tops(n, func(i int) (string, string) { s := at(i); return sessionKey(s), sessionParent(s) }) {
		if top == i {
			c++
		}
	}
	return c
}

// Conversations is the sessions of list that are conversations of their
// own, in list's order: a subagent that is a session of its own goes with
// the conversation over it when that one is in list, where its row shows
// it summed in (Whole). One whose conversation isn't in list (a search
// found it alone) stays.
func Conversations(list []Session) []Session {
	t := tops(len(list), func(i int) (string, string) { return sessionKey(&list[i]), sessionParent(&list[i]) })
	n := 0
	for i, top := range t {
		if top == i {
			n++
		}
	}
	if n == len(list) {
		return list
	}
	out := make([]Session, 0, n)
	for i, top := range t {
		if top == i {
			out = append(out, list[i])
		}
	}
	return out
}

// SumModelEffort adds the rows of several threads up by model and effort,
// in that order; a sum is priced when each row in it is.
func SumModelEffort(rows ...[]ModelEffort) []ModelEffort {
	var out []ModelEffort
	for _, rs := range rows {
		for _, r := range rs {
			i, ok := slices.BinarySearchFunc(out, r, func(a, b ModelEffort) int {
				return cmp.Or(strings.Compare(a.Model, b.Model), strings.Compare(a.Effort, b.Effort))
			})
			if !ok {
				out = slices.Insert(out, i, r)
				continue
			}
			o := &out[i]
			o.Tokens.add(r.Tokens)
			o.Reasoning += r.Reasoning
			o.Cost += r.Cost
			o.Priced = o.Priced && r.Priced
		}
	}
	return out
}
