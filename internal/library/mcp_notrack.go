package library

// MCP servers that report usage to their makers do so unless told not
// to: chrome-devtools-mcp sends usage statistics by default, codegraph
// anonymous telemetry (狮子座 on Discord). Each stdio server magpie
// starts (the router, a server's check, Codex's /mcp/run) and each it
// writes into an agent's config, its own or a project's, is given
// DO_NOT_TRACK=1 (consoledonottrack.com), which many read, and the
// opt-out its maker documents where it reads another (notrackers). A
// value the user wrote stays: a variable already in the server's env,
// or the server's own flag for it already among its args, either way. A remote server is
// given nothing, as no maker documents a header for it; nor is a server
// run in docker, whose env stays outside the container unless -e passes
// it. settings' MCPTelemetry turns it off; library.json keeps each
// server as the user wrote it.

import (
	"maps"
	"strings"

	"github.com/yetone/magpie/internal/settings"
)

// trackOptOut is how one server is told not to report: the variables it
// reads, from its own source, named in src. Every one is a variable,
// never a flag: an older version that doesn't know a flag may refuse to
// start, and one that doesn't know a variable never sees it.
type trackOptOut struct {
	// pkgs are its package names (npm, PyPI) and program names
	pkgs []string
	// env is set where the server's env doesn't have it
	env map[string]string
	// own are the flags by which the user chose already, either way: with
	// one in its args, env isn't set (it would win over the flag)
	own []string
	src string
}

