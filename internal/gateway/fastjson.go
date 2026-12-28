package gateway

import (
	"bytes"
	"context"
	"encoding"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/maphash"
	"math/bits"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"github.com/tidwall/gjson"
)

// decodeJSON is json.Unmarshal(data, dst), made for a request body: one
// field of a body of several megabytes is read without decoding the rest.
// encoding/json checks the whole input before decoding any of it, and
// steps through every byte of every string a byte at a time, so each read
// of a field of a long conversation cost as much as decoding all of it,
// and a request was read so a dozen times or more on its way (#1532,
// #1654: 0.1–0.3s of CPU at ~300k tokens).
//
// Here data is checked once (jsonValid, the same grammar as json.Valid),
// split at its members and elements without decoding them, and only the
// values dst has a place for are decoded: strings and booleans here,
// json.RawMessage as their bytes, structs, pointers, slices and maps of
// strings by their parts, and every other value by encoding/json itself.
// dst gets what json.Unmarshal gives it. Whatever this doesn't take on as
// json.Unmarshal would — data that isn't valid JSON, a type that decodes
// itself, an embedded field, a ",string" option, a key given twice, a value
// of the wrong type — goes to json.Unmarshal, dst zeroed first, so its
// error, and what it leaves in dst, are encoding/json's own. So does a dst
// that already holds something, which encoding/json decodes into in ways
// of its own (a slice's old elements are decoded over, not replaced).
func decodeJSON(data []byte, dst any) error { return decodeJSONIn(data, dst, copyAll) }

// decodeJSONView is decodeJSON for a reader that keeps nothing it decodes
// past its return and writes none of it: every raw value shares data's
// bytes, capped, where decodeJSON copies what isn't a big share of a held
// body. A body a route has rewritten is held by nobody, so each reader of
// a rewritten Codex request copied its whole input to look at it: 1.4 of
// the 16.4 MB a 680 KB request allocated (#3383).
func decodeJSONView(data []byte, dst any) error { return decodeJSONIn(data, dst, shareRaw) }

// decodeJSONFacts is decodeJSONView for a reader that keeps nothing at all
// of what it decodes, not a string either: a string of plain ASCII is
// data's own bytes too, as factStringView reads one. readFacts' parse is
// dropped as soon as its few facts are read (cloned), and copying every
// tool's description, every message's role and the system prompt was most
// of what it allocated.
func decodeJSONFacts(data []byte, dst any) error { return decodeJSONIn(data, dst, shareText) }

// jsonShare is how much of the bytes it decodes a decodeJSON shares.
type jsonShare uint8

const (
	copyAll   jsonShare = iota // decodeJSON: a copy, but of a held body
	shareRaw                   // decodeJSONView: raw values shared
	shareText                  // decodeJSONFacts: plain ASCII strings too
)

func decodeJSONIn(data []byte, dst any, share jsonShare) error {
	v := reflect.ValueOf(dst)
	if v.Kind() != reflect.Pointer || v.IsNil() || !v.Elem().IsZero() {
		return json.Unmarshal(data, dst)
	}
	var members []memberSpan
	if len(data) >= validMemoMin {
		var valid bool
		if valid, members = longBody(data); !valid {
			return json.Unmarshal(data, dst)
		}
	} else if !jsonCheck(data) {
		return json.Unmarshal(data, dst)
	}
	return decodeValid(data, dst, v, members, share)
}

// decodePart is decodeJSON, or decodeJSONView with shareRaw, of a value
// that a decode of a larger one gave as a json.RawMessage: valid JSON by
// how it was got, since a decode gives a raw value only of JSON it found
// valid (its own check, or encoding/json's), so it isn't checked again.
// The image walk decodes a request's turn, its content, each block and
// the block's image_url or source one inside another, and each decode
// checked and hashed every byte of the pictures in it again: ~1 MB of
// base64 a picture, four times a walk, and the walk runs several times a
// try. Anything that is not such a value goes to decodeJSONIn.
func decodePart(data json.RawMessage, dst any, share jsonShare) error {
	v := reflect.ValueOf(dst)
	if skipJSONSpace(data, 0) >= len(data) || v.Kind() != reflect.Pointer || v.IsNil() || !v.Elem().IsZero() {
		return decodeJSONIn(data, dst, share)
	}
	return decodeValid(data, dst, v, nil, share)
}

// decodeValid is decodeJSONIn of data known valid; members, when not nil,
// are its top level's (longBody).
func decodeValid(data []byte, dst any, v reflect.Value, members []memberSpan, share jsonShare) error {
	start := skipJSONSpace(data, 0)
	elemType := v.Type().Elem()
	if close := misfit(data[start], elemType); close != 0 {
		// An array or object where dst can't take one, as a caller trying
		// a string first and then a list of parts: return encoding/json's
		// exact UnmarshalTypeError without allocating a decodeState/scanner.
		if elemType.Kind() != reflect.Pointer {
			val := "array"
			if data[start] == '{' {
				val = "object"
			}
			return &json.UnmarshalTypeError{Value: val, Type: elemType, Offset: int64(start + 1)}
		}
		return json.Unmarshal(append(data[:start+1:start+1], close), dst)
	}
	if err := fillJSONIn(trimJSON(data), v.Elem(), members, share, fillDeep); err != nil {
		v.Elem().SetZero()
		return json.Unmarshal(data, dst)
	}
	return nil
}

// heldBodies are the request bodies being served (holdBody). A raw value
// decodeJSON finds inside one of them is that body's own bytes, not a
// copy. Each reader of a request decodes its messages into raw values —
// the images, the conversation's id, the prompt, the edits, the chat
// parse — and each copied every message: a 1.5 MB body allocated ~60 MB
// on its way through a group, and three agents sending such bodies at once
// held the heap at ~310 MB (yg6888 on X: ~1 GB). A copy is still made of
// anything else decoded — a buffer a stream fills again, a scanner's line,
// a body built and changed in place — since a raw value of it could be
// written over under its holder.
var heldBodies struct {
	sync.Mutex
	list atomic.Pointer[[][]byte]
	// facts: a held body's bodyFacts, by the body's first byte (factsOf)
	facts map[*byte]heldFacts
	// long: what longBody found of a held body, by its first byte
	long map[*byte]heldLong
	// unq: a held body's long escaped strings as factStringView decoded
	// them, by the body's first byte, then by where each string starts
	unq map[*byte]map[*byte]heldString
	// seen: what the searches of a held body found, by its first byte;
	// every held body has one
	seen map[*byte]*bodySeen
	// ends: what ends each body's hold, by its first byte, for endHold
	ends map[*byte]func()
}

// heldString is a string value of a held body, decoded: n is its length
// in the body, quotes included.
type heldString struct {
	n int
	s string
}

// heldLong is what longBody found of a held body: valid or not, and its
// top level's members.
type heldLong struct {
	n       int
	valid   bool
	members []memberSpan
	seen    *bodySeen // for holdBodyScoped's pre: what is known of it already
	talkRead
}

// heldBodiesMost bounds heldBodies: a body past it is decoded with copies, as
// before, rather than the list growing with requests whose context never
// ends (a test's, a caller's own).
const heldBodiesMost = 64

// heldShareMost bounds how much bigger than a shared value the body it
// keeps alive may be (inHeldBody).
const heldShareMost = 16

// holdBody shares body's bytes with what decodeJSON reads from it until
// ctx is done. body must be the request's as read, which nothing writes
// to: a request body is read whole once (readRequestBody) and only read
// after. The list keeps body itself, not its address, so its memory can't
// be handed to another allocation while it is listed.
func holdBody(ctx context.Context, body []byte) {
	if len(body) < validMemoMin || ctx.Done() == nil {
		return // a short body's copies cost little; one never released would stay listed
	}
	if release := holdBodyScoped(body, nil); release != nil {
		context.AfterFunc(ctx, release)
	}
}

// holdBodyScoped holds body until the returned release function runs, with no
// context.AfterFunc goroutine. When pre is non-nil, its validated top-level
// member spans are recorded immediately so readers never re-validate or hash
// a rewritten body. Returns nil when body is short, already held, or past
// heldBodiesMost. The hold ends once: the function run again does nothing, and
// kept past its first run it keeps none of body's memory.
func holdBodyScoped(body []byte, pre *heldLong) func() {
	if len(body) < validMemoMin {
		return nil
	}
	key := unsafe.SliceData(body)
	heldBodies.Lock()
	old := heldBodies.list.Load()
	var cur [][]byte
	if old != nil {
		cur = *old
	}
	if len(cur) >= heldBodiesMost || slices.ContainsFunc(cur, func(b []byte) bool { return unsafe.SliceData(b) == key }) {
		heldBodies.Unlock()
		return nil // held already: one release ends it
	}
	next := append(slices.Clip(cur), body)
	heldBodies.list.Store(&next)
	seen := &bodySeen{}
	if pre != nil && pre.n == len(body) {
		if heldBodies.long == nil {
			heldBodies.long = map[*byte]heldLong{}
		}
		heldBodies.long[key] = heldLong{n: pre.n, valid: pre.valid, members: pre.members, talkRead: pre.talkRead}
		if pre.seen != nil {
			seen = pre.seen
		}
	}
	if heldBodies.seen == nil {
		heldBodies.seen = map[*byte]*bodySeen{}
	}
	heldBodies.seen[key] = seen
	heldBodies.Unlock()
	var unchanged func()
	if checkHeldBody != nil {
		unchanged = checkHeldBody(body)
	}
	end := func() {
		// once: another body may be read into the same memory when this
		// one is let go, and be held by the same first byte
		heldBodies.Lock()
		held, same := key, unchanged
		key, unchanged = nil, nil
		heldBodies.Unlock()
		if held == nil {
			return
		}
		if same != nil {
			same()
		}
		heldBodies.Lock()
		defer heldBodies.Unlock()
		cur := *heldBodies.list.Load()
		i := slices.IndexFunc(cur, func(b []byte) bool { return unsafe.SliceData(b) == held })
		if i < 0 {
			return
		}
		delete(heldBodies.facts, held)
		delete(heldBodies.long, held)
		delete(heldBodies.unq, held)
		delete(heldBodies.seen, held)
		delete(heldBodies.ends, held)
		next := slices.Delete(slices.Clone(cur), i, i+1)
		heldBodies.list.Store(&next)
	}
	heldBodies.Lock()
	if heldBodies.ends == nil {
		heldBodies.ends = map[*byte]func(){}
	}
	heldBodies.ends[key] = end
	heldBodies.Unlock()
	return end
}

// endHold ends the hold of body before whoever took it does: nothing reads
// body from here on, or it is read as one no longer held is.
func endHold(body []byte) {
	if len(body) < validMemoMin {
		return
	}
	heldBodies.Lock()
	end := heldBodies.ends[unsafe.SliceData(body)]
	heldBodies.Unlock()
	if end != nil {
		end()
	}
}

// shiftMembers copies old after replacing the top-level value starting at
// rawOffset (relative to trimJSON(body)) of length oldLen with newLen bytes.
func shiftMembers(old []memberSpan, rawOffset, oldLen, newLen int) []memberSpan {
	if old == nil {
		return nil
	}
	delta := newLen - oldLen
	out := make([]memberSpan, len(old))
	for i, m := range old {
		if m.v0 == rawOffset && m.v1 == rawOffset+oldLen {
			m.v1 += delta
		} else if m.k0 > rawOffset {
			m.k0 += delta
			m.k1 += delta
			m.v0 += delta
			m.v1 += delta
		}
		out[i] = m
	}
	return out
}

