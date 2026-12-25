package gui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/internal/usageapi"
)

type labelledSession struct {
	ID     string   `json:"id"`
	Labels []string `json:"labels"`
}

type labelledList struct {
	Sessions []labelledSession `json:"sessions"`
	Labels   []labels.Count    `json:"labels"`
	Agent    string            `json:"agent"`
}

func (l labelledList) of(id string) string {
	for _, s := range l.Sessions {
		if s.ID == id {
			return strings.Join(s.Labels, " ")
		}
	}
	return "no such session"
}

// A label put on a session on the Sessions page is on it in that page's
// list and the Usage page's, and what it spent is told apart by it: the
// stats, the overview, the requests and the heatmap, those of a session
// only the gateway saw too. With no label nothing of a list is another.
func TestSessionLabelsOnThePages(t *testing.T) {
	h := sandboxHome(t)
	claude := filepath.Join(h, ".claude")
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	proj := filepath.Join(claude, "projects", "-work")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	const one, two, seen = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333"
	at := time.Now().Add(-time.Hour)
	for id, out := range map[string]int{one: 200, two: 5000} {
		line := fmt.Sprintf(`{"type":"user","message":{"role":"user","content":"hello"},"uuid":"u%s","timestamp":%q,"cwd":"/work","sessionId":%q}`+"\n"+
			`{"type":"assistant","message":{"model":"claude-sonnet-5","id":"msg_%s","role":"assistant","content":[{"type":"text","text":"done"}],"usage":{"input_tokens":10,"output_tokens":%d}},"uuid":"a%s","timestamp":%q,"cwd":"/work","sessionId":%q}`+"\n",
			id, at.Format(time.RFC3339), id, id, out, id, at.Format(time.RFC3339), id)
		if err := os.WriteFile(filepath.Join(proj, id+".jsonl"), []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	usage.Append(usage.Record{Time: at, Agent: "goose", Session: seen, Provider: "relay", Model: "m", Input: 30, Output: 7, Status: 200})
	usage.Append(usage.Record{Time: at, Agent: "goose", Provider: "relay", Model: "m", Input: 30, Output: 90000, Status: 200})
	forget := func() { sessions.Reset(); letGoStats() }
	forget()
	t.Cleanup(forget)

	mux := http.NewServeMux()
	sessionRoutes(mux, folderOnly{})
	sessionManageRoutes(mux, folderOnly{})
	usageRoutes(mux, folderOnly{})
	body := func(url string) string {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		return w.Body.String()
	}
	set := func(label string, on bool, code int, refs ...string) string {
		t.Helper()
		in := fmt.Sprintf(`{"sessions":[%s],"label":%q,"on":%t}`, strings.Join(refs, ","), label, on)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/sessions/labels", strings.NewReader(in)))
		if w.Code != code {
			t.Fatalf("%s: %d %s", in, w.Code, w.Body)
		}
		return w.Body.String()
	}
	manage, list := "/api/sessions/manage?agent=*", "/api/sessions"
	for _, url := range []string{manage, list, "/api/usage/requests?period=all"} {
		if b := body(url); strings.Contains(b, `"labels"`) {
			t.Fatalf("%s names labels with none put on: %s", url, b)
		}
	}
	ref := func(agent, id string) string { return fmt.Sprintf(`{"agent":%q,"id":%q}`, agent, id) }
	set("", true, 400, ref("claude", one))
	set("routing", true, 400)
	set("Routing  work", true, 200, ref("claude", one), ref("goose", seen))
	if b := set("docs", true, 200, ref("claude", two)); !strings.Contains(b, `{"name":"Routing work","n":2}`) {
		t.Fatalf("the labels after two were put on: %s", b)
	}

	for _, url := range []string{manage, list} {
		var l labelledList
		getJSON(t, mux, url, &l)
		if l.of(one) != "Routing work" || l.of(seen) != "Routing work" || l.of(two) != "docs" || len(l.Labels) != 2 || l.Labels[1].N != 2 {
			t.Errorf("%s: %+v", url, l)
		}
	}
	var s labelledSession
	if getJSON(t, mux, "/api/sessions/one?key=claude:"+two, &s); strings.Join(s.Labels, " ") != "docs" {
		t.Errorf("one session: %+v", s)
	}

	type stats struct {
		Keys []string `json:"keys"`
		Days []struct {
			Usage []struct {
				Output int `json:"output"`
			} `json:"usage"`
		} `json:"days"`
	}
	output := func(url string) (n, sessions int) {
		var st stats
		getJSON(t, mux, url, &st)
		for _, d := range st.Days {
			for _, u := range d.Usage {
				n += u.Output
			}
		}
		return n, len(st.Keys)
	}
	for url, want := range map[string][2]int{
		"/api/sessions/stats?days=7":                        {200 + 5000 + 7, 3},
		"/api/sessions/stats?days=7&label=Routing%20work":   {207, 2},
		"/api/sessions/stats?days=7&label=docs":             {5000, 1},
		"/api/sessions/stats?days=0&label=docs":             {5000, 1},
		"/api/sessions/stats?days=7&label=nothing-has-this": {0, 0},
	} {
		if n, k := output(url); n != want[0] || k != want[1] {
			t.Errorf("%s: %d tokens out of %d sessions, want %v", url, n, k, want)
		}
	}
	var over struct {
		Sessions int `json:"count"`
	}
	if getJSON(t, mux, "/api/sessions/overview?days=7&label=docs", &over); over.Sessions != 1 {
		t.Errorf("overview under a label: %+v", over)
	}
	var reqs struct {
		Total  int `json:"total"`
		Output int `json:"output"`
		Rows   []struct {
			Session string   `json:"session"`
			Labels  []string `json:"labels"`
		} `json:"rows"`
		Labels []labels.Count `json:"labels"`
	}
	if getJSON(t, mux, "/api/usage/requests?period=all&label=Routing%20work", &reqs); reqs.Total != 2 || reqs.Output != 207 || len(reqs.Rows) != 2 || len(reqs.Rows[0].Labels) != 1 || len(reqs.Labels) != 2 {
		t.Errorf("requests under a label: %+v", reqs)
	}
	var heat struct {
		Days []struct {
			Tokens int `json:"tokens"`
		} `json:"days"`
	}
	if getJSON(t, mux, "/api/usage/heatmap?label=docs", &heat); len(heat.Days) != 1 || heat.Days[0].Tokens != 5010 {
		t.Errorf("heatmap under a label: %+v", heat)
	}
	if csv := body("/api/usage/requests.csv?period=all&label=docs"); !strings.Contains(csv, two) || strings.Contains(csv, one) || strings.Contains(csv, seen) {
		t.Errorf("the CSV under a label:\n%s", csv)
	}

	// taken off, the lists and the kept sums say so at once
	set("Routing work", false, 200, ref("claude", one))
	var l labelledList
	if getJSON(t, mux, list, &l); l.of(one) != "" || l.of(seen) != "Routing work" {
		t.Errorf("after it was taken off: %+v", l)
	}
	if n, k := output("/api/sessions/stats?days=7&label=Routing%20work"); n != 7 || k != 1 {
		t.Errorf("stats after it was taken off: %d tokens of %d sessions", n, k)
	}
	if err := os.WriteFile(labels.Path(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	set("docs", true, 400, ref("claude", one))
	if b, _ := os.ReadFile(labels.Path()); string(b) != "{not json" {
		t.Errorf("an unreadable file was written over: %s", b)
	}
}

// Another computer's request names its session by the title that computer
// shares; its own requests, and one of a computer that shares none, don't.
func TestSharedTitlesOnRequests(t *testing.T) {
	sandboxHome(t)
	const that, other = "0123456789abcdef", "fedcba9876543210"
	if err := usage.KeepSharedTitles(usage.SharedTitles{Computer: that, Titles: map[string]string{"claude:s": "tidy up"}}); err != nil {
		t.Fatal(err)
	}
	row := func(computer, session string) usageapi.Row {
		return usageapi.Row{Row: usage.Row{Record: usage.Record{Agent: "claude", Session: session, Computer: computer}}}
	}
	l := usageapi.Ledger{Rows: []usageapi.Row{row(that, "s"), row(that, "t"), row(that, ""), row("", "s"), row(other, "s")}}
	titleRequests(&l)
	var got []string
	for _, r := range l.Rows {
		got = append(got, r.Title)
	}
	if !slices.Equal(got, []string{"tidy up", "", "", "", ""}) {
		t.Fatalf("%q", got)
	}
}
