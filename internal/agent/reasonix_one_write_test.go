package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
)

// Reasonix's files are written once each: magpie's record and the key
// before config.toml, whose provider takes that key, and config.toml first
// when magpie goes. In between its default named a provider that was gone.
func TestReasonixFilesInOrder(t *testing.T) {
	a, env := reasonixFixture(t, reasonixNativeConfig)
	kind := func(p string) string {
		switch b := filepath.Base(p); {
		case b == "config.toml" || b == ".env":
			return b
		case strings.HasPrefix(b, "reasonix-"):
			return "record"
		}
		return ""
	}
	writes := func(fn func() error) (order []string) {
		t.Helper()
		if err := edit.Filtered(func(p string, data []byte) []byte {
			if k := kind(p); k != "" {
				order = append(order, k)
			}
			return data
		}, fn); err != nil {
			t.Fatal(err)
		}
		return order
	}
	if got := writes(func() error { return a.Apply("model", "magpie/a/pro") }); !slices.Equal(got, []string{"record", ".env", "config.toml"}) {
		t.Errorf("connecting wrote %v", got)
	}
	if a.Check() != "" || a.Field("model").Get() != "magpie/a/pro" {
		t.Fatalf("not connected: %q\n%s", a.Check(), readFile(a.Path))
	}
	if got := writes(func() error { return a.Apply("model", "magpie/a/flash") }); !slices.Equal(got, []string{"record", "config.toml"}) {
		t.Errorf("another model wrote %v", got)
	}
	if got := writes(a.Disconnect); !slices.Equal(got, []string{"config.toml", ".env"}) {
		t.Errorf("Disconnect wrote %v", got)
	}
	if got := readFile(a.Path); got != reasonixNativeConfig {
		t.Errorf("config.toml is\n%s", got)
	}
	if got := readFile(env); strings.Contains(got, reasonixKey) {
		t.Errorf(".env is\n%s", got)
	}
	if left, _ := filepath.Glob(a.files[2]); len(left) != 0 {
		t.Errorf("the record is left: %v", left)
	}
	if err := a.Apply("model", "magpie/a/pro"); err != nil {
		t.Fatal(err)
	}
	if got := writes(func() error { return a.Apply("model", "native/old") }); !slices.Equal(got, []string{"config.toml", ".env"}) {
		t.Errorf("a model of Reasonix's own wrote %v", got)
	}
}

// What another app saves in config.toml while magpie connects stays in it,
// and so does the connect.
func TestReasonixSavedMeanwhileIsKept(t *testing.T) {
	a, _ := reasonixFixture(t, reasonixNativeConfig)
	saved := false
	if err := edit.Filtered(func(p string, data []byte) []byte {
		if !saved && filepath.Base(p) == ".env" {
			saved = true
			if err := os.WriteFile(a.Path, []byte(strings.Replace(reasonixNativeConfig, "theme = 'dark'", "theme = 'light'", 1)), 0o600); err != nil {
				t.Error(err)
			}
		}
		return data
	}, func() error { return a.Apply("model", "magpie/a/pro") }); err != nil {
		t.Fatal(err)
	}
	if got := readFile(a.Path); !saved || !strings.Contains(got, "theme = 'light'") || a.Check() != "" || a.Field("model").Get() != "magpie/a/pro" {
		t.Errorf("saved: %v, Check: %q, config.toml is\n%s", saved, a.Check(), got)
	}
}
