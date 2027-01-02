// Package cli is magpie's command line: every command, and the app, tray
// and TUI it opens (the root's main.go only calls Main).
package cli

import (
	"context"
	"errors"
	"github.com/yetone/magpie/internal/coderun"
	"github.com/yetone/magpie/internal/ownenv"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
	"log"
	"os"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/androiddns"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/applog"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/browsermcp"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/ccswitchlink"
	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/claudetui"
	"github.com/yetone/magpie/internal/codexrelay"
	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/fasttools"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/groupshare"
	"github.com/yetone/magpie/internal/imagemcp"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/notices"
	"github.com/yetone/magpie/internal/pii/guard"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/profile"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/skydive"
	"github.com/yetone/magpie/internal/termsafe"
	"github.com/yetone/magpie/internal/tuitools"
	// the settings MCP server's tools (gateway.SettingsMCP)
	_ "github.com/yetone/magpie/internal/settingsmcp"
	"github.com/yetone/magpie/internal/shortcut"
	"github.com/yetone/magpie/internal/tui"
	"github.com/yetone/magpie/internal/tuihelper"
	"github.com/yetone/magpie/internal/update"
	stats "github.com/yetone/magpie/internal/usage"
)

// version is the root main package's, set at build time
// (-ldflags "-X main.version=…") and handed over by Main.
var version = "dev"

