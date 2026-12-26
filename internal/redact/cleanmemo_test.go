package redact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// maskWhole is MaskJSON with every message walked, none passed over or
// remembered.
func maskWhole(body []byte, o Options) ([]byte, int) {
	o.sent = true
	o.keys = takeKeys()
	defer giveKeys(o.keys)
	out, n, _ := maskJSON(body, o, nil)
	return out, n
}

// asking is a model that finds each name of names, and what it was asked.
type asking struct {
	names  []string
	unread func(text string) bool
	asked  []string
}

func (a *asking) options(o Options) Options {
	if a == nil {
		return o
	}
	o.Unread = new(atomic.Bool)
	o.Model = func(texts []string) [][]Found {
		got := make([][]Found, len(texts))
		a.asked = append(a.asked, texts...)
		for i, s := range texts {
			if a.unread != nil && a.unread(s) {
				o.Unread.Store(true)
				continue
			}
			for _, n := range a.names {
				if at := strings.Index(s, n); at >= 0 {
					got[i] = append(got[i], Found{Start: at, End: at + len(n), Label: "private_person", Score: 0.99})
				}
			}
		}
		return got
	}
	return o
}

func (a *asking) take() []string {
	if a == nil {
		return nil
	}
	was := a.asked
	a.asked = nil
	return was
}

