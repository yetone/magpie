package usage

// Shared usage (#542): with WebDAV or S3 sync on, each computer puts the
// calls its Usage page lists on the server, a file a day, under an id of
// its own, and brings the others' down to usage-others beside usage.jsonl.
// The Usage page adds them to this computer's, each row saying which
// computer it was made on. What goes is what the ledger shows of a call —
// times, tokens, models, providers, status — and the git repository its
// session ran in (host/owner/repo, shared_repo.go), never a folder or a
// request's content. The labels the user put on sessions go in a file of
// their own beside the days (package labels, davsync's shareLabels).

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lastgood"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
)

// ThisComputer is the Filter.Computer of the calls made here.
const ThisComputer = "this"

// SharedDays is how many days of calls a computer keeps on the server.
const SharedDays = 90

// SharedDay is one computer's calls of one day, as it puts them on the server.
type SharedDay struct {
	Computer string       `json:"computer"`       // its id
	Name     string       `json:"name"`           // what it is called, its host name or hand-set name
	Host     string       `json:"host,omitempty"` // OS host name up to the first dot, when Name differs (#10790)
	Day      string       `json:"day"`            // 2006-01-02, the day where it is
	Calls    []SharedCall `json:"calls"`
	// Served are the rids of the calls its gateway served through a
	// plugin that lists its account's calls (auth.calls), the plugin's
	// own: a copy another computer read of the account's listing is
	// counted already, by this computer's own row (plugins#1835)
	Served []string `json:"served,omitempty"`
}

// SharedCall is a call as the ledger has it: Source "log" for one read from
// an agent's session file.
type SharedCall struct {
	Record
	Source string `json:"source,omitempty"`
	// Repo is the git repository the call's session ran in, as gitrepo.Key
	// writes it: host/owner/repo. "" for none, for one with no remote, for a
	// call of no session, and from a magpie before it.
	Repo string `json:"repo,omitempty"`
}

func dir() string { return filepath.Dir(provider.Path()) }

// OthersDir is where the other computers' days are kept: one folder each.
func OthersDir() string { return filepath.Join(dir(), "usage-others") }

// computerFile is usage-computer.json.
type computerFile struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// Computer is this computer's id and name, the id made the first time and
// kept in usage-computer.json, which no backup or sync carries.
func Computer() (id, name string) {
	p := filepath.Join(dir(), "usage-computer.json")
	var c computerFile
	if b, err := os.ReadFile(p); err == nil {
		json.Unmarshal(b, &c)
	}
	if !validID(c.ID) {
		b := make([]byte, 8)
		rand.Read(b)
		c.ID = hex.EncodeToString(b)
		os.MkdirAll(dir(), 0o755)
		// a file that doesn't parse held this computer's id, the one its
		// synced days are under: it is kept aside before a new id goes
		// over it, and not written over when it can't be
		if j, err := json.Marshal(c); err == nil && lastgood.KeepUnparsed(p, lastgood.Into[computerFile]) == nil {
			edit.WriteAtomic(p, j)
		}
	}
	name = c.Name
	if name == "" {
		name, _ = os.Hostname()
		name = strings.TrimSuffix(name, ".local")
	}
	if name == "" {
		name = c.ID
	}
	return c.ID, name
}

func validID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !('0' <= r && r <= '9' || 'a' <= r && r <= 'f') {
			return false
		}
	}
	return true
}

// HostName returns this computer's OS host name up to its first dot
// (matching gateway's X-Magpie-Via), or "" if unavailable. Swapped in tests.
var HostName = func() string {
	h, _ := os.Hostname()
	h, _, _ = strings.Cut(strings.TrimSpace(h), ".")
	return strings.TrimSpace(h)
}

// ValidComputer is whether id can be another computer's id: a folder name
// and a file name's first part, nothing else.
func ValidComputer(id string) bool { return validID(id) }

// sessionCalls are the calls the agents' own session files tell of.
func sessionCalls(since time.Time) []sessions.Call {
	if LogCalls != nil {
		return LogCalls(since)
	}
	return sessions.Calls(since)
}

