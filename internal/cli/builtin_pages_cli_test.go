package cli

import (
	"os"
	"os/exec"
	"slices"
	"strings"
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
	// one in use is refused off, but an optional one is removed: what it
	// does is stopped, and it isn't installed again by a preset
	uses := map[string]int{"held": 1, "pointer": 1}
	for id := range uses {
		pluginrt.Register(pluginrt.Manifest{ID: id, Name: id, Optional: id == "pointer",
			InUse: func() (int, error) { return uses[id], nil },
			Leave: func() error { uses[id] = 0; return nil }})
	}
	if err := builtinCmd([]string{"off", "held"}); err == nil || uses["held"] != 1 {
		t.Fatalf("one in use turned off: %v", err)
	}
	if err := builtinCmd([]string{"off", "pointer"}); err != nil || uses["pointer"] != 0 {
		t.Fatalf("an optional one in use not removed: %v", err)
	}
	run([]string{"routing", "groups", "sessions"}, "preset", "all")
	if out, err := stdoutOf(t, func() error { return builtinCmd(nil) }); err != nil || !strings.Contains(out, "pointer    not installed") {
		t.Fatalf("listed: %v\n%s", err, out)
	}
}
