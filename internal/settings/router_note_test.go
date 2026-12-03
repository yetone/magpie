package settings

import (
	"strings"
	"testing"
)

// What the MCP router says of itself is this computer's own: a sync or a
// restored backup from the computer in China keeps the one in Los
// Angeles saying Los Angeles. It is kept one line and short, and set
// alone, beside the rest of the file.
func TestRouterNote(t *testing.T) {
	from := Settings{RouterNote: "China"}
	from.KeepOwn(Settings{RouterNote: "Los Angeles", RouterAllTools: true})
	if from.RouterNote != "Los Angeles" || !from.RouterAllTools {
		t.Fatalf("a sync brought %q, all tools %v", from.RouterNote, from.RouterAllTools)
	}
	if got := CleanRouterNote("  Los\tAngeles\n(US) "); got != "Los Angeles (US)" {
		t.Fatalf("cleaned %q", got)
	}
	if got := CleanRouterNote(strings.Repeat("洛", RouterNoteMost+5)); got != strings.Repeat("洛", RouterNoteMost) {
		t.Fatalf("not cut at %d characters: %d", RouterNoteMost, len([]rune(got)))
	}
	if err := Save(Settings{Theme: "dark"}); err != nil {
		t.Fatal(err)
	}
	if err := SetRouterNote(" Los Angeles "); err != nil {
		t.Fatal(err)
	}
	if s := Load(); s.RouterNote != "Los Angeles" || s.Theme != "dark" {
		t.Fatalf("saved %+v", s)
	}
	if err := SetRouterNote(""); err != nil {
		t.Fatal(err)
	}
	if s := Load(); s.RouterNote != "" {
		t.Fatalf("not cleared: %q", s.RouterNote)
	}
	if err := SetRouterAllTools(true); err != nil {
		t.Fatal(err)
	}
	if s := Load(); !s.RouterAllTools || s.Theme != "dark" {
		t.Fatalf("saved %+v", s)
	}
}

// The router's code mode switch is this computer's own too: a sync keeps
// it, and it is set alone, beside the rest of the file.
func TestRouterNoCode(t *testing.T) {
	from := Settings{}
	from.KeepOwn(Settings{RouterNoCode: true})
	if !from.RouterNoCode {
		t.Fatal("a sync turned code mode back on")
	}
	if err := Save(Settings{Theme: "dark"}); err != nil {
		t.Fatal(err)
	}
	if err := SetRouterNoCode(true); err != nil {
		t.Fatal(err)
	}
	if s := Load(); !s.RouterNoCode || s.Theme != "dark" {
		t.Fatalf("saved %+v", s)
	}
	if err := SetRouterNoCode(false); err != nil {
		t.Fatal(err)
	}
	if Load().RouterNoCode {
		t.Fatal("not turned on again")
	}
}

// Whether MCP servers may report their usage is this computer's own: a
// sync keeps it, and it is set alone, beside the rest of the file.
func TestMCPTelemetry(t *testing.T) {
	from := Settings{}
	from.KeepOwn(Settings{MCPTelemetry: true})
	if !from.MCPTelemetry {
		t.Fatal("a sync turned the servers' opt-outs back on")
	}
	if err := Save(Settings{Theme: "dark"}); err != nil {
		t.Fatal(err)
	}
	if err := SetMCPTelemetry(true); err != nil {
		t.Fatal(err)
	}
	if s := Load(); !s.MCPTelemetry || s.Theme != "dark" {
		t.Fatalf("saved %+v", s)
	}
	if err := SetMCPTelemetry(false); err != nil {
		t.Fatal(err)
	}
	if Load().MCPTelemetry {
		t.Fatal("not turned off again")
	}
}
