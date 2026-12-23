package provider

// pi's own ChatGPT sign-in (ErEbus on Discord): pi signs in to ChatGPT
// itself, its "openai-codex" OAuth login in its auth.json
// ($PI_CODING_AGENT_DIR, else ~/.pi/agent), and the user picks which of
// magpie's saved ChatGPT accounts that login is, as magpie switches
// Codex's ~/.codex/auth.json. Nothing is written there until the user
// picks an account for pi.
//
// The file is as pi writes it (@earendil-works/pi-coding-agent 1.10.0,
// core/auth-storage.js; pi-ai auth/oauth/openai-codex.js), every
// provider's login under its own key:
//
//	"openai-codex": {"type": "oauth", "access": "<JWT>", "refresh": "<rt>",
//	                 "expires": <ms since 1970>, "accountId": "<chatgpt_account_id>"}
//
// pi's OAuth client is Codex's own (app_EMoamEEZ73f0CkXaXp7hrann), so a
// sign-in passes between them as it is.
//
// One refresh token, one holder: OpenAI rotates it on every refresh, and
// two holders would sign each other out. The account pi uses
// (savedLogin.Pi) is renewed in pi's file, never in magpie's copy, as an
// account Codex is signed in to is renewed in Codex's (renewSaved). pi
// renews it there too, five minutes before it runs out, under its lock:
// proper-lockfile's folder auth.json.lock beside the file (the file's
// real path's), which magpie takes as well (lockPi). Whichever of the
// two refreshes second finds the other's tokens under the lock, still
// good, and uses them; neither spends a refresh token the other spent.
// magpie's copy is brought up to pi's as it looks at the sign-ins every
// 30s (rememberLogins) and as it renews, so once pi lets the account go
// (another /login, /logout, the account unticked) magpie's copy is the
// last one pi had.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/edit"
)

// PiAuthPath is pi's auth.json, where pi keeps its sign-ins; "" where pi
// has no folder known. internal/agent sets it (PiDir).
var PiAuthPath = func() string { return "" }

// piProvider is the key of pi's ChatGPT login in its auth.json.
const piProvider = "openai-codex"

// piCred is pi's ChatGPT login, as its auth.json holds it.
type piCred struct {
	Type      string `json:"type"`
	Access    string `json:"access"`
	Refresh   string `json:"refresh"`
	Expires   int64  `json:"expires"` // milliseconds since 1970
	AccountID string `json:"accountId"`
}

// readPiAuth is pi's auth.json by provider, each entry's bytes as they
// are. One not there is empty, as pi reads it; one that doesn't parse is
// an error: who pi is signed in to is unknown, and nothing is written
// over it.
func readPiAuth(path string) (map[string]json.RawMessage, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]json.RawMessage{}, nil
	}
	if err != nil {
		return nil, err
	}
	return parsePiAuth(path, b)
}

// parsePiAuth reads b, pi's auth.json at path.
func parsePiAuth(path string, b []byte) (map[string]json.RawMessage, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(b)) == 0 {
		return map[string]json.RawMessage{}, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil || m == nil {
		return nil, fmt.Errorf("Pi's %s doesn't read as JSON", path)
	}
	return m, nil
}

// piLoginOf is pi's ChatGPT login in m, false with none.
func piLoginOf(m map[string]json.RawMessage) (piCred, bool) {
	var c piCred
	if raw, ok := m[piProvider]; !ok || json.Unmarshal(raw, &c) != nil || c.Type != "oauth" || c.Access == "" {
		return piCred{}, false
	}
	return c, true
}

// writePiAuth writes m as pi's auth.json: beside it, flushed and renamed
// in, owner-only, its target written where it is a link.
func writePiAuth(path string, m map[string]json.RawMessage) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writePrivate(path, b)
}

