package gateway

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/skydive/memory"
)

// skydiveKept is all that is on disk of what sessions left.
func skydiveKept(t *testing.T) (all string, files int) {
	t.Helper()
	l, _ := filepath.Glob(filepath.Join(appdir.Join(appdir.Config(), "skydive-memory"), "*"))
	for _, p := range l {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		all += string(b)
	}
	return all, len(l)
}

// skydiveSessions gives a gateway, and left, which has a session with
// ChatGPT in which it has update kept: what ChatGPT was asked with, and
// both ends.
func skydiveSessions(t *testing.T) (s *Server, left func(t *testing.T, update string, from ...func(*http.Request)) (asked gjson.Result, client, far *skydiveEnd)) {
	t.Helper()
	s = skydiveServer(t)
	var next *skydiveEnd
	seen := skydiveChatGPTs(t, nil, func() *skydiveEnd { return next })
	return s, func(t *testing.T, update string, from ...func(*http.Request)) (gjson.Result, *skydiveEnd, *skydiveEnd) {
		t.Helper()
		far := skydiveTheirs(t)
		next = far
		client, offer := skydiveOffered(t, "be brief")
		skydiveJoin(t, client, far, skydivePost(s, offer, func(r *http.Request) {
			for _, f := range from {
				f(r)
			}
		}))
		all := seen()
		if update != "" {
			far.send(t, update)
			got := far.hears(t)
			if gjson.Get(got, "type").Str != "memory.updated" || gjson.Get(got, "update_id").Str != gjson.Get(update, "update.update_id").Str || gjson.Get(got, "outcome").Str != "committed" {
				t.Fatalf("ChatGPT was told %s", got)
			}
		}
		return gjson.Get(all[len(all)-1].body, "session"), client, far
	}
}

func skydiveUpdate(id string, base string, request string) string {
	return `{"type":"memory.update","event_id":"e","update":{"update_id":"` + id + `","base_revision":` + base + `,"next_task_id":2,"upsert_tasks":[{"id":1,"title":"A form","request":"` + request + `","state":"done","hidden":true,"created":4000000000,"last_accessed":4000000000}],` +
		`"upsert_items":[{"id":"session1/window0/item1","kind":"reasoning","created":4000000000,"expires_at":4100000000,"ciphertext":"c2VhbGVk"}]}}`
}

// What ChatGPT has kept of a session is what the next one begins with. The
// gateway keeps it: the client, which knows nothing of it, is told nothing.
func TestSkydiveRemembers(t *testing.T) {
	_, left := skydiveSessions(t)
	asked, client, far := left(t, skydiveUpdate("u1", "0", "fill in the form"))
	if h := asked.Get("history"); h.Get("number").Int() != 1 || h.Get("remaining_items").Int() != 0 || h.Get("id").Str == "" {
		t.Errorf("the first session's history: %s", h.Raw)
	}
	if v := asked.Get("state_snapshot"); v.Get("revision").Raw != "0" || v.Get("tasks").Raw != "[]" {
		t.Errorf("the first session's snapshot: %s", v.Raw)
	}
	if asked.Get("model").Str != "sd-fast" || asked.Get("computer").Raw != `{"platform":"macos"}` {
		t.Errorf("the rest of it: %s", asked.Raw)
	}
	far.send(t, `{"type":"computer.stop"}`)
	if got := client.hears(t); got != `{"type":"computer.stop"}` {
		t.Errorf("the client was told %s", got)
	}

	asked, client, far = left(t, "")
	if h := asked.Get("history"); h.Get("number").Int() != 2 || h.Get("remaining_items").Int() != 1 {
		t.Errorf("the second session's history: %s", h.Raw)
	}
	if v := asked.Get("state_snapshot"); v.Get("revision").Int() != 1 || v.Get("last_update_id").Str != "u1" {
		t.Errorf("the second session's snapshot: %s", v.Raw)
	}
	far.send(t, `{"type":"memory.history.request","event_id":"e","origin_revision":1,"page_index":0,"stream":"gzip-binary-v1"}`)
	var pages string
	for !strings.Contains(pages, "c2VhbGVk") {
		b := []byte(far.hears(t))
		if len(b) < 24 {
			t.Fatalf("a page of %q", b)
		}
		z, err := gzip.NewReader(bytes.NewReader(b[24:]))
		if err != nil {
			t.Fatal(err)
		}
		p, err := io.ReadAll(z)
		if err != nil {
			t.Fatal(err)
		}
		pages += string(p)
	}
	if !strings.Contains(pages, "fill in the form") {
		t.Errorf("the pages have %s", pages)
	}
	far.send(t, `{"type":"computer.stop"}`)
	if got := client.hears(t); got != `{"type":"computer.stop"}` {
		t.Errorf("the client was told %s", got)
	}
}

