package davsync

// Shared usage (#542): with Config.Usage on, each computer puts its calls on
// the server beside the backup, at magpie/usage/<id>-<day>.magpie-usage, one
// file a day, sealed with the passphrase, and brings the other computers'
// down for the Usage page. Beside its days, a computer puts what it read
// of its accounts' windows over time (#651), at magpie/usage/<id>.magpie-quotas,
// sealed alike, and merges the others' into its own (provider.MergeQuotaHistory)
// for the quota cards' curves. The labels the user put on sessions (package
// labels) go the same way, at magpie/usage/<id>.magpie-labels, and the
// titles of its sessions where the user picked that (titles_share.go). A computer
// writes and deletes its own files
// alone, so none is ever written over by another; nothing of them is in the
// backup, nor in what is hashed to tell whether it changed. A magpie
// before them never looks in the folder.

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	pathpkg "path"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// usageFolder is the folder the days go in, in magpie's.
const (
	usageFolder = "usage"
	usageExt    = ".magpie-usage"
	quotasExt   = ".magpie-quotas"
	labelsExt   = ".magpie-labels"
)

// usageEvery is how often a sync shares usage; a sync asked for (SyncNow)
// shares it whatever the time.
var usageEvery = 15 * time.Minute

// usageState is what was shared and brought in, kept with the sync's state.
type usageState struct {
	At time.Time `json:"at,omitzero"`
	// Sent are this computer's days put on the server, each hashed as sent,
	// and namedOn and madeOn
	Sent map[string]string `json:"sent,omitempty"`
	// Got are the other computers' files brought in, each at the version listed
	Got map[string]string `json:"got,omitempty"`
	// Whole is the window of days having been put once; after it, only the
	// days since the last share (madeOn) and yesterday are made again
	Whole bool   `json:"whole,omitempty"`
	Error string `json:"error,omitempty"`
	// QuotasSent is this computer's quota history as last put, hashed;
	// Quotas the others' brought in, each at the version listed
	QuotasSent string            `json:"quotasSent,omitempty"`
	Quotas     map[string]string `json:"quotas,omitempty"`
	// LabelsSent and Labels are the same of the session labels
	LabelsSent string            `json:"labelsSent,omitempty"`
	Labels     map[string]string `json:"labels,omitempty"`
	// TitlesSent and Titles are the same of the session titles
	TitlesSent string            `json:"titlesSent,omitempty"`
	Titles     map[string]string `json:"titles,omitempty"`
	// Served are the rids each day put said its gateway served through a
	// plugin that lists its account's calls (usage.ServedDays), hashed: a
	// day's that changed is made again, before yesterday too
	Served map[string]string `json:"served,omitempty"`
	// Repos is how far the days put before their calls named a repository
	// are (shareRepos); nil until a magpie that names them has shared once
	Repos *repoState `json:"repos,omitempty"`
	// Days is the Config.UsageDays the last round ran with: once it is
	// another, the next round doesn't wait for usageEvery
	Days int `json:"days,omitempty"`
	// Back is the day back to which this computer's days before the window
	// are on the server (putOlder); "" while none are asked for, or not all
	// are there yet
	Back string `json:"back,omitempty"`
}

// namedOn is where Sent has the day the naming of the repositories was last
// begun, among the days it holds: an older magpie sharing from this computer
// too writes off what it doesn't know, Repos with it, and leaves this.
const namedOn = "repos"

// madeOn is where Sent has the day this computer's days were last made up
// to: the next share goes on from it, that day put while it still went on.
// It is among the days for the same reason as namedOn.
const madeOn = "made"

// repoState is what is left of naming the repositories in days shared
// already. An older magpie's sync writes it off: it is begun again then, at
// most once a day (namedOn), and finds most days done.
type repoState struct {
	// From is the oldest day whose calls name theirs; those before it are
	// put again, a few a round
	From string `json:"from"`
	// Unsure are, by day, folders whose repository wasn't known when the
	// day was put and may be yet (one that macOS asks the user about, a
	// drive not plugged in): the day is put again when it is. They stay on
	// this computer
	Unsure map[string][]string `json:"unsure,omitempty"`
	// Unread are the agents whose sessions magpie was not allowed to read
	// when the days were put (sessions.Unread), so whose calls name none:
	// once it is, the days are gone through again
	Unread []string `json:"unread,omitempty"`
	// Again are the other computers' files an older magpie kept here
	// without the repositories in them, to be brought in once more
	Again []string `json:"again,omitempty"`
}

