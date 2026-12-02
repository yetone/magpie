package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// fakeMover moves a made-up built-in, "fakeco", whose accounts keep a
// token in logins.json, onto the test plugin: the token is the plugin's
// refresh token.
func fakeMover(t *testing.T) {
	t.Helper()
	movers["fakeco"] = &mover{
		pkg:    "fake",
		agents: []string{"fakeco"},
		out: func() ([]Moving, error) {
			var out []Moving
			for _, l := range sideLogins("fakeco", "", func(l savedLogin) bool { return fakeToken(l) != "" }) {
				out = append(out, Moving{User: l.User, First: l.Active, On: l.On, Lapsed: l.saved.Lapsed != "", Plan: l.Plan, Auth: map[string]any{
					"type": "oauth", "refresh": fakeToken(l.saved), "access": "a", "expires": 9e15, "accountId": l.User,
				}})
			}
			return out, nil
		},
		back: func(ls []savedLogin, user string, auth map[string]any) ([]savedLogin, string, error) {
			if user == "" {
				user = str(auth["accountId"])
			}
			i := backInto(&ls, "fakeco", user)
			ls[i].Auth = json.RawMessage(jsonText(map[string]string{"token": str(auth["refresh"])}))
			return ls, ls[i].User, nil
		},
	}
	oldInstall, oldImport := installPlugin, importAuth
	installPlugin = func(context.Context, string, string) error { return nil }
	// a sign-in "r-noimport" is one the plugin won't keep, failing the
	// move part way, after the accounts before it went over
	importAuth = func(ctx context.Context, id string, auth map[string]any) (string, error) {
		if auth["refresh"] == "r-noimport" {
			return "", errors.New("FakeCo won't keep this sign-in")
		}
		return plugin.Import(ctx, id, auth)
	}
	t.Cleanup(func() {
		delete(movers, "fakeco")
		installPlugin, importAuth = oldInstall, oldImport
	})
}

func fakeToken(l savedLogin) string {
	var a struct{ Token string }
	_ = json.Unmarshal(l.Auth, &a)
	return a.Token
}

func fakeLogin(user, token string, first, on bool) savedLogin {
	return savedLogin{Agent: "fakeco", User: user, First: first, On: on, Auth: json.RawMessage(jsonText(map[string]string{"token": token}))}
}

func fakeSaved(t *testing.T) map[string]savedLogin {
	t.Helper()
	out := map[string]savedLogin{}
	for _, l := range readLogins() {
		if l.Agent == "fakeco" {
			out[l.User] = l
		}
	}
	return out
}