// checkHeldBody, set by the tests, is handed every body holdBody lists and
// returns what checks, as it is released, that the body was not written
// while held. A decoded value shares a held body's bytes, and what is
// read from it is kept by it (factsOf): a body changed in place would
// change them under their holders, or leave them saying what it no longer
// does, so every route the tests serve checks it never is.
var checkHeldBody func(body []byte) (released func())

// inHeldBody says whether raw lies within a body holdBody holds and is
// at least 1/heldShareMost of it. A value kept past its request — a
// cache's entry, a remembered signature — keeps the whole body it shares
// alive, so a small one is still copied: a kept value holds at most
// heldShareMost times its own size. The values worth sharing are the big
// ones, the messages and the long turns, which each reader copied whole.
func inHeldBody(raw []byte) bool {
	l := heldBodies.list.Load()
	if l == nil || len(raw) == 0 {
		return false
	}
	p := uintptr(unsafe.Pointer(unsafe.SliceData(raw)))
	for _, b := range *l {
		s := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
		if p >= s && p+uintptr(len(raw)) <= s+uintptr(len(b)) {
			return len(raw)*heldShareMost >= len(b)
		}
	}
	return false
}

// validWithin says raw, a value read off a body by walking it, needs no
// check of its own: it lies within a held body that is either checked
// whole already (jsonValid's heldLong) or of which raw is a big part
// (inHeldBody, as before). The prompt's readers checked each message's
// content again, byte by byte, those under 1/heldShareMost of the body
// (every one but the longest), after the whole body had been checked:
// a second pass over the conversation for each request. This is for
// validity only; whether raw's bytes may be shared stays inHeldBody's.
func validWithin(raw []byte) bool {
	if inHeldBody(raw) {
		return true
	}
	key, n := heldBodyOf(raw)
	if key == nil {
		return false
	}
	heldBodies.Lock()
	e, ok := heldBodies.long[key]
	heldBodies.Unlock()
	return ok && e.valid && e.n == n
}

// heldBodyOf is the held body raw lies within: its first byte and length,
// or nil.
func heldBodyOf(raw []byte) (*byte, int) {
	l := heldBodies.list.Load()
	if l == nil || len(raw) == 0 {
		return nil, 0
	}
	p := uintptr(unsafe.Pointer(unsafe.SliceData(raw)))
	for _, b := range *l {
		s := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
		if p >= s && p+uintptr(len(raw)) <= s+uintptr(len(b)) {
			return unsafe.SliceData(b), len(b)
		}
	}
	return nil, 0
}

// misfit is the closing bracket of the array or object that open starts
// when a value of type t can't hold it, or 0.
func misfit(open byte, t reflect.Type) byte {
	for {
		if t == rawMessageType || t.Implements(jsonUnmarshalerType) || t.Implements(textUnmarshalerType) ||
			reflect.PointerTo(t).Implements(jsonUnmarshalerType) || reflect.PointerTo(t).Implements(textUnmarshalerType) {
			return 0
		}
		if t.Kind() != reflect.Pointer {
			break
		}
		t = t.Elem()
	}
	switch k := t.Kind(); {
	case k == reflect.Interface:
	case open == '[' && k != reflect.Slice && k != reflect.Array:
		return ']'
	case open == '{' && k != reflect.Struct && k != reflect.Map:
		return '}'
	}
	return 0
}

// viewRaw is a raw JSON value that a decode shares with the bytes it is
// read from, in every mode: decodeJSON's copy of each value is for one
// kept past the decode, and a viewRaw is for one that isn't, read
// through and dropped by readers that copy what they keep of it.
// readAnthropicOpts' full parse copied every message's content before
// reading each again into its blocks, 1.8 MB of a 1.3 MB request's
// 12.8 MB. encoding/json, which a value it leaves to it reaches, copies
// as it does a json.RawMessage.
type viewRaw []byte

func (r *viewRaw) UnmarshalJSON(b []byte) error {
	*r = append((*r)[:0], b...)
	return nil
}

// errSlowJSON sends a value to json.Unmarshal (decodeJSON).
var errSlowJSON = errors.New("decoded by encoding/json")

var (
	rawMessageType      = reflect.TypeFor[json.RawMessage]()
	viewRawType         = reflect.TypeFor[viewRaw]()
	jsonUnmarshalerType = reflect.TypeFor[json.Unmarshaler]()
	textUnmarshalerType = reflect.TypeFor[encoding.TextUnmarshaler]()
	stringType          = reflect.TypeFor[string]()
	fastFieldsByType    sync.Map // reflect.Type → *fastFields
	errFastFieldsUnfit  = errors.New("struct not decoded field by field")
	jsonNull            = []byte("null")
	jsonTrue, jsonFalse = []byte("true"), []byte("false")
)

// fastFields are the fields of a struct as encoding/json names them.
type fastFields struct {
	names []string
	index []int
	err   error
}

func jsonFieldsOf(t reflect.Type) *fastFields {
	if f, ok := fastFieldsByType.Load(t); ok {
		return f.(*fastFields)
	}
	f := &fastFields{}
	for i := range t.NumField() {
		sf := t.Field(i)
		if sf.Anonymous {
			f.err = errFastFieldsUnfit // promoted fields: encoding/json's
			break
		}
		if !sf.IsExported() {
			continue
		}
		tag := sf.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, opts, _ := bytes.Cut([]byte(tag), []byte(","))
		for o := range bytes.SplitSeq(opts, []byte(",")) {
			if string(o) == "string" {
				f.err = errFastFieldsUnfit
			}
		}
		if !validTagName(string(name)) {
			name = []byte(sf.Name)
		}
		if slices.Contains(f.names, string(name)) {
			f.err = errFastFieldsUnfit // encoding/json picks one, or neither
		}
		f.names = append(f.names, string(name))
		f.index = append(f.index, i)
	}
	fastFieldsByType.Store(t, f)
	return f
}

// validTagName is encoding/json's isValidTag.
func validTagName(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		switch {
		case bytes.ContainsRune([]byte("!#$%&()*+-./:;<=>?@[]^_{|}~ "), c):
		case !unicode.IsLetter(c) && !unicode.IsDigit(c):
			return false
		}
	}
	return true
}

// field is the field of f that key names, as encoding/json picks it: its
// exact name, or else the first whose name matches without case.
func (f *fastFields) field(key []byte) int {
	for i, n := range f.names {
		if n == string(key) {
			return i
		}
	}
	for i, n := range f.names {
		if bytes.EqualFold([]byte(n), key) {
			return i
		}
	}
	return -1
}

// fillJSON decodes raw, a whole valid JSON value, into v; errSlowJSON or
// another error leaves it to encoding/json.
func fillJSON(raw []byte, v reflect.Value, share jsonShare) error {
	return fillJSONIn(raw, v, nil, share, fillDeep)
}

// fillDeep is how many lists, maps and structs in one another fillJSON
// decodes: it reads each to its end before what is in it. Only a type that
// holds itself, as a namespace's tools can be namespaces, goes deeper, and
// a megabyte 4,000 namespaces deep was read 4,000 times.
const fillDeep = 32

// fillJSONIn is fillJSON with where raw's members are, when known
// (longBody): a struct or map at raw's top is filled from them. share
// is decodeJSONView's: every raw value is raw's own bytes. deep is how
// many more levels it goes down.
func fillJSONIn(raw []byte, v reflect.Value, members []memberSpan, share jsonShare, deep int) error {
	t := v.Type()
	if t == viewRawType {
		v.SetBytes(raw[:len(raw):len(raw)])
		return nil
	}
	if t == rawMessageType {
		if share != copyAll || inHeldBody(raw) {
			// the request's own body, which nothing writes to: shared,
			// and capped so an append to it can't write over the body
			v.SetBytes(raw[:len(raw):len(raw)])
		} else {
			v.SetBytes(bytes.Clone(raw)) // a copy, as encoding/json makes
		}
		return nil
	}
	if t.Kind() != reflect.Pointer && (t.Implements(jsonUnmarshalerType) || t.Implements(textUnmarshalerType) ||
		reflect.PointerTo(t).Implements(jsonUnmarshalerType) || reflect.PointerTo(t).Implements(textUnmarshalerType)) {
		return json.Unmarshal(raw, v.Addr().Interface()) // it decodes itself
	}
	if deep < 0 {
		return errSlowJSON
	}
	null := bytes.Equal(raw, jsonNull)
	switch t.Kind() {
	case reflect.Pointer:
		if null {
			v.SetZero()
			return nil
		}
		if t.Implements(jsonUnmarshalerType) || t.Implements(textUnmarshalerType) {
			return json.Unmarshal(raw, v.Addr().Interface())
		}
		if v.IsNil() {
			v.Set(reflect.New(t.Elem()))
		}
		return fillJSONIn(raw, v.Elem(), members, share, deep)
	case reflect.String:
		if null {
			return nil
		}
		if raw[0] != '"' {
			return errSlowJSON
		}
		if share == shareText && len(raw) >= 2 && raw[len(raw)-1] == '"' {
			if in := raw[1 : len(raw)-1]; plainASCII(in) {
				v.SetString(unsafe.String(unsafe.SliceData(in), len(in)))
				return nil
			}
		}
		s, ok := unquoteJSON(raw)
		if !ok {
			return errSlowJSON
		}
		v.SetString(s)
		return nil
	case reflect.Bool:
		switch {
		case null:
		case bytes.Equal(raw, jsonTrue):
			v.SetBool(true)
		case bytes.Equal(raw, jsonFalse):
			v.SetBool(false)
		default:
			return errSlowJSON
		}
		return nil
	case reflect.Struct:
		if null {
			return nil
		}
		if raw[0] != '{' {
			return errSlowJSON
		}
		f := jsonFieldsOf(t)
		if f.err != nil {
			return f.err
		}
		// seen is a bit a field, in few or in many when a struct has more
		// than 64: a []bool made for each struct decoded was one of a
		// request's commonest allocations
		var few uint64
		var many []bool
		var err error
		eachMemberIn(raw, members, func(key, val []byte) bool {
			name, ok := keyName(key)
			if !ok {
				err = errSlowJSON
				return false
			}
			i := f.field(name)
			if i < 0 {
				return true
			}
			twice := false
			if len(f.names) <= 64 {
				twice, few = few&(1<<i) != 0, few|1<<i
			} else {
				if many == nil {
					many = make([]bool, len(f.names))
				}
				twice, many[i] = many[i], true
			}
			if twice {
				err = errSlowJSON // a key twice: encoding/json merges them
				return false
			}
			err = fillJSONIn(val, v.Field(f.index[i]), nil, share, deep-1)
			return err == nil
		})
		return err
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return errSlowJSON // base64, or bytes of a type of their own
		}
		if null {
			v.SetZero()
			return nil
		}
		if raw[0] != '[' {
			return errSlowJSON
		}
		// a list longer than the stack's goes to one used before (elemList)
		var few [8][]byte
		var many *elemList
		n := 0
		eachElement(raw, func(el []byte) bool {
			if n < len(few) {
				few[n] = el
			} else {
				if many == nil {
					many = elemLists.Get().(*elemList)
					many.els = append(many.els, few[:]...)
				}
				many.els = append(many.els, el)
			}
			n++
			return true
		})
		if n == 0 {
			v.Set(reflect.MakeSlice(t, 0, 0)) // [] is an empty slice, not nil
			return nil
		}
		// grown where it is, the slice takes one allocation, its array:
		// reflect.MakeSlice boxed its header in another. A failed fill
		// leaves it part filled; the decode that called zeroes it all
		// (decodeValid). An emptied one's room is used again (eachDecoded)
		if v.Len() != 0 || v.Cap() < n {
			v.SetZero()
			v.Grow(n)
		}
		v.SetLen(n)
		elems := few[:min(n, len(few))]
		if many != nil {
			elems = many.els
		}
		var err error
		for i, el := range elems {
			if err = fillJSONIn(el, v.Index(i), nil, share, deep-1); err != nil {
				break
			}
		}
		if many != nil {
			many.done()
		}
		return err
	case reflect.Map:
		if t.Key() != stringType {
			return errSlowJSON
		}
		if null {
			v.SetZero()
			return nil
		}
		if raw[0] != '{' {
			return errSlowJSON
		}
		if v.IsNil() {
			v.Set(reflect.MakeMap(t))
		}
		var err error
		eachMemberIn(raw, members, func(key, val []byte) bool {
			name, ok := unquoteJSON(key)
			if !ok {
				err = errSlowJSON
				return false
			}
			el := reflect.New(t.Elem()).Elem()
			if err = fillJSONIn(val, el, nil, share, deep-1); err != nil {
				return false
			}
			v.SetMapIndex(reflect.ValueOf(name), el)
			return true
		})
		return err
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		// a number, as encoding/json's literalStore reads one: null leaves
		// it as it was, and anything it refuses (a string, a fraction for
		// an int, a value out of range) is left to encoding/json. Every
		// usage count, index and sequence number of a reply came here
		// through encoding/json's whole decode state
		if null {
			return nil
		}
		if c := raw[0]; c != '-' && (c < '0' || c > '9') {
			return errSlowJSON
		}
		s := unsafe.String(unsafe.SliceData(raw), len(raw)) // read, not kept
		switch t.Kind() {
		case reflect.Float32, reflect.Float64:
			n, err := strconv.ParseFloat(s, t.Bits())
			if err != nil || v.OverflowFloat(n) {
				return errSlowJSON
			}
			v.SetFloat(n)
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || v.OverflowInt(n) {
				return errSlowJSON
			}
			v.SetInt(n)
		default:
			n, err := strconv.ParseUint(s, 10, 64)
			if err != nil || v.OverflowUint(n) {
				return errSlowJSON
			}
			v.SetUint(n)
		}
		return nil
	}
	// interfaces and the rest
	return json.Unmarshal(raw, v.Addr().Interface())
}

