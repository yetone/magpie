package gui

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
	"github.com/yetone/magpie/internal/update"
)

// whatsNew shows what changed once magpie runs a newer release than it last
// did (a Discord user: to see whether their issue was fixed). The version it
// last ran is kept in magpie's own folder; as it starts on a newer one, the
// notes of every release since are asked of the site (where the update feed
// is) the first time a window or magpie web's page asks, and shown once.
// Offline, nothing is shown. Settings can open them again. The notes are
// in the page's language, Chinese or English, where a release has them in
// it (freecss on Discord: they should follow Settings' language).
//
// When the dialog comes up by itself is Settings' "When to show what's
// new" (WhatsNew, humorce on Discord):
//   - Before updating, the default: the notes are in the ask before a
//     restart to update (whatsnew.js), so the restart leaves a note of the
//     version it installs, and that version's first start finds it and
//     keeps quiet (#525: releases come many a day, and a dialog after
//     every "Restart to update" is in the way). An update magpie didn't
//     put in itself (a package manager, a download) had no ask, and its
//     first start shows them.
//   - After updating: no ask, and the first start of a newer version
//     shows them, after a restart to update too.
//   - Off: neither.
//
// The notes are a click away in Settings whatever it says. The dialog's
// "Don't show again today" keeps it quiet for the rest of the local day.
type whatsNew struct {
	mu      sync.Mutex
	after   string                   // the version last run, "" for the current one's notes alone
	pending bool                     // an upgrade whose notes are still to be shown
	quiet   bool                     // the upgrade was the user's own restart to update: not shown by itself
	shown   bool                     // a page has shown them
	notes   map[string][]update.Note // by language and channel (notesKey)
	totals  map[string]int           // how many releases each of notes covers, past MostNotes too
	// again: when notes kept by that key, some in English though asked in
	// Chinese, are asked for again (see untranslated)
	again map[string]time.Time
	back  map[string]backNotes // Settings' "this version and n before it", by language
}

// notesAgain is how long notes some of which came without their
// translation are kept before the site is asked again: magpie-releases'
// notes.yml writes a release's Chinese notes each hour once DeepSeek
// answers (#2260), the site keeps an answer five minutes, and a page kept
// open, or opened again, should show them without a restart (yuu003348 on
// Discord: every release's notes in English).
const notesAgain = 10 * time.Minute

// notesNow is the clock notesAgain is measured by, a variable for tests.
var notesNow = time.Now

// untranslated is whether some of notes, asked in lang, came in English:
// a release the release workflow couldn't translate yet. Chinese is the
// only language the notes are translated into; a release's Chinese notes
// always hold Han, its English ones (almost) never.
func untranslated(notes []update.Note, lang string) bool {
	if lang != "zh" {
		return false
	}
	for _, r := range notes {
		if !strings.ContainsFunc(r.Notes, func(c rune) bool { return unicode.Is(unicode.Han, c) }) {
			return true
		}
	}
	return false
}

// askAgainAt is when notes had now in lang are asked for again, zero for
// never while magpie runs.
func askAgainAt(notes []update.Note, lang string) time.Time {
	if untranslated(notes, lang) {
		return notesNow().Add(notesAgain)
	}
	return time.Time{}
}

// due is whether a time askAgainAt gave has come.
func due(at time.Time) bool { return !at.IsZero() && !notesNow().Before(at) }

// backNotes is the longest "this version and n before it" asked for in a
// language: a shorter one is cut from it, a longer one asked for again.
type backNotes struct {
	n     int
	list  []update.Note
	again time.Time // askAgainAt: some came in English though asked in Chinese
}

var news = &whatsNew{}

// started is when this process began, to tell magpie's folder from before
// it apart from one this run just made.
var started = time.Now()

const lastRunFile = "last-version"

// lastUpdateFile is the last upgrade's notes range, the release it was
// saved for beside the one before it (#6640). It is written before
// last-version moves on, so a later start of the same release finds it.
const lastUpdateFile = "whatsnew-last-update.json"

type notesRange struct {
	Version string `json:"version"`
	After   string `json:"after"`
}

// updatedInAppFile holds the version a restart to update installed, for
// that version's first start to keep its notes to Settings (#525).
const updatedInAppFile = "updated-in-app"

// quietDayFile holds the local day ("2006-01-02") the dialog's "Don't show
// again today" was ticked on.
const quietDayFile = "whatsnew-quiet-day"

