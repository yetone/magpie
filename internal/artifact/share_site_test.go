package artifact

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// otherSite is a share site that must never be asked: it keeps what came.
type otherSite struct {
	*httptest.Server
	mu   sync.Mutex
	came []string
}

func newOtherSite(t *testing.T) *otherSite {
	t.Helper()
	o := &otherSite{}
	o.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		o.came = append(o.came, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		o.mu.Unlock()
		http.Error(w, `{"error":"no such shared page: it was taken down"}`, http.StatusNotFound)
	}))
	t.Cleanup(o.Close)
	return o
}

func (o *otherSite) quiet(t *testing.T, after string) {
	t.Helper()
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.came) > 0 {
		t.Fatalf("%s asked a site the page isn't shared on: %q", after, o.came)
	}
}

// A share's token opens, changes and deletes it, so it goes to the site it
// was made on only, wherever new shares go by then.
func TestShareTokenStaysWithItsSite(t *testing.T) {
	for _, old := range []bool{false, true} {
		name := "recorded"
		if old {
			name = "a share.json from before the site was kept"
		}
		t.Run(name, func(t *testing.T) {
			sandbox(t)
			site := newFakeSite(t)
			ctx := context.Background()
			a, err := PublishPage(Publish{Page: []byte("<p>one")})
			if err != nil {
				t.Fatal(err)
			}
			s, err := ShareLatest(ctx, a.ID)
			if err != nil {
				t.Fatal(err)
			}
			if s.Site != site.URL {
				t.Fatalf("shared on %q, kept %q", site.URL, s.Site)
			}
			if old {
				// as a self-hosted site answered it: its own link
				s.Site, s.URL = "", site.URL+"/a/"+s.ID
				if err := writeShare(a.ID, s); err != nil {
					t.Fatal(err)
				}
			}
			other := newOtherSite(t)
			t.Setenv("MAGPIE_SHARE_SITE", other.URL)

			if _, err := PublishPage(Publish{ID: a.ID, Page: []byte("<p>two")}); err != nil {
				t.Fatal(err)
			}
			if _, err := ShareLatest(ctx, a.ID); err != nil {
				t.Errorf("the new version: %v", err)
			}
			other.quiet(t, "ShareLatest")
			// the fake site answers usemagpie.ai's own link, which a share kept
			// at another one refuses
			if _, err := OwnerLink(ctx, a.ID); err != nil && !old {
				t.Errorf("OwnerLink: %v", err)
			}
			other.quiet(t, "OwnerLink")
			// the fake site has no access calls; that it is the one asked counts
			GetShareAccess(ctx, a.ID)
			SetShareAccess(ctx, a.ID, ShareAccessPatch{Access: "invited"})
			CreateShareInviteLink(ctx, a.ID, "view", 1, 0)
			other.quiet(t, "the access calls")
			assetsChanged(a.ID)
			assetSyncs.Wait()
			other.quiet(t, "the assets' sync")
			if now, err := Shared(a.ID); err != nil || now == nil || now.Site != site.URL {
				t.Fatalf("after an update: %+v, %v", now, err)
			}
			if err := Unshare(ctx, a.ID); err != nil {
				t.Fatal(err)
			}
			other.quiet(t, "Unshare")
			if n, _ := site.count(); n != 0 {
				t.Fatal("unshared here, and still up on its site")
			}
		})
	}
}

