package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The Routing page's switch goes with the group both ways, follows a rename
// of the group, and the preview of an edit not saved yet has it (#2101).
func TestGroupRuleOnlyRoundTrip(t *testing.T) {
	sandboxHome(t)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "ka", Chat: "http://127.0.0.1:1/v1", Models: []string{"big", "small"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	call := func(path, body string, out any) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), out) != nil {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	const group = `"name":"Team","members":["a/big","a/small"],"routing":"order","rules":[{"use":"a/small","effort":"low"}],"ruleOnly":["a/small"]`
	for _, id := range []string{`"id":"team"`, `"id":"crew","from":"team"`} {
		var got groupsJSON
		call("/api/groups/save", `{`+id+`,`+group+`}`, &got)
		if i := slices.IndexFunc(got.Groups, func(g groupJSON) bool { return strings.Contains(id, `"id":"`+g.ID+`"`) }); i < 0 || !slices.Equal(got.Groups[i].RuleOnly, []string{"a/small"}) {
			t.Fatalf("saved %s: %+v", id, got.Groups)
		}
	}
	var plan struct {
		Rows, Out []struct {
			Member   string `json:"member"`
			RuleOnly bool   `json:"ruleOnly"`
		}
	}
	call("/api/groups/plan", `{"group":{`+group+`}}`, &plan)
	if len(plan.Rows) != 1 || len(plan.Out) != 1 || !plan.Out[0].RuleOnly {
		t.Fatalf("plan: %+v", plan)
	}
}
