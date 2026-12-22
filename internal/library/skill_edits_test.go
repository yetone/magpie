package library

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Joren on Discord: with skills given as copies, an agent's edit of one was
// undone at magpie's next start, the sync making the copy again from the
// library's. The newest edit goes to the library and every other agent
// instead; the library's own change wins when it is newer, and an edit that
// loses is kept with the backups.
func TestSkillCopyEditReachesTheOthers(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src/skills")
	skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
	write(t, filepath.Join(src, "pdf/forms.md"), "forms")
	ok(t)(InstallSkills(src, []string{"pdf"}, []string{"claude", "codex"}))
	ok(t)(SetSkillHow("", HowCopy))
	cl, cx := filepath.Join(h, ".claude/skills/pdf"), filepath.Join(h, ".codex/skills/pdf")
	tick := func() { time.Sleep(20 * time.Millisecond) }

	// Codex edits its copy, a file changed and one taken away
	tick()
	write(t, filepath.Join(cx, "SKILL.md"), "---\nname: pdf\ndescription: Edited in Codex\n---\n")
	if err := os.Remove(filepath.Join(cx, "forms.md")); err != nil {
		t.Fatal(err)
	}
	for range 2 { // a sync, and the one of the next start
		ok(t)(Sync())
		for _, p := range []string{cl, cx, filepath.Join(src, "pdf")} {
			if s := read(t, filepath.Join(p, "SKILL.md")); !strings.Contains(s, "Edited in Codex") {
				t.Fatalf("%s after a sync:\n%s", p, s)
			}
			if _, err := os.Stat(filepath.Join(p, "forms.md")); !os.IsNotExist(err) {
				t.Fatalf("%s still has forms.md: %v", p, err)
			}
		}
		if !ours(cl, "pdf") || !ours(cx, "pdf") || isLink(t, cx) {
			t.Fatal("the copies aren't magpie's any more")
		}
	}
	if !backedUp(t, "Read PDFs") {
		t.Error("the library's skill as it was isn't with the backups")
	}

	// Claude Code edits its copy, then the library's folder is edited by
	// hand after it: the library's wins, Claude Code's is kept aside
	tick()
	write(t, filepath.Join(cl, "SKILL.md"), "---\nname: pdf\ndescription: Edited in Claude\n---\n")
	tick()
	write(t, filepath.Join(src, "pdf/SKILL.md"), "---\nname: pdf\ndescription: Edited by hand\n---\n")
	ok(t)(Sync())
	for _, p := range []string{cl, cx} {
		if s := read(t, filepath.Join(p, "SKILL.md")); !strings.Contains(s, "Edited by hand") {
			t.Fatalf("%s after the library's change:\n%s", p, s)
		}
	}
	if !backedUp(t, "Edited in Claude") {
		t.Error("Claude Code's older edit was lost")
	}

	// both agents edit theirs: the newer one goes everywhere, the other is
	// kept aside
	tick()
	write(t, filepath.Join(cx, "SKILL.md"), "---\nname: pdf\ndescription: Codex again\n---\n")
	tick()
	write(t, filepath.Join(cl, "SKILL.md"), "---\nname: pdf\ndescription: Claude again\n---\n")
	ok(t)(Sync())
	for _, p := range []string{cl, cx, filepath.Join(src, "pdf")} {
		if s := read(t, filepath.Join(p, "SKILL.md")); !strings.Contains(s, "Claude again") {
			t.Fatalf("%s after two edits:\n%s", p, s)
		}
	}
	if !backedUp(t, "Codex again") {
		t.Error("Codex's older edit was lost")
	}

	// a copy only touched, the same bytes, takes nothing
	tick()
	now := time.Now()
	if err := os.Chtimes(filepath.Join(cx, "SKILL.md"), now, now); err != nil {
		t.Fatal(err)
	}
	ok(t)(Sync())
	if s := read(t, filepath.Join(src, "pdf/SKILL.md")); !strings.Contains(s, "Claude again") {
		t.Fatalf("library after a touch:\n%s", s)
	}
}

