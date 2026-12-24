package gui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
)

// The page's Update all asks how far it has gone while it runs, and gets
// done of total in plugins (chen on Discord); 0 of 0 when none runs.
func TestPluginsProgressRoute(t *testing.T) {
	old, oldWaiting := updateProgress, pluginWaiting
	t.Cleanup(func() { updateProgress, pluginWaiting = old, oldWaiting })
	pluginWaiting = func() map[string]string { return map[string]string{} }
	mux := http.NewServeMux()
	pluginRoutes(mux, nil)
	for _, c := range []struct {
		done, total int
		want        string
	}{{3, 9, `{"done":3,"total":9}`}, {0, 0, `{"done":0,"total":0}`}} {
		updateProgress = func() (int, int) { return c.done, c.total }
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/plugins/progress", nil))
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if got := rec.Body.String(); got != c.want && got != c.want+"\n" {
			t.Fatalf("GET /api/plugins/progress at %d of %d = %s, want %s", c.done, c.total, got, c.want)
		}
	}
}

// It also has the host each plugin has waited for a while, by the plugin's
// name, for the plugin's own button (#11353).
func TestPluginsProgressSaysWhomIsWaitedFor(t *testing.T) {
	old := pluginWaiting
	t.Cleanup(func() { pluginWaiting = old })
	pluginWaiting = func() map[string]string { return map[string]string{"opencode-a-auth": "npm.test"} }
	mux := http.NewServeMux()
	pluginRoutes(mux, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/plugins/progress", nil))
	if got, want := strings.TrimSpace(rec.Body.String()), `{"done":0,"total":0,"waiting":{"opencode-a-auth":"npm.test"}}`; got != want {
		t.Errorf("GET /api/plugins/progress = %s, want %s", got, want)
	}
}

// A silent host is said with the plugins that came from it, in words the
// page has in every language, and beside it what else failed, in its own
// words with no key in them.
func TestSilentHostSaid(t *testing.T) {
	reply := func(err error) map[string]string {
		t.Helper()
		w := httptest.NewRecorder()
		fail(w, err)
		var got map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	silent := &plugin.NoAnswerError{Host: "npm.test", Plugins: []string{"a", "c"}, Err: errors.New("bun's words")}
	git := &plugin.NoAnswerError{Host: "git.test", Plugins: []string{"d"}, Git: true, Err: errors.New("git's words")}
	got := reply(fmt.Errorf("add: %w", silent))
	if want, _ := json.Marshal([]map[string]string{{"said": noAnswerSaid[false], "names": "a, c", "host": "npm.test"}}); got["code"] != "no_answer" || got["lines"] != string(want) {
		t.Errorf("one: %v\nwant lines %s", got, want)
	}
	got = reply(errors.Join(silent, errors.New("b: no room"), git))
	want, _ := json.Marshal([]map[string]string{
		{"said": noAnswerSaid[false], "names": "a, c", "host": "npm.test"},
		{"error": "b: no room"},
		{"said": noAnswerSaid[true], "names": "d", "host": "git.test"},
	})
	if got["lines"] != string(want) {
		t.Errorf("several: %s\nwant %s", got["lines"], want)
	}
	if got := reply(errors.Join(errors.New("b: no room"), errors.New("c: no room"))); got["lines"] != "" || got["code"] == "no_answer" {
		t.Errorf("no host was silent: %v", got)
	}
	words, err := os.ReadFile("assets/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, said := range []string{noAnswerSaid[false], noAnswerSaid[true], "Waiting for {host}…"} {
		key, _ := json.Marshal(said)
		if n := strings.Count(string(words), string(key)+":"); n != 5 {
			t.Errorf("i18n.js has %q in %d languages, want zh, zh-TW, ja, de and ko", said, n)
		}
	}
}
