package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Antigravity's app and agy read one GEMINI.md. A text kept for the one
// switched on stays in the file when the other takes it over, and is
// taken out for both when the row's text is emptied.
func TestTwinExtraFollowsTheFileOwner(t *testing.T) {
	h := sandbox(t)
	agyHere(t, h)
	write(t, filepath.Join(h, ".gemini/antigravity/agyhub_summaries_proto.pb"), "x")
	p := filepath.Join(h, ".gemini/config/GEMINI.md")
	for _, id := range []string{"agy", "antigravity"} {
		if tg := targetByID(id); tg == nil || tg.Instructions != p {
			t.Fatalf("%s: %+v", id, tg)
		}
	}
	rowExtra := func() string {
		t.Helper()
		v, err := ReadInstructions()
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range v.Agents {
			if a.Path == p {
				return a.Extra
			}
		}
		t.Fatalf("no row for %s", p)
		return ""
	}
	terse := "Be terse."
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"antigravity"}, Extra: map[string]*string{"antigravity": &terse}}))
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), terse) {
		t.Fatalf("antigravity on, the file: %q", b)
	}
	// agy takes the file over: the text stays
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"agy"}}))
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), terse) {
		t.Errorf("agy on, the text kept for antigravity is gone: %q", b)
	}
	if x := rowExtra(); x != terse {
		t.Errorf("agy on, the row's text: %q", x)
	}
	// a different text set for agy while antigravity keeps its own is
	// refused: antigravity's is never taken out unasked, and neither
	// file changes
	short := "Be short."
	gb, _ := os.ReadFile(p)
	if _, err := SaveInstructions(InstructionsChange{Extra: map[string]*string{"agy": &short}}); err == nil || !strings.Contains(err.Error(), "extra antigravity none") {
		t.Fatalf("a different text beside antigravity's: %v", err)
	}
	if x := ExtraText("antigravity"); x != terse {
		t.Errorf("antigravity's text after the refusal: %q", x)
	}
	if x := ExtraText("agy"); x != "" {
		t.Errorf("agy's text after the refusal: %q", x)
	}
	if b, _ := os.ReadFile(p); string(b) != string(gb) {
		t.Errorf("refused, the file changed: %q, was %q", b, gb)
	}
	// the same text again for agy only moves it: antigravity's copy is
	// kept aside and taken out
	res, err := SaveInstructions(InstructionsChange{Extra: map[string]*string{"agy": &terse}})
	if err != nil {
		t.Fatal(err)
	}
	if x := ExtraText("antigravity"); x != "" {
		t.Errorf("antigravity's copy of agy's text left: %q", x)
	}
	if x := ExtraText("agy"); x != terse {
		t.Errorf("agy's text: %q", x)
	}
	if res.Backup == "" {
		t.Error("antigravity's copy taken out with no backup")
	} else if b, _ := os.ReadFile(filepath.Join(res.Backup, "antigravity", "antigravity.md")); strings.TrimSpace(string(b)) != terse {
		t.Errorf("antigravity's copy in the backup: %q (%s)", b, res.Backup)
	}
	none := ""
	ok(t)(SaveInstructions(InstructionsChange{Extra: map[string]*string{"agy": &none}}))
	if x := rowExtra(); x != "" {
		t.Errorf("emptied, the row still has %q", x)
	}
	if b, _ := os.ReadFile(p); strings.Contains(string(b), terse) {
		t.Errorf("emptied, the file: %q", b)
	}
}

// Both twins holding texts of their own that differ: setting either is
// refused, and both files stay byte for byte.
func TestTwinExtrasThatDifferAreBothKept(t *testing.T) {
	h := sandbox(t)
	agyHere(t, h)
	write(t, filepath.Join(h, ".gemini/antigravity/agyhub_summaries_proto.pb"), "x")
	write(t, extraPath("agy"), "Use tabs.\n")
	write(t, extraPath("antigravity"), "Use spaces.\n")
	read := func(id string) string {
		b, err := os.ReadFile(extraPath(id))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, id := range []string{"agy", "antigravity"} {
		x := "Something else."
		if _, err := SaveInstructions(InstructionsChange{Agents: []string{"agy"}, Extra: map[string]*string{id: &x}}); err == nil {
			t.Fatalf("setting %s beside a twin's different text went through", id)
		}
		if a, b := read("agy"), read("antigravity"); a != "Use tabs.\n" || b != "Use spaces.\n" {
			t.Fatalf("after refusing %s: agy %q, antigravity %q", id, a, b)
		}
	}
}

// A twin's own file that is a hard link is never emptied: that would
// empty the file it shares.
func TestTwinExtraHardLinkNotEmptied(t *testing.T) {
	h := sandbox(t)
	agyHere(t, h)
	write(t, filepath.Join(h, ".gemini/antigravity/agyhub_summaries_proto.pb"), "x")
	shared := filepath.Join(h, "mine.md")
	write(t, shared, "Be terse.\n")
	if err := os.MkdirAll(filepath.Dir(extraPath("antigravity")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(shared, extraPath("antigravity")); err != nil {
		t.Skip("no hard links here:", err)
	}
	terse := "Be terse."
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"agy"}, Extra: map[string]*string{"agy": &terse}}))
	none := ""
	ok(t)(SaveInstructions(InstructionsChange{Extra: map[string]*string{"agy": &none}}))
	if b, _ := os.ReadFile(shared); string(b) != "Be terse.\n" {
		t.Errorf("the hard-linked file was emptied: %q", b)
	}
	if b, _ := os.ReadFile(extraPath("antigravity")); string(b) != "Be terse.\n" {
		t.Errorf("antigravity's linked name: %q", b)
	}
}

// The target agent's own extra file is never overwritten or emptied when
// it is a link (symlink or hard link) to another file.
func TestExtraTargetHardLinkRefused(t *testing.T) {
	h := sandbox(t)
	agyHere(t, h)
	shared := filepath.Join(h, "owner.md")
	write(t, shared, "Keep me.\n")
	if err := os.MkdirAll(filepath.Dir(extraPath("agy")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(shared, extraPath("agy")); err != nil {
		t.Skip("no hard links here:", err)
	}
	for _, val := range []string{"Overwrite.", ""} {
		v := val
		if _, err := SaveInstructions(InstructionsChange{Agents: []string{"agy"}, Extra: map[string]*string{"agy": &v}}); err == nil {
			t.Fatalf("SaveInstructions(%q) succeeded on hard-linked target extra file", val)
		}
		if b, _ := os.ReadFile(shared); string(b) != "Keep me.\n" {
			t.Fatalf("hard-linked owner file was modified after %q: %q", val, b)
		}
	}
}
