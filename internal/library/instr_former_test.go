package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// asOlderMagpie leaves the sandbox home h as a magpie before the move left
// it (MEGA_COOKING on X): owner's part (agy's or the app's), and the
// sub-rules' files beside it, in ~/.gemini/config, own being the user's
// text before it there. With Gemini CLI switched on (geminiOn),
// ~/.gemini/GEMINI.md and the files beside it are Gemini CLI's, as
// written; else that file holds gemini, the user's own text, or is gone.
func asOlderMagpie(t *testing.T, h, owner, own, gemini string, geminiOn bool) (old string) {
	t.Helper()
	now := filepath.Join(h, ".gemini", "GEMINI.md")
	cfg := filepath.Join(h, ".gemini", "config")
	part := strings.ReplaceAll(partOf(t, now), "~/.gemini/", "~/.gemini/config/")
	old = filepath.Join(cfg, "GEMINI.md")
	write(t, old, withBlock(own, part))
	if !geminiOn {
		if gemini == "" {
			if err := os.Remove(now); err != nil {
				t.Fatal(err)
			}
		} else {
			write(t, now, gemini)
		}
	}
	rules, oldRules := filepath.Join(h, ".gemini", subRulesDir), filepath.Join(cfg, subRulesDir)
	if exists(rules) {
		err := filepath.WalkDir(rules, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(p)
			if err == nil {
				write(t, strings.Replace(p, rules, oldRules, 1), string(b))
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if !geminiOn {
			os.RemoveAll(rules)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	var files []SubagentFile
	for _, id := range []string{"gemini", "agy", "antigravity"} {
		a := l.applied(id)
		if a.InstrHash == "" {
			continue
		}
		for _, f := range a.InstrFiles {
			f.Path = strings.Replace(f.Path, rules, oldRules, 1)
			files = append(files, f)
		}
		if id != "gemini" {
			a.Instructions, a.InstrHash, a.InstrFiles = false, "", nil
		}
	}
	a := l.applied(owner)
	a.Instructions, a.InstrHash, a.InstrFiles = true, hash(part), files
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	return old
}

// MEGA_COOKING on X: Antigravity's part was written into ~/.gemini/config/
// GEMINI.md, which the Instructions tab showed as its file; Antigravity
// reads ~/.gemini/GEMINI.md too, as Gemini CLI does, and the IDE that one
// alone. The part goes into ~/.gemini/GEMINI.md now. The one an older
// magpie left in ~/.gemini/config/GEMINI.md is taken out by the next sync,
// as long as it is as magpie wrote it, leaving the user's own text there,
// and the file is gone when nothing else was in it. A user's own
// ~/.gemini/GEMINI.md keeps every line, the part written after them.
func TestAntigravityPartLeavesConfigGEMINI(t *testing.T) {
	shared := "Use tabs."
	want := blockBegin + "\nUse tabs.\n" + blockEnd + "\n"
	for _, c := range []struct {
		name, own, gemini string
		on                []string
	}{
		{"magpie's alone", "", "", []string{"agy"}},
		{"beside the user's", "My config rule.", "My Gemini rule.", []string{"agy"}},
		{"the app's", "", "", []string{"antigravity"}},
		{"with Gemini CLI on", "", "", []string{"gemini", "agy"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, _ := antigravity(t)
			write(t, filepath.Join(h, ".gemini/antigravity/agyhub_summaries_proto.pb"), "x")
			ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: c.on}))
			now := filepath.Join(h, ".gemini", "GEMINI.md")
			if s := read(t, now); s != want {
				t.Fatalf("~/.gemini/GEMINI.md:\n%q", s)
			}
			owner := c.on[len(c.on)-1]
			old := asOlderMagpie(t, h, owner, c.own, c.gemini, c.on[0] == "gemini")
			ok(t)(Sync())
			got := read(t, now)
			if c.gemini == "" && got != want {
				t.Errorf("~/.gemini/GEMINI.md after the sync:\n%q", got)
			}
			if c.gemini != "" && (!strings.HasPrefix(got, c.gemini+"\n") || partOf(t, now) != shared) {
				t.Errorf("the user's ~/.gemini/GEMINI.md lost a line, or has no part:\n%q", got)
			}
			if c.own == "" {
				if exists(old) {
					t.Errorf("~/.gemini/config/GEMINI.md, magpie's alone, is still there:\n%q", read(t, old))
				}
			} else if s := read(t, old); s != c.own+"\n" {
				t.Errorf("~/.gemini/config/GEMINI.md after the sync:\n%q", s)
			}
			v, err := ReadInstructions()
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range v.Agents {
				if a.Path == now && (a.Edited || !a.On) {
					t.Errorf("row %+v", a)
				}
			}
			// and nothing more on the next
			ok(t)(Sync())
			if s := read(t, now); s != got {
				t.Errorf("a second sync changed ~/.gemini/GEMINI.md:\n%q", s)
			}
		})
	}
}

// A part the user edited in ~/.gemini/config/GEMINI.md is theirs: the
// file is left byte for byte, while ~/.gemini/GEMINI.md gets the part.
func TestAntigravityEditedConfigPartStays(t *testing.T) {
	h, _ := antigravity(t)
	shared := "Use tabs."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"agy"}}))
	old := asOlderMagpie(t, h, "agy", "", "", false)
	edited := strings.Replace(read(t, old), "Use tabs.", "Use tabs. Keep lines short.", 1)
	write(t, old, edited)
	ok(t)(Sync())
	if s := read(t, old); s != edited {
		t.Errorf("the user's edit in ~/.gemini/config/GEMINI.md:\n%q", s)
	}
	if p := partOf(t, filepath.Join(h, ".gemini", "GEMINI.md")); p != shared {
		t.Errorf("~/.gemini/GEMINI.md's part: %q", p)
	}
}