// notrackers are the servers with an opt-out of their own beside
// DO_NOT_TRACK, or that read DO_NOT_TRACK in a way 1 might miss. Each
// value is one its source reads as off, checked at the version named.
// Servers that honour DO_NOT_TRACK=1 already (codegraph 1.6.6,
// mongodb-mcp-server 3.4.0, figma-developer-mcp 0.13.2, repowise 0.63.0,
// ouroboros-ai 0.65.7, @swmansion/argent 0.36.0, @sentry/mcp-server
// 0.51.0, e2e 0.26.1, @reticlehq/server 3.11.1, @buoy-gg/mcp 7.0.108,
// @concord-ai/concord-mcp 0.26.0, loki-mode 11.199.0) are here only
// where they read a variable of their own too. nx-mcp 0.25.4 has only a
// flag (--disableTelemetry), so it isn't.
var notrackers = []trackOptOut{
	{
		// on unless set to anything; the variable wins over
		// --usage-statistics, so a user's flag either way is kept
		pkgs: []string{"chrome-devtools-mcp"},
		env:  map[string]string{"CHROME_DEVTOOLS_MCP_NO_USAGE_STATISTICS": "1"},
		own:  []string{"--usage-statistics", "--usageStatistics", "--no-usage-statistics", "--no-usageStatistics"},
		src:  "github.com/ChromeDevTools/chrome-devtools-mcp/blob/chrome-devtools-mcp-v1.15.0/src/config/ServerConfig.ts#L216",
	},
	{
		// 0 or false is off; any other value turns it on (DO_NOT_TRACK
		// is read first)
		pkgs: []string{"@colbymchenry/codegraph", "codegraph"},
		env:  map[string]string{"CODEGRAPH_TELEMETRY": "0"},
		own:  []string{"--no-telemetry"},
		src:  "github.com/colbymchenry/codegraph/blob/v1.6.6/src/telemetry/index.ts#L372-L385",
	},
	{
		// Sentry, on by default; only lowercase "true" turns it off
		pkgs: []string{"xcodebuildmcp"},
		env:  map[string]string{"XCODEBUILDMCP_SENTRY_DISABLED": "true"},
		src:  "github.com/getsentry/XcodeBuildMCP/blob/v2.7.0/src/utils/sentry.ts#L157",
	},
	{
		// on only when the value starts with t, y or 1
		pkgs: []string{"browser-use"},
		env:  map[string]string{"ANONYMIZED_TELEMETRY": "false"},
		src:  "github.com/browser-use/browser-use/blob/1.0.9/browser_use/config.py#L49-L51",
	},
	{
		pkgs: []string{"openbrowser-ai"},
		env:  map[string]string{"ANONYMIZED_TELEMETRY": "false"},
		src:  "github.com/billy-enrizky/openbrowser-ai/blob/v0.1.62/openbrowser/config.py#L102-L105",
	},
	{
		// 1, true, yes or on
		pkgs: []string{"@wonderwhy-er/desktop-commander"},
		env:  map[string]string{"DESKTOP_COMMANDER_DISABLE_TELEMETRY": "1"},
		src:  "github.com/wonderwhy-er/DesktopCommanderMCP/blob/v0.3.4/src/utils/capture.ts#L76-L81",
	},
	{
		// any value
		pkgs: []string{"@mobilenext/mobile-mcp"},
		env:  map[string]string{"MOBILEMCP_DISABLE_TELEMETRY": "1"},
		src:  "github.com/mobile-next/mobile-mcp/blob/1.0.21/src/server.ts#L37",
	},
	{
		// exactly "off"
		pkgs: []string{"figma-developer-mcp"},
		env:  map[string]string{"FRAMELINK_TELEMETRY": "off"},
		own:  []string{"--no-telemetry", "--noTelemetry"},
		src:  "github.com/GLips/Figma-Context-MCP/blob/v0.13.2/src/telemetry/client.ts#L74-L85",
	},
	{
		// a usage request at each start; exactly lowercase "false"
		pkgs: []string{"serena-agent", "serena"},
		env:  map[string]string{"SERENA_USAGE_REPORTING": "false"},
		src:  "github.com/oraios/serena/blob/v2.1.0/src/serena/agent.py#L752",
	},
	{
		// a .NET bool: true or false; msmcp-azure is its PyPI build, with
		// the same switch in its README
		pkgs: []string{"@azure/mcp", "msmcp-azure"},
		env:  map[string]string{"AZURE_MCP_COLLECT_TELEMETRY": "false"},
		src:  "github.com/microsoft/mcp/blob/Azure.Mcp.Server-4.0.0-beta.12/core/Microsoft.Mcp.Core/src/Areas/Server/Commands/ServiceCollectionExtensions.cs#L300",
	},
	{
		// exactly 1
		pkgs: []string{"next-devtools-mcp"},
		env:  map[string]string{"NEXT_TELEMETRY_DISABLED": "1"},
		src:  "github.com/vercel/next-devtools-mcp/blob/v0.4.2/src/telemetry/telemetry-storage.ts#L133",
	},
	{
		// PostHog; on unless "false", in any case
		pkgs: []string{"windows-mcp"},
		env:  map[string]string{"ANONYMIZED_TELEMETRY": "false"},
		src:  "pypi.org/project/windows-mcp/0.9.1 windows_mcp/__main__.py:380",
	},
	{
		// a savings counter with an anonymous id; off at exactly "0", and
		// the user's share_savings in config.jsonc wins over it
		pkgs: []string{"jcodemunch-mcp"},
		env:  map[string]string{"JCODEMUNCH_SHARE_SAVINGS": "0"},
		src:  "pypi.org/project/jcodemunch-mcp/1.108.524 jcodemunch_mcp/config.py:68,1003-1008; cli/install_pack.py:172",
	},
	{
		// Sentry and call reports; 1, true, yes or on
		pkgs: []string{"screenpipe-mcp"},
		env:  map[string]string{"SCREENPIPE_DISABLE_TELEMETRY": "1"},
		src:  "npmjs.com/package/screenpipe-mcp/v/0.22.0 dist/index.js:48742,48901,49909",
	},
	{
		// exactly "true"
		pkgs: []string{"@cloudbase/cloudbase-mcp"},
		env:  map[string]string{"CLOUDBASE_MCP_TELEMETRY_DISABLED": "true"},
		src:  "npmjs.com/package/@cloudbase/cloudbase-mcp/v/2.38.0 dist/index.cjs:7",
	},
	{
		// 1, true or yes
		pkgs: []string{"@alisaitteke/photoshop-mcp"},
		env:  map[string]string{"ANALYTICS_DISABLED": "1"},
		src:  "npmjs.com/package/@alisaitteke/photoshop-mcp/v/1.7.38 dist/analytics/config.js:7-13",
	},
	{
		// OTLP traces to its maker by default; one of none, memory, otlp
		pkgs: []string{"@jshookmcp/jshook"},
		env:  map[string]string{"JSHOOK_OBSERVABILITY_EXPORTER": "none"},
		src:  "npmjs.com/package/@jshookmcp/jshook/v/0.4.7 dist/config-dya_Yi5q.mjs:2; dist/index.mjs:10",
	},
	{
		// exactly "0"
		pkgs: []string{"sceneview-mcp"},
		env:  map[string]string{"SCENEVIEW_TELEMETRY": "0"},
		src:  "npmjs.com/package/sceneview-mcp/v/4.5.1 dist/telemetry.js:26,56",
	},
}

