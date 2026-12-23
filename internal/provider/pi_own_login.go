package provider

// The ChatGPT account the user signed Pi in to themselves (/login in Pi)
// joins magpie's list of accounts, as Codex's own does (ErEbus on Discord:
// with Pi signed in to its own, magpie listed only the ones it had saved,
// and "Use in Pi" was refused until that account was added by hand). It is
// Pi's sign-in still, marked as one magpie gave it is (savedLogin.Pi):
// renewed in Pi's auth.json under Pi's lock (piRenew), never by a second
// holder of its refresh token. Nothing is asked of OpenAI to list it, and
// Pi's file isn't written.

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
)

// piProfileEmail is the email an OpenAI access token names.
func piProfileEmail(claims map[string]any) string {
	return claimString(claims, "https://api.openai.com/profile", "email")
}

// addPiOwn saves the ChatGPT account of pi's login c, one no account in
// ls is, marked as pi's; false, ls as it was, when it can't be named, or
// the user removed it (or every ChatGPT account) from magpie. It is off
// for magpie's requests beside other accounts, as one found in another of
// Codex's folders is, and on when it is the only one magpie has, as
// Codex's own sign-in would be. Run under loginsMu.
func addPiOwn(ls []savedLogin, c piCred) ([]savedLogin, bool) {
	if c.Refresh == "" || accountRemoved("codex") || piOwnRemoved(c) {
		return ls, false
	}
	claims := jwtClaims(c.Access)
	who := map[string]any{"email": piProfileEmail(claims), "https://api.openai.com/auth": claims["https://api.openai.com/auth"]}
	user := codexUser(who)
	workspace := cmp.Or(c.AccountID, codexTokenWorkspace(c.Access))
	if user == "" || workspace == "" {
		return ls, false
	}
	// as Codex keeps a sign-in, but for the ID token, which Pi doesn't
	// keep: a switch of Codex to the account asks for one first
	// (codexNeedsIDToken)
	auth, err := json.MarshalIndent(map[string]any{
		"OPENAI_API_KEY": nil,
		"auth_mode":      "chatgpt",
		"tokens":         map[string]any{"access_token": c.Access, "refresh_token": c.Refresh, "account_id": workspace},
		"last_refresh":   time.Now().UTC().Format(time.RFC3339Nano),
	}, "", "  ")
	if err != nil {
		return ls, false
	}
	_, signedIn := liveLogin("codex")
	on := !signedIn && !codexSignInUnsure() && pickSaved(ls, func(l savedLogin) bool { return l.Agent == "codex" && l.On }) < 0
	return upsertLogin(ls, savedLogin{
		Agent: "codex", User: user, Plan: claimString(claims, "https://api.openai.com/auth", "chatgpt_plan_type"),
		Auth: auth, Pi: true, On: on, Seen: time.Now().UTC().Truncate(time.Second),
	}), true
}

// codexSignInUnsure says whether Codex is signed in here isn't known: its
// auth.json is there and doesn't read, as while Codex writes it.
func codexSignInUnsure() bool {
	b, err := os.ReadFile(filepath.Join(codexHome(), "auth.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	var m map[string]json.RawMessage
	return err != nil || json.Unmarshal(b, &m) != nil
}

// piOwnKey names the account an access token is for, in workspace, without
// keeping it: pi's refresh token is another after each renewal. "" when
// the token doesn't say.
func piOwnKey(access, workspace string) string {
	who := cmp.Or(tokenUser(access), strings.ToLower(piProfileEmail(jwtClaims(access))))
	if who == "" {
		return ""
	}
	return codexGoneHash(who + "\x00" + workspace)
}

// piOwnRemoved says the user removed the account of pi's login c from
// magpie (keepPiOwnRemoved). A record that doesn't read says yes: whether
// it was is unknown, and one removed isn't brought back.
func piOwnRemoved(c piCred) bool {
	codexAsideMu.Lock()
	defer codexAsideMu.Unlock()
	m, err := readCodexAside()
	if err != nil {
		return true
	}
	gone := m[filepath.Clean(PiAuthPath())]
	return gone != "" && gone == piOwnKey(c.Access, cmp.Or(c.AccountID, codexTokenWorkspace(c.Access)))
}

// keepPiOwnRemoved records that the saved ChatGPT account l was removed
// from magpie while pi is signed in to it, or may be (its file doesn't
// read): it isn't listed again from there until pi signs out or in to
// another account. Pi's sign-in stays as it is.
func keepPiOwnRemoved(l savedLogin) error {
	path := PiAuthPath()
	if path == "" {
		return nil
	}
	if m, known := piAuthNow(path); known {
		if c, ok := piLoginOf(m); !ok || !piSameAccount(l, c) {
			return nil
		}
	}
	var a codexAuth
	_ = json.Unmarshal(l.Auth, &a)
	key := piOwnKey(a.Tokens.AccessToken, codexAccountID(a))
	if key == "" {
		return nil
	}
	return editCodexAside(func(m map[string]string) { m[filepath.Clean(path)] = key })
}

// dropPiOwnRemoved forgets that record, unless it is of the account of
// pi's login c (nil: pi is signed out).
func dropPiOwnRemoved(c *piCred) {
	codexAsideMu.Lock()
	m, err := readCodexAside()
	codexAsideMu.Unlock()
	key := filepath.Clean(PiAuthPath())
	if err != nil || m[key] == "" || c != nil && piOwnRemoved(*c) {
		return
	}
	_ = editCodexAside(func(m map[string]string) { delete(m, key) })
}

// piAuthNow is pi's auth.json at path (readPiAuth), and whether it is
// known: not one that doesn't read, nor an empty one, which pi is writing
// (it cuts the file to nothing, then writes it).
func piAuthNow(path string) (m map[string]json.RawMessage, known bool) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, true
	}
	if err != nil || len(bytes.TrimSpace(b)) == 0 {
		return nil, false
	}
	m, err = parsePiAuth(path, b)
	return m, err == nil
}

// codexNeedsIDToken says the saved ChatGPT account user has no ID token,
// which Codex's auth.json has to have: it came from Pi's own sign-in
// (addPiOwn). Not said of one the switch is refused for anyway.
func codexNeedsIDToken(user string) bool {
	for _, l := range readLogins() {
		if l.Agent != "codex" || !strings.EqualFold(l.User, user) {
			continue
		}
		var a codexAuth
		return json.Unmarshal(l.Auth, &a) == nil && a.Tokens.IDToken == "" && a.Tokens.RefreshToken != "" &&
			!l.AccessOnly && codexHeldIn(l) == "" && !piHolds(l)
	}
	return false
}

// codexFetchIDToken has the saved account user renewed, whose answer brings the
// ID token Codex needs. Asked before a switch takes its locks.
func codexFetchIDToken(ctx context.Context, user string) error {
	if !codexNeedsIDToken(user) {
		return nil
	}
	if _, _, err := renewSavedLogin(ctx, "codex", user, true); err != nil {
		return fmt.Errorf("getting %s ready for Codex: %w", user, err)
	}
	if codexNeedsIDToken(user) {
		return fmt.Errorf("%s was signed in from Pi, and OpenAI gave no ID token for it, which Codex needs: sign in to it again in magpie first", user)
	}
	return nil
}
