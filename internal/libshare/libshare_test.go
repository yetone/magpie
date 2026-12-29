package libshare

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// site is usemagpie.ai's library API as site/libshares.js answers it,
// held in memory.
type site struct {
	*httptest.Server
	mu     sync.Mutex
	items  map[string]map[string]any // by id: kind, title, public, version, token, item
	asked  []string                  // "METHOD path"
	sorts  []string                  // each list's sort
	bodies map[string][]byte         // last body by "METHOD path"
	next   int
}

func newSite(t *testing.T) *site {
	t.Helper()
	s := &site{items: map[string]map[string]any{}, bodies: map[string][]byte{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	t.Setenv("MAGPIE_SHARE_SITE", s.URL)
	return s
}

func (s *site) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := io.ReadAll(r.Body)
	key := r.Method + " " + r.URL.Path
	s.asked = append(s.asked, key)
	s.bodies[key] = b
	if r.URL.Query().Has("sort") {
		s.sorts = append(s.sorts, r.URL.Query().Get("sort"))
	}
	send := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/library/"), "/")
	kind, id := parts[0], ""
	if len(parts) > 1 {
		id = parts[1]
	}
	link := func(kind, id string) string {
		if kind == Rules {
			return s.URL + "/r/" + id
		}
		return s.URL + "/i/" + id
	}
	switch {
	case r.Method == http.MethodPost && (kind == "report" || kind == "like"):
		send(200, map[string]any{"ok": true, "likes": 3})
	case r.Method == http.MethodPost && id == "":
		var in map[string]any
		_ = json.Unmarshal(b, &in)
		s.next++
		id := strings.NewReplacer("0", "a", "1", "b", "2", "c", "8", "d", "9", "e").Replace(fmt.Sprintf("abcdefghij%02d", s.next))
		in["kind"], in["version"], in["token"] = kind, 1, "tok-"+id
		s.items[id] = in
		send(201, map[string]any{"id": id, "url": link(kind, id), "token": "tok-" + id, "version": 1})
	case r.Method == http.MethodPut:
		g, ok := s.items[id]
		if !ok {
			send(404, map[string]any{"error": "no such shared item"})
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+g["token"].(string) {
			send(403, map[string]any{"error": "not yours"})
			return
		}
		var in map[string]any
		_ = json.Unmarshal(b, &in)
		in["kind"], in["version"], in["token"] = kind, g["version"].(int)+1, g["token"]
		s.items[id] = in
		send(200, map[string]any{"id": id, "url": link(kind, id), "version": in["version"]})
	case r.Method == http.MethodDelete:
		if _, ok := s.items[id]; !ok {
			send(404, map[string]any{"error": "no such shared item"})
			return
		}
		delete(s.items, id)
		send(200, map[string]any{"deleted": true})
	case r.Method == http.MethodGet && id != "":
		g, ok := s.items[id]
		if !ok || g["kind"] != kind {
			send(404, map[string]any{"error": "no such shared item"})
			return
		}
		send(200, map[string]any{"id": id, "url": link(kind, id), "kind": kind, "title": g["title"], "public": g["public"], "version": g["version"], "item": g["item"]})
	case r.Method == http.MethodGet:
		out := []map[string]any{}
		for id, g := range s.items {
			if g["kind"] == kind && g["public"] == true {
				out = append(out, map[string]any{"id": id, "url": link(kind, id), "title": g["title"], "version": g["version"]})
			}
		}
		send(200, map[string]any{"items": out})
	default:
		send(404, map[string]any{"error": "no"})
	}
}

func (s *site) body(t *testing.T, key string) map[string]any {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var m map[string]any
	if err := json.Unmarshal(s.bodies[key], &m); err != nil {
		t.Fatalf("%s: %v (%q)", key, err, s.bodies[key])
	}
	return m
}

func addRule(t *testing.T, r library.Rule) {
	t.Helper()
	if _, err := library.SaveRule("", r); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = library.RemoveRules([]string{r.Name}) })
}

func fresh(t *testing.T) {
	t.Helper()
	os.Remove(path())
	t.Cleanup(func() { os.Remove(path()) })
}

