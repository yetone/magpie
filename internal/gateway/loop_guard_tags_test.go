package gateway

import (
	"fmt"
	"strings"
	"testing"
)

// rgb_cn on X: an agent's reply was stopped as "its last 256 lines and
// sentences all among the same 4 ("</read>" "<read>" "<-Leisurely read</"
// "<read</>")". A line with no word in it isn't counted, so markup written
// a tag a line, with numbers between its tags, read as a loop of its tags.

// tagLoop is the reporter's four fragments, as the notice quoted them,
// written a line each in no fixed order and nothing else between them.
func tagLoop(n int) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(tagLine(i))
	}
	return b.String()
}

func tagLine(i int) string {
	frags := []string{"</read>", "<read>", "<-Leisurely read</", "<read</>"}
	return frags[(i*7/3+i/5)%len(frags)] + "\n"
}

// markupWithData is markup a model writes in a reply that isn't a loop:
// tags repeat on lines of their own and only the numbers between them
// change.
func markupWithData() map[string]string {
	texts := map[string]string{}
	var b strings.Builder
	b.WriteString("Here is the usage by day:\n\n<table>\n")
	for i := range 300 {
		fmt.Fprintf(&b, "  <tr>\n    <td>\n      2026-%02d-%02d\n    </td>\n    <td>\n      %d\n    </td>\n    <td>\n      $%d.%02d\n    </td>\n  </tr>\n",
			1+i/28%12, 1+i%28, 1200+i*37, 3+i%17, i*13%100)
	}
	b.WriteString("</table>\n")
	texts["html table"] = b.String()
	b.Reset()
	b.WriteString("export function Sizes() {\n  return (\n    <ul>\n")
	for i := range 300 {
		fmt.Fprintf(&b, "      <li>\n        <span>\n          %d\n        </span>\n      </li>\n", 4096+i*512)
	}
	b.WriteString("    </ul>\n  );\n}\n")
	texts["jsx list"] = b.String()
	b.Reset()
	b.WriteString("<?xml version=\"1.0\"?>\n<points>\n")
	for i := range 300 {
		fmt.Fprintf(&b, "  <point>\n    <x>\n      %d.%d\n    </x>\n    <y>\n      0x%04x\n    </y>\n  </point>\n", i, i%10, i*31)
	}
	b.WriteString("</points>\n")
	texts["xml data"] = b.String()
	b.Reset()
	for i := range 300 {
		fmt.Fprintf(&b, "<read>\n/vol1/1000/workspace/Gateway/ferryman/internal/cfworker/part_%d.go\n</read>\n", i)
	}
	texts["read calls a path a line"] = b.String()
	b.Reset()
	for i := range 300 {
		fmt.Fprintf(&b, "<read>ferryman-admin/src/app/(dashboard)/page%d.tsx</read>\n", i)
	}
	texts["read calls on one line"] = b.String()
	return texts
}

func TestLoopGuardLeavesMarkupWithDataAlone(t *testing.T) {
	for name, text := range markupWithData() {
		for _, field := range []string{"reasoning_content", "content"} {
			g := &loopGuard{}
			if trip, ok := feedAll(t, g, field, text); ok {
				t.Errorf("%s as %s: taken for a loop: %s", name, field, trip.message(langEN))
			}
		}
	}
}

// Tags that really repeat with nothing changing between them are still a
// loop: the reporter's fragments, an empty pseudo tool call over and over,
// tags around the same number, and a tag loop after real markup ends.
func TestLoopGuardFindsTagLoops(t *testing.T) {
	texts := map[string]string{
		"reporter's fragments": tagLoop(600),
		"empty read calls":     strings.Repeat("<read></read>\n", 600),
		"read tags a line":     strings.Repeat("<read>\n</read>\n", 600),
		"tags around one cell": strings.Repeat("<tr>\n<td>\n0\n</td>\n</tr>\n", 600),
		"after a real table":   markupWithData()["html table"] + tagLoop(600),
	}
	for name, text := range texts {
		for _, field := range []string{"reasoning_content", "content"} {
			g := &loopGuard{}
			trip, ok := feedAll(t, g, field, text)
			if !ok || trip.reasoning != (field == "reasoning_content") || trip.runOn {
				t.Errorf("%s as %s: trip %+v %v", name, field, trip, ok)
			}
		}
	}
	g := &loopGuard{}
	trip, ok := feedAll(t, g, "content", tagLoop(600))
	if !ok {
		t.Fatal("the reporter's fragments weren't found")
	}
	msg := trip.message(langZH)
	for _, w := range []string{`"</read>"`, `"<read>"`, `"<-Leisurely read</"`, `"<read</>"`, "最近 256 行和句子都在重复同样的 4 种内容", "停止循环的回复"} {
		if !strings.Contains(msg, w) {
			t.Errorf("notice %q doesn't say %s", msg, w)
		}
	}
	// soon after the loop starts: the table's numbers age out of the window
	g = &loopGuard{}
	table := markupWithData()["html table"]
	if _, ok := feedAll(t, g, "content", table); ok {
		t.Fatal("the table was taken for a loop")
	}
	lines := 0
	for lines = 0; lines < 2000; lines++ {
		if _, ok := g.feed([]byte(chatEvent("content", tagLine(lines)))); ok {
			break
		}
	}
	if lines > 2*loopWindow {
		t.Errorf("the loop after the table was found only after %d lines", lines)
	}
}
