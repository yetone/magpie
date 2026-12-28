package settings

import (
	"maps"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// A zone is kept for a time of day only where it is another clock than
// this computer's (plugins#1346: the browser in Shanghai, magpie in UTC).
// The computer's own, or none, keeps none: a magpie on the desk follows
// the computer to another zone as it did.
func TestSetClockZone(t *testing.T) {
	testenv.Zone(t, time.UTC)
	var s Settings
	s.SetClockZone(ClockCheckin, "Asia/Shanghai")
	if got := s.ClockIn(ClockCheckin, time.Local).String(); got != "Asia/Shanghai" {
		t.Fatalf("read in %s", got)
	}
	for _, z := range []string{"", "Etc/UTC", "UTC", "Nowhere/Else"} {
		s.SetClockZone(ClockCheckin, "Asia/Shanghai")
		s.SetClockZone(ClockCheckin, z)
		if s.ClockZones != nil || s.ClockIn(ClockCheckin, time.Local) != time.Local {
			t.Fatalf("%q kept %v", z, s.ClockZones)
		}
	}
	shanghai, _ := time.LoadLocation("Asia/Shanghai")
	testenv.Zone(t, shanghai)
	if s.SetClockZone(ClockCheckin, "Asia/Shanghai"); s.ClockZones != nil {
		t.Fatalf("the computer's own zone kept: %v", s.ClockZones)
	}
}

// The page's save keeps its zone for each time of day it changes, and
// cur's for the rest; one sent with no zone (the CLI) is on the
// computer's clock; one taken away keeps none.
func TestClocksSetIn(t *testing.T) {
	testenv.Zone(t, time.UTC)
	cur := Settings{CheckinAt: "09:00", CodexWarmAts: []string{"06:00"}, CodexWarmAt: "06:00",
		ClockZones: map[string]string{ClockCodexWarm: "America/New_York"}}
	in := cur
	in.CheckinAt = "9:30"
	in.ClocksSetIn(cur, "Asia/Shanghai")
	if want := map[string]string{ClockCheckin: "Asia/Shanghai", ClockCodexWarm: "America/New_York"}; !maps.Equal(in.ClockZones, want) {
		t.Fatalf("zones %v, want %v", in.ClockZones, want)
	}
	// the same time as it came again keeps its zone
	again := in
	again.CheckinAt = "09:30"
	again.ClocksSetIn(in.normal(), "Europe/Paris")
	if again.ClockZones[ClockCheckin] != "Asia/Shanghai" {
		t.Fatalf("an unchanged time took the save's zone: %v", again.ClockZones)
	}
	// the CLI: no zone sent
	cli := in
	cli.CodexWarmAts, cli.CodexWarmAt = []string{"07:00"}, "07:00"
	cli.ClocksSetIn(in, "")
	if want := map[string]string{ClockCheckin: "Asia/Shanghai"}; !maps.Equal(cli.ClockZones, want) {
		t.Fatalf("zones %v, want %v", cli.ClockZones, want)
	}
	// the hours without a warm-up, the same: their own zone, kept while
	// they are, gone with them
	quiet := in
	quiet.CodexWarmQuiet, quiet.ClaudeWarmQuiet = "01:00-06:00", "1:00-6:00"
	quiet.ClocksSetIn(in, "Asia/Shanghai")
	quiet = quiet.normal()
	again = quiet
	again.CodexWarmQuiet, again.ClaudeWarmQuiet = "1:00-6:00", ""
	again.ClocksSetIn(quiet, "Europe/Paris")
	if z := again.normal().ClockZones; z[ClockCodexQuiet] != "Asia/Shanghai" || z[ClockClaudeQuiet] != "" {
		t.Fatalf("the hours' zones: %v, after %v", z, quiet.ClockZones)
	}
	// taken away: no zone left for it, in the save and in the file
	off := in
	off.CheckinAt = ""
	off.ClocksSetIn(in, "Asia/Shanghai")
	if _, ok := off.normal().ClockZones[ClockCheckin]; ok {
		t.Fatalf("a zone kept for no time: %v", off.ClockZones)
	}
}

// What can't be read is dropped: a zone this magpie doesn't know, one for
// a time of day not set; an account's own is kept with its time.
func TestNormalClockZones(t *testing.T) {
	s := Settings{BarkDaily: "21:00", CodexWarmAtOf: map[string]string{"a@x": "09:00", "b@x": "off"},
		ClaudeWarmAtOf: map[string]string{"C@x ": "9:30", "d@x": "off"},
		ClockZones: map[string]string{ClockBarkDaily: "Asia/Tokyo", ClockCheckin: "Asia/Tokyo",
			ClockCodexWarmOf("A@x"): "Asia/Tokyo", ClockCodexWarmOf("b@x"): "Asia/Tokyo", ClockClaudeWarm: "Mars/Olympus",
			ClockClaudeWarmOf("c@x"): "Asia/Tokyo", ClockClaudeWarmOf("d@x"): "Asia/Tokyo", ClockClaudeWarmOf("a@x"): "Asia/Tokyo"}}.normal()
	if s.ClaudeWarmAtOf["c@x"] != "09:30" || s.ClaudeWarmAtOf["d@x"] != "off" || len(s.ClaudeWarmAtOf) != 2 {
		t.Fatalf("claude's own times %v", s.ClaudeWarmAtOf)
	}
	if want := map[string]string{ClockBarkDaily: "Asia/Tokyo", "codexWarmAtOf/a@x": "Asia/Tokyo", "claudeWarmAtOf/c@x": "Asia/Tokyo"}; !maps.Equal(s.ClockZones, want) {
		t.Fatalf("zones %v, want %v", s.ClockZones, want)
	}
}
