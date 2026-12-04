package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// /v1/models' magpie_label names a model as the agents' lists do, by the
// Provider in model names setting: on, as by default, a name the user gave
// a model has its provider's after it like any other (#203); own, that
// name is just as they wrote it and the vendor's keep theirs (#92: "Opus
// 5.5", not "Opus 5.5 · Claude Code"); off, none has it (#335).
// display_name is the name alone throughout.
func TestModelsListSuffixModes(t *testing.T) {
	fresh(t)
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	data := `{"a":{"models":{"sol":{"id":"sol","name":"Sol"}}},"b":{"models":{"luna":{"id":"luna","name":"Luna"}}}}`
	if err := os.WriteFile(catalog.CachePath(), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	for id, m := range map[string]string{"a": "sol", "b": "luna"} {
		if err := provider.Save(provider.Provider{ID: id, Name: "Vendor " + strings.ToUpper(id), Catalog: id, Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{m}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SetModelName("a/sol", "Sol 5"); err != nil {
		t.Fatal(err)
	}
	list := func(header ...string) map[string]string {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/v1/models", nil)
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		New().Handler().ServeHTTP(rec, r)
		var out struct {
			Data []struct {
				ID    string `json:"id"`
				Name  string `json:"display_name"`
				Label string `json:"magpie_label"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, m := range out.Data {
			got[m.ID] = m.Name + "|" + m.Label
		}
		return got
	}
	for _, c := range []struct{ mode, sol, luna string }{
		{provider.SuffixOn, "Sol 5|Sol 5 · Vendor A", "Luna|Luna · Vendor B"},
		{provider.SuffixOwn, "Sol 5|Sol 5", "Luna|Luna · Vendor B"},
		{provider.SuffixOff, "Sol 5|Sol 5", "Luna|Luna"},
		// Model IDs as names (#8645): display_name too, so a client that
		// shows it shows the id the agents' lists give
		{provider.SuffixID, "Sol 5|Sol 5", "b/luna|b/luna"},
		// the provider before the names (Sinian__ on X): display_name
		// too, so a client's picker sorting by it keeps each provider's
		// together; the ids stay
		{provider.SuffixFirst, "Vendor A · Sol 5|Vendor A · Sol 5", "Vendor B · Luna|Vendor B · Luna"},
	} {
		if err := provider.SetSuffixMode(c.mode); err != nil {
			t.Fatal(err)
		}
		if got := list(); got["a/sol"] != c.sol || got["b/luna"] != c.luna {
			t.Fatalf("%s: %v", c.mode, got)
		}
	}
	// another magpie names the models by its own user's switch, from the
	// vendor's names it is given
	if got := list(provider.DrawersHeader, "1"); !strings.HasPrefix(got["b/luna"], "Luna|") {
		t.Fatalf("another magpie: %v", got)
	}
}

// Image models in /v1/models (?kind=image) follow Model IDs as names too,
// for the agent asking; another magpie's request keeps the vendor's name
// (#8645).
func TestDrawerRowsFollowModelIDsAsNames(t *testing.T) {
	fresh(t)
	drawingRelay(t, "hd", "gpt-image-shown")
	rows := func(header ...string) map[string]string {
		r := httptest.NewRequest("GET", "/v1/models", nil)
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		out := map[string]string{}
		for _, o := range drawerObjects(r) {
			out[o["id"].(string)] = o["display_name"].(string) + "|" + o["magpie_label"].(string)
		}
		return out
	}
	const ref = "hd/gpt-image-shown"
	before := rows()[ref]
	if before == "" || strings.HasPrefix(before, ref) {
		t.Fatalf("on: %q", before)
	}
	if err := provider.SetSuffixMode(provider.SuffixID); err != nil {
		t.Fatal(err)
	}
	if got := rows()[ref]; got != ref+"|"+ref {
		t.Fatalf("Model IDs as names: %q", got)
	}
	if got := rows(provider.DrawersHeader, "1")[ref]; got != before {
		t.Fatalf("another magpie: %q, want %q", got, before)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.ModelNames = map[string]string{ref: "Painter"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := rows()[ref]; got != "Painter|Painter" {
		t.Fatalf("named by the user: %q", got)
	}
}
