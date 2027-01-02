# Gateway Session Aggregation

The Sessions API combines file-backed native sessions with a read-only
projection of gateway usage records. A gateway session identity is exactly
`AgentOf(record.Agent) + record.Session`, where the session is the one the
client sent (`X-Magpie-Session`, or its own session header), whatever it starts
with. The response returns that id in `X-Magpie-Session`; listed browser
origins can read this header through CORS. magpie never makes up an id for a
request without one, so such a request has no session and its text is not
recorded: text kept under an id nothing lists couldn't be opened. Prompt text,
caller keys and network addresses are never used to guess conversation ownership,
with one exception, Qoder's below, where the prompt is matched against the
session files the agent itself wrote.
So the configs magpie writes have each agent name its session: Pi's provider
block sets `compat.sendSessionAffinityHeaders` (`x-session-affinity` on Chat and
Messages; Responses sends `session_id` anyway), and omp 16.0.6 and later gets
`compat.promptCacheSessionHeader: x-session-affinity`. A user's own
`sendSessionAffinityHeaders` is kept (`piBlockKept`). Verification:
`TestPiNamesItsSessionToTheGateway`, `TestOmpNamesItsSessionToTheGateway`.
Older ledger records without `Session` remain excluded. The projection is
computed from the usage ledger and is not persisted. Window projections and
routing summaries reuse versioned log snapshots; appends and rewrites invalidate
them, and price/provider changes also invalidate priced projections. Single-session
lookups use the cached identity index. Native exclusions are applied per caller.
The kept projection goes with Usage › Sessions' stats, once no page has
asked for two minutes or the app's page has gone away (`letGoStats`,
`usage.ForgetGatewaySessions`); the next ask counts the ledger again. It was
kept for the life of the process, and the start's warm-up builds it, so an
idle app held it too: ~90 MB of a 140 MB idle heap over 250k calls in 17k
gateway sessions (`TestForgetGatewaySessionsLetsGo`, `TestIdleStatsLetGo`).
It also goes three minutes after its last reader, whoever built it
(`gatewayKept`, `TestIdleGatewayProjectionLetGo`): the hourly distilling and
the Sessions page's list ask for no stats, so the stats' clock never ran. A
search and a delete don't build it: they only need which sessions there are
and when each was last used, and count that alone (`usage.GatewayLasts`, a
name and a time a session, its full blocks counted once;
`TestGatewayLastsAreTheProjections`, `TestSessionsSearchEveryAgent`).
The warm-up builds it only while the Sessions or Usage built-in is on, the
pages that show it (`warmSteps`, `pageShown`, `TestWarmUpOnlyForPagesShown`).
It reads the Usage page's calls first and counts the stats after them, so the
stats it keeps aren't held beside the whole history's calls
(`TestWarmUpCountsStatsLast`).
It runs only when the indexes on disk may be far behind: when they were
written in another format (`warmFormats`: `usage.IndexFormats` and
`sessions.IndexFormat`, noted in the `warmed` file beside them), or more than
a day ago. An update that writes them the same way isn't one
(`TestWarmUpNotForAnUpdate`, `TestIndexFormatsNameEachIndex`,
`TestIndexFormatNamesEachParse`). A new index with a format of its own is
added to those names.

WorkBuddy and CodeBuddy Code name their conversation in `X-Conversation-ID`.
The gateway reads it as a native session header, after the existing native
headers; `X-Magpie-Session` still overrides the recorded session without
changing its native identity. The per-turn `X-Conversation-Request-ID`,
per-message `X-Conversation-Message-ID` and `X-Parent-Conversation-ID` do not
identify the current session. This lets Routing group requests by the same id
the native WorkBuddy session reader already knows; old requests without a
recorded session remain unnamed. See `TestWorkBuddySessionHeader`,
`TestWorkBuddySessionThroughGateway` and `TestRemoteMagpieKeepsTheSession`.

Qoder's CLI (qodercli, qoderclicn) named its session in `session-id` up to
1.1.81; 1.1.82 sends no session at all (coderlee233 on Discord). For a request
from Qoder or Qoder CN (by its agent token) on this computer that names no
session, `qoderSession` ([`qoder_session.go`](../../internal/gateway/qoder_session.go))
finds the session in Qoder's own folder (`sessions.QoderDir`): of the session
files written in the last 24 hours (`projects/<project>/<id>.jsonl` and a
recent one's `<id>/subagents/agent-*.jsonl`, whose lines name the parent
session), the one whose typed prompts (`user` lines with `humanInput`, or
`origin.kind` human) appear most in the request's user text, Qoder's
`<system-reminder>` blocks left out; of equal ones, the file written last. A
turn holds every prompt of its session, a subagent's turn the Agent tool's
prompt, a title call the latest prompt or a transcript, a suggestion call
"User: …". The id goes on the request as `session-id`, and in the caller
passed to a remote magpie, so it is recorded, titled and grouped as 1.1.81's
was. Files are read incrementally (whole lines only) and listed at most once
a second, again at once when nothing matches; a side call (no tools) nothing
matches is held up to 600 ms, since Qoder asks the first title as the prompt
is sent, before it writes the file. A request that names a session is left as
it came. Verification: `TestQoderRequestsFindTheirSession`,
`TestQoderSamePromptTwoSessions`, `TestQoderFirstTitleBeforeItsFile`,
`TestQoderSessionThroughGateway`, on qodercli 1.1.82's own requests and files
(`testdata/qoder-1.1.82`).

