package provider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// agy 1.5.30 and later keep their sign-in in the keyring entry
// "gemini"/"antigravity-unified", read while the flag file
// ~/.gemini/antigravity-unified-session is there (plugins#2578, #10326).

// agyReporterUnified is the reporter's gemini:antigravity-unified entry,
// as they posted it on #10326 and plugins#2578, redacted.
const agyReporterUnified = `{
  "auth_method": "consumer",
  "id_token_email": "<user@example.com>",
  "token": {
    "access_token": "<redacted>",
    "expiry": "<RFC3339>",
    "refresh_token": "<redacted>",
    "token_type": "Bearer"
  },
  "unified": true
}`

// agyUnifiedValue is the reporter's entry with its redactions filled in.
func agyUnifiedValue(email, refresh, access string, expiry time.Time) string {
	return strings.NewReplacer(
		"<user@example.com>", email,
		`"access_token": "<redacted>"`, `"access_token": "`+access+`"`,
		`"refresh_token": "<redacted>"`, `"refresh_token": "`+refresh+`"`,
		"<RFC3339>", expiry.Format(time.RFC3339),
	).Replace(agyReporterUnified)
}

func TestAgyReporterUnifiedParses(t *testing.T) {
	v := agyUnifiedValue("u@x.com", "ru", "acc-u", time.Now().Add(time.Hour))
	s, err := agyParse(v)
	if err != nil || s.Email != "u@x.com" || s.refreshToken() != "ru" || !agyUnified(v) {
		t.Fatalf("agyParse = %+v, %v; unified %v", s, err, agyUnified(v))
	}
	if agyUnified(agyValue("a@x.com", "ra", "x", time.Now())) {
		t.Fatal("a sign-in from before 1.5.30 reads as unified")
	}
}

// agySlotsHere is agySlots over two stand-in entries and a flag in a
// temporary folder.
func agySlotsHere(t *testing.T) (agySlots, *agyFakeKeyring, *agyFakeKeyring) {
	t.Helper()
	legacy, unified := &agyFakeKeyring{}, &agyFakeKeyring{}
	return agySlots{legacy: legacy, unified: unified, flag: agyUnifiedFlag(t.TempDir())}, legacy, unified
}

