package provider

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// Switching agy's own account (#1908), as magpie switches Codex's and
// Claude Code's (Provider.SwitchOnly): with "Only switch agy's sign-in" on
// for Antigravity CLI, picking one of its accounts signs agy, and the
// Antigravity app that reads the same keyring entry, in to it, and magpie
// serves no request on these accounts (KeptToAgent).
//
// The agy-cli plugin keeps agy's own account (its sign-in "agy", read
// from the keyring) and every other one in a home of its own
// (metadata.agyHome, whose agy keeps its sign-in in agyTokenFile). A
// switch to one of those trades the two sign-ins: the account picked goes
// into the keyring, the one it replaces into the picked account's home,
// so both stay signed in and the next switch can bring it back. Step by
// step, and refused at the first that fails:
//
//  1. the keyring is read: a read that fails says nothing of who is in
//     it, so the switch is refused rather than taken for "no one";
//  2. a conversation agy or the Antigravity app is writing a turn to
//     (agyTurnUnderWay) is a turn under way: refused, so no turn changes
//     account half-way, and so is anything running on agy's sign-in
//     (agyQuitFirst);
//  3. the picked account's sign-in is renewed through Google with its own
//     refresh token, as the plugin renews it; Google refusing it means
//     the account is signed out, and refused here;
//  4. what the keyring holds is kept in a 0600 file first
//     (agy-keyring-backup.json, in magpie's folder);
//  5. the keyring is written in place and read back: one whose
//     id_token_email or refresh token isn't the account's is put back;
//  6. the replaced account goes into the picked one's home, and
//     plugin-auth.json and logins.json follow (agySwapAuth): a step
//     failing puts the keyring and the home back.
//
// No device id is touched, and nothing of the old Antigravity IDE (its
// state.vscdb) is either. The Antigravity app reads the keyring at start,
// so after a switch its Agents row offers a Restart (AgySwitchedAt). A
// switch the user picks that something running holds back is not refused
// in the GUI but made for them (SwitchLoginHow, agy_pick.go): around the
// Antigravity app when it alone runs and is idle, quit and opened again,
// or else once what runs has finished. magpie's own switches (agy_auto.go)
// never quit the app. Either ends agy's idle ACP servers that an editor
// such as Orca keeps running, which the editor starts again (agy_acp.go).

// agyBusyWindow is how recently a conversation written to counts as a
// turn under way.
var agyBusyWindow = time.Minute

var agyHomeIDRe = lazyre.New(`^[a-z0-9]{8,32}$`)

const (
	// agyStateDir is the agy-cli plugin's state folder since 0.1.258
	// (account.mjs STATE_DIR); older versions and Windows runs where the
	// rename was blocked by an open handle keep accounts under agyOldStateDir.
	agyStateDir    = "agy-bridge"
	agyOldStateDir = "magpie-agy-bridge"
)

// agyStateRoot is the agy-cli plugin's state folder under base: agy-bridge
// when it exists or neither exists yet, and magpie-agy-bridge when only the
// pre-0.1.258 folder is present (matching account.mjs stateDir).
func agyStateRoot(base string) string {
	dir := filepath.Join(base, agyStateDir)
	if _, err := os.Stat(dir); err == nil {
		return dir
	}
	old := filepath.Join(base, agyOldStateDir)
	if _, err := os.Stat(old); err == nil {
		return old
	}
	return dir
}

// agyAccountHome is the home of the agy-cli account whose sign-in names
// id (the plugin's account.mjs homeOf), "" when id isn't one. Since
// agy-cli 0.1.258 renamed magpie-agy-bridge to agy-bridge on first use,
// an account whose sign-in moved lives under agy-bridge/accounts/<id>
// while pre-0.1.258 or rename-blocked runs still keep it under
// magpie-agy-bridge/accounts/<id> (JerryZ18909 on X).
func agyAccountHome(id string) string {
	if !agyHomeIDRe.MatchString(id) {
		return ""
	}
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		base = filepath.Join(home, ".local", "state")
	}
	cur := filepath.Join(base, agyStateDir, "accounts", id)
	if agySignedInAt(cur) {
		return cur
	}
	old := filepath.Join(base, agyOldStateDir, "accounts", id)
	if agySignedInAt(old) {
		return old
	}
	if _, err := os.Stat(cur); err == nil {
		return cur
	}
	if _, err := os.Stat(old); err == nil {
		return old
	}
	return filepath.Join(agyStateRoot(base), "accounts", id)
}

