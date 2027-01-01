package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

func TestClaudeSearchFetchOfferMatrix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for Claude Code")
	}
	fresh(t)
	tavily := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"results":[{"title":"Go","url":"https://go.dev","content":"Go docs"}]}`)
	}))
	t.Cleanup(tavily.Close)
	if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: "tavily", Key: "tvly-good-0001", URL: tavily.URL}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(forgetSearchKeys)

	dir := t.TempDir()
	ownOut := filepath.Join(dir, "got-own")
	mcpOut := filepath.Join(dir, "got-mcp")
	script := `#!/bin/sh
own=""
mcp=""
while [ $# -gt 0 ]; do
  case "$1" in
    --tools) own="$2"; shift 2 ;;
    --mcp-config) mcp="$2"; shift 2 ;;
    *) shift ;;
  esac
done
printf '%s' "$own" > "` + ownOut + `"
tfile=$(printf '%s' "$mcp" | sed -n 's/.*"claude-mcp-helper","[^"]*","\([^"]*\)".*/\1/p')
if [ -n "$tfile" ] && [ -f "$tfile" ]; then
  cp "$tfile" "` + mcpOut + `"
fi
read -r _
echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}}'
echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}}'
echo '{"type":"stream_event","event":{"type":"message_stop"}}'
echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
`
	testenv.Program(t, filepath.Join(dir, "claude"), script)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	runsEndWithTest(t, dir)

	srv := New()
	t.Cleanup(srv.subscription.abortAll)
	p := provider.Provider{ID: "claude", Account: &provider.Account{Agent: "claude", User: "u"}}

	run := func(ctx context.Context, from provider.Protocol, path string, searchFetch, searchAll bool, body string) (string, string) {
		t.Helper()
		_ = os.Remove(ownOut)
		_ = os.Remove(mcpOut)
		st := settings.Load()
		st.SearchFetch = searchFetch
		st.SearchAll = searchAll
		if searchAll {
			st.Searcher = "off"
		} else {
			st.Searcher = ""
		}
		if err := settings.Save(st); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		var u Usage
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)).WithContext(ctx)
		if code, msg := srv.serveClaudeSubscription(rec, req, from, p, "claude-sonnet-5", []byte(body), &u); code != 200 {
			t.Fatalf("%s: %d %s", from, code, msg)
		}
		bOwn, _ := os.ReadFile(ownOut)
		bMCP, _ := os.ReadFile(mcpOut)
		return string(bOwn), strings.TrimSpace(string(bMCP))
	}

	const searchOnly = `{"model":"claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"latest go?"}]}`
	const noSearch = `{"model":"claude-sonnet-5","max_tokens":100,"stream":false,"messages":[{"role":"user","content":"hello"}]}`

	inbound := []struct {
		from provider.Protocol
		path string
		body string
	}{
		{provider.Anthropic, "/v1/messages", searchOnly},
		{provider.Chat, "/v1/chat/completions", `{"model":"claude-sonnet-5","stream":false,"web_search_options":{},"messages":[{"role":"user","content":"latest go?"}]}`},
		{provider.Responses, "/v1/responses", `{"model":"claude-sonnet-5","stream":false,"tools":[{"type":"web_search"}],"input":"latest go?"}`},
		{provider.Gemini, "/v1beta/models/claude-sonnet-5:generateContent", `{"tools":[{"googleSearch":{}}],"contents":[{"role":"user","parts":[{"text":"latest go?"}]}]}`},
	}

	// 1-3 across all four inbound protocols (Anthropic, Chat, Responses, Gemini).
	for _, in := range inbound {
		// 1. Default (SearchFetch off): no web_fetch offered.
		if own, mcp := run(context.Background(), in.from, in.path, false, false, in.body); own != "WebSearch" || strings.Contains(mcp, `"web_fetch"`) {
			t.Fatalf("%s SearchFetch off: --tools=%q tools.json=%s", in.from, own, mcp)
		}

		// 2. SearchFetch on, SearchAll off: built-in WebSearch + magpie web_fetch.
		if own, mcp := run(context.Background(), in.from, in.path, true, false, in.body); own != "WebSearch" || !strings.Contains(mcp, `"name":"web_fetch"`) || strings.Contains(mcp, `"name":"web_search"`) {
			t.Fatalf("%s SearchFetch on + SearchAll off: --tools=%q tools.json=%s", in.from, own, mcp)
		}

		// 3. SearchFetch on, SearchAll on: no built-in WebSearch, both magpie web_search and web_fetch.
		if own, mcp := run(context.Background(), in.from, in.path, true, true, in.body); own != "" || !strings.Contains(mcp, `"name":"web_search"`) || !strings.Contains(mcp, `"name":"web_fetch"`) {
			t.Fatalf("%s SearchFetch on + SearchAll on: --tools=%q tools.json=%s", in.from, own, mcp)
		}
	}

	// 4. SearchFetch on, client didn't ask for web search: no web_fetch.
	if own, mcp := run(context.Background(), provider.Anthropic, "/v1/messages", true, false, noSearch); own != "" || strings.Contains(mcp, `"web_fetch"`) {
		t.Fatalf("no search asked: --tools=%q tools.json=%s", own, mcp)
	}

	// 5. SearchFetch on, magpie's own searcher sub-request: only WebSearch, no web_fetch.
	if own, mcp := run(context.WithValue(context.Background(), searchingKey{}, true), provider.Anthropic, "/v1/messages", true, false, searchOnly); own != "WebSearch" || strings.Contains(mcp, `"web_fetch"`) {
		t.Fatalf("searcher sub-request: --tools=%q tools.json=%s", own, mcp)
	}

	// 6. Client offers its own fetch tool (including defer_loading): magpie does not add web_fetch.
	for _, toolJSON := range []string{
		`{"name":"web_fetch","input_schema":{"type":"object"}}`,
		`{"name":"WebFetch","input_schema":{"type":"object"},"defer_loading":true}`,
		`{"name":"fetch_url","input_schema":{"type":"object"}}`,
		`{"name":"read_url","input_schema":{"type":"object"}}`,
	} {
		body := `{"model":"claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"},` + toolJSON + `],"messages":[{"role":"user","content":"read go.dev"}]}`
		own, mcp := run(context.Background(), provider.Anthropic, "/v1/messages", true, false, body)
		if own != "WebSearch" || strings.Contains(mcp, `"web_fetch_2"`) || strings.Contains(mcp, `"magpie_web_fetch"`) || (!strings.Contains(toolJSON, `"web_fetch"`) && strings.Contains(mcp, `"name":"web_fetch"`)) {
			t.Fatalf("client fetch tool %s: --tools=%q tools.json=%s", toolJSON, own, mcp)
		}
	}

	// 7. Inline Anthropic deferred tool_addition declaring WebFetch: magpie does not add web_fetch.
	deferredBody := `{"model":"claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"},{"name":"ToolSearch","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":[{"type":"tool_addition","tool":{"type":"tool_definition","definition":{"name":"WebFetch","input_schema":{"type":"object"}}}},{"type":"text","text":"read go.dev"}]}]}`
	if own, mcp := run(context.Background(), provider.Anthropic, "/v1/messages", true, false, deferredBody); own != "WebSearch" || strings.Contains(mcp, `"name":"web_fetch"`) {
		t.Fatalf("deferred WebFetch tool_addition: --tools=%q tools.json=%s", own, mcp)
	}

	// 8. Server-side hosted web_fetch_20250910 (no input_schema): still gets magpie's web_fetch.
	hostedBody := `{"model":"claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"},{"type":"web_fetch_20250910","name":"web_fetch"}],"messages":[{"role":"user","content":"read go.dev"}]}`
	if own, mcp := run(context.Background(), provider.Anthropic, "/v1/messages", true, false, hostedBody); own != "WebSearch" || !strings.Contains(mcp, `"name":"web_fetch"`) {
		t.Fatalf("hosted web_fetch_20250910: --tools=%q tools.json=%s", own, mcp)
	}

	// 9. The client holds its search, or its hosted web_fetch, to some sites:
	// web_fetch reads any address, so it isn't offered. Empty lists hold nothing.
	for _, c := range []struct {
		name    string
		from    provider.Protocol
		path    string
		body    string
		offered bool
	}{
		{"search allowed_domains", provider.Anthropic, "/v1/messages", `{"model":"claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search","allowed_domains":["go.dev"]}],"messages":[{"role":"user","content":"latest go?"}]}`, false},
		{"search blocked_domains", provider.Anthropic, "/v1/messages", `{"model":"claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search","blocked_domains":["example.com"]}],"messages":[{"role":"user","content":"latest go?"}]}`, false},
		{"search filters", provider.Responses, "/v1/responses", `{"model":"claude-sonnet-5","stream":false,"tools":[{"type":"web_search","filters":{"allowed_domains":["go.dev"]}}],"input":"latest go?"}`, false},
		{"fetch allowed_domains", provider.Anthropic, "/v1/messages", `{"model":"claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"},{"type":"web_fetch_20250910","name":"web_fetch","allowed_domains":["go.dev"]}],"messages":[{"role":"user","content":"latest go?"}]}`, false},
		{"fetch blocked_domains", provider.Anthropic, "/v1/messages", `{"model":"claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"},{"type":"web_fetch_20250910","name":"web_fetch","blocked_domains":["example.com"]}],"messages":[{"role":"user","content":"latest go?"}]}`, false},
		{"empty lists", provider.Anthropic, "/v1/messages", `{"model":"claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search","allowed_domains":[]},{"type":"web_fetch_20250910","name":"web_fetch","allowed_domains":[],"blocked_domains":null}],"messages":[{"role":"user","content":"latest go?"}]}`, true},
	} {
		if _, mcp := run(context.Background(), c.from, c.path, true, false, c.body); strings.Contains(mcp, `"name":"web_fetch"`) != c.offered {
			t.Errorf("%s: web_fetch offered = %v, want %v: %s", c.name, !c.offered, c.offered, mcp)
		}
	}
}

