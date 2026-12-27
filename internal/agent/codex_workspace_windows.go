package agent

import (
	"path/filepath"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// codexWindowsFiles are codexDeviceRules' places on Windows: those under
// ProgramData and the file the RequirementsPath policy names.
func codexWindowsFiles() []string {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, windows.KF_FLAG_DEFAULT)
	if err != nil {
		dir = `C:\ProgramData`
	}
	dir = filepath.Join(dir, "OpenAI", "Codex")
	files := []string{filepath.Join(dir, "requirements.toml"), filepath.Join(dir, "config.toml")}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Policies\OpenAI\Codex`, registry.QUERY_VALUE|registry.WOW64_64KEY); err == nil {
		defer k.Close()
		if p, _, err := k.GetStringValue("RequirementsPath"); err == nil {
			files = append(files, p)
		}
	}
	return files
}