// repoDays is how many days a round names the repositories of, and how many
// of the others' files it brings in again: an update doesn't make one long
// round of 90 days on every computer.
const repoDays = 10

// files are a remote's usage files: listed with a version each, read,
// written and deleted by name.
type files interface {
	list(ctx context.Context) (map[string]string, error)
	read(ctx context.Context, name string) ([]byte, error)
	write(ctx context.Context, name string, data []byte) error
	remove(ctx context.Context, name string) error
}

// sub is which of magpie's folders on the server a remote's files are in:
// the usage's unless said (in), "artifacts/a" and the like for the Artifacts pages.
type sub string

func (s sub) dir() string {
	if s == "" {
		return usageFolder
	}
	return string(s)
}

// has is whether name is a file magpie puts there: a WebDAV server or a
// repository can hold others.
func (s sub) has(name string) bool {
	if s != "" {
		return pageFile(name)
	}
	return strings.HasSuffix(name, usageExt) || strings.HasSuffix(name, quotasExt) || strings.HasSuffix(name, labelsExt) || strings.HasSuffix(name, titlesExt) || strings.HasSuffix(name, agentsExt) || pluginFile(name)
}

// foldered is a remote whose files can be those of another folder.
type foldered interface{ in(sub) files }

func (d *dav) in(s sub) files    { c := *d; c.sub = s; return &c }
func (s *s3) in(f sub) files     { c := *s; c.sub = f; return &c }
func (a *azure) in(s sub) files  { c := *a; c.sub = s; return &c }
func (g *github) in(s sub) files { c := *g; c.sub = s; return &c }
func (g *gdrive) in(s sub) files { c := *g; c.sub, c.usage = s, nil; return &c }

// shareUsage puts this computer's days on the server and brings the others'
// in. Its failure is kept apart from the sync's: the setup synced all the same.
func shareUsage(ctx context.Context, c Config, st *state, force bool) {
	if !c.Usage { // turned off: the others' usage is shown no more
		st.Usage = nil
		usage.DropAllShared()
		return
	}
	u := st.Usage
	if u == nil {
		u = &usageState{}
		st.Usage = u
	}
	if !force && u.Days == c.UsageDays && time.Since(u.At) < usageEvery {
		return
	}
	r, err := newRemote(c)
	if err != nil {
		return
	}
	fs, ok := r.(files)
	if !ok {
		return
	}
	u.Error = ""
	if err := shareWith(ctx, c, u, fs); err != nil {
		u.Error = err.Error()
		// the days before the window alone went wrong: they are gone on
		// with at the next share, not the whole history read again at
		// every sync until they do
		if _, only := err.(olderFault); !only {
			return
		}
	}
	u.At, u.Days = time.Now(), c.UsageDays
}

// goesOn is the day from which a share makes this computer's days again: the
// whole window the first time, then the day of the last share, which can be
// days ago (the computer was off, the server out of reach), and yesterday at
// the latest. noted is whether that day was kept: an older magpie kept none
// and went back to yesterday only, so what it left out is looked for once.
func (u *usageState) goesOn(today, first time.Time) (since time.Time, noted bool) {
	if !u.Whole {
		return first, true
	}
	since = today.AddDate(0, 0, -1)
	last, err := time.ParseInLocation(time.DateOnly, u.Sent[madeOn], time.Local)
	if noted = err == nil; !noted {
		at := u.At.Local()
		last = time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.Local)
	}
	if last.Before(since) {
		since = last
	}
	return since, noted
}

