package provider

import (
	"testing"

	"github.com/yetone/magpie/internal/update"
)

// A tool schema of a few KB whose $defs name each other several times over
// held the plugin host, which every plugin shares, for minutes or filled its
// memory. These are the first versions of the plugins that follow $refs to a
// bound; the mover keeps every moved user on one that does.
func TestMoversBoundASchemasWork(t *testing.T) {
	moversAt(t, "follows a schema's $refs to a bound", map[string]string{
		"antigravity":     "0.2.10",
		"devin":           "0.1.60",
		"grok":            "0.2.19",
		CommandCodePlanID: "0.1.41",
		"factory":         "0.1.77",
		"workbuddy":       "0.2.92",
		"workbuddy-ai":    "0.2.92",
		"zed":             "0.1.24",
	})
}

// So did a text a model or a page had written, of a few thousand blanks.
// Command Code's 0.1.45, the first to decode a WebP, learned how large it
// is only then.
func TestMoversBoundATextsAndAPicturesWork(t *testing.T) {
	moversAt(t, "reads a long run of blanks in one go", map[string]string{
		"factory": "0.1.81",
		"qoder":   "0.2.118",
	})
	moversAt(t, "reads a WebP's size before it is decoded", map[string]string{
		CommandCodePlanID: "0.1.46",
	})
}

// moversAt holds each id's mover to first, the version from which its
// plugin does what is said.
func moversAt(t *testing.T, does string, first map[string]string) {
	t.Helper()
	for id, first := range first {
		if m, ok := movers[id]; !ok {
			t.Errorf("no mover for %s", id)
		} else if update.Newer(first, m.min) {
			t.Errorf("%s's mover installs its plugin's %s; %s is the first that %s", id, m.min, first, does)
		}
	}
}
