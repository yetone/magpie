package routes

import "strings"

// peekMark starts a pool's name as Peek gives it.
const peekMark = "\x00peek\x00"

// Peek is pool as a preview asks for its order (a group's editor showing
// where requests would go now): a strategy orders it as it would the
// pool's next request, from the pool's own state — whose turn it is, the
// seat Until used up is on, the round's weights, the next probe — and
// changes none of it, so the request after the preview goes where the
// preview said. Round reads a peeked pool the same way.
func Peek(pool string) string { return peekMark + pool }

// peeked is the pool a name given to a strategy is of, and whether it was
// given by Peek.
func peeked(pool string) (string, bool) {
	if s, ok := strings.CutPrefix(pool, peekMark); ok {
		return s, true
	}
	return pool, false
}
