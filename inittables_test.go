package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// Every magpie launch runs every package's init: each MCP server an
// agent starts, and `magpie statusline` on each Claude Code message.
// Tables only one path reads are made when it first does: the agents'
// websites and descriptions, the gateway's Antigravity patterns, redact's
// Chinese name sets and the CLI's flags. Made in init they were ~216 KB
// and ~1,600 allocations a launch, kept by an idle MCP server for good
// (it allocates too little to ever collect them).
func TestInitLeavesLazyTables(t *testing.T) {
	if raceOn {
		t.Skip("-race: allocations are not what a build allocates")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "GODEBUG=inittrace=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// what each package's init allocated before, and with the tables
	// left to first use
	budget := map[string]int{
		"agent":   80_000,  // 107,376 with its abouts, 46,656 without
		"gateway": 200_000, // 245,096 with the Antigravity patterns, 157,696 without
		"redact":  120_000, // 151,088 with the name sets, 98,736 without
		"cli":     10_000,  // 18,552 with the flags, 2,424 without
	}
	seen := map[string]bool{}
	for l := range strings.Lines(string(out)) {
		// init github.com/yetone/magpie/internal/redact @3.1 ms, 0.29 ms clock, 98736 bytes, 585 allocs
		f := strings.Fields(l)
		if len(f) < 9 || f[0] != "init" {
			continue
		}
		pkg, ok := strings.CutPrefix(f[1], "github.com/yetone/magpie/internal/")
		max, want := budget[pkg]
		if !ok || !want {
			continue
		}
		n, err := strconv.Atoi(f[7])
		if err != nil || f[8] != "bytes," {
			t.Fatalf("can't read %q", l)
		}
		seen[pkg] = true
		t.Logf("internal/%s: %d bytes", pkg, n)
		if n > max {
			t.Errorf("internal/%s's init allocated %d bytes, want at most %d: a table only one path reads is made at start again", pkg, n, max)
		}
	}
	for pkg := range budget {
		if !seen[pkg] {
			t.Errorf("no init line for internal/%s in:\n%s", pkg, out)
		}
	}
}
