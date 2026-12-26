package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"sync/atomic"
	"unicode/utf8"
	"unsafe"
)

// models.dev's files are read a piece at a time. The provider catalog is
// 7 MB and most of it is what magpie never keeps (descriptions, dates of
// updates, weights), and what it keeps repeats: ~10,800 models have 842
// limits, 169 lists of levels and 69 of modalities between them.
// encoding/json over the whole file held all of it at once and made each
// model its own copy of everything, half a million objects, thrown away and
// made again each time the catalog was let go of for idleness (loadIdle).
//
// The reader here answers as encoding/json does or not at all. Anything it
// isn't sure of (a key in another case, a key given twice, a number that is
// no plain integer where one belongs, bytes that aren't UTF-8) it leaves to
// encoding/json over the whole file, which then says what the file is, or
// that it is none.

// errUnsure is a file jsonPieces leaves to encoding/json.
var errUnsure = errors.New("not read a piece at a time")

// piecesRead and wholeRead count the files read each way, for a test.
var piecesRead, wholeRead atomic.Int64

// jsonPieces reads JSON through a buffer. bad is set, for good, at the
// first thing it isn't sure of.
type jsonPieces struct {
	src  io.Reader
	buf  []byte
	r, w int // buf[r:w] is not read yet
	// from is where the value being kept whole starts, or -1
	from int
	bad  bool
	eof  bool
	key  []byte
}

func (d *jsonPieces) reset(src io.Reader) {
	if d.buf == nil {
		d.buf = make([]byte, 64<<10)
	}
	d.src, d.r, d.w, d.from, d.bad, d.eof = src, 0, 0, -1, false, false
}

// more reads on, keeping what is unread and the value being kept, and says
// whether there was anything.
func (d *jsonPieces) more() bool {
	if d.eof || d.bad {
		return false
	}
	keep := d.r
	if d.from >= 0 {
		keep = d.from
	}
	if keep > 0 {
		copy(d.buf, d.buf[keep:d.w])
		d.r, d.w = d.r-keep, d.w-keep
		if d.from >= 0 {
			d.from = 0
		}
	}
	if d.w == len(d.buf) {
		d.buf = append(d.buf, make([]byte, len(d.buf))...)
	}
	for range 100 {
		n, err := d.src.Read(d.buf[d.w:])
		d.w += n
		if err == io.EOF {
			d.eof = true
		} else if err != nil {
			d.bad = true
			return false
		}
		if n > 0 {
			return true
		}
		if d.eof {
			return false
		}
	}
	d.bad = true
	return false
}

// peek is the next byte that is no space, not read past, or 0.
func (d *jsonPieces) peek() byte {
	for !d.bad {
		for d.r < d.w {
			c := d.buf[d.r]
			if c != ' ' && c != '\n' && c != '\t' && c != '\r' {
				return c
			}
			d.r++
		}
		if !d.more() {
			break
		}
	}
	return 0
}

// take reads c, which must be next.
func (d *jsonPieces) take(c byte) {
	if d.peek() != c || c == 0 {
		d.bad = true
		return
	}
	d.r++
}

// word reads one of true, false and null, whole.
func (d *jsonPieces) word(s string) {
	for i := 0; i < len(s); i++ {
		if d.r == d.w && !d.more() || d.buf[d.r] != s[i] {
			d.bad = true
			return
		}
		d.r++
	}
}

// null reads a null, if that is what is next.
func (d *jsonPieces) null() bool {
	if d.peek() != 'n' {
		return false
	}
	d.word("null")
	return true
}

// object reads an object, or a null, giving each its key: field must read
// the value, and is done with the key once it has read any of it.
func (d *jsonPieces) object(field func(key []byte)) {
	if d.null() {
		return
	}
	d.take('{')
	if d.peek() == '}' {
		d.r++
		return
	}
	for !d.bad {
		d.key = append(d.key[:0], d.text()...)
		d.take(':')
		if d.bad {
			return
		}
		field(d.key)
		switch d.peek() {
		case ',':
			d.r++
		case '}':
			d.r++
			return
		default:
			d.bad = true
		}
	}
}

