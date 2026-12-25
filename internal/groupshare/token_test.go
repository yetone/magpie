package groupshare

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// onAnother moves the test to another computer of the user's: a home of
// its own, where nothing is shared, and the same usemagpie.ai. Its group
// "mine" has members, or is not there for none.
func onAnother(t *testing.T, members ...string) {
	t.Helper()
	home(t)
	if len(members) == 0 {
		if err := provider.DeleteGroup("mine"); err != nil {
			t.Fatal(err)
		}
		return
	}
	setGroup(t, "mine", members...)
}

func setGroup(t *testing.T, gid string, members ...string) {
	t.Helper()
	if err := provider.SaveGroup(provider.Group{ID: gid, Name: "Mine", Members: members}); err != nil {
		t.Fatal(err)
	}
}

// shareHere shares "mine" from a first computer and is its management
// token.
func shareHere(t *testing.T) (Mine, string) {
	t.Helper()
	home(t)
	m, err := Publish(context.Background(), "mine", Meta{Title: "My group", Author: "ann", Public: true})
	if err != nil {
		t.Fatal(err)
	}
	token, err := Token("mine")
	if err != nil {
		t.Fatal(err)
	}
	return m, token
}

func adding(p Page) (string, error) {
	res, err := provider.ImportShared(p.Group, nil, false)
	return res.ID, err
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func fileText(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(path())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// The token one computer gives, taken on another, updates and stops the
// same link from there, and neither goes over the other's update unseen:
// the one behind is told of the newer version and nothing goes up, until
// the user takes that version or replaces it.
func TestManageFromAnotherComputer(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	m, token := shareHere(t)
	if token != "mgs_"+m.ID+"_"+tokenOf(m.ID) {
		t.Fatal("the token carried isn't the share's id and its token")
	}
	first := os.Getenv("HOME")
	xdg, appdata := os.Getenv("XDG_CONFIG_HOME"), os.Getenv("APPDATA")

	// a VPS without the group: added from the share, at its version
	onAnother(t)
	got, err := Manage(ctx, " "+token[:30]+"\n"+token[30:]+"\n", "", adding)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != m.ID || got.URL != m.URL || got.Version != 1 || got.Token != "" || got.Title != "My group" || got.Author != "ann" || !got.Public {
		t.Fatalf("managed here as %+v", got)
	}
	setGroup(t, "mine", "myrelay/y")
	if got, err = Publish(ctx, "mine", got.Meta); err != nil || got.Version != 2 || got.ID != m.ID {
		t.Fatalf("updated from the other computer: %+v %v", got, err)
	}
	if st, err := Look(ctx, "mine"); err != nil || st != (Status{}) {
		t.Errorf("its own update is told of as another's: %+v %v", st, err)
	}

	// the first computer, still at version 1
	t.Setenv("HOME", first)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("APPDATA", appdata)
	if st, err := Look(ctx, "mine"); err != nil || st.Newer != 2 || st.Gone {
		t.Fatalf("the first computer's look: %+v %v", st, err)
	}
	_, err = Publish(ctx, "mine", Meta{Title: "Overwritten"})
	var newer *NewerError
	if !errors.As(err, &newer) || newer.Version != 2 || newer.URL != m.URL {
		t.Fatalf("an update of version 1 over version 2: %v", err)
	}
	if s.groups[m.ID]["title"] != "My group" || Shared()["mine"].Version != 1 {
		t.Fatal("the refused update changed something")
	}
	// replaced on purpose, and only the version the user was told of
	if _, err = PublishOver(ctx, "mine", Meta{Title: "Mine again"}, 1); !errors.As(err, &newer) {
		t.Fatalf("replacing a version that isn't the newest: %v", err)
	}
	if got, err = PublishOver(ctx, "mine", Meta{Title: "Mine again"}, 2); err != nil || got.Version != 3 {
		t.Fatalf("replaced: %+v %v", got, err)
	}
	// or the version there taken here: the next update is of it
	s.mu.Lock()
	s.groups[m.ID]["version"] = 4
	s.mu.Unlock()
	p, err := Fetch(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := Imported("mine", p, Own{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := Sources()["mine"]; ok || Shared()["mine"].Version != 4 {
		t.Fatalf("taken here: from %+v, mine %+v", Sources(), Shared())
	}
	if got, err = Publish(ctx, "mine", Meta{Title: "Mine"}); err != nil || got.Version != 5 {
		t.Fatalf("an update of the version taken: %+v %v", got, err)
	}
}

// A share stopped on one computer reads as gone on another: Look sets it
// aside, an update says it was taken down, and stopping it is done.
func TestStoppedOnAnotherComputer(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	for name, does := range map[string]func() error{
		"look": func() error {
			st, err := Look(ctx, "mine")
			if err == nil && !st.Gone {
				err = errors.New("not said gone")
			}
			return err
		},
		"update": func() error {
			if _, err := Publish(ctx, "mine", Meta{Title: "x"}); !errors.Is(err, ErrGone) {
				return errors.Join(errors.New("want ErrGone"), err)
			}
			return nil
		},
		"stop": func() error { return Unpublish(ctx, "mine") },
	} {
		m, _ := shareHere(t)
		s.mu.Lock()
		delete(s.groups, m.ID)
		s.mu.Unlock()
		if err := does(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if _, ok := Shared()["mine"]; ok {
			t.Errorf("%s: still shared here", name)
		}
	}
}

// Asked and not answered, or answered with no list, a share is as it was:
// never taken for one that is gone.
func TestLookUnansweredChangesNothing(t *testing.T) {
	newSite(t)
	shareHere(t)
	was := fileText(t)
	for _, says := range []string{`{}`, `<html>sign in to the hotel's wifi</html>`, ""} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if says == "" {
				w.WriteHeader(http.StatusBadGateway)
			}
			_, _ = w.Write([]byte(says))
		}))
		t.Setenv("MAGPIE_SHARE_SITE", srv.URL)
		if st, err := Look(context.Background(), "mine"); err == nil || st.Gone {
			t.Errorf("answered %q: %+v %v", says, st, err)
		}
		srv.Close()
		if fileText(t) != was {
			t.Fatalf("answered %q, shared-groups.json changed", says)
		}
	}
}

// A share an older magpie made names the user's own provider where it says
// something of a pattern's model. That is no difference from the group a
// computer has: it is the share's version, its first update goes up, and
// then the name is gone. Nobody who imported it is told of a newer version
// for the name.
func TestOldShareNamesAreNoDifference(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	group := func() {
		home(t)
		g := provider.Group{ID: "mine", Name: "Mine", Match: []string{"myrelay/*"}, Weights: map[string]int{"myrelay/x": 3}, Off: []string{"myrelay/y"}}
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	group()
	m, err := Publish(ctx, "mine", Meta{Title: "My group", Author: "ann", Public: true})
	if err != nil {
		t.Fatal(err)
	}
	token, err := Token("mine")
	if err != nil {
		t.Fatal(err)
	}
	put := "PUT /api/groups/" + m.ID
	if sent := string(s.bodies["POST /api/groups"]); strings.Contains(sent, "myrelay") || !strings.Contains(sent, `"custom/x":3`) {
		t.Fatalf("shared as %s", sent)
	}
	// as an older magpie sent it
	g := s.groups[m.ID]["group"].(map[string]any)["group"].(map[string]any)
	g["weights"], g["off"] = map[string]any{"myrelay/x": 3}, []any{"myrelay/y"}

	// one who imported it
	if err := Imported("mine", Page{ID: m.ID, Version: 1, Title: "My group"}, Own{}); err != nil {
		t.Fatal(err)
	}
	if ups, err := Updates(ctx); err != nil || len(ups) != 0 {
		t.Errorf("told of %+v (%v)", ups, err)
	}

	group() // another computer of the user's
	p, err := Check(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if gid, sure := Belongs(p); gid != "mine" || !sure {
		t.Errorf("belongs to %q, sure %v", gid, sure)
	}
	got, err := Manage(ctx, token, "mine", nil)
	if err != nil || got.Version != 1 {
		t.Fatalf("managed at version %d (%v), want 1", got.Version, err)
	}
	if _, err := Publish(ctx, "mine", got.Meta); err != nil {
		t.Errorf("its first update: %v", err)
	}
	if sent := string(s.bodies[put]); strings.Contains(sent, "myrelay") || !strings.Contains(sent, `"custom/x":3`) {
		t.Errorf("updated as %s", sent)
	}
}

// Whose version the other computer's group is, is never assumed: only one
// added from the share, or the same as it, is at the newest; one imported
// from it is at the version imported; any other's first update is told of
// the version there, so it never goes over it unasked.
func TestManageKnowsWhichVersionTheGroupIs(t *testing.T) {
	for name, c := range map[string]struct {
		here  func(t *testing.T, id string)
		into  string
		sure  bool
		wants int
	}{
		"the same content":           {func(t *testing.T, _ string) { onAnother(t, "myrelay/x", "myrelay/y") }, "mine", true, 2},
		"the same id, other content": {func(t *testing.T, _ string) { onAnother(t, "myrelay/y") }, "mine", false, 0},
		"imported from it a version ago, changed since": {func(t *testing.T, id string) {
			onAnother(t, "myrelay/y")
			setGroup(t, "theirs", "myrelay/x")
			if err := Imported("theirs", Page{ID: id, Version: 1, Title: "My group"}, Own{}); err != nil {
				t.Fatal(err)
			}
		}, "theirs", true, 1},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t)
			ctx := context.Background()
			m, token := shareHere(t)
			if _, err := Publish(ctx, "mine", Meta{Title: "My group", Author: "ann", Public: true}); err != nil {
				t.Fatal(err)
			}
			c.here(t, m.ID)
			p, err := Check(ctx, token)
			if err != nil {
				t.Fatal(err)
			}
			if gid, sure := Belongs(p); gid != c.into || sure != c.sure {
				t.Errorf("belongs to %q, sure %v; want %q, %v", gid, sure, c.into, c.sure)
			}
			got, err := Manage(ctx, token, c.into, nil)
			if err != nil || got.Version != c.wants {
				t.Fatalf("managed at version %d (%v), want %d", got.Version, err, c.wants)
			}
			if _, ok := Sources()[c.into]; ok {
				t.Error("still told of the share's versions as an author's")
			}
			_, err = Publish(ctx, c.into, got.Meta)
			var newer *NewerError
			if c.wants == 2 && err != nil || c.wants < 2 && (!errors.As(err, &newer) || newer.Version != 2) {
				t.Errorf("its first update: %v", err)
			}
			if v := s.groups[m.ID]["version"]; c.wants < 2 && v != 2 {
				t.Errorf("version %v is there: the first update went over the other computer's", v)
			}
		})
	}
}

// An update kept there whose answer was lost is this computer's own when
// sent again, not another's.
func TestLostAnswerIsNoOtherComputers(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	m, _ := shareHere(t)
	setGroup(t, "mine", "myrelay/y")
	meta := Meta{Title: "My group", Description: " with spaces ", Public: true}
	s.lost = true
	if _, err := Publish(ctx, "mine", meta); err == nil {
		t.Fatal("no error for an answer that never came")
	}
	if got, err := Publish(ctx, "mine", meta); err != nil || got.Version != 2 || Shared()["mine"].Version != 2 {
		t.Fatalf("sent again: %+v %v", got, err)
	}
	// other words than what is there are another's update
	s.mu.Lock()
	s.groups[m.ID]["version"] = 3
	s.mu.Unlock()
	var newer *NewerError
	if _, err := Publish(ctx, "mine", Meta{Title: "Other words"}); !errors.As(err, &newer) || newer.Version != 3 {
		t.Fatalf("err = %v", err)
	}
}

// A 409 that names no version isn't an answer about versions: an error,
// never an update made.
func TestConflictWithoutAVersion(t *testing.T) {
	newSite(t)
	shareHere(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"another update of this group went first: try again"}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("MAGPIE_SHARE_SITE", srv.URL)
	_, err := Publish(context.Background(), "mine", Meta{Title: "x"})
	var newer *NewerError
	if err == nil || errors.As(err, &newer) || Shared()["mine"].Version != 1 {
		t.Fatalf("err = %v, kept %+v", err, Shared()["mine"])
	}
}

// A token that can't be taken is refused with what is wrong, and nothing
// changes here: no group, no share, not a byte of either file.
func TestManageRefusesAndChangesNothing(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	m, token := shareHere(t)
	last := byte('A')
	if token[len(token)-1] == last {
		last = 'B'
	}
	wrong := token[:len(token)-1] + string(last)
	var here *HereError
	if _, err := Check(ctx, token); !errors.As(err, &here) || here.Group != "Mine" {
		t.Errorf("on the computer that shares it: %v", err)
	}

	onAnother(t, "myrelay/x", "myrelay/y")
	if _, err := Publish(ctx, "mine", Meta{Title: "Another link"}); err != nil {
		t.Fatal(err)
	}
	setGroup(t, "free", "myrelay/x")
	was, groups := fileText(t), mustJSON(provider.Groups())
	never := func(Page) (string, error) { t.Error("a group was added for a token refused"); return "", nil }
	var taken *TakenError
	for name, c := range map[string]struct {
		text, gid string
		ok        func(error) bool
	}{
		"cut off":                  {token[:40], "free", func(err error) bool { return errors.Is(err, ErrToken) }},
		"not a token":              {"mgs_hello", "", func(err error) bool { return errors.Is(err, ErrToken) }},
		"another share's":          {wrong, "free", func(err error) bool { return errors.Is(err, ErrNotItsToken) }},
		"another share's, to add":  {wrong, "", func(err error) bool { return errors.Is(err, ErrNotItsToken) }},
		"a group shared elsewhere": {token, "mine", func(err error) bool { return errors.As(err, &taken) && taken.Group == "Mine" }},
		"no such group":            {token, "nope", func(err error) bool { return err != nil }},
	} {
		_, err := Manage(ctx, c.text, c.gid, never)
		if !c.ok(err) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), tokenOf(m.ID)[:20]) {
			t.Errorf("%s: the error says the token", name)
		}
	}
	// what the site itself does, one after another
	wifi := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) }))
	t.Cleanup(wifi.Close)
	for _, c := range []struct {
		name string
		set  func()
		want error
	}{
		{"a site that can't say", func() { s.mute = true }, ErrUnchecked},
		{"taken down", func() { s.mute = false; delete(s.groups, m.ID) }, ErrGone},
		{"a page that isn't the site's", func() { t.Setenv("MAGPIE_SHARE_SITE", wifi.URL) }, ErrUnchecked},
		{"a site that is down", wifi.Close, ErrUnchecked},
	} {
		c.set()
		_, err := Manage(ctx, token, "free", never)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), tokenOf(m.ID)[:20]) {
			t.Errorf("%s: the error says the token", c.name)
		}
	}
	if fileText(t) != was || mustJSON(provider.Groups()) != groups {
		t.Error("a refused token changed something here")
	}
}

