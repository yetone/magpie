package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/codexsummary"
	"github.com/yetone/magpie/internal/provider"
)

// piSummary is the user message Pi (1.11) puts in place of what it
// compacted, the most recent messages kept after it.
const piSummary = "The conversation history before this point was compacted into the following summary:\n\n<summary>\nThe parser deadlocks under load; a lock is taken twice.\n</summary>"

// stayUpstreams saves a provider for each sealer, by its name, its key
// "k-<name>", all serving model m over the Responses API.
func stayUpstreams(t *testing.T, ups ...*sealer) {
	t.Helper()
	for _, u := range ups {
		up := httptest.NewServer(http.Handler(u))
		t.Cleanup(up.Close)
		if err := provider.Save(provider.Provider{ID: u.name, Name: strings.ToUpper(u.name), Key: "k-" + u.name, Models: []string{"m"}, Responses: up.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
	}
}

func stayGroup(t *testing.T, g provider.Group) {
	t.Helper()
	g.Name = g.ID
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
}

// rUser, rSaid, rCalled and rSeal are the items of a Responses input.
func rUser(text string) string {
	return `{"type":"message","role":"user","content":[{"type":"input_text","text":` + quote(text) + `}]}`
}

func rSaid(text string) string {
	return `{"type":"message","role":"assistant","content":[{"type":"output_text","text":` + quote(text) + `}]}`
}

func rCalled(id string) string {
	return `{"type":"function_call","call_id":"` + id + `","name":"bash","arguments":"{}"},{"type":"function_call_output","call_id":"` + id + `","output":"ok"}`
}

func rSeal(by string) string {
	return `{"type":"reasoning","id":"rs_` + by + `","summary":[],"encrypted_content":"sealed-by-` + by + `"}`
}

// stayAsk posts a Responses request to group/r in session, system its
// instructions, and gives the provider that answered.
func stayAsk(t *testing.T, s *Server, session, system string, items ...string) (string, Route) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"group/r","stream":true,"instructions":`+quote(system)+`,"input":[`+join(items...)+`]}`))
	req.Header.Set("session_id", session)
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	_, who, _ := strings.Cut(rec.Body.String(), `"from `)
	who, _, _ = strings.Cut(who, `"`)
	return who, lastRoute(s)
}

const piPreamble = "You are an expert coding assistant operating inside pi."

// piCompacts is Pi's own ask for the summary, a request of its own with
// the conversation written out in one message.
func piCompacts(t *testing.T, s *Server, session string) (string, Route) {
	t.Helper()
	return stayAsk(t, s, session, "You are a context summarization assistant. Your task is to read a conversation between a user and an AI coding assistant.", rUser("<conversation>\n[User]: the parser deadlocks\n</conversation>\n\nCreate a structured summary."))
}

