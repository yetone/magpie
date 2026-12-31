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

// agyPools is an agy-tui account's reading as its plugin (0.1.102) makes
// it, two pools each with its models' own weeks and its own 7 days and 5
// hours set aside; gemini is the Gemini pool's model here, other the
// Claude & GPT pool's.
func agyPools(gemini, other string, geminiWeek, geminiFive float64, week, five time.Time) []map[string]any {
	w, f := week.UTC().Format(time.RFC3339), five.UTC().Format(time.RFC3339)
	return []map[string]any{
		{"name": "Claude Opus 5.5", "model": other, "family": "Claude", "pool": "Claude & GPT", "models": []string{other}, "used": 0, "span": 604800, "resetsAt": w},
		{"name": "Gemini 3.8 Flash", "model": gemini, "family": "Gemini", "pool": "Gemini", "models": []string{gemini}, "used": geminiWeek, "span": 604800, "resetsAt": w},
		{"name": "7 days", "pool": "Gemini", "aside": true, "models": []string{gemini}, "used": geminiWeek, "span": 604800, "resetsAt": w},
		{"name": "5 hours", "pool": "Gemini", "aside": true, "models": []string{gemini}, "used": geminiFive, "span": 18000, "resetsAt": f},
		{"name": "7 days", "pool": "Claude & GPT", "aside": true, "models": []string{other}, "used": 0, "span": 604800, "resetsAt": w},
		{"name": "5 hours", "pool": "Claude & GPT", "aside": true, "models": []string{other}, "used": 0, "span": 18000, "resetsAt": f},
	}
}

// chet030714 on X: an agy-tui account with Caps by window, Gemini's 7
// days at 90%, read at 8.6% left (91.4% used), still took every Gemini
// request. magpie reads agy-tui's usage only when the user refreshes its
// card, and routing took none of what that read. Now the account's kept
// reading holds it: A first in order, its Gemini model goes to B, its
// Claude model still to A, and nothing reads agy-tui's usage but the
// refresh.
func TestAgyTUIWindowCapHoldsItsPool(t *testing.T) {
	agyTUIWindowCapHoldsItsPool(t)
}

// Nothing one test's accounts said is known of the next one's in the same
// process: A, past its cap at the end of the first, serves the first request
// of the second (#12113).
func TestFreshForgetsAllowances(t *testing.T) {
	t.Run("first", agyTUIWindowCapHoldsItsPool)
	t.Run("again", agyTUIWindowCapHoldsItsPool)
}

func agyTUIWindowCapHoldsItsPool(t *testing.T) {
	bun := testenv.Bun(t)
	fresh(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_ID", "agy-tui")
	windows := filepath.Join(t.TempDir(), "windows.json")
	t.Setenv("FAKE_WINDOWS", windows)
	t.Cleanup(plugin.Settle)
	old := allowances
	allowances = provider.Allowances
	t.Cleanup(func() { allowances = old })

	now := time.Now()
	week, five := now.Add(72*time.Hour), now.Add(2*time.Hour)
	raw, _ := json.Marshal(map[string]any{
		"a@fake": agyPools("fake-1", "fake-claude", 91.4, 60, week, five),
		"b@fake": agyPools("fake-1", "fake-claude", 10, 5, week, five),
	})
	if err := os.WriteFile(windows, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var tried []string
	up := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		who := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer fresh-r-")
		mu.Lock()
		tried = append(tried, who)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if r.URL.Path == "/v1/messages" {
			for _, e := range []string{
				`{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"fake-claude","content":[],"usage":{"input_tokens":1,"output_tokens":0}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"from ` + who + `"}}`,
				`{"type":"content_block_stop","index":0}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
				`{"type":"message_stop"}`,
			} {
				fmt.Fprintf(w, "data: %s\n\n", e)
			}
			return
		}
		fmt.Fprint(w, `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","content":"from `+who+`"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer up.Close()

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
		st, err := provider.StartPluginSignIn("agy-tui", 1, map[string]string{"where": "work", "team": team})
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
	if ls := provider.Logins("agy-tui"); len(ls) != 2 {
		t.Fatalf("accounts %+v", ls)
	}
	if err := provider.SwitchLogin("agy-tui", "a@fake"); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetRouting("agy-tui", provider.Ordered); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetWindowCap("agy-tui", "a@fake", "Gemini · 7 days", 90); err != nil {
		t.Fatal(err)
	}

	s := New()
	served := func(t *testing.T, model, want string) {
		t.Helper()
		mu.Lock()
		tried = nil
		mu.Unlock()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"`+model+`","stream":true,"messages":[{"role":"user","content":"hello"}]}`))
		s.Handler().ServeHTTP(rec, req)
		mu.Lock()
		seen := strings.Join(tried, " ")
		mu.Unlock()
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from "+want) || seen != want {
			t.Fatalf("%s: %d %s (tried %s), want %s alone", model, rec.Code, rec.Body.String(), seen, want)
		}
	}
	// nothing read yet: not known, so A, first in order, serves
	served(t, "agy-tui/fake-1", "a")

	// the user refreshes A's card: its Gemini week is past the cap
	provider.RefreshUsage(ctx, provider.PluginID("agy-tui"), "a@fake")
	deadline := time.Now().Add(time.Minute)
	for provider.Allowances("plugin:agy-tui")["a@fake"] == nil {
		if time.Now().After(deadline) {
			t.Fatal("routing never took A's kept reading")
		}
		time.Sleep(10 * time.Millisecond)
	}
	served(t, "agy-tui/fake-1", "b")
	served(t, "agy-tui/fake-claude", "a")
}
