package settings

import "testing"

// The routing cards' lines and Routing savings' widgets are shown or
// hidden on each computer for itself (chen on Discord: the Tokens row and
// the saving line hidden with Hide this line came back): a sync, a Restore
// or a backup never brings another computer's switch in.
func TestCardLinesAreThisComputers(t *testing.T) {
	hidden := Settings{NoSavings: true, NoSavingsCard: true, NoSavingsPanel: true, NoGroupSavings: true, NoGroupTokens: true, NoNameLinks: true}
	lines := func(s Settings) []bool {
		return []bool{s.NoSavings, s.NoSavingsCard, s.NoSavingsPanel, s.NoGroupSavings, s.NoGroupTokens, s.NoNameLinks}
	}
	from := hidden
	from.KeepOwn(Settings{})
	if from.NoSavings || from.NoSavingsCard || from.NoSavingsPanel || from.NoGroupSavings || from.NoGroupTokens || from.NoNameLinks {
		t.Fatalf("another computer's hide came in: %v", lines(from))
	}
	from = Settings{}
	from.KeepOwn(hidden)
	if !from.NoSavings || !from.NoSavingsCard || !from.NoSavingsPanel || !from.NoGroupSavings || !from.NoGroupTokens || !from.NoNameLinks {
		t.Fatalf("this computer's hide was lost: %v", lines(from))
	}
}
