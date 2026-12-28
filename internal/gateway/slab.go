package gateway

// slab makes many small values, 64 to an array: an array of its own for
// each was an allocation a turn of a long conversation.
type slab[T any] struct {
	buf  []T
	open int // where the run being made starts
	left int // how many are still to be made, for the next array's size
}

// slabMost is the most values of one array.
const slabMost = 64

// one is v in an array of others, where it stays.
func (s *slab[T]) one(v T) *T {
	if len(s.buf) == cap(s.buf) {
		s.buf = make([]T, 0, min(slabMost, max(s.left, 1)))
	}
	s.buf = append(s.buf, v)
	s.left--
	return &s.buf[len(s.buf)-1]
}

// add adds v to the run being made. A run longer than an array moves to one
// at least twice its size, as far as values are left: moved for every 64
// more, a turn of 48,000 parts was copied 750 times over, gigabytes for a
// few megabytes sent.
func (s *slab[T]) add(v T) {
	if len(s.buf) == cap(s.buf) {
		made := s.buf[s.open:]
		room := s.left
		if room < 1 {
			room = max(len(made), 1)
		}
		s.buf = append(make([]T, 0, len(made)+min(room, max(slabMost, len(made)))), made...)
		s.open = 0
	}
	s.buf = append(s.buf, v)
	s.left--
}

// made is the run of what was added since it was last called, nil for
// nothing: capped at its end, so what is added after it goes elsewhere.
func (s *slab[T]) made() []T {
	if s.open == len(s.buf) {
		return nil
	}
	run := s.buf[s.open:len(s.buf):len(s.buf)]
	s.open = len(s.buf)
	return run
}
