package jsascii

import (
	"bytes"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/MoeForge/moejs"
)

func TestEscape(t *testing.T) {
	for _, c := range [][2]string{
		{"", ""},
		{`t("Saved")`, `t("Saved")`},
		{`"a → b…"`, `"a \u2192 b\u2026"`},
		{`"é"`, `"\u00e9"`},
		{`"路由"`, `"\u8def\u7531"`},
		{`"😀x"`, `"\ud83d\ude00x"`},
		{`"\é"`, `"\u00e9"`},
		{`"\\é"`, `"\\\u00e9"`},
		{`"\\\é"`, `"\\\u00e9"`},
		{"\"\x7f\"", "\"\x7f\""},
		{"\"\u0080\uffff\"", `"\u0080\uffff"`},
		{"\"\xff…\"", "\"\xff\\u2026\""},
		{"…", `\u2026`},
	} {
		src := []byte(c[0])
		if got := string(Escape(src)); got != c[1] {
			t.Errorf("Escape(%q) = %q, want %q", c[0], got, c[1])
		}
		if string(src) != c[0] {
			t.Errorf("Escape changed what it was given: %q is now %q", c[0], src)
		}
	}
}

// What an escaped script says is what it said, where a character can stand:
// strings of each kind, a template beside its values, regular expressions
// with and without the u flag, a class and a range in one, an object's key,
// a name.
func TestEscapedScriptSaysTheSame(t *testing.T) {
	const script = `(() => {
  // a comment's … stays a comment
  const größe = 3, n = 7, o = { "用量": 1, länge: 2 };
  return JSON.stringify([
    "a → b…", '"é"', ` + "`${n} · ${größe}×\\`😀\\``" + `, "\é\\é\\\é", "😀".length, [..."😀é"].length,
    "x…y…z".split(/…/), "中文abc".replace(/[一-鿿]+/g, "#"), /^😀$/u.test("😀"), /^[😀é]$/u.test("😀"),
    /😀/.test("a😀"), /\·/.test("·"), new RegExp(/•+/.source + "$").test("a••"), o["用量"], o.länge, Object.keys(o),
  ]);
})()`
	run := func(src string) string {
		s, err := moejs.CompileScript("t.js", src)
		if err != nil {
			t.Fatalf("%v\n%s", err, src)
		}
		rt := moejs.NewRuntime(moejs.Options{})
		v, err := rt.RunScript(s)
		if err != nil {
			t.Fatalf("%v\n%s", err, src)
		}
		said, err := rt.ToGo(v)
		if err != nil {
			t.Fatal(err)
		}
		return said.(string)
	}
	out := string(Escape([]byte(script)))
	if at := strings.IndexFunc(out, func(r rune) bool { return r > 0x7f }); at >= 0 {
		t.Fatalf("still not ASCII at %d: %q", at, out[at:min(at+20, len(out))])
	}
	was, now := run(script), run(out)
	if was != now {
		t.Errorf("the script says\n%s\nand escaped\n%s", was, now)
	}
	if !strings.Contains(was, "·") || !strings.Contains(was, "😀") {
		t.Errorf("the script said too little to compare: %s", was)
	}
}

// Every script packed as ASCII is ASCII then, still parses (a character
// only an escape can't stand for, a space of another kind between two
// words, doesn't), and none reads its own source, where an escape would
// show.
func TestPageScriptsAsASCII(t *testing.T) {
	tree := os.DirFS("../gui/assets")
	n, changed := 0, 0
	err := fs.WalkDir(tree, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || !Of(p) {
			return err
		}
		src, err := fs.ReadFile(tree, p)
		if err != nil {
			return err
		}
		n++
		out := Escape(src)
		for i, c := range out {
			if c > 0x7f {
				t.Errorf("%s isn't UTF-8 at byte %d", p, i)
				break
			}
		}
		for _, raw := range []string{"String.raw", ".raw[", ".raw.", "{ raw }"} {
			if bytes.Contains(src, []byte(raw)) {
				t.Errorf("%s has %q: a packed script's characters are escapes there (jsascii.Escape)", p, raw)
			}
		}
		if bytes.Equal(out, src) {
			return nil
		}
		changed++
		if _, err := moejs.CompileScript(p, string(out)); err != nil {
			if _, err := moejs.Compile(p, string(out)); err != nil {
				t.Errorf("%s as ASCII doesn't parse: %v", p, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n < 150 || changed < 100 {
		t.Errorf("read %d scripts, %d with a character to escape", n, changed)
	}
}

func TestOf(t *testing.T) {
	for name, want := range map[string]bool{
		"app.js": true, "plugins/routing/client.js": true, "vendor.js": true,
		"i18n.js": false, "plugins/routing/i18n.js": false, "vendor/temml/temml.min.js": false,
		"app.css": false, "index.html": false, "icons/x.svg": false, "js": false,
	} {
		if Of(name) != want {
			t.Errorf("Of(%q) = %v", name, !want)
		}
	}
}
