package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A Claude account's card that carries SignInEnds (within a week of its
// sign-in's end, or past it) says so on its line, as the app's card
// does (DIYgod on X); one without says nothing, and one that tells an
// error already says only that.
func TestSignInEndsOnTheUsageLine(t *testing.T) {
	now := time.Now()
	at := func(d time.Duration) *time.Time { t := now.Add(d); return &t }
	win := []provider.QuotaWindow{{Name: "5 hours", Used: 10}}
	qs := []provider.SubscriptionQuota{
		{Provider: "claude", Name: "Claude Code", User: "soon@example.com", Windows: win, SignInEnds: at(4*24*time.Hour + time.Hour)},
		{Provider: "claude", Name: "Claude Code", User: "day@example.com", Windows: win, SignInEnds: at(3 * time.Hour)},
		{Provider: "claude", Name: "Claude Code", User: "ended@example.com", Windows: win, SignInEnds: at(-time.Hour)},
		{Provider: "claude", Name: "Claude Code", User: "calm@example.com", Windows: win},
		{Provider: "claude", Name: "Claude Code", User: "broken@example.com", Error: "signed out", SignInEnds: at(-time.Hour)},
	}
	lines := quotaLines(qs, true, false, 200, now)
	line := func(who string) string {
		for _, l := range lines {
			if strings.Contains(l, who) {
				return l
			}
		}
		t.Fatalf("no line for %s in\n%s", who, strings.Join(lines, "\n"))
		return ""
	}
	for who, want := range map[string]string{"soon@": "sign-in ends in 5 days", "day@": "sign-in ends in 1 day", "ended@": "sign-in ran out"} {
		if l := line(who); !strings.Contains(l, want) {
			t.Errorf("%s: want %q in %q", who, want, l)
		}
	}
	for _, who := range []string{"calm@", "broken@"} {
		if l := line(who); strings.Contains(l, "sign-in") {
			t.Errorf("%s says a sign-in end: %q", who, l)
		}
	}

	lang = "zh"
	t.Cleanup(func() { lang = "en" })
	if l := strings.Join(quotaLines(qs[:1], true, false, 200, now), "\n"); !strings.Contains(l, "登录将在 5 天后失效") {
		t.Errorf("zh: %q", l)
	}
}
