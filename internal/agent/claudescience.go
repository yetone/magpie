package agent

// Claude Science is Anthropic's research app (0.1.62, "operon" inside): a
// daemon, claude-science, that serves its UI on localhost, and a window
// that shows it (a Swift launcher on the Mac, Electron on Windows, a
// browser on Linux) and attaches to the daemon running, else starts one.
// The daemon asks Anthropic's Messages API at its environment's
// ANTHROPIC_BASE_URL (ky() in its bundle: https, or http on a loopback
// address) and has no setting for it, so magpie connects it by starting
// the daemon itself with that variable set to the gateway — `stop`, then
// `serve --detached --no-browser`, on the port it was on — and nothing
// else: no variable set for the user, no file of its written. Disconnect
// restarts it without the variable. The app still needs its own Claude
// sign-in, which it sends as its bearer and the gateway never passes on
// (see gateway/science.go); with none it asks nothing at all.
//
// The daemon lives till it is stopped or the computer restarts, so while
// it is connected magpie starts it again when it isn't running
// (KeepClaudeScience). The app (0.1.72, Electron) attaches its window to
// a daemon running; with none it starts its own (`serve --stdio
// --adopt-install`) in its own environment, which has no such variable,
// and its "let the app run it instead" (and the offer it makes when the
// daemon is older than the app) stops magpie's to do the same. So the
// keeper also puts magpie's daemon back in place of one it didn't start,
// and of its own once the app updated past it, but only while no session
// runs in it, and never one a service manager keeps (it would come back
// at once); Check says so meanwhile.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
)

// ScienceID is the agent's id.
const ScienceID = gateway.ScienceID

const scienceName = "Claude Science"

// scienceVar is the variable its daemon reads the API's address from.
const scienceVar = "ANTHROPIC_BASE_URL"

// scienceBin is the daemon's program, "" when it isn't installed. A var so
// tests point it elsewhere.
var scienceBin = func() string {
	scienceSeen.Lock()
	defer scienceSeen.Unlock()
	// kept for its home: another home (a test's) is looked at anew
	home, _ := os.UserHomeDir()
	if home != scienceSeen.home || time.Since(scienceSeen.at) > 30*time.Second {
		scienceSeen.bin, scienceSeen.home, scienceSeen.at = findScience(home), home, time.Now()
	}
	return scienceSeen.bin
}

var scienceSeen struct {
	sync.Mutex
	bin, home string
	at        time.Time
}

// findScience is where claude-science is installed for home: in the Mac
// app's bundle, Windows' per-user Programs folder, or the ~/.local/bin the
// installers link it into (the only place on Linux), else on PATH.
func findScience(home string) string {
	var at []string
	switch runtime.GOOS {
	case "darwin":
		for _, d := range macAppFolders(home) {
			at = append(at, filepath.Join(d, scienceName+".app", "Contents", "Resources", "bin", "claude-science"))
		}
	case "windows":
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			at = append(at, filepath.Join(d, "Programs", "ClaudeScience", "claude-science.exe"))
		}
		at = append(at, filepath.Join(home, "AppData", "Local", "Programs", "ClaudeScience", "claude-science.exe"))
	}
	exe := "claude-science"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	at = append(at, filepath.Join(home, ".local", "bin", exe))
	for _, p := range at {
		if isFile(p) {
			return p
		}
	}
	if p, err := proc.LookPath("claude-science"); err == nil {
		return p
	}
	return ""
}

// scienceRun runs the daemon's program bin with args, its environment env
// (nil: magpie's own), and is what it printed. A var so tests never start
// the real one. serve --detached returns once its daemon is up; the
// daemon keeps none of the pipes, which go to no file at all.
var scienceRun = func(env []string, bin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := proc.CommandContext(ctx, bin, args...)
	cmd.Env = env
	if len(args) > 0 && args[0] == "serve" {
		// a detached daemon holding a pipe would hold Output till it quits
		return nil, cmd.Run()
	}
	return cmd.Output()
}

// scienceStatus is what `claude-science status` says of its daemon.
type scienceStatus struct {
	Running bool   `json:"running"`
	PID     int    `json:"pid"`
	Port    int    `json:"port"`
	Version string `json:"version"`
	Daemon  struct {
		// nil when its status didn't say (an older build): unknown, so busy
		Frames        *int   `json:"active_frames"`
		Conversations *int   `json:"active_conversations"`
		Context       string `json:"launch_context"` // terminal, app-child, launchd, systemd
	} `json:"daemon"`
}

