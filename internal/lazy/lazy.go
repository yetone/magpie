// Package lazy is a value worked out the first time it is asked for, by
// one goroutine going through a list.
package lazy

// Value is f's value, worked out on the first call only. It is
// sync.OnceValue for a value one goroutine asks for while it works (a
// list of models, a request's candidates): no lock, and small enough to
// be inlined, so that a caller that keeps it to itself keeps it on its
// stack, where each sync.OnceValue was heap allocations for every list
// and every request. Never share it between goroutines.
func Value[T any](f func() T) func() T {
	var v T
	done := false
	return func() T {
		if !done {
			v, done = f(), true
		}
		return v
	}
}
