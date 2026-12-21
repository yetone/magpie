package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A magpie from before #2227 answers with "limit" alone: its card is
// that one limit's windows, as before.
func TestKeyLimitCardOneLimit(t *testing.T) {
	var a remoteKeyAnswer
	if err := json.Unmarshal([]byte(`{"limited":true,"key":"Laptop","limit":{"period":"day","tokens":350,"tokenLimit":1000,"tokensLeft":650,"cost":1.5,"costLimit":5,"costLeft":3.5}}`), &a); err != nil {
		t.Fatal(err)
	}
	g, ws := keyLimitCard(&a)
	if !g.Limited || g.Period != "day" || *g.TokensLeft != 650 || *g.CostLeft != 3.5 || len(ws) != 2 || ws[0].Name != "Tokens today" || ws[1].Name != "Spend today" || ws[1].Amount != 1.5 {
		t.Fatalf("one limit: %+v %+v", g, ws)
	}
}

// A key held only by an account limit's stop (pppuuu on Discord) shows
// on a Remote magpie's card as how near the account is to that stop,
// never "unlimited"; one the other magpie can't read is shown full, as
// that key is refused until it can.
func TestKeyLimitCardAccountStop(t *testing.T) {
	for _, c := range []struct {
		body string
		used float64
	}{
		{`{"period":"account","account":"codex/me@example.com","accountWindow":"Weekly","usedPct":80,"accountUsed":40,"reset":"2030-01-01T00:00:00Z"}`, 50},
		{`{"period":"account","accountWindow":"Weekly","usedPct":80,"accountUsedUnknown":true,"stopped":true,"spent":true,"reset":"2030-01-01T00:00:00Z"}`, 100},
	} {
		var a remoteKeyAnswer
		if err := json.Unmarshal([]byte(`{"limited":true,"key":"Friend","limit":`+c.body+`,"limits":[`+c.body+`]}`), &a); err != nil {
			t.Fatal(err)
		}
		g, ws := keyLimitCard(&a)
		if !g.Limited || len(ws) != 1 || ws[0].Unlimited || ws[0].Name != "Account use this cycle" || ws[0].Used != c.used || ws[0].ResetsAt == nil {
			t.Fatalf("%s: %+v %+v", c.body, g, ws)
		}
	}
}

// A gateway key held only by limits of some models (#10867): its card
// shows each limit with the models it counts, never "unlimited"; what one
// model group has left is not the whole key's, and one spent group does
// not say the key itself is used up.
func TestKeyLimitCardModelScopedLimits(t *testing.T) {
	reset := time.Date(2030, 1, 7, 0, 0, 0, 0, time.UTC)
	var a remoteKeyAnswer
	if err := json.Unmarshal([]byte(`{"limited":true,"key":"Laptop",
		"limit":{"period":"week","models":["agy-cli/*"],"cost":100,"costLimit":100,"costLeft":0,"spent":true,"calls":4,"reset":"2030-01-07T00:00:00Z"},
		"limits":[
			{"period":"week","models":["codex/*"],"cost":30,"costLimit":150,"costLeft":120,"calls":2,"reset":"2030-01-07T00:00:00Z"},
			{"period":"week","models":["agy-cli/*"],"cost":100,"costLimit":100,"costLeft":0,"spent":true,"calls":4,"reset":"2030-01-07T00:00:00Z"}
		]}`), &a); err != nil {
		t.Fatal(err)
	}
	g, ws := keyLimitCard(&a)
	if !g.Limited || g.Spent || g.TokensLeft != nil || g.CostLeft != nil {
		t.Errorf("whole-key state: %+v", g)
	}
	if len(ws) != 2 || ws[0].Unlimited || ws[1].Unlimited {
		t.Fatalf("windows: %+v", ws)
	}
	if ws[0].Name != "Spend this week · codex/*" || ws[0].Used != 20 || ws[0].Amount != 30 || ws[0].Limit != 150 || ws[0].Unit != "USD" ||
		ws[0].ResetsAt == nil || !ws[0].ResetsAt.Equal(reset) {
		t.Errorf("codex window: %+v", ws[0])
	}
	if ws[1].Name != "Spend this week · agy-cli/*" || ws[1].Used != 100 || ws[1].Amount != 100 || ws[1].Limit != 100 || ws[1].Unit != "USD" ||
		ws[1].ResetsAt == nil || !ws[1].ResetsAt.Equal(reset) {
		t.Errorf("agy-cli window: %+v", ws[1])
	}
}

