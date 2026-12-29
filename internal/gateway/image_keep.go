package gateway

// A request's inline images, kept apart from its text for the views that
// show the request again: the Routing card and the Sessions page
// (matrix0487 on Discord). Sending images to DeepSeek by file id (#5407)
// let a conversation go past the 64 MiB DeepSeek takes inline, and its
// bodies past what those views keep: a body over promptBodyMax lost the
// card's text and pictures, and one over conversationBodyMax its turn.
// Almost all of such a body is base64, so each view keeps it with every
// picture swapped for a short ref, and the card reads the picture back
// from keptImages, in memory only and bounded, as the bodies are.
//
// A picture is kept while a body that names it is: each body that keeps
// a ref holds the picture (keptBody.images, lastArchived), and lets go of
// it when the body goes. A picture no kept body names can't be shown
// again, and stayed until keptImagesMax pushed it out: up to 128 MB of
// base64 for a day of screenshots, after the bodies naming them had gone.

import (
	"bytes"
	"container/list"
	"encoding/base64"
	"hash/maphash"
	"math/rand/v2"
	"strconv"
	"sync"
	"unsafe"
)

const (
	// imageRef stands in a lean body for a picture's base64, followed by
	// its id in keptImages; never sent anywhere, and not base64, so a
	// picture's checks never take it for one
	imageRef = "magpie-image:"
	// leanMin is the shortest string swapped: a smaller picture costs
	// less than its ref's bookkeeping
	leanMin = 1 << 10
	// keptImagesMax is what the kept pictures take at most together, the
	// least recently used going first, held or not
	keptImagesMax = 128 << 20
)

type keptImage struct {
	id  int64
	sum uint64
	// raw is the picture's bytes, when its base64 is the one base64
	// writes of them (keptRaw), a quarter less to hold; b64 is its base64
	// otherwise
	raw []byte
	b64 string
	// held is how many kept bodies name it; at 0 it goes
	held int
}

type keptImageStore struct {
	sync.Mutex
	// bySum finds a picture sent again by its base64's hash; one of two
	// pictures that share a hash is kept unfound (keepImage checks the
	// bytes)
	bySum map[uint64]*list.Element
	byID  map[int64]*list.Element
	lru   *list.List // front: the newest
	size  int
	// next is the id last given. The first is picked at random: a request
	// may write a ref itself, where only a lean body has one, and by an id
	// it could guess it named a picture another request sent, whose size
	// it was then counted by and which its group's classifier was shown.
	next int64
}

var keptImages = keptImageStore{bySum: map[uint64]*list.Element{}, byID: map[int64]*list.Element{}, lru: list.New(), next: rand.Int64N(1 << 62)}

// keptSeed seeds the hash a picture is found again by: this process's
// own, so no one sending pictures can choose two that share it.
var keptSeed = maphash.MakeSeed()

// keepImage keeps a picture's base64, held once more, giving its id; the
// same picture keeps one id. Whoever keeps the ref lets go of it
// (letGoImages).
func keepImage(b64 []byte) int64 {
	// a hash, not sha256: a picture sent again is found as before, its
	// bytes checked against the kept one's, at a fraction of the cost
	return keepImageSum(b64, maphash.Bytes(keptSeed, b64))
}

// keepImageSum is keepImage of a picture whose base64 hashes to sum.
func keepImageSum(b64 []byte, sum uint64) int64 {
	k := &keptImages
	k.Lock()
	e, found := k.bySum[sum]
	var im *keptImage
	if found {
		im = e.Value.(*keptImage)
		im.held++ // held while it is checked outside the lock
	}
	k.Unlock()
	if found {
		if im.same(b64) {
			k.Lock()
			_, live := k.byID[im.id]
			if live {
				k.lru.MoveToFront(e)
			}
			k.Unlock()
			if live {
				return im.id
			}
			// pushed out past keptImagesMax meanwhile: kept anew
		} else {
			letGoImages([]int64{im.id})
		}
	}
	im = &keptImage{sum: sum, held: 1}
	if raw, ok := keptRaw(b64); ok {
		im.raw = raw
	} else {
		im.b64 = string(b64)
	}
	k.Lock()
	defer k.Unlock()
	if e, ok := k.bySum[sum]; ok {
		// kept meanwhile by another request
		if o := e.Value.(*keptImage); o != im && o.same(b64) {
			k.lru.MoveToFront(e)
			o.held++
			return o.id
		}
	}
	k.next++
	im.id = k.next
	e = k.lru.PushFront(im)
	k.byID[im.id] = e
	if _, taken := k.bySum[sum]; !taken {
		k.bySum[sum] = e
	}
	k.size += im.bytes()
	for k.size > keptImagesMax && k.lru.Len() > 1 {
		k.drop(k.lru.Back())
	}
	return im.id
}