// otherHost is the OS host name to tell beside name, "" when name is it.
func otherHost(name string) string {
	host := HostName()
	short, _, _ := strings.Cut(name, ".")
	if strings.EqualFold(host, name) || strings.EqualFold(host, short) {
		return ""
	}
	return host
}

// OwnDays are this computer's calls since the day of since, by day, as the
// Usage page lists them: a call another magpie passed on here is left to
// that computer, which counts it itself, and where the request archive
// keeps a call is this computer's own. unsure are the days with calls whose
// repository may be known later (FillRepos).
func OwnDays(since time.Time) (days map[string][]SharedCall, unsure map[string][]string) {
	logs := sessionCalls(since)
	rows, _, _, _ := ledgerWith(since, Filter{}, gatewayRecords(since.Add(-24*time.Hour)), logs)
	// a session file's call whose twin was written from CC Switch: the
	// other computers count the record (ccswitch.go)
	held := ccsHeldAs.Load()
	out := map[string][]SharedCall{}
	for i := len(rows) - 1; i >= 0; i-- { // oldest first
		r := rows[i]
		if r.Via != "" || held.holds(&r.Record) {
			continue
		}
		r.Archive, r.Computer, r.ClientIP, r.ClientFwd = "", "", "", "" // the address a call came from stays here
		if len(r.Error) > 300 {
			r.Error = r.Error[:300]
		}
		day := r.Time.Local().Format(time.DateOnly)
		out[day] = append(out[day], SharedCall{Record: r.Record, Source: r.Source})
	}
	return out, nameRepos(out, folders(out, since, logs))
}

// sharedFile is where another computer's day is kept here.
func sharedFile(computer, day string) string {
	return filepath.Join(OthersDir(), computer, day+".json")
}

// KeepShared keeps another computer's day here, over the one kept before,
// as it came: SettleShared, after the days a sync brought in, holds back
// the copies of a reported call counted elsewhere.
func KeepShared(d SharedDay) error {
	settleMu.Lock()
	defer settleMu.Unlock()
	if !validID(d.Computer) {
		return os.ErrInvalid
	}
	if _, err := time.Parse(time.DateOnly, d.Day); err != nil {
		return err
	}
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	f := sharedFile(d.Computer, d.Day)
	// the name before the day: a page is drawn again when a day changes
	if d.Name != "" && d.Day >= latestDay(d.Computer) && os.MkdirAll(filepath.Dir(f), 0o700) == nil {
		edit.WriteAtomic(nameFile(d.Computer), []byte(d.Name))
	}
	if err := writeKept(f, b); err != nil {
		return err
	}
	forgetPassed(f)
	syncedOver(d)
	return nil
}

// forgetPassed has the kept day at f read again by readPassed, the
// unchanged ones staying cached.
func forgetPassed(f string) {
	next := make(passedFrom)
	if prev := passedAs.Load(); prev != nil {
		next = maps.Clone(*prev)
		delete(next, f)
	}
	passedAs.Store(&next)
}

// nameFile keeps what another computer is called, as its latest day says.
func nameFile(computer string) string { return filepath.Join(OthersDir(), computer, "name") }

func latestDay(computer string) string {
	days, _ := os.ReadDir(filepath.Join(OthersDir(), computer))
	last := ""
	for _, d := range days {
		if day, ok := strings.CutSuffix(d.Name(), ".json"); ok && day > last {
			last = day
		}
	}
	return last
}

// sharedNames are the other computers kept here, by id, and what each is
// called: a synced one as its latest day says, one read through a Remote
// magpie alone as that is called here.
func sharedNames() map[string]string {
	out := map[string]string{}
	kept, remote := SharedKept(), keptIn(RemoteDir())
	if len(kept)+len(remote) == 0 {
		return out
	}
	self, _ := Computer()
	for _, k := range kept {
		c, _, _ := strings.Cut(k, "/")
		if c == self || out[c] != "" {
			continue
		}
		name, _ := os.ReadFile(nameFile(c))
		out[c] = strings.TrimSpace(string(name))
		if out[c] == "" {
			out[c] = c
		}
	}
	for _, k := range remote {
		c, _, _ := strings.Cut(k, "/")
		if c != self && out[c] == "" && validID(c) {
			out[c] = cmp.Or(readAbout(c).Name, c)
		}
	}
	return out
}