// text reads a string: what it says, good until the next read.
func (d *jsonPieces) text() []byte {
	d.take('"')
	if d.bad {
		return nil
	}
	d.from = d.r - 1
	plain, ascii := d.quoted()
	b := d.buf[d.from:d.r]
	d.from = -1
	switch {
	case d.bad:
		return nil
	case !plain:
		var s string
		if json.Unmarshal(b, &s) != nil {
			d.bad = true
		}
		return []byte(s)
	case !ascii && !utf8.Valid(b):
		// encoding/json puts U+FFFD for what isn't UTF-8
		d.bad = true
		return nil
	}
	return b[1 : len(b)-1]
}

// quoted reads on to the end of a string whose first quote is read, and
// says whether it has no escapes, and nothing past ASCII.
func (d *jsonPieces) quoted() (plain, ascii bool) {
	plain, ascii = true, true
	for {
		b := d.buf[d.r:d.w]
		for i := 0; i < len(b); i++ {
			c := b[i]
			switch {
			case c == '"':
				d.r += i + 1
				return plain, ascii
			case c == '\\':
				plain = false
				d.r += i + 1
				d.escape()
				if d.bad {
					return
				}
				b, i = d.buf[d.r:d.w], -1
			case c < 0x20:
				d.bad = true
				return
			case c >= utf8.RuneSelf:
				ascii = false
			}
		}
		d.r = d.w
		if !d.more() {
			d.bad = true
			return
		}
	}
}

// escape reads what follows a backslash.
func (d *jsonPieces) escape() {
	if d.r == d.w && !d.more() {
		d.bad = true
		return
	}
	c := d.buf[d.r]
	d.r++
	switch c {
	case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
	case 'u':
		for range 4 {
			if d.r == d.w && !d.more() {
				d.bad = true
				return
			}
			switch c := d.buf[d.r]; {
			case '0' <= c && c <= '9', 'a' <= c && c <= 'f', 'A' <= c && c <= 'F':
				d.r++
			default:
				d.bad = true
				return
			}
		}
	default:
		d.bad = true
	}
}

// number reads a number, whole.
func (d *jsonPieces) number() {
	at := func() byte {
		if d.r == d.w && !d.more() {
			return 0
		}
		return d.buf[d.r]
	}
	digits := func() {
		if c := at(); c < '0' || c > '9' {
			d.bad = true
			return
		}
		for c := at(); '0' <= c && c <= '9'; c = at() {
			d.r++
		}
	}
	if at() == '-' {
		d.r++
	}
	if at() == '0' {
		d.r++
	} else {
		digits()
	}
	if at() == '.' {
		d.r++
		digits()
	}
	if c := at(); c == 'e' || c == 'E' {
		d.r++
		if c := at(); c == '+' || c == '-' {
			d.r++
		}
		digits()
	}
}

// deepest is how far down skip follows a value. encoding/json goes to
// 10,000; models.dev to a dozen.
const deepest = 200

// skip reads past a value, holding it to JSON's grammar.
func (d *jsonPieces) skip(depth int) {
	if depth > deepest {
		d.bad = true
		return
	}
	switch c := d.peek(); c {
	case '"':
		d.r++
		d.quoted()
	case '{', '[':
		d.r++
		end := byte('}')
		if c == '[' {
			end = ']'
		}
		if d.peek() == end {
			d.r++
			return
		}
		for !d.bad {
			if c == '{' {
				d.take('"')
				if d.bad {
					return
				}
				d.quoted()
				d.take(':')
			}
			d.skip(depth + 1)
			switch d.peek() {
			case ',':
				d.r++
			case end:
				d.r++
				return
			default:
				d.bad = true
			}
		}
	case 't':
		d.word("true")
	case 'f':
		d.word("false")
	case 'n':
		d.word("null")
	default:
		d.number()
	}
}

// raw reads a value whole: its bytes, good until the next read.
func (d *jsonPieces) raw() []byte {
	if d.peek() == 0 {
		d.bad = true
		return nil
	}
	d.from = d.r
	d.skip(0)
	b := d.buf[d.from:d.r]
	d.from = -1
	if d.bad {
		return nil
	}
	return b
}

// end reads to the end of the file, which must have nothing more in it.
func (d *jsonPieces) end() {
	if d.peek() != 0 || d.r < d.w || !d.eof {
		d.bad = true
	}
}

// bool reads a bool into v, a null leaving it.
func (d *jsonPieces) bool(v *bool) {
	switch d.peek() {
	case 't':
		d.word("true")
		*v = true
	case 'f':
		d.word("false")
		*v = false
	default:
		if !d.null() {
			d.bad = true
		}
	}
}