func shareWith(ctx context.Context, c Config, u *usageState, fs files) error {
	id, name := usage.Computer()
	host := usage.HostName()
	nameShort, _, _ := strings.Cut(name, ".")
	if host != "" && (strings.EqualFold(host, name) || strings.EqualFold(host, nameShort)) {
		host = ""
	}
	now := usage.Clock()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	first := today.AddDate(0, 0, 1-usage.SharedDays)
	from := first.Format(time.DateOnly)
	keep := c.keepUsageFrom(today)
	since, noted := u.goesOn(today, first)
	if since.Before(first) {
		// longer ago than the window: the days that left it unput are
		// putOlder's, and the one put in part is put again
		if day := since.Format(time.DateOnly); u.Sent[day] != "" {
			u.Sent[day] = inPart
		}
		u.Back, since = "", first
	}
	if u.Sent == nil {
		u.Sent = map[string]string{}
	}
	if u.Got == nil {
		u.Got = map[string]string{}
	}
	if u.Served == nil {
		u.Served = map[string]string{}
	}
	// the calls the plugins listed as their own (plugins#1835) go with
	// their day, so the other computers reading the same account count
	// them by this one's gateway rows; such a day put before is made again
	served := usage.ServedDays(first)
	for day, rids := range served {
		if at, err := time.ParseInLocation(time.DateOnly, day, time.Local); err == nil && at.Before(since) && u.Served[day] != sum([]byte(strings.Join(rids, "\n"))) {
			since = at
		}
	}
	whole, unread := u.Whole, sessions.Unread()
	// an older magpie that shares from this computer too puts its days
	// without the repositories. They are named again the next day, not at
	// every share: the two would write over each other's files for good
	day0 := today.Format(time.DateOnly)
	waits := whole && u.Repos == nil && u.Sent[namedOn] == day0
	made := since
	if !noted {
		made = first
	}
	days, unsure := usage.OwnDays(made)
	for day := range days { // put already, and nothing to make again
		if day < since.Format(time.DateOnly) && u.Sent[day] != "" {
			delete(days, day)
		}
	}
	for day := range served {
		if _, ok := days[day]; !ok && day >= since.Format(time.DateOnly) {
			days[day] = []usage.SharedCall{}
		}
	}
	for day, calls := range days {
		if day < from {
			continue
		}
		d := usage.SharedDay{Computer: id, Name: name, Host: host, Day: day, Calls: calls, Served: served[day]}
		plain, err := json.Marshal(d)
		if err != nil {
			return err
		}
		h := sum(plain)
		if u.Sent[day] == h {
			continue
		}
		if waits {
			d.Calls = slices.Clone(calls)
			for i := range d.Calls {
				d.Calls[i].Repo = ""
			}
			unnamed, err := json.Marshal(d)
			if err != nil {
				return err
			}
			if u.Sent[day] == sum(unnamed) {
				continue
			}
		}
		if err := writeSealed(ctx, fs, id+"-"+day+usageExt, plain, c.Passphrase); err != nil {
			return err
		}
		u.Sent[day] = h
	}
	for day := range days {
		if rids := served[day]; len(rids) > 0 {
			u.Served[day] = sum([]byte(strings.Join(rids, "\n")))
		}
	}
	u.Whole, u.Sent[madeOn] = true, day0
	if !waits {
		if u.Repos == nil {
			u.Sent[namedOn] = day0
		}
		u.shared(days, unsure, unread, since, whole)
	}

	listed, err := fs.list(ctx)
	if err != nil {
		return err
	}
	if r := u.Repos; r != nil {
		for range min(repoDays, len(r.Again)) {
			delete(u.Got, r.Again[0])
			r.Again = r.Again[1:]
		}
	}
	there, here := map[string]bool{}, map[string]bool{}
	for _, k := range usage.SharedKept() {
		here[k] = true
	}
	var past, older []string   // this computer's no longer kept, the others' before the window
	own := map[string]string{} // this computer's days before the window
	for f, ver := range listed {
		who, day, ok := usageName(f)
		if !ok {
			continue
		}
		if who == id {
			switch {
			case day < keep: // its owner takes it away
				past = append(past, f)
			case day < from:
				own[day] = f
			}
			continue
		}
		there[who+"/"+day] = true
		if day < from {
			older = append(older, f)
			continue
		}
		if ver != "" && u.Got[f] == ver && here[who+"/"+day] {
			continue
		}
		d, err := readDay(ctx, fs, f, c.Passphrase)
		if err != nil {
			return err
		}
		if d.Computer != who || d.Day != day { // named for another: left alone
			continue
		}
		if err := usage.KeepShared(d); err != nil {
			return err
		}
		u.Got[f] = ver
	}
	removePast(ctx, fs, past)
	late := takeOlder(ctx, c, u, fs, listed, older, here)
	for day := range u.Sent {
		if day < keep {
			delete(u.Sent, day)
		}
	}
	for day := range u.Served {
		if day < from {
			delete(u.Served, day)
		}
	}
	// what the server no longer has goes here too, in the window only. A
	// day past it was taken away by its owner for the window's end, not
	// for being wrong, and it stays here: the Usage page's All would
	// otherwise lose the other computers' oldest day every day (maoye_eth
	// on X). Two days of room, as the owner's today can be a day either
	// side of this one's.
	mirrored := first.AddDate(0, 0, 2).Format(time.DateOnly)
	for _, k := range usage.SharedKept() {
		if who, day, _ := strings.Cut(k, "/"); !there[k] && day >= mirrored {
			usage.DropShared(who, day)
		}
	}
	for f := range u.Got {
		if who, day, ok := usageName(f); !ok || !there[who+"/"+day] {
			delete(u.Got, f)
		}
	}
	// a reported call read on several computers counts once (plugins#1835)
	usage.SettleShared()
	if err := shareQuotas(ctx, c, u, fs, listed, id); err != nil {
		return err
	}
	// labels that can't be read here, or another computer's, keep back
	// nothing but the labels
	partly := shareLabels(ctx, c, u, fs, listed, id)
	// nor do titles that can't be masked
	partly = errors.Join(partly, shareTitles(ctx, c, u, fs, listed, id, days, first, since))
	if !waits {
		if err := shareRepos(ctx, c, u, fs, listed, id, from); err != nil {
			return err
		}
	}
	late = errors.Join(late, putOlder(ctx, c, u, fs, usage.SharedDay{Computer: id, Name: name, Host: host}, keep, from, own))
	if partly == nil && late != nil {
		return olderFault{late}
	}
	return errors.Join(partly, late)
}