// An answer to a share that doesn't read is said without the token in it:
// whoever has the token may change the item or take it down.
func TestUnreadShareSaysNoToken(t *testing.T) {
	fresh(t)
	const secret = "tok-of-this-share"
	odd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"id":"abcdefghijkl","url":"http://elsewhere.test/r/abcdefghijkl","token":%q,"version":1}`, secret)
	}))
	defer odd.Close()
	t.Setenv("MAGPIE_SHARE_SITE", odd.URL)
	addRule(t, library.Rule{Name: "testing", Body: "Run the tests first.", Agents: []string{"claude"}})
	_, err := Publish(context.Background(), Rules, "testing", Meta{Title: "Tests first", Public: true})
	if err == nil || !strings.Contains(err.Error(), "elsewhere.test") {
		t.Fatalf("an answer with another site's link: %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("the error says the share's token: %v", err)
	}
}

func TestPublishRuleThenUpdate(t *testing.T) {
	fresh(t)
	s := newSite(t)
	addRule(t, library.Rule{Name: "testing", Paths: []string{"src/**/*.ts"}, Body: "Run the tests first.", Agents: []string{"claude"}})
	ctx := context.Background()
	m, err := Publish(ctx, Rules, "testing", Meta{Title: " Tests first ", Author: "me", Public: true})
	if err != nil {
		t.Fatal(err)
	}
	if m.Token != "" || m.Version != 1 || !strings.HasSuffix(m.URL, "/r/"+m.ID) || m.Title != "Tests first" {
		t.Fatalf("published %+v", m)
	}
	sent := s.body(t, "POST /api/library/rules")
	it := sent["item"].(map[string]any)
	rule := it["rule"].(map[string]any)
	if it["magpie"] != "rule" || rule["name"] != "testing" || rule["body"] != "Run the tests first." || rule["paths"].([]any)[0] != "src/**/*.ts" {
		t.Fatalf("sent %v", sent)
	}
	// the agents it is given to stay here
	if _, ok := rule["agents"]; ok || strings.Contains(string(s.bodies["POST /api/library/rules"]), "claude") {
		t.Fatalf("the rule's agents went out: %s", s.bodies["POST /api/library/rules"])
	}
	st := Now()
	if got := st.Shared[Key(Rules, "testing")]; got.ID != m.ID || got.Token != "" {
		t.Fatalf("state %+v", st)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(path()); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("shared-library.json: %v %v", fi, err)
		}
	}
	// shared again: the next version at the same link, with its token
	if _, err := library.SaveRule("testing", library.Rule{Name: "testing", Body: "Run every test."}); err != nil {
		t.Fatal(err)
	}
	m2, err := Publish(ctx, Rules, "testing", Meta{Title: "Tests first", Public: true})
	if err != nil {
		t.Fatal(err)
	}
	if m2.ID != m.ID || m2.Version != 2 {
		t.Fatalf("updated %+v, first %+v", m2, m)
	}
	if b := s.body(t, "PUT /api/library/rules/"+m.ID); b["item"].(map[string]any)["rule"].(map[string]any)["body"] != "Run every test." {
		t.Fatalf("update sent %v", b)
	}
	if err := Unpublish(ctx, Rules, "testing"); err != nil {
		t.Fatal(err)
	}
	if len(Now().Shared) != 0 || !slices.Contains(s.asked, "DELETE /api/library/rules/"+m.ID) {
		t.Fatalf("after unpublish: %+v %v", Now(), s.asked)
	}
}

func TestPublishInstructions(t *testing.T) {
	fresh(t)
	s := newSite(t)
	id, _, err := library.AddSet("Work", "# Work\nUse Go.")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = library.SaveInstructions(library.InstructionsChange{Remove: id}) })
	if _, err := Publish(context.Background(), Instructions, id, Meta{Title: "Work", Public: true}); err != nil {
		t.Fatal(err)
	}
	it := s.body(t, "POST /api/library/instructions")["item"].(map[string]any)
	in := it["instructions"].(map[string]any)
	if it["magpie"] != "instructions" || in["name"] != "Work" || in["text"] != "# Work\nUse Go." {
		t.Fatalf("sent %v", it)
	}
	if _, has := in["subs"]; has {
		t.Fatalf("set without sub-rules sent subs: %v", in["subs"])
	}
}

// #10981: a set's sub-rules leave in their order with their text, and a
// secret in any sub-rule refuses the share before anything goes.
func TestPublishInstructionsWithSubs(t *testing.T) {
	fresh(t)
	s := newSite(t)
	id, _, err := library.AddSet("Pack", "# Pack\nSee [testing](guides/testing.md) and [style](style.md).")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = library.SaveInstructions(library.InstructionsChange{Remove: id}) })
	for _, sub := range []struct{ name, text string }{
		{"guides/testing.md", "Run go test -race."},
		{"style.md", "Keep functions short."},
		{"notes.md", ""},
	} {
		if _, err := library.SaveInstructions(library.InstructionsChange{SubAdd: &library.SubChange{Set: id, Name: sub.name, Text: sub.text}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Publish(context.Background(), Instructions, id, Meta{Title: "Pack", Public: true}); err != nil {
		t.Fatal(err)
	}
	it := s.body(t, "POST /api/library/instructions")["item"].(map[string]any)
	in := it["instructions"].(map[string]any)
	rawSubs, ok := in["subs"].([]any)
	if !ok || len(rawSubs) != 3 {
		t.Fatalf("sent subs = %#v, want 3 ordered sub-rules", in["subs"])
	}
	want := []struct{ name, text string }{
		{"guides/testing.md", "Run go test -race."},
		{"style.md", "Keep functions short."},
		{"notes.md", ""},
	}
	for i, w := range want {
		got, _ := rawSubs[i].(map[string]any)
		if got["name"] != w.name || got["text"] != w.text {
			t.Errorf("sub[%d] = %#v, want %+v", i, got, w)
		}
	}

	// A secret hidden inside a sub-rule must block Public and Publish too.
	secText := "Use GITHUB_TOKEN ghp_" + "0123456789abcdefghijABCDEFGHIJ0123"
	if _, err := library.SaveInstructions(library.InstructionsChange{SubTexts: map[string]map[string]*string{id: {"style.md": &secText}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Public(Instructions, id); !errors.Is(err, ErrSecret) {
		t.Fatalf("Public with secret in sub-rule = %v, want ErrSecret", err)
	}
}

// A rule holding what looks like a key is refused before anything goes.
func TestSecretNeverLeaves(t *testing.T) {
	fresh(t)
	s := newSite(t)
	addRule(t, library.Rule{Name: "deploy", Body: "Deploy with GITHUB_TOKEN ghp_" + "0123456789abcdefghijABCDEFGHIJ0123"})
	_, err := Publish(context.Background(), Rules, "deploy", Meta{Title: "Deploy", Public: true})
	if !errors.Is(err, ErrSecret) {
		t.Fatalf("err %v", err)
	}
	if len(s.asked) != 0 {
		t.Fatalf("asked %v", s.asked)
	}
	if _, err := Public(Rules, "deploy"); !errors.Is(err, ErrSecret) {
		t.Fatalf("Public: %v", err)
	}
}

func TestPublishTakenDownIsGone(t *testing.T) {
	fresh(t)
	s := newSite(t)
	addRule(t, library.Rule{Name: "style", Body: "Short names."})
	m, err := Publish(context.Background(), Rules, "style", Meta{Title: "Style"})
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	delete(s.items, m.ID)
	s.mu.Unlock()
	if _, err := Publish(context.Background(), Rules, "style", Meta{Title: "Style"}); !errors.Is(err, ErrGone) {
		t.Fatalf("err %v", err)
	}
	if len(Now().Shared) != 0 {
		t.Fatalf("still recorded: %+v", Now())
	}
}

// A rule renamed keeps its link; one removed sets it aside, so a new rule
// of the same name shares at a link of its own.
func TestRenameAndRemove(t *testing.T) {
	fresh(t)
	newSite(t)
	addRule(t, library.Rule{Name: "old", Body: "Be brief."})
	m, err := Publish(context.Background(), Rules, "old", Meta{Title: "Brief"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := library.SaveRule("old", library.Rule{Name: "new", Body: "Be brief."}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = library.RemoveRules([]string{"new"}) })
	if err := Renamed(Rules, "old", "new"); err != nil {
		t.Fatal(err)
	}
	if Now().Shared[Key(Rules, "new")].ID != m.ID {
		t.Fatalf("after rename: %+v", Now())
	}
	if _, err := library.RemoveRules([]string{"new"}); err != nil {
		t.Fatal(err)
	}
	if err := Forget(Rules, []string{"new"}); err != nil {
		t.Fatal(err)
	}
	addRule(t, library.Rule{Name: "new", Body: "Something else."})
	m2, err := Publish(context.Background(), Rules, "new", Meta{Title: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	if m2.ID == m.ID {
		t.Fatal("a new rule of a removed one's name updated its link")
	}
	mu.Lock()
	r, _ := read()
	mu.Unlock()
	if len(r.Retired) != 1 || r.Retired[0].ID != m.ID || r.Retired[0].Token == "" {
		t.Fatalf("retired %+v", r.Retired)
	}
}

// What is imported is marked in the market, and reported while it is
// still here; one removed is said to be gone.
func TestImportedListedAndReported(t *testing.T) {
	fresh(t)
	s := newSite(t)
	ctx := context.Background()
	addRule(t, library.Rule{Name: "shared", Body: "Write tests."})
	m, err := Publish(ctx, Rules, "shared", Meta{Title: "Tests", Public: true})
	if err != nil {
		t.Fatal(err)
	}
	p, err := Fetch(ctx, Rules, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Item.Rule == nil || p.Item.Rule.Body != "Write tests." || !p.Mine {
		t.Fatalf("fetched %+v", p)
	}
	if _, err := Fetch(ctx, Instructions, m.ID); !errors.Is(err, ErrGone) {
		t.Fatalf("a rule fetched as instructions: %v", err)
	}
	name, err := library.FreeRuleName("shared")
	if err != nil || name != "shared-2" {
		t.Fatalf("free name %q %v", name, err)
	}
	addRule(t, library.Rule{Name: name, Body: p.Item.Rule.Body})
	if err := Imported(Key(Rules, name), p); err != nil {
		t.Fatal(err)
	}
	if _, err := Like(ctx, strings.Repeat("a", 32), m.ID, true); err != nil {
		t.Fatal(err)
	}
	g, err := List(ctx, Rules, "top", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Items) != 1 || g.Items[0].Imported != Key(Rules, name) || !g.Items[0].Liked || !g.Items[0].Mine {
		t.Fatalf("listed %+v", g)
	}
	if err := Report(ctx, strings.Repeat("a", 32)); err != nil {
		t.Fatal(err)
	}
	if ids := s.body(t, "POST /api/library/report")["items"].([]any); len(ids) != 1 || ids[0] != m.ID {
		t.Fatalf("reported %v", ids)
	}
	if _, err := library.RemoveRules([]string{name}); err != nil {
		t.Fatal(err)
	}
	if err := Report(ctx, strings.Repeat("a", 32)); err != nil {
		t.Fatal(err)
	}
	if ids := s.body(t, "POST /api/library/report")["items"].([]any); len(ids) != 0 {
		t.Fatalf("a removed rule reported: %v", ids)
	}
}

func TestReportQuietWithNothingImported(t *testing.T) {
	fresh(t)
	s := newSite(t)
	if err := Report(context.Background(), strings.Repeat("a", 32)); err != nil {
		t.Fatal(err)
	}
	if len(s.asked) != 0 {
		t.Fatalf("asked %v", s.asked)
	}
}

func TestNoSiteSharesNothing(t *testing.T) {
	t.Setenv("MAGPIE_SHARE_SITE", "")
	if _, err := Publish(context.Background(), Rules, "x", Meta{Title: "x"}); !errors.Is(err, ErrOff) {
		t.Fatalf("err %v", err)
	}
	if _, err := List(context.Background(), Rules, "", "", 0); !errors.Is(err, ErrOff) {
		t.Fatalf("err %v", err)
	}
}

func TestLinkID(t *testing.T) {
	for in, want := range map[string]string{
		"https://usemagpie.ai/r/abcdefghijkl":         "rules abcdefghijkl",
		"usemagpie.ai/i/abcdefghijkl/":                "instructions abcdefghijkl",
		"magpie://rule?id=abcdefghijkl":               "rules abcdefghijkl",
		"magpie://instructions?id=abcdefghijkl":       "instructions abcdefghijkl",
		"https://usemagpie.ai/g/abcdefghijkl":         " ",
		"https://evil.example/r/abcdefghijkl":         " ",
		"magpie://rule?id=ABCDEFGHIJKL":               " ",
		"abcdefghijkl":                                " ",
		"https://usemagpie.ai/r/abcdefghijkl {extra}": " ",
	} {
		k, id := LinkID(in)
		if got := k + " " + id; got != want {
			t.Errorf("LinkID(%q) = %q, want %q", in, got, want)
		}
	}
}

// The market asks for each sort the site knows (top, hot, liked, new),
// and for top in place of any other.
func TestListAsksTheSortsTheSiteKnows(t *testing.T) {
	fresh(t)
	s := newSite(t)
	for _, sort := range []string{"top", "hot", "liked", "new", "", "nope"} {
		if _, err := List(context.Background(), Instructions, sort, "", 0); err != nil {
			t.Fatalf("%q: %v", sort, err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if want := []string{"top", "hot", "liked", "new", "top", "top"}; !slices.Equal(s.sorts, want) {
		t.Fatalf("asked %v, want %v", s.sorts, want)
	}
}