// int reads an integer into v, a null leaving it.
func (d *jsonPieces) int(v *int) {
	if d.null() {
		return
	}
	if d.peek() == 0 {
		d.bad = true
		return
	}
	d.from = d.r
	d.number()
	b := d.buf[d.from:d.r]
	d.from = -1
	if d.bad {
		return
	}
	// 1.5 and 1e3 are no int to encoding/json either
	n, err := strconv.Atoi(unsafe.String(unsafe.SliceData(b), len(b)))
	if err != nil {
		d.bad = true
		return
	}
	*v = n
}

// float reads a number into v, a null leaving it.
func (d *jsonPieces) float(v *float64) {
	if d.null() {
		return
	}
	if d.peek() == 0 {
		d.bad = true
		return
	}
	d.from = d.r
	d.number()
	b := d.buf[d.from:d.r]
	d.from = -1
	if d.bad {
		return
	}
	n, err := strconv.ParseFloat(unsafe.String(unsafe.SliceData(b), len(b)), 64)
	if err != nil {
		d.bad = true
		return
	}
	*v = n
}

// once marks a field as given, and is unsure of one given twice: what
// encoding/json makes of an object given twice is both of them.
func (d *jsonPieces) once(seen *uint32, bit uint32) {
	if *seen&bit != 0 {
		d.bad = true
	}
	*seen |= bit
}

// passed reads past a field magpie doesn't read. encoding/json takes a key
// in another case for the field, so one it could is left to it.
func (d *jsonPieces) passed(key []byte) {
	for _, c := range key {
		if 'A' <= c && c <= 'Z' || c >= utf8.RuneSelf {
			d.bad = true
			return
		}
	}
	d.skip(0)
}

// v2 reads the v2 models (v2.json), by provider.
func (d *catalogReader) v2(src io.Reader) (map[string]v2Provider, error) {
	d.reset(src)
	if d.peek() != '{' {
		return nil, errUnsure
	}
	kinds, costs := map[string]v2Modalities{}, newV2Costs(d.held)
	all := map[string]v2Provider{}
	d.object(func(key []byte) {
		id := d.held.bytes(key)
		var p v2Provider
		var seen uint32
		d.object(func(key []byte) {
			switch string(key) {
			case "name":
				d.once(&seen, 1<<0)
				d.string(&p.Name)
			case "models":
				d.once(&seen, 1<<1)
				if d.null() {
					return
				}
				p.Models = map[string]v2Model{}
				d.object(func(key []byte) {
					id := d.held.bytes(key)
					var m v2Model
					d.v2Model(&m, kinds, costs)
					p.Models[id] = m
				})
			default:
				d.passed(key)
			}
		})
		all[id] = p
	})
	d.end()
	if d.bad {
		return nil, errUnsure
	}
	return all, nil
}

func (d *catalogReader) v2Model(m *v2Model, kinds map[string]v2Modalities, costs *v2Costs) {
	var seen uint32
	d.object(func(key []byte) {
		switch string(key) {
		case "id":
			d.once(&seen, 1<<0)
			d.string(&m.ID)
		case "canonical_id":
			d.once(&seen, 1<<1)
			d.string(&m.Canonical)
		case "type":
			d.once(&seen, 1<<2)
			d.string(&m.Type)
		case "name":
			d.once(&seen, 1<<3)
			d.string(&m.Name)
		case "family":
			d.once(&seen, 1<<4)
			d.string(&m.Family)
		case "release_date":
			d.once(&seen, 1<<5)
			d.string(&m.ReleaseDate)
		case "modalities":
			d.once(&seen, 1<<6)
			m.Modalities = keptValue(d, kinds, func(m *v2Modalities) { m.Input = d.held.list(m.Input) })
		case "limit":
			d.once(&seen, 1<<7)
			var seen uint32
			d.object(func(key []byte) {
				switch string(key) {
				case "context":
					d.once(&seen, 1<<0)
					d.int(&m.Limit.Context)
				case "output":
					d.once(&seen, 1<<1)
					d.int(&m.Limit.Output)
				default:
					d.passed(key)
				}
			})
		case "cost":
			d.once(&seen, 1<<8)
			m.Cost = costs.read(&d.jsonPieces)
		default:
			d.passed(key)
		}
	})
}

