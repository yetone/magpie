package gateway

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
)

// Every reason a try fails or an account rests for, and every one leftWhy
// gives, has words: a new one without them would be told by its code.
func TestEveryReasonHasWords(t *testing.T) {
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fails, lefts := 0, 0
	for _, e := range files {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), e.Name(), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.GenDecl:
				if n.Tok != token.CONST {
					return true
				}
				for _, spec := range n.Specs {
					v := spec.(*ast.ValueSpec)
					for i, name := range v.Names {
						if i >= len(v.Values) || !strings.HasPrefix(name.Name, "fail") {
							continue
						}
						if code, ok := quotedIn(v.Values[i]); ok {
							fails++
							if failWords()[code] == "" {
								t.Errorf("%s (%q in %s) has no words in failWords", name.Name, code, e.Name())
							}
						}
					}
				}
			case *ast.FuncDecl:
				if n.Name.Name != "leftWhy" {
					return true
				}
				ast.Inspect(n, func(n ast.Node) bool {
					if r, ok := n.(*ast.ReturnStmt); ok {
						if code, ok := quotedIn(r.Results[0]); ok {
							lefts++
							if leftWords()[code] == "" {
								t.Errorf("leftWhy's %q has no words in leftWords", code)
							}
						}
					}
					return true
				})
			}
			return true
		})
	}
	if fails < 25 || lefts < 10 {
		t.Fatalf("found %d and %d reasons: the test no longer sees them", fails, lefts)
	}
}

func quotedIn(e ast.Expr) (string, bool) {
	l, ok := e.(*ast.BasicLit)
	if !ok || l.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(l.Value)
	return s, err == nil
}
