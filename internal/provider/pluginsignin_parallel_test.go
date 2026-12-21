package provider

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// Both sign-ins start before the first account is saved. Trading the codes
// in reverse order must keep both accounts, each with its own proxy.
func TestParallelPluginSignIns(t *testing.T) {
	bun := testenv.Bun(t)
	claudeHome(t)
	datedCatalog(t) // Keep provider discovery off the network.
	t.Setenv("MAGPIE_BUN", bun)
	dir := t.TempDir()
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	marker := filepath.Join(dir, "canceled")
	src := fmt.Sprintf(`
import { writeFileSync } from "node:fs"
const authorize = async ({ name }) => ({
  url: "https://fake.invalid/" + name, method: "code",
  cancel: () => writeFileSync(%q, name),
  callback: async code => code === name
    ? { type: "success", refresh: "r-" + name, access: "a", expires: 0, accountId: name }
    : { type: "failed", error: "wrong session" },
})
const shared = { type: "oauth", label: "Shared", prompts: [{ type: "text", key: "name", message: "Name?" }], authorize }
export const TestPlugin = async () => ({
  auth: { provider: "parallelco", methods: [shared, { ...shared, label: "Isolated", parallel: true }] },
})
`, marker)
	path := filepath.Join(dir, "index.js")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Add(ctx, path); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	start := func(method int, name, proxy string) string {
		t.Helper()
		s, err := StartPluginSignInWith("parallelco", method, map[string]string{"name": name}, SignInOptions{Proxy: &proxy})
		if err != nil || s.State != "waiting" || s.ID == "" {
			t.Fatalf("start %s: %+v, %v", name, s, err)
		}
		t.Cleanup(func() { CancelSignIn(s.ID) })
		return s.ID
	}
	const via = "http://127.0.0.1:9876"
	a := start(1, "a", "direct")
	b := start(1, "b", via)
	if st, ok := SignInStatus(a); !ok || st.State != "waiting" || a == b {
		t.Fatalf("second independent sign-in displaced the first: %+v, found=%v", st, ok)
	}
	c := start(1, "c", "direct")
	CancelSignIn(c)
	for {
		if got, _ := os.ReadFile(marker); string(got) == "c" {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("plugin did not receive the cancellation for c")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, pair := range []struct{ id, name string }{{b, "b"}, {a, "a"}} {
		if err := SubmitSignInCallback(pair.id, pair.name); err != nil {
			t.Fatal(err)
		}
	}
	// Complete another pair together. Neither account's proxy should be lost.
	const east, west = "http://127.0.0.1:9877", "http://127.0.0.1:9878"
	d, e := start(1, "d", east), start(1, "e", west)
	done := make(chan error, 1)
	go func() { done <- SubmitSignInCallback(d, "d") }()
	err := SubmitSignInCallback(e, "e")
	if other := <-done; err != nil || other != nil {
		t.Fatalf("concurrent callbacks: %v, %v", err, other)
	}
	for name, id := range map[string]string{"a": a, "b": b, "d": d, "e": e} {
		if st, ok := SignInStatus(id); !ok || st.State != "done" || st.User != name || st.Error != "" {
			t.Fatalf("finish %s: %+v", name, st)
		}
	}
	for name, want := range map[string]string{"a": "direct", "b": via, "d": east, "e": west} {
		if got := ProxyOfLogin("parallelco", name); got != want || PluginAccountKey("parallelco", name) == "" {
			t.Errorf("account %s missing or wrong proxy: got %q, want %q", name, got, want)
		}
	}
	old := start(0, "old", "direct")
	start(0, "new", "direct")
	if _, ok := SignInStatus(old); ok {
		t.Fatal("shared sign-in survived its replacement")
	}
}
