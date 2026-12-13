package davsync

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/provider"
)

// azuriteKey is the emulator's account key, which Microsoft publishes
// (https://learn.microsoft.com/azure/storage/common/storage-use-azurite):
// no real account's.
const azuriteKey = "Eby8vdM02xNOcqFlqUwJPLlmEtlCDXJ1OUzFT50uSRZ6IFsuFq2UVErCz4I6tq/K1SZFPTOtr/KBHBeksoGMGw=="

// fakeAzure is the Blob service of one storage account, addressed as the
// emulator's is (http://host/<account>/<container>/<blob>), keeping one
// container's blobs in memory. It takes a SAS token (sas, when set) or
// the account key: a Shared Key signature is signed again from what
// arrived, so a header or path changed on the way fails. Put Blob's
// conditions are Azure's: 412 ConditionNotMet for If-Match, 409
// BlobAlreadyExists for If-None-Match: *.
type fakeAzure struct {
	mu        sync.Mutex
	account   string
	key       []byte
	sas       string // the token every request carries instead, when set
	container string
	blobs     map[string][]byte
	etags     map[string]string
	types     map[string]string // each blob's Content-Type
	n         int               // etags given
	page      int               // blobs a listing page holds; 0 is 5000
	log       []string          // each blob request: method, and the condition sent
	onWrite   func()            // runs once, at the next PUT, before it is answered
	refuse    func(r *http.Request) (status int, code, detail string)
	lists     int
}

