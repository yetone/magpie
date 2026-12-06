package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A set's id is any name a file can have: "deepseek v3" is one. Only what
// can't name a file on every system a sync reaches is no id.
func TestSetIDs(t *testing.T) {
	for _, id := range []string{"deepseek v3", "work", "s1abc", "DeepSeek V3.2", "写作 规范", "a(b)", "a&b", strings.Repeat("x", maxSetID)} {
		if !setIDOK(id) || fixSetID(id) != id {
			t.Errorf("%q isn't kept as an id", id)
		}
	}
	for _, id := range []string{"", "../x", "a/b", `a\b`, "a:b", "a?", `"a"`, "a|b", "a<b>", "a*", " a", "a ", ".a", "a.", "..",
		"con", "NUL.md", "com1", "LPT9", "a\x00b", "a\nb", "a\tb", strings.Repeat("x", maxSetID+1), "\xff"} {
		if setIDOK(id) {
			t.Errorf("%q is taken as an id", id)
		}
		if f := fixSetID(id); !setIDOK(f) || f == defaultSet {
			t.Errorf("%q fixed to %q, no id either", id, f)
		}
	}
	if fixSetID("a/b") != fixSetID("a/b") || fixSetID("") == defaultSet {
		t.Error("fixSetID isn't one id for one name")
	}
	// a borrowed set of a remote's longest id is still one
	if id := setID("remote", strings.Repeat("x", maxSetID)); !setIDOK(id) {
		t.Errorf("borrowed id %q", id)
	}
}

// gandli on X: a WebDAV sync failed with "the library: set name
// \"deepseek v3\": use letters, digits, - and _ only", a set's id the
// other computer's library has and uses. It comes in as it is, its text
// with it and still the one the agents read. An id no file can have comes
// in under one that can, never refusing the library or writing outside it.
func TestSyncedSetIDsComeIn(t *testing.T) {
	h := sandbox(t)
	b := &Bundle{
		Instructions: Instructions{Agents: []string{"claude"}, Active: "deepseek v3", Sets: []InstrSet{
			{ID: "deepseek v3", Name: "deepseek v3"},
			{ID: "../escape", Name: "Out"},
			{ID: "a:b", Name: "Colon"},
			{ID: "a-b", Name: "Taken"},
			{ID: "con", Name: "Device"},
		}},
		Texts: map[string]string{"default": "Base.", "deepseek v3": "Use DeepSeek V3.", "../escape": "Stay in.", "a:b": "Colon.", "a-b": "Dash.", "con": "Device."},
	}
	before := mustJSON(t, b)
	r, err := Put(b)
	if err != nil {
		t.Fatalf("the library was refused: %v", err)
	}
	if len(r.Problems) > 0 {
		t.Fatalf("problems: %+v", r.Problems)
	}
	if mustJSON(t, b) != before {
		t.Error("Put changed the bundle it was given")
	}
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if l.sharedSet() != "deepseek v3" || setText(l.sharedPath()) != "Use DeepSeek V3." {
		t.Errorf("the set on is %q, reading %q", l.sharedSet(), setText(l.sharedPath()))
	}
	if got := readText(filepath.Join(Dir(), "instruction-sets", "deepseek v3.md")); got != "Use DeepSeek V3." {
		t.Errorf("deepseek v3's file: %q", got)
	}
	texts := map[string]string{}
	for _, s := range l.Instructions.Sets {
		if !setIDOK(s.ID) {
			t.Errorf("set %q kept under an id no file can have", s.ID)
		}
		texts[s.Name] = setText(l.textPath(s.ID))
	}
	for name, want := range map[string]string{"deepseek v3": "Use DeepSeek V3.", "Out": "Stay in.", "Colon": "Colon.", "Taken": "Dash.", "Device": "Device."} {
		if texts[name] != want {
			t.Errorf("set %s reads %q, want %q (%+v)", name, texts[name], want, l.Instructions.Sets)
		}
	}
	if slices.ContainsFunc(l.Instructions.Sets, func(s InstrSet) bool { return s.Name == "Colon" && s.ID == "a-b" }) {
		t.Error("a:b took the id of a-b")
	}
	if _, err := os.Stat(filepath.Join(Dir(), "escape.md")); err == nil {
		t.Error("a set's id wrote outside instruction-sets")
	}
	if _, err := os.Stat(filepath.Join(h, "escape.md")); err == nil {
		t.Error("a set's id wrote outside the library")
	}

	// the same library again changes nothing: the ids fixed are the same
	again := mustJSON(t, l.Instructions)
	ok(t)(Put(b))
	if l2, _ := load(); mustJSON(t, l2.Instructions) != again {
		t.Errorf("a second sync moved the sets: %s, then %s", again, mustJSON(t, l2.Instructions))
	}
	// and what this computer passes on is taken in by the next as it is
	out, err := Collect()
	if err != nil {
		t.Fatal(err)
	}
	if err := out.check(); err != nil {
		t.Errorf("this library, passed on, is refused: %v", err)
	}
}

// A set is made under any id a file can have, and a path never.
func TestCreateSetID(t *testing.T) {
	sandbox(t)
	text := "Use DeepSeek V3."
	ok(t)(SaveInstructions(InstructionsChange{Create: &InstrSet{ID: "deepseek v3", Name: "deepseek v3"}, Texts: map[string]*string{"deepseek v3": &text}}))
	for _, id := range []string{"../x", "a/b", "", " a", "con"} {
		if _, err := SaveInstructions(InstructionsChange{Create: &InstrSet{ID: id, Name: "X"}}); err == nil {
			t.Errorf("a set made as %q", id)
		}
	}
}
