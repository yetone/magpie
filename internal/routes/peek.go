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

// againMark starts a pool's name as Again gives it.
const againMark = "\x00again\x00"

// Again is pool as a request that took its turn in it already orders it a
// second time, over other seats: the pool's last turn or pick is taken
// back first, so the request moves the pool on once. Two requests planned
// at the same moment may take back each other's, which is still one for
// each.
func Again(pool string) string { return againMark + pool }

// again is the pool a name given to a strategy is of, and whether it was
// given by Again.
func again(pool string) (string, bool) {
	if s, ok := strings.CutPrefix(pool, againMark); ok {
		return s, true
	}
	return pool, false
}

// peeked is the pool a name given to a strategy is of, and whether it was
// given by Peek.
func peeked(pool string) (string, bool) {
	if s, ok := strings.CutPrefix(pool, peekMark); ok {
		return s, true
	}
	return pool, false
}