// shared notes that days, all from since on, were put with their
// repositories but those of unread's sessions, whole being that the window
// had been put before.
func (u *usageState) shared(days map[string][]usage.SharedCall, unsure map[string][]string, unread []string, since time.Time, whole bool) {
	from := since.Format(time.DateOnly)
	if u.Repos == nil {
		u.Repos = &repoState{From: from}
		if whole {
			for f := range u.Got {
				u.Repos.Again = append(u.Repos.Again, f)
			}
			slices.Sort(u.Repos.Again)
			// the latest are looked at first
			slices.SortStableFunc(u.Repos.Again, func(a, b string) int { return strings.Compare(dayOf(b), dayOf(a)) })
		}
	}
	r := u.Repos
	still := slices.DeleteFunc(slices.Clone(r.Unread), sessions.Reads)
	if len(still) < len(r.Unread) {
		r.From = from // allowed since
	}
	r.From = min(r.From, from)
	for _, a := range unread {
		if !slices.Contains(still, a) {
			still = append(still, a)
		}
	}
	r.Unread = still
	if r.Unsure == nil {
		r.Unsure = map[string][]string{}
	}
	for day := range days {
		delete(r.Unsure, day)
		if len(unsure[day]) > 0 {
			r.Unsure[day] = unsure[day]
		}
	}
}

func dayOf(f string) string {
	_, day, _ := usageName(f)
	return day
}