// agyStored is a sign-in as agy stores it, decoded.
type agyStored struct {
	Token map[string]any `json:"token"`
	Email string         `json:"id_token_email"`
	// IDToken names the account where id_token_email isn't kept: agy's
	// own sign-in and the Antigravity app's hold auth_method, id_token and
	// token only (AnonymXXX, #8372)
	IDToken string `json:"id_token"`
}

func agyParse(raw string) (agyStored, error) {
	var s agyStored
	if err := json.Unmarshal([]byte(raw), &s); err != nil || s.Token == nil {
		return agyStored{}, errors.New("not a sign-in agy stores")
	}
	if s.Email == "" {
		s.Email = claimString(jwtClaims(s.IDToken), "email")
	}
	return s, nil
}

func (s agyStored) refreshToken() string { r, _ := s.Token["refresh_token"].(string); return r }

// expiry is when the access token ends, zero when it doesn't say.
func (s agyStored) expiry() time.Time {
	v, _ := s.Token["expiry"].(string)
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil || t.Year() < 2 {
		return time.Time{}
	}
	return t
}

// agyRenew has Google renew a sign-in's access token with its own
// refresh token, through Antigravity's client as the plugin renews it:
// the sign-in with the new token in it. Google turning the refresh token
// away means the account is signed out; failing to reach Google, the
// sign-in is taken as it is while its access token has a while to run.
// A sign-in of agy 1.5.30's unified track is taken as it is: it was
// given to another client than Antigravity's, which Google refuses to
// renew it through, and agy renews it itself (plugins#2578, #10326).
func agyRenew(ctx context.Context, raw string) (string, error) {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return "", errors.New("its sign-in can't be read")
	}
	s, err := agyParse(raw)
	if err != nil || s.refreshToken() == "" {
		return "", errors.New("its sign-in can't be renewed: sign in to it again")
	}
	if agyUnified(raw) {
		return raw, nil
	}
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {s.refreshToken()},
		"client_id": {antigravityApp.clientID}, "client_secret": {antigravityApp.clientSecret}}
	var fresh struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
		TokenType   string `json:"token_type"`
	}
	err = postToken(ctx, googleTokenURL, "application/x-www-form-urlencoded", []byte(form.Encode()), &fresh)
	var refused *tokenRefused
	switch {
	case signInRefused(err) && errors.As(err, &refused):
		return "", fmt.Errorf("Google no longer takes its sign-in (%s): sign in to it again", refused.msg)
	case err != nil || fresh.AccessToken == "":
		if e := s.expiry(); !e.IsZero() && time.Until(e) > 5*time.Minute {
			return raw, nil
		}
		return "", errors.New("magpie couldn't renew its sign-in with Google, and it has run out; try again")
	}
	tok, _ := m["token"].(map[string]any)
	tok["access_token"] = fresh.AccessToken
	if fresh.TokenType != "" {
		tok["token_type"] = fresh.TokenType
	}
	if fresh.ExpiresIn > 0 {
		tok["expires_in"] = fresh.ExpiresIn
		tok["expiry"] = time.Now().Add(time.Duration(fresh.ExpiresIn) * time.Second).Format(time.RFC3339Nano)
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// agyTurnUnderWay is a conversation agy (in the user's home, or in one
// of homes) or the Antigravity app wrote to within agyBusyWindow, "" for
// none (agyTurnWithin).
func agyTurnUnderWay(homes ...string) string { return agyTurnWithin(agyBusyWindow, homes...) }

// agyTurnWithin is a conversation written to within window, "" for none.
// agy and the app keep each conversation in an SQLite database in WAL
// mode, so a turn's steps are written to its -wal, which holds them until
// the last connection closes it: a -wal with something in it, written to
// within window, is a turn under way. Neither of the others is one. The
// .db itself is written as the last connection closes (its checkpoint),
// so it is new right after agy or the app quits; and a read-only open of
// a database closed that way, magpie's own reading of the conversation
// for Sessions and Usage among them (OpenReadOnly), makes an empty -wal
// (and a -shm) where there was none, so an empty one is new each time a
// conversation is read. Both counted before, and refused a switch as "in
// the middle of a turn" with agy and the app idle or quit
// (jimlee0824v2 on X). A folder that can't be read tells nothing either
// way.
func agyTurnWithin(window time.Duration, homes ...string) string {
	if h, err := os.UserHomeDir(); err == nil {
		homes = append([]string{h}, homes...)
	}
	since := time.Now().Add(-window)
	for _, h := range homes {
		for _, app := range []string{"antigravity", "antigravity-insiders", "antigravity-cli"} {
			dir := filepath.Join(h, ".gemini", app, "conversations")
			es, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range es {
				n := e.Name()
				if !strings.HasSuffix(n, ".db-wal") {
					continue
				}
				// os.Lstat, not e.Info(): on Windows that is the folder's entry,
				// with the size and time the log had before the running app opened
				// it (#12048).
				if fi, err := os.Lstat(filepath.Join(dir, n)); err == nil && fi.Size() > 0 && fi.ModTime().After(since) {
					return filepath.Join(dir, n)
				}
			}
		}
	}
	return ""
}

// AgyTurnError is a switch of agy's sign-in held back by a turn under
// way (agyTurnUnderWay): File is the conversation written to. The GUI
// says it in the reader's language (code agy_turn).
type AgyTurnError struct{ File string }

func (e *AgyTurnError) Error() string {
	return "agy or the Antigravity app is in the middle of a turn; switch once it has finished"
}

// agyBackupPath keeps what the keyring held before magpie last switched
// agy's account: the JSON as agy stores it, readable by the user alone.
func agyBackupPath() string { return filepath.Join(settings.Dir(), "agy-keyring-backup.json") }

// agySwitchedPath has the time magpie last switched agy's account.
func agySwitchedPath() string { return filepath.Join(settings.Dir(), "agy-switched-at") }

// AgySwitchedAt is when magpie last switched agy's account, zero for
// never: the Antigravity app started before it is still on the account
// it had (agent.AppBehind).
func AgySwitchedAt() time.Time {
	b, err := os.ReadFile(agySwitchedPath())
	if err != nil {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(b)))
	return t
}

