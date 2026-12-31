package gui

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// refusers are the functions a provider's Save, and its keys', is refused
// by; a method by its type's name too.
var refusers = map[string][]string{
	"../provider": {"save", "Vertex.check", "Provider.checkAddresses", "checkAccountProxies", "CertPath", "CheckQueue", "CheckRPM", "CheckWindow",
		"CheckSessions", "PriceRateOK", "TopUpRateOK", "RateReadHoursOK", "KeyPriceRateOK", "KeyRateFactorOK",
		"CheckRateWindows", "ExtraBodyOK", "ReplyHeadersOK", "RequestHeadersOK", "displayNameFor", "Rename", "AddKey", "AddKeys"},
	"../settings":  {"CheckProxy", "CheckProxyIn", "RetryRulesOK", "ParseCodes"},
	"../netproxy":  {"CheckClientCert", "caPool", "CheckResolve", "checkName", "checkPlace"},
	"../gui":       {"limitOf", "queueOf", "priceRateOf", "topUpRateOf", "rateReadHoursOf", "rateWindowsOf"},
	"../gui: save": nil, // the "save" of the providers' handler
}

// refusalVars are the reasons kept in a variable.
var refusalVars = []string{"errAutoID", "ErrDisplayNameTaken"}

// neverTyped are the refusals of a value the editor can't send: its own
// controls give a number, a list or one of the names. They answer a
// request written by hand, in English like the rest of the API.
var neverTyped = []string{
	"~ must be a whole number, not ~",
	"the ~ must be a whole number, not ~",
	"a price rate is a number, like 0.8, not ~",
	"a top-up rate is a number, like 0.07, not ~",
	"rates are read every whole number of hours, like 3, not ~",
	"rate windows are a list of windows, not ~",
	"an API is chat, responses, anthropic or gemini, not \"~\"",
	"socket=auto|on|off|default, not \"~\"",
	"streamOff and streamOnly cannot both be set",
}

// joins only put a name before a reason or a value after it.
var joins = []string{"~", "~, not ~", "~, not ~ (key ~)", "~, not ~ (~)"}

// Every reason a provider can't be saved for reads in the reader's language
// (tRefusal): each is one of i18n.js's REFUSALS, each of those has its
// translation in every language with the same slots, and none is listed that
// Go no longer says.
func TestEveryRefusalIsTranslated(t *testing.T) {
	b, err := os.ReadFile("assets/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	_, rest, ok := strings.Cut(src, "\nconst REFUSALS = [\n")
	if !ok {
		t.Fatal("no REFUSALS in i18n.js")
	}
	rest, _, _ = strings.Cut(rest, "\n];")
	slot := regexp.MustCompile(`\{\w+\}`)
	list := map[string]bool{} // each as Go's skeleton → whether Go says it
	for _, l := range strings.Split(rest, "\n") {
		var s string
		if err := json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimSpace(l), ",")), &s); err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		list[slot.ReplaceAllString(s, "~")] = false
		langs := 0
		for _, m := range regexp.MustCompile(`(?m)^    `+regexp.QuoteMeta(quoteJS(t, s))+`: (".*"),$`).FindAllStringSubmatch(src, -1) {
			langs++
			var w string
			if err := json.Unmarshal([]byte(m[1]), &w); err != nil {
				t.Fatalf("%s: %v", m[1], err)
			}
			a, b := slot.FindAllString(s, -1), slot.FindAllString(w, -1)
			slices.Sort(a)
			slices.Sort(b)
			if !slices.Equal(a, b) {
				t.Errorf("%q has slots %v, the English %v", w, b, a)
			}
		}
		if langs != 5 {
			t.Errorf("%q is said in %d of 5 languages", s, langs)
		}
	}

	said := 0
	for _, lit := range refusalsInGo(t) {
		if slices.Contains(joins, lit) || slices.Contains(neverTyped, lit) {
			continue
		}
		said++
		// what a slot of Go's holds may be written out in the list
		// ("accounts at once"), and a value joined after it
		re := regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(lit), "~", ".+") + `(, not ~( \(~\))?)?$`)
		found := false
		for s := range list {
			if re.MatchString(s) {
				list[s], found = true, true
			}
		}
		if !found {
			t.Errorf("not in i18n.js's REFUSALS, so it reads in English in every window: %q", lit)
		}
	}
	if said < 80 {
		t.Errorf("only %d refusals read from Go", said)
	}
	for s, ok := range list {
		if !ok {
			t.Errorf("REFUSALS lists %q, which Go doesn't say", s)
		}
	}
}

