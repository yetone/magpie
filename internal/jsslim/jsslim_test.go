package jsslim

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"testing"

	"github.com/MoeForge/moejs"

	"github.com/yetone/magpie/internal/jsascii"
)

func TestSlim(t *testing.T) {
	for _, c := range [][2]string{
		{"", ""},
		{"a();\n", "a();\n"},
		{"// one\na();  // two\n\tb();\t\n", "\na();\nb();\n"},
		{"if (a) {\n  b();\n}", "if (a) {\nb();\n}"},
		{"a(); // the end", "a();"},
		// Between two words, or two signs, a comment is a space.
		{"typeof/**/a", "typeof a"},
		{"a+/* x */+b", "a+ +b"},
		{"a /* x */ + b", "a  + b"},
		// One over lines is as many line breaks, where one ends a statement.
		{"a\n/* x\n   y */\nb", "a\n\n\nb"},
		{"a() /* x\n * y\n\n * z */ + b", "a()\n\n\n+ b"},
		{"function f() { return /*\n*/ 1 }", "function f() { return\n1 }"},
		{"a() /* x\ny */ b()", "a()\nb()"},
		// What only looks like a comment, or like an indent.
		{`a("// x", '/* y */', "\"// z", '\'/*');`, `a("// x", '/* y */', "\"// z", '\'/*');`},
		{"a(\"x\\\n   y\");", "a(\"x\\\n   y\");"},
		{"a(`// x\n   /* y */  \n  ${ /* z */ b } // w`);", "a(`// x\n   /* y */  \n  ${  b } // w`);"},
		{"a(`${`\n  // x ${b}`}\n  `); // y", "a(`${`\n  // x ${b}`}\n  `);"},
		{`a = /[/*]"\/\/ '/g; // x`, `a = /[/*]"\/\/ '/g;`},
		{"a = b / c; // x / y", "a = b / c;"},
		{"a = b /c/ d /* / */;", "a = b /c/ d ;"},
		// A file with Windows' line ends.
		{"  a(); // x\r\n  b();\r\n", "a();\nb();\r\n"},
		// A module.
		{"import a from \"./a.js\"; // x\n  export const b = a;", "import a from \"./a.js\";\nexport const b = a;"},
	} {
		src := []byte(c[0])
		got, err := Slim("t.js", src)
		if err != nil || string(got) != c[1] {
			t.Errorf("Slim(%q) = %q, %v, want %q", c[0], got, err, c[1])
		}
		if string(src) != c[0] {
			t.Errorf("Slim changed what it was given: %q is now %q", c[0], src)
		}
	}
}

// A script that would read otherwise is refused: a comment ends at a lone
// carriage return too, and what follows it is code.
func TestSlimRefusesAnotherScript(t *testing.T) {
	if got, err := Slim("t.js", []byte("a();\n// x\rb();\n")); !errors.Is(err, ErrChanged) {
		t.Errorf("a script that lost a statement: %q, %v", got, err)
	}
	if got, err := Slim("t.js", []byte("a(\n// x\rb);\n")); !errors.Is(err, ErrChanged) {
		t.Errorf("a script that lost its end: %q, %v", got, err)
	}
	if got, err := Slim("t.js", []byte("a(;")); err == nil || errors.Is(err, ErrChanged) {
		t.Errorf("a script that doesn't parse: %q, %v", got, err)
	}
}

// What a script says without its comments is what it said.
func TestSlimmedScriptSaysTheSame(t *testing.T) {
	const script = `(() => {
  // a comment with "a quote and a ` + "`" + `
  const a = 8, b = 2, g = 1; /* and /another/ */
  const none = () => { return /* over
    lines */ 5 }
  const o = {
    "// key": 1,   // a key
    s: 'it\'s /* not */ one',
  };
  let n = 0
  /* a break that ends a statement
  */ n++
  return JSON.stringify([
    a /b/ g, "http://x/*", /\/\/ "[/*]/.source, o, n, none() === undefined,
    ` + "`  two  \n    lines // ${ /* in */ `in /* ${a}`\n      }\n  `" + `,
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
	out, err := Slim("t.js", []byte(script))
	if err != nil {
		t.Fatal(err)
	}
	was, now := run(script), run(string(out))
	if was != now {
		t.Errorf("the script says\n%s\nand slimmed\n%s", was, now)
	}
	const want = `[4,"http://x/*","\\/\\/ \"[/*]",{"// key":1,"s":"it's /* not */ one"},1,true,"  two  \n    lines // in /* 8\n  "]`
	if was != want {
		t.Errorf("the script says\n%s\nwant\n%s", was, want)
	}
}

// Every script a release packs slims: it reads as the same script (Slim
// says so itself), each statement stays on its line, no comment is left for
// a second pass, and together they are a fifth smaller at least.
func TestPageScriptsSlim(t *testing.T) {
	tree := os.DirFS("../gui/assets")
	n, was, now := 0, 0, 0
	err := fs.WalkDir(tree, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || !jsascii.Of(p) {
			return err
		}
		src, err := fs.ReadFile(tree, p)
		if err != nil {
			return err
		}
		out, err := Slim(p, src)
		if err != nil {
			t.Error(err)
			return nil
		}
		if a, b := bytes.Count(src, []byte("\n")), bytes.Count(out, []byte("\n")); a != b {
			t.Errorf("%s: %d lines of %d", p, b, a)
		}
		if again, err := Slim(p, out); err != nil || !bytes.Equal(again, out) {
			t.Errorf("%s: a second pass takes %d bytes more (%v)", p, len(out)-len(again), err)
		}
		n, was, now = n+1, was+len(src), now+len(out)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n < 200 || now > was*4/5 {
		t.Errorf("%d scripts, %d bytes of %d", n, now, was)
	}
	t.Logf("%d scripts, %d bytes of %d", n, now, was)
}
