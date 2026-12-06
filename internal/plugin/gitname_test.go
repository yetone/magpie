package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A sync carries another computer's spec, which may pin the same repository
// differently. It still names the installed package (#8847, sabercomo).
func TestGitPluginNamesAcrossSpecs(t *testing.T) {
	const pin = "0123456789012345678901234567890123456789"
	for _, tc := range []struct {
		name, installed, spec, want string
	}{
		{"same spec", "owner/repo", "owner/repo", "fixture-addon"},
		{"local pinned there", "git+file:///tmp/fixture-repo", "git+file:///tmp/fixture-repo#" + pin, "fixture-addon"},
		{"local pinned here", "git+file:///tmp/fixture-repo#" + pin, "git+file:///tmp/fixture-repo", "fixture-addon"},
		{"GitHub pinned there", "sabercomo/magpie-workbuddy-plus", "github:sabercomo/magpie-workbuddy-plus#" + pin, "fixture-addon"},
		{"GitHub pinned here", "github:sabercomo/magpie-workbuddy-plus#" + pin, "sabercomo/magpie-workbuddy-plus", "fixture-addon"},
		{"GitHub equivalent address", "sabercomo/magpie-workbuddy-plus", "git+https://github.com/sabercomo/magpie-workbuddy-plus.git", "fixture-addon"},
		{"GitHub different refs", "github:owner/repo#main", "https://github.com/owner/repo#v1.0.0", "fixture-addon"},
		{"different owner", "owner/repo", "other/repo", "other/repo"},
		{"different host", "gitlab:owner/repo", "github:owner/repo", "github:owner/repo"},
		{"different local path", "git+file:///tmp/fixture-repo", "git+file:///tmp/other-repo", "git+file:///tmp/other-repo"},
		{"local path case matters", "git+file:///tmp/fixture-repo", "git+file:///tmp/Fixture-repo", "git+file:///tmp/Fixture-repo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storeSandbox(t)
			if err := os.MkdirAll(Dir(), 0o700); err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(map[string]any{"dependencies": map[string]string{"fixture-addon": tc.installed}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(Dir(), "package.json"), b, 0o600); err != nil {
				t.Fatal(err)
			}
			if got := Name(tc.spec); got != tc.want {
				t.Fatalf("Name(%q) = %q, want %q (installed as %q)", tc.spec, got, tc.want, tc.installed)
			}
		})
	}
}

func TestGitPluginNamesPreferExactSpecs(t *testing.T) {
	storeSandbox(t)
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	const deps = `{"dependencies":{"fixture-addon":"github:owner/repo#main","another-addon":"github:owner/repo#next"}}`
	if err := os.WriteFile(filepath.Join(Dir(), "package.json"), []byte(deps), 0o600); err != nil {
		t.Fatal(err)
	}
	for spec, want := range map[string]string{
		"github:owner/repo#main": "fixture-addon",
		"github:owner/repo#next": "another-addon",
		"owner/repo#v1.0.0":      "owner/repo#v1.0.0",
	} {
		if got := Name(spec); got != want {
			t.Errorf("Name(%q) = %q, want %q", spec, got, want)
		}
	}
}
