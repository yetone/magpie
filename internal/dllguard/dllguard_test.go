package dllguard

import (
	"go/parser"
	"go/token"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// The guard imports syscall only, so Go inits it before golang.org/x/sys
// and with that before the window toolkit, whose init loads a DLL.
func TestImportsOnlySyscall(t *testing.T) {
	for _, name := range []string{"dllguard.go", "dllguard_windows.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range f.Imports {
			if i.Path.Value != `"syscall"` {
				t.Errorf("%s imports %s: it would run after what that one needs", name, i.Path.Value)
			}
		}
	}
}
