package gateway

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// uncontained are the goroutines that recover nothing of their own, by the
// function that starts them: how many, and why a panic can't come of what a
// request or a vendor said.
var uncontained = map[string]struct {
	n   int
	why string
}{
	"affinity.go noteSticks":                      {1, "writes magpie's own file"},
	"artifacts_browser.go Recv":                   {1, "sets a deadline"},
	"artifacts_browser.go Send":                   {1, "sets a deadline"},
	"artifacts_browser.go ended":                  {1, "waits for a program"},
	"artifacts_desktop_ask.go desktopAskOp":       {1, "forgets a question not answered"},
	"artifacts_desktop_ask.go holdDesktopWindows": {1, "holds the windows of a page"},
	"artifacts_desktop_kept.go look":              {1, "looks whether a page is gone"},
	"artifacts_desktop_proc.go exec":              {1, "ends a program"},
	"artifacts_repl_mcp.go release":               {1, "ends an idle page"},
	"body_room.go letIn":                          {1, "gives back a count"},
	"browser.go call":                             {1, "closes a socket"},
	"claude_ended.go keepEnded":                   {1, "forgets a run"},
	"claude_persist.go keepBeforeTurn":            {1, "removes a kept session"},
	"claude_subscription.go drain":                {1, "waits"},
	"claude_subscription.go launch":               {1, "waits for Claude Code to end"},
	"claude_subscription.go saidOnEnd":            {1, "waits"},
	"claude_subscription.go shelfTimer":           {1, "forgets a kept session"},
	"claude_subscription.go shelve":               {1, "removes a kept session"},
	"claude_subscription.go shelveStopped":        {1, "removes a kept session"},
	"claude_subscription.go startRun":             {1, "ends a run at its longest"},
	"claude_subscription.go trimShelf":            {1, "removes a kept session"},
	"claude_warmup.go askClaudeTUI":               {1, "writes magpie's own words"},
	"codex_socket_keep.go closeNormally":          {1, "closes a socket"},
	"codex_socket_keep.go codexKeepPut":           {1, "closes an idle socket"},
	"gateway.go ListenAndServe":                   {5, "the gateway's own start and end: nothing of a request's"},
	"idle_memory.go armRelease":                   {1, "gives memory back"},
	"settled_memory.go longLet":                   {1, "gives memory back"},
	"settled_memory.go longRead":                  {1, "gives memory back"},
	"settled_memory.go longWaits":                 {1, "gives memory back"},
	"settled_memory.go settle":                    {1, "gives memory back"},
	"image_mcp.go imageMCPKeepFile":               {1, "removes an image at its hour"},
	"lan_reach.go lanUnreachable":                 {1, "dials an address"},
	"loops.go end":                                {1, "waits"},
	"loops.go endLoops":                           {1, "waits"},
	"offline.go reachesNone":                      {1, "dials an address"},
	"realtime.go end":                             {1, "closes a socket"},
	"realtime.go pipe":                            {4, "two run copy unbroken, two close a socket"},
	"realtime.go stop":                            {1, "closes a socket"},
	"responses_ws.go goingAway":                   {1, "closes a socket"},
	"rules_file.go noteRules":                     {1, "writes magpie's own file"},
	"search_api.go askSearchAPIsTogether":         {1, "gives up on the other search APIs"},
	"serving.go holdServing":                      {1, "takes a lock on a file"},
	"skydive_open.go answer":                      {1, "counts a session that never came"},
	"state_file.go edit":                          {1, "writes magpie's own file"},
	"tls.go newTLSListener":                       {1, "accepts connections; sniff reads them"},
	"unrouted.go watchUnrouted":                   {1, "via holds each"},
	"wsl.go serveWSL":                             {1, "net/http's own server"},
}

