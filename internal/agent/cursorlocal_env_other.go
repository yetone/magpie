//go:build !darwin && !windows

package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/proc"
)

// cursorLocalEnvD is the environment.d file systemd's user session reads
// at login, the variables in it for every app the desktop starts.
func cursorLocalEnvD() string {
	cfg := appdir.Getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		home, _ := os.UserHomeDir()
		cfg = filepath.Join(home, ".config")
	}
	return filepath.Join(cfg, "environment.d", "magpie-cursor-local.conf")
}

// setUserEnv writes the variables to environment.d, for the sessions from
// the next login on, and gives them to the user's systemd now (for apps it
// starts from now on, where it is there to); nil removes them.
func setUserEnv(env map[string]string) error {
	p := cursorLocalEnvD()
	if env == nil {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		if !testing.Testing() {
			proc.Command("systemctl", append([]string{"--user", "unset-environment"}, cursorLocalVars...)...).Run()
		}
		return nil
	}
	var b strings.Builder
	for _, k := range cursorLocalVars {
		b.WriteString(k + "=" + env[k] + "\n")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := edit.WritePrivate(p, []byte(b.String())); err != nil {
		return err
	}
	if !testing.Testing() {
		importUserEnv(env).Run()
	}
	return nil
}

// importUserEnv gives the user's systemd the variables from the command's
// own environment, which only the user reads. set-environment takes them on
// its command line, which every account reads with ps, the key among them.
func importUserEnv(env map[string]string) *exec.Cmd {
	cmd := proc.Command("systemctl", append([]string{"--user", "import-environment"}, cursorLocalVars...)...)
	cmd.Env = cmd.Environ()
	for _, k := range cursorLocalVars {
		cmd.Env = append(cmd.Env, k+"="+env[k])
	}
	return cmd
}
