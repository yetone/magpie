package agent

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestChecksAreTemplates: whatever is said to be off with an agent, by its
// Check or Outside or as a Drift's Detail, is a newNotice template the page
// has in every language, so neither a new agent nor a new kind of drift can
// bring an English line to a page that isn't in English (#2867). It follows
// what they return and are set to through the helpers, closures, variables
// and errors it comes from. An error of another package, a parse error at
// its line, is shown as it is.
func TestChecksAreTemplates(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	w := &checkWalk{t: t, fset: token.NewFileSet(), funcs: map[string][]*ast.FuncDecl{},
		picks: map[*ast.SelectorExpr]*types.Selection{}, uses: map[*ast.Ident]types.Object{},
		globals: map[string]ast.Expr{}, notices: map[string]string{}, names: map[string]bool{}, seen: map[string]bool{}, said: map[string]token.Pos{}}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(w.fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		w.files = append(w.files, f)
		w.collect(f)
	}
	// which type's method or field a selector is; other packages are left
	// empty, and the type errors that makes don't matter here
	conf := types.Config{Importer: noImports{}, Error: func(error) {}}
	pkg, _ := conf.Check("agent", w.fset, w.files, &types.Info{Selections: w.picks, Uses: w.uses})
	detail, _, _ := types.LookupFieldOrMethod(pkg.Scope().Lookup("Drift").Type(), true, pkg, "Detail")
	checks, details := 0, 0
	for _, f := range w.files {
		ast.Inspect(f, func(n ast.Node) bool {
			var fn, text ast.Expr
			switch n := n.(type) {
			case *ast.KeyValueExpr:
				if k, ok := n.Key.(*ast.Ident); ok {
					switch {
					case sayer(k.Name):
						fn = n.Value
					case w.uses[k] == detail:
						text = n.Value
					}
				}
			case *ast.AssignStmt:
				for i, l := range n.Lhs {
					s, ok := l.(*ast.SelectorExpr)
					switch {
					case !ok || i >= len(n.Rhs):
					case sayer(s.Sel.Name):
						fn = n.Rhs[i]
					case w.picks[s] != nil && w.picks[s].Obj() == detail:
						text = n.Rhs[i]
					}
				}
			}
			if fn != nil {
				checks++
				w.callee(fn, 0)
			}
			if text != nil {
				details++
				w.value(text, 0)
			}
			return true
		})
	}
	if checks < 60 || details < 12 || len(w.said) < 80 {
		t.Fatalf("walked only %d Checks and Outsides, %d details and %d templates", checks, details, len(w.said))
	}
	t.Logf("%d Checks and Outsides, %d details, %d templates", checks, details, len(w.said))
	tables, listed := i18nTables(t)
	for en, pos := range w.said {
		if !slices.Contains(listed, en) {
			t.Errorf("%s: said of an agent that is off, and NOTICES in i18n.js doesn't list it: %s", w.fset.Position(pos), en)
		}
		for lang, table := range tables {
			if table[en] == "" {
				t.Errorf("%s: said of an agent that is off, and it has no %s: %s", w.fset.Position(pos), lang, en)
			}
		}
	}
}

// sayer: an Agent's function whose string is what is off with it.
func sayer(name string) bool { return name == "Check" || name == "Outside" }

// checkWalk follows a returned string back to the templates it is made of.
type checkWalk struct {
	t       *testing.T
	fset    *token.FileSet
	files   []*ast.File
	funcs   map[string][]*ast.FuncDecl
	picks   map[*ast.SelectorExpr]*types.Selection
	uses    map[*ast.Ident]types.Object
	globals map[string]ast.Expr  // the package's variables and constants
	notices map[string]string    // a template by its variable
	names   map[string]bool      // the agents' names
	seen    map[string]bool      // what is followed already
	said    map[string]token.Pos // the templates said, and where
}

// noImports gives the type checker an empty package for each import.
type noImports struct{}

func (noImports) Import(p string) (*types.Package, error) {
	pkg := types.NewPackage(p, path.Base(p))
	pkg.MarkComplete()
	return pkg, nil
}

func (w *checkWalk) collect(f *ast.File) {
	for _, d := range f.Decls {
		if g, ok := d.(*ast.GenDecl); ok {
			for _, s := range g.Specs {
				if v, ok := s.(*ast.ValueSpec); ok && len(v.Values) == len(v.Names) {
					for i, id := range v.Names {
						w.globals[id.Name] = v.Values[i]
					}
				}
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			w.funcs[n.Name.Name] = append(w.funcs[n.Name.Name], n)
		case *ast.ValueSpec:
			for i, v := range n.Values {
				if c, ok := v.(*ast.CallExpr); ok && identIs(c.Fun, "newNotice") {
					w.notices[n.Names[i].Name] = litString(c.Args[0])
				}
			}
		case *ast.KeyValueExpr:
			if identIs(n.Key, "Name") {
				w.names[litString(n.Value)] = true
			}
		}
		return true
	})
}

