package gateway

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

// primitivesPage is a page with the mcp manifest given, a Library whose
// "docs-srv" has a tool, a resource and a prompt, and post, one call to the
// page's mcp route from this computer. asked are the calls that reached the
// server.
func primitivesPage(t *testing.T, manifest string) (post func(body map[string]any, hdr ...string) (int, string), asked func() []string) {
	t.Helper()
	fresh(t)
	var mu sync.Mutex
	var got []string
	withHub(t, &fakePrimitivesHub{
		servers: []HubServer{{Name: "docs-srv"}},
		tools: []HubTool{
			{Server: "docs-srv", Tool: "search", Spec: hubSpec("search")},
			{Server: "docs-srv", Tool: "remove", Spec: hubSpec("remove")},
		},
		reqHandler: func(server, method string, params json.RawMessage) (json.RawMessage, error) {
			mu.Lock()
			got = append(got, method+" "+string(params))
			mu.Unlock()
			if server != "docs-srv" {
				return nil, errors.New("no " + server)
			}
			return json.RawMessage(`{"answer":"` + method + `"}`), nil
		},
	})
	caps, err := artifact.ParseCapabilities(json.RawMessage(manifest))
	if err != nil {
		t.Fatal(err)
	}
	page, err := artifact.PublishPage(artifact.Publish{Page: []byte("<!doctype html><title>Docs</title><p>ok</p>"), Capabilities: caps})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := artifact.ShellToken(page.ID)
	if err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	post = func(body map[string]any, hdr ...string) (int, string) {
		t.Helper()
		body["t"] = tok
		b, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, ArtifactPagePath+page.ID+"/_api/mcp", strings.NewReader(string(b)))
		r.RemoteAddr, r.Host = "127.0.0.1:50001", "127.0.0.1:3425"
		r.Header.Set("Content-Type", "text/plain")
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	return post, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
}

var primitiveOps = []map[string]any{
	{"op": "list_resources"},
	{"op": "read_resource", "uri": "doc://guide"},
	{"op": "list_prompts"},
	{"op": "get_prompt", "prompt": "summarize"},
}

func with(body map[string]any, more ...any) map[string]any {
	out := map[string]any{"server": "docs-srv"}
	for k, v := range body {
		out[k] = v
	}
	for i := 0; i+1 < len(more); i += 2 {
		out[more[i].(string)] = more[i+1]
	}
	return out
}

// A manifest of a server's tools is a manifest of those: a page that
// declares one tool reads none of the server's resources and gets none of
// its prompts, whatever the shell says the viewer allowed.
func TestArtifactMCPToolsAreNotResources(t *testing.T) {
	post, asked := primitivesPage(t, `{"mcp":{"servers":[{"server":"docs-srv","tools":["search"]}]}}`)
	all := map[string]any{"kind": "connector", "tools": []string{"search"}, "resources": true, "prompts": true}
	for _, op := range primitiveOps {
		for _, body := range []map[string]any{with(op), with(op, "allowed", all)} {
			if code, said := post(body); code != http.StatusForbidden || !strings.Contains(said, `"not_in_manifest"`) {
				t.Errorf("%v: %d %s, want 403 not_in_manifest", op["op"], code, said)
			}
		}
	}
	if got := asked(); len(got) != 0 {
		t.Fatalf("the server was asked %q", got)
	}
	// one of the two is not the other
	post, asked = primitivesPage(t, `{"mcp":{"servers":[{"server":"docs-srv","resources":true}]}}`)
	for i, op := range primitiveOps {
		code, said := post(with(op, "allowed", all))
		if i < 2 && code != http.StatusOK || i >= 2 && code != http.StatusForbidden {
			t.Errorf("resources only, %v: %d %s", op["op"], code, said)
		}
	}
	if code, said := post(map[string]any{"op": "call", "server": "docs-srv", "tool": "search", "allowed": all}); code != http.StatusForbidden || !strings.Contains(said, `"not_in_manifest"`) {
		t.Errorf("a tool of a server declared for its resources: %d %s", code, said)
	}
	if got := asked(); len(got) != 2 {
		t.Fatalf("the server was asked %q", got)
	}
}

