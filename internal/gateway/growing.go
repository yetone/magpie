package gateway

import "strings"

// growing joins texts one after another onto one that is read in between,
// as a message that takes the next ones in. Added with +, the text so far
// was copied for every piece: 48,000 short ones, a few megabytes sent,
// made gigabytes of strings.
type growing struct{ b strings.Builder }

// add is s, then between, then more; between only after a text there is.
// Onto the text add gave last it writes what is new alone; any other s is
// copied once, and started from.
func (g *growing) add(s, between, more string) string {
	if s == "" {
		return more
	}
	// the same text still: one look at its address, not at its bytes
	if g.b.Len() != len(s) || g.b.String() != s {
		g.b.Reset()
		g.b.WriteString(s)
	}
	g.b.WriteString(between)
	g.b.WriteString(more)
	return g.b.String()
}