func agyMark(t *testing.T, flag string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(flag), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(flag, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// The entry agy reads is the one read: the unified one while its flag is
// there, the one from before while it isn't, the other when that one
// holds nothing.
func TestAgySlotsReadTheEntryAgyReads(t *testing.T) {
	uv := agyUnifiedValue("u@x.com", "ru", "acc-u", time.Now().Add(time.Hour))
	lv := agyValue("l@x.com", "rl", "acc-l", time.Now().Add(time.Hour))

	s, legacy, unified := agySlotsHere(t)
	legacy.value, unified.value = lv, uv
	agyMark(t, s.flag)
	if got, err := s.Read(); err != nil || got != uv {
		t.Fatalf("with the flag, Read = %q, %v; want the unified entry", got, err)
	}
	// the reporter's: the old entry gone
	legacy.value = ""
	if got, err := s.Read(); err != nil || got != uv {
		t.Fatalf("with the old entry gone, Read = %q, %v", got, err)
	}

	s, legacy, unified = agySlotsHere(t)
	legacy.value, unified.value = lv, uv
	if got, err := s.Read(); err != nil || got != lv {
		t.Fatalf("with no flag, Read = %q, %v; want the entry from before", got, err)
	}
	legacy.value = ""
	if got, err := s.Read(); err != nil || got != uv {
		t.Fatalf("with no flag and no old entry, Read = %q, %v", got, err)
	}
	unified.value = ""
	if _, err := s.Read(); !errors.Is(err, errAgyNoEntry) {
		t.Fatalf("with neither, Read = %v", err)
	}
}

// An entry or flag that can't be read says nothing of who agy is on: it
// is that error, never "signed out" or the other entry in its place.
func TestAgySlotsUnreadableIsUnknown(t *testing.T) {
	lv := agyValue("l@x.com", "rl", "acc-l", time.Now().Add(time.Hour))
	s, legacy, unified := agySlotsHere(t)
	legacy.value = lv
	unified.readErr = errors.New("locked")
	agyMark(t, s.flag)
	if got, err := s.Read(); err == nil || errors.Is(err, errAgyNoEntry) || got != "" {
		t.Fatalf("an unreadable unified entry read as %q, %v", got, err)
	}

	s, legacy, unified = agySlotsHere(t)
	unified.value = agyUnifiedValue("u@x.com", "ru", "acc-u", time.Now().Add(time.Hour))
	legacy.readErr = errors.New("locked")
	if got, err := s.Read(); err == nil || errors.Is(err, errAgyNoEntry) || got != "" {
		t.Fatalf("an unreadable old entry read as %q, %v", got, err)
	}

	// a flag under a file: stat fails other than "not there"
	if runtime.GOOS != "windows" {
		s, legacy, _ = agySlotsHere(t)
		legacy.value = lv
		dir := filepath.Dir(s.flag)
		if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Read(); err == nil || errors.Is(err, errAgyNoEntry) || got != "" {
			t.Fatalf("with a flag that can't be looked at, Read = %q, %v", got, err)
		}
	}
}

// A switch writes a sign-in where agy reads it: a unified one into the
// unified entry with the flag made, one from before into the old entry
// with the flag taken away. Neither entry is deleted.
func TestAgySlotsWriteFollowsTheTrack(t *testing.T) {
	uv := agyUnifiedValue("u@x.com", "ru", "acc-u", time.Now().Add(time.Hour))
	lv := agyValue("l@x.com", "rl", "acc-l", time.Now().Add(time.Hour))
	s, legacy, unified := agySlotsHere(t)
	legacy.value = lv
	if err := s.Write(uv); err != nil {
		t.Fatal(err)
	}
	if unified.value != uv || legacy.value != lv || len(legacy.writes) != 0 {
		t.Fatalf("unified %q, legacy %q (%d writes)", unified.value, legacy.value, len(legacy.writes))
	}
	fi, err := os.Stat(s.flag)
	if err != nil || fi.Size() != 0 || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("the flag: %v, %v", fi, err)
	}
	if got, err := s.Read(); err != nil || got != uv {
		t.Fatalf("read back %q, %v", got, err)
	}
	// a flag there already is kept
	if err := s.Write(uv); err != nil {
		t.Fatal(err)
	}

	lv2 := agyValue("m@x.com", "rm", "acc-m", time.Now().Add(time.Hour))
	if err := s.Write(lv2); err != nil {
		t.Fatal(err)
	}
	if legacy.value != lv2 || unified.value != uv {
		t.Fatalf("legacy %q, unified %q", legacy.value, unified.value)
	}
	if _, err := os.Stat(s.flag); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the flag is still there: %v", err)
	}
	if got, err := s.Read(); err != nil || got != lv2 {
		t.Fatalf("read back %q, %v", got, err)
	}
}