// backedUp is whether a SKILL.md with text in it is in the backups.
func backedUp(t *testing.T, text string) bool {
	t.Helper()
	found := false
	filepath.WalkDir(BackupDir(), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "SKILL.md" {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), text) {
				found = true
			}
		}
		return nil
	})
	return found
}

func TestSkillCopyMetadataDoesNotRevertLibrary(t *testing.T) {
	for _, file := range []string{"desktop.ini", "Thumbs.db", "docs/.DS_Store", "docs/desktop.ini"} {
		t.Run(file, func(t *testing.T) {
			h := sandbox(t)
			src := filepath.Join(h, "src/skills")
			lib := filepath.Join(src, "pdf")
			skill(t, lib, "pdf", "Original")
			write(t, filepath.Join(lib, "docs/forms.md"), "forms")
			ok(t)(InstallSkills(src, []string{"pdf"}, []string{"claude", "codex"}))
			ok(t)(SetSkillHow("", HowCopy))
			cx := filepath.Join(h, ".codex/skills/pdf")
			paths := []string{lib, cx, filepath.Join(h, ".claude/skills/pdf")}

			// Give the directory a later time than the library edit.
			touch := func(path string) {
				at := time.Now().Add(2 * time.Second)
				if err := os.Chtimes(path, at, at); err != nil {
					t.Fatal(err)
				}
			}
			skill(t, lib, "pdf", "Updated manually")
			meta := filepath.Join(cx, file)
			write(t, meta, "metadata")
			touch(filepath.Dir(meta))
			ok(t)(Sync())
			for _, p := range paths {
				if got := read(t, filepath.Join(p, "SKILL.md")); !strings.Contains(got, "Updated manually") {
					t.Errorf("%s reverted: %q", p, got)
				}
			}

			// A real deletion also changes only the directory time.
			if err := os.Remove(filepath.Join(cx, "docs/forms.md")); err != nil {
				t.Fatal(err)
			}
			touch(filepath.Join(cx, "docs"))
			ok(t)(Sync())
			for _, p := range paths {
				if _, err := os.Stat(filepath.Join(p, "docs/forms.md")); !os.IsNotExist(err) {
					t.Errorf("%s still has forms.md: %v", p, err)
				}
			}
		})
	}
}

