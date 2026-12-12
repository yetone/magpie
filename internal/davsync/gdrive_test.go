package davsync

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/provider"
)

// fakeDrive is Google's token endpoint and as much of Drive v3 as magpie
// uses: files.list (q by parent, name and folder type, paged),
// files.get (metadata and alt=media), files.create (a folder's JSON and a
// multipart upload), files.update (uploadType=media), files.delete and
// about.get.
type fakeDrive struct {
	mu       sync.Mutex
	files    map[string]*fdFile
	next     int
	clock    time.Time
	access   map[string]bool // access tokens taken
	refresh  map[string]bool // refresh tokens taken; false: revoked
	issued   int             // access tokens issued by refresh
	pageSize int             // what a listing pages at, at most
	log      []string
	// codes the sign-in gave: code → the PKCE challenge it was asked with
	codes      map[string]string
	grantScope string
	// hooks
	fail        func(r *http.Request) (status int, reason string, ok bool)
	beforeServe func(r *http.Request) // before a request is answered
	sumFor      func(f *fdFile) string
	repeatToken bool
}

type fdFile struct {
	id, name, mime, parent string
	data                   []byte
	rev                    int
	created                time.Time
	trashed                bool
}

func (f *fdFile) json(d *fakeDrive) map[string]any {
	m := map[string]any{"id": f.id, "name": f.name, "mimeType": f.mime, "createdTime": f.created.UTC().Format("2006-01-02T15:04:05.000Z"), "trashed": f.trashed}
	if f.mime != gdriveFolderType {
		m["headRevisionId"] = "rev" + strconv.Itoa(f.rev)
		s := md5.Sum(f.data)
		m["md5Checksum"] = hex.EncodeToString(s[:])
		if d.sumFor != nil {
			m["md5Checksum"] = d.sumFor(f)
		}
	}
	return m
}

const (
	fakeRefresh      = "1//refresh-token-of-ada"
	testClientID     = "magpie-test.apps.googleusercontent.com"
	testClientSecret = "GOCSPX-test"
)

// newFakeDrive serves a fake Drive, with magpie's client set to it for
// the test.
func newFakeDrive(t *testing.T) (*fakeDrive, *httptest.Server) {
	f := &fakeDrive{files: map[string]*fdFile{}, clock: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		access: map[string]bool{}, refresh: map[string]bool{fakeRefresh: true}, pageSize: 1000, codes: map[string]string{},
		grantScope: gdriveScope}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	useDrive(t, srv.URL)
	return f, srv
}

// useDrive points magpie's Google client at base, the access tokens held
// forgotten after.
func useDrive(t *testing.T, base string) {
	oldID, oldSecret, oldAuth, oldToken, oldAPI := gdriveClientID, gdriveClientSecret, gdriveAuthURL, gdriveTokenURL, gdriveAPI
	gdriveClientID, gdriveClientSecret = testClientID, testClientSecret
	gdriveAuthURL, gdriveTokenURL, gdriveAPI = base+"/o/oauth2/v2/auth", base+"/token", base
	t.Cleanup(func() {
		gdriveClientID, gdriveClientSecret, gdriveAuthURL, gdriveTokenURL, gdriveAPI = oldID, oldSecret, oldAuth, oldToken, oldAPI
		gdriveTokens.Lock()
		clear(gdriveTokens.m)
		gdriveTokens.Unlock()
		gdriveFlows.Lock()
		clear(gdriveFlows.m)
		gdriveFlows.Unlock()
	})
	gdriveTokens.Lock()
	clear(gdriveTokens.m)
	gdriveTokens.Unlock()
}

func (d *fakeDrive) add(name, mimeType, parent string, data []byte) *fdFile {
	d.next++
	d.clock = d.clock.Add(time.Second)
	f := &fdFile{id: fmt.Sprintf("f%03d", d.next), name: name, mime: mimeType, parent: parent, data: data, rev: 1, created: d.clock}
	d.files[f.id] = f
	return f
}

// at is the live file at path from My Drive (folders, then the file);
// nil when there is none.
func (d *fakeDrive) at(path ...string) *fdFile {
	d.mu.Lock()
	defer d.mu.Unlock()
	parent := "root"
	var got *fdFile
	for _, name := range path {
		got = nil
		for _, f := range d.files {
			if f.parent == parent && f.name == name && !f.trashed && (got == nil || f.created.Before(got.created)) {
				got = f
			}
		}
		if got == nil {
			return nil
		}
		parent = got.id
	}
	return got
}

func (d *fakeDrive) live(parent, name string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, f := range d.files {
		if f.parent == parent && f.name == name && !f.trashed {
			n++
		}
	}
	return n
}

func (d *fakeDrive) driveErr(w http.ResponseWriter, status int, reason string) {
	w.Header().Set("Content-Type", "application/json")
	if status == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", "7")
	}
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": status, "message": "fake " + reason,
		"errors": []map[string]any{{"reason": reason, "domain": "global"}}}})
}

