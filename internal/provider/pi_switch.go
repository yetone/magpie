package provider

// Automatic switching of Pi's own ChatGPT sign-in (ErEbus on Discord):
// pi_login.go lets the user point Pi's ~/.pi/agent/auth.json ("openai-codex")
// at one of magpie's saved ChatGPT accounts. When Provider.PiAutoSwitch is on
// on the codex subscription, KeepOnAnAccountWithRoom moves Pi to the next
// eligible ChatGPT account with room once the one Pi uses is spent, through
// SetPiLogin (taking Pi's auth.json.lock and reading back Pi's latest tokens
// before writing the new account).
//
// Mutual exclusion: Pi never takes the account Codex is signed in to
// (l.Active) or holds in another Codex folder (l.home), and Codex's
// switchable() already skips the account Pi uses (l.Pi), so two harnesses
// never hold or refresh the same rotating OpenAI refresh token at once.
//
// Candidate pool (Provider.PiPool): empty means every enabled ChatGPT account
// not held by Codex is eligible; non-empty restricts automatic rotation to
// those named accounts (even if turned off for the gateway, so dedicated Pi
// accounts stay off the gateway's pool while still rotating for Pi).

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
	"time"
)

// PiAutoSwitchOn reports whether magpie automatically rotates Pi's own
// ChatGPT login when the account Pi uses runs out of allowance.
func PiAutoSwitchOn() bool {
	for _, p := range storedFile().Providers {
		if p.ID == "codex" {
			return p.PiAutoSwitch
		}
	}
	return false
}

// PiPool returns the ChatGPT accounts designated as Pi's candidate rotation
// pool, or nil when all eligible enabled ChatGPT accounts are candidates.
func PiPool() []string {
	for _, p := range storedFile().Providers {
		if p.ID == "codex" {
			return slices.Clone(p.PiPool)
		}
	}
	return nil
}

// SetPiAutoSwitch turns automatic rotation of Pi's own ChatGPT login on or
// off on the codex subscription (Provider.PiAutoSwitch).
func SetPiAutoSwitch(id string, on bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	if p.ID != "codex" || p.Account == nil || p.Account.Agent != "codex" {
		return fmt.Errorf("only ChatGPT accounts rotate Pi's sign-in")
	}
	if on && PiAuthPath() == "" {
		return errors.New("Pi isn't set up on this computer")
	}
	p.PiAutoSwitch = on
	return Save(*p)
}

// SetPiPool sets the candidate ChatGPT accounts Pi's automatic rotation picks
// from (Provider.PiPool). An empty slice clears the restriction so all
// eligible enabled ChatGPT accounts are candidates.
func SetPiPool(id string, users []string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	if p.ID != "codex" || p.Account == nil || p.Account.Agent != "codex" {
		return fmt.Errorf("only ChatGPT accounts rotate Pi's sign-in")
	}
	var clean []string
	seen := map[string]bool{}
	for _, u := range users {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		k := strings.ToLower(u)
		if seen[k] {
			continue
		}
		seen[k] = true
		clean = append(clean, u)
	}
	p.PiPool = clean
	return Save(*p)
}

func inPiPool(user string, pool []string) bool {
	return slices.ContainsFunc(pool, func(u string) bool { return strings.EqualFold(u, user) })
}

// piEligible says l is a ChatGPT account Pi may automatically rotate into:
// never held by Codex (l.Active or another Codex folder), never access-only,
// never lapsed. Without an explicit pool it takes enabled accounts (l.On);
// with an explicit pool it takes listed accounts unless timed-paused.
func piEligible(l Login, pool []string) bool {
	if l.Active || l.Pi || l.Lapsed != "" || l.AccessOnly || l.home != "" {
		return false
	}
	if len(pool) == 0 {
		return l.On
	}
	return l.OffUntil == nil && inPiPool(l.User, pool)
}

// piReturnsToFirst says whether Pi returns to the account it moved off once
// that account has room again. Like Codex under SwitchOnly, Pi spends its own
// sign-in directly against OpenAI, so it stays on the switched-to account
// until spent unless the user chose Ordered routing.
func piReturnsToFirst() bool {
	for _, p := range storedFile().Providers {
		if p.ID == "codex" {
			return p.Routing == Ordered
		}
	}
	return false
}

