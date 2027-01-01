package redact

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// plainSentKey is a sent text's key made the plain way: HMAC-SHA-256 over
// the header, written anew, and the text. The keys are on disk, so
// sentKeyFor's are these forever.
func plainSentKey(mac []byte, s string, what byte, o Options, legacy bool) sentKey {
	h := hmac.New(sha256.New, mac)
	if legacy {
		h.Write(appendSentHeaderV2(nil, what, o))
	} else {
		h.Write(appendSentHeader(nil, what, o))
	}
	h.Write([]byte(s))
	return sentKey(h.Sum(nil)[:16])
}

func keyCases() []Options {
	model := func([]string) [][]Found { return nil }
	kinds := map[string]bool{"email": true, "phone": false, "names": true}
	base := Options{Secrets: true, Personal: true, Route: "openai/gpt-6-luna", Kinds: kinds,
		CatOn: map[string]bool{"a": true}, Actions: map[string]string{"EMAIL": "warn"},
		PluginKinds: []PluginKind{{Kind: "X", Cat: "a"}, {Kind: "B", Cat: "b", Off: true}}}
	change := func(f func(*Options)) Options { o := base; f(&o); return o }
	return []Options{
		{}, {Secrets: true}, {Personal: true}, {Secrets: true, Route: "a/b"}, base,
		change(func(o *Options) { o.Secrets = false }),
		change(func(o *Options) { o.Personal = false }),
		change(func(o *Options) { o.Route = "other/m" }),
		change(func(o *Options) { o.Model = model }),
		change(func(o *Options) { o.NamesByModel = true }),
		change(func(o *Options) { o.ModelGeneration = "g2" }),
		change(func(o *Options) { o.MinScore = .5 }),
		change(func(o *Options) { o.ExtraModels = []PluginModel{{Model: model}} }),
		change(func(o *Options) { o.Kinds = map[string]bool{"email": false, "phone": false, "names": true} }),
		change(func(o *Options) { o.CatOn = map[string]bool{"a": false} }),
		change(func(o *Options) { o.Actions = map[string]string{"EMAIL": "block"} }),
		change(func(o *Options) { o.PluginKinds = o.PluginKinds[:1] }),
		change(func(o *Options) {
			o.PluginKinds = []PluginKind{{Kind: "X", Cat: "a", Off: true}, {Kind: "B", Cat: "b"}}
		}),
	}
}

// The texts of one request share their header's hash; each key is the one
// the whole header and text hash to, whatever was keyed before it.
func TestTextKeysAreHMACs(t *testing.T) {
	cases := keyCases()
	texts := []string{"", "a", strings.Repeat("x", 55), strings.Repeat("y", 64), strings.Repeat("long text ", 500)}
	macs := [][]byte{[]byte("k"), bytes.Repeat([]byte{7}, 32), bytes.Repeat([]byte{9}, 64), bytes.Repeat([]byte{3}, 100)}
	r := rand.New(rand.NewPCG(1, 2))
	k := takeKeys()
	defer giveKeys(k)
	mac := macs[0]
	for i := range 6000 {
		if i%50 == 0 {
			mac = macs[r.IntN(len(macs))]
		}
		c := r.IntN(len(cases))
		o, s, what, legacy := cases[c], texts[r.IntN(len(texts))], byte(1+r.IntN(5)), r.IntN(2) == 0
		want := plainSentKey(mac, s, what, o, legacy)
		o.keys = k
		if i%3 == 0 {
			o.keys = nil // a key asked for outside a request
		}
		if i%7 == 0 {
			k.rules(s, &o) // a rule's key between
		}
		if got := sentKeyFor(mac, s, what, o, legacy); got != want {
			t.Fatalf("try %d: options %d, what %d, legacy %v, %d bytes: key %x, want %x", i, c, what, legacy, len(s), got, want)
		}
	}
}

// A setting changed in place between two requests is another header, though
// its map is the same one.
func TestTextKeysForgetTheRequestsMaps(t *testing.T) {
	mac := bytes.Repeat([]byte{5}, 32)
	for _, change := range []func(*Options){
		func(o *Options) { o.Kinds["email"] = false },
		func(o *Options) { o.CatOn["a"] = false },
		func(o *Options) { o.Actions["EMAIL"] = "block" },
		func(o *Options) { o.PluginKinds[0].Off = true },
	} {
		o := Options{Secrets: true, Personal: true, Route: "a/b", Kinds: map[string]bool{"email": true}, CatOn: map[string]bool{"a": true},
			Actions: map[string]string{"EMAIL": "warn"}, PluginKinds: []PluginKind{{Kind: "X", Cat: "a"}}}
		k := &textKeys{h: sha256.New().(stateHash)}
		k.sent(mac, "text", sentKnown, &o, false)
		change(&o)
		k.forget() // not given back: it is used again here
		if got, want := k.sent(mac, "text", sentKnown, &o, false), plainSentKey(mac, "text", sentKnown, o, false); got != want {
			t.Errorf("%+v: the key is of the options before", o)
		}
	}
	rules := []Rule{{Kind: "A", Prefix: "one-"}}
	o := Options{Secrets: true, Rules: rules}
	k := &textKeys{h: sha256.New().(stateHash)}
	before := k.rules("text", &o)
	k.forget()
	rules[0].Prefix = "two-"
	if k.rules("text", &o) == before {
		t.Error("a rule changed, and a text has the key it had")
	}
}

