package tuitools

import "github.com/yetone/magpie/internal/appdir"

// mkdirTemp makes the bridge's folder, the user's alone wherever their
// temporary folder is.
func mkdirTemp(pattern string) (string, error) { return appdir.MkdirTemp("", pattern) }
