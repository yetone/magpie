package library

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// 噜噜噜~ on Discord: a set of instructions is a main rule and sub-rules.
// Written into an agent, the main rule goes into its own file and the
// sub-rules into a folder of the set's beside it, linked with relative
// links written again for where they went: none of a sub-rule is put into
// the main rule, and a sub-rule's link back to the main rule names the
// agent's own file.
func TestSubRulesWrittenBeside(t *testing.T) {
	h := sandbox(t)
	main := "Be brief.\n\nFor tests see [testing](testing.md#run)."
	ok(t)(SaveInstructions(InstructionsChange{
		Agents: []string{"claude", "codex"},
		Texts:  map[string]*string{defaultSet: &main},
		SubAdd: &SubChange{Set: defaultSet, Name: "testing", Text: "Run go test.\n\nBack to [the main rule](AGENTS.md)."},
	}))
	claude := filepath.Join(h, ".claude", "CLAUDE.md")
	part := partOf(t, claude)
	if !strings.Contains(part, "For tests see [testing](magpie-rules/default/testing.md#run).") {
		t.Errorf("the main rule's link isn't to where the sub-rule was written:\n%s", part)
	}
	if strings.Contains(part, "Run go test.") {
		t.Errorf("the sub-rule was put into the main rule:\n%s", part)
	}
	if !strings.HasPrefix(part, "Relative links below are files in ~/.claude/") {
		t.Errorf("the part doesn't say where its links start:\n%s", part)
	}
	sub := filepath.Join(h, ".claude", "magpie-rules", "default", "testing.md")
	if got := read(t, sub); got != "Run go test.\n\nBack to [the main rule](../../CLAUDE.md).\n" {
		t.Errorf("Claude Code's sub-rule: %q", got)
	}
	if got := read(t, filepath.Join(h, ".codex", "magpie-rules", "default", "testing.md")); got != "Run go test.\n\nBack to [the main rule](../../AGENTS.md).\n" {
		t.Errorf("Codex's sub-rule links back to its own AGENTS.md: %q", got)
	}
	// the library keeps it as it was given, relative to the set alone
	if got := read(t, filepath.Join(Dir(), "instruction-sets", "default", "testing.md")); got != "Run go test.\n\nBack to [the main rule](AGENTS.md).\n" {
		t.Errorf("the library's own copy: %q", got)
	}
	v, err := ReadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	if s := v.Sets[0]; len(s.Subs) != 1 || s.Subs[0].Name != "testing.md" || len(s.Issues) != 0 {
		t.Errorf("the set as the page has it: %+v", s)
	}
	for _, a := range v.Agents {
		if a.Edited {
			t.Errorf("%s reads as edited in its file", a.Agent)
		}
	}

	// moved into a folder: the main rule's link follows it, and its own
	// link back is written for where it is now
	ok(t)(SaveInstructions(InstructionsChange{SubMove: &SubChange{Set: defaultSet, Name: "testing.md", To: "guides/testing.md"}}))
	if got := setText(setPath(defaultSet)); !strings.Contains(got, "[testing](guides/testing.md#run)") {
		t.Errorf("the main rule's link didn't follow the move: %q", got)
	}
	if got := read(t, subPath(defaultSet, "guides/testing.md")); !strings.Contains(got, "[the main rule](../AGENTS.md)") {
		t.Errorf("the moved sub-rule's own link: %q", got)
	}
	if got := read(t, filepath.Join(h, ".claude", "magpie-rules", "default", "guides", "testing.md")); !strings.Contains(got, "(../../../CLAUDE.md)") {
		t.Errorf("Claude Code's moved sub-rule: %q", got)
	}
	if _, err := os.Stat(sub); !os.IsNotExist(err) {
		t.Errorf("the sub-rule's old file is still there: %v", err)
	}
	if !strings.Contains(partOf(t, claude), "(magpie-rules/default/guides/testing.md#run)") {
		t.Errorf("Claude Code's main rule didn't follow the move:\n%s", partOf(t, claude))
	}

	// a second one, then the first removed: its link is found broken
	ok(t)(SaveInstructions(InstructionsChange{SubAdd: &SubChange{Set: defaultSet, Name: "style", Text: "Tabs."}}))
	ok(t)(SaveInstructions(InstructionsChange{SubRemove: &SubChange{Set: defaultSet, Name: "guides/testing.md"}}))
	if _, err := os.Stat(filepath.Join(h, ".claude", "magpie-rules", "default", "guides")); !os.IsNotExist(err) {
		t.Errorf("the removed sub-rule's folder is still there: %v", err)
	}
	if read(t, filepath.Join(h, ".claude", "magpie-rules", "default", "style.md")) != "Tabs.\n" {
		t.Errorf("the other sub-rule went too")
	}
	v, _ = ReadInstructions()
	if is := v.Sets[0].Issues; len(is) != 1 || is[0].Why != "missing" || is[0].Target != "guides/testing.md#run" {
		t.Errorf("the broken link isn't found: %+v", is)
	}

	// every sub-rule gone: so is the folder of them
	ok(t)(SaveInstructions(InstructionsChange{SubRemove: &SubChange{Set: defaultSet, Name: "style.md"}}))
	if _, err := os.Stat(filepath.Join(h, ".claude", "magpie-rules")); !os.IsNotExist(err) {
		t.Errorf("magpie-rules is still there with no sub-rule: %v", err)
	}
}