// What the rules find is kept by all it depends on: the day, what is
// masked, the kinds turned off and the user's own rules.
func TestRuleKeysApart(t *testing.T) {
	defer func(old func() time.Time) { dateClock = old }(dateClock)
	day := time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	dateClock = func() time.Time { return day }
	seen := map[ruleKey]string{}
	k := takeKeys()
	defer giveKeys(k)
	see := func(name string, o Options) {
		t.Helper()
		got := k.rules("text", &o)
		if was, ok := seen[got]; ok {
			t.Errorf("%s has %s's key", name, was)
		}
		seen[got] = name
		o.keys = nil
		fresh := &textKeys{h: sha256.New().(stateHash)}
		if fresh.rules("text", &o) != got {
			t.Errorf("%s: a kept state gives another key than a new one", name)
		}
	}
	see("both", Options{Secrets: true, Personal: true})
	see("secrets", Options{Secrets: true})
	see("personal", Options{Personal: true})
	see("a kind off", Options{Secrets: true, Personal: true, Kinds: map[string]bool{"email": false}})
	see("a kind on", Options{Secrets: true, Personal: true, Kinds: map[string]bool{"email": true}})
	see("a rule", Options{Secrets: true, Rules: []Rule{{Kind: "A", Prefix: "x"}}})
	see("another", Options{Secrets: true, Rules: []Rule{{Kind: "A", Regex: "x"}}})
	two := []Rule{{Kind: "B", Prefix: "x"}, {Kind: "B", Prefix: "y"}}
	see("two rules", Options{Secrets: true, Rules: two})
	see("the first of them", Options{Secrets: true, Rules: two[:1]})
	k.forget()
	day = day.AddDate(0, 0, 1)
	see("the next day", Options{Secrets: true, Personal: true})
}

// A text of a request costs its keys nothing on the heap, however many
// kinds there are to name.
func TestTextKeysAllocateOnce(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	o := Options{Secrets: true, Personal: true, Route: "openai/gpt-6-luna", Kinds: map[string]bool{}, CatOn: map[string]bool{}}
	for i := range 30 {
		o.Kinds[fmt.Sprintf("kind-%d", i)] = i%2 == 0
		o.CatOn[fmt.Sprintf("cat-%d", i)] = true
	}
	mac := key()
	o.keys = takeKeys()
	defer giveKeys(o.keys)
	one := func() {
		sentKeyFor(mac, "step 12: look at the logs", sentKnown, o, false)
		sentKeyFor(mac, "step 12: look at the logs", sentModel, o, false)
		o.keys.rules("step 12: look at the logs", &o)
	}
	one()
	if n := testenv.AllocsPerRun(200, one); n != 0 {
		t.Errorf("a text's three keys took %.0f allocations, want 0", n)
	}
}

// A request writes its headers once, not once a text: masking a longer
// chat again allocates for the texts it holds, never for what is masked
// and how.
func TestMaskJSONWritesItsHeadersOnce(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates")
	}
	o := Options{Secrets: true, Personal: true, Route: "headers-once", Kinds: map[string]bool{}, Actions: map[string]string{}}
	for i := range 40 {
		k := fmt.Sprintf("KIND_%d", i)
		o.Kinds[k], o.Actions[k] = i%2 == 0, Warn
	}
	allocs := func(texts int) float64 {
		var b strings.Builder
		b.WriteString(`{"messages":[`)
		for i := range texts {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `{"role":"user","content":"line %d of a plain talk %s"}`, i, strings.Repeat("and on it goes ", 20))
		}
		b.WriteString(`]}`)
		body := []byte(b.String())
		return testenv.AllocsPerRun(5, func() { MaskJSON(body, o) })
	}
	few, many := allocs(100), allocs(400)
	// each text is read out of the JSON, and that is about all
	if per := (many - few) / 300; per > 4 {
		t.Errorf("a text more makes %.1f allocations (%v for 100 texts, %v for 400)", per, few, many)
	}
}
