package davsync

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gitrepo"
	"github.com/yetone/magpie/internal/gitrepo/repotest"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// repoDAV is a server two computers share their usage through; it counts
// what is asked of the usage days and refuses the writes past left.
type repoDAV struct {
	*usageDAV
	gets, puts, bytes int
	left              int // writes of days taken yet, -1 for all
}

func (d *repoDAV) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, usageExt) {
		d.mu.Lock()
		switch r.Method {
		case http.MethodGet:
			d.gets++
		case http.MethodPut:
			if d.left == 0 {
				d.mu.Unlock()
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			d.left--
			d.puts++
			d.bytes += int(r.ContentLength)
		}
		d.mu.Unlock()
	}
	d.usageDAV.ServeHTTP(w, r)
}

func newRepoDAV(t *testing.T) (*repoDAV, Config) {
	t.Helper()
	old := usageEvery
	usageEvery = 0
	t.Cleanup(func() { usageEvery = old })
	d := &repoDAV{usageDAV: &usageDAV{fakeDAV: &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}}, left: -1}
	srv := httptest.NewServer(d)
	t.Cleanup(srv.Close)
	return d, Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true, Agents: true, Usage: true}
}

// plain is a computer's day on the server, opened.
func (d *repoDAV) plain(t *testing.T, id, day string) string {
	t.Helper()
	f := id + "-" + day + usageExt
	d.mu.Lock()
	b := d.files["/dav/magpie/usage/"+f]
	d.mu.Unlock()
	p, err := openSealed(b, f, "correct horse")
	if err != nil {
		t.Fatalf("%s: %v", f, err)
	}
	return string(p)
}

// repos are the repositories of the calls in each of the computer's days on
// the server, "-" for a day where some have none.
func (d *repoDAV) repos(t *testing.T, id string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range d.usageFiles() {
		who, day, _ := usageName(f)
		if who != id {
			continue
		}
		var s usage.SharedDay
		if err := json.Unmarshal([]byte(d.plain(t, id, day)), &s); err != nil {
			t.Fatal(err)
		}
		for _, c := range s.Calls {
			if c.Repo == "" {
				out[day] = "-"
			} else if out[day] == "" {
				out[day] = c.Repo
			}
		}
	}
	return out
}