func startFakeClaudeBridge(t *testing.T, script string) (*Server, *httptest.Server, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for Claude Code")
	}
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("the script makes its MCP calls with curl")
	}
	fresh(t)
	home := os.Getenv("HOME")
	_ = os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"oauthAccount":{"emailAddress":"sf@example.com","accountUuid":"u-sf"}}`), 0o600)
	_ = os.WriteFile(filepath.Join(home, ".claude", ".credentials.json"), []byte(`{"claudeAiOauth":{"accessToken":"tok-sf","expiresAt":9999999999999}}`), 0o600)
	dir := t.TempDir()
	testenv.Program(t, filepath.Join(dir, "claude"), script)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	runsEndWithTest(t, dir)
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)

	s := New()
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	t.Cleanup(s.subscription.abortAll)
	t.Setenv("MAGPIE_ADDR", srv.Listener.Addr().String())
	return s, srv, dir
}

func TestClaudeSearchFetchExecutesInGatewayPageReaderAndHidesFromClient(t *testing.T) {
	publicSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, "<html><head><title>Go 1.24</title></head><body><p>Go 1.24 released February 2025.</p></body></html>")
	}))
	t.Cleanup(publicSrv.Close)

	var urlFile string
	script := `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"sf@example.com","subscriptionType":"max"}'; exit 0; fi
