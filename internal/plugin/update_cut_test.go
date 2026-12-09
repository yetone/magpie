package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// cutSandbox is depsSandbox with opencode-x-auth 1.0.0 installed and
// switched to update by itself, npm's newest 1.0.1, and Bun's manifest
// download of it cut the first cuts times (Bun 1.4.2's words).
func cutSandbox(t *testing.T, cuts string) {
	t.Helper()
	const p = "opencode-x-auth"
	depsSandbox(t, map[string]string{p: p + "@1.0.0"}, `{"plugins":[{"spec":"`+p+`@latest","autoUpdate":"on"}]}`)
	cut := filepath.Join(t.TempDir(), "cut")
	if err := os.WriteFile(cut, []byte(cuts), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAGPIE_FAKE_BUN_CUT", cut)
	was, wasAgain := latestOf, installAgainAfter
	t.Cleanup(func() { latestOf, installAgainAfter = was, wasAgain })
	latestOf = func(context.Context, []string) map[string]NPM { return versionsOnly(map[string]string{p: "1.0.1"}) }
	installAgainAfter = []time.Duration{time.Millisecond, time.Millisecond}
}

// addsOf is how many times the fake bun was asked to add spec.
func addsOf(t *testing.T, spec string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "bun.log"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if l == "add --ignore-scripts "+spec {
			n++
		}
	}
	return n
}

// AlanOpsLab's case (plugins#2263): the hourly update's manifest
// download is cut once. It is tried again in the same look and the
// plugin is updated, not left saying 1.0.1 "isn't installed" for another
// hour.
func TestUpdateTriesACutDownloadAgain(t *testing.T) {
	cutSandbox(t, "1")
	u, err := CheckUpdates(ctxMinute(t))
	if err != nil {
		t.Fatalf("a download cut once failed the update: %v", err)
	}
	if v := Installed("opencode-x-auth"); v != "1.0.1" {
		t.Fatalf("installed %q, want 1.0.1", v)
	}
	if n := addsOf(t, "opencode-x-auth@1.0.1"); n != 2 {
		t.Fatalf("bun add ran %d times, want 2 (cut, then again)", n)
	}
	if !slices.ContainsFunc(u.Updated, func(x Updated) bool { return x.Package == "opencode-x-auth" && x.To == "1.0.1" }) {
		t.Fatalf("Updated %+v", u.Updated)
	}
	if len(u.Waiting) != 0 {
		t.Fatalf("still waiting: %+v", u.Waiting)
	}
}

// Cut at every try: tried len(installAgainAfter) times more, then the
// version before stays, in package.json and node_modules, and the update
// waits with Bun's own words.
func TestUpdateCutEveryTryKeepsTheVersionBefore(t *testing.T) {
	cutSandbox(t, "9")
	u, err := CheckUpdates(ctxMinute(t))
	if err == nil || !strings.Contains(err.Error(), "ConnectionClosed downloading package manifest opencode-x-auth") {
		t.Fatalf("err = %v, want Bun's ConnectionClosed", err)
	}
	if n, want := addsOf(t, "opencode-x-auth@1.0.1"), 1+len(installAgainAfter); n != want {
		t.Fatalf("bun add ran %d times, want %d", n, want)
	}
	if v := Installed("opencode-x-auth"); v != "1.0.0" {
		t.Fatalf("installed %q, want 1.0.0 kept", v)
	}
	if d := depsOf(t); d["opencode-x-auth"] != "opencode-x-auth@1.0.0" {
		t.Fatalf("package.json has %v, want 1.0.0 kept", d)
	}
	if !slices.ContainsFunc(u.Waiting, func(w Waiting) bool { return w.Package == "opencode-x-auth" && w.Latest == "1.0.1" }) {
		t.Fatalf("Waiting %+v", u.Waiting)
	}
}

// A context that ends while install waits to try again gives the cut's
// failure back at once.
func TestCutDownloadWaitEndsWithItsContext(t *testing.T) {
	cutSandbox(t, "9")
	installAgainAfter = []time.Duration{time.Hour}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	err := installAt(ctx, "opencode-x-auth", "1.0.1")
	if err == nil || !downloadCut(err) {
		t.Fatalf("err = %v, want the cut", err)
	}
	if took := time.Since(start); took > 30*time.Second {
		t.Fatalf("waited %s past its context", took)
	}
	if n := addsOf(t, "opencode-x-auth@1.0.1"); n != 1 {
		t.Fatalf("bun add ran %d times, want 1", n)
	}
}

// What is tried again: a download Bun lost on the way, for a manifest or
// a tarball, read from every bun run an error wraps. A registry's answer
// isn't.
func TestDownloadCut(t *testing.T) {
	run := func(out string) error { return &bunRunError{errors.New("bun add x: exit status 1"), out} }
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		// the reporter's line (Bun 1.4.2 says the same against a
		// registry that closes the connection)
		{"manifest", run("Resolving dependencies\nerror: ConnectionClosed downloading package manifest @magpie-community/opencode-agy-cli-auth\n"), true},
		{"tarball", run("error: Timeout downloading tarball opencode-x-auth\n"), true},
		{"coloured", run("\x1b[31merror\x1b[0m: ConnectionRefused downloading package manifest x\n"), true},
		{"npm's, then the dist branch's", errors.Join(run("error: GET https://registry.npmjs.org/x - 404\n"), run("error: ECONNRESET downloading tarball x\n")), true},
		{"wrapped", fmt.Errorf("x 1.0.1 isn't installed: %w", run("error: ConnectionClosed downloading package manifest x\n")), true},
		{"404", run("error: GET https://registry.npmjs.org/x - 404\n"), false},
		{"no version", run(`error: No version matching "2.1.4" found for specifier "x" (but package exists)` + "\n"), false},
		{"nil", nil, false},
	} {
		if got := downloadCut(tc.err); got != tc.want {
			t.Errorf("%s: downloadCut = %v, want %v", tc.name, got, tc.want)
		}
	}
}
