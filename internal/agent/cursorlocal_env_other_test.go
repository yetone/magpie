//go:build !darwin && !windows

package agent

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

// Cursor Private Inference's key reaches the user's systemd by systemctl's
// environment, not its command line, which every account reads with ps, and
// the environment.d file with it is the user's alone, one there before too.
func TestCursorLocalKeyOnNoCommandLine(t *testing.T) {
	codexHome(t, "", "")
	t.Setenv("MAGPIE_ADDR", "")
	setPort(t, 3591)
	if err := settings.SetLocalKey(true); err != nil {
		t.Fatal(err)
	}
	k := gateway.LocalKey()
	env := cursorLocalEnv(gateway.URL())
	cmd := importUserEnv(env)
	if args := strings.Join(cmd.Args, " "); strings.Contains(args, k) || !strings.HasSuffix(args, "--user import-environment "+strings.Join(cursorLocalVars, " ")) {
		t.Fatalf("systemctl's command line: %s", args)
	}
	for _, n := range cursorLocalVars {
		if !slices.Contains(cmd.Env, n+"="+env[n]) {
			t.Errorf("systemctl isn't given %s", n)
		}
	}
	if err := setUserEnv(env); err != nil {
		t.Fatal(err)
	}
	p := cursorLocalEnvD()
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := setUserEnv(env); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil || !strings.Contains(string(b), cursorLocalVars[1]+"="+env[cursorLocalVars[1]]+"\n") {
		t.Fatalf("%s: %v\n%s", p, err, b)
	}
	if st, err := os.Stat(p); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("%s is %v (%v)", p, st.Mode().Perm(), err)
	}
	// cleared: the file is magpie's alone and goes, whichever are given
	for _, env := range []map[string]string{{cursorLocalVars[0]: "", cursorLocalVars[1]: ""}, {}} {
		if err := setUserEnv(env); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s is still there (%v)", p, err)
		}
	}
}

// What systemd says it has for the variables, among the rest.
func TestCursorLocalSessionRead(t *testing.T) {
	has := systemdEnv("HOME=/home/u\nCURSOR_LOCAL_AGENT_BASE_URL=http://127.0.0.1:3591/v1\nCURSOR_LOCAL_AGENT_API_KEY_OLD=x\n")
	if len(has) != 1 || has[cursorLocalVars[0]] != "http://127.0.0.1:3591/v1" {
		t.Errorf("read %v", has)
	}
}