// agy's sign-in store on this computer has both entries, and the flag in
// the user's home: the reporter's keyring (Ubuntu's Secret Service) reads
// as the unified sign-in agy is on, not as signed out.
func TestAgySystemKeyringReadsTheUnifiedEntry(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip(runtime.GOOS)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("MAGPIE_NO_KEYCHAIN", "")
	for _, k := range agyEnvSignIns {
		t.Setenv(k, "")
	}
	oldFile := agyLinuxUsesFile
	agyLinuxUsesFile = func() bool { return false }
	t.Cleanup(func() { agyLinuxUsesFile = oldFile })
	uv := agyUnifiedValue("u@x.com", "ru", "acc-u", time.Now().Add(time.Hour))
	entries := map[string]*agyFakeKeyring{agyKeyUser: {}, agyKeyUnified: {value: uv}}
	var asked []string
	old := agyEntryHere
	agyEntryHere = func(user string) (agyKeyring, error) {
		asked = append(asked, user)
		k, ok := entries[user]
		if !ok {
			t.Fatalf("asked for entry %q", user)
		}
		return k, nil
	}
	t.Cleanup(func() { agyEntryHere = old })
	agyMark(t, filepath.Join(home, ".gemini", "antigravity-unified-session"))

	kr, err := agySystemKeyring()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(asked, ",") != "antigravity,antigravity-unified" {
		t.Fatalf("entries asked for: %v", asked)
	}
	if _, both := kr.(agyDesktopSlots); both != (runtime.GOOS == "linux") {
		t.Fatalf("agy's store on %s is a %T", runtime.GOOS, kr)
	}
	if got, err := kr.Read(); err != nil || got != uv {
		t.Fatalf("Read = %q, %v", got, err)
	}
	if err := kr.Write(agyValue("l@x.com", "rl", "x", time.Now())); err != nil {
		t.Fatal(err)
	}
	if entries[agyKeyUser].value == "" || entries[agyKeyUnified].value != uv {
		t.Fatal("a sign-in from before 1.5.30 wasn't written to the old entry alone")
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini", "antigravity-unified-session")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the flag in the user's home is still there: %v", err)
	}
}