// A whole-key limit beside a model-scoped one (#10867): both are on the
// card, told apart by the model scope on the scoped window, and only a
// spent whole-key limit says the key itself is used up.
func TestKeyLimitCardWholeAndModelLimits(t *testing.T) {
	day := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	week := time.Date(2030, 1, 7, 0, 0, 0, 0, time.UTC)
	var a remoteKeyAnswer
	if err := json.Unmarshal([]byte(`{"limited":true,"key":"Laptop",
		"limit":{"period":"day","tokens":350,"tokenLimit":1000,"tokensLeft":650,"calls":1,"reset":"2030-01-02T00:00:00Z"},
		"limits":[
			{"period":"day","tokens":350,"tokenLimit":1000,"tokensLeft":650,"calls":1,"reset":"2030-01-02T00:00:00Z"},
			{"period":"week","models":["codex/*"],"cost":150,"costLimit":150,"costLeft":0,"spent":true,"calls":3,"reset":"2030-01-07T00:00:00Z"}
		]}`), &a); err != nil {
		t.Fatal(err)
	}
	g, ws := keyLimitCard(&a)
	if !g.Limited || g.Spent || g.TokensLeft == nil || *g.TokensLeft != 650 || g.CostLeft != nil {
		t.Fatalf("whole-key state: %+v", g)
	}
	if len(ws) != 2 || ws[0].Unlimited || ws[1].Unlimited {
		t.Fatalf("windows: %+v", ws)
	}
	if ws[0].Name != "Tokens today" || ws[0].Used != 35 || ws[0].Amount != 350 || ws[0].Limit != 1000 || ws[0].Unit != "tokens" ||
		ws[0].ResetsAt == nil || !ws[0].ResetsAt.Equal(day) {
		t.Errorf("whole-key window: %+v", ws[0])
	}
	if ws[1].Name != "Spend this week · codex/*" || ws[1].Used != 100 || ws[1].Amount != 150 || ws[1].Limit != 150 || ws[1].Unit != "USD" ||
		ws[1].ResetsAt == nil || !ws[1].ResetsAt.Equal(week) {
		t.Errorf("model window: %+v", ws[1])
	}

	// a spent whole-key limit is the key's own
	if err := json.Unmarshal([]byte(`{"limited":true,"key":"Laptop",
		"limit":{"period":"week","tokens":100,"tokenLimit":100,"spent":true,"reset":"2030-01-07T00:00:00Z"},
		"limits":[
			{"period":"week","tokens":100,"tokenLimit":100,"spent":true,"reset":"2030-01-07T00:00:00Z"},
			{"period":"week","models":["codex/*"],"cost":1,"costLimit":100,"reset":"2030-01-07T00:00:00Z"}
		]}`), &a); err != nil {
		t.Fatal(err)
	}
	if g, ws := keyLimitCard(&a); !g.Limited || !g.Spent || len(ws) != 2 || ws[0].Name != "Tokens this week" || ws[1].Name != "Spend this week · codex/*" {
		t.Errorf("spent whole-key limit: %+v %+v", g, ws)
	}
}

// A scoped limit from an answer without "limits" (or with none named in
// "limit"): each model scope shows, joined when a limit counts several.
func TestKeyLimitCardScopedOnlyLimit(t *testing.T) {
	reset := time.Date(2030, 2, 1, 0, 0, 0, 0, time.UTC)
	for _, body := range []string{
		`{"limited":true,"key":"Laptop","limit":{"period":"month","models":["openai/*","anthropic/*"],"tokens":250,"tokenLimit":1000,"tokensLeft":750,"reset":"2030-02-01T00:00:00Z"}}`,
		`{"limited":true,"key":"Laptop","limits":[{"period":"month","models":["openai/*","anthropic/*"],"tokens":250,"tokenLimit":1000,"tokensLeft":750,"reset":"2030-02-01T00:00:00Z"}]}`,
	} {
		var a remoteKeyAnswer
		if err := json.Unmarshal([]byte(body), &a); err != nil {
			t.Fatal(err)
		}
		g, ws := keyLimitCard(&a)
		if !g.Limited || g.Spent || g.TokensLeft != nil || len(ws) != 1 || ws[0].Unlimited || ws[0].Name != "Tokens this month · openai/*, anthropic/*" ||
			ws[0].Used != 25 || ws[0].Amount != 250 || ws[0].Limit != 1000 || ws[0].Unit != "tokens" ||
			ws[0].ResetsAt == nil || !ws[0].ResetsAt.Equal(reset) {
			t.Errorf("%s: %+v %+v", body, g, ws)
		}
	}
}

// magpie quota --json carries the model scope of each key window in its
// name (#10867), never the "unlimited" placeholder.

