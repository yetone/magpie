package provider

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// wbSessionBytes is an auth file as WorkBuddy writes it, plain.
func wbSessionBytes(uid, nickname, refresh string, refreshExpires int64) []byte {
	return []byte(`{
  "account": {
    "uid": "` + uid + `",
    "nickname": "` + nickname + `",
    "phoneNumber": "",
    "enterpriseId": ""
  },
  "auth": {
    "accessToken": "at-` + uid + `",
    "refreshToken": "` + refresh + `",
    "expiresAt": 1,
    "refreshExpiresAt": ` + strconv.FormatInt(refreshExpires, 10) + `,
    "domain": "copilot.tencent.com",
    "tokenType": "Bearer"
  }
}`)
}

// wbAppWrite writes the app's auth file as the app would, at a time
// later than anything written before it in the test.
func wbAppWrite(t *testing.T, w *wbSite, b []byte, mode os.FileMode, at time.Time) {
	t.Helper()
	p := wbAuthPath(w)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, mode); err != nil {
		t.Fatal(err)
	}
	os.Chmod(p, mode)
	os.Chtimes(p, at, at)
}

func wbFresh(t *testing.T) {
	sandboxHome(t)
	wbAppMu.Lock()
	wbAppSeen = map[string]string{}
	wbAppMu.Unlock()
}

func signInsSaid(ls []AppSignIn) string {
	var s []string
	for _, l := range ls {
		x := l.User
		if l.Active {
			x += "*"
		}
		if l.Lapsed {
			x += "!"
		}
		s = append(s, x)
	}
	return strings.Join(s, ",")
}

