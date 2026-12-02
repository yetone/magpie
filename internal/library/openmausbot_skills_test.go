package library

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// ombHome makes OpenMausBot's data folder in the sandbox, with one skill
// the user brought in from Claude Code themselves, as its import writes
// it, and gives back the folder.
func ombHome(t *testing.T, h string) string {
	t.Helper()
	d := filepath.Join(h, ".openmausbot")
	t.Setenv("OMB_DATA_DIR", "")
	mine := filepath.Join(d, "imported-skills", "mine")
	write(t, filepath.Join(mine, "SKILL.md"), "---\nname: mine\ndescription: The user's\n---\n")
	digest, ok := ombDigest(mine)
	if !ok {
		t.Fatal("no digest of the user's import")
	}
	sum := sha256.Sum256([]byte(read(t, filepath.Join(mine, "SKILL.md"))))
	idx := fmt.Sprintf(`{
  "mine": {
    "description": "The user's",
    "source": "claudeCode",
    "root": %q,
    "origin": %q,
    "label": "~/.claude/skills/mine",
    "sha256": %q,
    "filesSha256": %q,
    "importedAt": "2026-11-30T10:00:00.000Z",
    "warnings": []
  }
}
`, filepath.Join(h, ".claude", "skills"), filepath.Join(h, ".claude", "skills", "mine"), hex.EncodeToString(sum[:]), digest)
	write(t, ombIndex(d), idx)
	os.Chmod(ombIndex(d), 0o600)
	return d
}

