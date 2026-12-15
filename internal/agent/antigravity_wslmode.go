package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
)

// The Antigravity app on Windows follows its row into WSL mode. Its menu's
// "Connect WSL distro" (2.30 on; dist/menu.js relaunchWithWslDistro, 2.40.0)
// saves the distro in %APPDATA%\Antigravity\wsl_state.json as
// {"distro":"Ubuntu"} and starts the app again with its language server in
// that distro, where it reads the gateway from the distro's own
// ~/.gemini/config/config.json (antigravityIn). Windows' file, wired by the
// pick on this machine's row, isn't read there, so the app came up on
// Google's sign-in, and on it again each time it was connected (CyberCaius
// on Discord). The distro's own row, Antigravity · WSL <distro>, was
// magpie's only way to wire that file, and it shows only once a probe of
// the distro finds the language server, which a distro already running
// when the app put it there wasn't probed for again.
//
// Run as the 2.40.0 language server is run in WSL mode, with no gateway in
// config.json it says "You are not logged into Antigravity" (GetAuthStatus
// has no valid auth: the sign-in screen); with magpie's there it answers
// AUTH_MODE_ENTERPRISE_GATEWAY, and does so too while the gateway can't be
// reached, so the sign-in is the file alone. A gateway at http beyond
// loopback, as Windows' address from a NAT distro is, it ignores, and asks
// for the sign-in again: there the file names a relay (wslrelay.go).
//
// So the app's WSL mode follows this machine's row: while the row is on
// magpie, the distro the app is in gets its config.json wired at the
// gateway as the distro reaches it (the distro's row, connected as a pick on
// it would). A watch sees the app switch (KeepAntigravityWSLFollowed), and a
// pick on this machine's row is made on the distro's too. The distro is
// followed once by itself: a distro row the user took off magpie, or
// disconnected, stays so, and so does one whose agy, which reads the same
// file, isn't on magpie (held, as on this machine): picking a model on this
// machine's row puts both on.

// antigravityPicked is told each pick on this machine's Antigravity row
// (antigravityIn); set at init, as antigravityIn is in wslKinds, which the
// follow reads.
var antigravityPicked func(v string)

func init() {
	antigravityPicked = func(v string) {
		if _, err := antigravityFollowWSL(true, v); err != nil {
			log.Printf("antigravity: %v", err)
		}
	}
}

// antigravityWSLStates are the files the Windows app keeps the distro its
// WSL mode is on in (Electron's userData: %APPDATA%\<productName>), the
// Insiders build's too; none off Windows. A var for tests.
var antigravityWSLStates = func() []string {
	if !wslOn {
		return nil
	}
	d := appdir.Getenv("APPDATA")
	if d == "" {
		return nil
	}
	return []string{filepath.Join(d, "Antigravity", "wsl_state.json"), filepath.Join(d, "Antigravity Insiders", "wsl_state.json")}
}

// antigravityWSLDistro is the distro the Windows app starts its language
// server in, as the app picks it at its start (main.js
// resolveStartupWslDistro): ANTIGRAVITY_WSL_DISTRO, else the saved choice;
// "" when it runs on Windows (the app saves "" for that) or isn't there.
func antigravityWSLDistro() string {
	states := antigravityWSLStates()
	if len(states) == 0 {
		return ""
	}
	if v := strings.TrimSpace(appdir.Getenv("ANTIGRAVITY_WSL_DISTRO")); v != "" {
		return v
	}
	for _, p := range states {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var s struct {
			Distro string `json:"distro"`
		}
		if json.Unmarshal(b, &s) == nil && strings.TrimSpace(s.Distro) != "" {
			return strings.TrimSpace(s.Distro)
		}
	}
	return ""
}

// antigravityFollowedKey, after a distro row's id, marks in the stash a
// distro magpie wired by itself for the app's WSL mode: never again by
// itself, so what the user does on that row after is theirs.
const antigravityFollowedKey = ".followed"

var antigravityFollowMu sync.Mutex

// antigravityFollowWSL wires the distro the Windows app's WSL mode is on
// as this machine's row is (see above). picked: v was just picked on this
// machine's row, and the distro's row is set to it too (one of magpie's
// models, or off, for a distro magpie followed); else it is a watch's, which
// wires a distro not followed before, while this machine's row is on
// magpie. done is false when the distro can't be looked at yet (stopped,
// or not found by a probe), for the watch to try again.
func antigravityFollowWSL(picked bool, v string) (done bool, err error) {
	name := antigravityWSLDistro()
	if name == "" {
		return true, nil
	}
	antigravityFollowMu.Lock()
	defer antigravityFollowMu.Unlock()
	d, ok := antigravityWSLDistroNamed(name)
	if !ok {
		return false, nil
	}
	a := wslAgent(wslKindOf("antigravity"), d)
	if a.Unreached() != nil {
		return true, nil
	}
	key := a.ID + antigravityFollowedKey
	followed := stashShared()[key] == "1"
	// set as a pick on the distro's row is (Pick: connected first, so
	// magpie's record says it set the row up, and Disconnect there puts
	// back what the file had)
	if picked {
		if !strings.HasPrefix(v, magpieID+"/") {
			// off on this machine's row: the distro's goes off too, when
			// magpie put it on
			if !followed || !a.Wired() {
				return true, nil
			}
			if v == "" {
				return true, a.Disconnect()
			}
			return true, a.Pick("model", v)
		}
		if err := a.Pick("model", v); err != nil {
			return true, err
		}
		// the user's own pick, as connecting that row would be
		forget(a.ID + disconnectedKey)
		stash(map[string]string{key: "1"})
		return true, nil
	}
	if a.Wired() || followed || a.Disconnected() {
		return true, nil
	}
	home, _ := homes()
	ref := antigravity(home).Field("model").Get()
	if !strings.HasPrefix(ref, magpieID+"/") {
		return true, nil
	}
	// agy in the distro reads the same file, and goes onto magpie's
	// gateway with it, its Google sign-in unused: only a pick moves it
	if k := wslKindOf("agy"); k.found(d) && !wslAgent(k, d).Wired() {
		log.Printf("antigravity: the app is in WSL %s, whose agy isn't on magpie and reads the same config.json; left for a pick", name)
		return true, nil
	}
	if err := a.Pick("model", ref); err != nil {
		return true, fmt.Errorf("Antigravity in WSL %s: %w", name, err)
	}
	stash(map[string]string{key: "1"})
	log.Printf("antigravity: the app is in WSL %s; its config.json there is on magpie (%s)", name, ref)
	return true, nil
}

