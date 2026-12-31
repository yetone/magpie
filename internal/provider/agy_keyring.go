package provider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
)

// agy keeps its own Google sign-in where go-keyring puts it: an entry of
// service "gemini" in the system's keyring. Up to agy 1.5.29 that is user
// "antigravity", which the Antigravity app (2.x) reads too, so whichever
// account is in it is the account both are signed in to. agy 1.5.30 and
// later (AGY_UNIFIED_LOGIN, on unless set off) sign in on a "unified"
// track: user "antigravity-unified", read while the empty flag file
// .gemini/antigravity-unified-session is in agy's home, the old entry
// while it isn't (agySlots, as agy's own slottedTokenStorage chooses).
// The value is JSON
// ({"token":{access_token,refresh_token,expiry,…},"auth_method":"consumer",
// "id_token_email":…, and "unified":true on the new track}); on macOS go-keyring writes it behind
// "go-keyring-base64:" (an older one hex-encoded it behind
// "go-keyring-encoded:"), on Windows as the credential's bytes, on Linux
// to the Secret Service as it is. Where agy has no keyring to use (WSL, a
// Linux with no D-Bus session) it keeps the same JSON in a file instead,
// .gemini/antigravity-cli/antigravity-oauth-token under its home, the
// unified track's in that name + "-unified", its flag that name +
// "-unified-session" (agyFileSlots). A Linux desktop's agy reads those files
// too for an hour after its keyring didn't answer in time, and over SSH
// (agyDesktopSlots).
//
// magpie writes it only to switch agy to another of its accounts
// (agy_switch.go, Provider.SwitchOnly), and only in place: macOS' item is
// updated (add-generic-password -U, which keeps its access list, so agy
// still reads it without asking), never deleted and added again;
// Windows' credential is written over by CredWriteW; Linux' item is
// stored over by secret-tool, the file replaced by a rename.
const (
	agyKeyService = "gemini"
	agyKeyUser    = "antigravity"
	// agyKeyUnified is agy 1.5.30's entry for the unified track
	// (plugins#2578, #10326)
	agyKeyUnified = "antigravity-unified"
)

// agyKeyring is agy's own sign-in where this computer keeps it. Read
// answers the JSON, errAgyNoEntry when there is none; any other error
// means it couldn't be read, which says nothing of what is there.
type agyKeyring interface {
	Read() (string, error)
	Write(value string) error
	// Where names it for a message: "macOS' keychain", a file's path, …
	Where() string
}

var errAgyNoEntry = errors.New("agy has no sign-in stored")

// agyEnvSignIns are what agy signs in with in place of its stored
// sign-in: a Gemini or Google API key, Application Default Credentials,
// Vertex AI. Set, the keyring isn't what agy runs on.
var agyEnvSignIns = []string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "AGY_ADC_AUTH", "GOOGLE_GENAI_USE_VERTEXAI"}

// agyKeyringHere is agy's sign-in store on this computer; a var so tests
// put a stand-in in its place and never reach the real one.
var agyKeyringHere = agySystemKeyring

