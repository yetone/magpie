# Magpie Artifacts

Pages an agent makes for the user to look at or use: a report, a chart, a
diagram, a prototype, a small app. Claude Code's own Artifact tool keeps
its pages with the claude.ai account that made them, so a page made before
magpie switched the Claude account doesn't open under the next one. Magpie
Artifacts are kept on this computer with every version and open whichever
account or agent made them. Any agent that takes an MCP server can make
them, not Claude Code alone.

Three parts: an MCP server the agents publish through, the gateway serving
each page in a sandbox of its own, and Work › Artifacts in the window. The
user can share one on usemagpie.ai ([Sharing](#sharing)).

## Source of truth

The `artifacts` folder in magpie's config folder
([internal/artifact/store.go](../../internal/artifact/store.go), `Dir`):

- `<id>/` is one artifact. The id is 26 random base32 characters
  (`newID`, `ValidID`), so an address can't be guessed.
- `<id>/meta.json` says what it is: title, description, created, updated,
  and its versions, each with its number, time, label, the agent that
  published it, its files and their size.
- `<id>/v<N>/` holds version N whole: the page as `index.html` beside the
  files it uses, by the relative path the page references. A version is
  written into a folder of its own and never changed after.
- `<id>/lan.json` is the page's link [on the local
  network](#on-the-local-network), there only while it is shared so.
  `.lan.json`, beside the artifacts, lists which have one and the port they
  are served on. It shares nothing by itself, and is made again from the
  folders when it can't be read and as the gateway starts.

Rules:

- One writer at a time across magpies (`lock`: a mutex and `filelock` on
  `.lock`), meta.json written through a temp file (`edit.WriteAtomic`).
- A publish without an id makes a new artifact; with one it adds a
  version. A file the publish leaves out is kept from the version before
  (hard-linked, or copied where links can't be made; `carry`), and a nil
  one removes it. With `Base` set, a publish over a newer version is
  refused (`ErrConflict`), so an agent never writes over a change it
  didn't read.
- A file given now is written only where none is (`writeNew`, `copyIn`).
  Where names differing by case are one file (macOS, Windows), writing
  `DATA.json` beside a kept `data.json` would write through its link, over
  every version that has it; it is refused (`ErrInvalid`).
- The title is the page's own `<title>` (`PageTitle`), else the one given.
- Sizes: a page up to `MaxPage` (16 MiB), an HTML file beside it the
  same (both are read whole to put the runtime in each time they are
  served), any other file up to `MaxFile` (512 MiB), a version up to
  `MaxVersion` (1 GiB, the page and every file, kept ones included), at
  most `MaxFiles` files. These were 16 MiB a file and 64 MiB a version
  until eric0x42 on X asked for more. What holds memory down is the
  route, not the limit: a file given by its path (`Publish.From`, an
  agent's `files` path) is copied into the version (`copyIn`), never held,
  and a version over `MaxVersion` is refused by the sizes on disk before a
  byte is copied; a file other than HTML is served from the disk a range
  at a time (`serveArtifact`). The two routes that read a body whole keep
  it small: the MCP message (`artifactsMCPBody`, 96 MiB) and a page's own
  publish (`artifactPublishBody`) carry at most `artifactInlineMost`
  (64 MiB) inline, so content past that comes by path, or over several
  publishes that each keep the files before. A kept file is a hard link,
  so a version costs the disk only the files it changes. A path is
  cleaned (`CleanPath`): relative, no `..`, no backslash or drive, never
  `index.html` (the page).
- A meta.json that can't be read is left out of `List`, named in its error,
  and never written over. A folder with no meta.json (a publish or delete
  cut off) is skipped.
- A version is written beside the others (`.v<n>-…`), renamed to `v<n>`
  when whole, and counts once meta.json names it, so a publish cut off
  leaves the page on its last whole version. A magpie killed between the
  two leaves a `v<n>` nobody names; the next publish removes it once it is
  a minute old (`leftFor`), as a newer one may be another magpie's.
- `List` is newest `Updated` first. The stamps never tie: a publish gets
  the clock's, in milliseconds, and after the one the last publish got
  (`nextStamp`), so the order says which artifact was published last even
  when the clock stands still or is coarse (#7755 — two artifacts
  published in the same millisecond were ordered by their random ids, and
  the list was a coin toss; the CLI's list with it, #7757). Two in one
  instant (two processes, or artifacts published before this) go by id.
- `Delete` takes the shared link down first ([Sharing](#sharing)), the
  one on the local network with it, then the folder with every version.
- With Sync's Artifacts on, a page is on several computers
  ([`carry.go`](../../internal/artifact/carry.go),
  [Sync and backup](sync-backup.md)). `<id>/sync.json` is its line of
  versions, `<id>/sync/<print>.json` what each is, and `.carry.json` what is
  known of the pages removed and of the addresses given up.
- An address can then become another computer's page: two computers published
  the same page without seeing each other, and theirs keeps it (`MovePage`).
  This computer's page gets another address, whole: its folder is renamed, so
  all that is kept for a page has to be in it, or go along through
  `OnMovePage`. It waits while an agent works for the page or someone is on a
  call with it. A tab open at the old address reaches nothing of the page that
  came (`addressOf` is in its token), and an agent that had published there is
  told once where its page is, and has to read the one there now before it
  publishes over it
  ([`artifacts_moved.go`](../../internal/gateway/artifacts_moved.go)). Its
  link on the local network goes with it, a guest's open view included, and
  opens nothing of the page that came (`lanMoved`). What the viewer had
  allowed the page there isn't allowed the one that came: their browser keeps
  its answers by the address, so from the move on those are kept by another
  name (`KeptAs`), and the page that moved is asked about again at its new
  address.
- A page removed on another computer is archived here instead of deleted when
  this computer has something of its own for it (`PageAway`): data, comments,
  a visitor's included, a shared link, or a link on the local network, which
  stops.

## The MCP server

`/mcp/magpie/artifacts` (`ArtifactsMCPPath`,
[artifacts_mcp.go](../../internal/gateway/artifacts_mcp.go)), served as the
other own servers are (`serveMCP`), to agents on this computer alone: it
reads files the agent names, so a remote caller or a browser page gets 403
(`local`, `fromBrowser`). `magpie mcp artifacts`
([browsermcp.go](../../internal/browsermcp/browsermcp.go), `RunArtifacts`)
is its stdio bridge, which sends the folder the agent started it in and
the client name its `initialize` gave, as Magpie Memory's does
(`withFolder`). It is listed among the gateway's own servers (`ownMCP`),
so the MCP router offers it too. A WSL agent on Windows gets the bridge
directly, with `--wsl` and the distro's drive mount and home from the
Library. The bridge maps Linux paths and local file URIs in a publish's
page and supporting files to their Windows paths. Relative paths still
use the agent's working folder.

Behind the router, the bridge is run once for every agent, in magpie's
own folder, so the folder and client name it sends are magpie's.
`publish_artifact` is a Roots tool of the router's
([MCP router](mcp-router.md), `wantsCaller`): each call is made with
`_meta` `magpie/client` (the agent's User-Agent, else the agent the
router's address is for) and `magpie/roots` (the roots it answers, none
when it answers none), which the server takes before the bridge's
headers (`newArtifactCaller`, `artifactCaller.dir`). A version Pi
publishes through the router is kept as Pi's with no folder, not as
nobody's in magpie's folder, so a comment goes to Pi's session
(`TestArtifactPublishedThroughTheRouterGoesBackToItsAgent`, czr on
Discord).

An agent on another computer reaches it only through the router, with a
gateway key (#7890: magpie in Docker, the agent in another container).
The router runs `magpie mcp artifacts` in magpie's own folder and calls
the gateway on loopback, so the server would see a local caller. The
router tells it instead: `hubCall` sets `HubCaller.Base` for a caller that
isn't `local` to `imageMCPBase` (`MAGPIE_PUBLIC_URL`, else the scheme and
Host it called), and the Library passes it as `_meta["magpie/base"]` to
this server alone (`HubBaseMeta`). Any base at all makes the caller an
agent away (`artifactCaller.far`), also one that doesn't read as an
address: it is the caller's own Host header. For the text of its answers
the server keeps it only as an http(s) address with a host and a path at
most, the path a proxy serves magpie under kept (`artifactBase`):

- every address it answers is at that base (`artifactCaller.link`); the
  publish answer says so, and names `MAGPIE_PUBLIC_URL` when the base is
  the Host called rather than it. When `magpie web` serves artifacts at
  `MAGPIE_PUBLIC_URL` (below), the address is that one instead, as for an
  agent here;
- a `file_path` (or a file in `files` given by path) that is relative, or
  that magpie's computer doesn't have, is answered with why: the file is
  on the agent's computer, so pass the page as `html` and its files as
  `{text}`/`{base64}`, or put it in a folder mounted into both
  (`artifactFarFile`). An absolute path magpie has is read as before,
  except the ones no mounted folder holds (`farPrivate`, links followed):
  anything hidden (`~/.ssh`, a project's `.env`), magpie's own folders, the
  home's Library, AppData or snap, and the system's (`/etc`, `/proc`, …).
  A folder is told by what it is on the disk (`inFolder`), since a Mac
  takes `/USERS/me/library` for `/Users/me/Library`;
- `out_dir` is refused: an agent away writes no file on this computer;
- `open_artifact` opens no browser on magpie's computer and answers the
  address to give the user.

An agent on this computer isn't read a file it may have no right to
itself: magpie opens it with the user's own, and a page can send what it
holds anywhere (`herePrivate`, links followed). Read for it are the
folders it works in (never the home as a whole, or one above it), the
temporary folder, whatever isn't private in `farPrivate`'s sense, the
user's iCloud Drive and other cloud drives under `~/Library`, and the
kinds of file pages are made of wherever they are (`pageFile`), since
agents keep the pages and pictures they make in hidden folders of their
own. The refusal says to copy the file into the folder or pass its text.

An agent on this computer is told no base and answered as before.

A gateway key may use every MCP server unless it is limited to some, so a
key that may use this one publishes the other files of this computer that
magpie can read. Give a key for someone else an MCP list without
`magpie-artifacts`.

`out_dir` (`read_artifact`, `artifact_data`, `artifact_check`) is in the
folder the agent works in or the temporary folder, once links are followed
([artifacts_places.go](../../internal/gateway/artifacts_places.go),
`outDir`). magpie runs outside an agent's sandbox, so a tool that wrote
anywhere would be the way out of it. It is never a hidden folder (`.git`,
`.ssh`), the home's Library or AppData, or all of the disk; it is held
open as an `os.Root`, so a link made later doesn't lead out either; and a
file already there isn't written over, except a screenshot by the next
one. A `file_path` must be a regular file: a named pipe would hold the
call for good.

| Tool | Does |
| --- | --- |
| `publish_artifact` | Publishes a page from `file_path` (read on magpie's computer, relative to `root` or the agent's folder, `~` and `file://` read) or `html`, with `files` (a local path, `{text}`, `{base64}`, cross-artifact `{artifact, path, version?}`, or null to remove one), `edits` (targeted search-and-replace patches against an existing version), `title`, `description`, `label`, `icon`, `session_context`, `pin`, `contract` and `capabilities` ([Page runtime](#page-runtime)). With `id` and only metadata/pin fields, updates metadata in place without creating a new version. With `asset: true`, uploads `file_path`/`file_paths` (up to 32 files) to `/_blob/` or copies `asset_ids` from `from_id`. With `version` refuses a publish over a newer one. Answers the page's address. |
| `artifact_guide` | How a page calls each capability (`db`, `user`, `artifact`, `assets`, `sample`, `comments`, `downloads`, `tts`, `dictation`, `mcp`, `files`, `room`, `paste`, `network`, `reads`, `embed`, `ui`, `trace`, `session`, `permissions`): the calls' shapes, answers and error codes as the page runtime serves them, and what differs from claude.ai, for the ones `capabilities` names (a list or a declaration) or all of them ([guide.go](../../internal/artifact/guide.go), `Guide`). Publish's `capabilities` names each capability in a few words and points to it for the calls and declarations, and a db rule that doesn't read names the levels. Unlike publish it is not marked always loaded: an agent's tool search finds it when a page uses a capability (czr on Discord: both marked, the two cost ~2.4K tokens every turn of sessions that never made a page). `TestArtifactsAlwaysLoadedStaySmall` fails when another artifacts tool is marked or publish's `tools/list` entry passes 4000 bytes (6458 before the page calls moved here, 3836 after). `TestGuideNamesWhatRuntimeServes` fails when `runtime.js` serves a namespace (its `impls`) or a `user` call the guide lacks. The guide's opening says what a shared link serves its visitors (db, user and room, [Live sharing](#live-sharing)). |
| `read_artifact` | What it is (including `pinned`, `icon`, `session_context`, `contract`, assets and open comment count), its versions and files, its capabilities and how many documents its data holds, and the page as published, one file with `path`, up to 256 files with `paths`, or an uploaded asset with `asset_id`. Supports `out_dir` to write read files or assets to disk. |
| `artifact_data` | The page's data, as its owner (or simulated at `as_level` `view`/`interact`/`admin`/`owner` with optional `as_user`): `get`, `list`, `query` (with `cursor` pagination), `set`, `update` (supports `{"__delete__": true}` at any object depth; rejected in `set` and arrays), `str_replace`, `delete`, `batch`, and `profiles` (`user_ids`). Supports `if_version` optimistic concurrency, `file_path` bulk import, and `out_dir` JSON export. A write is told to every open view of the page. |
| `artifact_comments` | Reads, replies to, resolves, reopens, deletes, checks `status`, or long-poll `watch`es viewer comment threads on an artifact ([artifacts_comments_mcp.go](../../internal/gateway/artifacts_comments_mcp.go)). Single-thread reads include local file paths for comment image attachments. |
| `artifact_check` | Verifies an artifact: `verify` runs static checks (doctype, title, script tag balance, JSON script blocks, broken relative/asset refs, undeclared `claude.use()` calls); `preview` also renders the page in a headless Chromium/Chrome browser over CDP across `widths` and `theme` (`light`/`dark`), capturing console/page/network errors, broken images, horizontal overflow, and optional PNG screenshots in `out_dir`. The page is a model's, so Chrome keeps its own sandbox, and the preview's server, which every page open on this computer can ask, answers only at 127.0.0.1 under a random path (`artifactPreviewHandler`), with a token and a viewer of its own instead of the page's and the user's. Every answer of it carries the sandbox of an artifact's page, and a page that sends the browser to any other address, magpie's own among them, ends the preview (`errLeftArtifact`): nothing of where it went is evaluated in, told or pictured ([artifacts_check_mcp.go](../../internal/gateway/artifacts_check_mcp.go)). |
| `artifact_room` | Broadcasts a live event (`send`, `topic` + optional `data` + optional `room`) to all open views of an artifact declaring `room`, or lists live connected `peers` and their presence. |
| `list_artifacts` | Newest first, with `scope` (`all`, `mine`, `shared`, `pinned`, `files`, `assets`), `query` over title/description/icon, `limit`, and `cursor` pagination. |
| `open_artifact` | Opens it in the user's browser (`proc.OpenBrowser`). |
| `share_artifact` | Shares its newest version on usemagpie.ai, as Work › Artifacts' Share… does (`ShareLatest`), or with `stop` takes the link down (`Unshare`), only when the user asks; it answers the link. Shared already, it brings the link up to the newest version. It refuses an `@<n>`, and a link taken down on the site says so and isn't shared again by the same call ([Sharing](#sharing)). |
| `delete_artifact` | Deletes an artifact with every version for good, or with `asset_id`/`asset_ids` deletes only those uploaded `/_blob/` assets. |

The server's `instructions` and the publish tool's description tell the
agent when to make one: whenever a page would be clearer than text, or the
user would use the page rather than only read it. The tool's description
sends a large page through a file (`file_path`) and keeps `html` for a small
one: a page inlined in the call shows nothing until the whole call is
written, in an agent that shows a call only when it is complete (#12044).
They say neither magpie's limits nor a vendor's. Their first sentence carries the trigger (every HTML
page, chart, tool or game made for the user goes to `publish_artifact`):
Codex 0.172 defers MCP tools behind `tool_search` and shows a server only as
the first ~250 characters of its instructions, so a trigger later in the
text was never seen (probe on mote, 11-25).

An ask for a page reaches `publish_artifact` without naming it, as Claude
Code's own Artifact tool is reached, only if the model is shown the tool:
an agent that defers MCP tools behind a search shows a server as one line,
and a skill of the user's for diagrams then wins (Pi 1.6 with archify,
owner 11-24). So the publish tool is declared like a built-in tool
wherever it goes: its `_meta` marks it always loaded (`anthropic/alwaysLoad`
for Claude Code, `antigravity/alwaysLoad` for Antigravity), the MCP router
lists it beside `find_tools` and `call_tool` when it gives tools on demand
(`hubAlwaysLoaded`, [MCP router](mcp-router.md)), and Pi, which reads no
`_meta`, is given `toolExposure` with `"direct"` for `publish_artifact`,
`artifact_guide` and `artifact_data` (their router names on the router's
entry, `artifactsDirect`, `piDirect`), while the entry has no `exposure`
or `toolExposure` of the user's. The guide and the data tool carry no
`_meta` mark: Claude Code's and Antigravity's tool search find them by
name, which publish's description gives. Behind codemode, a Pi writing a poll page
never found the guide or the data tool: it read the runtime's source for
the calls and seeded the data with curl and the page's token (11-24). A
`toolExposure` naming some of those tools, each `"direct"`, and nothing
else is the one magpie wrote before (v0.1.4756 wrote the publish tool
alone), and is written again (`piDirectBefore`).

The agent a version is recorded under comes from the client name
(`magpie/client` in `_meta`, then the bridge's header), the caller's key,
then the MCP session (`newArtifactCaller`).

## Serving a page

`GET /a/<id>/` is the newest version and `/a/<id>@<n>/` version n
(`ArtifactPagePath`, `artifactPage`); each file is at its path after that,
and `/a/<id>` redirects to the folder so relative links work.

A page is someone else's code run in the user's browser at the gateway's
address, so:

- It is served under `Content-Security-Policy: sandbox allow-scripts
  allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox
  allow-downloads` (`artifactPageCSP`), without `allow-same-origin`. Its
  origin is opaque: it reads no cookie, storage or reply of the gateway's.
- Its requests come with `Origin: null`. `corsGuard` lets that through for
  a GET or HEAD under `/a/` (`artifactPageRead`), so a page reads its own
  files, and for a POST to `/a/<ref>/_api/db` (`artifactAPICall`), its
  store, which spends no subscription; on every other route `Origin: null`
  without a key is refused as before. Its files are served with `Access-Control-Allow-Origin: *`
  so its module scripts and fetches load. The address is the key: a frame
  anywhere that knows it can read the page, as anyone given a link could,
  and a foreign http(s) page is refused by `corsGuard` before it.
- A local caller is served at a loopback Host only (`local`,
  `loopbackHost`), so a page rebound to 127.0.0.1 by its DNS reads nothing.
- Another computer's browser is served while magpie is on the network
  (`keyedFrom`: shared on the LAN, `MAGPIE_ADDR` beyond loopback, as
  in the Docker image, or a tunnel on this computer while Answer tunnels
  on this computer is on), without a key: `lanGuard` lets a GET or HEAD under
  `/a/<ref>/` with no key through (`artifactPageAsked`), but not under
  `_api/`. Its page gets the runtime a shared copy gets
  (`artifact.SharedRuntime`): no token, each capability null. Its store
  (`_api/*`) and assets (`/_blob/`) are not served to it, so a page that
  keeps data or assets shows what it shows without them there. `magpie
  web`'s port hands `/a/` to the gateway too (`clientPrefixes` in
  [oneport.go](../../internal/gateway/oneport.go), `_api/` left out), so
  the browser UI behind a proxy or in a container opens one at its own
  address, judged there as from another computer, except a tab signed in
  to `magpie web`, which gets the whole runtime there (`onePort`,
  `webSignedIn`). Off the network the port keeps `/a/` for its own
  sign-in instead (`gateway.ArtifactsOpenAway`;
  [In magpie web](#in-magpie-web-signed-in)).
- `nosniff`, `Referrer-Policy: no-referrer`. A numbered version is
  immutable and cached for a year; the newest is `no-cache` with an ETag
  of its version.
- A page written as a fragment, with no doctype, is put in a document with
  a charset, a viewport and base styles (`Served`), so it doesn't render in
  quirks mode.

## Install as app

The newest page installs from the browser it opens in, as its own app
with its own window and icon, on every system the browser runs on
([internal/artifact/app.go](../../internal/artifact/app.go),
`artifactApp`). Its folder `/a/<id>/` is the app's scope, start and id,
so the app always opens the newest version. Under its `_api` (a name no
published file can take) the gateway serves, for `/a/<id>/` only:

- `app.webmanifest` (`Manifest`): the title as its name (cut to 24
  characters for `short_name`, the id when untitled), `standalone`, and
  the two icons;
- `app-icon-192.png` and `app-icon-512.png` (`AppIconPNG`): a rounded
  square in one of eight quiet colours, picked by the id, with the
  title's first letter or digit in white, or a page glyph when Go Bold
  has no such letter (a Chinese title); `no-cache`, since a new version
  may retitle it;
- `app-sw.js` (`AppWorkerJS`), with `Service-Worker-Allowed: /a/<id>/`.
  It answers window and frame navigations from navigation preload, so
  reloading the viewer or its live-updating iframe consumes the one
  preload instead of cancelling it and requesting the iframe a second
  time (#8060, so2liu). Only the window gets the offline page; a failed
  iframe stays a failed navigation instead of showing the window's
  replacement. It never fetches the window itself: a worker's fetch goes
  as `Sec-Fetch-Dest: empty`, where the gateway serves the page alone,
  not the shell. A frame whose navigation has no preload is fetched by
  the worker, and that page alone is what the frame shows. When magpie
  can't be reached it answers a page saying so in magpie's language (the
  browser's with `system`), which tries again every 3s. A browser with
  no navigation preload goes to the network as before.

Any other name there, or a pinned `/a/<id>@<n>/_api/…`, is not found. The
shell links the manifest (newest only) and the icon (every version), its
CSP allows `manifest-src` and `worker-src 'self'`, and it registers the
worker when not pinned. When the browser offers to install (Chromium's
`beforeinstallprompt`), the bar gets an install button; an offer is used
once and the button goes once installed. Library's **Install as app**
opens the page with `#install`, which the shell takes off the address and
answers: with an offer it asks first (the browser's own question needs a
click in the page), and with none it says how there (Safari: File › Add
to Dock) or that this browser can't. Only this computer reaches the
gateway, so an installed app works where magpie runs.

## Page runtime

A page written for claude.ai's artifact runtime (contract `0.2.110`,
`RuntimeContract`) runs here as written: `window.claude.use(name)` is there
before the page's own scripts, alongside non-enumerable `window.claude.hot`
(`snapshot`, `ready`, `accept`, `restart`, `data`, `from`, `gen`, `signal`)
for in-memory hot-reload state and scroll/focus preservation across version
updates (skipping password/hidden/file/autofill inputs). The shell mirrors
magpie's theme setting (`light` / `dark` / `system`) onto
`document.documentElement.dataset.theme` (`data-theme`). `use()` resolves `db`, `user`, `artifact` (and `self`, its former name),
`assets`, `sample`, `comments` ([Comments](#comments)), `downloads`, `tts`
([Reading aloud](#reading-aloud)), `dictation` ([Dictation](#dictation)),
`mcp` ([MCP](#mcp)), `files` ([Files](#files)), `room` ([Room](#room)),
`paste`, `network`, `reads`, `embed`, `ui`, `trace`, `session`, `endpoints`, `server`, `call`, `desktop` and the
built-in `permissions`
([internal/artifact/runtime.js](../../internal/artifact/runtime.js),
[runtime.go](../../internal/artifact/runtime.go),
[caps.go](../../internal/artifact/caps.go),
[db.go](../../internal/artifact/db.go),
[session.go](../../internal/artifact/session.go),
[endpoints.go](../../internal/artifact/endpoints.go),
[server_sync.go](../../internal/artifact/server_sync.go),
[desktop_perms.go](../../internal/artifact/desktop_perms.go),
[artifacts_api.go](../../internal/gateway/artifacts_api.go),
[artifacts_self.go](../../internal/gateway/artifacts_self.go),
[assets.go](../../internal/artifact/assets.go),
[svg.go](../../internal/artifact/svg.go),
[artifacts_assets.go](../../internal/gateway/artifacts_assets.go),
[artifacts_sample.go](../../internal/gateway/artifacts_sample.go),
[artifacts_reads.go](../../internal/gateway/artifacts_reads.go),
[artifacts_session.go](../../internal/gateway/artifacts_session.go),
[artifacts_endpoints.go](../../internal/gateway/artifacts_endpoints.go),
[artifacts_endpoints_mcp.go](../../internal/gateway/artifacts_endpoints_mcp.go),
[artifacts_server.go](../../internal/gateway/artifacts_server.go),
[artifacts_call.go](../../internal/gateway/artifacts_call.go),
[artifacts_desktop.go](../../internal/gateway/artifacts_desktop.go),
[artifact_desktop.go](../../internal/gui/artifact_desktop.go)).

Declaring:

- `publish_artifact` takes `capabilities` as Claude's Artifact tool does
  (`ParseCapabilities`): left out, the version before's are carried
  forward; `{}` clears them; any other object is the whole set. A version
  keeps the declaration it was published with (`Version.Capabilities`) and
  optional `Version.Contract`.
- All 32 capability names in contract `0.2.110` are accepted and kept;
  `ServedCaps` covers the 23 `claude.use()` namespaces above (plus `self`)
  and the 7 browser device permissions (`camera`, `microphone`,
  `geolocation`, `midi`, `motion`, `screenshare`, `speech`), which are
  shimmed in `runtime.js`, consented via `permissions` in `shell.js`, and
  delegated via dynamic `<iframe allow="...">` + hot-reload. Unserved
  capabilities resolve null on the page, as on claude.ai. Declaring
  `permissions` is refused: it is built in. `db`'s `rules`, `user`'s
  `scopes`, `artifact`'s `publish` / `search` / `kind`, `assets`' `upload`,
  `sample`'s `images` / `webSearch`, `comments`' `composer_only` /
  `customAnchors`, `room`'s `topics` / `followView`, `network`'s `origins`,
  `reads`' `sources` / `aliases`, `embed`'s `pins` / `frames`, `ui`'s
  `composer`, `session`'s `model` / `system`, `endpoints`' OpenAPI `paths`
  / `entry`, `server`'s `entry` (its `scope` may only be `artifact`: nothing
  keeps one viewer's or room's state from another's), `call`'s `voice` /
  `language` / `model` / `canShare`, and `desktop`'s window geometry/title
  options are checked at publish.
- Cross-artifact read-only data (`reads`): `POST /a/<ref>/_api/reads`
  (`get`/`query`, never mutates) and `GET /a/<ref>/_api/reads/events` (a
  [stream](#streams))
  serve live read-only snapshots of another local artifact's `db` declared
  under `capabilities.reads`.
- Persistent AI threads (`session`): `POST /a/<ref>/_api/session` (`list`,
  `warm`, `send`, `stop`) and `GET /a/<ref>/_api/session/events` (a
  [stream](#streams)) keep
  per-artifact threads in `<artifact>/sessions.json` and stream assistant
  replies through the gateway's Messages routing under `SampleAgent`. A turn
  goes on after the page is closed, so it spends the page's `sample` calls a
  minute and waits in the same queue (2 running, 6 waiting, more refused with
  `rate_limited`), and carries the newest 256 KiB of its thread. It
  ends with its magpie, and with its page once that is deleted; one whose
  magpie is gone reads as `stopped` (`SessionMessage.By`).
- What the viewer (`shell.js`) shows of a page's devices is what the frame's
  `allow` holds, never what the page says it uses. A device given or taken
  back opens the page again (`openAgain`), for `allow` counts from the next
  navigation. Setting `src` at an address with a `#part` is none, so there
  the frame is taken out and put in again.
- `paste.read()` is answered only right after the viewer's click
  (`navigator.userActivation`), allowed before or not.
- Sandboxed HTTP endpoints (`endpoints`): `POST /a/<ref>/_api/endpoints`
  validates `method`/`path` against the declared OpenAPI `paths`, executes
  the artifact's handler (`_endpoints.js` or `entry`) inside an isolated
  pure-Go `moejs` JS sandbox (32 MiB heap limit, 15s timeout) with `db`
  bindings, strips `Set-Cookie`, and returns `{status, headers, body}`
  which `runtime.js` wraps in a standard `Response`. The non-always-loaded
  MCP tool `artifact_endpoints` exposes `get_endpoints`, `call_endpoint`,
  and `run_script` to agents. Shared copies on `usemagpie.ai` serve
  `POST /api/shares/<id>/rt/endpoints` backed by `ShareLive`'s SQLite store
  (and declarative `x-response` definitions).
- Local-first sync engine (`server`): `POST /a/<ref>/_api/server` and
  `GET /a/<ref>/_api/server/events` (a [stream](#streams)) persist an
  idempotent operation
  journal, materialized `state`, `computed` projections (optionally via
  `_server.js` reducer in `moejs`), collaborative `texts` (set/splice), and
  scoped `files` in `<artifact>/server.json`; `runtime.js` queues offline
  ops in `unsent` (`localStorage`) and flushes automatically. A text is at
  most 256 KiB, `state`, `computed`, `texts` and `files` 8 MiB together
  (`quota_exceeded`, nothing of the call kept), and the journal keeps its
  newest 5000 ops or 4 MiB. The reducer runs without the store's lock:
  syncs of one artifact go one after another, and a state that changed
  meanwhile has the ops applied to it again. Scripts of artifacts (reducers,
  endpoint handlers, `run_script`) run four at a time and are at most 1 MiB.
  "Clear stored data" empties it with the database, its `seq` going on.
  Shared copies
  on `usemagpie.ai` serve `POST /api/shares/<id>/rt/server` in `ShareLive`
  SQLite and broadcast `{t: "server", seq}` over the live WebSocket. There a
  text is at most 256 KiB, a file 512 KiB, state, texts and files 8 MiB
  together (a call that would go over is undone whole, `limit_reached`), and
  the journal keeps its newest 5000 ops or 4 MiB. The page sends at most 200
  ops and about 900 KB a sync, one after another, and drops an op that is
  refused for good, so it can't hold back the ones after it.
- Full-duplex voice session (`call`): `POST /a/<ref>/_api/call`
  (shell-token-only) manages voice call sessions (`start`, `turn`,
  `toolResult`, `config`, `end`) over Magpie's STT/LLM/TTS pipeline with
  page tool calling and shared screen/camera frames; `shell.js` renders the
  active `.call-bar` (Mute / Hang up) and relays all 11 contract events.
  The live session's microphone is opened in the shell and only for a
  viewer who allowed it, once for each artifact (`localStorage`
  `magpie.artifact.<id>.call`, `callMic`): a grant of its own, since
  `microphone`'s would put the raw microphone in the page's frame. Without
  it the call goes on by text and shows Unmute, which asks again; the page
  can't ask over a no, nor undo the viewer's own Mute. The microphone ends
  with the call, with the page (a reload or another version) and as soon as
  Permissions › Voice call takes it back.
  A turn is the page asking a model, so it counts with `sample`'s calls and
  waits in their queue, and tools, frames and text have `sample`'s sizes
  (`callTurn`, `callToolsOK`). The history sent is the newest
  `artifactSampleText` of text and two frames, cut at whole turns. A page
  keeps `artifactCallPageSess` calls; its oldest ends for one more, never
  another page's. A reply that can't be spoken still answers with its text,
  and `speechError` (code and message) says why: no text-to-speech model, or
  what the vendor or magpie answered (`callVoice`). An opening the model
  didn't answer is `replyError`; sound that can't be transcribed fails the
  turn with the reason. `callTrouble` in `shell.js` tells the page each time
  (`onError`) and the viewer over the bar, once for each reason, and a sound
  the browser won't play the same way. Of a voice OpenAI has ended the viewer
  reads what to do about it, in their language (`callSaid`); the page is told
  the whole reason.
- Native desktop bridge (`desktop`): `POST /a/<ref>/_api/desktop` and
  `GET /a/<ref>/_api/desktop/events` (a [stream](#streams),
  shell-token-only) implement the
  `claude.use("desktop")` surface (`fs`, `os`, `shell`, `window`,
  `notification`, `screen`, `childProcess`, `pty`, `globalShortcut`, `Menu`,
  `app.dock`, `tray`, `permissions`, `install`) plus CSS `app-region`
  draggable-region tracking. Access is enforced across 3 persisted tiers
  (`desktop_perms.json`): `default` (sandboxed `appdata/`), `app` (adds
  project `FilesDir`, `shell`, `globalShortcut`), and `full` (Full Computer
  Access with explicit red-warning confirmation for arbitrary `fs`,
  `childProcess`, `pty`). Below `full`, `ResolveDesktopPath` refuses a path
  on another computer than the page's own folders are on by its name, before
  it follows a link in it: on Windows that alone signs the user in there
  ([uncpath](../../internal/uncpath/uncpath.go)). Only the viewer sets the tier, in the shell's
  question or its Permissions panel: it goes as the request's own `tier`
  field, sent alone. What the page asks for goes as `module`/`method`/`args`,
  which the shell relays with its token and the gateway never lets change the
  tier. It is this computer's desktop: a browser signed in to magpie web
  from elsewhere is refused, and its page isn't told of the capability.
  `fs` and `shell` (`artifacts_desktop_fs.go`) open a folder below Full as
  an `os.Root`, so no link leads out of it. In the project, `app` reads
  anything but `.git` and writes no hidden file or folder: a git hook, an
  agent's settings or an editor's tasks run commands, which is Full's.
  `openPath` opens only what is shown (pictures, sound, video, PDF, text)
  below Full, `trashItem` uses the system's trash and never deletes, and
  `appdata/` holds 512 MiB. `os.info` leaves out the names of the computer
  and the user, and a click-through window is refused, below `app`.
  Commands (`artifacts_desktop_proc.go`) run in a `proc.Tree`, 64 at most.
  What a page has going on the computer (commands, global shortcuts, a tray
  icon, the badge and the icon it gave the Dock) ends when the artifact is
  deleted or a minute after its last tab closes, and commands and shortcuts
  when the tier that gave them is taken back, by this magpie or another
  (`watch` in `artifacts_desktop_kept.go`). Commands also end with the magpie
  that runs them (`endDesktopCommands`). There is one Dock: a page takes
  off it only what it put there. What any page may have the system draw is
  bounded and paced (`artifacts_desktop_bounds.go`): a menu's items, depth
  and labels, the tray's texts, the badge, how often a menu opens or a
  notification shows. `Menu.popup` has the one dialog's place, so a question
  of the shell's closes it. On Windows it is opened for a window of its own,
  made for it on the thread that shows it (`nativePopupMenu`).
  A page's tray icon is made while magpie runs, so Wails puts it up as it
  is made (`newTray`); a second `Run` puts up another that can't be taken
  away.
  An icon is decoded by magpie and handed to the system as a PNG
  (`decodeDesktopIcon`), never as the page sent it. A global shortcut has
  Command, Control or Option, or is a function key (`parseMacAccelerator`):
  with plain keys a page
  would read what is typed in every app. In Magpie's Wails v3 desktop build
  (`internal/gui/artifact_desktop.go`), `install.request()` opens a real
  native standalone `WebviewWindow` controlled via `DesktopWindowController`,
  once the viewer says so: the shell asks first (`askDesktopInstall`), as it
  does for a tier, and not again until magpie restarts.
  While any shell asks the viewer something (`armAsk`, `holdPlain` in
  shell.js; `ask` in `artifacts_desktop_ask.go`), every artifact's window is
  held plain: opaque, not on top of others, whole on the screen, taking
  clicks, and not moved, shown or hidden by its page (EBUSY). A file dialog
  (`artifacts_desktop_dialog.go`, one at a time) is closed first, so none
  lies over the question. The question's
  buttons answer once the gateway says the windows are, and a tier that gives
  more needs the id of a question of that artifact's which is up. A window
  is 360 by 280 at least, so a question shows in it. A shell that is gone
  holds them for two minutes at most.
  The window shows the shell from the gateway; the app's own address
  (`wails://localhost`) answers nothing asked from it (`appPageOnly`, see
  [plugin-runtime.md](plugin-runtime.md), "The window's address").

On the page:

- The runtime and its config are put right after `<head>` (else `<html>`,
  else the doctype; `WithRuntime`), with every `<` in the config escaped.
  Namespaces are frozen; `use()` is memoized and resolves an unknown or
  unserved name null.
- The config carries the page's token: an HMAC of the artifact id under
  `<artifacts>/.secret` (0600, `PageToken`). It goes only into a page the
  browser navigates to (`Sec-Fetch-Mode` navigate or none,
  `artifactRuntimeFor`, with `Vary: Sec-Fetch-Mode`). A page's files are
  served with `Access-Control-Allow-Origin: *`, so another page fetching
  this one's HTML would read a token in it; a fetch gets the page without
  the runtime.
- Store calls are `POST /a/<ref>/_api/db` with JSON as `text/plain` (a
  simple request, so no preflight from the opaque origin); changes come on
  `GET /a/<ref>/_api/events` (a [stream](#streams)), which a write by the
  page, by the agent, or by another magpie process (looked for every 2s)
  is told on, and `onSnapshot` queries again. A call needs this computer
  at a loopback Host, the artifact's own token, and a version declaring
  `db` (`artifactAPIOpen`), else `not_granted` or `revoked`.
- `user.id()` is one id for the person at this computer (`viewerID`),
  owner of every artifact here: `isOwner()`, `canEdit()` and
  `can("data.write" | "files.write" | "assets.write" | "people.add")` are
  true; `profiles(ids, {roles?})` accepts a single id or array and returns
  frozen profile objects.

The page publishing itself (`artifact`):

- `publish(html)` sends a whole document (doctype first, else
  `invalid_content`) to `POST /a/<ref>/_api/publish`, built on the
  version the view is (`base`, the config's `version`). It is saved as
  the newest version with agent `page` (`PageAgent`; Work › Artifacts
  says "Saved from the page"), its capabilities and files carried
  forward. Every open view, this one too, reloads to it. A pinned view
  (`/a/<id>@<n>/`) goes to the artifact's own address.
- `publish({path: content})` saves files: a string, a Blob (sent as
  base64 with its type), `{content, contentType, ifMatch}`,
  `{delete: true}` or null; `index.html` is the page and can't be
  deleted. The saving view keeps running, and its next publish builds on
  the version it made. With `ifMatch` (a sha256, or null for "not there")
  on every entry, only those files are checked (`Publish.IfMatch`, a
  `*FileConflict` naming each path's expected and actual sha), so another
  writer's save to other files may land between; the answer then has
  `changed`, what that save changed, and the view reloads to bring it.
  `shas` comes back whenever `ifMatch` was given.
- A view whose base is no longer the newest is refused `conflict` with
  `live`, and goes to the winner. Other refusals: `not_declared` (the
  newest version no longer declares it), `not_granted` (`publish:
  false`, which `sync` and `edit` refuse too, or another page's token),
  `too_large` (a body over 64 MiB inline, a file or a version over the
  store's sizes), `invalid_content` (with `limit` for the file count),
  `rate_limited` (30 a minute per artifact). `edit()` always refuses: a
  page here changes itself with `publish`. `sync(fn)` runs `fn` and saves
  nothing, and refuses a page using `<artifact-sync>`.
- Each new version is told on the events stream as `{"version": n}`, to
  pages that declare `artifact` or `self`, from the version they are
  (`v`), so a version published while the page loaded is told at once.
  A version heard while the view's own publish is on its way waits for
  that publish's answer, so the view doesn't take its own for another's.
- A shared artifact is shared again after a page's publish
  (`ShareLatest`, in the background).
- `metadata(refs)` (`POST /a/<ref>/_api/meta`) gives the title of each
  artifact here a ref names, by id, `/a/<id>` or a claude.ai
  `/artifact/<title>-<id>` link (host ignored), up to 200; it never
  rejects, and a ref naming nothing gets empty strings.
- `search(query, {type?, cursor?})` (`POST /a/<ref>/_api/search`, exposed
  when `{"artifact": {"search": true}}` is declared) searches artifacts on
  this computer by title, description or id, paginated 20 per page, and
  never rejects.

Assets (`assets`), the files a page keeps for the people using it:

- `upload(blob, {type})` sends the bytes as the body of `POST
  /a/<ref>/_api/upload?t=<token>&type=<type>`, as `text/plain` so the
  opaque origin needs no preflight; the type is `options.type`, else the
  blob's, else `invalid_request`. It answers `{id, url, sizeBytes,
  contentType}`; `url` is `/_blob/<id>`, or the page's token folder's
  `_api/blob/<id>` for a browser signed in to `magpie web` from another
  computer ([In magpie web](#in-magpie-web-signed-in)). `list()` and
  `delete(id or url)`
  are `POST /a/<ref>/_api/assets` with `op`; `delete` answers
  `{deleted}`, false when there is none by that id.
- The types are the contract's 18 (`AssetTypes`), spelled exactly, no
  parameters. An asset is at most 20 MiB, a stylesheet or script 16 MiB,
  an SVG 2 MiB; an artifact holds 1000 and 1 GiB. Text is UTF-8; a
  binary, stylesheet or script that starts with markup is refused, so
  nothing uploaded as an image is HTML when opened. An SVG is stored
  sanitized (`SanitizeSVG`): one `<svg>` root, scripts, `<style>`,
  `<foreignObject>`, animation and event handlers taken out, a
  `javascript:` or `data:` URL dropped, and a `<use>` reaches only into
  the file itself.
- Refusals are the contract's codes: `too_large` (413),
  `unsupported_type` (415), `invalid_request` (400), `quota_or_state`
  (409: the budget, or an artifact deleted), `rate_limited` (60 uploads a
  minute per artifact), `not_granted` (another page's token, or a version
  that doesn't declare `assets`), `store_unavailable` (the disk).
- They are the artifact's, not a version's: `<id>/assets/<asset id>`,
  listed in `<id>/assets.json`, kept by every publish, gone with the
  artifact. An id is 160 random bits; `/_blob/<id>` finds it in whichever
  artifact holds it (`BlobFile`, remembered after the first look), so
  every version of a page reaches it at the same address.
- `GET /_blob/<id>` answers a browser on this computer at a loopback Host
  only, as the type it was uploaded as, with `nosniff`, `Access-Control-
  Allow-Origin: *` and ranges (a video seeks). Opened as a document it
  is under `sandbox` and `default-src 'none'`, so even an SVG runs
  nothing at the gateway's origin; a PDF is left to the browser's viewer.
  corsGuard lets `Origin: null` read it, as it does a page's files.
- `upload: "interact"` is accepted and kept; with one person at this
  computer, owner of every artifact, there is no Contributor to give it
  to, so it changes nothing here.
- `read_artifact` says how many assets an artifact has and their size.

Sample (`sample`), the page asking a model:

- `sample(input, opts)` (aliased as `sample.sample`) resolves `{text,
  truncated, modelTierApplied, modelApplied?}`, `sample.json` the value the
  answer holds, and `limits()` what a call may carry (`images`,
  `webSearch`, `tools`, `modelTiers`, `maxPromptBytes`). Declaring
  `{"sample": {"webSearch": true}}` (or `{"maxSearches": 1..20}`) allows
  `{webSearch: true}` on calls, attaching Anthropic's `web_search_20250305`
  server tool; `{fast: "auto" | false}` is accepted too. The input is a
  string or turns that start and end on a user turn; turns of one role in a
  row are read as one. A call is at most 256 KiB of text.
- Each round is `POST /a/<ref>/_api/sample` and goes into the gateway's
  own Messages handler (`sampleInner`) under the agent `artifacts`'s
  token, so it is routed, failed over, masked and counted in Usage as an
  agent's request is. None of the page's headers go with it, only whether
  its viewer is at this computer: a provider that works in a folder here
  isn't offered to one elsewhere (`sampleShown`). Its answer
  streams back as NDJSON: `{"text"}` pieces, then `{"end": {stop,
  truncated, tier, model, content}}`, or `{"error": {code, message,
  reason?}}` once text has gone out. A refusal before any text is a JSON
  error with its status.
- The model is the one named while the catalog has it (`modelApplied`
  says so), else the tier's by name (`sampleTierOf`: Haiku and the other
  small ones `quick`, Sonnet `default`, Opus and the other large ones
  `complex`), Claude's first, one with allowance left before one out of
  it, else the first. With images, only one that takes them; never a voice
  model (Realtime, Gemini Live), named or not, since a chat request can't
  reach it. None at all is `sampling_disabled`.
- The system line is `sampleFraming`, which names no product and no
  vendor (it goes upstream); `json` and tools each add a sentence.
- Tools run on the page: a round that stops for `tool_use` hands back the
  blocks the next round sends verbatim (text, thinking with its
  signature, tool calls). The page runs each tool's `execute(input,
  {signal})`, with the signal aborted on cancel, settle or after 150 s;
  a result is JSON, at most 32 KB, and a throw is `Error: <message>`.
  At most 8 rounds; the last sets `tool_choice: none`. Rounds' text is
  joined with a blank line, and `onText` gets the whole text and the
  delta, never empty and never after settle.
- Images go only from a version that declares `{"sample": {"images":
  true}}` (else `images_unavailable`): JPEG, PNG, WebP or GIF, at most
  20 MB, 10,000 px a side and 64 MP, downsized on the page to about
  1.2 MP and turned the way the image says, at most 8 a call.
- An answer is replayed to the same call (the artifact, the verb, every
  turn, the tier, model, effort and images) for its `gcTime`, 5 minutes
  unless set, at most a day; `cache: false` asks again, `refresh`
  overwrites, a call with tools is never kept, nor a refusal, an empty
  answer or a `json` answer that doesn't parse.
- Limits: 2 rounds of an artifact at once and 6 waiting, 60 a minute;
  more is `rate_limited` (a vendor's 429 too, with `reason:
  "usage_limit"` when it is the account's allowance). A vendor's errors
  map to `prompt_too_large`, `image_rejected`, `invalid_request` or
  `upstream_error`; a stop for `refusal` is `refused`, blank text
  `empty_completion`, and `json` that doesn't parse or is cut short
  `invalid_json` with the text. A rejection is `{code, message, text?}`.
- No consent is asked, and `permissions` says `granted`: every artifact
  here is the owner's own, opened on this computer, and what bounds a
  page is the limits above and Usage, where every round shows under
  `artifacts`. On claude.ai the first call asks the viewer, who may be
  someone else. A shared copy resolves it null.

The store:

- `<id>/data.db` (SQLite), made at the first write, kept across versions,
  gone with the artifact (`closeDB` before the folder). Documents at
  slash paths, an even count of segments a document, odd a collection,
  as claude.ai's.
- Its limits are claude.ai's: a document 256 KiB and 32 deep, a path 16
  segments and 1000 bytes, a query 10 filters, 30 `in` values and 1000
  rows; a store 25,000 documents and 256 MiB, counted in the `totals`
  row, which each write updates in its transaction. A write that grows
  past a limit is `quota_exceeded`; one that shrinks a document always
  goes.
- `rules` give each path a read and write level (`view` < `interact` <
  `admin` < `owner`, and `self`, held by nobody), with `{self}` the
  viewer's own id; `data/users/<id>/` is the viewer's alone, the owner
  included. `acquire` takes a lease on a document, from 1 second to 10
  minutes (30 seconds unless asked). The lease only answers the next
  `acquire`: a `set`, `update` or `delete` from anyone with write access
  still goes, as a page's own lock would.
- A query reads its whole collection and filters and orders it in Go,
  which the 25,000-document store bounds; there are no indexes. Values
  order by kind (null, booleans, numbers, strings, arrays, objects), and
  two objects by their JSON with sorted keys.
- A shared copy on usemagpie.ai runs `SharedRuntime`: `window.claude` is
  there, `db`, `room` and `user` are served there by the site ([Live
  sharing](#live-sharing)), and every other capability resolves null, so
  the page shows what it shows without them. Its assets go with it
  ([Sharing](#sharing)), so `/_blob/<id>` shows there as it does here.

## Comments

The viewer comments on a page, pinned to its elements, and can send a
comment to the agent that published it, which changes the page and
answers in the thread, as claude.ai's artifact shell does
([internal/artifact/shell.go](../../internal/artifact/shell.go),
[shell.js](../../internal/artifact/shell.js),
[comments.go](../../internal/artifact/comments.go),
[artifacts_comments.go](../../internal/gateway/artifacts_comments.go),
[artifacts_send.go](../../internal/gateway/artifacts_send.go)).

The viewer shell:

- A tab opening the page (`Sec-Fetch-Dest: document`) gets the shell
  (`artifactShell`), not the page. It runs at magpie's own origin under
  `ShellCSP` (a nonce for its one script and style, `frame-ancestors
  'none'`), `no-store`, with no `Access-Control-Allow-Origin`, and frames
  the same address, query kept; its script adds the fragment, which the
  server never sees. The frame's request is served the page as before,
  sandboxed, with the runtime.
- It holds the shell's token (`ShellToken`, an HMAC apart from the
  page's), which lists and writes threads and sends them to the agent.
  The page's token never does what the shell's does, and the reverse.
- It talks to the page's runtime by `postMessage` (`{magpie:
  "artifact-shell"}`) and hears only `e.source === frame.contentWindow`:
  a frame inside the page is not heard. It posts with `"*"`, since the
  page's origin is opaque; what it sends is what the page could read
  anyway (its pins, its own comments' replies).
- Comment mode (the bar's Add comments): the runtime takes the page's
  clicks in the capture phase, so the page's own handlers never hear
  them, and anchors a thread at the clicked element (`#id` when unique,
  else a path), at a point in its box. `[data-uncommentable]` takes no
  comment; `[data-comment-target]` takes the click to itself. Escape
  ends the mode.
- Pins follow the page as it scrolls (the runtime reports each pin's
  place). A pin covers no words: its tip is at its point where there is
  room, and else it stands beside the nearest line, inside the page's
  edges (`measure` in runtime.js, measured again when the page changes, at
  most twice a second). A page that places its own anchors gives a point
  only, and the pin hangs over it. A pin shows while its place is in the
  frame, and stays inside it (`drawPins`). A card replies, resolves, reopens and deletes (asking once);
  the list holds Open and Resolved and a composer for the whole page.
  ⌘↩ posts, ⌘⇧↩ sends to the agent picked. Which threads show depends on
  the version ([Comments by version](#comments-by-version)).
- `<page>/_api/shell?t=<shell token>` is its [stream](#streams): `{"comments":true}`
  when threads change, in this process or another, and `{"version":n}`
  when one is published, so a shell on the newest loads it and reloads
  its list (which also carries `versions`, newest first, with `n`, `at`,
  `label`, `agent` and `agentName` — no local paths).
- Version switcher (requested on X): when an artifact has more than one
  version (or is opened at a pinned version), the bar shows a `v<n>`
  button beside Comments (after Add comments and Comments, before
  Install as app). Its menu lists every version newest first with a
  Latest tag on the newest, label, agent name (or "Saved from the page")
  and relative time; picking an older version navigates to
  `<base><id>@<n>/` and picking the newest navigates to `<base><id>/`
  (unpinned, following future publishes), using `ShellConfig.Base`
  (`/a/` locally, or `ArtifactViewer.At` when signed in to `magpie web`).

The store and API:

- `<id>/comments.json`, beside meta.json, written through a temp file;
  at most `MaxThreads` threads of `MaxReplies` comments, text 1 to 4096
  bytes of UTF-8, newlines and tabs but no other control characters
  (`CheckCommentText`). A thread opens again when a person writes in it,
  not when the agent answers; it goes with its last comment.
- `POST <page>/_api/comments`, JSON as `text/plain` with `t` the token
  and `op`: list, create, reply, edit (shell-only, editing the viewer's own
  comment), resolve, delete (a thread, or one comment), send, stop and can.
  Image attachments (up to 4 per comment, JPEG/PNG/WebP/GIF, 5 MiB max)
  upload via `POST <page>/_api/comment-image` and serve via
  `GET <page>/_api/comment-image/{img}?t=<shell token>`. Local callers at a
  loopback Host only.
- Declaring `{"comments": {"customAnchors": true}}` mounts
  `comments.customAnchors(handlers)` (`compose`, `open`, `placed`,
  `domAnchor`, `enterMode`, `exitMode`, `openClaude`, `stopClaude`,
  `release`, `areas`) and `comments.ui({change, move?})` (`set`, `focus`,
  `domAnchor`, `release`), bridged to the viewer shell. The shell passes
  threads on, and `stopClaude`, only when magpie says the version shown
  declares it (`customAnchors` in the list's answer, `page` on a stop): any
  page can post what the runtime does. A card the page opens takes no
  click for its first moment, as its composer does.
- A page's own token, from a version declaring `comments` in full, may
  ask `can` only; a write with it is `consent_required`. The page's
  create, reply, resolve and delete go to the shell (`comment`), which
  asks the viewer once for each artifact ("Let “…” comment as you?",
  kept in localStorage like files and changed in Permissions) and
  writes with its own token, never with `send` (`commentOp` in
  shell.js). `{composer_only: true}` writes nothing and asks nothing: it opens the shell's composer (`openComposer`) and makes
  anchors (`anchorFor`). Like a click, that composer (and
  `sendToClaude`'s) points at what the viewer sees: an element out of
  view is scrolled into it, and the point and the anchor are the middle
  of its visible part (`shown` in runtime.js). Nothing lists threads but the shell (the
  contract's WRITE-ONLY).
- A page never sends to the agent. `sendToClaude` opens the shell's composer filled
  in, and nothing goes until the viewer presses Send; dismissed, or
  posted as a plain comment, it rejects `consent_required`. When the
  viewer sends, the page's `onSendToClaude` hears it first and may answer
  `{handled: true, reply}`: the comment is posted plain and the reply
  shown. It resolves once the comment is posted, the composer already
  closed (a reply's box emptied), not once the list is back, so the page
  may ask again at once; a thread the shell doesn't list yet is waited
  for while a list is on its way (`loading`), then `not_found`.

Sending to the agent:

- The agent is the publisher's (`sendAgentOf`: claude-cli and
  claude-code are Claude Code, opencode and pi by prefix,
  dsh-mcp-client is DeepSeek Harness, antigravity-client is Antigravity
  CLI) when its command is installed, else the first installed of
  Claude Code, Codex, OpenCode, Pi, dsh, agy. With none, `canSendToClaude` is `no_session` and a send
  is `claude_unavailable`, with nothing posted.
- The viewer may send to another (shenggxhz on X: Pi rather than the
  page's own). `list`'s `agent.agents` are every one installed here,
  the page's own first; with two or more, a menu beside the Send button
  (「选择 agent」, "Choose an agent") picks which, and the button names
  it (「发给 Pi」). Picking sends nothing; the pick is kept in
  localStorage (`magpie.artifact.<id>.agent`), and a card's reply box
  starts at the agent its thread went to. create, reply and send carry
  `agent` (`commentSendAgent`): one not installed here, or not one of
  the six, is `claude_unavailable`, with nothing posted. Without one, a
  send goes to the thread's last run's agent (Try again goes where the
  failed run went) while it is installed, else the page's own. The
  queue carries the agent to its run (`sendJob`). Another agent than the
  publisher's has no session of the publisher's to resume, so it starts
  a new one in the publisher's folder.
- The publisher's session is found among the agent's sessions, in its
  folder, active when it published, with the artifact's id in its file,
  and resumed without a window: `claude -p --resume` (acceptEdits, the
  artifact tools of `sendArtifactTools`, under the server's own entry and
  as the MCP router names them (`sendTools`), and no file tool by name:
  Read, Edit or Write named bare hold for the whole disk, while the run
  reads its folder unasked and acceptEdits lets it write there; deleting a
  page, sharing it and its endpoints, secrets and scripts
  are never allowed unasked, since the page's own words reach the agent and
  may be someone else's), `codex exec
  resume` (a permission profile, below), `opencode run --session`, `pi -p
  --session`, `dsh --profile headless --session-id`, `agy
  --conversation`. None found: a new session, in the publisher's folder
  or one of the artifact's own under `.runs`. dsh won't take up a
  session recorded in another folder, under an agent preset, a
  subagent's or one a dsh open elsewhere runs: it says `dsh: session
  "<id>" …`, and a new session in the same folder takes the comment;
  so does a new agy conversation when agy says `conversation "<id>" not
  found`.
- Whatever the agent, the gateway holds such a run to its page
  (`artifacts_send_held.go`, #12166): the tools of `sendArtifactTools`
  only; no page but the comment's and those the run published itself, by
  id, address, `from_id` or a file's `artifact`, and no other in
  `list_artifacts`; no capability the page didn't declare or with another
  value, but an empty `db`, `assets` or `downloads` (`reads` and `files`
  reach the user's other things, and a page can send what it has
  anywhere); no change to the code magpie runs for the page, which is given
  its secrets; and no local file from outside the run's folder. A call is
  the run's when its connection is held by the run's process or one that
  process started (`sentRunOf`); the MCP router asks the same and passes
  the answer on as `_meta["magpie/sent"]`. When the system can't say who
  holds the connection, a call by the run's agent's name counts as the
  run's. The user's own window of the same agent isn't held.
- A call made by a server the comment didn't start can't be told from that
  server's other work, so a run never shares one: OpenCode 2 is started
  with `--standalone` (its background service takes every run otherwise)
  and Antigravity from 1.6.0 with `--no-server` (`ownServer`). Whether the
  one installed has the flag is read from its own help, since an older one
  refuses it; when the help can't be read the comment isn't sent. What the
  user put between an agent and magpie themselves, a bridge kept running
  as a service, is still not told apart.
- agy runs with `--input-format stream-json --output-format
  stream-json` (`-p` reads no stdin), started as `magpie agy run`
  starts it (`SendStart`, set by internal/agent: the gateway's
  variables and `--model`). Its permission rules come from a settings
  file of the run's: magpie-settings.json, settings.json's allow rules
  and `agySendAllow` (the same artifact tools, on magpie-artifacts and
  through the hub; never a command), since a second `--settings` would
  replace the first and its allow rules take the place of
  settings.json's, whose deny rules are given again beside the run's.
  `agySendFiles` adds `write_file(<the folder>)`, as it is spelled and with
  its links followed, never `write_file(*)`, and denies what git, an editor
  or an agent runs from it (`agyKept`). What agy is refused without a window
  is named in the error posted.
- A comment's agent gets nothing from magpie outside the folder it works
  in: the page's words may be someone else's and nobody is there to ask.
  When that folder is the user's home (`homeIn`), its hidden entries and
  the apps' own folders (`appHomes`) are denied, Claude Code has no
  commands (a pattern such as `cat .ss?/id` passes its Read rules) and agy
  writes nothing. A folder the home is in (`/`, which an app starts its
  servers in) is no project's: the run is in the artifact's own, in a new
  session.
- Codex's own sandbox keeps its commands from writing outside the folder
  and lets them read the whole disk, so the run has a permission profile of
  its own (`codexProfile`, [artifacts_send_codex.go](../../internal/gateway/artifacts_send_codex.go)):
  the folder (only read in the home, as above), a temp folder of the run's
  and the system's own files. What can't be held to it has neither commands
  nor `view_image`, which opens any image: Codex before 0.138, and Codex on
  Windows without its elevated sandbox, which refuses to start under the
  profile and is started again without it. `codex features list` has to say
  both are off (`codexOpensNothing`); one that doesn't, as any before 0.150,
  isn't sent the comment.
- OpenCode, Pi and dsh have no option that holds a run to a folder (dsh's
  sandbox limits what is written, not what is read), so the run loads a
  module of magpie's that is asked before every tool call
  ([artifacts_send_guard.go](../../internal/gateway/artifacts_send_guard.go),
  [sendguard](../../internal/gateway/sendguard)). It lets through the file
  tools it knows, with the arguments it knows, on paths whose links lead
  into the folder, and magpie's own MCP tools; no commands, no agents of the
  run's own, no web, no other MCP server, no writes to a name that starts
  with a dot or to OpenCode's settings, and no files at all in the home.
  The module is written for each run into a folder of the user's own in the
  temp folder, and removed after it. Without it nothing runs: Pi doesn't
  start (`--extension`), dsh's runner waits for a service the module gives
  (`--patch`, `dshGuard`), and OpenCode, which goes on without a plugin it
  can't load, is configured with a build agent that may do nothing, whose
  rules the module replaces (`OPENCODE_CONFIG_CONTENT`, `opencodeHeld`).
  A Pi or dsh whose help doesn't name its option isn't sent the comment.
  Tried on macOS with OpenCode 1.14.20, 1.19.6, 2.0.0 and 2.7.0, Pi 0.74.0,
  0.99.0 and 1.11.0, and dsh 0.3.0-rc.4; no older OpenCode was tried.
- Of magpie's own MCP servers the run may call the artifact tools and web
  search (`sentOpen`): memory, past sessions, settings, mail, the browser,
  image generation and image recognition answer `SentClosed`, at their own
  addresses (`closedToSent`), through the router (`hubMCPRun`, and the
  Library's `openToSent` for a server run by a command) and where magpie
  runs the server for Codex (`ServeRun`). There the server is magpie's own
  process, so `ServeRun` asks whose call it is and names the run in
  `_meta`, in place of any name the caller gave. An MCP server the user
  added is the agent's own rules', but for OpenCode, Pi and dsh, whose
  module refuses it.
- The run signs in on its own. Claude Desktop marks the whole tree it
  starts as signed in by the host (`CLAUDE_CODE_HOST_AUTH_ENV_VAR`,
  `CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST`) and hands the credential only
  to its own child; magpie takes those marks out of its environment as
  it starts ([hostauth.go](../../internal/proc/hostauth.go),
  `LeaveHostAuth`), so neither this run nor anything else it starts
  inherits them, and nothing is put in their place.
- The prompt (`sendPrompt`) names no product. The thread's spot, label
  and quote come from the page, so they are quoted as data; the comments
  are the viewer's. All of it is text to the agent (`callerWords`, see
  [the bridge](claude-subscription-bridge.md)). Every agent takes it on stdin (`codex exec -`; `pi
  -p`, `opencode run` and dsh's headless profile read a piped stdin as
  the message; agy a stream-json user event), never as an argument: it
  has line breaks, which cmd.exe can't be handed for the batch file an
  npm-installed pi.cmd, opencode.cmd or dsh.cmd is (proc's `batch`). One run at a time per artifact, a later send waiting
  (`waiting`); Stop cancels it; at most 20 minutes. What the agent says
  at the end is posted in the thread, and a version it published shows
  in the shell at once.
- A run is for what a person sent in its thread since the last answer
  (`sendsOf`): one comment, or several after a run that failed or was
  stopped, each named in the prompt as to be done. What is sent while the
  thread's own agent is at work goes in a run right after, before the
  page's other threads, and asks only for what is new (`sendJob.again`,
  `heard`). Stop takes that off the queue too.
- A new send whose run can't be written on its thread, say one deleted
  that moment, is refused and taken off the queue, which goes on with the
  threads behind it (`sendThread`).
- A run ends within seconds of its thread or page being deleted, whoever
  deleted it, or the last of the comments it is for (`askedGone`):
  `endWhenGone` looks every 2 seconds. With one of them left it goes on,
  and so do the page's other threads. A thread that can't be read just then
  is not a deleted one.
- A run belongs to the magpie that started it (`Run.By`, its pid and start
  time, never shown to a reader). One that quits stops its runs before it
  waits for their requests, and their threads read as failed, "It quit
  before answering.", with Try again; one that hands the gateway over to
  its update lets them finish, for as long as it lets replies. After a
  crash nobody writes the end, so a run whose magpie is gone reads as
  failed (`atWork` in atwork.go). So does one this magpie wrote and has no
  more, as when its end couldn't be saved on a full disk (`RunHere`). A run
  an older magpie wrote says no owner, and is believed for 25 minutes, a
  little longer than a run may take. A run saves its end before its magpie
  lets go of it, so one that ended between a read of the file and the look
  for it isn't lost (#11343): what looks lost is read again, and only what
  still reads the same is (`sure`, for threads, visitors' threads and
  sessions alike). A waiting thread that is stopped is still had until its
  file says so (`sends.off`).
- Not on usemagpie.ai: a shared copy has no shell and `comments`
  resolves null, whether or not its link takes comments ([Comments on a
  link](#comments-on-a-link)).

### Comments by version

Each version has its own comments (asked for by GeorgeGogoC on X):
what was said about an old version doesn't cover the next one. The
viewer's list answers every thread, each with `here`, whether it is on
the version asked for, and `home`, the version it opens on from another
(`ListThreads` in comments.go):

- A thread is on the version it was started on, which is the one shown
  when it was written (`startThread` in shell.js; #10729), pinned or not.
- A conversation goes on with its reader. A thread is also on the
  version its run published, on the one that was the newest when an
  agent answered in it, and, while a run waits or works, on the newest
  now: the agent publishes before it answers, and the viewer moves there
  at once. These count only when the version came out after the thread
  was started, so a comment on an old version, sent with a newer one out,
  isn't brought to that one. A run stopped after it published keeps the
  version (`sendOne`).
- A version the page saved itself (`PageAgent`) isn't a new one to
  review: it keeps the threads of the version before it.
- A thread whose version is unknown or gone is on the newest.

In the viewer (shell.js), `isHere` is what the pins and their numbers,
the list with its Open and Resolved counts, the count on Comments, a
`customAnchors` page's threads and the `ui` control's count go by. The
other threads of the tab open are under the list, folded as Other
versions (n), each with its `v<n>`; one opens its `home` at the thread
(`versionURL` and `#comment=<threadId>`), and so does a link to it. Words
not sent yet keep the viewer where it is: their box is focused instead
(`unsent`). A card that is open stays open when the viewer moves to a
version its thread isn't on. A thread without `here` is on every version.

The agents' own reads aren't by version: `artifact_comments` gives every
thread, with its `version` and `run`, and `read_artifact` counts them all.
A link's comments are its own and by version too, more simply
([Comments on a link](#comments-on-a-link)).

### Downloads

`downloads.save({filename, data})` hands the viewer a file through the
shell, so it is served only where comments are: a page in its shell.
- The runtime checks the call as contract `0.2.110` has it: the name (a
  string of at most 512 characters, cleaned of path, invisible
  characters and runs of space, cut to 240 bytes), the extension's
  allowlist (including `.ics`; `mov` is `not_signed`: a page's file has no
  content credentials), data as a string, Blob, ArrayBuffer or view, at
  most 64 MiB, and `request` matched against active shell export requests
  (`request_unknown` otherwise). The extension gives the type.
- The shell checks the name and size again, since a page can post to it
  without the runtime, and asks the viewer: "Save “name”?" with its size,
  Cancel and Save. One file at a time (a second is `rate_limited`); Save
  and Cancel take no click for 400ms after it shows; Escape, Cancel or a
  minute without an answer is `declined`. Save writes the bytes as
  `application/octet-stream` from magpie's origin, never as a page that
  could open there.
- The page's sandbox still has `allow-downloads`, so `<a download>` in
  the page works as before; `downloads` is the call a page written for
  claude.ai makes.

### Reading aloud

`tts` reads a page's text to the viewer
([internal/gateway/artifacts_tts.go](../../internal/gateway/artifacts_tts.go)).
Like downloads it is served only in the shell.
- The runtime keeps the reading: its lines, the calls waiting on them,
  the state (`starting`, `speaking`, `paused`, `idle` with a reason),
  pause, rate (`playbackRate`, 0.7 to 1.5) and the events. For each line
  it asks the shell, which posts `{t, text, voice, version}` to
  `<page>/_api/tts` with its own token and hands the audio back as a
  Blob. The page plays it in its own frame (the iframe has
  `allow="autoplay"`), so the viewer's click in the page is the gesture
  the browser asks for. The next line is fetched while one plays.
- The route takes the shell's token alone, for a version that declares
  `tts`. It reads the line as plain text (`plainOfMarkdown`, 1 to 2000
  characters), maps the contract's voices onto OpenAI's (buttery nova,
  airy shimmer, glassy alloy, rounded onyx), and asks Settings › Models
  › Speech's text-to-speech model (`AudioModel(catalog.ServesSpeech)`,
  Automatic the first one a provider serves) through `speak` as the
  `artifacts` agent, so masking, routing and Usage are the speech
  route's. With no speech model, or with it off, it answers `unavailable`, and at most 60
  lines a minute per artifact (`rate_limited`, Retry-After).
- While it reads, the shell shows "Reading aloud" and Stop at the bottom.
  Stop, Escape in the shell, or an Escape in the page that nothing there
  claimed ends it as `viewer_stopped`, and for 6 seconds after a new
  speak is `no_gesture` with `retryAfterMs`, a click or not. A page left
  hidden ends it (`hidden`), and one paused for 5 minutes (`time_limit`).
- `active()` is synchronous boolean (`tstate !== "idle"`), `languages()`
  returns supported BCP-47 tags, `soundButton(el, {tone?})` mounts or
  removes a shell mute toggle over `el`, `mute()` stops playback and mutes,
  and `onSound(fn)` reports `{drawn, on}`. `language` is validated (BCP-47)
  and forwarded to `/_api/tts` (passed as `instructions` on `4o` speech
  models). While the viewer dictates, `speak` and `add` reject `busy`, and
  a dictation that starts ends the reading (`interrupted`).

### Dictation

`dictation` gives a page the viewer's speech as text
([internal/gateway/artifacts_dictation.go](../../internal/gateway/artifacts_dictation.go)),
served only in the shell, in a browser with `MediaRecorder`.
- The shell holds the microphone, at magpie's origin, so the page's
  iframe needs no `allow="microphone"` and the page never gets the sound.
  The page's `start()` must come from the viewer's click or key
  (`navigator.userActivation`, else `no_gesture`); the shell's
  `getUserMedia` runs on that activation, which the browser carries from
  the frame to its parent.
- Consent is the viewer's, once for each artifact, kept in the shell's
  `localStorage` (`magpie.artifact.<id>.dictation`): the first start asks
  "Let “name” take dictation?". Don't allow is kept (`not_granted` from
  then on); closing the dialog, Escape or a minute without an answer is
  `dismissed` and asks again on a later click. `permissions.state`
  reads it as `prompt`, `granted` or `denied`, `request` asks in the same
  dialog, and `manage` opens a Permissions panel with Ask, Allow and
  Don't allow.
- The shell cuts the recording into phrases by level (an `AnalyserNode`
  against a moving noise floor): 800ms of quiet after speech ends a
  phrase, and so do 30 seconds of it or 10 seconds of none. A phrase with
  speech in it is posted to `<page>/_api/dictation` with the shell's
  token, and its text comes back as one `onFinal`, in order; every 2.5
  seconds the phrase so far is sent for an `onPartial` guess. The next
  phrase records while one is sent, so nothing said is lost.
- The route takes the shell's token alone, for a version that declares
  `dictation`, a recording of 1 byte to 8 MiB in a browser's format
  (webm, ogg, mp4, wav), and a BCP-47 language tag
  (`^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8}){0,4}$`). It asks Settings › Models › Speech's
  speech-to-text model (`AudioModel(catalog.ServesTranscription)`,
  Automatic the first one a provider serves) through `transcribe` as
  the `artifacts` agent, so masking, routing and Usage are the
  transcription route's. The recording goes as the browser made it, except
  to DeepSeek, which takes no WebM (its Opus is put in an Ogg) and no MP4
  (a WKWebView older than Safari 18.4 records nothing else, and is told
  so). With no such model, or with it off, it answers `unavailable`,
  and at most 120 pieces a minute per artifact (`rate_limited`).
- While it listens, the shell shows "Listening" and Stop at the bottom.
  Stop, Escape in the shell, or an Escape in the page that nothing there
  claimed ends it as `viewer_stopped`; a hidden page ends it (`hidden`),
  and so do 60 minutes (`time_limit`). `stop()` resolves once the last
  phrase's words are in.

### MCP

`mcp` lets a page call the tools of MCP servers in the Library, as the
viewer ([internal/gateway/artifacts_pagemcp.go](../../internal/gateway/artifacts_pagemcp.go)),
served only in the shell.
- The manifest is `{"servers": [{"server", "tools", "resources"?,
  "prompts"?}]}` (`MCPConfig`, checked at publish: 1 to 32 servers, 1 to
  128 tools each, names of `[A-Za-z0-9_.-]`). `resources: true` and
  `prompts: true` say that the page reads the server's resources and
  prompts, all of them, since neither has names to list; with either,
  `tools` may be empty. An `artifactServers` entry has tools only. `server` is a Library server's name, or
  `host:<name>` for the server whose name, with anything outside
  `[A-Za-z0-9_-]` as `_`, reads so (`libraryServerOf`). Every server here
  is on this computer, so `host:` and plain names reach the same ones.
- Consent is the viewer's, once for each server and artifact, kept in the
  shell's `localStorage` (`magpie.artifact.<id>.mcp:<server>`) as what
  they were told: `{g, kind, artifact, tools, resources, prompts}`, `g`
  being `granted` (all that the manifest said), `some` (Always allow of
  single tools) or `denied`. The shell sends it with each call as
  `allowed`, and the gateway runs nothing outside it
  (`pageMCPAllowed.covers`), so a later version that adds tools,
  resources or prompts, or names another artifact, is asked about again.
  `artifact` is what that page's own answers are kept by (`KeptAs`; the list
  says it as `kept`), so a yes ends when its address becomes another page's.
  A plain `granted` from before counts for the tools of a Library server
  and is rewritten with the manifest of the day it is next read. The first
  `callTool` on a server not asked about yet asks "Let “name” use
  server?", naming up to six of its tools, the called one first (all of
  them in its title), and saying so when it can read the server's
  resources or prompts; an artifact is named by its title. The question
  names only what the manifest says: a tool, resource or prompt outside it
  is `not_in_manifest` before anything is asked. Don't allow is kept
  (`not_in_manifest` from then on); a dialog closed unanswered, or one
  that can't open while another is up, is `upstream_error` with
  `retryable` and `retryAfterMs`, and the call never ran. A watch never
  asks (`approval_required`); `permissions.request(["mcp:<server>"])`
  asks for several in one dialog, and the Permissions panel has a row per
  manifest server, and one more for what stays allowed of a server that is
  back at Ask. The shell has one question of any kind up at a time. `describeTool` answers only once the server is
  allowed.
- The route, `POST <page>/_api/mcp`, takes the shell's token alone, from
  this computer, for a version whose manifest names the server and tool.
  A resource or prompt read (`pageMCPPrimitive`) is held as a call is: the
  key's rules, the usage record, the input cap and the rate limit. A key
  held to some tools of a server reads none of its resources or prompts.
  `list` answers the manifest's servers found in the Library with the
  tools the manifest lists (no schemas), and the manifest itself, so the
  shell lists a server not asked about yet from it (`authStatus:
  "unknown"`, names only). `call` runs `MCPHub.Call` as the agent `""`
  (this computer), with the session `artifact-<id>`, so the Library's
  on/off and a key's `MCPAllows` hold (`blocked_by_policy`), under
  `hubCallWait`; at most 300 calls a minute per artifact, input a JSON
  object of at most 1 MiB. A watch of a tool whose `readOnlyHint` is
  false is refused. A result with `isError` is `tool_error`, with the
  whole result.
- The page runtime keeps the cache: a call's identity is the server, the
  tool and its input as order-insensitive JSON (`undefined`, `null` and
  `{}` are one). A `readOnlyHint: true` tool is cached by default
  (`{staleTime: 0, gcTime: 5 min}`), `{cache: false}` turns it off, a
  declared write never is, and the caps are 7 days. A cached call feeds
  the watches of its identity, concurrent cached calls share one flight,
  and a denial drops the server's entries. `watchTool` replays the cache
  (`cache: {storedAt, revalidating}`), refetches when stale, polls at
  `refetchInterval` (30s at least, paused while the page is hidden, with
  a catch-up when it shows again), and holds at most 64 watches.
- File arguments (`$file`) are served when the artifact version also
  declares `assets` or `files` (`listTools()` includes `fileArgs: true`,
  and `artifacts_pagemcp.go` resolves `{$file: assetId | {asset} | {path}}`
  with optional `encoding: "utf8" | "base64" | "dataUrl"`); otherwise
  `$file` rejects `capability_disabled`. A project path needs the viewer's
  `files` consent: magpie alone decides which input reads one, refuses the
  call with `files_consent_required` and nothing read, and the shell asks
  and calls again with `files: true` (a watch never asks: it hears
  `approval_required`). The MCP approval dialog also offers
  "Allow once" alongside "Allow" and "Don't allow": it is for the call that
  asked, and one that waited on the same question asks again.
  Artifact-scoped servers (`kind: "artifact"`) are another artifact's
  endpoints, see the Runtime Edge APIs entry.

### Files

`files` lets a page read the files of one folder on this computer, as
the viewer ([internal/gateway/artifacts_pagefiles.go](../../internal/gateway/artifacts_pagefiles.go)),
served only in the shell.
- The folder is fixed at publish, never by the page (`FilesDir`,
  `Version.FilesDir`). `{"files": {}}`, or a `project` that isn't an
  absolute path (a Claude project id such as `chan_…`), is the folder the
  publishing agent works in (`Publish.Cwd`, from the caller's roots);
  `{"project": "/abs"}` names one. A publish with no folder of its own,
  as a page's publishing itself is, keeps the version before's; a
  publish that can't name one is refused. Refused too: a folder that
  isn't there, a disk's root, the home folder or one holding it,
  compared by the folder itself (`os.SameFile`, so a symlink or another
  case is caught), and every folder when the home folder can't be found.
- Consent is the viewer's, once for each artifact, kept in the shell's
  `localStorage` (`magpie.artifact.<id>.files`). The first call asks "Let
  “name” read the files in folder?", with the whole path under it. Don't
  allow is `not_granted` from then on; a dialog closed unanswered starts
  a 3s wait (`rate_limited`), and one that can't open while another is up
  is `rate_limited` too. `permissions.request(["files"])` asks, and the
  Permissions panel has a Files row.
- The route, `POST <page>/_api/files`, takes the shell's token alone,
  from this computer, for a version that declares files. It opens the
  folder with `os.Root`, so no path, `..` or symlink leaves it, and
  `.git` is never listed or read. `list` answers 500 entries a page in
  walk order with a cursor (the last path); `read` at most 25 MiB, with
  `X-Magpie-Size` and `X-Magpie-Revision` (a hash of size and time
  changed); a download `stat`s the file, the viewer confirms its name and
  size, and `save` sends it only at that revision (`changed` else), at
  most 512 MiB, never a program or script (`.exe`, `.js`, `.sh`, `.bat`
  and the like: `bad_request`). At most 600 calls a minute per artifact.
- `asSampleTools()` gives `list_project_files` and `read_project_file`
  (about 12 KB of text a call, ended at a whole character, with where the
  next part starts; a file with a NUL in its first 8000 bytes is named as
  not text).

### Room

`room` reaches whoever has the page open now
([internal/gateway/artifacts_room.go](../../internal/gateway/artifacts_room.go),
the room section of runtime.js). Here every tab is the owner's; on a
shared copy the site serves it to its visitors too ([Live
sharing](#live-sharing)), on the same wire.

- One WebSocket a page, `GET <page>/_api/live?t=<token>`, from this
  computer, for a version that declares room (`artifactAPIOpen`). The
  page sends `{t: join|leave|emit|presence, room, ref, topic, data,
  patch}`; it hears `hi {sid}`, `joined {ref, room, peers}`, `peer`,
  `gone`, `msg {room, topic, data, from}` and `error {ref?, code,
  message}`. Room `""` is the lobby, which `use("room")` joins; a name
  is `^[a-z0-9][a-z0-9_.-]{0,47}$`, at most 16 a socket.
- A peer is `{peer, by, kind, presence, sameTab, isMe, guest}`; `by` is
  the viewer's id when the page declares user, else null. Here `isMe` is
  true for every tab (all are the owner's) and `sameTab` marks the
  page's own socket.
- Limits, the page's and the hub's alike: `data` and the merged
  presence 4096 bytes and 8 deep, a message 64 KiB, 40 a second with a
  burst of 80 (a page past it drops the message and reports
  `rate_limited` once), 200 peers a room, 256 messages queued a socket
  (a socket that falls further behind is dropped).
- `emit` is heard by everyone in the room, the sender too (as
  `sameTab`). A topic's level is the declaration's (`{room: {topics:
  {move: "interact"}}}`, else admin), checked on the page; here every
  tab is the owner, so the hub checks none.
- Presence merges the patch, a null deleting its key, and is sent whole
  about every 33ms; a newcomer gets every peer's in `joined`.
- The socket is dialled again with a backoff (1s to 30s) and every room
  joined again; `onConnection` says when it drops. The artifact deleted
  closes it with 4001, which ends the room for good (`revoked`).
- Follow & session bridge: `onFollow(fn, onError)`, `followControls()`
  (resolving `"none"`), and (when `{"room": {"followView": true}}` is
  declared) `follow(fn?)` track a peer's presence/viewport and exit on
  trusted user input. In the local viewer shell, `canSendToClaudeSession()`
  reports `"available"` or `"no_session"` and `sendToClaudeSession(data,
  {deliver, attachPresence, onStatus})` stages or (after viewer
  confirmation) sends structured JSON to the artifact's agent session.
- Nothing is kept: a page that needs state for a late joiner keeps it
  in `db`.

### Streams

What changes while a page is open is told to it, and to the viewer round
it, on up to four streams (`pageStream` in
[internal/gateway/artifacts_stream.go](../../internal/gateway/artifacts_stream.go),
`stream` in runtime.js and shell.js, the same function in both,
`TestScriptsShareOneStream`). Each is a WebSocket at the address that is
an EventSource's too, with the token in `t`; magpie sends JSON objects and
reads nothing.

- A browser keeps six connections to an HTTP/1.1 host, for all its tabs
  together, and an EventSource holds one of them for as long as it is
  open. The viewer held one, and a page that follows anything another, so
  the seventh page open never loaded, or the fourth (chiyan171, #9043).
  WebSockets aren't among the six (Chromium
  allows 255 in all, Firefox 200), so pages open side by side, all in
  sight, work as well as hidden tabs do, and a hidden page's streams stay
  open: a listener that saves, a session's run or a server feed goes on.
  Closing a hidden page's streams would have stopped those, and left the
  seventh page in sight waiting; one stream shared by the browser's tabs
  would have to be relayed by the viewer into each page, whose own origin
  is opaque.
- An EventSource is what is left where no WebSocket gets through: a page
  loaded before magpie was updated, or a proxy that passes no upgrade. A
  stream that has been a WebSocket comes back as one.
- `/shell` and `/desktop/events` are opened as WebSockets from the viewer's
  own origin alone (this host's, or the one magpie web's page was opened
  at, `viewerOrigin`); the page's four take its token, as its own origin is
  opaque. A stream ends with its gateway (`streamsEnding`), and is
  asked for again after a second, then up to every ten.
- One that was lost and is back brings what came meanwhile:

  | Stream | On coming back |
  | --- | --- |
  | `/shell` | the threads, the newest version (loaded in the frame, unless it is pinned) and the link are read again |
  | `/events` | every `onSnapshot` asks again, and magpie tells a version newer than the page's `v` |
  | `/reads/events` | every `onSnapshot` of that source asks again |
  | `/session/events` | magpie sends the threads whole on opening |
  | `/server/events` | magpie sends its `seq` on opening, and a page behind it syncs |
  | `/desktop/events` | nothing: what a program said to no page is gone, so it stays open as long as the page |

  Until then a page asks again itself: its data every 30 seconds, its
  session every 15.

Tests: `TestArtifactStreamsAreWebSockets` in internal/gateway,
`TestWebOnePortOpensAnArtifact` through magpie web's port, and
internal/gui/tests/artifact-many-open.test.cjs, fourteen pages in one
browser in both engines.

## Added by the user, and Claude Code's own tool

[internal/library/artifacts.go](../../internal/library/artifacts.go):

- Nothing gives `magpie-artifacts` (`magpie mcp artifacts`) to an agent
  unasked. It is in the Library's market (featured), and Work › Artifacts'
  empty page leads there ("Turn it on in the Library").
- From 11-24 to 11-25 the first Sync added it, ticked for every agent whose
  MCP config takes a command, and recorded `ArtifactsOffered`. Users asked
  why a server and a deny rule appeared that they never chose (X, 11-25),
  so the first Sync after that takes back the one it added, once
  (`withdrawArtifacts`, `ArtifactsWithdrawn`): the server still under its
  name and ticked on every agent it was given to leaves the library and
  each agent's config, with Claude Code's deny below. One the user changed
  (an agent unticked) or added again later is theirs. Pages already
  published stay on Work › Artifacts.
- Claude Code given it leaves out its own Artifact tool: `Artifact` in its
  `permissions.deny`, beside the rules magpie writes for tools turned off
  (`syncToolRules`, `claudeArtifactTool`), recorded in `Applied` and taken
  back when the server goes. It is written only while the server's entry,
  or the hub's (`HubEntry`), is really in Claude Code's config
  (`artifactsGiven`): one that couldn't be written gives no deny. A rule of
  the user's own for `Artifact` (allow or ask, `claudeRuled`) is theirs,
  and magpie writes no deny. So is magpie's deny once the user deleted it
  by hand while the server stays ticked (`Applied.ArtifactOwn`): every
  start wrote it back before (seiry on #7646, rosu_h on X). It is
  magpie's again once the server is no longer ticked for Claude Code and
  is added again. The market's text says what is written, and where,
  before the user adds it, in every language (`i18n.js`).

## Work › Artifacts

The Library plugin adds the page (`artifactsPage` in
[plugins/library/artifacts.js](../../internal/gui/assets/plugins/library/artifacts.js)),
its button after Library's, so it goes with the Library when that is off.
The button is the sidebar's alone: the header's row has no room for
another tab (it pushed the logo out at 860px), so there, as for Routing
groups, Library's head leads to the page (`.lib-toart`, its glyph alone on
a phone) and Library's tab is lit for it (`markNav`). Settings' search
finds it by name (`places` in finder.js).
`GET /api/artifacts` lists them with each version's address and the
agent's name as the Agents page says it, and `POST /api/artifacts/delete`
deletes one; one gone already is gone as asked
([internal/gui/artifacts.go](../../internal/gui/artifacts.go)).

A row says the title, "Shared" and "Shared on local network" when it is, who
made it, when, and how many versions it has. A click opens the newest in the browser. Its menu
copies the link, lists Earlier versions (when it has any) in the app's
menu to open one, each with who made it, when, and its size (the page and
its files together; one without a recorded size says none), installs it as an app ([Install as app](#install-as-app)), shares it (`Share…`, a sheet
with a row for the internet and one for the
[local network](#on-the-local-network), each with its link and its own stop; a new link
is copied) or copies the shared link and stops sharing it, and deletes it
after asking. `POST /api/artifacts/share {id}` answers `{url, version}`
and `POST /api/artifacts/unshare {id}` takes the link down;
`POST /api/artifacts/lan {id, on?}` answers the link on the local network
(`LANState`), with `on` sharing or stopping first. The list
carries `shared` and `sharedVersion`, and `lan`. A shared link is copied as it is
sent to someone, here, from the viewer's invite menu and as a 1-time
link the owner makes on the shared page (site/shares.js): the page's title,
a space and the address on one line (`titled`), the address alone for a
page without a title. This computer's own address is copied bare, and
`magpie artifacts share` prints the bare address. A find field shows once there are 8 or more. With
none yet, the page says what one is, offers three things to ask an agent
for in plain words (a click copies one; only its glyph turns to a
check), and names
the agents Magpie Artifacts is ticked on (more than three as a count, the
names on hover), with the way to its server in the Library (`magpie.call("library",
"server", …)`); for that, `GET /api/artifacts` with an empty list carries
`agents`, their names (`library.ArtifactsAgents`, none when the server is
off), left out when the library can't be read so the page says nothing of
them. The
Library's settings stay on its first page (`builtinsState` takes the first
`nav.page`).

The tray panel's Artifacts tab, beside Agents, shows the five newest
(`#panelArt`, [plugins/library/panelart.js](../../internal/gui/assets/plugins/library/panelart.js);
asked on X by @WJaunita45604, and moved out of the Agents tab's list for
Phoen1xCode on Discord): each row is the page's glyph, its title cut to
the panel's width and when it was last updated, and a click or Enter
opens it in the browser as a row of the page does. *Open Artifacts* in
its head opens the window on the page (`window/main?view=artifacts`).
With none, or with the Library off (`data-feature="library"`, and then
nothing is read), the tab isn't there, and a panel on it goes to Agents,
as the Allowances tab does with no plan; until the first read says none
the tab is there, so a panel left on it opens on it again. It reads
`GET /api/artifacts?recent=5` each time the panel is shown, at most once
in two seconds: `recent` (held to 20) keeps the newest that many and
leaves out an empty list's `agents`, so a show reads no Library
(`TestArtifactsRecent`). What it shows is what the page shows, read from
this computer. The section is its tab's alone: `fit` counts it for that
tab only (`art`), and app.css hides it on the others
(`panel-artifacts.test.cjs`).

It is there by default, and a user who would rather not have it
(Phoen1xCode on Discord) turns it off: a right-click on the tab, or on
the list's head, opens the app's menu (`openRowMenu`) with *Hide in
panel*, which saves `panelArtHidden` (`POST /api/settings/panel-art`,
kept through a save of the Settings page by `settingsapi.Merge`,
`TestPanelArtHidden`). While it is set the tab isn't there and nothing is
read. The tab goes and the status line says so at the click, before the
write answers (chen on Discord, 12-18, of the Routing panel's Hide); a
write that fails brings it back and says why. The first read waits for the settings: `load()` calls
`window.panelArt` once the kept state is drawn and again with the fresh
one, so a panel opened with it hidden reads nothing, and a show after the
window brought it back reads again. Settings › General has a row beside
the tray's options, `#panelArtRow`, with *Show*, there only while it is
hidden (`panelArtBack`, drawn with Get started's row by navpages.js;
`panel-artifacts-hide.test.cjs`).

`magpie artifacts` does the same in a terminal
([internal/cli/artifacts_cli.go](../../internal/cli/artifacts_cli.go)):
the list (`--json` with every version's address, and `shared`),
`open <id>[@<n>]`, `share <id>`, `unshare <id>` (each with `--lan` for the
local network), and `delete <id>`, which
takes every version; share, unshare and delete refuse an `@<n>`. Each takes
an id or an address.

Its list and `--json` give `gui.ArtifactsAt`'s address, as magpie web's
answers to agents do (below), so `docker exec magpie magpie artifacts`
lists the addresses a browser away opens (`artifactLink`, #8014); `open`
opens this computer's browser at this computer's address.

Work › Artifacts' addresses are this computer's (127.0.0.1). A viewer of
`magpie web` from another computer (`remotePage` in app.js), or whose
browser origin matches the explicitly configured `ArtifactsAt` address
(given to the Web page in `boot.js`), opens, copies and installs them at
the page's own address instead (`at` in artifacts.js). For an SSH tunnel
that forwards only the Web port, set `MAGPIE_WEB_URL` to the browser's
forwarded address, even when it is localhost (#7913). Other local browsers
keep the gateway's address and full runtime. At the Web address the page
reads as a shared copy, while magpie is on the network (above), and
through the page's sign-in off it (below). An agent away is given its own
address, above.

## In magpie web, signed in

`magpie web` behind a proxy at `MAGPIE_PUBLIC_URL` gives artifacts' links
at that address and opens them to the browser signed in to it, while
magpie itself listens on loopback (#7665,
[internal/gui/web_artifacts.go](../../internal/gui/web_artifacts.go)):

- **Links.** `StartWeb` hands the public address to the gateway
  (`ArtifactsAt`: `MAGPIE_WEB_URL`, the page's own, else
  `MAGPIE_PUBLIC_URL`, each as given, its scheme, host, port and path,
  where the page or the gateway serves `/a/`), through
  `gateway.SetArtifactsAt`; `Close` takes it back. Its host alone, on the
  page's own scheme and port, gave a proxy at `https://<host>:666` the
  links `http://<host>:3430`, where nothing answers (#8014).
  `ArtifactURL` names it, so `publish_artifact`, `read_artifact`,
  `list_artifacts` and `delete_artifact` give it to an agent here or away
  (`artifactCaller.link`), and the publish answer says whether the
  address takes the sign-in or, on the network, no key.
  `open_artifact` opens this computer's browser, so it keeps this
  computer's address (`ArtifactLocalURL`), as Work › Artifacts' list does
  (artifacts.js chooses the page's address as described above). It holds
  only when the gateway runs in `magpie web`'s process (`magpie serve`, the
  Docker image); a gateway another magpie serves gives this computer's
  addresses. `magpie artifacts` lists them at `ArtifactsAt` itself
  (above).
- **Sign-in.** Off the network, `onePort` leaves `/a/` to the page, behind
  `webGuard` (the page's cookie, or a LazyCat box's sign-in). On the
  network it leaves `/a/` to the gateway's shared copy, except a tab
  (a GET or HEAD navigation, `webArtifactTab`) from a browser signed in
  to the page (`webSignedIn`: the page's cookie, or a LazyCat box's
  sign-in), which it hands to the page as well (Norcleeh on Discord:
  magpie in Docker, reached at its LAN address, its key entered once and
  remembered by the cookie). Signed in, a navigation is sent on (302,
  `no-store`, `no-referrer`) to `/_magpie/a/<token>/<ref>/<file>`
  (`webArtifactLinks`); off the network any other request mode (a script
  of a page on the same site, with the Lax cookie) gets 403 and no token,
  and on it the shared copy.
- **The token.** The page runs in the gateway's sandbox, an opaque origin
  whose own requests carry no cookie, so the token in its folder's path
  lets its files in (`webArtifactPages`, ahead of `webGuard`, as a plugin
  page's token is). It is an HMAC of the artifact's id under this run's
  `pageSecret`: that artifact, every version. A wrong one gets 404; a
  navigation with one (a tab from before a restart) goes back to
  `/a/<ref>/`, through the sign-in.
- **What is served.** With the gateway in the page's process (`served`:
  `magpie serve`, the Docker image), `gateway.ServeArtifactSignedIn`:
  what this computer's browser gets. The viewer shell in a tab (no app
  to install), the page in its frame with its runtime and token, and
  each `_api/` call through the gateway's own handlers
  (`artifactAPIRoutes`), the request marked as a signed-in viewer's by a
  context value that only this call sets (`artifactViewerOK`; no header
  decides it, and the gateway's own port never carries it, so a call
  there from another computer or at a rebound Host is refused as
  before). Each call still needs the page's or the shell's token, and an
  Origin of the page's own (the shell's), none, or `null` for the calls
  and reads `corsGuard` lets a page's sandbox make; any other page,
  `*.localhost` too, gets `not_granted`. A page's files are GET and HEAD
  only.
- **Assets there.** Chrome sends a sandboxed frame's requests without
  the cookie, so `/_blob/<id>` is refused to the frame there (Safari sends
  it). The token folder serves the artifact's own assets at
  `<ref>/_api/blob/<id>` (`artifact.AssetFile`: another artifact's is not
  found), upload and list give that url, and the runtime sends an
  element's `src`, `href`, `poster` or `data` and a `fetch` at
  `/_blob/<id>` there (`RuntimeConfig.Blobs`). A CSS `url(/_blob/…)` is
  not rewritten, so in Chrome it shows nothing there. `/_blob/<id>` at
  the page's port answers a signed-in tab (`ServeArtifactBlobSignedIn`).
- **Not there.** Dictation needs a secure context, which plain http at
  a LAN address isn't; the app to install is this computer's alone. With
  the address alone (no sign-in), on the network, the shared copy, and
  `publish_artifact` says so when the version declares a capability.
- **Another magpie's gateway.** When the page serves a gateway it doesn't
  run, `gateway.ServeArtifactElsewhere`: the files, `artifactPageCSP`,
  `nosniff` and `no-referrer` of `artifactPage`, the page alone (no viewer
  shell), and the shared copy's runtime (`SharedRuntime`, every
  capability null), GET and HEAD only.

## Sharing

The user shares an artifact from Work › Artifacts or `magpie artifacts
share`, or asks an agent to, which calls `share_artifact`. Its
description and the server's instructions say to share or stop sharing
only when the user asks, and what goes public (the page, its files and
assets, and a db page's data). Publish never shares. An agent shares on
usemagpie.ai only; the user can also share a page
[on the local network](#on-the-local-network), which sends it nowhere. A shared artifact
opens for anyone with its link on magpieusercontent.com ([internal/artifact/share.go](../../internal/artifact/share.go),
[site/shares.js](../../site/shares.js)).

A page's server code, an endpoint's handler or a server's reducers, stays on
the computer ([internal/artifact/servercode.go](../../internal/artifact/servercode.go)).
magpie leaves it out of what it sends, and sends the capability naming the
file as its `entry`: an entry that isn't in a copy is how an import knows
(`CodeStayed`). The site serves no such file and leaves it out of the bundle
([site/servercode.js](../../site/servercode.js); `TestServerCodeIsTheSites`
fails when the two name different files). A page that declares neither
capability may have an `endpoints.js` of its own; a name that starts with
`_` never is the page's.

The site:

- Shared pages are strangers' pages, so they are on a domain that holds
  nothing else (`PAGES`, magpieusercontent.com): browsers and mail filters
  block a whole domain for one page reported as phishing, and usemagpie.ai is
  the site, the downloads and the mail. That domain answers `/a/…`,
  `/api/shares…` and `/api/visitors…`, sends `/` to the site, and is a 404 for
  the rest. `/api/shares` answers on usemagpie.ai too, where a magpie shares.
  Links were `https://usemagpie.ai/a/<id>` before (and their content on
  a.usemagpie.ai): both are a 301 to the same page there now (`moved`), and a
  browser carries `#owner=` and `#invite=` along. A magpie from before the
  move takes an owner's link only at the link it holds, so the site keeps
  which one a share was given (`shares.pages`) and answers `/owner` with that.
- `POST /api/shares` takes a version as multipart: a `meta` part
  (`title`, `description`, `files`: the paths, the page first) and part
  `i` holding `files[i]`. It answers `{id, url, token, version}`: the id
  is 16 base32 characters, the link `https://magpieusercontent.com/a/<id>`.
  `PUT /api/shares/<id>` with `Authorization: Bearer <token>` puts a new
  version at the same link; `DELETE` takes it down (the token, or the
  site's `SHARE_ADMIN` for a reported page). The site keeps the token
  only as a SHA-256 hash, holds a version to 32 MB and 256 files, and each
  address (hashed, for an hour) to 30 creates and updates an hour.
- The link is a page of ours: a slim bar with the title, a
  link to magpie (its bird, `/img/magpie-small.svg` from the site, which
  the bar's CSP lets in, beside the name) and Report, over a frame of the content host
  `a.magpieusercontent.com/<id>/<version>/`, which serves the files under the
  same CSP sandbox as the gateway's pages (an opaque origin, so a page can't
  reach the link's page's storage, where a viewer's sign-in is). A content address opened as a
  page is sent to the link, so a shared page is never shown without the
  bar. Only the current version is served; R2 holds `<id>/<n>/<path>` and
  D1 the shares. Both the link and the content say `Cache-Control:
  no-transform`, without which Cloudflare injects its Web Analytics
  beacon into the HTML a worker answers: a shared page runs nothing of
  the site's, and the wrapper loads no analytics.
- A share's assets (#7649): `GET /api/shares/<id>/blobs` lists them,
  `PUT` and `DELETE /api/shares/<id>/blobs/<asset id>` (the token; the
  body the bytes, its type the Content-Type, one of `AssetTypes` within
  its `AssetLimit`) put one up and take it down. A page shows an asset at
  `/_blob/<asset id>`, an address naming no share and no version, so the
  content host serves it by its id alone, from D1's `blobs` (asset id →
  share) and R2's `<share>/_blob/<asset id>`, with the gateway's headers
  (its type, nosniff, a sandbox CSP for all but a PDF). The first share to
  hold an id keeps it: another's PUT or DELETE of it is a 409, so a page
  can't serve over another page's asset. A share holds 256 assets and
  100 MB of them, and each address makes 600 asset calls an hour. A
  takedown deletes its rows and its R2 prefix.

magpie:

- `<id>/share.json` (0600, beside meta.json) holds the link, the token
  and the version it shows (`Shared`). The token is nowhere else, so a
  share.json that doesn't read is an error, never "not shared": sharing
  again would make a second link and lose the first one's token.
- `ShareLatest` shares the newest version, at a new link or at the one it
  has; the same version again sends no version, only brings its assets up
  to date.
- The artifact's assets go with it (`syncAssets`, share_assets.go): those
  the share lacks go up, those deleted here come down. For a shared link
  they go before the new version, so the version viewers reload to finds
  each asset it names; a new link's go right after its POST, before its
  link is anywhere. An upload or delete while shared syncs in the
  background (`assetsChanged`, at most one queued an artifact). An asset
  the site refuses (its budget, or an id another share holds) is left out
  and the rest go; `Share.Note` says which, and the CLI and the publish
  tool's answer say it too. The GUI shows nothing of it. The gateway's publish calls it
  for a shared artifact, so the link follows each new version, and its
  answer says the link shows it (or that it still shows the version
  before, and why). list and read name the link.
- A 404 on an update is a link taken down on the site: share.json goes and
  `ErrSharedGone` says so. It is never shared again on its own, so a
  takedown holds.
- `Unshare` and `Delete` take the link down first; a 404 counts as done.
  Any other failure keeps the artifact and share.json, so the token isn't
  lost with it.
- `shareMu` is held over each talk with the site, so a click and a publish
  at once never make two links; the store's own lock is taken only for
  share.json's write.
- A new share goes to `ShareSite`: `MAGPIE_SHARE_SITE`, else the site set in
  share_site.json, else usemagpie.ai; in a test with neither, sharing is
  off, so a test never reaches the network. A share_site.json that doesn't
  read shares nowhere, rather than on the public site.
- share.json keeps the `site` a share was made on, and every later call
  about it (a new version, its assets, its access, taking it down) goes
  there: its token is never sent to another site, and changing the site
  moves new shares only. One from before `site` was kept has it in its link.
- A link kept from before pages moved off usemagpie.ai reads as the one it
  has now (`movedLink`), so it is shown and copied there; its calls still go
  to usemagpie.ai.
- `shareAsk` asks over https, or plain http to this computer and the local
  network by the address's own words (`shareReachable`), and follows no
  redirect to another host or scheme. An answer over `maxShareAnswer` is an
  error, never cut. Only a 404 that says "no such shared page" means the
  share is gone; any other keeps its token.

### Comments on a link

A link takes comments only while its owner asks for them. The site holds
that in `shares.comments`, and live.js's `commented` is the one place that
reads it: the link's page, its session, its socket and `rt/comments` all
ask it, so a button is never shown where the server refuses, nor the
other way round.

- The owner's word comes with the token: `comments: true|false` in a
  version's meta (`POST`, `PUT`; none leaves it as it is, and on a new
  link means no) or in `PATCH /api/shares/<id>/access`. Every answer says
  what holds now.
- A link made before the switch has no answer in its row (`NULL`). One
  that was live or invited showed the Comments button and keeps it; a
  plain page's link never did, and takes none. The answer is written down
  with the first change of its version or access, since those are what it
  is told by.
- Off, `rt/comments` answers 403 `comments_off` to everyone, a session
  opened before included, and the open pages take the button and the list
  away (`{t: "comments", on: false}`). What was written stays on the site:
  the share's own token still lists, resolves and deletes it, and adds
  nothing.
- `GET /api/shares` says what the site can do: `comments` and `pins`
  (what follows) once `LIVE` and `LIVE_KEY` are there. A site from before
  it answers 405. A magpie asks before it offers comments, so either half
  can go out first.

What the link's page does with them (asked for by GeorgeGogoC on X), in
[site/linkcomments.js](../../site/linkcomments.js), beside `shell`:

- A visitor is asked for a name when they choose to comment or to sign in,
  never on opening the link: whoever only reads is asked for nothing. With
  one, a click on the page or an area dragged on it is what the next
  comment is about; with nothing picked it is about the whole page. The
  button in the list's head (`.cmt-pick`) stops the picking, and the page's
  own buttons work again with the list open; a list opened by a pin starts
  that way. Comments show at once to everyone with the page open, over the
  share's socket (`{t: "comments", …}`), and are read whole only when it
  opens.
- The name is asked for once. It stays in that browser's `localStorage`
  (`magpie.visitor`, with the key the site knows them by), so it is there
  on the next visit, under a newer version and on every other link of the
  site; the page in the frame, of another origin and sandboxed, can't read
  it. The name in the header changes it. A comment keeps the name it was
  written under, and two visitors may use the same one. A browser that
  blocks storage or has no room keeps the name, and the words being typed,
  in the tab's history entry (`tab` in shares.js): a page that loads again
  still has them, a later visit doesn't.
- Who wrote one is the server's word: `owner`, from the session, is drawn
  before the name as its own mark, and everyone else is a visitor whatever
  they typed. Text goes in as text, a link in it included. A name loses
  its control and direction characters, and is set apart in a `<bdi>`.
- The page itself is in its frame, of another origin, and learns nothing
  it could read a comment from or write one with: over the share's port it
  gets `mode`, `pins` (ids, element paths and points) and `reveal`, and
  sends `compose`, `placed`, `hover`, `drag-box` and `escape`
  (`pinsFromLink` and `toPins` in runtime.js). The comments' own token,
  `commentToken`, stays with the link's page. `rt/comments` refuses a
  request that names another origin, `null` included; magpie's own name
  none. What `compose` says of a place is the page's word, so its label
  and quote are cut and shown as text.
- A share made before this has a runtime that can't be asked for pins
  (its hello lacks `picks`): its comments are on the whole page until it
  is shared again. So are those on a file beside index.html (`cfg.main`):
  a comment doesn't say which file it is on.
- Each is on the artifact's version it was written on. The number comes
  with the page (`artifactVersion`; without one the link counts its own),
  and a comment sent for a version the link has left is refused
  (409 `changed`) and stays in its box. The page loads again when a version
  comes; what was being written, the place picked and the open thread are
  kept in `sessionStorage`; words whose sending was under way are dropped
  if they arrived (`settle`). Older versions' comments fold under Other
  versions.
- Bounds (live.js): 2,000 characters a comment, 1,000 comments a link and
  200 of one visitor's, 300 writes an hour an address, 80 characters of a
  place's label and 512 of its quote. What a visitor writes keeps no
  character that is drawn as nothing or turns the text around, tag
  characters and variation selectors that spell a word among them, unless
  it shapes the one before it (an emoji's look, a joiner in Persian):
  `HIDDEN` in `live.js`, `Shown` in `visitors.go` for a local link's and
  for what an older site kept, and once more in `visitorPrompt`, so the
  owner's agent reads what the owner did (`TestVisitorTextShowsAll`,
  `TestVisitorPromptHidesNothing`, "a comment keeps nothing hidden"). A
  comment the viewer posts themselves is kept the same way, since a page
  may write it for them (`CheckCommentText`, `TestCommentHidesNothing`). A
  visitor deletes their own; the
  owner deletes any, or all of one visitor's (`purge`). Whoever started a
  thread resolves it, or the owner.
- `list` answers `seq`, a count of all that was written, resolved or
  deleted, and `on`, whether the link takes comments now. A caller that
  gives the `seq` it has gets `same: true` and no threads when nothing
  changed, so the owner's magpie can ask often. Taking a link down with
  `?comments=<seq>` is refused (409) when one was written since, so none
  is deleted before it was copied.
- `node site/linkcomments.browser.mjs [screenshot-dir]` runs all of it in
  Chromium and WebKit. CI has no browsers for it.

What the owner's magpie does with them
([internal/artifact/visitors.go](../../internal/artifact/visitors.go),
`visitorComments` in
[artifacts_comments.go](../../internal/gateway/artifacts_comments.go),
"comments on the shared link" in shell.js):

- The viewer's bar has a button for it only when the site the page is
  shared on, or would be, says `pins` (`LinkInvite`, shell op
  `invite`); an older one has none, and is asked again in an hour. It
  names the host the page goes to before anything is uploaded. Inviting
  sends the newest version again even when the link shows it, since the
  pins are the runtime's, which goes into the page as it is shared.
- On the link are the visitors' threads and the owner's answers in them,
  and nothing else. The owner's own threads, from before the link or
  after, and the agents' answers in them are in no ask to the site; the
  card says so before anything is shared.
- They are kept in `visitors.json` beside `comments.json`, never in it.
  `comments.json` is what agents read: the threads of `artifact_comments`
  and `read_artifact`, what a run is given, what `watch` waits on. A
  visitor is a stranger, so none of their words go there, and nothing but
  visitors.go and drafts.go reads that file. A visitor's thread has no
  Send; the one agent it can be given to is below. `ListAll` puts both
  together for the viewer alone; the page hears of a visitor's thread its
  id, element path and point.
- They are asked for while the page is open and no longer
  (`FollowVisitors`, for as long as the shell's stream is), once a minute;
  a site that fails, 429 and 5xx included, is asked half as often each
  time, down to every 15 minutes, and a link that takes no comments every
  15 minutes too, since another of the owner's computers may have invited
  them. `Try again` asks at once.
- A failed read is said, over what was read last and when (`LinkState`);
  "No comments yet" is only for a link that was read.
- Answers, resolving and deleting go to the site first, and here once it
  took them. A link stopped or taken down elsewhere is found out by the
  next read or answer (`linkGone`, `link_closed`), and what was written
  stays, to be read, resolved and deleted here. A copy asked for before a
  write here is never put over it (`Rev`).
- Stopping the comments and stopping the sharing both copy them first.
  Sharing ends with `?comments=<seq>`, again after a 409, and stays up
  when they can't be copied, so the confirm can say they stay on this
  computer.
- A visitor's name is what they typed: the shell writes `Visitor` after
  it, and "You" only for what the site says is the owner's. The list's
  filters have one for visitors while it holds a comment of theirs. Text
  loses its control and direction characters, and a path that isn't one
  its anchor.
- [linktest](../../internal/artifact/linktest/linktest.go) is that site
  for tests, answering as shares.js and live.js do:
  `internal/artifact/visitors_test.go`,
  `internal/gateway/artifacts_link_comments_test.go`
  (`TestArtifactVisitorsWordsReachNoAgent`,
  `TestArtifactOwnCommentsStayOffTheLink`), and in both engines
  `internal/gui/tests/artifact-link-comments.test.cjs`.

A visitor's thread given to an agent
([artifacts_visitors.go](../../internal/gateway/artifacts_visitors.go),
[drafts.go](../../internal/artifact/drafts.go)). The words are a
stranger's, so the run is not `Send`'s:

- Only the viewer starts one, on this computer, from the thread's card,
  with the comments it was showing (`sendVisitor`). No agent, tool or
  site does.
- It is offered (`visitorOffer`) for Claude Code alone, 2.1.356 or later,
  which magpie set up and which asks with magpie's key, on a model no
  Claude subscription may serve (`onClaudePlan`: a group, a fallback or a
  remote magpie that may count as one). Where it isn't, the card says why
  in a line; answering, resolving and deleting are as they were. Not on
  Windows. The run is held to the last of these once more as it is routed
  (`heldFromVisitors`), so a change of settings in the middle of it ends
  it.
- The agent has an empty home and folder, none of the user's settings,
  and an environment made for it. Its tools are `read_file` and
  `edit_file`, on the page's text files as this run holds them in memory;
  what an endpoint runs isn't among them (`DraftFiles`). Anything else it
  reaches for ends the run (`errVisitorTool`).
- It reaches its model and its tools at `/v1/magpie/page-run/<secret>/`,
  which is there while the run is, for calls from this computer alone
  (`visitorRunOf`). The request that goes on to the model is made here
  (`visitorRun.ask`): the run's own prompt, the model's own words and
  calls, and the tools' answers as this run gave them. What else Claude
  Code wrote into it stays here. The run is in no session record; Usage
  has its calls.
- What it makes is a draft: edits kept with the thread in
  `visitors.json`, in no version, which neither runs nor is read by an
  agent. The viewer is shown what changes in each file's source (shell op
  `changes`; what doesn't show in a text or in a file's name is written
  out, and what is left out is the same in both) and uses it or discards
  it. `UseDraft` takes the sum of what was shown, so a draft that the page
  has moved on from is refused (`changed`), and there is no sum when a file
  changed too much to be shown.
- Used, it is a version with `Asked` set, and the link stays at the one it
  shows until the viewer puts it there (`Update link`, shell op
  `link-update` with the version shown). Until then nothing else moves the
  link on: `ShareLatest` answers `ErrHeld`, to the CLI and to agents too.
- What the agent said at the end is for the viewer, on the card. It isn't
  posted; an answer is the viewer's to write.
- Tests: `internal/gateway/artifacts_visitors_test.go`,
  `internal/artifact/drafts_test.go`, `TestClaudeWired` and the same GUI
  file.

### Live sharing

A shared page that declares `db`, `room` or `user` is served them on
usemagpie.ai, so its visitors use it together
([site/live.js](../../site/live.js),
[internal/artifact/share_data.go](../../internal/artifact/share_data.go)).

- `shareBody` sends the declaration of those three in meta's
  `capabilities`, and the owner's id (`viewerID`) as `owner`, so the
  owner's `data/users/<id>/` stay theirs there. A version that declares
  `db` sends the store whole as a `data` part (`DumpDocs`); the site
  takes it once, from the first version that declares `db` (the share's
  object is then `held`), and keeps its own after that, which visitors
  have been writing, through versions that drop `db` too. The share
  remembers that it held data (`Share.Data`).
- While shared, the data lives on the site: visitors read and write it
  there, under the page's rules. Rules the site can't read are refused
  at publish (400), and a share kept with some is its owner's alone
  (`CLOSED` in livedb.js), never open. Visitors sign in on the link's page
  (level `interact`); one not signed in views (`view`). A visitor who
  gives only a name is a guest (`guest: true`), known by the key their
  browser keeps. One who signs in by an emailed code is not
  (`guest: false`) and has one id on every device (see below).
  The wrapper hands the frame a session (`hello`, then the token and
  the viewer), and the frame's store calls and room go to
  `/api/shares/<id>/rt/…`. The wrapper opens the frame with a random
  key in its hash (`#magpie-share=`), which the runtime takes off the
  address before the page runs and says in `hello`, with a
  MessagePort it made. The wrapper sends only on that port, so only
  that document hears it, even after a link in the frame loads another
  page there; a document that says another key gets nothing, and the
  frame is opened again at a new key. A new token comes ten minutes
  before the old one ends, on a new socket.
- Bounds: a share's object takes 1,000 sockets, 20 of one signed-in
  viewer; joins, leaves, emits and presence share a page's 40 a second;
  a message is 64 KiB of UTF-8. Sign-ins and shares are counted apart,
  30 an hour from one address each. Taking a share down ends its
  object's data and the owners' keys and codes.
- Email sign-in (`/api/visitors/email`, then `/email/verify`) is on
  when the worker has the `EMAIL` binding (Cloudflare Email Service,
  sent from noreply@usemagpie.ai); the session says it (`mail`), and
  the wrapper shows the address field only then. An account is a
  `visitors` row; `identities` maps (provider, subject) to it, so
  another provider (GitHub, WeChat) is another row on the same
  account. Email's subject is a hash of the lowercased address, which
  is never kept, nor shown to the page (it sees id and name). A code
  is six digits, kept as an HMAC under `LIVE_KEY` with a random
  challenge the browser holds; it ends after ten minutes, five wrong
  tries, a newer code for the address, or its use. Each device gets
  its own key (`visitor_keys`); `DELETE /api/visitors/me` ends that
  one. A guest who signs in to an address with no account yet carries
  their id over, so what they wrote stays theirs; an address that has
  an account gets that one. Whether an address has an account is
  never said before its code is right: a new account's missing name is
  answered only then, and the code is kept for the try with one.
  Codes are held to 5 an hour per address
  and 20 an hour per network address, checks to 60 an hour.
  site/live.test.mjs covers it; site/signin.browser.mjs drives the
  sheet in Chromium and WebKit, in each language, by hand.
- `Unshare` takes the data back first, when a version declared `db`:
  `GET /api/shares/<id>/data` (the share's token, `{held, docs}`) and
  `RestoreDocs`, which replaces the store whole,
  each document at its version and time, all or none. A read that fails,
  or data the store won't take, keeps the page shared and says why, so
  nothing the visitors wrote is lost. A 404 is a link taken down: there
  is nothing to take, and so is `held: false`. `Delete` doesn't take it
  back.
- The owner opens the shared page as its owner from Work › Artifacts'
  "Open shared page" or `magpie artifacts open-shared` (`OwnerLink`):
  `POST /api/shares/<id>/owner` gives a one-time code in the link's
  hash, which the link's page trades for an owner key its browser
  keeps.

### On the local network

GeorgeGogoC on X asked to show a page to colleagues without putting it on
a public site. The share sheet in Work › Artifacts, the viewer's invite
menu and `magpie artifacts share <id> --lan` share one on the local
network: a guest there opens it from this computer, reads the comments and
writes one, and nothing goes to usemagpie.ai. Either place has its own
link and its own stop; stopping one leaves the other.
[lan.go](../../internal/artifact/lan.go) holds which pages are shared,
[lanserve.go](../../internal/artifact/lanserve.go) serves them and
[lancomments.go](../../internal/artifact/lancomments.go) takes the
comments.

The listener:

- It is apart from the gateway's, with a port of its own (3428, or the next
  free one), open only while a page is shared, at this computer's private IPv4
  addresses only (`pickLAN`), on a network a page was shared on: never
  loopback, nor all of them at once, nor a public or link-local one,
  Tailscale's, or a bridge to this computer's own containers and virtual
  machines. A VPN that gives this computer a private address is a network like
  another. The gateway's own "Share on local network" switch has no part in it.
  `KeepLAN` runs it in the magpie whose gateway serves. Any process's change to
  a page's lan.json counts from the next request, as each request reads it, and
  opens or closes the port within `lanTick`.
- `lanAllowed` judges a request by the connection it came on: to an
  address the pages are served at, from a private address or this computer,
  with a `Host` that is that address and port (a page that points its own
  name here is refused), no header a proxy or tunnel adds, and no `Origin`
  but the view's own (`null` too for a page's files, which the sandboxed page
  reads). A write must have the view's `Origin` and be JSON.
- It knows `/<token>/` (the view), `/<token>/now`, `/<token>/comments`,
  `/<token>/name`, `/p/<key>/<version>/…` (the page and its files) and
  `/_blob/<id>` (its assets). Everything else, a page no longer shared and a
  request that isn't allowed get one and the same 404, and the connection is
  closed. It takes no gateway key, no cookie but its own, and does nothing on
  their word.
- At most 256 connections, 32 from one computer. A view asks `now` every few
  seconds instead of holding a stream open. What is made ready in memory, a
  page's text or the comments, is limited in size (`MaxPage`), made once for
  everyone who asks meanwhile
  ([lantexts.go](../../internal/artifact/lantexts.go)) and sent within one
  deadline that goes by its size (`lanAnswerIn`). While there is no room for
  one more, a request waits its turn and then gets a 503.

The link:

- `http://<address>:<port>/<token>/`: 160 random bits, new each time the
  page is shared, and neither the artifact's id nor its page token. It is
  plain http, so someone who can read the network's traffic reads the page.
  Every answer has `Referrer-Policy: no-referrer` and `Cache-Control:
  no-store`, and nothing logs the token: not the server's own errors, a
  trace or a usage row. The page itself is given a key made from it, which
  opens the page's files and can't comment.
- A page is shared on the networks this computer is on at that moment
  (`LANShare.Nets`, each a range of addresses such as 192.168.1.0/24), and
  is opened on those alone. On another network the link is shown no more
  (`LANState.Away`): the sheet and the invite menu say so, and "Share on
  this network" shares the page there with a new link. Back on its network
  the old link opens again by itself. A different network with the same range
  of addresses counts as the same one.
- The link follows this computer's address there: it is built as it is shown.
  With several networks there is a link for each, the one the internet is
  reached by first. When another program has taken the port the link was
  sent with, the next free one is used and the user is told the old link
  doesn't open (`LANState.Was`). A container, or a computer with no private
  address, can't share so, and says why (`LANCant`).
- It shows the newest version, as the site's does; one that a guest's
  comment asked an agent for waits for the user's "Update link", its title
  too.

What a guest gets:

- The page in a sandboxed frame of its own origin, its files, its assets and
  the bundled libraries its text names. The page's server code, an endpoint's
  handler or a server's reducers, is never served (`serverCode`). `comments`
  is the one capability that works; `db`, `mcp`, `files`, `sample`, `room`,
  `call`, `endpoints` and the rest are null as in a copy on usemagpie.ai, and
  the view says the page does more on its owner's computer. No other artifact,
  list, setting, path or name of the owner or the computer is told: a stopped
  page and one that never was look the same.
- To write a comment a guest gives a name, kept in a cookie the listener
  signs (`magpie-lan-guest`, HttpOnly, SameSite=Strict, the link's path).
  The comments are the site's visitors' (`visitors.json`, under the link's
  own id), so the owner sees them marked 「访客」/Visitor, and an agent gets
  them as a stranger's words ([Comments on a link](#comments-on-a-link)).
  A guest changes only their own. Text is at most 2,000 characters, a name
  40, a page 1,000 comments, a guest 200, one address 500 (a family's or an
  office's behind one router together; `visitors.json` keeps a mark of the
  address, not the address), and one computer writes 300 an hour.

Stopping:

- `UnshareLAN` removes the page's lan.json: from its next request a view
  gets the 404 and shows nothing more, and an answer under way is cut within
  `lanRecheck`. With nothing shared the port answers that alone for
  `lanLast`, so an open view hears it, then every connection is closed and
  the port with them. The page on this computer, and what guests wrote, stay.
- An answer looks whether its page is still shared before its first byte
  too: it was found by the link and is read by the page's id, which another
  computer's page may have got in between.
- Sync sends nothing of lan.json, and the file names the computer it was
  written on (`Computer`), so a config folder copied to another shares
  nothing there. After a restart a page is shared again only if it was left
  so.

macOS and Windows may ask before others can reach the port. The sheet says
so in one line, there only.

## Viewer Shell Controls, Work › Artifacts Organization & Offline Libraries

- **Viewer Shell management API (`POST /a/<ref>/_api/shell`)**:
  authenticated solely by `ShellToken` (never reachable with a page
  token). Supports `source` (inspect all files in the shown version),
  `export` (`html` or `zip` archive via `archive/zip`), `meta` (rename,
  pin, archive, folder), `duplicate`, `stats` (`ArtifactStats`:
  versions/db/assets footprint), `clear` (`db` or `assets`), and
  `delete`.
- **Viewer Shell UI (`shell.js`, `shell.css`)**:
  - Floating toolbar `More` (`⋯`) menu: per-artifact theme switcher
    (`System` / `Light` / `Dark`, mirrored onto shell `data-theme` and
    forwarded to the iframe via `{type: "theme"}`), responsive viewport
    width preview (`Full` / `1280px` / `700px` / `400px`), Source viewer
    drawer with file tabs and Copy, Find in page (`Cmd/Ctrl+F`, bridged
    to `runtime.js` text-node `<mark>` highlighting), Export HTML / ZIP,
    Print, Rename, Duplicate, Permissions & storage dialog (with live DB
    and Assets storage stats + Clear buttons; as wide as its words need,
    300 to 410px, and each of them on one line in every language:
    `artifact-perms-layout.test.cjs`), and Delete.
  - Comment enhancements: drag-box area comments (`>= 12px` pointer drag
    in comment mode produces `{path, x, y, w, h}` validated in
    `CheckAnchor`), voice dictation button in comment composer when
    browser `SpeechRecognition` is available, comments drawer author
    (`All` / `You` / `Agents`) and text filters, Copy comment deep-link
    (`#comment=<threadId>`), and automatic deep-link opening on load, on
    a version the thread is on.
  - Live `room` Follow Me bar: when peers are online in a `room`
    declaring `followView: true`, `room.followControls()` resolves
    `"host"` inside the viewer shell and a top bar lets viewers follow
    or stop following peers.
- **Work › Artifacts GUI & CLI parity (`internal/gui/artifacts.go`,
  `internal/gui/assets/plugins/library/artifacts.js`,
  `internal/cli/artifacts_cli.go`)**:
  - `GET /api/artifacts` includes `pinned`, `folder`, `archived`,
    `icon`, and storage stats (`dbDocs`, `dbBytes`, `assetFiles`,
    `assetBytes`, `totalBytes`).
  - `POST /api/artifacts/meta`, `POST /api/artifacts/duplicate`, and
    `POST /api/artifacts/clear` are matched by `magpie artifacts
    pin|unpin|rename|folder|archive|unarchive|duplicate|clear`.
  - Work › Artifacts supports filter chips (`All`, `Pinned`, `Shared`,
    `Archived`, plus dynamic folder pills), pinned-first sorting, row
    management dialogs (Rename, Move to folder, Storage & data), and a
    reopenable onboarding Guide toggle.
- **Offline bundled libraries (`GET /a/_libs/{name}`,
  `internal/artifact/libs.go`)**:
  - Serves the upstream builds of Chart.js, Grid.js, Mermaid, Pele and
    Marked (`chart.js`, `grid.js`, `mermaid.js`, `pele.js`, `marked.js`, kept
    gzipped), web fonts, and `manifest.json` with CORS and `nosniff`, plus optional local
    disk overrides placed in `~/.magpie/artifacts/_libs/`.
  - `marked.js` is served with `internal/artifact/marked_safe.js` after it.
    Marked itself passes raw HTML and `javascript:` links through and leaves
    an image's alt text unescaped, and what a page renders is often another
    viewer's or a model's text, which would run with the page's grants. The
    guard writes raw HTML as text (bare tags such as `<br>` aside) and drops
    such links, in every `Renderer` and `Marked` a page makes. A page's own
    renderer method answers for itself, and so does a `marked.js` in `_libs/`.
  - `pele.js` is [Pele](https://github.com/obsidianmd/pele)'s
    `dist/pele.global.js` as published: a second renderer of Mermaid's
    diagram text, beside `mermaid.js`, which draws an SVG string at once
    (`pele.render(text).svg`). It writes no script, handler or HTML from a
    diagram and drops `javascript:`, `data:` and `vbscript:` links by itself
    (`internal/gui/tests/artifact-pele.test.cjs`), so it has no guard of
    magpie's. A diagram's `img:` may ask for an http(s) picture unless the
    page passes `images: false`. It declares its global with a top-level
    `var`, so an import of that name is compiled to `var`, not `const`
    (`offlineImportWord`).
  - Three.js is there twice, since r188 draws some things differently and a
    page keeps the one it was made with. `three.js`, `esm-three.mjs` and
    `importmap.json` are r170 for good: older pages name them, in a tag or in
    the import map stored in the page. New pages name `three-188.js` and
    `esm-three-188.mjs`, by the guide or by the page `WrapStandaloneJSX`
    writes for a component, and `importmap-three-188.json` is their map. A
    component published over a page that has r170 keeps r170 until its author
    changes the address, in the page or as a comment in the component
    (`// /a/_libs/three-188.js`). A `three.js` of the user's own in `_libs/`
    is served at both addresses, unless there is a `three-188.js` beside it.
  - Both shims export every name their library has
    (`internal/artifact/three_names.go`): a name a module lacks is a syntax
    error, and a page's own OrbitControls or GLTFLoader module imports dozens.
  - It is guarded as an artifact's files are: this computer's browser at
    its own name, or one elsewhere while magpie is on the network, and
    served under the page's sandbox CSP, so a file opened in its own tab
    runs nothing at the gateway's origin. The manifest lists the local
    files only to a program on this computer (no `Origin`), since any
    website's sandboxed frame reads what an artifact's page does.

## Sharing Collaboration, ACL, Remix & Artifact Types Ecosystem (Phase 6)

- **Fine-grained sharing ACL & invites (`site/live.js`, `site/shares.js`)**:
  - Shares keep `access` (`"anyone"` or `"invited"`) and `default_role`
    (`"view"`, `"comment"`, `"interact"`, `"edit"`, `"admin"`).
  - `GET/PATCH /api/shares/<id>/access` manages per-visitor or hashed-email
    ACL entries (`share_acl`), `POST/DELETE /api/shares/<id>/links` mints
    one-time or bounded-use expiring invite links (`share_links`, redeemed
    atomically via `#invite=<token>` in `POST /api/shares/<id>/session`),
    and `POST /api/shares/<id>/requests` + `/requests/<reqId>` lets viewers
    request access and owners approve/deny. A visitor has one request at a
    share, an address makes 20 an hour, and a share keeps the newest 500.
  - An invited share is shown only to who its session lets in. The link
    page and `og.svg` say "Shared page" and nothing of the title,
    description or files; the frame is empty until `POST
    /api/shares/<id>/session` answers `{title, content}`. `content` is
    `https://a.magpieusercontent.com/<id>/<version>-<key>/`: the key is an HMAC
    (`LIVE_KEY`) of the share, the version and its `epoch`, and the content
    host answers 404 without it. Without `LIVE` or `LIVE_KEY` an invited
    share shows nothing. An uploaded asset stays at `/_blob/<id>`: its
    random id, named only in the page's own files and data, is what opens
    it.
  - `shares.epoch` goes up with the change (in its batch, or right after a
    link's deletion) whenever access is taken away: anyone to invited, a lower default role, an ACL entry
    lowered or removed, a used invite link deleted. Session tokens carry
    the epoch (`k`), so those and the content addresses given before stop
    working at once, and the open pages reload (socket code 4000). A page
    already loaded that has no socket open keeps what it has downloaded.
  - Redeeming an invite link, or approving a request, never lowers a role
    the visitor has; only the owner's own `PATCH` does.
  - Shared live collaboration adds `POST /api/shares/<id>/rt/comments`
    (`share_comments` in `ShareLive` SQLite with real-time `{t: "comments"}`
    WebSocket broadcast; 1000 a share, 300 written an hour from one
    address; only where the owner asked for them, see Comments on a link), Follow Me peer toggles on `.peers`, a **Remix**
    button backed by `GET /api/shares/<id>/bundle` (120 an hour from one
    address; an invited share's needs its token or an invite link in
    `X-Magpie-Invite`, one of whose uses it spends), an inline pure-SVG **QR**
    modal, and rich OpenGraph social preview cards at `GET /a/<id>/og.svg`
    (with `og:image`, `og:type`, `og:url`, `twitter:card`).
- **Self-hosted sharing server & Remix import (`internal/artifact/share.go`,
  `internal/gui/artifacts.go`, `internal/cli/artifacts_cli.go`,
  `internal/gateway/artifacts_mcp.go`)**:
  - `SetShareSite` / `ConfiguredShareSite` persists a custom sharing base
    URL in `<artifacts>/share_site.json` (`MAGPIE_SHARE_SITE` env takes
    precedence, empty resets to `https://usemagpie.ai`), exposed via
    `POST /api/artifacts/share-site` and `magpie artifacts share-site`.
  - `ImportShared` downloads `/api/shares/<id>/bundle` (supporting
    `#invite=<token>`) and imports it as a fresh local artifact (`POST
    /api/artifacts/import`, `magpie artifacts import`, and `share_artifact`
    `action: "import"`). The page is a stranger's, so it keeps only
    `SharedCaps`, whatever the site says it declares: no `files`, `mcp`,
    `sample`, `call` or `desktop`. Its server code isn't in the bundle; an
    import of a page that had some says that it stays with its author
    (`CodeStayed`).
  - `GetShareAccess`, `SetShareAccess`, and `CreateShareInviteLink` expose
    ACL & one-time invite link management via `POST /api/artifacts/share-access`,
    `magpie artifacts share-access`, and `share_artifact`.
- **Artifact Types Ecosystem (`internal/artifact/types.go`,
  `internal/artifact/templates/*.html`, `internal/artifact/guide.go`)**:
  - Eight built-in starter studios matching Claude Artifacts' type
    ecosystem: `docs`, `slides`, `motion`, `design`, `sheets`, `data`,
    `whiteboard`, and `3d` — each with recommended capabilities, real upstream gzip-embedded
    offline libraries (`React 18.3.1`, `ReactDOM 18.3.1`, `Sucrase 3.35.0` JSX/TSX
    compiler + `<script type="text/tsx">` runner + `LucideReact` proxy,
    `Twind 1.0.8` Tailwind CSS v3, `Lucide 0.469.0`, `D3 7.9.0`, `Three.js r188` and `r170`,
    `KaTeX 0.16.21`, `Chart.js 4.5.0`, `Grid.js 5.0.2 + CSS`, `Mermaid 11.17.2`,
    `Pele 1.13.0`, `Marked 15.0.12`) and SIL OFL fonts (`Inter`, `DM Sans`, `Space Grotesk`),
    design conventions, and working zero-CDN interactive starter studios.
    `internal/artifact/libvulns.mjs` asks OSV each day whether one of them has a
    published advisory (`.github/workflows/vuln.yml`), and the same of the
    plugins' Bun and the Docker image's uv and Node.
  - Server-side `.jsx`/`.tsx`/`.ts` transpilation (`internal/artifact/jsx.go`,
    powered by embedded Sucrase inside in-process `moejs` with SHA-256 caching)
    compiles supporting `.jsx`/`.tsx`/`.ts` files on serve and auto-wraps
    standalone React `.jsx`/`.tsx` `file_path` publishes into offline React +
    Tailwind + Lucide HTML apps.
    A page, a stranger's imported one too, may ask for any number of these at
    once, so two compile at a time (`jsxTurns`; the rest wait, at most 15 s),
    a compile ends with its request, a source is at most 2 MiB (413; `?raw=1`
    has the file itself), and what is kept is at most 32 MiB of code, with
    the sources that don't compile. A `.ts` that isn't text is a video's
    segment and is served as it is (`serveCompiledScript`). A component's
    text never ends the inline script it is wrapped in.
  - Exposed through `artifact_guide` (`type` / `capabilities: ["types"]`),
    `publish_artifact` (`type`), `POST /api/artifacts/new`, `magpie
    artifacts types` / `magpie artifacts new <type> [title]`, and Work ›
    Artifacts' "New from template" picker.

## Deep-Parity Capabilities (Phases 7–12)

- **Native `desktop` OS APIs & Cross-Platform PTY (`internal/gateway/artifacts_desktop*.go`,
  `internal/gui/artifact_desktop*.go`)**:
  - Real Unix PTY allocation (`/dev/ptmx` via `golang.org/x/sys/unix` with
    `TIOCSWINSZ` resize) and native Windows ConPTY (`CreatePseudoConsole` +
    `ResizePseudoConsole` + kill-on-close Job Object via `golang.org/x/sys/windows`;
    the program is found and its arguments quoted by `proc`, so one put beside
    magpie.exe or in its current folder isn't run),
    argv/env-only native OS notifications, native file dialogs (`desktop.dialog`:
    `showOpenDialog`/`showSaveDialog`, App tier; a `defaultPath` that would
    have the dialog go to another computer as it opens is left out on Windows,
    `winDialogPath`, and read as a file's name in the home folder on Linux,
    `linuxDialogPath`) and clipboard (`desktop.clipboard`:
    `writeText` Default tier, `readText`/`clear`/`readImage` App tier; below
    Full the shell lets a page write only on the viewer's click, and read only
    on one and with paste's grant, `desktopClipboard` in `shell.js`),
    macOS AppKit/Carbon + Windows Win32 (`SetLayeredWindowAttributes`,
    `RegisterHotKey`/`WM_HOTKEY` loop, `TrackPopupMenuEx`, `FlashWindowEx`) +
    Linux D-Bus Unity badge/`xdotool`/`zenity` native host bridges, and tier-downgrade cleanup.
    A page changes its own window only, by that window's handle (on Linux
    through GTK: `artifact_desktop_gtk3.go`, `artifact_desktop_gtk4.go`),
    never the window in use, which may be another app's or hold a question of
    magpie's. On Windows its icon goes on the window in use only when that is
    magpie's (`ownFrontWindow`), and a window on every workspace, topmost
    there, comes down with the rest while the viewer is asked
    (`wailsArtifactWindow.Hold`). No page's window is under 5% opaque
    (`artifactOpacity`).
- **Shared Viewer Shell Parity, Shared `sample` & GUI Access Manager
  (`site/shares.js`, `site/live.js`, `internal/artifact/share.go`,
  `internal/gui/artifacts.go`, `plugins/library/artifacts.js`)**:
  - Live shared pages include a compact `⋯` header menu (Theme Auto/Dark/Light
    synced into iframe `data-theme`, Viewport Width switcher, multi-file Source
    viewer + Download HTML + Print, Owner Share Access Manager authenticated by
    `X-Owner-Key`) and Remix modal (`magpie://` deep link + Copy CLI + Download),
    keeping static shares zero-script.
  - `POST /api/shares/<id>/rt/sample` enables shared-page AI sampling (NDJSON,
    `interact`+ role gate, 20/hr rate limit) when `SHARE_SAMPLE_URL` and
    `SHARE_SAMPLE_KEY` are configured; `POST /api/shares/<id>/rt/reads` serves
    read-only cross-share DB lookups (`get`/`query`) against public sibling shares,
    read as anyone with the other share's link: never as the visitor, whose id is
    the same on every share, so what they keep there for themselves
    (`data/users/<id>`, a `{self}` rule) stays on that share;
    `GET /api/oembed?url=...` and `?embed=1` enable rich external embeds for
    public shares while setting `frame-ancestors 'none'` on invited shares.
  - Work › Artifacts includes a full "Manage access…" dialog (`DecideShareRequest`,
    `RevokeShareInviteLink`) in all 6 languages.
- **`endpoints` In-Process `moejs` Sandbox (`eventloop` + `webapi` + `env.json`) & `server` OT / Sub-modules
  (`internal/artifact/endpoints.go`, `endpoints_webapi.go`, `endpoints_env.go`, `server_sync.go`, `runtime.js`,
  `site/live.js`)**:
  - `_endpoints.js` and `run_script` execute strictly inside Magpie's
    in-process `moejs` engine (`moejs/eventloop` + `moejs/webapi`, zero host
    Node/Bun runtime or module imports), exposing `db`, per-artifact secrets
    `ctx.env` (`<artifact>/env.json` mode `0600`), timers (`setTimeout`/`setInterval`),
    Web Crypto (`crypto.randomUUID`/`getRandomValues`/`subtle.digest` & HMAC
    `sign`/`verify`), `URL`/`URLSearchParams`/`TextEncoder`/`TextDecoder`/`atob`/`btoa`,
    and SSRF-safe `fetch` restricted strictly to declared `capabilities.network.origins`
    and public addresses: `internal/netguard`'s rule, as for the gateway's
    image downloads, so an IPv4 address inside an IPv6 one (NAT64, 6to4,
    Teredo) is refused too. A fake-IP resolver's answer (Clash's TUN) is
    dialled; the same address written in the URL is not. Each redirect is
    judged again. An `env.json` that can't be read fails the call.
    A page's own publish can't add, change or remove any file the endpoints
    may run (`endpointHandlers`: `entry`, then the usual names), declared or
    not: it would read `ctx.env` through it. Nor its server's reducers
    (`mayRun`, `pageMayWrite`, `ErrAgentsFile`, `not_granted`). An agent's
    publish can.
  - `server` supports `baseSeq` Operational Transformation for concurrent text
    splices (local + Cloudflare ShareLive), plus `server.lazy`, `server.digest`,
    `server.capture`, and `server.follow`. Shared `rt/endpoints` adds query
    filtering/sorting/pagination and OpenAPI `requestBody` schema validation.
- **Full-Duplex Realtime WebSocket Voice (`internal/gateway/artifacts_call_ws.go`,
  `internal/artifact/shell.js`, `internal/artifact/runtime.js`)**:
  - `GET /a/{ref}/_api/call/ws` (ShellToken-gated, classified under `keyModelRoutes`)
    turns the shell's PCM16 audio (24 kHz, or the start answer's `micRate`: 16
    kHz for DashScope; preferring `AudioWorkletNode` with
    `ScriptProcessorNode` fallback), continuous `call.share` screen/camera/canvas
    JPEG frame streaming (1 fps deduplicated), `holdTurn`/`endTurn` VAD toggling,
    text and barge-in into the events of OpenAI/Qwen/OpenRouter Realtime
    or Gemini Live `BidiGenerateContent`; a call with no such model is
    `mode: "pipeline"`. One OpenAI has ended is passed over from its last
    day (`ModelEnded`), but never when the page named it.
    `TestCallVoicePassesOverAnEndedModel`.
  - It dials no provider itself. `callUpstream` opens the session at this
    gateway's own `/v1/realtime`, in process, so a page's voice is
    [a Realtime session](gateway-routing.md#a-realtime-session) like any
    client's: models and providers turned off (`callRealtimeTarget` offers
    none of them either), account rests, the provider's proxy and rate limit,
    the usage ledger, and privacy masking that fails closed. Gemini Live is
    known by `geminiLive(ctx)`, which only a call sets: its frames are masked
    too, all but one that is microphone audio and nothing else (`liveAudio`),
    and a Google sign-in isn't sent there (`geminiLiveURL`).
    `TestCallVoiceMasked`, `TestCallVoiceModelOff`, `TestCallVoiceUsage`.
  - A session is asked for in OpenAI's current Realtime API: no `OpenAI-Beta`
    header, `session.type: "realtime"`, `audio.input` / `audio.output`, the
    viewer's words written down by `gpt-transcribe`. OpenAI closes one that
    asks for the beta (`beta_api_shape_disabled`), so `currentAPI` says yes for
    its host, for a relay's GPT model, for Azure (which keeps `whisper-1`) and
    for OpenRouter, where only a model that takes a transcript or OpenAI's
    voices is asked for them. Any other vendor's model keeps the beta's flat
    shape, DashScope's in a form of its own (`dashScope`, its Qwen models
    through another magpie too): `pcm`, a tool inside `function`, no voice of
    OpenAI's, and `qwen3-asr-flash-realtime` for Qwen-Omni, while Qwen-Audio
    writes the words down unasked. That is by its documentation, not tried
    with a key (#11296). Events are read under both names. A voice is sent
    once, and not after the model has spoken: OpenAI refuses the whole update
    for it, so a `setVoice` then waits for the next call.
    `TestCallVoiceOpenAICurrentAPI`, `TestCallVoiceSettingsOnceItSpoke`,
    `TestCallVoiceOtherVendors`, `TestCallVoiceCurrentAPI`,
    `TestCallVoiceSessions`.
  - A page's turn (text, a tool's result, `commit`) counts in the 60 AI calls
    a minute an artifact may make (`artifactSamples`); frames and notes have
    limits of their own, and each message a size (`callBridge.refused`,
    `TestCallVoiceTurnsAreCounted`, `TestCallVoiceSizes`). The viewer's own
    speech is not counted: the vendor's turn detection answers it.
  - One socket a call (a second is a 409). It ends with the call, the page's
    deletion, the gateway, and after an hour (`artifactCallMost`,
    `TestCallVoiceEnds`). A vendor's error reaches the page as a plain
    sentence and its code, since its own words can name the account
    (`TestCallVoiceErrorNamesNoAccount`).
  - When the socket closes before the call ends (a refusal, the hour, a lost
    connection), the call goes on in typed turns, `POST /call`, and the page
    gets `switch` with `mode: "pipeline"`, and why (`code`, `message`). So it
    does when the socket was never let in. `stopCallMic` lets the microphone
    go, since nothing hears it then, one allowed too late included. What was
    typed or noted over the socket and not answered yet (`callSess.asked`) is
    asked there again, in order, with the last frame shared
    (`artifact-call-dropped.test.cjs`):
    - An answer that had begun counts as one: what was typed before it isn't
      asked again.
    - Each is asked again once. One that fails ends it, and the page's
      `onError` says why.
    - Nothing is asked again after the viewer hung up or stopped the answer,
      nor what magpie wouldn't send (`not_granted`).
    - It is an ordinary turn, with the viewer's token, the minute's count and
      the provider's budget (`TestCallVoiceGoesOnInTurns`).

    The spoken part of the call, and its history, aren't carried over.
  - A viewer who isn't heard reads why over the bar, and the bar goes on
    saying so (`callDeaf`): the voice that went or never came, or the
    microphone (refused by the browser, missing, in use, unplugged), which the
    page is told of in `onError` while the model's voice goes on. Unmute tries
    the microphone again, and once it opens the bar is as before. The
    viewer's own "Don't allow" is no fault, and says nothing. The vendor's own
    errors go to the page alone, unless one was its last word or cost an
    answer (`unanswered`).
  - The server tells who ended it: `not_granted` only when Magpie held a
    frame back (`realtimeSession.heldBack`), since a vendor closes with 1008
    too; a vendor's own end, when it said no error first, points to Usage
    (`TestCallVoiceSaysWhoEndedIt`). A `response.done` that failed comes with
    no error event, so its code is sent as one (`callVendorError`,
    `TestCallVoiceSaysAReplyFailed`).
- **Runtime Edge APIs, `artifact_repl` & Real-Visit Telemetry
  (`internal/artifact/runtime.js`, `shell.js`, `comments_watch.go`,
  `internal/gateway/artifacts_{self,pagemcp_artifact,telemetry,repl_mcp,check_mcp}.go`)**:
  - `artifact.edit({edits})` surgical self-patching, block-level
    `<artifact-sync id="...">` diffing in `artifact.sync(fn)` for
    `kind: "live_doc"`, `db` IndexedDB-backed offline write queue
    (`db.pendingCount()` / `db.flush()` + auto-replay on `online`),
    `db.onSnapshot` >50/sec storm detection & throttling, `mcp.artifactServers`
    (`kind: "artifact"` exposing another artifact's `endpoints` as MCP tools),
    MCP `resources` & `prompts` primitives (`listResources`/`readResource`/
    `listPrompts`/`getPrompt` via `HubPrimitives`) with `auth_required` OAuth
    sign-in hints, and per-tool MCP approval (`Always allow <tool>`); what a grant covers is
    under [MCP](#mcp).
    A tool of an artifact server runs its own endpoint only: a path parameter
    that holds a separator, or makes a path written out for another endpoint,
    is refused before the handler (`artifact.EndpointPath`,
    `TestArtifactServerToolStaysOnItsEndpoint`), and a path two templates fit
    is the one written out furthest (`matchEndpoint`).
  - Non-always-loaded `artifact_repl` MCP tool (`eval`, `query`, `click`,
    `type`, `state`, `close`) backed by a bounded stateful CDP browser session
    pool (up to 4 browsers, the ones being started included; version-bump
    invalidation, `reset: true`) running against live read-only DB, `/_blob/`
    assets, and `/a/_libs/*`. A session closes by itself once it is unused for
    5m, and all of them with the gateway. Each expression runs in the
    artifact's own document or not at all: an agent away has this tool too,
    and one expression can send the page to an address only this computer
    reaches. The browser is spoken to over a pipe
    ([artifacts_browser.go](../../internal/gateway/artifacts_browser.go)), so
    no other account of the computer can drive it and it ends when magpie
    does;
    persistent `artifact_comments` `unwatch`/`resume_replies`; real-visit error
    telemetry (`POST /a/{ref}/_api/telemetry`) surfaced in `artifact_check`;
    and `publish_artifact` `force`/`overwrite_unread`.
  - Phases 18–22 full parity wave:
    - Share offline packaging (`share.go`): transitively bundles referenced
      `/a/_libs/*` assets (including `fonts.css` -> `*.woff2`, and the script
      each `esm-*.mjs` shim the page imports loads) into `_libs/*`
      with path-depth-aware relative URL rewriting, pre-compiles supporting
      `.jsx`/`.tsx`/`.ts` files before upload, and forwards opt-in
      `sample: {shared: true}` and public 16-char share IDs in `reads.sources`
      (`SharedCaps` for `ImportShared` stays unchanged).
    - Viewer Shell inspection tools (`artifacts_shell_api.go`, `shell.js`,
      `runtime.js`): Trace Inspector (`trace-inspect` toggling
      `data-inspecting` + floating provenance card), ShellToken-gated version
      diff drawer (`op: "diff"` reusing `diffRows`), and graphical DB document
      browser (`db_browse`/`db_put`/`db_delete`).
    - DB transactions, batches & operators (`db.go`, `artifacts_api.go`,
      `site/livedb.js`, `runtime.js`): `FieldValue` sentinels (`increment`,
      `arrayUnion`, `arrayRemove`, `serverTimestamp`, `deleteField`), atomic
      `batch`, optimistic `commit_tx` (`409 aborted` with auto-retry in
      `db.runTransaction`), `count()`, and `startAfter` cursor pagination
      (non-enumerable extensions preserving 0.2.110 `Object.keys(db)`).
    - Cross-platform desktop bridge & persistent OS installer
      (`artifact_desktop_windows.go`, `artifact_desktop_linux.go`,
      `artifacts_desktop_install.go`): Win32 all-workspaces, `WM_NCHITTEST`
      drag/no-drag regions, PNG->ICO `WM_SETICON`; Linux X11 `wmctrl`/`xprop`/
      `xdotool` + XDG Desktop Portal `GlobalShortcuts`; persistent
      `desktop_install.json` + user-space OS app launchers (`.app`/`.desktop`/
      `.url`) with `desktop.install.uninstall()`.
    - Offline frontend libs & advanced endpoints (`libs.go`, `jsx.go`,
      `endpoints.go`, `endpoints_schedule.go`, `artifacts_endpoints_mcp.go`):
      offline `recharts.js`, `papaparse.js`, `lodash.js`, `/a/_libs/importmap*.json`,
      and virtual `/a/_libs/esm-*.mjs` shims; endpoints binary (`isBase64`/
      `bodyBase64`), SSE (`chunks` -> `ReadableStream`), `FormData` uploads,
      and declarative `endpoints.schedules` (`list_schedules`/`run_schedule`).
  - **Phase 23** (`endpoints_schedule.go`, `gateway.go`, `types.go`,
    `templates/motion.html`, `runtime.js`, `shell.js`, `artifacts_call.go`,
    `artifacts_call_ws.go`, `site/live.js`, `artifact_desktop_gtk3.go`,
    `artifact_desktop_gtk4.go`, `artifact_desktop_helpers.go`):
      gateway background `KeepEndpointSchedules` ticker loop: each schedule's
      last run is kept in `endpoint_schedules_last.json`, apart from the
      50-entry log, and written down before it runs; one whose last run can't
      be read or written waits. `ImportShared` drops a shared page's
      `schedules`: nothing of a stranger's page runs with it unopened;
      `motion` starter studio (no starter puts a db value into HTML); `embed.picture()` lazy inert previews + full
      `embed.render()` handle (`takes`, `chip`, `zooms`, `onKey`, `over_cap`,
      `render_artifact` target, input propagation); `ui.comment` `set({avoid})`;
      `call.onClosing` warning & time-limit expiry; share-scoped
      `user.search(q, {familiar})` (`rt/search`: the owner and the caller;
      the people given access, for a caller who is one of them, the owner or
      the owner's agent; never who only asked for access, nor an invited
      address); Linux GTK3/GTK4 native
      drag regions & dock icon support.

## Verification

```sh
go test -tags nogui ./internal/artifact   # TestLAN* hold what the local network's listener refuses, serves and stops
go test -tags nogui ./internal/gateway -run 'TestArtifact|TestAssets|TestSample|TestSendAgentOf|TestHubTellsArtifacts|TestHubNamelessClient'   # TestArtifactPage* hold the page runtime's API, TestArtifactComment* comments, TestArtifactLive* the room, TestArtifactApp installing
go test -tags nogui ./internal/library -run 'TestArtifacts|TestHubTellsMagpieArtifacts'
go test -tags nogui ./internal/gui -run 'TestArtifactsAPI|TestArtifactsShareAPI|TestBuiltin|TestBootArtifactWebBase'
go test -tags nogui ./internal/cli -run 'TestArtifacts|TestEveryRouteHasACommandOrIsNamed'
node --test internal/gui/tests/artifacts-page.test.cjs
node --test internal/gui/tests/artifact-runtime.test.cjs
node --test internal/gui/tests/artifact-comments.test.cjs internal/gui/tests/artifact-downloads.test.cjs internal/gui/tests/artifact-tts.test.cjs internal/gui/tests/artifact-dictation.test.cjs internal/gui/tests/artifact-mcp.test.cjs internal/gui/tests/artifact-install.test.cjs
node --test site/shares.test.mjs site/live.test.mjs
node --test internal/gui/tests/nav-pages-order.test.cjs internal/gui/tests/builtins.test.cjs
```
