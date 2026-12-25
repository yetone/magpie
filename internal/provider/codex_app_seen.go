package provider

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// codexAppSeen is the Codex app whose turns last came through the gateway
// (SawCodexClient), as it says it is: what magpie says too when it goes as
// the app for another agent, or asks about the account.
//
// feng on Discord: with the Codex app chosen in Settings, the app's own
// turn went out as "Codex Desktop/0.180.0-alpha.5.1 (…; 26.1218.51550)"
// and Orca's right after it as "Codex Desktop/0.180.0 (…; 26.1218.51556)":
// the tag was dropped, and the build magpie was made with, a higher one
// than the app of that machine ever had, went before the app's own.
//
// It is kept in codex-app.json, since magpie restarts at each update and
// the app's next turn may come long after another agent's.
var codexAppSeen codexAppIdentity

type codexAppIdentity struct {
	sync.Mutex
	path string // the file read, read again when that changes (a new HOME)
	said codexAppSaid

	writing sync.Mutex // one write at a time, never held with the other by a reader
}

type codexAppSaid struct {
	Version string    `json:"version"` // of the Codex it carries, a pre-release's tag with it
	Build   string    `json:"build"`   // the app's own
	At      time.Time `json:"at"`
}

// codexAppKept is how long what the app said is said for it: an app in use
// says it again, and one not used that long has been updated since.
const codexAppKept = 30 * 24 * time.Hour

func codexAppFile() string { return filepath.Join(settings.Dir(), "codex-app.json") }

// get is what the app last said, the zero value when none has, or when what
// is kept of it can't be read. The caller holds a.
func (a *codexAppIdentity) get() codexAppSaid {
	if path := codexAppFile(); a.path != path {
		a.path, a.said = path, codexAppSaid{}
		var said codexAppSaid
		if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &said) == nil &&
			codexVersionRe.MatchString(said.Version) && codexAppBuildRe.MatchString(said.Build) {
			a.said = said
		}
	}
	return a.said
}

// saw notes what the app said just now, written when it says something new
// and once a day.
func (a *codexAppIdentity) saw(version, build string) {
	now := time.Now()
	a.Lock()
	if was := a.get(); was.Version == version && was.Build == build && now.Sub(was.At) < 24*time.Hour && !was.At.After(now) {
		a.Unlock()
		return
	}
	a.said = codexAppSaid{Version: version, Build: build, At: now}
	a.Unlock()

	a.writing.Lock()
	defer a.writing.Unlock()
	a.Lock()
	path, said := a.path, a.said // the last said, should two have come at once
	a.Unlock()
	b, _ := json.MarshalIndent(said, "", "  ")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if err := writeChanged(path, append(b, '\n'), 0o644); err != nil {
		log.Printf("writing what the Codex app says it is to %s: %v", path, err)
	}
}

// as gives Codex's release ver and the app's build as the app says them:
// its own build, and its version's pre-release tag when it carries that
// release. Of another release magpie knows only the number, which the
// app's own turn says then too (keepCodexClient).
func (a *codexAppIdentity) as(ver string) (version, build string) {
	a.Lock()
	said := a.get()
	a.Unlock()
	if said.Build == "" || time.Since(said.At) > codexAppKept {
		return ver, codexDesktopBuild
	}
	if claudeSemverRE.FindString(said.Version) == ver {
		ver = said.Version
	}
	return ver, said.Build
}

// forget is for tests: what the app said, and the file that keeps it.
func (a *codexAppIdentity) forget() {
	a.writing.Lock()
	defer a.writing.Unlock()
	a.Lock()
	defer a.Unlock()
	if a.path != "" && a.path == codexAppFile() {
		os.Remove(a.path)
	}
	a.path, a.said = "", codexAppSaid{}
}
