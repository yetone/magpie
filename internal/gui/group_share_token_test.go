package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/groupshare"
	"github.com/yetone/magpie/internal/provider"
)

// tokenSite is usemagpie.ai with one group shared at sharedID, as
// site/groups.js answers its author's requests.
type tokenSite struct {
	*httptest.Server
	version int
	share   map[string]any
	urls    []string
}

func (s *tokenSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.urls = append(s.urls, r.URL.String())
	send := func(code int, v map[string]any) {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	mine := r.Header.Get("Authorization") == "Bearer "+carriedToken
	page := func(v map[string]any) map[string]any {
		for k, x := range s.share {
			if k != "base" {
				v[k] = x
			}
		}
		v["id"], v["url"], v["version"] = sharedID, s.URL+"/g/"+sharedID, s.version
		return v
	}
	switch {
	case r.Method == http.MethodPost:
		_ = json.NewDecoder(r.Body).Decode(&s.share)
		s.version = 1
		send(201, page(map[string]any{"token": carriedToken}))
	case r.Method == http.MethodGet && r.URL.Path == "/api/groups":
		list := []any{}
		if s.share != nil {
			list = append(list, map[string]any{"id": sharedID, "version": s.version})
		}
		send(200, map[string]any{"groups": list})
	case s.share == nil:
		send(404, map[string]any{"error": "gone"})
	case r.Method == http.MethodGet:
		send(200, page(map[string]any{"yours": mine}))
	case !mine:
		send(403, map[string]any{"error": "not yours"})
	case r.Method == http.MethodDelete:
		s.share = nil
		send(200, map[string]any{"deleted": true})
	default:
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		if b, ok := in["base"].(float64); ok && int(b) != s.version {
			send(409, map[string]any{"error": "newer", "version": s.version})
			return
		}
		s.share, s.version = in, s.version+1
		send(200, page(map[string]any{}))
	}
}

// carriedToken is as long as the site's own; no credential anyone issued.
var carriedToken = strings.Repeat("gui-canary-", 4)[:43]

// The page's half of managing a share from another computer (NG_shiyu on
// X): the token is answered to "token" alone and never kept by a browser;
// pasted into Import on the other computer it previews the share, and
// Manage here takes the share over with a group of the user's or one
// added; each computer is then told what the other did, and an update
// never goes over one of the other's unasked. Set to it, a computer takes
// the other's versions by itself.
func TestShareManagedFromAnotherComputer(t *testing.T) {
	site := &tokenSite{}
	site.Server = httptest.NewServer(site)
	t.Cleanup(site.Close)
	t.Setenv("MAGPIE_SHARE_SITE", site.URL)
	envs := []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "APPDATA"}
	computer := func() (use func()) {
		at := map[string]string{}
		for _, k := range envs {
			at[k] = t.TempDir()
		}
		at["USERPROFILE"] = at["HOME"]
		return func() {
			for k, v := range at {
				t.Setenv(k, v)
			}
		}
	}
	mux := http.NewServeMux()
	groupRoutes(mux)
	raw := func(action string, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/groups/"+action, strings.NewReader(string(b))))
		if action != "token" && strings.Contains(w.Body.String(), carriedToken) {
			t.Fatalf("%s answers the page the share's token", action)
		}
		return w
	}
	do := func(action string, body map[string]any, out any) string {
		t.Helper()
		w := raw(action, body)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", action, w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
		return w.Body.String()
	}
	i18n, err := os.ReadFile("assets/i18n.js")
	if err != nil {
		t.Fatal(err)
	}
	refused := func(action string, body map[string]any, code, group string) {
		t.Helper()
		before, was := len(provider.Groups()), mustJSON(groupshare.Shared())
		w := raw(action, body)
		var out struct{ Code, Said, Group string }
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if len(provider.Groups()) != before || mustJSON(groupshare.Shared()) != was {
			t.Fatalf("%s refused, and something changed", action)
		}
		if w.Code == 200 || out.Code != code || out.Group != group {
			t.Fatalf("%s: %d %s, want %s", action, w.Code, w.Body, code)
		}
		if code == "" {
			return // no answer the page asks for
		}
		if n := strings.Count(string(i18n), "\n    "+mustJSON(out.Said)+": "); n != 5 {
			t.Errorf("%q is said in %d of the 5 languages", out.Said, n)
		}
	}
	setUp := func(use func(), groups ...string) {
		t.Helper()
		use()
		if err := provider.Save(provider.Provider{ID: "a", Name: "a", Key: "sk-k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
			t.Fatal(err)
		}
		for _, id := range groups {
			if err := provider.SaveGroup(provider.Group{ID: id, Name: strings.ToUpper(id), Members: []string{"a/m1", "a/m2"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
		}
	}
	meta := map[string]any{"title": "Duo", "public": true}
	mac, vps := computer(), computer()

	setUp(mac, "duo")
	var st groupsJSON
	do("publish", map[string]any{"id": "duo", "meta": meta}, &st)
	w := raw("token", map[string]any{"id": "duo"})
	var tok struct{ Token string }
	_ = json.Unmarshal(w.Body.Bytes(), &tok)
	if w.Code != 200 || tok.Token != "mgs_"+sharedID+"_"+carriedToken || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("the token to carry: %d, Cache-Control %q", w.Code, w.Header().Get("Cache-Control"))
	}
	if w := raw("token", map[string]any{"id": "none"}); w.Code == 200 {
		t.Fatal("a group that isn't shared has a token")
	}
	refused("preview", map[string]any{"text": tok.Token}, "share_here", "DUO")

	setUp(vps, "other")
	refused("preview", map[string]any{"text": tok.Token[:50]}, "share_token", "")
	refused("preview", map[string]any{"text": "mgs_" + sharedID + "_" + strings.Repeat("x", 43)}, "share_token", "")
	refused("import", map[string]any{"text": tok.Token}, "", "")
	var pv previewJSON
	do("preview", map[string]any{"text": tok.Token}, &pv)
	if !pv.Manage || pv.Into != "" || pv.Text != "" || pv.Source == nil || pv.Source.ID != sharedID || len(pv.Plan.Members) != 2 || len(provider.Groups()) != 1 {
		t.Fatalf("the token previewed: %+v", pv)
	}
	st = groupsJSON{}
	do("manage", map[string]any{"text": tok.Token}, &st)
	if st.Imported == nil || st.Published == nil || len(provider.Groups()) != 2 || st.Links[st.Imported.ID].ID != sharedID || len(st.From) != 0 {
		t.Fatalf("added from the share: %+v, links %+v, from %+v", st.Imported, st.Links, st.From)
	}
	gid := st.Imported.ID
	refused("manage", map[string]any{"text": tok.Token, "into": "other"}, "share_here", st.Imported.Name)
	do("publish", map[string]any{"id": gid, "meta": map[string]any{"title": "Duo there", "public": true}}, &st)
	if site.version != 2 {
		t.Fatalf("updated from the other computer: version %d", site.version)
	}

	mac()
	var seen struct {
		Status groupshare.Status
		Groups *groupsJSON
	}
	if do("status", map[string]any{"id": "duo"}, &seen); seen.Status.Newer != 2 || seen.Groups != nil {
		t.Fatalf("the first computer's status: %+v", seen)
	}
	refused("publish", map[string]any{"id": "duo", "meta": meta}, "share_newer", "")
	do("publish", map[string]any{"id": "duo", "meta": meta, "over": 2}, &st)
	if site.version != 3 {
		t.Fatalf("Replace with mine: version %d", site.version)
	}

	vps()
	if do("status", map[string]any{"id": gid}, &seen); seen.Status.Newer != 3 {
		t.Fatalf("the other's status: %+v", seen)
	}

	// told to, the first computer takes the other's versions by itself:
	// the one that waits at once, a later one as its page asks for updates;
	// an editor open meanwhile saves over neither
	order := func(gid string, members ...string) {
		t.Helper()
		var g groupsJSON
		do("save", map[string]any{"id": gid, "from": gid, "name": "DUO", "members": members, "routing": provider.Ordered}, &g)
	}
	has := func(what string, st *groupsJSON, version int, first string) {
		t.Helper()
		g, _, ok := provider.FindGroup(provider.GroupPrefix + "duo")
		if st == nil || !ok || g.Members[0] != first || st.Links["duo"].Version != version {
			t.Fatalf("%s: %+v, page %+v", what, g.Members, st)
		}
	}
	order(gid, "a/m2", "a/m1")
	do("publish", map[string]any{"id": gid, "meta": meta, "over": 3}, &st)
	mac()
	do("status", map[string]any{"id": "duo"}, &seen)
	do("updates", nil, &struct{}{})
	if st = groupsState(); st.Links["duo"].Auto {
		t.Fatal("a share takes newer versions by itself unasked")
	}
	has("a newer version nobody took", &st, 3, "a/m1")
	st = groupsJSON{}
	do("auto", map[string]any{"id": "duo", "on": true}, &st)
	has("the one that waited", &st, 4, "a/m2")
	vps()
	order(gid, "a/m1", "a/m2")
	do("publish", map[string]any{"id": gid, "meta": meta}, &st)
	mac()
	do("status", map[string]any{"id": "duo"}, &seen)
	var ups struct {
		Updates map[string]groupshare.Update
		Groups  *groupsJSON
	}
	do("updates", nil, &ups)
	has("one shared later", ups.Groups, 5, "a/m1")
	if len(ups.Updates) != 0 {
		t.Fatalf("one taken still waits: %+v", ups.Updates)
	}
	st = groupsJSON{}
	do("save", map[string]any{"id": "duo", "from": "duo", "sharedAt": 4, "name": "DUO", "members": []string{"a/m2", "a/m1"}, "routing": provider.Ordered}, &st)
	has("saved from an editor opened at version 4", &st, 4, "a/m2")
	refused("publish", map[string]any{"id": "duo", "meta": meta}, "share_newer", "")
	st = groupsJSON{}
	do("auto", map[string]any{"id": "duo", "on": false}, &st)
	if st.Links["duo"].Auto {
		t.Fatal("still on")
	}
	refused("auto", map[string]any{"id": "none", "on": true}, "", "")

	vps()
	do("unpublish", map[string]any{"id": gid}, &st)

	mac()
	if do("status", map[string]any{"id": "duo"}, &seen); !seen.Status.Gone || seen.Groups == nil || len(seen.Groups.Links) != 0 || len(seen.Groups.Groups) != 1 {
		t.Fatalf("stopped on the other computer: %+v", seen)
	}
	for _, u := range site.urls {
		if strings.Contains(u, carriedToken) {
			t.Fatal("the token is in an address")
		}
	}
}