// rawObject is json.Unmarshal(data, &m) for m a map[string]json.RawMessage.
func rawObject(data []byte) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	err := decodeJSON(data, &m)
	return m, err
}

// rawArray is json.Unmarshal(data, &a) for a a []json.RawMessage.
func rawArray(data []byte) ([]json.RawMessage, error) {
	var a []json.RawMessage
	err := decodeJSON(data, &a)
	return a, err
}

func isJSONSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func skipJSONSpace(data []byte, i int) int {
	const spaces = 0x2020202020202020 // a padded body's runs of spaces, 8 at a time
	for i+8 <= len(data) && binary.LittleEndian.Uint64(data[i:]) == spaces {
		i += 8
	}
	for i < len(data) && isJSONSpace(data[i]) {
		i++
	}
	return i
}

func trimJSON(data []byte) []byte {
	i := skipJSONSpace(data, 0)
	j := len(data)
	for j-8 >= i && binary.LittleEndian.Uint64(data[j-8:]) == 0x2020202020202020 {
		j -= 8
	}
	for j > i && isJSONSpace(data[j-1]) {
		j--
	}
	return data[i:j]
}

// eachMember calls f with each member of obj, a valid JSON object, its key
// still quoted, until f returns false.
func eachMember(obj []byte, f func(key, val []byte) bool) {
	eachMemberAt(obj, func(k0, k1, v0, v1 int) bool { return f(obj[k0:k1], obj[v0:v1:v1]) })
}

// eachMemberIn is eachMember, from where its members are when known
// (longBody), else by splitting obj.
func eachMemberIn(obj []byte, members []memberSpan, f func(key, val []byte) bool) {
	if members == nil {
		if h := topSplit.Load(); h != nil && len(obj) >= validMemoMin {
			(*h)(obj)
		}
		eachMember(obj, f)
		return
	}
	for _, m := range members {
		if !f(obj[m.k0:m.k1], obj[m.v0:m.v1:m.v1]) {
			return
		}
	}
}

// eachMemberAt is eachMember by offsets: the key at [k0, k1), the value
// at [v0, v1).
func eachMemberAt(obj []byte, f func(k0, k1, v0, v1 int) bool) {
	i := skipJSONSpace(obj, 1)
	if obj[i] == '}' {
		return
	}
	for {
		k := i
		i = skipJSONString(obj, i)
		k1 := i
		i = skipJSONSpace(obj, i)
		i = skipJSONSpace(obj, i+1) // ':'
		s := i
		i = skipJSONValue(obj, i)
		if !f(k, k1, s, i) {
			return
		}
		i = skipJSONSpace(obj, i)
		if obj[i] != ',' {
			return
		}
		i = skipJSONSpace(obj, i+1)
	}
}

// eachElement calls f with each element of arr, valid JSON, until f
// returns false; with nothing for a value that isn't an array.
func eachElement(arr []byte, f func(el []byte) bool) {
	if len(arr) == 0 || arr[0] != '[' {
		return
	}
	if ends, ok := talkEndsOf(arr); ok {
		ends.each(arr, 0, f)
		return
	}
	i := skipJSONSpace(arr, 1)
	if arr[i] == ']' {
		return
	}
	for {
		s := i
		i = skipJSONValue(arr, i)
		if !f(arr[s:i:i]) {
			return
		}
		i = skipJSONSpace(arr, i)
		if arr[i] != ',' {
			return
		}
		i = skipJSONSpace(arr, i+1)
	}
}

// elementsOf is the elements of raw, a valid JSON value, when it is an array
// (nil otherwise), each a capped slice of raw so an append never writes
// into it. A reader that only looks at a list's items takes them this way
// rather than decoding a []json.RawMessage, which copies each one that
// doesn't share a held body.
func elementsOf(raw []byte) []json.RawMessage {
	if len(raw) == 0 || raw[0] != '[' {
		return nil
	}
	l := listElements(raw)
	defer l.done()
	if len(l.els) == 0 {
		return nil
	}
	// at its length: grown an element at a time, the list was allocated
	// two and a half times over
	out := make([]json.RawMessage, len(l.els))
	for i, el := range l.els {
		out[i] = el
	}
	return out
}

// hasElements says raw, a valid JSON value, is an array with an element:
// what a non-empty elementsOf says, without listing them.
func hasElements(raw []byte) bool {
	return len(raw) > 0 && raw[0] == '[' && raw[skipJSONSpace(raw, 1)] != ']'
}

// inputList is a request's input list, raw from a decoded body (so valid
// JSON), for a reader that looks at its items and keeps none past its
// return: elementsOf, so no item is copied. Decoding it as a
// []json.RawMessage copied every item, since each is under a sixteenth of
// the body (heldShareMost): 3.7 of the 20 MB a 680 KB Codex request
// allocated went to such copies (#3383). ok is what that decode's error
// was: false when the input is missing or neither a list nor null.
func inputList(raw json.RawMessage) ([]json.RawMessage, bool) {
	raw = trimJSON(raw)
	switch {
	case len(raw) == 0:
		return nil, false
	case raw[0] == '[':
		return elementsOf(raw), true
	case string(raw) == "null":
		return nil, true
	}
	return nil, false
}

// skipJSONString is the end of the valid JSON string at i.
func skipJSONString(data []byte, i int) int {
	i++
	for {
		j := bytes.IndexByte(data[i:], '"')
		if j < 0 {
			return len(data)
		}
		i += j
		n := 0
		for k := i - 1; data[k] == '\\'; k-- {
			n++
		}
		i++
		if n%2 == 0 {
			return i
		}
	}
}

// skipJSONValue is the end of the valid JSON value at i.
func skipJSONValue(data []byte, i int) int {
	switch data[i] {
	case '"':
		return skipJSONString(data, i)
	case '{', '[':
		depth := 0
		for i < len(data) {
			switch data[i] {
			case '"':
				i = skipJSONString(data, i)
				continue
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return i + 1
				}
			}
			i++
		}
		return i
	}
	for i < len(data) {
		switch c := data[i]; {
		case c == ',' || c == '}' || c == ']' || isJSONSpace(c):
			return i
		}
		i++
	}
	return i
}

// keyName is a member's key as unquoteJSON reads it, without making a
// string of it: a plain ASCII key, the kind nearly every key is, is the
// bytes between its quotes.
func keyName(key []byte) ([]byte, bool) {
	if len(key) < 2 || key[0] != '"' || key[len(key)-1] != '"' {
		return nil, false
	}
	k := key[1 : len(key)-1]
	for _, c := range k {
		if c == '\\' || c == '"' || c < ' ' || c >= utf8.RuneSelf {
			name, ok := unquoteJSON(key)
			return []byte(name), ok
		}
	}
	return k, true
}

// unquoteJSON is the string a valid JSON string literal holds, as
// encoding/json decodes it (unquoteBytes): invalid UTF-8 and lone
// surrogates become U+FFFD.
// stopsPlainASCII reports whether any byte of x is >= 0x80, < 0x20, '"' or '\'.
func stopsPlainASCII(x uint64) bool {
	const ones, highs = 0x0101010101010101, 0x8080808080808080
	quote, slash := x^(ones*'"'), x^(ones*'\\')
	return (x|(x-ones*0x20)|((quote-ones)&^quote)|((slash-ones)&^slash))&highs != 0
}

func unquoteJSON(q []byte) (string, bool) {
	if len(q) < 2 || q[0] != '"' || q[len(q)-1] != '"' {
		return "", false
	}
	s := q[1 : len(q)-1]
	r := 0
	for r < len(s) {
		for r+8 <= len(s) && !stopsPlainASCII(binary.LittleEndian.Uint64(s[r:])) {
			r += 8
		}
		if r >= len(s) {
			break
		}
		c := s[r]
		if c == '\\' || c == '"' || c < ' ' {
			break
		}
		if c < utf8.RuneSelf {
			r++
			continue
		}
		rr, size := utf8.DecodeRune(s[r:])
		if rr == utf8.RuneError && size == 1 {
			break
		}
		r += size
	}
	if r == len(s) {
		return string(s), true
	}
	b := make([]byte, 0, len(s)+2*utf8.UTFMax)
	b = append(b, s[:r]...)
	for r < len(s) {
		if r+8 <= len(s) && !stopsPlainASCII(binary.LittleEndian.Uint64(s[r:])) {
			start := r
			r += 8
			for r+8 <= len(s) && !stopsPlainASCII(binary.LittleEndian.Uint64(s[r:])) {
				r += 8
			}
			b = append(b, s[start:r]...)
			continue
		}
		switch c := s[r]; {
		case c == '\\':
			r++
			if r >= len(s) {
				return "", false
			}
			switch s[r] {
			default:
				return "", false
			case '"', '\\', '/', '\'':
				b = append(b, s[r])
				r++
			case 'b':
				b = append(b, '\b')
				r++
			case 'f':
				b = append(b, '\f')
				r++
			case 'n':
				b = append(b, '\n')
				r++
			case 'r':
				b = append(b, '\r')
				r++
			case 't':
				b = append(b, '\t')
				r++
			case 'u':
				r--
				rr := hex4(s[r:])
				if rr < 0 {
					return "", false
				}
				r += 6
				if utf16.IsSurrogate(rr) {
					if dec := utf16.DecodeRune(rr, hex4(s[r:])); dec != unicode.ReplacementChar {
						r += 6
						b = utf8.AppendRune(b, dec)
						break
					}
					rr = unicode.ReplacementChar
				}
				b = utf8.AppendRune(b, rr)
			}
		case c == '"', c < ' ':
			return "", false
		case c < utf8.RuneSelf:
			b = append(b, c)
			r++
		default:
			rr, size := utf8.DecodeRune(s[r:])
			r += size
			b = utf8.AppendRune(b, rr)
		}
	}
	if cap(b)-len(b) > len(b)/4 {
		// \u escapes came to much less than they were: a copy of its
		// own size, so a string kept long holds no room it doesn't use
		return string(b), true
	}
	// b is this string's own and nothing writes to it again: the string
	// is b, not a second copy of a long text (a turn's text has escapes,
	// its newlines at least, and was copied twice on every request)
	return unsafe.String(unsafe.SliceData(b), len(b)), true
}