// The library's text changed since an older magpie wrote the old part:
// the part on record is still magpie's, and goes.
func TestAntigravityConfigPartOfAnOlderText(t *testing.T) {
	h, _ := antigravity(t)
	shared := "Use tabs."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"agy"}}))
	old := asOlderMagpie(t, h, "agy", "", "", false)
	spaces := "Use spaces."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &spaces}))
	if exists(old) {
		t.Errorf("the old part is still there:\n%q", read(t, old))
	}
	if p := partOf(t, filepath.Join(h, ".gemini", "GEMINI.md")); p != spaces {
		t.Errorf("~/.gemini/GEMINI.md's part: %q", p)
	}
}

// The sub-rules' files an older magpie wrote beside ~/.gemini/config/
// GEMINI.md go with its part, and are written beside ~/.gemini/GEMINI.md,
// whether Antigravity's part is its own or Gemini CLI's, switched on too.
func TestAntigravityConfigSubRulesGo(t *testing.T) {
	for _, on := range [][]string{{"agy"}, {"gemini", "agy"}} {
		t.Run(strings.Join(on, "+"), func(t *testing.T) {
			h, cfg := antigravity(t)
			main := "Be brief.\n\nFor tests see [testing](testing.md)."
			ok(t)(SaveInstructions(InstructionsChange{
				Agents: on,
				Texts:  map[string]*string{defaultSet: &main},
				SubAdd: &SubChange{Set: defaultSet, Name: "testing", Text: "Run go test."},
			}))
			sub := filepath.Join(h, ".gemini", subRulesDir, "default", "testing.md")
			if !exists(sub) {
				t.Fatalf("no sub-rule beside ~/.gemini/GEMINI.md")
			}
			old := asOlderMagpie(t, h, "agy", "", "", on[0] == "gemini")
			if !exists(filepath.Join(cfg, subRulesDir, "default", "testing.md")) {
				t.Fatal("the older sub-rule wasn't set up")
			}
			ok(t)(Sync())
			if exists(old) {
				t.Errorf("the old part is still there:\n%q", read(t, old))
			}
			if exists(filepath.Join(cfg, subRulesDir)) {
				t.Errorf("~/.gemini/config/%s is still there", subRulesDir)
			}
			if s := read(t, sub); s != "Run go test.\n" {
				t.Errorf("the sub-rule beside ~/.gemini/GEMINI.md: %q", s)
			}
		})
	}
}

// A start-up apply that finds the library emptied leaves the old part
// where it is too: it may be the only copy left (#5709).
func TestAntigravityConfigPartStaysWhenTheLibraryIsLost(t *testing.T) {
	h, _ := antigravity(t)
	shared := "Use tabs."
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"agy"}}))
	old := asOlderMagpie(t, h, "agy", "", "", false)
	before := read(t, old)
	lostLibrary(t, nil, map[string]*Applied{"agy": {Instructions: true, InstrHash: hash(shared)}})
	ok(t)(Sync())
	if s := read(t, old); s != before {
		t.Errorf("~/.gemini/config/GEMINI.md, the library lost:\n%q", s)
	}
}
