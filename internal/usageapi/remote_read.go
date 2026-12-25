package usageapi

// Reading the usage of the Remote magpies (#6211): while a page of this
// computer's window shows the requests, the days of theirs that are out of
// date are asked for behind it, and kept by usage.KeepRemote, from which
// the page is drawn like from any other computer's days. Nothing is asked
// with no page open, and the CLI and TUI show what is kept.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// How a Remote magpie's usage stands (RemoteState.State).
const (
	RemoteOK   = "ok"
	RemoteOff  = "off"  // its key may not see it there
	RemoteOld  = "old"  // the magpie there doesn't tell it
	RemoteAway = "away" // not reached, or it couldn't answer
)

// RemoteState is a Remote magpie on the page that shows its usage.
type RemoteState struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
	// Key is the key it is asked with, masked as its row shows it there,
	// while that key may not see the usage.
	Key string `json:"key,omitempty"`
	// Computer is whose calls came through it, "" when none ever did.
	Computer string `json:"computer,omitempty"`
	State    string `json:"state"`
	// At is when its usage was last told, while it is away.
	At *time.Time `json:"at,omitempty"`
	// Reading: days before the newest ones are still on their way.
	Reading bool `json:"reading,omitempty"`
}

// remoteWait is how long one that didn't tell is left before it is asked
// again: one updated, or allowed to there, shows up while the page is open.
var remoteWait = map[string]time.Duration{RemoteOff: 30 * time.Second, RemoteOld: time.Minute, RemoteAway: time.Minute}

// remoteRead is what is known of one Remote magpie, for as long as magpie runs.
type remoteRead struct {
	state   string // "" until it was asked
	at      time.Time
	reading bool
	older   bool // the days read now are before the newest ones
}

var remotes = struct {
	sync.Mutex
	of map[string]*remoteRead
	wg sync.WaitGroup
}{of: map[string]*remoteRead{}}

// ReadRemotes is how each Remote magpie's usage stands, in the order they
// were added, the days of it that are out of date being asked for behind
// the answer.
func ReadRemotes() []RemoteState {
	ps := provider.RemoteMagpies()
	usage.KeepRemotes(func(id string) bool {
		return slices.ContainsFunc(ps, func(p provider.Provider) bool { return p.ID == id }) || !provider.RemoteMagpieGone(id)
	})
	var out []RemoteState
	now := time.Now()
	for _, p := range ps {
		if !p.On() {
			continue // what is kept of it stays
		}
		from, to, stale := usage.RemoteNext(p.ID, now)
		c, had := usage.RemoteThrough(p.ID)
		remotes.Lock()
		r := remotes.of[p.ID]
		if r == nil {
			r = &remoteRead{}
			remotes.of[p.ID] = r
		}
		if age := now.Sub(r.at); stale && !r.reading && (age < 0 || age >= remoteWait[r.state]) {
			r.reading, r.older = true, olderDays(from, now)
			remotes.wg.Add(1)
			go r.read(p, from, to)
		}
		s := RemoteState{Provider: p.ID, Name: p.Shown(), Computer: c.ID, State: cmp.Or(r.state, RemoteOK), Reading: r.reading && r.older}
		remotes.Unlock()
		if s.State == RemoteOld && had {
			s.State = RemoteAway // it told some before
		}
		if s.State == RemoteAway && had && !c.At.IsZero() {
			s.At = &c.At
		}
		if s.State == RemoteOff {
			keys := append([]provider.KeyAccount{{Key: p.Key}}, p.Keys...)
			s.Key = access.Masked(keys[max(0, slices.IndexFunc(keys, func(k provider.KeyAccount) bool { return k.Key != "" }))].Key)
		}
		out = append(out, s)
	}
	return out
}

// olderDays is whether days from from on begin before the newest ones,
// which are read again as they are looked at.
func olderDays(from string, now time.Time) bool {
	return from < now.AddDate(0, 0, -1).Format(time.DateOnly)
}

// read asks p for the days from from to to and then for the rest that are
// out of date, a step at a time, the newest first.
func (r *remoteRead) read(p provider.Provider, from, to string) {
	defer remotes.wg.Done()
	state := RemoteOK
	for {
		if err := readRemote(p, from, to); err != nil {
			switch {
			case errors.Is(err, provider.ErrRemoteUsageOff):
				// what it told while it could goes too
				state = RemoteOff
				usage.KeepRemotes(func(id string) bool { return id != p.ID })
			case errors.Is(err, provider.ErrRemoteUsageOld):
				state = RemoteOld
			default:
				state = RemoteAway
			}
			break
		}
		now := time.Now()
		f, t, more := usage.RemoteNext(p.ID, now)
		if !more || t >= to { // each step ends before the last one began
			break
		}
		from, to = f, t
		remotes.Lock()
		r.state, r.older = RemoteOK, olderDays(from, now)
		remotes.Unlock()
	}
	remotes.Lock()
	r.state, r.at, r.reading, r.older = state, time.Now(), false, false
	remotes.Unlock()
}

func readRemote(p provider.Provider, from, to string) error {
	b, err := provider.RemoteUsage(context.Background(), p, from, to)
	if err != nil {
		return err
	}
	var a usage.RemoteAnswer
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	name := p.Shown()
	if pr := provider.Preset(provider.RemoteMagpiePreset); pr != nil && name == pr.Name {
		name = "" // not named here: by what it calls itself
	}
	changed, err := usage.KeepRemote(p.ID, name, to, a, time.Now())
	if changed {
		usage.SettleShared()
	}
	return err
}

// LedgerHere is a page of the ledger for this computer's own window, with
// how the Remote magpies' part of it stands.
type LedgerHere struct {
	Ledger
	Remotes []RemoteState `json:"remotes,omitempty"`
}

// remoteFaces is face, a provider of another computer's that isn't known
// here by what it is called there.
func remoteFaces(face func(id string) Named) func(id string) Named {
	there := usage.RemoteFaces()
	if len(there) == 0 {
		return face
	}
	return func(id string) Named {
		a := face(id)
		if f := there[id]; a.Name == id && f.Name != "" {
			a.Name = f.Name
			if pr := provider.Preset(f.Preset); pr != nil && a.Icon == "generic" {
				a.Icon = cmp.Or(pr.Icon, a.Icon)
			}
		}
		return a
	}
}
