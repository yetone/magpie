package cli

import (
	"fmt"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/testenv"
)

const gib = int64(1) << 30

// A quarter of what the process may use, never under the floor.
func TestSoftLimitIsAQuarter(t *testing.T) {
	for _, c := range []struct {
		usable, want int64
	}{
		{2 * gib, 512 << 20},   // KoiLx0's 2c2g server
		{64 * gib, 16 * gib},   // a big one
		{512 << 20, 256 << 20}, // a small container: the floor
		{128 << 20, 256 << 20},
	} {
		got, line := softLimitFor("", func() (int64, string) { return c.usable, "cgroup /magpie/memory.max" })
		if got != c.want {
			t.Errorf("%d MiB usable: limit %d MiB, want %d MiB", c.usable>>20, got>>20, c.want>>20)
		}
		if !strings.Contains(line, "cgroup /magpie/memory.max") || !strings.Contains(line, "soft memory limit") {
			t.Errorf("the line doesn't say the limit and where it came from: %q", line)
		}
	}
}

// A GOMEMLIMIT the user set is theirs: magpie sets none, and doesn't read
// the memory for one.
func TestSoftLimitKeepsTheUsersGOMEMLIMIT(t *testing.T) {
	read := false
	got, line := softLimitFor("1GiB", func() (int64, string) { read = true; return 2 * gib, "MemTotal" })
	if got != 0 || read {
		t.Errorf("GOMEMLIMIT=1GiB: limit %d, memory read %v; want none set and none read", got, read)
	}
	if !strings.Contains(line, "GOMEMLIMIT=1GiB") {
		t.Errorf("the line doesn't name the user's value: %q", line)
	}
}

// A memory not known is no limit, not a small one.
func TestSoftLimitUnknownSetsNone(t *testing.T) {
	if got, line := softLimitFor("", func() (int64, string) { return 0, "" }); got != 0 || !strings.Contains(line, "no soft memory limit") {
		t.Errorf("memory not known: limit %d, line %q; want none", got, line)
	}
}

// softMemoryLimit sets the limit in the runtime, and leaves the user's
// GOMEMLIMIT alone.
func TestSoftMemoryLimitSetsTheRuntimes(t *testing.T) {
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(math.MaxInt64))
	was := usableMemory
	usableMemory = func() (int64, string) { return 2 * gib, "cgroup /magpie/memory.max" }
	defer func() { usableMemory = was }()

	t.Setenv("GOMEMLIMIT", "")
	softMemoryLimit()
	if got := debug.SetMemoryLimit(-1); got != 512<<20 {
		t.Errorf("on 2 GiB the runtime's limit is %d, want 512 MiB", got)
	}
	if cap := gateway.SyncPrevResponseCap(); cap != 128<<20 {
		t.Errorf("on 2 GiB (512 MiB soft limit) prev cap is %d, want 128 MiB", cap)
	}

	usableMemory = func() (int64, string) { return 1 * gib, "cgroup /memory.max" }
	softMemoryLimit()
	if got := debug.SetMemoryLimit(-1); got != 256<<20 {
		t.Errorf("on 1 GiB the runtime's limit is %d, want 256 MiB", got)
	}
	if cap := gateway.SyncPrevResponseCap(); cap != 64<<20 {
		t.Errorf("on 1 GiB (256 MiB soft limit) prev cap is %d, want 64 MiB", cap)
	}

	debug.SetMemoryLimit(math.MaxInt64)
	t.Setenv("GOMEMLIMIT", "1536MiB")
	softMemoryLimit()
	if got := debug.SetMemoryLimit(-1); got != math.MaxInt64 {
		t.Errorf("with GOMEMLIMIT set the runtime's limit is %d, want it left as it was", got)
	}
	gateway.SyncPrevResponseCap()
}