// shareRepos names the repositories in days put without them, a few each
// round: those with a folder whose repository is known since, then the days
// before the oldest done, back to from. A day's file is read back, the
// repositories written into it, and put again when that changed it; nothing
// else in it is made again, as the sessions of a day long gone can be gone
// too. It comes last in a round, so a failure holds nothing else back, and
// the next round goes on from the day it stopped at.
func shareRepos(ctx context.Context, c Config, u *usageState, fs files, listed map[string]string, id, from string) error {
	r := u.Repos
	for day := range r.Unsure {
		if day < from {
			delete(r.Unsure, day)
		}
	}
	todo := usage.ReposKnown(r.Unsure)
	slices.Reverse(todo) // the latest first
	todo = todo[:min(repoDays, len(todo))]
	at, err := time.Parse(time.DateOnly, r.From)
	if err != nil {
		return err
	}
	for day := ""; len(todo) < repoDays && at.Format(time.DateOnly) > from; {
		at = at.AddDate(0, 0, -1)
		if day = at.Format(time.DateOnly); !slices.Contains(todo, day) {
			todo = append(todo, day)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	read, days := map[string]usage.SharedDay{}, map[string][]usage.SharedCall{}
	oldest := todo[0]
	for _, day := range todo {
		f := id + "-" + day + usageExt
		if _, there := listed[f]; !there {
			continue // nothing was used that day
		}
		oldest = min(oldest, day)
		sealed, err := fs.read(ctx, f)
		if err != nil {
			return err
		}
		plain, err := openSealed(sealed, f, c.Passphrase)
		var d usage.SharedDay
		if err != nil || json.Unmarshal(plain, &d) != nil || d.Computer != id || d.Day != day {
			continue // not as this magpie wrote it: left alone
		}
		read[day], days[day] = d, d.Calls
	}
	since, err := time.ParseInLocation(time.DateOnly, oldest, time.Local)
	if err != nil {
		return err
	}
	unsure := usage.FillRepos(days, since)
	for _, day := range todo {
		if d, ok := read[day]; ok {
			plain, err := json.Marshal(d)
			if err != nil {
				return err
			}
			if h := sum(plain); u.Sent[day] != h {
				if err := writeSealed(ctx, fs, id+"-"+day+usageExt, plain, c.Passphrase); err != nil {
					return err
				}
				u.Sent[day] = h
			}
		}
		delete(r.Unsure, day)
		if len(unsure[day]) > 0 {
			r.Unsure[day] = unsure[day]
		}
		r.From = min(r.From, day)
	}
	return nil
}

// shareQuotas merges the other computers' quota histories into this one's,
// then puts this one's up when it changed. The merge keeps each point once
// (by account, window and when it was read), so what came from another and
// goes up again with this one's is nothing twice.
func shareQuotas(ctx context.Context, c Config, u *usageState, fs files, listed map[string]string, id string) error {
	return shareMerged(ctx, c, fs, listed, id, quotasExt, &u.Quotas, &u.QuotasSent,
		func(b []byte) error { return provider.MergeQuotaHistory(b, time.Now()) },
		func() ([]byte, error) { return provider.QuotaHistoryData(), nil })
}

// shareLabels does the same with the labels on sessions: of two changes to
// one label of a session the later stands (labels.Merge).
func shareLabels(ctx context.Context, c Config, u *usageState, fs files, listed map[string]string, id string) error {
	return shareMerged(ctx, c, fs, listed, id, labelsExt, &u.Labels, &u.LabelsSent, labels.Merge, labels.Data)
}

// shareMerged brings in the other computers' files ending in ext that
// changed since they were brought in, each merged into this computer's own,
// then puts this one's up when that changed. brought is each file's version
// as brought in, sent the hash of this one's as last put.
func shareMerged(ctx context.Context, c Config, fs files, listed map[string]string, id, ext string, brought *map[string]string, sent *string, merge func([]byte) error, data func() ([]byte, error)) error {
	if *brought == nil {
		*brought = map[string]string{}
	}
	got := *brought
	for f, ver := range listed {
		who, ok := strings.CutSuffix(f, ext)
		if !ok || who == id || !usage.ValidComputer(who) {
			continue
		}
		if ver != "" && got[f] == ver {
			continue
		}
		plain, err := readSealed(ctx, fs, f, c.Passphrase)
		if err != nil {
			return err
		}
		if err := merge(plain); err != nil {
			return fmt.Errorf("reading %s: %w", f, err)
		}
		got[f] = ver
	}
	for f := range got {
		if _, ok := listed[f]; !ok {
			delete(got, f)
		}
	}
	plain, err := data()
	if err != nil || len(plain) == 0 {
		return err
	}
	h := sum(plain)
	if *sent == h {
		return nil
	}
	if err := writeSealed(ctx, fs, id+ext, plain, c.Passphrase); err != nil {
		return err
	}
	*sent = h
	return nil
}

// usageName is a usage file's computer and day.
func usageName(f string) (who, day string, ok bool) {
	base, ok := strings.CutSuffix(f, usageExt)
	if !ok || len(base) < 12 {
		return "", "", false
	}
	who, day = base[:len(base)-11], base[len(base)-10:]
	if base[len(base)-11] != '-' || !usage.ValidComputer(who) {
		return "", "", false
	}
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return "", "", false
	}
	return who, day, true
}

func readDay(ctx context.Context, fs files, f, pass string) (usage.SharedDay, error) {
	var d usage.SharedDay
	plain, err := readSealed(ctx, fs, f, pass)
	if err != nil {
		return d, err
	}
	return d, json.Unmarshal(plain, &d)
}

// readSealed is a usage folder's file read, opened and unzipped.
func readSealed(ctx context.Context, fs files, f, pass string) ([]byte, error) {
	sealed, err := fs.read(ctx, f)
	if err != nil {
		return nil, err
	}
	return openSealed(sealed, f, pass)
}

// writeSealed puts plain as a usage folder's file, zipped and sealed.
func writeSealed(ctx context.Context, fs files, f string, plain []byte, pass string) error {
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	w.Write(plain)
	w.Close()
	sealed, err := backup.SealData(z.Bytes(), pass)
	if err != nil {
		return err
	}
	return fs.write(ctx, f, sealed)
}

func openSealed(sealed []byte, f, pass string) ([]byte, error) {
	b, err := unseal(sealed, pass)
	if errors.Is(err, backup.ErrPassphrase) {
		return nil, fmt.Errorf("the passphrase doesn't open %s: another computer shares its usage sealed with another one", f)
	}
	return b, err
}

func unseal(sealed []byte, pass string) ([]byte, error) {
	z, err := backup.OpenData(sealed, pass)
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(z))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(zr, 256<<20))
}