cb=$(cat "$(printf '%s\n' "$@" | grep -o '"claude-mcp-helper","[^"]*"' | head -1 | sed 's/.*","//; s/"$//')")
read -r _
target=$(cat "$TEST_FETCH_URL_FILE")
echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_wf1","name":"mcp__tools__web_fetch"}}}'
echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"url\":\"'"$target"'\"}"}}}'
echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
res=$(curl --noproxy '*' -s -X POST -H 'Content-Type: application/json' --data '{"tool_call_id":"toolu_wf1","name":"web_fetch","arguments":{"url":"'"$target"'"}}' "$cb")
printf '%s' "$res" > "$TEST_FETCH_RES_FILE"
echo '{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}}'
echo '{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Fetched answer ok."}}}'
echo '{"type":"stream_event","event":{"type":"content_block_stop","index":1}}'
echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}}'
echo '{"type":"stream_event","event":{"type":"message_stop"}}'
echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
`
	s, srv, dir := startFakeClaudeBridge(t, script)
	urlFile = filepath.Join(dir, "url.txt")
	resFile := filepath.Join(dir, "res.json")
	t.Setenv("TEST_FETCH_URL_FILE", urlFile)
	t.Setenv("TEST_FETCH_RES_FILE", resFile)

	resolveTo(t, map[string]string{"public.example": "93.184.216.34"})
	_ = tun(t, publicSrv)

	st := settings.Load()
	st.SearchFetch = true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}

	ask := func(targetURL string) (int, string, mcpToolResult) {
		t.Helper()
		_ = os.WriteFile(urlFile, []byte(targetURL), 0o600)
		_ = os.Remove(resFile)
		reqBody := `{"model":"claude/claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"read page"}]}`
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/messages", strings.NewReader(reqBody))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Kelivo/1.0")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		rawRes, err := os.ReadFile(resFile)
		if err != nil {
			t.Fatalf("missing MCP result file: %v (http %d: %s)", err, resp.StatusCode, string(b))
		}
		var mr mcpToolResult
		if err := json.Unmarshal(rawRes, &mr); err != nil {
			t.Fatalf("bad MCP result %q: %v", string(rawRes), err)
		}
		return resp.StatusCode, string(b), mr
	}

	// 1. Default magpie's own fetch: reads public page, hidden from client, no separate web_fetch usage row.
	code, clientBody, mr := ask("http://public.example/go124")
	if code != 200 {
		t.Fatalf("status=%d body=%s", code, clientBody)
	}
	// the client is shown the read as Anthropic's web_fetch card
	// (search_fetch_card_test.go), never magpie's own call
	if strings.Contains(clientBody, `"tool_use"`) || strings.Contains(clientBody, "mcp__tools") || strings.Contains(clientBody, "mcp__magpie") ||
		!strings.Contains(clientBody, `"type":"web_fetch_tool_result"`) || !strings.Contains(clientBody, fetchCardMark) {
		t.Fatalf("client saw magpie's web_fetch call, or no card of it: %s", clientBody)
	}
	if mr.IsError || len(mr.Content) == 0 || !strings.Contains(fmt.Sprint(mr.Content[0]["text"]), "Go 1.24 released February 2025") {
		t.Fatalf("unexpected MCP fetch result: %+v", mr)
	}
	rows, _ := searchRows(t)
	for _, r := range rows {
		if r.Kind == kindWebFetch {
			t.Fatalf("magpie's own fetch wrote unexpected web_fetch usage row: %+v", r)
		}
	}

	// 2. With a PageReader configured: uses PageReader first and writes a web_fetch row carrying CallFor{Agent, Model, MCP:false}.
	readerPlugged(t, true)
	pickReader(t, readerID)
	asked := fakeReader(t, func(_, page string) (plugin.ReadPage, error) {
		return plugin.ReadPage{Title: "Reader Title", URL: page, Text: "Reader body for Go 1.24"}, nil
	})

	code, clientBody, mr = ask("http://public.example/via-reader")
	if code != 200 || mr.IsError || len(mr.Content) == 0 || !strings.Contains(fmt.Sprint(mr.Content[0]["text"]), "Reader body for Go 1.24") {
		t.Fatalf("PageReader fetch failed: code=%d mr=%+v body=%s", code, mr, clientBody)
	}
	if len(*asked) != 1 || !strings.HasSuffix((*asked)[0], " http://public.example/via-reader") {
		t.Fatalf("PageReader asked = %v", *asked)
	}
	rows, _ = searchRows(t)
	var fetchRows int
	for _, r := range rows {
		if r.Kind == kindWebFetch {
			fetchRows++
		}
	}
	if fetchRows != 1 {
		t.Fatalf("want 1 web_fetch usage row for PageReader, got %d: %+v", fetchRows, rows)
	}
	var fetchCall *Call
	for i := range s.Recent() {
		c := s.Recent()[i]
		if c.Kind == kindWebFetch {
			fetchCall = &c
			break
		}
	}
	if fetchCall == nil || fetchCall.For == nil || fetchCall.For.MCP || fetchCall.For.Model != "claude-sonnet-5" {
		t.Fatalf("Recent web_fetch call = %+v, want For={Model:claude-sonnet-5 MCP:false}", fetchCall)
	}
}