// agySwitcher is whose accounts agy's own sign-in is switched between:
// agy-cli's or agy-tui's (Paid_Lin on X), whichever has Only switch agy's
// sign-in ticked (SetSwitchOnly keeps it to one), "" for neither. Unread,
// neither: the keyring is written only on the user's word.
func agySwitcher() string {
	for _, id := range []string{agyCLIID, agyTUIID} {
		if p, err := Find(id); err == nil && p.SwitchOnly && p.IsPlugin() {
			return id
		}
	}
	return ""
}

// AgySwitcher is agySwitcher for the pages and the terminal.
func AgySwitcher() string { return agySwitcher() }

// agySwitchesKeyring says a switch of agy-cli's accounts is a switch of
// agy's own sign-in. What magpie keeps of agy-cli's accounts for it
// (agy_asked.go) is asked by this; agy-tui's accounts each have a home of
// their own and keep none of it.
func agySwitchesKeyring() bool { return agySwitcher() == agyCLIID }

// agySwitchable: p's accounts are Google's in a form agy signs in with, so
// it can have Only switch agy's sign-in.
func agySwitchable(p *Provider) bool {
	return p.IsPlugin() && (p.ID == agyCLIID || p.ID == agyTUIID)
}

// AgyOn is the account agy is signed in to, read from where agy keeps its
// sign-in (agyKeyringHere: on Windows Credential Manager's
// gemini:antigravity), which the Antigravity app reads too: "" when none
// is stored. where names that store. It is read only with Only switch
// agy's sign-in on, as magpie reads and writes it then anyway: with it
// off, "", "", nil. magpie's own list can name another account when agy
// was signed in outside magpie (#1762), so `magpie accounts` shows this
// one beside it.
func AgyOn() (email, where string, err error) {
	if agySwitcher() == "" {
		return "", "", nil
	}
	kr, err := agyKeyringHere()
	if err != nil {
		return "", "agy's keyring", err
	}
	live, err := kr.Read()
	switch {
	case errors.Is(err, errAgyNoEntry):
		return "", kr.Where(), nil
	case err != nil:
		return "", kr.Where(), err
	}
	s, err := agyParse(live)
	if err != nil {
		return "", kr.Where(), errors.New("it isn't a sign-in magpie can read")
	}
	return s.Email, kr.Where(), nil
}

