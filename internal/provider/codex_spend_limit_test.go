package provider

// A ChatGPT workspace seat with no rate-limit window of its own is held to
// the spend limit its workspace set it: /wham/usage answers "rate_limit":
// null and tells the limit under spend_control.individual_limit, in USD on
// an ent26 seat (#8431, 0xcb198609 on X) and in credits on a usage-based
// one (#4259). Read without it, the card had nothing but its image row,
// and `magpie quota codex` the plan alone. The fixtures are the reports'
// own replies (testdata/codex_usage_ent26_spend_limit.json,
// codex_usage_business_usage_based.json). The cap-boundary and
// unknown-figure cases follow karla9's patch (karla9/magpie#1), which
// carried LovelessCodes's for #4259.

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"
)

// codexSpendFixture is a testdata reply as a map, for a case to edit.
func codexSpendFixture(t *testing.T, name string) map[string]any {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// readCodexSpend is codexWindows against a fake /wham/usage answering body.
func readCodexSpend(t *testing.T, body map[string]any) (string, []QuotaWindow) {
	t.Helper()
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/wham/usage" {
			t.Errorf("read %s, want /backend-api/wham/usage", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(body)
	}))
	defer fake.Close()
	old := CodexBase
	CodexBase = fake.URL + "/backend-api/codex"
	defer func() { CodexBase = old }()
	plan, windows, _, _, _, err := codexWindows(context.Background(), "tok", "acct-1")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return plan, windows
}

func codexIndividualLimit(m map[string]any) map[string]any {
	return m["spend_control"].(map[string]any)["individual_limit"].(map[string]any)
}

// The reporter's ent26 seat: its USD limit is its one window, used of
// limit, with the limit's reset; not credits to go on past.
func TestCodexEnt26SeatShowsItsSpendLimit(t *testing.T) {
	for _, c := range []struct {
		name string
		edit func(l map[string]any)
	}{
		{"figures as strings", func(l map[string]any) {}},
		{"figures as numbers", func(l map[string]any) { l["limit"], l["used"], l["remaining"] = 100.0, 12.34, 87.66 }},
	} {
		t.Run(c.name, func(t *testing.T) {
			body := codexSpendFixture(t, "codex_usage_ent26_spend_limit.json")
			c.edit(codexIndividualLimit(body))
			plan, ws := readCodexSpend(t, body)
			if plan != "ent26" || len(ws) != 1 {
				t.Fatalf("plan %q, windows %+v; want ent26's spend limit", plan, ws)
			}
			w := ws[0]
			if w.Name != CodexSpendLimit || w.Unit != "USD" || w.Amount != 12.34 || w.Limit != 100 {
				t.Errorf("window %+v, want Spending limit 12.34 of 100 USD", w)
			}
			// 12.34%, not the backend's rounded 12
			if math.Abs(w.Used-12.34) > 1e-9 {
				t.Errorf("used %v%%, want 12.34 from used over limit", w.Used)
			}
			if w.ResetsAt == nil || w.ResetsAt.Unix() != 1798761600 {
				t.Errorf("resets %v, want reset_at 1798761600", w.ResetsAt)
			}
			if w.Credits || w.Text || w.Aside || w.Span != 0 {
				t.Errorf("window %+v: a limit to spend against, with no span guessed", w)
			}
			if got := w.Count(false); got != "12.34 / 100 USD" {
				t.Errorf("count %q", got)
			}
		})
	}
}

// A usage-based Business seat (#4259) counts its limit in credits.
func TestCodexUsageBasedSeatShowsItsSpendLimit(t *testing.T) {
	plan, ws := readCodexSpend(t, codexSpendFixture(t, "codex_usage_business_usage_based.json"))
	if plan != "self_serve_business_usage_based" || len(ws) != 1 {
		t.Fatalf("plan %q, windows %+v", plan, ws)
	}
	w := ws[0]
	if w.Unit != "credits" || w.Limit != 5100 || math.Abs(w.Amount-186.58448004722595) > 1e-9 {
		t.Errorf("window %+v, want 186.58 of 5100 credits", w)
	}
	if want := 186.58448004722595 / 5100 * 100; math.Abs(w.Used-want) > 1e-9 || w.Credits {
		t.Errorf("window %+v, used want %v, not credits", w, want)
	}
	if w.ResetsAt == nil || w.ResetsAt.Unix() != 1793491200 {
		t.Errorf("resets %v", w.ResetsAt)
	}
}

