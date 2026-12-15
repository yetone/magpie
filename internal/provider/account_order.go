package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/filememo"
)

// reorderedAt holds, per provider id, when the user last changed which of
// its accounts goes first: a reorder of one provider's accounts is no
// reason to move a conversation on another's (a drag in Kimi's pool cost a
// Claude conversation its hour of cache).
var reorderedAt sync.Map // provider id -> int64 unix nanos

// reordersMu keeps account-reorders.json to one writer in this magpie;
// its .lock keeps it to one across magpies (the CLI and the gateway).
var reordersMu sync.Mutex

// reordersPath keeps reorderedAt on disk: `magpie provider pool <id>
// --accounts` and `magpie accounts switch` run in a process of their own,
// and the running gateway reads it from there (#6265).
func reordersPath() string {
	return filepath.Join(filepath.Dir(Path()), "account-reorders.json")
}

func parseReorders(b []byte) (map[string]int64, error) {
	var m map[string]int64
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if m == nil { // "null"
		m = map[string]int64{}
	}
	return m, nil
}

// NoteReordered records that the user just changed which of provider id's
// accounts goes first (a drag in the pool, Make first, the CLI), so a
// conversation it last answered before that is routed anew at its next
// turn (the gateway's affine) instead of staying with the account the user
// moved down. It is kept in account-reorders.json too, for a gateway in
// another process.
func NoteReordered(id string) {
	now := time.Now().UnixNano()
	reorderedAt.Store(id, now)
	reordersMu.Lock()
	defer reordersMu.Unlock()
	path := reordersPath()
	unlock, _ := filelock.Lock(path+".lock", filelock.Wait)
	defer unlock()
	m := map[string]int64{}
	if b, err := os.ReadFile(path); err == nil {
		if m, err = parseReorders(b); err != nil {
			// kept aside, not read as none: a file a crash left half
			// written would otherwise keep every later stamp out
			log.Printf("account-reorders.json: %v; kept as %s.bad", err, filepath.Base(path))
			os.Rename(path, path+".bad")
			m = map[string]int64{}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return
	}
	if m[id] >= now {
		return
	}
	m[id] = now
	b, _ := json.Marshal(m)
	if err := writePrivate(path, append(b, '\n')); err != nil {
		log.Printf("account-reorders.json: %v", err)
	}
}

// ReorderedAt is when NoteReordered was last called for provider id, in
// this process or another (account-reorders.json); the zero time before.
func ReorderedAt(id string) time.Time {
	var at int64
	if n, ok := reorderedAt.Load(id); ok {
		at = n.(int64)
	}
	// parsed once until the file changes: the gateway asks once a turn
	// of a conversation that stays where it was
	if m, err := filememo.Read("account reorders", reordersPath(), parseReorders); err == nil {
		at = max(at, m[id])
	}
	if at == 0 {
		return time.Time{}
	}
	return time.Unix(0, at)
}

// ForgetReorders forgets every NoteReordered, the saved ones too, for a
// test that reordered accounts: a later test's conversation, backdated
// past the real time of that reorder, would otherwise be routed anew
// (#6249).
func ForgetReorders() {
	reordersMu.Lock()
	defer reordersMu.Unlock()
	reorderedAt.Clear()
	path := reordersPath()
	os.Remove(path)
	filememo.Look(path)
}

// MadeFirst is the user's Make first of one of provider id's accounts
// (the GUI's, `magpie accounts switch`), after the switch or the reorder
// itself. Under Smart, the default, the order only settles ties: the
// account whose quota renews soonest takes the requests, and one just
// signed in, its windows not started, renews last, so it would wait
// until every other was 90% used while its row said First (dugujie62 on
// Discord, CryptoSarom on X). The provider is routed In order from then,
// so the account made first takes the next request, and the next one in
// order once it is used up. A routing the user picked themselves (Least
// used first, Use before expiry, …) is theirs and kept, and an agent with no
// provider of its own routes nothing: moved answers whether the routing
// changed.
func MadeFirst(id string) (moved bool, err error) {
	p, err := Find(id)
	if err != nil || p.Account == nil || p.Routing != "" {
		return false, nil
	}
	p.Routing = Ordered
	return true, Save(*p)
}

// SetAccountOrder changes the order used by routing, not just its presentation.
// The first enabled account becomes first through the same switch used by Make
// first, unless the agent is kept signed in to another (KeepLoginAs) or is
// Claude Code on the gateway (claudeOnGateway). Disabled accounts can be moved, but never silently enabled by a drag.
func SetAccountOrder(id string, order []string) error {
	err := setAccountOrder(id, order)
	if err == nil {
		NoteReordered(id)
	}
	return err
}

func setAccountOrder(id string, order []string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	if p.IsPlugin() {
		// a plugin's accounts are listed and switched by the provider's id,
		// and kept in logins.json as plugin:<its id>
		return arrangeLoginsAs(p.ID, pluginAgent(*p.Account.plugin), order)
	}
	if p.Account != nil {
		return arrangeLogins(p.Account.Agent, order)
	}
	var available []string
	keys := map[string]KeyAccount{}
	if p.Key != "" {
		keys[keyID(p.Key)] = p.first()
	}
	for _, k := range p.Keys {
		keys[keyID(k.Key)] = k
	}
	for _, k := range p.KeyList() {
		available = append(available, k.ID)
	}
	if err := validateAccountOrder(available, order); err != nil {
		return err
	}
	if keys[order[0]].Off {
		return fmt.Errorf("turn this account on before moving it first")
	}
	p.setFirst(keys[order[0]])
	p.Keys = nil
	for _, ref := range order[1:] {
		p.Keys = append(p.Keys, keys[ref])
	}
	return Save(*p)
}

func arrangeLogins(agent string, order []string) error {
	return arrangeLoginsAs(agent, agent, order)
}

// arrangeLoginsAs arranges the accounts agent lists and switches, saved in
// logins.json under stored.
func arrangeLoginsAs(agent, stored string, order []string) error {
	var available []string
	var first Login
	for _, l := range Logins(agent) {
		available = append(available, l.User)
		if len(order) > 0 && l.User == order[0] {
			first = l
		}
	}
	if err := validateAccountOrder(available, order); err != nil {
		return err
	}
	if !first.Active && !first.On {
		return fmt.Errorf("turn this account on before moving it first")
	}
	// Save ranks under the login lock, without holding it across SwitchLogin
	// (which takes that lock itself). A failed switch restores only the ranks,
	// never an old copy of tokens another request may have just refreshed.
	loginsMu.Lock()
	ls := readLogins()
	before := map[string]int{}
	rank := map[string]int{}
	for i, user := range order {
		rank[user] = i + 1
	}
	for i := range ls {
		if ls[i].Agent == stored {
			before[ls[i].User] = ls[i].Order
			ls[i].Order = rank[ls[i].User]
		}
	}
	for _, user := range order {
		if _, ok := before[user]; !ok {
			loginsMu.Unlock()
			return fmt.Errorf("accounts changed; reopen the provider and try again")
		}
	}
	err := writeLogins(ls)
	loginsMu.Unlock()
	// kept signed in to an account of the user's choosing, or Claude Code
	// on the gateway, the order is the gateway's alone: the sign-in stays
	// (#524, claudeOnGateway)
	if err != nil || first.Active || keptAs(agent) != "" || claudeOnGateway(agent) || claudeApart(agent) {
		return err
	}
	if err = SwitchLogin(agent, order[0]); err == nil {
		return nil
	}
	loginsMu.Lock()
	ls = readLogins()
	for i := range ls {
		if ls[i].Agent == stored {
			ls[i].Order = before[ls[i].User]
		}
	}
	restoreErr := writeLogins(ls)
	loginsMu.Unlock()
	if restoreErr != nil {
		return fmt.Errorf("%w; restoring account order: %v", err, restoreErr)
	}
	return err
}

func validateAccountOrder(available, order []string) error {
	if len(available) != len(order) || len(order) == 0 {
		return fmt.Errorf("accounts changed; reopen the provider and try again")
	}
	ids := make(map[string]bool, len(available))
	for _, id := range available {
		ids[id] = true
	}
	for _, id := range order {
		if !ids[id] {
			return fmt.Errorf("unknown or repeated account; reopen the provider and try again")
		}
		delete(ids, id)
	}
	return nil
}
