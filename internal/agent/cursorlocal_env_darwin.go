package agent

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
)

// setUserEnv sets the variables in launchd's user session, which apps
// opened from the Dock or Finder from now on start with; nil unsets them.
// launchd forgets them at a restart, when magpie sets them again.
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
	key, on := env[cursorLocalVars[1]]
	secret := on && key != gateway.TokenFor(CursorLocalID)
	for _, k := range cursorLocalVars {
		args := []string{"unsetenv", k}
		if v, ok := env[k]; ok {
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