// catalogReader reads models.dev's files, what their models repeat held
// once (shared).
type catalogReader struct {
	jsonPieces
	held    *shared
	reasons map[string][]mdReasoning
	kinds   map[string]mdModalities
	sdks    map[string]*mdSDK
	modes   map[string]mdExperimental
	envs    map[string][]string
	// prices are Claude models' apart from the rest: theirs are given a
	// 1-hour cache write in place (OneHourFor), the same for the same price
	prices  [2]map[string]*Price
	yes, no *bool
	// models are one provider's, before their set is made to their number
	models []readModel
}

type readModel struct {
	id string
	m  mdModel
}

func newCatalogReader(held *shared) *catalogReader {
	yes, no := new(bool), new(bool)
	*yes = true
	return &catalogReader{held: held, reasons: map[string][]mdReasoning{}, kinds: map[string]mdModalities{},
		sdks: map[string]*mdSDK{}, modes: map[string]mdExperimental{}, envs: map[string][]string{},
		prices: [2]map[string]*Price{{}, {}}, yes: yes, no: no}
}

// string reads a string into v, a null leaving it.
func (d *catalogReader) string(v *string) {
	if d.null() {
		return
	}
	*v = d.held.bytes(d.text())
}

// keptValue is the value encoding/json makes of the next one, made once for
// all that are written alike. shareIn, when given, has what is in a new one
// shared.
func keptValue[T any](d *catalogReader, by map[string]T, shareIn func(*T)) T {
	raw := d.raw()
	if v, ok := by[string(raw)]; ok {
		return v
	}
	var v T
	if d.bad || json.Unmarshal(raw, &v) != nil {
		d.bad = true
		return v
	}
	if shareIn != nil {
		shareIn(&v)
	}
	by[string(raw)] = v
	return v
}

// providers reads the provider catalog (models.json).
func (d *catalogReader) providers(src io.Reader) (map[string]mdProvider, error) {
	d.reset(src)
	if d.peek() != '{' {
		return nil, errUnsure
	}
	all := map[string]mdProvider{}
	d.object(func(key []byte) {
		id := d.held.bytes(key)
		var p mdProvider
		var seen uint32
		d.object(func(key []byte) {
			switch string(key) {
			case "id":
				d.once(&seen, 1<<0)
				d.string(&p.ID)
			case "name":
				d.once(&seen, 1<<1)
				d.string(&p.Name)
			case "env":
				d.once(&seen, 1<<2)
				p.Env = keptValue(d, d.envs, func(l *[]string) { *l = d.held.list(*l) })
			case "api":
				d.once(&seen, 1<<3)
				d.string(&p.API)
			case "models":
				d.once(&seen, 1<<4)
				p.Models = d.modelSet()
			default:
				d.passed(key)
			}
		})
		all[id] = p
	})
	d.end()
	if d.bad {
		return nil, errUnsure
	}
	return all, nil
}

// labs reads the lab catalog (labs.json): models alone.
func (d *catalogReader) labs(src io.Reader) (map[string]mdModel, error) {
	d.reset(src)
	if d.peek() != '{' {
		return nil, errUnsure
	}
	d.readModels()
	d.end()
	if d.bad {
		return nil, errUnsure
	}
	m := make(map[string]mdModel, len(d.models))
	for i := range d.models {
		m[d.models[i].id] = d.models[i].m
	}
	return m, nil
}

// modelSet reads an object of models, or a null as none.
func (d *catalogReader) modelSet() *modelSet {
	if d.null() {
		return nil
	}
	if d.readModels(); d.bad {
		return nil
	}
	return d.held.models.setOf(d.models)
}

// readModels reads an object of models into d.models.
func (d *catalogReader) readModels() {
	clear(d.models)
	d.models = d.models[:0]
	d.object(func(key []byte) {
		id := d.held.bytes(key)
		d.models = append(d.models, readModel{id: id})
		d.model(id, &d.models[len(d.models)-1].m)
	})
}

