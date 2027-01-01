package provider

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// poolCard is an Antigravity account's card as the plugin reads it: each
// model's window with its family and pool, and the pools' own windows.
func poolCard() []QuotaWindow {
	return []QuotaWindow{
		{Name: "Gemini 3.1 Pro (High)", Model: "gemini-3.1-pro-high", Family: "Gemini", Pool: "Gemini", Used: 10},
		{Name: "Gemini 3.1 Pro (Low)", Model: "gemini-3.1-pro-low", Family: "Gemini", Pool: "Gemini", Used: 10},
		{Name: "Gemini 3.8 Flash", Model: "gemini-3.8-flash", Family: "gemini", Pool: "Gemini", Used: 20},
		{Name: "Gemini 3.8 Flash (Medium)", Model: "gemini-3.8-flash-medium", Family: "gemini", Pool: "Gemini", Used: 20},
		{Name: "Claude Sonnet 4.6", Model: "claude-sonnet-4-6", Family: "Claude", Pool: "Claude & GPT", Used: 5},
		{Name: "Claude Opus 4.6 (Thinking)", Model: "claude-opus-4-6-thinking", Family: "Claude", Pool: "Claude & GPT", Used: 5},
		{Name: "GPT-OSS 120B (Medium)", Model: "gpt-oss-120b-medium", Family: "GPT-OSS", Used: 5},
		{Name: "5 hours", Pool: "Gemini", Used: 20},
		{Name: "7 days", Pool: "Gemini", Used: 20, Aside: true},
		{Name: "5 hours", Pool: "Claude & GPT", Used: 5},
		{Name: "7 days", Pool: "Claude & GPT", Used: 5, Aside: true},
		{Name: "5 hours", Pool: "Gemini 4 Argon", Used: 1},
	}
}

// poolMembersBefore is PoolMembers as it was written before it walked in
// place, to hold the walk to the same members in the same order.
func poolMembersBefore(ws []QuotaWindow, w QuotaWindow) []QuotaWindow {
	var given, family []QuotaWindow
	words := strings.FieldsFunc(strings.ToLower(w.Pool), func(r rune) bool { return r == ' ' || r == '&' })
	for _, o := range ws {
		if o.Family == "" || o.Model == "" {
			continue
		}
		if o.Pool == w.Pool {
			given = append(given, o)
			continue
		}
		f, _, _ := strings.Cut(strings.ToLower(o.Family), "-")
		if o.Pool == "" && !versioned(w.Pool) && f != "" && slices.Contains(words, f) {
			family = append(family, o)
		}
	}
	if len(given) > 0 {
		return given
	}
	return family
}

func countsInBefore(w QuotaWindow, ws []QuotaWindow, model string) bool {
	if !w.PoolWindow() {
		return w.Counts(model)
	}
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return false
	}
	for _, o := range poolMembersBefore(ws, w) {
		id := strings.ToLower(o.Model)
		if id == m || strings.ToLower(EffortFamily(id)) == m || EffortFamily(m) == EffortFamily(id) {
			return true
		}
	}
	return false
}

func TestPoolMembersWalkedAsBefore(t *testing.T) {
	card := poolCard()
	// a Starter plan's card: pools named, no model given to one
	starter := []QuotaWindow{
		{Name: "Claude Sonnet 4.6", Model: "claude-sonnet-4-6", Family: "Claude"},
		{Name: "GPT-OSS 120B", Model: "gpt-oss-120b", Family: "gpt-oss"},
		{Name: "Gemini 3 Flash", Model: "gemini-3-flash", Family: "Gemini"},
		{Name: "Gemini 3 Pro", Model: "gemini-3-pro", Family: "Gemini", Pool: "Gemini 3"},
		{Name: "7 days", Pool: "Claude & GPT"},
		{Name: "7 days", Pool: "Gemini"},
		{Name: "7 days", Pool: "GEMINI&&claude"},
		{Name: "7 days", Pool: "Gemini 3"},
		{Name: "7 days", Pool: ""},
	}
	models := []string{"", " ", "gemini-3.1-pro-high", "GEMINI-3.1-PRO", "gemini-3.1-pro", "gemini-3.8-flash",
		"gemini-3.8-flash-medium", "gemini-3.8-flash-extra-high", "claude-sonnet-4-6", "claude-opus-4-6-thinking",
		"gpt-oss-120b", "gpt-oss-120b-low", "gemini-3-flash-low", "-high", "x-minimal", "gpt-5"}
	for _, ws := range [][]QuotaWindow{card, starter} {
		for _, w := range ws {
			got, want := PoolMembers(ws, w), poolMembersBefore(ws, w)
			if HasPoolMembers(ws, w) != (len(want) > 0) {
				t.Fatalf("HasPoolMembers(%q) = %v, want %v", w.Pool, !(len(want) > 0), len(want) > 0)
			}
			if len(got) != len(want) {
				t.Fatalf("PoolMembers(%q) = %d members, want %d", w.Pool, len(got), len(want))
			}
			for i := range got {
				if got[i].Model != want[i].Model || got[i].Name != want[i].Name {
					t.Fatalf("PoolMembers(%q)[%d] = %q, want %q", w.Pool, i, got[i].Model, want[i].Model)
				}
			}
			for _, m := range models {
				if got, want := w.CountsIn(ws, m), countsInBefore(w, ws, m); got != want {
					t.Errorf("%q·%s CountsIn(%q) = %v, want %v", w.Pool, w.Name, m, got, want)
				}
			}
		}
	}
	for _, id := range []string{"", "-high", "a-high", "gemini-3.8-flash-extra-high", "x-extra-low", "high", "a-xhigh", "a-medium", "ahigh"} {
		f, l := splitAntigravityID(id)
		wf, wl := id, ""
		for _, e := range antigravityEffortWords {
			if b, ok := strings.CutSuffix(id, "-"+e.word); ok && b != "" {
				wf, wl = b, e.level
				break
			}
		}
		if f != wf || l != wl {
			t.Errorf("splitAntigravityID(%q) = %q, %q, want %q, %q", id, f, l, wf, wl)
		}
	}
}

// The Usage page counts every logged call against every pool window of
// its account (windowHolds, planSpends): each look made PoolMembers'
// copies and a string an effort word.
func TestCountsInAllocatesNothing(t *testing.T) {
	if raceOn {
		t.Skip("allocation bounds don't hold under -race")
	}
	card := poolCard()
	pools := []QuotaWindow{card[7], card[9]}
	n := testenv.AllocsPerRun(200, func() {
		for _, w := range pools {
			w.CountsIn(card, "gemini-3.8-flash-medium")
			w.CountsIn(card, "claude-opus-4-6-thinking")
			w.CountsIn(card, "gpt-5")
		}
	})
	if n != 0 {
		t.Fatalf("CountsIn over a pool window allocated %v times, want 0", n)
	}
}

func BenchmarkCountsInPool(b *testing.B) {
	card := poolCard()
	pools := []QuotaWindow{card[7], card[8], card[9], card[10]}
	models := []string{"gemini-3.8-flash-medium", "claude-opus-4-6-thinking", "gemini-3.1-pro-high", "gpt-5"}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		m := models[i%len(models)]
		for _, w := range pools {
			w.CountsIn(card, m)
		}
	}
}
