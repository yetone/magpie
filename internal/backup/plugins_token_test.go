package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// A git plugin's token, typed as its address's user name and kept by a
// magpie before #8194, is left out both ways: a backup or a sync's file
// made there opens without it, so it is never installed, kept or sent
// on with it, and one made here never carries it.
func TestPluginTokenNotCarried(t *testing.T) {
	home(t)
	const token = "ghpQwErTyTokenZz"
	old := "git+https://" + token + "@git.example.test/team/plug.git"
	const clean = "git+https://git.example.test/team/plug.git"
	ps := []plugin.Entry{{Spec: old, Off: true}, {Spec: "@scope/x@1.0.0"}}
	data, err := Seal(Bundle{Plugins: &ps}, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Open(data, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if b.Plugins == nil || len(*b.Plugins) != 2 || (*b.Plugins)[0].Spec != clean || !(*b.Plugins)[0].Off || (*b.Plugins)[1].Spec != "@scope/x@1.0.0" {
		t.Fatalf("opened as %+v", b.Plugins)
	}

	list := plugin.ListPath()
	if err := os.MkdirAll(filepath.Dir(list), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(list, []byte(`{"plugins":[{"spec":"`+old+`"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Collect(true, "test")
	if err != nil || c.Plugins == nil || len(*c.Plugins) != 1 || (*c.Plugins)[0].Spec != clean {
		t.Fatalf("collected %+v, %v", c.Plugins, err)
	}
	sealed, err := Seal(c, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	again, err := Open(sealed, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range *again.Plugins {
		if strings.Contains(e.Spec, token) {
			t.Fatalf("carried %q", e.Spec)
		}
	}
}
