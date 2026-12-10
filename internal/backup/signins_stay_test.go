package backup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// EKvan on Discord exported with the sign-ins on one computer and imported
// on another: WorkBuddy, Huawei Cloud's CodeArts, MiniMax and Qoder were
// gone there, while ZCode, Trae and Raccoon came through. The four are the
// plugins whose vendor spends a refresh token once, so their sign-ins never
// go in a file (#5583); nothing on either computer said so. Both ends name
// them now: the export, and the import where they aren't signed in.

// staySignIns writes plugin-auth.json with the reporter's set: four
// rotating sign-ins (rotatesKnown, no plugin listed to say so) and three
// plain ones.
func staySignIns(t *testing.T) {
	t.Helper()
	t.Setenv("MAGPIE_BUN", "") // nothing here runs a plugin
	// the plugins installed, as the host listed them
	ps := []plugin.Provider{
		{ID: "workbuddy", Name: "WorkBuddy", Spec: "@magpie-community/opencode-workbuddy-auth"},
		{ID: "codearts", Name: "Huawei Cloud CodeArts", Spec: "@magpie-community/opencode-codearts-auth"},
		{ID: "minimax-code", Name: "MiniMax Code", Spec: "@magpie-community/opencode-minimax-auth"},
		{ID: "qoder", Name: "Qoder", Spec: "@magpie-community/opencode-qoder-auth"},
	}
	var list []map[string]any
	for _, p := range ps {
		list = append(list, map[string]any{"spec": p.Spec})
	}
	pj, _ := json.Marshal(map[string]any{"plugins": list})
	os.MkdirAll(settings.Dir(), 0o700)
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), pj, 0o600); err != nil {
		t.Fatal(err)
	}
	plugin.UseCached(ps)
	t.Cleanup(func() { plugin.UseCached(nil) })
	acct := func(who string) map[string]any {
		return map[string]any{"type": "oauth", "access": "a-" + who, "refresh": "r-" + who, "expires": 5000, "accountId": who + "@x.com"}
	}
	m := map[string]any{}
	for _, id := range []string{"workbuddy", "codearts", "minimax-code", "qoder", "zcode", "trae", "raccoon"} {
		m[id] = acct(id)
	}
	b, _ := json.Marshal(m)
	os.MkdirAll(filepath.Dir(plugin.AuthPath()), 0o700)
	if err := os.WriteFile(plugin.AuthPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestImportNamesTheSignInsLeftOnTheOtherComputer(t *testing.T) {
	home(t)
	appdir.UseExecutable("")
	staySignIns(t)
	b, err := Collect(true, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := WithSignIns(&b); err != nil {
		t.Fatal(err)
	}
	rotating := []string{"codearts", "minimax-code", "qoder", "workbuddy"}
	for _, id := range rotating {
		if _, ok := b.SignIns.Plugins[id]; ok {
			t.Fatalf("%s's sign-in is in the file: the token's second owner (#5583)", id)
		}
	}
	want := []string{"Huawei Cloud CodeArts", "MiniMax Code", "Qoder", "WorkBuddy"}
	var stay []string
	for _, id := range rotating {
		stay = append(stay, b.SignIns.Stay[id])
	}
	slices.Sort(stay)
	if !slices.Equal(stay, want) || len(b.SignIns.Stay) != len(want) {
		t.Fatalf("the file doesn't name the sign-ins it left here: %v", b.SignIns.Stay)
	}
	sealed, err := Seal(b, "pass phrase")
	if err != nil {
		t.Fatal(err)
	}

	// the other computer, with Qoder signed in already
	home(t)
	appdir.UseExecutable("")
	plugin.UseCached(nil)
	os.MkdirAll(filepath.Dir(plugin.AuthPath()), 0o700)
	if err := os.WriteFile(plugin.AuthPath(), []byte(`{"qoder":{"type":"oauth","access":"q","refresh":"rq","expires":5000,"accountId":"q@x.com"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Open(sealed, "pass phrase")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Restore(got, All)
	if err != nil {
		t.Fatal(err)
	}
	if r.SignIns == nil || r.SignIns.Added != 3 {
		t.Fatalf("ZCode, Trae and Raccoon weren't all brought: %+v", r.SignIns)
	}
	if w := []string{"Huawei Cloud CodeArts", "MiniMax Code", "WorkBuddy"}; !slices.Equal(r.SignIns.Stay, w) {
		t.Fatalf("the import names %v as to be signed in to here, want %v (Qoder is signed in here)", r.SignIns.Stay, w)
	}
}
