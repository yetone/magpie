package provider

// Parked sign-ins: the ones a copy can't carry (a plugin whose refresh
// token rotates, Stay), kept in a sync's file for the computer that has
// them, so that one reinstalled, or replaced, gets them back without
// signing in again (migken, plugins#2476). A copy can't be used: two
// computers holding one refresh token race to renew it, and the vendor
// turns the loser away for good (#5583). So nothing puts a parked set in
// by itself:
//
//   - the computer that has them (Config.SignInsPark, its own choice)
//     keeps its set in the file, by its computer id (Parked), and sends it
//     again whenever one renews;
//   - another computer is offered the set, with the name of the computer
//     it came from and when it changed last, and takes it only when asked
//     (TakeParked): put in as a moved sign-in is (RestoreSignIns' Moved),
//     the set taken out of the file, and a Taken record left in its place
//     with the hashes of what was taken;
//   - the computer the set came from, if it still syncs, lets go of every
//     sign-in still as taken at its next sync (LetGoTaken: removed, its
//     tokens turned away here as a moved one's are) and marks the record
//     done. One renewed there meanwhile stays there, and the copy taken is
//     spent: the computer that took it signs in to it again.
//
// What is left is a window, from the take to that next sync, where both
// hold one token: the offer says to take a set only from a computer that
// is gone or no longer used.

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// ParkedSignIns are one computer's sign-ins of Stay's kind, kept in a
// sync's file for it (SignIns.Parked).
type ParkedSignIns struct {
	// Name is the computer's, as the Usage page names it.
	Name string `json:"name,omitempty"`
	// At is when the set last changed: a sign-in added, renewed or gone.
	At time.Time `json:"at"`
	// Plugins are the sign-ins, by plugin-auth.json key.
	Plugins map[string]json.RawMessage `json:"plugins"`
}

// TakenSignIns says another computer took a parked set (SignIns.Taken).
type TakenSignIns struct {
	// By is the name of the computer that took it.
	By string    `json:"by,omitempty"`
	At time.Time `json:"at"`
	// Hashes are the taken sign-ins' (credHash): the computer they came
	// from lets go of each one still as it was.
	Hashes []string `json:"hashes"`
	// Done: the computer they came from let go of them.
	Done bool `json:"done,omitempty"`
}

// TakenKept is how long a Taken record stays in the file: long past any
// computer that still syncs reading it.
const TakenKept = 30 * 24 * time.Hour

// Parkable are this computer's sign-ins a sync can't copy that it can
// keep in the file for it: a rotating plugin's, not one taken from the
// vendor's app here (Local: it renews only from that app), and not of a
// subscription left out of sync here (except).
func Parkable(except []string) (map[string]json.RawMessage, error) {
	all, err := plugin.AuthEntries()
	if err != nil {
		return nil, fmt.Errorf("the plugins' sign-ins can't be read: %w", err)
	}
	rotating, out := rotatingPlugins(), exceptIDs(except)
	var got map[string]json.RawMessage
	for k, raw := range all {
		id := plugin.ProviderOf(k)
		if !rotating[id] || out[id] || appBound(raw) {
			continue
		}
		if got == nil {
			got = map[string]json.RawMessage{}
		}
		got[k] = raw
	}
	return got, nil
}

// ParkedHashes are a parked set's sign-ins as hashes, by key: what a sync
// compares, never the tokens.
func ParkedHashes(m map[string]json.RawMessage) map[string]string {
	out := make(map[string]string, len(m))
	for k, raw := range m {
		out[k] = credHash(raw)
	}
	return out
}

// TakenHashes are the hashes a Taken record names for the sign-ins of m.
func TakenHashes(m map[string]json.RawMessage) []string {
	hs := slices.Collect(maps.Values(ParkedHashes(m)))
	slices.Sort(hs)
	return slices.Compact(hs)
}

// ParkedNames are the names of the subscriptions a parked set holds.
func ParkedNames(m map[string]json.RawMessage) []string {
	names := pluginSubNames()
	var out []string
	for k := range m {
		if n := subName(names, plugin.ProviderOf(k)); !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// ParkedIDs are the subscriptions (provider ids) a parked set holds.
func ParkedIDs(m map[string]json.RawMessage) []string {
	var out []string
	for k := range m {
		if id := plugin.ProviderOf(k); !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// WithoutExcept is m without the sign-ins of the subscriptions in except.
func WithoutExcept(m map[string]json.RawMessage, except []string) map[string]json.RawMessage {
	out := exceptIDs(except)
	if len(out) == 0 {
		return m
	}
	got := maps.Clone(m)
	maps.DeleteFunc(got, func(k string, _ json.RawMessage) bool { return out[plugin.ProviderOf(k)] })
	return got
}

// TakeParked puts a parked set in here, as an import puts in sign-ins
// moved to it: each against the sign-in here of the same account, the
// later renewed staying, and its tokens taken off the moved list should
// it have been moved from here before.
func TakeParked(m map[string]json.RawMessage) (SignInsResult, error) {
	if len(m) == 0 {
		return SignInsResult{}, nil
	}
	return RestoreSignIns(&SignIns{Moved: m})
}

// LetGoTaken lets go of this computer's sign-ins another computer took
// (a Taken record's hashes): each one still as taken is removed and its
// tokens turned away here, as an export's move does (plugin.StartMove),
// under its renewal lock, so none renews between the check and the
// removal. One renewed here since isn't the one taken, and stays. It gives
// the keys let go.
func LetGoTaken(hashes []string) ([]string, error) {
	if len(hashes) == 0 {
		return nil, nil
	}
	want := map[string]bool{}
	for _, h := range hashes {
		want[h] = true
	}
	all, err := plugin.AuthEntries()
	if err != nil {
		return nil, fmt.Errorf("the plugins' sign-ins can't be read: %w", err)
	}
	var keys []string
	for k, raw := range all {
		if want[credHash(raw)] {
			keys = append(keys, k)
		}
	}
	// read again under the locks: one renewed before they were held isn't
	// the one taken, and the move is started again without it
	for range 3 {
		if len(keys) == 0 {
			return nil, nil
		}
		m, err := plugin.StartMove(keys)
		if err != nil {
			return nil, fmt.Errorf("the sign-ins can't be let go: %w", err)
		}
		var same []string
		for k, raw := range m.Entries() {
			if want[credHash(raw)] {
				same = append(same, k)
			}
		}
		slices.Sort(same)
		if len(same) == len(m.Entries()) {
			return m.Finish(true)
		}
		if _, err := m.Finish(false); err != nil {
			return nil, err
		}
		keys = same
	}
	return nil, fmt.Errorf("the sign-ins kept renewing while being let go")
}