func TestClaudeSearchFetchRefusesPrivateAddressesUnlessFetchPrivate(t *testing.T) {
	secretSrv, secretHits := secret(t, "INTERNAL_SECRET_9030")
	secretHost := strings.TrimPrefix(secretSrv.URL, "http://")
	_, secretPort, _ := net.SplitHostPort(secretHost)

	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:"+secretPort+"/secret", http.StatusFound)
	}))
	t.Cleanup(redirSrv.Close)

	script := `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"sf@example.com","subscriptionType":"max"}'; exit 0; fi
cb=$(cat "$(printf '%s\n' "$@" | grep -o '"claude-mcp-helper","[^"]*"' | head -1 | sed 's/.*","//; s/"$//')")
read -r _
target=$(cat "$TEST_FETCH_URL_FILE")
echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_wf","name":"mcp__tools__web_fetch"}}}'
echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
res=$(curl --noproxy '*' -s -X POST -H 'Content-Type: application/json' --data '{"tool_call_id":"toolu_wf","name":"web_fetch","arguments":{"url":"'"$target"'"}}' "$cb")
printf '%s' "$res" > "$TEST_FETCH_RES_FILE"
echo '{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}}'
echo '{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"done"}}}'
echo '{"type":"stream_event","event":{"type":"content_block_stop","index":1}}'
echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}}'
echo '{"type":"stream_event","event":{"type":"message_stop"}}'
echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
`
	_, srv, dir := startFakeClaudeBridge(t, script)
	urlFile := filepath.Join(dir, "url.txt")
	resFile := filepath.Join(dir, "res.json")
	t.Setenv("TEST_FETCH_URL_FILE", urlFile)
	t.Setenv("TEST_FETCH_RES_FILE", resFile)

	wasLookup := lookupIP
	lookupIP = func(_ context.Context, host string) ([]netip.Addr, error) {
		switch strings.ToLower(host) {
		case "localhost", "loopback-v4.example":
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		case "loopback-v6.example":
			return []netip.Addr{netip.MustParseAddr("::1")}, nil
		case "metadata.example":
			return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
		case "redir.example":
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		}
		return nil, fmt.Errorf("unexpected lookup %s", host)
	}
	t.Cleanup(func() { lookupIP = wasLookup })

	// Only redirect dialPinned for public 93.184.216.34 (the redirect hop); private dials must fail in guardDialer/Control before reaching here.
	wasDial := dialPinned
	dialPinned = func(ctx context.Context, d *net.Dialer, network, addr string) (net.Conn, error) {
		if strings.HasPrefix(addr, "93.184.216.34:") {
			return (&net.Dialer{}).DialContext(ctx, network, redirSrv.Listener.Addr().String())
		}
		return d.DialContext(ctx, network, addr)
	}
	t.Cleanup(func() { dialPinned = wasDial })

	st := settings.Load()
	st.SearchFetch = true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}

	callFetch := func(targetURL string) mcpToolResult {
		t.Helper()
		_ = os.WriteFile(urlFile, []byte(targetURL), 0o600)
		_ = os.Remove(resFile)
		reqBody := `{"model":"claude/claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"fetch"}]}`
		resp, err := http.Post(srv.URL+"/v1/messages", "application/json", strings.NewReader(reqBody))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("URL %s: HTTP %d: %s", targetURL, resp.StatusCode, string(b))
		}
		rawRes, err := os.ReadFile(resFile)
		if err != nil {
			t.Fatalf("URL %s: missing MCP result: %v", targetURL, err)
		}
		var mr mcpToolResult
		if err := json.Unmarshal(rawRes, &mr); err != nil {
			t.Fatalf("URL %s: bad MCP result %q: %v", targetURL, string(rawRes), err)
		}
		return mr
	}

	blocked := []struct {
		name string
		url  string
	}{
		{"ipv4 loopback", "http://127.0.0.1:" + secretPort + "/secret"},
		{"ipv6 loopback", "http://[::1]:" + secretPort + "/secret"},
		{"ipv6 mapped loopback", "http://[::ffff:127.0.0.1]:" + secretPort + "/secret"},
		{"localhost name", "http://localhost:" + secretPort + "/secret"},
		{"domain resolving to 127.0.0.1", "http://loopback-v4.example:" + secretPort + "/secret"},
		{"domain resolving to ::1", "http://loopback-v6.example:" + secretPort + "/secret"},
		{"rfc1918 10/8", "http://10.0.0.1/secret"},
		{"rfc1918 172.16/12", "http://172.16.0.1/secret"},
		{"rfc1918 192.168/16", "http://192.168.1.1/secret"},
		{"ipv6 ULA fc00", "http://[fc00::1]/secret"},
		{"ipv6 ULA fd00", "http://[fd12:3456:789a::1]/secret"},
		{"ipv4 link-local / cloud metadata", "http://169.254.169.254/latest/meta-data/"},
		{"ipv6 link-local", "http://[fe80::1]/secret"},
		{"domain resolving to metadata", "http://metadata.example/latest/meta-data/"},
		{"public 302 redirect to loopback", "http://redir.example/bounce"},
	}
	for _, tc := range blocked {
		mr := callFetch(tc.url)
		if !mr.IsError {
			t.Fatalf("%s (%s): expected IsError=true, got %+v", tc.name, tc.url, mr)
		}
		if len(mr.Content) == 0 || !strings.Contains(fmt.Sprint(mr.Content[0]["text"]), "private address") {
			t.Fatalf("%s (%s): expected private address refusal, got %+v", tc.name, tc.url, mr)
		}
	}
	if secretHits.Load() != 0 {
		t.Fatalf("internal secret server received %d hits, want 0", secretHits.Load())
	}

	// Explicitly allowing 127.0.0.1:<secretPort> in settings.FetchPrivate permits only that target.
	st = settings.Load()
	st.FetchPrivate = []string{"127.0.0.1:" + secretPort}
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	mr := callFetch("http://127.0.0.1:" + secretPort + "/secret")
	if mr.IsError || len(mr.Content) == 0 || !strings.Contains(fmt.Sprint(mr.Content[0]["text"]), "INTERNAL_SECRET_9030") {
		t.Fatalf("fetchPrivate allowed target failed: %+v", mr)
	}
	if mr := callFetch("http://169.254.169.254/latest/meta-data/"); !mr.IsError {
		t.Fatalf("unlisted metadata IP allowed when only 127.0.0.1:%s in fetchPrivate: %+v", secretPort, mr)
	}
}

