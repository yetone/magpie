package redact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// fullRead is a member that has its event read in full, and that no reader
// of the stream shows or keeps a tail of.
const fullRead = `,"obfuscation":"{{"`

// tailsOf is what w keeps of each text, apart from which event was the last.
func tailsOf(w *Writer) map[string]string {
	out := map[string]string{}
	for path, tr := range w.trails {
		c := *tr
		c.turn = 0
		out[path] = fmt.Sprintf("%+v", c)
	}
	return out
}

func eventStream() *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", "text/event-stream")
	return rec
}

// An event read once, where it lies, goes on, follows its texts and counts
// as the same event read in full: placeholders whole and in pieces, as they
// are and as a model writes them, in every vendor's stream, whatever the
// writes are cut at. Nothing of a write is kept past it.
func TestPlainEventAsInFull(t *testing.T) {
	Forget()
	defer Forget()
	key, mail, word := placeholder("API_KEY", openaiKey), placeholder("EMAIL", "kim.reyes@brightwell.io"), placeholder("WORD", "Night\"jar\\two")
	seeds := 3000
	if testing.Short() || raceOn {
		seeds = 300
	}
	once, full, back := 0, 0, 0
	for seed := range seeds {
		r := rand.New(rand.NewPCG(uint64(seed), 1))
		pick := func(s ...string) string { return s[r.IntN(len(s))] }
		text := func() string {
			var b strings.Builder
			for range 1 + r.IntN(12) {
				b.WriteString(pick(key, mail, word, strings.Trim(mail, "{}"), strings.ToLower(key), mail[:9], word[3:], "{{", "{", "_", "a_bcdefg",
					"snake_case", "\"", "\\", "\n", "中文", "😀", " the", " quick", " brown", ".", " word", " 42", "ing", " and", " on", ",", " a"))
			}
			return b.String()
		}
		quoted := func(s string) string {
			b, _ := json.Marshal(s)
			if r.IntN(8) == 0 && len(s) > 0 && s[0] < 0x80 { // a letter that needs none, escaped
				first, _ := json.Marshal(s[:1])
				return fmt.Sprintf(`"\u%04x`, s[0]) + string(b[len(first)-1:])
			}
			return string(b)
		}
		var events []string
		add := func(name, data string) { events = append(events, "event: "+name+"\ndata: "+data+"\n\n") }
		proto := r.IntN(5)
		for range 1 + r.IntN(4) {
			at, args, whole := r.IntN(3), r.IntN(3) == 0, text()
			if args {
				b, _ := json.Marshal(map[string]string{"q": whole, "z": text()})
				whole = string(b)
			}
			for len(whole) > 0 {
				n := min(len(whole), 1+r.IntN(14))
				for n < len(whole) && whole[n]&0xC0 == 0x80 {
					n++
				}
				p := quoted(whole[:n])
				whole = whole[n:]
				switch {
				case proto == 0 && args:
					add("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":%s}}`, at, p))
				case proto == 0:
					add("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"text_delta","text":%s}}`, at, p))
				case proto == 1 && args:
					add("response.function_call_arguments.delta", fmt.Sprintf(`{"type":"response.function_call_arguments.delta","output_index":%d,"delta":%s}`, at, p))
				case proto == 1:
					add("response.output_text.delta", fmt.Sprintf(`{"type":"response.output_text.delta","output_index":%d,"delta":%s}`, at, p))
				case proto == 2 && args:
					add("chunk", fmt.Sprintf(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"function":{"arguments":%s}}]}}]}`, at, p))
				case proto == 2:
					add("chunk", fmt.Sprintf(`{"choices":[{"index":0,"delta":{"content":%s,"reasoning":%s}}]}`, p, quoted(pick("", "hm", text()))))
				case proto == 3:
					add("chunk", fmt.Sprintf(`{"candidates":[{"content":{"parts":[{"text":%s},{"thoughtSignature":"AAAA","text":%s}]}}]}`, p, quoted(pick("", text()))))
				default: // shapes no vendor has
					add(pick("a", "x.done"), pick(
						fmt.Sprintf(`{ "k" : [ %s , %s , [ ] , { } , true , -1.5e3 ] , "type" : "a" }`, p, quoted(text())),
						fmt.Sprintf(`{"a":%s,"a":%s}`, p, quoted(text())),
						fmt.Sprintf(`{"a.b":%s,"a":{"b":%s}}`, p, p),
						fmt.Sprintf(`{"\u0061":%s,"type":7}`, p),
						fmt.Sprintf(`{"data":%s,"signature":%s}`, p, quoted(text())),
						`{"a":`+p+strings.Repeat(`,"b":"1"`, plainTexts)+`}`,
						strings.Repeat(`{"a":[`, plainDeep)+p+strings.Repeat(`]}`, plainDeep)))
				}
				if r.IntN(15) == 0 {
					add(pick("ping", "a_stop"), `{"index":0}`)
				}
			}
		}
		was, now := eventStream(), eventStream()
		inFull, w := NewWriter(was), NewWriter(now)
		var write []byte
		for i, ev := range events {
			_, data, _, _, _ := splitEvent([]byte(ev))
			if NewWriter(eventStream()).plain(nil, data) {
				once++
			} else {
				full++
			}
			at := strings.LastIndexByte(ev, '}')
			inFull.Write([]byte(ev[:at] + fullRead + ev[at:]))
			// in one write or two, over the bytes of the one before
			cut := r.IntN(len(ev))
			for _, part := range []string{ev[:cut], ev[cut:]} {
				write = append(write[:0], part...)
				w.Write(write)
				for j := range write {
					write[j] = 0xDB
				}
			}
			if a, b := tailsOf(w), tailsOf(inFull); !reflect.DeepEqual(a, b) {
				t.Fatalf("seed %d, after event %d %q: follows\n%v\nin full\n%v", seed, i, ev, a, b)
			}
		}
		inFull.Finish()
		w.Finish()
		if a, b := now.Body.String(), strings.ReplaceAll(was.Body.String(), fullRead, ""); a != b {
			n := 0
			for n < min(len(a), len(b)) && a[n] == b[n] {
				n++
			}
			t.Fatalf("seed %d: %.200q, in full %.200q", seed, a[max(0, n-60):], b[max(0, n-60):])
		}
		if !maps.Equal(w.Put(), inFull.Put()) || w.Unresolved() != inFull.Unresolved() {
			t.Fatalf("seed %d: put back %v and %d unresolved, in full %v and %d", seed, w.Put(), w.Unresolved(), inFull.Put(), inFull.Unresolved())
		}
		for _, n := range w.Put() {
			back += n
		}
	}
	t.Logf("%d events read once, %d in full, %d put back", once, full, back)
	if once < 5*seeds || full < 5*seeds || back < seeds {
		t.Error("too few of one kind to say much")
	}
}

// Which events are read once, and which say something that may be put back,
// or aren't the JSON it takes, and are read in full with nothing followed.
func TestPlainEvent(t *testing.T) {
	Forget()
	defer Forget()
	mail := placeholder("EMAIL", "kim.reyes@brightwell.io")
	Options{Shape: true}.put()("API_KEY", "sk-proj-0000001AbCdEfGhIjKlMnOp07919")
	said := func(s string) string {
		b, _ := json.Marshal(s)
		return `{"type":"response.output_text.delta","delta":` + string(b) + `}`
	}
	for _, c := range []struct {
		name, data string
		plain      bool
	}{
		{"a word", said(" word"), true},
		{"a word with escapes", said("a\n\"b\" \\ 中文"), true},
		{"a long name", said("internal_gateway_test"), true},
		{"a word with a low line", said("the snake_case way"), true},
		{"a name that ends as a placeholder may", said("the snake_charmers"), false},
		{"names that don't", said("snake_casing a_sevenly and_a_ninefolds way"), true},
		{"a piece of a call's arguments", `{"type":"response.function_call_arguments.delta","delta":"\"a"}`, true},
		{"a fingerprint", `{"system_fingerprint":"fp_44709d6fcb","choices":[{"delta":{"content":" word"}}]}`, true},
		{"nothing said", said(""), true},
		{"a number", `7`, true},
		{"spaces", " { \"a\" : [ 1 , \"b\" ] }\r\n", true},

		{"a placeholder", said("write to " + mail), false},
		{"one without its braces", said("write to " + strings.Trim(mail, "{}")), false},
		{"one no value is known of", said("{{EMAIL_zzzz9999}}"), false},
		{"the start of one", said("write to {{EMA"), false},
		{"its first brace", said("write to {"), false},
		{"braces as a model may write one", said("{{ EMAIL }} it is"), false},
		{"a hash a letter short, in braces", said("to {{EMAIL_abcdefg}} it is"), false},
		{"what a vendor sealed", `{"type":"content_block_delta","delta":{"type":"signature_delta","signature":"ab_cdefghij+{{/"}}`, true},
		{"the end of a stand-in", said("the key sk-pr"), false},
		{"a placeholder where nothing is followed", `{"type":"a","obfuscation":"` + mail + `"}`, false},
		{"a key with an escape", `{"\u0061":"b"}`, false},
		{"not whole", `{"a":"b"`, false},
		{"more after it", `{"a":"b"} {}`, false},
		{"no value", `{"a":}`, false},
		{"no colon", `{"a" "b"}`, false},
		{"no comma", `{"a":"b"x"c":"d"}`, false},
		{"a comma more", `{"a":"b",}`, false},
		{"another bracket", `{"a":["b"}}`, false},
		{"nothing", "", false},
		{"too deep", strings.Repeat("[", plainDeep+2) + strings.Repeat("]", plainDeep+2), false},
		{"too many texts", `{"a":"b"` + strings.Repeat(`,"b":"1"`, plainTexts) + `}`, false},
	} {
		w := NewWriter(eventStream())
		if got := w.plain([]byte("a"), []byte(c.data)); got != c.plain {
			t.Errorf("%s: %s read once: %v, want %v", c.name, c.data, got, c.plain)
		}
		if !c.plain && len(w.trails) > 0 {
			t.Errorf("%s: %s follows %v, want nothing before it is read in full", c.name, c.data, tailsOf(w))
		}
	}
}

// What is followed of a stream after each event, whichever way it is read.
func TestPlainEventFollows(t *testing.T) {
	Forget()
	defer Forget()
	placeholder("EMAIL", "kim.reyes@brightwell.io")
	const (
		message   = `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":%q}}`
		arguments = `{"type":"response.function_call_arguments.delta","delta":%q}`
		output    = `{"type":"response.output_text.delta","delta":%q}`
	)
	for _, c := range []struct {
		name   string
		events []string
		want   string // each text's path, whether it is JSON, and its last bytes
	}{
		{"a text in pieces", []string{fmt.Sprintf(message, "The quick"), fmt.Sprintf(message, " brown")}, `delta.text false "The quick brown"`},
		{"a call's arguments", []string{fmt.Sprintf(arguments, `{"q":"a w`), fmt.Sprintf(arguments, "ord")}, `delta true "a word"`},
		{"a text under the same key", []string{fmt.Sprintf(output, `{"q":"a w`), fmt.Sprintf(output, "ord")}, `delta false "{\"q\":\"a word"`},
		{"a signature", []string{fmt.Sprintf(message, "The quick"), `{"type":"content_block_delta","delta":{"type":"signature_delta","signature":"Eq9a"}}`}, `delta.text false "The quick"`},
		{"random letters", []string{`{"type":"a","delta":"The","obfuscation":"aZ3"}`}, `delta false "The"`},
		{"a ping", []string{fmt.Sprintf(message, "The quick"), `{"type":"ping"}`}, `delta.text false "The quick"`},
		{"another text", []string{fmt.Sprintf(message, "The quick"), `{"type":"a","delta":{"thinking":"Hm"}}`}, `delta.thinking false "Hm"`},
		{"an item that starts", []string{fmt.Sprintf(output, "The quick"), `{"type":"response.output_item.added","item":{"type":"message"}}`}, ""},
		{"a type inside that ends nothing", []string{fmt.Sprintf(output, "The quick"), `{"type":"a","item":{"type":"x.done"}}`}, `delta false "The quick"`},
	} {
		for _, more := range []string{"", fullRead} {
			w := NewWriter(eventStream())
			for _, data := range c.events {
				w.Write([]byte("data: " + data[:len(data)-1] + more + "}\n\n"))
			}
			var got []string
			for path, tr := range w.trails {
				if path != "type" && !strings.HasSuffix(path, ".type") {
					got = append(got, fmt.Sprintf("%s %v %q", path, tr.json, tr.tail))
				}
			}
			slices.Sort(got)
			if s := strings.Join(got, ", "); s != c.want {
				t.Errorf("%s, with %q: follows %s, want %s", c.name, more, s, c.want)
			}
		}
	}
}