// partOf is magpie's part of the file at p.
func partOf(t *testing.T, p string) string {
	t.Helper()
	_, block, _, ok := split(read(t, p))
	if !ok {
		t.Fatalf("%s has no part of magpie's: %q", p, read(t, p))
	}
	return block
}

// A sub-rule's file the user changed is theirs: a change of it in the
// library leaves it as it is, and says so, while the other agents get it.
func TestSubRuleEditedInPlaceStays(t *testing.T) {
	h := sandbox(t)
	main := "See [style](style.md)."
	ok(t)(SaveInstructions(InstructionsChange{
		Agents: []string{"claude", "codex"},
		Texts:  map[string]*string{defaultSet: &main},
		SubAdd: &SubChange{Set: defaultSet, Name: "style.md", Text: "Tabs."},
	}))
	mine := filepath.Join(h, ".claude", "magpie-rules", "default", "style.md")
	write(t, mine, "Tabs, mine.\n")
	aged(t, mine, time.Minute)
	next := "Spaces."
	res, err := SaveInstructions(InstructionsChange{SubTexts: map[string]map[string]*string{defaultSet: {"style.md": &next}}})
	if err != nil {
		t.Fatal(err)
	}
	if read(t, mine) != "Tabs, mine.\n" {
		t.Errorf("the user's edit was overwritten: %q", read(t, mine))
	}
	if !slices.ContainsFunc(res.Problems, func(p Problem) bool { return p.Agent == "claude" && strings.HasPrefix(p.What, "subrule:") }) {
		t.Errorf("no problem says Claude Code's sub-rule was left: %+v", res.Problems)
	}
	if got := read(t, filepath.Join(h, ".codex", "magpie-rules", "default", "style.md")); got != "Spaces.\n" {
		t.Errorf("Codex's sub-rule: %q", got)
	}
}

// Cursor's rule and WorkBuddy's JSON key have no folder to write files
// into: there the sub-rules follow the main rule, as before there were any.
func TestSubRulesInlineWithoutAFolder(t *testing.T) {
	h := sandbox(t)
	main := "See [style](style.md)."
	ok(t)(SaveInstructions(InstructionsChange{
		Agents: []string{"cursor"},
		Texts:  map[string]*string{defaultSet: &main},
		SubAdd: &SubChange{Set: defaultSet, Name: "style.md", Text: "Tabs."},
	}))
	got := read(t, filepath.Join(h, ".cursor", "rules", "magpie.mdc"))
	if !strings.Contains(got, "See [style](style.md).\n\nTabs.") {
		t.Errorf("Cursor's rule doesn't have the sub-rule after the main rule:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(h, ".cursor", "rules", "magpie-rules")); !os.IsNotExist(err) {
		t.Errorf("a folder was written among Cursor's rules: %v", err)
	}
}

// A set with no sub-rules is written as it always was, byte for byte: no
// line about links, nothing beside the file.
func TestSetWithoutSubRulesUnchanged(t *testing.T) {
	h := sandbox(t)
	text := "Be brief. See [docs](docs/x.md)."
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"claude"}, Shared: &text}))
	if got := partOf(t, filepath.Join(h, ".claude", "CLAUDE.md")); got != text {
		t.Errorf("magpie's part of CLAUDE.md: %q", got)
	}
	if _, err := os.Stat(filepath.Join(h, ".claude", "magpie-rules")); !os.IsNotExist(err) {
		t.Errorf("magpie-rules was made: %v", err)
	}
	v, _ := ReadInstructions()
	if len(v.Sets[0].Issues) != 0 {
		t.Errorf("a set without sub-rules has its links checked: %+v", v.Sets[0].Issues)
	}
}

