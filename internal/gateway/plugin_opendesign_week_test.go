package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// openDesignWindows are an account's windows as Open Design's plugin
// (packages/opendesign allowances, 0.1.32) turns the vendor's
// billing/preflight codingPlan.windows into magpie's: shortest first,
// the share to a tenth, the exact count in credits.
func openDesignWindows(fiveUsed, weekUsed float64, fiveReset, weekReset time.Time) []map[string]any {
	const fiveLimit, weekLimit = 50000, 150000
	row := func(name string, span int, used, limit float64, reset time.Time) map[string]any {
		return map[string]any{
			"name": name, "used": float64(int(used/limit*1000+0.5)) / 10, "span": span,
			"resetsAt": reset.UTC().Format(time.RFC3339),
			"display":  fmt.Sprintf("%gk / %gk credits", used/1000, limit/1000),
			"amount":   used, "limit": limit, "unit": "credits",
		}
	}
	return []map[string]any{
		row("5 hours", 18000, fiveUsed, fiveLimit, fiveReset),
		row("7 days", 604800, weekUsed, weekLimit, weekReset),
	}
}

// gaubeebangeel on X: an Open Design account whose 7 days is used up
// while its 5 hours has room is still sent requests. Any window used up
// puts the account behind one with room, the week as much as the five
// hours, under every routing: In order and In turn sent it requests in
// its turn, and Open Design answers them on the wallet.
func TestPluginOpenDesignWeekUsedUpHolds(t *testing.T) {
	bun := testenv.Bun(t)
	fresh(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_ID", "opendesign")
	t.Setenv("FAKE_NO_FREE", "1") // a free model isn't held by a used-up window
	windows := filepath.Join(t.TempDir(), "windows.json")
	t.Setenv("FAKE_WINDOWS", windows)
	t.Cleanup(plugin.Settle)
	old := allowances
	allowances = provider.Allowances
	t.Cleanup(func() { allowances = old })

	var mu sync.Mutex
	var tried []string
	up := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		who := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer fresh-r-")
		mu.Lock()
		tried = append(tried, who)
		mu.Unlock()
		// Open Design answers past the plan on the wallet balance
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","content":"from `+who+`"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer up.Close()

	now := time.Now()
	fiveReset, weekReset := now.Add(3*time.Hour), now.Add(4*24*time.Hour)
	write := func(t *testing.T, accts map[string][]map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(accts)
		tmp := windows + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, windows); err != nil {
			t.Fatal(err)
		}
	}
	usage := func(t *testing.T, accts map[string][]map[string]any) {
		t.Helper()
		write(t, accts)
		for u := range accts {
			provider.StaleAllowance("plugin:opendesign", u)
		}
		deadline := time.Now().Add(time.Minute)
		for {
			got := provider.Allowances("plugin:opendesign")
			n := 0
			for u, ws := range accts {
				week := ws[1]["used"].(float64)
				for _, l := range got[u] {
					if l.Name == "7 days" && l.Used == week {
						n++
					}
				}
			}
			if n == len(accts) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("routing never read the windows: %+v", got)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	// a: the 7 days used up, the 5 hours with room (32.5%), or the
	// other way round; b has room in both
	weekOut := openDesignWindows(16251, 150000, fiveReset, weekReset)
	fiveOut := openDesignWindows(50000, 60000, fiveReset, weekReset)
	room := openDesignWindows(4000, 30000, fiveReset, weekReset)
	spent := weekOut
	write(t, map[string][]map[string]any{"a@fake": spent, "b@fake": room})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	for _, team := range []string{"a", "b"} {
		st, err := provider.StartPluginSignIn("opendesign", 1, map[string]string{"where": "work", "team": team})
		if err != nil {
			t.Fatal(err)
		}
		if err := provider.SubmitSignInCallback(st.ID, "good"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if p, err := provider.Find("opendesign"); err != nil || !p.IsPlugin() {
		t.Fatalf("Find(opendesign) = %+v, %v; want the plugin's", p, err)
	}
	if err := provider.SwitchLogin("opendesign", "a@fake"); err != nil {
		t.Fatal(err)
	}

	s := New()
	conv := "hello"
	ask := func(t *testing.T) (int, string, []string) {
		t.Helper()
		mu.Lock()
		tried = nil
		mu.Unlock()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"opendesign/fake-1","stream":true,"messages":[{"role":"user","content":"`+conv+`"}]}`))
		s.Handler().ServeHTTP(rec, req)
		mu.Lock()
		defer mu.Unlock()
		return rec.Code, rec.Body.String(), append([]string(nil), tried...)
	}

	routings := []string{"", provider.Ordered, provider.Rotate, provider.LeastUsed, provider.Pace, provider.Weighted, provider.FreeFirst, provider.Fastest, provider.Drain, provider.PaceDrain}
	for _, routing := range routings {
		for _, shape := range []struct {
			name string
			a    []map[string]any
		}{{"7 days used up", weekOut}, {"5 hours used up", fiveOut}} {
			t.Run(cmpOr(routing, "smart")+", "+shape.name, func(t *testing.T) {
				if err := provider.SetRouting("opendesign", routing); err != nil {
					t.Fatal(err)
				}
				usage(t, map[string][]map[string]any{"a@fake": shape.a, "b@fake": room})
				for i := range 4 {
					code, body, seen := ask(t)
					if code != 200 || strings.Join(seen, " ") != "b" {
						t.Fatalf("request %d: %d %s (tried %v), want b alone", i, code, body, seen)
					}
				}
			})
		}
	}

	// In turn spreads new conversations over the accounts the fewest are
	// on (leastHeld): a, on none, is still behind b with room
	t.Run("rotate, new conversations", func(t *testing.T) {
		if err := provider.SetRouting("opendesign", provider.Rotate); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conv = "hello" })
		usage(t, map[string][]map[string]any{"a@fake": weekOut, "b@fake": room})
		for i := range 4 {
			conv = fmt.Sprintf("new conversation %d", i)
			if code, body, seen := ask(t); code != 200 || strings.Join(seen, " ") != "b" {
				t.Fatalf("conversation %d: %d %s (tried %v), want b alone", i, code, body, seen)
			}
		}
	})

	// both used up: past the Design Plan, Open Design bills the request
	// to the account's wallet, which magpie doesn't spend unless the
	// account is let (provider.SpendsWallet). Neither is asked, under
	// any routing, and the caller is told why, as with every account
	// used up.
	for _, routing := range []string{"", provider.Ordered, provider.Rotate, provider.Weighted} {
		t.Run(cmpOr(routing, "smart")+", both used up", func(t *testing.T) {
			if err := provider.SetRouting("opendesign", routing); err != nil {
				t.Fatal(err)
			}
			usage(t, map[string][]map[string]any{"a@fake": weekOut, "b@fake": fiveOut})
			code, body, seen := ask(t)
			if code != http.StatusTooManyRequests || len(seen) != 0 || !strings.Contains(body, "wallet balance") {
				t.Fatalf("both used up: %d %s (tried %v), want 429 naming the wallet, none asked", code, body, seen)
			}
		})
	}

	// a let spend its wallet: asked once every account with room is used
	// up, b, not let, still held
	t.Run("both used up, a let spend its wallet", func(t *testing.T) {
		if err := provider.SetRouting("opendesign", provider.Ordered); err != nil {
			t.Fatal(err)
		}
		if err := provider.SetSpendsWallet("opendesign", "A@fake", true); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { provider.SetSpendsWallet("opendesign", "a@fake", false) })
		usage(t, map[string][]map[string]any{"a@fake": fiveOut, "b@fake": weekOut})
		for i := range 2 {
			if code, body, seen := ask(t); code != 200 || strings.Join(seen, " ") != "a" {
				t.Fatalf("request %d: %d %s (tried %v), want a alone", i, code, body, seen)
			}
		}
	})
}
