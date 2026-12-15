package usageapi

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// TestUsageNamesModelsAsProvidersDo: a provider whose list names its
// models (Qoder's jmodel is Step-5, qmodel_latest Qwen4-Max) had them read
// by their ids on the Usage page's Requests, splits, speeds and overview,
// while the Providers page names them (lcy257 on X). They are named there
// as the Providers page names them, the user's own name over the list's,
// from the ids the log keeps; a model with no name keeps its id.
func TestUsageNamesModelsAsProvidersDo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	const base = "http://127.0.0.1:1/v1"
	if err := provider.Save(provider.Provider{ID: "qx", Name: "Qx", Key: "k", Chat: base, Models: []string{"jmodel", "qmodel_latest", "plain-1"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("qx", base, []catalog.Model{{ID: "jmodel", Name: "Step-5"}, {ID: "qmodel_latest", Name: "Qwen4-Max"}, {ID: "plain-1"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelName("qx/qmodel_latest", "My Qwen"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i, c := range []struct{ req, model string }{{"qx/jmodel", "jmodel"}, {"magpie/qx/qmodel_latest", "qmodel_latest"}, {"plain-1", "plain-1"}} {
		for j := range 2 {
			usage.Append(usage.Record{Time: now.Add(-time.Duration(i*2+j+1) * time.Minute), Agent: "codex", Provider: "qx", Model: c.model, Requested: c.req, Served: c.model, Status: 200, Input: 10, Output: 500, TTFT: 2000, Millis: 12000})
		}
	}
	l := LedgerPage(usage.All, usage.Filter{}, 0, 100)
	b, _ := json.Marshal(l)
	var got struct {
		Rows []struct {
			Model     string `json:"model"`
			ModelName string `json:"model_name"`
			Req       string `json:"req"`
			ReqName   string `json:"req_name"`
		} `json:"rows"`
		By             map[string][]struct{ ID, Name string } `json:"by"`
		Speeds         []struct{ Model, Name string }         `json:"speeds"`
		ProviderSpeeds []struct{ Model, Name string }         `json:"provider_speeds"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"jmodel": "Step-5", "qmodel_latest": "My Qwen", "plain-1": ""}
	if len(got.Rows) != 6 {
		t.Fatalf("%d rows", len(got.Rows))
	}
	for _, r := range got.Rows {
		if r.ModelName != want[r.Model] || r.ReqName != want[r.Model] {
			t.Errorf("row %s asked as %s: named %q, asked %q; want %q", r.Model, r.Req, r.ModelName, r.ReqName, want[r.Model])
		}
	}
	named := func(what string, id, name string) {
		t.Helper()
		if name != want[id] && (want[id] != "" || name != id) {
			t.Errorf("%s %s named %q, want %q", what, id, name, want[id])
		}
	}
	for _, s := range got.By["model"] {
		named("split by model", s.ID, s.Name)
	}
	at := map[string]string{"qx/jmodel": "Step-5 · Qx", "qx/qmodel_latest": "My Qwen · Qx", "qx/plain-1": "plain-1 · Qx"}
	for _, s := range got.By["modelAt"] {
		if s.Name != at[s.ID] {
			t.Errorf("split by model at provider %s named %q, want %q", s.ID, s.Name, at[s.ID])
		}
	}
	if len(got.Speeds) != 3 || len(got.ProviderSpeeds) != 3 || len(got.By["model"]) != 3 || len(got.By["modelAt"]) != 3 {
		t.Fatalf("speeds %+v, by provider %+v, by %+v", got.Speeds, got.ProviderSpeeds, got.By)
	}
	for _, s := range got.Speeds {
		named("speed", s.Model, s.Name)
	}
	for _, s := range got.ProviderSpeeds {
		named("speed at provider", s.Model, s.Name)
	}
	// the overview's models
	ov := Page(usage.All)
	if len(ov.Models) != 3 {
		t.Fatalf("overview models %+v", ov.Models)
	}
	for _, g := range ov.Models {
		named("overview model", g.Model, g.Name)
	}
}

// A request keeps the remote's whole model id. Two providers there may
// give it the same name, even though they have separate rows (#10184).
func TestLedgerNamesRemoteUpstreams(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	p := provider.Provider{ID: "remote", Name: "Remote", Preset: provider.RemoteMagpiePreset, Chat: "http://192.0.2.1:3425/v1", Key: "test"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	models := []catalog.Model{
		{ID: "a/model-x", Name: "Model X", By: "Relay A"},
		{ID: "b/model-x", Name: "Model X", By: "Relay B"},
		{ID: "older/model-y", Name: "Model Y"},
	}
	if err := catalog.SaveLive(p.ID, p.Chat, models); err != nil {
		t.Fatal(err)
	}
	for i, m := range models {
		usage.Append(usage.Record{Time: time.Now().Add(-time.Duration(i+1) * time.Minute), Agent: "codex", Provider: p.ID, Model: m.ID, Status: 200, Input: 10, Output: 2})
	}
	for _, on := range []bool{false, true, false} {
		p.UpstreamProviders = on
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		page := LedgerPage(usage.All, usage.Filter{}, 0, 100)
		if len(page.By["modelAt"]) != len(models) {
			t.Fatalf("model rows: %+v", page.By["modelAt"])
		}
		want := map[string]string{}
		for _, m := range models {
			label := m.Name + " · Remote"
			if on && m.By != "" {
				label += " › " + m.By
			}
			want[usage.ModelAtKey(p.ID, m.ID)] = label
		}
		for _, row := range page.By["modelAt"] {
			if row.Name != want[row.ID] || row.Calls != 1 {
				t.Errorf("upstream names %v, %s: got %q (%d calls), want %q (1 call)", on, row.ID, row.Name, row.Calls, want[row.ID])
			}
		}
	}
}

// TestUsageNamesFollowModelIDsAsNames: under Model IDs as names the
// Providers page names a model by its provider/model id (#8645), so the
// Usage page reads a model the user didn't name by its id too, and keeps
// the name the user gave one.
func TestUsageNamesFollowModelIDsAsNames(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	const base = "http://127.0.0.1:1/v1"
	if err := provider.Save(provider.Provider{ID: "qx", Name: "Qx", Key: "k", Chat: base, Models: []string{"jmodel", "qmodel_latest"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("qx", base, []catalog.Model{{ID: "jmodel", Name: "Step-5"}, {ID: "qmodel_latest", Name: "Qwen4-Max"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelName("qx/qmodel_latest", "My Qwen"); err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error { s.IDNames = true; return nil }); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i, c := range []struct{ req, model string }{{"qx/jmodel", "jmodel"}, {"qx/qmodel_latest", "qmodel_latest"}} {
		usage.Append(usage.Record{Time: now.Add(-time.Duration(i+1) * time.Minute), Agent: "codex", Provider: "qx", Model: c.model, Requested: c.req, Served: c.model, Status: 200, Input: 10, Output: 500, TTFT: 2000, Millis: 12000})
	}
	b, _ := json.Marshal(LedgerPage(usage.All, usage.Filter{}, 0, 100))
	var got struct {
		Rows []struct {
			Model     string `json:"model"`
			ModelName string `json:"model_name"`
			ReqName   string `json:"req_name"`
		} `json:"rows"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"jmodel": "", "qmodel_latest": "My Qwen"}
	if len(got.Rows) != 2 {
		t.Fatalf("%d rows", len(got.Rows))
	}
	for _, r := range got.Rows {
		if r.ModelName != want[r.Model] || r.ReqName != want[r.Model] {
			t.Errorf("row %s: named %q, asked %q; want %q", r.Model, r.ModelName, r.ReqName, want[r.Model])
		}
	}
	for _, g := range Page(usage.All).Models {
		if g.Model == "jmodel" && g.Name == "Step-5" {
			t.Errorf("overview names jmodel %q under Model IDs as names", g.Name)
		}
	}
}
