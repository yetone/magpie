package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settingsapi"
)

// The window and the CLI do the same things (#4745). These tests hold the
// two together: every setting the Settings page saves is one `magpie
// settings` sets, and every /api route the window's pages call has a
// command, or is named below as not having one yet, with why. A route or a
// setting added on one side only fails here.

// guiSettingsKeys are the keys the window's pages send POST /api/settings:
// prefsKeep's (what every save sends) and each savePrefs({ ...keep, k: … })
// call's own, in app.js and the built-in plugins' pages.
func guiSettingsKeys(t *testing.T) []string {
	t.Helper()
	assets := filepath.Join("..", "gui", "assets")
	key := regexp.MustCompile(`[{,]\s*([A-Za-z_]\w*)\s*[:,}]`)
	// a proxy row (app.js's proxyRow) saves its own key, as
	// savePrefs({ ...keep, [o.key]: … }): the keys pluginproxy.js draws its
	// rows for, each ["key", itsState, …] (#10120: syncProxy is sent by its
	// row alone, out of prefsKeep)
	rowKey := regexp.MustCompile(`\[\s*"([A-Za-z_]\w*)",\s*\w+State\b`)
	var keys, rows []string
	rowsSave := false
	add := func(src string) {
		for _, m := range key.FindAllStringSubmatch(src, -1) {
			keys = append(keys, m[1])
		}
	}
	err := filepath.WalkDir(assets, func(p string, d os.DirEntry, err error) error {
		if skip, err := notPageScript(p, d, err); skip {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		src := string(b)
		rowsSave = rowsSave || strings.Contains(src, "savePrefs({ ...keep, [o.key]:")
		if strings.Contains(src, "proxyRow(") {
			for _, m := range rowKey.FindAllStringSubmatch(src, -1) {
				rows = append(rows, m[1])
			}
		}
		if i := strings.Index(src, "function prefsKeep(s) {"); i >= 0 {
			body := src[i:]
			body = body[strings.Index(body, "return {")+len("return"):]
			add(body[:balanced(body)])
		}
		for rest := src; ; {
			i := strings.Index(rest, "savePrefs({")
			if i < 0 {
				break
			}
			rest = rest[i+len("savePrefs("):]
			add(rest[:balanced(rest)])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !rowsSave {
		t.Fatalf("proxyRow no longer saves its row's key as savePrefs({ ...keep, [o.key]: … }): read its rows' keys where it saves them (%v)", rows)
	}
	keys = append(keys, rows...)
	slices.Sort(keys)
	keys = slices.Compact(keys)
	if len(keys) < 60 {
		t.Fatalf("read %d keys from the pages' saves: %v", len(keys), keys)
	}
	return keys
}

// balanced is how far the {…} that src starts with goes.
func balanced(src string) int {
	depth := 0
	for i, c := range src {
		switch c {
		case '{', '(', '[':
			depth++
		case '}', ')', ']':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(src)
}

// Every key the pages send POST /api/settings is one `magpie settings`
// sets, and every one it sets is one the pages send.
func TestSettingsCLISetsWhatTheWindowSaves(t *testing.T) {
	gui := guiSettingsKeys(t)
	// spread into a save's body, not keys of it
	notKeys := []string{"keep", "change"}
	for _, k := range gui {
		if !slices.Contains(notKeys, k) && !settingsapi.Known(k) {
			t.Errorf("the window saves %q, which `magpie settings` can't set: add it to settingsapi.Keys", k)
		}
	}
	pages := pagesSource(t)
	for k, own := range ownRoute {
		if !settingsapi.Known(k) {
			t.Errorf("ownRoute names %q, which `magpie settings` can't set: take it out", k)
		}
		saved := false
		for rest := pages; ; {
			i := strings.Index(rest, own.call)
			if i < 0 {
				break
			}
			rest = rest[i+len(own.call):]
			j := strings.Index(rest, "{")
			if j < 0 {
				break
			}
			body := rest[j:]
			if regexp.MustCompile(`[{,]\s*` + own.field + `\s*:`).MatchString(body[:balanced(body)]) {
				saved = true
				break
			}
		}
		if !saved {
			t.Errorf("no page sends %q as %s to %s any more: send it in a save of POST /api/settings, or name the call that saves it", k, own.field, own.call)
		}
	}
	for _, k := range settingsapi.Keys {
		if _, own := ownRoute[k]; !own && !slices.Contains(gui, k) {
			t.Errorf("`magpie settings` sets %q, which no page sends", k)
		}
	}
}

// ownRoute are the settings `magpie settings` sets that a page saves
// through a route of its own instead of POST /api/settings, with the call
// that does it: the Routing groups page's defaults for every group
// (settings.SetGroupDefaults), which `magpie settings set` sets too. field
// is the key the call's body sends it as.
var ownRoute = map[string]struct{ call, field string }{
	"groupSink":       {`api("groups/defaults"`, "sink"},
	"groupFirstToken": {`api("groups/defaults"`, "firstToken"},
	"groupPatience":   {`api("groups/defaults"`, "patience"},
}

// notPageScript is whether p, met in a walk of the window's assets, isn't
// one of the pages' own scripts, and the walk's answer when it isn't: a
// library shipped as published (assets/vendor/, Mermaid and Temml) is a
// folder left out whole. It is matched by the folder's name, not a
// substring of the path, so a script of magpie's own named like one
// (vendorrows.js) is still read.
func notPageScript(p string, d os.DirEntry, err error) (bool, error) {
	if err != nil {
		return true, err
	}
	if d.IsDir() && d.Name() == "vendor" {
		return true, filepath.SkipDir
	}
	return d.IsDir() || !strings.HasSuffix(p, ".js"), nil
}

// The walks read magpie's own scripts, vendorrows.js among them, and no
// vendored library.
func TestPagesSourceIsMagpiesOwn(t *testing.T) {
	pages := pagesSource(t)
	if !strings.Contains(pages, "window.vendorRows = function rows(") {
		t.Error("vendorrows.js, a page script of magpie's own, isn't read")
	}
	if strings.Contains(pages, "var temml=function(){") {
		t.Error("vendor/temml/temml.min.js, a library shipped as published, is read as a page")
	}
}

// pagesSource is every page script the window serves, the built-in
// plugins' among them, as one text.
func pagesSource(t *testing.T) string {
	t.Helper()
	var all strings.Builder
	err := filepath.WalkDir(filepath.Join("..", "gui", "assets"), func(p string, d os.DirEntry, err error) error {
		if skip, err := notPageScript(p, d, err); skip {
			return err
		}
		b, err := os.ReadFile(p)
		all.Write(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return all.String()
}

// What a route without a command is waiting for. Later stages of #4745
// take routes out of notYet into cliForRoute.
const (
	// W: the window's own, with nothing to do in a terminal: its size,
	// icons and fonts, opening a folder, what's new, arranging a list by
	// dragging, the pages' own data
	W = "the window's own"
	// S2: a setting with a route of its own (its own checks and
	// side effects), stage 2
	S2 = "stage 2: a setting saved by its own route"
	// P: providers, accounts, sign-ins and plugins past what the
	// provider, accounts and plugin commands do, stage 2
	P = "stage 2: providers, accounts and sign-ins"
	// L: the library past `magpie library`, stage 3
	L = "stage 3: the library"
	// U: usage, sessions, masking records and traces past `magpie
	// usage`, `quota` and `sessions`, stage 3
	U = "stage 3: usage, sessions and traces"
	// A: connecting agents and the rest, stage 3
	A = "stage 3: agents and the rest"
)

// cliForRoute is the command that does what a route does, as `magpie …`.
var cliForRoute = map[string]string{
	"GET /api/claude/screens":              "magpie claude-code screen",
	"GET /api/agent-models/{id}":           "magpie models",
	"POST /api/agents/uninstall/{id}":      "magpie agents uninstall",
	"GET /api/settings":                    "magpie settings list",
	"GET /api/ram":                         "magpie heap",
	"POST /api/settings":                   "magpie settings set",
	"POST /api/settings/account-discovery": "magpie accounts discovery",
	"POST /api/settings/search-api":        "magpie search",
	"POST /api/settings/search-key":        "magpie search",
	"POST /api/settings/search-count":      "magpie search count",
	"POST /api/settings/update-mirror":     "magpie update mirror",
	"POST /api/settings/unmasked-projects": "magpie settings unmasked-projects",
	"POST /api/sync":                       "magpie sync",
	"GET /api/artifacts":                   "magpie artifacts",
	"POST /api/artifacts/meta":             "magpie artifacts rename",
	"POST /api/artifacts/duplicate":        "magpie artifacts duplicate",
	"POST /api/artifacts/clear":            "magpie artifacts clear",
	"POST /api/artifacts/delete":           "magpie artifacts delete",
	"POST /api/artifacts/share":            "magpie artifacts share",
	"POST /api/artifacts/unshare":          "magpie artifacts unshare",
	"POST /api/artifacts/lan":              "magpie artifacts share",
	"POST /api/artifacts/owner-link":       "magpie artifacts open-shared",
	"POST /api/artifacts/new":              "magpie artifacts new",
	"POST /api/artifacts/import":           "magpie artifacts import",
	"POST /api/artifacts/share-site":       "magpie artifacts share-site",
	"POST /api/artifacts/share-access":     "magpie artifacts share-access",
	"GET /api/davsync":                     "magpie webdav",
	"POST /api/backup/export":              "magpie backup",
	"POST /api/backup/import":              "magpie restore",
	"POST /api/backup/look":                "magpie restore",
	"GET /api/datafolder":                  "magpie data",
	"POST /api/datafolder/{action}":        "magpie data move",
	"POST /api/davsync/{action}":           "magpie webdav",
	"GET /api/caller-keys":                 "magpie gateway-key list",
	"POST /api/caller-keys/{action}":       "magpie gateway-key",
	"GET /api/caller-keys/account-windows": "magpie quota", // the windows `gateway-key limit <id> account` takes
	"GET /api/account-groups":              "magpie gateway-key groups",
	"POST /api/account-groups/{action}":    "magpie gateway-key groups",
	"GET /api/groups":                      "magpie groups",
	"POST /api/groups/{action}":            "magpie group",
	"GET /api/import/{id}":                 "magpie import",
	"GET /api/settings/https":              "magpie https",
	"POST /api/settings/https":             "magpie https on",
	"POST /api/settings/lan":               "magpie lan on",
	"POST /api/settings/tunnels":           "magpie lan tunnels on",
	"POST /api/settings/localkey":          "magpie lan localkey on",
	"POST /api/settings/https/ca":          "magpie https ca",
	"POST /api/settings/https/import":      "magpie https import",
	"POST /api/settings/https/remove":      "magpie https remove",
	"POST /api/settings/https/trust":       "magpie https trust",
	"POST /api/settings/mtls":              "magpie mtls on",
	"POST /api/settings/mtls/issue":        "magpie mtls issue",
	"POST /api/settings/mtls/revoke":       "magpie mtls revoke",
	"GET /api/library":                     "magpie library",
	"GET /api/library/native":              "magpie library native",
	"GET /api/library/check/skills":        "magpie library check",
	"GET /api/library/check/servers":       "magpie library check",
	"GET /api/library/check/plugins":       "magpie library check",
	"GET /api/library/check/subagents":     "magpie library check",
	"GET /api/library/check/commands":      "magpie library check",
	"GET /api/library/check/found-skills":  "magpie library check",
	"GET /api/library/check/found-servers": "magpie library check",
	"GET /api/library/check/found-plugins": "magpie library check",
	"POST /api/library/{what}/{action}":    "magpie library",
	"POST /api/library/skills/diff":        "magpie library skill diff",
	"POST /api/memory/digest":              "magpie library instructions memory",
	"GET /api/plugins":                     "magpie plugin",
	"POST /api/plugins/{op}":               "magpie plugin",
	"GET /api/login/usage":                 "magpie quota",
	"GET /api/providers":                   "magpie providers",
	"POST /api/provider/{action}":          "magpie provider",
	"POST /api/providers/delete":           "magpie provider rm",
	"GET /api/sessions/reads":              "magpie sessions read",
	"POST /api/sessions/reads":             "magpie sessions read",
	"GET /api/sessions":                    "magpie sessions",
	"GET /api/sessions/said":               "magpie sessions search",
	"GET /api/sessions/transcript":         "magpie sessions show",
	"POST /api/uninstall":                  "magpie uninstall",
	"GET /api/usage":                       "magpie usage",
	"GET /api/usage/quotas":                "magpie quota",
	"GET /api/usage/quotas/history":        "magpie quota history",
	"GET /api/usage/skydive":               "magpie quota",
	"POST /api/usage/plugin-action":        "magpie quota action",
	"GET /api/usage/requests.csv":          "magpie usage --csv",
	"POST /api/usage/workbuddy-checkin":    "magpie accounts checkin",
	"POST /api/agents/signin/{id}":         "magpie accounts signin",
	"GET /api/update":                      "magpie update check",
	"POST /api/update/check":               "magpie update check",
	"POST /api/settings/agent-compact":     "magpie model compact",
	"POST /api/settings/agent-compact-pct": "magpie model compact-pct",
	"POST /api/settings/agent-contexts":    "magpie model window",
	"POST /api/settings/agent-suffix":      "magpie model suffix",
	"POST /api/settings/context-cap":       "magpie model context-cap",
	"POST /api/settings/context-cap-mode":  "magpie model context-cap",
	"POST /api/update/install":             "magpie update",
	"GET /api/model-price":                 "magpie model price",
	"POST /api/model-price":                "magpie model price",
	"GET /api/model-price/models":          "magpie model price <model> like",

	// the Claude subscription's Advanced › Download Claude Code automatically
	"POST /api/settings/claude-code-download": "magpie claude-code auto",
	"POST /api/claude-code/remove":            "magpie claude-code remove",
}

var notYet = map[string]string{
	"POST /api/agent-fast":                       "magpie <agent> fast: an agent id is no top-level command",
	"POST /api/agent-models/{id}":                A,  // agent_models.go
	"GET /api/agents-off":                        A,  // agents_off.go
	"POST /api/agents-off":                       A,  // agents_off.go
	"GET /api/agents/cli":                        A,  // api.go
	"GET /api/agents/cli/running":                W,  // api.go: what an update the window started prints, asked while it runs
	"GET /api/agents/install":                    A,  // api.go
	"GET /api/agents/preview/{id}":               A,  // api.go
	"GET /api/agents/remote":                     U,  // remote_agents.go: other computers' callers, read from the usage log `magpie usage` lists
	"GET /api/cli":                               A,  // api.go
	"GET /api/drift":                             A,  // api.go
	"GET /api/notices":                           W,  // api.go
	"GET /api/feedback":                          W,  // feedback.go: Settings › About's Report a problem, which opens a page
	"GET /api/omarchy":                           W,  // api.go
	"GET /api/appearance/css":                    W,  // appearance.go: the stylesheet of the accent and the picture behind the pages; the accent is `magpie settings set accent`
	"GET /api/appearance/wallpaper":              W,  // appearance.go
	"POST /api/appearance/wallpaper":             W,  // appearance.go: the picture comes from the window's file picker
	"GET /api/appearance/folder":                 W,  // wallpaperdir.go: the pictures of the background image folder
	"POST /api/appearance/folder":                W,  // wallpaperdir.go
	"GET /api/appearance/folder/thumb":           W,  // wallpaperdir.go
	"GET /api/quit":                              W,  // api.go: the window's Quit question
	"POST /api/quit/disconnect":                  W,  // api.go: the Quit question's Disconnect and quit, which quits the app
	"POST /api/restart":                          W,  // restart.go: the app starting itself again, as the tray's Restart magpie does
	"POST /api/page-away":                        W,  // api.go: the page says it went from view, so its caches can go
	"GET /api/remote":                            W,  // remote.go: another magpie opened in a window of the app
	"POST /api/remote":                           W,  // remote.go
	"POST /api/remote/forget":                    W,  // remote.go
	"GET /api/state":                             W,  // api.go
	"POST /api/agents/{action}/{id}":             A,  // api.go
	"POST /api/agents/arrange":                   W,  // api.go
	"POST /api/agents/here":                      A,  // api.go
	"POST /api/agents/cli/{id}":                  A,  // api.go
	"POST /api/agents/claude-folder":             A,  // api.go
	"POST /api/agents/disconnect-offline/{id}":   A,  // api.go
	"POST /api/agents/rescan":                    A,  // api.go
	"POST /api/agents/restart/{id}":              A,  // api.go
	"POST /api/agents/stage/{id}":                A,  // api.go
	"POST /api/agents/telemetry/{id}":            A,  // api.go
	"POST /api/cli":                              A,  // api.go
	"POST /api/cli-behind/quiet":                 W,  // api.go
	"POST /api/gateway/held/reveal":              W,  // api.go
	"POST /api/profile/{action}":                 A,  // api.go
	"POST /api/proxy/check":                      S2, // api.go
	"POST /api/egress/check":                     P,  // proxycheck.go: the Providers list's Check again, where the Claude accounts' way out is
	"POST /api/pipelines/check":                  S2, // pipecheck.go: Settings › Models' Quick check, one real call a pipeline
	"POST /api/relay-check":                      S2, // pipecheck.go: the Usage speed card by provider, its check button: a few small real calls to one model on one provider
	"POST /api/proxies/save":                     S2, // proxies.go: Settings › Network's saved proxies
	"POST /api/proxies/delete":                   S2, // proxies.go
	"POST /api/proxies/test":                     S2, // proxies.go
	"POST /api/set":                              S2, // api.go
	"POST /api/settings/agent-telemetry":         A,  // api.go
	"POST /api/settings/bark":                    S2, // api.go: Bark server, key and daily time
	"POST /api/bark/test":                        S2, // api.go: a test push to Bark
	"POST /api/settings/alert-channels":          S2, // api.go: Telegram's bot token, chat and Bot API server, Discord's webhook, Pushover's token and user key, DingTalk's webhook and secret, ServerChan's SendKey, ntfy's server, topic and access token
	"POST /api/alert-channels/test":              S2, // api.go: a test message to Telegram, Discord, Pushover, DingTalk, ServerChan or ntfy
	"POST /api/settings/update-hook":             S2, // api.go: the update webhook a container calls, and its token; MAGPIE_UPDATE_HOOK and MAGPIE_UPDATE_HOOK_TOKEN set it from a compose file
	"POST /api/settings/allowips":                S2, // api.go
	"POST /api/settings/bare-ids":                S2, // api.go
	"POST /api/settings/busy-load":               S2, // api.go
	"POST /api/settings/checkin-account":         S2, // api.go
	"POST /api/settings/checkin-all":             S2, // api.go: what Check in all leaves out (#9907); `magpie accounts checkin` leaves it out too
	"GET /api/settings/claude-options/{id}":      S2, // prompt cache and commit trailer for a selected Claude Code instance
	"POST /api/settings/claude-cache":            S2, // tune.go
	"POST /api/settings/claude-attribution":      S2, // tune.go
	"POST /api/settings/claude-warm-at":          S2, // api.go
	"POST /api/settings/codex-agents-v1":         S2, // api.go
	"POST /api/settings/codex-async-compact":     S2, // api.go
	"POST /api/settings/codex-service-tier":      S2, // api.go
	"POST /api/settings/codex-auto-reset":        S2, // api.go
	"POST /api/settings/codex-auto-review":       S2, // api.go
	"POST /api/settings/codex-client":            S2, // api.go
	"POST /api/settings/codex-compact-held/drop": S2, // api.go
	"POST /api/settings/codex-credits":           S2, // api.go
	"POST /api/settings/plugin-wallet":           S2, // api.go
	"POST /api/settings/codex-daybreak":          S2, // api.go
	"POST /api/settings/codex-descriptions":      S2, // api.go
	"POST /api/settings/codex-draw":              L,  // codex_draw.go: Magpie Image given to Codex from its sheet, added to the library first when it has none; `magpie library mcp agents` gives it only once the library has it
	"POST /api/settings/codex-images":            S2, // api.go
	"POST /api/settings/codex-open":              S2, // api.go
	"POST /api/settings/codex-predictions":       S2, // api.go
	"POST /api/settings/codex-reset-lead":        S2, // api.go
	"POST /api/settings/codex-reset-days":        S2, // api.go
	"POST /api/settings/codex-reset-wait":        S2, // api.go
	"POST /api/settings/codex-small":             S2, // api.go
	"POST /api/settings/codex-suggestions":       S2, // api.go
	"POST /api/settings/codex-titles":            S2, // api.go
	"POST /api/settings/codex-warm-at":           S2, // api.go
	"POST /api/settings/cors":                    S2, // api.go
	"POST /api/settings/desktop-isolated":        A,  // api.go; `magpie claude-desktop launcher`, an agent's form this check can't read
	"POST /api/settings/desktop-isolated-claude": A,  // api.go; `magpie claude-desktop launcher claude-dir`, an agent's form this check can't read
	"POST /api/settings/desktop-longest":         S2, // api.go
	"POST /api/settings/desktop-sessions":        S2, // api.go: Claude Desktop's sessions listed the same on and off magpie
	"POST /api/settings/desktop-sessions/undo":   S2, // api.go: and what magpie wrote in its lists taken back
	"POST /api/settings/disabled-models":         S2, // api.go
	"POST /api/settings/full-context":            S2, // api.go
	"POST /api/settings/github-token":            S2, // api.go
	"POST /api/settings/guide":                   W,  // api.go
	"POST /api/settings/gateway-key-usage":       W,  // caller_keys.go: the Gateway page's keys' usage lines hidden or shown
	"POST /api/usefor":                           W,  // usefor.go: the sidebar's pages, by what the user does with magpie
	"POST /api/usefor/hint":                      W,  // usefor.go: the Agents page's offer put away
	"POST /api/usefor/show":                      W,  // usefor.go: a page brought back to the sidebar
	"POST /api/settings/join":                    S2, // join.go: the join password, set or turned off
	"POST /api/settings/log/reveal":              W,  // api.go
	"POST /api/settings/login":                   S2, // api.go
	"POST /api/settings/minimax-checkin":         S2, // api.go
	"POST /api/settings/panel-shortcut":          W,  // api.go
	"POST /api/settings/page-reader":             S2, // api.go
	"POST /api/settings/panel-art":               W,  // api.go: the tray panel's Artifacts tab, turned off from the tab's menu
	"POST /api/settings/plain-names":             S2, // api.go
	"POST /api/settings/plugin-checkin":          S2, // api.go
	"POST /api/settings/relay-checkin":           S2, // api.go
	"POST /api/settings/checkin-at":              S2, // api.go
	"POST /api/settings/plugin-option":           S2, // api.go
	"POST /api/settings/port":                    S2, // api.go
	"POST /api/settings/qoder-checkin":           S2, // api.go
	"POST /api/settings/quota-every":             S2, // api.go
	"POST /api/settings/quota-left":              S2, // api.go
	"POST /api/settings/quota-reads":             S2, // api.go
	"POST /api/settings/agent-redact":            S2, // api.go, as the other masking routes
	"POST /api/settings/redact-actions":          S2, // api.go
	"POST /api/settings/redact-allow":            S2, // api.go
	"POST /api/settings/redact-route":            S2, // api.go
	"POST /api/settings/redact-rule":             S2, // api.go
	"POST /api/settings/redact-rules":            S2, // api.go
	"POST /api/settings/reveal":                  W,  // api.go
	"POST /api/settings/open-window":             S2, // api.go: whether a plain open of magpie shows its window, General's Advanced
	"POST /api/settings/group-tokens":            S2, // api.go: every routing group's Tokens row, hidden by its right-click Hide this line
	"POST /api/settings/name-links":              S2, // api.go: whether Routing's names open their settings, General's Advanced
	"POST /api/settings/savings":                 S2, // api.go: what the routing groups saved, its small cards alone, turned off by their ×, and the Routing groups page's panel alone, by its Hide
	"POST /api/settings/search-all":              S2, // api.go
	"POST /api/settings/search-fetch":            S2, // api.go
	"POST /api/settings/search-keys":             S2, // api.go
	"POST /api/settings/search-quota":            S2, // api.go
	"POST /api/settings/text-size":               W,  // api.go
	"POST /api/settings/trae-checkin":            S2, // api.go
	"POST /api/settings/update-skip":             S2, // api.go
	"POST /api/settings/workbuddy-checkin":       S2, // api.go
	"POST /api/served/stats":                     P,  // servedcheck.go: which model answered each account, the marks on its row
	"POST /api/served/check":                     P,  // servedcheck.go: a small count check on the accounts picked of those that are on, at a level picked, from a model's menu
	"POST /api/usage/arrange":                    W,  // api.go
	"POST /api/warm-all":                         A,  // api.go: All accounts warms every account in use (5bd41301b)
	"POST /api/warm-now":                         A,  // api.go
	"POST /api/window/{action}":                  W,  // api.go
	"GET /api/autobackup":                        S2, // backup.go: Back up by itself
	"POST /api/autobackup/{action}":              S2, // backup.go
	"GET /api/archive":                           S2, // archive.go
	"GET /api/archive/file":                      S2, // archive.go
	"POST /api/archive/export":                   S2, // archive.go
	"POST /api/settings/archive":                 S2, // archive.go
	"GET /api/web-page":                          W,  // apppage.go
	"POST /api/web-page":                         W,  // apppage.go
	"GET /api/passkeys":                          W,  // passkey.go: a browser's passkeys, made in that browser
	"POST /api/passkeys/options":                 W,  // passkey.go
	"POST /api/passkeys/add":                     W,  // passkey.go
	"POST /api/passkeys/remove":                  W,  // passkey.go
	"GET /api/plugins/builtin":                   P,  // builtins.go
	"POST /api/plugins/builtin":                  P,  // builtins.go
	"GET /api/plugins/counts":                    P,  // plugins_counts.go: Discover's installs and likes
	"GET /api/catalog/models":                    P,  // catalog_models.go: the model editor's Same as picker
	"GET /api/openrouter/endpoints":              P,  // openrouter_upstream.go: the model editor's Upstream menu
	"POST /api/plugins/like":                     P,  // plugins_counts.go
	"GET /api/library/browser":                   L,  // browser.go
	"POST /api/library/browser/setup":            L,  // browser.go
	"POST /api/library/browser/drag":             L,  // browser.go
	"POST /api/library/browser/extension":        L,  // browser.go
	"GET /api/caller-keys/models":                P,  // caller_keys.go
	"GET /api/provider-keys":                     P,  // caller_keys.go: a provider's side of the keys' models; `gateway-key models` writes the same list
	"POST /api/provider-keys":                    P,  // caller_keys.go
	"GET /api/caller-keys/mcp":                   L,  // caller_keys.go: the servers `magpie gateway-key mcp` takes
	"POST /api/config/repair":                    A,  // config_repair.go
	"GET /api/context":                           U,  // context.go
	"GET /api/context/text":                      W,  // context.go
	"GET /api/context/reply":                     W,  // context_archive.go: the reply half of the same detail view
	"GET /api/context/session":                   W,  // context.go: a session's context, request by request, in its detail view
	"GET /api/dev/wait":                          W,  // dev_on.go
	"POST /api/dev/import":                       W,  // dev_on.go
	"GET /api/fonts":                             W,  // fonts.go
	"POST /api/settings/gateway-mode":            S2, // gatewaymode.go
	"POST /api/gateway/pause":                    A,  // gatewaypause.go
	"POST /api/gateway/restart":                  A,  // gateway_takeover.go
	"POST /api/gateway/take-over":                A,  // gateway_takeover.go
	"GET /api/groups/savings":                    U,  // group_savings.go: what each group's routing saved in 7 days, on its Routing card
	"POST /api/groups/draft":                     W,  // group_draft.go: Smart create's draft, shown with its routing preview and saved only on Allow; `magpie group` saves one
	"GET /api/groups/draft":                      W,  // group_draft.go: how far a Smart create draft under way has got, polled while it waits
	"POST /api/groups/replay":                    W,  // group_draft.go: Smart create's "Try on recent requests", a draft run over the routing history; saves nothing
	"POST /api/groups/plan":                      W,  // group_draft.go: a group editor's preview of where requests would go now under the routing picked, a dry plan; saves and moves nothing
	"POST /api/groups/patterns":                  W,  // group_draft.go: what the gateway makes of the patterns typed into a group's editor, kept form or refusal and the models each matches now; `magpie group add` refuses and keeps them the same way
	"GET /api/groups/saved":                      U,  // group_savings.go: what every group saved over a period, in the sidebar, the tray panel and over the Routing groups page
	"GET /api/groups/saved/proof":                U,  // group_savings.go: how one group's saved figure was worked out, unfolded under its row on the Routing groups page
	"GET /api/importapps":                        P,  // importapps.go
	"GET /api/importapps/discovery":              P,  // importapps.go
	"POST /api/importapps":                       P,  // importapps.go
	"POST /api/import/icon":                      W,  // importlink.go
	"POST /api/local-hosts":                      S2, // localhosts.go
	"GET /api/masking/record":                    U,  // masking.go
	"GET /api/masking/records":                   U,  // masking.go
	"GET /api/masking/seen":                      U,  // masking.go
	"GET /api/masking/sent":                      U,  // masking.go
	"GET /api/masking/summary":                   U,  // masking.go
	"GET /api/masking/value":                     U,  // masking.go
	"POST /api/masking/allow":                    S2, // masking.go
	"POST /api/masking/clear":                    U,  // masking.go
	"POST /api/masking/import":                   S2, // masking.go
	"POST /api/masking/words/export":             W,  // masking.go: Save as a file; `magpie settings list` says the words
	"POST /api/masking/preview":                  U,  // masking.go
	"POST /api/masking/values":                   U,  // masking.go
	"GET /api/library/bili":                      L,  // library.go
	"GET /api/library/bili/settings":             L,  // library.go
	"GET /api/library/ctxmode":                   L,  // library.go
	"GET /api/library/icon":                      W,  // library.go
	"GET /api/library/mcp-icon/{name}":           W,  // library.go
	"GET /api/library/market/servers":            L,  // library.go
	"GET /api/library/market/skills":             L,  // library.go
	"GET /api/library/market/skill-repos":        L,  // library.go: GitHub's, beside it
	"GET /api/library/market/pi":                 L,  // library.go
	"GET /api/library/market/claude":             L,  // library.go
	"GET /api/library/plugin-tags":               L,  // library.go: the newer release tags a pinned plugin is offered; plugins have no update command yet
	"GET /api/library/mcp-signin/{id}":           L,  // library.go
	"GET /api/library/omp":                       L,  // library.go
	"GET /api/library/servers/unused":            L,  // library_unused.go: the MCP page's 30-day line; `magpie library mcp off` turns one off
	"GET /api/library/pi":                        L,  // library.go
	"GET /api/library/rtk":                       L,  // library.go
	"GET /api/library/share/state":               L,  // library_share.go: what is shared from here; the market has no command yet
	"GET /api/library/skill":                     L,  // library.go
	"POST /api/library/instr-preview":            W,  // library.go: what Save would write, with the page's unsaved texts; the CLI saves at once
	"POST /api/library/bili":                     L,  // library.go
	"POST /api/library/bili/install":             L,  // library.go
	"POST /api/library/bili/settings":            L,  // library.go
	"POST /api/library/bili/update":              L,  // library.go
	"POST /api/library/ctxmode":                  L,  // library.go
	"POST /api/library/ctxmode/update":           L,  // library.go
	"POST /api/library/market/about":             L,  // library.go
	"POST /api/library/check/market":             L,  // library.go: a market skill's check before it is added
	"POST /api/library/check/market-server":      L,  // library.go: a market MCP server's check before it is added
	"POST /api/library/market/translate":         L,  // library.go: Discover's descriptions in the GUI's language
	"POST /api/library/mcp-account":              L,  // library.go
	"POST /api/library/mcp-icon":                 W,  // library.go: the picture comes from the window's file picker
	"POST /api/library/mcp-signin":               L,  // library.go
	"POST /api/library/mcp-signin/{id}/callback": L,  // library.go: the pasted callback URL finishes a sign-in whose loopback the browser can't reach
	"POST /api/library/mcp-signin/{id}/cancel":   L,  // library.go
	"POST /api/library/mcp-signout":              L,  // library.go
	"POST /api/library/mcp/check":                L,  // library.go
	"POST /api/library/mcp/reconnect":            L,  // library.go: a server connected to anew, then checked; no command yet
	"POST /api/library/mcp/config":               L,  // library.go
	"POST /api/library/omp":                      L,  // library.go
	"POST /api/library/omp/install":              L,  // library.go
	"POST /api/library/omp/remove":               L,  // library.go
	"POST /api/library/pi":                       L,  // library.go
	"POST /api/library/pi/copy":                  L,  // library.go
	"POST /api/library/pi/install":               L,  // library.go
	"POST /api/library/pi/remove":                L,  // library.go
	"POST /api/library/projects/choose":          W,  // library.go
	"POST /api/library/reveal":                   W,  // library.go
	"POST /api/library/rtk":                      L,  // library.go
	"POST /api/library/rtk/install":              L,  // library.go
	"POST /api/library/rtk/path":                 L,  // library.go
	"POST /api/library/rtk/upgrade":              L,  // library.go
	"POST /api/library/share/{action}":           L,  // library_share.go: share, unshare, the market and likes; no command yet
	"POST /api/library/skills/check":             L,  // library.go
	"POST /api/library/plugins/check":            L,  // library.go: which plugins changed at their sources, for the page's Update available
	"POST /api/library/skills/probe":             L,  // library.go
	"GET /api/library/download":                  W,  // library.go: the bar of a download the window started
	"POST /api/library/download/cancel":          W,  // library.go: that bar's x
	"POST /api/library/plugins/probe":            L,  // library.go
	"POST /api/library/subagents/probe":          L,  // library.go
	"POST /api/library/commands/probe":           L,  // library.go
	"GET /api/memory":                            L,  // memory.go
	"POST /api/memory":                           L,  // memory.go
	"GET /api/memory/stats":                      L,  // memory.go
	"POST /api/memory/remove":                    L,  // memory.go
	"POST /api/memory/status":                    L,  // memory.go
	"GET /api/memory/distill":                    L,  // memory_distill.go
	"POST /api/memory/distill":                   L,  // memory_distill.go
	"POST /api/memory/distill/run":               L,  // memory_distill.go
	"POST /api/memory/distill/stop":              L,  // memory_distill.go
	"POST /api/memory/promote":                   L,  // memory.go
	"POST /api/memory/skill":                     L,  // memory.go
	"POST /api/memory/decline":                   L,  // memory.go
	"GET /api/memory/claudemem":                  L,  // memory_claudemem.go
	"POST /api/memory/claudemem":                 L,  // memory_claudemem.go
	"POST /api/memory/dream":                     L,  // memory_distill.go
	"POST /api/memory/dream/run":                 L,  // memory_distill.go
	"POST /api/memory/dream/undo":                L,  // memory_distill.go
	"GET /api/memory/semantic":                   L,  // memory_semantic.go
	"POST /api/memory/semantic":                  L,  // memory_semantic.go
	"POST /api/memory/rank":                      L,  // memory_semantic.go
	"POST /api/library/skills/regroup":           W,  // library.go
	"GET /api/omarchy/widget":                    W,  // omarchy.go
	"POST /api/omarchy/widget":                   W,  // omarchy.go
	"GET /api/plugin-pages":                      W,  // pluginpage.go
	"GET /api/skydive":                           W,  // skydive.go: the use of this Mac's screen, answered to the app's own windows alone
	"GET /api/skydive/models":                    W,  // skydive.go: what the window's model menu lists
	"GET /api/skydive/typed":                     W,  // skydive.go: what was typed before, which ↑ in its window brings back
	"POST /api/skydive/on":                       W,  // skydive.go
	"POST /api/skydive/prefs":                    W,  // skydive.go
	"POST /api/skydive/do":                       W,  // skydive.go
	"POST /api/skydive/forget":                   W,  // skydive.go: all that is remembered of earlier sessions
	"POST /api/skydive/diagnostics":              W,  // skydive_report.go: the app's own record of its sessions, which no other process has
	"GET /api/plugin-panels":                     W,  // pluginpage.go
	"POST /api/plugin-pages/image":               W,  // pageimage.go
	"POST /api/image":                            W,  // pageimage.go: the window's own pictures (Routing's savings card)
	"POST /api/plugin-pages/arrange":             W,  // pluginpage.go: the sidebar's order of plugin pages, dragged
	"POST /api/plugin-pages/fold":                W,  // pluginpage.go: the sidebar's Plugins group folded under its heading
	"POST /api/nav/fold":                         W,  // pluginpage.go: a sidebar group folded under its heading
	"POST /api/plugin-pages/options":             W,  // pluginpage.go
	"POST /api/plugin-pages/read":                W,  // pluginpage.go
	"POST /api/plugin-pages/framed":              W,  // pageframed.go: whether a page's service keeps the desktop window out of its frame
	"GET /api/plugins/agents":                    P,  // plugins.go
	"GET /api/plugins/changes":                   P,  // plugins.go: each version's notes (plugins#1736)
	"GET /api/plugins/git":                       P,  // plugins.go
	"GET /api/plugins/github":                    P,  // plugins.go
	"GET /api/plugins/listings":                  P,  // plugins.go
	"GET /api/plugins/market":                    P,  // plugins.go
	"GET /api/plugins/npm":                       P,  // plugins.go
	"GET /api/plugins/page":                      P,  // plugins.go
	"GET /api/plugins/scan":                      P,  // plugins.go: the plugin check's findings (gandli on X); no command yet
	"GET /api/plugins/progress":                  W,  // plugins.go: how far the page's Update all has gone
	"GET /api/plugins/search":                    P,  // plugins.go
	"GET /api/plugins/updates":                   P,  // plugins.go
	"POST /api/plugin-signin":                    P,  // plugins.go
	"POST /api/plugin-signin/prompt":             P,  // plugins.go
	"POST /api/plugins/check":                    P,  // plugins.go
	"POST /api/plugins/choose":                   W,  // plugins.go
	"POST /api/plugins/mirror":                   P,  // plugins.go
	"POST /api/plugins/registry":                 P,  // plugins.go
	"GET /api/privacy-model":                     S2, // privacymodel.go
	"POST /api/privacy-model":                    S2, // privacymodel.go
	"GET /api/image-reader":                      S2, // imagereader.go
	"POST /api/image-reader":                     S2, // imagereader.go
	"GET /api/claude/mode":                       P,  // providers.go
	"GET /api/gateway/call":                      P,  // providers.go
	"GET /api/icons/{name}":                      W,  // providers.go
	"GET /api/lanes":                             P,  // providers.go
	"GET /api/signin/{id}":                       P,  // providers.go
	"GET /api/upstream":                          P,  // providers.go
	"POST /api/codex/app/reopen":                 W,  // providers.go
	"POST /api/codex/daemon/{action}":            P,  // providers.go
	"POST /api/copy":                             W,  // providers.go
	"POST /api/icons":                            W,  // providers.go
	"POST /api/icons/favicon":                    W,  // providers.go
	"POST /api/icons/url":                        W,  // providers.go
	"POST /api/keys/{action}":                    P,  // providers.go
	"POST /api/login/{action}":                   P,  // providers.go
	"POST /api/open":                             W,  // providers.go
	"POST /api/page":                             W,  // providers.go
	"POST /api/partner":                          P,  // providers.go
	"POST /api/providers/arrange":                W,  // providers.go
	"POST /api/providers/groups":                 W,  // provgroups.go: the Providers page's own groups, how it shows the list
	"POST /api/providers/groups/fold":            W,  // provgroups.go: one of them folded or open
	"POST /api/signin":                           P,  // providers.go
	"POST /api/signin/{id}/callback":             P,  // providers.go
	"POST /api/signin/{id}/cancel":               P,  // providers.go
	"POST /api/signin/claude-token":              P,  // providers.go
	"POST /api/signin/import":                    P,  // providers.go
	"POST /api/signin/export":                    P,  // providers.go
	"POST /api/stepfun/{id}/session":             P,  // providers.go
	"POST /api/stepfun/{id}/signout":             P,  // providers.go
	"GET /api/qianwen/{id}/signin":               P,  // providers.go
	"POST /api/qianwen/{id}/signin":              P,  // providers.go
	"POST /api/qianwen/{id}/signin/cancel":       P,  // providers.go
	"POST /api/qianwen/{id}/signout":             P,  // providers.go
	"POST /api/opencode/signin":                  P,  // providers.go
	"GET /api/opencode/signin":                   P,  // providers.go
	"POST /api/opencode/signin/cancel":           P,  // providers.go
	"POST /api/opencode/signout":                 P,  // providers.go
	"POST /api/mistral/signin":                   P,  // providers.go
	"GET /api/mistral/signin/{id}":               P,  // providers.go
	"POST /api/mistral/signin/{id}/cancel":       P,  // providers.go
	"POST /api/qianfan/{id}/session":             P,  // providers.go
	"POST /api/qianfan/{id}/signout":             P,  // providers.go
	"GET /api/speeds":                            U,  // sessions_manage.go: the Sessions row's speed curve
	"GET /api/sessions/manage":                   U,  // sessions_manage.go
	"GET /api/sessions/search":                   U,  // sessions_manage.go
	"POST /api/sessions/codex-provider":          U,  // sessions_manage.go
	"POST /api/sessions/delete":                  U,  // sessions_manage.go
	"POST /api/sessions/labels":                  U,  // session_labels.go
	"POST /api/sessions/purge":                   U,  // sessions_manage.go
	"POST /api/sessions/recording":               U,  // sessions_manage.go
	"POST /api/sessions/relocate-claude":         U,  // sessions_manage.go
	"POST /api/sessions/restore":                 U,  // sessions_manage.go
	"GET /api/sessions/work":                     U,  // sessions_manage.go
	"GET /api/sessions/markdown":                 U,  // sessions.go
	"GET /api/sessions/one":                      U,  // sessions.go
	"GET /api/sessions/library-skills":           U,  // library_skill_use.go
	"GET /api/sessions/overview":                 U,  // sessions.go
	"GET /api/sessions/progress":                 U,  // sessions.go
	"GET /api/sessions/stats":                    U,  // sessions.go
	"POST /api/agents/open":                      W,  // sessions.go
	"POST /api/agents/reveal":                    W,  // sessions.go
	"POST /api/sessions/carry":                   U,  // sessions.go
	"POST /api/sessions/export":                  U,  // sessions.go
	"POST /api/sessions/terminal":                W,  // sessions.go
	"GET /api/model-loads":                       U,  // speeds.go
	"GET /api/model-speeds":                      U,  // speeds.go
	"GET /api/gateway/held/{name}":               U,  // trace.go
	"GET /api/gateway/history":                   U,  // trace.go
	"GET /api/gateway/remote-plan":               U,  // trace.go: a Remote magpie's routing group, hung under its leaf on Routing's stage
	"GET /api/gateway/remote-route":              U,  // trace.go: a Remote magpie's routing behind one step, read when Routing's fold opens
	"GET /api/gateway/route":                     U,  // trace.go
	"GET /api/gateway/session-trace":             U,  // trace.go: one session's requests, drawn as Routing's model trace
	"GET /api/gateway/trace":                     U,  // trace.go
	"POST /api/gateway/session-titles":           U,  // trace.go
	"POST /api/gateway/unrest":                   U,  // trace.go
	"GET /api/tune":                              U,  // tune.go
	"POST /api/tune/apply":                       U,  // tune.go
	"POST /api/tune/takeover":                    U,  // tune.go
	"POST /api/tune/undo":                        U,  // tune.go
	"POST /api/uninstall/finish":                 A,  // uninstall.go
	"GET /api/usage/checkins/off":                U,  // usage.go: the Usage page's switched-off check-ins; `magpie accounts checkin` does every account
	"GET /api/usage/deleted/into":                U,  // usage.go
	"GET /api/usage/groups":                      U,  // group_tokens.go: each routing group's tokens a day over two weeks, the chart on its Routing card
	"GET /api/usage/heatmap":                     U,  // usage.go
	"GET /api/usage/mcp":                         U,  // usage.go: the Library MCP page's calls by server
	"GET /api/usage/quotas/history/holds":        U,  // usage.go
	"POST /api/usage/recap/video":                W,  // usage_video.go: the desktop player's own export
	"GET /api/usage/recap":                       U,  // usage.go: the Overview's year in review
	"GET /api/usage/requests":                    U,  // usage.go
	"GET /api/usage/requests/content":            U,  // usage.go
	"GET /api/usage/spendcaps":                   U,  // usage.go: the tray panel's spend caps and budgets in one list; `magpie provider budget <id>` and `magpie provider spend-cap <id>` say each provider's
	"GET /api/usage/traffic":                     U,  // usage.go: the live rate
	"POST /api/usage/checkin-account":            U,  // usage.go: one account now; `magpie accounts checkin` does every account
	"POST /api/usage/clear":                      U,  // usage.go
	"POST /api/usage/codex-reset":                U,  // usage.go
	"POST /api/usage/deleted":                    U,  // usage.go
	"POST /api/usage/minimax-checkin":            U,  // usage.go
	"POST /api/usage/plugin-checkin":             U,  // usage.go
	"POST /api/usage/relay-checkin":              U,  // usage.go
	"POST /api/usage/qoder-checkin":              U,  // usage.go
	"POST /api/usage/quotas/refresh":             U,  // usage.go
	"POST /api/usage/requests/export":            U,  // usage.go
	"POST /api/usage/trae-checkin":               U,  // usage.go
	"GET /api/update/notes":                      W,  // update.go
	"POST /api/update/using":                     W,  // update.go
	"GET /api/whatsnew":                          W,  // whatsnew.go
	"POST /api/whatsnew/seen":                    W,  // whatsnew.go
	"POST /api/whatsnew/today":                   W,  // whatsnew.go
}

// guiRoutes are the /api routes internal/gui serves, as "METHOD /path".
func guiRoutes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "gui", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`HandleFunc\("([A-Z]+ /api/[^"]*)"`)
	var routes []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			routes = append(routes, m[1])
		}
	}
	slices.Sort(routes)
	routes = slices.Compact(routes)
	if len(routes) < 200 {
		t.Fatalf("read %d routes from internal/gui", len(routes))
	}
	return routes
}

// Every route the window serves has a command, or is named in notYet;
// none is in both, and neither names a route that's gone. Every command
// named is one magpie has.
func TestEveryRouteHasACommandOrIsNamed(t *testing.T) {
	routes := guiRoutes(t)
	cmds := runCommands(t)
	for _, r := range routes {
		cmd, has := cliForRoute[r]
		_, later := notYet[r]
		switch {
		case has && later:
			t.Errorf("%s has a command (%s) and is in notYet: take it out of notYet", r, cmd)
		case !has && !later:
			t.Errorf("%s has no command: name the one that does what it does in cliForRoute, or say why there's none yet in notYet", r)
		}
	}
	for r, cmd := range cliForRoute {
		if !slices.Contains(routes, r) {
			t.Errorf("cliForRoute names %s, which internal/gui doesn't serve", r)
		}
		f := strings.Fields(cmd)
		if len(f) < 2 || f[0] != "magpie" || !slices.Contains(cmds, f[1]) {
			t.Errorf("%s: %q isn't a magpie command", r, cmd)
		}
	}
	for r := range notYet {
		if !slices.Contains(routes, r) {
			t.Errorf("notYet names %s, which internal/gui doesn't serve", r)
		}
	}
}
