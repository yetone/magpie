package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// "Become a sponsor" opens usemagpie.ai, which shows the address to write to:
// a mailto: link does nothing on a computer with no mail app set up. The
// page's part must stay there for the app to open, and /api/open opens no
// mailto: any more.
func TestSponsorLinkOpensTheSitesDialog(t *testing.T) {
	sandboxHome(t)
	const link = "https://usemagpie.ai/#become-a-sponsor"
	w := &importWindows{}
	mux := http.NewServeMux()
	providerRoutes(mux, w)
	for _, u := range []string{link, "mailto:a@example.com", "mailto:a@example.com?subject=Sponsoring%20magpie", "MAILTO:a@example.com"} {
		w.opened = ""
		body, _ := json.Marshal(map[string]string{"url": u})
		mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/open", strings.NewReader(string(body))))
		if want := u == link; (w.opened == u) != want {
			t.Errorf("%s: opened %q", u, w.opened)
		}
	}

	app, err := os.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(app), `"`+link+`"`) {
		t.Errorf("app.js doesn't open %s", link)
	}
	site, err := os.ReadFile("../../site/public/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`<dialog class="sponsor-us" id="sponsor-us"`, `location.hash === "#become-a-sponsor"`} {
		if !strings.Contains(string(site), s) {
			t.Errorf("usemagpie.ai no longer has %s", s)
		}
	}
}
