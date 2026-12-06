package plugin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

// A plugin that hands back a list of its own and says why beside the mark
// (Symbol.for("magpie.fellBackWhy"), as agy-cli says "agy isn't signed
// in") is shown saying that, for the provider and each account: the host's
// own guess, "the plugin couldn't get its vendor's list", read as a failure
// while agy was still answering (DistantGuy on Discord). A why that is
// empty or blank says nothing, and the host's own words stand.
func TestFallenBackListSaysThePluginsWhy(t *testing.T) {
	for _, c := range []struct{ name, why string }{
		{"said", "agy isn't signed in, so it can't list this account's models. Sign in again."},
		{"empty", ""},
		{"blank", "  "},
	} {
		t.Run(c.name, func(t *testing.T) {
			sandbox(t)
			t.Setenv("FAKE_MODELS_THROW", "why")
			t.Setenv("FAKE_WHY", c.why)
			Restart()
			provMu.Lock()
			provCache = nil
			provMu.Unlock()
			// the vendor's list never comes: every ask is hung up on
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, _, _ := w.(http.Hijacker).Hijack()
				conn.Close()
			}))
			defer srv.Close()
			t.Setenv("FAKE_MODELS", srv.URL+"/models")
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			abs, _ := filepath.Abs("testdata/fake/index.js")
			if _, err := Add(ctx, abs); err != nil {
				t.Fatal(err)
			}
			for _, k := range []string{"k1", "k2"} {
				if _, err := APIKey(ctx, "fakeco", 0, nil, k, NewAccount); err != nil {
					t.Fatal(err)
				}
			}
			ps, err := Providers(ctx)
			if err != nil || len(ps) != 1 || len(ps[0].Accounts) != 2 {
				t.Fatalf("Providers = %+v, %v", ps, err)
			}
			says := func(what string, fellBack bool, listError string) {
				t.Helper()
				if !fellBack || listError == "" {
					t.Fatalf("%s fell back saying %q (fellBack %v)", what, listError, fellBack)
				}
				if c.why != "" && c.why != "  " && listError != c.why {
					t.Fatalf("%s says %q, want the plugin's %q", what, listError, c.why)
				}
				if (c.why == "" || c.why == "  ") && listError == c.why {
					t.Fatalf("%s says the plugin's blank why %q", what, listError)
				}
			}
			says("the provider", ps[0].FellBack, ps[0].ListError)
			for _, a := range ps[0].Accounts {
				says("account "+a.Key, a.FellBack, a.ListError)
			}
		})
	}
}
