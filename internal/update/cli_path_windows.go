package update

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	ptr "unsafe"

	"github.com/yetone/magpie/internal/appdir"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// installedShells are PowerShell and cmd, which both take the registry's
// PATH (proc.ShellPath).
func installedShells() []cliShell {
	return []cliShell{{Name: "PowerShell", Default: true}, {Name: "cmd"}}
}

// cliDir is the app's own folder, put first in the user's PATH: a link
// needs Developer Mode or an administrator, and a copy wouldn't follow
// the app's updates. An app where downloads land has one apart (comDir).
func cliDir(exe string, _ []string, _ string) string { return comDir(exe) }

// cliPlace puts dir first in the user's PATH in the registry, where a
// terminal opened from now on takes it up, and tells Explorer. The app's
// magpie.com goes there first (com.go), which a terminal waits for; a
// build without it gives an app not named magpie.exe a magpie.cmd
// (writeShim).
func cliPlace(exe, dir string) error {
	if err := cliFiles(exe, dir); err != nil {
		return err
	}
	return putInPath(dir)
}

// cliFiles writes what runs exe as magpie from dir, a folder of its own
// only the user may change when it isn't exe's.
func cliFiles(exe, dir string) error {
	if !samePath(dir, filepath.Dir(exe)) {
		if comLauncher == nil {
			return fmt.Errorf("this build of magpie has no command to put in %s", dir)
		}
		if err := othersFolder(dir); err != nil {
			return err
		}
		if err := appdir.MkdirProgram(dir); err != nil {
			return err
		}
		_, err := writeCom(comLauncher, dir, exe)
		return err
	}
	if comLauncher != nil {
		if comOwner(exe) {
			if _, err := writeCom(comLauncher, dir, exe); err != nil {
				return err
			}
		}
	} else if _, err := writeShim(exe); err != nil {
		return err
	}
	return nil
}

// putInPath is userPathFirst; tests, which must not write the user's own
// registry, set it.
var putInPath = userPathFirst

func userPathFirst(dir string) error {
	v, err := userPath()
	if err != nil {
		return err
	}
	nv := pathFirst(v, dir)
	if nv == v {
		return nil
	}
	if err := setUserPath(nv); err != nil {
		return fmt.Errorf("adding %s to your PATH: %w", dir, err)
	}
	os.Setenv("PATH", dir+";"+os.Getenv("PATH"))
	tellExplorer()
	return nil
}

// userPath is the user's own PATH in the registry as it is written there,
// and setUserPath writes it; tests set them.
var userPath, setUserPath = readUserPath, writeUserPath

func readUserPath() (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()
	v, _, err := k.GetStringValue("Path")
	if err == registry.ErrNotExist {
		return "", nil
	}
	return v, err
}

func writeUserPath(v string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	// kept REG_EXPAND_SZ, as Windows has it, so %USERPROFILE% in it still works
	if _, typ, err := k.GetStringValue("Path"); err == nil && typ == registry.SZ {
		return k.SetStringValue("Path", v)
	}
	return k.SetExpandStringValue("Path", v)
}

// landingFolder is isLandingFolder; tests set it.
var landingFolder = isLandingFolder

// landing says whether dir, as PATH has it, is Downloads or the Desktop.
func landing(dir string) bool {
	if x, err := registry.ExpandString(dir); err == nil {
		dir = x
	}
	dir = strings.Trim(dir, `"`)
	return filepath.IsAbs(dir) && landingFolder(dir)
}

// openInPath are the folders of the user's PATH downloads land in, where a
// program saved runs as the command it is named after (TidyCLI). One in
// the machine's PATH isn't magpie's doing, nor the user's to change.
func openInPath() []string {
	v, err := userPath()
	if err != nil {
		return nil
	}
	var out []string
	for _, d := range strings.Split(v, ";") {
		if d = strings.TrimSpace(d); d != "" && landing(d) && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// takeOffPath takes dirs, as openInPath gave them, off the user's PATH, and
// off this magpie's own.
func takeOffPath(dirs []string) error {
	v, err := userPath()
	if err != nil {
		return err
	}
	if err := setUserPath(pathWithout(v, func(d string) bool { return slices.Contains(dirs, d) })); err != nil {
		return fmt.Errorf("taking %s off your PATH: %w", strings.Join(dirs, ", "), err)
	}
	os.Setenv("PATH", pathWithout(os.Getenv("PATH"), landing))
	tellExplorer()
	return nil
}

var tellExplorer = settingChanged // tests, which change no setting, set it

// settingChanged tells Explorer the environment changed, so what it starts
// next — a terminal from the Start menu — has the new PATH.
func settingChanged() {
	const hwndBroadcast, wmSettingChange, smtoAbortIfHung = 0xffff, 0x001A, 0x0002
	env, _ := windows.UTF16PtrFromString("Environment")
	var res uintptr
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		hwndBroadcast, wmSettingChange, 0, uintptr(ptr.Pointer(env)), smtoAbortIfHung, 5000, uintptr(ptr.Pointer(&res)))
}
