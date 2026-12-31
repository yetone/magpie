package plugin

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/ownenv"
)

// A plugin is told this magpie's executable, for `tui-helper`, and one
// set in magpie's own environment is not passed on in its place.
func TestHostToldMagpieExe(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	env := hostEnv([]string{"PATH=/usr/bin", "MAGPIE_EXE=/somewhere/else"})
	if !slices.Contains(env, "MAGPIE_EXE="+exe) {
		t.Errorf("no MAGPIE_EXE=%s in %q", exe, env)
	}
	if slices.Contains(env, "MAGPIE_EXE=/somewhere/else") {
		t.Errorf("the environment's own MAGPIE_EXE passed on: %q", env)
	}
}

// A plugin is told the small program a release runs tui-helper as
// (internal/helperexe) where there is one, and never one from magpie's
// own environment.
func TestHostToldHelperExe(t *testing.T) {
	old := helperExe
	t.Cleanup(func() { helperExe = old })
	helperExe = func() string { return "/tmp/magpie-helper-501/0123456789abcdef/magpie" }
	env := hostEnv([]string{"PATH=/usr/bin", "MAGPIE_HELPER_EXE=/somewhere/else"})
	if !slices.Contains(env, "MAGPIE_HELPER_EXE=/tmp/magpie-helper-501/0123456789abcdef/magpie") {
		t.Errorf("no MAGPIE_HELPER_EXE in %q", env)
	}
	if slices.Contains(env, "MAGPIE_HELPER_EXE=/somewhere/else") {
		t.Errorf("the environment's own MAGPIE_HELPER_EXE passed on: %q", env)
	}
	helperExe = func() string { return "" }
	for _, e := range hostEnv([]string{"PATH=/usr/bin", "MAGPIE_HELPER_EXE=/somewhere/else"}) {
		if strings.HasPrefix(e, "MAGPIE_HELPER_EXE=") {
			t.Errorf("a build without the small program passed %s", e)
		}
	}
}

// What opens magpie's own page, or updates its container, is no plugin's:
// the rest of the environment is, keys of its own and the ssh agent the
// agents it runs push over among them (#12020).
func TestHostNotToldMagpiesOwnKeys(t *testing.T) {
	kept := []string{"PATH=/usr/bin", "SEARCH1API_API_KEY=a", "SSH_AUTH_SOCK=/tmp/agent", "MAGPIE_KEY=mine"}
	env := hostEnv(append([]string{
		"MAGPIE_WEB_KEY=0123456789abcdef", "magpie_web_key=0123456789abcdef",
		"MAGPIE_UPDATE_HOOK=http://tower:8080/v1/update", "MAGPIE_UPDATE_HOOK_TOKEN=t0ken",
		"MAGPIE_WEB_RUNKEY=0123456789abcdef0123456789abcdef", "MAGPIE_OTEL_HEADERS=Authorization=Basic%20eA==",
	}, kept...))
	for _, e := range env {
		if k, _, _ := strings.Cut(strings.ToUpper(e), "="); ownenv.Is(k) {
			t.Errorf("a plugin is told %s", k)
		}
	}
	for _, e := range kept {
		if !slices.Contains(env, e) {
			t.Errorf("no %s in %q", e, env)
		}
	}
}
