package library

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
)

// wlz6, #7485: a sync may be waiting on a WSL skill directory while it
// holds mu, but the gateway and router can use the last saved Library
func TestHubReadsSavedLibraryWhileSyncLocked(t *testing.T) {
	hubSandbox(t)
	library := Library{
		MCPHub: true,
		MCP: []*Server{
			{Name: "web", Transport: "http", URL: "https://example.invalid/mcp", Agents: []string{"codex"}},
		},
	}
	if err := library.save(); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		name string
		read func() error
	}{
		{"gateway status", func() error {
			request := httptest.NewRequest(http.MethodGet, "/", nil)
			request.RemoteAddr, request.Host = "127.0.0.1:50000", "127.0.0.1:3425"
			response := httptest.NewRecorder()
			gateway.New().Front().ServeHTTP(response, request)
			var info struct {
				MCPHub bool `json:"mcp_hub"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &info); err != nil {
				return err
			}
			if response.Code != http.StatusOK || !info.MCPHub {
				return fmt.Errorf("gateway status = %d: %s", response.Code, response.Body)
			}
			return nil
		}},
		{"router calls", func() error {
			servers := hubServers("codex")
			if len(servers) != 1 || servers[0].Name != "web" {
				return fmt.Errorf("router servers = %+v", servers)
			}
			return nil
		}},
		{"router descriptions", func() error {
			servers := (theHub{}).Servers("codex")
			if len(servers) != 1 || servers[0].Name != "web" {
				return fmt.Errorf("router descriptions = %+v", servers)
			}
			return nil
		}},
	} {
		t.Run(check.name, func(t *testing.T) {
			mu.Lock()
			done := make(chan error, 1)
			go func() { done <- check.read() }()
			select {
			case err := <-done:
				mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				mu.Unlock()
				<-done
				t.Fatal("waited for the Library sync to release its lock")
			}
		})
	}
}

// Each routing read takes one saved revision, even while it is replaced
// The writer never shares the Library object that the readers decode
func TestHubSavedReadsKeepOneRevision(t *testing.T) {
	hubSandbox(t)
	saved := func(revision string) *Library {
		return &Library{MCPHub: true, MCP: []*Server{
			{Name: "routed-" + revision, Transport: "http", URL: "https://example.invalid/mcp", Agents: []string{"codex"}},
			{Name: "direct-" + revision, Transport: "http", URL: "https://example.invalid/direct", Agents: []string{"codex"}, Hub: HubDirect},
		}}
	}
	if err := saved("alpha").save(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for range 30 {
			for _, revision := range []string{"beta", "alpha"} {
				if err := saved(revision).save(); err != nil {
					done <- err
					return
				}
			}
		}
		done <- nil
	}()
	var problem string
	for range 60 {
		hub, direct := hubGiven("codex")
		if len(hub) != 1 || len(direct) != 1 {
			problem = fmt.Sprintf("incomplete routing read: hub %+v, direct %+v", hub, direct)
			break
		}
		if strings.TrimPrefix(hub[0].Name, "routed-") != strings.TrimPrefix(direct[0].Name, "direct-") {
			problem = fmt.Sprintf("mixed saved revisions: %s and %s", hub[0].Name, direct[0].Name)
			break
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if problem != "" {
		t.Fatal(problem)
	}
}

func TestHubSavedReadsRefuseInvalidLibrary(t *testing.T) {
	hubSandbox(t)
	write(t, path(), `{"mcpHub":true`)
	if (theHub{}).On() {
		t.Fatal("router is on with an unreadable Library")
	}
	if servers := hubServers("codex"); len(servers) != 0 {
		t.Fatalf("router serves an unreadable Library: %+v", servers)
	}
	if servers := (theHub{}).Servers("codex"); len(servers) != 0 {
		t.Fatalf("router lists an unreadable Library: %+v", servers)
	}
}

// Routing still repairs another computer's magpie path on its own copy,
// leaves a user's command alone, and writes neither repair back on a read
func TestHubSavedReadsKeepLocalRepairs(t *testing.T) {
	home := hubSandbox(t)
	here := filepath.Join(home, "Programs", "magpie.exe")
	write(t, here, "")
	thisMagpie(t, here)
	library := Library{MCPHub: true, MCP: []*Server{
		{Name: selfServerName, Transport: "stdio", Command: "/gone/Magpie.app/Contents/MacOS/magpie", Args: []string{"mcp", "image"}, Agents: []string{"codex"}},
		{Name: "own", Transport: "stdio", Command: "my-image-tool", Args: []string{"mcp", "image"}, Agents: []string{"codex"}, Hub: HubDirect},
	}}
	if err := library.save(); err != nil {
		t.Fatal(err)
	}
	before := read(t, path())
	servers := hubServers("codex")
	if len(servers) != 1 || servers[0].Command != here {
		t.Fatalf("router command was not repaired for this computer: %+v", servers)
	}
	hub, direct := hubGiven("codex")
	if len(hub) != 1 || hub[0].Command != here || len(direct) != 1 || direct[0].Command != "my-image-tool" {
		t.Fatalf("routing commands: hub %+v, direct %+v", hub, direct)
	}
	if after := read(t, path()); after != before {
		t.Fatalf("a routing read rewrote the saved Library: %s", after)
	}
	library.MCPHub = false
	if err := library.save(); err != nil {
		t.Fatal(err)
	}
	if (theHub{}).On() || len(hubServers("codex")) != 0 || len((theHub{}).Servers("codex")) != 0 {
		t.Fatal("routing still serves a Library whose switch was turned off")
	}
}
