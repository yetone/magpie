package testenv

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// LayPi lays out in agentDir (~/.pi/agent) the Pi its install script
// leaves there (https://pi.dev/install.sh and install.ps1, read on
// 2026-12-25), v in use, and gives the pi of its bin folder: a launcher
// that runs the release current-version names. script, a #! script, is the
// release's pi, for a test that runs it (on macOS and Linux).
func LayPi(t testing.TB, agentDir, v, script string) (bin string) {
	t.Helper()
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(agentDir, "install")
	pkg := filepath.Join(root, "releases", v, "node_modules", "@earendil-works", "pi-coding-agent")
	write(filepath.Join(pkg, "package.json"), `{"name":"@earendil-works/pi-coding-agent","version":"`+v+`","bin":{"pi":"dist/bundle/cli.js"}}`)
	shims := filepath.Join(root, "releases", v, "node_modules", ".bin")
	if runtime.GOOS == "windows" {
		bin = filepath.Join(agentDir, "bin", "pi.cmd")
		write(filepath.Join(pkg, "dist", "bundle", "cli.js"), script)
		write(filepath.Join(shims, "pi.cmd"), "@ECHO off\r\n")
		write(bin, strings.ReplaceAll(piCmd, "\n", "\r\n"))
		write(filepath.Join(agentDir, "bin", "pi-launcher.js"), "// runs the release\n")
		write(filepath.Join(root, "managed-install.json"), "{\r\n    \"kind\":  \"pi-managed-install\",\r\n    \"schemaVersion\":  1,\r\n    \"layout\":  \"releases-v1\",\r\n"+
			"    \"entrypoint\":  {\r\n                       \"type\":  \"script\",\r\n                       \"path\":  \""+strings.ReplaceAll(bin, `\`, `\\`)+"\"\r\n                   }\r\n}\r\n")
		write(filepath.Join(root, "current-version"), v+"\r\n")
		return bin
	}
	bin = filepath.Join(agentDir, "bin", "pi")
	Program(t, filepath.Join(pkg, "dist", "bundle", "cli.js"), script)
	if err := os.MkdirAll(shims, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../@earendil-works/pi-coding-agent/dist/bundle/cli.js", filepath.Join(shims, "pi")); err != nil {
		t.Fatal(err)
	}
	Program(t, bin, piLauncher)
	write(filepath.Join(root, "managed-install.json"), "{\n  \"kind\": \"pi-managed-install\",\n  \"schemaVersion\": 1,\n  \"layout\": \"releases-v1\",\n"+
		"  \"entrypoint\": {\n    \"type\": \"script\",\n    \"path\": \""+bin+"\"\n  }\n}\n")
	write(filepath.Join(root, "current-version"), v+"\n")
	return bin
}

// piLauncher is ~/.pi/agent/bin/pi as install.sh writes it.
const piLauncher = `#!/bin/sh
case "$0" in
  */*) pi_launcher="$0" ;;
  *) pi_launcher=$(command -v "$0") || exit 127 ;;
esac
while [ -L "$pi_launcher" ]; do
  pi_link=$(readlink "$pi_launcher") || exit 1
  case "$pi_link" in
    /*) pi_launcher="$pi_link" ;;
    *) pi_launcher=${pi_launcher%/*}/$pi_link ;;
  esac
done
pi_bin_dir=${pi_launcher%/*}
pi_agent_dir=${pi_bin_dir%/*}
pi_current_file=$pi_agent_dir/install/current-version
if ! IFS= read -r pi_current_version < "$pi_current_file"; then
  printf 'Could not read managed Pi version from %s.\n' "$pi_current_file" >&2
  exit 1
fi
case "$pi_current_version" in
  ""|.|..|*[!0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz._+-]*)
    printf 'Managed Pi version file is invalid: %s\n' "$pi_current_file" >&2
    exit 1
    ;;
esac
pi_release_dir=$pi_agent_dir/install/releases/$pi_current_version
pi_release_bin=$pi_release_dir/node_modules/.bin/pi
if [ ! -x "$pi_release_bin" ]; then
  printf 'Managed Pi executable is missing: %s\n' "$pi_release_bin" >&2
  exit 1
fi
# Node.js installed by the Pi installer is not added to shell profiles, so put
# it on PATH for pi's shebang and for child processes: npm in pi update and
# commands run through pi's bash tool.
pi_node_bin=${XDG_DATA_HOME:-$HOME/.local/share}/pi-node/current/bin
if [ -x "$pi_node_bin/node" ]; then
  PATH=$pi_node_bin:$PATH
  export PATH
fi
PI_MANAGED_INSTALL_ROOT=$pi_agent_dir/install
export PI_MANAGED_INSTALL_ROOT
exec "$pi_release_bin" "$@"
`

// piCmd is what ~\.pi\agent\bin\pi.cmd comes down to.
const piCmd = "@ECHO off\nSETLOCAL\nSET \"node=node\"\n\"%node%\" \"%~dp0pi-launcher.js\" %*\n"