// The token goes to usemagpie.ai in the Authorization header alone: in no
// address, and in no body.
func TestTokenGoesInAHeaderOnly(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	m, token := shareHere(t)
	secret := tokenOf(m.ID)
	held := 0
	s.mu.Lock()
	s.seen = func(r *http.Request) {
		if strings.Contains(r.URL.String(), secret) || strings.Contains(r.Referer(), secret) {
			t.Errorf("%s names the token in its address", r.Method)
		}
		if r.Header.Get("Authorization") == "Bearer "+secret {
			held++
		}
	}
	s.mu.Unlock()
	onAnother(t)
	got, err := Manage(ctx, token, "", adding)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Look(ctx, "mine"); err != nil {
		t.Fatal(err)
	}
	if _, err := Publish(ctx, "mine", got.Meta); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(s.bodies["PUT /api/groups/"+m.ID]), secret) {
		t.Error("an update has the token in its body")
	}
	if err := Unpublish(ctx, "mine"); err != nil {
		t.Fatal(err)
	}
	if held != 3 { // the check, the update, the stop
		t.Errorf("%d requests had the token, want 3", held)
	}
	if strings.Contains(mustJSON(Shared()), secret) || strings.Contains(mustJSON(got), secret) {
		t.Error("the token left the package")
	}
}