// drop takes a kept picture out; keptImages is held.
func (k *keptImageStore) drop(e *list.Element) {
	im := e.Value.(*keptImage)
	k.lru.Remove(e)
	if k.bySum[im.sum] == e {
		delete(k.bySum, im.sum)
	}
	delete(k.byID, im.id)
	k.size -= im.bytes()
}

// bytes is what a kept picture counts against keptImagesMax: its base64's
// length, held as raw bytes or not, so the cap keeps as many pictures as
// it did and takes a quarter less.
func (im *keptImage) bytes() int {
	return base64.StdEncoding.EncodedLen(len(im.raw)) + len(im.b64)
}

// same reports whether b64 is the kept picture's base64, byte for byte;
// its fields are never written once kept, so no lock is needed.
func (im *keptImage) same(b64 []byte) bool {
	if im.raw == nil {
		return im.b64 == string(b64)
	}
	if base64.StdEncoding.EncodedLen(len(im.raw)) != len(b64) {
		return false
	}
	var buf [4096]byte
	const step = len(buf) / 4 * 3
	for at := 0; at < len(im.raw); at += step {
		end := min(at+step, len(im.raw))
		n := base64.StdEncoding.EncodedLen(end - at)
		base64.StdEncoding.Encode(buf[:n], im.raw[at:end])
		if !bytes.Equal(buf[:n], b64[at/3*4:at/3*4+n]) {
			return false
		}
	}
	return true
}

// keptRaw is the bytes b64 stands for, when base64 writes them back as
// b64 byte for byte: padded, its last bits zero (Strict) and no line
// breaks, which the decoder would skip. A picture's base64 is ~4/3 of its
// bytes, so a day of screenshots kept for the Routing card took a third
// more than the pictures (30 MB of base64 resident, 26h into a real
// session).
func keptRaw(b64 []byte) ([]byte, bool) {
	if len(b64)%4 != 0 || bytes.IndexByte(b64, '\n') >= 0 || bytes.IndexByte(b64, '\r') >= 0 {
		return nil, false
	}
	raw := make([]byte, base64.StdEncoding.DecodedLen(len(b64)))
	n, err := base64.StdEncoding.Strict().Decode(raw, b64)
	if err != nil {
		return nil, false
	}
	return raw[:n:n], true
}

// holdImages holds the pictures ids name once more, for a reader of a
// body that names them while the body may go; those gone already are
// left so.
func holdImages(ids []int64) {
	if len(ids) == 0 {
		return
	}
	k := &keptImages
	k.Lock()
	defer k.Unlock()
	for _, id := range ids {
		if e, ok := k.byID[id]; ok {
			e.Value.(*keptImage).held++
		}
	}
}

// letGoImages lets go of the pictures ids name once each, as keepImage or
// holdImages held them; one no body holds any more goes.
func letGoImages(ids []int64) {
	if len(ids) == 0 {
		return
	}
	k := &keptImages
	k.Lock()
	defer k.Unlock()
	for _, id := range ids {
		e, ok := k.byID[id]
		if !ok {
			continue // pushed out past keptImagesMax
		}
		im := e.Value.(*keptImage)
		if im.held--; im.held <= 0 {
			k.drop(e)
		}
	}
}

// keptImageOf is the base64 of the picture a ref names; false when it
// has gone.
func keptImageOf(ref string) (string, bool) {
	s, _, ok := keptImageURL("", ref)
	return s, ok
}

// keptImageURL is head followed by the base64 of the picture a ref
// names, made in one string; false when it has gone. written when the
// base64 was written here from the picture's bytes, so is base64 through
// and through and needs no check.
func keptImageURL(head, ref string) (url string, written, ok bool) {
	id, err := strconv.ParseInt(ref, 10, 64)
	if err != nil {
		return "", false, false
	}
	k := &keptImages
	k.Lock()
	e, found := k.byID[id]
	if !found {
		k.Unlock()
		return "", false, false
	}
	k.lru.MoveToFront(e)
	im := e.Value.(*keptImage)
	raw, b64 := im.raw, im.b64
	k.Unlock()
	if raw == nil {
		return head + b64, false, true
	}
	b := make([]byte, len(head)+base64.StdEncoding.EncodedLen(len(raw)))
	base64.StdEncoding.Encode(b[copy(b, head):], raw)
	return unsafe.String(unsafe.SliceData(b), len(b)), true, true
}

// keptImageBytes is the picture a ref names, as its bytes: a kept
// picture's own, never written to, or its base64 read.
func keptImageBytes(ref string) ([]byte, bool) {
	id, err := strconv.ParseInt(ref, 10, 64)
	if err != nil {
		return nil, false
	}
	k := &keptImages
	k.Lock()
	e, ok := k.byID[id]
	if !ok {
		k.Unlock()
		return nil, false
	}
	k.lru.MoveToFront(e)
	im := e.Value.(*keptImage)
	raw, b64 := im.raw, im.b64
	k.Unlock()
	if raw != nil {
		return raw, true
	}
	out, err := base64.StdEncoding.DecodeString(b64)
	return out, err == nil
}

