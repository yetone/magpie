package cli

import (
	"strings"
	"testing"
)

// `magpie accounts import`'s --proxy, --email and --workspace (xjdata on
// X) never take a flag, or nothing, as their value, and a target names
// both; each is refused before any file is read.
func TestImportAccountsTargetFlags(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"codex", "auth.json", "--proxy"}, "--proxy needs a value"},
		{[]string{"codex", "auth.json", "--proxy", "--yes"}, "--proxy needs a value"},
		{[]string{"codex", "auth.json", "--email", "a@example.com"}, "together"},
		{[]string{"codex", "auth.json", "--workspace=ws"}, "together"},
		{[]string{"antigravity", "x.json", "--proxy=direct"}, "codex and claude only"},
	} {
		err := importAccounts(c.args)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%q: %v, want %q", c.args, err, c.want)
		}
	}
}
