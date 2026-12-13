package tui

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// A field typed in, with no list (Codex's account name), opens a picker
// to type into: it doesn't panic for options it hasn't got, and doesn't
// say models are still to come.
func TestTypedFieldOpensAnInput(t *testing.T) {
	set := ""
	a := &agent.Agent{ID: "codex", Name: "Codex", Fields: []agent.Field{{
		Key: "account_name", Label: "account name", Quiet: true, Own: true,
		Get: func() string { return "" },
		Set: func(v string) error { set = v; return nil },
	}}}
	m := model{w: 100, h: 30, agents: []*agent.Agent{a},
		values: []map[string]string{{"account_name": ""}}, failover: []string{""}}
	m.openFieldPicker()
	if m.mode != modePick {
		t.Fatalf("no picker opened, mode %v", m.mode)
	}
	if m.pk.input.Placeholder != tr("type a value, then enter") || m.pk.empty != "" {
		t.Fatalf("the picker reads %q, %q", m.pk.input.Placeholder, m.pk.empty)
	}
	if v := m.viewPicker(); strings.Contains(v, "no models known") {
		t.Fatalf("a typed field's picker talks of models:\n%s", v)
	}
	m.pk.input.SetValue("Studio Mac")
	m.pk.refilter()
	v, ok := m.pk.choice()
	if !ok || v != "Studio Mac" {
		t.Fatalf("typed %q, picked %q %v", "Studio Mac", v, ok)
	}
	if msg := m.pk.onPick(v)(); msg.(flashMsg).ok != true || set != "Studio Mac" {
		t.Fatalf("set %q, flash %+v", set, msg)
	}
}