// unquotedLen is len of what unquoteJSON gives for q, without making it:
// the decoded length of a string with escapes, invalid UTF-8 and lone
// surrogates counted as U+FFFD.
func unquotedLen(q []byte) (int, bool) {
	if len(q) < 2 || q[0] != '"' || q[len(q)-1] != '"' {
		return 0, false
	}
	s := q[1 : len(q)-1]
	n, r := 0, 0
	for r < len(s) {
		if r+8 <= len(s) && !stopsPlainASCII(binary.LittleEndian.Uint64(s[r:])) {
			r += 8
			n += 8
			continue
		}
		switch c := s[r]; {
		case c == '\\':
			r++
			if r >= len(s) {
				return 0, false
			}
			switch s[r] {
			default:
				return 0, false
			case '"', '\\', '/', '\'', 'b', 'f', 'n', 'r', 't':
				n++
				r++
			case 'u':
				r--
				rr := hex4(s[r:])
				if rr < 0 {
					return 0, false
				}
				r += 6
				if utf16.IsSurrogate(rr) {
					if dec := utf16.DecodeRune(rr, hex4(s[r:])); dec != unicode.ReplacementChar {
						r += 6
						n += utf8.RuneLen(dec)
						break
					}
					rr = unicode.ReplacementChar
				}
				n += utf8.RuneLen(rr)
			}
		case c == '"', c < ' ':
			return 0, false
		case c < utf8.RuneSelf:
			n++
			r++
		default:
			rr, size := utf8.DecodeRune(s[r:])
			r += size
			n += utf8.RuneLen(rr)
		}
	}
	return n, true
}

// jsonFieldIs says whether quoted, a member's key, names the field whose
// name folds to upper (an ASCII name, upper case), as encoding/json
// matches them (its foldName): ASCII in any case, and another rune as the
// smallest of its unicode.SimpleFold orbit, so a Kelvin sign is a K and a
// long s an S, but a dotless ı is no I.
func jsonFieldIs(quoted []byte, upper string) bool {
	in := quoted[1 : len(quoted)-1]
	if plainASCII(in) {
		if len(in) != len(upper) {
			return false
		}
		for i, c := range in {
			if 'a' <= c && c <= 'z' {
				c -= 'a' - 'A'
			}
			if c != upper[i] {
				return false
			}
		}
		return true
	}
	k, ok := unquoteJSON(quoted)
	if !ok {
		return false
	}
	i := 0
	for _, r := range k {
		if r < utf8.RuneSelf {
			if 'a' <= r && r <= 'z' {
				r -= 'a' - 'A'
			}
		} else {
			for {
				r2 := unicode.SimpleFold(r)
				if r2 <= r {
					r = r2
					break
				}
				r = r2
			}
		}
		if r >= utf8.RuneSelf || i >= len(upper) || byte(r) != upper[i] {
			return false
		}
		i++
	}
	return i == len(upper)
}

// hex4 is encoding/json's getu4: the rune of the \uXXXX at s, or -1.
func hex4(s []byte) rune {
	if len(s) < 6 || s[0] != '\\' || s[1] != 'u' {
		return -1
	}
	var r rune
	for _, c := range s[2:6] {
		switch {
		case '0' <= c && c <= '9':
			c = c - '0'
		case 'a' <= c && c <= 'f':
			c = c - 'a' + 10
		case 'A' <= c && c <= 'F':
			c = c - 'A' + 10
		default:
			return -1
		}
		r = r*16 + rune(c)
	}
	return r
}

// jsonMaxDepth is encoding/json's maxNestingDepth.
const jsonMaxDepth = 10000

// validMemoMin is the size from which jsonValid remembers what it found
// valid. A request body is decoded a dozen times or more on its way
// (modelOf, parse, the prompt, the conversation, the effort, the images…),
// and each decodeJSON checked all of it again: ~2.5ms a time at 2 MB, a
// fifth of the CPU of serving it.
const validMemoMin = 32 << 10

// validMemo is the last bodies found valid, by length and a hash under a
// seed of this process's own.
var validMemo struct {
	sync.Mutex
	sums [8]validEntry
	next int
}

type validSum struct {
	n   int
	sum uint64
}

// validEntry is a body remembered valid, and where its top level's
// members are, once a decode has split it (nil before, and for a body not
// an object).
type validEntry struct {
	validSum
	members []memberSpan
}

// memberSpan is a member of a body's top-level object: its key, quoted,
// at [k0, k1) and its value at [v0, v1), of the body trimmed (trimJSON).
type memberSpan struct{ k0, k1, v0, v1 int }

// topSplit, when set (tests), is told of each object of validMemoMin or
// more that decodeJSON splits at its members.
var topSplit atomic.Pointer[func(data []byte)]

// longBody is what decodeJSON knows of a body of validMemoMin or more:
// valid or not, and where its top level's members are. The members are
// remembered with the body, as its validity is: a request's body was split
// at its top level again by each of the dozen decodes it went through,
// each a walk over every byte of the conversation.
func longBody(data []byte) (valid bool, members []memberSpan) {
	if e, held := heldLongOf(data); held {
		return e.valid, e.members
	}
	s := validSum{len(data), validHash(data)}
	validMemo.Lock()
	i := slices.IndexFunc(validMemo.sums[:], func(e validEntry) bool { return e.validSum == s })
	if i >= 0 && validMemo.sums[i].members != nil {
		members = validMemo.sums[i].members
		validMemo.Unlock()
		return true, members
	}
	validMemo.Unlock()
	if i < 0 && !heldMember(data) {
		if f := validScanned.Load(); f != nil {
			(*f)(data)
		}
		if !jsonCheck(data) {
			return false, nil
		}
	}
	raw := trimJSON(data)
	if raw[0] == '{' {
		if f := topSplit.Load(); f != nil {
			(*f)(data)
		}
		members = []memberSpan{}
		eachMemberAt(raw, func(k0, k1, v0, v1 int) bool {
			members = append(members, memberSpan{k0, k1, v0, v1})
			return true
		})
	}
	validMemo.Lock()
	if i = slices.IndexFunc(validMemo.sums[:], func(e validEntry) bool { return e.validSum == s }); i >= 0 {
		validMemo.sums[i].members = members
	} else {
		validMemo.sums[validMemo.next] = validEntry{s, members}
		validMemo.next = (validMemo.next + 1) % len(validMemo.sums)
	}
	validMemo.Unlock()
	return true, members
}

var validSeed = maphash.MakeSeed()

// validHash is data's sum in validMemo.
func validHash(data []byte) uint64 {
	if f := validHashed.Load(); f != nil {
		(*f)(data)
	}
	return maphash.Bytes(validSeed, data)
}

// validHashed, when set (tests), is told of each body validHash sums.
var validHashed atomic.Pointer[func(data []byte)]

// heldLongOf is what longBody finds of data when data is a body being
// served (holdBody), whole, and whether it is one. A held body is not
// written while held, so it is known again by where it is, not by a hash
// of all its bytes: each of the dozen decodes a request went through
// summed its whole body, a twentieth of the gateway's CPU on long Codex
// requests (#4371). What is found is kept until the body is released.
func heldLongOf(data []byte) (heldLong, bool) {
	key := unsafe.SliceData(data)
	heldBodies.Lock()
	e, ok := heldBodies.long[key]
	heldBodies.Unlock()
	if ok && e.n == len(data) {
		return e, true
	}
	l := heldBodies.list.Load()
	if l == nil || !slices.ContainsFunc(*l, func(b []byte) bool { return unsafe.SliceData(b) == key && len(b) == len(data) }) {
		return heldLong{}, false
	}
	e = heldLong{n: len(data)}
	if f := validScanned.Load(); f != nil {
		(*f)(data)
	}
	if e.valid, e.members, e.talkRead = checkTop(data); e.members != nil {
		if f := topSplit.Load(); f != nil {
			(*f)(data)
		}
	}
	heldBodies.Lock()
	defer heldBodies.Unlock()
	// only while body is held: one released may be freed, and its memory
	// given to another body that would read as this one (factsOf)
	if l := heldBodies.list.Load(); l != nil && slices.ContainsFunc(*l, func(b []byte) bool { return unsafe.SliceData(b) == key && len(b) == len(data) }) {
		if heldBodies.long == nil {
			heldBodies.long = map[*byte]heldLong{}
		}
		heldBodies.long[key] = e
	}
	return e, true
}

// heldMember is whether data is the whole value of a top-level member of a
// body being served that heldLongOf found valid: a part of a valid value
// split at its members is valid itself, so it is not checked byte by byte
// again. A request's conversation (a Responses request's input, a chat's
// messages) is decoded alone by each of its readers, and the first decode
// of each, as a value of its own, checked all of it again: two readers at
// once (the prompt's, the folder's) each did, before the hash memo knew
// it. A 516 MB Codex turn of generated images was checked three times over
// before routing, past the 30s magpie gives its own work there under
// -race on a loaded CI machine (#5281).
func heldMember(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	p := uintptr(unsafe.Pointer(unsafe.SliceData(data)))
	l := heldBodies.list.Load()
	if l == nil {
		return false
	}
	heldBodies.Lock()
	defer heldBodies.Unlock()
	for _, b := range *l {
		e, ok := heldBodies.long[unsafe.SliceData(b)]
		if !ok || !e.valid || e.n != len(b) || len(e.members) == 0 {
			continue
		}
		raw := trimJSON(b)
		start := uintptr(unsafe.Pointer(unsafe.SliceData(raw)))
		if p < start || p+uintptr(len(data)) > start+uintptr(len(raw)) {
			continue
		}
		off := int(p - start)
		i, found := slices.BinarySearchFunc(e.members, off, func(m memberSpan, off int) int { return m.v0 - off })
		return found && e.members[i].v1-e.members[i].v0 == len(data)
	}
	return false
}

// validScanned, when set (tests), is told of each body of validMemoMin or
// more that jsonValid checks byte by byte.
var validScanned atomic.Pointer[func(data []byte)]

