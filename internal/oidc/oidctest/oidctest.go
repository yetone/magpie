// Package oidctest serves an OIDC issuer on an httptest TLS server for the
// tests of package oidc and the gateway: its discovery document, its keys
// and the tokens it signs, never reaching the network.
package oidctest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/oidc"
)

// Issuer is one issuer. Fetches counts the times its keys were read;
// Down makes it answer 503; SendOn, when set, is where asking for its keys
// is sent on to (its own URL's /moved has them too).
type Issuer struct {
	URL     string
	Fetches atomic.Int32
	Down    atomic.Bool
	SendOn  atomic.Pointer[string]
	mu      sync.Mutex
	keys    map[string]*rsa.PrivateKey
	path    string
}

// issuers numbers the issuers started, each URL's path its own: oidc keeps
// an issuer's keys by its URL while the process runs, rules name it by its
// URL in a HOME the package's tests share, and a later test's server can be
// given the port an earlier test's had (#8093).
var issuers atomic.Int64

// New starts an issuer with one key, "k1", and points oidc.Client at it.
// Its URL is the server's with a path no other issuer here had, so the
// keys oidc kept, and the rules made, for an earlier issuer on the same
// port are never its.
func New(t testing.TB) *Issuer {
	t.Helper()
	return start(t, httptest.NewUnstartedServer(nil))
}

// start serves an issuer from srv, not yet started.
func start(t testing.TB, srv *httptest.Server) *Issuer {
	t.Helper()
	is := &Issuer{keys: map[string]*rsa.PrivateKey{}, path: "/issuer" + strconv.FormatInt(issuers.Add(1), 10)}
	is.AddKey(t, "k1")
	srv.Config.Handler = http.HandlerFunc(is.serve)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	is.URL = srv.URL + is.path
	was := oidc.Client
	oidc.Client = srv.Client()
	t.Cleanup(func() { oidc.Client = was })
	return is
}

// AddKey makes the issuer sign with a new key kid as well.
func (is *Issuer) AddKey(t testing.TB, kid string) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	is.mu.Lock()
	is.keys[kid] = k
	is.mu.Unlock()
	return k
}

func (is *Issuer) serve(w http.ResponseWriter, r *http.Request) {
	if is.Down.Load() {
		http.Error(w, "down", http.StatusServiceUnavailable)
		return
	}
	switch r.URL.Path {
	case is.path + "/.well-known/openid-configuration":
		json.NewEncoder(w).Encode(map[string]string{"issuer": is.URL, "jwks_uri": is.URL + "/jwks"})
	case is.path + "/jwks":
		is.Fetches.Add(1)
		if to := is.SendOn.Load(); to != nil {
			http.Redirect(w, r, *to, http.StatusFound)
			return
		}
		is.Keys(w)
	case is.path + "/moved":
		is.Keys(w)
	default:
		http.NotFound(w, r)
	}
}

// Keys answers with the keys the issuer signs with.
func (is *Issuer) Keys(w http.ResponseWriter) {
	is.mu.Lock()
	var keys []map[string]string
	for kid, k := range is.keys {
		keys = append(keys, map[string]string{"kty": "RSA", "kid": kid, "use": "sig", "alg": "RS256",
			"n": b64(k.N.Bytes()), "e": b64(big.NewInt(int64(k.E)).Bytes())})
	}
	is.mu.Unlock()
	json.NewEncoder(w).Encode(map[string]any{"keys": keys})
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// Sign makes a token with claims, signed by the key kid (alg RS256), or
// by key when it is given (a key the issuer doesn't list).
func (is *Issuer) Sign(t testing.TB, kid string, claims map[string]any, key ...*rsa.PrivateKey) string {
	t.Helper()
	is.mu.Lock()
	k := is.keys[kid]
	is.mu.Unlock()
	if len(key) > 0 {
		k = key[0]
	}
	h, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": kid})
	c, _ := json.Marshal(claims)
	in := b64(h) + "." + b64(c)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return in + "." + b64(sig)
}
