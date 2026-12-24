package gateway

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// saidMsg, repliedMsg and ranMsg are a Chat conversation's messages: the
// user's words, the model's answer, and a tool it called with its result.
func saidMsg(text string) string { return `{"role":"user","content":` + quote(text) + `}` }

func repliedMsg(text string) string { return `{"role":"assistant","content":` + quote(text) + `}` }

func ranMsg(id string) string {
	return `{"role":"assistant","content":null,"tool_calls":[{"id":"` + id + `","type":"function","function":{"name":"ls","arguments":"{}"}}]},` +
		`{"role":"tool","tool_call_id":"` + id + `","content":"file.txt"}`
}

func groupChat(messages ...string) string {
	return `{"model":"group/r","messages":[` + strings.Join(messages, ",") + `]}`
}

// forgetTurns is the rules' decisions gone, from memory and the file,
// while where the conversations stay is still known.
func forgetTurns(t *testing.T) {
	t.Helper()
	flushSticks()
	if err := os.Remove(rulesPath()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	turnRules.Lock()
	turnRules.m = map[string]turnRule{}
	turnRules.Unlock()
	forgetRulesRead()
}

// A turn magpie first sees in its middle, of a conversation none of the
// group's models has answered, has no cache to stay for: it is decided at
// the first request seen, and its later requests are held on that. It
// waited for the user's next message, and a whole turn of 45 requests
// went by no rule (LDS8852, #9707).
func TestTurnFirstSeenInItsMiddleIsDecidedThen(t *testing.T) {
	big := provider.Rule{Use: "b/big", Tokens: 20000}
	check := func(t *testing.T, name, out string, h *RuleHit, want string, n int, held bool) {
		t.Helper()
		if !strings.Contains(out, "from "+want) || h == nil || h.N != n || h.Held != held || h.Waits {
			t.Fatalf("%s: %s %+v", name, out, h)
		}
	}
	for _, session := range []string{"sess", ""} {
		t.Run("group, session "+session, func(t *testing.T) {
			s, _, _ := ruled(t, big)
			out, r := postOK(t, s, session, chat(long(25000), nil, 2, ""))
			check(t, "first seen", out, r.Rule, "kb", 1, false)
			out, r = postOK(t, s, session, chat(long(25000), nil, 3, ""))
			check(t, "next round", out, r.Rule, "kb", 1, true)
			out, r = postOK(t, s, session, chat("a short one", nil, 2, ""))
			check(t, "no rule matches", out, r.Rule, "ka", 0, false)
			out, r = postOK(t, s, session, chat("a short one", nil, 3, ""))
			check(t, "its next round", out, r.Rule, "ka", 0, true)
		})
	}
	t.Run("group in a group", func(t *testing.T) {
		s, _, _ := ruled(t, big)
		if err := provider.SaveGroup(provider.Group{Name: "Top", Members: []string{"group/r"}, Routing: provider.Ordered}); err != nil {
			t.Fatal(err)
		}
		for i, held := range []bool{false, true} {
			out, r := postOK(t, s, "sess", strings.Replace(chat(long(25000), nil, 2+i, ""), "group/r", "group/top", 1))
			if len(r.Nested) != 1 {
				t.Fatalf("nested: %+v", r.Nested)
			}
			check(t, "nested", out, r.Nested[0].Rule, "kb", 1, held)
		}
	})
	t.Run("model whose effort is picked", func(t *testing.T) {
		s, a, _, j := jevved(t, "")
		if err := provider.SetModelEffortBy("a/small", "ts/jev-latest"); err != nil {
			t.Fatal(err)
		}
		j.score = 2.4 // high
		for i := range 2 {
			_, r := postOK(t, s, "sess", plainChat("a/small", "redesign the scheduler", nil, 2+i, `,"reasoning_effort":"low"`))
			if r.Rule == nil || r.Rule.Waits || r.Rule.Pick != "high" || j.n() != 1 || !strings.Contains(a.last, `"reasoning_effort":"high"`) {
				t.Fatalf("round %d: %+v, asked %d, sent %s", i, r.Rule, j.n(), a.last)
			}
		}
	})
}

// With a model known to have been answering the conversation, a turn whose
// beginning magpie didn't see waits for the next one, as moving it would
// have another model read the whole conversation uncached: the rules were
// turned on, or what was decided was lost, in the middle of the turn, or
// the turn began at another model the agent was switched to.
func TestTurnFirstSeenInItsMiddleWaitsForTheModelAnsweringIt(t *testing.T) {
	big := provider.Rule{Use: "b/big", Tokens: 20000}
	waits := func(t *testing.T, s *Server, body string) {
		t.Helper()
		out, r := postOK(t, s, "sess", body)
		if !strings.Contains(out, "from ka") || r.Rule == nil || !r.Rule.Waits || r.Rule.N != 0 {
			t.Fatalf("%s %+v", out, r.Rule)
		}
	}
	grown := groupChat(saidMsg("hi"), ranMsg("c0"), repliedMsg(long(25000)), ranMsg("c1"))
	t.Run("rules turned on", func(t *testing.T) {
		s, _, _ := ruled(t)
		if out, r := postOK(t, s, "sess", chat("hi", nil, 0, "")); !strings.Contains(out, "from ka") || r.Rule != nil {
			t.Fatalf("%s %+v", out, r.Rule)
		}
		g, _, _ := provider.FindGroup("group/r")
		g.Rules = []provider.Rule{big}
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
		waits(t, s, grown)
	})
	t.Run("decision lost", func(t *testing.T) {
		s, _, _ := ruled(t, big)
		if out, _ := postOK(t, s, "sess", chat("hi", nil, 0, "")); !strings.Contains(out, "from ka") {
			t.Fatal(out)
		}
		forgetTurns(t)
		waits(t, s, grown)
	})
	t.Run("turn begun elsewhere", func(t *testing.T) {
		s, _, _ := ruled(t, big)
		if out, _ := postOK(t, s, "sess", chat("hi", nil, 0, "")); !strings.Contains(out, "from ka") {
			t.Fatal(out)
		}
		waits(t, s, chat("hi", []string{long(25000)}, 1, ""))
	})
}

// An agent that drops or sums up the conversation's older messages in the
// middle of a turn, to fit the model, leaves fewer of the user's turns,
// or another first message: the turn's requests after it waited for the
// next one, off the turn's rule (#9707). They are held on it, as the turn
// is known by what the user began it with; and so are they once the whole
// conversation is sent again, and after magpie restarted.
func TestRewrittenConversationKeepsItsTurnsRule(t *testing.T) {
	first, ask := saidMsg("write a parser"), saidMsg("now fix it")
	image := `{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBORw0KGgo="}}]}`
	for _, c := range []struct {
		name, session string
		ask           string
		after         []string
	}{
		{"older turns dropped", "sess", ask, []string{first, repliedMsg("done"), ask}},
		{"older turns dropped, no session named", "", ask, []string{first, repliedMsg("done"), ask}},
		{"first message dropped", "sess", ask, []string{ask}},
		{"summed up", "sess", ask, []string{saidMsg("Earlier: a parser was written, and its tests fail."), repliedMsg("ok"), ask}},
		{"begun with an image", "sess", image, []string{image}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _, _ := ruled(t, provider.Rule{Use: "b/big", Tokens: 20000})
			whole := []string{first, repliedMsg("done"), saidMsg(long(25000)), repliedMsg("done"), c.ask}
			if out, r := postOK(t, s, c.session, groupChat(whole...)); !strings.Contains(out, "from kb") || r.Rule == nil || r.Rule.N != 1 || r.Rule.Held {
				t.Fatalf("turn: %s %+v", out, r.Rule)
			}
			out, r := postOK(t, s, c.session, groupChat(append(c.after, ranMsg("c1"))...))
			heldOn(t, "rewritten", out, r)
			out, r = postOK(t, s, c.session, groupChat(append(c.after, ranMsg("c1"), ranMsg("c2"))...))
			heldOn(t, "the next round", out, r)
			out, r = postOK(t, s, c.session, groupChat(append(whole, ranMsg("c1"), ranMsg("c2"), ranMsg("c3"))...))
			heldOn(t, "whole again", out, r)
			flushSticks()
			turnRules.Lock()
			turnRules.m = map[string]turnRule{}
			turnRules.Unlock()
			forgetRulesRead()
			out, r = postOK(t, New(), c.session, groupChat(append(c.after, ranMsg("c4"))...))
			heldOn(t, "after a restart", out, r)
			// what the user says next is a turn of its own, short now
			// (the group's own route: a/small takes no images, so b/big is
			// asked what an earlier one shows, the latest route then)
			out, _ = postOK(t, s, c.session, groupChat(append(c.after, ranMsg("c4"), repliedMsg("fixed"), saidMsg("thanks"))...))
			own := routesOf(s, "group/r")
			r = own[len(own)-1]
			if r.Rule == nil || r.Rule.N != 0 || r.Rule.Held || r.Rule.Waits {
				t.Errorf("the next turn: %s %+v", out, r.Rule)
			}
		})
	}
	// a conversation that names no session has only its first words to be
	// known by: with them gone it is one no model answered, decided anew
	s, _, _ := ruled(t, provider.Rule{Use: "b/big", Tokens: 20000})
	postOK(t, s, "", groupChat(first, repliedMsg("done"), saidMsg(long(25000)), repliedMsg("done"), ask))
	if out, r := postOK(t, s, "", groupChat(ask, ranMsg("c1"))); !strings.Contains(out, "from ka") || r.Rule == nil || r.Rule.N != 0 || r.Rule.Held || r.Rule.Waits {
		t.Errorf("no session, first message dropped: %s %+v", out, r.Rule)
	}
}