var (
	qParent = regexp.MustCompile(`'((?:\\.|[^'])*)' in parents`)
	qName   = regexp.MustCompile(`name = '((?:\\.|[^'])*)'`)
	qMime   = regexp.MustCompile(`mimeType (!?=) '((?:\\.|[^'])*)'`)
	unq     = strings.NewReplacer(`\'`, `'`, `\\`, `\`)
)

func (d *fakeDrive) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if d.beforeServe != nil {
		d.beforeServe(r)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	d.log = append(d.log, r.Method+" "+r.URL.Path)
	if r.URL.Path == "/token" {
		d.token(w, r, body)
		return
	}
	if !d.access[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")] {
		d.driveErr(w, http.StatusUnauthorized, "authError")
		return
	}
	if d.fail != nil {
		if status, reason, ok := d.fail(r); ok {
			d.driveErr(w, status, reason)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	id := ""
	if rest, ok := strings.CutPrefix(r.URL.Path, "/drive/v3/files/"); ok {
		id = rest
	} else if rest, ok := strings.CutPrefix(r.URL.Path, "/upload/drive/v3/files/"); ok {
		id = rest
	}
	f := d.files[id]
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/drive/v3/about":
		json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"emailAddress": "Ada@Example.com"}})
	case r.Method == http.MethodGet && r.URL.Path == "/drive/v3/files":
		d.list(w, r)
	case r.Method == http.MethodGet && id != "":
		if f == nil {
			d.driveErr(w, http.StatusNotFound, "notFound")
			return
		}
		if r.URL.Query().Get("alt") == "media" {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(f.data)
			return
		}
		json.NewEncoder(w).Encode(f.json(d))
	case r.Method == http.MethodPost && r.URL.Path == "/drive/v3/files":
		var m struct {
			Name     string   `json:"name"`
			Parents  []string `json:"parents"`
			MimeType string   `json:"mimeType"`
		}
		if json.Unmarshal(body, &m) != nil || len(m.Parents) != 1 || m.MimeType != gdriveFolderType {
			d.driveErr(w, http.StatusBadRequest, "badRequest")
			return
		}
		json.NewEncoder(w).Encode(d.add(m.Name, m.MimeType, m.Parents[0], nil).json(d))
	case r.Method == http.MethodPost && r.URL.Path == "/upload/drive/v3/files":
		mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mt != "multipart/related" || r.URL.Query().Get("uploadType") != "multipart" {
			d.driveErr(w, http.StatusBadRequest, "badContent")
			return
		}
		mr := multipart.NewReader(strings.NewReader(string(body)), params["boundary"])
		var m struct {
			Name     string   `json:"name"`
			Parents  []string `json:"parents"`
			MimeType string   `json:"mimeType"`
		}
		p, err := mr.NextPart()
		if err != nil || json.NewDecoder(p).Decode(&m) != nil || len(m.Parents) != 1 {
			d.driveErr(w, http.StatusBadRequest, "badMetadata")
			return
		}
		p, err = mr.NextPart()
		if err != nil {
			d.driveErr(w, http.StatusBadRequest, "badMedia")
			return
		}
		data, _ := io.ReadAll(p)
		d.log[len(d.log)-1] += " " + m.Name
		json.NewEncoder(w).Encode(d.add(m.Name, m.MimeType, m.Parents[0], data).json(d))
	case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/upload/") && r.URL.Query().Get("uploadType") == "media":
		if f == nil {
			d.driveErr(w, http.StatusNotFound, "notFound")
			return
		}
		f.data, f.rev = body, f.rev+1
		json.NewEncoder(w).Encode(f.json(d))
	case r.Method == http.MethodDelete && id != "":
		if f == nil {
			d.driveErr(w, http.StatusNotFound, "notFound")
			return
		}
		delete(d.files, id)
		w.WriteHeader(http.StatusNoContent)
	default:
		d.driveErr(w, http.StatusBadRequest, "unexpected "+r.Method+" "+r.URL.String())
	}
}

func (d *fakeDrive) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := q.Get("q")
	pm := qParent.FindStringSubmatch(query)
	if pm == nil || !strings.Contains(query, "trashed = false") || !strings.Contains(q.Get("fields"), "nextPageToken") {
		d.driveErr(w, http.StatusBadRequest, "invalidQuery")
		return
	}
	parent := unq.Replace(pm[1])
	var out []*fdFile
	for _, f := range d.files {
		if f.parent != parent || f.trashed {
			continue
		}
		if m := qName.FindStringSubmatch(query); m != nil && f.name != unq.Replace(m[1]) {
			continue
		}
		if m := qMime.FindStringSubmatch(query); m != nil && (m[1] == "=") != (f.mime == unq.Replace(m[2])) {
			continue
		}
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b *fdFile) int { return strings.Compare(a.id, b.id) }) // not by createdTime: magpie orders them itself
	size, _ := strconv.Atoi(q.Get("pageSize"))
	size = min(size, d.pageSize)
	start, _ := strconv.Atoi(q.Get("pageToken"))
	end := min(start+size, len(out))
	page := map[string]any{"files": []any{}}
	var fs []any
	for _, f := range out[min(start, len(out)):end] {
		fs = append(fs, f.json(d))
	}
	if fs != nil {
		page["files"] = fs
	}
	if end < len(out) {
		page["nextPageToken"] = strconv.Itoa(end)
		if d.repeatToken {
			page["nextPageToken"] = q.Get("pageToken") + "0"
			if start > 0 {
				page["nextPageToken"] = q.Get("pageToken")
			}
		}
	}
	json.NewEncoder(w).Encode(page)
}

func (d *fakeDrive) token(w http.ResponseWriter, r *http.Request, body []byte) {
	form, _ := url.ParseQuery(string(body))
	w.Header().Set("Content-Type", "application/json")
	if form.Get("client_id") != testClientID || form.Get("client_secret") != testClientSecret {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"invalid_client","error_description":"The OAuth client was not found."}`))
		return
	}
	switch form.Get("grant_type") {
	case "refresh_token":
		if !d.refresh[form.Get("refresh_token")] {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`))
			return
		}
		d.issued++
		tok := fmt.Sprintf("ya29.access-%d", d.issued)
		d.access[tok] = true
		json.NewEncoder(w).Encode(map[string]any{"access_token": tok, "expires_in": 3599, "token_type": "Bearer", "scope": gdriveScope})
	case "authorization_code":
		challenge, ok := d.codes[form.Get("code")]
		sum := sha256.Sum256([]byte(form.Get("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge || form.Get("redirect_uri") == "" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant","error_description":"Bad code or verifier."}`))
			return
		}
		delete(d.codes, form.Get("code"))
		d.issued++
		tok := fmt.Sprintf("ya29.access-%d", d.issued)
		d.access[tok] = true
		d.refresh["1//signed-in-refresh"] = true
		json.NewEncoder(w).Encode(map[string]any{"access_token": tok, "refresh_token": "1//signed-in-refresh", "expires_in": 3599, "scope": d.grantScope})
	default:
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":"unsupported_grant_type"}`))
	}
}

