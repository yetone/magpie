# Sync and backup

`internal/backup` collects magpie's portable setup into a passphrase-sealed
bundle. `internal/davsync` keeps that bundle in a WebDAV folder, an S3 bucket,
an Azure Blob Storage container, a Google Drive folder or a GitHub repository. It merges changes between computers; it does not
clone a working tree or synchronize arbitrary files.

## Sources of truth

- [`Config`, `Configure`, `Status` and `syncOnce`](../../internal/davsync/davsync.go)
  keep the active server in `sync.json`, and the last local/remote hashes,
  versions, notices and undo file in `sync-state.json`. These files live beside
  magpie's settings. Secrets are local, never in the status response.
- The [`remote`](../../internal/davsync/dav.go) interface reads a version and
  conditionally replaces it. WebDAV and S3 use ETags; GitHub uses the file's
  blob SHA. S3's conditions (`If-Match`, `If-None-Match`) go outside the
  SigV4 signature ([`unsigned`](../../internal/davsync/s3.go)): a server that
  reads one back otherwise than it arrived refused the signed request with
  403 SignatureDoesNotMatch once a sync had an ETag to ask with.
  `Config.UserAgent` ([`useragent.go`](../../internal/davsync/useragent.go),
  zxg1350480 on X, #11241) names an app to an S3 or WebDAV server that takes
  a key only from the app it was made for. It is set in the transport, under
  the signing, so every request of the remote has it (the archive's and
  usage's too, through `SyncBucket` and the same remote) and S3's signature
  doesn't cover it; empty leaves each request as Go sends it. A 401 or 403
  from a `cstcloud.cn` host with none set says so (`appBound`), except for
  an S3 code that names the fault itself. [`github.go`](../../internal/davsync/github.go)
  interprets `github://owner/repo[/prefix]`, with `Config.Branch` selecting a
  branch or using the repository's default.
- [`azblob.go`](../../internal/davsync/azblob.go) keeps it in an Azure Blob
  container (canlee886 on X), `azure://<account>/<container>[/<prefix>]`,
  as S3 does: ETags, `If-Match`, the first write `If-None-Match: *` (a 409
  BlobAlreadyExists or 412 ConditionNotMet is another computer's write),
  and List Blobs paged through `NextMarker` to the end or an error. It calls
  the Blob service's REST API with `net/http`, no Azure SDK. `Password` is
  a SAS token (sent as each request's query) or the account key (Shared
  Key: each request signed, the key never sent); `azureSecret` tells them
  apart. `Endpoint` is empty for `<account>.blob.core.windows.net`, else
  another cloud's or Azurite's address. The form and `magpie azure on` take
  the container's SAS URL whole (`Config.Container`, never saved): its
  token becomes the secret, and the address is shown back without it
  (`View.Container`). A SAS on the command line is refused, as a secret
  given there would stay in the shell's history; it is asked for. A token
  or key is only kept for the same account and endpoint (`sameAccount`).
- [`gdrive.go`](../../internal/davsync/gdrive.go) keeps it in Google Drive
  (shangyuan0818 on X), `gdrive://<email>[/<folder>]`, at My
  Drive/<folder>/magpie/, through the Drive v3 REST API with `net/http`.
  - **Offered only with a client.** magpie's Google OAuth client
    ("Desktop app" type, Drive API on) is `gdriveClientID` and
    `gdriveClientSecret`, set by `-ldflags -X` when the release is built.
    With either empty, `GDriveAvailable` is false: the CLI's `magpie
    drive` refuses everything but help, its usage line is left out of
    `magpie help`, and `View.Drive` keeps the kind out of the form's
    picker. A Drive setup already saved still shows and turns off.
  - **Sign-in.** The installed-app loopback flow: a listener on
    `127.0.0.1:0`, PKCE S256, `access_type=offline` and `prompt=consent`,
    the scope `drive.file` alone, checked in the token answer. The
    account's address comes from Drive's `about`. `StartGDriveSignIn`
    keeps the flow in memory (`gdriveFlows`); the page and
    `/api/davsync/gdrive-signin*` only ever see its id, URL and the email,
    and the form posts the id as `Config.GoogleSignIn`. `Configure` and
    `PreviewWith` read the refresh token from it (`fromGoogleSignIn`), and
    `Configure` forgets the flow only after sync.json is written. The
    refresh token is `Password`, kept for the same email only
    (`sameAccount`), and left out of the setup text.
  - **Writes.** Drive has no conditional write magpie can count on, so a
    put reads the file's metadata, compares `id:headRevisionId:md5` with
    the version this computer read, then PATCHes the media, and returns a
    Blind version so the next sync merges again if another computer wrote
    in between. Two first writes at once can each create a file: the one
    created first (createdTime, then id) is kept and the other computer
    deletes its own and gets `errChanged`. A download whose md5 isn't the
    metadata's is read again (three tries), never taken half-written.
  - **Tokens.** An access token is renewed from the refresh token and a
    request answered 401 is sent once more. `invalid_grant` is
    `errGDriveSignedOut` (sign in again); `invalid_client` says to update
    magpie. Listing pages through `nextPageToken` to the end or an error.
- [`backup.go`](../../internal/backup/backup.go) owns bundle contents and
  sealing. Sync divides the setup into providers, settings, profiles, agents
  and library. Each part, provider keys, memory, usage, sign-ins and the
  agents' own settings have their own inclusion switches (`Config.syncs`).
- [`agent_files.go`](../../internal/library/agent_files.go) reads and
  writes the agents' own settings files key by key; see
  [Agents' own settings, when picked](#agents-own-settings-when-picked).
- [`plan.go`](../../internal/davsync/plan.go) previews a sync (`Preview`,
  `PreviewWith`), runs the one previewed (`SyncPreviewed`) and undoes the
  last sync that brought parts in (`UndoSync`).
- [`usage.go`](../../internal/davsync/usage.go) shares separately sealed usage
  and quota files through a remote's `files` interface. Each computer keeps
  its last `usage.SharedDays` (90) days on the server and removes the day
  past them, or a year or every day where that is asked for
  ([below](#how-much-usage-the-server-keeps)). The others keep a day they
  brought in after its owner removed
  it, so Usage's All never loses another computer's oldest days (maoye_eth
  on X). Only a day inside the window, two days of room left for the
  owner's time zone, goes here when the server no longer lists it
  (`TestOtherComputersDaysPastTheWindowStay`).
  A day also carries `served`, the rids of the calls a plugin listed as its
  own (`usage.ServedDays`, plugins#1835); a day older than yesterday whose
  list changed is put again (`usageState.Served`,
  `TestUsageServedCallsShared`).
  A call names the Git repository it was made in (`SharedCall.Repo`,
  `host/owner/name`; cheez_ai on X), so the Projects chart counts one
  across computers. It is what the agent's session file says, else what
  [`gitrepo`](../../internal/gitrepo/known.go) knows of the session's
  folder, always through `gitrepo.Key`, which gives nothing for a path, a
  `file:` URL, this computer's own address, a path in someone's home on an
  SSH server or one with a query or a token in it, and drops the user,
  password and port. The folder is never in a day
  (`TestSharedCallsNameTheRepositoryAlone`). A sync never looks in a
  folder macOS asks about (Desktop, Documents, Downloads, other volumes):
  it takes what the Sessions tab found there. Days put before, or with a
  folder not known yet (`usageState.Repos.Unsure`), are filled in by
  `shareRepos`, `repoDays` (10) a round and the newest first
  (`TestDaysSharedBeforeGetTheirRepositories`,
  `TestARepositoryKnownLaterReachesItsDays`), and all of them again once
  magpie may read an agent's sessions it wasn't allowed to
  (`usageState.Repos.Unread`, `TestAnAgentReadLaterReachesItsDays`): the day's
  own file is read back, the repositories written into it and the rest left
  as it was, and it is put only if that changed it. The other computers'
  days an older magpie kept here are fetched again the same way
  (`Repos.Again`, `TestOthersDaysKeptWithoutRepositoriesComeAgain`). An
  older magpie reads a day with `repo` in it and skips the field; a day
  without one counts under no project. A computer writes only its own days,
  so an older one never writes another's. An older magpie sharing from the
  same computer (a second gateway, an older command line) puts yesterday
  and today without them: such days are named again once a day (`namedOn`
  in `usageState.Sent`, which it leaves), so the two don't write over each
  other's files at every share
  (`TestAnOlderMagpieSharingFromHereToo`). After each sync `usage.SettleShared`
  ([`shared_settle.go`](../../internal/usage/shared_settle.go)) counts each
  reported call once across the kept days: this computer's own row first,
  then a gateway that served it, then the largest copy (cost, tokens, then
  the smaller computer id). A copy held back moves to the kept file's
  `held`, which no reader reads, and comes back when what counted it goes
  (`TestReportedCallCountedOnceAcrossComputers`,
  `TestReportedCopiesKeptBeforeSettledOnce`).
  The labels put on sessions go the same way, in one sealed file a computer,
  `usage/<computer>.magpie-labels` (`shareLabels`, cheez_ai on X): this
  computer's whole `session-labels.json` as merged
  ([package `labels`](gateway-sessions.md#session-labels)), put when it
  changed, and the others' read when theirs did. Of two changes to one label
  of a session the later stands, and a tie keeps the label on. A label taken
  off stays in the file for a year as taken off, so a computer that was off
  doesn't bring it back; a computer off for longer does. Turning usage off
  stops both ways: this computer's file stays on the server, as its days
  do, and the labels brought in are kept here. A labels file that can't be
  read, here or another computer's, fails the labels alone, never the days or
  the quota history. An older magpie doesn't list the file, so it neither
  reads nor removes it (`TestSessionLabelsSharedBetweenComputers`).
  Session titles go only when picked beside the usage (`Config.SessionTitles`,
  `session-titles=yes`, off by default; cheez_ai on X): one more sealed file a
  computer, `usage/<computer>.magpie-titles`
  ([`titles_share.go`](../../internal/davsync/titles_share.go)), with the
  titles of the sessions its shared calls are of, at most 160 characters each,
  and nothing else of them. Every title is masked first by the user's own
  masking kinds and model (`masking.Titles`), secrets even with masking off,
  and a kind set to warn is masked in a title too. One holding what a kind
  blocks isn't sent. A masking error, or a masking model that isn't ready,
  sends none, and takes back the ones sent before until it works again: the
  round says so as a usage error and the days go on. The
  others' titles are brought in whether this computer shares its own or not,
  kept in `shared/` and shown on their calls in Usage > Requests. Turned off
  (or with the usage off), the next sync takes the file off the server, and
  the following ones try again until the server no longer lists it; the
  other computers drop the titles when they next sync, so one that is
  switched off keeps them until then. Sync turned off, or moved to another
  server, leaves the file on the old one. A store that keeps versions, a
  GitHub repository's history first, still holds the sealed file as it was.
  The setup text a user copies to another computer leaves the pick out, and
  an older magpie doesn't list the file (`TestSessionTitlesShared`,
  `TestSessionTitlesNotMaskedDontGo`, `TestSessionTitlesMaskingFails`,
  `TestSessionTitlesMaskedAnew`, `TestSessionTitlesTakenOffUntilGone`,
  `TestSetupTextLeavesTheTitlesOut`).
  A call another magpie passed on here (a Remote magpie provider) is the
  agent's computer's: `usage.OwnDays` leaves this computer's row of it
  (`Via` set) out of the days it puts, and once the passing computer's days
  are kept here, the pages that list rows beside the other computers'
  (`keepsRow`: Requests, the heatmap, the ledger) leave that row out too,
  from that computer's first call kept here on, so each synced computer
  counts the call once (`clearSet.passedOn` in
  [`cleared.go`](../../internal/usage/cleared.go), rgb_cn on X,
  `TestUsagePassedOnCountedOnce`). The passing magpie sends its stable computer id (`X-Magpie-Via-ID`,
  stored in `usage.Extra.ViaID` without touching `rowSource`), which
  matches the kept computer's id directly even when its display name was
  set by hand or `Via` fell back to the caller's IP address (#10790).
  `SharedDay.Host` also carries the sender's OS host name when it differs
  from `Name`, so historical `Via` rows without `ViaID` still match
  against `Name` or `Host` (whole or up to the first dot). The Overview,
  this computer's alone, still counts the row, and so do a key's limit
  and the allowances.
- [`agents.go`](../../internal/davsync/agents.go) puts this computer's
  agents, with where each keeps its instructions, MCP servers, skills and
  subagents (`library.Mine`), at `usage/<id>.magpie-agents`, gzipped and
  sealed as usage is, whenever the library part is synced, sharing usage or
  not, and following the server or not. It is put when it changes, or
  weekly so the others can tell a computer still syncing, and looked at
  every 15 minutes (`agentsEvery`; a forced sync looks at once). A computer
  writes and removes only its own record; the others' are read (a record
  must name the id its file does) and kept in `elsewhere.json` for the
  Library to list (`library.SetElsewhere`; see the
  [Library](library.md)'s Another synced computer's agents). With the
  library part off it removes its own record and keeps none of the others';
  `Off` drops them too. The record and `elsewhere.json` carry the parts
  each computer leaves out (`libOff`), so skills or MCP servers either
  side doesn't sync aren't offered across; a part switched here looks
  again at once. The record is no part of the backup, nor of a
  sync's hash: a tick for another computer's agent goes in the library as
  any tick does (`TestAgentOnAnotherComputerThroughSync`).
- [`locals.go`](../../internal/davsync/locals.go) carries the plugins added
  from a folder or a file, which no registry has (cheez_ai on X), whenever
  the providers part is synced: one gzipped, sealed file a plugin,
  `usage/<id>.magpie-plugin`, written only by the computer it comes from
  (`plugin.Local`: its files, switch and options, through
  `provider.CarriedOptions`). The id is made of that computer, the path there
  and when it was added. The others keep a copy in `plugins/synced`
  ([`plugin/locals.go`](../../internal/plugin/locals.go), `PutLocal`, which
  installs its dependencies again); the author's folder is only ever read.
  It is no part of the backup, a sync's hash, `Preview` or Undo, and an older
  magpie passes the files by.
  - A removal, of one's own or of a copy, writes
    `usage/<id>.magpie-plugin-gone`, which wins over the record and stays. So
    a record, a list or a gone file that is missing or can't be read is
    unknown and takes nothing away (`TestSyncLocalPluginUnknown`). The
    author's computer takes a plugin removed elsewhere off its list and
    leaves the folder. A computer that follows the server puts nothing and
    remembers what was removed on it (`NotHere`); so does any computer for a
    copy that came switched off beside its own of the name, as telling of it
    would take the plugin from the computer that uses it
    (`TestSyncLocalPluginSameNameRemoved`).
  - A copy whose code was changed isn't written over (`plugin.ErrEdited`);
    the status says so, and `TakePlugin` (Update; `update-plugin` in the CLI)
    takes the newer version, with the changed files kept in `sync/plugins`.
    One whose plugin is removed elsewhere stays, no sync's any more
    (`LetGoLocal`).
  - The same name with other code comes switched off (`Twin`); the same code as
    a plugin of this computer's own makes no copy.
  - `node_modules`, dot folders, logs and databases are left out without a
    word; files that look like secrets, over 16 MiB (or the biggest past
    32 MiB in all), or that another system can't have are named
    (`LocalPlugins.Stays`). When a file too big is code, or there are more than
    5,000 files, the plugin isn't put, and the status says so (`TooBig`).
  - What a copy's package.json needs is installed in its folder. When that
    fails, the status has one line for it (`inOneLine`): the last one in which
    Bun says why, "timed out" or "no network", and Bun's exit status only when
    it printed nothing. The log has the rest
    (`TestPutLocalInstallSaid`, with what Bun 1.5.0 printed). It is tried
    again after an hour, or on a forced sync
    (`TestSyncLocalPluginInstallRetried`).
  - It is looked at every 15 minutes (`localsEvery`), and at once on a forced
    sync or after plugins.json's path entries changed. Its failure is
    the status's own line and never the sync's.
- [`pages.go`](../../internal/davsync/pages.go) carries the Artifacts pages
  (cheez_ai and Sn0wl3r0ker on X), when `Config.Pages` is on: off unless the
  user turns it on, on each computer. Under `artifacts/`, all sealed:
  `lists/<computer>.magpie-pages`, a computer's own list, which it alone
  writes, and `<letter>/<print>.magpie-page`, one version, written once,
  before a list names it, and never changed. What a page is comes from all the
  lists together ([`artifact/lines.go`](../../internal/artifact/lines.go),
  `PlanLines`), what it holds from
  [`artifact/carry.go`](../../internal/artifact/carry.go).
  - A version is named by its print, a hash of all it holds and of the version
    it was made of. So two computers publishing one page without seeing each
    other make two lines of it: both are kept, one at the page's address and
    one at an address worked out from the version, the same on every computer
    in whatever order they sync (`TestPlanLinesAnyOrder`). No clock decides.
  - What goes is an allow-list: the versions, the page's title, description,
    icon, folder and session memo, and the capabilities a shared page may have
    (`carriedCaps`, `TestCarriedCapsAreNamed`). Its data, comments,
    permissions, secrets, shared link, its link on the local network and its
    agents' folders stay, and so does
    any field or file nobody named there (`TestPageCarriesOnlyWhatIsNamed`,
    `TestSyncPagesOnlyWhatIsNamed`). A version that waits for Update link says
    so (`record.Asked`, `TestPageCarriedWaitsForUpdateLink`): a link of the
    page from another computer waits too. A new store
    beside a page has to be in its folder, or it is left behind when the page
    moves (`TestPageStoresAreInItsFolder`).
  - A page removed is said to be, by a line in every list from then on; one
    that is only missing, from a list or from a disk, is removed nowhere
    (`TestSyncPagesStoreLost`, `TestSyncPagesNewComputer`,
    `TestSyncPagesServerLost`). A computer whose store lost pages keeps them in
    its list until they have come in again (`awaited`), so the files stay on
    the server. One with data, comments or a shared link where it arrives, one
    on the local network too, is archived there instead, once; the latter link
    stops. A version published after the one removed brings the page back.
  - A list that can't be read says nothing: no page goes for it and no file
    leaves the server while there is one. A computer whose own list is gone
    from the server looks for each of its files there again and puts the ones
    that are missing (`TestSyncPagesServerEmptied`); one lost by itself is put
    by the look-through every 12 hours (`sweep`).
  - A version with more than 32 MiB of files that no version before it had
    (`MaxCarried`) stays on its computer; its place in the line is known, and
    the next version holds what only that one had. `Config.PageMB` raises the
    32 to one of `PageMBChoices` for the pages of this computer
    (`SetPageMB`: Settings' row, `magpie webdav page-size`), and what was left
    behind for its size is looked at again. A version that was offered once
    stays offered when the limit is lowered.
  - A version over `MaxCarried` goes in parts of `PartSize` (8 MiB), files of
    their own beside the version's (`<print>.<i>-<n>.magpie-part`), as every
    server's reads end at 64 MiB. The version's own file goes last, so one
    that is there is whole. Parts put or taken in one round aren't again in
    the next: `pagesState.Parts` on the way up, `.incoming` in the artifacts'
    folder on the way down. Taking one asks nothing of the taker's own limit.
    Parts without their version's file leave the server after `partsKept`.
  - A file that no list needs is taken off a day after it was first seen so.
    Turned off, a computer's list goes at once, with the files no other list
    needs. On GitHub both are commits: the history keeps what was there.
  - It is no part of the backup, a sync's hash, `Preview` or Undo. Its failure
    is the status's own line (`Pages`) and never the sync's.
  - It is looked at every 15 minutes (`pagesEvery`), and at once on a forced
    sync or after a page changed here. A round begins no other version after a
    minute; the next sync goes on, and the status says how many are left.
- [`restore.go`](../../internal/davsync/restore.go) replaces local parts from
  the remote bundle, first keeping the local setup for Undo.
- [`backup.go`](../../internal/gui/backup.go), the Settings form in
  [`app.js`](../../internal/gui/assets/app.js) and
  [`webdav_cli.go`](../../webdav_cli.go) reach the same sync operations.
- Every server (WebDAV, S3, Azure, Google Drive and its sign-in's token
  exchange, GitHub) is reached through `syncClient`, whose
  [`stallTransport`](../../internal/davsync/stall.go) applies Sync and
  backup's own proxy, Settings › Network and sharing › Sync and backup
  (`settings.SyncProxy`, `magpie settings set syncProxy <url|direct|@id>`;
  yue_chen_0218 on X): "" follows the global proxy as sync always did,
  `direct` uses none, an address or a saved proxy's `@id` is used over the
  global one. A request whose context already names a proxy keeps it.
  `TestSyncTakesItsOwnProxy`, `TestSyncProxySaved`,
  `settings-sync-proxy.test.cjs`.
- A redirect on the server's own origin is followed as it is. One to
  another origin is followed for a read alone, as a WebDAV drive answers one
  with a signed address of its storage, and with no sign-in, header of the
  user's or `Referer` (`redirect.Bare` in
  [`redirect.go`](../../internal/redirect/redirect.go)). Any other request
  isn't sent on: Go would resend a PUT's body with a 307 and turn it into a
  GET with a 302, whose 200 read as uploaded. WebDAV's error names the
  address it points to. `TestDAVSignInStaysAtItsServer`.

## What stays on each computer

The settings part carries the user's preferences, but not what is only about
one computer. [`Settings.KeepOwn`](../../internal/settings/settings.go) puts
those back from this computer's settings whenever a sync, a join, a Restore,
an Undo or a backup file brings settings in, and `hashes` blanks them, so
changing one is no change to push. They are: the window's size, whether it
was maximised and whether it is kept on top (`OnTop`), the fonts, the proxy (and Sync and backup's own, `SyncProxy`), the gateway's port, sharing on the local
network (`LAN`) and the addresses let in to it (`AllowIPs`), the private
hosts magpie may download from (`FetchPrivate`), the projects sent unmasked
(`UnmaskedProjects`: folders of this computer, and no import or sync may add
one; `Collect` leaves them out of every bundle), the Dock, gateway
mode, keeping awake, lightweight windows, WSL lookups, account discovery, when
allowances are read, recording gateway conversations, the Mac terminal a
session resumes in (`SessionTerminal`), what the menu bar shows, which
lines the routing groups' cards show (`NoSavings`, `NoSavingsCard`,
`NoSavingsPanel`, `NoGroupSavings`, `NoGroupTokens` and `NoNameLinks`: a
line hidden on one computer came back from another's copy) and a
container's update webhook (`UpdateHook` and its token, which `Collect`
leaves out of every bundle, its keys or not). Launch at
login is the system's own setting (`internal/autostart`) and the listen
address is `MAGPIE_ADDR`, so neither is in a bundle.

The Usage page's clears (`usageCleared`, see
[gateway sessions](gateway-sessions.md)) are a preference, not a computer's
own, so they ride the settings part: a model cleared on one computer is
cleared on the others, their shared usage days included. The usage files
themselves are never rewritten by a clear.

The providers part works the same way for which account an agent is kept
signed in to (`KeepLogin`, `KeepLoginAs`, `SwitchOnly`): one person keeps a
personal account at home and a work account at the office, and sync set
each computer to the other's every day (YsiCing on X). `provider.Mirror` keeps
this computer's values for a provider it has, and brings a new one without
`KeepLoginAs`, an account signed in on the other computer; `hashes` blanks
all three (`TestMirrorKeepsKeepLogin`, `TestKeepLoginIsNoChange`).

A Remote magpie's **Use it anyway** (`KeepSelf`) is kept the same way. Sync
carries a Remote magpie provider to the computer it names (hanslin1666 on
Discord: B uses A through one, and on A it points at A), and there it is
found to be this magpie and left out unless kept (see
[providers and accounts](providers-accounts.md)). Whether it is this magpie
is about one computer only, so it is kept in `remote-self.json`, which no
backup or sync carries, and `KeepSelf` is kept by `Mirror` and `Restore`
(false for a provider new here) and blanked by `hashes`
(`TestMirrorKeepsKeepSelf`, `TestKeepSelfIsNoChange`).

The agents part keeps a computer's own pick the same way, field by field
(hayden4608 on Discord: two computers on one GitHub sync, each wanting its own
Codex model, set each other's on every sync). Each field a sync changes here
is recorded in sync-state.json (`Brought`), with the value it wrote over when
that value was picked here, not brought by an earlier sync (`Replaced`). A
field the user then sets back to that value is this computer's own (`Own`,
[`noticeOwn`](../../internal/davsync/own.go)). Setting a new value is a pick
like any other: it goes up, so a change made on either computer still reaches
the other. For an own field, `hashesOwn` leaves it out, so picking it is no
change to push and the server's value is no change to bring; `bringAgents`
brings the agents' other fields and puts an own field back if a provider moved
it; `keepServersOwn` keeps the server's value of it in what this computer
pushes. Settings → Sync lists the own fields under Kept on this computer, with
**Follow the others** (`davsync.Follow`): the next sync brings the server's
values in and clears `Own`. A Restore brings everything and clears it too. The
three maps survive a change of server (`TestOwnModelStaysOnEachComputer`,
`TestNewPicksStillGoBothWays`, `sync-own-fields.test.cjs`).

A whole agent's picks can be kept to one computer on purpose, as an MCP
server can (chenxiang0010 on Discord): the Agents row's menu has **Don't sync
picks to your other computers** (`POST /api/agents/here`; the row says
"Not synced"; it said "This computer only", which read as sharing, bin.90
on Discord), which adds the agent's id to
`Settings.AgentsHere`, a computer's own kept by `KeepOwn` and by a save of
the Settings page (`settingsapi.Apply`). It is off by default, so an upgrade
changes no pick anywhere. For each such agent, `withHere` adds `<id>.*` to
the own set (`isOwn` matches every field of it), so a sync neither pushes its
fields nor brings the server's in, a Restore from the server leaves them,
and `backup.Restore` skips the agent in a backup file. sync-state.json
records the list as of the last sync (`Here`): the hashes before a sync use
it and those after use the current list, so turning it on or off is no
change on either side, and the list changing forces the sync past its early
returns. Turned off, the next pick here goes up again; the other agents
sync both ways throughout. A kept agent is not listed under Kept on this
computer, which is the implicit own fields only (`TestAgentHereThroughSync`,
`TestAgentsHereIsThisComputers`, `agent-here.test.cjs`).

The providers' settings can be kept to each computer the same way, so that
only the list and the keys sync (StudyingPython on X: "只希望同步供应商的key和列表，
不希望同步供应商设置"). **Sync only the providers' list and API keys**, under
Advanced in the sync form (`Config.ProviderSettingsHere`,
`magpie s3 set provider-settings-here=yes`), is this computer's choice in
sync.json, off by default and not in the setup text. The settings are the
fields in [`provider.settingFields`](../../internal/provider/settings_here.go):
model picks and model rules, on or off, routing, limits and rests, prices
and balances, request options, headers, proxy and TLS options. What goes
with a key still syncs: its URLs and API, the header it is sent in, the
account behind it (AWS, Vertex, Zhipu's team), a client certificate and the
server's pin, and a secret header (`SecretHeader`) among the headers.
Which providers there are, their names and icons, their order and the
routing groups sync too, and so do the choices about the groups magpie finds
on its own (huipeng on Discord: a provider synced unlisted lost its models'
auto/* groups on the other computer, where "of one" was still off): found
groups off, a model one provider serves a group too, and the providers kept
out of them, as `Bundle.AutoGroups` ([`provider.AutoGroupChoices`](../../internal/provider/auto_group_choices.go)).
A bundle from a magpie before them has none and leaves the choices here
alone; at magpie's defaults they aren't hashed, so updating is no change to
push; a provider kept here stays kept out when the other computer's choices
come in (`MirrorAutoGroupChoices`); changed on one side they are that side's,
on both the part's time decides (`joinAutoGroups`). See
`TestBackupCarriesAutoGroupChoices`, `TestSyncAutoGroupChoices` and
`TestAutoGroupDefaultsHashAsBefore`. `TestProviderFieldsSortedForSync` fails on a new
field of `Provider` until it is put on one side. On, `withSettings` adds the
`settingsOwn` sentinel to the own set: `withoutOwn` blanks every provider's
settings in the hashes (`provider.WithoutSettings`), so a setting here is no
change to push and the server's is none to bring; `keepServersOwn` puts the
server's settings back into the providers this computer pushes, a provider
the server lacks going up with this computer's; and `bring` mirrors with
`provider.MirrorKeepingSettings`, which keeps the settings of a provider here
and gives one new here the settings it came with. sync-state.json records
the choice as of the last sync (`Settings`), as `Here` is, so turning it on
or off is no change on either side. Turned off, the next change here goes up
again. A Restore from the server keeps the settings too; a backup file's
Restore and the Restore's Undo do not (`TestProviderSettingsStayOnEachComputer`,
`TestModelPicksStayOnEachComputer`, `TestProviderSettingsHereTurnedOnSendsNothing`,
`TestWithSettingsOf`, `sync-provider-settings-here.test.cjs`).

A provider can also be kept on one computer, for a local model that exists
only there (treydtw and A11enChanne1 on X: a Mac that runs no local model
and a Windows PC that runs Ollama, on one sync).
[`Provider.OnThisDevice`](../../internal/provider/this_device.go) says which:
one marked so (`ThisDevice`: the provider row's menu, Only on this device,
or `magpie provider this-device <id> yes|no`), and one whose every URL is on
this computer's loopback (`localhost`, `127.0.0.0/8`, `::1`, `0.0.0.0`: the
Ollama, LM Studio, llama.cpp and other local presets at their own address),
unless the user unticked Only on this device for it (`SyncLocal`), as for a
server each computer runs alike. A local preset at a LAN address is
reachable from the others and syncs. The row's menu shows the effective
state.

`collect` leaves a provider kept here, and its place in the provider order,
out of what sync sends, so changing it is no change to push. When a bundle
is brought in, `provider.Mirror` neither replaces nor removes a provider
kept here, whatever the other computers have under its id, and takes in none
that is kept on the computer that sent it (`TestProviderOnThisDeviceStaysOnIt`,
`TestMirrorKeepsLoopbackProviders`); `MirrorOrder` leaves it in its place
(`TestMirrorOrderKeepsKeptPlace`). Going up, the providers part puts back
the server's providers this computer leaves alone (`keepTheirsOfHere`, with
their icons and places): one under the id of a provider kept here, and one on
the loopback of the computer that sent it, as a magpie before this one sent
them. Without that, the Mac's push would take the PC's Ollama from the
server, and an older magpie on the PC would then remove its own
(`TestLoopbackProviderStaysOnItsComputer`, `TestServersLoopbackProvidersGoBackUp`).
So marking a provider at one computer leaves the copies the others already
have; each removes its own. The ids kept here are read from providers.json
for each sync (`provider.KeptHere`); an unreadable file stops the sync. A
group whose member names a provider kept elsewhere syncs as it is: the
member shows as not ready on a computer without it. A file backup
(`backup.Collect`) still carries the provider, with the mark, and a Restore
keeps the mark a provider here has.

A subscription, signed in with a built-in or served by a plugin, can be kept
here the same way (chenxiang on Discord, Dunqing in #7229; the mark was
dropped without a word before, `TestAccountThisDeviceKept`). What it needs
travels apart from its record, so that stays too
([`kept_here.go`](../../internal/davsync/kept_here.go)). Its sign-ins are left
out both ways, as an unticked subscription's are (`signInsOut`). The plugin
that serves it (`provider.PluginsKeptHere`: by the plugins' listing, or the
move that put the subscription on it; one the listing says nothing of counts
while a provider kept here has no plugin known to be its own) isn't removed
here when another computer removes it, and doesn't go back up
(`pluginsStaying`, kept in the state as `PluginsStay`); one added from a
folder likewise (`localsSync.stays`). Once the provider syncs again, its
npm plugin goes up as a new one would; the folder's stays this computer's.
Removing the plugin on the computer that keeps the provider still removes it
from the others (`TestKeptHereKeepsPluginAndSignIns`,
`TestKeptHereKeepsLocalPlugin`, `TestPluginsKeptHere`).

Sharing turned on at one computer never turns it on or off at another
(Lullaby on Discord). A backup restored onto a new computer leaves sharing as
that computer has it, off on a fresh one: sharing opens the gateway to the
network, and the user turns it on there by hand, as the port and proxy are
set there. The default sharing key is different: it is in the gateway-key
store, which rides the settings part with `LANKey` and `LANKeyID`, so every
computer holds the same one, and sharing turned on at a second computer takes
it up rather than making another (`TestLANSharingStaysOnItsComputer`).

A file import (Settings' Import, `magpie restore`) keeps the gateway keys
and account groups this computer holds that the file has never seen, by id
or by value, beside the file's (`Parts.KeepKeysHere`, `keysHere` in
[`backup.go`](../../internal/backup/backup.go)). A key made here may be
the one another computer's remote-magpie provider sends: EKvan (Discord)
imported a backup on the computer sharing magpie, and every model the
other computer sent through it answered 401 for its key. This computer's
default key stays the default when the file brings none, and is kept as an
ordinary key when it brings its own. A store here that can't be read stops
the import before anything is written. Undo and sync leave it off, since
there a key missing from the store was taken away
(`TestFileImportKeepsKeysHere`, `TestBackupImportKeepsGatewayKeysHere`,
`TestRestoreCLIKeepsGatewayKeysHere`). A first sync join still drops this
computer's default key for the folder's (`keepUnseenGatewayKeys`).

## How much usage the server keeps

`Config.UsageDays` (#8034, #11423, #10458;
[`usage_older.go`](../../internal/davsync/usage_older.go)) is how many of a
computer's own days stay on the server: 0 for the 90 of the window, 365, or
-1 for all (`UsageDaysChoices`). Settings has it as a row once usage is
shared, the command line as `magpie webdav usage-days 90|365|all` (the same
for `s3`, `azure`, `drive` and `github`); both end in `SetUsageDays`. Setting
the sync up again keeps it.

- **It is each computer's own choice, about its own files.** What another
  computer keeps there is read whatever is chosen here
  (`takeOlder`), so a computer set up later has the whole history of one that
  keeps all (`TestEveryDayOfUsageReachesANewComputer`). An older magpie on
  another computer reads the window only, and leaves the older files alone.
  One sharing from the same computer takes them away again, and this one puts
  them back at its next share.
- **More days put only what the server lacks** (`putOlder`): a day listed
  there is left as it is, unless it doesn't open with the passphrase in use.
  **Fewer take this computer's own older files away** and nobody else's
  (`removePast`, `TestFewerDaysOfUsageTakeOnlyOwnAway`); the history here
  stays. Settings asks first.
- **A share does a part of it**: at most `olderReads` (300) files read and
  `olderWrites` (100) put or removed, 30 seconds each way, the newest days
  first. The next sync goes on (`TestOlderUsageGoesOnAtTheNextShare`). On
  GitHub every file put is a commit, which is what the 100 is for.
- **A share goes on from the last one's day** (`usageState.goesOn`; `madeOn`,
  kept among `Sent` so an older magpie sharing from the same computer leaves
  it): the day it was on, put while it still went on, every day since, and
  yesterday at the least. After days without a sync only yesterday and today
  went up before, and the ones between never did
  (`TestDaysWithoutASyncAreSharedToo`). A state with no `madeOn` has its
  window looked through once for days that never went up
  (`TestDaysAnOlderMagpieLeftOutAreShared`). Away for longer than the window,
  `putOlder` puts the days that left it meanwhile
  (`TestLongerWithoutASyncThanTheWindow`).
- **An older day never holds up the others.** One that can't be read is asked
  for again at the next share and is the status's usage error meanwhile; one
  that doesn't open is left out until its file changes
  (`TestAnOldDayThatWontOpen`). Nothing older is put from a usage log that
  was read only in part (`TestNoOlderUsageFromALogReadInPart`).
- Days past the window are put as they were counted: they are not named again
  with their Git repositories (`usageState.Repos`), and session titles stay
  within the 90 days.
- The folder outgrows one listing: WebDAV's further pages are followed
  through `Link: rel="next"` on the same host (`TestWebDAVListsEveryPage`),
  and a GitHub folder of 1,000 entries or more, where the contents API stops,
  is read as a tree (`TestGitHubListsPastAThousandFiles`). A listing that
  can't be had whole fails the share: a day missing from it would look gone.

## Runtime and state

The gateway runs sync every three minutes by default. `SetAuto` can select a
longer interval or manual sync only. Saving in Settings syncs immediately.
Each operation holds the sync lock, so configuration changes cannot race a
sync's state write.

A first computer creates a remote backup. Another computer joining takes
the remote setup and keeps displaced local parts in its sync folder. A
part the file holds nothing of its own in is
the folder never having had one, not a removal: on a join, a computer
with that part set up keeps it and sends it up (#5642: an empty computer
that synced first emptied the next one's providers and groups). After the
join an emptied part is a removal and spreads as before
(`TestSyncEmptyFirstKeepsLaterSetups`). `unset` counts every kind of
thing a part carries, so a computer with only one kind keeps it (#8931:
a library of only environment variables was cleared):

- providers: no provider, routing group, saved proxy, web search API or
  plugin (the providers' pictures and order name providers);
- settings: the default settings, no gateway key but the LAN one, no
  account group;
- profiles: none;
- library (`libraryUnset`): no text, server, skill, skill group,
  subagent, command, rule, hook, environment variable, plugin, Claude
  plugin or billion-context file, memory not left out and no set of
  instructions but the default one.

`TestLibraryUnsetCountsEveryField` and `TestPartsUnsetCountEveryField`
fail on a field added to `library.Bundle` or `backup.Bundle` that is
neither counted nor said to hold nothing of its own.
Subsequent syncs compare each part with the hashes from the previous sync:
local-only changes go up, remote-only changes come down, and a part changed
on both sides keeps the newer version while retaining the replaced copy.
The providers part changed on both sides is joined item by item instead
(`joinProviders`, `join.go`), against the server's file as the last sync
left it (the cached copy, `lastSeen`; without it, or when it isn't the
file `state.Remote` hashed, after a blind write, the whole part goes by
time as before). Each provider goes by `Provider.Edited`, when the user
last changed it on any computer: `store` stamps a provider its write
changes, keeps the stamp on magpie's own writes (`stampKept`: a list
fetched setting a gone pick aside, a rule's new picks, a value learned,
a timed stop ended, a Remote magpie found at a new address, a one-time
carry) and keeps the incoming one on `mirror` (`stampGiven`). A provider
edited on one side is that side's, on both the one edited last, on
neither the server's when it changed there. Routing groups, search APIs,
saved proxies and plugins changed on one side only are that side's
(removed included), and the part's time decides one changed on both; the
orders go the same way whole, and the icons are both sides'. The notice
names providers only when a user's edit gave way to a newer one. Before
(Luxzinw on X, two computers on one Remote magpie), the computer whose
timed fetch of the list set a pick aside had the newer providers.json,
and its sync put its older picks over the ones made by hand on the other.
`Edited` is not hashed (`syncedProviders`), so a bundle from before it
hashes as it did (`TestListFetchedNeverReplacesPicksMadeByHand`,
`TestEditsOfTwoProvidersBothStay`, `TestLastEditOfAProviderStays`,
`TestEditedOnlyByTheUser`).
A conditional write refused because another computer committed in between
is retried through this same merge.

An unchanged file costs a request, not a download: the read is sent with
the version last seen (`If-None-Match`, or `If-Modified-Since`). A WebDAV
server that answers that read 403 or 5xx is asked once more without the
condition: 123pan answers 500 (#4993), and 坚果云 (Nutstore) 403 once the
file is over about 10 MB, which every sync after the first reported as
the account not being allowed to change files (#4927). The version saved
is then marked (`NoCondRead`). From then on, whether the file changed is
asked of a HEAD, or of PROPFIND's `getetag` when the HEAD says no ETag
(`dav.same`, compared weakly), and the file is read only when it did
(`TestSyncNutstoreRefusesConditionalRead`, `TestSync123panConditionalRead`).
A 403 to the read without the condition is the account's
(`TestDAVReadRefusedWithoutCondition`).

A computer can follow the server instead (`Config.FollowServer`, set only
by `SetFollowServer`: Settings → Sync → This computer → Follows the
server, `/api/davsync/follow-server`, or `magpie <webdav|s3|github|azure|drive>
follow on|off`; Ramon317317 on X). It takes every changed part from the
file whichever side is newer, never writes the file (not a merged
sign-in, not a rebuild of a damaged file), and a change made on it is
kept in the sync folder like a join's and said in the notice
(`Notice.Followed`). The join rules still hold: an `unset` part on the
server leaves this computer's, and own agent fields and agents only here
stay. Following a server with no file yet is an error, nothing sent.
The Library page says so above its Instructions, MCP, Skills, Hooks,
Subagents and Plugins tabs (and Memory while memory is synced), with a link
to that setting (`followNote` in `plugins/library/client.js`,
`library-follow-server.test.cjs`).
`Configure` keeps the choice, as it keeps `AutoEvery` (`AutoChoices`: off,
3/15/30 min, 1/6/12 hours; #847, #10960). The computer
followed is an ordinary two-way one (`TestFollowServer`,
`TestFollowServerSendsNoSignIn`, `sync-follow-server.test.cjs`).

When a remote file is empty, damaged or another app's format, sync stops and
describes it through `ServerFile`. Settings and the backend's `upload` command
can replace it with this computer's setup, keeping the old file first.
HTML and XML are not offered for replacement. GitHub diagnostics name the
repository and `magpie github upload`, rather than WebDAV's recovery path.

A WebDAV write over a whole backup never goes straight to the real name
when the server can help it (`dav.put`). The sealed backup goes up as
`magpie.magpie-backup.<head>.tmp` (`.part` in older versions, a name Nextcloud
refuses with 400, #8863), named by its head so no other write
shares it, is checked whole there, and is moved over the real file (`MOVE`,
`Overwrite: T`). A write cut off on the way leaves the last whole backup in
place, and the writer's next sync removes the temporary file
(`state.ended`, `dav.dropTemp`). A move can't carry `If-Match`, so the real
file's version is asked (HEAD, else PROPFIND's getetag) before the upload,
and the write is told blind (`version.Blind`, as S3's). Only an ETag the
MOVE answered is taken as the write's version, as only the PUT's is for a
straight write; with none, the next sync reads the file in full. When the
version isn't the one read, the write goes straight with `If-Match`, and a
412 is another computer's write as before. A first write (no version read)
goes straight, as there is no backup to keep. A server that answers MOVE as
not allowed or not done, that refuses the temporary file's name
(`nameRefused`), or that tells no version, is written straight from then on; `version.NoMove` keeps that, so later writes go up once
(`TestCutUploadKeepsTheLastBackup`, `TestNoMoveServerIsWrittenStraight`,
`TestNextcloudTakesTheTemporaryName`,
`TestRefusedTemporaryNameIsWrittenStraight`).

A file cut short under the real name (a server written straight, or one
written by a magpie before the move) is rebuilt, without a stop, by the
computer that wrote it. Each write first saves `state.Sending`: a hash of
the sealed file up to its `"data"` key (the salt and nonce before it tie it
to that one write), those bytes themselves (`Begin`), its size, and the
version it is written over. A write that ends clears it, and so do a read
of the server's file whole, a 412, and Upload. When the next sync reads a
damaged file that is shorter than that write and begins with its head, or
is a beginning of the head, or is empty, the write was cut off: magpie quit
mid-upload, as an update does (#8129, a 52.7 MB backup on fnOS kept at
13 MB), or the line dropped and the server kept nothing (Koofr, a 0-byte
file, char1es_lu on X). The bad file is kept in the sync folder (an empty
one isn't), and the merge is made again from the cached copy of the version
written over, or, for a cut first write, written again as from an empty
server. A state saved before `Begin` was kept takes a short file that
begins like a backup. A damaged file that is a prefix of the cached copy
this computer last read is rebuilt the same way. Any other computer still
stops on it, as it can't tell what the file held
(`TestSyncHealsAWriteCutOffByQuitting`, its "killed" case with only the
state saved as the write began, `TestSyncHealsAFirstWriteCutOffByQuitting`,
`TestSyncHealsACutLeftEmptyOrInsideTheHead`). One case is left: a write of
this computer's that never reached the server, then another computer's
write cut short, before this computer read the file whole again; it is
taken for this computer's own and rebuilt over (`TestAWholeReadEndsTheWriteRecord`
holds the record's end).

A local file that is there but can't be read is unknown, never empty or the
defaults. `backup.Collect` stops on an unreadable providers.json (with its groups
and order), settings.json (`settings.LoadChecked`: unreadable, or
not parsing with no good `.bak`), library.json or memory (its meta.json, see
[Memory](memory.md#source-of-truth)), and on a gateway key
store that fails to export. A backup, an export and a sync all end with that
error, nothing sealed or pushed; the sync's status shows it. A missing or
empty settings.json is still none (`TestCollectStopsOnUnreadableSettings`,
`TestSyncStopsOnUnreadableProviders`, `TestSyncStopsOnUnreadableSettings`,
#2269).

Switching services keeps all inactive kinds in `Config.Servers`. `Other`
remains the most recently left server for compatibility with older saved
configurations and clients. Only the active server is used. Empty credential
fields reuse a saved credential only for its matching account; GitHub
restricts reuse to the same owner/repo. Branch or prefix changes within that
repository can keep the token. The branch is part of the sync state key.

## What syncs, preview and undo

#6428 (jinpwng on X): sync only the library and memory, keep each
computer's providers, settings and models, see what a sync changes before
it does, and take it back.

- **What syncs.** `Config.Providers`, `Settings` and `Profiles` are
  `*bool`, nil meaning synced, so a `sync.json` from before the choice
  syncs every part as it did. `Agents`, `Library`, `Memory`, `Usage` and
  `SignIns` were switches already. A part left out (`Config.syncs` false)
  is neither read from nor written to the file: this computer keeps its
  own, the server keeps the others' (a first computer puts none of it up,
  which a joining one reads as `unset`). The Settings form shows
  Providers (with their API keys under it), Settings, Agents' models,
  Library and Memory; Profiles, Usage, Sign-ins and the agents' own
  settings sit under a folded
  Advanced, open when one of them is set away from its default. The form
  sends a part's choice only when it is off or was off, so saving an old
  setup leaves it nil. The setup text carries the choice, and the CLI's
  `set providers=no settings=no profiles=no` sets it. The Sync row says
  which parts stay on each computer (`sync-left`).
- **Turned back on.** `state.Off` is the parts the last sync left out. One
  turned back on is joined like a first sync (`rejoin`, `again` in
  `syncOnce`): the server's comes here, this computer's kept in the sync
  folder, and an `unset` one on the server leaves this computer's
  (`TestSyncPartTurnedBackOn`).
- **Preview.** `syncOnce` with a `*Plan` runs the same merge and returns
  before any write, here or on the server. A part's plan says `in`, `up`,
  `same` or `off`, whether it replaces a change made here (`replaces`), and
  its items added, removed or changed; memory, sign-ins and plugins removed
  by another computer are counted. Successful previews always return `parts`
  as an array. When `syncOnce` returns early because neither side has changed,
  `parts` is empty and Settings shows “Nothing to sync”. `Plan.Token` hashes
  what the sync would do. `SyncPreviewed(token)` runs only while a new plan
  has the same token. Otherwise it returns `ErrPlanChanged` and the GUI
  shows the new plan. A preview reads the server's file as a sync does:
  only if it changed since the last sync, with the cached copy standing in
  when it didn't. `SyncPreviewed`'s check keeps the file it read
  (`state.justRead`, never saved), and its sync asks for that version
  conditionally rather than reading it again, so a changed file is read
  twice, not three times (`TestPreviewReadsAsASync`). A preview from the form (`PreviewWith`) is of the
  unsaved setup, and its Save and sync is
  the form's ordinary save, without a token. Reached by Settings → Sync →
  Preview a sync, the form's Preview, `/api/davsync/preview`,
  `/api/davsync/sync-previewed` and `magpie <webdav|s3|github|azure|drive> preview`.
- **Undo.** A sync that brings parts in keeps this computer's setup first
  (`keepSealed`, as a join does) and records `state.Applied`. `UndoSync`
  puts those parts back from that file, after keeping what is here now.
  A part changed here since the sync is `*ChangedSince` (HTTP 409 with
  `changed`), written over only with `force` (Undo anyway, `undo-sync
  anyway`). The undo stays on this computer: `state.Local` is set to the
  undone parts' hashes, so the next sync sends nothing and the server keeps
  the others' (`TestUndoSync`). A change made here later is an ordinary
  local change, and that whole part goes up. `/api/davsync/undo-sync`,
  Settings → Sync → Undo the last sync, `magpie <kind> undo-sync`.
  Restore's Undo (`davsync/undo`) is unchanged: it undoes a Restore.

## The library's skills and MCP servers, and other systems' paths

GenevaVelm7852 on X: one library on Ubuntu and on Windows 11, whose skills
and MCP servers name each system's paths. Two parts to it:

- **Paths, every bundle.** What comes in is fitted to this computer in
  `library.Put` ([`mcp_os.go`](../../internal/library/mcp_os.go),
  [`skill_os.go`](../../internal/library/skill_os.go)), the way `KeepOwn`
  keeps a computer's own settings. A server start written for the other
  system (`C:\…`, `x.exe`, `cmd /c …` on a Mac or Linux; `/usr/…` on
  Windows) never replaces one this computer runs, nor does its own start
  written the other system's way; a path in another computer's home is
  read in this one's when the file is there; a new `cmd /c x` server
  comes in as `x` on a Mac or Linux. A folder skill whose folder isn't
  here keeps this computer's folder (the same path in this home, or the
  one it had). What came in is kept as `Server.Shared` / `Skill.Shared` and
  carried on in place of this computer's, so neither computer sends its
  own back over the other's (`TestServersLinuxIntoWindows`,
  `TestServersWindowsIntoLinux`, `TestServerPathInOtherHome`,
  `TestSkillFolderBetweenSystems`, `TestSkillFolderInOtherHome`). Not
  fitted: hook commands and an MCP server's env values beyond a home path
  (#8742).
- **Left out, by choice.** `library.Bundle.Without` names the parts a
  bundle leaves out (`PartSkills`, `PartMCP`; [`carry_parts.go`](../../internal/library/carry_parts.go)),
  and `Put` leaves this computer's of those as they are, so an empty list
  never reads as every one removed. A bundle that leaves one out is sealed
  as envelope version 2 (`sealVersion`); version 1, every file made before
  and every whole one since, reads as before, and a magpie before this
  refuses version 2 as "made by a newer magpie" rather than removing
  skills or servers. Every surface has the switch, on unless turned off:
  - Sync: `Config.Skills`, `MCP` (`*bool`, nil yes), under the form's
    Advanced while Library is ticked; `set skills=no mcp=no` in the CLI.
    This computer's choice, never in the setup text. A computer that
    leaves a part out neither reads nor writes it: `keepServersOwn` puts
    the server's part back into what goes up, and the file says `Without`
    only when every writer left it out. The preview names no item of it.
    `state.LibHere` records the choice; a part turned back on joins by
    name both ways (`library.Joined`, `turnedOn`): the server's come here,
    this computer's go up, this computer's winning a shared name, and the
    rest of the library is the newer side's as before
    (`TestSyncLeavesMCPOut`, `TestSyncFirstWriterLeftMCPOut`,
    `TestSyncSkillsOffAndBackOn`).
  - Export and Import: an Advanced fold under the ticks (`skills`, `mcp` in
    `/api/backup/{export,import}`); `magpie backup|restore --no-skills
    --no-mcp`. Import leaves this computer's of a part not ticked, from a
    whole file too (`TestBackupLeavesLibraryParts`,
    `TestBackupLibraryPartsRoutes`, `TestBackupRestoreLibraryPartsCLI`).
  - Back up by itself: `AutoConfig.NoSkills`, `NoMCP`, the "Skills and MCP
    servers" row (`/api/autobackup/set {skills, mcp}`). The backup made
    before a restore is whole, so its undo puts all of it back
    (`TestAutoBackupLeavesLibraryParts`).
  The GUI is checked by `sync-library-parts.test.cjs`.
- **Files already on a server** are version 1 and whole. Nothing changes
  until a computer turns a part off: its own stays, and the server's goes
  on for the others. Not handled: a part turned back on brings back what
  another computer deleted meanwhile, since there is no record of a
  deletion while the part was off.

## Backups by themselves

[`auto.go`](../../internal/backup/auto.go) writes the setup into a folder on
this computer on a schedule (jwaitq on Discord). `RunAuto` runs while the
gateway serves (`gateway.WhileServing`, wired in `internal/cli/main.go`) and
calls `AutoTick` every few minutes; tests call `AutoTick` with their own
clock.

- **Config:** `autobackup.json` beside the settings holds only what the user
  set (`Off`, `Hours`, `Keep`, `Dir`). Missing means on, every 24 hours,
  keeping 7, in `settings.Dir()/auto-backups` (not `backups`, which the
  library prunes). A config that can't be read or parsed makes no backup and
  shows the error; it is never read as the defaults.
- **Content:** `Collect(false, app)`, the manual export without keys, with
  the proxy settings blanked too, since nothing seals it: no passphrase is
  there on a schedule. Files are 0600 in a 0700 folder.
- **Format:** `magpie-YYYYMMDD-HHMMSS[-n]-{auto,restore}.json`, holding the
  bundle and its sha256. Each is written to a `.magpie-backup-*.tmp` and
  renamed into place. A file whose sum doesn't match, or a temp file, is
  never listed or restored; a name that doesn't match is never listed,
  restored or pruned. A file is a regular one, or on Windows an irregular
  one (a reparse point such as a cloud drive's placeholder); never a folder
  or a link (`autoFileType`).
- **Schedule:** a backup is due `Hours` after the newest, so a restart
  doesn't make one early; one whose bundle equals the newest's is not
  written.
- **Pruning** (`pruneAuto`, WuMark1218 on X): at every look of the
  schedule (every 10 minutes, made or not) and after each write, per reason
  (`-auto`, `-restore`), files at a backup's name are ordered by the stamp
  in their name; the newest `Keep` that read whole are kept and every file
  of that reason older than the last of them is removed, read or not. One
  that doesn't read whole and is newer than those stays (unknown). Before,
  only files that read whole were counted and removed, and only after a
  write, so a damaged pile, or the extra versions after Keep was lowered,
  stayed. Temp files over an hour old go too; other files in the folder are
  never touched.
- **Restore:** `AutoRestore(name)` first writes a `-restore` backup of what
  is here (and stops if that fails), then `Restore(bundle, All)`, which is
  additive: providers added since stay, each keeps its local key. Restoring
  the `-restore` file undoes it.
- **API:** `GET /api/autobackup`; `POST /api/autobackup/{set,choose,now,
  reveal,restore}`. `set` changes only the fields sent; `dir ""` is the
  default folder. Settings draws it under Sync's Export and Import from the
  lazy [`autobackup.js`](../../internal/gui/assets/autobackup.js).
  Its Versions row says how many and the newest (a state, kept in sight
  where Settings' hints rest out of it) and folds the versions, each with
  Restore…, until its name or that line is clicked; the fold is kept over
  redraws for the window's life (chen2652 on Discord,
  `auto-backup.test.cjs`). The status's `inside` says the folder is `settings.Dir()` or in it (letter
  case aside off Linux), the default included; Settings then says under the
  folder that a reinstalled system or a lost disk takes the backups too, and
  to pick one on another disk or a cloud drive's (two_2025. on Discord,
  magpie on C:). Keeping everything elsewhere is the Data folder's move
  (below) or portable mode (`internal/appdir`); docs/start's
  `#data-folder` gives all three (`TestAutoInsideMagpiesFolder`,
  `auto-backup.test.cjs`).
- **iCloud Drive** ([`icloud.go`](../../internal/backup/icloud.go),
  iTialx on X): on a Mac whose
  `~/Library/Mobile Documents/com~apple~CloudDocs` is a folder, the status
  has `icloud` and Change… opens the app's menu with iCloud Drive and
  Choose a folder…. iCloud Drive posts `set {icloud: true}` (`UseICloud`):
  `Dir` becomes `iCloud Drive/magpie/<computer>`, made then, the computer
  named as sync names it (`usage.Computer`, what a file name can't hold
  made `-`, else its id). Each Mac has its own folder, so one's schedule,
  pruning and list never take another's backups for its own; the full path
  is saved, so renaming the Mac later doesn't move it. Restoring on a new
  Mac is Choose a folder… on the old one's. `icloudPath` (the folder's path
  in iCloud Drive) names it "iCloud Drive › magpie › <computer>".
  Optimize Mac Storage's evicted files are a backup not read yet
  (`unread`, counted beside the versions, never "None yet"): a dataless
  file (`SF_DATALESS`, macOS 14 on) is not read, since that waits on the
  download under `autoMu`, and a `.<name>.icloud` placeholder (macOS 12
  and 13) stands for `<name>`, pruned by it. Each gets
  `brctl download` at most every ten minutes (`askDownload`) and is read
  at a later look. A read that fails for any other reason is unread too
  and not cached, so it is tried again; only a read, a damaged file or a
  newer magpie's is cached. A conflict copy (`… 2.json`) is at no
  backup's name. A folder in iCloud Drive with iCloud Drive gone (signed
  out) is an error, and nothing makes a plain folder in its place
  (`ICloudGone`; `icloud_test.go`, `auto-backup-icloud.test.cjs`).
