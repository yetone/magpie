package update

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

type assetTransport func(*http.Request) (*http.Response, error)

func (f assetTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestDownloadLeavesUnreachableSiteOnFirstRetry(t *testing.T) {
	for _, cause := range []error{os.ErrDeadlineExceeded, errStalled, &net.DNSError{IsNotFound: true, Name: "site.invalid"}} {
		t.Run(cause.Error(), func(t *testing.T) {
			g := newFakeGitHub(t)
			g.directServes = true
			old := client
			defer func() { client = old }()
			tries := 0
			client = &http.Client{Transport: assetTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "site.invalid" {
					tries++
					return nil, cause
				}
				return old.Transport.RoundTrip(r)
			})}
			if err := download(context.Background(), g.onR2("https://site.invalid"), filepath.Join(t.TempDir(), "magpie.zip")); err != nil {
				t.Fatal(err)
			}
			if tries != 1 || g.direct.Load() != 1 {
				t.Fatalf("site tried %d times, GitHub %d, want one each", tries, g.direct.Load())
			}
		})
	}
}
