package proc

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Looking a command up on PATH stats every candidate name in every PATH
// folder: on Windows 47 folders × PATHEXT's 11 extensions took 111ms for
// one that isn't there, and the pages asked once per known agent (59) and
// once per Pi session (297) on every request, so every page's first load
// took seconds and Sessions half a minute (#1771). LookPath and FindTool
// keep their answers while the folders they look in are unchanged: a tool
// installed or removed changes its folder's modification time, a changed
// PATH is another key, and Forget (the Agents page's refresh) looks again
// at once.

// lookFresh is how long the folders' stamp is trusted before it is taken
// again; within it an answer kept is given without a stat.
const lookFresh = 2 * time.Second

// lookSettle is how long after a folder changed its modification time is
// trusted to show the next change. The clocks that stamp a folder are
// coarse: Linux's ticks every few milliseconds and Windows's every 15.6ms, so
// a tool installed in the same tick as the change before it leaves the
// folder's time as it was, and a stamp taken between the two would keep the
// first answer until something else changed the folder. A stamp naming a
// folder changed within lookSettle is taken again at the next lookup, and
// nothing looked up under it is kept (git treats its "racy" index entries
// the same way).
// shortcut: filesystems with timestamp ticks over 100ms need a longer window.
const lookSettle = 100 * time.Millisecond

// lookNow lets the same-tick regression hold the clock still.
var lookNow = time.Now

// lookFreshInTests is lookFresh in a test binary testenv isolated: none,
// so a test that installs a tool finds it at once, unless a test says.
var lookFreshInTests time.Duration

var looks struct {
	sync.Mutex
	gen     int
	env     string // PATH and PATHEXT the stamp was taken with
	stamp   string
	checked time.Time
	m       map[string]lookAnswer
	held    int       // Steady calls running
	heldAt  time.Time // when the latest of them began
}

type lookAnswer struct {
	path string
	err  error
}

// LookPath is exec.LookPath, with a version manager's wrapper script found
// there given as the program it runs (Unwrap). Where it is on PATH is kept
// while the PATH folders are unchanged (Look); Unwrap keeps its own answer
// by the script's size and time.
func LookPath(name string) (string, error) {
	p, err := Look(name)
	if err != nil {
		return p, err
	}
	return Unwrap(name, p), nil
}

// Look is exec.LookPath as it is, a wrapper script given as itself, the
// answer kept while the PATH folders are unchanged.
func Look(name string) (string, error) {
	a := looked("look\x00"+name, func() lookAnswer {
		p, err := lookPath(name)
		return lookAnswer{p, err}
	})
	return a.path, a.err
}

// Forget drops every answer kept by LookPath and FindTool, so the next
// asks again: the reader asked to look for agents again.
func Forget() {
	looks.Lock()
	looks.m, looks.env, looks.stamp, looks.checked = nil, "", "", time.Time{}
	looks.gen++
	looks.Unlock()
	forgetListings()
}

// looked is the answer kept for key, or ask's, kept.
func looked(key string, ask func() lookAnswer) lookAnswer {
	env := os.Getenv("PATH") + "\x00" + os.Getenv("PATHEXT")
	looks.Lock()
	if looks.env != env || looks.checked.IsZero() || time.Since(looks.checked) >= lookWindow() && !steadied() {
		looks.Unlock()
		stamp, settled := lookStamp() // a few stats, not under the lock
		looks.Lock()
		if !settled {
			stamp = "" // keeps nothing; the zero checked takes it again next time
		}
		if stamp != looks.stamp || stamp == "" {
			looks.m, looks.stamp = nil, stamp
		}
		looks.env, looks.checked = env, time.Now()
		if !settled {
			looks.checked = time.Time{}
		}
	}
	if a, ok := looks.m[key]; ok {
		looks.Unlock()
		return a
	}
	gen, stamp := looks.gen, looks.stamp
	looks.Unlock()
	a := ask()
	looks.Lock()
	// an answer asked across a Forget or a change of the folders, or under
	// a stamp not settled, isn't kept
	if looks.gen == gen && looks.stamp == stamp && stamp != "" {
		if looks.m == nil {
			looks.m = map[string]lookAnswer{}
		}
		looks.m[key] = a
	}
	looks.Unlock()
	return a
}