// agyDesktop is a Linux desktop's agy: a keyring on old, and the files agy
// left when that keyring didn't answer, noted ago before now.
func agyDesktop(t *testing.T, old, file string, ago time.Duration) (agyDesktopSlots, *agyFakeKeyring, *agyFakeKeyring) {
	t.Helper()
	home := t.TempDir()
	legacy, unified := &agyFakeKeyring{value: old}, &agyFakeKeyring{}
	if file != "" {
		f := agyTokenFile(home)
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if ago >= 0 {
		note := agyKeyringGone(home)
		agyMark(t, note)
		at := time.Now().Add(-ago)
		if err := os.Chtimes(note, at, at); err != nil {
			t.Fatal(err)
		}
	}
	return agyDesktopSlots{agySlots: agySlots{legacy: legacy, unified: unified, flag: agyUnifiedFlag(home)}, home: home}, legacy, unified
}

// The reporter's desktop (#12039): the keyring timed out once, so agy reads
// its file for an hour. A switch has to reach that file, or the next agy is
// still on the account before.
func TestAgySwitchReachesTheFileAgyFellBackTo(t *testing.T) {
	at := time.Now().Add(time.Hour)
	a, b := agyValue("a@x.com", "ra", "acc-a", at), agyValue("b@x.com", "rb", "acc-b", at)
	s, legacy, unified := agyDesktop(t, a, a, 15*time.Minute)
	if err := s.Write(b); err != nil {
		t.Fatal(err)
	}
	if legacy.value != b {
		t.Fatalf("the keyring holds %q", legacy.value)
	}
	if got, err := agyFileSlots(s.home).Read(); err != nil || got != b {
		t.Fatalf("agy's file holds %q, %v: a new agy signs in as the account before", got, err)
	}
	if _, err := os.Stat(agyKeyringGone(s.home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("agy still holds its keyring for gone: %v", err)
	}
	if got, err := s.Read(); err != nil || got != b {
		t.Fatalf("read back %q, %v", got, err)
	}

	// a unified sign-in goes to the files' unified track as well
	u := agyUnifiedValue("u@x.com", "ru", "acc-u", at)
	if err := s.Write(u); err != nil {
		t.Fatal(err)
	}
	if got, err := agyFileSlots(s.home).Read(); err != nil || got != u || unified.value != u {
		t.Fatalf("file %q (%v), keyring %q", got, err, unified.value)
	}
}

// Which of the two agy reads: the file within the hour of its note, else
// the keyring. A note with no file is no sign-in to read.
func TestAgyDesktopReadsWhatAgyReads(t *testing.T) {
	at := time.Now().Add(time.Hour)
	k, f := agyValue("k@x.com", "rk", "acc-k", at), agyValue("f@x.com", "rf", "acc-f", at)
	for _, c := range []struct {
		name string
		file string
		ago  time.Duration
		want string
	}{
		{"noted 10 minutes ago", f, 10 * time.Minute, f},
		{"noted two hours ago", f, 2 * time.Hour, k},
		{"no note", f, -1, k},
		{"a note and no file", "", 10 * time.Minute, k},
	} {
		s, _, _ := agyDesktop(t, k, c.file, c.ago)
		if got, err := s.Read(); err != nil || got != c.want {
			t.Errorf("%s: read %q, %v", c.name, got, err)
		}
		if onFile := s.Where() == agyTokenFile(s.home); onFile != (c.want == f) {
			t.Errorf("%s: a message would name %s", c.name, s.Where())
		}
	}
}

// A keyring that doesn't take the sign-in changes nothing, and a switch
// makes no file where agy keeps none.
func TestAgyDesktopWriteLeavesTheRest(t *testing.T) {
	at := time.Now().Add(time.Hour)
	a, b := agyValue("a@x.com", "ra", "acc-a", at), agyValue("b@x.com", "rb", "acc-b", at)
	s, legacy, _ := agyDesktop(t, a, a, 15*time.Minute)
	s.legacy = agyDeafKeyring{legacy}
	if err := s.Write(b); err == nil {
		t.Fatal("a keyring that didn't answer took a sign-in")
	}
	if got, err := agyFileSlots(s.home).Read(); err != nil || got != a {
		t.Fatalf("agy's file holds %q, %v", got, err)
	}
	if _, err := os.Stat(agyKeyringGone(s.home)); err != nil {
		t.Fatalf("agy's note is gone: %v", err)
	}

	s, _, _ = agyDesktop(t, a, "", 15*time.Minute)
	if err := s.Write(b); err != nil {
		t.Fatal(err)
	}
	if agySignedInAt(s.home) {
		t.Fatal("a sign-in was put in a file agy didn't have")
	}
	if _, err := os.Stat(agyKeyringGone(s.home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("agy still holds its keyring for gone: %v", err)
	}
}

// agyDeafKeyring doesn't answer a write.
type agyDeafKeyring struct{ *agyFakeKeyring }

func (agyDeafKeyring) Write(string) error { return errors.New("the Secret Service didn't answer") }

// Where agy keeps its sign-in in files (WSL, no D-Bus), the unified one
// is <token file>-unified and its flag <token file>-unified-session.
func TestAgyFileSlotsUnified(t *testing.T) {
	home := t.TempDir()
	f := agyTokenFile(home)
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		t.Fatal(err)
	}
	uv := agyUnifiedValue("u@x.com", "ru", "acc-u", time.Now().Add(time.Hour))
	if err := os.WriteFile(f+"-unified", []byte(uv), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f+"-unified-session", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !agySignedInAt(home) {
		t.Fatal("a unified sign-in isn't one")
	}
	if got, err := agyFileSlots(home).Read(); err != nil || got != uv {
		t.Fatalf("Read = %q, %v", got, err)
	}
	if runtime.GOOS == "linux" {
		t.Setenv("HOME", home)
		t.Setenv("MAGPIE_NO_KEYCHAIN", "")
		for _, k := range agyEnvSignIns {
			t.Setenv(k, "")
		}
		oldFile := agyLinuxUsesFile
		agyLinuxUsesFile = func() bool { return true }
		t.Cleanup(func() { agyLinuxUsesFile = oldFile })
		kr, err := agySystemKeyring()
		if err != nil {
			t.Fatal(err)
		}
		if got, err := kr.Read(); err != nil || got != uv {
			t.Fatalf("the file keyring reads %q, %v", got, err)
		}
	}
}

// The Secret Service store asks for the entry it is given, the reporter's
// "antigravity-unified" (a stand-in secret-tool, never the real one).
func TestAgySecretToolNamesItsEntry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for secret-tool")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "args")
	tool := filepath.Join(dir, "secret-tool")
	script := "#!/bin/sh\necho \"$@\" >> '" + log + "'\nif [ \"$1\" = lookup ]; then\n  case \"$5\" in antigravity-unified) printf '%s' '{\"unified\":true,\"token\":{}}';; *) exit 1;; esac\nfi\ncat >/dev/null\n"
	if err := os.WriteFile(tool, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := (agySecretTool{path: tool, user: agyKeyUnified}).Read(); err != nil || !agyUnified(got) {
		t.Fatalf("Read = %q, %v", got, err)
	}
	if _, err := (agySecretTool{path: tool, user: agyKeyUser}).Read(); !errors.Is(err, errAgyNoEntry) {
		t.Fatalf("the old entry, gone, read as %v", err)
	}
	if err := (agySecretTool{path: tool, user: agyKeyUnified}).Write(`{"unified":true}`); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(log)
	want := "lookup service gemini username antigravity-unified\nlookup service gemini username antigravity\n" +
		"store --label=Password for 'antigravity-unified' on 'gemini' service gemini username antigravity-unified\n"
	if string(b) != want {
		t.Fatalf("secret-tool was run with\n%s\nwant\n%s", b, want)
	}
}

// Google refuses Antigravity's old client a unified sign-in's refresh
// token (401 unauthorized_client, #10326); agy renews it itself, so it is
// taken as it is, with no request.
func TestAgyRenewLeavesUnifiedSignInsToAgy(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		rw.WriteHeader(http.StatusUnauthorized)
		_, _ = rw.Write([]byte(`{"error":"unauthorized_client","error_description":"Unauthorized"}`))
	}))
	t.Cleanup(srv.Close)
	old := googleTokenURL
	googleTokenURL = srv.URL
	t.Cleanup(func() { googleTokenURL = old })
	for _, exp := range []time.Time{time.Now().Add(time.Hour), time.Now().Add(-time.Hour)} {
		uv := agyUnifiedValue("u@x.com", "ru", "acc-u", exp)
		got, err := agyRenew(context.Background(), uv)
		if err != nil || got != uv {
			t.Fatalf("agyRenew = %q, %v", got, err)
		}
	}
	if n := asked.Load(); n != 0 {
		t.Fatalf("Google was asked %d times", n)
	}
}