// Two accounts the app was signed in to are both kept, and a switch puts
// the picked one's bytes back as they were, keeping the one it replaces
// as it is at that moment (its latest renewal) and the file's mode.
func TestAppSignInSwitchPutsTheAccountBack(t *testing.T) {
	wbFresh(t)
	now := time.Now().Add(-time.Hour)
	later := time.Now().Add(-30*time.Minute).UnixMilli() + 86_400_000*30
	a := wbSessionBytes("uid-aaaa", "Alice", "rt-a1", later)
	wbAppWrite(t, wbCN, a, 0o644, now)
	if got := signInsSaid(AppSignIns("workbuddy")); got != "Alice*" {
		t.Fatalf("after Alice signed in: %q", got)
	}
	b1 := wbSessionBytes("uid-bbbb", "Bob", "rt-b1", later)
	wbAppWrite(t, wbCN, b1, 0o644, now.Add(time.Minute))
	if got := signInsSaid(AppSignIns("workbuddy")); got != "Alice,Bob*" {
		t.Fatalf("after Bob signed in: %q", got)
	}
	// the app renews Bob's sign-in, and magpie hasn't read it since: the
	// switch reads it first
	b2 := wbSessionBytes("uid-bbbb", "Bob", "rt-b2", later)
	wbAppWrite(t, wbCN, b2, 0o644, now.Add(2*time.Minute))
	if err := SwitchAppSignIn("workbuddy", "alice"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(wbAuthPath(wbCN))
	if !bytes.Equal(got, a) {
		t.Fatalf("the app's file isn't Alice's bytes:\n%s", got)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(wbAuthPath(wbCN)); fi.Mode().Perm() != 0o644 {
			t.Errorf("mode %v, want the app's 0644 kept", fi.Mode().Perm())
		}
		if fi, _ := os.Stat(wbCopyPath(wbCN, "uid-bbbb")); fi.Mode().Perm() != 0o600 {
			t.Errorf("magpie's copy is %v, want 0600", fi.Mode().Perm())
		}
	}
	if got := signInsSaid(AppSignIns("workbuddy")); got != "Alice*,Bob" {
		t.Fatalf("after the switch: %q", got)
	}
	if err := SwitchAppSignIn("workbuddy", "Bob"); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(wbAuthPath(wbCN))
	if !bytes.Equal(got, b2) {
		t.Fatalf("Bob came back as an older sign-in than the app last had:\n%s", got)
	}
	// nothing is left beside the app's file but the file
	es, _ := os.ReadDir(filepath.Dir(wbAuthPath(wbCN)))
	for _, e := range es {
		if e.Name() != "workbuddy-desktop.info" {
			t.Errorf("left beside the app's file: %s", e.Name())
		}
	}
}

// A sealed field (credential protection on) is copied as the app sealed
// it, named by the account id; a file sealed whole is never written over.
func TestAppSignInSealedFields(t *testing.T) {
	wbFresh(t)
	sealed := []byte(`{"account":{"uid":"u-sealed-1","nickname":{"$wbEncrypted":1,"envelope":"AAAA"},"phoneNumber":{"$wbEncrypted":1,"envelope":"BBBB"}},"auth":{"accessToken":{"$wbEncrypted":1,"envelope":"CCCC"},"refreshToken":{"$wbEncrypted":1,"envelope":"DDDD"},"refreshExpiresAt":0}}`)
	at := time.Now().Add(-time.Hour)
	wbAppWrite(t, wbAI, sealed, 0o600, at)
	if got := signInsSaid(AppSignIns("workbuddy-ai")); got != "u-sealed-1*" {
		t.Fatalf("sealed: %q", got)
	}
	plain := wbSessionBytes("u-plain-2", "Carol", "rt", 0)
	wbAppWrite(t, wbAI, plain, 0o600, at.Add(time.Minute))
	if err := SwitchAppSignIn("workbuddy-ai", "u-sealed-1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(wbAuthPath(wbAI)); !bytes.Equal(got, sealed) {
		t.Fatalf("the sealed sign-in wasn't put back byte for byte:\n%s", got)
	}

	// sealed whole: the bytes aren't JSON
	whole := append([]byte("WBENC1\x00"), bytes.Repeat([]byte{0xA5}, 64)...)
	wbAppWrite(t, wbAI, whole, 0o600, at.Add(2*time.Minute))
	if err := SwitchAppSignIn("workbuddy-ai", "Carol"); err == nil {
		t.Fatal("switched over a sign-in magpie can't read")
	}
	if got, _ := os.ReadFile(wbAuthPath(wbAI)); !bytes.Equal(got, whole) {
		t.Fatal("a sign-in magpie can't read was written over")
	}
}

// Signed out in the app (its logout marker, the file put aside), the
// account it had is still kept from the app's backup, and a switch signs
// the app in again: the marker is gone, since the app reads no session
// while it is there.
func TestAppSignInAfterSignOut(t *testing.T) {
	wbFresh(t)
	p := wbAuthPath(wbCN)
	a := wbSessionBytes("uid-aaaa", "Alice", "rt-a", 0)
	at := time.Now().Add(-time.Hour)
	wbAppWrite(t, wbCN, a, 0o600, at)
	// signed out the way the app does it: never read by magpie before
	backup := filepath.Join(filepath.Dir(p), "workbuddy-desktop.2026-12-01T10-00-00-000Z.4242.0b7f.info")
	if err := os.Rename(p, backup); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(p+".logged-out", []byte("2026-12-01T10:00:00.000Z"), 0o600)
	if got := signInsSaid(AppSignIns("workbuddy")); got != "Alice" {
		t.Fatalf("signed out: %q", got)
	}
	if err := SwitchAppSignIn("workbuddy", "Alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + ".logged-out"); err == nil {
		t.Fatal("the logout marker is still there, so the app stays signed out")
	}
	if got, _ := os.ReadFile(p); !bytes.Equal(got, a) {
		t.Fatalf("not signed in again:\n%s", got)
	}
	if got := signInsSaid(AppSignIns("workbuddy")); got != "Alice*" {
		t.Fatalf("after the switch: %q", got)
	}
}

// The app's lock is waited for while it is held, and taken over once it
// is stale, as proper-lockfile does.
func TestAppSignInTakesTheAppsLock(t *testing.T) {
	wbFresh(t)
	defer func(w, s time.Duration) { wbLockWait, wbLockStale = w, s }(wbLockWait, wbLockStale)
	wbLockWait = 150 * time.Millisecond
	at := time.Now().Add(-time.Hour)
	a := wbSessionBytes("uid-aaaa", "Alice", "rt-a", 0)
	b := wbSessionBytes("uid-bbbb", "Bob", "rt-b", 0)
	wbAppWrite(t, wbCN, a, 0o600, at)
	AppSignIns("workbuddy")
	wbAppWrite(t, wbCN, b, 0o600, at.Add(time.Minute))
	AppSignIns("workbuddy")
	p := wbAuthPath(wbCN)
	lock := filepath.Join(filepath.Dir(p), ".workbuddy-desktop.info.workbuddy.lock")
	if err := os.Mkdir(lock, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SwitchAppSignIn("workbuddy", "Alice"); err == nil {
		t.Fatal("switched while the app held its lock")
	}
	if got, _ := os.ReadFile(p); !bytes.Equal(got, b) {
		t.Fatal("the file changed under the app's lock")
	}
	// released while the switch waits
	go func() { time.Sleep(30 * time.Millisecond); os.Remove(lock) }()
	wbLockWait = 5 * time.Second
	if err := SwitchAppSignIn("workbuddy", "Alice"); err != nil {
		t.Fatalf("after the lock was let go: %v", err)
	}
	// a lock left by an app that quit mid-write
	os.Mkdir(lock, 0o755)
	old := time.Now().Add(-time.Minute)
	os.Chtimes(lock, old, old)
	if err := SwitchAppSignIn("workbuddy", "Bob"); err != nil {
		t.Fatalf("a stale lock: %v", err)
	}
	if _, err := os.Stat(lock); err == nil {
		t.Error("the lock is left behind")
	}
}

// The app renews its sign-in under its lock after magpie last read the
// file and before the switch has the lock: the switch keeps what the app
// wrote, so switching back gives the account as the app last had it, not
// the renewal before.
func TestAppSignInKeepsAWriteMadeWhileItWaited(t *testing.T) {
	wbFresh(t)
	defer func(w time.Duration) { wbLockWait = w }(wbLockWait)
	wbLockWait = time.Minute
	at := time.Now().Add(-time.Hour)
	a := wbSessionBytes("uid-aaaa", "Alice", "rt-a", 0)
	b1 := wbSessionBytes("uid-bbbb", "Bob", "rt-b1", 0)
	wbAppWrite(t, wbCN, a, 0o600, at)
	AppSignIns("workbuddy")
	wbAppWrite(t, wbCN, b1, 0o600, at.Add(time.Minute))
	AppSignIns("workbuddy")
	b2 := wbSessionBytes("uid-bbbb", "Bob", "rt-b2", 0)
	wbAppWrite(t, wbCN, b2, 0o600, at.Add(2*time.Minute))
	p := wbAuthPath(wbCN)
	lock := filepath.Join(filepath.Dir(p), ".workbuddy-desktop.info.workbuddy.lock")
	if err := os.Mkdir(lock, 0o755); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- SwitchAppSignIn("workbuddy", "Alice") }()
	// the switch has read b2 (its copy says so); now the app writes b3
	// under its lock, and lets go
	for deadline := time.Now().Add(30 * time.Second); ; {
		if got, _ := os.ReadFile(wbCopyPath(wbCN, "uid-bbbb")); bytes.Equal(got, b2) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the switch never read the app's file")
		}
		time.Sleep(5 * time.Millisecond)
	}
	b3 := wbSessionBytes("uid-bbbb", "Bob", "rt-b3", 0)
	wbAppWrite(t, wbCN, b3, 0o600, at.Add(3*time.Minute))
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := SwitchAppSignIn("workbuddy", "Bob"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); !bytes.Equal(got, b3) {
		t.Fatalf("Bob came back as %s, not the app's last write", got)
	}
}

