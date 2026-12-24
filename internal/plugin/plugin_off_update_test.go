package plugin

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"
)

// Update all goes through the plugins that are on only (swang20201 on X,
// four plugins turned off, npm's Gemini MCP Bridge at 1.3.5 with 1.3.8
// out and a git one with new commits): an npm one and a git one turned
// off keep their versions while the ones on beside them are updated, and
// how far it has gone counts the ones on. An off one's own Update still
// updates it, and so does Update all once it is on again.
func TestUpdateLeavesPluginsTurnedOff(t *testing.T) {
	github, _ := gitSandbox(t)
	repo := newGitRepo(t, filepath.Join(github, "owner", "repo.git"))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	const gitSpec, offNPM = "github:owner/repo", "gemini-mcp-bridge"
	var mu sync.Mutex
	var seen []string
	old := newestOf
	t.Cleanup(func() { newestOf = old })
	newestOf = func(_ context.Context, name string) string {
		_, total := UpdateProgress()
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, fmt.Sprintf("%s of %d", name, total))
		return "1.3.8"
	}
	// one off before, between and after the ones on
	for _, spec := range []string{offNPM + "@1.3.5", "opencode-a-auth@1.3.5", gitSpec, "opencode-b-auth@1.3.5"} {
		if _, err := AddExact(ctx, spec); err != nil {
			t.Fatalf("add %s: %v", spec, err)
		}
	}
	for _, spec := range []string{offNPM, gitSpec} {
		if err := SetOff(spec, true); err != nil {
			t.Fatal(err)
		}
	}
	repo.release("2.0.0")
	versions := func() map[string]string {
		m := map[string]string{}
		for _, e := range Load().Plugins {
			m[e.Spec] = Installed(e.Spec)
			if e.Off {
				m[e.Spec] += " off"
			}
		}
		return m
	}

	seen = nil
	if err := Update(ctx); err != nil {
		t.Fatal(err)
	}
	slices.Sort(seen) // updated side by side
	if want := []string{"opencode-a-auth of 2", "opencode-b-auth of 2"}; !reflect.DeepEqual(seen, want) {
		t.Errorf("went through %q, want %q", seen, want)
	}
	want := map[string]string{
		offNPM + "@1.3.5":        "1.3.5 off",
		gitSpec:                  "1.0.0 off",
		"opencode-a-auth@latest": "1.3.8",
		"opencode-b-auth@latest": "1.3.8",
	}
	if got := versions(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after Update all: %v, want %v", got, want)
	}

	// asked for by name, one that is off is updated, and stays off
	if err := Upgrade(ctx, gitSpec); err != nil {
		t.Fatal(err)
	}
	if got := versions()[gitSpec]; got != "2.0.0 off" {
		t.Fatalf("after its own Update: %s, want 2.0.0 off", got)
	}
	// on again, Update all takes it
	if err := SetOff(offNPM, false); err != nil {
		t.Fatal(err)
	}
	if err := Update(ctx); err != nil {
		t.Fatal(err)
	}
	if got := versions()[offNPM+"@latest"]; got != "1.3.8" {
		t.Fatalf("switched on, after Update all: %v, want %s at 1.3.8", versions(), offNPM)
	}
}
