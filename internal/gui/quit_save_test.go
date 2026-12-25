package gui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
	"time"
)

// A quit writes the sessions index still waiting to be saved: a Mac's
// never comes back to main, where the CLI writes it. A magpie that handed
// over to a new one leaves it be: the new one's may be newer.
func TestQuitSavesSessions(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "app.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	calls := map[string]int{} // a call of OnShutdown's own statements: its place
	handed := -1
	ast.Inspect(f, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "OnShutdown" {
			return true
		}
		for i, stmt := range kv.Value.(*ast.FuncLit).Body.List {
			switch s := stmt.(type) {
			case *ast.IfStmt:
				handed = i
			case *ast.ExprStmt:
				if call, ok := s.X.(*ast.CallExpr); ok {
					if name, ok := call.Fun.(*ast.Ident); ok {
						calls[name.Name] = i
					}
				}
			}
		}
		return false
	})
	at, ok := calls["saveSessionsOnQuit"]
	if !ok {
		t.Fatal("quitting doesn't save the sessions index")
	}
	if handed < 0 || at < handed {
		t.Fatal("a magpie that handed over saves its older index over the new one's")
	}

	old, oldWait := sessionsSaved, quitSave
	t.Cleanup(func() { sessionsSaved, quitSave = old, oldWait })
	saved := false
	sessionsSaved = func() { saved = true }
	saveSessionsOnQuit()
	if !saved {
		t.Fatal("saveSessionsOnQuit saved nothing")
	}

	// a disk that takes for ever doesn't hold the quit
	release, ended := make(chan struct{}), make(chan struct{})
	quitSave = 20 * time.Millisecond
	sessionsSaved = func() { <-release; close(ended) }
	quit := make(chan struct{})
	go func() { saveSessionsOnQuit(); close(quit) }()
	select {
	case <-quit:
	case <-time.After(20 * time.Second):
		t.Error("a save that doesn't end holds the quit")
	}
	close(release)
	<-ended
	<-quit
}
