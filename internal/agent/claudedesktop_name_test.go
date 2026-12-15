package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
)

// YUZZ on Discord, with Claude Desktop on several computers: Desktop's
// footer reads "<login name> · Gateway", and its Advanced > Display name
// sets the label after the dot (deploymentDisplayName in magpie's
// profile). Set before a connect it is kept and the new profile takes it;
// set after, it writes that key alone; one written in Desktop's window is
// what the field reads, and one taken out there stays out.
func TestClaudeDesktopDisplayNameField(t *testing.T) {
	home, p := desktopSandbox(t)
	os.MkdirAll(p.dir, 0o755)
	// a profile of the user's own beside magpie's, never written
	mine := filepath.Join(p.library, "mine-1.json")
	desktopWrite(t, mine, `{"inferenceProvider":"bedrock"}`)
	a := claudeDesktop(home)
	n := a.Field("display_name")
	if n == nil || !n.Own || n.Setting == nil || !n.Setting.Advanced || n.Setting.Type != "text" ||
		n.Setting.Path != "deploymentDisplayName" || n.Setting.Default != "Gateway" || n.Options != nil {
		t.Fatalf("field: %+v", n)
	}
	if n.Get() != "" {
		t.Fatalf("unset reads %q", n.Get())
	}

	// before Desktop is on magpie: kept, nothing written
	before := desktopTree(t, p)
	if err := n.Set("  YUZZ 的 Mac Studio "); err != nil {
		t.Fatal(err)
	}
	if after := desktopTree(t, p); !reflect.DeepEqual(after, before) {
		t.Fatalf("written before a connect:\n%v", after)
	}
	if got := n.Get(); got != "YUZZ 的 Mac Studio" {
		t.Fatalf("kept name reads %q", got)
	}

	// the connect takes it
	pf := a.Field("provider")
	if err := pf.Set("magpie"); err != nil {
		t.Fatal(err)
	}
	if got := desktopJSON(t, p.prof)["deploymentDisplayName"]; got != "YUZZ 的 Mac Studio" {
		t.Fatalf("the connect didn't take the name: %v", desktopJSON(t, p.prof))
	}

	// one set in Desktop's own window is what the field reads
	if err := edit.SetJSON(p.prof, edit.KV{Path: "deploymentDisplayName", Value: "Studio by hand"}); err != nil {
		t.Fatal(err)
	}
	if got := n.Get(); got != "Studio by hand" {
		t.Fatalf("the hand-written name reads %q", got)
	}

	// setting it writes that key alone
	was := desktopJSON(t, p.prof)
	if err := n.Set("Mini"); err != nil {
		t.Fatal(err)
	}
	now := desktopJSON(t, p.prof)
	if now["deploymentDisplayName"] != "Mini" || n.Get() != "Mini" {
		t.Fatalf("set Mini: %v, reads %q", now, n.Get())
	}
	delete(was, "deploymentDisplayName")
	delete(now, "deploymentDisplayName")
	if !reflect.DeepEqual(now, was) {
		t.Fatalf("other keys changed:\n%v\nwas\n%v", now, was)
	}

	// refused, nothing written: a second line, and more than Desktop takes
	// (60 UTF-16 units: 60 CJK characters fit, 31 emoji don't)
	b, _ := os.ReadFile(p.prof)
	for _, bad := range []string{"a\nb", "tab\there", strings.Repeat("x", 61), strings.Repeat("😀", 31)} {
		if err := n.Set(bad); err == nil {
			t.Errorf("%q taken", bad)
		}
	}
	if b2, _ := os.ReadFile(p.prof); string(b2) != string(b) || n.Get() != "Mini" {
		t.Fatalf("a refused name changed the profile:\n%s", b2)
	}
	if err := n.Set(strings.Repeat("家", 60)); err != nil {
		t.Fatalf("60 characters refused: %v", err)
	}
	if err := n.Set("Mini"); err != nil {
		t.Fatal(err)
	}

	// empty takes it out: Desktop's own label
	if err := n.Set(""); err != nil {
		t.Fatal(err)
	}
	if edit.HasJSON(p.prof, "deploymentDisplayName") || n.Get() != "" {
		t.Fatalf("empty left %v, reads %q", desktopJSON(t, p.prof), n.Get())
	}

	// off and on again: the profile comes back with it
	if err := n.Set("Mini"); err != nil {
		t.Fatal(err)
	}
	if err := pf.Set(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.prof); !os.IsNotExist(err) {
		t.Fatal("magpie's profile is still there after off")
	}
	if got := n.Get(); got != "Mini" {
		t.Fatalf("off reads %q", got)
	}
	if err := pf.Set("magpie"); err != nil {
		t.Fatal(err)
	}
	if got := desktopJSON(t, p.prof)["deploymentDisplayName"]; got != "Mini" {
		t.Fatalf("on again: %v", desktopJSON(t, p.prof))
	}

	// taken out in Desktop's window, it stays out over off and on
	if err := edit.DelJSON(p.prof, "deploymentDisplayName"); err != nil {
		t.Fatal(err)
	}
	if err := pf.Set(""); err != nil {
		t.Fatal(err)
	}
	if err := pf.Set("magpie"); err != nil {
		t.Fatal(err)
	}
	if edit.HasJSON(p.prof, "deploymentDisplayName") {
		t.Fatalf("the name taken out came back: %v", desktopJSON(t, p.prof))
	}

	// a profile that isn't JSON is left alone, and the kept name is read
	if err := n.Set("Mini"); err != nil {
		t.Fatal(err)
	}
	desktopWrite(t, p.prof, "{not json")
	if err := n.Set("Other"); err == nil {
		t.Error("set over a broken profile")
	}
	if b, _ := os.ReadFile(p.prof); string(b) != "{not json" {
		t.Errorf("broken profile written: %s", b)
	}
	if got := n.Get(); got != "Mini" {
		t.Errorf("broken profile reads %q", got)
	}

	if b, _ := os.ReadFile(mine); string(b) != `{"inferenceProvider":"bedrock"}` {
		t.Errorf("the user's profile was written: %s", b)
	}
}
