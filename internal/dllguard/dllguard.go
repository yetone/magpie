// Package dllguard has Windows look for a DLL named without its folder in
// its own system folder only.
//
// Asked for "uxtheme.dll", Windows looks beside the program first. magpie
// for Windows is one file, first opened from the Downloads folder, where a
// page can leave a DLL of that name without a question: magpie would load
// it, and it would run as the user. The window toolkit asks for uxtheme.dll
// as it is initialised, before main, and for dwmapi.dll, gdiplus.dll and
// more afterwards, all by name alone.
//
// So this is said before any other package can ask. Go inits a package as
// soon as the packages it imports are, in import path order, so this one,
// which imports syscall only, runs before golang.org/x/sys, which
// the toolkit imports (as internal/onep does, for its own reason). A DLL
// named with its folder is loaded from there as before (WebView2's,
// conpty.dll's), and so is one from a folder added with AddDllDirectory.
package dllguard
