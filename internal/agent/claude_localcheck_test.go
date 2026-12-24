package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/desktopdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// claudeAtDate holds the clock claudeLocalCheckEnds is judged by at now and
// the claude a terminal runs at version; both can be moved through what it
// gives back.
func claudeAtDate(t *testing.T, now time.Time, version string) (at *time.Time, v *string) {
	t.Helper()
	at, v = &now, &version
	oldNow, oldVersion := claudeNow, claudeCLIVersion
	claudeNow = func() time.Time { return *at }
	claudeCLIVersion = func() string { return *v }
	t.Cleanup(func() { claudeNow, claudeCLIVersion = oldNow, oldVersion })
	return at, v
}

// Claude Code's own auto mode check ends at one instant, 2027-02-16 18:00
// UTC, whatever zone the clock is in, and only in 2.1.345 and later. A
// version that isn't known counts as one that has it still.
func TestClaudeLocalCheckEndsAtTheDate(t *testing.T) {
	if got := claudeLocalCheckEnds.UTC().Format(time.RFC3339); got != "2027-02-16T18:00:00Z" {
		t.Fatalf("the date moved to %s: say so in the user docs and docs/subsystems/agent-wiring.md too", got)
	}
	kiritimati, samoa := time.FixedZone("+14", 14*3600), time.FixedZone("-11", -11*3600)
	for _, zone := range []*time.Location{time.UTC, kiritimati, samoa} {
		claudeAtDate(t, claudeLocalCheckEnds.Add(-time.Second).In(zone), "")
		if !claudeChecksLocally(func() []string { t.Error("a version was asked for before the date"); return []string{"2.1.357"} }) {
			t.Errorf("%s: no local check a second before the date", zone)
		}
		claudeAtDate(t, claudeLocalCheckEnds.In(zone), "")
		for _, c := range []struct {
			versions []string
			want     bool
		}{
			{[]string{"2.1.337"}, true},
			{[]string{"2.1.344"}, true},
			{[]string{"2.1.345"}, false},
			{[]string{"2.1.1000"}, false},
			{[]string{"2.2.0"}, false},
			{[]string{"3.0.0"}, false},
			{[]string{""}, true},
			{nil, true},
			{[]string{"2.1.357", "2.1.337"}, true}, // Desktop's Code tab on an older one
			{[]string{"2.1.357", "2.1.345"}, false},
		} {
			if got := claudeChecksLocally(func() []string { return c.versions }); got != c.want {
				t.Errorf("%s: %q from the date on: a local check %v, want %v", zone, c.versions, got, c.want)
			}
		}
	}
	// 18:00 on the wall in a far zone is not 18:00 UTC
	claudeAtDate(t, time.Date(2027, time.February, 16, 18, 0, 0, 0, kiritimati), "")
	if !claudeChecksLocally(func() []string { return []string{"2.1.357"} }) {
		t.Error("18:00 in UTC+14 is 04:00 UTC, before the date")
	}
	claudeAtDate(t, time.Date(2027, time.February, 16, 7, 0, 0, 0, samoa), "")
	if claudeChecksLocally(func() []string { return []string{"2.1.357"} }) {
		t.Error("07:00 in UTC-11 is 18:00 UTC, the date")
	}
}

// localCheckHome is a sandbox HOME with a model no one reviews, and Claude
// Code's settings.json holding body.
func localCheckHome(t *testing.T, body string) (home, path string) {
	t.Helper()
	home = syncHome(t)
	if err := provider.Save(provider.Provider{ID: "v", Name: "V", Chat: "http://127.0.0.1:1/v1", Key: "k", Models: []string{"gpt-x", "gpt-y"}}); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(home, ".claude", "settings.json")
	writeFile(t, path, body)
	return home, path
}

