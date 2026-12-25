package davsync

// Shared session titles (cheez_ai on X): with Config.SessionTitles on beside
// Usage, a computer puts the titles of the sessions its shared calls are of
// at magpie/usage/<id>.magpie-titles, sealed like the days, so the Usage
// page on the others can say which session a request was. A title can quote
// what the user wrote, so it is off unless picked, each one is masked first
// (masking.Titles: all of it or nothing goes), and nothing of a session but
// its title goes. The others' are brought in whatever this computer's own
// choice is.
//
// What went up is remembered in session-titles.json beside sync.json: each
// title as masked, so it is masked once, and that a file may be on the
// server. Turned off, the file is taken away at the next sync, and each one
// after until the server no longer lists it; only then is
// session-titles.json removed. The other computers let the titles go at
// their next sync.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/masking"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

const titlesExt = ".magpie-titles"

// titlesBatch titles are masked at once, and no batch is begun titlesFor
// after a round's first: the rest go the next round, the latest first.
const titlesBatch = 40

var titlesFor = 20 * time.Second

// titlesPath is what this computer shares of its titles, and that a file of
// them may be on the server.
func titlesPath() string { return path("session-titles.json") }

type titlesKept struct {
	// Whole is the window of days having been gone through; after it only
	// the days made again are looked at for new sessions
	Whole bool `json:"whole,omitempty"`
	// Print is how the titles were masked (masking.TitlesPrint)
	Print string `json:"print,omitempty"`
	// Sessions are those of the shared calls, by "agent:session"
	Sessions map[string]titleKept `json:"sessions,omitempty"`
}

type titleKept struct {
	Day string `json:"day"` // of its last call
	// Of is the title hashed, as Print masks it; Title what goes, "" for
	// one with a value of a kind the user blocks. No Of, not masked yet
	Of    string `json:"of,omitempty"`
	Title string `json:"title,omitempty"`
}

// sharesTitles is whether this computer's titles go up.
func (c Config) sharesTitles() bool { return c.Usage && c.SessionTitles }

// ownTitles are the titles of this computer's sessions, and maskTitles masks
// them; vars for tests.
var (
	ownTitles  = sessions.Titles
	maskTitles = masking.Titles
)

// loadTitles is session-titles.json, empty where there is none; one that
// doesn't parse is made afresh, which only masks the titles once more.
func loadTitles() (titlesKept, error) {
	var k titlesKept
	b, err := os.ReadFile(titlesPath())
	if err != nil && !os.IsNotExist(err) {
		return k, err
	}
	if err == nil && json.Unmarshal(b, &k) != nil {
		k = titlesKept{}
	}
	if k.Sessions == nil {
		k.Sessions = map[string]titleKept{}
	}
	return k, nil
}

func (k titlesKept) save() error {
	b, err := json.Marshal(k)
	if err != nil {
		return err
	}
	if err := edit.WriteAtomic(titlesPath(), b); err != nil {
		return err
	}
	return os.Chmod(titlesPath(), 0o600)
}

// shareTitles brings in the others' titles, then puts this computer's up:
// those of the sessions days, the calls made since since, are of, and of the
// ones found before in the window that starts on first. The first time the
// whole window is gone through.
func shareTitles(ctx context.Context, c Config, u *usageState, fs files, listed map[string]string, id string, days map[string][]usage.SharedCall, first, since time.Time) error {
	err := othersTitles(ctx, c, u, fs, listed, id)
	if !c.sharesTitles() {
		if _, there := listed[id+titlesExt]; there { // takeTitles looks whether it went
			err = errors.Join(err, fs.remove(ctx, id+titlesExt))
		}
		return err
	}
	if k, bad := loadTitles(); bad == nil && !k.Whole && since.After(first) {
		days, _ = usage.OwnDays(first)
	}
	return errors.Join(err, putTitles(ctx, c, u, fs, listed, id, days, first))
}

func othersTitles(ctx context.Context, c Config, u *usageState, fs files, listed map[string]string, id string) error {
	if u.Titles == nil {
		u.Titles = map[string]string{}
	}
	var bad error
	kept := usage.SharedTitlesKept()
	for f, ver := range listed {
		who, ok := strings.CutSuffix(f, titlesExt)
		if !ok || who == id || ver != "" && u.Titles[f] == ver && slices.Contains(kept, who) {
			continue
		}
		b, err := readSealed(ctx, fs, f, c.Passphrase)
		if err == nil {
			var t usage.SharedTitles
			if err = json.Unmarshal(b, &t); err == nil && t.Computer == who { // named for another: left alone
				err = usage.KeepSharedTitles(t)
			}
		}
		if err != nil {
			bad = errors.Join(bad, err)
			continue
		}
		u.Titles[f] = ver
	}
	// turned off there: gone here too
	for _, who := range kept {
		if _, ok := listed[who+titlesExt]; !ok {
			bad = errors.Join(bad, usage.DropSharedTitles(who))
		}
	}
	for f := range u.Titles {
		if _, ok := listed[f]; !ok {
			delete(u.Titles, f)
		}
	}
	return bad
}