// The preview is what a save would write, the page's texts not saved yet
// with it, and writes nothing.
func TestSubRulesPreviewWritesNothing(t *testing.T) {
	h := sandbox(t)
	main := "See [testing](testing.md)."
	ok(t)(SaveInstructions(InstructionsChange{
		Agents: []string{"claude"},
		Texts:  map[string]*string{defaultSet: &main},
		SubAdd: &SubChange{Set: defaultSet, Name: "testing.md", Text: "Run go test."},
	}))
	before := fileTree(t, h)
	draft := "Run go test -race."
	v, err := PreviewInstructions("claude", nil, map[string]map[string]*string{defaultSet: {"testing.md": &draft}})
	if err != nil {
		t.Fatal(err)
	}
	if after := fileTree(t, h); !maps2Equal(before, after) {
		t.Errorf("the preview wrote: %v", diffKeys(before, after))
	}
	if v.Status != "same" || len(v.Files) != 1 || v.Files[0].Status != "update" || v.Files[0].Text != "Run go test -race." {
		t.Errorf("preview: %+v", v)
	}
	if !slices.Contains(v.Links, LinkChange{File: "", From: "testing.md", To: "magpie-rules/default/testing.md"}) {
		t.Errorf("the preview's links: %+v", v.Links)
	}
}

// fileTree is every file below dir with its bytes and time.
func fileTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		st, _ := d.Info()
		b, _ := os.ReadFile(p)
		out[p] = st.ModTime().String() + "\x00" + string(b)
		return nil
	})
	return out
}

func maps2Equal(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func diffKeys(a, b map[string]string) []string {
	var out []string
	for k, v := range b {
		if a[k] != v {
			out = append(out, k)
		}
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			out = append(out, k+" (gone)")
		}
	}
	return out
}

// A set removed takes its sub-rules with it, here and in the agents.
func TestSetRemovedTakesItsSubRules(t *testing.T) {
	h := sandbox(t)
	main := "See [api](api.md)."
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"claude"}, Create: &InstrSet{ID: "team", Name: "Team Rules"}}))
	ok(t)(SaveInstructions(InstructionsChange{
		Texts:  map[string]*string{"team": &main},
		On:     map[string]bool{"team": true},
		SubAdd: &SubChange{Set: "team", Name: "api", Text: "REST."},
	}))
	p := filepath.Join(h, ".claude", "magpie-rules", "team-rules", "api.md")
	if read(t, p) != "REST.\n" {
		t.Fatalf("the set's sub-rule wasn't written beside CLAUDE.md, in a folder named for the set: %q", read(t, p))
	}
	ok(t)(SaveInstructions(InstructionsChange{Remove: "team"}))
	if _, err := os.Stat(subDir("team")); !os.IsNotExist(err) {
		t.Errorf("the set's folder of sub-rules is still in the library: %v", err)
	}
	if _, err := os.Stat(filepath.Join(h, ".claude", "magpie-rules")); !os.IsNotExist(err) {
		t.Errorf("the set's sub-rules are still beside CLAUDE.md: %v", err)
	}
}

// A sync carries the sub-rules with their set, and takes out here those
// the other computer took out.
func TestSubRulesCarried(t *testing.T) {
	sandbox(t)
	main := "See [a](a.md) and [b](sub/b.md)."
	ok(t)(SaveInstructions(InstructionsChange{
		Agents: []string{"claude"},
		Texts:  map[string]*string{defaultSet: &main},
		SubAdd: &SubChange{Set: defaultSet, Name: "a", Text: "A."},
	}))
	ok(t)(SaveInstructions(InstructionsChange{SubAdd: &SubChange{Set: defaultSet, Name: "sub/b", Text: "B, [back](../AGENTS.md)."}}))
	b, err := Collect()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(b)
	var got Bundle
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Subs[defaultSet]["sub/b.md"] != "B, [back](../AGENTS.md)." || got.Subs[defaultSet]["a.md"] != "A." {
		t.Fatalf("the bundle's sub-rules: %+v", got.Subs)
	}
	// the other computer took a.md out
	got.Instructions.Sets[0].Subs = []string{"sub/b.md"}
	delete(got.Subs[defaultSet], "a.md")
	ok(t)(Put(&got))
	if _, err := os.Stat(subPath(defaultSet, "a.md")); !os.IsNotExist(err) {
		t.Errorf("a.md, taken out there, is still here: %v", err)
	}
	if read(t, subPath(defaultSet, "sub/b.md")) != "B, [back](../AGENTS.md).\n" {
		t.Errorf("sub/b.md: %q", read(t, subPath(defaultSet, "sub/b.md")))
	}
	// a sub-rule's path that climbs out of its set is refused
	bad := got
	bad.Instructions.Sets = slices.Clone(got.Instructions.Sets)
	bad.Instructions.Sets[0].Subs = []string{"../../x.md"}
	bad.Subs = map[string]map[string]string{defaultSet: {"../../x.md": "x"}}
	if _, err := Put(&bad); err == nil {
		t.Errorf("a sub-rule climbing out of its set was taken")
	}
}