// magpie turns the server's review off for a model Claude Code has to check
// for itself until the date; from then on only an older Claude Code heeds
// that, so on 2.1.345 and later magpie's "0" is taken out at the next Sync
// and not written again.
func TestClaudeReviewOffEndsAtTheDate(t *testing.T) {
	home, path := localCheckHome(t, `{"theme":"dark"}`)
	now, version := claudeAtDate(t, claudeLocalCheckEnds.Add(-time.Minute), "2.1.357")
	a := claude(home)
	review := func() string { v, _ := edit.GetJSON(path, "env."+claudeReviewEnv); return v }
	sync := func() {
		t.Helper()
		if err := claude(home).Sync(); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Apply("model", "v/gpt-x"); err != nil {
		t.Fatal(err)
	}
	if review() != "0" {
		t.Fatalf("a minute before the date: %q, want 0", review())
	}
	*now = claudeLocalCheckEnds
	for _, v := range []string{"2.1.344", ""} {
		*version = v
		sync()
		if review() != "0" {
			t.Fatalf("Claude Code %q from the date on: %q, want 0", v, review())
		}
	}
	*version = "2.1.345"
	sync()
	if review() != "" {
		t.Fatalf("2.1.345 from the date on: %q, want none", review())
	}
	if err := claude(home).Apply("model", "v/gpt-y"); err != nil {
		t.Fatal(err)
	}
	if review() != "" {
		t.Fatalf("a switch on 2.1.345 after the date wrote %q", review())
	}
	// put back on an older one, it checks for itself again
	*version = "2.1.344"
	sync()
	if review() != "0" {
		t.Fatalf("back on 2.1.344: %q, want 0", review())
	}
	*version = "2.1.357"
	if err := claude(home).Disconnect(); err != nil {
		t.Fatal(err)
	}
	if review() != "" {
		t.Fatalf("Disconnect after the date kept magpie's %q", review())
	}
	if v, _ := edit.GetJSON(path, "theme"); v != "dark" {
		t.Fatal("theme lost")
	}
}

// A value the user set there is theirs on both sides of the date, "0" too,
// the one magpie would have written.
func TestClaudeReviewUserValueKeptPastTheDate(t *testing.T) {
	for _, mine := range []string{"0", "1"} {
		home, path := localCheckHome(t, `{"env":{"`+claudeReviewEnv+`":"`+mine+`"}}`)
		now, _ := claudeAtDate(t, claudeLocalCheckEnds.Add(-time.Minute), "2.1.357")
		review := func() string { v, _ := edit.GetJSON(path, "env."+claudeReviewEnv); return v }
		if err := claude(home).Apply("model", "v/gpt-x"); err != nil {
			t.Fatal(err)
		}
		*now = claudeLocalCheckEnds.Add(time.Hour)
		if err := claude(home).Sync(); err != nil {
			t.Fatal(err)
		}
		if review() != mine {
			t.Fatalf("Sync after the date made the user's %q %q", mine, review())
		}
		if err := claude(home).Disconnect(); err != nil {
			t.Fatal(err)
		}
		if review() != mine {
			t.Fatalf("Disconnect after the date made the user's %q %q", mine, review())
		}
	}
}

// The auto mode model is offered as long as a Claude Code here runs a check
// on it, and not after: today every version does. One picked before the
// date is no drift once its field is gone, and Disconnect takes it out.
func TestClaudeAutoModeFieldGoesWithTheLocalCheck(t *testing.T) {
	home, path := localCheckHome(t, `{}`)
	now, version := claudeAtDate(t, claudeLocalCheckEnds.Add(-time.Second), "2.1.357")
	a := claude(home)
	if err := a.Apply("model", "v/gpt-x"); err != nil {
		t.Fatal(err)
	}
	if f := a.Field("auto_mode"); f == nil || len(f.Options(nil)) == 0 {
		t.Fatal("before the date the auto mode model is gone, or has nothing to pick")
	}
	if err := a.Apply("auto_mode", "v/gpt-y"); err != nil {
		t.Fatal(err)
	}
	fields := len(a.Fields)
	*now = claudeLocalCheckEnds
	for _, v := range []string{"2.1.344", ""} {
		*version = v
		if f := claude(home).Field("auto_mode"); f == nil || f.Get() != "v/gpt-y" {
			t.Fatalf("Claude Code %q still checks for itself, and its model is gone", v)
		}
	}
	*version = "2.1.345"
	a = claude(home)
	if a.Field("auto_mode") != nil {
		t.Fatal("2.1.345 has no check of its own from the date on, and its model is still offered")
	}
	if len(a.Fields) != fields-1 {
		t.Fatalf("%d fields, want all but one of %d", len(a.Fields), fields)
	}
	if d := a.Drift(); d != nil {
		t.Fatalf("the pick from before the date reads as drift: %+v", d)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(path, "env."+claudeAutoModeEnv); v != "" {
		t.Fatalf("Disconnect kept %s %q", claudeAutoModeEnv, v)
	}
}

// Claude Desktop's Code tab reads the same settings.json while Desktop is
// on magpie, on the Claude Code Desktop keeps: an older one there keeps the
// "0", whatever the terminal's is.
func TestClaudeReviewOffWhileDesktopsIsOlder(t *testing.T) {
	home, _ := localCheckHome(t, `{}`)
	claudeAtDate(t, claudeLocalCheckEnds, "2.1.357")
	bin := "claude"
	if desktopdir.OS == "windows" {
		bin = "claude.exe"
	}
	dir := filepath.Join(desktopdir.Sets(desktopdir.OS, home, os.Getenv)[0].ThreeP, "claude-code")
	writeFile(t, filepath.Join(dir, "2.1.300", bin), "")
	writeFile(t, filepath.Join(dir, "2.1.337", bin), "")
	if got := claudeVersionsAt(here(home), false); len(got) != 1 || got[0] != "2.1.357" {
		t.Fatalf("Desktop off magpie: %q, want the terminal's alone", got)
	}
	if got := claudeVersionsAt(here(home), true); len(got) != 2 || got[1] != "2.1.337" {
		t.Fatalf("Desktop on magpie: %q, want its newest too", got)
	}
	if !claudeChecksLocally(func() []string { return claudeVersionsAt(here(home), true) }) {
		t.Error("Desktop's 2.1.337 checks for itself")
	}
	// a place on another computer: nothing here says its version
	if got := claudeVersionsAt(place{home: home, gen: true}, true); got != nil {
		t.Errorf("another computer's Claude Code read as %q", got)
	}
}

// A WSL distro's Claude Code goes by its own version, which the probe asks,
// not by this computer's.
func TestClaudeReviewOffInWSLByItsOwnVersion(t *testing.T) {
	_, _ = localCheckHome(t, `{}`)
	claudeAtDate(t, claudeLocalCheckEnds, "2.1.300")
	root := t.TempDir()
	path := filepath.Join(root, "home", "me", ".claude", "settings.json")
	writeFile(t, path, `{}`)
	review := func() string { v, _ := edit.GetJSON(path, "env."+claudeReviewEnv); return v }
	if !strings.Contains(wslProbeScript(), `echo "ver:claude `) {
		t.Error("the probe doesn't ask a distro's claude its version")
	}
	for _, c := range []struct{ said, want string }{
		{"ver:claude 2.1.337 (Claude Code)\n", "0"},
		{"ver:claude 2.1.357 (Claude Code)\n", ""},
		{"", "0"}, // it said nothing
	} {
		d := parseProbe("Ubuntu", "home:/home/me\ndir:.claude\nbin:claude /home/me/.local/bin/claude\n"+c.said)
		d.Root, d.Running, d.Mirrored = root, true, true
		a := wslAgent(wslKindOf("claude"), *d)
		if err := a.Field("model").Set("v/gpt-x"); err != nil {
			t.Fatal(err)
		}
		if review() != c.want {
			t.Errorf("a distro whose claude said %q: %q, want %q", c.said, review(), c.want)
		}
		if has := a.Field("auto_mode") != nil; has != (c.want == "0") {
			t.Errorf("a distro whose claude said %q: auto mode's model offered %v", c.said, has)
		}
	}
}

// T3 Code's magpie instance is told the same, by the Claude Code it runs:
// its binaryPath's when the user gave one, else the terminal's.
func TestT3CodeReviewOffEndsAtTheDate(t *testing.T) {
	home := syncHome(t)
	t.Setenv("T3CODE_HOME", "")
	now, version := claudeAtDate(t, claudeLocalCheckEnds.Add(-time.Minute), "2.1.357")
	bin := filepath.Join(home, "claudes", exe("claude"))
	writeFile(t, bin, "MZ")
	old := runVersion
	t.Cleanup(func() { runVersion = old })
	runVersion = func(p string) string {
		if p == bin {
			return "2.1.337 (Claude Code)"
		}
		return ""
	}
	path := filepath.Join(home, ".t3", "userdata", "settings.json")
	writeFile(t, path, `{}`)
	review := func() bool {
		t.Helper()
		if err := t3code(home).Sync(); err != nil {
			t.Fatal(err)
		}
		var file map[string]map[string]json.RawMessage
		if err := json.Unmarshal([]byte(readFile(path)), &file); err != nil {
			t.Fatal(err)
		}
		for _, v := range t3Format(t, file["providerInstances"][magpieID]).Environment {
			if v.Name == claudeReviewEnv {
				if v.Value != "0" {
					t.Fatalf("%s is %q", claudeReviewEnv, v.Value)
				}
				return true
			}
		}
		return false
	}
	if err := t3code(home).Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if !review() {
		t.Fatal("before the date T3 Code's instance has no 0")
	}
	*now = claudeLocalCheckEnds
	if review() {
		t.Fatal("2.1.357 from the date on: the 0 is still in T3 Code's instance")
	}
	*version = "2.1.344"
	if !review() {
		t.Fatal("2.1.344 from the date on: no 0 in T3 Code's instance")
	}
	*version = "2.1.357"
	if err := edit.SetJSON(path, edit.KV{Path: "providers.claudeAgent.binaryPath", Value: bin}); err != nil {
		t.Fatal(err)
	}
	if !review() {
		t.Fatal("T3 Code's own claude is 2.1.337, and its instance has no 0")
	}
}