func (d *fakeDrive) remote(t *testing.T, address string) *gdrive {
	t.Helper()
	g, err := newGDrive(Config{URL: address, Password: fakeRefresh})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// The backup goes in My Drive/<folder>/magpie as a file Drive keeps, read
// back with its version, unchanged read as such, and written over in
// place, each write said to be blind (Drive checks no version).
func TestGDrivePut(t *testing.T) {
	d, _ := newFakeDrive(t)
	ctx := context.Background()
	g := d.remote(t, "gdrive://ada@example.com/Backups/it's here")

	data, v, err := g.get(ctx, version{})
	if err != nil || data != nil || v != (version{}) {
		t.Fatalf("none yet: %q %+v %v", data, v, err)
	}
	if d.at("Backups") != nil {
		t.Fatal("a read made a folder")
	}
	v1, err := g.put(ctx, []byte("one"), "")
	if err != nil || !v1.Blind || v1.ETag == "" {
		t.Fatalf("first write: %+v %v", v1, err)
	}
	f := d.at("Backups", "it's here", folder, file)
	if f == nil || string(f.data) != "one" {
		t.Fatalf("in Drive: %+v", f)
	}
	for _, p := range [][]string{{"Backups"}, {"Backups", "it's here"}, {"Backups", "it's here", folder}} {
		if dir := d.at(p...); dir == nil || dir.mime != gdriveFolderType {
			t.Fatalf("%v isn't a folder: %+v", p, dir)
		}
	}

	g = d.remote(t, "gdrive://ada@example.com/Backups/it's here") // another run
	data, v, err = g.get(ctx, version{})
	if err != nil || string(data) != "one" || v.ETag != v1.ETag {
		t.Fatalf("read: %q %+v %v", data, v, err)
	}
	n := len(d.log)
	if _, _, err := g.get(ctx, v); !errors.Is(err, errNotModified) {
		t.Fatalf("unchanged: %v", err)
	}
	if slices.ContainsFunc(d.log[n:], func(s string) bool { return strings.Contains(s, "/files/"+f.id) }) {
		t.Fatalf("unchanged, downloaded all the same: %v", d.log[n:])
	}
	v2, err := g.put(ctx, []byte("two"), v.ETag)
	if err != nil || !v2.Blind || v2.ETag == v.ETag {
		t.Fatalf("over it: %+v %v", v2, err)
	}
	if f2 := d.at("Backups", "it's here", folder, file); f2.id != f.id || string(f2.data) != "two" {
		t.Fatalf("not in place: %+v", f2)
	}
	if n := d.live(d.at("Backups", "it's here", folder).id, file); n != 1 {
		t.Fatalf("%d files", n)
	}
	// an empty file is a file, never none
	if _, err := g.put(ctx, nil, v2.ETag); err != nil {
		t.Fatal(err)
	}
	if data, _, err := g.get(ctx, version{}); err != nil || data == nil || len(data) != 0 {
		t.Fatalf("empty: %q %v", data, err)
	}
}

// A write over a version another computer replaced, or over a file since
// removed, or a first write where one is now, is errChanged, and nothing
// is written.
func TestGDriveChanged(t *testing.T) {
	d, _ := newFakeDrive(t)
	ctx := context.Background()
	g := d.remote(t, "gdrive://ada@example.com")
	v, err := g.put(ctx, []byte("one"), "")
	if err != nil {
		t.Fatal(err)
	}
	f := d.at(folder, file)
	d.mu.Lock()
	f.data, f.rev = []byte("theirs"), f.rev+1
	d.mu.Unlock()
	if _, err := g.put(ctx, []byte("mine"), v.ETag); !errors.Is(err, errChanged) {
		t.Fatalf("over theirs: %v", err)
	}
	if string(f.data) != "theirs" {
		t.Fatalf("written over: %q", f.data)
	}
	// the same revision, other content (Drive merging revisions): changed
	_, v, _ = g.get(ctx, version{})
	d.mu.Lock()
	f.data = []byte("merged")
	d.mu.Unlock()
	if _, err := g.put(ctx, []byte("mine"), v.ETag); !errors.Is(err, errChanged) {
		t.Fatalf("same revision, other content: %v", err)
	}
	if _, err := g.put(ctx, []byte("mine"), ""); !errors.Is(err, errChanged) {
		t.Fatalf("first write where one is: %v", err)
	}
	_, v, _ = g.get(ctx, version{})
	d.mu.Lock()
	delete(d.files, f.id)
	d.mu.Unlock()
	if _, err := g.put(ctx, []byte("mine"), v.ETag); !errors.Is(err, errChanged) {
		t.Fatalf("over one removed: %v", err)
	}
	// removed between the check and the write
	g.put(ctx, []byte("again"), "")
	_, v, _ = g.get(ctx, version{})
	d.beforeServe = func(r *http.Request) {
		if r.Method == http.MethodPatch {
			d.mu.Lock()
			delete(d.files, d.at2(folder, file))
			d.mu.Unlock()
		}
	}
	if _, err := g.put(ctx, []byte("mine"), v.ETag); !errors.Is(err, errChanged) {
		t.Fatalf("removed before the write: %v", err)
	}
}

// at2 is at's id, with d.mu held by the caller.
func (d *fakeDrive) at2(path ...string) string {
	parent := "root"
	for _, name := range path {
		var got *fdFile
		for _, f := range d.files {
			if f.parent == parent && f.name == name && (got == nil || f.created.Before(got.created)) {
				got = f
			}
		}
		if got == nil {
			return ""
		}
		parent = got.id
	}
	return parent
}

// Two computers' first writes at once both make a file: the one made
// first is the backup on both, and the other computer removes its own
// and is told errChanged. Twin folders resolve the same way.
func TestGDriveFirstWrites(t *testing.T) {
	d, _ := newFakeDrive(t)
	ctx := context.Background()
	g := d.remote(t, "gdrive://ada@example.com/shared")

	// the other computer's file lands, made earlier, while this one uploads
	var theirs *fdFile
	d.beforeServe = func(r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/upload/drive/v3/files" && theirs == nil {
			d.mu.Lock()
			dir := d.at2("shared", folder)
			theirs = d.add(file, "application/octet-stream", dir, []byte("theirs"))
			theirs.created = theirs.created.Add(-time.Hour)
			d.mu.Unlock()
		}
	}
	if _, err := g.put(ctx, []byte("mine"), ""); !errors.Is(err, errChanged) {
		t.Fatalf("lost the race: %v", err)
	}
	if f := d.at("shared", folder, file); f.id != theirs.id || d.live(d.at("shared", folder).id, file) != 1 {
		t.Fatalf("after: %+v, %d", f, d.live(d.at("shared", folder).id, file))
	}
	data, _, err := g.get(ctx, version{})
	if err != nil || string(data) != "theirs" {
		t.Fatalf("read: %q %v", data, err)
	}

	// made later than this one's: this one's is the backup, theirs is
	// left for them to remove, and every read takes this one's
	d2, _ := newFakeDrive(t)
	g = d2.remote(t, "gdrive://ada@example.com")
	var later *fdFile
	d2.beforeServe = func(r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/drive/v3/files" && later == nil && d2.at2(folder, file) != "" {
			d2.mu.Lock()
			later = d2.add(file, "application/octet-stream", d2.at2(folder), []byte("later"))
			later.created = later.created.Add(time.Hour)
			d2.mu.Unlock()
		}
	}
	v, err := g.put(ctx, []byte("mine"), "")
	if err != nil || later == nil {
		t.Fatalf("won the race: %v (twin %v)", err, later != nil)
	}
	data, v2, err := g.get(ctx, version{})
	if err != nil || string(data) != "mine" || v2.ETag != v.ETag {
		t.Fatalf("read the first made: %q %v", data, err)
	}

	// twin folders: a folder made here that has a twin made first is
	// removed, and the file goes in the twin
	d3, _ := newFakeDrive(t)
	g = d3.remote(t, "gdrive://ada@example.com")
	var twin *fdFile
	d3.beforeServe = func(r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/drive/v3/files" && twin == nil {
			d3.mu.Lock()
			twin = d3.add(folder, gdriveFolderType, "root", nil)
			twin.created = twin.created.Add(-time.Hour)
			d3.mu.Unlock()
		}
	}
	if _, err := g.put(ctx, []byte("mine"), ""); err != nil {
		t.Fatal(err)
	}
	if d3.live("root", folder) != 1 || d3.at(folder).id != twin.id || d3.at(folder, file) == nil {
		t.Fatalf("folders: %d, file in twin %v", d3.live("root", folder), d3.at(folder, file) != nil)
	}
}