func TestSubRuleNames(t *testing.T) {
	for in, want := range map[string]string{
		"testing":          "testing.md",
		" Code Style ":     "Code-Style.md",
		`guides\style.md`:  "guides/style.md",
		"测试规范":             "测试规范.md",
		"/a/b/":            "a/b.md",
		"notes.MD":         "notes.MD",
		"a/b/c/d":          "",
		"../x":             "",
		".hidden":          "",
		"AGENTS.md":        "",
		"claude":           "",
		"guides/CLAUDE.md": "guides/CLAUDE.md",
		"a:b":              "",
		"con":              "",
		"":                 "",
	} {
		got, err := checkSubName(in)
		if want == "" && err == nil {
			t.Errorf("%q was taken, as %q", in, got)
		}
		if want != "" && (err != nil || got != want) {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
}

// Links in code are examples, a page's or an anchor are no file, and one
// by a full path is this computer's alone.
func TestSubRuleLinks(t *testing.T) {
	text := "See [a](a.md) and <https://x.dev>.\n\n```\n[b](b.md)\n```\n\nUse `[c](c.md)`, [d](/Users/me/d.md), [e](#top), [f](https://x.dev/f.md), [g](<g g.md>).\n\n[ref]: ./h.md \"H\"\n"
	var got []string
	for _, l := range scanLinks(text) {
		got = append(got, linkKind(l.target)+" "+l.target)
	}
	want := []string{"relative a.md", "absolute /Users/me/d.md", "anchor #top", "external https://x.dev/f.md", "relative g g.md", "relative ./h.md"}
	if !slices.Equal(got, want) {
		t.Errorf("links: %q\nwant %q", got, want)
	}
	is := packIssues(text, []string{"a.md", "h.md"}, map[string]string{"a.md": "[up](../x.md) [main](CLAUDE.md)", "h.md": ""}, "")
	wantIs := []LinkIssue{{"", "/Users/me/d.md", "absolute"}, {"", "g g.md", "missing"}, {"a.md", "../x.md", "missing"}}
	if !slices.Equal(is, wantIs) {
		t.Errorf("issues: %+v\nwant %+v", is, wantIs)
	}
	if got := relTo("magpie-rules/x/guides", "magpie-rules/x/style.md"); got != "../style.md" {
		t.Errorf("relTo: %q", got)
	}
	if got := relTo(".", "CLAUDE.md"); got != "CLAUDE.md" {
		t.Errorf("relTo from the top: %q", got)
	}
}

// 噜噜噜~ on Discord: manual links differing only in case (Android.md vs
// android.md) resolve to the sub-rule without reporting a broken link, rewrite
// to the canonical sub-rule path on write, and follow sub-rule renames.
func TestSubRuleLinksCaseInsensitive(t *testing.T) {
	h := sandbox(t)
	main := "See [Android](Android.md#build) and [iOS](IOS.MD)."
	ok(t)(SaveInstructions(InstructionsChange{
		Agents: []string{"claude"},
		Texts:  map[string]*string{defaultSet: &main},
		SubAdd: &SubChange{Set: defaultSet, Name: "android.md", Text: "Use Gradle. See [iOS](IOS.md)."},
	}))
	ok(t)(SaveInstructions(InstructionsChange{
		SubAdd: &SubChange{Set: defaultSet, Name: "ios.md", Text: "Use Xcode."},
	}))
	v, err := ReadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Sets[0].Issues) != 0 {
		t.Fatalf("case-only difference reported as broken link: %+v", v.Sets[0].Issues)
	}
	claude := filepath.Join(h, ".claude", "CLAUDE.md")
	part := partOf(t, claude)
	if !strings.Contains(part, "[Android](magpie-rules/default/android.md#build)") || !strings.Contains(part, "[iOS](magpie-rules/default/ios.md)") {
		t.Errorf("links did not rewrite to canonical sub-rule paths:\n%s", part)
	}
	// Renaming android.md updates the capitalized Android.md link in main too.
	ok(t)(SaveInstructions(InstructionsChange{SubMove: &SubChange{Set: defaultSet, Name: "android.md", To: "mobile/android.md"}}))
	if got := setText(setPath(defaultSet)); !strings.Contains(got, "[Android](mobile/android.md#build)") {
		t.Errorf("case-different link did not follow move: %q", got)
	}
	if got := read(t, subPath(defaultSet, "mobile/android.md")); !strings.Contains(got, "[iOS](../ios.md)") {
		t.Errorf("moved sub-rule's case-different sibling link did not canonicalize: %q", got)
	}
}

// 噜噜噜~ on Discord: locking a sub-rule protects it from edits, renames and
// removal until unlocked, and reordering sub-rules persists and syncs cleanly.
func TestSubRuleLockAndOrder(t *testing.T) {
	sandbox(t)
	ok(t)(SaveInstructions(InstructionsChange{
		Agents: []string{"claude"},
		SubAdd: &SubChange{Set: defaultSet, Name: "a", Text: "A."},
	}))
	ok(t)(SaveInstructions(InstructionsChange{
		SubAdd: &SubChange{Set: defaultSet, Name: "b", Text: "B."},
	}))
	// Reorder b before a.
	ok(t)(SaveInstructions(InstructionsChange{
		SubOrder: &SubOrderChange{Set: defaultSet, Order: []string{"b.md", "a.md"}},
	}))
	v, err := ReadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Sets[0].Subs) != 2 || v.Sets[0].Subs[0].Name != "b.md" || v.Sets[0].Subs[1].Name != "a.md" {
		t.Fatalf("unexpected sub-rule order: %+v", v.Sets[0].Subs)
	}
	// Invalid orders are refused.
	if _, err := SaveInstructions(InstructionsChange{SubOrder: &SubOrderChange{Set: defaultSet, Order: []string{"b.md"}}}); err == nil {
		t.Errorf("incomplete sub-rule order was accepted")
	}
	if _, err := SaveInstructions(InstructionsChange{SubOrder: &SubOrderChange{Set: defaultSet, Order: []string{"b.md", "b.md"}}}); err == nil {
		t.Errorf("duplicate sub-rule order was accepted")
	}

	// Lock a.md: edit, move and remove are refused.
	ok(t)(SaveInstructions(InstructionsChange{
		SubLock: &SubLockChange{Set: defaultSet, Name: "a.md", Locked: true},
	}))
	v, _ = ReadInstructions()
	if !v.Sets[0].Subs[1].Locked || v.Sets[0].Subs[0].Locked {
		t.Fatalf("expected only a.md locked: %+v", v.Sets[0].Subs)
	}
	changed := "A changed."
	if _, err := SaveInstructions(InstructionsChange{SubTexts: map[string]map[string]*string{defaultSet: {"a.md": &changed}}}); err == nil {
		t.Errorf("editing a locked sub-rule succeeded")
	}
	if _, err := SaveInstructions(InstructionsChange{SubMove: &SubChange{Set: defaultSet, Name: "a.md", To: "c.md"}}); err == nil {
		t.Errorf("moving a locked sub-rule succeeded")
	}
	if _, err := SaveInstructions(InstructionsChange{SubRemove: &SubChange{Set: defaultSet, Name: "a.md"}}); err == nil {
		t.Errorf("removing a locked sub-rule succeeded")
	}

	// Bundle sync carries SubLocked and rejects unknown locked entries.
	collected, err := Collect()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(collected)
	var b Bundle
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(b.Instructions.Sets[0].SubLocked, []string{"a.md"}) {
		t.Fatalf("bundle missing SubLocked: %+v", b.Instructions.Sets[0])
	}
	bad := b
	bad.Instructions.Sets = slices.Clone(b.Instructions.Sets)
	bad.Instructions.Sets[0].SubLocked = []string{"missing.md"}
	if _, err := Put(&bad); err == nil {
		t.Errorf("bundle with unknown SubLocked entry was accepted")
	}

	// Unlocking re-enables edit and removal.
	ok(t)(SaveInstructions(InstructionsChange{
		SubLock: &SubLockChange{Set: defaultSet, Name: "a.md", Locked: false},
	}))
	ok(t)(SaveInstructions(InstructionsChange{SubTexts: map[string]map[string]*string{defaultSet: {"a.md": &changed}}}))
	if got := read(t, subPath(defaultSet, "a.md")); got != "A changed.\n" {
		t.Errorf("unlocked sub-rule text: %q", got)
	}
	ok(t)(SaveInstructions(InstructionsChange{SubRemove: &SubChange{Set: defaultSet, Name: "a.md"}}))
}
