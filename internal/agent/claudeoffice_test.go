package agent

import (
	"os"
	"runtime"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

func officePages(t *testing.T) []string {
	t.Helper()
	s, err := settings.LoadChecked()
	if err != nil {
		t.Fatal(err)
	}
	return s.CORSOrigins
}

func officeKeys(t *testing.T) []string {
	t.Helper()
	keys, err := access.List()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, k := range keys {
		ids = append(ids, k.ID)
	}
	return ids
}

// Connecting Claude for Microsoft 365 lets its page in and makes a gateway
// key for it, each once; nothing is made before the user connects it. The
// user's own Disconnect ends both (#2692).
func TestClaudeOfficeConnects(t *testing.T) {
	home := syncHome(t)
	a := claudeOffice(home)
	if a.Wired() || len(officePages(t)) != 0 || len(officeKeys(t)) != 0 {
		t.Fatalf("before the user connects it: wired %v, pages %v, keys %v", a.Wired(), officePages(t), officeKeys(t))
	}
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if !a.Wired() {
		t.Error("connected, it isn't wired")
	}
	if got := officePages(t); !slices.Equal(got, []string{gateway.ClaudeOfficeOrigin}) {
		t.Errorf("the pages let in are %v", got)
	}
	c := a.ChosenIn()
	if c.Err != nil {
		t.Fatal(c.Err)
	}
	keys := officeKeys(t)
	if len(keys) != 1 || !access.On(keys[0]) {
		t.Fatalf("its keys are %v", keys)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if err := a.Left(); err != nil {
		t.Fatal(err)
	}
	if a.Wired() || len(officePages(t)) != 0 || len(officeKeys(t)) != 0 {
		t.Errorf("after the user's Disconnect: wired %v, pages %v, keys %v", a.Wired(), officePages(t), officeKeys(t))
	}
	if _, err := os.Stat(claudeOfficeFile()); !os.IsNotExist(err) {
		t.Errorf("its file is left: %v", err)
	}
}

// A page and a key the user has already stay theirs: connecting adds no
// second page, and Disconnect takes neither away.
func TestClaudeOfficeLeavesTheUsersOwn(t *testing.T) {
	home := syncHome(t)
	if err := settings.Edit(func(s *settings.Settings) error {
		s.CORSOrigins = []string{"https://mine.example", gateway.ClaudeOfficeOrigin}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("add-key", access.Change{Name: claudeOfficeName}); err != nil {
		t.Fatal(err)
	}
	mine := officeKeys(t)
	a := claudeOffice(home)
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if got := officeKeys(t); len(got) != 2 {
		t.Errorf("connected, the keys are %v: one of the user's and one of its own are wanted", got)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if err := a.Left(); err != nil {
		t.Fatal(err)
	}
	if got := officePages(t); !slices.Equal(got, []string{"https://mine.example", gateway.ClaudeOfficeOrigin}) {
		t.Errorf("the user's own pages are %v after", got)
	}
	if got := officeKeys(t); !slices.Equal(got, mine) {
		t.Errorf("the user's own key: %v, was %v", got, mine)
	}
}

// A pause's or a quit's Disconnect keeps the key typed into the add-in, and
// connecting again after it makes no other.
func TestClaudeOfficeKeepsItsKeyOverAPause(t *testing.T) {
	home := syncHome(t)
	a := claudeOffice(home)
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	was := officeKeys(t)
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if a.Wired() {
		t.Error("paused, it is still wired")
	}
	if got := officeKeys(t); !slices.Equal(got, was) {
		t.Errorf("paused, its key is %v, was %v", got, was)
	}
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if got := officeKeys(t); !slices.Equal(got, was) {
		t.Errorf("connected again, its key is %v, was %v", got, was)
	}
	// the page is still the one this entry let in
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if err := a.Left(); err != nil {
		t.Fatal(err)
	}
	if got := officePages(t); len(got) != 0 {
		t.Errorf("after a pause and the user's Disconnect the pages are %v", got)
	}
}

// A page or key the user took away on magpie's own pages isn't put back by
// the connect a restart or the end of a pause makes.
func TestClaudeOfficeRestartPutsNothingBack(t *testing.T) {
	home := syncHome(t)
	a := claudeOffice(home)
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error { s.CORSOrigins = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("remove-key", access.Change{Key: officeKeys(t)[0]}); err != nil {
		t.Fatal(err)
	}
	for _, off := range []bool{false, true} {
		if off {
			if err := a.Disconnect(); err != nil {
				t.Fatal(err)
			}
		}
		if err := a.Connect(); err != nil {
			t.Fatal(err)
		}
		if len(officePages(t)) != 0 || len(officeKeys(t)) != 0 {
			t.Errorf("connected again (off before: %v), the pages are %v and the keys %v", off, officePages(t), officeKeys(t))
		}
	}
	// the user's own Disconnect and Connect make both anew, as the row says
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if err := a.Left(); err != nil {
		t.Fatal(err)
	}
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if len(officePages(t)) != 1 || len(officeKeys(t)) != 1 {
		t.Errorf("connected anew, the pages are %v and the keys %v", officePages(t), officeKeys(t))
	}
}

// What the row gives: an address and the key, or what is wrong. The key
// removed on the Gateway page, or the page taken off the list there, is
// said and not put back by itself.
func TestClaudeOfficeSaysWhatToType(t *testing.T) {
	home := syncHome(t)
	a := claudeOffice(home)
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	c := a.ChosenIn()
	if c.Err != nil || c.Key == "" || c.Where != claudeOfficeWhere {
		t.Fatalf("connected, it gives %+v", c)
	}
	if who, ok := access.Authenticate(c.Key); !ok || who.KeyID != officeKeys(t)[0] {
		t.Errorf("the key to copy isn't its gateway key (%v)", ok)
	}
	if runtime.GOOS == "darwin" {
		if c.Address != "" || c.Say != claudeOfficeHTTPSNotice.say() {
			t.Errorf("on a Mac with HTTPS off it gives %q and says %q", c.Address, c.Say)
		}
	} else if c.Address != gateway.URL() || c.Say != claudeOfficePasteNotice.say("where", claudeOfficeWhere) {
		t.Errorf("it gives %q and says %q", c.Address, c.Say)
	}
	if err := settings.Edit(func(s *settings.Settings) error { s.CORSOrigins = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	if c := a.ChosenIn(); c.Say != claudeOfficePageNotice.say("page", gateway.ClaudeOfficeOrigin) || c.Address != "" {
		t.Errorf("its page taken off the list, it says %q and gives %q", c.Say, c.Address)
	}
	if got := officePages(t); len(got) != 0 {
		t.Errorf("reading the row put the page back: %v", got)
	}
	for _, off := range []string{"off-key", "remove-key"} {
		if _, err := access.Update(off, access.Change{Key: officeKeys(t)[0]}); err != nil {
			t.Fatal(err)
		}
		if c := a.ChosenIn(); c.Err == nil || c.Key != "" || c.Say != claudeOfficeKeyNotice.say("agent", claudeOfficeName) {
			t.Errorf("after %s it gives %+v", off, c)
		}
	}
	if got := officeKeys(t); len(got) != 0 {
		t.Errorf("reading the row made a key: %v", got)
	}
}

// Office on a Mac can't ask an http address, so none is given there; on
// Windows the plain one is. Where this computer trusts the gateway's https,
// both get that one.
func TestClaudeOfficeAddress(t *testing.T) {
	syncHome(t)
	trusted := false
	defer func(f func() bool) { claudeOfficeTrusted = f }(claudeOfficeTrusted)
	claudeOfficeTrusted = func() bool { return trusted }
	for _, c := range []struct {
		goos    string
		trusted bool
		want    string
	}{
		{"darwin", false, ""},
		{"darwin", true, gateway.LocalURL()},
		{"windows", false, gateway.URL()},
		{"windows", true, gateway.LocalURL()},
	} {
		trusted = c.trusted
		if got := claudeOfficeAddress(c.goos); got != c.want {
			t.Errorf("%s, trusted %v: %q, want %q", c.goos, c.trusted, got, c.want)
		}
	}
}

// Its file unreadable, it isn't taken for never connected: connecting then
// would make a second key and lose the first.
func TestClaudeOfficeUnreadFileMakesNoKey(t *testing.T) {
	home := syncHome(t)
	a := claudeOffice(home)
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	was := officeKeys(t)
	if err := os.WriteFile(claudeOfficeFile(), []byte(`{"on": tr`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("provider").Set(magpieID); err == nil {
		t.Error("connected over a file that can't be read")
	}
	if got := officeKeys(t); !slices.Equal(got, was) {
		t.Errorf("its keys are %v, were %v", got, was)
	}
}

// The add-in's key is kept by a web page that asks for models alone, so it
// reaches no MCP server: from the first Connect, and a key made before that
// was so from the next one. MCP servers the user picked for it stay, and
// so does every server given back to it.
func TestClaudeOfficeKeyIsForModelsOnly(t *testing.T) {
	home := syncHome(t)
	a := claudeOffice(home)
	reach := func() []string {
		t.Helper()
		keys, err := access.List()
		if err != nil || len(keys) != 1 {
			t.Fatalf("its keys are %v, %v", keys, err)
		}
		return keys[0].MCP
	}
	pick := func(mcp ...string) {
		t.Helper()
		if _, err := access.Update("mcp-key", access.Change{Key: officeKeys(t)[0], MCP: mcp}); err != nil {
			t.Fatal(err)
		}
	}
	unheld := func() {
		t.Helper()
		st, err := claudeOfficeRead()
		if err != nil {
			t.Fatal(err)
		}
		st.Held = false
		if err := claudeOfficeWrite(st); err != nil {
			t.Fatal(err)
		}
	}
	sync := func() {
		t.Helper()
		if _, err := a.SyncNow(); err != nil {
			t.Fatal(err)
		}
	}
	none := []string{access.NoMCP}
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if got := reach(); !slices.Equal(got, none) {
		t.Errorf("connected, its key reaches the MCP servers %q, want none", got)
	}
	// one made before its key was held
	pick()
	unheld()
	sync()
	if got := reach(); !slices.Equal(got, none) {
		t.Errorf("a key made before reaches the MCP servers %q after a sync, want none", got)
	}
	// the user's own pick, in both
	pick("files")
	unheld()
	sync()
	if got := reach(); !slices.Equal(got, []string{"files"}) {
		t.Errorf("the user's pick of MCP servers became %q", got)
	}
	pick()
	sync()
	if got := reach(); len(got) != 0 {
		t.Errorf("every MCP server given back to its key, a sync made it %q", got)
	}
}
