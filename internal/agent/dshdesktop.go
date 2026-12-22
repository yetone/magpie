package agent

// DSH Desktop (github.com/dataelement/dsh-desktop, appId io.dsh.desktop) is
// a cross-platform Electron shell around DeepSeek Harness. Unlike the
// official DeepSeek Harness Desktop and anywhere-labs/dsh-desktop, which read
// ~/.dsh, DataElement's build sets DSH_HOME to <userData>/harness
// (<userConfigDir>/dsh-desktop/harness; src/main/shell/product-identity.ts
// and harnessHome in src/main/shell/app.ts) and boots the desktop profile
// (resolveDesktopPaths in src/main/shell/paths.ts). Its bundled DSH
// (0.3.0-rc.2 in 0.12.1) reads llm-pi-ai routes, agent-default-model, .env
// and .credentials.yaml in that folder, so magpie wires it through dshOn as
// its own agent row.

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/gateway"
)

const dshDesktopID = "dsh-desktop"

// dshDesktopProfile is the profile DataElement's DSH Desktop boots under its
// harness home (resolveDesktopPaths in src/main/shell/paths.ts).
const dshDesktopProfile = "desktop"

// dshDesktopMarker is an extraResource shipped only by DataElement's DSH
// Desktop build (package.json build.extraResources), distinguishing its
// Windows and Linux install folders from anywhere-labs/dsh-desktop, which
// uses the same product name and executable path.
var dshDesktopMarker = filepath.Join("resources", "dsh-desktop.patch.yml")

var dshDesktopHarness = dshPathUnder(filepath.Join("dsh-desktop", "harness"))

// dshDesktopHome is DataElement DSH Desktop's DSH_HOME:
// <userConfigDir>/dsh-desktop/harness (~/Library/Application Support/
// dsh-desktop/harness on macOS, %APPDATA%\dsh-desktop\harness on Windows,
// $XDG_CONFIG_HOME/dsh-desktop/harness or ~/.config/dsh-desktop/harness on
// Linux).
func dshDesktopHome() (string, bool) {
	cfg, err := os.UserConfigDir()
	if err != nil || cfg == "" {
		return "", false
	}
	return dshDesktopHarness(cfg), true
}

// dshDesktopDataDir is dshDesktopHome, "" when unknown, with the folder
// noted as DSH Desktop's (dshApps): routes written there use DSH Desktop's
// model list and agent-named gateway key (magpie-dsh-desktop).
func dshDesktopDataDir() string {
	dir, ok := dshDesktopHome()
	if !ok {
		return ""
	}
	if _, seen := dshApps.Load(dir); !seen {
		dshApps.Store(filepath.Clean(dir), dshDesktopID)
	}
	return dir
}

func dshDesktop(home string) *Agent {
	dir := dshDesktopDataDir()
	app := func() bool { return (&Agent{ID: dshDesktopID}).HasApp() }
	if dir == "" {
		return &Agent{ID: dshDesktopID, Name: "DSH Desktop", Icon: "deepseek-color", detect: app}
	}
	fresh := func() string { return dshDesktopFile(dir) }
	a := dshOn(here(home), dir, dshDesktopID, fresh, func() string { return dshDesktopProfile })
	a.ID, a.Name, a.Icon = dshDesktopID, "DSH Desktop", "deepseek-color"
	a.Aliases = []string{"dshdesktop"}
	// no Bin: its Linux executable (dsh-desktop) is the Electron app itself
	// installed and not opened yet, it has no harness folder
	a.sign = app
	a.Notice = func() string {
		var notes []string
		if app() && dshUnbooted(dshDesktopFile(dir)) {
			notes = append(notes, noticeDshDesktopUnopened.String())
		} else if len(dshProfiles(dir)) > 0 {
			notes = append(notes, noticeDshDesktopSessions.String())
		}
		if dshSearchesHere(dir) && !gateway.CanSearch() {
			notes = append(notes, noticeDshDesktopSearch.String())
		}
		return strings.Join(notes, " ")
	}
	// what magpie made for an app never opened goes
	a.Restore = func() error { return dshTidyMade(dir, dshDesktopFile(dir)) }
	return a
}

var (
	noticeDshDesktopUnopened = newNotice("DSH Desktop hasn't been opened yet: it starts on this the first time it opens.")
	noticeDshDesktopSessions = newNotice("New DSH Desktop sessions start on this. A session made before keeps its model, open now or reopened later, until you pick another in it with /model or the model button by its message box.")
	noticeDshDesktopSearch   = newNotice("DSH Desktop's web search goes through magpie, which has nothing to search with yet: set up a provider that searches by itself (DeepSeek, Claude, Codex, …) or a search API under Settings › Models › Web search.")
)
