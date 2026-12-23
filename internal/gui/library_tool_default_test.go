package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A tool's default argument (rigentei on X) is saved from the MCP servers
// page, comes back in its view, and is taken away by an empty value; one
// that isn't JSON is refused.
func TestToolDefaultRoute(t *testing.T) {
	sandboxHome(t)
	h := Handler(nil, nil)
	post := func(action, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/library/servers/"+action, strings.NewReader(body)))
		return rec
	}
	// a save answers the page, a default its MCP part
	type servers []struct{ ToolDefaults json.RawMessage }
	defaults := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		var v struct {
			Servers servers
			MCP     struct{ Servers servers }
		}
		err := json.Unmarshal(rec.Body.Bytes(), &v)
		all := append(v.Servers, v.MCP.Servers...)
		if err != nil || len(all) != 1 {
			t.Fatalf("%v %s", err, rec.Body)
		}
		return string(all[0].ToolDefaults)
	}
	if got := defaults(post("save", `{"server":{"name":"web","transport":"stdio","command":"npx"}}`)); got != "" {
		t.Fatalf("a new one has %s", got)
	}
	if got := defaults(post("tool-default", `{"name":"web","tool":"search","arg":"output_format","value":"\"json\""}`)); got != `{"search":{"output_format":"json"}}` {
		t.Fatalf("saved %s", got)
	}
	if rec := post("tool-default", `{"name":"web","tool":"search","arg":"output_format","value":"json"}`); rec.Code == http.StatusOK {
		t.Fatalf("taken: %s", rec.Body)
	}
	if got := defaults(post("tool-default", `{"name":"web","tool":"search","arg":"output_format","value":""}`)); got != "" {
		t.Fatalf("taken away, it has %s", got)
	}
}
