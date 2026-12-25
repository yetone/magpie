package agent

import (
	"testing"
	ptr "unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// setUserEnv sets the variables in the user's environment in the registry,
// and tells Explorer, so an app opened from the Start menu from now on has
// them; those given an empty value are removed.
func setUserEnv(env map[string]string) error {
	if testing.Testing() {
		return nil
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	changed := false
	for _, n := range cursorLocalVars {
		v, given := env[n]
		if !given {
			continue
		}
		if v != "" {
			err = k.SetStringValue(n, v)
		} else if err = k.DeleteValue(n); err == registry.ErrNotExist {
			continue
		}
		if err != nil {
			return err
		}
		changed = true
	}
	if !changed {
		return nil // nobody to tell, and a hung window would be waited for
	}
	const hwndBroadcast, wmSettingChange, smtoAbortIfHung = 0xffff, 0x001A, 0x0002
	what, _ := windows.UTF16PtrFromString("Environment")
	var res uintptr
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		hwndBroadcast, wmSettingChange, 0, uintptr(ptr.Pointer(what)), smtoAbortIfHung, 5000, uintptr(ptr.Pointer(&res)))
	return nil
}

// userEnvNow is what the user's environment in the registry has for the
// variables.
func userEnvNow() (map[string]string, error) {
	if testing.Testing() {
		return nil, nil
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE)
	if err != nil {
		return nil, err
	}
	defer k.Close()
	has := map[string]string{}
	for _, n := range cursorLocalVars {
		v, _, err := k.GetStringValue(n)
		if err == registry.ErrNotExist {
			continue
		}
		if err != nil {
			return nil, err
		}
		has[n] = v
	}
	return has, nil
}
