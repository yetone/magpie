package sessions

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
)

// PI-Desktop (vastsa/PI-Desktop) keeps its chats as its own jsonl, not
// Pi's, and their names only in its index database: pi.sqlite's sessions
// table (id, title, deleted_at; its crates/host-core/src/db/schema.rs). A
// chat it sends through magpie with X-Magpie-Session is a gateway session
// with no file magpie reads, so it went by its id (#1967, dgmico); these
// are the names it goes by instead.

// PIDesktopDir is where PI-Desktop keeps its data (PIDesktopDataIn for
// this user's folders), "" where that can't be told.
func PIDesktopDir() string {
	home, _ := os.UserHomeDir()
	d, _ := PIDesktopDataIn(runtime.GOOS, home, PIDesktopAppData(runtime.GOOS, home))
	return d
}

// PIDesktopDataIn is PI-Desktop's data folder, where pi.sqlite and its
// secrets are, on the system goos for the home folder home and Electron's
// app data folder appData (its resolveDataDir and storage/preferences.ts,
// v0.23.0): $PI_DESKTOP_DATA_DIR when set, else the data root
// storage-location.json in its userData (appData/PI-Desktop) names, which
// Settings › Storage moves it to, else ~/.pi-desktop. A relative
// $PI_DESKTOP_DATA_DIR is resolved from PI-Desktop's own working folder,
// and a storage-location.json that can't be read or isn't one PI-Desktop
// takes stops it starting, so both are errors: the folder isn't known.
func PIDesktopDataIn(goos, home, appData string) (string, error) {
	// as set: magpie's own reading passes a relative one over
	env := appdir.Getenv("PI_DESKTOP_DATA_DIR")
	if env == "" {
		env = os.Getenv("PI_DESKTOP_DATA_DIR")
	}
	if d := strings.TrimSpace(env); d != "" {
		if !filepath.IsAbs(d) {
			return "", fmt.Errorf("PI_DESKTOP_DATA_DIR is a relative folder (%s), which PI-Desktop resolves from where it was started", d)
		}
		return filepath.Clean(d), nil
	}
	def := filepath.Join(home, ".pi-desktop")
	if appData == "" {
		return def, nil
	}
	p := filepath.Join(appData, "PI-Desktop", "storage-location.json")
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return def, nil
	} else if err != nil {
		return "", err
	}
	var pref struct {
		Version int `json:"version"`
		Roots   *struct {
			Data string `json:"data"`
		} `json:"roots"`
	}
	if err := json.Unmarshal(b, &pref); err != nil || pref.Version != 1 || pref.Roots == nil || !piDesktopAbs(goos, pref.Roots.Data) {
		return "", fmt.Errorf("%s isn't a storage location PI-Desktop reads", p)
	}
	return pref.Roots.Data, nil
}

// piDesktopAbs says p is an absolute path on goos, as Node's isAbsolute
// there has it.
func piDesktopAbs(goos, p string) bool {
	if goos == "windows" {
		return len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') || strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//")
	}
	return strings.HasPrefix(p, "/")
}

// PIDesktopAppData is Electron's appData folder on goos, the one
// PI-Desktop's userData is in.
func PIDesktopAppData(goos, home string) string {
	switch goos {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support")
	case "windows":
		if d := appdir.Getenv("APPDATA"); d != "" {
			return d
		}
		return filepath.Join(home, "AppData", "Roaming")
	}
	if d := appdir.Getenv("XDG_CONFIG_HOME"); d != "" {
		return d
	}
	return filepath.Join(home, ".config")
}

var piDesktopTitles struct {
	sync.Mutex
	at    time.Time
	stamp string            // pi.sqlite's and its log's size and time when read
	names map[string]string // session id → its title
}

// piDesktopTitlesHeld is how long the names read stand before the
// database is looked at again. Tests set it to 0.
var piDesktopTitlesHeld = time.Second

// PIDesktopTitles are the titles PI-Desktop gave the chats ids name, those
// it has one for. pi.sqlite is only read: opened immutable, or from a copy
// when its write-ahead log holds what isn't in it yet, as Cursor's
// store.db is (openCursorStore). A database that can't be read leaves the
// names last read standing: unknown, not untitled.
func PIDesktopTitles(ids []string) map[string]string {
	if !Reads("pi") {
		return map[string]string{}
	}
	out := map[string]string{}
	if len(ids) == 0 {
		return out
	}
	piDesktopTitles.Lock()
	defer piDesktopTitles.Unlock()
	if piDesktopTitles.names == nil || time.Since(piDesktopTitles.at) >= piDesktopTitlesHeld {
		scanPIDesktopTitles()
	}
	for _, id := range ids {
		if name := piDesktopTitles.names[id]; name != "" {
			out[id] = name
		}
	}
	return out
}

// scanPIDesktopTitles reads the names again when pi.sqlite or its log
// changed; the caller holds piDesktopTitles.
func scanPIDesktopTitles() {
	piDesktopTitles.at = time.Now()
	dir := PIDesktopDir()
	if dir == "" {
		return
	}
	path := filepath.Join(dir, "pi.sqlite")
	main, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		piDesktopTitles.names, piDesktopTitles.stamp = map[string]string{}, ""
		return
	} else if err != nil {
		return
	}
	// the path too: another folder's database of the same size and time
	// is another's names (#9593)
	stamp := path + "|" + main.ModTime().String() + "|" + strconv.FormatInt(main.Size(), 10)
	if wal, err := os.Stat(path + "-wal"); err == nil {
		stamp += "|" + wal.ModTime().String() + "|" + strconv.FormatInt(wal.Size(), 10)
	}
	if piDesktopTitles.names != nil && stamp == piDesktopTitles.stamp {
		return
	}
	db, closeDB, err := OpenLiveReadOnly(path)

	if err != nil {
		return
	}
	defer closeDB()
	rows, err := db.Query(`SELECT id, title FROM sessions WHERE deleted_at IS NULL AND title != ''`)
	if err != nil {
		return
	}
	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		var id, name string
		if rows.Scan(&id, &name) == nil && id != "" {
			names[id] = title(name)
		}
	}
	if rows.Err() != nil {
		return
	}
	piDesktopTitles.names, piDesktopTitles.stamp = names, stamp
}

// forgetPIDesktopTitles lets the names read go: a new start (Reset) reads
// them again.
func forgetPIDesktopTitles() {
	piDesktopTitles.Lock()
	piDesktopTitles.names, piDesktopTitles.stamp, piDesktopTitles.at = nil, "", time.Time{}
	piDesktopTitles.Unlock()
}

// isPIDesktop says whether a gateway session's agent may be PI-Desktop's:
// its own name, or Pi's, which it goes by unless given a User-Agent of
// its own (#1966).
func isPIDesktop(agent string) bool { return agent == "pi-desktop" || agent == "pi" }
