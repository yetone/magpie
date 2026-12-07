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
	"crypto/sha256"
	"strconv"
	"sync"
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
	sum [32]byte
	b64 string
	// held is how many kept bodies name it; at 0 it goes
	held int
}

type keptImageStore struct {
	sync.Mutex
	bySum map[[32]byte]*list.Element
	byID  map[int64]*list.Element
	lru   *list.List // front: the newest
	size  int
	next  int64
}

var keptImages = keptImageStore{bySum: map[[32]byte]*list.Element{}, byID: map[int64]*list.Element{}, lru: list.New()}

// keepImage keeps a picture's base64, held once more, giving its id; the
// same picture keeps one id. Whoever keeps the ref lets go of it
// (letGoImages).
func keepImage(b64 []byte) int64 {
	sum := sha256.Sum256(b64)
	k := &keptImages
	k.Lock()
	defer k.Unlock()
	if e, ok := k.bySum[sum]; ok {
		k.lru.MoveToFront(e)
		im := e.Value.(*keptImage)
		im.held++
		return im.id
	}
	k.next++
	im := &keptImage{id: k.next, sum: sum, b64: string(b64), held: 1}
	e := k.lru.PushFront(im)
	k.bySum[sum], k.byID[im.id] = e, e
	k.size += len(im.b64)
	for k.size > keptImagesMax && k.lru.Len() > 1 {
		k.drop(k.lru.Back())
	}
	return im.id
}

// drop takes a kept picture out; keptImages is held.
func (k *keptImageStore) drop(e *list.Element) {
	im := e.Value.(*keptImage)
	k.lru.Remove(e)
	delete(k.bySum, im.sum)
	delete(k.byID, im.id)
	k.size -= len(im.b64)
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
	id, err := strconv.ParseInt(ref, 10, 64)
	if err != nil {
		return "", false
	}
	k := &keptImages
	k.Lock()
	defer k.Unlock()
	e, ok := k.byID[id]
	if !ok {
		return "", false
	}
	k.lru.MoveToFront(e)
	return e.Value.(*keptImage).b64, true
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

// imagePayload is where a JSON string's picture base64 starts: after a
// data:image/…;base64, head, or at 0 for bare base64 that starts as a
// picture does. False for anything else.
func imagePayload(s []byte) (int, bool) {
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
	} else {
		magic := false
		for _, m := range imageMagicBytes {
			if bytes.HasPrefix(s, m) {
				magic = true
				break
			}
		}
		if !magic {
			return 0, false
		}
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
	var out []byte
	last := 0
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
						if out == nil {
							out = make([]byte, 0, len(body)/8)
						}
						ref := imageRef
						if keep {
							id := keepImage(s[at:])
							kept = append(kept, id)
							ref += strconv.FormatInt(id, 10)
						}
						out = append(out, body[last:i+1+at]...)
						out = append(out, ref...)
						last = j
					}
				}
			}
		}
		i = j + 1
	}
	if out == nil {
		return body, kept
	}
	return append(out, body[last:]...), kept
}
