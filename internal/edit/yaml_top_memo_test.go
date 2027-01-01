package edit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// gooseLike is a Goose config.yaml of the size a real one has: the
// provider and model three looks read on each window poll, among its
// extensions.
func gooseLike(model string) string {
	var b strings.Builder
	b.WriteString("GOOSE_PROVIDER: magpie\nGOOSE_MODEL: " + model + "\nGOOSE_MODE: smart_approve\n")
	b.WriteString("extensions:\n")
	for _, n := range []string{"developer", "computercontroller", "memory", "jetbrains", "tutorial", "fetch", "github", "context7"} {
		b.WriteString("  " + n + ":\n    enabled: true\n    type: builtin\n    name: " + n + "\n    display_name: " + n + "\n    timeout: 300\n    bundled: true\n    description: the " + n + " extension, with what it does said at some length\n")
	}
	return b.String()
}

// Goose's model is three GetYAMLTop looks on each window poll: an
// unchanged config is parsed once, not on every look, and a change to it
// is read at once.
func TestYAMLTopLookParsesAnUnchangedFileOnce(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(gooseLike("magpie/a")), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	os.Chtimes(p, old, old)
	if v, ok := GetYAMLTop(p, "GOOSE_MODEL"); !ok || v != "magpie/a" {
		t.Fatalf("GOOSE_MODEL = %q, %v", v, ok)
	}
	if _, ok := GetYAMLTop(p, "extensions"); ok {
		t.Fatal("a mapping read as a scalar")
	}
	if n := testenv.AllocsPerRun(50, func() { GetYAMLTop(p, "GOOSE_MODEL") }); n > 4 {
		t.Fatalf("%v allocations to look at an unchanged config", n)
	}
	if err := os.WriteFile(p, []byte(gooseLike("magpie/b")), 0o600); err != nil {
		t.Fatal(err)
	}
	if v, _ := GetYAMLTop(p, "GOOSE_MODEL"); v != "magpie/b" {
		t.Fatalf("after a change, GOOSE_MODEL = %q", v)
	}
	os.WriteFile(p, []byte("GOOSE_MODEL: a\nGOOSE_MODEL: b\n"), 0o600)
	if v, ok := GetYAMLTop(p, "GOOSE_MODEL"); ok {
		t.Fatalf("a config with a key twice read as %q", v)
	}
}
