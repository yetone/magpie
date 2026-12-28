package davsync

import (
	"testing"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/provider"
)

// Whether a Remote magpie that is this magpie is used anyway is this
// computer's own (provider.Mirror keeps it): on the other computer the
// same provider points at a magpie that is not that one (hanslin1666 on
// Discord). Changing it uploads nothing.
func TestKeepSelfIsNoChange(t *testing.T) {
	p := provider.Provider{ID: "rem", Name: "Rem", Preset: provider.RemoteMagpiePreset}
	b := backup.Bundle{Providers: []provider.Provider{p}}
	p.KeepSelf = true
	kept := backup.Bundle{Providers: []provider.Provider{p}}
	if hashes(b)["providers"] != hashes(kept)["providers"] {
		t.Fatal("Use it anyway changed the providers hash")
	}
	if !kept.Providers[0].KeepSelf {
		t.Fatal("hashing changed the bundle")
	}
}

// Codex's automatic-switch choice under Only switch (#8542) is this
// computer's own too, as AutoSwitch is: Mirror keeps it, so turning it off
// uploads nothing.
func TestAutoSwitchChoiceIsNoChange(t *testing.T) {
	p := provider.Provider{ID: "codex", Name: "Codex", SwitchOnly: true}
	b := backup.Bundle{Providers: []provider.Provider{p}}
	p.AutoSwitch, p.AutoSwitchSet, p.SwitchNext = false, true, provider.SwitchSoonest
	kept := backup.Bundle{Providers: []provider.Provider{p}}
	if hashes(b)["providers"] != hashes(kept)["providers"] {
		t.Fatal("Codex's automatic switch, off or soonest first, changed the providers hash")
	}
}

// Pi's automatic ChatGPT rotation and its pool rotate this computer's
// own ~/.pi/agent/auth.json, as AutoSwitch does Codex's: Mirror keeps
// them, so turning rotation on or picking its pool uploads nothing.
func TestPiAutoSwitchIsNoChange(t *testing.T) {
	p := provider.Provider{ID: "codex", Name: "Codex"}
	b := backup.Bundle{Providers: []provider.Provider{p}}
	p.PiAutoSwitch, p.PiPool = true, []string{"a@example.com"}
	kept := backup.Bundle{Providers: []provider.Provider{p}}
	if hashes(b)["providers"] != hashes(kept)["providers"] {
		t.Fatal("turning Pi's automatic rotation on changed the providers hash")
	}
	if !kept.Providers[0].PiAutoSwitch || len(kept.Providers[0].PiPool) != 1 {
		t.Fatal("hashing changed the bundle")
	}
}