func round(t *testing.T) error {
	t.Helper()
	if err := Now(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v := Status(); v.UsageError != "" {
		return fmt.Errorf("%s", v.UsageError)
	}
	return nil
}

// ran writes a Claude Code session in cwd and its call through magpie.
func ran(t *testing.T, id, cwd string, at time.Time, in int) {
	t.Helper()
	dir, _ := json.Marshal(cwd)
	p := filepath.Join(sessions.ClaudeDir(), "projects", "p", id+".jsonl")
	repotest.Put(t, p, fmt.Sprintf(`{"type":"user","sessionId":%q,"cwd":%s,"timestamp":%q,"uuid":"u-%s","message":{"role":"user","content":"hello"}}`+"\n", id, dir, at.UTC().Format(time.RFC3339Nano), id))
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
	r := call(at, "deepseek-chat", in)
	r.Session = id
	usage.Append(r)
}

// older makes the computer's days on the server, and what it keeps of the
// others', as a magpie that names no repository left them.
func (d *repoDAV) older(t *testing.T, id string) {
	t.Helper()
	st := loadState()
	st.Usage.Repos = nil
	delete(st.Usage.Sent, namedOn)
	for _, f := range d.usageFiles() {
		who, day, _ := usageName(f)
		if who != id {
			continue
		}
		b := withoutRepos(t, []byte(d.plain(t, id, day)))
		if err := writeSealed(context.Background(), memFiles{d, t}, f, b, "correct horse"); err != nil {
			t.Fatal(err)
		}
		st.Usage.Sent[day] = sum(b)
	}
	saveState(st)
	kept, _ := filepath.Glob(filepath.Join(usage.OthersDir(), "*", "*.json"))
	for _, p := range kept {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, withoutRepos(t, b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// oldDay is a day as a magpie before the repositories reads and writes it.
type oldDay struct {
	Computer string `json:"computer"`
	Name     string `json:"name,omitempty"`
	Host     string `json:"host,omitempty"`
	Day      string `json:"day"`
	Calls    []struct {
		usage.Record
		Source string `json:"source,omitempty"`
	} `json:"calls"`
	Served []string `json:"served,omitempty"`
}

func withoutRepos(t *testing.T, b []byte) []byte {
	t.Helper()
	var d oldDay
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatalf("an older magpie can't read %.300s: %v", b, err)
	}
	out, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// memFiles writes to the server straight.
type memFiles struct {
	d *repoDAV
	t *testing.T
}

func (m memFiles) list(context.Context) (map[string]string, error) { return nil, nil }
func (m memFiles) read(context.Context, string) ([]byte, error)    { return nil, nil }
func (m memFiles) remove(context.Context, string) error            { return nil }
func (m memFiles) write(_ context.Context, f string, b []byte) error {
	m.d.mu.Lock()
	defer m.d.mu.Unlock()
	p := "/dav/magpie/usage/" + f
	m.d.files[p] = b
	m.d.etags[p] = `"` + sum(b)[:12] + `"`
	return nil
}

// The days shared before calls named a repository (cheez_ai on X) are named
// after the update, a few a round, the latest first; a round cut short goes
// on where it stopped; the day's other rows are as they were, though the
// session is gone since; the other computers get the repositories, by a
// magpie that had kept the day without them too; and an older magpie reads
// the days all the same.
func TestDaysSharedBeforeGetTheirRepositories(t *testing.T) {
	d, cfg := newRepoDAV(t)
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local)
	clock := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = clock })
	const app = "github.com/acme/app"

	a, b := newComputer(t), newComputer(t)
	a.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	repotest.Clone(t, filepath.Join(string(a), "app"), "https://tok:ghp_secret@github.com/acme/app.git")
	for i := range 25 {
		ran(t, fmt.Sprintf("days-%02d", i), filepath.Join(string(a), "app"), now.AddDate(0, 0, -i).Add(-time.Hour), 100+i)
	}
	if err := round(t); err != nil {
		t.Fatal(err)
	}
	aID, _ := usage.Computer()
	named := func(got map[string]string) (n int) {
		for _, r := range got {
			if r == app {
				n++
			}
		}
		return n
	}
	if got := d.repos(t, aID); len(got) != 25 || named(got) != 25 {
		t.Fatalf("a first share names them all: %v", got)
	}
	b.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if err := round(t); err != nil {
		t.Fatal(err)
	}

	// both as an older magpie left them, and a's oldest session is gone
	a.use(t)
	d.older(t, aID)
	if err := os.Remove(filepath.Join(sessions.ClaudeDir(), "projects", "p", "days-24.jsonl")); err != nil {
		t.Fatal(err)
	}
	if got := d.repos(t, aID); named(got) != 0 {
		t.Fatalf("an older magpie's days: %v", got)
	}
	b.use(t)
	d.older(t, "none")

	a.use(t)
	d.puts, d.gets, d.left = 0, 0, 2+4 // today's, yesterday's and four more
	if err := round(t); err == nil {
		t.Fatal("a day refused is not said")
	}
	if got := d.repos(t, aID); named(got) != 6 || got[now.AddDate(0, 0, -5).Format(time.DateOnly)] != app {
		t.Fatalf("cut short after six: %v", got)
	}
	d.left = -1
	for i, want := range []int{16, 24, 24} {
		d.puts, d.gets = 0, 0
		if err := round(t); err != nil {
			t.Fatal(err)
		}
		if got := d.repos(t, aID); named(got) != want {
			t.Fatalf("round %d: %d days named, want %d: %v", i, named(got), want, got)
		}
		if d.gets > repoDays || d.puts > repoDays {
			t.Fatalf("round %d read %d days and wrote %d", i, d.gets, d.puts)
		}
	}
	for range 7 { // the rest of the 90 days, nothing in them
		if err := round(t); err != nil {
			t.Fatal(err)
		}
	}
	d.puts, d.gets = 0, 0
	if err := round(t); err != nil {
		t.Fatal(err)
	}
	if d.puts != 0 || d.gets != 0 {
		t.Fatalf("done, and it read %d days and wrote %d", d.gets, d.puts)
	}
	gone := now.AddDate(0, 0, -24).Format(time.DateOnly)
	if got := d.repos(t, aID)[gone]; got != "-" {
		t.Fatalf("the day whose session is gone: %q", got)
	}
	if p := d.plain(t, aID, gone); !strings.Contains(p, `"in":124`) {
		t.Fatalf("the day lost its call: %s", p)
	}
	for _, day := range slices.Sorted(maps.Keys(d.repos(t, aID))) {
		p := d.plain(t, aID, day)
		withoutRepos(t, []byte(p))
		if strings.Contains(p, string(a)) || strings.Contains(p, "ghp_") {
			t.Fatalf("%s holds a folder or a token: %s", day, p)
		}
	}

	// b had kept days without them, a's writes aside: all are brought in
	b.use(t)
	for range 3 {
		if err := round(t); err != nil {
			t.Fatal(err)
		}
	}
	calls, with := 0, 0
	kept, _ := filepath.Glob(filepath.Join(usage.OthersDir(), aID, "*.json"))
	for _, p := range kept {
		var s usage.SharedDay
		raw, _ := os.ReadFile(p)
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatal(err)
		}
		for _, c := range s.Calls {
			if calls++; c.Repo == app {
				with++
			}
		}
	}
	if calls != 25 || with != 24 {
		t.Fatalf("b has %d calls of a's, %d with the repository", calls, with)
	}
}

