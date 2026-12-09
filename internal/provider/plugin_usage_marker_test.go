package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// baijiu666 (#9314): a usage window may name a position on its allowance,
// a share used from 0 to 100, for its meter to mark: 1,016 of 3,600
// credits as a line at 28.2. It reaches the card and the Quotas API as
// sent, held to 0 to 100; a window without one has none; and it is
// display only, so routing reads the window the same with it or without.
func TestPluginWindowMarker(t *testing.T) {
	read := func(s string) SubscriptionQuota {
		t.Helper()
		var u plugin.Usage
		if err := json.Unmarshal([]byte(s), &u); err != nil {
			t.Fatal(err)
		}
		return quotaOfPlugin(SubscriptionQuota{Provider: "acme-plugin", User: "u"}, u)
	}
	now := time.Now()
	q := read(`{"windows":[
		{"name":"积分","used":40,"marker":28.2},
		{"name":"Gauge","display":"1,016 / 3,600","marker":28.2},
		{"name":"Over","used":10,"marker":140},
		{"name":"Under","used":10,"marker":-5},
		{"name":"None","used":40}
	]}`)
	got := map[string]*float64{}
	for _, w := range q.Windows {
		got[w.Name] = w.Marker
	}
	for name, want := range map[string]float64{"积分": 28.2, "Gauge": 28.2, "Over": 100, "Under": 0} {
		if m := got[name]; m == nil || *m != want {
			t.Errorf("%s's marker: %v, want %v", name, m, want)
		}
	}
	if got["None"] != nil {
		t.Errorf("a window without a marker has one: %v", *got["None"])
	}
	// the gauge stays the text row it was: routing doesn't read a marker
	if w := q.Windows[1]; !w.Text || !w.Aside || w.Used != 0 {
		t.Errorf("a marker gave a text row a share: %+v", w)
	}
	with, _ := routedAllowance("plugin:acme", "u", q, now)
	plain, _ := routedAllowance("plugin:acme", "u", read(`{"windows":[
		{"name":"积分","used":40},
		{"name":"Gauge","display":"1,016 / 3,600"},
		{"name":"Over","used":10},
		{"name":"Under","used":10},
		{"name":"None","used":40}
	]}`), now)
	a, _ := with.For("", now)
	b, _ := plain.For("", now)
	if a != b {
		t.Errorf("routing reads the marker: %v with it, %v without", a, b)
	}

	cards := quotaReport([]SubscriptionQuota{q}, nil, nil, now)
	if len(cards) != 1 || cards[0].Windows[0].Marker == nil || *cards[0].Windows[0].Marker != 28.2 || cards[0].Windows[4].Marker != nil {
		t.Fatalf("the card's windows: %+v", cards)
	}
	raw, err := json.Marshal(cards[0].Windows[4])
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["marker"]; ok {
		t.Errorf("a window without a marker sends one: %s", raw)
	}
}

// Through the plugin host: a marker the plugin sends reaches magpie held
// to 0 to 100; one that isn't a number is none.
func TestPluginHostPassesAMarkerOn(t *testing.T) {
	windows := filepath.Join(t.TempDir(), "windows.json")
	if err := os.WriteFile(windows, []byte(`{
		"a@fake": [{"name": "积分", "used": 40, "marker": 28.2}, {"name": "Week", "used": 10, "marker": 250}],
		"full@fake": [{"name": "积分", "used": 40, "marker": "28%"}]
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	u := fakePluginUsage(t, windows)
	if w := u["a@fake"].Windows; len(w) != 2 || w[0].Marker == nil || *w[0].Marker != 28.2 || w[1].Marker == nil || *w[1].Marker != 100 {
		t.Errorf("markers: %+v", w)
	}
	if w := u["full@fake"].Windows; len(w) != 1 || w[0].Marker != nil {
		t.Errorf("not a number: %+v", w)
	}
}