// jsonValid is json.Valid, without stepping through each byte by a call:
// the grammar, and the depth past which encoding/json gives up, are its.
// A long body found valid is remembered, and not checked again.
func jsonValid(data []byte) bool {
	if len(data) < validMemoMin {
		return jsonCheck(data)
	}
	if e, held := heldLongOf(data); held {
		return e.valid
	}
	if heldMember(data) {
		return true
	}
	s := validSum{len(data), validHash(data)}
	validMemo.Lock()
	known := slices.ContainsFunc(validMemo.sums[:], func(e validEntry) bool { return e.validSum == s })
	validMemo.Unlock()
	if known {
		return true
	}
	if f := validScanned.Load(); f != nil {
		(*f)(data)
	}
	if !jsonCheck(data) {
		return false
	}
	validMemo.Lock()
	validMemo.sums[validMemo.next] = validEntry{validSum: s}
	validMemo.next = (validMemo.next + 1) % len(validMemo.sums)
	validMemo.Unlock()
	return true
}

// jsonCheck is jsonValid's check itself.
func jsonCheck(data []byte) bool {
	i := skipJSONSpace(data, 0)
	i, ok := validJSONValue(data, i, 0)
	return ok && skipJSONSpace(data, i) == len(data)
}

// jsonStringByte marks the bytes that end a run of a string's plain bytes.
var jsonStringByte = func() (t [256]bool) {
	for c := range 0x20 {
		t[c] = true
	}
	t['"'], t['\\'] = true, true
	return t
}()

func validJSONValue(data []byte, i, depth int) (int, bool) {
	if i >= len(data) {
		return i, false
	}
	switch c := data[i]; {
	case c == '"':
		return validJSONString(data, i)
	case c == '{':
		if depth+1 > jsonMaxDepth {
			return i, false
		}
		i = skipJSONSpace(data, i+1)
		if i < len(data) && data[i] == '}' {
			return i + 1, true
		}
		for {
			if i >= len(data) || data[i] != '"' {
				return i, false
			}
			var ok bool
			if i, ok = validJSONString(data, i); !ok {
				return i, false
			}
			i = skipJSONSpace(data, i)
			if i >= len(data) || data[i] != ':' {
				return i, false
			}
			i = skipJSONSpace(data, i+1)
			if i, ok = validJSONValue(data, i, depth+1); !ok {
				return i, false
			}
			i = skipJSONSpace(data, i)
			if i >= len(data) {
				return i, false
			}
			switch data[i] {
			case '}':
				return i + 1, true
			case ',':
				i = skipJSONSpace(data, i+1)
			default:
				return i, false
			}
		}
	case c == '[':
		if depth+1 > jsonMaxDepth {
			return i, false
		}
		i = skipJSONSpace(data, i+1)
		if i < len(data) && data[i] == ']' {
			return i + 1, true
		}
		for {
			var ok bool
			if i, ok = validJSONValue(data, i, depth+1); !ok {
				return i, false
			}
			i = skipJSONSpace(data, i)
			if i >= len(data) {
				return i, false
			}
			switch data[i] {
			case ']':
				return i + 1, true
			case ',':
				i = skipJSONSpace(data, i+1)
			default:
				return i, false
			}
		}
	case c == 't':
		return i + 4, bytes.HasPrefix(data[i:], jsonTrue)
	case c == 'f':
		return i + 5, bytes.HasPrefix(data[i:], jsonFalse)
	case c == 'n':
		return i + 4, bytes.HasPrefix(data[i:], jsonNull)
	case c == '-' || '0' <= c && c <= '9':
		return validJSONNumber(data, i)
	}
	return i, false
}

// stopsString says whether any of the 8 bytes of x ends a run of a
// string's plain bytes: a control byte, a quote or a backslash. It may
// say so of a plain byte after one that does, never miss one.
func stopsString(x uint64) bool {
	const ones, highs = 0x0101010101010101, 0x8080808080808080
	quote, slash := x^(ones*'"'), x^(ones*'\\')
	return ((x-ones*0x20)&^x|(quote-ones)&^quote|(slash-ones)&^slash)&highs != 0
}

