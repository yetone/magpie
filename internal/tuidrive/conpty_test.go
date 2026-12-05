package tuidrive

import "testing"

// TestSystemConPTYCutsByBuild holds which builds get a ConPTY of magpie's
// in place of Windows' own: Windows 10 and Windows 11 before 24H2, whose
// conhost loses parts of a long paste and caps characters at U+7FFF (the
// reporter of magpie-community/plugins#2080 on 22000.2538), and none
// from 24H2's 26100 on.
func TestSystemConPTYCutsByBuild(t *testing.T) {
	for _, c := range []struct {
		build uint32
		name  string
		cuts  bool
	}{
		{17763, "Windows 10 1809", true},
		{19041, "Windows 10 2004", true},
		{19044, "Windows 10 21H2", true},
		{19045, "Windows 10 22H2", true},
		{22000, "Windows 11 21H2", true},
		{22621, "Windows 11 22H2", true},
		{22631, "Windows 11 23H2", true},
		{26100, "Windows 11 24H2", false},
		{26200, "Windows 11 25H2", false},
		{26300, "Windows 11 Insider", false},
	} {
		if got := systemConPTYCuts(c.build); got != c.cuts {
			t.Errorf("%s (%d): systemConPTYCuts = %v, want %v", c.name, c.build, got, c.cuts)
		}
	}
}