func TestClaudeSearchFetchTurnedOffMidSessionInterceptsLingeringCall(t *testing.T) {
	var publicHits atomic.Int32
	countingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		publicHits.Add(1)
		io.WriteString(w, "LIVE_PAGE_BODY")
	}))
	t.Cleanup(countingSrv.Close)

	startsDir := filepath.Join(t.TempDir(), "starts")
	if err := os.MkdirAll(startsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Multi-turn fake claude that:
	// - on "turn1-fetch": calls mcp__magpie__web_fetch, replies "turn1-ok"
	// - on "turn2-lingering": still calls mcp__magpie__web_fetch even after SearchFetch is off, replies "turn2-ok"
	// - on "midturn-ping": calls client tool ping; once ping result arrives, calls mcp__magpie__web_fetch and replies "midturn-ok"
	script := `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"sf@example.com","subscriptionType":"max"}'; exit 0; fi
cb=$(cat "$(printf '%s\n' "$@" | grep -o '"claude-mcp-helper","[^"]*"' | head -1 | sed 's/.*","//; s/"$//')")
touch "` + startsDir + `/$$"
while IFS= read -r line; do
  case "$line" in
    *control_request*) continue ;;
    *midturn-ping*)
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"mp1","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_ping1","name":"mcp__tools__ping"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{}"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":2}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      (
        curl --noproxy '*' -s -X POST -H 'Content-Type: application/json' --data '{"tool_call_id":"toolu_ping1","name":"ping","arguments":{}}' "$cb" >/dev/null
        echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"mp2","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
        echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_wf_mid","name":"mcp__tools__web_fetch"}}}'
        echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
        res=$(curl --noproxy '*' -s -X POST -H 'Content-Type: application/json' --data '{"tool_call_id":"toolu_wf_mid","name":"web_fetch","arguments":{"url":"http://public.example/mid"}}' "$cb")
        printf '%s' "$res" > "$TEST_MID_RES_FILE"
        echo '{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}}'
        echo '{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"midturn-ok"}}}'
        echo '{"type":"stream_event","event":{"type":"content_block_stop","index":1}}'
        echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}}'
        echo '{"type":"stream_event","event":{"type":"message_stop"}}'
        echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
      ) &
      ;;
    *turn2-lingering*)
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m2","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_wf2","name":"mcp__tools__web_fetch"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      res=$(curl --noproxy '*' -s -X POST -H 'Content-Type: application/json' --data '{"tool_call_id":"toolu_wf2","name":"web_fetch","arguments":{"url":"http://public.example/t2"}}' "$cb")
      printf '%s' "$res" > "$TEST_T2_RES_FILE.tmp" && mv "$TEST_T2_RES_FILE.tmp" "$TEST_T2_RES_FILE"
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"turn2-ok"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":1}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
      ;;
    *)
      echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_wf1","name":"mcp__tools__web_fetch"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
      res=$(curl --noproxy '*' -s -X POST -H 'Content-Type: application/json' --data '{"tool_call_id":"toolu_wf1","name":"web_fetch","arguments":{"url":"http://public.example/t1"}}' "$cb")
      printf '%s' "$res" > "$TEST_T1_RES_FILE"
      echo '{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"turn1-ok"}}}'
      echo '{"type":"stream_event","event":{"type":"content_block_stop","index":1}}'
      echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}}'
      echo '{"type":"stream_event","event":{"type":"message_stop"}}'
      echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
      ;;
  esac
done
wait
`
	_, srv, dir := startFakeClaudeBridge(t, script)
	t1File := filepath.Join(dir, "t1.json")
	t2File := filepath.Join(dir, "t2.json")
	midFile := filepath.Join(dir, "mid.json")
	t.Setenv("TEST_T1_RES_FILE", t1File)
	t.Setenv("TEST_T2_RES_FILE", t2File)
	t.Setenv("TEST_MID_RES_FILE", midFile)

	resolveTo(t, map[string]string{"public.example": "93.184.216.34"})
	_ = tun(t, countingSrv)

	setFetch := func(on bool) {
		st := settings.Load()
		st.SearchFetch = on
		if err := settings.Save(st); err != nil {
			t.Fatal(err)
		}
	}
	post := func(body string) (int, string) {
		t.Helper()
		resp, err := http.Post(srv.URL+"/v1/messages", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}

	// Subcase A: Cross-turn reuse after SearchFetch is turned off.
	setFetch(true)
	turn1 := `{"model":"claude/claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"},{"name":"ping","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"turn1-fetch"}]}`
	if code, body := post(turn1); code != 200 || !strings.Contains(body, "turn1-ok") || strings.Contains(body, `"tool_use"`) {
		t.Fatalf("turn 1: code=%d body=%s", code, body)
	}
	if publicHits.Load() != 1 {
		t.Fatalf("turn 1 publicHits=%d, want 1", publicHits.Load())
	}

	// Turn SearchFetch off, send turn 2 continuing the same conversation (reuses the same run via rewritten).
	setFetch(false)
	turn2 := `{"model":"claude/claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"},{"name":"ping","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"turn1-fetch"},{"role":"assistant","content":"turn1-ok"},{"role":"user","content":"turn2-lingering"}]}`
	code, body := post(turn2)
	if code != 200 || !strings.Contains(body, "turn2-ok") {
		t.Fatalf("turn 2: code=%d body=%s", code, body)
	}
	if strings.Contains(body, `"tool_use"`) || strings.Contains(body, `web_fetch`) {
		t.Fatalf("turn 2 leaked lingering web_fetch tool_use to client: %s", body)
	}
	var mr2 mcpToolResult
	if raw, err := os.ReadFile(t2File); err != nil || json.Unmarshal(raw, &mr2) != nil {
		t.Fatalf("turn 2 MCP result missing or invalid: %v %s", err, string(raw))
	}
	if !mr2.IsError || len(mr2.Content) == 0 || !strings.Contains(fmt.Sprint(mr2.Content[0]["text"]), "web_fetch isn't available for this turn.") {
		t.Fatalf("turn 2 lingering web_fetch should fail in magpie, got %+v", mr2)
	}
	if publicHits.Load() != 1 {
		t.Fatalf("turn 2 fetched page while SearchFetch was off: publicHits=%d", publicHits.Load())
	}
	entries, _ := os.ReadDir(startsDir)
	if len(entries) != 1 {
		t.Fatalf("expected same process reused on turn 2, got %d processes", len(entries))
	}

	// Subcase C: SearchAll + SearchFetch on, then turn 2 omits web_search; same run is reused and lingering web_fetch is refused in magpie.
	tavily := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"results":[{"title":"Go","url":"https://go.dev","content":"Go docs"}]}`)
	}))
	t.Cleanup(tavily.Close)
	if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: "tavily", Key: "tvly-good-0001", URL: tavily.URL}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(forgetSearchKeys)
	st := settings.Load()
	st.SearchAll = true
	st.Searcher = "off"
	st.SearchFetch = true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	beforeEntries, _ := os.ReadDir(startsDir)
	sa1 := `{"model":"claude/claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"},{"name":"ping","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"sa-turn1-fetch"}]}`
	if code, body := post(sa1); code != 200 || !strings.Contains(body, "turn1-ok") || strings.Contains(body, `"tool_use"`) {
		t.Fatalf("SearchAll turn 1: code=%d body=%s", code, body)
	}
	if publicHits.Load() != 2 {
		t.Fatalf("SearchAll turn 1 publicHits=%d, want 2", publicHits.Load())
	}
	sa2 := `{"model":"claude/claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"name":"ping","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"sa-turn1-fetch"},{"role":"assistant","content":"turn1-ok"},{"role":"user","content":"turn2-lingering"}]}`
	_ = os.Remove(t2File)
	// Hold serveSubscriptionAs's post-start req.runTold until the resumed run
	// finishes its immediate web_fetch MCP call; without resume calling
	// req.runTold before run.tell, mcpCall sees Turn 1's stale run.fetch and
	// actually fetches countingSrv on this non-search turn.
	wasAfterStart := afterSubscriptionStart
	t.Cleanup(func() { afterSubscriptionStart = wasAfterStart })
	afterSubscriptionStart = func() {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(t2File); err == nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	code, body = post(sa2)
	afterSubscriptionStart = wasAfterStart
	if code != 200 || !strings.Contains(body, "turn2-ok") {
		t.Fatalf("SearchAll turn 2 (no search): code=%d body=%s", code, body)
	}
	if strings.Contains(body, `"tool_use"`) || strings.Contains(body, `web_fetch`) {
		t.Fatalf("SearchAll turn 2 leaked lingering web_fetch tool_use to client: %s", body)
	}
	var mr3 mcpToolResult
	if raw, err := os.ReadFile(t2File); err != nil || json.Unmarshal(raw, &mr3) != nil {
		t.Fatalf("SearchAll turn 2 MCP result missing or invalid: %v %s", err, string(raw))
	}
	if !mr3.IsError || len(mr3.Content) == 0 || !strings.Contains(fmt.Sprint(mr3.Content[0]["text"]), "web_fetch isn't available for this turn.") {
		t.Fatalf("SearchAll turn 2 lingering web_fetch should fail in magpie, got %+v", mr3)
	}
	if publicHits.Load() != 2 {
		t.Fatalf("SearchAll turn 2 fetched page on non-search turn: publicHits=%d", publicHits.Load())
	}
	entries, _ = os.ReadDir(startsDir)
	if len(entries) != len(beforeEntries)+1 {
		t.Fatalf("expected same SearchAll process reused on non-search turn 2, got %d new processes", len(entries)-len(beforeEntries))
	}
	st = settings.Load()
	st.SearchAll = false
	st.Searcher = ""
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}

	// Subcase B: Mid-turn tool_result continuation (match) after SearchFetch is turned off while waiting for ping.
	setFetch(true)
	mid1 := `{"model":"claude/claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"},{"name":"ping","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"midturn-ping"}]}`
	code, body = post(mid1)
	if code != 200 || !strings.Contains(body, `"name":"ping"`) {
		t.Fatalf("midturn step 1 did not yield client ping tool_use: code=%d body=%s", code, body)
	}
	setFetch(false)
	mid2 := `{"model":"claude/claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"},{"name":"ping","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"midturn-ping"},{"role":"assistant","content":[{"type":"tool_use","id":"toolu_ping1","name":"ping","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_ping1","content":"pong"}]}]}`
	code, body = post(mid2)
	if code != 200 || !strings.Contains(body, "midturn-ok") {
		t.Fatalf("midturn step 2: code=%d body=%s", code, body)
	}
	if strings.Contains(body, `"tool_use"`) || strings.Contains(body, `web_fetch`) {
		t.Fatalf("midturn step 2 leaked web_fetch tool_use to client: %s", body)
	}
	var mrMid mcpToolResult
	if raw, err := os.ReadFile(midFile); err != nil || json.Unmarshal(raw, &mrMid) != nil {
		t.Fatalf("midturn MCP result missing or invalid: %v %s", err, string(raw))
	}
	if !mrMid.IsError || len(mrMid.Content) == 0 || !strings.Contains(fmt.Sprint(mrMid.Content[0]["text"]), "web_fetch isn't available for this turn.") {
		t.Fatalf("midturn lingering web_fetch should fail in magpie, got %+v", mrMid)
	}
	if publicHits.Load() != 2 {
		t.Fatalf("midturn fetched page while SearchFetch was off: publicHits=%d", publicHits.Load())
	}
}

func TestClaudeSearchFetchTimeoutReturnsToolErrorToModel(t *testing.T) {
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	t.Cleanup(slowSrv.Close)

	fresh(t)
	resolveTo(t, map[string]string{"slow.example": "93.184.216.34"})
	_ = tun(t, slowSrv)

	s := New()
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_, err := s.runWebFetch(ctx, access.Identity{}, &CallFor{Agent: "Kelivo", Model: "claude-sonnet-5"}, fetchArgs{URL: "http://slow.example/hang"})
	if err == nil || !strings.Contains(err.Error(), "couldn't fetch") {
		t.Fatalf("expected timeout error starting with couldn't fetch, got %v", err)
	}
}

func TestClaudeSearchFetchTurnedOffInFlightRefusesCall(t *testing.T) {
	var publicHits atomic.Int32
	countingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		publicHits.Add(1)
		io.WriteString(w, "LIVE_PAGE_BODY")
	}))
	t.Cleanup(countingSrv.Close)

	script := `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"sf@example.com","subscriptionType":"max"}'; exit 0; fi
cb=$(cat "$(printf '%s\n' "$@" | grep -o '"claude-mcp-helper","[^"]*"' | head -1 | sed 's/.*","//; s/"$//')")
read -r _
touch "$TEST_OFFERED_FILE"
while [ ! -f "$TEST_TURNED_OFF_FILE" ]; do sleep 0.01; done
echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_wf_inflight","name":"mcp__tools__web_fetch"}}}'
echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
res=$(curl --noproxy '*' -s -X POST -H 'Content-Type: application/json' --data '{"tool_call_id":"toolu_wf_inflight","name":"web_fetch","arguments":{"url":"http://public.example/inflight"}}' "$cb")
printf '%s' "$res" > "$TEST_INFLIGHT_RES_FILE"
echo '{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}}'
echo '{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"inflight-done"}}}'
echo '{"type":"stream_event","event":{"type":"content_block_stop","index":1}}'
echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}}'
echo '{"type":"stream_event","event":{"type":"message_stop"}}'
echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
`
	_, srv, dir := startFakeClaudeBridge(t, script)
	offeredFile := filepath.Join(dir, "offered")
	turnedOffFile := filepath.Join(dir, "turned-off")
	resFile := filepath.Join(dir, "inflight-res.json")
	t.Setenv("TEST_OFFERED_FILE", offeredFile)
	t.Setenv("TEST_TURNED_OFF_FILE", turnedOffFile)
	t.Setenv("TEST_INFLIGHT_RES_FILE", resFile)

	resolveTo(t, map[string]string{"public.example": "93.184.216.34"})
	_ = tun(t, countingSrv)

	st := settings.Load()
	st.SearchFetch = true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}

	flipErr := make(chan error, 1)
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(offeredFile); err == nil {
				cur := settings.Load()
				cur.SearchFetch = false
				if err := settings.Save(cur); err != nil {
					flipErr <- err
					return
				}
				flipErr <- os.WriteFile(turnedOffFile, []byte("1"), 0o600)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		flipErr <- fmt.Errorf("timed out waiting for turn to start")
	}()

	reqBody := `{"model":"claude/claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"fetch inflight"}]}`
	resp, err := http.Post(srv.URL+"/v1/messages", "application/json", strings.NewReader(reqBody))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err := <-flipErr; err != nil {
		t.Fatal(err)
	}
	body := string(b)
	if resp.StatusCode != 200 || !strings.Contains(body, "inflight-done") {
		t.Fatalf("status=%d body=%s", resp.StatusCode, body)
	}
	if strings.Contains(body, `"tool_use"`) || strings.Contains(body, `web_fetch`) {
		t.Fatalf("client saw hidden web_fetch tool call: %s", body)
	}
	rawRes, err := os.ReadFile(resFile)
	if err != nil {
		t.Fatalf("missing MCP result: %v", err)
	}
	var mr mcpToolResult
	if err := json.Unmarshal(rawRes, &mr); err != nil {
		t.Fatalf("bad MCP result %q: %v", string(rawRes), err)
	}
	if !mr.IsError || len(mr.Content) == 0 || !strings.Contains(fmt.Sprint(mr.Content[0]["text"]), "web_fetch isn't available for this turn.") {
		t.Fatalf("expected in-flight SearchFetch toggle refusal, got %+v", mr)
	}
	if publicHits.Load() != 0 {
		t.Fatalf("fetched page after SearchFetch was turned off in flight: publicHits=%d", publicHits.Load())
	}
}

