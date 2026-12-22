package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

func TestPluginIdleOf(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	oldAdded := now.Add(-45 * 24 * time.Hour)
	newAdded := now.Add(-5 * 24 * time.Hour)

	pOldUnsigned := pluginEntryJSON{Entry: plugin.Entry{Spec: "pkg-unsigned@latest", AddedAt: oldAdded}}
	if got := pluginIdleOf(pOldUnsigned, []plugin.Provider{{ID: "foo", SignedIn: false}}, nil, true, now); got == nil || got.Reason != "unsigned" || got.Days != 45 {
		t.Fatalf("old unsigned = %+v, want unsigned 45d", got)
	}

	pFreshUnsigned := pluginEntryJSON{Entry: plugin.Entry{Spec: "pkg-fresh@latest", AddedAt: newAdded}}
	if got := pluginIdleOf(pFreshUnsigned, []plugin.Provider{{ID: "bar", SignedIn: false}}, nil, true, now); got != nil {
		t.Fatalf("fresh unsigned = %+v, want nil", got)
	}

	pActive := pluginEntryJSON{Entry: plugin.Entry{Spec: "pkg-active@latest", AddedAt: oldAdded}}
	last := map[string]time.Time{"baz": now.Add(-3 * 24 * time.Hour), "google-plugin": now.Add(-2 * 24 * time.Hour)}
	if got := pluginIdleOf(pActive, []plugin.Provider{{ID: "baz", SignedIn: true}}, last, true, now); got != nil {
		t.Fatalf("active within 30d = %+v, want nil", got)
	}
	if got := pluginIdleOf(pActive, []plugin.Provider{{ID: "google", SignedIn: true}}, last, true, now); got != nil {
		t.Fatalf("active colliding -plugin within 30d = %+v, want nil", got)
	}

	pStale := pluginEntryJSON{Entry: plugin.Entry{Spec: "pkg-stale@latest", AddedAt: oldAdded}, Moved: []string{"cursor"}}
	lastStale := map[string]time.Time{"cursor": now.Add(-35 * 24 * time.Hour)}
	if got := pluginIdleOf(pStale, []plugin.Provider{{ID: "cursor", SignedIn: true}}, lastStale, true, now); got == nil || got.Reason != "unused" || got.Days != 35 {
		t.Fatalf("stale moved plugin = %+v, want unused 35d", got)
	}

	// Non-provider plugins are never flagged.
	pMW := pluginEntryJSON{Entry: plugin.Entry{Spec: "pkg-mw@latest", AddedAt: oldAdded}, IsMiddleware: true}
	if got := pluginIdleOf(pMW, []plugin.Provider{{ID: "mw", SignedIn: false}}, nil, true, now); got != nil {
		t.Fatalf("middleware plugin = %+v, want nil", got)
	}
	pPage := pluginEntryJSON{Entry: plugin.Entry{Spec: "pkg-pg@latest", AddedAt: oldAdded}, IsPage: true}
	if got := pluginIdleOf(pPage, []plugin.Provider{{ID: "pg", SignedIn: false}}, nil, true, now); got != nil {
		t.Fatalf("page plugin = %+v, want nil", got)
	}
	// a usage log that couldn't be read is unknown: nothing is offered, an
	// old plugin never signed in included
	if got := pluginIdleOf(pOldUnsigned, []plugin.Provider{{ID: "foo", SignedIn: false}}, nil, false, now); got != nil {
		t.Fatalf("with the log unread = %+v, want nil", got)
	}
	if got := pluginIdleOf(pStale, []plugin.Provider{{ID: "cursor", SignedIn: true}}, nil, false, now); got != nil {
		t.Fatalf("a used plugin with the log unread = %+v, want nil", got)
	}
	// one the user keeps is never flagged (Freedom on Discord, #11126)
	pKept := pluginEntryJSON{Entry: plugin.Entry{Spec: "magpie-plugin-msmoli@latest", AddedAt: oldAdded, Kept: true}}
	if got := pluginIdleOf(pKept, []plugin.Provider{{ID: "msmoli", SignedIn: true}}, map[string]time.Time{"msmoli": now.Add(-32 * 24 * time.Hour)}, true, now); got != nil {
		t.Fatalf("kept plugin = %+v, want nil", got)
	}
	pKept.Kept = false
	if got := pluginIdleOf(pKept, []plugin.Provider{{ID: "msmoli", SignedIn: true}}, map[string]time.Time{"msmoli": now.Add(-32 * 24 * time.Hour)}, true, now); got == nil {
		t.Fatal("the same plugin not kept isn't flagged: the test proves nothing")
	}
	pErr := pluginEntryJSON{Entry: plugin.Entry{Spec: "pkg-err@latest", AddedAt: oldAdded}, Error: "boom"}
	if got := pluginIdleOf(pErr, []plugin.Provider{{ID: "er", SignedIn: false}}, nil, true, now); got != nil {
		t.Fatalf("errored plugin = %+v, want nil", got)
	}
}

func TestPluginBatchEndpoints(t *testing.T) {
	t.Setenv("MAGPIE_HOME", t.TempDir())
	origOff, origRm, origKeep := setPluginOff, removePlugin, keepPlugins
	t.Cleanup(func() { setPluginOff, removePlugin, keepPlugins = origOff, origRm, origKeep })

	var offGot, rmGot []string
	setPluginOff = func(_ context.Context, spec string, off bool) error {
		if !off {
			t.Errorf("batch-off called with off=false for %s", spec)
		}
		offGot = append(offGot, spec)
		return nil
	}
	removePlugin = func(_ context.Context, spec string) error {
		rmGot = append(rmGot, spec)
		return nil
	}
	var keepGot []string
	keepPlugins = func(specs []string) error {
		keepGot = append(keepGot, specs...)
		return nil
	}

	mux := http.NewServeMux()
	pluginRoutes(mux, nil)

	req := httptest.NewRequest("POST", "/api/plugins/batch-off", strings.NewReader(`{"specs":["a@latest","b@latest","a@latest"]}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("batch-off: %d %s", rec.Code, rec.Body)
	}
	if !slices.Equal(offGot, []string{"a@latest", "b@latest"}) {
		t.Fatalf("batch-off specs = %v, want [a@latest b@latest]", offGot)
	}

	req = httptest.NewRequest("POST", "/api/plugins/batch-remove", strings.NewReader(`{"specs":["c@latest","d@latest"]}`))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("batch-remove: %d %s", rec.Code, rec.Body)
	}
	if !slices.Equal(rmGot, []string{"c@latest", "d@latest"}) {
		t.Fatalf("batch-remove specs = %v, want [c@latest d@latest]", rmGot)
	}

	req = httptest.NewRequest("POST", "/api/plugins/batch-keep", strings.NewReader(`{"specs":["magpie-plugin-msmoli@latest"]}`))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("batch-keep: %d %s", rec.Code, rec.Body)
	}
	if !slices.Equal(keepGot, []string{"magpie-plugin-msmoli@latest"}) {
		t.Fatalf("batch-keep specs = %v, want [magpie-plugin-msmoli@latest]", keepGot)
	}

	// Empty selection fails cleanly with 400/500 error JSON.
	req = httptest.NewRequest("POST", "/api/plugins/batch-off", strings.NewReader(`{"specs":[]}`))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code == 200 {
		t.Fatalf("empty batch-off unexpectedly succeeded: %s", rec.Body)
	}
	var errOut map[string]any
	if json.Unmarshal(rec.Body.Bytes(), &errOut) != nil || errOut["error"] == "" {
		t.Fatalf("empty batch-off body = %s", rec.Body)
	}
}