// What the limit doesn't say stays unknown: no window, never 0 or full.
func TestCodexSpendLimitUnknownIsNoWindow(t *testing.T) {
	for _, c := range []struct {
		name  string
		limit any
	}{
		{"no individual limit", nil},
		{"no figures", map[string]any{"unit": "usd"}},
		{"no used", map[string]any{"unit": "usd", "limit": "100"}},
		{"used null", map[string]any{"unit": "usd", "limit": "100", "used": nil}},
		{"used not a number", map[string]any{"unit": "usd", "limit": "100", "used": "n/a"}},
		{"used NaN", map[string]any{"unit": "usd", "limit": "100", "used": "NaN"}},
		{"used negative", map[string]any{"unit": "usd", "limit": "100", "used": "-1"}},
		{"used_percent alone", map[string]any{"unit": "usd", "limit": "100", "used_percent": 12}},
		{"no limit", map[string]any{"unit": "usd", "used": "12.34"}},
		{"limit zero", map[string]any{"unit": "usd", "limit": "0", "used": "0"}},
		{"limit negative", map[string]any{"unit": "usd", "limit": "-1", "used": "0"}},
		{"limit Inf", map[string]any{"unit": "usd", "limit": "Inf", "used": "1"}},
		{"limit an object", map[string]any{"unit": "usd", "limit": map[string]any{}, "used": "1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			body := codexSpendFixture(t, "codex_usage_ent26_spend_limit.json")
			body["spend_control"] = map[string]any{"reached": false, "individual_limit": c.limit}
			if _, ws := readCodexSpend(t, body); len(ws) != 0 {
				t.Errorf("windows %+v, want none", ws)
			}
		})
	}
	body := codexSpendFixture(t, "codex_usage_ent26_spend_limit.json")
	delete(body, "spend_control")
	if _, ws := readCodexSpend(t, body); len(ws) != 0 {
		t.Errorf("no spend_control: windows %+v, want none", ws)
	}
}

// A Plus account's 5-hour and weekly windows are its allowance; a spend
// limit beside them adds nothing and changes nothing.
func TestCodexPlusKeepsItsWindows(t *testing.T) {
	body := codexSpendFixture(t, "codex_usage_ent26_spend_limit.json")
	body["plan_type"] = "plus"
	body["credits"] = map[string]any{"has_credits": false, "unlimited": false, "balance": "0"}
	body["rate_limit"] = map[string]any{"allowed": true, "limit_reached": false,
		"primary_window":   map[string]any{"used_percent": 30, "limit_window_seconds": 18000, "reset_after_seconds": 3600, "reset_at": 1798700000},
		"secondary_window": map[string]any{"used_percent": 12, "limit_window_seconds": 604800, "reset_after_seconds": 86400, "reset_at": 1799000000}}
	_, ws := readCodexSpend(t, body)
	if len(ws) != 2 || ws[0].Span != 5*time.Hour || ws[0].Used != 30 || ws[1].Span != 7*24*time.Hour || ws[1].Used != 12 {
		t.Fatalf("windows %+v, want the 5-hour and weekly ones alone", ws)
	}
	for _, w := range ws {
		if w.Name == CodexSpendLimit || w.Limit != 0 || w.Unit != "" {
			t.Errorf("window %+v took the spend limit", w)
		}
	}
	delete(body, "spend_control")
	if _, ws := readCodexSpend(t, body); len(ws) != 2 {
		t.Errorf("without spend_control: windows %+v", ws)
	}
}

// Routing knows the seat by its limit, and a 90% cap holds it at 90% of
// it, not at 89.999% the backend rounds to 90; its credits don't carry it
// past the limit.
func TestCodexSpendLimitRoutesAndHoldsAtItsCap(t *testing.T) {
	for _, c := range []struct {
		used string
		want float64
		held bool
	}{
		{"0", 0, false},
		{"12.34", 12.34, false},
		{"89.999", 89.999, false},
		{"90", 90, true},
		{"100", 100, true},
	} {
		t.Run(c.used, func(t *testing.T) {
			body := codexSpendFixture(t, "codex_usage_ent26_spend_limit.json")
			l := codexIndividualLimit(body)
			used, _ := strconv.ParseFloat(c.used, 64)
			l["used"], l["remaining"] = c.used, strconv.FormatFloat(100-used, 'f', -1, 64)
			l["used_percent"], l["remaining_percent"] = math.Round(c.want), 100-math.Round(c.want)
			_, ws := readCodexSpend(t, body)
			if len(ws) != 1 || math.Abs(ws[0].Used-c.want) > 1e-9 {
				t.Fatalf("windows %+v, want one at %v%%", ws, c.want)
			}
			now := time.Unix(1798700000, 0)
			a, known := routedAllowance("codex", "me@example.com", readNow(SubscriptionQuota{Provider: "codex", Windows: ws}), now)
			if !known {
				t.Fatal("the seat has no allowance routing knows")
			}
			if held := a.CapHeld("gpt-6.1-sol", WindowCaps{All: 90}, now); (held != nil) != c.held {
				t.Errorf("90%% cap held %+v, want held %v", held, c.held)
			}
			if a.OnCredits() {
				t.Error("credits carry the seat past its spend limit")
			}
		})
	}
}

func TestCodexSpendUnit(t *testing.T) {
	for in, want := range map[string]string{"usd": "USD", " USD ": "USD", "eur": "EUR", "credit": "credits", "Credits": "credits", "": "", "tokens": "tokens"} {
		if got := codexSpendUnit(in); got != want {
			t.Errorf("codexSpendUnit(%q) = %q, want %q", in, got, want)
		}
	}
}
