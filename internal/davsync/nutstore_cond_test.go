package davsync

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// nutstoreCondDAV answers as crispinzhao measured 坚果云 (Nutstore) on a
// real account (#4927, 2026-11-03): a GET sent with If-None-Match, of a
// file over about 10 MB, is answered 403 — with the file's own ETag or a
// made-up one — while the same GET without it is 200, and a smaller file is
// answered 304 as it should be. PROPFIND (Depth 0 and 1), PUT, MKCOL, HEAD
// and DELETE all work. limit stands for the 10 MB, so the test needn't
// move that much. headETag: a HEAD says the file's ETag; without it, only
// PROPFIND's getetag says it, without quotes, as 坚果云's If-Match
// suggests its ETags are. deny: every read is refused, as for an account
// that really may not.
type nutstoreCondDAV struct {
	*fakeDAV
	limit    int
	headETag bool
	deny     bool
	// refused are the conditional GETs answered 403, heads the HEADs,
	// props the PROPFINDs of the file
	refused, heads, props int
}

func newNutstoreCondDAV(headETag bool) *nutstoreCondDAV {
	return &nutstoreCondDAV{
		fakeDAV: &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}, cond: true, putETag: true, nutstore: true},
		limit:   64, headETag: headETag,
	}
}

func (n *nutstoreCondDAV) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if u, p, ok := r.BasicAuth(); !ok || u != "me" || p != "pw" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	n.mu.Lock()
	body, there := n.files[r.URL.Path]
	etag := n.etags[r.URL.Path]
	dir := n.dirs[strings.TrimSuffix(r.URL.Path, "/")]
	switch {
	case r.Method == http.MethodGet && n.deny:
		n.mu.Unlock()
		w.WriteHeader(http.StatusForbidden)
		return
	case r.Method == http.MethodGet && r.Header.Get("If-None-Match") != "" && there && len(body) > n.limit:
		n.refused++
		n.mu.Unlock()
		w.WriteHeader(http.StatusForbidden)
		return
	case r.Method == http.MethodHead:
		n.heads++
		n.mu.Unlock()
		if !there {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if n.headETag {
			w.Header().Set("ETag", etag)
		}
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusOK)
		return
	case r.Method == "PROPFIND" && r.Header.Get("Depth") == "0" && (there || dir):
		if there {
			n.props++
		}
		n.mu.Unlock()
		w.Header().Set("Content-Type", "text/xml; charset=UTF-8")
		w.WriteHeader(http.StatusMultiStatus)
		prop := `<d:resourcetype><d:collection/></d:resourcetype>`
		if there {
			prop = fmt.Sprintf(`<d:resourcetype/><d:getcontentlength>%d</d:getcontentlength><d:getetag>%s</d:getetag>`, len(body), strings.Trim(etag, `"`))
		}
		fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><d:multistatus xmlns:d="DAV:"><d:response><d:href>%s</d:href><d:propstat><d:prop>%s</d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`, r.URL.Path, prop)
		return
	case r.Method == "PROPFIND":
		n.mu.Unlock()
		w.WriteHeader(http.StatusNotFound)
		return
	}
	n.mu.Unlock()
	n.fakeDAV.ServeHTTP(w, r)
}

// 坚果云 (Nutstore) refuses a conditional read of a backup over about
// 10 MB with 403, so every sync after the first failed as "the WebDAV
// server doesn't let this account change files in /dav/magpie" though the
// account may (#4927; gandli on X). The read is asked again without the
// condition, once, and whether the file changed is asked of a HEAD — or of
// PROPFIND, when a HEAD says no ETag — from then on: an unchanged file
// costs a request, not a 48 MB download each sync, and a changed one is
// read once.
func TestSyncNutstoreRefusesConditionalRead(t *testing.T) {
	for _, c := range []struct {
		name     string
		headETag bool
	}{{"head-etag", true}, {"propfind-etag", false}} {
		t.Run(c.name, func(t *testing.T) {
			fake := newNutstoreCondDAV(c.headETag)
			srv := httptest.NewServer(fake)
			defer srv.Close()
			ctx := context.Background()
			cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true}
			a, b := newComputer(t), newComputer(t)
			a.use(t)
			provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k1"})
			if err := Configure(cfg); err != nil {
				t.Fatal(err)
			}
			if err := Now(ctx); err != nil {
				t.Fatalf("a's first sync: %v", err)
			}
			if n := len(fake.files["/dav/magpie/magpie.magpie-backup"]); n <= fake.limit {
				t.Fatalf("the backup is %d bytes, not over the fake's %d: the test tests nothing", n, fake.limit)
			}

			// the sync after the first reads with the ETag, is refused, and
			// reads again without it
			if err := Now(ctx); err != nil {
				t.Fatalf("the sync after the first: %v", err)
			}
			if fake.refused != 1 || fake.full != 1 {
				t.Fatalf("%d conditional reads refused, %d full reads: want the one refused, and one read without the condition", fake.refused, fake.full)
			}

			// from here no condition is sent, and nothing unchanged is read
			heads, puts := fake.heads, fake.puts
			for range 3 {
				if err := Now(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if fake.refused != 1 || fake.full != 1 || fake.puts != puts || fake.heads != heads+3 {
				t.Fatalf("unchanged: %d more refused, %d more full reads, %d writes, %d HEADs: want a HEAD each and nothing else", fake.refused-1, fake.full-1, fake.puts-puts, fake.heads-heads)
			}
			if !c.headETag && fake.props == 0 {
				t.Fatal("a HEAD without an ETag, and PROPFIND never asked")
			}

			// b joins and adds one: a reads the changed file once, and has it
			b.use(t)
			if err := Configure(cfg); err != nil {
				t.Fatal(err)
			}
			if err := Now(ctx); err != nil {
				t.Fatal(err)
			}
			provider.Save(provider.Provider{ID: "kimi", Name: "Kimi", Chat: "https://api.moonshot.cn/v1", Key: "k2"})
			if err := Now(ctx); err != nil {
				t.Fatal(err)
			}
			a.use(t)
			full := fake.full
			if err := Now(ctx); err != nil {
				t.Fatal(err)
			}
			if fake.full != full+1 {
				t.Fatalf("changed on the server: %d full reads, want 1", fake.full-full)
			}
			if got := ids(); !slices.Equal(got, []string{"deepseek=k1", "kimi=k2"}) {
				t.Fatalf("a after b's change: %v", got)
			}
		})
	}
}

// A read refused without the condition too is the account's: it is said as
// the 403 it is, not taken for the file unchanged by a HEAD that goes
// through.
func TestDAVReadRefusedWithoutCondition(t *testing.T) {
	fake := newNutstoreCondDAV(true)
	srv := httptest.NewServer(fake)
	defer srv.Close()
	d, err := newDAV(Config{URL: srv.URL + "/dav/", User: "me", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := d.put(ctx, []byte(strings.Repeat("x", 100)), ""); err != nil {
		t.Fatal(err)
	}
	etag := fake.etags["/dav/magpie/magpie.magpie-backup"]
	fake.deny = true
	_, _, err = d.get(ctx, version{ETag: etag})
	if err == nil || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("a read refused with and without the condition: %v", err)
	}
	if fake.heads != 1 { // the write's check
		t.Fatalf("%d HEADs: a read refused outright was asked of a HEAD and taken for unchanged", fake.heads)
	}
}