- **Sign-ins:** off unless picked (`SignIns`, with `Passphrase`); see
  [Sign-ins, when picked](#sign-ins-when-picked).
- **Plugins:** ride the providers part. A restore of a file the user picked
  names the ones that aren't here before it installs them
  (`Bundle.NewPlugins`, what `provider.AddPlugins` would install, a git one by
  its address). Import asks `POST /api/backup/look`, which opens the file and
  puts nothing in, shows them under a ticked tick and waits for a second
  Import; another file or passphrase, or the file saved over since (it is
  read again at each Import), is looked at afresh. `magpie restore` asks once
  on a terminal; `--plugins` and `--no-plugins` answer without one.
  `Parts.Plugins` is the answer: the list that was shown, by the names
  `NewPlugins` gave, and what is installed is those of it that are in the file
  and still not here. Not given, it is none, and `Result.PluginsSkipped` names
  them: `POST /api/backup/import` without `plugins`, and `magpie restore` with
  no terminal and no flag (its passphrase piped in), where no one has seen the
  list. Restoring one of magpie's own automatic backups installs them and says
  which were added or failed. A plugin here is told from the file's by its
  package (`plugin.Name`): the same one from npm at another version, or the
  same repository at another ref, stays as it is and isn't named. A
  repository's package is known only once it is fetched, so one that is a
  plugin here from another address is named, then refused before `plugins/` is
  touched (`plugin.KeepHere`, `TestKeepHere`). A name is shown on one line, as
  text: one with a character other than printable ASCII is quoted
  (`shownSpec`, `ShownNames`).
  A plugin added from a folder or a file isn't in a file (`Carried`; a sync
  carries it beside the backup, see `locals.go` above):
  `WithPluginsLeft` names those in one the user makes
  (`Bundle.PluginsLeft`, names only, never a path; not in a sync's or an
  automatic backup's), so making it and restoring it both say so
  (`TestRestoreNamesPlugins`, `import-plugins.test.cjs`). In a sync,
  `AddPlugins` only adds, so a removal is
  `syncOnce`'s: it keeps the names both sides had after the last sync
  (`state.Plugins`), and a name one side has since lost is removed on the other
  (`pluginPlan`, `removePlugin`), however the providers part came out. One that
  can't be removed (its agent is on magpie) is tried again next sync. A plugin
  added on one side stays (dolacmeo on X; `TestSyncPluginRemovalSpreads`). Not
  yet: an older sync with no record (`state.Plugins` empty) removes nothing.
  A Git plugin's different ref or equivalent GitHub address resolves to the
  installed dependency's name (`plugin.Name`, `gitName` in
  [`store.go`](../../internal/plugin/store.go)). Such a spec change keeps the
  plugin, and a later uninstall propagates (`TestSyncGitPluginSpecs`, #8847).
- **Saved proxies:** ride the providers part (`Bundle.Proxies`, taken out of
  the settings), their passwords and SSH keys only when the providers' keys
  go. `bring` puts them in before the providers, as `backup.Restore` does, so
  a provider's, an account's or a model's `@id` choice resolves on the
  computer it comes to; sync, Restore from the server and Undo all go through
  it. They are merged (`settings.MergeProxies`): one with the same id takes
  the sent address, name and login, a keyless one keeping the password set
  here; one only here stays, so an Undo or a sync never takes a proxy away.
  A failover group comes with its proxies and their order; one sent by a
  magpie before groups (its first proxy's address, no members) leaves a
  group here a group while the address is the same (`TestSyncBringsAFailoverGroup`,
  `TestFailoverGroupInABackup`).
  Before #8634 `bring` left them out (ManTouMT), so a computer that joined
  then has the providers naming a proxy it lacks (`provider.ProxyGone`).
  A state from then has no `proxies` mark (`state.Proxies`); its next sync
  puts the server's file's proxies in once, though nothing changed on either
  side, and writes nothing up (`healProxies`, `TestSyncBringsSavedProxies`,
  `TestSyncPutsInProxiesOlderSyncsLeftOut`, `TestRestoreBringsSavedProxies`).
- **Memory:** on unless turned off (`Memory`), merged memory by memory in
  `syncOnce` after the sign-ins, never replaced as a part; see
  [Memory's backups and sync](memory.md#backups-and-sync).

## The usage history in a backup file

A backup file made by `magpie backup` or Settings → Sync → Export carries the
usage history unless `--no-usage` (or the Export form's tick) leaves it out
(JasonLeeForOnly on Discord: a server moved by backup and restore lost every
call). [`WithUsage`](../../internal/backup/backup.go) puts in `Bundle.Usage`:
the log's whole lines, its parts in `usage-archive/` and then usage.jsonl
([the log on disk](gateway-sessions.md#the-log-on-disk)), gzipped
([`LogBackup`](../../internal/usage/backup_log.go); a line still being
written is left out, and a part that can't be read fails the backup), their count, and the gzipped quota
history (`provider.QuotaHistoryData`), and the gzipped labels on sessions
(`labels.Data`; labels that can't be read fail the backup, as they would be
missing from it unsaid). `Collect` never adds it, so a sync, a
join and an automatic backup carry no usage: sync shares usage by day files
(`usage.go`), and an automatic backup would hold the whole log every day.
Routing history (debug data), `usage-others` (the other computers' days),
`usage-remote` (the days read through a Remote magpie) and
`repo-folders.json` (which repository each folder here belongs to) are never
in a backup file.

`Restore` with `Parts.Usage` (on in `All`; `magpie restore --no-usage` and
the Import form's tick turn it off) merges, never replaces:
[`MergeLog`](../../internal/usage/backup_log.go) appends the backup's lines
this log doesn't have, compared byte for byte as a multiset, so a line here
is passed over as often as it is here. Restoring the same file twice adds
nothing; two calls the old log had as the same bytes both arrive; a line
that isn't a JSON object is passed over. The labels are merged as sync
merges them (`labels.Merge`). Most of the log is read before the
gateway's log lock is taken, the rest under it, and the new lines are
appended with O_APPEND a few MB at a time after a newline if the log ends
in an unfinished line. Rows keep `Computer == ""`: they are this computer's
calls from then on, key spend caps included. Quota points merge with
`provider.MergeQuotaHistory`. `Result.Usage` is the number of calls added,
nil when the file has no usage (one made before, or with `--no-usage`),
which restores as before.

Not yet: where usage is also shared by sync, the old computer's calls are
in `usage-others` and, after a restore, in this log too, so they count
twice (#6987).

Tests: `TestBackupCarriesUsageHistory` (two homes, a restore twice, a
duplicate line, `--no-usage`), `TestOldBackupWithoutUsage`,
`TestUsageMergeKeepsLinesWhole` (an unfinished last line on both sides),
and `sync-signins.test.cjs` for the forms.

## Data folder on another disk

Settings › Sync's Data folder (CHENGJIAHEGOXIS and buhaodeshiyehao on X)
moves magpie's own files and cache to another disk, and back.
[`internal/appdir/move.go`](../../internal/appdir/move.go) does it:

- **What moves:** `appdir.Config()` and `appdir.Cache()` only, into
  `<picked>/magpie/config` and `<picked>/magpie/cache`. The agents' own
  folders (`~/.claude`, `~/.codex`…) and their session histories stay where
  each agent reads them. A link is left at each old path (a symlink, or a
  junction on Windows when symlinks need a privilege, as in #973), so every
  path magpie and the agents were given still works. A portable magpie is
  never moved.
- **Refused before anything quits** (`Target`): a relative path, a folder
  that isn't there, a `magpie` folder there with files in it, or a folder
  inside magpie's own folders.
- **Never under a running magpie.** `AskMove` writes `move-to.json` in the
  config folder. The GUI then starts itself again (`restartSelf`, the
  update path's relaunch) and quits; when another magpie serves the gateway
  (`magpie serve`, a launch agent), or for magpie web, it doesn't restart,
  and the row says the move waits. The next start runs `MovePending` in
  `cli.Main` before anything reads a file, after the old process is gone
  and only when no gateway answers. It is made once: a failure is not asked
  for again, and why is kept in `move-result.json` for the row.
- **Held on Windows (#7812):** there a folder can't be renamed while a
  process has a file in it open, and an agent keeps the MCP servers it
  started from `mcp-npm` for its whole session. `AskMove` refuses while a
  process this magpie didn't start runs from its folders (`HeldBy`, set by
  the cli on Windows from `proc.Family`, matched by command line in
  `Holding`), naming each one and what started it. At the move, after up to
  10s for what ran under the old magpie to end (`waitFree`), `movable`
  renames each folder to `<folder>.moving-check` and back before anything
  is copied; a refusal is a `HeldError` and nothing is touched.
  `Unreachable`, at every start, puts back a `.moving-check` left by a
  magpie that died between the two renames.
- **How:** within one disk, a rename. Across disks, a copy, and the old
  folder is put aside (`.moved`) until the link is made, then removed; a
  failed copy removes the half copy and leaves the old folder as it was.
  Moving back takes the link away and renames the folder home; across
  disks it puts the link back, copies to `<config>.moving` and renames that
  into place. The empty `magpie` folder on the disk is then removed. The
  config moves first: a cache that fails after it says so and leaves the
  config moved.
- **Other accounts (macOS, Linux):** every start makes the cache folder when
  it isn't there, and takes the config and cache folders from the other
  accounts on the computer (`KeepPrivate`,
  [`private.go`](../../internal/appdir/private.go): 0700; a group the user
  gave one keeps it).
- **Other accounts (Windows):** a drive other than the profile's lets every
  account on the computer read and change what is made on it.
  `makePrivate` makes the `magpie` folder there with permissions of its own
  (the user, administrators, SYSTEM), before anything is copied into it; an
  empty one another account made is made anew. `KeepPrivate`
  ([`private_windows.go`](../../internal/appdir/private_windows.go)), at
  every start and after a move, takes from the config and cache folders,
  wherever they are (a portable magpie's `data`, `XDG_CONFIG_HOME`), what
  the folder above gives everyone. What the user gives an account by hand
  stays. exFAT and FAT32 keep no permissions, and a share is its server's
  to guard: both are used as they are. The temporary folder is the user's
  own to place too (`TEMP=D:\Temp`): what magpie puts there (the Claude
  bridge's callback token, requests and replies on their way, the script an
  update runs as administrator) is made by `appdir.MkdirTemp` and
  `appdir.CreateTemp` ([`temp_windows.go`](../../internal/appdir/temp_windows.go)),
  the user's alone from the moment it is there, never by `os`'s
  (`TestTempsAreMadeHere`). The Claude bridge's work folder, whose name can
  be guessed, is `claude-work-<account's number>` there and used only when
  no other account made it or was let in (`appdir.OnlyMine`).
  The program itself is kept the same way
  ([`program_windows.go`](../../internal/appdir/program_windows.go)): see
  the installed copy in [gui-shell.md](gui-shell.md). A portable magpie takes
  `data`, `.portable` and `webview-profile` beside its exe only when no other
  account of the computer put them there (`appdir.TrustBeside`); otherwise it
  logs so and uses its usual folders.
- **Disk gone:** a link that leads nowhere is `UnreachableError`. `cli.Main`
  stops on it, with a native alert from the app (as #989), rather than
  starting an empty magpie that would write a new config over the link.
- **CLI:** `magpie data` says where they are; `magpie data move <folder>`
  moves at once with no gateway up, otherwise asks for it;
  `magpie data move --home` and `magpie data cancel`.

Routes: `GET /api/datafolder`, `POST /api/datafolder/{move,home,cancel,reveal}`
([`datafolder.go`](../../internal/gui/datafolder.go)). Tests:
`internal/appdir/move_test.go` (both disks, refused targets, a failed copy,
disk gone, once only), `held_test.go` (what holds the folders, nothing
copied when held, the check's leftover), `move_windows_test.go` (the
junction), `held_windows_test.go` (a file held open),
`TestDataFolderMoveRestarts` and `data-folder.test.cjs`.

## Sign-ins, when picked

A sign-in (a subscription account in logins.json, Codex's auth.json, a
plugin's sign-in in plugin-auth.json) stays on its computer unless the user
picks it, in each place on its own: Sync's **Sign-ins** tick, Export's
**With the sign-ins**, and Back up by itself's **Sign-ins in backups**. All
three are off by default, so an upgrade carries nothing new (qianxunji and
curtinp118 on Discord: a VPS restored from a backup had to sign in to every
subscription again). Import's **Bring in the sign-ins too** is on, since a
file has them only when it was made with them. Each place says beside the
switch that anyone with the file and the passphrase can use those accounts.

- **What goes:** [`provider.CollectSignIns`](../../internal/provider/signins_carry.go)
  takes magpie's own copies only (`carried`): not an agent's own account
  (`own`), not one in an agent's own home (`Home`), not a hidden row, not a
  `plugin:` row, not a retired built-in. Codex's live auth.json goes as its
  own record. Plugins' sign-ins come from [`plugin.CarriedAuth`](../../internal/plugin/carry.go).
  Each record has an id that names the account (agent, lower-case email and
  organisation; or the account key), its time of renewal and a hash; ids two
  rows share are left out on both sides, as no one can tell which is which.
- **Never carried:** a plugin's sign-in whose vendor spends a refresh
  token once. Two computers holding one copy race to renew it, and the
  vendor turns the loser away for good with no newer copy anywhere
  (#5583, skalitz-wolf). Such a plugin says so with its auth hook's
  `rotating` (`Provider.Rotating`); MiniMax Code and Qoder are known to
  (`rotatesKnown`). `CollectSignIns` leaves them out, and `records` leaves
  out one an older file carried, so a sync neither sends nor takes one
  and a Restore writes none. Each computer signs in to them itself
  (`TestCollectSignInsLeavesARotatingSignInOut`,
  `TestKnownRotatingSignInsStayWithNoPluginListed`). The file names them
  (`SignIns.Stay`, id → the plugin's name), and both ends say so:
  Export's answer (`signInsStay`) and `magpie backup` list them, and
  `RestoreSignIns` lists those not signed in here (`SignInsResult.Stay`,
  a rotating one an older file carried included) for Import, Back up by
  itself's restore and `magpie restore`. Before, a subscription served by
  a plugin only showed up again once signed in, so they looked lost
  (EKvan on Discord: WorkBuddy, Huawei Cloud, MiniMax and Qoder;
  `TestImportNamesTheSignInsLeftOnTheOtherComputer`,
  `TestRestoreSignInsNamesARotatingSignInItLeftOut`, `sync-signins.test.cjs`).
  The lines say they are still signed in where the file was made and name
  the move below as the way to bring them: the import's line used to ask
  to sign in "again" (再登录一次), which EKvan read as the import having
  signed those accounts out on the second computer.
- **Moved, when picked:** Export's Advanced (shown while the sign-ins are
  ticked, off by default), `moveSignIns` on `/api/backup/export` and
  `magpie backup --move-sign-ins` move those sign-ins instead: the file
  takes them and this computer lets them go (EKvan on Discord: dozens of
  accounts, each signed in with someone else's SMS code).
  [`provider.MoveSignIns`](../../internal/provider/signins_move.go) puts
  them in `SignIns.Moved` (not `Stay`), read under each account's renewal
  lock ([`plugin.StartMove`](../../internal/plugin/move.go), host.js
  `lockRenew`'s file, held and kept fresh until `Done`), so nothing renews
  one between the read and the let-go. Only once the file is written does
  `Done(true)` list the tokens, as hashes, in `plugin-auth.moved.json`
  (a value another sign-in here shares is left off) and then remove the
  entries still as read; a seal or write that fails is `Done(false)`, which
  changes nothing, and a removal that fails deletes the file written. Every
  host's `fetch` turns away a request carrying a listed token
  (`movedIn`): a request under way holds its sign-in in the plugin's
  memory, and a plugin that renews inside it with nothing stored (WorkBuddy
  under `client.auth.lock`) would spend it
  (`TestMovedSignInNeverRenewedHere`, `TestMoveWaitsForRenewal`,
  `TestMoveNotWritten`). The list is written twice, then
  `plugin-auth.moved.copy.json`, and a list that is there but doesn't
  read is never taken for an empty one: `readMoved` reads the copy and,
  with neither readable, fails the edit instead of writing over every
  earlier move; host.js `movedTokens` reads the copy, then the last list
  it read, and with none of them refuses every request until it reads
  again. Only the list's absence means nothing moved (#9744,
  `TestMovedListUnreadableIsNotEmpty`,
  `TestMovedSignInTurnedAwayWhenListUnreadable`). The file is envelope version 3, so a magpie before
  it says to update rather than drop them unread. `RestoreSignIns` puts
  `Moved` in as any plugin sign-in, one renewed later here kept, and takes
  their tokens off the moved list, so the file imported on the computer it
  came from gives them back (`TestMovedSignInsGoWithTheFile`,
  `TestRestoreMovedKeepsOneRenewedHere`). Exported again, the computer has
  nothing left to move. Imported on two computers, the two race as a copy
  would, which the done line warns of. A sync and an automatic backup
  never move.
- **Kept on the server for one computer, when picked** (migken,
  plugins#2476): Sync's Advanced has a tick under Sign-ins
  (`Config.SignInsPark`, `sign-ins-park` in the CLI), this computer's
  own choice and never in the setup text. With it, the sync's file
  carries this computer's sign-ins of `Stay`'s kind (`provider.Parkable`:
  rotating, not app-taken, not left out by `SignInsExcept`) in
  `SignIns.Parked`, by computer id with its name and when the set last
  changed, sent again whenever one renews ([`park.go`](../../internal/davsync/park.go),
  [`signins_park.go`](../../internal/provider/signins_park.go)). Nothing
  puts a parked set in by itself, since two computers holding one
  refresh token race as a copy would. Another computer is offered it even before Sign-ins sync is turned on
  there (`View.Parked`, a line under the sync's status with **Take them
  here…**, `magpie <kind> status`; a freshly reinstalled computer doesn't
  have to re-enable Sign-ins sync first to see or claim its parked set) and
  takes it only when asked (`davsync.TakeParked`, `take-parked` on
  `/api/davsync`, `magpie <kind> take <computer>`): in a sync, put in as
  `Moved` is, the set taken out of
  the file and a `SignIns.Taken` record left with the taken sign-ins'
  hashes. The computer they came from, at its next sync, lets go of each
  still as taken (`provider.LetGoTaken`: `plugin.StartMove`, their tokens
  on the moved list) and marks the record done; one renewed there since
  stays, and the copy taken is spent. The taker keeps its record
  (`state.Took`) and puts it back while not done, so an older magpie
  syncing meanwhile, which drops both maps, doesn't lose it; a record goes
  after 30 days (`TakenKept`). A computer that follows the server can't
  take, as it writes nothing the other would read. What is left is the
  window from the take to that next sync, which the confirmation names:
  take only from a computer that is gone or no longer used
  (`TestParkedSignInsTakenAndLetGo`, `TestParkedSignInRenewedSinceTakeStays`,
  `TestParkedSignInsOnlyWhenChosen`, `TestParkedSignInsOfferedAndTakenWithoutSignInsSync`,
  `sync-parked.test.cjs`). An automatic
  backup and an export don't park.
- **Taken from the vendor's app: never moved.** A sign-in that CodeArts'
  "Use the CodeArts Agent/Desktop on this machine" took from the vendor's
  app here (its access names `source` `codearts-agent-ide` or
  `codearts-desktop`, `appSources`) has no refresh token: the plugin
  renews it by reading that app's store again. Moved, it worked on the
  second computer until its access ran out, about two hours, and then
  asked to be signed in to again, while the first had let it go (EKvan on
  Discord: only CodeArts dropped, while WorkBuddy, Qoder and MiniMax moved
  fine). `CollectSignIns` names its subscription in `SignIns.Local`
  rather than `Stay`, `MoveSignIns` leaves it here, and the export's line
  (`signInsLocal`) and the import's (`SignInsResult.Local`) say to sign in
  on the other computer with the browser or that computer's app. One
  moved by an older file is still put in, and named the same way
  (`TestAppTakenSignInsStay`, `sync-signins.test.cjs`).
- **Sealed:** a backup or export seals them with the rest of the file. An
  automatic backup, which has no passphrase on a schedule, seals them
  alone (`SealData`) with the passphrase asked for as they are turned on,
  kept in autobackup.json (0600) beside the settings and never sent in the
  view (`Passphrase` says only that one is set). A backup whose sign-ins
  another passphrase sealed restores without them (`SignInsLocked`). Sync's
  file is sealed with sync's passphrase; nothing reaches the server in the
  clear (`TestSyncSignIns`, `TestExportCarriesSignInsWhenAskedSealed`,
  `TestAutoBackupSignInsSealedAndDeduped`).
- **Restore and import** ([`RestoreSignIns`](../../internal/provider/signins_carry.go))
  add an account missing here and update one only when the incoming copy
  was renewed later. Nothing here is removed. Before writing over a row it
  finds every row that could be the same account (same login, same refresh
  token, same id): with none it adds, with more than one it keeps them all,
  and with one it keeps it when it isn't magpie's own copy, is held, or is
  the account the agent itself is signed in with. Codex's auth.json is
  written (temp and rename, 0600) only where Codex is signed out
  (`TestRestoreSignInsNeverWritesAnOlderTokenOver`,
  `TestRestoreSignInsLeavesAnAmbiguousAccount`,
  `TestRestoreSignInsSignsCodexInOnlyWhereSignedOut`).
- **Settings left of a subscription nobody is signed in to.** The line that
  names a subscription the synced settings use with no account here
  (`View.SignIn`, `provider.NotSignedIn`) ends with **Remove these
  settings…**: with no account it has no row under Providers to remove it
  from, so its model picks stayed in the sync for ever (CyberCaius on
  Discord). `davsync.ForgetPicks` (`forget-picks` on `/api/davsync`,
  `magpie <kind> forget <id>`) removes them here (`provider.ForgetPicks`,
  only of ids `NotSignedIn` names) and syncs, which takes them from the
  other computers as any change to the providers does; one signed in to it
  goes back to the default models. No sign-in is touched. A computer that
  follows the server is refused (`TestForgetPicksReachesEveryComputer`,
  `TestForgetPicks`, `sync-sign-in.test.cjs`).
- **Sync** merges per record against the hashes of the last sync
  (`SyncState.SignIns`, [`MergeSignIns`](../../internal/provider/signins_carry.go)):
  the later renewal wins; a record one side removed is removed on the other
  only when that side still has it as of the last sync; otherwise the side
  that changed since wins, this computer when both did. `ApplySignIns`
  checks each row's hash again before it writes, so a renewal in between
  is kept. The bundle keeps `Stay` and `Local` from both computers, and the
  CLI's preview, the sync result and the GUI's sync row
  (`sync-sign-in-stay`) name the `Stay` and `Local` subscriptions that
  aren't signed in here, so a sign-in left on its original computer is not
  mistaken for a successful copy (#9861, Flandern on Discord). Each sync
  records the ids this computer kept (`state.SignInsKept`); one it no
  longer keeps (signed out, or now carried) is taken out of the server's
  `Stay` and `Local` (`SignIns.LetGo`), so the others stop being told
  about it (`TestSignInsLetGo`). A computer with the tick off
  sends no sign-ins, so the others remove nothing for it; turning it off,
  a Restore or a replaced server file clears the record of the last sync.
  An account used on two computers can be signed out on one when the other
  renews its refresh token, and the form says so
  (`TestMergeSignInsTheLaterRenewedStays`,
  `TestMergeSignInsRemovedOnlyWhenTheOtherSideRemovedIt`,
  `TestApplySignInsKeepsWhatChangedSinceTheMerge`,
  `TestSyncKeepsRotatingSignInStay`, `sync-signins.test.cjs`,
  `sync-sign-in.test.cjs`).
- **Left out here** (`Config.SignInsExcept`, provider ids; Ethereal499 on
  X): under the Sign-ins tick, **Not synced** picks subscriptions whose
  sign-ins stay on this computer. [`SignIns.Except`](../../internal/provider/signins_except.go)
  takes them out of what `collect` sends, and out of the server's before
  `MergeSignIns`, the preview and a Restore, so the server's are never put
  in and none here is removed for being missing there. `syncOnce` puts the
  server's ones back with `With`, so the computers that sync them keep
  them. An id names its `-plugin` sign-ins too. The choice is this
  computer's: the setup text doesn't carry it, and a setup without it
  leaves nothing out (`TestSyncSignInsExcept`, `TestSignInsExcept`,
  `sync-signins-except.test.cjs`; `magpie webdav set sign-ins-except=claude`).

## Agents' own settings, when picked

@Elizabe38532427 on X asked for Claude Code's and Codex's own settings to
go with a sync. [`library.CollectAgentFiles`](../../internal/library/agent_files.go)
reads Claude Code's `settings.json`, Codex's `config.toml`, Pi's
`settings.json` and omp's `config.yml` (or `config.yaml`) as leaf keys (`AgentFile`, `AgentKey`), and
`PutAgentFiles` writes them in. Each place picks them on its own: Sync's
**Agents' own settings** under Advanced (`Config.AgentFiles`, `set
agent-settings=yes`), Export's **With the agents' own settings**
(`backup.WithAgentFiles`), both off by default, and Import's **Bring in the
agents' own settings too**, on, since a file has them only when it was made
with them (`Parts.AgentFiles`). Back up by itself doesn't carry them.

- **Never carried.** Codex's auth.json and Claude's `.credentials.json` are
  never read. A key named for a secret (`secretPath`), a value that looks
  like one (`secretText`: `Bearer`, `Basic` or what redact's scrubber
  masks) and any object holding
  either are left out, with the credential helpers (`apiKeyHelper`,
  `awsAuthRefresh`, `otelHeadersHelper`…). So is what magpie writes and
  works out again on each computer: Claude's `env` and model keys, and a
  status line that runs magpie; Codex's `model*`, base URLs, profiles,
  providers and its status line feature; Pi's default provider and model;
  omp's `modelRoles`, `retry.fallbackChains`, `enabledModels`,
  `task.agentModelOverrides`, `defaultThinkingLevel`, `advisor`, `providers`,
  and `models` (`models.yml` is separate).
  A status line of the user's own goes as its command; the script it runs
  is not copied. Any value naming magpie, its
  data folder or the gateway's address is left out (`namesMagpie`), judged
  after the home folder is taken out of it, so a home named like magpie
  doesn't taint every path. What the Library carries (hooks, MCP servers,
  plugins, skills) and what belongs to one computer (Codex's `projects`,
  Pi's packages) are left out too. The rules are applied again as the
  keys are put in (`TestPutAgentFilesChecksAgain`), so an older or crafted
  file brings none of it.
- **Home.** A value under the home folder is carried with the home taken
  out and is put back under the other computer's home, in its separators.
  A command line is carried as written.
- **Put in, never taken out.** A key the incoming copy lacks stays here, a
  key here that magpie keeps (its model, its env) is never written, and a
  permission list (`permissions.allow`, `deny`, `ask`,
  `additionalDirectories`) is the union of both, sorted, so two computers
  settle. A key the incoming copy has and this computer has otherwise takes
  the incoming value. Before a file is written it is copied to
  `<magpie>/backups/<stamp>/<agent>/` (the newest 30 are kept); the import
  result names that folder. JSONC comments and TOML layout outside the
  changed keys are kept (`edit.KV`). A file that can't be parsed is left as
  it is and reported (`Problems`), and an agent with no folder here gets no
  file (`TestPutAgentFilesMerges`, `TestPutAgentFilesNoAgentNoFile`).
- **Sync.** `agentfiles` is a part of its own, listed by `c.parts()` only
  with the switch on, so a computer with it off neither sends nor takes
  them, keeps the server's, and is never told it left them out. The newer
  side wins the part as with any other; a computer that brings them in
  sends the union back up, so both end with each other's keys, and a
  second sync sends nothing (`TestSyncAgentFiles`). The preview lists them
  per key and never as removed, since nothing here is taken out. Undo puts
  back no file: the copies in the backups folder are the way back.

## GitHub constraints and errors

- The repository must exist and be private: `prepare` refuses one whose
  repository read doesn't say `"private": true`, since a public history hands
  every sealed version to anyone to guess the passphrase against
  (`TestGitHubPublicRepositoryRefused`). In an empty repository, the first encrypted
  backup initializes its default branch through the Contents API. When that
  API refuses it as too large, a short `README.md` in magpie's folder makes
  the first commit and the backup follows as the second. A selected
  branch other than the default must already exist. The token needs repository
  Contents read and write.
- Backups are `<prefix>/magpie/magpie.magpie-backup`; optional usage files
  live beside them under `usage/`. Each write or removal is one commit, and
  unchanged setup does not create another backup commit.
- A repository with commits is written through the Git Data API: a blob
  (up to 100 MB), a tree on the head commit's tree, a commit with the head
  as its parent, and a ref update without force. The Contents API's PUT
  refuses files well under that with 422 "the file is too large to be
  processed" (a 102-skill backup past ~19 MB, Discord). The file must still
  be at the version sync read, checked at the head commit, before the
  commit is built. A ref update that is not a fast-forward is built again on
  the new head, up to three times; if the new head changed the file it is
  `errChanged`. A branch deleted meanwhile is an error, never created.
- A blob goes up as base64 in one JSON body, a third larger than the file,
  and GitHub refuses a body well under the 100 MB a blob can hold: a
  50.8 MB backup (about 68 MB of body) got 422 "Sorry, your input was too
  large to process" (Zhang-Wei, Discord), while a 19 MB file's Contents
  PUT (about 25 MB of body) went through; GitHub documents no request
  size. So a backup over 16 MiB (`githubPart`) goes up in parts, in the
  same one commit: `magpie.magpie-backup.parts/1`, `/2`, … beside it, and
  at the backup's own path a short list of them (`githubParts`: format
  `magpie-backup`, version 2, `split: github-parts`, the total size and
  each part's blob SHA and size). The list's blob SHA is the version, and
  it names each part by blob SHA, so one version pins one whole set; a
  read downloads each part by that SHA, checks it, and returns the backup
  whole. A list that doesn't add up or a part that isn't the one named is
  an error, never a backup put together wrong. A write removes the parts
  the list at the head named and the new backup doesn't use, in the same
  commit, so going back to one file leaves no part behind. Backups up to
  16 MiB stay one file, as before.
- A blob's name is git's: `blob <size>\0` and the bytes, hashed in the
  repository's object format (`gitBlobSHA`). GitHub's create-repository
  form offers SHA-1 (the default) or SHA-256 (a preview, fixed when the
  repository is made; jack on Discord). A SHA-256 repository names every
  blob, tree and commit by 64 hex digits, so a write learns the format
  before naming a blob (`objectFormat`): from GET
  `/repos/{owner}/{repo}/hash-algorithm` (`hash_algorithm`: `sha1` or
  `sha256`), else from the branch head's length (40 or 64 hex). A rate
  limit there, or neither answered, writes nothing. A list of parts names
  them all in one format, and a read checks each part with the hash its
  name's length says. Before this, every Git Data API write to a SHA-256
  repository failed with "GitHub stored a different blob than the one
  sent".
- A magpie from before parts opens the list as a backup with version 2
  and no key derivation, and stops with "made by a newer magpie; update
  magpie" — not `ErrCorrupt` or `ErrNotBackup`, so it neither rebuilds
  over it nor offers to replace it. A backup in one file, from any
  magpie, still reads.
- Tokens are separate from the library's GitHub token, sent only to
  `https://api.github.com`, and must differ from the encryption passphrase.
  Repository history retains older encrypted versions.
- Every commit sync makes, through the Contents API (an empty
  repository's first write and its `README.md`) and the Git Data API alike,
  names its author and committer (`commitAs`, `github.who`). With neither
  sent, GitHub made them the token's owner, and every sync counted in their
  contribution graph (IceCodeNew, #4579). GitHub credits a commit to the
  account its author email belongs to, so the default is GitHub Actions'
  bot (`DefaultCommitName`, `DefaultCommitEmail`: `github-actions[bot]`,
  `41898282+github-actions[bot]@users.noreply.github.com`, a Bot account no
  one can sign up as), never a made-up noreply address someone could own.
  `Config.GitName` and `GitEmail` name another, a GitHub App's bot most
  likely (`<slug>[bot]`, `<app id>+<slug>[bot]@users.noreply.github.com`);
  the token still writes, so the App needs no key of its own. Both or
  neither: a name with `<`, `>` or a line break, or an email that isn't
  shaped as an address, is refused by `newGitHub`, so `Configure`, Preview
  and each sync check it. Empty is the default, so a `sync.json` from before
  it commits as the bot with no save, and the default typed in is kept as
  empty. The identity is GitHub's own: kept with GitHub's server when sync
  moves to another kind (`Server`), carried by the setup text, dropped for
  WebDAV and S3, and not part of `stateKey`, so changing it makes no new
  backup. Settings › Sync shows it under Advanced, GitHub only, prefilled
  with the default (`View.CommitDefault`) and with Use default once
  changed; the save posts `gitName`/`gitEmail` only when it isn't the
  default or wasn't before. The CLI: `magpie github set commit-as="name
  <email>"`, or `commit-as=default`.
- Repository and branch access is checked before a file's 404 can mean
  "no backup yet." Failed reads and malformed metadata fail sync.
- Only the ref endpoint's explicit `409: Git Repository is empty.` allows
  initialization, after repository access and the default branch are checked.
  The initial write omits `branch` so GitHub creates its default branch; other
  conflicts and missing branches are not treated as an empty repository.
- Large files and parts are downloaded by blob SHA, preserving the version
  that was read. Sync files are limited to 64 MiB in all (four parts), the
  bound the library's skill budget is sized for. Usage listing fails at the Contents
  API's 1,000-file limit rather than treating a truncated list as complete.
- A stale SHA, a backup another commit changed, or a racing initial
  creation returns `errChanged`. Other 422
  responses stay actionable errors. Authentication, permission and branch
  failures remain distinct from missing files. Rate limits use sync backoff.
- The request archive goes to the bucket only when sync has one: an S3
  bucket or an Azure Blob container (`SyncBucket`). Its objects are
  separate from the encrypted setup and usage files. In the bucket it is kept
  to `RequestArchiveMB` (1 GiB unless set; synced, as every computer writes
  the one bucket) by `gateway/archive_bucket.go`: the oldest calls past it
  are removed, down to a tenth under it. Only names of `ArchiveName`'s shape
  under `<prefix>/magpie/archive/` are counted or removed, never the backup,
  usage or another key. The serving magpie lists the archive once, two
  minutes after it starts, whether the archive is on or off, so a bucket
  grown before the cap (18 GB in a month for an R2 user on X) is brought
  under it on update. After that uploads are counted, and the bucket is
  listed again only once a tenth of the size has been uploaded since
  (`TestRequestArchiveKeptUnderItsSize`,
  `TestBucketArchiveBroughtUnderItsSizeAtStart`,
  `TestBucketArchiveListedPerTenthUploaded`). With no bucket the same
  files are kept on this computer instead (`gateway.DiskArchive`, in
  `<settings.Dir()>/request-archive/<date>/<id>.json`, written through a
  temporary file and renamed, 0600), under its own switch,
  `RequestArchiveLocal`. That switch and its size, `RequestArchiveLocalMB`
  (1 GiB unless set; the oldest calls are removed first past it), are in
  `KeepOwn`, so sync never turns on writing bodies to another computer's
  disk, and `RequestArchive` synced from a computer with a bucket keeps
  nothing on one without (`TestArchiveNeverOnDiskUnasked`,
  `TestRequestArchiveLocalIsThisComputers`).

Calls are saved one after another, each masked first, so a burst (refusals
tried again, requests an agent gives up on) waits its turn: up to
`archiveQueue` (512) calls and `archiveQueueBytes` (1 GiB) of bodies, each
body's file closed while it waits (`spool.park`). Those files, and the others
the gateway makes in the temporary folder, hold bodies not masked yet. A
magpie quit or killed leaves them there, so the next one removes those a day
old as it starts and each hour (`gatewayTemps` in
[`temp_sweep.go`](../../internal/gateway/temp_sweep.go), which
`TestEveryGatewayTempIsSwept` holds to every such file). It was 16 calls, and the
rest of a burst was dropped with only a line in the log while their rows
named an archive (cxzlw on Discord). `ArchiveMissing` says of a name whether
it is waiting, was dropped or failed to save (the last 512 lost are
remembered, until magpie restarts), and a row's archive that can't be opened
says that (`archiveMissing` in
[`internal/gui/archive.go`](../../internal/gui/archive.go)). A failed or
canceled call is archived as one that went well (`TestArchiveKeepsABurst`,
`TestArchiveSaysWhyACallIsMissing`,
`TestArchiveKeepsFailedAndCanceledCalls`).

A library skill turned off on one computer (`OffHere`, see
[library](library.md)) stays off there alone: the library part never carries
it, and putting another computer's library keeps it, so the others keep the
skill on and a sync from them doesn't turn it on here
(`TestSkillOffHereThroughSync`, two computers through the fake S3).

An MCP server kept to one computer (`Server.Local`, see
[library](library.md)) is never in the library part, so it never reaches
another computer by sync or backup file. Putting another computer's library
keeps it, and a server of the same name from there goes to `Library.Away`,
given to no agent here and carried on unchanged, so neither computer's sync
removes or replaces the other's (`TestLocalServerThroughSync`, two computers
through the fake S3; `TestRestoreKeepsLocalServer` for a backup file).

The library part carries the library's subagents (`library.Bundle.Subagents`,
see [library](library.md)), by sync and backup file alike: the receiving
computer writes them into its agents when it puts the library, and records
what it wrote there itself, so `Applied` never travels and a file the user
edited stays theirs. A bundle from a magpie before subagents were carried
has no list and keeps this computer's; an empty list takes them out. A
library with none hashes as it did before, so upgrading syncs nothing
(`TestSyncSubagents`, `TestNoSubagentsHashAsBefore`,
`TestBackupFileCarriesSubagents`).

The hooks go the same way (`library.Bundle.Hooks`): each computer writes
them into its agents beside the user's own hooks and records its own
entries, an older bundle with no list keeps this computer's, and a library
with none hashes as before (`TestSyncHooks`, `TestNoHooksHashAsBefore`,
`TestBackupFileCarriesHooks`).

The groups the user made of the skills go too (`library.Bundle.SkillGroups`,
#8410): the receiving computer takes them in place of its own and keeps
only the skills it has, an older bundle with no list keeps this computer's,
and a library with none hashes as before. A library with groups is a change
at its first sync after the upgrade, which carries them (`TestSyncSkillGroups`,
`TestNoSkillGroupsHashAsBefore`, `TestBackupFileCarriesSkillGroups`).

billion-context's own config, `billion-context.json` (`library.Bundle.Bili`,
see [library](library.md)), goes in the library part by sync and backup file
alike: the text as written, comments kept, with magpie's summary recipe at
the canonical gateway address, put back at this computer's gateway when it
is written, so two computers on different ports don't trade it back and
forth. A file bili can't read, or one over 1 MiB, is not carried, so it
never arrives as empty; a bundle without it leaves this computer's alone.
Before a carried file replaces a different one here, this computer's is
kept with the backups. Its credential store, `<config>.summary-credentials.json`,
is never carried: the computer that writes magpie's recipe saves its own
gateway key there. A file naming a DSN is left out of a keyless backup
file (`WithoutSecrets`). A library with no such file hashes as before, and
running bilis are asked to reload after one is written
(`TestBiliFileCarried`, `TestBiliFileNotCarriedUnreadable`,
`TestBiliFileDSNNotInKeylessBackup`, `TestBiliFileInLibraryPart`). A sync's preview names it as
the file `billion-context.json`, added, changed or removed
(`TestBiliFileInPreview`).

Claude Code's own plugins, the ones installed through its `/plugin`
marketplaces (`library.Bundle.ClaudePlugins`,
[`claude_plugins.go`](../../internal/library/claude_plugins.go)), go in the
library part too. What goes is each marketplace's source (from
`plugins/known_marketplaces.json` and settings.json's
`extraKnownMarketplaces`, with only `source` and `autoUpdate` kept) and the
plugin ids settings.json's `enabledPlugins` has on, under
`CLAUDE_CONFIG_DIR` when it is set. `installLocation`, `installPath` and the
downloaded code in `plugins/marketplaces` and `plugins/cache` stay: they are
this computer's, and Claude Code fetches them again from the sources. A
marketplace from a local folder or file, or one whose source has a user or
token in a URL or request headers, is not carried, and neither are its
plugins. Claude Code adds `claude-plugins-official` itself, so only its
plugins go. On the other computer they are added to settings.json's
`extraKnownMarketplaces` and `enabledPlugins`, the setup Claude Code
installs from at its next interactive start (tried with 2.1.319 in a
sandbox; `claude -p` does not install). Claude Code's own
`known_marketplaces.json` and `installed_plugins.json` are never written.
The file is patched in place (comments and other keys kept) and renamed in
from a temporary file, and the one it replaces is kept with the backups.
It only adds: a marketplace known here under that name, and a plugin with
any value here (turned off too), stay as they are, so a plugin removed on
one computer is not removed on the others. A settings.json either side
can't read is neither carried as none nor written over. A computer with no
such plugins carries none and hashes as before (`TestClaudePluginsCollected`,
`TestClaudePluginsNoneOrUnknown`, `TestClaudePluginsPut`,
`TestClaudePluginsInLibraryPart`). The preview names each marketplace and
plugin (`TestClaudePluginsInPreview`).

The Library's own Claude plugins (`library.Bundle.Plugins`,
[`plugin_carry.go`](../../internal/library/plugin_carry.go), #6685) go in
the library part as one record each, never as their parts: a plugin from a
GitHub or git link as its source, which the other computer installs from
itself, and one from a folder (or a link holding a sign-in) with its files.
The other computer makes the parts again, each naming its own plugin
folder, removes a plugin the bundle lacks, and keeps one it can't fetch yet
as pending, with a problem. An empty list hashes as a bundle from before
plugins were carried, and a bundle without the list leaves this computer's
plugins alone. The preview names each plugin, its files as one digest
(`TestSyncLibraryPlugins`, `TestNoPluginsHashAsBefore`).

A library skill from GitHub or a git repository goes in the library part as
its source too (#5715, [`skill_carry.go`](../../internal/library/skill_carry.go)),
and the other computer fetches it itself, so a big skill no longer counts
against the 64 MiB. What a sync still leaves out is said, never a silent
success: `state.LibraryLeft` names the skills and plugins whose files were
too big to go (or that this computer never had, `Skill.Missing`), and
`state.LibraryProblems` what the last sync that brought the library in
couldn't put here (a skill not fetched from its source yet, one kept as it
was changed here). `Status` gives them as the view's `libraryLeft` and
`libraryProblems`, dropping a problem settled since (`library.Unsettled`:
Update fetched the skill), and Settings › Sync shows them in red under the
status (`askPreviewRows` in syncfiles.js; `TestSyncSkillsBySourceAndLeftOut`,
`sync-library-left.test.cjs`). `magpie webdav` (and `s3`, `azure`, `drive`,
`github`) prints both under its status too (`libraryLines` in
webdav_cli.go), for a computer with no window. A restore (`backup.Restore` through the
restore and plan paths) doesn't record them yet.

Skill and local plugin files carried by `readSkillsMax` leave dependency
directories and Python bytecode on the computer that installed them
(`#7952`, `fromInstall` in `skill_changed.go`): they use no file budget,
appear in neither `Files` nor `Left`, and are omitted from Remote magpie's
shared library too
Lock files are kept because the skill may ship them and `npm ci` needs
them to rebuild dependencies on another computer
Old `Skill.Missing` records for installation files are no longer carried
on as `Left`; source files and assets that exceeded the budget still are
An unchanged skill keeps the receiving computer's local installation
Replacing a changed skill retains the existing restore behavior; its
dependencies may need installing again there
`TestCarryLeavesInstalledFilesLocal`, `TestCarryInstalledFilesTakeNoBudget`,
`TestCarryOldMissingInstalledFilesStayLocal` and
`TestCarryPluginLeavesInstalledFilesLocal` exercise these cases

## Verification

```sh
go test -tags nogui ./internal/davsync ./internal/library ./internal/backup
go test -tags nogui ./internal/cli -run 'TestGitHubCmd|TestWebdavCmd|TestS3Cmd|TestAzureCmd|TestDriveCmd|TestCommitAsArg'
node --test internal/gui/tests/github-sync.test.cjs internal/gui/tests/sync-commit-as.test.cjs internal/gui/tests/s3-sync.test.cjs internal/gui/tests/azure-sync.test.cjs internal/gui/tests/gdrive-sync.test.cjs internal/gui/tests/sync-other-kind.test.cjs internal/gui/tests/sync-follow-server.test.cjs internal/gui/tests/sync-agentfiles.test.cjs
```

`TestGitHubEmptyRepository` covers the first encrypted backup initializing an
empty repository and an unchanged second sync. `TestGitHubEmptyRepositoryFailures`
covers missing branches, unrelated ref conflicts and another computer winning
the initial write. `TestGitHubLargeBackup` writes a 21 MB backup past a fixture whose Contents
API refuses it, as one commit, and reads it back by blob SHA.
`TestGitHubBranchMovedMeanwhile` covers a head that moved before the ref
update, and `TestGitHubEmptyRepositoryLargeBackup` a large first backup.
`TestGitHubSplitBackup` writes a 50.8 MB backup past a fixture that refuses
a blob over 24 MiB, as four parts in one commit, reads it back byte for
byte, then goes to two parts and back to one file with no part left.
`TestGitHubOneFileBackupStillReads` reads a 30 MB backup in one file and
replaces it with parts; `TestGitHubPartsOlderMagpie` checks the list stops
an older magpie as a newer magpie's backup; `TestGitHubPartsDamaged`,
`TestGitHubPartsBranchMovedMeanwhile` and
`TestGitHubEmptyRepositoryPartsBackup` cover a bad list or part, a moved
head (each blob sent once) and an empty repository;
`TestGitHubSyncLargeLibrary` syncs a library that seals past one request
to a second computer.
`TestGitHubSHA256Repository` and `TestGitHubSHA256Sync` run the same
writes, parts, usage files and a second computer against a SHA-256
fixture; `TestGitHubObjectFormatFromHead` covers a server without the
hash-algorithm endpoint, a rate limit on it and an unknown format, and
`TestGitHubPartsListFormats` a list in each format, mixed or malformed.
`TestGitHubNotBackup` covers backend-specific recovery
advice when the repository holds an empty or foreign file.
`TestGitHubCommitsAs` checks the author and committer of the Contents
API's first commit and the Git Data API's next, by default, from a
`sync.json` from before the choice, with the default typed in, with a
GitHub App's bot and for a backup in parts; `TestGitHubCommitAsChecked`
covers refused identities, WebDAV dropping it, Status, the setup text and
the server kept for moving back; `TestCommitAsArg` the CLI's `commit-as`;
`sync-commit-as.test.cjs` the form.

`TestAzureSharedKeyVectors` checks Shared Key against Azure's documented
string-to-sign and against signatures computed apart from the code
(openssl), the emulator's doubled account in the path included.
`TestAzureSync` syncs two computers through a fake Blob service that
checks every request's SAS signature or recomputes its Shared Key one, and
a race between them; `TestAzurePut`, `TestAzureErrors` and
`TestAzureUsageListingMustFinish` cover conditional writes, expired or
refused tokens and throttling, and a listing that never ends;
`TestAzureArchiveBucket` the request archive; `TestConfigureAzureSecret`
which secret is kept; `TestAzureCmd` the CLI; `azure-sync.test.cjs` the
form, with a SAS URL and with an account key. No test reaches Azure, and
none was run against a real account: a container's firewall, a stored
access policy or a SAS without List is only as the docs describe it.

`gdrive_test.go` runs against a fake of Google's token endpoint and Drive
v3: `TestGDrivePut` and `TestGDriveChanged` upload, replace and refuse a
stale write; `TestGDriveFirstWrites` two first writes at once, a later
twin and twin folders; `TestGDriveTokenRefresh` and `TestGDriveRevoked` an
expired access token, a revoked sign-in and a refused client;
`TestGDriveHalfRead` a download whose md5 doesn't match, a failed download
and a listing cut short; `TestGDriveUsageListingMustFinish` a page token
repeated or a later page failing; `TestGDriveErrors` Google's errors said as what
to do; `TestGDriveSignIn` the loopback flow (state, PKCE, scope, a preview
that doesn't take it, Drive left unticked, the port closed on cancel);
`TestConfigureGDriveSecret` the sign-in kept for its account only;
`TestGDriveSync` a whole sync through the fake; `TestGDriveUnavailable`
and `TestDriveCmdWithoutClient` a build without the client;
`gdrive-sync.test.cjs` the form. None reaches Google, and
none was run against a real account or magpie's real client, which has to
be registered first.

Go tests use `testenv` homes and HTTP fixtures. Browser tests use isolated
API fixtures in Chromium and WebKit. A live GitHub write requires a test
repository and token; fixture tests do not establish that a particular
account's permissions or repository rules allow commits.
