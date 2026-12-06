//go:build windows

package agent

import "golang.org/x/sys/windows/registry"

// readWindowsPrograms reads every entry of the list of installed programs,
// for the current user and for all users, in the 64-bit view and
// WOW6432Node's 32-bit one.
func readWindowsPrograms() []winProgram {
	var list []winProgram
	for _, hive := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, root := range []string{`Software\Microsoft\Windows\CurrentVersion\Uninstall`, `Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`} {
			k, err := registry.OpenKey(hive, root, registry.ENUMERATE_SUB_KEYS)
			if err != nil {
				continue
			}
			names, _ := k.ReadSubKeyNames(-1)
			for _, name := range names {
				entry, err := registry.OpenKey(k, name, registry.QUERY_VALUE)
				if err != nil {
					continue
				}
				str := func(v string) string { s, _, _ := entry.GetStringValue(v); return s }
				if p := (winProgram{Name: str("DisplayName"), Version: str("DisplayVersion"), Location: str("InstallLocation"), Icon: str("DisplayIcon"), UninstallExec: str("UninstallString")}); p.Name != "" {
					list = append(list, p)
				}
				entry.Close()
			}
			k.Close()
		}
	}
	return list
}
