package gui

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/provider"
)

// Trust its certificate… asks the address in the form, whichever of the
// provider's it is, with chat at http://: its Decisions URL, its Image and
// video URL or a backup address, typed and not saved yet.
func TestPeekCertAsksTheAddressTyped(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	// the certificate is taken unchecked by netproxy's transport
	was, base := http.DefaultClient.Transport, http.DefaultTransport.(*http.Transport).Clone()
	http.DefaultClient.Transport = netproxy.Dispatch(base)
	t.Cleanup(func() { http.DefaultClient.Transport = was; base.CloseIdleConnections() })
	if err := provider.Save(provider.Provider{ID: "box", Name: "Box", Chat: "http://127.0.0.1:9/v1", Key: "k", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	for field, v := range map[string]any{
		"decisions": srv.URL + "/v1",
		"mediaURL":  srv.URL + "/v3",
		"addresses": []string{srv.URL + "/v1"},
	} {
		body, _ := json.Marshal(map[string]any{"id": "box", "typed": true, "chat": "http://127.0.0.1:9/v1", field: v})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/peekcert", strings.NewReader(string(body))))
		var seen provider.ServerCertSeen
		if err := json.Unmarshal(w.Body.Bytes(), &seen); w.Code != 200 || err != nil {
			t.Errorf("%s: %d %s", field, w.Code, w.Body)
			continue
		}
		if want := netproxy.CertSHA256(srv.Certificate()); seen.SHA256 != want {
			t.Errorf("%s: saw %q, the server's is %q", field, seen.SHA256, want)
		}
	}
}

// The editor's list of a provider's addresses (app.js' addresses), which
// its certificate rows go by, has every field provider.UncheckedHosts
// takes: one left out had its row hidden and a Save clear its pin.
func TestEditorListsEveryAddress(t *testing.T) {
	js, err := os.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^  const addresses = \(\) => .*$`).Find(js)
	if line == nil {
		t.Fatal("app.js has no addresses()")
	}
	typ, n := reflect.TypeFor[provider.Provider](), 0
	for i := range typ.NumField() {
		if !typ.Field(i).IsExported() {
			continue
		}
		var p provider.Provider
		switch f := reflect.ValueOf(&p).Elem().Field(i); f.Interface().(type) {
		case string:
			f.SetString("https://box.lan/v1")
		case []string:
			f.Set(reflect.ValueOf([]string{"https://box.lan/v1"}))
		default:
			continue
		}
		if len(p.UncheckedHosts()) == 0 {
			continue
		}
		n++
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		if !regexp.MustCompile(`\b` + name + `\b`).Match(line) {
			t.Errorf("the editor's addresses() leaves out %s: %s", name, line)
		}
	}
	if n < 8 {
		t.Fatalf("only %d address fields found", n)
	}
}
