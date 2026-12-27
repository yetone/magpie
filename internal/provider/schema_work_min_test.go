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
	for id, first := range map[string]string{
		"antigravity":     "0.2.10",
		"devin":           "0.1.60",
		"grok":            "0.2.19",
		CommandCodePlanID: "0.1.41",
		"factory":         "0.1.77",
		"workbuddy":       "0.2.92",
		"workbuddy-ai":    "0.2.92",
		"zed":             "0.1.24",
	} {
		if m, ok := movers[id]; !ok {
			t.Errorf("no mover for %s", id)
		} else if update.Newer(first, m.min) {
			t.Errorf("%s's mover installs its plugin's %s; %s is the first that follows a schema's $refs to a bound", id, m.min, first)
		}
	}
}