// An account home whose agy (1.5.30, files) signed in on the unified
// track holds <token file>-unified only: it is that account's home.
func TestAgyAccountHomeFindsAUnifiedSignIn(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_STATE_HOME", base)
	cur := filepath.Join(base, agyStateDir, "accounts", "homeu0001")
	old := filepath.Join(base, agyOldStateDir, "accounts", "homeu0001")
	for _, f := range []string{agyTokenFile(cur) + "-unified", agyTokenFile(old)} {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := agyAccountHome("homeu0001"); got != cur {
		t.Fatalf("agyAccountHome = %q, want %q", got, cur)
	}
}

// The reporter's case end to end: an account whose home holds a unified
// sign-in (agy 1.5.30 in that home) is switched to; agy's keyring gets
// that sign-in as it is, with no request to Google, and the one agy had
// goes into the home on its own track. Switching back puts the unified
// one back into the home, flag and all.
func TestAgySwitchToAUnifiedSignIn(t *testing.T) {
	w := agyWorld(t, true)
	f := agyTokenFile(w.bHome)
	if err := os.Remove(f); err != nil {
		t.Fatal(err)
	}
	bv := agyUnifiedValue("b@x.com", "ru", "acc-b", time.Now().Add(-time.Minute))
	if err := os.WriteFile(f+"-unified", []byte(bv), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f+"-unified-session", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	was := w.kr.value
	if err := SwitchLogin(agyCLIID, "b@x.com"); err != nil {
		t.Fatal(err)
	}
	if w.kr.value != bv {
		t.Fatalf("the keyring holds %s", w.kr.value)
	}
	if n := w.google.Load(); n != 0 {
		t.Fatalf("Google was asked %d times", n)
	}
	if b, _ := os.ReadFile(f); string(b) != was {
		t.Fatalf("b's home holds %s, not the sign-in agy had", b)
	}
	if _, err := os.Stat(f + "-unified-session"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("b's home's agy would still read the unified sign-in: %v", err)
	}
	if got, err := agyFileSlots(w.bHome).Read(); err != nil || got != was {
		t.Fatalf("b's home reads %q, %v", got, err)
	}

	w.googleUp.Store(false)
	if err := SwitchLogin(agyCLIID, "a@x.com"); err != nil {
		t.Fatal(err)
	}
	if s, _ := agyParse(w.kr.value); s.Email != "a@x.com" {
		t.Fatalf("the keyring holds %s after switching back", w.kr.value)
	}
	if got, err := agyFileSlots(w.bHome).Read(); err != nil || got != bv {
		t.Fatalf("b's home reads %q, %v after switching back", got, err)
	}
	if _, err := os.Stat(f + "-unified-session"); err != nil {
		t.Fatalf("b's home's flag: %v", err)
	}
}

// agy's own account kept by the plugin (keptHome) on the unified track is
// given its home when a switch leaves it, not listed with no sign-in.
func TestAgySwitchKeepsAUnifiedOwnAccount(t *testing.T) {
	w := agyOutside(t, "")
	kh := agyAccountHome(agyKeptID("a@x.com"))
	kf := agyTokenFile(kh)
	if err := os.MkdirAll(filepath.Dir(kf), 0o700); err != nil {
		t.Fatal(err)
	}
	av := agyUnifiedValue("a@x.com", "ra", "acc-a", time.Now().Add(time.Hour))
	if err := os.WriteFile(kf+"-unified", []byte(av), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kf+"-unified-session", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	writePluginAuth(t, map[string]any{
		"agy-cli":        map[string]any{"type": "api", "key": "agy", "metadata": map[string]any{"email": "a@x.com"}},
		"agy-cli#bbbbbb": map[string]any{"type": "api", "key": "agy:homeb0001", "metadata": map[string]any{"email": "b@x.com", "agyHome": "homeb0001"}},
		"agy-cli#cccccc": map[string]any{"type": "api", "key": "agy:homec0001", "metadata": map[string]any{"email": "c@x.com", "agyHome": "homec0001"}},
	})
	f := agyTokenFile(agyAccountHome("homec0001"))
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(agyValue("c@x.com", "rb", "acc-c", time.Now().Add(-time.Minute))), 0o600); err != nil {
		t.Fatal(err)
	}
	Logins(agyCLIID)
	if err := SwitchLogin(agyCLIID, "c@x.com"); err != nil {
		t.Fatal(err)
	}
	if s, _ := agyParse(w.kr.value); s.Email != "c@x.com" {
		t.Fatalf("agy's keyring holds %s", s.Email)
	}
	m := agyAuthEmails(t)
	var aHome string
	for _, v := range m {
		if strings.HasPrefix(v, "a@x.com@") {
			aHome = strings.TrimPrefix(v, "a@x.com@")
		}
	}
	if aHome == "" {
		t.Fatalf("a has no home: %v", m)
	}
	h := agyAccountHome(aHome)
	if got, err := agyFileSlots(h).Read(); err != nil || got != av {
		t.Fatalf("a's home reads %q, %v", got, err)
	}
	if _, err := os.Stat(agyTokenFile(h) + "-unified-session"); err != nil {
		t.Fatalf("a's home's flag: %v", err)
	}
}
