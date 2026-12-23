package sessions

import (
	"slices"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// keptList is the listing listSessions last made, and what it was made
// from. The Sessions page lists every session every 15 s, and between two
// polls the files mostly haven't changed, while each listing grouped,
// sorted and assembled every one of them again: over ~17k real sessions
// ~25 ms and ~12 MB of a poll, before the page's own copies. Guarded by mu.
var keptList listKept

type listKept struct {
	files []keptFile
	gen   uint64
	limit int
	at    time.Time
	// out is the listing's own: no caller has it. places are its rows' keys
	// and what they sort by. When it was cut at limit, every session up to
	// last is in it and none after.
	out    []Session
	places []listPlace
	cut    bool
	last   listPlace
	from   listFrom
	// the answers the listing got from the prices, Codex's names and
	// Claude Desktop's, asked again before it is given out
	prices  map[string]*catalog.Price
	titles  titleAnswers
	desktop map[string]string
	// the command an agy row resumes with (AgyStart), when one is listed:
	// it changes when agy is wired to magpie's gateway or let go of
	agy      bool
	agyStart string
	// orca is the generation of Orca's names the listing was made with
	// (orcaNamesGen): a chat renamed in Orca changes none of its files
	orca uint64
	made int // listings assembled: ListUnless's number for the one kept
}

// listKeptFor is how long a kept listing stands at most. What a row shows
// beside its files' parses, the prices and the names (whether an agent to
// carry it to is installed, a Claude Code subagent's meta, a Kimi wire
// file) is looked at again within it, for the rows no changed file is of.
var listKeptFor = time.Minute

// keptListing is the kept listing at limit, brought up to date with the
// files that changed since (grow), when the prices and names it got are
// still the same. It is the kept slice itself: a caller copies it before
// writing rows of it (List puts the aliases in).
func keptListing(files []file, limit int, price func(string) *catalog.Price, titles func(string) string) ([]Session, bool) {
	k := &keptList
	if k.out == nil || k.gen != cacheGeneration || k.limit != limit || time.Since(k.at) >= listKeptFor ||
		k.agy && agyStart() != k.agyStart || k.orca != orcaNamesGen() {
		forgetKeptList()
		return nil, false
	}
	c, ok := changedFiles(k.files, files)
	if !ok || !answersStill(k.prices, &k.titles, k.desktop, price, titles) ||
		len(c.was)+len(c.now) > 0 && !k.grow(c, files, price, titles) {
		forgetKeptList()
		return nil, false
	}
	return k.out, true
}

// keepListing starts what keepList keeps: price and titles answer as they
// did, and note the answers.
func keepListing(files []file, limit int, price func(string) *catalog.Price, titles func(string) string) (func(string) *catalog.Price, func(string) string) {
	k := &keptList
	k.made++
	k.gen, k.limit, k.at, k.orca = cacheGeneration, limit, time.Now(), orcaNamesGen()
	k.keepFiles(files)
	k.prices, k.titles, k.desktop = map[string]*catalog.Price{}, titleAnswers{}, map[string]string{}
	k.agy, k.agyStart = false, ""
	return k.asking(price, titles)
}

func (k *listKept) keepFiles(files []file) {
	k.files = make([]keptFile, len(files))
	for i, f := range files {
		k.files[i] = keptFileOf(f)
	}
}

// asking are price and titles, noting what they answer.
func (k *listKept) asking(price func(string) *catalog.Price, titles func(string) string) (func(string) *catalog.Price, func(string) string) {
	return func(model string) *catalog.Price {
			p := price(model)
			k.prices[model] = p
			return p
		}, func(id string) string {
			t := titles(id)
			k.titles.note(id, t)
			return t
		}
}

// keepList keeps the listing keepListing was started for: out with its
// rows' places, the last of which is last, made with from.
func keepList(out []Session, places []listPlace, last listPlace, from listFrom) {
	k := &keptList
	k.names(out)
	k.titles.settle()
	k.out, k.places, k.from = out, places, from
	k.cut, k.last = len(out) == k.limit, last
}

// names notes the Claude Desktop names rows got, and what starts an agy one.
func (k *listKept) names(rows []Session) {
	var ids []string
	for i := range rows {
		if s := &rows[i]; s.Agent == "claude-desktop" && s.WSL == "" {
			ids = append(ids, s.ID)
		}
	}
	if len(ids) > 0 {
		names := DesktopTitles(ids)
		for _, id := range ids {
			k.desktop[id] = names[id]
		}
	}
	if !k.agy && slices.ContainsFunc(rows, func(s Session) bool { return s.Agent == "agy" && s.WSL == "" }) {
		k.agy, k.agyStart = true, agyStart()
	}
}

// agyStart is what resumeCommand starts an agy row with, "" for agy's own.
func agyStart() string {
	if AgyStart == nil {
		return ""
	}
	return AgyStart()
}

func forgetKeptList() {
	keptList.files, keptList.out, keptList.places, keptList.from = nil, nil, nil, listFrom{}
	keptList.prices, keptList.titles, keptList.desktop = nil, titleAnswers{}, nil
}
