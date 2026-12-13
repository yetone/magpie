package provider

import (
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
