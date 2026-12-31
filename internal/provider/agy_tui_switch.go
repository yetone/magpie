package provider

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// Signing agy in to one of agy-tui's accounts (Paid_Lin on X). Each of
// them has a home of its own, where agy keeps the sign-in in files, and
// goes on serving through the gateway from there. So a switch copies the
// account's sign-in into agy's own keyring entry and moves nothing out of
// a home, where agy-cli's accounts trade places with agy's own
// (switchAgyLogin).

// The folders agy-tui keeps its homes in, and the one it used before
// 0.1.69.
const (
	agyTUIStateDir    = "agy-tui"
	agyTUIOldStateDir = "magpie-agy-tui"
)

// agyTUIAccountHome is the home of the agy-tui account whose sign-in names
// id (the plugin's account.mjs), "" when id isn't one.
func agyTUIAccountHome(id string) string {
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
	cur := filepath.Join(base, agyTUIStateDir, "accounts", id)
	old := filepath.Join(base, agyTUIOldStateDir, "accounts", id)
	for _, d := range []string{cur, old} {
		if agySignedInAt(d) {
			return d
		}
	}
	if _, err := os.Stat(cur); err != nil {
		if _, err := os.Stat(old); err == nil {
			return old
		}
	}
	return cur
}

// switchAgyTUILogin signs agy in to user, one of agy-tui's accounts.
func switchAgyTUILogin(pp plugin.Provider, user string) error {
	agent := pluginAgent(pp)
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
	home := agyTUIAccountHome(firstNonEmpty(homeID, strings.TrimPrefix(key, agyTUIID+":")))
	if home == "" {
		return fmt.Errorf("%s's sign-in names no home magpie knows", user)
	}
	email = firstNonEmpty(email, user)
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
		// the switch overwrites it, and only an account with a home here
		// keeps a sign-in of its own
		kept := false
		for _, l := range ls {
			e, _ := agyAuthOf(auths[l.saved.Home])
			kept = kept || old.Email != "" && (strings.EqualFold(l.User, old.Email) || strings.EqualFold(e, old.Email))
		}
		if !kept {
			return fmt.Errorf("agy is signed in to %s, which isn't one of %s's accounts in magpie: add it there first, so its sign-in isn't lost; nothing was changed", firstNonEmpty(old.Email, "an account it doesn't name"), pp.Name)
		}
		if strings.EqualFold(old.Email, email) { // agy is on it: only the list's order moves
			if err := switchSideLogin(agent, user, ls); err != nil {
				return err
			}
			agyPickDone() // a pick held for later is replaced by this one
			return nil
		}
	}
	if f := agyTurnUnderWay(); f != "" && !agyTurnRefused() {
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
	if s, err := agyParse(cur); err != nil || s.Email != "" && !strings.EqualFold(s.Email, email) {
		return fmt.Errorf("%s's home holds another account's sign-in; nothing was changed", user)
	}
	ctx, cancel := context.WithTimeout(ViaLogin(context.Background(), agyTUIID, user), 30*time.Second)
	defer cancel()
	fresh, err := agyRenew(ctx, cur)
	if err != nil {
		return fmt.Errorf("%s: %w", user, err)
	}
	want, _ := agyParse(fresh)
	if want.Email == "" {
		want.Email = email
	}
	// the account goes on serving: a sign-in renewed for a request while
	// Google was asked stays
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
	if err != nil || perr != nil || !strings.EqualFold(firstNonEmpty(got.Email, email), want.Email) || got.refreshToken() != want.refreshToken() {
		putBack()
		return fmt.Errorf("%s didn't keep %s's sign-in; agy is left on the account it had", kr.Where(), user)
	}
	_ = writePrivateQuiet(agySwitchedPath(), []byte(time.Now().UTC().Format(time.RFC3339Nano)))
	if err := noteAgySwitch(AgySwitch{At: at, From: old.Email, To: want.Email}); err != nil {
		log.Printf("agy: noting the switch for Usage: %v", err)
	}
	log.Printf("agy: signed in to %s (was %s)", want.Email, firstNonEmpty(old.Email, "no one"))
	agyPickDone() // a pick held for later is replaced by this one
	return switchSideLogin(agent, user, ls)
}