// Shandy1972 on Discord: a local linked skill with Python scripts given as a
// copy (e.g. agy / Antigravity) gets __pycache__/*.pyc when the agent runs the
// script, updating the scripts/ directory mtime after a newer local edit to
// SKILL.md. Python runtime caches (__pycache__, .pytest_cache, .mypy_cache,
// .ruff_cache, *.pyc, *.pyo) are not edits: they must never be copied in or
// out, never trigger a reverse write over local source edits, and never cause
// spurious re-writes on Sync, while a real directory such as fixtures.pyc/
// stays part of the skill.
func TestSkillCopyIgnoresPythonRuntimeCaches(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "src/skills")
	lib := filepath.Join(src, "pytool")
	skill(t, lib, "pytool", "Original")
	write(t, filepath.Join(lib, "scripts/run.py"), "print('hi')\n")
	write(t, filepath.Join(lib, "fixtures.pyc/example.json"), `{"ok":true}`)
	// Pre-existing source caches must not be copied into the agent copy.
	write(t, filepath.Join(lib, "scripts/__pycache__/run.cpython-312.pyc"), "src-bytecode")
	write(t, filepath.Join(lib, "scripts/stale.pyo"), "src-pyo")

	ok(t)(InstallSkills(src, []string{"pytool"}, []string{"claude", "codex"}))
	ok(t)(SetSkillHow("", HowCopy))
	cx := filepath.Join(h, ".codex/skills/pytool")
	cl := filepath.Join(h, ".claude/skills/pytool")

	for _, cache := range []string{"scripts/__pycache__/run.cpython-312.pyc", "scripts/stale.pyo"} {
		if _, err := os.Stat(filepath.Join(cx, cache)); !os.IsNotExist(err) {
			t.Fatalf("copy received source cache %s: %v", cache, err)
		}
	}
	if got := read(t, filepath.Join(cx, "fixtures.pyc/example.json")); got != `{"ok":true}` {
		t.Fatalf("fixtures.pyc/example.json was skipped: %q", got)
	}

	// Only generating/removing Python runtime caches in the copy or source
	// must neither mark the copy behind nor rewrite it on Sync.
	later := time.Now().Add(2 * time.Second)
	for _, rel := range []string{
		"scripts/__pycache__/run.cpython-312.pyc",
		"scripts/helper.pyc",
		"scripts/helper.PYO",
		".pytest_cache/v/cache/nodeids",
		".mypy_cache/3.12/cache.json",
		".ruff_cache/result",
	} {
		p := filepath.Join(cx, filepath.FromSlash(rel))
		write(t, p, "cache")
		_ = os.Chtimes(p, later, later)
		_ = os.Chtimes(filepath.Dir(p), later, later)
	}
	_ = os.Chtimes(filepath.Join(cx, "scripts"), later, later)
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	if b := v.Skills[0].Behind; len(b) != 0 {
		t.Fatalf("runtime caches made copy look behind: %v", b)
	}
	res := ok(t)(Sync())
	if len(res.Changed) != 0 {
		t.Fatalf("runtime caches triggered sync writes: %v", res.Changed)
	}
	// Removing source __pycache__ also triggers no rewrite.
	if err := os.RemoveAll(filepath.Join(lib, "scripts/__pycache__")); err != nil {
		t.Fatal(err)
	}
	res = ok(t)(Sync())
	if len(res.Changed) != 0 {
		t.Fatalf("removing source __pycache__ triggered sync writes: %v", res.Changed)
	}

	// Exact repro: edit SKILL.md in local source, then agent runs Python in
	// copy generating __pycache__/*.pyc with a newer timestamp than SKILL.md.
	skill(t, lib, "pytool", "Updated locally")
	newer := time.Now().Add(4 * time.Second)
	pyc := filepath.Join(cx, "scripts/__pycache__/run.cpython-312.pyc")
	write(t, pyc, "newer-bytecode")
	_ = os.Chtimes(pyc, newer, newer)
	_ = os.Chtimes(filepath.Dir(pyc), newer, newer)
	_ = os.Chtimes(filepath.Join(cx, "scripts"), newer, newer)

	ok(t)(Sync())
	for _, p := range []string{lib, cx, cl} {
		if got := read(t, filepath.Join(p, "SKILL.md")); !strings.Contains(got, "Updated locally") {
			t.Errorf("%s reverted to stale copy: %q", p, got)
		}
		if _, err := os.Stat(filepath.Join(p, "scripts/__pycache__")); !os.IsNotExist(err) {
			t.Errorf("%s unexpectedly has scripts/__pycache__: %v", p, err)
		}
	}
	if backedUp(t, "Updated locally") {
		t.Error("local edit was needlessly moved to backups")
	}

	// A real edit in the copy alongside __pycache__ is taken into source
	// without copying the copy's cache in or deleting source's own cache.
	write(t, filepath.Join(lib, "scripts/__pycache__/keep.pyc"), "local-cache")
	realLater := time.Now().Add(8 * time.Second)
	write(t, filepath.Join(cx, "SKILL.md"), "---\nname: pytool\ndescription: Edited in copy\n---\n")
	write(t, filepath.Join(cx, "scripts/__pycache__/agent.pyc"), "agent-cache")
	_ = os.Chtimes(filepath.Join(cx, "SKILL.md"), realLater, realLater)
	ok(t)(Sync())
	if got := read(t, filepath.Join(lib, "SKILL.md")); !strings.Contains(got, "Edited in copy") {
		t.Fatalf("real edit in copy was not synced to source: %q", got)
	}
	if _, err := os.Stat(filepath.Join(lib, "scripts/__pycache__/agent.pyc")); !os.IsNotExist(err) {
		t.Errorf("agent's __pycache__/agent.pyc was copied back to source: %v", err)
	}
	if got := read(t, filepath.Join(lib, "scripts/__pycache__/keep.pyc")); got != "local-cache" {
		t.Errorf("source's own __pycache__/keep.pyc was removed: %q", got)
	}
}

