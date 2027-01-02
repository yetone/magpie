package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/proc"
)

// oddKey is a gateway key a user may give magpie as their own: any printable
// characters but a space. A shell acts on most of these.
const oddKey = `k$(touch${IFS}RAN);touch${IFS}RAN&"'\` + "`id`" + `$HOME%PATH%#|<>*!`

// envLaunches are the commands magpie shows for the user to run that set the
// gateway's address and key, each starting prog, in PowerShell or a POSIX
// shell, with the variable the key goes in.
func envLaunches(gw, key, prog string, powershell bool) map[string][2]string {
	l := newLaunch(agyLaunchDesc(), "/c/settings.json")
	return map[string][2]string{
		"agy":          {"GEMINI_API_KEY", agyLaunchAt(gw, key, "/c/settings.json", "magpie/a/b", powershell)},
		"agy, plugged": {"GEMINI_API_KEY", l.command(gw, key, "magpie/a/b", powershell)},
		"cursor-local": {"CURSOR_LOCAL_AGENT_API_KEY", cursorLocalLaunchIn(prog, gw, key, powershell)},
		"dim":          {"DIM_API_KEY", dimCommand(gw, key, "magpie/a/b", powershell)},
	}
}

// A key the user chose reaches the agent as it is from the command magpie
// shows to start it, and nothing in it runs.
func TestLaunchLineKeepsTheUsersKey(t *testing.T) {
	const gw = "http://127.0.0.1:1"
	for name, l := range envLaunches(gw, oddKey, "cursor", true) {
		if want := "$env:" + l[0] + "=" + proc.PowerShellQuote(oddKey) + "; "; !strings.Contains(l[1], want) {
			t.Errorf("%s in PowerShell:\n%s\nlacks %s", name, l[1], want)
		}
	}
	if runtime.GOOS == "windows" {
		ps, err := exec.LookPath("powershell")
		if err != nil {
			t.Skip("no PowerShell")
		}
		for name, l := range envLaunches(gw, oddKey, "cursor", true) {
			// the variables alone, then what the agent would be given
			set := l[1][:strings.LastIndex(l[1], "; ")+2]
			out, err := exec.Command(ps, "-NoProfile", "-Command", set+"[Console]::Out.Write($env:"+l[0]+")").Output()
			if err != nil || string(out) != oddKey {
				t.Errorf("%s: %v\n%s\nwant\n%s", name, err, out, oddKey)
			}
		}
		return
	}
	bin := t.TempDir()
	for _, p := range []string{"agy", "dima", "cursor"} {
		writeFile(t, filepath.Join(bin, p), "#!/bin/sh\nprintf '%s' \"$GEMINI_API_KEY$CURSOR_LOCAL_AGENT_API_KEY$DIM_API_KEY\"\n")
		os.Chmod(filepath.Join(bin, p), 0o755)
	}
	for _, sh := range []string{"sh", "bash", "zsh", "fish"} {
		path, err := exec.LookPath(sh)
		if err != nil {
			t.Logf("no %s", sh)
			continue
		}
		// the second is whole to a shell that reads it unquoted, which runs it
		for _, key := range []string{oddKey, "k;touch${IFS}RAN;"} {
			for name, l := range envLaunches(gw, key, filepath.Join(bin, "cursor"), false) {
				at := t.TempDir()
				cmd := exec.Command(path, "-c", l[1])
				cmd.Dir = at
				cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=" + bin + ":/usr/bin:/bin"}
				if out, err := cmd.CombinedOutput(); err != nil || string(out) != key {
					t.Errorf("%s in %s: %v\n%s\nwant\n%s", name, sh, err, out, key)
				}
				if _, err := os.Stat(filepath.Join(at, "RAN")); err == nil {
					t.Errorf("%s in %s ran a part of the key", name, sh)
				}
			}
		}
	}
}
