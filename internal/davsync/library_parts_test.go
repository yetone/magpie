package davsync

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// GenevaVelm7852 on X: one library on Ubuntu and on Windows 11, each
// computer with MCP servers of its own. A computer that leaves the MCP
// servers out of sync keeps its own, never sends them up, and the server's
// go on as they were for the others; the rest of the library still syncs.
func TestSyncLeavesMCPOut(t *testing.T) {
	fake, cfg := scopeServer(t)

	a := newComputer(t)
	a.use(t)
	os.MkdirAll(filepath.Join(string(a), ".claude"), 0o755)
	saveServer(t, "notes", "/usr/local/bin/notes-mcp")
	saySharedText(t, "Be brief.")
	Configure(cfg)
	syncOK(t)

	b := newComputer(t)
	b.use(t)
	os.MkdirAll(filepath.Join(string(b), ".claude"), 0o755)
	saveServer(t, "paint", `C:\tools\paint-mcp.exe`)
	no := false
	off := cfg
	off.MCP = &no
	if err := Configure(off); err != nil {
		t.Fatal(err)
	}
	v := syncOK(t)
	if !v.Library || v.MCP || !v.Skills {
		t.Fatalf("status: %+v", v)
	}
	if got := serverNames(t); !slices.Equal(got, []string{"paint"}) {
		t.Fatalf("b's servers after joining: %v", got)
	}
	if got := sharedText(); got != "Be brief." {
		t.Fatalf("b's instructions: %q", got)
	}

	// b changes its library: what it changed goes up, its servers never,
	// and the preview names no server (nor the part left out)
	saySharedText(t, "Be brief, b.")
	saveServer(t, "paint", `C:\tools\paint2-mcp.exe`)
	plan, err := Preview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, pp := range plan.Parts {
		for _, it := range pp.Items {
			if it.Kind == "without" || it.Name == "paint" || it.Name == "notes" || it.Kind == "mcp" {
				t.Fatalf("the preview names %+v in %s", it, pp.Part)
			}
		}
	}
	syncOK(t)
	srv := serverBundle(t, fake)
	if got := bundleServers(srv.Library); !slices.Equal(got, []string{"notes=/usr/local/bin/notes-mcp"}) {
		t.Fatalf("server's servers after b's change: %v", got)
	}
	if srv.Library.Leaves(library.PartMCP) {
		t.Fatalf("the server's file says its servers are left out: %v", srv.Library.Without)
	}

	// a gets b's change, and keeps its own servers; a's change to them
	// goes up, and b keeps its own
	a.use(t)
	syncOK(t)
	if got := sharedText(); got != "Be brief, b." {
		t.Fatalf("a's instructions: %q", got)
	}
	if got := serverNames(t); !slices.Equal(got, []string{"notes"}) {
		t.Fatalf("a's servers: %v", got)
	}
	saveServer(t, "notes", "/usr/local/bin/notes2-mcp")
	syncOK(t)
	b.use(t)
	syncOK(t)
	if got := serverCommands(t); !slices.Equal(got, []string{`paint=C:\tools\paint2-mcp.exe`}) {
		t.Fatalf("b's servers after a's change: %v", got)
	}
	if got := bundleServers(serverBundle(t, fake).Library); !slices.Equal(got, []string{"notes=/usr/local/bin/notes2-mcp"}) {
		t.Fatalf("server's servers after b's sync: %v", got)
	}
}

// A file whose only writer left the servers out says so, and needs a
// magpie that knows it (envelope version 2); a computer that syncs them
// and joins puts its own in, rather than taking none, and the file reads
// as before again.
func TestSyncFirstWriterLeftMCPOut(t *testing.T) {
	fake, cfg := scopeServer(t)

	b := newComputer(t)
	b.use(t)
	os.MkdirAll(filepath.Join(string(b), ".claude"), 0o755)
	saveServer(t, "paint", `C:\tools\paint-mcp.exe`)
	saySharedText(t, "Be brief.")
	no := false
	off := cfg
	off.MCP = &no
	Configure(off)
	syncOK(t)
	if got := envelopeVersion(t, fake); got != 2 {
		t.Fatalf("the file's version with its servers left out: %d", got)
	}
	if srv := serverBundle(t, fake); !srv.Library.Leaves(library.PartMCP) || len(srv.Library.MCP) != 0 {
		t.Fatalf("server's library: without %v, %d servers", srv.Library.Without, len(srv.Library.MCP))
	}

	a := newComputer(t)
	a.use(t)
	os.MkdirAll(filepath.Join(string(a), ".claude"), 0o755)
	saveServer(t, "notes", "/usr/local/bin/notes-mcp")
	Configure(cfg)
	syncOK(t)
	if got := serverNames(t); !slices.Equal(got, []string{"notes"}) {
		t.Fatalf("a's servers after joining: %v", got)
	}
	if got := sharedText(); got != "Be brief." {
		t.Fatalf("a's instructions: %q", got)
	}
	srv := serverBundle(t, fake)
	if got := bundleServers(srv.Library); !slices.Equal(got, []string{"notes=/usr/local/bin/notes-mcp"}) || srv.Library.Leaves(library.PartMCP) {
		t.Fatalf("server's servers after a joined: %v, without %v", got, srv.Library.Without)
	}
	if got := envelopeVersion(t, fake); got != 1 {
		t.Fatalf("the file's version with every part in: %d", got)
	}

	b.use(t)
	syncOK(t)
	if got := serverNames(t); !slices.Equal(got, []string{"paint"}) {
		t.Fatalf("b's servers after a joined: %v", got)
	}
}