// A built-in moves onto its plugin only when every account works through
// it and it serves every model in use; anything short of that puts the
// built-in back as it was, with the tokens the plugin renewed meanwhile.
// Moved, the plugin has the accounts in the user's order; moved back, the
// built-in has them again, fresh tokens and order included.
func TestMoveToPlugin(t *testing.T) {
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	fakeMover(t)
	movers["fakeco"].pkg = abs
	reset := func(ls ...savedLogin) {
		t.Helper()
		_ = plugin.SignOut(ctx, "fakeco", "")
		os.Remove(migrationsPath())
		loginsMu.Lock()
		if err := writeLogins(ls); err != nil {
			t.Fatal(err)
		}
		loginsMu.Unlock()
	}
	pluginUsers := func() []string {
		pp, _ := pluginOfAgent("plugin:fakeco")
		pp.Accounts = nil
		for _, p := range plugin.Cached() {
			if p.ID == "fakeco" {
				pp = p
			}
		}
		var out []string
		for _, l := range pluginLogins(pp) {
			s := l.User
			if l.On {
				s += "+"
			}
			out = append(out, s)
		}
		return out
	}

	// an account the vendor refuses goes along: the built-in is retired,
	// so nothing an account does holds the move back
	reset(fakeLogin("a@fake", "rot-a", false, true), fakeLogin("c@fake", "r-dead", false, true))
	if err := Move(ctx, "fakeco"); err != nil || !Moved("fakeco") {
		t.Fatalf("Move with a refused account = %v", err)
	}
	if got := strings.Join(pluginUsers(), " "); got != "a@fake+ c@fake+" {
		t.Fatalf("the plugin's accounts after moving a refused one: %s", got)
	}

	// a sign-in the plugin won't keep: nothing moves, and the one that went
	// over before it comes back
	reset(fakeLogin("a@fake", "rot-a", false, true), fakeLogin("c@fake", "r-noimport", false, true))
	err := Move(ctx, "fakeco")
	if err == nil || !strings.Contains(err.Error(), "c@fake") {
		t.Fatalf("Move with a sign-in the plugin won't keep = %v", err)
	}
	if m, _ := MigrationOf("fakeco"); m.State != MoveFailed || Moved("fakeco") {
		t.Fatalf("after a failed move: %+v", m)
	}
	if s := fakeSaved(t); !strings.HasPrefix(fakeToken(s["a@fake"]), "rot-a") || fakeToken(s["c@fake"]) != "r-noimport" {
		t.Fatalf("the built-in's accounts after a failed move: %+v", s)
	}
	if plugin.SignedIn("fakeco") {
		t.Fatal("the plugin kept an account of a failed move")
	}

	// an account signed in through the plugin already gets back what it had
	reset(fakeLogin("a@fake", "r-a", false, true), fakeLogin("c@fake", "r-noimport", false, true))
	if _, err := plugin.Import(ctx, "fakeco", map[string]any{"type": "oauth", "refresh": "r-mine", "access": "a", "expires": 9e15, "accountId": "a@fake"}); err != nil {
		t.Fatal(err)
	}
	if err := Move(ctx, "fakeco"); err == nil {
		t.Fatal("moved a sign-in the plugin won't keep")
	}
	if a := plugin.Auths("fakeco"); len(a) != 1 || a["fakeco"]["refresh"] != "r-mine" {
		t.Fatalf("the plugin's own account after a failed move: %v", a)
	}

	// a move through: b first, a on behind it, d off; a lapsed one goes
	// along untried
	reset(fakeLogin("a@fake", "rot-a", false, true), fakeLogin("b@fake", "r-b", true, true), func() savedLogin { l := fakeLogin("d@fake", "r-d", false, false); l.Plan = "Fake Max"; return l }(),
		func() savedLogin { l := fakeLogin("e@fake", "r-dead", false, false); l.Lapsed = "expired"; return l }())
	if err := Move(ctx, "fakeco"); err != nil {
		t.Fatal(err)
	}
	if !Moved("fakeco") || PluginID("fakeco") != "fakeco" {
		t.Fatal("not moved")
	}
	if s := fakeSaved(t); len(s) != 0 {
		t.Fatalf("the built-in kept its accounts in logins.json: %v", s)
	}
	if m, _ := MigrationOf("fakeco"); len(m.Backup) != 4 || len(m.Accounts) != 4 {
		t.Fatalf("the move's record: %+v", m)
	}
	if got := strings.Join(pluginUsers(), " "); got != "b@fake+ a@fake+ d@fake e@fake" {
		t.Fatalf("the plugin's accounts: %s", got)
	}
	// each keeps the plan it showed, and a refused one stays marked so
	for _, l := range pluginLogins(mustPlugin(t)) {
		if (l.User == "d@fake") != (l.Plan == "Fake Max") || (l.User == "e@fake") != (l.Lapsed != "") {
			t.Fatalf("moved %s: plan %q, lapsed %q", l.User, l.Plan, l.Lapsed)
		}
	}
	if err := Move(ctx, "fakeco"); err != nil {
		t.Fatalf("moving again: %v", err)
	}
	// a built-in with no usage card of its own (Devin) keeps the plugin's
	cards := 0
	qs := fetchSubscriptionUsage(context.Background())
	for _, q := range qs {
		if q.Provider == "fakeco" {
			cards++
		}
	}
	if cards == 0 {
		t.Fatalf("the moved plugin's accounts show no usage: moved %v, plugins %d, logins %d, cards %+v",
			Moved("fakeco"), len(plugin.Cached()), len(pluginUsageLogins(mustPlugin(t))), qs)
	}

}

