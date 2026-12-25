package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// A caller the gateway is shared with (a gateway key, from the LAN or
// through Tailscale Serve) isn't told which of the owner's providers and
// models answered: no reply to it carries X-Magpie-Provider or
// X-Magpie-Model, whole or streamed, on any route (an X user sharing
// magpie asked to take them off). Nor the vendor's names for the owner's
// organization or account, which the native route would hand on. An
// agent on this computer with no key is still told all of it (#822), and
// another magpie, whose Remote magpie provider reads them, is told the
// routing but not the owner.
func TestSharedCallerToldNoRouting(t *testing.T) {
	fresh(t)
	newSharedVendor(t)
	_, secrets := newCaller(t, "Mem")
	if err := settings.Save(settings.Settings{LAN: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settings.Save(settings.Settings{}) })
	told := func(res *http.Response) bool {
		return res.Header.Get(providerHeader) != "" || res.Header.Get(modelHeader) != "" || res.Header.Get(routeHeader) != ""
	}
	owner := func(res *http.Response) []string {
		var got []string
		for k := range vendorOwner {
			if res.Header.Get(k) != "" {
				got = append(got, k)
			}
		}
		return got
	}
	callers := sharedCallers(t, secrets[0])
	// the same key from this computer
	here := httptest.NewServer(lanGuard(New().Handler()))
	t.Cleanup(here.Close)
	callers["keyed here"] = func(path, body string, more ...string) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequest("POST", here.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+secrets[0])
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, b
	}
	for name, send := range callers {
		for _, c := range sharedRequests {
			res, b := send(c.path, c.body)
			if res.StatusCode != http.StatusOK {
				t.Errorf("%s %s: %d %s", name, c.path, res.StatusCode, b)
				continue
			}
			if told(res) {
				t.Errorf("%s %s: told %s=%q %s=%q %s=%q", name, c.path, providerHeader, res.Header.Get(providerHeader), modelHeader, res.Header.Get(modelHeader), routeHeader, res.Header.Get(routeHeader))
			}
			if o := owner(res); len(o) > 0 {
				t.Errorf("%s %s: told the owner in %v", name, c.path, o)
			}
		}
	}

	// another magpie, with the same key, is told
	res, b := callers["lan"]("/v1/chat/completions", sharedRequests[0].body, "User-Agent", "magpie/0.1.9999")
	if res.StatusCode != http.StatusOK || res.Header.Get(providerHeader) != "fake" || res.Header.Get(modelHeader) != "fake/m1" {
		t.Errorf("another magpie: %d %v %s", res.StatusCode, res.Header, b)
	}
	native := sharedRequests[len(sharedRequests)-1]
	if res, b := callers["lan"](native.path, native.body, "User-Agent", "magpie/0.1.9999"); res.StatusCode != http.StatusOK || len(owner(res)) > 0 {
		t.Errorf("another magpie, native: %d told the owner in %v %s", res.StatusCode, owner(res), b)
	}
	// an agent on this computer with no key is told
	for _, c := range sharedRequests {
		req, _ := http.NewRequest("POST", here.URL+c.path, strings.NewReader(c.body))
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if c.path == native.path {
			// the vendor's answer as it came, as the caller asked
			if res.StatusCode != http.StatusOK || len(owner(res)) != len(vendorOwner) {
				t.Errorf("here, no key, native: %d %v %s", res.StatusCode, res.Header, b)
			}
			continue
		}
		if c.path == "/v1/embeddings" || c.path == "/v1/rerank" || c.path == "/v1/messages/count_tokens" {
			continue // they name no member
		}
		if res.StatusCode != http.StatusOK || res.Header.Get(providerHeader) != "fake" || !strings.HasPrefix(res.Header.Get(modelHeader), "fake/") {
			t.Errorf("here, no key, %s: %d %s=%q %s=%q %s", c.path, res.StatusCode, providerHeader, res.Header.Get(providerHeader), modelHeader, res.Header.Get(modelHeader), b)
		}
	}
}
