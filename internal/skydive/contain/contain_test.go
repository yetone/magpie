package contain

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTry(t *testing.T) {
	did := false
	if Try("a test", func() { did = true }) || !did {
		t.Errorf("did %v, or was said to have panicked", did)
	}
	if !Try("a test", func() { panic("on purpose") }) {
		t.Error("a panic isn't said")
	}
}

// loose are the goroutines of a session that recover nothing, by the
// function that starts them, and why nothing in them can panic.
var loose = map[string]string{
	"bridge/channels.go drained": "waits",
	"bridge/ways.go stream":      "closes a connection",
	"driver/driver.go New":       "run has Try do each task",
	"relay/relay.go carry":       "closes a connection",
}

// A session's goroutines are in the gateway's process, and what one panics
// on would end that: each is started by goes or Try, or is named above.
func TestSessionsStartNothingLoose(t *testing.T) {
	name := func(e ast.Expr) string {
		switch x := e.(type) {
		case *ast.Ident:
			return x.Name
		case *ast.SelectorExpr:
			return x.Sel.Name
		}
		return ""
	}
	found, held := map[string]bool{}, 0
	fset := token.NewFileSet()
	for _, pkg := range []string{"bridge", "driver", "ear", "relay"} {
		es, err := os.ReadDir(filepath.Join("..", pkg))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range es {
			if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, filepath.Join("..", pkg, e.Name()), nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				in := pkg + "/" + e.Name() + " " + fd.Name.Name
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					switch x := n.(type) {
					case *ast.GoStmt:
						if by := name(x.Call.Fun); by == "goes" || by == "Try" {
							return true
						}
					case *ast.CallExpr:
						switch by := name(x.Fun); {
						case by == "goes" || by == "Try":
							held++
							return true
						case by != "Go" && by != "AfterFunc":
							return true
						case fd.Name.Name == "goes":
							return true // which has Try do it
						}
					default:
						return true
					}
					found[in] = true
					if loose[in] == "" {
						t.Errorf("%s: %s starts a goroutine whose panic would end magpie: start it with goes", fset.Position(n.Pos()), in)
					}
					return true
				})
			}
		}
	}
	if held < 20 {
		t.Errorf("only %d goroutines found: the look is broken", held)
	}
	for in := range loose {
		if !found[in] {
			t.Errorf("%s is in loose and starts none", in)
		}
	}
}