// idle is whether no session runs in the daemon, as its status says.
func (st scienceStatus) idle() bool {
	d := st.Daemon
	return d.Frames != nil && d.Conversations != nil && *d.Frames == 0 && *d.Conversations == 0
}

// kept is whether a service manager (launchd, systemd) started the daemon
// and would start it again, as it was, once stopped.
func (st scienceStatus) kept() bool {
	return st.Daemon.Context == "launchd" || st.Daemon.Context == "systemd"
}

// scienceDir is the daemon's data folder, ~/.claude-science. A var so
// tests point it elsewhere.
var scienceDir = func() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude-science")
}

// scienceHost is where a Claude Science daemon runs: this machine
// (scienceHere), or a WSL distro (claudescience_wsl.go), whose daemon
// magpie on Windows starts through wsl.exe.
type scienceHost struct {
	id  string        // the agent's id
	bin func() string // its program, "" when it isn't installed
	// run runs the program bin with args, a serve with the variable set to
	// gw ("": without it), and is what it printed
	run func(bin, gw string, args ...string) ([]byte, error)
	// dir is the daemon's data folder as magpie opens it
	dir func() string
	// stat is the program's file, for its version (asked again only when
	// it changed)
	stat func(bin string) (os.FileInfo, error)
	// gw is the address its daemon is given now; ready, when set, readies
	// the way there before the daemon is started on it, and on each look
	// of the keeper's while it is connected (the relay in a distro under
	// NAT)
	gw    func() string
	ready func() error
	// unready, when set, takes that way down again (Disconnect)
	unready func() error
	mark    func() string // magpie's note of the daemon it started
	keep    *scienceKeeper
	mu      *sync.Mutex // holds one start or stop of its daemon at a time
}

// scienceHere is this machine's Claude Science.
func scienceHere() *scienceHost {
	return &scienceHost{
		id:  ScienceID,
		bin: func() string { return scienceBin() },
		run: func(bin, gw string, args ...string) ([]byte, error) {
			// its CLI reaches the daemon running on this machine, which
			// the preview's copy doesn't hold (disconnectDryRun)
			if disconnectDryRun.Load() {
				return nil, errPreviewLive
			}
			var env []string
			if len(args) > 0 && args[0] == "serve" {
				env = scienceEnv(gw)
			}
			return scienceRun(env, bin, args...)
		},
		dir:  func() string { return scienceDir() },
		stat: os.Stat,
		// with the local key first in its path while one is asked here
		// (keyPathAt): the daemon sends its Claude sign-in as its key
		gw:   func() string { return gateway.URL() + keyPathAt(gateway.URL()) },
		mark: scienceMarkPath,
		keep: &scienceKeep,
		mu:   &scienceMu,
	}
}

// lock is the daemon running as its lock file says (operon.lock: its pid,
// port and start), false when there is none. It is read where status
// would take seconds — the program is a 130 MB Bun build — as the Agents
// page is drawn; a lock a crash left is taken for the daemon, which only
// Check reads it for.
func (h *scienceHost) lock() (scienceStatus, bool) {
	var st scienceStatus
	b, err := os.ReadFile(filepath.Join(h.dir(), "operon.lock"))
	if err != nil || json.Unmarshal(b, &st) != nil || st.PID == 0 {
		return st, false
	}
	st.Running = true
	return st, true
}

func (h *scienceHost) state(bin string) (scienceStatus, error) {
	var st scienceStatus
	out, err := h.run(bin, "", "status")
	if err != nil {
		return st, fmt.Errorf("claude-science status: %w", err)
	}
	if err := json.Unmarshal(out, &st); err != nil {
		return st, fmt.Errorf("claude-science status said %q: %w", strings.TrimSpace(string(out)), err)
	}
	return st, nil
}

// scienceMark is magpie's note of the daemon it started on the gateway,
// which the row reads as connected.
type scienceMark struct {
	URL  string `json:"url"`
	PID  int    `json:"pid"`
	Port int    `json:"port,omitempty"` // the UI's, which a start again keeps
}

func scienceMarkPath() string { return filepath.Join(appdir.Config(), "claude-science.json") }

func readScienceMark() (scienceMark, bool) { return scienceHere().readMark() }

func writeScienceMark(m scienceMark) error { return scienceHere().writeMark(m) }

