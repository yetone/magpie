package gateway

import "net/http"

// stackRoom is the frame askStack asks for: with it a stack is made 128 KB
// at once. A request fits that with 16 KB to spare, the first read of the
// providers after a change of their file, some 105 KB down, without them, so
// one that waits for its answer keeps 128 KB. It kept 256 KB while serve's
// own frame held copies of providers and candidates.
const stackRoom = 64 << 10

// withStack makes a request's stack as deep as the request will need before
// it goes there. A connection's goroutine starts each one on a small stack,
// since a collection halves the stack of one that waits for its next
// request, and grew it four times on the way down, each time copying what
// was there and putting right every pointer into it: 4% of a short
// request's CPU. Here there is next to nothing on it to copy.
func withStack(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			askStack(false)
		}
		next.ServeHTTP(w, r)
	})
}

// askStack only has a big frame, which is asked for as it is entered. The
// array is never made (use is false), so nothing is written to it either.
//
//go:noinline
func askStack(use bool) byte {
	if use {
		var b [stackRoom]byte
		return b[len(stackAsked)]
	}
	return 0
}

// stackAsked keeps askStack's index one the compiler can't know.
var stackAsked string