// tokenUser is the ChatGPT user an access token is for.
func tokenUser(tok string) string {
	c := jwtClaims(tok)
	return cmp.Or(claimString(c, "https://api.openai.com/auth", "chatgpt_user_id"), claimString(c, "https://api.openai.com/auth", "user_id"))
}

// piSameAccount says pi's login c is the saved ChatGPT account l: its
// very tokens, or the same user in the same workspace by the access
// token's claims, as pi renews it. Unknown is not the same.
func piSameAccount(l savedLogin, c piCred) bool {
	var a codexAuth
	if json.Unmarshal(l.Auth, &a) != nil {
		return false
	}
	if c.Refresh != "" && c.Refresh == a.Tokens.RefreshToken || c.Access == a.Tokens.AccessToken {
		return true
	}
	email, own := codexWho(l.Auth)
	if ws := cmp.Or(c.AccountID, codexTokenWorkspace(c.Access)); own == "" || ws != own {
		return false
	}
	if u, v := tokenUser(c.Access), tokenUser(a.Tokens.AccessToken); u != "" && v != "" {
		return u == v
	}
	pe := piProfileEmail(jwtClaims(c.Access))
	return email != "" && strings.EqualFold(email, pe)
}

// withPiTokens is the saved sign-in auth with pi's tokens c in it, every
// other field as it was; false when it has them already.
func withPiTokens(auth json.RawMessage, c piCred) (json.RawMessage, bool) {
	var raw map[string]any
	if json.Unmarshal(auth, &raw) != nil {
		return auth, false
	}
	toks, _ := raw["tokens"].(map[string]any)
	if toks == nil {
		toks = map[string]any{}
	}
	if toks["access_token"] == c.Access && (c.Refresh == "" || toks["refresh_token"] == c.Refresh) {
		return auth, false
	}
	toks["access_token"] = c.Access
	if c.Refresh != "" {
		toks["refresh_token"] = c.Refresh
	}
	raw["tokens"] = toks
	b, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return auth, false
	}
	return b, true
}

// piEntry is pi's ChatGPT login made of the Codex-shaped sign-in auth,
// over was, pi's entry before it, whose other fields stay.
func piEntry(auth json.RawMessage, was json.RawMessage) (json.RawMessage, error) {
	var a codexAuth
	if json.Unmarshal(auth, &a) != nil || a.Tokens.AccessToken == "" || a.Tokens.RefreshToken == "" {
		return nil, errors.New("its saved sign-in is unreadable")
	}
	e := map[string]any{}
	_ = json.Unmarshal(was, &e)
	if e == nil {
		e = map[string]any{}
	}
	e["type"] = "oauth"
	e["access"] = a.Tokens.AccessToken
	e["refresh"] = a.Tokens.RefreshToken
	// as pi reckons it: when the access token runs out, in milliseconds;
	// one with no exp is renewed by pi at once
	exp, _ := jwtClaims(a.Tokens.AccessToken)["exp"].(float64)
	e["expires"] = int64(exp) * 1000
	e["accountId"] = cmp.Or(codexTokenWorkspace(a.Tokens.AccessToken), codexAccountID(a))
	return json.Marshal(e)
}

// piLockWait is how long magpie waits for pi to let its auth.json go;
// pi waits up to 30s for magpie's. piLockStale is when a lock no one
// keeps fresh is taken to be left behind, as pi's own async takes go
// (proper-lockfile's stale: 30s); piLockFresh how often magpie keeps its
// own fresh, inside pi's sync takes' 10s. Vars for tests.
var (
	piLockWait  = 20 * time.Second
	piLockStale = 30 * time.Second
	piLockFresh = 2 * time.Second
)

