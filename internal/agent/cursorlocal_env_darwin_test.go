package agent

import (
	"errors"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

// While a key is asked on this computer, Cursor Private Inference's goes to
// launchd without launchctl, whose command line every account reads with
// ps, and no error has it in it. The name magpie gives otherwise, no
// secret, goes by launchctl as it did.
func TestCursorLocalKeyOnNoCommandLine(t *testing.T) {
	codexHome(t, "", "")
	t.Setenv("MAGPIE_ADDR", "")
	setPort(t, 3591)
	var ran [][]string
	quiet := map[string]string{}
	var fail error
	set := func(env map[string]string) error {
		ran, quiet = nil, map[string]string{}
		return setSessionEnv(env, func(args ...string) ([]byte, error) {
			ran = append(ran, args)
			return nil, fail
		}, func(k, v string) error { quiet[k] = v; return fail })
	}
	url, name := cursorLocalVars[0], cursorLocalVars[1]

	plain := cursorLocalEnv(gateway.URL())
	if err := set(plain); err != nil {
		t.Fatal(err)
	}
	if len(quiet) != 0 || !slices.EqualFunc(ran, [][]string{{"setenv", url, plain[url]}, {"setenv", name, gateway.TokenFor(CursorLocalID)}}, slices.Equal[[]string]) {
		t.Fatalf("no key asked: launchctl %v, quietly %v", ran, quiet)
	}

	if err := settings.SetLocalKey(true); err != nil {
		t.Fatal(err)
	}
	k := gateway.LocalKey()
	env := cursorLocalEnv(gateway.URL())
	if !strings.Contains(env[name], k) {
		t.Fatalf("the key is %q, want the local key", env[name])
	}
	if err := set(env); err != nil {
		t.Fatal(err)
	}
	if len(ran) != 0 || quiet[name] != env[name] || quiet[url] != env[url] {
		t.Fatalf("a key asked: launchctl %v, quietly %v", ran, quiet)
	}
	fail = errors.New("no")
	if err := set(env); err == nil || strings.Contains(err.Error(), k) {
		t.Fatalf("a failure says the key: %v", err)
	}
	if err := set(map[string]string{url: "", name: ""}); err == nil || len(ran) != 1 || ran[0][0] != "unsetenv" {
		t.Fatalf("unset: %v, launchctl %v", err, ran)
	}
	// one it isn't given is left
	fail = nil
	if err := set(map[string]string{url: ""}); err != nil || !slices.EqualFunc(ran, [][]string{{"unsetenv", url}}, slices.Equal[[]string]) || len(quiet) != 0 {
		t.Fatalf("one unset: %v, launchctl %v", err, ran)
	}
	if err := set(nil); err != nil || len(ran) != 0 {
		t.Fatalf("given none: %v, launchctl %v", err, ran)
	}
}

// What launchd has for the variables: one that isn't set is none, whether
// launchctl fails for it or prints nothing, and any other failure is a
// session magpie doesn't know.
func TestCursorLocalSessionRead(t *testing.T) {
	url, name := cursorLocalVars[0], cursorLocalVars[1]
	run := func(script string) ([]byte, error) { return exec.Command("/bin/sh", "-c", script).Output() }
	for _, c := range []struct {
		name string // what is run for the key's
		want map[string]string
	}{
		{"echo magpie-key", map[string]string{url: "http://127.0.0.1:3591/v1", name: "magpie-key"}},
		{"exit 1", map[string]string{url: "http://127.0.0.1:3591/v1"}},
		{"exit 0", map[string]string{url: "http://127.0.0.1:3591/v1"}},
		{"echo could not reach launchd >&2; exit 1", nil},
	} {
		has, err := sessionEnvNow(func(k string) ([]byte, error) {
			if k == name {
				return run(c.name)
			}
			return run("echo http://127.0.0.1:3591/v1")
		})
		if (err == nil) != (c.want != nil) || !maps.Equal(has, c.want) {
			t.Errorf("%s: %v, %v", c.name, has, err)
		}
	}
}
