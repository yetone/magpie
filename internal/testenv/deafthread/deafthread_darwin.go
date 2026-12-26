//go:build darwin && cgo

package deafthread

/*
#include <dispatch/dispatch.h>
#include <pthread.h>
#include <signal.h>

extern void deafThreadSpin(void);

static int deafErr;

static void deafRun(void *unused) {
	deafErr = pthread_kill(pthread_self(), 0);
	deafThreadSpin();
}

// deafCall runs deafThreadSpin on a dispatch queue's thread and returns what
// macOS answers to a signal for that thread. (dispatch_sync would run it on
// the caller's own.)
static int deafCall(void) {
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
	"time"
)

var enough atomic.Bool

// deafThreadSpin runs Go code that no call or allocation interrupts, for
// far longer than the 10ms after which Go preempts a goroutine: only a
// signal could stop it, and this thread takes none.
//
//export deafThreadSpin
func deafThreadSpin() {
	for !enough.Load() {
	}
}

// LoseSignal has Go lose one of its preemption signals, as when FSEvents'
// callback is preempted (internal/dirent): sent to a dispatch queue's
// thread, which macOS refuses, and counted as on its way for good. It
// fails where macOS lets such a thread have signals.
func LoseSignal() error {
	enough.Store(false)
	time.AfterFunc(200*time.Millisecond, func() { enough.Store(true) })
	if e := syscall.Errno(C.deafCall()); e != syscall.ENOTSUP {
		return fmt.Errorf("a signal to a dispatch queue's thread: %v, want %v", e, syscall.ENOTSUP)
	}
	return nil
}
