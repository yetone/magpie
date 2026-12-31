package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// sungt (10-29): with nothing here to open Cindy's links, `magpie cindy
// add` said "✓ Cindy opened" while nothing opened. It says why, and hands
// nothing to the browser.
func TestImportAddSaysNothingOpensIt(t *testing.T) {
	groupsHome(t)
	var handed []string
	old := openInBrowser
	openInBrowser = func(u string) { handed = append(handed, u) }
	t.Cleanup(func() { openInBrowser = old })
	oldLink := appLink
	t.Cleanup(func() { appLink = oldLink })
	for _, id := range []string{"cindy", "aionui", "cherrystudio"} {
		appLink = func(string, func(string) error) error {
			return &agent.NoLinkHandlerError{App: id, Scheme: id}
		}
		var nh *agent.NoLinkHandlerError
		if err := run([]string{id, "add"}); !errors.As(err, &nh) {
			t.Errorf("%s add: %v", id, err)
		}
		appLink = func(link string, open func(string) error) error { return open(link) }
		if err := run([]string{id, "add"}); err != nil {
			t.Errorf("%s add with a handler: %v", id, err)
		}
	}
	if len(handed) != 3 {
		t.Fatalf("handed to the browser: %q", handed)
	}
}

// netube99 (X, 12-31): on a server, `magpie lody add` has Lody's own command
// add magpie. It says that, without the link, which nothing needs then; a
// lody that refuses says why, with the command to run oneself.
func TestLodyAddOnAServer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for lody")
	}
	groupsHome(t)
	home := os.Getenv("HOME")
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_DATA_DIRS", filepath.Join(home, "sys"))
	bin := t.TempDir()
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	oldOpen, oldLink := openInBrowser, appLink
	t.Cleanup(func() { openInBrowser, appLink = oldOpen, oldLink })
	openInBrowser = func(u string) { t.Errorf("handed %s to the browser", u) }
	appLink = func(string, func(string) error) error {
		return &agent.NoLinkHandlerError{App: "Lody", Scheme: "lody"}
	}
	lody := func(script string) (string, error) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, "lody"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return printed(t, func() error { return run([]string{"lody", "add"}) })
	}
	out, err := lody(`echo '{"ok":true,"providers":[]}'`)
	if err != nil || !strings.Contains(out, "Lody has magpie now") || strings.Contains(out, agent.LodyScheme) {
		t.Fatalf("added: %v\n%s", err, out)
	}
	out, err = lody(`echo '{"ok":false,"error":"Current machine is offline. Run lody start first."}'; exit 1`)
	var why *agent.LodyImportError
	if !errors.As(err, &why) || !strings.Contains(err.Error(), "Run lody start first") || !strings.Contains(err.Error(), "lody agent-config import-magpie --gateway http://") {
		t.Fatalf("refused: %v\n%s", err, out)
	}
}
