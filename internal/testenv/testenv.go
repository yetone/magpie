// Package testenv gives a package's tests a home of their own, on every OS:
// HOME, USERPROFILE (Windows' home), the XDG folders and Windows' APPDATA
// and LOCALAPPDATA all point into one new temporary folder, the agents' own
// variables (agentenv.Vars) are cleared, and the keychain tools and agent
// CLIs on PATH are failing stand-ins, so that no test reads or writes the
// files of the user running it. Setting HOME alone isn't that: on Windows
// Go reads the home from USERPROFILE, and a test then meets the real
// ~/.claude. They are off the network too (Offline). A package uses it from
// its TestMain:
//
//	func TestMain(m *testing.M) { testenv.Main(m) }
//
// and a test that wants a home of its own sets it with SetHome, never
// HOME alone. Only tests import it.
package testenv

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agentenv"
)

const (
	// prefix starts the temporary home's name; Run removes only a folder
	// so named.
	prefix = "magpie-test-home-"
	// Marker holds the temporary home in the environment. A test binary
	// started again by one of its own tests inherits it, and keeps the
	// environment that test gave it (its fixtures) instead of isolating
	// again; a test that hands such a child an environment of its own
	// passes Marker along.
	Marker = "MAGPIE_TEST_SANDBOX"
)

// folderVars are the variables Isolate points into the temporary home.
var folderVars = []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "APPDATA", "LOCALAPPDATA"}

// proxyVars are the machine's proxy variables. net/http reads them once per
// process, at its first routed request, so a test binary that lets them
// stand freezes the machine's proxy into that read: a test that sets its
// own afterwards reads the machine's instead (search's Auto, which follows
// ALL_PROXY alone for that reason), and Offline's refused hosts are carried
// for real by the machine's proxy standing on loopback.
var proxyVars = []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"}

// NoTestLog keeps a package's tests from writing go test's test log, the
// list of every file they stat or open that go test reads back after the
// binary exits, to key a cached result. A package whose tests stat
// millions of paths in their temp homes calls it in its TestMain, before
// the tests run. go test holds that whole log in memory and resolves each
// line's symlinks before it prints the package's line or any after it.
// internal/library's 32.3M lines took 426s after a 353s run on mica, with
// the go command at 6.8 GB, and kept macOS CI's 1/3 shard silent to its
// 45 minute cap (#8401). A cache hit reads the same log again, so it was
// no faster than a run. Without the log go test doesn't cache the
// package, as with -count=1. TestHeavyLogsAreOff lists who calls it.
// A binary started again by one of the tests (Marker set) keeps the flag:
// go test never reads its log, and a test that asks for one reads it
// itself (TestWSLColdPlaceOpensNothing).
func NoTestLog() {
	if os.Getenv(Marker) != "" {
		return
	}
	flag.Parse()
	flag.Set("test.testlogfile", "")
}

// ClearProxy unsets the machine's proxy variables. Isolate calls it before
// the tests run; a package that isolates itself in its own TestMain calls
// it too, before the first request any test makes.
func ClearProxy() {
	for _, k := range proxyVars {
		os.Unsetenv(k)
	}
}

// goCacheVars are the go command's module and build caches. Unless they are
// set, go finds both by the home (go/pkg/mod, and go-build in the user's
// cache folder).
var goCacheVars = []string{"GOMODCACHE", "GOCACHE"}

