package provider

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/filememo"
)

// DD on Discord: a setup-token account's Claude Code was offered Claude
// Mythos 5.2, but magpie's list lacked it, and a request for it was
// answered 404 by magpie itself. A setup-token's .claude.json names no
// organization or account, so its model catalog, tok-<hex>-cc.json in
// the account's own config directory, was never read. It is now; one in
// Claude Code's own folder, which keeps every token's that ran there, is
// still not this account's.
func TestClaudeSetupTokenCatalog(t *testing.T) {
	home := claudeHome(t)
	claudeSignIn(t, home, time.Now().Add(time.Hour))
	claudeBase = "http://127.0.0.1:1" // asked nothing
	fableCatalogs(t, home)
	forgetAccountCaches()
	rememberLogins(true)
	user, err := AddClaudeSetupToken(testSetupToken)
	if err != nil {
		t.Fatal(err)
	}
	// the config directory its Claude Code runs in, as made for its first run
	if _, err := claudeSavedDir(user); err != nil {
		t.Fatal(err)
	}
	mythos := strings.NewReplacer(`"claude-fable-5-2"`, `"claude-mythos-5-2"`, `"Fable 5.2"`, `"Mythos 5.2"`, `"Fable"`, `"Mythos"`).Replace(fableCatalog)
	put := func(dir, name string) {
		t.Helper()
		d := filepath.Join(dir, "cache", "model-catalog")
		os.MkdirAll(d, 0o755)
		if err := os.WriteFile(filepath.Join(d, name), []byte(mythos), 0o600); err != nil {
			t.Fatal(err)
		}
		filememo.Forget()
	}
	listed := func() []string {
		t.Helper()
		ForgetAccounts()
		return modelIDs(claudeModels())
	}
	resolves := func() bool {
		ForgetAccounts()
		p, model, ok := Resolve("claude-mythos-5-2")
		return ok && p.ID == "claude" && model == "claude-mythos-5-2"
	}
	if ids := listed(); slices.Contains(ids, "claude-mythos-5-2") {
		t.Fatalf("baseline lists Mythos 5.2: %v", ids)
	}

	// another token's catalog in Claude Code's own folder: not this account's
	put(filepath.Join(home, ".claude"), "tok-0123456789ab-cc.json")
	if ids := listed(); slices.Contains(ids, "claude-mythos-5-2") {
		t.Fatalf("a token catalog in Claude Code's own folder listed: %v", ids)
	}

	put(claudeAccountDir(user), "tok-abcdef012345-cc.json")
	if ids := listed(); !slices.Contains(ids, "claude-mythos-5-2") {
		t.Fatalf("the setup-token account's own catalog not read: %v", ids)
	}
	if cm, ok := claudeModelsOf(user); !ok || !slices.ContainsFunc(cm.extra, func(x claudeExtra) bool { return x.id == "claude-mythos-5-2" }) {
		t.Errorf("claudeModelsOf(%s) = %+v %v", user, cm, ok)
	}
	if has, ok := claudeLists(user, "claude-mythos-5-2"); !ok || !has {
		t.Errorf("claudeLists(setup-token) = %v %v", has, ok)
	}
	// the Claude Code sign-in, whose catalog says nothing of it, comes after
	if has, ok := claudeLists("catalog-repro@example.com", "claude-mythos-5-2"); ok && has {
		t.Errorf("the account without it lists it")
	}
	if !resolves() {
		t.Error("claude-mythos-5-2 doesn't resolve to the Claude provider: magpie answers 404 itself")
	}
}

