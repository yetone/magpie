package library

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// nuzar_0 on X: which of a server's tools the model is given whole, and
// which are searched for first, is picked tool by tool. Through the router
// Pi is told in magpie's one entry.
func TestShownToolsPiThroughRouter(t *testing.T) {
	h := hubSandbox(t)
	setPiVersion(t, "1.6.0")
	file := filepath.Join(h, ".pi/agent/mcp.json")
	write(t, file, `{"mcpServers": {}}`)
	ok(t)(SetMCPHub(true))
	s := fakeStdio(t, "ok", nil)
	s.Name, s.Agents = "notes", []string{"pi"}
	ok(t)(SaveServer("", *s))
	exposure := func(want map[string]any, why string) {
		t.Helper()
		x := piServers(t, file)[HubEntry]["toolExposure"]
		if want == nil && x != nil || want != nil && !reflect.DeepEqual(x, want) {
			t.Fatalf("%s: toolExposure %v, want %v:\n%s", why, x, want, read(t, file))
		}
	}
	exposure(nil, "nothing pinned")
	ok(t)(ServerShownTools("notes", []string{"b"}))
	exposure(map[string]any{"notes__b": "direct"}, "b pinned")
	ok(t)(ServerShownTools("notes", []string{"a", "b"}))
	exposure(map[string]any{"notes__a": "direct", "notes__b": "direct"}, "a pinned too")
	// one turned off isn't given to anyone, pinned or not
	ok(t)(ServerTools("notes", []string{"a"}))
	exposure(map[string]any{"notes__b": "direct"}, "a turned off")
	ok(t)(ServerTools("notes", nil))
	exposure(map[string]any{"notes__a": "direct", "notes__b": "direct"}, "a on again")
	ok(t)(ServerShownTools("notes", nil))
	exposure(nil, "unpinned")
}

// With the router off a server's own entry in Pi names its tools as the
// server does, and what the user wrote there themselves stays.
func TestShownToolsPiOwnEntry(t *testing.T) {
	h := hubSandbox(t)
	setPiVersion(t, "1.6.0")
	file := filepath.Join(h, ".pi/agent/mcp.json")
	write(t, file, `{"mcpServers": {}}`)
	s := fakeStdio(t, "ok", nil)
	s.Name, s.Agents = "notes", []string{"pi"}
	ok(t)(SaveServer("", *s))
	entry := func() map[string]any { return piServers(t, file)["notes"] }
	if x := entry(); x == nil || x["toolExposure"] != nil {
		t.Fatalf("before any pin: %v", x)
	}
	ok(t)(ServerShownTools("notes", []string{"b"}))
	if x := entry()["toolExposure"]; !reflect.DeepEqual(x, map[string]any{"b": "direct"}) {
		t.Fatalf("b pinned: %v", x)
	}
	ok(t)(Sync())
	if x := entry()["toolExposure"]; !reflect.DeepEqual(x, map[string]any{"b": "direct"}) {
		t.Fatalf("after a sync: %v", x)
	}
	ok(t)(ServerShownTools("notes", nil))
	if x := entry()["toolExposure"]; x != nil {
		t.Fatalf("unpinned, yet %v", x)
	}
	theirs := map[string]any{"b": "direct", "c": "hidden"}
	var doc map[string]map[string]map[string]any
	if err := json.Unmarshal([]byte(read(t, file)), &doc); err != nil {
		t.Fatal(err)
	}
	doc["mcpServers"]["notes"]["toolExposure"] = theirs
	b, _ := json.Marshal(doc)
	write(t, file, string(b))
	for _, pins := range [][]string{{"a"}, nil} {
		ok(t)(ServerShownTools("notes", pins))
		if x := entry()["toolExposure"]; !reflect.DeepEqual(x, theirs) {
			t.Fatalf("pins %v: the user's toolExposure became %v", pins, x)
		}
	}
}

// The router marks a pinned tool always loaded, which Claude Code,
// Antigravity and its own find_tools go by, and the server it runs isn't
// started again for it.
func TestShownToolsMarkedByTheRouter(t *testing.T) {
	h := hubSandbox(t)
	write(t, filepath.Join(h, ".claude.json"), `{"mcpServers": {}}`)
	s := fakeStdio(t, "ok", nil)
	s.Name, s.Agents = "notes", []string{"claude"}
	ok(t)(SaveServer("", *s))
	ok(t)(SetMCPHub(true))
	marked := func() []string {
		t.Helper()
		var out []string
		for _, x := range (theHub{}).Tools(context.Background(), "claude") {
			if strings.Contains(string(x.Spec["_meta"]), `"anthropic/alwaysLoad":true`) && strings.Contains(string(x.Spec["_meta"]), `"antigravity/alwaysLoad":true`) {
				out = append(out, x.Tool)
			}
		}
		return out
	}
	if got := marked(); got != nil {
		t.Fatalf("nothing pinned, yet %v marked", got)
	}
	before := lib(t).server("notes")
	ok(t)(ServerShownTools("notes", []string{"c", "b"}))
	if got := marked(); !slices.Equal(got, []string{"b", "c"}) {
		t.Fatalf("marked %v, want b and c", got)
	}
	after := lib(t).server("notes")
	if len(after.ShownTools) != 2 || hubKey(before) != hubKey(after) {
		t.Fatalf("pinning a tool starts the server again (pins %v)", after.ShownTools)
	}
	if healthKey(before, nil) != healthKey(after, nil) {
		t.Fatal("pinning a tool asks the server for its tools again")
	}
	// the editor's save, which sends no pins, keeps them; the router's
	// own list has no more marks once they are gone
	s.Env["NOTES_DIR"] = "/tmp/notes"
	ok(t)(SaveServer("notes", *s))
	if got := marked(); !slices.Equal(got, []string{"b", "c"}) {
		t.Fatalf("after the editor's save: marked %v", got)
	}
	ok(t)(ServerShownTools("notes", nil))
	if got := marked(); got != nil {
		t.Fatalf("unpinned, yet %v marked", got)
	}
	if _, err := ServerShownTools("nope", []string{"a"}); err == nil || !strings.Contains(err.Error(), "no server called nope") {
		t.Fatalf("an unknown server: %v", err)
	}
}
