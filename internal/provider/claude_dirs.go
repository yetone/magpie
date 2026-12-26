package provider

// A saved Claude account in use beside the one Claude Code is signed in to
// runs Claude Code in a config directory of its own (CLAUDE_CONFIG_DIR): its
// sign-in is put there once, from logins.json, and from then on Claude Code
// keeps it, refreshing it as it does its own. magpie never refreshes a
// Claude sign-in nor asks Anthropic anything with one; it only reads back
// what Claude Code left, so logins.json follows.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/claudelock"
	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/settings"
	"golang.org/x/text/unicode/norm"
)

// claudeDirsRoot holds the saved Claude accounts' config directories, and
// the sign-ins being made.
func claudeDirsRoot() string { return filepath.Join(filepath.Dir(Path()), "claude-accounts") }

// claudeAccountDir is the config directory a saved Claude account runs
// Claude Code in.
func claudeAccountDir(user string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(user))))
	return filepath.Join(claudeDirsRoot(), hex.EncodeToString(sum[:])[:16])
}

// claudeDirService is the keychain item Claude Code keeps its sign-in in
// when CLAUDE_CONFIG_DIR is dir: its own name, told apart by the directory.
func claudeDirService(dir string) string {
	sum := sha256.Sum256([]byte(norm.NFC.String(dir)))
	return "Claude Code-credentials-" + hex.EncodeToString(sum[:])[:8]
}

// errClaudeKeychainUnread is a saved Claude account's keychain item that
// `security` couldn't read, though it may be there: the login keychain out
// of reach (an ssh session, errSecInteractionNotAllowed, exit 36), locked,
// or its prompt turned down. What the item holds is unknown, so the file
// beside it says nothing either: Claude Code empties that file once it
// keeps the sign-in in the keychain, and an emptied file read in its
// place was taken for a sign-in Anthropic refused: the account was
// marked "sign in again" and passed over while Claude Code itself still
// ran on it.
var errClaudeKeychainUnread = errors.New("the keychain holding this Claude account's sign-in couldn't be read (out of reach from this session, or locked); nothing was changed")

// errClaudeKeychainLeft is errClaudeKeychainUnread for a keychain left
// alone on purpose (MAGPIE_NO_KEYCHAIN): unknown the same way, said as
// what it is.
var errClaudeKeychainLeft error = claudeKeychainLeft{}

type claudeKeychainLeft struct{}

func (claudeKeychainLeft) Error() string {
	return "this Claude sign-in may be in the keychain, which magpie leaves alone while MAGPIE_NO_KEYCHAIN is set; nothing was changed"
}

func (claudeKeychainLeft) Is(target error) bool {
	return target == errClaudeKeychainUnread || target == errKeychainOff
}

// readClaudeDir is the sign-in Claude Code keeps in config directory dir,
// where it looks first: the keychain on a Mac, then the file. A keychain
// that couldn't be read is unknown, not empty (readClaudeDirErr).
func readClaudeDir(dir string) (claudeCredentials, bool) {
	c, ok, _ := readClaudeDirErr(dir)
	return c, ok
}

// readClaudeDirErr is readClaudeDir, with errClaudeKeychainUnread when the
// keychain item couldn't be read for any reason other than its not being
// there: then neither the item nor the file beside it is read. A
// .credentials.json that is there but can't be read, or isn't whole JSON,
// is errClaudeDirUnread.
func readClaudeDirErr(dir string) (claudeCredentials, bool, error) {
	if settings.AccountDiscoveryOff() {
		return claudeCredentials{}, false, nil
	}
	if claudeKeychain {
		// apart from the caller, who holds logins.json.lock (#9846): one
		// still waiting for an answer is unknown, as any read not answered
		out, err := keychainHeld(keychainAsk, "find-generic-password", "-s", claudeDirService(dir), "-a", claudeKeychainAccount(), "-w")
		if err == nil {
			b, _ := keychainText(bytes.TrimSpace(out))
			c, ok := parseClaudeCredentials(b)
			if c.raw == nil {
				return claudeCredentials{}, false, errClaudeKeychainUnread
			}
			// the item there is the sign-in, emptied or not: Claude
			// Code reads no file beside it
			return c, ok, nil
		} else if errors.Is(err, errKeychainOff) {
			// the keychain left alone (MAGPIE_NO_KEYCHAIN): a sign-in in
			// the file is the one there is, and none is unknown, as
			// Claude Code may keep it in the item unread
			b, _ := readAccountFile(filepath.Join(dir, ".credentials.json"))
			if c, ok := parseClaudeCredentials(b); ok {
				return c, true, nil
			}
			return claudeCredentials{}, false, errClaudeKeychainLeft
		} else if !keychainItemMissing(err) {
			return claudeCredentials{}, false, errClaudeKeychainUnread
		}
	}
	b, err := readAccountFile(filepath.Join(dir, ".credentials.json"))
	if os.IsNotExist(err) {
		return claudeCredentials{}, false, nil
	}
	if err != nil {
		return claudeCredentials{}, false, errClaudeDirUnread
	}
	c, ok := parseClaudeCredentials(b)
	if c.raw == nil {
		// not whole JSON: being written (errClaudeDirUnread)
		return claudeCredentials{}, false, errClaudeDirUnread
	}
	return c, ok, nil
}

