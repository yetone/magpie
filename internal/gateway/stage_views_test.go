package gateway

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// anthropicStages are a Messages relay's stages, as passthrough runs them:
// ints, then toolIDs and thinkSigs (its out), each given what the one before
// gave, and what the last gives copied before the first is written again.
type anthropicStages struct {
	ints      *intTidy
	toolIDs   *toolUseIDs
	thinkSigs *sigFieldTidy
}

func newAnthropicStages() *anthropicStages {
	return &anthropicStages{
		ints:      &intTidy{proto: provider.Anthropic, sse: true},
		toolIDs:   &toolUseIDs{sse: true},
		thinkSigs: &sigFieldTidy{sse: true},
	}
}

func (s *anthropicStages) write(b []byte) []byte {
	return s.thinkSigs.write(s.toolIDs.write(s.ints.write(b)))
}

func (s *anthropicStages) flush() []byte {
	var got []byte
	got = append(got, s.thinkSigs.write(s.toolIDs.write(s.ints.flush()))...)
	got = append(got, s.thinkSigs.write(s.toolIDs.flush())...)
	return append(got, s.thinkSigs.flush()...)
}

// free is passthrough's end: the stages' arrays go to the next reply's.
func (s *anthropicStages) free() {
	s.ints.buf.free()
	s.toolIDs.buf.free()
	s.thinkSigs.buf.free()
}

// stageStream is a Messages stream of n text deltas, with what each stage
// changes in it when edits: an unsigned thinking block, a call's 2500.0,
// and a tool_use id said twice.
func stageStream(n int, edits bool) string {
	var b strings.Builder
	ev := func(typ, data string) { fmt.Fprintf(&b, "event: %s\ndata: %s\n\n", typ, data) }
	ev("message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"usage":{"input_tokens":3,"output_tokens":0}}}`)
	if edits {
		ev("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`)
		ev("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Plan the edit."}}`)
		ev("content_block_stop", `{"type":"content_block_stop","index":0}`)
	}
	ev("content_block_start", `{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`)
	for i := range n {
		ev("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"word %d of the reply, "}}`, i))
		if edits && i == n/2 {
			for k, id := range []string{"toolu_a", "toolu_a"} {
				idx := 2 + k
				ev("content_block_start", fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":"%s","name":"resize","input":{}}}`, idx, id))
				ev("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":"{\"width\": 2500.0}"}}`, idx))
				ev("content_block_stop", fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, idx))
			}
		}
	}
	ev("message_stop", `{"type":"message_stop"}`)
	return b.String()
}

// TestStagesGiveWhatTheyGotWhole: a Messages stream through ints, toolIDs
// and thinkSigs, read in pieces of every size, comes out as read whole, its
// edits made; one with nothing to edit comes out as it came. Each stage gives
// on a view of its own bytes, which its next write moves; the reply copied
// after each write, as passthrough's pending does, never sees one moved.
func TestStagesGiveWhatTheyGotWhole(t *testing.T) {
	for _, edits := range []bool{false, true} {
		in := []byte(stageStream(300, edits))
		var whole string
		for _, step := range []int{len(in), 1, 7, 64, 1000, 4096, 32 << 10} {
			s := newAnthropicStages()
			var got []byte
			for i := 0; i < len(in); i += step {
				got = append(got, s.write(in[i:min(i+step, len(in))])...)
			}
			got = append(got, s.flush()...)
			// the id said again is salted anew in each reply
			got = saltedIDs.ReplaceAll(got, []byte(`"id":"SALTED"`))
			if step == len(in) {
				whole = string(got)
				continue
			}
			if string(got) != whole {
				t.Fatalf("edits %v, pieces of %d: differs from read whole at byte %d", edits, step, firstDiff(string(got), whole))
			}
		}
		if !edits {
			if whole != string(in) {
				t.Fatalf("a stream with nothing to edit changed at byte %d", firstDiff(whole, string(in)))
			}
			continue
		}
		for _, want := range []string{`"signature":""`, `{\"width\": 2500}`, `"id":"toolu_a"`} {
			if !strings.Contains(whole, want) {
				t.Errorf("not edited: no %s", want)
			}
		}
		if strings.Count(whole, `"id":"toolu_a"`) != 1 || strings.Count(whole, `"id":"SALTED"`) != 1 || strings.Contains(whole, "2500.0") {
			t.Errorf("an edit is missing:\n%s", whole)
		}
	}
}

var saltedIDs = regexp.MustCompile(`"id":"` + regexp.QuoteMeta(anthropicIDMark) + `[A-Za-z0-9_-]+"`)

func firstDiff(a, b string) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}

// TestStagesCopyNothingUnchanged: lines no stage changes go through all
// three with no allocation once their buffers have grown, text and thinking
// alike (thinkSigs reads each thinking line); each copied the whole reply
// again before.
func TestStagesCopyNothingUnchanged(t *testing.T) {
	text := stageStream(2000, false)
	thinking := strings.ReplaceAll(text, `"type":"text_delta","text":`, `"type":"thinking_delta","thinking":`)
	for name, stream := range map[string]string{"text": text, "thinking": thinking} {
		in := []byte(stream)
		s := newAnthropicStages()
		const piece = 4 << 10
		for i := 0; i < 8*piece; i += piece {
			s.write(in[i : i+piece])
		}
		at := 8 * piece
		n := testenv.AllocsPerRun(50, func() {
			s.write(in[at : at+piece])
			at += piece
		})
		if n != 0 && !raceOn {
			t.Errorf("%s: %.0f allocations a %d-byte read, want 0", name, n, piece)
		}
	}
}

// TestStageViewHolds: what a stage gave on stays as it was through the
// stage's next write, and can be appended to by the stage after it without
// writing over what the stage still holds.
func TestStageViewHolds(t *testing.T) {
	var s stageBuf
	s.add([]byte("data: a\n\ndata: b"))
	v := s.give(len("data: a\n\n"))
	_ = append(v, "XXXXXXX"...)
	s.add([]byte("b\n\ndata: c"))
	w := s.give(len("data: bb\n\n"))
	if string(v) != "data: a\n\n" || string(w) != "data: bb\n\n" {
		t.Fatalf("views %q and %q, want the events given", v, w)
	}
	if got := string(s.take()); got != "data: c" {
		t.Fatalf("held %q, want %q", got, "data: c")
	}
}