// lockPi takes pi's lock on its auth.json at path, as pi's own
// proper-lockfile takes it: the folder <real path>.lock, made only if it
// isn't there, its time kept fresh while it is held. The func it returns
// lets it go. An error: pi held it past piLockWait, or it can't be made.
func lockPi(path string) (func(), error) {
	target, err := edit.Target(path)
	if err != nil {
		target = path
	}
	dir := target + ".lock"
	deadline := time.Now().Add(piLockWait)
	for {
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		// left behind by a pi that ended holding it, as pi takes such a one
		if fi, serr := os.Stat(dir); serr == nil && time.Since(fi.ModTime()) > piLockStale {
			_ = os.Remove(dir)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("Pi is holding %s; try again in a moment", path)
		}
		time.Sleep(50 * time.Millisecond)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(piLockFresh)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				now := time.Now()
				_ = os.Chtimes(dir, now, now)
			}
		}
	}()
	return func() {
		close(stop)
		<-done
		_ = os.Remove(dir)
	}, nil
}

// piReadBack brings the saved account pi uses up to pi's tokens, takes
// the mark off one pi no longer uses (pi signed in to another, or out),
// and saves the account pi was signed in to by the user themselves
// (addPiOwn). Run under loginsMu with ls read under it; true when ls
// changed. A file that doesn't read changes nothing: pi may be writing it.
func piReadBack(ls []savedLogin) ([]savedLogin, bool) {
	path := PiAuthPath()
	if path == "" {
		return ls, false
	}
	m, known := piAuthNow(path)
	if !known {
		return ls, false
	}
	c, ok := piLoginOf(m)
	changed := false
	if i := pickSaved(ls, func(l savedLogin) bool { return l.Agent == "codex" && l.Pi }); i >= 0 {
		if ok && piSameAccount(ls[i], c) {
			ls[i].Auth, changed = withPiTokens(ls[i].Auth, c)
			return ls, changed
		}
		ls[i].Pi = false
		changed = true
	}
	if !ok {
		dropPiOwnRemoved(nil)
		return ls, changed
	}
	i := pickSaved(ls, func(l savedLogin) bool { return l.Agent == "codex" && piSameAccount(l, c) })
	if i < 0 {
		dropPiOwnRemoved(&c)
		ls, added := addPiOwn(ls, c)
		return ls, changed || added
	}
	// magpie's own sign-in to the account, or Codex's, is apart from pi's:
	// each has a refresh token of its own. One token in both is pi's to
	// renew, unless Codex has it.
	var a codexAuth
	if l := ls[i]; json.Unmarshal(l.Auth, &a) == nil && a.Tokens.RefreshToken == c.Refresh && c.Refresh != "" && !l.AccessOnly {
		if _, held := heldByCodex(l); !held && codexHeldIn(l) == "" {
			ls[i].Pi = true
			ls[i].Auth, _ = withPiTokens(l.Auth, c)
			changed = true
		}
	}
	return ls, changed
}

// piHolds says pi is signed in to the saved account l, which magpie gave
// it: true too when pi's file can't be read, as it may be.
func piHolds(l savedLogin) bool {
	if !l.Pi {
		return false
	}
	path := PiAuthPath()
	if path == "" {
		return false
	}
	m, err := readPiAuth(path)
	if err != nil {
		return true
	}
	c, ok := piLoginOf(m)
	return ok && piSameAccount(l, c)
}

// errPiHolds: an account pi uses isn't signed in to anywhere else.
const errPiHolds = "Pi is signed in to %s, and renews its sign-in itself: untick Use in Pi on its row first"

