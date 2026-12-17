package agent

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// dshCompactsAt is where dsh's compaction-basic starts compacting a model
// listed with window and maxTokens out, as its resolveCompactSpec works it
// out with the default policy (thresholdRatio 0.8, headroomTokens 65536):
// 0 when it has no budget and fails instead (#2823).
func dshCompactsAt(window, out int) int {
	pressure := window - out - 65536
	if window-out <= 0 || pressure <= 0 {
		return 0
	}
	return min(window*8/10, pressure)
}

// TestDshOutputLeavesCompactionRoom: dsh reserves the maxTokens magpie lists
// a model with, and 65536 more, out of its window before it compacts. A
// vendor's reply limit near the window had dsh compact at 41248 of a 500000
// group (#2823) or fail outright on 524288/524288 (LoKi on Discord) and
// 131072/65536, and 1000000/384000 at 55% whatever thresholdRatio the
// user set (mathfournity on X). On magpie's llm-pi-ai routes a limit at or
// above what dsh asks unlisted (dshDefaultOutput) is not listed, and one
// under it only where dsh still compacts at half of where it would
// without it (dshRouteMaxTokens); the older llm-deepseek
// entry keeps half the window, or a quarter (dshMaxTokens). A Max output
// the user set stays on both.
func TestDshOutputLeavesCompactionRoom(t *testing.T) {
	for _, tc := range []struct {
		name         string
		model        catalog.Model
		route, entry int
	}{
		{"full window", catalog.Model{ID: "space-bunny-free", Context: 524288, Output: 524288}, 0, 196608},
		{"above the window", catalog.Model{ID: "above", Context: 524288, Output: 1048576}, 0, 196608},
		{"group window under its members' output", catalog.Model{ID: "group/smart-split", Context: 500000, Output: 393216}, 0, 184464},
		{"half the window", catalog.Model{ID: "k131", Context: 131072, Output: 65536}, 0, 32768},
		{"within 80%", catalog.Model{ID: "flash", Context: 1000000, Output: 128000}, 0, 128000},
		{"mathfournity's opencode-go flash", catalog.Model{ID: "opencode-go/deepseek-v4.1-flash", Context: 1000000, Output: 384000}, 0, 384000},
		{"mathfournity's longcat", catalog.Model{ID: "opencode-go/longcat-2.5-free", Context: 1000000, Output: 262144}, 0, 262144},
		{"DeepSeek's window and output", catalog.Model{ID: "deepseek/deepseek-flash", Context: 1000000, Output: 393216}, 0, 393216},
		{"Gemini's window and output", catalog.Model{ID: "google/gemini-3-pro", Context: 1048576, Output: 65536}, 0, 65536},
		{"Codex's window and output", catalog.Model{ID: "codex/gpt-5.5", Context: 272000, Output: 128000}, 0, 70464},
		{"a 256K window", catalog.Model{ID: "grok", Context: 256000, Output: 256000}, 0, 64000},
		{"a 200K window", catalog.Model{ID: "ds200", Context: 200000, Output: 393216}, 0, 50000},
		{"a 128K window", catalog.Model{ID: "ds128", Context: 128000, Output: 393216}, 0, 32000},
		{"output under dsh's default", catalog.Model{ID: "openai/gpt-4.1-mini", Context: 400000, Output: 16384}, 16384, 16384},
		{"output under dsh's default on a small window", catalog.Model{ID: "openai/gpt-4o", Context: 128000, Output: 16384}, 16384, 16384},
		{"output just under dsh's default on a 100K window", catalog.Model{ID: "small", Context: 100000, Output: 32000}, 0, 25000},
		{"user output", catalog.Model{ID: "user", Context: 524288, Output: 393216, OutputSet: true}, 393216, 393216},
		{"user full window", catalog.Model{ID: "user-full", Context: 524288, Output: 524288, OutputSet: true}, 524288, 524288},
		{"user output on a 200K window", catalog.Model{ID: "user-200", Context: 200000, Output: 100000, OutputSet: true}, 100000, 100000},
		{"unknown window", catalog.Model{ID: "unknown", Output: 128000}, 0, 128000},
		{"unknown window, small output", catalog.Model{ID: "unknown-small", Output: 8192}, 8192, 8192},
		{"unknown output", catalog.Model{ID: "no-output", Context: 524288}, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range dshKinds {
				r := dshKindConfig(k, []catalog.Model{tc.model}, "", "http://127.0.0.1:3425")
				got := r.Models[0]
				if got.MaxTokens != tc.route || got.ContextWindow != tc.model.Context {
					t.Fatalf("%s: contextWindow %d, maxTokens %d; want %d, %d", k.key, got.ContextWindow, got.MaxTokens, tc.model.Context, tc.route)
				}
				wantDefault := dshDefaultOutput
				if tc.route == 0 && !tc.model.OutputSet {
					wantDefault = max(wantDefault, maxTokens(tc.model))
				}
				if r.DefaultMaxTokens != wantDefault {
					t.Fatalf("%s: defaultMaxTokens %d, want %d", k.key, r.DefaultMaxTokens, wantDefault)
				}
			}
			lines := strings.Join(dshProviderLines("high", []catalog.Model{tc.model}, "http://127.0.0.1:3425"), "\n")
			if tc.entry > 0 && !strings.Contains(lines+"\n", fmt.Sprintf("maxTokens: %d\n", tc.entry)) {
				t.Fatalf("llm-deepseek entry, want maxTokens: %d:\n%s", tc.entry, lines)
			}
			if tc.entry == 0 && strings.Contains(lines, "maxTokens") {
				t.Fatalf("llm-deepseek entry lists a maxTokens for a model of no known output:\n%s", lines)
			}
			if tc.model.Context > 0 && !tc.model.OutputSet {
				floor := min(tc.model.Context/2, dshCompactsAt(tc.model.Context, min(tc.model.Output, tc.model.Context/4)))
				if at := dshCompactsAt(tc.model.Context, tc.entry); at == 0 || at < floor {
					t.Fatalf("dsh compacts %d/%d at %d tokens, under %d", tc.model.Context, tc.entry, at, floor)
				}
			}
		})
	}
}

