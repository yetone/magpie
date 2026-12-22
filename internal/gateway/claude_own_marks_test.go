package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/provider"
)

// dshReviewText is a DeepSeek Harness auto review's user text, laid out as
// its reviewUserText (@deepseek-ai/dsh-experimental-auto-review 0.2.1-rc.2)
// lays it out: four sections, each value JSON at two spaces' indent, the
// history the session's instructions and tool calls so far (their results
// are left out), and the call to judge last. calls is how many calls the
// session has made.
func dshReviewText(t *testing.T, calls int) string {
	t.Helper()
	enc := func(v any) string {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		e.SetIndent("", "  ")
		if err := e.Encode(v); err != nil {
			t.Fatal(err)
		}
		return strings.TrimSuffix(b.String(), "\n")
	}
	type block struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	type source struct {
		Kind  string `json:"kind"`
		RPCID string `json:"rpcId,omitempty"`
	}
	type entry struct {
		Kind      string  `json:"kind"`
		Role      string  `json:"role"`
		Source    *source `json:"source,omitempty"`
		Content   []block `json:"content,omitempty"`
		Mode      string  `json:"mode,omitempty"`
		Name      string  `json:"name,omitempty"`
		Arguments string  `json:"arguments,omitempty"`
	}
	instructions := []entry{{Kind: "user-message", Role: "constraint", Source: &source{Kind: "agent-instructions"},
		Content: []block{{"text", strings.Repeat("# Notes for agents\n\nRun the tests before each commit. Keep each change to one goal; 改动只做一件事。\n\n", 450)}}}}
	history := []entry{{Kind: "user-message", Role: "human-instruction", Source: &source{Kind: "user", RPCID: "r1"},
		Content: []block{{"text", "把设置页的高级选项折叠起来，然后跑一遍测试。"}}}}
	call := func(i int) (string, string) {
		if i%3 == 2 {
			// a file written whole: one long line of escaped text
			args, _ := json.Marshal(map[string]string{"path": fmt.Sprintf("src/page%d.ts", i), "content": strings.Repeat(fmt.Sprintf("export const value%d = '设置';\n", i), 120)})
			return "write_file", string(args)
		}
		args, _ := json.Marshal(map[string]string{"command": fmt.Sprintf("rg -n 'advanced' src/ --glob '!*.snap' | head -%d", 40+i)})
		return "bash", string(args)
	}
	for i := range calls {
		name, args := call(i)
		history = append(history, entry{Kind: "tool-call", Role: "fact", Mode: "native", Name: name, Arguments: args})
	}
	name, args := call(calls)
	var parsed any
	json.Unmarshal([]byte(args), &parsed)
	action := map[string]any{
		"mode":        "native",
		"name":        name,
		"description": strings.Repeat("Runs a command in the workspace's shell and returns what it printed. ", 30),
		"parameters":  map[string]any{"type": "object", "properties": map[string]any{"command": map[string]string{"type": "string"}, "path": map[string]string{"type": "string"}, "content": map[string]string{"type": "string"}}},
		"arguments":   parsed,
	}
	return strings.Join([]string{
		"ENVIRONMENT", enc(map[string]string{"cwd": "/Users/someone/work/app"}),
		"PROJECT_INSTRUCTIONS", enc(instructions),
		"FILTERED_HISTORY", enc(history),
		"PENDING_ACTION", enc(action),
	}, "\n\n")
}

const dshReviewPolicy = `You review one pending tool action of a coding session before it runs. Judge its risk from the history and the action alone. Answer with {"risk":"low","decision":"allow"}, {"risk":"medium","decision":"allow"} or a denial with its reason.`

