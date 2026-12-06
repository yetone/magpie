package provider

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// agy signed in outside magpie (qq101251 on GitHub, #8429): agy's
// keyring holds an account that is also listed in a home of its own,
// while the own sign-in, first in magpie's list, names another, which
// the plugin serves from the sign-in it kept of it (keptHome).

// agyOutside is agyWorld with agy's keyring on b@x.com, signed in
// outside magpie, and a@x.com, listed as agy's own, kept by the plugin
// in its own home (refresh token kept). b@x.com's sign-in in the
// keyring is newer than the one in its home.
func agyOutside(t *testing.T, kept string) *agyWorldT {
	t.Helper()
	w := agyWorld(t, true)
	Logins(agyCLIID) // listed, as the page lists them: a first
	if got := agyFirst(t); got != "a@x.com" {
		t.Fatalf("first is %q before agy is signed in outside magpie", got)
	}
	w.kr.value = agyValue("b@x.com", "rb", "acc-b-live", time.Now().Add(time.Hour))
	forgetAgyOn()
	if kept != "" {
		f := agyTokenFile(agyAccountHome(agyKeptID("a@x.com")))
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(agyValue("a@x.com", kept, "acc-a", time.Now().Add(-time.Minute))), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

// agyListed is each account plugin-auth.json lists, by email, sorted,
// with "own" for agy's own sign-in.
func agyListed(t *testing.T) []string {
	t.Helper()
	m, err := plugin.AuthEntries()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for k, raw := range m {
		if !agyCLIKey(k) {
			continue
		}
		e, h := agyAuthOf(raw)
		if h == "" {
			e += " own"
		}
		out = append(out, e)
	}
	sort.Strings(out)
	return out
}

// agyHomeOf is the email the sign-in in email's home is for.
func agyHomeOf(t *testing.T, email string) string {
	t.Helper()
	m, err := plugin.AuthEntries()
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range m {
		if e, h := agyAuthOf(raw); strings.EqualFold(e, email) && h != "" {
			b, err := os.ReadFile(agyTokenFile(agyAccountHome(h)))
			if err != nil {
				return ""
			}
			s, _ := agyParse(agyDecode(string(b)))
			return s.Email
		}
	}
	return ""
}

func TestAgyKeptID(t *testing.T) {
	// signin.mjs keptHome(" A@X.com "): "own" and whoOf's sha256, as node
	// gives it for "a@x.com"
	if got, want := agyKeptID(" A@X.com "), "own478abec7430569163161dfea"; got != want || !agyHomeIDRe.MatchString(got) {
		t.Fatalf("agyKeptID = %q, want %q", got, want)
	}
	if agyKeptID(" ") != "" {
		t.Fatal("agyKeptID of no email isn't empty")
	}
}

// The reporter's case: the account agy is on is spent and the own sign-in
// first in magpie's list has room. magpie read the own one's usage, saw
// room and never switched; it reads the one agy is on, and switches agy
// to the other, both listed once after.
func TestAgyAutoSwitchFollowsAgysSignIn(t *testing.T) {
	w := agyOutside(t, "rb")
	if err := SetAutoSwitch(agyCLIID, true); err != nil {
		t.Fatal(err)
	}
	soon := time.Now().Add(time.Hour)
	agyUsage(t, map[string]SubscriptionQuota{
		"a@x.com": {Windows: []QuotaWindow{agyPoolWindow("Gemini Models", 0, soon)}},
		"b@x.com": {Windows: []QuotaWindow{agyPoolWindow("Gemini Models", 100, soon)}},
	})
	to, waiting, err := SwitchAgyWhenSpent(context.Background())
	if err != nil || waiting || to != "a@x.com" {
		t.Fatalf("SwitchAgyWhenSpent with agy on spent b = %q, %v, %v", to, waiting, err)
	}
	if s, _ := agyParse(w.kr.value); s.Email != "a@x.com" || s.Token["access_token"] != "fresh-b" {
		t.Fatalf("agy's keyring holds %s (%v)", s.Email, s.Token["access_token"])
	}
	if got := agyListed(t); strings.Join(got, ",") != "a@x.com own,b@x.com" {
		t.Fatalf("listed %v, want a as agy's own and b once", got)
	}
	if got := agyHomeOf(t, "b@x.com"); got != "b@x.com" {
		t.Fatalf("b's home holds %q", got)
	}
	if got := agyFirst(t); got != "a@x.com" {
		t.Fatalf("first is %q", got)
	}
}

// A switch to a third account kept the account the own sign-in named
// listed: it gets a home of its own, with the sign-in the plugin kept of
// it, and the one agy was on stays listed once.
func TestAgySwitchKeepsTheOwnAccountAgyLeft(t *testing.T) {
	for _, c := range []struct {
		name, kept, aHome string
	}{
		{name: "kept", kept: "ra", aHome: "a@x.com"},
		{name: "none kept", aHome: ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := agyOutside(t, c.kept)
			// c@x.com, a third account in a home of its own, the one picked
			writePluginAuth(t, map[string]any{
				"agy-cli":        map[string]any{"type": "api", "key": "agy", "metadata": map[string]any{"email": "a@x.com"}},
				"agy-cli#bbbbbb": map[string]any{"type": "api", "key": "agy:homeb0001", "metadata": map[string]any{"email": "b@x.com", "agyHome": "homeb0001"}},
				"agy-cli#cccccc": map[string]any{"type": "api", "key": "agy:homec0001", "metadata": map[string]any{"email": "c@x.com", "agyHome": "homec0001"}},
			})
			f := agyTokenFile(agyAccountHome("homec0001"))
			if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f, []byte(agyValue("c@x.com", "rb", "acc-c", time.Now().Add(-time.Minute))), 0o600); err != nil {
				t.Fatal(err)
			}
			Logins(agyCLIID)
			if err := SwitchLogin(agyCLIID, "c@x.com"); err != nil {
				t.Fatal(err)
			}
			if s, _ := agyParse(w.kr.value); s.Email != "c@x.com" {
				t.Fatalf("agy's keyring holds %s", s.Email)
			}
			if got := agyListed(t); strings.Join(got, ",") != "a@x.com,b@x.com,c@x.com own" {
				t.Fatalf("listed %v, want a and b once each, c as agy's own", got)
			}
			if got := agyHomeOf(t, "a@x.com"); got != c.aHome {
				t.Fatalf("a's home holds %q, want %q", got, c.aHome)
			}
			if got := agyFirst(t); got != "c@x.com" {
				t.Fatalf("first is %q", got)
			}
			var users []string
			for _, l := range Logins(agyCLIID) {
				users = append(users, l.User)
			}
			sort.Strings(users)
			if strings.Join(users, ",") != "a@x.com,b@x.com,c@x.com" {
				t.Fatalf("accounts %v", users)
			}
		})
	}
}

// A switch to the account agy is already on lists it once, as agy's own,
// and keeps the one the own sign-in named.
func TestAgySwitchToTheAccountAgyIsOn(t *testing.T) {
	w := agyOutside(t, "ra")
	if err := SwitchLogin(agyCLIID, "b@x.com"); err != nil {
		t.Fatal(err)
	}
	if s, _ := agyParse(w.kr.value); s.Email != "b@x.com" {
		t.Fatalf("agy's keyring holds %s", s.Email)
	}
	if got := agyListed(t); strings.Join(got, ",") != "a@x.com,b@x.com own" {
		t.Fatalf("listed %v, want a once and b as agy's own", got)
	}
	if got := agyHomeOf(t, "a@x.com"); got != "a@x.com" {
		t.Fatalf("a's home holds %q", got)
	}
	if got := agyFirst(t); got != "b@x.com" {
		t.Fatalf("first is %q", got)
	}
}
