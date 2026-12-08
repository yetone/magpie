package mcpauth_test

import (
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/mcpauth/mcpauthtest"
)

// The user's own app (Ampcode's static client) needs offline_access for a
// refresh token even though neither its 401 nor its resource metadata
// names a scope (#9133)
func TestStaticAppOfflineScope(t *testing.T) {
	for _, c := range []struct {
		name      string
		scopes    []string
		offline   bool
		wantScope string
	}{
		{name: "empty scope", scopes: []string{}, offline: true, wantScope: "offline_access"},
		{name: "empty scope without offline support", scopes: []string{}, wantScope: ""},
		{name: "explicit scopes", scopes: []string{"openid", "profile"}, offline: true, wantScope: "openid profile offline_access"},
		{name: "offline already requested", scopes: []string{"openid", "offline_access"}, offline: true, wantScope: "openid offline_access"},
		{name: "explicit scopes without offline support", scopes: []string{"read", "write"}, wantScope: "read write"},
		{name: "explicit offline without advertised support", scopes: []string{"read", "offline_access"}, wantScope: "read offline_access"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home(t)
			f := mcpauthtest.New(t)
			f.OpenID, f.NoRegistration, f.Scopes, f.ExpiresIn = c.offline, true, c.scopes, 60
			f.AddApp("static-client", "")
			st, err := mcpauth.StartWith(t.Context(), "ampcode", f.URL, &mcpauth.App{ClientID: "static-client"})
			if err != nil {
				t.Fatal(err)
			}
			defer mcpauth.Cancel(st.ID)
			u, err := url.Parse(st.URL)
			if err != nil {
				t.Fatal(err)
			}
			if got := u.Query()["scope"]; (c.wantScope == "" && len(got) != 0) || (c.wantScope != "" && (len(got) != 1 || got[0] != c.wantScope)) {
				t.Errorf("authorization scope = %q, want %q", got, c.wantScope)
			}
			if got := u.Query().Get("client_id"); got != "static-client" {
				t.Fatalf("client_id = %q", got)
			}
			resp, err := http.Get(st.URL)
			if err != nil {
				t.Fatal(err)
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if got, _ := mcpauth.Progress(st.ID); resp.StatusCode != http.StatusOK || got.State != "done" {
				t.Fatalf("sign-in status = %d, state = %s, error = %s", resp.StatusCode, got.State, got.Error)
			}
			old, ok := mcpauth.Get("ampcode")
			if !ok || old.Access == "" || old.Refresh == "" || old.Scope != c.wantScope || old.ClientID != "static-client" || old.AuthMethod != "none" {
				t.Fatalf("sign-in record = %+v", old)
			}
			tok, err := mcpauth.Token(t.Context(), "ampcode")
			if err != nil || tok == "" || tok == old.Access || f.RefreshAsked() != 1 {
				t.Fatalf("renewal = %q, %v, requests = %d", tok, err, f.RefreshAsked())
			}
			renewed, ok := mcpauth.Get("ampcode")
			if !ok || renewed.Dead || renewed.Access != tok || renewed.Refresh == "" || renewed.Refresh == old.Refresh || renewed.Scope != c.wantScope {
				t.Fatalf("renewed record = %+v", renewed)
			}
			if len(f.Registered) != 0 || f.Exchanged != 1 || f.Refreshed != 1 {
				t.Fatalf("registered = %d, exchanged = %d, refreshed = %d", len(f.Registered), f.Exchanged, f.Refreshed)
			}
		})
	}
}

// magpie's own registration asks for refresh_token in its grant_types, so a
// server naming no scope is still asked for its default, in the registration
// and the sign-in page alike: offline_access alone could narrow what a
// working sign-in is granted (#9133)
func TestRegisteredClientKeepsDefaultScope(t *testing.T) {
	home(t)
	f := mcpauthtest.New(t)
	f.OpenID, f.Scopes = true, []string{}
	st, err := mcpauth.Start(t.Context(), "roam", f.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer mcpauth.Cancel(st.ID)
	u, err := url.Parse(st.URL)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := u.Query()["scope"]; ok {
		t.Errorf("authorization scope = %q, want none", got)
	}
	if len(f.Registered) != 1 {
		t.Fatalf("registered = %d", len(f.Registered))
	}
	if got, ok := f.Registered[0]["scope"]; ok {
		t.Errorf("registration scope = %v, want none", got)
	}
}
