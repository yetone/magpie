# Code standards

These rules come from what PR reviews keep asking for. A reviewer checks
each one, and a PR that doesn't meet one gets a comment saying which. How to
describe and review a change to a subsystem is in the
[subsystem references](subsystems/README.md).

## What a change contains

| Rule | What a reviewer looks at |
| --- | --- |
| A change does only what its goal needs. | Every change in behavior has a reason. Unrelated refactors, extra features and policy changes go in a PR of their own. |
| A fix covers exactly the cases it means to. | Which cases change, and which neighboring ones stay the same. Different errors are not handled as one. |
| A change holds on the whole path. | Follow it from the user's input to the end result, through the callers, the state it changes and the side effects. One correct function doesn't make the whole operation correct. For example, an agent's model picks are saved under one id and read under another (#926). An update button doesn't update the binary that actually runs (#930). |
| A restriction covers every route that reaches what it guards. | List each way to the guarded thing and hold each one: every endpoint and second model a request can name, every entry a tool is allowed by, and what an allowed tool can grant. 46f03154 (#882) held keys to some models, and count_tokens and System One's decision model weren't covered until d7a8ddc8. On 11-13 db9a5ec7c asked Claude Code's advisor model past the key's models list (0b38eb21c, 23 minutes later). On 01-01 efdc7a5ff2 said a comment's agent may not delete or share pages, while its allow list still began with `mcp__magpie-artifacts`, which Claude Code takes as every tool of that server, and Antigravity's with `mcp(magpie-artifacts/*)`; both came from before it, and 6b283576bf (v0.1.8218, Urgent) named the tools 9 minutes later. The publish it left allowed can still declare capabilities the page never had (#12166). |
| A security gap a doc names is an open bug. | A sentence in a doc, a comment or a workflow that says what a guard lets through is a bug report: reproduce it, fix it, or file an issue in the same commit. A secret it says is exposed is revoked at the vendor that hour, and the commit says so; removing the job doesn't take it back. On 10-10 docs/subsystems/gateway-routing.md said there was no `Host` check, and a DNS-rebound page got 200 on /v1/chat/completions without a key until c431225a. On 12-30 ui-preview.yml said its job held the DeepSeek key and ran any PR's code; 1,161 runs from 105 forks had finished when 04b955eecb removed it. On 01-02 bbd110b361 wrote in docs/subsystems/artifacts.md that a comment's agent handing its work to a running service isn't told apart from it, and filed nothing (#12172). |
| A fix reaches every sibling of the bug. | Grep for the same pattern: every agent, subcommand, guard of the same shape and caller of a changed predicate gets the fix in the same change. That includes the other branches of the same operation and the other messages that name the same endpoint or rule. On 2026-10-05 six fixes needed a second release because they covered only the case in the report. On 10-06 #933's Codex models followed an hour after its sign-in. On 10-07 cd8d64a9 (#1059) offered sub2api's balance URL in one hint, while the error shown after a failed balance read still names only new-api's. Pi's whole-file move of mcp.json had no backup until d40fee80 (#1097), though the merge branch beside it already had one. |
| A change re-derives everything built on what it changes. | When a change alters a formula, a list, a layout breakpoint or the timing of an async step, find every caller, saved copy and test that assumed the old meaning, and run it. 12cba74a kept Zed's old clamp under a new max_tokens. 5d871723 (#860) moved the Requests page's columns to 1150px, and click-scroll was red on main for most of 10-07 (82a36a35). ee2588c2 added an immediate re-read, and the test's assertion about the state in between became a race on Linux CI (3e38bd76). |
| A failed read, parse or hash means "unknown". | It never means "empty", "none" or "equal". Keep what was read before, copy a file that doesn't parse aside before writing over it, and fix the shared reader rather than writing a strict one beside it. A list that guards access (an allow list, a key limit) fails closed when its file can't be read. Test with the file unreadable. readLogins wrote a parse error back as "no accounts" (b363327d), and agent/stash.go had the same bug two days later (270b5257). On 10-12 7a9490638's IP allow list read an unreadable settings.json as an empty list and let every address in (7d9382db2). On 10-13 #2017's patch read an unreadable codex-autoreset.json as "no reset spent" (e297a8ab2). |
| Another app's values come from that app. | When magpie writes another app's file or speaks for it, take each field's type and value from that app's own data, binary, merge code or docs, not only its field names. 84554e57 wrote updatedAt in milliseconds and hung Claude Desktop's skills page (#863). #966 guessed Codex's limit_reached, which #996 undid after reading ChatGPT.app. On 10-13 accc8c090 copied Claude Code's OAuth client names but sent its own redirect_uri (127.0.0.1, where Claude Code sends localhost); e0ecf0161 read the binary and fixed it. |
| Nothing that can block runs under a lock its reader needs. | Never send on a channel or call anything that can block while holding a lock the receiver takes first. Set shared state before the handoff that lets another goroutine look at it, and a struct copied by value that holds a map is not a copy. A fake server's handler runs on many goroutines: guard what it records with a lock, and count only the calls the test makes, since background reads reach it too. A change that starts a goroutine or timer runs `-race` before it is pushed. 85fd35ab hung macOS -race CI (4fb8e887). 01e66e0f's marshal wrote into a shared map (15afd988). On 10-11 7cba316b9's turn-done timer read fields on its own goroutine and went red under -race (a2afc1828). On 10-13 TestKeptLoginStandsAtItsPlace's fake Codex appended from two goroutines (a75de4c21). |
| magpie's default never overrides a value the user set. | Before writing a key, list everywhere the agent or magpie reads that setting from, and test with a user-set value present. A migration that rewrites a setting names the users who set it themselves, and leaves their value alone or says in the release why not. CLAUDE_CODE_AUTO_COMPACT_WINDOW overrode the user's own autoCompactWindow for ~150 releases (602d4ec6). On 10-10 four fixes (603dc0c4, 5aca7d09, c65d9fb4, d9bf7c1c) each started without a test holding a user-set value. On 10-17 5a2414acd turned every unmarked Essentials preset into All, including one a user picked with `magpie plugin preset essentials` (#2749). |
| A size budget is met, not raised. | A change that reaches a budget (app.js, the core scripts) moves something out first: to a plugin page, a lazily loaded file like `updatesource.js`, or code it replaces. A raise names what the owner agreed to, not "nothing left to move". Comments are not what gets cut: the budget counts code. After a rebase, run the budget test again at the pushed head. app.js's budget rose four times in 2.5 days to 1,269,000 (85eef5d87, #2710). On 11-12 coreScriptBudget rose four times in one afternoon, 1,089 bytes, with nothing moved out (d96403141, 05cadcafd, 4519eea71, 09e2eef0d). A raise says why in its commit body, never in the budget's own comment: by 11-30 the two constants' comments had grown to 46KB of "+N for …, no page to move it to", one line every raise rewrote (cleared in 1125b77ef). |
| Work on a path every request or poll takes is costed at that rate. | A read, parse or scan added to a request, a poll or an API every page asks is timed on its largest input and kept (memo, fingerprint of what it read) when the input hasn't changed. Put a body scan after the cheap checks that rule it out. 644f4316f read Codex's consumption again on every 15s Sessions poll (019199e0f). b14784c03 ran `failure` over every passing reply, and a 24MB one waited past its client's timeout on CI (7ac20247a, 10-18). On 12-02 #8491's patch re-read every synced day since a typed balance on each /api/providers poll (1cdf1dac0). |
| An edit to a file a cache is keyed by says what it costs. | internal/usage's requests-v1.bin is named by a hash of rowSource's files (the `//go:embed` list in request_disk.go), and log-v1.bin by logSource's. One byte changed in a rowSource file makes every user's next start read every call shard again: on a long history ~14 s of CPU and ~2.6 GB of allocations. Keep the change out of those files when it can live elsewhere (log_index.go and probes.go are logSource only, a cheap re-read; what only asks the rows, the page's queries, sums and pairings, is in request_query.go, which is in neither). When it can't, the commit body says the cache rebuilds, and TestRowSourceKeyMovesOnPurpose's key is set again in the same commit. A change shipped this way stays: putting it back costs every upgrader a second rebuild. e8e3a3eb2 (11-27) reused one Record in usage.go and was put back in v0.1.4971; a610e77382 (12-06) threaded settings through ledger.go and shipped in v0.1.5765 to v0.1.5767; 570cf7fa7c (12-08) unrolled rowChunk's string slots in request_page.go inside a 9,187-line perf commit and shipped in v0.1.5915. None of the three bodies named the rebuild. |
| Checks cover the edges the change touches. | For numbers, check the boundaries. For paths, check each platform (macOS, Linux, Windows). For concurrency, check races and stale state. Pick checks by risk. |

## Tests

| Rule | What a reviewer looks at |
| --- | --- |
| A fix comes with a test that fails without it. | The reviewer puts the old code back and runs the test, and the test must fail. A PR description says what it failed with. A test named for a guarantee goes red when that guarantee is broken by hand: #1318's TestHistoryWriteHoldsNoWaiter passed with the waiter held (#1358). On 10-12 bbe8825c0's memo test passed with its eviction reversed (9dd5917a4), and on 10-13 e21b1dbc1's tests passed with is_error dropped (cc93b566e). |
| A test never reaches the network. | A vendor's page or API is served from httptest, built from bytes saved from the real one. A package comes from a lock file, not a registry's latest. Break the change and watch where the test's requests go. 9755201b opened ChatGPT and hung on its Cloudflare challenge. On 10-11 a library test reached the real GitHub with the icon proxy off (f04792f9). On 10-13 TestPiPackage tested npm's latest pi that minute (f230fa23b), and plugin and cli tests waited 30s on the real models.dev (bde11c778). `testenv.Main` now refuses, and names on stderr, whatever leaves this computer; a package whose TestMain isolates itself calls `testenv.Offline`, and `TestEveryPackageStaysOffTheNetwork` fails for a package that comes without either (#2661). A test that passes only because of the refusal proves nothing: serve the vendor. |
| Tests use real inputs. | Fixtures look like real requests, real serialized output and real files on disk. That includes missing fields, empty values and defaults. |
| Tests check behavior, not implementation. | Assert what the user or caller needs. Formatting changes and internal refactors shouldn't break a test, unless exact bytes are the requirement. |
| A test that fails on `main` is a bug to fix now. | "Fails the same on origin/main" is not a baseline, and neither is "fails under the full run, passes alone". Fix it at its cause, or open an issue naming the cause, in a commit of its own, before shipping on top of it. From 10-05 to 10-07 dozens of commits shipped past red tests. Some were real bugs: a data race (a45b3e09), test order (bfe8bcaf), and click-scroll red since 5d871723 while dcbae2ef, 76d82528 and b2345078 shipped past it. Run `go test -race -count=20 -run X` before calling a Go test a flake. |
| A red's issue is read to its last comment, and a patch on it is taken first. | Before filing, commenting on or shipping past a red, search its test's name and read every comment. "Seen again" is not work on it, and neither is filing it: whoever files a red on main takes it, or names who has it. A patch posted there is reviewed and ported before anyone writes another. #1794 got four "seen again" comments before anyone took it (10-12). #2444 had ump45nose's patch for 22 hours while two sessions commented, until CI went red at f191d6423 (10-17). JoeyWu-tech's #3568 patch, with red-on-old tests, waited three days until 0a7633136's CI went red and 11c427eaa ported it (10-28). #9893 was filed by the review with no owner while ubuntu CI went red at three commits in a row; yishu-ziyu's patch, posted an hour later, was ported in 331d091c52 (12-12). #2562 had ggbdpq's cause and patch from 10-16; #5370 was filed for the same leak in a second test, and 40d3d177c4 and d95b1ebd8a shipped past its five reds as "a system proxy is set". When f42ae8f8d2 took it 76 days later, the read had moved to SystemConfiguration and the patch no longer covered it (12-31). A search just before filing can't see a twin filed in the same minute: list the test's issues again right after filing, close the later one at once, and fetch before a long run. #11993 and #11994 were filed 12 seconds apart for one red, and bd9b04d9b8 landed while the review ran the whole package on its own copy (12-31; 11-14 and 12-30 in LESSONS.md). |
| A check that stays red for a known reason is fixed, or narrowed to what it knows, before it hides a new red. | A guard, suite or publish run that is red for one known cause can't show a second one, so new failures land behind it and the known red grows. old-webkit's "the styles hold up in Safari 15.0" was red from 10-23 (#3403, one `:has(` in app.css) to 12-31, when it listed 48 entries, all in app.css (#7235). It was filed four times (#3403, #7235, #9045, #9554), "still red" was commented three times, and every CSS change in between shipped past it. The plugins repo's publish run has been red since 10-17 on known E404s (plugins#180, plugins#887), so its colour says nothing about a new package. Until the cause is fixed, check what it guards one item at a time (`npm view` per package against registry.npmjs.org; the guard's list diffed against the one in its issue), or hold the check to the known items, listed in its issue, so that anything new goes red. The issue names who decides, when the fix is a call such as dropping a supported system. |
| A check that a value is gone looks past text magpie or the test made up. | A substring check strips placeholders and stand-ins first, or looks for a value no port, id, time, hash or random name can spell (letters only, longer than a few characters). 6c099edd's "ops" was in a placeholder's suffix ({{HOSTNAME_mlopsiy3}}, f0453192, 10-10). On 11-10 a port and then a route_id held TestSearchAPIFailureKeepsNoURL's "4410" (17b9b5b03). On 11-15 TestMoreKinds' "ops" was in the made-up user name zpxopsat (#4345, filed 11-12 as "passes on rerun"); a key found to spell it reproduces the red. On 12-31 TestTheUsersOwnIsRun's "folder" was in its own stand-in's path, under macOS' /var/folders, so it was red on every Mac (#12069): look for a word the test made up where only it can be, not in a line that holds a path. |
| Tests stay out of the real machine. | Run them under a temp HOME with Go's caches pinned (see the snippet in [provider-plugins.md](subsystems/provider-plugins.md)). Never touch a real agent's config or `~/.config/magpie`. An agent's variable goes in `agentenv.Vars`, so the sandbox clears it. |
| Whatever a test starts ends when the test does. | A fake process, a goroutine or an async refresh a test sets going is stopped or waited for before the test returns, or it writes into the next test's folder ("directory not empty") or spins for days. A package that isolates itself in its own `TestMain` instead of `testenv.Run` sets what testenv sets, `testenv.Marker` included. TestClaudeSignInByPaste's fake polled for 2 days (38a0f470). On 10-11 a CLI-identity ask outliving its test broke the next one (#1524): 4ee3a76b fixed it in internal/gateway only, 9c377231 for every package through the marker, which the gateway never set (a349de82). The helper every test goes through (a new HOME, a reset of shared state) stops or waits for what is still out before the next test starts, and before `t.Setenv` gives HOME back: a write that reads HOME when it runs lands outside the test. #6761's plugin host (11-15); on 11-27 fakeReach dropped reach.m under a probe an earlier test left out and panicked internal/agent on CI (5456743b7), and pageHome's chunk write outlived its test (#4390, bcb683af5). |
| A path or rule that differs by OS is tested on each OS. | A test that sets a folder variable (HOME, XDG_*, APPDATA) sets it before anything reads a path from it, gives the sandbox every variable the code reads, and forces the OS switch where the code has one. A change whose paths or rules differ by OS runs on Linux (`wsl-run`) as well as macOS; with the Linux box down, say so and wait for CI's ubuntu job before building on it. ee7a9b24a (10-11) read Grok App's folder from an XDG_DATA_HOME the sandbox didn't set (f38f65030). 8472f8a096 (12-04) took away only the programs of agents that Linux detects by folder (#8993). 32a6edd7ae (12-05) set XDG_CONFIG_HOME after placing files under the folder it moves on Linux (#9038). |
| A change to a GUI file, or to words in magpie's source, runs the guards that read them. | With a file added or changed under `internal/gui/tests` or `internal/gui/assets`, or a word changed in any of magpie's own non-test source (i18n-keys' "a plugin's words are its own" reads Go too), run the source guards CI's cli job runs (the "GUI guards that need no browser" step in test.yml: nav-timeout, page-going, i18n-keys, i18n-en-no-cjk). They take under a second and read every file there, so running only the new file misses them. A page given a short `setDefaultTimeout` gets `setDefaultNavigationTimeout(60000)` too. The cli job was red from this on 11-18 (cf20df721 to 2acc2660e), three times on 12-02, and on 12-09 at cfa7838ad6 until decf35d977, after 257285d337 and be5f4dca76 ran their own routing files only. On 12-11 618218c831 added panel-routing-hover.test.cjs, ran it beside the Routing files and `go test ./internal/gui`, and the cli job was red until 6b8f7e6c6b. internal/gui's TestGUITestPagesLoadWithAMinute is now the guard's twin, so the package an asset change runs catches it. The twin is nav-timeout's only. On 12-31 c5d18c5fb4 changed app.js and ux-safety.test.cjs and ran ux-safety alone. A comment it put after a line of code quoted "Unidentified", a word of the Usage plugin's, and i18n-keys' "a plugin's words are its own" was red on the cli job (run 52912280160) until a6ff07d15d, 1h42m later. On 01-01 57199c3ba0 changed only Go: it put "Pi packages", a word of the Library plugin's, into `magpie library project`'s help, ran no page guard, and the same check was red on the cli job (run 53001545950) until 6665fef0ed, 54 minutes after the push. That fix's body says CI doesn't run the page tests; the cli job runs these four. |
| One full suite runs on a machine at a time. | A full `go test ./...` or GUI suite waits for the one already running on that machine (mote, then mica), and a record from a run beside another suite is not a pass. Its reds are named with an issue each, not "files this change doesn't touch". On 10-16 three suites from one session at load 300 to 400 all timed out (#2557). On 10-17 three `go test ./...` runs and ~35 GUI runners shared one box, and a run's Go cache was trimmed mid-run by another (#2544, #2645). On 11-16 64c426158 ran the whole GUI suite on mica beside another session's full suite and was pushed with 90 reds named only by page (accounts, Details, keys, plugins, providers). |
| A record is written once its run has ended. | A body names the result of a run that finished: "still running at push" or "N in, M red when this was written" is not a record, and every red in it is named with its issue. ca9b5048e (10-28) recorded 531 ok and 5 red with its run going on, and routing-model-rest, not among the five, went 20 of 20 red (a8098a886). On 11-18 97e0ecdaa recorded 3736 tests in and 127 red, named issues for some files and left the rest to another session's rerun. "Runs after the push; result follows" is a promise no session keeps: 9b538a3f3's GUI suite (12-02) left #4388 red for five weeks, the 12-04 routing stack (52346d8107 to 300aaac156) left group-share and routing-group-planbars (#8998) red on every run, and 0e3c70b787 (12-04) and 7a7a01a0c4 (12-05, "queued on mote… not finished at push") never wrote a result anywhere. When the suite can't finish first, run the files and packages that draw or call what the change moves, and say the full run wasn't done. A run's log is written whole to a file of the run's own (`>|`) and grepped there, never read through `| tail`: a red cut off by the pipe has no name. 5b12407e8 (10-17) lost which internal/gateway test failed at 2559s, and the review's own checks did the same on 12-02 and 12-07 with `| tail -3`, so each left a red unnamed. On 12-31 the review's GUI run went through `| tail -40`, and its one red, old-webkit's Safari 15.0 styles check (#7235), was named only because its stack fell in the last 40 lines (LESSONS.md has the rest). On 12-31 05f6df746c, an Urgent fix, went out with "the rest of the gateway package was still running when this was pushed, some 2,400 tests in with none failed". CI at it was green (run 52889202550), which the record couldn't know. d741fb6d1c the same afternoon recorded "1578 cases green, the last files still running when this was pushed". |
| A bound on process-wide bytes measures the call alone. | runtime.MemStats' TotalAlloc and Mallocs count every goroutine and every cost the process grew, so the least of several rounds takes out a burst but not a steady cost. Before raising or reshaping such a bound after a red, profile the full package run against the test run alone (`pprof -base`) and remove what differs at its cause. A call that reads the environment compacts it first (`testenv.CompactEnv`): on Unix each unset variable keeps a slot os.Environ() copies. #8886 (12-02) and #7032 were red from that copy, 401 KB a read for 144 live variables in internal/gui; 8c00b130f5's least of five polls (12-04) left #7032 red on macOS CI until 00bf1c0852 (12-06). |
| A byte or allocation count runs once under -race before it lands. | The race detector allocates for itself and lets sync.Pool drop a quarter of what is put back, so a TotalAlloc, Mallocs or AllocsPerRun bound that holds in the plain run can be 2 to 16 times over under -race, and CI's Race step runs every such test. Run the new test once with `-race`; gate the count on the package's `raceOn` (race_on_test.go / race_off_test.go) and keep checking the output under -race. A budget that needs a pool or cache warm holds with it empty, or counts what the pool made (9b5082f62f). 3ae84cf1f6, ba0ab5f203, 930558481f and 948db44e76 (12-09) and 9430d7a180 (12-10) each turned the race job red; 36f6f507ae's TestWriterStreamAllocates (12-13) took 138 times its 1 MB stream under -race against 8.5 without it, red on every race run and in a downstream fork's CI until da6dc9bde4 (#10100). |
| A test that counts days holds every clock it reads. | Today, a week, a day's key: a fixture stamped "a minute ago" or "5 to 50 minutes back" from the real now falls on yesterday in the first minutes after midnight, and CI runs in UTC at every hour. Hold the package's clock (usage's `holdClock`) at noon, or put the fixture at noon of a day, and check every clock the path reads, a file's mtime included: Linux stamps files from a coarse clock that can read before a `time.Now()` taken just earlier. Inject a "now" just after midnight and see it fail before the fix; run once with TZ=UTC and once in a far zone. 3c4b4dc97 (#1591, 10-14) held one clock and not the overview's; #8606's rollouts 5 to 50 minutes back were counted on two days (b7b166d52, 12-03); TestGLM54UsageRowPriced read $0 at 00:01 UTC (e3bd55a65c, 12-12); #9893. A fixed date the code compares with the real now runs out: quota_groups_test.go's reset of 2026-12-31T00:00:00Z, written on 12-01 (ab245088af), turned TestQuotaGroupsHoldOnlyTheirModels red at that midnight on every OS (#11993, fixed in bd9b04d9b8). The same day two more ran out: the key-balance form gave 2026-12-31 as its example of a day it takes, and refused that day from 01-01 (#11995, a85d267065), and TestSessionsPage's fixtures from Sep 20 stopped fitting a daily chart that runs to today (2cfd32ad84). Write such a date from `time.Now()`, or hold the clock the code reads, and grep a change for fixed dates in UI words and fixtures too. 2cfd32ad84 found its red by moving the clock 8 and 40 days ahead, and passed at 8, 40 and 200. |
| A test never swaps time.Local. | Every time.Now, time.Unix and Format in local time reads the package variable time.Local, so `time.Local = loc` (testenv.Zone included) races any goroutine an earlier test left running: a conn finishing, a request's narrowWhenRead, a gateway's 30s idle-release timer. Waiting on one such reader leaves the next. The code under test takes its zone from a variable of its own (as memoryStamp's memoryZone does), and a timer that can outlive its test times itself on the monotonic clock (time.Since of a time.Now taken at start reads no time.Local). 4028687b8 (11-12) raced an http conn on macOS -race; 4a49c29217's TestHistoryDaysInTheZoneSet raced narrowWhenRead on ubuntu CI (5216611303 waited on it, 12-07) and then, at 570cf7fa7c, the idle release (a29156e483, 12-08). #2949, #4360 and #7103 are the open rest of the class. |
| A timing test leaves room on both sides. | Never bound a test by wall-clock time a loaded runner can exceed, and keep a threshold classifier's fixture far from every threshold it has. Reproduce a timing failure by injecting the delay (a held write, a late first arrival), not by rerunning until it fails, and list every timing assumption in the test when fixing one. 319b72c7 fixed one of two loops sharing a 2000-line bound and the other went red 9h later (229ce19a). On 10-11 TestMaxRPM's flake was a real gap: a first request that reached the vendor late let the vendor see one too many in its minute (ce1ecaa4), and the queued-stream tests timed the client's clock under CPU starvation (3f4287e6). A test that sleeps to put two events in order may be hiding code that orders them by time too: test the other order. On 01-01 TestClaudeTUICallWithNoInputYetWaitsForItsMessage (9fdcb7c31e) slept 3×callFirst so a call's turn came before its message. On CI's macOS the turn came after (#12082), and the red was the product's own race: a call with no input was held back only at its turn, so a message read first left it told to no one and the reply never ended. 3d2b363b2f holds it as it comes, and its new test reads the message before the turn every time. |
| A change to how often a request is tried again shows a request that recovers beside one that never does. | For the same requests before and after: what the client got first, then how long it waited and how many calls each upstream received, counted where they arrive, failed and cancelled requests included. Fewer calls for the same failure is a gain; fewer calls and a lost answer is a trade, and the body says both numbers (#12203, int8259). `MAGPIE_RETRY_COST=1 go test ./internal/gateway -run '^TestRemoteRetryCost$' -v` counts it for a remote magpie. |

## Acceptance criteria

A change is merged or released only when it shows each of the following.
Say which ones were run and what they printed. A check that wasn't run is
listed as not run, never left out.

1. **A test that fails without the change.** Put the old code back and run
   the new test. It must fail with a real `FAIL` that names the behavior. A
   compile error or a skipped test doesn't count. Say which test fails and
   what it failed with. Then restore the change and check the test passes.
2. **Tests in a sandbox.** Run Go tests under a temporary HOME with Go's
   caches pinned: `GOPATH`, `GOMODCACHE` and `GOCACHE` taken from `go env`
   before HOME is swapped. Remove the HOME afterwards with
   `chmod -R u+w "$h"; rm -rf "$h"`, because the module cache in it is
   read-only. The snippet is in [provider-plugins.md](subsystems/provider-plugins.md#verification).
   Without the pinned caches, every run downloads 1–2 GB into a new temp
   HOME. A test never reads or writes a live agent config (`~/.codex`,
   `~/.claude`, `~/.claude.json`, `~/.gemini` and the rest) or
   `~/.config/magpie`. Packages set this up in their `TestMain`, most with `testenv`.
3. **The build and the suite.** Run `gofmt -l` on the changed files (it
   prints nothing), `go vet ./...`, `GOOS=linux go vet -tags nogui ./...`,
   `GOOS=windows go vet ./...`, `go build`,
   `GOOS=linux go build -tags nogui`, `GOOS=windows go build` and
   `go test -tags nogui ./...`. A cross-OS build doesn't compile
   `_test.go` files; vet does. On 10-08 bbf99143's test called
   `syscall.Getsid`, which Linux's syscall package doesn't have, and
   bb8a3e30 and e7de897f shipped unformatted. In a chain of commands, set
   `set -o pipefail`, so that `go test | tail && git push` stops on a
   failure. Run `./...`, not the packages you think you touched: the
   repo's guard tests live in packages a change doesn't touch.
   TestFolderVarsAreListed (internal/agent) fails when a new agent
   variable isn't in `agentenv.Vars`, TestNoCommandBypassesProc
   (internal/proc) when code calls `exec.Command` instead of
   `proc.Command`, and an output format change breaks another package's
   test that pinned the old text. On 10-13 four commits ran chosen
   packages and turned main red this way: 6fa3109ea (494609866),
   43d8a5633 (24146c031), 5617281f5 and cdb7b5ff7 (c6de0d2a5).
   On 12-06 865726e644 (context-mode, 1215 lines) ran four packages,
   and its new reader of Codex's config.toml called toml.Unmarshal.
   internal/edit's TestTOMLReadsGoThroughUnmarshalTOML turned main red on
   ubuntu and macOS until bd94579b3b.
   Chosen tests inside a package miss that package's guards too. On
   12-09 7e9e7d515a (#9532) and 7ba8026897 (#9314) added balanceText and
   marker to QuotaSpan, ran "internal/provider balance, marker and
   Checkin tests" by name, and pushed with the full suite "queued, not
   finished". TestQuotaSpanCarriesEveryWindowField, in the same package,
   reflects over every QuotaSpan field, and was red on ubuntu and macOS
   CI from 721f0f4ff7 (#9617). A whole package is minutes; run it.
   On 12-11 fcd590f9de added Provider.OffUntil and ran internal/provider
   with -run 'TimedOff|OffByHand|OffTime'; TestProviderFieldsSortedForSync
   was red on ubuntu and macOS CI from 36452ae8cc, and the field it named
   was a real sync bug (fixed in 0519686e6b).
   On 12-13 d7a85c7896 gave Codex the first agent field with no
   Options, fixed the non-test readers that assumed every field has
   them, and ran internal/agent with -run 'Codex|Picks|OwnModels|
   EveryField|Orca|Own'. TestDriftUnwiredEveryAgent and four other
   every-agent loops in the package's tests called g.Options on it,
   and the panic took internal/agent down on ubuntu and macOS CI until
   768ac7b437. When a change ends something code took as always true,
   grep the tests for it as well as the callers.
   On 12-31 2770a850f0 (a mixed search gives up on a hung API) ran
   internal/gateway's Search, PageRead and WebFetch tests by name, at
   its own landing check too, and said "Not run: the whole package".
   Its `time.AfterFunc(searchMixWait, giveUp)` turned
   TestGoroutinesAreContained (#11727's guard, in the same package)
   red on ubuntu, macOS and race CI from 2d8b802bab (#11989). Saying
   what wasn't run is honest, but it doesn't stand in for running it:
   a body that says "Not run: the whole package" is a reason to run it
   before landing.
   On 12-31 09687f66bf vetted internal/gui with `-tags gtk3` only. It
   put keepWindow in lightweight.go, which the nogui tag leaves out, and
   its test in window_rule_test.go, which nogui builds, so `go vet -tags
   nogui ./internal/gui` and every nogui test run of the package stopped
   at "undefined: keepWindow" until 7b4b962c0e, 53 minutes later. Code a
   test calls sits in a file built under every tag the test is.
   On 01-01 b222affdea (the catalog asks models.dev with an ETag) ran
   eight packages whole and moved the catalog's three requests into one
   function. internal/redirect's TestEveryClientHasARule lists each
   function that makes a request without that package's redirect rule,
   and fails on a name that no longer makes one. It still named the
   three and not the new one, and was red on main for 17 minutes,
   until b4688895d3.
   v0.1.8157, v0.1.8158 and v0.1.8159 were tagged on red trees. The
   CI run at b222affdea was cancelled by the next push, and the one at
   5ec2c360e5 went red on ubuntu, that test alone, only after the fix
   had landed. A change that moves, renames or adds a function that
   makes a request runs internal/redirect.
   Six hours later 7c8219dcd3 (magpie's MCP servers as the small helper
   program, 2603 lines) ran 21 packages whole on three systems, but not
   internal/redirect or internal/proc. It moved the relays' client into
   one function, and TestEveryClientHasARule went red on it; its two
   syscall.Exec calls turned internal/proc's TestNoExecBypassesExec red.
   Main was red for 27 minutes, under v0.1.8177 and v0.1.8178, until
   4640cb04f7 (#12118) and 27ac1146ae (#12119). A change that adds an
   exec or moves a request runs internal/proc and internal/redirect,
   whichever packages it names.
   The same day 6bde2175f6 (the session trace, 2474 lines) ran
   internal/gateway's SessionRoute and HistoryRoute tests and said "Not
   run: the whole Go suite". Its reader started a goroutine that
   recovers no panic, and TestGoroutinesAreContained, a guard in the
   same package, was red on main for 27 minutes, until 1f811e0ab3, under
   v0.1.8159, v0.1.8160 and v0.1.8161. It also cut two lines of the
   Routing page with `overflow: hidden`, and TestLabelsClipAtTheirSidesOnly
   in internal/gui, another package it touched, was red for 80 minutes,
   until 9f2777f6f9, under nine tags (v0.1.8159 to v0.1.8167). Three
   whole runs of internal/gui for other changes met that red before it
   was fixed, and none of them filed it. A CSS, JS or fixture change
   runs `go test ./internal/gui` too, because its Go tests read the
   assets. On 12-06 313cb0281d said "No Go files changed" and ran GUI
   files only, and on 12-07 3c91ae8a74 ran its new GUI file in both
   engines; after each, TestWallOverlaysStayOpaque, which reads every
   stylesheet, was red on ubuntu and macOS CI (fixed in 75e3fe1132 and
   4c8d27218a). A filter named after the change finds the change's own
   tests: 1dda50ce2a (12-06) ran -race of "the FirstToken, slow-rest and
   group-budget tests", and TestGroupSlowMemberAsksTheMemberLeftOut, in
   the same package, was red on all three CI jobs (#9166). Name the
   tests that reach what changed (`grep -ln` its callers' names in the
   package's tests), or run the package whole. Saying what wasn't run
   is not a reason to skip it: a change runs each package it touches
   whole, and a reviewer who reads "Not run" runs those packages before
   passing it.
   On 01-02 967ee48013 (#11019) added Settings.EmptyMemberLimit and
   ran 37 gateway tests by name, and 7cb1e930be, which keeps it on a
   save, ran internal/gui's docs and budget guards alone.
   TestSettingsSaveKeepsWhatItDoesNotSend, in internal/gui, wants
   every field no page sends set in its fixture, and was red on main
   until a555316f36; v0.1.8269 was tagged between them. A new
   settings field runs internal/settings, settingsapi and internal/gui
   whole: the guards that list its fields live in all three.
   The same day dd5502f6a0 (MAGPIE_REMOTE_KEY, weixinzhuyi on Discord)
   made internal/agent's gatewaykey.go read MAGPIE_GATEWAY and ran
   "internal/agent's key tests". TestFolderVarsAreListed, in the same
   package, wants every variable its sources read listed or excused, and
   was red on ubuntu CI at f41eee9964 until 2fbd1ea8c9. A new Getenv in
   internal/agent runs the package whole.
   A change to Windows behaviour runs, on the Windows box (`win-run`),
   every package that uses what it changed: Windows CI only compiles
   the tests, so a Windows-only red shows nowhere else. On 12-11
   118c3563d7 (#9712) made Orca on Windows need Orca.exe and ran
   internal/agent's TestOrca tests there; internal/gui's
   TestOrcaAndCodexSwitchTogetherSaidAPI still made Orca from its data
   folder alone and was red on Windows until d401241b15. TestCursor was
   red there for three days the same way (10-08), and 023a56373 shipped
   past ten Windows reds called "the same at origin/main" (11-16).
   A guard that keeps being missed gets a twin in the package the change
   runs: internal/gui's TestEveryRouteIsNamedForTheCLI for a new route,
   internal/agent's TestEveryAgentNamedForTheLibrary for a new agent
   (red on main four times before it, last at 00b2c11a6, 11-17), and
   its TestEveryFieldLabelHasTUIZh for a new field's label (618bfc1a9),
   and internal/gui's TestGUITestPagesLoadWithAMinute for a GUI test
   page's navigation timeout (618218c831, 12-11).
   A change under `site/public/docs` ends with `node search-index.mjs`
   in site/ (it writes llms-full.txt, search/*.json, sitemap.xml,
   sitemap-dates.tsv and docs-index.sums: commit all it changed), then `node --test site/*.test.mjs` from the repo
   root: those files are built from the pages and committed, and a Go
   change that adds a docs row left them stale on main five times from
   11-13 to 11-17 (459d668b3, 256910f17, 9dcec6751, dbbb2f26b,
   00b2c11a6). Every package using testenv now fails its run while a
   page differs from docs-index.sums, or from the sitemap's own hashes
   and days (left out twice on 12-25, #11437).
4. **GUI tests in both engines.** A change to `internal/gui/assets` runs the
   Playwright tests it touches in Chromium and WebKit (`make test-ui`, or
   `BROWSER=webkit node --test …`). The suite must also pass in Chinese,
   English, and `gui-zh-tw`/`gui-ja`/`gui-de`/`gui-ko` (every string has
   its Traditional Chinese, Japanese, German and Korean, with the same
   placeholders).
   CI doesn't run this suite, so it is run locally. Run the whole suite, not only the touched page's tests, when a
   change adds an API the GUI calls, a selector or class other pages share,
   a CSS feature older WebKit lacks (`:has()`), or a layout breakpoint. On
   10-07, 479865bc, 134d388b, 61838f7c and 51626258 cleared four tests left
   red by commits that had run only their own page's tests. On 10-08
   aff4f9f2's zh-TW was built before 685fa5dc's and 9dc0121f's strings
   (b1e795e5 added four 10 minutes later), and usage-ledger was red for
   about 7 hours after 586f2bce. When you reword a string, `git grep` the
   old text under `internal/gui/tests`, and test the empty case (a model
   with no list price, an account with no usage).
5. **Real use where possible.** A change to a provider, subscription or
   agent is also checked against the real thing: a real account or key, the
   agent's real config format, the vendor's real reply. Do this in a sandbox
   HOME with copies of the credentials. Never touch the live gateway or a
   running magpie. If a real check isn't possible, say so. What wasn't
   tried with the real thing isn't built on and isn't told to users as
   working. A platform report (Windows, WSL, Linux) is checked on that
   platform; the Windows box and its WSL2 distro are there, and a GOOS
   build is not a test. A test of a gateway guard goes through the real
   server stack or the built binary (b2345078 called Handler without
   lanGuard, and every such call got 401). When the guesses about a vendor
   differ, design the check that tells them apart, or ask the reporter to
   run it. On 10-08 bbf99143 said "not tried on Linux" and
   broke Linux vet; #1185's Linux-only reap failure was reviewed on macOS
   only. a24458ca (#1063), 5d0c1dca (MSIX not tried, said plainly) and
   #1328 (on the Windows box, six break checks) are the model.
6. **The UI rules** under [GUI](#gui) hold: `t()` strings, the app's own
   menu instead of `<select>`, no scroll on click, no colored left-border
   stripes.

A PR is merged only after a maintainer has pulled it, merged it onto
current `main` and run the checks above on the result. The merge names the
commit that was reviewed: `gh pr merge --match-head-commit <reviewed sha>`.
A push made during the review then stops the merge, rather than shipping
code nobody ran. A head pushed after the review is reviewed again, and the
comment names the new head (#974 was merged without that). Write on the PR
what was run, at which head, and then merge: a merge with no record of what
was run can't be checked afterwards (#981, #1000, #1030, #1037). On 10-07
#1045, #1046, #1047, #1049, #1057, #1060, #1061 and #948 are the model.
Each names its reviewed head and what was run, posted before the merge. A
Draft PR can't be merged until it is marked Ready for review.

A release counts only when all of these hold:

- A CI Test run on the tagged commit, or a later one containing it, finished
  green. A run cancelled by the next push is not a pass.
- The tag `vX.Y.Z` is on `main`, an ancestor of `origin/main`.
- The release in `yetone/magpie-releases` has all 31 assets.
- That release is marked Latest, the highest version.

Check `git tag` for the next free version first, because releases can be
made from more than one place. `git fetch --tags` and check the commit
isn't tagged already: on 10-12 two sessions tagged 396a6a3d4 a minute
apart, and the lower v0.1.1192 became Latest. A tag is not a release:
check the release exists with its 31 assets before naming the version to
anyone, and file a release whose build failed instead of letting the next
tag cover it. v0.1.1213 (hdiutil "Resource busy") and v0.1.1218 (notarising
lost the network) were never published, and nobody noticed the first for
1.5 hours (#1846). The same holds for a plugin version: `npm view
<package>@<version> --prefer-online --registry https://registry.npmjs.org`
before a mover's `min` or a reply names it. Name the registry: a machine's
npm may read a mirror (HQ's reads registry.npmmirror.com, which on 12-03
still had devin 0.1.50 eight hours after 0.1.51 reached npm). A plugin version published for a moved subscription
raises its mover's `min` to that version the same day, since
`keepMovedCurrent` installs only `min`: zed 0.1.9 (10-18) and factory
0.1.38 (10-24, raised 10-28 in 490c0a4ad) reached nobody until a review
compared every mover with `npm view --prefer-online`. A PR that
only adds tests doesn't get a release of its own.

## Reviewing a PR

These patterns come from recent reviews. A reviewer checks each one that
applies:

- **Run it.** Pull the head, merge it onto current `main` (resolving
  conflicts if needed) and run the acceptance checks. Reading the diff alone
  isn't a review.
- **Break it on purpose.** Revert the fix, or break the code it guards in
  several ways, and check that the new tests catch each break (#901 broke
  `backup.go` four ways). A reviewer may add review tests of their own
  (#829–#831).
- **Check the vendor, not the PR's account of it.** Read the upstream source
  for a vendor's behavior (#870 read Codex's
  `uses_openai_actor_authorization`). Try the change against a real upstream:
  #853 found that most Chat upstreams don't continue a trailing assistant
  message.
- **Check each platform and architecture.** An `int` conversion that is safe
  on arm64 can wrap on `GOARCH=amd64` (#877). Windows reports a refused
  connection as `WSAECONNREFUSED`, which `syscall.ECONNREFUSED` doesn't
  match (#805).
- **Follow the whole path.** Check that a pick is saved and read under the
  same id (#926). Check that a button works on the thing that actually runs
  (#930). Check that aliases and User-Agents don't collide with another
  agent's (#926). Every name in `agentenv.Vars` is treated as a folder path
  unless it is in `agentenv.NotPaths` (#922).
- **Classify narrowly.** A mark or error class covers only the case it
  describes: #873 counted every failure on a turn as "turned away".
- **A preview writes nothing.** A dry run, plan or preview has no side
  effects (#827).
- **Don't reverse deliberate decisions.** The scroll guard, the button
  cursor and other product decisions are the maintainer's to change (#820,
  #921). A PR that changes one is left for the maintainer.
- **GUI suites.** Compare pass counts with `main`. A test that fails on
  `main` too is not a baseline (see [Tests](#tests)). A PR that says its
  failures "fail the same on origin/main" gets that checked, and gets them
  fixed or filed before the merge.
- **Docs match the source.** A reference is checked against the code it
  links, and every link must resolve (#889).
- **Nothing a review found is merged as is.** A PR whose own new test
  fails is not merged, and a problem a review names is fixed first, or
  gets an issue in the same merge. "Left as is" in a merge body is neither
  (#846's known-wrong translations, plugins#1183's untested tool loop,
  plugins#1949's header comment, fixed after in plugins 39cb7b7b).
- **Keep the PR to its goal.** Unrelated tests and refactors go in a PR of
  their own. Comments name functions, not line numbers. Fixture names match
  what they stand for (#901).

## Go

- Write `any`, not `interface{}`.
- Read environment variables that name a folder with `appdir.Getenv`, which ignores a relative path. A variable in `agentenv.Vars` that names no folder goes in `agentenv.NotPaths`.
- A comment says what the code is for, in a sentence or two. Name functions instead of giving line numbers, which go stale.

## GUI

- Every string the user sees goes through `t()` and gets its translations in `i18n.js`. Tests run in Chinese and English.
- Use no native `<select>`. Dropdowns use the app's own menu (`openProtoMenu`).
- A click never scrolls the page (`scrollOnPurpose`).
- Don't use colored left-border stripes. Mark state with a dot or a swatch.
- A segmented control with an off state puts Off (or Paused, Hide) first, after only a default Automatic, and On last, on the right, as a macOS switch does (`segsOO` for a plain one). `settings-off-on-order.test.cjs` reads every one in every Settings tab (LeiCheng42 on X).
- A glyph drawn beside words has its ink centred in its own box: the path is drawn so its stroked bounds' middle is the viewBox's middle, within 0.1 of 16 units. Then the row's `align-items: center` lines it up with the text, the same for every glyph. Don't nudge one spot with `translateY` or a margin; shift the path itself (every absolute y). `icon-text-align.test.cjs` measures every glyph beside words on five pages, in both engines and en, zh and ja, and names the offenders; a glyph drawn off its middle on purpose goes in its `ALLOW` with why. About 33 commits since 09-01 fixed one icon's alignment at a time before this rule (the owner, 11-23).
- An icon beside words that run to two or more lines, standing taller than it, meets the top of the first line's capitals; it is not centred on the column. Centred, each row's icon sits at its own height beside its first line, and a list of rows with one, two and four lines looks uneven (Plugins › Installed). Beside one line it stays centred. Don't set this per page: `app.css`'s shared rule after `.row .sub` puts a row's `.ic`, `.pm-logo` or `.ag-handle` and its `.who` at the row's top when the `.who` has a `.sub` line (or models under it); a row with no icon keeps its `.who` centred, as a `.sub` can rest out of sight (Settings' hints) and leave one line beside a taller control (`settings-name-centre.test.cjs`). A new row kind uses those classes or joins that rule. `icon-text-top.test.cjs` finds every icon beside words by geometry on eleven pages, in both engines, all five languages and at 1180px and 420px, and names each offender with its offset; a pair drawn otherwise on purpose goes in its `ALLOW` with why (the owner, 11-28: 「靠文字顶部对齐」, 「要把它变成一个强制的代码规范」).

## Commits

A commit message names the areas it changes, then says what the user now
sees, written as plain behavior: `gateway: a 429 that says the balance is
spent is out of credit, not a rate limit`. Give the issue number or the
reporter. The body says how it was verified, and which test fails without
the change.

The record of what was run is in the commit body, where a later review can
read it: not in push notes, a chat or only on the PR. A large commit with
no body can't be reviewed afterwards: 586f2bce changed 5133 lines with a
subject only. On 10-12 fjrtdk's ea3d480ed (+237) and liubing's 1cd814004
(+505) were applied with no record, and their review commits found real
bugs in them (1f0ff81df, 9935119f1). On 10-13 3ccbe6bc1 (plugin runtime
P0, 2137 lines) put its full-suite results in "the push notes"; it had
left two GUI tests red, found by 2dcc51417 the same evening. When a
community commit is applied without a body, the review commit says what
was run against that author's code.

One commit has one goal. Two reports fixed together are two commits,
each with its own record, so a revert takes back one and keeps the other,
and a review can tell which test guards which change. A fix found on the
way goes in a commit of its own. 653cb8ee bundled ZCode sign-in with WSL
session deletion, and 1e0829b1 hid a ja/de fix inside a Usage change. On
10-28 6e080ca04 put psikent's /v1/models tools flag and windy's routing
group Context hint, two reports in two layers (gateway, GUI), under one
subject that names only the first. On 12-14 e27afc92f6 (a first key's
note, marovole on X) also made openModal keep the editor body's `.holds`
across a redraw. That fixed #4126 and half of #3476, but the commit
named neither, so both stayed open for 19 days more with ggbdpq's patch
for the same cause waiting on #3476.

A checkout, a worktree and the logs in it belong to the session that made
them. Work in a worktree of your own (`git worktree add --detach`), never
check out, commit from or clean another session's, and after committing
check that `git show --stat HEAD` lists your files and only yours. On
10-09 2018882e carried the davsync subject but held another session's GTK
fix, taken from a shared index. On 10-12 3e88fc09d carried the auto-mode
subject but held the Get started card (#1825). On 10-17 another session
checked out origin/main in 7660399a1's worktree mid-run, and another
deleted part of 17557132c's GUI log.

A commit's tree is origin/main plus its own change. A file in its `--stat`
that the change never meant to touch, or a test file going out, is a stale
tree taking out someone else's work: stop, rebase or cherry-pick onto
origin/main, and never commit files copied from an older checkout. A
review checks `git diff <commit>^ <commit> --stat` against the subject.
On 11-11 85e6ec540 took out the six commits before it (b52c71114). On
11-12 76ceff87c, under a usage subject, dropped 7c37424fc and d6b5f24db
with their GUI tests (8097860ab). On 11-13 8c7328f3a (remote quotas)
wrote 21 files back to their state before 35aaaa4b9 and took out the
Codex client setting, 2fa79aef3 (#6289) and 797a23cad (926b1e7df).

A commit's message is written fresh for that commit, and its subject is
read back against its diff before the push. Name the message file for
this change in your own scratch folder and write it with `>|`: under
zsh's noclobber a `cat >` onto an old file fails, and the commit takes
the old text. Then `git log -1 --format=%B` must describe what `git show
--stat HEAD` changed, and a body must not be empty. On 10-15 ce1251cc9
(the Windows dsh fix) went out under a lessons subject, and on 11-12
plugins bc9f611e under another session's qoder subject. On 12-02
72e2e694e, a site change (an email sign-in told whether an address had
an account), went out under 292f599e9's gateway subject and body; the
empty commit meant to correct it, 456e96082, lost its own body to a
failed shell step, and a third commit, 25136e869, carries the record.
