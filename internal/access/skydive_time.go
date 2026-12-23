package access

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// skydiveSaved is how often the time a session goes on is written down
// while it does: what a crash loses is less.
const skydiveSaved = time.Minute

// skydive is how long each key's Skydive sessions went on today, which
// Key.SkydiveMinutes holds them to: what the file has, and what was added
// since it was written. The gateway alone adds to it; the page and the CLI
// read the file.
var skydive struct {
	sync.Mutex
	path  string
	mod   time.Time
	day   time.Time // when the day the rest is of began
	saved map[string]time.Duration
	more  map[string]time.Duration
	wrote time.Time
}

// skydiveFile is skydive-time.json: the day, and the seconds of it by key.
type skydiveFile struct {
	Day     time.Time          `json:"day"`
	Seconds map[string]float64 `json:"seconds"`
}

func skydivePath() string { return filepath.Join(settings.Dir(), "skydive-time.json") }

// readSkydive has skydive hold the file as it is now, and today's time
// alone. A file that can't be read says nothing of what was used, which is
// an error and never none. Called with skydive held.
func readSkydive(now time.Time) error {
	if path := skydivePath(); path != skydive.path { // a test's own HOME
		skydive.path, skydive.mod, skydive.day, skydive.saved, skydive.more, skydive.wrote = path, time.Time{}, time.Time{}, nil, nil, time.Time{}
	}
	fi, err := os.Stat(skydive.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		skydive.mod, skydive.saved = time.Time{}, nil
	case err != nil:
		return err
	case !fi.ModTime().Equal(skydive.mod):
		b, err := os.ReadFile(skydive.path)
		if err != nil {
			return err
		}
		var f skydiveFile
		if err := json.Unmarshal(b, &f); err != nil {
			return fmt.Errorf("%s: %w", skydive.path, err)
		}
		skydive.mod, skydive.saved = fi.ModTime(), map[string]time.Duration{}
		if f.Day.Before(skydive.day) || f.Day.After(now) {
			break // another day's, or a clock's that was wrong
		}
		if f.Day.After(skydive.day) {
			skydive.day = f.Day
		}
		for id, s := range f.Seconds {
			skydive.saved[id] = time.Duration(s * float64(time.Second))
		}
	}
	if start, _ := Window("day", now); start.After(skydive.day) || skydive.day.After(now) {
		skydive.day, skydive.saved, skydive.more = start, nil, nil
	}
	return nil
}

// SkydiveSpend adds d to what who's Skydive sessions, and its issuer's,
// went on today. It is kept for a key with no limit too, which may be
// given one later in the day. over is the end of a session: it is written
// down at once.
func SkydiveSpend(who Identity, d time.Duration, over bool) {
	if who.KeyID == "" {
		return
	}
	skydive.Lock()
	defer skydive.Unlock()
	now := Now()
	if readSkydive(now) != nil {
		return // SkydiveLeft says so
	}
	if skydive.more == nil {
		skydive.more = map[string]time.Duration{}
	}
	for id := &who; id != nil; id = id.Issuer {
		skydive.more[id.KeyID] += max(d, 0)
	}
	if !over && now.Sub(skydive.wrote).Abs() < skydiveSaved {
		return
	}
	skydive.wrote = now
	f := skydiveFile{Day: skydive.day, Seconds: map[string]float64{}}
	sum := maps.Clone(skydive.saved)
	if sum == nil {
		sum = map[string]time.Duration{}
	}
	for id, d := range skydive.more {
		sum[id] += d
	}
	for id, d := range sum {
		f.Seconds[id] = d.Round(time.Millisecond).Seconds()
	}
	b, err := json.Marshal(f)
	if err == nil {
		err = writePrivate(skydive.path, b)
	}
	if err != nil { // more keeps it, for the next time
		log.Printf("skydive: how long the sessions of today went on couldn't be written down: %v", err)
		return
	}
	skydive.saved, skydive.more, skydive.mod = sum, nil, time.Time{}
	if fi, err := os.Stat(skydive.path); err == nil {
		skydive.mod = fi.ModTime()
	}
}

// SkydiveUsed is how long the key id's Skydive sessions, and those of the
// keys issued under it, went on today.
func SkydiveUsed(id string) (time.Duration, error) {
	skydive.Lock()
	defer skydive.Unlock()
	if err := readSkydive(Now()); err != nil {
		return 0, err
	}
	return skydive.saved[id] + skydive.more[id], nil
}

// SkydiveTime is what a key's SkydiveMinutes leave it today.
type SkydiveTime struct {
	Key     string // its name
	Minutes int    // a day
	Left    time.Duration
}

// SkydiveLeft is how much longer who's Skydive sessions may go on today:
// by its own time or its issuer's, whichever has less left; nil when
// neither is held to one.
func SkydiveLeft(who Identity) (*SkydiveTime, error) {
	var least *SkydiveTime
	for id := &who; id != nil; id = id.Issuer {
		if id.KeyID == "" || id.SkydiveMinutes <= 0 {
			continue
		}
		used, err := SkydiveUsed(id.KeyID)
		if err != nil {
			return nil, fmt.Errorf("magpie can't read how long the Skydive sessions of the gateway key %q went on today: %w", id.KeyName, err)
		}
		t := SkydiveTime{id.KeyName, id.SkydiveMinutes, max(time.Duration(id.SkydiveMinutes)*time.Minute-used, 0)}
		if least == nil || t.Left < least.Left {
			least = &t
		}
	}
	return least, nil
}