var (
	checkProse = regexp.MustCompile(`[A-Za-z']+ [A-Za-z']+ [A-Za-z']+`)
	checkWord  = regexp.MustCompile(`[A-Za-z]{2}`)           // of what a sentence is put together from
	checkPiece = regexp.MustCompile(`[A-Za-z']+ [A-Za-z']+`) // of a piece, whose verbs and joined values are words too
)

func identIs(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// litString is the string literal e, "" for anything else.
func litString(e ast.Expr) string {
	if l, ok := e.(*ast.BasicLit); ok && l.Kind == token.STRING {
		s, _ := strconv.Unquote(l.Value)
		return s
	}
	return ""
}

func (w *checkWalk) fail(n ast.Node, what string) {
	w.t.Errorf("%s: %s: what is off with an agent is said by a newNotice template (notice.go), with a translation in i18n.js",
		w.fset.Position(n.Pos()), what)
}

// once is whether this is the first look at n's result i.
func (w *checkWalk) once(n ast.Node, i int) bool {
	k := strconv.Itoa(int(n.Pos())) + "/" + strconv.Itoa(i)
	first := !w.seen[k]
	w.seen[k] = true
	return first
}

// callee follows result i of the function e names or is.
func (w *checkWalk) callee(e ast.Expr, i int) {
	switch e := e.(type) {
	case *ast.FuncLit:
		w.returns(e.Type, e.Body, i)
	case *ast.Ident:
		if e.Obj != nil && e.Obj.Kind == ast.Var {
			w.variable(e, func(x ast.Expr, _ int) { w.callee(x, i) })
			return
		}
		for _, d := range w.funcs[e.Name] {
			w.returns(d.Type, d.Body, i)
		}
	case *ast.SelectorExpr:
		if sayer(e.Sel.Name) {
			return // the agent's own, walked where it is set
		}
		m := w.picks[e]
		for _, d := range w.funcs[e.Sel.Name] {
			if m == nil || m.Obj().Pos() == d.Name.Pos() {
				w.returns(d.Type, d.Body, i)
			}
		}
	case *ast.CallExpr:
		// a function made by another
		if id, ok := e.Fun.(*ast.Ident); ok {
			for _, d := range w.funcs[id.Name] {
				ast.Inspect(d.Body, func(n ast.Node) bool {
					if r, ok := n.(*ast.ReturnStmt); ok && len(r.Results) > 0 {
						w.callee(r.Results[0], i)
					}
					_, lit := n.(*ast.FuncLit)
					return !lit
				})
			}
		}
	}
}

func (w *checkWalk) returns(typ *ast.FuncType, body *ast.BlockStmt, i int) {
	if body == nil || !says(typ, i) || !w.once(body, i) {
		return
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			switch {
			case len(n.Results) == 0: // its named results
				k := 0
				for _, f := range typ.Results.List {
					for _, id := range f.Names {
						if k == i {
							w.value(id, 0)
						}
						k++
					}
				}
			case len(n.Results) > i:
				w.value(n.Results[i], 0)
			default: // return f(), of several results
				w.value(n.Results[0], i)
			}
		}
		return true
	})
}

// says is whether result i of a function is words: a string or an error.
func says(typ *ast.FuncType, i int) bool {
	if typ.Results == nil {
		return false
	}
	for _, f := range typ.Results.List {
		if i -= max(1, len(f.Names)); i < 0 {
			return identIs(f.Type, "string") || identIs(f.Type, "error")
		}
	}
	return false
}

// variable follows everything id is set to.
func (w *checkWalk) variable(id *ast.Ident, follow func(x ast.Expr, i int)) {
	if id.Obj == nil || !w.once(idObj{id.Obj}, 0) {
		return
	}
	same := func(e ast.Expr) bool {
		x, ok := e.(*ast.Ident)
		return ok && x.Obj == id.Obj
	}
	for _, f := range w.files {
		if f.FileStart > id.Pos() || id.Pos() > f.FileEnd {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for i, l := range n.Lhs {
					if !same(l) {
						continue
					}
					if len(n.Rhs) == len(n.Lhs) {
						follow(n.Rhs[i], 0)
					} else {
						follow(n.Rhs[0], i)
					}
				}
			case *ast.ValueSpec:
				for i, l := range n.Names {
					if same(l) && i < len(n.Values) {
						follow(n.Values[i], 0)
					}
				}
			}
			return true
		})
	}
}

