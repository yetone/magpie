# Memory

What the agents know from earlier conversations, kept once for all of
them: a preference the user states in Claude Code is known to Codex the
next day. It is read and written three ways: an MCP server every agent can
mount, a digest written into the instructions of the agents ticked under
Library → Instructions, and the Library's Memory tab.

## Source of truth

The `memory` folder in magpie's config folder, one Markdown file per memory
([internal/memory/store.go](../../internal/memory/store.go)):

- `<id>.md` is the memory: its fields as YAML front matter, its text as the
  body. The file is the memory; everything else is beside it.
- `meta.json` holds what isn't one memory's: projects, the published
  digest, dismissed texts, deletions, declined suggestions, when a search
  last returned each memory and how often, and the days it was reinforced
  (so a search never rewrites a memory's file, `TestUseDoesNotRewriteTheMemory`,
  `TestReinforcedOncePerDay`), and the hash of each file as magpie last
  wrote it.
- `index.json` is a cache of the parsed files by size and mtime: gone or
  garbled, memory reads the same (`TestIndexIsOnlyACache`).
- `journal.json` holds a change to more than one file (a merge, a sync)
  before any is written; a change cut off halfway is finished by the next
  read (`TestCutOffChangeIsFinished`). A journal that can't be read is an
  error.

Rules:

- One writer at a time across magpies (`filelock`, `memory.lock`), each file
  written through a temp file, and only the files that changed. The last
  good meta.json is kept beside it (`lastgood`).
- A file whose hash isn't the one magpie wrote was edited (or added) by
  hand: it is the user's (origin user, `Edited`), so a tidy leaves it and an
  agent's change synced from another computer never writes over it
  (`TestHandEditIsTheUsers`). A file with no front matter is a fact that
  holds everywhere, its name its id (`TestHandAddedFileIsAMemory`). A file
  edited by hand while magpie changes or removes it is left as the user
  wrote it (`TestHandEditDuringAChangeStays`,
  `TestHandEditDuringARemoveStays`).
- A memory file that can't be parsed is unknown: left out, never written
  over nor removed, sync included, and read again once fixed
  (`TestBrokenFileIsLeftAsItIs`). A meta.json that can't be read is
  unknown, never empty: nothing is written, searches fail, and `Digest`
  returns an error so the instructions keep what the agent has
  (`TestUnreadableFileIsNeverWrittenOver`,
  `TestCutShortMetaReadFromItsBackup`).
- `memory.json`, where memory was kept before, is moved into the folder on
  the first read, all of it under one journal, and kept as
  `memory.json.migrated` (`TestMemoryJSONIsMovedIn`). One that can't be
  read is an error, and nothing is written.

A memory is one short text (`MaxText` runes) with:

| Field | Values | Meaning |
| --- | --- | --- |
| `scope` | `global`, `project:<key>`, `agent:<id>` | where it holds. A project is the git repository, keyed by its remote (`ProjectOf`, `RemoteKey`), so every clone and worktree shares it. An agent id has no `@wsl:…` suffix. |
| `kind` | profile, preference, rule, reference, fact, procedure, episode | how long it stays true and where it goes in the digest. A field of its own, not a tag. |
| `tags` | free words (`CleanTags`) | the user's own grouping. |
| `origin` | user, agent, imported, inferred | who wrote it. An agent's save never changes text the user wrote (`TestUsersMemoryNotChangedByAnAgentsSave`). |
| `status` | active, candidate, archived, superseded | only active ones are searched by default and digested. Candidates wait under "To review", whose list says agents don't use them until approved for use or a second conversation says the same (`.lib-memreview`). |
| `pinned` | bool | first in lists and digests. |

Times (`created`, `updated`) are RFC3339 in the zone the memory was saved
in, with its offset. `memory_search` and the dream's notes show them in the
reader's local zone (`memoryStamp`, `TestMemorySearchDatesInLocalTime`); a
memory saved earlier, stored as UTC, reads the same way.

