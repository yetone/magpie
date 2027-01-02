package agent

import (
	"os"
	"path/filepath"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
)

// keyedFileMax is the largest file beside an agent's config looked in for
// a key: a config or a .env is far smaller, a transcript or a database may
// be gigabytes.
const keyedFileMax = 1 << 20

// KeyIsSecret says the key this computer's agents send the gateway is one
// another account must not read: the local key, while one is asked of this
// computer's callers (gateway.KeyHere), or the sharing key, where the
// gateway is at an address of the network's.
func KeyIsSecret() bool {
	return gateway.KeyHere() || keyAt(gateway.URL()) != gateway.Token
}

// keepKeysPrivate makes the files of all's that hold a key to the gateway
// their user's alone to read, while that key is a secret (KeyIsSecret), and
// one with a vendor's key in it always (Agent.secret). edit writes one so;
// this reaches a file an older magpie wrote, and one the agent has written
// again since as anyone's: another account on the computer read the key
// there, and the gateway let it in with it. An agent's key may be in a file
// beside its config (a .env, a Codex profile), so those in the config's
// folder are looked in too, and in one elsewhere the agent names
// (Agent.keyed).
func keepKeysPrivate(all []*Agent) {
	for _, a := range all {
		if a.secret != nil && a.WSL == "" {
			a.secret()
		}
	}
	if !KeyIsSecret() {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	looked := map[string]bool{".": true, home: true} // not everything in the home folder
	beside := func(dir string) {
		if looked[dir] {
			return
		}
		looked[dir] = true
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			if !e.Type().IsRegular() {
				continue
			}
			if fi, err := e.Info(); err == nil && fi.Size() <= keyedFileMax {
				edit.KeepKeyed(filepath.Join(dir, e.Name()))
			}
		}
	}
	for _, a := range all {
		if a.WSL != "" {
			continue // the distro's own files, which Windows sees no modes of
		}
		for _, p := range append([]string{a.Path}, a.files...) {
			if p != "" {
				edit.KeepKeyed(p)
				beside(filepath.Dir(p))
			}
		}
		for _, p := range a.keyed {
			edit.KeepKeyed(p)
		}
	}
	for _, dir := range appdir.CodexCatalogHomesIn(home) {
		beside(dir)
	}
}