func agySystemKeyring() (agyKeyring, error) {
	for _, k := range agyEnvSignIns {
		if os.Getenv(k) != "" {
			return nil, fmt.Errorf("agy signs in with %s here, not with an account in the keyring", k)
		}
	}
	if settings.KeychainOff() && (runtime.GOOS != "linux" || !agyLinuxUsesFile()) {
		return nil, errKeychainOff
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	if runtime.GOOS == "linux" && agyLinuxUsesFile() {
		return agyFileSlots(home), nil
	}
	legacy, err := agyEntryHere(agyKeyUser)
	if err != nil {
		return nil, err
	}
	unified, err := agyEntryHere(agyKeyUnified)
	if err != nil {
		return nil, err
	}
	s := agySlots{legacy: legacy, unified: unified, flag: agyUnifiedFlag(home)}
	if runtime.GOOS == "linux" {
		return agyDesktopSlots{agySlots: s, home: home}, nil
	}
	return s, nil
}

// agyEntryHere is the system keyring's entry of service "gemini" and
// user user; a var so tests put stand-ins in its place and never reach
// the real one.
var agyEntryHere = agySystemEntry

func agySystemEntry(user string) (agyKeyring, error) {
	switch runtime.GOOS {
	case "darwin":
		return agyMacKeychain{user: user}, nil
	case "windows":
		return agyWinCredential{user: user}, nil
	case "linux":
		p, err := exec.LookPath("secret-tool")
		if err != nil {
			return nil, errors.New("magpie needs secret-tool (libsecret-tools) to switch agy's account here")
		}
		return agySecretTool{path: p, user: user}, nil
	}
	return nil, fmt.Errorf("magpie doesn't switch agy's account on %s", runtime.GOOS)
}

// agyUnifiedFlag is the file whose being there has an agy whose home is
// home read its keyring's unified entry (codeassistclient's
// DefaultUnifiedSessionFlagPath: .gemini/<name>-unified-session).
func agyUnifiedFlag(home string) string {
	return filepath.Join(home, ".gemini", agyKeyUnified+"-session")
}

// agySlots is agy's sign-in as agy 1.5.30 and later keep it: the entry
// from before (legacy) and the unified one, with flag the file that
// says which agy reads. agy reads the unified entry while flag is there
// and the legacy one while it isn't; saving a unified sign-in it writes
// the unified entry, then the flag; saving one that isn't, the legacy
// entry, then takes the flag away (and the unified entry with it).
type agySlots struct {
	legacy, unified agyKeyring
	flag            string
}

func (s agySlots) Where() string { return s.legacy.Where() }

// onUnified is whether agy reads the unified entry. A flag that can't be
// looked at says nothing of which: agy itself refuses to go on then.
func (s agySlots) onUnified() (bool, error) {
	_, err := os.Stat(s.flag)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	}
	return false, fmt.Errorf("magpie can't tell which of agy's sign-ins agy reads (%v)", err)
}

// Read is the entry agy reads, or the other when that one holds none: a
// unified entry with its flag gone, or a legacy one beside a flag agy
// left, is still the sign-in there is. An entry that can't be read is
// that error, never "none" with the other read in its place.
func (s agySlots) Read() (string, error) {
	uni, err := s.onUnified()
	if err != nil {
		return "", err
	}
	first, second := s.legacy, s.unified
	if uni {
		first, second = s.unified, s.legacy
	}
	v, err := first.Read()
	if !errors.Is(err, errAgyNoEntry) {
		return v, err
	}
	return second.Read()
}

// Write puts value where agy reads it, on its own track as agy saves it:
// a unified sign-in into the unified entry, then the flag made; one from
// before into the legacy entry, then the flag taken away. The unified
// entry agy would delete then is left as it is (a backup of sorts; agy
// reads it no more), so a switch never deletes a sign-in.
func (s agySlots) Write(value string) error {
	if agyUnified(value) {
		if err := s.unified.Write(value); err != nil {
			return err
		}
		return agyMarkUnified(s.flag)
	}
	if err := s.legacy.Write(value); err != nil {
		return err
	}
	if err := os.Remove(s.flag); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("agy would still read its unified sign-in: %w", err)
	}
	return nil
}

