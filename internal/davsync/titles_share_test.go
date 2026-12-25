package davsync

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// keepsTitles is a server that answers a title file's DELETE as if it had
// done it, and keeps the file while keep is set.
type keepsTitles struct {
	*usageDAV
	keep bool
}

func (d *keepsTitles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if d.keep && r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, titlesExt) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	d.usageDAV.ServeHTTP(w, r)
}

type titlesTrial struct {
	fake *keepsTitles
	cfg  Config
	own  map[string]string
}

func newTitlesTrial(t *testing.T) *titlesTrial {
	t.Helper()
	oldEvery, oldClock, oldTitles := usageEvery, usage.Clock, ownTitles
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local)
	usageEvery, usage.Clock = 0, func() time.Time { return now }
	t.Cleanup(func() { usageEvery, usage.Clock, ownTitles = oldEvery, oldClock, oldTitles })
	x := &titlesTrial{fake: &keepsTitles{usageDAV: &usageDAV{fakeDAV: &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}}}, own: map[string]string{}}
	ownTitles = func(keys []string) map[string]string {
		out := map[string]string{}
		for _, k := range keys {
			if v := x.own[k]; v != "" {
				out[k] = v
			}
		}
		return out
	}
	srv := httptest.NewServer(x.fake)
	t.Cleanup(srv.Close)
	x.cfg = Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true, Usage: true, SessionTitles: true}
	return x
}

func (x *titlesTrial) call(session string, ago time.Duration) {
	c := call(usage.Clock().Add(-ago), "deepseek-chat", 100)
	c.Session = session
	usage.Append(c)
}

func (x *titlesTrial) use(t *testing.T, c computer, cfg Config) {
	t.Helper()
	c.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
}

func (x *titlesTrial) sync(t *testing.T) View {
	t.Helper()
	if err := Now(context.Background()); err != nil {
		t.Fatal(err)
	}
	return Status()
}

// files are the title files on the server, with their versions.
func (x *titlesTrial) files() map[string]string {
	x.fake.mu.Lock()
	defer x.fake.mu.Unlock()
	out := map[string]string{}
	for p, etag := range x.fake.etags {
		if _, ok := x.fake.files[p]; ok && strings.HasSuffix(p, titlesExt) {
			out[p] = etag
		}
	}
	return out
}

// the titles of who's sessions as the Usage page gets them here
func (x *titlesTrial) want(t *testing.T, who string, want map[string]string) {
	t.Helper()
	got := usage.SharedTitlesOf(who)
	if len(got) != len(want) {
		t.Fatalf("titles %q, want %q", got, want)
	}
	for k, v := range want {
		if v != "*" && got[k] != v || got[k] == "" {
			t.Fatalf("%s: %q, want %q", k, got[k], v)
		}
	}
}