// piRenew is renewSaved for the saved ChatGPT account l pi uses: renewed
// in pi's auth.json under pi's lock, as pi itself renews it, and magpie's
// copy brought up to it. false when pi no longer has it: magpie's copy
// is the account's own again.
func piRenew(ctx context.Context, l savedLogin, force bool, stale string) (tok, accountID string, held bool, err error) {
	path := PiAuthPath()
	if !l.Pi || path == "" {
		return "", "", false, nil
	}
	unlock, err := lockPi(path)
	if err != nil {
		return "", "", true, fmt.Errorf("%s, used by Pi: %w", l.User, err)
	}
	defer unlock()
	m, err := readPiAuth(path)
	if err != nil {
		return "", "", true, fmt.Errorf("%s, used by Pi: %w", l.User, err)
	}
	c, ok := piLoginOf(m)
	if !ok || !piSameAccount(l, c) {
		return "", "", false, nil
	}
	accountID = cmp.Or(c.AccountID, codexTokenWorkspace(c.Access))
	var a codexAuth
	_ = json.Unmarshal(l.Auth, &a)
	if accountID == "" {
		accountID = codexAccountID(a)
	}
	fresh := func() bool {
		if stale != "" {
			return c.Access != stale
		}
		exp, _ := jwtClaims(c.Access)["exp"].(float64)
		left := time.Until(time.Unix(int64(exp), 0))
		if exp == 0 && c.Expires > 0 {
			left = time.Until(time.UnixMilli(c.Expires))
		}
		return !force && (exp == 0 && c.Expires == 0 || left > 5*time.Minute)
	}
	if fresh() {
		// renewed by pi: magpie's copy follows it
		if auth, changed := withPiTokens(l.Auth, c); changed {
			_ = editSideLogin("codex", l.User, func(ls []savedLogin, i int) ([]savedLogin, error) {
				if !holdsAuth(ls[i], l.Auth) {
					return nil, errUnchanged // signed in to again meanwhile
				}
				ls[i].Auth = auth
				return ls, nil
			})
		}
		return c.Access, accountID, true, nil
	}
	if c.Refresh == "" {
		return "", "", true, fmt.Errorf("%s, used by Pi: Pi's sign-in has no refresh token; sign Pi in again", l.User)
	}
	auth, _ := withPiTokens(l.Auth, c)
	var raw map[string]any
	if json.Unmarshal(auth, &raw) != nil {
		return "", "", true, errors.New("the saved ChatGPT sign-in of " + l.User + " is unreadable")
	}
	reason := codexRefreshExpiry
	if stale != "" {
		reason = codexRefreshRecovery
	} else if force {
		reason = forcedReason(ctx)
	}
	if tok, err = codexRefresh(ctx, raw, reason); err != nil {
		tok, accountID, err = savedRefreshFailed("codex", l.User, err, l.Auth, auth)
		return tok, accountID, true, err
	}
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return "", "", true, err
	}
	// pi first: the refresh token in hand is the one pi has to have
	if e, err := piEntry(out, m[piProvider]); err == nil {
		m[piProvider] = e
		if werr := writePiAuth(path, m); werr != nil {
			return tok, accountID, true, fmt.Errorf("%s: the renewed sign-in didn't reach Pi's %s: %w", l.User, path, werr)
		}
	}
	accountID = cmp.Or(codexTokenWorkspace(tok), accountID)
	err = editSideLogin("codex", l.User, func(ls []savedLogin, i int) ([]savedLogin, error) {
		// signed in to again meanwhile: the account keeps that one, and pi
		// the renewed one, its own
		if t, ws, ok := newerSignIn(ls, "codex", l.User, l.Auth, auth); ok {
			tok, accountID = t, ws
			return nil, errUnchanged
		}
		ls[i].Auth = out
		ls[i].Renewed = time.Now().UTC().Truncate(time.Second)
		ls[i].Lapsed = ""
		return ls, nil
	})
	if errors.Is(err, errUnchanged) {
		err = nil
	}
	return tok, accountID, true, err
}

// PiLogin is the saved ChatGPT account pi uses, "" with none magpie
// gave it, and whether pi is found here at all.
func PiLogin() (user string, here bool) {
	path := PiAuthPath()
	if path == "" {
		return "", false
	}
	for _, l := range sharedLogins() {
		if l.Agent == "codex" && l.Pi {
			return l.User, true
		}
	}
	return "", true
}