// agyOnHeld is AgyOn's last reading, kept a while: the GUI's provider
// list asks for it on every poll, and on macOS each read runs `security`.
// A switch forgets it (forgetAgyOn), so a switch made in magpie shows at
// once; one made outside magpie shows within agyOnFor.
var agyOnHeld struct {
	sync.Mutex
	at        time.Time
	on, where string
	err       error
	// gen counts forgetAgyOn: a read begun before a switch isn't kept
	// over it
	gen int
}

const agyOnFor = 15 * time.Second

// AgyOnHeld is AgyOn, read again once agyOnFor has gone by. The keyring
// is read outside the lock, so a slow read holds no other caller up
// beyond its own.
func AgyOnHeld() (email, where string, err error) {
	if agySwitcher() == "" {
		return "", "", nil
	}
	h := &agyOnHeld
	h.Lock()
	if !h.at.IsZero() && time.Since(h.at) < agyOnFor {
		email, where, err = h.on, h.where, h.err
		h.Unlock()
		return email, where, err
	}
	gen := h.gen
	h.Unlock()
	email, where, err = AgyOn()
	h.Lock()
	if h.gen == gen {
		h.at, h.on, h.where, h.err = time.Now(), email, where, err
	}
	h.Unlock()
	return email, where, err
}

func forgetAgyOn() {
	agyOnHeld.Lock()
	agyOnHeld.at = time.Time{}
	agyOnHeld.gen++
	agyOnHeld.Unlock()
}

// AgySignIn is the account agy and the Antigravity app are signed in to,
// beside agy-cli's accounts in magpie (MarkAgyOn): On it, Picked magpie's
// own pick when that is another account (agy was signed in outside
// magpie), Unread why it couldn't be read. All "" with Only switch agy's
// sign-in off, or nothing stored.
type AgySignIn struct {
	On     string `json:"agyOn,omitempty"`
	Picked string `json:"agyPicked,omitempty"`
	Unread string `json:"agyUnread,omitempty"`
}

// MarkAgyOn marks, among agy-cli's accounts ls, the one agy is really
// signed in to as active, read from its keyring (AgyOnHeld), in place of
// magpie's own pick, which says only what magpie last did (#1762). The
// GUI's rows show it, as `magpie accounts agy-cli` does. A keyring that
// can't be read leaves ls as it is and says why.
func MarkAgyOn(ls []Login) AgySignIn {
	on, where, err := AgyOnHeld()
	if err != nil {
		return AgySignIn{Unread: fmt.Sprintf("%s: %v", where, err)}
	}
	if on == "" {
		return AgySignIn{}
	}
	out := AgySignIn{On: on}
	for i := range ls {
		if ls[i].Active && !strings.EqualFold(ls[i].User, on) && out.Picked == "" {
			out.Picked = ls[i].User
		}
		ls[i].Active = strings.EqualFold(strings.TrimSpace(ls[i].User), on)
	}
	return out
}