// mainUsage is usage as this build has it: magpie drive's line only in a
// build with a Google client (davsync.GDriveAvailable).
func mainUsage() string {
	if davsync.GDriveAvailable() {
		return usage
	}
	var keep []string
	for _, l := range strings.SplitAfter(usage, "\n") {
		if !strings.HasPrefix(l, "  magpie drive ") {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "")
}

const usage = `magpie — one place to pick every agent's model

  magpie                          open the app: a window plus a menu bar icon
  magpie tray                     start in the menu bar only
  magpie panel                    open the menu bar icon's quick panel, or close it
  magpie autostart [on|off]       open magpie (in the menu bar) when you log in, or say whether it does
  magpie tui [--gateway]          the same thing, in the terminal (serves the gateway while open when no magpie does)
                                  --gateway: gateway mode, no Agents page (on by itself in a container or with no agents here)
  magpie web [--addr host:port] [--lan] [--no-open] [--gateway] [--tls-cert <file> --tls-key <file>]
                                  the app's window in a browser, with the gateway (no desktop needed: WSL, a server over SSH)
                                  a new key each run, signed in until the next; MAGPIE_WEB_KEY (16+ letters, digits, - . _ ~) keeps one, signed in for 400 days
                                  MAGPIE_WEB_KEY_FILE names a file that holds the key, as a Docker secret does
                                  behind a reverse proxy, MAGPIE_WEB_URL=https://<the page there> prints the link through it
                                  --gateway: gateway mode, no Agents, Sessions or Library (on by itself with no agents here; Settings › General turns it off)
                                  --tls-cert/--tls-key: the page and the gateway over https:// to other computers
  magpie web link [--addr host:port]
                                  the page's link with its key: with MAGPIE_WEB_KEY set, a log (docker logs, a service's) doesn't have it
  magpie ls                       list detected agents and their settings
  magpie <agent>                  show its current settings
  magpie <agent> <model>          set an agent's model   e.g. magpie claude deepseek/deepseek-chat
  magpie <agent> <field>          show one field   e.g. magpie codex effort
  magpie <agent> <field> <value>  set another field   e.g. magpie codex effort high
  magpie <agent> disconnect       take magpie out and restore the agent's previous settings
  magpie <agent> default          disconnect if connected, otherwise reset its model
  magpie <agent> <field> default  that field back to the agent's own default
  magpie <agent> fast <provider/model> [on|off|ultra]
                                  send its requests for that model in the vendor's fast mode (ultra: Ultrafast), as the bolt in its model list does
  magpie <command> --help         what a command or an agent takes; -h or --help anywhere does nothing else

  magpie save <name>              snapshot every agent's settings as a profile
  magpie use <name>               apply a profile
  magpie profiles                 list profiles
  magpie rename <old> <new>       rename a profile
  magpie rm <name>                delete a profile

  magpie backup [--no-keys] [--no-library] [file]    providers, keys, settings, profiles, agent models, the library and the usage history in one file, sealed with a passphrase
  magpie restore [--no-agents] [--no-library] <file> put a backup in on this machine; its usage history is merged with the one here
                                                     it names the plugins that aren't here yet and asks before installing them; --plugins on restore installs them without asking, --no-plugins none
                                                     --no-usage on either: the usage history left out
                                                     --sign-ins on backup: the subscriptions' and plugins' sign-ins too, sealed (off unless given); --no-sign-ins on restore leaves them out
                                                     --move-sign-ins on backup: the sign-ins that work on one computer at a time move into the file too; this computer stops using them
                                                     --agent-settings on backup: Claude Code's, Codex's, Pi's and omp's own settings, without magpie's keys or any secret (off unless given); --no-agent-settings on restore leaves them out
  magpie uninstall [--yes]                           disconnect every agent, putting back what each had, then remove magpie's service and files
                                                     --keep-data: all but deleting magpie's settings, providers and usage
  magpie data [move <folder>|move --home]            where magpie keeps its files and cache, and moving them to another disk (a link is left where they were)
  magpie webdav [on <address>|set k=v…|now|off]      the same, kept the same on every computer through a WebDAV folder (magpie webdav help)
  magpie s3 [on s3://<bucket>[/<prefix>]|set k=v…|now|off]   the same through an S3-compatible bucket: AWS, R2, B2, MinIO… (magpie s3 help)
  magpie github [on github://<owner>/<repo>[/<folder>]|set k=v…|now|off]   the same in an encrypted GitHub repository (magpie github help)
  magpie azure [on https://<account>.blob.core.windows.net/<container>|set k=v…|now|off]   the same in an Azure Blob Storage container (magpie azure help)
  magpie drive [on [folder=…]|set k=v…|now|off]      the same in Google Drive, signed in with Google (magpie drive help)

  magpie library [sync|instructions|mcp|skill]   the instructions, MCP servers and skills written into every agent (magpie library help)
  magpie artifacts [open <id>|delete <id>] [--json]   the pages agents published through Magpie Artifacts, as Work › Artifacts lists them

  magpie providers                list your providers: host, key, models, who uses them
  magpie presets                  the vendors magpie knows: add one with just a key
  magpie provider add <preset> <key|-> e.g. magpie provider add deepseek sk-…
  magpie provider add <name> k=v…      a custom vendor (magpie provider for the fields)
  magpie provider key|models|test|rm <id>
  magpie provider fallback <id> <provider/model>…   use these when it's out of quota or down
  magpie import [-y] <link>       add the provider a magpie://import?… link describes
  magpie models [<agent>]         every model agents can pick, as provider/model; an agent's, and why others aren't
  magpie model name <provider/model> <name>|--reset       the name a model goes by, everywhere
  magpie model efforts <provider/model> <l>,<l>|--reset   the reasoning levels a model offers (magpie model help)
  magpie model api <provider/model> chat|responses|anthropic|gemini|auto   the API a model is asked on
  magpie visible [<agent> <family|provider|group>,… | all | --only-picked | --show-new | --provider-picks]
                                  which models an agent is shown: families (magpie provider/group set <id> family=…),
                                  or only the models ticked for it, a new one off until it is ticked
  magpie search [add <api> <key>|rm <api>]   Tavily, Brave, Exa, Firecrawl, You.com, DeepSeek, Ollama, Doubao Search (Volcengine), Yuanbao Search (Tencent Cloud), TinyFish, Jina, Context.dev, Keenable or SearXNG for web search when no provider can search
  magpie groups                   routing groups: several models agents pick as one, group/<id>
  magpie group add <name> models=<m1>,<m2> [routing=smart|order|rotate|usage|pace|weight|free|fast|cheap|drain|pace-drain|expiring|free-cheap|fit] [stays=auto|session|turn|off]
  magpie group <id> | set <id> k=v… | rm <id>   show, change or remove one (magpie group help for more)
  magpie accounts [agent] [--json]  every subscription magpie knows, with each one's allowance used and when it resets
  magpie accounts add <agent>     sign in to one more Claude, ChatGPT or Google (Gemini CLI, Antigravity) subscription
  magpie accounts add copilot [--host <name>.ghe.com]   one more Copilot account, on github.com or an enterprise's GHE.com
  magpie accounts discovery [on|off]   read agents' sign-ins (default on; MAGPIE_NO_ACCOUNTS=1 disables too)
  magpie accounts import <codex|claude|antigravity|factory|<plugin>> <file>... [--yes]   bring in accounts from other tools' files (Codex's auth.json, Cockpit Tools, CLIProxyAPI, Sub2API, claude-swap, a plugin's own); the tool a ChatGPT or Claude file came from is signed out of it
  magpie accounts export <codex|claude> [<email>...] [--format sub2api|cliproxyapi] [--to <folder>] [--yes]   write accounts as a file Sub2API, CLIProxyAPI or magpie imports (0600; holds live sign-ins)
  magpie accounts import codex <file>... --access-only   keep each ChatGPT account with its access token only: never renewed, so the tool it came from stays signed in
  magpie accounts access-only codex <email> [on|off]   keep a ChatGPT account access token only, or let magpie renew its sign-in again
  magpie accounts pi [<email>|next|off|auto [on|off]|pool [all|<email>...]]   manage Pi's ChatGPT login, auto-rotation and candidate pool

  magpie accounts switch <agent> <email|name>   sign the agent in to another of them, by its email or the name you gave it
  magpie accounts switch <claude|codex> next   to the next account in order with room, or the one with the most left
  magpie accounts refresh         renew the saved ChatGPT and Claude sign-ins now (the gateway does it every 8 days)
  magpie accounts checkin         WorkBuddy's daily check-in (签到) for each WorkBuddy account, now (Settings can do it daily)
  magpie accounts project <gemini|antigravity> <email> <project>   the Google Cloud project a Google account's requests go to
  magpie accounts alias <agent> <email> [<name>|--clear]   a name of your own for an account, shown on its card, in the menu bar and in magpie quota
  magpie accounts switch-only codex [on|off]   only switch Codex's own sign-in to an account with room; its requests go straight to OpenAI, never through magpie
  magpie accounts switch-only claude [on|off]  only switch Claude Code's own sign-in to an account with room; magpie serves no requests on the Claude accounts
  magpie accounts switch-only agy-cli [on|off] picking an Antigravity CLI account signs agy and the Antigravity app in to it; magpie serves no requests on them
  magpie accounts switch-only agy-tui [on|off] the same for Antigravity (agy TUI)'s accounts, which magpie goes on serving requests on; one of the two is on at a time
  magpie accounts auto-switch agy-cli|agy-tui [on|off] with switch-only on, sign agy in to the next account with room when the one it is on runs low (off by default)
  magpie accounts auto-switch <codex|claude> [on|off|soonest|in-order]  with switch-only on, sign the agent in to the next account with room when the one it is on runs low (on till turned off); soonest: to the one whose weekly allowance resets soonest
  magpie accounts apart claude [on|off]        keep every Claude account in magpie's own folders; Claude Code's sign-in here is never read or switched
  magpie accounts signin <workbuddy|workbuddy-ai> [switch|forget <name>]   the accounts the WorkBuddy app has been signed in to; switch signs the app in to one again, with no request through magpie
  magpie claude-code [install [--yes]|remove]   the Claude Code a Claude subscription runs; install downloads Anthropic's own build, checked against its manifest, for a server or container without one
  magpie plugin [add <package>|rm|update|on|off|login <provider>|logout <provider>]
                                  OpenCode provider plugins and pi packages: subscriptions signed in to, and served, through a plugin
  magpie plugin move|migrate <subscription>   run a built-in subscription's accounts on its community plugin

  magpie serve [--web[=host:port]] [--tls-cert <file> --tls-key <file>]
                                  run the gateway alone (the app runs it too); --web serves magpie web's page too, from the same process (127.0.0.1:3430 unless told);
                                  with a certificate and key (PEM; MAGPIE_TLS_CERT, MAGPIE_TLS_KEY) other computers reach both over https://
  magpie daemon [install|uninstall|start|stop|restart|status]
                                  magpie serve as a service of yours, from boot or login and started again when it stops (systemd --user on Linux, launchd on the Mac)
  magpie daemon install [--web] [--lan] [--addr host:port] [--no-web] [--tls-cert <file> --tls-key <file>|--no-tls]
                                  --web: the service serves magpie web's page too, with a key kept across restarts; installed again, it keeps what it served
  magpie daemon web [on|off] [--lan] [--addr host:port]
                                  the service's page: its link, or turn it on or off
  magpie healthcheck [--addr host:port]
                                  exit 0 when the gateway answers (a container's HEALTHCHECK). It looks where
                                  --addr says, else at MAGPIE_ADDR, else where the running magpie wrote down
                                  that it listens, else at the port in Settings' Gateway address
  magpie status [--json] [--addr host:port]
                                  which magpie serves the gateway: its role (app, tray, web, serve), pid,
                                  version and listen address, also in <config folder>/gateway.json
  magpie mtls [on|off|issue <device>|list|revoke <device>]
                                  require a client certificate magpie issued from other computers (mTLS)
  magpie lan [on|off]             share the gateway with other computers on this network, or keep it on this computer (127.0.0.1)
  magpie https [on|off|trust|untrust|import <files>|remove|ca]
                                  magpie at https://: trust makes this computer trust https://localhost; other
                                  computers get your certificate or one magpie's own CA signs
  magpie heap [<file>]            a Go heap profile of the running magpie, with its memory numbers, for a report of it using too much memory
  magpie cpu [<file>] [--seconds N]   a Go CPU profile of the running magpie over 30s (5..120) while you use it, for a report of it using too much CPU
  magpie goroutines [<file>]      every goroutine of the running magpie, its stack and how long it waited, for a report of it stuck at something
  magpie doctor [--json] [--accounts]
                                  what doesn't work here and why: the gateway, each provider's address, accounts and keys, models, connected
                                  agents, reasoning levels, the usage log; changes nothing, asks no model, and names no account unless told to
  magpie log [--path] [-n N] [-f]  where magpie's logs are, to send with a report: the app's (app.log), the service's; -n prints the app log's last N lines, -f follows it
  magpie gateway-key list|add <name> [--read-only]|rotate <id> [--key -]|remove <id>   manage the keys clients use to call a shared gateway
  magpie gateway-key limit <id> [list|off|reset [n]|remove <n>|[add] day|week|month|<N>d|<N>h|account --tokens N --cost USD --cache-reads --model openai/*]   a key's own limits, and what it used; --model counts only those models; account --account <provider>/<account> --window <name> follows that window, --stop-at 80 stops the key at 80% of it
  magpie gateway-key models <id> [all|none|<provider>/<model>|<provider>/* ...]   the models a key may use, every one unless it names some; none: MCP servers only
  magpie gateway-key accounts <id> [all|<provider>/<account>|<provider>/!<account>|@<group>|!@<group> ...]   the accounts a key may use, or keeps out
  magpie gateway-key groups [add <name> <account>...|set <group> <account>...|rename <group> <name>|remove <group>]   named account groups a key's accounts can name
  magpie gateway-key quotas <id> [on|off]   whether a key held to a budget, models or accounts is told the quotas of what it may use
  magpie gateway-key kinds <id> [all|chat]   whether a key's /v1/models lists its image, video, embedding and rerank models too
  magpie gateway-key levels <id> [<lowest> <highest>|any]   the thinking levels a key's requests go at, any for an open end; one above the highest goes at the highest, one below the lowest at the lowest
  magpie gateway-key concurrency <id> [<n>|off] [no-queue|queue]   at most n of a key's requests at once; the rest wait their turn, or with no-queue are turned away at once
  magpie gateway-key sessions <id> [<n>|off]   at most n of a key's conversations at once; a new one past them is turned away until one has been idle 30 minutes
  magpie gateway-key skydive <id> [<minutes>|off]   how many minutes a day a key's Skydive sessions may go on; a key with a token or cost limit has none until it is given some
  magpie gateway-key mcp <id> [all|none|<server>|<server>/<tool> ...]   the MCP servers and tools a key may use
  magpie gateway-key key-group <id> [<name>|none]   put a key in a group: the keys of a group share their models, accounts, MCP servers, limits and request settings, and each counts its own usage
  magpie gateway-key access <id> [read-only|full]   read-only: the key reads quotas and usage (GET /, /v1/magpie/quotas, /v1/magpie/usage) and uses no model, MCP server or write
  magpie gateway-key admin <id> [off|local|any]   let the key manage providers, accounts and gateway keys through /v1/magpie/admin/ (local: from this computer only)
  magpie gateway-key library <id> [off|local|any]   let the key write the Library's instructions and skills through /v1/magpie/admin/library/, and nothing else there
  magpie gateway-key memory <id> [on|off]   let the key's agents on other computers read and save Magpie Memory, and be given the Library's skills whatever models, accounts or budget it is held to
  magpie gateway-key usage <id> [on|off]   let the magpie on another computer that has the key show this computer's usage and routing: every request's time, model, tokens and cost, no text and no account names
  magpie gateway-key move <id> <place>   put a key at a place in the list (from 1), the order list and the app show them in
  magpie gateway-key issue --ttl 1h [--name n] [--models a,b] [--accounts a,b] [--tokens N] [--cost USD] [--read-only] [--from <id>] [--json]
                                         a short-lived key (1m to 30 days) that stops working by itself; --from holds it to a key that issues keys; prints the key
  magpie gateway-key issuer <id> [on|off]   let a key issue short-lived keys under itself (POST /v1/magpie/keys with it), each held to its models, accounts, limits and life
  magpie gateway-key oidc add --key <id> --repo owner/name [--ref refs/heads/main] [--environment name] [--claim name=value]… [--ttl 1h] [--issuer URL] [--audience aud]
                                         let a CI job's OIDC token (GitHub Actions by default) be traded for a key issued under <id> (POST /v1/magpie/keys/oidc); oidc list | remove <rule id>
  magpie mcp image                the image and video generation MCP server an agent is given from the library (stdio)
  magpie fast-tools mcp|session-start   what Antigravity's fast-tools plugin starts (magpie agy fasttools on): batched search, reads, edits and checks (stdio MCP), and the workspace snapshot hook
  magpie tools [<name>]           the tools magpie's MCP servers give agents (images, vision, web search, plugins'), with their parameters
  magpie tool <name> [--<param> <value>…] [<words>] [-o <file|folder>] [--json]   call one through the running magpie; an image or video it makes is saved
  magpie usage [today|7d|30d|all] tokens and cost per agent, model and subscription account (30d)
  magpie usage --csv [today|7d|30d|all]   every request as CSV: the model asked for, sent and served, tokens, cost, time, status, account
  magpie usage [--csv] [--agent <id>] [--key <gateway key>] [--model <id>] [--provider <id>] [--account <name>]   only the calls every filter given keeps
  magpie usage [--csv] --last <dur>|--days <n>   the same for a window ending now (24h, 90m, 1.5 days), not from a midnight
  magpie route <route id> [--json] [--accounts]
                                  why a request went where it did: who it could go to and in what order, each try and rest, where the time went
  magpie sessions [--model <m>] [--folder <f>] [--json]   the latest Claude Code, Codex, OpenCode and Pi sessions, with what each cost
  magpie sessions --days N|today|all [--model <m>] [--folder <f>] [--json]
                                  what every session spent, day by day, with the top models and folders (7 days)
  magpie sessions read [on|off all|<agent>…]   which agents' session history magpie may read (none until allowed)
  magpie sessions search <words…> [--agent <a>] [--days N|today|all] [--limit N] [--json]
                                  every agent's sessions that said those words, newest first, with where
  magpie sessions show <agent:id> [--find <words>] [--from N] [--max-chars N] [--full] [--json]
                                  one session's conversation as text, from where the words were said;
                                  --full gives each message whole (cut at 8000 characters otherwise)
  magpie quota [<provider>] [--json]  what is left of every subscription, plan and key balance
  magpie quota wait <provider|account> [--timeout <d>] [--quiet]
                                  block until that subscription (any of its accounts) or account has allowance again
  magpie quota history [<provider|account>] [--days N] [--json]
                                  each window's readings over time, kept 45 days
  magpie statusline [<provider|account>]   one line for Claude Code's status line: the session's model and each account's windows
  magpie sync                     refresh the model catalog and vendor model lists
  magpie agents                   list every supported agent
  magpie agents uninstall <agent> [--sessions] [--yes]
                                  uninstall an agent's CLI with the package manager that installed it
  magpie agent sync <agent> [--profile <name>]
                                  bring magpie's models in one agent's config up to date now (a MiniMax Code profile's too)
  magpie agent config <agent> --gateway <url> (--key-env <NAME>|--key <key>|-) [--model <m>] [--models <a,b>] [--version <v>] [--json]
                                  an agent's config files for a computer magpie isn't on (codex, claude, opencode, dsh),
                                  printed with their paths under its HOME; nothing is written here
  magpie settings [list|get <key>|set <key> <value>|reset <key>] [--json]
                                  every setting the window's Settings page saves, read and set as it saves them (magpie settings help)
  magpie update [check] [--proxy <url>] [--mirror <prefix>] [--addr host:port] [--force]
                                  install the newest release (check: only say if there is one); the running
                                  magpie is restarted into it, found by --addr, MAGPIE_ADDR or the address it
                                  wrote down (a service started with MAGPIE_ADDR needs none of them); a restart waits at most 10
                                  minutes for requests in flight, --force restarts at once; --proxy: an
                                  http(s):// or socks5:// proxy for it; --mirror: a GitHub download mirror put
                                  before the github.com URL (none unless given; still checked against usemagpie.ai's SHA-256)
  magpie update mirror [<prefix>|off]  the mirror every update, the app's own too, is downloaded through
  magpie update channel [stable|daily|every]  which versions updates offer: stable (one a week), daily (one
                                  a day that passed its tests), an urgent one at once on both, or every
                                  version as it comes out (the default)
  magpie update auto [on|off] [download|notify] [30m|1h|6h|24h]
                                  whether the app looks for updates by itself, how often (6h), and whether
                                  it downloads one at once or only says it is out (notify: for metered networks)
  magpie licenses                 the third-party notices of what magpie is built with

agents: claude (cc), codex, gemini, opencode (oc), mimocode, deveco, pi, goose, cursor, zed, copilot, crush, aside
`

var (
	bold  = lipgloss.NewStyle().Bold(true)
	muted = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#8B8F98", Dark: "#7C8290"})
	faint = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#C4C7CE", Dark: "#4A4F5A"})
	green = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#0F9D58", Dark: "#7EE2A8"})
)

// Main runs magpie with os.Args, at the version the build was stamped with.
func Main(v string) {
	version, catalog.Build = v, v
	// before anything is started: what it starts inherits its environment
	if err := ownenv.Take(); err != nil {
		for _, line := range strings.Split(err.Error(), "\n") {
			fmt.Fprintln(os.Stderr, "magpie:", termsafe.Text(line))
		}
		os.Exit(1)
	}
	log.SetOutput(applog.Stderr())
	// before anything looks a name up: on Android, Go's resolver finds no
	// resolv.conf and asks this machine's port 53, where nothing answers
	// (#2872)
	androiddns.Install()
	if coderun.Helping() {
		// internal: a run_code script, in a process of its own; it reads
		// and writes no file of magpie's
		os.Exit(coderun.Main())
	}
	if len(os.Args) > 1 && os.Args[1] == skydive.EngineCommand {
		// internal: the engine of a Skydive session, which the app starts
		// (skydive.Client). It needs none of magpie's files or settings
		os.Exit(skydive.Main())
	}
	if len(os.Args) > 1 && os.Args[1] == guard.OpenCommand {
		// internal: opens the masking model's CoreML program for the first
		// time and ends, so what CoreML keeps of compiling it isn't kept by
		// the magpie that started it. It reads the program alone
		os.Exit(guard.OpenMain(os.Args[2:]))
	}
	guard.OpenWith, _ = os.Executable()
	if len(os.Args) > 1 && os.Args[1] == tuihelper.Command {
		// internal: a plugin's terminal for an agent's interactive mode. It
		// runs before magpie reads its environment: the plugin starts it
		// with the agent's HOME (an account's own), where magpie has no
		// folders and makes none
		if err := tuihelper.Run(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "magpie:", termsafe.Text(err.Error()))
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == tuitools.Command {
		// internal: the tool server an agent a plugin drives starts (the
		// MCP server tui-helper names). Like the helper, it runs with the
		// agent's HOME, where magpie makes nothing
		if err := tuitools.RunMCP(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "magpie:", termsafe.Text(err.Error()))
			os.Exit(1)
		}
		os.Exit(0)
	}
	// before anything reads or writes a file: no home, or a relative one,
	// would put the agents' configs and magpie's keys under the working
	// folder. What needs no file still answers (magpie version in a
	// container or a script without HOME): run makes magpie's folders first.
	ignored, err := appdir.CheckEnv()
	if err != nil {
		if len(os.Args) > 1 {
			switch os.Args[1] {
			case "-v", "--version", "version":
				fmt.Println("magpie", version)
				return
			case "-h", "--help", "help":
				fmt.Print(mainUsage())
				return
			case "licenses":
				fmt.Print(notices.Text)
				return
			}
		}
		fmt.Fprintln(os.Stderr, "magpie:", err)
		os.Exit(1)
	}
	// moved to a disk that isn't connected: never an empty magpie in its place
	unreachableStop(os.Args[1:])
	slices.Sort(ignored)
	for _, v := range ignored {
		fmt.Fprintf(os.Stderr, "magpie: ignoring %s: not an absolute path (the programs magpie starts still get it)\n", v)
	}
	if provider.TookOpenedURL(os.Args[1:]) {
		// Claude Code, signing in for magpie, handed over the page to open
		return
	}
	endProbesOnSignal()
	gateway.Version = version
	plugin.MagpieVersion = version
	netproxy.Install()
	update.GUI = hasGUI
	err = run(os.Args[1:])
	proc.EndProbes() // a CLI still being asked something isn't left to init
	sessions.Saved() // the session index kept, for the next run
	if err != nil {
		// a command with exit codes of its own (quota wait) says which
		code := 1
		var e exitError
		if errors.As(err, &e) {
			code = e.code
		}
		if msg := err.Error(); msg != "" {
			fmt.Fprintln(os.Stderr, "magpie:", termsafe.Text(msg))
		}
		exit(code)
	}
	exit(0)
}

// exit ends magpie with code, every plugin host it started ended and
// waited for first: a host whose stdin closes leaves only once its calls
// are answered, and one still asking a browser-backed plugin for its
// models outlived the command that started it, its Chrome profiles held
// (#7146).
func exit(code int) {
	endHosts()
	provider.FlushQuotaHistory()                    // readings a command noted, not yet written
	provider.FlushServed()                          // and the answers a gateway it ran noted
	provider.FlushClientShapes()                    // and the headers its agents' requests went with
	applog.Ended(fmt.Sprintf("exit code %d", code)) // the app's run, when this is one
	endProcess(code)
}

// runTUI runs the TUI, which quits on Ctrl+C and SIGTERM itself once it
// has started; it asks CLIs first, and a signal then ends those.
func runTUI() error {
	// the terminal closing (SIGHUP) drains the gateway it serves first
	defer stopGatewayOnSignal(tuiStop)()
	return tuiRun(ownSignals)
}

// tuiCmd: magpie tui [--gateway], --gateway being gateway mode
// (tui.Gateway) unless Settings say otherwise, as magpie web's.
func tuiCmd(args []string) error {
	for _, a := range args {
		if a != "--gateway" {
			return fmt.Errorf("magpie tui: unknown %q · magpie tui [--gateway]", a)
		}
		tui.Gateway.Store(true)
	}
	return runTUI()
}

// tuiRun is tui.Run; a var so tests can stand in for it.
var tuiRun = tui.Run

// tuiStop is tui.StopGateway; a var so tests can stand in for it.
var tuiStop = tui.StopGateway

// syncAgentsOnChange sets what a catalog change (a provider or group
// saved, a vendor's list fetched anew) does: the model lists agents keep
// in files of their own are brought up to date behind the save, which
// answers without waiting for every agent's files to be written (on
// Windows, half a second for each one another program holds open).
func syncAgentsOnChange() { catalog.Changed = agent.SyncCatalogSoon }

// startUp brings the files magpie and its agents keep up to what this
// magpie reads, before a command that may read them; a var so a test can
// tell it ran.
var startUp = func() {
	// started by an update, the magpie it replaces goes first: the moves
	// below write the files it may still be writing
	update.AwaitPredecessor()
	makeDirs()
	settings.Migrate()
	// every built-in plugin starts on (plugins.yml), on a new install too
	if _, err := pluginrt.Settle(); err != nil {
		fmt.Fprintf(os.Stderr, "magpie: plugins.yml: %v\n", err)
	}
	// the config folder is there now, and the cache is made here, before
	// what first writes to it makes it one every account may open: no other
	// account may open either
	_ = os.MkdirAll(appdir.Cache(), 0o700)
	appdir.KeepPrivate()
	// nor put another program in this one's place
	update.KeepProgram()
	if _, err := pluginrt.Refresh(); err != nil {
		fmt.Fprintf(os.Stderr, "magpie: plugins.yml: %v\n", err)
	}
	// a vendor's keys saved a provider each ("NVIDIA #001"…) are one
	// provider with those keys, before anything lists them
	if _, err := provider.FoldCopies(); err != nil {
		fmt.Fprintf(os.Stderr, "magpie: providers.json: %v\n", err)
	}
	// what was picked by a provider's id before it was renamed or folded
	// names it by the one it has now (#8934)
	if err := provider.HealRenamed(); err != nil {
		fmt.Fprintf(os.Stderr, "magpie: renamed providers: %v\n", err)
	}
	// Settings' search fetch, which turned DeepSeek's native web tools on
	// before they had a switch of their own, turns that switch on once
	// (#9689)
	if _, err := provider.CarryNativeFetch(); err != nil {
		fmt.Fprintf(os.Stderr, "magpie: DeepSeek web fetch: %v\n", err)
	}
	// the providers and settings read once for every agent's fields, which
	// the moves below look at (a write among them reads them again)
	release := provider.Hold()
	agent.StartMoves(version, opening)
	release()
}

// opening is whether this magpie opens the app (opensApp), whose window
// the agents' moves needn't hold up (agent.StartMoves).
var opening bool

// opensApp is whether magpie run with args opens the app, with its window
// or in the tray.
func opensApp(args []string) bool {
	if !hasGUI {
		return false
	}
	if len(args) == 0 || strings.HasPrefix(strings.ToLower(args[0]), "magpie:") {
		return true
	}
	switch args[0] {
	case "tray", "app", "gui", "panel", "-Embedding":
		return true
	}
	return false
}

// servesPages is whether magpie run with args serves plugins' pages,
// and so runs the services they talk to (plugin.ServePages): the app,
// tray, web, serve and the TUI do; a command that does its work and
// ends doesn't.
func servesPages(args []string) bool {
	if len(args) == 0 {
		return true
	}
	if strings.HasPrefix(strings.ToLower(args[0]), "magpie:") {
		return hasGUI
	}
	switch args[0] {
	case "tui", "web", "serve", "tray", "app", "gui", "panel", "-Embedding":
		return true
	}
	return false
}

func run(args []string) error {
	// a command that saved a provider or a group ends with the agents'
	// files written, which its save no longer waits for; and a test's run
	// leaves catalog.Changed as it found it
	was := catalog.Changed
	// a command that does its work and ends asks no plugin for its list
	// in the background: that ask started a plugin host the command left
	// behind as it exited, beside the running gateway's (#7146)
	listed := plugin.ListInBackground(servesPages(args))
	// nor does it leave a new catalog's prices to be asked behind it
	aside := stats.PricesAside(servesPages(args))
	defer func() {
		agent.SyncCatalogSettled()
		// nor does it end while a plugin is being taken out of an agent's
		// own plugins, or put there, behind it (library.Settled)
		if !servesPages(args) {
			for _, p := range library.Settled() {
				fmt.Fprintln(os.Stderr, amber.Render("!"), p.Agent, muted.Render(p.What+":"), p.Error)
			}
		}
		catalog.Changed = was
		plugin.ListInBackground(listed)
		stats.PricesAside(aside)
	}()
	// claude-magpie (claude_launch_cli.go): every argument after run is
	// claude's, --help too
	if ok, err := claudeLaunchCmd(args); ok {
		return err
	}
	// what a shell's agy, or another agent's function, runs
	// (start_cli.go): every argument after run is the agent's, --help
	// too, and nothing is moved or started first
	if ok, err := startCmd(args); ok {
		return err
	}
	// Claude Magpie.app (claude_desktop_launch_cli.go), --help too
	if ok, err := claudeDesktopLaunchCmd(args); ok {
		return err
	}
	// before anything is read, moved or started: --help on any command
	// prints its usage and does nothing else
	if helpAsked(args) {
		fmt.Println(strings.TrimRight(helpFor(args), "\n"))
		return nil
	}
	// nor is a flag no command takes ever read as a name, a key or a
	// model: `magpie gateway-key add --readonly` made a full-access key
	// named "--readonly" (#8932)
	if f := strayFlag(args); f != "" {
		return fmt.Errorf("unknown flag %s: nothing was changed\n\n%s", f, strings.TrimRight(helpFor(args), "\n"))
	}
	// nor is anything for the version or the notices: startUp read the
	// providers, which started a plugin host beside the running gateway's
	// (#7146)
	if len(args) > 0 {
		switch args[0] {
		case "-v", "--version", "version":
			fmt.Println("magpie", version)
			return nil
		case "help":
			fmt.Print(mainUsage())
			return nil
		case "licenses":
			fmt.Print(notices.Text)
			return nil
		}
	}
	// a ccswitch:// link an older magpie's claim on CC Switch's scheme
	// handed over (Windows, Linux): CC Switch opens it and has its scheme
	// back (ccswitchlink), and nothing here is read, moved or started
	if len(args) > 0 && ccswitchlink.Is(args[0]) {
		return ccswitchlink.Forward(args[0])
	}
	if len(args) > 0 && args[0] == "healthcheck" {
		return healthcheck(args[1:]) // every few seconds in a container: nothing else
	}
	if len(args) > 0 && args[0] == "heap" {
		// the running magpie's heap profile: asks it, and moves nothing here
		return heapCmd(args[1:])
	}
	if len(args) > 0 && args[0] == "mtls" {
		// magpie's CA and the client certificates it issued: nothing
		// else is read or moved
		return mtlsCmd(args[1:])
	}
	if len(args) > 0 && args[0] == "lan" {
		// Share on local network: the setting, which the serving gateway
		// follows, nothing else
		return lanCmd(args[1:])
	}
	if len(args) > 0 && args[0] == "https" {
		// HTTPS: the setting, the certificate, magpie's CA and this
		// computer's trust of its local CA (behind the system's prompt),
		// nothing else
		return httpsCmd(args[1:])
	}
	if len(args) > 0 && args[0] == "cpu" {
		// the running magpie's CPU profile: asks it, and moves nothing here
		return cpuCmd(args[1:])
	}
	if len(args) > 0 && args[0] == "goroutines" {
		// the running magpie's goroutines: asks it, and moves nothing here
		return goroutinesCmd(args[1:])
	}
	if len(args) > 0 && args[0] == "doctor" {
		// what the running magpie finds of its own setup: asks it, and
		// changes no file
		return doctorCmd(args[1:])
	}
	if len(args) > 0 && (args[0] == "log" || args[0] == "logs") {
		// where magpie's logs are, and the app log's last lines: reads
		// files, and moves nothing
		return logCmd(args[1:])
	}
	if len(args) == 2 && args[0] == agent.DryRunArg {
		// an agent disconnected on a copy of its files under a temporary
		// home, for the Agents page to show what disconnecting changes
		// (agent.DisconnectPreview)
		return agent.DryRun(args[1])
	}
	if len(args) > 1 && (args[0] == "accounts" || args[0] == "account") && args[1] == "discovery" {
		return accountsDiscoveryCmd(args[2:])
	}
	// what an agent starts for each session or message talks to the
	// running gateway and nothing else: the moves below list every
	// provider and account, which starts the plugin host and asks claude,
	// cursor-agent and devin who is signed in — five processes and a
	// Claude /usage for each Claude Code session's image MCP (#3318)
	if len(args) > 0 {
		switch args[0] {
		case "mcp":
			// One P: an MCP server an agent starts relays its lines to the
			// gateway and waits on it, not on a core. Each agent session
			// starts five or more, and on a P a core (GOMAXPROCS's
			// default) each kept idle Ps' threads: on a test Mac with 18
			// cores an idle one ran 13-15 threads and 18-19 MB of
			// footprint, on one P 6-7 threads and 16 MB.
			runtime.GOMAXPROCS(1)
			if len(args) > 1 && args[1] == "browser" {
				return browsermcp.Run(args[2:])
			}
			if len(args) > 1 && args[1] == "search" {
				return browsermcp.RunSearch(args[2:])
			}
			if len(args) > 1 && args[1] == "vision" {
				return browsermcp.RunVision(args[2:])
			}
			if len(args) > 1 && args[1] == "memory" {
				return browsermcp.RunMemory(args[2:])
			}
			if len(args) > 1 && args[1] == "sessions" {
				return browsermcp.RunSessions(args[2:])
			}
			if len(args) > 1 && args[1] == "artifacts" {
				return browsermcp.RunArtifacts(args[2:])
			}
			if len(args) > 1 && args[1] == "settings" {
				return browsermcp.RunSettings(args[2:])
			}
			if len(args) > 1 && args[1] == "mailbox" {
				return browsermcp.RunMailbox(args[2:])
			}
			if len(args) > 1 && args[1] == "hub" {
				return browsermcp.RunHub(args[2:])
			}
			return imagemcp.Run(args[1:])
		case "fast-tools": // what Antigravity's fast-tools plugin starts: its MCP server and SessionStart hook
			return fasttools.Run(args[1:])
		case "claude-mcp-helper": // internal: stdio MCP subprocess spawned by Claude Code
			return tuitools.RunMCP(args[1:])
		case claudetui.Command: // internal: Claude Code's interactive mode for the bridge
			// it ends its Claude Code and removes its files on SIGINT,
			// SIGTERM and SIGHUP itself: magpie dying of the signal first
			// left them behind
			leaveSignals()
			return claudetui.Run(args[1:])
		case claudetui.StatusCommand: // internal: the status line of the bridge's Claude Code
			return claudetui.RunStatus(args[1:])
		case "statusline":
			return statuslineCmd(args)
		case "tools":
			return toolsCmd(args[1:])
		case "tool":
			return toolCmd(args[1:])
		case codexrelay.Command: // internal: what a quitting magpie leaves for Codex's open threads
			return codexrelay.Main(args[1:], gateway.CodexRelay())
		case "data": // where magpie's files are, and moving them: before anything is made in them
			return dataCmd(args[1:])
		case "uninstall":
			// what the app starts as it quits from Settings › Uninstall
			// magpie: nothing is made again before its folders go
			if len(args) > 1 && args[1] == "--data-after" {
				return uninstallData(args[2:])
			}
		}
	}
	// magpie serve beside another magpie serving the gateway (the app, a
	// service, the copy an update left) waits for the port before it moves
	// or starts anything, rather than doing it all to fail to bind (#4938)
	if len(args) > 0 && args[0] == "serve" && plainServe(args[1:]) {
		from := serveProgram()
		awaitGatewayFree(gatewayFreeEvery)
		if from.updatedWaiting() {
			return nil
		}
	}
	// a command that serves no pages starts a plugin host beside the
	// app's, whose page services it leaves to the app (#5187)
	plugin.ServePages(servesPages(args))
	// the app started again to move magpie's folders (Settings › General)
	if servesPages(args) {
		movePending()
	}
	opening = opensApp(args)
	startUp()
	// a provider added, edited or removed, or a list fetched anew, reaches
	// the model lists agents keep in files of their own, behind the save
	// that changed it (agent.SyncCatalogSoon)
	syncAgentsOnChange()
	// a model Claude Code names that magpie doesn't serve goes to the one
	// it is set to use for that tier
	gateway.StandIn = agent.StandIn
	// Claude Desktop's inferenceModels brought up to what the gateway
	// serves as Desktop starts, and when its menu named a model magpie
	// serves no more (fishstar on Discord)
	gateway.DesktopListCheck = agent.SyncCatalogSoon
	// and, while Desktop's profile lists its models, each one's row in
	// /v1/models by the name Desktop looks it up by (lixiaoshuang15 on X)
	gateway.DesktopListApplied = agent.DesktopListApplied
	// a bare name an agent asks for goes to its own subscription, unless
	// magpie set the agent to the group magpie found by that name
	gateway.SetToGroup = agent.SetToGroup
	// and its auto mode classifier, on a sonnet tier that follows a main
	// model /model has moved, to the model it moved to
	gateway.ClassifierStandIn = agent.ClassifierStandIn
	// the tiers themselves follow once settings.json has settled, with
	// magpie's window closed too (JackyFill on X)
	gateway.ClaudeCalled = agent.ClaudeCalled
	// and its Explore and Plan subagents, which inherit the lead's model
	// past CLAUDE_CODE_SUBAGENT_MODEL, to the model set for its subagents
	gateway.ClaudeSubagent = agent.ClaudeSubagent
	// a Codex that reaches magpie for account failover alone is handed
	// only its own models (#1385)
	gateway.CodexOwnOnly = agent.CodexOwnOnly
	// what magpie doctor asks this one of the agents set to it
	gateway.DoctorAgents, gateway.DoctorAgentModels = agent.Doctor, agent.DoctorModels
	// a Claude Code or Claude Desktop whose user turned its tool search
	// off is given the router's tools on demand (#7349)
	gateway.HubSearchOff = agent.HubSearchOff
	// and an OpenCode 2, whose code mode searches its MCP tools, every
	// tool whole (#6200)
	gateway.HubFindsFrom = agent.HubFindsFrom
	// what magpie writes into an agent's TOML, YAML or dotenv config says
	// so in a comment, for whoever reads it once magpie is gone
	agent.MarkWritten()
	// the Codex app's titles, descriptions and summaries, which it asks
	// for on a model of its own, on the model of magpie's picked beside
	// its ChatGPT sign-in rather than on that account (atom_Ray on X)
	gateway.CodexSideModel = agent.CodexSideModel
	gateway.CodexModelNow = agent.CodexModelNow
	gateway.CodexSideSet = agent.CodexSideSet
	// the list the Codex app reads from a file beside the ChatGPT sign-in,
	// its picker showing magpie's models only so (laddieyao on Discord),
	// written again when the backend's list changes
	agent.CodexDesktopList = gateway.CodexDesktopCatalog
	gateway.CodexDesktopChanged = agent.SyncCatalogSoon
	// the setup kept the same on every computer, by whichever serves
	gateway.WhileServing = append(gateway.WhileServing, davsync.Run)
	// and the setup backed up into a folder here by itself (jwaitq)
	gateway.WhileServing = append(gateway.WhileServing, backup.RunAuto)
	// and dsh's patch lists, which dsh reads live: a route left behind by
	// something else writing the file fails every session there until
	// magpie writes its own list again
	gateway.WhileServing = append(gateway.WhileServing, agent.KeepDshWired)
	// and an account stopped for a while used again once its time is up,
	// the agents on its models wired through magpie again
	gateway.WhileServing = append(gateway.WhileServing, func(ctx context.Context) {
		provider.KeepTimedOffWoken(ctx, agent.SyncCatalogSoon)
	})
	// and Cursor Private Inference's variables, which the Mac's launchd
	// forgets at a restart, for the gateway's address now, set only while
	// the version installed uses them
	gateway.WhileServing = append(gateway.WhileServing, agent.KeepCursorLocalEnv)
	// and magpie's models in OpenMausBot's engine, which OpenMausBot
	// writes back as it held them when an engine is changed in it
	gateway.WhileServing = append(gateway.WhileServing, agent.KeepOpenMausBotListed)
	// and Claude Science's daemon, which a restart of the computer ends,
	// started on the gateway again while it is connected
	gateway.WhileServing = append(gateway.WhileServing, agent.KeepClaudeScience)
	// and Claude Magpie.app made again when an older magpie made it: it
	// ran Desktop from the user's Claude.app, which then wouldn't open
	// beside it (baranwang on X)
	gateway.WhileServing = append(gateway.WhileServing, agent.KeepClaudeMagpieCurrent)
	// and the sessions Claude Desktop lists the same on and off magpie,
	// for a user who turned that on (#12126)
	gateway.WhileServing = append(gateway.WhileServing, agent.KeepDesktopSessions)
	// and every agent's own telemetry off while Settings › Privacy & Security says so,
	// an agent found since too
	gateway.WhileServing = append(gateway.WhileServing, agent.KeepTelemetryAllOff)
	// and the Claude Code magpie downloaded for a machine with none (a
	// server's, a container's), at Claude Code's newest release: its runs
	// turn its own updater off
	gateway.WhileServing = append(gateway.WhileServing, claudecode.KeepCurrent)
	// and the library's skills from GitHub and git repositories, fetched
	// again by themselves when that is switched on (0xYaCo on X)
	gateway.WhileServing = append(gateway.WhileServing, library.KeepSkillsCurrent)
	// and the newer versions of the routing groups the user keeps on
	// several computers, each set to take them (NG_shiyu on X)
	gateway.WhileServing = append(gateway.WhileServing, groupshare.KeepTaking)
	// and the request archive, when it is on, goes to the bucket sync is to
	gateway.ArchiveBucket = func() (gateway.Putter, bool) {
		if b, ok := davsync.SyncBucket(); ok {
			return b, true
		}
		return nil, false
	}
	// and kept there under its size, a bucket grown before that brought
	// under it once the gateway starts
	gateway.WhileServing = append(gateway.WhileServing, gateway.KeepBucketArchiveBounded)
	if len(args) == 0 {
		if hasGUI {
			return runOpened()
		}
		gateway.Serves = "tui"
		return runTUI()
	}
	// a magpie:// link the system handed over (Windows, Linux): the app
	// opens it for the user to confirm
	if strings.HasPrefix(strings.ToLower(args[0]), "magpie:") {
		if !hasGUI {
			return importCmd(args)
		}
		return runGUI(false, args[0])
	}
	// how this process was started, for the Routing page of another magpie on
	// this computer to name the one that serves the gateway (#2606)
	switch args[0] {
	case "tui", "web", "serve", "tray":
		gateway.Serves = args[0]
	case "app", "gui", "panel", "-Embedding":
		gateway.Serves = "app"
	}
	switch args[0] {
	case "tui":
		return tuiCmd(args[1:])
	case "web":
		return webCmd(args[1:])
	case "app", "gui":
		// `magpie gui settings`: the window on that tab, as a restart to
		// update from it comes back (update.RelaunchArgs)
		if len(args) > 1 {
			return runWindow(args[1])
		}
		return runGUI(true, "")
	case "tray":
		return runGUI(false, "")
	case "-Embedding":
		// Windows starting magpie for a click on one of its notifications
		// (a usage alert, #368) left in the Action Center after it quit:
		// the window, on the Usage page
		return runWindow("usage")
	case "panel":
		return runPanel()
	case "autostart":
		return autostartCmd(args[1:])
	case "daemon":
		return daemonCmd(args[1:])
	case "-h", "--help", "help":
		fmt.Print(mainUsage())
		return nil
	case "ls", "list":
		// in the order the app lists them; those hidden there come last, dimmed
		shown, hidden := settings.Arrange(settings.Load(), agent.Detected(), func(a *agent.Agent) string { return a.ID })
		return list(append(shown, hidden...), true, len(shown))
	case "agents":
		if len(args) > 1 && args[1] == "uninstall" {
			return agentUninstallCmd(args[2:])
		}
		if len(args) > 1 && args[1] == "sync" {
			return agentSyncCmd(args[2:])
		}
		if len(args) > 1 {
			return agentConfigCmd(args[1:])
		}
		return list(agent.All(), false, -1)
	case "agent":
		if len(args) > 1 && args[1] == "uninstall" {
			return agentUninstallCmd(args[2:])
		}
		if len(args) > 1 && args[1] == "sync" {
			return agentSyncCmd(args[2:])
		}
		return agentConfigCmd(args[1:])
	case "sync":
		return refreshLive(context.Background())
	case "save", "use", "rm", "rename", "profiles":
		return profiles(args)
	case "import":
		return importCmd(args[1:])
	case "providers":
		return providers()
	case "presets":
		return presets()
	case "provider":
		return providerCmd(args)
	case "models":
		return models(args[1:])
	case "model":
		return modelCmd(args[1:])
	case "visible":
		return visibleCmd(args[1:])
	case "search":
		return searchCmd(args[1:])
	case "groups":
		return groups()
	case "group":
		return groupCmd(args)
	case "serve":
		return serveCmd(args[1:])
	case "gateway-key":
		return gatewayKeys(args)
	case "accounts", "account":
		return accountsCmd(args)
	case "usage":
		return usageCmd(args)
	case "route":
		return routeCmd(args[1:])
	case "sessions":
		return sessionsCmd(args)
	case "artifacts", "artifact":
		return artifactsCmd(args)
	case "quota", "quotas":
		return quotaCmd(args)
	case "status":
		return statusCmd(args[1:])
	case "update":
		return updateCmd(args)
	case "library", "lib":
		return libraryCmd(args)
	case "backup":
		return backupCmd(args[1:])
	case "restore":
		return restoreCmd(args[1:])
	case "uninstall":
		// Windows' Installed apps: the app's window asks (shortcut.UninstallArgs)
		if hasGUI && slices.Equal(args, shortcut.UninstallArgs) {
			gateway.Serves = "app"
			return runUninstallWindow()
		}
		return uninstallCmd(args[1:])
	case "webdav", "dav":
		return webdavCmd(args[1:])
	case "plugin", "plugins":
		return pluginCmd(args)
	case "s3":
		return s3Cmd(args[1:])
	case "github":
		return githubCmd(args[1:])
	case "azure":
		return azureCmd(args[1:])
	case "drive", "gdrive":
		return driveCmd(args[1:])
	case "claude-code":
		return claudeCodeCmd(args[1:])
	case "settings":
		return settingsCmd(args[1:])
	}

	// the agent of a plugin that is gone (deleted on disk) is no agent
	// here, but what magpie stashed of its file puts it back (#3810)
	explicitDisconnect := len(args) == 2 && strings.EqualFold(args[1], "disconnect")
	if explicitDisconnect || (len(args) == 2 && strings.EqualFold(args[1], "default")) {
		if g, ok, err := agent.RestoreGone(args[0]); ok {
			return goneDefault(args[0], g, err)
		}
	}
	a, err := agent.Find(args[0])
	if err != nil {
		return err
	}
	// no agent form takes a flag: one is never set as a model or a value
	// (`magpie snow --verbose` would take magpie out of Snow, #1457)
	if f := flagArg(args[1:]); f != "" {
		return fmt.Errorf("unknown flag %s: nothing was changed\n\n%s", f, strings.TrimRight(agentHelp(a), "\n"))
	}
	if agentFastForm(a, args[1:]) {
		return agentFast(a, args[2:])
	}
	if explicitDisconnect {
		if len(a.Fields) == 0 && a.Import != nil {
			return fmt.Errorf("remove magpie in %s", a.Name)
		}
		if !a.Wired() {
			fmt.Printf("%s is already disconnected from magpie\n", a.Name)
			return nil
		}
		return disconnect(a)
	}
	if len(a.Fields) == 0 && a.Import != nil {
		// `magpie cindy`: it takes magpie through its own link, confirmed there
		if len(args) > 1 {
			link := a.Import()
			if link == "" {
				// Lody takes only a gateway on this computer's loopback
				return fmt.Errorf("%s takes magpie only at a loopback address, and the gateway is at %s: nothing was opened", a.Name, gateway.URL())
			}
			// handed over only when something here opens it, or nothing
			// opens and nothing says so (sungt, 10-29)
			openApp := func(u string) error { return appLink(u, func(u string) error { openInBrowser(u); return nil }) }
			handOver, added := openApp, false
			if a.ID == "lody" {
				// Lody on Linux is run with the link; on a server its own
				// command adds magpie (agent.OpenLody)
				handOver = func(u string) (err error) { added, err = agent.OpenLody(u, openApp); return err }
			}
			if err := handOver(link); err != nil {
				// it says what to do itself
				var lodyImport *agent.LodyImportError
				if errors.As(err, &lodyImport) {
					return err
				}
				return fmt.Errorf("%w. Open %s once or install it again, then run this again", err, a.Name)
			}
			if added {
				fmt.Println(green.Render("✓"), bold.Render(a.Name), muted.Render("has magpie now, added by its own command"))
				return nil
			}
			fmt.Println(green.Render("✓"), bold.Render(a.Name), muted.Render("opened to add magpie — confirm it there"))
			fmt.Println(muted.Render("  " + link))
			return nil
		}
	}
	switch len(args) {
	case 1:
		return list([]*agent.Agent{a}, true, -1)
	case 2:
		// default is magpie's word in any case, as an agent's name and a
		// field's are: magpie codex DEFAULT wrote model = "DEFAULT"
		if strings.EqualFold(args[1], "default") {
			if a.Wired() {
				return disconnect(a)
			}
			return set(a, a.Fields[0].Key, "")
		}
		// `magpie codex model`: a field's name alone asks what it is set to,
		// where it was set as the model (model = "model"). Claude Code's
		// opus is a model's name as well as a tier's, and stays the model
		if f := a.Field(args[1]); f != nil && !modelAlias(a, args[1]) {
			return showField(a, f)
		}
		// `magpie codex xhigh`: a bare value that belongs to a non-model field
		// (effort levels, for instance) is routed there; anything else is a model.
		if f := fieldForValue(a, args[1]); f != nil {
			return set(a, f.Key, args[1])
		}
		// a plain word that is no field, and no model in the agent's list,
		// is refused, not written as its model: `magpie codex provider`
		// wrote model = "provider" (#10923, JJasonSun). A model id of the
		// user's own has a digit, a dash or a slash (claude-opus-4-5,
		// deepseek-chat) and is still set; so is any word after the
		// field's name, magpie codex model <word>
		if m := a.Fields[0]; m.Key == "model" && plainWord(args[1]) && !modelAlias(a, args[1]) && !a.Offers(m.Key, args[1]) {
			return fmt.Errorf("%s is no field of %s's and no model in its list: nothing was changed\n  magpie models %s lists the models magpie gives it; magpie %s model %s sets it as the model anyway", args[1], a.Name, a.ID, a.ID, args[1])
		}
		return set(a, a.Fields[0].Key, args[1])
	case 3:
		value := args[2]
		if strings.EqualFold(value, "default") {
			value = ""
		}
		return set(a, args[1], value)
	}
	return fmt.Errorf("too many arguments\n\n%s", usage)
}

func set(a *agent.Agent, key, value string) error {
	f := a.Field(key)
	if f == nil {
		var keys []string
		for _, f := range a.Fields {
			keys = append(keys, f.Key)
		}
		return fmt.Errorf("%s has no field %q (fields: %s)", a.Name, key, strings.Join(keys, ", "))
	}
	// a field's name is no value: magpie codex subagent effort ran Codex's
	// subagents on a model called effort. Claude Code's opus is a model's
	// name as well as a tier's
	if g := a.Field(value); value != "" && g != nil && !modelAlias(a, value) {
		return fieldAsValue(a, f, g, value)
	}
	value, err := a.Spell(f.Key, value)
	if err != nil {
		return err
	}
	before := f.Get()
	wired := a.Wired()
	linked := agent.LinkedOf(a)
	// a magpie model picked on an agent not connected yet connects it
	// first, as the Agents page's picker does (#1900): the agent is wired
	// in, and Disconnect puts back what it had before
	if err := a.Pick(f.Key, value); err != nil {
		return err
	}
	// what the config reads now, not what was asked: an agent may name the
	// model under a provider of its own (OpenCode's magpie-relay/…), and a
	// value it had already is said to be so
	now := f.Get()
	shown := now
	if value == "" || now == "" {
		shown = muted.Render("default")
	}
	if now == before {
		shown += " " + muted.Render("(unchanged)")
	}
	fmt.Println(green.Render("✓"), bold.Render(a.Name), muted.Render(f.Label), shown)
	// a value that is the agent's own, not one of magpie's, takes magpie
	// out: said, as Disconnect is, with the way back (#2000: magpie claude
	// sonnet put Claude Code back on its DeepSeek endpoint, which refused
	// Sonnet, and only "✓ Claude Code model sonnet" was printed)
	if wired && now != "" && !a.Wired() {
		fmt.Println(muted.Render(fmt.Sprintf("  disconnected from magpie: %s is %s's own, sent to the endpoint it had before magpie; magpie %s <model> with one of magpie's models connects it again", now, a.Name, a.ID)))
	}
	// a setting in the agent's own file (Codex's account name, Desktop's
	// display name) is read at its next start, as the Agents page says;
	// the agent's Notice is about connecting it (Desktop's told a display
	// name set before a connect to sign in with Anthropic again)
	if f.Own && f.Setting != nil && f.Setting.File != "" {
		fmt.Println(muted.Render("  ↻ takes effect when " + a.Name + " next starts"))
	} else if a.Notice != nil && (!f.Live || !wired && a.Wired()) {
		if n := a.Notice(); n != "" {
			fmt.Println(muted.Render("  ↻ " + n))
		}
	}
	// Paseo connected while its Claude Code isn't: its menu's models
	// answer /login (agent.MenuNotOn, BoYanZh on Discord)
	if id := agent.MenuOfHere(a); id != "" {
		if b, err := agent.Find(id); err == nil {
			if said := agent.MenuNotOnSaid(a, []*agent.Agent{b}); said != "" {
				fmt.Println(muted.Render("  " + said + " (magpie " + id + " <model> connects it)"))
			}
		}
	}
	saidLinked(linked)
	return nil
}

// modelAlias says whether a word names the agent's model, in any case,
// though a field goes by it too: Claude Code's opus, a tier's name as well
func modelAlias(a *agent.Agent, w string) bool {
	return slices.ContainsFunc(a.ModelAliases, func(m string) bool { return strings.EqualFold(m, w) })
}

// fieldAsValue refuses field g's name given as field f's value, for what
// was meant: two words that are one field's label (magpie codex subagent
// effort), a switch, which is turned on (Claude Code's ultracode), or the
// field, which its name alone shows.
func fieldAsValue(a *agent.Agent, f, g *agent.Field, value string) error {
	for _, name := range []string{f.Key + " " + value, f.Key + "_" + value} {
		if h := a.Field(name); h != nil {
			return fmt.Errorf("%q is one field of %s's: magpie %s %s shows it", h.Label, a.Name, a.ID, h.Key)
		}
	}
	if g.Options != nil {
		if o := g.Options(a.Values()); len(o) == 1 && o[0].Value == "on" {
			return fmt.Errorf("%q is a switch of %s's, not a value for its %s: magpie %s %s on", value, a.Name, f.Label, a.ID, g.Key)
		}
	}
	return fmt.Errorf("%q is a field of %s's, not a value for its %s: magpie %s %s shows it", value, a.Name, f.Label, a.ID, g.Key)
}

// showField is `magpie <agent> <field>`: what the field is set to, as set
// prints it
func showField(a *agent.Agent, f *agent.Field) error {
	v := f.Get()
	if v == "" {
		v = muted.Render("default")
	}
	fmt.Println(bold.Render(a.Name), muted.Render(f.Label), v)
	return nil
}

// disconnect is `magpie <agent> default` on an agent magpie is wired into:
// the Agents page's Disconnect, which puts back what the user had before
// magpie — Claude Code's own model, its endpoint — where a field's default
// leaves the agent as installed (__jingling on X: magpie claude default
// took the model they had set away with magpie's)
func disconnect(a *agent.Agent) error {
	before := a.Values()
	linked := agent.LinkedOf(a)
	if err := a.Leave(); err != nil {
		return err
	}
	now := a.Values()
	for _, f := range a.Fields {
		if before[f.Key] == now[f.Key] {
			continue
		}
		shown := now[f.Key]
		if shown == "" {
			shown = muted.Render("default")
		}
		fmt.Println(green.Render("✓"), bold.Render(a.Name), muted.Render(f.Label), shown)
	}
	fmt.Println(muted.Render("  disconnected from magpie, back to what it had before"))
	if a.Notice != nil {
		if n := a.Notice(); n != "" {
			fmt.Println(muted.Render("  ↻ " + n))
		}
	}
	saidLinked(linked)
	return nil
}

// saidLinked prints what a change switched in the agents linked to the
// one changed (agent.Linked: Orca with the Codex it runs), so neither
// moves unsaid (eerttreeeert on X)
func saidLinked(l agent.Linked) {
	if said := l.Said(); said != "" {
		fmt.Println(muted.Render("  ↻ " + said))
	}
}

// goneDefault says what `magpie <id> default` did for the agent of a
// plugin that is gone.
func goneDefault(id string, g agent.Gone, err error) error {
	for _, p := range g.Put {
		fmt.Println(green.Render("✓"), bold.Render(id), muted.Render(p))
	}
	for _, p := range g.Off {
		fmt.Println(green.Render("✓"), bold.Render(id), muted.Render(p+": magpie was out of it already"))
	}
	if len(g.Put) > 0 {
		fmt.Println(muted.Render("  its plugin is gone; disconnected from magpie, back to what it had before"))
	}
	if g.PluginOff != "" {
		fmt.Println(green.Render("✓"), bold.Render(g.PluginOff), muted.Render("is not on magpie: its plugin is off, and magpie put back what it had when the plugin was turned off"))
	}
	if err != nil {
		return fmt.Errorf("%s's plugin is gone, and magpie couldn't put its config back: %w", id, err)
	}
	return nil
}

// plainWord says w is letters alone, as a command or a field is named
// and a model's id rarely is (Claude Code's opus is an alias of its model).
func plainWord(w string) bool {
	return w != "" && !strings.ContainsFunc(w, func(r rune) bool { return !unicode.IsLetter(r) })
}

func fieldForValue(a *agent.Agent, v string) *agent.Field {
	vals := a.Values()
	// the agent's suffix after a model (omp's ":max") aside: a role on the
	// same model at that level offers it as typed, and would take it. A list
	// of models no picker offers: it is for the model
	if a.SplitSuffix != nil {
		m, _, one := a.SplitSuffix(v)
		if !one {
			return nil
		}
		v = m
	}
	// a model stays with the model, even where other fields offer it too
	// (Claude Code's opus/sonnet/haiku/fable)
	for _, o := range a.Fields[0].Options(vals) {
		if o.Value == v {
			return nil
		}
	}
	for i := 1; i < len(a.Fields); i++ {
		if a.Fields[i].Options == nil {
			continue
		}
		for _, o := range a.Fields[i].Options(vals) {
			if o.Value == v {
				return &a.Fields[i]
			}
		}
	}
	return nil
}

// list prints the agents; those from dimFrom on (when not -1) are the ones
// hidden in the app, and are dimmed.
func list(agents []*agent.Agent, detectedOnly bool, dimFrom int) error {
	if len(agents) == 0 {
		return fmt.Errorf("no agents on this computer · an agent on another computer connects with magpie agent config <agent> --gateway <url> --key-env <NAME>")
	}
	type row struct{ name, vals, path string }
	var rows []row
	nameW, valW := 0, 0
	for i, a := range agents {
		r := row{name: a.Name, path: tilde(a.Path)}
		if !detectedOnly && !a.Detected() {
			r.name = faint.Render(a.Name)
			r.vals = faint.Render("not detected")
			r.path = ""
		} else if a.CLIMissing() {
			// its folder left by an uninstall (#2173): what it holds is
			// read by nothing
			r.name = faint.Render(a.Name)
			r.vals = faint.Render("CLI not found")
		} else {
			vals := a.Values()
			dim := dimFrom >= 0 && i >= dimFrom
			label, value := muted, lipgloss.NewStyle()
			if dim {
				label, value = faint, faint
			}
			var parts []string
			for _, f := range a.Fields {
				v := vals[f.Key]
				if v == "" && f.Quiet {
					continue
				}
				if v == "" {
					v = faint.Render("—")
				} else {
					v = value.Render(v)
				}
				if f.Label == "model" {
					parts = append(parts, v)
				} else {
					parts = append(parts, label.Render(f.Label)+" "+v)
				}
			}
			r.name = bold.Render(a.Name)
			if dim {
				r.name = faint.Render(a.Name) + " " + faint.Render("hidden")
			}
			r.vals = strings.Join(parts, label.Render("  ·  "))
			// through magpie for account failover while not connected (#1385)
			// and on magpie through another app's gateway (agent.ThroughSaid)
			said := a.FailoverSaid()
			if said == "" {
				said = a.ThroughSaid()
			}
			// Paseo's Claude Code not on magpie: its menu's models answer
			// /login (agent.MenuNotOn, BoYanZh on Discord)
			if said == "" {
				said = agent.MenuNotOnSaid(a, agents)
			}
			if said != "" {
				r.vals += label.Render("  ·  " + said)
			}
			if a.Import != nil {
				// unknown reads as not added here: the line only offers the
				// command, never says magpie is missing
				added := false
				if a.Added != nil {
					added, _ = a.Added()
				}
				if added {
					r.vals = value.Render("magpie added")
				} else {
					r.vals = label.Render("magpie "+a.ID+" add") + faint.Render("  to add magpie")
				}
			}
		}
		nameW = max(nameW, lipgloss.Width(r.name))
		valW = max(valW, lipgloss.Width(r.vals))
		rows = append(rows, r)
	}
	for _, r := range rows {
		fmt.Printf("  %s  %s  %s\n", pad(r.name, nameW), pad(r.vals, valW), faint.Render(r.path))
	}
	return nil
}

func tilde(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home) {
		return "~" + p[len(home):]
	}
	return p
}

