package library

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gateway"
)

// heldTo is ctx asked with a gateway key held to a spend limit.
func heldTo(ctx context.Context) context.Context {
	return access.WithIdentity(ctx, access.Identity{KeyID: "k", KeyName: "k", Limit: &access.Limit{Period: "day", Tokens: 1}})
}

// Magpie Image Recognition asks the gateway as this computer's own, so the
// router judges who asked it for read_video: an agent here is listed it
// and its call reaches the gateway; another computer's, a held key's and
// an artifact page's aren't, whether the Library has the server as a
// program or as the gateway's address.
func TestHubGivesReadVideoToThisComputersAgents(t *testing.T) {
	hubSandbox(t)
	// no key of the gateway's own is asked for here
	gw := httptest.NewServer(gateway.New().Handler())
	t.Cleanup(gw.Close)
	t.Setenv("MAGPIE_GATEWAY", gw.URL)
	was := selfExe
	selfExe = func() (string, error) { return stableMagpie, nil }
	t.Cleanup(func() { selfExe = was })
	ok(t)(SaveServer("", Server{Name: "magpie-vision", Transport: "stdio", Command: stableMagpie, Args: []string{"mcp", "vision"}}))
	ok(t)(SaveServer("", Server{Name: "by-address", Transport: "http", URL: gw.URL + gateway.VisionMCPPath}))
	ok(t)(SetMCPHub(true))
	h := theHub{}
	bg := context.Background()
	here := gateway.WithHubVisitor(bg, gateway.HubVisitor{})
	gone, _ := json.Marshal(map[string]any{"path": filepath.Join(t.TempDir(), "gone.mp4")})
	for _, c := range []struct {
		name  string
		ctx   context.Context
		given bool
	}{
		{"an agent here", here, true},
		// one with a key is given the gateway's own route instead, which
		// judges it itself (HubVisitor.Twin)
		{"another computer", gateway.WithHubVisitor(bg, gateway.HubVisitor{Away: true}), false},
		{"a held key here", heldTo(here), false},
		{"an artifact page", bg, false},
	} {
		names := hubNames(h.Tools(c.ctx, ""))
		for _, server := range []string{"magpie-vision", "by-address"} {
			if !slices.Contains(names, server+"/analyze_image") || slices.Contains(names, server+"/read_video") != c.given {
				t.Errorf("%s is listed %v", c.name, names)
			}
			res, err := h.Call(c.ctx, "", server, "read_video", gone)
			if c.given {
				if err != nil || !strings.Contains(hubText(t, res), "couldn't read the video") {
					t.Errorf("%s at %s: %s %v", c.name, server, res, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "read_video reads") {
				t.Errorf("%s at %s: ran, %s %v", c.name, server, res, err)
			}
		}
	}
}

// At /mcp/run/ too, where magpie runs the server for an agent, a held
// key's call of read_video isn't passed to the program, however it spells
// the name: the program isn't there to start, and what comes back says why
// it was refused.
func TestRunGivesNoHeldKeyReadVideo(t *testing.T) {
	resetRuns(t)
	runGiven(map[string]runSpec{"fake": {Command: filepath.Join(t.TempDir(), "gone"), Args: []string{"mcp", "vision"}, Env: map[string]string{"HOME": os.Getenv("HOME")}}})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ServeRun(w, r.WithContext(heldTo(r.Context())), strings.TrimPrefix(r.URL.Path, RunPath))
	}))
	t.Cleanup(srv.Close)
	for _, params := range []string{
		`{"name":"read_video","arguments":{"path":"/a.mp4"}}`,
		`{"name":"read_video","Name":"analyze_image","arguments":{"path":"/a.mp4"}}`,
		`{"Name":"read_video","name":"analyze_image","arguments":{"path":"/a.mp4"}}`,
		`{"x":1e999,"name":"read_video","arguments":{"path":"/a.mp4"}}`,
	} {
		if got, _ := call(t, srv, "", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":`+params+`}`); !strings.Contains(got, "held to some models") {
			t.Errorf("%s: %s", params, got)
		}
	}
}