// Steady runs f with the folders' stamp taken once for every look in it:
// a stamp taken since f began answers them, past lookFresh too. A pass
// over every known agent looks for each one's command twice, and in a test
// binary (lookFreshInTests) each look stats every PATH folder and the user
// tool folders again and reads ~/.npmrc and nvm's, fnm's and mise's
// folders. internal/library's tests did that ~680k times, ~60M lines in
// the test log go test reads twice after the run: 776s for 267s of tests
// on mote, 2008s for 297s on macOS CI (#6903). Steady holds for every
// goroutine, as lookFresh does in the app: while f runs, a command looked
// for since its first look and installed after keeps its miss.
func Steady(f func()) {
	looks.Lock()
	looks.held++
	looks.heldAt = time.Now()
	looks.Unlock()
	defer func() {
		looks.Lock()
		looks.held--
		looks.Unlock()
	}()
	f()
}

// steadied is whether a Steady running lets the stamp taken at
// looks.checked answer; looks is locked.
func steadied() bool {
	return looks.held > 0 && !looks.checked.Before(looks.heldAt)
}

// lookWindow is lookFresh, or lookFreshInTests in a test binary.
func lookWindow() time.Duration {
	if Isolated() {
		return lookFreshInTests
	}
	return lookFresh
}

// lookStamp names what the answers depend on: PATH, PATHEXT, and each
// folder looked in with its modification time. It isn't settled while a
// folder changed within lookSettle. A time ahead of the clock is settled:
// the next change sets it to now, which the stamp tells apart.
func lookStamp() (string, bool) {
	now, settled := lookNow(), true
	var b strings.Builder
	b.WriteString(os.Getenv("PATH"))
	b.WriteByte(0)
	b.WriteString(os.Getenv("PATHEXT"))
	dirs := filepath.SplitList(os.Getenv("PATH"))
	dirs = append(append(dirs, findDirs()...), ownDirs("")...)
	hung := hungDirs(dirs)
	for _, d := range dirs {
		if d == "" {
			continue
		}
		b.WriteByte(0)
		b.WriteString(d)
		if hung[d] {
			// not asked (reach.go); the stamp changes once it answers
			b.WriteString("!")
			continue
		}
		if st, err := os.Stat(d); err == nil {
			b.WriteByte('@')
			b.WriteString(strconv.FormatInt(st.ModTime().UnixNano(), 36))
			if d := now.Sub(st.ModTime()); d >= 0 && d < lookSettle {
				settled = false
			}
		}
	}
	return b.String(), settled
}

// findDirs are the folders FindTool looks in after PATH.
func findDirs() []string {
	dirs := UserBinDirs()
	if runtime.GOOS == "windows" {
		dirs = append(dirs, SystemDirs(LoginPath()...)...)
	}
	return dirs
}

// findDirsFor are findDirs for the tool name, and after them the folder its
// own installer puts it in (ownDirs).
func findDirsFor(name string) []string { return append(findDirs(), ownDirs(name)...) }

// ownBins are the folders under the home that an agent's own install script
// puts its command in, and no other (read on 2026-12-25: opencode.ai/install,
// mimo.xiaomi.com/install, code.kimi.com/kimi-code/install.sh and
// ante.run/install.sh; Lody's on 2026-12-31). The script adds the folder to PATH in ~/.bashrc,
// ~/.zshrc or the like, for the terminals opened later: a magpie started
// before that, or whose shell doesn't say its PATH, hasn't it. An agent
// whose script puts or links its command in ~/.local/bin isn't here.
var ownBins = map[string]string{
	"opencode": ".opencode/bin",
	"mimo":     ".mimocode/bin",
	"kimi":     ".kimi-code/bin",
	"ante":     ".ante/bin",
	"lody":     ".lody/rust/bin",
}

// ownDirs are the folders only the tool name is looked for in, and never put
// on a PATH: ownBins' and Pi's own (piBin). For "" those of every such tool.
func ownDirs(name string) []string {
	home, _ := os.UserHomeDir()
	var dirs []string
	if home != "" {
		for tool, d := range ownBins {
			if name == tool || name == "" {
				dirs = append(dirs, filepath.Join(home, d))
			}
		}
	}
	if name == "pi" || name == "" {
		if d := piBin(home); d != "" {
			dirs = append(dirs, d)
		}
	}
	slices.Sort(dirs) // a map's order isn't one: lookStamp names them
	return dirs
}