// AntigravitySwitchesAs is the subscription a switch of Antigravity's
// accounts switches, from the CLI or the GUI alike: "antigravity" while
// its built-in or the withdrawn Antigravity plugin serves them. Once the
// built-in is retired its saved list serves nothing, and reordering it
// moved neither agy nor the Antigravity app while saying it had (#1762):
// agy's sign-in is switched as agy-cli's or agy-tui's, whichever has Only
// switch agy's sign-in on, which writes the keyring entry both read. With
// neither added, or that off, the switch is refused, saying which.
func AntigravitySwitchesAs() (string, error) {
	if _, own := pluginOfAgent("antigravity"); own || !BuiltinRetired("antigravity") {
		return "antigravity", nil
	}
	if s := agySwitcher(); s != "" {
		return PluginID(s), nil
	}
	// neither switches agy yet: the hint names the one that is added,
	// agy-cli when both are
	id := agyCLIID
	if _, ok := PluginOf(PluginID(agyCLIID)); !ok {
		id = agyTUIID
	}
	if _, ok := PluginOf(PluginID(id)); !ok {
		return "", errors.New("Antigravity's built-in is retired and its saved accounts serve nothing; agy's accounts are agy-cli's, which isn't added: magpie accounts add antigravity adds it; nothing was changed")
	}
	return "", fmt.Errorf("Antigravity's built-in is retired and its saved accounts serve nothing; agy and the Antigravity app are switched as %[1]s's accounts with Only switch agy's sign-in on: magpie accounts switch-only %[1]s on; nothing was changed", id)
}

// agyAuthOf is an agy-cli sign-in in plugin-auth.json: the email it is
// named by and its home's id ("" for agy's own).
func agyAuthOf(raw json.RawMessage) (email, homeID string) {
	var a struct {
		Metadata struct {
			Email   string `json:"email"`
			AgyHome string `json:"agyHome"`
		} `json:"metadata"`
	}
	_ = json.Unmarshal(raw, &a)
	return a.Metadata.Email, a.Metadata.AgyHome
}

func agyCLIKey(k string) bool { return k == agyCLIID || strings.HasPrefix(k, agyCLIID+"#") }

