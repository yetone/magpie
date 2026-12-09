package tuidrive

import (
	"io"
	"strings"
	"testing"
)

// readAsked has a terminal read chunks, each one read of the agent's
// pseudo-terminal, with replies, and gives what it answered and drew.
func readAsked(replies []Reply, chunks ...string) (answered, drawn string) {
	var reads []io.Reader
	for _, c := range chunks {
		reads = append(reads, strings.NewReader(c))
	}
	var answers strings.Builder
	s := New()
	s.Replies = replies
	s.pty = struct {
		io.Reader
		io.Writer
	}{io.MultiReader(reads...), &answers}
	s.read()
	return answers.String(), string(s.screen)
}

// A pseudo-terminal's reads split and join what the agent writes: each
// question it asks the terminal is answered once, however the reads cut
// it, and in the order it was asked (#9570, ManTouMT's test).
func TestRepliesAcrossTerminalReads(t *testing.T) {
	for _, tc := range []struct {
		name, ask, answer string
		extra             []Reply
	}{
		{name: "cursor", ask: "\x1b[6n", answer: "\x1b[1;1R"},
		{name: "primary", ask: "\x1b[c", answer: "\x1b[?62;c"},
		{name: "primary-zero", ask: "\x1b[0c", answer: "\x1b[?62;c"},
		{name: "reply", ask: "\x1b[>c", answer: "\x1b[>0;0;0c", extra: []Reply{
			{Ask: "\x1b[>c", Answer: "\x1b[>0;0;0c"},
			{Answer: "an empty ask is never answered"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, c := range []struct {
				chunks []string
				times  int
			}{
				{[]string{tc.ask}, 1},
				{[]string{tc.ask, "ordinary output"}, 1},
				{[]string{tc.ask[:1], tc.ask[1:2], tc.ask[2:]}, 1},
				{[]string{"before" + tc.ask[:2], tc.ask[2:] + "after"}, 1},
				{[]string{tc.ask + tc.ask}, 2},
				{[]string{tc.ask, tc.ask}, 2},
				{[]string{tc.ask[:len(tc.ask)-1], "x"}, 0},
				{[]string{"ordinary output", "more of it"}, 0},
			} {
				answered, drawn := readAsked(tc.extra, c.chunks...)
				if want := strings.Repeat(tc.answer, c.times); answered != want {
					t.Errorf("reads %q: terminal answered %q, want %q", c.chunks, answered, want)
				}
				if want := strings.Join(c.chunks, ""); drawn != want {
					t.Errorf("reads %q: drawn %q, want each byte once", c.chunks, drawn)
				}
			}
		})
	}

	t.Run("in order", func(t *testing.T) {
		chunks := []string{"\x1b[", "c\x1b[6", "n\x1b[", ">c", "ok"}
		answered, drawn := readAsked([]Reply{{Ask: "\x1b[>c", Answer: "\x1b[>0;0;0c"}}, chunks...)
		if want := "\x1b[?62;c\x1b[1;1R\x1b[>0;0;0c"; answered != want {
			t.Errorf("reads %q: terminal answered %q, want %q", chunks, answered, want)
		}
		if want := strings.Join(chunks, ""); drawn != want {
			t.Errorf("drawn %q, want %q", drawn, want)
		}
	})

	// a question that ends where it could begin again is answered for
	// each time it is asked, not for bytes an answered one already used
	t.Run("overlapping", func(t *testing.T) {
		replies := []Reply{{Ask: "\x1b]11;?\x1b]11;?", Answer: "!"}}
		for _, chunks := range [][]string{
			{"\x1b]11;?\x1b]11;?\x1b]11;?"},
			{"\x1b]11;?\x1b]11;?", "\x1b]11;?"},
			{"\x1b]11;?\x1b]1", "1;?\x1b]11;?"},
		} {
			if answered, _ := readAsked(replies, chunks...); answered != "!" {
				t.Errorf("reads %q: terminal answered %q, want one answer", chunks, answered)
			}
		}
	})
}