// KeepGoCaches sets each of goCacheVars that isn't set to the machine's own
// folder, as the go command answers for it. Isolate calls it before the home
// moves; a package that isolates itself in its own TestMain calls it there
// too. A go a test starts (go list, go build, go mod download) otherwise
// fetches the modules, and a toolchain, over the network into the temporary
// home, up to 480 MB each time, and the home then outlives even a run that
// ends well: go writes the module cache read-only, so remove can't. Without
// a go that answers they stay unset.
func KeepGoCaches() {
	unset := slices.DeleteFunc(slices.Clone(goCacheVars), func(k string) bool { return os.Getenv(k) != "" })
	if len(unset) == 0 {
		return
	}
	cmd := exec.Command("go", append([]string{"env"}, unset...)...)
	cmd.Dir = os.TempDir() // in no module: a go.mod's toolchain line makes go fetch that one first
	out, err := cmd.Output()
	dirs := strings.Split(strings.TrimSpace(string(out)), "\n") // a line each
	if err != nil || len(dirs) != len(unset) {
		return
	}
	for i, k := range unset {
		os.Setenv(k, strings.TrimSpace(dirs[i]))
	}
}

// Main runs the package's tests in a home of their own and exits with
// their code.
func Main(m *testing.M) {
	os.Exit(Run(m))
}

// Run is Main for a TestMain with more to set up: it isolates, runs the
// tests and removes the temporary home, and gives the code to exit with.
// It runs no test when the home can't be made safe.
func Run(m *testing.M) int {
	return RunIn(m, nil)
}

// RunIn is Run with setup called on the temporary home before the tests,
// for fixtures that live in it. Both, and a binary one of the tests
// started again, are held off the network first (Offline).
func RunIn(m *testing.M, setup func(home string)) int {
	Offline()
	if home := os.Getenv(Marker); home != "" {
		// started again by one of the tests: keep what it set up
		if err := checkChild(home); err != nil {
			fmt.Fprintln(os.Stderr, "testenv:", err)
			return 1
		}
		if setup != nil {
			setup(home)
		}
		defer RemovePrograms()
		return m.Run()
	}
	home, err := Isolate()
	if err != nil {
		fmt.Fprintln(os.Stderr, "testenv:", err)
		return 1
	}
	defer remove(home)
	defer RemovePrograms()
	if setup != nil {
		setup(home)
	}
	code := m.Run()
	for _, check := range []func() error{eagerHere, docsIndexHere} {
		if err := check(); err != nil {
			fmt.Fprintln(os.Stderr, "testenv:", err)
			return 1
		}
	}
	return code
}

// Isolate points the home and the config, cache and data folders into a
// new temporary folder, clears the agents' variables, puts the stand-ins
// first on PATH and gives the folder. It fails when Go would still
// resolve any of them, or a stand-in's tool, outside that folder. The
// system's config folders ($XDG_CONFIG_DIRS, /etc/xdg when unset), where
// a package keeps its autostart entry (#3372), are one in it too. Go's own
// caches stay the machine's (KeepGoCaches).
func Isolate() (string, error) {
	KeepGoCaches()
	home, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", err
	}
	for k, v := range map[string]string{
		"HOME": home, "USERPROFILE": home,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_CONFIG_DIRS": filepath.Join(home, "etc", "xdg"),
		"XDG_CACHE_HOME":  filepath.Join(home, ".cache"),
		"XDG_DATA_HOME":   filepath.Join(home, ".local", "share"),
		"XDG_STATE_HOME":  filepath.Join(home, ".local", "state"),
		"APPDATA":         filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA":    filepath.Join(home, "AppData", "Local"),
		Marker:            home,
	} {
		if err := os.Setenv(k, v); err != nil {
			return "", err
		}
	}
	for _, k := range append(slices.Clone(agentenv.Vars), agentenv.ClaudeProviders...) {
		if err := os.Unsetenv(k); err != nil {
			return "", err
		}
	}
	ClearProxy()
	if err := os.Unsetenv("MAGPIE_ADDR"); err != nil { // the machine's own magpie's (notLive)
		return "", err
	}
	if err := dropWindowsPath(); err != nil {
		return "", err
	}
	if err := inertTools(home); err != nil {
		return "", err
	}
	for _, name := range tools {
		if p, err := exec.LookPath(name); err != nil || !within(p, home) {
			return "", fmt.Errorf("%s resolves to %q, not the stand-in in %s (%v)", name, p, home, err)
		}
	}
	for name, dir := range map[string]func() (string, error){
		"home": os.UserHomeDir, "config": os.UserConfigDir, "cache": os.UserCacheDir,
	} {
		p, err := dir()
		if err != nil || !within(p, home) {
			return "", fmt.Errorf("the %s folder %q is outside the test home %s (%v)", name, p, home, err)
		}
	}
	return home, nil
}