// A forgotten sign-in isn't taken again from an older backup, but is when
// the app signs in to it anew; the one the app has can't be forgotten.
func TestAppSignInForget(t *testing.T) {
	wbFresh(t)
	p := wbAuthPath(wbCN)
	at := time.Now().Add(-time.Hour)
	a := wbSessionBytes("uid-aaaa", "Alice", "rt-a", 0)
	wbAppWrite(t, wbCN, a, 0o600, at)
	backup := filepath.Join(filepath.Dir(p), "workbuddy-desktop.2026-12-01T10-00-00-000Z.1.x.info")
	os.Rename(p, backup)
	wbAppWrite(t, wbCN, wbSessionBytes("uid-bbbb", "Bob", "rt-b", 0), 0o600, at.Add(time.Minute))
	if got := signInsSaid(AppSignIns("workbuddy")); got != "Alice,Bob*" {
		t.Fatalf("%q", got)
	}
	if err := ForgetAppSignIn("workbuddy", "Bob"); err == nil {
		t.Fatal("forgot the sign-in the app has")
	}
	if err := ForgetAppSignIn("workbuddy", "Alice"); err != nil {
		t.Fatal(err)
	}
	wbAppMu.Lock()
	wbAppSeen = map[string]string{}
	wbAppMu.Unlock()
	if got := signInsSaid(AppSignIns("workbuddy")); got != "Bob*" {
		t.Fatalf("after forgetting Alice: %q", got)
	}
	wbAppWrite(t, wbCN, a, 0o600, time.Now())
	if got := signInsSaid(AppSignIns("workbuddy")); got != "Alice*,Bob" {
		t.Fatalf("Alice signed in anew: %q", got)
	}
}