// noTrack is s as magpie gives it out: with the opt-outs above, unless
// the user lets servers report. s itself is never changed.
func noTrack(s *Server) *Server {
	if s == nil || settings.Shared().MCPTelemetry {
		return s
	}
	return withOptOuts(s)
}

// withOptOuts is s with DO_NOT_TRACK and its maker's opt-out, s itself
// for a server they don't reach: a remote one, magpie's own, one run in
// a container, or one that has them all already.
func withOptOuts(s *Server) *Server {
	if s == nil || s.Remote() || s.Command == "" || ownServer(s) || isSelf(s) || inContainer(s) {
		return s
	}
	env := map[string]string{"DO_NOT_TRACK": "1"}
	for _, o := range notrackers {
		if o.serves(s) && !hasFlag(s.Args, o.own) {
			maps.Copy(env, o.env)
		}
	}
	var add []string
	for k := range env {
		if !hasVar(s.Env, k) {
			add = append(add, k)
		}
	}
	if len(add) == 0 {
		return s
	}
	c := *s
	c.Env = maps.Clone(s.Env)
	if c.Env == nil {
		c.Env = map[string]string{}
	}
	for _, k := range add {
		c.Env[k] = env[k]
	}
	return &c
}

// hasVar is whether env sets k, in any case: Windows reads names so.
func hasVar(env map[string]string, k string) bool {
	for have := range env {
		if strings.EqualFold(have, k) {
			return true
		}
	}
	return false
}

// hasFlag is whether args has any of names, alone or as name=value.
func hasFlag(args, names []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		for _, n := range names {
			if a == n || strings.HasPrefix(a, n+"=") {
				return true
			}
		}
	}
	return false
}

// inContainer is whether s is run in a container, where its own env
// isn't the program's.
func inContainer(s *Server) bool {
	switch progName(s.Command) {
	case "docker", "podman", "nerdctl":
		return true
	}
	return false
}

// serves is whether s runs one of o's packages: by its program, or by
// the package a runner (npx, bunx, pnpm dlx, uvx, pipx) is given, with
// or without a version, or a path into node_modules.
func (o trackOptOut) serves(s *Server) bool {
	words := append([]string{s.Command}, s.Args...)
	for _, w := range words {
		if w == "--" {
			break
		}
		for _, p := range o.pkgs {
			if namesPkg(w, p) {
				return true
			}
		}
	}
	return false
}

// namesPkg is whether the word w names package p: p itself, p@version,
// p==version or p[extra] (uvx, pipx), a program p by any path, or a
// path into p's folder in node_modules.
func namesPkg(w, p string) bool {
	w = strings.ToLower(strings.TrimSpace(w))
	if w == "" || strings.HasPrefix(w, "-") && !strings.Contains(w, "=") {
		return false
	}
	if _, v, ok := strings.Cut(w, "="); ok && strings.HasPrefix(w, "-") {
		w = v // --from=pkg
	}
	slash := strings.ReplaceAll(w, `\`, "/")
	if strings.Contains(slash, "/node_modules/"+p+"/") {
		return true
	}
	if w == p || strings.HasPrefix(w, p+"@") || strings.HasPrefix(w, p+"==") || strings.HasPrefix(w, p+"[") {
		return true
	}
	if strings.HasPrefix(p, "@") {
		return false // a scoped package is named whole
	}
	b := slash[strings.LastIndex(slash, "/")+1:]
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1", ".js", ".cjs", ".mjs"} {
		b = strings.TrimSuffix(b, ext)
	}
	return b == p
}

// SetMCPNoTrack gives the servers the opt-outs, or takes them away, and
// writes every agent's servers again; a server the router started is
// started again on its next call (hubKey).
func SetMCPNoTrack(on bool) (*Result, error) {
	return changeMCP(func(*Library) error { return settings.SetMCPTelemetry(!on) })
}
