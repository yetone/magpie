package gateway

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// loopInTail is the guard as it was: the newest tailItems items parsed on
// every turn, to compare the newest two.
func loopInTail(from provider.Protocol, body []byte) (toolLoop, bool) {
	tail := tailOf(from, body)
	if (from == provider.Anthropic || from == provider.Chat) && !textToolNotes(tail) {
		return toolLoop{}, false
	}
	req, err := parse(from, tail)
	if err != nil {
		return toolLoop{}, false
	}
	return toolLoopOf(req.Messages)
}

// The guard's first look at the newest few items finds every loop the
// whole tail does, with the same count, on each API: conversations of a
// few turns or of many, before a loop, in one, and past one.
func TestToolLoopPeekFindsWhatTheTailDoes(t *testing.T) {
	same := func(int) (string, string) { return `{"cmd":"ls src"}`, "parser.rs\nlexer.rs\n" }
	waits := func(int) (string, string) { return `{"duration_ms":60000}`, "slept" }
	for _, from := range []provider.Protocol{provider.Responses, provider.Chat, provider.Anthropic, provider.Gemini} {
		for _, before := range []int{0, 1, 3, 30} {
			for _, looped := range []int{0, 1, 2, 3, toolLoopRepeats - 1, toolLoopRepeats, toolLoopStops, 20, 40} {
				for _, last := range []exchangeOfTurn{same, waits} {
					turn := func(i int) (string, string) {
						if i < before {
							return pollJob(i)
						}
						return last(i)
					}
					tails := [][]string{nil}
					if from == provider.Anthropic {
						tails = append(tails, []string{`{"role":"user","content":"and now?"}`})
					}
					for _, tail := range tails {
						body := []byte(toolTurns(from, before+looped, turn, true, tail...))
						want, wantOK := loopInTail(from, body)
						_, got, gotOK := loopIn(from, body)
						if gotOK != wantOK || got.turns != want.turns {
							t.Errorf("%s, %d turns then %d the same, tail %q: the peek found %v (%d turns), the tail %v (%d)",
								from, before, looped, tail, gotOK, got.turns, wantOK, want.turns)
						}
					}
				}
			}
		}
	}
}

// A long conversation in no loop is told so from its newest few items:
// the guard parsed the newest tailItems of every request (~0.55 MB a
// 370 KB Claude Code turn) to compare two turns.
func TestToolLoopPeekReadsFewItems(t *testing.T) {
	result := strings.Repeat("fn parse() {}\n", 150) // ~2 KB
	turn := func(i int) (string, string) {
		return fmt.Sprintf(`{"command":"sed -n %d,200p src/parser.rs"}`, i), result
	}
	body := []byte(toolTurns(provider.Anthropic, 200, turn, true))
	if _, _, ok := loopIn(provider.Anthropic, body); ok {
		t.Fatal("different calls taken for a loop")
	}
	tail := allocatedEach(func() { loopInTail(provider.Anthropic, body) })
	peek := allocatedEach(func() { loopIn(provider.Anthropic, body) })
	t.Logf("%d B body: the tail's read %d B, the peek %d B", len(body), tail, peek)
	if peek*3 > tail {
		t.Errorf("the guard allocated %d B for a conversation in no loop, the whole tail's read %d B: it parsed more than the newest few items", peek, tail)
	}
}

// The guard's first look reads the conversation alone: a Claude Code
// request's system and tools (~73 KB) were copied and parsed with the
// newest few items on every turn. What it finds is what the whole tail
// finds, looping or not, with a long system and tools beside it.
func TestToolLoopPeekLeavesTheRestOut(t *testing.T) {
	big := strings.Repeat("You are Claude Code. Use the tools <well>. ", 1500) // ~70 KB
	tools := `"tools":[` + strings.Repeat(`{"name":"Bash","description":`+quoteJSON(big[:4000])+`,"input_schema":{"type":"object","properties":{"command":{"type":"string"}}}},`, 6) + `{"name":"Read","input_schema":{"type":"object"}}],`
	widen := map[provider.Protocol]string{
		provider.Anthropic: `{"system":` + quoteJSON(big) + `,` + tools,
		provider.Responses: `{"instructions":` + quoteJSON(big) + `,`,
		provider.Chat:      `{"user":` + quoteJSON(big) + `,`,
		provider.Gemini:    `{"systemInstruction":{"parts":[{"text":` + quoteJSON(big) + `}]},`,
	}
	same := func(int) (string, string) { return `{"cmd":"ls src"}`, "parser.rs\nlexer.rs\n" }
	differ := func(i int) (string, string) {
		return fmt.Sprintf(`{"cmd":"sed -n %d,200p src/parser.rs"}`, i), strings.Repeat("fn parse() {}\n", 150)
	}
	for from, open := range widen {
		for _, looped := range []int{0, toolLoopRepeats - 1, toolLoopRepeats, toolLoopStops, 40} {
			for name, last := range map[string]exchangeOfTurn{"same": same, "differ": differ} {
				turn := func(i int) (string, string) {
					if i < 30 {
						return pollJob(i)
					}
					return last(i)
				}
				body := []byte(open + toolTurns(from, 30+looped, turn, true)[1:])
				peek, whole := peekOf(from, body)
				if whole || bytes.Contains(peek, []byte("Claude Code")) || len(peek)*2 > len(body) {
					t.Fatalf("%s: the peek is %d of %d bytes (whole %v), with the rest of the request", from, len(peek), len(body), whole)
				}
				want, wantOK := loopInTail(from, body)
				_, got, gotOK := loopIn(from, body)
				if gotOK != wantOK || got.turns != want.turns {
					t.Errorf("%s, %d %s turns: the peek found %v (%d turns), the tail %v (%d)", from, looped, name, gotOK, got.turns, wantOK, want.turns)
				}
			}
		}
	}
	// no loop, told from the peek, for a fraction of what a peek with the
	// rest of the request allocated
	body := []byte(widen[provider.Anthropic] + toolTurns(provider.Anthropic, 200, differ, true)[1:])
	if _, _, ok := loopIn(provider.Anthropic, body); ok {
		t.Fatal("different calls taken for a loop")
	}
	withRest := allocatedEach(func() {
		tail, _ := tailOfN(provider.Anthropic, body, peekItems)
		_, _ = parse(provider.Anthropic, tail)
	})
	alone := allocatedEach(func() { loopIn(provider.Anthropic, body) })
	t.Logf("%d B body: a peek with the rest %d B, alone %d B", len(body), withRest, alone)
	if alone*2 > withRest {
		t.Errorf("the peek allocated %d B, with the rest of the request %d B: it still reads more than the conversation", alone, withRest)
	}
}
