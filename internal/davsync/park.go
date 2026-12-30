package davsync

// Parked sign-ins (Config.SignInsPark; provider/signins_park.go says the
// rules): the sign-ins that work on one computer at a time, kept in the
// server's file for the computer that has them, and taken on another only
// when asked (TakeParked).

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Parked is a set of sign-ins another computer keeps in the server's
// file, as the Settings page and the CLI show it: never a token.
type Parked struct {
	// Computer is the id of the computer they are kept for, which
	// TakeParked is given.
	Computer string `json:"computer"`
	// Name is that computer's name.
	Name string `json:"name,omitempty"`
	// At is when the set last changed there.
	At time.Time `json:"at"`
	// Subs are the subscriptions the set holds, by name.
	Subs []string `json:"subs"`
}

// withParked puts this computer's set in b, when it keeps one: the
// sign-ins SignIns can't copy, not of a subscription left out here.
func withParked(c Config, b *backup.Bundle) error {
	if !c.SignIns || !c.SignInsPark || b.SignIns == nil {
		return nil
	}
	out, err := c.signInsOut()
	if err != nil {
		return err
	}
	set, err := provider.Parkable(out)
	if err != nil || len(set) == 0 {
		return err
	}
	me, name := usage.Computer()
	s := *b.SignIns
	s.Parked = map[string]provider.ParkedSignIns{me: {Name: name, At: time.Now().UTC(), Plugins: set}}
	b.SignIns = &s
	return nil
}

// parkedHash is what of the parked and taken sets a sync compares: the
// sign-ins' hashes and the records, never a name or a time, so a set
// sent again unchanged is no change.
func parkedHash(s *provider.SignIns) any {
	if s == nil || len(s.Parked) == 0 && len(s.Taken) == 0 {
		return nil
	}
	parked := map[string]map[string]string{}
	for id, p := range s.Parked {
		parked[id] = provider.ParkedHashes(p.Plugins)
	}
	taken := map[string]any{}
	for id, t := range s.Taken {
		taken[id] = []any{t.Hashes, t.Done}
	}
	return []any{parked, taken}
}

// park is the parked and taken sets the sync writes (merged), from the
// server's (remote) and this computer's (local): a set taken from here
// let go first, a set this computer was asked to take (st.take) put in
// here, this computer's own set as it is now, and the records of sets
// taken kept until the computer they came from let them go. It gives
// whether this computer's sign-ins changed, so local is collected again.
func park(c Config, st *state, local, remote *provider.SignIns, merged *backup.Bundle) (bool, error) {
	me, name := usage.Computer()
	var parked map[string]provider.ParkedSignIns
	var taken map[string]provider.TakenSignIns
	if remote != nil {
		parked, taken = maps.Clone(remote.Parked), maps.Clone(remote.Taken)
	}
	if parked == nil {
		parked = map[string]provider.ParkedSignIns{}
	}
	if taken == nil {
		taken = map[string]provider.TakenSignIns{}
	}
	changed := false
	// taken from here: let go of each still as it was taken, whatever
	// this computer chooses now, and said done
	if t, ok := taken[me]; ok && !t.Done {
		if _, err := provider.LetGoTaken(t.Hashes); err != nil {
			return false, err
		}
		t.Done = true
		taken[me] = t
		changed = true
	}
	// asked to take another computer's set: allowed even when Sign-ins sync
	// is off on this computer (a freshly reinstalled computer joining sync
	// shouldn't have to turn Sign-ins on just to claim its parked set;
	// migken, plugins#2476).
	st.took = nil
	if from := st.take; from != "" && from != me {
		if p, ok := parked[from]; ok {
			out, err := c.signInsOut()
			if err != nil {
				return changed, err
			}
			set := provider.WithoutExcept(p.Plugins, out)
			res, err := provider.TakeParked(set)
			if err != nil {
				return changed, err
			}
			st.took = &res
			if st.Took == nil {
				st.Took = map[string]provider.TakenSignIns{}
			}
			rec := provider.TakenSignIns{By: name, At: time.Now().UTC(), Hashes: provider.TakenHashes(set)}
			st.Took[from], taken[from] = rec, rec
			changed = true
		}
	}
	// the sets this computer took: out of the file, and named taken until
	// the computer they came from says it let them go (a magpie before
	// these, syncing meanwhile, drops the record: it is put back)
	for from, t := range st.Took {
		if r := taken[from]; time.Since(t.At) > provider.TakenKept || r.Done && slices.Equal(r.Hashes, t.Hashes) {
			delete(st.Took, from)
			continue
		}
		delete(parked, from)
		if _, ok := taken[from]; !ok {
			taken[from] = t
		}
	}
	// this computer's own, as it is now: none when it keeps none
	if mine := ownParked(local, me); len(mine.Plugins) > 0 && c.SignIns && c.SignInsPark && !changed {
		if was, ok := parked[me]; ok && maps.Equal(provider.ParkedHashes(was.Plugins), provider.ParkedHashes(mine.Plugins)) {
			mine.At = was.At
		} else {
			mine.At = time.Now().UTC()
		}
		parked[me] = mine
	} else if !changed {
		delete(parked, me)
	}
	maps.DeleteFunc(taken, func(_ string, t provider.TakenSignIns) bool { return time.Since(t.At) > provider.TakenKept })
	if len(parked) == 0 {
		parked = nil
	}
	if len(taken) == 0 {
		taken = nil
	}
	if merged.SignIns == nil && parked == nil && taken == nil {
		return changed, nil
	}
	s := provider.SignIns{}
	if merged.SignIns != nil {
		s = *merged.SignIns
	}
	s.Parked, s.Taken = parked, taken
	merged.SignIns = &s
	return changed, nil
}

