package gui

// Run with MAGPIE_PAGES_SCALE=1 go test -tags nogui ./internal/gui
// -run TestUsagePagesScale -count=1 -v. The fixture is entirely synthetic.
// MAGPIE_PAGES_HOME names a folder to keep it in, so a second run reads it
// as a restarted magpie does (its caches on disk), and a run at another
// commit times the same data. MAGPIE_PAGES_PROFILE writes a CPU profile
// of the reads whose name has it in, and MAGPIE_PAGES_DUMP keeps each
// answer in that folder.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

func TestUsagePagesScale(t *testing.T) {
	if os.Getenv("MAGPIE_PAGES_SCALE") != "1" {
		t.Skip("large synthetic fixture; opt in with MAGPIE_PAGES_SCALE=1")
	}
	home := os.Getenv("MAGPIE_PAGES_HOME")
	if home == "" {
		home = t.TempDir()
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("PATH", "")
	for _, v := range agentenv.Vars {
		t.Setenv(v, "")
	}
	t.Setenv("APPDATA", "")
	t.Setenv("LOCALAPPDATA", "")
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("OPENAI_BASE_URL", "")
	ownWas.Store(0)
	sessions.Reset()
	catalog.Reset()
	t.Cleanup(func() { sessions.Reset(); catalog.Reset() })
	seeded := filepath.Join(home, ".seeded")
	if _, err := os.Stat(seeded); err != nil {
		pagesSeed(t)
		os.WriteFile(seeded, []byte("1"), 0600)
	}

	mux := http.NewServeMux()
	usageRoutes(mux, folderOnly{})
	sessionRoutes(mux, folderOnly{})
	sessionManageRoutes(mux, folderOnly{})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	prof := os.Getenv("MAGPIE_PAGES_PROFILE")
	dump := os.Getenv("MAGPIE_PAGES_DUMP")
	get := func(name, path string) {
		if prof != "" && strings.Contains(name, prof) {
			f, _ := os.Create(filepath.Join(os.TempDir(), "pages-"+strings.NewReplacer(" ", "_", ":", "_").Replace(name)+".prof"))
			pprof.StartCPUProfile(f)
			defer func() { pprof.StopCPUProfile(); f.Close() }()
		}
		start := time.Now()
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		took := time.Since(start)
		if dump != "" {
			// each path's first answer, for a browser to draw the pages from
			f := filepath.Join(dump, url.QueryEscape(path)+".json")
			if _, err := os.Stat(f); err != nil {
				os.WriteFile(f, body, 0600)
			}
		}
		t.Logf("%-34s %8.0f ms  %7.1f KB  %d  %s", name, float64(took.Microseconds())/1000, float64(len(body))/1024, resp.StatusCode, path)
	}
	// the Requests page opened: its summary, its first page and its heatmap
	for _, round := range []string{"first", "again"} {
		get("requests "+round+" usage", "/api/usage?period=today")
		get("requests "+round+" page", "/api/usage/requests?period=today&offset=0&limit=100")
		get("requests "+round+" heatmap", "/api/usage/heatmap?period=today")
	}
	for _, p := range []string{"last:24h", "7d", "30d", "all"} {
		get("requests range "+p, "/api/usage/requests?period="+p+"&offset=0&limit=100")
		get("requests range again "+p, "/api/usage/requests?period="+p+"&offset=0&limit=100")
	}
	// sonnet and scale-0042 match rows; nomatch-zzz and nothing-here none;
	// a word typed letter by letter is a new search for each
	for _, q := range []string{"sonnet", "nomatch-zzz", "scale-0042", "nothing-here", "g", "gl", "glm"} {
		get("requests search "+q, "/api/usage/requests?period=all&offset=0&limit=100&q="+q)
		get("requests search again "+q, "/api/usage/requests?period=all&offset=0&limit=100&q="+q)
	}
	get("requests page 2 all", "/api/usage/requests?period=all&offset=100&limit=100")
	// the Sessions page opened, and its ranges
	for _, round := range []string{"first", "again"} {
		get("sessions "+round+" list", "/api/sessions")
		get("sessions "+round+" stats", "/api/sessions/stats?days=30")
		get("sessions "+round+" overview", "/api/sessions/overview?days=30")
	}
	for _, d := range []string{"1", "7", "0"} {
		get("sessions stats days="+d, "/api/sessions/stats?days="+d)
		get("sessions overview days="+d, "/api/sessions/overview?days="+d)
	}
	// a busy gateway: a call comes in before each refresh
	for i := 0; i < 3; i++ {
		usage.Append(usage.Record{Time: time.Now(), Agent: "opencode", Provider: "relay", Model: "gpt-6.1-sol", Input: 900, Output: 90, Status: 200, Session: "gw-live"})
		time.Sleep(300 * time.Millisecond)
		get(fmt.Sprintf("after a call %d usage", i), "/api/usage?period=today")
		get(fmt.Sprintf("after a call %d page today", i), "/api/usage/requests?period=today&offset=0&limit=100")
		get(fmt.Sprintf("after a call %d page all", i), "/api/usage/requests?period=all&offset=0&limit=100")
		get(fmt.Sprintf("after a call %d heatmap", i), "/api/usage/heatmap?period=all")
		get(fmt.Sprintf("after a call %d search", i), "/api/usage/requests?period=all&offset=0&limit=100&q=sonnet")
		get(fmt.Sprintf("after a call %d sessions", i), "/api/sessions")
		get(fmt.Sprintf("after a call %d stats", i), "/api/sessions/stats?days=30")
	}
	for _, q := range []string{"Synthetic", "nomatch-zzz"} {
		get("sessions search "+q, "/api/sessions/search?agent=claude&q="+q)
		get("sessions said "+q, "/api/sessions/said?q="+q+"&limit=50")
	}
}

// pagesSeed writes a heavy user's history: 2000 native sessions of 150
// calls each, and 300k gateway calls in 3000 sessions over 120 days.
func pagesSeed(t *testing.T) {
	now := time.Now().Add(-time.Hour)
	for i := 0; i < 2000; i++ {
		at := now.AddDate(0, 0, -(i % 120))
		sid := fmt.Sprintf("scale-%04d", i)
		path := filepath.Join(sessions.ClaudeDir(), "projects", fmt.Sprintf("proj%d", i%20), sid+".jsonl")
		if i%4 == 3 {
			path = filepath.Join(sessions.CodexDir(), "sessions", "2026", "09", "30", "rollout-2026-09-30T00-00-00-"+sid+".jsonl")
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		w := bufio.NewWriter(f)
		if i%4 == 3 {
			fmt.Fprintf(w, `{"timestamp":%q,"type":"session_meta","payload":{"id":%q,"cwd":"/work/scale"}}`+"\n", at.Format(time.RFC3339), sid)
			fmt.Fprintln(w, `{"type":"turn_context","payload":{"model":"gpt-6.1-sol","effort":"high"}}`)
		} else {
			fmt.Fprintf(w, `{"type":"user","timestamp":%q,"message":{"role":"user","content":"Synthetic scale fixture %d"},"sessionId":%q,"cwd":"/work/proj%d"}`+"\n", at.Format(time.RFC3339), i, sid, i%20)
		}
		for j := 0; j < 150; j++ {
			stamp := at.Add(time.Duration(j+1) * 10 * time.Second).Format(time.RFC3339)
			if i%4 == 3 {
				fmt.Fprintf(w, `{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"cached_input_tokens":%d,"output_tokens":%d},"last_token_usage":{"input_tokens":100,"cached_input_tokens":20,"output_tokens":10}}}}`+"\n", stamp, (j+1)*100, (j+1)*20, (j+1)*10)
			} else {
				fmt.Fprintf(w, `{"type":"assistant","timestamp":%q,"sessionId":%q,"requestId":"r-%d-%d","message":{"id":"m-%d-%d","model":"claude-sonnet-5","content":[{"type":"text","text":"Synthetic reply %d"}],"usage":{"input_tokens":80,"cache_read_input_tokens":20,"output_tokens":10}}}`+"\n", stamp, sid, i, j, i, j, j)
			}
		}
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		f.Close()
		os.Chtimes(path, at.Add(30*time.Minute), at.Add(30*time.Minute))
	}
	if err := os.MkdirAll(filepath.Dir(usage.Path()), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(usage.Path())
	if err != nil {
		t.Fatal(err)
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	agents := []string{"opencode", "pi", "droid", "crush"}
	providers := []string{"relay", "openrouter", "deepseek", "zhipu"}
	models := []string{"gpt-6.1-sol", "deepseek-v4", "glm-5.4", "kimi-k3", "claude-sonnet-5", "qwen4-coder"}
	const calls = 300_000
	for i := calls - 1; i >= 0; i-- {
		// oldest first, as the log is written; 120 days back
		at := now.Add(-time.Duration(i) * (120 * 24 * time.Hour / calls))
		s := i / 100
		rec := usage.Record{Time: at, Agent: agents[s%4], Provider: providers[(s/4)%4], Model: models[(s+i)%6],
			Input: 800 + i%500, Output: 100 + i%50, CacheRead: 400, Status: 200, Millis: 1200, TTFT: 300,
			Session: fmt.Sprintf("gw-%05d", s), RequestID: fmt.Sprintf("req-%d", i), Endpoint: "/v1/chat/completions",
			RouteID: int64(i + 1), UpBytes: 20000, DownBytes: 3000}
		if i%37 == 0 {
			rec.Status, rec.Error = 429, "rate limited"
		}
		if err := enc.Encode(rec); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	f.Close()
}