// checkChild accepts the environment a test gave the binary it started
// again: the sandbox, and every folder variable and agent folder set, lie
// in the temporary folder. On Windows that folder must come from TMP or
// TEMP, since without them Go would take it from USERPROFILE, the very
// thing to check.
func checkChild(home string) error {
	if runtime.GOOS == "windows" && os.Getenv("TMP") == "" && os.Getenv("TEMP") == "" {
		return errors.New("a test started this binary again without TMP or TEMP: pass them along")
	}
	tmp := os.TempDir()
	if !within(home, tmp) {
		return fmt.Errorf("%s is %q, outside the temporary folder %s", Marker, home, tmp)
	}
	vars := append([]string{}, folderVars...)
	for _, k := range agentenv.Vars {
		if !agentenv.NotPaths[k] {
			vars = append(vars, k)
		}
	}
	for _, k := range vars {
		if v := os.Getenv(k); v != "" && !within(v, tmp) {
			return fmt.Errorf("%s is %q, outside the temporary folder %s", k, v, tmp)
		}
	}
	return nil
}

// SetHome makes dir the home for one test, on every OS: HOME, and
// USERPROFILE, which Go reads on Windows.
func SetHome(t testing.TB, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

// tools are the programs a test must never reach for real: the system
// keychains (macOS' security, Linux's secret-tool), which hold the user's
// sign-ins outside any home, the agents' CLIs, and wsl.exe, which opens
// the WSL distros' homes: a home of its own doesn't cover those, and a
// test on Windows listed the real distro's Codex sessions beside its
// fixtures (#4177). A test of the real WSL puts System32 before the
// stand-in itself. qwen's version picks the settings' schema magpie
// writes (1.x's or 0.x's, #6867), so the machine's own qwen would decide
// what a test sees.
var tools = []string{"security", "secret-tool", "claude", "codex", "cursor-agent", "devin", "grok", "kiro-cli", "qwen", "wsl.exe"}

// inertTools puts a failing stand-in for each of tools first on PATH, in
// home/bin. Tests can still put their own fakes before it.
func inertTools(home string) error {
	bin := filepath.Join(home, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		return err
	}
	if err := StandIns(bin, tools); err != nil {
		return err
	}
	return os.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// dropWindowsPath takes Windows' folders off PATH in WSL. WSL's interop
// appends them (/mnt/c/Windows/System32, …\VS Code\bin and the rest)
// over 9P, where a stat takes milliseconds, and a test binary takes the
// PATH folders' stamp again at every look (proc's lookFreshInTests): a
// `magpie <agent> <field>` run looked for each agent's command through
// them, and internal/cli's TestEveryAgentFieldNameWritesNothing ran past
// 40 minutes in the magpie-desktop distro (0.3s without them). They
// also hold the machine's own Windows programs, such as VS Code's `code`
// script, which no Linux test is to find.
func dropWindowsPath() error {
	if runtime.GOOS != "linux" || !inWSL() {
		return nil
	}
	dirs := filepath.SplitList(os.Getenv("PATH"))
	kept := slices.DeleteFunc(slices.Clone(dirs), windowsDrive)
	if len(kept) == len(dirs) {
		return nil
	}
	return os.Setenv("PATH", strings.Join(kept, string(os.PathListSeparator)))
}

// inWSL is whether this Linux runs in WSL, with Windows' interop on.
func inWSL() bool {
	if os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != "" {
		return true
	}
	_, err := os.Stat("/proc/sys/fs/binfmt_misc/WSLInterop")
	return err == nil
}

// windowsDrive is whether dir is on a Windows drive WSL mounts:
// /mnt/<letter> or below it.
func windowsDrive(dir string) bool {
	rest, ok := strings.CutPrefix(dir, "/mnt/")
	if !ok || rest == "" {
		return false
	}
	c := rest[0] | 0x20
	return c >= 'a' && c <= 'z' && (len(rest) == 1 || rest[1] == '/')
}

// StandIns writes a failing program for each name in bin. On macOS each
// is run once now, in the background, so that the check macOS makes of a
// new program's first run (Program) is made while the tests start rather
// than in the first test to reach it, and without holding them up.
// Windows finds a program by PATHEXT and passes over a file with no
// extension, so there each also gets a .bat, which comes before the user's
// own codex.cmd further down PATH: without it the gateway's tests, which
// make their stand-ins here, read the installed Codex's version (#1827,
// EdwinDigital: TestCodexPoolSaysTheClientsVersion saw 0.162.0).
//
// macOS' security answers as a keychain with nothing in it does (exit 44,
// errSecItemNotFound), not as one that couldn't be read: a saved Claude
// account's sign-in is then read from the file beside its item, as Claude
// Code reads it, and a keychain read that failed otherwise is unknown
// (readClaudeDirErr), so an exit 1 left every test's file-held Claude
// accounts unread (#8158). A test of an unreadable keychain writes its
// own security.
func StandIns(bin string, names []string) error {
	for _, name := range names {
		p := filepath.Join(bin, name)
		code := "1"
		if name == "security" {
			code = "44"
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit "+code+"\n"), 0o755); err != nil {
			return err
		}
		if runtime.GOOS == "windows" {
			if err := os.WriteFile(p+".bat", []byte("@exit /b 1\r\n"), 0o755); err != nil {
				return err
			}
		}
		if runtime.GOOS == "darwin" {
			warming.Add(1)
			go func() {
				defer warming.Done()
				// one that never ends is let go: the warm-up only saves a
				// test the wait (#5267)
				if _, err := firstRun(p); err == nil {
					record(p)
				}
			}()
		}
	}
	return nil
}

// Zone sets time.Local for the test, and puts it back after. It first
// waits out the stand-ins' first runs: they os.Stat what ran, which reads
// time.Local, so a test that swaps it while they are under way races them.
// What the package under test leaves running behind a read (ZoneQuiet) is
// waited out too, before each of the two swaps.
func Zone(t testing.TB, loc *time.Location) {
	warming.Wait()
	quiet := func() {
		if ZoneQuiet != nil {
			ZoneQuiet()
		}
	}
	quiet()
	old := time.Local
	time.Local = loc
	t.Cleanup(func() {
		quiet()
		time.Local = old
	})
}

// ZoneQuiet, set by a package's TestMain, waits for the work its code does
// behind a read and that asks the clock: time.Now reads time.Local, so
// Zone's swap races it.
var ZoneQuiet func()

// warming is the stand-ins' first runs under way.
var warming sync.WaitGroup

// within says whether path lies in dir.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// remove deletes the temporary home Isolate made, and nothing else: a
// folder in the temporary folder, named as Isolate names them.
func remove(home string) {
	if filepath.IsAbs(home) && filepath.Dir(home) == filepath.Clean(os.TempDir()) && strings.HasPrefix(filepath.Base(home), prefix) {
		os.RemoveAll(home)
	}
}

// CompactEnv sets the process's environment again to only what it holds
// now. On Unix a variable unset leaves its slot in the environment Go
// keeps, and os.Environ() copies every slot: after a package's earlier
// tests set and cleaned up their variables, one call copied ~25,000 of
// them (401 KB) for 144 live in internal/gui. A test that bounds what a
// call allocates, where the call reads the environment, compacts it first
// (#7032).
func CompactEnv(t testing.TB) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return // Windows' environment is the system's, with no slots kept
	}
	kept := os.Environ()
	os.Clearenv()
	for _, kv := range kept {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			os.Setenv(k, v)
		}
	}
}
