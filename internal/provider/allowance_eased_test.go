package provider

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// toldEased registers an OnEased hook for the test alone and gives what
// it was told so far, as agent/user.
func toldEased(t *testing.T) func() []string {
	t.Helper()
	easedHooks.Lock()
	hooks := easedHooks.fs
	easedHooks.Unlock()
	t.Cleanup(func() {
		easedHooks.Lock()
		easedHooks.fs = hooks
		easedHooks.Unlock()
	})
	var mu sync.Mutex
	var told []string
	OnEased(func(agent, user string, _ func(string) bool) {
		mu.Lock()
		told = append(told, agent+"/"+user)
		mu.Unlock()
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), told...)
	}
}

// mayne_wong on X (agy-cli 0.1.204): an account refused till a reset 115h
// on, its model's window read 90% used then, had its plan upgraded, and
// magpie answered the refusal locally till it restarted: no reading had
// found the window full, so none told it renewed, and its reset was not a
// later cycle. A reading that finds a window clearly roomier than the last
// tells it eased (OnEased): used 10 points or more less, or its reset 10
// minutes or more sooner. A reading alike, one a little roomier (a window
// counting down by itself, a reset said in seconds from now), one that
// failed, or one without that window tells nothing; nor does one renewed
// (OnRenewed tells it).
func TestPluginAccountToldEased(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	startWithNoAllowancesRead(t)
	told := toldEased(t)
	const agent, user = "plugin:agy-eased", "me@example.com"
	far := time.Now().Add(115 * time.Hour).Truncate(time.Second)
	var mu sync.Mutex
	var reading map[string]SubscriptionQuota
	read := func(used float64, resets time.Time, name string, failed bool) {
		t.Helper()
		mu.Lock()
		q := SubscriptionQuota{Provider: agent, Windows: []QuotaWindow{
			{Name: name, Model: "claude-opus-4-6", Used: used, Span: 7 * 24 * time.Hour, ResetsAt: &resets},
		}}
		if failed {
			q = SubscriptionQuota{Provider: agent, Windows: []QuotaWindow{}, Error: "agy usage failed"}
		}
		reading = map[string]SubscriptionQuota{user: q}
		mu.Unlock()
		readAllowancesAgain(t, agent)
	}
	LoginUsageVia(func(_ context.Context, a string) map[string]SubscriptionQuota {
		mu.Lock()
		defer mu.Unlock()
		if a != agent {
			return map[string]SubscriptionQuota{}
		}
		return reading
	})
	t.Cleanup(func() { LoginUsageVia(nil) })
	tellsSo := func(what string, n int) {
		t.Helper()
		got := told()
		if len(got) != n {
			t.Fatalf("%s: told %v, want %d", what, got, n)
		}
		for _, s := range got {
			if s != agent+"/"+user {
				t.Fatalf("%s: told %v", what, got)
			}
		}
	}
	const opus = "Claude Opus 4.6"
	read(90, far, opus, false)
	tellsSo("the first reading", 0)
	read(90, far, opus, false)
	tellsSo("read alike", 0)
	read(85, far.Add(-30*time.Second), opus, false)
	tellsSo("a little roomier", 0)
	read(0, far, opus, true)
	tellsSo("a reading that failed", 0)
	read(5, far, "Gemini 3 Pro", false)
	tellsSo("another window read", 0)
	read(90, far, opus, false)
	tellsSo("its window read again as it was", 0)
	read(5, far, opus, false) // the plan upgraded
	tellsSo("used 85 points less", 1)
	read(5, far.Add(-110*time.Hour), opus, false)
	tellsSo("its reset 110h sooner", 2)

	// a window read full, then less than full, is renewed: told so, not
	// eased
	renewed := toldRenewed(t)
	read(100, far, opus, false)
	read(5, far, opus, false)
	if got := renewed(); strings.Join(got, " ") != agent+"/"+user {
		t.Fatalf("renewed: told %v", got)
	}
	tellsSo("renewed, not eased", 2)
}