// The issue's own shape (netfishx on X, #11530): a group whose rule sends
// compactions to a model of their own, its default a group in it that
// keeps a session with one provider (Stays) while pacing two. Pi kept its
// last messages behind the summary, the first provider's sealed reasoning
// in them. The session goes on where it was, though pacing now puts the
// other first.
func TestCompactionElsewhereKeepsNestedStay(t *testing.T) {
	fresh(t)
	oc, cc, agy := &sealer{name: "oc"}, &sealer{name: "cc"}, &sealer{name: "agy"}
	stayUpstreams(t, oc, cc, agy)
	soon := time.Now().Add(3 * 24 * time.Hour)
	windows := map[string]provider.Allowance{"k-oc": week(10, soon), "k-cc": week(80, soon)}
	keyWindows(t, windows)
	stayGroup(t, provider.Group{ID: "muse", Members: []string{"oc/m", "cc/m"}, Routing: provider.Pace, Affinity: provider.AffinitySession})
	stayGroup(t, provider.Group{ID: "r", Members: []string{"group/muse", "agy/m"}, Routing: provider.Ordered, Affinity: provider.AffinityTurn, Rules: []provider.Rule{{Use: "agy/m", Compact: true}}})
	s := New()
	first := rUser("the parser deadlocks under load, find out why")
	if who, r := stayAsk(t, s, "pi-1", piPreamble, first); who != "oc" {
		t.Fatalf("first turn on %s: %+v", who, r.Affinity)
	}
	said := []string{rSeal("oc"), rCalled("c1"), rSeal("oc"), rSaid("a lock is taken twice")}
	if who, r := stayAsk(t, s, "pi-1", piPreamble, append(append([]string{first}, said...), rUser("fix it"))...); who != "oc" {
		t.Fatalf("second turn on %s: %+v", who, r.Affinity)
	}
	windows["k-oc"], windows["k-cc"] = week(80, soon), week(10, soon) // pacing puts cc first now
	if who, r := piCompacts(t, s, "pi-1"); who != "agy" || r.Rule == nil || !r.Rule.Compact {
		t.Fatalf("compaction on %s: %+v", who, r.Rule)
	}
	kept := append([]string{rUser(piSummary)}, said...)
	who, r := stayAsk(t, s, "pi-1", piPreamble, append(kept, rUser("now add a test"))...)
	if who != "oc" || r.Affinity == nil || !r.Affinity.Kept || r.Affinity.Why != "session" {
		t.Errorf("after the compaction on %s: %+v", who, r.Affinity)
	}
	// and the next, its key the summary's now
	if who, r := stayAsk(t, s, "pi-1", piPreamble, append(kept, rUser("now add a test"), rSaid("added"), rUser("run it"))...); who != "oc" {
		t.Errorf("the turn after on %s: %+v", who, r.Affinity)
	}
	if got := cc.sent(); len(got) != 0 {
		t.Errorf("cc was asked %q", got)
	}
}

// A group with a rule keeps its conversations by their first words, which
// a compaction that replaces the first message changes: what it kept of
// one goes on past Pi's and Claude Code's compactions, with the
// compaction sent elsewhere by its rule or answered where the
// conversation is, for every Stays that holds a session, and for a turn
// that goes on after it whatever the Stays.
func TestCompactionKeepsRuledStay(t *testing.T) {
	for _, stays := range []string{provider.AffinitySession, provider.AffinityStrict, provider.AffinityTurn, ""} {
		for _, rule := range []provider.Rule{{Use: "z/m", Compact: true}, {Use: "z/m", Tokens: 200000}} {
			for _, within := range []bool{false, true} {
				if !within && (stays == provider.AffinityTurn || stays == "") {
					continue // a new turn of these is routing's
				}
				t.Run(fmt.Sprintf("stays=%q compact=%v within=%v", stays, rule.Compact, within), func(t *testing.T) {
					fresh(t)
					a, b, z := &sealer{name: "a", down: true}, &sealer{name: "b"}, &sealer{name: "z"}
					stayUpstreams(t, a, b, z)
					stayGroup(t, provider.Group{ID: "r", Members: []string{"a/m", "b/m", "z/m"}, Routing: provider.Ordered, Affinity: stays, Rules: []provider.Rule{rule}})
					s := New()
					first := "the parser deadlocks under load, find out why"
					// Pi, over the Responses API
					if who, _ := stayAsk(t, s, "pi", piPreamble, rUser(first)); who != "b" {
						t.Fatalf("first turn on %s", who)
					}
					// Claude Code, over the Messages API
					if out, _ := ccMessages(t, s, "cc", ccUser(first)); !strings.Contains(out, "from b") {
						t.Fatalf("first turn: %s", out)
					}
					a.down = false
					noRests()
					want := "b"
					if rule.Compact && stays != provider.AffinityStrict {
						want = "z" // Strict lets no rule take it out
					}
					if rule.Compact || stays == provider.AffinitySession || stays == provider.AffinityStrict {
						if who, r := piCompacts(t, s, "pi"); who != want {
							t.Errorf("Pi's compaction on %s: %+v", who, r.Affinity)
						}
					}
					if out, r := ccMessages(t, s, "cc", join(ccUser(first), ccTool("t1"), ccResult("t1", ccCompactAsk))); !strings.Contains(out, "from "+want) {
						t.Errorf("Claude Code's compaction: %s %+v", out, r.Affinity)
					}
					pi, cc := []string{rUser(piSummary), rCalled("c1")}, []string{ccUser(ccSummary), ccTool("t1"), ccResult("t1")}
					if !within {
						pi, cc = append(pi, rSaid("ok"), rUser("now add a test")), append(cc, `{"role":"assistant","content":"ok"}`, ccUser("now add a test"))
					}
					if who, r := stayAsk(t, s, "pi", piPreamble, pi...); who != "b" || r.Affinity == nil || r.Affinity.Why == "first" {
						t.Errorf("Pi after it on %s: %+v", who, r.Affinity)
					}
					on := "b"
					if stays == "" {
						on = "a" // Auto routes anew after a summary it knows, rules or not
					}
					if out, r := ccMessages(t, s, "cc", join(cc...)); !strings.Contains(out, "from "+on) || r.Affinity == nil || r.Affinity.Why == "first" {
						t.Errorf("Claude Code after it: %s %+v", out, r.Affinity)
					}
				})
			}
		}
	}
}