// WebDAV

func (d *dav) usageURL(name string) string { return d.url(folder, d.sub.dir(), name) }

// davPages is how many pages a listing is followed over.
const davPages = 100

func (d *dav) list(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	asked := map[string]bool{}
	for at := d.usageURL(""); at != ""; {
		if asked[at] || len(asked) == davPages {
			return nil, fmt.Errorf("listing %s/%s on the WebDAV server: its pages don't end", folder, d.sub.dir())
		}
		asked[at] = true
		next, err := d.listPage(ctx, at, len(asked) == 1, out)
		if err != nil {
			return nil, err
		}
		at = next
	}
	return out, nil
}

// listPage adds the files the listing at names to out. A server may list a
// large folder in pages, each naming the next in a Link header (Jianguoyun
// does, past 750 files): next is that one's address, "" at the last.
func (d *dav) listPage(ctx context.Context, at string, first bool, out map[string]string) (next string, err error) {
	res, err := d.do(ctx, "PROPFIND", at, nil, map[string]string{"Depth": "1"})
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if first && (res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusConflict || res.StatusCode == http.StatusGone) {
		return "", nil
	}
	if res.StatusCode != http.StatusMultiStatus {
		return "", fmt.Errorf("listing %s/%s on the WebDAV server: HTTP %d", folder, d.sub.dir(), res.StatusCode)
	}
	if next, err = nextPage(at, res.Header.Values("Link")); err != nil {
		return "", fmt.Errorf("listing %s/%s on the WebDAV server: %w", folder, d.sub.dir(), err)
	}
	var ms struct {
		Responses []struct {
			Href      string    `xml:"href"`
			ETag      string    `xml:"propstat>prop>getetag"`
			Modified  string    `xml:"propstat>prop>getlastmodified"`
			Length    string    `xml:"propstat>prop>getcontentlength"`
			Collected *struct{} `xml:"propstat>prop>resourcetype>collection"`
		} `xml:"response"`
	}
	if err := xml.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&ms); err != nil {
		return "", fmt.Errorf("listing %s/%s on the WebDAV server: %w", folder, d.sub.dir(), err)
	}
	for _, r := range ms.Responses {
		h := r.Href
		if u, err := url.Parse(h); err == nil {
			h = u.Path
		}
		name := pathpkg.Base(strings.TrimRight(h, "/"))
		if r.Collected != nil || !d.sub.has(name) {
			continue
		}
		v := r.ETag
		if v == "" { // a server without ETags: its time and size tell
			v = r.Modified + "/" + r.Length
		}
		out[name] = v
	}
	return next, nil
}

// nextPage is the address a Link header names as the page after at's. The
// password goes with every request, so a page on another server is refused.
func nextPage(at string, links []string) (string, error) {
	for _, l := range strings.Split(strings.Join(links, ","), ",") {
		ref, rel, _ := strings.Cut(l, ">")
		ref, ok := strings.CutPrefix(strings.TrimSpace(ref), "<")
		if !ok || !nextRel.MatchString(rel) {
			continue
		}
		from, err := url.Parse(at)
		if err != nil {
			return "", err
		}
		to, err := from.Parse(ref)
		if err != nil {
			return "", err
		}
		if to.Scheme != from.Scheme || !strings.EqualFold(to.Host, from.Host) {
			return "", fmt.Errorf("its next page is on another server, %s", to.Host)
		}
		return to.String(), nil
	}
	return "", nil
}

var nextRel = lazyre.New(`(?i);\s*rel\s*=\s*"?next"?\s*(;|$)`)