// A panic in a goroutine of the gateway's own ends the whole program, and
// every request in flight with it (#11727): each one that is started has a
// recover (contained, brokeAs, brokeOn, unbroken, or a deferred look at
// panicked), or is named above.
func TestGoroutinesAreContained(t *testing.T) {
	es, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	files := map[string]*ast.File{}
	decls := map[string][]*ast.FuncDecl{}
	for _, e := range es {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, n, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files[n] = f
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
				decls[fd.Name.Name] = append(decls[fd.Name.Name], fd)
			}
		}
	}
	name := func(e ast.Expr) string {
		switch x := e.(type) {
		case *ast.Ident:
			return x.Name
		case *ast.SelectorExpr:
			return x.Sel.Name
		}
		return ""
	}
	recovers := map[string]bool{"contained": true, "brokeAs": true, "brokeOn": true, "panicked": true, "recover": true}
	// holds reports whether body defers a recover itself, or only hands
	// its work to one that does.
	var holds func(body *ast.BlockStmt, deep int) bool
	holds = func(body *ast.BlockStmt, deep int) bool {
		if body == nil {
			return false
		}
		for _, st := range body.List {
			d, ok := st.(*ast.DeferStmt)
			if !ok {
				continue
			}
			if recovers[name(d.Call.Fun)] {
				return true
			}
			if lit, ok := d.Call.Fun.(*ast.FuncLit); ok {
				found := false
				ast.Inspect(lit.Body, func(n ast.Node) bool {
					if c, ok := n.(*ast.CallExpr); ok && recovers[name(c.Fun)] {
						found = true
					}
					return !found
				})
				if found {
					return true
				}
			}
		}
		found := false
		ast.Inspect(body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.GoStmt:
				return false
			case *ast.CallExpr:
				if name(x.Fun) == "unbroken" {
					found = true
				}
				if lit, ok := x.Fun.(*ast.FuncLit); ok && holds(lit.Body, deep) {
					found = true
				}
			}
			return !found
		})
		if found || deep == 0 || len(body.List) != 1 {
			return found
		}
		if es, ok := body.List[0].(*ast.ExprStmt); ok {
			if c, ok := es.X.(*ast.CallExpr); ok {
				for _, fd := range decls[name(c.Fun)] {
					if !holds(fd.Body, deep-1) {
						return false
					}
				}
				return len(decls[name(c.Fun)]) > 0
			}
		}
		return false
	}
	held := func(fun ast.Expr) bool {
		if lit, ok := fun.(*ast.FuncLit); ok {
			return holds(lit.Body, 1)
		}
		if recovers[name(fun)] {
			return true // codexKept's contained
		}
		ds := decls[name(fun)]
		for _, fd := range ds {
			if !holds(fd.Body, 1) {
				return false
			}
		}
		return len(ds) > 0
	}
	// ends reports whether fun is a context's cancel, or only calls one.
	ends := func(fun ast.Expr) bool {
		if lit, ok := fun.(*ast.FuncLit); ok && len(lit.Body.List) == 1 {
			if es, ok := lit.Body.List[0].(*ast.ExprStmt); ok {
				if c, ok := es.X.(*ast.CallExpr); ok {
					fun = c.Fun
				}
			}
		}
		id, ok := fun.(*ast.Ident)
		return ok && (id.Name == "cancel" || id.Name == "stop" || id.Name == "release")
	}
	loose := map[string][]string{}
	started := 0
	for file, f := range files {
		for _, d := range f.Decls {
			in := file
			if fd, ok := d.(*ast.FuncDecl); ok {
				in += " " + fd.Name.Name
			}
			ast.Inspect(d, func(n ast.Node) bool {
				var fun ast.Expr
				switch x := n.(type) {
				case *ast.GoStmt:
					fun = x.Call.Fun
				case *ast.CallExpr:
					switch s, _ := x.Fun.(*ast.SelectorExpr); {
					case s == nil:
					case s.Sel.Name == "Go" && len(x.Args) == 1:
						fun = x.Args[0]
					case s.Sel.Name == "AfterFunc" && len(x.Args) == 2:
						fun = x.Args[1]
					}
				}
				if fun == nil {
					return true
				}
				started++
				if ends(fun) {
					return true
				}
				if !held(fun) {
					loose[in] = append(loose[in], fset.Position(n.Pos()).String())
				}
				return true
			})
		}
	}
	if started < 100 {
		t.Fatalf("only %d goroutines found: the look is broken", started)
	}
	for in, at := range loose {
		if a := uncontained[in]; a.n != len(at) {
			t.Errorf("%s starts %d goroutines (%s) that recover no panic of their own, %d are named in uncontained: defer contained(…) in them, or name them with why", in, len(at), strings.Join(at, ", "), a.n)
		}
	}
	for in, a := range uncontained {
		if len(loose[in]) == 0 {
			t.Errorf("%s is in uncontained and starts none that needs it", in)
		}
		if a.why == "" {
			t.Errorf("%s is in uncontained without why", in)
		}
	}
}
