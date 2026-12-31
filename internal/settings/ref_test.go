package settings

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
)

// A request reads the settings some forty times, each a copy of 5 KB out
// of what was kept and a compare of the whole file under one lock. Ref
// gives what is kept itself: the same one to everybody until the file
// says something else, as Shared has it.
func TestRefIsTheOneKeptUntilTheFileChanges(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeRaw(t, `{"proxy":"direct","redactWords":["x"]}`)
	a := Ref()
	b, err := RefChecked()
	if a != b || err != nil || a.Proxy != "direct" {
		t.Fatalf("two copies of one file: %p %p %q %v", a, b, a.Proxy, err)
	}
	if s := Shared(); !reflect.DeepEqual(s, *a) {
		t.Error("Shared says otherwise than Ref")
	}
	writeRaw(t, `{"proxy":"http://127.0.0.1:7890"}`)
	c := Ref()
	if c.Proxy != "http://127.0.0.1:7890" || c.RedactWords != nil {
		t.Errorf("a change isn't read: %q %v", c.Proxy, c.RedactWords)
	}
	if a.Proxy != "direct" || len(a.RedactWords) != 1 {
		t.Errorf("what was given before the change was written over: %q %v", a.Proxy, a.RedactWords)
	}
	// Load's reading of another file in between drops what was kept
	writeRaw(t, `{"proxy":"direct","redactWords":["x","y"]}`)
	Load()
	if d := Ref(); d.Proxy != "direct" || len(d.RedactWords) != 2 {
		t.Errorf("read by Load first: %q %v", d.Proxy, d.RedactWords)
	}
}

// A file written again with what it held, as sync does, is read again and
// says nothing new: Ref's is still the one kept, and the bytes looked up
// from then on are the new ones, whose compare costs nothing.
func TestRefOfAFileWrittenTheSame(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	raw := `{"proxy":"direct","redactWords":["x"]}`
	writeRaw(t, raw)
	a, n := Ref(), Parses()
	was := sharedLast.Load()
	at := time.Now().Add(-time.Hour)
	if err := os.WriteFile(Path(), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(Path(), at, at)
	if b := Ref(); b != a || Parses() != n {
		t.Errorf("the same contents were read as others: %p %p, %d parses", a, b, Parses()-n)
	}
	again, err := filememo.Read("settings", Path(), func(b []byte) ([]byte, error) { return b, nil })
	if err != nil || &again[0] == &was.raw[0] {
		t.Fatalf("the file wasn't read again: %v", err)
	}
	now := sharedLast.Load()
	if &now.raw[0] != &again[0] || !bytes.Equal(now.raw, was.raw) || now.s != a {
		t.Error("what is kept for the bytes read again isn't theirs")
	}
	Ref()
	if sharedLast.Load() != now {
		t.Error("the same bytes are kept anew on each read")
	}
}

// No settings.json is the defaults, one copy of them too, and the text
// size among them the one of now.
func TestRefOfNoFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	orig := DefaultTextSize
	t.Cleanup(func() { DefaultTextSize = orig })
	DefaultTextSize = func() int { return 14 }
	a := Ref()
	b, err := RefChecked()
	if a != b || err != nil || a.TextSize != 14 {
		t.Fatalf("no file: %p %p, text size %d, %v", a, b, a.TextSize, err)
	}
	if !reflect.DeepEqual(*a, unnoted(Load())) {
		t.Error("the defaults aren't Load's")
	}
	DefaultTextSize = func() int { return 16 }
	if c := Ref(); c.TextSize != 16 || a.TextSize != 14 {
		t.Errorf("another default: %d, the one given before %d", c.TextSize, a.TextSize)
	}
}

// A file that doesn't parse is what Load makes of it, with its error, and
// never nil: a caller reads a field of it before it looks at the error.
func TestRefOfABrokenFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeRaw(t, `{"proxy":"direct","allowIPs":["10.0.0.1"]}`)
	Ref()
	writeRaw(t, `{"proxy":"direct","allowIPs":["10.0.0.1"`)
	want, werr := LoadChecked()
	want = unnoted(want)
	if s := Ref(); s == nil || !reflect.DeepEqual(unnoted(*s), want) {
		t.Errorf("Ref of a broken file: %+v", s)
	}
	s, err := RefChecked()
	if s == nil || err == nil || werr == nil || !reflect.DeepEqual(unnoted(*s), want) {
		t.Errorf("RefChecked of a broken file: %v, LoadChecked: %v", err, werr)
	}
}

