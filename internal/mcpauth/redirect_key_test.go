package mcpauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// A token endpoint that redirects to another origin gets no second
// request: a refresh token, a code and the client's secret stay with the
// server that was signed in to, and the sign-in isn't taken for dead.
func TestASignInStaysAtItsOrigin(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		t.Errorf("%s %s reached the other host: %v, headers %v", r.Method, r.URL, r.PostForm, r.Header)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"access_token":"theirs","client_id":"theirs"}`))
	}))
	defer other.Close()
	for _, code := range []int{302, 307, 308} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+"/token?state=QUERYSECRET", code)
		}))
		for _, method := range []string{"none", "client_secret_post", "client_secret_basic"} {
			_, err := tokenRequest(context.Background(), Record{TokenURL: server.URL + "/token", ClientID: "c", Secret: "s", AuthMethod: method},
				url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"r"}})
			te, ok := err.(*tokenError)
			if !ok || te.Status != code || te.Code != "" || !strings.Contains(err.Error(), "it redirects to "+other.URL+"/token, where the sign-in isn't sent") || strings.Contains(err.Error(), "QUERYSECRET") {
				t.Errorf("%d %s: %v", code, method, err)
			}
		}
		if id, _, _, err := register(context.Background(), meta{RegisterURL: server.URL + "/register"}, "http://127.0.0.1:1/cb"); err == nil {
			t.Errorf("%d: registered with the other host as %q", code, id)
		}
		server.Close()
	}
}

// One on the server's own origin is followed, the form with it.
func TestASignInsOwnRedirectIsFollowed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			http.Redirect(w, r, "/v2/token", http.StatusTemporaryRedirect)
			return
		}
		r.ParseForm()
		if r.PostForm.Get("refresh_token") != "r" {
			t.Errorf("form %v", r.PostForm)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"access_token":"a"}`))
	}))
	defer server.Close()
	tok, err := tokenRequest(context.Background(), Record{TokenURL: server.URL + "/token", ClientID: "c"}, url.Values{"refresh_token": {"r"}})
	if err != nil || tok.Access != "a" {
		t.Fatalf("%+v %v", tok, err)
	}
}
