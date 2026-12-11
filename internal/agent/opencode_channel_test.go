package agent

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
)

// A build off one of OpenCode 2's channels is OpenCode 2, newer than every
// release; OpenCode 1's channel builds, numbered by the minute, are not.
// The versions are npm's own on 2026-12-11: @opencode/cli's dev, beta and
// placeholder, and opencode-ai's dev, snapshot and first builds.
func TestOpenCodeChannelBuilds(t *testing.T) {
	for v, two := range map[string]bool{
		"0.0.0-dev-1431":                    true,
		"v0.0.0-dev-1431":                   true,
		"0.0.0-dev-1431\n":                  true,
		"0.0.0-beta-19507":                  true,
		"0.0.0-dev-19274":                   true,
		"0.0.0-dev-202611170722":            false,
		"0.0.0-beta-202608110357":           false,
		"0.0.0-snapshot-proxy-202512080622": false,
		"0.0.0-1748650942428":               false,
		"0.0.0-202509270808":                false,
		"0.0.0-reserved":                    false,
		"0.0.0":                             false,
		"0.0.0-dev":                         false,
		"1.19.6":                            false,
		"2.5.1":                             false,
	} {
		if got := OpenCodeChannelBuild(v); got != two {
			t.Errorf("OpenCodeChannelBuild(%q) = %v, want %v", v, got, two)
		}
		openCodeAt(t, v)
		if got := openCodeTwo(here(t.TempDir())); got != (two || v == "2.5.1") {
			t.Errorf("openCodeTwo at %q = %v", v, got)
		}
		if two && !openCodeDiscovers(v) {
			t.Errorf("OpenCode %q doesn't load magpie's plugin", v)
		}
		if got, want := cliSpecs["opencode"].line(v), map[bool]string{true: "@opencode/cli", false: "opencode-ai"}[two || v == "2.5.1"]; got != want {
			t.Errorf("an OpenCode %q from its installer is updated from %s, want %s", v, got, want)
		}
	}
	// what an npm install of @opencode/cli@dev says, read whole
	if got := parseVersion("opencode v0.0.0-dev-1431"); got != "0.0.0-dev-1431" {
		t.Errorf("parseVersion = %q", got)
	}
}

// L on Discord, OpenCode (Rune): Responses picked for OpenCode took
// effect, and magpie's next sync wrote the whole provider back on Chat
// Completions. Rune bundles @opencode/cli's dev build, whose
// opencode-cli.version says 0.0.0-dev-<n>, read as 0.0.0, an OpenCode 1:
// no protocol was offered, and the file was written in OpenCode 1's words
// on Chat. It is OpenCode 2: the protocol row is offered, and a pick of
// Responses is what the file has under providers, sync after sync.
func TestOpenCodeRuneDevBuildIsOpenCode2(t *testing.T) {
	home, _ := codexHome(t, "", "")
	protoCatalog(t)
	// a Mac with Rune and no opencode on PATH
	judgeFor(t, "darwin")
	t.Setenv("PATH", t.TempDir())
	apps := t.TempDir()
	wasFolders, wasSpot, wasOS, wasReg := appFolders, spotlightApps, linuxAppOS, windowsRegisteredApp
	appFolders = func() []string { return []string{apps} }
	spotlightApps = func(string) []string { return nil }
	linuxAppOS = "darwin"
	windowsRegisteredApp = func(string) (string, string) { return "", "" }
	t.Cleanup(func() {
		appFolders, spotlightApps, linuxAppOS, windowsRegisteredApp = wasFolders, wasSpot, wasOS, wasReg
	})
	wasVersion := openCodeVersion
	openCodeVersion = openCodeVersionHere
	t.Cleanup(func() { openCodeVersion = wasVersion })
	installApp(t, apps, "OpenCode (Rune).app", runeAppPlist)
	writeT(t, filepath.Join(apps, "OpenCode (Rune).app", "Contents", "Resources", "opencode-cli.version"), "0.0.0-dev-1431\n")

	if v := openCodeVersion(); v != "0.0.0-dev-1431" || !openCodeTwo(here(home)) {
		t.Errorf("Rune's CLI %q read as OpenCode 2: %v", v, openCodeTwo(here(home)))
	}
	oc := opencode(home, filepath.Join(home, ".config"))
	if opts := oc.Field("protocol").Options(nil); len(opts) != 4 {
		t.Errorf("Rune's OpenCode is offered protocols %+v", opts)
	}
	if err := oc.Apply("model", "magpie/pr/gpt-6.1"); err != nil {
		t.Fatal(err)
	}
	if err := oc.Apply("protocol", openCodeResponses); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := oc.Sync(); err != nil {
			t.Fatal(err)
		}
		if pkg, _ := openCodeVariantsIn(t, oc.Path); pkg != "aisdk:@ai-sdk/openai" {
			t.Fatalf("Responses picked, the file's provider is %s", pkg)
		}
		if old, ok := edit.GetJSON(oc.Path, "provider."+magpieID); ok {
			t.Fatalf("OpenCode 1's words beside OpenCode 2's: %s", old)
		}
	}
}