// An issued key held by its issuer's limits (#10948) never shows Unlimited
// on a Remote magpie card: works both from a newer server (limits carries
// issuer:true beside issuerLimits, no duplication) and from an older server
// (limited:false, only issuerLimits populated). When both own and issuer
// limits share a period, issuer windows are distinguished by " · issuer",
// and a spent issuer whole-key limit marks the card used up.
func TestKeyLimitCardIssuerLimits(t *testing.T) {
	reset := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)

	// New server: limited:true, limits includes issuer:true, issuerLimits kept
	var newer remoteKeyAnswer
	if err := json.Unmarshal([]byte(`{"limited":true,"key":"Issued",
		"limit":{"period":"day","tokens":700,"tokenLimit":700,"tokensLeft":0,"calls":2,"spent":true,"issuer":true,"reset":"2030-01-02T00:00:00Z"},
		"limits":[{"period":"day","tokens":700,"tokenLimit":700,"tokensLeft":0,"calls":2,"spent":true,"issuer":true,"reset":"2030-01-02T00:00:00Z"}],
		"issuerLimits":[{"period":"day","tokens":700,"tokenLimit":700,"tokensLeft":0,"calls":2,"spent":true,"reset":"2030-01-02T00:00:00Z"}]}`), &newer); err != nil {
		t.Fatal(err)
	}
	g, ws := keyLimitCard(&newer)
	if !g.Limited || !g.Spent || g.TokensLeft == nil || *g.TokensLeft != 0 {
		t.Fatalf("new server state: %+v", g)
	}
	if len(ws) != 1 || ws[0].Unlimited || ws[0].Name != "Tokens today · issuer" || ws[0].Used != 100 || ws[0].ResetsAt == nil || !ws[0].ResetsAt.Equal(reset) {
		t.Fatalf("new server windows (must not duplicate issuerLimits): %+v", ws)
	}

	// Old server: limited:false, no limit/limits, only issuerLimits
	var older remoteKeyAnswer
	if err := json.Unmarshal([]byte(`{"limited":false,"key":"Issued",
		"issuerLimits":[{"period":"day","tokens":700,"tokenLimit":700,"tokensLeft":0,"calls":2,"spent":true,"reset":"2030-01-02T00:00:00Z"}]}`), &older); err != nil {
		t.Fatal(err)
	}
	g, ws = keyLimitCard(&older)
	if !g.Limited || !g.Spent || g.TokensLeft == nil || *g.TokensLeft != 0 {
		t.Fatalf("old server state: %+v", g)
	}
	if len(ws) != 1 || ws[0].Unlimited || ws[0].Name != "Tokens today · issuer" || ws[0].Used != 100 {
		t.Fatalf("old server windows: %+v", ws)
	}

	// Old server with unspent own day limit + spent issuer day limit:
	// both shown with distinct names, and the spent issuer whole-key limit binds
	var mixed remoteKeyAnswer
	if err := json.Unmarshal([]byte(`{"limited":true,"key":"Issued",
		"limit":{"period":"day","tokens":100,"tokenLimit":2000,"tokensLeft":1900,"calls":1,"spent":false,"reset":"2030-01-02T00:00:00Z"},
		"limits":[{"period":"day","tokens":100,"tokenLimit":2000,"tokensLeft":1900,"calls":1,"spent":false,"reset":"2030-01-02T00:00:00Z"}],
		"issuerLimits":[{"period":"day","tokens":700,"tokenLimit":700,"tokensLeft":0,"calls":2,"spent":true,"reset":"2030-01-02T00:00:00Z"}]}`), &mixed); err != nil {
		t.Fatal(err)
	}
	g, ws = keyLimitCard(&mixed)
	if !g.Limited || !g.Spent || g.TokensLeft == nil || *g.TokensLeft != 0 {
		t.Fatalf("mixed state: %+v", g)
	}
	if len(ws) != 2 || ws[0].Name != "Tokens today" || ws[1].Name != "Tokens today · issuer" {
		t.Fatalf("mixed windows: %+v", ws)
	}

	// Model-scoped issuer limit alone does not mark whole key spent (#10867)
	var scopedIssuer remoteKeyAnswer
	if err := json.Unmarshal([]byte(`{"limited":false,"key":"Issued",
		"issuerLimits":[{"period":"week","models":["codex/*"],"cost":50,"costLimit":50,"costLeft":0,"calls":3,"spent":true,"reset":"2030-01-07T00:00:00Z"}]}`), &scopedIssuer); err != nil {
		t.Fatal(err)
	}
	g, ws = keyLimitCard(&scopedIssuer)
	if !g.Limited || g.Spent || g.CostLeft != nil || len(ws) != 1 || ws[0].Name != "Spend this week · issuer · codex/*" {
		t.Fatalf("scoped issuer: %+v %+v", g, ws)
	}
}

