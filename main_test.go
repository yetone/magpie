package main

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// The tests run the go command, whose module and build caches are in the
// user's home, so the home stays and only the network is held.
func TestMain(m *testing.M) {
	testenv.Offline()
	os.Exit(m.Run())
}

// moejs compiles Intl's CLDR, Unicode, ICU and V8 material into every build
// and asks a program that includes it to carry sections 1 to 4 of its
// notices. The binary carries THIRD_PARTY_NOTICES; this holds it to the
// moejs version go.mod builds with, so an upgrade copies the new notices.
func TestNoticesFollowMoejs(t *testing.T) {
	b, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	var v string
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "github.com/MoeForge/moejs" {
			v = f[1]
		}
	}
	if v == "" {
		t.Fatal("go.mod requires no github.com/MoeForge/moejs")
	}
	if !strings.Contains(thirdParty, "THIRD_PARTY_NOTICES at "+v+",") {
		t.Errorf("THIRD_PARTY_NOTICES is not moejs %s's: copy sections 1 to 4 of its notices", v)
	}
	for _, s := range []string{"1. Unicode CLDR", "2. Unicode Character Database", "3. ICU", "4. V8"} {
		if !strings.Contains(thirdParty, "\n"+s) {
			t.Errorf("THIRD_PARTY_NOTICES has no section %q", s)
		}
	}
}

// The Mac app's Skydive engine is built with Pion, whose licence goes with
// it: each module go.mod has is named in the notices at its version, so an
// upgrade reads its LICENSE again.
func TestNoticesFollowPion(t *testing.T) {
	b, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(l), "require "))
		if len(f) < 2 || !strings.HasPrefix(f[0], "github.com/pion/") && f[0] != "github.com/wlynxg/anet" {
			continue
		}
		n++
		if !strings.Contains(thirdParty, f[0]+" "+f[1]+"\n") {
			t.Errorf("THIRD_PARTY_NOTICES has no %s %s", f[0], f[1])
		}
	}
	if n < 10 {
		t.Fatalf("found %d of Pion's modules in go.mod", n)
	}
}

// The Public Suffix List comes compiled into golang.org/x/net, under the
// MPL, which asks that whoever gets a build is told where the list's source
// is: the notices name x/net's version, so an upgrade reads the list's
// revision (publicsuffix/table.go) again.
func TestNoticesFollowPublicSuffixList(t *testing.T) {
	b, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(l), "require "))
		if len(f) < 2 || f[0] != "golang.org/x/net" {
			continue
		}
		if !strings.Contains(thirdParty, f[0]+" "+f[1]+"'s package") {
			t.Errorf("THIRD_PARTY_NOTICES has no Public Suffix List of %s %s", f[0], f[1])
		}
		return
	}
	t.Fatal("go.mod requires no golang.org/x/net")
}
