package davsync

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/usage"
)

// The days before the window (usage.SharedDays): how long this computer
// keeps its own on the server (Config.UsageDays), and the others', read for
// as long as their computers keep them there (#8034, #11423).

// AllUsageDays is Config.UsageDays' every day this computer has.
const AllUsageDays = -1

// UsageDaysChoices are the days SetUsageDays takes.
var UsageDaysChoices = []int{usage.SharedDays, 365, AllUsageDays}

func (c Config) usageDays() int {
	if c.UsageDays == AllUsageDays || c.UsageDays > usage.SharedDays {
		return c.UsageDays
	}
	return usage.SharedDays
}

// keepUsageFrom is the first of this computer's days kept on the server.
func (c Config) keepUsageFrom(today time.Time) string {
	n := c.usageDays()
	if n == AllUsageDays {
		return "0000-00-00"
	}
	return today.AddDate(0, 0, 1-n).Format(time.DateOnly)
}

// SetUsageDays sets how many of this computer's days of usage stay on the
// server, one of UsageDaysChoices. More, and the next shares put the days
// the server doesn't have; fewer, and they take this computer's own past
// them away. The history on this computer stays either way.
func SetUsageDays(days int) error {
	if !slices.Contains(UsageDaysChoices, days) {
		return fmt.Errorf("usage is kept on the server for 90 or 365 days, or all of it, not %d", days)
	}
	return locked(func() error {
		c, ok := Load()
		if !ok {
			return ErrOff
		}
		c.UsageDays = days
		if days == usage.SharedDays {
			c.UsageDays = 0
		}
		b, err := json.MarshalIndent(c, "", "  ")
		if err != nil {
			return err
		}
		if err := edit.WriteAtomic(path("sync.json"), b); err != nil {
			return err
		}
		return os.Chmod(path("sync.json"), 0o600)
	})
}

// A share does this much of the days before the window and leaves the rest
// to the next, so that years of them don't make one long sync, nor more
// changes than GitHub takes in an hour (a file is a commit there).
var (
	olderReads  = 300
	olderWrites = 100
	olderFor    = 30 * time.Second // each way
)

// olderFault is a share whose days before the window alone went wrong.
type olderFault struct{ error }

func (f olderFault) Unwrap() error { return f.error }

// removePast takes this computer's days it no longer keeps off the server.
// One that won't go is tried again at the next share.
func removePast(ctx context.Context, fs files, past []string) {
	slices.Sort(past)
	for _, f := range past[:min(len(past), olderWrites)] {
		if fs.remove(ctx, f) != nil {
			return
		}
	}
}

// unread marks a file in usageState.Got that can't be used at the version
// it is followed by: sealed with another passphrase, or named for another.
const unread = "!"

// takeOlder brings the others' days before the window in, the newest first.
// One that doesn't open is left out and not asked for again until it
// changes: it may be from before the passphrase was another, which is no
// reason to hold back the days that open.
func takeOlder(ctx context.Context, c Config, u *usageState, fs files, listed map[string]string, older []string, here map[string]bool) error {
	key := func(f string) string { // the day, then whose
		who, day, _ := usageName(f)
		return day + who
	}
	slices.SortFunc(older, func(a, b string) int { return cmp.Compare(key(b), key(a)) })
	until := time.Now().Add(olderFor)
	reads, failed := 0, 0
	var fault error
	for _, f := range older {
		ver := listed[f]
		who, day, _ := usageName(f)
		if got, ok := u.Got[f]; ok && (got == unread+ver || got == ver && here[who+"/"+day]) {
			continue
		}
		if reads == olderReads || failed == 3 || time.Now().After(until) || ctx.Err() != nil {
			break
		}
		reads++
		sealed, err := fs.read(ctx, f)
		if err != nil {
			failed++
			if fault == nil {
				fault = err
			}
			continue
		}
		var d usage.SharedDay
		plain, err := openSealed(sealed, f, c.Passphrase)
		if err == nil {
			err = json.Unmarshal(plain, &d)
		}
		if err != nil || d.Computer != who || d.Day != day {
			u.Got[f] = unread + ver
			continue
		}
		if err := usage.KeepShared(d); err != nil {
			return errors.Join(fault, err)
		}
		u.Got[f] = ver
	}
	return fault
}

// inPart is what Sent has for a day before the window that was put while it
// still went on, and never since: the one there lacks calls.
const inPart = "in part"

// putOlder puts this computer's days from keep to the window on the server,
// the newest first: those it doesn't have there yet, own being the ones
// listed. A day already there is left as it is, unless it is sealed with a
// passphrase this computer no longer has: nobody syncing could read it.
func putOlder(ctx context.Context, c Config, u *usageState, fs files, d usage.SharedDay, keep, from string, own map[string]string) error {
	if keep >= from {
		u.Back = ""
		return nil
	}
	if u.Back != "" && u.Back <= keep {
		u.Back = keep // the days before it are gone from the server
		return nil
	}
	start, err := time.ParseInLocation(time.DateOnly, keep, time.Local)
	if err != nil { // every day
		start = time.Date(2000, 1, 1, 0, 0, 0, 0, time.Local)
	}
	// a day read in part would stay in part on the server
	if f := usage.WholeLog(start); f != nil {
		return f
	}
	days, _ := usage.OwnDays(start)
	served := usage.ServedDays(start)
	for day := range served {
		if _, ok := days[day]; !ok {
			days[day] = []usage.SharedCall{}
		}
	}
	var todo []string
	for day := range days {
		if day >= keep && day < from && (u.Sent[day] == "" || u.Sent[day] == inPart) {
			todo = append(todo, day)
		}
	}
	slices.SortFunc(todo, func(a, b string) int { return strings.Compare(b, a) })
	until := time.Now().Add(olderFor)
	for i, day := range todo {
		if i == olderWrites || time.Now().After(until) || ctx.Err() != nil {
			return nil // the next share goes on
		}
		if f, ok := own[day]; ok && u.Sent[day] != inPart {
			sealed, err := fs.read(ctx, f)
			if err != nil {
				return err
			}
			if _, err := openSealed(sealed, f, c.Passphrase); err == nil {
				u.Sent[day] = "there"
				continue
			}
		}
		d.Day, d.Calls, d.Served = day, days[day], served[day]
		plain, err := json.Marshal(d)
		if err != nil {
			return err
		}
		if err := writeSealed(ctx, fs, d.Computer+"-"+day+usageExt, plain, c.Passphrase); err != nil {
			return err
		}
		u.Sent[day] = sum(plain)
	}
	u.Back = keep
	return nil
}