func newFakeAzure(t *testing.T) (*fakeAzure, *httptest.Server) {
	key, _ := base64.StdEncoding.DecodeString(azuriteKey)
	f := &fakeAzure{account: "devstoreaccount1", key: key, container: "magpie-sync",
		blobs: map[string][]byte{}, etags: map[string]string{}, types: map[string]string{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeAzure) fail(w http.ResponseWriter, status int, code, detail string) {
	w.Header().Set("Content-Type", "application/xml")
	w.Header().Set("x-ms-error-code", code)
	w.WriteHeader(status)
	fmt.Fprintf(w, "\ufeff<?xml version=\"1.0\" encoding=\"utf-8\"?><Error><Code>%s</Code><Message>%s\nRequestId:0f5e\nTime:2026-12-04T00:00:00.0000000Z</Message>", code, code+" said")
	if detail != "" {
		fmt.Fprintf(w, "<AuthenticationErrorDetail>%s</AuthenticationErrorDetail>", detail)
	}
	io.WriteString(w, "</Error>")
}

// authorized is whether r carries the SAS token, or the account key's
// signature over what arrived.
func (f *fakeAzure) authorized(r *http.Request, body []byte) bool {
	if r.Header.Get("x-ms-version") == "" {
		return false
	}
	if f.sas != "" {
		want, _ := url.ParseQuery(f.sas)
		return r.Header.Get("Authorization") == "" && r.URL.Query().Get("sig") == want.Get("sig")
	}
	at, err := time.Parse(http.TimeFormat, r.Header.Get("x-ms-date"))
	if err != nil || time.Since(at).Abs() > 15*time.Minute {
		return false
	}
	return r.Header.Get("Authorization") == "SharedKey "+f.account+":"+sharedKeySignature(sharedKeyString(r, f.account, int64(len(body))), f.key)
}

func (f *fakeAzure) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	if !f.authorized(r, body) {
		f.fail(w, http.StatusForbidden, "AuthenticationFailed", "The MAC signature found in the HTTP request is not the same as any computed signature.")
		return
	}
	if f.refuse != nil {
		if status, code, detail := f.refuse(r); status != 0 {
			f.fail(w, status, code, detail)
			return
		}
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/"+f.account+"/")
	container, name, _ := strings.Cut(rest, "/")
	if !ok || container != f.container {
		f.fail(w, http.StatusNotFound, "ContainerNotFound", "")
		return
	}
	q := r.URL.Query()
	if name == "" {
		if r.Method == http.MethodGet && q.Get("restype") == "container" && q.Get("comp") == "list" {
			f.list(w, q.Get("prefix"), q.Get("marker"))
			return
		}
		f.fail(w, http.StatusBadRequest, "InvalidQueryParameterValue", "")
		return
	}
	cond := r.Header.Get("If-Match")
	if v := r.Header.Get("If-None-Match"); v != "" {
		cond = "none:" + v
	}
	f.log = append(f.log, strings.TrimSpace(r.Method+" "+cond))
	switch r.Method {
	case http.MethodGet:
		b, ok := f.blobs[name]
		if !ok {
			f.fail(w, http.StatusNotFound, "BlobNotFound", "")
			return
		}
		w.Header().Set("ETag", f.etags[name])
		if r.Header.Get("If-None-Match") == f.etags[name] {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", f.types[name])
		w.Write(b)
	case http.MethodPut:
		if f.onWrite != nil {
			f.onWrite()
			f.onWrite = nil
		}
		if r.Header.Get("x-ms-blob-type") != "BlockBlob" {
			f.fail(w, http.StatusBadRequest, "MissingRequiredHeader", "")
			return
		}
		_, there := f.blobs[name]
		if r.Header.Get("If-None-Match") == "*" && there {
			f.fail(w, http.StatusConflict, "BlobAlreadyExists", "")
			return
		}
		if m := r.Header.Get("If-Match"); m != "" && m != f.etags[name] {
			f.fail(w, http.StatusPreconditionFailed, "ConditionNotMet", "")
			return
		}
		f.store(name, body)
		f.types[name] = r.Header.Get("Content-Type")
		w.Header().Set("ETag", f.etags[name])
		w.WriteHeader(http.StatusCreated)
	case http.MethodDelete:
		if _, ok := f.blobs[name]; !ok {
			f.fail(w, http.StatusNotFound, "BlobNotFound", "")
			return
		}
		delete(f.blobs, name)
		delete(f.etags, name)
		w.WriteHeader(http.StatusAccepted)
	default:
		f.fail(w, http.StatusMethodNotAllowed, "UnsupportedHttpVerb", "")
	}
}

func (f *fakeAzure) store(name string, b []byte) {
	f.n++
	f.blobs[name], f.etags[name] = b, fmt.Sprintf(`"0x8DC%011X"`, f.n)
}

// list answers List Blobs from marker, a page at a time, as Azure does:
// NextMarker names the page after.
func (f *fakeAzure) list(w http.ResponseWriter, prefix, marker string) {
	f.lists++
	var names []string
	for k := range f.blobs {
		if strings.HasPrefix(k, prefix) && k >= marker {
			names = append(names, k)
		}
	}
	slices.Sort(names)
	page := f.page
	if page == 0 {
		page = 5000
	}
	next := ""
	if len(names) > page {
		next, names = names[page], names[:page]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\ufeff<?xml version=\"1.0\" encoding=\"utf-8\"?><EnumerationResults ServiceEndpoint=\"http://x/\" ContainerName=\"%s\"><Prefix>%s</Prefix><Blobs>", f.container, prefix)
	for _, k := range names {
		fmt.Fprintf(&b, "<Blob><Name>%s</Name><Properties><Etag>%s</Etag><Content-Length>%d</Content-Length><BlobType>BlockBlob</BlobType></Properties></Blob>", k, f.etags[k], len(f.blobs[k]))
	}
	fmt.Fprintf(&b, "</Blobs><NextMarker>%s</NextMarker></EnumerationResults>", next)
	w.Header().Set("Content-Type", "application/xml")
	io.WriteString(w, b.String())
}

// containerURL is the container's address as the portal gives it, with
// prefix after it.
func (f *fakeAzure) containerURL(srv *httptest.Server, prefix string) string {
	return srv.URL + "/" + f.account + "/" + f.container + "/" + prefix
}

func (f *fakeAzure) config(srv *httptest.Server) Config {
	return Config{Container: f.containerURL(srv, "team%20x+y"), Password: azuriteKey, Passphrase: "correct horse", Keys: true, Agents: true}
}

// Shared Key's string to sign is Microsoft's own, from the examples in
// https://learn.microsoft.com/rest/api/storageservices/authorize-with-shared-key
// (version 2015-02-21 and later: a zero Content-Length is empty, Date is
// empty when x-ms-date is sent, the query's names lowercased and sorted,
// several values joined), and the emulator's resource names its account
// twice. The signatures are HMAC-SHA256 with the emulator's published key,
// worked out apart from this code with openssl.
func TestAzureSharedKeyVectors(t *testing.T) {
	key, _ := base64.StdEncoding.DecodeString(azuriteKey)
	at := "Fri, 26 Jun 2015 23:39:12 GMT"
	req := func(method, raw string, h map[string]string) *http.Request {
		r, err := http.NewRequest(method, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("x-ms-date", at)
		r.Header.Set("x-ms-version", "2015-02-21")
		for k, v := range h {
			r.Header.Set(k, v)
		}
		return r
	}
	for _, tc := range []struct {
		name   string
		r      *http.Request
		length int64
		want   string
		sig    string
	}{
		{"Get Container Metadata, the doc's", req("GET", "https://myaccount.blob.core.windows.net/mycontainer?restype=container&comp=metadata&timeout=20", nil), 0,
			"GET\n\n\n\n\n\n\n\n\n\n\n\nx-ms-date:Fri, 26 Jun 2015 23:39:12 GMT\nx-ms-version:2015-02-21\n/myaccount/mycontainer\ncomp:metadata\nrestype:container\ntimeout:20",
			"1u9lui2jDxj0+fpbHjQ5m5NnastJRSYM+PSmfi8TXx4="},
		{"Create Container, the doc's", req("PUT", "https://myaccount.blob.core.windows.net/mycontainer?restype=container&timeout=30", nil), 0,
			"PUT\n\n\n\n\n\n\n\n\n\n\n\nx-ms-date:Fri, 26 Jun 2015 23:39:12 GMT\nx-ms-version:2015-02-21\n/myaccount/mycontainer\nrestype:container\ntimeout:30", ""},
		{"List Blobs, several values, the doc's", req("GET", "https://myaccount.blob.core.windows.net/mycontainer?restype=container&comp=list&include=snapshots&include=metadata&include=uncommittedblobs", nil), 0,
			"GET\n\n\n\n\n\n\n\n\n\n\n\nx-ms-date:Fri, 26 Jun 2015 23:39:12 GMT\nx-ms-version:2015-02-21\n/myaccount/mycontainer\ncomp:list\ninclude:metadata,snapshots,uncommittedblobs\nrestype:container", ""},
		{"Put Blob to the emulator", req("PUT", "http://127.0.0.1:10000/devstoreaccount1/mycontainer/my%20blob.txt", map[string]string{"Content-Type": "text/plain", "x-ms-blob-type": "BlockBlob"}), 11,
			"PUT\n\n\n11\n\ntext/plain\n\n\n\n\n\n\nx-ms-blob-type:BlockBlob\nx-ms-date:Fri, 26 Jun 2015 23:39:12 GMT\nx-ms-version:2015-02-21\n/devstoreaccount1/devstoreaccount1/mycontainer/my%20blob.txt",
			"+LNL6O2H4LeeCy3eeeHzAAd5MiRerp/zHcH7raCHWYA="},
	} {
		account := "myaccount"
		if strings.Contains(tc.r.URL.Host, "127.0.0.1") {
			account = "devstoreaccount1"
		}
		got := sharedKeyString(tc.r, account, tc.length)
		if got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
		if tc.sig != "" {
			if s := sharedKeySignature(got, key); s != tc.sig {
				t.Errorf("%s: signature %s, want %s", tc.name, s, tc.sig)
			}
		}
	}
}

// The container's address as the Azure portal gives it is read into the
// address sync keeps, the endpoint when it isn't the account's own and
// the SAS token after ?; anything else is said before a secret is typed.
func TestParseAzureContainer(t *testing.T) {
	for _, tc := range []struct {
		in, address, endpoint, sas, err string
	}{
		{in: "https://myacct.blob.core.windows.net/backups", address: "azure://myacct/backups"},
		{in: "https://MyAcct.blob.core.windows.net/backups/home/laptop/", address: "azure://myacct/backups/home/laptop"},
		{in: "https://myacct.blob.core.windows.net/backups?sp=racwdl&st=2026-12-01T00:00:00Z&se=2027-12-01T00:00:00Z&spr=https&sv=2022-11-02&sr=c&sig=abc%2Bdef%3D",
			address: "azure://myacct/backups", sas: "sp=racwdl&st=2026-12-01T00:00:00Z&se=2027-12-01T00:00:00Z&spr=https&sv=2022-11-02&sr=c&sig=abc%2Bdef%3D"},
		{in: "https://myacct.blob.core.chinacloudapi.cn/backups", address: "azure://myacct/backups", endpoint: "https://myacct.blob.core.chinacloudapi.cn"},
		{in: "https://myacct.privatelink.blob.core.windows.net/backups", address: "azure://myacct/backups", endpoint: "https://myacct.privatelink.blob.core.windows.net"},
		{in: "http://127.0.0.1:10000/devstoreaccount1/backups/p", address: "azure://devstoreaccount1/backups/p", endpoint: "http://127.0.0.1:10000/devstoreaccount1"},
		{in: "http://azurite:10000/devstoreaccount1/backups", address: "azure://devstoreaccount1/backups", endpoint: "http://azurite:10000/devstoreaccount1"},
		{in: "https://myacct.blob.core.windows.net/", err: "add the container's name"},
		{in: "https://myacct.blob.core.windows.net/?sv=2022-11-02&ss=b&srt=sco&sp=rwdlac&sig=x", err: "add the container's name"},
		{in: "https://myacct.blob.core.windows.net/Backups", err: "isn't a container's name"},
		{in: "https://myacct.file.core.windows.net/share", err: "isn't a container's address"},
		{in: "https://example.com/backups", err: "isn't a container's address"},
		{in: "s3://bucket", err: "isn't a container's address"},
		{in: "https://a.blob.core.windows.net/backups", err: "isn't a container's address"}, // too short an account
	} {
		address, endpoint, sas, err := ParseAzureContainer(tc.in)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s: %v, want %q", tc.in, err, tc.err)
			}
			continue
		}
		if err != nil || address != tc.address || endpoint != tc.endpoint || sas != tc.sas {
			t.Errorf("%s: %q %q %q %v", tc.in, address, endpoint, sas, err)
		}
		// and back as the form shows it
		if got := (Config{URL: address, Endpoint: endpoint}).AzureContainerURL(); !strings.EqualFold(strings.TrimSuffix(strings.Split(tc.in, "?")[0], "/"), got) {
			t.Errorf("%s: shown as %s", tc.in, got)
		}
	}
}

// The backup goes to <prefix>/magpie/magpie.magpie-backup in the container,
// sealed, read back by a second computer, and a write from another
// computer in between is caught by Put Blob's If-Match — with the account
// key, and with a SAS token.
func TestAzureSync(t *testing.T) {
	for _, auth := range []string{"shared key", "sas"} {
		t.Run(auth, func(t *testing.T) {
			f, srv := newFakeAzure(t)
			cfg := f.config(srv)
			if auth == "sas" {
				f.sas = "sv=2022-11-02&sr=c&sp=racwdl&se=2099-01-01T00:00:00Z&sig=c2lnbmVk%2Bc2FzPQ%3D%3D"
				cfg.Container += "?" + f.sas // the whole SAS URL, pasted
				cfg.Password = ""
			}
			ctx := context.Background()
			const name = "team x+y/magpie/magpie.magpie-backup"

			a, b := newComputer(t), newComputer(t)
			a.use(t)
			provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "sk-plain-key-1"})
			if err := Configure(cfg); err != nil {
				t.Fatal(err)
			}
			c, _ := Load()
			if c.URL != "azure://devstoreaccount1/magpie-sync/team x+y" || c.Endpoint != srv.URL+"/devstoreaccount1" || c.Container != "" || c.User != "" {
				t.Fatalf("saved: %+v", c)
			}
			if auth == "sas" && c.Password != f.sas {
				t.Fatalf("the SAS token saved: %q", c.Password)
			}
			if err := Now(ctx); err != nil {
				t.Fatal(err)
			}
			v := Status()
			if v.Error != "" || v.Last.IsZero() || v.Kind != "azure" || v.Container != srv.URL+"/devstoreaccount1/magpie-sync/team x+y" || v.AccountKey != (auth == "shared key") {
				t.Fatalf("a: %+v", v)
			}
			up := f.blobs[name]
			if len(up) == 0 || strings.Contains(string(up), "deepseek") || strings.Contains(string(up), "sk-plain-key-1") {
				t.Fatalf("in the container: %q", up)
			}
			if in, err := backup.Open(up, "correct horse"); err != nil || in.Providers[0].Key != "sk-plain-key-1" {
				t.Fatalf("opened: %v %+v", err, in.Providers)
			}
			if f.log[len(f.log)-1] != "PUT none:*" {
				t.Fatalf("the first write: %v", f.log)
			}
			// unchanged on the server: asked for with its ETag, and 304
			if err := Now(ctx); err != nil {
				t.Fatal(err)
			}
			if got := f.log[len(f.log)-1]; got != "GET "+"none:"+f.etags[name] {
				t.Fatalf("read again: %v", f.log)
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

			// another computer writes between b's read and its write
			other, _ := backup.Collect(true, "")
			other.Providers = append(other.Providers, provider.Provider{ID: "two", Name: "Two", Chat: "https://y/v1", Key: "k"})
			other.Created = time.Now().Add(-time.Minute)
			raced, _ := backup.Seal(other, "correct horse")
			f.onWrite = func() { f.store(name, raced) }
			provider.Save(provider.Provider{ID: "three", Name: "Three", Chat: "https://z/v1", Key: "k"})
			if err := Now(ctx); err != nil {
				t.Fatal(err)
			}
			// each added a provider of its own: both stay, here and there
			remote, err := backup.Open(f.blobs[name], "correct horse")
			if err != nil || !hasProviders(remote, "two", "three") {
				t.Fatalf("after the race: %v %+v", err, remote.Providers)
			}
			if got := ids(); !slices.Contains(got, "two=k") || !slices.Contains(got, "three=k") {
				t.Fatalf("the other's write went unseen: %v", got)
			}
		})
	}
}

// Put Blob's own conditions stand for errChanged: 409 BlobAlreadyExists
// for a first write where one is, 412 ConditionNotMet for a stale ETag.
func TestAzurePut(t *testing.T) {
	newComputer(t).use(t)
	f, srv := newFakeAzure(t)
	c, err := f.config(srv).fromContainer()
	if err != nil {
		t.Fatal(err)
	}
	a, err := newAzure(c)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if data, _, err := a.get(ctx, version{}); data != nil || err != nil {
		t.Fatalf("none yet: %q %v", data, err)
	}
	v, err := a.put(ctx, []byte("one"), "")
	if err != nil || v.ETag == "" {
		t.Fatalf("first: %+v %v", v, err)
	}
	if _, err := a.put(ctx, []byte("two"), ""); !errors.Is(err, errChanged) {
		t.Fatalf("a first write over one: %v", err)
	}
	if _, err := a.put(ctx, []byte("two"), `"0x8DCSTALE"`); !errors.Is(err, errChanged) {
		t.Fatalf("a stale ETag: %v", err)
	}
	if _, _, err := a.get(ctx, v); !errors.Is(err, errNotModified) {
		t.Fatalf("unchanged: %v", err)
	}
	if _, err := a.put(ctx, []byte("two"), v.ETag); err != nil {
		t.Fatal(err)
	}
	if data, _, err := a.get(ctx, v); string(data) != "two" || err != nil {
		t.Fatalf("changed: %q %v", data, err)
	}
}

// Azure's refusals are said as what to do about them; a busy service is
// a rate limit, which sync waits out.
func TestAzureErrors(t *testing.T) {
	newComputer(t).use(t)
	f, srv := newFakeAzure(t)
	c, _ := f.config(srv).fromContainer()
	a, _ := newAzure(c)
	ctx := context.Background()
	for _, tc := range []struct {
		status       int
		code, detail string
		want         string
	}{
		{403, "AuthenticationFailed", "Signed expiry time [Mon, 01 Dec 2025 00:00:00 GMT] must be after signed start time", "SAS token has expired"},
		{403, "AuthenticationFailed", "Signature not valid in the specified time frame: Start [..] - Expiry [..] - Current [..]", "SAS token has expired"},
		{403, "AuthenticationFailed", "Request date header too old: 'Fri, 26 Jun 2015 23:39:12 GMT'", "clock is off"},
		{403, "AuthenticationFailed", "Signature fields not well formed.", "refused the SAS token or account key"},
		{403, "AuthorizationPermissionMismatch", "", "Read, Add, Create, Write, Delete and List"},
		{403, "AuthorizationSourceIPMismatch", "", "doesn't let this computer reach"},
		{403, "AuthorizationFailure", "", "networking"},
		{404, "ContainerNotFound", "", "make it there first"},
		{429, "TooManyRequests", "", "limiting"},
		{503, "ServerBusy", "", "limiting"},
		{500, "InternalError", "", "InternalError said"},
	} {
		f.refuse = func(*http.Request) (int, string, string) { return tc.status, tc.code, tc.detail }
		_, _, err := a.get(ctx, version{})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%d %s: %v, want %q", tc.status, tc.code, err, tc.want)
		}
		if _, werr := a.put(ctx, []byte("x"), ""); werr == nil || errors.Is(werr, errChanged) {
			t.Errorf("%d %s on a write: %v", tc.status, tc.code, werr)
		}
		var rl *rateLimited
		if limited := errors.As(err, &rl); limited != (tc.status == 429 || tc.status == 503) {
			t.Errorf("%d %s: rate limited %v", tc.status, tc.code, limited)
		}
	}
	// a wrong key: the signature is refused
	f.refuse = nil
	c.Password = base64.StdEncoding.EncodeToString([]byte("not the account's key at all, 32b"))
	wrong, _ := newAzure(c)
	if _, _, err := wrong.get(ctx, version{}); err == nil || !strings.Contains(err.Error(), "refused the SAS token or account key") {
		t.Errorf("a wrong key: %v", err)
	}
	// another container: none there to write to
	c.URL, c.Password = "azure://devstoreaccount1/other", azuriteKey
	gone, _ := newAzure(c)
	if _, err := gone.put(ctx, []byte("x"), ""); err == nil || !strings.Contains(err.Error(), "no container other") {
		t.Errorf("no container: %v", err)
	}
}

