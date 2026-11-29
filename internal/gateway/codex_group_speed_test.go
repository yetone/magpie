package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The desktop catalog is the one Lody's app-server reads (#7104, p1ac4).
// Its generated group entry needs legacy Fast as well as priority, and a
// refresh after the group's fast member leaves must take both back.
func TestCodexDesktopGroupLegacyFastTiers(t *testing.T) {
	codexSignedIn(t)
	codexDeskReset(t)
	CodexDesktopChanged = func() {}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"models":[{"slug":"gpt-5.5","priority":1,"base_instructions":"fixture","visibility":"list"}]}`)
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	if err := provider.Save(provider.Provider{ID: "http", Name: "HTTP", Key: "k", Responses: up.URL + "/v1", Models: []string{"gpt-6-sol", "glm-4.6"}}); err != nil {
		t.Fatal(err)
	}
	setGroup := func(member string) {
		t.Helper()
		if err := provider.SaveGroup(provider.Group{ID: "gpt-adaptive", Name: "Adaptive GPT", Members: []string{"http/" + member}}); err != nil {
			t.Fatal(err)
		}
	}
	setGroup("gpt-6-sol")
	CodexDesktopCatalog()
	codexDeskAsked(t)
	check := func(wantFast bool) {
		t.Helper()
		b, ok := CodexDesktopCatalog()
		if !ok {
			t.Fatal("desktop catalog unknown after fixture answered")
		}
		var list struct {
			Models []map[string]any `json:"models"`
		}
		if err := json.Unmarshal(b, &list); err != nil {
			t.Fatal(err)
		}
		for _, m := range list.Models {
			if m["slug"] != "group/gpt-adaptive" {
				continue
			}
			if wantFast {
				if !reflect.DeepEqual(m["additional_speed_tiers"], []any{"fast"}) {
					t.Errorf("desktop priority group has no legacy Fast: %v", m["additional_speed_tiers"])
				}
				ts, _ := m["service_tiers"].([]any)
				if len(ts) == 0 || ts[0].(map[string]any)["id"] != "priority" {
					t.Errorf("desktop group lost priority: %v", ts)
				}
			} else if m["additional_speed_tiers"] != nil || len(m["service_tiers"].([]any)) != 0 {
				t.Errorf("desktop group kept Fast after its member changed: %v / %v", m["additional_speed_tiers"], m["service_tiers"])
			}
			return
		}
		t.Fatal("desktop catalog lost the group")
	}
	check(true)
	setGroup("glm-4.6")
	check(false)
	codexDeskAsked(t)
}
