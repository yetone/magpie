package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

func TestRemoteMessagesGatherNativeBlocks(t *testing.T) {
	const message = `{"id":"msg_a","type":"message","role":"assistant","model":"m","content":[{"type":"thinking","thinking":"why","signature":"sealed"},{"type":"text","text":"here","citations":[{"type":"web_search_result_location","url":"https://example.test"}]},{"type":"redacted_thinking","data":"opaque"},{"type":"server_tool_use","id":"srvtoolu_a","name":"web_search","input":{"query":"a"}},{"type":"web_search_tool_result","tool_use_id":"srvtoolu_a","content":[]},{"type":"tool_use","id":"toolu_a","name":"read","input":{"path":"a"}}],"stop_reason":"tool_use","stop_sequence":null,"stop_details":null,"safeguard_results":[],"usage":{"cache_read_input_tokens":41,"input_tokens":5,"output_tokens":12}}`
	var stream strings.Builder
	for _, e := range anthropicWholeEvents([]byte(message)) {
		b, err := json.Marshal(e.data)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&stream, "event: %s\ndata: %s\n\n", e.name, b)
	}
	got, status, err := gatherMessages(strings.NewReader(stream.String()))
	var want, actual any
	if err != nil || status != 200 || json.Unmarshal(got, &actual) != nil || json.Unmarshal([]byte(message), &want) != nil {
		t.Fatalf("%d %s: %v", status, got, err)
	}
	if !reflect.DeepEqual(want, actual) {
		t.Fatalf("gathered %s", got)
	}
}

func TestRemoteMessagesGatherCut(t *testing.T) {
	const start = "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_a\"}}\n\n"
	const tool = "data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"toolu_a\",\"input\":{}}}\n\n"
	for _, tail := range []string{"", "data: {\"type\":\"message_stop\"}\n\n", "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\"}}\n\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n"} {
		if msg, code, err := gatherMessages(strings.NewReader(start + tool + tail)); code != 502 || err == nil || msg != nil {
			t.Fatalf("cut yielded %d %s: %v", code, msg, err)
		}
	}
	failure := `{"type":"error","error":{"status":429,"type":"rate_limit_error","message":"busy"}}`
	if msg, status, err := gatherMessages(strings.NewReader(start + tool + "data: " + failure + "\n\n")); status != 429 || err != nil || string(msg) != failure {
		t.Fatalf("%d %s %v", status, msg, err)
	}
}