// A move cut short (magpie quit mid-way) is put back before it is tried
// again, and a failed one waits before magpie tries it by itself again:
// hours while the built-in serves its accounts, minutes once it is retired.
func TestMoveCutShort(t *testing.T) {
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	fakeMover(t)
	movers["fakeco"].pkg = abs
	retiring = func() []string { return []string{"fakeco"} }
	t.Cleanup(func() { retiring = MovableIDs })
	loginsMu.Lock()
	_ = writeLogins([]savedLogin{fakeLogin("a@fake", "rot-a", false, true)})
	loginsMu.Unlock()

	// cut short after a's sign-in went over and the plugin renewed it
	key, err := plugin.Import(ctx, "fakeco", map[string]any{"type": "oauth", "refresh": "rot-a+", "access": "a", "expires": 9e15, "accountId": "a@fake"})
	if err != nil {
		t.Fatal(err)
	}
	// as a move records it: the sign-in sent, which the built-in still has
	out, _ := movers["fakeco"].out()
	_ = setMigration("fakeco", func(m *Migration) {
		*m = Migration{State: MoveMoving, At: time.Now(), Accounts: []movedAccount{{Key: key, User: "a@fake", Sent: signinHash(out[0].Auth)}}}
	})
	if movingNow("fakeco") && len(pluginAccounts()) != 0 {
		t.Fatal("a plugin provider mid-move is listed")
	}
	// the move fails now (a sign-in the plugin won't keep): put back,
	// with the renewed token
	loginsMu.Lock()
	_ = writeLogins(append(readLogins(), fakeLogin("n@fake", "r-noimport", false, true)))
	loginsMu.Unlock()
	if errs := MoveRetiring(ctx); errs["fakeco"] == nil {
		t.Fatal("moved a sign-in the plugin won't keep")
	}
	if s := fakeSaved(t); !strings.HasPrefix(fakeToken(s["a@fake"]), "rot-a+") || plugin.SignedIn("fakeco") {
		t.Fatalf("after putting back a move cut short: %+v", s)
	}
	// failed just now: not tried again by itself until moveRetry has gone
	loginsMu.Lock()
	_ = writeLogins(slices.DeleteFunc(readLogins(), func(l savedLogin) bool { return l.User == "n@fake" }))
	loginsMu.Unlock()
	if errs := MoveRetiring(ctx); len(errs) != 0 || Moved("fakeco") {
		t.Fatalf("tried again at once: %v", errs)
	}
	// past retiredRetry, still within moveRetry: the built-in serves its
	// accounts yet, so it waits the hours
	_ = setMigration("fakeco", func(m *Migration) { m.At = time.Now().Add(-retiredRetry - time.Minute) })
	if errs := MoveRetiring(ctx); len(errs) != 0 || Moved("fakeco") {
		t.Fatalf("a built-in still serving it tried again within moveRetry: %v", errs)
	}
	if d := nextRetiringRun(); d != time.Hour {
		t.Fatalf("the next run with no retired built-in failed: %s, not an hour", d)
	}
	// retired, nothing serves its accounts: tried again after retiredRetry,
	// the run brought forward to it
	retiredBuiltins["fakeco"] = true
	t.Cleanup(func() { delete(retiredBuiltins, "fakeco") })
	_ = setMigration("fakeco", func(m *Migration) { m.At = time.Now() })
	if d := nextRetiringRun(); d > retiredRetry || d < retiredRetry-time.Minute {
		t.Fatalf("the next run after a retired built-in's failed move: %s, not %s", d, retiredRetry)
	}
	if errs := MoveRetiring(ctx); len(errs) != 0 || Moved("fakeco") {
		t.Fatalf("a retired built-in tried again at once: %v", errs)
	}
	_ = setMigration("fakeco", func(m *Migration) { m.At = time.Now().Add(-retiredRetry - time.Minute) })
	if errs := MoveRetiring(ctx); errs["fakeco"] != nil || !Moved("fakeco") {
		t.Fatalf("a retired built-in after retiredRetry: %v", errs)
	}
	// a magpie that stopped between the record and logins.json: tidied
	loginsMu.Lock()
	_ = writeLogins(append(readLogins(), fakeLogin("late@fake", "r-l", false, true)))
	loginsMu.Unlock()
	MoveRetiring(ctx)
	if m, _ := MigrationOf("fakeco"); len(fakeSaved(t)) != 0 || len(m.Backup) != 2 {
		t.Fatalf("not tidied: %v, %+v", fakeSaved(t), m.Backup)
	}
}

func mustPlugin(t *testing.T) plugin.Provider {
	t.Helper()
	for _, p := range plugin.Cached() {
		if p.ID == "fakeco" {
			return p
		}
	}
	t.Fatal("no fakeco plugin provider")
	return plugin.Provider{}
}