// TestDshCompactsWhereItsOwnRouteDoes: a model dsh reaches through magpie
// compacts where it does on dsh's own route, which lists no maxTokens for
// a model of pi-ai's catalog and so reserves none: at the smaller of
// thresholdRatio of the window and the window less 65536 of headroom.
// Half-a-window's maxTokens had a 200K model compact at 84464 (42%) and a
// 256K one at 126464 (mathfournity on X: "会导致上下文提前压缩"), and
// Codex's 272000 at 140464 (#2561); any listed limit of 32768 or more
// holds dsh under a ratio the user raised. Only a vendor limit under what
// dsh asks by default (dshDefaultOutput) is listed, and only where dsh
// still compacts at half of where it would without it. What dsh asks for
// a model listed without one is on every route.
func TestDshCompactsWhereItsOwnRouteDoes(t *testing.T) {
	for _, w := range []int{100000, 128000, 131072, 164000, 200000, 256000, 262144, 272000, 400000, 500000, 524288, 1000000, 1048576, 2000000} {
		for _, o := range []int{4096, 16384, 32000, 32768, 50000, 64000, 65536, 128000, 200000, 262144, 384000, 393216, 524288, 1048576} {
			m := catalog.Model{ID: fmt.Sprintf("p/m-%d-%d", w, o), Context: w, Output: o}
			own, vendor := min(w*8/10, w-65536), min(o, w)
			// listed where dsh keeps half of its own route's threshold
			want := 0
			if vendor < dshDefaultOutput && dshCompactsAt(w, vendor) >= own/2 {
				want = vendor
			}
			for _, k := range dshKinds {
				got := dshKindConfig(k, []catalog.Model{m}, "", "http://127.0.0.1:3425").Models[0].MaxTokens
				if got != want {
					t.Fatalf("%s %d/%d: maxTokens %d, want %d; dsh compacts at %d with it, at %d on its own route", k.key, w, o, got, want, dshCompactsAt(w, got), own)
				}
			}
		}
	}
	for _, k := range dshKinds {
		if r := dshKindConfig(k, nil, "", "http://127.0.0.1:3425"); r.DefaultMaxTokens != dshDefaultOutput {
			t.Errorf("%s: route asks %d by default, want %d", k.key, r.DefaultMaxTokens, dshDefaultOutput)
		}
	}
}
