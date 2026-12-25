package backup

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// EKvan on Discord has dozens of WorkBuddy, Qoder CN, CodeArts and MiniMax
// accounts, each signed in with someone else's SMS code. A copy can't
// carry them (#5583), so an export can move them: the file takes them,
// this computer lets them go, and the computer that imports it has them as
// they were here.

// longTokens gives staySignIns' rotating sign-ins tokens long enough to be
// listed as moved, and gives back plugin-auth.json as written.
func longTokens(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	all, err := plugin.AuthEntries()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"workbuddy", "codearts", "minimax-code", "qoder"} {
		all[id] = json.RawMessage(`{"type":"oauth","access":"at-` + id + `-0123456789abcdefghij","refresh":"rt-` + id + `-0123456789abcdefghij","expires":5000,"accountId":"` + id + `@x.com"}`)
	}
	b, _ := json.Marshal(all)
	if err := os.WriteFile(plugin.AuthPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return all
}

// sameSignIn: the same sign-in, however its JSON is laid out.
func sameSignIn(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

func noPluginInstalls(t *testing.T) *[]string {
	t.Helper()
	var asked []string
	old := addPlugins
	t.Cleanup(func() { addPlugins = old })
	addPlugins = func(_ context.Context, es []plugin.Entry) ([]string, map[string]error) {
		for _, e := range es {
			asked = append(asked, e.Spec)
		}
		return nil, nil
	}
	return &asked
}

func TestMovedSignInsGoWithTheFile(t *testing.T) {
	home(t)
	appdir.UseExecutable("")
	staySignIns(t)
	was := longTokens(t)
	homeA := os.Getenv("HOME")
	rotating := []string{"codearts", "minimax-code", "qoder", "workbuddy"}

	export := func(move bool) ([]byte, []string) {
		t.Helper()
		b, err := Collect(true, "test")
		if err != nil {
			t.Fatal(err)
		}
		if err := WithSignIns(&b); err != nil {
			t.Fatal(err)
		}
		var mv *provider.SignInsMove
		if move {
			if mv, err = provider.MoveSignIns(b.SignIns); err != nil {
				t.Fatal(err)
			}
		}
		sealed, err := Seal(b, "pass phrase")
		if err != nil {
			t.Fatal(err)
		}
		moved, err := mv.Done(true)
		if err != nil {
			t.Fatal(err)
		}
		return sealed, moved
	}

	sealed, moved := export(true)
	if want := []string{"Huawei Cloud CodeArts", "MiniMax Code", "Qoder", "WorkBuddy"}; !slices.Equal(moved, want) {
		t.Fatalf("moved %v, want %v", moved, want)
	}
	if v := sealedVersion(t, sealed); v != 3 {
		t.Fatalf("a file with moved sign-ins is version %d: an older magpie would drop them unread", v)
	}
	here, _ := plugin.AuthEntries()
	for _, id := range rotating {
		if _, ok := here[id]; ok {
			t.Fatalf("%s is still signed in on the computer it moved from", id)
		}
	}
	for _, id := range []string{"zcode", "trae", "raccoon"} {
		if _, ok := here[id]; !ok {
			t.Fatalf("%s, which a copy carries, was taken from here", id)
		}
	}

	// exported again: nothing left to move, and nothing named as left here
	again, moved2 := export(true)
	if len(moved2) != 0 || sealedVersion(t, again) != 1 {
		t.Fatalf("the second export moved %v (version %d)", moved2, sealedVersion(t, again))
	}
	b2, err := Open(again, "pass phrase")
	if err != nil {
		t.Fatal(err)
	}
	if len(b2.SignIns.Stay) != 0 || len(b2.SignIns.Moved) != 0 {
		t.Fatalf("the second file: stay %v, moved %v", b2.SignIns.Stay, b2.SignIns.Moved)
	}

	// the other computer: each sign-in as it was, where the plugin reads it,
	// and the plugin asked to be installed
	home(t)
	appdir.UseExecutable("")
	plugin.UseCached(nil)
	asked := noPluginInstalls(t)
	got, err := Open(sealed, "pass phrase")
	if err != nil {
		t.Fatal(err)
	}
	parts := All
	parts.Plugins = got.NewPlugins() // as an import does once it has shown them
	r, err := Restore(got, parts)
	if err != nil {
		t.Fatal(err)
	}
	if r.SignIns == nil || r.SignIns.Added != 7 || len(r.SignIns.Stay) != 0 {
		t.Fatalf("restore: %+v", r.SignIns)
	}
	there, _ := plugin.AuthEntries()
	for _, id := range rotating {
		if !sameSignIn(there[id], was[id]) {
			t.Fatalf("%s here is %s, was %s", id, there[id], was[id])
		}
	}
	if !slices.Contains(*asked, "@magpie-community/opencode-workbuddy-auth") {
		t.Fatalf("the plugins asked for: %v", *asked)
	}
	if _, err := os.Stat(plugin.MovedPath()); !os.IsNotExist(err) {
		t.Fatal("the importing computer turns the sign-ins away")
	}

	// and back on the first: imported there again, they are its again
	t.Setenv("HOME", homeA)
	t.Setenv("USERPROFILE", homeA)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(homeA, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(homeA, ".cache"))
	if _, err := os.Stat(plugin.MovedPath()); err != nil {
		t.Fatalf("the moved tokens aren't listed: %v", err)
	}
	if _, err := Restore(got, All); err != nil {
		t.Fatal(err)
	}
	back, _ := plugin.AuthEntries()
	for _, id := range rotating {
		if !sameSignIn(back[id], was[id]) {
			t.Fatalf("%s back is %s, was %s", id, back[id], was[id])
		}
	}
	if _, err := os.Stat(plugin.MovedPath()); !os.IsNotExist(err) {
		t.Fatal("the sign-ins put back are still turned away")
	}
}

// appTaken is a CodeArts sign-in taken from the CodeArts app on this
// computer ("Use the CodeArts Desktop on this machine"): no refresh
// token, renewed by reading the app's store again.
func appTaken(source string) json.RawMessage {
	cred, _ := json.Marshal(map[string]any{"access_key_id": "AK-app-0123456789abcdef", "secret_access_key": "SK-app-0123456789abcdef",
		"security_token": "ST-app-0123456789abcdefghijklmnop", "domain_id": "dom-" + source, "source": source})
	rec, _ := json.Marshal(map[string]any{"type": "oauth", "access": string(cred), "refresh": "", "expires": 5000, "accountId": "dom-" + source})
	return rec
}

// EKvan on Discord moved his CodeArts accounts and they asked to be signed
// in to again on the other computer, while WorkBuddy, Qoder and MiniMax
// moved fine. A sign-in taken from the CodeArts app renews only by reading
// that app, so on a computer without it it lapses within hours: it stays
// where it works, and both computers say how to sign in instead.
func TestAppTakenSignInsStay(t *testing.T) {
	home(t)
	appdir.UseExecutable("")
	staySignIns(t)
	was := longTokens(t)
	was["codearts#desktop"] = appTaken("codearts-desktop")
	was["codearts#agent"] = appTaken("codearts-agent-ide")
	b, _ := json.Marshal(was)
	if err := os.WriteFile(plugin.AuthPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}

	bk, err := Collect(true, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := WithSignIns(&bk); err != nil {
		t.Fatal(err)
	}
	mv, err := provider.MoveSignIns(bk.SignIns)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := Seal(bk, "pass phrase")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mv.Done(true); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"codearts#desktop", "codearts#agent"} {
		if _, ok := bk.SignIns.Moved[k]; ok {
			t.Fatalf("%s, taken from the CodeArts app here, went into the file", k)
		}
	}
	if _, ok := bk.SignIns.Moved["codearts"]; !ok {
		t.Fatalf("the browser's CodeArts sign-in didn't move: %v", slices.Collect(maps.Keys(bk.SignIns.Moved)))
	}
	if want := map[string]string{"codearts": "Huawei Cloud CodeArts"}; !maps.Equal(bk.SignIns.Local, want) {
		t.Fatalf("the file names %v as left here, want %v", bk.SignIns.Local, want)
	}
	here, _ := plugin.AuthEntries()
	for _, k := range []string{"codearts#desktop", "codearts#agent"} {
		if !sameSignIn(here[k], was[k]) {
			t.Fatalf("%s was taken from the computer whose app it renews from: %s", k, here[k])
		}
	}

	// the other computer: told, by name, to sign in there
	home(t)
	appdir.UseExecutable("")
	plugin.UseCached(nil)
	noPluginInstalls(t)
	got, err := Open(sealed, "pass phrase")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Restore(got, All)
	if err != nil {
		t.Fatal(err)
	}
	if r.SignIns == nil || !slices.Equal(r.SignIns.Local, []string{"Huawei Cloud CodeArts"}) {
		t.Fatalf("restore: %+v", r.SignIns)
	}
	there, _ := plugin.AuthEntries()
	if _, ok := there["codearts#desktop"]; ok {
		t.Fatal("the app-taken sign-in reached the other computer")
	}

	// a file made before this moved them: put in, and named all the same
	home(t)
	appdir.UseExecutable("")
	noPluginInstalls(t)
	res, err := provider.RestoreSignIns(&provider.SignIns{Moved: map[string]json.RawMessage{"codearts": appTaken("codearts-desktop")}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 1 || !slices.Equal(res.Local, []string{"codearts"}) {
		t.Fatalf("an older file's app-taken sign-in: %+v", res)
	}
}