// Putting back a move keeps the newer of the two sign-ins: the plugin's
// when it renewed one, the built-in's when that renewed it meanwhile (a
// request went to it), none when neither did.
func TestPutBackKeepsNewer(t *testing.T) {
	bun := testenv.Bun(t)
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	fakeMover(t)
	mv := movers["fakeco"]
	sent := func(tok, user string) string {
		return signinHash(map[string]any{"type": "oauth", "refresh": tok, "access": "a", "expires": 9e15, "accountId": user})
	}
	for _, c := range []struct {
		name, builtin, plugin, want string
	}{
		{"the plugin renewed it", "rot-a", "rot-a+", "rot-a+"},
		{"the built-in renewed it", "rot-b", "rot-a+", "rot-b"},
		{"neither did", "rot-a", "rot-a", "rot-a"},
	} {
		loginsMu.Lock()
		_ = writeLogins([]savedLogin{fakeLogin("a@fake", c.builtin, false, true)})
		loginsMu.Unlock()
		key, err := plugin.Import(ctx, "fakeco", map[string]any{"type": "oauth", "refresh": c.plugin, "access": "a", "expires": 9e15, "accountId": "a@fake"})
		if err != nil {
			t.Fatal(err)
		}
		_ = setMigration("fakeco", func(m *Migration) {
			*m = Migration{State: MoveMoving, At: time.Now(), Accounts: []movedAccount{{Key: key, User: "a@fake", Sent: sent("rot-a", "a@fake")}}}
		})
		putBack(ctx, "fakeco", mv, "")
		if s := fakeSaved(t); fakeToken(s["a@fake"]) != c.want || plugin.SignedIn("fakeco") {
			t.Fatalf("%s: %+v", c.name, s)
		}
		if m, _ := MigrationOf("fakeco"); m.State != MoveFailed {
			t.Fatalf("%s: %+v", c.name, m)
		}
	}
}

// A retired built-in shows no card of its own, even with an account of it
// still on this machine, unmoved, and signs in no more: an account signed
// in to there would be served by nothing.
func TestRetiredBuiltinQuiet(t *testing.T) {
	claudeHome(t)
	loginsMu.Lock()
	_ = writeLogins([]savedLogin{{Agent: "zed", User: "left@example.com", On: true, First: true, Auth: []byte(`{"userId":"u1","accessToken":"a"}`)}})
	loginsMu.Unlock()
	if !BuiltinRetired("zed") {
		t.Fatal("zed isn't retired")
	}
	for _, q := range fetchSubscriptionUsage(context.Background()) {
		if q.Provider == "zed" {
			t.Fatalf("a card of the retired built-in: %+v", q)
		}
	}
	if _, err := StartSignIn("zed"); err == nil || !strings.Contains(err.Error(), "plugin") {
		t.Fatalf("a sign-in to the retired built-in: %v", err)
	}
	if c := MoveCandidates(); len(c) != 1 || c[0].ID != "zed" || c[0].Accounts != 1 {
		t.Fatalf("the unmoved account isn't offered its move: %+v", c)
	}
}

// plugins#404 (Gruu6y): Grok moved onto its plugin, then the plugin, the
// provider and its sign-ins removed. migrations.json says "removed", but a
// login row of the built-in's left behind kept it a move candidate, and the
// Providers page said for good that its accounts hadn't moved yet, with a
// Move that would install the plugin again. Removed is the user's answer:
// no candidate, until the plugin is installed again (HandOver).
func TestRemovedPluginIsNoMoveCandidate(t *testing.T) {
	claudeHome(t)
	loginsMu.Lock()
	_ = writeLogins([]savedLogin{{Agent: "zed", User: "left@example.com", On: true, First: true, Auth: []byte(`{"userId":"u1","accessToken":"a"}`)}})
	loginsMu.Unlock()
	if c := MoveCandidates(); len(c) != 1 || c[0].ID != "zed" {
		t.Fatalf("the unmoved account isn't offered its move: %+v", c)
	}
	if err := setMigration("zed", func(m *Migration) {
		*m = Migration{State: MoveRemoved, Package: MovePackage("zed"), Installed: true}
	}); err != nil {
		t.Fatal(err)
	}
	if c := MoveCandidates(); len(c) != 0 {
		t.Fatalf("one whose plugin the user removed is still offered a move: %+v", c)
	}
	// one whose move failed still is, with why
	if err := setMigration("zed", func(m *Migration) { m.State, m.Err = MoveFailed, "boom" }); err != nil {
		t.Fatal(err)
	}
	if c := MoveCandidates(); len(c) != 1 || c[0].Error != "boom" {
		t.Fatalf("a failed move isn't offered again: %+v", c)
	}
}