// Everyone who asks has a memory of their own, with each account.
func TestSkydiveRemembersEach(t *testing.T) {
	s, left := skydiveSessions(t)
	_, secrets := newCaller(t, "Team", "Other")
	with := func(secret string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+secret) }
	}
	mine := func(*http.Request) {}
	for i, c := range []struct {
		who    string
		from   func(*http.Request)
		number int64
	}{{"the user", mine, 1}, {"a key", with(secrets[0]), 1}, {"another key", with(secrets[1]), 1}, {"the user", mine, 2}, {"a key", with(secrets[0]), 2}} {
		asked, _, _ := left(t, skydiveUpdate(fmt.Sprint("u", i), fmt.Sprint(c.number-1), "for "+c.who), c.from)
		if got := asked.Get("history.number").Int(); got != c.number || asked.Get("state_snapshot.revision").Int() != c.number-1 {
			t.Errorf("%s, session %d: began with %s", c.who, c.number, asked.Raw)
		}
	}
	for _, on := range skydiveRead(s) {
		if on.c.who() == "" {
			t.Fatal("no account")
		}
		for account, want := range map[string]bool{on.c.who(): true, "another": false} {
			m, err := s.skydives.book.Store(account, skydiveWhose(on.r), "plain").Begin(time.Now(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if h, _ := m.Offer(); (gjson.GetBytes(h, "remaining_items").Int() > 0) != want {
				t.Errorf("with account %s: %s", account, h)
			}
		}
	}
}

// With memory off, or no request's words kept, a session begins knowing
// nothing and leaves nothing: what it leaves is confirmed all the same, or
// ChatGPT would never be done.
func TestSkydiveRemembersNothing(t *testing.T) {
	for name, off := range map[string]settings.Settings{
		"memory off":       {Skydive: true, SkydivePrefs: settings.SkydivePrefs{NoMemory: true}},
		"no words of any":  {Skydive: true, HideRequestText: true},
		"both, and masked": {Skydive: true, Redact: true, HideRequestText: true, SkydivePrefs: settings.SkydivePrefs{NoMemory: true}},
	} {
		t.Run(name, func(t *testing.T) {
			_, left := skydiveSessions(t)
			if err := settings.Save(off); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				asked, _, _ := left(t, skydiveUpdate("u1", "0", "fill in the form"))
				if asked.Get("history.number").Int() != 1 || asked.Get("state_snapshot.revision").Raw != "0" {
					t.Errorf("a session began with %s", asked.Raw)
				}
			}
			if all, n := skydiveKept(t); n != 0 {
				t.Errorf("%d files: %s", n, all)
			}
		})
	}
}

// Turned off while a session goes on, nothing it is told to keep from then
// on is kept, nor once it is on again: the next session begins with what
// there was.
func TestSkydiveRemembersNoMore(t *testing.T) {
	for name, off := range map[string]settings.Settings{
		"memory off":      {Skydive: true, SkydivePrefs: settings.SkydivePrefs{NoMemory: true}},
		"no words of any": {Skydive: true, HideRequestText: true},
	} {
		t.Run(name, func(t *testing.T) {
			_, left := skydiveSessions(t)
			_, _, far := left(t, skydiveUpdate("u1", "0", "fill in the form"))
			tells := func(id, base, words string) {
				t.Helper()
				far.send(t, skydiveUpdate(id, base, words))
				if got := far.hears(t); gjson.Get(got, "update_id").Str != id || gjson.Get(got, "outcome").Str != "committed" {
					t.Fatalf("ChatGPT was told %s", got)
				}
			}
			if err := settings.Save(off); err != nil {
				t.Fatal(err)
			}
			tells("u2", "1", "said since")
			if err := settings.Save(settings.Settings{Skydive: true}); err != nil {
				t.Fatal(err)
			}
			tells("u3", "2", "said after")
			if all, n := skydiveKept(t); n != 1 || strings.Contains(all, "said ") || !strings.Contains(all, "fill in the form") {
				t.Errorf("%d files: %s", n, all)
			}
			if asked, _, _ := left(t, ""); asked.Get("state_snapshot.revision").Raw != "1" || strings.Contains(asked.Raw, "said ") {
				t.Errorf("the next session began with %s", asked.Raw)
			}
		})
	}
}