// A proxy in front of a remote magpie (a Cloudflare Tunnel) answers 524
// when no response headers come within its read timeout. The vendor says
// nothing until the proxy has read a heartbeat from the remote gateway,
// and a reply asked whole has none to send, so before gatherMessages the
// proxy timed out; the local client now gets one JSON Message. The vendor
// answers either way, as a real one does, so the old code fails on the
// timeout alone.
func TestRemoteMessagesWholeAcrossQuietProxy(t *testing.T) {
	fresh(t)
	quietFast(t)
	heard := make(chan struct{})
	var once sync.Once
	const message = `{"id":"msg_quiet","type":"message","role":"assistant","model":"m1","content":[{"type":"text","text":"hello"}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":5,"output_tokens":2}}`
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		select {
		case <-heard:
		case <-r.Context().Done():
			return
		case <-time.After(5 * time.Second):
		}
		if !streamOf(body) {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, message)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range anthropicWholeEvents([]byte(message)) {
			b, _ := json.Marshal(e.data)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.name, b)
		}
	}))
	t.Cleanup(vendor.Close)
	if err := provider.Save(provider.Provider{ID: "fixture", Key: "k", Models: []string{"m1"}, Anthropic: vendor.URL}); err != nil {
		t.Fatal(err)
	}
	remote := httptest.NewServer(New().Handler())
	t.Cleanup(remote.Close)
	addr, _ := url.Parse(remote.URL)
	proxy := httputil.NewSingleHostReverseProxy(addr)
	// the tunnel's read timeout: far under the vendor's 5s of silence,
	// far over quietFast's 40ms to the first heartbeat
	tunnel := &http.Transport{ResponseHeaderTimeout: time.Second}
	t.Cleanup(tunnel.CloseIdleConnections)
	proxy.Transport = tunnel
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		http.Error(w, "error code: 524", 524)
	}
	proxy.ModifyResponse = func(res *http.Response) error {
		if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
			return nil
		}
		br := bufio.NewReader(res.Body)
		line, err := br.ReadString('\n')
		if err != nil {
			return err
		}
		if strings.HasPrefix(line, ":") {
			once.Do(func() { close(heard) })
		}
		res.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(strings.NewReader(line), br), res.Body}
		return nil
	}
	edge := httptest.NewServer(proxy)
	t.Cleanup(edge.Close)
	if err := provider.Save(provider.Provider{ID: "office", Preset: provider.RemoteMagpiePreset, Chat: edge.URL, Key: "remote-key"}); err != nil {
		t.Fatal(err)
	}
	office, _ := provider.Find("office")
	if _, err := office.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"office/fixture/m1","stream":false,"max_tokens":20,"messages":[{"role":"user","content":"hi"}]}`))
	req.RemoteAddr = "127.0.0.1:51000"
	req.Header.Set("User-Agent", "claude-cli/2.1.333")
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") || !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("non-streaming client received %d %s %s", rec.Code, rec.Header(), rec.Body)
	}
	b := rec.Body.Bytes()
	if topGet(b, "content.0.text").String() != "hello" || topGet(b, "stop_reason").String() != "end_turn" || topGet(b, "usage.output_tokens").Int() != 2 || topGet(b, "usage.input_tokens").Int() != 5 {
		t.Fatalf("gathered reply %s", b)
	}
}

// A real Messages stream (DeepSeek's Anthropic API, saved in testdata)
// says its thinking in many fragments, with pings between them: gathered,
// they are its one thinking block, its text and its usage.
func TestRemoteMessagesGatherRealStream(t *testing.T) {
	b, err := os.ReadFile("testdata/reasoning-uncounted-deepseek-anthropic.sse")
	if err != nil {
		t.Fatal(err)
	}
	var thinking, text strings.Builder
	var lastUsage string
	readSSE(bytes.NewReader(b), func(_, data string) error {
		d := []byte(data)
		switch topGet(d, "delta.type").String() {
		case "thinking_delta":
			thinking.WriteString(topGet(d, "delta.thinking").String())
		case "text_delta":
			text.WriteString(topGet(d, "delta.text").String())
		}
		if topGet(d, "type").String() == "message_delta" {
			lastUsage = topGet(d, "usage.output_tokens").Raw
		}
		return nil
	})
	got, status, err := gatherMessages(bytes.NewReader(b))
	if err != nil || status != 200 {
		t.Fatalf("%d %s: %v", status, got, err)
	}
	blocks := topGet(got, "content").Array()
	if len(blocks) != 2 || blocks[0].Get("type").String() != "thinking" || blocks[0].Get("thinking").String() != thinking.String() || thinking.Len() < 10 ||
		blocks[1].Get("type").String() != "text" || blocks[1].Get("text").String() != text.String() || text.Len() == 0 {
		t.Fatalf("gathered %s", got)
	}
	if lastUsage == "" || topGet(got, "usage.output_tokens").Raw != lastUsage || topGet(got, "usage.input_tokens").Int() != 96 || topGet(got, "stop_reason").String() == "" {
		t.Fatalf("usage or stop of %s", got)
	}
}

// A tool call's input comes in fragments that are no JSON alone, and is
// the call's input once its block stops; a delta of a kind not known here
// is an error, never left out.
func TestRemoteMessagesGatherFragments(t *testing.T) {
	stream := sse(
		`data: {"type":"message_start","message":{"id":"msg_f","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":9,"output_tokens":1}}}`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_f","name":"Bash","input":{}}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":""}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"comm"}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"and\": \"ls -"}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"la\"}"}}`,
		`data: {"type":"content_block_stop","index":0}`,
		`data: {"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":21}}`,
		`data: {"type":"message_stop"}`,
	)
	got, status, err := gatherMessages(strings.NewReader(stream))
	if err != nil || status != 200 || topGet(got, "content.0.input.command").String() != "ls -la" || topGet(got, "stop_reason").String() != "tool_use" ||
		topGet(got, "usage.output_tokens").Int() != 21 || topGet(got, "usage.input_tokens").Int() != 9 {
		t.Fatalf("%d %s: %v", status, got, err)
	}
	unknown := strings.Replace(stream, `{"type":"input_json_delta","partial_json":""}`, `{"type":"future_delta","value":"x"}`, 1)
	if got, status, err := gatherMessages(strings.NewReader(unknown)); err == nil || status != 502 || got != nil || !strings.Contains(err.Error(), "future_delta") {
		t.Fatalf("unknown delta gave %d %s: %v", status, got, err)
	}
}