func profiles(args []string) error {
	switch args[0] {
	case "profiles":
		ps, err := profile.Load()
		if err != nil {
			return err
		}
		if len(ps) == 0 {
			fmt.Println(muted.Render("no profiles yet · magpie save <name>"))
			return nil
		}
		detected := agent.Detected()
		for _, n := range profile.Names(ps) {
			// ✓ the one the setup is now (superhtoooth on X)
			mark := " "
			if profile.InUse(ps[n], detected, nil) {
				mark = green.Render("✓")
			}
			fmt.Printf("%s %s  %s\n", mark, bold.Render(n), muted.Render(profile.LongSummary(ps[n])))
		}
		return nil
	case "save":
		if len(args) != 2 || strings.HasPrefix(args[1], "-") {
			return fmt.Errorf("usage: magpie save <name>")
		}
		p, err := profile.Snapshot()
		if err != nil {
			return err
		}
		if err := profile.Save(args[1], p); err != nil {
			return err
		}
		fmt.Println(green.Render("✓"), "saved profile", bold.Render(args[1]))
		if p.Library != nil {
			fmt.Println(" ", muted.Render("with the "+p.Library.Summary()))
		}
		return nil
	case "use":
		if len(args) < 2 {
			return fmt.Errorf("usage: magpie use <name>")
		}
		ps, err := profile.Load()
		if err != nil {
			return err
		}
		p, ok := ps[args[1]]
		if !ok {
			return fmt.Errorf("no profile named %q", args[1])
		}
		a, err := profile.Apply(p)
		if err != nil {
			return err
		}
		fmt.Println(green.Render("✓"), "applied", bold.Render(args[1]), muted.Render(fmt.Sprintf("(%d changed)", a.Changed)))
		for _, line := range profile.Report(a) {
			fmt.Println(" ", muted.Render(line))
		}
		return nil
	case "rm":
		if len(args) < 2 {
			return fmt.Errorf("usage: magpie rm <name>")
		}
		if err := profile.Delete(args[1]); err != nil {
			return err
		}
		fmt.Println(green.Render("✓"), "deleted profile", bold.Render(args[1]))
		return nil
	case "rename":
		// a flag is never taken for a name to write (magpie snow --help
		// wrote "--help" into a profile)
		if len(args) != 3 || strings.HasPrefix(args[2], "-") {
			return fmt.Errorf("usage: magpie rename <old> <new>")
		}
		if err := profile.Rename(args[1], args[2]); err != nil {
			return err
		}
		fmt.Println(green.Render("✓"), "renamed profile", bold.Render(args[1]), "to", bold.Render(args[2]))
		return nil
	}
	return nil
}

func pad(s string, w int) string {
	if n := w - lipgloss.Width(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}
