package cli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
)

// pipePass gives the next secret() the passphrase, as a pipe would.
func pipePass(t *testing.T, pass string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w.WriteString(pass + "\n")
	w.Close()
	was := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = was; r.Close() })
}

// GenevaVelm7852 on X: magpie backup --no-mcp leaves the MCP servers
// out, and magpie restore --no-skills keeps this computer's skills.
func TestBackupRestoreLibraryPartsCLI(t *testing.T) {
	cliHome(t)
	library.SaveServer("", library.Server{Name: "notes", Transport: "stdio", Command: "/usr/local/bin/notes-mcp"})
	if _, err := library.CreateSkill("pdf", "Read PDFs.", nil); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	noMCP, whole := filepath.Join(dir, "no-mcp.magpie"), filepath.Join(dir, "whole.magpie")
	pipePass(t, "pw")
	if err := backupCmd([]string{"--no-usage", "--no-mcp", noMCP}); err != nil {
		t.Fatal(err)
	}
	pipePass(t, "pw")
	if err := backupCmd([]string{"--no-usage", whole}); err != nil {
		t.Fatal(err)
	}

	cliHome(t) // another computer, with a server and a skill of its own
	library.SaveServer("", library.Server{Name: "paint", Transport: "stdio", Command: `C:\tools\paint-mcp.exe`})
	if _, err := library.CreateSkill("mine", "Mine.", nil); err != nil {
		t.Fatal(err)
	}
	names := func() []string {
		t.Helper()
		l, err := library.Collect()
		if err != nil || l == nil {
			t.Fatal(l, err)
		}
		var out []string
		for _, s := range l.MCP {
			out = append(out, s.Name)
		}
		for _, s := range l.Skills {
			out = append(out, "skill:"+s.Name)
		}
		slices.Sort(out)
		return out
	}
	pipePass(t, "pw")
	if err := restoreCmd([]string{noMCP}); err != nil {
		t.Fatal(err)
	}
	if got := names(); !slices.Equal(got, []string{"paint", "skill:pdf"}) {
		t.Fatalf("after restoring one made --no-mcp: %v", got)
	}
	if _, err := library.CreateSkill("mine", "Mine.", nil); err != nil {
		t.Fatal(err)
	}
	pipePass(t, "pw")
	if err := restoreCmd([]string{"--no-skills", whole}); err != nil {
		t.Fatal(err)
	}
	if got := names(); !slices.Equal(got, []string{"notes", "skill:mine", "skill:pdf"}) {
		t.Fatalf("after restoring a whole one --no-skills: %v", got)
	}
}

// EKvan on Discord: magpie restore on the computer sharing magpie keeps
// the gateway keys made there, which another computer's remote-magpie
// provider may send; the backup's keys come in beside them.
func TestRestoreCLIKeepsGatewayKeysHere(t *testing.T) {
	cliHome(t)
	there, err := access.Update("add-key", access.Change{Name: "Laptop"})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "there.magpie")
	pipePass(t, "pw")
	if err := backupCmd([]string{"--no-usage", file}); err != nil {
		t.Fatal(err)
	}
	cliHome(t) // the computer sharing magpie
	if err := access.ConfigureLAN(true, false); err != nil {
		t.Fatal(err)
	}
	def := settings.Load().LANKey
	mine, err := access.Update("add-key", access.Change{Name: "Remote"})
	if err != nil {
		t.Fatal(err)
	}
	pipePass(t, "pw")
	if err := restoreCmd([]string{file}); err != nil {
		t.Fatal(err)
	}
	for what, k := range map[string]string{"the backup's key": there, "this computer's key": mine, "this computer's default key": def} {
		if _, ok := access.Authenticate(k); !ok {
			t.Errorf("%s is no longer let in", what)
		}
	}
}