// A group in the group that keeps a session with one key or account
// (Stays: Session or Strict) keeps it, whatever the group asked for says
// of its own: at a plain new turn, and past a compaction, a rule's of
// either group or its own, of Pi, Claude Code or Codex, for every way the
// group routes, one or two groups down. Without a Stays of its own it is
// routing's, as before.
func TestNestedGroupKeepsItsOwnStays(t *testing.T) {
	first := "the parser deadlocks under load, find out why"
	events := []struct {
		name string
		does func(t *testing.T, s *Server) (string, Route) // what happens, and the turn after it
	}{
		{"new turn", func(t *testing.T, s *Server) (string, Route) {
			return stayAsk(t, s, "one", piPreamble, rUser(first), rSaid("ok"), rUser("fix it"))
		}},
		{"Pi's compaction", func(t *testing.T, s *Server) (string, Route) {
			piCompacts(t, s, "one")
			return stayAsk(t, s, "one", piPreamble, rUser(piSummary), rCalled("c1"), rSaid("ok"), rUser("fix it"))
		}},
		{"Codex's compaction", func(t *testing.T, s *Server) (string, Route) {
			stayAsk(t, s, "one", "You are Codex.", rUser(first), rSaid("ok"), rUser("You are performing a CONTEXT CHECKPOINT COMPACTION. Create a handoff summary."))
			return stayAsk(t, s, "one", "You are Codex.", rUser(first), rUser(codexsummary.Prefix+"\nthe parser was split"), rUser("fix it"))
		}},
		{"Claude Code's compaction", func(t *testing.T, s *Server) (string, Route) {
			ccMessages(t, s, "cc", join(ccUser(first), ccTool("t1"), ccResult("t1", ccCompactAsk)))
			out, r := ccMessages(t, s, "cc", join(ccUser(ccSummary), `{"role":"assistant","content":"ok"}`, ccUser("fix it")))
			_, who, _ := strings.Cut(out, `"from `)
			who, _, _ = strings.Cut(who, `"`)
			return who, r
		}},
	}
	rules := []struct {
		name         string
		outer, inner []provider.Rule
	}{
		{"no rule", nil, nil},
		{"the group's compaction rule", []provider.Rule{{Use: "z/m", Compact: true}}, nil},
		{"its own compaction rule", nil, []provider.Rule{{Use: "y/m", Compact: true}}},
	}
	ways := []string{provider.Pace}
	if !testing.Short() {
		ways = []string{"", provider.Ordered, provider.Rotate, provider.LeastUsed, provider.Pace, provider.Weighted, provider.FreeFirst, provider.Fastest, provider.Cheapest, provider.Drain, provider.PaceDrain}
	}
	soon := time.Now().Add(3 * 24 * time.Hour)
	run := func(t *testing.T, way, stays string, deep int, ruled int, does func(*testing.T, *Server) (string, Route)) (string, Route) {
		t.Helper()
		fresh(t)
		a, b, y, z := &sealer{name: "a", down: true}, &sealer{name: "b"}, &sealer{name: "y"}, &sealer{name: "z"}
		stayUpstreams(t, a, b, y, z)
		windows := map[string]provider.Allowance{"k-a": week(80, soon), "k-b": week(10, soon), "k-y": week(95, soon)}
		keyWindows(t, windows)
		stayGroup(t, provider.Group{ID: "in", Members: []string{"a/m", "b/m", "y/m"}, Routing: way, Affinity: stays, Rules: rules[ruled].inner})
		under := "group/in"
		if deep == 2 {
			stayGroup(t, provider.Group{ID: "mid", Members: []string{under}, Routing: provider.Ordered})
			under = "group/mid"
		}
		stayGroup(t, provider.Group{ID: "r", Members: []string{under, "z/m"}, Routing: provider.Ordered, Affinity: provider.AffinityTurn, Rules: rules[ruled].outer})
		s := New()
		if who, r := stayAsk(t, s, "one", piPreamble, rUser(first)); who != "b" {
			t.Fatalf("first turn on %s: %+v", who, r.Affinity)
		}
		if out, r := ccMessages(t, s, "cc", ccUser(first)); !strings.Contains(out, "from b") {
			t.Fatalf("first turn: %s %+v", out, r.Affinity)
		}
		a.down = false
		noRests()
		windows["k-a"], windows["k-b"] = week(10, soon), week(80, soon)
		return does(t, s)
	}
	for _, way := range ways {
		moved := 0 // the times routing itself would have moved it
		downs, rls, evs, keeps := []int{1, 2}, rules, events, []string{provider.AffinitySession, provider.AffinityStrict}
		if way != provider.Pace { // what comes after the way of routing is the same for each
			downs, rls, evs, keeps = downs[:1], rls[:1], evs[:2], keeps[:1]
		}
		for _, deep := range downs {
			for i, rl := range rls {
				for _, ev := range evs {
					for _, stays := range keeps {
						t.Run(fmt.Sprintf("way=%q %d down, %s, %s, %s", way, deep, rl.name, ev.name, stays), func(t *testing.T) {
							who, r := run(t, way, stays, deep, i, ev.does)
							if who != "b" || r.Affinity == nil || !r.Affinity.Kept || r.Affinity.Why != stays {
								t.Errorf("on %s: %+v", who, r.Affinity)
							}
						})
					}
				}
			}
			t.Run(fmt.Sprintf("way=%q %d down, no Stays", way, deep), func(t *testing.T) {
				if who, _ := run(t, way, "", deep, 0, events[0].does); who != "b" {
					moved++
				}
			})
		}
		if moved == 0 {
			t.Logf("way %q would have kept it on b by itself", way)
		}
	}
}