// idObj is an ast.Object as a Node, to be seen once.
type idObj struct{ *ast.Object }

func (o idObj) End() token.Pos { return o.Pos() }

// value follows e, or result i of the call e is.
func (w *checkWalk) value(e ast.Expr, i int) {
	switch e := e.(type) {
	case *ast.ParenExpr:
		w.value(e.X, i)
	case *ast.BasicLit:
		if s := strings.TrimSpace(litString(e)); checkWord.MatchString(s) && !w.names[s] {
			w.fail(e, "said in place: "+e.Value)
		}
	case *ast.BinaryExpr:
		w.value(e.X, 0)
		w.value(e.Y, 0)
	case *ast.Ident:
		if e.Obj == nil { // nil, or set in another file
			if v := w.globals[e.Name]; v != nil && w.once(v, 0) {
				w.value(v, 0)
			}
			return
		}
		w.variable(e, w.value)
	case *ast.SelectorExpr:
		w.field(e)
	case *ast.CallExpr:
		w.call(e, i)
	case *ast.CompositeLit: // sentences to be joined
		for _, x := range e.Elts {
			w.value(x, 0)
		}
	default:
		w.fail(e, "can't be followed")
	}
}

// field follows everything the field e is set to.
func (w *checkWalk) field(e *ast.SelectorExpr) {
	pick := w.picks[e]
	if pick == nil {
		return // another package's
	}
	for _, f := range w.madeBy(e.X) {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for i, l := range n.Lhs {
					s, ok := l.(*ast.SelectorExpr)
					if !ok || w.picks[s] == nil || w.picks[s].Obj() != pick.Obj() || !w.once(l, 0) {
						continue
					}
					if len(n.Lhs) == len(n.Rhs) {
						w.value(n.Rhs[i], 0)
					} else {
						w.value(n.Rhs[0], i)
					}
				}
			case *ast.KeyValueExpr:
				if k, ok := n.Key.(*ast.Ident); ok && w.uses[k] == pick.Obj() && w.once(n, 0) {
					w.value(n.Value, 0)
				}
			}
			return true
		})
	}
}

// madeBy is where the struct e was filled in: the function e is the result
// of, else anywhere.
func (w *checkWalk) madeBy(e ast.Expr) (in []ast.Node) {
	if id, ok := e.(*ast.Ident); ok && id.Obj != nil {
		if a, ok := id.Obj.Decl.(*ast.AssignStmt); ok && len(a.Rhs) == 1 {
			e = a.Rhs[0]
		}
	}
	if c, ok := e.(*ast.CallExpr); ok {
		name, at := "", token.NoPos
		switch f := c.Fun.(type) {
		case *ast.Ident:
			name = f.Name
		case *ast.SelectorExpr:
			if name = f.Sel.Name; w.picks[f] != nil {
				at = w.picks[f].Obj().Pos()
			}
		}
		for _, d := range w.funcs[name] {
			if d.Body != nil && (at == token.NoPos || at == d.Name.Pos()) {
				in = append(in, d.Body)
			}
		}
	}
	if in == nil {
		for _, f := range w.files {
			in = append(in, f)
		}
	}
	return in
}

func (w *checkWalk) call(c *ast.CallExpr, i int) {
	// a template handed to a helper that says it, and no English beside it
	for k, a := range c.Args {
		if id, ok := a.(*ast.Ident); ok && w.notices[id.Name] != "" {
			w.said[w.notices[id.Name]] = a.Pos()
		}
		prose := checkProse
		if f, ok := c.Fun.(*ast.SelectorExpr); ok && k == 0 && identIs(f.X, "fmt") {
			prose = checkPiece
		}
		if s := litString(a); prose.MatchString(s) && !w.names[s] {
			w.fail(c.Args[k], "English put in a sentence: "+strconv.Quote(s))
		}
	}
	switch f := c.Fun.(type) {
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok {
			if en := w.notices[id.Name]; en != "" && (f.Sel.Name == "say" || f.Sel.Name == "String") {
				w.said[en] = f.Pos()
				return
			}
			switch id.Name + "." + f.Sel.Name {
			case "errors.New", "strings.TrimSpace", "strings.Join":
				w.value(c.Args[0], 0)
				return
			}
		}
		if f.Sel.Name == "Error" && len(c.Args) == 0 {
			w.value(f.X, 0)
			return
		}
		if id, ok := f.X.(*ast.Ident); ok && id.Obj == nil {
			return // another package's: an error of its own
		}
		w.callee(f, i)
	case *ast.Ident:
		if f.Name == "append" {
			for _, a := range c.Args {
				w.value(a, 0)
			}
			return
		}
		w.callee(f, i)
	case *ast.FuncLit:
		w.callee(f, i)
	}
}
