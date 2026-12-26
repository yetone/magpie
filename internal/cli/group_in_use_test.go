package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// `magpie group rm` moves the agents on the group as the page does, and
// removes none under a setting that is on one (QingLong-C, #11568).
func TestGroupRmInUse(t *testing.T) {
	groupsHome(t)
	for _, name := range []string{"Pool", "Spare"} {
		if err := provider.SaveGroup(provider.Group{Name: name, Members: []string{"a/m"}}); err != nil {
			t.Fatal(err)
		}
	}
	claude := filepath.Join(os.Getenv("HOME"), ".claude/settings.json")
	if err := os.MkdirAll(filepath.Dir(claude), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claude, []byte(`{"model":"group/pool"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := settings.Load()
	s.Vision = "group/pool"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"group", "rm", "pool"}, {"group", "rm", "spare", "pool"}} {
		if err := groupCmd(args); err == nil || err.Error() != "Pool is used by Image recognition: pick another model there first" {
			t.Errorf("%v: %v", args, err)
		}
	}
	if n := len(storedGroups(t)); n != 2 {
		t.Fatalf("%d groups left after a refusal", n)
	}
	s.Vision = ""
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	out, err := stdoutOf(t, func() error { return groupCmd([]string{"group", "rm", "pool"}) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Claude Code") {
		t.Errorf("the agent moved isn't named:\n%s", out)
	}
	if b, _ := os.ReadFile(claude); strings.Contains(string(b), "group/pool") {
		t.Errorf("still on it: %s", b)
	}
}
