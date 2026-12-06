package plugin

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// The budgets a listing is given must add up: each account's models hook
// gets listWait, so a provider with two accounts listed back to back costs
// two, and a renewal waited for before the hook spends the hook's budget
// besides. One provider could then be allowed 35s (RENEW_WAIT 15s +
// listWait 20s) — over the 30s refreshDeadline and the editor's own
// budget — and one slow sign-in took every provider's list down with it
// (#4065).

// A two-account provider is listed with its accounts side by side: one
// provider costs one listWait, not one per account, and stays under the
// caller's budget. The test counts the hooks running together rather than
// timing them: a caller budget 1.5s over one hook's 3s was spent by a slow
// host on a busy macOS runner (#8420).
func TestProviderListCoversAccountsSideBySide(t *testing.T) {
	sandbox(t)
	oldList := pluginListWait
	pluginListWait = 10 * time.Second
	t.Cleanup(func() { pluginListWait = oldList })
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	// each account's hook waits, up to 5s (inside its listWait), for the
	// other to be running too, and writes down whether it was
	seen := filepath.Join(t.TempDir(), "seen")
	spec := filepath.Join(t.TempDir(), "plugin.mjs")
	js := fmt.Sprintf(`import fs from "node:fs";
let running = 0;
export default async () => ({
  config(c) { c.provider ??= {}; c.provider.budget = { name: "BudgetCo", models: { "b-1": { name: "B One" } } } },
  auth: { provider: "budget", methods: [{ type: "api", label: "API key" }] },
  provider: { id: "budget", models: async (p, a) => {
    running++
    const t0 = Date.now()
    while (running < 2 && Date.now() - t0 < 5000) await new Promise(r => setTimeout(r, 10))
    fs.appendFileSync(%q, a.auth.accountId + (running < 2 ? " alone" : " together") + "\n")
    await new Promise(r => setTimeout(r, 200))
    running--
    return p.models
  } }
})`, seen)
	if err := os.WriteFile(spec, []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(ctx, spec); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{"one", "two"} {
		if _, err := Import(ctx, "budget", map[string]any{"type": "oauth", "access": "a-" + who, "accountId": who + "@budget"}); err != nil {
			t.Fatal(err)
		}
	}
	ps, err := Providers(ctx)
	if err != nil {
		t.Fatalf("Providers: %v", err)
	}
	if len(ps) != 1 || ps[0].ID != "budget" || len(ps[0].Models) == 0 {
		t.Fatalf("Providers = %+v, want budget's models", ps)
	}
	if len(ps[0].Accounts) != 2 {
		t.Fatalf("Accounts = %+v, want both listed", ps[0].Accounts)
	}
	b, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(strings.ReplaceAll(string(b), " ", "="))
	sort.Strings(lines)
	if got := strings.Join(lines, " "); got != "one@budget=together two@budget=together" {
		t.Fatalf("the accounts' hooks ran %q, want both together", got)
	}
}

// A sign-in due for renewal is waited for before the models hook runs, and
// that wait spends the hook's own budget: one provider then costs one
// listWait in a listing, not listWait plus the renewal wait, so it stays
// under refreshDeadline and one renewing sign-in no longer takes the
// whole listing down with it (#4065).
func TestRenewalWaitSpendsTheListBudget(t *testing.T) {
	sandbox(t)
	// the renewal never finishes (a vendor stuck); the wait for it is
	// bounded by the host's own RENEW_WAIT (15s). The hook takes 10s and is
	// given listWait = 11s of its own, so back to back the provider costs
	// 25s — over the 20s refreshDeadline. With the wait spent out of the
	// hook's budget the listing ends at ~15s: the provider falls back, the
	// list stands.
	spec := filepath.Join(t.TempDir(), "plugin.mjs")
	js := `export default async () => ({
  config(c) { c.provider ??= {}; c.provider.renewbudget = { name: "RenewBudget", models: { "rb-1": { name: "RB One" } } } },
  auth: {
    provider: "renewbudget",
    methods: [{ type: "api", label: "API key" }],
    async refresh(auth) { await new Promise(ok => setTimeout(ok, 60000)); return { access: "a-1", refresh: auth.refresh + "+", expires: Date.now() + 3600e3 } }
  },
  provider: { id: "renewbudget", models: async p => { await new Promise(r => setTimeout(r, 10000)); return p.models } }
})`
	if err := os.WriteFile(spec, []byte(js), 0o600); err != nil {
		t.Fatal(err)
	}
	oldList, oldDeadline := pluginListWait, refreshDeadline
	pluginListWait, refreshDeadline = 11*time.Second, 20*time.Second
	t.Cleanup(func() { pluginListWait, refreshDeadline = oldList, oldDeadline })
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	abs, _ := filepath.Abs(spec)
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	soon := time.Now().Add(time.Minute).UnixMilli() // inside the 5-minute lead
	if _, err := Import(ctx, "renewbudget", map[string]any{"type": "oauth", "refresh": "r", "access": "old", "expires": soon, "accountId": "due@renewbudget"}); err != nil {
		t.Fatal(err)
	}
	UseCached(nil)

	Cached()
	Refreshed()
	if !refreshCacheGood() {
		t.Fatal("a renewal waited for before its provider's models hook took the whole listing past refreshDeadline")
	}
	ps, ok := Listed()
	if !ok || len(ps) != 1 || ps[0].ID != "renewbudget" {
		t.Fatalf("Listed = %+v, %v", ps, ok)
	}
	// the hook out of its own time is that provider's fallback, said so,
	// not a bare deadline for every provider
	if !ps[0].FellBack || !strings.Contains(ps[0].ListError, "didn't finish") {
		t.Fatalf("FellBack = %v, ListError = %q, want the hook given up on alone, said so", ps[0].FellBack, ps[0].ListError)
	}
}