// clearClaudeDir takes the sign-in out of config directory dir, so the one
// it was moved to is its only holder.
func clearClaudeDir(dir string) {
	if discoveryOff() {
		return
	}
	if claudeKeychain {
		if _, err := securityRun(keychainWait, false, "delete-generic-password", "-s", claudeDirService(dir), "-a", claudeKeychainAccount()); err == nil {
			// a read of the item answered before it went, and not taken yet,
			// is not handed out after
			forgetKeychainRuns()
		}
	}
	_ = os.Remove(filepath.Join(dir, ".credentials.json"))
}

// forgetClaudeDir removes a saved account's config directory altogether.
// ClaudeHandedOver is told of a saved Claude account switched in to Claude
// Code itself, whose directory forgetClaudeDir has just removed: a Claude
// Code still running there (the gateway's, waiting for its conversation's
// next turn) holds the refresh token that is Claude Code's own now, and a
// refresh of it there would leave Claude Code's copy refused, the account
// signed out (0xAncientTwo on X). The gateway sets it.
var ClaudeHandedOver func(user string)

func claudeHandedOver(user string) {
	if f := ClaudeHandedOver; f != nil {
		f(user)
	}
}

func forgetClaudeDir(user string) {
	dir := claudeAccountDir(user)
	clearClaudeDir(dir)
	_ = os.RemoveAll(dir)
}

// claudeDirRuns are the runs magpie waits on in a saved Claude account's
// config directory (inSavedClaudeDir), by account: its /usage, a warm-up.
// Claude Code may refresh the sign-in it keeps there as it runs, spending
// the refresh token, so the account isn't handed over to Claude Code
// itself (switchSavedLogin) until they end: Claude Code's own copy would
// be the spent one. Two Claude Codes in one directory don't both refresh
// it: Claude Code takes a lock in its config directory to refresh, and
// reads the sign-in again once it has it.
var claudeDirRuns struct {
	sync.Mutex
	m map[string]*sync.RWMutex
}

func claudeDirRun(user string) *sync.RWMutex {
	key := strings.ToLower(strings.TrimSpace(user))
	claudeDirRuns.Lock()
	defer claudeDirRuns.Unlock()
	if claudeDirRuns.m == nil {
		claudeDirRuns.m = map[string]*sync.RWMutex{}
	}
	mu := claudeDirRuns.m[key]
	if mu == nil {
		mu = &sync.RWMutex{}
		claudeDirRuns.m[key] = mu
	}
	return mu
}

// claudeDirRun is this magpie's own runs only: a switch from another
// magpie process (`magpie accounts switch` while the app reads a card)
// didn't wait for them, and handed Claude Code the refresh token a run of
// the app's could still spend (#4532). So each run also holds a lock file
// of its own beside the account's directory, for as long as it runs, and
// a switch waits on every one of them (waitClaudeRuns). A file whose
// holder ended without removing it is free, and taken out.

// claudeRunWait is how long a switch waits for runs in the account's
// directory: a /usage or a warm-up takes seconds.
var claudeRunWait = 90 * time.Second

var claudeRunSeq atomic.Int64

// runMarkTag tells this process's run marks from another's with its pid.
var runMarkTag = func() string {
	b := make([]byte, 4)
	rand.Read(b)
	return hex.EncodeToString(b)
}()

// claudeRunMarks matches the lock files of the runs in user's directory.
func claudeRunMarks(user string) string { return claudeAccountDir(user) + ".run-*.lock" }

// markClaudeRun holds a lock file of this run's own, released as it ends.
func markClaudeRun(user string) (release func()) {
	// named past the pid and the count: another pod's magpie on the same
	// volume has pid 1 too, and would take this one's name, fail its lock
	// and remove the file this run holds
	path := fmt.Sprintf("%s.run-%d-%d-%s.lock", claudeAccountDir(user), os.Getpid(), claudeRunSeq.Add(1), runMarkTag)
	unlock, held := filelock.Lock(path, 0)
	if !held {
		_ = os.Remove(path)
		return func() {}
	}
	return func() {
		unlock()
		_ = os.Remove(path)
	}
}

// errClaudeRunning is a run in the account's directory past claudeRunWait.
var errClaudeRunning = errors.New("Claude Code is still running on this account for magpie (its usage or a warm-up): try again in a moment")

