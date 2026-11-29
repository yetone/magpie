package gateway

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Nine lines of five different sentences: punctuation makes 45 units,
// which the low-diversity check alone never finds, however often it loops.
// This is synthetic fixture text; it contains no captured conversation.
func longCycleBlock(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "Check the boundary for module %d. ", i)
		if i%5 == 4 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func TestLoopGuardFindsLongExactCycles(t *testing.T) {
	for _, period := range []int{1, 2, 25, 45, 64} {
		for _, field := range []string{"reasoning_content", "content"} {
			t.Run(fmt.Sprintf("%d/%s", period, field), func(t *testing.T) {
				g := &loopGuard{}
				if _, ok := feedAll(t, g, field, longCycleBlock(100)); ok {
					t.Fatal("ordinary reasoning was stopped")
				}
				trip, ok := feedAll(t, g, field, strings.Repeat(longCycleBlock(period), max(20, loopWindow/period+1)))
				if !ok || trip.window != max(loopWindow/2, 4*period) || trip.reasoning != (field == "reasoning_content") {
					t.Fatalf("cycle not found as expected: %+v, %v", trip, ok)
				}
				if !strings.Contains(trip.message(langEN), "stuck in a loop") || !strings.Contains(trip.message(langEN), "block of "+fmt.Sprint(period)) {
					t.Fatalf("missing cycle explanation: %s", trip.message(langEN))
				}
				if g.think.n+g.text.n > 100+loopWindow+5 {
					t.Fatal("did not stop within one full window of the exact loop")
				}
			})
		}
	}
}

func TestLoopGuardFindsShortCycleBeforePreludeAgesOut(t *testing.T) {
	// The original failure: a long, varied prelude and a nine-line cycle,
	// two lines of which the word-only check ignores. Even 26 copies don't
	// replace its 256 eligible units, so it keeps counting old diversity.
	block := "Inspect the parser\nCompare the state\n100 200\nTrace the input\nRead the output\n300 400\nCheck the boundary\nVerify the result\nPlan the next step\n"
	for _, field := range []string{"reasoning_content", "content"} {
		t.Run(field, func(t *testing.T) {
			g := &loopGuard{}
			if _, ok := feedAll(t, g, field, longCycleBlock(100)); ok {
				t.Fatal("ordinary prelude was stopped")
			}
			trip, ok := feedAll(t, g, field, strings.Repeat(block, 26))
			if !ok || trip.window != 128 || !strings.Contains(trip.message(langEN), "block of 9") {
				t.Fatalf("short cycle after prelude was not found: %+v, %v", trip, ok)
			}
		})
	}
}

func TestLoopGuardLongCycleReadsEveryProtocol(t *testing.T) {
	for _, kind := range []string{"anthropic thinking", "anthropic text", "responses reasoning", "responses text", "chat reasoning", "gemini thought", "gemini text"} {
		t.Run(kind, func(t *testing.T) {
			g := &loopGuard{}
			found := false
			for _, chunk := range pieces(strings.Repeat(longCycleBlock(45), 12), 31) {
				var event string
				s, _ := json.Marshal(chunk)
				switch kind {
				case "anthropic thinking":
					event = `data: {"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":` + string(s) + "}}\n\n"
				case "anthropic text":
					event = `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":` + string(s) + "}}\n\n"
				case "responses reasoning":
					event = `data: {"type":"response.reasoning_text.delta","delta":` + string(s) + "}\n\n"
				case "responses text":
					event = `data: {"type":"response.output_text.delta","delta":` + string(s) + "}\n\n"
				case "chat reasoning":
					event = chatEvent("reasoning", chunk)
				case "gemini thought":
					event = `data: {"candidates":[{"content":{"parts":[{"text":` + string(s) + ",\"thought\":true}]}}]}\r\n\r\n"
				case "gemini text":
					event = `data: {"candidates":[{"content":{"parts":[{"text":` + string(s) + "}]}}]}\n\n"
				}
				if trip, ok := g.feed([]byte(event)); ok {
					if !strings.Contains(trip.message(langEN), "block of 45") {
						t.Fatalf("wrong cycle explanation: %s", trip.message(langEN))
					}
					found = true
					break
				}
			}
			if !found {
				t.Fatal("long cycle was not found")
			}
		})
	}
}

func TestLoopGuardLongCycleKeepsProgress(t *testing.T) {
	var changed, longPrefix, numericRows, quoted, code, caseChanges strings.Builder
	for round := 0; round < 20; round++ {
		for i := 0; i < 45; i++ {
			fmt.Fprintf(&changed, "Check module %d during pass %d.\n", i, round)
			fmt.Fprintf(&longPrefix, "Module %d %s result %d\n", i, strings.Repeat("shared prefix ", 30), round)
			fmt.Fprintf(&numericRows, "Table header for module %d\n%d %d\n", i, round, i)
			fmt.Fprintf(&code, "case %d: return transform_%d(input);\n", round*45+i, i)
		}
		// A repeated quotation separated by a new result is useful writing.
		quoted.WriteString(longCycleBlock(45))
		fmt.Fprintf(&quoted, "The result of pass %d is available.\n", round)
		block := longCycleBlock(45)
		if round%2 != 0 {
			block = strings.ToUpper(block)
		}
		caseChanges.WriteString(block)
	}
	for name, input := range map[string]string{
		"changing results":                changed.String(),
		"changes after the shortened key": longPrefix.String(),
		"changing numeric-only rows":      numericRows.String(),
		"repeated quote with progress":    quoted.String(),
		"generated code":                  code.String(),
		"three exact copies":              strings.Repeat(longCycleBlock(45), 3),
		"case changes between copies":     caseChanges.String(),
	} {
		t.Run(name, func(t *testing.T) {
			for _, field := range []string{"reasoning_content", "content"} {
				g := &loopGuard{}
				if trip, ok := feedAll(t, g, field, input); ok {
					t.Fatalf("normal progress was stopped: %+v", trip)
				}
			}
		})
	}
}

