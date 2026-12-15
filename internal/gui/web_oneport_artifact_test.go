package gui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/gateway"
)

// Crazybiaobiao on X, after #7890: the browser UI on another computer
// opened an artifact at the gateway's own address, 127.0.0.1 inside the
// container. It opens it at the page's address now, so `magpie web`'s port
// hands /a/ to the gateway, which reads it to a browser with the link
// alone as a shared copy: only while magpie is on the network, with no
// token and every capability null, and never the page's runtime (_api).
//
// Norcleeh on Discord: a browser signed in to the page gets the artifact
// as this computer's browser does, on the network (the Docker image) and
// off it: on to its token's folder, the viewer shell, the page with its
// token, and its store.
func TestWebOnePortOpensAnArtifact(t *testing.T) {
	onePortHome(t)
	g := gateway.New()
	prev := served.Swap(g)
	t.Cleanup(func() { served.Store(prev) })
	var reached bool
	h := onePortPage(&reached)
	a, err := artifact.PublishPage(artifact.Publish{Page: []byte("<title>T</title><p>hi"), Capabilities: artifact.Capabilities{"db": []byte(`{}`)}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(artifact.CloseDBs)
	page := gateway.ArtifactPagePath + a.ID + "/"
	const lo, proxy = "127.0.0.1:50001", "magpie.example.com"
	browser := []string{"User-Agent", "Mozilla/5.0 (Macintosh) Chrome/140", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document", "X-Forwarded-For", "203.0.113.9"}
	frame := []string{"User-Agent", "Mozilla/5.0 (Macintosh) Chrome/140", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "iframe", "X-Forwarded-For", "203.0.113.9"}
	tok, _ := artifact.PageToken(a.ID)
	if tok == "" {
		t.Fatal("no page token")
	}
	store := func(at, body string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", at+"_api/db", strings.NewReader(body))
		r.RemoteAddr, r.Host = lo, proxy
		r.Header.Set("Origin", "null")
		r.Header.Set("Content-Type", "text/plain;charset=UTF-8")
		r.Header.Set("Sec-Fetch-Mode", "cors")
		r.Header.Set("X-Forwarded-For", "203.0.113.9")
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	// signedIn opens the artifact in a signed-in tab: on to its token's
	// folder, the shell there, and the page in its frame with its runtime
	// and token; what the page writes to its store, the agent reads
	signedIn := func(where string) {
		t.Helper()
		reached = false
		w := onePortCall(t, h, "GET", page, lo, proxy, onePortWebKey, browser...)
		loc := w.Header().Get("Location")
		if w.Code != http.StatusFound || reached || !strings.HasPrefix(loc, webArtifactPrefix) {
			t.Fatalf("%s, signed in: %d, page reached %v: %v", where, w.Code, reached, w.Header())
		}
		w = onePortCall(t, h, "GET", loc, lo, proxy, "", browser...)
		if body := w.Body.String(); w.Code != 200 || reached || !strings.Contains(body, loc) || strings.Contains(body, "<p>hi") || strings.Contains(body, `"shared":true`) {
			t.Fatalf("%s, the tab: %d, page reached %v: %.600s", where, w.Code, reached, body)
		}
		w = onePortCall(t, h, "GET", loc, lo, proxy, "", frame...)
		if body := w.Body.String(); w.Code != 200 || reached || !strings.Contains(body, "<p>hi") || strings.Contains(body, `"shared":true`) || !strings.Contains(body, tok) || !strings.Contains(body, loc+"_api") {
			t.Fatalf("%s, the frame: %d, page reached %v: %.600s", where, w.Code, reached, body)
		}
		if w := store(loc, `{"t":"`+tok+`","op":"set","path":"seen/x","data":{"where":"`+where+`"}}`); w.Code != 200 {
			t.Fatalf("%s, a write: %d %s", where, w.Code, w.Body)
		}
		if w := store(loc, `{"t":"`+tok+`","op":"get","path":"seen/x"}`); w.Code != 200 || !strings.Contains(w.Body.String(), where) {
			t.Fatalf("%s, a read: %d %s", where, w.Code, w.Body)
		}
		// a foreign page, or no page token, gets nothing from it
		if w := store(loc, `{"t":"`+tok+`","op":"get","path":"seen/x"}`, "Origin", "https://evil.example"); w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), where) {
			t.Errorf("%s, a foreign page: %d %s", where, w.Code, w.Body)
		}
		if w := store(loc, `{"t":"","op":"get","path":"seen/x"}`); w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), where) {
			t.Errorf("%s, no page token: %d %s", where, w.Code, w.Body)
		}
	}

	// off the network the gateway opens it to no other computer: the
	// page's sign-in does (#7665)
	reached = false
	if w := onePortCall(t, h, "GET", page, lo, proxy, "", browser...); w.Code != http.StatusUnauthorized || reached || strings.Contains(w.Body.String(), "<p>hi") {
		t.Fatalf("off the network, not signed in: %d, page reached %v: %s", w.Code, reached, w.Body)
	}
	signedIn("off the network")

	t.Setenv("MAGPIE_ADDR", "0.0.0.0:3425") // the Docker image's
	// the link alone: the gateway's shared copy
	w := onePortCall(t, h, "GET", page, lo, proxy, "", browser...)
	body := w.Body.String()
	if w.Code != 200 || reached || !strings.Contains(body, "<p>hi") || !strings.Contains(body, `"shared":true`) || strings.Contains(body, tok) {
		t.Fatalf("on the network, the link alone: %d, page reached %v: %s", w.Code, reached, body)
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox ") || strings.Contains(csp, "allow-same-origin") {
		t.Fatalf("its CSP: %q", csp)
	}
	// a script's request with the cookie gets the shared copy too
	if w := onePortCall(t, h, "GET", page, lo, proxy, onePortWebKey, "Sec-Fetch-Mode", "cors", "X-Forwarded-For", "203.0.113.9"); w.Code != 200 || strings.Contains(w.Body.String(), tok) || w.Header().Get("Location") != "" {
		t.Fatalf("on the network, a script's request: %d %v %.300s", w.Code, w.Header(), w.Body)
	}
	signedIn("on the network")

	// the runtime at the artifact's own address stays the page's: no key,
	// no way in; with it, the page port's own refusal (webArtifactLinks:
	// an artifact is read only there), nothing the gateway would answer
	for _, p := range []string{page + "_api/db", page + "_api/publish"} {
		reached = false
		if w := onePortCall(t, h, "POST", p, lo, proxy, "", browser...); w.Code < 300 || reached {
			t.Errorf("%s without the page's key: %d, page reached %v", p, w.Code, reached)
		}
		reached = false
		if w := onePortCall(t, h, "POST", p, lo, proxy, onePortWebKey, browser...); w.Code != http.StatusMethodNotAllowed || !strings.Contains(w.Body.String(), "read only here") {
			t.Errorf("%s with the page's key went to the gateway: %d %s", p, w.Code, w.Body)
		}
	}
	// a made-up token's folder takes no write
	if w := store(webArtifactPrefix+"00112233445566778899aabbccddeeff/"+a.ID+"/", `{"t":"`+tok+`","op":"set","path":"seen/y","data":{}}`); w.Code < 400 {
		t.Errorf("a made-up token's folder: %d %s", w.Code, w.Body)
	}
}
