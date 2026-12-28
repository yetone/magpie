package gateway

import "slices"

// scanFew is how many calls or items are looked through one by one. More
// are kept by what they are asked for by: a reply may hold tens of
// thousands, and each would be looked for among all the others.
const scanFew = 16

// foundBy is what an event finds an open item of its reply by: its id, its
// place (output_index), or the two together. A tool's result finds its call
// by the id or by the tool's name.
type foundBy struct {
	by byte
	at int64
	id string
}

func keyOfID(id string) foundBy        { return foundBy{by: 'i', id: id} }
func keyOfName(name string) foundBy    { return foundBy{by: 'n', id: name} }
func keyOfPlace(at int64) foundBy      { return foundBy{by: 'p', at: at} }
func (k foundBy) isNone() bool         { return k.by == 0 }
func (k foundBy) in(a [3]foundBy) bool { return a[0] == k || a[1] == k || a[2] == k }

// inOpen is the part of an item an openList keeps.
type inOpen struct{ gone bool }

func (i *inOpen) inList() *inOpen { return i }

// openList is a reply's items still open, in the order they were added.
// The zero value is an empty one.
type openList[T interface {
	comparable
	inList() *inOpen
	// keys are what the item is found by, the rest of them none; they stay
	// as they were when it was added
	keys() [3]foundBy
}] struct {
	items []T // a dropped one stays, gone, until it is first or half are
	n     int // how many of them aren't gone
	// byKey is the items under each key in order, the first never gone;
	// nil while there are few
	byKey map[foundBy][]T
}

func (l *openList[T]) add(it T) {
	l.items = append(l.items, it)
	l.n++
	switch {
	case l.byKey != nil:
		l.index(it)
	case l.n > scanFew:
		l.byKey = map[foundBy][]T{}
		for _, it := range l.items {
			l.index(it)
		}
	}
}

func (l *openList[T]) index(it T) {
	for _, k := range it.keys() {
		if !k.isNone() {
			l.byKey[k] = append(l.byKey[k], it)
		}
	}
}

// find is the first item under k, the zero T for none.
func (l *openList[T]) find(k foundBy) (none T) {
	if l.byKey != nil {
		if q := l.byKey[k]; len(q) > 0 {
			return q[0]
		}
		return none
	}
	for _, it := range l.items {
		if k.in(it.keys()) {
			return it
		}
	}
	return none
}

// first is the first item, the zero T for none.
func (l *openList[T]) first() (none T) {
	if l.n == 0 {
		return none
	}
	return l.items[0]
}

// drop takes an item of the list out of it.
func (l *openList[T]) drop(it T) {
	in := it.inList()
	if in.gone {
		return
	}
	in.gone = true
	l.n--
	if l.byKey == nil {
		i := slices.Index(l.items, it)
		l.items = slices.Delete(l.items, i, i+1)
		return
	}
	if l.n == 0 {
		*l = openList[T]{}
		return
	}
	for _, k := range it.keys() {
		if k.isNone() {
			continue
		}
		if q := ungone(l.byKey[k]); len(q) > 0 {
			l.byKey[k] = q
		} else {
			delete(l.byKey, k)
		}
	}
	if l.items = ungone(l.items); len(l.items) > 2*l.n {
		l.items = l.all()
	}
}

// ungone is q from its first item that isn't gone on.
func ungone[T interface{ inList() *inOpen }](q []T) []T {
	for len(q) > 0 && q[0].inList().gone {
		q = q[1:]
	}
	return q
}

// all is a copy of the items, in order.
func (l *openList[T]) all() []T {
	out := make([]T, 0, l.n)
	for _, it := range l.items {
		if !it.inList().gone {
			out = append(out, it)
		}
	}
	return out
}
