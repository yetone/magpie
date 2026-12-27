//go:build darwin && cgo

package deafthread

/*
#include <dispatch/dispatch.h>
#include <pthread.h>
#include <signal.h>
#include <stdatomic.h>
#include <time.h>

extern void deafThreadSpin(void);

static _Atomic int deafEnough;

static void *deafClock(void *unused) {
	struct timespec t = {0, 200 * 1000 * 1000};
	nanosleep(&t, NULL);
	atomic_store(&deafEnough, 1);
	return NULL;
}

static int *deafFlag(void) { return (int *)&deafEnough; }

static int deafErr;

static void deafRun(void *unused) {
	deafErr = pthread_kill(pthread_self(), 0);
	deafThreadSpin();
}

// deafCall runs deafThreadSpin on a dispatch queue's thread and returns what
// macOS answers to a signal for that thread. (dispatch_sync would run it on
// the caller's own.)
static int deafCall(void) {
	pthread_t clock;
	atomic_store(&deafEnough, 0);
	int e = pthread_create(&clock, NULL, deafClock, NULL);
	if (e != 0) return e;
	pthread_detach(clock);
	dispatch_queue_t q = dispatch_queue_create("magpie.deafthread", DISPATCH_QUEUE_SERIAL);
	dispatch_group_t g = dispatch_group_create();
	dispatch_group_async_f(g, q, NULL, deafRun);
	dispatch_group_wait(g, DISPATCH_TIME_FOREVER);
	dispatch_release(g);
	dispatch_release(q);
	return deafErr;
}
*/
import "C"

import (
	"fmt"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// deafThreadSpin runs Go code that no call or allocation interrupts, for
// far longer than the 10ms after which Go preempts a goroutine: only a
// signal could stop it, and this thread takes none.
//
// What ends it is a thread of C's, never a Go timer: a garbage collection
// that starts meanwhile stops every goroutine and waits for this one, so a
// timer wouldn't fire any more and the two would wait for each other for
// good (TestWebShutdownKeepsClaudeSession on CI, 12-27).
//
//export deafThreadSpin
func deafThreadSpin() {
	enough := (*int32)(unsafe.Pointer(C.deafFlag()))
	for atomic.LoadInt32(enough) == 0 {
	}
}

// LoseSignal has Go lose one of its preemption signals, as when FSEvents'
// callback is preempted (internal/dirent): sent to a dispatch queue's
// thread, which macOS refuses, and counted as on its way for good. It
// fails where macOS lets such a thread have signals.
func LoseSignal() error {
	if e := syscall.Errno(C.deafCall()); e != syscall.ENOTSUP {
		return fmt.Errorf("a signal to a dispatch queue's thread: %v, want %v", e, syscall.ENOTSUP)
	}
	return nil
}
