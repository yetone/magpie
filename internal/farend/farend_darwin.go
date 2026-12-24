//go:build darwin && cgo

package farend

/*
#cgo LDFLAGS: -framework CoreFoundation -framework Security
#include <errno.h>
#include <libproc.h>
#include <stdlib.h>
#include <string.h>
#include <sys/proc_info.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <unistd.h>
#include <mach/message.h>
#include <CoreFoundation/CoreFoundation.h>
#include <Security/Security.h>

enum { feOK, feNobody, feNotIt, feHandedOver, feByAddress, feFailed };

static int feToken(int fd, audit_token_t *t) {
	socklen_t n = sizeof *t;
	return getsockopt(fd, SOL_LOCAL, LOCAL_PEERTOKEN, t, &n) == 0 && n == sizeof *t;
}

// feMade says fd is one of a pair that the program pid runs made: feOK,
// feByAddress when one end was bound to an address, feHandedOver when pid was
// started with its end, feNobody when pid has none or it can't be told.
static int feMade(int fd, pid_t pid) {
	struct socket_fdinfo mine, si;
	if (proc_pidfdinfo(getpid(), fd, PROC_PIDFDSOCKETINFO, &mine, sizeof mine) != sizeof mine || mine.psi.soi_kind != SOCKINFO_UN) return feNobody;
	uint64_t far = mine.psi.soi_proto.pri_un.unsi_conn_so;
	if (far == 0) return feNobody;
	// socketpair names neither end; whoever listens has a name, which the
	// end accepted there has as well
	if (mine.psi.soi_proto.pri_un.unsi_addr.ua_sun.sun_len != 0 || mine.psi.soi_proto.pri_un.unsi_caddr.ua_sun.sun_len != 0) return feByAddress;
	int size = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, NULL, 0);
	if (size <= 0) return feNobody;
	size += 64 * (int)sizeof(struct proc_fdinfo); // some more may be opened meanwhile
	struct proc_fdinfo *fds = malloc(size);
	if (fds == NULL) return feNobody;
	int got = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, fds, size), made = feNobody;
	for (int i = 0; i < got / (int)sizeof *fds; i++) {
		if (fds[i].proc_fdtype != PROX_FDTYPE_SOCKET) continue;
		if (proc_pidfdinfo(pid, fds[i].proc_fd, PROC_PIDFDSOCKETINFO, &si, sizeof si) != sizeof si) continue;
		if (si.psi.soi_so != far) continue;
		if (!(si.pfi.fi_status & PROC_FP_CLEXEC)) { made = feHandedOver; break; }
		made = feOK;
	}
	free(fds);
	return made;
}

// feHard says the code runs under the hardened runtime, with no debugger let
// in: nobody but who signed it put code into it.
static int feHard(SecCodeRef code) {
	enum { getTaskAllow = 0x4, runtime = 0x10000, debugged = 0x10000000 }; // CS_* of the kernel's cs_blobs.h
	CFDictionaryRef info = NULL;
	SInt64 st = 0;
	int hard = 0;
	if (SecCodeCopySigningInformation((SecStaticCodeRef)code, kSecCSDynamicInformation, &info) == errSecSuccess) {
		CFNumberRef n = CFDictionaryGetValue(info, kSecCodeInfoStatus);
		hard = n != NULL && CFNumberGetValue(n, kCFNumberSInt64Type, &st) && (st & (getTaskAllow | runtime | debugged)) == runtime;
	}
	if (info) CFRelease(info);
	return hard;
}

static int feCheck(int fd, const char *want, int *pid, char *path, int size, int *hard, int *status) {
	audit_token_t t, after;
	*status = *hard = 0;
	if (!feToken(fd, &t)) { *status = errno; return feNobody; }
	*pid = (int)t.val[5];
	if (*pid <= 0 || *pid == getpid()) return feNobody;
	int res = feFailed;
	CFDataRef data = CFDataCreate(NULL, (const UInt8 *)&t, sizeof t);
	const void *k = kSecGuestAttributeAudit, *v = data;
	CFDictionaryRef by = CFDictionaryCreate(NULL, &k, &v, 1, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFStringRef text = CFStringCreateWithCString(NULL, want, kCFStringEncodingUTF8);
	SecRequirementRef req = NULL;
	SecCodeRef code = NULL;
	OSStatus e;
	if (text == NULL || (e = SecRequirementCreateWithString(text, kSecCSDefaultFlags, &req)) != errSecSuccess) { *status = text ? e : 0; goto out; }
	if ((e = SecCodeCopyGuestWithAttributes(NULL, by, kSecCSDefaultFlags, &code)) != errSecSuccess) { *status = e; res = feNotIt; goto out; }
	if ((e = SecCodeCheckValidity(code, kSecCSDefaultFlags, req)) != errSecSuccess) { *status = e; res = feNotIt; goto out; }
	if (proc_pidpath_audittoken(&t, path, size) <= 0) { *status = errno; goto out; }
	*hard = feHard(code);
	if ((res = feMade(fd, *pid)) != feOK) goto out;
	// the same process still, all that time
	if (!feToken(fd, &after) || memcmp(&t, &after, sizeof t) != 0) { res = feNobody; goto out; }
out:
	if (code) CFRelease(code);
	if (req) CFRelease(req);
	if (text) CFRelease(text);
	CFRelease(by);
	CFRelease(data);
	return res;
}

// feTeam writes the team that signed this process's program, "" for none.
static void feTeam(char *buf, int size) {
	buf[0] = 0;
	SecCodeRef self = NULL;
	SecStaticCodeRef file = NULL;
	CFDictionaryRef info = NULL;
	if (SecCodeCopySelf(kSecCSDefaultFlags, &self) == errSecSuccess && SecCodeCopyStaticCode(self, kSecCSDefaultFlags, &file) == errSecSuccess &&
		SecCodeCopySigningInformation(file, kSecCSSigningInformation, &info) == errSecSuccess) {
		CFStringRef team = CFDictionaryGetValue(info, kSecCodeInfoTeamIdentifier);
		if (team != NULL && !CFStringGetCString(team, buf, size, kCFStringEncodingUTF8)) buf[0] = 0;
	}
	if (info) CFRelease(info);
	if (file) CFRelease(file);
	if (self) CFRelease(self);
}
*/
import "C"

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// Check is the process at the other end of the Unix socket fd, once its
// program meets requirement (a code signing requirement, as csreq has it)
// and made the pair of sockets that fd is one of.
func Check(fd int, requirement string) (Far, error) {
	want := C.CString(requirement)
	defer C.free(unsafe.Pointer(want))
	path := (*C.char)(C.calloc(1, C.PROC_PIDPATHINFO_MAXSIZE))
	defer C.free(unsafe.Pointer(path))
	var pid, hard, status C.int
	res := C.feCheck(C.int(fd), want, &pid, path, C.PROC_PIDPATHINFO_MAXSIZE, &hard, &status)
	far := Far{PID: int(pid), Path: C.GoString(path), Hardened: hard != 0}
	switch res {
	case C.feOK:
		return far, nil
	case C.feNobody:
		return far, ErrNobody
	case C.feNotIt:
		return far, fmt.Errorf("%w (%d)", ErrNotIt, int(status))
	case C.feHandedOver:
		return far, ErrHandedOver
	case C.feByAddress:
		return far, ErrByAddress
	}
	return far, fmt.Errorf("who is at the other end can't be told (%d)", int(status))
}

// Pair is two connected sockets for Check to look at: ours stays with this
// process, theirs is given to the one it starts, and closed here then.
func Pair() (ours, theirs *os.File, err error) {
	syscall.ForkLock.RLock() // no child of Go's is started between these
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err == nil {
		syscall.CloseOnExec(fds[0])
		syscall.CloseOnExec(fds[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, nil, os.NewSyscallError("socketpair", err)
	}
	// closing ours ends a read that waits on it
	if err := syscall.SetNonblock(fds[0], true); err != nil {
		syscall.Close(fds[0])
		syscall.Close(fds[1])
		return nil, nil, os.NewSyscallError("setnonblock", err)
	}
	return os.NewFile(uintptr(fds[0]), "ours"), os.NewFile(uintptr(fds[1]), "theirs"), nil
}

// Team is the Apple developer team that signed this process's own program,
// "" when none did.
func Team() string {
	buf := (*C.char)(C.calloc(1, 256))
	defer C.free(unsafe.Pointer(buf))
	C.feTeam(buf, 256)
	return C.GoString(buf)
}
