package sessions

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// #8355: an ACP server started without a data-folder override keeps its
// calls under antigravity-acp, beside the CLI's antigravity-cli folder
// The fixture is agy 1.5.10's real ACP output (see TestAgyCallsInT3Code)
func TestAgyCallsInDefaultFolders(t *testing.T) {
	for _, folder := range []string{"antigravity-cli", "antigravity-acp"} {
		t.Run(folder, func(t *testing.T) {
			claude, _ := setup(t)
			home := filepath.Join(filepath.Dir(claude), "home")
			copyTree(t, "testdata/agy-t3", filepath.Join(home, ".gemini", folder))

			var got []Call
			for _, call := range Calls(time.Time{}) {
				if call.Agent == "agy" {
					got = append(got, call)
				}
			}
			if len(got) != 1 {
				t.Errorf("want one model call from %s, got %d: %+v", folder, len(got), got)
			} else {
				want := Tokens{Input: 1034, CacheRead: 200, Output: 56}
				if g := got[0]; g.Session != "f8dd5efd-4ce8-499e-8359-ac13b3b2dd03" || g.Tokens != want {
					t.Errorf("call %s %+v, want f8dd5efd-… %+v", g.Session, g.Tokens, want)
				}
			}
			if found := Found(); !slices.Contains(found, "agy") {
				t.Errorf("Found() = %v, want agy for %s", found, folder)
			}
		})
	}
}
