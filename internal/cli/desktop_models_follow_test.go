package cli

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

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/desktopdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gui"
)

// A model added in the app after Claude Desktop's profile was written
// reaches the profile's inferenceModels with no restart of magpie, through
// the app's own routes and catalog.Changed as the app sets it.
func TestDesktopProfileFollowsModelsAddedInTheApp(t *testing.T) {
	home := t.TempDir()
	for k, v := range map[string]string{"HOME": home, "USERPROFILE": home,
		"APPDATA": filepath.Join(home, "AppData", "Roaming"), "LOCALAPPDATA": filepath.Join(home, "AppData", "Local"),
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"), "XDG_CACHE_HOME": filepath.Join(home, ".cache"),
		"XDG_DATA_HOME": filepath.Join(home, ".local", "share")} {
		t.Setenv(k, v)
	}
	was := catalog.Changed
	catalog.Changed = nil
	t.Cleanup(func() {
		agent.SyncCatalogSettled()
		catalog.Changed = was
	})
	h := gui.Handler(nil, nil)
	post := func(path, body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	prof := filepath.Join(desktopdir.Find(runtime.GOOS, home, os.Getenv).ThreeP, "configLibrary", "00000000-0000-4000-8000-6d6167706965.json")
	names := func() string {
		raw, _ := edit.GetJSONRaw(prof, "inferenceModels")
		var list []struct{ Name, LabelOverride string }
		json.Unmarshal([]byte(raw), &list)
		var out []string
		for _, e := range list {
			out = append(out, e.Name+"="+e.LabelOverride)
		}
		return strings.Join(out, " ")
	}

	syncAgentsOnChange()
	post("/api/provider/save", `{"id":"v","name":"V","chat":"http://127.0.0.1:1/v1","key":"k","models":["alpha-one"],"new":true}`)
	post("/api/set", `{"agent":"claude-desktop","field":"provider","value":"magpie"}`)
	post("/api/set", `{"agent":"claude-desktop","field":"sonnet","value":"v/alpha-one"}`)
	agent.SyncCatalogSettled()
	if n := names(); !strings.Contains(n, "alpha-one") {
		t.Fatalf("picked for sonnet, the profile lists: %q", n)
	}

	for _, c := range []struct{ name, body, want string }{
		{"model added", `{"id":"v","from":"v","name":"V","chat":"http://127.0.0.1:1/v1","models":["alpha-one","beta-two"]}`, "beta-two"},
		{"provider added", `{"id":"w","name":"W","chat":"http://127.0.0.1:1/v1","key":"k2","models":["gamma-three"],"new":true}`, "gamma-three"},
	} {
		post("/api/provider/save", c.body)
		// the sync runs behind the save: waited for, up to a bound far
		// past what it takes
		for end := time.Now().Add(20 * time.Second); !strings.Contains(names(), c.want) && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		}
		if n := names(); !strings.Contains(n, c.want) {
			t.Fatalf("%s: the profile lists %q", c.name, n)
		}
	}
}