// Turning the skills off keeps them out both ways; turning them back on
// joins them by name: the server's come in, and this computer's go up.
func TestSyncSkillsOffAndBackOn(t *testing.T) {
	fake, cfg := scopeServer(t)

	a := newComputer(t)
	a.use(t)
	os.MkdirAll(filepath.Join(string(a), ".claude"), 0o755)
	if _, err := library.CreateSkill("from-a", "A's skill.", []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	Configure(cfg)
	syncOK(t)

	b := newComputer(t)
	b.use(t)
	os.MkdirAll(filepath.Join(string(b), ".claude"), 0o755)
	no := false
	off := cfg
	off.Skills = &no
	Configure(off)
	syncOK(t)
	if got := skillNames(t); len(got) != 0 {
		t.Fatalf("b took the server's skills with skills off: %v", got)
	}
	saySharedText(t, "B's words.")
	if _, err := library.CreateSkill("from-b", "B's skill.", []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	syncOK(t)
	if got := bundleSkills(serverBundle(t, fake).Library); !slices.Equal(got, []string{"from-a"}) {
		t.Fatalf("server's skills with b's off: %v", got)
	}

	// back on: b's library is the newer, and still neither side's skills
	// are lost to it; both computers end with both
	Configure(cfg)
	syncOK(t)
	if got := skillNames(t); !slices.Equal(got, []string{"from-a", "from-b"}) {
		t.Fatalf("b's skills after turning them back on: %v", got)
	}
	if got := sharedText(); got != "B's words." {
		t.Fatalf("b's instructions after turning skills back on: %q", got)
	}
	if got := bundleSkills(serverBundle(t, fake).Library); !slices.Equal(got, []string{"from-a", "from-b"}) {
		t.Fatalf("server's skills after b turned them back on: %v", got)
	}
	a.use(t)
	syncOK(t)
	if got := skillNames(t); !slices.Equal(got, []string{"from-a", "from-b"}) {
		t.Fatalf("a's skills after b turned them back on: %v", got)
	}
}

func saveServer(t *testing.T, name, cmd string) {
	t.Helper()
	old := ""
	if l, err := library.Collect(); err == nil && l != nil && slices.ContainsFunc(l.MCP, func(s *library.Server) bool { return s.Name == name }) {
		old = name
	}
	if _, err := library.SaveServer(old, library.Server{Name: name, Transport: "stdio", Command: cmd}); err != nil {
		t.Fatal(err)
	}
}

func serverNames(t *testing.T) []string {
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
		out = append(out, s.Name)
	}
	slices.Sort(out)
	return out
}

func serverCommands(t *testing.T) []string {
	t.Helper()
	l, err := library.Collect()
	if err != nil {
		t.Fatal(err)
	}
	return bundleServers(l)
}

func bundleServers(l *library.Bundle) []string {
	var out []string
	if l == nil {
		return nil
	}
	for _, s := range l.MCP {
		out = append(out, s.Name+"="+s.Command)
	}
	slices.Sort(out)
	return out
}

func skillNames(t *testing.T) []string {
	t.Helper()
	l, err := library.Collect()
	if err != nil {
		t.Fatal(err)
	}
	return bundleSkills(l)
}

func bundleSkills(l *library.Bundle) []string {
	var out []string
	if l == nil {
		return nil
	}
	for _, s := range l.Skills {
		out = append(out, s.Name)
	}
	slices.Sort(out)
	return out
}

func envelopeVersion(t *testing.T, fake *fakeDAV) int {
	t.Helper()
	var e struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(onServer(fake, serverFile), &e); err != nil {
		t.Fatal(err)
	}
	return e.Version
}