// An access token is renewed from the refresh token when it ends, and
// once more when Drive refuses it; one per hour, not per request.
func TestGDriveTokenRefresh(t *testing.T) {
	d, _ := newFakeDrive(t)
	ctx := context.Background()
	g := d.remote(t, "gdrive://ada@example.com")
	if _, err := g.put(ctx, []byte("one"), ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.remote(t, "gdrive://ada@example.com").get(ctx, version{}); err != nil {
		t.Fatal(err)
	}
	if d.issued != 1 {
		t.Fatalf("%d access tokens for one sign-in", d.issued)
	}
	d.mu.Lock()
	clear(d.access) // every token held refused
	d.mu.Unlock()
	data, _, err := d.remote(t, "gdrive://ada@example.com").get(ctx, version{})
	if err != nil || string(data) != "one" || d.issued != 2 {
		t.Fatalf("after a refusal: %q %v, %d issued", data, err, d.issued)
	}
	// an expired one is renewed before it is sent
	gdriveTokens.Lock()
	for k, a := range gdriveTokens.m {
		a.expiry = time.Now().Add(10 * time.Second)
		gdriveTokens.m[k] = a
	}
	gdriveTokens.Unlock()
	n := len(d.log)
	if _, _, err := d.remote(t, "gdrive://ada@example.com").get(ctx, version{}); err != nil || d.issued != 3 {
		t.Fatalf("expiring: %v, %d issued", err, d.issued)
	}
	if slices.Contains(d.log[n:], "GET /drive/v3/files") && d.log[n] != "POST /token" {
		t.Fatalf("sent before renewing: %v", d.log[n:])
	}
	// refused again after renewing: said, not tried for ever
	d.fail = func(r *http.Request) (int, string, bool) { return http.StatusUnauthorized, "authError", true }
	_, _, err = d.remote(t, "gdrive://ada@example.com").get(ctx, version{})
	if err == nil || !strings.Contains(err.Error(), "sign in with Google again") {
		t.Fatalf("refused: %v", err)
	}
}

// A sign-in Google ended (revoked, expired, the password changed) is said
// as one to make again, and the token held for it forgotten.
func TestGDriveRevoked(t *testing.T) {
	d, _ := newFakeDrive(t)
	ctx := context.Background()
	if _, err := d.remote(t, "gdrive://ada@example.com").put(ctx, []byte("one"), ""); err != nil {
		t.Fatal(err)
	}
	d.mu.Lock()
	d.refresh[fakeRefresh] = false
	clear(d.access)
	d.mu.Unlock()
	_, _, err := d.remote(t, "gdrive://ada@example.com").get(ctx, version{})
	var out *errGDriveSignedOut
	if !errors.As(err, &out) || !strings.Contains(err.Error(), "ada@example.com") || !strings.Contains(err.Error(), "invalid_grant") ||
		!strings.Contains(err.Error(), "sign in with Google again") {
		t.Fatalf("revoked: %v", err)
	}
	gdriveTokens.Lock()
	n := len(gdriveTokens.m)
	gdriveTokens.Unlock()
	if n != 0 {
		t.Fatalf("%d tokens held after the sign-in ended", n)
	}
	// a client Google doesn't know is said as this build's, not the user's
	gdriveClientSecret = "wrong"
	_, _, err = d.remote(t, "gdrive://ada@example.com").get(ctx, version{})
	if err == nil || !strings.Contains(err.Error(), "invalid_client") || errors.As(err, &out) {
		t.Fatalf("bad client: %v", err)
	}
}

// Content that doesn't match the sum Drive lists for it (a write landing
// between the listing and the download) is read again; never the sum is
// an error, never half a file taken for the backup. A download that fails
// is an error, never "no file".
func TestGDriveHalfRead(t *testing.T) {
	d, _ := newFakeDrive(t)
	ctx := context.Background()
	g := d.remote(t, "gdrive://ada@example.com")
	if _, err := g.put(ctx, []byte("whole file"), ""); err != nil {
		t.Fatal(err)
	}
	reads := 0
	d.sumFor = func(f *fdFile) string {
		reads++
		if reads == 1 {
			return "d41d8cd98f00b204e9800998ecf8427e" // another write's
		}
		s := md5.Sum(f.data)
		return hex.EncodeToString(s[:])
	}
	data, _, err := g.get(ctx, version{})
	if err != nil || string(data) != "whole file" || reads < 2 {
		t.Fatalf("read again: %q %v (%d)", data, err, reads)
	}
	d.sumFor = func(*fdFile) string { return "d41d8cd98f00b204e9800998ecf8427e" }
	data, _, err = g.get(ctx, version{})
	if err == nil || data != nil || !strings.Contains(err.Error(), "changed each time") {
		t.Fatalf("never whole: %q %v", data, err)
	}
	d.sumFor = nil
	d.fail = func(r *http.Request) (int, string, bool) {
		if r.URL.Query().Get("alt") == "media" {
			return http.StatusInternalServerError, "backendError", true
		}
		return 0, "", false
	}
	data, _, err = g.get(ctx, version{})
	if err == nil || data != nil || !strings.Contains(err.Error(), "backendError") {
		t.Fatalf("unreadable: %q %v", data, err)
	}
	// a listing that doesn't parse is an error, not "none"
	d.fail = nil
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Write([]byte(`{"access_token":"x","expires_in":3600}`))
			return
		}
		w.Write([]byte(`{"files":[{"id":"f1","name":"magpie"`)) // cut short
	}))
	defer srv2.Close()
	useDrive(t, srv2.URL)
	data, _, err = d.remote(t, "gdrive://ada@example.com").get(ctx, version{})
	if err == nil || data != nil {
		t.Fatalf("cut-short listing: %q %v", data, err)
	}
}