// longTalk is a Messages request of n plain messages, longer than cleanMin,
// with more after them.
func longTalk(n int, more ...string) []byte {
	var b strings.Builder
	b.WriteString(`{"model":"m","system":"You help with code.","messages":[`)
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"role":"user","content":[{"type":"text","text":"plain line %d %s"}]}`, i, strings.Repeat("of the talk ", 1+(cleanMin/12)/n))
	}
	for _, m := range more {
		b.WriteString("," + m)
	}
	b.WriteString(`],"tools":[{"name":"run","description":"Runs a command","input_schema":{"type":"object"}}]}`)
	return []byte(b.String())
}

func said(text string) string {
	q, _ := json.Marshal(text)
	return `{"role":"user","content":` + string(q) + `}`
}

func cleanOptions() Options {
	return Options{Secrets: true, Personal: true, MinScore: 0.5, ModelGeneration: "g1", Route: "vendor"}
}

func holdClean(t *testing.T) *time.Time {
	Forget()
	at := time.Date(2026, 3, 4, 12, 0, 30, 0, time.UTC)
	was, wasDate := cleanNow, dateClock
	cleanNow = func() time.Time { return at }
	dateClock = func() time.Time { return at }
	t.Cleanup(func() { cleanNow, dateClock = was, wasDate; Forget() })
	return &at
}

// A request's new message is all that is read of it: those before it were
// found to hold nothing.
func TestCleanMessagesPassedOver(t *testing.T) {
	holdClean(t)
	m := &asking{}
	o := cleanOptions()
	MaskJSON(longTalk(20), m.options(o))
	if n := len(m.take()); n < 21 {
		t.Fatalf("the first request asked about %d texts, want all", n)
	}
	MaskJSON(longTalk(20, said("one more thing")), m.options(o))
	if got := m.take(); !slices.Equal(got, []string{"one more thing"}) {
		t.Fatalf("the second asked about %d texts, %.200q", len(got), got)
	}
	MaskJSON(longTalk(20, said("one more thing")), m.options(o))
	if got := m.take(); len(got) != 0 {
		t.Fatalf("the same request again asked about %.200q", got)
	}
}

// Without the caller's word that the model read every text nothing is
// passed over, and what was asked for while one was left unread isn't
// remembered: it may be found to hold something once it is read.
func TestCleanNeedsEveryTextRead(t *testing.T) {
	holdClean(t)
	o := cleanOptions()
	m := &asking{names: []string{"Ada Marlowe"}, unread: func(s string) bool { return strings.Contains(s, "Ada") }}
	body := longTalk(20, said("ask Ada Marlowe about it"))
	MaskJSON(body, m.options(o))
	m.take()
	m.unread = nil
	MaskJSON(body, m.options(o))
	if got := m.take(); len(got) < 21 {
		t.Errorf("asked about %d texts after an answer that left one unread, want all", len(got))
	}
	// a name in a text that goes as it went is learned with each request
	MaskJSON(body, m.options(o))
	if got := m.take(); !slices.Equal(got, []string{"ask Ada Marlowe about it"}) {
		t.Errorf("asked about %d texts once all are read, want the one with a name in it: %.200q", len(got), got)
	}
	m.unread = func(s string) bool { return strings.Contains(s, "again") }
	if _, n := MaskJSON(longTalk(20, said("ask Ada Marlowe about it"), said("Ada Marlowe, again")), m.options(o)); n != 1 {
		t.Errorf("%d masked, want the name where it is said again", n)
	}

	Forget()
	untold := func() Options { p := m.options(o); p.Unread = nil; return p }
	MaskJSON(longTalk(20), untold())
	m.take()
	MaskJSON(longTalk(20), untold())
	if got := m.take(); len(got) < 21 {
		t.Errorf("asked about %d texts for a caller that says nothing of what was read, want all", len(got))
	}
}

// What a message is looked for by is part of what it is remembered by: a
// change of any of it has every message walked again.
func TestCleanUnderItsOptions(t *testing.T) {
	changes := map[string]func(*Options, *time.Time){
		"Secrets":         func(o *Options, _ *time.Time) { o.Secrets = false },
		"Personal":        func(o *Options, _ *time.Time) { o.Personal = false },
		"Kinds":           func(o *Options, _ *time.Time) { o.Kinds = map[string]bool{"EMAIL": false} },
		"Words":           func(o *Options, _ *time.Time) { o.Words = []string{"bluebird"} },
		"WordsAnyCase":    func(o *Options, _ *time.Time) { o.WordsAnyCase = true },
		"WordsWhole":      func(o *Options, _ *time.Time) { o.WordsWhole = true },
		"Rules":           func(o *Options, _ *time.Time) { o.Rules = []Rule{{Kind: "TICKET", Prefix: "tick-"}} },
		"Actions":         func(o *Options, _ *time.Time) { o.Actions = map[string]string{"EMAIL": "warn"} },
		"Allow":           func(o *Options, _ *time.Time) { o.Allow = []string{"example"} },
		"Shape":           func(o *Options, _ *time.Time) { o.Shape = true },
		"Route":           func(o *Options, _ *time.Time) { o.Route = "another" },
		"MinScore":        func(o *Options, _ *time.Time) { o.MinScore = 0.9 },
		"ModelGeneration": func(o *Options, _ *time.Time) { o.ModelGeneration = "g2" },
		"NamesByModel":    func(o *Options, _ *time.Time) { o.NamesByModel = true },
		"PluginKinds":     func(o *Options, _ *time.Time) { o.PluginKinds = []PluginKind{{Kind: "BADGE", Cat: "badge"}} },
		"CatOn":           func(o *Options, _ *time.Time) { o.CatOn = map[string]bool{"badge": true} },
		"ExtraModels": func(o *Options, _ *time.Time) {
			o.ExtraModels = []PluginModel{{Model: func(ts []string) [][]Found { return make([][]Found, len(ts)) }}}
		},
		"time": func(_ *Options, at *time.Time) { *at = at.Add(cleanFor * time.Second) },
		"day":  func(_ *Options, at *time.Time) { *at = at.Add(24 * time.Hour) },
	}
	// every option there is, but for what is no part of what is found
	for i := range reflect.TypeFor[Options]().NumField() {
		f := reflect.TypeFor[Options]().Field(i)
		if !f.IsExported() || slices.Contains([]string{"Model", "Unread", "Seen"}, f.Name) {
			continue
		}
		if changes[f.Name] == nil {
			t.Errorf("no case for the option %s: is it in appendCleanHeader?", f.Name)
		}
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			at := holdClean(t)
			m := &asking{}
			o := cleanOptions()
			MaskJSON(longTalk(20), m.options(o))
			MaskJSON(longTalk(20), m.options(o))
			m.take()
			change(&o, at)
			MaskJSON(longTalk(20), m.options(o))
			if got := m.take(); len(got) < 21 {
				t.Errorf("asked about %d texts after the change, want all", len(got))
			}
		})
	}
}

// The day alone, with cleanFor's time where it was, has them walked again
// too: a date is told from an id by it.
func TestCleanUnderItsDay(t *testing.T) {
	holdClean(t)
	m := &asking{}
	o := cleanOptions()
	MaskJSON(longTalk(20), m.options(o))
	m.take()
	day := dateClock().Add(24 * time.Hour)
	dateClock = func() time.Time { return day }
	MaskJSON(longTalk(20), m.options(o))
	if got := m.take(); len(got) < 21 {
		t.Errorf("asked about %d texts on another day, want all", len(got))
	}
}

// A message anything was found in is masked, warned of and told of with
// every request, whatever becomes of what was found.
func TestCleanNeverOfWhatWasFound(t *testing.T) {
	key := "sk-ant-api03-" + strings.Repeat("Zx9Kq2", 14)
	call := `{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"login","input":{"password":"correct-horse-9"}}]}`
	def := `{"role":"user","content":"hello"}],"tools":[{"name":"mail","description":"Mails with ` + key + `"}],"metadata":[{}`
	for _, c := range []struct {
		name, more string
		o          func(*Options)
		hits       int
	}{
		{"a secret", said("the key is " + key), nil, 1},
		{"a name allowed", said("ask Ada Marlowe about it"), func(o *Options) { o.Allow = []string{"Ada Marlowe"} }, 0},
		{"an address warned of", said("write to kim.reyes@brightwell.io"), func(o *Options) { o.Actions = map[string]string{"EMAIL": Warn} }, 1},
		{"a word", said("the bluebird project"), func(o *Options) { o.Words = []string{"bluebird"} }, 1},
		{"a name the model finds", said("ask Ada Marlowe about it"), nil, 1},
		{"a password argument", call, nil, 1},
		{"a password argument allowed", call, func(o *Options) { o.Allow = []string{"correct-horse-9"} }, 0},
		{"a definition", def, nil, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			holdClean(t)
			m := &asking{names: []string{"Ada Marlowe"}}
			o := cleanOptions()
			if c.o != nil {
				c.o(&o)
			}
			body := longTalk(20, c.more)
			if c.name == "a definition" {
				body = bytes.Replace(body, []byte(`,"tools":[{"name":"run","description":"Runs a command","input_schema":{"type":"object"}}]`), nil, 1)
			}
			if !json.Valid(body) {
				t.Fatal("not a request")
			}
			var want []byte
			var wantHits []Hit
			for i := range 3 {
				var hits []Hit
				p := m.options(o)
				p.Seen = func(h Hit) { hits = append(hits, h) }
				out, _ := MaskJSON(body, p)
				if i == 0 {
					want, wantHits = out, hits
					if len(hits) != c.hits {
						t.Fatalf("%d hits in the first place, want %d", len(hits), c.hits)
					}
					continue
				}
				if !bytes.Equal(out, want) || !reflect.DeepEqual(hits, wantHits) {
					t.Fatalf("request %d is masked otherwise: %d hits, want %d", i+1, len(hits), len(wantHits))
				}
				// and the messages without anything are passed over
				if got := m.take(); i == 2 && len(got) > 2 {
					t.Errorf("asked about %d texts", len(got))
				}
				m.take()
			}
			if n := cleanMemoLen(); n != 22 {
				t.Errorf("%d parts remembered, want the 20 messages, the instruction and the other list's", n)
			}
		})
	}
}

func cleanMemoLen() int {
	cleanMemo.Lock()
	defer cleanMemo.Unlock()
	return len(cleanMemo.cur) + len(cleanMemo.old)
}

// A name one message declares is masked in all of them, those without
// anything of their own included.
func TestCleanUnderADeclaredName(t *testing.T) {
	holdClean(t)
	o := cleanOptions()
	o.NamesByModel = true
	m := &asking{}
	before := longTalk(20, said("[\"张晓明\"]"))
	MaskJSON(before, m.options(o))
	body := longTalk(20, said("[\"张晓明\"]"), said("姓名：张晓明"))
	Forget()
	want, wantN := maskWhole(body, m.options(o))
	if wantN != 2 {
		t.Fatalf("%d masked with every message walked, want the name in both", wantN)
	}
	Forget()
	MaskJSON(before, m.options(o))
	// what was found in each text is let go of apart from the messages
	sentMemo.Lock()
	sentMemo.cur, sentMemo.old = sentGen{}, sentGen{}
	sentMemo.Unlock()
	if cleanMemoLen() != 23 {
		t.Fatalf("%d parts remembered, want the 21 messages, the instruction and the tool", cleanMemoLen())
	}
	for i := range 2 {
		got, n := MaskJSON(body, m.options(o))
		if n != wantN || !bytes.Equal(got, want) {
			t.Fatalf("request %d: %d masked, want %d", i+1, n, wantN)
		}
	}
	if n := cleanMemoLen(); n != 23 {
		t.Errorf("%d parts remembered, want none more under a declared name", n)
	}
	Forget()
	MaskJSON(body, m.options(o))
	if n := cleanMemoLen(); n != 0 {
		t.Errorf("%d parts remembered of a first request that declares a name", n)
	}
}

// What a vendor signed is looked through every time for what the rest of
// the request has masked.
func TestCleanSignedStillMasked(t *testing.T) {
	holdClean(t)
	key := "sk-ant-api03-" + strings.Repeat("Zx9Kq2", 14)
	o := Options{Secrets: true, Route: "vendor"}
	thought := `{"role":"assistant","content":[{"type":"thinking","thinking":"I see hunter-pass-77 there","signature":"c2ln"}]}`
	call := `{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"login","input":{"password":"hunter-pass-77"}}]}`
	MaskJSON(longTalk(20, thought), o)
	if n := cleanMemoLen(); n != 23 {
		t.Fatalf("%d parts remembered, want 23, the thought's among them", n)
	}
	body := longTalk(20, thought, call, said("and "+key))
	out, _ := MaskJSON(body, o)
	Forget()
	want, _ := maskWhole(body, o)
	if bytes.Contains(want, []byte("I see hunter-pass-77")) {
		t.Fatal("the signed text isn't masked with every message walked")
	}
	if !bytes.Equal(out, want) {
		t.Errorf("the thought remembered is sent as %s", out[bytes.Index(out, []byte("thinking")):][:120])
	}
}

// Where the scan reads nothing of a request, one member of it nested too
// deep, no message is passed over, and none is remembered.
func TestCleanNotWhereTheScanFails(t *testing.T) {
	holdClean(t)
	m := &asking{}
	o := cleanOptions()
	talk := func(more ...string) []byte {
		b := longTalk(20, more...)
		return append(b[:bytes.LastIndex(b, []byte(`,"tools"`))], '}')
	}
	thought := `{"role":"assistant","content":[{"type":"thinking","thinking":"my address is kim.reyes@brightwell.io","signature":"c2ln"}]}`
	MaskJSON(talk(thought), m.options(o))
	deep := strings.Repeat("[", maxScanDepth+5) + strings.Repeat("]", maxScanDepth+5)
	body := talk(thought, `{"role":"user","content":`+deep+`}`)
	got, n := MaskJSON(body, m.options(o))
	Forget()
	want, wantN := maskWhole(body, m.options(o))
	if n != wantN || !bytes.Equal(got, want) {
		t.Errorf("%d masked, want %d", n, wantN)
	}
	MaskJSON(body, m.options(o))
	if n := cleanMemoLen(); n != 0 {
		t.Errorf("%d parts remembered of a request the scan failed on", n)
	}
}

// Where a member's name doesn't say which one it is, nothing is remembered.
func TestCleanNeedsItsMembersApart(t *testing.T) {
	plain := string(longTalk(20))
	for name, body := range map[string]string{
		"written twice":  strings.Replace(plain, `{"model"`, `{"messages":[{"role":"user","content":"first"}],"model"`, 1),
		"escaped":        strings.Replace(plain, `{"model"`, `{"\u006dodel"`, 1),
		"cut short":      plain[:len(plain)-1],
		"more after it":  plain + "{}",
		"in a list":      "[" + plain + "]",
		"a short one":    `{"messages":[` + said("hello") + `]}`,
		"nothing in it":  "{" + strings.Repeat(" ", cleanMin) + "}",
		"no list closed": plain[:strings.Index(plain, `],"tools"`)],
		// signed as a whole, or a tool's arguments: flags a message's
		// bytes say nothing of
		"in what is signed": strings.Replace(plain, `{"model"`, `{"type":"thinking","signature":"c2ln","thinking":"so","model"`, 1),
		"an argument":       strings.Replace(strings.Replace(plain, `{"model"`, `{"type":"tool_use","model"`, 1), `"messages"`, `"input"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			holdClean(t)
			o := cleanOptions()
			if apart := strings.HasPrefix(name, "in what") || name == "an argument"; (cleanOf([]byte(body), &o) != nil) != apart {
				t.Errorf("its members are told apart: %v, want %v", !apart, apart)
			}
			MaskJSON([]byte(body), o)
			if n := cleanMemoLen(); n != 0 {
				t.Errorf("%d parts remembered", n)
			}
		})
	}
}

// The same bytes in another member are looked at for themselves: a tool's
// definition is masked by other rules than a message.
func TestCleanInItsMember(t *testing.T) {
	holdClean(t)
	m := &asking{names: []string{"Ada Marlowe"}}
	o := cleanOptions()
	obj := `{"type":"function","name":"x","description":"ask Ada Marlowe about it"}`
	filler := strings.Repeat("of the talk ", cleanMin/12)
	as := func(tool, item string) []byte {
		return []byte(`{"instructions":"` + filler + `","tools":[` + tool + `],"input":[` + item + `,{"type":"message","role":"user","content":"hi there"}]}`)
	}
	other := `{"type":"function","name":"y"}`
	MaskJSON(as(obj, other), m.options(o))
	got, n := MaskJSON(as(other, obj), m.options(o))
	Forget()
	want, wantN := maskWhole(as(other, obj), m.options(o))
	if wantN == 0 {
		t.Fatal("the message's name isn't masked with every message walked")
	}
	if n != wantN || !bytes.Equal(got, want) {
		t.Errorf("%d masked, want %d", n, wantN)
	}
}

// No more than two generations of messages are kept, and one in use stays.
func TestCleanMemoBounded(t *testing.T) {
	holdClean(t)
	cleanMemo.Lock()
	held := cleanPart{key: cleanKey{1, 2, 3}}
	keepClean(&held)
	most := 0
	for i := range 3 * cleanGen {
		keepClean(&cleanPart{key: cleanKey{uint64(i), 0, 9}})
		most = max(most, len(cleanMemo.cur)+len(cleanMemo.old))
	}
	_, still := cleanMemo.cur[held.key]
	_, old := cleanMemo.old[held.key]
	cleanMemo.Unlock()
	if most > 2*cleanGen {
		t.Errorf("%d kept, want %d at most", most, 2*cleanGen)
	}
	if still || old {
		t.Error("one not in use is kept through two turnovers")
	}

	Forget()
	o := cleanOptions()
	m := &asking{}
	MaskJSON(longTalk(20), m.options(o))
	cleanMemo.Lock()
	cleanMemo.old, cleanMemo.cur = cleanMemo.cur, nil
	cleanMemo.Unlock()
	m.take()
	MaskJSON(longTalk(20), m.options(o))
	if got := m.take(); len(got) != 0 {
		t.Errorf("asked about %d texts of the generation before, want none", len(got))
	}
	cleanMemo.Lock()
	n := len(cleanMemo.cur)
	cleanMemo.Unlock()
	if n != 22 {
		t.Errorf("%d of the messages in use are in the new generation, want 22", n)
	}
}

// Masked with the messages remembered, every request of a conversation is
// what it is with each of them walked: its bytes, its hits and what is
// remembered of its texts.
func TestCleanAsWalked(t *testing.T) {
	for seed := range uint64(cleanSeedsRun) {
		t.Run(strconv.Itoa(int(seed)), func(t *testing.T) {
			at := holdClean(t)
			start := *at
			talk := newTalk(seed)
			type sent struct {
				out  []byte
				n    int
				hits []Hit
				memo map[string]bool
			}
			var walked []sent
			run := func(mask func([]byte, Options) ([]byte, int), check func(int, sent)) {
				Forget()
				*at = start
				for i, r := range talk.requests {
					*at = at.Add(r.after)
					o := r.model.options(r.o)
					r.model.take()
					var s sent
					o.Seen = func(h Hit) { s.hits = append(s.hits, h) }
					s.out, s.n = mask(r.body, o)
					s.memo = sentMemoKeys()
					check(i, s)
				}
			}
			run(maskWhole, func(_ int, s sent) { walked = append(walked, s) })
			run(MaskJSON, func(i int, s sent) {
				w := walked[i]
				if s.n != w.n || !bytes.Equal(s.out, w.out) {
					d := 0
					for d < min(len(s.out), len(w.out)) && s.out[d] == w.out[d] {
						d++
					}
					t.Fatalf("request %d: %d masked, want %d; from %d %.160q, want %.160q", i, s.n, w.n, d, s.out[max(0, d-40):], w.out[max(0, d-40):])
				}
				if !reflect.DeepEqual(s.hits, w.hits) {
					t.Fatalf("request %d: %d hits, want %d", i, len(s.hits), len(w.hits))
				}
				if !reflect.DeepEqual(s.memo, w.memo) {
					t.Fatalf("request %d: %d texts remembered, want %d", i, len(s.memo), len(w.memo))
				}
			})
		})
	}
}

const cleanSeedsRun = 60

// sentMemoKeys is what sentMemo holds, and whether each found something.
func sentMemoKeys() map[string]bool {
	sentMemo.Lock()
	defer sentMemo.Unlock()
	got := map[string]bool{}
	for _, g := range []sentGen{sentMemo.old, sentMemo.cur} {
		for k := range g.texts.all {
			at, _ := g.get(k)
			got[fmt.Sprintf("%x", k)] = len(at) > 0
		}
	}
	return got
}

type talkRequest struct {
	body  []byte
	o     Options
	model *asking
	after time.Duration
}

type talk struct{ requests []talkRequest }

// newTalk is a conversation in one of the vendors' shapes that grows, with
// values said again, declared, signed and left unread, and options that
// change on the way.
func newTalk(seed uint64) talk {
	r := rand.New(rand.NewPCG(seed, 77))
	pick := func(s ...string) string { return s[r.IntN(len(s))] }
	key := "sk-ant-api03-" + strings.Repeat("Zx9Kq2", 14)
	text := func() string {
		s := pick("run the tests again", "looks fine to me", "see main.go line 40", "the build is green", "```go\nfunc main() {}\n```", "明天上线", "it says \"no\" \\ here")
		s += " " + strconv.Itoa(r.IntN(40))
		if r.IntN(5) == 0 {
			s += " " + pick("write to kim.reyes@brightwell.io", "the key is "+key, "ask Ada Marlowe", "bluebird", "BlueBird", "call +1 415 555 0132", "姓名：张晓明", "[\"张晓明\"]", "hunter-pass-77", "born 1984-03-04", "tick-9931")
		}
		return s
	}
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	args := func() string {
		return pick(`{"password":"hunter-pass-77"}`, `{"cmd":"ls"}`, `{"cmd":`+q(text())+`}`, `{"a":{"b":[`+q(text())+`]}}`)
	}
	messages := func() string {
		switch r.IntN(6) {
		case 0:
			return `{"role":"assistant","content":[{"type":"thinking","thinking":` + q(text()) + `,"signature":"c2ln"},{"type":"text","text":` + q(text()) + `}]}`
		case 1:
			return `{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"run","input":` + args() + `}]}`
		case 2:
			return `{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":` + q(text()) + `}]}]}`
		case 3:
			return `{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"run","arguments":` + q(args()) + `}}]}`
		}
		return `{"role":"user","content":` + q(text()) + `}`
	}
	input := func() string {
		switch r.IntN(7) {
		case 0:
			return `{"type":"reasoning","summary":[{"type":"summary_text","text":` + q(text()) + `}],"encrypted_content":"Z0FB"}`
		case 1:
			return `{"type":"function_call","call_id":"c1","name":"run","arguments":` + q(args()) + `}`
		case 2:
			return `{"type":"function_call_output","call_id":"c1","output":` + q(text()) + `}`
		case 3:
			return `{"type":"additional_tools","tools":[{"type":"function","name":"x","description":` + q(text()) + `}]}`
		case 4:
			return q(text())
		}
		return `{"type":"message","role":"user","content":[{"type":"input_text","text":` + q(text()) + `}]}`
	}
	contents := func() string {
		switch r.IntN(4) {
		case 0:
			return `{"role":"model","parts":[{"functionCall":{"name":"run","args":` + args() + `},"thoughtSignature":"c2ln"}]}`
		case 1:
			return `{"role":"user","parts":[{"functionResponse":{"name":"run","response":{"output":` + q(text()) + `}}}]}`
		}
		return `{"role":"user","parts":[{"text":` + q(text()) + `}]}`
	}
	list, part, sys := "messages", messages, "system"
	switch r.IntN(3) {
	case 0:
		list, part, sys = "input", input, "instructions"
	case 1:
		list, part, sys = "contents", contents, "systemInstruction"
	}
	system := q(text())
	if sys == "systemInstruction" || sys == "system" && r.IntN(2) == 0 {
		system = `{"parts":[{"text":` + system + `}]}`
	}
	var parts []string
	for range 5 + r.IntN(10) {
		parts = append(parts, part())
	}
	filler := `{"role":"user","content":"` + strings.Repeat("of the talk ", cleanMin/12) + `"}`
	if list == "input" {
		filler = `{"type":"message",` + filler[1:]
	} else if list == "contents" {
		filler = `{"role":"user","parts":[{"text":"` + strings.Repeat("of the talk ", cleanMin/12) + `"}]}`
	}
	parts = append([]string{filler}, parts...)
	tools := `[{"name":"run","description":` + q(text()) + `,"input_schema":{"type":"object","properties":{"password":{"type":"string"}}}},{"name":"b","description":` + q(text()) + `}]`
	o := Options{Secrets: true, Personal: r.IntN(5) > 0, MinScore: 0.5, ModelGeneration: "g1", Route: "vendor", NamesByModel: r.IntN(3) == 0}
	withModel := r.IntN(4) > 0
	var tk talk
	for n := range 12 {
		for range r.IntN(4) {
			parts = append(parts, part())
		}
		switch r.IntN(12) {
		case 0:
			o.Words = []string{"bluebird"}
		case 1:
			o.WordsAnyCase = !o.WordsAnyCase
		case 2:
			o.Allow = []string{"kim.reyes@brightwell.io"}
		case 3:
			o.Actions = map[string]string{"EMAIL": pick(Warn, "")}
		case 4:
			parts = append(parts[:1:1], parts[2:]...) // compacted
		case 5:
			parts[1+r.IntN(len(parts)-1)] = part()
		case 6:
			o.Rules = []Rule{{Kind: "TICKET", Prefix: "tick-"}}
		}
		m := &asking{names: []string{"Ada Marlowe", "张晓明"}}
		if r.IntN(3) == 0 {
			left := strconv.Itoa(r.IntN(10))
			m.unread = func(s string) bool { return strings.Contains(s, left) }
		}
		extra := ""
		if r.IntN(15) == 0 {
			extra = `,"x":` + strings.Repeat("[", maxScanDepth+5) + strings.Repeat("]", maxScanDepth+5)
		}
		body := `{"model":"m","` + sys + `":` + system + `,"tools":` + tools + `,"` + list + `":[` + strings.Join(parts, pick(",", ", ", ",\n ")) + `]` + extra + `}`
		if n%4 == 3 {
			body = `{"model":"m","` + list + `":[` + strings.Join(parts, ",") + `],"tools":` + tools + `,"` + sys + `":` + system + `}`
		}
		req := talkRequest{body: []byte(body), o: o, model: m, after: time.Duration(r.IntN(4)) * time.Minute}
		if !withModel {
			req.model = nil
		}
		tk.requests = append(tk.requests, req)
	}
	return tk
}
