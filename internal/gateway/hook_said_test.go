package gateway

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// saidWhole is what hookSaid is to say of body: the folder and the user's
// last words of a parse of all of it.
func saidWhole(t *testing.T, proto provider.Protocol, body []byte) (cwd, query string) {
	t.Helper()
	req, err := parse(proto, body)
	if err != nil {
		return "", ""
	}
	return workDir(req), gatewayQuery(req)
}

// The hooks are told the folder and the words a parse of the whole
// conversation says, as it grows, is rewound or is written over, the
// words longer than are kept at times.
func TestHookSaidAsParsed(t *testing.T) {
	seeds := uint64(12)
	if raceOn {
		seeds = 2
	}
	for proto, heads := range factsHeads {
		t.Run(string(proto), func(t *testing.T) {
			t.Parallel()
			said := map[string]int{}
			long := 0
			for seed := range seeds {
				g := newFactsGrown(proto, 9000+seed, seed%2 != 0)
				g.begin()
				for range 60 + g.r.IntN(100) {
					g.step()
				}
				head := heads[int(seed)%len(heads)]
				for round := range 10 {
					if round > 2 && g.r.IntN(5) == 0 {
						g.els, g.open = g.els[:len(g.els)-g.r.IntN(len(g.els)/3+1)], nil
					}
					if g.r.IntN(4) == 0 && len(g.open) == 0 {
						g.els = append(g.els, fmt.Sprintf(`{"role":"user","content":%s}`,
							factsText(strings.Repeat(fmt.Sprintf("log %d of %d ", round, seed), 1+g.r.IntN(2500)))))
					}
					for range g.r.IntN(5) {
						g.step()
					}
					body := g.body(head)
					cwd, query := saidWhole(t, proto, body)
					if gotCwd, got := hookSaid(proto, body); gotCwd != cwd || got != query {
						t.Fatalf("seed %d, round %d, %d messages: told %q and %.80q, a parse says %q and %.80q", seed, round, len(g.els), gotCwd, got, cwd, query)
					}
					said[query]++
					if len(query) > factsAsked {
						long++
					}
				}
			}
			if !raceOn && (len(said) < 40 || long < 5) {
				t.Fatalf("%d different words said, %d longer than are kept: tells little", len(said), long)
			}
		})
	}
	gemini := []byte(`{"contents":[{"role":"user","parts":[{"text":"<cwd>/Users/kim/app</cwd> fix it"}]},{"role":"model","parts":[{"text":"done"}]}]}`)
	cwd, query := saidWhole(t, provider.Gemini, gemini)
	if gotCwd, got := hookSaid(provider.Gemini, gemini); query == "" || gotCwd != cwd || got != query {
		t.Errorf("Gemini: told %q and %q, a parse says %q and %q", gotCwd, got, cwd, query)
	}
	if cwd, query := hookSaid(provider.Chat, []byte(`{"messages":[`)); cwd != "" || query != "" {
		t.Errorf("told %q and %q of a body that is none", cwd, query)
	}
}

// A conversation that goes on is not parsed whole again for the hooks.
func TestHookSaidReadsLittle(t *testing.T) {
	if raceOn {
		t.Skip("counts allocations")
	}
	for proto := range factsHeads {
		g, head := plainFacts(proto, 11, 1500)
		for range 3 {
			g.step()
			hookSaid(proto, g.body(head))
		}
		body := g.body(head)
		whole := bytesAllocated(func() { saidWhole(t, proto, body) })
		if on := bytesAllocated(func() { hookSaid(proto, body) }); on > whole/4 {
			t.Errorf("%s: %d bytes allocated for the hooks, %d for a parse", proto, on, whole)
		}
	}
}

// Words longer than are kept are kept neither with the facts of a body nor
// with those of a conversation.
func TestFactsKeepNoLongWords(t *testing.T) {
	defer factsPast.forget()
	for proto := range factsHeads {
		for _, c := range []struct {
			size  int
			wordy bool
		}{{factsAsked, false}, {factsAsked + 1, true}} {
			factsPast.forget()
			words := strings.Repeat("w", c.size)
			els := []string{fmt.Sprintf(`{"role":"user","content":%q}`, words)}
			for range 40 {
				els = append(els, `{"role":"assistant","content":"`+strings.Repeat("b", 1000)+`"}`, `{"role":"user","content":""}`)
			}
			list := "messages"
			if proto == provider.Responses {
				list = "input"
			}
			body := (&factsGrown{els: els}).body(`{"model":"m","` + list + `":@}`)
			want := words
			if c.wordy {
				want = ""
			}
			f, on := factsSoFar(proto, body)
			if !on || f.asked != want || f.wordy != c.wordy {
				t.Errorf("%s, %d bytes: read on %t, %d kept, more %t", proto, c.size, on, len(f.asked), f.wordy)
			}
			factsPast.mu.Lock()
			for _, k := range factsPast.kept {
				if k.read.asked != want || k.read.wordy != c.wordy {
					t.Errorf("%s, %d bytes: %d kept of the conversation, more %t", proto, c.size, len(k.read.asked), k.read.wordy)
				}
			}
			factsPast.mu.Unlock()
			if _, got := hookSaid(proto, body); got != words {
				t.Errorf("%s, %d bytes: the hooks are told %d", proto, c.size, len(got))
			}
		}
	}
}
