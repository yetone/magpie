package browsermcp

// `magpie mcp hub <agent>` is the MCP router's address for an agent
// (gateway.HubMCPPath<agent>) over stdio: for an agent whose own HTTP
// client can't reach magpie at 127.0.0.1. Codex sends an MCP server's
// requests for 127.0.0.1 through HTTP_PROXY or ALL_PROXY, read from the
// login shell, unless NO_PROXY names that address; a proxy that doesn't
// pass loopback on (Clash in global mode) answers 502 with no body, and
// Codex says "unexpected server response: HTTP 502: , when send
// initialize request" (bxgz233 on X). The library gives such an agent
// this command in place of the URL (library.hubBridged), and the command
// reaches the gateway directly, never through a proxy.
//
// Each message goes on as the agent would have sent it: with the session
// the router gave at initialize (Mcp-Session-Id), which the router keeps
// the agent's notes, log level and questions by; taking an event stream
// back, so a server's progress and its questions for the user reach the
// agent; and, once initialized, holding the router's own event stream
// (GET), whose notifications/tools/list_changed tells the agent to list
// its tools again when the Library changes.
//
// `magpie mcp hub` alone is the router for any other app
// (gateway.HubMCPAll), one that starts its MCP servers as commands and
// takes no http address: every server in the Library.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/mcprelay"
)

// HubUsage is how `magpie mcp hub` is run.
const HubUsage = "usage: magpie mcp hub [agent]\n\nServes magpie's MCP router over stdio, for an app that starts its MCP servers as commands: every server in the Library (as at " + gateway.HubMCPAll + "), or with an agent's id the ones ticked for it (as at " + gateway.HubMCPPath + "<agent>). The router is turned on in Library → MCP."

// RunHub serves stdin and stdout until stdin ends.
func RunHub(args []string) error {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		fmt.Println(HubUsage)
		return nil
	}
	if len(args) == 0 {
		return serveHub(os.Stdin, os.Stdout, gatewayBase(), "")
	}
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("%s", HubUsage)
	}
	return serveHub(os.Stdin, os.Stdout, gatewayBase(), args[0])
}

// hubRetry is how long the event stream waits before it is asked again,
// at first and at most.
var hubRetry = [2]time.Duration{time.Second, 30 * time.Second}

// direct is a transport that never takes a proxy: the gateway is on this
// computer, and a proxy in the environment is what this command is for
// going around.
func direct() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	return t
}

// hubPath is the router's address for the agent id, or for any other app
// when it names none.
func hubPath(id string) string {
	if id == "" {
		return gateway.HubMCPAll
	}
	return gateway.HubMCPPath + url.PathEscape(id)
}

func serveHub(in io.Reader, out io.Writer, base, id string) error {
	ctx, stop := context.WithCancel(context.Background())
	// the router's stream ends with stdin: nothing outlives the command
	var events sync.WaitGroup
	defer events.Wait()
	defer stop()
	// no timeout of the bridge's own: the router ends a call at its
	// server's call timeout, and holds one while the user is asked
	c := &http.Client{Transport: direct()}
	b := &mcprelay.Bridge{Base: base, Path: hubPath(id), Title: "magpie's MCP router", Stream: true,
		Key: agent.ClientKeyAt, Ask: askWith(c), Out: out, Most: 96 << 20, KeepSession: true}
	var once sync.Once
	b.Initialized = func(sid string) {
		once.Do(func() { events.Go(func() { hubEvents(ctx, b, c, sid) }) })
	}
	return mcprelay.Relay(in, b)
}

// hubEvents holds the router's event stream open while ctx lasts, and
// writes each message it says to the agent; it is asked again when it
// ends, after a wait that grows to hubRetry's most. A gateway that
// answers the GET with anything but a stream (one before the stream was
// served) isn't asked again.
func hubEvents(ctx context.Context, b *mcprelay.Bridge, c *http.Client, sid string) {
	wait := hubRetry[0]
	for ctx.Err() == nil {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, b.Base+b.Path, nil)
		if err != nil {
			return
		}
		r.Header.Set("Accept", "text/event-stream")
		r.Header.Set("Authorization", "Bearer "+agent.ClientKeyAt(b.Base))
		r.Header.Set("Mcp-Session-Id", sid)
		resp, err := c.Do(r)
		if err == nil {
			ok := resp.StatusCode == http.StatusOK && strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream")
			if ok {
				wait = hubRetry[0]
				b.ReadSSE(resp.Body)
			}
			resp.Body.Close()
			if !ok && resp.StatusCode < 500 {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, hubRetry[1])
	}
}
