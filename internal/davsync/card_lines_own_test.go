package davsync

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// The lines a routing group's card shows (its Tokens row, its saving
// line, Routing savings' small cards and panel, and whether its names open
// their settings) are this computer's own, as its menu bar is (chen on
// Discord: the Tokens row and the saving line hidden with Hide this line
// came back, and Settings' On didn't bring the line back). A sync that
// brings another computer's settings in leaves them as this one has them,
// and a hide here is not a change that goes up.
func TestCardLinesStayOnEachComputer(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true, Agents: true}
	now := func(t *testing.T) {
		t.Helper()
		if err := Now(ctx); err != nil {
			t.Fatal(err)
		}
		if v := Status(); v.Error != "" {
			t.Fatalf("sync: %q", v.Error)
		}
	}
	hidden := settings.Settings{NoSavings: true, NoSavingsCard: true, NoSavingsPanel: true, NoGroupSavings: true, NoGroupTokens: true, NoNameLinks: true}
	lines := func(s settings.Settings) []bool {
		return []bool{s.NoSavings, s.NoSavingsCard, s.NoSavingsPanel, s.NoGroupSavings, s.NoGroupTokens, s.NoNameLinks}
	}
	same := func(s settings.Settings, want settings.Settings) bool {
		return s.NoSavings == want.NoSavings && s.NoSavingsCard == want.NoSavingsCard && s.NoSavingsPanel == want.NoSavingsPanel &&
			s.NoGroupSavings == want.NoGroupSavings && s.NoGroupTokens == want.NoGroupTokens && s.NoNameLinks == want.NoNameLinks
	}

	// a, every line shown, syncs first
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	if err := settings.Save(settings.Settings{Theme: "dark"}); err != nil {
		t.Fatal(err)
	}
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	now(t)

	// b joins with its lines hidden: a's settings come in, b's lines stay
	// hidden
	b.use(t)
	if err := settings.Save(hidden); err != nil {
		t.Fatal(err)
	}
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	now(t)
	Dismiss()
	if s := settings.Load(); s.Theme != "dark" || !same(s, hidden) {
		t.Fatalf("b joining: theme %q, lines hidden %v", s.Theme, lines(s))
	}
	// and b's hide is no change of the setup: nothing goes up for it
	puts := fake.puts
	now(t)
	if fake.puts != puts {
		t.Fatalf("b's own lines went up: %d puts, was %d", fake.puts, puts)
	}

	// a changes its theme, which comes in at b: b's lines stay hidden
	a.use(t)
	now(t)
	if s := settings.Load(); !same(s, settings.Settings{}) {
		t.Fatalf("a took b's lines: %v", lines(s))
	}
	s := settings.Load()
	s.Theme = "light"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	now(t)
	b.use(t)
	now(t)
	if s := settings.Load(); s.Theme != "light" || !same(s, hidden) {
		t.Fatalf("b after a's change: theme %q, lines hidden %v", s.Theme, lines(s))
	}

	// b shows its lines again (Settings' On), and a hides its own: a's
	// copy, coming in at b, never hides b's again
	if err := settings.Save(settings.Settings{Theme: "light"}); err != nil {
		t.Fatal(err)
	}
	now(t)
	a.use(t)
	now(t)
	hiddenA := hidden
	hiddenA.Theme = "system"
	if err := settings.Save(hiddenA); err != nil {
		t.Fatal(err)
	}
	now(t)
	b.use(t)
	now(t)
	if s := settings.Load(); s.Theme != "system" || !same(s, settings.Settings{}) {
		t.Fatalf("b's On undone by a's copy: theme %q, lines hidden %v", s.Theme, lines(s))
	}
}
