package tui

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// asterwyx on X: l on the Providers page picks what sets a provider's keys
// aside: both, only once out of quota, or never. The one set now is
// marked, the row names one that isn't the default, and a preset's isn't
// offered it, as in the app's editor.
func TestTUILimitRests(t *testing.T) {
	home(t)
	m := press(t, model{w: 200, h: 40}, "2")
	if strings.Contains(m.View(), "rests: ") {
		t.Fatalf("the default is named on the row:\n%s", m.View())
	}
	now := provider.LimitRestBoth
	for _, to := range []string{provider.LimitRestQuota, provider.LimitRestNever, provider.LimitRestBoth} {
		m = press(t, m, "l")
		if m.mode != modePick || len(m.pk.items) != 3 {
			t.Fatalf("l opened mode %v with %d choices", m.mode, len(m.pk.items))
		}
		for _, it := range m.pk.items {
			if marked := strings.HasPrefix(it.Note, "● now"); marked != (it.Value == now) {
				t.Errorf("%s set, %s: %q", now, it.Value, it.Note)
			}
		}
		m = typeIn(m, to)
		m = press(t, m, "enter")
		wantFlash(t, m, true, "A rests: "+limitRestName(to))
		p, err := provider.Find("a")
		if err != nil || p.LimitRests() != to {
			t.Fatalf("picked %s, saved %+v %v", to, p, err)
		}
		now = to
		if named := strings.Contains(m.View(), "rests: "+limitRestName(to)); !named {
			t.Errorf("neither the row nor the flash names %s:\n%s", to, m.View())
		}
		m.flash = ""
		if named := strings.Contains(m.View(), "rests: "+limitRestName(to)); named != (to != provider.LimitRestBoth) {
			t.Errorf("%s named on the row: %v\n%s", to, named, m.View())
		}
	}
	// a preset's: its limits are the vendor's own
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Preset: "openai", Key: "ka", Models: []string{"m"}, Chat: "https://api.openai.com/v1"}); err != nil {
		t.Fatal(err)
	}
	m = press(t, press(t, model{w: 200, h: 40}, "2"), "l")
	if m.mode == modePick {
		t.Fatal("offered for a preset's")
	}
	wantFlash(t, m, false, "always rests for them")
}
