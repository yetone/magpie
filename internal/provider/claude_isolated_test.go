package provider

// #9811 (recih): Claude accounts kept apart from Claude Code. With the
// mode on, magpie never reads, writes or moves Claude Code's own sign-in
// (~/.claude, ~/.claude.json); every account, the first too, lives in
// magpie's own claude-accounts directory, the keep-alive covers each one,
// and nothing switches Claude Code to another account.

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// claudeCodeOwnFiles is every file of Claude Code's own under home, with a
// hash of its bytes and its modification time: what magpie must leave as
// it was.
func claudeCodeOwnFiles(t *testing.T, home string) map[string]string {
	t.Helper()
	out := map[string]string{}
	add := func(p string, info fs.FileInfo) {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out[p] = fmt.Sprintf("%x %s", sha256.Sum256(b), info.ModTime())
	}
	if info, err := os.Stat(filepath.Join(home, ".claude.json")); err == nil {
		add(filepath.Join(home, ".claude.json"), info)
	}
	err := filepath.Walk(filepath.Join(home, ".claude"), func(p string, info fs.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		add(p, info)
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return out
}

func TestClaudeIsolatedLeavesClaudeCodeAlone(t *testing.T) {
	prof, creds := claudeThree(t) // team@ and max@ saved, Claude Code on pro@
	home, _ := os.UserHomeDir()
	keepAliveClean(t)
	var text atomic.Value
	text.Store(resetsAhead("Current week (all models): 1% used · resets Nov 6 at 11am (Asia/Dubai)"))
	fakeClaudeUsage(t, &text, nil)
	var mu sync.Mutex
	var dirs []string
	UsageClaudeVia(func(_ context.Context, dir string) (string, error) {
		mu.Lock()
		dirs = append(dirs, dir)
		mu.Unlock()
		return text.Load().(string), nil
	})
	runs := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := slices.Clone(dirs)
		dirs = nil
		slices.Sort(out)
		return out
	}
	pro, max, team := "pro@x.com", "max@x.com", "team@x.com · Acme"
	if err := SetLoginOn("claude", max, true); err != nil {
		t.Fatal(err)
	}
	if err := SetClaudeIsolated("claude", true); err != nil {
		t.Fatal(err)
	}
	if !ClaudeIsolated() {
		t.Fatal("the mode wasn't kept")
	}
	before := claudeCodeOwnFiles(t, home)
	if len(before) < 2 {
		t.Fatalf("Claude Code's own files: %v", before)
	}
	logins := func() map[string]Login {
		forgetAccountCaches()
		m := map[string]Login{}
		for _, l := range Logins("claude") {
			m[l.User] = l
		}
		return m
	}

	// none is Claude Code's: its own account waits for a sign-in in magpie
	ls := logins()
	for u, l := range ls {
		if l.Active {
			t.Fatalf("%s is listed as Claude Code's own: %+v", u, ls)
		}
	}
	if ls[pro].Lapsed != claudeIsolatedLapse {
		t.Fatalf("Claude Code's own account says %q, want %q", ls[pro].Lapsed, claudeIsolatedLapse)
	}
	if _, err := claudeSavedDir(pro); err == nil {
		t.Fatal("Claude Code's own sign-in is served from a copy of it")
	}

	// nothing moves Claude Code's sign-in: not a used-up account, not a
	// pick, not a new order, neither Only switch nor Keep signed in to
	for u, used := range map[string]float64{pro: 1, max: 0.1, team: 1} {
		NoteClaudeLimits(u, []ClaudeLimit{{Kind: "five_hour", Used: used, ResetsAt: time.Now().Add(time.Hour).Unix()}})
	}
	if to, err := SwitchWhenSpent(context.Background(), "claude"); to != "" || err != nil {
		t.Fatalf("a used-up account moved Claude Code to %q (%v)", to, err)
	}
	if _, to, _, ok := NextLogin(context.Background(), "claude"); ok {
		t.Fatalf("NextLogin would move Claude Code to %q", to)
	}
	if err := SwitchLogin("claude", max); !errors.Is(err, errClaudeIsolated) {
		t.Fatalf("a pick signed Claude Code in: %v", err)
	}
	if err := SetSwitchOnly("claude", true); !errors.Is(err, errClaudeIsolated) {
		t.Fatalf("Only switch turned on: %v", err)
	}
	if err := SetKeepLogin("claude", true); !errors.Is(err, errClaudeIsolated) {
		t.Fatalf("Keep signed in to turned on: %v", err)
	}
	if m := SignInMovesOf("claude"); m != nil {
		t.Fatalf("the page says Claude Code's sign-in moves: %+v", m)
	}

	// the order is the gateway's alone: team@, seen before max@, is first
	// once moved first, and off like any other, the next on is first
	loginsMu.Lock()
	sl := readLogins()
	for i := range sl {
		if sl[i].User == max {
			sl[i].Seen = time.Now().UTC().Add(time.Minute).Truncate(time.Second)
		}
	}
	if err := writeLogins(sl); err != nil {
		t.Fatal(err)
	}
	loginsMu.Unlock()
	if err := SetLoginOn("claude", team, true); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountOrder("claude", []string{team, max, pro}); err != nil {
		t.Fatal(err)
	}
	if u := claudeStandIn(readLogins()); u != team {
		t.Fatalf("the gateway's first is %q, want %q, the first in the order", u, team)
	}
	if err := SetLoginOn("claude", team, false); err != nil {
		t.Fatal(err)
	}
	if u := claudeStandIn(readLogins()); u != max {
		t.Fatalf("with %s off the gateway's first is %q, want %q", team, u, max)
	}
	// and the gateway runs it in its own directory, never in Claude Code's
	forgetAccountCaches()
	p, err := Find("claude")
	if err != nil || p.Account == nil || p.Account.User != max || p.Account.AgentsOwn() {
		t.Fatalf("the gateway's Claude: %+v, %v", p.Account, err)
	}
	if dir, err := p.Account.token(context.Background()); err != nil || dir != claudeAccountDir(max) {
		t.Fatalf("the gateway runs %s in %q (%v)", max, dir, err)
	}

	// signed in again in magpie, Claude Code's own account is magpie's too,
	// in a directory of its own, beside Claude Code's untouched sign-in
	l, err := claudeLogin(claudeCredentials{OAuth: claudeAuth{AccessToken: "tok-pro-magpie", RefreshToken: "r-pro-magpie",
		ExpiresAt: time.Now().Add(time.Hour).UnixMilli(), SubscriptionType: "pro"}},
		map[string]any{"emailAddress": pro, "organizationUuid": "org-" + pro, "organizationName": pro + "'s Organization"})
	if err != nil {
		t.Fatal(err)
	}
	if using, err := addLogin(l); err != nil || using {
		t.Fatalf("a sign-in in magpie signed Claude Code in (%v, %v)", using, err)
	}
	if ls := logins(); ls[pro].Lapsed != "" || ls[pro].Active {
		t.Fatalf("signed in again in magpie: %+v", ls[pro])
	}
	if dir, err := claudeSavedDir(pro); err != nil || dir != claudeAccountDir(pro) {
		t.Fatalf("its own directory: %q, %v", dir, err)
	}

	// the keep-alive runs Claude Code in every account's own directory,
	// Claude Code's own account's included, and never in Claude Code's
	runs()
	rs := RenewLogins(context.Background(), 0)
	want := []string{claudeAccountDir(max), claudeAccountDir(pro), claudeAccountDir(team)}
	slices.Sort(want)
	if got := runs(); !slices.Equal(got, want) {
		t.Fatalf("the keep-alive ran Claude Code in %q, want %q (%+v)", got, want, rs)
	}
	for _, r := range rs {
		if !r.Renewed || r.Err != "" {
			t.Fatalf("renew %s: %+v", r.User, rs)
		}
	}

	// the account removed: nothing is signed in in its place
	if err := ForgetLogin("claude", team); err != nil {
		t.Fatal(err)
	}
	if after := claudeCodeOwnFiles(t, home); !maps.Equal(before, after) {
		t.Fatalf("Claude Code's own files changed:\nbefore %v\nafter  %v", before, after)
	}

	// Claude Code signs in to another account by itself: magpie doesn't
	// read it, so the account magpie keeps is as it signed it in
	prof(max, max+"'s Organization")
	creds("max-by-claude-code", "max")
	forgetAccountCaches()
	rememberLogins(true)
	for _, sl := range readLogins() {
		if sl.Agent == "claude" && sl.User == max && strings.Contains(string(sl.Auth), "max-by-claude-code") {
			t.Fatal("Claude Code's own sign-in was read into magpie's account")
		}
	}

	// turned off, Claude Code's own sign-in is read again, and the
	// accounts signed in while it was on are kept
	if err := SetClaudeIsolated("claude", false); err != nil {
		t.Fatal(err)
	}
	ls = logins()
	if !ls[max].Active || ls[max].Lapsed != "" {
		t.Fatalf("turned off, Claude Code's own account isn't listed as its own: %+v", ls)
	}
	if _, ok := ls[pro]; !ok {
		t.Fatalf("an account signed in while it was on is gone: %+v", ls)
	}
}