func (d *dav) read(ctx context.Context, name string) ([]byte, error) {
	res, err := d.do(ctx, http.MethodGet, d.usageURL(name), nil, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("reading %s from the WebDAV server: HTTP %d", name, res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, 64<<20))
}

func (d *dav) write(ctx context.Context, name string, data []byte) error {
	for try, writes := 0, 0; ; try++ {
		res, err := d.send(ctx, http.MethodPut, d.usageURL(name), data, map[string]string{"Content-Type": "application/octet-stream"})
		if err != nil {
			return err
		}
		res.Body.Close()
		switch {
		case res.StatusCode >= 200 && res.StatusCode < 300:
			writes++
			if _, err := d.check(ctx, d.usageURL(name), name, len(data)); err != nil {
				if writes < 3 {
					continue
				}
				return err
			}
			return nil
		case try == 0 && (res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusConflict || res.StatusCode == http.StatusForbidden):
			// the folder isn't there yet: magpie's, then the one in it
			if err := d.mkcol(ctx); err != nil {
				return err
			}
			at := folder
			for _, part := range strings.Split(d.sub.dir(), "/") {
				at += "/" + part
				mk, err := d.do(ctx, "MKCOL", d.url(at)+"/", nil, nil)
				if err != nil {
					return err
				}
				mk.Body.Close()
			}
			continue
		}
		return fmt.Errorf("writing %s to the WebDAV server: HTTP %d", name, res.StatusCode)
	}
}

func (d *dav) remove(ctx context.Context, name string) error {
	res, err := d.do(ctx, http.MethodDelete, d.usageURL(name), nil, nil)
	if err != nil {
		return err
	}
	res.Body.Close()
	return nil
}

// S3

func (s *s3) usageKey(name string) string {
	return strings.TrimSuffix(s.key, file) + s.sub.dir() + "/" + name
}

func (s *s3) list(ctx context.Context) (map[string]string, error) {
	prefix := s.usageKey("")
	out := map[string]string{}
	token := ""
	seen := map[string]bool{}
	for range 100 {
		q := url.Values{"list-type": {"2"}, "prefix": {prefix}}
		if token != "" {
			q.Set("continuation-token", token)
		}
		u := s.bucketURL()
		u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
		res, err := s.sendTo(ctx, http.MethodGet, u, nil, nil)
		if err != nil {
			return nil, err
		}
		if res.StatusCode != http.StatusOK {
			e := readError(res)
			res.Body.Close()
			return nil, s.explain("read", e)
		}
		var l struct {
			Contents []struct {
				Key  string `xml:"Key"`
				ETag string `xml:"ETag"`
			} `xml:"Contents"`
			Truncated bool   `xml:"IsTruncated"`
			Next      string `xml:"NextContinuationToken"`
		}
		err = xml.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&l)
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		for _, c := range l.Contents {
			if name, ok := strings.CutPrefix(c.Key, prefix); ok && !strings.Contains(name, "/") {
				out[name] = c.ETag
			}
		}
		if !l.Truncated {
			return out, nil
		}
		if l.Next == "" || seen[l.Next] {
			return nil, fmt.Errorf("listing shared usage on S3: incomplete listing (missing or repeated continuation token)")
		}
		seen[l.Next] = true
		token = l.Next
	}
	// shareWith removes cached days absent from the listing, so a partial
	// result must never be presented as the complete set of remote files.
	return nil, fmt.Errorf("listing shared usage on S3: incomplete listing after 100 pages")
}

func (s *s3) read(ctx context.Context, name string) ([]byte, error) {
	res, err := s.sendTo(ctx, http.MethodGet, s.urlOf(s.usageKey(name)), nil, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, s.explain("read", readError(res))
	}
	return io.ReadAll(io.LimitReader(res.Body, 64<<20))
}

func (s *s3) write(ctx context.Context, name string, data []byte) error {
	res, err := s.sendTo(ctx, http.MethodPut, s.urlOf(s.usageKey(name)), data, map[string]string{"Content-Type": "application/octet-stream"})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return nil
	}
	return s.explain("write", readError(res))
}

func (s *s3) remove(ctx context.Context, name string) error {
	res, err := s.sendTo(ctx, http.MethodDelete, s.urlOf(s.usageKey(name)), nil, nil)
	if err != nil {
		return err
	}
	res.Body.Close()
	return nil
}