func validJSONString(data []byte, i int) (int, bool) {
	i++
	for i < len(data) {
		for i+8 <= len(data) && !stopsString(binary.LittleEndian.Uint64(data[i:])) {
			i += 8
		}
		if i >= len(data) {
			break
		}
		c := data[i]
		if !jsonStringByte[c] {
			i++
			continue
		}
		switch {
		case c == '"':
			return i + 1, true
		case c < 0x20:
			return i, false
		}
		// a backslash
		if i+1 >= len(data) {
			return i, false
		}
		switch data[i+1] {
		case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
			i += 2
		case 'u':
			if i+6 > len(data) {
				return i, false
			}
			for _, h := range data[i+2 : i+6] {
				if !('0' <= h && h <= '9' || 'a' <= h && h <= 'f' || 'A' <= h && h <= 'F') {
					return i, false
				}
			}
			i += 6
		default:
			return i, false
		}
	}
	return i, false
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

func validJSONNumber(data []byte, i int) (int, bool) {
	if data[i] == '-' {
		i++
	}
	switch {
	case i >= len(data):
		return i, false
	case data[i] == '0':
		i++
	case isDigit(data[i]):
		for i < len(data) && isDigit(data[i]) {
			i++
		}
	default:
		return i, false
	}
	if i < len(data) && data[i] == '.' {
		i++
		if i >= len(data) || !isDigit(data[i]) {
			return i, false
		}
		for i < len(data) && isDigit(data[i]) {
			i++
		}
	}
	if i < len(data) && (data[i] == 'e' || data[i] == 'E') {
		i++
		if i < len(data) && (data[i] == '+' || data[i] == '-') {
			i++
		}
		if i >= len(data) || !isDigit(data[i]) {
			return i, false
		}
		for i < len(data) && isDigit(data[i]) {
			i++
		}
	}
	return i, true
}

// topMember is the value of the member named key of body's top-level
// object, as decoding body into a map[string]json.RawMessage has it: the
// last of that name, the name read with its escapes. ok is false when
// body isn't a valid JSON object, found false when it has no such member.
// A long body is checked and split once (longBody), so a rewrite asking
// whether it has anything to do costs no walk over the conversation.
func topMember(body []byte, key string) (val []byte, found, ok bool) {
	var members []memberSpan
	if len(body) >= validMemoMin {
		var valid bool
		if valid, members = longBody(body); !valid {
			return nil, false, false
		}
	} else if !jsonCheck(body) {
		return nil, false, false
	}
	raw := trimJSON(body)
	if raw[0] != '{' {
		return nil, false, false
	}
	eachMemberIn(raw, members, func(k, v []byte) bool {
		if keyIs(k, key) {
			val, found = v, true
		}
		return true
	})
	return val, found, true
}

// topGet is gjson.GetBytes(body, key) for key a plain top-level name (no
// path syntax): the first member of that name, its Index into body. A long
// body's members are found once (longBody) and kept, where gjson walked
// the whole conversation again for each of the dozen fields a request is
// asked of on its way (model, thinking, temperature, tools…), and every
// byte of it for a field it doesn't have. A short body, or one that isn't
// a valid object, is gjson's.
func topGet(body []byte, key string) gjson.Result {
	at, v, long := topRaw(body, key)
	if !long {
		return gjson.GetBytes(body, key)
	}
	if v == nil {
		return gjson.Result{}
	}
	r := gjson.Parse(string(v))
	r.Index = at
	return r
}

// topView is topGet read in place: the result's strings are body's own
// bytes, so it is only for a reader that copies whatever it keeps and
// returns before body can change. topGet copies the member whole, the
// messages of a relayed agent turn (precis1onz on X: a 512 MiB container
// went over with a few 10 MB turns at once).
func topView(body []byte, key string) gjson.Result {
	at, v, long := topRaw(body, key)
	if !long {
		return gjson.GetBytes(body, key)
	}
	if v == nil {
		return gjson.Result{}
	}
	r := gjson.Parse(bytesStr(v))
	r.Index = at
	return r
}

// topRaw is topGet's value as body's own bytes, nothing copied, and where
// it starts; long is false when body is short or not a valid object, and
// so not looked into.
func topRaw(body []byte, key string) (at int, val []byte, long bool) {
	if len(body) < validMemoMin {
		return 0, nil, false
	}
	valid, members := longBody(body)
	if !valid || members == nil {
		return 0, nil, false
	}
	lead := skipJSONSpace(body, 0)
	raw := body[lead:]
	for _, m := range members {
		if keyIs(raw[m.k0:m.k1], key) {
			return lead + m.v0, raw[m.v0:m.v1:m.v1], true
		}
	}
	return 0, nil, true
}

// withoutTopMember is body without its top-level members named key (every
// one, as a body may name a key twice), every other byte as it came, the
// comma and spaces of a member taken out going with it. A body that isn't a
// valid JSON object, or has no such member, is returned as it is: a body
// that can't be read is not rewritten.
func withoutTopMember(body []byte, key string) []byte {
	var members []memberSpan
	if len(body) >= validMemoMin {
		var valid bool
		if valid, members = longBody(body); !valid {
			return body
		}
	} else if !jsonCheck(body) {
		return body
	}
	start := skipJSONSpace(body, 0)
	raw := trimJSON(body)
	if raw[0] != '{' {
		return body
	}
	if members == nil {
		eachMemberAt(raw, func(k0, k1, v0, v1 int) bool {
			members = append(members, memberSpan{k0, k1, v0, v1})
			return true
		})
	}
	cuts := memberCuts(raw, members, func(k, _ []byte) bool { return keyIs(k, key) })
	if len(cuts) == 0 {
		return body
	}
	out := make([]byte, 0, len(body))
	out = append(out, body[:start]...)
	last := 0
	for _, c := range cuts {
		out = append(out, raw[last:c[0]]...)
		last = c[1]
	}
	out = append(out, raw[last:]...)
	return append(out, body[start+len(raw):]...)
}

// memberCuts are the stretches of raw, a valid JSON object of members, to
// leave out for the members drop picks to be gone, the comma and spaces of
// each with it: a run of them is cut from its first key to the next
// member's key, or, when it ends the object, from the end of the member
// before it (its comma with it) to the end of its last value.
func memberCuts(raw []byte, members []memberSpan, drop func(key, val []byte) bool) [][2]int {
	picked := func(m memberSpan) bool { return drop(raw[m.k0:m.k1], raw[m.v0:m.v1:m.v1]) }
	var cuts [][2]int
	for i := 0; i < len(members); {
		if !picked(members[i]) {
			i++
			continue
		}
		j := i + 1
		for j < len(members) && picked(members[j]) {
			j++
		}
		switch {
		case j < len(members):
			cuts = append(cuts, [2]int{members[i].k0, members[j].k0})
		case i > 0:
			cuts = append(cuts, [2]int{members[i-1].v1, members[j-1].v1})
		default:
			cuts = append(cuts, [2]int{1, len(raw) - 1})
		}
		i = j
	}
	return cuts
}

// withoutMembers is obj, a valid JSON object, without the members drop
// picks, every other byte as it came; obj itself, and false, when it picks
// none.
func withoutMembers(obj []byte, drop func(key, val []byte) bool) ([]byte, bool) {
	var room [8]memberSpan
	members := room[:0]
	eachMemberAt(obj, func(k0, k1, v0, v1 int) bool {
		members = append(members, memberSpan{k0, k1, v0, v1})
		return true
	})
	cuts := memberCuts(obj, members, drop)
	if len(cuts) == 0 {
		return obj, false
	}
	out := make([]byte, 0, len(obj))
	at := 0
	for _, c := range cuts {
		out = append(out, obj[at:c[0]]...)
		at = c[1]
	}
	return append(out, obj[at:]...), true
}

// rewriteMember is obj, a valid JSON object, with the value of its member
// key given by f, every other byte as it came; obj itself, and false, when
// it has no such member or f leaves it as it is.
func rewriteMember(obj []byte, key string, f func(old []byte) ([]byte, bool)) ([]byte, bool) {
	old, ok := memberOf(obj, key)
	if !ok {
		return obj, false
	}
	at, ok := offsetIn(obj, old)
	if !ok {
		return obj, false
	}
	val, ok := f(old)
	if !ok {
		return obj, false
	}
	return slices.Concat(obj[:at], val, obj[at+len(old):]), true
}

// rewriteElements is arr, valid JSON, with each element as f gives it,
// every byte between them as it came; arr itself, and false, when f leaves
// them all as they are or arr isn't an array.
func rewriteElements(arr []byte, f func(el []byte) ([]byte, bool)) ([]byte, bool) {
	var out []byte
	last := 0
	eachElement(arr, func(el []byte) bool {
		at, ok := offsetIn(arr, el)
		if !ok {
			return true
		}
		val, ok := f(el)
		if !ok {
			return true
		}
		if out == nil {
			out = make([]byte, 0, len(arr))
		}
		out = append(append(out, arr[last:at]...), val...)
		last = at + len(el)
		return true
	})
	if out == nil {
		return arr, false
	}
	return append(out, arr[last:]...), true
}

// rewriteTopMember is body with the value of its top-level member key
// given by f, from the value body has (the last one when body names key twice,
// as a decoder reads it), every other byte as it came: a request with a
// 400 KB conversation isn't decoded and written again whole for one small
// member. A body that isn't a valid JSON object, has no such member, or
// one f leaves as it is (false), is returned as it is.
func rewriteTopMember(body []byte, key string, f func(old []byte) ([]byte, bool)) []byte {
	var members []memberSpan
	if len(body) >= validMemoMin {
		var valid bool
		if valid, members = longBody(body); !valid {
			return body
		}
	} else if !jsonCheck(body) {
		return body
	}
	start := skipJSONSpace(body, 0)
	raw := trimJSON(body)
	if raw[0] != '{' {
		return body
	}
	if members == nil {
		eachMemberAt(raw, func(k0, k1, v0, v1 int) bool {
			members = append(members, memberSpan{k0, k1, v0, v1})
			return true
		})
	}
	last := -1
	for i, m := range members {
		if keyIs(raw[m.k0:m.k1], key) {
			last = i
		}
	}
	if last < 0 {
		return body
	}
	val, ok := f(raw[members[last].v0:members[last].v1:members[last].v1])
	if !ok {
		return body
	}
	out := make([]byte, 0, len(body)+len(val))
	out = append(out, body[:start]...)
	at := 0
	for _, m := range members {
		if keyIs(raw[m.k0:m.k1], key) {
			out = append(append(out, raw[at:m.v0]...), val...)
			at = m.v1
		}
	}
	out = append(out, raw[at:]...)
	return append(out, body[start+len(raw):]...)
}

// memberOf is topMember of obj, a valid JSON object.
func memberOf(obj []byte, key string) (val []byte, found bool) {
	eachMember(obj, func(k, v []byte) bool {
		if keyIs(k, key) {
			val, found = v, true
		}
		return true
	})
	return val, found
}

// keyIs reports whether quoted, a valid JSON string, is key.
func keyIs(quoted []byte, key string) bool {
	if len(quoted) == len(key)+2 && string(quoted[1:len(quoted)-1]) == key {
		return true
	}
	if bytes.IndexByte(quoted, '\\') < 0 {
		return false
	}
	s, _ := unquoteJSON(quoted)
	return s == key
}

// stringBytes is the string raw, a valid JSON value, holds, as encoding/json
// decodes it; false for any other kind of value. A plain ASCII string is
// raw's own bytes, nothing copied.
func stringBytes(raw []byte) ([]byte, bool) {
	if len(raw) == 0 || raw[0] != '"' {
		return nil, false
	}
	if s := raw[1 : len(raw)-1]; plainASCII(s) {
		return s, true
	}
	s, ok := unquoteJSON(raw)
	return []byte(s), ok
}

// plainASCII reports whether s, a JSON string's insides, is printable ASCII
// with no escape: what it decodes to is s itself.
func plainASCII(s []byte) bool {
	i := 0
	for i+8 <= len(s) {
		if stopsPlainASCII(binary.LittleEndian.Uint64(s[i:])) {
			return false
		}
		i += 8
	}
	for ; i < len(s); i++ {
		if s[i] == '\\' || s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// factStringView decodes a valid JSON string literal without copying plain
// ASCII bytes. The returned string aliases raw and must not outlive raw.
func factStringView(raw []byte) (string, bool) {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return "", false
	}
	if s := raw[1 : len(raw)-1]; plainASCII(s) {
		return unsafe.String(unsafe.SliceData(s), len(s)), true
	}
	if len(raw) >= heldStringMin {
		return heldUnquote(raw)
	}
	return unquoteJSON(raw)
}

// heldStringMin is the shortest escaped string factStringView decodes once
// for a held body.
const heldStringMin = 1 << 10

// heldUnquote decodes raw, a string of a held body, once for the body: a
// request's facts and its prompt each read the conversation's texts, and
// each decoded every escaped one (in a Claude Code request, most of its
// texts, ~90 KB a read of a 424 KB request). The decoded string lives as
// long as the hold, the request; a body the hold has ended, or one never
// held, is decoded each time.
func heldUnquote(raw []byte) (string, bool) {
	key, _ := heldBodyOf(raw)
	if key == nil {
		return unquoteJSON(raw)
	}
	at := unsafe.SliceData(raw)
	heldBodies.Lock()
	h, ok := heldBodies.unq[key][at]
	heldBodies.Unlock()
	if ok && h.n == len(raw) {
		return h.s, true
	}
	s, ok := unquoteJSON(raw)
	if !ok {
		return s, false
	}
	heldBodies.Lock()
	defer heldBodies.Unlock()
	// the body may have been let go while raw was decoded: an entry
	// kept after its release would keep the body too
	if l := heldBodies.list.Load(); l != nil && slices.ContainsFunc(*l, func(b []byte) bool { return unsafe.SliceData(b) == key }) {
		if heldBodies.unq == nil {
			heldBodies.unq = map[*byte]map[*byte]heldString{}
		}
		m := heldBodies.unq[key]
		if m == nil {
			m = map[*byte]heldString{}
			heldBodies.unq[key] = m
		}
		m[at] = heldString{len(raw), s}
	}
	return s, true
}

// jsonDataNonEmpty reports whether raw, a valid JSON value, is a string whose
// decoded payload is non-empty (and for a data: URL, has non-empty bytes after
// the first comma), without copying large base64 strings.
func jsonDataNonEmpty(raw []byte) bool {
	if len(raw) <= 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return false
	}
	s := raw[1 : len(raw)-1]
	if hasPrefix(s, "data:") {
		if at := bytes.IndexByte(s[5:], ','); at >= 0 {
			return 5+at+1 < len(s)
		}
		if bytes.IndexByte(s, '\\') < 0 {
			return false
		}
		u, ok := unquoteJSON(raw)
		if !ok {
			return false
		}
		_, data, found := strings.Cut(strings.TrimPrefix(u, "data:"), ",")
		return found && data != ""
	}
	if (s[0] == 'd' || s[0] == '\\') && bytes.IndexByte(s[:min(len(s), 30)], '\\') >= 0 {
		u, ok := unquoteJSON(raw)
		if !ok || u == "" {
			return false
		}
		if strings.HasPrefix(u, "data:") {
			_, data, found := strings.Cut(strings.TrimPrefix(u, "data:"), ",")
			return found && data != ""
		}
		return true
	}
	return true
}

func jsonStringNonEmpty(raw []byte) bool {
	return len(raw) > 2 && raw[0] == '"' && raw[len(raw)-1] == '"'
}

// isFoldOnlyKey reports whether a valid JSON key string matches name
// case-insensitively (for falling back when callers send non-canonical casing).
func isFoldOnlyKey(quoted []byte, name string) bool {
	if len(quoted) == len(name)+2 && bytes.IndexByte(quoted, '\\') < 0 {
		s := string(quoted[1 : len(quoted)-1])
		return s != name && strings.EqualFold(s, name)
	}
	if bytes.IndexByte(quoted, '\\') >= 0 {
		s, ok := unquoteJSON(quoted)
		return ok && s != name && strings.EqualFold(s, name)
	}
	return false
}

// hasPrefix is strings.HasPrefix of b, nothing copied.
func hasPrefix(b []byte, prefix string) bool {
	return len(b) >= len(prefix) && string(b[:len(prefix)]) == prefix
}

// safeID is safeIDChars.Match of id, nothing allocated.
func safeID(id []byte) bool {
	for _, c := range id {
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return len(id) > 0
}

// inputItems calls f with each item of a Responses body's input, as
// decoding the body into a map[string]json.RawMessage and its input into
// a []json.RawMessage has them, until f returns false. ok is false when
// the body isn't a valid object or its input isn't an array (nor null,
// which has no items).
func inputItems(body []byte, f func(item []byte) bool) (ok bool) {
	in, found, ok := topMember(body, "input")
	if !ok {
		return false
	}
	if !found || string(in) == "null" {
		return true
	}
	if in[0] != '[' {
		return false
	}
	eachElement(in, f)
	return true
}

// anyInputItem reports whether any of a Responses body's input items
// (inputItems) is one f is looking for: whether a rewrite of them has
// anything to do, told without decoding the conversation. Most turns it
// hasn't, and each rewrite decoded all of it and the decoding was most
// of the CPU of a long Codex session's turn (#1532, #2354).
func anyInputItem(body []byte, f func(item []byte) bool) (found bool) {
	inputItems(body, func(it []byte) bool {
		found = f(it)
		return !found
	})
	return found
}

// memberOrNil is memberOf of it when it is an object, as decoding it into
// a map[string]json.RawMessage reads it, and nil for any other value.
func memberOrNil(it []byte, key string) []byte {
	if len(it) == 0 || it[0] != '{' {
		return nil
	}
	v, _ := memberOf(it, key)
	return v
}

// gjsonList is the items of the list a gjson reader of body finds at its
// top-level member key, read in place: the first member of that name, as
// gjson takes it. ok is false where such a reader isn't told apart from
// gjson's by these helpers alone: body not a valid JSON object, the name
// given twice (a decode takes the last, gjson the first), or a value that
// isn't a list or null, which gjson's Array reads as a list of itself. A
// caller then asks gjson itself.
func gjsonList(body []byte, key string, f func(item []byte) bool) (ok bool) {
	var members []memberSpan
	if len(body) >= validMemoMin {
		var valid bool
		if valid, members = longBody(body); !valid {
			return false
		}
	} else if !jsonCheck(body) {
		return false
	}
	raw := trimJSON(body)
	if raw[0] != '{' {
		return false
	}
	var val []byte
	n := 0
	eachMemberIn(raw, members, func(k, v []byte) bool {
		if keyIs(k, key) {
			val, n = v, n+1
		}
		return n < 2
	})
	switch {
	case n == 0 || n == 1 && string(val) == "null":
		return true
	case n > 1 || val[0] != '[':
		return false
	}
	eachElement(val, f)
	return true
}

// gjsonMember is the first member named key of it, a valid JSON value,
// as gjson's Get reads it; nil when it is not an object or has none.
func gjsonMember(it []byte, key string) (val []byte) {
	if len(it) == 0 || it[0] != '{' {
		return nil
	}
	eachMember(it, func(k, v []byte) bool {
		if keyIs(k, key) {
			val = v
			return false
		}
		return true
	})
	return val
}

// gjsonStr is gjson's Result.Str of raw, a valid JSON value: a string's
// insides as they are when it has no escape, gjson's reading of them when
// it has, and "" for any other kind of value. Nothing is copied for a
// plain string: it points into raw.
func gjsonStr(raw []byte) string {
	if len(raw) < 2 || raw[0] != '"' {
		return ""
	}
	if in := raw[1 : len(raw)-1]; bytes.IndexByte(in, '\\') < 0 {
		return unsafe.String(unsafe.SliceData(in), len(in))
	}
	return gjson.ParseBytes(raw).Str
}

// gjsonString is gjson's Result.String() of raw, a valid JSON value or
// nil for none: a string's gjsonStr, a number's or a list's or an
// object's own text, "true" or "false", and "" for null and none.
func gjsonString(raw []byte) string {
	if len(raw) > 0 && raw[0] == '"' {
		return gjsonStr(raw)
	}
	return gjson.ParseBytes(raw).String()
}

// marshalRaw is json.Marshal of v, or marshalPlain's encoding with
// escapeHTML false, for a map[string]json.RawMessage or a
// []json.RawMessage: a request body split at its members or its items
// and put back together. encoding/json writes each raw value through its
// scanner, a call a byte, so a Codex conversation of 5 MB with one item
// changed cost tens of milliseconds to write back, on every turn and by
// each rewrite (#1532). Here each value is checked by jsonCheck and
// copied, its strings whole; the bytes are encoding/json's. ok is false
// for any other type, and for a value encoding/json would refuse, which
// the caller then gives encoding/json to say so.
func marshalRaw(v any, escapeHTML bool) (_ []byte, ok bool) {
	switch v := v.(type) {
	case map[string]json.RawMessage:
		if v == nil {
			return []byte("null"), true
		}
		return appendRawObject(make([]byte, 0, rawObjectSize(v)), v, escapeHTML)
	case []json.RawMessage:
		if v == nil {
			return []byte("null"), true
		}
		n := 2
		for _, raw := range v {
			n += len(raw) + 1
		}
		dst := make([]byte, 0, n)
		dst = append(dst, '[')
		for i, raw := range v {
			if i > 0 {
				dst = append(dst, ',')
			}
			if dst, ok = appendRawJSON(dst, raw, escapeHTML); !ok {
				return nil, false
			}
		}
		return append(dst, ']'), true
	case []map[string]json.RawMessage:
		// a message's tool calls, each edited: encoding/json's way with
		// them was its encoder's, each value compacted through a buffer
		if v == nil {
			return []byte("null"), true
		}
		n := 2
		for _, m := range v {
			n += rawObjectSize(m) + 1
		}
		dst := make([]byte, 0, n)
		dst = append(dst, '[')
		for i, m := range v {
			if i > 0 {
				dst = append(dst, ',')
			}
			if m == nil {
				dst = append(dst, "null"...)
			} else if dst, ok = appendRawObject(dst, m, escapeHTML); !ok {
				return nil, false
			}
		}
		return append(dst, ']'), true
	}
	return nil, false
}

// rawObjectSize is about what appendRawObject writes of v.
func rawObjectSize(v map[string]json.RawMessage) int {
	n := 2
	for k, raw := range v {
		n += len(k) + len(raw) + 4
	}
	return n
}

// appendRawObject is v, a map of raw values, written as encoding/json
// writes it: its keys sorted, each value compacted.
func appendRawObject(dst []byte, v map[string]json.RawMessage, escapeHTML bool) (_ []byte, ok bool) {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	dst = append(dst, '{')
	for i, k := range keys {
		if i > 0 {
			dst = append(dst, ',')
		}
		if dst, ok = appendJSONKey(dst, k, escapeHTML); !ok {
			return nil, false
		}
		dst = append(dst, ':')
		if dst, ok = appendRawJSON(dst, v[k], escapeHTML); !ok {
			return nil, false
		}
	}
	return append(dst, '}'), true
}

// appendJSONKey is key quoted as encoding/json quotes a string: as it is
// when it is printable ASCII with nothing in it to escape, and otherwise
// by encoding/json itself.
func appendJSONKey(dst []byte, key string, escapeHTML bool) ([]byte, bool) {
	for i := 0; i < len(key); i++ {
		if c := key[i]; c < 0x20 || c >= 0x7f || c == '"' || c == '\\' || escapeHTML && (c == '<' || c == '>' || c == '&') {
			var b bytes.Buffer
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(escapeHTML)
			if enc.Encode(key) != nil {
				return dst, false
			}
			return append(dst, bytes.TrimRight(b.Bytes(), "\n")...), true
		}
	}
	dst = append(dst, '"')
	dst = append(dst, key...)
	return append(dst, '"'), true
}

// appendRawJSON is what encoding/json writes of raw as a json.RawMessage:
// null for nil, and otherwise raw compacted (appendCompactJSON); false
// when raw isn't valid JSON.
func appendRawJSON(dst []byte, raw json.RawMessage, escapeHTML bool) ([]byte, bool) {
	if raw == nil {
		return append(dst, "null"...), true
	}
	if !jsonCheck(raw) {
		return dst, false
	}
	return appendCompactJSON(dst, raw, escapeHTML), true
}

// rawPlainEscapesLineSeps is whether this Go toolchain's encoding/json
// escapes U+2028 and U+2029 inside json.RawMessage even after
// SetEscapeHTML(false): false in Go <=1.26's v1 compact, true in Go 1.27
// (and GOEXPERIMENT=jsonv2), where SetEscapeHTML(false) clears only
// EscapeForHTML and keeps EscapeForJS (#10817).
var rawPlainEscapesLineSeps = func() bool {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	return enc.Encode(json.RawMessage("\"\u2028\"")) == nil && bytes.Contains(b.Bytes(), []byte(`\u2028`))
}()

// appendCompactJSON is encoding/json's appendCompact of src, a valid JSON
// value: without the space between its tokens, with <, >, & and U+2028,
// U+2029 escaped when escapeHTML, and with U+2028, U+2029 escaped when
// !escapeHTML if encoding/json does so (rawPlainEscapesLineSeps). Those are
// only ever in a string, where a valid value's space is too, so strings are
// copied whole, or looked through for those alone.
func appendCompactJSON(dst, src []byte, escapeHTML bool) []byte {
	start := 0
	for i := 0; i < len(src); {
		switch c := src[i]; {
		case c == '"':
			j := skipJSONString(src, i)
			if escapeHTML {
				dst = append(dst, src[start:i]...)
				dst = appendHTMLEscaped(dst, src[i:j])
				start = j
			} else if rawPlainEscapesLineSeps && bytes.IndexByte(src[i:j], 0xE2) >= 0 {
				dst = append(dst, src[start:i]...)
				dst = appendLineSepEscaped(dst, src[i:j])
				start = j
			}
			i = j
		case isJSONSpace(c):
			dst = append(dst, src[start:i]...)
			i++
			start = i
		default:
			i++
		}
	}
	return append(dst, src[start:]...)
}

// appendHTMLEscaped is s with <, >, & and U+2028, U+2029 as \u escapes.
func appendHTMLEscaped(dst, s []byte) []byte {
	const hex = "0123456789abcdef"
	start := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '<' || c == '>' || c == '&':
			dst = append(dst, s[start:i]...)
			dst = append(dst, '\\', 'u', '0', '0', hex[c>>4], hex[c&0xF])
			start = i + 1
		case c == 0xE2 && i+2 < len(s) && s[i+1] == 0x80 && s[i+2]&^1 == 0xA8:
			dst = append(dst, s[start:i]...)
			dst = append(dst, '\\', 'u', '2', '0', '2', hex[s[i+2]&0xF])
			start = i + 3
			i += 2
		}
	}
	return append(dst, s[start:]...)
}