// today is the local day, a variable for tests.
var today = func() string { return time.Now().Format("2006-01-02") }

// updatedInApp notes that a restart to update is installing version.
func updatedInApp(version string) {
	if version == "" {
		return
	}
	dir := settings.Dir()
	if err := os.MkdirAll(dir, 0o755); err == nil {
		err = os.WriteFile(filepath.Join(dir, updatedInAppFile), []byte(version+"\n"), 0o644)
		if err != nil {
			log.Println("updated in app:", err)
		}
	}
}

// quietToday is whether "Don't show again today" was ticked today.
func quietToday() bool {
	b, err := os.ReadFile(filepath.Join(settings.Dir(), quietDayFile))
	return err == nil && strings.TrimSpace(string(b)) == today()
}

// setQuietToday ticks (or unticks) "Don't show again today".
func setQuietToday(on bool) error {
	f := filepath.Join(settings.Dir(), quietDayFile)
	if !on {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(settings.Dir(), 0o755); err != nil {
		return err
	}
	return os.WriteFile(f, []byte(today()+"\n"), 0o644)
}

// start reads the version last run and puts this one in its place, with
// the notes range of that upgrade beside it. A start of the same release
// again takes the saved range back for Settings, with no popup.
func (n *whatsNew) start() {
	dir := settings.Dir()
	b, _ := os.ReadFile(filepath.Join(dir, lastRunFile))
	last := strings.TrimSpace(string(b))
	used := usedBefore(dir)
	after, show := update.ShowNotes(last, Version, last == "" && used)
	if last == Version {
		var kept notesRange
		b, err := steady.ReadFile(filepath.Join(dir, lastUpdateFile))
		if err == nil && json.Unmarshal(b, &kept) == nil && kept.Version == Version && update.Released(kept.After) && update.Newer(Version, kept.After) {
			after = kept.After
		}
	}
	freshInstall.Store(last == "" && !used) // takeStable
	// a restart to update into this version: its notes wait in Settings
	mark := filepath.Join(dir, updatedInAppFile)
	m, err := os.ReadFile(mark)
	inApp := err == nil && strings.TrimSpace(string(m)) == Version
	if err == nil && (inApp || update.Released(Version)) {
		os.Remove(mark) // read once; another version's is stale
	}
	n.mu.Lock()
	n.after, n.pending, n.quiet = after, show, inApp
	n.mu.Unlock()
	if !update.Released(Version) || last == Version {
		return // a build from source leaves the release it came after
	}
	if err := os.MkdirAll(dir, 0o755); err == nil {
		b, _ := json.Marshal(notesRange{Version: Version, After: after})
		if err := steady.WriteFile(filepath.Join(dir, lastUpdateFile), append(b, '\n'), 0o644); err != nil {
			log.Println("last update notes:", err)
			return
		}
		err = steady.WriteFile(filepath.Join(dir, lastRunFile), []byte(Version+"\n"), 0o644)
		if err != nil {
			log.Println("last version:", err)
		}
	}
}

// usedBefore is whether magpie's folder held its files before this run: a
// magpie from before the version was kept, not a fresh install.
func usedBefore(dir string) bool {
	for _, f := range []string{"settings.json", "providers.json"} {
		if fi, err := os.Stat(filepath.Join(dir, f)); err == nil && fi.ModTime().Before(started) {
			return true
		}
	}
	return false
}

type whatsNewJSON struct {
	Show     bool          `json:"show"`
	Current  string        `json:"current"`
	Releases []update.Note `json:"releases"`
	// Total: how many releases the notes since the last update cover when
	// more than Releases holds (MostNotes keeps the newest)
	Total int `json:"total,omitempty"`
	// Error: the notes couldn't be had (the site down, or GitHub failing
	// it), as opposed to releases that have none (#661); URL is the
	// current version's release page, where they can be read instead
	Error string `json:"error,omitempty"`
	URL   string `json:"url,omitempty"`
}

// get is what a page shows: after an upgrade, the notes since, once (a
// page showing them says so with seen); asked again (all, from Settings),
// those or the current version's alone.
func (n *whatsNew) get(ctx context.Context, all bool, lang string) whatsNewJSON {
	// Settings' When to show what's new: never by itself on Off (Alex on
	// Discord); settings that can't be read may say Off, so nothing is
	// shown then either
	when := settings.WhatsNewOff
	if s, err := settings.LoadChecked(); err == nil {
		when = s.WhatsNewWhen()
	}
	n.mu.Lock()
	after, pending, shown := n.after, n.pending, n.shown
	key := notesKey(lang)
	notes := n.notes[key]
	again := notes != nil && due(n.again[key])
	// shown by itself: not on Off, nor after a restart to update on Before
	// updating, whose ask had them, nor on a day it was asked not to be
	popup := pending && !shown && when != settings.WhatsNewOff && (!n.quiet || when == settings.WhatsNewAfter) && !quietToday()
	n.mu.Unlock()
	j := whatsNewJSON{Current: Version, Releases: []update.Note{}}
	if (!popup && !all) || !update.Released(Version) {
		return j
	}
	j.URL = update.ReleasePage(Version)
	if notes == nil || again {
		got, total, err := fetchNotes(ctx, after, Version, lang)
		if err != nil && !again {
			j.Error = err.Error()
		}
		n.mu.Lock()
		if len(got) > 0 {
			// kept: they don't change while magpie runs, but for a
			// translation written since (askAgainAt)
			notes = got
			if n.notes == nil {
				n.notes = map[string][]update.Note{}
			}
			n.notes[key] = got
			if n.totals == nil {
				n.totals = map[string]int{}
			}
			n.totals[key] = total
		}
		if len(got) > 0 || again {
			if n.again == nil {
				n.again = map[string]time.Time{}
			}
			// asked again failing: the notes had are shown, and asked for
			// again later
			n.again[key] = askAgainAt(notes, lang)
		}
		n.mu.Unlock()
	}
	if len(notes) > 0 {
		j.Releases = notes
		n.mu.Lock()
		if t := n.totals[key]; t > len(notes) {
			j.Total = t
		}
		n.mu.Unlock()
	}
	j.Show = popup && len(j.Releases) > 0
	return j
}

// notesKey is what the notes since the last update are kept by: their
// language, and the channel, whose cap on how many are shown (MostNotes)
// differs.
func notesKey(lang string) string {
	if ch := update.Channel(); ch != "" {
		return lang + "|" + ch
	}
	return lang
}

// before is Settings' other ranges (Linka on Discord): this version's notes
// and those of the count releases before it, newest first. They are asked
// of the site once per language for the longest count asked so far, and
// kept while magpie runs, as the releases up to this one don't change. A
// failed ask is said (Error), with the notes of a shorter range asked
// before, if any, so a page keeps what it had.
func (n *whatsNew) before(ctx context.Context, count int, lang string) whatsNewJSON {
	j := whatsNewJSON{Current: Version, Releases: []update.Note{}}
	if !update.Released(Version) {
		return j
	}
	j.URL = update.ReleasePage(Version)
	n.mu.Lock()
	got, ok := n.back[lang]
	n.mu.Unlock()
	again := ok && got.n >= count && due(got.again)
	if !ok || got.n < count || again {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		list, err := update.NotesBack(ctx, Version, count, lang)
		cancel()
		switch {
		case err != nil && again:
			// the range had stays, asked for again later
			log.Println("release notes:", err)
			n.mu.Lock()
			if b, ok := n.back[lang]; ok && b.n == got.n {
				b.again = notesNow().Add(notesAgain)
				n.back[lang] = b
			}
			n.mu.Unlock()
		case err != nil:
			log.Println("release notes:", err)
			j.Error = err.Error()
		default:
			got, ok = backNotes{count, list, askAgainAt(list, lang)}, true
			n.mu.Lock()
			if n.back == nil {
				n.back = map[string]backNotes{}
			}
			if n.back[lang].n <= count {
				n.back[lang] = got
			}
			n.mu.Unlock()
		}
	}
	if ok {
		j.Releases = update.Back(got.list, Version, count)
	}
	return j
}

// backCount is the range a page asks for (?last=10, 20, 50 or 100), 0 for
// the notes since the last update.
func backCount(r *http.Request) int {
	for _, c := range update.BackCounts {
		if r.URL.Query().Get("last") == strconv.Itoa(c) {
			return c
		}
	}
	return 0
}

// waiting is Settings' "Since the last update" while an update waits: the
// notes of every release after this one up to it, marked not installed
// yet, and how many there are past MostNotes. Only those, not the ones the
// last update brought, which are installed (AlanWang1027713 on X: on
// 0.1.5475 with 0.1.5477 waiting, the list ran from 0.1.5456 under a
// heading of 0.1.5476 – 0.1.5477). Every one of them comes from the site,
// as the restart's dialog has them (update/notes; 小八 on Discord: on
// 0.1.1398 with 0.1.1409 waiting, 0.1.1399 to 0.1.1408 were missing), with
// the update's own when the site can't say. Nothing waiting, or nothing
// known of it, is nil.
func waiting(ctx context.Context, u updateJSON, lang string) ([]update.Note, int) {
	switch u.State {
	case "ready", "available", "downloading", "found":
	default:
		return nil, 0
	}
	if !update.Released(Version) || u.Latest == "" || !update.Newer(u.Latest, Version) {
		return nil, 0
	}
	ahead, total, _ := fetchNotes(ctx, Version, u.Latest, lang)
	if len(ahead) == 0 && strings.TrimSpace(u.Notes) != "" {
		ahead, total = []update.Note{{Version: u.Latest, Notes: u.Notes, URL: u.URL}}, 1
	}
	if len(ahead) == 0 {
		return nil, 0
	}
	for i := range ahead {
		ahead[i].Pending = true
	}
	return ahead, max(total, len(ahead))
}

func (n *whatsNew) seen() {
	n.mu.Lock()
	n.shown = true
	n.mu.Unlock()
}

// fetchNotes asks the site for the notes since after; a site without the
// list yet, or one that can't be reached, leaves the update feed, whose
// newest release has its notes, for when that is the current one. The
// error says the notes couldn't be had, which the page tells apart from
// releases without notes (#661): the list failed and the feed had none.
//
// total is how many releases have notes in that range, the ones past
// MostNotes too, so a list cut short says how many it left out.
func fetchNotes(ctx context.Context, after, upto, lang string) (notes []update.Note, total int, _ error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	notes, total, failed := update.NotesBetweenTotal(ctx, after, upto, lang)
	if failed == nil && len(notes) > 0 {
		return notes, total, nil
	}
	if failed != nil {
		log.Println("release notes:", failed)
	}
	rel, err := update.LatestIn(ctx, lang)
	if err != nil {
		return nil, 0, failed
	}
	notes = update.Between([]update.Note{{Version: rel.Version, Notes: rel.Notes, URL: rel.URL}}, after, upto)
	if len(notes) == 0 {
		return nil, 0, failed
	}
	return notes, len(notes), nil
}

// pageLang is the language a page asks in, its own (?lang=, zh or en), or
// without one the app's, as the tray menu has it, in the languages release
// notes come in.
func pageLang(r *http.Request) string {
	if l := askedLang(r); l != "" {
		return l
	}
	return notesLang(trayLang(settings.Shared().Lang, systemLang))
}

// askedLang is the language a page names (?lang=): zh for any Chinese, en
// for anything else, "" for none.
func askedLang(r *http.Request) string {
	switch l := strings.ToLower(r.URL.Query().Get("lang")); {
	case strings.HasPrefix(l, "zh"):
		return "zh"
	case l != "":
		return "en"
	}
	return ""
}

func whatsNewRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/whatsnew", func(rw http.ResponseWriter, r *http.Request) {
		all, lang := r.URL.Query().Get("all") != "", pageLang(r)
		if c := backCount(r); all && c > 0 {
			writeJSON(rw, news.before(r.Context(), c, lang))
			return
		}
		if all && update.Released(Version) {
			if ahead, total := waiting(r.Context(), updates.jsonIn(askedLang(r)), lang); len(ahead) > 0 {
				j := whatsNewJSON{Current: Version, Releases: ahead, URL: update.ReleasePage(Version)}
				if total > len(ahead) {
					j.Total = total
				}
				writeJSON(rw, j)
				return
			}
		}
		writeJSON(rw, news.get(r.Context(), all, lang))
	})
	mux.HandleFunc("POST /api/whatsnew/seen", func(rw http.ResponseWriter, r *http.Request) {
		news.seen()
		rw.WriteHeader(http.StatusNoContent)
	})
	// today: the dialog's "Don't show again today", ticked or unticked
	mux.HandleFunc("POST /api/whatsnew/today", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		if err := setQuietToday(in.On); err != nil {
			http.Error(rw, err.Error(), http.StatusInternalServerError)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
}
