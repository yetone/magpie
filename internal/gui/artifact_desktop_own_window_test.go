//go:build !nogui

package gui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A page's window is changed by its own handle. The window in use may be
// another app's, or magpie's own with a question to the viewer in it, and is
// neither made see-through, moved, nor given a page's icon.
func TestArtifactWindowIsItsPagesOwn(t *testing.T) {
	for _, name := range []string{"artifact_desktop.go", "artifact_desktop_linux.go", "artifact_desktop_gtk3.go", "artifact_desktop_gtk4.go", "artifact_desktop_windows.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.BasicLit:
					s, _ := strconv.Unquote(n.Value)
					if slices.Contains([]string{"wmctrl", "xprop", ":ACTIVE:", "getactivewindow", "windowlower"}, s) {
						t.Errorf("%s: %s works on the window in use by %q", name, fn.Name.Name, s)
					}
				case *ast.Ident:
					// a menu is shown at the pointer, over whatever is in use
					if n.Name == "deskProcGetForegroundWindow" && fn.Name.Name != "ownFrontWindow" && fn.Name.Name != "nativePopupMenu" {
						t.Errorf("%s: %s works on the window in use, whoever's it is", name, fn.Name.Name)
					}
				}
				return true
			})
		}
	}
}

// Where a window on every workspace is over every other one, it is on none
// while a shell asks the viewer something, also when its page asks for it
// just then; after the question it is back.
func TestArtifactWindowEverywhereIsHeld(t *testing.T) {
	was := everywhereOnTop
	defer func() { everywhereOnTop = was }()
	everywhereOnTop = true

	a := &wailsArtifactWindow{}
	is := func(when string, want bool) {
		t.Helper()
		if got := a.isEverywhere(); got != want {
			t.Errorf("%s: everywhere %v, not %v", when, got, want)
		}
	}
	a.SetVisibleOnAllWorkspaces(true)
	is("as its page asked", true)
	a.Hold(true)
	is("under a question", false)
	a.Hold(false)
	is("after it", true)
	a.SetVisibleOnAllWorkspaces(false)
	a.Hold(true)
	a.SetVisibleOnAllWorkspaces(true)
	is("asked for under a question", false)
	a.Hold(false)
	is("after that one", true)

	// on its own a window on every workspace covers nothing
	everywhereOnTop = false
	a.Hold(true)
	is("where it is over no other", true)
}

// A page's window is always seen: one that isn't takes the clicks meant for
// what is under it.
func TestArtifactWindowIsSeen(t *testing.T) {
	for in, want := range map[float64]float64{-1: 0.05, 0: 0.05, 0.01: 0.05, 0.5: 0.5, 1: 1, 7: 1} {
		if got := artifactOpacity(in); got != want {
			t.Errorf("opacity %v is %v, not %v", in, got, want)
		}
	}
	f, err := parser.ParseFile(token.NewFileSet(), "artifact_desktop.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	ast.Inspect(f, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok || !isIdent(c.Fun, "setArtifactWindowOpacity") {
			return true
		}
		calls++
		if by, ok := c.Args[1].(*ast.CallExpr); !ok || !isIdent(by.Fun, "artifactOpacity") {
			t.Error("a page's opacity goes to its window as it is")
		}
		return true
	})
	if calls == 0 {
		t.Error("no opacity is set: did it move?")
	}
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

// Every system's hooks take a shortcut's parts in the order they are given:
// they are strings, so the compiler takes them in any. On Windows the page's
// handle was read as the keys, and no shortcut was ever set.
func TestShortcutHooksTakeOneOrder(t *testing.T) {
	want := []string{"artID", "handleID", "accel"}
	for _, name := range []string{"artifact_desktop_darwin.go", "artifact_desktop_linux.go", "artifact_desktop_windows.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == "nativeRegisterShortcut" {
				for _, p := range fn.Type.Params.List {
					for _, n := range p.Names {
						got = append(got, strings.TrimSuffix(n.Name, "erator"))
					}
				}
			}
		}
		if len(got) < 3 || !slices.Equal(got[:3], want) {
			t.Errorf("%s takes %v, not %v first", name, got, want)
		}
	}
}
