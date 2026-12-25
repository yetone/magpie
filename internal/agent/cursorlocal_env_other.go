//go:build !darwin && !windows

package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
// starts from now on, where it is there to). With no value given the file,
// which is magpie's alone, is removed, and systemd's lose the variables
// given an empty one.
func setUserEnv(env map[string]string) error {
	p := cursorLocalEnvD()
	var b strings.Builder
	var unset []string
	for _, k := range cursorLocalVars {
		if v, given := env[k]; v != "" {
			b.WriteString(k + "=" + v + "\n")
		} else if given {
			unset = append(unset, k)
		}
	}
	if b.Len() == 0 {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		if len(unset) > 0 && !testing.Testing() {
			proc.Command("systemctl", append([]string{"--user", "unset-environment"}, unset...)...).Run()
		}
		return nil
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

// userEnvNow is what the user's systemd has for the variables; none when
// it isn't there to say, and the file is all magpie set.
func userEnvNow() (map[string]string, error) {
	if testing.Testing() {
		return nil, nil
	}
	out, err := proc.Command("systemctl", "--user", "show-environment").Output()
	if err != nil {
		return nil, nil
	}
	return systemdEnv(string(out)), nil
}

// systemdEnv is the variables in what show-environment prints, a NAME=value
// on each line.
func systemdEnv(out string) map[string]string {
	has := map[string]string{}
	for l := range strings.Lines(out) {
		if k, v, ok := strings.Cut(strings.TrimSuffix(l, "\n"), "="); ok && slices.Contains(cursorLocalVars, k) {
			has[k] = v
		}
	}
	return has
}
