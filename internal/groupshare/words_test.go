package groupshare

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// twoComputers are two of the user's, each with its home: on goes to one.
// The first has the group "mine", the other none.
func twoComputers(t *testing.T) (on func(name string)) {
	t.Helper()
	dirs := map[string][4]string{}
	vars := [4]string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "APPDATA"}
	for _, name := range []string{"B", "A"} {
		dirs[name] = [4]string{t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()}
	}
	on = func(name string) {
		t.Helper()
		for i, v := range vars {
			t.Setenv(v, dirs[name][i])
		}
		hourPast()
	}
	for _, name := range []string{"B", "A"} {
		on(name)
		if err := provider.Save(provider.Provider{ID: "myrelay", Name: "My Relay", Key: "sk-relay-secret", Chat: "http://127.0.0.1:1/v1", Models: []string{"x", "y"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{ID: "mine", Name: "Mine", Members: []string{"myrelay/x", "myrelay/y"}}); err != nil {
		t.Fatal(err)
	}
	return on
}

// says changes the name and the note of group gid here.
func says(t *testing.T, gid, name, note string) {
	t.Helper()
	g := groupHere(t, gid)
	g.Name, g.Note = name, note
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
}

// share shares group gid as its sheet opens, with what is typed over it.
func share(t *testing.T, gid string, typed ...func(m *Meta)) Mine {
	t.Helper()
	g := groupHere(t, gid)
	meta := Meta{Title: g.Name, Description: g.Note}
	if m, ok := Shared()[gid]; ok {
		meta = m.Opens(g)
	}
	for _, f := range typed {
		f(&meta)
	}
	m, err := Publish(context.Background(), gid, meta)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// take imports m's newest version, over group gid or, "", as a new one.
func take(t *testing.T, m Mine, gid string) string {
	t.Helper()
	p, err := Fetch(context.Background(), m.ID)
	if err != nil {
		t.Fatal(err)
	}
	s := p.Group
	if gid != "" {
		s.Group.ID = gid
	}
	s, own := Worded(s, &p, gid != "")
	res, err := provider.ImportShared(s, nil, gid != "")
	if err != nil {
		t.Fatal(err)
	}
	if err := Imported(res.ID, p, own); err != nil {
		t.Fatal(err)
	}
	return res.ID
}

func wantWords(t *testing.T, when, gid, name, note string) {
	t.Helper()
	if g := groupHere(t, gid); g.Name != name || g.Note != note {
		t.Fatalf("%s: %q, note %q, want %q, note %q", when, g.Name, g.Note, name, note)
	}
}

// NG_shiyu on X, with one group on two computers: taking a newer version
// wrote over the note there. A name or a note follows the share until the
// user of that computer changes it, and stays from then on.
func TestNameAndNoteFollowTheShareUntilChanged(t *testing.T) {
	newSite(t)
	on := twoComputers(t)
	says(t, "mine", "Mine", "office only")
	m := share(t, "mine")

	on("B")
	gid := take(t, m, "")
	wantWords(t, "first import", gid, "Mine", "office only")

	on("A")
	says(t, "mine", "Work", "office hours")
	share(t, "mine")
	on("B")
	take(t, m, gid)
	wantWords(t, "never touched here", gid, "Work", "office hours")

	// a note of B's own stays; the name still follows
	says(t, gid, "Work", "B's word")
	on("A")
	says(t, "mine", "Work 2", "another")
	share(t, "mine")
	on("B")
	take(t, m, gid)
	wantWords(t, "a note changed here", gid, "Work 2", "B's word")

	// so does a note the user emptied, and a name of theirs
	says(t, gid, "B's name", "")
	on("A")
	says(t, "mine", "Work 3", "one more")
	share(t, "mine")
	on("B")
	take(t, m, gid)
	wantWords(t, "emptied and renamed here", gid, "B's name", "")

	// said as the share says again, they follow it again
	says(t, gid, "Work 3", "one more")
	take(t, m, gid)
	on("A")
	says(t, "mine", "Work 4", "the last")
	share(t, "mine")
	on("B")
	take(t, m, gid)
	wantWords(t, "the share's words again", gid, "Work 4", "the last")
}

// What the user types in the share sheet is the share's: it is neither
// written into the name and note here nor lost from the sheet, whatever is
// changed or taken since.
func TestTypedForTheShareStaysTheShares(t *testing.T) {
	newSite(t)
	on := twoComputers(t)
	says(t, "mine", "Mine", "mine alone")
	m := share(t, "mine", func(m *Meta) { m.Title, m.Description = "For everyone", "Fast and cheap" })
	wantWords(t, "shared as typed", "mine", "Mine", "mine alone")
	token, err := Token("mine")
	if err != nil {
		t.Fatal(err)
	}
	opens := func(when, title, about string) {
		t.Helper()
		if got := Shared()["mine"].Opens(groupHere(t, "mine")); got.Title != title || got.Description != about {
			t.Fatalf("%s: the sheet opens with %q, %q, want %q, %q", when, got.Title, got.Description, title, about)
		}
	}
	says(t, "mine", "Mine 2", "mine still")
	opens("name and note changed", "For everyone", "Fast and cheap")

	on("B")
	var gid string
	if _, err := Manage(context.Background(), token, "", func(p Page) (string, error) {
		s, _ := Worded(p.Group, &p, false)
		res, err := provider.ImportShared(s, nil, false)
		gid = res.ID
		return res.ID, err
	}); err != nil {
		t.Fatal(err)
	}
	wantWords(t, "managed on B", gid, "For everyone", "Fast and cheap")
	if gid != "mine" {
		t.Errorf("made as %q: agents ask for the id its name on A makes", gid)
	}
	says(t, gid, "For all", "Fast")
	m = share(t, gid)
	if m.Title != "For all" || m.Description != "Fast" {
		t.Fatalf("B's words, which stood for the share's, went out as %q, %q", m.Title, m.Description)
	}

	on("A")
	take(t, m, "mine")
	wantWords(t, "B's version taken on A", "mine", "Mine 2", "mine still")
	opens("B's version taken", "For all", "Fast")

	// said once in the sheet not to follow, it isn't offered again
	on("B")
	says(t, gid, "B's name", "B's note")
	share(t, gid, func(m *Meta) { m.Title, m.Description = "For all", "Fast" })
	if got := Shared()[gid].Opens(groupHere(t, gid)); got.Title != "For all" || got.Description != "Fast" {
		t.Errorf("typed back, the sheet opens with %q, %q", got.Title, got.Description)
	}
}

// The versions taken unasked follow the same rule, both ways round, and a
// name changed here has none of them wait.
func TestTakeNewerKeepsTheUsersWords(t *testing.T) {
	newSite(t)
	ctx := context.Background()
	on := twoComputers(t)
	says(t, "mine", "Mine", "office only")
	m := share(t, "mine")
	token, err := Token("mine")
	if err != nil {
		t.Fatal(err)
	}
	if err := SetAuto(ctx, "mine", true); err != nil {
		t.Fatal(err)
	}
	on("B")
	if _, err := Manage(ctx, token, "", func(p Page) (string, error) {
		s, _ := Worded(p.Group, &p, false)
		res, err := provider.ImportShared(s, nil, false)
		return res.ID, err
	}); err != nil {
		t.Fatal(err)
	}
	if err := SetAuto(ctx, "mine", true); err != nil {
		t.Fatal(err)
	}
	says(t, "mine", "On B", "office only")

	on("A")
	g := groupHere(t, "mine")
	g.Name, g.Note, g.Members = "On A", "office hours", []string{"myrelay/y", "myrelay/x"}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	share(t, "mine")

	on("B")
	if took, err := TakeNewer(ctx); err != nil || !slices.Equal(took, []string{"mine"}) {
		t.Fatalf("renamed on B: took %v %v", took, err)
	}
	wantWords(t, "taken on B", "mine", "On B", "office hours")
	if g := groupHere(t, "mine"); g.Members[0] != "myrelay/y" {
		t.Errorf("members %v", g.Members)
	}
	says(t, "mine", "On B", "B's own")
	if got := share(t, "mine"); got.Title != "On A" || got.Description != "B's own" {
		t.Errorf("shared from B as %q, %q: its name is B's own, its note stood for the description", got.Title, got.Description)
	}

	on("A")
	if took, err := TakeNewer(ctx); err != nil || !slices.Equal(took, []string{"mine"}) {
		t.Fatalf("on A: took %v %v", took, err)
	}
	wantWords(t, "taken on A", "mine", "On A", "B's own")
	if got := Shared()["mine"]; got.ID != m.ID || got.Version != 3 {
		t.Errorf("A's share %+v", got)
	}
}

// A group an older magpie shared or imported follows by what it reads now:
// a name that is the share's, a note nobody wrote. A note it never sent
// isn't in the sheet, and renaming it renames the share.
func TestWordsOfAnOlderShare(t *testing.T) {
	newSite(t)
	ctx := context.Background()
	on := twoComputers(t)
	older := func(gid string) {
		t.Helper()
		s, err := provider.PublicGroup(gid)
		if err != nil {
			t.Fatal(err)
		}
		if err := change(func(r *record) {
			if m, ok := r.Mine[gid]; ok {
				m.Here, m.Sum = nil, hexSum(content(s, "name"))
				r.Mine[gid] = m
			}
			if f, ok := r.From[gid]; ok {
				f.Here = nil
				r.From[gid] = f
			}
		}); err != nil {
			t.Fatal(err)
		}
	}
	says(t, "mine", "Mine", "private")
	m := share(t, "mine", func(m *Meta) { m.Description = "" })
	if err := SetAuto(ctx, "mine", true); err != nil {
		t.Fatal(err)
	}
	older("mine")
	remember()
	if strings.Contains(fileText(t), "private") {
		t.Errorf("a note never sent is kept beside the share: %s", fileText(t))
	}
	says(t, "mine", "Mine 2", "private")
	if got := Shared()["mine"].Opens(groupHere(t, "mine")); got.Title != "Mine 2" || got.Description != "" {
		t.Errorf("the sheet opens with %q, %q", got.Title, got.Description)
	}

	on("B")
	gid := take(t, m, "")
	older(gid)
	says(t, gid, "Mine", "B's word")
	on("A")
	share(t, "mine", func(m *Meta) { m.Description = "now said" })
	on("B")
	take(t, m, gid)
	wantWords(t, "a note written on an older magpie", gid, "Mine 2", "B's word")
	older(gid)
	says(t, gid, "Mine 2", "")
	take(t, m, gid)
	wantWords(t, "none written", gid, "Mine 2", "now said")
	on("A")
	says(t, "mine", "Mine 2", "")
	older("mine")
	s, err := provider.PublicGroup("mine")
	if err != nil {
		t.Fatal(err)
	}
	s.Group.ID = "mine"
	if got, own := Worded(s, &Page{Title: "Mine 2", Description: "said again"}, true); got.Group.Note != "said again" || own.Note {
		t.Errorf("shared with a description and no note: the note taken is %q, own %+v", got.Group.Note, own)
	}
	says(t, "mine", "Mine 2", "private")

	// the sum an older magpie kept has the name in it: the group is still
	// the one shared, not one changed here
	on("A")
	older("mine")
	token, err := Token("mine")
	if err != nil {
		t.Fatal(err)
	}
	onAnother(t)
	if _, err := Manage(ctx, token, "", func(p Page) (id string, err error) { gid, err = adding(p); return gid, err }); err != nil {
		t.Fatal(err)
	}
	setGroup(t, gid, "myrelay/y")
	share(t, gid)
	on("A")
	if took, err := TakeNewer(ctx); err != nil || !slices.Equal(took, []string{"mine"}) {
		t.Fatalf("shared by an older magpie: took %v %v", took, err)
	}
	wantWords(t, "taken on A", "mine", "Mine", "private")
}

// A note as long as a share's description comes whole to the other
// computer, and never goes to usemagpie.ai beside it.
func TestLongestDescriptionIsANoteWhole(t *testing.T) {
	s := newSite(t)
	on := twoComputers(t)
	long := strings.Repeat("备", 300) // MAX_DESCRIPTION in site/groups.js
	says(t, "mine", "Mine", long)
	m := share(t, "mine", func(m *Meta) { m.Description = long[:len(long)-len("备")] })
	if sent := string(s.bodies["POST /api/groups"]); strings.Contains(sent, `"note"`) || strings.Contains(sent, long) {
		t.Errorf("the note went out beside the description: %s", sent)
	}
	share(t, "mine", func(m *Meta) { m.Description = long })
	on("B")
	wantWords(t, "imported", take(t, m, ""), "Mine", long)
}
