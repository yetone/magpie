package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/provider"
)

// azureServer is the emulator's Blob service for the account
// devstoreaccount1, any container, keeping blobs in memory and taking
// the SAS token whose signature is sig (davsync's fake checks Shared
// Key).
type azureServer struct {
	mu    sync.Mutex
	sig   string
	blobs map[string][]byte
	url   string
}

func newAzureServer(t *testing.T, sig string) *azureServer {
	t.Helper()
	s := &azureServer{sig: sig, blobs: map[string][]byte{}}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	s.url = srv.URL
	return s
}

func (s *azureServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fail := func(status int, code string) {
		w.Header().Set("x-ms-error-code", code)
		w.WriteHeader(status)
		io.WriteString(w, "<Error><Code>"+code+"</Code></Error>")
	}
	if r.URL.Query().Get("sig") != s.sig || r.Header.Get("x-ms-version") == "" {
		fail(http.StatusForbidden, "AuthenticationFailed")
		return
	}
	b, there := s.blobs[r.URL.Path]
	switch r.Method {
	case http.MethodGet:
		if !there {
			fail(http.StatusNotFound, "BlobNotFound")
			return
		}
		w.Header().Set("ETag", etagOf(b))
		w.Write(b)
	case http.MethodPut:
		if r.Header.Get("If-None-Match") == "*" && there {
			fail(http.StatusConflict, "BlobAlreadyExists")
			return
		}
		if m := r.Header.Get("If-Match"); m != "" && (!there || m != etagOf(b)) {
			fail(http.StatusPreconditionFailed, "ConditionNotMet")
			return
		}
		s.blobs[r.URL.Path], _ = io.ReadAll(r.Body)
		w.Header().Set("ETag", etagOf(s.blobs[r.URL.Path]))
		w.WriteHeader(http.StatusCreated)
	default:
		fail(http.StatusMethodNotAllowed, "UnsupportedHttpVerb")
	}
}

func (s *azureServer) blob(p string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.blobs[p]
}

func TestAzureCmd(t *testing.T) {
	webdavHome(t)
	az := newAzureServer(t, "good")
	container := az.url + "/devstoreaccount1/bkt"
	provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k1"})

	if err := azureCmd([]string{"set", "prefix=x"}); err == nil || !strings.Contains(err.Error(), "Azure sync is off") {
		t.Fatalf("set while off: %v", err)
	}
	if err := azureCmd(nil); err != nil {
		t.Fatal(err)
	}
	// the wrong kind of address, and a SAS token on the command line,
	// said before any secret is asked for
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"on", "s3://bkt"}, "not an Azure Blob container's address"},
		{[]string{"on", "https://example.com/bkt"}, "isn't a container's address"},
		{[]string{"on", "https://myacct.blob.core.windows.net/"}, "add the container's name"},
		{[]string{"on", container + "?sv=2022-11-02&sr=c&sp=racwdl&sig=good"}, "asked for, not given"},
		{[]string{"on", container, "secret=sv=1&sig=good"}, "asked for"},
		{[]string{"on", container, "region=auto"}, "unknown field"},
	} {
		if err := azureCmd(tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: %v, want %q", tc.args, err, tc.want)
		}
	}
	if err := webdavCmd([]string{"on", "azure://devstoreaccount1/bkt"}); err == nil || !strings.Contains(err.Error(), "magpie azure on azure://devstoreaccount1/bkt") {
		t.Fatalf("an Azure address to magpie webdav: %v", err)
	}

	// on: the SAS token (the whole SAS URL, pasted) and the passphrase
	// asked for, and a sync at once
	piped(t, container+"?sv=2022-11-02&sr=c&sp=racwdl&sig=good", "correct horse")
	if err := azureCmd([]string{"on", container + "/team"}); err != nil {
		t.Fatal(err)
	}
	c, ok := davsync.Load()
	if !ok || c.URL != "azure://devstoreaccount1/bkt/team" || c.Endpoint != az.url+"/devstoreaccount1" || c.User != "" ||
		c.Password != "sv=2022-11-02&sr=c&sp=racwdl&sig=good" || c.Passphrase != "correct horse" || !c.Keys || !c.Agents {
		t.Fatalf("on: %v %+v", ok, c)
	}
	if up := az.blob("/devstoreaccount1/bkt/team/magpie/magpie.magpie-backup"); len(up) == 0 || strings.Contains(string(up), "deepseek") {
		t.Fatalf("in the container: %q", up)
	}
	if v := davsync.Status(); v.Error != "" || v.Last.IsZero() || v.Kind != "azure" || v.Container != container+"/team" || v.AccountKey {
		t.Fatalf("status: %+v", v)
	}
	if err := azureCmd(nil); err != nil {
		t.Fatal(err)
	}

	// set: the prefix changes, the token stays
	if err := azureCmd([]string{"set", "prefix=/other/", "keys=no"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := davsync.Load(); c.URL != "azure://devstoreaccount1/bkt/other" || c.Keys || c.Password != "sv=2022-11-02&sr=c&sp=racwdl&sig=good" {
		t.Fatalf("set: %+v", c)
	}
	if len(az.blob("/devstoreaccount1/bkt/other/magpie/magpie.magpie-backup")) == 0 {
		t.Fatal("nothing under the new prefix")
	}
	// magpie s3 and webdav don't change or turn off Azure Blob sync
	if err := s3Cmd([]string{"set", "region=auto"}); err == nil || !strings.Contains(err.Error(), "Azure sync is on") {
		t.Fatalf("s3 set while Azure is on: %v", err)
	}
	if err := webdavCmd([]string{"off"}); err == nil || !strings.Contains(err.Error(), "magpie azure off") {
		t.Fatalf("webdav off while Azure is on: %v", err)
	}

	// another endpoint: the token saved is not sent there, one is asked for
	other := newAzureServer(t, "other")
	piped(t, "sv=1&sig=other")
	if err := azureCmd([]string{"set", "endpoint=" + other.url + "/devstoreaccount1"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := davsync.Load(); c.Password != "sv=1&sig=other" || c.Passphrase != "correct horse" {
		t.Fatalf("another endpoint: %+v", c)
	}
	if err := azureCmd([]string{"off"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := davsync.Load(); ok {
		t.Fatal("still on after off")
	}
}
