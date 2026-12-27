package usage

// The days of a Remote magpie's computer, as it told them
// (remote_days.go), kept in usage-remote beside the ones a sync brings
// (usage-others), so the Usage pages count them like any other computer's
// and go on showing the last known ones while that computer is off.
//
// A computer can be both synced and read through its Remote magpie. A day
// counts once then, by the copy that knows more of it (fuller): a day is in
// usage-remote only while its copy there is the one that counts, which is
// settled when either copy is written, so no reader compares them. Equal
// copies count by the synced one, which says more of a call (its
// repository, its account).
//
// They are dropped when the key may no longer see them there or the Remote
// magpie is removed, and no sync, backup or gateway key carries them on.

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/edit"
)

// RemoteDir is where the days read through Remote magpies are kept: one
// folder a computer, a file a day (keptDay) and its remoteAbout.
func RemoteDir() string { return filepath.Join(dir(), "usage-remote") }

func remoteFile(computer, day string) string {
	return filepath.Join(RemoteDir(), computer, day+".json")
}

// remoteAbout is usage-remote/<id>/about: what is known of the computer
// beside its calls.
type remoteAbout struct {
	Name string `json:"name"`
	// Through are the Remote magpies (provider ids) it is read through:
	// one computer can be set up at two addresses.
	Through []string `json:"through"`
	// Days are the days asked for, one with no calls too.
	Days map[string]remoteTold `json:"days"`
	// Providers are what its providers are called there.
	Providers map[string]RemoteFace `json:"providers,omitempty"`
}

type remoteTold struct {
	At  time.Time `json:"at"`            // when it was last told
	Sum string    `json:"sum,omitempty"` // of what was told, "" for no calls
	// Synced: the synced copy counts, so the day isn't in usage-remote.
	Synced bool `json:"synced,omitempty"`
}

func aboutFile(computer string) string { return filepath.Join(RemoteDir(), computer, "about") }

func readAbout(computer string) (a remoteAbout) {
	if b, err := os.ReadFile(aboutFile(computer)); err == nil {
		json.Unmarshal(b, &a)
	}
	if a.Days == nil {
		a.Days = map[string]remoteTold{}
	}
	return a
}

func (a remoteAbout) write(computer string) error {
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return writeKept(aboutFile(computer), b)
}

// writeKept writes a file of another computer's usage, for this user alone.
func writeKept(f string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return err
	}
	if err := edit.WriteAtomic(f, b); err != nil {
		return err
	}
	return os.Chmod(f, 0o600)
}

// remoteAbouts are the computers read through Remote magpies, by id.
func remoteAbouts() map[string]remoteAbout {
	out := map[string]remoteAbout{}
	cs, _ := os.ReadDir(RemoteDir())
	for _, c := range cs {
		if c.IsDir() && validID(c.Name()) {
			out[c.Name()] = readAbout(c.Name())
		}
	}
	return out
}

// RemoteComputer is a computer whose usage is read through a Remote magpie.
type RemoteComputer struct {
	ID string
	// At is when the newest day of its usage was last told.
	At time.Time
}

// RemoteThrough is the computer read through the Remote magpie with this
// provider id, if its usage was ever told.
func RemoteThrough(id string) (RemoteComputer, bool) {
	for c, a := range remoteAbouts() {
		if slices.Contains(a.Through, id) {
			out, last := RemoteComputer{ID: c}, ""
			for day, told := range a.Days {
				if day > last {
					out.At, last = told.At, day
				}
			}
			return out, true
		}
	}
	return RemoteComputer{}, false
}

// RemoteFaces are what the providers of the computers read through Remote
// magpies are called there, by id.
func RemoteFaces() map[string]RemoteFace {
	out, all := map[string]RemoteFace{}, remoteAbouts()
	for _, c := range slices.Sorted(maps.Keys(all)) {
		for id, f := range all[c].Providers {
			if _, had := out[id]; !had {
				out[id] = f
			}
		}
	}
	return out
}

