package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// AskRemoteRoute asks a Remote magpie for one of its routes with the key
// the try went with, found by its fingerprint among the provider's keys,
// off ones too; what the remote answers instead of a route is an error
// that says why, never an empty route (enocxzlw on X).
func TestAskRemoteRoute(t *testing.T) {
	var status int
	var body, sent, asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent, asked = r.Header.Get("Authorization"), r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	p := Provider{ID: "office", Name: "Office", Preset: RemoteMagpiePreset, Key: "sk-main", Keys: []KeyAccount{{Key: "sk-second", Off: true}}, Anthropic: srv.URL}
	at := time.Unix(1797000000, 0)

	status, body = 200, `{"route":{"model":"rc/m","tries":[{"model":"ra/m","status":429,"fail":"rate","done":true}]}}`
	got, err := AskRemoteRoute(context.Background(), p, KeyID("sk-second"), 42, at)
	if err != nil || !strings.Contains(string(got), `"rc/m"`) {
		t.Fatalf("route: %s, %v", got, err)
	}
	if sent != "Bearer sk-second" || asked != RemoteRoutePath+"?at=1797000000&id=42" {
		t.Errorf("asked %s with %q", asked, sent)
	}
	if _, err := AskRemoteRoute(context.Background(), p, KeyID("sk-gone"), 42, at); err == nil || err.Error() != errRemoteRouteKey {
		t.Errorf("a key no longer in the provider: %v", err)
	}
	for _, c := range []struct {
		status int
		body   string
		want   string
	}{
		{404, `{"error":{"message":"no route"}}`, errRemoteNoRoute},
		// a magpie before routes by id asks for a session
		{400, `{"error":{"message":"name the session"}}`, errRemoteNoRoute},
		{200, `{"session":"","route":null}`, errRemoteNoRoute},
		{200, `not json`, errRemoteNoRoute},
		{403, `{}`, errRemoteNotShared},
		{401, `{}`, errRemoteKey},
		{502, `{}`, "remote magpie answered 502"},
	} {
		status, body = c.status, c.body
		if got, err := AskRemoteRoute(context.Background(), p, KeyID("sk-main"), 42, at); err == nil || err.Error() != c.want {
			t.Errorf("%d %s: %s, %v; want %q", c.status, c.body, got, err, c.want)
		}
	}
	srv.Close()
	if _, err := AskRemoteRoute(context.Background(), p, KeyID("sk-main"), 42, at); err == nil || !strings.HasPrefix(err.Error(), errRemoteUnreachable) {
		t.Errorf("unreachable: %v", err)
	}
}