// agyMarkUnified makes the flag, empty and the user's alone, as agy's
// markUnifiedFlag does; one there already is left as it is.
func agyMarkUnified(flag string) error {
	if err := os.MkdirAll(filepath.Dir(flag), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(flag, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

// agyUnified is whether a stored sign-in is agy's unified track's
// ("unified": true), which agy keeps in the unified entry.
func agyUnified(value string) bool {
	var v struct {
		Unified bool `json:"unified"`
	}
	return json.Unmarshal([]byte(value), &v) == nil && v.Unified
}

// agyFileSlots is the sign-in agy whose home is home keeps in files, where
// it uses no keyring: agyTokenFile and its unified track's beside it
// (auth's CLIUnifiedTokenFilePath and CLIUnifiedSessionFlagPath).
func agyFileSlots(home string) agySlots {
	f := agyTokenFile(home)
	return agySlots{legacy: agyFileStore{path: f}, unified: agyFileStore{path: f + "-unified"}, flag: f + "-unified-session"}
}

// agyKeyringGoneFor is how long agy keeps to its files after a keyring
// that didn't answer in time ("a keyring timeout was recorded within the
// last 1h0m0s", agy 1.6.4's composite_token_storage.go).
const agyKeyringGoneFor = time.Hour

// agyKeyringGone is the file agy whose home is home records that in.
func agyKeyringGone(home string) string {
	return filepath.Join(home, ".gemini", "antigravity-cli", "cache", "antigravity-keyring-unavailable")
}

// agyDesktopSlots is agy's sign-in on a Linux with a Secret Service: its
// keyring's entries, and the files agy reads in their place while it holds
// the keyring for gone (agyKeyringGone). A switch that wrote the keyring
// alone left such an agy on the account before, for up to an hour (#12039).
type agyDesktopSlots struct {
	agySlots
	home string
}

// onFiles is whether agy reads its files now.
func (s agyDesktopSlots) onFiles() bool {
	st, err := os.Stat(agyKeyringGone(s.home))
	return err == nil && time.Since(st.ModTime()) < agyKeyringGoneFor && agySignedInAt(s.home)
}

func (s agyDesktopSlots) Where() string {
	if s.onFiles() {
		return agyFileSlots(s.home).Where()
	}
	return s.agySlots.Where()
}

func (s agyDesktopSlots) Read() (string, error) {
	if s.onFiles() {
		return agyFileSlots(s.home).Read()
	}
	return s.agySlots.Read()
}

// Write puts value in the keyring, and a keyring that doesn't take it is
// that error with nothing else changed. One that does is back: files with
// a sign-in get value too (an agy over SSH reads them whatever the keyring
// does), none is made where there is none, and agy's note is taken away.
func (s agyDesktopSlots) Write(value string) error {
	if err := s.agySlots.Write(value); err != nil {
		return err
	}
	if agySignedInAt(s.home) {
		if err := agyFileSlots(s.home).Write(value); err != nil {
			return fmt.Errorf("agy would still read the sign-in in its file: %w", err)
		}
	}
	if err := os.Remove(agyKeyringGone(s.home)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("agy would still not read its keyring: %w", err)
	}
	return nil
}

// agySignedInAt says an agy whose home is home keeps a sign-in in a file,
// on either track.
func agySignedInAt(home string) bool {
	f := agyTokenFile(home)
	for _, p := range []string{f, f + "-unified"} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// agyLinuxUsesFile says agy keeps its sign-in in its file rather than the
// Secret Service on this Linux: under WSL, or with no D-Bus session.
var agyLinuxUsesFile = func() bool {
	if os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != "" {
		return true
	}
	if _, err := os.Stat("/proc/sys/fs/binfmt_misc/WSLInterop"); err == nil {
		return true
	}
	return os.Getenv("DBUS_SESSION_BUS_ADDRESS") == ""
}

// agyTokenFile is where an agy whose home is home keeps its sign-in when
// it uses no keyring, on the track from before 1.5.30 (agyFileSlots has
// both): agy's own under the user's home on such a computer,
// and every account the agy-cli plugin signed in to under that account's
// home (agyAccountHome).
func agyTokenFile(home string) string {
	return filepath.Join(home, ".gemini", "antigravity-cli", "antigravity-oauth-token")
}

// agyDecode is a stored value's JSON as go-keyring wrote it.
func agyDecode(raw string) string {
	v := strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(v, "go-keyring-base64:"):
		if b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(v, "go-keyring-base64:")); err == nil {
			return string(b)
		}
	case strings.HasPrefix(v, "go-keyring-encoded:"):
		if b, err := hex.DecodeString(strings.TrimPrefix(v, "go-keyring-encoded:")); err == nil {
			return string(b)
		}
	}
	return v
}

// agyKeyWait bounds one run of the tool that reads or writes the keyring.
var agyKeyWait = 15 * time.Second

// agyMacKeychain is the login keychain's generic password, through
// `security` as go-keyring runs it: the item's access list names
// `security`, so agy, which reads it through `security` too, still reads
// it without a prompt after magpie wrote it.
type agyMacKeychain struct{ user string }

func (agyMacKeychain) Where() string { return "macOS' keychain" }

func (k agyMacKeychain) Read() (string, error) {
	b, err := securityKeychain{}.Find(agyKeyService, k.user)
	if errors.Is(err, fs.ErrNotExist) {
		return "", errAgyNoEntry
	}
	if err != nil {
		return "", err
	}
	return agyDecode(string(b)), nil
}

// Write updates the item in place (securityAdd), its secret on no command
// line another process can read. The value goes base64-encoded behind
// go-keyring's prefix, which agy decodes.
func (k agyMacKeychain) Write(value string) error {
	if _, err := securityAdd(agyKeyWait, agyKeyService, k.user, "go-keyring-base64:"+base64.StdEncoding.EncodeToString([]byte(value))); err != nil {
		return errors.New("the keychain didn't take agy's sign-in")
	}
	return nil
}

// agyFileStore is agy's file sign-in, replaced whole by a rename.
type agyFileStore struct{ path string }

func (f agyFileStore) Where() string { return f.path }

func (f agyFileStore) Read() (string, error) {
	b, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", errAgyNoEntry
	}
	if err != nil {
		return "", err
	}
	return agyDecode(string(b)), nil
}

func (f agyFileStore) Write(value string) error {
	return writePrivateQuiet(f.path, []byte(value))
}

// agySecretTool is the Secret Service's item go-keyring keeps, by its
// attributes service and username.
type agySecretTool struct{ path, user string }

func (agySecretTool) Where() string { return "the Secret Service" }

func (s agySecretTool) Read() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), agyKeyWait)
	defer cancel()
	cmd := proc.CommandContext(ctx, s.path, "lookup", "service", agyKeyService, "username", s.user)
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	out, err := proc.OutputOf(cmd)
	var exit *exec.ExitError
	switch {
	case err == nil && len(bytes.TrimSpace(out)) > 0:
		return agyDecode(string(out)), nil
	// secret-tool exits 1 saying nothing when no item matches; a keyring
	// it couldn't reach it says so
	case errors.As(err, &exit) && exit.ExitCode() == 1 && strings.TrimSpace(errOut.String()) == "" && ctx.Err() == nil:
		return "", errAgyNoEntry
	}
	return "", errors.New("the Secret Service didn't give agy's sign-in to magpie")
}

func (s agySecretTool) Write(value string) error {
	ctx, cancel := context.WithTimeout(context.Background(), agyKeyWait)
	defer cancel()
	cmd := proc.CommandContext(ctx, s.path, "store", "--label=Password for '"+s.user+"' on '"+agyKeyService+"'",
		"service", agyKeyService, "username", s.user)
	cmd.Stdin = strings.NewReader(value)
	if err := proc.RunOf(cmd); err != nil {
		return errors.New("the Secret Service didn't take agy's sign-in")
	}
	return nil
}

// agyWinCredential is Credential Manager's generic credential
// "gemini:<user>", its blob the value's bytes as they are.
type agyWinCredential struct{ user string }

func (agyWinCredential) Where() string { return "Windows' Credential Manager" }

func (c agyWinCredential) Read() (string, error) {
	b, err := agyCredRead(agyKeyService + ":" + c.user)
	if err != nil {
		return "", err
	}
	return agyDecode(string(b)), nil
}

func (c agyWinCredential) Write(value string) error {
	return agyCredWrite(agyKeyService+":"+c.user, c.user, []byte(value))
}
