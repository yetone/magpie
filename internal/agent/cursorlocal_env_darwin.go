package agent

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
)

// setUserEnv sets the variables in launchd's user session, which apps
// opened from the Dock or Finder from now on start with, and unsets those
// given an empty value. launchd forgets them at a restart, when magpie sets
// them again.
func setUserEnv(env map[string]string) error {
	if testing.Testing() {
		return nil
	}
	return setSessionEnv(env, func(args ...string) ([]byte, error) {
		return proc.Command("launchctl", args...).CombinedOutput()
	}, launchSetenv)
}

// setSessionEnv is setUserEnv by launchctl, which takes a value on its
// command line only, where every account on the Mac reads it with ps while
// it runs. So a key that is a secret (the local key, the sharing key; not
// gateway.TokenFor's name) goes to launchd by quietly instead, and no
// error says a value.
func setSessionEnv(env map[string]string, launchctl func(args ...string) ([]byte, error), quietly func(k, v string) error) error {
	key := env[cursorLocalVars[1]]
	secret := key != "" && key != gateway.TokenFor(CursorLocalID)
	for _, k := range cursorLocalVars {
		v, given := env[k]
		if !given {
			continue
		}
		args := []string{"unsetenv", k}
		if v != "" {
			if secret {
				if err := quietly(k, v); err != nil {
					return fmt.Errorf("setting %s in the user's session: %w", k, err)
				}
				continue
			}
			args = []string{"setenv", k, v}
		}
		if out, err := launchctl(args...); err != nil {
			return fmt.Errorf("launchctl %s %s: %v %s", args[0], k, err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// userEnvNow is what launchd's user session has for the variables.
func userEnvNow() (map[string]string, error) {
	if testing.Testing() {
		return nil, nil
	}
	return sessionEnvNow(func(k string) ([]byte, error) {
		return proc.Command("launchctl", "getenv", k).Output()
	})
}

// sessionEnvNow is userEnvNow by launchctl getenv, which prints a value
// and says nothing of a variable that isn't set, failing on some versions
// of macOS. Any other failure leaves it unknown.
func sessionEnvNow(getenv func(k string) ([]byte, error)) (map[string]string, error) {
	has := map[string]string{}
	for _, k := range cursorLocalVars {
		out, err := getenv(k)
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.Exited() && len(bytes.TrimSpace(exit.Stderr)) == 0 {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("launchctl getenv %s: %w", k, err)
		}
		if v := strings.TrimSuffix(string(out), "\n"); v != "" {
			has[k] = v
		}
	}
	return has, nil
}
