//go:build windows && !nogui

package gui

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// elevatedChildEnv starts this test binary as the launch beside a magpie
// that runs above it (TestLaunchBesideElevatedMagpieSaysSo).
const elevatedChildEnv = "MAGPIE_TEST_ELEVATED_CHILD"

// The child is told apart before TestMain: it may run at Low integrity,
// where the test home testenv makes isn't its to write.
func init() {
	if os.Getenv(elevatedChildEnv) == "" {
		return
	}
	var box string
	elevatedBox = func(title, _ string) { box = title }
	pid, above := elevatedInstance(instanceID())
	stop := stopBesideElevated()
	fmt.Printf("id=%s stop=%t above=%t pid=%d box=%q\n", instanceID(), stop, above, pid, box)
	os.Exit(0)
}

// A double-click beside a magpie run as administrator ended with nothing
// shown: Wails' hand-over to the elevated magpie is dropped by Windows
// and the launch quits (柒拾 on Discord). The launch now finds that
// magpie by Wails' own window, sees it runs above itself, and stops with
// a notice. This test is that magpie, and its child the launch, one
// integrity level below (Medium under an elevated run, Low under a
// normal one).
func TestLaunchBesideElevatedMagpieSaysSo(t *testing.T) {
	holdInstanceWindow(t, instanceID())
	out := elevatedChild(t, lowerToken(t))
	want := fmt.Sprintf("id=%s stop=true above=true pid=%d ", instanceID(), os.Getpid())
	if !strings.HasPrefix(out, want) {
		t.Fatalf("the launch below this magpie:\n got %q\nwant %q…", out, want)
	}
	if visibleDesktop() && strings.HasSuffix(out, `box=""`) {
		t.Fatalf("a launch someone sees gets the notice: %q", out)
	}
}

// A launch at the same level as the running magpie is handed over by
// Wails as before.
func TestLaunchBesideMagpieAtItsLevelGoesOn(t *testing.T) {
	holdInstanceWindow(t, instanceID())
	out := elevatedChild(t, 0)
	want := fmt.Sprintf("id=%s stop=false above=false pid=%d box=\"\"", instanceID(), os.Getpid())
	if out != want {
		t.Fatalf("the launch beside this magpie:\n got %q\nwant %q", out, want)
	}
}

// No magpie running, or the window being this magpie's own: nothing to
// stop for.
func TestElevatedInstanceNeedsAnotherMagpie(t *testing.T) {
	id := "ai.usemagpie.app.test" + strconv.Itoa(os.Getpid())
	if pid, above := elevatedInstance(id); above || pid != 0 {
		t.Fatalf("no window: %d %t", pid, above)
	}
	holdInstanceWindow(t, id)
	if pid, above := elevatedInstance(id); above || pid != 0 {
		t.Fatalf("its own window: %d %t", pid, above)
	}
}

// holdInstanceWindow makes the hidden window Wails' single instance
// makes, under id, until the test ends.
func holdInstanceWindow(t *testing.T, id string) {
	t.Helper()
	runtime.LockOSThread() // a window belongs to its thread; the test's goroutine keeps it
	class, name := instanceWindow(id)
	user32 := windows.NewLazySystemDLL("user32.dll")
	inst, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	cls, _ := windows.UTF16PtrFromString(class)
	type wndClassEx struct {
		Size, Style                        uint32
		WndProc                            uintptr
		ClsExtra, WndExtra                 int32
		Instance, Icon, Cursor, Background uintptr
		MenuName, ClassName                *uint16
		IconSm                             uintptr
	}
	wc := wndClassEx{WndProc: user32.NewProc("DefWindowProcW").Addr(), Instance: inst, ClassName: cls}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, err := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		t.Fatal("RegisterClassExW:", err)
	}
	const hwndMessage = ^uintptr(2) // HWND_MESSAGE, as Wails makes it
	hwnd, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(name))), 0, 0, 0, 0, 0, hwndMessage, 0, inst, 0)
	if hwnd == 0 {
		t.Fatal("CreateWindowExW:", err)
	}
	t.Cleanup(func() {
		user32.NewProc("DestroyWindow").Call(hwnd)
		user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(cls)), inst)
	})
}

// lowerToken is this process's token one integrity level down.
func lowerToken(t *testing.T) windows.Token {
	t.Helper()
	const mediumRID = 0x2000 // SECURITY_MANDATORY_MEDIUM_RID
	mine, err := integrity(windows.GetCurrentProcessToken())
	if err != nil {
		t.Fatal(err)
	}
	label := windows.WELL_KNOWN_SID_TYPE(windows.WinMediumLabelSid)
	if mine <= mediumRID {
		label = windows.WinLowLabelSid
	}
	var cur windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(),
		windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_ADJUST_DEFAULT|windows.TOKEN_ASSIGN_PRIMARY, &cur); err != nil {
		t.Fatal(err)
	}
	defer cur.Close()
	var low windows.Token
	if err := windows.DuplicateTokenEx(cur, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &low); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { low.Close() })
	sid, err := windows.CreateWellKnownSid(label)
	if err != nil {
		t.Fatal(err)
	}
	tml := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: sid, Attributes: windows.SE_GROUP_INTEGRITY}}
	if err := windows.SetTokenInformation(low, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&tml)), tml.Size()); err != nil {
		t.Fatal(err)
	}
	if theirs, err := integrity(low); err != nil || theirs >= mine {
		t.Fatalf("lowered token at %#x (this one %#x): %v", theirs, mine, err)
	}
	return low
}

// elevatedChild runs this binary as a launch, under token when it's set,
// and gives back the line it printed.
func elevatedChild(t *testing.T, token windows.Token) string {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "CI=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, elevatedChildEnv+"=1")
	if token != 0 {
		cmd.SysProcAttr = &syscall.SysProcAttr{Token: syscall.Token(token)}
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("launch: %v\n%s%s", err, out, stderr.String())
	}
	return strings.TrimSpace(string(out))
}
