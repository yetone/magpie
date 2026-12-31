package provider

import "sync/atomic"

// KeptWords is what the disk may have of an error's words while Show
// request content is off, which can quote the request; set by the gateway,
// which knows the switch. nil: the words themselves.
var KeptWords atomic.Pointer[func(string) string]

// WordsToKeep is an error's words s as a file or app.log keeps them
// (KeptWords).
func WordsToKeep(s string) string {
	if f := KeptWords.Load(); f != nil {
		return (*f)(s)
	}
	return s
}
