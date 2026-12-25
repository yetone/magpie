package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/update"
)

// readOnlyRefused is every route a read-only key is refused, by the pattern
// it is registered under. A route the router has that is neither here nor
// in readOnlyRoutes fails TestReadOnlyKeyEveryRoute, so a new one is
// classified before it ships: the guard refuses it until then.
var readOnlyRefused = []string{
	// the Library's skills and prompts: a held key is a display, not a client
	"GET /v1/magpie/library", "GET " + SkillsArchivePath, "GET " + SkillsPullPath,
	// a release's file for another magpie's update: a client's, not a
	// display's (update_files.go)
	"GET " + update.UpstreamPath + "{sum}",
	// the models this computer's agents are on: a client's picks to follow
	"GET /v1/magpie/agent-models",
	// an action of Claude Code's checked by a model: spends it
	"POST " + ClaudeCheckPath,
	// an agent's files for another computer: a client's setup, not a display's
	"POST " + AgentConfigPath,
	// another computer's agents, reported: a client's write, not a display's
	"POST " + provider.RemoteAgentReportPath,
	// model lists and their Ollama spellings: what the key could use
	"GET /v1/models", "GET /models", "GET /v1/models/{id...}", "GET /muse-code/models",
	"GET /api/hello", "GET /api/version", "GET /api/tags",
	"POST /api/show", "POST /api/chat", "POST /api/generate",
	// everybody's calls here, for a key that may see them (usage_days.go)
	"GET " + provider.RemoteUsagePath,
	// writes, another key's routes, the whole trace, debugging
	"POST /v1/magpie/usage/requests", "POST " + provider.RemoteRefreshPath,
	// the chat page's models, its chat, files and speech
	"GET " + ChatPagePath + "/models",
	"POST " + ChatPagePath + "/anthropic/v1/messages",
	"POST " + ChatPagePath + "/anthropic/v1/files",
	"DELETE " + ChatPagePath + "/anthropic/v1/files/{id}",
	"POST " + ChatPagePath + "/v1/tools/asr",
	"POST " + ChatPagePath + "/v1/tools/tts",
	// CLIProxyAPI's management routes but its usage reads: its writes
	// (reset-quota, auth-files' own), answered 404 or 405 to anyone
	mgmtPattern,
	// a Codex reset, which can't be undone (#3850)
	"POST " + provider.RemoteCodexResetPath,
	// an update another magpie asks for, or pushes
	"POST " + provider.RemoteUpdatePath, "GET " + update.PushPath, "POST " + update.PushPath,
	"GET /v1/magpie/route", "GET /v1/magpie/plan", "GET /v1/magpie/trace", "GET " + DoctorPath,
	"GET " + ClaudeRunsPath, "GET " + HeapPath, "GET " + CPUPath, "GET " + GoroutinesPath,
	"POST " + RestartPath,
	AdminPath, "POST " + KeysPath, "GET " + KeysPath, "DELETE " + KeysPath + "/{id}", "POST " + OIDCKeysPath,
	"GET /v1/magpie/omarchy", "OPTIONS /v1/magpie/omarchy",
	// a rest lifted, which spends the account's next request (unrestAsked)
	"POST " + UnrestPath,
	// an MCP server reconnected, which ends its calls under way
	"POST " + MCPReconnectPath,
	// a reading's word told by a magpie beside this one, which lets a
	// rest go as a lifted one does (toldAsked)
	"GET " + ToldPath,
	"POST " + ToldPath,
	// models, a WebSocket's upgrade and count_tokens among them
	"POST /v1/chat/completions", "POST /chat/completions",
	"POST /v1/responses", "POST /responses", "GET /v1/responses", "GET /responses",
	"POST /v1/responses/compact", "POST /responses/compact",
	"POST /v1/messages", "POST /messages", "POST /v1/systemone",
	"POST /v1" + AlphaSearchPath, "POST " + AlphaSearchPath, "POST /v1/messages/count_tokens",
	"POST /v1/images/generations", "POST /images/generations", "POST /v1/images/edits", "POST /images/edits",
	"POST /v1/embeddings", "POST /embeddings", "POST /v1/rerank", "POST /rerank",
	"POST /v1/decisions", "POST /decisions",
	"POST /v1/audio/transcriptions", "POST /audio/transcriptions",
	"POST /v1/audio/translations", "POST /audio/translations",
	"POST /v1/audio/speech", "POST /audio/speech",
	"GET /v1/realtime", "GET /realtime", "GET /v1/live",
	"POST /v1/realtime/sd", "POST /realtime/sd",
	"POST /v1/videos", "POST /videos", "GET /v1/videos/{id}", "GET /videos/{id}",
	"GET /v1/videos/{id}/content", "GET /videos/{id}/content",
	"POST " + NativePath + "{provider}/{path...}", "GET " + NativePath + "{provider}/{path...}", "DELETE " + NativePath + "{provider}/{path...}",
	"PUT " + NativePath + "{provider}/{path...}", "PATCH " + NativePath + "{provider}/{path...}",
	// MCP servers, plugins' and Codex's backends, Gemini, everything else
	"POST " + claudeMCPPath + "{token}", "/mcp/{name}", "/mcp/run/{name}",
	// a run on a visitor's comment, by its own secret, never with a key
	"POST " + visitorRunPath + "{run}/v1/messages", visitorRunPath + "{run}/mcp",
	SearchMCPPath, "POST " + FirecrawlSearchPath, FirecrawlPath + "/", VisionMCPPath, ImageMCPPath, ImageMCPFiles + "{name}",
	BrowserMCPPath, MemoryMCPPath, SessionsMCPPath, SettingsMCPPath, MailboxMCPPath, ArtifactsMCPPath, "GET " + ArtifactLibsPath + "{name}", "GET " + ArtifactPagePath + "{ref}", "GET " + ArtifactPagePath + "{ref}/{path...}",
	"POST " + ArtifactPagePath + "{ref}/_api/db", "GET " + ArtifactPagePath + "{ref}/_api/events",
	"POST " + ArtifactPagePath + "{ref}/_api/publish", "POST " + ArtifactPagePath + "{ref}/_api/meta", "POST " + ArtifactPagePath + "{ref}/_api/search", "POST " + ArtifactPagePath + "{ref}/_api/upload", "POST " + ArtifactPagePath + "{ref}/_api/assets", "POST " + ArtifactPagePath + "{ref}/_api/sample", "GET " + ArtifactPagePath + "{ref}/_api/live", "POST " + ArtifactPagePath + "{ref}/_api/files", "POST " + ArtifactPagePath + "{ref}/_api/reads", "GET " + ArtifactPagePath + "{ref}/_api/reads/events", "POST " + ArtifactPagePath + "{ref}/_api/session", "GET " + ArtifactPagePath + "{ref}/_api/session/events", "POST " + ArtifactPagePath + "{ref}/_api/endpoints", "POST " + ArtifactPagePath + "{ref}/_api/server", "GET " + ArtifactPagePath + "{ref}/_api/server/events", "POST " + ArtifactPagePath + "{ref}/_api/call", "GET " + ArtifactPagePath + "{ref}/_api/call/ws", "POST " + ArtifactPagePath + "{ref}/_api/desktop", "GET " + ArtifactPagePath + "{ref}/_api/desktop/events", "POST " + ArtifactPagePath + "{ref}/_api/mcp", "POST " + ArtifactPagePath + "{ref}/_api/dictation", "POST " + ArtifactPagePath + "{ref}/_api/tts", "GET " + ArtifactPagePath + "{ref}/_api/shell", "POST " + ArtifactPagePath + "{ref}/_api/shell", "POST " + ArtifactPagePath + "{ref}/_api/telemetry", "POST " + ArtifactPagePath + "{ref}/_api/comments", "POST " + ArtifactPagePath + "{ref}/_api/comment-image", "GET " + ArtifactPagePath + "{ref}/_api/comment-image/{img}", "GET " + artifactBlobPath + "{id}", "GET " + BrowserExtensionPath, "GET " + BrowserStatusPath, ToolsMCPPath, ToolsMCPOne + "{plugin}",
	HubMCPPath + "{agent}", HubMCPAll, CodexPath + "/", "GET " + CodexCatalogPath,
	"GET /v1beta/models", "POST /v1beta/models/{call...}", "POST " + interactionsPath, "POST " + interactionsQuotaPath, "/",
}