// A moved built-in's plugin is updated to the version its move needs, as
// the built-in came up to date with magpie; one whose plugin the user
// removed isn't installed again.
func TestKeepMovedCurrent(t *testing.T) {
	claudeHome(t)
	fakeMover(t)
	movers["fakeco"].min = "0.2.0"
	var asked []string
	installPlugin = func(_ context.Context, pkg, min string) error {
		asked = append(asked, pkg+"@"+min)
		return nil
	}
	_ = setMigration("fakeco", func(m *Migration) { m.State = MoveRemoved })
	keepMovedCurrent(context.Background())
	if len(asked) != 0 {
		t.Fatalf("one whose plugin was removed was installed: %v", asked)
	}
	_ = setMigration("fakeco", func(m *Migration) { m.State = MovePlugin })
	keepMovedCurrent(context.Background())
	if strings.Join(asked, " ") != "fake@0.2.0" {
		t.Fatalf("asked %v, want fake@0.2.0", asked)
	}
}

// A moved built-in whose plugin the user turned off in Plugins is left
// alone without a word: AlanWu-lab (plugins#1886) turned antigravity's
// off, and "updating antigravity's plugin: ... is turned off in Plugins"
// was logged every hour. One the user pinned below the version its move
// needs is said once, not every hour.
func TestKeepMovedCurrentQuietForTheUsersChoice(t *testing.T) {
	claudeHome(t)
	real := installPlugin
	fakeMover(t)
	installPlugin = real
	movers["fakeco"].min = "0.2.0"
	_ = setMigration("fakeco", func(m *Migration) { m.State = MovePlugin })
	list := filepath.Join(filepath.Dir(plugin.Dir()), "plugins.json")
	if err := os.MkdirAll(filepath.Dir(list), 0o700); err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(plugin.Dir(), "node_modules", "fake")
	if err := os.MkdirAll(pkg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"fake","version":"0.1.5"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	oldAdd, oldUp, oldRaise := addPlugin, upgradePlugin, raisePlugin
	t.Cleanup(func() { addPlugin, upgradePlugin, raisePlugin = oldAdd, oldUp, oldRaise })
	var asked []string
	addPlugin = func(_ context.Context, spec string) (plugin.Entry, error) {
		asked = append(asked, "add "+spec)
		return plugin.Entry{}, nil
	}
	upgradePlugin = func(_ context.Context, name string) error {
		asked = append(asked, "upgrade "+name)
		return nil
	}
	raisePlugin = func(_ context.Context, name, version string) error {
		asked = append(asked, "raise "+name+" "+version)
		return nil
	}
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	t.Cleanup(func() { heldSaid.Delete("fakeco") })
	hourly := func(body string, hours int) string {
		t.Helper()
		if err := os.WriteFile(list, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		logged.Reset()
		for range hours {
			keepMovedCurrent(context.Background())
		}
		return logged.String()
	}

	if said := hourly(`{"plugins":[{"spec":"fake@latest","off":true}]}`, 3); said != "" {
		t.Fatalf("a plugin the user turned off was said of: %q", said)
	}
	if len(asked) != 0 {
		t.Fatalf("a plugin the user turned off was installed: %v", asked)
	}
	said := hourly(`{"plugins":[{"spec":"fake@0.1.5"}]}`, 3)
	if strings.Count(said, "updating fakeco's plugin: fake is pinned at fake@0.1.5; moving needs 0.2.0 or newer") != 1 {
		t.Fatalf("a pin below the move's version, three hours: %q, want it said once", said)
	}
	// the user lets it go and pins it again: said again
	hourly(`{"plugins":[{"spec":"fake@latest","off":true}]}`, 1)
	if said := hourly(`{"plugins":[{"spec":"fake@0.1.5"}]}`, 1); !strings.Contains(said, "is pinned at") {
		t.Fatalf("a pin made again was not said: %q", said)
	}
}

// The plugin a move installs is installed at the spec the user pinned, not at
// <pkg>@latest. Add installs what it is given and appends @latest to a bare
// package name, so handing it a bare name replaced the pin with the newest
// version behind the user's back, and switched one they turned off back on.
func TestInstallPluginKeepsTheUsersPin(t *testing.T) {
	claudeHome(t)
	// where plugin.Load reads the list from: settings.Dir(), the plugins
	// folder's parent. The installed package's package.json is what
	// plugin.Version reads, so it is where the plugins folder keeps it.
	list := filepath.Join(filepath.Dir(plugin.Dir()), "plugins.json")
	pkg := filepath.Join(plugin.Dir(), "node_modules", "fake")
	writeList := func(body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(list), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(list, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeInstalled := func(version string) {
		t.Helper()
		if err := os.MkdirAll(pkg, 0o700); err != nil {
			t.Fatal(err)
		}
		pj := `{"name":"fake","version":"` + version + `"}`
		if err := os.WriteFile(filepath.Join(pkg, "package.json"), []byte(pj), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeList(`{"plugins":[{"spec":"fake@0.1.5"}]}`)
	writeInstalled("0.1.5")
	oldAdd, oldUp, oldRaise := addPlugin, upgradePlugin, raisePlugin
	t.Cleanup(func() { addPlugin, upgradePlugin, raisePlugin = oldAdd, oldUp, oldRaise })
	var asked []string
	raisePlugin = func(_ context.Context, name, version string) error {
		asked = append(asked, "raise "+name+" "+version)
		return nil
	}
	addPlugin = func(_ context.Context, spec string) (plugin.Entry, error) {
		asked = append(asked, "add "+spec)
		return plugin.Entry{}, nil
	}
	upgradePlugin = func(_ context.Context, name string) error {
		asked = append(asked, "upgrade "+name)
		return nil
	}

	// what is installed is the user's pin, and the move needs newer: the
	// pin stays, and the move says why it can't go on — rather than Add
	// quietly installing <pkg>@latest over it
	err := installPlugin(context.Background(), "fake", "0.2.0")
	if len(asked) != 0 {
		t.Fatalf("a pinned plugin was reinstalled: %v", asked)
	}
	if err == nil || !strings.Contains(err.Error(), "pinned at fake@0.1.5") || !strings.Contains(err.Error(), "0.2.0 or newer") {
		t.Fatalf("a pin older than the move needs: %v, want the pin and the version it needs named", err)
	}

	// one the user didn't pin still goes to npm's newest through Upgrade,
	// not bun's latest, which a minimumReleaseAge holds back without a
	// word (sweanng424 on Discord)
	writeList(`{"plugins":[{"spec":"fake@latest"}]}`)
	asked = nil
	_ = installPlugin(context.Background(), "fake", "0.2.0")
	if strings.Join(asked, " ") != "upgrade fake" {
		t.Fatalf("an unpinned plugin below the move's min: asked %v, want upgrade fake", asked)
	}

	// one whose automatic updates the user switched off (@ApocalypseYun
	// on X) is raised to the version the move needs and no further: npm's
	// newest waits for them; switched on, it is npm's newest as before
	writeList(`{"plugins":[{"spec":"fake@latest","autoUpdate":"off"}]}`)
	asked = nil
	_ = installPlugin(context.Background(), "fake", "0.2.0")
	if strings.Join(asked, " ") != "raise fake 0.2.0" {
		t.Fatalf("a plugin held where it is, below the move's min: asked %v, want raise fake 0.2.0", asked)
	}
	writeList(`{"plugins":[{"spec":"fake@latest","autoUpdate":"on"}]}`)
	asked = nil
	_ = installPlugin(context.Background(), "fake", "0.2.0")
	if strings.Join(asked, " ") != "upgrade fake" {
		t.Fatalf("a plugin that updates by itself, below the move's min: asked %v, want upgrade fake", asked)
	}
	// at min already, held or not, nothing is installed
	writeInstalled("0.2.0")
	writeList(`{"plugins":[{"spec":"fake@latest","autoUpdate":"off"}]}`)
	asked = nil
	if err := installPlugin(context.Background(), "fake", "0.2.0"); err != nil || len(asked) != 0 {
		t.Fatalf("a held plugin at the move's min: asked %v, %v", asked, err)
	}
	writeInstalled("0.1.5")

	// a git one is reinstalled from its own repository, not swapped for
	// npm's; the plugins folder's package.json is what names it
	writeList(`{"plugins":[{"spec":"github:someone/fake"}]}`)
	deps := `{"dependencies":{"fake":"github:someone/fake"}}`
	if err := os.WriteFile(filepath.Join(plugin.Dir(), "package.json"), []byte(deps), 0o600); err != nil {
		t.Fatal(err)
	}
	asked = nil
	_ = installPlugin(context.Background(), "fake", "0.2.0")
	if strings.Join(asked, " ") != "add github:someone/fake" {
		t.Fatalf("a git plugin below the move's min: asked %v, want its own spec added", asked)
	}

	// a plugin the user turned off is not switched back on either
	writeList(`{"plugins":[{"spec":"fake@0.1.5","off":true}]}`)
	asked = nil
	if err := installPlugin(context.Background(), "fake", "0.2.0"); err == nil {
		t.Fatal("a plugin the user turned off was installed")
	}
	if len(asked) != 0 {
		t.Fatalf("a plugin the user turned off was asked for: %v", asked)
	}
}