func (d *catalogReader) model(id string, m *mdModel) {
	var seen uint32
	d.object(func(key []byte) {
		switch string(key) {
		case "id":
			d.once(&seen, 1<<0)
			d.string(&m.ID)
		case "name":
			d.once(&seen, 1<<1)
			d.string(&m.Name)
		case "release_date":
			d.once(&seen, 1<<2)
			d.string(&m.ReleaseDate)
		case "status":
			d.once(&seen, 1<<3)
			d.string(&m.Status)
		case "family":
			d.once(&seen, 1<<4)
			d.string(&m.Family)
		case "canonical_model_id":
			d.once(&seen, 1<<5)
			d.string(&m.Canonical)
		case "temperature":
			d.once(&seen, 1<<6)
			if d.null() {
				return
			}
			var v bool
			d.bool(&v)
			if m.Temperature = d.no; v {
				m.Temperature = d.yes
			}
		case "reasoning":
			d.once(&seen, 1<<7)
			d.bool(&m.Thinks)
		case "reasoning_options":
			d.once(&seen, 1<<8)
			m.Reasoning = keptValue(d, d.reasons, d.held.reasoning)
		case "modalities":
			d.once(&seen, 1<<9)
			m.Modalities = keptValue(d, d.kinds, d.held.modalities)
		case "cost":
			d.once(&seen, 1<<10)
			m.Cost = d.price(id)
		case "experimental":
			d.once(&seen, 1<<11)
			m.Experimental = keptValue(d, d.modes, nil)
		case "provider":
			d.once(&seen, 1<<12)
			m.Provider = keptValue(d, d.sdks, func(s **mdSDK) { *s = d.held.sdk(*s) })
		case "limit":
			d.once(&seen, 1<<13)
			d.limit(m)
		default:
			d.passed(key)
		}
	})
}

func (d *catalogReader) limit(m *mdModel) {
	var seen uint32
	d.object(func(key []byte) {
		switch string(key) {
		case "context":
			d.once(&seen, 1<<0)
			d.int(&m.Limit.Context)
		case "input":
			d.once(&seen, 1<<1)
			d.int(&m.Limit.Input)
		case "output":
			d.once(&seen, 1<<2)
			d.int(&m.Limit.Output)
		default:
			d.passed(key)
		}
	})
}

// price reads the price of the model id: one of numbers alone here, one
// with tiers or hours as Price.UnmarshalJSON does. The models priced alike
// have it between them.
func (d *catalogReader) price(id string) *Price {
	if d.null() {
		return nil
	}
	raw := d.raw()
	if d.bad {
		return nil
	}
	kept := d.prices[0]
	if isClaude(id) {
		kept = d.prices[1]
	}
	if p, ok := kept[string(raw)]; ok {
		return p
	}
	p := new(Price)
	f := jsonPieces{buf: raw, w: len(raw), from: -1, eof: true, key: d.key}
	var seen uint32
	flat := raw[0] == '{'
	if flat {
		f.object(func(key []byte) {
			switch string(key) {
			case "input":
				f.once(&seen, 1<<0)
				f.float(&p.Input)
			case "output":
				f.once(&seen, 1<<1)
				f.float(&p.Output)
			case "cache_read":
				f.once(&seen, 1<<2)
				f.float(&p.CacheRead)
			case "cache_write":
				f.once(&seen, 1<<3)
				f.float(&p.CacheWrite)
			case "cache_write_1h":
				f.once(&seen, 1<<4)
				f.float(&p.CacheWrite1h)
			case "tiers", "peak":
				f.bad = true
			default:
				f.passed(key)
			}
		})
	}
	d.key = f.key
	if !flat || f.bad {
		*p = Price{}
		if json.Unmarshal(raw, p) != nil {
			d.bad = true
		}
	}
	kept[string(raw)] = p
	return p
}

// readPieces is the file at path as read makes it a piece at a time, or as
// encoding/json makes the whole of it where read is unsure; whole then has
// what repeats in it shared. None when there is no file, or it is no JSON of
// this shape.
func readPieces[T any](path string, read func(io.Reader) (T, error), whole func(T)) T {
	var none T
	f, err := os.Open(path)
	if err != nil {
		return none
	}
	defer f.Close()
	v, err := read(f)
	if err == nil {
		piecesRead.Add(1)
		return v
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return none
	}
	return readWhole(b, whole)
}

func readWhole[T any](b []byte, whole func(T)) T {
	var v, none T
	wholeRead.Add(1)
	if json.Unmarshal(b, &v) != nil {
		return none
	}
	if whole != nil {
		whole(v)
	}
	return v
}

// providersAt is the provider catalog kept at path, or none.
func providersAt(d *catalogReader, path string) map[string]mdProvider {
	return readPieces(path, d.providers, d.held.catalog)
}

// providersIn is the provider catalog b holds, or none.
func providersIn(d *catalogReader, b []byte) map[string]mdProvider {
	if b == nil {
		return nil
	}
	if m, err := d.providers(bytes.NewReader(b)); err == nil {
		return m
	}
	return readWhole(b, d.held.catalog)
}