// Usage's listing pages through NextMarker to the end, and is an error,
// never a part of the list, when it can't finish (shareWith removes the
// days a listing leaves out).
func TestAzureUsageListingMustFinish(t *testing.T) {
	newComputer(t).use(t)
	f, srv := newFakeAzure(t)
	c, _ := f.config(srv).fromContainer()
	a, _ := newAzure(c)
	ctx := context.Background()
	for i := range 7 {
		if err := a.write(ctx, fmt.Sprintf("2026-12-0%d-laptop.magpie-usage", i+1), []byte{byte(i)}); err != nil {
			t.Fatal(err)
		}
	}
	f.store("team x+y/magpie/usage/nested/skip.magpie-usage", []byte("x"))
	f.store("team x+y/magpie/magpie.magpie-backup", []byte("x"))
	f.page = 3
	got, err := a.list(ctx)
	if err != nil || len(got) != 7 || f.lists != 3 {
		t.Fatalf("paged: %d files, %d pages, %v", len(got), f.lists, err)
	}
	if b, err := a.read(ctx, "2026-12-03-laptop.magpie-usage"); err != nil || len(b) != 1 || b[0] != 2 {
		t.Fatalf("read: %v %v", b, err)
	}
	if err := a.remove(ctx, "2026-12-03-laptop.magpie-usage"); err != nil {
		t.Fatal(err)
	}
	if err := a.remove(ctx, "2026-12-03-laptop.magpie-usage"); err != nil {
		t.Fatalf("removing one gone: %v", err)
	}
	// a marker that comes back: an error, not the pages so far
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<EnumerationResults><Blobs><Blob><Name>p/magpie/usage/a.magpie-usage</Name></Blob></Blobs><NextMarker>again</NextMarker></EnumerationResults>`)
	})
	loop := httptest.NewServer(mux)
	defer loop.Close()
	l, _ := newAzure(Config{URL: "azure://devstoreaccount1/c00/p", Endpoint: loop.URL + "/devstoreaccount1", Password: azuriteKey})
	if got, err := l.list(ctx); err == nil || got != nil || !strings.Contains(err.Error(), "incomplete listing") {
		t.Fatalf("a repeated marker: %v %v", got, err)
	}
}

// The request archive goes to the container sync keeps its backup in, as
// it does to an S3 bucket: written, listed, read and removed beside the
// backup.
func TestAzureArchiveBucket(t *testing.T) {
	newComputer(t).use(t)
	f, srv := newFakeAzure(t)
	if err := Configure(f.config(srv)); err != nil {
		t.Fatal(err)
	}
	b, ok := SyncBucket()
	if !ok {
		t.Fatal("no bucket for Azure Blob sync")
	}
	if w := b.Where(); w != "magpie-sync/team x+y/magpie at "+strings.TrimPrefix(srv.URL, "http://") {
		t.Errorf("where: %s", w)
	}
	ctx := context.Background()
	if err := b.Put(ctx, "archive/2026-12-04/c1.json", []byte(`{"id":"c1"}`)); err != nil {
		t.Fatal(err)
	}
	if got := f.types["team x+y/magpie/archive/2026-12-04/c1.json"]; got != "application/json" {
		t.Errorf("content type %q", got)
	}
	if got, err := b.Get(ctx, "archive/2026-12-04/c1.json"); err != nil || string(got) != `{"id":"c1"}` {
		t.Fatalf("get: %q %v", got, err)
	}
	if _, err := b.Get(ctx, "archive/none.json"); !errors.Is(err, ErrNoObject) {
		t.Fatalf("none: %v", err)
	}
	var names []string
	if err := b.Each(ctx, "archive/", func(name string, size int64) { names = append(names, fmt.Sprint(name, " ", size)) }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []string{"archive/2026-12-04/c1.json 11"}) {
		t.Fatalf("each: %v", names)
	}
	if err := b.Delete(ctx, "archive/2026-12-04/c1.json"); err != nil {
		t.Fatal(err)
	}
	if err := b.Delete(ctx, "archive/2026-12-04/c1.json"); err != nil {
		t.Fatalf("deleting one gone: %v", err)
	}
}

// The SAS token or key goes with the storage account it was given for:
// kept for another container there, asked for in another account or at
// another endpoint, never taken from another kind's secret; one is
// needed, a token or a key, and never the passphrase.
func TestConfigureAzureSecret(t *testing.T) {
	newComputer(t).use(t)
	first := Config{Container: "https://myacct.blob.core.windows.net/one", Password: azuriteKey, Passphrase: "correct horse"}
	s3 := Config{URL: "s3://one", Endpoint: "https://myacct.blob.core.windows.net", User: "AKID", Password: "secret", Passphrase: "correct horse"}
	for _, tc := range []struct {
		from, to Config
		kept     bool
	}{
		{s3, Config{Container: "https://myacct.blob.core.windows.net/one"}, false},
		{first, Config{Container: "https://myacct.blob.core.windows.net/two/prefix"}, true},
		{first, Config{Container: "https://other.blob.core.windows.net/one"}, false},
		{first, Config{Container: "https://myacct.blob.core.chinacloudapi.cn/one"}, false},
	} {
		if err := Configure(tc.from); err != nil {
			t.Fatal(err)
		}
		to, _ := tc.to.fromContainer()
		if kept, _ := SavedPassword(to); kept != tc.kept {
			t.Errorf("%s: kept %v", tc.to.Container, kept)
		}
		err := Configure(tc.to)
		if !tc.kept {
			if err == nil || !strings.Contains(err.Error(), "type a SAS token or account key") && !strings.Contains(err.Error(), "needs a SAS token") {
				t.Errorf("%s: %v, want the secret asked for", tc.to.Container, err)
			}
			continue
		}
		if c, _ := Load(); err != nil || c.Password != azuriteKey {
			t.Errorf("%s: %v %q", tc.to.Container, err, c.Password)
		}
	}
	for _, tc := range []struct {
		c    Config
		want string
	}{
		{Config{Container: "https://myacct.blob.core.windows.net/one", Passphrase: "p"}, ""},
		{Config{Container: "https://myacct.blob.core.windows.net/one", Password: "hunter2", Passphrase: "p"}, "neither a SAS token"},
		{Config{Container: "https://myacct.blob.core.windows.net/one", Password: "?sv=1&sig=abc", Passphrase: "sv=1&sig=abc"}, "of its own"},
		{Config{Container: "https://myacct.blob.core.windows.net/one?sv=1&sig=abc", Passphrase: "sv=1&sig=abc"}, "of its own"},
		{Config{Container: "https://example.com/one", Password: azuriteKey, Passphrase: "p"}, "isn't a container's address"},
		{Config{URL: "azure://myacct/Bad_Name", Password: azuriteKey, Passphrase: "p"}, "not an Azure Blob address"},
	} {
		Off()
		err := Configure(tc.c)
		if tc.want == "" {
			tc.want = "needs a SAS token"
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v, want %q", tc.c, err, tc.want)
		}
	}
	// a key typed beside a SAS URL is the one kept
	if err := Configure(Config{Container: "https://myacct.blob.core.windows.net/one?sv=1&sig=abc", Password: azuriteKey, Passphrase: "p"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := Load(); c.Password != azuriteKey {
		t.Errorf("the key typed: %q", c.Password)
	}
	// the whole SAS URL pasted where the secret goes: its token
	if err := Configure(Config{Container: "https://myacct.blob.core.windows.net/one", Password: "https://myacct.blob.core.windows.net/one?sv=1&sig=abc", Passphrase: "p"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := Load(); c.Password != "sv=1&sig=abc" || c.Endpoint != "" || c.User != "" {
		t.Errorf("a SAS URL as the secret: %+v", c)
	}
	// and to WebDAV: nothing of Azure's stays
	if err := Configure(Config{URL: "https://dav.example.com/dav/", Password: "pw", Passphrase: "p", Endpoint: "https://x.blob.core.chinacloudapi.cn"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := Load(); c.Endpoint != "" {
		t.Errorf("WebDAV with Azure's left: %+v", c)
	}
	v := Status()
	if v.Servers["azure"].Container != "https://myacct.blob.core.windows.net/one" || v.Servers["azure"].AccountKey || !v.Servers["azure"].PasswordSet {
		t.Errorf("Azure kept for moving back: %+v", v.Servers)
	}
}
