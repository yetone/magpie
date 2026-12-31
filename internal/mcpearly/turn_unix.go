//go:build darwin || linux

package mcpearly

import (
	"os"
	"path"
	"strings"
	"syscall"

	"github.com/yetone/magpie/internal/helperexe"
)

// env is ownmcp.Env, and names are mcprelay.Names: both packages are too
// large for this one to import.
const env = "MAGPIE_MCP_FULL"

var names = [...]string{"browser", "search", "vision", "memory", "sessions", "settings", "mailbox", "artifacts"}

func init() {
	if !passesOn(os.Args) {
		return
	}
	exe, err := os.Executable()
	if err != nil || !plain(exe, os.Getenv) {
		return
	}
	if small := helperexe.Path(); small != "" {
		// an error leaves this process the magpie it is
		syscall.Exec(small, os.Args, append(os.Environ(), env+"="+exe))
	}
}

// passesOn is whether a command line is one of those servers, with nothing
// after its name.
func passesOn(args []string) bool {
	if len(args) != 3 || args[1] != "mcp" {
		return false
	}
	for _, n := range names {
		if args[2] == n {
			return true
		}
	}
	return false
}

// plain is whether magpie, run as exe, finds its folders and its gateway
// the way the helper program does.
func plain(exe string, getenv func(string) string) bool {
	for _, k := range [...]string{env, "MAGPIE_GATEWAY", "MAGPIE_ADDR"} {
		if getenv(k) != "" {
			return false
		}
	}
	// the paths appdir.CheckEnv looks at: one that isn't absolute is told of
	for _, k := range [...]string{
		"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR",
		"APPDATA", "LOCALAPPDATA", "MAGPIE_BIN_DIR", "OMARCHY_PATH", "OPENCODE_CONFIG",
	} {
		if v := getenv(k); v != "" && v[0] != '/' {
			return false
		}
	}
	if !strings.HasPrefix(getenv("HOME"), "/") {
		return false
	}
	return !maybePortable(exe, getenv("APPIMAGE"))
}

// maybePortable is whether something beside magpie could make it a portable
// one (appdir.Resolve). Which it is, is left to magpie.
func maybePortable(exe, image string) bool {
	for range 40 { // as many links as the system follows
		to, err := os.Readlink(exe)
		if err != nil {
			break
		}
		if !path.IsAbs(to) {
			to = path.Dir(exe) + "/" + to
		}
		exe = to
	}
	dir := path.Dir(exe)
	dirs := []string{dir}
	// Its app's folder is asked of the system, not cut off the path: a
	// folder on the way may be a link too.
	if _, err := os.Lstat(dir + "/../Info.plist"); !os.IsNotExist(err) {
		dirs = append(dirs, dir+"/../../..")
	}
	if image != "" {
		dirs = append(dirs, path.Dir(image))
	}
	for _, d := range dirs {
		for _, n := range [...]string{".portable", "data"} {
			if _, err := os.Lstat(d + "/" + n); !os.IsNotExist(err) {
				return true
			}
		}
	}
	return false
}
