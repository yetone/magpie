//go:build linux && cgo && (amd64 || arm64)

package levelzero

// zeCall calls the Level Zero function at fn with up to six arguments and
// returns its ze_result_t. A pointer converted to uintptr in the call is
// kept alive and on the heap until it returns, as with Windows'
// syscall.SyscallN; it is in a file of its own so cgo's rewriting can't
// drop the directive.
//
//go:uintptrescapes
func zeCall(fn uintptr, a ...uintptr) uint32 {
	var v [6]uintptr
	if len(a) > len(v) {
		panic("levelzero: a Level Zero call with more than six arguments")
	}
	copy(v[:], a)
	return cCall(fn, &v)
}