// What the manifest declares runs only as far as the viewer allowed it: the
// version served now may ask for more than the one they were asked about.
func TestArtifactMCPAllowedOnlyWhatWasAsked(t *testing.T) {
	post, asked := primitivesPage(t, `{"mcp":{"servers":[{"server":"docs-srv","tools":["search","remove"],"resources":true,"prompts":true}]}}`)
	refused := func(what string, body map[string]any) {
		t.Helper()
		if code, said := post(body); code != http.StatusForbidden || !strings.Contains(said, `"approval_required"`) {
			t.Errorf("%s: %d %s, want 403 approval_required", what, code, said)
		}
	}
	search := map[string]any{"op": "call", "tool": "search"}
	remove := map[string]any{"op": "call", "tool": "remove"}
	tools := map[string]any{"kind": "connector", "tools": []string{"search"}}
	for _, op := range primitiveOps {
		// no record of what was asked: a yes from before resources were asked about
		refused("an old yes, "+op["op"].(string), with(op))
		refused("a yes to a tool, "+op["op"].(string), with(op, "allowed", tools))
	}
	refused("another tool", with(remove, "allowed", tools))
	refused("another tool described", map[string]any{"op": "describe", "server": "docs-srv", "tool": "remove", "allowed": tools})
	refused("a yes to an artifact of the name", with(search, "allowed", map[string]any{"kind": "artifact", "artifact": strings.Repeat("a", 26), "tools": []string{"search"}}))
	refused("nothing allowed", with(search, "allowed", map[string]any{}))
	refused("resources, not prompts", with(primitiveOps[2], "allowed", map[string]any{"kind": "connector", "resources": true}))
	refused("prompts, not resources", with(primitiveOps[0], "allowed", map[string]any{"kind": "connector", "prompts": true}))
	if got := asked(); len(got) != 0 {
		t.Fatalf("the server was asked %q", got)
	}
	// and what was allowed runs, an old yes to the server's tools too
	for _, body := range []map[string]any{with(search), with(search, "allowed", tools),
		with(primitiveOps[1], "allowed", map[string]any{"kind": "connector", "resources": true}),
		with(primitiveOps[3], "allowed", map[string]any{"kind": "connector", "prompts": true})} {
		if code, said := post(body); code != http.StatusOK {
			t.Errorf("%v: %d %s", body, code, said)
		}
	}
	if got := asked(); !slices.Equal(got, []string{`resources/read {"uri":"doc://guide"}`, `prompts/get {"name":"summarize"}`}) {
		t.Fatalf("the server was asked %q", got)
	}
}

// A key held to some of a server's tools reads none of its resources and
// gets none of its prompts through a page, one held to another server
// neither, and one given the whole server both.
func TestArtifactMCPPrimitivesHeldByKey(t *testing.T) {
	post, asked := primitivesPage(t, `{"mcp":{"servers":[{"server":"docs-srv","tools":["search"],"resources":true,"prompts":true}]}}`)
	all := map[string]any{"kind": "connector", "tools": []string{"search"}, "resources": true, "prompts": true}
	key := func(name string, mcp ...string) []string {
		return []string{"Authorization", "Bearer " + keyHeldToMCP(t, name, mcp...)}
	}
	some, other, whole := key("Some", "docs-srv/search"), key("Other", "github"), key("Whole", "docs-srv")
	for _, op := range primitiveOps {
		if code, said := post(with(op, "allowed", all), some...); code != http.StatusForbidden || !strings.Contains(said, `"blocked_by_policy"`) {
			t.Errorf("a key held to some of its tools, %v: %d %s", op["op"], code, said)
		}
		// a server the key isn't given isn't there for it
		if code, said := post(with(op, "allowed", all), other...); code != http.StatusNotFound || !strings.Contains(said, `"server_not_connected"`) {
			t.Errorf("a key held to another server, %v: %d %s", op["op"], code, said)
		}
	}
	if got := asked(); len(got) != 0 {
		t.Fatalf("the server was asked %q", got)
	}
	for _, op := range primitiveOps {
		if code, said := post(with(op, "allowed", all), whole...); code != http.StatusOK {
			t.Errorf("a key given the server, %v: %d %s", op["op"], code, said)
		}
	}
}

// A prompt's arguments are an object, and a call to a server's prompts or
// resources is held to the size any call is.
func TestArtifactMCPPrimitiveInput(t *testing.T) {
	post, asked := primitivesPage(t, `{"mcp":{"servers":[{"server":"docs-srv","resources":true,"prompts":true}]}}`)
	all := map[string]any{"kind": "connector", "resources": true, "prompts": true}
	big := strings.Repeat("x", artifactMCPInput+1)
	for what, body := range map[string]map[string]any{
		"arguments that are a list": with(primitiveOps[3], "input", []any{1}),
		"arguments that are text":   with(primitiveOps[3], "input", "ai"),
		"arguments past the size":   with(primitiveOps[3], "input", map[string]any{"topic": big}),
		"a uri past the size":       with(primitiveOps[1], "uri", "doc://"+big),
		"no uri":                    with(primitiveOps[1], "uri", " "),
		"no prompt":                 with(primitiveOps[3], "prompt", ""),
	} {
		body["allowed"] = all
		if code, said := post(body); code < 400 || code >= 500 {
			t.Errorf("%s: %d %.200s", what, code, said)
		}
	}
	if got := asked(); len(got) != 0 {
		t.Fatalf("the server was asked %.200q", got)
	}
	if code, said := post(with(primitiveOps[3], "input", map[string]any{"topic": "ai"}, "allowed", all)); code != http.StatusOK {
		t.Fatalf("%d %s", code, said)
	}
	if got := asked(); !slices.Equal(got, []string{`prompts/get {"arguments":{"topic":"ai"},"name":"summarize"}`}) {
		t.Fatalf("the server was asked %q", got)
	}
}

