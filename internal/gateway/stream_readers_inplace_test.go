package gateway

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// loopGuardFeedMade is loopGuard.feed as it was: every write copied into
// pending before its events were read.
func loopGuardFeedMade(g *loopGuard, b []byte) (loopTrip, bool) {
	g.pending = append(g.pending, b...)
	for {
		end := eventEnd(g.pending)
		if end < 0 {
			break
		}
		ev := g.pending[:end]
		think, text, args, raw := eventSays(ev)
		g.pending = g.pending[end:]
		if args != "" {
			if g.args.add(args, !raw) {
				return loopTrip{blank: true, window: g.args.n}, true
			}
			if g.argLoop == nil {
				g.argLoop = &argRepeatRun{}
			}
			if t, ok := g.argLoop.add(args, !raw); ok {
				return t, true
			}
		}
		if think != "" {
			if t, ok := g.think.add(think); ok {
				t.reasoning = true
				return t, true
			}
		}
		if !g.spoke {
			if text != "" {
				g.spoke = true
			} else {
				content, said, reasoning, _ := timingKind(ev)
				g.spoke = said || content && !reasoning
			}
		}
		if text != "" {
			if t, ok := g.text.add(text); ok {
				return t, true
			}
		}
	}
	if len(g.pending) == 0 || len(g.pending) > pendingMost {
		g.pending = nil
	}
	return loopTrip{}, false
}

// inPlaceStreams are replies of each protocol: ones that loop in their
// text, their reasoning or a call's arguments, and ones that don't.
func inPlaceStreams() map[string]string {
	var a, th, chat, resp, blank, fine strings.Builder
	a.WriteString("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"model\":\"claude-x\"}}\n\n")
	th.WriteString(a.String())
	th.WriteString("event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"thinking\",\"thinking\":\"\"}}\n\n")
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&a, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Now I will write the file.\\n\"}}\n\n")
		fmt.Fprintf(&th, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"Wait, let me check again. \"}}\n\n")
		fmt.Fprintf(&chat, "data: {\"id\":\"c\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"再看一下这个文件。\"}}]}\n\n")
		fmt.Fprintf(&resp, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"Same line again\\n\"}\n\n")
		fmt.Fprintf(&fine, "data: {\"id\":\"c\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"word %d \"}}]}\n\n", i)
	}
	blank.WriteString("data: {\"id\":\"c\",\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"function\":{\"name\":\"js\",\"arguments\":\"{\\\"code\\\":\\\"x\"}}]}}]}\n\n")
	pad := strings.Repeat(`\\n`, 1000)
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&blank, "data: {\"id\":\"c\",\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"%s\"}}]}}]}\n\n", pad)
	}
	fine.WriteString("data: {\"id\":\"c\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	// an event that never ends, past what is held of one
	unended := "data: {\"choices\":[{\"delta\":{\"content\":\"" + strings.Repeat("x", pendingMost+1000)
	return map[string]string{"unended": unended, "anthropic": a.String(), "thinking": th.String(), "chat": chat.String(),
		"responses": resp.String(), "blank": blank.String(), "fine": fine.String()}
}

// writeFrom gives w each step bytes of s from one buffer, written over
// with junk once w is done with it, as a writer's caller may.
func writeFrom(s string, step int, w func([]byte) bool) {
	buf := make([]byte, step)
	for i := 0; i < len(s); i += step {
		n := copy(buf, s[i:min(i+step, len(s))])
		stop := w(buf[:n])
		for j := range buf {
			buf[j] = '#'
		}
		if stop {
			return
		}
	}
}

// TestLoopGuardReadsWritesInPlace: the guard, reading each write where it
// is, trips where it tripped when it copied every write, with the same
// part of the stream left pending, at every cut of every stream, and the
// write's bytes written over after it changes nothing.
func TestLoopGuardReadsWritesInPlace(t *testing.T) {
	trips := 0
	for name, s := range inPlaceStreams() {
		for _, step := range []int{1, 5, 64, 333, 4096, len(s)} {
			if len(s) > pendingMost && step < 4096 {
				continue // each write scanned whole: a minute's work
			}
			var g, was loopGuard
			var got, want []string
			writeFrom(s, step, func(b []byte) bool {
				wt, wok := loopGuardFeedMade(&was, append([]byte(nil), b...))
				gt, gok := g.feed(b)
				want = append(want, fmt.Sprintf("%v %+v %d", wok, wt, len(was.pending)))
				got = append(got, fmt.Sprintf("%v %+v %d", gok, gt, len(g.pending)))
				return wok || gok
			})
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("%s, %d bytes a write: read in place\n%s\nwant\n%s", name, step, tail(got), tail(want))
			}
			if name == "unended" && g.pending != nil {
				t.Fatalf("%d bytes a write: %d bytes of an unended event held", step, len(g.pending))
			}
			if string(g.pending) != string(was.pending) {
				t.Fatalf("%s, %d bytes a write: pending %q, want %q", name, step, g.pending, was.pending)
			}
			if strings.HasPrefix(want[len(want)-1], "true") {
				trips++
			}
		}
	}
	if trips < 5*6 {
		t.Fatalf("only %d of the cuts tripped: the streams test little", trips)
	}
}

func tail(l []string) string { return strings.Join(l[max(len(l)-3, 0):], "\n") }

// TestFirstTokenReadsWritesInPlace: what the first token's reader tells of
// a reply read where each write is, the write written over after it, is
// what it tells of the reply written whole.
func TestFirstTokenReadsWritesInPlace(t *testing.T) {
	facts := func(f *firstToken) string {
		return fmt.Sprintf("first %v text %v reasoning %v think %v hidden %v shown %d sum %d began %v off %v read %d pend %q",
			f.first > 0, f.text > 0, f.reasoning > 0, f.think > 0, f.hidden, f.shown, f.sum, f.began, f.off, f.read, f.pend)
	}
	for name, s := range inPlaceStreams() {
		var whole firstToken
		whole.see([]byte(s))
		for _, step := range []int{1, 5, 64, 333, 4096} {
			if len(s) > pendingMost && step < 4096 {
				continue
			}
			var f firstToken
			writeFrom(s, step, func(b []byte) bool { f.see(b); return false })
			if got, want := facts(&f), facts(&whole); got != want {
				t.Errorf("%s, %d bytes a write:\n%s\nwant\n%s", name, step, got, want)
			}
		}
		if whole.sum == 0 && name != "unended" {
			t.Errorf("%s: no content counted", name)
		}
	}
}

// TestStreamReadersCopyNoWholeEvent: a write of whole events is read with
// no copy by the loop guard and the first token's reader.
func TestStreamReadersCopyNoWholeEvent(t *testing.T) {
	ev := []byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Hello there\"}}\n\n")
	var g loopGuard
	var f firstToken
	f.see(ev) // its first text, marked
	i := 0
	n := testenv.AllocsPerRun(50, func() {
		i++
		ev[len(ev)-20] = byte('a' + i%26) // not one unit over and over
		g.feed(ev)
		f.see(ev)
	})
	if n != 0 && !raceOn {
		t.Errorf("%.0f allocations a whole event, want 0", n)
	}
}
