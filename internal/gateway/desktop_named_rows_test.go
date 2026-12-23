package gateway

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// While the profile Claude Desktop applies lists its models, a model listed
// by its "[1m]" id is in this computer's Desktop's /v1/models by its plain
// id too, the name Desktop looks a listed model up by (lixiaoshuang15 on
// X); with no list, and for any other caller, it isn't: a plain row beside
// a "[1m]" one is a 200K entry more in the menu of a Desktop with no list.
func TestDesktopNamedRowsOnlyBesideAList(t *testing.T) {
	desktopPickSetup(t)
	p, err := provider.Find("fake")
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.SetContext(*p, "m1", 1_000_000); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelNote("fake/m1", "long hauls"); err != nil {
		t.Fatal(err)
	}
	s := settings.Load()
	s.DesktopLongest = true
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if err := SetDesktopTier("sonnet", "fake/m1"); err != nil {
		t.Fatal(err)
	}
	plain := claudeLooking(shownEntry(t, func(e provider.Entry) bool { return e.ID == "fake/m1" }))
	_, secrets := newCaller(t, "Mem")
	lan := lanServer(t, New())
	here := httptest.NewServer(New().Handler())
	t.Cleanup(here.Close)

	rows := func(base, key string) map[string]map[string]any {
		t.Helper()
		req, _ := http.NewRequest("GET", base+"/v1/models?limit=1000", nil)
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Claude/19.39161.7 Chrome/140.0.0.0 Electron/38.2.0 Safari/537.36")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		var out struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(b, &out); err != nil || res.StatusCode != 200 {
			t.Fatalf("/v1/models: %d %v %s", res.StatusCode, err, b)
		}
		got := map[string]map[string]any{}
		for _, m := range out.Data {
			got[m["id"].(string)] = m
		}
		return got
	}
	own := TokenFor("claude-desktop")
	was := DesktopListApplied
	t.Cleanup(func() { DesktopListApplied = was })

	for _, f := range []func() bool{nil, func() bool { return false }} {
		DesktopListApplied = f
		if got := rows(here.URL, own); got[plain] != nil || got[plain+"[1m]"] == nil {
			t.Fatalf("no list applied: %v", got)
		}
	}
	DesktopListApplied = func() bool { return true }
	got := rows(here.URL, own)
	long, named := got[plain+"[1m]"], got[plain]
	if long == nil || named == nil {
		t.Fatalf("a list applied: %v", got)
	}
	if long["anthropic_family_tier"] != "sonnet" || named["anthropic_family_tier"] != nil || named["is_family_default"] != nil {
		t.Fatalf("the pick's tier is the [1m] row's: %v and %v", long, named)
	}
	want := maps.Clone(long)
	want["id"] = plain
	delete(want, "anthropic_family_tier")
	delete(want, "is_family_default")
	if !maps.EqualFunc(named, want, func(a, b any) bool { x, _ := json.Marshal(a); y, _ := json.Marshal(b); return string(x) == string(y) }) {
		t.Fatalf("the row by the listed name says %v, want %v", named, want)
	}
	if named["description"] != "long hauls · 1M context window" {
		t.Fatalf("described %q", named["description"])
	}
	// Claude Desktop on another computer: its profile isn't this one's
	if got := rows(lan.URL, secrets[0]); got[plain] != nil || got[plain+"[1m]"] == nil {
		t.Fatalf("another computer's Desktop: %v", got)
	}
}
