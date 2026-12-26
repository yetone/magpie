//go:build !windows

package tuitools

import "os"

// mkdirTemp makes the bridge's folder, the user's alone as os makes it. It
// isn't appdir's here, which is this same call and would have the small
// helper program link appdir and what that reads.
func mkdirTemp(pattern string) (string, error) { return os.MkdirTemp("", pattern) }
