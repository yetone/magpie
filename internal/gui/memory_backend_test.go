package gui

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/testenv"
)

// webMemoryEnv starts the test binary again as a headless magpie web
// (webMemoryChild), in a home of its own.
const webMemoryEnv = "MAGPIE_TEST_WEB_MEMORY"

// magpie web, magpie serve --web and Docker's web run StartWeb without the
// app, and kept no memory before: nothing read from conversations, no
// nightly tidy, no retention and no reading for search by meaning
// (#7399). StartWeb in a home of its own now applies retention, a
// candidate left past memory.Keep archived, puts in use an import an
// older magpie left To review (ApocalypseYun on X), and its memory
// workers end when it is closed, as the app's do when it quits.
func TestWebBackendKeepsMemory(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	cmd := exec.Command(self, "-test.run=^$")
	// Let the child bind an ephemeral port itself. Picking one here, closing
	// it, and passing its number leaves a gap in which another process can
	// take it and answer the post-Close check.
	cmd.Env = append(os.Environ(),
		webMemoryEnv+"=1",
		"MAGPIE_ADDR=127.0.0.1:0",
		"HOME="+home, "USERPROFILE="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_CACHE_HOME="+filepath.Join(home, ".cache"),
		"XDG_DATA_HOME="+filepath.Join(home, ".local", "share"),
		"XDG_STATE_HOME="+filepath.Join(home, ".local", "state"),
		"APPDATA="+filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA="+filepath.Join(home, "AppData", "Local"),
	)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "web memory: ok") {
		t.Fatalf("magpie web kept no memory: %v\n%s", err, out)
	}
}

// webMemoryChild is TestWebBackendKeepsMemory's magpie web: a candidate
// read from a conversation long ago, StartWeb, and the candidate archived
// by retention; then Close, and the memory workers gone. Its exit code is
// the result.
func webMemoryChild() int {
	testenv.Offline()
	MemoryFirst = time.Millisecond
	fail := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "web memory: "+format+"\n", a...)
		return 1
	}
	withinTemp := func(path string) bool {
		path, tmp := filepath.Clean(path), filepath.Clean(os.TempDir())
		return path == tmp || strings.HasPrefix(path, tmp+string(os.PathSeparator))
	}
	for _, v := range []string{"HOME", "XDG_CONFIG_HOME", "APPDATA"} {
		if os.Getenv(v) != "" && !withinTemp(os.Getenv(v)) {
			return fail("%s=%q is outside the temporary folder", v, os.Getenv(v))
		}
	}
	if err := os.MkdirAll(memory.Dir(), 0o755); err != nil {
		return fail("%v", err)
	}
	long := time.Now().Add(-2 * memory.Keep).UTC().Format(time.RFC3339)
	seed := "---\nkind: preference\nstatus: candidate\norigin: inferred\ncreated: " + long + "\nupdated: " + long +
		"\n---\n\nThe user prefers tabs.\n"
	if err := os.WriteFile(filepath.Join(memory.Dir(), "tabs.md"), []byte(seed), 0o644); err != nil {
		return fail("%v", err)
	}
	imp := "---\nkind: fact\nstatus: candidate\norigin: imported\ncreated: " + long + "\nupdated: " + long +
		"\n---\n\nBuilds with make.\n"
	if err := os.WriteFile(filepath.Join(memory.Dir(), "m_cm1.md"), []byte(imp), 0o644); err != nil {
		return fail("%v", err)
	}
	if m, err := memory.Get("tabs"); err != nil || m.Status != memory.Candidate {
		return fail("the candidate wasn't seeded: %+v %v", m, err)
	}
	if m, err := memory.Get("m_cm1"); err != nil || !memory.Waiting(m) {
		return fail("the import wasn't seeded: %+v %v", m, err)
	}
	w, err := StartWeb("127.0.0.1:0", "test")
	if err != nil {
		return fail("StartWeb: %v", err)
	}
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		m, err := memory.Get("tabs")
		cm, cmErr := memory.Get("m_cm1")
		if err == nil && m.Status == memory.Archived && cmErr == nil && cm.Status == memory.Active {
			break
		}
		if time.Now().After(deadline) {
			w.Close()
			return fail("a minute after StartWeb, the candidate past retention is %+v, the import %+v", m, cm)
		}
	}
	// The gateway's actual address, once :0 has become its port.
	var addr string
	for deadline := time.Now().Add(5 * time.Second); addr == ""; time.Sleep(20 * time.Millisecond) {
		if gw := ServedGateway(); gw != nil {
			addr = gw.Addr()
		}
		if time.Now().After(deadline) {
			w.Close()
			return fail("the gateway never listened")
		}
	}
	w.Close()
	select {
	case <-memoryKept:
	case <-time.After(time.Minute):
		return fail("a minute after Close, the memory workers still run")
	}
	if _, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		return fail("the gateway still answers after Close")
	}
	fmt.Println("web memory: ok")
	return 0
}