// SharedKept are the other computers' days a sync brought here, as
// "<id>/<day>".
func SharedKept() []string { return keptIn(OthersDir()) }

func keptIn(dir string) []string {
	var out []string
	cs, _ := os.ReadDir(dir)
	for _, c := range cs {
		if !c.IsDir() {
			continue
		}
		days, _ := os.ReadDir(filepath.Join(dir, c.Name()))
		for _, d := range days {
			if day, ok := strings.CutSuffix(d.Name(), ".json"); ok {
				out = append(out, c.Name()+"/"+day)
			}
		}
	}
	slices.Sort(out)
	return out
}

// DropShared lets another computer's day go, and its folder with its last.
func DropShared(computer, day string) {
	if !validID(computer) {
		return
	}
	settleMu.Lock()
	defer settleMu.Unlock()
	os.Remove(sharedFile(computer, day))
	if latestDay(computer) == "" {
		os.Remove(nameFile(computer))
		os.Remove(filepath.Join(OthersDir(), computer))
	}
}

// DropAllShared lets every other computer's usage go: sync, or its sharing
// of usage, was turned off.
func DropAllShared() {
	settleMu.Lock()
	defer settleMu.Unlock()
	os.RemoveAll(OthersDir())
}

// sharedSource is one kept day, for the request page to read when it changed.
type sharedSource struct {
	path, computer, day string
	size                int64
	mod                 time.Time
}

// sharedSources are the days kept from day since on (all for zero), and
// whether any is kept at all, of any day; this computer's id is never among
// them. A day both synced and read through a Remote magpie is there once,
// by the copy that counts (remote_kept.go).
func sharedSources(since time.Time) (out []sharedSource, some bool) {
	out, some = syncedSources(since)
	remote, kept := sourcesIn(RemoteDir(), since)
	if !kept {
		return out, some
	}
	over := map[string]bool{}
	for _, s := range remote {
		over[s.computer+"/"+s.day] = true
	}
	out = append(slices.DeleteFunc(out, func(s sharedSource) bool { return over[s.computer+"/"+s.day] }), remote...)
	slices.SortFunc(out, func(a, b sharedSource) int {
		return cmp.Or(cmp.Compare(a.computer, b.computer), cmp.Compare(a.day, b.day))
	})
	return out, true
}

// syncedSources are sharedSources' days that a sync brought: what is known
// of a call by its upstream key or repository, which no Remote magpie tells,
// is read from them alone.
func syncedSources(since time.Time) (out []sharedSource, some bool) {
	return sourcesIn(OthersDir(), since)
}

func sourcesIn(dir string, since time.Time) (out []sharedSource, some bool) {
	kept := keptIn(dir)
	if len(kept) == 0 {
		return nil, false
	}
	self, _ := Computer()
	from := ""
	// A day's calls began where it was a day, and since is the reader's
	// day, which can begin up to 26 hours from that computer's (UTC-12 and
	// UTC+14): two days before.
	if !since.IsZero() {
		from = since.AddDate(0, 0, -2).Format(time.DateOnly)
	}
	for _, k := range kept {
		c, day, _ := strings.Cut(k, "/")
		if c == self || !validID(c) {
			continue
		}
		some = true
		if day < from {
			continue
		}
		p := filepath.Join(dir, c, day+".json")
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		out = append(out, sharedSource{path: p, computer: c, day: day, size: fi.Size(), mod: fi.ModTime()})
	}
	return out, some
}

func readShared(p string) (SharedDay, bool) {
	var d SharedDay
	b, err := os.ReadFile(p)
	if err != nil || json.Unmarshal(b, &d) != nil {
		return d, false
	}
	return d, true
}

// sharedRecords are the other computers' calls since since, each with its
// computer.
func sharedRecords(since time.Time) (calls []SharedCall) {
	srcs, _ := sharedSources(since)
	for _, s := range srcs {
		d, ok := readShared(s.path)
		if !ok {
			continue
		}
		for _, c := range d.Calls {
			if !since.IsZero() && c.Time.Before(since) {
				continue
			}
			c.Computer = s.computer
			calls = append(calls, c)
		}
	}
	return calls
}