func quoteJS(t *testing.T, s string) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(s); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(b.String())
}

// refusalsInGo is every reason the refusers write, its values as "~" and
// the names it starts with ("~: resolve: ") taken off.
func refusalsInGo(t *testing.T) []string {
	verb := regexp.MustCompile(`%[a-z]`)
	head := regexp.MustCompile(`^("?~"?|resolve|dns): `)
	var out []string
	add := func(s string) {
		s = verb.ReplaceAllString(strings.ReplaceAll(s, "%q", `"~"`), "~")
		for {
			short := head.ReplaceAllString(s, "")
			if short == s {
				break
			}
			s = short
		}
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for at, names := range refusers {
		dir, inCase, _ := strings.Cut(at, ": ")
		fset := token.NewFileSet()
		pkgs, err := parser.ParseDir(fset, dir, func(f os.FileInfo) bool { return !strings.HasSuffix(f.Name(), "_test.go") }, 0)
		if err != nil {
			t.Fatal(err)
		}
		left := slices.Clone(names)
		for _, p := range pkgs {
			for _, f := range p.Files {
				ast.Inspect(f, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.FuncDecl:
						name := n.Name.Name
						if n.Recv != nil {
							on := n.Recv.List[0].Type
							if p, ok := on.(*ast.StarExpr); ok {
								on = p.X
							}
							if id, ok := on.(*ast.Ident); ok {
								name = id.Name + "." + name
							}
						}
						if slices.Contains(names, name) {
							left = slices.DeleteFunc(left, func(s string) bool { return s == name })
							texts(n.Body, add)
						}
					case *ast.ValueSpec:
						if slices.Contains(refusalVars, n.Names[0].Name) {
							texts(n, add)
						}
					case *ast.CaseClause:
						if inCase != "" && len(n.List) == 1 && litOf(n.List[0]) == inCase && len(n.Body) > 50 {
							inCase = ""
							for _, s := range n.Body {
								texts(s, add)
							}
						}
					}
					return true
				})
			}
		}
		if len(left) > 0 || inCase != "" {
			t.Errorf("%s: %v aren't there to read their refusals", at, append(left, inCase))
		}
	}
	return out
}

// texts gives add each text n makes into an error, or returns.
func texts(n ast.Node, add func(string)) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if f, ok := n.Fun.(*ast.SelectorExpr); ok && len(n.Args) > 0 && slices.Contains([]string{"New", "Errorf", "Sprintf"}, f.Sel.Name) {
				if x, ok := f.X.(*ast.Ident); ok && (x.Name == "errors" || x.Name == "fmt") {
					add(litOf(n.Args[0]))
				}
			}
		case *ast.ReturnStmt:
			for _, r := range n.Results {
				if s := litOf(r); strings.Contains(s, " ") {
					add(s)
				}
			}
		}
		return true
	})
}

// litOf is the text of a string literal, or of several joined with values
// ("~"); "" for anything else.
func litOf(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			s, _ := strconv.Unquote(e.Value)
			return s
		}
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return ""
		}
		x, y := litOf(e.X), litOf(e.Y)
		if x == "" && y == "" {
			return ""
		}
		return orSlot(x) + orSlot(y)
	}
	return ""
}

func orSlot(s string) string {
	if s == "" {
		return "~"
	}
	return s
}
