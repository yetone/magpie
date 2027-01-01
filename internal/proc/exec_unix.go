//go:build !(darwin && cgo)

package proc

import "syscall"

// Exec runs the program at path in this process's place; it returns only
// when that failed, and this program then runs on. What syscall.Exec can
// wait on for good (exec_darwin.go) is a Mac's alone, and takes C code
// calling Go. Windows has no such thing, and it always fails there.
func Exec(path string, argv, env []string) error {
	return syscall.Exec(path, argv, env)
}
