package artifact

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPhase6ArtifactTypesEcosystemAndGuide(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	types := ArtifactTypes()
	wantIDs := []string{"docs", "slides", "motion", "design", "sheets", "data", "whiteboard", "3d"}
	if len(types) != len(wantIDs) {
		t.Fatalf("got %d types, want %d", len(types), len(wantIDs))
	}
	for i, id := range wantIDs {
		if types[i].ID != id {
			t.Fatalf("types[%d].ID=%q want %q", i, types[i].ID, id)
		}
		a, err := CreateFromType(id, "My "+id, "Desc", "test")
		if err != nil {
			t.Fatalf("CreateFromType(%s): %v", id, err)
		}
		if a.Title != "My "+id || a.Icon != types[i].Icon {
			t.Fatalf("CreateFromType(%s) meta mismatch: title=%q icon=%q", id, a.Title, a.Icon)
		}
		if len(a.Latest().Capabilities) == 0 {
			t.Fatalf("CreateFromType(%s) should include recommended capabilities", id)
		}
	}

	if _, err := CreateFromType("nonexistent", "", "", ""); err == nil {
		t.Fatal("expected error on unknown artifact type")
	}

	g, err := GuideWithType(nil, "slides")
	if err != nil || !strings.Contains(g, "slides (Slides)") {
		t.Fatalf("GuideWithType(slides) failed: err=%v out=%s", err, g)
	}
	gAll, err := GuideWithType([]string{"types"}, "")
	if err != nil || !strings.Contains(gAll, "whiteboard (Whiteboard)") || !strings.Contains(gAll, "3d (3D Scene)") {
		t.Fatalf("GuideWithType([types]) failed: err=%v", err)
	}
}

func TestPhase6SelfHostedShareSiteAndImportShared(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MAGPIE_SHARE_SITE", "")

	// Invalid share site URL is rejected.
	if _, err := SetShareSite("ftp://bad.example.com"); err == nil {
		t.Fatal("expected invalid scheme to fail")
	}

	// Persist custom self-hosted share site and reset back to default.
	got, err := SetShareSite("https://share.internal.example/magpie/")
	if err != nil {
		t.Fatalf("SetShareSite: %v", err)
	}
	if got != "https://share.internal.example/magpie" || ConfiguredShareSite() != "https://share.internal.example/magpie" {
		t.Fatalf("persisted share site mismatch: got=%q cfg=%q", got, ConfiguredShareSite())
	}
	reset, err := SetShareSite("")
	if err != nil || reset != defaultShareURL || ConfiguredShareSite() != "" {
		t.Fatalf("reset share site failed: reset=%q cfg=%q err=%v", reset, ConfiguredShareSite(), err)
	}

	// Mock sharing server serving bundle + access + invite links.
	var gotInvite string
	var sawAccessPatch bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/shares/abcdefghijklmnop/bundle":
			gotInvite = r.Header.Get("X-Magpie-Invite")
			if r.URL.RawQuery != "" {
				t.Errorf("the invite is in the address: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":           "abcdefghijklmnop",
				"title":        "Remixed Dashboard",
				"description":  "From shared link",
				"version":      2,
				"capabilities": map[string]any{"db": map[string]any{}},
				"files": []map[string]any{
					{"path": "index.html", "contentBase64": base64.StdEncoding.EncodeToString([]byte("<!doctype html><title>Remixed Dashboard</title><p>ok</p>"))},
					{"path": "data.json", "contentBase64": base64.StdEncoding.EncodeToString([]byte(`{"x":1}`))},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/shares/badpath234567222/bundle":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"title": "Evil",
				"files": []map[string]any{
					{"path": "index.html", "contentBase64": base64.StdEncoding.EncodeToString([]byte("<!doctype html><title>Evil</title>"))},
					{"path": "../escape.txt", "contentBase64": base64.StdEncoding.EncodeToString([]byte("nope"))},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/shares":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "abcdefghijklmnop", "url": "http://" + r.Host + "/a/abcdefghijklmnop", "token": "tok_secret_123", "version": 1,
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/shares/abcdefghijklmnop/access":
			sawAccessPatch = true
			_ = json.NewEncoder(w).Encode(ShareAccessState{Access: "invited", DefaultRole: "comment"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/shares/abcdefghijklmnop/links":
			_ = json.NewEncoder(w).Encode(ShareInviteLink{
				ID: "lnk1", Token: "inv_tok", URL: "http://" + r.Host + "/a/abcdefghijklmnop#invite=inv_tok", Role: "interact", MaxUses: 1,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// ImportShared extracts #invite= fragment and creates a full local artifact with supporting files & capabilities.
	imported, err := ImportShared(context.Background(), srv.URL+"/a/abcdefghijklmnop#invite=inv_tok", "", "test")
	if err != nil {
		t.Fatalf("ImportShared: %v", err)
	}
	if gotInvite != "inv_tok" {
		t.Fatalf("invite=%q want inv_tok", gotInvite)
	}
	if imported.Title != "Remixed Dashboard" || !imported.Latest().Capabilities.Has("db") || len(imported.Latest().Files) != 1 {
		t.Fatalf("imported artifact mismatch: %+v", imported)
	}

	// Path traversal in bundle is rejected cleanly by ImportShared's own bundle check.
	if _, err := ImportShared(context.Background(), srv.URL+"/a/badpath234567222", "", "test"); err == nil || !strings.Contains(err.Error(), "bundle file") {
		t.Fatalf("expected bundle file traversal rejection, got %v", err)
	}

	// Self-hosted ShareSite + SetShareAccess + CreateShareInviteLink round-trip.
	t.Setenv("MAGPIE_SHARE_SITE", srv.URL)
	if _, err := ShareLatest(context.Background(), imported.ID); err != nil {
		t.Fatalf("ShareLatest: %v", err)
	}
	st, err := SetShareAccess(context.Background(), imported.ID, ShareAccessPatch{Access: "invited", DefaultRole: "comment"})
	if err != nil || !sawAccessPatch || st.Access != "invited" {
		t.Fatalf("SetShareAccess failed: st=%+v saw=%v err=%v", st, sawAccessPatch, err)
	}
	lnk, err := CreateShareInviteLink(context.Background(), imported.ID, "interact", 1, time.Hour)
	if err != nil || !strings.Contains(lnk.URL, "#invite=inv_tok") {
		t.Fatalf("CreateShareInviteLink failed: lnk=%+v err=%v", lnk, err)
	}
}
