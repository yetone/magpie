package settings

import (
	"strings"
	"testing"
)

// The fallbacks every provider goes on to are saved trimmed, in order,
// each once (what each names is checked by settingsapi.Merge, where it
// is set).
func TestFallbackSaved(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	st := Load()
	st.Fallback = []string{" b/m ", "group/g", "", "b/m", "a/m"}
	if err := Save(st); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(Load().Fallback, ","); got != "b/m,group/g,a/m" {
		t.Fatalf("Fallback = %q", got)
	}
}