func (h *scienceHost) readMark() (scienceMark, bool) {
	var m scienceMark
	b, err := os.ReadFile(h.mark())
	if err != nil {
		return m, false
	}
	// one that doesn't parse is still magpie's note that it is connected
	_ = json.Unmarshal(b, &m)
	return m, true
}

func (h *scienceHost) wired() bool { _, ok := h.readMark(); return ok }

func (h *scienceHost) writeMark(m scienceMark) error {
	b, _ := json.Marshal(m)
	if err := os.MkdirAll(filepath.Dir(h.mark()), 0o700); err != nil {
		return err
	}
	return os.WriteFile(h.mark(), b, 0o600)
}

// scienceEnv is magpie's environment with the variable set to gw, or
// without it for "".
func scienceEnv(gw string) []string {
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); !strings.EqualFold(k, scienceVar) {
			env = append(env, kv)
		}
	}
	if gw != "" {
		env = append(env, scienceVar+"="+gw)
	}
	return env
}

// scienceMu holds one start or stop of this machine's daemon at a time.
var scienceMu sync.Mutex

// restart stops the daemon when it runs and starts it on gw ("": without
// the variable), on the port it was on; only stops it for !start. It is
// the daemon now running.
func (h *scienceHost) restart(bin, gw string, start bool) (scienceStatus, error) {
	was, err := h.state(bin)
	if err != nil {
		return was, err
	}
	if was.Running {
		if out, err := h.run(bin, "", "stop"); err != nil {
			return was, fmt.Errorf("claude-science stop: %w %s", err, strings.TrimSpace(string(out)))
		}
	}
	if !start {
		return scienceStatus{}, nil
	}
	return h.serve(bin, gw, was.Port)
}

// serve starts the daemon on gw ("": without the variable), on port when
// it isn't 0, and waits till status says it runs.
func (h *scienceHost) serve(bin, gw string, port int) (scienceStatus, error) {
	if gw != "" && h.ready != nil {
		if err := h.ready(); err != nil {
			return scienceStatus{}, err
		}
	}
	args := []string{"serve", "--detached", "--no-browser"}
	if port > 0 {
		args = append(args, "--port", strconv.Itoa(port))
	}
	if out, err := h.run(bin, gw, args...); err != nil {
		return scienceStatus{}, fmt.Errorf("claude-science serve: %w %s", err, strings.TrimSpace(string(out)))
	}
	var st scienceStatus
	for deadline := time.Now().Add(scienceWait); ; {
		var err error
		if st, err = h.state(bin); err == nil && st.Running {
			return st, nil
		}
		if time.Now().After(deadline) {
			return st, errors.New("claude-science serve: its daemon isn't running (see claude-science logs)")
		}
		time.Sleep(scienceWait / 60)
	}
}

// scienceWait is how long a daemon started may take to say it runs.
var scienceWait = 30 * time.Second

func scienceOn(on bool) error { return scienceHere().on(on) }

// on restarts the daemon on the gateway, and notes it; off restarts it
// without the variable, when it ran, and drops the note.
func (h *scienceHost) on(on bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	bin := h.bin()
	if !on {
		if wired := h.wired(); wired && bin != "" {
			st, err := h.state(bin)
			if err != nil {
				return err
			}
			if st.Running {
				if _, err := h.restart(bin, "", true); err != nil {
					return err
				}
			}
		}
		if err := os.Remove(h.mark()); err != nil && !os.IsNotExist(err) {
			return err
		}
		if h.unready != nil {
			return h.unready()
		}
		return nil
	}
	if bin == "" {
		return errors.New(scienceName + " isn't installed (no claude-science found)")
	}
	gw := h.gw()
	if gw == "" {
		return errors.New("magpie couldn't make the key that gives " + scienceName + " in WSL the gateway (wsl-key in magpie's folder)")
	}
	// the daemon magpie started, on this gateway, is left running: Connect
	// sets the field it connected by again (Pick)
	if m, wired := h.readMark(); wired && m.URL == gw {
		if st, err := h.state(bin); err == nil && st.Running && st.PID == m.PID {
			if h.ready != nil {
				return h.ready()
			}
			return nil
		}
	}
	st, err := h.restart(bin, gw, true)
	if err != nil {
		return err
	}
	return h.writeMark(scienceMark{URL: gw, PID: st.PID, Port: st.Port})
}

func scienceCheck() string { return scienceHere().check() }

