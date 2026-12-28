package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/mcpauth/mcpauthtest"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

const vendorsPage = "<!doctype html><script>fetch('/v1/models')</script>"

// vendorsPageHead is what a vendor's own web page would say to a browser.
var vendorsPageHead = [][2]string{
	{"Content-Type", "text/html; charset=utf-8"},
	{"Set-Cookie", "vendor=1; Path=/"},
	{"Access-Control-Allow-Origin", "https://vendor.example"},
	{"Access-Control-Allow-Credentials", "true"},
	{"Content-Security-Policy", "script-src *"},
	{"X-Content-Type-Options", "sniff"},
	{"Refresh", "0; url=/v1/magpie/usage"},
	{"Clear-Site-Data", `"storage"`},
	{"Service-Worker-Allowed", "/"},
	{"Vary", "Accept"},
	{"Link", `</v2/files?after=f-1>; rel="next"`},
	{"X-Vendor", "yes"},
}

func answerPage(w http.ResponseWriter) {
	for _, kv := range vendorsPageHead {
		w.Header().Set(kv[0], kv[1])
	}
	io.WriteString(w, vendorsPage)
}

// openedBy is what a browser sends when a web page elsewhere links to or
// frames an address of the gateway's: no Origin.
var openedBy = []string{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "iframe",
	"User-Agent", "Mozilla/5.0 (Macintosh) AppleWebKit/537.36 Chrome/143.0 Safari/537.36"}

// runsNothing: a browser that opens this answer runs no script of it on the
// gateway's origin, and takes nothing it says about that origin.
func runsNothing(t *testing.T, what string, rec *httptest.ResponseRecorder) {
	t.Helper()
	h := rec.Header()
	if h.Get("Content-Security-Policy") != "sandbox" || len(h.Values("Content-Security-Policy")) != 1 || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("%s: a browser would run this answer as the gateway's own page: %d %v", what, rec.Code, h)
	}
	for _, k := range []string{"Set-Cookie", "Access-Control-Allow-Origin", "Access-Control-Allow-Credentials", "Refresh", "Clear-Site-Data", "Service-Worker-Allowed"} {
		if h.Get(k) != "" {
			t.Errorf("%s: %s: %s came through", what, k, h.Get(k))
		}
	}
}

// A provider's answer opened in a browser through the native route, by a
// link or a frame on any web page, is no page of the gateway's: it was
// passed on as HTML, whose script could ask the gateway without a key.
func TestVendorsPageRunsNothingHere(t *testing.T) {
	fresh(t)
	up := newVendorAPI(t)
	up.answer = func(w http.ResponseWriter, r *http.Request, _ []byte) bool { answerPage(w); return true }
	saveVendor(t, provider.Provider{ID: "vendor", Name: "Vendor", Chat: up.URL + "/v1", Key: "vk", Models: []string{"m"}})
	h := nativeServe(t)
	rec := nativeDo(h, "GET", "http://127.0.0.1:3425"+NativePath+"vendor/share/x", "127.0.0.1:50000", "", openedBy...)
	if rec.Code != 200 || rec.Body.String() != vendorsPage {
		t.Fatalf("the answer itself goes on as it came: %d %s", rec.Code, rec.Body)
	}
	runsNothing(t, "native", rec)
	// what a program reads goes on
	for _, k := range []string{"Content-Type", "Vary", "Link", "X-Vendor"} {
		i := slices.IndexFunc(vendorsPageHead, func(kv [2]string) bool { return kv[0] == k })
		if got := rec.Header().Get(k); got != vendorsPageHead[i][1] {
			t.Errorf("%s: %q, not %q", k, got, vendorsPageHead[i][1])
		}
	}
}

// A web page listed in Settings reads a vendor's answer whatever the vendor
// says of who may: its Access-Control-Allow-Origin took the place of
// magpie's, and the browser kept the answer from the page.
func TestListedPageReadsAVendorsAnswer(t *testing.T) {
	fresh(t)
	const page = "https://app.example.com"
	s := settings.Load()
	s.CORSOrigins = []string{page}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	up := newVendorAPI(t)
	up.answer = func(w http.ResponseWriter, r *http.Request, _ []byte) bool { answerPage(w); return true }
	saveVendor(t, provider.Provider{ID: "vendor", Name: "Vendor", Chat: up.URL + "/v1", Key: "vk", Models: []string{"m"}})
	_, secrets := newCaller(t, "Page")
	rec := nativeDo(nativeServe(t), "GET", "http://127.0.0.1:3425"+NativePath+"vendor/v2/files", "127.0.0.1:50000", "",
		"Origin", page, "Authorization", "Bearer "+secrets[0])
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	h := rec.Header()
	if got := h.Values("Access-Control-Allow-Origin"); len(got) != 1 || got[0] != page {
		t.Errorf("Access-Control-Allow-Origin: %q, not the listed page", got)
	}
	if v := strings.Join(h.Values("Vary"), ", "); !strings.Contains(v, "Origin") || !strings.Contains(v, "Accept") {
		t.Errorf("Vary: %q lost one of magpie's Origin and the vendor's Accept", v)
	}
	if h.Get("Access-Control-Allow-Credentials") != "" {
		t.Errorf("the vendor's Access-Control-Allow-Credentials came through")
	}
}

