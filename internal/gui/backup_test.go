package gui

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// folderOnly is the app's windows as far as an export needs them.
type folderOnly struct{ Windows }

func (folderOnly) OpenFolder(string) error { return nil }

// sandboxHome gives the test a machine of its own: no agents, no magpie files.
func sandboxHome(t *testing.T) string {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("PATH", "")
	for _, v := range agentenv.Vars {
		t.Setenv(v, "")
	}
	// Windows needs both for os.UserConfigDir and app-data readers; keeping
	// them under the sandbox keeps the machine's app data out of the test.
	t.Setenv("APPDATA", filepath.Join(h, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(h, "AppData", "Local"))
	// the sessions gate starts with no answer: one a test before left
	// (a web page's gate that found no agents in its HOME) turned at this
	// test's first listing, and the Reset that sent (ownTurned) dropped
	// the parses that listing was making
	ownWas.Store(0)
	// nor is this magpie a web page: a test before that mounted the page's
	// API left it one (api.go), and with no agent in this HOME gateway mode
	// then read no session at all (sessions.OwnOff)
	webPage.Store(false)
	// The GUI keeps stats by day range across sessions.Reset (#11527).
	forgetStats()
	t.Cleanup(forgetStats)
	// Nor are the plans' windows a test before read this home's: with no
	// plan there, none was asked about here for a minute, and a key read
	// there had its card here before it was asked about.
	forgetCards()
	t.Cleanup(forgetCards)
	return h
}

// forgetCards has the plans' cards asked about again, and the readings
// kept on disk read from the home a test has set.
func forgetCards() {
	provider.ForgetPlanQuotas()
	provider.ForgetKeptCardsForTest()
}

// The Settings page's Export and Import carry the library, and leave it
// when its box is unticked.
func TestBackupLibraryRoundTrip(t *testing.T) {
	h := sandboxHome(t)
	text := "Be brief."
	if _, err := library.SaveInstructions(library.InstructionsChange{Shared: &text}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	backupRoutes(mux, folderOnly{})
	post := func(path string, body any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(string(b))))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	export := func(lib bool) []byte {
		t.Helper()
		out := post("/api/backup/export", map[string]any{"pass": "pw", "keys": true, "library": lib})
		if out["library"] != lib {
			t.Fatalf("export: %v", out)
		}
		p, _ := out["path"].(string)
		data, err := os.ReadFile(filepath.Join(h, strings.TrimPrefix(p, "~")))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	with, without := export(true), export(false)

	sandboxHome(t) // another machine
	enc := base64.StdEncoding.EncodeToString
	if out := post("/api/backup/import", map[string]any{"data": enc(without), "pass": "pw", "agents": true, "library": true}); out["Library"] != false {
		t.Fatalf("a file without it: %v", out)
	}
	if out := post("/api/backup/import", map[string]any{"data": enc(with), "pass": "pw", "agents": true, "library": false}); out["Library"] != false {
		t.Fatalf("unticked: %v", out)
	}
	if iv, _ := library.ReadInstructions(); iv.Shared != "" {
		t.Fatalf("the library came in unticked: %q", iv.Shared)
	}
	if out := post("/api/backup/import", map[string]any{"data": enc(with), "pass": "pw", "agents": true, "library": true}); out["Library"] != true {
		t.Fatalf("import: %v", out)
	}
	if iv, _ := library.ReadInstructions(); iv.Shared != "Be brief." {
		t.Fatalf("instructions: %q", iv.Shared)
	}
}

// EKvan on Discord: a backup imported on the computer sharing magpie took
// the gateway keys made there away, and every model another computer's
// remote-magpie provider sent through it answered 401 for its key. The
// Settings page's Import keeps them beside the backup's.
func TestBackupImportKeepsGatewayKeysHere(t *testing.T) {
	h := sandboxHome(t)
	there, err := access.Update("add-key", access.Change{Name: "Laptop"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	backupRoutes(mux, folderOnly{})
	post := func(path string, body any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(string(b))))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	out := post("/api/backup/export", map[string]any{"pass": "pw", "keys": true})
	p, _ := out["path"].(string)
	data, err := os.ReadFile(filepath.Join(h, strings.TrimPrefix(p, "~")))
	if err != nil {
		t.Fatal(err)
	}

	sandboxHome(t) // the computer sharing magpie
	if err := access.ConfigureLAN(true, false); err != nil {
		t.Fatal(err)
	}
	def := settings.Load().LANKey
	mine, err := access.Update("add-key", access.Change{Name: "Remote"})
	if err != nil {
		t.Fatal(err)
	}
	post("/api/backup/import", map[string]any{"data": base64.StdEncoding.EncodeToString(data), "pass": "pw"})
	for what, k := range map[string]string{"the backup's key": there, "this computer's key": mine, "this computer's default key": def} {
		if _, ok := access.Authenticate(k); !ok {
			t.Errorf("%s is no longer let in", what)
		}
	}
}

// 1Shin on Discord: an export joined $HOME/Downloads. On a Linux desktop in
// Chinese, Downloads is ~/下载 (user-dirs.dirs); the export goes there, and
// to home\Downloads when the folder named there isn't one.
func TestExportGoesToTheSystemsDownloads(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skip("user-dirs.dirs is read on Linux and the BSDs (appdir's tests fake Windows' known folder)")
	}
	h := sandboxHome(t)
	os.MkdirAll(filepath.Join(h, ".config"), 0o700)
	os.WriteFile(filepath.Join(h, ".config", "user-dirs.dirs"), []byte("XDG_DOWNLOAD_DIR=\"$HOME/下载\"\n"), 0o600)
	mux := http.NewServeMux()
	backupRoutes(mux, folderOnly{})
	export := func() string {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/backup/export", strings.NewReader(`{"pass":"pw"}`)))
		if w.Code != 200 {
			t.Fatalf("export: %d %s", w.Code, w.Body)
		}
		var out struct{ Path string }
		json.Unmarshal(w.Body.Bytes(), &out)
		return filepath.Dir(filepath.Join(h, strings.TrimPrefix(out.Path, "~")))
	}
	os.MkdirAll(filepath.Join(h, "Downloads"), 0o700)
	if got, want := export(), filepath.Join(h, "Downloads"); got != want {
		t.Errorf("~/下载 not made yet: saved in %s, want %s", got, want)
	}
	os.MkdirAll(filepath.Join(h, "下载"), 0o700)
	if got, want := export(), filepath.Join(h, "下载"); got != want {
		t.Errorf("saved in %s, want %s", got, want)
	}
}

// pickFolder is the app's windows with the system's folder picker answering
// dir.
type pickFolder struct {
	folderOnly
	dir string
}

func (p pickFolder) ChooseFolder(string) (string, error) { return p.dir, nil }

// Settings' Back up by itself (jwaitq on Discord): a change sends only what
// it changes, so the rest stays as the user set it; Change… takes a folder
// from the picker; a backup made now is listed, and restoring it says which
// backup of what was here undoes it.
func TestAutoBackupRoutes(t *testing.T) {
	sandboxHome(t)
	picked := t.TempDir()
	mux := http.NewServeMux()
	backupRoutes(mux, pickFolder{dir: picked})
	call := func(path, body string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		method := "POST"
		if body == "-" {
			method, body = "GET", ""
		}
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	if v := call("/api/autobackup", "-"); v["on"] != true || v["hours"] != 24.0 || v["keep"] != 7.0 || v["custom"] != false {
		t.Fatalf("the defaults: %v", v)
	}
	call("/api/autobackup/set", `{"hours":168}`)
	call("/api/autobackup/set", `{"keep":14}`)
	if v := call("/api/autobackup/set", `{"on":false}`); v["on"] != false || v["hours"] != 168.0 || v["keep"] != 14.0 {
		t.Fatalf("off kept the rest? %v", v)
	}
	if v := call("/api/autobackup/choose", ""); v["custom"] != true || v["dir"] != tilde(picked) {
		t.Fatalf("chosen: %v", v)
	}
	v := call("/api/autobackup/now", "")
	list, _ := v["backups"].([]any)
	if len(list) != 1 {
		t.Fatalf("after Back up now: %v", v)
	}
	name := list[0].(map[string]any)["name"].(string)
	if _, err := os.Stat(filepath.Join(picked, name)); err != nil {
		t.Fatal(err)
	}
	r := call("/api/autobackup/restore", `{"name":"`+name+`"}`)
	before, _ := r["before"].(string)
	if !strings.HasSuffix(before, "-restore.json") || len(r["view"].(map[string]any)["backups"].([]any)) != 2 {
		t.Fatalf("restore: %v", r)
	}
	if v := call("/api/autobackup/set", `{"dir":""}`); v["custom"] != false || v["hours"] != 168.0 {
		t.Fatalf("back to the default folder: %v", v)
	}
}
