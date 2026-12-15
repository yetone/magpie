package davsync

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/usage"
)

// parkSetup is a WebDAV server and two computers on it, a holding a
// rotating plugin's sign-in (minimax-code's).
func parkSetup(t *testing.T) (cfg Config, a, b computer, server func(*testing.T) backup.Bundle, put func(*testing.T, backup.Bundle)) {
	t.Helper()
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cfg = Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", SignIns: true}
	const file = "/dav/magpie/magpie.magpie-backup"
	server = func(t *testing.T) backup.Bundle {
		t.Helper()
		fake.mu.Lock()
		data := append([]byte(nil), fake.files[file]...)
		fake.mu.Unlock()
		got, err := backup.Open(data, cfg.Passphrase)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	put = func(t *testing.T, bundle backup.Bundle) {
		t.Helper()
		data, err := backup.Seal(bundle, cfg.Passphrase)
		if err != nil {
			t.Fatal(err)
		}
		fake.mu.Lock()
		fake.files[file] = data
		fake.etags[file] = "\"older-magpie\""
		fake.mu.Unlock()
	}
	a, b = newComputer(t), newComputer(t)
	a.use(t)
	miniSignIn(t, `{"type":"oauth","access":"mini-access-0123456789abcdef","refresh":"mini-refresh-0123456789abcdef","expires":5000,"accountId":"a@x.com"}`)
	return
}

func miniSignIn(t *testing.T, raw string) {
	t.Helper()
	if err := plugin.EditAuth(func(m map[string]json.RawMessage) (bool, error) {
		m["minimax-code"] = json.RawMessage(raw)
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func miniHere(t *testing.T) string {
	t.Helper()
	auth, err := plugin.AuthEntries()
	if err != nil {
		t.Fatal(err)
	}
	return string(auth["minimax-code"])
}

func syncHere(t *testing.T) {
	t.Helper()
	if err := Now(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Sign-ins kept for one computer (migken, plugins#2476): a computer that
// keeps them has its rotating sign-ins in the file, another is offered
// them and takes them only when asked, and the first lets go of them at
// its next sync, so one refresh token is never used on two computers past
// that sync. An older magpie syncing meanwhile, which drops the record of
// the take, doesn't stop it.
func TestParkedSignInsTakenAndLetGo(t *testing.T) {
	cfg, a, b, server, put := parkSetup(t)
	park := cfg
	park.SignInsPark = true
	if err := Configure(park); err != nil {
		t.Fatal(err)
	}
	syncHere(t)
	aID, _ := usage.Computer()
	got := server(t).SignIns
	if got == nil || string(got.Parked[aID].Plugins["minimax-code"]) == "" {
		t.Fatalf("a's rotating sign-in isn't kept in the file for it: %+v", got)
	}
	if got.Stay["minimax-code"] == "" {
		t.Fatal("the file no longer says the sign-in stays on a")
	}

	b.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	syncHere(t)
	if miniHere(t) != "" {
		t.Fatal("b was signed in to a's rotating sign-in without asking")
	}
	v := Status()
	if len(v.Parked) != 1 || v.Parked[0].Computer != aID || len(v.Parked[0].Subs) != 1 {
		t.Fatalf("b is offered %+v, want a's one set", v.Parked)
	}
	if len(v.SignInsStay) != 0 {
		t.Fatalf("b is told %v is signed in elsewhere as well as offered it", v.SignInsStay)
	}
	res, err := TakeParked(context.Background(), aID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 1 {
		t.Fatalf("the take came to %+v, want the one sign-in added", res)
	}
	if miniHere(t) == "" {
		t.Fatal("b isn't signed in after taking a's set")
	}
	got = server(t).SignIns
	if _, ok := got.Parked[aID]; ok {
		t.Fatal("a's set is still offered in the file after b took it")
	}
	if tk := got.Taken[aID]; len(tk.Hashes) != 1 || tk.Done {
		t.Fatalf("the file doesn't tell a its set was taken: %+v", got.Taken)
	}
	if v := Status(); len(v.Parked) != 0 {
		t.Fatalf("b is still offered %+v after taking it", v.Parked)
	}

	// an older magpie writes the file without the record
	old := server(t)
	s := *old.SignIns
	s.Parked, s.Taken = nil, nil
	old.SignIns = &s
	put(t, old)
	syncHere(t) // b puts the record back
	if tk := server(t).SignIns.Taken[aID]; len(tk.Hashes) != 1 {
		t.Fatalf("b didn't put back the record an older magpie dropped: %+v", server(t).SignIns.Taken)
	}

	a.use(t)
	syncHere(t)
	if miniHere(t) != "" {
		t.Fatal("a still holds the sign-in b took")
	}
	if _, err := os.Stat(plugin.MovedPath()); err != nil {
		t.Fatalf("a's taken tokens aren't turned away there: %v", err)
	}
	got = server(t).SignIns
	if !got.Taken[aID].Done {
		t.Fatalf("a didn't say it let go: %+v", got.Taken)
	}
	if _, ok := got.Parked[aID]; ok {
		t.Fatal("a offers the set it let go")
	}

	b.use(t)
	syncHere(t)
	if miniHere(t) == "" {
		t.Fatal("b lost the sign-in it took")
	}
	if len(loadState().Took) != 0 {
		t.Fatalf("b still waits on a: %+v", loadState().Took)
	}
}

// One renewed on the computer it came from after the take is no longer
// the one taken: it stays there, and only the copy taken is spent.
func TestParkedSignInRenewedSinceTakeStays(t *testing.T) {
	cfg, a, b, _, _ := parkSetup(t)
	park := cfg
	park.SignInsPark = true
	if err := Configure(park); err != nil {
		t.Fatal(err)
	}
	syncHere(t)
	aID, _ := usage.Computer()
	b.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	syncHere(t)
	if _, err := TakeParked(context.Background(), aID); err != nil {
		t.Fatal(err)
	}
	a.use(t)
	renewed := `{"type":"oauth","access":"mini-access-2-0123456789abcdef","refresh":"mini-refresh-2-0123456789abcdef","expires":9000,"accountId":"a@x.com"}`
	miniSignIn(t, renewed)
	syncHere(t)
	if got := miniHere(t); !strings.Contains(got, "mini-refresh-2-") {
		t.Fatalf("a let go of a sign-in renewed after the take: %q", got)
	}
}

// Nothing is kept for a computer that didn't choose it, a subscription
// left out of sync is neither kept nor offered, and a computer that only
// follows the server can't take a set, since the one it came from would
// never be told.
func TestParkedSignInsOnlyWhenChosen(t *testing.T) {
	cfg, a, b, server, _ := parkSetup(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	syncHere(t)
	if got := server(t).SignIns; got != nil && len(got.Parked) > 0 {
		t.Fatalf("a's sign-ins went up without the switch: %+v", got.Parked)
	}
	left := cfg
	left.SignInsPark, left.SignInsExcept = true, []string{"minimax-code"}
	if err := Configure(left); err != nil {
		t.Fatal(err)
	}
	syncHere(t)
	if got := server(t).SignIns; got != nil && len(got.Parked) > 0 {
		t.Fatalf("a sign-in left out of sync was kept in the file: %+v", got.Parked)
	}
	park := cfg
	park.SignInsPark = true
	if err := Configure(park); err != nil {
		t.Fatal(err)
	}
	syncHere(t)
	aID, _ := usage.Computer()
	if got := server(t).SignIns; got == nil || len(got.Parked[aID].Plugins) != 1 {
		t.Fatal("a's set isn't kept once chosen")
	}

	b.use(t)
	notHere := cfg
	notHere.SignInsExcept = []string{"minimax-code"}
	if err := Configure(notHere); err != nil {
		t.Fatal(err)
	}
	syncHere(t)
	if v := Status(); len(v.Parked) != 0 {
		t.Fatalf("b is offered %+v, a subscription it leaves out", v.Parked)
	}
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if err := SetFollowServer(true); err != nil {
		t.Fatal(err)
	}
	if _, err := TakeParked(context.Background(), aID); err == nil || miniHere(t) != "" {
		t.Fatal("a computer following the server took a set")
	}

	// a turns it off: its set leaves the file
	a.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	syncHere(t)
	if got := server(t).SignIns; got != nil && len(got.Parked) > 0 {
		t.Fatalf("a's set stayed in the file after it turned keeping off: %+v", got.Parked)
	}
}

// Reinstalling magpie and joining sync with Sign-ins left at its default
// (off) still offers another computer's parked set and lets the user take
// it here after confirmation; taking it still tells the first computer to
// let go without uploading this computer's own sign-ins (migken, plugins#2476).
func TestParkedSignInsOfferedAndTakenWithoutSignInsSync(t *testing.T) {
	cfg, a, b, server, _ := parkSetup(t)
	park := cfg
	park.SignInsPark = true
	if err := Configure(park); err != nil {
		t.Fatal(err)
	}
	syncHere(t)
	aID, _ := usage.Computer()

	b.use(t)
	fresh := cfg
	fresh.SignIns, fresh.SignInsPark = false, false
	if err := Configure(fresh); err != nil {
		t.Fatal(err)
	}
	syncHere(t)
	if miniHere(t) != "" {
		t.Fatal("b was signed in without asking")
	}
	v := Status()
	if len(v.Parked) != 1 || v.Parked[0].Computer != aID || len(v.Parked[0].Subs) != 1 {
		t.Fatalf("fresh computer without SignIns sync was offered %+v, want a's set", v.Parked)
	}
	res, err := TakeParked(context.Background(), aID)
	if err != nil {
		t.Fatalf("TakeParked with SignIns off: %v", err)
	}
	if res.Added != 1 || miniHere(t) == "" {
		t.Fatalf("TakeParked result %+v, mini=%q", res, miniHere(t))
	}
	got := server(t).SignIns
	if _, ok := got.Parked[aID]; ok {
		t.Fatal("a's set is still offered in the file after b took it")
	}
	bID, _ := usage.Computer()
	if _, ok := got.Parked[bID]; ok {
		t.Fatal("b parked its own sign-ins even though SignInsPark is off")
	}
	if tk := got.Taken[aID]; len(tk.Hashes) != 1 || tk.Done {
		t.Fatalf("server doesn't tell a its set was taken: %+v", got.Taken)
	}
	if v := Status(); len(v.Parked) != 0 {
		t.Fatalf("b is still offered %+v after taking it", v.Parked)
	}

	a.use(t)
	syncHere(t)
	if miniHere(t) != "" {
		t.Fatal("a still holds the sign-in b took")
	}
	if !server(t).SignIns.Taken[aID].Done {
		t.Fatalf("a didn't mark the take done: %+v", server(t).SignIns.Taken)
	}

	b.use(t)
	syncHere(t)
	if miniHere(t) == "" {
		t.Fatal("b lost the sign-in it took")
	}
	if len(loadState().Took) != 0 {
		t.Fatalf("b still waits on a: %+v", loadState().Took)
	}
}
