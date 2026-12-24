package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// With nothing read of the usage log since the start (another program holds
// it, #11204), what has no place to say so gives no figure: the CSV, whose
// header alone is a file of no calls, is refused and not written, and a
// plugin's page is told the log can't be read, not zeros, and not where the
// log is. With calls read before the fault they give those.
func TestNoFiguresOfALogNotRead(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a file's mode keeps neither its owner on Windows nor root out")
	}
	home := sandboxHome(t)
	downloads := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(downloads, 0o755); err != nil {
		t.Fatal(err)
	}
	usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Provider: "a", Model: "m", Input: 950, Status: 200})
	log := usage.Path()
	mode := func(m os.FileMode) {
		t.Helper()
		if err := os.Chmod(log, m); err != nil {
			t.Fatal(err)
		}
	}
	mode(0)
	t.Cleanup(func() { os.Chmod(log, 0o600) })
	mux := http.NewServeMux()
	usageRoutes(mux, folderOnly{})
	ask := func(method, at string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, at, nil))
		return w
	}
	saved := func() int {
		files, err := os.ReadDir(downloads)
		if err != nil {
			t.Fatal(err)
		}
		return len(files)
	}

	for _, r := range [][2]string{{"GET", "/api/usage/requests.csv?period=30d"}, {"POST", "/api/usage/requests/export?period=30d"}} {
		w := ask(r[0], r[1])
		var said struct{ Error string }
		if err := json.Unmarshal(w.Body.Bytes(), &said); err != nil || w.Code == http.StatusOK || !strings.Contains(said.Error, "usage.jsonl can't be read") || w.Header().Get("Content-Disposition") != "" {
			t.Errorf("%s %s: %d %s", r[0], r[1], w.Code, w.Body)
		}
	}
	if n := saved(); n != 0 {
		t.Errorf("%d files saved of a log not read", n)
	}
	for _, read := range []string{"usage:summary", "usage:day"} {
		if v, err := pageRead(read, map[string]any{}); err == nil || err.Error() != usage.LogUnreadable {
			t.Errorf("%s: %v, %v", read, v, err)
		}
	}

	good := func(what string) {
		t.Helper()
		if w := ask("GET", "/api/usage/requests.csv?period=30d"); w.Code != http.StatusOK || strings.Count(w.Body.String(), "\n") != 2 {
			t.Errorf("%s: the CSV is %d %s", what, w.Code, w.Body)
		}
		if w := ask("POST", "/api/usage/requests/export?period=30d"); w.Code != http.StatusOK || saved() == 0 {
			t.Errorf("%s: the export is %d %s", what, w.Code, w.Body)
		}
		for _, read := range []string{"usage:summary", "usage:day"} {
			v, err := pageRead(read, map[string]any{})
			b, _ := json.Marshal(v)
			if err != nil || !strings.Contains(string(b), `"calls":1`) {
				t.Errorf("%s: %s is %s, %v", what, read, b, err)
			}
		}
	}
	mode(0o600)
	good("put right")
	// a fault after calls were read: those stay
	usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Provider: "a", Model: "m", Input: 1, Status: 200})
	mode(0)
	good("read before")
}