// DD on Discord again: the setup-token account's catalog was ten days old
// and had no Mythos 5.2, so reading it wasn't enough. A bare claude-* id
// no provider lists is the Claude subscription's for the gateway
// (ClaudeUnlisted), whose account Anthropic then answers for, as it would
// Claude Code run there; another vendor's id, or one with no Claude
// account on, is still unknown, and Resolve still says unknown.
func TestClaudeUnlistedModelGoesToTheSubscription(t *testing.T) {
	home := claudeHome(t)
	claudeBase = "http://127.0.0.1:1" // asked nothing
	fableCatalogs(t, home)
	unlisted := func(id string) (string, string, bool) {
		ForgetAccounts()
		p, model, ok := ClaudeUnlisted(id)
		return p.ID, model, ok
	}
	if pid, _, ok := unlisted("claude-mythos-5-2"); ok {
		t.Fatalf("with no Claude account, claude-mythos-5-2 went to %q", pid)
	}

	claudeSignIn(t, home, time.Now().Add(time.Hour))
	forgetAccountCaches()
	if ids := modelIDs(claudeModels()); slices.Contains(ids, "claude-mythos-5-2") {
		t.Fatalf("baseline lists Mythos 5.2: %v", ids)
	}
	if _, _, ok := Resolve("claude-mythos-5-2"); ok {
		t.Fatal("Resolve takes an unlisted id as known")
	}
	for _, id := range []string{"claude-mythos-5-2", " claude-mythos-5-2[1m]"} {
		if pid, model, ok := unlisted(id); !ok || pid != "claude" || model != "claude-mythos-5-2" {
			t.Errorf("%q = %q %q %v, want the Claude subscription's: magpie answers 404 itself", id, pid, model, ok)
		}
	}
	if has, ok := claudeLists("catalog-repro@example.com", "claude-mythos-5-2"); ok && !has {
		t.Errorf("the account turns the unlisted model away")
	}
	for _, id := range []string{"gpt-9-unlisted", "mythos-5-2", "claude-", "claude-x/y", "anthropic/claude-mythos-5-2"} {
		if pid, _, ok := unlisted(id); ok {
			t.Errorf("%q went to %q", id, pid)
		}
	}
}

// DD on Discord, the setup-token account's catalog folder had only
// tok-<hex>-cc.badges.json, each model's id and section in the same
// envelope (the shape below is Claude Code's, from a real file), so
// nothing was read. Its ids are read now, and when it is newer than the
// full catalog its list is the account's, with the full one's details.
func TestClaudeSetupTokenBadgesCatalog(t *testing.T) {
	home := claudeHome(t)
	claudeSignIn(t, home, time.Now().Add(time.Hour))
	claudeBase = "http://127.0.0.1:1" // asked nothing
	fableCatalogs(t, home)
	forgetAccountCaches()
	rememberLogins(true)
	user, err := AddClaudeSetupToken(testSetupToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := claudeSavedDir(user); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(claudeAccountDir(user), "cache", "model-catalog")
	os.MkdirAll(dir, 0o755)
	put := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		filememo.Forget()
		ForgetAccounts()
	}
	badges := func(at int64) string {
		return fmt.Sprintf(`{"version":2,"fetchedAt":%d,"staleAt":%d,"catalog":{"surface":"cc","config":{"id":"cc","models":[{"id":"claude-opus-5-5","section":"main"},{"id":"claude-mythos-5-2","section":"main"},{"id":"claude-fable-5-2","section":"main"},{"id":"claude-haiku-4-5-20251001","section":"overflow"}]}}}`, at, at+3723199)
	}
	extra := func(id string) (claudeExtra, bool) {
		cm, ok := claudeModelsOf(user)
		if !ok {
			t.Fatalf("claudeModelsOf(%s) unknown", user)
		}
		i := slices.IndexFunc(cm.extra, func(x claudeExtra) bool { return x.id == id })
		if i < 0 {
			return claudeExtra{}, false
		}
		return cm.extra[i], true
	}
	if _, ok := extra("claude-mythos-5-2"); ok {
		t.Fatal("baseline lists Mythos 5.2")
	}

	// only the badges: its ids are the account's
	put("tok-abcdef012345-cc.badges.json", badges(1796044474981))
	if _, ok := extra("claude-mythos-5-2"); !ok {
		t.Fatal("the badges catalog's Mythos 5.2 not read")
	}
	if has, ok := claudeLists(user, "claude-mythos-5-2"); !ok || !has {
		t.Errorf("claudeLists(setup-token) = %v %v", has, ok)
	}

	// an older full catalog beside it lends its details, the list the
	// badges'
	put("tok-abcdef012345-cc.json", fableCatalog) // fetched 1763100000000
	if _, ok := extra("claude-mythos-5-2"); !ok {
		t.Error("an older full catalog took Mythos 5.2 away")
	}
	if f, ok := extra("claude-fable-5-2"); !ok || f.name != "Fable 5.2" || f.context != 1000000 {
		t.Errorf("Fable 5.2 without the full catalog's details: %+v %v", f, ok)
	}

	// a full catalog fetched after the badges is the account's whole
	put("tok-abcdef012345-cc.badges.json", badges(1700000000000))
	if _, ok := extra("claude-mythos-5-2"); ok {
		t.Error("an older badges catalog's Mythos 5.2 listed over the newer full one")
	}
}
