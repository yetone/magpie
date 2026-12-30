package davsync

import (
	"context"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// A subscription removed on every computer left its model picks in the
// synced providers. With no account it has no row under Providers, so
// nothing could remove them and the sync said for ever that it isn't
// signed in here (CyberCaius on Discord). ForgetPicks removes them here and
// the next sync takes them from the other computers; a provider with a key
// is never touched, and a computer that follows the server is refused.
func TestForgetPicksReachesEveryComputer(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse"}
	now := func() {
		t.Helper()
		if err := Now(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	ids := func() []string {
		t.Helper()
		ps, err := provider.Stored()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range ps {
			out = append(out, p.ID)
		}
		return out
	}
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(provider.Path(), []byte(`{"providers":[
		{"id":"claude","models":["claude-opus-4-8"]},
		{"id":"acme","name":"Acme","chat":"https://acme.example.invalid/v1","key":"sk-acme"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	Configure(cfg)
	now()
	b.use(t)
	Configure(cfg)
	now()
	if got := Status().SignIn; !slices.Equal(got, []string{"claude"}) {
		t.Fatalf("b's status names %v, want claude", got)
	}

	// one with a key isn't a sign-in's leftover
	if err := ForgetPicks([]string{"acme"}); err == nil {
		t.Error("a provider with a key was taken for a subscription not signed in")
	}
	// a computer that follows the server would be given them again
	if err := SetFollowServer(true); err != nil {
		t.Fatal(err)
	}
	if err := ForgetPicks([]string{"claude"}); err == nil {
		t.Error("a computer that follows the server removed them on its own")
	}
	if err := SetFollowServer(false); err != nil {
		t.Fatal(err)
	}
	if got := ids(); !slices.Equal(got, []string{"claude", "acme"}) {
		t.Fatalf("after the refusals b keeps %v", got)
	}

	if err := ForgetPicks([]string{"claude"}); err != nil {
		t.Fatal(err)
	}
	now()
	if got := Status().SignIn; len(got) != 0 {
		t.Errorf("b's status still names %v", got)
	}
	if got := ids(); !slices.Equal(got, []string{"acme"}) {
		t.Errorf("b keeps %v, want acme alone", got)
	}
	a.use(t)
	now()
	if got := ids(); !slices.Equal(got, []string{"acme"}) {
		t.Errorf("a keeps %v after its sync, want acme alone", got)
	}
	if got := Status().SignIn; len(got) != 0 {
		t.Errorf("a's status still names %v", got)
	}
	b.use(t)
	now()
	if got := ids(); !slices.Equal(got, []string{"acme"}) {
		t.Errorf("a's sync gave b %v again", got)
	}
}