// switchAgyLogin signs agy in to user, one of agy-cli's accounts.
func switchAgyLogin(pp plugin.Provider, user string) error {
	agent := pluginAgent(pp)
	if moved, err := agySettleOwn(agent); err != nil {
		return err
	} else if moved {
		// pp's accounts are as plugin-auth.json was before: read again
		for _, c := range plugin.Cached() {
			if c.ID == pp.ID {
				pp = c
			}
		}
	}
	ls := pluginSide(pp)
	i := -1
	for j, l := range ls {
		if strings.EqualFold(l.User, user) {
			i = j
			break
		}
	}
	if i < 0 {
		return fmt.Errorf("no %s account %q", pp.Name, user)
	}
	key := ls[i].saved.Home
	auths, err := plugin.AuthEntries()
	if err != nil {
		return err
	}
	raw, ok := auths[key]
	if !ok {
		return fmt.Errorf("no %s account %q", pp.Name, user)
	}
	email, homeID := agyAuthOf(raw)
	if homeID == "" { // agy's own already: only the list's order moves
		// unless agy was signed in to another account since, outside
		// magpie: the list's order would then say agy is on an account
		// it isn't, and magpie has no sign-in of it to give agy (#1762)
		on, where, err := AgyOn()
		if err != nil {
			return fmt.Errorf("magpie couldn't read agy's sign-in in %s, so it doesn't know who agy is signed in to; nothing was changed (%v)", where, err)
		}
		if want := firstNonEmpty(email, user); on != "" && !strings.EqualFold(on, want) {
			return fmt.Errorf("agy is signed in to %s, not %s: it was signed in outside magpie, which kept no sign-in of %s to give it; sign in to %s again (magpie accounts add antigravity); nothing was changed", on, want, want, want)
		}
		if err := switchSideLogin(agent, user, ls); err != nil {
			return err
		}
		agyPickDone() // a pick held for later is replaced by this one
		return nil
	}
	home := agyAccountHome(homeID)
	if home == "" {
		return fmt.Errorf("%s's sign-in names no home magpie knows", user)
	}
	kr, err := agyKeyringHere()
	if err != nil {
		return err
	}
	live, err := kr.Read()
	switch {
	case errors.Is(err, errAgyNoEntry):
		live = ""
	case err != nil:
		return fmt.Errorf("magpie couldn't read agy's sign-in in %s, so it doesn't know who agy is signed in to; nothing was changed (%v)", kr.Where(), err)
	}
	var old agyStored
	if live != "" {
		if old, err = agyParse(live); err != nil {
			return fmt.Errorf("agy's sign-in in %s isn't one magpie can read; nothing was changed", kr.Where())
		}
	}
	if f := agyTurnUnderWay(home); f != "" && !agyTurnRefused(home) {
		return &AgyTurnError{File: f}
	}
	// one running keeps its account and writes it back over the switch
	lc, lcancel := context.WithTimeout(context.Background(), 20*time.Second)
	err = agyQuitFirst(lc)
	lcancel()
	if err != nil {
		return err
	}
	file := agyFileSlots(home)
	cur, err := file.Read()
	if err != nil {
		return fmt.Errorf("%s's sign-in can't be read; sign in to it again", user)
	}
	if s, err := agyParse(cur); err != nil || s.Email != "" && email != "" && !strings.EqualFold(s.Email, email) {
		return fmt.Errorf("%s's home holds another account's sign-in; nothing was changed", user)
	}
	ctx, cancel := context.WithTimeout(ViaLogin(context.Background(), agyCLIID, user), 30*time.Second)
	defer cancel()
	fresh, err := agyRenew(ctx, cur)
	if err != nil {
		return fmt.Errorf("%s: %w", user, err)
	}
	want, _ := agyParse(fresh)
	if want.Email == "" {
		want.Email = email
	}
	// signed in to again while Google was asked: that sign-in stays, and
	// the one read before it doesn't go to agy
	if now, err := file.Read(); err != nil || now != cur {
		return fmt.Errorf("%s's sign-in changed while magpie was renewing it; nothing was changed, switch to it again", user)
	}
	if fresh != cur {
		if err := file.Write(fresh); err != nil {
			return err
		}
	}
	if live != "" {
		if err := writePrivateQuiet(agyBackupPath(), []byte(live)); err != nil {
			return fmt.Errorf("magpie couldn't keep a copy of agy's sign-in first; nothing was changed (%v)", err)
		}
	}
	putBack := func() {
		if live == "" {
			return
		}
		if err := kr.Write(live); err != nil {
			log.Printf("agy: putting back the sign-in agy had: %v (a copy is in %s)", err, agyBackupPath())
		}
	}
	at := time.Now().UTC()
	if err := kr.Write(fresh); err != nil {
		putBack()
		return fmt.Errorf("%s didn't take %s's sign-in: %w", kr.Where(), user, err)
	}
	back, err := kr.Read()
	got, perr := agyParse(back)
	if err != nil || perr != nil || !strings.EqualFold(got.Email, want.Email) || got.refreshToken() != want.refreshToken() {
		putBack()
		return fmt.Errorf("%s didn't keep %s's sign-in; agy is left on the account it had", kr.Where(), user)
	}
	if live != "" {
		if err := file.Write(live); err != nil {
			putBack()
			return fmt.Errorf("magpie couldn't keep %s's sign-in, so agy is left on it: %w", firstNonEmpty(old.Email, "the account agy had"), err)
		}
	}
	if err := agySwapAuth(agent, key, want.Email, old.Email, homeID); err != nil {
		putBack()
		_ = file.Write(fresh)
		return err
	}
	_ = writePrivateQuiet(agySwitchedPath(), []byte(time.Now().UTC().Format(time.RFC3339Nano)))
	// with no line for this switch, the next one finds agy on an account
	// the record doesn't know, and the calls between go unnamed
	if err := noteAgySwitch(AgySwitch{At: at, From: old.Email, To: want.Email}); err != nil {
		log.Printf("agy: noting the switch for Usage: %v", err)
	}
	log.Printf("agy: signed in to %s (was %s)", want.Email, firstNonEmpty(old.Email, "no one"))
	agyPickDone() // a pick held for later is replaced by this one
	return nil
}