// imageMagicBytes is how a PNG, JPEG, GIF or WebP's base64 starts: an
// Anthropic or Gemini source's data, which carries no data: head.
var imageMagicBytes = [][]byte{
	[]byte("iVBORw0KGg"),
	[]byte("/9j/"),
	[]byte("R0lGOD"),
	[]byte("UklGR"),
}

var stdBase64Byte = func() (t [256]bool) {
	for c := 'A'; c <= 'Z'; c++ {
		t[c] = true
	}
	for c := 'a'; c <= 'z'; c++ {
		t[c] = true
	}
	for c := '0'; c <= '9'; c++ {
		t[c] = true
	}
	t['+'], t['/'], t['='] = true, true, true
	return t
}()

func hasPrefixASCIIFold(b []byte, lower string) bool {
	if len(b) < len(lower) {
		return false
	}
	for i := range len(lower) {
		c := b[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}

func hasSuffixASCIIFold(b []byte, lower string) bool {
	if len(b) < len(lower) {
		return false
	}
	return hasPrefixASCIIFold(b[len(b)-len(lower):], lower)
}

// picturedLead is whether s begins as imagePayload's do.
func picturedLead(s []byte) bool {
	if bytes.HasPrefix(s, []byte("data:")) {
		return true
	}
	for _, m := range imageMagicBytes {
		if bytes.HasPrefix(s, m) {
			return true
		}
	}
	return false
}

// imagePayload is where a JSON string's picture base64 starts: after a
// data:image/…;base64, head, or at 0 for bare base64 that starts as a
// picture does. False for anything else.
func imagePayload(s []byte) (int, bool) {
	if !picturedLead(s) {
		return 0, false
	}
	at := 0
	if bytes.HasPrefix(s, []byte("data:")) {
		comma := bytes.IndexByte(s, ',')
		if comma < 0 {
			return 0, false
		}
		head := s[:comma]
		if !hasPrefixASCIIFold(head, "data:image/") || !hasSuffixASCIIFold(head, ";base64") {
			return 0, false
		}
		at = comma + 1
	}
	if len(s)-at < leanMin {
		return 0, false
	}
	for _, c := range s[at:] {
		if !stdBase64Byte[c] {
			return 0, false
		}
	}
	return at, true
}

// leanImages is a JSON body with each inline picture's base64 swapped for
// a ref: kept in keptImages for the card to draw again when keep, a bare
// ref otherwise (the Sessions page shows a picture as [image]). The body
// itself when it has none. Only JSON strings without escapes are read, so
// the body's shape is never changed. kept is the ids the lean body holds,
// one a ref, for whoever keeps it to let go of (letGoImages).
func leanImages(body []byte, keep bool) (lean []byte, kept []int64) {
	if s, whole := seenOf(body); whole && !s.words.picture {
		return body, nil
	}
	// the pieces kept and the refs between them, joined once their size
	// is known: the lean body is kept a while (keepBody), so it holds
	// no room past its own bytes
	type cut struct {
		to, from int // body[last:to] goes, then ref; body resumes at from
		ref      string
	}
	var room [8]cut // on the stack: a request seldom has more pictures
	cuts := room[:0]
	for i := 0; i < len(body); {
		q := bytes.IndexByte(body[i:], '"')
		if q < 0 {
			break
		}
		i += q
		j, escaped := i+1, false
		closed := false
		for j < len(body) {
			k := bytes.IndexByte(body[j:], '"')
			if k < 0 {
				break
			}
			p := j + k
			bs := 0
			for b := p - 1; b > i && body[b] == '\\'; b-- {
				bs++
			}
			if bs > 0 {
				escaped = true
			}
			if bs%2 == 0 {
				j = p
				closed = true
				break
			}
			j = p + 1
		}
		if !closed {
			break
		}
		if s := body[i+1 : j]; !escaped && len(s) >= leanMin {
			switch s[0] {
			case 'd', 'i', '/', 'R', 'U':
				if bytes.IndexByte(s, '\\') < 0 {
					if at, ok := imagePayload(s); ok {
						ref := imageRef
						if keep {
							id := keepImage(s[at:])
							kept = append(kept, id)
							ref += strconv.FormatInt(id, 10)
						}
						cuts = append(cuts, cut{i + 1 + at, j, ref})
					}
				}
			}
		}
		i = j + 1
	}
	if len(cuts) == 0 {
		return body, kept
	}
	n, last := len(body), 0
	for _, c := range cuts {
		n -= c.from - c.to - len(c.ref)
	}
	out := make([]byte, 0, n)
	for _, c := range cuts {
		out = append(out, body[last:c.to]...)
		out = append(out, c.ref...)
		last = c.from
	}
	return append(out, body[last:]...), kept
}
