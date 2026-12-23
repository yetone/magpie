package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// magpie provider agents keeps a provider to the agents named, by name or
// id, says who may use it, and takes no agent it doesn't know, no flag and
// no mix of all and names: none of those changes what is kept.
func TestProviderAgentsCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: "https://example.invalid/v1", Key: "sk-0", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		return captureStdout(t, func() error { return providerCmd(append([]string{"provider", "agents"}, args...)) })
	}
	kept := func() []string {
		p, err := provider.Find("relay")
		if err != nil {
			t.Fatal(err)
		}
		return p.OnlyAgents
	}
	if out, err := run("relay"); err != nil || !strings.Contains(out, "every agent may use it") {
		t.Fatalf("shown: %q %v", out, err)
	}
	if out, err := run("relay", "Claude,", "magpie"); err != nil || !strings.Contains(out, "claude, magpie") || !slices.Equal(kept(), []string{"claude", "magpie"}) {
		t.Fatalf("kept to %v: %q %v", kept(), out, err)
	}
	for _, bad := range [][]string{{"relay", "--help"}, {"relay", "nosuchagent"}, {"relay", "all,codex"}, {"relay", ","}, {"nobody", "claude"}, {}} {
		if _, err := run(bad...); err == nil || !slices.Equal(kept(), []string{"claude", "magpie"}) {
			t.Errorf("%q: %v, kept to %v", bad, err, kept())
		}
	}
	// an agent it is kept from is told that is why its list is empty
	if out, err := captureStdout(t, func() error { return models([]string{"--agent", "codex"}) }); err != nil || !strings.Contains(out, "kept to other agents") {
		t.Errorf("codex's models: %q %v", out, err)
	}
	if out, err := run("relay", "all"); err != nil || len(kept()) != 0 || !strings.Contains(out, "every agent may use it") {
		t.Fatalf("let go: %v %q %v", kept(), out, err)
	}
}
