package tuidrive

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// rowsText is Text as it was: each row's runes gathered, made a string
// and trimmed.
func rowsText(g *Grid) string {
	var b strings.Builder
	for i, r := range g.cells {
		if i > 0 {
			b.WriteByte('\n')
		}
		var line []rune
		for _, c := range r {
			if c != 0 {
				line = append(line, c)
			}
		}
		b.WriteString(strings.TrimRight(string(line), " "))
	}
	return b.String()
}

// Text reads every screen as the row-by-row read did: spaces and the
// second cells of wide characters at a row's end or within it, blank rows,
// runes of each UTF-8 length and runes that aren't valid.
func TestGridTextAsRows(t *testing.T) {
	cells := []rune{' ', ' ', ' ', 0, 'a', 'Z', '-', '│', 'é', '漢', '😀', ' ', '\t', 0xD800, 0x110000, -1, utf8RuneError}
	r := rand.New(rand.NewPCG(3, 9))
	for i := range 20000 {
		g := NewGrid(1+r.IntN(12), 1+r.IntN(6))
		for _, row := range g.cells {
			for j := range row {
				if r.IntN(3) > 0 {
					row[j] = cells[r.IntN(len(cells))]
				}
			}
		}
		if got, want := g.Text(), rowsText(g); got != want {
			t.Fatalf("%d: %q, the row read %q", i, got, want)
		}
	}
	g := NewGrid(80, 24)
	if got, want := g.Text(), rowsText(g); got != want {
		t.Fatalf("blank: %q, want %q", got, want)
	}
	g.Draw([]byte("\x1b[2J\x1b[Hhello 漢字 world\r\n  spinner ⠋ thinking   \r\n"))
	if got, want := g.Text(), rowsText(g); got != want || !strings.HasPrefix(got, "hello 漢字 world\n  spinner ⠋ thinking\n") {
		t.Fatalf("drawn: %q, want %q", got, want)
	}
}

const utf8RuneError = '�'

// A screen is read in one allocation: it is read each time an agent's
// spinner turns, and the row-by-row read made two a row.
func TestGridTextAllocatesOnce(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates of its own")
	}
	g := NewGrid(120, 40)
	for range 40 {
		g.Draw([]byte("│ line of the agent's screen, with 漢字 and ⠋ │\r\n"))
	}
	if n := testenv.AllocsPerRun(50, func() { _ = g.Text() }); n > 1 {
		t.Fatalf("a read of a 120×40 screen allocates %v times, want 1", n)
	}
}

func BenchmarkGridText(b *testing.B) {
	g := NewGrid(120, 40)
	for range 40 {
		g.Draw([]byte("│ line of the agent's screen, with 漢字 and ⠋ │\r\n"))
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = g.Text()
	}
}

func BenchmarkGridTextRows(b *testing.B) {
	g := NewGrid(120, 40)
	for range 40 {
		g.Draw([]byte("│ line of the agent's screen, with 漢字 and ⠋ │\r\n"))
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = rowsText(g)
	}
}