`Save` keeps one memory per scope and text (`TestSaveKeepsOneOfTheSameText`)
and refuses empty or over-long text, an unknown kind and a bad scope
(`TestSaveRefusesWhatIsntAMemory`).
A new memory given no scope goes where `DefaultScope` says: everywhere for
`GlobalKinds` (profile, preference, rule), else the project it is saved in,
and everywhere when there is none (`TestDefaultScopeByKind`). `memory_save`
(where a save naming no kind holds everywhere), memdistill (a finding that
says neither global nor project, `TestUnsaidScopeFollowsKind`) and the
Memory tab's Add all default this way (nonamelane, #8188). A memdistill
finding that says scope `project` when the conversation has no project
folder is left out, never saved as everyone's
(`TestExplicitProjectWithoutFolderIsDropped`, #10450).
`Forget` archives; `Remove` deletes.

## Runtime paths

### MCP server

[internal/gateway/memory_mcp.go](../../internal/gateway/memory_mcp.go):
`memory_search`, `memory_save`, `memory_forget`, `memory_context`, Streamable HTTP at
`MemoryMCPPath` (`/mcp/magpie/memory`), served like the search server
(`serveMCP`) but to the agents on this computer, and to another
computer's only by a gateway key the user let use it, as the hub gives it
(`HereOnly`, `HubServer.Memory`; `memoryReaches`): memory is what is known
about this computer's user, and its digest goes into every agent's
instructions here, so any other gateway key (which may be a friend's, and
may use every MCP server unless it is held to some) and a web page, even
one Settings lists, are turned away (`TestMemoryMCPGuarded`). Through
the router, an agent on this computer whose fetch is Chromium's (PI-Desktop
0.24, Electron's `net.fetch`: a `Mozilla/` agent and `Sec-Fetch-Site:
none` it can't drop) is told apart from a page by the hub key its router
entry carries (`X-Magpie-Hub-Key`, `hubKeyed`; #5522). The direct route
still judges by `fromBrowser`.

- A key is let use it with `access.Key.Memory`: the key's ··· › Advanced ›
  Magpie Memory on the Gateway page, or `magpie gateway-key memory <id> on`
  (Niapyaya on X: an agent on a remote machine adding memories). As
  `Admin`, only a key the user made can have it (`memoryOf`): never the
  sharing key, a read-only or Browser key, nor an issued or expiring one
  (`TestMemoryKey`). The GUI still shows Magpie Memory under the sharing
  key's, an issued or an expiring key's Advanced, turned off with why
  (`gatewayMemoryWhyNot`). Read-only takes it away; the management API
  can't set it. A key let use it is given the Library's skills through
  the router too, whatever models, accounts or budget it is held to
  (`remoteSkillsFor`, mcp-router.md). From elsewhere it answers only
  while magpie is shared (`sharedWith`), and never to a page by `hubFromPage` (an Origin,
  `Sec-Fetch-Site`, a `Mozilla/` agent), not `fromBrowser`, as Node's
  fetch, the MCP SDK's transport, sends `Sec-Fetch-Mode`
  (`TestMemoryMCPToAKeyGivenIt`, `TestHubGivesMemoryToAKeyLetUseIt`). Such
  a caller has no folder here (`memoryCaller`): its `magpie mcp memory`
  names the project it found on its own computer (`X-Magpie-Memory-Project-Key`,
  `-Name`, `-Root`), read only from such a key's request, never from this
  computer's. A `dir:` project is kept under `dir:remote:<key id>:`, apart
  from this computer's folders and other keys'. Its root is a folder there
  (`elsewhere`): a relative `project` isn't looked for here, nor its
  instruction files (`TestMemoryMCPRemoteProjectHeaders`, #8880). A root on
  a stranger's computer (`\\host.example\share`, `uncpath`) isn't kept,
  whatever this system is, as memories sync to the user's Windows
  computers, which would send that host the user's sign-in; one kept
  before, synced or restored is never looked at (`projectHere`,
  `projectFilesNote`; `TestMemoryMCPKeepsNoFolderOnAStrangersComputer`,
  `TestDigestLooksAtNoFolderOnAStrangersComputer`). Without the headers it
  saves globally, or names a project by its key or by a folder: an absolute
  path this computer hasn't is a folder of the caller's (`folderThere`),
  kept under `dir:remote:<key id>:` as the bridge's are, or the bridge's own
  project when it is that folder or lies in its repository
  (`TestMemoryMCPRemoteCallerNamesItsFolder`). One this computer has too is
  still taken as the folder here.
  Through the MCP router the call reaches this server as this computer's
  own, so the router names the id of that key in `_meta["magpie/key"]`
  (`HubKeyMeta`, set for Magpie Memory alone and never read from a request
  that isn't this computer's), and a folder is kept under it just the same
  (`TestMemoryMCPRouterNamesTheKeyOfACallerAway`,
  `TestHubTellsMagpieMemoryItsCaller`; weixinzhuyi on Discord).

- The Library offers it in the market as `magpie-memory`
  ([market.go](../../internal/library/market.go)), run as
  `magpie mcp memory` ([browsermcp.RunMemory](../../internal/browsermcp/browsermcp.go)),
  which relays stdio to the gateway with the folder the agent started it in
  (`X-Magpie-Cwd`), that folder's project as found there
  (`X-Magpie-Memory-Project-*`, `TestMemoryBridgeNamesItsProject`) and the
  client name from `initialize` (`X-Magpie-Mcp-Client`).
- `magpie tool memory_*` names its folder the same way, and reads an
  answer sent as an event stream, answering a server's roots/list
  (`TestToolMemoryThroughTheGateway`, #6049).
- Behind the [MCP router](mcp-router.md) the hub passes the caller in the
  call's `_meta` instead (`HubRootsMeta`, `HubClientMeta`; a client whose
  User-Agent names no agent of its own is the agent the router's address
  is for, `hubClient`;
  `TestMemoryMCPHubMetaNamesTheProject`).
- Without a folder the server can't name the project, nor the agent without
  a client name: such a save says so instead of guessing, and a save with
  no scope is kept for everyone (`TestMemoryMCPSaysWhatItCantKnow`).
- A search or save may name another project (`project`: a folder,
  absolute or under the caller's, or a key memory knows;
  `memoryCaller.inProject`), so a migration run from one project keeps
  memories for another. A project named goes with scope project (or a
  search's all). Every answer names what it used: a memory's line says
  `this project (<key>)` and `only for you (<agent>)`, and a search ends
  `(looked in: …)`. `memory_context` says who the caller is taken for,
  the project, and how each was found, as text and `structuredContent`
  (`TestMemoryMCPProjectArgumentAndContext`).
- A save through MCP is active at once, origin `agent`.
- A project's rules go to the project's files: `memory_save`'s description
  says a project's rule, convention or fact belongs in its instruction
  files or docs when it keeps them, and a new save of the caller's project
  (any kind but profile and preference), or a global rule or procedure,
  made where the project's root holds one of `projectInstructionFiles`
  (AGENTS.md, CLAUDE.md, GEMINI.md, .github/copilot-instructions.md,
  .cursorrules) ends with a note naming the files found and asking the
  agent to offer to write it there (`projectFilesNote`,
  `TestMemorySavePointsProjectRulesToItsFiles`). The save itself is kept.

### Other memory services

EverMe, Nowledge Mem and Hindsight are not built in: each publishes an MCP
server, so the Library's market offers them as servers (`evermeServer`,
`nowledgeServer`, `hindsightServer` in
[market.go](../../internal/library/market.go)), added in one step beside
Magpie Memory and given to the agents like any server
(`TestThirdPartyMemoryServers`, `TestHindsightServer`). Their memories live in their own service;
magpie's digest, Memory tab, distillation and search don't read or write them.
EverMe runs `npx -y @everme/memory-mcp` with the agent id and `evt_` token
its console or `evercli auth login` gives (`EVERME_API_BASE` defaults to the
managed backend, editable for a self-hosted one). Nowledge Mem is its
Streamable HTTP endpoint on `127.0.0.1:14242/mcp`; a Mem reached through
Access Anywhere takes its address and an `Authorization: Bearer` key, edited
after adding. Hindsight (vectorize-io/hindsight) is its API's Streamable
HTTP endpoint on `localhost:8888/mcp`, where the bank comes from the
`X-Bank-Id` header (Hindsight's default bank without one) and a key, needed
only when Hindsight's tenant extension asks for one, goes as
`Authorization: Bearer`; both are asked for when it is added. Hindsight runs
an LLM of its own, any OpenAI-compatible endpoint
(`HINDSIGHT_API_LLM_BASE_URL`), which can be magpie's gateway.

### Digest in the instructions

[internal/memory/digest.go](../../internal/memory/digest.go) fits each
agent's digest to one budget, measured as rendered: the body under the
header with every part's heading, kind title and line break (#8875,
ApocalypseYun on X). Before, each scope had a cap of its own (global 4000,
project 1500, agent 1000, the whole 8000), so global memories stopped at
4000 however little the projects took, and a project with more to say
stopped at 1500. Now the room moves between the parts, and the budget
(`roomFor`) is what the agent's parts could take together before (a
global part and one project's 5500), at most `allBudget` (8000), so no
one's instructions grow on upgrade (`TestDigestFitsTheWholeBudget`).

- Value order (`ranked`): pinned first, then kind (`kindRank`: who the
  user is and how they want things before what happened), then how
  strongly it is held (`Strength`, below), then the latest changed.
- Fitting (`fit`): the memories are taken whole in that order while the
  digest stays within the budget. One that doesn't fit is left out,
  whole, and the room goes to the next that does, which is the same as
  dropping the least worth until it fits and then filling what that
  freed. What it counts is checked by rendering: over budget, the last
  taken goes (`TestFitIsMeasured` compares the count with the rendered
  text for random memories, budgets and agents, and that nothing left out
  would have fitted; `TestDigestFitsTheWholeBudget`).
- Each agent with memories of its own is fitted on its own
  (`digestFor` in meta.json), so its own memories compete for the same
  room; every other agent gets `digest`. `digestOf` still holds a digest
  published before the upgrade to 8000 part by part, so no one's
  instructions grow on upgrade before the next publish.
- `digestOf` includes a project's published part on this computer when
  any recorded root is a directory here. It omits the part only when all
  roots are known to be missing or not directories. Missing project
  metadata, no recorded roots, or a stat error other than not-exist mean
  unknown and keep the part (`TestDigestProjectsHere`). This check also
  applies to previously published digests on each read, so a directory
  appearing or disappearing needs no republish. Publishing still fits
  every scope against the full budget. Filtering keeps the stored digest
  intact and all memories and project roots available to sync
  (`TestDigestStoredProjectsHere`,
  `TestPublishKeepsRemoteProjectBudget`).
- Reinforcement ([reinforce.go](../../internal/memory/reinforce.go), after
  claude-mem's reinforcement dates): a search returning a memory
  (`touch`), the same text saved again, a second conversation confirming
  a candidate, and the tidy keeping it as the one others are merged into
  each note the day in `Reinforced`, once a day, the last 60
  (`keepReinforced`). A conversation read again isn't a confirmation.
  `Strength` counts each day by its age, halved every 30 days
  (`halfLife`), and the day it last changed the same way, so a memory just
  saved counts 1 and one nothing returned for half a year next to nothing:
  a new preference isn't buried under a fact popular long ago
  (`TestNewMemoryNotBuried`, `TestDigestRanksByReinforcement`). A memory
  searches returned before days were kept starts from its `Uses` (at most
  60, as of its `Used`), kept as `Prior` once it is first reinforced
  (`TestOldUsesCarried`). A merge or a promotion passes the members'
  days, prior and uses to the one kept (`passOn`).

A memory written in several lines keeps them, in its
file, the digest and `memory_search`: the lines after the first are
indented under its item (`memory.Indented`; _meouwu on X,
`TestMultiLineMemoryKeepsItsLines`, `TestMemorySearchKeepsTheLines`). The
dream's and distillation's lists for the model still run each memory into
one line, which their replies are read by; the user's own memories are
never rewritten from them (`Fixed`). The text goes to every agent's
vendor: it names neither magpie nor any vendor. Its header puts the project's own instruction files
(AGENTS.md and the like) and docs first: where a memory disagrees with
them the agent follows the files and says which memory is out of date, and
a project's rule or fact belongs in its files, memory keeping what holds
across projects (flying_crp on X, `TestDigestDefersToTheProjectsFiles`).
It says the digest is a summary, with more remembered than it holds, and
has the agent search with `memory_search` when it starts a task and before
asking again, the tool perhaps listed only through its tool search: Codex,
Antigravity and agy list a server's tools only when searched for, and
their agents never searched (af3g453f on X, `TestDigestSaysToSearchAtTheStart`).
`memory_search` is also marked always loaded ([MCP router](mcp-router.md)).

What the user asks for now goes before a remembered preference: the digest
says so, and so does `memory_search`'s description, for an agent that has
the tools and no digest (`TestMemorySearchSaysTheRequestGoesFirst`, #10454).
Magpie doesn't judge it itself: the search has no argument for the task and
leaves no memory out for it. The agent holds both the request and the
memories, and a wrong guess here would hide a preference nobody knows is
missing.

The digest changes only when published, so an agent's instructions — and
the prompt cache built on them — change mid-session only then
(`TestDigestChangesOnlyWhenPublished`):

- a change the user makes in the GUI publishes at once
  (`library.PublishMemory(false)` from [internal/gui/memory.go](../../internal/gui/memory.go));
- `KeepLinked`'s loop publishes once a day for what agents saved meanwhile
  (`PublishMemory(true)` → `memory.PublishDue`, which writes nothing while
  memory has never held anything).

`Library.memoryDigest` adds the agent's digest (global, its own, and each
project's under the folders it was seen in) to the instructions of the
agents ticked under Instructions, unless `Instructions.NoMemory`
(`TestMemoryDigestInInstructions`). The Memory tab's switch sets it.

A memory's why goes into its item as `(why: …)`, and counts against the
budget, unless the user turns "Include reasons in summary" off under the
Memory tab's Advanced (#7780). `digestNoWhy` in meta.json keeps that, this
computer's own like the digest itself, and `SetDigestOmitWhy` publishes
again at once, so the room it frees takes more memories. The why stays in
the memory, its file and the tab (`TestDigestOmitWhy`,
`TestMemoryDigestOmitWhyInInstructions`, `TestMemoryDigestOmitWhyRoute`).

### GUI

[internal/gui/memory.go](../../internal/gui/memory.go):

| Route | Does |
| --- | --- |
| `GET /api/memory` | `{memories, projects, digest, agents, suggestions, globalKinds}`; `globalKinds` is `memory.GlobalKinds`, so Add takes the server's rule (`TestMemoryRouteNamesGlobalKinds`) |
| `POST /api/memory` | `{id?, …Input}`: `Edit` with an id, else `Save` as the user's |
| `POST /api/memory/remove` | `{ids}` |
| `POST /api/memory/status` | `{ids, status}`: `SetStatus`, in one write, as `Edit` by the user per memory (`TestSetStatusOfSome`, `TestMemoryStatusRouteActsOnSome`) |
| `POST /api/memory/digest` | `{on}` |
| `GET /api/memory/stats?days=7\|30` | `memory.Stats`: the day-by-day counts below (`TestMemoryStatsRoute`) |

A reply after a change carries `problem` when publishing the digest
failed. The tab is in [plugins/library/client.js](../../internal/gui/assets/plugins/library/client.js)
(`renderMemory`), tested by `internal/gui/tests/library-memory.test.cjs`.
The tab is there with no agent here too, in gateway mode and a magpie in
Docker (`AGENTLESS_TABS`; ZeroRay_1995 on X): other computers' agents save
to it through the MCP router with a key let use it, and the routes are
`/api`, which a browser reaches only with the web page's key, as every
other owner page. With no agent here nothing reads the digest, so the tab
leaves out its switch and Include reasons in summary, and its intro names
the router and the key instead (`library-memory-agentless.test.cjs`).
Add's "Where it applies" starts where `DefaultScope` would put the kind:
everywhere for `globalKinds`, else the project the list is narrowed to, or
everywhere when it is narrowed to none or to an agent. The list's filter
finds memories and doesn't place them. Changing the kind moves the place
along until the user picks one, and a place picked stays; a memory edited
keeps its own (`memNewScope`, `library-memory-scope.test.cjs`).
The search input stays connected while typing or an asynchronous read or
semantic-ranking reply redraws the tab, so an IME commits its text once
(`library-memory-ime.test.cjs`; Chromium uses CDP composition commands,
WebKit checks the composition event lifecycle).
A memory's row, folded, shows its first line and an ellipsis when more
follow (`firstLine`, suggestions too); open, it shows every line as written
(`library-memory-lines.test.cjs`).
Its Select puts a box on each memory listed: a click picks one, a
Shift-click the range from the last one clicked, ↑ ↓ move between the
boxes (Shift picks as it goes), ⌘A / Ctrl+A picks every one shown, Escape
ends it. The bar under the list keeps (To review), archives (In use) or
restores (Archived) the ones picked through `/api/memory/status`, and
deletes them on a second click through `/api/memory/remove`; a search or
filter unpicks what it hides (RealZeroP27 on X,
`library-memory-select.test.cjs`).
The list draws its first 100 (`MEM_PAGE`) and Show more ({n} left) adds
100 more under them; a search, a filter or another status starts again
from 100, and ↓ past the last one drawn draws the next. Select's All and
Shift-click count every memory listed, drawn or not. Drawn whole, 18,750
imported memories took seconds on every key typed in the search
(ApocalypseYun on X, `library-memory-paged.test.cjs`). A search looks in a
memory's words made once a memory and language (`memWords`).

### Distillation

`internal/memdistill` reads finished conversations into candidate
memories. It is off until switched on under Memory → Learn from
conversations; switched on, it looks back seven days (`Back`) and no
further (`State.Since`), unless a range is picked.

- How far back (`State.Days`, `SetRange`): 7, 30, 90 or 365 days, or All
  (`memdistill.All`, -1); 0 is the 7-day default, so a state from before
  the picker keeps its own `Since` until a range is picked
  (`TestRangePicked`). Every range reads from the latest 400 conversations
  (`Listed`).
- A backlog is read at once when the user asks (`ReadAll`, through
  `distillNow`): switched on, a model or a longer range picked, Read now.
  It reads every conversation due, one request at a time, and the row
  shows how far it has gone (`Progress`, `doing` of `of` in the view)
  with a Stop (`Stop`, `POST /api/memory/distill/stop`; switching off
  stops it too). A stop or a failure leaves the rest for the next run,
  and the row says how many (`State.Left`) (`TestBacklogReadAtOnce`,
  `TestStopEndsTheRun`). Before, every run read 10, and 400 took 40
  hours (RealZeroP27 on X).
- An agent magpie learns to read after someone switched this on (`later`:
  dsh, Cline, Droid, Alma) doesn't have all its old conversations sent on the update. It
  starts as learning itself does when first switched on: the last seven
  days before the first run that could read it (`State.From`,
  `startLater`), whatever range was picked before, for the hourly run and
  Read now alike. A range picked after it, or switching off and on, looks
  back on it as far as on every agent (`State.start`)
  (`TestAgentReadableLaterStartsAWeekBack`, `TestLaterAgentInANewStart`).
  An agent added to `sessions.HasTranscript` is added to `later` in the
  same commit (`TestEveryReadableAgentHasAStart`). Consent, masking and
  routing are the same for every agent: there is one switch, off until
  switched on, and one request path (below).
- State is `distill.json` beside the `memory` folder (`memdistill.Path`):
  the switch, the model, the reasoning level, the range, Keep, the
  conversations done, and the last run's time, counts, error and how
  many it left. A
  conversation's mark is dropped only once it is older than 30 days and
  past the oldest conversation listed; before that a conversation older
  than 30 days was read again every hour
  (`TestOldConversationReadOnce`). A mark before `Since` is kept: it was
  dropped then, so switching off and on, or a shorter range and then a
  longer one, read those conversations again
  (`TestRangeChangesReadNothingAgain`, `TestOffAndOnReadsNothingAgain`).
- Each conversation read has a cursor (`State.Cursors`, `Cursor`): the
  parts sent, numbered as `sessions.TranscriptAfter` numbers them, a
  hash of the 8 parts before it (`partsSum`, `sumMax`) and when it was set
  (`At`). A conversation that goes on is read from 8 parts before it
  (`lead`); the last two turns read before go with the new part as
  context only ("Earlier (already read, context only)"), and quotes are
  checked against what is sent alone, so nothing read before is proposed
  again (`TestNewTurnAloneSent`). No user turn since the cursor asks no
  model (`TestNoNewUserTurnAsksNoModel`); a hash that no longer matches,
  the last part's the same and one before it written again included, or
  a conversation now shorter, is read whole
  (`TestRewrittenSessionReadWhole`,
  `TestRewrittenBeforeTheLastPartReadWhole`).
- What is sent (`upTo`) is the new part in order until 24,000 bytes
  (`budget`); the cursor goes to the last part sent and the rest is sent
  next run, nothing left out between (`TestBudgetLeavesTheRestForNextRun`).
  One turn alone over the budget is cut to it and counted sent, so a read
  never stands still. Before, the middle of a long part was dropped for
  good. A conversation longer than one read (`Cut` of an agent's file)
  is read on from its cursor and marked done only once its end is read
  (`TestCutSessionReadOn`). A read with no user turn and more after it
  moves the cursor past it, up to 20 such reads a run (`hops`), and is
  never marked done; one user turn with more after it is sent, `MinTurns`
  being for a conversation known to be short
  (`TestCutWithFewTurnsNotDoneUnread`). A gateway-only conversation is read
  whole and sliced; its `Cut` (first turns dropped past the 128 kept, a
  turn cut as it was recorded, a last line half-written) reads the same
  again, so it is never more to read (`readOn`, `TestGatewaySessionSliced`),
  but what of it didn't fit in what was sent is (`TestGatewayUnsentReadOn`).
- The cursor and the mark move only once the model answered and what it
  found was saved: a failed request (`TestModelErrorKeepsTheCursor`), an
  answer with no JSON array or one that doesn't read (`parse` tells it
  from `[]`, nothing found), or a save that fails (`keep`; a memory
  `memory.Save` turns away as no memory, `memory.IsInvalid`, is only left
  out) leave both, and the part is sent again next run; the run's error
  says which (`TestUnreadableAnswerKeepsTheCursor`). A cursor of a
  conversation never marked done goes once it is over 30 days old and the
  conversation is no longer listed (`TestOrphanCursorForgotten`). The
  page's view leaves the marks and cursors out. All these fields are
  `omitempty`: a `distill.json` from before reads as it did, and one
  written now reads in an older build (`TestOldStateReadsBothWays`); a
  cursor from before the 8-part hash doesn't match, and its conversation
  is read whole once.
- What the user deletes or archives on the Memory page is noted as thrown
  away wherever it came from: distilled, saved by an agent, written by
  hand or imported (`memory.dismiss`, #10452,
  `TestThrownAwayByTheUserIsNotedWhoeverSavedIt`). One of everyone's, and
  a distilled one of a project, goes in `dismissed` and holds everywhere.
  A project's that wasn't distilled goes only in that project's
  `dismissedScoped`, so clearing one project leaves another's findings
  alone, and, as no sync carries it, another computer may still find it
  (`TestDeletedNotProposedAgainWhoeverSavedIt`). An agent's
  `memory_forget` notes nothing, and neither does the expiry of one that
  wasn't distilled. Only the distilling is held back: the user or an
  agent may save the same text again. Memories deleted before #10452 that
  weren't distilled were never noted.
- What is noted has each key and password taken out first
  (`memory.thrown`, `redact.Scrub`): deleting the memory is how the user
  gets rid of one, and `dismissed` is synced
  (`TestThrownAwaySecretIsNotKept`). A text noted by an earlier build stays
  on disk as it was: taking it out of one computer's list would have the
  next sync bring it back.
- The request lists the newest 40 memories the user threw away that are
  everyone's or the conversation's project's (`memory.DismissedFor`, kept
  by scope in `dismissedScoped`, 200 a scope, this computer's alone: a
  sync carries `dismissed` only), newest first, within 3000 characters,
  and the instructions leave out what is in "Rejected" in any words
  (`TestRequestNamesRejected`). They are kept in lower case, where the
  gateway's masking would know neither the user's words and rules nor a
  key told by its capitals, so one that holds a secret, personal data or
  what the user has masked, in any case, isn't listed and the next takes
  its place (`redact.HoldsAnyCase`, `TestRejectedWithSecretsNotSent`);
  none is while settings.json can't be read. Another project's are never shown to the
  model (`TestRejectedOfAnotherProjectNotSent`,
  `TestDismissedForKeepsProjectsApart`). A proposal alike one in
  `memory.Dismissed`, whatever its scope, or in the conversation's own
  `memory.DismissedFor` (`thrownAway`; letters and digits, rune pairs' Jaccard of
  0.6 or more, `dismissedSimThreshold`, each 8 or more long) isn't saved
  and is counted in `State.Skipped`, unless the two differ in how often
  they say no, in their numbers, or in the side of a pair of opposites
  they name (Chinese or English, enable or disable, upload or download;
  `guard`): "不上传到云盘" is never the "上传到云盘" thrown away, nor port
  9090 port 8080 (`TestAlikeButOppositeKept`). A shorter one is compared
  whole, as `memory.Save` does, and one alike only a memory waiting or in
  use is saved as before, which is what
  confirms it (#8712, `TestRejectedSaidAgainLeftOut`). It is written through temp-and-rename
  under a file lock; an unreadable file runs nothing
  (`TestUnreadableStateRunsNothing`). A model's listed id changed through
  `provider.SetModelID` also updates this exact model pick through
  `provider.OnModelID` (`TestModelIDMovesMemoryReader`, #9005), preserving
  its `magpie/` prefix and leaving another model or an unreadable state
  alone.
- `Keep` runs 5 minutes after a backend starts, then hourly
  (`keepDistilling`, started by `keepMemory` in
  `internal/gui/memory_distill.go`). Every backend starts it: the app's,
  `magpie web`'s and `magpie serve --web`'s (`startBackend`, Docker's
  web), and plain `magpie serve`'s (`gui.KeepMemory`, Docker's default
  and the service's); each ends it with its context, on quit, `Close` or
  a signal. Before, only the app started it, so a headless magpie never
  read a conversation, tidied or applied retention (#7399,
  `TestWebBackendKeepsMemory`, `TestServeKeepsMemory`). Reading and the
  nightly tidy run only in the magpie serving the gateway (`Keep`'s
  `serves`): one beside it, the app beside the service, leaves them to
  that one instead of writing "the gateway isn't served by this magpie"
  into the state every hour (`TestKeepReadsOnlyWhereTheGatewayIsServed`);
  retention runs in each. `Run` takes at
  most 30 conversations (`PerRun`, more than a busy hour brings) quiet for 30 minutes (`Quiet`) with at
  least two turns, and skips subagent sessions and its own agent
  (`memory`). One run at a time, in this process and across processes
  (`.run` lock).
- The conversations are those the Sessions page lists (`listed`): the
  agents' own files, read-only ones included (the Antigravity app's,
  Cursor's editor's), and the sessions only the gateway recorded
  (`usage.GatewayBeside`, as the page lists them), each read where it is
  kept (`transcriptOf`, `sessions.GatewayTranscript` for a gateway-only
  one). Before, only the files were read, and an agent seen only through
  the gateway was never learnt from (bxgz233 on X: 1000+ WorkBuddy
  sessions; `TestGatewayOnlySessionsRead`, `TestReadOnlySessionsRead`). A
  gateway session with nothing recorded has no turns and is passed over.
- A conversation another computer had through this gateway is read only
  when the gateway key it came with may use Magpie Memory (`allowed`,
  `access.MayRemember`; #12244, yuushabu_buyinn on X): what memory keeps
  is told to every agent here, and a key is let use it by the user alone.
  The key is asked at the run, so its Memory switched on or off counts for
  what was recorded before too, and a session left out gets no mark and
  waits for it. A key turned off or removed, or no key, has none, and a
  session another computer had any part in is left out whole. A turn says
  where the gateway judged it to come from and under which key
  (`GatewayTurn.From`, `Key`; `caller.elsewhere`); one recorded before it
  did is judged by its calls in the usage log (`usage.KeysFromElsewhere`),
  and waits while the log can't be read. Such an old turn that came through
  the page port, or a proxy that named no client, looks like this
  computer's: the log never had more. What memory already learnt from
  other computers' conversations stays until the user removes it.
  Sessions with a file of their agent's here, and this computer's own
  under whatever key, are read as before. Tests:
  `TestAnotherComputersSessionsNeedTheirKeysMemory`,
  `TestAKeysMemoryIsAskedAtTheRun`, `TestOldTurnsAreJudgedByTheLog`,
  `TestKeysFromElsewhere`, `TestGatewayConversationSaysWhereItCameFrom`.
  A session counts only when its agent has a transcript reader
  (`sessions.HasTranscript`); `noTranscriptYet` in sessions' tests names
  the agents listed without one. Hermes Agent was one until its rows were
  read (`hermesTranscript`, every profile's `state.db`; CFK on Discord,
  `TestHermesSessionsRead`). DeepSeek Harness, the CLI and the Desktop
  app, was one until `dshTranscript` (`transcript_dsh.go`; lcc580 on X,
  Desktop 0.3.0-rc4, `TestDshSessionsRead`): the Sessions page listed its
  files, packed ones (`session.v4.jsonl.zstd`) too, and nothing read
  their words. A dsh event says who wrote a message (`source.kind`):
  `user` is the user's, a relayed one (`agent-message`, `team-message`,
  `im`) or one typed by a reader of a shared session is someone else's
  (`Part.By`), and every other kind is dsh's own, context
  (`TestDshTranscript`, `TestDshTranscriptOthersWords`).
  Cline followed (`clineTranscript`, `TestClineTranscript`): a message's
  `metadata` (`kind`, `displayRole`, `displayOnly`, `userRunSpan`) says
  which ones Cline wrote as the user, and a prompt's words stand in
  `<user_input>`, apart from the notices beside them (`clineTyped`).
  Droid followed (`droidTranscript`, `TestDroidTranscript`): a message it
  keeps from its own views (`visibility`, `isUserVisible`,
  `hiddenFromUserViews`, a hook's) is context, as are the tags it puts in
  a prompt (`droidTags`), and one from another session, `droid exec` or
  an automation (`sender`, `userMessageSource`) is not the user's
  (`droidBy`).
  Alma followed (`almaTranscript`, `TestAlmaTranscript`), the last one
  named there: the messages its thread shows (`metadata.activePath`), a
  turn no person took told by Alma's own rule (`almaBy`), and what it
  wrote before a message from a chat split off as context (`almaTyped`).
- A turn counts by what the user said, a user `text` part. WorkBuddy
  (and WorkBuddy AI, CodeBuddy Code) writes each turn as one block, its
  `<system-reminder>` context and then the words in `<user_query>`, in
  its files and in what it sends the gateway. Read whole, the block began
  with `<` and was context, so every WorkBuddy session had no turns and
  was passed over, even after the gateway listing above (bxgz233 on X,
  v0.1.4720). `wbTyped` splits it: the query is said, the rest context,
  in `wbTranscript`, `GatewayTranscript`, `wbPrompt` and the gateway
  title (`TestWorkBuddySessionsRead`, `TestGatewayWorkBuddyTurnsRead`,
  `TestWorkBuddyOneBlockTurnsAreSaid`, `TestGatewayOneBlockTurnSaid`;
  the fixture is a real session's lines). The marks a run made of them
  before are dropped once (`State.Reads`, `reread`), so the sessions an
  older magpie passed over are read now.
- What is sent: the conversation's user and assistant text only (no
  tools, no reasoning), cut to 24k characters keeping the head and the
  tail, plus the memories already kept for that project, under neutral
  instructions that name neither magpie nor the vendor
  (`TestWhatIsSent`, `TestLongConversationCut`). They leave a project's
  rules and conventions to its own instruction files and docs, and drop
  what disagrees with them.
- The request goes through the gateway this process serves
  (`distillComplete`; `completeThrough` for plain serve's own), as `x-api-key: magpie-memory`, so it is routed,
  masked and counted in Usage under the agent `memory`
  (`TestDistillCompleteThroughGateway`). The ask is written in the API
  the gateway would relay to the model's provider as written
  (`gateway.AskProtocol`, `completeAs`): Chat Completions to a provider
  added by its Chat address, Responses to a Responses one, Anthropic
  Messages otherwise and for a routing group. A Messages ask to a Chat
  provider was translated, and the translation adds a `prompt_cache_key`
  some vendors refuse (Timzevk on X: a 400 where the vendor's own client
  got 200, `TestOwnAskInTheProvidersAPI`). A Gemini-only provider is
  still asked in Messages and translated. A leading `<think>` block in a
  relayed Chat reply is dropped, as the translation drops it. With no model picked it uses
  `gateway.AutoVision()`. A model picked also translates the Library's
  Discover descriptions while reading or the tidy is on
  (`translateModel`, [library.md](library.md)). A reasoning level picked (`State.Effort`,
  `SetEffort`) is fitted to the model's levels and sent as thinking
  (`gateway.WithSideEffortIn`), with room above the 4096-token reply only
  where a thinking budget reaches the model: Messages (`budget_tokens`)
  and Gemini (`thinkingConfig`). On Chat and Responses only the level
  survives, and glm-5.4 filled any room it was given (#8874);
  Max, which a budget can't tell from xhigh, is named in
  `output_config.effort` beside it, so a Codex model that takes max gets
  max and the call is listed at max (`levelBeside`,
  `TestSideMaxReachesCodex`); a Claude before adaptive thinking gets the
  budget alone.
  Default (or None) turns thinking off in the form the provider's API
  takes (`gateway.WithSideOff`): `thinking` disabled on Messages, Gemini's
  off level, `none` or `minimal` on Chat and Responses where the model
  has one, and no reasoning field at all where it hasn't. Before, a model
  without none was asked its lowest level, and glm-5.4 on Zhipu, which
  that level doesn't bound, spent every tidy reply thinking (#8874). A
  model that refuses off, or thinks anyway until its reply is cut with
  nothing said, is remembered per provider and model for the process
  (`SideOffFailed`, beside the gateway's own `offRefused`) and asked at
  its least level with room (`gateway.WithSideLeast`), now and from then
  on: WorkBuddy's deepseek-v4.1-flash thinks whatever it is sent and
  answers only with room (#6731).
  A reply cut with nothing said at a picked level is asked once more
  with thinking off, at 4096 and temperature 0, unless the model is
  remembered as unable to go without. Nobody else is asked it at the
  picked level first: the gateway goes to no other key, account or group
  member for that cut (`gateway.CutAskedLower`), since each spent a whole
  reply limit on reasoning too, a paid fallback's included. Once the ask
  with thinking off answered, the later requests of the same reading or
  tidy begin there (`memdistill.WithRound`, `Lower`, `Lowered`); the next
  reading or tidy begins at the picked level again (JJasonSun, #11807;
  `TestSideCallCutAsksNoOtherMember`, `TestSideCallRoundStaysLowered`,
  `TestRoundIsOneReadingOrTidy`). Each try waits `sideWait` (120s)
  for the vendor (`gateway.SideDeadline`); a try that runs out counts as
  cut at a picked level, and fails the call, naming the wait, with
  thinking off (slowness is not taken as thinking). Run, the nightly tidy
  and the Library's translation (`completeAs`) all use it
  (`TestEffortPicked`, `TestDreamDefaultReasoningThroughGateway`,
  `TestSideCallDefaultIsOffOnChat`, `TestSideCallDefaultIsOffOnMessages`,
  `TestSideCallCutAskedAgainWithThinkingOff`,
  `TestSideCallOffThatThinksIsRemembered`,
  `TestSideCallOffRefusedIsRemembered`,
  `TestSideCallChatNoneRefusedIsRemembered`, `TestSideCallWaitIsBounded`).
  The nightly tidy's requests name how large a reply their memories need
  (`memdistill.ReplyRoom`, under Dreaming), and every try but the last
  one, thinking off after a picked level, has at least that
  (`gateway.WithSideRoom`), held to the model's known output (`SideRoom`)
  and with as much longer to answer (`sideWaitFor`, 281s for 19200). A
  provider that turns the larger limit away with no figure is asked at
  the usual one (`SideRoomRefused`), and a model that spent it at a
  picked level and then answered with thinking off isn't given it at a
  picked level again in that process (`SideRoomSpent`,
  `TestTidyRoomSpentAtALevelIsRemembered`). The other calls ask what they
  did.
  An artifact page's sample (`WithSideEffort`) keeps its room on every
  API, as it has no second try; Image recognition and the searcher keep
  their own levels (`askVisionWith`, `searchEffort`).
- Each proposal is saved as an inferred candidate (To review) with its
  conversation as the source and the quote it rests on; at most 5 per
  conversation. A proposal whose quote isn't in what the user wrote
  (letters and digits compared, `bare`) is dropped: on real
  conversations those were the assistant's own instructions said back. A text the user deleted or archived is never proposed
  again (`memory.Dismissed`, `TestDeletedNotProposedAgain`). The
  instructions ask to keep the user's hedging ("for now", "maybe", "I
  think") instead of making a firm rule of a tentative remark.
- What the user allowed for one time alone is not how they want it always
  (#10451): "仅这次允许发出样稿，以后每次发送仍需我确认" gave the quote
  "允许发出样稿", their own words, and a memory that they let drafts go
  out. Two of those from two projects confirmed each other into use. So
  `said` sets apart the clauses that say they hold once (`onceIn`:
  仅这次, 仅此一次, 下不为例, "just this once", "only this time"; a
  marker standing alone is about the clause before it in its sentence,
  the next when it opens it, or the sentence before when it is one of
  its own), and a proposal whose quote is only
  there is dropped (`words.onceOnly`), so it is no source for a
  confirmation either. "这次" alone is no such marker, nor is
  "不仅这次", and a quote the user also wrote outside the clause, or that
  runs past it, is kept (`TestOneTimePermissionIsNotKept`,
  `TestTwoOneTimePermissionsAreNoStandingOne`). A one-time wish worded
  otherwise is left to the instructions, which ask for the same.
- A turn a program wrote is not the user's (#9006, ApocalypseYun:
  automation platforms' prompts became the user's profile and global
  facts). The agent's own file says what wrote each user turn
  (`sessions.Part.By`, `internal/sessions/speaker.go`), and only where
  it says so: Claude Code's `turnOrigin` (`human` a person; `scheduled`,
  `peer`, `task_notification`, `auto_continuation`, `host_synthetic`,
  `system` a program), its `origin.kind`, `promptSource: system`, and,
  for `sdk` turns and lines older than `turnOrigin`, its `entrypoint`
  (`sdk-cli`, which `claude -p` writes, `mcp` and
  `claude-code-github-action` a program; `cli`, the desktop app and
  `sdk-ts`/`sdk-py` a person, as SDK apps such as Zed's external agent
  start Claude Code as `sdk-ts`); Codex's `session_meta` `source`
  (`exec`, `mcp` and a subagent a program, `cli` and `vscode` a person)
  and `originator: codex_exec`. Every other agent's turns are read as a
  person's, as before (`TestClaudeTurnsSayWhoWroteThem`,
  `TestCodexTurnsSayWhoWroteThem`). `transcript` labels a program's turn
  `Operator:`, and the instructions say an operator's turns never show
  who the user is, their preferences or rules. A proposal whose quote is
  only in a program's turns (`words.whose`; the user's words win where
  both wrote them) is kept only as a fact, reference, procedure or
  episode, always in the session's project, and dropped with no project;
  its source records what wrote it (`Source.By`) and memory tags it
  `automated` while every source of it is a program's (`memory.Driven`,
  `tagDriven`). Promotion never suggests such a memory for everywhere
  (`TestProgramTurnsAreTheOperators`,
  `TestProgramWithoutProjectKeepsNothing`, `TestDrivenNotSuggestedGlobal`).
- Memories from before #9006 are marked once, distilling on or off, by
  the magpie serving the gateway (`memdistill.Mark`, `State.Marked`):
  for each inferred memory from a Claude Code or Codex session among the
  latest 5000 on this computer, the session is read again and a source
  whose quote is in a program's turn and in none of the user's, or with
  no quote found in a session where no user wrote, gets `By`; a memory
  every source of which is a program's is tagged `automated`
  (`memory.MarkDriven`). Nothing is moved, archived or deleted, and
  `Updated` is left as it was: the user searches `automated` in the
  Memory tab and archives what they don't want (Select, then select
  all). A memory saved by an agent or the user, a claude-mem import, a
  session not found here or one of another agent is left as it is
  (`TestMarkOldMemories`, `TestMarkDriven`).
- A second conversation confirms (#8712, ApocalypseYun on X: every
  finding waited for the user's hand). The memories shown to the model as
  already known are the ones in use only (`known`); a candidate isn't
  shown, so another conversation that says the same proposes it again.
  `memory.Save` merges a distilled proposal into the waiting candidate of
  the same scope and `norm` text, adding its conversation as a source,
  and once it is `confirmed` the candidate is in use, still inferred:
  `memory.Confirms` (2) distinct conversations (agent and session) said
  it in words the user wrote (a source with `By`, a program's words,
  confirms nothing), and for a global memory those conversations are in
  as many projects (`Source.Project`, the session's `ProjectOf` key
  recorded as it is read; a source from before has none). A global
  memory is given to every agent everywhere, while the quote only has to
  be some words of the user's: text planted in one repository and said
  back in two of its conversations would otherwise be in use
  everywhere. A project's memory needs two of its conversations. The same
  conversation read again adds no source and confirms nothing
  (`fromSession`); a dismissed text or one set aside stays out however
  many conversations say it (`TestSecondConversationConfirms`,
  `TestConfirmsNeedTheUsersWordsAndTwoProjects`,
  `TestSecondConversationPutsItInUse`). The nightly tidy keeps
  candidates out of a merge with a memory in use (`Tidy`,
  `TestTidyKeepsCandidatesOutOfMergesInUse`): the merged text is the
  model's and would be in use, and the model is shown the candidate's
  own words. Before, candidates were shown as
  known, so they were never proposed again.
- Keep what is learned at once (`State.Keep`, `SetKeep`, off by default):
  under the memory card's Advanced (`lib-memmore`, shown while
  conversations are read or the summary is on, open while Keep is on),
  what is found is saved in use at once, still inferred, so the tidy and
  retention treat it as before; after a read made with it on
  (`State.Kept`), the row says "{k} new in use"
  (`TestKeepPutsWhatIsFoundInUse`, `TestDistillKeepRoute`,
  `library-memory-keep.test.cjs`). Switching it on leaves the candidates
  already waiting where they are.
- Upgrading: candidates from before stay To review. One is in use the
  next time a conversation proposes it again, when its sources (the old
  ones too) then span two conversations; with Keep on, the first
  re-proposal puts it in use (`Save` makes a candidate active when an
  active save of it comes).
- A failed request stops the run, records the error for the row, and
  leaves the conversation to be read again next time
  (`TestFailureAndCap`).
- Routes: `GET /api/memory/distill`, `POST /api/memory/distill`
  `{on, model, effort?, days?, keep?}` (switching on, a new model, or a
  longer range reads at once; keep reads nothing; a bad level or range is
  a 400, `TestDistillRangeAndEffortRoutes`, `TestDistillKeepRoute`) and
  `POST /api/memory/distill/run`. Only the magpie serving the gateway offers
  Read now and Tidy now (`canRunHere`): another one (the app beside
  `magpie serve`, `magpie web` beside the app) says "Run by the magpie
  serving the gateway" in their place, saves the settings without reading
  at once, and answers both run routes 409 before starting anything or
  writing the last run (`TestManualMemoryRunsRequireGateway`, #8204).
  The row polls every 2s while a run
  goes and reloads the memories when it ends. Search by meaning's row
  polls the same way while the model downloads or memories wait to be
  read. A poll that reads nothing new draws nothing; one that does
  redraws its own row only (`redrawRow`), and the whole tab only when the
  memories changed. A render keeps an editor that was open (`.lib-detail`
  with the same `data-detail`) from playing its entrance again
  (Nietzsche_Li on X: the open memory jittered every 2s;
  `library-memory-steady.test.cjs`).

### Dreaming

The nightly tidy (`internal/memdistill/dream.go`, `internal/memory/tidy.go`):
a model is shown each scope's memories and names the ones that say the
same thing, merged into one, and the ones no longer true, set aside. It is
off until switched on under Memory → Tidy up every night.

- Due once a day from 03:00 local (`DreamHour`), never before the first
  03:00 after it was switched on (`Dreams`, `TestDreamsOnceANight`). `Keep`
  runs it after the hourly distill run, reading conversations on or off
  (`TestKeepTidiesWithReadingOff`); Tidy now runs it at once. It
  shares distillation's model, run lock and `distill.json`.
- What is sent: the code finds what may say the same thing and the
  model judges only that (#8815, ApocalypseYun). Before, each scope went
  in windows of 120 in kind order, untouched imports in a separate sweep
  by id, so two memories in different windows were never compared, and
  every window was a request (25–36k thinking tokens) whether it held a
  duplicate or not. Now `memory.Alike` ([alike.go](../../internal/memory/alike.go))
  puts each scope's active and candidate memories in groups, joining the
  strongest pairs first, none past `MaxGroup` (20):
  - vectors `dupNear` (cosine 0.75) or nearer, when search by meaning is
    on, read only from what `vectors.bin` already holds (`memory.Vectors`,
    memembed's `stored`): no embedding is made for it. Pairs are compared
    by a 128-bit SimHash first and the cosine only under 45 bits apart;
    past `vecPairs` pairs each is compared with the newest only;
  - words: `dupShare` (Jaccard 0.5) of their words, each with 4 or more,
    by prefix filtering as `alikeOf`;
  - a conversation's memories one after another (same agent and session
    in `sources`).

  A group of two or more is shown when it is new or changed (its key,
  `groupKey`, is its ids with when each last changed) or was last shown
  30 days ago (`again`); a memory alone, only for stale, once it was
  written or last shown 30 days ago, the longest unseen first. Groups go
  up to 120 (`perAsk`) memories a request, never split, groups first, and
  at most 20 requests a night (`nightAsks`, or `sweepChunks` in
  `distill.json`); what is left is due the next night
  (`TestDreamCapsANightAndGoesOn`). When each group was last shown is in
  `distill.json`'s `tidied`, written only when the tidy went through, and
  a reply with no answer in it (cut short) marks nothing, so its groups
  are shown again (`TestDreamCutReplyShownAgain`). A scope with fewer than
  two memories or only fixed ones, and a group of fixed ones only, are
  never shown; a library with nothing alike, written in the last month,
  makes no request (`TestDreamNothingAlikeAsksNothing`). Two alike 126
  apart are merged in one request of two (`TestDreamComparesAcrossWindows`,
  red on the old windows). A request lists its groups, a blank line
  between them, each line `nN | kind | date | used N× | [fixed |] text — why`,
  numbered on across groups. Ids are replaced by the short names, and a
  name not shown is ignored. The prompt names neither magpie nor the
  vendor. Grouping a 4,667-memory scope with every vector takes ~0.2s on
  mote, 44,760 ~11s with words drawn evenly (prefix filtering's worst
  case; `TestAlikeLargeScope`). The cost is the new and changed groups
  plus a thirtieth of the memories alone a night, where it was the whole
  library.
- What the user wrote or pinned (`memory.Fixed`) is never rewritten or
  set aside. Merged with others, it is the one kept and the others go into
  it; two fixed ones are never merged (`TestTidyNeverChangesTheUsers`).
  A merge across scopes or of a memory no longer in use isn't done.
- A merge makes a new inferred memory carrying every member's tags and
  sources, active when any member was. The members are kept, superseded
  by it. A stale memory is archived with the model's reason.
- An inferred candidate left unreviewed for 30 days (`Unreviewed`) is
  archived as well, with no request needed.
- An import the user hasn't changed (`memory.Untouched`: origin imported,
  no `edited`) is grouped and shown as any other memory (#8754; before
  #8754 it was never shown, then it went in a sweep by id of its own).
  An import is not fixed, so it can be merged (its tags and sources kept)
  or set aside (`TestDreamTidiesUntouchedImports`). A 44,760-memory
  import's memories, alone and dated by claude-mem, are due at once: they
  go 2,400 a night (20 requests) until all were shown, then each 30 days
  after it was, ~1,500 (13 requests) a night, as the old sweep's 20.
- Retention (`memory.Prune`, [prune.go](../../internal/memory/prune.go))
  runs on every hourly tick of `Keep`, with distilling and tidying on or
  off. A candidate unchanged for 30 days (`memory.Keep`) is archived; an
  archived or superseded memory unchanged for 30 more is removed. A
  removal is recorded in `removed`, so a sync from a computer that still
  holds it doesn't bring it back, and a distilled one's text is dismissed
  so it isn't proposed again. What the user wrote or pinned
  (`memory.Fixed`) is never archived or removed by it
  (`TestPruneKeepsTheUsersAndTheRecent`), nor is an import an older magpie
  left under To review (`memory.Waiting`, `TestPruneLeavesImportsWaiting`):
  it keeps claude-mem's dates, so it would be archived unseen. Undo keeps
  a merged memory whose member was removed since: it is all that is left
  of it (`TestUntidyKeepsAMergeWhoseMemberWasPruned`).
- The reply limit follows the memories shown, 160 tokens each
  (`replyPerNote`): 19200 for 120. Thinking is spent comparing them and
  counts against it. 120 took gzoldou's MiniMax-M3.1-Flash 15447 tokens at
  `low`, 129 a memory, 14869 of them thinking (#10705), so at 4096, then
  8192, every request was cut and no tidy ever finished
  (`TestTidyOfManyNotesIsAskedOnce`). It isn't the model's maximum:
  glm-5.4 and others think until they are stopped (#8874), and spend all of
  whatever they are given (`TestTidyThatNeverAnswersIsBounded`). Fewer
  memories a request would need less, but more requests of the 20 a night,
  and nobody has measured that the thinking shrinks with them. That one
  measurement is all the figure stands on. Around it, not measured: a tidy
  of few memories has 8192 (`leastReply`), and memories longer than those
  were (400 bytes each, `usualNote`) count by their text, so fewer go in a
  request and none has more than 19200
  (`TestDreamReplyRoomFollowsTheNotes`).
- A request cut with nothing said, or out of time (`Cut`), is left for the
  next night and the rest go on; what they answered stands
  (`TestDreamCutLeavesTheRest`). A second one ends the night's asking. When
  nothing was answered, the error is kept to show and the nightly tidy is
  left for a night, then 2, 4 and 7 while it ends so again
  (`State.DreamCut`, in distill.json;
  `TestDreamCutIsLeftLongerEachTime`): before, it was asked again every
  hour, and cut every hour. It starts again from a night with another
  model or level, when over half of the memories it would show are others,
  or after Tidy now (`TestDreamCutStartsAgain`). The page then says the
  model ran out of room or time, in place of the error (`DreamSpent`).
- A request that fails any other way (a 429, an outage) changes nothing,
  is kept to show and is tried on the next hourly tick
  (`TestDreamFailureChangesNothing`). It doesn't make the wait after a cut
  one longer (`TestDreamFailureDoesNotLengthenTheWait`).
- What the last tidy did is kept in `distill.json` (`changes`). Undo puts
  it back once (`Untidy`), leaving what the user changed since: a memory
  they brought back or archived, or a merged one they edited
  (`TestUntidyKeepsWhatTheUserChanged`).
- Routes: `POST /api/memory/dream` `{on}`, `POST /api/memory/dream/run`
  and `POST /api/memory/dream/undo`; `GET /api/memory/distill` carries
  `dreaming`.

### Search by meaning

[internal/memembed](../../internal/memembed/memembed.go) ranks a search by
what it means as well as by its words, so "什么时候上线" finds "Releases go
out on Tuesdays". It is off until switched on under Memory → Search by
meaning, since it downloads a model (~135 MB).

- The model is paraphrase-multilingual-MiniLM-L12-v2, Xenova's int8 ONNX
  at a pinned revision, fetched from Hugging Face with each file's size
  and sha256 checked (`pii.Fetch`) into
  `<cache>/paraphrase-multilingual-MiniLM-L12-v2/<rev>`. It
  runs in Go on the PII guard's BERT code (`guard.LoadEmbedder`); nothing
  leaves the computer. Its vectors match ONNX Runtime's to cosine 0.995
  and are no further from fp32 than ONNX Runtime's own
  (`TestEmbedderMatchesONNXRuntime`). A search and a memory are read the
  same way, with no prefix. multilingual-e5-small was tried first: its
  cosines sat in 0.78 to 0.89 for everything, and a Chinese search ranked
  Chinese memories over the English one it meant.
- Switched off, the model folder is deleted (`Set`). The switch is
  `memory-semantic.json` in the config folder; one that can't be read is
  off (`TestNotThereIsWords`).
- What is read: each active or candidate memory's text and why, as an
  one text, keyed by its sha256 in `vectors.bin` beside the model, once,
  and again when its text changes; vectors of texts gone are dropped
  (`TestIndexReadsOnce`). A magpie reads `vectors.bin` again when
  another has written it since (`vectors`, by the file's identity, size
  and time), keeping what it read and hasn't written; before, it was read
  once a process, so magpie serve --web didn't see what the app beside it
  read until it restarted (#6113, `TestAnotherMagpiesVectorsRead`).
  `Keep` reads them in every backend (`keepMemory`, as distilling's
  above) each minute and
  on a nudge (`Poke`); a search reads up to 16 missing ones itself, and
  with none read yet it is by words while Keep reads. The model is let go
  after 10 minutes unused.
- Ranking (`memory.Semantic`, `fuse` in
  [search.go](../../internal/memory/search.go)): the memories whose
  cosine with the query passes `Near` (0.30) and is within `Within` (0.15)
  of the best are fused with the word hits by reciprocal rank (`rrfK` 20),
  pinned ×1.2 and non-global ×1.1. Calibrated on 97 real memories and 16
  queries, half in Chinese for English memories: the one sought scored a
  median 0.47, the rest a median 0.16; 12 of 16 found with ~4 others each
  (`TestSearchFindsByMeaning`).
- Every search goes through it: the MCP server's `memory_search` and the
  Memory tab, which asks `POST /api/memory/rank` `{q, status}` (ids, best
  first, not noted as used; null while off) and lists what it ranked
  first, then what holds the words. `GET`/`POST /api/memory/semantic`
  `{on}` give the row its state: the download's progress, the memories
  read, and why either failed.

### Activity counts

The Memory tab shows how memory is made, recalled, updated and cleaned
(the owner, 11-25), from counts kept in
[stats.go](../../internal/memory/stats.go): `memory-stats.json` beside the
memory folder, this computer's own (never in a backup or sync), counts
only and never a memory's text (`TestStatsBackfillAndNoText`), a day a
key for 400 days (`keepDays`). `change` counts what a write did once it is
written (`count(f.counts)`); a count that can't be written is let go, and
a file that can't be read is never written over
(`TestStatsUnreadableIsLeftAlone`).
The year in review reads only retained days from the first recorded date
onward with [ActivityBetween](../../internal/memory/year.go). It reports
unreadable counters separately and never reconstructs recalls or saves
from surviving entries (`TestActivityBetween`).

- Created, by origin: a memory added. The same text saved again is an
  update, and a tidy merge's memory is the merge, not a new one.
- Updated: text, kind, scope, why, tags or pin changed; the same text
  saved again; a tidy merge or a promotion, once each. A status change
  alone isn't one.
- Cleaned, by who (`you`, `agent`, `tidy`, `expiry`): a memory in use or
  to review becoming archived, superseded or deleted. Deleting one already
  set aside isn't counted again (`TestStatsCountEachChange`,
  `TestStatsCountTidyAndExpiry`).
- Searches, Found, Recalled: an agent's `Search` with words, the ones that
  returned something, and the memories returned. The tab's own search
  (`Rank`) and a listing aren't counted.

`Stats(n)` gives the last n local days, today last, with `since` (the
first day counted) and the memories in use and to review now. A day before
`since` has no counts; its Created is taken from the memory files' own
dates (`backfilled`).

The tab's four tiles ([memstats.js](../../internal/gui/assets/plugins/library/memstats.js),
imported when the Memory tab first draws) over 7 or 30 days:

| Tile | Value |
| --- | --- |
| Creation rate | memories made ÷ days, each day's own made |
| Recall rate | agent searches that found something ÷ agent searches |
| Update rate | updates ÷ days counted, a day's average (updates are changes, one memory changed often counted each time, so no count of memories is their whole) |
| Cleanup rate | memories cleaned ÷ (in use and to review now + cleaned), the memories in use or to review in these days, so never over 100% |

A tile picked opens its daily chart, the day's numbers on hover or the
arrow keys. A count's 0 is a value: what was made counts every day (a day
before `since` that no file names made 0), and updates and cleanups every
day from `since` on. Only a day with nothing to count has no value: an
update or cleanup before `since`, or a recall day with no search ("No
searches", never 0%). With a chart open, two icons beside the period draw
it as columns or as a line (the owner, 11-25), kept in `localStorage`
`magpie.memStatsChart` like Usage's `magpie.ledChart`. The line is
straight from day to day, so it never passes a day's value, with a 0 on
the baseline; it breaks only where a day has no value, as the columns
draw nothing there, and a day alone between two breaks is a dot, with no
connector or wash across a break. Today counts as it stands, so a count's
line ends on today's value, 0 included. The sparklines stay columns
either way: most of their days are 0 or empty, which a line of 7 points
draws as noise, and columns keep today's accent apart. Tested by
`library-memory-stats.test.cjs`.

### Backups and sync

Memory goes to another computer in a backup file (the scheduled backups
too) and in sync (WebDAV, S3, GitHub), merged memory by memory, never one
computer's memory over the other's.
[sync.go](../../internal/memory/sync.go) owns it.

- What goes (`memory.Bundle`, `Collect`): the memories in every state, the
  projects, the dismissed texts (not `dismissedScoped`), the suggestions
  turned down and
  the deletions. The digest published into the agents' instructions and the
  vectors (memembed) are this computer's own and are made again after a
  change. Memory that can't be read stops the backup or sync instead
  of going as no memory (`TestCollectUnreadableIsAnError`,
  `TestCollectStopsOnUnreadableMemory`).
- Merging (`Combine`, the same either way round): of two copies of one
  memory, the one changed later stays, unless that change wasn't the user's
  (`Edited` is when the user last changed it) and the other copy is pinned
  or the user's while it isn't: an agent's forget or a tidy on one computer
  never undoes a pin made on another (`TestSyncMachineChangeNeverOverUsersOwn`).
  `Used` and `Uses` are the most of both, the days reinforced are both
  copies' days, and the larger `Prior` stays; none of them changes `Hash`,
  so a search is no change to push (`TestSyncKeepsMostUses`,
  `TestSyncKeepsReinforcedDays`).
- Deleting: `Remove`, and Untidy's delete of a merged memory, note the id
  in `removed` for 180 days (`keepRemoved`), so a computer that still has
  it doesn't bring it back; a copy changed after the deletion stays
  (`TestSyncDeletionStaysDeleted`, `TestSyncEditAfterDeletionKeepsIt`).
- Switches: sync's **Memory** tick (`davsync.Config.Memory`, on unless
  turned off, since a sync file is always sealed with a passphrase), and
  Export's **With memory** and Import's **Bring in memory too**, both on.
  A computer with the tick off sends none and takes none, and leaves the
  server's copy as it was (`TestSyncMemory`, `TestBackupMergesMemory`).
- After a sync or restore changes memory, `library.PublishMemory` writes the
  digests again.

### Promotion

Memory suggests making more of what it holds
([promote.go](../../internal/memory/promote.go)). The suggestions sit
over the In use list, unsearched and not narrowed to a scope
(`memSuggestions` in the library plugin's client.js), and come with
`GET /api/memory` (`suggestions`).

- To hold everywhere (`ToGlobal`): active project memories that say the
  same in two or more projects. The same means the same text (`norm`), or
  at least 60% of their words in common with six words or more on each
  side (`sameWords`); two short texts sharing words are as often two
  facts. A memory whose sources' folders (`Source.Dir`, by the projects'
  roots) are in two projects counts for both. Taken (`Promote`,
  `POST /api/memory/promote`), the one kept first (the user's own or
  pinned, the most used, the latest) becomes global and the others are
  superseded by it, their tags, sources and uses carried over; a global
  memory with the same text already is the one kept. It is the user's
  change, so a sync keeps it (`TestPromoteKeepsTheUsersOwn`,
  `TestPromoteIntoTheGlobalOne`, `TestSuggestGlobalAcrossProjects`,
  `TestSuggestGlobalBySourceFolder`). Only pairs that share one of each
  side's rarest words (`prefixLen` of them) are compared, which finds
  every pair `sameWords` would: every pair compared took minutes on
  each read of the tab with 18,750 imported memories in use
  (`TestSuggestJoinsWhatEveryPairWould`). The groups are kept until a
  project memory in use changes (`alikeMemo`).
- To be a skill (`ToSkill`): an active procedure that searches returned
  five times or more (`skillUses`). Taken (`library.MemorySkill`,
  `POST /api/memory/skill`), it becomes a skill of the library's own: a
  SKILL.md with the first line as its description, named from its first
  words (from its id when it has fewer than two Latin words), given to the
  agents ticked for instructions, or to every agent with skills when none
  is. The memory is archived then, noted with the skill's name
  (`MadeSkill`), so it isn't in the digest beside the skill
  (`TestMemorySkill`, `TestSuggestSkillAndDecline`).
- Turned down (`Decline`, `POST /api/memory/decline`): the key goes in
  `declined` (the last 500), which goes with sync, so it isn't suggested
  on another computer either. A global suggestion's key is its memories'
  ids, so another project joining it is a new suggestion.

### Import from claude-mem

claude-mem (the Claude Code memory plugin, github.com/thedotmack/claude-mem)
keeps its memories in one SQLite database, `claude-mem.db`, in its data
folder: `CLAUDE_MEM_DATA_DIR`, else the one `~/.claude-mem/settings.json`
names (at its root, or under `env` when `env` holds its keys), else
`~/.claude-mem` ([internal/claudemem](../../internal/claudemem/claudemem.go),
`TestDirIsClaudeMems`). The Memory tab imports them (ApocalypseYun, #8642):

- Read only: nothing in claude-mem's folder is written or added. A
  read-only SQLite connection still makes a WAL database's `-wal` and
  `-shm`, so with no WAL (claude-mem stopped) it is opened `immutable`;
  with a WAL and its index (claude-mem running) read-only, through the
  index as any reader of it; with a WAL and no index (stopped mid-write)
  the database and WAL are copied to a temp folder and the copy is read.
  It is read again when that changed while it was read
  (`TestReadLeavesTheStoreAsItWas`).
- Columns came in over claude-mem's migrations, so each is read only when
  its table has it: rows from before v21 hold `text`, later ones `title`,
  `subtitle`, `narrative` and `facts` (`TestMemoriesOfAnOldStore`,
  `TestMemoriesOfACurrentStore`). Rows of a session in
  `deleted_memory_sessions` are left out.
- Each observation and session summary is one memory, origin imported,
  in use (active): the user picked the store and clicked Import, so it
  is their call, not one per memory (18,750 of them waited under To
  review for ApocalypseYun on X). Its text is its title, then its
  narrative (else its facts, else its subtitle), cut at `MaxText`; a
  summary's request, learned, completed and notes. Its kind follows the observation's type: decision, bugfix,
  feature, change and refactor are episodes (what was decided or done,
  the tab's "Decision"), the rest facts. Tags are `claude-mem` and the
  type (`summary` for a summary). It keeps claude-mem's time as created
  and updated.
- Its project is the repository of the folder its sessions ran in
  (`sdk_sessions.cwd`, newest first, `memory.ProjectOf`), else the one
  project magpie knows by that name, else it holds everywhere with the
  project's name as a tag. `merged_into_project` wins over `project`.
- Its id is made from the row (table, project, time) and its text, so the
  same row imported again is the same memory. `memory.Import` adds only
  what isn't here: not an id here or deleted (`removed`), not a text
  already in its scope in any state, not one repeated in the import, not
  one whose file is broken (`TestImportAddsOnlyWhatIsNew`). It adds 500
  at a time, each a change of its own, so a search waits for one chunk
  and not the whole import; one cut off is finished by importing again
  (`TestImportInChunks`). A change's files are written as one
  `edit.Batch`, which reaps stale temp files once per folder at the end:
  reaping after each file listed the folder each time, and 18,000
  memories took 3m26s on mica, 1m08s after (`TestImportReapsStaleTemps`).
- What an import from cab9c8ae2 on left To review (`memory.Waiting`) is
  put in use when a backend starts (`memory.KeepImports` in
  `keepMemory`), 500 at a time like an import, as magpie and not the
  user, so it stays untouched for the tidy and keeps its dates
  (`TestKeepImports`, `TestWebBackendKeepsMemory`). A computer still on
  an older magpie can sync one back To review (the same `updated`, and
  the tie goes to it); the next start puts it in use again.
- A database that can't be read is an error, never "nothing to import";
  no database is nothing (`TestUnreadableStoreIsAnError`).

| Route | Does |
| --- | --- |
| `GET /api/memory/claudemem` | `{found, new, error?}`: how many `Import` would add; `error` when it couldn't be told |
| `POST /api/memory/claudemem` | imports them; the memory view with `imported` |

The tab's memory card shows a claude-mem row while some aren't here yet
(or why it couldn't read them). Import says Importing… until it is done,
then opens In use on what came in (`claudeMemRow`, `TestClaudeMemImportRoutes`,
`library-memory-claudemem.test.cjs`).

## Verification

```sh
mote-run go test ./internal/memory ./internal/backup ./internal/davsync ./internal/memdistill ./internal/memembed ./internal/library ./internal/claudemem ./internal/edit ./internal/steady
mote-run sh -c 'MAGPIE_EMBED_DIR=$HOME/models/pml go test -run Embedder ./internal/pii/guard'
mote-run go test -run 'Distill|Dream|MemoryStats|ClaudeMem' ./internal/gui
mote-run go test -tags nogui -run 'MemoryMCP|OwnMCP' ./internal/gateway
mote-run go test ./internal/browsermcp ./internal/cli
mote-run node --test internal/gui/tests/library-memory.test.cjs internal/gui/tests/library-memory-select.test.cjs internal/gui/tests/library-memory-suggest.test.cjs internal/gui/tests/library-memory-stats.test.cjs internal/gui/tests/library-memory-claudemem.test.cjs internal/gui/tests/library-memory-keep.test.cjs
```