func TestKeyLimitCardPicksBindingWholeLimit(t *testing.T) {
	yes := true
	day := time.Date(2026, 4, 13, 0, 0, 0, 0, time.UTC)
	week := time.Date(2026, 4, 20, 0, 0, 0, 0, time.UTC)
	scoped := remoteKeyLimit{Period: "day", Reset: day, Cost: 5, CostLimit: 5, CostLeft: 0, Spent: true, Models: []string{"codex/*"}}
	dailyWhole := remoteKeyLimit{Period: "day", Reset: day, Cost: 1, CostLimit: 10, CostLeft: 9, Spent: false}
	weeklyWhole := remoteKeyLimit{Period: "week", Reset: week, Cost: 50, CostLimit: 50, CostLeft: 0, Spent: true}
	g, ws := keyLimitCard(&remoteKeyAnswer{
		Limited: &yes,
		Limit:   &scoped,
		Limits:  []remoteKeyLimit{dailyWhole, weeklyWhole, scoped},
	})
	if !g.Spent || g.Period != "week" || g.CostLeft == nil || *g.CostLeft != 0 {
		t.Fatalf("key limit = %+v, want spent weekly whole-key limit", g)
	}
	if len(ws) != 3 {
		t.Fatalf("windows = %+v, want 3", ws)
	}
}

func TestKeyLimitCardModelScopedQuotaReport(t *testing.T) {
	var a remoteKeyAnswer
	if err := json.Unmarshal([]byte(`{"limited":true,"key":"Laptop",
		"limit":{"period":"week","models":["agy-cli/*"],"cost":100,"costLimit":100,"spent":true,"reset":"2030-01-07T00:00:00Z"},
		"limits":[
			{"period":"week","models":["codex/*"],"cost":30,"costLimit":150,"reset":"2030-01-07T00:00:00Z"},
			{"period":"week","models":["agy-cli/*"],"cost":100,"costLimit":100,"spent":true,"reset":"2030-01-07T00:00:00Z"}
		]}`), &a); err != nil {
		t.Fatal(err)
	}
	g, ws := keyLimitCard(&a)
	q := SubscriptionQuota{Provider: "remote-magpie/~keys", Name: "Remote", Kind: "plan", User: "laptop", From: "Remote", Windows: ws, GatewayKey: g}
	got := quotaReport(nil, []SubscriptionQuota{q}, nil, time.Now())
	if len(got) != 1 || len(got[0].Windows) != 2 || got[0].Windows[0].Name != "Spend this week · codex/*" || got[0].Windows[1].Name != "Spend this week · agy-cli/*" ||
		got[0].Windows[1].Unlimited || got[0].Windows[1].Used != 100 || got[0].Windows[1].Amount != 100 || got[0].Windows[1].Limit != 100 {
		t.Fatalf("report: %+v", got)
	}
}

// RemoteKeyFull is true only when every key a Remote magpie uses is told
// "full" by the magpie it reaches (starballl on X): a key held to
// anything, a magpie too old to say, one that refuses or isn't there,
// and a second key that isn't full are not; nor is a provider that is no
// Remote magpie.
func TestRemoteKeyFull(t *testing.T) {
	isolate(t)
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	answers := map[string]string{
		"Bearer full":  `{"limited":false,"key":"Laptop","full":true}`,
		"Bearer held":  `{"limited":false,"key":"Friend","heldTo":["models"],"models":["plan/m1"]}`,
		"Bearer old":   `{"limited":false,"key":"Laptop"}`,
		"Bearer other": `{"error":{"message":"not shared"}}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != RemoteKeyLimitPath {
			http.NotFound(w, r)
			return
		}
		a, ok := answers[r.Header.Get("Authorization")]
		if !ok || strings.Contains(a, "error") {
			w.WriteHeader(http.StatusForbidden)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, a)
	}))
	t.Cleanup(srv.Close)
	gone := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(gone.Close)
	remote := func(at string, keys ...string) Provider {
		p := Provider{ID: "rem", Name: "Rem", Preset: RemoteMagpiePreset, Key: keys[0], Chat: strings.TrimPrefix(at, "http://")}
		for _, k := range keys[1:] {
			p.Keys = append(p.Keys, KeyAccount{Key: k})
		}
		p.remoteMagpieEndpoints()
		return p
	}
	ctx := context.Background()
	if !RemoteKeyFull(ctx, remote(srv.URL, "full")) {
		t.Fatal("a full key: not full")
	}
	for what, p := range map[string]Provider{
		"a held key":            remote(srv.URL, "held"),
		"a magpie too old":      remote(srv.URL, "old"),
		"a refusal":             remote(srv.URL, "other"),
		"an unknown key":        remote(srv.URL, "nope"),
		"no limit route":        remote(gone.URL, "full"),
		"a second key not full": remote(srv.URL, "full", "held"),
		"not a Remote magpie":   {ID: "x", Name: "X", Key: "full", Chat: srv.URL + "/v1", Anthropic: srv.URL},
	} {
		if RemoteKeyFull(ctx, p) {
			t.Errorf("%s: full", what)
		}
	}
}
