package redact

import (
	"bytes"
	"crypto/sha256"
	"encoding"
	"hash"
	"reflect"
	"sync"
	"unsafe"
)

// textKeys makes the keys the texts of one request are remembered under
// (sentKeyFor, memoRules). A key hashes a header, what is masked and how,
// then the text. The header is the same for every text of a request, but
// it was written out again for each, its maps read, sorted and quoted: on
// a long session that was more than a third of all a masked request
// allocated. A textKeys writes a header once and keeps SHA-256's state
// after it; each text's hash goes on from there, and allocates nothing.
//
// One is held for one Mask or MaskJSON (Options.keys), by the goroutine
// masking. A header is told by its Options' maps and slices themselves,
// not what is in them, so a state made from one is dropped when the
// request ends (giveKeys): the caller may change them after.
type textKeys struct {
	h     stateHash
	mac   []byte // the key ipad and outer are made from
	ipad  [sha256.BlockSize]byte
	outer []byte // the state after the HMAC's outer pad
	at    [12]textState
	next  int // the one of at a new header takes
	day   string
	buf   []byte // where a header is written
	sum   [sha256.Size]byte
}

type textState struct {
	of    header
	state []byte
}

// stateHash is crypto/sha256's hash: its state can be kept and restored
// without allocating.
type stateHash interface {
	hash.Hash
	encoding.BinaryAppender
	encoding.BinaryUnmarshaler
}

// header tells one header from another: every field of Options that
// appendSentHeader, appendSentHeaderV2 and appendRuleHeader write.
type header struct {
	what                              byte // 0: an empty slot
	legacy                            bool
	secrets, personal, model, byModel bool
	extra                             int
	route, generation, day            string
	minScore                          float64
	kinds, catOn, actions             unsafe.Pointer
	plugins                           *PluginKind
	rules                             *Rule
	nPlugins, nRules                  int
}

// The what of memoRules' header and of a placeholder's, which is none:
// ones no sent text has.
const (
	ruleHeader byte = 0xff
	tagHeader  byte = 0xfe
)

// held says h was made from a map or a slice, which its owner may change
// once the request is over.
func (h *header) held() bool {
	return h.kinds != nil || h.catOn != nil || h.actions != nil || h.plugins != nil || h.rules != nil
}

func headerOf(what byte, o *Options, legacy bool) header {
	return header{
		what: what, legacy: legacy,
		secrets: o.Secrets, personal: o.Personal, model: o.Model != nil, byModel: o.NamesByModel,
		extra: len(o.ExtraModels),
		route: o.Route, generation: o.ModelGeneration, minScore: o.MinScore,
		kinds: mapAt(o.Kinds), catOn: mapAt(o.CatOn), actions: mapAt(o.Actions),
		plugins: unsafe.SliceData(o.PluginKinds), nPlugins: len(o.PluginKinds),
	}
}

func mapAt[V any](m map[string]V) unsafe.Pointer { return reflect.ValueOf(m).UnsafePointer() }

var textKeysPool = sync.Pool{New: func() any { return &textKeys{h: sha256.New().(stateHash)} }}

func takeKeys() *textKeys { return textKeysPool.Get().(*textKeys) }

// giveKeys keeps k for a later request, without the states of headers
// made from what this one's Options hold.
func giveKeys(k *textKeys) {
	k.forget()
	textKeysPool.Put(k)
}

// forget drops what k holds of a request that has ended.
func (k *textKeys) forget() {
	for i := range k.at {
		if k.at[i].of.held() {
			k.at[i].of = header{}
		}
	}
	k.day = ""
}

// start is h with the header of written, from its kept state if it has
// one: write appends the header.
func (k *textKeys) start(of header, mac bool, write func([]byte) []byte) {
	for i := range k.at {
		if k.at[i].of == of {
			if k.h.UnmarshalBinary(k.at[i].state) == nil {
				return
			}
			break
		}
	}
	k.h.Reset()
	if mac {
		k.h.Write(k.ipad[:])
	}
	if write != nil {
		k.buf = write(k.buf[:0])
		k.h.Write(k.buf)
	}
	at := &k.at[k.next]
	st, err := k.h.AppendBinary(at.state[:0])
	if err != nil {
		at.of = header{}
		return // hashed all the same, only not kept
	}
	k.next = (k.next + 1) % len(k.at)
	at.of, at.state = of, st
}

// text hashes s after what start hashed.
func (k *textKeys) text(s string) {
	if len(s) > 0 {
		k.h.Write(unsafe.Slice(unsafe.StringData(s), len(s)))
	}
	k.h.Sum(k.sum[:0])
}

// setMAC makes the HMAC's pads from key, as crypto/hmac does.
func (k *textKeys) setMAC(key []byte) {
	if k.outer != nil && bytes.Equal(k.mac, key) {
		return
	}
	k.mac = append(k.mac[:0], key...)
	for i := range k.at {
		if k.at[i].of.what != ruleHeader {
			k.at[i].of = header{} // made under another key
		}
	}
	if len(key) > sha256.BlockSize {
		d := sha256.Sum256(key)
		key = d[:]
	}
	var opad [sha256.BlockSize]byte
	clear(k.ipad[:])
	copy(k.ipad[:], key)
	copy(opad[:], key)
	for i := range opad {
		k.ipad[i] ^= 0x36
		opad[i] ^= 0x5c
	}
	k.h.Reset()
	k.h.Write(opad[:])
	k.outer, _ = k.h.AppendBinary(k.outer[:0])
}

// sent is s's key under what and o: the first half of HMAC-SHA-256 over
// the header and s.
func (k *textKeys) sent(mac []byte, s string, what byte, o *Options, legacy bool) sentKey {
	k.setMAC(mac)
	k.start(headerOf(what, o, legacy), true, func(b []byte) []byte {
		if legacy {
			return appendSentHeaderV2(b, what, *o)
		}
		return appendSentHeader(b, what, *o)
	})
	k.text(s)
	k.endMAC()
	return sentKey(k.sum[:16])
}

// endMAC is the HMAC's second hash, over the first.
func (k *textKeys) endMAC() {
	k.h.UnmarshalBinary(k.outer)
	k.h.Write(k.sum[:])
	k.h.Sum(k.sum[:0])
}

// tag is the HMAC-SHA-256 of kind and v, which v's placeholder is named
// by.
func (k *textKeys) tag(mac []byte, kind, v string) *[sha256.Size]byte {
	k.setMAC(mac)
	k.start(header{what: tagHeader}, true, nil)
	k.buf = append(append(k.buf[:0], kind...), 0)
	k.h.Write(k.buf)
	k.text(v)
	k.endMAC()
	return &k.sum
}

// rules is s's key under what the rules look for (memoRules).
func (k *textKeys) rules(s string, o *Options) ruleKey {
	if k.day == "" {
		k.day = dateClock().Format("2006-01-02")
	}
	of := header{what: ruleHeader, secrets: o.Secrets, personal: o.Personal, day: k.day, kinds: mapAt(o.Kinds)}
	if o.Secrets {
		of.rules, of.nRules = unsafe.SliceData(o.Rules), len(o.Rules)
	}
	k.start(of, false, func(b []byte) []byte { return appendRuleHeader(b, k.day, o) })
	k.text(s)
	return ruleKey(k.sum[:16])
}