// RemoteOnly are the computers whose usage is here through a Remote magpie
// alone, no sync bringing any of it.
func RemoteOnly() []string {
	var out []string
	synced := map[string]bool{}
	for _, k := range SharedKept() {
		c, _, _ := strings.Cut(k, "/")
		synced[c] = true
	}
	for c := range remoteAbouts() {
		if !synced[c] {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return out
}

const (
	// remoteFresh is how long the newest days are good for, whose calls
	// come as they are looked at; remoteOlder is an older day's.
	remoteFresh = time.Minute
	remoteOlder = 24 * time.Hour
)

// remoteCostMost is the most one call told by another magpie, or by a
// plugin of a call made outside magpie, is believed to have cost, in USD:
// a cost past it, or one that isn't a number, is none said.
const remoteCostMost = 1e6

// RemoteNext are the days to ask the Remote magpie id for next, the newest
// ones that are out of date, at most remoteStep of them; false when all
// the days kept are good. The computer there can be a day ahead or behind.
func RemoteNext(id string, now time.Time) (from, to string, ok bool) {
	var days map[string]remoteTold
	for c, a := range remoteAbouts() {
		if slices.Contains(a.Through, id) {
			days = a.Days
			for day, told := range days {
				if _, err := os.Stat(sharedFile(c, day)); told.Synced && err != nil {
					delete(days, day) // the copy that counted is gone
				}
			}
			break
		}
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location())
	n := 0
	for i := 1; i > 1-SharedDays && n < remoteStep; i-- {
		day, good := today.AddDate(0, 0, i).Format(time.DateOnly), remoteOlder
		if i >= -1 {
			good = remoteFresh
		}
		told, had := days[day]
		if age := now.Sub(told.At); had && age >= 0 && age < good {
			if to != "" {
				break
			}
			continue
		}
		if to == "" {
			to = day
		}
		from = day
		n++
	}
	return from, to, to != ""
}

// KeepRemote keeps what the Remote magpie through answered when asked for
// the days up to asked, and says whether any of it is new. name is what
// that computer is called here, "" for what it calls itself.
func KeepRemote(through, name, asked string, a RemoteAnswer, now time.Time) (changed bool, err error) {
	if self, _ := Computer(); !validID(a.Computer) || a.Computer == self {
		return false, errors.New("the answer isn't another computer's usage")
	}
	first, err := time.Parse(time.DateOnly, a.From)
	if err != nil {
		return false, err
	}
	last, err := time.Parse(time.DateOnly, asked)
	if err != nil {
		return false, err
	}
	if last.Before(first) || last.Sub(first) > remoteStep*24*time.Hour {
		return false, errors.New("the answer is of other days than were asked for")
	}
	told := map[string]RemoteDay{}
	for _, d := range a.Days {
		told[d.Day] = d
	}
	settleMu.Lock()
	defer settleMu.Unlock()
	// the address may have been another computer's before
	forgetThrough(func(computer, id string) bool { return id != through || computer == a.Computer })
	about := readAbout(a.Computer)
	called := about.Name
	about.Name = cmp.Or(remoteLabel(name), remoteLabel(a.Name), a.Computer)
	if !slices.Contains(about.Through, through) {
		about.Through = append(about.Through, through)
	}
	if about.Providers == nil {
		about.Providers = map[string]RemoteFace{}
	}
	for id, f := range a.Providers {
		about.Providers[remoteLabel(id)] = RemoteFace{Name: remoteLabel(f.Name), Preset: remoteLabel(f.Preset)}
	}
	// A page is drawn again when a day changes, so the name is there before
	// the days are: one drawn in between would go on with the id for it.
	if called != about.Name {
		if err := about.write(a.Computer); err != nil {
			return false, err
		}
	}
	for at := first; !at.After(last); at = at.AddDate(0, 0, 1) {
		day := at.Format(time.DateOnly)
		was, got := about.Days[day], remoteTold{At: now}
		raw := told[day]
		if len(raw.Calls)+len(raw.Served) > 0 {
			b, _ := json.Marshal(raw)
			sum := sha256.Sum256(b)
			got.Sum = hex.EncodeToString(sum[:8])
		}
		f := remoteFile(a.Computer, day)
		_, statErr := os.Stat(f)
		kept := statErr == nil
		if was.Synced {
			if _, err := os.Stat(sharedFile(a.Computer, day)); err != nil {
				was = remoteTold{Sum: "gone"} // the copy that counted
			}
		}
		if got.Sum == was.Sum && kept == (got.Sum != "" && !was.Synced) {
			got.Synced = was.Synced
			about.Days[day] = got
			continue
		}
		d := raw.kept(a, at)
		if got.Sum != "" {
			if synced, ok := readKept(sharedFile(a.Computer, day)); ok && !fuller(d, synced) {
				got.Synced = true
			}
		}
		if got.Sum == "" || got.Synced {
			if kept {
				os.Remove(f)
				changed = true
			}
		} else {
			b, err := json.Marshal(d)
			if err == nil {
				err = writeKept(f, b)
			}
			if err != nil {
				return changed, err
			}
			forgetPassed(f)
			changed = true
		}
		about.Days[day] = got
	}
	// a day too old for either computer to tell of again stays; what was
	// known of when it was told doesn't
	for day := range about.Days {
		if day < now.AddDate(0, 0, -2*SharedDays).Format(time.DateOnly) {
			delete(about.Days, day)
		}
	}
	if err := about.write(a.Computer); err != nil {
		return changed, err
	}
	if called != "" && called != about.Name && !changed {
		// for the same reason, a new name with no new day
		if days := keptDaysOf(a.Computer); len(days) > 0 {
			f := remoteFile(a.Computer, slices.Max(days))
			changed = os.Chtimes(f, now, now) == nil
		}
	}
	return changed, nil
}

// keptDaysOf are the days of the computer's in usage-remote.
func keptDaysOf(computer string) (days []string) {
	for _, k := range keptIn(RemoteDir()) {
		if c, day, _ := strings.Cut(k, "/"); c == computer {
			days = append(days, day)
		}
	}
	return days
}

// kept is the day as it is written here: what a call can't be is dropped
// or cut, as the answer is another computer's word.
func (raw RemoteDay) kept(a RemoteAnswer, at time.Time) keptDay {
	d := keptDay{SharedDay: SharedDay{Computer: a.Computer, Name: remoteLabel(a.Name), Host: remoteLabel(a.Host), Day: raw.Day, Calls: []SharedCall{}}}
	for _, c := range raw.Calls {
		// a day anywhere begins 14 hours before UTC's at most, and ends
		// 12 after
		if c.Time.Before(at.Add(-14*time.Hour)) || c.Time.After(at.Add(36*time.Hour)) {
			continue
		}
		for _, s := range []*string{&c.Agent, &c.Provider, &c.Model, &c.Operation, &c.Kind, &c.Requested, &c.Served, &c.Wire, &c.Effort, &c.TierSent, &c.TierServed, &c.RequestID} {
			*s = remoteLabel(*s)
		}
		for _, n := range []*int{&c.Input, &c.Output, &c.CacheRead, &c.CacheWrite, &c.CacheWrite1h, &c.Reasoning, &c.Status, &c.Tries} {
			*n = min(max(*n, 0), 1<<40)
		}
		for _, n := range []*int64{&c.Millis, &c.TTFT, &c.FirstText, &c.Flow} {
			*n = min(max(*n, 0), 1<<40)
		}
		if c.Cost != nil && (*c.Cost < 0 || *c.Cost > remoteCostMost) {
			c.Cost = nil
		}
		if c.Source != "log" && c.Source != SourceReported {
			c.Source = ""
		}
		d.Calls = append(d.Calls, c.shared())
	}
	for _, rid := range raw.Served {
		d.Served = append(d.Served, remoteLabel(rid))
	}
	return d
}

// remoteLabel is a name another computer said, on one line and no longer
// than a name is.
func remoteLabel(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, s))
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200])
	}
	return s
}