func ombEntries(t *testing.T, d string) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	if err := json.Unmarshal([]byte(read(t, ombIndex(d))), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// j8qrlPuu2Rd8myv on X: OpenMausBot reads ~/.claude/skills under its
// Claude engine alone, so with magpie's (OpenAI-compatible) engine the
// library's skills were gone. They go into its imported-skills store,
// which every engine is offered, each entry as OpenMausBot's own import
// writes it; the user's own imports stay as they are.
func TestOpenMausBotSkills(t *testing.T) {
	h := sandbox(t)
	d := ombHome(t, h)
	tg := targetByID("openmausbot")
	if tg == nil || tg.OMB != d || tg.Skills != filepath.Join(d, "imported-skills") {
		t.Fatalf("openmausbot target: %+v", tg)
	}
	theirs := ombEntries(t, d)["mine"]

	src := filepath.Join(h, "src", "skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	skill(t, filepath.Join(src, "Big_Name"), "Big_Name", "Not a name OpenMausBot takes")
	r, err := InstallSkills(src, []string{"pdf", "Big_Name"}, []string{"openmausbot"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) != 1 || r.Problems[0].What != "skill:Big_Name" {
		t.Fatalf("problems: %+v", r.Problems)
	}
	cp := filepath.Join(tg.Skills, "pdf")
	if !ours(cp, "pdf") || linked(cp) {
		t.Fatalf("pdf isn't magpie's copy in the store")
	}
	if _, err := os.Lstat(filepath.Join(tg.Skills, "Big_Name")); err == nil {
		t.Error("a skill OpenMausBot can't name was put in the store")
	}
	es := ombEntries(t, d)
	if fmt.Sprint(es["mine"]) != fmt.Sprint(theirs) {
		t.Errorf("the user's own entry changed: %v", es["mine"])
	}
	e := es["pdf"]
	sum := sha256.Sum256([]byte(read(t, filepath.Join(cp, "SKILL.md"))))
	digest, _ := ombDigest(cp)
	if e["description"] != "Read PDFs" || e["source"] != "claudeCode" || e["label"] != "magpie" ||
		e["root"] != skillsDir() || e["origin"] != skillDir("pdf") ||
		e["sha256"] != hex.EncodeToString(sum[:]) || e["filesSha256"] != digest ||
		!strings.HasSuffix(fmt.Sprint(e["importedAt"]), "Z") || fmt.Sprint(e["warnings"]) != "[]" || len(e) != 9 {
		t.Errorf("pdf's entry: %v", e)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(ombIndex(d)); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("index mode: %v %v", fi.Mode(), err)
		}
	}

	// a sync with nothing changed writes nothing
	before := read(t, ombIndex(d))
	ok(t)(SomeSkillsAgents([]string{"Big_Name"}, []string{"openmausbot"}, false))
	if read(t, ombIndex(d)) != before {
		t.Error("a sync with nothing new rewrote the index")
	}

	// given to Claude Code too: an engine loading ~/.claude/skills skips
	// the copy (loadedInPlace), so it isn't offered twice
	ok(t)(SomeSkillsAgents([]string{"pdf"}, []string{"claude"}, true))
	claude := targetByID("claude")
	if e := ombEntries(t, d)["pdf"]; e["root"] != claude.Skills || e["origin"] != filepath.Join(claude.Skills, "pdf") {
		t.Errorf("pdf given to Claude Code too: %v", e)
	}

	// unticked: magpie's copy and entry go, the user's stay
	ok(t)(SomeSkillsAgents([]string{"pdf"}, []string{"openmausbot"}, false))
	if _, err := os.Lstat(cp); err == nil {
		t.Error("magpie's copy stayed")
	}
	es = ombEntries(t, d)
	if _, there := es["pdf"]; there || fmt.Sprint(es["mine"]) != fmt.Sprint(theirs) {
		t.Errorf("index after unticking: %v", es)
	}
	if _, err := os.Stat(filepath.Join(tg.Skills, "mine", "SKILL.md")); err != nil {
		t.Errorf("the user's import is gone: %v", err)
	}
}

// OpenMausBot's own skill by a library skill's name stays its own, the
// library's left out, and is never set aside for it.
func TestOpenMausBotOwnSkillKept(t *testing.T) {
	h := sandbox(t)
	d := ombHome(t, h)
	src := filepath.Join(h, "src", "skills")
	skill(t, filepath.Join(src, "mine"), "mine", "The library's")
	r, err := InstallSkills(src, []string{"mine"}, []string{"openmausbot"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) != 1 || !r.Problems[0].Own || r.Problems[0].Agent != "openmausbot" {
		t.Fatalf("problems: %+v", r.Problems)
	}
	if got := read(t, filepath.Join(d, "imported-skills", "mine", "SKILL.md")); !strings.Contains(got, "The user's") {
		t.Errorf("the user's own skill was written over: %q", got)
	}
	if ombEntries(t, d)["mine"]["label"] != "~/.claude/skills/mine" {
		t.Error("the user's own entry was written over")
	}
	if _, err := UseLibrarySkills([]string{"mine"}, "openmausbot"); err == nil {
		t.Error("OpenMausBot's own skill was set aside for the library's")
	}
	ok(t)(KeepAgentSkills([]string{"mine"}, "openmausbot"))
}

// A copy changed in OpenMausBot's store is neither written over nor given
// an entry to fit the change (OpenMausBot leaves a changed copy out); an
// index that isn't JSON is never written over.
func TestOpenMausBotEditedCopyAndBadIndex(t *testing.T) {
	h := sandbox(t)
	d := ombHome(t, h)
	src := filepath.Join(h, "src", "skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	// no index yet: made private, as OpenMausBot makes it
	os.Remove(ombIndex(d))
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"openmausbot"}))
	if fi, err := os.Stat(ombIndex(d)); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("new index: %v %v", fi, err)
	}
	cp := filepath.Join(d, "imported-skills", "pdf")
	entry := ombEntries(t, d)["pdf"]
	edit := filepath.Join(cp, "scripts", "run.sh")
	write(t, edit, "echo edited\n")
	// dated after the mark: an edit at the mark's own time is taken for
	// the copy as made (copyIsFresh), and the file clock can give both
	// the same time
	made, marked := copiedAt(cp)
	if !marked {
		t.Fatal("the copy has no mark")
	}
	later := made.Add(time.Minute)
	if err := os.Chtimes(edit, later, later); err != nil {
		t.Fatal(err)
	}
	r, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) != 1 || r.Problems[0].What != "skill:pdf" || r.Problems[0].Own {
		t.Fatalf("problems: %+v", r.Problems)
	}
	if read(t, edit) != "echo edited\n" {
		t.Error("the edit was written over")
	}
	if fmt.Sprint(ombEntries(t, d)["pdf"]) != fmt.Sprint(entry) {
		t.Error("the entry was made to fit the edit")
	}
	// unticked, the edited copy is kept with the backups
	ok(t)(SomeSkillsAgents([]string{"pdf"}, []string{"openmausbot"}, false))
	if _, err := os.Lstat(cp); err == nil {
		t.Error("the edited copy stayed in the store")
	}
	backups, _ := filepath.Glob(filepath.Join(BackupDir(), "*", "*", "skills", "pdf", "scripts", "run.sh"))
	if len(backups) != 1 {
		t.Errorf("edited copy not in the backups: %v", backups)
	}

	write(t, ombIndex(d), "{not json")
	r, err = SomeSkillsAgents([]string{"pdf"}, []string{"openmausbot"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(r.Problems, func(p Problem) bool { return p.Agent == "openmausbot" && p.What == "skills" }) {
		t.Errorf("a broken index wasn't reported: %+v", r.Problems)
	}
	if read(t, ombIndex(d)) != "{not json" {
		t.Error("a broken index was written over")
	}
}

// ombDigest is OpenMausBot's folderDigest: names in JavaScript's order
// (UTF-16 code units, where "😀" comes before "～" though its UTF-8 is
// after), a folder before what is in it, the executable bit, and null for
// a link.
func TestOMBDigest(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "SKILL.md"), "a")
	write(t, filepath.Join(d, "B", "x.txt"), "b")
	write(t, filepath.Join(d, "～"), "c")
	write(t, filepath.Join(d, "😀"), "e")
	if runtime.GOOS != "windows" {
		os.Chmod(filepath.Join(d, "SKILL.md"), 0o755)
	}
	h := func(s string) string { x := sha256.Sum256([]byte(s)); return hex.EncodeToString(x[:]) }
	x := "x"
	if runtime.GOOS == "windows" {
		x = "-"
	}
	want := h("d B\n" +
		"f - B/x.txt " + h("b") + "\n" +
		"f " + x + " SKILL.md " + h("a") + "\n" +
		"f - 😀 " + h("e") + "\n" +
		"f - ～ " + h("c") + "\n")
	if got, ok := ombDigest(d); !ok || got != want {
		t.Errorf("digest %s %v, want %s", got, ok, want)
	}
	if runtime.GOOS == "windows" {
		return
	}
	if err := os.Symlink("SKILL.md", filepath.Join(d, "link")); err != nil {
		t.Fatal(err)
	}
	if _, ok := ombDigest(d); ok {
		t.Error("a folder with a link has a digest")
	}
}