// What Drive says went wrong, said as what to do.
func TestGDriveErrors(t *testing.T) {
	d, _ := newFakeDrive(t)
	ctx := context.Background()
	for _, tc := range []struct {
		status int
		reason string
		want   string
	}{
		{http.StatusTooManyRequests, "rateLimitExceeded", "limiting how often"},
		{http.StatusForbidden, "userRateLimitExceeded", "limiting how often"},
		{http.StatusForbidden, "rateLimitExceeded", "limiting how often"},
		{http.StatusServiceUnavailable, "backendError", "busy"},
		{http.StatusForbidden, "storageQuotaExceeded", "Google Drive of ada@example.com is full"},
		{http.StatusForbidden, "insufficientPermissions", "allow magpie to see and change the files it makes"},
		{http.StatusForbidden, "accessNotConfigured", "API is off"},
		{http.StatusForbidden, "domainPolicy", "administrator"},
	} {
		d.fail = func(*http.Request) (int, string, bool) { return tc.status, tc.reason, true }
		_, err := d.remote(t, "gdrive://ada@example.com").put(ctx, []byte("x"), "")
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%d %s: %v, want %q", tc.status, tc.reason, err, tc.want)
		}
		var rl *rateLimited
		if errors.As(err, &rl) != strings.Contains(tc.want, "limiting") && tc.status != http.StatusServiceUnavailable {
			t.Errorf("%d %s: rate-limited %v", tc.status, tc.reason, errors.As(err, &rl))
		}
		if tc.status == http.StatusTooManyRequests && (rl == nil || rl.after != 7*time.Second || rl.kind != "Google Drive") {
			t.Errorf("429: %+v", rl)
		}
	}
}

