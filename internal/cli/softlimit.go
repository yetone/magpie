package cli

import (
	"log"
	"os"
	"runtime"
	"runtime/debug"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

// softMemoryLimit gives `magpie serve` and `magpie web` a soft memory limit
// (debug.SetMemoryLimit): a quarter of the memory the process may use,
// softLimitFloor at least. Under it Go collects sooner as the heap nears
// it; nothing is refused and nothing exits. Go's default has none: on a
// 2 GiB server ten Codex turns of 8 MB histories at once took `magpie
// serve` to ~470 MiB and `magpie web` to ~350-390 MiB, beside the Codex
// CLIs on the same box, and the kernel killed magpie (KoiLx0 on X). A
// GOMEMLIMIT in the environment is the user's and is kept; a memory not
// known sets none. It writes one line saying which.
func softMemoryLimit() {
	limit, line := softLimitFor(os.Getenv("GOMEMLIMIT"), usableMemory)
	if limit > 0 {
		debug.SetMemoryLimit(limit)
	}
	// Scale the gateway's in-memory previous_response_id cache against the
	// effective Go memory limit (whether set here or via GOMEMLIMIT) so
	// cached turns cannot push the live heap past the soft limit (#10952).
	gateway.SyncPrevResponseCap()
	log.Print(line)
}

// softLimitFloor is the least soft limit, however small the machine: a
// limit near the live heap of a gateway at rest has Go collecting all the
// time for no gain.
const softLimitFloor = 256 << 20

// softLimitFor is the limit softMemoryLimit sets, 0 for none, and its log
// line, for the GOMEMLIMIT the environment holds and the memory usable
// says the process may use.
func softLimitFor(env string, usable func() (int64, string)) (int64, string) {
	if env != "" {
		return 0, fmt.Sprintf("magpie: memory limit GOMEMLIMIT=%s, the environment's", env)
	}
	n, why := usable()
	if n <= 0 {
		return 0, "magpie: no soft memory limit: the memory this computer has isn't known"
	}
	limit := max(n/4, softLimitFloor)
	return limit, fmt.Sprintf("magpie: soft memory limit %d MiB, a quarter of %d MiB (%s); GOMEMLIMIT sets another", limit>>20, n>>20, why)
}

// usableMemory is the memory this process may use, and where that is
// said: on Linux the least of MemTotal and its cgroup's limits
// (proc.MemLimit, a container's or a systemd unit's), elsewhere the
// computer's memory; 0 when neither is known.
var usableMemory = func() (int64, string) {
	return usableMemoryOn(runtime.GOOS, proc.MemLimit, proc.MemTotal)
}

// usableMemoryOn is usableMemory on goos, with its readers.
func usableMemoryOn(goos string, limit func() (int64, string), total func() int64) (int64, string) {
	if n, why := limit(); n > 0 {
		return n, why
	}
	// Linux's MemTotal is read by limit already: what it couldn't read,
	// the computer's memory doesn't stand in for
	if goos == "linux" {
		return 0, ""
	}
	if n := total(); n > 0 {
		return n, "the computer's memory"
	}
	return 0, ""
}