// waitClaudeRuns waits until no process runs Claude Code in user's
// directory for magpie.
func waitClaudeRuns(user string) error {
	marks, _ := filepath.Glob(claudeRunMarks(user))
	deadline := time.Now().Add(claudeRunWait)
	for _, m := range marks {
		start := time.Now()
		wait := max(time.Until(deadline), 0)
		unlock, held := filelock.Lock(m, wait)
		if !held {
			if time.Since(start) >= wait {
				return errClaudeRunning
			}
			continue // a file system without locks: nothing to wait on
		}
		unlock()
		_ = os.Remove(m) // its run has ended
	}
	return nil
}

// inSavedClaudeDir runs f with the config directory of the saved Claude
// account user (claudeSavedDir), and keeps what Claude Code made of the
// sign-in there in logins.json once it is done: a refreshed one is the
// account's now, the one it replaced spent.
func inSavedClaudeDir(user string, f func(dir string) error) error {
	mu := claudeDirRun(user)
	mu.RLock()
	defer mu.RUnlock()
	defer markClaudeRun(user)()
	dir, err := claudeSavedDir(user)
	if err != nil {
		return err
	}
	defer syncSavedClaude(user)
	return f(dir)
}

// syncSavedClaude brings the saved Claude account user in logins.json up
// to what Claude Code keeps in its config directory, making nothing there.
func syncSavedClaude(user string) {
	savedTokenMu.Lock()
	defer savedTokenMu.Unlock()
	loginsMu.Lock()
	defer loginsMu.Unlock()
	ls := readLogins()
	for i := range ls {
		if ls[i].Agent == "claude" && strings.EqualFold(ls[i].User, user) {
			if claudeSetupToken(ls[i].Auth) != "" {
				return // Claude Code keeps no sign-in of its own there
			}
			if _, changed, err := syncClaudeDir(&ls[i]); err == nil && changed {
				_ = writeLogins(ls)
			}
			return
		}
	}
}

// readSavedClaudeUsage is the allowance of the saved Claude account user:
// Claude Code's /usage run in the account's own config directory, through
// the account's own proxy. Claude Code's own sign-in isn't touched.
func readSavedClaudeUsage(ctx context.Context, user string) ([]QuotaWindow, error) {
	ws := []QuotaWindow{}
	if claudeTokenAccount(user) {
		// its /usage shows the API cost view, which would read as no
		// allowance at all: unknown, not run
		return ws, errClaudeSetupToken
	}
	err := inSavedClaudeDir(user, func(dir string) error {
		var err error
		ws, err = readClaudeUsage(ViaLogin(ctx, "claude", user), dir)
		return err
	})
	return ws, err
}

// claudeSavedDir is the config directory to run Claude Code in for the
// saved account user: its sign-in is put there from logins.json when there
// is none yet, and what Claude Code has made of it since is read back. An
// account that can't be used (claudeSignedOut) gets none.
//
// The sign-in isn't put there while a Claude Code there refreshes one,
// which would write its own over it (#11245). That is waited for here, with
// none of magpie's locks held.
func claudeSavedDir(user string) (string, error) {
	deadline := time.Now().Add(claudelock.Wait)
	for {
		dir, err := claudeSavedDirNow(user)
		if !errors.Is(err, errClaudeLocked) || !time.Now().Before(deadline) {
			return dir, err
		}
		time.Sleep(claudeDirLockPoll)
	}
}

// claudeDirLockPoll is how often claudeSavedDir asks for the locks again.
const claudeDirLockPoll = 100 * time.Millisecond