// parkOwn puts this computer's set, as collected again after park
// changed its sign-ins, in merged.
func parkOwn(c Config, local *provider.SignIns, merged *backup.Bundle) {
	if merged.SignIns == nil {
		return
	}
	me, _ := usage.Computer()
	s := *merged.SignIns
	s.Parked = maps.Clone(s.Parked)
	delete(s.Parked, me)
	if mine := ownParked(local, me); len(mine.Plugins) > 0 && c.SignIns && c.SignInsPark {
		mine.At = time.Now().UTC()
		if s.Parked == nil {
			s.Parked = map[string]provider.ParkedSignIns{}
		}
		s.Parked[me] = mine
	}
	if len(s.Parked) == 0 {
		s.Parked = nil
	}
	merged.SignIns = &s
}

// ownParked is this computer's set in local, as collected.
func ownParked(local *provider.SignIns, me string) provider.ParkedSignIns {
	if local == nil {
		return provider.ParkedSignIns{}
	}
	return local.Parked[me]
}

// offers are the parked sets of s this computer can take: another
// computer's, its subscriptions not left out here, newest first. Offered
// even before Sign-ins sync is turned on here so a reinstalled computer
// sees what is waiting on the server (migken, plugins#2476).
func offers(c Config, s *provider.SignIns) []Parked {
	if s == nil {
		return nil
	}
	except, err := c.signInsOut()
	if err != nil {
		return nil // which are left out isn't known: none is offered
	}
	me, _ := usage.Computer()
	var out []Parked
	for id, p := range s.Parked {
		set := provider.WithoutExcept(p.Plugins, except)
		if id == me || len(set) == 0 {
			continue
		}
		out = append(out, Parked{Computer: id, Name: p.Name, At: p.At, Subs: provider.ParkedNames(set)})
	}
	slices.SortFunc(out, func(a, b Parked) int { return b.At.Compare(a.At) })
	return out
}

// TakeParked puts in here the sign-ins the computer from keeps in the
// server's file (Parked), in a sync: the set is taken out of the file,
// and that computer, if it still syncs, lets go of them at its next sync.
// Until then both hold them, so it is for a computer that is gone or no
// longer used. What putting them in came to.
func TakeParked(ctx context.Context, from string) (provider.SignInsResult, error) {
	c, ok := Load()
	switch {
	case from == "":
		return provider.SignInsResult{}, errors.New("no computer named")
	case !ok:
		return provider.SignInsResult{}, errors.New("sync is off")
	case c.FollowServer:
		// a computer that follows writes nothing, so the computer the set
		// came from would never be told it was taken
		return provider.SignInsResult{}, errors.New("this computer follows the server and writes nothing to it, so the computer these sign-ins came from would never be told to let them go: stop following first")
	}
	took, err := syncRun(ctx, true, "", from)
	if err != nil {
		return provider.SignInsResult{}, err
	}
	if took == nil {
		return provider.SignInsResult{}, errors.New("those sign-ins aren't kept on the server any more")
	}
	return *took, nil
}

// ForgetPicks removes the settings kept of the subscriptions ids that no
// account here is signed in to (Status().SignIn): their model picks and
// what was set for them. The removal goes to the other computers with the
// next sync, as any change to the providers does; no sign-in is touched. An
// agent on one of their models is moved as when a provider is removed. A
// computer that follows the server sends nothing and would only be given
// them again, so there it is refused (CyberCaius on Discord).
func ForgetPicks(ids []string) error {
	c, ok := Load()
	switch {
	case !ok:
		return errors.New("sync is off")
	case c.FollowServer:
		return errors.New("this computer follows the server and sends nothing to it, so these settings would only come back: remove them on the computer they come from, or stop following first")
	}
	_, err := agent.Reseat(func() error {
		out, err := provider.ForgetPicks(ids)
		if err == nil && len(out) == 0 {
			err = errors.New("none of these has settings here without a sign-in any more")
		}
		return err
	})
	return err
}