// Session titles go beside shared usage where the user picked that (cheez_ai
// on X): off unless picked, masked and sealed, of the sessions the shared
// calls are of alone, to a computer that shares none itself too; turned off,
// they are gone from the server and from the others once they sync.
func TestSessionTitlesShared(t *testing.T) {
	x := newTitlesTrial(t)
	a, b := newComputer(t), newComputer(t)
	const key = "sk-ant-api03-Zq8Lr2Vx9Tn4Wb7Kc1Mf6Hd3Js5Pg0Ya"
	x.own = map[string]string{"claude:one": "tidy  up the\nrelease notes", "claude:old": "an older one", "claude:key": "use " + key + " for the relay", "claude:else": "not in the shared calls"}
	off := x.cfg
	off.SessionTitles = false

	x.use(t, a, off)
	x.call("old", 40*24*time.Hour)
	x.call("key", 26*time.Hour)
	x.call("one", time.Hour)
	x.sync(t)
	if len(x.files()) != 0 {
		t.Fatalf("not picked, yet titles went: %v", x.files())
	}
	if _, err := os.Stat(titlesPath()); err == nil {
		t.Fatal("not picked, yet titles are kept")
	}
	// picked after the days went up: the whole window's are named
	x.use(t, a, x.cfg)
	if v := x.sync(t); v.UsageError != "" || !v.SessionTitles {
		t.Fatalf("%+v", v)
	}
	aID, _ := usage.Computer()
	if f := x.files(); len(f) != 1 {
		t.Fatalf("on the server: %v", f)
	}
	for p := range x.files() {
		if s := string(x.fake.files[p]); strings.Contains(s, "release") || strings.Contains(s, "claude:") {
			t.Fatalf("not sealed: %.200s", s)
		}
	}
	// nothing of a key is kept here either
	if kept, err := os.ReadFile(titlesPath()); err != nil || strings.Contains(string(kept), "Zq8L") {
		t.Fatalf("kept as written: %s, %v", kept, err)
	}

	// b shares its usage and no titles
	x.use(t, b, off)
	x.call("one", time.Hour) // a session of its own
	x.sync(t)
	x.want(t, aID, map[string]string{"claude:one": "tidy up the release notes", "claude:old": "an older one", "claude:key": "*"})
	if v := usage.SharedTitlesOf(aID)["claude:key"]; strings.Contains(v, "Zq8L") || !strings.HasSuffix(v, " for the relay") {
		t.Fatalf("the key went: %q", v)
	}
	if len(x.files()) != 1 {
		t.Fatalf("b's titles went: %v", x.files())
	}

	// the same titles are not put twice, a changed one is, a session gone
	// from a is not named any more
	a.use(t)
	before := x.files()
	x.sync(t)
	for p, v := range x.files() {
		if before[p] != v {
			t.Fatal("the same titles put again")
		}
	}
	x.own["claude:one"], x.own["claude:old"] = "tidied up", ""
	x.sync(t)
	b.use(t)
	x.sync(t)
	x.want(t, aID, map[string]string{"claude:one": "tidied up", "claude:key": "*"})

	// turned off on a: gone from the server, and from b when it syncs
	x.use(t, a, off)
	if v := x.sync(t); len(x.files()) != 0 || v.UsageError != "" || v.SessionTitles {
		t.Fatalf("still there: %v, %+v", x.files(), v)
	}
	if _, err := os.Stat(titlesPath()); !os.IsNotExist(err) {
		t.Fatalf("still kept: %v", err)
	}
	b.use(t)
	x.want(t, aID, map[string]string{"claude:one": "tidied up", "claude:key": "*"}) // until it syncs
	x.sync(t)
	x.want(t, aID, nil)
}

// sent is the titles this computer has on the server.
func (x *titlesTrial) sent(t *testing.T) map[string]string {
	t.Helper()
	id, _ := usage.Computer()
	fs, _ := filesOf(x.cfg)
	b, err := readSealed(context.Background(), fs, id+titlesExt, x.cfg.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	var s usage.SharedTitles
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s.Titles
}

// Where masking can't be done as the settings say, no title goes, the ones
// before included, and the usage page says so; the calls still go.
func TestSessionTitlesNotMaskedDontGo(t *testing.T) {
	x := newTitlesTrial(t)
	a := newComputer(t)
	x.own = map[string]string{"claude:one": "tidy up"}
	x.use(t, a, x.cfg)
	x.call("one", time.Hour)
	x.sync(t)
	sent := func() map[string]string { t.Helper(); return x.sent(t) }
	if got := sent(); got["claude:one"] != "tidy up" {
		t.Fatalf("sent %q", got)
	}
	// the local model asked for, and not on this computer
	if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true, RedactModel: true}); err != nil {
		t.Fatal(err)
	}
	x.own["claude:two"] = "ask Liu Xiang"
	x.call("two", time.Minute)
	if v := x.sync(t); !strings.Contains(v.UsageError, "session titles") {
		t.Fatalf("not said: %q", v.UsageError)
	}
	if got := sent(); len(got) != 0 {
		t.Fatalf("went without the model: %q", got)
	}
	if len(x.fake.usageFiles()) == 0 {
		t.Fatal("the calls were held back with them")
	}
	if err := settings.Save(settings.Settings{}); err != nil {
		t.Fatal(err)
	}
	if v := x.sync(t); v.UsageError != "" || len(sent()) != 2 {
		t.Fatalf("not taken up again: %q, %q", v.UsageError, sent())
	}
}