// syncPiReadBack refreshes magpie's view of Pi's auth.json before deciding
// whether to rotate Pi, so a /logout or /login made in Pi moments ago is
// honored immediately instead of overwritten.
func syncPiReadBack() {
	if discoveryOff() || PiAuthPath() == "" {
		return
	}
	loginsMu.Lock()
	defer loginsMu.Unlock()
	ls := readLogins()
	if ls, changed := piReadBack(ls); changed {
		if err := writeLogins(ls); err == nil {
			loginsSeenAt.Store(0)
		}
	}
}

// piHasActiveAccount reports whether Pi automatic rotation is enabled and Pi
// currently holds one of magpie's saved ChatGPT accounts.
func piHasActiveAccount() bool {
	if !PiAutoSwitchOn() || discoveryOff() || PiAuthPath() == "" {
		return false
	}
	for _, l := range sharedLogins() {
		if l.Agent == "codex" && l.Pi {
			return true
		}
	}
	return false
}

// piLookEvery returns codexNearOutEvery when Pi automatic rotation is on and
// Pi's current ChatGPT account is near out, held, or near its cap.
func piLookEvery(u map[string]SubscriptionQuota) time.Duration {
	if !PiAutoSwitchOn() {
		return loginSwitchEvery
	}
	now := time.Now()
	for _, l := range Logins("codex") {
		q, ok := u[l.User]
		if !l.Pi || !ok || q.Error != "" {
			continue
		}
		if q.Held {
			return codexNearOutEvery
		}
		for _, w := range q.Windows {
			if !w.Unlimited && !w.Text && w.Used >= codexNearShare {
				return codexNearOutEvery
			}
		}
		if capNear(q, AccountCapsOf("codex", l.User), 100-codexNearShare, now) {
			return codexNearOutEvery
		}
	}
	return loginSwitchEvery
}

// NextPiLogin picks the ChatGPT account Pi should rotate to instead of the
// one it currently uses: back to the account it moved off once that has room
// (when Ordered), or to the next eligible spare once Pi's current account is
// spent, capped, or held. ok is false when Pi should stay.
func NextPiLogin(ctx context.Context) (from, to string, back, ok bool) {
	if leftAlone("codex") || discoveryOff() || PiAuthPath() == "" || !PiAutoSwitchOn() {
		return "", "", false, false
	}
	syncPiReadBack()
	ls := Logins("codex")
	pool := PiPool()
	for _, l := range ls {
		if l.Pi {
			from = l.User
			break
		}
	}
	if from == "" {
		return "", "", false, false
	}
	var retUser string
	if piReturnsToFirst() {
		if r, has := loginReturnOf("pi", from); has {
			retUser = r.Back
		}
	}
	var first *Login
	var spares []Login
	for i, l := range ls {
		if !piEligible(l, pool) {
			continue
		}
		if retUser != "" && strings.EqualFold(l.User, retUser) {
			first = &ls[i]
		}
		spares = append(spares, l)
	}
	if len(spares) == 0 {
		return "", "", false, false
	}
	var firstUser string
	if first != nil {
		firstUser = first.User
	}
	u := someLoginUsage(ctx, "codex", from, firstUser)
	now := time.Now()
	share, _ := loginSwitching("codex")
	capped := func(user string, q SubscriptionQuota) bool {
		return capReached(q, AccountCapsOf("codex", user), now)
	}
	if first != nil {
		if q, known := u[first.User]; known && q.Error == "" && !q.Held && !usedPast(q, backShare, now) && !capped(first.User, q) {
			return from, first.User, true, true
		}
	}
	q, known := u[from]
	if !known || q.Error != "" || (!q.Held && !usedPast(q, share, now) && !capped(from, q)) {
		return "", "", false, false
	}
	if !q.Held && !capped(from, q) && spendsFirst(from, q) {
		return "", "", false, false
	}
	users := make([]string, 0, len(spares))
	for _, l := range spares {
		users = append(users, l.User)
	}
	for user, sq := range someLoginUsage(ctx, "codex", users...) {
		u[user] = sq
	}
	best, most := "", math.Inf(-1)
	if !q.Held {
		most = roomLeft(q, share, AccountCapsOf("codex", from), now) + roomMargin
	}
	for _, l := range spares {
		sq, sknown := u[l.User]
		if !sknown || sq.Error != "" || sq.Held {
			continue
		}
		if !usedPast(sq, share, now) && !capped(l.User, sq) {
			return from, l.User, false, true
		}
		if r := roomLeft(sq, share, AccountCapsOf("codex", l.User), now); r > most {
			best, most = l.User, r
		}
	}
	if best != "" {
		return from, best, false, true
	}
	return "", "", false, false
}