// agySwapAuth has plugin-auth.json and logins.json follow a switch: the
// account at key (home homeID) is now agy's own, and the one agy had
// (was, "" for none) lives in homeID. With an own sign-in listed, the two
// trade names, and logins.json's records trade keys, so each account
// keeps what it had (on, its id, its plan); with none, key becomes agy's
// own and the one agy had gets a key of its own, unless it is listed
// already. The account agy is now on goes first.
func agySwapAuth(agent, key, now, was, homeID string) error {
	ownKey := ""
	err := plugin.EditAuth(func(m map[string]json.RawMessage) (bool, error) {
		if _, ok := m[key]; !ok {
			return false, errors.New("the account was signed out meanwhile")
		}
		listed := ""
		for k, raw := range m {
			if !agyCLIKey(k) || k == key {
				continue
			}
			e, h := agyAuthOf(raw)
			if h == "" && ownKey == "" {
				ownKey = k
			} else if was != "" && strings.EqualFold(e, was) {
				listed = k
			}
		}
		set := func(k string, f func(a map[string]any, md map[string]any)) error {
			var a map[string]any
			if err := json.Unmarshal(m[k], &a); err != nil {
				return err
			}
			md, _ := a["metadata"].(map[string]any)
			if md == nil {
				md = map[string]any{}
			}
			f(a, md)
			a["metadata"] = md
			b, err := json.Marshal(a)
			m[k] = b
			return err
		}
		if ownKey != "" {
			if err := set(ownKey, func(_, md map[string]any) { md["email"] = now }); err != nil {
				return false, err
			}
			if was == "" || listed != "" || strings.EqualFold(was, now) {
				delete(m, key) // its home holds no other account
				return true, nil
			}
			return true, set(key, func(_, md map[string]any) { md["email"] = was })
		}
		ownKey = key
		home := map[string]any{}
		_ = json.Unmarshal(m[key], &home)
		if err := set(key, func(a, md map[string]any) {
			a["key"] = "agy"
			md["email"] = now
			delete(md, "agyHome")
		}); err != nil {
			return false, err
		}
		// agy was on the picked account already (signed in to it outside
		// magpie): listed once, as agy's own (#8429)
		if was != "" && listed == "" && !strings.EqualFold(was, now) {
			hk, _ := home["key"].(string)
			b, _ := json.Marshal(map[string]any{"type": firstNonEmpty(str(home["type"]), "api"), "key": firstNonEmpty(hk, "agy:"+homeID),
				"metadata": map[string]any{"email": was, "agyHome": homeID}})
			m[agyCLIID+"#"+agySlot()] = b
		}
		return true, nil
	})
	if err != nil {
		return err
	}
	loginsMu.Lock()
	defer loginsMu.Unlock()
	ls := readLogins()
	o, t := -1, -1
	for j, l := range ls {
		if l.Agent != agent {
			continue
		}
		switch l.Home {
		case ownKey:
			o = j
		case key:
			t = j
		}
	}
	first := t
	if ownKey == key {
		first = o // the picked account became agy's own, its record found as that (#8372)
	}
	if o >= 0 && t >= 0 && ownKey != key {
		ls[o].Home, ls[t].Home = key, ownKey
	}
	for j := range ls {
		if ls[j].Agent == agent {
			if ls[j].First && j != first {
				ls[j].On = true // the one it replaces is next in line
			}
			ls[j].First = j == first
		}
	}
	return writeLogins(ls)
}

// agyKeptID is the home the agy-cli plugin keeps an account of agy's
// own in once agy holds another (signin.mjs keptHome): "own" and the
// first 24 hex digits of its email's SHA-256, trimmed and lower-cased.
func agyKeptID(email string) string {
	e := strings.ToLower(strings.TrimSpace(email))
	if e == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(e))
	return "own" + hex.EncodeToString(sum[:])[:24]
}

