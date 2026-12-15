package gateway

import "unsafe"

// textRope gathers a reply's text as it comes, in arrays that are never
// moved or written over: a strings.Builder grows its array by a quarter
// once past 256 bytes, copying the text so far each time, and a reply of
// 44 KB of text allocated ~177 KB in each of the two that gathered it
// (collector, continuation). An array is filled before the next is made,
// each as large as the text so far, from 256 bytes to 16 KB.
type textRope struct {
	chunks [][]byte
	n      int
}

const (
	ropeLeast = 256
	ropeMost  = 16 << 10
)

func (r *textRope) WriteString(s string) {
	r.n += len(s)
	for len(s) > 0 {
		if k := len(r.chunks); k > 0 {
			last := r.chunks[k-1]
			if room := cap(last) - len(last); room > 0 {
				m := min(room, len(s))
				r.chunks[k-1] = append(last, s[:m]...)
				s = s[m:]
				continue
			}
		}
		r.chunks = append(r.chunks, make([]byte, 0, min(max(r.n, ropeLeast), ropeMost)))
	}
}

func (r *textRope) Len() int { return r.n }

// String is the text gathered. Its bytes are never written again: what is
// written after goes past them, or into an array of its own.
func (r *textRope) String() string {
	switch len(r.chunks) {
	case 0:
		return ""
	case 1:
	default:
		// joined once, the join is the rope's one array from now on
		b := make([]byte, 0, r.n)
		for _, c := range r.chunks {
			b = append(b, c...)
		}
		clear(r.chunks)
		r.chunks = append(r.chunks[:0], b)
	}
	c := r.chunks[0]
	if len(c) == 0 {
		return ""
	}
	return unsafe.String(&c[0], len(c))
}

func (r *textRope) Reset() { *r = textRope{} }
