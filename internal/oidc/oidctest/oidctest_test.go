package oidctest

import (
	"context"
	"net"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/oidc"
	"github.com/yetone/magpie/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// An issuer started on the port an earlier test's issuer had is an issuer
// of its own: its tokens are judged by its keys, not by the ones oidc kept
// for the earlier one (#8093).
func TestSamePortIsAnotherIssuer(t *testing.T) {
	var first, addr string
	t.Run("first", func(t *testing.T) {
		is := New(t)
		trades(t, is)
		u, err := url.Parse(is.URL)
		if err != nil {
			t.Fatal(err)
		}
		first, addr = is.URL, u.Host
	})
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Skipf("%s can't be listened on again here: %v", addr, err)
	}
	srv := httptest.NewUnstartedServer(nil)
	srv.Listener.Close()
	srv.Listener = ln
	second := start(t, srv)
	trades(t, second)
	// oidc keeps rules by the issuer's URL too, so the URL itself differs
	if second.URL == first {
		t.Fatalf("two issuers at %s", first)
	}
}

// trades has a rule take is's tokens and checks one matches, its keys
// read once for it.
func trades(t *testing.T, is *Issuer) {
	t.Helper()
	if _, err := access.Update("add-key", access.Change{Name: "CI"}); err != nil {
		t.Fatal(err)
	}
	keys, _ := access.List()
	id := keys[len(keys)-1].ID
	if _, err := access.Update("issuer-key", access.Change{Key: id, Issues: true}); err != nil {
		t.Fatal(err)
	}
	r, err := oidc.Add(oidc.Rule{Key: id, Issuer: is.URL, Claims: map[string]string{"repository": "acme/app"}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	tok := is.Sign(t, "k1", map[string]any{"iss": is.URL, "aud": r.Audience, "repository": "acme/app",
		"iat": now, "exp": now + 300, "jti": is.URL})
	if _, _, err := oidc.Match(context.Background(), tok); err != nil {
		t.Fatalf("a token from %s: %v", is.URL, err)
	}
	if n := is.Fetches.Load(); n != 1 {
		t.Fatalf("%s's keys read %d times, want 1", is.URL, n)
	}
}
