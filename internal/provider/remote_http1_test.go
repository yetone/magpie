package provider

import (
	"context"
	"encoding/pem"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// Remote magpie may select HTTP/1.1 for its endpoint without changing
// certificate verification or the default protocol for another provider.
func TestRemoteMagpieHTTP1KeepsTLSVerification(t *testing.T) {
	azureHome(t)
	dialsOut(t)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"id":"`+r.Proto+`"}]}`)
	}))
	srv.EnableHTTP2 = true
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	ca := filepath.Join(t.TempDir(), "server-ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	p := Provider{ID: "remote", Name: "Remote", Preset: RemoteMagpiePreset, Chat: srv.URL, Key: "test-key", ServerCA: ca}
	listed := func(p Provider) string {
		t.Helper()
		ms, err := p.List(context.Background())
		if err != nil || len(ms) != 1 {
			t.Fatalf("list: %v %v", ms, err)
		}
		return ms[0].ID
	}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if got := listed(p); got != "HTTP/2.0" {
		t.Fatalf("default protocol %s, want HTTP/2.0", got)
	}
	p.HTTP1 = true
	if err := Save(p); err != nil {
		t.Fatalf("Remote magpie cannot select HTTP/1.1: %v", err)
	}
	kept, err := Find(p.ID)
	if err != nil || !kept.HTTP1 {
		t.Fatalf("HTTP/1.1 not kept: %v %v", kept, err)
	}
	if got := listed(*kept); got != "HTTP/1.1" {
		t.Fatalf("selected protocol %s, want HTTP/1.1", got)
	}
	other := p
	other.ID, other.HTTP1 = "other", false
	if got := listed(other); got != "HTTP/2.0" {
		t.Fatalf("another provider's protocol %s, want HTTP/2.0", got)
	}
	p.InsecureTLS = true
	if err := Save(p); err == nil {
		t.Fatal("Remote magpie accepted InsecureTLS")
	}
	// A setting written by hand must not turn certificate verification off.
	p.ServerCA = ""
	if _, err := p.List(context.Background()); !certError(err) {
		t.Fatalf("untrusted certificate with HTTP/1.1: want certificate error, got %v", err)
	}
}
