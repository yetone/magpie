package testenv

import (
	"path/filepath"
	"strings"
	"testing"
)

// LoginShell makes $SHELL one whose terminals have the folders path for
// PATH, and whose commands run without a terminal ($SHELL -lc) have hook
// before what they are started with, as macOS's /etc/zprofile puts
// /usr/local/bin. A test that asks the login shell (proc.LoginPath) then
// doesn't run the machine's own. It is written in dir, a folder of the
// test's.
func LoginShell(t testing.TB, dir string, path, hook []string) {
	t.Helper()
	sh := filepath.Join(dir, "login-shell")
	system := "/usr/bin:/bin"
	Program(t, sh, "#!/bin/sh\n"+
		"[ \"$1\" = -lc ] && { PATH='"+strings.Join(append(append([]string{}, hook...), ""), ":")+"'\"$PATH\"; export PATH; eval \"$2\"; exit; }\n"+
		"PATH='"+strings.Join(append(append([]string{}, path...), system), ":")+"'; export PATH\neval \"$2\"\n")
	t.Setenv("SHELL", sh)
}