// An artifact's tools run only for a viewer who was asked about that
// artifact: a later version that points the same name at another one, or at
// a server of the Library, is asked about again. The list names an artifact
// by its title, not by the page's word for it.
func TestArtifactMCPAnotherArtifactAsksAgain(t *testing.T) {
	fresh(t)
	withHub(t, &fakePrimitivesHub{servers: []HubServer{{Name: "items"}}, tools: []HubTool{{Server: "items", Tool: "get_item", Spec: hubSpec("get_item")}}})
	h := New().Handler()
	parse := func(raw string) artifact.Capabilities {
		t.Helper()
		c, err := artifact.ParseCapabilities(json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	target := func(title string) string {
		t.Helper()
		a, err := artifact.PublishPage(artifact.Publish{
			Page:         []byte("<!doctype html><title>" + title + "</title><p>t</p>"),
			Capabilities: parse(`{"endpoints": {"openapi": "3.1.0", "paths": {"/item": {"get": {"operationId": "get_item"}}}}}`),
			Files:        map[string][]byte{"_endpoints.js": []byte(`export default async function(req) { return { status: 200, body: { from: "` + title + `" } }; }`)},
		})
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	one, two := target("Shopping list"), target("Bank accounts")
	page, err := artifact.PublishPage(artifact.Publish{Page: []byte("<!doctype html><title>Caller</title><p>c</p>"),
		Capabilities: parse(`{"mcp": {"artifactServers": [{"server": "items", "artifact": "` + two + `", "tools": ["get_item"]}]}}`)})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := artifact.ShellToken(page.ID)
	if err != nil {
		t.Fatal(err)
	}
	call := func(allowed any) (int, string) {
		t.Helper()
		body := map[string]any{"t": tok, "op": "call", "server": "items", "tool": "get_item", "input": map[string]any{}}
		if allowed != nil {
			body["allowed"] = allowed
		}
		rr := postLocalJSON(t, h, "/a/"+page.ID+"/_api/mcp", body)
		return rr.Code, rr.Body.String()
	}
	for what, allowed := range map[string]any{
		"asked about the other artifact": map[string]any{"kind": "artifact", "artifact": one, "tools": []string{"get_item"}},
		"asked about a Library server":   map[string]any{"kind": "connector", "tools": []string{"get_item"}},
		"an old yes, to a name alone":    nil,
	} {
		if code, said := call(allowed); code != http.StatusForbidden || !strings.Contains(said, `"approval_required"`) || strings.Contains(said, "Bank") {
			t.Errorf("%s: %d %s, want 403 approval_required", what, code, said)
		}
	}
	if code, said := call(map[string]any{"kind": "artifact", "artifact": two, "tools": []string{"get_item"}}); code != http.StatusOK || !strings.Contains(said, "Bank accounts") {
		t.Fatalf("asked about this one: %d %s", code, said)
	}
	rr := postLocalJSON(t, h, "/a/"+page.ID+"/_api/mcp", map[string]any{"t": tok, "op": "list"})
	var out struct {
		Manifest []struct{ Server, Kind, Artifact, Title string }
	}
	if json.Unmarshal(rr.Body.Bytes(), &out) != nil || len(out.Manifest) != 1 || out.Manifest[0].Title != "Bank accounts" || out.Manifest[0].Artifact != two || out.Manifest[0].Kind != "artifact" {
		t.Fatalf("the list says %s", rr.Body)
	}
	// a later version makes the name the Library's server, and leaves the
	// artifact's id where nothing reads it
	if _, err := artifact.PublishPage(artifact.Publish{ID: page.ID,
		Capabilities: parse(`{"mcp": {"servers": [{"server": "items", "kind": "connector", "artifact": "` + two + `", "tools": ["get_item"]}]}}`)}); err != nil {
		t.Fatal(err)
	}
	if code, said := call(map[string]any{"kind": "artifact", "artifact": two, "tools": []string{"get_item"}}); code != http.StatusForbidden || !strings.Contains(said, `"approval_required"`) {
		t.Errorf("a yes to the artifact, for the Library's server of its name: %d %s, want 403 approval_required", code, said)
	}
	if code, said := call(map[string]any{"kind": "connector", "artifact": two, "tools": []string{"get_item"}}); code != http.StatusOK {
		t.Errorf("asked about the Library's server: %d %s", code, said)
	}
}