// Masking that fails on a title sends none: not that one as it was written,
// and not the ones masked before. Once it works again they all go.
func TestSessionTitlesMaskingFails(t *testing.T) {
	x := newTitlesTrial(t)
	x.own = map[string]string{"claude:one": "tidy up"}
	x.use(t, newComputer(t), x.cfg)
	x.call("one", time.Hour)
	x.sync(t)
	if got := x.sent(t); got["claude:one"] != "tidy up" {
		t.Fatalf("sent %q", got)
	}
	was := maskTitles
	t.Cleanup(func() { maskTitles = was })
	maskTitles = func(context.Context, []string) ([]string, error) { return nil, errors.New("it broke") }
	x.own["claude:two"] = "ask Liu Xiang"
	x.call("two", time.Minute)
	if v := x.sync(t); !strings.Contains(v.UsageError, "it broke") {
		t.Fatalf("not said: %q", v.UsageError)
	}
	if got := x.sent(t); len(got) != 0 {
		t.Fatalf("went though masking failed: %q", got)
	}
	if b, _ := os.ReadFile(titlesPath()); strings.Contains(string(b), "Liu") {
		t.Fatalf("kept as written: %s", b)
	}
	maskTitles = was
	if v := x.sync(t); v.UsageError != "" || len(x.sent(t)) != 2 {
		t.Fatalf("not taken up again: %q, %q", v.UsageError, x.sent(t))
	}
}

// A masking setting changed: the titles that went before are masked anew by
// it, though none of them changed.
func TestSessionTitlesMaskedAnew(t *testing.T) {
	x := newTitlesTrial(t)
	x.own = map[string]string{"claude:one": "tidy up", "claude:two": "write to someone.else@corp-mail.com about it"}
	x.use(t, newComputer(t), x.cfg)
	x.call("one", time.Hour)
	x.call("two", time.Minute)
	x.sync(t)
	if got := x.sent(t); got["claude:one"] != "tidy up" || !strings.HasSuffix(got["claude:two"], " about it") || strings.Contains(got["claude:two"], "someone") {
		t.Fatalf("sent %q", got)
	}
	if err := settings.Save(settings.Settings{RedactActions: map[string]string{"EMAIL": redact.Block}}); err != nil {
		t.Fatal(err)
	}
	x.sync(t)
	if got := x.sent(t); len(got) != 1 || got["claude:one"] != "tidy up" {
		t.Fatalf("a blocked kind's title is there still: %q", got)
	}
}

// Turned off, the titles are taken off the server until it no longer lists
// them: one that says a file is deleted and keeps it is asked again, usage
// shared or not, and it is said.
func TestSessionTitlesTakenOffUntilGone(t *testing.T) {
	for name, usageToo := range map[string]bool{"titles off": false, "usage off": true} {
		t.Run(name, func(t *testing.T) {
			x := newTitlesTrial(t)
			x.own = map[string]string{"claude:one": "tidy up"}
			a := newComputer(t)
			x.use(t, a, x.cfg)
			x.call("one", time.Hour)
			x.sync(t)
			if len(x.files()) != 1 {
				t.Fatal("no titles went")
			}
			off := x.cfg
			if usageToo {
				off.Usage = false // the titles are only with it
			} else {
				off.SessionTitles = false
			}
			usageEvery = time.Hour // the next round of usage is far off
			x.fake.keep = true
			x.use(t, a, off)
			if v := x.sync(t); len(x.files()) != 1 || !strings.Contains(v.UsageError, "still on the server") {
				t.Fatalf("%v, %q", x.files(), v.UsageError)
			}
			x.fake.keep = false
			if err := SyncNow(context.Background()); err != nil {
				t.Fatal(err)
			}
			if v := Status(); len(x.files()) != 0 || v.UsageError != "" {
				t.Fatalf("not taken off: %v, %q", x.files(), v.UsageError)
			}
			if c, _ := Load(); c.SessionTitles {
				t.Fatal("still picked")
			}
		})
	}
}

// The choice is this computer's: the text that sets another one up doesn't
// carry it.
func TestSetupTextLeavesTheTitlesOut(t *testing.T) {
	x := newTitlesTrial(t)
	x.use(t, newComputer(t), x.cfg)
	text, err := SetupText()
	if err != nil {
		t.Fatal(err)
	}
	s, err := OpenSetupText(text, x.cfg.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(s); strings.Contains(string(b), "itles") || !s.Usage {
		t.Fatalf("%s", b)
	}
}