// Files of another computer's that an older magpie here kept without the
// repositories in them come in again, though nothing changed on the server.
func TestOthersDaysKeptWithoutRepositoriesComeAgain(t *testing.T) {
	d, cfg := newRepoDAV(t)
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local)
	clock := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = clock })
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	repotest.Clone(t, filepath.Join(string(a), "app"), "https://github.com/acme/app")
	for i := range 14 {
		ran(t, fmt.Sprintf("again-%02d", i), filepath.Join(string(a), "app"), now.AddDate(0, 0, -i).Add(-time.Hour), 100+i)
	}
	if err := round(t); err != nil {
		t.Fatal(err)
	}
	aID, _ := usage.Computer()
	b.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if err := round(t); err != nil {
		t.Fatal(err)
	}
	d.older(t, "none") // a's files on the server stay as they are
	with := func() (n int) {
		kept, _ := filepath.Glob(filepath.Join(usage.OthersDir(), aID, "*.json"))
		for _, p := range kept {
			if raw, _ := os.ReadFile(p); strings.Contains(string(raw), `"repo":"github.com/acme/app"`) {
				n++
			}
		}
		return n
	}
	if n := with(); n != 0 {
		t.Fatalf("%d days still name it", n)
	}
	for i, want := range []int{10, 14, 14} {
		d.gets = 0
		if err := round(t); err != nil {
			t.Fatal(err)
		}
		if n := with(); n != want {
			t.Fatalf("round %d: %d days, want %d", i, n, want)
		}
		if i == 2 && d.gets != 0 {
			t.Fatalf("brought in again and again: %d", d.gets)
		}
	}
}

