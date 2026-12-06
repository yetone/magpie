package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
)

// loadedPath is where how each plugin fared the last time a host loaded
// it is noted, so a command that only prints it (magpie plugin list)
// reads it without starting a host of its own (#8770).
func loadedPath() string { return filepath.Join(settings.Dir(), "plugin-loaded.json") }

var loadedMu sync.Mutex

// loadedNote is plugin-loaded.json: what a host loaded, and the plugin
// list it loaded it for.
type loadedNote struct {
	// List is plugins.json's hash when the host had loaded them: a list
	// changed since (a plugin added, turned off, or another picked to
	// serve a provider) makes the note stale
	List    string   `json:"list"`
	Plugins []Loaded `json:"plugins"`
}

// listHash is plugins.json's hash, empty when it can't be read.
func listHash() string {
	b, err := steady.ReadFile(listPath())
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// noteLoaded notes what a host loaded, written whole, and only when it
// differs from what is noted.
func noteLoaded(loaded []Loaded) {
	if loaded == nil {
		loaded = []Loaded{}
	}
	b, err := json.MarshalIndent(loadedNote{List: listHash(), Plugins: loaded}, "", "  ")
	if err != nil {
		return
	}
	loadedMu.Lock()
	defer loadedMu.Unlock()
	if old, err := steady.ReadFile(loadedPath()); err == nil && strings.TrimSpace(string(old)) == strings.TrimSpace(string(b)) {
		return
	}
	if err := writeWhole(loadedPath(), append(b, '\n')); err != nil {
		log.Printf("plugin loads: noting them: %v", err)
	}
}

// LastLoaded is how each plugin fared the last time a host, this
// magpie's or another's, loaded it, read without starting one. False when
// nothing is noted, the note doesn't read, or the plugin list has changed
// since: never "no plugins".
func LastLoaded() ([]Loaded, bool) {
	b, err := steady.ReadFile(loadedPath())
	if err != nil {
		return nil, false
	}
	var n loadedNote
	if err := json.Unmarshal(b, &n); err != nil || n.Plugins == nil {
		return nil, false
	}
	if h := listHash(); h == "" || h != n.List {
		return nil, false
	}
	return n.Plugins, true
}