// SetPiLogin signs pi's own ChatGPT login in to the saved account user,
// or, off, signs pi out of it. Only pi's "openai-codex" entry is
// written; every other entry in its auth.json stays as it is. The
// account pi used before has pi's tokens read back into magpie's copy
// first, so it is the one sign-in it was.
func SetPiLogin(user string, on bool) error {
	if discoveryOff() {
		return errAccountDiscoveryOff
	}
	path := PiAuthPath()
	if path == "" {
		return errors.New("Pi isn't set up on this computer")
	}
	// not while a saved account is being refreshed, nor while pi's file
	// is being written or renewed by pi
	savedTokenMu.Lock()
	defer savedTokenMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	unlock, err := lockPi(path)
	if err != nil {
		return err
	}
	defer unlock()
	loginsMu.Lock()
	defer loginsMu.Unlock()
	m, err := readPiAuth(path)
	if err != nil {
		return fmt.Errorf("%w; it is left as it is", err)
	}
	ls := readLogins()
	i := pickSaved(ls, func(l savedLogin) bool { return l.Agent == "codex" && strings.EqualFold(l.User, user) })
	if i < 0 {
		return fmt.Errorf("no saved ChatGPT account %q", user)
	}
	cur, has := piLoginOf(m)
	wasOn := ls[i].Pi
	// the account pi used: magpie's copy brought up to pi's tokens, the
	// mark taken off
	for j := range ls {
		if ls[j].Agent != "codex" || !ls[j].Pi {
			continue
		}
		if has && piSameAccount(ls[j], cur) {
			ls[j].Auth, _ = withPiTokens(ls[j].Auth, cur)
		}
		ls[j].Pi = false
	}
	if !on {
		if wasOn && has && piSameAccount(ls[i], cur) {
			// pi signed out of it, as /logout does: magpie's copy is its
			// one holder now
			if err := writeLogins(ls); err != nil {
				return err
			}
			delete(m, piProvider)
			if err := writePiAuth(path, m); err != nil {
				return err
			}
		} else if wasOn {
			if err := writeLogins(ls); err != nil {
				return err
			}
		}
		loginsSeenAt.Store(0)
		forgetAccountCaches()
		return nil
	}
	l := ls[i]
	switch {
	case l.AccessOnly:
		return fmt.Errorf("%s is kept access token only: Pi would renew its sign-in", l.User)
	case l.Lapsed != "":
		return fmt.Errorf("%s has to be signed in to again first", l.User)
	}
	if _, held := heldByCodex(l); held {
		return fmt.Errorf("Codex is signed in to %s, and renews its sign-in itself: switch Codex to another account first", l.User)
	}
	if home := codexHeldIn(l); home != "" {
		return fmt.Errorf("%s is signed in to Codex in %s, which renews its sign-in itself", l.User, home)
	}
	if has && pickSaved(ls, func(s savedLogin) bool { return s.Agent == "codex" && piSameAccount(s, cur) }) < 0 {
		// pi's own sign-in to an account magpie doesn't have: written
		// over, it would be lost, so it is saved first
		var kept bool
		if ls, kept = addPiOwn(ls, cur); !kept {
			who := cmp.Or(piProfileEmail(jwtClaims(cur.Access)), "a ChatGPT account magpie doesn't have")
			return fmt.Errorf("Pi is signed in to %s itself: add that account to magpie first, or sign Pi out of it (/logout in Pi)", who)
		}
	}
	e, err := piEntry(l.Auth, m[piProvider])
	if err != nil {
		return fmt.Errorf("%s: %w", l.User, err)
	}
	for j := range ls {
		ls[j].Pi = j == i
	}
	if err := writeLogins(ls); err != nil {
		return err
	}
	m[piProvider] = e
	if err := writePiAuth(path, m); err != nil {
		// pi doesn't have it: neither does the mark
		ls[i].Pi = false
		_ = writeLogins(ls)
		return err
	}
	loginsSeenAt.Store(0)
	forgetAccountCaches()
	return nil
}
