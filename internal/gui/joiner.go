package gui

import "unsafe"

// joiner writes strings joined by "/" into one buffer that a list's
// strings share: a provider's model refs ("relay/gpt-5.5"), one
// allocation for the list, not one a model (~380 of a Providers
// refresh's ~3,350). What it has written is never written again: a
// string it gave stays as it was.
type joiner struct{ buf []byte }

// sized is a joiner with room for n bytes.
func sized(n int) joiner { return joiner{buf: make([]byte, 0, n)} }

func (j *joiner) join(a, b string) string {
	n := len(a) + 1 + len(b)
	if cap(j.buf)-len(j.buf) < n {
		j.buf = make([]byte, 0, max(n, 2*cap(j.buf), 512))
	}
	at := len(j.buf)
	j.buf = append(j.buf, a...)
	j.buf = append(j.buf, '/')
	j.buf = append(j.buf, b...)
	return unsafe.String(&j.buf[at], n)
}

// hasJoined is whether list holds a+"/"+b, asked without writing it.
func hasJoined(list []string, a, b string) bool {
	n := len(a) + 1 + len(b)
	for _, s := range list {
		if len(s) == n && s[len(a)] == '/' && s[:len(a)] == a && s[len(a)+1:] == b {
			return true
		}
	}
	return false
}