// A folder whose repository can't be known when its day is put — macOS
// would ask the user about it, or its drive fails — is known later, by the
// Usage page being open or the drive being back: the day is put again then,
// though the remake was over long before.
func TestARepositoryKnownLaterReachesItsDays(t *testing.T) {
	d, cfg := newRepoDAV(t)
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local)
	clock := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = clock })
	a := newComputer(t)
	a.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	drive := filepath.Join(string(a), "drive", "app")
	repotest.Unreadable(t, drive)
	ran(t, "late-1", drive, now.AddDate(0, 0, -40), 1)
	docs := filepath.Join(string(a), "Documents", "app")
	if runtime.GOOS == "darwin" {
		repotest.Clone(t, docs, "git@github.com:acme/docs.git")
		ran(t, "late-2", docs, now.AddDate(0, 0, -30), 2)
	}
	for range 3 {
		if err := round(t); err != nil {
			t.Fatal(err)
		}
	}
	id, _ := usage.Computer()
	day := func(n int) string { return now.AddDate(0, 0, -n).Format(time.DateOnly) }
	if got := d.repos(t, id); got[day(40)] != "-" || runtime.GOOS == "darwin" && got[day(30)] != "-" {
		t.Fatalf("known already: %v", got)
	}

	repotest.Clone(t, drive, "https://github.com/acme/app")
	gitrepo.Rest() // a minute passes
	if runtime.GOOS == "darwin" {
		// the page, opened
		if keys, _ := gitrepo.Keys(gitrepo.Ask{Dirs: []string{docs}, Wait: time.Minute, Open: true}); keys[docs] == "" {
			t.Fatal("the page doesn't know it either")
		}
	}
	d.puts = 0
	if err := round(t); err != nil {
		t.Fatal(err)
	}
	got := d.repos(t, id)
	want := 1
	if got[day(40)] != "github.com/acme/app" {
		t.Fatalf("the drive's day: %v", got)
	}
	if runtime.GOOS == "darwin" {
		if want = 2; got[day(30)] != "github.com/acme/docs" {
			t.Fatalf("the Documents day: %v", got)
		}
	}
	if d.puts != want {
		t.Fatalf("%d days written, want %d", d.puts, want)
	}
	if err := round(t); err != nil || d.puts != want {
		t.Fatalf("written again: %d, %v", d.puts, err)
	}
}

// Days shared while magpie wasn't allowed to read an agent's sessions name
// no repository, and do once it is: today's at the next sync, the ones
// before a few a round, only those with a call of the agent's written.
func TestAnAgentReadLaterReachesItsDays(t *testing.T) {
	d, cfg := newRepoDAV(t)
	now := time.Now().Add(-time.Second)
	a := newComputer(t)
	a.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(string(a), "code", "app")
	repotest.Clone(t, app, "https://github.com/acme/app")
	ran(t, "off-1", app, now.AddDate(0, 0, -25), 1)
	ran(t, "off-2", app, now, 2)
	// a day of another agent's calls, whose sessions aren't here
	r := call(now.AddDate(0, 0, -15), "deepseek-chat", 3)
	r.Agent, r.Session = "codex", "elsewhere"
	usage.Append(r)
	if err := sessions.SetReads(nil, map[string]bool{"claude": false}); err != nil {
		t.Fatal(err)
	}
	for range 11 {
		if err := round(t); err != nil {
			t.Fatal(err)
		}
	}
	id, _ := usage.Computer()
	day := func(n int) string { return now.AddDate(0, 0, -n).Format(time.DateOnly) }
	if got := d.repos(t, id); got[day(25)] != "-" || got[day(0)] != "-" {
		t.Fatalf("sessions magpie may not read were: %v", got)
	}

	if err := sessions.SetReads(nil, map[string]bool{"claude": true}); err != nil {
		t.Fatal(err)
	}
	d.puts = 0
	if err := round(t); err != nil {
		t.Fatal(err)
	}
	if got := d.repos(t, id); got[day(0)] != "github.com/acme/app" || d.puts != 1 {
		t.Fatalf("today's calls at the next sync: %v, %d days written", got, d.puts)
	}
	for range 11 {
		if err := round(t); err != nil {
			t.Fatal(err)
		}
	}
	if got := d.repos(t, id); got[day(25)] != "github.com/acme/app" || got[day(15)] != "-" || d.puts != 2 {
		t.Fatalf("the days before: %v, %d days written, want 2", got, d.puts)
	}
}