// antigravityWSLDistroNamed is the running distro magpie knows by name.
func antigravityWSLDistroNamed(name string) (distro, bool) {
	for _, d := range wslDistros() {
		if strings.EqualFold(d.Name, name) {
			return d, d.Running && d.Root != ""
		}
	}
	return distro{}, false
}

// antigravityWSLSeen is whether the probe found the app's language server
// in the distro named, as known now.
func antigravityWSLSeen(name string) bool {
	k := wslKindOf("antigravity")
	for _, d := range wslKnown() {
		if strings.EqualFold(d.Name, name) {
			return k.found(d)
		}
	}
	return false
}

// wslProbeAgain has the distro named probed again at the next refresh,
// once it runs: an agent put there since it was probed shows.
func wslProbeAgain(name string) {
	wsl.Lock()
	defer wsl.Unlock()
	for n := range wsl.probed {
		if strings.EqualFold(n, name) {
			delete(wsl.probed, n)
		}
	}
}

// antigravityWSLEvery is how often the watch looks at the app's WSL mode;
// antigravityWSLFor is how long after a change it keeps trying a distro
// it can't look at yet (the app installs its language server there first).
var (
	antigravityWSLEvery = 10 * time.Second
	antigravityWSLFor   = 10 * time.Minute
)

// antigravityWSLStamp changes when the app's WSL mode or this machine's
// row does: the distro, its state files' times, and whether the row is
// on magpie.
func antigravityWSLStamp() string {
	var b strings.Builder
	b.WriteString(antigravityWSLDistro())
	for _, p := range antigravityWSLStates() {
		if fi, err := os.Stat(p); err == nil {
			fmt.Fprintf(&b, "|%d", fi.ModTime().UnixNano())
		}
	}
	home, _ := homes()
	if antigravity(home).Wired() {
		b.WriteString("|on")
	}
	return b.String()
}

// KeepAntigravityWSLFollowed follows the Windows app into the distro its
// WSL mode is on (antigravityFollowWSL) until ctx ends: at the start, and
// each time the app switches or this machine's row goes on magpie. A
// distro the probe hasn't found the language server in is probed again,
// once a minute while it is tried; and the relay of a distro on magpie
// under NAT is seen running once a minute. Nothing off Windows.
func KeepAntigravityWSLFollowed(ctx context.Context) {
	if len(antigravityWSLStates()) == 0 {
		return
	}
	t := time.NewTicker(antigravityWSLEvery)
	defer t.Stop()
	var seen string
	var since, probed, relayed time.Time
	done := true
	for {
		if s := antigravityWSLStamp(); s != seen {
			seen, since, done = s, time.Now(), false
		}
		if !done && time.Since(since) < antigravityWSLFor {
			done = antigravityWSLTick(&probed)
		}
		if time.Since(relayed) >= antigravityRelayEvery {
			relayed = time.Now()
			antigravityWSLKeepRelay()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// antigravityRelayEvery is how often the watch sees the relay of the
// distro the app is in run, while that distro's row is on magpie: a
// restart of WSL takes it away.
var antigravityRelayEvery = time.Minute

// antigravityWSLKeepRelay starts the relay (wslrelay.go) in the distro
// the app is in again, when its row is on magpie through one.
func antigravityWSLKeepRelay() {
	name := antigravityWSLDistro()
	if name == "" {
		return
	}
	d, ok := antigravityWSLDistroNamed(name)
	if !ok || !d.relayed() {
		return
	}
	if a := wslAgent(wslKindOf("antigravity"), d); a.Unreached() == nil && a.Wired() {
		antigravityRelay(d, false)
	}
}

// antigravityWSLTick is one look of the watch; whether it is done with
// the app's WSL mode as it is now.
func antigravityWSLTick(probed *time.Time) bool {
	name := antigravityWSLDistro()
	if name == "" {
		return true
	}
	if !antigravityWSLSeen(name) && time.Since(*probed) > time.Minute {
		wslProbeAgain(name)
		*probed = time.Now()
	}
	done, err := antigravityFollowWSL(false, "")
	if err != nil {
		log.Printf("antigravity: %v", err)
	}
	return done
}