// Ark's own media paths keep the vendor's Content-Type.
func TestArkPageRunsNothingHere(t *testing.T) {
	fresh(t)
	up := newVendorAPI(t)
	up.answer = func(w http.ResponseWriter, r *http.Request, _ []byte) bool { answerPage(w); return true }
	was := isArk
	isArk = func(p provider.Provider) bool { return p.ID == "ark" }
	t.Cleanup(func() { isArk = was })
	saveVendor(t, provider.Provider{ID: "ark", Name: "Volcengine Ark", Chat: up.URL + "/api/v3", Key: "key", Models: []string{"doubao-seedance-1-0-pro"}})
	rec := nativeDo(nativeServe(t), "GET", "http://127.0.0.1:3425"+NativePath+"ark/contents/generations/tasks/cgt-1", "127.0.0.1:50000", "", openedBy...)
	if rec.Code != 200 || rec.Body.String() != vendorsPage {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	runsNothing(t, "ark", rec)
}

// A relayed MCP server's answer is no page of the gateway's either, and
// sets it no cookie.
func TestMCPServersPageRunsNothingHere(t *testing.T) {
	fresh(t)
	f := mcpauthtest.New(t)
	was := f.Server.Config.Handler
	f.Server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Path == "/mcp" {
			answerPage(w)
			return
		}
		was.ServeHTTP(w, r)
	})
	mcpauthtest.SignIn(t, "docs", f.URL)
	hdr := []string{}
	for i := 0; i < len(openedBy); i += 2 {
		hdr = append(hdr, http.CanonicalHeaderKey(openedBy[i]), openedBy[i+1])
	}
	rec := relayCall(lanGuard(New().Handler()), here, "GET", "/mcp/docs", "", "", hdr...)
	if rec.Code != 200 || rec.Body.String() != vendorsPage {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	runsNothing(t, "mcp", rec)
	if rec.Header().Get("X-Vendor") != "yes" {
		t.Errorf("the server's own headers are gone: %v", rec.Header())
	}
}

// A video's bytes come with the type the provider said, which needn't be a
// video's: a page runs nothing, a video opened on its own still plays.
func TestVideosPageRunsNothingHere(t *testing.T) {
	fresh(t)
	ctype := ""
	up := newOpenAIVideos(t)
	rest := up.Config.Handler
	up.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/content") {
			rest.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", ctype)
		io.WriteString(w, vendorsPage)
	})
	p := saveFetched(t, provider.Provider{ID: "studio", Name: "Studio", Chat: up.URL + "/v1", Key: "sk"})
	if !filmsOpenAI(p) {
		t.Fatal("the provider's videos aren't fetched from it")
	}
	h := nativeServe(t)
	at := "http://127.0.0.1:3425/v1/videos/" + customVideoID(p, "task", time.Now()) + "/content"
	for _, ctype = range []string{"text/html", "video/mp4, text/html", "image/svg+xml", "video/mp4", "video/webm; codecs=vp9"} {
		rec := nativeDo(h, "GET", at, "127.0.0.1:50000", "", openedBy...)
		if rec.Code != 200 || rec.Body.String() != vendorsPage || rec.Header().Get("Content-Type") != ctype {
			t.Fatalf("%s: %d %v %s", ctype, rec.Code, rec.Header(), rec.Body)
		}
		if ctype == "video/mp4" || strings.HasPrefix(ctype, "video/webm;") {
			if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Content-Security-Policy") != "" {
				t.Errorf("%s: %v", ctype, rec.Header())
			}
			continue
		}
		runsNothing(t, ctype, rec)
	}
}

// Every answer passed on with its own headers goes through passHead: no
// other loop over an upstream answer's headers copies them all.
func TestAnswersArePassedOnByPassHead(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	loop := regexp.MustCompile(`for \w+, \w+ := range (res|resp|response|answer|up)\.Header \{`)
	for _, f := range files {
		// passError's keeps a vendor's rate-limit headers, by name
		if strings.HasSuffix(f, "_test.go") || f == "pass_head.go" || f == "pass_errors.go" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if at := loop.FindIndex(b); at != nil {
			t.Errorf("%s:%d copies an answer's headers itself: use passHead, which keeps the answer from being a page of the gateway's own", f, 1+strings.Count(string(b[:at[0]]), "\n"))
		}
	}
}
