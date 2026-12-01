package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
)

func TestDsBotUsageKey(t *testing.T) {
	home, _, _, _ := dsbotSandbox(t)
	a := dsbot(home)
	dir := filepath.Join(home, ".ds-bot")
	env := filepath.Join(dir, ".env")
	creds := filepath.Join(dir, ".credentials.yaml")
	check := func(want string) {
		t.Helper()
		if got, _ := edit.GetEnvFile(env, dshKeyRef); got != "magpie-ds-bot" {
			t.Errorf("DS Bot environment key = %q, want magpie-ds-bot", got)
		}
		if got, _ := edit.GetYAML(creds, "refs."+dshKeyRef); got != want {
			t.Errorf("DS Bot credential = %q, want %q", got, want)
		}
		if got := a.Check(); got != "" {
			t.Errorf("DS Bot wiring check = %q", got)
		}
	}
	if err := a.Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	check("magpie-ds-bot")
	for _, key := range []string{"magpie", "my-remote-key"} {
		if err := edit.SetYAML(creds, edit.KV{Path: "refs." + dshKeyRef, Value: key}); err != nil {
			t.Fatal(err)
		}
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		if key == "magpie" {
			check("magpie-ds-bot")
		} else if got, _ := edit.GetYAML(creds, "refs."+dshKeyRef); got != key {
			t.Fatalf("sync replaced the user's key with %q", got)
		}
	}
	if err := edit.SetYAML(creds, edit.KV{Path: "refs." + dshKeyRef, Value: "magpie-ds-bot"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("model").Set(""); err != nil {
		t.Fatal(err)
	}
	if _, ok := edit.GetYAML(creds, "refs."+dshKeyRef); ok {
		t.Fatal("DS Bot's key outlived disconnect")
	}
	if _, ok := edit.GetEnvFile(env, dshKeyRef); ok {
		t.Fatal("DS Bot's environment key outlived disconnect")
	}
	if _, err := os.Stat(filepath.Join(home, ".dsh", ".credentials.yaml")); !os.IsNotExist(err) {
		t.Fatalf("DS Bot wrote dsh's key store: %v", err)
	}
}
