package cli

import (
	"os"
	"os/exec"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/settings"
)

// `magpie plugin builtin on` and `magpie plugin preset` bring back the
// pages "Features to show" left out with what they turn on, as the
// window's switch does (chaine_ye on X). The package has no built-ins of
// its own, so the test registers two, in a process of its own: they would
// stay for the tests after it.
func TestBuiltinOnShowsItsPages(t *testing.T) {
	const child = "MAGPIE_CLI_TEST_BUILTIN_PAGES"
	if os.Getenv(child) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestBuiltinOnShowsItsPages$", "-test.v")
		cmd.Env = append(os.Environ(), child+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	page := func(key string) []pluginrt.Part { return []pluginrt.Part{{Slot: "nav.page", Key: key}} }
	pluginrt.Register(pluginrt.Manifest{ID: "routing", Name: "Routing", Parts: page("routing"), Essential: true})
	pluginrt.Register(pluginrt.Manifest{ID: "sessions", Name: "Sessions", Parts: page("sessions")})
	s := settings.Load()
	s.UseForChosen, s.UseFor = true, []string{"usage"}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	run := func(want []string, args ...string) {
		t.Helper()
		if _, err := stdoutOf(t, func() error { return pluginCmd(append([]string{"plugin"}, args...)) }); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if got := settings.Load().UseForShown; !slices.Equal(got, want) {
			t.Fatalf("after %v: kept %v, want %v", args, got, want)
		}
	}
	run(nil, "preset", "essentials") // Sessions off, nothing comes on
	run(nil, "builtin", "off", "routing")
	run([]string{"routing", "groups"}, "builtin", "on", "routing")
	run([]string{"routing", "groups", "sessions"}, "preset", "all")
	run([]string{"routing", "groups", "sessions"}, "builtin", "off", "sessions")
}