// appendLineSepEscaped is s with U+2028 and U+2029 as \u escapes while
// leaving <, > and & literal (matching Go 1.27 / jsonv2 SetEscapeHTML(false)).
func appendLineSepEscaped(dst, s []byte) []byte {
	const hex = "0123456789abcdef"
	start := 0
	for i := 0; i+2 < len(s); i++ {
		if s[i] == 0xE2 && s[i+1] == 0x80 && s[i+2]&^1 == 0xA8 {
			dst = append(dst, s[start:i]...)
			dst = append(dst, '\\', 'u', '2', '0', '2', hex[s[i+2]&0xF])
			start = i + 3
			i += 2
		}
	}
	return append(dst, s[start:]...)
}

// getIn is gjson.GetBytes read in place: what it finds points into body
// rather than into a copy. GetBytes copies the value it finds, and for a
// conversation's list that is the conversation, 45 MiB of a Codex turn
// for one look at its items (#4004). A string kept from the result keeps
// all of body: clone one that outlives the request, and never change body
// while one is held.
func plainGJSONSeg(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		switch s[i] {
		case '.', '#', '|', '@', '*', '?', '\\', '[', '{', ',', '!', '~', ':', '(', ')':
			return false
		}
	}
	return true
}

func getIn(body []byte, path string) gjson.Result {
	if len(body) >= validMemoMin && path != "" {
		top, rest, hasDot := strings.Cut(path, ".")
		if plainGJSONSeg(top) && (!hasDot || rest != "") && strings.IndexAny(rest, "|@#") < 0 {
			if valid, members := longBody(body); valid && members != nil {
				lead := skipJSONSpace(body, 0)
				raw := trimJSON(body)
				for _, m := range members {
					k := raw[m.k0:m.k1]
					if bytes.IndexByte(k, '\\') >= 0 {
						return gjson.Get(unsafe.String(unsafe.SliceData(body), len(body)), path)
					}
					if len(k) == len(top)+2 && string(k[1:len(k)-1]) == top {
						val := raw[m.v0:m.v1]
						valStr := unsafe.String(unsafe.SliceData(val), len(val))
						if !hasDot {
							res := gjson.Parse(valStr)
							res.Index = lead + m.v0
							return res
						}
						res := gjson.Get(valStr, rest)
						if res.Index > 0 {
							res.Index += lead + m.v0
						}
						return res
					}
				}
				return gjson.Result{}
			}
		}
	}
	return gjson.Get(unsafe.String(unsafe.SliceData(body), len(body)), path)
}