// claudeSavedDirNow is claudeSavedDir that doesn't wait: errClaudeLocked
// when the sign-in has to be put there and a Claude Code is refreshing one.
func claudeSavedDirNow(user string) (string, error) {
	savedTokenMu.Lock()
	defer savedTokenMu.Unlock()
	loginsMu.Lock()
	defer loginsMu.Unlock()
	ls := readLogins()
	i := -1
	for j := range ls {
		if ls[j].Agent == "claude" && strings.EqualFold(ls[j].User, user) {
			i = j
		}
	}
	if i < 0 {
		return "", fmt.Errorf("no saved claude account %q", user)
	}
	if ls[i].Held && ClaudeIsolated() {
		return "", errors.New(claudeIsolatedLapse)
	}
	if ls[i].Held {
		// Claude Code's own, though a read just now found it signed in to
		// none (claudeSignInUnsure): put here too, a second Claude Code
		// would refresh the refresh token it holds and sign it out
		return "", fmt.Errorf(errClaudeHeld, user)
	}
	if claudeSetupToken(ls[i].Auth) != "" {
		// no sign-in to put there: the token goes in Claude Code's
		// environment (ClaudeDirToken)
		if why := claudeSignedOut(ls[i]); why != "" {
			return "", errors.New(why)
		}
		return claudeTokenDir(user)
	}
	dir := claudeAccountDir(user)
	has, changed, err := syncClaudeDir(&ls[i])
	if err != nil {
		return "", err
	}
	why, now := claudeSignedOut(ls[i]), time.Now()
	if why != "" && !claudeRetryDue(ls[i], now) {
		if changed {
			if err := writeLogins(ls); err != nil {
				return "", err
			}
		}
		return "", errors.New(why)
	}
	if !has {
		// asked before the try below is taken, which a wait would spend
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		release, err := claudeRefreshLocksIn(dir, 0)
		if err != nil {
			return "", err
		}
		defer release()
		if ls[i].DirMark == "" {
			ls[i].DirMark, changed = newClaudeDirMark(), true
		}
	}
	if why != "" {
		// a refusal not known to be one, due to be tried: this run is
		// the try, and the next waits (claudeRetryClaim)
		claudeRetryClaim(&ls[i], now)
		changed = true
	}
	if changed {
		if err := writeLogins(ls); err != nil {
			return "", err
		}
	}
	if has {
		claudeOnboarded(dir, nil)
		return dir, nil
	}
	c, _ := parseClaudeCredentials(ls[i].Auth)
	b, err := c.marshal()
	if err != nil {
		return "", err
	}
	// the sign-in that was there is out first, so the one the saved login
	// has is the directory's only holder: an older one left in the
	// directory's keychain item would shadow the fresh file on a Mac, and
	// be read back over it the next look. Nothing there, this removes
	// nothing.
	clearClaudeDir(dir)
	if err := writePrivate(claudeDirMarkPath(dir), []byte(ls[i].DirMark+"\n")); err != nil {
		return "", err
	}
	if err := writePrivate(filepath.Join(dir, ".credentials.json"), append(b, '\n')); err != nil {
		return "", err
	}
	// who it is, as Claude Code keeps it beside a sign-in it made
	var acct map[string]any
	if len(ls[i].Profile) > 0 && json.Unmarshal(ls[i].Profile, &acct) != nil {
		acct = nil
	}
	claudeOnboarded(dir, acct)
	return dir, nil
}

// claudeOnboarded marks Claude Code's onboarding done in config directory
// dir's .claude.json, as Claude Code does once a person has gone through
// it. Without the mark its interactive mode starts on its first-run
// screens, and from 2.1.316 on one that asks for a login method beside a
// sign-in that works (Jaxxxxnn on X), which a run can only end on. A
// directory -p alone ran in, or one made before magpie wrote the mark,
// has a .claude.json without it, so the mark is added to what is there,
// every other key kept. A new file gets the account's profile (acct) too.
// A file that can't be read or parsed, which Claude Code may be writing,
// is left as it is.
func claudeOnboarded(dir string, acct map[string]any) {
	profile := filepath.Join(dir, ".claude.json")
	b, err := os.ReadFile(profile)
	if os.IsNotExist(err) {
		m := map[string]any{"hasCompletedOnboarding": true}
		if acct != nil {
			m["oauthAccount"] = acct
		}
		pb, _ := json.MarshalIndent(m, "", "  ")
		_ = writePrivate(profile, append(pb, '\n'))
		return
	}
	if err != nil {
		return
	}
	var m map[string]any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber() // Claude Code's numbers go back as they were written
	if d.Decode(&m) != nil || m == nil {
		return
	}
	if done, _ := m["hasCompletedOnboarding"].(bool); done {
		return
	}
	m["hasCompletedOnboarding"] = true
	pb, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return
	}
	_ = writePrivate(profile, append(pb, '\n'))
}

// claudeTrustMu keeps two runs' ClaudeTrustFolder from writing one
// .claude.json at once.
var claudeTrustMu sync.Mutex

