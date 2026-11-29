package library

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
)

// A hub entry conflict leaves an environment-referencing server unreachable
// to Antigravity, which cannot expand the reference itself. Direct servers it
// supports stay selectable, and its own magpie entry is kept.
func TestHubReachabilityRespectsEntryConflicts(t *testing.T) {
	for _, conflict := range []string{"library name taken", "agent entry own"} {
		t.Run(conflict, func(t *testing.T) {
			_, cfg := antigravity(t)
			t.Cleanup(hubStopAll)
			mcpPath := filepath.Join(cfg, "mcp_config.json")
			if conflict == "agent entry own" {
				write(t, mcpPath, `{"mcpServers":{"magpie":{"command":"user-mcp","args":["--keep"]}}}`)
			} else {
				write(t, mcpPath, `{}`)
			}

			ok(t)(SetMCPHub(true))
			if conflict == "library name taken" {
				ok(t)(SaveServer("", Server{Name: HubEntry, Transport: "stdio", Command: "magpie-mcp", Hub: HubDirect}))
			}
			ref := Server{Name: "docs", Transport: "http", URL: "https://example.com/mcp",
				Headers: map[string]string{"Authorization": "Bearer ${DOCS_TOKEN}"}}
			direct := Server{Name: "local", Transport: "stdio", Command: "npx", Args: []string{"-y", "local-mcp"}, Hub: HubDirect}
			ok(t)(SaveServer("", ref))
			ok(t)(SaveServer("", direct))

			l, err := load()
			if err != nil {
				t.Fatal(err)
			}
			view, err := Read(nil)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, a := range view.Agents {
				if a.ID == "agy" && a.Hub != map[string]string{"library name taken": hubTaken, "agent entry own": hubOwn}[conflict] {
					t.Errorf("%s conflict: view reports hub %q", conflict, a.Hub)
				}
				if a.ID == "agy" {
					found = true
				}
			}
			if !found {
				t.Fatal("Antigravity is missing from the view")
			}
			r := reachNow(l)
			if got := r.takes("agy", &ref); got {
				t.Errorf("%s conflict: Antigravity can be given the reference server through a router entry that cannot be written", conflict)
			}
			if got := r.takes("agy", &direct); !got {
				t.Errorf("%s conflict: Antigravity cannot be given a directly supported server", conflict)
			}

			if _, err := EveryServerAgents([]string{"agy"}, true); err != nil {
				t.Fatal(err)
			}
			l, err = load()
			if err != nil {
				t.Fatal(err)
			}
			if slices.Contains(l.server("docs").Agents, "agy") {
				t.Errorf("%s conflict: Turn all on selected docs: %v", conflict, l.server("docs").Agents)
			}
			if !slices.Contains(l.server("local").Agents, "agy") {
				t.Errorf("%s conflict: Turn all on omitted the directly supported server: %v", conflict, l.server("local").Agents)
			}

			entries, err := targetByID("agy").MCP.entries()
			if err != nil {
				t.Fatal(err)
			}
			if conflict == "agent entry own" {
				entry, _ := json.Marshal(entries[HubEntry])
				if string(entry) != `{"args":["--keep"],"command":"user-mcp"}` {
					t.Errorf("the agent's own magpie entry changed: %s", entry)
				}
			}
		})
	}
}

// Without either conflict, Antigravity gets the router entry, which keeps a
// ${NAME} header out of its own MCP file while the router expands it.
func TestHubReachabilityAllowsEnvRefThroughRouter(t *testing.T) {
	_, cfg := antigravity(t)
	t.Cleanup(hubStopAll)
	mcpPath := filepath.Join(cfg, "mcp_config.json")
	write(t, mcpPath, `{}`)
	ok(t)(SetMCPHub(true))
	ref := Server{Name: "docs", Transport: "http", URL: "https://example.com/mcp",
		Headers: map[string]string{"Authorization": "Bearer ${DOCS_TOKEN}"}}
	ok(t)(SaveServer("", ref))

	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if got := reachNow(l).takes("agy", &ref); !got {
		t.Fatal("Antigravity cannot take a reference server through the available router")
	}
	if _, err := EveryServerAgents([]string{"agy"}, true); err != nil {
		t.Fatal(err)
	}
	l, err = load()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(l.server("docs").Agents, "agy") {
		t.Fatalf("Turn all on did not select docs: %v", l.server("docs").Agents)
	}
	entries, err := targetByID("agy").MCP.entries()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := entries[HubEntry]; !ok {
		t.Fatal("Antigravity did not receive the router entry")
	}
	if _, ok := entries["docs"]; ok {
		t.Fatal("the reference server was written directly to Antigravity")
	}
	b, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains([]byte(string(b)), byte('$')) {
		t.Fatalf("${NAME} reached Antigravity's MCP file: %s", b)
	}
}

// A router entry cannot be considered ready when the agent's MCP file cannot
// be read, while a directly supported server remains reachable.
func TestHubReachabilityRejectsUnreadableMCPFile(t *testing.T) {
	_, cfg := antigravity(t)
	t.Cleanup(hubStopAll)
	mcpPath := filepath.Join(cfg, "mcp_config.json")
	write(t, mcpPath, `{}`)
	ok(t)(SetMCPHub(true))
	ref := Server{Name: "docs", Transport: "http", URL: "https://example.com/mcp",
		Headers: map[string]string{"Authorization": "Bearer ${DOCS_TOKEN}"}}
	direct := Server{Name: "local", Transport: "stdio", Command: "npx", Args: []string{"-y", "local-mcp"}, Hub: HubDirect}
	ok(t)(SaveServer("", ref))
	ok(t)(SaveServer("", direct))
	write(t, mcpPath, `{`) // leave the agent's file unreadable

	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	r := reachNow(l)
	view, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range view.Agents {
		if a.ID == "agy" {
			found = true
			if a.Hub != hubUnreadable {
				t.Fatalf("unreadable MCP file: view reports hub %q, want %q", a.Hub, hubUnreadable)
			}
		}
	}
	if !found {
		t.Fatal("unreadable MCP file: Antigravity is missing from the view")
	}
	if got := r.takes("agy", &ref); got {
		t.Fatal("Antigravity can be given a router server when its MCP file cannot be read")
	}
	if got := r.takes("agy", &direct); !got {
		t.Fatal("Antigravity cannot be given a directly supported server after an MCP read failure")
	}
}