// An answer to Share that doesn't read is said without the token in it.
func TestUnreadShareSaysNoToken(t *testing.T) {
	home(t)
	secret := tokenOf("abcdefghijkl")
	odd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(mustJSON(map[string]any{"id": "abcdefghijkl", "url": "http://elsewhere.test/g/abcdefghijkl", "token": secret, "version": 1})))
	}))
	defer odd.Close()
	t.Setenv("MAGPIE_SHARE_SITE", odd.URL)
	_, err := Publish(context.Background(), "mine", Meta{Title: "Mine"})
	if err == nil || !strings.Contains(err.Error(), "elsewhere.test") {
		t.Fatalf("an answer with another site's link: %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Error("the error says the share's token")
	}
	if len(Shared()) != 0 {
		t.Error("kept a share whose answer didn't read")
	}
}

// A version another computer shared is told of on the group here without
// its share sheet opened (NG_shiyu on X), until it is taken or replaced;
// an update of this computer's own never is, nor is one asked about more
// than once an hour.
func TestUpdatesTellOfAnotherComputersVersion(t *testing.T) {
	s := newSite(t)
	ctx := context.Background()
	m, _ := shareHere(t)
	elsewhere := func(version int) {
		s.mu.Lock()
		s.groups[m.ID]["version"] = version
		s.mu.Unlock()
	}
	hourPast := func() {
		updates.Lock()
		updates.at = time.Time{}
		updates.Unlock()
	}
	told := func(when string, want map[string]Update) {
		t.Helper()
		got, err := Updates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if mustJSON(got) != mustJSON(want) {
			t.Fatalf("%s: Updates = %s, want %s", when, mustJSON(got), mustJSON(want))
		}
	}
	none := map[string]Update{}
	told("just shared", none)
	elsewhere(2)
	told("inside the hour", none)
	if n := s.count("GET /api/groups"); n != 1 {
		t.Fatalf("asked %d times inside the hour", n)
	}
	// its share sheet, opened meanwhile, asks for itself: the row says so too
	if st, err := Look(ctx, "mine"); err != nil || st.Newer != 2 {
		t.Fatalf("Look: %+v %v", st, err)
	}
	told("seen in its sheet", map[string]Update{"mine": {ID: m.ID, Version: 2, Title: "My group", Own: true}})
	hourPast()
	told("updated on another computer", map[string]Update{"mine": {ID: m.ID, Version: 2, Title: "My group", Own: true}})

	// taken here, from the answer kept too
	p, err := Fetch(ctx, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := Imported("mine", p, Own{}); err != nil {
		t.Fatal(err)
	}
	told("taken here", none)
	// this computer's own update, told of as no other's
	if _, err := Publish(ctx, "mine", Meta{Title: "My group"}); err != nil {
		t.Fatal(err)
	}
	hourPast()
	told("updated here", none)
	// replaced: nothing to tell of without asking again
	elsewhere(7)
	hourPast()
	told("updated on another computer again", map[string]Update{"mine": {ID: m.ID, Version: 7, Title: "My group", Own: true}})
	if _, err := PublishOver(ctx, "mine", Meta{Title: "My group"}, 7); err != nil {
		t.Fatal(err)
	}
	told("replaced from here", none)
	// not shared from here any more
	elsewhere(12)
	hourPast()
	if err := Unpublish(ctx, "mine"); err != nil {
		t.Fatal(err)
	}
	told("no longer shared", none)
}

// More shared groups than usemagpie.ai reads at a time are asked about in
// turns, and one left out of none.
func TestUpdatesAskFiftyAtATime(t *testing.T) {
	s := newSite(t)
	home(t)
	r := record{From: map[string]From{}}
	digits := "abcdefghij"
	s.groups["zzzzzzzzzzzz"] = map[string]any{"version": 4, "title": "Last"}
	for i := range 51 {
		gid := fmt.Sprintf("g%d", i)
		setGroup(t, gid, "myrelay/x")
		r.From[gid] = From{ID: "abcdefghij" + string(digits[i/10]) + string(digits[i%10]), Version: 1}
	}
	r.From["g50"] = From{ID: "zzzzzzzzzzzz", Version: 1}
	if err := write(r); err != nil {
		t.Fatal(err)
	}
	most := 0
	s.seen = func(r *http.Request) { most = max(most, len(strings.Split(r.URL.Query().Get("ids"), ","))) }
	got, err := Updates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n := s.count("GET /api/groups"); n != 2 || most != 50 {
		t.Fatalf("asked %d times, of %d at most", n, most)
	}
	if len(got) != 1 || got["g50"].Version != 4 || got["g50"].Own {
		t.Fatalf("Updates = %+v", got)
	}
}
