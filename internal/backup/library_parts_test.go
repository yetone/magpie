package backup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// GenevaVelm7852 on X: a backup can leave the library's skills or MCP
// servers out, and the computer restoring it keeps its own. One that
// leaves them out needs a magpie that knows it, so an older one says to
// update rather than reading it as every one removed.
func TestBackupLeavesLibraryParts(t *testing.T) {
	home(t)
	os.MkdirAll(filepath.Join(os.Getenv("HOME"), ".claude"), 0o755)
	partsServer(t, "notes", "/usr/local/bin/notes-mcp")
	if _, err := library.CreateSkill("pdf", "Read PDFs.", []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	b, err := Collect(false, "test")
	if err != nil {
		t.Fatal(err)
	}
	full, err := Seal(b, "pw")
	if err != nil {
		t.Fatal(err)
	}
	if v := sealedVersion(t, full); v != 1 {
		t.Fatalf("a whole backup's version: %d", v)
	}
	b.Library = b.Library.Leaving(LibraryOff(new(true), new(false))...)
	part, err := Seal(b, "pw")
	if err != nil {
		t.Fatal(err)
	}
	if v := sealedVersion(t, part); v != 2 {
		t.Fatalf("the version of one without its servers: %d", v)
	}
	// an envelope newer than this magpie writes is still refused
	var e map[string]any
	json.Unmarshal(part, &e)
	e["version"] = maxSealVersion + 1
	newer, _ := json.Marshal(e)
	if _, err := Open(newer, "pw"); err == nil || !strings.Contains(err.Error(), "newer magpie") {
		t.Fatalf("version %d: %v", maxSealVersion+1, err)
	}

	// another computer, with servers and a skill of its own
	home(t)
	os.MkdirAll(filepath.Join(os.Getenv("HOME"), ".claude"), 0o755)
	partsServer(t, "paint", `C:\tools\paint-mcp.exe`)
	if _, err := library.CreateSkill("mine", "Mine.", []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	got, err := Open(part, "pw")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(got, All); err != nil {
		t.Fatal(err)
	}
	l, err := library.Collect()
	if err != nil {
		t.Fatal(err)
	}
	if s := partsNames(l); !slices.Equal(s, []string{"paint", "skill:pdf"}) {
		t.Fatalf("after a restore without servers: %v", s)
	}

	// the whole one, restored leaving the skills out (Restore's caller,
	// as Import and magpie restore --no-skills do it)
	got, err = Open(full, "pw")
	if err != nil {
		t.Fatal(err)
	}
	got.Library = got.Library.Leaving(LibraryOff(new(false), nil)...)
	if _, err := Restore(got, All); err != nil {
		t.Fatal(err)
	}
	l, _ = library.Collect()
	if s := partsNames(l); !slices.Equal(s, []string{"notes", "skill:pdf"}) {
		t.Fatalf("after a whole one restored without skills: %v", s)
	}
}

// The scheduled backups leave out what Settings says (AutoConfig.NoSkills,
// NoMCP), and a restore of one keeps this computer's; the backup made
// first to undo the restore holds the whole library, so the undo puts
// all of it back.
func TestAutoBackupLeavesLibraryParts(t *testing.T) {
	autoHome(t)
	os.MkdirAll(filepath.Join(os.Getenv("HOME"), ".claude"), 0o755)
	partsServer(t, "notes", "/usr/local/bin/notes-mcp")
	if err := SaveAuto(AutoConfig{NoMCP: true}); err != nil {
		t.Fatal(err)
	}
	if v := AutoStatus(); !v.Skills || v.MCP {
		t.Fatalf("view: skills %v, mcp %v", v.Skills, v.MCP)
	}
	a, err := AutoTick(t0, "test")
	if err != nil || a == nil {
		t.Fatal(a, err)
	}
	_, f, err := readAuto(filepath.Join(AutoStatus().Dir, a.Name))
	if err != nil {
		t.Fatal(err)
	}
	if f.Version != 2 {
		t.Fatalf("the file's version: %d", f.Version)
	}
	var in Bundle
	if err := json.Unmarshal(f.Bundle, &in); err != nil {
		t.Fatal(err)
	}
	if in.Library == nil || len(in.Library.MCP) != 0 || !in.Library.Leaves(library.PartMCP) {
		t.Fatalf("the backup's library: %+v", in.Library)
	}

	partsServer(t, "notes", "/opt/notes-mcp")
	_, before, err := AutoRestore(a.Name, "test")
	if err != nil {
		t.Fatal(err)
	}
	if got := partsCommands(t); !slices.Equal(got, []string{"notes=/opt/notes-mcp"}) {
		t.Fatalf("servers after the restore: %v", got)
	}
	_, bf, err := readAuto(filepath.Join(AutoStatus().Dir, before.Name))
	if err != nil {
		t.Fatal(err)
	}
	var was Bundle
	json.Unmarshal(bf.Bundle, &was)
	if bf.Version != 1 || was.Library == nil || len(was.Library.MCP) != 1 {
		t.Fatalf("the backup before the restore: version %d, %+v", bf.Version, was.Library)
	}
}

func partsServer(t *testing.T, name, cmd string) {
	t.Helper()
	old := ""
	if l, err := library.Collect(); err == nil && l != nil && slices.ContainsFunc(l.MCP, func(s *library.Server) bool { return s.Name == name }) {
		old = name
	}
	if _, err := library.SaveServer(old, library.Server{Name: name, Transport: "stdio", Command: cmd}); err != nil {
		t.Fatal(err)
	}
}

func partsNames(l *library.Bundle) []string {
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

func partsCommands(t *testing.T) []string {
	t.Helper()
	l, err := library.Collect()
	if err != nil {
		t.Fatal(err)
	}
	if l == nil {
		return nil
	}
	var out []string
	for _, s := range l.MCP {
		out = append(out, s.Name+"="+s.Command)
	}
	return out
}

func sealedVersion(t *testing.T, data []byte) int {
	t.Helper()
	var e struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &e); err != nil {
		t.Fatal(err)
	}
	return e.Version
}
