package tui

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yetone/magpie/internal/provider"
)

func TestDynamicRoutingTUI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	if err := provider.Save(provider.Provider{
		ID: "a", Name: "A", Key: "ka", Chat: "http://127.0.0.1:1/v1",
		Models: []string{"claude-opus-4-6", "gpt-5-mini"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{
		ID:         "dyn",
		Name:       "Autopilot",
		Members:    []string{"a/claude-opus-4-6", "a/gpt-5-mini"},
		Routing:    provider.Dynamic,
		Classifier: "a/gpt-5-mini",
		Dynamic:    &provider.DynamicConfig{Goal: provider.DynamicGoalBalanced, Floor: provider.DynamicTierWorkhorse},
	}); err != nil {
		t.Fatal(err)
	}

	m := model{w: 120, h: 40, mode: modeGroup, gid: "dyn"}
	m.reloadGroups()
	g, ok := m.group()
	if !ok {
		t.Fatal("dynamic group missing from TUI")
	}
	if got := groupRouting(g); !strings.Contains(got, "smart routing") || !strings.Contains(got, "balanced") {
		t.Fatalf("groupRouting = %q", got)
	}
	view := m.viewGroup()
	if !strings.Contains(view, "rates each turn for smart routing") || !strings.Contains(view, "waiting while smart routing is active") {
		t.Fatalf("viewGroup missing dynamic notes:\n%s", view)
	}

	// Pressing 'c' on a Dynamic group opens the classifier picker even with zero intent rules.
	m2, _ := m.updateGroup(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if m2.(model).mode != modePick {
		t.Fatalf("pressing 'c' on dynamic group: mode=%v, want modePick", m2.(model).mode)
	}

	// nextDynamicGoal cycles balanced -> quality.
	if err := nextDynamicGoal(&g); err != nil || g.Dynamic.Goal != provider.DynamicGoalQuality {
		t.Fatalf("nextDynamicGoal = %+v, %v", g.Dynamic, err)
	}

	// nextRouting onto Dynamic auto-picks classifier.
	plain := provider.Group{ID: "plain", Name: "Plain", Members: []string{"a/claude-opus-4-6", "a/gpt-5-mini"}, Routing: provider.Manual}
	if err := nextRouting(&plain); err != nil || plain.Routing != provider.Dynamic || plain.Classifier == "" {
		t.Fatalf("nextRouting from manual -> dynamic: %+v, %v", plain, err)
	}
}

// The default routing and the one that rates each turn are two things, so
// they have two names, in either language: the default was still "smart"
// (智能) here after the app called it Quota first, which is the name of the
// other one now.
func TestRoutingNamesApart(t *testing.T) {
	defer func() { lang = "en" }()
	for l, want := range map[string][2]string{
		"en": {"quota first", "smart routing"},
		"zh": {"额度优先", "智能路由"},
	} {
		lang = l
		if got := [2]string{routingName(""), routingName(provider.Dynamic)}; got != want {
			t.Errorf("%s: default and dynamic are named %q, want %q", l, got, want)
		}
	}
}