// dshReviewBody is a review as DeepSeek Harness asks it: the policy as
// the system, the text as one user message, no tools, temperature 0.
func dshReviewBody(t *testing.T, from provider.Protocol, text string) []byte {
	t.Helper()
	var v map[string]any
	switch from {
	case provider.Chat:
		v = map[string]any{"model": "claude-sonnet-5", "temperature": 0, "stream": true, "messages": []map[string]any{
			{"role": "system", "content": dshReviewPolicy},
			{"role": "user", "content": text},
		}}
	default:
		v = map[string]any{"model": "claude-sonnet-5", "max_tokens": 4096, "temperature": 0, "stream": true, "system": dshReviewPolicy,
			"messages": []map[string]any{{"role": "user", "content": []map[string]string{{"type": "text", "text": text}}}}}
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// promptCache is Anthropic's prompt cache as far as a run's first message
// goes: an entry is written at each marked block, for everything before
// it, and a mark reads the longest entry at it or up to 20 blocks before.
// What is after the last mark is neither read nor written.
type promptCache struct {
	entries              map[uint64]bool
	read, written, plain int
}

func (c *promptCache) send(blocks []string, marks []int) {
	if c.entries == nil {
		c.entries = map[uint64]bool{}
	}
	prefix := make([]uint64, len(blocks))
	h := fnv.New64a()
	for i, b := range blocks {
		h.Write([]byte(b))
		h.Write([]byte{0})
		prefix[i] = h.Sum64()
	}
	size := func(from, to int) (n int) {
		for _, b := range blocks[from:to] {
			n += len(b)
		}
		return n
	}
	hit := 0
	for _, m := range marks {
		for k := m; k >= 0 && k >= m-20; k-- {
			if c.entries[prefix[k]] {
				hit = max(hit, k+1)
				break
			}
		}
	}
	last := 0
	if len(marks) > 0 {
		last = slices.Max(marks) + 1
	}
	hit = min(hit, last)
	c.read += size(0, hit)
	c.written += size(hit, last)
	c.plain += size(last, len(blocks))
	for _, m := range marks {
		c.entries[prefix[m]] = true
	}
}

// toldBlocks is the first message a fake Claude Code's run was told, as
// what Anthropic is sent: the blocks and the marks magpie put on them, or,
// for a run that keeps Claude Code's own marks, the whole text pasted as
// one block that Claude Code marks at its end.
func toldBlocks(t *testing.T, log string) (blocks []string, marks []int, own bool) {
	t.Helper()
	own = strings.Contains(log, "cache-disabled 1")
	for line := range strings.SplitSeq(log, "\n") {
		told, ok := strings.CutPrefix(line, "told ")
		if !ok {
			continue
		}
		var m struct {
			Message struct {
				Content []struct {
					Text         string         `json:"text"`
					CacheControl map[string]any `json:"cache_control"`
				} `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal([]byte(told), &m); err != nil {
			t.Fatalf("%v: %.200s", err, told)
		}
		var joined strings.Builder
		for i, b := range m.Message.Content {
			if !utf8.ValidString(b.Text) {
				t.Fatalf("block %d isn't whole characters", i)
			}
			blocks = append(blocks, b.Text)
			joined.WriteString(b.Text)
			if b.CacheControl != nil {
				marks = append(marks, i)
			}
		}
		if !own {
			return []string{joined.String()}, []int{0}, false
		}
		return blocks, marks, true
	}
	t.Fatalf("no message told: %.400s", log)
	return
}

// A one-shot request that pastes a long, growing text (DeepSeek Harness's
// auto review, through the Claude Code bridge: BoxMrChen on X, a fifth of a
// week's plan in a morning) reads what the last one wrote, the interactive
// mode on or off, through Messages or Chat: before, each review's run was
// told the text as one block marked at its end, and every review wrote it
// all again.
func TestOneShotReviewsReadTheirCache(t *testing.T) {
	const reviews = 8
	for _, tc := range []struct {
		name string
		tui  bool
		from provider.Protocol
	}{
		{"interactive", true, provider.Anthropic},
		{"interactive chat", true, provider.Chat},
		{"print", false, provider.Anthropic},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// echo as printf: sh's echo turns the told text's escapes into
			// the characters, and the log into lines no JSON reads
			probe := `echo "cache-disabled ${DISABLE_PROMPT_CACHING-unset}" >> $log
echo() { printf '%s\n' "$*"; }`
			var h *resumeHarness
			if tc.tui {
				h = tuiScriptHarness(t, probe)
			} else {
				h = newScriptHarness(t, "ok", probe)
			}
			seen := map[string]bool{}
			var cache promptCache
			sent := 0
			for i := range reviews {
				text := dshReviewText(t, 10+i)
				if i == 0 && len(text) < marksPrintAt {
					t.Fatalf("fixture: a review of %d bytes is under marksPrintAt", len(text))
				}
				body := dshReviewBody(t, tc.from, text)
				path := "/v1/messages"
				if tc.from == provider.Chat {
					path = "/v1/chat/completions"
				}
				r := httptest.NewRequest("POST", path, bytes.NewReader(body))
				w := httptest.NewRecorder()
				if code, msg := h.s.serveClaudeSubscription(w, r, tc.from, h.p, "claude-sonnet-5", body, &Usage{}); code != 200 {
					t.Fatalf("review %d: %d %s", i, code, msg)
				}
				var log string
				for name, l := range h.runs() {
					if !seen[name] {
						seen[name], log = true, l
					}
				}
				if log == "" {
					t.Fatalf("review %d started no run", i)
				}
				blocks, marks, own := toldBlocks(t, log)
				if got := strings.Join(blocks, ""); !strings.Contains(got, text) {
					t.Fatalf("review %d: the run wasn't told the review's text whole", i)
				}
				if len(marks) > 4 {
					t.Fatalf("review %d: %d marks, Anthropic takes 4", i, len(marks))
				}
				before := cache
				cache.send(blocks, marks)
				sent += len(text)
				t.Logf("review %d: %dKB, own marks %v, %d blocks; read %dKB, written %dKB, plain %dKB", i, len(text)>>10, own,
					len(blocks), (cache.read-before.read)>>10, (cache.written-before.written)>>10, (cache.plain-before.plain)>>10)
				if i >= 2 {
					if read := cache.read - before.read; read < len(text)*8/10 {
						t.Errorf("review %d read %d of its %d bytes from the cache", i, read, len(text))
					}
					if written := cache.written - before.written; written > 32<<10 {
						t.Errorf("review %d wrote %d bytes again", i, written)
					}
				}
			}
			t.Logf("%d reviews, %dKB sent: read %dKB, written %dKB, plain %dKB", reviews, sent>>10, cache.read>>10, cache.written>>10, cache.plain>>10)
			if tc.tui {
				// the first review is not known to repeat: it stays in the
				// interactive mode
				if last := ClaudeModeNow().Last; last == nil || last.TUI || last.Why != cacheMarksCode {
					t.Fatalf("the last review's run: %+v", last)
				}
			}
		})
	}
}

// A one-shot request that repeats nothing long, or an agent's turn with
// tools, keeps the interactive mode and Claude Code's own marks.
func TestOneShotOnceKeepsInteractive(t *testing.T) {
	h := tuiScriptHarness(t, `echo "cache-disabled ${DISABLE_PROMPT_CACHING-unset}" >> $log`)
	ask := func(body []byte) {
		t.Helper()
		r := httptest.NewRequest("POST", "/v1/messages", bytes.NewReader(body))
		if code, msg := h.s.serveClaudeSubscription(httptest.NewRecorder(), r, provider.Anthropic, h.p, "claude-sonnet-5", body, &Usage{}); code != 200 {
			t.Fatalf("%d %s", code, msg)
		}
	}
	// two different long pastes, and a short one asked twice
	ask(dshReviewBody(t, provider.Anthropic, strings.Repeat("a document about one thing\n", 4000)))
	ask(dshReviewBody(t, provider.Anthropic, strings.Repeat("another document entirely\n", 4000)))
	short := dshReviewText(t, 1)[:20<<10]
	ask(dshReviewBody(t, provider.Anthropic, short+"first question"))
	ask(dshReviewBody(t, provider.Anthropic, short+"second question"))
	// a long paste asked again, with a tool offered
	long := dshReviewText(t, 10)
	for range 2 {
		var v map[string]any
		json.Unmarshal(dshReviewBody(t, provider.Anthropic, long), &v)
		v["tools"] = []map[string]any{{"name": "read", "input_schema": map[string]any{"type": "object"}}}
		b, _ := json.Marshal(v)
		ask(b)
	}
	runs := h.runs()
	if len(runs) != 6 {
		t.Fatalf("%d runs, want 6", len(runs))
	}
	for _, log := range runs {
		if !strings.Contains(log, "cache-disabled unset") {
			t.Fatalf("a run left the interactive mode: %.300s", log)
		}
	}
}

// Cuts depend on the text up to them only (and, inside a long line, the
// rest of the character there): a text that goes on otherwise after a
// point is cut the same up to it, and never inside a character.
func TestOwnCutsKeepThePrefix(t *testing.T) {
	line := strings.Repeat("长", 3000) // one line of 9000 bytes, no line end
	base := dshReviewText(t, 12) + line + strings.Repeat("x", 30000)
	for _, at := range []int{20000, len(base) - 25000, len(base) - 31000, len(base) - 1} {
		a, b := base[:at]+"\nTAIL ONE", base[:at]+strings.Repeat("other tail\n", 3000)
		ca, cb := ownCuts(a), ownCuts(b)
		var pa, pb []int
		for _, c := range ca {
			if c <= at-utf8.UTFMax {
				pa = append(pa, c)
			}
		}
		for _, c := range cb {
			if c <= at-utf8.UTFMax {
				pb = append(pb, c)
			}
		}
		if !slices.Equal(pa, pb) {
			t.Fatalf("at %d: cuts before the texts differ: %v vs %v", at, pa, pb)
		}
		for _, c := range ca {
			if !utf8.ValidString(a[:c]) {
				t.Fatalf("a cut at %d splits a character", c)
			}
		}
	}
	if len(ownCuts(strings.Repeat("y", ownChunk))) != 0 {
		t.Fatal("a text one block long is cut")
	}
}