// A sign-in whose renewal ran out says so; two of one name are told
// apart; another agent has none.
func TestAppSignInNames(t *testing.T) {
	wbFresh(t)
	at := time.Now().Add(-time.Hour)
	wbAppWrite(t, wbCN, wbSessionBytes("uid-1111", "Sam", "rt", time.Now().Add(-time.Hour).UnixMilli()), 0o600, at)
	AppSignIns("workbuddy")
	wbAppWrite(t, wbCN, wbSessionBytes("uid-2222", "sam", "rt", 0), 0o600, at.Add(time.Minute))
	if got := signInsSaid(AppSignIns("workbuddy")); got != "Sam (…1111)!,sam (…2222)*" {
		t.Fatalf("%q", got)
	}
	if AppSignIns("claude") != nil || AppSignIns("workbuddy-ai") != nil {
		t.Fatal("sign-ins for an agent with none")
	}
	if err := SwitchAppSignIn("workbuddy", "nobody"); err == nil {
		t.Fatal("switched to a sign-in magpie doesn't keep")
	}
}

// The app's folder on each system, as its file-authentication-storage
// names it.
func TestAppSignInPathPerSystem(t *testing.T) {
	defer func(o string) { wbOS = o }(wbOS)
	home, _ := os.UserHomeDir()
	for goos, want := range map[string]string{
		"darwin":  filepath.Join(home, "Library", "Application Support", "CodeBuddyExtension", "Data", "Public", "auth", "workbuddy-desktop-ai.info"),
		"windows": filepath.Join(home, "AppData", "Local", "CodeBuddyExtension", "Data", "Public", "auth", "workbuddy-desktop-ai.info"),
		"linux":   filepath.Join(home, ".local", "share", "CodeBuddyExtension", "Data", "Public", "auth", "workbuddy-desktop-ai.info"),
	} {
		wbOS = goos
		if got := wbAuthPath(wbAI); got != want {
			t.Errorf("%s: %s, want %s", goos, got, want)
		}
	}
}