// "continue" sent again and again is a turn each time: every one is
// decided afresh as it begins, whether or not the agent dropped the
// earlier ones, and one whose beginning magpie didn't see isn't taken for
// the one before it.
func TestSameWordsAgainAreATurnOfTheirOwn(t *testing.T) {
	for _, word := range []string{"continue", "继续"} {
		t.Run(word, func(t *testing.T) {
			s, _, _ := ruled(t, provider.Rule{Use: "b/big", Tokens: 20000})
			step := func(name string, n int, held bool, messages ...string) {
				t.Helper()
				out, r := postOK(t, s, "sess", groupChat(messages...))
				if r.Rule == nil || r.Rule.N != n || r.Rule.Held != held || r.Rule.Waits {
					t.Fatalf("%s: %s %+v", name, out, r.Rule)
				}
			}
			first, again, done := saidMsg("write a parser"), saidMsg(word), repliedMsg("done")
			step("first turn", 0, false, first)
			step("second", 0, false, first, done, again)
			step("its round", 0, true, first, done, again, ranMsg("c1"))
			read := repliedMsg(long(25000))
			step("third, long now", 1, false, first, done, again, ranMsg("c1"), read, again)
			step("its round", 1, true, first, done, again, ranMsg("c1"), read, again, ranMsg("c2"))
			// the agent dropped the long part, and the word is said again
			step("fourth, short again", 0, false, first, done, again, done, again)
			step("its round", 0, true, first, done, again, done, again, ranMsg("c3"))
			// down to the first message and the word: the turn before had
			// the same count of turns, and it is still a turn of its own
			step("fifth", 1, false, first, read, again)
			step("its round", 1, true, first, read, again, ranMsg("c4"))
			// one more said while the agent was on another model
			out, r := postOK(t, s, "sess", groupChat(first, read, again, done, again, ranMsg("c5")))
			if r.Rule == nil || !r.Rule.Waits || r.Rule.Held {
				t.Fatalf("a turn not seen begin: %s %+v", out, r.Rule)
			}
		})
	}
}
