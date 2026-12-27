package redact

import (
	"bytes"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// listRequest is a request whose list named list is these items, over the
// length a request's messages are remembered from.
func listRequest(list string, items ...string) []byte {
	filler := map[string]string{
		"messages": `{"role":"user","content":"@"}`,
		"input":    `{"type":"message","role":"user","content":"@"}`,
		"contents": `{"role":"user","parts":[{"text":"@"}]}`,
	}[list]
	items = append([]string{strings.Replace(filler, "@", strings.Repeat("of the talk ", cleanMin/12), 1)}, items...)
	return []byte(`{"model":"m","system":[{"type":"text","text":"be brief"},{"type":"text","text":"and kind"}],` +
		`"tools":[{"name":"run","description":"runs it"},{"name":"b","description":"another"}],"` + list + `":[` + strings.Join(items, " , ") + `]}`)
}

// pastCases are lists with items whose place the walks go by: arguments,
// tools an item brings, a turn the vendor signed.
func pastCases() map[string][]string {
	call := func(n int) string {
		return `{"role":"assistant","content":[{"type":"tool_use","id":"t` + strconv.Itoa(n) + `","name":"login","input":{"password":"@` + strconv.Itoa(n) + `"}}]}`
	}
	words := func(n int) string { return `{"role":"user","content":"part ` + strconv.Itoa(n) + ` @"}` }
	thought := `{"role":"assistant","content":[{"type":"thinking","thinking":"I see @","signature":"c2ln"}]}`
	own := func(n int) string {
		return `{"type":"function_call","call_id":"c` + strconv.Itoa(n) + `","name":"login","arguments":"{\"password\":\"@` + strconv.Itoa(n) + `\"}"}`
	}
	tools := func(n int) string {
		return `{"type":"additional_tools","tools":[{"type":"function","name":"x` + strconv.Itoa(n) + `","description":"does @"}]}`
	}
	sealed := `{"type":"reasoning","encrypted_content":"c2ln","summary":[{"type":"summary_text","text":"I see @"}]}`
	made := func(n int) string {
		return `{"role":"model","parts":[{"functionCall":{"name":"login","args":{"password":"@` + strconv.Itoa(n) + `"}}}]}`
	}
	signed := `{"role":"model","parts":[{"text":"I see @","thoughtSignature":"c2ln"}]}`
	return map[string][]string{
		"messages": {words(1), call(2), words(3), call(4), thought, call(6), words(7), call(8), words(9), call(10)},
		"input":    {words(1), own(2), tools(3), tools(4), sealed, own(6), tools(7), own(8), tools(9), own(10)},
		"contents": {made(1), made(2), made(3), made(4), signed, made(6), made(7), made(8), made(9), made(10)},
	}
}

// saidIn are the items with what they say in place of each @.
func saidIn(items []string, what func(i int) string) []string {
	out := slices.Clone(items)
	for i := range out {
		out[i] = strings.ReplaceAll(out[i], "@", what(i))
	}
	return out
}

func plainWords(int) string { return "word " }

// The walks of a request don't look in what is known of it, nor look for
// where it ends: with every known part's bytes spoiled they read the rest
// as before.
func TestCleanPartsNotLookedIn(t *testing.T) {
	for list, items := range pastCases() {
		t.Run(list, func(t *testing.T) {
			holdClean(t)
			o := Options{Secrets: true, Route: "vendor"}
			MaskJSON(listRequest(list, saidIn(items, plainWords)...), o)
			// two of them, side by side, say something new
			body := listRequest(list, saidIn(items, func(i int) string {
				if i == len(items)-4 || i == len(items)-3 {
					return "other "
				}
				return "word "
			})...)
			p := cleanOf(body, &o)
			if p == nil {
				t.Fatal("nothing is known of the request")
			}
			// system's, tools', the list's to the new ones and those after;
			// the signed turn is walked for what the vendor signed
			if n, m := len(p.past.runs), len(p.plain.runs); n != 4 || m != 5 {
				t.Fatalf("%d runs of known parts, %d with nothing signed, want 4 and 5", n, m)
			}
			spoiled := func(past partsPast) []byte {
				b := bytes.Clone(body)
				for _, r := range past.runs {
					copy(b[r.start:r.end], bytes.Repeat([]byte("}"), r.end-r.start))
				}
				return b
			}
			ri, ok := scanPast(body, p.plain)
			signed, args, defs := marked(ri, flagSigned), marked(ri, flagArgs), marked(ri, flagDefs)
			if !ok || len(signed) != 1 || len(args) == 0 || (len(defs) == 2) != (list == "input") {
				t.Fatalf("the scan found %d signed, %d arguments, %d definitions, %v", signed, args, defs, ok)
			}
			if ri2, ok := scanPast(spoiled(p.plain), p.plain); !ok || !reflect.DeepEqual(ri2, ri) {
				t.Errorf("the scan looked in what is known: %v, %v; want %v", ri2, ok, ri)
			}
			for _, w := range []struct {
				name          string
				only, exclude uint8
				past          partsPast
			}{
				{"what is said", 0, flagSigned | flagDefs, p.past},
				{"the definitions", flagDefs, flagSigned, p.past},
				{"what is signed", flagSigned, 0, p.plain},
			} {
				read := func(b []byte) (texts []string, ok bool) {
					ok = walkFlags(b, &ri, w.only, w.exclude, walkLog{past: w.past}, func(_ uint8, _, s string) string {
						texts = append(texts, s)
						return s
					})
					return texts, ok
				}
				want, ok := read(body)
				if !ok {
					t.Fatalf("%s: the request isn't walked", w.name)
				}
				if got, ok := read(spoiled(w.past)); !ok || !slices.Equal(got, want) {
					t.Errorf("%s: the walk looked in what is known: %q, %v; want %q", w.name, got, ok, want)
				}
			}
		})
	}
}

// An item after known ones is at its own place in the list: its arguments,
// and the tools it brings, are found there.
func TestCleanPartsKeepTheirPlace(t *testing.T) {
	for list, items := range pastCases() {
		for fresh := range items {
			t.Run(list+"/"+strconv.Itoa(fresh), func(t *testing.T) {
				holdClean(t)
				o := Options{Secrets: true, Personal: true, Route: "vendor"}
				MaskJSON(listRequest(list, saidIn(items, plainWords)...), o)
				body := listRequest(list, saidIn(items, func(i int) string {
					if i == fresh || i == len(items)-1 {
						return "hunter-pass-77 kim.reyes@brightwell.io "
					}
					return "word "
				})...)
				p := cleanOf(body, &o)
				ri, ok := scanPast(body, p.plain)
				if !ok {
					t.Fatal("the request isn't scanned")
				}
				// those of the whole scan at an item walked now
				known := 0
				for _, el := range p.parts {
					if el.known && !el.signed {
						known++
					}
				}
				if known < len(items)-2 {
					t.Fatalf("%d parts known", known)
				}
				of := func(starts []int) (left []int) {
					for _, at := range starts {
						if el := p.partAt(at); el == nil || !el.known || el.signed {
							left = append(left, at)
						}
					}
					return left
				}
				whole := scan(body)
				for _, bit := range []uint8{flagSigned, flagArgs, flagDefs} {
					if got, want := marked(ri, bit), of(marked(whole, bit)); !slices.Equal(got, want) {
						t.Errorf("flag %d found at %d, want %d", bit, got, want)
					}
				}
				out, n := MaskJSON(body, o)
				Forget()
				want, m := maskWhole(body, o)
				if !bytes.Equal(out, want) || n != m {
					t.Errorf("%d masked, want %d as with every item walked:\n%s\nwant\n%s", n, m, out[len(out)-900:], want[len(want)-900:])
				}
				if m == 0 {
					t.Error("nothing is masked with every item walked")
				}
			})
		}
	}
}

// What is known of a member's whole value isn't of the same in a list.
func TestCleanWholeValueNotAnElement(t *testing.T) {
	holdClean(t)
	o := Options{Secrets: true, Route: "vendor"}
	one := longTalk(20)
	MaskJSON(one, o)
	at := bytes.Index(one, []byte(`"system":`)) + len(`"system":`)
	end, ok := (&byteScanner{in: one}).skipValue(at)
	if !ok || one[at] == '[' {
		t.Fatalf("system is %s", one[at:at+20])
	}
	listed := slices.Concat(one[:at], []byte("["), one[at:end], []byte("]"), one[end:])
	for _, c := range []struct {
		name  string
		body  []byte
		known bool
	}{{"as it was", one, true}, {"in a list", listed, false}} {
		p := cleanOf(c.body, &o)
		for _, l := range p.lists {
			if l.name == "system" && p.parts[l.from].known != c.known {
				t.Errorf("%s: known is %v", c.name, !c.known)
			}
		}
	}
}

// marked are where the values with the flag start, in body order.
func marked(ri rootIndex, flag uint8) []int {
	var at []int
	for i, f := range ri.at {
		if f&flag != 0 {
			at = append(at, i)
		}
	}
	slices.Sort(at)
	return at
}
