package gui

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

// The proxy strips the public mount before passing requests to webHandler
// Both the signed-in link and an expired token must navigate within it
func TestWebArtifactRedirectMount(t *testing.T) {
	for _, c := range []struct{ name, web, public, prefix string }{
		{"root", "", "", ""},
		{"subpath", "https://page.example/magpie", "", "/magpie"},
		{"absolute", "http://page.example:666/nested/magpie/", "", "/nested/magpie"},
		{"public URL", "", "https://page.example/nested/magpie", "/nested/magpie"},
		{"escaped path", "https://page.example/my%20magpie", "", "/my%20magpie"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			was := artifact.Dir
			artifact.Dir = func() string { return dir }
			t.Cleanup(func() { artifact.Dir = was })
			a, err := artifact.PublishPage(artifact.Publish{Page: []byte("<p>x")})
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("MAGPIE_WEB_URL", c.web)
			t.Setenv("MAGPIE_PUBLIC_URL", c.public)
			t.Setenv("LAZYCAT_APP_DOMAIN", "")
			h := webHandler("3430", "fixture-key", "", nil, http.NotFoundHandler())
			for _, p := range []string{"/a/" + a.ID + "@1/app.js", "/_magpie/a/expired/" + a.ID + "@1/app.js"} {
				r := httptest.NewRequest(http.MethodGet, p, nil)
				r.Header.Set("Sec-Fetch-Mode", "navigate")
				r.AddCookie(&http.Cookie{Name: "magpie_web_3430", Value: "fixture-key"})
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				want := c.prefix + "/a/" + a.ID + "@1/app.js"
				if strings.HasPrefix(p, "/a/") {
					want = c.prefix + "/_magpie/a/" + webArtifactToken(a.ID) + "/" + a.ID + "@1/app.js"
				}
				if w.Code != http.StatusFound || w.Header().Get("Location") != want {
					t.Errorf("%s: status %d, Location %q, want %q", p, w.Code, w.Header().Get("Location"), want)
				}
			}
		})
	}
}

func TestWebSignInKeepsMount(t *testing.T) {
	t.Setenv("MAGPIE_WEB_URL", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "https://page.example/magpie")
	t.Setenv("LAZYCAT_APP_DOMAIN", "")
	const key = "fixture-key"
	h := webHandler("3430", key, "", nil, http.NotFoundHandler())
	query := url.Values{"k": {key}, "view": {"settings"}}
	r := httptest.NewRequest(http.MethodGet, "/?"+query.Encode(), nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if got := w.Header().Get("Location"); w.Code != http.StatusSeeOther || got != "/magpie/?view=settings" {
		t.Fatalf("key link: status %d, Location %q", w.Code, got)
	}
	r = httptest.NewRequest(http.MethodGet, "/a/example", nil)
	r.Header.Set("Accept", "text/html")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), `action="/magpie/_magpie/sign-in"`) {
		t.Fatalf("sign-in form: status %d, missing mounted action", w.Code)
	}
	form := url.Values{"key": {key}, "back": {"/a/example"}}
	r = httptest.NewRequest(http.MethodPost, webSignInPath, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if got := w.Header().Get("Location"); w.Code != http.StatusSeeOther || got != "/magpie/a/example" {
		t.Fatalf("key form: status %d, Location %q", w.Code, got)
	}
}