// what check says
var (
	noticeScienceOwn = newNotice("{agent}'s daemon (pid {pid}) was started without magpie's gateway (its window starts its own when none runs); magpie starts its own in its place once no session runs in it.")
	noticeScienceOld = newNotice("{agent}'s daemon was started for the gateway at {url}.")
)

// check is what of the wiring is gone, by the daemon's lock file: a
// daemon running that magpie didn't start (the window, opened while none
// ran, starts its own), or one started for the gateway's old address. One
// not running is no drift: KeepClaudeScience starts it.
func (h *scienceHost) check() string {
	m, wired := h.readMark()
	if !wired {
		return ""
	}
	st, running := h.lock()
	if !running {
		return ""
	}
	if st.PID != m.PID {
		return noticeScienceOwn.say("agent", scienceName, "pid", strconv.Itoa(st.PID))
	}
	if m.URL != h.gw() {
		return noticeScienceOld.say("agent", scienceName, "url", scienceShown(m.URL))
	}
	return ""
}

// scienceShown is a daemon's address as it is said: without the WSL key
// a relay's carries (claudescience_wsl.go).
func scienceShown(gw string) string {
	for _, k := range []string{"/wsl-", "/local-"} {
		if i := strings.Index(gw, k); i >= 0 {
			return gw[:i]
		}
	}
	return gw
}

// KeepClaudeScience starts the daemon on the gateway, while Claude Science
// is connected, whenever it isn't running (after a restart of the
// computer, or after it was stopped), and in place of one running that
// magpie didn't start or that is older than the program installed now
// (stale), once no session runs in it. It reads the lock file every few
// seconds and asks status (most of a second of a 130 MB Bun program)
// when the lock's pid changed or a minute went by. It does the same for
// each running WSL distro's Claude Science magpie connected
// (wslScienceHosts), and never starts a stopped distro.
func KeepClaudeScience(ctx context.Context) {
	keepScienceOnce()
	tick := time.NewTicker(scienceTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			keepScienceOnce()
		}
	}
}

// scienceTick is how often the keeper reads the lock file.
const scienceTick = 10 * time.Second

// scienceKeeper is what the keeper saw of a host: the lock's pid when it
// last asked status, and when; the program's version by its size and
// time; the times it put its daemon in place of another.
type scienceKeeper struct {
	asked   time.Time
	lockPID int
	bin     string
	binSize int64
	binTime time.Time
	version string
	retook  []time.Time
}

// scienceKeep is this machine's.
var scienceKeep scienceKeeper

// scienceRetakes is how many times in an hour the keeper puts its daemon
// in place of another before it leaves the other running: one the user
// keeps putting back is theirs.
const scienceRetakes = 3

// version is the version of the program at bin, "" unknown, asked again
// only when the file changed (the app updated).
func (h *scienceHost) version(bin string) string {
	fi, err := h.stat(bin)
	if err != nil {
		return ""
	}
	k := h.keep
	if k.bin == bin && k.binSize == fi.Size() && k.binTime.Equal(fi.ModTime()) {
		return k.version
	}
	out, err := h.run(bin, "", "--version")
	if err != nil {
		return ""
	}
	// "claude-science 0.1.72 (release, public)"
	v := ""
	if f := strings.Fields(string(out)); len(f) > 1 {
		v = f[1]
	}
	k.bin, k.binSize, k.binTime, k.version = bin, fi.Size(), fi.ModTime(), v
	return v
}

// olderVersion is whether dotted version a is older than b; false when
// either doesn't read as one.
func olderVersion(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var x, y int
		var err error
		if i < len(as) {
			if x, err = strconv.Atoi(as[i]); err != nil {
				return false
			}
		}
		if i < len(bs) {
			if y, err = strconv.Atoi(bs[i]); err != nil {
				return false
			}
		}
		if x != y {
			return x < y
		}
	}
	return false
}

// stale is why the daemon running isn't the one magpie keeps: one it
// didn't start, one started for the gateway's old address, or its own
// older than the program installed (the app updated, and would offer to
// run its own instead); "" when it is.
func (h *scienceHost) stale(bin string, st scienceStatus, m scienceMark, gw string) string {
	switch {
	case st.PID != m.PID:
		return fmt.Sprintf("pid %d isn't the one magpie started", st.PID)
	case m.URL != gw:
		return "it was started for the gateway at " + scienceShown(m.URL)
	}
	if v := h.version(bin); v != "" && olderVersion(st.Version, v) {
		return fmt.Sprintf("it runs %s and %s is installed", st.Version, v)
	}
	return ""
}