// marshalBody is json.Marshal of a request body being built, byte for
// byte, its lists (the messages, the input items) written an item at a
// time into a buffer of the size they come to. json.Marshal writes the
// whole body into one buffer that doubles as it fills, then copies it
// out: a 45 MB Codex conversation built for Chat took the heap from 45 to
// 316 MiB, the buffers it outgrew being garbage until the next GC (#4004,
// jihuayu's profile on a 2 GiB server). Here no buffer outgrows the
// largest item. A value json.Marshal refuses gets json.Marshal's answer.
//
// spent names the list the builder made for this body alone (its
// messages, its input items): each of its items is let go once written,
// so the built conversation, strings joined from the request's parts
// among it, is garbage while the body fills instead of held beside it to
// the end (#4004). A value json.Marshal refuses is refused still, before
// anything is spent.
//
// Every item is measured first, written to no buffer, and written once
// the body is made: kept until then, the items were a copy of the
// conversation beside the body. Only what jsonSize cannot measure (a key
// json.Marshal writes another way) is written by json.Marshal and kept.
func marshalBody(out map[string]any, spent string) ([]byte, error) {
	keys := make([]string, 0, len(out))
	for k := range out {
		// a key json.Marshal writes another way, before anything is spent
		if _, ok := appendJSONKey(nil, k, true); !ok {
			return json.Marshal(out)
		}
		keys = append(keys, k)
	}
	slices.Sort(keys)
	type place struct{ key, item int }
	var kept map[place][]byte
	n := 2
	measure := func(at place, v any) bool {
		m, ok := jsonSize(v)
		if !ok {
			b, err := json.Marshal(v)
			if err != nil {
				return false
			}
			if kept == nil {
				kept = map[place][]byte{}
			}
			kept[at] = b
			m = len(b)
		}
		n += m
		return true
	}
	for i, k := range keys {
		n += len(k) + 4
		if !isSplitList(out[k]) {
			if !measure(place{i, 0}, out[k]) {
				return json.Marshal(out)
			}
			continue
		}
		list := reflect.ValueOf(out[k])
		n += list.Len() + 1
		for j := range list.Len() {
			// by its address, as json.Marshal reaches a slice's items: a
			// MarshalJSON on the pointer is called
			if !measure(place{i, j}, list.Index(j).Addr().Interface()) {
				return json.Marshal(out)
			}
		}
	}
	dst := make([]byte, 0, n)
	write := func(at place, v any) (err error) {
		if b, ok := kept[at]; ok {
			dst = append(dst, b...)
			return nil
		}
		dst, err = appendJSONValue(dst, v)
		return err
	}
	dst = append(dst, '{')
	for i, k := range keys {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst, _ = appendJSONKey(dst, k, true)
		dst = append(dst, ':')
		if !isSplitList(out[k]) {
			if err := write(place{i, 0}, out[k]); err != nil {
				return nil, err
			}
			continue
		}
		dst = append(dst, '[')
		list := reflect.ValueOf(out[k])
		for j := range list.Len() {
			if j > 0 {
				dst = append(dst, ',')
			}
			if err := write(place{i, j}, list.Index(j).Addr().Interface()); err != nil {
				return nil, err
			}
			if k == spent {
				at := list.Index(j)
				if at.Kind() != reflect.Interface {
					at = at.Addr()
				}
				if it, ok := at.Interface().(bodyItem); ok {
					it.spend()
				}
				list.Index(j).SetZero()
			}
		}
		dst = append(dst, ']')
	}
	return append(dst, '}'), nil
}

// isSplitList says whether marshalBody writes v an item at a time: a
// slice of two or more that isn't bytes and doesn't write itself.
func isSplitList(v any) bool {
	if _, ok := v.(json.Marshaler); ok {
		return false
	}
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() != reflect.Uint8 && rv.Len() > 1
}

// jsonSize is how long json.Marshal(v) is; false when it fails, or when a
// key in v is one json.Marshal writes another way. The maps, lists,
// strings, bools and ints a body is built of are measured here, and
// written by appendJSONValue, as encoding/json writes them; any other
// value is json.Marshal's own.
func jsonSize(v any) (int, bool) {
	switch v := v.(type) {
	case nil:
		return 4, true
	case string:
		return jsonStringSize(v), true
	case bool:
		if v {
			return 4, true
		}
		return 5, true
	case int:
		var b [20]byte
		return len(strconv.AppendInt(b[:0], int64(v), 10)), true
	case int64:
		var b [20]byte
		return len(strconv.AppendInt(b[:0], v, 10)), true
	case *any:
		// a []any's item, by its address
		if v == nil {
			return 4, true
		}
		return jsonSize(*v)
	case *map[string]any:
		if v == nil {
			return 4, true
		}
		return jsonSize(*v)
	case map[string]any:
		if v == nil {
			return 4, true
		}
		n := 2 + max(len(v)-1, 0)
		for k, x := range v {
			if !plainJSONKey(k) {
				return 0, false
			}
			m, ok := jsonSize(x)
			if !ok {
				return 0, false
			}
			n += len(k) + 3 + m
		}
		return n, true
	case *[]map[string]any:
		if v == nil {
			return 4, true
		}
		return jsonSize(*v)
	case []map[string]any:
		if v == nil {
			return 4, true
		}
		n := 2 + max(len(v)-1, 0)
		for _, x := range v {
			m, ok := jsonSize(x)
			if !ok {
				return 0, false
			}
			n += m
		}
		return n, true
	case *[]any:
		if v == nil {
			return 4, true
		}
		return jsonSize(*v)
	case []any:
		if v == nil {
			return 4, true
		}
		n := 2 + max(len(v)-1, 0)
		for _, x := range v {
			m, ok := jsonSize(x)
			if !ok {
				return 0, false
			}
			n += m
		}
		return n, true
	case bodyItem:
		return v.size()
	case *joinedText:
		return v.size(), true
	}
	b, err := json.Marshal(v)
	return len(b), err == nil
}

// appendJSONValue appends json.Marshal(v) to dst (jsonSize's values).
func appendJSONValue(dst []byte, v any) ([]byte, error) {
	switch v := v.(type) {
	case nil:
		return append(dst, "null"...), nil
	case string:
		return appendJSONString(dst, v), nil
	case bool:
		return strconv.AppendBool(dst, v), nil
	case int:
		return strconv.AppendInt(dst, int64(v), 10), nil
	case int64:
		return strconv.AppendInt(dst, v, 10), nil
	case *any:
		if v == nil {
			return append(dst, "null"...), nil
		}
		return appendJSONValue(dst, *v)
	case *map[string]any:
		if v == nil {
			return append(dst, "null"...), nil
		}
		return appendJSONValue(dst, *v)
	case map[string]any:
		if v == nil {
			return append(dst, "null"...), nil
		}
		keys := make([]string, 0, len(v))
		for k := range v {
			if !plainJSONKey(k) {
				return appendMarshalled(dst, v)
			}
			keys = append(keys, k)
		}
		slices.Sort(keys)
		dst = append(dst, '{')
		for i, k := range keys {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = append(dst, '"')
			dst = append(dst, k...)
			dst = append(dst, '"', ':')
			var err error
			if dst, err = appendJSONValue(dst, v[k]); err != nil {
				return dst, err
			}
		}
		return append(dst, '}'), nil
	case *[]map[string]any:
		if v == nil {
			return append(dst, "null"...), nil
		}
		return appendJSONValue(dst, *v)
	case []map[string]any:
		if v == nil {
			return append(dst, "null"...), nil
		}
		dst = append(dst, '[')
		for i, x := range v {
			if i > 0 {
				dst = append(dst, ',')
			}
			var err error
			if dst, err = appendJSONValue(dst, x); err != nil {
				return dst, err
			}
		}
		return append(dst, ']'), nil
	case *[]any:
		if v == nil {
			return append(dst, "null"...), nil
		}
		return appendJSONValue(dst, *v)
	case []any:
		if v == nil {
			return append(dst, "null"...), nil
		}
		dst = append(dst, '[')
		for i, x := range v {
			if i > 0 {
				dst = append(dst, ',')
			}
			var err error
			if dst, err = appendJSONValue(dst, x); err != nil {
				return dst, err
			}
		}
		return append(dst, ']'), nil
	case bodyItem:
		return v.appendTo(dst)
	case *joinedText:
		return v.appendTo(dst), nil
	}
	return appendMarshalled(dst, v)
}

func appendMarshalled(dst []byte, v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return dst, err
	}
	return append(dst, b...), nil
}

// plainJSONKey is a key json.Marshal writes as it is, between quotes.
func plainJSONKey(k string) bool {
	for i := 0; i < len(k); i++ {
		if c := k[i]; c < 0x20 || c >= 0x7f || c == '"' || c == '\\' || c == '<' || c == '>' || c == '&' {
			return false
		}
	}
	return true
}

// htmlPlainTo is the first byte of s at i or after that json.Marshal
// doesn't write as it is or that isn't ASCII, len(s) when there is none.
// It reads eight bytes at a time: a chat is long runs of plain text.
func htmlPlainTo(s string, i int) int {
	const ones, highs = 0x0101010101010101, 0x8080808080808080
	b := unsafe.Slice(unsafe.StringData(s), len(s))
	for ; i+8 <= len(b); i += 8 {
		w := binary.LittleEndian.Uint64(b[i:])
		quote := w&^(ones*0x04) ^ ones*'"' // zero where w has a " or a &
		angle := w&^(ones*0x02) ^ ones*'<' // or a < or a >
		slash := w ^ ones*'\\'
		// a byte's high bit is set where it is no plain one. A borrow can
		// set it on a plain byte above one that isn't, never below: the
		// lowest is right
		m := (w | (w-ones*' ')&^w | (quote-ones)&^quote | (angle-ones)&^angle | (slash-ones)&^slash) & highs
		if m != 0 {
			return i + bits.TrailingZeros64(m)/8
		}
	}
	for ; i < len(b); i++ {
		if c := b[i]; c < ' ' || c == '"' || c == '&' || c == '<' || c == '>' || c == '\\' || c >= utf8.RuneSelf {
			break
		}
	}
	return i
}

// jsonStringSize is how long json.Marshal(s) is.
func jsonStringSize(s string) int {
	n := 2 + len(s)
	for i := htmlPlainTo(s, 0); i < len(s); i = htmlPlainTo(s, i) {
		c := s[i]
		if c < utf8.RuneSelf {
			switch c {
			case '"', '\\', '\b', '\f', '\n', '\r', '\t':
				n++
			default:
				n += 5 // \u00XX
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 || r == '\u2028' || r == '\u2029' {
			n += 6 - size
		}
		i += size
	}
	return n
}

// appendJSONString appends s as encoding/json writes a string, its HTML
// characters escaped: invalid UTF-8 as \ufffd, and U+2028 and U+2029
// escaped.
func appendJSONString(dst []byte, s string) []byte {
	return append(appendJSONText(append(dst, '"'), s), '"')
}

// appendJSONText is appendJSONString without the quotes.
func appendJSONText(dst []byte, s string) []byte {
	const hex = "0123456789abcdef"
	start := 0
	for i := htmlPlainTo(s, 0); i < len(s); i = htmlPlainTo(s, i) {
		c := s[i]
		if c < utf8.RuneSelf {
			dst = append(dst, s[start:i]...)
			switch c {
			case '"', '\\':
				dst = append(dst, '\\', c)
			case '\b':
				dst = append(dst, '\\', 'b')
			case '\f':
				dst = append(dst, '\\', 'f')
			case '\n':
				dst = append(dst, '\\', 'n')
			case '\r':
				dst = append(dst, '\\', 'r')
			case '\t':
				dst = append(dst, '\\', 't')
			default:
				dst = append(dst, '\\', 'u', '0', '0', hex[c>>4], hex[c&0xF])
			}
			i++
			start = i
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			dst = append(dst, s[start:i]...)
			dst = append(dst, `\ufffd`...)
			i += size
			start = i
			continue
		}
		if r == '\u2028' || r == '\u2029' {
			dst = append(dst, s[start:i]...)
			dst = append(dst, '\\', 'u', '2', '0', '2', hex[r&0xF])
			i += size
			start = i
			continue
		}
		i += size
	}
	return append(dst, s[start:]...)
}
