package redact

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// spotTexts are texts for the rules with spots: this package's own files,
// which are full of what the rules find and of what they turn away, whole and
// by the line, and a great many made of the pieces the patterns are about.
func spotTexts(t *testing.T) []string {
	texts := []string{
		"", ":", "=", "@", "://", "\\", `"`, "key", "key:", ":key", "_KEY=", "a://b:c://d:efgh@h", "a://b://c:ddd@e",
		"http://u:pass@word@host:80/x", "http://u@v:pass@host", "x redis://:root@agent2026@123@11.22.33.44:6379", "u://h:中@x",
		"UI_PASSWORD= UI_TOKEN=t0k3nValue2", "UI_PASSWORD= UI_ADDR=127.0.0.1:39117", "A_KEY= B_KEY= C_KEY=abcdefgh12",
		"token=abcdefgh_password=ijklmnop12", "password: x\nPAssword=hunter22xx\ntOKEN: hunter22xy", "cookie: x\ncOOKIE: abcdefgh12", "{a_KEY:abcdefgh1}{b_KEY:abcdefgh2}", "中_KEY=abcdefgh12 中key=abcdefgh12345678",
		"pa\u017f\u017fword=hunter22xx", "to\u212aen=hunter22xx token=\u212a\u212a\u017f45678", "\u212aey: abcdefgh12345678", "KEY:\\\"abcdefgh12345678",
		"@@a@b.co", "a@b@c.com", "a@b..com", "@2x.jpg", "x@y.z", "a@b.co@c.de", "11138001380001", "+86-13800138000", "86 13800138000",
		"aa:bb:cc:dd:ee:ff:00", "aa:bb:cc-dd-ee-ff", "4111 1111  1111 1111", "GB82 WEST 1234 5698 7654 32 AND MORE",
		"Cookie: a=b; session=0123456789\nauthorization : Bearer abcdefgh\r\n> Proxy-Authorization: Basic YWxhZGRpbjpvcGVu\n",
		"curl -H 'Cookie: abcdefgh12' -H \"Authorization: Bearer x.y.zabcdef\"\n--header='coo\u212aie: abcdefgh12'\nCookie:\nabcdefgh12",
		"{\"cookie\": \"abcdefgh12\",\"b\":1}\n{\\\"cookie\\\": [\\\"abcdefgh12\\\"]}", "x: y Cookie: abcdefgh12", "\nCookie: abcdefgh12", "-H 'cookie:abcdefgh1'",
		"Set-Cookie: sid=0123456789abc; Path=/\r\nset-cookie2 : \u017fid = \"0123456789abc\"\n< SET-COOKIE: a=b\n", "'set-cookie': ['sid=0123456789abc']\n\\\"Set-Cookie2\\\":\\\"s=0123456789abc",
		"privateKey 0x" + strings.Repeat("a1", 32), "wallet key: " + strings.Repeat("0f", 32), "\xff\xfe_KEY=abcdefgh12\xff",
	}
	files, _ := filepath.Glob("*.go")
	more, _ := filepath.Glob("testdata/*.json")
	for _, f := range append(files, more...) {
		if strings.HasPrefix(f, "zz_") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, string(b))
		if strings.HasSuffix(f, "_test.go") {
			texts = append(texts, strings.Split(string(b), "\n")...)
		}
	}
	// headers, as a dump, a command and a dict have them
	for _, pre := range []string{"", "> ", "<\t", "x ", `"`, `\"`, "-H '", "--header=\""} {
		for _, name := range []string{"Cookie", "proxy-authorization", "Set-Cookie", "SET-COOKIE2", "coo\u212aie", "cookies"} {
			for _, mid := range []string{":", " : ", `": "`, `\": [\"`, ":\n"} {
				for _, value := range []string{"sid=0123456789abc", "a=b", "=0123456789", "Bearer abcdefgh12"} {
					one := pre + name + mid + value
					texts = append(texts, one, "a: b\r\n"+one+"; Path=/\r\n"+one+`"`+"\n\n"+one+" "+one)
				}
			}
		}
	}
	// pre-shared keys, by names that end as one's does and by others
	for _, name := range []string{"psk", "PSK", "wifiPsk", "wifi_psk", "WIFI_PSK", "wifi-psk", "upskill", "upsk", "ps\u212a", "psk2", "中psk", "psk."} {
		for _, mid := range []string{"=", ": ", `": "`, `\": \"`, " = '", "=\"", ":\n", "\t=\t"} {
			for _, value := range []string{"hunter22xx", "hunter2", "abcdefgh psk=abcdefgh1"} {
				one := name + mid + value
				texts = append(texts, one, "x"+one, `{"`+one+`", `+one, one+"\n"+one)
			}
		}
	}
	// keys in base58 and base32, a letter short and a letter long
	rnd := rand.New(rand.NewPCG(7, 7))
	for _, of := range []struct{ lead, in string }{{"", b58Alphabet}, {"xprv", b58Alphabet}, {"Zprv", b58Alphabet}, {"S", "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"}} {
		for _, n := range []int{49, 50, 51, 52, 55, 56, 57, 84, 85, 86, 106, 107, 108, 111, 200} {
			for _, end := range []string{"", " ", "0", "O", "l", "/", "_", "\"", "中"} {
				b := []byte(of.lead)
				for range n {
					b = append(b, of.in[rnd.IntN(len(of.in))])
				}
				texts = append(texts, end+string(b)+end, "a "+string(b[:n/2])+end+string(b)+end+string(b))
			}
		}
	}
	parts := []string{
		"token", "key", "KEY", "Key", "kEY", "tOKEN", "PAss", "_KEY", "_PASS", "pass", "word", "secret", "API_", "api-key", "credential", "cookie", "Cookie", "authorization", "set-cookie", "\n", "-H '", "\u017f", "\u212a", "中",
		":", "=", " ", "\t", "\n", `"`, "'", `\"`, "\\", "{", "}", ",", "(", "@", "@", ".", ".com", "://", "http://", "/", "?", "#", "u:", "-", "+", "_",
		"0x", "aa:", "bb-", "GB82", "DE89 ", "WEST", "138", "13800138000", "86", "4111", " 1111", "-1111", "1234", "abcdefgh", "Zz9~!%^&*", "ab", "X", "\r", "\xff",
	}
	r := rand.New(rand.NewPCG(7, 8))
	n := 150_000
	if raceOn {
		n = 10_000
	}
	for range n {
		var b strings.Builder
		// a few pieces only, again and again, so they come together the way
		// a pattern has them
		few := make([]string, 3+r.IntN(7))
		for i := range few {
			few[i] = parts[r.IntN(len(parts))]
		}
		for range 2 + r.IntN(18) {
			b.WriteString(few[r.IntN(len(few))])
		}
		texts = append(texts, b.String())
	}
	return texts
}