// fakeRoot writes files under a new root, by their path under it.
func fakeRoot(t *testing.T, files map[string]string) string {
	root := t.TempDir()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// What each system says the process may use: on Linux a cgroup's limit
// (v2 or v1) under MemTotal, elsewhere the computer's memory.
func TestUsableMemoryEachOS(t *testing.T) {
	meminfo := "MemTotal:        8388608 kB\nMemFree:         1024 kB\n"
	total := func() int64 { return 16 * gib }
	for _, c := range []struct {
		name  string
		goos  string
		files map[string]string
		want  int64
		why   string
	}{
		{"cgroup v2 (systemd, Docker)", "linux", map[string]string{
			"proc/meminfo":     meminfo,
			"proc/self/cgroup": "0::/system.slice/magpie.service\n",
			"sys/fs/cgroup/system.slice/magpie.service/memory.max": "2147483648\n",
		}, 2 * gib, "cgroup"},
		{"cgroup v1", "linux", map[string]string{
			"proc/meminfo":     meminfo,
			"proc/self/cgroup": "12:cpu,cpuacct:/docker/abc\n4:memory:/docker/abc\n",
			"sys/fs/cgroup/memory/docker/abc/memory.limit_in_bytes": "2147483648\n",
		}, 2 * gib, "memory.limit_in_bytes"},
		{"cgroup with no limit", "linux", map[string]string{
			"proc/meminfo":                        meminfo,
			"proc/self/cgroup":                    "0::/user.slice\n",
			"sys/fs/cgroup/user.slice/memory.max": "max\n",
		}, 8 * gib, "MemTotal"},
		{"Linux with nothing read", "linux", nil, 0, ""},
		{"macOS", "darwin", nil, 16 * gib, "the computer's memory"},
		{"Windows", "windows", nil, 16 * gib, "the computer's memory"},
	} {
		root := fakeRoot(t, c.files)
		n, why := usableMemoryOn(c.goos, func() (int64, string) { return proc.MemLimitAt(c.goos, root) }, total)
		if n != c.want || !strings.Contains(why, c.why) {
			t.Errorf("%s: %d MiB (%s), want %d MiB (%s)", c.name, n>>20, why, c.want>>20, c.why)
		}
	}
}

// This computer's own reading is known on each system magpie ships for.
func TestUsableMemoryHere(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("no reader on", runtime.GOOS)
	}
	if n, why := usableMemory(); n <= 0 || why == "" {
		t.Errorf("usable memory here: %d (%q)", n, why)
	}
}

// softLimitEnv starts the test binary again as `magpie serve --web` or
// `magpie web` (softLimitChild), on a port already taken so the command
// returns once it set up and failed to listen.
const softLimitEnv = "MAGPIE_CLI_TEST_SOFT_LIMIT"

// Both daemons set the limit when they start, and a GOMEMLIMIT the user
// set is the one the process runs under.
func TestDaemonsSetASoftLimit(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		cmd, env, want string
	}{
		{"serve", "", "limit 536870912"},
		{"web", "", "limit 536870912"},
		{"serve", "700MiB", "limit 734003200"},
		{"web", "700MiB", "limit 734003200"},
	} {
		home := t.TempDir()
		cmd := exec.Command(self, "-test.run=^$")
		cmd.Env = append(os.Environ(),
			softLimitEnv+"="+c.cmd,
			"GOMEMLIMIT="+c.env,
			"HOME="+home, "USERPROFILE="+home,
			"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
			"XDG_CACHE_HOME="+filepath.Join(home, ".cache"),
			"XDG_DATA_HOME="+filepath.Join(home, ".local", "share"),
			"XDG_STATE_HOME="+filepath.Join(home, ".local", "state"),
			"APPDATA="+filepath.Join(home, "AppData", "Roaming"),
			"LOCALAPPDATA="+filepath.Join(home, "AppData", "Local"),
		)
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), c.want) {
			t.Errorf("magpie %s, GOMEMLIMIT=%q: want %q: %v\n%s", c.cmd, c.env, c.want, err, out)
		}
	}
}

// softLimitChild is TestDaemonsSetASoftLimit's daemon, on a computer of
// 2 GiB: it prints the runtime's limit once the command returned.
func softLimitChild(which string) int {
	testenv.Offline()
	usableMemory = func() (int64, string) { return 2 * gib, "a test's 2 GiB" }
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer ln.Close()
	taken := ln.Addr().String()
	switch which {
	case "serve":
		err = serveCmd([]string{"--web=" + taken})
	default:
		err = webCmd([]string{"--no-open", "--addr", taken})
	}
	if err == nil {
		fmt.Fprintln(os.Stderr, "the command listened on a taken port")
		return 1
	}
	fmt.Printf("limit %d\n", debug.SetMemoryLimit(-1))
	return 0
}
