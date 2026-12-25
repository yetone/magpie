package gui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// The Routing page draws a Remote magpie's group through StagePlan: a
// member with no name of its own is a custom provider there.
func TestRemotePlanForThePageNamesNoAddress(t *testing.T) {
	sandboxHome(t)
	studio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != provider.RemotePlanPath {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"home","ref":"group/home","name":"Home","routing":"order","members":[`+
			`{"provider":"10-0-0-5","name":"10.0.0.5","model":"m3","kind":"provider","n":1,"ready":1},{"provider":"relay","name":"Relay","model":"m1","kind":"provider","n":1,"ready":1}]}`)
	}))
	defer studio.Close()
	id, err := provider.Add(provider.Provider{ID: "studio", Name: "Studio", Preset: provider.RemoteMagpiePreset, Key: "sk-magpie-x", Chat: strings.TrimPrefix(studio.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	traceRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/gateway/remote-plan?provider="+id+"&model=group/home", nil))
	if b := w.Body.String(); w.Code != 200 || !strings.Contains(b, `"Custom provider"`) || !strings.Contains(b, `"Relay"`) || !strings.Contains(b, `"m3"`) {
		t.Fatalf("%d %s", w.Code, b)
	}
	testenv.EachString(t, w.Body.Bytes(), func(at, s string) {
		if strings.Contains(s, "10.0.0") || strings.Contains(s, "10-0-0") {
			t.Errorf("the page is told %s: %s", at, s)
		}
	})
}