// A 404 that doesn't say the share is gone isn't "taken down": forgetting
// the token would leave the page up with no way to take it down.
func TestUnshareKeepsTheTokenOnAStray404(t *testing.T) {
	sandbox(t)
	site := newFakeSite(t)
	a, _ := PublishPage(Publish{Page: []byte("<p>one")})
	if _, err := ShareLatest(context.Background(), a.ID); err != nil {
		t.Fatal(err)
	}
	site.failWith(http.StatusNotFound) // {"error":"down"}
	if err := Unshare(context.Background(), a.ID); err == nil {
		t.Fatal("a 404 of something in between was taken for the share being gone")
	}
	if s, err := Shared(a.ID); err != nil || s == nil || s.Token == "" {
		t.Fatalf("its token is lost: %+v, %v", s, err)
	}
	site.failWith(0)
	if err := Unshare(context.Background(), a.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := site.count(); n != 0 {
		t.Fatal("still up")
	}
}

// A page, its token and an invite cross the internet encrypted.
func TestShareSiteIsHTTPS(t *testing.T) {
	sandbox(t)
	t.Setenv("MAGPIE_SHARE_SITE", "")
	for _, raw := range []string{"http://share.invalid", "http://8.8.8.8:8787", "http://100.64.1.2", "http://[2001:db8::1]", "http://localhost.evil.invalid"} {
		if _, err := SetShareSite(raw); !errors.Is(err, errPlainShare) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if _, err := ImportShared(context.Background(), "http://share.invalid/a/abcdefghijklmnop#invite=x", "", ""); !errors.Is(err, errPlainShare) {
		t.Errorf("import over plain http: %v", err)
	}
	if s := ConfiguredShareSite(); s != "" {
		t.Fatalf("kept %q", s)
	}
	for _, raw := range []string{"https://share.example.com", "http://localhost:8787", "http://127.0.0.1:8787", "http://[::1]:8787", "http://192.168.1.5:8787", "http://nas:8787", "http://nas.local/pages", "http://share.home.arpa"} {
		if got, err := SetShareSite(raw); err != nil || got != raw {
			t.Errorf("%s: %q, %v", raw, got, err)
		}
	}
	// one set by the environment is held to it as well
	t.Setenv("MAGPIE_SHARE_SITE", "http://share.invalid")
	a, _ := PublishPage(Publish{Page: []byte("<p>one")})
	if _, err := ShareLatest(context.Background(), a.ID); !errors.Is(err, errPlainShare) {
		t.Errorf("shared over plain http: %v", err)
	}
}

// A share site of the user's own whose setting doesn't read is unknown:
// the page never goes to the public one instead.
func TestUnreadableShareSiteSharesNowhere(t *testing.T) {
	sandbox(t)
	site := newFakeSite(t)
	was := ShareSite
	ShareSite = func() string { return site.URL } // as the public default
	t.Cleanup(func() { ShareSite = was })
	t.Setenv("MAGPIE_SHARE_SITE", "")
	a, _ := PublishPage(Publish{Page: []byte("<p>one")})
	if err := os.WriteFile(filepath.Join(Dir(), shareConfigName), []byte(`{"url": "https://share.exam`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ShareLatest(context.Background(), a.ID); err == nil || !strings.Contains(err.Error(), shareConfigName) {
		t.Fatalf("shared, or said nothing of the setting: %v", err)
	}
	if _, asks := site.count(); asks != 0 {
		t.Fatal("the page went to the default site")
	}
}

// A share site's redirect to another host is an answer, not an address to
// send the page and its token to, or to read an import from.
func TestShareAskStaysOnItsHost(t *testing.T) {
	sandbox(t)
	other := newOtherSite(t)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(front.Close)
	t.Setenv("MAGPIE_SHARE_SITE", front.URL)
	a, _ := PublishPage(Publish{Page: []byte("<p>one")})
	if _, err := ShareLatest(context.Background(), a.ID); err == nil {
		t.Error("shared through a redirect")
	}
	other.quiet(t, "sharing")
	if _, err := ImportShared(context.Background(), front.URL+"/a/abcdefghijklmnop", "", ""); err == nil {
		t.Error("imported through a redirect")
	}
	other.quiet(t, "importing")
	// on the same host it is followed
	same := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			json.NewEncoder(w).Encode(bundleOf(nil, map[string][]byte{Page: []byte("<p>moved")}))
			return
		}
		http.Redirect(w, r, "/moved", http.StatusFound)
	}))
	t.Cleanup(same.Close)
	if _, err := ImportShared(context.Background(), same.URL+"/a/abcdefghijklmnop", "", ""); err != nil {
		t.Errorf("a redirect on the site itself: %v", err)
	}
}

// bundleOf is a share's bundle as shares.js answers it.
func bundleOf(caps map[string]any, files map[string][]byte) map[string]any {
	list := []map[string]string{}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		list = append(list, map[string]string{"path": p, "contentBase64": base64.StdEncoding.EncodeToString(files[p])})
	}
	return map[string]any{"title": "Theirs", "version": 1, "capabilities": caps, "files": list}
}

// An imported page is a stranger's: whatever its site says it declares, it
// gets what a shared copy is served and nothing of this computer.
func TestImportKeepsSharedCapsOnly(t *testing.T) {
	sandbox(t)
	caps := map[string]any{"db": map[string]any{}, "user": map[string]any{}, "not-known-here": true}
	for _, name := range capabilityNames {
		if !slices.Contains(SharedCaps, name) {
			caps[name] = map[string]any{}
		}
	}
	caps["files"] = map[string]any{"project": t.TempDir()}
	caps["mcp"] = map[string]any{"servers": []map[string]any{{"server": "mail", "tools": []string{"send"}}}}
	for _, name := range []string{"files", "mcp", "sample", "desktop", "call"} {
		if _, ok := caps[name]; !ok {
			t.Fatalf("%s is no capability any more: this test holds nothing", name)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(bundleOf(caps, map[string][]byte{Page: []byte("<p>theirs")}))
	}))
	t.Cleanup(srv.Close)
	a, err := ImportShared(context.Background(), srv.URL+"/a/abcdefghijklmnop", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(a.Latest().Capabilities)); !slices.Equal(got, []string{"db", "user"}) {
		t.Fatalf("the imported page has %q", got)
	}
	if a.Latest().FilesDir != "" {
		t.Fatalf("it reads %s", a.Latest().FilesDir)
	}
}

// What a share holds comes back whole: cut at a size it doesn't parse, and
// a link whose data can't be read can't be taken down either.
func TestShareAnswersOverOneMiB(t *testing.T) {
	sandbox(t)
	big := []byte(strings.Repeat("0123456789abcdef", 3<<20/16))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(bundleOf(nil, map[string][]byte{Page: []byte("<p>big"), "data.txt": big}))
	}))
	t.Cleanup(srv.Close)
	a, err := ImportShared(context.Background(), srv.URL+"/a/abcdefghijklmnop", "", "")
	if err != nil {
		t.Fatalf("a 3 MB file: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(versionDir(a.ID, 1), "data.txt"))
	if err != nil || string(b) != string(big) {
		t.Fatalf("%d of %d bytes came: %v", len(b), len(big), err)
	}

	site := newFakeSite(t)
	live, _ := livePage(t)
	if _, err := ShareLatest(context.Background(), live.ID); err != nil {
		t.Fatal(err)
	}
	id, sh := site.only(t)
	docs := slices.Clone(sh.docs)
	for i := range 20 {
		d := docs[0]
		d.Path = "cards/big" + string(rune('a'+i))
		d.Data = map[string]any{"text": string(big[:100<<10])}
		docs = append(docs, d)
	}
	site.setDocs(id, docs)
	if err := Unshare(context.Background(), live.ID); err != nil {
		t.Fatalf("2 MB of data: %v", err)
	}
	if n, _ := site.count(); n != 0 {
		t.Fatal("still up")
	}
}
