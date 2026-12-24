//go:build darwin && cgo

package agent

/*
#cgo CFLAGS: -Wno-deprecated-declarations
#include <errno.h>
#include <launch.h>
#include <stdlib.h>

// magpie_launch_setenv has launchd set k to v for the apps the user's
// session starts from now on, as launchctl setenv does: 0, or the errno.
static int magpie_launch_setenv(const char *k, const char *v) {
	launch_data_t msg = launch_data_alloc(LAUNCH_DATA_DICTIONARY);
	launch_data_t env = launch_data_alloc(LAUNCH_DATA_DICTIONARY);
	launch_data_t val = launch_data_new_string(v);
	if (msg == NULL || env == NULL || val == NULL) return ENOMEM;
	launch_data_dict_insert(env, val, k);
	launch_data_dict_insert(msg, env, "SetUserEnvironment"); // msg holds both now
	errno = 0;
	launch_data_t resp = launch_msg(msg);
	int err = errno;
	launch_data_free(msg);
	if (resp == NULL) return err != 0 ? err : EIO;
	err = launch_data_get_type(resp) == LAUNCH_DATA_ERRNO ? launch_data_get_errno(resp) : EIO;
	launch_data_free(resp);
	return err;
}
*/
import "C"

import (
	"syscall"
	"unsafe"
)

// launchSetenv is launchctl setenv k v without a command line for v to be
// read from (setSessionEnv).
func launchSetenv(k, v string) error {
	ck, cv := C.CString(k), C.CString(v)
	defer C.free(unsafe.Pointer(ck))
	defer C.free(unsafe.Pointer(cv))
	if e := C.magpie_launch_setenv(ck, cv); e != 0 {
		return syscall.Errno(e)
	}
	return nil
}