// Usage files are listed to the end of every page, or not at all: a
// listing cut short (a repeated page token) is an error, never part of
// the set, which shareWith would take as days removed.
func TestGDriveUsageListingMustFinish(t *testing.T) {
	d, _ := newFakeDrive(t)
	ctx := context.Background()
	g := d.remote(t, "gdrive://ada@example.com/sync")
	if got, err := g.list(ctx); err != nil || len(got) != 0 {
		t.Fatalf("none yet: %v %v", got, err)
	}
	if d.at("sync") != nil {
		t.Fatal("a listing made a folder")
	}
	var want []string
	for i := range 5 {
		name := fmt.Sprintf("2026-12-0%d.json", i+1)
		want = append(want, name)
		if err := g.write(ctx, name, []byte(name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.write(ctx, want[0], []byte("again")); err != nil {
		t.Fatal(err)
	}
	if n := d.live(d.at("sync", folder, usageFolder).id, want[0]); n != 1 {
		t.Fatalf("written twice: %d", n)
	}
	d.pageSize = 2
	g = d.remote(t, "gdrive://ada@example.com/sync")
	got, err := g.list(ctx)
	names := slices.Sorted(func(yield func(string) bool) {
		for k := range got {
			if !yield(k) {
				return
			}
		}
	})
	if err != nil || !slices.Equal(names, want) {
		t.Fatalf("listed: %v %v", names, err)
	}
	if b, err := g.read(ctx, want[0]); err != nil || string(b) != "again" {
		t.Fatalf("read: %q %v", b, err)
	}
	if err := g.remove(ctx, want[1]); err != nil || d.at("sync", folder, usageFolder, want[1]) != nil {
		t.Fatalf("removed: %v", err)
	}
	if err := g.remove(ctx, "gone.json"); err != nil {
		t.Fatalf("none to remove: %v", err)
	}
	if _, err := g.read(ctx, "gone.json"); err == nil {
		t.Fatal("read one that isn't there")
	}
	d.repeatToken = true
	if got, err := d.remote(t, "gdrive://ada@example.com/sync").list(ctx); err == nil || got != nil {
		t.Fatalf("repeated page token: %v %v", got, err)
	}
	d.repeatToken = false
	d.fail = func(r *http.Request) (int, string, bool) {
		if r.URL.Query().Get("pageToken") != "" {
			return http.StatusInternalServerError, "backendError", true
		}
		return 0, "", false
	}
	if got, err := d.remote(t, "gdrive://ada@example.com/sync").list(ctx); err == nil || got != nil {
		t.Fatalf("second page failed: %v %v", got, err)
	}
}

// signInBrowser is the browser on Google's page: it signs in and is sent
// back to magpie's loopback port with a code, or with error.
func signInBrowser(t *testing.T, d *fakeDrive, st GDriveSignIn, deny string) *http.Response {
	t.Helper()
	u, err := url.Parse(st.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	back, _ := url.Parse(q.Get("redirect_uri"))
	r := url.Values{"state": {q.Get("state")}}
	if deny != "" {
		r.Set("error", deny)
	} else {
		d.mu.Lock()
		d.codes["4/the-code"] = q.Get("code_challenge")
		d.mu.Unlock()
		r.Set("code", "4/the-code")
		r.Set("scope", d.grantScope)
	}
	back.RawQuery = r.Encode()
	res, err := http.Get(back.String())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// Signing in is Google's page in the browser, sent back to this computer
// with PKCE, for drive.file alone; the refresh token goes from the
// sign-in to sync.json and nowhere else: not to the page, not to the
// setup text.
func TestGDriveSignIn(t *testing.T) {
	d, _ := newFakeDrive(t)
	newComputer(t).use(t)
	st, err := StartGDriveSignIn()
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(st.URL)
	q := u.Query()
	if !strings.HasPrefix(st.URL, gdriveAuthURL+"?") || q.Get("scope") != "https://www.googleapis.com/auth/drive.file" ||
		q.Get("code_challenge_method") != "S256" || q.Get("access_type") != "offline" || q.Get("client_id") != gdriveClientID ||
		!strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") || q.Get("state") == "" || q.Get("client_secret") != "" {
		t.Fatalf("Google's page: %s", st.URL)
	}
	// a request without the sign-in's state is turned away, and the
	// sign-in goes on
	back, _ := url.Parse(q.Get("redirect_uri"))
	res, err := http.Get(back.String() + "?code=4/x&state=other")
	if err != nil || res.StatusCode != http.StatusBadRequest {
		t.Fatalf("another state: %v %v", res.StatusCode, err)
	}
	if s, _ := GDriveSignInStatus(st.ID); s.Done {
		t.Fatal("ended by another state")
	}
	if err := Configure(Config{URL: "gdrive:///Backups", GoogleSignIn: st.ID, Passphrase: "correct horse"}); err == nil || !strings.Contains(err.Error(), "isn't finished") {
		t.Fatalf("saved before the sign-in ended: %v", err)
	}
	res = signInBrowser(t, d, st, "")
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(page), "ada@example.com") {
		t.Fatalf("the page: %s", page)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := WaitGDriveSignIn(ctx, st.ID)
	if err != nil || !s.Done || s.Email != "ada@example.com" || s.Error != "" {
		t.Fatalf("status: %+v %v", s, err)
	}
	if b, _ := json.Marshal(s); strings.Contains(string(b), "refresh") {
		t.Fatalf("the token in the status: %s", b)
	}
	// a preview reads it without taking it
	if _, err := PreviewWith(ctx, Config{URL: "gdrive:///Backups", GoogleSignIn: st.ID, Passphrase: "correct horse"}); err != nil {
		t.Fatal(err)
	}
	if err := Configure(Config{URL: "gdrive:///Backups", GoogleSignIn: st.ID, Passphrase: "correct horse", Keys: true}); err != nil {
		t.Fatal(err)
	}
	c, _ := Load()
	if c.URL != "gdrive://ada@example.com/Backups" || c.Password != "1//signed-in-refresh" || c.GoogleSignIn != "" || c.Kind() != "Drive" {
		t.Fatalf("saved: %+v", c)
	}
	if b, _ := json.Marshal(Status()); strings.Contains(string(b), "signed-in-refresh") || !strings.Contains(string(b), `"kind":"drive"`) {
		t.Fatalf("the view: %s", b)
	}
	if _, ok := GDriveSignInStatus(st.ID); ok {
		t.Fatal("the sign-in is still held after it was saved")
	}
	if err := Now(ctx); err != nil {
		t.Fatal(err)
	}
	if v := Status(); v.Error != "" || v.Last.IsZero() || d.at("Backups", folder, file) == nil {
		t.Fatalf("synced: %+v", v)
	}
	text, err := SetupText()
	if err != nil {
		t.Fatal(err)
	}
	setup, err := OpenSetupText(text, "correct horse")
	if err != nil || setup.Password != "" || setup.URL != c.URL {
		t.Fatalf("the setup text: %+v %v", setup, err)
	}

	// cancelled on Google's page; Drive left unticked on it
	st, _ = StartGDriveSignIn()
	signInBrowser(t, d, st, "access_denied").Body.Close()
	if s, _ := WaitGDriveSignIn(ctx, st.ID); !s.Done || !strings.Contains(s.Error, "cancelled") || s.Email != "" {
		t.Fatalf("denied: %+v", s)
	}
	d.grantScope = "openid"
	st, _ = StartGDriveSignIn()
	signInBrowser(t, d, st, "").Body.Close()
	if s, _ := WaitGDriveSignIn(ctx, st.ID); !strings.Contains(s.Error, "tick the box") {
		t.Fatalf("no Drive: %+v", s)
	}
	if err := Configure(Config{URL: "gdrive:///", GoogleSignIn: st.ID, Passphrase: "correct horse"}); err == nil || !strings.Contains(err.Error(), "tick the box") {
		t.Fatalf("saved a sign-in without Drive: %v", err)
	}
	if c, _ := Load(); c.Password != "1//signed-in-refresh" {
		t.Fatalf("the saved sign-in replaced: %+v", c)
	}
	// cancelled here
	st, _ = StartGDriveSignIn()
	CancelGDriveSignIn(st.ID)
	if _, ok := GDriveSignInStatus(st.ID); ok {
		t.Fatal("held after it was cancelled")
	}
	// and its port on this computer closes
	cu, _ := url.Parse(st.URL)
	port := strings.TrimSuffix(strings.TrimPrefix(cu.Query().Get("redirect_uri"), "http://"), "/")
	for deadline := time.Now().Add(10 * time.Second); ; {
		conn, err := net.DialTimeout("tcp", port, time.Second)
		if err != nil {
			break
		}
		conn.Close()
		if time.Now().After(deadline) {
			t.Fatal("the sign-in's port is still open after it was cancelled")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The saved sign-in is used only with the Google account it was made with:
// another folder of the same account keeps it, another account asks for
// a sign-in; moving away and back keeps it with the Drive setup.
func TestConfigureGDriveSecret(t *testing.T) {
	newFakeDrive(t)
	newComputer(t).use(t)
	first := Config{URL: "gdrive://ada@example.com", Password: fakeRefresh, Passphrase: "correct horse"}
	if err := Configure(first); err != nil {
		t.Fatal(err)
	}
	if err := Configure(Config{URL: "gdrive://ADA@example.com/other folder"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := Load(); c.Password != fakeRefresh || c.URL != "gdrive://ada@example.com/other folder" {
		t.Fatalf("same account: %+v", c)
	}
	if kept, needed := SavedPassword(Config{URL: "gdrive://bob@example.com"}); kept || !needed {
		t.Fatalf("another account: kept %v needed %v", kept, needed)
	}
	if err := Configure(Config{URL: "gdrive://bob@example.com"}); err == nil || !strings.Contains(err.Error(), "sign in with Google as bob@example.com") {
		t.Fatalf("another account: %v", err)
	}
	// away to WebDAV and back: the Drive sign-in is kept beside it
	if err := Configure(Config{URL: "https://dav.example.com/dav/", User: "u", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	c, _ := Load()
	if s, ok := c.Kept("drive"); !ok || s.Password != fakeRefresh {
		t.Fatalf("kept: %+v %v", c.Servers, ok)
	}
	if v := Status(); v.Servers["drive"].URL != "gdrive://ada@example.com/other folder" || !v.Servers["drive"].PasswordSet {
		t.Fatalf("the kept view: %+v", v.Servers)
	}
	if err := Configure(Config{URL: "gdrive://ada@example.com/other folder"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := Load(); c.Password != fakeRefresh {
		t.Fatalf("back: %+v", c)
	}
	Off()
	for _, tc := range []struct {
		c    Config
		want string
	}{
		{Config{URL: "gdrive://ada@example.com", Passphrase: "p"}, "needs a sign-in with Google"},
		{Config{URL: "gdrive:///folder", Password: fakeRefresh, Passphrase: "p"}, "not a Google Drive address"},
		{Config{URL: "gdrive://ada@example.com", Password: fakeRefresh, Passphrase: fakeRefresh}, "of its own"},
		{Config{URL: "gdrive://ada@example.com", GoogleSignIn: "nope", Passphrase: "p"}, "sign in with Google again"},
	} {
		err := Configure(tc.c)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v, want %q", tc.c, err, tc.want)
		}
	}
}

// Without magpie's Google client (a build without it) Drive isn't
// offered: Settings is told so, and nothing reaches Google.
func TestGDriveUnavailable(t *testing.T) {
	newComputer(t).use(t)
	useDrive(t, "http://127.0.0.1:1")
	gdriveClientID, gdriveClientSecret = "", ""
	if GDriveAvailable() || Status().Drive {
		t.Fatal("offered without a client")
	}
	if _, err := StartGDriveSignIn(); !errors.Is(err, errNoGDrive) {
		t.Fatalf("sign-in: %v", err)
	}
	if err := Configure(Config{URL: "gdrive://ada@example.com", Password: "x", Passphrase: "p"}); !errors.Is(err, errNoGDrive) {
		t.Fatalf("configured: %v", err)
	}
	if _, err := os.Stat(path("sync.json")); !os.IsNotExist(err) {
		t.Fatalf("sync.json: %v", err)
	}
	gdriveClientID, gdriveClientSecret = "id", "secret"
	if !GDriveAvailable() || !Status().Drive {
		t.Fatal("not offered with a client")
	}
}

// Two computers syncing through one Drive: the second takes the first's
// setup, and a write by another computer between a read and a write is
// merged with, not lost: the next sync reads the blind write back.
func TestGDriveSync(t *testing.T) {
	d, _ := newFakeDrive(t)
	ctx := context.Background()
	cfg := Config{URL: "gdrive://ada@example.com/magpie sync", Password: fakeRefresh, Passphrase: "correct horse", Keys: true, Agents: true}
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "sk-plain-key-1"})
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if err := Now(ctx); err != nil {
		t.Fatal(err)
	}
	f := d.at("magpie sync", folder, file)
	if f == nil || strings.Contains(string(f.data), "sk-plain-key-1") {
		t.Fatalf("in Drive: %+v", f)
	}
	if in, err := backup.Open(f.data, "correct horse"); err != nil || in.Providers[0].Key != "sk-plain-key-1" {
		t.Fatalf("opened: %v", err)
	}

	b.use(t)
	provider.Save(provider.Provider{ID: "mine", Name: "Mine", Chat: "https://x/v1", Key: "kb"})
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if err := Now(ctx); err != nil {
		t.Fatal(err)
	}
	if got := ids(); !slices.Equal(got, []string{"deepseek=sk-plain-key-1"}) {
		t.Fatalf("b's providers: %v", got)
	}

	// another computer writes between b's check and its write
	other, _ := backup.Collect(true, "")
	other.Providers = append(other.Providers, provider.Provider{ID: "two", Name: "Two", Chat: "https://y/v1", Key: "k"})
	other.Created = time.Now().Add(-time.Minute)
	raced, _ := backup.Seal(other, "correct horse")
	done := false
	d.beforeServe = func(r *http.Request) {
		if r.Method == http.MethodPatch && !done {
			done = true
			d.mu.Lock()
			f.data, f.rev = raced, f.rev+1
			d.mu.Unlock()
		}
	}
	provider.Save(provider.Provider{ID: "three", Name: "Three", Chat: "https://z/v1", Key: "k"})
	if err := Now(ctx); err != nil {
		t.Fatal(err)
	}
	if !done {
		t.Fatal("no write")
	}
	// b's write went over the other's; the next sync reads it back and
	// sees the other's lost
	if err := Now(ctx); err != nil {
		t.Fatal(err)
	}
	remote, err := backup.Open(d.at("magpie sync", folder, file).data, "correct horse")
	if err != nil || !slices.ContainsFunc(remote.Providers, func(p provider.Provider) bool { return p.ID == "three" }) {
		t.Fatalf("after the race: %v %+v", err, remote.Providers)
	}
}