var wildcard = regexp.MustCompile(`\{[a-z]+(\.\.\.)?\}`)

// requestsFor is a request a pattern is routed, one per method it takes.
func requestsFor(pattern string) [][2]string {
	methods, path := []string{"GET", "POST", "PUT", "DELETE"}, pattern
	if m, p, ok := strings.Cut(pattern, " "); ok {
		methods, path = []string{m}, p
	}
	switch {
	case path == "/":
		path = "/no/such/route" // the catch-all
	case strings.HasSuffix(path, "{$}"):
		path = strings.TrimSuffix(path, "{$}") // that path alone
	case strings.HasSuffix(path, "/"):
		path += "x" // a subtree: a path under it
	}
	path = wildcard.ReplaceAllString(path, "x")
	var out [][2]string
	for _, m := range methods {
		out = append(out, [2]string{m, path})
	}
	return out
}

// Steven on Discord: an ESP32 desk display polls magpie's quotas and usage
// on his network every 15s and sends no model request, yet the key it
// keeps in flash had to be one that could spend every account. A
// read-only key is answered the stats alone: every other route the
// router has (every model, count_tokens, a WebSocket's upgrade, every
// MCP server, a plugin's backend and every write) is refused it, from
// this computer and from another, and no upstream is reached. What it
// reads is what a key held to nothing reads, the usage summary and every
// account's quotas, and none of it is a key's secret.
func TestReadOnlyKeyEveryRoute(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	var reached atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":30,"completion_tokens":5}}`)
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "upstream-secret", Chat: up.URL + "/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Desk display", "Laptop")
	if _, err := access.Update("access-key", access.Change{Key: keys[0].ID, ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	display, full := secrets[0], secrets[1]

	mux := New().routes()
	for _, p := range mux.patterns {
		if readOnlyRoutes[p] == slices.Contains(readOnlyRefused, p) {
			t.Errorf("route %q is in neither readOnlyRoutes nor readOnlyRefused, or in both: say whether a read-only key may reach it", p)
		}
	}
	for p := range readOnlyRoutes {
		if !slices.Contains(mux.patterns, p) {
			t.Errorf("readOnlyRoutes names %q, which the router doesn't have", p)
		}
	}

	h := lanGuard(New().Handler())
	do := func(method, path, from, secret string, hdr ...string) (int, string) {
		var body io.Reader
		if method == "POST" || method == "PUT" {
			body = strings.NewReader(chatReq)
		}
		r := httptest.NewRequest(method, path, body)
		r.RemoteAddr = from
		r.Header.Set("Authorization", "Bearer "+secret)
		r.Header.Set("Content-Type", "application/json")
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}

	// the full key makes a request, so there is usage to read
	if c, b := do("POST", "/v1/chat/completions", "192.168.1.9:5000", full); c != 200 {
		t.Fatal("a full key's request:", c, b)
	}
	reached.Store(0)

	for _, from := range []string{"192.168.1.9:5000", "127.0.0.1:5000"} {
		for _, p := range readOnlyRefused {
			for _, mp := range requestsFor(p) {
				c, b := do(mp[0], mp[1], from, display)
				if c != http.StatusForbidden || !strings.Contains(b, ReadOnlyCode) {
					t.Errorf("read-only key from %s: %s %s (%s): %d %.200s", from, mp[0], mp[1], p, c, b)
				}
			}
		}
		// a WebSocket's upgrade, by its header and by a path that isn't clean
		for _, path := range []string{"/v1/responses", "/responses"} {
			c, b := do("GET", path, from, display, "Upgrade", "websocket", "Connection", "Upgrade", "Sec-WebSocket-Version", "13", "Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
			if c != http.StatusForbidden || !strings.Contains(b, ReadOnlyCode) {
				t.Errorf("read-only key from %s: a WebSocket on %s: %d %.200s", from, path, c, b)
			}
		}
		if c, b := do("POST", "/v1//chat/completions", from, display); c == 200 || strings.Contains(b, `"choices"`) {
			t.Errorf("read-only key from %s: an unclean chat path: %d %.200s", from, c, b)
		}
		if n := reached.Load(); n != 0 {
			t.Fatalf("read-only key from %s: the upstream was reached %d times", from, n)
		}

		for p := range readOnlyRoutes {
			for _, mp := range requestsFor(p) {
				c, b := do(mp[0], mp[1], from, display)
				if c == http.StatusForbidden || c == http.StatusUnauthorized {
					t.Errorf("read-only key from %s: %s %s refused: %d %.200s", from, mp[0], mp[1], c, b)
				}
				for _, s := range append(slices.Clone(secrets), "upstream-secret") {
					if strings.Contains(b, s) {
						t.Errorf("read-only key from %s: %s %s tells a secret: %.200s", from, mp[0], mp[1], b)
					}
				}
			}
		}
		// the usage summary, which a held key isn't told, and the quotas
		c, b := do("GET", "/v1/magpie/usage", from, display)
		if c != 200 || !strings.Contains(b, "Laptop") {
			t.Errorf("read-only key from %s: the usage summary: %d %.300s", from, c, b)
		}
		if c, b := do("GET", "/v1/magpie/quotas", from, display); c != 200 || strings.Contains(b, provider.KeyHeldCode) {
			t.Errorf("read-only key from %s: the quotas: %d %.300s", from, c, b)
		}
	}

	// the full key is as it was; made full again, so is the display's
	if c, b := do("POST", "/v1/chat/completions", "192.168.1.9:5000", full); c != 200 {
		t.Error("the full key's request after:", c, b)
	}
	if _, err := access.Update("access-key", access.Change{Key: keys[0].ID}); err != nil {
		t.Fatal(err)
	}
	if c, b := do("POST", "/v1/chat/completions", "192.168.1.9:5000", display); c != 200 {
		t.Error("the display's key given full access:", c, b)
	}
}