func TestLoopLongCycleEndsReplyAndCancelsUpstream(t *testing.T) {
	for _, x := range loopAsks {
		t.Run(x.name, func(t *testing.T) {
			v := &loopingVendor{reasoning: strings.Repeat(longCycleBlock(45), 100), hold: true, letGo: make(chan bool, 4)}
			gw := cycleGateway(t, v)
			got := askStream(t, gw+x.path, x.body)
			if !strings.Contains(got, x.failed) || !strings.Contains(got, "block of 45") || strings.Contains(got, x.done) {
				t.Fatalf("did not end with a cycle error: %s", got[max(0, len(got)-1000):])
			}
			for range x.asks {
				select {
				case canceled := <-v.letGo:
					if !canceled {
						t.Fatal("looping upstream was not canceled")
					}
				case <-time.After(15 * time.Second):
					t.Fatal("upstream cancellation was not observed")
				}
			}
			if v.asked.Load() != int64(x.asks) {
				t.Fatalf("unexpected retries: %d", v.asked.Load())
			}
		})
	}
}

func cycleGateway(t *testing.T, v *loopingVendor) string {
	t.Helper()
	fresh(t)
	vendor := httptest.NewServer(v)
	t.Cleanup(vendor.Close)
	if err := provider.Save(provider.Provider{ID: "ds", Name: "DeepSeek", Key: "k", Chat: vendor.URL + "/v1", Models: []string{"deepseek-v4-max"}}); err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(New().Front())
	t.Cleanup(gw.Close)
	return gw.URL
}

func TestLoopGuardExactCycleRequiresWords(t *testing.T) {
	for _, words := range []int{0, 31, 32} {
		t.Run(fmt.Sprint(words), func(t *testing.T) {
			var block strings.Builder
			for i := range 64 {
				if i < words {
					fmt.Fprintf(&block, "Inspect module %d\n", i)
				} else {
					fmt.Fprintf(&block, "%d %d\n", i, i+100)
				}
			}
			g := &loopGuard{}
			if _, ok := feedAll(t, g, "content", longCycleBlock(100)); ok {
				t.Fatal("ordinary prelude was stopped")
			}
			trip, ok := feedAll(t, g, "content", strings.Repeat(block.String(), 20))
			if want := words == 32; ok != want {
				t.Fatalf("word count %d: loop=%t, want %t: %+v", words, ok, want, trip)
			}
		})
	}
}

func TestLoopGuardExactCycleOffAndRetry(t *testing.T) {
	for _, optOut := range []bool{false, true} {
		t.Run(fmt.Sprint(optOut), func(t *testing.T) {
			v := &loopingVendor{reasoning: strings.Repeat(longCycleBlock(45), 12), loops: 1, hold: !optOut, letGo: make(chan bool, 4)}
			gw := cycleGateway(t, v)
			if err := settings.Save(settings.Settings{NoLoopGuard: optOut}); err != nil {
				t.Fatal(err)
			}
			got := askStream(t, gw+loopAsks[0].path, loopAsks[0].body)
			if !strings.Contains(got, loopAsks[0].done) || strings.Contains(got, loopGuardSaid) || !strings.Contains(got, "parse() now takes .toml") {
				t.Fatalf("the reply did not complete: %s", got[max(0, len(got)-1000):])
			}
			wantCalls := int64(2)
			if optOut {
				wantCalls = 1
			}
			if gotCalls := v.asked.Load(); gotCalls != wantCalls {
				t.Fatalf("upstream asked %d times, want %d", gotCalls, wantCalls)
			}
			var canceled int
			for range wantCalls {
				select {
				case wasCanceled := <-v.letGo:
					if wasCanceled {
						canceled++
					}
				case <-time.After(15 * time.Second):
					t.Fatal("upstream did not finish")
				}
			}
			if !optOut && canceled != 1 || optOut && canceled != 0 {
				t.Fatalf("upstream cancellations=%d, optout=%t", canceled, optOut)
			}
		})
	}
}

func BenchmarkLoopGuardExactCycleScan(b *testing.B) {
	for _, units := range []int{256, 4096} {
		b.Run(fmt.Sprint(units), func(b *testing.B) {
			input := longCycleBlock(units)
			b.SetBytes(int64(len(input)))
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				r := &unitRun{}
				if trip, ok := r.add(input); ok {
					b.Fatalf("ordinary progress was stopped: %+v", trip)
				}
			}
		})
	}
}
