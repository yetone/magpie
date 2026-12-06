package sessions

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// cryingLiu on X: Devin CLI's calls were counted, but its sessions weren't
// listed and nothing they said was found. Each of testdata/devin's four
// sessions, from either store, is a session of its own: its title, its
// folder, its prompts and replies, and the tokens its calls spent.
func TestDevinSessions(t *testing.T) {
	devinSetup(t)
	Reset()
	ss := List(0)
	if n := count(ss, "devin"); n != 4 {
		t.Fatalf("want 4 Devin sessions, got %d", n)
	}
	// what the calls of each session spent, as Usage counts them
	spent := map[string]Tokens{}
	for _, c := range devinCalls(t) {
		tk := spent[c.Session]
		tk.add(c.Tokens)
		spent[c.Session] = tk
	}
	for _, w := range []struct{ id, title, model string }{
		{"plucky-switch", "Reply with just the word hi", "swe-2"},
		{"poised-trust", "Read note.txt and tell me its second word", "swe-2"},
		{"chrome-radish", "Read note.txt and tell me its first word", "claude-haiku-5-5"},
		{"cyan-skipjack", "Read note.txt and tell me its first word", "claude-haiku-5-5"},
	} {
		s := find(t, ss, "devin", w.id)
		if s.Title != w.title || s.Cwd != "/work/proj" || !s.Transcript || s.Path == "" {
			t.Errorf("%s: title %q cwd %q transcript %v path %q", w.id, s.Title, s.Cwd, s.Transcript, s.Path)
		}
		if s.Start.IsZero() || s.Last.Before(s.Start) {
			t.Errorf("%s ran %v to %v", w.id, s.Start, s.Last)
		}
		if got := model(s, w.model).Tokens; got != spent[w.id] || got.zero() {
			t.Errorf("%s spent %+v on %s, its calls %+v", w.id, got, w.model, spent[w.id])
		}
	}
}

// A session's transcript has each message once, though Devin writes the
// prompt again each time it builds its context and each reply twice: the
// prompt, the tool call, and the answer, from the database and from the
// folder store alike.
func TestDevinTranscript(t *testing.T) {
	devinSetup(t)
	Reset()
	ss := List(0)
	for _, w := range []struct {
		id, store, prompt, tool, args, answer string
	}{
		{"poised-trust", "sessions.db#", "Read note.txt and tell me its second word", "exec", "cat note.txt", "The second word is **beta**"},
		{"cyan-skipjack", "log.jsonl", "Read note.txt and tell me its first word", "read", "/work/proj/note.txt", "The first word in `note.txt` is **alpha**."},
	} {
		s := find(t, ss, "devin", w.id)
		if !strings.Contains(s.Path, w.store) {
			t.Fatalf("%s is read from %s, want its %s", w.id, s.Path, w.store)
		}
		tr, err := TranscriptOf(s)
		if err != nil {
			t.Fatalf("%s: %v", w.id, err)
		}
		var got []string
		for _, p := range tr.Parts {
			got = append(got, p.Role+"/"+p.Kind+"/"+p.Name+": "+p.Text)
		}
		if len(tr.Parts) != 3 {
			t.Fatalf("%s: want the prompt, the call and the answer, got %q", w.id, got)
		}
		if p := tr.Parts[0]; p.Role != "user" || p.Kind != "text" || p.Text != w.prompt {
			t.Errorf("%s: the prompt is %q", w.id, got[0])
		}
		if p := tr.Parts[1]; p.Role != "assistant" || p.Kind != "tool_use" || p.Name != w.tool || !strings.Contains(p.Text, w.args) {
			t.Errorf("%s: the call is %q", w.id, got[1])
		}
		if p := tr.Parts[2]; p.Role != "assistant" || p.Kind != "text" || !strings.HasPrefix(p.Text, w.answer) || p.Model == "" {
			t.Errorf("%s: the answer is %q (model %q)", w.id, got[2], p.Model)
		}
		if all, _, err := TurnsOf(s, 0); err != nil || all != 1 {
			t.Errorf("%s: %d turns, %v", w.id, all, err)
		}
	}
}

// What Devin's sessions said is found: in a session (SearchSession, the
// Sessions page's search of one agent), and across agents in the index
// the Sessions page and the sessions MCP's search_sessions read.
func TestDevinSearch(t *testing.T) {
	devinSetup(t)
	Reset()
	ss := List(0)
	ctx := context.Background()
	for _, w := range []struct {
		needle string
		has    []string
	}{
		{"beta", []string{"poised-trust"}},
		{"alpha", []string{"chrome-radish", "cyan-skipjack", "poised-trust"}}, // "the file contains `alpha beta`"
		{"just the word hi", []string{"plucky-switch"}},
	} {
		var found []string
		for _, s := range ss {
			if s.Agent != "devin" {
				continue
			}
			h, ok, err := SearchSession(ctx, s, NeedleOf(w.needle))
			if err != nil {
				t.Fatalf("%s: %v", s.ID, err)
			}
			if ok {
				if !strings.Contains(strings.ToLower(h.Before+h.Match+h.After), strings.Fields(w.needle)[0]) {
					t.Errorf("%s's hit for %q: %+v", s.ID, w.needle, h)
				}
				found = append(found, s.ID)
			}
		}
		slices.Sort(found)
		if !slices.Equal(found, w.has) {
			t.Errorf("%q found in %v, want %v", w.needle, found, w.has)
		}

		x := saidTestIndex(t, saidSessions)
		f, err := x.search(ctx, NeedleOf(w.needle), "", 10)
		if err != nil {
			t.Fatal(err)
		}
		var said []string
		for _, h := range f.Hits {
			if h.Session.Agent == "devin" {
				said = append(said, h.Session.ID)
			}
		}
		slices.Sort(said)
		if !slices.Equal(said, w.has) {
			t.Errorf("the index found %q in %v, want %v", w.needle, saidAgents(f), w.has)
		}
	}
}
