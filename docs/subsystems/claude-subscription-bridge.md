# Claude subscription bridge: turns across Claude Code runs

A Claude subscription's requests are answered by the local `claude` binary
(`internal/gateway/claude_subscription.go`, `serveClaudeSubscription`). This
page covers how a conversation's turns find the Claude Code process, or the
saved session, that had its last turn, and what a run leaves on disk. Tool
calls within a turn (`match`, `continueWith`) are only touched on where they
meet it.

## Which Claude Code runs

`claudeBinary` (and the sign-in's `claudeExecutable`) take
`claudecode.Find`: the machine's own `claude` (`claudecode.Own`), else the
one `magpie claude-code install` downloaded into
`<cache>/claude-code/<version>/` (`internal/claudecode`), else, on Windows,
one in WSL. The download is Anthropic's native build from
`downloads.claude.ai/claude-code-releases`, the "latest" channel, as
`claude.ai/install.sh` takes it: the release's `manifest.json` gives the
platform's SHA-256 and size, and a build that doesn't match both is not
kept. It is made for a machine without Claude Code, a server or a
container (Jorben on Discord): by `magpie claude-code install`, by yes to
`magpie accounts add claude`'s offer, by a Claude sign-in in the window
(`cliFor("claude")`, Kabubu01 on X), and, for an account that never ran
that sign-in, by `provider.FetchClaudeCode` (Alex on Discord, in Docker):
the window starts it when a Claude account is added by setup-token or
import, and `claudeToRun` when a run or an account's test finds no Claude
Code. That run is answered 503 with `claudeMissingSaid`, "magpie is
downloading…" or the download's failure; routing reads it as a full
room's (`claudeNoRoom`), so no Claude account rests and another provider
in a group answers. One download runs at a time (`claude_code_fetch.go`):
a sign-in waits for the one under way, and after one ends
`FetchClaudeCode` starts no other for `claudeCodeRetry` (10 minutes), so
a failing download isn't asked again for every request. It is not on PATH and stands
in for no agent. It doesn't update itself (every run magpie starts sets
`DISABLE_AUTOUPDATER`), so the serving magpie keeps it current
(`claudecode.KeepCurrent`, a `WhileServing` loop): a minute after it
starts and every six hours it asks for the latest release and downloads a
newer one, checked the same way. The version it replaced is removed on the
next look, not at once, as a run being started may hold its path;
`magpie claude-code install` removes it at once. It does nothing when
magpie downloaded none, when the machine has its own `claude`, or when
`DISABLE_AUTOUPDATER` is set for magpie (alextjy on Discord: a container's
download stayed at its first version across image updates). A failed look
keeps the download as it is and is logged. `KeepCurrent`'s look and a
download for an account just added can fall in the same minute, and both
put the same release in place of one that doesn't load the tap: installs
in one process take turns (`claudecode.installing`), one whose version
is already in place takes it as it is, and each process writes its own
`claude.part-<pid>`, which `prune` leaves alone.

