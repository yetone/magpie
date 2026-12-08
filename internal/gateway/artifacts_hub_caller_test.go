package gateway

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/sessions"
)

// An MCP client that says nothing of itself in its User-Agent (Pi's and
// OpenCode's fetch as node or Bun, PI-Desktop's as Electron) is the agent
// the router's address is for, the entry magpie wrote into that agent's
// config: else the servers that keep their caller kept nobody, and a
// page Pi published through the router sent its comments to Claude Code
// (czr on Discord). A client that names itself keeps its name, and a
// nameless one at the address for any app is left as it was.
func TestHubNamelessClientIsTheRoutersAgent(t *testing.T) {
	fresh(t)
	f, got := rootsHub(t)
	f.tools["pi"] = f.tools["claude"]
	f.tools["pi~work"] = f.tools["claude"]
	f.tools[""] = f.tools["claude"]
	srv := httptest.NewServer(lanGuard(New().Handler()))
	t.Cleanup(srv.Close)
	call := toolsCall("magpie-image__generate_image", `{}`)
	for _, c := range []struct{ path, ua, want string }{
		{HubMCPPath + "pi", "node", "pi"},
		{HubMCPPath + "pi", "Bun/1.3.0", "pi"},
		{HubMCPPath + "pi", "Go-http-client/1.1", "pi"},
		{HubMCPPath + "pi", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) PI-Desktop/0.24.0 Chrome/138.0 Electron/37.2.0 Safari/537.36", "pi"},
		{HubMCPPath + "pi~work", "node", "pi"},
		{HubMCPPath + "pi", "claude-code/2.1.314 (sdk-cli)", "claude-code/2.1.314"},
		{HubMCPPath + "pi", "some-client/1", "some-client/1"},
		{HubMCPAll, "node", "node"},
	} {
		res := hubPostTo(t, srv.URL+c.path, call, "application/json", c.ua)
		if res.StatusCode != 200 {
			t.Fatalf("%s as %q: %d", c.path, c.ua, res.StatusCode)
		}
		select {
		case h := <-got:
			if h.Client != c.want {
				t.Errorf("%s as %q: client %q, want %q", c.path, c.ua, h.Client, c.want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s as %q: not called", c.path, c.ua)
		}
	}
}

// A page published through the router is kept with what the router
// tells Magpie Artifacts (the agent, its roots), not with the bridge the
// router runs once in magpie's own folder: Pi, which answers no roots,
// is kept as Pi with no folder, and a comment on it resumes the Pi
// session that published it, in that session's folder (czr on Discord:
// it was kept with no agent and the user's home, and went to Claude
// Code).
func TestArtifactPublishedThroughTheRouterGoesBackToItsAgent(t *testing.T) {
	h := artifacts(t)
	magpieDir := t.TempDir() // where the router started `magpie mcp artifacts`
	proj := t.TempDir()      // where Pi works
	publish := func(meta string) *artifact.Artifact {
		t.Helper()
		a, _ := json.Marshal(map[string]any{"html": "<!doctype html><title>Board</title><p>x"})
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + artifactPublishTool + `","arguments":` + string(a) + `,"_meta":` + meta + `}}`
		// the bridge's own request: magpie's folder, the router's name, Go's agent
		m := readMCP(t, mcpPostTo(h, ArtifactsMCPPath, "127.0.0.1:50000", body,
			"User-Agent", "Go-http-client/1.1", MemoryCwdHeader, magpieDir, MemoryClientHeader, "magpie"))
		if m.Error != nil || len(m.Result.Content) != 1 || m.Result.IsError {
			t.Fatalf("publish: %+v", m)
		}
		art, err := artifact.Get(publishedID(t, m.Result.Content[0].Text))
		if err != nil {
			t.Fatal(err)
		}
		return art
	}

	art := publish(`{"magpie/client":"pi","magpie/roots":[]}`)
	if v := publisher(art); v == nil || v.Agent != "pi" || v.Cwd != "" {
		t.Fatalf("kept as %+v, want Pi with no folder", art.Latest())
	}
	// with its roots, their folder
	withRoots := publish(`{"magpie/client":"pi","magpie/roots":["` + fileURI(proj) + `"]}`)
	if v := publisher(withRoots); v == nil || v.Agent != "pi" || v.Cwd != proj {
		t.Fatalf("kept as %+v, want Pi in %s", withRoots.Latest(), proj)
	}

	transcript := filepath.Join(t.TempDir(), "pi.jsonl")
	if err := os.WriteFile(transcript, []byte(`{"tool":"publish_artifact","id":"`+art.ID+`"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	look, ses, run := sendLook, sendSessions, sendRun
	t.Cleanup(func() { sendLook, sendSessions, sendRun = look, ses, run })
	sendLook = func(ag string) string {
		if ag == "claude" || ag == "pi" {
			return "/fake/" + ag
		}
		return ""
	}
	now := time.Now()
	sendSessions = func() []sessions.Session {
		return []sessions.Session{
			{Agent: "claude", ID: "c1", Cwd: proj, Start: now.Add(-time.Hour), Last: now, Path: transcript},
			{Agent: "pi", ID: "p-other", Cwd: proj, Start: now.Add(-time.Hour), Last: now, Path: filepath.Join(t.TempDir(), "none.jsonl")},
			{Agent: "pi", ID: "p1", Cwd: proj, Start: now.Add(-time.Hour), Last: now, Path: transcript},
		}
	}
	var gotArgs []string
	var gotDir, gotStdin string
	sendRun = func(_ context.Context, d, stdin string, _ []string, name string, args ...string) ([]byte, []byte, error) {
		gotArgs, gotDir, gotStdin = append([]string{name}, args...), d, stdin
		return []byte("Made it bigger."), nil, nil
	}
	if ag := sendAgentFor(art); ag != "pi" {
		t.Fatalf("a comment goes to %q, want pi", ag)
	}
	said, err := sendAgent(context.Background(), art, artifact.Thread{Comments: []artifact.Comment{{Text: "Make it bigger"}}}, "pi")
	if err != nil || said != "Made it bigger." {
		t.Fatalf("send: %q %v", said, err)
	}
	// the prompt on stdin (TestSendPromptGoesOnStdin)
	if a := strings.Join(gotArgs, " "); a != "/fake/pi -p --session p1" || !strings.Contains(gotStdin, "Make it bigger") || filepath.Clean(gotDir) != filepath.Clean(proj) {
		t.Fatalf("ran %q in %s with %q on stdin, want Pi's session p1 in %s, the comment on stdin", a, gotDir, gotStdin, proj)
	}

	// what the router sent before: nothing, and the bridge's folder and
	// name were taken, which name no agent
	before := publish(`{}`)
	if v := before.Latest(); v.Agent != "" || v.Cwd != magpieDir {
		t.Fatalf("with no _meta: %+v", v)
	}
}