// ClaudeTrustFolder records, in saved account config directory dir, that
// Claude Code may work in a folder (magpie's own, or a caller's), which
// keys names as Claude Code keys its projects (2.1.316: the folder's
// path, on Windows with forward slashes,
// "C:/Users/<me>/AppData/Local/Temp/magpie-claude-work"), as Claude Code
// itself records it once the trust question is answered yes. On mydosu's Windows (#4830) a saved account's directory had no
// such entry, and every /usage read of that account waited out its time
// on the question.
// Only a directory of magpie's saved accounts is written, never the
// user's own ~/.claude.json; every other key is kept, and a file that
// can't be read or parsed, which Claude Code may be writing, is left as it
// is.
func ClaudeTrustFolder(dir string, keys ...string) error {
	root := filepath.Clean(claudeDirsRoot())
	dir = filepath.Clean(dir)
	if rel, err := filepath.Rel(root, dir); err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.ContainsAny(rel, `/\`) {
		return fmt.Errorf("%s is not a saved Claude account's folder", dir)
	}
	claudeTrustMu.Lock()
	defer claudeTrustMu.Unlock()
	profile := filepath.Join(dir, ".claude.json")
	m := map[string]any{}
	b, err := os.ReadFile(profile)
	switch {
	case os.IsNotExist(err):
	case err != nil:
		return err
	default:
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber() // Claude Code's numbers go back as they were written
		if err := d.Decode(&m); err != nil || m == nil {
			return fmt.Errorf("%s can't be read: %v", profile, err)
		}
	}
	projects, ok := m["projects"].(map[string]any)
	if !ok {
		if _, there := m["projects"]; there {
			return fmt.Errorf("%s has projects that aren't an object", profile)
		}
		projects = map[string]any{}
	}
	changed := false
	for _, k := range keys {
		if k == "" {
			continue
		}
		p, ok := projects[k].(map[string]any)
		if !ok {
			p = map[string]any{}
		}
		if t, _ := p["hasTrustDialogAccepted"].(bool); t {
			continue
		}
		p["hasTrustDialogAccepted"] = true
		projects[k] = p
		changed = true
	}
	if !changed {
		return nil
	}
	m["projects"] = projects
	pb, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writePrivate(profile, append(pb, '\n'))
}

// syncClaudeDir brings the saved Claude login l up to what Claude Code
// keeps in the account's config directory: the sign-in it refreshed to
// there, or, when it emptied that sign-in, Anthropic's refusal of the one
// l has. What a run on an older sign-in of l left there is neither
// (readClaudeDirOf). has says the directory holds a sign-in to run on; changed, that l
// changed.
func syncClaudeDir(l *savedLogin) (has, changed bool, err error) {
	dir := claudeAccountDir(l.User)
	c, ok, err := readClaudeDirOf(*l)
	unread := errors.Is(err, errClaudeDirUnread)
	if unread && !claudeDirUnsure(dir, true) {
		// unreadable for longer than a write takes: no sign-in being
		// written, but a file left broken, made again from the saved one
		err = nil
	} else if !unread {
		claudeDirUnsure(dir, false)
	}
	if err != nil {
		// unknown: nothing is marked refused, and the caller makes no
		// directory sign-in from the saved one either — a file there
		// would be a second holder of the refresh token beside the
		// keychain's, and whichever refreshed first would sign the
		// other out
		return false, false, err
	}
	switch {
	case ok:
		// a directory sign-in older than the saved one (#6391): the
		// directory was made again behind a switch (#4750) and the holder
		// the agent itself runs on refreshed meanwhile, so the directory's
		// is spent. Taking it would replace the fresh sign-in with the
		// spent one, and the next refresh in the directory would empty it,
		// the account signed out. has=false has claudeSavedDir make the
		// directory from the saved one instead, as when it holds none.
		if old, ook := parseClaudeCredentials(l.Auth); ook && old.OAuth.ExpiresAt > 0 &&
			c.OAuth.ExpiresAt > 0 && c.OAuth.ExpiresAt < old.OAuth.ExpiresAt {
			return false, false, nil
		}
		changed, err = takeClaudeDir(l, c)
		return true, changed, err
	case c.cleared():
		return false, refuseClaudeLogin(l, claudeLoginVersion(*l)), nil
	}
	return false, false, nil
}

// takeClaudeDir puts the sign-in Claude Code keeps in an account's config
// directory into its saved login, and says whether that changed it. A
// sign-in Claude Code renewed only the plan of, its tokens the same,
// changes it too: Claude Code writes the tier its profile read now beside
// the tokens it holds, and the account's plan is read from it
// (claudePlanShown), with the plan name Claude Code kept in the
// directory's profile.
func takeClaudeDir(l *savedLogin, c claudeCredentials) (bool, error) {
	plan := l.Plan
	var profile json.RawMessage
	profileChanged := false
	if c.OAuth.SubscriptionType != "" {
		var acct map[string]any
		if len(l.Profile) > 0 {
			_ = json.Unmarshal(l.Profile, &acct)
		}
		// the profile Claude Code keeps in the account's own directory,
		// which it read with this sign-in, when it names a plan
		// or its organization's Max tier: kept as the login's profile,
		// so the plan holds when the logins are read again (#8150)
		if d := claudeDirAccount(claudeAccountDir(l.User)); d != nil {
			maxTier := claudeProfileTier(d, l.User) != ""
			if claudeShownPlan(d) != "" || maxTier {
				acct = d
			}
			if maxTier {
				profile, _ = json.Marshal(d)
				profileChanged = !bytes.Equal(profile, l.Profile)
			}
		}
		tier := c.OAuth.RateLimitTier
		if profileTier := claudeProfileTier(acct, l.User); profileTier != "" {
			tier = profileTier
		}
		plan = claudePlanShown(c.OAuth.SubscriptionType, tier, claudeShownPlan(acct))
		if claudeUltraSince(plan, acct) && claudeProfileIs(acct, l.User) {
			plan = "ultra"
		}
	}
	old, ok := parseClaudeCredentials(l.Auth)
	renewed := !ok || old.OAuth.AccessToken != c.OAuth.AccessToken || old.OAuth.RefreshToken != c.OAuth.RefreshToken
	if !renewed && old.OAuth.SubscriptionType == c.OAuth.SubscriptionType &&
		old.OAuth.RateLimitTier == c.OAuth.RateLimitTier && plan == l.Plan && !profileChanged {
		return false, nil
	}
	b, err := c.marshal()
	if err != nil {
		return false, err
	}
	l.Auth, l.Plan = b, plan
	if profileChanged {
		l.Profile = profile
	}
	if renewed {
		l.Renewed = time.Now().UTC().Truncate(time.Second)
		l.Lapsed, l.Refused = "", ""
		l.RetryAt, l.Retries = time.Time{}, 0
	}
	return true, nil
}

// claudeDirAccount is the profile Claude Code keeps in config directory
// dir (its oauthAccount): nil when it keeps none, or the file can't be
// read.
func claudeDirAccount(dir string) map[string]any {
	b, err := os.ReadFile(filepath.Join(dir, ".claude.json"))
	if err != nil {
		return nil
	}
	var p struct {
		Account map[string]any `json:"oauthAccount"`
	}
	if json.Unmarshal(b, &p) != nil {
		return nil
	}
	return p.Account
}

// claudeStandIn is the saved account served in the place of Claude Code's
// own while Claude Code is signed out — the user logged out of it, as it
// tells them to when magpie's token is set beside a claude.ai sign-in.
// magpie keeps the other accounts' sign-ins itself, each its own, so a
// logout signs none of them out of magpie: the stand-in runs Claude Code
// in a config directory of its own, as the others on do. Never the one
// Claude Code was signed in to, whose sign-in went with it
// (claudeLoggedOut, or still Held before rememberLogins next looks: it is
// asked only while Claude Code is signed out); of the others, one that can
// be used, on before off, then the one seen last; one that can't — its
// sign-in gone, or refused — only when no other can; "" when there is none.
func claudeStandIn(ls []savedLogin) string {
	user, best := "", -1
	var seen time.Time
	// kept apart from Claude Code (claude_isolated.go) the order says which
	// account is first, the earlier of two alike; the account Claude Code
	// held is one more signed out
	apart := ClaudeIsolated()
	for _, l := range ls {
		if l.Agent != "claude" || l.Held && !apart || l.Lapsed != "" && l.Refused == "" && !(apart && l.Held) {
			continue
		}
		rank := 0
		if claudeSignedOut(l) == "" {
			rank = 2
			if l.On {
				rank++
			}
		}
		if rank > best || rank == best && !apart && l.Seen.After(seen) {
			user, seen, best = l.User, l.Seen, rank
		}
	}
	return user
}

// claudeListed is the saved account the Claude Code provider is listed on
// while Claude Code is signed out: the stand-in, else, with every account's
// sign-in gone, the one seen last, signed out. Listed without one, Claude
// Code left the Providers list with every account on it, which read as a
// ban (LeeHom on Discord: two Claude Pro accounts vanished); listed on a
// signed-out one, it says to sign in again, and its token says why it
// can't be used (claudeSavedDir). Never one still Held: Claude Code's own
// sign-in, which it may have left on disk after a logout, and which would
// then be served as if signed in (TestClaudeSignedOut). "" with no such
// account saved.
func claudeListed(ls []savedLogin) string {
	if u := claudeStandIn(ls); u != "" {
		return u
	}
	user := ""
	var seen time.Time
	apart := ClaudeIsolated()
	for _, l := range ls {
		if l.Agent == "claude" && (!l.Held || apart) && claudeSignedOut(l) != "" && (user == "" || l.Seen.After(seen)) {
			user, seen = l.User, l.Seen
		}
	}
	return user
}

// claudeLogoutLapse is why the account Claude Code was signed in to can't
// be used once Claude Code let go of it: logged out, which revokes the
// sign-in it held, or emptied that sign-in once Anthropic refused it.
const claudeLogoutLapse = "Claude Code is no longer signed in; sign in again in magpie"

// legacyClaudeLogoutLapse is claudeLogoutLapse as magpie wrote it before,
// which took every such lapse for a /logout.
const legacyClaudeLogoutLapse = "Claude Code's /logout signed it out (it revokes the sign-in it holds); sign in again"

// claudeGoneLapse is why a saved Claude account with no sign-in kept can't
// be used.
const claudeGoneLapse = "its sign-in is gone; sign in again"

// errClaudeDirUnread is a saved Claude account's .credentials.json that
// is there but couldn't be read whole: Claude Code on Windows rewrites it
// in place while magpie has it open (its rename over the file gets EPERM),
// and a read between the truncate and the write finds it empty or cut
// short. It is the sign-in Claude Code just refreshed to, being written,
// so it is unknown, not none: made again from logins.json, the directory
// got the refresh token that refresh had spent, and the next refresh
// there was refused, the account to be signed in again (k0255947 on X).
var errClaudeDirUnread = errors.New("Claude Code is writing this Claude account's sign-in in its folder; try again in a moment, nothing was changed")

// errClaudeHeld is why the account Claude Code itself is signed in to gets
// no config directory of magpie's.
const errClaudeHeld = "Claude Code itself is signed in to %s; magpie runs it there, not in a folder of its own"

// claudeUnsureGrace is how long a sign-in of Claude Code's that can't be
// read is taken for one being written. Claude Code on Windows rewrites
// .credentials.json and .claude.json in place while magpie has the file
// open (its rename over it gets EPERM), and a read between the truncate
// and the write finds it empty or cut short. A write takes milliseconds;
// one unreadable for longer is gone.
var claudeUnsureGrace = 2 * time.Minute

var claudeUnsure struct {
	sync.Mutex
	since time.Time
}

// claudeDirsUnsure is, by saved account's config directory, since when its
// .credentials.json couldn't be read whole (errClaudeDirUnread).
var claudeDirsUnsure struct {
	sync.Mutex
	since map[string]time.Time
}

// claudeDirUnsure says dir's sign-in, unread now or not, is taken for one
// being written: it has been unreadable for less than claudeUnsureGrace.
func claudeDirUnsure(dir string, unread bool) bool {
	claudeDirsUnsure.Lock()
	defer claudeDirsUnsure.Unlock()
	if !unread {
		delete(claudeDirsUnsure.since, dir)
		return false
	}
	now := time.Now()
	since, ok := claudeDirsUnsure.since[dir]
	if !ok {
		if claudeDirsUnsure.since == nil {
			claudeDirsUnsure.since = map[string]time.Time{}
		}
		claudeDirsUnsure.since[dir], since = now, now
	}
	return now.Sub(since) < claudeUnsureGrace
}

// claudeSignInUnsure says, once liveLogin found Claude Code signed in to
// no account, that this isn't known: what it keeps its sign-in in can't be
// read whole now (claudeSignInUnread), and has been so for less than
// claudeUnsureGrace. The account it held stays its own meanwhile, neither
// lapsed (claudeLoggedOut) nor run elsewhere (claudeSavedDir). A sign-in in
// the Mac's keychain is read whole or not at all, and is left as it was;
// one that couldn't be read (claudeKeychainUnknown: a locked screen, a
// prompt not answered) is unsure for as long as it can't (#9846).
func claudeSignInUnsure() bool {
	if settings.AccountDiscoveryOff() || ClaudeIsolated() {
		return false
	}
	if claudeKeychain {
		return claudeKeychainUnknown()
	}
	unread := claudeSignInUnread()
	claudeUnsure.Lock()
	defer claudeUnsure.Unlock()
	if !unread {
		claudeUnsure.since = time.Time{}
		return false
	}
	now := time.Now()
	if claudeUnsure.since.IsZero() {
		claudeUnsure.since = now
	}
	return now.Sub(claudeUnsure.since) < claudeUnsureGrace
}

// claudeSignInUnread says Claude Code's sign-in isn't known to be gone:
// gone is no credentials file, one Claude Code emptied, `claude auth
// status` saying it is logged out, or no account named for it. A file
// that can't be read or isn't whole JSON is one being written, and so is
// a sign-in read whole now, which a read a moment ago (claudeCredential's)
// didn't find.
func claudeSignInUnread() bool {
	b, err := readAccountFile(claudeCredentialsPath())
	if err != nil {
		return !os.IsNotExist(err)
	}
	c, ok := parseClaudeCredentials(b)
	if c.raw == nil {
		return true
	}
	if !ok {
		return false
	}
	user, _, signedOut := claudeIdentity()
	if signedOut {
		return false
	}
	b, err = os.ReadFile(claudeProfilePath())
	if err != nil {
		return !os.IsNotExist(err) || user != ""
	}
	var m struct {
		OAuthAccount map[string]any `json:"oauthAccount"`
	}
	if json.Unmarshal(b, &m) != nil {
		return true
	}
	email, _ := m.OAuthAccount["emailAddress"].(string)
	return strings.TrimSpace(email) != "" || user != ""
}

// claudeHeldUser is the account Claude Code was signed in to when last
// looked at, "" for none.
func claudeHeldUser(ls []savedLogin) string {
	for _, l := range ls {
		if l.Agent == "claude" && l.Held {
			return l.User
		}
	}
	return ""
}

// claudeLoggedOut marks the account Claude Code held, now that it holds no
// sign-in, as lapsed: magpie's copy of that account is the same sign-in,
// gone too — revoked by a /logout (POST <token URL>/revoke, Claude Code
// 2.1.x's performLogout), or refused by Anthropic, as the sign-in Claude
// Code emptied was. Which it was can't be told from here. Signed in to it
// again, Claude Code holds it once more (rememberLogins). The accounts
// magpie keeps in config directories of their own are sign-ins of their own
// and stay. It says whether ls changed.
func claudeLoggedOut(ls []savedLogin) bool {
	changed := false
	for i := range ls {
		if ls[i].Agent != "claude" || !ls[i].Held {
			continue
		}
		ls[i].Held, changed = false, true
		if claudeSignedOut(ls[i]) == "" {
			ls[i].Lapsed, ls[i].Refused = claudeLogoutLapse, ""
		}
	}
	return changed
}

// claudeSignedOut is why a saved Claude account can't be used, "" when it
// can: its saved sign-in is gone, Claude Code let go of it
// (claudeLoggedOut), or Anthropic refused the credential it has now
// (claude_auth.go) — a refusal of an earlier one says nothing of it.
func claudeSignedOut(l savedLogin) string {
	if l.Held && ClaudeIsolated() {
		return claudeIsolatedLapse
	}
	if l.Lapsed != "" && (l.Refused == "" || l.Refused == claudeLoginVersion(l)) {
		if l.Lapsed == legacyClaudeLogoutLapse {
			return claudeLogoutLapse
		}
		return l.Lapsed
	}
	if claudeAuthOf(l.Auth).ok || claudeSetupToken(l.Auth) != "" {
		return ""
	}
	return claudeGoneLapse
}

// ClaudeAccountSignedOut is whether the saved Claude account user can't be
// used until it is signed in again, as its row says (claudeSignedOut).
// SignedOut leaves Claude's accounts out, their runs passing over one
// themselves; an account not saved here is Claude Code's own to tell of.
func ClaudeAccountSignedOut(user string) bool {
	for _, l := range sharedLogins() {
		if l.Agent == "claude" && strings.EqualFold(l.User, user) {
			return claudeSignedOut(l) != ""
		}
	}
	return false
}

// claudeStandInAccount is the Claude Code provider while Claude Code is
// signed out, on claudeListed's account; false with no account saved.
func claudeStandInAccount() (Provider, bool) {
	ls := sharedLogins()
	user := claudeListed(ls)
	if user == "" {
		return Provider{}, false
	}
	acct := &Account{Agent: "claude", User: user, standIn: true}
	for _, l := range ls {
		if l.Agent == "claude" && strings.EqualFold(l.User, user) {
			acct.Plan = l.Plan
		}
	}
	acct.token = func(context.Context) (string, error) { return claudeSavedDir(user) }
	return claudeProvider(acct), true
}

// AgentsOwn says the account is the one the agent itself is signed in to,
// run in the agent's own home with what it keeps there, not with a sign-in
// magpie hands it. Which account that is moves with a switch (SwitchLogin):
// a Claude Code started on it before goes on as whatever Claude Code is
// signed in to by then, as it reads its keychain again every half minute.
func (a *Account) AgentsOwn() bool { return a != nil && a.token == nil }

// ClaudeCodeMovedOff says Claude Code itself is signed in to another
// account than user now: what a Claude Code run in its own home says of
// the account it is on is no longer user's. false when it can't be told.
// Named from its profile, the account is told by its whole name: a Team
// seat and a personal plan of one email ("me@x.com · Acme", "me@x.com")
// are two accounts, and one's usage isn't the other's (netfishx on X).
func ClaudeCodeMovedOff(user string) bool {
	on, named := claudeCodeOn()
	if on == "" {
		return false
	}
	if named {
		return !strings.EqualFold(strings.TrimSpace(on), strings.TrimSpace(user))
	}
	return !sameClaudeUser(on, user)
}

// claudeCodeOn is the account Claude Code itself is signed in to now, as
// magpie names it; "" when signed out or unknown. named: the name is from
// its profile (~/.claude.json), whole, not the email alone `claude auth
// status` gives.
func claudeCodeOn() (user string, named bool) {
	l, ok := liveLogin("claude")
	if !ok {
		return "", false
	}
	return l.User, len(l.Profile) > 0
}

// sameClaudeUser: a and b name one account, the one as magpie names a Team
// or Enterprise seat ("me@x.com · Org") and the other as its email alone,
// as `claude auth status` gives it.
func sameClaudeUser(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	if a == b {
		return true
	}
	ea, _, _ := strings.Cut(a, " · ")
	eb, _, _ := strings.Cut(b, " · ")
	return (ea == b || eb == a) && ea != ""
}
