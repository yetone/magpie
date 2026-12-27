package cssslim

import (
	"io/fs"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestSlim(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"a comment line", "a { b: c }\n/* why */\nd { e: f }\n", "a { b: c }\nd { e: f }\n"},
		{"a comment over lines", "/* one\n   two */\n\n  a {\n\t b: c; /* x */\n  }\n", "a {\nb: c;\n}\n"},
		{"between two characters", ".a/* x */.b/*y*//*z*/.c {}", ".a/**/.b/**/.c {}"},
		{"beside a space", ".a /* x */.b/* y */ .c {}", ".a .b .c {}"},
		{"a licence", "/*! MIT\n  (c) */\na {}", "/*! MIT\n  (c) */\na {}"},
		{"in a string", `a { content: "/* no */  "; b: '\'/*' }`, `a { content: "/* no */  "; b: '\'/*' }`},
		{"a string's end", "a { content: \"x \"\n}", "a { content: \"x \"\n}"},
		{"a line in a string", "a { content: \"x \\\n   y\" }", "a { content: \"x \\\n   y\" }"},
		{"in an address", "a { b: url( data:x,/*y*/ ) /* z */ }", "a { b: url( data:x,/*y*/ )  }"},
		{"a quoted address", `a { b: url("/*") /* z */ }`, `a { b: url("/*")  }`},
		{"a bracket in a quoted address", `a { b: url("x)/* y */") }`, `a { b: url("x)/* y */") }`},
		{"an escape of six digits, then one", ".\\0000312 \n.b {}", ".\\0000312\n.b {}"},
		{"an escaped quote", ".a\\\"/* x */ .b\\'  {}", ".a\\\" .b\\'  {}"},
		{"a wide character", "a { content: \"↓名😀\" }", "a { content: \"\\2193 \\540d \\1f600 \" }"},
		{"before a digit", "a { content: \"·1\" }", "a { content: \"\\b7 1\" }"},
		{"an escaped one", "a { content: \"\\✓\\\\✓\" }", "a { content: \"\\2713 \\\\\\2713 \" }"},
		{"in a name, then a line", ".名\n.b {}", ".\\540d \n.b {}"},
		{"an escape, then a line", ".\\31 \n.b {}", ".\\31 \n.b {}"},
		{"an escape, then a comment", ".\\31 /* x */a {}", ".\\31 /**/a {}"},
		{"Windows lines", "a {\r\n  b: c;\r\n\r\n}\r\n", "a {\nb: c;\n}\n"},
		{"an open comment", "a {}\n/* x", "a {}\n"},
		{"an open string", "a { b: \"x", "a { b: \"x"},
		{"not UTF-8", "a { b: \"\xff\" }", "a { b: \"\xff\" }"},
		{"nothing", "", ""},
	} {
		if got := string(Slim([]byte(c.in))); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestOf(t *testing.T) {
	for name, want := range map[string]bool{
		"app.css": true, "plugins/routing/routing.css": true,
		"vendor/temml/Temml-Local.css": false, "app.js": false, "icons/a.svg": false,
	} {
		if Of(name) != want {
			t.Errorf("Of(%q) = %v", name, !want)
		}
	}
}

var (
	// a comment, or what a comment can't stand in
	piece = regexp.MustCompile(`(?s)/\*.*?\*/|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'`)
	wide  = regexp.MustCompile(`\\([0-9a-f]{2,6}) `)
	space = regexp.MustCompile(`\s+`)
)

// The page's own stylesheets say the same slim: the same text once the
// comments are cut and the escapes read, each run of space for one, in ASCII
// and at least a sixth smaller together.
func TestPageStyles(t *testing.T) {
	tree := os.DirFS("../gui/assets")
	n, was, is := 0, 0, 0
	err := fs.WalkDir(tree, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !Of(p) {
			return err
		}
		src, err := fs.ReadFile(tree, p)
		if err != nil {
			return err
		}
		got := Slim(src)
		n, was, is = n+1, was+len(src), is+len(got)
		for i, c := range got {
			if c > 0x7f {
				t.Errorf("%s: byte %d isn't ASCII", p, i)
				break
			}
		}
		plain := func(s string) string {
			s = piece.ReplaceAllStringFunc(s, func(m string) string {
				if m[0] == '/' {
					return ""
				}
				return m
			})
			return strings.TrimSpace(space.ReplaceAllString(s, " "))
		}
		read := wide.ReplaceAllStringFunc(string(got), func(m string) string {
			r, _ := strconv.ParseInt(m[1:len(m)-1], 16, 32)
			if r < 0x80 {
				return m
			}
			return string(rune(r))
		})
		if a, b := plain(string(src)), plain(read); a != b {
			at := 0
			for at < len(a) && at < len(b) && a[at] == b[at] {
				at++
			}
			t.Errorf("%s reads otherwise at %q", p, a[max(0, at-40):min(len(a), at+40)])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n < 11 {
		t.Fatalf("%d stylesheets", n)
	}
	if is*6 > was*5 {
		t.Errorf("%d bytes of %d are left", is, was)
	}
	t.Logf("%d stylesheets, %d bytes, %d slim", n, was, is)
}
