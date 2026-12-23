package gateway

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

// A page allowed one endpoint of another artifact can't reach its others
// through a parameter: not one a "/" makes, not one written out where the
// parameter goes, and never the handler with a path the manifest doesn't
// list.
func TestArtifactServerToolStaysOnItsEndpoint(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	h := New().Handler()

	caps := func(raw string) artifact.Capabilities {
		t.Helper()
		c, err := artifact.ParseCapabilities(json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	target, err := artifact.PublishPage(artifact.Publish{
		Page: []byte("<!doctype html><title>Target</title><p>t</p>"),
		Capabilities: caps(`{"endpoints": {"openapi": "3.1.0", "paths": {
			"/items/{id}": {"get": {"operationId": "get_item"}},
			"/items/{id}/secret": {"get": {"operationId": "get_secret"}},
			"/items/all": {"get": {"operationId": "get_all"}},
			"/of/{org}/{id}": {"get": {"operationId": "get_of"}},
			"/a": {"get": {"operationId": "twice"}},
			"/b": {"get": {"operationId": "twice"}}
		}}}`),
		Files: map[string][]byte{
			"_endpoints.js": []byte(`export default async function(req) { return { status: 200, body: { ran: req.path, params: req.params } }; }`),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>Caller</title><p>c</p>"),
		Capabilities: caps(`{"mcp": {"artifactServers": [{"server": "items", "artifact": "` + target.ID + `", "tools": ["get_item", "get_of", "twice"]}]}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	stok, err := artifact.ShellToken(page.ID)
	if err != nil {
		t.Fatal(err)
	}
	call := func(tool, input string) (int, string) {
		t.Helper()
		rr := postLocalJSON(t, h, "/a/"+page.ID+"/_api/mcp", map[string]any{
			"t": stok, "op": "call", "server": "items", "tool": tool, "input": json.RawMessage(input),
			"allowed": map[string]any{"kind": "artifact", "artifact": target.ID, "tools": []string{"get_item", "get_of", "twice"}},
		})
		return rr.Code, rr.Body.String()
	}

	for input, ran := range map[string]string{
		`{"params": {"id": "it_milk"}}`:      "/items/it_milk",
		`{"id": "it_milk"}`:                  "/items/it_milk",
		`{"params": {"id": 12345678}}`:       "/items/12345678",
		`{"params": {"id": "100%"}}`:         "/items/100%",
		`{"params": {"id": "牛奶"}}`:           "/items/牛奶",
		`{"params": {"id": "a"}, "id": "b"}`: "/items/a",
	} {
		if code, body := call("get_item", input); code != http.StatusOK || !strings.Contains(body, `"ran":"`+ran+`"`) {
			t.Errorf("get_item %s: %d %s, want %s run", input, code, body, ran)
		}
	}
	for _, input := range []string{
		`{"params": {"id": "1/secret"}}`,
		`{"id": "1/secret"}`,
		`{"params": {"id": "1%2Fsecret"}}`,
		`{"params": {"id": "all"}}`,
		`{"params": {"id": "all?x"}}`,
		`{"params": {"id": ".."}}`,
		`{"params": {"id": ""}}`,
		`{"params": {"id": ["all"]}}`,
		`{}`,
		`[]`,
	} {
		if code, body := call("get_item", input); code != http.StatusBadRequest || strings.Contains(body, `"ran"`) {
			t.Errorf("get_item %s: %d %s, want it refused", input, code, body)
		}
	}
	// a value that is another parameter's name goes as it is
	for range 20 {
		if code, body := call("get_of", `{"params": {"org": "{id}", "id": "x"}}`); code != http.StatusOK || !strings.Contains(body, `"org":"{id}"`) {
			t.Fatalf("get_of: %d %s", code, body)
		}
	}
	// of two endpoints with one name, always the same one
	for range 20 {
		if code, body := call("twice", `{}`); code != http.StatusOK || !strings.Contains(body, `"ran":"/a"`) {
			t.Fatalf("twice: %d %s", code, body)
		}
	}
}
