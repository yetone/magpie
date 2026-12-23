package provider

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/jsonread"
)

// beforeDecode is how codexBody read a body before decodeObject.
func beforeDecode(body []byte) (map[string]any, bool) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil || m == nil {
		return nil, false
	}
	return m, true
}

// jsonCases are bodies the Decoder reads, refuses or reads only in part.
// %u stands for a backslash-u, %x.. for a raw byte.
func jsonCases() []string {
	raw := func(s string) string {
		s = strings.ReplaceAll(s, "%u", `\`+"u")
		for _, b := range []byte{0x00, 0x01, 0x1f, 0x7f, 0x80, 0xbf, 0xc0, 0xc3, 0xe2, 0xed, 0xef, 0xf0, 0xff} {
			s = strings.ReplaceAll(s, fmt.Sprintf("%%x%02x", b), string([]byte{b}))
		}
		return s
	}
	cases := []string{
		``, ` `, `{`, `}`, `{}`, ` {} `, "\t\r\n{}", `{} trailing`, `{}{}`, `{"a":1} {"b"`,
		`null`, `[]`, `[{}]`, `"s"`, `1`, `true`, `{"a":1`, `{"a":}`, `{"a":1,}`, `{,}`,
		`{"a" 1}`, `{"a":1 "b":2}`, `{a:1}`, `{'a':1}`, `{"a":1}}`, `{"a":[1,]}`, `{"a":[,1]}`,
		`{"a":[1 2]}`, `{"a":[}`, `{"a":{]}`, `{"a":1,"a":2}`, `{"a":{"b":1},"a":[1]}`,
		`{"a":null,"a":{}}`, `{"":""}`, `{"a":[[],{},[[]],{"":[]}]}`,
		`{"n":0}`, `{"n":-0}`, `{"n":0.5e+10}`, `{"n":1E-3}`, `{"n":-12.50e07}`, `{"n":01}`,
		`{"n":1.}`, `{"n":.5}`, `{"n":-}`, `{"n":1e}`, `{"n":+1}`, `{"n":1.5E}`, `{"n":1e+}`,
		`{"n":--1}`, `{"n":-01}`, `{"n":123456789012345678901234567890.123456789e-999}`,
		`{"n":0x10}`, `{"n":1_000}`, `{"n":NaN}`, `{"n":Infinity}`, `{"n":1,"m":2.0}`,
		`{"t":true,"f":false,"z":null}`, `{"t":tru}`, `{"t":nul}`, `{"t":True}`, `{"t":falsey}`,
		`{"t":nulll}`, `{"t":t}`,
		raw(`{"s":"\"\\\/\b\f\n\r\t"}`), raw(`{"s":"%u00e9"}`), raw(`{"s":"%uD83D%uDE00"}`),
		raw(`{"s":"%ud83d%ude00 lower"}`), raw(`{"s":"%uD83D"}`), raw(`{"s":"%uD83Dx"}`),
		raw(`{"s":"%uD83D%u0041"}`), raw(`{"s":"%uDE00"}`), raw(`{"s":"%uD83D%uD83D%uDE00"}`),
		raw(`{"s":"%uD83D\n"}`), raw(`{"s":"\'"}`), raw(`{"s":"\x41"}`), raw(`{"s":"%u12"}`),
		raw(`{"s":"%u12G4"}`), raw(`{"s":"%u"}`), raw(`{"s":"\"}`), raw(`{"s":"\`),
		raw(`{"s":"%u0000%u001f%u007f%u2028%u2029%uFFFD%uFEFF"}`), raw(`{"s":"%u003c/script%u003e &amp;"}`),
		raw(`{"s":"a%x01b"}`), raw(`{"s":"a%x00b"}`), raw(`{"s":"a%x1fb"}`), raw(`{"s":"a` + "\t" + `b"}`),
		raw(`{"s":"a%x7fb"}`), raw(`{"s":"%xff"}`), raw(`{"s":"%xc3"}`), raw(`{"s":"%xc3%xa9"}`),
		raw(`{"s":"%xc0%xbf"}`), raw(`{"s":"%xed%xa0%x80"}`), raw(`{"s":"%xe2%x80%xa8"}`),
		raw(`{"s":"%xef%xbf%xbd"}`), raw(`{"s":"%xf0%x9f%x98%x80"}`), raw(`{"s":"%xf0%x9f%x98"}`),
		raw(`{"s":"%x80 then \n and %u00e9 and %xff"}`), raw(`{"s":"%xc3%xa9\t"}`),
		raw(`{"%u006b":"key escaped","k":"plain","%xff":"bad key","\n":"nl"}`),
		raw(`{"k":1,"%u006b":2}`), raw(`%xef%xbb%xbf{}`), raw(`{"a":1}` + "\v"), raw("\v{}"), raw("\f{}"),
		raw(`{"a":"x"%x00}`), raw(`{"a"%x00:1}`),
		`{"model":"gpt-6.2-sol","input":"hi","tools":[{"type":"custom","name":"apply_patch","format":{"type":"grammar","definition":"start: x"}}]}`,
		`{"input":[{"type":"message","role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,AAAA","detail":"auto"}]}],"reasoning":{"effort":"ultra"},"include":[],"service_tier":"fast"}`,
	}
	for _, n := range []int{10, 999, 1000, 1001, 10001} {
		cases = append(cases, `{"a":`+strings.Repeat("[", n-1)+strings.Repeat("]", n-1)+`}`,
			strings.Repeat(`{"a":`, n)+`1`+strings.Repeat(`}`, n))
	}
	return cases
}

// jsonDeep says body nests deeper than decodeObject goes, where it leaves
// the body to the Decoder.
func jsonDeep(body string) bool {
	depth, in := 0, false
	for i := 0; i < len(body); i++ {
		switch c := body[i]; {
		case in && c == '\\':
			i++
		case c == '"':
			in = !in
		case in:
		case c == '{' || c == '[':
			if depth++; depth > jsonread.MaxDepth {
				return true
			}
		case c == '}' || c == ']':
			depth--
		}
	}
	return false
}

func sameDecode(t *testing.T, body string) {
	t.Helper()
	got, ok := decodeObject([]byte(body))
	want, wok := beforeDecode([]byte(body))
	if ok != wok && !(wok && jsonDeep(body)) {
		t.Fatalf("%.300q (%d bytes): decodeObject ok=%v, the Decoder ok=%v", body, len(body), ok, wok)
	}
	if ok && !reflect.DeepEqual(got, want) {
		t.Fatalf("%.300q (%d bytes):\n got %#v\nwant %#v", body, len(body), got, want)
	}
	if ok {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		if !bytes.Equal(g, w) {
			t.Fatalf("%.300q: encodes as %.300q, the Decoder's as %.300q", body, g, w)
		}
	}
}

// decodeObject reads every body as the Decoder (UseNumber) did, refuses
// what it refused, and leaves only bodies nested past jsonread.MaxDepth to it:
// escapes, surrogates, invalid UTF-8, control characters, numbers,
// duplicate names, trailing data, and every truncation of a real body.
func TestDecodeObjectSameAsDecoder(t *testing.T) {
	for _, c := range jsonCases() {
		sameDecode(t, c)
	}
	for _, n := range []int{jsonread.MaxDepth, jsonread.MaxDepth + 1} {
		deep := `{"a":` + strings.Repeat("[", n-1) + strings.Repeat("]", n-1) + `}`
		if _, ok := decodeObject([]byte(deep)); ok != (n == jsonread.MaxDepth) {
			t.Fatalf("depth %d: decodeObject ok=%v", n, ok)
		}
	}
	if _, ok := decodeObject(benchCodexLargeBody(1, 3)); !ok {
		t.Fatal("decodeObject left a real Codex turn to the Decoder")
	}
	for _, body := range append(jsonCases(), string(benchCodexLargeBody(1, 3))) {
		step := 1
		if len(body) > 4096 {
			step = 97
		}
		for n := 0; n < len(body); n += step {
			sameDecode(t, body[:n])
		}
	}
}

// Random edits of real bodies, with the bytes JSON cares about, read the
// same as the Decoder reads them.
func TestDecodeObjectSameAsDecoderEdited(t *testing.T) {
	seeds := jsonCases()
	seeds = append(seeds, string(benchCodexLargeBody(0, 2)))
	alphabet := []byte("{}[]\":,.-+eE0123456789tfnulrsa \t\n\\/bu\x00\x1f\x7f\x80\xc3\xa9\xed\xa0\xff")
	rng := rand.New(rand.NewPCG(8033, 1))
	for range 40000 {
		b := []byte(seeds[rng.IntN(len(seeds))])
		for range 1 + rng.IntN(4) {
			switch i := rng.IntN(len(b) + 1); rng.IntN(3) {
			case 0:
				b = append(b[:i:i], append([]byte{alphabet[rng.IntN(len(alphabet))]}, b[i:]...)...)
			case 1:
				if i < len(b) {
					b = append(b[:i:i], b[i+1:]...)
				}
			default:
				if i < len(b) {
					b[i] = alphabet[rng.IntN(len(alphabet))]
				}
			}
		}
		sameDecode(t, string(b))
	}
}

func FuzzDecodeObject(f *testing.F) {
	for _, c := range jsonCases() {
		f.Add(c)
	}
	f.Fuzz(func(t *testing.T, body string) { sameDecode(t, body) })
}

// codexBody's request, read without the Decoder, goes out byte for byte as
// it did: the map it rewrites is the one the Decoder made.
func TestCodexBodySameAsDecoder(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, body := range append(jsonCases(), string(benchCodexLargeBody(2, 3))) {
		want, ok := beforeDecode([]byte(body))
		if !ok {
			if got := codexBody([]byte(body)); !bytes.Equal(got, []byte(body)) {
				t.Fatalf("%.200q: the Decoder refused it, and codexBody gave %.300q", body, got)
			}
			continue
		}
		if got, w := codexBody([]byte(body)), codexBodyOf(want); !bytes.Equal(got, w) {
			t.Fatalf("%.200q: codexBody %.300q, from the Decoder's map %.300q", body, got, w)
		}
	}
}

// benchCodexLargeBody is a Codex turn as #8033's reporter sent them: ~35
// inline screenshots and a long tool history (from Alchemilla1's
// BenchmarkCodexBodyLarge).
func benchCodexLargeBody(images, pairs int) []byte {
	var sb strings.Builder
	sb.WriteString(`{"model":"gpt-6.2-sol","stream":true,"store":false,"prompt_cache_key":"bench-thread","reasoning":{"effort":"high","summary":"auto"},"include":["reasoning.encrypted_content"],"tools":[{"type":"function","name":"exec","strict":false,"parameters":{"type":"object","properties":{"cmd":{"type":"string"}}}}],"input":[`)
	idx := 0
	var state uint32 = 0x12345678
	for range images {
		img := image.NewRGBA(image.Rect(0, 0, 600, 400))
		half := len(img.Pix) / 2
		for j := 0; j < half; j++ {
			state ^= state << 13
			state ^= state >> 17
			state ^= state << 5
			img.Pix[j] = byte(state)
		}
		var pngBuf bytes.Buffer
		_ = png.Encode(&pngBuf, img)
		b64 := base64.StdEncoding.EncodeToString(pngBuf.Bytes())
		if idx > 0 {
			sb.WriteByte(',')
		}
		fmt.Fprintf(&sb, `{"type":"message","role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,%s","detail":"auto"}]}`, b64)
		idx++
	}
	payload := strings.Repeat("func example() { return 42 }\n", 300)
	for i := range pairs {
		if idx > 0 {
			sb.WriteByte(',')
		}
		fmt.Fprintf(&sb, `{"type":"function_call","call_id":"call_%d","name":"exec","arguments":"{\"cmd\":\"ls\"}"}`, i)
		fmt.Fprintf(&sb, `,{"type":"function_call_output","call_id":"call_%d","output":%q}`, i, payload)
		idx += 2
	}
	sb.WriteString(`]}`)
	return []byte(sb.String())
}

func BenchmarkCodexBodyLarge(b *testing.B) {
	b.Setenv("CODEX_HOME", b.TempDir())
	b.Setenv("XDG_CACHE_HOME", b.TempDir())
	for _, tc := range []struct {
		name          string
		images, pairs int
	}{
		{"text-4mb", 0, 400},
		{"images-24mb", 35, 200},
	} {
		body := benchCodexLargeBody(tc.images, tc.pairs)
		b.Run(tc.name, func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for range b.N {
				if len(codexBody(body)) == 0 {
					b.Fatal("empty body")
				}
			}
		})
		for _, d := range []struct {
			name   string
			decode func([]byte) (map[string]any, bool)
		}{{"now", decodeObject}, {"before", beforeDecode}} {
			b.Run(tc.name+"/decode/"+d.name, func(b *testing.B) {
				b.SetBytes(int64(len(body)))
				b.ReportAllocs()
				for range b.N {
					if _, ok := d.decode(body); !ok {
						b.Fatal("not read")
					}
				}
			})
		}
	}
}