// takeEdits must skip realDir resolution on symlinked project skills while
// still marking untouched copies and taking edits from copied project skills.
func TestTakeEditsSkipsSymlinkRealDir(t *testing.T) {
	sandbox(t)
	src := filepath.Join(t.TempDir(), "src")
	write(t, filepath.Join(src, "te-link", "SKILL.md"), "---\nname: te-link\ndescription: link\n---\nbody\n")
	write(t, filepath.Join(src, "te-copy", "SKILL.md"), "---\nname: te-copy\ndescription: copy\n---\nbody\n")
	ok(t)(InstallSkills(src, []string{"te-link", "te-copy"}, nil))

	projLink := filepath.Join(t.TempDir(), "proj-link")
	projCopy := filepath.Join(t.TempDir(), "proj-copy")
	if err := os.MkdirAll(projLink, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(projCopy, 0o755); err != nil {
		t.Fatal(err)
	}
	ok(t)(AddProject(projLink))
	ok(t)(ProjectSkill(projLink, "te-link", []string{"claude"}))
	ok(t)(AddProject(projCopy))
	ok(t)(ProjectCopy(projCopy, true))
	ok(t)(ProjectSkill(projCopy, "te-copy", []string{"claude"}))

	linkPath := filepath.Join(projLink, ".claude", "skills", "te-link")
	copyPath := filepath.Join(projCopy, ".claude", "skills", "te-copy")
	wantLink := filepath.Clean(linkPath)
	wantLinkReal := filepath.Join(realDir(filepath.Dir(linkPath)), filepath.Base(linkPath))

	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	var linkLooks atomic.Int64
	origLook := lookAt
	lookAt = func(p string) (part, bool) {
		c := filepath.Clean(p)
		if c == wantLink || c == wantLinkReal {
			linkLooks.Add(1)
		}
		return origLook(p)
	}
	t.Cleanup(func() { lookAt = origLook })

	res := &Result{}
	l.takeEdits(nil, res)
	if isLink(t, linkPath) && linkLooks.Load() > 0 {
		t.Fatalf("takeEdits called lookAt/realDir %d times on symlinked project skill %s", linkLooks.Load(), linkPath)
	}
	if !l.untouched[copyPath] {
		t.Fatalf("takeEdits did not mark untouched project copy %s", copyPath)
	}

	// Verify an actual edit inside a project copy is still taken into the library.
	// Push mtime forward explicitly so Linux coarse timestamps never fall on the
	// same tick as the copy's mark.
	editedFile := filepath.Join(copyPath, "SKILL.md")
	const wantEdited = "---\nname: te-copy\ndescription: edited\n---\nedited-in-project\n"
	write(t, editedFile, wantEdited)
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(editedFile, later, later); err != nil {
		t.Fatal(err)
	}
	l2, err := load()
	if err != nil {
		t.Fatal(err)
	}
	res2 := &Result{}
	l2.takeEdits(nil, res2)
	if len(res2.Problems) > 0 {
		t.Fatalf("takeEdits problems: %+v", res2.Problems)
	}
	if got := read(t, filepath.Join(skillDir("te-copy"), "SKILL.md")); got != wantEdited {
		t.Fatalf("project copy edit did not propagate to library: %q", got)
	}
}