// mayPlace turns away no text with a placeholder's body in it, whatever is
// round it and in either case.
func TestMayPlace(t *testing.T) {
	Forget()
	defer Forget()
	var bodies []string
	for i, kind := range []string{"EMAIL", "API_KEY", "PRIVATE_KEY", "IP"} {
		body := strings.Trim(placeholder(kind, fmt.Sprintf("value %d of %s", i, kind)), "{}")
		bodies = append(bodies, body, strings.ToLower(body))
	}
	for _, s := range []string{"", "a", "_", "a_", "snake_case", "a_bcdef", "a_bcdefgh", "a_bcdefghij", "__init__", "{{", "{{EMAIL}}", "{{a_bcdef}}", "a_bcdefghi_", "{{a_bcdefghijkl}}"} {
		if mayPlace(s) {
			t.Errorf("%q may hold a placeholder", s)
		}
	}
	for _, body := range bodies {
		for _, before := range []string{"", " ", "{{", "%7B%7B", "a_", "_", "a_b ", "x_123456_"} {
			for _, after := range []string{"", " ", "}}", "%7D", ".", "中", " a_b", "-x_"} {
				if s := before + body + after; !mayPlace(s) {
					t.Errorf("%q is said to hold none", s)
				}
			}
		}
	}
	r := rand.New(rand.NewPCG(1, 2))
	for range 100000 {
		b := make([]byte, 1+r.IntN(24))
		for i := range b {
			b[i] = "_ab1 {}."[r.IntN(8)]
		}
		s, ends := string(b), false
		for _, m := range placeholderBody.FindAllStringIndex(s, -1) {
			hash := m[1] - m[0] - strings.LastIndexByte(s[m[0]:m[1]], '_') - 1
			ends = ends || (hash == 8 || strings.Contains(s, "{{")) && (m[1] == len(s) || !isWordByte(s[m[1]]))
		}
		if ends && !mayPlace(s) {
			t.Fatalf("%q is said to hold none, and %q is in it", s, placeholderBody.FindString(s))
		}
	}
}