Claude Code names its session in the Messages body as well, in
`metadata.user_id`: 2.x as a JSON string
(`{"device_id":…,"account_uuid":…,"session_id":"<uuid>"}`, 2.1.316 with
`parent_session_id` and `CLAUDE_CODE_EXTRA_METADATA`'s members beside them),
1.x as `user_<hash>_account_<uuid or nothing>_session_<uuid>`, which was its
only session (1.0.100 sends no session header). A client speaking for Claude
Code may send the body without the header (gakiclin1 on X). For a Messages
request (and count_tokens) whose headers name no native session,
`claudeBodySession` ([`claude_user_session.go`](../../internal/gateway/claude_user_session.go))
puts the JSON form's `session_id`, else the older form's part after
`_session_`, in magpie's own `X-Magpie-Claude-Session`, the last of the
native session headers, and in the caller passed to a remote magpie, before
`keySessions` counts it and before a clone is told. So it is recorded,
routed, held by affinity and sent as the conversation id (plugins, Kilo,
Zen, Mistral) as Claude Code's header is. Every agent's header still wins,
`X-Magpie-Session` still overrides it, the body goes on unchanged, and as an
`X-Magpie-` header it never reaches a vendor. A key-limit refusal, written
before the body is read, has no session. Verification: `TestClaudeUserSession`,
`TestClaudeBodySessionScope`, `TestClaudeUserSessionThroughGateway`.

DSH names its session in `x-deepseek-harness-session-id`, read the same way
after the others, and marks a request that compacts its context with
`x-deepseek-harness-compact` (#2505). `callKind` records such a call as
`compact`, the Requests list's Compaction; a value of `0`, `false`, `no` or
`off` is no mark, and a request without one is never taken for a compaction
by its prompt. `passOnCaller` sends the mark on to a remote magpie beside
the session, and no vendor is sent either (`TestDshMarksSessionAndCompaction`).
Both are read on Messages and Responses as on Chat Completions, which a
user's own llm-deepseek row pointed at magpie relies on (#3298,
`TestDshMarksOnEveryRoute`).

Grok Build names its session in `x-grok-session-id`, read the same way after
the others (`sessionIn`). A turn's requests carry the session's id, also after
the session is resumed, and so does the title Grok asks with the whole
conversation; all of them send `x-grok-conv-id` alike. A subagent's requests
carry an id of their own, and nothing in them names the session that started
it. The id is the name of the session's own folder (`sessions/<cwd>/<id>`), so
a session seen through the gateway and its native row are one. Two requests
name no session and are told apart by how they open, as before: the one Grok
sends before a session exists, whose header is empty, and the summary it asks
after a turn, which sends the session's id with a conv id of its own
(`turn-summary-…`) on the turn's own model. Named for the session, the
summary's short answer would be kept as the conversation's (the account's
record under `stickKey`) and the next turn would be routed as if little were
cached. Without the header every Grok conversation was known only by its
opening, and Grok opens every conversation with the same message (`<user_info>`
and `<rules>`, context alone, which `userWords` takes for the user's): all the
conversations started in a folder on one day were one conversation, a subagent
was its lead, and a plugin's fetch was told no session
(`TestGrokBuildNamesItsSession`, on grok 1.0.89's and 1.0.92's own headers and
first message; `TestPluginToldTheSession` checks the plugin fetch). Everything
that goes by the session an agent names goes by
Grok's from then on: the conversation an account is kept for, the usage
record's session and its By session views, a recorded gateway session, the
turn-done alert, what a provider's header template is given as the session,
and the hop to a remote magpie, which is sent the header as it is the others'
(`TestRemoteMagpieKeepsTheSession`). The accounts kept in `affinity.json`
under the opening's hash are not carried over: a Grok conversation begun
before the upgrade is, at its next turn, a conversation not seen before, and
can choose an account anew, once. Usage recorded before is not backfilled.

When the same identity is present in a native session, the native session wins
and the gateway projection is omitted. A native session can stand for more
than its own key (`sessions.GatewayKeys`): Raft's (slock's raft-computer)
agents run Pi in their folders under `$SLOCK_HOME` (else `~/.slock`,
`%USERPROFILE%\.slock` on Windows), `agents/<id>/.pi-sessions/` and
`.builtin-sessions/`, Pi's SDK files read as agent `raft`
([`raft.go`](../../internal/sessions/raft.go)). Raft's Pi reads the user's
own Pi folder, so through magpie it says it is Pi, and a Raft session is
the gateway's `pi|<id>` too: in `MergeExternal`, the stats' native keys,
the GUI's list and Via, and `NativeIDs` for `pi`. Raft's sessions are
listed, read and deleted as Pi's (one file to the trash, nothing beside
it; Raft starts afresh without it), with no resume command, no carry and
no trace export (the gateway's Pi identity has those calls). Verification:
`TestRaftSessions`, `TestRaftIsPiToTheGateway`, `TestRaftDeleteRestore`,
`TestRaftSlockHome`. An omp session stands for its subagents and advisor
too (`Session.Subs`, `subIDs` in
[`sessions.go`](../../internal/sessions/sessions.go)): each one's file in
the session's artifacts folder (`Kid.jsonl`, `__advisor.jsonl`) has a
header id of its own, and omp sends that id, not the main session's, in
`x-session-affinity`. The file's calls are counted in the main session, so
the gateway's `omp|<sub id>` is its own in the same places as Raft's `pi|`
key, and is never a second session counted again (Jumy, Discord 10-30:
`TestOmpSubagentsAreTheSessionsToTheGateway`,
`TestOmpSubagentCountedOnceWithTheGateway`). A Pi session stands for the
subagents pi-subagents ran for it the same way: each runs as a Pi of its
own, its file `<run id>/run-<n>/session.jsonl` (async and parallel runs a
folder deeper) in the folder named for the lead's file, or under the
`defaultSessionDir` of `extensions/subagent/config.json`, where its
header's `parentSession` names the lead's file (`piFilesIn`,
`piSubagentFiles` in [`pi.go`](../../internal/sessions/pi.go)). Its calls
are the lead session's, on its own model and provider, and the lead's
`subagent` tool result, which carries their usage summed, counts nothing
once those files are read (`piSubagentsRead`). Before, a lead on magpie's
entry left a DeepSeek subagent on no page: its files went unread and the
sum went under the lead's model, the gateway's to count (nzvzbmz78932 on
X, `TestPiSubagentCalls`). A Claude Code session's
copies (`Copies`) are among its keys the same way. A ZCode session stands
for its bare id too: a request names it by the id its database gives with
a prefix stripped (`sess_…`, a subagent's `sess_subagent_agent_…`:
`zcodeBareID`), its own as well as its forks' and subagents' (their files
are in its group, `Subs`, and `idInFile` reads their ids). Without it a
ZCode session whose files are here was a row under its folder and again a
row under Seen through the gateway, and its spend counted twice
(flandern1211_58540 on Discord, #5754;
`TestZCodeGatewayRowIsTheSessionItself`). `requestIDs` is the one place
that says which ids a request names a session by: `GatewayKeys` (the
list, its spend, the stats' native set, `viaOf`, the management
page's search) and `NativeIDs` (its count and delete) both read it. A Claude Code
session Claude Desktop's Code tab ran is in Claude Code's folder, and only its lines' `entrypoint`
(`claude-desktop`, `claude-desktop-3p`) tells it apart: its parse keeps the
entrypoint of the line its folder came from (`state.Entry`), and the
session is listed under `claude` with `App` `claude-desktop`. It is the
gateway's `claude-desktop|<id>` too, as the gateway knows the Code tab by
Desktop's user agent, in `MergeExternal`, the stats' native keys, the GUI's
list and Via. Usage counts it under Desktop, as its calls are: the stats'
rows and its summary carry `claude-desktop`, its key stays `claude:<id>`,
and Usage › Sessions files it under its `app` (`TestStatsDesktopCodeTab`,
`usage-sessions-desktop-app.test.cjs`). `NativeIDs` for `claude-desktop`
doesn't read Claude Code's files yet (#4333). On `/api/sessions/manage`,
in its
counts as in its list, and on `/api/sessions/delete`, a native session is any
session file the agent keeps, one nothing was said in too, with no limit
(`sessions.NativeIDs`); one pass over the agents' files (`sessions.Manage`)
reads only the agent shown and the agents with gateway sessions (#2776).
The page asks for the agent's newest 500 rows (`?limit=500`), and the next
500 (`&offset=`) only when the reader clicks Show older sessions, never as
they scroll (or for a word typed in the filter, which is looked for in every
session); `total` is the agent's rows and `more` says there are rows after
the page. A page gone back to names the list it has (`X-Magpie-Had`) and is
sent the rows that changed since (`writeJSONRows`); an ask with `&offset=`
doesn't, so older rows never stand for the list. What tells a changed row is
its sum, read from its fields without encoding it (`rowSum.managed`): a field
added to `managedJSON` or `sessions.Managed` must be read there too
(`TestManagedSumSeesWhatJSONShows`, `TestReadRowsSumsAllocateNothing`).
The rows that come in can put two folders under one that wasn't
drawn before: folders in sight stay in sight, the new one over them open
(`keepInSight`), and the rows in view stay where they are on screen
(`inPlace`). The rows are placed by their last activity first, from what
is known of them already, and only the page's are given a title, a size and
their calls (`usage.Vias` from the page's oldest start). The agent's own are
placed the same way: `sessions.Manage` hands the page its rows' ids, last
moments and conversation count (`ManagedRows`), and prices, titles and adds
up the subagents of only the rows the page picks (`ManageAsk.Page`). The
gateway's are read where the projection has them (`usage.GatewayRows`).
Every one of ~11k Codex threads was made whole for the 500 shown before,
~190 MB allocated an open. See
[`internal/sessions/manage_page.go`](../../internal/sessions/manage_page.go),
`TestManagePageIsPartOfTheList`, `TestManageMakesOnlyThePageWhole` and
`TestSessionsManagePagesMergeBoth`. One
`sessions.ReadGatewayRecords` a request indexes the recording store once
for every title and size: each gateway row's title walked every day folder
again before, and ~12,000 gateway sessions held the page for minutes
(choco9527 on Discord). With no limit every row comes, as before; a filter,
and a session opened from Usage, ask for every one. See
[`internal/sessions/gateway_records.go`](../../internal/sessions/gateway_records.go),
`TestSessionsManagePages` and `sessions-manage-older.test.cjs`.
A session's details say how many requests it made and how often it called
each tool (cheez_ai on X), on the Sessions page and in Usage's Sessions
list. `GET /api/sessions/work?agent=&id=&via=` answers for that one session
when its details are opened, never with the list. The tools are its parse's
(`Days`, a subagent's in its session's), and the requests are counted from
its own files' call readers (`ReadCallSource`), no other session's. `via` is
the row's calls through magpie: Claude Code's, Codex's and Qoder's files
hold those too, so the higher number stands; the others' leave them to the
gateway, so they are added. Droid's and Grok Build's files hold a total and
some agents' have no reader of calls: requests are 0 then, and the page
leaves the line out. See [`internal/sessions/work.go`](../../internal/sessions/work.go),
`TestWorkOf`, `TestWorkOfByWhatFilesSay` and `sessions-work.test.cjs`.
With `agent=*` (`sessions.EveryAgent`) the page's rows are every agent's, in
one order (eachg0 on X: the latest session is looked for before one knows
whose it is). The page has it as a tab before the agents', "All",
only while two of them have sessions, and answers an agent's own list
otherwise; it opens on it only for a reader who picked it. Where the
agents' tabs fit the head but not with this one too, the tabs go without
their counts, so that nobody's became the menu for it
(`sessions-toolbar.test.cjs`). Where one line can't hold the tabs or the
menu whole beside the search and the buttons, the head takes two: the agents
and Settings, then the search with its buttons
(`sessions-head-widths.test.cjs`). An agent's own
list reads what changed in all its files before it is placed; here the rows
are placed by the parses kept, a changed file by its own time (which is never
before its last activity), and only the files of the page's rows are read,
then placed again (`manageEvery`): at most a page an agent, whatever the
history. See
[`internal/sessions/manage_every.go`](../../internal/sessions/manage_every.go),
`TestEveryAgentReadsThePageOnly` (it counts the reads),
`TestEveryAgentInOneList`, `TestEveryAgentWhenAnOldSessionGoesOn`,
`TestEveryAgentWhenFilesWereTouched`,
`TestSessionsManageEveryAgent` and `sessions-every-agent.test.cjs`.
The management page answers before a first read of a long history (hey_boyce
on X: the page stood on its placeholder rows on its first open). A file it would read whole
(no parse kept, an older index, a file written over, or a Claude Code or
Codex parse that can't be read on after a restart because its window
wasn't kept on disk) is read behind the
answer once more than `quickBytes` (32 MB) of them is waiting; until then its
row stands on the parse kept, or on a glance at its first 256 KB (id,
folder, first prompt, start) and, for Claude Code, the titles in its last
64 KB, with its last activity the file's time. Such a row has `pending:
true` and no counts, the page asks again every 1.5 s until none is, and a
glance is never saved in the index (`savable`) nor taken by a refresh as a
parse (`parsed`). See
[`internal/sessions/manage_quick.go`](../../internal/sessions/manage_quick.go),
`TestManageAnswersBeforeFirstReads` and `sessions-pending-fill.test.cjs`.
A file being written (changed within the hour, `workingRevision`) keeps
what its reads have seen on disk with where they stopped, so after a
restart the next line it gains is read on from there, not from its first
line. A Claude Code session's is in `sessions.json` and its shard's `.rev`
file (#3493). A Codex rollout's summary window goes in
`codex-windows/<hash>.gob` beside `sessions.json`, written with it and
taken away once the cache drops that window, and its calls' window
(`cxRun`) in the shard's `.rev` file. Each names the parser and window
versions it was written by, the size, offset and content hash of its read,
and is taken only when all match. The `.rev` file is written once its
session has gained no line for a minute (`revRest`), and when the index is
saved on the way out, not at every poll while the agent works; until then
the window waits in memory (`revisions_rest.go`), at most 32 of them, past
which one is written at once. Reads take the waiting window as they would
the file. After a crash such a session is read once from its first line.
Before the windows were kept, the first line a 100 MB
rollout gained after a restart had it read whole twice, 2.2 s of the
Sessions list on an M5 and over ten seconds on a slower Windows PC
(shangyuan0818 on X). See
[`internal/sessions/codex_window.go`](../../internal/sessions/codex_window.go)
and `TestCodexSessionReadOnAfterRestart`.
`sessions.json` is written whole, so its saves wait for each other: a scan's
last one is written at once, a change the user made (a session deleted or
moved) within a minute of the save before, and a poll's, which reads the few
lines live sessions gained, ten minutes after it (`pollSaveGap`), or a minute
once the polls since have read 32 MB (`pollSaveRead`). A crash loses no more
than that reading; a quit writes what waits (`saveSessionsOnQuit` in the app,
whose quit never comes back to `main` on a Mac; `sessions.Saved` in `main`
otherwise). See `internal/sessions/save_gap_test.go`.
A Claude Code session's folder is its first line's `cwd`, unless
Claude Code's `/cd` moved it: the file goes to the new folder's project
directory with a `{"type":"relocated","relocatedCwd":…}` line, while the
lines before it keep the old `cwd`, and the last such line names the folder
(`ccRelocated`; a glance reads it in the file's last 64 KB too). A parse
saved by a magpie that didn't read those lines (`state.CdRead` unset) whose
folder isn't the one the file is in is read again (`ccStale`). Magpie's own
project move rewrites `relocatedCwd` and judges the session by its last
move. See `TestClaudeCdListedUnderNewFolder` and the fixtures in
`internal/sessions/testdata/claude-cd` (Claude Code 2.1.316's own lines,
usrname1833 on Discord).
A Claude Code fork subagent's file opens with a `fork-context-ref` line,
then a copy of the parent's reply that started the fork, before the fork's
first user line. The session and stats readers skip those copied replies,
which the parent's file counts already, and count the fork's own replies
after (`claudeLine`, `claudeFull`, `StateMore.ForkHead`). The flag is kept in
the parse cache, so a scan that stops inside the copied head goes on
skipping. Claude's `parseVersions` entry re-reads older parses once. An
ordinary subagent has no marker and keeps every reply. Calls were already
counted once, by message id. See `TestClaudeForkSubagentCountsParentReplyOnce`
(#3735).
Gateway projections have no path,
resume command or terminal action: the agent's own files of them are not on
this computer. Their rows carry `gateway: true`; the Sessions page groups them
under "Seen through the gateway" rather than "No folder", and their size is the
text magpie recorded of them (`GatewayRecords.Size`), shown only when there
is some. The overview's top summaries (`MergeExternalStats`) carry
`gateway: true` too, and Usage › Sessions names such a row "Gateway session"
where a folder would be, with "(prompt not recorded)" when no text was kept,
so it doesn't read as a native session with an empty prompt (#2285: a Pi
subagent whose session file is in a temp folder). Verification:
`TestTopSessionsMarkWhatOnlyTheGatewaySaw`, `sessions-overview.test.cjs`.
`/api/sessions` makes a row only when it is read, one at a time and in one
row's room (`listRows` in `internal/gui/session_rows.go`): from the listing,
the gateway's sessions the listing doesn't hold (`usage.GatewayBeside`,
which looks the natives' keys up in the projection and stops at the limit)
and what the gateway sent (`ViaIndex.SeenOf`), in the order
`sessions.MergedOrder` gives. A poll takes each row's sum (`rowSum`) and
encodes only the rows the page doesn't have, so a field added to
`sessionJSON` or to anything in it must be read by `rowSum.listed` or
`rowSum.session` too, or a page goes on showing the old value. Before, each poll while a session grew
made all ~6,600 rows and encoded each for its hash. Verification:
`TestSessionsListMakesOnlyTheGatewayRowsItShows`,
`TestSessionsRowsAreWhatEachWasMadeOf`, `TestRowSumSeesWhatJSONShows`,
`TestSessionsPollMakesNoRows`, `TestGatewayBesideIsWhatNoNativeHolds`. Their
models, token totals, start/last timestamps and effective prices come from the
same usage records used by Usage and stats endpoints.

A model the user counts under another id (`usageAliases` in settings.json,
`magpie model alias`; [`provider.UsageAlias`](../../internal/provider/usagealias.go))
is merged after pricing, never before: `buildGatewaySessions` prices each
record by its own model and keys its day and model rows by the alias, and
`sessions.List`, `Get`, `Find` and the stats (`aliasStats` in
[`alias.go`](../../internal/sessions/alias.go)) merge a native session's rows
the same way, into new slices so the memo is never changed. The alias is read
before any lock, and an unreadable settings.json keeps the last aliases read.
Found routing groups are also merged under their public `auto/<model>` id
by this mapper: a native file or old usage row naming `group/auto-<slug>`
and one naming `auto/<model>` form one model option. Vendor spellings of
`auto/<model>` follow `PublicRef`; effort and `[1m]` suffixes are preserved.
The mapping is a snapshot taken before usage locks and before grouping,
so lists (`ListAgent` and `Manage` too), details, daily stats, summaries,
filtered overviews and Codex's model/effort rows agree. Original parses,
ledger rows and prices stay intact.
An unavailable group or a user's pre-existing provider named `auto` keeps
its original names. User usage aliases are applied after public spelling.
`UsageNamesKey` invalidates named caches when the group catalog changes.

Requests keep their original priced model ids internally; their model shares,
chart legends and model filters treat both routing-group ids as one (the
filter's model is made the kept `group/auto-…` once, in `usageapi.FilterOf`,
so only an `auto/…` record reads the providers), and
`usageapi.LedgerPage` displays the public spelling for both `model` and `req`.
This does not apply user usage aliases to Requests. A clear made under either
group id covers both spellings. Model lists continue to use the catalog ids.
Verification: `TestUsageAliasCountsTwoIdsAsOne`,
`TestSessionsCountAliasedModelsAsOne`, `TestAliasStatsLeavesItsInputAlone`,
`TestSessionsFoundGroupNames`, `TestSessionsAPIFoundGroupNames`,
`TestUsageFoundGroupNames`, `TestCodexEffortFoundGroupNames`,
`TestLedgerFoundGroupNames`.

The Usage page names a model as the Providers page does (lcy257 on X:
Qoder's `jmodel` read as its id while the Providers page said Step-5).
`provider.ShownNames` maps `provider/model` to the name the provider's list
gives the model or the one the user gave it (`SetModelName`), for every
ready provider, switched off ones too; a model called by its id alone isn't
in it. usageapi reads it when a page is built
([`model_names.go`](../../internal/usageapi/model_names.go)): a ledger row
gets `model_name`, and `req_name` when the agent asked for a named model by
`provider/model` (through `magpie/` or not), or for the row's model by its
bare id; the split by
model at a provider (`modelAt`), the speeds by provider and the overview's
Models say the name, and the split by model alone and the speeds by model
say it when every provider naming the model gives it one name. The log,
the request cache (`rowSource`), filters and search keep the ids, so a
rename shows on earlier calls at once and needs no rebuild; the Requests
cells and a request's details show the id on hover. A model the user turned
off isn't in the catalog and is read by its id. Under Model IDs as names
the Providers page names a model by its id, so `ShownNames` keeps only the
names the user gave (#8645). The TUI's usage table still lists `provider/model` ids.
`TestUsageNamesModelsAsProvidersDo`, `TestUsageNamesFollowModelIDsAsNames`,
`usage-model-names.test.cjs`.

The Usage page can clear its figures (CrazyMouse_TT on X): a model's row's
"…" has "Clear usage…", and "Clear all usage…" sits under the lists. Each
asks first, then `POST /api/usage/clear` adds a mark to `usageCleared` in
settings.json ([`settings.ClearUsage`](../../internal/settings/settings.go)):
a provider and model as the Models list names them (the alias, the
provider's shown id), or neither for everything, and the time in Unix
milliseconds. usage.jsonl is never rewritten. The usage pages leave out
each call at or before a mark that matches it
([`cleared.go`](../../internal/usage/cleared.go)): the Overview
(`summarizeFrom`), and the Requests page, its heatmap and the CSV through
`Filter.keepsRow`; the request index keys its meta on the marks
(`clearedKey`), so a cached page is read again. Gateway keys' spending
limits, the allowances' window holds and Codex's reads go by `usage.Visit`
and the raw log, so they still count every cleared call: a clear never
lifts a limit, and the confirmation says so. The marks ride the settings
part of a sync, so a clear holds on the computers it syncs with, over
their shared days and the agents' session-file rows too, and a later clear
of the same model or of everything takes an earlier one's place. Usage ›
Sessions is not cleared. Verification: `TestClearedUsageLeavesThePages`,
`TestClearUsageKeepsOneMarkAModel`, `TestUsageClearRoute`,
`usage-clear.test.cjs`. `Filter.keepsRow` (`clearSet.hides`) also leaves
out this computer's row of a call a synced computer passed on here, which
that computer's shared day counts; the Overview (`clears`) does not, and
`clearedKey` carries those computers' names, host names, ids, and first
kept calls (see [usage sharing](sync-backup.md),
`TestUsagePassedOnCountedOnce`).

A router model's calls are counted in the Models list by the model the
router picked (shisheng00 on X: Fireworks Nexus's `auto` was one row
whichever model answered). `usage.Picked` (picked.go) says a call's
`Served` is the router's pick when its model is a router (bare `auto`,
`default` or `free`, as catalog's `routerIDs`: Nexus's auto, OpenRouter's
`openrouter/auto`, Copilot's and Cursor's auto) or another magpie's
`group/` or `auto/` id, and the reply named a model that isn't the router.
The overview (`summaryCounts.add`) and a page's own summary (`direct`)
key such a group `provider/router → picked`, with Model the picked one;
`Group.Asked` reads the router back from it, and usageapi names the row
`auto → <model>` with the router in `asked`. A call whose reply named no
model stays the router's row, and a model asked by its own name and
answered under another (a swap, a dated name) stays under the one asked.
The row's Set price… and Clear usage… act on the router, which its calls
were made and are priced under. `/api/model-speeds` sums the picks back
into the router's ref, the one an agent's picker offers. Only the summary
changes: picked.go is in neither `rowSource` nor `logSource`, so no row or
log cache is made again.

The Requests page's Model speed table ranks the picks apart too:
`speedRank.add` (speed_rank.go, in neither list) keys a router's call
`router → picked` (`rankedModel`), and `ModelSpeed` gives the pick as
Model and the router as `asked`, in the Models view and at each provider.
usageapi names such a row as the Models list does, `auto → <model>`. Its
Check… checks the router, the model a check can ask for, and the router's
check shows on each of its picks. The counts are kept in page-v1.json,
so the change raised `settledCountVersion` to 12: each user's settled
page cells are counted once again on the first start, not the row or log
caches. The chart's Split by (model, model · provider), its filter and
the agents' models still go by the model asked: their keys are made in
request_cells.go and ledger.go, which are rows' and log
blocks' code, so splitting them would rebuild every user's
requests-v1.bin and log index on upgrade. The Requests page's search
finds the served name, and a request's detail shows it. Usage › Sessions
lists a session's models by the model asked. Verification:
`TestModelsCountARoutersCallsByTheModelItPicked`, `TestPicked`,
`TestGroupAskedIsTheRouter`, `TestDirectCountsARoutersCallsByTheModelItPicked`,
`TestModelsNameTheRouterAndTheModelItPicked`,
`TestModelSpeedsSumARoutersPicks`, `TestModelSpeedRankByTheModelARouterPicked`,
`TestSpeedsNameTheRouterAndTheModelItPicked`,
`TestNexusAutoSpeedsByTheModelItPicked`, `TestSettledCountedAsVersioned`,
`usage-picked-model.test.cjs`, `usage-speed-picked.test.cjs`.

requests-v1.bin holds every session file's rows and is only ever written
whole. It is written once 64 session files have new rows since the last
write (`requestDiskLeast`), or once a run for fewer files with 20,000 rows
(`noteBuilt`). A session at work is made again for each call and counts as
one file. Verification: `TestRequestDiskCountsAFileOnce`,
`TestRequestDiskRowsOfAFileOnce`, `TestRequestDiskRowsWrittenOnce`.

A period of days starts a day later every day, so the settled part of the
Requests page is kept a day at a time too (page_days.go, page-days/, a file
for each filter, at most eight). A day is kept under a name made of the
digests of its own calls and of the three days on each side of it, as a
call's two halves are paired within 48 hours. The key of the file names what
all its days share: the filter, the zone, the prices, `settledCountVersion`
and the format. A new day, a longer period or an old session written to
again counts only the days with no counts under their name; the page is the
sum of its days. chunk-days.bin (chunk_days.go) keeps the digest of each day
of each session file, so naming the days opens no file read before. The
efforts by model (effort_split.go) are kept the same way. A new format is
named in `usage.IndexFormats`, which the warm-up's stamp reads.
Verification: `TestNewDayCountsThatDay`, `TestDayTakesWhatCameAfterIt`,
`TestResumedSessionCountsNoOldDay`, `TestChangedDayIsCountedAgain`,
`TestDaysAreWhole`, `TestIndexFormatsNameTheDays`.

The rows of the Requests page and the sums of finished days (page-v1.json,
page-days/, heat-v1.json, requests-v1.bin) hold the prices they were counted
at. What they asked is kept beside them (`catalog_asks.go`,
catalog-asks-v1.json), and they are counted again when one of those questions
is answered otherwise. It is asked once more when the catalog's files change and by
each new build (`catalog.Build`, in `catalog.DiskKey`), so a magpie that
prices what the one before had no price for corrects the days already
counted without anyone raising a number. "No price" is an answer as a price
is. A magpie that serves pages does both behind them (`prices_aside.go`,
`usage.PricesAside`): it shows the figures from before, asks two seconds
later, and only when an answer differs counts the rows, the open pages and
the heatmap again beside them, under the new name, and shows them once all
are there. A command that prints and ends asks and counts itself. What
can't be read is no answer (`provider.PricesUnread`, `catalog.Unread`):
settings.json, providers.json or plugins.json that doesn't parse, a catalog
file gone or broken with its copy, a plugin list never given, a provider's
kept list. Nothing is counted then, the build isn't taken as asked, and it
is asked again after 15 seconds, doubling up to ten minutes. A plugin host
that isn't up, or another computer's magpie that is away, answers from its
last list. Meanwhile the asks hold a `held` question, so a magpie that
quits halfway asks again at its next start, and an older one, which doesn't
know the question, counts again once. Money limits are counted from the
calls at today's prices, never from these sums. Two builds of a tree have
one version: each is told apart by its own file's size and time, and where
that can't be read the second asks nothing until the catalog changes.
A start whose rows on disk were made by other code (`rowsOfOtherCode`) has
no figures from before to show: every row is made again whatever the prices
say. It asks before its first page instead, so the history is made once,
under the name it keeps, not once under the old name and again behind the
page. A count behind the page also waits while the app's warm-up reads the
history (`usage.HoldRecounts` in `warmHistory`), so the two aren't held at
once.
Verification: `TestPricesAskedBehindThePage`,
`TestAnUpdateThatPricesTheSameCountsNothing`,
`TestPricesThatCannotBeReadAreAskedLater`, `TestQuitWhilePricesAreAsked`,
`TestCatalogChangedWhileDaysAreCounted`, `TestTheMagpieBeforeCountsOnce`,
`TestTierPricesAreAsked`, `TestFinishedDaysPricedByTheNewRules`,
`TestNewRulesCountedAfterAQuit`,
`TestNewRulesPriceTheCallsOfAGoneSession`, `TestUnreadableCatalogChangesNoSum`,
`TestMainNamesTheBuildForPrices`, `TestNewRowCodeCountsTheHistoryOnce`,
`TestNewRowCodeKeepsTheNameOfTheSamePrices`,
`TestOwnRowsAreShownWhilePricesAreAsked`,
`TestNewRowCodeWithoutPricesAsksLater`, `TestCountsWaitForAReadOfTheHistory`,
`TestWarmUpHoldsRecounts`.

A build of the whole history goes over it in spans of time, and unpacks a
session that reaches into several of them once for each (`coldSpans`,
`cold_split.go`). A session of 16,384 calls or more is ~150 bytes a call
unpacked: the longest seen, 114,000 calls, takes 33 MB. Such sessions are
unpacked one at a time in one shared buffer (`openedIn`, `giantRows`), by the
builds and by the hashes that name finished days (`sourceDigest`), and the
buffer goes with the last of them (`holdGiants`). Where a pass before has left
a row buffer with the room (`keptRows`), that one is the shared buffer, and
goes back after them (`giantBufferFor`). A build opens each once, before its
first span is paired, and keeps it compressed (`giantParts`, `foldedGiant`),
so no span is paired with the buffer held. A row is in the
reach of two spans or three, and is kept once: rows and strings are folded in
blocks, a block's rows turned first (`turnRows`: every row's first byte, then
every row's second), each span opens the blocks its rows and their strings are
in, and a block goes with the last span that reads it. Verification:
`TestGiantsShareOneBuffer`, `TestGiantsAreHashedInOneBuffer`,
`TestGiantDigestUsesTheSharedBuffer`, `TestFirstBuildOpensGiantsInOneBuffer`,
`TestGiantPartsAreWhatWithinGives`.

The page's own pairing, of its last days and of the days its rows reach back
over, reads such a session cut to its rows from 48 hours before those days on
(`nearRows`, `near_rows.go`). A pairing passes over its sessions six times,
and the page polls every few seconds. A cut is kept, compressed and under a
serial of its own, while its session is as it was, for the 24 cuttings after
its last use, and goes when the page has been idle for three minutes
(`dropChunkParts`). A session most of whose rows are near is read as it is. A
buffer that a session of this size was opened in goes when the page is built
(`letGiantRows`), where the others, and one that the page's next pairing would
fill again, stay for it. Verification:
`TestPagePollsOpenNoGiant`, `TestNearRowsAreTheGiantsOwn`,
`TestNearCutsOfAlikeSessions`, `TestPageLetsGiantBuffersGo`,
`TestGiantTakesTheKeptBuffer`.

Claude Code's sessions are read from every folder it is run in
(`appdir.ClaudeHomes`, `sessions.ClaudeDirs`): `$CLAUDE_CONFIG_DIR` or
`~/.claude`, a folder beside it or in the home folder whose name starts with
`claude` or `.claude` (or one level down) and holds `projects/`, and the
folders of the Claude accounts saved in magpie. A session id kept in two of
them is one session, under the first. Verification:
`TestClaudeHomesIn`, `TestCallsReadEveryClaudeFolder`,
`TestListReadsEveryClaudeFolderOnce`.

Claude Desktop gateway rows can have a local name even without a CLI
transcript (#1675). [`DesktopTitles`](../../internal/sessions/desktop_titles.go)
reads `claude-code-sessions/*/*/local_*.json` and
`local-agent-mode-sessions/*/*/local_*.json` in Desktop's data folders
(`DesktopDataDirs`, the same `desktopdir.Everywhere` the session readers use,
Claude-3p and Windows' MSIX folders included). The record's `title` names the
CLI ids Desktop's own LocalSessionManager counts as the session's: its live
handles `cliSessionId` and `unarchivedCliSessionId`, its lineage
`preClearCliSessionId` and `priorCliSessionIds`, and, with no `cliSessionId`,
its `sessionId` without `local_`. Prior runs share the current name but remain
separate usage identities. A live handle takes precedence over a lineage one,
and conflicting names at the same rank are unknown. A record that is there but
doesn't read or parse (Desktop midway through writing it) keeps its last
parse; one gone takes its names with it; with none, the row keeps the recorded
first-prompt title or its id. Files are read through `filememo`, and the names
stand for a second (`desktopTitlesHeld`) before the files are looked at again,
so a list that assembles hundreds of native Desktop sessions stats them once
and a rename in Desktop shows within a second. The names reach the native
Desktop sessions (`assemble`), every gateway list (`MergeExternal`), the stats
summaries (`MergeExternalStats`), Routing's `/api/gateway/session-titles`
(`Titles`) and the Context page. It does not grant resume or native transcript
capabilities to a gateway row. Verification: `TestDesktopSessionTitles`,
`TestDesktopSessionTitleIdentity`, `TestDesktopSessionTitleHandles`,
`TestDesktopSessionTitleInStats`, `TestDesktopTitlesReadOncePerList`,
`TestDesktopSessionTitlesOnPages`.

Orca (stablyai/orca, read at v1.4.304) runs the user's own Claude Code,
Codex and Antigravity CLIs, but keeps its own record of every chat. The name the user sees
there is the row's `conversationName` in `agent-session-domain.db`, at the
root of Orca's Electron userData folder: appData's `orca`, in lower case,
since its package.json is named `orca` and sets no productName
(`%APPDATA%\orca` on Windows, `~/Library/Application Support/orca` on
macOS, `$XDG_CONFIG_HOME/orca` or `~/.config/orca` elsewhere; Orca's CLI's
`getPlatformUserDataPath` says the same). [`orcaTitlesFor`](../../internal/sessions/orca_titles.go)
reads that store: `agent_session_records.record_json` holds the whole chat
record, and its generated `adopted_native_id` is the last provider
handle's native id, so a row is found by the Claude Code session UUID,
Codex thread id or agy conversation id the client sent (an Antigravity
chat's record is provider `antigravity`, read as agy's). A chat the user forgot in Orca (a
`journal.forgotten-chat:<session_id>` key in `agent_session_store_meta`)
is left out, as Orca's own reader leaves it out.

Which name wins (`orcaName.over`): a name the user gave in Orca
(`conversationNameSource: "user"`) comes first; then a name the user gave
the session in the CLI (Claude Code's custom-title, Codex's
`session_index.jsonl` thread name); then a name Orca made; then the CLI's
own title and the first prompt. Orca sends its user's renames to the CLI
too (a Claude Code `/rename` becomes Orca's user name; an Orca rename goes
to Codex as `thread/name/set`), and its generated names never replace a
user's, so a name Orca made never hides one the user gave. Between two rows
for one native id, a user name wins, else the newer `updatedAt`
(milliseconds). The name is normalized as Orca normalizes it (unrenderable
runs one space, blank names none, cut at 200 UTF-16 code units).

The store is opened through [`sqlitedb.OpenReadOnly`](../../internal/sqlitedb/readonly.go):
immutable with no write-ahead log, read-only in place while Orca runs (so
its log is read too, as any reader of the app's does), or from a private
copy when a log has no index. Nothing is written in Orca's folder. The
names stand for two seconds (`orcaTitlesHeld`) and are read again only when
the store's or its log's size and time changed: two stats a poll, and a
read of about 90 ms for 5,000 records of 4 KB each on mote under load. A
store that can't be read leaves the last names standing (unknown, not
untitled), one gone takes its names with it, and one without
`agent_session_records` yet names none. Another path never inherits a
store's names.

Reading any SQLite store costs memory that SQLite's allocator (modernc's)
keeps once the store is closed, up to the most it ever held: only its
`Trim` hands the empty regions back, and nothing in the library calls it.
[`giveback.go`](../../internal/sqlitedb/giveback.go) does, 30 seconds after
a store was opened and then after 30, 60, 120 and 240 more, for a read that
was still going, and not again until the next store is opened. A store open
for longer than that asks for it (`GiveBack`) once it is closed: the search
index does.

The read is behind the same session consent as the CLIs: each lookup
asks `Reads` for Claude Code, Codex and agy now, the store is read for
the allowed ones only, and the names of an agent turned off are dropped at
once, even while the store can't be read. Native rows take the name in
`assembleListed`, so the Sessions page, stats summaries and `Get`/`Find`
show it. A rename in Orca changes none of the session's files, so the
kept listing (`keptList`) and kept ranges (`keptStats`) hold the
generation of Orca's names (`orcaNamesGen`), which moves only when a name
does: a turn Orca writes to its journal reads the store again but keeps
both.

Both follow the files changed since they were made instead of being made
again: `listKept.grow` makes the rows of the sessions those files are of,
and `statsHeld.grow` the ranges' shares of them. What they make is what
reading every file would, which `TestListGrown` and `TestStatsGrown`
compare after each of many random changes; a field a row takes from
another session has to put that session among those made again. A change
`grow` can't follow (an Antigravity database, a full listing that lost a
row) and a listing older than a minute are read in full.

Gateway-only rows take the name in `desktopExternalTitles`
([`external.go`](../../internal/sessions/external.go)), before the
recorded first prompt. Routing's `/api/gateway/session-titles` (`Titles`)
names a chat whose CLI transcript is gone. [`CodexNames`](../../internal/sessions/codex_titles.go)
is Codex's thread names with Orca's put in by the same order, and reads no
session file: Routing's trace payload, its name refresh, the name-only API
and the Usage Context page use it where they used `CodexTitles`. None of
these grants resume or transcript capabilities. Verification:
`TestOrcaTitlesNameItsChats`, `TestOrcaNameOver`,
`TestOrcaTitlesReadARunningStore`, `TestOrcaTitlesWithoutAStore`,
`TestOrcaTitleName`, `TestOrcaTitleNamesTheSessions`,
`TestOrcaTitleWithoutTheCLIFile`, `TestOrcaTitlesRespectTheAgentRead`,
`TestOrcaTitlesPathIsolationAndLastGood`, `TestOrcaTitlesNameGatewaySessions`,
`TestCodexNamesWithOrca`, `TestOrcaTitleDBPath`; the API's two Codex name
paths are held by `TestSessionTitlesPreferOrcaForCodex` in
[`session_names_test.go`](../../internal/gui/session_names_test.go).

Orca's own CLI homes are a source of sessions too
([`orca_homes.go`](../../internal/sessions/orca_homes.go), Orca read at
e7394f64; lyj1115 on X asked for Orca's bot chats that never went through
the gateway). On the system's account Orca's chats and its Slack, Linear
and GitHub bots (cwd `~/.orca/bots/<folder>`) write in `~/.codex` and
`~/.claude`, read already. On an account signed in in Orca they write in
its userData folder: Codex in `codex-accounts/<account>/home` and the
mirror Orca makes of the selected one, `codex-runtime-home/home`; Claude
Code in `claude-profiles/<account>/home`. `listCodexFiles` takes those
homes' rollouts after the user's own and Cindy's, and `claudeFiles`,
`claudeOwnFiles` (`FindOne`) and `traceLineFiles` take the profiles'
transcripts after the user's folders. With history shared across accounts
(Orca's default) an account home's `sessions`, `archived_sessions` and
`projects` are links to the user's own folders; `orcaOwnFolder` skips a
folder that `os.SameFile` finds is one of them, so nothing is read twice.
The mirror holds a hard link of every rollout the user has
(`linkCodexSessionFile`); `orcaCopies` drops one whose name, size and time
match a listed rollout of the user's, from the listing alone, with no stat
or read per file, and leaves a copy that differs to `distinctCodexFiles`.
Each home's list is kept by `sameAsKept`, so an unchanged home costs its
walk and no parse. The sessions stay Codex's and Claude Code's (no `App`),
as the gateway counts Orca's Codex turns as Codex's (`codexForHost`), take
Orca's names as above, and are read only: no delete, and no resume, which
would need Orca's home. They follow the same consent as each CLI, and
their folders are in `Found` and `Dirs`. Nothing is written in Orca's
folder. Not read: Orca's own journal (`agent-session-journal.db`), which
holds a chat that never got a CLI transcript. Verification:
`TestOrcaHomesSessions`, `TestOrcaHomesFollowConsent`.

A ZCode request names its session without the `sess_` prefix ZCode's
database gives it, so `Titles` looks a `zcode:` key up under both and
answers under the id asked for (#5195). Verification:
`TestZCodeTitlesByRequestID`.

The calls read from ZCode's database name their session the same way
(`readZCodeCalls`, `zcodeBareID`). The Usage page pairs a gateway record with
the session file's call by session, tokens and end time, so under `sess_…` a
call magpie had routed was counted again as a local session's whatever
provider id ZCode wrote beside it (nori_tsukiji on X). Verification:
`TestZCodeCallsPairWithTheGatewaysRecords`.

Pairing needs the tokens and end time to agree, so a routed call they don't
(a try the gateway and ZCode count differently) was still listed twice. A
call whose provider is the gateway is left out of ZCode's calls before any
pairing: the id magpie writes (`magpie`), and any provider the user added by
hand whose base URL in `config.json` or `provider_config.json` is this
machine (loopback, `localhost`, one of its addresses) at the gateway's port
(`zcodeGateway`, `gatewayBase`; jiangshangmuyun on X: "new-provider" at
`127.0.0.1:3425`, one call listed as "new-provider · Local session" among
the gateway's rows). It reads the configuration as it is now, as
`workbuddyGateway` does, once for a session's read (`zcodeGatewayIn`).
Both read these files through `filememo`, and name a reading by a digest
of its bytes (`bytesSum`): a file rewritten at the same size within one
tick of the file system's clock keeps its size and mtime (Linux's coarse
kernel clock, HFS+'s second), and a stamp of those alone read the new
configuration as the old (#8273). filememo reads a file whose time is
within `settled` of now again and compares its bytes. Verification:
`TestZCodeHandAddedGatewayProvider`, `TestGatewayBase`,
`TestZCodeGatewayProviderFileRewrittenInOneTick`.

The tokens a session file's call pairs by are its input with its cache
write, its output and its cache read, and also, when it read from the
cache, that input less the cache read (`localMatchTokens` in
[`request_query.go`](../../internal/usage/request_query.go)): an agent that
speaks OpenAI's protocol to the gateway and writes its file in Anthropic's
shape keeps `prompt_tokens`, cache read included, as `input_tokens`, while
the gateway records the uncached part. Qoder and Qoder CN do (#7107:
29,351 = 1,703 + 27,648), so every call they made through magpie was
listed again under Not through magpie, at a ~50% cache hit (Toby5080 on
X). Since #12158 their own files are read with the cached input taken out
of `input_tokens` (`ccAgentTokens` in
[`sessions.go`](../../internal/sessions/sessions.go)), so a call that never
went through magpie counts its cache once too; the pairing stays for any
other agent that writes so. The match must still be the only one both ways, and every agent's
calls are paired so. A call whose model, or the model it asked for, is a
routing group's id (`group/<id>`, also after `magpie/`) is the gateway's
however it pairs, as a call under one of magpie's alias ids is
(`viaGateway`, `magpieOnly` in
[`gateway_alias.go`](../../internal/usage/gateway_alias.go)): only magpie
serves one. A found group's `auto/<model>` is not taken, since a relay
may name a model so. Verification: `TestQoderCallsThroughMagpieCountOnce`,
`TestMagpieOnlyModels`.

The Claude subscription bridge's own Claude Code runs save their sessions
in a Claude folder the readers list (the user's own, or a saved account's
under `claude-accounts`), often in the caller's project. They aren't the
user's: the gateway recorded each call under the agent that asked, and
nothing paired the session file's call with that record, so every call was
counted twice, once as "Claude Code · Local session" (iwinux on X). Their
ids are the bridge's (`bridgesid`, see
[the bridge](claude-subscription-bridge.md#the-runs-working-folder-clientworkdir)),
and `listCCFiles` leaves such a session and its sub-agents' files out of
every listing: calls, the ledger, the Sessions page, traces and WSL.
Verification: `TestBridgeSessionsAreNotLocal`.

A ZCode session's name is the app's: its task index
(`v2/tasks-index.sqlite` in the data folder, `tasks.title` by `task_id`,
the session's id) holds what the app shows and what the user renamed it to,
and the CLI database's title is a guess or the default. `zcodeTaskOf`
(`zcode_tasks.go`) overlays it on `zcDB.info`, and the task's `updated_at`
counts toward the file's time so a rename is read again. Verification:
`TestZCodeTitleIsTheAppsTaskName`.

Routing's stage names the session an account is serving (connor_yang on
Discord): a row answering, or that answered, the request shown adds that
request's session title after its status, on one line cut short with the
whole line under the pointer. The title is what the list's By session heads
use, from the same `/api/gateway/session-titles`: `sessions.Titles` by
agent:id for every agent but Codex, Codex's name index by thread id (its
parent's, for a subagent Codex names one for). The page keeps both by session
id (`otherTitles`, `codexNames` in
[`client.js`](../../internal/gui/assets/plugins/routing/client.js)), since each
trace update brings its routes anew; a session not seen yet is asked about
once (`askUnnamed`, skipped when a read since has taken it), and the rest
with the list's 15-second refresh, never on the stage's per-second passes. A
names reply silent on a Codex session (unknown to the index, or the index
unread) leaves the title the trace brought, and only a reply that names it
changes it. A session with no title says nothing more, and
neither does a Codex request whose parent was only matched by its prompt
(`parentMatched`), since that match is a guess. Verification:
`routing-session-title.test.cjs`.

The stage's agent node names the reasoning effort after its model
(aodlaodl261224 on X): the level its request was last sent at (the last
try's `effort`), else the one the agent asked for (`effort`), with
`effortNote`'s line (who asked for it, or a group's fixed level and what
was asked) under the pointer. A long model name is cut short first and the
level stays whole; a node standing for several folders, or for another
computer, shows none, and a request with no level shows only its model.
Verification: `routing-stage-effort.test.cjs`.

Codex's Persistent reads `persistent` wherever a kept level is told
(MiPoNianYou on X): the trace and the log keep the Responses API's word for
it, `disabled`, and whoever tells a level names it on the way out, so calls
of any age read right. A route goes through `Route.NamedLevels` (the Routing
page, `/v1/magpie/route`, `magpie route`, a group's replay), which reads the
`persistent` mark the trace makes when a `disabled` was asked on Responses, as
an app running Codex under its own name isn't `codex` there; a row through
`usage.AskedLevel` and `usage.SentLevel` (the Requests page, the Usage API,
`--csv`, a session's models), which go by the API the level was said to: a
Chat client's own `disabled` stays. A new reader of a kept level does the
same. Verification: `level_name_test.go` in `internal/usage`,
`internal/usageapi`, `internal/gateway` and `internal/gui`.

A By session head reads as its title (flandern1211_58540 on Discord: a
folder and an id told nothing): the agent, then the session's title on one
line (whitespace folded), then its folder in a quieter `.dir`; with no title
the folder takes its place, and with neither the id. The tooltip keeps the
title, the folder and the id. Where `sessions.Titles` and Codex's name index
find nothing, the same endpoint falls back to the first prompt the gateway
recorded for that session (`sessions.GatewayTitler`, the title its list
shows), looked up under the agent the page names and the one the gateway
records it under (`usage.AgentOf`): `withGatewayTitles` and
`codexReadableTitles` in [`trace.go`](../../internal/gui/trace.go). Codex
ids the index doesn't name go to `sessions.Titles` as `codex:` keys first,
so a rollout's own first prompt names it. Nothing is read that the page
couldn't already show on the Sessions page, and nothing leaves the local
GUI. For an Alma `<thread>:subagent:<uuid>` without a title or recorded
prompt of its own, Routing alone uses the local thread's title, under
the child's own key (`routingTitles`, #11166). Each keeps its own group.
Verification: `TestAlmaSubagentSessionTitles`, `TestSessionTitlesFallBackToFirstPrompt`,
`routing-session-folder.test.cjs`.

A gateway projection can be deleted (lc on Discord). `sessions.DeleteGateway`
moves its recorded text folders (`gateway-conversations/<date>/<identity hash>`)
into magpie's session trash under `trash/sessions/gateway/`, with a note
marked `gateway`, and adds `{agent, id, last}` to
`gateway-sessions-hidden.json` in the config directory. `/api/sessions` and
`/api/sessions/manage` leave out a hidden session up to that last request; a
newer request lists it again. The usage ledger is not changed, so Usage,
`/api/sessions/one` and the stats endpoints keep what it spent. A session with
a request in the last minute is refused as active. Restore moves the text back
(items that expired or were cleared meanwhile are skipped; a session recorded
again on the same day is refused rather than overwritten) and unhides it; it
accepts only items that are that session's identity folders in the store.
Delete forever keeps it hidden. The recording's promises hold in the trash:
the hourly cleanup erases trashed gateway text past the days kept, "Delete
saved conversations…" erases it too (the notes stay, so Restore can still
list the session), and `HasGatewayConversations` counts it.
A native session `sessions.Delete` moves to the trash hides the gateway's
record of it the same way, by every id a request names it by (`GatewayKeys`)
that the gateway has a record of (`DeleteSeen`), up to the delete
(`hideGateway`; the note's `hid`): with its files gone, the
record was listed in its place as seen only through the gateway, and its
tab kept its count (handy on Discord). Restore takes those entries out
(`unhideGateway`); a request after the delete lists it again. Test:
`TestDeletedSessionIsNoGatewayRow`.
Implementation: [`internal/sessions/gateway_delete.go`](../../internal/sessions/gateway_delete.go),
`Restore` in [`internal/sessions/manage.go`](../../internal/sessions/manage.go), and
[`internal/gui/sessions_manage.go`](../../internal/gui/sessions_manage.go).
An agent whose sessions magpie cannot delete (OpenCode, Cline, Kimi, Hermes:
rows in the agent's own database or store) and whose command is found nowhere
(`cliGone`: not on PATH, in a user's tool folders or, on Windows, on the
registry's PATH, as `proc.FindTool` and the Agents page look) is forgettable (_SekiBetu_ on X): its rows get Delete, which
only hides them through the same hidden list (`sessions.Forget`, trash note
marked `forgot`; the agent's own files are not touched), and no Resume
(`resumeFor`), for any agent with a command (Pi too). Restore unhides.
The tab of such an agent not shown counts its rows as its list does, without
the hidden ones (`forgottenOffCounts`), and an agent with none left has no
tab: `agentCounts` counts files, so the tab said 2 after both were deleted,
0 once clicked and 2 again from another tab (handy on Discord,
`TestForgottenSessionsLeaveTheirTabsCount`). With
the command installed nothing changes: a Pi in a Node manager's folder that
magpie's PATH doesn't reach keeps its Resume (eachgo on Discord).
Tests: `TestUninstalledAgentSessionsAreForgotten`, `TestCLIFoundOffPath`,
`TestManageDeleteOfAnUninstalledAgentTakesItOffTheList`, `sessions-forget.test.cjs`.
Grok Build's sessions are deletable too (#3003 asked; #4595 had them listed
with no Delete): a session is its folder, so `sessions.Delete` moves the whole
of it under `<GROK_HOME>/sessions/<url-encoded cwd>/<id>/` — `updates.jsonl`,
`summary.json`, the locks and the `terminal/` output Grok Build writes beside
them — and its subagents' folders, which are folders of their own beside it
and which `grokFiles` folds into the session it ran in. What is outside them
stays: another session's folder, the `prompt_history.jsonl` of the cwd, and
the index. Grok Build also copies each session's text into
`<GROK_HOME>/sessions/session_search.sqlite` (`session_docs`, one row a
session, over the FTS5 `session_docs_fts` its own triggers keep in step), so
that file is the one copy of the text a folder delete would leave behind and
its search would go on finding: `grokSearchRowsDrop` deletes the session's
row and its subagents', waiting on Grok's own write lock
(`BEGIN IMMEDIATE`, busy timeout 5 s), before any file is moved. A row that
can't be taken out stops the delete, so the session stays whole rather than
half gone; no index, or one without those tables, deletes as before. The rows
are kept, every column as Grok Build had them, in the trash entry's
`grok_search.json` (not in the note the Trash page lists, the text can be
large); Restore puts them back (`INSERT OR IGNORE`, so a row Grok Build wrote
again meanwhile is kept, and an index that can't be written doesn't stop the
restore), and a delete that fails after dropping them puts them back too.
Implementation:
[`grok_search.go`](../../internal/sessions/grok_search.go), the `grok` branch
of `sessionPaths` and `Delete` in
[`manage.go`](../../internal/sessions/manage.go); tests
`TestGrokDeleteRestore`, `TestGrokDeleteLeavesTheSessionWhenItsIndexRowCantGo`,
`TestGrokSearchRowsDrop`, `TestGrokSearchRowsComeBackWhole` and
`TestGrokSessionDeleteOnThePage`. The schema (session_docs: session_id, cwd,
updated_at, title, content, content_hash; some versions add an offset column)
was read from Grok Build 1.0.67's own index and binary.
A deleted Codex session also leaves the Codex app's list (zhuddan on Discord).
The app (ChatGPT.app's Codex, 26.x) lists threads from its own catalog,
`<CODEX_HOME>/sqlite/codex.db` (`codex-dev.db` for a non-prod build), table
`local_thread_catalog`, and drops a row only on the app-server's
`thread/deleted` or `thread/archived`; after its first full sweep it takes in
only threads newer than its watermark. Delete removes the local host's rows of
threads whose rollout is gone from that Codex folder's `sessions` and
`archived_sessions` (named by Codex's state database, neither the file nor its
packed twin there; a file that can't be looked at counts as there) and raises
`catalog_revision`, in one `BEGIN IMMEDIATE` transaction that waits for the
app's own. The removed rows go into the trash note (`codex_catalog`), and
Restore puts them back. `/api/sessions/manage` does the same once a run
(`TidyCodexCatalog`) for threads deleted before this. Implementation:
[`internal/sessions/codex_catalog.go`](../../internal/sessions/codex_catalog.go);
verification: `TestDeleteForgetsCodexAppCatalog`,
`TestTidyCodexCatalogForgetsEarlierDeletes`,
`TestTidyCodexCatalogKeepsWhatItCantJudge`, with schemas from Codex 26.1023 in
`internal/sessions/testdata/codex-app/`.
All-time statistics include gateway history older than native files. Calendar
activity and output totals use each session's actual request dates, including
intermediate dates; extending the range rebases existing native calendar indices.

Implementation: [`internal/usage/gateway_sessions.go`](../../internal/usage/gateway_sessions.go),
[`internal/sessions/external.go`](../../internal/sessions/external.go), and
[`internal/gui/sessions.go`](../../internal/gui/sessions.go).

## Which agents' sessions magpie reads

TeleAgent's native reader discovers `users/*/teleagent.db` under its data
folder (`$XDG_DATA_HOME/TeleAgent`, or `~/.local/share/TeleAgent` by default,
on Windows too under `%USERPROFILE%`) without opening a database for discovery. Each account is a separate
WAL store. A canonical database-path hash namespaces every public session ID,
so equal raw IDs in two accounts cannot merge their roots, usage or transcripts;
the raw ID remains the store query key. Message rows inject their database ID
into the OpenCode-shaped JSON before parsing, because TeleAgent's message and
part documents do not carry it themselves. The reader reuses OpenCode's v1
aggregation and transcript decoding, including text, reasoning and tool parts.
Rows are read-only: there is no Resume, Delete or direct use of TeleAgent's FTS.

A store revision covers the database and its WAL. A per-session fingerprint
covers the whole session row and, for its messages and parts, how many there
are, their `time_updated` and the size of their documents. The documents are
not read for it, since the database changes with every step of a running
session; a document rewritten at the same length with its `time_updated` left
as it was goes unnoticed, as in the OpenCode reader. An unchanged session is
not parsed again when another one changes. The same fingerprint participates in the search index signature, so
new WAL text is indexed and replaced text does not remain searchable. All reads
use the ordinary `teleagent` consent gate. Verification:
`TestTeleAgentAccountsTranscriptAndSearch`,
`TestTeleAgentWALRewriteParsesOnlyItsSession`,
`TestTeleAgentPermissionClosedOpensNoDatabase` and
`TestTeleAgentSearchIndexSeesWALRewrite` in
[`teleagent_test.go`](../../internal/sessions/teleagent_test.go).

An agent's own session files are read only when the user allows that
agent (RustCats on X: a new install showed every agent's history before
anyone agreed). `sessions.Reads(agent)` in
[`access.go`](../../internal/sessions/access.go) is the one gate, from
`settings.SessionReads` (`Asked`, `All`, `Agents`; an agent named in
`Agents` wins, the others follow `All`). Every lister asks it at its
entry (`ccFiles`, `codexFiles`, `openCodeFiles`, `piFilesIn`, ... down to
`geminiTraceFiles`), the aggregators filter by it again (`allFiles`,
`callFilesWith`, `callSourcesWith`, `traceLineFiles`, `wslFiles`, and
`DesktopDataDirs`, which Usage's Desktop readers take), and the readers
that take a session already listed (`TranscriptOf`, `ContentOf`,
`SearchSession`, `SubagentTranscript`, `CarryOver`, `ReadCallSource`)
return `ErrNotRead`, so a cache from before a switch was turned off is
read no further. So the Sessions page and list, stats, the overview, the
call and trace indexes, Usage's agent-file calls and the Codex and Pi
title readers all go through it. Orca's names are behind the same
consent: each lookup asks it for Claude Code and Codex, and drops the
names of one turned off.

`SettleReads` decides once, for an install with no `SessionReads`: one
that kept a sessions cache (`sessions.json`) or a call cache
(`calls-v*`) read sessions before, and keeps reading every agent
(`Asked`, `All`); a fresh one reads none, not asked. The decision is
saved, so a cache written later never turns it into "all", and a value
already saved is never replaced. `settings.save` keeps the stored value
and sync and restore keep it (`KeepOwn`); only `SetSessionReads` writes
it. A settings.json that can't be written leaves this run reading
nothing. In a test binary nothing settled reads everything and nothing
is written (`readsAllInTests`).

`/api/sessions/reads` (GET; POST `{all, agents}`) in
[`sessions_reads.go`](../../internal/gui/sessions_reads.go) gives the
choice and the agents found (`sessions.Found`, by a stat of each agent's
folder, nothing in it read; then those found only in a WSL distro,
`wslFound`, by the same stat as the distro's last listing took it,
`wslFoundIn`), and `sessions/manage` carries the same as `reads`. While
`asked` is false the Sessions page shows the consent (`consentCard` in
the sessions plugin, a card as wide as the gateway conversations card,
which shows beside it since manage lists gateway sessions before any
agent is read): each agent found a chip with its own switch, off, in a
wrapping row, the buttons under it; Allow selected
saves `all: false` with each agent picked or not, Allow all `all: true`.
A choice with `all` false reads no agent it doesn't name. An agent off
and found here is `new` in `found` unless it was turned off on its own:
a post without `all` that sets it `false` (Keep off, a Settings ›
Privacy row, `magpie sessions read off <agent>`) records it in
`sessionReads.kept`, and one that sets it `true` takes it out. So an
agent found after the first choice, and one left off in that choice's
list (Antigravity 2.0 beside agy CLI: baysonfox on X, whose app calls
made without magpie were counted nowhere), are asked about once more:
on the Sessions page (`laterCard`, a card as wide as the gateway
conversations card under it, its agents a wrapping row of chips beside
the buttons: Show their sessions sends each `true`, Keep off `false`) and above Usage › Requests' rows (`readsLater`
in the usage plugin's `page.js`: Count / Don't count, the same posts).
An agent turned off in Settings before `kept` existed has no entry and
is asked once (`TestSessionReadsUncheckedAgentAskedAgain`,
`TestSessionReadsTurnedOffNotAskedAgain`).
Settings › Privacy & Security, *Agents' session history* (`renderSessionReads` in
the sessions plugin's `settings.js`), has *Agents found later* (`all`, sent with each listed agent
at the value its row shows) and a row per agent.
`magpie sessions read [on|off all|<agent>…]` shows and changes the same
choice from the CLI (`sessionReadsTo`). Its `on|off all` is every
agent (`sessions.SetEveryRead`): `all`, each agent found, and each one a
choice was saved for, its folder there or not, since an agent's own
entry is asked before `all` (#8794,
`TestSessionsReadAllIncludesAbsentSavedAgents`). While it is not asked,
`magpie sessions` says so on stderr and the TUI's empty Sessions page
says how (`sessNothing`). With no provider set up, Claude Code's and Codex's sessions, and each
call's tokens and duration, need only this consent: the session files are
the source (`/api/usage/requests` rows with `source: "log"`, the speed a
call's tokens over its time gives, shown as a floor). An empty Usage
Overview or Requests page says so while `asked` is false and offers the
agents found with one button (`readsNote` in the usage plugin's
`page.js`; simonzyzy on X), and the Sessions page says the live output
speed curve is measured only on requests through the gateway
(`sm-speed-note`). Tests: `TestSessionsRead`,
`TestSessionsNotAskedSaysHow`, `usage-reads-note.test.cjs`.

In gateway mode (`magpie web`'s page, [`gatewaymode.go`](../../internal/gui/gatewaymode.go))
no agent's own session files are read, whatever `SessionReads` says
(paultian on Discord: a server put in gateway mode with agents installed
listed its own sessions beside those other computers sent). The gui sets
`sessions.OwnOff` to `ownSessionsOff`, and `currentReads` answers "none"
while it holds, so `Reads`, `allowed` and every route above (the list,
`one`, `transcript`, `markdown`, `export`, stats, the overview, search,
`manage`, delete, carry, the Codex provider move, and Usage's agent-file
calls) see no local session; `Found` and `Dirs` are empty, the
trash lists and restores only what the gateway kept, and moving Claude
Code's project folder is refused (`ErrNotRead`). Gateway-recorded
sessions (the ledger's projection and the recorded conversations) are not
behind this gate and still show, a local agent's that went through this
gateway among them. `ownSessionsOff` asks `settings.Shared()` and an
agents look kept for 30 s, as it is asked on every read, and when its
answer turns it resets the sessions' caches and the stats
(`forgetOwnSessions`), as `POST /api/settings/gateway-mode` does at once.
`/api/sessions/reads` says `gateway: true` then: the Sessions page asks
nothing, its empty state says the sessions shown are those of other
computers' agents that use this gateway, and Settings › Privacy & Security leaves
*Agents' session history* out. A session is listed only when its
requests name one in a header (`sessionOf`: `X-Magpie-Session`, or the
agent's own, `sessionHeaders`), under the agent its User-Agent names
(`usage.AgentOf`, magpie's agents and plugins' agents; another client by
its product name; one with no User-Agent or a library's or browser's by
the name of the gateway key the user made for it, the app's own name in
OpenRouter's attribution headers (`X-Title` or `X-OpenRouter-Title`, else
the site in `HTTP-Referer`, `appHeaderOf`; not a library's, which a
routing rule may name), the Electron
app its User-Agent names, its web page's site, the browser extension its
Origin names (`extension-` and its id's first 8 characters), or, for a
caller on this computer, the installed app whose process holds the
connection, `unnamedClient` in
[`client_unnamed.go`](../../internal/gateway/client_unnamed.go), else
`other`). The SDKs' `X-Stainless-*` headers name no app and aren't read.
That last one (`processApp` in
[`client_process.go`](../../internal/gateway/client_process.go)) also
names a library's User-Agent (`python-httpx`, `node`) unless the user
named that library in a setting or a routing rule (`userNames`): the
server's `ConnContext` (`callerConn`) marks a loopback connection, and
its first request that needs a name finds the process that dialled it
(`proc.ConnOwner`: libproc on macOS, `lsof` without cgo, `/proc` on
Linux, `GetExtendedTcpTable` on Windows) and that process's app
(`clientapp.Of`, walking past runtimes and launchers to the responsible
or parent process, never past magpie or a forwarder): the `.app` bundle
on macOS, the desktop entry that starts it on Linux, the Start menu
shortcut that points at it on Windows, else its version information. The
answer is kept for the connection and the process; a failed lookup names
nothing, so the caller stays what the headers made it (TJHHHH on
Discord; `TestProcessNamesALocalCaller`, `TestInstalledAppNamesItsCalls`,
`TestProcessLeavesWhatItCantName`). Only calls made after this are named
so; the ledger isn't rewritten.
Such a client, and `other` itself (every caller magpie couldn't tell
apart), is drawn by the name and icon the user gave it
from a request's details on the Requests page (*Rename…*,
`settings.ClientLooks`, set by `POST /api/usage/arrange` `{look}`,
`lookClient`): Usage and Requests through `usageapi.Clients`, Sessions
through `looksAll`, Routing through its `agentOf`. Only the drawing
changes: the ledger, routing rules, keys and caps go on by the client's
own name (a renamed `other` is still `other` there), a client magpie
knows as an agent is never given one
(`namedClients` leaves it out), and the setting stays on this computer
(`KeepOwn`), as its icon files do (`pruneIcons` keeps them; TJHHHH on
Discord; `TestClientLooksNameUnknownClients`, `usage-client-look.test.cjs`).
A client named by its app is drawn by the name and icon the system shows
that app by (`clientapp.Remember` into `client-apps.json` beside the
settings; an unreadable file is left alone), until the user gives one:
each field the user set wins (`namedClients`;
`TestFoundAppIsTheClientsLook`, `TestPruneIconsKeepsClientIcons`).
An agent in a WSL distro is in the ledger too, by the id its MCP calls
through magpie are logged under (`codex@wsl:Ubuntu`), though
`agent.Clients` leaves the distros unasked: it is named as its row on the
Agents page is and drawn as its kind, *Codex · WSL Ubuntu*
(`usage.ShownBy`, through `usageapi.lookOf` and `usage.ShownAgent`;
CyberCaius on Discord: the Agent filter had bare ids beside a blank box;
`TestWSLAgentsAreNamedAndDrawn`, `TestShownAgent`).
The stats' `keys` name these sessions too (`MergeExternalStats`), since
Usage › Sessions lists only the keys it is given (linkaww on Discord: a
Docker magpie in gateway mode listed almost none;
`TestGatewayStatsNameTheGatewaySessions`,
`TestGatewayModeStatsNameTheGatewaySessions`). The stats are kept per
range and read again behind once 10 s old (`statsForGen`), but the
gateway's part follows the usage log at once: each range keeps its native
stats, native keys and the log's version they were merged at
(`statsBase`), and an ask after a call was written merges the gateway's
sessions again onto them before answering (`gatewayNow`). Before, a new
gateway session was in `/api/sessions` but not in the kept keys, so the
page left it out until a later poll, and a Reload within seconds found
nothing new (gakiclin1 on X: Requests kept updating, Sessions didn't;
`TestStatsNameANewGatewaySessionAtOnce`). Usage › Context's Tuned for
you is left out (`/api/tune` says `gateway: true`, and Use and Undo are
refused): it replays this computer's agent files, so it said Claude Code
made 0 requests (`TestTuneInGatewayModeIsLeftOut`,
`context-tune-gateway.test.cjs`).
What other computers' requests said is not shown in gateway mode unless
the admin turned Show request content on there (`ShowRequestText`;
TuChuan9527 on X): the gateway keeps no call's bodies, and the masking
records keep no text ([GUI shell](gui-shell.md), `HidesRequestText`).
Recording their conversations stays its own choice, with its confirm.
The app's windows are never in gateway mode. Tests:
`TestGatewayModeListsNoOwnSessions`, `gateway-mode-sessions.test.cjs`.

What is read either way: the gateway's own usage ledger, its
projections and the conversations it recorded (they are magpie's own),
the agents' config and sign-in files, Claude Code's and Codex's
`history.jsonl` last-used time and a session file's mtime for a quota's first use, and
Codex's newest rollout's last line before magpie restarts Codex
(`codexTurnOpen`), none of which lists or shows a session. Tests:
`TestFreshInstallReadsNoAgentUntilAllowed`,
`TestSettleReadsKeepsWhatWasThere`, `TestSessionReadsRoutes`,
`sessions-reads.test.cjs`.

Kiro Crew's conversations ([`kirocrew.go`](../../internal/sessions/kirocrew.go))
were checked against Kiro Crew 0.15.0 on macOS. Magpie reads
`sessions/<id>.jsonl` under the [home used for its settings](../../internal/kirocrew/home.go)
(`KIROCREW_HOME` or `~/.kiro/crew`). The `kirocrew` consent covers this
store independently of the backend, including KAS. Only regular files
with a Crew metadata header and persistent memory mode are listed. Missing
and null modes mean legacy persistent. Incognito, temporary, unknown and
malformed modes also block transcript reads, search and conversion through
an older row. A rewrite may preserve both size and mtime, so discovery,
summary and search use the file's change time or, while the clock can
still repeat that stamp or when unavailable, a digest of the file.
The conversation list skips files without a prompt or reply, even when
already named. The title falls back to the first prompt, then the first
reply for a session without a prompt. The transcript and search use
user and assistant text, leaving out tools, instructions and status events.
Crew escapes non-ASCII text in JSON, so a search with non-ASCII words
matches decoded text without requiring those bytes in the file.
Crew's files stay read only, with no in-place resume, deletion or calls
reader. A conversation with a confirmed human prompt can be
[copied to another agent](#carrying-a-session-on-in-another-agent).
Crew credits are not token counts or a USD cost.
Tests include `TestKiroCrewPrivacy`, `TestKiroCrewHumanTurns`,
`TestKiroCrewPreservedMtime` and `TestKiroCrewCarry` in
[`kirocrew_test.go`](../../internal/sessions/kirocrew_test.go).

LiveAgent's sessions (#6741,
[`liveagent.go`](../../internal/sessions/liveagent.go)) are K-brain's
`<root>/sessions/<project>/<id>/session.jsonl` (older ones right under
`sessions`; `.runs` and `.deleted-history` are skipped), the root found by
the rule `agent.liveAgentDir` uses (`sessions.LiveAgentDirIn`:
`$LIVEAGENT_HOME`, `$K_BRAIN_HOME`, `~/.liveagent/data-dir.json`,
`~/.liveagent`). K-brain rewrites the whole file, so it is parsed whole.
Its first line, `session_meta`, gives the id, title, cwd and the running
totals (`usage_in` with cache reads and writes in it, `usage_cached`,
`usage_out`, `model_usage` by `"<model> @ <provider>"`); each reply's own
`usage` counts on its day, and what the totals hold beyond those replies
(a compaction's call, a rewound reply) plus `sub_usage` counts on the last
message's day. A fork's copies (`seq` up to `fork_seq`) are its source's
and count in neither. A subagent's session (`task-<parent>-<task>`,
`task_id` set) is filed under its parent with its tools but no tokens:
they are the parent's `sub_usage`. There is no Calls reader, as the
gateway's own record of LiveAgent's calls carries no session, and no
resume command or delete. Tests: `TestLiveAgentSessions` (the issue's
literal `session_meta`), `TestLiveAgentTranscript`, `TestLiveAgentRoot`.

Devin CLI's sessions (cryingLiu on X: its calls were counted, but a search
found nothing it said; [`devin.go`](../../internal/sessions/devin.go)) are
the sessions its calls are read from (`devinCallFiles`,
[`calls_devin.go`](../../internal/sessions/calls_devin.go)): a row of
`<data>/devin/cli/sessions.db` as `sessions.db#<id>`, or a folder store's
`sessions/<id>/log.jsonl` with `meta.json` beside it, a session in both
listed once from the one written last. Either is parsed whole. The title
column (or `meta.json`'s) is its name, the first message with
`is_user_input` its prompt title, `working_directory` its folder. Devin
writes a prompt again each time it builds its context
(`compact/prior_node_ids`) and each reply twice, so a message is read once by
its `message_id`, and a request's tokens once by its `request_id`, as
Usage counts them. The transcript has what the user typed (a user message
Devin wrote itself is context), and the agent's words and tool calls. The
sessions testdata/devin holds (Devin CLI 3000.11.234) have no other kind
of message, so what a tool answered and a compaction's summary are not
read. `linesFile` is false for Devin, since a database row is no file to
prefilter; the said index reads a changed session whole. No resume command
or delete. Tests: `TestDevinSessions`, `TestDevinTranscript`,
`TestDevinSearch`.

MiniMax Code's sessions (zyh6036 on X: with MiniMax Code Desktop
connected, neither the agent nor its sessions showed;
[`minimax.go`](../../internal/sessions/minimax.go)) are its desktop app's
and its CLI's, which run the same runtime on one data folder
(`MiniMaxDir`): each `v2/sessions/<yyyy>/<mm>/<dd>/<time>-session_<base64
id>/messages.jsonl`, the folder Usage reads its calls from. A compaction
saves the history it replaces whole as
`snapshots/g<generation>--<compaction id>.jsonl` and starts
`messages.jsonl` again at the summary, so a session is read whole, its
snapshots oldest first and then `messages.jsonl`, a message counted once
by its `message_id`; the listed size and time take the snapshots in, so a
compaction reads it again. An assistant message's `usage` counts with its
model, calls through magpie's entry included; a user message's prompt is
its text at `canonicalTextRange` (UTF-16 offsets; the rest is a system
reminder). The title and folder are the `title` and `workspace_dir` of the
session's row in `v2/sqlite/runtime-state.sqlite`
(`local_runtime_sessions`), read only and again when the database or its
WAL changes; a session with no row is titled by its first prompt. Its
requests name the same id in `x-mavis-session-id` (one of
`sessionHeaders`), so the gateway's record of them is the listed session's
(`GatewayKeys`). Its conversation (`minimaxTranscript`, which memory
learning reads too) is read the same way, snapshots then `messages.jsonl`:
each prompt as typed, a compaction's summary as context, replies and tool
calls as Pi's (`piParts`, the same message format), and the runtime's
hidden `custom` reminders left out. A subagent's session is a session of
its own, the compaction summary's call is in no file, and there is no
resume command or delete. Tests: `TestMiniMaxCodeSessions`,
`TestMiniMaxCodeCounts`, `TestMiniMaxCodeTranscript`,
`TestMiniMaxCodeSnapshotsReread`,
`TestMiniMaxCodeSessionsNeedConsent` (@minimax-ai/code 0.8.8's own files
from a sandbox, `testdata/minimax-compacted`, and the database's own
CREATE statement), `TestMiniMaxCodeNamesItsSession` (its recorded request
headers).

CatPaw's sessions (KenyonCode on X,
[`catpaw.go`](../../internal/sessions/catpaw.go)) are the conversations
Meituan's CatPaw IDE keeps in `~/.sankuai/CatPawAI/sqliteDB/globalCache.sqlite`
(SQLite in WAL mode, `%USERPROFILE%` on Windows): `t_conversations` (id,
`parent_conversation_id`, title, `workspace_id`) and `t_ui_messages`, each
message's `content` the agent's message object as JSON. A conversation is
listed once it has a `user_prompt`; a subagent's (one with a parent) is
filed under its parent, with its tools and tokens but not its prompt. A
response's thinking, text and tools each carry its `tokenUsage`, so it
counts once by `responseId`, at the largest usage seen; a cache read
named on its own (`cache_read_tokens`) is apart from `prompt_tokens`, one
from `prompt_tokens_details` inside it. The title is CatPaw's unless it is
a placeholder of its own (`新对话`, `对话 <date>`, its 50-character cut),
and the folder is `workspace_id`'s (a `.code-workspace` file's folder,
none for `defaultWorkspace`). Read only, no resume or delete. Tests:
`TestCatPawSessions`, `TestCatPawTranscript` (rows made by CatPaw's own
CREATE statements and message shapes; no signed-in conversation was had).

Dim alpha's sessions (#7990, [`dim.go`](../../internal/sessions/dim.go))
are the rows of `rust/dimcode.sqlite` in Dim's folder: `DIMCODE_HOME`
as given, else `.dimcode-alpha` in the home folder (`USERPROFILE` on
Windows), one helper (`sessions.DimDirIn`) for this reader and
`internal/agent`'s Connect. It is one store for every session, written
by Dim's daemon in WAL mode (format 53): `agent_sessions` (config,
`leader_session_id`), `session_metadata` (title), `session_catalog`
(cwd, preview, `updated_at_ms`) and `timeline_events` (kind and a JSON
body: one event, or the text and thinking deltas of one request in one
row). A session is listed once it has an `input/message` with
`data.user` (Dim's own test of a prompt; agents' messages and reports
come as raw blocks). A collaboration's member (`leader_session_id` set)
is filed under its leader, with its tools and tokens but not its task.
A fork's main line copies its source's through its `session/forked`
event, so the rows up to it count in the source only. A call's own
events (`parent_call_id`) are no prompt or reply. Tokens are
`model/usage`, once per session and `request_id` (the largest), by the
model its `model/call` asked: `promptTokens` holds the cache reads and
writes, so Input is what is left. A `<dim-…>` block a capability put
after the first (a skill, a hook's context) is not the user's words
(markup.rs). The listing and each session's parse run in a read-only
transaction on a read-only connection; magpie never writes, locks or
migrates the file. A read that fails (Dim's daemon holding it) is
"unknown", not "no sessions": the last listing stands, cold, and so does
each parse (`parseDim` is a grow parser and gives back the last one).
The listing never adds up every event (seconds a pass, under `mu`, over
millions of them; yyhhyyyyyy on X). What each line of a session adds
up to (rows, their `last_sequence`s, bytes, prompts: what the session's
`rev` is made of) is kept in `dimIdx` ([`dim_index.go`](../../internal/sessions/dim_index.go)),
and a pass reads `timeline_branches`' heads, which Dim moves in the
transaction that writes the line, then only the lines whose head moved,
from their last row counted on (a key range; Dim grows a line's last row
in place, so that row is read again, and a line gone back is read
whole). Nothing is read while the database's files stand as they were
(`dimRevision`, never while a rollback journal is there). More than
`dimInline` sequences to read (the first pass over a large store) are
read behind, on a connection of their own and outside `mu`; meanwhile the
pass lists the last listing's sessions, and those Dim's own
`timeline_events_users` index has a prompt of, cold, so their parses
stand. A body Dim rewrites in place without writing its line (an image
upgrade's migration) keeps its old size until the line is written again.
Dim sends no session header and no `prompt_cache_key` (its session and
request ids stay in its own recording), so its requests are matched to
these sessions by the first prompt typed in the session: every request
carries it as the first user text after Dim's `<dim-state>` messages,
and the session keeps it as the first text block of its first
`input/message`. The gateway keys a Dim route by it (`Route.Conv` =
`sessions.DimConv`, read from the body as Dim sent it, `dimConv`), the
session lists the same id among its `Convs`, and the Routing page names
the route by it as it does dsh's (`convAgents`; quentin_hsu on X). The
listing that names such routes (`routeSessions`) is made in the
background, never in the page's trace: a first listing, or one after an
upgrade that parses every session again, took seconds to minutes over a
large history, and the Routing page stayed blank waiting for it
(yyhhyyyyyy on X). A trace waits `convsWait` (1s) for it, then goes out
with the owners known so far and their listing's `owners` count; the page
sends that back, and a listing come since sends every kept route again,
named (`TestRoutingTraceNeverWaitsForTheListing`,
`routing-owners-again.test.cjs`). Two
sessions opened with the same words name neither; a fork repeats its
source's first prompt, so its requests and its source's name neither
once both are listed; a member's requests (its task) and Dim's own
title and suggestion calls are not matched. Read only, no resume or
delete. Tests: `TestDimSessions`, `TestDimTranscript`,
`TestDimBusyKeepsLastRead`, `TestDimListReadsWhatChanged` (each pass
equals adding up every event, and reads only what changed),
`TestDimReadsBehindOutsideMu`, `TestDimScale` (with
`MAGPIE_DIM_SCALE_HOME`: a generated store's pass times), `TestDimDir` (rows made from Dim's own
CREATE statements and event types), `TestDimSessionConvIsItsFirstPrompt`
and the gateway's `TestDimRequestsAreKeyedByTheirFirstPrompt` and
`TestDimRoutesCarryTheirFirstPrompt` (the rows and requests real dim
0.1.0-alpha.30 wrote and sent against a local endpoint in a sandbox
home), gui's `TestRoutingDimRoutesNameTheirSession`.

Hermes Agent keeps its sessions as rows in each profile's `state.db`
(SQLite in WAL mode): the home (`HERMES_HOME`, else `~/.hermes`, else
`%LOCALAPPDATA%\hermes` on Windows) and each `profiles/<name>`
(`HermesDirs`). A session's path is the database and `#` its id. What
was said is read from the same rows its counts are (`hermesTranscript`,
through `eachMessageOf`): a rewind's dropped rows and model-only
scaffolding are left out, a compaction's archived turns are kept once,
and a row Hermes never shows (`display_kind` `hidden`) is skipped. A
row's content is Hermes's `_encode_content` (the text, or `\x00json:`
and its parts); an assistant's `reasoning` (or `reasoning_content`) is
its thinking, its OpenAI `tool_calls` its tool uses, and a `tool` row's
answer is named by its `tool_name`. A compaction's handoff summary is
context and the turn after its end marker is said (`hermesDisplayText`).
Before, Hermes had no transcript, so Show conversation, search and
memory learning passed every Hermes session over (CFK on Discord).
Read only, no resume or delete. Tests: `TestHermesTranscript` (Hermes's
own CREATE statements, schema 31, and row encodings; no real Hermes
conversation was read), `TestHermesSessionsRead` in memdistill.

ZCode keeps its CLI sessions in OpenCode's tables in
`~/.zcode/cli/db/db.sqlite`, and a session's path is that database and
`#` its id. Since #8032 (nonamelane) what was said is read from its rows
(`zcodeTranscriptRows`, in `transcript_zcode.go`). The store is opened by
`zcodeFileOf` for an entry `<ZCode's db>#<id>` only, never another path an
entry names, and without the listing's `COUNT` join over every message
(seconds on a large database); a session no longer in the database has no
transcript. A message's id is its row's, not its JSON's. Rows are read in
ZCode's `sequence` and then `rowid` order: a fork or side chat copies the
original rows with their first timestamps after its own, so time order
would put them out of place; a database without `sequence` falls back to
`rowid`. A user text part whose `semantics.origin` is not `real_user`
(`agent_runtime`, `system`) is context, not said, so search and memory
learning skip it; a synthetic part is dropped. A row that doesn't parse,
or a part over 8 MiB, is skipped and the rest is read. Before, ZCode had no
transcript, so Show conversation, search and memory learning passed every
ZCode session over (an X report). Read only. Tests: `TestTranscriptZCode`,
`TestZCodeTranscriptSearches`, `TestZCodeTranscriptWithoutSequence`,
`TestZCodeTranscriptSkipsBadRows`, `TestZCodeTranscriptSkipsOversizedPart`,
`TestHasTranscriptZCode`, `TestZCodeFileOfDoesNotJoin`,
`TestZCodeFileOfOnlyItsDB` (ZCode 0.2's schema as the reporter gave it; no
real ZCode conversation was read), `TestZCodeSessionsRead` in memdistill.

## Local Gateway Conversation Recording

The Sessions page offers an explicit, default-off recording switch. Confirmation
discloses that prompts, replies and tool results can contain private files and
code. The switch is a card above the session list that says what is kept and
where (this computer only, and for how long and how much, `gatewayKeepWords`
in `plugins/sessions/settings.js`). It shows only where it
applies: on an agent whose list has gateway sessions (`gateway` on a
`/api/sessions/manage` row), in gateway mode, or while recording is on or text
is kept. Its "Delete saved conversations…" shows while
`/api/sessions/manage`'s `recorded` says some text is kept
(`sessions.HasGatewayConversations`, true when the folder can't be read), and
asks in magpie's own dialog first. `Settings.GatewayConversations` is machine-local consent:
`settings.SetGatewayConversations` updates it under the settings file lock.
Other Settings saves retain the latest stored consent under that lock, so an
older snapshot cannot re-enable recording after it is stopped. `KeepOwn`
also prevents sync/restore from enabling it.
`POST /api/sessions/recording` changes this switch; `clear: true` disables it and
erases only locally recorded gateway content (the store and deleted sessions'
text in the trash), leaving usage and native files.
The existing browser-mode authentication guard protects these APIs; this is an
administrator view, not per-caller-key access control.

[`recordConversation`](../../internal/gateway/conversations.go) wraps
`serveAgent` outside protocol translation and gateway middleware. It records
one client-facing exchange, not each retry, only under the session the client
named, using the same `usage.AgentOf` identity as the usage projection, so
every recorded conversation has a Sessions row that opens it. Codex's direct `/backend-api/codex/responses` relay is captured too.
Internal helper calls, token counting, embeddings, model listings, and compaction
paths that do not pass through these entry points are not recorded.
Recording adds no header and changes none, so routing and prompt-cache
affinity see the request as the client sent it. The existing protocol
readers handle Chat, Anthropic, Responses and Gemini; streaming replies use the
existing decoders, with completed Responses items retaining custom tool calls.
Only content actually sent through the gateway is available. Images are shown
as placeholders, their base64 taken out before the 8 MiB input cap
(`leanImages`), so a turn of pictures keeps its text (matrix0487 on Discord;
`TestFileIDConversationStillShows`); hidden reasoning, client-only operations and unsupported wire
items cannot be reconstructed. This is not a raw request archive or remote
session synchronization, and existing S3 archives are not imported.

[`SaveGatewayTurn`](../../internal/sessions/gateway.go) stores normalized,
scrubbed exchanges in one append-only `turns.jsonl` per
`gateway-conversations/<UTC date>/<identity hash>/` under
the Magpie config directory, using 0700 directories and 0600 files. Each line is
one bounded turn; legacy per-turn JSON files remain readable until they expire.
An incomplete final append is omitted from reads (marked truncated) and removed
before the next append; complete earlier lines remain available. No headers are
stored; a turn says whether it came from another computer (`From`) and the id
of its gateway key (`Key`), which is what
[memory](memory.md) learns from it by. Known secrets and secret-named JSON
fields are scrubbed, but arbitrary sensitive text is not guaranteed removable.
Response capture uses an 8 MiB temporary spool; input is bounded to 8 MiB too.
Each direction of a turn keeps 64 KiB of parts
([`gatewayBound`](../../internal/sessions/gateway.go)). The input's budget
goes first to the request's own user text, the text parts of the user
message it ends on (`gatewayAsked`), shared evenly when they are over it;
a request that ends on a tool's result asks nothing new and reserves
nothing, so its question isn't shown again as new. What is
left goes to the system prompt, tool list and history in request order. Kept
parts stay in request order. A system prompt and tool list over the budget
would otherwise leave a short new question out of the recording, so it
could be neither read nor searched (#6541). Every message is the end of the request
sent right after it, so each is recorded at least once; history
dropped from a later turn is not repeated in the transcript. The output's
budget is spent in order, from the reply's start.
Normalized turns are bounded to 1 MiB on disk, individual parts to 64 KiB,
and each daily session file to 256 MiB, or the store's limit when that is
lower. A full daily session file rejects further recording that day. Hourly
background cleanup removes expired buckets and the oldest files above the
store's limit; this is a soft store limit between cleanup passes.
Saving a turn does not rescan the whole store, and background traversal and
sorting do not hold the save lock.
Capture, parsing or persistence failure does not change the model response;
filesystem failures are logged without conversation bodies.

Content older than the days kept is excluded from reads. The serving gateway
cleans up expired UTC-day buckets at startup and hourly, including with recording
off; the daily layout means physical cleanup can lag the read cutoff by one day.
Disable-and-clear and writes share a lock and recheck the consent generation,
preventing an in-flight request from refilling a cleared store even if recording
is enabled again before that request completes.

How long and how much is kept is the user's (wangdepan on X):
`Settings.GatewayKeepDays` and `GatewayKeepMB`, machine-local (`KeepOwn`),
0 for the defaults (7 days, 256 MiB) and -1 for for ever or no limit, up to
36500 days and 1 TiB (`Save` refuses past them). They are set in Settings ›
Privacy's Advanced (`renderGatewayKeep`), which the Sessions page's
Settings › names wherever the recording card shows, gateway mode included,
and with `magpie settings set gatewayKeepDays|gatewayKeepMB`. A save that
doesn't send them keeps them (`settingsapi.Merge`). Fewer days hide what
falls outside at once (reads, titles), and the next hourly cleanup removes
it, with the oldest files over a lowered size; raising either removes
nothing, and with for ever nothing expires, the trash's text included. With no day limit the reads list the store's day
folders instead of counting back seven, and a listing's titles index the
store once (`gatewayWhere`). Tests: `internal/sessions/gateway_keep_test.go`,
`TestGatewayKeepKeptAndBounded`, `TestGatewayKeepKeptUnlessSent`,
`TestGatewayKeepListed` (the Sessions listing's `keepDays`/`keepMB`, which
the recording card and the trash note word); browser
`gateway-keep.test.cjs`, `sessions-to-settings.test.cjs`.

`GET /api/sessions/transcript` still prefers a matching native session. Otherwise
it reads a known gateway session's last 128 retained exchanges. A full exact
previous-history prefix is omitted from the next request, while repeated new
messages are preserved. System/tool-definition context is separately collapsed
when unchanged. Compacted, edited or incremental contexts may repeat material;
they are never guessed into a single canonical history. The existing transcript
display bounds apply and truncation is marked. Empty/expired/missing content
has an explicit empty state and all gateway transcripts identify their source.
The page invalidates pending transcript reads on reload or clear. A completed
read updates the current open transcript after redraw, and an older response
cannot replace content fetched after clearing the store.

`GET /api/sessions/markdown` and `POST /api/sessions/export` take the same
choice: a native session is written from its file (`sessions.WriteMarkdown`),
and otherwise a known gateway session from what its transcript reads
(`sessions.WriteGatewayMarkdown`, "Recorded by: magpie's gateway", with a note
when turns or a part's end weren't kept). A magpie that others reach as a
remote magpie has no file of their agents' sessions, so this is the only way
it can export them. Both take `only=said` (the Sessions page's Export
Markdown menu, "Messages only"; usrname1833 on Discord): `sessions.KeepSaid`
keeps the user's and the agent's text and images, leaves out thinking, tool
calls and results and context, says so under the heading, and names the file
`…-messages.md`. Any other `only` exports the whole conversation.
Verification: `TestGatewaySessionExportsMarkdown`, `TestSessionExportOnlySaid`,
`TestMarkdownKeepSaid`, `TestGatewayMarkdownKeepSaid`; browser
`sessions-export.test.cjs`.

The conversation sheet (`drawTalk` in the sessions plugin's `client.js`)
draws each turn as the user's words (`sess-ask`), one fold of its steps
(`details.sess-steps`, "N steps": thinking, tool calls and results, context
and what the agent said on the way), and its last words (`sess-final`, the
turn's last assistant text). A turn with no last words shows its fold only.
In the fold each step is a line (thinking, context) or its first three lines
(`brief`), and a click or Enter shows it whole. Which folds and steps were
opened survives a redraw (`stepsOpen`, `stepFull`); a search hit inside a fold
opens it. A fold's steps are drawn when it is first opened (the summary's
click, before the fold shows, so it never opens empty), or at once when it is
open from before or holds the hit. `[data-turn]` is on the user's messages,
always drawn, so it still counts the turns. With 300 turns of 8 tool calls,
the sheet has 4,233 nodes instead of 30,933. It opens in 199ms instead of
245ms in Chromium, and 227ms instead of 361ms in WebKit. Verification: browser
`sessions-talk-steps.test.cjs`.

A transcript holds the first `transcriptMax` (400,000) characters of its
parts, thinking and tool output included, and says `cut` when there was
more. The sheet then ends in "Show the rest": it asks
`GET /api/sessions/transcript?…&after=<n>` (`TranscriptAfter`,
`SubagentTranscriptAfter`; n is `from` plus the parts it holds), adds what
comes back and draws the turns again, until a read is not cut. Before, the
sheet stopped at the cut with a muted line and no way on, so a long
session's last turns couldn't be seen (usrname1833 on Discord). A gateway
session's cut is turns the gateway didn't keep, with nothing after to
read: it keeps the line and gets no button. `SessionText` (`magpie sessions
show`, the sessions MCP's `read_session`) reads from `from` the same way;
it used to read the cut start again, so its "go on from" past the cut never
reached the end. The Markdown export reads the whole file and was never
cut. Verification: `TestTranscriptAfterReadsTheRest`,
`TestSessionTextReadsPastTheCut`; browser `sessions-talk-rest.test.cjs`.

A `from` that was given wins over `find`, 0 included (`ReadAsk.FromSet`):
`--from 0` (or `from: 0`, `"0"` in `read_session`) starts at the first
message. Without `from` (or with `null`), `find` starts a few messages
before the words. Before, 0 couldn't be told from no `from`, so `--from 0
--find …` started at the words and left the session's start out (#8103,
ManTouMT). Verification: `TestSessionsShowExplicitFromZero`,
`TestSessionsMCPReadAtTheWords`.

Each part of a transcript is cut to its first `partMax` (8,000)
characters, its `cut` the characters left off, while the search index
reads the whole text, so a hit can be past the cut. A read asked
`ReadAsk.Whole` (`magpie sessions show --full`, `read_session`'s
`full`) keeps every part whole (`keepAs`); parts are numbered the same
either way, since only an empty part is left out. Without it,
`SessionText` says under a cut message how many characters were left off
and how to read it whole (`TextHow.Whole`), and shows tool calls and
answers whole only with it. `magpie sessions show --json` reads through
`ReadTranscript`, the same read as the text: from `--from`, else at
`--find`, a page of `--max-chars` when given (else up to
`transcriptMax`, as before), with `next` the `--from` of the rest and
`notes` naming `--full` when a message was cut. Before, `--json` read
from the start whatever `--from` said, and nothing could show a message
past 8,000 characters (hdhfhf_hdh219 on X). The sheet
(`/api/sessions/transcript`) still shows a long message's first 8,000
characters with no note; its Markdown export is whole. Verification:
`TestReadTranscriptWhole`, `TestSessionTextWhole`,
`TestReadTranscriptPages`, `TestSessionsShowJSONFrom`,
`TestSessionsShowFull`, `TestSessionsMCPReadFull`.

`magpie sessions show agent:id` finds its session with `sessions.FindOne`,
not `Find`: each run is a new process with no listing kept (`keptList`),
and `Find` lists every agent's files and puts the newest 200 sessions
together for the one asked for, 4-5s a page over ~3000 sessions
(hdhfhf_hdh219 on X). A Claude Code session is read from every Claude
Code session's own file (what `ccFamily` judges copies and branches by)
and its own subagents' and workflow agents' files; a Codex thread from
the Codex rollouts on this computer (its identity and task title). No
other agent's folders and no WSL distro are listed. What it gives is
`Find`'s, with `copies` set as the listing sets them, also for a session
older than the listing's 200; any other agent, or a session not found
so, is `Find`'s. Verification: `TestFindOneIsFindWithoutAFullPass`,
`TestSessionsShowListsOneAgent`.

The id T3 Code gives a thread (its "Copy thread ID") is no agent's session
id, so `magpie sessions show` with one said "no session" (target_current_ on
X). An id no agent has, or `t3code:<id>`, is looked up in T3 Code's
`statev2.sqlite` (`FindT3Thread` in
[`t3code_thread.go`](../../internal/sessions/t3code_thread.go)):
`orchestration_v2_projection_provider_threads` gives the driver and the
agent's own id (Pi's is its session file's path), and that session is shown.
`read_session` of the Magpie Sessions MCP server takes one too. The folder is
`$T3CODE_HOME` or `~/.t3`, `userdata` or `dev` in it; the database is opened
with `OpenUntouched`, so nothing is written there and no `-wal` or `-shm`
left. A thread handed from one agent to another names each session, the one
it is in now first, and shows none. A database that can't be opened, has
other tables, or is from before T3 Code V2 (`state.sqlite`) is
`ErrT3Unread`: it says magpie couldn't look, not that there is none. T3 Code
turned off in what magpie reads, it isn't opened. The titles of the rows on
the Sessions page aren't taken from it (#8070). Verification:
`TestT3ThreadSessions`, `TestT3ThreadLeavesNothingBehind`,
`TestT3ThreadsUnread`, `TestSessionsShowT3CodeThread`,
`TestSessionsMCPReadsAT3CodeThread`.

The sheet's "turn i / N" counts the whole session. A first read that is cut,
or starts past the start (a search's, `from` > 0), carries `turns`, the
user's text messages in the whole file, and `turnsBefore`, those among the
`from` parts it skipped (`sessions.Counted`, `SubagentCounted`; a turn is
the `turn` of `TurnsOf`, the same parts the sheet marks `[data-turn]`).
They cost a second scan of the file, so a read that holds the whole session
and a `after=` read (the sheet has N already) aren't counted, and
`TranscriptOf`'s other callers (memdistill, the CLI) never pay it. Before,
N was the turns drawn, about 18 of a long real session (usrname1833 on
Discord). Verification: `TestCountedCountsTheWholeFile`,
`TestSessionTranscriptCountsEveryTurn`; browser
`sessions-talk-turns.test.cjs`.

A gateway session without a saved Desktop name is titled by what it was
first asked (YOU on Discord), not its `ses_…` id: `sessions.GatewayTitle` reads the first 8 complete turns of
the oldest recorded file of it in the days kept, takes the first user text
part that isn't a `<…>` context tag, `# AGENTS.md` or an image, and makes it one
line (`untagged`). A finished file's answer is cached by path; a growing
`turns.jsonl` with no title yet is read again. With nothing recorded at all
(the store's folder missing) it costs one stat. `gatewayListed` applies it in
every list (`/api/sessions`, `/manage`, `/one`, the stats summaries); a session
with no saved Desktop name or recorded text keeps its id as title.

`GET /api/sessions/search?agent=&q=` finds an agent's sessions by what was said
in them, for the Sessions page's filter. The query is lowered and its spaces
made one (`sessions.NeedleOf`); under 2 runes it searches nothing. Native
sessions of an agent whose files are read (`HasTranscript`) are read from their
own file (`SearchSession`), first through a byte prefilter (`mayHold`: the
query's longest word, in pieces between what a URL may escape (`rawWords`:
`api.example.com/v1` is `api.example.com` and `v1`), ASCII case folded
without a copy, in 1 MiB chunks. A word is looked for by its two bytes that
session files hold least of (`foldCommon`), at 32 places a step (`fold.go`): by
its first letter, every "t" of a file stopped the search for "test". The
prefilter is skipped for zstd files, for queries JSON may escape, and for a session whose
path isn't the file its conversation is in, `linesFile`: an OpenCode session's
info file or database, a Cursor chat's SQLite store, whose newest pages sit in
its `-wal`; `search_db_test.go`), then decoded only to
the first match in what the user or the model said, else in a tool's call or
answer. A query of several words matches a part holding every one of them,
anywhere in it; words in double quotes must be side by side as typed
(`needleTerms`, `matchIn`; `client.js`'s `termsOf` marks the same words).
Before, the query was one phrase, so "alpha beta" missed "alpha 和 beta"
(cryingLiu on X). A part with URL escapes is also matched with them undone
(`matchText`, `urlUnescaped`; `client.js`'s `holds`), so `api.example.com`
finds `%2Fapi.example.com` (lucgry on Discord); a run of escapes that makes
no character is left as it is. A word typed with letters that aren't
ASCII is not found where a URL holds it escaped: the prefilter looks for
it as typed. The match shown runs from the first word to the last
when they are within 80 runes, else is the first word. Of a Claude or Codex file
only the lines holding every word of the query are decoded (`readTranscriptOf`,
a part being one line's; `lineHolding` asks for the word of the rarest bytes
first); Pi's tree is read whole. Without that, one 1.3 GB
Claude session took the whole 8 seconds; with it, all 58 of the owner's (3 GB)
are searched in 3–7 s on a loaded machine. Gateway sessions, and the native sessions of an agent whose files aren't
read (then `unread: true`), are searched in their recorded transcript
(`SearchGateway`). System prompts, tool definitions (`role: system`, `kind:
context`) and images are never matched. Sessions are read newest first by 4
workers at most, stopping at 200 hits or 8 seconds (`cut: true`, with
`searched` of `total`); the request's context cancels the read, so the page's
next query ends the last one. Each hit carries the match with up to 36 runes
before and 120 after, cut ends marked "…". The page waits 300 ms after the
last keystroke, aborts the request in flight, shows a title, folder, id or
model match at once, adds the sessions the search found with their snippet
(the match in a `<mark>`, built as text nodes), and says when it is
searching, cut short or limited to recorded text.
Implementation: [`internal/sessions/search.go`](../../internal/sessions/search.go),
`searchSessions` in [`internal/gui/sessions_manage.go`](../../internal/gui/sessions_manage.go),
[`internal/gui/assets/plugins/sessions/client.js`](../../internal/gui/assets/plugins/sessions/client.js).
Verification: `TestSearchSession*` (`TestSearchSessionReadsOnlyLinesWithTheWords`
for the line filter), `TestFoldWord*`, `TestFoldWordsAreLookedForByTheirRarestBytes`,
`TestFoldCommonHasEveryASCIIByteOnce`, `TestMayHoldSkipsAFileWithoutTheWords`,
`TestGatewayTitleAndSearch`, `TestSessionsSearch*`; browser
`sessions-search.test.cjs`.

`agent=*` searches every agent's sessions, for the page's list of them all
(`searchEvery`). Reading each agent's files from the start for every query
would take minutes, so their own are looked up in the index of what was said
(`SearchSaid`, below), with `indexed` of `listed` in it and `listing` while
they are still being found; the page says so and asks again every 3 s, as it
does for Other agents, which that list has no need of. Sessions seen only
through the gateway aren't in the index and are read as above. Each hit names
its `agent`: two agents can hold one session id. `TestSessionsSearchEveryAgent`.

With `only=typed` (on `/api/sessions/search` and `/api/sessions/said`) only
what the user typed in each turn is searched (choco9527 on Discord: a team's
12.7k gateway sessions all matched a word their system prompt, or the history
sent again with every request, held). The page's search field has a menu
button beside it whose "Only what I typed" turns it on; the choice is kept in
`localStorage` (`magpie.sessionsOwnWords`) and the button is marked while it
is on. (The same menu lists the folders as a tree or as a list: gui-shell.md.)
In a native file it is the user messages' text parts and the commands
they ran (`<command-name>` as `/name args`), each read as routing reads the
user's words (`sessions.UserWords`, set to the gateway's `userWords`: system
reminders, `<environment_context>` and other text the agent puts in are
dropped), and not Claude Code's compaction summary or a command's output
(`notTyped`). In a gateway session every turn recorded in the days kept is
read, not only the ones the transcript shows, and of each turn only its own
request's trailing user text (`gatewayAsked`; a WorkBuddy or Cursor block's
`<user_query>` apart from its context): never the history before it, a tool's
result that carries a turn on, system or developer messages, tools or a
reply. A turn the agent made for itself is skipped by its
`sessions.GatewayTurn.Kind`, which the gateway records
(`conversationKind`): Codex's `X-Openai-Subagent` calls (title, guardian,
memories, compaction), a compaction, Claude Code's auto mode check and
AgentSummary, a Claude Code subagent's turn (`X-Claude-Code-Agent-Id`, kind
`subagent`) and a Claude Code call with no tools and a small `max_tokens` (a
title or suggestion, under any key: `claudeCodeAsks`). A turn recorded before
turns had a Kind is judged by its content (`sessions.GatewayAside`,
`asideTurn`): a compaction, auto mode or AgentSummary, and a Claude Code turn
with no tools. An old record's Codex title and guardian calls and Claude Code
subagent turns can't be told apart, and are searched as the user's. A word
only in history whose own turn wasn't recorded isn't found.
Implementation: [`internal/sessions/search_typed.go`](../../internal/sessions/search_typed.go),
[`internal/gateway/conversation_kind.go`](../../internal/gateway/conversation_kind.go).
Verification: `TestTypedSearchFindsOnlyWhatTheUserTyped` (Claude Messages,
Codex Responses, Gemini, OpenAI Chat and legacy turns),
`TestSearchSessionTypedFindsOnlyTheUsersWords`, `TestGatewayTypedIsTheTurnsOwnAsk`;
browser `sessions-search-typed.test.cjs`.

### What was said in every agent's sessions

The same search over every agent at once (cryingLiu on X) can't read the
files each query: this computer's Claude Code history alone is 29 GB in
7,390 files. `sessions.SearchSaid` asks an index of the words said in them,
`said-v4.db` beside `sessions.json`: an SQLite FTS5 table with no text kept,
only which words are in which session (`content=''`, `detail='none'`; the
user's and the model's text, and each tool's call and answer, `indexed`,
each also with its URL escapes undone). `said-v1.db` held the text alone,
so a domain or a word only a command or its output had was found by
nothing (cryingLiu on X); `said-v2.db` held the words as written, so
`%2Fapi.example.com` was `2fapi` and `api` didn't find it (lucgry on
Discord); `said-v3.db` said which session has the words but not where in
it, so a search read the whole file of each, 11 GB of one, and it held the
base64 of the pictures a Codex tool answered with (18 GB of an 18,181
session history's words, 80 MB without). They are deleted when
`said-v4.db` is opened (`saidOld`) and the new one is made again. The file
is made 0600 before SQLite opens it (`sqlitedb.KeepPrivate`), so its `-wal`
and `-shm`, which take its mode, are the user's alone too; so is an
artifact's `data.db`. It is made the first
time a search asks, in the background, the newest sessions first, from the
sessions `sessions.json` already lists (`saidSessions`), and brought up to
date by the next search more than 10 s on (`saidStale`): a Claude Code or
Codex file that grew is read from where the last read ended (`upto`, at a
line's end), any other session again whole when its files changed, and a
session gone or rewritten is dropped. A search waits for that at most 2 s
(`saidWait`) and is otherwise answered from what is indexed, saying
`indexed` of `total`; while the first listing of the sessions is still
running (about 50 s over a 29 GB Claude Code and 60 GB Codex history with
a cold `sessions.json`) it says `listing` instead, so neither the page nor
the MCP server reads an empty first answer as "no session says it". Three
minutes after the last search (`saidIdle`) the index is closed, its list of
the sessions goes with it, and what SQLite had mapped is given back
(`sqlitedb.GiveBack`). The next search opens it, and waits for the sessions
to be listed again however long that takes (`relisted`), since without them it
would find nothing. Words are letter-or-digit runs matched by their start
(`auth` finds `authentication`); Chinese, Japanese and Korean go as each
two characters side by side (`saidWords`, `saidTerms`). The index only says
which sessions are worth reading: those are read newest first
(`searchFound`) for the hit and the words round it, to `limit` hits. A row
holds the words of up to 50,000 distinct ones (`saidChunk`) and, of a file
that only grows (`saidGrows`), of 4 MB of it (`saidRowBytes`), with where
those lines are (`chunks.lo`, `chunks.hi`). A part's words are all in one
row, so a search asks for rows that hold every term and reads their lines
alone (`searchLines`); another session, or a file shorter than the index
read or moved since, is read whole with `SearchSession`.
A Claude Code line is read in one pass (`ccSaidLineOf`), for the index, a
search and an opened transcript alike: a tool's second copy of its answer
(`toolUseResult`), a picture's base64 and the message of a line that is
neither the user's nor the model's are passed over and copied nowhere, and a
line it isn't sure of (a member twice, in other letters, of another kind) is
left to encoding/json (`TestClaudeLineAsBefore`).
After 6 s of reading (`saidReadMost`) a search with a hit gives what it has,
in the middle of a session too; one with none yet reads the session it is at
to its end or first hit.
`SaidFound.Cut` says there may be more, and `Slow` that the reads ran out
of time; `SaidText` then names the most one search gives (`TextHow.Most`)
and how to narrow it (`TextHow.Narrow`), and never says to ask for a
higher limit at that most or out of time.
An agent is asked for by its id or any name it goes by, in any case, its
spaces and dashes left out (`sessions.AgentOf`, names from
`agent.All()` through `AgentNames`): `Codex`, `claude code`. One it doesn't
know is an error naming the agents with sessions here, where an agent
typed as `Codex` used to find nothing and say nothing said the words.
An agent magpie may not read (`Reads`, Settings › Sessions and gateway
mode) is left out of every answer at once and out of the index on its next
update; turning gateway mode on or off closes the index (`Reset` →
`ForgetSaid`, which stops a refresh running at the next session).

- `GET /api/sessions/said?q=&agent=&not=&limit=` is the Sessions page's:
  under the agent's own list, the sessions of other agents that said the
  words (Other agents), asked again every 3 s while the index is still
  reading. The page asks with `not=` the agent shown, whose sessions the
  search leaves out before `limit` counts. The page used to ask for every
  agent's and leave the shown agent's out of the answer, so 30 newer Codex
  hits took the whole limit and the Codex page showed no older Claude Code
  session (cryingLiu on X).
  The page asks nothing in gateway mode.
- `GET /api/sessions/transcript?…&find=` reads the conversation from a few
  messages before the first part that says the words (`TranscriptAt`,
  `transcriptLead`), with `from` the parts left out. A hit, in the agent's
  list or another's, opens the conversation sheet there: the part is ringed
  (`sess-found`), its words marked with the CSS Custom Highlight API where
  the browser has it, and the sheet, never the page, scrolled to it once.
- The `magpie-sessions` MCP server (`SessionsMCPPath`,
  `/mcp/magpie/sessions`, [`sessions_mcp.go`](../../internal/gateway/sessions_mcp.go))
  gives an agent `search_sessions(query, agent?, days?, limit)` (at most
  50 hits) and
  `read_session(session, find?, from?, max_chars?, full?)`, as text: each hit's
  `agent:id`, title, folder, time and the words round it; a read numbers
  each message, shortens tool calls and answers, leaves thinking out, and
  says how to go on (`from=`). A read with `find` shows the part holding
  the words first: whole when it fits, else the words with what fits of
  the part round them (`hitText`, `hitWindow`), then the messages before
  it that fit `max_chars`. Before, it read from a few messages before the
  words and was cut at `max_chars` before reaching them. A `find` no part
  holds is an error (`ErrNotSaid`) naming `from=0`, where it gave the
  session's start as if the words were there. `ReadTranscript` (`--json`)
  holds the found part the same way, cut round the words when it is past
  `partMax`. Like Magpie Memory it answers the agents on
  this computer alone, never another computer's key or a web page. The
  Library offers it as opt-in, run as `magpie mcp sessions`
  (`browsermcp.RunSessions`).

Implementation: [`internal/sessions/said_index.go`](../../internal/sessions/said_index.go),
`TranscriptAt` in [`transcript.go`](../../internal/sessions/transcript.go),
the `said` route in [`sessions_manage.go`](../../internal/gui/sessions_manage.go).
Verification: `TestSearchSaid*` (`TestSearchSaidReadsAGrownFileFromWhereItEnded`,
`TestSearchSaidLeavesOutAgentsNotRead`, `TestSearchSaidLeavesOutNotBeforeTheLimit`),
`TestSaidRouteLeavesOutNotBeforeTheLimit`, `TestSaidWords`, `TestSaidTerms`,
`TestSearchFindsWordsInsideURLEscapes`, `TestSaidIndexTakesTheOldOneAway`,
`TestSaidIndexClosesIdle`, `TestSaidIndexStaysOpenWhileRead`,
`TestSearchSaidWaitsForTheListAfterIdle`,
`TestTranscriptAtStartsBeforeTheHit`, `TestSessionsMCP*`
(`TestSessionsMCPFindsWhatCodexSaidAndRan`, a Codex rollout with Windows'
line ends), `TestReadFind*`, `TestAgentOf`, `TestSaidTextAtTheMost`,
`TestSessionsServerInDiscover`, `TestGatewayModeListsNoOwnSessions`;
browser `sessions-said.test.cjs`, `sessions-said-others.test.cjs`,
`library-sessions-mcp.test.cjs`.

Verification: `TestGatewayConversation*` (`TestGatewayConversationNeedsTheClientsSession`
and `TestGatewayConversationClientRequestPrefixedSession` for the two rules above), `TestGatewaySessionHistoryAndCalendar`,
`TestGatewaySessionsNativeWinsBeforeLimits`,
`TestGatewayStatsRebaseNativeCalendar`, `TestCORSKeyThroughTheServer`,
`TestSessionsDeleteGatewaySession`, `TestGatewayDeleteTrashExpires`, `TestGatewayPurgeKeepsItHidden`, `TestGatewayDeleteNothingRecorded` and
`TestGatewayRestoreRefusesForeignItems`; browser
`gateway-conversations.test.cjs`, `sessions-talk.test.cjs`,
`sessions-gateway-delete.test.cjs`, and locale checks.

## Carrying a session on in another agent

A session row's Continue in (`carryPick` in the Sessions plugin's
`client.js`) lists the other agents that can go on from it, from
`Session.Carry` (`carries` in
[`internal/sessions/carry.go`](../../internal/sessions/carry.go)). Sessions
in WSL and sessions without a local file have no carry. Kiro Crew is the
only read-only source and the only one that can ask for a missing project.
Other sessions need a folder. There are two kinds:

- **From the file as it is.** oh-my-pi forks a Pi session: `Carry.Command`
  is `omp --fork <file>` run in the session's folder (#845). A Claude Code
  session goes on between plain `claude` and `claude-magpie`
  ([`carry_claude.go`](../../internal/sessions/carry_claude.go), baranwang
  on X): both read the same file, so the line is the other one's
  `--resume <id>` in the session's folder. `claude --resume` finds a
  session only under the config folder it was made with, so `Resume` and
  this carry name that folder
  ([`claude_folder.go`](../../internal/sessions/claude_folder.go):
  `CLAUDE_CONFIG_DIR=~/.claude-work claude --resume <id>`, PowerShell's
  `$env:CLAUDE_CONFIG_DIR=…;`), every folder but `~/.claude` while magpie
  runs with no `CLAUDE_CONFIG_DIR` (v0.1.6371 named none, and a session
  of Claude Magpie's `~/.claude-magpie-desktop` answered "No conversation
  found"). claude-magpie hands claude the shell's environment, its
  `--settings` over that folder's own. A session converted into Claude
  Code is written to `ClaudeDir` and named the same way. Offered only
  while magpie's `claude-magpie` launcher is beside the magpie command a
  terminal runs (`update.Launcher`) and plain claude on the session's
  folder isn't wired to the gateway itself
  (`provider.ClaudeFolderThroughMagpie`, that folder's settings.json),
  checked at most every 30s a folder. Listed, it is claude-magpie's carry; `sessions.ClaudeSide` turns a
  session whose last call through the gateway (the gateway's `Via`) came
  within 5 minutes of its last turn around: `Resume` is claude-magpie's
  line and the carry plain claude's. The list, `sessions/one`,
  `sessions/manage`, `sessions/terminal` (`usage.ClaudeSides`) and the
  TUI's list turn it the same way. The page names each by its command,
  under Claude Code's logo. Thinking another model wrote is left to Claude
  Code (it strips thinking signed by another model and, on a signature
  refusal, strips it all and retries) and to the gateway
  (`withoutForeignThinking`).
- **Converted** (`Carry.Convert`, no command). Claude Code, Codex,
  OpenCode, Grok Build, Pi and omp sessions each go on in any of the other
  five (`convertsTo`; OpenCode, Grok Build, Pi and omp from @Crayon_CN on
  X), except Pi for omp, which forks it as it is. Raft's and Cindy's
  agents (Pi's own files; omp forks them as it is too) and Qoder's CLI
  (`qoder`, `qoder-cn`, Claude Code's form) are read the same way and go
  on in those six; nothing is written for them, since their sessions are
  opened by their own app or need a sign-in magpie can't try. Offered when that
  agent is installed (`agentThere`: its binary on the PATH or its config
  folder, OpenCode's binary only, checked at most every 30s). Listing converts nothing. When the user picks
  it, `POST /api/sessions/carry` `{agent, id, to, open}` calls
  `sessions.CarryOver`
  ([`carry_convert.go`](../../internal/sessions/carry_convert.go)). It writes
  a **new** session in the target's own store and returns `{agent, id,
  command}`, the target's resume line. The page copies it, or with `open`
  (the app only, not a page in a browser) opens it in the session terminal.

For **Kiro Crew**, Continue in offers Codex, Claude Code and Pi for a
conversation with at least one prompt marked `meta.human: true`.
The preview still shows unmarked questions from older files. Scheduled
jobs can use the same role, so only confirmed human turns and their
replies go to the new agent. A relay, a retracted steer or an unmarked
user row ends the preceding turn. Tools, injected context, status
messages and attachments stay behind. Reading the list creates no files
in the target. The desktop asks for a local project when the executor is
remote (even for a matching local path) or the folder is missing or
unavailable. Cancel returns `{canceled: true}` and leaves the clipboard
and terminal alone. After a pick the server checks consent, the current
header and the presence of human turns again. The chosen
folder applies only to the copy. See `TestKiroCrewCarryAPI` in
[`sessions_kirocrew_test.go`](../../internal/gui/sessions_kirocrew_test.go).

What a conversion carries:

- **The user's and the agent's words, in order.** For Claude Code, the
  chain of `parentUuid` from the last main-thread line back to the latest
  compact boundary. Sidechains, `isMeta` lines and Claude Code's own text
  are left out: slash-command echoes, `<system-reminder>`, the local-command
  caveat. For Codex, the `response_item`s, or a `compacted` line's
  `replacement_history` in place of what came before it. Codex's
  `<environment_context>`, `<user_instructions>`, AGENTS.md and developer
  messages are left out. For OpenCode
  ([`carry_opencode.go`](../../internal/sessions/carry_opencode.go)),
  OpenCode 2's `session_message` rows in order, or OpenCode 1's messages
  and parts; a completed compaction's summary stands for what came before
  it, and synthetic and system rows and a skill's text are left out. For
  Grok Build ([`carry_grok.go`](../../internal/sessions/carry_grok.go)),
  `chat_history.jsonl` beside the listed `updates.jsonl`: a user line's
  `<user_query>` only (the rest is Grok Build's folder, rules and saved
  paths), and no line with no `prompt_index`, a `synthetic_reason`, or of
  type system or reasoning. For Pi and omp
  ([`carry_pi.go`](../../internal/sessions/carry_pi.go)), the entries from
  the leaf back by `parentId`, as Pi builds its context: the latest
  `compaction` is its summary in Pi's own words, then the entries from
  `firstKeptEntryId`; a `branch_summary` the same way; `context_edit`
  drops or replaces a message; a `!` command (`bashExecution`) is the text
  Pi sends for it, unless `excludeFromContext` (`!!`). Custom entries
  (omp's reminders, digests and exits) are left out.
- **Pasted images**, as data URLs, into the target's own image block.
- **Shell calls**, in the target's native shape with their output: Claude
  Code's Bash, Codex's `exec_command`, `shell`, `shell_command` and
  `local_shell_call`, OpenCode's `shell` (`bash` in OpenCode 1, and a `!`
  command the user ran), Grok Build's `run_terminal_command`, and Pi's and
  omp's `bash`. A
  failed shell call stays failed, except from Grok Build, whose results
  have no error flag. Any other tool (Read, Edit, Write, `apply_patch` as a
  custom tool, MCP tools) is written as the agent's own text: its name,
  input and result in fences. A result is cut at 64 KiB.
- **Not carried:** thinking, reasoning, signatures and encrypted content, and
  a compaction encrypted by OpenAI. Of Claude Code and Codex compactions,
  only magpie's own summary is read. OpenCode's attached files that aren't
  images, and images Grok Build dropped (it keeps only a notice of them in
  `chat_history.jsonl`). The model: every target goes on with its own.

What it writes:

- **Claude Code:** `<CLAUDE_CONFIG_DIR>/projects/<cwd as Claude Code names
  it>/<uuid>.jsonl`. Lines are chained by `parentUuid`, with the field order
  of Claude Code's own and `version` from the newest Claude Code session
  listed. Assistant lines have model `<synthetic>`, so the usage reader
  counts no calls and no cost for them. `claude --resume <id>` opens it.
- **Codex:** `<CODEX_HOME>/sessions/YYYY/MM/DD/rollout-<local
  time>-<uuidv7>.jsonl`. A `session_meta` carries no `base_instructions`;
  Codex uses its own. `model_provider` is what config.toml selects now
  (`CodexProviderIn`), so the thread is listed under the provider in use.
  `response_item`s are written, plus the `event_msg` user and agent messages
  the TUI shows as history. Codex indexes the file into its state database
  itself on resume, so magpie writes no index. `codex resume <id>` opens it.
- **OpenCode:** its database is written by OpenCode alone, so the
  conversation goes to its own importer, `opencode session import
  --standalone --directory <cwd> <file>` (OpenCode 2), as a session export
  in a temp file that is removed after. Ids are minted as OpenCode mints
  them, and the importer must say the one magpie made. Assistant messages
  have model `carried` under the source agent's id, with no tokens or
  cost; the session has no model, so OpenCode goes on with its own.
  `CarryResult.Path` is `<opencode.db>#<id>`. `opencode --session <id>`
  opens it. OpenCode 1, with no importer, gets the importer's error.
- **Grok Build:** `<GROK_HOME>/sessions/<cwd with every byte but A-Z a-z
  0-9 - . _ ~ %-escaped>/<uuidv7>/`: `chat_history.jsonl` (what it resumes
  from, the prompt in `<user_query>`), `summary.json` (with
  `current_model_id`, without which `grok --resume` says the session
  doesn't exist: the newest session's model, else config.toml's
  `[models].default`, else `default`) and `updates.jsonl` last, which its
  history view and magpie's listing read. No `turn_completed` is written,
  so nothing counts as spent. `grok --resume <id>` opens it.
- **Pi:** `<PI_CODING_AGENT_SESSION_DIR, else ~/.pi/agent/sessions/--<cwd
  with / \ : as ->-->/<time>_<uuidv7>.jsonl`, a `session` header (version
  3) and entries chained by `parentId` with 8-hex ids. Assistant messages
  have api and provider `carried` and model `<synthetic>` with zero usage;
  a shell call is a `bash` toolCall (`cd <dir> && ` when it ran
  elsewhere) and its `toolResult`. A last `model_change` names the
  provider and model of the project's `.pi/settings.json` over
  `~/.pi/agent/settings.json`, so Pi resumes on the user's model, not the
  carried one; with none set, none is written. `pi --session <id>` opens
  it.
- **omp:** the same entries under `~/.omp/agent/sessions/<cwd as omp names
  it>/` (`$XDG_DATA_HOME/omp/sessions` when that folder exists, not on
  Windows), headed by omp's 256-byte title slot and a header with the
  session's title. No `model_change`: omp skips `<synthetic>` and goes on
  with its default role. `omp --resume <id>` opens it.

The source file is only read. The new file is written to a temp file
beside it, synced and renamed, and is never written over an existing path.
`CarryOver` keeps the result in memory per source path, target, size and
mtime. Crew uses the destination project and a SHA-256 digest of the
complete message rows read on each click in place of size and mtime.
While the new file exists, asking twice for an unchanged session in
the same project gives the same one.

Not converted: Kimi, Cursor and the other agents, and sessions in WSL. Grok Build's sessions still have no transcript (`TranscriptOf`).

Verification: `TestCarryClaudeToCodex`, `TestCarryCodexToClaude` (real
Claude Code 2.1.310 and Codex 0.162.1 files in `testdata/carry`),
`TestCarryConvertOffered`, `TestCarryImagesAndCompaction`,
`TestCarryPiToOmp`; `TestCarryGrokRead`, `TestCarryGrokToCodexAndClaude`,
`TestCarryClaudeToGrok`, `TestGrokCarryModel`, `TestCarryOpenCodeRead`,
`TestCarryOpenCodeOut`, `TestCarryToOpenCode`, `TestOpenCodeImportedID`
and `TestCarryGrokCutAndEmpty` (a real Grok Build 1.0.67 session in
`testdata/carry/grok-tools` and real OpenCode 2.3.2 rows in
`opencode-v2.jsonl`); browser `sessions-convert.test.cjs` and
`sessions-talk.test.cjs`. Each direction was opened and continued once in
the real Grok Build 1.0.67 and OpenCode 2.3.2 against a local fake model.
Pi and omp: `TestCarryPiRead`, `TestCarryPiBranchAndEdits`,
`TestCarryPiCutAndEmpty`, `TestCarryClaudeToPi`, `TestPiCarryModel`,
`TestCarryOmpRead`, `TestCarryCodexToOmp`, `TestCarryPiOmpRound`,
`TestOmpTitleSlot` and `TestOmpFolderName` (a real Pi 1.7.0 session with a
compaction in `testdata/carry/pi-tools.jsonl`, a real omp 19.3.0 one in
`omp-tools.jsonl`); `TestCarryFromRaftCindyQoder` (qodercli 1.1.89's
lines in `testdata/qoder-1.1.89`). Real Claude Code, Codex, OpenCode and Grok Build
sessions were converted to Pi and omp and resumed in Pi 1.7.0 and omp
19.3.0, and real Pi and omp sessions converted to the other four and
resumed in OpenCode, Grok Build, Codex and Pi, against a local fake
model.

## The usage of a Remote magpie's computer

A Remote magpie whose key may see it there (`Key.Usage`,
[gateway-routing](gateway-routing.md)) shows its computer's requests on this
one (#6211). [`internal/usageapi/remote_read.go`](../../internal/usageapi/remote_read.go)
reads `GET /v1/magpie/usage/days` behind `GET /api/usage/requests`, so only
while the window shows the requests: `ReadRemotes` answers at once with how
each stands (`ok`, `off`, `old`, `away`) and asks, one read a provider at a
time, for the days `usage.RemoteNext` finds out of date, the newest first.
`off` (its key may not) and `old` (a magpie without the route) keep and
claim nothing, and `off` is said on the page with where to turn it on.
`away` keeps what was read, with its time. The CLI and the TUI ask nothing
and count what is kept.

[`remote_kept.go`](../../internal/usage/remote_kept.go) keeps the days in
`usage-remote/<computer id>/<day>.json` beside `usage-others`, and the
readers of the other computers' days read both. A computer that also syncs
its usage here has each day once: `usage-remote` holds a day only while its
copy knows more of it (`fuller`: its last call is later, or the same with
more calls), settled when either copy is written, and equal copies count by
the synced one. A call this computer sent through the other is left out by
the one that served it (`Record.Via`), as in a shared day, and a call both
report is settled by its id (`SettleShared`). The days go when the key may
no longer see them, the provider is removed, or its address answers as
another computer; a provider switched off or a `providers.json` that can't
be read drops nothing. They are for the window, the TUI and the CLI:
a gateway key's usage answers cover this computer's own calls
(`notRemotes`), and no sync or backup carries them.

Verification: `remote_days_test.go`, `remote_kept_test.go`,
`remote_read_test.go`, `usage_days_test.go`,
`usage-remote-magpie.test.cjs`, `gateway-key-usage.test.cjs`.

## Usage over the gateway, and subagents

`GET /v1/magpie/usage` and `GET /v1/magpie/usage/requests`
([`internal/gateway/usage_api.go`](../../internal/gateway/usage_api.go)) serve
the Usage page's summary and request ledger from the same builders as the
window's `/api/usage` and `/api/usage/requests`
([`internal/usageapi`](../../internal/usageapi/usageapi.go)), read-only and
without conversation text. The summary is the gateway's calls alone
(`usageapi.State` and `usage.Summarize`). The complete request ledger
includes the agents' own calls read from their session files, and its
totals, `through`, `direct` and `by` cover every matching request even
when `limit=1` limits `rows` to one. They follow `/v1/magpie/quotas`'
guard: this
machine, or another with an enabled gateway key, behind the same Host check.
A key that is held (`heldKey`: a budget, models or accounts) is refused the
summary and gets the ledger filtered to its own `CallerKey`, with its filter
lists cut to its own rows (`usageapi.OwnPage`): the ledger's facets are drawn
from every call in the period, so without the cut they would name other keys,
and the user's other computers (`TestHeldKeyIsToldOfNoOtherComputer`).
`TestUsageOverGateway` covers both, and a red when either cut is removed.
Both read their query strictly
([`internal/usageapi/params.go`](../../internal/usageapi/params.go),
`SummaryQuery`, `ReadRequestsQuery`): a parameter not in the route's list,
a period `Period.Known` doesn't take, or a `day`, `route`, `via`, `offset`,
`limit`, `failed`, `retried` or `stream` it can't read is a 400 with the
parameter in `param` (`refuseParam`), never the 30-day default. Before,
`PeriodOf` read `period=1d` and an unknown `last=24h` as 30 days, so a
dashboard summed 271,080 calls as a day's (#10921, jinpwng on X;
`TestUsageParamsRefused`). A query longer than `queryMost`, or with more
than `picksMost` agents, models or providers, is a 400 too: each pick is
compared with those before it and with every call of the period
(`TestUsageQueryHasALimit`). The
window's `/api/usage` reads stay lenient (`PeriodOf`, `FilterOf`): the GUI
writes them. `magpie usage` names a
period or flag it doesn't take too, and points a `1d` at `--last 1d`.
The summary takes the ledger's `agent`, `callerKey`, `model`, `provider`,
`account`, `purpose` and `computer`, all kept together
(`usage.SummarizeWhere`, `usageapi.StateWhere`): a narrowed summary is
worked out again on each read from the log snapshot, as a picked range is
(`whereSummary`, `summarizeKept` filters after the rename and the user's
clears, so a call is named in its group as with no filter), and never
enters the summary cache; an empty filter is the cached `Summarize`.
`magpie usage --agent/--key/--model/--provider/--account` read the same
filter through `SummariesWhere`, which filters the agents' own calls too.
An agent pick goes through `usage.ReportedAs` (`usageapi.AgentPicks`), so
`Infinitary` as the app's User-Agent spells it is the rows' `infinitary`,
and `agent=a&agent=b` keeps either (`picksParam`). A held key still gets
no summary, and its `callerKey` is forced on the ledger whatever it names
(#10921, jinpwng on X; `TestUsageFiltersCombine`,
`TestUsageFiltersTogether`).
`cache_hit_rate` on the summary, its groups and a ledger page is
`usageapi.HitRate`, the same `Totals.HitRate` the Usage page and the CLI's
`cache hit` read: cache_read over input + cache_read + cache_write less
cache_unknown, and nil, left out, when nothing is left
(`TestUsageCacheHitRate`). cache_unknown holds the prompt of calls with no
cache to count: the vendor tells none (Kiro), or the call is of a kind no
vendor caches, which `usage.Uncached` knows by its operation (embeddings,
rerank, decisions, draws and videos, audio) or by a deciding model's name
(Jev, Clef). Rows are judged when they are read, so those recorded before
are left out too (#12099, `TestHitRateLeavesUncachedKindsOut`).
`TestUsageSummaryIsGatewayOnlyAndRequestsIncludeSessions` fixes the two
scopes over the real gateway handlers and `lanGuard` (#8311, zane668).
A page of the ledger, the heatmap and a key's own page take a turn before
they read anything (`usage.QueryPageContext`, `HeatmapOfContext`,
[`query_gate.go`](../../internal/usage/query_gate.go)): three are worked
out at once and 32 more wait; one past them is a 503 with `Retry-After: 1`
(`usageBusy`, `usageUnread` in the window), and one whose reader goes while
it waits lets go of its place, reads nothing and is answered nothing. A page
already being worked out when its reader goes is finished and kept for the
next ask. Before, each ask read its blocks first and then waited for
`holdBigBuild` with no end, past its reader's going: x_iucai's v0.1.5052
held 4,437 of them at once and was killed for its memory 12 times in two
days (`TestPagesPastTheirTurnReadNothing`, `TestGoneUsageReaderReadsNothing`).
The window's cold-start wait (`coldTurn`) ends when its reader goes too. The
tray's totals, warm-up and the day plugin's `SpanOf` call `QueryPage`
directly and take no turn.
Each gateway row keeps the address its request came from
(`Record.ClientIP`, set in `appendUsage` from `peerAddr`: the connection's
own, never a forwarding header). The window's `/api/usage/requests` has it
for the Usage page's request detail; `/v1/magpie/usage/requests` takes it
out for every caller (`withoutClientIPs`), and sync's `OwnDays` leaves it
out, so it never leaves this computer. CSV export, OTel and middleware
points name their columns and don't carry it. `rowText` packs it, or the
ledger's cache reads it back empty
(`TestUsageRowsKeepTheClientsAddress`, `TestClientIPKeptHereNotShared`).
Beside it, `Record.ClientFwd` keeps the client a proxy said it passed on
(`clientFwd`, a forwarding header's address; justforlxz on X, magpie in a
cluster behind an ingress). It is only shown, on the request's page as
"192.168.50.5 via 10.42.0.7" with "as the proxy reported it" under the
pointer, and is kept and left out wherever `ClientIP` is. Adding it to
`rowText` re-keys the request cache, so every ledger rebuilds it once.
A held key is refused (`refuseHeld`, 403 `provider.KeyHeldCode`) the
quotas, their history, kept cards and refresh, and `/v1/magpie/concurrency`
(#1981); `/v1/magpie/route` tells it only routes whose `callerKey` is its
own. `Route.CallerKey` (and `CallerKeyName`, the key's name then; never
its secret) is set by `trace.beginFor` from the request's caller, so a
route begun without it is told to no held key. Both go out in the GUI's
trace and the routing history, and the Routing list's By key groups by
them (`TestTraceNamesCallerKey`, `routing-by-key.test.cjs`).
`TestHeldKeyToldNoAccounts` covers every one of these from loopback and
the LAN, for a key held each of the three ways and one held to nothing.
A held key whose owner set `access.Key.Quotas` (#2216) is told the four
quota routes, the accounts list and a pin's 404 through `scopeQuotas`
(`quotas_scope.go`) instead: cards of providers with a catalog model
`modelAllowed` lets it use, or a member of a routing group `groupAllowed`
lets it use, so a provider ticked "Only through routing groups", which
is in the catalog through its groups alone, is told too (huige545 on X),
as is a key held to one model (Yi_timeL on X; the rule was every model
of the provider, direct entries only). For a provider whose every
model it may use, every account; for one it may use some models of, an
account only when it serves one of them (`AccountServes`) on the
accounts the group it is reached through is held to (`Group.Accounts`,
`Member.Account`, `memberAccounts`). Of those, only accounts
`AllowsAccount` lets it use, matched by the card's `User` against
`AccountIDs` (a name two accounts share must be allowed both; a card no
account is known by, only where the list names none of the provider's
and the key may use every model, or one on every account). Remote cards
(`From`) are never told. A refresh of a card outside the scope is
refused, one naming none reads the scope's cards only, and a scope with
no card answers the cards routes as held. `TestHeldKeyToldItsOwnQuotas`
covers each route for a provider-wide key, a key with some of a
provider's models, an account-held key, a provider's only key, and a key
told nothing; `TestKeyHeldToSomeModelsToldTheirQuotas` a key held to one
model, to one an account doesn't serve, to another provider's, to a
group held to an account, and to a model with its own account list;
`TestHeldKeyQuotasForUnlistedProviderInRoutingGroup` a provider reached
through groups alone, with an account left out and a group bound to
another key.

A refusal names the account or key it is about ("Keyed (bob-private) is
at 99% of a usage window"), so a held key is sent it without the names it
isn't told ([`told_names.go`](../../internal/gateway/told_names.go)):
`routingUntold`, which every reply passes, holds a status of 400 or more
up to `refusalMost` and writes "name not shown", "e-mail not shown" or
"key not shown" for them; `streamError` does the same for one said in a
stream under way, and `answerMCP` for one said in a tool's result, both a
200. Told are the accounts the key's own list names and, with Quotas on,
those its quotas name (`pinScopeOf`). An e-mail, a masked key and a phone
number go wherever they stand; any other name only where magpie writes an
account's (`nameStands`: a refusal that words one a new way adds its words
there), so a model or a word of the caller's that some key is named after
stays. A name for an account that may be signed in no more is given with
`hideName`. A new writer around a reply has `Unwrap` or `under`
(`TestReplyWritersSayWhatIsBeneath`). `TestRefusalsNameNoAccountToAHeldKey`
covers four refusals on three routes.

### The log on disk

`usage.jsonl` is never rewritten, but it no longer grows for as long as a
gateway runs (abcd___1 on Discord: a systemd `magpie serve` at 476 MB).
`KeepLogRotated` ([`log_rotate.go`](../../internal/usage/log_rotate.go)),
two minutes after the gateway starts and every 10 minutes, moves it into
`usage-archive/usage-NNNNNN.jsonl` once it is past 32 MiB (`logRotateAt`)
and makes an empty one in its place, under the lock every append holds. A
part unwritten for a minute (`logPackAfter`; a CLI that opened the log
before the move writes its last call into the part) is gzipped beside
itself: the copy is fsynced, read back, and only then renamed to
`.jsonl.gz` and the plain part removed. Its gzip head's comment holds the
part's place in the log, its SHA-256 and the running hash of the log at its
end, so a check of the log's first bytes skips the parts instead of
reading them. Each step is one rename: a stop between any two leaves a log
that reads whole (a plain part beside its copy is read once; a missing
`usage.jsonl` after a move is made again by the next reader).

Every reader of the log reads the parts in order and then `usage.jsonl`, as
the one file it was ([`log_file.go`](../../internal/usage/log_file.go),
`statLogStream`): the same bytes at the same offsets, so the log index and
log-v1.bin, the Extras' index, the reported calls' ids, a backup
(`LogBackup`) and the plugins' last calls go on across a move without
reading the log again. A part that can't be listed or read leaves the log
unknown (the last good read stands; with none, `LogVersion` says it wasn't
read whole), never shorter. A user's existing log is moved on the first
tick after the upgrade (one rename) and gzipped on the next (~5 s for
470 MB, in the background), ~10x smaller on disk.
`TestLogRotationBoundsUsageJsonl`, `TestLogRotationKeepsExtrasAndReported`,
`TestLogPartUnreadableIsUnknown`, `TestLogRotationStoppedHalfway`,
`TestLateWriteToAPartIsKept`.

The log's full blocks are kept in log-v1.bin
([`log_disk.go`](../../internal/usage/log_disk.go)) and mapped, not read
into the heap, on every system: a long history's 45 MB stayed there for
good on Windows, and the collector let the heap grow by as much again
(#8258). A start under new code parses the whole log instead; the save
after it, and each later one with 1 MB of full blocks in the heap
(`logHeapMost`), moves them to the pages of the file it wrote
(`logDiskMapped`). A
save renames over the mapped file; a Windows that refuses has the old one
set aside first
([`log_change_windows.go`](../../internal/usage/log_change_windows.go)).
On Windows the mapping keeps the file open: once a mapped file nothing had
open was renamed over, Windows 11 read its pages no longer in memory as
zeros, the calls of those blocks were gone from every page, and the next
save wrote the zeros down (#11709). A save also compares each mapped block
with its sum of when it was read (`logDiskSums`); a block that changed is
never written, and the log is read again. A block of zeros in a file saved
before that has the whole file read again from the log.
requests-v1.bin is still read into the heap on Windows: its mapping is in
`rowSource`'s files, and a change there has every user's call shards read
again, so it waits for the next change that moves `rowSourceKey` anyway
(#9673).
`TestLogDiskBlocksMapped`, `TestLogDiskSavedBlocksMapped`, `TestRenameOverMapped`, `TestRenameAsideOfMapped`,
`TestMappedPagesOutliveTheirFile`, `TestChangedPagesAreNotSaved`, `TestEmptiedBlockIsNotRead`.

### Bandwidth

Each gateway request's row keeps `UpBytes` (the bytes its tries put on the
wire, `sentUp`) and `DownBytes` (the bytes read from the vendors' replies,
counted per `Read` by `downCount`, so a stream is counted as it arrives and
nothing is buffered). The same two places add to the gateway's running
totals (`Server.Traffic`, atomic, in
[`upbytes.go`](../../internal/gateway/upbytes.go)), so the totals and the rows
count the same bytes once. Rows sum into `Totals` and into each chart
point's `Part` (`add` from rows, `plus` from the request page's cells).
The Requests chart's Traffic metric draws them per hour/day by model,
provider or agent. `GET /api/usage/traffic` answers the totals with the
requests in flight and `sampled_ms`, when the totals were read (Unix
milliseconds moved on the monotonic clock, `trafficEpoch`), or `{}` when
another magpie serves the gateway. The Requests card reads it a second
apart while it is shown and says "↑ x/s · ↓ y/s" over the last ~3s while
requests are in flight, dividing by the time between two `sampled_ms`,
not between the replies' arrivals: on a busy machine a reply can arrive a
third of a second late and read as 1.3 MB/s for 1 MB/s (#8785). A reply
without it (a magpie from before) is timed on the page's clock as
before, and a switch between the two starts the samples again. Not counted:
Claude bridge turns (no HTTP to the vendor), and a plugin's row counts the
local hop to the plugin host. An upload is counted when its try is sent, so
a large body shows as a burst. `TestTrafficCountsWhatRowsCount`,
`TestTrafficCountsAStreamAsItFlows`, `TestSeriesPartsKeepBytes`,
`TestUsageTrafficSaysWhatTheGatewayCounted` and `usage-traffic.test.cjs`
cover it.

What the bytes up were made of (theforeveriris on X: 8.6 GB up over 8169
requests). Every request resends the whole conversation, so ~1 MB a request
is a long context, not a leak. The prompt reader (`promptOf`, already run off
the request path by `inspectPrompt`) adds each piece's length as it reads it
into `Prompt.sent`: the system prompt (with skills and memory), the tools'
definitions, images, and everything read (`all`). A tool result shared by the
files it read counts once (`again`). A conversation of 32 KB or more is read
on from where the request before it left off: what its first messages came to
is kept by a hash of their bytes (`promptPast`,
[`prompt_past.go`](../../internal/gateway/prompt_past.go)): the sizes and the
names of the tools and files, not the text. 32 readings of at most 2 MB
(`pastMost`, `TestPromptPastIsBounded`) are kept, and none in a gateway at
rest. The last six messages, the system prompt and the tools are read every
time (`TestPromptReadOnIsTheWholePrompt`). The facts a request is routed by
(`bodyFacts`: its turn, folder, the user's last words, and whether it is a
compaction) are read on
the same way (`factsPast`,
[`facts_past.go`](../../internal/gateway/facts_past.go)), from a place where
the model had just spoken and the user or a tool speaks next. What can't be
told apart there is read whole
(`TestFactsReadOnAreTheWholeRequests`). A long conversation not known yet is
read the same way, about 256 KB at a time (`factsStep`), each piece in the
same buffer: read at once it took a second copy of the conversation
(`TestFactsReadInPieces`, `TestFactsFirstReadCopiesNoConversation`). Sealed
reasoning is looked at where it lies, not copied
(`TestFactsReadSealedReasoningWhereItLies`). `upParts`
scales those to the bytes that went on the wire into the row's `UpParts`. A
row gets none when its
bytes up aren't its body's: a Responses WebSocket delta, a body whose images
went as files, or a body not read. The request page keeps the parts in
255ths of `UpBytes` in the packed row (`upMix`, flag `rowUpParts`, still 152
bytes). `Totals` sum `UpCalls` (requests that sent any bytes), `UpMeasured`
(the bytes of those with parts) and the three parts, per period and per
agent, model or provider. The Requests card's ↑ opens `#ledUp`. It shows the
bytes a request, a bar of the conversation, tools, system prompt, images and
what wasn't measured, and the bytes of each agent and model. A request's
details say "Made of". `TestPromptKnowsWhatItsBytesWere` (fails if a shared
tool result is counted per file), `TestUpPartsScaleToTheWire`,
`TestLedgerKeepsUpParts`, `TestRowUpPartsKept`, `TestTotalsSumUpParts` and
`usage-upload.test.cjs` cover it. `BenchmarkPromptOfLargeBody` times the
reader on a 1.2 MB body.

### Calls read from the agents' own files

A call an agent made without magpie reaches Usage only when its own files
are read (`sessions.Calls`, from `callSources` in
[`calls.go`](../../internal/sessions/calls.go)). The readers are Claude
Code's, Claude Desktop's and Cowork's, Codex's (and both in WSL), and,
through the format-specific readers in
[`call_cache.go`](../../internal/sessions/call_cache.go), OpenCode's
(#680), ZCode's, DeepSeek Harness's (`dsh`), WorkBuddy's, WorkBuddy
AI's (the international build's own `~/.workbuddy-ai`, read as
WorkBuddy's with its own models.json, listed and deletable under its own
name, and read once as WorkBuddy's when it is a link to `~/.workbuddy`:
`TestWorkBuddyAI`, `TestWorkBuddyAIGatewayIsItsOwn`,
`TestWorkBuddyAISessionsListedUnderTheirName`), CodeBuddy
Code's (#1779; its sessions are on the Sessions page too, from the same
`projects/<cwd>/<id>.jsonl` files read as WorkBuddy's, resumed with
`codebuddy --resume <id>` and deletable, #2657: `TestCodeBuddy`,
`TestCodeBuddySessionsListedUnderTheirName`; `workbuddyLine` counts
`Prompts` via `wbPrompt`, `Replies` deduplicated by
`providerData.messageId` via `StateMore.ReplyMsg` across multi-line and
pure tool-call turns, `function_call` tool calls including subagents,
and `Skills` from the `Skill` tool and routed `Read` calls via
`routedSkill`, #10987: `TestWorkBuddyToolsAndSkills`), MiniMax Code's (#1605), Kimi Code's (#1607,
[`calls_kimi.go`](../../internal/sessions/calls_kimi.go)) and Pi's,
Raft's Pi agents' and omp's, here and in WSL (#1951,
[`calls_pi.go`](../../internal/sessions/calls_pi.go)), and Qoder's and
Qoder CN's (`~/.qoder`, `~/.qoder-cn`), read as Claude Code's are
(`ccCallAgent`; eating_dream on X). Qoder writes a reply on its own models
(`auto` among them) with every count 0 unless `QODER_EXPOSE_TOKEN_USAGE`
is set (qodercli 1.1.0 on, and the app's worker), and with the reply's
`credits`: such a call has no tokens and no price, and its `Credits` are
summed as a plan's credits are; a reply written with no usage at all is no
call (`TestQoderCalls`, `TestDirectQoderCallsByCredits`). Each skips the
calls the agent made through magpie's own entry, which the gateway logged
with the account that answered: Kimi Code's are the ones whose
`usage.record` model begins `magpie/`. Kimi Code's calls are its
`usage.record`s in every agent's `wire.jsonl` under
`$KIMI_CODE_HOME/sessions` (else `~/.kimi-code`), protocols 1.4 and 1.5;
a fork repeats its parent's records, so each is keyed by agent, time,
model and usage and counted once. The Kimi desktop app's Work (Daimon,
which runs the Kimi Code runtime; CNSA0422 on X,
[`kimi_work.go`](../../internal/sessions/kimi_work.go)) keeps the same
files under `<share>/daimon/runtime/kimi-code/home/sessions`, its share
being `kimi-desktop/daimon-share` in Electron's userData, the absolute
`shareDir` of `daimon-storage.json` there, or `~/.kimi`; they count as
Kimi Code's. A record's model there is Daimon's alias, read as its
`model` in the runtime's `config.toml`, and a call whose alias's provider
`base_url` is a loopback address (magpie's kimi-desktop plugin bridge) is
the gateway's. That file is the current setting only
(`TestKimiWorkCalls`). Pi's and omp's calls are the session
files' assistant messages, and the calls beside them that Sessions counts
too ("usage" and omp's "model_usage" entries, a compaction's, a branch
summary's and a tool result's usage, on the model and provider in use);
the provider `magpie` (or `dial`) is magpie's entry, a failed call has no
usage, and a fork's copy of its parent's entries (written before its
header) is the parent's. For Pi, Step Code and Raft's agents on Pi
(`.pi-sessions`), a provider the user added by hand whose `baseUrl` in
models.json is this machine's gateway, or a model whose own `baseUrl` is,
is the gateway's too, and its calls are left out (`piGatewayCall`,
`piModelsGateway`, `gatewayBase`; #7193): Pi's models.json for Pi and
Raft on Pi, Step Code's for Step Code, read once for a session's read.
The parse versions of pi, raft and stepcode were not raised for it,
since that re-keys usage's requests-v1.bin for every user: calls already
read keep what was read then, and calls written later are read by this
rule.
Raft's built-in runtime, a file in WSL, Cindy's Pi and omp read none.
Verification: `TestPiHandAddedGatewayProvider`. A Codex fork (/fork, a spawn_agent with the
parent's context) writes every line of its parent's rollout into its own
first, token_count events included, stamped at the fork's time; its
session_meta names the parent (`forked_from_id`), and a checkpoint the
parent's rollout holds (its total and last call alike) is the parent's,
on Usage and Sessions both (`codexRolloutOf`, `codexCheckpointsOf` in
[`codex_fork.go`](../../internal/sessions/codex_fork.go)). The parent's
rollout is looked up by thread id in names kept for each folder
([`codex_rollouts.go`](../../internal/sessions/codex_rollouts.go)), read
again only when the folder changed; the day folders other than the
thread's own are looked through at most every 10 s. The copies
are the head of the fork only: its first turn the parent never had (a
`turn_id` of its own) ends them, so a call of the fork's own is counted
even when its numbers are those of one the parent made after the fork.
A `rollout-<n>` turn id is not a turn of the fork's own: codex-rs names
a turn that has no id of its own that way (its canonicalizer for older
rollouts, its thread-history builder), and a copied head can hold one
the parent doesn't (`ownTurn`).
The parent is
looked for in the same Codex home, by the UUIDv7 day of its id, then
every day, then `archived_sessions`; one not found leaves the fork read
as before. A ZCode side chat, fork or restored checkpoint copies its
session's messages with new ids and the originals' times and tokens,
each naming its original in `metadata.forkOrigin.messageId`; a copy
whose original is still in the database is not counted (`zcDB.copied`
in [`zcode.go`](../../internal/sessions/zcode.go)), one whose original
is gone is. The message without a `forkOrigin` is the session's own and
is counted: copies are marked by row, since a row's id is in its own
column and not in its data (v0.1.2847 marked them by that empty id and
left out every call of a fork that held one copy). Both came from Sky
(skyhuang1994): a ZCode side chat put a
10-31 session's 0.42B tokens on 10-31 again, and a week of gpt-5.4 read
5.1B tokens; then a ZCode fork's 11,409 calls of its own (3.49B tokens)
went missing. Verification: `TestCodexForkCountsOnlyItsOwnCalls`,
`TestCodexForkWithoutItsParentCountsTheCopies`,
`TestCodexForkThatWentOnWorkingKeepsItsOwnCalls`,
`TestZCodeCopiesCountedOnce`,
`TestZCodeForkThatWentOnWorkingKeepsItsOwnCalls`. OpenCode's fork copies the same way with
no pointer to the original, and is still counted twice (#5072).
The other agents the Sessions page reads (Cline,
Qoder, Grok, Droid, Cursor, Hermes, Alma) have no reader yet (#1607). The
Context page reads the gateway's own traces, so it shows none of these
calls. Verification: `TestMiniMaxCodeCalls`,
`TestMiniMaxCodeCallsInSnapshots` (a call before a compaction is in
`snapshots/` only), `TestKimiCode*` (the
reporter's real wire files), `TestCodeBuddyCalls`, `TestWorkBuddyCalls*`,
`TestPiCalls*` (Pi 1.1.0's and omp 18.9.1's own files) and
`TestWSLSessionsListed`.

WorkBuddy, WorkBuddy AI and CodeBuddy Code append JSONL replies, so their
calls use `lineCallReaders`: only complete new lines are parsed, and an
unfinished last line waits for its newline. `buddyCallCarry` keeps the last
usage line's message id in memory and in the call shard. An appended update
of that reply replaces its call and patches the shard; a zero-token usage
line still ends the previous reply's run. A truncated or overwritten file,
or a changed models.json on the next append, rebuilds the calls from the
start. The carry's `ModelsStamp` is the digest of models.json's bytes
(`buddyGatewayIDs`), not its size and time, so a rewrite within one mtime tick at the same
size is seen too (#8273); a shard kept with the size-and-time stamp it held
before is read again once. The lines of one read go by one reading of models.json, taken
no earlier than the stamp: a change in between leaves the stamp behind, and
the next append reads the session again. A shard the whole-file reader saved
has no carry, so it is read again once (`buddyCallsKept`);
`callParseVersions` is not raised, so no other agent's calls and none of
usage's caches are rebuilt. See `TestBuddyCallsAppendAndResume`,
`TestBuddyCallsWaitForWholeLine`, `TestBuddyCallsRecheckGatewayOnAppend`,
`TestBuddyCallsModelsChangedMidRead` and
`TestBuddyCallsReadModelsOncePerRead`.

Antigravity CLI's (agy's) conversations are sessions too (RickyWei on
Discord): one per `brain/<conversation id>/` of `~/.gemini/antigravity-cli`,
read from the same `transcript_full.jsonl` its calls are (`agyFiles`,
[`agy.go`](../../internal/sessions/agy.go)). The steps give the times, the
first prompt (out of agy's `<USER_REQUEST>` wrapper), the tool calls and the
tokens, counted under the model `agy` since no step names one; a step agy
writes again replaces its tokens, read on or read whole. Its title and
folder are its row of `conversation_summaries.db` (`title`, and the first
local `workspace_uris` entry, `agyFolder` turning `file:///C:/…` into
`C:\…` on Windows). agy writes the title after the transcript, so the row
is the file's `rev` and a new title reads the conversation again. A row
written over in place can leave the database's time and size unchanged.
If either the database or its `-wal` was under two seconds old at the
last read, the next listing reads the rows again even with the same time
and size ([`sqliteStamp`](../../internal/sessions/sqlite_stamp.go),
`TestAgyRowWrittenWithinATick`, #8088). A failed read keeps the rows
from the last good read. A row whose conversation has its
`conversations/<id>.db` and no transcript (#1718; that database is protobuf,
not read) is listed from the row alone: title, folder, `last_modified_time`,
no tokens and no conversation to open (`readable`). Resume is `agy --conversation <id>`, which
picks it up from any folder; when agy is set to use magpie it is the
agent's launch command (the gateway's variables and `--model`) with
`--conversation` after it (`sessions.AgyStart`, set by package agent).
A subagent's `parent_conversation_id` puts it under the conversation
that started the chain (`agyFold`). If its parent is missing it keeps its
own entry. The year in review counts the subagent's tools once and drops
the separate session when the parent link arrives
(`TestActivityThroughAgyBranch`). On Windows, agy's
conversations in a WSL distro's `~/.gemini/antigravity-cli` are read with
the distro's other sessions (`wslScan`, `TestWSLAntigravityApp`).
OpenCode's in a WSL distro (uk.jent on Discord) are read from
`~/.local/share/opencode` there, `opencode.db` or an older OpenCode's
`storage/` files, by
[`opencode_wsl.go`](../../internal/sessions/opencode_wsl.go): listed and
transcribed, resumed through `wsl.exe`, their calls on Usage. SQLite
can't take a WAL database's locks over `\\wsl.localhost`, so the database
is opened by `OpenUntouched`, in place while its `-wal` is empty, else from
a copy of the two. One opened serves every read until none came for two
minutes (`wslOCIdle`), and a changed database is copied again after a
minute for each 50 MB of it at the soonest (`wslOCEvery`), so what is new
in a large one shows that much later. The distro's listing keeps each
session's parent, subagent kind and call size, so a stopped distro's stay
as they were and nothing opens the database for a listing. One that can't
be opened keeps the sessions it had. A `$XDG_DATA_HOME` or `$OPENCODE_DB`
set in the distro isn't seen from Windows. Such a session can't be deleted
from the Sessions page (`rowDeletable`): OpenCode's are deleted by its own
command, and the one on Windows has Windows' sessions. Verification:
`TestWSLOpenCode`, `TestWSLOpenCodeSubagentKind`,
`TestWSLOpenCodeStopped`, `TestWSLOpenCodeCopies`,
`TestWSLOpenCodeCopyCloses`, `TestWSLOpenCodeUnreadable`,
`TestWSLOpenCodeFound`.
Cindy runs agy ACP as a plugin with an isolated data folder for each
Antigravity account. `cindyAgyDirs` lists
`<Cindy data>/owners/*/plugin-engine-accounts/_root__cindy-antigravity-acp/agy/*/.gemini/antigravity-cli`,
for both the `Cindy` and `CindyGlobal` builds, under the exact plugin id.
Their conversations are sessions and call sources as agy's own are, and
`Dirs`, `Found` and Memory's listed-conversation reader take them from the
same `agySessionDirs`/`agyDataDirs` path (sevenqcx, #8547,
`TestCindyIsolatedAgySessions`). Each account's conversation ids have a
stable `cindy-<path hash>-` prefix, and agy parent links are folded inside
one data folder alone, so equal ids or a parent id from another account
stay separate (`TestCindyIsolatedAgyAccountsKeepParentsAndIDsApart`).
Calls carry the prefixed session and their transcript path, and Memory
reads each from that transcript. They are read only and offer no resume,
since plain `agy --conversation` would open agy's own account rather than
the isolated one Cindy selected. A sibling Cindy plugin's agy-shaped folder
is not read.
Orca (read at f580700b) runs `agy acp --gemini-dir <home> --app-data-dir
<slot>` for each of its Antigravity chats, so each chat has an agy data
folder of its own under Orca's userData folder: `agy-sessions/<slot>`, the
slot the first 32 hex digits of the sha256 of Orca's chat id
(`antigravitySessionSlotDir`, `nativeChatScratchFolderName`), or on
Windows, when the userData folder is on another drive than the home,
`<home>/sessions/<slot>` (`resolveAntigravitySessionSlot`); the home is
`~/.gemini` for a Google chat. Orca moves a conversation into the slot of
the chat that resumes it, and finalizes copies and forks into the
canonical folder: `~/.gemini/antigravity-cli` (agy's own) for a Google
chat, `antigravity-agy-chat/antigravity-acp` under userData for any other
sign-in, and `antigravity-chat/antigravity-acp` for the server Orca ran
before. `orcaAgyDirs` ([`orca_homes.go`](../../internal/sessions/orca_homes.go))
lists those of them with a `brain` or `conversations` folder, and
`agySources` reads them as Cindy's are (sessions, call sources, `Found`,
Memory's conversation reader), read only and with no resume, but as
Antigravity CLI's own (no `App`) and by agy's own conversation ids, which
Orca's records name: Orca's name for one comes from its store as for
Claude Code and Codex. `Dirs` names `agy-sessions` once, not each chat's
slot. agy's chunked transcripts (`logs/chunks/transcript_full/*.jsonl`,
which Orca's own reader also reads) are not read here or anywhere else in
magpie: such a conversation is listed from its summaries row alone.
Verification: `TestOrcaAgySessions`, `TestOrcaAgyDirsOnEachSystem`.
agy's sessions, calls and discovery also include the folder agy's ACP
server keeps an editor's conversations in when it asks for
`--app-data-dir antigravity-acp` (Android Studio's Google Antigravity;
`agy acp`'s own default is the CLI's folder), `~/.gemini/antigravity-acp`
(`agyAcpDir`, [`calls_agy.go`](../../internal/sessions/calls_agy.go);
#8355, `TestAgyCallsInDefaultFolders`, using agy 1.5.10's ACP output).
They are also read from the profile T3 Code gives each of its
Antigravity instances (`t3AgyDirs`): T3 Code runs `agy acp --gemini-dir
<profile> --app-data-dir antigravity-acp` on the instance's own Google
sign-in, the profile under `<T3 Code's folder>/userdata/providers/antigravity/`
(or `dev/…` for its dev server; the folder is `$T3CODE_HOME` or `~/.t3`,
`appdir.T3Code`), and those requests go to Google, not through the gateway
(zzzkl on X; `TestAgyCallsInT3Code`, on what agy 1.5.10 wrote run that way).
Both are `agySources`, listed read only with agy's own ids and no resume
(`agy --conversation` would look in agy's own folder), so Memory reads
them as it reads every listed conversation (SSNQT on X: T3 Code's
Antigravity chats never reached Memory; `TestT3CodeAgySessions`,
memdistill's `TestT3CodeAgyChatsRead`). Each conversation and its calls
come from one folder, once. `Dirs` names T3 Code's folder of its
instances once (`t3AgyShown`), not each profile. T3 Code's other
providers keep their own folders (Claude Code's, Codex's through a shadow
home linked to `~/.codex`, Pi's `~/.pi/agent`), read already; T3 Code's
own copy of a thread (`statev2.sqlite`) is not listed, only asked for the
session a thread's id is of (`FindT3Thread`). T3 Code run in a WSL
distro keeps its profiles under the distro's `~/.t3`, listed read only
with the distro's listing (`wslT3Agy`; each entry's `dir` is what `Dirs`
names; tovelo on Discord, `TestWSLAgyCallsInT3Code`). An entry a listing
kept on disk before marks `callsOnly` is read for its calls alone until
the distro is listed again. A `$T3CODE_HOME` set in the distro can't be
read from Windows, and a distro's `~/.gemini/antigravity-acp` isn't read.
Verification: `TestAgySessions`, `TestAgyTitleLater`, `TestAgyGrows`,
`TestAgyTranscript`, `TestAgyFolder`, `TestAgyRowOnly`, on conversations agy 1.3.5 and 1.4.7
wrote in a sandbox.

A request's details in Usage › Requests read what was said in an agy call
from its step (`agyContent` in
[`content_agy.go`](../../internal/sessions/content_agy.go), wodtroz on X):
the input is what came after the call step before it (the user's words, the
tools' results), the output the step's own thinking, words and tool calls,
a step agy wrote again read as written last. agy sends no session header,
so a gateway row names no conversation; `/api/usage/requests/content` takes
its counts (`in`, `out`, `cache_read`, `cache_write`) and `FindAgyStep`
finds the one step whose counts are the row's and that began in the window
usage's matcher pairs them in (`AgyStepLongest`, held to `agyStepLongest`
by `TestAgyStepWindowIsTheMatchers`); two such steps, or none, say no
session was named. The conversation found is shown as the row's Session ID.
`ContentAgents` lists the agents whose files say what was said in a call
(Claude Code, Claude Desktop, Codex, Qoder, Qoder CN, agy); another agent's
row names them, from that list, and points to the Sessions page when its
whole conversations are read there (`HasTranscript`). Nothing here is part
of the call cache or of rowSource, so the request cache keeps its key.
Verification: `TestContentOfAgy`, `TestFindAgyStep`, `TestContentOfQoder`,
`TestUsageRequestContentAgy`, `usage-ledger-content.test.cjs`.

The Antigravity desktop app's stable and Insiders stores are read by
[`antigravity_app.go`](../../internal/sessions/antigravity_app.go):
`~/.gemini/antigravity/conversations/*.db` and
`~/.gemini/antigravity-insiders/conversations/*.db`. Both use the existing
`antigravity` session-reading choice and agent on Sessions and Usage;
`Found` detects an Insiders-only install, and `Dirs` lists each existing
store. Each conversation takes its title and workspace from the
`conversation_summaries.db` beside its own store, including later title
updates. Model calls reuse the app's read-only SQLite/protobuf reader,
including response folding and gateway matching. A call counts once by
the vendor's response id its step names (`antigravityCallID`), in
whichever conversation's database it is: a subagent's call is written in
its database and its parent's, and was counted once for each
(Taytay_19891213 on X). A step with no response id counts by its
conversation and step. The Sessions page, its stats and one session's
read count the shared call in the same conversation as Usage does, the
earliest database by modification time, then path: each parse keeps its
response ids and their usage (`StateMore.AntigravityCalls`), and
`antigravityUsage` gives a later database's listing a copy with the
shared calls taken out, leaving the cached parse whole (#7980).
Insiders session ids
have an `insiders-` prefix in magpie, leaving stable ids unchanged and
keeping equal UUIDs in the two stores from sharing a session or call id.
The files themselves are not renamed. Sessions stay read-only with no
terminal resume command. The database's step text is encrypted and not
read; what was said is read from the plain-text transcript the app writes
beside it, `brain/<id>/.system_generated/logs/transcript_full.jsonl` in the
same store (`antigravityTranscript`), in agy's format and through agy's
reader (`agyTranscript`): the user's turns, the replies, each tool call and
its result, on the session viewer, search and the Markdown export
(@yansheng1003 on X: only the title and preview showed). Its size and time
are counted into the session file's with the `-wal`'s, so a step it adds
reads the session again. A conversation with no transcript is
`ErrNoTranscript`, as before.
Verification: `TestAntigravityInsidersSessions` covers Insiders alone,
both stores with the same UUID, per-model tokens, call ids, summary refresh
and turning the existing reading choice off, using #2190's real step bytes.
`TestAntigravityAppSubagentCallOnce` puts one of those steps in a second
conversation's database beside a call alike in all but its response id,
and checks that Sessions, its daily usage, `List` and `Get` hold the same
tokens per conversation as `Calls`.
`TestAntigravityAppTranscript` reads a conversation the app's 2.30 language
server had with a read_file call (testdata/antigravity-2.30-tools) from
stable, Insiders and a WSL distro's store; `TestAntigravityAppNoTranscript`.

A read of every call decodes each file's cached shard, and over a long
history that is tens of thousands of files (#2278: 68k shards, 415 MB).
Asks for the same calls while one read is under way wait for it and get
copies of its answer (`sharedCalls`), and reads run one at a time.
`AgentCalls` reads one agent's files only. The Sessions overview's Codex
model and effort (`usage.CodexModelEffort`) is built from Codex's calls
and the gateway's records alone, since only those name a Codex actor.
It is built once at a time per period, and an ask while it builds gets
the last answer for the same home. A period's first build reads every
call: after an update that re-keys the call cache (a change to
`rowSource`'s files) that was minutes of a first Sessions open on a long
history, since the list, the one session and the overview waited for it
(Norethcy on X). They don't any more (`codexEffortNow` in
`internal/gui/sessions_codex.go`): with no answer kept for the period
(`usage.CodexModelEffortHas`), an ask past the warm-up begins one build in
the background, waits for it up to 2 s and answers without `model_effort`
after that. The list's tag names whether it had the effort, so the next ask
(the timer or a return) is given the list with it, not "the same".
Verification: `TestSessionsAnswerBeforeCodexEffort`. No page of magpie's
draws the effort, so each asks with `effort=0` and nothing is built for it,
neither by the page nor by the warm-up: it reads every call in the request
index, and was ~19 of the ~99 MB in use while the Sessions page was open.
Verification: `TestCodexEffortNotBuiltUnasked`,
`TestPagesAskForNoCodexEffort`. The answer is kept when usage.jsonl is
missing or grows during the build, and up to 8 periods are kept. The page
asks for an overview it is already waiting for only once (`sessOverview`
in `plugins/usage/page.js`). Before this, each ask during the gateway's
writes rebuilt the whole ledger, and the app grew to 85 GB. Verification:
`TestConcurrentCallsShareOneRead`, `TestAgentCallsReadsOneAgent`,
`TestCodexModelEffort*` in `codex_effort_shared_test.go` (the codex-only
answer equals the whole ledger's), and `sessions-overview-once.test.cjs`.

The Overview asks `/api/usage` for `sessions=0` on open and refresh
(#11900). For gateway calls alone and with `via=all`, that reply has
`sessions: null` but keeps `sessionCount` and the other figures. The
cached summary and ordinary replies keep their rows. See
`TestUsageRouteViaAllIncludesDirectSessionCalls` and
`usage-refresh-flight.test.cjs`.

The Requests page asks `/api/usage/requests` for `chart=0` when only the
page of rows changes (`light` in `loadLedger`, #11900): `series` and `by`,
the same on every page and most of the reply, come back `null`, and it
keeps those it shows. Any other read, the timer's too, has them again. See
`TestRequestsPageWithoutItsChart` and `usage-ledger-page-light.test.cjs`.

The same holds for every long read the Usage page makes (`readOnce`):
the sessions, their stats and the Overview's `/api/usage`. A Sessions
first read under way is joined, not started again (`loadSessions`), so
there is one watch of `/api/sessions/progress`. The page's open and the
window's first refresh each began one, five long calls and two watches
beside the page's others, and a browser sends six calls at a time to one
address: the watch's next look could wait behind them (13.6 s in a
sandbox), and its show stood on its last figures, as yyhhyyyyyy's on X
did at "8 / 8 files, 99 %". A first read that failed is read
again by the timer or the reload, which before read only a page already
drawn. Verification: `sessions-first-read-once.test.cjs`.

A range picked while another is read takes at once (Norethcy on X: on a
first open the range above Sessions, and the Overview's period, stayed
greyed until All's reads were over, minutes after an update). The
pickers are never disabled; each read of a range is given its kind's
`AbortSignal` (`rangeSignal` in `plugins/usage/page.js`, one each for
Sessions and the Overview), and a range picked stops the one before's
reads, the stats and overview of Sessions and the Overview's
`/api/usage`, so the browser's six calls to magpie aren't held by figures
no one will see, and `readOnce` forgets a stopped read, so the next ask
for it asks again. The session list itself isn't stopped: it is the same
for every range. A stopped read says nothing. On the server the reader's
going ends its `coldTurn` wait, and one gone by the time its turn comes
reads nothing (`TestColdTurnGoneReaderReadsNothing`); before, with the
turn and the going ready at once, half of them were read for no one.
Verification: `sessions-range-mid-load.test.cjs`.

The calls a Sessions read rides along for an idle Claude Code session
(not changed within the hour) it reads from the start go to a pack
(`calls-v15/*.pack`), not to a shard of the session's own: one file for
every such session the pass read, written when the pass ends (and every
32 MB, and in `Saved`), with each session's frames as its shard would
hold them and an index with a CRC at its end. A session being written
keeps its shard and `.rev`, which the lines it gains are appended to.
A session's own shard, which any later read of it writes whole (a pack is never appended to), is read before the pack. A
pack that can't be read whole is as if it were not there, and its
sessions are read again; the hourly sweep removes a pack none of whose
sessions is listed. Before this, a cold read of 12,000 sessions made
~21,000 files, and on Windows Defender scanned each as it closed: a
cold page took 20.7 to 31.7 s on xiaomi-gpu, against 5.7 to 5.9 s with
the pack, and 2.0 to 2.2 s on a restart (shangyuan0818 on X). See
[`internal/sessions/call_pack.go`](../../internal/sessions/call_pack.go),
`TestColdSessionsReadWritesOnePack`, `TestPackedCallsServeRequests` and
`TestPackedSessionGrows`.

A session deleted from the Sessions page keeps what its calls spent
(naibo303 on Discord: agy's numbers went with its sessions). Before
`sessions.Delete` moves a file, it reads the calls of every call source
that is one of the session's paths or in one (`keepCallsIn` in
[`manage.go`](../../internal/sessions/manage.go)) and keeps their numbers
in `kept-calls/<agent>/<YYYY-MM>.json` in the config folder, each tagged
with the trash entry; a delete that can't keep them moves nothing, and a
move that fails takes them out again. The trash note lists the month files
written (`kept_calls`), and Restore takes that entry's calls out of them
once the files are back, so nothing counts twice. Delete forever and
Empty trash keep them. Every reader of the agents' calls reads them:
`sharedCalls` adds them to the live calls (`withKept`; so the Usage
overview, per-agent numbers, the CSV, sync's own days and Codex's
model/effort), and `CallSources` lists each month file as one more source,
read by `ReadCallSource`, for the Requests page and the heatmap. A kept
call that a live one is too (the same Claude message id, or the same
response id, or session, time, model and tokens: `keptKey`) is left out.
Only numbers and ids are kept (`numbersOnly`: no error text, folder or
file path), the files are 0600 and local (neither sync nor a backup
carries `kept-calls/`), and they are written through `lastgood.Keep` and a
renamed temp file under a lock across magpies. A month file that doesn't
parse reads as its `.bak`, or counts nothing when that doesn't parse
either, and the next write copies it aside (`.bad-<time>`) before
replacing it. A kept call is ~300 bytes, so a month of 1,000 deleted
calls a day is ~9 MB, and a read of the last 30 days opens at most two
files an agent; nothing is pruned by age, as Usage's All shows every day.
A kept call has no file, so the Requests page shows it with no subagent
and no conversation, and the Sessions page's totals, which count the
sessions listed, don't count it. See
[`internal/sessions/kept_calls.go`](../../internal/sessions/kept_calls.go),
`TestDeleteKeepsWhatCallsSpent`, `TestRestoreDropsKeptCalls`,
`TestKeptCallsHoldNoText`, `TestKeptCallsFileUnreadable`,
`TestKeptCallsLastGood` and `TestKeptCallsAreASource`.

A session file that goes on its own (Claude Code's cleanup of old
sessions, a session removed in the agent or by hand) keeps what its calls
spent the same way, untagged. The sweep in `pruneCalls`, before it removes
a shard no listed file owns, and for each packed session not listed (once,
`goneSeen` and `goneIsKept`), keeps the calls the cache holds (`keepGone` in
[`kept_gone.go`](../../internal/sessions/kept_gone.go)); nothing is read
again from the agent's files, so only what magpie read before is kept. A
file counts as gone only when it surely is (`surelyGone`): its agent is
read, `Lstat` says it doesn't exist (any other error is unknown), its
folder or the one above can be read, and it isn't in a WSL distro
(`inWSL`), whose files are out of reach while it is stopped. A row of a
file of many (OpenCode, Cursor's editor, ...) counts only with its file,
so a session removed inside a database that is still there keeps nothing.
A shard whose calls can't be written is left for the next sweep. A file
moved, archived or put back is listed again under its new name, and the
calls it has are taken out of the kept ones as soon as they are read:
`dropRelisted` in `callSourcesOf` and `ListCallSources`, before the Requests page reads its
sources, and `withKept` (`keptDrop`) for the other readers, so nothing
counts twice. A shard written before its agent's `callParseVersions` was
raised is kept as that parser read it (`loadGoneCalls`): a file gone
between a sweep and an update can't be read again, and the shard is its
only record (maoye_eth on X, `TestGoneFileKeepsItsCallsAcrossAParseRaise`).
A call-cache version raise that drops every shard keeps nothing of files
already gone. See `TestGoneFileKeepsItsCalls`,
`TestMovedFileCountsOnce`, `TestGoneInWSLKeepsNothing` and
`TestGoneUnknownKeepsNothing`.

A pack goes on holding a session gone until the last of its sessions is
gone, so what was matched is kept across starts, in `kept-marks.json`
beside the packs ([`kept_marks.go`](../../internal/sessions/kept_marks.go)):
the packed sessions whose calls are kept, and the listed files matched
against the kept calls. Without it each start kept the calls again, read
every live file of the session to drop them again, and left month files
written anew, for which the Requests page counted its whole history
again. The marks are of the month files as magpie left them (`keptStamp`):
when something else changed them (a backup restored, the folder removed),
all of it is done again, and what a pack still holds comes back. A session
listed again loses its mark. `dropRelisted` runs once for the listings
that ask at the same time, reads one file at a time and holds only the
calls that are kept. See `TestGoneMatchedOnceAcrossStarts`,
`TestGoneKeptAgainOnceLost`, `TestGoneAgainKeptAgain`,
`TestRelistedReadOnceAtOnce` and `TestRelistedHoldsOnlyKeptCalls`.

### Calls an app reports itself

`POST /v1/magpie/usage/requests`
([`internal/gateway/usage_ingest.go`](../../internal/gateway/usage_ingest.go),
#1874) takes calls that never went through magpie, from an app that sends
them straight to its vendor, so the Usage page covers them too. The body is
one record or an array of up to 5000 (32 MiB at most), in `usage.jsonl`'s
shape: `t`, `agent`, `provider`, `model` and `rid` are required; `in`,
`out`, `cache_read`, `cache_write`, `cache_write_1h`, `reasoning`, `ms`,
`ttft_ms`, `first_text_ms`, `flow_ms`, `status`, `cost`, `effort`,
`session`, `err`, `req` and `served` are optional.
Any other field, a quoted number, a negative or out-of-range count, a time
more than an hour ahead or before 2000-01-01T00:00:00Z refuses the whole
post with a 400 that names the record (`error.index`) and the field
(`error.param`), and nothing is written. A past `t` is taken as given,
however old, so a client's history can be backfilled.

- **Who may post:** the GET routes' rule, through the same `lanGuard`:
  this machine, or another with an enabled gateway key while shared. On
  top of that a browser page (`fromBrowser`) needs a key wherever it is,
  since `corsGuard` lets a localhost page through keyless (`Origin: null`
  needs a key there too, #2242), and a held key is refused. `TestUsageIngestAccess`.
- **Writing:** `usage.IngestReported`
  ([`internal/usage/reported.go`](../../internal/usage/reported.go))
  appends under the same mutex and to the same file as `usage.Append`,
  each row with `source: "reported"` and no caller key. A `rid` the log
  already has as reported, or one repeated in the post, is skipped. The
  set of reported rids is read from the log itself, so it survives a
  restart: the first post after one scans the log once, keeping only
  lines that carry the reported mark, and each later post reads only what
  was appended since. The reply counts `accepted` and `skipped` and gives
  each record's `index`, `rid` and `status`, so a re-run of a batch is
  safe.
- **Asked and answered:** `req` and `served` (#3534) are `Record.Requested`
  and `Record.Served`, the Requests page's requested and served model:
  what the client asked for (an alias, a group) and what its vendor's
  reply said answered. Each is checked as `model` is (a string, at most
  256 characters, no control characters) and kept only as sent; a record
  without `served` says nothing of what answered, so it is never filled
  from `model`. `TestUsageIngestRequestedAndServed`.
- **Pricing:** a record with `cost` keeps it (`Record.OwnCost`, the
  `rowOwnCost` flag on a packed row), as a gateway media call's own cost
  is (providers-accounts.md, "A media model's price"). Without one it is
  priced at magpie's own prices, like a gateway row.
- **Speed:** `first_text_ms` and `flow_ms` (#2637) mean what they do in
  `usage.jsonl` (`Record.FirstText`, `Record.Flow`), so a reported row's
  speed is `usage.DecodeOf`'s, as a gateway row's is, on the server
  (`Row.Decode`, the totals' `DecodeN`) and in `page.js`'s `ledDecode`. A
  row that reasoned tells none without `first_text_ms`; `ThinkPace` and,
  with `flow_ms`, `HeldShare` tell a reply let go in a burst, as does
  `HeldWindowMs`: a window under a second after a wait over four times
  longer. `first_text_ms`
  may not be before `ttft_ms` (the first text is content too) or after `ms`;
  `flow_ms` is the middle 80% of the content's time scaled by 10/8, as
  `firstToken.flowMs` measures it, so it is bounded by `ms` × 10/8, not
  `ms`. `TestUsageIngestTellsSpeed` (the reporter's record), `TestUsageIngestTimesChecked`.
- **Showing:** reported rows count in every total. They also have a source
  of their own (`SourceReported`): `RequestPage.Reported`, `?via=reported`,
  and a fourth cell and a "Reported" badge on the Requests tab.
- **Nothing live:** a reported row only shows on the Usage page.
  `Record.IsReported` keeps it out of a gateway key's budget and spend
  limit (`budget.counts`), a subscription window's holds (and the log's
  start that decides whether a window can be reckoned, `firstOwn`), the
  Sessions page's gateway sessions, what a session was routed to (`Vias`),
  and Codex's sealed answers and remembered model. Nothing else is done
  for it: no OTel span, no rate limit, no rest, no alert.

`TestUsageIngest*` and `TestIngestReported*` cover these, including
concurrent posts beside the gateway's own writes, and a backfill of a full
5000-record batch landing on the right 7d/30d/all days.

### Calls CC Switch recorded

A user who comes from CC Switch keeps its usage history on the Usage page
(huige545 on X). [`ccswitch.go`](../../internal/usage/ccswitch.go) reads
CC Switch's database, `~/.cc-switch/cc-switch.db` on every system
(`provider.CCSwitchDB`), read-only (`sqlitedb.OpenReadOnly`), two minutes
after the gateway starts and every 30 minutes (`KeepCCSwitchRead`). With
no database nothing is read or written. It reads two tables, by the
columns each has (an older CC Switch's have fewer):

- `proxy_request_logs`: a call, per `request_id`, from CC Switch 3.9 on.
  A call is read once it is an hour old, from where the last reading
  ended less 6 hours (`cc-switch-usage.json` beside `usage.jsonl`), and
  written as a reported call with rid `cc-switch:<request_id>`. Only
  answered calls with tokens are read. Input is made fresh as CC Switch's
  `fresh_input_sql` makes it (Codex, Gemini, Grok Build and Antigravity
  count the cache in it).
- `usage_daily_rollups`: from 3.12, a day's calls per app, provider and
  model, summed once they are 30 days old. A day is written as its
  `success_count` calls at its local noon, its tokens and cost split
  across them; rid `cc-switch-day:<computer>:<key hash>:<n>`. A day that
  grows later writes only what it grew by. A call of a day already summed
  is left to the day.

A call is counted once:

- a rid in the log already is never written again, after a restart or
  with `cc-switch-usage.json` lost;
- CC Switch's session-file row of a call its proxy logged too is left
  out, as its own `effective_usage_log_filter` leaves it out (Claude
  Desktop's proxy rows with Claude Code's, ±600s);
- a call magpie counts already is left out: a gateway call of this
  computer's log, a call from an agent's session file magpie reads, or a
  call of another computer's shared days, within ±10 minutes with the
  same prompt (cache included) and output, then the same prompt alone,
  each of magpie's taken once (`ccsUncounted`). Models aren't compared: CC
  Switch may record the model it mapped to;
- a summed day is written only while magpie counts no call of that
  agent on that local day, CC Switch's one-by-one calls included.
- a session file magpie reads only later (Sessions turned on after the
  import) would list the call a second time, since a gateway record and a
  session call pair by request id only and CC Switch's ids are its own.
  Each reading, and every 5 minutes between (`HoldCCSwitchTwins`), looks
  through the session calls from the first CC Switch call on and holds
  back each one that matches a CC Switch call (the same match as above)
  or falls on a summed day of its agent. The held calls are kept in
  `cc-switch-usage.json` (`held`) and hidden where cleared calls are
  (`clearSet.hides`: the requests, ledger, heatmap and merged Overview),
  and left out of the days shared with other computers (`OwnDays`).
  Turning the Sessions off again lets them go. Which copy stays depends
  on the order: at import the session call's, read later CC Switch's.

The calls are the agent the app is (`claude` Claude Code, `grokbuild`
`grok`, `mcode` `minimax-code`, else the app's id), provider
`cc-switch-usage` (named "CC Switch", `provider.KnownFace`), account the CC
Switch provider's name (never its settings, which hold its keys), at CC
Switch's cost when it had one, else magpie's prices. CC Switch's own sync
leaves its usage tables out, so each computer writes its own, and the
other computers count them through usage sync. Not read: a database CC
Switch was told to keep elsewhere (its `app_config_dir_override`), and
failed calls. `TestCCSwitch*`.

### Calls to magpie's own MCP tools

An agent's call to a tool of one of magpie's own MCP servers is a row of
`usage.jsonl` too (ferock on Discord): the image server's
`generate_image`, `generate_video` and `generation_result`, vision, web
search, plugin tools and the router's. The row has `source: "mcp"`,
`kind: "mcp"`, operation `execute_tool`, the tool's name as `req`, the
server's name as `host` (`magpie-image`, `magpie-vision`,
`magpie-web-search`, `magpie-tools`, or the Library server a router tool is
of), the agent, the provider and model of the last gateway request the
call made, its duration, its endpoint (the server's path, `stdio` for the
Magpie Image server an agent runs) and, when it failed, the JSON-RPC
error or the `isError` result's first text, clipped by `keepMsg`. Its
arguments are never kept, not even masked.

- **Written by:** `serveMCP` for every `tools/call` (`callMCPTool` in
  [`mcp_calls.go`](../../internal/gateway/mcp_calls.go)). The call's
  context carries an `mcpUse`, which `appendUsage` fills with each model
  row's provider and model; the image server's jobs keep it, so a
  `generation_result` names the model of the job it waited on. A drawing
  still running when its call answers leaves that call's row without a
  model. The stdio Magpie Image server calls the gateway's `/v1/images`
  and `/v1/videos` itself, so it reports each call it answered to the
  gateway's image MCP server with the JSON-RPC method `magpie/toolCalled`
  (`gateway.MCPCalledMethod`, params `MCPCalled`: tool, ms, model,
  error); a tool not Magpie Image's is -32602. Behind the [MCP router](mcp-router.md) it sends none: the router's `tools/call` is the row. An older gateway that
  doesn't know the method just leaves the call unlisted.
- **Counted nowhere:** `Record.IsProbe` is true for these rows, so they
  ride the probe lane above: listed (`probeBlocks`, kept as they are),
  never in a total, chart, budget (`budget.counts`) or `Load`. The model
  requests a call made are rows of their own and count as any. The
  index's provider hosts skip them (`sawHost`), as their host is a
  server's name.
- **On the page:** the Requests row has an `MCP` badge (`.src.mcp`,
  muted, no stripe) whose tooltip names the agent, tool and server and
  says the arguments are not kept; the Where cell is the provider and the
  server, the Requested cell the tool, and the status Succeeded or
  Failed. The Purpose filter names `kind:mcp` "MCP tool"
  (`purposeKinds`, `purposes.js`).
- **Counted by tool:** while the Purpose filter is `kind:mcp`
  (`Filter.picksMCP`), a requests page also holds `Tools` (`tools` in
  `/api/usage/requests`, `mcp_tools.go`; tomtanir and lyl50478600 on X):
  each server and tool's calls among the rows the filter keeps, how many
  failed, the last, and `per_day`, the calls over the days from the tool's
  first call in the period to its end (now for one not ended), one at
  least, or over the one day of a day's page. It is read from the probe
  chunk only (`mcpTools`; the ledger path tallies its own rows), and for
  no other purpose, so the cells, their cache and `settledCountVersion`
  don't change. The page shows it as the Tool calls card under the chart
  (`drawLedTools`, `#ledTools`), the most called first, and its
  "MCP calls ›" opens the Library's view below on the page's period.
  `TestMCPToolCallsCounted` and `usage-mcp-tools.test.cjs` cover it.
- **Over a period** (`GET /api/usage/mcp?period=24h|7d|30d`,
  `usage.MCPActivityOf` in [`mcp_activity.go`](../../internal/usage/mcp_activity.go);
  the owner, 11-27 and 11-29): every call in the probe lane over the
  last 24 hours by the hour, or the last 7 or 30 days by the local day,
  read from the probe chunks alone. Totals, failed, p50 and p95 of
  `Millis`, a count a bucket with its failed part, and the period before's
  calls for the comparison; then each server (`Host`) with its tools
  (`Requested`, the router's `server__` taken off, `mcpToolName`), each
  agent's calls, and the failures, one a server, tool and message, the
  one failed last first, counting every call and keeping its last
  `mcpFailedCallsKept` (8), at most `mcpFailuresKept` (20). The Library's
  MCP page shows each server's week on its row and the router's week
  under the router; either opens the MCP calls view (`openMCPCalls` in
  plugins/library/client.js), which Usage reaches through the library's
  `mcpCalls` action. A server each agent runs itself makes no call
  magpie sees, so the page shows it no count and the view names it.
  `TestMCPActivity`, `TestMCPFailuresByMessage` and
  `library-mcp-calls.test.cjs` cover it.

### Claude Code's helper requests and the largest cache write

Claude Code's AgentSummary ("Describe your most recent action in 3-5
words.") and its auto mode classifier name themselves nowhere in the
request, so `inferredKind` (observe.go) tells them by their content, for
a Claude Code request on the Messages API only, and the ledger row's
Kind is `agent_summary_inferred` or `auto_mode_check_inferred`
(`usage.InferredSuffix`). The name says "(inferred)"; both spellings share
the plain kind's purpose, which a client marker would use. Anything else
stays unmarked. Claude Code's request is told by its `claude-cli/`
User-Agent, or, from another magpie, by the agent's User-Agent that magpie
names (`ClientUAHeader`, `claudeCodeAsks`); until 11-26 a Remote magpie
recorded the relayed helpers unmarked (recih, #7852). The header counts
only on a magpie's request, so a direct one that sets it is not taken for
Claude Code's.

An agent's request to name its conversation is told the same way, by the
prompt it opens with (`titling`, titling.go): DeepSeek Harness's, OpenCode's,
Qwen Code's and omp's say nowhere else what they are for. The row's Kind is
`title`, under the Title purpose with Codex's own, which names itself in a
header. A prompt quoted by the user, or more than `compactLead` bytes into
the system prompt, stays a turn. The fact is read with the compaction's
(`bodyFacts`), and marks the kept conversation's turn too. Another agent's
title prompt goes into `titleSystems`, copied from its release.

A requests page also holds `BigWrite` (big_write.go): the gateway-served
row that wrote the most to the cache, kept per chunk (`chunkPart.big`) and
merged as the cells are. Rows read from session files have no request to
open and are left out. The Requests line shows it as a button that opens
that request (`openUsageRoute`). The counting is keyed by
`settledCountVersion`. `TestRequestPageBigWrite`,
`TestClaudeHelperRequestsAreLabelled` and `usage-big-write.test.cjs`
cover it. The per-request branch recovery result asked for in #6199 is not
recorded: no structured field holds it.

`TestMCPToolCallIsARequestRow`, `TestMCPHubCallIsARequestRow`,
`TestMCPCalledFromStdioIsARow` and the others in `mcp_calls_test.go`,
`TestToolCallsAreReported` (imagemcp), `TestMCPCallRowsListedNotCounted`
(usage) and `usage-ledger-mcp.test.cjs` cover it.

A request a provider plugin sends its vendor by itself (Devin's cache
keep-alive ping, plugins#592) never passes the gateway. The plugin
reports it through `input.magpie.usage` and `usage.pluginCall` writes it
as a row of agent `magpie` with the plugin's kind (`cache_keepalive`,
"Cache keep-alive" in `purposeKinds`). Unlike a probe it is counted:
priced and in every total (see
[provider-plugins.md](provider-plugins.md#a-request-a-plugin-sends-by-itself)).
`TestPluginKeepaliveIsCounted`.

### Requests magpie sends on its own

The provider editor's Test, Detect APIs and per-model detection, and a
model list's refresh, reach the vendor outside any agent's turn (neiko and
gys619 on Discord: a test left no trace). Each such request is one row of
`usage.jsonl` with `source: "probe"`, agent `magpie`, the provider's id
(the host for one not yet saved), its account, model, endpoint, status,
time and the error clipped to 500 bytes, and a `kind` saying what it was
for: `provider_test`, `api_detect` or `model_list`
([`internal/probelog`](../../internal/probelog/probelog.go)).

- **Marking:** `Provider.ownRequests` marks the context in `Test`,
  `TestModels`, `Detect`, `DetectModels`, `DetectDecide`, `refetch`,
  `fetch`, `List`, `fetchOne` and `fetchDue`; a kind set inside another
  replaces it, so the list a Test fetches is a model list. A request is
  written once: by `Provider.Do`, which then marks the context taken, or
  else by `probelog.Transport`, which `netproxy.Install` puts under
  `http.DefaultClient` for the catalog's list fetches. A Claude account's
  test (the Claude Code CLI) and the translated test (through the
  gateway) are one row each from their result (`NoteResult`). A plugin's
  model list runs in the plugin host and is not written. Only the host and
  path of a URL are kept, never its query (Gemini's `?key=`) or userinfo.
- **Counted nowhere:** the log's index keeps these rows out of its blocks
  (`logSnapshot.probes`), so `Visit`, `Load`, `Summarize`, a gateway key's
  budget, a window's holds, `Vias`, the heatmap, shared days, `LastSeen`
  and the observers (`Append` skips `observeLedger`) never meet them. The
  request page lists them from the log's own packed blocks (`probeBlocks`,
  marked `rowChunk.probes`) and adds them to no total, cell, group, chart
  or filter count; `?via=` other than all leaves them out. A block is
  relabelled only when a row's provider was renamed, and is the same one
  from ask to ask, so a new MCP call has the last block read again and no
  other. They were unpacked into one chunk with no serial, made again for
  each call: 30 MB on a log of 210,000 calls, and everything kept by a
  chunk's serial was made anew with it (12-26).
- **A model list answered is no row:** magpie fetches lists by itself
  (start-up's `FetchNew`, the panel's and the Providers page's, and
  `KeepListsFresh`, which asks a Remote magpie every 10 minutes and
  any other fetched list every 6 hours, and
  `KeepRemoteListsFollowed`, as soon as its list changes there), so a
  `model_list` row with a 2xx/3xx status and no error is neither written
  (`usage`'s `probelog.Sink`) nor read back from an older log
  (`quietProbe`, in the index's parse): ferock on Discord, a Requests page
  full of 0-token rows no agent sent. A list that failed is still a row,
  under the Failed filter too, as is every Test and Detect APIs. Older
  lines stay in `usage.jsonl`, read by nothing.
  `TestAnsweredModelListIsNoRow` covers it. A request that is only a step
  towards a list is no row either (`probelog.Taken`): an Antigravity
  account's `fetchAvailableModels` with its tier named, which Google
  answers 400 for a Google AI Pro account before the request without one
  lists its models (ferock4669 on Discord, a 400 "Model list" row beside
  every list). That tier isn't named again for a day (`tierRefusedFor`);
  the request without one is written down as any list.
  `TestAntigravityRefusedTierAskedOnceAndNoRow`.
- **Whose:** a row recorded under its host, sent before its provider had
  an id, is listed under the provider saved on that host now
  (`Renames.ProbeOf`), and with none on it, a deleted one's, under the id
  the log's calls to that host were made under (`logSnapshot.hosts`,
  `probeProvider`). A host two providers are or were on stays the host,
  lowercased (yyddbds and cybercaius on Discord).
  `TestProbesOfAProviderBeingAddedListItOnce` and
  `TestProbesOfADeletedProviderStayWithIt` cover it.
- **Showing:** the row's badge is the kind's name ("Test", "Detect APIs",
  "Model list", from `purposeKinds`), and its tooltip and the "magpie's
  own" badge's say it counts in no total (`probeWhy` in
  `plugins/usage/page.js`).

`TestProbeRowsListedNotCounted`, `TestTestWritesItsRequestsDown`,
`TestDetectWritesItsRequestsDown`, `internal/probelog`'s tests and
`usage-ledger-probe.test.cjs` cover these.
`TestReportedTouchesNothingLive` and `TestUsageIngestTouchesNoLimit` go red
when any of the live guards is removed. Browser:
`usage-ledger-reported.test.cjs`.

With 200k reported rows (a 47 MB log), 40 posts of 5000 took 0.4 s in all.
The first post after a restart took 0.45 s to read the rids back, and a
later one about 2 ms. The Usage page's first read builds the log index
(2.1 s, as it does for the gateway's own rows); after that, a page of all
took 27 ms and the all-time summary 215 ms.

A usage record's `Session` stays the conversation. A Claude Code subagent's
record adds `Subagent` and `ParentAgent`. Through the gateway they come from
the `x-claude-code-agent-id` and `x-claude-code-parent-agent-id` headers
Claude Code sends for a subagent's requests (`subagentOf`, read in
`appendUsage`); the main thread sends neither. A row read from the agent's own
files gets `Subagent` from the file's name, `<session>/subagents/agent-<id>.jsonl`
or `agent-<id>.jsonl` in any folder below it, as a workflow's
`<session>/subagents/workflows/<run>/` (`sessions.SubagentOf`), so no cache
version changes, and `ParentAgent` from
the `parentAgentId` of the `agent-<id>.meta.json` beside it, which Claude Code
writes for a subagent a subagent started (`sessions.SubagentParent`, through
`ccMeta`: read once a file; a meta file not read is unknown and read again). A gateway row matched
to a file row keeps the gateway's own. Both were checked against Claude Code
2.1.296 spawning a subagent from a subagent.

A folder these readers go into may be a link: a symlink, or on Windows a
junction, which Go lists as irregular rather than as a folder or a symlink.
Each reader that picks the entries it goes into (a Claude Code, Qoder or
Cowork project folder, a session's own folder and a workflow run's, a Hermes
profile, an Antigravity CLI conversation) asks `dirent.IsFolder`, which
follows such an entry with `os.Stat`; none of them recurses through one. A
walk root that is a link is walked where it leads, its files still named
under the agent's folder (`walkLinked`, #2233). `TestIsFolder` and the
`*BehindALink` tests make real links, junctions on Windows (#2268).

On Windows a folder's entry has the size and times a file had when it was last
closed, so a session an agent holds open and writes to is listed as it was
when opened, hours before (#12048). `dirent.Each` asks each file of a listing
for its own there, but not on a share or in a WSL distro (`onShare`), where
that is a round trip a file. A reader that needs to know what was written to
lately and doesn't go through `dirent.Each` asks `os.Lstat`, not the entry's
`Info` (`TestHeldOpen*`).

`dirent.Stats` keeps each session folder's last listing at its size, and room
for a second one (its spare) only while the folder is being read again: a
spare unused for a minute goes (`spareFor`, `TestSpareGoesOnceUnread`), and
at most eight rooms no folder has are kept (`keptRooms`).

What requests-v1.bin says of each session file is found by the listing's own
paths (`knownSources`, known_sources.go), so an open Requests page holds no
second copy of them.

Codex session identity is read from native thread metadata, rather than inferred
from a shared session header or `Kind` (`x-openai-subagent`). The sessions API
adds `role` (`main`, `subagent` or `unknown`), and when native metadata
establishes them, `parent_session` and `root_session`. A child whose root is not
known keeps an empty `root_session`; Codex entries without explicit identity
metadata, gateway-only entries and conflicting identities set `role` to
`unknown` and do not acquire a guessed parent or root. These fields are omitted
for other agents, except a Claude-format branch (below). This is Codex-specific
(#1591).

The usage ledger asks for every Codex thread's identity at each rebuild, and
it needs nothing else a parse knows. `CodexIdentities` answers it from a table
of its own ([`codex_rows.go`](../../internal/sessions/codex_rows.go)): a row a
rollout, with its size, time, first bytes and identity. The table is filled
from `sessions.json`, reading only those fields of each record, so an open
Usage page has no parse in memory. A rollout says who it is in its first
`session_meta` line with an id. One that grew keeps its identity unread, one
that hasn't said yet is read on from where the search ended, and one whose
first bytes changed is read again. With no `sessions.json` to go by, one of
another version or Codex parser, or more than `codexRowsReadMost` rollouts
changed at once, they are parsed as before. The table and the folders'
listings go three minutes (`cacheIdle`) after the last ask, whether or not the
parses are in memory, and `ForgetParses` lets go of both. When the
app's warm-up ends with only the Usage page having asked, the parses alone go
(`RestParses`), and with only its Overview, the calls the warm-up read too
(`letWarmGo`, `TestWarmUpLetsGoOfWhatNoPageAsked`).
`TestCodexRowsReadWhatStateReads` holds the fields it reads to the whole
record's, and `TestCodexIdentitiesWithoutParses` its identities to the parses'.

The Requests page, the heatmap and Codex's effort keep the days settled two
days ago under a key that names those identities too (`heatSettledKey`,
[`heat_disk.go`](../../internal/usage/heat_disk.go)), as a row shows its
thread's role, root and parent. A thread made a day or more after those days
(its UUIDv7 tells, `youngThread`) is left out, or each new session and
subagent would have every start count the whole history again. All are named
when a call from before those days' end is such a thread's own, as a fork's
may be, and so is one an older thread has as its parent
(`TestNewThreadKeepsSettledDays`, `TestThreadOfSettledCallNamed`,
`TestThreadOfSettledCallToldElsewhere`, `TestYoungParentNamed`).

The parses also knew of files whose last line is after their own time (NTFS
leaves it behind, a copy may have another's), which a read of the calls since
some time must not skip. Those a second or more late are noted by themselves
(`lateLines`). A rollout seen to change while its time is minutes old is taken
to end now. `callsFor` asks a second earlier for the rest, since a disk that
keeps whole seconds has every file a little late.

Claude Code copies a conversation into a new session file when it forks one
(`--resume <id> --fork-session`, the Agent SDK's `forkSession`, `/branch`):
every message again, under the same uuids, with the new session id; after a
compaction the copy starts at the compaction's summary
([`cc_copies.go`](../../internal/sessions/cc_copies.go), `ccFamily`). Files
are grouped by their first message and their compactions' summaries. A file
whose last message and first message another file of the group holds is a
copy: not listed, its id in `Copies`, counted in the stats only for what the
keeper doesn't hold (`ccRest`). A file that holds what came before the
other's start (the compaction the fork started after) is never that one's
copy. What is left of the group went on apart and is one conversation: the
head is the file that holds the others' first message as they don't hold
its, else the one a `/branch` names in `forkedFrom`, else the earliest, then
the lowest key. Each other one is a branch: listed with `role` `branch` and
`parent_session` the head's id, its transcript (`TranscriptOf`, Markdown
export) is the head's from its start up to the last message the two share,
then the branch's own lines (`branchTranscript`), and the stats count only
its own lines. A search reads the branch's own file. Neo (#feedback, after
v0.1.1809): a client that ran each task in a fork of a compacted session
showed a row per task, each opening on the summary and that one task, while
the session itself was hidden as a fork's copy. See
`TestClaudeForksAfterCompactAreBranches`,
`TestClaudeSlashBranchAfterCompactIsABranch`,
`TestClaudeBranchNamesItsSession` and
`TestClaudeCopyBeforeACompactionIsCounted`; the fixtures in
`testdata/claude-forks` are Claude Code 2.1.312's own files.

A group's verdict is kept on disk by its files' sizes and times
(`cc_family_memo.go`), and each copy's rest by both files. While the
process runs, the uuids read of a group's files stay in memory, a group
found on disk included, so when the keeper grows (the live session the
copies were made of) the group is judged on the added lines only. A copy
that didn't change keeps its rest while the keeper only grew and holds
none of the rest's messages; one it now holds has the rest read again. A
long session resumed into copies of ~100 MB each re-read every copy whole
on each turn, a second or more per change on the Sessions page (on X).
After a start, the first change to such a group still reads each file's
uuids once. See `TestClaudeKeeperTurnReadsNoCopy` and
`TestClaudeKeeperTurnTheBranchHeldIsCountedOnce`.

A session whose agent keeps its subagents' conversations beside its own
lists them in `subagents` on the sessions API (`/api/sessions`, `one`, `manage`; #2261,
[`subagents.go`](../../internal/sessions/subagents.go)), only for agents with
a transcript, oldest first. Each has `id`, `title` (the task it was given),
`kind` (the agent it ran as), `parent` (the subagent that started it, empty
for the session) and `start`/`last`; its file is never sent.

- Claude Code, Qoder and Qoder CN: each `subagents/agent-<id>.jsonl` (and
  in any folder below it, as `workflows/<run>/`), with `agentType`, `description` and
  `parentAgentId` from the meta file beside it (`ccMeta`). With no meta file
  (Qoder), or one naming no `description`, the title is the file's first
  user line (`ccTask`, at most 16 lines read). The file is read for it only
  then, and what was read, a task or none, is kept until the file's size or
  time changes; a read that fails keeps the last one. The size and time are
  taken before the read, so a line written during it is read on the next
  ask. `agent-acompact-<id>.jsonl` is a compaction's own run and is left
  out.
- OpenCode: a child session (`parent_id`, from the JSON store or
  `opencode.db`) is a subagent of its root, not a session of its own;
  `ocRoots` records its parent. Its title splits 1.x's
  `<description> (@<agent> subagent)`; 2.x titles it the description alone
  (task tool, opencode 2.0.25), and a default `Child session - <time>` is no
  title. OpenCode 2 names the agent in `session_v2.agent` (2.0.29), which
  is the kind when set, the title's `@<agent>` otherwise (`ocV2DB.agent`,
  kept once found; #2290). ZCode shares the parser and, since #8032, has a
  transcript, but its child sessions are not listed as subagents yet
  (`subagentsOf` has no ZCode case; #4505).

- Kimi Code: each `agents/agent-<n>/wire.jsonl`. 1.5's `subagent.spawned`
  record, written in the starting agent's wire, gives `subagentName`,
  `description` and `parentAgentId` (`kimiWireOf`, read again only when the
  file's size or time changes); 1.4 writes none, and the title is the
  subagent's first `turn.prompt`. In a subagent's own wire, a `turn.prompt`
  from a `system_trigger` named `subagent` is the task it was given and
  opens as its first user message, not folded context (`kimiTask`, #2290);
  other system triggers, and any in `agents/main`, stay folded.

These are read beside the parsed-session cache, not in it, so its version
is unchanged. Only the Sessions list and a session's own lookups build
them (`assemble`); the stats, the native-session keys, `Titles` and the
id lookups use `assembleListed`, which stops before resume, transcript and
subagents, so a stats poll reads no subagent's file.
`GET /api/sessions/transcript` takes `sub=<id>` for a
subagent's conversation; the id is looked up among the session's own
`subagents` (`sessions.SubagentTranscript`), never used as a path, and one
not listed is an error. See `TestClaudeSubagents`, `TestQoderSubagents`,
`TestOpenCodeSubagents`, `TestOpenCodeV2SubagentKind`, `TestKimiSubagents`,
`TestKimiSubagentTask`, `TestSubagentTaskReadOnlyWhenTheFileChanges`,
`TestSubagentWithMetaTaskIsNotReadForIt`, `TestStatsReadNoSubagentFile` and
`TestSessionSubagentTranscript`.

A session's listed `resume` line is made on every listing and reads no more
than the listing did. The line that runs when the user opens it, from the
GUI's Terminal or the TUI, is `sessions.ResumeNow` ([`codex_resume.go`](../../internal/sessions/codex_resume.go)).
Codex 0.166 resumes a thread only on the provider it was saved with (its
state-database row, else its `session_meta`): on another, `codex resume`
stops at `modelProviderMismatch`, and at `modelProviderNotConfigured` when
config.toml has no table of that provider any more, and no flag lets a
resume go on another provider (codex-rs `config_manager.rs`
`load_for_resume`). So a Codex thread saved on a provider other than the
one Codex is on runs as `codex resume -c model_provider=<its provider> <id>`
while config.toml has that table, or it is a built-in (`openai`, `ollama`,
…), and Codex runs it embedded, on its own provider. A provider only a
`<name>.config.toml` has (`codex -p <name>`, `CodexProfilesIn`) isn't gone:
the thread runs as `codex resume -p <name> <id>` (tried with Codex 0.180.0),
and is never moved, as it was, onto the provider config.toml is on, which
was then sent all of it (#12190, `TestCodexResumeInItsProfileFile`). When
the provider is gone, `MoveCodexProvider` moves it to the one Codex is on
first (its files in magpie's trash), and it resumes there (mrten_95615 on
Discord). A WSL
distro's Codex session is as listed. `TestCodexResumeOnItsProvider`; both
cases were resumed by a real Codex 0.166.0 in a sandbox `CODEX_HOME`.
`codex resume <id>` looks only in its own home's `sessions`, so a
session of another Codex home (`~/.codex-work`, `CodexDirs`) is listed as
`CODEX_HOME=~/.codex-work codex resume <id>`, every home but `~/.codex`
while magpie runs with no `CODEX_HOME`, as a Claude Code session names its
config folder ([`claude_folder.go`](../../internal/sessions/claude_folder.go),
`TestCodexSessionResumedInItsHome`); `ResumeNow` keeps that prefix.
With the Codex desktop app and no `codex` command, the line starts the
app's own, `<the app's codex> resume --no-daemon <id>`
([`codex_app.go`](../../internal/sessions/codex_app.go)): on Windows the
newest `%LOCALAPPDATA%\OpenAI\Codex\bin\<hash>\codex.exe`, on macOS
`codex-cli/bin/codex` in the app's bundle, on Linux `resources/codex` of its
package (`codexAppCLI`, [`codex_app_cli.go`](../../internal/agent/codex_app_cli.go)).
The app puts it nowhere a terminal looks, and without `--no-daemon` it stops
at "no complete local package" (#11950). `TestCodexResumesWithTheAppsOwn`.

The Sessions page draws only main sessions on top. A session's subagents are
folded under its row ("2 subagents"); unfolded, each is a row of its task and
kind, set in under the subagent that started it, and a click shows its
conversation (`sub=`). A Codex thread whose `parent_session` chain reaches a
listed session is drawn, as a session with its own details, Resume and
Delete, under its parent in the same fold; a loop of parents, a chain deeper
than eight or a parent not listed leaves it on top. A Claude branch is drawn
under its session the same way, and the fold names them apart ("2
branches · 1 subagent"). The folder's checkbox covers the sessions under
others.

Every count of sessions is of conversations, as Claude Code's are (a Claude
session's subagents are files of it): a Codex thread whose chain of
`parent_session` reaches a session in the same set is part of that one,
nested at any depth, and its row there shows it summed in (`Session.Whole`).
The agent picker's counts (`agentCounts`, and `CountConversations` for the
agent shown), the folder's count, the select bar and the Delete dialog's
count and names (`convs` in plugins/sessions/client.js), Usage › Sessions'
list and its note (`sessConversations`), the overview's count, days, median,
shape, tools, skills and top (`conversationsOf`, which adds each thread's
spend, messages, calls and active time into its conversation, as Claude
Code's subagent files are added into theirs), and the CLI's and TUI's lists
(`Conversations`) all count it so (shangyuan0818 on X: a conversation with 86
subagents counted 87). A Claude branch is a conversation of its own, and so
is a thread whose conversation isn't in the set (a search found it alone), a
loop of parents or a chain past 64. The token, cost and day totals are the
calls', each spent once, as before. The Context tab's sessions stay a context
window each. See `TestCodexConversationIsSummedWhole`,
`TestCodexSubagentsCountOnce`, `TestOverviewFoldsSubagents`,
`TestManageCountsCodexConversations`, `sessions-conversations.test.cjs` and
`sessions-subagents.test.cjs`.

Codex keeps the existing session-title precedence. Only when that leaves the
title empty may a child thread use its parent's `spawn_agent` `task_name`,
matched by the same `call_id` and an `item_completed` event whose item has type
`SubAgentActivity`, kind `started`, the same `id`, and the child's
`agent_thread_id`. A legacy rollout (Codex's default history before paginated)
keeps that started activity as an `event_msg` `sub_agent_activity` instead, its
`event_id` the call id, and it links the same way. A link counts only from the
file of the child's own parent (`parent_session`): a forked child's file
repeats its parent's history, spawns of its siblings included, and that copy
neither names a child nor takes a name away from one.
The native top-level `session_meta.agent_nickname` is exposed separately as
`nickname` on list, one, manage and overview responses; it does not replace the
title. The parsed-session cache is versioned for nickname and task-title
metadata, and the Codex-call cache for compaction, so older parses are rebuilt.

`GET /api/sessions`, `/api/sessions/one` and `/api/sessions/manage` also return
`model_effort` for each Codex thread, grouped by the canonical Usage ledger's
`model` and effective reasoning effort. It carries that thread's input, output,
cached and cache-write tokens, reasoning tokens, cost, and whether every grouped
call was priced. The Usage ledger's canonical rows supply these values: a gateway
response paired to the native `response_id` contributes once with the gateway
row's `model`, effort, tokens and price, and identical local copies are folded
once.
`/api/sessions/overview` adds the same field to its `tokens`, `cost` and `active`
top summaries using the overview's matching local calendar range; `days=0` uses
all history. The existing `models` field and session statistics keep their prior
aggregation and meaning. With `effort=0` the four answers leave `model_effort`
out and are otherwise the same; a page that comes to draw it asks without.
These are fields on the existing API responses; no endpoint or statistics
structure is added.

The Sessions tab counts a Git repository as one project, whichever clone or
worktree a session ran in ([`session_repos.go`](../../internal/gui/session_repos.go),
cheez_ai on X). The stats answer carries `repos` (folder to `host/owner/name`,
only for folders whose repository is known) and, with usage synced from other
computers, `others`: what each used in a repository over the same range
([`usage.OthersRepoUse`](../../internal/usage/shared_use.go), kept a day at a
time and read again only for a day that changed). Everything else in the answer
stays per folder and this computer's. `/api/sessions/overview?repo=` narrows to
a repository's folders as `cwd=` does to one. Folders are looked up by
[`gitrepo.Keys`](../../internal/gitrepo/known.go): each once, off the reader's
goroutine, and kept in `repo-folders.json` (0600, bounded, never synced). A
folder that is gone or can't be read is unknown, never "no repository", and
stays its own project. No `git` is run.

### Session labels

A user's own labels on sessions (cheez_ai on X) live in
`session-labels.json`, by agent and session id
([`internal/labels`](../../internal/labels/labels.go)): each label with when
it was put on or taken off, so two computers' files can be merged. A name is
at most 40 characters, on one line, and one that differs from a label in use
by case alone is that label. A file that can't be read is said and never
written over. Labels of a deleted session are kept, so Restore brings them
back with it; a label no session has isn't offered.

`POST /api/sessions/labels` (`sessions`, `label`, `on`) puts one on or takes
it off ([`session_labels.go`](../../internal/gui/session_labels.go)); a gateway
session's keys are those of the agent session it is. The lists
(`/api/sessions`, `one`, `manage`) carry a session's `labels` and the answer's
own `labels`, each with its count, and neither when there are none. `?label=`
narrows `/api/sessions/stats`, `overview`, `/api/usage/requests`, the heatmap
and the CSV to the sessions under that label:

- The Sessions tab's stats sum the picked sessions alone in a pass of their
  own ([`stats_picked.go`](../../internal/sessions/stats_picked.go)), kept until
  the session files or the labels change. With no label picked nothing is
  added to the usual read. `others`, the other computers' use by repository,
  is left out under a label: it isn't kept by session.
- Requests are narrowed after the kept rows are read, by the session each
  belongs to ([`request_label.go`](../../internal/usage/request_label.go)),
  outside the files `rowSource` hashes, so no kept row is read again for it.
  A row of another computer has the labels of its session.

In the Usage request APIs, `session_role` classifies the canonical Codex actor as
`main`, `subagent` or `unknown`. For a confirmed identity, `session` is its root
thread ID; when the actor is known but its root is not, `session` is empty. An
unpaired gateway row keeps its raw `session` value and has `session_role`
`unknown`. The existing `subagent` and `parent_agent` fields are reused for
Codex: they carry the child thread ID and, when known and itself a subagent, the
parent thread ID. `native_session` stays the recorded native header. The new
`session_role` is omitted for other agents, whose existing field semantics stay
unchanged. Ambiguous or unpaired calls do not inherit a relationship from shared
session metadata.

`GET /api/usage/requests` and `GET /v1/magpie/usage/requests` expose Codex
`compaction` as `true` or `false` when a native Codex call establishes the
marker state, and omit it when there is no matching native evidence. Only a
call read from a `token_usage_record` (it has a `response_id`) establishes it:
Codex writes that record and a compaction's `compaction_response_id` together,
so a call told from `token_count` alone, in an older rollout, leaves it out
rather than saying `false`. A unique
`response_id` match adds this metadata to the gateway row while preserving that
row's model, usage, cost and kind.
Compaction is already included in Codex's total consumption, so this marker
does not add tokens or cost. This is Codex-only; Claude behavior and the POST
`/v1/magpie/usage/requests` ingest allowlist are unchanged.

### The request feed

`GET /v1/magpie/usage/requests?cursor=` (#6060, rdsaltbo on X) reads the
ledger as changes for a program keeping a ledger of its own. The contract is
in [reference.md](../reference.md); the code is
[`internal/usage/feed.go`](../../internal/usage/feed.go) (state and ids) and
[`internal/usageapi/feed.go`](../../internal/usageapi/feed.go) (the shape).

- **Ids.** `feedKey` makes a row's id from fields its record never mends
  (time, route, session, the ids it carries), not from a name the user can
  rename or a figure that is mended; `feedID` hashes it, with a count for two
  identical lines. A native row is keyed by what the agent's file gave
  (`Record.MessageID` comes from the call's `Msg` and is not persisted).
  Adding a field to a key changes every id: don't.
- **Changes.** A read runs the whole-ledger `LedgerOfAt(All, …)` (memo
  only for the next page of a read that had more), compares each id's
  `feedVersion` (tokens, outcome, names; not the price) with the journal's,
  and gives each new or changed id the next `seq`; an id no longer in the
  ledger becomes a tombstone (a native row matched to a gateway row, a
  clear). A native call a file brings late is just a new id.
- **Journal.** `usage-feed.jsonl` next to `usage.jsonl`: a header (epoch,
  floor, seq) and one appended, synced line per change, written before the
  read answers so a cursor is never ahead of the file. A torn last line is
  dropped; a bad line elsewhere is a new epoch (`cursor_reset`). Tombstones
  older than `FeedKeep` (30 days) are dropped, the floor raised, and a cursor
  under the floor is `cursor_expired`.
- **Caught up.** A read whose cursor is at the newest change, or `now`,
  reads no ledger while `readRequestState`'s key (the log's snapshot, the
  session files' sizes and times, other computers' days, the settings and
  names the rows are read under, the day) is the one the last whole read
  was of (`feed.scanned`, `feedStateKey`, `feedCaughtUp`): nothing it is
  made of changed, so nothing is new (x_iucai on X; before, each such poll
  read the whole ledger to find nothing). The Requests page's cache trusts
  the same key. `TestCaughtUpFeedReadsNoLedger` counts a caught-up poll's
  allocations over 10 and 4,000 rows.
  The session files' part of it is `sessions.ListCallSources`' `Sum`: the
  sorted list of them is kept with the listings (`forgetListings`) and
  compared with each new walk, so the same files give the same list, and
  one that grew makes one source new. The list is shared and only read
  (`TestCallSourceListFollowsItsFiles`).
  The walk is one `OneListing` hold, so one probe vouches for every
  agent's folder instead of one each (`TestListCallSourcesProbesOnce`).
  A probe is waited for 100 ms at most (`probeWait`), and once one was
  given up, not at all until a word comes in time again; the walk lists
  every folder meanwhile, which takes a few ms (#11900, zhdovelie: a busy
  Mac's Requests page waited a second for each of two probes).
- **Turns.** Reads take turns, one at a time beside 16 waiting
  (`FeedReadContext`, `takeTurn`); one more is a 503 with `Retry-After: 1`,
  and one whose reader goes while it waits reads nothing and is answered
  nothing.
- **Cost.** A read with changes costs a ledger read; poll in minutes. Not
  tried: a very long history (700k+ requests) on the first read, and the
  journal's size.
- **Scope.** A cursor carries a fingerprint of its filter and key. A held key
  sees its own rows and tombstones only. `TestUsageRequestsFeedOverGateway`
  and the `TestFeed…` tests in `internal/usage/feed_test.go` guard these.