// A rule with spots finds in them, one after another, what its pattern finds
// in all of the text: the same matches, at the same places, in the same order.
func TestSpotsFindWhatTheTextHas(t *testing.T) {
	texts := spotTexts(t)
	n := 0
	for i, r := range rules {
		if r.spots == nil {
			continue
		}
		n++
		found, bad := 0, 0
		for _, s := range texts {
			got, want := r.findAll(s), r.findIn(s)
			found += len(want)
			if !slices.EqualFunc(got, want, slices.Equal[[]int]) {
				if bad++; bad < 4 {
					t.Errorf("rule %d %s: %.200q\n got %v\nwant %v", i, r.kind, s, got, want)
				}
			}
			if (len(want) > 0) && !r.can(s) {
				t.Errorf("rule %d %s can't match %.200q, and does", i, r.kind, s)
			}
		}
		if found < 20 && r.kind != "ID_CARD" {
			t.Errorf("rule %d %s: only %d matches looked at", i, r.kind, found)
		}
		t.Logf("rule %d %s: %d matches", i, r.kind, found)
	}
	if n != 21 {
		t.Errorf("%d rules with spots looked at, want 21", n)
	}
}

// A spot is asked for from where the last ended, and each is after the last:
// whatever the text, the search moves on and ends.
func TestSpotsMoveOn(t *testing.T) {
	for i, r := range rules {
		if r.spots == nil {
			continue
		}
		for _, s := range spotTexts(t)[:2000] {
			for at, k := 0, 0; ; k++ {
				a, b := r.spots(s, at)
				if a < 0 {
					break
				}
				if a < at || b <= a || b > len(s) || k > len(s) {
					t.Fatalf("rule %d %s: spot %d-%d after %d in %.100q", i, r.kind, a, b, at, s)
				}
				at = b
			}
		}
	}
}

// The words the rules ask for are had by a text or not the same whether each
// is looked for in it or its threes of bytes are asked first.
func TestTextWordsMissNone(t *testing.T) {
	had, not := 0, 0
	for _, s := range spotTexts(t)[:12_000] {
		var w textWords
		w.read(s)
		lower := lowerASCII(s)
		for i, r := range append(append([]rule{}, rules...), rule{fold: saidWords()}) {
			any, fold := containsAny(s, r.markers), containsAny(lower, r.fold)
			if w.any(r.markers) != any || w.anyFold(r.fold) != fold {
				t.Fatalf("rule %d %s of %.200q: %v and %v, want %v and %v", i, r.kind, s, !any, !fold, any, fold)
			}
			// a word that isn't ASCII, as it is written too
			if as := containsAny(s, r.fold); w.any(r.fold) != as {
				t.Fatalf("rule %d %s of %.200q: %v as written, want %v", i, r.kind, s, !as, as)
			}
			of := slices.DeleteFunc(slices.Clone(r.fold), func(x string) bool { return !strings.Contains(lower, x) })
			if got := w.ofFold(r.fold); !slices.Equal(got, of) {
				t.Fatalf("rule %d %s of %.200q has %q, want %q", i, r.kind, s, got, of)
			}
			if any || fold {
				had++
			} else {
				not++
			}
		}
		if w.lowered() != lower {
			t.Fatalf("%.200q in lower case is %.200q", s, w.lowered())
		}
	}
	if had < 1000 || not < 1000 {
		t.Errorf("%d words had and %d not: too few of one", had, not)
	}
}

// A long text has next to none of the words, and few of them are looked for in
// it: the threes of bytes it has say so for the rest, as its pairs, most of all
// there are, don't.
func TestTextWordsLetFewThrough(t *testing.T) {
	var b strings.Builder
	for _, s := range spotTexts(t)[:12_000] {
		if b.Len() > 64<<10 {
			break
		}
		b.WriteString(s)
		b.WriteByte('\n')
	}
	s := b.String()
	var w textWords
	w.read(s)
	lower := lowerASCII(s)
	words := map[string]bool{}
	for _, r := range append(append([]rule{}, rules...), rule{fold: saidWords()}) {
		for _, x := range r.fold {
			if len(x) > 2 && !strings.Contains(lower, x) {
				words[x] = true
			}
		}
		for _, x := range r.markers {
			if len(x) > 2 && !strings.Contains(lower, lowerASCII(x)) {
				words[x] = true
			}
		}
	}
	through := 0
	for x := range words {
		if w.has.allOf(x) {
			through++
		}
	}
	if len(words) < 50 || through*8 > len(words) {
		t.Errorf("%d of the %d words a text of %d bytes hasn't are looked for in it", through, len(words), len(s))
	}
	t.Logf("%d of %d words, %d bytes", through, len(words), len(s))
}
