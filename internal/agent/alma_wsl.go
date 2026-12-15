package agent

// Alma in a WSL distro (Oxidane1 on X: magpie on Windows didn't manage
// the Alma installed in WSL). Alma's desktop app (with WSLg) and
// alma-server, Alma without a desktop, run there as on any Linux: data in
// ~/.config/alma (the desktop's, where its skills, mcp.json and USER.md
// are too) or ~/.local/share/alma (alma-server's), and its API on
// 127.0.0.1:23001, or the next port free (alma-server's listen, the Node
// server's findAvailablePort). Windows reaches that at its own localhost:
// WSL forwards a distro's loopback ports to Windows' (localhostForwarding,
// on by default under NAT), and mirrored networking shares the loopback.
// So magpie on Windows asks localhost for the distro's Alma, and tells it
// from Windows' own Alma, and from another distro's, by its /api/health:
// the deviceId there is the one in the distro's data folder's device-id
// file (Alma 0.4.1427 on); an older Alma, without one, is told by its uid,
// which only a POSIX Alma has. magpie never starts Alma there.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
)

// almaWSLDataDir is alma-server's default data folder under $HOME on Linux,
// probed beside .config/alma so an alma-server started off PATH is found too.
const almaWSLDataDir = ".local/share/alma"

// almaWSLDirs are where an Alma in a distro keeps its data, under $HOME:
// the desktop app's, then alma-server's (ALMA_DATA_DIR set there isn't
// read from Windows).
var almaWSLDirs = []string{".config/alma", almaWSLDataDir}

// almaWSLAPIs are the addresses a distro's Alma may answer at from
// Windows: Alma's port and the few after it, where one moves while the
// port is taken (another distro's Alma, in the same WSL VM). Under test,
// almaAPI alone.
var almaWSLAPIs = func() []string {
	if testing.Testing() {
		if almaAPI == "" {
			return nil
		}
		return []string{almaAPI}
	}
	out := make([]string, 0, 4)
	for p := 23001; p < 23005; p++ {
		out = append(out, "http://localhost:"+strconv.Itoa(p))
	}
	return out
}

// almaIn is the Alma in a WSL distro, at.
func almaIn(at place) *Agent {
	d := at.wsl
	name := ""
	if d != nil {
		name = d.Name
	}
	s := &almaSide{id: at.id, api: almaWSLAPI(at),
		down: fmt.Errorf("Alma in WSL %s isn't answering on Windows' localhost — start Alma there, and keep WSL's localhostForwarding on: %w", name, errAlmaDown),
		v1:   at.v1,
		key:  func() string { return agentKeyAt("alma", at.gw()) },
		// it is there: the probe found it
		installed: func() bool { return true },
		ours: func(base string) bool {
			if sameHost(base, at.v1()) || gateway.OnWSLNet(base) {
				return true
			}
			if !onAnotherMachine(base) {
				// the distro's own loopback is Windows' only when mirrored;
				// under NAT one there is a magpie run in the distro itself
				return d == nil || d.Mirrored
			}
			// an address a distro reached Windows at before: a NAT
			// distro's changes as WSL starts again, and a via let go is
			// noted as one (wslViaLeft), on the distro as magpie sees it
			// now, not this copy of it
			return wslHost(base) || d != nil && slices.Contains(d.Was, hostname(base))
		}}
	dir := at.join(filepath.FromSlash(almaWSLDirs[0]))
	for _, rel := range almaWSLDirs {
		if p := at.join(filepath.FromSlash(rel)); at.isDir(p) {
			dir = p
			break
		}
	}
	a := almaAgent(s, dir, func() bool { return true })
	a.Path = "http://localhost:23001"
	return a
}

// almaWSLAPI is where the Alma of the distro at answers from Windows:
// the first of almaWSLAPIs whose /api/health is that Alma's; "" for none,
// and while the distro is stopped (reading its files would start it).
// Each answer is kept for almaReadFor, as Alma's own are: every read and
// write of the twin asks it, and its device-id files are read through
// \\wsl.localhost.
func almaWSLAPI(at place) func(bool) string {
	return func(recent bool) string {
		if at.cold || at.wsl == nil || !at.wsl.live() {
			return ""
		}
		if recent {
			almaWSLFound.Lock()
			if f, seen := almaWSLFound.at[at.id]; seen && time.Since(f.when) < almaReadFor {
				almaWSLFound.Unlock()
				return f.base
			}
			almaWSLFound.Unlock()
		}
		found := ""
		for _, base := range almaWSLAPIs() {
			h, ok := almaHealthAt(base, recent)
			if !ok {
				continue
			}
			// read after the ask: an Alma makes its device-id at the
			// first one
			ids := almaDeviceIDs(at)
			if len(ids) > 0 && slices.Contains(ids, h.DeviceID) || len(ids) == 0 && h.UID != nil {
				found = base
				break
			}
		}
		almaWSLFound.Lock()
		if almaWSLFound.at == nil {
			almaWSLFound.at = map[string]almaWSLAt{}
		}
		almaWSLFound.at[at.id] = almaWSLAt{base: found, when: time.Now()}
		almaWSLFound.Unlock()
		return found
	}
}

// almaWSLAt is where a distro's Alma was found, and when.
type almaWSLAt struct {
	base string
	when time.Time
}

// almaWSLFound is almaWSLAPI's answers, by twin.
var almaWSLFound struct {
	sync.Mutex
	at map[string]almaWSLAt
}

// almaDeviceIDs are the ids in the device-id files of the distro's Alma
// data folders.
func almaDeviceIDs(at place) []string {
	var ids []string
	for _, rel := range almaWSLDirs {
		b, err := os.ReadFile(at.join(filepath.FromSlash(rel), "device-id"))
		if err != nil {
			continue
		}
		if id := strings.TrimSpace(string(b)); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}