func putTitles(ctx context.Context, c Config, u *usageState, fs files, listed map[string]string, id string, days map[string][]usage.SharedCall, first time.Time) error {
	k, err := loadTitles()
	if err != nil {
		return err
	}
	from := first.Format(time.DateOnly)
	for day, calls := range days {
		for _, call := range calls {
			if call.Session == "" || day < from {
				continue
			}
			key := call.Agent + ":" + call.Session
			if s := k.Sessions[key]; day > s.Day {
				s.Day = day
				k.Sessions[key] = s
			}
		}
	}
	k.Whole = true
	keys := make([]string, 0, len(k.Sessions))
	for key, s := range k.Sessions {
		if s.Day < from {
			delete(k.Sessions, key)
			continue
		}
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b string) int { // the latest first
		if n := strings.Compare(k.Sessions[b].Day, k.Sessions[a].Day); n != 0 {
			return n
		}
		return strings.Compare(a, b)
	})
	// a file may be there from here on, whatever happens next
	masked := k.mask(ctx, keys)
	if err := k.save(); err != nil {
		return err
	}
	out := usage.SharedTitles{Computer: id, Titles: map[string]string{}}
	for key, s := range k.Sessions {
		if s.Title != "" && masked == nil { // masking failed: none, not even those it passed before
			out.Titles[key] = s.Title
		}
	}
	_, there := listed[id+titlesExt]
	if len(out.Titles) == 0 && !there {
		return masked
	}
	plain, err := json.Marshal(out)
	if err != nil {
		return err
	}
	if h := sum(plain); !there || u.TitlesSent != h {
		if err := writeSealed(ctx, fs, id+titlesExt, plain, c.Passphrase); err != nil {
			return errors.Join(masked, err)
		}
		u.TitlesSent = h
	}
	return masked
}

// mask masks the titles of keys that are new, changed, or were masked
// another way. One that isn't masked as the settings say now has no Title.
func (k *titlesKept) mask(ctx context.Context, keys []string) error {
	print, err := masking.TitlesPrint()
	if err != nil || print != k.Print {
		for key, s := range k.Sessions {
			k.Sessions[key] = titleKept{Day: s.Day}
		}
		k.Print = print
	}
	if err != nil {
		return fmt.Errorf("session titles: %w", err)
	}
	titles := ownTitles(keys)
	var todo []string
	for _, key := range keys {
		s, t := k.Sessions[key], strings.Join(strings.Fields(titles[key]), " ")
		switch {
		case t == "": // it has none, or is gone from this computer
			k.Sessions[key] = titleKept{Day: s.Day}
		case s.Of != sum([]byte(t)):
			k.Sessions[key] = titleKept{Day: s.Day}
			todo = append(todo, key)
		}
	}
	begun := time.Now()
	for batch := range slices.Chunk(todo, titlesBatch) {
		if time.Since(begun) > titlesFor {
			return nil // the rest go the next round
		}
		ts := make([]string, len(batch))
		for i, key := range batch {
			ts[i] = cutTitle(strings.Join(strings.Fields(titles[key]), " "))
		}
		out, err := maskTitles(ctx, ts)
		if err != nil {
			return fmt.Errorf("session titles: %w", err)
		}
		for i, key := range batch {
			of := sum([]byte(strings.Join(strings.Fields(titles[key]), " ")))
			k.Sessions[key] = titleKept{Day: k.Sessions[key].Day, Of: of, Title: out[i]}
		}
	}
	return nil
}

// cutTitle is t no longer than the titles magpie cuts itself, ending in …
// as they do, for masking.Titles to leave out the word it was cut in.
func cutTitle(t string) string {
	const most = 160
	if utf8.RuneCountInString(t) <= most+1 {
		return t
	}
	return string([]rune(t)[:most]) + "…"
}

// forgetTitles is sync turned off: the server isn't asked for anything more,
// so a file of titles stays there. That there may be one is kept, for a sync
// turned on again without the titles to take it away.
func forgetTitles() {
	if _, err := os.Lstat(titlesPath()); err == nil {
		if err := (titlesKept{}).save(); err != nil {
			log.Printf("davsync: %v", err)
		}
	}
}

// takeTitles takes this computer's titles off the server once they aren't
// shared any more, at every sync until the server doesn't list them.
func takeTitles(ctx context.Context, c Config) error {
	if c.sharesTitles() {
		return nil
	}
	if _, err := os.Lstat(titlesPath()); os.IsNotExist(err) {
		return nil // none went up
	}
	fs, ok := filesOf(c)
	if !ok {
		return nil
	}
	id, _ := usage.Computer()
	const left = "the session titles shared before are still on the server: %w"
	for try := 0; ; try++ {
		listed, err := fs.list(ctx)
		if err != nil {
			return fmt.Errorf(left, err)
		}
		if _, there := listed[id+titlesExt]; !there {
			if err := os.Remove(titlesPath()); err != nil && !os.IsNotExist(err) {
				return err
			}
			return nil
		}
		if try == 2 { // tried again at the next sync
			return fmt.Errorf(left, errors.New("it says it deleted them, and still lists them"))
		}
		if err := fs.remove(ctx, id+titlesExt); err != nil {
			return fmt.Errorf(left, err)
		}
	}
}
