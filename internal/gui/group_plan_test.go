package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// groups/plan answers where the group it is sent, drafted and unsaved,
// would send requests now under the routing picked, and saves nothing; a
// draft with no name yet is planned too.
func TestGroupPlanRoute(t *testing.T) {
	sandboxHome(t)
	if err := provider.Save(provider.Provider{ID: "acme", Name: "Acme", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"big", "small"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	for _, body := range []string{
		`{"group": {"id": "draft", "name": "Draft", "members": ["acme/small", "acme/big"], "routing": "order"}}`,
		`{"group": {"members": ["acme/small", "acme/big"], "routing": "order"}}`,
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/plan", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var got gateway.GroupPlan
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Routing != "order" || len(got.Rows) != 2 || got.Rows[0].Member != "acme/small" || got.Rows[1].Model != "big" {
			t.Fatalf("%s", w.Body)
		}
	}
	if len(provider.Groups()) != 0 {
		t.Fatal("the draft was saved")
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/plan", strings.NewReader(`{"group": {"id": "draft", "name": "Draft"}}`)))
	if w.Code == 200 {
		t.Fatalf("a group with no members planned: %s", w.Body)
	}
}