// SwitchPiWhenSpent rotates Pi's own ChatGPT login when the account Pi uses
// is spent (NextPiLogin), returning the account Pi switched to, or "" when
// Pi stayed.
func SwitchPiWhenSpent(ctx context.Context) (string, error) {
	from, to, back, ok := NextPiLogin(ctx)
	if !ok {
		return "", nil
	}
	r, _ := loginReturnOf("pi", from)
	if err := SetPiLogin(to, true); err != nil {
		return "", err
	}
	if back {
		setLoginReturn("pi", loginReturn{})
		log.Printf("pi: %s has room again; signed Pi back in to it", to)
	} else {
		if r.Back == "" {
			r.Back = from
		}
		r.To = to
		setLoginReturn("pi", r)
		share, _ := loginSwitching("codex")
		log.Printf("pi: %s has used %g%% or more of its allowance; signed Pi in to %s", from, share, to)
	}
	return to, nil
}

// lookAtPiSignIn is one look of KeepOnAnAccountWithRoom at Pi's ChatGPT login.
func lookAtPiSignIn(ctx context.Context) {
	if !PiAutoSwitchOn() {
		return
	}
	c, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if _, err := SwitchPiWhenSpent(c); err != nil {
		log.Printf("pi: switching to an account with room: %v", err)
	}
}

// NextPiInOrder picks the next eligible ChatGPT account for `magpie accounts
// pi next`: taken in saved order after the one Pi uses, honoring PiPool when
// set and skipping any account Codex holds, kept access-only, or lapsed.
func NextPiInOrder(ctx context.Context) (to string, over bool, err error) {
	if discoveryOff() {
		return "", false, errAccountDiscoveryOff
	}
	if PiAuthPath() == "" {
		return "", false, errors.New("Pi isn't set up on this computer")
	}
	syncPiReadBack()
	ls := Logins("codex")
	pool := PiPool()
	at := slices.IndexFunc(ls, func(l Login) bool { return l.Pi })
	var order []Login
	for i := range ls {
		l := ls[(at+1+i)%len(ls)]
		if l.Active || l.Pi || l.Lapsed != "" || l.AccessOnly || l.home != "" {
			continue
		}
		if len(pool) > 0 && !inPiPool(l.User, pool) {
			continue
		}
		order = append(order, l)
	}
	if len(order) == 0 {
		return "", false, errors.New("no other eligible ChatGPT account in magpie for Pi to switch to")
	}
	users := make([]string, 0, len(order))
	for _, l := range order {
		users = append(users, l.User)
	}
	share, _ := loginSwitching("codex")
	u := someLoginUsage(ctx, "codex", users...)
	now := time.Now()
	best, most := "", math.Inf(-1)
	for _, l := range order {
		q, known := u[l.User]
		if !known || q.Error != "" || q.Held {
			continue
		}
		caps := AccountCapsOf("codex", l.User)
		if !usedPast(q, share, now) && !capReached(q, caps, now) {
			return l.User, false, nil
		}
		if r := roomLeft(q, share, caps, now); r > most {
			best, most = l.User, r
		}
	}
	if best == "" {
		// No usage reading available yet: fall back to first eligible account in order
		return order[0].User, false, nil
	}
	return best, true, nil
}