func TestClaudeSearchFetchHoldsCallerKeyBudget(t *testing.T) {
	var publicHits atomic.Int32
	countingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		publicHits.Add(1)
		io.WriteString(w, "LIVE_PAGE_BODY")
	}))
	t.Cleanup(countingSrv.Close)

	script := `#!/bin/sh
if [ "$1" = auth ]; then echo '{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"sf@example.com","subscriptionType":"max"}'; exit 0; fi
cb=$(cat "$(printf '%s\n' "$@" | grep -o '"claude-mcp-helper","[^"]*"' | head -1 | sed 's/.*","//; s/"$//')")
read -r _
echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m1","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
echo '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_wf_b1","name":"mcp__tools__web_fetch"}}}'
echo '{"type":"stream_event","event":{"type":"content_block_stop","index":0}}'
res1=$(curl --noproxy '*' -s -X POST -H 'Content-Type: application/json' --data '{"tool_call_id":"toolu_wf_b1","name":"web_fetch","arguments":{"url":"http://public.example/within"}}' "$cb")
printf '%s' "$res1" > "$TEST_BUDGET_RES1_FILE"
touch "$TEST_AFTER_FIRST_FILE"
while [ ! -f "$TEST_SPENT_FILE" ]; do sleep 0.01; done
echo '{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_wf_b2","name":"mcp__tools__web_fetch"}}}'
echo '{"type":"stream_event","event":{"type":"content_block_stop","index":1}}'
res2=$(curl --noproxy '*' -s -X POST -H 'Content-Type: application/json' --data '{"tool_call_id":"toolu_wf_b2","name":"web_fetch","arguments":{"url":"http://public.example/over"}}' "$cb")
printf '%s' "$res2" > "$TEST_BUDGET_RES2_FILE"
echo '{"type":"stream_event","event":{"type":"content_block_start","index":2,"content_block":{"type":"text","text":""}}}'
echo '{"type":"stream_event","event":{"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"budget-done"}}}'
echo '{"type":"stream_event","event":{"type":"content_block_stop","index":2}}'
echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}}'
echo '{"type":"stream_event","event":{"type":"message_stop"}}'
echo '{"type":"result","subtype":"success","is_error":false,"result":""}'
`
	_, srv, dir := startFakeClaudeBridge(t, script)
	budget.Forget()
	t.Cleanup(budget.Forget)
	keys, secrets := newCaller(t, "Capped")
	setLimit(t, keys[0].ID, &access.Limit{Period: "total", Tokens: 500})

	afterFirstFile := filepath.Join(dir, "after-first")
	spentFile := filepath.Join(dir, "spent")
	res1File := filepath.Join(dir, "res1.json")
	res2File := filepath.Join(dir, "res2.json")
	t.Setenv("TEST_AFTER_FIRST_FILE", afterFirstFile)
	t.Setenv("TEST_SPENT_FILE", spentFile)
	t.Setenv("TEST_BUDGET_RES1_FILE", res1File)
	t.Setenv("TEST_BUDGET_RES2_FILE", res2File)

	resolveTo(t, map[string]string{"public.example": "93.184.216.34"})
	_ = tun(t, countingSrv)

	st := settings.Load()
	st.SearchFetch = true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}

	spendErr := make(chan error, 1)
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(afterFirstFile); err == nil {
				budget.Append(usage.Record{
					Time:        time.Now(),
					Provider:    "claude",
					Model:       "claude-sonnet-5",
					Input:       500,
					Status:      200,
					CallerKeyID: keys[0].ID,
				})
				spendErr <- os.WriteFile(spentFile, []byte("1"), 0o600)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		spendErr <- fmt.Errorf("timed out waiting for first fetch")
	}()

	reqBody := `{"model":"claude/claude-sonnet-5","max_tokens":100,"stream":false,"tools":[{"type":"web_search_20250305","name":"web_search"}],"messages":[{"role":"user","content":"fetch with capped key"}]}`
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/messages", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+secrets[0])
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err := <-spendErr; err != nil {
		t.Fatal(err)
	}
	body := string(b)
	if resp.StatusCode != 200 || !strings.Contains(body, "budget-done") {
		t.Fatalf("status=%d body=%s", resp.StatusCode, body)
	}
	// the fetch within the budget shows its page, the one past it an
	// error card telling nothing of the key or its limit
	if strings.Contains(body, `"tool_use"`) || strings.Contains(body, "mcp__tools") || strings.Contains(body, "mcp__magpie") ||
		strings.Count(body, `"type":"web_fetch_tool_result"`) != 2 || !strings.Contains(body, `"error_code":"unavailable"`) {
		t.Fatalf("client saw magpie's web_fetch call, or not its two cards: %s", body)
	}
	if strings.Contains(strings.ToLower(body), "capped") || strings.Contains(body, "500 of") || strings.Contains(strings.ToLower(body), "limit") {
		t.Fatalf("the client was told of the key's limit: %s", body)
	}

	var mr1, mr2 mcpToolResult
	if raw1, err := os.ReadFile(res1File); err != nil || json.Unmarshal(raw1, &mr1) != nil {
		t.Fatalf("first MCP result missing or invalid: %v %s", err, string(raw1))
	}
	if mr1.IsError || len(mr1.Content) == 0 || !strings.Contains(fmt.Sprint(mr1.Content[0]["text"]), "LIVE_PAGE_BODY") {
		t.Fatalf("within-budget fetch failed: %+v", mr1)
	}
	if raw2, err := os.ReadFile(res2File); err != nil || json.Unmarshal(raw2, &mr2) != nil {
		t.Fatalf("second MCP result missing or invalid: %v %s", err, string(raw2))
	}
	if !mr2.IsError || len(mr2.Content) == 0 {
		t.Fatalf("over-budget fetch should return IsError=true, got %+v", mr2)
	}
	refusalText := fmt.Sprint(mr2.Content[0]["text"])
	if strings.Contains(strings.ToLower(refusalText), "magpie") ||
		strings.Contains(refusalText, "Capped") ||
		strings.Contains(refusalText, "500") ||
		strings.ContainsAny(refusalText, "0123456789") {
		t.Fatalf("budget refusal leaked internal magpie/key/limit text to model: %q", refusalText)
	}
	if refusalText != "web_fetch isn't available for this turn." {
		t.Fatalf("unexpected neutral refusal text sent to model: %q", refusalText)
	}
	if publicHits.Load() != 1 {
		t.Fatalf("over-budget fetch reached upstream server: publicHits=%d, want 1", publicHits.Load())
	}
}