// Read by many while it is saved, each reading is of one file, whole.
func TestRefWhileTheFileIsSaved(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	save := func(i int) {
		s := Load()
		s.Proxy = fmt.Sprintf("http://127.0.0.1:%d", 7000+i)
		s.RedactWords = []string{s.Proxy}
		if err := Save(s); err != nil {
			t.Error(err)
		}
	}
	save(0)
	done := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				if s := Ref(); len(s.RedactWords) != 1 || s.RedactWords[0] != s.Proxy {
					t.Errorf("half of one file: %q %q", s.Proxy, s.RedactWords)
					return
				}
			}
		})
	}
	for i := range 40 {
		save(i + 1)
	}
	close(done)
	wg.Wait()
	if got := Ref().Proxy; got != "http://127.0.0.1:7040" {
		t.Errorf("after the last save: %q", got)
	}
}

// shares is a call that gives the settings everybody reads.
var shares = regexp.MustCompile(`^(settings\.)?(Ref|RefChecked)$|^(provider\.)?[hH]eldSettings$|^heldSettingsRef$`)

// writesOf are the lines of src that write into settings it was given to
// read: a field of a variable set from one of shares' calls, or of the
// call itself, assigned, counted up or handed out by its address.
func writesOf(t *testing.T, name string, src []byte) (bad []string) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	callName := func(e ast.Expr) string {
		c, ok := e.(*ast.CallExpr)
		if !ok {
			return ""
		}
		switch x := c.Fun.(type) {
		case *ast.Ident:
			return x.Name
		case *ast.SelectorExpr:
			if p, ok := x.X.(*ast.Ident); ok {
				return p.Name + "." + x.Sel.Name
			}
		}
		return ""
	}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		held := map[string]bool{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if a, ok := n.(*ast.AssignStmt); ok && len(a.Rhs) == 1 && shares.MatchString(callName(a.Rhs[0])) {
				if v, ok := a.Lhs[0].(*ast.Ident); ok {
					held[v.Name] = true
				}
			}
			return true
		})
		// into says e is a place inside shared settings: a field, or an
		// element of one, not the variable itself
		into := func(e ast.Expr) bool {
			deep := false
			for {
				switch x := e.(type) {
				case *ast.SelectorExpr:
					e, deep = x.X, true
				case *ast.IndexExpr:
					e, deep = x.X, true
				case *ast.StarExpr:
					e, deep = x.X, true
				case *ast.ParenExpr:
					e = x.X
				case *ast.Ident:
					return deep && held[x.Name]
				default:
					return deep && shares.MatchString(callName(e))
				}
			}
		}
		say := func(n ast.Node) { bad = append(bad, fset.Position(n.Pos()).String()) }
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				for _, l := range x.Lhs {
					if x.Tok != token.DEFINE && into(l) {
						say(x)
					}
				}
			case *ast.IncDecStmt:
				if into(x.X) {
					say(x)
				}
			case *ast.UnaryExpr:
				if x.Op == token.AND && into(x.X) {
					say(x)
				}
			}
			return true
		})
	}
	return bad
}

// What Ref gives is what every request, page and agent reads: a write
// into it would change a setting for everybody, unsaved. Nothing in
// magpie writes through it; one who has something to change takes Load's.
func TestNobodyWritesWhatRefGives(t *testing.T) {
	for _, src := range []string{
		"s := settings.Ref(); s.Proxy = \"\"",
		"s, err := settings.RefChecked(); _ = err; s.Models[\"a\"]++",
		"s := provider.HeldSettings(); f(&s.OTel)",
		"settings.Ref().OTel.Headers[\"k\"] = \"v\"",
		"s := heldSettings(); *s = x",
		"s := heldSettings(); (*s).A, b = 1, 2",
	} {
		if len(writesOf(t, "x.go", []byte("package x\nfunc f() { "+src+" }"))) != 1 {
			t.Errorf("not seen as a write: %s", src)
		}
	}
	for _, src := range []string{
		"s := settings.Ref(); m := s.Models; use(m, s.OTel)",
		"s := settings.Load(); s.Proxy = \"\"",
		"s := *settings.Ref(); s.Proxy = \"\"",
	} {
		if len(writesOf(t, "x.go", []byte("package x\nfunc f() { "+src+" }"))) != 0 {
			t.Errorf("seen as a write: %s", src)
		}
	}
	read := 0
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !bytes.Contains(b, []byte("Ref()")) && !bytes.Contains(b, []byte("RefChecked()")) && !bytes.Contains(b, []byte("eldSettings")) {
			return nil
		}
		read++
		for _, at := range writesOf(t, p, b) {
			t.Errorf("%s writes into the settings everybody reads: change a copy of its own (settings.Load, or s := *settings.Ref() for a field)", at)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read < 20 {
		t.Errorf("only %d files read", read)
	}
}