// fuller is whether a tells more of the day than b, two copies of one
// computer's: it goes on for longer, or has more calls.
func fuller(a, b keptDay) bool {
	at, bt := lastCall(a), lastCall(b)
	if !at.Equal(bt) {
		return at.After(bt)
	}
	return len(a.Calls)+len(a.Held) > len(b.Calls)+len(b.Held)
}

func lastCall(d keptDay) (last time.Time) {
	for _, calls := range [][]SharedCall{d.Calls, d.Held} {
		for _, c := range calls {
			if c.Time.After(last) {
				last = c.Time
			}
		}
	}
	return last
}

// syncedOver settles which copy of a day counts once a sync wrote d.
// Called with settleMu held.
func syncedOver(d SharedDay) {
	f := remoteFile(d.Computer, d.Day)
	r, ok := readKept(f)
	if !ok || fuller(r, keptDay{SharedDay: d}) {
		return
	}
	about := readAbout(d.Computer)
	told := about.Days[d.Day]
	told.Synced = true
	about.Days[d.Day] = told
	if about.write(d.Computer) == nil {
		os.Remove(f)
	}
}

// KeepRemotes drops the days of the computers no Remote magpie keep says
// yes to leads to any more.
func KeepRemotes(keep func(id string) bool) {
	if _, err := os.Stat(RemoteDir()); err != nil {
		return
	}
	settleMu.Lock()
	defer settleMu.Unlock()
	forgetThrough(func(_, id string) bool { return keep(id) })
}

// forgetThrough takes out the ways to a computer keep says no to, and the
// computer's days with its last one. Called with settleMu held.
func forgetThrough(keep func(computer, id string) bool) {
	for c, a := range remoteAbouts() {
		left := slices.DeleteFunc(slices.Clone(a.Through), func(id string) bool { return !keep(c, id) })
		switch {
		case len(left) == 0:
			os.RemoveAll(filepath.Join(RemoteDir(), c))
		case len(left) < len(a.Through):
			a.Through = left
			a.write(c)
		}
	}
}
