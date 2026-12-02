//go:build windows

package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #8587 (ichikoori, Windows 11): a Codex skill of six files, imported and
// put back, is whole in ~/.codex/skills again, by the link the import
// made there and by a junction (what Windows links with without Developer
// Mode), its target written in another case too; the library keeps no
// copy and says nothing went wrong.
func TestPutBackCodexFolderOnWindows(t *testing.T) {
	for _, how := range []string{"import", "junction", "junction-case"} {
		t.Run(how, func(t *testing.T) {
			h := sandbox(t)
			entry := filepath.Join(h, ".codex", "skills", "notes")
			files := map[string]string{
				"SKILL.md":            "---\nname: notes\ndescription: Mine\n---\n\n# notes\n",
				"scripts/run.ps1":     "echo hi\n",
				"assets/a.txt":        "a\n",
				"assets/b.txt":        "b\n",
				"references/guide.md": "guide\n",
				"references/more.md":  "more\n",
			}
			for f, body := range files {
				write(t, filepath.Join(entry, f), body)
			}
			ok(t)(ImportSkill("notes"))
			if !ours(entry, "notes") {
				t.Fatal("codex wasn't given the library's")
			}
			if how != "import" {
				if err := unlink(entry); err != nil {
					t.Fatal(err)
				}
				to := skillDir("notes")
				if how == "junction-case" {
					to = strings.ToUpper(to[:1]) + strings.ToLower(to[1:])
				}
				if err := junction(to, entry); err != nil {
					t.Fatal(err)
				}
			}
			res, err := RemoveSkill("notes")
			if err != nil {
				t.Fatal(err)
			}
			if fi, err := os.Lstat(entry); err != nil || linkEntry(fi) {
				t.Fatalf("codex's folder isn't back: %v", err)
			}
			for f, body := range files {
				if got := read(t, filepath.Join(entry, f)); got != body {
					t.Errorf("%s came back as %q", f, got)
				}
			}
			if m, _ := filepath.Glob(filepath.Join(BackupDir(), "*", "skills", "notes")); len(m) != 0 {
				t.Errorf("its folder went to the backups: %v", m)
			}
			if len(res.Problems) != 0 {
				t.Errorf("problems: %+v", res.Problems)
			}
		})
	}
}