// In turn goes round the members of the group asked for: a group in it
// that keeps a session is one of them, not one for each of its own, so
// the turn after it goes to the next member, and back to where the group
// has the conversation.
func TestInTurnPassesOverANestedStay(t *testing.T) {
	for _, stays := range []string{provider.AffinitySession, provider.AffinityStrict} {
		for _, on := range []string{"a", "b"} { // the first of its own, and the last
			fresh(t)
			a, b, z := &sealer{name: "a", down: on == "b"}, &sealer{name: "b"}, &sealer{name: "z"}
			stayUpstreams(t, a, b, z)
			stayGroup(t, provider.Group{ID: "in", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered, Affinity: stays})
			stayGroup(t, provider.Group{ID: "r", Members: []string{"group/in", "z/m"}, Routing: provider.Rotate, Affinity: provider.AffinityTurn})
			s := New()
			items := []string{rUser("turn 0")}
			var went []string
			for i := range 8 {
				who, _ := stayAsk(t, s, "one", piPreamble, items...)
				went = append(went, who)
				if who == "b" && a.down {
					a.down = false // ready again, and ahead of b in its group
					noRests()
				}
				items = append(items, rSaid("ok"), rUser(fmt.Sprintf("turn %d", i+1)))
			}
			if got := strings.Join(went, " "); got != strings.TrimSpace(strings.Repeat(on+" z ", 4)) && got != strings.TrimSpace(strings.Repeat("z "+on+" ", 4)) {
				t.Errorf("%s, on %s: the turns went to %s", stays, on, got)
			}
		}
	}
}
