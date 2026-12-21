package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// #10981: importing a shared set of instructions from the market restores
// its main rule and every sub-rule in order, with each sub-rule's name and
// body, while older shared sets without subs still import cleanly.
func TestSetFromMarketRestoresSubs(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_DATA_HOME", dir)

	const withSubsID = "packabcdefgh"
	const plainID = "plainabcdefg"
	const badSubID = "badsubabcdef"

	pages := map[string]map[string]any{
		withSubsID: {
			"id": withSubsID, "url": "https://usemagpie.ai/i/" + withSubsID, "kind": "instructions",
			"title": "Team Pack", "version": 1, "public": true,
			"item": map[string]any{
				"magpie": "instructions", "version": 1,
				"instructions": map[string]any{
					"name": "Team Pack",
					"text": "# Main\nSee [testing](guides/testing.md) and [style](style.md).",
					"subs": []map[string]any{
						{"name": "guides/testing.md", "text": "Run go test -race."},
						{"name": "style.md", "text": "Prefer small functions."},
						{"name": "notes.md", "text": ""},
					},
				},
			},
		},
		plainID: {
			"id": plainID, "url": "https://usemagpie.ai/i/" + plainID, "kind": "instructions",
			"title": "Plain", "version": 1, "public": true,
			"item": map[string]any{
				"magpie": "instructions", "version": 1,
				"instructions": map[string]any{
					"name": "Plain",
					"text": "Be concise.",
				},
			},
		},
		badSubID: {
			"id": badSubID, "url": "https://usemagpie.ai/i/" + badSubID, "kind": "instructions",
			"title": "Bad Sub", "version": 1, "public": true,
			"item": map[string]any{
				"magpie": "instructions", "version": 1,
				"instructions": map[string]any{
					"name": "Bad Sub",
					"text": "# Bad",
					"subs": []map[string]any{
						{"name": "../../escape.md", "text": "nope"},
					},
				},
			},
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for id, body := range pages {
			if r.URL.Path == "/api/library/instructions/"+id {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(body)
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("MAGPIE_SHARE_SITE", srv.URL)

	ctx := context.Background()
	if _, err := setFromMarket(ctx, withSubsID); err != nil {
		t.Fatalf("setFromMarket(withSubs): %v", err)
	}
	if _, err := setFromMarket(ctx, plainID); err != nil {
		t.Fatalf("setFromMarket(plain): %v", err)
	}
	if _, err := setFromMarket(ctx, badSubID); err == nil {
		t.Fatal("setFromMarket(badSub) succeeded, want error on path traversal sub-rule")
	}

	iv, err := library.ReadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	var gotPack, gotPlain *library.SetView
	for i := range iv.Sets {
		switch iv.Sets[i].Name {
		case "Team Pack":
			gotPack = &iv.Sets[i]
		case "Plain":
			gotPlain = &iv.Sets[i]
		}
	}
	if gotPack == nil {
		t.Fatalf("imported Team Pack not found in %+v", iv.Sets)
	}
	if gotPack.Text != "# Main\nSee [testing](guides/testing.md) and [style](style.md)." {
		t.Errorf("main text = %q", gotPack.Text)
	}
	wantSubs := []library.SubView{
		{Name: "guides/testing.md", Text: "Run go test -race."},
		{Name: "style.md", Text: "Prefer small functions."},
		{Name: "notes.md", Text: ""},
	}
	if !slices.Equal(gotPack.Subs, wantSubs) {
		t.Errorf("subs = %+v, want %+v", gotPack.Subs, wantSubs)
	}
	if gotPlain == nil || gotPlain.Text != "Be concise." || len(gotPlain.Subs) != 0 {
		t.Errorf("plain set = %+v", gotPlain)
	}
}
