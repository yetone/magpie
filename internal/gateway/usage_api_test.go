package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

// The Usage page's numbers are read over the gateway too (HoGee_xxl on
// X): /v1/magpie/usage and /v1/magpie/usage/requests answer this machine,
// another one only with a gateway key, and a key held to a budget only
// with its own calls. A Claude Code subagent's call says which subagent
// made it and which one started that.
func TestUsageOverGateway(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":30,"completion_tokens":5}}`)
	}))
	defer up.Close()
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "upstream-secret", Chat: up.URL + "/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Laptop", "Held")
	if _, err := access.Update("limit-key", access.Change{Key: keys[1].ID, Limit: &access.Limit{Period: "day", Tokens: 1_000_000}}); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	do := func(method, path, from string, body io.Reader, hdr ...string) (int, string) {
		r := httptest.NewRequest(method, path, body)
		r.RemoteAddr = from
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	// the main conversation, then a subagent of it that another started, as
	// Claude Code 2.1.296 sends a nested one (captured headers)
	if c, b := do("POST", "/v1/chat/completions", "127.0.0.1:5000", strings.NewReader(chatReq), "Authorization", "Bearer "+secrets[0], "X-Claude-Code-Session-Id", "conv-1"); c != 200 {
		t.Fatal(c, b)
	}
	if c, b := do("POST", "/v1/chat/completions", "127.0.0.1:5000", strings.NewReader(chatReq), "Authorization", "Bearer "+secrets[0], "X-Claude-Code-Session-Id", "conv-1",
		"X-Claude-Code-Agent-Id", "a143287ac46b82a96", "X-Claude-Code-Parent-Agent-Id", "a99ca20c03d1813d8"); c != 200 {
		t.Fatal(c, b)
	}
	if c, b := do("POST", "/v1/chat/completions", "127.0.0.1:5000", strings.NewReader(chatReq), "Authorization", "Bearer "+secrets[1]); c != 200 {
		t.Fatal(c, b)
	}

	var sum usageapi.Usage
	c, b := do("GET", "/v1/magpie/usage?period=all", "127.0.0.1:5000", nil)
	if c != 200 || json.Unmarshal([]byte(b), &sum) != nil || sum.Calls != 3 || len(sum.CallerKeys) != 2 || sum.Path == "" {
		t.Fatal("loopback summary:", c, b)
	}
	var page usageapi.Ledger
	c, b = do("GET", "/v1/magpie/usage/requests?period=all", "127.0.0.1:5000", nil)
	if c != 200 || json.Unmarshal([]byte(b), &page) != nil || page.Total != 3 {
		t.Fatal("loopback requests:", c, b)
	}
	subs := 0
	for _, r := range page.Rows {
		if r.Subagent != "" {
			subs++
			if r.Subagent != "a143287ac46b82a96" || r.ParentAgent != "a99ca20c03d1813d8" || r.Session != "conv-1" {
				t.Fatalf("the subagent's row: %+v", r.Row)
			}
		} else if r.ParentAgent != "" {
			t.Fatalf("a parent with no subagent: %+v", r.Row)
		}
	}
	if subs != 1 {
		t.Fatal("subagent rows:", subs, b)
	}
	// split by key, each named as the key filter names it (#2521)
	split := map[string]string{}
	for _, s := range page.By["callerKey"] {
		split[s.ID] = s.Name
	}
	if len(split) != 2 || split[keys[0].ID] != "Laptop" || split[keys[1].ID] != "Held" {
		t.Fatal("the split by key:", page.By["callerKey"])
	}

	if c, _ := do("GET", "/v1/magpie/usage", "192.168.1.9:5000", nil); c != http.StatusUnauthorized {
		t.Fatal("another machine with no key got", c)
	}
	sum = usageapi.Usage{}
	c, b = do("GET", "/v1/magpie/usage?period=all", "192.168.1.9:5000", nil, "Authorization", "Bearer "+secrets[0])
	if c != 200 || json.Unmarshal([]byte(b), &sum) != nil || sum.Calls != 3 || sum.Path != "" {
		t.Fatal("another machine with a key:", c, b)
	}

	// the held key: no summary of everyone, and its own calls alone
	for _, from := range []string{"127.0.0.1:5000", "192.168.1.9:5000"} {
		if c, b := do("GET", "/v1/magpie/usage?period=all", from, nil, "x-api-key", secrets[1]); c != http.StatusForbidden || !strings.Contains(b, "/v1/magpie/usage/requests") {
			t.Fatal("held key's summary from", from, c, b)
		}
		page = usageapi.Ledger{}
		c, b := do("GET", "/v1/magpie/usage/requests?period=all&callerKey="+keys[0].ID, from, nil, "x-api-key", secrets[1])
		if c != 200 || json.Unmarshal([]byte(b), &page) != nil || page.Total != 1 || len(page.Rows) != 1 || page.Rows[0].CallerKeyID != keys[1].ID {
			t.Fatal("held key's requests from", from, c, b)
		}
		// the split by key is counted without the key's pick: cut to its own
		if len(page.By["callerKey"]) != 1 || page.By["callerKey"][0].ID != keys[1].ID {
			t.Fatal("held key's split by key:", page.By["callerKey"])
		}
		if len(page.CallerKeys) != 1 || strings.Contains(b, "Laptop") || strings.Contains(b, keys[0].ID) || strings.Contains(b, "conv-1") {
			t.Fatal("held key told of another key's calls:", b)
		}
	}

	// written on, and not to be opened (#11204): the calls read before stay,
	// and this machine is told which file it is, another only that it is so
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return // a file's mode keeps neither out
	}
	log, err := os.ReadFile(usage.Path())
	if err != nil {
		t.Fatal(err)
	}
	line := log[:strings.IndexByte(string(log), '\n')+1]
	if err := os.WriteFile(usage.Path(), append(log, line...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(usage.Path(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(usage.Path(), 0o600) })
	for from, file := range map[string]string{"127.0.0.1:5000": usageapi.Tilde(usage.Path()), "192.168.1.9:5000": "usage log"} {
		sum, page = usageapi.Usage{}, usageapi.Ledger{}
		c, b := do("GET", "/v1/magpie/usage?period=30d", from, nil, "Authorization", "Bearer "+secrets[0])
		if c != 200 || json.Unmarshal([]byte(b), &sum) != nil || sum.Calls != 3 || sum.Unread != file {
			t.Fatalf("the summary from %s with the log not to be opened: %d, %d calls, unread %q, want 3 and %q", from, c, sum.Calls, sum.Unread, file)
		}
		c, b = do("GET", "/v1/magpie/usage/requests?period=30d", from, nil, "Authorization", "Bearer "+secrets[0])
		if c != 200 || json.Unmarshal([]byte(b), &page) != nil || page.Total != 3 || page.Unread != file {
			t.Fatalf("the requests from %s with the log not to be opened: %d, %d calls, unread %q, want 3 and %q", from, c, page.Total, page.Unread, file)
		}
	}
}