func keepScienceOnce() {
	scienceHere().keepOnce()
	for _, h := range wslScienceHosts() {
		h.keepOnce()
	}
}

func (h *scienceHost) keepOnce() {
	if !h.wired() {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	bin := h.bin()
	if bin == "" {
		return
	}
	k := h.keep
	lock, _ := h.lock()
	if lock.PID == k.lockPID && time.Since(k.asked) < time.Minute {
		return
	}
	st, err := h.state(bin)
	k.asked, k.lockPID = time.Now(), lock.PID
	if err != nil {
		return
	}
	gw := h.gw()
	if gw == "" {
		return
	}
	m, _ := h.readMark()
	port := m.Port
	if st.Running {
		why := h.stale(bin, st, m, gw)
		// a session running in it would be cut off; a service would start
		// it again without the variable
		if why == "" || !st.idle() || st.kept() {
			if why == "" && h.ready != nil {
				// its way to the gateway, gone with a restart of WSL's VM
				// that the daemon came back from (or moved to Windows'
				// address there now)
				if err := h.ready(); err != nil {
					log.Printf("%s (%s): %v", scienceName, h.id, err)
				}
			}
			return
		}
		cut := time.Now().Add(-time.Hour)
		k.retook = slices.DeleteFunc(k.retook, func(t time.Time) bool { return t.Before(cut) })
		if len(k.retook) >= scienceRetakes {
			return
		}
		k.retook = append(k.retook, time.Now())
		log.Printf("%s (%s): starting its daemon on magpie's gateway again: %s", scienceName, h.id, why)
		if out, err := h.run(bin, "", "stop"); err != nil {
			log.Printf("%s (%s): claude-science stop: %v %s", scienceName, h.id, err, strings.TrimSpace(string(out)))
			return
		}
		port = st.Port
	}
	st, err = h.serve(bin, gw, port)
	if err != nil {
		log.Printf("%s (%s): starting its daemon on magpie's gateway: %v", scienceName, h.id, err)
		return
	}
	k.lockPID = st.PID
	if err := h.writeMark(scienceMark{URL: gw, PID: st.PID, Port: st.Port}); err != nil {
		log.Printf("%s (%s): %v", scienceName, h.id, err)
	}
}

// ScienceLaunch is the command that starts the daemon at bin on the
// gateway at gw, in the shell of this system.
func ScienceLaunch(bin, gw string) string {
	if runtime.GOOS == "windows" {
		return `& '` + strings.ReplaceAll(bin, "'", "''") + `' stop; $env:` + scienceVar + `="` + gw + `"; & '` + strings.ReplaceAll(bin, "'", "''") + `' serve --detached`
	}
	q := "'" + strings.ReplaceAll(bin, "'", `'\''`) + "'"
	return q + " stop; " + scienceVar + "=" + gw + " " + q + " serve --detached"
}

func claudeScience() *Agent { return scienceAgent(scienceHere()) }

// scienceAgent is the row of h's Claude Science.
func scienceAgent(h *scienceHost) *Agent {
	return &Agent{
		ID: h.id, Name: scienceName, Icon: "claude-color", Aliases: []string{"operon", "science"},
		// its picker lists the gateway's /v1/models as it is shown them
		// (gateway/science.go), which the row's Models button picks
		ListsModels: true,
		detect:      func() bool { return h.bin() != "" },
		Launch: func() string {
			if bin := h.bin(); bin != "" && h.wired() && h.id == ScienceID {
				return ScienceLaunch(bin, h.gw())
			}
			return ""
		},
		Fields: []Field{{
			Key: "provider", Label: "provider",
			Get: func() string {
				if h.wired() {
					return magpieID
				}
				return ""
			},
			Set: func(v string) error { return h.on(v != "") },
			Options: func(map[string]string) []Option {
				return []Option{{Value: magpieID, Label: "magpie", Icon: "magpie",
					Note: "magpie restarts its daemon with ANTHROPIC_BASE_URL set to the gateway; a session running in it is cut off"}}
			},
		}},
		Check: h.check,
		Notice: func() string {
			if !h.wired() {
				return ""
			}
			return noticeScience.say("agent", scienceName)
		},
	}
}

// what Claude Science says after a change (notice.go)
var noticeScience = newNotice("{agent}'s daemon runs on magpie's gateway: open {agent} again (reload its window if it is open). It still needs you signed in with your Claude account, which magpie never sends on; pick a model of magpie's in its model menu.")
