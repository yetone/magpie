//go:build darwin && cgo

package proc

/*
#include <errno.h>
#include <stdlib.h>
#include <sys/resource.h>
#include <unistd.h>

// startFiles is the open files limit magpie was started with, read before
// Go's runtime raises the soft one to the hard one.
static struct rlimit startFiles;
static int startFilesRead;

__attribute__((constructor)) static void magpie_read_start_files(void) {
	startFilesRead = getrlimit(RLIMIT_NOFILE, &startFiles) == 0;
}

static int magpie_exec(const char *path, char *const argv[], char *const envp[]) {
	struct rlimit files;
	int limited = startFilesRead && getrlimit(RLIMIT_NOFILE, &files) == 0 &&
		setrlimit(RLIMIT_NOFILE, &startFiles) == 0;
	execve(path, argv, envp);
	int err = errno;
	if (limited) setrlimit(RLIMIT_NOFILE, &files);
	return err;
}
*/
import "C"

import (
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// Exec runs the program at path in this process's place, as syscall.Exec
// does; it returns only when that failed, and this program then runs on.
//
// syscall.Exec can wait for good on a Mac. Go preempts a goroutine with a
// SIGURG to its thread and counts the ones sent, and before an exec it
// spins until each has arrived (runtime's syscall_runtime_BeforeExec).
// macOS refuses a signal to a thread of a dispatch queue, where FSEvents and
// the like call magpie; Go counts that one too, and it never arrives. One
// goroutine preempted there once, and the next exec spins holding the lock
// every other preemption needs: nothing in the process runs again, not even
// its SIGTERM handler (#6244). So the exec is made from C, past that wait.
//
// Go waits because of a bug in macOS, there from 10.14 to 27 at least: a
// signal on its way to another thread as the program is replaced can end
// the new one with SIGILL (golang/go#41702). With one P such a signal goes
// only to a goroutine that has kept it for 10ms, where a garbage collection
// on several sends them all the time. In a storm of those a plain execve
// died within 400 tries, and one made this way twice in some 45,000
// (TestExecUnderPreemption).
//
// The open files limit goes back to what magpie was started with, as
// syscall.Exec puts it back.
func Exec(path string, argv, env []string) error {
	for _, ss := range [][]string{{path}, argv, env} {
		for _, s := range ss {
			if strings.IndexByte(s, 0) >= 0 {
				return syscall.EINVAL
			}
		}
	}
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	args, freeArgs := cStrings(argv)
	defer freeArgs()
	envp, freeEnv := cStrings(env)
	defer freeEnv()
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	return syscall.Errno(C.magpie_exec(p, args, envp))
}