// Nor is a task of another vendor's model that is over with then.
func TestSkydiveByModelRemembersNoMore(t *testing.T) {
	s, _ := skydiveEyed(t, func(int, string) ([]string, int, string) { return []string{skydiveDone}, 0, "" })
	c, offer := skydiveAsksModel(t, "plan/m1", true)
	m := skydiveMacs(t, c, skydivePost(s, offer, nil))
	for _, one := range []struct {
		set  settings.Settings
		says string
	}{
		{settings.Settings{Skydive: true}, "open the mail"},
		{settings.Settings{Skydive: true, SkydivePrefs: settings.SkydivePrefs{NoMemory: true}}, "with memory off"},
		{settings.Settings{Skydive: true, HideRequestText: true}, "with no words kept"},
		{settings.Settings{Skydive: true}, "and the next"},
	} {
		if err := settings.Save(one.set); err != nil {
			t.Fatal(err)
		}
		skydiveTypes(t, m, one.says)
		skydiveGets(t, m.said, "It is open.")
	}
	var kept []string
	for _, k := range s.skydives.book.Tasks("plan", "").Last(time.Now()) {
		kept = append(kept, k.Asked)
	}
	if got := strings.Join(kept, "; "); got != "open the mail; and the next" {
		t.Errorf("kept: %s", got)
	}
}

// With masking on ChatGPT is given what it was told, not what the file
// has; and not what was said with masking off, whose sealed notes nobody
// can mask.
func TestSkydiveRemembersMasked(t *testing.T) {
	_, left := skydiveSessions(t)
	left(t, skydiveUpdate("open", "0", "use "+skydiveSecret))
	if err := settings.Save(settings.Settings{Redact: true, Skydive: true}); err != nil {
		t.Fatal(err)
	}
	asked, client, far := left(t, "")
	if asked.Get("history.number").Int() != 1 || asked.Get("history.remaining_items").Int() != 0 {
		t.Errorf("the first masked session began with %s", asked.Raw)
	}
	client.send(t, `{"type":"input.text.append","text":"use `+skydiveSecret+`"}`)
	holder := strings.TrimPrefix(gjson.Get(far.hears(t), "text").Str, "use ")
	if holder == "" || holder == skydiveSecret {
		t.Fatalf("typed as %q", holder)
	}
	far.send(t, strings.Replace(skydiveUpdate("u1", "0", "use "+holder), `"hidden":true`, `"hidden":false`, 1))
	far.hears(t)
	if all, _ := skydiveKept(t); strings.Contains(all, holder) || strings.Count(all, skydiveSecret) != 2 {
		t.Errorf("the files have %s", all)
	}
	asked, _, _ = left(t, "")
	if got := asked.Get("state_snapshot.tasks.0.request").Str; got != "use "+holder || strings.Contains(asked.Raw, skydiveSecret) {
		t.Errorf("the second began with %s, want %q", asked.Raw, holder)
	}
}

// A file that can't be read costs a session its memory, not the session.
func TestSkydiveMemoryUnreadable(t *testing.T) {
	s, left := skydiveSessions(t)
	left(t, skydiveUpdate("u1", "0", "fill in the form"))
	l, _ := filepath.Glob(filepath.Join(appdir.Join(appdir.Config(), "skydive-memory"), "*"))
	if len(l) != 1 {
		t.Fatalf("files %v", l)
	}
	if err := os.Remove(l[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(l[0], 0o700); err != nil {
		t.Fatal(err)
	}
	s.skydives.book = memory.Book{} // magpie started again
	if asked, _, _ := left(t, skydiveUpdate("u1", "0", "x")); asked.Get("history.number").Int() != 1 {
		t.Errorf("began with %s", asked.Raw)
	}
}

// Another vendor's model is told what the user asked it in earlier
// sessions, and no other vendor's is.
func TestSkydiveByModelRemembers(t *testing.T) {
	s, eye := skydiveEyed(t, func(int, string) ([]string, int, string) { return []string{skydiveDone}, 0, "" })
	ask := func(text string) string {
		c, offer := skydiveAsksModel(t, "plan/m1", true)
		m := skydiveMacs(t, c, skydivePost(s, offer, nil))
		skydiveTypes(t, m, text)
		skydiveGets(t, m.said, "It is open.")
		all := eye.all()
		return all[len(all)-1]
	}
	ask("open the mail from Ann")
	if got := ask("and the next"); !strings.Contains(got, "the user said: open the mail from Ann") || !strings.Contains(got, "You said: It is open.") {
		t.Errorf("the second session's model was asked %.3000s", got)
	}
	told := func(vendor, whose string) int { return len(s.skydives.book.Tasks(vendor, whose).Last(time.Now())) }
	if n, other, elsewhere := told("plan", ""), told("other", ""), told("plan", "key a"); n != 2 || other != 0 || elsewhere != 0 {
		t.Errorf("%d tasks kept, another vendor's is told of %d and another who asks of %d", n, other, elsewhere)
	}
	if err := settings.Save(settings.Settings{Skydive: true, SkydivePrefs: settings.SkydivePrefs{NoMemory: true}}); err != nil {
		t.Fatal(err)
	}
	was, _ := skydiveKept(t)
	if got := ask("a third thing"); strings.Contains(got, "Ann") {
		t.Errorf("memory is off: %.3000s", got)
	}
	if is, _ := skydiveKept(t); is != was {
		t.Errorf("memory is off, and the files have %s", is)
	}
}