// agyNewHomeID is a new account home's id, as the plugin makes one
// (account.mjs newHome): 8 random bytes in hex.
func agyNewHomeID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// agySettleOwn has agy-cli's own sign-in in plugin-auth.json (the one
// with no home, which names whoever agy's keyring holds) name the account
// agy is on, before a switch: agy signed in to another account outside
// magpie leaves it naming one agy no longer holds, which the plugin
// serves from the sign-in it kept of it (agyKeptID). A switch then traded
// that name for the picked account's, as though agy had held it, and the
// account was dropped from the list, or the one agy held was listed
// twice (qq101251 on GitHub, #8429). Such an account gets a home of its
// own instead, with a copy of its kept sign-in, as any account added
// with "Add another Google account" has; with none kept, its home is
// empty and switching to it says to sign in to it again. Its record in
// logins.json follows it, and the account agy holds is the one magpie
// has picked. It is done only when the account agy holds is listed with
// a home of its own: agy on an account magpie doesn't list leaves the
// own sign-in as it is, and a switch to it says agy was signed in
// outside magpie (#1762). A keyring that can't be read changes nothing:
// the switch reads it again and says why.
func agySettleOwn(agent string) (bool, error) {
	on, _, err := AgyOn()
	if err != nil || on == "" {
		return false, nil
	}
	moved := map[string]string{} // old key: new key
	err = plugin.EditAuth(func(m map[string]json.RawMessage) (bool, error) {
		listed := false
		for k, raw := range m {
			if email, h := agyAuthOf(raw); agyCLIKey(k) && h != "" && strings.EqualFold(email, on) {
				listed = true
			}
		}
		if !listed {
			return false, nil
		}
		for k, raw := range m {
			email, h := agyAuthOf(raw)
			if !agyCLIKey(k) || h != "" || email == "" || strings.EqualFold(email, on) {
				continue
			}
			id := agyNewHomeID()
			home := agyAccountHome(id)
			keptHome := agyAccountHome(agyKeptID(email))
			kept := agyTokenFile(keptHome)
			if b, rerr := agyFileSlots(keptHome).Read(); rerr != nil {
				log.Printf("agy: %s, listed as agy's own while agy is signed in to %s, has no sign-in kept (%v); it is listed with none, to be signed in to again", email, on, rerr)
			} else if s, perr := agyParse(agyDecode(b)); perr != nil || !strings.EqualFold(s.Email, email) {
				log.Printf("agy: %s, listed as agy's own while agy is signed in to %s, has no sign-in of its own kept in %s; it is listed with none, to be signed in to again", email, on, kept)
			} else if werr := agyFileSlots(home).Write(agyDecode(b)); werr != nil {
				return false, fmt.Errorf("magpie couldn't give %s a home of its own; nothing was changed (%v)", email, werr)
			}
			var a map[string]any
			if err := json.Unmarshal(raw, &a); err != nil {
				return false, err
			}
			md, _ := a["metadata"].(map[string]any)
			if md == nil {
				md = map[string]any{}
			}
			md["agyHome"] = id
			a["metadata"] = md
			a["key"] = "agy:" + id
			b, err := json.Marshal(a)
			if err != nil {
				return false, err
			}
			nk := agyCLIID + "#" + agySlot()
			for m[nk] != nil {
				nk = agyCLIID + "#" + agySlot()
			}
			delete(m, k)
			m[nk] = b
			moved[k] = nk
			log.Printf("agy: %s was listed as agy's own while agy is signed in to %s; it has a home of its own now", email, on)
		}
		return len(moved) > 0, nil
	})
	if err != nil || len(moved) == 0 {
		return false, err
	}
	loginsMu.Lock()
	defer loginsMu.Unlock()
	ls := readLogins()
	held := slices.IndexFunc(ls, func(l savedLogin) bool { return l.Agent == agent && strings.EqualFold(l.User, on) })
	for j := range ls {
		if ls[j].Agent != agent {
			continue
		}
		if nk, ok := moved[ls[j].Home]; ok {
			ls[j].Home = nk
		}
		if held >= 0 {
			if ls[j].First && j != held {
				ls[j].On = true
			}
			ls[j].First = j == held
		}
	}
	return true, writeLogins(ls)
}

// agySlot is a new sign-in's slot, as the plugin host names one: six
// letters or digits.
func agySlot() string {
	const abc = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 6)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(abc))))
		b[i] = abc[n.Int64()]
	}
	return string(b)
}
