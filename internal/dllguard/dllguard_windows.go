package dllguard

import "syscall"

// Where a DLL named alone is looked for: System32, and the folders added
// with AddDllDirectory. Not the program's folder, the current one or PATH.
const searched = 0x800 | 0x400 // LOAD_LIBRARY_SEARCH_SYSTEM32 | _USER_DIRS

func init() {
	// Windows 10 has it; kernel32.dll itself always comes from System32
	set := syscall.NewLazyDLL("kernel32.dll").NewProc("SetDefaultDllDirectories")
	if set.Find() == nil {
		set.Call(searched)
	}
}