// A streamed word is read without a copy of it, while something masked may
// come back: each was three walks of its event that named and copied every
// string in it.
func TestPlainEventCopiesNothing(t *testing.T) {
	Forget()
	defer Forget()
	placeholder("EMAIL", "kim.reyes@brightwell.io")
	if raceOn {
		t.Skip("-race allocates on its own")
	}
	for _, c := range []struct{ name, data string }{
		{"response.output_text.delta", `{"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"delta":" word","logprobs":[]}`},
		{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" word\n"}}`},
		{"response.function_call_arguments.delta", `{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":0,"delta":" word"}`},
		{"content_block_delta", `{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\": \"b"}}`},
		{"", `{"id":"c","system_fingerprint":"fp_44709d6fcb","choices":[{"index":0,"delta":{"content":" word"}}]}`},
	} {
		ev := []byte("event: " + c.name + "\ndata: " + c.data + "\n\n")
		w := NewWriter(discarded{http.Header{"Content-Type": {"text/event-stream"}}})
		w.Write(ev)
		if n := testenv.AllocsPerRun(300, func() { w.Write(ev) }); n > 0 {
			t.Errorf("%s: %v allocations a piece, want none", bytes.TrimSpace(ev), n)
		}
	}
}

// discarded is a reply nobody reads.
type discarded struct{ h http.Header }

func (d discarded) Header() http.Header         { return d.h }
func (d discarded) Write(p []byte) (int, error) { return len(p), nil }
func (d discarded) WriteHeader(int)             {}