With "Download Claude Code automatically" off (Alex on Discord: a
desktop install should download nothing and leave nothing behind), magpie
downloads no Claude Code. It is on by default; the switch sits in the
Claude subscription's Advanced (`claudeDlField` in `claudeapart.js`,
`POST /api/settings/claude-code-download`) and in `magpie claude-code auto
on|off`, and is kept per computer as settings.json's
`claudeCodeNoDownload` (`settings.ClaudeCodeDownloadOff`; a settings file
that can't be read counts as off). Off, `claudecode.Find` returns the
user's own `claude` only, not a download kept from before; `install`
refuses with `claudecode.ErrDownloadOff` (asked again before the rename,
so a download under way when it was turned off isn't put in place);
`KeepCurrent` looks for nothing; `FetchClaudeCode` and the sign-in's
`missingCLI` start none. A run with no Claude Code is answered 503 with
"Claude Code is not installed" and the official install command
(`claudecode.Hint`, `InstallCommand`), routed like the download's 503, and
a sign-in fails at once with the same command. Turned off with a download
kept (`claudeCodeKept`), the switch offers "Delete downloaded Claude Code"
(`POST /api/claude-code/remove`, `claudecode.Remove`), which removes
`<cache>/claude-code` only, never a `claude` the user installed.

With Claude's accounts kept apart from Claude Code (`provider.ClaudeIsolated`,
#9811), no run is in the user's own `~/.claude`: every account, the first
in the order too, is run in its own `claude-accounts/<hash>` config
directory, as a saved account always is, and no `CLAUDE_CODE_OAUTH_TOKEN`
or proxy is taken from Claude Code's `settings.json`. The run settings the
bridge reads from that file (cache TTL, env) are still read
([providers and accounts](providers-accounts.md), *Accounts kept apart from
Claude Code*).

A saved account's directory says which sign-in it was made of
([claude_dir_mark.go](../../internal/provider/claude_dir_mark.go), #11245):
magpie writes `.magpie-sign-in` beside the sign-in it puts there, the same
mark as the saved login's `dirMark`, and each sign-in to the account, an
import, one carried in from another computer and another one found in Claude
Code's own store make a new mark. `readClaudeDirOf` reads a directory of
another mark as holding none, so a run still going on the old sign-in,
which empties or refreshes it once the account has been signed in to again,
neither marks the new one expired nor replaces it. A mark that can't be
read is unknown (`errClaudeDirUnread`), and a login saved before the mark
has none and trusts its directory. The sign-in is put there under Claude
Code's own refresh locks (`claudeRefreshLocksIn`); `claudeSavedDir` waits
for a refresh under way without holding `loginsMu`.

Each build magpie downloads is asked whether it loads the helper's tap
(`internal/claudecode/preload.go`): it is run with `--version` and
`BUN_OPTIONS=--preload <script>`, the script printing a word of its own
and exiting, so a build that loads it never starts. Claude Code 2.1.339
to 2.1.341 ignore `BUN_OPTIONS` (#9445), so with them every reply was
told whole once it ended (a remote user's first token went from 3.2s to
7.7s at the median and 20.1s at p90, the whole reply at once) and the
safeguards weren't set. A build that doesn't load it is listed in
`<cache>/claude-code/no-preload`, and `lastLoading` (2.1.337, the newest
that does) is downloaded in its place: by `KeepCurrent`, for a download
already on such a build or a newer release that is one, and by `Install`
(`magpie claude-code install`, the sign-in's offer). `Latest` names
`lastLoading` while the latest release is listed, so a listed release is
downloaded once, and `Downloaded` passes over a listed version while one
that loads the tap is there. A later release that loads it again is
taken as before. A probe that couldn't run, or took over 30s, changes
nothing. The machine's own Claude Code is not held back: it updates
itself, and one on 2.1.339 or later loads no tap (#9445). The runs
don't start it then (`claudecode.ForRuns`, `claudeFind`): when its
version, read where it is installed without running it, is newer than
`lastLoading` and the probe finds it doesn't load the tap, the version
is listed and the runs start magpie's download, while that one loads
it; `KeepCurrent` downloads `lastLoading` for such a machine with none
downloaded (`keepFor`). Without the tap, auto mode's review never came
back: Anthropic answers it in the stream's `message_delta`
(`safeguard_results`), the transcript's message doesn't carry it, and
Claude Code as the client, finding a reply with none, turned the
server's check off for the session ("Auto mode server: Disabled (no
result came back)", 時壹 on Discord; `TestClaudeTUIRealSafeguardResults`
with a real 2.1.337 and 2.1.347). The user's own interactive Claude Code
and the sign-in still run `Find`'s. With the download off, or an own
build whose version can't be read, the own one still runs, and replies
come whole with no review (Claude Code then classifies locally).

When the machine has more than one `claude` (`proc.FindTools`: every
folder of PATH, then where installers put it), `claudecode.Own` runs the
newest: an old npm install first on PATH and the one `claude update`
updated after it (zi_xiang5806 on X) ran 2.1.38, which has no
`auth login --claudeai`. The first is passed over only for one whose
version is known and newer; a version that can't be read is unknown, not
old. Each version is first read where it is installed, running nothing
(`installedVersion`: npm's package.json, the native installer's
`versions/<version>`, Homebrew's `Caskroom/claude-code/<version>`). Only
when one is known that way is another asked with `--version`
(`VersionOf`, kept per file until it changes, an unreadable one for a
minute); with none known, or one `claude`, nothing is run, so a script
named `claude` (a test's fake) is never run for its version. The
Agents page still shows the first on PATH, the one a terminal runs. A
sign-in whose Claude Code says "unknown option" or "unknown command" says
it is too old, with its version and path, and how to update it
(`claudeTooOld`).

### A model served to newer Claude Codes only (`claude_newer.go`)

Anthropic can refuse a request as made by too old a Claude Code: a 400
with the code `claude_code_version_too_old`, for a model ("Claude Code
2.1.219 does not support this model; version 2.1.255 or newer is
required") or for an account's organization. The runs are held at
`lastLoading` for its tap, so a new model can bring it any day. The
wording is Claude Code's errors page's; no real refusal was seen, and the
tests imitate it. How the two modes hand one on was tried with 2.1.337
and 2.1.357 against a stand-in API: `-p`'s result carries
`api_error_code`, the transcript `apiErrorCode`, which the helper passes
on (`claudetui.Translator`).

`claudeTooOldIn` reads it by the code, else by those words of a 400; any
other 400 goes back as it is. What it asks for is kept till magpie
restarts (`claudeNeeds`, `claudecode.Need`): by the model alone when the
refusal is the model's, else by the account and the model. When nothing
of the reply has reached the client (`relay` hands it back as
`redoAsNewer`), the turn is asked again once on a Claude Code that is
new enough (`serveSubscriptionAs`, redo `newer`), and the model's next
turns start there (`onNewerClaude`, `Request.newerClaude`). Another
model's stay where they were, and with no refusal kept a request is what
it was. The same goes for the provider editor's test of a model
(`askClaude`).

The newer one is the user's own when that is new enough, else a second
download in `<cache>/claude-code/newer/<version>/` beside the held one
(`claudecode.ForNeed`, `FetchNewer`): Anthropic's newest release, tap or
no tap, only with Download Claude Code automatically on, one download at
a time, and none asked for within ten minutes of one that didn't help.
`KeepCurrent` removes it once the user's own or the held one is as new
(`tidyNewer`). A turn waits `newerWait` for it, then is a 503 worded as
the first download's is, so no account rests. With the download off, for
a Claude Code in WSL, or when Anthropic's newest release is still too
old, the refusal goes back with the version needed and what to do. A turn
whose reply had begun, or that was asked again already, is answered with
the refusal too, a 400 that rests nobody.

The user's mode is kept. The newest releases load no tap, so in the
interactive mode their replies come whole from the transcript, and auto
mode's check doesn't come back: a request with `safeguards` runs there as
`-p` (`Request.guardPrint`, `claudePrint` code `auto-mode`), whose stream
carries it. The provider editor says both while they hold
(`ClaudeMode.Newer`, `Guard`): the models served so, not one an
organization's policy asks it for, and whether the last request for the
check ran as `-p`. `claude_newer_test.go` holds each case,
`internal/claudecode/newer_test.go` the download.

Auto mode's check has a minimum version of its own. A request with
`safeguards` can be refused with a 400 that starts "Auto mode needs a
newer version of Claude Code", which names neither a version nor, as far
as seen, a code (`claudeTooOld.guard`). It takes the same second path:
asked again once, on 2.1.345 or later (`guardMin`, the version the errors
page points to for it) and later than the one refused, as `-p` where that
one loads no tap. It is kept under one key for every request that asks
for the check (`guardNeedKey`), whatever its model or account, since the
check is what asks for it; those go there from the start, and one that
doesn't ask for the check runs as it did, its model's other turns too.
The same words answering a request with no `safeguards`
(`Request.asksNewer`), or the editor's test of a model, go back as they
came and nothing is kept. The wording is imitated from the errors page
too.

A run is started with `--dangerously-skip-permissions` (`claudeCLIArgs`):
its only tools are magpie's MCP ones, answered by the client, and
Anthropic's web search. When a client offers web search, Claude Code runs
its own `WebSearch` without magpie's `web_search` added beside it, unless
Settings asks magpie to search for every model (`settings.SearchAll`,
`magpieSearches`): then only magpie's `web_search` is offered and Claude
Code's `WebSearch` stays off (`TestClaudeWebSearchUsesOwnUnlessSearchAll`).
Claude Code run as root refuses that flag ("cannot
be used with root/sudo privileges") unless `IS_SANDBOX` is `1` or
`CLAUDE_CODE_BUBBLEWRAP` is set, so a run as root, magpie's own euid 0 or
a WSL distro whose default user is root (the probe's `uid`,
`wslrun.Tool.Root`), is given `IS_SANDBOX=1` (`claudeCLI.asRoot`;
FrierenF on Discord). A run as anyone else has its env as before. Only the
bridge's run gets it; the warm-up and `/usage` runs don't skip
permissions.

When **Settings › Models › Advanced › Fetch pages in search
turns** (`settings.SearchFetch`, `POST /api/settings/search-fetch`, off by
default) is enabled, a Claude Code search turn whose client offered no
URL-fetching tool of its own (`clientOffersFetch`, hosted server-side
`web_fetch_*` without `input_schema` excluded) and that is not magpie's own
searcher sub-request is also given magpie's guarded `web_fetch` MCP tool
(`bridgeFetchTool`), whether `SearchAll` is off (`WebSearch` + `web_fetch`)
or on (`web_search` + `web_fetch`). The call runs inside the gateway via
`runWebFetch` within a 55-second tool timeout (`readPage` uses up to 20s
for the configured `PageReader` plus up to 30s for `publicClient`, 50s at
most; timeouts and refusals return an `isError` tool result so Claude Code
continues answering). The client is never handed magpie's call (no
`tool_use` or separate fetch billing). An Anthropic-format client is shown
each fetch that ran as Anthropic's own `web_fetch` shows one (ab18x on
Discord; `search_fetch_card.go`, `KFetch`): a `server_tool_use` named
`web_fetch` with `{"url"}` (and the `offset` and `max_chars` of a piece
of a long page, so its pieces' cards differ), then a `web_fetch_tool_result` holding a
`web_fetch_result` (the URL read, the page's title, and its first 500
characters as a text `document`, never the page) or a
`web_fetch_tool_result_error` (`invalid_tool_input`, `url_not_accessible`,
or `unavailable` for the key's budget, which says nothing of the key). A
Chat or Responses client is shown nothing. The card's ids start
`srvtoolu_magpiefetch_` (`fetchCardMark`). Sent back in a history, the
cards are dropped where every server-tool block is (`readAdvised`), so the
bridge and translated upstreams never see them; a Messages upstream given
the client's body as it came (passthrough and `count_tokens`) has them cut
out by `ownCardsOut` (with magpie's `web_search` cards, whose ids are
`srvtoolu_` and `newID`'s 24 lowercase hex digits, `ownCardID`), which
leaves Anthropic's own base62 `srvtoolu_01…` blocks alone
(`TestFetchCardsNeverReachAnUpstream`). A client that replays server
blocks only to Anthropic's own host (Kelivo through a relay) sends a card
back as its own `tool_use` with the card's id and a `tool_result` cut to
4000 characters; `readAdvised` and `ownCardsOut` drop that pair, and a
user message of its results alone, as the card it was (`ownCardCall`,
never the advisor's), so the run that showed the card goes on instead of
a new Claude Code told the whole conversation
(`TestClaudeKelivoCardsKeepTheRun`). Claude Code's TUI draws no
card for a `web_fetch` or `web_search` server block, and its `WebSearch`
tool counts each `server_tool_use`, a fetch card too, as a search. Fetches
are held to the caller gateway key's budget (not
`access.Key.MCP`; when over budget, magpie logs the refusal locally and
sends only the neutral unavailable message to the model), and refuse
loopback (IPv4, IPv6, and names resolving to it), RFC1918/IPv6 ULA LAN,
link-local, and cloud metadata addresses unless listed in
`settings.FetchPrivate`. If `SearchFetch` is turned off or a later turn
omits search while reusing the same process, `fetchNames` still hides and
refuses any lingering `web_fetch` call inside magpie instead of forwarding
it to the client (`TestClaudeSearchFetch*`).

A run asks Claude Code for the model by `claudeRunName`. A Claude model
of the 5 generation or later that Claude Code doesn't know (Fable 5.2 on
2.1.316) is asked for by its `[1m]` name. By its own name Claude Code
assumed a 200K window for it and turned a longer conversation away before
Anthropic was asked ("Prompt is too long", `blocking_limit`), while magpie
tells agents the model's 1M window: Codex, compacting at 272K, never
compacted and failed every turn past 200K (magicalaciw18 on X).
`CLAUDE_CODE_MAX_CONTEXT_TOKENS` is not read for a Claude name. The models
Claude Code knows at 1M (`claudeKnownLong`) keep their names, since a new
name misses the prompt cache once. Every 4 generation model keeps its name
too: `claude-sonnet-4-6[1m]` is refused even a short turn on an account
without usage credits ("Usage credits required for 1M context"). The
reply, the saved session and the logs keep the model as asked; only
Claude Code's `--model` has the mark.

Every Claude Code magpie starts for the subscription (a turn's run, the
warm-up and model test `askClaude`, `/usage`, and the sign-in's
`auth login` and `auth status`) is given its proxy through one helper,
`claudeCLI.proxied` in each package, which is
`netproxy.EnvForBunWith`: the account's own proxy, else the
subscription's, else the global one (`netproxy.EnvWith`), with a SOCKS5
proxy replaced by magpie's loopback HTTP bridge to it (`netproxy.Bridge`,
as for every bun magpie starts, #1409; the bridge's address holds a login
of its own, and whoever comes without it is answered 407). Claude Code is built with Bun,
which takes only http:// and https:// proxies: given `socks5://`, every
request failed as `UnsupportedProxyProtocol`, after about three minutes of
Claude Code's own retries, as a 502 (#2651). A Claude Code in a WSL
distro that doesn't share Windows' loopback (`wslrun.Tool.Host` set)
can't reach the bridge, so there, and where the bridge can't start, a
SOCKS proxy is refused before Claude Code starts, with an error that says
to use an http:// proxy. The `settings.json` env that magpie writes for the
user's own Claude Code sessions leaves a SOCKS proxy out (see
[Providers and accounts](providers-accounts.md)).

The sign-in's token exchange is Claude Code's, through that proxy:
after the browser comes back to its own listener, it trades the code at
platform.claude.com and reads the account at api.anthropic.com. A proxy
that hangs up on that CONNECT ends `auth login` with https-proxy-agent's
"Proxy connection ended before receiving CONNECT response" (one that
answers it with an error, "proxy refused the connection"), and the page in
the browser says "canceled or failed" after the exchange, not before.
magpie adds which proxy and host, and what to do, to that line
(`claudeProxySaid`), and the sign-in's Test asks those hosts through the
proxy (`provider.SignInHosts`), so a proxy that carries other sites but
not Anthropic's fails the Test too (YaCo on Discord).

A saved account added by a setup-token (see [Providers and accounts](providers-accounts.md)) has no sign-in in its config directory. `inClaudeDir`, which builds the env of every run in a saved account's directory (a turn's run, the warm-up, `askClaude`, `/usage`), drops any `CLAUDE_CODE_OAUTH_TOKEN` it was given and sets it to `provider.ClaudeDirToken(configDir)` when that directory is a token account's: the token reaches the real Claude Code there and nowhere else, never on its command line, never in a log, and never to Claude Code's own account. magpie asks Anthropic nothing with it; the entrypoint and everything else about the run are as for any account.

The helper offers each of the client's tools under `bridgeToolName`
(`bridgeTools`), through an MCP server named `tools` (`claudetui.MCPServer`,
`bridgeMCPServer`), which Claude Code calls `mcp__tools__<name>` (neutral
so nothing Claude Code sends Anthropic names magpie; gakiclin1 on X).
Claude Code keeps only `[A-Za-z0-9_-]` of an MCP tool's name, so a name it
would change (`spawn.agent`, `fs/read`), one longer than 52 (64 with the
12-character `mcp__tools__` prefix) or one ending as a changed name ends
(`_` and 12 hex digits) is cut, made of those characters and given a hash
of the whole name: unique (`a.b` and `a_b` stay apart), the same in every
run, so a resumed session, the history (`renderParts`) and the tool-choice
line (`toolChoiceAsk`) name it as the run was offered it.
`subscriptionRun.names` (`bridgeNames`) maps it back to the declared name
in `toolStart`, for streamed and whole messages, and in `mcpCall` (#2649).
`tuitools.RunMCP` likewise reports `serverInfo.name = "tools"`; bridge
internal fallback tools (`waitTool = "tool_wait"`, `web_search_2`,
`web_fetch_2`), temp folders (`claude-work[-<n>]`, n being the uid, or
the account's number on Windows with `%TEMP%` on a drive, `claude-run-*`,
`claude-images-*`, `claude-tap-*`, `claude-wsl-*`, `claude-preload-*`,
`tui-tools-*`), and child environments (`cleanClaudeEnvTTL` and
`claudetui.childEnv` strip all `MAGPIE_*` variables) carry no `magpie`
name either (`TestClaudeBridgeHandsNeutralNamesToCLI`,
`TestChildEnvAndArgsContainNoMagpie`, `TestClaudeTUIRealClaudeCode`).
`shelfFileVersion` is bumped to `2` so sessions shelved before the rename
(whose transcripts carry `mcp__magpie__*` and `magpie-claude-work*`) are
not resumed; `sweepBridgeProjects`, `sweepBridgeTemps`, `dropLeft`, and
`inMagpieWork` still recognise the legacy `magpie-claude-*` prefixes.
Each tool's input schema is folded to an object root (`objectSchema`,
`provider.ObjectRoot`), as a Messages request magpie builds is: Claude
Code leaves out an MCP tool whose `inputSchema` has a `oneOf`, `anyOf` or
`allOf` at its root, which Anthropic's API refuses, so Codex desktop's
`mcp__cua_repl__js` (a `oneOf` of objects) never reached the model. The
variants' fields are merged, and a field every variant requires stays
required; a schema that already has an object root goes as it came.

A client's MCP tool that it announced but hasn't loaded (Claude Code's
tool search names deferred tools in a reminder and leaves them out of
`tools` until `ToolSearch` loads them) is no tool of the run's, but the
run's model reads its name in the conversation and calls it under the
bridge's prefix (`mcp__tools__<client name>`). `toolStart` hands that call
over under the full name when a client server shares the bridge's `tools`
prefix (`mcp__tools__<server>__<tool>`, `bridgeServerTool`) and the cut
name maps to nothing and isn't in `subscriptionRun.tools`
(`TestClaudeBridgeHandsOverAnUnloadedMagpieTool`). A deferred built-in
(`WebFetch`, `WebSearch`, `CronCreate`: no `__` in the name, no prefix on
the client) called as `mcp__tools__WebFetch` is handed over as `WebFetch`;
handed over whole, the client answered "No such tool available"
(steven_4422, 11-08). Another client MCP server's deferred tool called as
`mcp__tools__mcp__linear__…` or `mcp__tools__mcp__magpie__…` is handed
over as `mcp__linear__…` or `mcp__magpie__…`. A deferred tool the run's
model calls by the bare client name (`WebFetch`, `mcp__linear__…`) is the
run's Claude Code's to answer and is not handed over (see
[A client's tool called by its bare name](#a-clients-tool-called-by-its-bare-name-10713)).

Claude Code's `/advisor` (`advisor_20260301`, sent with
`CLAUDE_CODE_ENABLE_EXPERIMENTAL_ADVISOR_TOOL`, which the Claude Code
advisor field writes) is a server tool: the run's Claude Code, offered
magpie's tools only, can't pass it on, and Anthropic's server would not
take magpie's id for its model anyway. Before #6804 the bridge read the
request as a translation without one: the advisor was left out and its
instructions turned into "The advisor tool is no longer available"
(`advisorGoneIn`), so `/advisor` did nothing (recih on X, #6813).
`bridgeRequest` now reads a Claude Code request whose advisor model
magpie serves (`advisedInBridge`: `provider.Resolve` takes it, the client
has no `advisor` tool of its own) as `readAdvised` does on a translation:
`Request.Advisor` is set, the instructions and `tool_addition` stay as
written, and the echoed `server_tool_use` and `advisor_tool_result` go
back as the model's call and its result (`adviceApart`). The run is
offered `advisorToolDef` beside magpie's tools, and `adviseOn` gives the
run, for this request, `adviceRound`. A call of it is answered in
`mcpCall`, as web search is: the advisor model is asked with what the
reply said before the call (`adviceSaid`), under `sideDeadline`
(`bridgeAdvisorTimeout` 5m per try, `bridgeAdvisorWaitMost` 10m total, so
reasoning and interactive Claude Code advisor models are not cut off at
55s and a genuine timeout logs magpie's own deadline rather than "the
agent canceled the request"), and three calls a reply
(`max_uses_exceeded` after). `mcpCall`'s web search uses
`bridgeSearchTimeout` (`searchWaitMost`, 5m) so it no longer cuts off
`modelSearch`'s 2m/5m `sideDeadline` at 55s either. The advisor, the
search and `web_fetch` also end as the turn they serve is taken back
(`letGo`) or the run ends (`sideCalls`, `endSideCalls`): Claude Code's MCP
helper keeps its call open through a rewind, and an advisor given minutes
went on spending the client's key for a reply no one read. `web_fetch`
stays at 55s, past `readPage`'s own 20s and 30s. `toolStart` keeps the
call from the client, which is told `KAdvice`'s `server_tool_use` and
`advisor_tool_result` as on a translation. Claude Desktop, and an advisor
model magpie doesn't serve, go as before.
`TestBridgeRequestKeepsTheAdvisor`, `TestClaudeTUIAdvisorAnsweredHere`,
`TestClaudeTUIAdvisorBudgetExceedsOneMinute`,
`TestClaudeTUIAdvisorTimeoutUsesSideDeadline`,
`TestClaudeRunSearchBudgetExceedsOneMinute`,
`TestClaudeAdvisorEndsWithATurnTakenBack`,
`TestClaudeRunSearchEndsWithTheRun`.

The advisor model is resolved with the original caller in `bridgeRequest`
and `advisedInBridge`, including Desktop aliases and a Desktop Code tab's
tier pick before restart (`advisorNamed`), as on gateway translations.
Effort and `[1m]`/`[2m]` marks are removed before resolving either an alias
or its tier pick, so an allowed model is still recognised with either
context mark and an effort suffix.
Parsing keeps the advisor's model id (`readAdvised`) until the original
HTTP request is available: a vanished auto-group then prefers the calling
agent's own subscription (`AutoStandInFor`), before the first provider.
An explicit agent token or path keeps its own identity ahead of the
Desktop Code tab's User-Agent, and key model restrictions still apply.
`TestBridgeRequestResolvesDesktopAdvisorAliases`,
`TestAdvisorDesktopTierPickSuffixes`,
`TestAdvisorAutoStandInKeepsTheOriginalCaller`,
`TestAdvisorDesktopTierAndStandInRespectKeyModels`.

A turn with `tool_choice` none is offered every tool the client sent, as
any other turn is (bbfatx on X). Anthropic caches a prompt as tools, then
system, then messages, so a turn offered fewer tools (a title or summary
asked with the tools as ever) was a prefix the cache had never seen, and
all of it, Claude Code's own tools and system prompt included, was written
again. What a turn may call is kept apart from what it is offered:
`subscriptionRun.allowed`, set at start, on resume and with tool results.
A call the turn makes anyway is answered at once with an error result
(`mcpCall`), `toolStart` treats it as Claude Code's own call, and the
client never sees it. A named `tool_choice` still offers only that tool.
`TestClaudeToolChoiceNoneKeepsTheTools` holds it.

A compaction (`compacting`) that names no tool and requires none
(`compactsInWords`) may call none either: Claude Code's `/compact` sends
its conversation's tools with no `tool_choice` and reads the summary back
from the reply's text. The interactive mode types the ask pasted, after
the tool calls and results since the last reply, and Claude Code 2.1.333
wraps a paste in `<pasted_content>`, acting on instructions inside one
only where the user's own words outside it say so. The run's Opus 5.5
took the ask for quoted material and went on with the conversation's
task, calling the client's Bash; the reply had no text and every
`/compact` of that conversation failed with "summarization produced empty
response" (2026-12-01). The run is told after the caller's instructions
that the ask is the user's own and wants text only (`compactInWordsAsk`,
through `toolChoiceAsk`, so the `-p` prompt has it too), and a call it
makes anyway is refused as under `tool_choice` none.
`TestClaudeCompactionAnswersInWords` holds it.

The run's MCP server is magpie itself (`magpie claude-mcp-helper`,
`internal/tuitools`), which hands each tool call back to the gateway
at `POST /_magpie/claude-mcp/<token>` (`mcpCall`), where the call is
registered in `b.calls` for the turn with its results to find. The token
is `randomToken` (24 bytes from `crypto/rand`), one per run. The callback
URL is written to `callback` in the run's own temp folder (0600) and the
helper is given that file's path, so the token is never on Claude Code's
command line. The helper calls the address the gateway listens on
(`callbackBaseURL`: `MAGPIE_ADDR`, `0.0.0.0`/`::` as `127.0.0.1`), which,
pinned to one interface's address, isn't loopback, and it sends no
gateway key. `lanGuard` therefore lets in exactly that path, by POST, with
the token of a run now live (`ownCallback`: `addCallback` when the run is
registered, `dropCallback` in `removeRun`, compared in constant time).
Every other request, and this path with a wrong, spent or encoded token,
is judged as any other. Without it the call was refused 401, never
reached the run, and every turn with tool results found no run waiting and
started a new Claude Code told the whole conversation (#1546).

## Claude Code's interactive mode (`claudePrintMode`)

By default a run on macOS, Linux and Windows is Claude Code's
interactive mode, not `claude -p`. Anthropic counts a request by its
entrypoint, and a `-p` run's `sdk-cli` costs about twice the plan's allowance of the interactive
mode's `cli` (anthropics/claude-code#97074). The run is the real
interactive Claude Code: nothing sets `CLAUDE_CODE_ENTRYPOINT`.

The bridge starts `magpie claude-tui-helper <claude> <the -p arguments>`
(`internal/claudetui`) in place of `claude` when `claudeTUI` says so, and
talks to it as it talks to `-p`: stream-json in and out. The helper:

- turns the arguments into the interactive mode's (`interactiveArgs`):
  `-p`, the stream-json formats, `--verbose`,
  `--include-partial-messages`, `--thinking-display`,
  `--dangerously-skip-permissions` and `--no-session-persistence` go;
  `--permission-mode default --allowedTools mcp__tools[,WebSearch]
  --no-chrome` come. Permissions are not skipped: only the bridge's MCP tools
  (and the web search `-p` was given) are allowed, and nothing else is
  offered (`--tools ""`). A new session is given `--session-id`;
- starts Claude Code in a pseudo-terminal of its own (200x50), no tmux,
  and answers what it asks of the terminal. The terminal is
  [TUI driving](tui-driving.md)'s `tuidrive.Term`, the same for any
  agent; what is Claude Code's own (its screens, the paste, the
  transcript) stays in `internal/claudetui`. On macOS and Linux it is a
  pty in a session of its own (`term_unix.go`). On Windows it is a
  pseudo console (ConPTY, `term_windows.go`): `CreatePseudoConsole` on
  two pipes, and `CreateProcess` with the console as an attribute and
  `STARTF_USESTDHANDLES` with no handles, since without it a child
  took the helper's own standard handles (the bridge's pipes) and drew
  into them rather than the console (tried on Windows 11 26200). An npm
  install's `claude.cmd` is run by cmd.exe with its arguments quoted as
  the `-p` run's (`proc.Command`), and so is the `claude.cmd` beside a
  `claude.ps1` that a PATHEXT listing .PS1 first has the lookup name
  (#9190; a script with no such sibling runs under Windows PowerShell).
  Ending, the helper closes the console
  (Claude Code is told as a closed window tells it) and kills it after
  3s. Its `-p` fallback runs Claude Code as a child, since Windows has no
  exec. A Claude Code in WSL is run the same way, through `wsl.exe` in
  the console: the gateway hands the helper `MAGPIE_CLAUDE_TUI_WSL`
  (`claudetui.WSL`, `claudeCLI.tuiWSL`), wsl.exe's arguments up to
  Claude Code's (`wslrun.Tool.Args`, `MAGPIE_WSL_RUN` among them), the
  distro's mount of the drives, and the projects folder as Windows reads
  it: the account's config directory (handed in as
  `CLAUDE_CONFIG_DIR/p`), or the distro user's own `~/.claude/projects`
  through `\\wsl$\<distro>` (`wslrun.Tool.Home`, from the probe). `TERM` is
  added to `WSLENV`, and an image's path is pasted as the distro reads
  it (`/mnt/c/…`, `shim.path`). The helper itself is the Windows
  magpie.exe, not the `/mnt/c/…` path the MCP helper is started at.
  In the distro user's own folder, when Windows can't stat
  `\\wsl$\<distro>\<home>` (`tuiWSLUnread`: a session with no 9P
  redirector, as one over ssh, reads nothing there) or the probe found
  no home, the transcript is read inside the distro (`WSL.Distro`, no
  `Projects`; `wslread.go`): before Claude Code starts, a shell run
  through `wsl.exe` notes how much of `$HOME/.claude/projects/*/<sid>.jsonl`
  is there (a resumed session's earlier turns), says `ready`, then
  `tail -F`s the rest, and the helper copies it to a file of its own
  that it tails as it tails any transcript. Once Claude Code ends the
  helper waits for the copy to stop growing (`settle`), then closes the
  shell's stdin, which ends it. Until 11-01 both cases were refused
  (`wslread`, `wsl-home`).
  Killing the gateway ended the distro's Claude Code with wsl.exe (tried
  on Windows 11 26200, magpie-desktop, Claude Code 2.1.289);
- waits for Claude Code's input, and for magpie's tool server to be
  listed, before it answers `initialize` (`ready`). The screens it
  answers or ends on (the trust question, the Bypass Permissions
  disclaimer, the sign-in, the first-run screens, the Claude in Chrome
  offer) are known by their words in what Claude Code drew, and a
  resumed conversation's replies are drawn too. Once the screen shows an
  input between its last two rules (`prompt`), such words are the
  conversation's: no key is sent for them and the run doesn't end on
  them. A resumed screen can be read in parts, a reply before the input
  under it, so a question only its user answers (the trust question
  without `MAGPIE_CLAUDE_TUI_TRUST`, the disclaimer without
  `MAGPIE_CLAUDE_TUI_BYPASS`, the sign-in) ends the run once it has
  stayed one second with no input drawn (`endSettle`), not as it is first
  read. Before, a resumed conversation with a reply that quoted the
  trust question never came up: told to trust, the helper waited out
  `ReadyWait` on every turn for a choice nobody drew, and not told, it
  ended as untrusted. `TestReadyTreatsResumedTrustTextAsHistory`,
  `TestReadyTakesQuotedScreensAsHistory`,
  `TestReadyWaitsForTheInputUnderAQuotedQuestion`,
  `TestReadyQuestionReadAgainWaitsAgain` and
  `TestReadyLeavesAQuestionThatStaysToItsUser` hold it;
- pastes each user message into the prompt (bracketed paste) and presses
  Enter. A message opening with `/`, `!`, `#` or `&`, or that is one of
  `exitWords`, is pasted after `[user message]` and a line break
  (`userMark`), so it is words, not a command (`pasteable`), whether or
  not a turn is going and whatever blank stands round it (`unread`). A
  line break alone held nothing: Claude Code 2.1.346 trims the message and
  ran `/bug` as its command, a feedback dialog that took the turn, which
  went to `-p` after 45s. Bidi marks are
  taken out first (`bidiMark`): Claude Code 2.1.332 holds a message it
  took them out of for review, and the run ended in a 502. It holds a
  message that opens with `/` or `!`, or is `exit` or `quit`, after
  taking out any invisible character, so such a message goes without its
  format characters (`heldBare`, `noFormat`). C1 controls go too, and
  U+2028 and U+2029 become line breaks;
- is given the caller's message as text only
  ([claude_words.go](../../internal/gateway/claude_words.go)): the request
  Claude Code makes holds what the caller sent, and nothing is added to
  it. The first message, a later one and words queued beside tool results
  (`subscriptionRun.queue`) all pass through `callerWords`, for every
  caller alike, one on this computer or not. They are judged as Claude
  Code reads them, composed (NFC) and without what shows as nothing
  (`TestCallerWordsAsComposed`). A `-p` run has the words as the caller
  wrote them, but for the name of one of Claude Code's agents (`asks`): a
  rule in its settings sees to the rest (`textOnlyRule`), from
  the oldest Claude Code it was measured on (`textRuleFrom`); an older
  one, one in WSL and one of unknown version have all of `callerWords`.
  The interactive mode can't have the rule, which would refuse the images
  it pastes as files. Claude Code's "ultracode" keyword is off in every
  run's settings (`claudeRunSettings`): the interactive mode added a line
  to a message with the word. In `-p` a text that begins with "/" has a
  space before it (`callerWords.print`), so it goes to the model as it was
  written; every text of a message alike, and in a later turn too. One
  queued beside a tool's result is marked `[user message]` instead
  (`callerWords.queued`): with a space Claude Code kept it until the turn
  was over, and the model answered without it. A new place that tells
  Claude Code a caller's words passes them through `run.words`
  (`TestClaudeRunToldTextOnly`, `TestClaudeRunToldSlashFirst`);
- types a message's words in parts (`parts`, `typeText`), each a
  bracketed paste Claude Code takes as typed: at most 780 UTF-16 units (a
  tab counts four), two line breaks and 1000 bytes with its marks. Claude
  Code 2.1.316 holds a paste of over 800 characters or over two line
  breaks as `[Pasted text #N]`, and with paste tagging on
  (`tengu_virtual_pancake`) sends it to the model wrapped in
  `<pasted_content>`, with a system rule that instructions in pasted
  material are not the user's request. A message pasted whole, the
  user's own turn or a conversation told whole with its `<current_turn>`,
  was set aside as material and the run stopped early (FremontDango on
  Discord, 11-30). A part never ends inside a character's cluster
  (`charEnd`), and is cut (`partEnd`) after the dot of an image file's
  extension (`imageEnd`: before any blank JavaScript trims, a quote after
  it or a backslash in it included), so no line of a part names an image.
  Claude Code reads such a line as that file, from this computer's disk,
  and sends it to the model: a caller elsewhere would have a picture of
  the owner's by naming it. A part that would end in `[I` or `[O` ends a
  letter sooner: Claude Code takes those for the terminal's focus and
  drops them, and a paste of nothing else has it attach the clipboard's
  picture. The text, and so the prompt cache, is the same either way.
  Typing redraws the prompt per part, so its cost grows with the square
  of the size (a real 2.1.316 with no account: 200KB in 4s, 400KB in
  16s, 800KB in 66s). Past `typedHead` (64KB, 500 parts) and `typedTail`
  (192KB, 1500 parts) the middle is pasted as one (`typedSplit`), so the
  start, the instructions, and the end, the turn to answer, stay typed.
  `TestParts`, `TestShimTypesLongMessages` (red on the whole paste) and
  `TestShimPastesTheMiddleOfAHugeMessage` hold it. The middle can't be cut
  at a name, so each image's name that ends there gets a space and a word
  joiner after it (`unnamed`); Claude Code takes the joiner out again, and
  the space stays. A console that drops the paste marks (`OldConsole`)
  joins parts as it likes, so there the whole text goes through `unnamed`.
  `TestShimWordsAddNoPicture` holds that no words add a picture, and a row
  that has more images than were sent ends the turn all the same (below).
  As it ends, Claude Code keeps such a middle for its prompt's history, in
  `<config>/paste-cache/<hash of the text>.txt` with a line of
  `history.jsonl` naming it, and clears it after 30 days. The helper
  removes it once Claude Code has ended (`dropPastes`), and only one surely
  of its run: the folder is the user's own Claude Code's too, and a text the
  user pasted as well has the same file. It is written since the run began,
  a piece of what the run pasted, and named by one line of `history.jsonl`,
  of the run's session, which is read last. When a line can't be parsed, the
  folder is a link, or the file or `history.jsonl` changed meanwhile, it
  stays. `history.jsonl` is only read, and only by a run that pasted such a
  middle (`TestDropPastes`, `TestShimLeavesNoLongPaste`). A helper killed
  outright and a Claude Code in a WSL distro leave the file;
- pastes a message's images as files (`userPieces`, `writeImage`): each
  base64 image is written to `image-N.<ext>` (0600) in a
  `claude-images-*` temp folder (`dropLeft` also sweeps legacy
  `magpie-claude-images-*`), and its path is pasted alone,
  which Claude Code reads into the message as `[Image #N]` (a path inside
  other words stays words). Each piece is pasted once the prompt shows
  the one before (`send`). Claude Code reads an image's file after the
  paste returns, so the helper waits for `[Image #N]` with N past the
  paste before; without that wait the second of two images was lost.
  Words with a line that ends naming an image file (`a.jpg` in an `ls`),
  which magpie no longer pastes as such, were tried as that file first
  (2.1.318 asks the clipboard for it, about 0.45s) and taken in after, and
  Claude Code keeps one mark of a paste
  being taken in for every paste: an image pasted meanwhile cleared it,
  and Enter sent the message without the words, which came in the next
  prompt (#5548). So words are waited for too, until their last words
  show or a `[Pasted text #N` with N past the paste before (`shown`):
  images and pasted text are numbered together, and the prompt drawn
  again shows the earlier ones (`TestShimWaitsForWordsNamingImages`,
  `TestShimPastesImages`). Words are looked for as they are seen
  (`seenForm`): composed (NFC), without what shows as nothing, as Claude
  Code draws a message and records it (`wholeIn`). Looked for as written,
  one in Hindi or with accents typed in two waited out ten seconds and
  could be asked a second time (`TestShimSendsWordsHoweverTheyAreTyped`,
  `TestWholeInAsRead`). That is for comparing: Claude Code is given the
  text as written, and two letters that only look alike stay two (never
  NFKC). Both are looked for in what was drawn since
  the paste and at the end of the prompt as the screen shows it, the rows
  between its last two rules (`prompt`, `imageTaken`, `textTaken`): a
  prompt grown past a row is drawn again only where it changed, so the
  drawing after a paste can hold one digit of its mark. With nineteen
  images between words, 2.1.319 drew "3" of `[Image #33]`, the helper
  waited out `pasteWait` and ended with exit status 1, a 502 to the
  client (#5654, `TestShimSeesPastesOnAPromptDrawnInPart`, a real run's
  bytes). Claude Code 2.1.332 wraps the prompt at 98 wide characters a
  row, in the middle of a word where it has no space (Chinese, Japanese,
  Korean, a mark: `[Ima` and `ge #1]`), so a row's end is kept as a line
  break (`screenText`) and the words and marks are matched with a line
  break allowed between any two characters, or for a space of theirs
  (`wordsIn`, `wrapped`). A space within a row is still needed: words
  read with spaces left out would take another message's. Rows joined
  with a space made 99 to 113 characters of Chinese wait out `pasteWait`
  every turn, and an image after them fall back to `claude -p` (#11113,
  `TestPromptWrappedMidWordSeenTaken`, `TestPromptSpaceAtWrapOnly`).
  The transcript holds real image blocks, and
  Claude Code notes each one's path to the model (`[Image: source: …]`).
  The folder is removed once its message is sent (Claude Code has read
  the files by then), and when the helper ends, on SIGINT, SIGTERM and
  SIGHUP too: magpie's own handler (`endProbesOnSignal`) let go of the
  signals for this command (`leaveSignals`), since it re-raised SIGTERM
  and killed the helper before it could end Claude Code and remove its
  files. Windows ends a run by killing its job, which no handler hears,
  so a helper starting removes such folders, and the tap's, over an hour
  old (`dropLeft`);
- tails `<CLAUDE_CONFIG_DIR>/projects/*/<session>.jsonl` and tells each
  row as `-p` would (`translator`): assistant messages whole, a tool's
  result, a `<synthetic>` API error as the turn's error result with its
  `rate_limit_info`, and `turn_duration` as the result;
- streams each reply as it comes, through the tap (`tap.go`, `tap.js`).

The transcript has a message only once it ends, so the tap streams it.
Claude Code is a Bun program, and Bun loads first what `BUN_OPTIONS`
names with `--preload`. The helper writes `tap.js` and an empty
`tap.jsonl` to a `claude-tap-*` temp folder, and starts Claude Code with
`BUN_OPTIONS` set to the user's own value followed by `--preload <tap.js>`,
and `CLAUDE_TUI_TAP` set to the file. Claude Code in WSL gets both through
`WSLENV`, with the paths as WSL reads them, and not the user's Windows
`BUN_OPTIONS`. `BUN_OPTIONS` has no quoting, so on Windows a path with a
space takes its short name. A path that still has whitespace gets no tap.

`tap.js` takes itself out of `BUN_OPTIONS`, `process.execArgv` and the
environment, so nothing Claude Code runs loads it. Claude Code sends its
API requests through `Bun.FetchSession`, and the tap puts a subclass in
its place. That subclass calls the real fetch, with the request,
connection and TLS left as they were, and tees the body of each reply to
a request with `x-claude-code-request-class: main`, a `/v1/messages` path
and a `text/event-stream` reply. Claude Code reads one branch as before.
The tap parses the other and writes one JSON line per event to the file:
`{s, open}` when a stream starts, with `h`, the reply's
`anthropic-ratelimit-unified-*` headers, when it has any, `{s, e}` for
each event other than `ping`, and `{s, end: "done"|"cut"}` when it ends.
The tap only reads the reply's headers; the request is sent as Claude
Code made it. At load it writes
`{tap: "on"}`, or `{tap: "none"}` when there is no `FetchSession` to
replace.

The helper reads the file every time round the tail loop, every 10ms
while a stream is open, and tells each event as `-p` does: a
`stream_event` line. Order is kept two ways:

- Before an assistant message `X` from the transcript is told,
  `tap.before` waits up to 1s (`tapWait`) for a stream with no
  `message_start` yet to start as `X`. If none does, `X` is told whole,
  and when its stream comes late it is left out (`dropped`).
- Before a turn's result, `tap.settle` waits up to 1s for the open
  streams to end, and ends the rest there.

The headers become the `rate_limit_event` `-p` tells from them
(`rateLimitInfo`, as Claude Code 2.1.291 builds it): `status` and
`unifiedWindows` with each of `five_hour`, `seven_day` and
`seven_day_overage_included` (`5h`, `7d`, `7d_oi`) whose utilization and
reset are both said, the reset rounded to a second. A streamed message
tells it before its `message_start`, so the bridge keeps it
(`NoteClaudeLimits`) before the reply begins. A reply whose message was
told whole, or that never started one, tells it at the turn's end
(`tap.settle`), and only when it is the latest: a later reply's told
with its stream is never followed by an older one's. A `<synthetic>` API error's own
`rate_limit_info` is told after that, as the newest. Before this, a
successful turn in the interactive mode told no allowance (T-076).

A stream cut short gets a `message_stop` with no `message_delta`, as `-p`
ends such a stream, and the bridge counts it as an attempt and asks
again. In the bridge, a message that was streamed (`streamed`, by id) has
its whole rows left out, a late one too. A client's `tool_use` that was
streamed is marked `told`, so `onCall` doesn't tell it a second time.

A Claude Code that isn't Bun, or doesn't load the tap, writes nothing to
the file. Its messages are told whole, with no wait, as before. Claude
Code 2.1.281 on Windows doesn't send through `FetchSession`. 2.1.289 (WSL)
and 2.1.316 (macOS, Windows) do.

The transcript has a message only once it ends, and Claude Code doesn't
always write the message calling a client's tool before that call is
answered: on a real account, 4 runs of 8 wrote it after its MCP call
returned. The call can only be answered by the client, which hasn't been
told of it. So in an interactive run, `mcpCall` hands each call to the
reader (`run.onCall`). Not shown from the transcript within `callFirst`
(500ms; a message written before its call is read 118 to 162ms after
it), the call is a reply of its own: a message with that one `tool_use`
(Claude Code makes its MCP calls one at a time, a message's parallel
calls too). The first message written after such a call is the one that
made it. Its rows are left out (`lateID`), and its usage is billed with the
next reply. A call in that message that wasn't made yet becomes its own
reply when it is made (`written`). A call that comes with no input yet
(Claude Code 2.1.314 makes a message's calls while their input is still
streamed, #4611) is held back (`unheard`) from the moment it comes, and
its message is not left out: it tells the call with its whole input.
Held back only at the call's own turn, a message read before that turn
was taken for one left out, and the call was told by nothing, so the
reply never ended (#12082). Only the calls awaited as a left-out
message began (`owed`) are given up on when another message comes
without them; a call told by itself after that waits for the next
message. Claude Code 2.1.339 writes every message only after its calls'
results are in (0 of 12 calls within `callFirst`, #9441), so every call
is told by itself and each message is left out in turn. Before `owed`,
the message left out in the turn before was still `lateID`: the next late
message looked like one written after calls it didn't have, those calls
were given up on, and the message was told whole. Its call, told
already, was skipped, and the client got a 200 with `stop_reason`
`tool_use` and no `tool_use` block, which Codex ended its turn on in
silence. A message that ends the turn (`end_turn` or `stop_sequence`)
gives up every call still awaited: those stops come with no call, so no
later message will have them, and left out, its words were lost and
nothing ended the reply. Any other stop gives up nothing, since a
refused message was seen holding its own call; a `max_tokens` or
`refusal` message without its call still leaves the reply waiting. A
reply told this way has no words or thinking: the model's text before
its call is lost to the client.

Such a reply is told before anything in the transcript says what its
message cost, and with no tap (Claude Code 2.1.339 and later ignore
`--preload`, 2.1.346 too, #9445; magpie's own download is held at 2.1.337 for it,
see "Which Claude Code runs") nothing else did: it went out with no usage, so the
Requests list showed no tokens, cache or cost, New-API counted the
prompt itself, and the message's counts came a reply later as that
reply's `Deferred` (ZoeCats on Discord). Claude Code's status line says
them: it runs its `statusLine` command about 0.2s after a message ends,
before the message is written, with the message's usage in
`context_window.current_usage` and the cache's time to live in
`prompt_cache.ttl` (2.1.339, against a stand-in). The helper
(`status.go`) adds a `statusLine` to the JSON `--settings` it is given
(left alone when that has its own, or isn't JSON, or Claude Code runs in
WSL), running magpie's hidden `claude-status-helper` on a file in the
tap's folder. That command writes only the counts, and the helper tells
each change on as a `system` line, subtype `magpie_status`, read only
while the tap is off. The reader keeps the latest usage that isn't a
told message's (`claimed`, by prompt: input, cache reads and writes).
A call told by itself takes it, waiting up to `statusWait` (1.5s) for
one when the status line runs; with none fresh it goes out with no
usage, which is billed with the next reply, as before. A call made
within `sameMessageGap` (1s) of another's result, that one told with
the status line's usage, is another of that message's (Claude Code runs
a message's calls one at a time, and the next message's call comes a
round trip to Anthropic later): it waits for nothing and tells no
prompt. Claude Code writes a message a line a block, each with the
whole message's usage, and the status line may have drawn the message
as it streamed, with no output yet: the message's lines are told with
only the output its call's reply didn't have (`byCall`, `byCallRest`,
matched by prompt), a message's late usage is taken by one reply only
(`lateSpent`), and a reply's start adds the output of the messages
before even to none of its own, as a call told by itself gets no
`message_delta` to add it to (`TestClaudeTUICallToldWithItsUsage` on
Anthropic, Chat and Responses; `TestClaudeTUICallUsageLateStatus`;
`TestClaudeTUISecondCallNoStatusWait`; `TestClaudeTUIRealClaudeCode`
with `MAGPIE_REAL_PACE`, which bills every message's prompt to its own
reply and its output once). The status line has no message id, so the
usage is matched by time and by prompt alone.

With no tap, the allowance went untold as well: a setup-token account,
whose `/usage` can't be read, kept the card of its last tapped reply for
days, while its requests went through (DD on Discord, #5012). The status
line says it too, in `rate_limits`: `five_hour` and `seven_day`, each
with `used_percentage` (to a tenth) and `resets_at`. Claude Code fills
them from the `anthropic-ratelimit-unified-*` headers of the replies of
this run only (2.1.316's source; 2.1.346 with `CLAUDE_CODE_OAUTH_TOKEN`
against a stand-in), and leaves out a window whose reset has passed.
`claude-status-helper` keeps them beside the usage, and the reader
tells each window that changed on as a `magpie_status` line of its own
with `rate_limit_info: {unifiedWindows: {five_hour: {utilization,
resetsAt}, …}}`. The line is drawn again and again with the same
windows, which change only as a reply tells them, so a window told
again as it was would be an old reading told as new: it isn't. The
bridge keeps it as it keeps a `rate_limit_event` (`noteLimits`, the same
account check and reading claim), with no status, so nothing is taken
as refused, and without ending the message that streams on (an envelope
that isn't a message's settles a message told whole first). A tapped run
reads no status line at all, so the tap's headers, to four places, are
never followed by the status line's tenths
(`TestStatusLineTellsAllowance`, `TestClaudeStatusLineTellsAllowance`).
Claude Code in WSL has no status line here, so it still tells none.

Whatever the path, a reply never stops on `tool_use` without a
`tool_use` block. A message told whole that stops on `tool_use` but
shows the client none of its calls (each told already by its own call,
or Claude Code's own) goes on into the next message, as after Claude
Code's own call (`end`); a turn whose result comes with no message after
it ends the reply with `end_turn`. `reply` in the TUI call tests checks
this for every reply they read. `TestClaudeTUIRealClaudeCode` runs a real
Claude Code against a stand-in for Anthropic, with no account, when
`MAGPIE_REAL_CLAUDE` and `MAGPIE_REAL_HELPER` name the binaries; with
`MAGPIE_REAL_PACE=150ms` its stream comes as slowly as Anthropic's, and
both 2.1.337 and 2.1.339 then write each message after its call's result.

A reply that more than one message makes (a late message, Claude Code's
own ToolSearch or WebSearch, a cut stream's retry) tells its client the
last message's input, cache writes and cache reads, and every message's
output (`Usage.after`). Claude Code reads the last reply's three as how
full the conversation is, and each message re-sent what the one before
it had: summed, a reply after a ToolSearch read 1,154,857 cached tokens
for a 577k conversation and Claude Code compacted early (sleepy_shibe on
Discord). The earlier messages' prompts go in `Usage.Deferred`, billed in
the ledger and told apart as `usage.magpie_deferred` on every route and
format (Anthropic, Chat, Responses, and the bridge): `magpie_deferred` is
for billing only and never counts toward context window size, while the
standard input and cache fields remain the last message's context size
(#9584; omitted when there is no `Deferred`). Claude Code's own
`WebSearch` results also increment `Usage.searches`, reported on
Anthropic replies as `usage.server_tool_use.web_search_requests` and on
Chat replies as `usage.magpie_searches` (billing only, never context,
omitted at zero; #9584), while magpie's free `web_fetch` cards count as
none. The translated route's tries (the empty
reply asked again, a loop's re-ask, a cut reply's continuation) and web
search rounds tell their `Deferred` the same way (#5115, #9584). A later message's prompt counts
replace the earlier's, a zero too (`Usage.restart`), so a field the later
one reads nothing in is not left at the earlier's (`TestClaudeOwnCallReplyTellsLastPrompt`,
`TestClaudeTUILateMessagePromptNotTold`, `TestRetriedReplyTellsLastPrompt`,
`TestLaterTryZeroCacheReadNotTold`).

The user's own `~/.claude.json` and `~/.claude` are never written by
magpie (Claude Code writes them, as when it records its onboarding done,
below). Claude
Code asks whether to trust a folder it has not run in; the helper answers
yes only when the bridge sets `MAGPIE_CLAUDE_TUI_TRUST=1`, which it does
for magpie's own working folder or a saved account's config directory,
both magpie's. In the caller's folder under the account Claude Code is
signed in to, the question is the user's: the helper ends there, saying
so (`claudetui.Untrusted`), and the turn goes in magpie's own folder,
told the caller's as any run whose folder isn't here is (`envElsewhere`;
`startTrusted`). Until 11-01 such a run became `-p`; from then until
the fallback it was a 502, which a Claude Code client (paseo) asked again
with backoff, so the chat hung (lwjef on X).
`TestClaudeTUIUntrustedFolderAnswered` holds it.

Before each such run the bridge decides as Claude Code does whether it
would ask (`untrustedHere`, `claudeTrusts` in `claude_trusted.go`), from
the user's own answers in the profile `provider.ClaudeTrustedProjects`
reads (`CLAUDE_CONFIG_DIR/.claude.json` or `~/.claude.json`), so a folder
the user never trusted is never run in and a folder they trust is run in
from the next run on. The rules are Claude Code 2.1.316's, read from its
code (`claudeTrustedBy`): a `projects` key, the path in NFC (forward
slashes on Windows), with `hasTrustDialogAccepted` true for the
repository's main checkout (its root; for a worktree the checkout it was
added from, `claudeMainCheckout`), or for any folder from the run's up
to the repository's root and never past it, so a repository inside a
trusted one is asked about; outside a repository every folder above
counts. The run's folder as written and with links followed both count.
A profile that can't be read is unknown, and the run goes in the
caller's folder as before. A folder Claude Code asked about all the same
is passed over for 10 minutes (`passedOver`, `untrustedFor`). The run
that goes in magpie's folder after the question goes on from the
conversation's saved session (`startRun` keeps it for `startTrusted`).
Before, only the 10 minutes decided: past them, a conversation whose
session was in magpie's folder ran in the caller's again, was told the
whole conversation there, was asked, and was told it all once more in
magpie's folder with its branch dropped, every 10 minutes (sleepy_shibe
on Discord). `TestClaudeTUIUntrustedFolderKeepsItsSession`,
`TestClaudeTUIFolderTrustedLaterRunInAtOnce` and
`TestClaudeTrustedFolders` hold it. The question opens on "No, exit", and a key
sent as it is first drawn can be lost to its being drawn again, so the
helper presses ↓ until "Yes" is the last choice drawn and Enter only once
it has stayed so for 300ms (`ready`, `trustSettle`). Pressing Enter blind
chose "No, exit" in the real gateway, and no run started.

Every run is `-p` only when the Claude Code editor's "Claude Code runs
as" row is on claude -p (`claudePrintMode`; the one row, in the editor and, in magpie web as a gateway, there too), or in the gateway's own
tests, whose fake Claude Codes are `-p` ones (`claudeTUIRuns`, code
`no-shim`). With it On, nothing ever runs as `-p` (the owner, 11-01): the
plan counts a `-p` request as another client's, at about twice the
interactive mode's, and a `-p` run starts without the interactive mode's
cache. A run the interactive mode can't take is refused before any Claude
Code starts (`startRun`), and the request gets an error naming why and
the setting (`claudeTUIErr`, `claudeNotTUIWhy`). The refusal is a 400
(`tuiRefusal`): it is about the request or this computer, the same on
every account, so the fallback doesn't ask the next account and no
account rests for it. Until 11-01 it was a 502, which every account was
asked in turn (#4778: 15 tries across 3 accounts, some rested). Its
words avoid "Models" just before the error's type: "Models ›
Replies…\",\"type\":\"invalid_request_error" read as a model not served
(`provider.ModelUnserved`), which made the 400 retryable again. That is
when (`claudeTUI`, `claudeMachineWhy`) this computer has no Claude Code
path or isn't macOS, Linux or Windows. Nothing a request asks is refused
any more (`claudePrint` keeps an image known by its URL, which
`serveClaudeSubscription` has downloaded before any run, below).

The first exception to "nothing runs as `-p`" with it On is a turn Anthropic
refuses in the interactive mode as a third-party app's: a 400 "Third-party
apps now draw from your extra usage" (#4503), or on a Team or
Enterprise workspace "draw from extra usage" with no "your" (#5645; both
wordings are `thirdPartyIn`). Anthropic judges the agent's
own system prompt, as a whole, there and serves the same prompt to `-p`
(isjiajia01's controlled tests; Raven on Discord: Pi in Cindy through
`group/auto`, every turn refused). When the refusal comes with nothing of
the reply said or sent (`relay` hands it back as `redoAsPrint`,
`redoable`), the turn is asked again once as `-p` (`serveSubscriptionAs`,
`Request.tuiRefused`, `claudePrint` code `third-party`). Anthropic answered
the refused turn nothing, so the `-p` run is its only answer; a turn that
would draw from extra usage would have been served, not refused. The
prompt's fingerprint (`thirdPartyKey`: its first 2KB, the agent's own part
before Pi's working directory) is kept on the bridge for 12 hours
(`thirdPartyFor`), and its next turns start as `-p`, their runs going on
with tool results as a `-p` run does (`wantTUI`). A `-p` run's refusal, a
turn whose reply had begun, and Off are never asked again
(`thirdPartyRefused` says why). Settings' own value is not changed.
`claude_tui_refusal_test.go` holds each case.

A second exception is a turn whose message the interactive mode didn't
take (ok123now on X: magpie v0.1.3901, Windows 10 LTSC 21H2, Claude Code
2.1.316; text worked, a 64×64 PNG was a 502 every try, and the client
asked again and again). The helper pastes an image as its file's path,
and Claude Code takes it as an image only when the paste reaches it as a
paste; a console that passes it on as typing leaves the path as words,
and the helper waited out `pasteWait` and ended. The reporter's lead was
a console that drops the bracketed-paste marks. Claude Code on Windows
reads its console as VT input (`ENABLE_VIRTUAL_TERMINAL_INPUT`; mode
0x208 read from a real claude.exe 2.1.316), and it takes one read of over
800 characters as a paste with or without the marks (`$X=800` in 2.1.316,
`q6=800` in 2.1.281), a path with spaces after it as the image alone.
Windows 10's conhost (10.0.19041) does drop the marks on the way in
(#5061, #5205, measured on 19044 and 19045), and it loses 1024-byte
blocks of a longer write (#5205). So on Windows the helper sends the
path with spaces after it up to 900 characters, over Claude Code's 800
and under 1024 bytes, and no marks (`imagePad`, `imagePaste`,
`TestImagePasteWindowsLength`); elsewhere it stays bracketed. With a
real claude.exe 2.1.316 in a ConPTY on Windows 11 26200, the bracketed
path and the padded one were each taken as `[Image #1]`, and the bare
path with no marks stayed words, as the reporter saw; the helper itself
on that claude.exe, padded and bracketed, put the image in the
transcript. Windows 10 itself is not tried; the padded path doesn't
need the marks. Long pasted text there lost blocks (#5205); words are
now typed in parts under 1KB, the ConPTY below keeps longer writes, and
the whole-message check catches what is still cut. A huge message's
middle is still one paste.
If the interactive mode still doesn't take the image, the
turn goes to `-p` as below, which the plan counts at about twice the
interactive mode's and which starts without the interactive run's
cache; the Routing chip's reason says so. Then the helper answers such a
turn with an error result beginning `claudetui.Unpastable` (the words
`claudetui.ImageNotTaken` for the image; a block it can't paste begins
the same), and the helper ends. With nothing of the reply said, `relay`
hands it back as `redoAsPrint` and the turn is asked again once as `-p`,
which is sent the image itself (`unpastedSaid`, `Request.unpasted`,
`claudePrint` code `unpasted`). An image not taken is kept on the bridge
for 12 hours (`subscriptionBridge.unpasted`, `unpastedFor`): this
machine's turns with an image anywhere in their messages start as `-p`
then, and text alone is still the interactive mode's. A run started as
`-p` for this (`subscriptionRun.unpasted`, `keepsPrint`) goes on with
its conversation for as long as it runs: the prompt suggestion asked
after the turn and the conversation's next turn, taken back from the
suggestion as in [A side question after a reply](#a-side-question-after-a-reply-1638),
are told it as `-p`, only their own messages (`resume`). Before, each
let the run go for a new interactive run told the whole conversation,
and wrote all of it to the cache again: 268k and 313k tokens on the
reporter's conversation (#7556, lshen1120;
`TestClaudeUnpastedPrintRunKeepsItsConversation`). A new conversation
still starts in the interactive mode, but for one that holds a message of
words it didn't take (below), and a `-p` run from before the
interactive mode was turned on is still let go at its next turn. A
branch of such a run's session for tool results another request
answered first (`branch`), and a turn sent again while the run is busy
answering it (`retryBranch`), go on as `-p` too, in a copy of its
session told only their own messages (`savedSession.unpasted`, marked
`unpasted` in `startRun`). Before, each went to a new interactive run
told the whole conversation, which pasted the message again (#7616;
`TestClaudeUnpastedPrintRunsTurnSentAgainBranchesOffIt`,
`TestClaudeForkBranchesOffTheLeadsSession/unpasted`). When the redo can't
run (Off meanwhile, the client gone) the failure is a 400, not a 502
(`bridgeFailed`), so neither the client nor the fallback asks it again.

A long message's refusal can come after `bridgeHeardAfter`, when a
streaming client has had the reply's start and keepalives
(`keepBridgeHeard`). It went into that stream then, where it read as a
502 that passes: the same account was asked again, and the message pasted
again each time, four times in 374 seconds for one of 372,795 characters,
its client gone at 300 (ccdcn on X). Now a turn with nothing in its
stream but that start and those keepalives is handed back as
`redoAsPrint` there too, and `-p`'s reply goes on in the stream the
client has (`Request.begun`, `begunReply`); with any words, thinking or
tool call of the reply sent, it is not, and the refusal is noted as the
400 it is (`noteSaidStatus`). A third-party refusal in a begun stream is
still told. If `-p` fails in that stream, the client is told that once:
the try is marked `askedTwiceHeader`, which `askedInFull` reads as
gateway-routing's `routedThere`, so the same account isn't asked again
while another member still is.

The bridge keeps which message of words was refused
(`claude_refused.go`, `refusedMessages`), for 12 hours (`unpastedFor`)
and 256 messages at most, the oldest let go: the fingerprint of the
conversation up to it (`hashMessages`), one of the message itself to the
letter, and the Claude Code that refused it, never its words. A request
whose conversation holds it starts as `-p`, told again after its client
left as well, and a waiting interactive run isn't told it (`resume`,
`Request.refusedThrough`). An edited or shortened message is another and
is pasted, as is the same one where another Claude Code would run it. It
is kept by the Claude Code and not by the account: what doesn't fit one's
prompt doesn't fit it on the next account either.
`claude_tui_long_test.go` holds each case.

An account Anthropic turned off (its organization disabled, a 400 or
403; on hold, which Claude Code says with no status and `bridgeFailed`
gives a 403; subscription sign-in turned off for the organization; a
flagged account that "can't receive replies from Claude", a 403) is
read as restricted (`claudeAccountOff`, gateway-routing): it rests until
an appeal and the request goes on to the next account or member
(`TestClaudeAccountOffMovesToNextAccount`).
`claude_tui_unpasted_test.go` holds each case, and
`TestShimPaddedImageTakenWithoutMarks` the padded paste on a console that
drops the marks.

Before Windows 11 24H2 the helper doesn't use Windows' own ConPTY when it
can avoid it (#5205; `console` in `internal/tuidrive/term_windows.go`).
Windows 10's drops a paste's marks and 1024-byte blocks of a long write.
Windows 11's before 24H2 (22000, 22621, 22631) parse input 256 bytes at a
time, so a sequence split between two reads comes out as text
(`W_zard` and `Loc_l` in a pasted path, agy-tui's reporter on 22000.2538,
magpie-community/plugins#2072 and #2080), and cap a sequence's numbers at 32767, so
a character from U+8000 on arrives as U+7FFF. Microsoft fixed these in
microsoft/terminal#13667, #16466 and #16470 (Terminal 1.15 to 1.20); 24H2's
conhost (26100) is the first Windows build that carries them
(`wholeConPTY` in `internal/tuidrive/conpty.go`, `TestSystemConPTYCutsByBuild`).
In order: a `conpty` folder beside magpie.exe holding `conpty.dll` and
`OpenConsole.exe`, the user's own; then, below build 26100
(`systemConPTYCuts`), the pair a release carries
(`internal/conptypair`): Microsoft.Windows.Console.ConPTY
1.25.260930003 from nuget.org (MIT, both files signed by Microsoft), the
version 3leg0ocat ran whole on 19044. The release fetches it
(`go run ./build/conpty`, `make conpty-pair` before `release-cli` and
`release-windows`), checks the package against the SHA-512 nuget.org
publishes and each file against its pinned SHA-256, and embeds the pair
(`-tags conptypair`, about 1.2MB per Windows binary). At run time
`conptypair.Ready` writes it to `%LocalAppData%\magpie\conpty\<version>\<arch>`
(temp file and rename) and checks both files there against their pins
before `conpty.dll` is loaded; a file that doesn't match is written again.
Anything that fails leaves the system's ConPTY, as does Windows 11 24H2
and later, whose own takes such a paste whole. A dev build has no pair (`conptypair.Bundled`).

Whatever the console, the helper checks that a message reached Claude
Code whole (`whole.go`, from 3leg0ocat's patch). It took one as sent once
a row of it reached the transcript, whatever the row held, so a cut
message's tail was answered as the message. Now, while a message just sent
waits for its row, the rows' words (a user row's text, a queued message's)
are compared with the words pasted, white space, the `<pasted_content>`
wrapper Claude Code puts round a paste of its own, `[Image #N]` marks and
format characters aside, in place with no copy, and the images are counted.
A row with more images than magpie pasted holds one Claude Code took from
this computer on its own, a file words named or the clipboard's picture:
the turn ends there and is asked again of `-p`
(`TestShimPictureNotSentIsUnpastable`, `TestWholeInImageNotSent`). Only the wrapper is left out (`pasteWrappers`): an
opening tag that ends a line paired by its id with a closing tag that
starts one, the outer pair alone. A paste tag in the message's own words,
a conversation from a client that is Claude Code itself among them, is
compared as its words, id and all, so one lost or changed is a cut
message. Claude Code 2.1.334 escapes such a tag, typed or pasted, by
writing `<\` in place of its opening angle (`<pasted_content>` becomes
`<\pasted_content>`, a fullwidth `＜` becomes `<\` too); that backslash is
taken as the angle where the words go on as a paste tag's name, and
nowhere else (`pasteName`, #8631 by recih; the fixtures are what 2.1.334's
own neutralizer makes of them). A cut message's error counts its
characters without the wrapper (`letters`), and says what kind its row is
short of (`missingFrom`): how many that show, how many of one that shows
as nothing or is part of a letter, by code point, and how many letters
were composed, never a word of the message. Claude Code takes letters in
composed and, on Enter, takes out what shows as nothing: every
`Default_Ignorable_Code_Point` and two signs besides, U+1107F and
U+16FE4 (`takenOut`, #9629 by linxule; the rule was read in 2.1.358's
program). None of that is missing (`asRecorded`,
`TestWholeInTakenOut`), and a message of nothing else is sent as a blank
one is, a "." (`TestShimSendsWordsWithWhatClaudeCodeTakesOut`): there was
nothing left for an Enter to send. What Claude Code answers
meanwhile is held (`hold`) for up to `wholeWait`. A message that isn't
whole ends the turn as `Unpastable` before any of its reply, so the bridge
asks it again as `-p`, as an image not taken; on the system's ConPTY before Windows 11 24H2 the error says a `conpty` folder
fixes it (`cutHint`). `whole_test.go` holds the comparison and the hold,
and `TestShimCutMessageIsUnpastable` a fake Claude Code that loses a long
paste's 1024-byte blocks.

The other exception is Claude Code's auto mode classifier when its own
cache marks keep a long transcript (#5585, #5655; `keptByPrint`,
`claudePrint` code `cache-marks`). The classifier is asked afresh each
call: its system, the user's CLAUDE.md, the transcript so far with its
marks moved on to the newest entry, and the action to judge. Pasted into a
new interactive run, it loses those marks: Claude Code marks only the last
block of what it is pasted, and the classifier's tail changes every call,
so each call read only Claude Code's own prompt (about 69K tokens) and
wrote the whole transcript again, 126K and 132K a call at an hour's 2x
in iamnil's rows. A `-p` run keeps the client's marks (below), so a call
reads what the call before wrote and writes only what is new. `-p` is
counted at about twice the allowance a token, so it is chosen only past
`marksPrintAt`, 64KB of message text before the last mark: with S Claude
Code's prompt, M the marked transcript and D the new part, the interactive
call costs about 0.1·S + 2·M and the `-p` one about 2·(0.1·(S+M) + 2·D),
which meet at M ≈ 15–20K tokens. A shorter classifier, and every other
request, stays interactive; a conversation's later turns go on in their
run, which keeps its own cache, so none of them is moved. Desktop's
classifier, which sends no `X-Magpie-Cache-Marks` header, is parsed for
its marks with the interactive mode on only for this
(`serveSubscriptionAs`). `TestClaudeTUIClassifierKeepsLongMarksAsPrint`
holds it, with and without the header.

A one-shot request that marks nothing itself is the same case without
the marks (`claude_own_marks.go`): no tools, no reply, every message the
user's and every part that goes as the human's words a text, asked
afresh each call with a long text grown at its end and a tail that
changes. DeepSeek Harness's auto review is one (BoxMrChen on X, a fifth
of a week's plan in a morning): its policy as the system, then one user
text of the session's instructions and tool calls so far and the action
to judge. Pasted into a fresh interactive run, or sent by `-p` with
Claude Code's own marks, each call read only Claude Code's prompt and
wrote the whole text again. The bridge cuts such a text into blocks
(`ownCuts`: at a line's end 4–8KB after the last cut, else 8KB on at a
character's start, so a cut depends on the text before it only) and
remembers each boundary by a hash of what comes before it, seeded by the
account, model, system and the other parts of the run's identity
(`ownSeen`, an hour, 32,768 at most). A request that repeats a boundary
of a recent one, at `marksPrintAt` or more of its text with the
interactive mode on, `ownMarksAt` (4KB) when its run is `-p` anyway, is
given magpie's own marks (`ownMarks`, four at most): on the last
boundary an earlier run marked, which it reads; the last it repeats; and
its own last two, which the next call reads. It then runs as a
`clientCache` whose marks are magpie's (`clientCache.own`): `-p` with
`DISABLE_PROMPT_CACHING=1`, `claudePrint` code `cache-marks`, the TTL
the run's. The first long call runs as before (nothing is remembered
yet), the second writes at the boundaries, and each one after reads all
but the last block or two. `TestOneShotReviewsReadTheirCache` sends
eight DSH-shaped reviews through Messages and Chat, the interactive mode
on and off, and models Anthropic's cache over what each run was told;
`TestOneShotOnceKeepsInteractive` holds a paste that repeats nothing
long, and a request with tools, in the interactive mode.

A JSON schema is answered through an answer tool of magpie's
(`claude_tui_schema.go`): interactive Claude Code takes `--json-schema`
and does nothing with it (2.1.316, a real run: its result's
`structured_output` is null), since its `StructuredOutput` tool is
`-p`'s alone, so an interactive run is given no `--json-schema` at all. `serveClaudeSubscription` compiles the schema
(`compileAnswerSchema`: draft-07 unless it says otherwise, as `-p` reads
one; a `$ref` outside itself is refused, never fetched) and adds the
tool, `StructuredOutput` or a numbered name apart from the client's
(`answerTool`), with the schema as its input schema, through the bridge's
MCP server. `mcpCall` checks each call against the schema (`answer`): one
that doesn't fit gets an `isError` result saying why, to be made again,
as `-p`'s is; one that fits is kept (`answerArgs`). At the turn's result
the kept input is the reply's `structured_output`; a turn that ended
without one is told once to call the tool (`answerAsk`), and fails "no
answer fitting the schema" when it still doesn't. Neither the call nor
the words around it reach the client (`r.schema`). A real run (haiku,
11-02) called `mcp__magpie__StructuredOutput` at once, with input that
fit a `pattern`. A schema the compiler can't take is a 400 before any
run (`TestClaudeTUISchemaAnswer`, `TestClaudeTUISchemaAskedOnce`,
`TestAnswerTool`).

The schema is the caller's, and its size says little of what it takes:
1 KB of definitions that each refer twice to the next took hours to
check a call against, and 9 KB of repeated patterns 400 MB to compile.
So compiling it, and each check, has `mostSchemaWork` to spend
(`third_party/jsonschema/room.go`, changed for it). A schema that takes
more is a 400, "it takes too much work to check"; a call that can't be
checked within it is told so and is never the answer. What is wrong with
a schema or a call is told in a few KB (`mostSchemaSaid`)
(`TestAnswerSchemaWorkIsBounded`, `TestAnswerCheckWorkIsBounded`,
`TestAnswerRefusalIsShort`, `TestAnswerNumberPastReading`; large real
ones still fit, `TestAnswerSchemaRoomForLarge`).

No value of a request's goes on a run's command line or in its
environment over `startValueMax` (`claudetui.StartValueMax`, 16KiB):
Linux refuses to start a program with one argument or variable over
128KiB (`MAX_ARG_STRLEN`), Windows a variable over 32K characters. A
long conversation's safeguards grew past it, and every start, the
resume and the replay alike, failed `fork/exec …: argument list too
long`, a 502 for every request after (#6848). The system prompt goes in
files (`--system-prompt-file`), the messages on standard input, `-p`'s
safeguards by `apply_flag_settings`, the interactive mode's in
`guard.json` (above). `-p`'s JSON schema goes in `--json-schema` when it
fits, else with the `initialize` request (`jsonSchema`, as the Agent SDK
hands one over; a real 2.1.316 run answered `structured_output` from
it). Claude Code passes over an `initialize` schema it can't use with
no word of it, where the flag's exits (#3036), so such a schema is
compiled first (`compileAnswerSchema`) and refused with a 400 before
any run. `TestClaudeTUIStartBounded`, `TestClaudePrintStartBounded`,
`TestClaudePrintSchemaPlaces` and
`TestTapPutsSafeguardsTooLargeForTheEnvironment` hold it; on Linux the
old code failed them with the real `argument list too long`.

A first message of any length is sent: a conversation told whole to
a new Claude Code (one older than its session, or a client's own) can
run to megabytes. Its head and tail are typed and its middle pasted
(`typeText`). A real 3MB paste showed `[Pasted text` after 35s, and a
real 500KB one was answered with all of it in the transcript, so the
helper waits for the middle a second per 64KB longer than `pasteWait`
(`shownWait`), and for typed parts a second per 16KB (`typedWait`),
before the next piece or its Enter, and goes on when it still isn't
shown. Until 11-01 words over 400KB were
refused with a 502 (`big`), a bound no paste had been tried at.

`send` then presses Enter `sentWait` (3s) apart until a row of the
message reaches the transcript. An Enter that lands while Claude Code
still takes the paste in is part of it, so the number of Enters grows
with the message: 15 (45s) and one more for every 24KB, a second for
every 8KB (`sentTries`, #6126). Four Enters, 12s whatever the size,
ran out on a 256KB whole-conversation paste a Windows Claude Code took
in 26-30s, and on a 7-line one on a slow ARM64 box; the reporter
measured this window let 256KB and 1MB pastes through. A short turn
still ends on its first row. A message that still isn't sent, or whose
Claude Code ends while it is pasted or sent, is `messageUntaken`: the
turn ends as `Unpastable`, and the bridge asks it again as `-p`, as a
cut message. Before, the helper exited 1 and the turn was a 502 whose
error was the screen's last words, the prompt holding the user's own
message (alien_jambob on X: a diff's lines in the Routing page's
error). These errors say the size, the Enters, the time and Claude
Code's exit, and the rows under the prompt box (`status`), never the
prompt; the helper's screen rows (`claude-tui: screen|`) still go to
the log, scrubbed, and are left out of a run's stderr tail in its error
(`unscreened`, `endedBefore`). `TestShimSendsWhileAPasteIsTakenIn`,
`TestShimUntakenMessageIsUnpastable` (a fake Claude Code that swallows
Enters, or ends on one) and `TestClaudeTUIEndedSaysNoScreen` hold it.

An image known only by its URL is downloaded first
(`fetchURLImages`, in `serveClaudeSubscription`): the helper pastes
files, where `-p`'s Claude Code had Anthropic fetch the URL. It goes
through `publicClient` (public addresses only, as every image fetch), it
must read as an image (`http.DetectContentType`), and the last 32 of at
most 64 MB of base64 together are kept by URL (`urlImageBytes`,
`keepURLImage`, `TestURLImagesKeptAreBounded`), since a conversation hands
the same URLs over each turn. One request has at most 600 downloaded, of
256 MB together. One that can't be had fails the request, saying which
and why; no Claude Code runs it. With the bytes in, the request is an
ordinary one with a pasted image (`TestClaudeTUIImageByURL`). A turn that
runs as `-p` with the interactive mode on (refused or not taken there,
kept for its cache marks, or for auto mode's check) has its images
downloaded too: until then such a turn with one was refused with a 400
(`TestClaudeImageByURLRunsAsPrint`).

Safeguards are taken, each turn's in every request (#4804). Interactive
Claude Code reads `CLAUDE_CODE_EXTRA_BODY` from its own environment as
it builds each request, and nothing outside it changes that once it runs
(2.1.316: a later `apply_flag_settings` or a rewritten `--settings` file
changes nothing it sends). `startRun` puts them in its environment
(`startSafeguards`: all of them when the extra body fits
`startValueMax`, else without the parts Claude Code itself sheds,
`safeguardsKept`, else `[]`, a stand-in Claude Code still sends), and
writes the whole extra body to `guard.json` in the run's temp folder
(`guardBody`; every interactive run has the file, `{}` with no
safeguards), named to the helper by `MAGPIE_CLAUDE_GUARD`
(`claudetui.GuardEnv`). The helper hands it to Claude Code under the
neutral `CLAUDE_TUI_GUARD` (`tapGuardEnv`, as WSL reads it when in WSL)
and strips all `MAGPIE_*` variables from Claude Code's environment. On each
`/v1/messages` request whose body is a string with a `safeguards` key,
`tap.js` reads the file, puts its `safeguards` there in place of Claude
Code's, and sets `CLAUDE_CODE_EXTRA_BODY` in Claude Code's environment
to it (the file without its `effort`) when it fits `envValueMax`
(`StartValueMax`), so the requests after are built with it. A larger
one leaves the stand-in there: what Claude Code starts (its MCP
servers, tools) inherits the variable, and Linux starts nothing with
one over 128KiB. A JSON parse and stringify of a 2.1.316 body is byte for byte
the same, so the request is what Claude Code sends with that variable.
At the first such request, or the first of the main turn's
(`x-claude-code-request-class: main`), it writes `guard.json.live`. `setSafeguards` replaces the file (temp file and
rename) before the turn or tool results go to the run, and the run goes
on, its cache too: an auto-mode tool loop's classifier context grows by
a `prior_turn_context` entry each batch, and restarting for that began
a new run for every tool round, each writing the whole conversation to
the cache again (3 to 10 times the cost;
`TestClaudeTUIToolLoopCarriesEachBatchsSafeguards`,
`TestTapPutsTheGuardFilesSafeguards`). A changed safety beta, or
safeguards appearing or going, still restarts.

The level a remote client asks reaches `--effort` from every route: Messages
(`thinking` budget, `output_config.effort`, and the last turn's
`output_config` when the request's own names none), Chat (`reasoning_effort`,
else `reasoning.effort`, `output_config.effort` or a `thinking` budget, as a
relay turning a Claude client's request into Chat may put it) and Responses
(`reasoning.effort`) (`TestClaudeBridgeTakesTheEffortOfEveryRoute`).

A turn asking another effort goes on in its run too (#5584). The `-p`
run is told it by `apply_flag_settings` (`setEffort`, #502). The
interactive mode takes another level only from a person typing
`/effort`, and 2.1.318 saves that as the default for new sessions
(`modelSettings.<model>.effortLevel` in the settings of the account's
folder, the user's own `~/.claude/settings.json` for Claude Code's own
sign-in; only `max` is the session's alone), and reads a `--settings`
file once, as it starts. So `setTUIEffort` writes the level beside the
safeguards in `guard.json` (`tellGuard`, from the run's safeguards and
`effort`; none while it is the `--effort` the run started at,
`ownEffort`), and `tap.js` asks each main request at it in
`output_config.effort`, leaving Claude Code's other requests (titles,
summaries, its classifiers) as they were. That is the one field
Claude Code's own `/effort` changes in its requests: on the real
2.1.318 with Haiku 5.5, the turn after one asked high in place of
medium read the whole conversation from the cache (55,392 tokens read,
41 written; the turn before, 55,308 and 84). The level is the request's
own, as `--effort` takes it, not fitted to the model as Claude Code
fits its own: one the model refuses (claude-haiku-4-5 answers "API
Error: 400 This model does not support the effort parameter.") fails
that turn, which lets the run go (`ended`), and the turn asked again
starts a Claude Code at that `--effort`. A run without a `.live` file,
or a turn asking Claude Code's own level (`""`) of a run started at
another, is let go, the log saying why, and the turn starts a run anew
(`TestClaudeTUIEffortChangeGoesOnInItsRun`,
`TestClaudeTUIEffortChangeWithoutTapStartsAnew`,
`TestClaudeTUIEffortRefusedStartsAnew`,
`TestTapAsksTheGuardFilesEffort`).

A turn asked fast goes in Claude Code's own fast mode (k0255947 on X:
a Claude subscription had none in magpie): an Anthropic client's
`speed: "fast"`, a Chat or Responses client's `service_tier: "priority"`
(Codex's Fast), or magpie's own pick (the bolt, a group member set Fast,
the model's speed in Model settings), which `withFast` puts on the body
as for a key (`provider.CanFast` is true for a Claude account's model
`ClaudeFast` names: Opus 5.5, Opus 5 and Fable 5.2; Opus 4.8's was taken
away on 11-30). `claudeRunsFast` decides it per turn: asked fast, a
model with fast mode, and not while magpie spends no extra usage on the
account (`provider.ClaudeExtraHeld`: Spend extra usage off, or the
account's Usage credits cap reached), since Anthropic bills a
subscription's fast mode to its usage credits alone; held so, the turn
goes at the usual speed and the log says why. A run starts with
`fastMode: true` in its `--settings` (`claudeFastRunSettings`), which
Claude Code reads as its `/fast`, and every run sets
`CLAUDE_CODE_SKIP_FAST_MODE_NETWORK_ERRORS=1`, so a fast-mode check
that can't reach Anthropic doesn't turn it off. The request is real
Claude Code's own, with its `speed` and beta; the log's tier says
`fast` (`noteWireTier`). A later turn asking the other speed goes on in
a `-p` run, told by `apply_flag_settings` (`setFast`); the interactive
mode reads `fastMode` only as it starts, so its run is let go and the
turn starts one anew (`TestClaudeRunGoesFast`,
`TestClaudeRunFastOnlyWhereItCan`, `TestClaudeTUIRunGoesFast`,
`TestClaudeFastPick`). Not covered: whether the account may use fast
mode at all (usage credits on at claude.ai, and on Team or Enterprise
an Owner's say), which only Anthropic's answer tells.

A run with no `.live` file (no tap, a Claude Code not on
`FetchSession`, or no request yet) can't be given them. Its classifier
context also carries parts that change on nearly every request, the
ones Claude Code names as variable and sheds over its 256KB budget:
`prior_turn_context`, `system_reminders`, `artifacts`,
`text_provenance`, `shed`, Chrome's tabs, and git's status, remotes and
error. `safeguardsKept` leaves those out of the comparison (git keeps
cwd, root, branch and default branch), and such a run whose turn
differs only there goes on with the context it started with
(xybio; `TestClaudeTUISafeguardsVaryingPartsKeepTheRun`). The server
classifier then sees those parts as they were when the run started. A
rules, permission-mode, auto-mode, folder or branch change
still restarts. The `-p` run takes every change in place
(`apply_flag_settings`). Client cache marks are taken too, but not kept: the
helper pastes the words without their marks, so the run keeps Claude
Code's own prompt caching (no `DISABLE_PROMPT_CACHING`, no client tail)
and the reply reports every client mark as dropped
(`clientCache.pasted`), except a long classifier's, which runs as `-p`
for them (`keptByPrint`, above; see
[Client-placed cache marks](#client-placed-cache-marks-1717)).

The gateway's log says which (`claude: not the interactive mode: …`).
A refused request never ran, so it isn't the editor's last request
(`noteClaudeRun`). The model test's and warm-up's "hi" (`askClaude`) goes
through the helper too (`askClaudeTUI`), in stream-json, and its stdin is
closed at the first result. Reading the plan's allowance (`/usage`,
`claudeUsage`) never starts the interactive mode, on or off: it runs
`claude -p /usage` (`claudeUsageArgs`, #5582). The interactive Claude
Code 2.1.316 sends a model request as it starts, before anything is
typed (`probeQuotaStatus`: haiku, `max_tokens` 1, content "quota"),
unless `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC` is set, which also
keeps `/usage` from loading ("Failed to load usage data"). That request
counts, so on an idle account it started the five-hour window: from
v0.1.2635 to the fix, magpie's reads at its start and as a window ended
opened the user's window with warm-up off (recorded behind a proxy that
answers everything itself). `-p` sends that request only when
interactive, so its `/usage` asks the usage endpoint alone
(`/api/oauth/usage`), and for a subscription's sign-in (the
`user:profile` scope) prints the plan's windows as the lines
`provider.parseClaudeUsage` reads. Only a sign-in without that scope (a
setup-token, which magpie never reads, or an API key) gets the session's
cost instead. `TestClaudeUsageStartsNoInteractiveRun` holds it.

The text omits the extra-usage cap. The same run prints `--output-format
json --verbose` (`claudeUsageArgs`), whose messages carry
`usage_report.rate_limits.extra_usage` (cap and spend in cents);
`claudeExtraUsage` turns an enabled one with a cap into one more line
(`provider.ClaudeExtraLine`), read as the "Usage credits" window: an
`Aside` row with the month's spend over the cap, which never marks the
account used up. It is not the prepaid balance (a separate endpoint magpie
does not call), and only Anthropic decides whether a request spends it
(X, Shinji_Zl). Tried against fakes only; the owner's account has extra
usage off.

The text draws the session and the weeks from the endpoint's `five_hour`
and `seven_day` fields, and from `limits[]` only the rows of kind
`weekly_scoped` with a model. The same `usage_report.rate_limits.limits`
carries every row as the server sent it (`kind` `session`, `weekly_all`
or `weekly_scoped`, `percent` 0-100, `resets_at` ISO 8601). When the text
drew no window, `claudeExtraUsage` adds each such row as /usage's own
line (the reset as written, which `claudeResetTime` reads), and an empty
`limits` (the server reported no meters) as
`provider.ClaudeNoLimitsLine`, read as a text row "5-hour and weekly
limits: None on this plan". `limits: null`, or `rate_limits: null` (the
fetch failed, or the token lacks the profile scope), adds nothing, and
the subscription line alone still reads as "temporarily unavailable"
(`errClaudeUsageUnavailable`), unless what Claude Code saved of the
account's organization (`.claude.json` `oauthAccount`) names a seat it
holds no rate limits for: `seatTier` `enterprise_usage_based` or
`billingType` `usage_based` (Claude Code's `vmr` and `fD`,
`claudeUsageBased`). A Claude Enterprise seat read as "temporarily
unavailable" before (@andy_chen1997 on X). Built from Claude Code
2.1.328's schema and handling; no Enterprise account was tried
(`TestClaudeUsageRows`, `TestClaudeEnterpriseUsage`,
`TestClaudeUsageBasedSeat`).

A turn's run (`claudeRunEnv`) is not given
`CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC`, which the one-off runs above
keep (`cleanClaudeEnv`). With it, or `DISABLE_TELEMETRY` or
`DO_NOT_TRACK`, Claude Code 2.1.316 reads none of its feature flags, and
one of them (`tengu_curious_tower`) is Message Threads: a turn sends only
what came after the last reply. Without it every turn sent the whole
history again, every image in it (#5963, nylesssssssss: with a ~3 MB PNG,
672 KB on each of four turns; 737, 6, 3 and 3 KB with the flags read, on
a real Team account behind a counting proxy). Nothing forces threads:
`CLAUDE_CODE_TETHER_LIVE`, which turns them on whatever the account's
flag says, is never set, and an account Anthropic hasn't given threads
sends whole, as its own `claude` does. Updates and error reports stay off
(`DISABLE_AUTOUPDATER`, `DISABLE_ERROR_REPORTING`); Claude Code's own
telemetry goes as a plain `claude`'s does, unless the user turned it off:
a quiet variable set in magpie's environment or in their Claude Code's
`settings.json` env is given to the run as they set it, and the run then
reads no flags. An interactive run sends Claude Code's quota request as it
starts, right before the turn's own. `TestClaudeRunReadsItsFlags` holds it.

A turn's run also waits on magpie's MCP calls for as long as the caller's
tool takes (`claudeToolWaitVars`): `CLAUDE_CODE_MCP_AUTO_BACKGROUND_MS=0`
and `CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT=0`, and `cleanClaudeEnvTTL` strips
any inherited `MCP_TOOL_TIMEOUT` so a shell-level timeout meant for the
user's own MCP servers does not cut off magpie's `--strict-mcp-config`
bridge helper (verified on Claude Code 2.1.340: with `MCP_TOOL_TIMEOUT`
unset and no per-server `"timeout"` in `--mcp-config`, a 65s stdio MCP call
completes; `MCP_TOOL_TIMEOUT` or a per-server `"timeout"` in milliseconds
imposes a hard wall-clock limit per call while `"toolTimeoutMs"` is
ignored; `TestCleanClaudeEnvRemovesMCPToolTimeout`). The caller runs the
tools and
has its own timeouts. Interactive Claude Code 2.1.322 otherwise moves a call
still running after 120s to the background ("is still running after 120s.
It was moved to the background as task …") and its model goes on without
the result. The result then reaches the run while the model's next step is
being written, and the caller's turn got a reply with `finish_reason:
tool_calls` and no calls in it. The run went on making calls no client was
shown, each moved to the background 120s later, until it was killed (Pi:
29 such replies in 1341 turns after a tool of over 120s, none in 38735
after a shorter one). Claude Code also aborts a call that sent nothing for
30 minutes ("sent no response or progress for 1800s"). Measured on
`claude -p` 2.1.322 with a stdio tool that sleeps (`-p` backgrounds only
with `CLAUDE_AUTO_BACKGROUND_TASKS=1`, interactive mode always): a 4s
background limit moves a 15s call to the background, `0` gets its result;
a 5s idle limit aborts a 70s call at the 30s check, `0` gets its result. A
value set in magpie's environment stays. `TestClaudeRunWaitsOnToolCalls`
holds it, by -p and by the interactive mode, and
`TestClaudeToolWaitVarsReachWSL` that a run in WSL is handed them.

The same move delayed an answer. Pi's `ask_user_question` waited on its
user past 120s, was moved to the background, and the model wrote a bash
call past it that no client runs. The user's answer reached the run at once
but the model only once the bash call was moved to the background too, its
own 120s later (~113s after the answer, FunnyPartMent on X). Measured on
2.1.316 against a fake Anthropic API and a stdio tool that takes 10s: with
a 3s limit (interactive mode) or 8s (`-p`) the second call was written and
the result came only as a task notification once that call was moved too;
with `0` the model had the call's own result at 10.0s, by both, and no
second call was made. `0` also turns off the move Claude Code makes to hand over a message
that arrived mid-call (`isMcpCallMovableWithoutTimer` reads the same
value).

The helper still takes a typed `/usage`, and nothing of magpie's sends it
now: it is told `{"type":"command","command":"/usage"}`, types it, waits for the
panel's windows ("NN% used", `commandSettle` still) and closes it with
Esc. A panel with no window (its words saying why) is taken as drawn only
once its Settings tabs show and nothing is loading (`usageDrawn`), still
for three `commandSettle`s: Claude Code draws its banner and folder again
first, which stays still while a slow /usage loads, and taken as the
panel it was read as an allowance's error (ikunbots on X, v0.1.2738).
With no panel by `commandWait`, the result is an error saying what was
last drawn (`TestShimWaitsPastTheBanner`, `TestUsageDrawn`). Its result (`local_command: "usage"`) says each window as -p's lines
do, "Current session: 99% used · resets 7pm (Asia/Shanghai)" (`usageText`,
tested on the bytes Claude Code 2.1.316 drew, `testdata/usage-2.1.316.bin`),
for `provider.parseClaudeUsage`.
The helper reads the screen as a terminal shows it (`tuidrive.Grid`,
[`screen.go`](../../internal/tuidrive/screen.go), 200 by 50, the size
the pseudo-terminal and Windows' pseudo console are made, from one
`tuidrive.Cols`/`tuidrive.Rows`; an 80 by 24 grid of the 200 by 50 Unix
terminal drew the panel's rows over one another, #4988), beside the stream:
Windows' pseudo console sends only the cells that changed, skipping one
that holds the same letter ("Settin\x1b[1Cs"), and a window drawn only
for a moment is kept as it looked (`panel`). The panel is drawn before
its figures, "Loading usage data…" while Claude Code asks for them: the
helper waits that out (to `commandWait`), presses "r" once on "Error:
Failed to load usage data", and a panel that still has no figure is an
error result, "/usage couldn't load the plan's usage: …". Before, 3s
still on "Loading usage data…" was taken as drawn, and the panel's frame
was told as the figures, which the card read as an account with no
allowance (Seagull fries, Windows 11; `TestShimWaitsForUsageFigures`, on
the bytes the pseudo console passed on for a real 2.1.316,
`testdata/usage-loading-win-2.1.316.bin`, `usage-failed-win-2.1.316.bin`).
The provider keeps the account's last reading on that error
(`claudeUsageUnknown`, as for Claude Code's own "temporarily
unavailable"), and a panel with no figure otherwise is "Claude Code's
/usage showed no usage figures: …", never "told no allowance", which is
kept for an account Claude Code refuses (`claudeUsageDenied`, matched by
`claudeDenied`, which drops "(not your usage limit)" and the request
counts first). That error names the panel's own text from its tabs on,
or its "Error: …" line (`usageWhy`, `usagePart`), never the banner and
folder drawn above it. A panel drawn whole, with its Session tab and no
error, loading or stale mark, that has no "Current session" or "Current
week" is an account with no window started yet: Anthropic leaves a
window out until the request that starts it. Its result is
`NoUsageWindow`, and the card shows the five-hour window unused, with no
error (`TestShimReadsUsageWithNoWindow`, `TestClaudeUsageNoWindowStarted`;
koohoko5924 on Discord, a Claude Enterprise account, on panels built from
2.1.316's strings, not captured). The Usage endpoint's own errors
("temporarily limiting requests to the usage page", "rate limited
until …") are failures as "Failed to load usage data" is
(`TestShimToldWhyUsageFailed`).

These one-off interactive runs (`askClaudeTUI`) work in
magpie's shared work folder (`oneOffDir`: `claudeWorkDir`, a fresh temp
folder only when it can't be made), where the helper may answer the trust
question, so a config directory holds one trusted entry for it instead of
a new `magpie-claude-<n>` entry each read (#4830, mydosu): 67 had piled up
in one `~/.claude.json`. Entries left by older magpies stay; magpie
doesn't write that file. In a saved account's config directory, magpie
writes the folder's entry itself before each run there (`trustWork`,
`provider.ClaudeTrustFolder`), and so before a bridge run of that
account in magpie's folder: on mydosu's Windows (#4830) the helper's
answer was never recorded there, and every read of the account waited
out its time on the question. The entry is keyed as Claude Code 2.1.316
looks a folder up (`claudeTrustKeys`): the path in NFC, with forward
slashes on Windows (`C:/Users/<me>/AppData/Local/Temp/claude-work`),
also with its links resolved (`/private/var/…` on a Mac), and the WSL
mount path for a Claude Code in WSL. Only a direct child of
`claude-accounts` is written, never `~/.claude.json`; every other key
is kept, a file that can't be parsed is left alone, and a run's own
fallback folder isn't recorded. The run's own session file in that folder is
removed by the `session_id` the helper's init line names (`dropOneOff`),
so the folder's project doesn't fill with "hi"s. The helper is told when
its caller stops waiting (`claudetui.DeadlineEnv`, the context's deadline
less `oneOffMargin`, at most a quarter of what is left) and ends then on
its own, saying what Claude Code hadn't done and the rows under its
prompt, or that nothing was drawn ("Claude Code hadn't drawn /usage's
panel in the 16.9s its caller waits for it; under the prompt: …"). That
line never quotes the screen itself: at a deadline the prompt and the
transcript hold the message and the answer under way, and the line is in
the stderr tail the 502 carries; the screen goes on the `screen|` rows
after it, which `unscreened` drops (`late`, #9355). Killed at the deadline instead, it said nothing, and on Windows the
reading's error was "exit status 1" alone. A run that still says nothing
is "Claude Code's interactive mode said nothing before magpie stopped
waiting for it" (`oneOffErr`), and the card says the reason
(`quotaError`'s "Allowance unavailable: {why}"), its full text kept for the
tooltip. A question about trust left unanswered at the deadline is named
with its folder ("Claude Code asked whether to trust <folder>, not answered
in the 16.8s …"), where it said "showed no prompt" before (#4830). A failed
run also goes to app.log (`logOneOff`: "claude: a test on haiku of saved
account <dir> failed: …"), with the helper's whole reason, which the card
clips to 300 bytes, on one line: the home folder and any
`/Users/<name>` or `C:\Users\<name>` become `~`, secrets go through
`redact.Scrub`, and past 800 bytes it keeps the first 300 and the last 500,
so the end of the last screen stays. The `-p` asks keep a temp folder
each, which they remove: `-p` asks nothing about trust.

The Claude Code provider editor's "Claude Code runs as" row
(`claudeModeRow` in app.js, drawn by claudemode.js, which it loads with
its first read) is a switch between Interactive mode (TUI) and claude
-p: pressing one saves `claudePrintMode` (`savePrefs`) and reads the mode again.
It is the only control for it: Settings' second row, which wrote the same
setting and was the one that worked in magpie web (the editor's was
disabled there, and read as a switch that doesn't switch), is gone
(Anotiaww on X, `claude-tui-setting.test.cjs`). Hovering or focusing it opens what tells the two apart. It
reads `GET /api/claude/mode` (`gateway.ClaudeModeNow`) as the page
opens, kept 30 seconds and dropped when the setting changes, not in
`/api/providers`' polls. What decides it for every run on the machine is
`claudeMachineWhy`, whose codes the page words: `off` (the setting),
`missing` (no Claude Code found), `os` and `no-shim`. Beside
the switch: turned off, that every request runs as claude -p; on where
the interactive mode can't run, that Claude requests fail, and why;
otherwise the last request, when it was the interactive mode's. Under
it, while the interactive mode is on, `ccNotes` says which models'
replies come whole and that auto mode's requests run as claude -p, when
they do ([A model served to newer Claude Codes
only](#a-model-served-to-newer-claude-codes-only-claude_newergo)). A
subscription with Only switch serves nothing through magpie and shows no
row.

A turn the interactive mode can't take ends the run, and the next starts
anew: a turn that takes earlier turns back, an effort change its tap
can't ask (see the safeguards above). A run given up on
(`letGo`) is not taken back, since the interactive mode can't answer a
control request to stop a turn.

A config folder whose onboarding isn't done (one only `-p` ran in, or
the account Claude Code is signed in to where `claude` was never run,
#4817, steven_4422 on Discord) shows its first-run screens before the
prompt. The helper goes through them as a person would (`ready`,
`onboard`): Enter on the text style (the default kept), Enter on the
security notes (`firstRun`), and Esc on whether to set up the terminal
(`terminalSetup`, shown for a TERM_PROGRAM it knows, such as
Apple_Terminal or vscode), so that nothing of the user's terminal is set
up. Each key goes once its screen has stayed drawn 300ms (`trustSettle`).
Claude Code then records the onboarding done itself (2.1.316:
`hasCompletedOnboarding`, `lastOnboardingVersion`; magpie writes neither
in the user's folder),
and later runs show none of it. Until this change the notes ended the
run, so with the interactive mode On every request and the `/usage` read
failed until the user ran Claude Code once by hand. A screen still shown
after three answers (`onboardTries`) ends the run, saying to run Claude
Code once in a terminal. `TestShimGoesThroughOnboarding` holds it.

When resuming a long or inactive session, Claude Code's interactive mode
can also show a confirmation dialog before its prompt: the cold-resume
quota warning (`Resume this conversation?`, `tengu_amber_tally`) or the
older-session summary offer (`We recommend resuming from a summary.`, or
`Resuming from a summary uses less.` from 2.1.332 on,
`tengu_gleaming_fair`). `ready` recognises both by their option rows at
the foot of the screen (`resumeDialog`) and sends Esc once settled
(`onboard("resume", "\x1b")`) so the full session resumes as-is without
starting a new conversation or compacting
(`TestShimResumesPastResumeDialogs`, `TestResumeDialogRecognition`). If a
`claudeTUIErr` still reaches the gateway with a TUI screen excerpt
mentioning a usage limit, `quotaSaid`, `bridgeFailed`, `streamStatus`,
`failure` and `retryable` recognise `claudeTUIErrLead` so the error is
never misclassified as a `429`/`failQuota` account limit or retried on a
`400` `tuiRefusal` (`TestClaudeTUIErrNotMisclassifiedAsQuota`).

If the interactive Claude Code doesn't start or show its prompt within 45
seconds (`claudetui.ReadyWait`), asks how to sign in (`signIn`: a
Claude Code signed in for `-p` only, as in a container given
`CLAUDE_CODE_OAUTH_TOKEN`), stays on its first-run screens, or asks
about a folder the user hasn't trusted, the helper ends, saying why on
its stderr and in its exit (`fail` in `Run`). It never becomes `claude
-p`. Until 11-01 it did, and wrote `<cache>/magpie/claude-tui-broken`,
after which every run went `-p` for up to a day; that mark is no longer
written or read, and one left on disk does nothing.

The helper answers the bridge's `initialize` only once the prompt is
shown and Claude Code has listed the tools of magpie's MCP server. Claude
Code connects its MCP servers beside its prompt, and a first message sent
at the prompt was answered without the agent's tools (MinhuWang on X, a pi
agent whose tool server was slow to load; with the server held 8s, the
real 2.1.309 answered as if it had none). So `startRun` gives
`claude-mcp-helper` a third argument, `listed` in the run's temp folder,
which it writes once it has answered `tools/list`
(`claudetui.MCPCommand`), and `ready` reads that path from the run's
`--mcp-config` (`mcpListed`) and waits for the file as well as the prompt,
within the same 45 seconds; past them it ends, saying the tools weren't
listed. The model test's and warm-up's runs have no such server and don't
wait. `TestShimFirstMessageWaitsForTools` and
`TestToolsListedFileWritten` hold it. So the bridge waits for it `tuiInitWait` (`ReadyWait` and twice a
control request's 10s), not the 10s of any other control request. With
10s, a Claude Code slower than that to start (2 vCPU in Docker) was ended
as the helper waited, and every try was answered 502 "Claude Code has
not answered magpie's initialize request in 10s" (#4504). A helper that
answers nothing even then is ended (`tuiNoStart`), and the turn fails
saying the interactive mode didn't start; the next turn tries it again.
So does a helper that ends saying why Claude Code didn't come up ("claude-tui:
…"), unless Claude Code ended itself first (`claudetui.EndedEarly`, as one
that can't load its session does): a new Claude Code told the whole
conversation waits on the same thing, and the turn was answered 502 after
twice 45s (sowhynot). `TestClaudeTUINoPromptNotTriedAgain` holds both.
A Claude Code that drew nothing in that time (0 bytes read) is said with
what it runs meanwhile, asked of the kernel (`undrawn`, macOS and Linux;
not of `ps`, whose answer can come after the caller is gone, #11233): its
Keychain read of its sign-in, `security find-generic-password`, has no
time limit in Claude Code, and one held by a Keychain window or a locked
keychain is named with what to do; any other command is named by its
program alone, never its arguments. The helper doesn't end early on 0
bytes: a Keychain window may still be answered, and Claude Code bounds its
own network waits (about 30s) before it draws.
`TestShimSaysWhatAnUndrawnClaudeWaitsOn` holds it.

## Why turns go on in one run

A run started anew is told the whole conversation in one user message
(`renderClaudePrompt`), a prefix the prompt cache has never seen, so the
conversation is written to the cache again and its images are sent again.
That message holds the history in blocks of `historyChunk` messages, and a
conversation with no history (no reply that calls no tool, as a sub-agent's
loop of tool calls that Claude Code's AgentSummary asks a summary of) has
its every message but the last chunked instead; the turn to answer after a
history is not chunked, and image blocks count toward Anthropic's 20-block
lookback. On the default path (`clientCache == nil`), Claude Code's own
prompt caching stays on and uses all four of Anthropic's `cache_control`
slots from a run's second request on (two on its system prompt, two on its
last messages), so magpie places no `cache_control` mark in that first
message (#7420); a `-p` run with client marks (`clientCache != nil`:
`X-Magpie-Cache-Marks: client` or `classifierClientCache`) disables Claude
Code's own caching (`DISABLE_PROMPT_CACHING=1`) and still marks the last
whole chunk whenever a slot is free.
A turn that goes on in the run that had the last one is told only the
messages since (`renderClaudeTurn`), and Anthropic reads the rest from the
cache.

A run keeps its prompt cache as long as the user picked for Claude Code's
main conversation (`claudeRunTTL`): `FORCE_PROMPT_CACHING_5M`, then
`CLAUDE_CODE_PROMPT_CACHE_TTL`, in magpie's environment or settings.json's
`env`, then settings.json's `promptCacheTtl` (the Agents page's "Prompt
cache · main conversation"), and an hour with none of them, as Claude Code
writes it on a subscription within its limits. With no pick, a run uses
five minutes when Claude Code last said the account is spending overage
(`isUsingOverage` in its `rate_limit_event`, kept by
`NoteClaudeLimitsWithOverage`) and an hour otherwise. The run is given its
lifetime as `CLAUDE_CODE_PROMPT_CACHE_TTL` (`cleanClaudeEnvTTL`; a saved
account's Claude Code reads its own folder's settings, not the user's), and
magpie's own marks in a one-shot text are as long (`Request.runMark`). A
session a run goes on from keeps the lifetime it started with
(`cachePrefix.ttl`; one saved before it was kept is an hour's). Until 11-07
every run was given 1h whatever the pick (linkaww).
`TestClaudeRunKeepsTheUsersCacheTTL`,
`TestClaudeOverageStartsWithoutPickAtFiveMinutes`. Every `savedSession`
carries its run's `cachePrefix`: the shelf's (`shelve`), and the branches
cut from a live run's session for a fork's turn (`branch`), a turn sent
again while its run is busy (`retryBranch`), a new turn after a reply its
run went on from with another (`turnBranch`) and the turn after the
interactive mode's side question (`branchAt`). Up to v0.1.3266 the three
branches then made carried none, and their runs went back to an hour
under a 5m pick (linkaww); `everyRunKept5m` in the fork, busy-retry, turn
branch and side question tests.

`branch` also takes a side request that sends the conversation whole with the
calls its run still waits on dropped, and the words before them kept: Claude
Code's AgentSummary (#6128). The last reply then has no call to find a line
by, so the run is the one with a call line whose conversation is the one
before that reply, and the session is cut before its first call line
(`cutBefore`). Before, such a request was told the whole transcript by a new
Claude Code (90K to 160K cache tokens written for a label). A client that
prunes its history sends a finished turn the same way, as its last words
alone, so the line says whose reply it is (`callLine.reply`): a key of the
system prompt the turn was asked under and the words said before its first
call (`replyKey`). A reply with another key is no side request of that run,
and is told whole. Taken as one, the reply was cut away, and of conversations
begun with one first message a request could go on in another's session,
under its system prompt (#11896, connect-kai;
`TestClaudeHistoryWithoutItsFinishedCalls`). A side request under a system
prompt of its own is told whole too. When no branch is
found the log says why, by structure only: `no branch of a run's session for
this request: <reason>`.

A new run (and one started from a transcript, `replaySession`) picks its
lifetime with `runTTLFor`:

- `FORCE_PROMPT_CACHING_5M` on this computer gives 5m, as Claude Code
  does.
- A request whose marks name an hour (`askedCacheTTL`,
  `Request.askedTTL`: the longest TTL marked on its tools, system,
  messages or the request itself) gets an hour: its client picked it.
- Else the pick of the user of the computer the request's Claude Code
  runs on (`Request.pickedTTL`, `claudeTTLOf`). For Claude Code on this
  computer (its token or `claude-cli/` User-Agent from loopback,
  `caller.claudeHere`), it is this computer's, read as `claudeRunTTL`
  reads it. For a request another magpie passed on, it is what that
  magpie named in `X-Magpie-Claude-Cache-TTL` (`ClaudeCacheTTLHeader`):
  `5m`, `1h`, or `default` for no pick. Claude Desktop (`claude-desktop`)
  with no such header is `default` too: its gateway key makes Claude Code
  mark 5 minutes with no ttl, which says no pick (`TestClaudeDesktopRunKeepsAnHour`).
  `passOnCaller` sends it on every
  request to a Remote magpie whose caller is Claude Code here, or that
  came with it. `callerFrom` takes it from a `magpie/` request alone, and
  `withCaller` takes it off what comes in, so no vendor is sent it.
  `default` gives `claudeRunTTLFor`: this computer's own pick, else five
  minutes when the account was last seen spending overage, else an hour,
  as Claude Code keeps it on a subscription. The overage state comes from
  Claude Code's earlier `rate_limit_event` or `/usage`; a first run with
  neither has no overage to read.
- Else the marks decide, five minutes for a mark with no ttl. That
  reading is Claude Code's alone (by its `claude-cli/` User-Agent, or
  the agent another magpie named), whose 5m pick is a mark with no ttl,
  and an opted-in client's (`X-Magpie-Cache-Marks: client`). Any other
  client's marks that name no ttl are the API's default, not a pick
  (`bareMarksNoPick`, `Request.bareTTL`), and its run goes on to
  `claudeRunTTL`: a third-party desktop assistant's `{"type":"ephemeral"}`
  gave every run `CLAUDE_CODE_PROMPT_CACHE_TTL=5m`, and a chat paused
  past five minutes wrote its whole prompt again (#8260). Its explicit
  `"ttl":"5m"` is still kept.
- Else `claudeRunTTL`.

A caller that is Claude Code itself already sends a whole Claude Code
prompt, so its run is lean with the setting off too
(`sendsClaudeCodePrompt`). Its User-Agent is Claude Code's
(`claudeCodeAsks`, which takes the one another magpie names), and its
instructions, the billing line left out, are laid out as Claude Code's
own (`isClaudeCodePrompt`), each part matched whole and in its place: one
of the three identity lines on a line of its own, one of Claude Code's
openings (its default, the Output Style one and 2.1.316's rewrite), the whole security paragraph on its own lines, and a `# `
section after it. Kept, the run's own prompt went before the caller's,
which is the same prompt again: Anthropic was sent Claude Code's prompt
twice on every request. Lean, it is sent once, the caller's whole, with
whatever its user appended (`--append-system-prompt`, an SDK preset's
`append`), and the run's billing and identity lines stay; the CLAUDE.md
Claude Code puts in its first message is told as before. Measured by the
contributor (#7474) on 2026-11-22 with Claude Code 2.1.330 as both the
client and the run, the same request as `-p` captured both ways and
counted on Opus 5.5: 7,812 input tokens appended, 5,627 lean (2,185
fewer). Everything else keeps the run's prompt, the caller's told after
it whole: a title ask or a subagent (the identity line before another
prompt), an Agent SDK app's own system prompt, a prompt that names
Claude Code or quotes its security line, Claude Code's cut short or
edited inside the security paragraph, and the same prompt sent by any
other client. A Claude Code release that rewords any of these parts is
missed, which costs the duplicate tokens again and nothing else; one
cut short after its first section still counts. A conversation's run
started before this, with Claude Code's prompt, takes no more of its
turns: the next one starts a lean run told the history, once ("system
prompt mode changed"). The run's identity line is followed by the
client's, as with the setting on.
Tested by `TestClaudeCodeClientPromptIsNotSentTwice`.

Claude Code marks five minutes with no ttl, whether its user picked them
or it is its default off a subscription (2.1.316: the marker names a ttl
only for an hour). So marks can't tell a 5m pick from no pick, and an
unmarked side call (Haiku's title, the classifier) says nothing at all.
Up to v0.1.3255 a remote relay wrote an hour's cache for a Mac set to 5m
(Linka). From v0.1.3256 the marks decided, so with nothing picked every
relayed write was five minutes, while a 5m pick still had its unmarked
side calls written for an hour (linkaww). The header carries the pick
itself. A settings.json that can't be read or parsed names no pick
(`claudeSettingsKnown`), and the marks decide as before. Not seen by
magpie: a pick made only in the shell Claude Code was started from, or
in a project's `.claude/settings.json`. Such a client is sent `default`,
an hour, unless its marks name an hour. A Claude Code that goes straight
to a remote magpie, with no magpie of its own, sends no header, and its
marks decide as before. Chat and Responses requests carry no marks and
keep `claudeRunTTL`; warmup and usage runs have no request and keep it
too (`cleanClaudeEnv`). `TestAskedCacheTTL`,
`TestClaudeRunKeepsTheUsersCacheTTL`, `TestClaudeCacheTTLFromAMagpieOnly`,
`TestClaudeCacheTTLOf`, `TestClaudeCacheTTLReachesTheRemoteMagpie`,
`TestThirdPartyBareMarksPickNothing`.

## Client-placed cache marks (#1717)

A client can send `X-Magpie-Cache-Marks: client` on a `/v1/messages`
request to a Claude subscription. Without that header, the bridge behaves
as before — except Claude Code's auto mode classifier, whose own marks are
kept like an opted-in client's when they are valid, and dropped as before when
they are not (#3835). With the interactive mode on, the classifier's marks
are kept only when they keep `marksPrintAt` of transcript, and its run is
then `-p` (#5585). Chat Completions and Responses
ignore the header. The mode is
part of the run's identity, including rewritten conversations and tool-result
handoffs: opted-in and ordinary requests never share a run.

An opted-in `-p` run sets `DISABLE_PROMPT_CACHING=1`. Its four cache slots
belong to the client. An interactive run is pasted the words without their
marks, so it keeps Claude Code's own caching and reports the system, message
and tail marks dropped beside the tools' (`clientCache.pasted`); a
classifier whose marks keep a long transcript runs as `-p` instead
(`keptByPrint`). The table below is the `-p` run's. `claude_cache.go` validates the marks before run selection;
`renderClaudePrompt` places them in a new run's first user message.

| Client mark | Bridge behavior |
| --- | --- |
| `cache_control` without `ttl` | Uses `5m`. |
| System block | Ends its own instruction block with the same TTL. |
| Top-level `cache_control` | Sets the request-level tail through `CLAUDE_CODE_EXTRA_BODY`. |
| Last message block | Sets the same request-level tail. |
| Earlier message block, new run | Ends a block at that point in the rendered history with the same TTL. |
| Earlier message block without a mark, new run | Ends a block there too, so a mark that moved on with the conversation's growth leaves the old boundary in place for Anthropic's prefix check (#3835). |
| Earlier message block, running or saved run | Dropped and reported; the existing history cannot be edited. |
| Tool definition | Dropped and reported; Claude Code owns the tools. |
| Bridge history-chunk mark | Uses only a free slot and never a longer TTL than a preceding mark. |

`setSafeguards` updates the tail before each turn or tool-result handoff
that changes its TTL, and clears it when a request no longer asks for it.
An explicit last-block mark and a top-level mark both count toward the
request limit. The bridge represents their shared boundary with one tail
when their TTLs match. Different TTLs at that boundary are rejected. Marks retained
in the first user message survive shelving. A new tail that cannot fit
the retained slots or TTL order starts a new session with the rendered
history.

More than four marks, or a `1h` mark after a `5m` mark in tools → system →
messages order, returns HTTP 400 with Anthropic's `type: error` and
`invalid_request_error` shape. The count includes top-level
`cache_control`. Both error messages and the omitted-TTL default were
checked through a relay to the live Anthropic API.

`X-Magpie-Cache-Marks-Dropped` lists counts by section, such as
`tools:1,messages:3`. It is absent when nothing was dropped. A mark on a
system block removed with the billing header is reported as `system`.
The bridge also reports marks on content it cannot render. Cache usage
retains Anthropic's `cache_creation.ephemeral_5m_input_tokens` and
`ephemeral_1h_input_tokens` values.

The dropped-mark header and its keepalive hold belong only to a Claude
subscription try. An API-key member keeps the client's marks and clears
any report or hold left by an earlier subscription try. Validation still
applies before routing among the members.

The dropped-mark header is best-effort on streaming responses. Validation
and tool-drop counts are known before headers are sent. An opted-in
Claude subscription try waits at most two seconds for run selection to
decide the other drops. Selection releases that hold before process startup or upstream
output. If selection takes longer, the gateway logs the missing report
and sends keepalives without the dropped-mark header. Later fallback can
also change the selected run after headers have been sent. Reporting never
fails the request or delays an ordinary request's keepalives.

## The caller's instructions as the system prompt (`claudeLeanPrompt`)

Every run is the real Claude Code. By default it keeps Claude Code's own
system prompt, and the caller's instructions go after it in the
interactive mode (below), and in the run's first user message inside
`<external_system_instructions>` in `-p` or with client cache marks. The Claude Code
editor's Short Claude system prompt (`claudeLeanPrompt`, off by default)
starts a run with `--system-prompt-file` instead. The file is `system.md`
in the run's temp folder, under the distro's mount in WSL (`claudeCLI.file`).
It holds `leanSystem`: the caller's instructions without a client Claude
Code's billing line, plus the tool-choice line. The first message then holds
the conversation alone. Claude Code still sends its billing block and its
identity line, so requests come from the real binary. They no longer carry
Claude Code's prompt, and that is the ban risk the setting names.

Every run in the interactive mode (not lean, no client marks:
`appendsPrompt`) gets its caller's instructions by
`--append-system-prompt-file` instead (`append.md`, the same `leanSystem`
text), after Claude Code's own prompt, and its first message holds the
conversation alone. The helper pastes a first message as one text without
marks, so instructions pasted there had no cache mark of their own,
and every run started anew wrote them to the cache again:
Claude Code's auto mode classifier read 1,197 tokens and wrote 80k on every
check of one conversation (#2432), and a conversation whose first request
was a one-off ask (no tools, no reply; its run let go after the reply,
`ended`) had its next request's run read 1,273 of 8,565 tokens and write
the rest, the instructions in its replayed transcript where the first run
had them after Claude Code's prompt (m4rs0n on Discord, 11-03). Appended,
they end the system block Claude Code marks itself, which is the same for
every run under the same instructions (only the unmarked billing line
differs; recorded from Claude Code 2.1.316 on 2026-11-03). A session keeps
no system prompt, so a run that resumes one (shelved, branched, or a
replayed transcript, `replaySession`, which then leaves them out of its
user line) is given the file again when the session's run had it
(`savedSession.appended`). The system prompt is part of every run key, so
the file is the one the session's run had. `-p` keeps the instructions in
the first message. Tested by
`TestClaudeTUIOneOffAskAppendsInstructions`,
`TestClaudeAppendInTheInteractiveMode`,
`TestClaudeTUIConversationKeepsItsInstructionsWhereTheFirstAskHadThem` and
`TestClaudeTUIResumedSessionIsGivenItsInstructions`.

The messages of such a first turn missed the cache too. Its run is let go
once answered (`ended`: a one-off ask has no next turn, and its Claude Code
kept idle would push the conversations' own out), and with it went its
session, so the conversation's second turn found nothing to go on from: a
new run was told the conversation anew, in `-p` as one message where the
first run had the first turn alone, in the interactive mode as a transcript
`replaySession` wrote, neither the bytes the first run had sent. That run
read the system prompt alone from the cache and wrote the rest, while a turn
after a tool call (its run kept) read it all (connect_kai on X, #10046: 0
read and 10,930 written, on both `/v1/chat/completions` and
`/v1/messages`). The run is still let go, but its session is shelved under
the key its next turn comes by (`shelveOneOff`), so that turn resumes it
(`unshelve`) told only its own messages, and Claude Code sends the first
turn's lines as the first run sent them. Most one-off asks are never
followed: their sessions (`savedSession.oneOff`, kept in
`claude-shelf.json`) take `oneOffShelfMost` places of the shelf at most and
are let go before any conversation's (`trimShelf`).
`TestClaudeFollowUpOfAOneOffFirstTurnGoesOnFromItsSession` (both modes,
both protocols: the second run resumes the first run's session, whose file
begins with the bytes the first run wrote, and is told the new turn alone)
and `TestClaudeOneOffSessionsKeepConversationsOnTheShelf`. A session whose
reply's line isn't written yet as the gateway stops isn't kept for the next
start (`savedSession.answered`): its run ends then, so the line never comes.
`TestQuitKeepsNoTitleWithoutItsReply` holds it.

A Codex thread's instructions carry its collaboration mode (a
`<collaboration_mode>` part of a developer message: Default or Plan).
The Responses read lifts the developer messages before the first reply
into the system prompt and keeps a later one in its turn as a
`<system-reminder>` (#502), so the system prompt held the mode the thread
started in, or was compacted in, for good. After a compaction in Plan
mode, append.md said Plan "until a developer message explicitly ends it",
and every switch back to Default was pasted text the model would not take
from the user: it planned on every turn (#6835; #6100 is the same on a
Chat provider). Every mode block in the system prompt now says the
conversation's latest mode (`latestModeInSystem` in `responses.go`), so a
switch gives the run new instructions, in append.md, in `-p`'s first
message and in a resumed run alike: one new run per switch, not per turn.
Codex's words are not changed; the switch stays in its turn too. Tested by
`TestCollaborationModeInTheSystemIsTheLatest` and
`TestClaudeRunTakesTheLatestCollaborationMode`.

A request with client cache marks (#1717) is never lean: its system marks
are placed in the first message. The mode is part of the run's identity
(`cacheIdentity`, and the tool-results check in `serveSubscription`), so a
run started in one mode never takes a turn of the other. After the setting
changes, the next turn starts a run with the rendered history.

Measured on 2026-10-16 with a real Claude subscription on Sonnet 5.5,
Claude Code 2.1.301:

| Client | Off | On |
| --- | --- | --- |
| Chat client, ~600-token prompt, 2 tools, 3 turns | 10,048 input tokens | 6,580 (−35%) |
| `claude -p` as the client, Read and Bash, 4 requests | 85,453 / 85,471 | 81,948 / 81,977 (−4%) |

The saving is a fixed ~0.9–1.2K tokens a request. It is large for light
clients and small for clients with Claude Code-sized prompts. Without any
tool, Claude Code's built-in tools are already off (`--tools ""`). A run
told the whole conversation again costs far more, because it writes the
history to the 1h cache at 2×.

## Runtime path for a new turn

`serveClaudeSubscription`'s `start` tries, in order:

1. `subscriptionBridge.resume`: an idle run waiting at the conversation the
   request goes on from (`b.idle`). It is written the turn's messages on its
   stdin, as a user message with a uuid it is rewound to if the client gives
   up on the turn (`letGo`).
2. `subscriptionBridge.unshelve`: the saved session of a run let go past
   `idleMost` (`b.shelf`, at most `shelfMost`), which a new Claude Code
   starts from with `--resume`, told the turn's messages alone. It is
   sent `initialize` first, which Claude Code answers only once it has
   loaded the session; one that can't load it exits 1 ("No conversation
   found with session ID") without answering. `start` then lets the
   session go and goes on to step 5 in the same request, logged "Claude
   Code could not go on from the conversation's saved session". Before,
   the turn got 502 "Claude Code ended" with the safety context set, and
   an empty reply without it.
3. `subscriptionBridge.retryBranch` when neither found the run: a turn
   sent again while its run is still busy answering it (#5405,
   margbug01) — the client's connection dropped mid-reply, the request
   was retried, and no cancel reached magpie. A new Claude Code told the
   whole conversation wrote it all to the cache again, only its own
   system prompt and tools read from it: on a long conversation a short
   network blip cost a full cache rewrite, on top of the attempt already
   paid for and thrown away. The retry's run now resumes a copy of the
   busy run's session, cut before the turn (`cutReply`, at `backLine`,
   the line before the turn it was told), and is typed only the turn's
   messages, so the history is read from the cache. The busy run is not
   disturbed; `nil` when no busy run of the account is answering this
   very turn (the request it heard is this one, message for message), the run was started for the turn (no
   `backLine`), the session can't be copied, the client places its own
   cache marks, or the run was taken back or is being taken back — the
   turn told whole, as before.
4. `subscriptionBridge.turnBranch` when none of those did: a new turn
   after a reply that a run of the account began a turn at, and went on
   from with that turn. The client forked the conversation there —
   DeepSeek Harness's `subagent_fork` starts a sub-agent on the lead's
   finished turns and a task of its own while the lead's run answers its
   next turn — or took a turn back and sent another in its place after the
   run had answered it (a turn further back than the last, which `resume`
   takes back to through `behindKey`). The last reply calls no tool, so
   `branch` finds no call line; the turn is no retry of the busy one, so
   `retryBranch` takes none; a new Claude Code was told the whole
   conversation, its own system prompt and tools the only part read from
   the cache (11-17: a fork whose prefix was 135,426 tokens read 21,671 and
   wrote 113,755). `resume` keeps, as it hands a run its next turn
   (no side question to take back), where the turn began
   (`subscriptionRun.turns`, at most `turnsMost`): the key it found the
   run waiting at (`turnKey`, which becomes `backKey`) and the line and
   reply it ended at (`lastLine`, `lastMsg`, which become `backLine`,
   `backMsg`). `turnBranch` finds the run, live or ended with its session
   kept, with a turn start at the request's own key — the conversation as
   far as its last reply that calls no tool, under the request's model,
   settings, system prompt and tools (`nextTurn`) — the latest started run
   first, and resumes a copy of its session cut after that reply
   (`cutReply`), typed only the turn's messages. The key is resume's, not
   the conversation's alone (`conversationKeys`): a session holds what it
   was told besides the conversation (a `-p` run's first message carries
   the client's system prompt), and the branch's run is told only the
   turn, so a fork under other instructions would have gone on under the
   old ones; it is told whole, as resume would leave such a turn. The run
   it branched from is not disturbed, and keeps waiting or answering where
   it was. `nil` when no such run is found, or it was taken back or is
   being taken back, is of another mode or prompt (`lean`, a `-p` run
   under the interactive mode), the client places its own cache marks, or
   the session can't be copied — the turn told whole, as before. A turn
   whose run waits after the very reply it follows still goes on in that
   run (`resume`), and tool results for a reply's calls are no new turn
   (`nextTurn`). `TestClaudeForkWhileItsLeadIsBusyBranchesAfterTheReply`,
   `TestClaudeTurnSentInPlaceOfAnEarlierOneBranchesAfterTheReplyBefore`,
   `TestClaudeTurnBranchCopiesTheSessionAsFarAsTheReply`,
   `TestClaudeTurnUnderOtherInstructionsIsNotBranched`,
   `TestClaudeTurnBranchCutsAfterTheReplyTheTurnFollows` and
   `TestClaudeTurnBranchGoesOnFromAnEndedRunsSession` hold it.
5. `retire`, then a new run. In the interactive mode, a conversation
   with a reply that calls no tool is given to the new Claude Code as
   its own transcript (`replaySession`, in `claude_replay.go`): a session
   file of two lines, a user line holding the conversation before that
   reply as below (its images as image blocks, client cache marks taken
   out) and an assistant line holding the reply's words (thinking left
   out). The user line tells every message before the reply inside
   `<conversation_history>`, with no `<current_turn>`
   (`renderClaudePromptAt` with the split at the end): the reply answers
   the last of them, and the turn to answer is the one typed after it.
   Before 11-04 the user line was rendered as a first message, so the
   turn the reply answers was marked `<current_turn>`, "the turn to answer
   now", and a resumed run answered an old question again or said its
   tool calls had no results (愛睏柴犬阿茶 on Discord,
   `TestClaudeTUIReplayMarksNoEarlierTurnCurrent`). The run starts with
   `--resume` on it and is typed only the turns after the reply, as a saved session's run is (the session is
   discarded if the run doesn't take it). The file goes in the project
   folder of the work folder with its links followed, which is the one
   Claude Code reads (on a Mac `/var` is `/private/var`). Before 11-01
   the conversation was the first message, pasted: 229 messages and 3
   images that way were refused (#4778), and 25 images of earlier turns
   were pasted one by one until the paste timed out (#4780). A real
   Claude Code 2.1.316 resumed such a transcript of 465KB with 3 images
   and answered from all of it. If the run fails to start from it,
   `start` tries once more told whole (`req.told`). With the interactive
   mode off (`-p`), in WSL (no session folder) and with no such reply,
   the run is told the whole conversation. `retire` takes
   the request: an aside of a run that was told tools (`asideOf`: a
   title or summary asked between turns with `tool_choice` none or with
   no tools) doesn't let go of the run the conversation waits in. When it has
   replies in it, the turns already answered are wrapped in
   `<conversation_history>`, with a note that the images and files in them
   were sent with those messages, and the turn to answer (from the message
   after the last reply that calls no tool, `historyEnd`) in
   `<current_turn>` (#1365). Told as one stretch of Human:/Assistant: text,
   earlier images read as just sent. A first turn, or messages with no
   reply among them, are told as before. A reply's thinking and
   redacted_thinking are never told as words, here, in the messages since
   a reply (`renderClaudeTurn`) or in a resumed transcript
   (`renderCachedParts`): written as the assistant's text, earlier
   reasoning reached the model in a user message, Anthropic refused it as
   `reasoning_extraction`, and every run started anew told it again
   (#6623). `start` logs "a new Claude Code
   is told the whole conversation" with the message and image counts.
   Claude Code notes every image of the message after it, so after the
   turn to answer: `[Image: source: …/images/N.png]` where it keeps the
   images (the session kept on disk), or the size it showed a large one
   at. When the history has images, the turn's opening says those notes
   are the history's, or the history's first and then the turn's
   (`currentTurnOpen`, #1751). Told nothing, the model said a text-only
   turn had an image attached and offered to open the path.
   When the images are all the turn's, as a tool's seven photos in a
   first turn (no history to open the notes' owner), `imageNotesNote` ends
   the turn: the images, tool results' too, are in the message, and the
   notes are Claude Code's record of where it keeps them. Told nothing,
   the model took the paths for the images and said it could not see them
   (a Discord report, v0.1.2862). A turn told to a saved session says the
   same (`renderClaudeTurn`).

When the latest assistant message was added locally by the client (Claude
Code adds `No response requested.` with model `<synthetic>` on native
resume), it is not a reply the upstream run returned. The Messages request
keeps only its role and content, so selection skips only that known notice
as a reply boundary and matches the complete history prefix held by a
waiting run or saved session (`waitingPrefix`), with the account, model,
settings and full tool definitions unchanged. Everything after that prefix,
including any cancelled user message and the local assistant message, is
sent as the increment (#3808). A quota refusal (`keepForReset`) or a
busy/ended retry (`retryBranch`) cuts the run back to the key it took the
turn at (`backKey`, or `fromKey` for a run started from a saved session)
and takes the turn from the request again past the local reply
(`turnFrom`), so the turn asked again still carries the cancelled message.
Results owed to calls before the prefix cannot be replayed through this
path. A resume with changed tool schemas still starts a new run.

A Claude Code that ends before it answers a control request
(`cliControl`: `initialize`, the safety context) is reported with its
exit status and the end of its stderr (`endedBefore`), as one that ends
before it reads its input is (`whyEnded`). The tool-results path and
`resume` already start a new run when the one they found has ended.

A Claude Code whose output ends after its reply began (a `KStart` on the
segment) and before the reply ended (its stop, a refusal, a result or an
error) exited mid-reply: only the `message_start`, or part of the text,
was heard. `readOutput` ends the segment with an error, "Claude Code
exited before it ended its reply" and the end of its stderr
(`replyUnended`, #4822), in `-p` and the interactive mode alike. Before
it, the closed segment was a 200 with nothing or the words so far, as a
reply that ended. Now `relay` answers a stream with nothing sent yet, and
any reply not streamed, a 502, so the spare account may answer (the cut
try keeps its usage row as handed on). A stream already sent ends in the
protocol's error event: Anthropic's `error`, chat's `error` chunk with no
`[DONE]`, Responses' `response.failed`. A reply not streamed whose words
came before any failure is a failure too, as a translated reply cut short
is (`errEndedShort`). `TestClaudeSubscriptionRunExitedMidReplyFails`
holds it on all three protocols, streamed and not, `-p` and interactive.

A streamed reply whose run is quiet past `bridgeHeardAfter` begins
without it and is sent the protocol's pings until the run speaks
(`keepBridgeHeard`, #5043): the replay of a long conversation can take
minutes before its first word, and Claude Code hung up at 599s and
started again from the replay, writing it to the cache once more (#3808).
If the run then ends without an answer, the stream ends with its
protocol's error event carrying the reason and, for a retryable status
whose reason alone does not say so, a retry hint (`relayFailing`, #7849).
With the HTTP headers still unsent, the failure can go out as a 502.
`TestClaudeSilentTurnFailsAfterKeepalive` holds all three stream formats.
See [gateway routing](gateway-routing.md) for the keepalive rules.

magpie ends a run (`abort`) by asking Claude Code to end with SIGTERM
(`proc.Tree.Stop`) and kills its tree only once it has exited or
`stopGrace` (5s) has passed; Windows kills the job at once. Claude Code
removes `~/.claude/.oauth_refresh.lock` as it exits on SIGTERM (2.1.299
exits within half a second), and the SIGKILL magpie sent before left the
lock for the next requests to fail on (#2195). The run counts as ended at
once; the gateway stopping (`abortAll`) waits for every tree, those of the
runs that count as ended included (`subscriptionBridge.leaving`). Covered by
`TestClaudeAbortAllowsLockCleanup`, `TestTreeStop*` and
`TestQuitWaitsForAClaudeCodeLetGoBefore`.

## A side question after a reply (#1638)

After each turn Claude Code 2.1.290 asks its prompt suggestion: the
conversation so far, with the turn's system prompt, tools and thinking so
it shares the cache, and one more user message, "[SUGGESTION MODE: …",
with no system message after it. Its request goes on from the turn's
reply like a next turn, so `resume` gives it the conversation's run, and
the run waited at the suggestion's reply. The user's real next turn then
found no run and was told the whole conversation in a new Claude Code
(the reporter's 41 messages, 88k tokens written to the cache, minutes
after the last reply, with nothing in the log).

`ended` now keeps, beside the run's new key, the key it went on from
(`behindKey`) and the uuid of the turn that took it there (`behindTurn`).
A turn that finds no run under its own key takes one whose `behindKey` is
its key, rewinds it to `behindTurn` (as `letGo` does) and tells it only
the turn's messages ("taken back from the side question it answered
since"). The run is marked `rewound`, so it isn't shelved until it has
answered a whole turn since (`replied`, set as a turn ends with `stop`,
cleared at each take-back): the session's lines after the rewind chain
from the line before the side question, which is what `--resume` goes
on from. A run that can't be rewound is let go and the turn told whole
to a new run, as before.

A run let go past `idleMost` while it waits at a side question's reply
is shelved with its `behindKey` too (#4914, ggbdpq: with suggestions on,
the next turn after a let-go read 19,844 from the cache and wrote 29,345;
with them off, 49,560 read and 50 written). A turn that finds no session
under its own key takes the newest one whose `behindKey` is its key, and
the run that takes it resumes a copy cut before the side question
(`cutBehind`): before the `-p` run's message `behindTurn`
(`cutSessionBefore`), or after an interactive run's `behindLine`
(`cutSession`). The shelved file is removed. Resumed whole, Claude Code
would go on with the suggestion's exchange as the conversation's, which
the client never had. A session that can't be cut is let go and the turn
told whole, as before. `TestClaudeLetGoConversationAfterSuggestionResumesItsSession`
holds it, with a stand-in for Claude Code; not tried with the real one. Tried with the real 2.1.290 client in `-p --prompt-suggestions`
and the real 2.1.290 as the run, against a local mock of Anthropic: one
run for the whole session, and the turn after each suggestion went on
from the reply before it. Other side requests that go on from the
conversation (extract_memories, away_summary, /btw) take the same path;
they weren't tried.

An interactive run can't be rewound: the interactive mode ignores
`--resume-session-at`. Each run keeps the uuid of the last session line it
wrote (`lastLine`, from `noteLines`), the one it had before each turn
(`backLine`), and, once it went on with a side question, the one before
it (`behindLine`, beside `behindKey`). A turn that finds an interactive
run behind a side question cuts a copy of its session at `behindLine`
before the run is let go and its file removed (`branchAt`, a cut copy as
in [Tool results another request answers first](#tool-results-another-request-answers-first)),
and a new interactive run resumes the copy, told only the turn's
messages. Before, every turn after a suggestion was told whole to a new
run (bbfatx on X). The interactive mode streams a reply first and tells
its session lines after, read from the file, so as a suggestion begins
`lastLine` may be a line before the reply (its tool call) or, in a run's
first reply, empty. The run also keeps the reply's message id (`lastMsg`
from `replyBegun`, then `backMsg`, `behindMsg` and the shelf's
`behindMsg`), and `cutReply` cuts after that reply's last main-thread
line: by the id alone when no line was heard, waiting up to `cutWait` for
the reply's lines before it falls back to the line (sleepy_shibe, twice).
The shelf (`unshelve`, `cutBehind`) takes a session behind a side
question by either. There is no cut with a client's own cache marks, or
for a run with no session, or neither a line nor a reply; then the turn
is told whole, as before.
`TestClaudeInteractiveSideQuestionBranchesBeforeIt`,
`TestClaudeInteractiveSideQuestionAfterACallKeepsTheReply`,
`TestClaudeInteractiveSideQuestionAfterAFirstReplyOfWordsKeepsTheReply`,
`TestClaudeShelvedSideQuestionAfterAFirstReplyOfWordsKeepsTheReply` and
`TestClaudeCutReplyWaitsForTheReplysLines` hold it.

A turn after a reply that starts a new run logs why none waited
(`whyNoRun`, "claude: no run waits for this turn: …"): its run went on
with a turn this one doesn't follow, waits under another key (the model,
settings, system prompt or tools differ), waits at an earlier turn, is
busy with another request (a turn whose run is busy answering the very
turn sent again goes on from a copy of its session instead,
`retryBranch`, and so does a new turn after a reply a run began a turn
at, `turnBranch`, so this line is not logged for either), ended (how long ago,
and why: `endWhy`, set by
`abortFor`, kept in `b.lost` by conversation), or no run here has had the
conversation. Tool results that find no run waiting add what became of
the run that made the calls ("the run that made the calls ended …",
`whyCallsLost`, from `b.lostCalls`, which `removeRun` fills with the calls
the run waited on and the results it was last handed). Tool results a
waiting run can't take (its safeguards can't be set, or it isn't
waiting on those calls) end it with `abortFor`, and the log says why:
"tool results process expired: <why>", where it said "process expired"
alone and the run's end read "magpie ended it" (#4804,
`TestClaudeTUIToolResultsLogWhyTheRunEnded`).

## A turn the client gives up on (`letGo`, #780, #1365)

When the client goes away mid-reply, a run resumed for the turn is told to
rewind (`rewind_conversation`) to the turn's user message, and waits at the
conversation before the turn (`backKey`). The turn's id lasts until its
reply ends without calling a tool: `ended` keeps `turnUUID` and `backKey`
over a reply that calls tools, so a client that goes away while the run
answers its tool results also has the whole turn taken back, its tool
rounds with it. Its next request (the same results sent again, or the next
turn) then finds no run waiting on the calls ("tool results no run
waiting"), is resumed in that run at `backKey` and told the turn since its
user message (logged "a turn taken back goes on in its run"). Before, the
turn's id was dropped with the reply that called the tool, the run was
ended, and that request was told the whole conversation in a new run.
Claude Code 2.1.295 rewinds past a tool round mid-reply (tried against a
local mock of Anthropic). A run started anew for the turn has nothing to
rewind to and is still ended; so is one with a call still in the client's
hands (`pending`). Rewinding it to its first message would leave nothing,
and its results were already handed over its MCP calls, so the results
sent again go to a new run told the whole conversation (#1638's first
case: a 499, then "tool results no run waiting" and 17 messages told).
Keeping its cache would mean taking it back to Claude Code's own
tool_result message and telling the results again as text, which wasn't
done: the reporter's requests aren't known, and a fork that took the
lead's calls (`claimResume`) looks the same from here. The log now says
which run ended and why.

### A different turn after one given up on (#7535, recih)

The user presses Esc and sends another prompt in place of the one
cancelled, `/compact` among them. That request goes on from the same
conversation (`nextTurn`'s key) with a different last turn. The rewound
`-p` run still waits there, but an interactive run can't be taken back,
and neither survives a gateway restart in between. Before, the next
request then started a new Claude Code told the whole conversation
(recih: 320,795 tokens written to the cache by a `/compact` after an Esc
and an update).

Now `serveSubscriptionAs` registers a turn with a known key
(`watchCancel`) before it claims a run. When the client goes away, the
`AfterFunc` first saves a copy of the run's session cut at the end of the
reply before the turn (`keepBeforeTurn` with the cancelled key), then
calls `letGo`. The copy goes on the shelf under that key with the
ordinary shelf lifetime (`idleLongest`), so a different next turn
resumes it with `--resume` and is told that turn alone. A `-p` run that
rewound still answers in place, as `resume` comes before `unshelve`. The
cut is taken only where the end is known: the session's length when the
run was started from a saved one (`fromLen`, and `startRun` sets
`backKey` only when the branch serves the whole turn), or the reply
before the turn's row with `stop_reason` `end_turn`
(`cutAfterReply(…, true)`), so a reply cut short mid-stream is never kept
as the history. A run started anew for the turn (its session is a
rendered history, no native boundary), one with the client's own cache
marks, one handed over to Claude Code's own account (`handed`) and a
gateway stopping keep nothing, as before.

A request for the same key that arrives while a cancelled one is still
cutting and rewinding waits for it (`waitCancelled`), and gives up when
its own client goes away (499). `keepShelf`, as the gateway stops, waits
for every cancellation already under way, so the copy is written to the
shelf file. `abort` now skips once the request's context has ended, not
only once the `AfterFunc` has run, so a failure in between doesn't end a
run that `letGo` is taking back. `TestClaudeReplacementAfterCancel`
(both modes, with and without a restart), `TestClaudeWaitForCancelledTurn`
and `TestClaudeCancelledColdReplayIsNotShelved` hold it. Not measured
against the real Anthropic: the reporter's `/compact` case wasn't run
again with a real account.

### One key per waiting run

A run waits under one key (`keepIdle`, the only writer of `b.idle`);
kept again, a run leaves the key it waited at, unless another run now
waits there. Which order of calls kept one run twice in the reporter's
gateway isn't known: `ended` and `letGo` of one request exclude each
other (`serveSubscription`'s ended callback runs only when `gone()`
stopped the `AfterFunc` that calls `letGo`), so it isn't those two of one
request. `keepIdle` holds the rule whichever caller it was (#1596). Past `idleMost`, the
eviction loop takes out the key it found as oldest, not the run's own.
Before (X, Sma1lboy: magpie at 158 GB after two days of omp agents), one
run under two keys was the oldest on every pass, the pass took out only
its newer key, and the loop never ended: it held `b.mu`, stopping every
Claude subscription request, and grew its list of runs to let go without
bound. `claude_idle_test.go` (`TestClaudeIdleEvictionEnds` runs the loop
in a child process, which on the old code fails on what the loop
allocates, not on a deadline).

`keepIdle` refuses a run that has ended, and its callers then leave the
run's timer alone (#1667). A resumed turn's 30-minute timer can end a run
(`abort` → `finish` → `removeRun`) while its reply is going out, and the
reply's last event, already in the segment, still reaches the client
whole, so `ended` is told it went well. Before, the ended run was kept,
held one of `idleMost` places until pushed out, and its re-armed timer
found it closed and never took it out. `finish` sets `closed` before
`removeRun` takes `b.mu`, and `keepIdle` reads it under `b.mu`, so a run
is either refused or kept and then taken out by `removeRun`.
`TestClaudeRunEndedMidReplyIsNotKeptIdle` fires the timer before `ended`.

## Finding the run: keys

- `nextTurn` splits a request at its last reply that calls no tool: the
  conversation up to it, and the messages since (with any calls and results
  the client made itself after it).
- `ended` keeps a run whose reply was whole under
  `turnKey(owner, req, messages + reply)`: the account, model, whether an
  effort was asked, thinking off, tool choice, system prompt, the tools, web
  search, schema, and the messages as `hashMessages` reads them. The
  system prompt is taken without the client Claude Code's
  `x-anthropic-billing-header` line (`withoutBillingHeader`), which the run
  is never told and whose fields (`cch`, `cc_prompt_id`, `cc_prev_req`…)
  change every turn; with it in, no next turn found its run (#1638). The
  exact match is that key, from `nextTurn`'s split of the next request.
- `hashMessages` reads a text or tool result without the tag
  billion-context (bili) starts it with, `<acp tokens="…" type="…"
  time="…">mNNNNN</acp>` and a newline (`withoutContextTag`, #8189). bili
  sits between Claude Code and magpie and tags every message, the reply
  too, but the reply only from the request after the one it answered.
  With the tag in, no next turn found its run, and each was told to a new
  Claude Code with the whole conversation written to the cache again.
  `TestContextTaggedConversationGoesOnInItsRun` holds it.
- `hashMessages` also leaves out a user's text that is bili's nudge to
  compress (`contextNudge`): text that ends with bili's marker-integrity
  note (`MARKER_INTEGRITY_NOTE`, then `MARKER_SILENCE_CLAUSE` with its
  visibility markers on), the end every nudge bili 0.1.218 writes has and
  the one its `isNudgeEchoText` goes by. bili puts the nudge in one
  request as a user message of its own and leaves it out of the next,
  compressed or not, so the run kept a conversation the next turn, or the
  results of the calls made instead, never had ("earlier messages
  changed"), and a new Claude Code was told all of it (Xia5ai on X). The
  run is still told the nudge on its turn. Assistant text and tool results
  are read as written. `TestContextNudgedConversationGoesOnInItsRun` and
  `TestContextNudgedToolResultsGoOnInTheirRun` hold it, with the nudge in
  `testdata/bili-0.1.218-nudge-t1.txt`.
- It also keeps a `looseTurn`: the same settings without the tools, the
  message count, the conversation before the last turn (hashed; its system
  prompt also without the billing line), and the
  last turn's messages one by one (`messageWords`), the reply last. Shelving
  copies it, with the tool names the run's agent had, to the
  `savedSession`.

### Claude Code's own sign-in before it has a name

The owner in every key is the provider, the account's name and, for Claude
Code's own sign-in, `own` (`ownHome`). `claude auth status` gives no email
until Claude Code puts the account's profile (`oauthAccount`) in its
config, which its first run does. Until then the account is named from its
plan ("Claude Max", `Account.Unnamed`), and its owner ends in `unnamed`
(`unnamedOwner`).

The first run on such an account then names it, mid-turn. Its tool
results came under the email, the owner no longer matched, and the run
was let go ("tool results account changed"). A new run was told the whole
conversation again, about 8k more cache writes. Now a run whose owner is
unnamed takes the named owner of the same provider's own sign-in
(`takeNamedOwner`), and goes on: a run in Claude Code's own home runs as
whatever that home is signed in to. A turn that ends without a tool call
takes the name before its keys are made (`nameOwner`, from
`provider.ClaudeOwnName`), so the next turn finds the idle run.

Any other owner's request gets a run of its own and leaves the waiting
run alone: it isn't claimed, and its pending calls and timer stay as
they were. A fork sub-agent routed to another account answers its lead's
calls by their ids, and the lead's own results still come on the run's
account. Until 11-26 the run was let go for the fork, mid-turn, and the
lead's results were told whole to a new run (recih, #7852). Only the same
login moved between Claude Code's home and a saved one (owners equal but
for `own`) lets the run go, when it can claim it: the process in the
home now reads another sign-in. `TestClaudeToolResultsKeepTheSelectedAccount`
holds both. The owner is an atomic
pointer (`owned`), read by the run's reader without a lock.

### A conversation the client rewrote (#912)

Some clients send a turn's conversation back changed. Alma takes the
`[Context: …]` block it gave the latest user message out once the turn is
over, and its `<alma_notification>` block out of the end of the reply, and
picks the tools for each turn. When the exact key misses, `rewritten`
compares the request's `looseTurn` with every idle run's and saved
session's. The request matches one when all of these hold:

- the same owner, settings and conversation before the last turn
  (`looseTurn.key`);
- the last turn has the same messages, roles, tool calls and results, and
  only these changed (`looseTurn.rewrote`):
  - a user message had one part taken out (`cutFrom`), not all of it;
  - the reply is a non-empty start of what the run said.

An aside of a run that was told tools (`asideOf`, above) is never taken
as rewritten: `looseTurn`'s key has no tools, so a title asked with no
tools looked like the conversation rewritten, and the conversation's run
went on with it and waited at the title afterwards (bbfatx on X).
`TestClaudeAsideLeavesTheConversationsRun` holds both.

It is taken only when exactly one run or saved session matches. Two that
could be it are two conversations alike as far as their words go, and a
run handed the other one would answer from what that one was told.

An idle run is taken only when its agent was told every tool offered now
(`offers`). Claude Code is not told of new tools at a turn's start, only
with tool results. A saved session is taken only when the tools offered now
include every one its agent had (`toolsCover`). It is resumed with the new
list, and its earlier calls name no tool that is gone.

The run goes on with the conversation as it told it. Its Claude Code still
holds the context block and the notification. The client's next turn
brings its own context.

### Images the client took out (#1382)

Hana replaces each image before the last reply with a line of text
(`[图片已省略：…]`) in the tool result or user message that held it. Over
Chat Completions, pi-ai sent a tool's images in a user message after the
results ("Attached image(s) from tool result:" and the images); that
message is gone, and each result's text has the line added to its end. So
the step after one that read an image missed the run both ways: its tool
results failed `follows`, and its next turn failed `turnKey` and
`looseTurn.rewrote` (the message count changed).

`lostMedia` (`claude_lost_media.go`) tells this rewrite by its shape, not
by Hana's words. It compares the conversation the run had (kept as each
part's hash, `heardRuns`) with the request's, a role's messages in a row
at a time, and takes it when images or files were taken out and nothing
else changed:

- each image or file is still there, gone, or has text in its place;
- a tool result has text added to its end only when it carried images, or
  the images after the results went;
- the text before those images goes with them only when a result before
  it had text added;
- at least one image or file was taken out.

`follows` checks it when the hash misses (`toldRuns`, logged "tool results
go on in their run, the images before them taken out or sent again by the
client"), and `looseTurn.rewrote` when `cut` doesn't match (both through
`mediaMoved`, below); the looseTurn key no longer has the message count,
which `cut` compares itself. The run's Claude Code
still holds the images; it is told only what came since.

A client may also keep its history's images and take them out of some
requests only, so a later request sends back images the one before had
taken out, in any turn (Yqihotaru on X: the history's image count
flipped between 2 and 4, and every turn was told to a new Claude Code,
"no run here has had this conversation"). `mediaMoved` compares the
conversation a role's run of messages at a time and takes each run as
`lostMedia` would, either way: images taken out, or put back where
nothing or a line of text stood. A tool result the run kept keeps the end
of its words (`heardPart.tail`, 2 KB), so a result sent back without the
line its client had added is told apart from one changed otherwise.
`follows` uses it for tool results, with the request going on after the
conversation the run heard. `looseTurn` keeps the whole conversation so
(`all`) and its settings without it (`settings`), and `rewrote` takes a
request with the same settings and the same number of runs whose images
alone moved, in any turn, not only the last. A run whose agent never had
an image the client sends back (it was started from a request without
it) goes on all the same: it answers from the line or the gap it was
told, as it did the turn before. `branch` and `whyNoRun` still compare
exact hashes. `TestClaudeImagesComingAndGoingInEarlierTurnsGoOnInTheRun`
sends a 90-message conversation five turns, the images of its earlier
turns taken out and sent back in turn, both with a line in their place
and with nothing.

`heardRuns` reads an assistant run's texts in a row as one part, their
words with no whitespace, as `messageWords` does for the keys (#5705):
the run keeps its reply as the one text it said, while the client sends
it back as Anthropic's stream told it, a text block for each run of
words between thinking blocks. Compared block by block, the first turn
after such a reply whose client had taken out an earlier image was none
the run had (Yqihotaru on X: omp keeps 5 images in a request to a
provider it has no budget for, so each turn with a new image takes out
the oldest; a turn after a reply with tool calls, or a turn without an
image, matched). A user's texts stay apart, as the text an image left
between them is what `lostFromRun` reads.
`TestClaudeOmpImageBudgetGoesOnInItsRun` sends omp's clamped history
eight turns, with the reply in one block and split by thinking, and an
image with words, alone, before words, and two at once.

A client that drops the images' message without adding text to a result
goes on only when that message held images alone, no text. A tool result of an image alone (pi-ai's "(see attached image)")
whose text is replaced by the line is not this shape, and starts anew.

## How many Claude Code processes run (`claudeRoom`, #2956)

Every Claude Code magpie starts for a Claude subscription takes a place in
`claudeRoom` (`claude_room.go`) before it starts, and frees it once its
process has exited: each conversation's run (`startRun`), busy, idle or
parked on tool results, and each one-off test, warm-up and /usage read
(`runClaudeTree`). Nothing bounded them before. Claude Code 2.1.303 holds
about 205 MiB RSS idle on Linux arm64, 86–112 MiB of it its own, and a
512 MiB systemd service had 2 busy runs and 14 starting at once when the
kernel's OOM killer ended them. In Docker under a 512 MiB memory cgroup,
six idle runs were enough for two OOM kills.

How many may run (`claudeRunsMost`):

- the user's `claudeRunsMost` in settings.json, set with
  `magpie claude-code runs N` (`auto` clears it). It is this machine's own
  setting (`KeepOwn`): a sync never brings a desktop's number to a server.
- otherwise, on Linux, `(limit − 256 MiB) / 128 MiB`, at least 1, where
  the limit is the least of MemTotal, the cgroup v2 `memory.max` and
  `memory.high` of magpie's cgroup and every one above it, and the cgroup v1
  `memory.limit_in_bytes` (`memLimit`). 512 MiB gives 2, 1 GiB 6, a 964 MiB
  machine with no cgroup limit 5. It is read once per process.
- otherwise no bound: macOS, Windows, and a Linux whose limits can't be
  read. A limit not known is not a small one.

An ask that finds no room (`take`):

1. lets go of the run idle longest, of any bridge. Its session is shelved,
   as a run pushed past `idleMost` is, so its conversation's next turn
   resumes it (`--resume`) and is told only the new messages.
2. otherwise lets go of the run parked longest on tool results, once it has
   waited `roomParkLongest` (1 minute, shorter than `claudeRoomWait`). A
   lead conversation waits on its parallel subagents' Task calls for as
   long as they work, and each subagent needs a Claude Code of its own:
   kept until `parkLongest` (5 minutes), the lead held a place while a
   subagent waited 2 minutes and got the 503 (Wing8Aqua on X, a 768 MiB
   `memory.high` that holds 4). The lead's results then go to a new run
   told the whole conversation. Busy runs, and runs waiting on tool calls
   made within the minute, are never let go.
3. otherwise waits for one to end: woken when a process exits or a run
   goes idle (`nudge`), and it looks again every `roomLook` (5s) for a
   parked run that has come to wait `roomParkLongest`.

A run being ended counts as `leaving`, so several waiting asks don't each
let one go for the same room. After `claudeRoomWait` (2 minutes), or once
the request's context ends, the ask gives up. A conversation's turn is
answered 503 with "N Claude Code processes are running, as many as may run
at once (why); none ended within …" and how to set the number. `start`
doesn't retry without the saved session after such an error. A /usage read
returns it as its error.

Routing treats that 503 (`claudeNoRoom`) as a protected failure. No
account is rested, no other Claude account is asked next (each would wait
for the same room), and the request isn't tried again after a moment. A
member of the group at another provider answers it. Alone, the client gets
the 503.

### Which ones run (`ClaudeRunsPath`)

Each run is two processes: Claude Code, and the MCP helper it starts for
the caller's tools (`magpie claude-mcp-helper`, `internal/tuitools`).
Claude Code's parallel subagents are conversations of their own, so a
session that starts eight has eight pairs running while they work and
`idleMost` (6) pairs kept for an hour after. Those still waiting on tool
calls stay for `runTimeout` (30 minutes) once their caller stops. A task
manager names Claude Code by its version (its binary is
`versions/2.1.311`), so on macOS Activity Monitor shows these as "2.1.311" and
"magpie", with nothing to say what they are (@Candydidi3 on X).

`GET /v1/magpie/claude-runs` (`claude_runs.go`, loopback only, as the
heap profile) lists each run with its pid, model, account, `state`
(`answering`, `idle` for its next turn, `tools` waiting on the caller's
tools) and `since`. It also gives `ends`, when its timer lets it go
(`endIn` records it at each reset), and Claude Code's RSS. `live` is
`claudeRoom`'s count, one-off asks included. `magpie claude-code runs`
prints the list under the bound and says what the processes are.
On 10-27, a sandbox `magpie serve` with a made-up Claude sign-in and real
Claude Code 2.1.311 against a mock API got 8 concurrent subagent-like
requests. It kept 6 Claude Code and 6 helpers, and the list named the same
6 pids that `ps` showed. Quitting magpie ended all 12 within a second.

### What a hidden run shows (`?screen=1`, #8075)

An interactive run's Claude Code draws into a terminal no one sees
(`tuidrive.Term`, 200x50 in the helper), and one that seemed stuck said
nothing of where until it ended (FremontDango on Discord). Asked with
`?screen=1`, the list gives each run's `screen`, the terminal's rows as
drawn (`Term.Screen`: boxes and spacing kept, the blank rows under them
left out), or `screenWhy` when there is none: a `-p` run draws no screen,
one not drawn yet, or one whose read failed. Without it nothing is read, so
`magpie claude-code runs` and its polls cost what they did.

The gateway asks the helper over its stdin (`subscriptionRun.screen`): a
`control_request` of subtype `claudetui.ScreenRequest` with a `screen-`
request id, answered by a `control_response` whose `response.rows` are the
screen. The helper reads its stdin from the start, in a goroutine of its
own (`reading`), so it answers while Claude Code is still starting, while
a turn is typed in and while its reply is read (`looked`, which writes past
everything held); every other line goes on, in order, to the loop that was
there before (`take`), so `initialize` is still answered after `ready`.
The gateway's reader (`readOutput`) hands a `screen-` reply to its waiter
before anything else is done with the line, so it never settles a turn's
unstreamed message. Each run is asked at once and given `screenWait` (2s);
a run that doesn't answer in time says so and holds up no other.

Nothing leaves the process unmasked: `screenSafe` replaces the home folder
in each of its spellings, and any other user's (`homeSafe`, which
`logSafe` uses too), and scrubs tokens and keys as the logs do
(`redact.Scrub`). Nothing is typed into the terminal; there is no route
that does.

`magpie claude-code screen [pid]` prints each run's line and its screen,
or why there is none. The Claude Code provider editor's Claude Code runs as
row has Show screen in the interactive mode (`claudemode.js`), which opens
each run's screen under the row and reads `GET /api/claude/screens` every
second while it is open (`claudescreen.js`, imported on the first press):
the GUI's Go side asks the gateway (`claude_screens.go`), since the
gateway's route answers no page. `TestClaudeRunsShowTheScreen`,
`TestShimShowsItsScreenWhileStarting`, `TestScreenAsDrawn`,
`TestClaudeCodeScreenPrintsEachRunsScreen`, `TestClaudeScreensAskTheGateway`,
`claude-screen.test.cjs`.

## How large one Claude Code process may grow (`claudeRunBudget`, #3256)

`claudeRoom` bounds how many Claude Code processes run, not how large each
is. A run is kept for its conversation's next turn, turn after turn, and a
service that is never restarted kept one for days: on a 31 GiB host a
`node-MainThread` in magpie.service reached 8 GiB RSS and the kernel's OOM
killer took the machine's other work with it.

Each time a run's reply ends, `sizeUp` (`claude_rss.go`) reads the
resident memory of its process tree and logs it with the pid
(`proc.Tree.RSS`: the command and every process under it, from
`/proc/<pid>/stat` on Linux, the kernel's process list
(`kern.proc.all`) and each process's `proc_pidinfo` task info on macOS,
`ps -A -o pid=,ppid=,rss=` on other Unixes through `proc.Ask`, and the
working sets of every process in its job on Windows, where an npm
install's `claude.cmd` is a cmd.exe with the node under it). It reads
it beside the request, never on it: the turn's reply and its handler
end first, and the run is kept (or let go) when the reading comes back.
Before, `ended` and `park` read it in line, through `ps -A` on macOS. On
a Mac with a stale NFS mount `ps -A` sits in the kernel, past SIGKILL,
and exec's Wait waited on it for good, so every finished turn held its
key's slot until all were held and each new request waited 120s for a
429 (mayne_wong on X; `TestHungRSSHoldsNoTurn`,
`TestHungRSSHoldsNoParkedTurn`). A reading is given 5s (`rssLongest`);
past that it counts as unknown, the run is kept, and while one is still
stuck no other is started (`TestTreeRSSHungListingHoldsNoCaller`). Every
`ps`, `pgrep`, `pkill` and `lsof` magpie runs goes through `proc.Ask`,
which returns when its time runs out whether or not the tool has ended,
and answers the same question with an error while it hasn't
(`TestAskReturnsPastAToolThatDoesntEnd`,
`TestProcessToolsGoThroughAsk`). On Linux what runs is read from `/proc`
instead (`proc.List`, `Family`, `Matching`): a container's image often has
no `ps` or `pgrep`, magpie's own among them, and every listing failed there
(hanzai on Discord; `TestListsProcessesWithoutPs`). The whole
tree counts because an interactive run's command is `magpie
claude-tui-helper`, with the claude that holds the memory under it: read
alone, the helper's few MiB kept a bloated claude idle turn after turn.
The runs list (`magpie claude-code`) shows the same figure. The budget is an eighth of the
memory magpie may use (`memLimit` on Linux, `proc.MemTotal` elsewhere), at
least 1 GiB and at most half of that memory (256 MiB in a 512 MiB
container, where the 1 GiB floor alone could never be reached before the
kernel's OOM killer), 4 GiB where neither is known. It is read once per
process.

- A whole turn (`ended`, stop) over the budget: the run, kept idle as the
  turn ended, is let go unless its next turn has taken it already. Its
  session is shelved at the conversation's key (`letGoOversized`), and
  the next turn resumes it in a new Claude Code (`--resume`), told only the
  new messages, so Anthropic's cache is read as before.
- A reply that called the client's tools (`park`) over 1.5× the budget:
  the run is let go if it still waits on those results, and the results start a new run told the whole
  conversation. It has no session to shelve there, so it waits for more.

Each Claude Code a run starts logs its pid and model when it starts, and its
run time, how it ended and its peak RSS (`proc.PeakRSS`, rusage
`ru_maxrss`; not on Windows) when it ends: an OOM report's pid can be found
in magpie's log.

## The run's working folder (`clientWorkDir`)

Claude Code tells its model the folder it runs in as the "Primary working
directory". A run has no tools of its own: the client's run in the
client's folder. Run in magpie's shared work folder (`claudeWorkDir`,
`<tmp>/claude-work-<uid>`, plain `claude-work` in a Windows profile), the
model was told that folder. It then wrote the client's files there,
through the client's own tools, while the client's own prompt named
another folder. Under a real Claude Code client,
`pelican.html` landed in magpie's folder.

A run therefore starts in the folder the caller names. `clientWorkDir`
reads the system prompt and every message that is not the model's, and
takes the folder the first of them names (in that text, its last line).
It knows four ways of naming it:

- Claude Code: "Primary working directory: X";
- Codex: `<cwd>X</cwd>`;
- OpenCode: "Working directory: X";
- pi: "Current working directory: X", and from pi 1.x a `<cwd>` section
  with the folder on a line of its own (`<cwd>\nX\n</cwd>`).

The path's `&`, `<` and `>` may come as entities (Codex, Claude Code) and
are read as the characters. A `<cwd>` read only on one line missed pi
1.x's: its runs started in magpie's shared folder under the temp folder,
and its model was told both folders (fysly on X), so `clientWorkDir` reads
`<cwd>` as the folder rules' `workDirIn` does.

The first text counts, not the last, so a conversation keeps one folder.
Claude Code says a move (`cd`) as a later "# Environment update" message,
"Primary working directory: /y (was /x)". Taking that one gave a run
started again for the conversation (its saved session resumed, a branch,
a replay) another prompt than its first run: `envTurnsNote` names the
folder, and a run in the caller's own folder has that folder in Claude
Code's environment and saves its session in that folder's project, so
`--resume` found nothing. Either way the prefix after Claude Code's own
part changed and the whole conversation was written to the cache again
(EricWvi on X: …/frontend, then …/frontend/src, the cache read flipping
between under 10% and over 90%). The move still reaches the model in the
conversation, as the caller said it. Not measured: whether a model told
the first folder in `envTurnsNote` after a move misreads the update.

The folder is taken only when it is an absolute path to a folder on this
computer. Otherwise, as for a Windows path on a Mac, or no folder named,
the run starts in the shared folder as before. A Claude Code in WSL
always takes the shared folder.

A request from another computer (`Request.elsewhere`) is always told its
own folder and system: its run is in the shared folder, with the notes of
`envElsewhere` below (jian_man58203 on X). `agentElsewhere` decides it
once a request (`caller.elsewhere`). An agent is here when its request is
this computer's own (`ownComputer`): over loopback, from one of this
computer's own addresses, or from a WSL distro of it. A request a proxy
or a tunnel passed on is not, with `MAGPIE_TRUST_PROXY=1` either. One a
magpie passed on is here only when that magpie's id is this one's, so an
agent on another computer whose magpie comes in through a forwarded port
(`ssh -L`) is elsewhere too.

A run in the shared folder for a caller that names a folder
(`Request.envElsewhere`) has Claude Code's prompt give this computer's
platform, OS and the shared folder, and the caller's give another's. A
model told both spent tool calls finding out which is real (vv_nil on X:
a Mac client of a Linux gateway). Since every tool is the caller's,
`renderClaudePrompt` ends the caller's instructions with
`envElsewhereNote`: the environment they describe is where every tool
runs, and goes before one given earlier. It names no app or vendor, since
it goes upstream. Not measured: how many tool calls it saves on a real
run.

An agent on another computer whose instructions name its folder but not
its system (`Request.envSystemUnsaid`), or not whether the folder is in a
git repository (`Request.envGitUnsaid`), as pi's name neither, had only
the run's own environment's word for them, said of this computer and the
shared folder. Its note goes on with `envUnsaidNote`: what its
instructions leave out is not known. One that says both is told the note
alone, and so is an agent on this computer, whose prompt stays what it
was.

A caller on another computer (`Request.remoteCaller`, not `local`) that
names no folder (`Request.envUnknown`) has only Claude Code's environment
to go on, and that is the gateway's. packinggoods on Discord, a Mac
client of a Windows gateway, had every command wrapped in PowerShell.
Such a caller's instructions end with `envUnknownNote`: the environment
given elsewhere is not where the tools run, so no platform, shell or path
is taken from it. A caller with no instructions of its own gets the
block for the note alone. A caller on this computer that names no folder
is told nothing more: Claude Code's platform and shell are its own.

Claude Code has no option to leave its environment out. In 2.1.312 it
is a `<system-reminder>` in the run's first message, before magpie's
text, with `--system-prompt-file` too; the SDK's `excludeDynamicSections`
only moves it there. So a lean run (`claudeLeanPrompt`) is told the same
in its system prompt (`leanSystem`), the named-folder note worded as
`envElsewhereLeanNote` since the environment comes after it there
(`envNote` picks the note).

Claude Code 2.1.296 and later, as a client, give their own environment
the same way: a `{role: "system"}` message after the user's first, not
in the system prompt. For such a caller (`Request.envInTurns`, from
`clientNamedWorkPlace`) "the environment these instructions describe"
pointed at instructions that describe none, while the caller's came
after them as a message (packinggoods again, after v0.1.2093). Its
instructions, or a lean run's system prompt, end with `envTurnsNote`
instead: of the environments the conversation gives, the one whose
working directory is the caller's is where every tool runs. It names the
folder, not a place: which environment comes last depends on Claude
Code's version and the model. Not measured: whether a real model on a
Windows gateway then stops writing PowerShell.

Claude Code 2.1.336, as a client of a server it sends no
`mid-conversation-system` beta to (magpie's gateway), gives its
environment as neither: it is a `<system-reminder>` text of its own at the
head of the user's first turn ("# Environment\nYou have been invoked in
the following environment: \n - Primary working directory: X …"), beside
its hooks' output, its CLAUDE.md and the date. `clientNamedWorkPlace`
read a user turn only for the forms other callers state there, so such a
caller named no folder. On this computer its run worked in the shared
folder and was told nothing more, so the model had two working
directories, the client's and the run's. On another computer it was told
`envUnknownNote`, that the environment given elsewhere is not the tools',
which fits the client's as well as the run's (kitty123152 on X: a Mac
client of a Linux gateway, whose model took
`/tmp/magpie-claude-work-<uid>` for the only folder it could work in).
`claudeEnvReminder` reads a text that is wholly such a reminder ("#
Environment" or "# Environment update") as the caller's own word, so a
caller on this computer has its run work in its folder, and one elsewhere
is told `envTurnsNote`. A user's text that quotes the reminder, or a
reminder of something else that names a folder, is still not read.

The client's context before the conversation's first reply goes with the
caller's instructions, not with the user's words (`callerContext`): its
`{role: "system"}` messages, and a user text that is wholly such an
environment reminder. It is appended to `leanSystem`'s instructions
(`withContext`), so it is in a lean run's system prompt and the
interactive mode's `append.md`, and in `-p` it closes the
`<external_system_instructions>` block; `renderClaudePromptAt` leaves
those parts out of the typed turn (`movedParts`). Until then it was typed
into the run's first message after the user's words: a Claude Code
2.1.336 client's plain "你好" reached Anthropic as one human text of
11,420 characters, its last 10,836 the client's context ("You are
powered by the model named Opus 5.5 …", its tools, auto mode's rules,
the date), where Claude Code itself sends that context as a system
message. kitty123152 on X saw every new Opus 5.5 conversation in the
interactive mode fall back to Opus 5; whether that typed text is what
Anthropic's check reacted to was not confirmed, since that takes a real
account. A system or developer message after the first reply is told in
a `<system-reminder>` (`systemAsReminder`), as `responseInstructions`
does for a translated request. The instructions now carry the client's
environment and date, so they vary by folder and day; before, the same
text sat after the user's words, where no other conversation could reuse
it. A conversation started on an older version writes its run's prompt to
the cache once more after the upgrade.
`TestClaudeCallerContextGoesWithItsInstructions` and
`TestClaudeCallerContextInALaterTurn` hold it.

The client's hooks' output and CLAUDE.md in that turn are the client's
and reach the model as the client sent them. The run's own are none:
under a real Claude Code 2.1.336 with a SessionStart and a
UserPromptSubmit hook, and a CLAUDE.md, in the user's settings, the
work folder's `.claude/settings.json` and `settings.local.json`, and the
work folder, the run's request had none of them, in `-p` and in the
interactive mode. A hook in the managed settings (`/etc/claude-code` on
Linux) was not tried: `--setting-sources` doesn't cover it.

Nothing else of the folder reaches the run. `--setting-sources ""` loads
no CLAUDE.md, settings or skills from it. That also kept the user's own
`disableDeepLinkRegistration` from every run, its warm-up and its usage
helper, and each registered the `claude-cli://` URL handler again (#4928):
they are given `--settings {"disableDeepLinkRegistration":"disable"}`,
flag settings, which `--setting-sources` doesn't control
(`disableDeepLinkSettings`). Auto memory is off, and
`CLAUDE_CODE_DISABLE_GIT_INSTRUCTIONS=1` keeps the repository's status out
of the prompt, which would change it, and Anthropic's cache with it,
whenever a file changes. The system prompt magpie sends is unchanged; only
the folder Claude Code runs in is.

Every run, a caller's turn and a one-off, is given
`CLAUDE_CODE_DISABLE_ARTIFACT=1` (`cleanClaudeEnvTTL`), in place of any
inherited value, and `claudeEnvVars` forwards it into WSL too. The run has
no Artifact tool, but while that tool is eligible Claude Code's interactive
mode names a scratchpad directory in its environment (2.1.334). The model
can put the caller's files there through the caller's tools, and
`removeSession` removes the directory with the session (#8651). This
disables Artifact's scratchpad path, not the separate `tengu_scratch`
feature flag. `TestClaudeRunsDisableArtifact` and
`TestClaudeArtifactSettingReachesWSL` hold the environment contract.

A run's sessions are saved in that folder's project
(`<config>/projects/<the caller's folder>`), beside the user's own Claude
Code sessions there when the run is on the user's own sign-in. Claude
Code's `--resume` picker lists them while they last. A run's session is
removed there by its id, when it ends or is discarded (`removeSession`).
A session a stopped gateway left there is swept as in magpie's own folder,
but only the runs' (`sweepSessions` with `runsOnly`, known by their ids
through `bridgesid.Is`); the user's own sessions there are never touched.
Left there, a stopped gateway's runs piled up in the user's `claude
--resume` (YZSR on Discord: 12 of a folder's 14 sessions were the runs').
At the first run a gateway starts, `sweepRunSessions` does the same for
every project of Claude Code's own folder, so a caller's folder no run
goes to again is cleared too. A saved account's projects are in its own
config folder, which the user's `claude --resume` doesn't read; they are
swept when a run goes there. A run's session in use (a live or idle run,
the shelf) is still listed while it is kept, up to `idleLongest`, or
until the account's limit resets. `TestClaudeRunSessionsSweptFromEveryProject`.

Every session a run saves is named by `bridgesid.New`: a new run's
(`--session-id`, in `-p` and in the interactive mode, whose helper keeps
the id it is given), a replayed transcript's (`replaySession`) and a
branch's copy (`cutSession`). The id is a version 4 UUID whose last six
bytes are a keyed hash of its first ten, the key a random file of this
computer's (`<config>/claude-bridge-session-key`), so to Anthropic, which
Claude Code tells the session id, it is as random as any. The
local-session readers (`listCCFiles` in `internal/sessions`, through
`bridgesid.Is`) leave such a session and its sub-agents' files out: read
as a session of the user's Claude Code, each call the gateway counted
under the agent that asked was listed and counted again as "Claude Code ·
Local session", in the request log, the usage ledger, cost totals and
the Sessions page (iwinux on X). A session saved before 11-14 has a plain
random id and is still read until it is removed (when its run ends, or
by the sweep); a stopped gateway's leftover from before then in a
caller's folder stays until the user removes it. `TestClaudeRunSessionsAreTheBridges`,
`TestClaudeCutSessionIsTheBridges` and `TestBridgeSessionsAreNotLocal`
hold it.

## Files a run leaves

- Its session: `<config>/projects/<work project>/<session>.jsonl`, for
  `--resume` (`claudeSessions`). It is removed when the run ends unless
  shelved or kept for a branch ([A run that ended during a
  turn](#a-run-that-ended-during-a-turn-6528)), and when a saved session
  is discarded (`removeSession`).
  `sweepSessions` removes those a stopped gateway left in magpie's own
  work folder's project, once older than `idleLongest` plus a minute; in
  a caller's folder (`clientWorkDir`) and, once a gateway, in every
  project of Claude Code's own folder (`sweepRunSessions`), only the
  runs' (`bridgesid.Is`).
  A session still in the persisted shelf, the in-memory shelf, an active run,
  or the transfer from shelf to run (`resuming`) is protected. This includes
  quota waits longer than an hour. `loadShelf` removes the file and publishes
  its entries under `shelfFileMu`, which the sweep's snapshot holds too;
  the bridge lock is taken for the shelf alone, never across the file's
  reads. An
  unreadable or unknown-version shelf skips the destructive sweep.
  `TestClaudeSweepKeepsQuotaSessions`, `TestClaudeSweepUnknownShelfLeavesFiles`.

- Claude Code's temp files for the session, the images it was given:
  `<CLAUDE_CODE_TMPDIR or /tmp>/claude-<uid>/<work project>/<session>`
  (`claudeTempDir`, not on Windows). They are removed with the session
  (`removeSession`). The sweep removes those whose session file is gone and
  in which nothing changed for `tempLongest` (a day). The folder is
  the run's work folder's for every account, and another account's session files
  are in its own config folder.

A run started anew still sends every image in the conversation. Replacing
earlier images with a placeholder would change what the model sees, and
magpie doesn't do it.

## Tool results another request answers first

A request with tool results finds the run waiting on those calls (`match`)
and claims it (`claimResume`) until the reply it is resumed for ends. More
than one request can carry results for the same calls: Claude Code's fork
sub-agents each start from their lead's conversation as it stands, its
reply's calls answered with the placeholder "Fork started — processing in
background" and the fork's directive after, and they come at once with the
lead's own next turn; a client may also send a turn again while the first
is still answered. The first to claim the run goes on in it. Each of the
others, and one whose run has ended, is a conversation of its own from
there and gets a run started anew (`answeredElsewhere` in the log). It is
never refused: Claude Code doesn't retry a 409, and the agent that sent it
stops (ylorn on Discord).

Such a run doesn't start from the whole conversation (`branch`). Told in
one message, the conversation is a prefix the cache has never seen, so a
900K conversation was written to the cache again for each fork. Aisiverto
on X saw two requests 100ms apart: one read 900K and the other wrote 877K.
Each cost about a fifth of a Pro plan's five hours. The run that made the
calls instead keeps where in its session each call of the client's tools
was written: the uuid on Claude Code's `assistant` line (`noteLines`). As
it parks on them, it also keeps the conversation those calls answered
(`historyKey`, set in `park`), by the ids of the calls the client was
shown (`shown`): the interactive mode tells a reply's session lines after
its stream, read from the file, so the run parks before it has them, and
`noteLines` keeps that conversation when the line comes. Before 11-05 only
lines already heard were given it, and a late one took the next park's
conversation, so an interactive run's branch missed in the usual order:
a fork's directive, or (as kay20475 on X saw it, by its shape) Claude
Code's AgentSummary for a sub-agent, carrying the results the sub-agent's
own next turn had taken, was told the whole conversation in a new Claude
Code each time, pasted as one text, and read only the tools and system
prompt from the cache (6% of 169k, twice 35s apart). A
request no run takes, whose last reply's
calls a live run of the same owner made, from the same conversation, goes
on in a branch of that run's session. The branch's run copies the
session's lines up to the reply's uuid into a session file of its own
next to it, its `sessionId` set to the copy's id (`cutSession`, which waits
up to `cutWait` for that line to be whole), and starts with
`--resume <copy>` in the mode its source run had (`savedSession.tui`):
interactive for an interactive run, `-p` for a `-p` one while the
interactive mode is off. With it on, a branch of a `-p` run's session (one
made before it was turned on) is told the whole conversation in a new
interactive Claude Code instead (`startRun`): its prompt isn't the
interactive mode's, so the cache has nothing of it to read. A `-p` run
started for a message the interactive mode didn't take (`keepsPrint`)
is branched as `-p` (#7616). Until 11-01
it was refused with a 502 (`branch` in `claudePrint`). Claude Code's own
`--fork-session --resume-session-at` cut is not used, as the interactive
mode ignores `--resume-session-at` and resumes the whole session, and a
`-p` branch of an interactive run's session read only tools and system from
the cache (the prompts differ; measured on mote with 30 MCP tools). The
copy is Claude Code's session as it asked it of Anthropic, so it reads the
lead's cache: with the real Claude Code 2.1.316 on mote, a cut copy
resumed interactively read 7648 tokens and wrote 14, and with `-p` read
24009 and wrote 13. The translator passes each interactive assistant row's
uuid through (`TestTranslatorTellsTheRowsUUID`), so an interactive run's
lines can be cut. It is told only the results and what came after, as a
turn after an unshelve is. The lead's session file stays the lead's, and
the branch owns its copy, as an unshelved run owns its session.
Calls it answered nothing for get a synthetic error result. There is no
branch with a client's own cache marks, of a `-p` run under Interactive
only, from a run that was rewound, closed or has no session (one in WSL,
or one whose work folder couldn't be made, keeps none on disk; Windows,
macOS and Linux keep theirs), or when the conversation before the reply isn't
the one the run answered. Then, and when the cut or the resume fails, the
run is told the whole conversation as before.
`TestClaudeCutSessionCopiesAsFarAsTheLine` and
`TestClaudeForkBranchesOffTheLeadsSession` holds it.

### A run that ended during a turn (#6528)

A run can end in a turn the client still goes on with. It waited on the
client's AskUserQuestion past `runTimeout` ("it waited as long as it
may"), or its client went away mid-reply in a turn that can't be taken
back (`letGo`: the interactive mode, or calls in the client's hands).
Before, its session went with it (`removeRun`), and what came after found
no run and was told whole to a new Claude Code. recih saw an answer given
two minutes after the timeout write 118K tokens to the cache, and a
tunnel drop's two retried sub-agents and their delayed AgentSummary write
305K.

Now `removeRun` keeps such a run's session for a branch to be cut from
(`keepEnded`, [`claude_ended.go`](../../internal/gateway/claude_ended.go)),
in the same `b.mu` section that takes it out of `runs`, so no request
between finds it in neither. The run object is kept as it ended: its
session id and folders, the call lines (`lines`, each with the
conversation its reply answered), `told`, `convKey`, `backLine` and
`backMsg`, the starts of the turns it was resumed for (`turns`), and its
mode, owner and prompt flags. Kept: a session on disk with a call line, a
turn start or an earlier turn's start to cut at (`keepable`). Not kept: a run
on the shelf (its file is the shelf's), one whose turn was taken back
(`rewound`), one with the client's own cache marks, one whose account was
handed over to Claude Code, or a run that is still answering when the
gateway stops. `abortAll` writes the kept runs to `claude-shelf.json`,
with their call lines and `backLine`/`backMsg`, so `branch` and
`retryBranch` find them after the restart. Each is kept `endedLongest`
(`idleLongest`, the cache's hour), and
`endedMost` (16) at most, the oldest let go first; letting one go removes
its files.

`branch` and `retryBranch` look at the kept runs after the live ones, the
one that ended last first, with the same rules except that a kept run is
closed. `retryBranch` and `supersede` take a run only under the request's own
system prompt (`under`, `systemKey`): the same first message under another
one is another conversation, not the turn sent again (#11896). The shelf
keeps both keys; a file from before them finds no such reply, and the
conversation is told whole once. `turnBranch` looks at both, the latest
started run first. Tool results that come after (the late answer, or a retry of a continuation)
are cut after the call's line and told the results; a delayed
AgentSummary on the history before them is cut before the calls
(`cutBefore`); a turn sent again after its run ended answering it (a
retry after a dropped connection) is cut before the turn
(`backLine`/`backMsg`) and told the turn; a new turn after a reply the
run began a turn at is cut after that reply (`turns`) and told the turn. A kept session is never taken
or written: each branch cuts a copy of its own, so the AgentSummary after
a recovery still branches. The log says the run ended, when, and why
("the run this conversation goes on from ended 2m0s ago (it waited as long
as it may); its session, kept since, is branched").

Claude Code 2.1.316 writes a reply's text and `tool_use` lines when the
reply has streamed, before the tool runs, in both modes; killed (SIGTERM)
while an MCP call is held, it adds only `cost-state` lines, no result and
no interrupt marker (tried on 11-13 with a mock Anthropic and an MCP tool
that never answers). So the kept file has the call line, and a cut after
it leaves the reply's call open for the results the branch is told. No
tool is run again: the branch is told the client's results.
`TestClaudeAnswerAfterTheRunEndedBranchesOffItsKeptSession`,
`TestClaudeEndedRunsSessionsAreBounded`,
`TestClaudeTurnSentAgainAfterItsRunEndedBranchesOffItsSession`.

### A saved session's calls (KiKu_jiang on X)

A saved session keeps its run's call lines (`savedSession.lines`, with
`lineSeq`): `shelve` copies the run's newest `linesMost` (`keptLines`),
none for a run taken back or with the client's own cache marks, and
`keepBeforeTurn`'s cut copy keeps those whose line the copy has
(`linesIn`), as does `cutBehind`. After the shelf, `branch` looks at the
sessions on the shelf of the same owner, the latest first, with the same
`told` check, when no live or ended run has the reply's calls: it calls
`loadShelf` first, so the file a stopped gateway left is read for a branch
too. The branch is a copy cut at the call's line, as of a live run, and
the session stays on the shelf for its conversation's next turn. A run
started from a whole saved session (unshelve) takes its lines as its own
(`inherit`), older than any it notes, so a request answering a call made
before the restart branches off that run's session once it has answered a
turn too. A shelved session of a lean run, or a `-p` one while the
interactive mode is on, is not branched. Before, a restart lost every
call's place: KiKu_jiang's /compact after an update, answering a reply's
calls made before it, found "no run of the account made the calls", and a
new Claude Code was told the whole conversation (171.5k written to the
cache, 15.5% read) where the same request before the update read 236k
and wrote 3.5k. `TestClaudeCallsMadeBeforeARestartBranchOffTheSavedSession`
(on the shelf, resumed since, and a file with no lines),
`TestClaudeShelfEntryLinesBounded`.
`retryBranch` reads the same file. It chooses the latest shelf entry of
the owner whose `convKey` is one the request's conversation carries, and
whose `told`, mode and system prompt match the request, and whose saved
`backLine`/`backMsg` cut the conversation before the turn.
`TestClaudeRestartEndedAnswerBranches`,
`TestClaudeRestartParkedResultsBranch` and
`TestClaudeRestartRetryBranches` hold the restart paths.

## The user's words beside tool results (#872, #1878)

A user message can hold tool results and, after them, text blocks of the
user's: Claude Code's AgentSummary asks for its sub-agent's progress label
that way ("Describe your most recent action in 3-5 words. Do not use
tools.", JinJieBeWater), a fork its directive, and an older Claude Code a
message sent while a tool ran (#872). The words are the user's, and both
ways a run is told them keep them apart from the tool's output:

- **A run told the messages as text** (`renderParts`, for a run started
  anew and for a resumed turn): a text or file part after a tool result in
  the same message closes the result, `[end of tool result id=…]`, and is
  marked `[user message]`. Before, it ran on after the tool's last line
  (`SOURCE_LAST_LINEDescribe your…`), and the model read it as tool output
  and went on with the task. A result followed by nothing, or by another
  result, is told as before.
- **Results that go on in their run** (`match`, `continueWith`): `match`
  no longer adds the words to the last result's text, which made them part
  of the MCP result. `saidWithResults` takes them, and `continueWith`
  writes them to Claude Code's input as a user message (`queue`) before it
  hands the results over, and waits for Claude Code's `command_lifecycle`
  "queued" for that message's uuid (at most `queuedWait`, 2s; a version
  that doesn't say goes on after it). Claude Code then tells its model the
  message with the result, as one the user sent while it worked ("The user
  sent a new message while you were working: …"), within the turn. Tried
  with the real Claude Code 2.1.296 against a local mock of Anthropic: the
  next request holds the tool's output, then that reminder, and the turn
  ends with one `result`. Handed over after the results, a message could
  come after the model's reply and start a turn of its own.

What the client's agent puts beside the results is not the user's (#2060).
Claude Code 2.1.296 sends its hooks' notices ("PreToolUse:Bash hook
additional context: …"), its `<total_tokens>` count and a message the user
sent mid-turn as one `{role: "system"}` message after the results; older
versions send them as `<system-reminder>` text blocks in the results'
message. `saidWithResults` takes from a system message only the words
after "The user sent a new message while you were working:" (or "The user
sent the following message:"), without Claude Code's ask around them, and
leaves out a text that `agentNotice` knows: empty within its reminder
tags, a hook's notice of a known kind, a token count, or a lead `userWords`
drops (`injected`). Before, nearly every call of a client with a hook was
followed by "The user sent a new message while you were working:" and the
hook's output, or nothing (the run's Claude Code doesn't show a bare
`<total_tokens>`). `renderParts` closes a result before such a notice
without marking it `[user message]`. A reminder with other words in it is
still the user's, as #872's was.

A background sub-agent's `<task-notification>` (with its "[SYSTEM
NOTIFICATION - NOT USER INPUT]" head) is not the user's either, but the
run's model must hear it. Claude Code 2.1.310 sends one that finishes while
its main agent is mid-turn as a `{role: "system"}` message after the
results (several that finish together share one text block), or as text
after them in their message. `withTaskNotices` appends each to the last
result, inside `<system-reminder>`, as Claude Code itself does for a
notification that lands in a tool's result, and `saidWithResults` strips
them before judging what is left. Before, `agentNotice` dropped them
whole, the run never heard the sub-agent finished, and the main agent
waited for it (stones_2026 on Discord). A notification after a reply is a
turn of its own and is told as it is.

A skill's body is not the user's either. Claude Code sends a loaded
skill's SKILL.md as a text block after the Skill call's result, starting
"Base directory for this skill: ", and `desktopNote` counts that as an
agent notice (#5403), so the run's model got "Launching skill: …" and
nothing it said. `withSkillBodies` appends each such body to the result
of its Skill call (the first that has none yet), or to the result before
it, and the [skill router](skill-router.md)'s entry and every skill
reach the run whole. `TestSkillBodyRealClaudeCode` holds a real Claude
Code request.

Where the result ends is said by the message's parts alone. A tool whose
output says "Do not use tools." has it told as its output, inside the
result.

Images after the results are told apart by the words beside them
(`toolsImages`). A message of images with no words, or with only pi-ai's
"Attached image(s) from tool result:" heading (`piToolImages`, which pi-ai
sends over Chat after the tool messages, #1382), holds a tool's images:
`match` hands them over with the result before them, the heading added to
its text. Gemini's inlineData beside its functionResponse and Codex's
view_image message are of that shape too. A message with words of the
user's and an image is the user's: `saidWithResults` takes the words,
`imagesWithResults` the images, and `continueWith` writes both in one
user message (`queue`), the images as image blocks after the words, which
the interactive mode pastes as files. Before, any message with an image
was read as the result's caption: iwinux on Discord stopped a bash call,
then sent words and a screenshot, and the words were run into the
aborted call's error text while the screenshot went with that error.
`affinity.go`'s `turnBegun`, `withTaskNotices` and `withSkillBodies` read
the same predicate.

An MCP answer that is an error keeps only its text in Claude Code
(2.1.316 throws it as `McpToolCallError`, its text items joined), so the
images of a failed tool's result never reached the model. `mcpResult`
answers such a result, when it has images, as no error, its text headed
"[the tool call ended in an error]"; one of words alone is still an
error.

A request with words beside the results still takes the run waiting on
the calls when it comes first (`claimResume`). An AgentSummary that does
is answered in the sub-agent's run, and the sub-agent's own next request
then gets a run started anew, as any request after another answered the
calls does. Starting such a request anew instead would tell the whole
conversation to a new run, a prefix the cache has never seen (#1716,
#1717), for every message sent mid-turn.

## Tool calls written as text

A run told the conversation as text (`renderClaudePrompt`, and
`renderClaudeTurn` with the client's own calls in the turn) is shown each
past call as a `[tool call <name> id=… args=…]` line and each result as
`[tool result id=…]`. The model can copy that form and write its calls as
text: Claude Code has no call to make, the turn ends with end_turn, and the
client shows the lines as the reply's words while nothing runs (Zhenzhen on
Discord: Claude Desktop on Fable 5.1 got
`[tool call mcp__magpie__Bash id=toolu_0Validate bash args={…}]`).

- Such a prompt ends with a note (`pastCallsNote`) that the lines record
  earlier calls and that writing one calls nothing. A prompt with no call in
  it is told as before.
- `readOutput` holds back a reply's words from the first line that opens
  with `[tool call `, `<invoke name=` or `<function_calls>`
  (`textCallOpens`, `textCalls`): the last two are Claude's own call
  written out (packinggoodsllc_07668: Claude Code through a group of
  Claude models was shown `<invoke name="ToolSearch">…` and a
  `*Result: …*` the model made up). Words before it, and lines that only
  start like it, go on as they come. A reply that ends there with end_turn
  and calls none of the client's tools isn't ended: once its turn's
  `result` is in, the run is told `textCallsAsk` as a user message, and the
  reply goes on in the next message (one `message_start`, as after Claude
  Code's own call), so the client gets the real `tool_use` and its results
  go on in the run. It is asked once per reply: written as text again, the
  words reach the client as written. A run with no input to write to, or a
  reply that called the client's tools too (the text is left out), is
  not asked.

## A client's tool called by its bare name (#10713)

The client's prompt, skills and reminders say `Bash`; the run has
`mcp__tools__Bash` and none of Claude Code's own tools (`--tools ""`). A
model that calls `Bash` is answered by Claude Code itself, "No such tool
available: Bash. Bash is disabled for this session, in subagents as well as
here.", and asked again. It took that for a fact and ended its turn, and
the client got a 200 with no `tool_use` (zalan159, StevenGuo42; #958). The
bare call never reaches the MCP helper, so handing it to the client leaves
its result with no run to go to (#3373). `claude_bare_calls.go`:

- `toolStart` notes a call of a declared tool by its bare name
  (`noteBare`). Claude Code's own `WebSearch`, where the run has it on
  (`ownSearch`), and a name the client didn't declare aren't noted.
- After a message that called tools so, and none properly, `readOutput`
  holds back the reply's words (`bareCalls`). A proper call lets them go
  before it. A reply that ends with end_turn instead isn't ended: once its
  turn's `result` is in, the run is told the names it has the tools under
  (`bareCallsAsk`), and the reply goes on in the next message, as after
  `textCallsAsk`. Once per reply; a run with no input to write to and a
  reply that stops for another reason (`max_tokens`) keep their words.
- A run that called one tool properly and another by its bare name is
  waiting on the client's result: the names go at the end of that result
  (`withBareNote`).
- What the client's `ToolSearch` loaded is said to the run by the run's own
  name, "Tool mcp__tools__ExitWorktree is loaded and can be called now."
  (`loadedAs`), in the live run and in one told the history.

What the run is told goes to Anthropic, so it names neither magpie nor
Claude Code (`TestClaudeBareCallsAskIsNeutral`). A test of this feeds
`readOutput` the real order: the bare call's message, Claude Code's own
error as a user line, then the model's next message.

## A refusal Claude Code goes on from (Chixi_Fang on X)

Claude Code 2.1.316 doesn't end a turn at a refusal. At the first
`stop_reason: refusal` it writes a `system/informational` line and a
synthetic user message and asks the same model again; at the second it
writes `system/model_refusal_fallback` and asks its fallback model
(claude-opus-4-8 for an Opus 5.5 run), whose answer ends the turn with
`result` `success`. Only when the fallback refuses too does it write
`system/model_refusal_no_fallback` and a `<synthetic>` "API Error: …"
message, and end with `stop_reason: refusal` (`-p`) or
`error_during_execution` with `api_error_status` 0 (the TUI). The TUI's
lines are whole messages; the retracted try is left out of them.

So `readOutput` doesn't end the reply at a refusal from Claude Code's own
model (`refused`, not `theirs`, not a schema reply): the next message goes
on with the same reply, as a continuation does, and its words follow the
ones streamed before. A refusal's `stop_details` (its category) is held
(`heldIfRefused`) and told only if it stands: at a `result` with no API
status, or at the end of the output (`refusal`). The client then gets a
refusal with its stop_details, as before, so the gateway's `hw.refused`
still decides about the next account (b01766d13). A `result` with a
status after a refusal is that error (a retry that failed), not a
refusal. A fallback that answers is a 200 with no refusal anywhere, so
nothing moves to another account.

Claude Code keeps the session on the fallback model from there, so a group
may want the conversation elsewhere (koohoko, #9705). When another model
than the one that refused answers, the continuing `KUsage` carries
`fellBack`, and the bridge tells the gateway (`noteFellBack`) before the
reply's end reaches the client. It counts for the group's rule "refused
earlier in this conversation" only; see `noteConvFellBack` in
[gateway routing](gateway-routing.md). The same model answering when asked
again is no fallback.

The model that went on is told on the continuing `KUsage` as `Model` and
`Served`: a stream has named its model at `message_start` and can't
change it, but the try records the fallback model (`Served`, `Swapped`),
and a reply told whole takes it as its model (`collector`). Words a
retracted try streamed before its refusal stay in a stream; Claude Code
shows the user the same. A reply that called the client's tools before
the refusal ends there, as before.

Claude Code's other fallback, on overload (529), needs
`--fallback-model`, which the bridge doesn't pass, as Claude Code itself
doesn't by default; that path is unchanged.

## The account's allowance on the reply (#1257)

Claude Code tells a run's account allowance in its stream-json
`rate_limit_event`, not as HTTP headers; in the interactive mode the
helper tells the same event from the tap, or with no tap the status
line's windows (see above). The bridge keeps it
(`provider.NoteClaudeLimits`) and says it again on the reply as the
`anthropic-ratelimit-unified-{5h,7d,7d_oi}-{utilization,reset}` headers
Anthropic sends (`limitHeaders`, from `provider.KeptClaudeLimits`): a share
from 0 to 1 and a Unix-seconds reset, for each kept window that says when
it renews. They are set when the request comes in, from what is kept, and
again as the reply begins (`relay`'s `begin`), once the turn's own
`rate_limit_event` is in. A run on Claude Code's own home that has moved to
another account says nothing (`ClaudeCodeMovedOff`), as its event isn't
kept either.

The event is also what makes good the reading claim the request took with
its lane (`lanes.began`, `readClaim`): a turn back by then is counted in
the account's reading only once an event tells a window
(`NoteClaudeLimitsWithOverage` says true), so one telling none, or
overage alone, or no event at all leaves it outside, as a Codex reply
without its headers does (#9148). The run holds the claim of the request
it answers now (`runTold`, a tool result's continuation, a resumed run).
`TestClaudeReadingClaim` and `TestClaudeReadingClaimWaitsForUsage`.
Each window also gets its `anthropic-ratelimit-unified-<window>-status`
(`allowed`, `allowed_warning` or `rejected`) when Claude Code told one
for it (gakiclin1 on X): the window's own in the event's
`unifiedWindows` (Claude Code reads it from the reply's `-5h-status`,
`-7d-status` headers; the tap does the same in the interactive mode), or
the event's `status` on the window its `rateLimitType` names, Anthropic's
representative claim, when that window tells none of its own
(`claudeLimits`). It is kept beside the share and reset it came with and
said only while the window kept is that one (`claudeStatusTold`): a later
reading of the window without a status, a `/usage` read of another share,
or a renewal leaves it off, and the second `limitHeaders` takes back one
the first set. Any other value is dropped (`ClaudeLimitStatus`), as
Claude Code drops it. The unified `-status`, `-representative-claim` and
the overage headers aren't said on a reply that succeeded (#7405 is about
the 429's).
They are on a failed reply too, and the gateway reads a reply's headers
for when to try again (`retryAfterSaid` in
[`routing.go`](../../internal/gateway/routing.go)): a unified window's
`-reset` counts there only beside its `-status: rejected`. Read as any
reset header was, the kept 5-hour window's made a passing 502 (Claude
Code's "temporary network issue") say "hours", so the account wasn't asked
again after a moment (#8824).
An event names only some windows (often `five_hour` alone): the rest
stand as last kept, after a restart as `quotas.json` kept them, when
they haven't renewed since (`keptClaudeWindows`; ifccod7391564 on X: the
week's ring went on a cold start, `TestNoteClaudeLimitsKeepsTheWeekOnDisk`).

A Claude Code signed in to claude.ai (its sign-in field set to
`claudeai`, `claudeSignIns` in `internal/agent/claude.go`) reads these into its status line's `rate_limits`, which
claude-hud shows. One that signs in to magpie with magpie's key
(`ANTHROPIC_AUTH_TOKEN`) ignores them: Claude Code 2.1.293 reads the
headers only for a claude.ai subscriber. A reply another provider answered
carries none.

## The way out's region (`internal/egress`, `claudeRegionHold`)

@alterxyz4 on X asked for a "canary": a warning when this computer's way
out to the internet is in a region Anthropic doesn't list in its Supported
Regions Policy, before Claude subscription requests go out from there.

- **The list.** `egress.Supported` is the policy's list (effective
  2026-11-12, 185 entries) by ISO 3166-1 code, and
  `TestSupportedIsThePolicysList` holds it to the page's text in
  `internal/egress/testdata/supported-regions.txt`. A listed country's
  territories count as supported (`territories`: Puerto Rico, Guam,
  Gibraltar, Réunion, Greenland…). Hong Kong and Macao are China's, which
  isn't listed. Ukraine is listed except for five regions a country code
  can't tell apart, so a way out in Ukraine always reads as supported.
- **The user's own list** (mamba on Discord; Claude editor → Advanced →
  Allowed ways out, `claudeWaysOut`). Regions by ISO code, IPs and CIDR
  ranges (`settings.WayOut`; saving anything else is refused, `us` is
  kept as `US`). Empty, Anthropic's list judges. Set, it alone judges: a
  way out is OK when its region or its address is in it, and the result
  says `mine`. A region the list needs and the lookup couldn't tell, or
  an address it needs and the trace didn't give, is Unknown. A stored
  result is judged again against the list each time it is read
  (`egress.Of`), so a list changed counts at once; the GUI looks again
  after saving one too.
- **The lookup.** `egress.Check` asks the trace page Cloudflare serves on
  Claude's API host, `https://api.anthropic.com/cdn-cgi/trace`, for its
  `loc=` and `ip=`. It is on the host Claude subscription requests go to,
  so a rule-based proxy (Clash, Surge) that sends only Anthropic's domains
  through a node sends the lookup there too; on another host it left
  direct and showed the wrong way out (1nuYasha_cck on X,
  `TestLookupAsksClaudesHost`). Cloudflare's edge answers it, with no
  account. It goes through the
  same proxy choice the Claude accounts' requests use (`ProxyOfLogin` over
  the Claude logins, `provider.ClaudeProxies`; `""` is magpie's own proxy
  setting), once per distinct choice. `XX`, `T1` (Tor), an empty or
  malformed code, a non-200 or a failed request are **Unknown**, which is
  neither fine nor unsupported: it draws nothing and holds nothing.
- **When.** `egress.Keep` (started by the gateway's
  `ListenAndServe`, and by the window's `startBackend`, one at a time in a
  process: a window whose gateway another magpie serves looks up for its
  own page and tray too) looks up at the start, again when the network or the
  set of proxy choices changes (a fingerprint of the interfaces' addresses
  and the choices, polled every 20s), every 15 minutes otherwise, and
  when the GUI's Check again or a never-looked-up choice asks
  (`egress.Again`). No Claude account, no lookup. A node switched inside
  a proxy app changes nothing magpie can see: with the hold off it shows
  at the next 15-minute lookup, or at once with Check; with the hold on,
  a request looks again itself (below).
- **What is shown.** `/api/providers` gives the Claude row `egress`, the
  worst result over its choices (`egress.Worst`: Unsupported over Unknown
  over OK). Unsupported draws a line over the Providers list
  (`egress.js`, imported only then) naming the region in the reader's
  language (with the address, and the user's list rather than
  Anthropic's, when `mine`), with Check again (`POST /api/egress/check`),
  and the tray's tooltip begins with a warning (`trayEgressTip`). The
  Claude editor's Advanced shows the way out itself, address · region,
  with Check (`wayOutRow`). With none in the list it read (one read
  before the first lookup ended), the editor looks it up once as it
  opens (`wayOutShown`, at most every 30s); a lookup that failed reads
  "Couldn't look it up", not "Not looked up yet". Neither says anything
  of bans or of keeping an account safe: the policy is Anthropic's, and
  magpie can only say where the way out is.
- **The hold** (Claude editor → Advanced → Hold requests outside supported
  regions, `claudeRegionHold`, off by default). On, `egress.Hold` refuses
  a Claude subscription request whose choice last read Unsupported, before
  any Claude Code starts: in the gateway's `attempt` (a 502 whose text
  starts `magpie held this Claude request`, `egress.HeldWords`) and in
  `proxied` (warm-ups and usage reads through Claude Code). A result of
  any state older than 30s (`Fresh`) is looked up again first, within
  5s (`HoldTimeout`), so a proxy turned back on lets the request go and
  a node switched to another country is held. Requests that come while
  such a lookup is under way wait on it (`recheck`): one lookup per
  choice, not one each. A lookup that fails is Unknown and holds
  nothing. `failure` reads a held reply as `failProxy`: nobody
  rests, and the next account or member is asked. A choice not looked up
  yet goes, and asks for a lookup.
  - It is off by default because Cloudflare's `loc` can differ from what
    Anthropic sees: a proxy that picks its node by something other than
    the host (a rule on the process, or a load-balancing group) can send
    the lookup and a request through different nodes. A wrong Unsupported
    must not stop anyone's requests; the warning says it, and the user
    decides.
  - Not held: the provider's own HTTP paths (token refresh, the usage
    endpoint), which aren't Claude Code runs.

## A restart to update

A run is a Claude Code process of this magpie's, so a restart to update
that hands the gateway to the new version ([GUI shell](gui-shell.md#a-restart-to-update-hands-the-gateway-over))
waits for the bridge's turns, and for none of the gateway's other requests
(`restartBusy` in [`handover.go`](../../internal/gui/handover.go): `Busy.Bridge`,
`Tools`, `BridgeLast`). A run's tool calls go to the gateway's port, which
the new one serves once it has the socket; a `claude-mcp` token the new one
doesn't know is forwarded to the old one's callback socket
(`ForwardCallbacks`, `forwardCallback`), which serves it until it quits
(`ServeCallbacks`). A run idle between turns ends with the old process, but
its session does not (#6292, recih on X): as the gateway ends
(`abortAll`), `keepShelf` shelves every idle run and writes the shelf to
`claude-shelf.json` beside the settings (temp and rename;
[`claude_persist.go`](../../internal/gateway/claude_persist.go)). Each entry
has the conversation's fingerprint (`turnKey`, which holds the account, the
model and the settings), Claude Code's session id, its project folders (the
config folder, so HOME, and the work folder), the account, the tools it was
told of, the cache marks, whether the run was lean, and the call lines it
had (`lines`: each call's id, its line's uuid, its place and the
conversation its reply answered, the newest `linesMost`, with `lineSeq`;
[a saved session's calls](#a-saved-sessions-calls-kiku_jiang-on-x)). A
file written before 12-02 has no lines: its sessions are resumed for their
next turn as before, and a request answering a call made in one is told
whole to a new Claude Code, as it was then. A line with no uuid, or a place
past `lineSeq`, is not taken. The next gateway's `unshelve`, when its shelf
has nothing for a turn, reads the file once it changed (`loadShelf`, which
takes the file away, so a session that went on in a run is never resumed
from a record of where it stood) and the turn starts Claude Code with
`--resume`, told the turn alone. A file that doesn't parse whole, another
version, an entry whose session file is gone, whose folder isn't a Claude
Code project folder, or that waited longer than `idleLongest` is unknown,
and the turn is told whole to a new run, as after a crash (no file is
written then). A conversation a client rewrote (`looseTurn`) is not kept,
and neither is a run still answering. An idle run, a run that ended in
its turn, and a run parked on the client's tool results at the stop are
written, with their call lines and the ended or parked run's retry point.
`TestClaudeIdleRunSurvivesARestart`, `TestClaudeShelfFileUnreadableFallsBackToReplay`.

The successor can accept before the old gateway saves this file. Before
starting a Claude subscription turn, `awaitPredecessorSessions` waits for
`GET /_magpie/claude-ready` on the private callback socket. The old gateway
answers only after `abortAll` has saved and ended its runs, which follows
every request it holds, of any provider. The wait is bounded by
`predecessorWait` (90s, inside Claude Code's ten minutes for a reply): past
it, or on a failed wait, the turn goes on as it did before the wait, a
replay, and no later turn waits (`errPredecessorSlow`,
`TestClaudeHandoverWaitIsBounded`); `loadShelf` still reads a shelf written
later, at the next turn no session is found for. Only a caller gone
returns an error. Other providers and MCP callbacks continue. A removed socket means the old
process has finished; a 404 permits older versions without this endpoint,
whose handover retains the previous race.
`TestClaudeHandoverWaitsForSavedSession` checks the resumed turn;
`TestClaudeHandoverReadiness` and `TestClaudeHandoverReadinessCompatibility`
check readiness, cancellation and older predecessors. Web/serve signal
exits and desktop shutdown now wait for this gateway shutdown too (see
[GUI shell](gui-shell.md#a-restart-to-update-hands-the-gateway-over)).

### A turn refused for the account's limit

A turn Anthropic refuses for the account's limit before any of its reply
(429, "You've hit your limit · resets 9pm") ends its run, as any turn with
no answer does (`relay`'s abort). Before, the session went with it, and the
turn asked again after the reset, hours later, was told whole to a new
Claude Code (#6292, recih: 354,900 tokens written to the cache). Now
`relayFailing` tells the abort the status and words the client gets
(`bridgeFailed`), and on a 429 `keepForReset`
([`claude_persist.go`](../../internal/gateway/claude_persist.go)) shelves a
copy of the run's session cut before the refused turn, so neither its user
line nor Claude Code's synthetic error line is in it, under the turn's key
(`nextTurn`). The cut is at `backLine`/`backMsg` for an idle run resumed for
the turn, or at `fromLen`, the length of the saved session's file a run was
started from (unshelve, a branch, a replay), while it has answered no turn:
a turn asked again while the account is still limited is shelved again,
cut at the same place. A run started for the turn (nothing before it in its
session), a conversation taken back and not gone on with, or one with the
client's own cache marks keeps nothing.

The entry waits until `until` (`expires`), not `idleLongest`: the reset the
refusal names (`resetsAt`), else the latest reset of the account's windows
that are used up (`KeptClaudeLimits`, from Claude Code's
`rate_limit_event`), else 5 hours (`quotaShelfUnsaid`), plus
`quotaShelfMargin` (1h), never less than `idleLongest` and never more than
`quotaShelfLongest` (`longestQuota`). `until` is written to
`claude-shelf.json`, so the entry survives a restart while the account
waits; an entry whose `until` is further than `quotaShelfLongest` past its
`at` is unknown. The shelf still holds `shelfMost` at most, the longest
waiting let go first, one-off asks' sessions before any other
(`trimShelf`).
`TestClaudeTurnRefusedForTheLimitKeepsItsSessionTillTheReset` (both modes:
two refusals, a restart, then the turn resumes the cut session told the
turn alone), `TestQuotaShelfFor`.

## Verification

```sh
go test -tags nogui ./internal/gateway/ -run 'TestClaudeSyntheticResume|TestClaudeResumePrefix' -count=1
go test -tags nogui ./internal/gateway/ -run '^TestClaudeClientCache' -count=1
go test -tags nogui ./internal/gateway/ -run '^(TestClaudeLeanPrompt|TestClaudeCodeClientPromptIsNotSentTwice)' -count=1
go test -tags nogui ./internal/gateway/ -run '^TestClaudeTUIChosen$' -count=1
go test ./internal/claudetui/ ./internal/tuidrive/ -count=1
go test -tags nogui ./internal/claudecode/ -count=1
go test -tags nogui ./internal/claudecode/ -run TestKeepCurrent -count=1
go test -tags nogui ./internal/gateway/ -run 'TooOld|ClaudeNeedOf|ClaudeNewer|ClaudeModeNewer|ClaudeAutoMode' -count=1
go test -tags nogui ./internal/gateway/ -run '^TestClaudeCodeGivenTheBridgeForASOCKSProxy$' -count=1
go test -tags nogui ./internal/provider/ -run '^TestClaudeSignInBridgesASOCKSProxy$' -count=1
go test -tags nogui ./internal/netproxy/ -run '^TestEnvForBunWith' -count=1
go test -tags nogui ./internal/gateway/ -run '^TestClaudeToolNamesComeBackAsDeclared$' -count=1
go test -tags nogui ./internal/gateway/ -run 'TestClaudeRunsHeldToTheRoom|TestClaudeRoom|TestClaudeOneOffsTakeRoom|TestClaudeMemRuns|TestClaudeRunsMost|TestClaudeNoRoom' -count=1
go test -tags nogui ./internal/cli/ -run '^TestClaudeCodeRuns' -count=1
go test -tags nogui ./internal/gateway/ -run '^TestClaudeRunsNamesEachProcess$' -count=1
go test -tags nogui ./internal/settings/ -run '^TestClaudeRunsMostIsMachineLocal$' -count=1
go test -tags nogui ./internal/gateway/ -run 'ClaudeSubscriptionRunsTheDownloaded|ClaudeSubscriptionWithoutClaudeCode|ClaudeRewritten|LostMedia|ImagesTakenOut|RunLetGoWhenTheClientRewrote|ClaudeSessionTempFiles|ClaudeLetGo|ClaudeSessionFiles|ClaudeOldSessions|ClaudeSubscriptionReplySaysTheAllowance|ClaudeAllowanceHeaders|ClaudeForksAnsweringTheLeadsCalls|ClaudeTurnGivenUpOn|ClaudeReplacementAfterCancel|ClaudeWaitForCancelledTurn|ClaudeCancelledColdReplay|ClaudeToolResultsGivenUpOn|ClaudePromptMarksEarlierTurns|ClaudeHistoryCachedAcrossNewRuns|ClaudeUnloadableSession|ClaudeEndedRunSaysWhy|ClaudeIdle|ClaudeSideQuestion|ClaudeInteractiveSideQuestion|ClaudeCutSession|ClaudeForkBranches|ClaudeToolChoiceNone|ClaudeAside|ClaudeNoRunSaysWhy|ClaudeToolResultsNoRunSaysWhy|ClaudePromptToldUserText|ClaudePromptKeepsInstructions|ClaudeToolResultsGoOnWithTheUsersWords|ClaudeToolResultsKeepInstructions|ToolResultKeepsUserTextSentMidTurn|ClaudeTextToolCalls|ClaudeTextCallsHoldsOnlyTheLine|ClaudePromptSaysPastCallsAreARecord' -count=1
go test -tags nogui ./internal/gateway/ -run 'TestClaudeTaskNotification|TestWithTaskNotices|TestClaudeTurnToldTheTaskNotification' -count=1
go test -tags nogui ./internal/gateway/ -run 'TestClaudeAnswerAfterTheRunEnded|TestClaudeEndedRuns|TestClaudeTurnSentAgain|TestClaudeBranchFor' -count=1
go test -tags nogui ./internal/gateway/ -run 'TestClaudeIdleRunSurvivesARestart|TestClaudeShelf|TestClaudeCallsMadeBeforeARestart' -count=1
```

`claude_rewritten_test.go` has a case for each relaxation and one for each
rule that keeps another conversation out; `claude_lost_media_test.go` does
the same for images taken out, from Hana's request bodies. `claude_resume_test.go`'s harness
stands in for Claude Code with a script that keeps sessions as it does.

## Which entry a request used

Each request the bridge answers notes how its run started: `startRun` calls
`noteEntry(ctx, tui, code)` beside `noteClaudeRun`, which is the process's
last mode and so says nothing of one request. The note rides the request's
context (`withEntry`, `claude_entry.go`) and `serve` copies it onto the try
(`Try.Entry` "tui" or "print", `Try.EntryWhy` the `claudePrint` code that
chose -p: off, os, missing, no-shim, image, third-party, unpasted,
auto-mode, cache-marks). The
Routing page's request row shows a TUI or -p chip with the reason in its
title (`entryNote` in the routing plugin's client.js), so the plan cost of
a request can be told from how it ran (Anotiaww on X,
`TestEntryNoted`, `routing-entry.test.cjs`).

## Claude Code on a remote magpie

A local Claude Code that uses a remote magpie holding the account sends its
whole history each turn to the remote gateway, as any API client does. The
remote bridge keeps the run's session and resumes it (`--resume`), typing
only the turn that is new (`from.since`), so Anthropic is not sent the
history twice. A new run (first request, a restart, a branch, a session that
isn't found) replays the conversation once as one message, with a cache
miss. The remote Claude Code adds its own system prompt (about 1K tokens,
cached) beside the caller's, which the Short Claude system prompt setting
(`claudeLeanPrompt`) removes (Tossipe on X).