// A remote whose stream fails after its 200 (overloaded, past the
// keepalive that sent the 200) gives a client that asked for one body the
// status and error a reply asked whole would have had: not a 200, and not
// a 502 for every error alike.
func TestRemoteMessagesWholeErrorInStream(t *testing.T) {
	fresh(t)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, sse(
			`: keepalive`,
			`data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
		))
	}))
	t.Cleanup(remote.Close)
	if err := provider.Save(provider.Provider{ID: "office", Preset: provider.RemoteMagpiePreset, Key: "k", Chat: remote.URL, Anthropic: remote.URL, Models: []string{"m1"}, PassErrors: true}); err != nil {
		t.Fatal(err)
	}
	local := httptest.NewServer(New().Handler())
	t.Cleanup(local.Close)
	res, err := local.Client().Post(local.URL+"/v1/messages", "application/json", strings.NewReader(`{"model":"office/m1","stream":false,"max_tokens":20,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 529 || !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") || topGet(b, "type").String() != "error" || topGet(b, "error.type").String() != "overloaded_error" {
		t.Fatalf("got %d %s %s", res.StatusCode, res.Header, b)
	}
}

// Only the hop to a remote magpie is asked streamed: a client that asked
// for one body still asks any other provider for one, and a client that
// streams is relayed its stream.
func TestRemoteMessagesWholeOnlyToRemote(t *testing.T) {
	fresh(t)
	var asked []bool
	var mu sync.Mutex
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, streamOf(body))
		mu.Unlock()
		const message = `{"id":"msg_v","type":"message","role":"assistant","model":"m1","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}`
		if !streamOf(body) {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, message)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range anthropicWholeEvents([]byte(message)) {
			b, _ := json.Marshal(e.data)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.name, b)
		}
	}))
	t.Cleanup(vendor.Close)
	if err := provider.Save(provider.Provider{ID: "plain", Key: "k", Models: []string{"m1"}, Anthropic: vendor.URL}); err != nil {
		t.Fatal(err)
	}
	local := httptest.NewServer(New().Handler())
	t.Cleanup(local.Close)
	for _, stream := range []bool{false, true} {
		res, err := local.Client().Post(local.URL+"/v1/messages", "application/json", strings.NewReader(fmt.Sprintf(`{"model":"plain/m1","stream":%v,"max_tokens":20,"messages":[{"role":"user","content":"hi"}]}`, stream)))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if ct := res.Header.Get("Content-Type"); res.StatusCode != 200 || strings.HasPrefix(ct, "text/event-stream") != stream {
			t.Fatalf("stream %v: %d %s %s", stream, res.StatusCode, ct, b)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(asked, []bool{false, true}) {
		t.Fatalf("vendor asked streamed %v", asked)
	}
}

// A broken connection need not stop the remote generation before the client
// sends the same tool result again. Keep the first handler alive past the
// second reply so the overlap is guaranteed without depending on timing.
func TestRemoteMessagesImmediateRetryAfterCut(t *testing.T) {
	fresh(t)
	var attempts atomic.Int32
	release := make(chan struct{})
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if !streamOf(body) || topGet(body, "messages").Get("2.content.0.tool_use_id").String() != "toolu_previous" {
			t.Errorf("remote did not receive the previous tool result on a stream: %s", body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		switch attempts.Add(1) {
		case 1:
			fmt.Fprint(w, sse(
				`data: {"type":"message_start","message":{"id":"msg_lost","content":[]}}`,
				`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","name":"Bash","id":"toolu_lost","input":{}}}`,
				`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{"}}`,
			))
			w.(http.Flusher).Flush()
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			conn.Close()
			<-release
		case 2:
			const message = `{"id":"msg_retry","type":"message","role":"assistant","model":"m1","content":[{"type":"tool_use","name":"Bash","id":"toolu_retry","input":{"command":"pwd"}}],"stop_reason":"tool_use","usage":{"input_tokens":3,"output_tokens":2}}`
			for _, e := range anthropicWholeEvents([]byte(message)) {
				b, _ := json.Marshal(e.data)
				fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.name, b)
			}
		default:
			t.Error("unexpected additional attempt")
			http.Error(w, "unexpected request", 400)
		}
	}))
	t.Cleanup(remote.Close)
	t.Cleanup(func() { close(release) })
	// Leave retries to the client so an automatic gateway retry cannot
	// satisfy the test in place of the second HTTP request.
	p := provider.Provider{ID: "office", Preset: provider.RemoteMagpiePreset, Key: "k", Chat: remote.URL, Anthropic: remote.URL, Models: []string{"m1"}, PassErrors: true}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	local := httptest.NewServer(New().Handler())
	t.Cleanup(local.Close)
	const body = `{"model":"office/m1","stream":false,"max_tokens":50,"tools":[{"name":"Bash","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"go"},{"role":"assistant","content":[{"type":"tool_use","name":"Bash","id":"toolu_previous","input":{"command":"pwd"}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_previous","content":"done"}]}]}`
	send := func() (int, []byte) {
		t.Helper()
		res, err := local.Client().Post(local.URL+"/v1/messages", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil || !json.Valid(b) {
			t.Fatalf("wanted a complete JSON reply, got %s (%v)", b, err)
		}
		return res.StatusCode, b
	}
	if code, b := send(); code != 502 || topGet(b, "type").String() != "error" || strings.Contains(string(b), "toolu_lost") || attempts.Load() != 1 {
		t.Fatalf("first request returned %d %s after %d attempts", code, b, attempts.Load())
	}
	code, b := send()
	block := topGet(b, "content").Array()
	if code != 200 || attempts.Load() != 2 || topGet(b, "id").String() != "msg_retry" || len(block) != 1 || block[0].Get("id").String() != "toolu_retry" || block[0].Get("input.command").String() != "pwd" {
		t.Fatalf("client retry returned %d %s after %d attempts", code, b, attempts.Load())
	}
}
