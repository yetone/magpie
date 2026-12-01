package library

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// The tests run in a home of their own, never the user's real files, with
// a temp dir of their own: what they leave in it is theirs, and a skill's
// download left there fails the run (#2321).
func TestMain(m *testing.M) {
	// started as magpie's own image, browser, memory or artifacts server
	// (Args mcp image, mcp browser, mcp memory, mcp artifacts): the fake
	// server, for the hub to take it for that one
	if len(os.Args) >= 3 && os.Args[1] == "mcp" && (os.Args[2] == "image" || os.Args[2] == "browser" || os.Args[2] == "memory" || os.Args[2] == "artifacts") {
		os.Args = []string{os.Args[0], "-test.run=^TestFakeMCPServer$"}
	}
	noTestLog()
	if os.Getenv(testenv.Marker) != "" {
		testenv.Main(m) // started again by a test: in its temp dir already
	}
	tmp, err := os.MkdirTemp("", "magpie-library-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, k := range []string{"TMPDIR", "TMP", "TEMP"} { // TMP, TEMP: Windows'
		os.Setenv(k, tmp)
	}
	// Codex given its servers by their commands, as the tests expect;
	// mcp_run_test.go turns it on
	runOn = false
	code := testenv.Run(m)
	forgetProbes()
	if left := leftDownloads(tmp); len(left) > 0 && code == 0 {
		fmt.Fprintf(os.Stderr, "library: the tests left %d skill downloads in the temp dir: %s\n", len(left), strings.Join(left, ", "))
		code = 1
	}
	os.RemoveAll(tmp)
	os.Exit(code)
}

// noTestLog keeps the tests from writing go test's test log: every path
// they stat or open, which go test reads back after the binary exits to
// key a cached result. These tests stat paths in their temp homes tens of
// millions of times (32.3M lines, 2.7 GB on mica on 12-01), and go test
// holds the whole log in memory and resolves each line's symlinks before
// it prints this package's line or any after it. On mica that took 426s
// after a 353s run, with the go command at 6.8 GB; on a 7 GB macOS CI
// runner it took the 1/3 shard to its 45 minute cap with nothing printed
// (#8401). A cache hit read the same log (326s), so it was no faster than
// running the tests without one (204s). Without the log go test doesn't
// cache the package, as with -count=1.
func noTestLog() {
	flag.Parse()
	flag.Set("test.testlogfile", "")
}

// forgetProbes ends every cached probe, as its expiry would.
func forgetProbes() {
	probes.Lock()
	m := probes.m
	probes.m = map[string]*probeEntry{}
	probes.Unlock()
	for _, e := range m {
		e.timer.Stop()
		os.RemoveAll(e.tmp)
	}
}

func leftDownloads(dir string) []string {
	got, _ := filepath.Glob(filepath.Join(dir, skillTemp+"*"))
	for i, p := range got {
		got[i] = filepath.Base(p)
	}
	return got
}

// The tests leave go test no test log to read (#8401): a cacheable
// `go test ./internal/library` passes -test.testlogfile, and noTestLog
// takes it back before the tests start.
func TestNoTestLog(t *testing.T) {
	if f := flag.Lookup("test.testlogfile"); f.Value.String() != "" {
		t.Fatalf("the tests write go test's test log: -test.testlogfile=%v", f.Value)
	}
}
