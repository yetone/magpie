package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestDsBotDshSemantics(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/v1/models", nil)
	r.Header.Set("Authorization", "Bearer magpie-ds-bot")
	r.Header.Set("User-Agent", dshUA)
	if got := callerOf(r).agent; got != "ds-bot" {
		t.Fatalf("DS Bot caller = %q", got)
	}
	w := httptest.NewRecorder()
	New().Handler().ServeHTTP(w, r)
	var out struct {
		Data []struct{ ID, Name string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data) != 2 || out.Data[0].Name != "m1 · Fake" {
		t.Errorf("DS Bot discovery lost dsh's model labels: %+v", out.Data)
	}
	if err := provider.SetDshCompactModel("fake/m2"); err != nil {
		t.Fatal(err)
	}
	if got := dshCompactTo(r, "ds-bot", KindCompact, "fake/m1"); got != "fake/m2" {
		t.Errorf("DS Bot compaction model = %q, want fake/m2", got)
	}
	body := []byte(`{"messages":[{"role":"user","content":"typed"}]}`)
	want := []string{dshMessageID(`{"role":"user","content":"typed"}`)}
	if got := dshLastConvs("ds-bot", body); !slices.Equal(got, want) {
		t.Errorf("DS Bot turn ids = %v, want %v", got, want)
	}
}

func TestDshDesktopDshSemantics(t *testing.T) {
	fresh(t)
	if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/v1/models", nil)
	r.Header.Set("Authorization", "Bearer magpie-dsh-desktop")
	r.Header.Set("User-Agent", dshUA)
	if got := callerOf(r).agent; got != "dsh-desktop" {
		t.Fatalf("DSH Desktop caller = %q", got)
	}
	w := httptest.NewRecorder()
	New().Handler().ServeHTTP(w, r)
	var out struct {
		Data []struct{ ID, Name string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data) != 2 || out.Data[0].Name != "m1 · Fake" {
		t.Errorf("DSH Desktop discovery lost dsh's model labels: %+v", out.Data)
	}
	if err := provider.SetDshCompactModel("fake/m2"); err != nil {
		t.Fatal(err)
	}
	if got := dshCompactTo(r, "dsh-desktop", KindCompact, "fake/m1"); got != "fake/m2" {
		t.Errorf("DSH Desktop compaction model = %q, want fake/m2", got)
	}
	body := []byte(`{"messages":[{"role":"user","content":"typed"}]}`)
	want := []string{dshMessageID(`{"role":"user","content":"typed"}`)}
	if got := dshLastConvs("dsh-desktop", body); !slices.Equal(got, want) {
		t.Errorf("DSH Desktop turn ids = %v, want %v", got, want)
	}
}