// olderShares is a share of an older magpie on the computer in use, over the
// same state: yesterday and today, put without the repositories when that
// isn't what was sent last. It says how many it wrote.
func (d *repoDAV) olderShares(t *testing.T) (wrote int) {
	t.Helper()
	id, _ := usage.Computer()
	st := loadState()
	st.Usage.Repos = nil // what it doesn't know isn't in the state it saves
	today := usage.Clock().Format(time.DateOnly)
	yesterday := usage.Clock().AddDate(0, 0, -1).Format(time.DateOnly)
	for _, f := range d.usageFiles() {
		who, day, _ := usageName(f)
		if who != id || day != today && day != yesterday {
			continue
		}
		b := withoutRepos(t, []byte(d.plain(t, id, day)))
		if st.Usage.Sent[day] == sum(b) {
			continue
		}
		if err := writeSealed(context.Background(), memFiles{d, t}, f, b, "correct horse"); err != nil {
			t.Fatal(err)
		}
		st.Usage.Sent[day] = sum(b)
		wrote++
	}
	saveState(st)
	return wrote
}

// An older magpie that shares from the same computer puts its days without
// the repositories. The two don't write over each other's files at every
// share, a day used since is named all the same, and once the older one is
// gone every day it wrote has its repository again by the next day.
func TestAnOlderMagpieSharingFromHereToo(t *testing.T) {
	d, cfg := newRepoDAV(t)
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local)
	clock := usage.Clock
	usage.Clock = func() time.Time { return now }
	t.Cleanup(func() { usage.Clock = clock })
	const app = "github.com/acme/app"
	a := newComputer(t)
	a.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(string(a), "app")
	repotest.Clone(t, dir, "https://github.com/acme/app")
	for _, i := range []int{0, 1, 20} {
		ran(t, fmt.Sprintf("both-%02d", i), dir, now.AddDate(0, 0, -i).Add(-time.Hour), 100+i)
	}
	id, _ := usage.Computer()
	day := func(back int) string { return now.AddDate(0, 0, -back).Format(time.DateOnly) }
	newer := func() int {
		t.Helper()
		d.puts = 0
		if err := round(t); err != nil {
			t.Fatal(err)
		}
		return d.puts
	}
	newer()
	if got := d.repos(t, id); got[day(0)] != app || got[day(1)] != app || got[day(20)] != app {
		t.Fatalf("the first share: %v", got)
	}

	// in turns, nothing used meanwhile
	if n := d.olderShares(t); n != 2 {
		t.Fatalf("the older one wrote %d days", n)
	}
	for i := range 4 {
		if n, o := newer(), d.olderShares(t); n != 0 || o != 0 {
			t.Fatalf("turn %d: the newer wrote %d days, the older %d", i, n, o)
		}
	}
	if got := d.repos(t, id); got[day(0)] != "-" || got[day(1)] != "-" || got[day(20)] != app {
		t.Fatalf("after the older one: %v", got)
	}
	// a call more: today is put anyway, with its repositories
	ran(t, "both-more", dir, now.Add(-time.Minute), 7)
	if n := newer(); n != 1 || d.repos(t, id)[day(0)] != app {
		t.Fatalf("a day used since: %d written, %v", n, d.repos(t, id))
	}

	// the next day it begins again, once
	d.olderShares(t)
	now = now.AddDate(0, 0, 1)
	if n := newer(); n != 2 {
		t.Fatalf("the next day: %d written", n)
	}
	if got := d.repos(t, id); got[day(1)] != app || got[day(2)] != app || got[day(21)] != app {
		t.Fatalf("the next day: %v", got)
	}
	if n := d.olderShares(t); n != 1 { // the 30th, yesterday now
		t.Fatalf("the older one wrote %d days", n)
	}
	for i := range 3 {
		if n, o := newer(), d.olderShares(t); n != 0 || o != 0 {
			t.Fatalf("turn %d of the next day: the newer wrote %d days, the older %d", i, n, o)
		}
	}

	// the older one is updated: a day later, yesterday's by then long past
	// the two days a share makes again
	now = now.AddDate(0, 0, 3)
	if n := newer(); n != 1 || d.repos(t, id)[day(4)] != app {
		t.Fatalf("the older one gone: %d written, %v", n, d.repos(t, id))
	}
	for range 10 {
		if n := newer(); n != 0 {
			t.Fatalf("written again: %d", n)
		}
	}
	if st := loadState(); st.Usage.Repos == nil || st.Usage.Repos.From > day(80) {
		t.Fatalf("the rest isn't gone through: %+v", st.Usage.Repos)
	}
}
