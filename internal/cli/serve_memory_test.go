package cli

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gui"
	"github.com/yetone/magpie/internal/memory"
	"github.com/yetone/magpie/internal/testenv"
)

// serveMemoryEnv starts the test binary again as `magpie serve`
// (serveMemoryChild), in a home of its own.
const serveMemoryEnv = "MAGPIE_CLI_TEST_SERVE_MEMORY"

// Plain `magpie serve`, Docker's default and the service's, kept no
// memory: what agents saved through its MCP server was never pruned, read
// for search by meaning or tidied, and no conversation was read (#7399).
// It now keeps memory as the app's backend does: a candidate left past
// memory.Keep is archived, and the memory workers end when a SIGTERM
// stops serve.
func TestServeKeepsMemory(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	home := t.TempDir()
	cmd := exec.Command(self, "-test.run=^$")
	cmd.Env = append(os.Environ(),
		serveMemoryEnv+"=1",
		"MAGPIE_DRAIN=0",
		"MAGPIE_ADDR="+addr,
		"HOME="+home, "USERPROFILE="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_CACHE_HOME="+filepath.Join(home, ".cache"),
		"XDG_DATA_HOME="+filepath.Join(home, ".local", "share"),
		"XDG_STATE_HOME="+filepath.Join(home, ".local", "state"),
		"APPDATA="+filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA="+filepath.Join(home, "AppData", "Local"),
	)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "serve memory: ok") {
		t.Fatalf("magpie serve kept no memory: %v\n%s", err, out)
	}
}

// serveMemoryChild is TestServeKeepsMemory's magpie serve: a candidate
// read from a conversation long ago, serve, the candidate archived by
// retention, then what a SIGTERM does to serve, and serve's memory
// workers gone. Its exit code is the result.
func serveMemoryChild() int {
	testenv.Offline()
	version = "0.1.9999"
	gui.MemoryFirst = time.Millisecond
	fail := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "serve memory: "+format+"\n", a...)
		return 1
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
	if m, err := memory.Get("tabs"); err != nil || m.Status != memory.Candidate {
		return fail("the candidate wasn't seeded: %+v %v", m, err)
	}
	served := make(chan error, 1)
	go func() { served <- serve() }()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		if m, err := memory.Get("tabs"); err == nil && m.Status == memory.Archived {
			break
		}
		select {
		case err := <-served:
			return fail("serve ended before keeping memory: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			return fail("a minute after serve started, the candidate past retention is still a candidate")
		}
	}
	// a SIGTERM's stop, without the exit that follows it
	g := exitGateway.Swap(nil)
	if g == nil {
		return fail("serve owns no gateway to stop")
	}
	go func() {
		defer close(g.done)
		g.stop(syscall.SIGTERM)
	}()
	select {
	case err := <-served:
		if err != nil {
			fmt.Fprintln(os.Stderr, "serve:", err)
		}
	case <-time.After(time.Minute):
		return fail("a minute after SIGTERM, serve still runs")
	}
	select {
	case <-serveMemory:
	case <-time.After(time.Minute):
		return fail("a minute after serve stopped, its memory workers still run")
	}
	fmt.Println("serve memory: ok")
	return 0
}
