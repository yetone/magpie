<!-- reviewed-through: e297a8ab2 (2026-10-13 23:30 +0800) -->
# Lessons from merged work

magpie's code is written, reviewed, merged and released by agents. Each night
the day's commits are reviewed for what had to be fixed again, what shouldn't
have merged and what was verified too thinly. What we learned is kept here.
Read this before changing code. Each lesson is a rule, then why, then the
evidence. "Seen" counts the days a review found it. A lesson seen on 3 or
more separate days moves into [docs/code-standards.md](docs/code-standards.md).

The day of 2026-10-05 had 220 commits and ~170 releases. About 40 of them
fixed something released earlier the same day or the day before. Most
fixes didn't need a second try. The ones that did fall into the patterns below.

On 2026-10-07 four lessons were seen a third day and moved into the code
standards: a fix reaches every sibling, a change re-derives what is built on
it, a red test on main is a bug now, and a merge records what was run at
the reviewed head. They are listed under
[Moved to the code standards](#moved-to-the-code-standards).

2026-10-08 had 192 commits and 18 releases (v0.1.1105 to v0.1.1122), each
tagged after a green run. Two more lessons were seen a third day and moved:
real use before building on it, and GUI tests in both engines and every
language. The acceptance checks now include `gofmt -l` and a Linux and
Windows `go vet`, since a cross-OS build skips `_test.go`.

2026-10-09 had 109 commits and 10-10 had 74 up to 13:51 (v0.1.1127 to
v0.1.1154). Every tag waited for a green run, every release has its 16
assets, and every commit over 400 lines has a body that says what was run.
What went wrong was earlier in the work. A privacy exemption was keyed on a
field's name, which let tool arguments go out unmasked. Two sessions
committing from one checkout shipped each other's files under the wrong
subjects. A known DNS-rebinding hole sat documented in a subsystem page
until the review reproduced it (fixed in c431225a). Three lessons were seen
a second day.

From 10-10 13:51 to 10-11 05:20 there were 191 commits and 18 releases
(v0.1.1155 to v0.1.1172), each tagged on a green run. Most bodies say what
was run, what was broken by hand, and what wasn't tried. What went wrong was
in the tests and in what "the same on main" meant. A test-isolation fix was
made twice and missed a package each time (#1524). Four commits shipped past
a red they called load or "the same on main" without filing it, and one of
those reds was a real rate-limit gap. Two lessons were seen a third day and
moved into the code standards: whatever a test starts ends when it does, and
a timing test leaves room on both sides.

From 10-11 05:20 to 10-14 04:00 there were 602 commits and 56 tags
(v0.1.1173 to v0.1.1228). Every tag the review checked was on a green run,
but v0.1.1213 and v0.1.1218 were never published (#1846), and two sessions
tagged one commit twice. What went wrong was mostly running less than the
suite: four commits on 10-13 ran chosen packages and turned main red through
guard tests in packages they didn't touch, and two left GUI files red. Seven
lessons were seen a third day and moved into the code standards: a failed
read means unknown, nothing blocks under a lock its reader needs, another
app's values come from that app, a test named for a guarantee fails without
it, a test never reaches the network, a tag waits for a green run and is not
a release, and a large commit has a body with what was run.

From 10-14 04:16 to 10-15 07:30 there were 275 commits and 16 tags
(v0.1.1229 to v0.1.1244), each on a green run with its 16 assets. Two
security holes were reported and fixed where every route passes: a page
sending `Origin: null` (#2242) and a `*.localhost` page that WebKit
resolves through DNS (#2256) both spent a subscription without a key. Main
went red six times from tests that measured time instead of the state
they were about: five waited a fixed duration, and one pinned a date that
was tomorrow in UTC. A community layout change was merged and reverted the
same day (#1354). Three plugin versions were bumped but never reached npm
(plugins#56).

From 10-16 04:00 to 10-17 04:00 there were 73 commits and 16 tags
(v0.1.1261 to v0.1.1276), each on a green first attempt with its 16
assets. Most bodies say what was run, what was broken by hand and what
wasn't tried, and the reds they name have issues. What went wrong was at
the edges of a run. v0.1.1276 moved every deprecated built-in onto its
plugin for good, with no real move on record and #2596 asking for one. A
run of chosen GUI files left i18n-keys red under a tag. A suite run at an
older base passed while the pushed head failed. Parallel full suites on
one machine made every run time out until the sessions took turns.

From 10-17 04:00 to 10-18 04:00 there were 77 commits and 7 tags
(v0.1.1277 to v0.1.1283), each on a green run with its 16 assets. The
retire stack (0f1666b38 to de671719a, about 30k lines out) took all 11
deprecated built-ins out of magpie, with a dead-code diff and real
accounts for 8 of them. What went wrong was again at the edges of a run.
Four bodies recorded a run at a tree other than the one pushed. Reds
"under load" were filed (27 such issues since 10-16) and then commented
on with no owner until CI went red on them. A check added to the fallback
path read every passing reply's whole body, and a 24MB reply waited past
its client's timeout on CI (7ac20247a). Two lessons were seen a third day
and moved into the code standards: magpie's default never overrides a
value the user set, and a checkout belongs to the session that made it.

## Reading the report

**Reproduce the reporter's exact case, on the surface they use, before you
call it fixed.** Use their provider, plan, agent and layout, and their GUI, TUI
or CLI. Check their goal (it drags, the title shows, the reason is readable),
not a step on the way to it.
- #834 came back 4 times (v0.1.920 → .925 → .931 → .938). Each round fixed
  only the agent in the screenshot. #792, #743, #791 and #933 were closed and
  reopened within hours.
- 4788cf2b put gnayiab's Cursor list error in the GUI. The reporter uses the
  TUI in WSL. Fixed in f3c05b5e.
- 60b910b7 made a warm /api/state faster. The report was the cold start
  (~8.5s of SyncCatalog). Fixed in 2a4042a9.
- 10-13: def3a41e3 built on a request its reporter (Fallmonkey) had put on
  hold ("先别做"), and was reverted in 2c30e5cee. Read the whole thread,
  to its last comment, before starting.
- Seen 2× (2026-10-05, 2026-10-13).

**Build fixtures from the reporter's literal bytes, not a similar sample you
made up.**
- #823: 878a8489 "proved" the Trae case with an invented `<tool_call>{json}`.
  The screenshot had no JSON. The reporter came back (c353f7bd), and the
  parser has grown 2 more formats since.
- 3f76105b's test used a short check-in reason. The real one was ellipsized
  (#821, eb5edced).
- 26706c33 used a different skills layout from #791's.
- For model-output parsers, collect several real failing turns first.
  Truncated and empty bodies go in the tests.
- Seen 1× (2026-10-05).

**A fixture copied from someone else's repo brings its license with it.**
- 138e68834e (12-04) copied 15 files of GoogleChrome/modern-web-guidance
  (Apache-2.0) into internal/skillscan/testdata/webguide, and its body
  named the license, but no copy of it went in. Apache-2.0 asks for one
  with every redistribution; b8859ea43f added the upstream LICENSE.
- Copy the upstream LICENSE (and NOTICE, if there is one) into the
  fixture's folder in the same commit, and run the tests again: a
  scanner that walks the folder reads it too.
- Seen 1× (2026-12-04).

**When the vendor refuses magpie but serves its own client on the same
account, diff every header of the failing request against the official
client's. Do that before adding retries or fallbacks.**
- #256 Copilot Auto took four releases (719a6820, 026158b0, 251ef218, then
  4660fd69). Each added another fallback. The cause was a missing
  X-GitHub-Api-Version beside Copilot-Session-Token.
- Seen 1× (2026-10-05).

**Decide whether a refusal is about the account, the model or the request
content before you rest an account.**
- 5353ed54 counted WorkBuddy's "unapproved channel" (an agent's system
  prompt) as an account fault. It rested every WorkBuddy AI account for 5
  days (2033df0f).
- Test that the same request fails the same way on a second account.
- Done right on 10-07: bed306ae (#1062) told Google's 400 for an unsupported
  thinking level apart from thinking_config being turned away. It now
  remembers that the model refused reasoning off, not that the provider
  refused thoughts.
- Seen 1× (2026-10-05).

**Fix what the error is about, not only how it is worded.**
- e63fbb0e (kkgg on Discord, "GLM 直接429了"): Zhipu answered a GLM Coding
  Plan key sent to its pay-as-you-go endpoint with 429 1113 "余额不足". The
  commit relabelled the 429 as out of credit, and nothing in magpie tells the
  user the key belongs on the Coding Plan endpoint, which is what would make
  their requests work.
- When a report shows a wrong label, also ask why the request failed. Fix
  that, or point the user to the fix in the message itself.
- 10-10: 1134c7a8 reworded the "restart codex" advice. luci hit the same
  stale app-server daemon on the next release, and e611fc65 then restarted
  it from magpie.
- Seen 2× (2026-10-06, 2026-10-10).

## Fix the class, not the sample

**Scope a vendor rule to that vendor.**
- e950eb08 capped every model at 272K over one DeepSeek report. Claude [1m]
  models were capped too (531dc0aa).
- 71d2da1f priced Anthropic's 1-hour cache write onto OpenAI models
  (3a30ac87).
- 46e8212f92 (12-13, v0.1.6350) fixed Antigravity's output figure inside
  provider.OutputWithin, which every caller shares. A Messages request
  with no max_tokens was then asked for a quarter of the model's output,
  OpenRouter's clamp dropped, and dsh, Ante, OpenBot, Kimi, Reasonix and
  ZCode lost their own rules. It ran "the changed tests" and left the
  full suite to CI, which went red on five jobs. v0.1.6350 to v0.1.6356
  shipped it until 6a9b0c266c moved the rule into Antigravity's own list
  (v0.1.6357).
- Check the claim about the vendor's behaviour against its source or docs.
  Add a test that another vendor's model is unchanged.
- Before changing a shared helper for one vendor, `grep` its callers and
  run their packages' tests, not only the tests that changed.
- Seen 2× (2026-10-05, 2026-12-13).

**A restriction covers every route that reaches the thing it guards** is
in the code standards since 01-02. See
[Moved to the code standards](#moved-to-the-code-standards).

**A bound measures the value the route goes on to use, not a cleaned
copy of it.**
- f476877781 (12-31, v0.1.8112, Urgent) held a model's name to 512 bytes
  on every route, but measured it trimmed. Most routes look up and say
  back the name as sent, so 60 KB of spaces before "zz" passed. Eight
  routes (embeddings, rerank, speech, decisions, Skydive, Codex's search,
  a model's own page) said the whole 61 KB back, and a limited key kept
  515 bytes of it in a usage row (#12043, fixed in 6d955e1adb an hour
  later). Its tests sent one long name, of letters, so trimming changed
  nothing for them.
- Test a bound with the input padded by what the check strips: spaces,
  case, a Unicode spelling the lookup folds. b57e24aed8 (the same day)
  did that for the quota refresh, where "ſ" for "s" had dodged a
  ToLower key that EqualFold treats as the same account.
- Seen 1× (2026-12-31).

**What a key is let do runs as nobody, not with the user's own sign-ins.**
- 95308eb6b1 (12-13) let a gateway key install Library skills through
  the management API. The install ran as the user's own does: the
  user's GitHub token on every GitHub ask, a probe that token had
  cached, and git with the user's global config and credential helper.
  A key, from another computer too, could install the user's private
  repositories, read their skills back, and send git signed in as the
  user to any https host this computer reaches. The record listed every
  route and guard, but not what the work behind the route carries.
  dc9dce5e59 marks the request anonymous and fetches with no token and
  an empty git config, red on the old code with a private repository.
- For a new remote permission, list what the work reaches besides the
  request: tokens, cached probes, credential helpers, config files.
  Test it with a private resource the user's own sign-in can read.
- Seen 1× (2026-12-14).

**Scope a privacy or security exemption by where the value sits in the
protocol, never by a key's name.**
- 7137feb4 kept any object holding a "signature" or "encrypted_content" key,
  and any `*_id` key, unmasked. A tool call's input is written by the model,
  so `{"signature": …, "body": "DB_PASSWORD=… 13800138000"}` or a `user_id`
  in tool_use input went to the vendor unmasked. 1965e1f0 limited the
  exemption to thinking/reasoning blocks and Gemini's thoughtSignature, and
  never keeps anything under a tool call's arguments.
- Test the exemption with the protected key placed where the user's data
  goes: tool arguments, message text, a nested object.
- 10-28: 3e96197da let an sk- value with no capital and no run of 16
  between hyphens go unmasked, so SK hynix article addresses are no key.
  Its tests held four key shapes, none of them the closest to a slug: sk-
  and a UUID in lower case passed as words and went to the vendor
  (bad05e1b7). An exemption by shape is tested with the real secret that
  looks most like what it lets through.
- Seen 2× (2026-10-09, 2026-10-28).

**When one access list must sit inside another, prove the containment
for each pair of entry kinds; never try one entry on the other's text.**
- bf4d8f3e5 (11-11) let a gateway key's model be a `re:` pattern and
  judged an issued key's glob by matching the issuer's pattern against
  the glob's text. `[^-]` and `.` take the `*`, so an issuer held to
  `re:^openai/[^-]*$` issued `openai/*` and the issued key used
  openai/gpt-4o; `re:^gr` covered `gr*` and with it group/… ids. Its body
  said only that each test was red with the match switched off, and no
  test put an issued glob under an issuer's pattern. Fixed in 08cca7311.
- List the kinds (exact id, glob, pattern, group, account-derived) and
  test each child kind under each issuer kind with an id the issuer may
  not use. When containment can't be shown, refuse it.
- Seen 1× (2026-11-11).

**A parser of text anyone can submit is timed on hostile shapes before
it ships: long runs, deep nesting and openers never closed.**
- 690a9a0fe3 (12-10) drew shared rules and instructions with a new
  site/md.js on every view of usemagpie.ai's /i/ and /r/ pages, and in
  the app through pluginmd.js. Its tests were ordinary markdown. "# a"
  then 30K spaces ran past 2 minutes in the heading's regex, 100K ">"
  overflowed the stack, and 50K "![" took 3.8s, so one share could hold
  the Worker's CPU on each view and freeze the app's window. a0ee1b3f45
  bounded it 45 minutes later.
- Before it lands, time each pattern and each recursion on its largest
  input built to backtrack: a run of the character after a lazy group,
  an opener repeated with no closer, nesting as deep as the size limit
  allows. Keep a test that fails over a time bar.
- Seen 1× (2026-12-10).

**A security gap a doc names is an open bug** is in the code standards
since 01-02. See [Moved to the code standards](#moved-to-the-code-standards).

**An origin exemption judges every Origin a browser can send, not only
the http(s) names it expects.**
- c20bb76c4 (#2242, JasonBuildAI): `foreignPage` judged only http and https
  origins, so `Origin: null`, which a sandboxed frame sends, passed
  corsGuard without a key and spent the user's subscription. Null now needs
  a gateway key.
- d182294be (#2256, ggbdpq): every `*.localhost` counted as this computer
  because "browsers resolve it to loopback". Chrome and Firefox do; WebKit
  before macOS 26 asks the system resolver, so a hostile network's DNS
  serves such a page from anywhere. Now it needs a key too, except
  tauri.localhost and wails.localhost on Windows, where those webviews
  live.
- List what can arrive: null, each scheme, each engine's resolution of the
  name, and a missing Origin (the 10-10 rebinding case). Test each one
  without a key.
- Seen 2× (2026-10-10, 2026-10-14).

**A sign-in step answers alike for an address with an account and one
without, until the code is right.**
- 7f937d4fc (12-02) added email sign-in to shared pages. Its verify
  answered "a visitor needs a name" for an unknown address before it
  judged the code, and "that isn't the code" for a known one. Anyone can
  ask a code for any address, so with no code at all the two answers told
  who has a usemagpie.ai sign-in. 72e2e694e (record in 25136e869) asks
  for the name only after the code is right. The feature was still off in
  production.
- Test each step, wrong code and no code included, with a known and an
  unknown address, and assert the answers are the same.
- Seen 1× (2026-12-02).

**A value handed to another program as an argument can be read as its
switch. No shell is not the same as safe.**
- fe40b803d (#8763) opened a sign-in's link in the browser BROWSER names,
  as an argument of its own, through exec with no shell. The review
  called that safe. A link starting "-" (or "/" on Windows) was read as
  a switch, and Chromium's --gpu-launcher runs a command; open, xdg-open
  and rundll32 took such an argument too. The links come from vendors
  and plugins. 7ced5776b opens only a link with a scheme, at the one
  place every opener passes, with a test red on the old code.
- Before calling an exec safe, ask what the program does with an
  argument starting "-", "/" or "@", and where the value came from.
  Refuse it, or put it after "--" when the program honours that.
- Seen 1× (2026-12-03).

**A stand-in for a failed read never overwrites a newer value.**
- A failed /wham read handed back the last good reading kept on disk
  (keepLast), which looked like a fresh one. readAllowances wrote its
  80% over the 84% a reply's headers had told since, the cap check took
  the drop for a renewed window, and an account went to 92% of a 90%
  cap (#9237, e4f8532fcc).
- A fallback that stands in for a failed read keeps what is known
  already when that is newer. Test it with a newer value written
  between the good read and the failed one.
- Seen 1× (2026-12-06).

**A file another process rewrites is read as possibly half-written.**
- #1928's host.js `mdev()` read models.json while catalog.Sync rewrote it
  in place, and could drop the catalog on a half-written read (194b2fd3c).
- Done right: d5847f198 writes Codex's auth.json to a flushed temp file
  and renames it over the old one.
- Write through temp-and-rename, and keep the last good read when a parse
  fails.
- 12-05: a748f5c8af's followSavedAddr woke on os.WriteFile's truncate,
  read settings.json empty, took settings.json.bak (an older port) in its
  place and moved the gateway there; ubuntu CI saw it stuck on
  127.0.0.1:3425 (#9094, 7a88508ef1). A last good generation is right for
  a crash, not for a file being written now: a reader that acts on the
  file (moves, deletes, sends) waits for it whole.
- Seen 2× (2026-10-14, 2026-12-05).

**A process is stopped once it has written what the next step reads,
not when its reply ends.**
- 74f1ea6683 (12-13, #10046) kept a one-off ask's Claude session for the
  next turn and stopped the run as soon as the reply's stream ended.
  Claude Code writes the reply's line into the session file after
  that, so the run was often stopped first, and the next turn resumed a
  session holding the ask and no answer. CI's race job read it that
  way (#10125). The fix shelves the session at once and stops the run
  once the reply's line is in the file (two seconds at most); a next
  turn that comes sooner waits for that (a3a70f1aa3).
- Before stopping, killing or shelving a process whose file something
  reads next, name its last write and wait for it. Test with a pause
  injected before that write: the old code goes red, the fix stays
  green.
- Seen 1× (2026-12-13).

**A pinned hash or a new download source is checked against the vendor,
and trusted only as far as who can write it.**
- 4e9335c96 pinned Bun's windows-aarch64 SHA-256. The review checked it
  against Bun's own SHASUMS256.txt, not the commit's word.
- 118f4f28b installs a plugin npm doesn't have from the plugins repo's
  `dist` branch. Its sha512 comes from the same branch, so it only guards
  against a bad mirror. The trust is in who can push `dist`: publish.yml
  on a push to main (pull_request runs get no write token).
- Done right on 01-02: 0ef8ccb52b swapped the lodash and PapaParse that
  agents' pages load for versions past three advisories, and said the
  files were npm's own, checked against npm's sha512. The review fetched
  both tarballs, matched their integrity and found the shipped files byte
  for byte their `.min.js`. The same commit added a daily OSV check of the
  JavaScript magpie ships, which govulncheck never read.
- Seen 1× (2026-10-14).

**Text magpie adds to a prompt that goes to a vendor names neither magpie
nor the vendor's limits.**
- 5d33f060b (10-12) headed the models it added to Codex's spawn_agent
  description "(Codex names only five above; magpie serves these too)".
  That text goes upstream, to OpenAI too. 3c4f8f9ae made it neutral, and
  its test fails when the text names magpie, Codex or "five". The cost is
  ban risk, so a prompt change gets the same care as a header change.
- Seen 1× (2026-10-12).

**A new reader of a live object reads each field the way its writer
writes it.**
- 7f827b3b0 (10-27) added /v1/magpie/claude-runs, which lists every
  run and calls pid() on each. pid() read cmd.Process without a lock
  while a run's launch was still in cmd.Start writing it. It was red
  under -race on ubuntu CI at 6104e88aa only (run 40698575099), since
  most runs were cancelled by the next push. 983fff23d reads the run's
  tree under mu first; it was red with a 50ms sleep injected at launch,
  and not in 30 runs without it.
- Before adding a list or status route, find who writes each field it
  reads and under which lock. Run its test under -race with a delay
  injected into the writer.
- The fix moved when the pid shows, and the test waiting on it wasn't
  re-read: TestClaudeRunsNamesEachProcess took a listing, then read the
  fake's hang.pid, and could end on a list made before the tree was set
  (PID 0), red on CI at 5bfd76cd8. 3dd59428e waits for a run listed
  with that pid; red 3 of 3 with a sleep injected in the listing before.
  A change to when a value appears re-reads every wait on it.
- Seen 1× (2026-10-28).

**A bit or enum value has one owner.**
- d4c2512d2 (#1874) gave a usage row's Flags bit 256 to rowOwnCost while
  a rebase of #1463 gave it to rowReasoningHidden, so every reported cost
  read back as hidden reasoning. 8179ce768's TestRowFlagsApart fails when
  a bit is used twice. After a rebase, grep the values both sides claim.
- Seen 1× (2026-10-13).

**A cache entry is reused only when every field read back from it
matches what the key rounded away.**
- 059d995d5 (11-11) kept AllOf's counted windows under window{key,
  start's Unix second, scope}, and reused the kept prefix, start and
  all. A 10-day limit reset and made a 5-hour one 1.7ms later shared
  the key, so the 5-hour window reported the 10-day start and counted
  its rows. TestGatewayKeyLimitCLI was red on ubuntu and macOS CI;
  8b2fb6b08 reuses an entry only when its start equals the limit's.
  The same commit's package regexps skipped lazyre and turned
  TestNoEagerPackageRegexps red (d62220d43): it ran chosen tests, not
  the packages it touched.
- Test two values that round to one key, in the same second.
- Seen 1× (2026-11-11).

**A command never takes a flag, or a value it doesn't know, as data to
write.**
- `magpie snow --help` took "--help" as a model: it deleted
  profiles/magpie.json and wrote "--help" into the user's profile. 76db4c6c2
  (#1457) made --help print usage on every command, and Snow and Gemini CLI
  refuse an unknown value. Try each command with --help and a bad value in
  a sandbox HOME.
- Seen 1× (2026-10-11).

**A workaround pasted into a second test goes into a helper instead.**
- WebKit's "… due to access control checks." page error is filtered
  in each GUI test on its own: by 12-05, 50 files had their own copy of
  the one-line filter. 54bb3bce63 and bd149d5ea7 (12-05) added two
  more, one with a regex of its own. Each of the 1980 other files that
  collect page errors goes red the first time its page has such a read
  under load. Five tests have an open issue each (#8841, #9036, #9020,
  #8739, #2572), and none of them is about the cause (#9046).
- Before pasting a filter, a wait or a retry into a test, grep for how
  many tests already have it. From the second copy on, put it where
  every test passes through, or fix what makes it necessary.
- Seen 1× (2026-12-05).

**A sibling the body names and leaves alone gets an issue in the same
commit.**
- d4a1b9baa (#2634) ended a think block at the first `</think>` no
  longer, and said "Not changed: the plugins repo's think-tags middleware"
  with the same rule. Nothing was filed until the review's plugins#176,
  fixed half an hour later.
- 86b10ce2e6 (#12178, 01-02) stopped the project-mask map dropping its
  oldest by the clock, which can't order entries within one Windows
  clock step, and said "Not changed: the gateway's other maps that drop
  their oldest by time". There are 14, two of which can drop the entry
  just stored; nothing was filed until the review's #12197.
- Seen 2× (2026-10-17, 2027-01-02).

**A fix that holds only for new data says what happens to the old, for
every user.**
- dccfefdf7 (#2635) made an imported skill follow the app's versioned
  folder. Skills imported before keep the stale link, and only the
  reporter was told to import again.
- Done right on 11-13: 873a5caa2 (Edward4226, #2961) wrote new launch
  agents as Standard, and 58ea9cade mended the Background ones already
  installed the same day.
- Seen 1× (2026-10-17).

## The user's own files and settings

**Never let magpie's default override a value the user set themselves**
is in the code standards since 10-18. See
[Moved to the code standards](#moved-to-the-code-standards).

**A save that merges field by field takes a choice's fields together.**
- 2e5b69ef5a (01-01) made settings.Save keep what another window saved
  since the copy's Load: it takes only the fields the copy changed, and
  the fields listed in `together` whole. DesktopIsolatedClaude and
  DesktopIsolatedClaudeChosen weren't listed. A copy loaded before
  magpie turned the Claude Magpie folder on, saved with the user's
  off, changed only Chosen (off was what it had loaded), so the save
  kept the folder on and marked it as the user's choice. aff636116c
  (v0.1.8180) lists the pair, and its test is red on the old list.
- The same choice had a gap from before the merge: magpie's own on
  read Chosen, then loaded and saved without reading it again.
  c2cc8dff28 (v0.1.8181) checks it under settings.Edit's lock.
- When saves become merges, grep the struct for a value and the mark
  read with it (`*Chosen`, `*Settled`, `*Shown`) and test each with
  the other side changing one of them. A group left out on purpose
  says why beside the list; #12117 holds the cases still open.
- Seen 1× (2027-01-01).

**Nothing lands in an agent's config, or in its permissions, without
the user asking for it.**
- e4b7c9bfb (11-24) gave magpie-artifacts to every agent on the first
  Sync and wrote `Artifact` into Claude Code's `permissions.deny`. Users
  found an MCP server in OpenCode they never added, and the deny, and
  asked why on X (xcrong, Simon Hunter). 10b81d2c9 (v0.1.4778) made it
  opt-in from the Library's market, and took back the one added unasked
  once, deny included, unless the user had changed it.
- A new server, skill, hook or rule is offered (the market, an empty
  page that leads there), never adopted. "Removed, it stays removed" does
  not make an unasked add acceptable: the user still has to find it
  first.
- Seen 1× (2026-11-24).

**A read the system asks the user about (the keychain, the Secret
Service, Credential Manager) happens on the user's own action, once.**
Review where such a read is called from, not only what it reads.
- plugins cdc58e35 (zcode 0.1.72, 11-27) read ZCode 3.18's key from the
  keychain inside stateOf. The loader, every request, the model list,
  the usage card and the check-in call stateOf. The key was kept only
  for the plugin host's life, and a no was retried after five minutes.
  So "magpie-bun wants to use ZCode Credential Encryption" came back
  again and again, after ZCode had quit too (heyedisonwong on X). The
  loop's harm scan passed it: it read only ZCode's own entry and sent
  nothing anywhere. bfb01958 (0.1.73) reads it only in the sign-in's
  callback, keeps the key with the sign-in, and takes a no as final;
  063aaff26 raised the mover's min.
- For any such read, trace its callers up to a user action. Keep what
  it returns with the sign-in, and never ask again on your own after a
  no.
- Seen 1× (2026-11-27).

**Before deleting or overwriting a live credential, find every record that
could match the same key.**
- 43a65950 matched Codex accounts by display name. Two Team seats of one
  email share it, so removing one deleted auth.json for both (c13f3bfb). The
  sign-out rule was then rewritten again (4c35c1b8).
- Seen 1× (2026-10-05).

**A change to what a saved hash or cache key is made of moves it for
every user on upgrade.** Before changing a hash's input, or a file a key
is made from, find what was saved under the old key and say what the
next start does with it.
- e8e3a3eb2 (11-27, v0.1.4970) touched usage.go, one of the files
  requests-v1.bin's key hashes (rowSource), for a small speed-up. Every
  upgrader rebuilt every session's call shards. 3b7a657e7 put usage.go
  back byte for byte.
- a95847ccb (12-04, ManTouMT) made hashes() treat an empty Env as none.
  Collect has written Env as [] since 11-12, so every library hash a
  sync saved holds it. On upgrade each library without variables would
  have counted as changed on both sides, and "the newer stays" can drop
  the other computer's real change. a64e4164c took it back and pinned
  the hash to what Collect writes (TestLibraryEnvNotUnset).
- Seen 2× (2026-11-27, 2026-12-04).

**When you hand users a writable copy, test "user edits it, then sync".**
- 3c7ceb68's "Give skills as Copies" undid the user's own edits on the next
  start (20bdf1e9).
- Seen 1× (2026-10-05).

## Verification

**A slow line in a test is slowed by its sender, not by a slow reader.**
- TestSlowTransferIsNotCutShort (#6580) slowed its upload with a server
  reading 64 KB every 125 ms. The window closed, and macOS opened it
  again on its 500 ms TCP timer, so the body moved in ~510 ms steps,
  half the test's 1 s watchdog, and a runner pause over ~0.5 s failed
  it for two weeks. 78eeb6ddd paces the client's connection instead.
- Found by stopping the test process (SIGSTOP/SIGCONT) at set points and
  logging the gaps the watchdog saw. `go test ./pkg` hides a passing
  test's stderr: run the test binary, or -v, to see what it logs.
- Seen 1× (2026-12-01).

**A test that counts days holds every clock it reads** is in the code
standards since 12-12. See
[Moved to the code standards](#moved-to-the-code-standards).

**A test never swaps time.Local** is in the code standards since 12-08.
See [Moved to the code standards](#moved-to-the-code-standards).

**Work added to a path every request or poll takes is costed at that
rate and at its largest input** is in the code standards since 12-02. See
[Moved to the code standards](#moved-to-the-code-standards).

**A new route, setting or agent runs the packages whose guards list
them.** TestEveryRouteHasACommandOrIsNamed (internal/cli) lists every
route, TestSettingsSaveKeepsWhatItDoesNotSend (internal/gui) every
setting, and TestEveryAgentInLibrary (internal/library) every agent.
- 11-11: 747632890 (context-cap) and eb56de0b5 (the catalog's model list)
  ran chosen tests and turned both guards red on CI at 8aae124b0. An hour
  later 58fb07095 (named proxies, 1,714 lines) did it again with three
  routes and two settings, a minute after c1a072636 mended the first.
  Both bodies say what they ran; neither ran `go test ./internal/cli`
  (40s). The same day three commits that each fit the core's script
  budget at their own base left it 4 bytes over together (61a93b531).
- 11-15: 261f48226 (Disconnect and quit) added POST /api/quit/disconnect
  and ran internal/gui and five GUI files, not internal/cli. The CLI
  guard was red on ubuntu and macOS CI at 0ffb21f83 (#6786). After
  this rule had been written and missed again, the check moved to the
  package GUI changes do run: internal/gui's
  TestEveryRouteIsNamedForTheCLI fails on a route that the CLI's list
  doesn't name. When a rule keeps being missed, put its check where
  the work already runs.
- 11-17: 00b2c11a6 (Open Code Review) added an agent and ran chosen
  internal/agent tests, a real ocr review and both cross-OS vets, but
  pushed before its full suite. The suite then found
  TestEveryAgentInLibrary red, and effdd1beb added the noLibrary line
  half an hour later. That guard was red on main for a new agent on
  11-10 twice (399010bef, 68cb92e8e), 11-12 (7e8214d60) and now. The
  check now also runs where agents are added: internal/agent's
  TestEveryAgentNamedForTheLibrary fails on an agent that targetOf's
  cases and noLibrary both leave unnamed.
- 12-09: 7e9e7d515a and 7ba8026897 added two QuotaSpan fields, ran
  chosen internal/provider tests by name, and left that package's own
  TestQuotaSpanCarriesEveryWindowField red on CI (#9617). Both bodies
  carry the same run record word for word.
- Seen 4× (2026-11-11, 2026-11-15, 2026-11-17, 2026-12-09). The rule is
  acceptance criterion 3 in the code standards ("Run `./...`").

**A byte-for-byte check of a stream allows what the protocol allows,
and its failure message counts against what it compared.**
- TestPassthroughResponsesBigLastEvent compared a 2MB stream byte for
  byte. On macOS CI at 2d106b5c1 it took 5.83s, past keepHeldEvery, and
  the agent was kept alive with one `: keepalive` comment, which every SSE
  client skips. The message said "17 bytes added", counted against the
  raw reply, not the renamed one it compared, so the 12-byte keepalive
  looked like a 17-byte `"model":"fake/m1"`. Fixed in fff0755b5,
  reproduced by setting keepHeldEvery to 1ms (red 3 of 3 on the old test).
- A stream test leaves out SSE comments at a line's start. A failure names
  the byte where the bodies part and what each side has there.
- Seen 1× (2026-11-15).

**A test that bounds a count of work is run at -cpu 1 too.**
- 9dcec6751 (11-16) bounded the request archive's LISTs at about 45 for
  200 calls and measured 39 on a many-core box. On one CPU every upload
  landed during a prune pass and ran another that listed the bucket
  again for nothing: 44 to 68 LISTs, red on macOS CI at 50f7a8e01. The
  test was right; the code did the extra work (fixed in 39e4b9934).
- Run such a test with `-count=10 -cpu 1,4` before calling its bound
  measured.
- 12-06: #9137's cap fix passed many-core runs, but
  TestCapOverrunAfterAFailedRead/3 was still red 17 of 60 at -cpu 1 on
  mote (#9237). One P put the failed read between two turns, where a
  stale reading went over a reply's newer usage (e4f8532fcc).
- Seen 2× (2026-11-16, 2026-12-06).

**An edit to a file a cache is keyed by costs every user a rebuild** is
in the code standards since 12-08. See
[Moved to the code standards](#moved-to-the-code-standards).

**Bytes shared without a copy keep a check that runs in every test.**
- 9fcc45b9e2 (12-09) made Recent calls hold the request body through
  unsafe.String instead of a copy, which is right only while nothing
  writes the bytes after. Its probe ran on chosen test groups and was
  dropped with the guard test, "since no break of these could make it
  red". The pooled buffers in the same commit kept theirs:
  passbuf.go fills a returned buffer with 0xA5 whenever
  testing.Testing().
- The review ran the dropped probe over the whole gateway suite on
  mote: 15,754 shared bodies, none changed. That holds today, and
  nothing will say so when a later change writes into a body.
- Keep the probe in the tree behind testing.Testing() (keep a copy,
  compare at TestMain's end), so every later run checks it.
- Seen 1× (2026-12-09).

**A full run gives the slow packages room.** `go test ./...` at the default
10m timeout times out in internal/gateway (#2108), and under load in
internal/provider and internal/agent. Use -timeout 45m, so "every package
ok except gateway" stops being a normal run record.
- 194b2fd3c, 2fbbd1694, 3e812ebde and 3ec45e715 each recorded a timed-out
  package.
- Seen 1× (2026-10-14).

**When go test's wall time is far past the time it reports, measure the
test log before raising a cap or splitting the job.** A cached go test
reads every stat, open and getenv the test binary logged, before the run
and after it, and that time is in no package's "ok" line.
- #6903: macOS CI met its 75m and then 45m caps, and the job was split
  four ways. internal/library reported 297s on CI and took 2008s; on mote,
  267s against 776s. Its log was 59.7M lines (5 GB): each agent's command
  lookup stat-ed every PATH folder again in a test binary. 898e1dbf0 took
  the stamp once a pass: 41.5M lines, 543s for 211s.
- Build the test binary with `go test -c` and run it with
  `-test.testlogfile=<file>`, then count the lines by kind and path.
  `-count=1` turns the log off, so it never shows this.
- Seen 1× (2026-12-01).

**A quiet `go test ./...` log is not a hang until a package's own time
says so.** go test prints packages in order, so one slow package holds
back every line after it, and the log moves in bursts.
- 705d67efc (11-15) called 0dbdc7481's macOS Test step hung: nothing
  past internal/libc for 44 minutes. The next run was cancelled at 53
  minutes for the same reason, and its log showed the step had just
  finished. internal/library reported 264s but printed at 02:33, so it
  had started 47 minutes into the step. The step was slow, not stuck
  (#5267).
- Before you cancel, compare the last burst's time with the reported
  seconds of the packages that came before it. go 1.26 waits only 5s for
  a test binary's pipes once the binary exits, so a lingering child
  can't explain a silence.
- Seen 1× (2026-11-15).

**A new test, a ported one too, runs with -count on every OS it can
fail on before it lands.**
- qq01-hub's TestClaudeSandboxIgnoresMachineClaude (#8274) was green
  in its author's -count=3 on Windows and in one run on macOS. At
  -count=15 on mote it was red 4 of 15 with the fix in place: testenv's
  background warm-up of a stand-in ran the recording fake the test had
  just written over it. 4f7654684 fixed the test, and 46d873672 fixed
  the class in testenv.Program.
- A fake that records its runs logs its args and parent when it goes
  red; that found the caller in one run.
- 7dd0c8d91b (01-01) added TestStartDoesNotWaitForTheSystemsRecord,
  two starts racing for one marker, and ran internal/applog once on
  mote and once natively on Windows. It was red 2810 of 3000 on mica,
  red on macOS CI (run 53124495302) and red on Windows' next whole run
  (#12148). A race test passing once says one order happened.
- Seen 2× (2026-12-02, 2027-01-01).

**An alloc budget's rounds each start from the state the bug needs.**
- f80fd4585a measured one HasYAML call's TotalAlloc. The code standards
  ask for the least of several rounds, but repeating the call on one file
  hides the bug: the old code parsed a second tree on a file's first
  HasYAML and kept it, so rounds after the first cost 352 B on old and
  new code alike. 67a22164dc gives each round its own file; the old
  yaml.go is red at 3.6 MB.
- Break it by hand with the rounds in place, not only with one round.
- Seen 1× (2026-12-11).

**A bound that rests on a sync.Pool runs -count=20 before it lands.**
- 9b8a08fcd9 (12-14) bounded a reply's bytes once a pool held the last
  reply's stage arrays, and it passed on mote. What a P puts first into
  a sync.Pool sits in that P's private slot, which a goroutine on
  another P never reads, so the bound held in about half the runs (300
  rounds: 2 KB x155, 82 KB x145). macOS CI went red (#10158).
  d2619e9b75 measured on one P and blamed the order arrays come back
  in; 4b1d81bd85 (#10159) found the private slot, gave the sets to a
  list every P reads, and measures on every P again. 9b8a08fcd9's
  record also names "-race -run Stage ok" for a bound skipped under
  -race.
- A sync.Pool promises neither which P's items a Get sees nor keeping. Run the bound
  -count=20, then once with GOMAXPROCS=1 and once with the default, and
  write both numbers in the body.
- Seen 1× (2026-12-14).

**An allocation budget is measured on the biggest machine users have,
and what it grew by is in each body that grows it.**
- 4b1f9c7fb3 (12-21) held internal/gateway's init to 200,000 bytes at
  157,696. Six days later it was 202–203K in WSL with 32 CPUs (#11653)
  and 201,048 on linux/arm64 (#11752), while CI's small runners stayed
  green. sync.Pool's per-P slots grow with the CPU count: on mote the
  same tree was 189,784 at the default and up to 199,352 at
  GOMAXPROCS=32. Nobody saw the 35 KB arrive, because no body said what
  its patterns added.
- The fix was a cost paid 1,319 times: every lazyre.New made a 64-byte
  RE and grew one slice. 445d39fa0e made an RE 48 bytes until it is
  used and dropped the slice. That took 18 KB off the gateway's init,
  where szoxidy's two tables (3943e284a3) had taken 2.75 KB.
- Run an init or alloc budget at GOMAXPROCS=32 as well as the default.
  A change that adds package-level patterns or tables writes the bytes
  it added. When a budget goes red, profile the init before trimming
  tables one by one: the biggest line is usually a per-item cost.
- Seen 1× (2026-12-31).

**A suite's log is kept whole until its reds are named.**
- 5b12407e8 (10-17) piped a full run through tail, lost which
  internal/gateway test failed at 2559s, and shipped with an unnamed red.
  `tee` the log to a file of your own and grep it.
- 10-28: ca9b5048e (#3764) recorded "531 ok and 5 red when this was
  written (the run goes on)". Its 200px steps box, which scrolls on its
  own, took reader.cjs's wheel, and routing-model-rest went 20 of 20 red,
  which isn't among the five it names (a8098a886). Write the record once
  the run has ended. A change that adds a box that scrolls on its own
  runs every GUI file that wheels the page (`reach`, `wheelTo`).
- 11-18: 97e0ecdaa (saved-proxy Test) recorded the whole GUI suite as
  "still running at push: 3736 tests in, 127 red, none in a proxy or
  provider file", named issues for some files and left "the rest" to
  another session's rerun. A red counted before the run ends can't be
  told from one the change made later in the same run.
- 12-02: the review's own check of #8163's port (a7776ef1f) ran
  internal/plugin under -race through `| tail -3`. It said FAIL at
  322s and nothing else; three runs after it with the log kept were
  ok, so a red in that package has no name. A verification script
  writes each run to its own log file before it greps anything.
- 12-07: the review again. Checking 830df8b205's diagnostic on mote, a
  focused internal/gateway run went through `| tail -3`, said FAIL at
  72s and nothing else. Six runs after it with whole logs were ok, so
  the commit body says one red is unnamed. The rule was known and the
  pipe was typed anyway: a run that verifies a change writes its log
  with `>|` to a file first, every time, not only for the full suite.
- 12-31: the review once more. Its GUI run for #11995 on mica went
  through `| tail -40`; the one red (old-webkit, #7235) was named only
  because its stack fell in those 40 lines. 12-07's "the rule is already
  in the code standards" (ede028ae3c) wasn't so: no row there said to
  keep the log. It is now in "A record is written once its run has
  ended".
- 01-02: the review twice in one evening. Its whole internal/agent run
  for #2766 went through `| tail -40` and its whole internal/library
  run for #3045 through `| tail -5`. Each said FAIL and nothing else,
  and each had to be run again. Knowing the rule didn't stop the pipe,
  so the review's scripts now source one helper, `kept NAME cmd`, that
  writes the log with `>|` and prints each failing test's own output.
- Seen 7× (2026-10-17, 2026-10-28, 2026-11-18, 2026-12-02,
  2026-12-07, 2026-12-31, 2027-01-02); moved to the code standards.

**A red only CI's OS shows is probed on CI's runners, with the
suspect switched on and off, not rerun.** Start from what changed in
that system's code the day before the red first came.
- EBADF on plain file reads, writes and closes in internal/sessions was
  red on macOS CI from 11-13 to 11-16 and filed twice (#6368, #6785).
  mote and mica run macOS 27 and never showed it. The day before the
  first red, 6f3e76626 had made the FSEvents stream with
  kFSEventStreamCreateFlagWatchRoot. One probe run on macos-14, -15 and
  -latest (#6795), with the flag on, off, on, off, gave 916 EBADF on and
  0 off. 0522bf84f dropped the flag.
- A system flag that watches more than it needs is a cost: WatchRoot's
  one job (word of a root renamed) is an os.SameFile on the next Watch.
- 12-10: 3273233ae5's new TestWatchOpensOnlyWhatItFollows counted
  descriptors with os.ReadDir("/dev/fd") and passed on mote (macOS 27).
  CI runs macOS 26, where a kqueue's /dev/fd entry can't be lstat'd, so
  it was red on the next two main runs. A 15-line probe on HQ (macOS
  26.2) showed it at once; fc5470a032 counts names only. A test that
  reads a system folder (/dev/fd, /proc, devfs) is tried on CI's OS
  version before it lands, or names that version as not tried.
- Seen 2× (2026-11-16, 2026-12-10).

**A CI cache change is judged on the second run after it, by its
post step, not on the first run's save.**
- e1910806b (11-30, #6903) gave each test part its own Go cache keyed by
  go.sum and was called working when the first run saved it. The next
  run restored it and its post step said "Cache hit occurred on the
  primary key …, not saving cache": a key that changes only with a
  lockfile is saved once and frozen, so each run built everything
  changed since. setup-go's cache had sat at its 11-29 save the same
  way. 330f946dc saves each part anew on main.
- Before adding a save, check the repo's cache limit
  (`gh api repos/OWNER/REPO/actions/cache/usage`); at 10GB a save per
  run pushes out other workflows' caches.
- Seen 1× (2026-11-30).

**Windows CI only compiles the tests, so a Windows-only red shows
nowhere** is in the code standards since 12-11 (criterion 3). See
[Moved to the code standards](#moved-to-the-code-standards). One habit
from it (11-16): filed is not owned. Before naming a Windows red as
filed, read its issue: if nobody has it and the fix is small, it is
yours (#5928 sat six days; it was a one-line test fix, 5bd13b802).
A red left standing also hides the next cost laid on it. #6071 (11-11)
named four internal/sessions tests red on Windows, and no one took it
for seven weeks. fdba8769dc fixed two of them on 12-30 without saying
so on the issue. Meanwhile TestCCListingKeepsItsNames went from 12159
allocations to 21221 when 50d88f17ce (11-14) asked a per-file check
whose os.Getenv allocates on Windows only; a test already red could not
go red for it. ed2d6c23ef took both costs out on 01-01.
On 01-01 three Windows reds that had their fix on hand were read to
their last comment and taken the same day. #5341 had skygunner's patch
since 11-08, and #9781 and #9756 had Bella-rab's since 12-11:
`passing` knew only Unix's words for a lost connection, the class the
code standards already name for a refused one (#805), and it missed
Unix's own "software caused connection abort" and "no route to host"
as well (99a2941b9c, 8c1f91bc7e, 7a66a4da02). #4446 (10-30) was one
ToSlash on a link's target (01e2c0786e). The same day 98648377f4
(#5338) gave a new test its own home through HOME alone, and seven of
its eight cases were red on Windows, where the home is USERPROFILE's;
the two tests above it in the file set both (1931eaad44). A test that
moves HOME moves USERPROFILE with it.

**What telemetry sends is an allow-list, and a change to what is sent
re-derives every place that discloses it.**
- 169c23c1 sent `omp#` profile ids and the user's own model ids, which
  aren't in the public catalog (fixed in 2cdae80a: only known ids are sent).
- 7d663a27 sent each partner's daily counts, while the READMEs' Privacy and
  the site's "What does magpie send about me?" still listed what was sent
  before (b4aa62af).
- Grep the READMEs (en, zh) and site/public/docs (en, zh, ja) for the
  privacy text in the same commit.
- Seen 1× (2026-10-08).

**A test waits for the state it checks, not for an earlier step of
the same start.**
- TestServingGatesTools waited for the gateway's listener and then read
  the tool gate at once. ListenAndServe sets the listener first and takes
  the gate later, after loading rests, acks and groups. On a loaded mote,
  a full -race run of internal/gateway checked in that gap and went red
  (#6016). With a 300ms pause injected there, it was red 3 of 3.
  6fa02550a waits for the gate itself.
- Before waiting on a "ready" sign, read the code that sets it and check
  that what you assert is done before that sign, not after it.
- Seen 1× (2026-11-11).

**A body written "to be rewritten at ship" is rewritten before the
push.**
- b9f8548d2 (11-10, account export, 1,037 lines; it writes live sign-ins
  to files) went to main with only "WIP commit before the full checks;
  body rewritten at ship." The rewrite never happened, so no record of
  what was run reaches git. This is the 10-15 SUITE_LINE placeholder
  again, in another wording.
- Before pushing, read each commit's body (`git log origin/main..`) for
  "WIP", "TODO", "rewritten" or a template's placeholder.
- Seen 1× (2026-11-11).

**A new file's name is checked against the tree before it is written.**
- 8fa91a852 (11-11) wrote its idle test to internal/agent/dsh_idle_test.go,
  which already held 544b91ca8's streamIdleTimeoutMs tests, and they went
  with it. 1c3056a2e put them back minutes later. ac2340d lost
  three tests the same way.
- Before pushing, `git diff --stat` a "new" test file: it shows
  insertions only. Deletions in a file you meant to create are someone
  else's tests.
- Seen 1× (2026-11-11).

**A test or build step that reads a dependency's source needs the
dependency on disk.** A runner's module cache is fresh, and holds only what
that OS's build fetched.
- 884dbdb2's TestTrayMenuOpenFrameIsWails read Wails' source through
  `go list -m` Dir. CI's fresh module cache hasn't unpacked it, so main was
  red on macOS and ubuntu for ~25 minutes (9b6b9966).
- d76f5646dc (12-11) copied Wails and go-toast out of the module cache in
  build/leandeps.sh for the release builds, and was run on mote, whose
  cache has both. go-toast is Windows-only, so a mac or Linux runner's
  cache never had it, and every release's mac and Linux builds stopped:
  v0.1.6189 to v0.1.6191 never published (#9823, fixed in 36452ae8cc).
- Run `go mod download` for it in the test or the script, or keep the
  bytes it checks in testdata. Before tagging a change to the release
  build, run it with an empty GOMODCACHE on each OS the release builds.
- Seen 2× (2026-10-10, 2026-12-11).

**A test of a checked-in data file checks that every line reads, never a
copy of its lines.** A change to the data then runs the tests that read
it.
- 85cdb3bb7 (12-01) added one alias line to site/contributors-aliases.txt.
  It ran aliases() by hand, not `node --test site/*.test.mjs`. credits.test
  pinned the file's three lines, so the cli (linux) job was red on every
  push after it. d60b43507 (11-29) had changed the same pin for its own
  line. 79d72db40 (#8535) checks that every line parses, none warned
  about or left out. It also unpinned `excluded()` from `[]`, which the
  first exclusion would have turned red.
- Seen 1× (2026-12-02).

**A check that a value is gone looks past text magpie generates** is
in the code standards since 11-16. See
[Moved to the code standards](#moved-to-the-code-standards).

**A test writes only under a folder of its own, and a fallback to the
working directory counts as writing into the checkout.**
- cf93be448d (12-30, #11907) added TestGenerateImageSendsTheVendorsOwnFields
  without the initialize its server needs for a root, so the server saved
  into the working directory, internal/imagemcp itself: three PNGs left
  untracked in the repo on every run (#12070, lyh0825). CI checks out
  afresh for each job, so nothing there showed it. af7a52206c gives the
  helpers' servers a folder of the test's own and fails a test that
  leaves a file in the package's folder.
- Run `git status --short` before and after a new test that saves a file.
- Seen 1× (2026-12-31).

**A script Settings loads runs in every mode the GUI has: the window,
the panel and gateway mode.**
- 22f2759d7 (11-11) added navpages.js, which read `$("#nav")` before
  checking the mode. The panel has no #nav, so each Settings draw there
  threw, and openAgentPrefs, which waits on that draw, opened no sheet
  from the panel's menu. agent-prefs was red in both engines and all
  five languages for two days. #6139 got two "seen again" comments and
  a duplicate (#6311) before 41e330bdf fixed it.
- Run the GUI files that open Settings in the panel too (`?mode=panel`),
  and read the `pageerror` stack before calling a timeout load.
- Seen 1× (2026-11-13).

**A form's name and its control are lined up by the row, never by a
padding guessed for one kind of control.** Every editor grid (`.editor`,
a dialog's body, Advanced's rows, Connect) sets its rows on their first
baseline; a control with no text of its own (a switch, the icon box)
carries a text line at its middle. A row that starts with a text field
is set at its top instead, its name on the field's line (`--field-h`):
WebKit lays a baseline row out again on every layout, and a focused field
laid out again scrolls the page back to itself. `form-align.test.cjs`
measures every label beside its control, in every editor it opens.
- The owner, 11-12, a second time: Free for me and Redaction sat 4-5px
  under their ticks. Labels had `padding-top: 5px`, right for a 29px
  input only; the icon row was 5px off, Extra body and every tick too.
- A baseline row never takes its baseline from a scroller: at 520px
  Connect's options wrap instead, since WebKit grew the row 6px each time
  their scrollbar came and went.
- A new kind of control in a form row runs form-align.test.cjs, and a new
  editor is added to it.
- Seen 1× (2026-11-12).

**A guard test reads what it guards from the code, not from a list
kept by hand.**
- old-webkit's check that every script is loaded by index.html exempted
  lazy files through a hand list. headerpresets.js (0d0462d4a),
  navpages.js and pasteread.js were each added without joining it, so
  the test was red on main for a week (#6030) and every GUI run's record
  cited it. 4b8c5948e reads the exemptions from the scripts'
  import("./x.js") calls, and an unimported file still turns it red.
- Done right on 11-17: tui_zh_named_test.go and library_named_test.go
  in internal/agent read the other package's files, so the change that
  adds a label or an agent goes red in its own run.
- Seen 1× (2026-11-17).

**A guard that needs no browser runs on CI, or it guards nothing.**
- nav-timeout.test.cjs reads the test sources only, yet CI ran no GUI
  file, so it was red on main from 11-06 (#5425, 4 files) to 11-18 (24
  files): every new test copied a 5s default, and each push's record
  cited the red. skygunner's patch for the first nine sat on the issue
  for ten days. 549813abb fixed all 24 and runs nav-timeout, i18n-keys
  and i18n-en-no-cjk in test.yml's Linux job.
- A guard test written for a class of mistake goes where every push
  runs it. A patch posted on an issue is taken, with credit, before
  another "seen again".
- Seen 1× (2026-11-18).

**Playwright's WebKit is not WebKitGTK.** A GUI change with motion or a new
browser API is tried in the real Linux app too.
- 18e82adc6 (10-11) traded the layouts in a view transition. The GUI suite
  passed in WebKit, but under Wayland magpie turns WebKitGTK's compositing
  off, and WebKitGTK 2.52 crashed in the transition and froze the window
  (f5dd4d604, a reporter on X).
- Seen 1× (2026-10-12).

**Two paths are compared with links followed on both sides.**
- 3bb9575dc followed the rtk path's links and compared it with a winget
  record read as written. macOS's /var is a link to /private/var, so
  TestRTKWingetFolderWithoutRecord was red on mote (#6127), and the same
  mismatch sat in askWingetOwns: an rtk under a junctioned folder read as
  not winget's (a1961f5ca). The test's own expected path was the link too.
- When one side goes through EvalSymlinks, so does the other, in the code
  and in the test's want. Run it where the temp folder is a link (macOS).
- Seen 1× (2026-11-11).

**A path check in a test expects what the code writes, in the file's own
encoding.**
- TestPluginImportCarryOnOffRemove wanted filepath.Join's all-backslash
  path in raw JSON. The import replaces ${CLAUDE_PLUGIN_ROOT} as written
  (`C:\...\acme-kit/scripts/lint.sh`), and JSON doubles each backslash,
  so it was red on Windows only, where CI runs no tests (#6065, fixed in
  ff11275ae).
- Seen 1× (2026-11-11).

**A fix that keeps something past a collection keeps its siblings
too.**
- #2278 took dirent's listings out of a sync.Pool, because "each
  collection emptied the pool before the next folder was read", and
  left the 64 KiB read buffer beside them in one. A collection, a Get
  on another P or -race's dropped Put made a new buffer inside
  TestListingsOfDifferentSizesMadeOnce's 64 KiB window, so it went red
  on macOS CI (#5990). The issue sat 19 hours with no owner before
  6b31147b6 kept the buffers the way listings are, with two
  collections in the test's window: red 5 of 5 on the old code.
- Seen 1× (2026-11-11).

**A release step that waits on a vendor has its own timeout-minutes.**
- notarytool's `--timeout 30m` bounds only its wait for Apple's
  answer. v0.1.3737's mac job hung in "Notarise and staple" for over
  90 minutes, under GitHub's six-hour job limit, holding a macOS
  runner; magpie's mirror job timed out waiting and the version never
  published. magpie-releases c856019a gives the step 45 minutes.
- Seen 1× (2026-11-11).

**A test's isolation cuts the read the build makes, not a command an
older build ran.**
- #2562's patch (ggbdpq, 10-16) put a stand-in scutil in testenv. Since
  sysproxy_darwin.go, a macOS build with cgo (every test run on a Mac)
  reads the proxy through SystemConfiguration, so no scutil ran and the
  computer's proxy still reached five tests until f42ae8f8d2 (12-31)
  cut it at readSystem, the one place every route reads it.
- Check that the isolation holds by injecting the value at the read
  itself, then watch the guarded test go red without the cut.
- Seen 1× (2026-12-31).

**Reproduce on CI's Go version.**
- #1184 couldn't be reproduced on go1.27.1 locally. CI ran 1.26.x, and the
  cause was a Go 1.26.8 segfault. Docker `golang:1.26.8` with
  `GOTOOLCHAIN=local` matches CI.
- Seen 1× (2026-10-08).

**A test that skips is not a test that passed: a package run on a host
whose tools on PATH are under the project's minimum says what it
skipped.**
- e6c3a625ea (12-23) raised testenv.MinBun to 1.5.0, and testenv.Bun
  skips a test when the first bun on PATH is older. On mote and mica
  that bun is 1.4.2 (~/.bun/bin) and on HQ 1.4.5, while 1.5.0 has sat in
  ~/sdk/bun-1.5.0 on mote and mica since 12-22. A run that doesn't put
  it first skips the 164 places a test runs plugins (60 in gateway, 65
  in provider, 14 in gui, 13 in plugin, 11 in cli) and prints `ok`.
  6eb338646c's "mote, whole packages … gateway green" ran none of them,
  and this review's own 2120s mica gateway run for 0258995370 skipped
  them too. With 1.5.0 first on PATH, #12113's red is there on mote at
  once.
- This review's first version of this lesson said mote and mica had no
  Bun 1.5.0, from `bun --version` alone, and asked the owner to download
  it. Look for what a host has before saying it lacks it.
- Done right: 98648377f4 (01-01) ran internal/provider whole on mote
  with Bun 1.5.0, 3,698 passed and 9 skipped, and said why each of the
  9 skipped.
- Run with `-v` (or `-json`) and count `--- SKIP` among the tests the
  change reaches: a skip of one is a test not run, and said as one.
  Before a host's run is evidence, check the tools it resolves against
  the project's minimums (testenv.MinBun, go.mod's go line).
- Seen 1× (2027-01-01).

**A new test is run by the runner CI runs it with, at that runner's
defaults.**
- e4134bcd7 (plugins, 01-02) added "a browser that will not leave is
  killed", which takes over five seconds by design: the guard gives a
  browser five after SIGINT. It had no timeout of its own, and CI runs
  scripts/ under `bun test`, whose default is 5 s (`node --test` has
  none). d2af71861's body named the red ("bun test 1.4.5 stops it at
  5") and shipped past it unfiled. The test job gates dist and npm, so
  publish runs 53244551283 and 53244945197 stopped at that one test,
  and trae 0.2.126, inkstone, meoo and the guard's other bumps reached
  neither npm nor dist until f86245c90 (#3242) gave it 60 s.
- A fix outside packages/*/package.json doesn't start publish.yml. What
  it held back goes out only with `gh workflow run publish.yml`
  (53246161242 put all ten bumped plugins on dist and trae 0.2.126 on
  npm).
- Time a new test that waits, and give it a timeout past its own waits
  when that is longer than the runner's default.
- Seen 1× (2027-01-02).

## Concurrency and tests

**A check that reads a value and then how much of the work that value
holds reads both under the lock that moves them.**
- The near-cap check read an account's usage, then how many turns that
  reading held (lanes.inReading). A turn near the cap read the usage
  again and raised that count outside the check's lock. Another
  session's check, landing between its two reads, paired 80% with the
  7 turns that only 88% held. It saw room that wasn't there and let an
  eighth four-point turn in, to 92% of a 90% cap. That is #9237 at /6,
  three days after e4f8532fcc fixed /3 of the same test by another
  route. The trace caught the torn pair at once; logging by hand hid
  it, and so did fresh processes. readTold now counts under the check.
- The first test for the fix slowed the usage read to widen the gap.
  It stayed green with the lock taken out by hand, so it guarded
  nothing. The test that stayed holds the check after it has read the
  usage, and is red at once without the lock.
- When a fix closes a flake, ask what other interleaving reaches the same
  wrong pair before closing the issue.
- The same day, the other side of it: a reset is a write to what reads
  see. sessions.Reset cleared most of its caches under their own locks
  before it took mu. Turning gateway mode off forgets twice, the second
  time late from ownTurned's goroutine, and that Reset landed inside the
  next listing and emptied the folders it read. The Sessions page then
  listed none of this computer's sessions (#7064's line 237, CI run
  48393898412). Reset now takes storeMu, as Delete and the moves do
  (5afa59eee0). A reset or forget takes the lock its readers take, not
  only the one its own fields have.
- Seen 1× (2026-12-10).

**Randomness added to a timing decision is a variable a test can set, and
the tests run each order it can pick.**
- 1e01bcfa52 (12-07) spread each overload rest ±20% at random, so two
  rested members could come back in either order. Its record ran the
  related tests -count=3. TestGroupWaitsOutEveryMemberOverloaded was red
  about 18% of the time, so three greens in a row came about half the
  time. CI went red at cd85c27616 (#9367).
- The less common order was a real gap: b came back first and was asked
  again. a was then the last one left with its rest not over, and the
  agent got 529 while a was back a moment later, inside the group's 60s
  patience. 83254cd945 asks such a member in a round of its own, and
  `overloadJitter` lets TestGroupAsksAMemberBackAfterTheRound run both
  orders. The b-first case is red 10 of 10 on the old code.
- When a change adds rand to a path, list the orders or values it can
  produce, and test each one with the randomness set by the test.
  -count=N on a random path only shows that a common outcome passed.
- Seen 1× (2026-12-07).

**What a child process says is kept by the reader that reads it, not by
a loop that may already have returned.**
- 531153f250 (12-11) kept the state of Claude Code's printed link in
  the loop that waits for a sign-in's link. A sign-in that isn't away
  leaves that loop once it has the opened link, so a printed line read
  after it was never kept, and a code#state with another sign-in's
  state was typed into Claude Code instead of refused. Its record ran
  the package on macOS, where the printed line came first; ubuntu CI
  went red at 4049a5359e. dc0802b650 keeps it in the output reader.
- For two lines a process prints, inject a delay before each in turn
  (a sleep in the reader) and run the tests both ways. A wait that
  returns on the first of two things leaves the second to someone.
- Seen 1× (2026-12-11).

**A test leaves process-wide state as it found it, and a red that comes
only in a shuffled whole-package run is found by that run's seed.**
- CI's provider run (-shuffle, -count=2) went red on three tests from
  one seed, each on origin/main too (12-09). All three were state an
  earlier test left: ForgetCopilotForTest reset every Copilot cache but
  copilotRefusals, so a 401 for signIn's shared gho_x signed the next
  Copilot test out for five minutes (7f393fe295; five tests red under
  -shuffle 4 and 5). TestNoteCodexCreditsKeepsThem wrote settings into
  the package's HOME, and its own second round read them back
  (e7d8da17b1). TestCodexSubagentModelsKept measured a path
  that copies os.Environ, whose slots grow with every t.Setenv the
  binary has run (8e35643da8, #5435).
- A reset helper names every cache of the thing it resets. A test that
  writes settings or files gets its own HOME (ownHome), not isolate
  alone. An allocation or timing bound measures only what it is about:
  subtract a shared path whose cost grows with the run's history.
- Reproduce with CI's seed on the whole package
  (`-shuffle=<seed> -count=2`), then narrow it with `-run` and a few
  seeds. A diagnostic before a fix: the stamp printed unchanged showed
  nothing was rebuilt, which ruled out the first guess.
- Seen 1× (2026-12-09).

**An allocation count starts once the process's own background work is
over.**
- testing.AllocsPerRun reads runtime.MemStats, which counts every
  goroutine. On macOS testenv.Main runs the ten stand-ins once each in
  the background, so jsonread's TestStringAllocatesOnce, a fast
  package's test, counted their allocations now and then: "2
  allocations for a string, want 1", the only red of a full run on
  mica and 1 of 3 runs alone (#12121). 46ae1696f4 added
  testenv.AllocsPerRun, which waits for the warm-ups first. The other
  224 calls in 24 packages under testenv still count them (#12122).
- An allocation bound in a package whose TestMain or init starts work
  waits for that work, and runs -count=40 on the system that starts
  the most of it. Slow that work down on purpose to see the count hold.
- Seen 1× (2027-01-01).

**A wait for work a test leaves running reaches every package that
starts that work.**
- b684308c61 (#3174) counted the allowance and usage reads a call leaves
  running (readsOut), so a test waits for them at its end. The count was
  unexported, so only internal/provider's tests could wait. The gateway
  starts the same reads (restingOf -> KeyAllowance). On 12-07 a read that
  TestRenewalAsksAVendorTimedRestOnce left running raced
  TestAntigravityModelTest's swap of http.DefaultClient. -race CI went red
  at 21de60f8b9 and b28dce87a0 (#9373, 4ab972cc26).
- When a test hook guards background work, grep for every caller of the
  function that starts the work, outside the package too. Export the wait,
  and call it from each package's shared test setup.
- The same day, a diagnostic: 830df8b205 (#9282) made a test folder that
  can't be removed list what is left and who writes it, but only setup's
  folders used it. The next red, at b71be2eb56, came from
  claudeMadeFirst's plain t.TempDir and said nothing (ce541c9ddc). A
  helper that catches a class goes into every shared setup the class
  reaches: here fresh, with about 1800 callers.
- Seen 1× (2026-12-07).

**A check and what it counts are one step, and a reading counts what it
had when it was taken, not when it is looked at.**
- #6958: TestCapHoldsUnderParallelSessions went red on ubuntu CI at 93%
  of a 90% cap. A turn found not near its cap was counted on the account
  only once it took its lane, so turns checking in that gap passed
  together. The account's usage came from replies that began while a
  round was out, so the reading lacked that round. turnSpends still took
  every turn come back as read, and halved what a turn spends.
- Widen the gap in a test hook to find such a red, not by rerunning. A
  hook placed inside the lock it is testing hides the gap: the first
  cut's test was green with the fix taken out.
- Seen 1× (2026-11-17).

**A change that starts goroutines runs its packages under -race before
it lands.**
- a2804582a7 (12-11) started goroutines in ToldOwner and relayTold
  around a package-level sync.WaitGroup, and its record ran
  `go test ./internal/gateway/ ./internal/provider/` on mote without
  -race. relayTold's Add(1) from zero could run while ToldOwner's
  goroutine sat in Wait, which WaitGroup forbids, and a timed-out
  ToldOwner left that Wait behind for the next call. ubuntu's -race job
  went red at 20c5993ee1 (run 48777228493, #9848).
- A WaitGroup is for a known set of goroutines, started before Wait.
  Work that can start at any time is counted under a mutex with a
  channel closed at zero.
- Seen 1× (2026-12-11).

**A test that runs differently under -race is run under -race before
it lands: one made heavy is timed against the race step's 8 minutes,
and one that shrinks its input under raceOn still meets its floors.**
- 2ce773d823 (12-31) gave each of TestDeepVendorReply's 120 cases a
  million levels of JSON. Its record ran them on macOS without -race.
  CI's race step runs internal/gateway in chunks with
  `-test.timeout=8m`, and the test had run 7m44s when its chunk timed
  out (run 52946968037, #12055). On mica under -race, a quarter of the
  depth still took 720 s for it and TestDeepRequestBody together.
- 9ba8a53f91 skipped both under -race: 262,144 levels with an 8 MB
  stack still timed out on a busy Ubuntu machine, and a stack that runs
  out isn't a race. Size such a test to what proves the limit, or skip
  it under -race when its guarantee isn't about races, and time it with
  `go test -race -run` before pushing.
- d81eb8f53a (01-02, v0.1.8274) added the `https://<token>@host` rule
  and left its matches to TestSpotsFindWhatTheTextHas's random texts:
  150,000 of them without -race, 10,000 with it (`if raceOn`). Its
  record ran internal/redact whole on macOS without -race. The seed is
  fixed, so ubuntu's race job was red on every run with "rule 99 TOKEN:
  only 6 matches looked at" (run 53285271144) until 8d949deda0 gave the
  rule texts of its own. A rule added where a test counts matches gets
  its own texts, not the random ones.
- Seen 2× (2026-12-31, 2027-01-02).

**A goroutine that outlives its request takes the swappable values it
reads when it starts.**
- #8873 (12-03): ubuntu's -race job went red twice in a row on
  TestFactoryStandardOutLeavesCore. Its swap of `awaitAllowance` raced
  a narrowWhenRead goroutine that an earlier Codex test had begun and
  never waited for. Every test that swaps the var waits on `narrowing`
  for its own goroutines; none waits for another test's. The issue was
  filed "not taking it" with the subtest named as the reader, so the
  first fix to reach for (wait in that subtest) would have missed it.
- A `var x = pkg.Func, swapped in tests` read off the request is a race
  with whichever test swaps it next. Hand the goroutine the value when it
  is started, and test it with a swap that doesn't wait.
- Seen 1× (2026-12-03).

**A test that passes alone and fails in the full run is reading state an
earlier test left, and a user's long-running magpie holds that state
too.**
- #8824: TestClaudeCodeTemporaryAuthErrorIsAskedAgain was red in every
  full gateway run on 12-03 and green alone, and got four "seen again"
  comments, two calling it load. The cause (b57b58f47e): earlier tests
  left a kept 5h window for the account, every Claude reply then carried
  its `-reset` header, and retryAfterSaid read that as "try again in
  hours". So any real Claude account with a kept window never retried a
  passing 5xx. The flake was the only sign of a user bug.
- Reproduce it with the order that fails (the files before it, by
  -run), find the state, then ask what a user's process holds after the
  same calls. Clearing the state in the test alone hides the bug.
- #9470 (12-13): TestReadingKeepsARefusalsRest was red on CI and in the
  gateway's neighbour run, green alone. Its waitUsed(100) polled
  Allowances until it said 100, and an earlier test had left 100 there,
  so it returned before its own reading came back. That reading then
  saw the next value (80) and weighed it against the 0% another test
  had left in usedCache.seen, so no renewal was told. c28187541a waits
  through ReadUsageNow for a reading begun after the ask. A wait helper
  waits for the event it starts, never for a value: leftover state can
  already match it. Found by logging the cache's reads in the failing
  run, not by rerunning.
- Seen 2× (2026-12-04, 2026-12-13).

**A fake vendor answers when a vendor would, not when magpie's client has
heard back.**
- #8220: TestSearchQueueKeepsCodexAlive/silent's fake queue waited for
  its client's `Do` to return before it spoke. While a vendor is silent,
  magpie writes its headers only on a watch tick, so the fake waited on
  the tick and the tick on the fake. On a loaded runner the first tick
  came after silent's 40ms bar, the try ended before the fake had said
  anything, and the test went red with pings=0; on time it passed only
  on magpie's own 504 framing. A faster tick and a wider bar didn't help
  (L0NE-6 on the issue). fab885c744 lets the fake answer at once; it
  was red 5 of 5 with a 100ms tick injected before and green 8 of 8
  after.
- A fake gated on what the code under test sends back can deadlock with
  it. Gate it on the test's own steps, and break the timing by hand
  (a slower tick) to see which side waits.
- Seen 1× (2027-01-01).

**A fake or child process a test starts ends when the test does**, and
**a timing test leaves room on both sides**, are in the code standards
since 10-11. See [Moved to the code standards](#moved-to-the-code-standards).
Two habits from them:
- After a test times out, check `ps` for its binary. An orphaned
  gateway.test spun at 96% CPU for 30 minutes. Size -count to -timeout; a
  timeout panic is not a hang until its stacks show one.
- Reproduce a timing flake by injecting the delay, not by rerunning until
  it fails (0f8e4ebc, 229ce19a, 9e35eef3).
- A `-race` run of a package is also shuffled (`-shuffle=on`), and a
  timer a test arms is stopped by the test, not only forgotten. 12-10:
  maskrec's checked tests flushed by hand, flushChecked forgot the
  timer Checked armed without stopping it, and it fired five seconds
  later in another test's sandbox, or between two in the real config
  folder. 35ef0196f7 ran `-race -count=3` unshuffled and passed; the
  shuffled run was red at once (716d9597f6). CI races only gateway
  and redact, so a race elsewhere shows only when someone looks.
- Wait for the state, or count what the test is about, never a duration.
  On 10-14 five tests went red on CI for a fixed wait:
  TestClaudeRunEndsAfterStructuredOutput (c4c3cafa2),
  TestAgentGoneInTheRetryPause's 100ms (b8070cc6c),
  TestCanceledRequestRestsNobody's 50ms (685521888),
  TestProviderListReadsSettingsOnce's 2s bar, now a count of parses
  (a36319d60), and TestCursorEditorCopiedOncePerChange's 100ms linger
  (2efb71ea0).
- 12-01: one macOS CI run (46570658711, a library-only change) had
  three such reds in internal/plugin and internal/gui. A 15s hook budget
  that also counted the host's start (#8416): 0659dc66f had warmed the
  host for the default-budget test and left its slow-recall sibling, so
  "a fix reaches every sibling" was missed too (34b93f6d4). A 2s GET
  that read a slow answer as "reached pid 0" (#8419, 5627aa0b8). A 1.5s
  margin over a 3s hook meant to show two accounts listed side by side
  (#8420); 8df38f7ee has the hooks wait for each other and write down
  whether they met, red with the listing made serial by hand.
- 01-02: TestCleanVersionWhileNPMIsSilent (12-24) checked that npm was
  asked for the version, but the ask goes out on its own goroutine and
  is cancelled once the install returns, and the test's grace was 10ms.
  On macOS CI at 288191aabd the branch's tarball came first and the ask
  was never sent (job 164865977886). A 100ms sleep before the ask made
  it red 3 of 3 with CI's message; 1785cae515 holds the tarball until
  the fake npm has the ask. A check on what a goroutine does waits until
  it has done it, not until the call that started it returns.

**What a started process's reader goes by is set before the process
starts, not after the call that started it returns.**
- #6887 (11-16): claudetui's shim began holding a reply only once send
  woke up after the transcript reader counted the row, and the reader
  wrote the row out first. TestShimCutMessageIsUnpastable, added by
  efb62fe90 (community), went red on CI three runs in a row before
  anyone took it. A 50ms sleep before the check turned it red 3 of 3
  with CI's output; 4c6c3a453 begins the hold on the reader's side.
- 11-17: the Claude bridge set a run's tools after `start` returned,
  while Claude Code was already running and its output was being read.
  On a loaded ubuntu runner the first tool_use was read with no tools
  set, and a deferred MCP tool was handed over cut
  (TestClaudeBridgeHandsOverAnUnloadedMagpieTool, run 43919594403).
  A 50ms sleep before the assignment reproduced it 3 of 3; 43d9aae09
  sets them before launch.
- For each field a goroutine reads, ask which goroutine writes it and
  whether the reader can run first. "Green 30 of 30 locally" is no
  answer; inject the delay.
- 12-11: b69d71ccb2's TestInstalledAppNamesItsCalls set the package's
  appOfPid hook after processServer had started its server. The
  request came from curl, another process, so nothing in Go ordered
  the write before the handler's read. -race saw it only when the two
  goroutines shared no lock in between: green on b69d71ccb2's own run,
  red on the next one's (61933dfb62), 1 of 30 on mote. 83fbe2d7e5
  hands the lookup to the helper, which sets it before Start. A server
  or a process in another binary is a reader that has already started.
- Seen 2× (2026-11-17, 2026-12-11).

**A helper that gives a test a new HOME also stops what an earlier test
started under the old one.**
- #6761 (11-15): TestRemoveListedAccountLeavesHiddenNamesake was red in
  full runs and green alone. TestPluginEmptyKeyKeyAsked, 1779 tests
  earlier, started a real plugin host and left it up; plugin.SignOut
  asks a running host, whose files were the earlier test's HOME, so the
  remove landed there. A bisect on mote found it. 248edad80 has
  claudeHome stop a running host before and after each test.
- The same class as the second half of #2449 (10-15) and #2702 (10-17):
  "plugin hosts outliving their test's HOME". It was fixed per test
  then, not in the helper every test goes through.
- When a test is red only in a full run, bisect the tests that run
  before it (`-run '^(first half|Target)$'`) instead of rerunning.
- 11-27, twice. fakeReach began each internal/agent test with
  `reach.m = nil`, while a reach probe an earlier test's Drift started
  was still out; its answer wrote into the nil map and panicked the
  whole package on ubuntu CI at a233f85b2 (5456743b7: reachForget waits
  for it). pageHome's last read started a chunk write that outlived the
  test (#4390, red on macOS CI since 10-29): the write reads HOME when
  it runs, so it landed in the testenv HOME once `t.Setenv` gave it
  back, or in the TempDir as it was removed. Its cleanup now waits for
  requestDiskSaves before HOME goes back (bcb683af5).
- A cleanup registered after `t.TempDir` and `t.Setenv` runs before
  them; that is where a helper waits.
- 12-14, twice more in internal/agent. fakeWSL reset its listing while
  a refresh an earlier test's wslDistrosWithin had left in the
  background was still out; it wrote its empty listing and a fresh time
  after the reset, so TestWSLAgentIDFound found no distro on macOS CI
  (#10083, de3f8795ec: the reset waits for it, under the refresh's
  locks). TestClientsAskNoWSL put wslRun back in one cleanup and let its
  hung fake go in another registered before it, so wslRun went back
  while the refresh still read it, a -race red on main (5170ce4cb5).
  Cleanups run last-first: the one that lets background work go, waits
  for it, then puts the swapped values back is a single cleanup.
- Seen 3× (2026-10-17, 2026-11-15, 2026-11-27); moved into the code
  standards' "Whatever a test starts ends when the test does".

**A test that gives itself new folders also drops what the process
loaded from the old ones.**
- #8705 (12-02): TestDreamDefaultReasoningThroughGateway's "levels
  unknown" case set a fresh XDG_CACHE_HOME but never reset the catalog,
  which is loaded once per process (cleared only by catalog.Reset). A
  DeepSeek list an earlier test left loaded gave deepseek-v4.1-flash its
  line's levels, so the first request asked one. Red in full runs on
  Linux, then on macOS CI (46970854310); green alone. Loading the
  DeepSeek fixture before the case turned it red with CI's message;
  88a2ce179 resets the catalog at the start and end of each case.
- A case asserting "nothing is known" about a real model's name is the
  one the leftover state reaches: a made-up id (m1) borrows nothing.
- Seen 1× (2026-12-03).

**A request the page sends on its own is looked for in every GUI test
that counts the page's requests, before it lands.**
- 4623f5419 (11-10) had every Settings draw send `GET
  /api/settings/https`. GUI tests count anything under `/api/settings/`
  as a write, so checkin-now-account and panel-shortcut went red in both
  engines and every language (2 of 42). Its record ran chosen GUI files
  and called the reds "the same at base". Fixed in 47ce008da, which also
  stops the request on draws that show no HTTPS rows.
- 80a315a70 (11-14) sent `POST /api/page-away` when the page is hidden.
  WebKit fires that mid-test, and agent-bulk-visibility's count read 6
  for 5 in WebKit until 38e60d744. e430e2750 had made the same fix for
  `/api/update/using` on 11-11, file by file.
- Both helped leave #6709 at 111 red files on main. With half the GUI
  suite red, a commit's "the same reds on main" says nothing about its
  own change.
- Grep `internal/gui/tests` for files that count posts or writes
  (`posts.push`, `'write'`, `startsWith("/api/settings/")`) and run them
  all. A route the page calls on every draw also costs a request per
  draw; ask it only while what it fills can show (#6781).

**A new row in a list the page draws runs every GUI file that names
the row it goes beside.**
- e5017451cb (12-07) put context-mode in the Library sidebar after
  billion-context, and ran library-groups, library-sections,
  library-ctxmode and six more in both engines. library-loading lists
  the strip and stopped at billion-context; icon-text-align measures
  every glyph beside words, and the new mark sat 0.25px low. Both were
  red in both engines for about five hours, until 7f4147a6e1.
- `grep -ln billion-context internal/gui/tests` finds library-loading.
  A new glyph beside words also runs icon-text-align.
- Seen 1× (2026-12-07).

**A change to a script runs every test that loads that script by path,
not only the ones that open its page.**
- 0bf45b2a2b (12-12) had the routing plugin's client.js make the found
  groups' fold head as it loads, with `el(...)`. It ran 198 GUI files
  that open the groups page. group-index and group-search-cache don't
  open a page: routing-group-source.cjs reads client.js and runs its
  pieces in a vm, which had no `el`. All three group-index tests threw
  "el is not defined" for about a day and a half, until b2756449c2
  (12-14). CI's browserless step runs only three named files, so
  nothing showed it.
- `grep -ln 'plugins/routing/client.js' internal/gui/tests` finds the
  harness; then grep for the harness's own name to find its tests.
- Seen 1× (2026-12-14).
- When a cause is suspected for many reds, measure its share (the same
  files with and without it) before saying so on the issue. The
  page-away beacon was first named on #6709 as the likely cause; with
  and without it, 30 of the files gave 640 and 641 reds.
- Seen 1× (2026-11-15).

**A row added to an editor runs every GUI file that opens that editor,
not only the files named for the row.**
- 5bcdf706d (12-02) added the Review row to the Routing group editor and
  ran group-review, group-redact, group-classify-prompt and i18n-keys.
  The editor grew, so the Routing view ran past an 1800px window in
  chromium en, and menu-input-scroll went red (#8605): a native scroll
  after the click, put back three times by the click hold, was given
  back by `puttingBack` as unheard wheels and closed the menu. The same
  scroll moved 1px at its parent.
- 97 test files match `rt-gedit`; a change to the editor's height runs
  them all in both engines, or the whole suite. A test that passes only
  while the page fits its window shows the page's behaviour on a shorter
  screen, so the issue says so rather than the window being lengthened.
- 590388a42c (12-27) had the editor read `d.ruleOnly`, a new field, and
  ran eight files, each on a saved group. A draft that isn't made from a
  saved group had no such list, so New group threw and showed nothing:
  routing-groups-back 15 of 15 red, back-forward and group-smart-create
  one each. The list in groupEditor that gives every draft its arrays has
  a comment about this very fault. A new field is tried from each way a
  draft is made (New group, from a model, market, Smart, a copy), and the
  body names the files left out, not only those run.
- Seen 2× (2026-12-02, 2026-12-27).

**A test that breaks a shared file puts its bytes back, and its cleanup
checks the write.**
- ea3dee96a (10-16) had TestFetchPrivateEntries write "{not json" to the
  gateway package's shared settings.json and restore it with
  `t.Cleanup(func() { settings.Save(was) })`. Save refuses to write over
  a file it can't parse, and the cleanup dropped the error, so the
  broken file waited for the next test that saved settings without
  fresh(t). TestRemoteMagpieAskedToFollow went red on ubuntu CI at
  836d074f1 (11-12), and the two tests run alone were red every time.
  aa744b9ed writes back the bytes it read, and reports a failed write.
- A cleanup that goes through the code under test inherits its guards.
  Restore with the bytes read before, or give the test its own HOME.
- Seen 1× (2026-11-13).

**A change to which tests share a process runs a pairing check on the
package-global state they leave.**
- 0dbdc7481 (11-15) ran internal/gateway's plain Test step in chunks as
  Race does, green on mote's 12 workers. On CI the chunks held other
  tests, and TestEffortChangeKeepsTheCache started held by a Codex
  usage-limit rest that six tests left in restingUntil (#6717): its
  helper set a home without fresh(t), and fresh only cleared rests at a
  test's start. 6e0b8113d clears them at the end too, and in every
  helper that sets a home itself; the six pairs were red before it.
- A green split proves only that split. Run each test that records
  package state with the one that reads it, in one process
  (`-run '^(A|B)$'`), and clear the state in a t.Cleanup where it is
  made.
- 01-02, in the plugins repo: 0d5856fcb's new sliced-scan.test.mjs
  imported agent-office's office.hooks.mjs for one pure function. The
  module reads MAGPIE_AGENT_OFFICE_PAGE, and starts a host, when it
  loads, and bun runs every test file in one process in no fixed order.
  When bun ran sliced-scan first, agent-office.test.mjs got its instance
  and wrote live.js into the package's own page/. Publish run
  53308534615 went red, so workbuddy 0.2.106 stayed off npm. d2bf6b5cc
  loads each in-process import under a specifier of its own
  (`./office.hooks.mjs?agent-office-test`), with the variable set.
  Bun sorts the files it is given: to force the other order, name a copy
  to sort first.
- Seen 2× (2026-11-15, 2027-01-02).

**A value put in a request's context lives as long as anything that
holds the context, a stopped timer included.**
- #5250: TestSocketTurnBodiesFreed kept 1 of 12 turn bodies in full
  runs. A `context.WithTimeout` under the request's context, cancelled,
  stays in an idle P's timer heap with its closure, and reached the
  request through the unrouted watch held as a context value and as
  the inflight's f.unrouted. 032340056 puts the watch behind a pointer
  unwatch clears and drops f.unrouted when it ends; the test is red
  with either half alone.
- Found by reading a heap path after a goroutine dump showed no
  holder, not by adding delays: a 300ms injected delay in the first
  suspect still passed.
- Seen 1× (2026-11-11).

**An allocation bar is relative to the same call at the small size.**
- TestAutoVisionDoesNotBuildListsAgain held searcherModel to a fixed
  50 allocations: 51 on Linux and 130 on Windows with the lists kept as
  meant (#5123). c1b8010a2 compares 400 models against 4, as the
  AutoVision half did, and is still red with the cache broken by hand.
- The same day TestDshRoundWithNothingChangedBuildsNothing's fixed 300
  read 421 on Windows CI. It now compares a settled round over 402
  models with one over 2; with the skip broken by hand that is 78375
  against 1780.
- Seen 1× (2026-11-11).

**A bar on one measure's share of another has room only when their errors
come from different places.**
- TestUploadPaceIsTheWaysUp (4114c8b70a) held the sending time the
  body's pace missed under 0.6 of the time the buffers still held when
  the body was written. Both are how full the buffers were, so the share
  has no room on either side: on a busy machine a stall early in the
  write takes the pace from buffers not yet full. It went red (#11518),
  a39dd68a0d raised the bar to 0.85, and it went red at 0.86 on ubuntu
  race CI (#11523, run 52816132691).
- A slow link with a queue four times the buffers' size made it worse
  (0.96 at most in 48 Linux -race runs, against 0.40), since what a stall
  leaves out grows with what can be filled.
- 83991eae6b checks each half for what it guarantees, each red 12 of 12
  with its half broken by hand: the pace is within 0.6 to 1.7 of the real
  one, and the sending told follows the pace.
- Seen 1× (2026-12-31).

**A new route or setting field is run against the guard tests that list
every route and field, not only its own tests.**
- f5e1b1091 (11-11) added POST /api/settings/context-cap-mode and
  Settings.ContextCapAll and ran `cli -run ContextCap`. The CLI parity
  test (#6102) and the GUI keep test (#6103) list every route and
  field, and both went red on main; its usage line also broke the help
  column a test checks (#6104). e0cadc312 added three /api/memory
  routes the same day with no parity entry.
- 11-12: 60fde6fb1 added POST /api/library/mcp-account the same way,
  and the parity test stayed red on main until 5a36e46d6.
- Run the whole internal/cli and internal/gui packages for a new route
  or field; `grep -n` the parity map for the route before pushing.
- Seen 2× (2026-11-11, 2026-11-12).

**When the whole suite can't run, the run picked covers every test of
the path the change reaches** (a CSS or JS change runs `go test
./internal/gui`) is in the code standards since 01-01. See
[Moved to the code standards](#moved-to-the-code-standards).

**A package-level value, regexp or allocation count is run against the
root package's and internal/testenv's guard tests.** `go test .
./internal/testenv` takes a minute, and TestInitLeavesLazyTables,
TestNoEagerPackageRegexps and TestNoAllocsCountedWithTheWarmUps live
there, not in the package changed.
- 01-02: efdc7a5ff2 made sendTools and agySendAllow at launch, and
  HubToolName ran the router's name pattern with them; ccb2140d34
  compiled codexVersionRe at launch. Both ran chosen gateway tests.
  TestInitLeavesLazyTables (216,040 > 200,000 bytes on ubuntu) was red
  on main under v0.1.8217 to v0.1.8232, TestNoEagerPackageRegexps under
  v0.1.8228 to v0.1.8230. a93d398ddd ran the root package and the
  gateway whole but not internal/testenv, so
  TestNoAllocsCountedWithTheWarmUps was red under v0.1.8229 and
  v0.1.8230. c9b6f89340 mended the last two and 0504fb95de the first
  (#12175).
- 11-11: 8b2fb6b08's package regexps skipped lazyre (d62220d43, above).
- An init that runs a regexp reads differently from run to run. At
  the red main mica read 173,944 bytes with GOMAXPROCS=1, three runs
  out of three, and 175,608 to 217,696 over nine runs with its 12,
  where CI read 212,576 on macOS and 212,632 on ubuntu, and Windows
  221,128. Build tags, the environment and the Go version changed
  nothing. Most likely it is the backtracker's 32 KB of match state,
  which comes from a sync.Pool kept per processor and is made again
  when the init runs on one whose pool is empty. Judge a budget by
  CI's number, or by the highest of several runs at the machine's own
  core count, never by one local run under the bar.
- Seen 2× (2026-11-11, 2027-01-02).

**A fix that adds an exception to a rule tests the rule still holds
where the exception doesn't apply, and updates the doc that states it.**
- fc8eb2d23c (12-06, this loop's own) fixed #9166: a slow last try now
  asks a member left out as resting a moment before it is asked again.
  Its run covered the red test only. Nothing showed that a group's real
  last one is still asked again on a new connection, and
  docs/subsystems/gateway-routing.md still said the last one always is.
  989463a953 added both, with each side broken by hand.
- The same fix was written twice: #9166's claimant had one ready but
  unpushed and hadn't answered the issue. A claim with work in progress
  says so on the issue; a taker asks once more before writing its own.
- Seen 1× (2026-12-06).

**What saves a file writes where it read it, not where a path names
it at the end.**
- #8960 (12-04): library.save() named library.json again at the write.
  A sync or read that outlived a hub-on test saved that library over
  the next test's, and TestWSLOwnFolderTargets found the hub on in its
  own library on ubuntu CI. dc8b5fdcac keeps the file it was read
  from; its test moves XDG_CONFIG_HOME between the load and the save.
- When a red shows state the test never set, look for a load, slow
  work, then a save that names its file again.
- Seen 1× (2026-12-04).

**A test that plays two processes runs the second as another process.**
A `t.Setenv` meant for "another shell" is read by every goroutine of
the one it runs in, a gateway it serves included.
- #8967 (12-04): TestServingWritesDownWhereItListens served with
  MAGPIE_ADDR pinned, then cleared it to ask what another shell is
  told. The gateway's follow loop read the cleared variable, moved to
  settings' 3425 and the note with it; red on ubuntu race CI, and on a
  machine with 3425 free it took the real gateway's port. 3ac8a88781
  starts the test binary again for the other shell; forcing the loop's
  look after the old Setenv reproduces CI's failure.
- Seen 1× (2026-12-04).

**A test that says it does what the user does calls what the user's
action calls.**
- #11663: TestQuietShowStaysBehind (3ff1b38e34, 12-01) ended "brought
  up as the tray icon brings it" with a bare `h.main.Show()`. The tray
  calls `ShowMain("")`, which makes magpie the active app. A Show from
  an app that isn't active stays behind the active app's windows. So on
  a shared Mac the test went red whenever another session's window
  covered the spot: 13 of 13 times, and 4 of 4 green without one. It
  was seen five times on 12-31 and 01-01. Its comments said "not on the
  cause", "seen again" twice and "Not taking it", and nobody listed the
  windows on screen. aad0e8ea49 brings the window up through openMain.
- Whether a window is in view (occlusion, `IsVisible`) depends on every
  app's windows on the screen. For a GUI red on a shared Mac, list
  what is on screen before calling it load.
  CGWindowListCopyWindowInfo needs no permission.
- Seen 1× (2027-01-01).

**Of two processes racing for one file, the winner is the one that made
a file with O_EXCL, not one whose remove or rename succeeded.**
- 7dd0c8d91b (01-01) had the start whose os.Remove of a gone run's
  marker succeeded write its line in app.log. Two removes of one file
  at once both succeed on APFS (14012 of 20000 pairs) and on NTFS (875
  of 3000), so both starts wrote it (#12148). The first fix renamed
  the marker to a name of each start's own: one winner every time on
  APFS, but on NTFS both renames succeeded 2995 of 3000 times. An
  O_EXCL create had one winner every time on both. 1491fa2735 makes
  `app.<pid>.run.said` with O_EXCL, as plugin/move.go's takeOver makes
  its `.take`, and clears one left a minute.
- Before resting a claim on a call's result, race it in pairs on each
  OS: a few thousand pairs of goroutines on one fresh file each.
- Seen 1× (2027-01-01).

**A new lookup of what this computer has installed is stubbed in every
test that reaches it, not only the new feature's own.**
- #8984 (12-04): 01e418f1ba and ddc68ac2ea had Air say "OpenCode isn't
  installed here" from a PATH and IDE-folder lookup. Air's own tests
  stubbed it; the every-agent drift and port tests didn't, so they
  passed on the machine the change was run on, which has OpenCode, and
  were red on mote's full run and on ubuntu CI. 733a49553b gives them a
  sandboxed OpenCode.
- Grep the tests that walk All() when an agent gains a lookup, and run
  them where the binary isn't (mote has no opencode).
- Seen 1× (2026-12-04).

**An allocation budget runs once under -race before it lands** is in
the code standards since 12-14: seen 12-09, 12-10 and 12-13. A run
promised for after the push is not a run ("A record is written once
its run has ended"). See
[Moved to the code standards](#moved-to-the-code-standards).

**A deferred write keeps the destination it was armed for.**
- redact's redact-sent save waits 5s on a timer and wrote wherever the
  package-level path pointed when it fired. Each gateway test points it
  at its own HOME, so an earlier test's timer wrote into a later test's
  folder during its cleanup. That red was filed three times (#9474, #9485,
  #9506, plus 920c7a474c's body) before aa395d6eaf (12-09) fixed it.
  testenv.TempDir's goroutine dump had named the writer
  (sentChanged.func1 -> FlushSent) on the first red.
- A timer, a debounce or a background flush takes its path when it is
  armed. When a global it reads changes, it is stopped or written first.
- Seen 1× (2026-12-09).

## Red tests and releases

**A dependency new to the build is built for every target the release
builds, before it lands.**
- aef73d9fce (12-23) put pion, Skydive's WebRTC, in the gateway. On
  Android pion reads the network interfaces through wlynxg/anet, which
  names net.zoneCache by go:linkname, and Go's linker has refused that
  since 1.23. magpie-releases' cli job failed the same way for
  v0.1.7221 (tagged 23:01) and the six tags after it, to v0.1.7227
  (23:32), and none of the seven published. 27515d9fa6 fixed it at
  23:38. CI's "cli (android/arm64, nogui)" job builds that target, but
  the pushes in between had cancelled its runs.
- A change to go.mod runs `make release-cli` (every target in the
  Makefile's TARGETS, Android included). After a release fails, the
  next tag waits until its run is read: seven tags in 31 minutes failed
  on one line of the log.
- Seen 1× (2026-12-23).

**Code moved into a lazily loaded file runs later and throws somewhere
else. Run every GUI file that reaches it, and fix a red your own move
made before the next push.**
- 373730856e (12-12) moved renderExcluded "unchanged" from app.js into
  excluded.js behind modDraw, to get under app.js's budget, and ran the
  three removed-sign-in files. builtin-places' fixture answers
  /api/providers without `excluded`. The moved loop now threw inside the
  import's promise, a page error, so 41 of its 61 subtests went red on
  main. An hour later b81e12edd1 listed it as red "the same on
  origin/main", "not filed from this session (no GitHub posting)", and
  shipped. f97fcd234c reads `providers.excluded || []`, as app.js's other
  reader of the field already did.
- The size budget sends more code into lazy files, so this will recur.
  A move changes when the code runs and where its error lands, so run
  the whole GUI suite after one.
- A session that can't post on GitHub fixes the red instead of naming
  it. "Not filed" in a body is not a record of a red; it is a red left on
  main.
- Seen 1× (2026-12-12).

**An injection that turns the old test red shows the cause could happen,
not that it did. Check it against CI's own numbers first.**
- e63902a75b (12-04) blamed another goroutine's burst for
  TestModelCountKeptWhileNothingChanged on ubuntu CI. An injected 5MB
  burst turned the old test red, so it shipped. CI then failed twice more
  with the same 238800 bytes a call, which a burst would not repeat to the
  byte. The cause was os.Environ() in the stamp, sized to every variable
  the test process ever set (4824111c37).
- A number that repeats across runs is deterministic: measure each part
  of the path on the failing side (here env, stamp, kept) before choosing
  a story. The first commit's body and the issue both said the wrong thing
  and had to be corrected.
- Seen 1× (2026-12-04).

**Flaky tests: find the cause.** "A test that fails on main is a bug to fix
now" is in the code standards. What the reviews found about finding the
cause:
- TestPluginSOCKSProxy timed out at 60s on ubuntu CI and was rerun as "load
  jitter". The cause (9a852ae9d, 10-15): the test freed a port for a dead
  SOCKS proxy, the netproxy bridge's :0 listen was handed that same port,
  and the bridge dialled itself under a one-minute read deadline. Found by
  injecting the reuse (60.03s red, 2.4s green after), not by rerunning. A
  port a test frees can be handed to anything next: d0ccbbebc fixed the
  gateway's proxy-down tests for the same reason.
- 12-02: the same reuse came back a third time. #7871 (3f62deaec)
  refused the offline verdict's dials of TestOfflineRestsNobody's freed
  ports and left the provider request going to them, so on ubuntu CI at
  1cdf1dac0 another test's FakeVendor got the port and answered 421
  (#8515). Each fix had mended the one test. 14d64793d fixed the helper
  every dead address goes through: `testenv.DeadAddr`, a port below
  every system's ":0" range. A dead address in a test comes from it,
  never from a listener the test closed.
- TestUnreadLoginsNotWrittenOver needed two writes inside one wall-clock
  second (a `.bad-<second>` name) and failed on Linux CI (237d216b). Test a
  name made from time.Now() across a second boundary.
- Before fixing a red CI run, `git log origin/main` for a commit that names
  that run or test. 85fd35ab and e34e53a1 fixed the same lost tail in two
  sessions at once.
- 10-07: 07e246e5 named 24 GUI failures as "the same on origin/main". Run
  alone on main, all 8 of their files pass, and so do the two the full run
  failed (api-key-theme, fold-show-grip). They fail only under the full run,
  and CI never runs the GUI suite, so nothing shows it. e95852e3 (#948) named
  TestCursor (Windows) and TestOTelRetryAfterBound the same way. Both pass on
  macOS main and on CI. Neither is filed.
- 10-08: 6ab4c16f fixed the run 0f8e4ebc had already fixed. bc7c62dc, #1216,
  a2a7fb11, 5d0c1dca and #950 each shipped past "fails the same on main".
- Done right on 10-08: #1184 found the Go 1.26.8 segfault behind its flake,
  and 30a8ce29 fixed its flake at the cause.
- 10-11: four commits named a red and shipped past it unfiled. b1396d23
  reran TestMaxRPM as load; it was a real gap (the vendor counted a late
  first request in the next request's minute, ce1ecaa4). 2305ab1f's dsh
  test and 20582866a's queued-stream test "pass alone"; both had causes
  (9c377231, 3f4287e6). db965824 said panel-usage "fails the same on
  origin/main 0a11b183", but 0a11b183 was hours old and f823a53d had fixed
  that test; on the real main it passed 3 of 3.
  - "The same on main" means on origin/main just fetched: `git fetch`, then
    name the sha you ran.
  - A red under load is a timing assumption a user will meet on a busy
    machine. File it, with its output, in the same commit.
- 10-11: two sessions again fixed one flake in the same minute (4caae1c8 and
  3f4287e6), and on 10-10 3a1ade97 landed while another fix of the same
  test was being written. Checking `git log` isn't enough while both are
  working; say on an issue, or file one, that you are on it before you
  start.
  - 11-14: again. TestInfoSaysMCPHub went red on ubuntu's -race CI at
    3dbbb173e with no issue filed. The review's loop wrote a fix
    (ListenAndServe waits for keepHubPruned) and spent a 30-minute
    gateway -race run on it, while another session wrote the same fix
    and pushed it as 49f49c41c. Neither said it was on it. The review's
    copy was dropped. File the red (or comment on its issue) before the
    first edit, and `git fetch` before a long run as well as after.
  - 12-30: again. TestCarries/tcp went red on ubuntu CI at c5a2a56337.
    The review's loop found the cause (a packet counted after its
    Write), but filed #11959 only after a pause put in by hand had
    proved it. That was already an edit. Another session pushed the same
    fix as dd5bc5a6e0 with no issue, minutes before. A fetch before the
    commit caught it, and #11959 was closed on it. The issue goes in
    first, with the CI output alone; the cause can be added to it later.
  - 12-31: both filed. #11993 and #11994 (the review's) were opened 12
    seconds apart for TestQuotaGroupsHoldOnlyTheirModels, each after a
    search that found nothing. bd9b04d9b8 fixed it five minutes later
    while the review's copy ran the whole provider package. A fourth
    day, so the rule is in the code standards' red-issue row now.
  - 01-01: the claim was there and wasn't read before the push.
    #12138 was filed at 16:37. The review said "Taking it" on it at
    17:00, and another session committed e376f519c2 at 17:03, with
    no word on the issue, and its push closed it at 17:10. The
    review's copy went on to run the whole plugin package on mica and
    the test on Linux; its fetch before the push caught the overlap,
    and the copy was dropped. Read the issue's last comment again
    before the push, not only before the first edit. Where the two
    fixes differ, try main's against your own reproduction before
    dropping yours: here the review's injected pause was 5 of 5 ok on
    main's test, so nothing more was needed.
- 10-12/10-13: #1794 got four "seen again" comments before anyone took
  it (fixed in 6ae6b3402), and #1543 was seen three times with no owner
  (097479dab). A comment that a red came back is not work on it: take it
  or say who has it. 31c1e3ab1 named 8 GUI files that "fail the same way
  on an origin/main 552e974f2 copy" and filed none of them; they were
  fixed one by one over the next day (searcher-pick, profile-in-use,
  library-mcp-tools among them).
- 10-14: reds named in a body and left unfiled again. 56fcd1dc2 shipped
  past a usage-ledger red that "passes alone". hhh2210's
  TestPluginSOCKSProxy red on Bun 1.4.3 was filed only by the review
  (#2207). b476dc5a9's Routing GUI reds on untouched main have #2252 and
  nothing else. A red gets its own issue, with its output, in the same
  commit.
- 12-03: the #2444 pattern again. #8606 was filed "Not fixed here; I'm
  not taking it", qq01-hub posted a working fork commit 8 hours later,
  and nobody took it until it went red on CI 22 hours after filing
  (b7b166d52 applied the patch as written). A filed red with a patch on
  it is the next thing to take, not a record.
- 10-17: the #1794 pattern on a second day. #2444 had ump45nose's patch
  for 22 hours while two sessions commented "seen again"; it went red on
  CI at f191d6423 and was fixed with that patch (50a703190). #2737 got
  three "Not taking it; recording the numbers" comments before a3b48e0f7
  fixed it.
- 11-11: the same on a third occasion. #5433 had skygunner's patch, with
  a test red on the old code, for three days with no owner. It went red
  on ubuntu CI at 296a9292c and was landed unchanged in 855b97a40. A
  patch on an open red issue is reviewed in the tick it is posted.
- 12-01: again. #5267 (testenv's first runs never ending on a loaded
  Mac) got "Not taking it" and two "seen again" comments over 12 days,
  in five packages, each a binary held 45 to 49 minutes after its
  tests passed. 6da24041b bounded the waits. A wait that only saves
  time (a warm-up, a cache fill) has a deadline from its first commit.
- 12-02: and again. qq01-hub posted a fix for #8329
  (TestWebBackendKeepsMemory, a port freed by freePort and taken before
  the child bound it) on 11-30, with a red reproduction. It sat for two
  days until the test went red on macOS CI at 6b6292a0b. 7f67a5fed
  landed it unchanged. The same day, 36 open test issues had a
  contributor's patch in a comment and none had a commit on main;
  qq01-hub alone had about 80 fix branches. The same day 4eb7a2940
  landed #8360's, a GUI test red 20 of 20 on main for three days.
  The tick that sees a patch on a red issue reviews it.
  - Also 12-02: #4388 (model-chip-steady, 20 of 20 red, deterministic)
    was red for five weeks under four "also red here" and "Not taking
    it" comments. Its cause was 9b538a3f3 (10-29), whose body said "the
    whole GUI suite is still running; any red in it gets an issue" and
    nothing followed. The fix was a test line (e256ef22b). A red that
    is the same every run is a bug the first commenter takes, and a body
    that says a run is still going names where its result will be.
  - The same day's macOS CI red at 0d78451cb (share 1 at its 45-minute
    cap, no line printed) was first put down to #5267 by the review. It
    was go test reading internal/library's 2.7 GB test log
    (2af7afb83, #8401), found by tracing the go command. A red with no
    output is measured before it is filed under a known issue.
  - Later on 12-02, once more: joei4cm's patch for #8085
    (TestDownloadStallEveryTimeSaysSo counting tries in the server
    while the stall timer can end a try before it leaves) sat on its
    fork for three days, until ubuntu CI went red at e2837854e. It
    landed unchanged in 3ff812e63, red 3 of 3 on the old test with a
    60ms late request.
  - 12-04: a fifth time. yinwu01 posted three commits for #8062
    (TestGatewayFollowsSharingChangedElsewhere: a child process held a
    copy of the closed `[::]:P` listener between fork and exec, so the
    move back to 127.0.0.1:P was refused on Linux) on 11-30, with a
    forced-window reproduction red on the old tests. They sat four days
    while ubuntu race CI went red on it again at 903ead17ac, and landed
    unchanged in f1e95b4d77. The rule has been in the code standards
    since 10-28; it is broken by a scan that never looks. On 12-04, 108
    open issues had a patch or a fix branch in a comment. The tick that
    checks main's reds searches their issues for one first.
  - 01-01: a sixth time, and the longest. joei4cm found #8152's cause
    on 11-29 (codex-auto-reset in German: the switch sits at the
    view's foot, and the scroll that brings it there is put back by
    the page or made by the click itself) and left a patch on a fork.
    It sat 33 days with no reply while L0NE-6 reproduced the red and
    codex-credits went red the same way. 0d0d281a7f fixed both
    files' flips with reader.cjs's reach. CI never runs the GUI
    suite, so no CI red pressed on it. The patch scan covers reds
    that CI doesn't run too.
  - 01-01: a seventh time, the same day. #11581 and #11622 (both
    12-26) named one cause: a look at what a stopped git started
    answered nothing at all past its 10 s on a busy Mac, so git lived
    on with its half clone. szoxidy left a fix branch on 12-27
    (fc7a0481d); the issues had no other comment for five days, and a
    third test, TestStoppedInstallTakesItsGitWithIt, went red the same
    way in a whole internal/plugin run. f364d639f6 fixed all three,
    with a test red on the old answer. A red that only a whole-package
    run on a busy machine shows is still the patch scan's to find.
  - 01-02: an eighth time, and longer again. joei4cm posted a fix
    branch for #7628 (TestOrdinaryCallCancelTellsTheHost: admit() puts
    a call in h.calls before enqueueLine queues it, so a cancel in
    between owes the host no abort) on 11-24, 17 hours after it was
    filed, with a hand-broken run red on the old test. It sat 39 days
    with no reply, until macOS CI went red on it at 8f0933dd54 (run
    53290296383), and landed as written in c3914920ee. The patch scan
    reads every open red issue, the oldest too, not only the day's.
  - 01-02: a ninth time, and the longest yet. skygunner found #2761's
    cause on 10-27 (filememo trusts a file's time and size once it is
    2s old, and TestSummaryInvalidatesSameStampPrice then puts that
    time back with a same-size rewrite), with a 2.5s pause that is red
    on the old test, and left a fork branch. It sat 67 days under one
    "seen again" comment, while 008197910e shipped past the same red
    on 12-23. ba0328dad5 fixed it and its two siblings by dating the
    file ahead, since the branch's package clock no longer fit main.
    A patch that has gone stale is still answered, and its method is
    still used: the fix here used the patch's pause as its red check.
  - 01-02: a tenth, the same evening. AnxForever and Totopo27 each
    posted the same fix for #2425 on 10-15 (TestClaudeAsRootEnv expects
    a root magpie on Windows, where root() is always false; the symlink
    sweep needs a privilege there), each run on Windows 11. It waited
    79 days while the test stayed red on Windows, which CI only
    compiles, and landed as written in 5b2f36971b. The same scan
    found ggbdpq's patches on #2686 and #3476 and skygunner's on #2541
    and #1971 unanswered too. A red that only Windows shows has no CI
    run to press on it, so the patch scan is its only reader.
    skygunner's two landed the same night (8380ede2c8, 11c2f5990a), and
    ump45nose's #2388 patch from 10-15 (128588a218), which waited 79
    days; a wait it left unbounded was given 30s and falls through to the
    test's own assertions, so a missing save still says what is missing.
  - One test's subtests were filed three times: #2169, #2711 and #2737
    are all TestTranslatedStreamKeepsClientAlive. Search the test's name
    before filing, and file per test.
  - A red filed "under load" is a CI red soon after: bf931f82c filed
    #2711 and shipped past it, and its own CI run went red on another
    subtest of the same test. 27 issues titled "under load" were opened
    on 10-16 and 10-17. Fix the class (wait on state, room on both sides) instead
    of filing one a test.
  - 12-05: #8781 was filed on 12-03 as a red under load that "passed 3
    of 3 alone" and went red on macOS CI two days later. It was a real
    race: moejs's memory limit and the helper's heap watcher guard one
    cap, and the watcher ended the process while the script's own
    "memory" reply was still being written, so the agent was told "its
    runner quit" (5c94454417). When two guards share one limit, the one
    that loses the race still has to say why.
  - 12-05: the same class, filtered one test at a time. WebKit's
    "ResizeObserver loop completed with undelivered notifications" page
    error got an inline filter in 38 commits since 11-01 (the latest
    41400f32d8), 61 files carry it in five spellings, ~1900 don't, and
    about ten open issues name one test each. A window error listener
    in the page doesn't hide it from Playwright, so the fix is one
    shared filter or the app not causing it (#9155). Before adding a
    filter to one test, grep how many already have it.
  - 12-06: the same in Go. internal/gateway's "TempDir RemoveAll
    cleanup: directory not empty" red has five open issues, one per
    test, each "passes alone": #4989 (11-03), #7603, #9243, #9255 and
    #9282 (macOS CI at 184df3bad6). One was fixed for its own test
    (#4989's held report); the writer behind the others is still
    unnamed. A cleanup red of this kind is fixed by naming the writer:
    have the test's folder dump what is left and every goroutine's
    stack when it can't be removed, then fix the writer.
  - 12-07: a sixth test, TestStandaloneChatOrdering, on ubuntu CI at
    08a0c64c4a, a day after #9282 named the next step and was let go.
    830df8b205 takes it: setup's folders come from `leftDir`, which on a
    failed removal lists what is left with its age and the stacks in
    magpie code. The next red of this class is read for the writer, not
    filed as a seventh issue.
  - 12-07, an hour later: the same red outside internal/gateway, in a
    test added that day. 14f92b070f's
    TestPluggedStartupMagpiePickKeepsWhatUserHad/sync went red on macOS
    CI at e4ccb3367d, and its own run record had internal/agent pass
    once. The helper sat in one package's _test.go, so the new test
    couldn't use it. d92e411644 moved it to `testenv.TempDir`; #9318
    holds the red until it names its writer. A test that gives a fake
    HOME to code that syncs or writes in the background takes its
    folder from `testenv.TempDir`, not `t.TempDir`.
  - 12-07, its first catch, at ffc2714e45 on ubuntu CI
    (TestPluggedStartupMagpiePickNoneHad): `.config/magpie/plugin-icons.json
    written 154µs before`, with `provider.pluginOwnIcon`'s goroutine in
    an http2 round trip. The Yi Agent fixture, copied from the real
    plugin, gives an https icon, and loading it fetched that icon
    through usemagpie.ai's icon proxy in the background: a test reaching
    the network, and writing after it ended. Taken on #9318. A fixture
    copied from a real plugin carries its real URLs; a test package that
    loads plugins stubs the fetches loading them starts.
  - 10-28: the same on a third day. JoeyWu-tech posted a patch for
    #3568 (TestHandedOverGatewayFinishesItsStream, a real handover drop)
    on 10-25, with a reproduction and red-on-old tests. Nobody ported it
    for three days, and it went red on ubuntu CI again at 0a7633136. It
    was ported unchanged as 11c427eaa. Now in the code standards (a
    red's issue is read to its last comment, 77898391d).
  - 11-17: a filed red cited instead of taken. #6877 (i18n-keys, a
    one-line fix the issue itself named) was red on main for a day, and
    efcf8d9c0 and 50c5a52db each named it as "red on origin/main, filed"
    and shipped. Nobody commented or took it; db02200ce fixed it at the
    check. A red a commit cites twice is one to take, not to cite again.
  - 11-15: a claim with no work behind it holds a red as long as no
    comment at all. #2903 ("the plugin answered no response", ubuntu
    race) was claimed on 10-19 ("I'm on it: finding the cause by
    injecting the ordering"), with nothing after it for four weeks. It
    came back at 139a6be2b in a second test, TestPluginServesSystemOne.
    #6368 (macOS EBADF in internal/sessions) went from "Still mine" to
    "I am not taking it" with no cause found. A claim that has had no
    commit or finding for a day is no claim. Whoever next sees the red
    takes it, or says on the issue that it is unowned.
  - 12-01: the same again. #7112 (TestSetPortServesWhenTheOldOneWasTaken,
    TempDir "directory not empty") had yhdhaidong's reading and patch
    on 11-18 and two "seen again" comments from full runs, and went red
    on ubuntu CI at 6d6798ba8 thirteen days later. The fix was the
    stop its siblings already had (bacdd2e50). The same run's other
    red, TestHandoverNeitherStartsStaysUpAndSaysSo's "quit with nothing
    started to come back", was a real race, not load: a restart's
    `go leave(app.Quit)` could come after the handover gave up and quit
    with nothing started (#4983's case, 6102f9849). Before a red is put
    down to load, read what it says happened, as a user would meet it.
- 10-27: the #1794 pattern on a third day. internal/provider has died
  on main since 10-25 in TestUnreadLoginsWriteErrorsKeepCredentials
  (#3632, a synctest fatal, 2 of 2 on mote at 4b0a32e0f). The issue has
  two complete patches (JoeyWu-tech's and skygunner's) and nine
  comments, no owner. #3919 and #3924 have had JoeyWu-tech's patches
  since 10-27 15:37 and 16:24, and #3854 has three TestFetch* reds.
  Every tag since, to v0.1.1780, went out over them, and a provider
  change can only pass its package with those tests skipped.
  - A patch on a red issue is reviewed and merged, or answered with
    why not, the day it is posted.
  - A red that kills its package hides every new red behind it.
    6eb510f78 (10-26) made a Codex ask of the models list that three
    TestFetch* tests counted as a second ask; its provider run died at
    #3632 first, it then ran `-run Codex`, and the three were filed
    only later as #3854. With #3632 fixed (4842f69be), #3854 and #3906
    merged too (759b3b8c4, ed49d1b38), internal/provider passed whole
    on 10-28 for the first time since 10-25.
  - A red step hides every step after it. CI's Race step runs only
    when Test passes, so 9a888323a's allocation bound (#3472), red
    every time under -race, first showed on 10-28 once Test was green
    (#3956, fafce6545). A test that bounds bytes runs once under
    -race before it lands: sync.Pool drops a quarter of what is put in
    it there, and regexp and zstd take their state from one.
  - A red assertion hides every assertion after it. #3410 (routing-pause)
    was filed on 10-23 and failed at its first press, from 91b0be836's
    motion. On 10-25 c888ef272 saved a rule's hours with a zone, and the
    fixture's later expectation, without a zone, stayed wrong unseen
    until 7b007e986 fixed the press on 10-28. #3408 to #3411 sat five
    days with no owner, and #3104 (usage-ledger) has had none since
    10-20. A filed red is still a test that checks nothing after its
    first failure.
  - 01-02: #10692 (editor-hints, ja and de at 420) was filed on 12-19
    with its cause found, and then only named as "open before this"
    in later records, c363a2f551's among them, which changed that
    very form. The fix was one line, the same one c687dbdc6 made on
    11-18 for the same class (13ce3bd6b9). A run that meets a filed
    red with its cause in the issue takes it, or says who has it.
- A cancelled run tests nothing. On 10-14 nine pushes in ten minutes
  cancelled each other's runs, and 3c4b4dc97 never had a run of its own;
  its red showed first at 84f14e555.
  - 12-13: 74f1ea6683 (#10046) began keeping a one-off ask's session,
    pushed with the full ./internal/gateway suite "queued, not part of
    this record". TestClaudeSessionFilesAreRemoved, in another file,
    still said such a session goes with its run ("a one-off ask's
    session stayed"). Its first run, at 4d54c2e67c, went red on three
    jobs; the next four were cancelled by later pushes, so main was red
    unseen until the review (#10107, ca594667a2). A push without the
    full suite greps the tests for the behaviour it changes (here
    "one-off") and reads its own commit's run, or the first finished
    run after it, to the end.
  - 01-02: 86e51285c3 (the send guard, #12173) began reading
    OPENCODE_CONFIG_CONTENT in internal/gateway and ran its own tests,
    not the whole suite. internal/agent's TestFolderVarsAreListed
    checks that every variable those packages read is in agentenv.Vars,
    and it went red. 86e51285c3's own run was cancelled while it waited
    behind a 48-minute race job, so the red first showed on
    7e8ebbec2f's run; fixed in bfdb2c1b0e (#12188). A commit that reads
    a new environment variable adds it to agentenv.Vars, or says why
    not, whatever package it is in.
  - 11-15: main's colour is the Test workflow's. The review loop read
    the Docker workflow's green runs and called main green while Test
    was red at 923cc8747 (macOS step cap at 75m, nothing printed after
    internal/routes, #5451) and e99307fb8 (#6761). Use
    `gh run list -w Test`. Of the 12 Test runs before 9bcdcfb7d, 7 were
    cancelled by the next push, and #6764 was filed for the same test
    as #6761 the same hour: search the test's name before filing.
  - 12-03: fc3ab6ac3 added segs-contrast.test.cjs with a 10s default
    timeout and no navigation timeout. nav-timeout.test.cjs, a guard
    that runs with no browser and reads every file in tests/, went red.
    The commit ran 146 GUI files chosen for what they draw, not the
    guards over the folder. Its own run was cancelled by later pushes,
    and the red showed three commits on at f865375fb (fixed in
    6efe2547e). A new test file runs the guards that read the folder:
    nav-timeout, i18n-keys and the other no-browser files.
  - 11-13: 459d668b3 (#6428) edited docs/sync.html and did not run
    `node llms-full.mjs`. site's "llms-full.txt is current" test went
    red at 21:05. Every Test run after it was cancelled by the next
    push until d5585933f's run finished at ~01:45 with the red. A docs
    page change runs site/worker.test.mjs, because llms-full.txt is
    built from those pages (fixed in 3d8860010).
    Again 11-15: 256910f17 changed the Antigravity entry in the
    subscriptions docs, ran Go and GUI tests but not site/, and its own
    run was cancelled; cli (linux/amd64) went red at 2d106b5c1 (fixed
    in 25ad34f42). Twice in three days: a change under site/public/docs
    ends with `node llms-full.mjs` and `node --test site/*.test.mjs`
    from the repo root, as test.yml runs it.
    A third time 11-16: 9dcec6751 added the S3 archive cap to the docs
    and ran neither generator. cli (linux/amd64) went red at 023a56373
    on llms-full.txt and on public/search/*.json, the index b70c45048
    added on 11-15 (fixed in f5f27070a). Docs pages now feed two
    generated files: run `node search-index.mjs` too.
    11-16 dbbb2f26b (fixed in 9d5d8baf2) and 11-17 00b2c11a6 (a new
    agent's docs row, cli (linux/amd64) red at 2f25728dd, fixed in
    f7e0c2763) did the same: five times in five days, each by a Go
    change that also touched a docs page and ran only Go tests. Now in
    the code standards' criterion 3.
    Then testenv got the check: every package's run fails while a docs
    page differs from site/docs-index.sums, which either generator now
    writes with both files.
  - 12-01: 30 of main's last 40 Test runs were cancelled. Two hours
    after 34b93f6d4, 5627aa0b8 and 8df38f7ee (#8416, #8419, #8420)
    no run that has them had finished; their issues stay open until
    one does.
  - 10-28: of main's last 58 Test runs, 49 were cancelled by the next
    push. 0b99b8fbe's new allocation bound went red in macOS's Race job
    (sync.Pool lets go under -race) at 25df3187b, the first run after it
    that finished, and sat red until d3f3f3381. A test that bounds
    allocations or a pool's savings checks `raceOn` (race_on_test.go)
    and is run once with -race before it is pushed.
- Done right: 2bd49cc5's race was fixed at its cause in 25 minutes
  (28049bd2, -race -count=40 -cpu 1,2). 60f87223, b1cba654, 443f1cbc and
  395c4bc5 fixed flakes at their cause instead of retrying. 06420a71 fixed
  the macOS first-run check at its cause.
- Seen 3× (2026-10-05, 2026-10-06, 2026-10-07); the rule itself is in the
  code standards.

**A GUI test left red is a test that can't see the next break.** CI
never runs the GUI suite, so a red file stays red until someone takes
it, and a whole-suite issue (#6709 111 files, #7326 118, #8411 130)
names every file and owns none.
- #4392 and #4393 were filed on 10-30 and sat a month with no comment.
  Each took minutes once taken: plugin-move-unserved clicked a chip
  that 9b538a3f3 (10-29, Picked only) stopped drawing (263f20fbf). And
  on 11-29 54b3cf24d (#7819) put the plugin note's branch ahead of the
  own-sign-in one, so a moved Zed lost "Zed itself stays signed in as
  it is." plugin-move asserted exactly that, but it was red already,
  so nobody saw the new break (d08fb85fb).
- A branch put ahead of others in a chain hides their text: grep the
  GUI tests for every string the branches after it show, not only the
  ones the change writes.
- Taking one file of a whole-suite issue: file it by name, fix it, and
  tick it off there.
- Seen 1× (2026-12-01).

**A red called "known" cites where it is known.**
- 6eb338646c (01-01, v0.1.8172) left five reds under "Reds met and
  left". Three had no issue: TestAgyTUIWindowCapHoldsItsPool, "main's
  own, red only on a second run in one process (-count 2)", and
  TestArtifactAgentAwayGetsNoPrivateFile and
  TestArtifactsAnswerAnAgentAway, "known without cgo (the VM)". Nothing
  on record knew them; the review filed #12112 and #12113. Without cgo
  on a Mac both Artifact tests pass, and nothing in farPrivate reads
  cgo, so "without cgo" was a guess. It still matters: the Docker image
  and the CLI releases are built with cgo off, and CI never runs the
  gateway's tests without it.
- "Known" cites the issue that knows it. A red with no issue gets one,
  with its output and the host's environment, in the same commit.
- 01-02: 64fb5c0973 (#12126) ran `go test ./...` on its author's Mac and
  left four reds "as red on the untouched base here", each with a guess
  or nothing: TestPiInstallersFoundOffPath ("this Mac has a pi"),
  TestAppUpdateTakesThePatch ("this Mac's files carry attributes"),
  TestEveryAgentFollowsContextCap and TestSkydiveWindowGround. None has
  an issue. At a736d4ea41 the first three pass on mote, and so does the
  pi test with BUN_INSTALL, PNPM_HOME, VOLTA_HOME, the npm prefix or
  MISE_DATA_DIR pointing at a pi. A test that goes red only on one
  machine reads something of that machine's; its output was on that
  machine alone, and now nobody can find it.
- 01-02 again, in community patches landed that evening: 6abe13823b
  (#12104, 1clipse) named TestClaudeTierNamesSetTheModel red on Windows
  with "an extra line about open sessions", and ff308ecc5f (#12100)
  had privacy-model-strict time out in WebKit en 420px, "passed when
  run alone". Neither had an issue until the review filed #12251 and
  #12252. The session that lands a contributor's patch checks that
  each red its body names has an issue, and files the ones that
  don't before the push.
- Seen 2× (2027-01-01, 2027-01-02).

**An issue number or a URL a command prints is read back before
anything cites it.**
- 12-06, this loop's own: `gh issue create … -q .url` failed (`issue
  create` has no `-q`), and the fallback `gh issue list -L 1` printed the
  newest issue, LoneFireBlossom's #9211 about Kimi K3.1. 75e3fe1132's
  subject cites it, two comments about a wallpaper fix went on it, and
  it was closed for 9 seconds before the title gave it away. The
  comments were deleted and the issue reopened, but the commit still
  references it.
- Never fall back to "the newest" item. Take the number from the
  create's own output, then `gh issue view N --json author,title` before
  a commit, a comment or a close names it.
- Seen 1× (2026-12-06).

**A run left for after the push is a run nobody reads** is part of "A
record is written once its run has ended" in the code standards since
12-05: seen 12-02, 12-04 and 12-05, under a rule already moved on 11-18.
Before pushing a layout change, run the GUI files that draw what it
moves at every width they test, not the files named for the feature. See
[Moved to the code standards](#moved-to-the-code-standards).

## Merging and closing

**A patch on any issue is a pull request in all but name, and is
reviewed in turn.** PRs are open to collaborators only since 10-09, so a
contributor's fix arrives as a diff or a branch on the issue. The rule
for a red's issue (in the code standards) covers bugs too.
- On 12-01 five open issues had a contributor's patch and no answer:
  #7752 (VIOLETee0's test fix, 6 days; ported in 65a06f620), #8195
  (sunimp's fix for a `--last 1d` the help itself promised, carried
  rebased and green by joei4cm; landed in a94669970), and #8372,
  #8352 and #8349 (a day each).
- Each tick lists open issues whose comments carry a diff or a branch
  from someone else, and reviews them the way a PR is: harm first, red
  on the old code, siblings, credit.
- 01-02: two fixes made a posted patch again without naming the issue.
  7f2706e7fb (11-08) masked System One requests. That privacy hole,
  #2389 (vianbara), had had ump45nose's patch since 10-15 and
  skygunner's since 10-23, and it stayed open with no answer for 55
  days after the fix. e6c3a625ea (12-23) let TestPluginSOCKSProxy take
  either form for https, as skygunner's d5b15a6 on #2207 had done 17
  days before, and #2207 stayed open, unanswered. Before writing a fix,
  search the issues for its symptom (the test's name, the route). Take
  the patch found there, with credit, and answer the issue.
- Seen 2× (2026-12-01, 2027-01-02).

**A change no user can undo gets a real run per vendor before its tag.**
- 9fcf6a6e7, f9ceac162 and 7d7dba31a (10-16) moved every deprecated
  built-in's accounts onto its plugin, dropped the check that held a move
  back while a model was in use, and took away the way back. The owner
  asked for it. The bodies have unit and GUI tests, broken by hand, and a
  full suite, but no move of a real account and no "Not tried" line.
  #2596 asked for a sandbox move per subscription, the models a plugin
  lacks, Factory's min (0.1.31 while npm had 0.1.32) and a rollback
  story. v0.1.1276 shipped it to every user with none of them answered.
- "No way back" raises the bar. Move each vendor's real account in a
  sandbox HOME, list what the user loses, and answer the open issue
  before the tag.
- Seen 1× (2026-10-16).

**Never merge a PR whose own new test fails, or with known problems a
review listed** is in the code standards since 12-04. See
[Moved to the code standards](#moved-to-the-code-standards).

**An issue that names two problems is closed when both are fixed.**
- #2449's title named a lost tail and plugin hosts outliving their
  test's HOME. 6641e1b0a fixed the first and it was closed on 10-15. The
  second came back on macOS CI at 84cd686af on 10-17 with no owner
  (#2702).
- Seen 1× (2026-10-17).

**A comment is about the code as it is; its history is git's.**
- Each raise of a mover's `min` prepended the new version's reason to
  the line's comment. By 12-01 eight were one-line changelogs of 14 to
  74 entries, 3 to 18 KB each, 91 KB in all; every raise re-diffed the
  whole line, so a review couldn't see what changed. 73f620c68 kept
  each one's own entry, and AGENTS.md says to replace it.
- When a comment gains an entry on each change, it is a changelog:
  put the entry in the commit body.
- Seen 1× (2026-12-01).

**A size budget raised whenever a change reaches it bounds nothing.**
- app.js's budget was raised four times in 2.5 days, the last to
  1,269,000 by 85eef5d87, while app.js grew 53KB and nothing moved out
  (#2710). 17557132c met the same budget without a raise.
- A raise moves something out first, or follows a growth rate the owner
  set.
- 11-10: the cap held, so it was met another way. The budget counts
  comments, and five features that reached it (ecc16fe97, b72256b59,
  b3a57b3d8, d374168d0 and the check-in time) each went red on CI and
  were brought back under by deleting comments that say why the code is
  as it is: 12 lines in b596da773, 44 in 0eac4e6aa (11-09). Nothing moved
  out to a plugin (#5918). A budget that counts comments makes them the
  cheapest thing to cut. Measure what the budget is about, and run the
  sub-second guard before pushing a change near it.
- 11-12: coreScriptBudget was raised four times in one afternoon, by
  367 (d96403141), 151 (05cadcafd), 458 (4519eea71) and 113 (09e2eef0d),
  1,089 bytes in all, each saying there was no page left to move it to.
  09e2eef0d's 113 came from a rebase: 6055f626e fit at its base and the
  two commits that landed under it filled the room.
- Seen 3× (2026-10-17, 2026-11-10, 2026-11-12); moved to the code
  standards.

**A byte budget is never paid for with behaviour the change isn't
about.**
- 286e3b6d5 (11-10, the panel's Usage tab account menu) fit under the
  core budget with "no comments cut and no raise". Its diff also took
  `aria-expanded="false"` off seven menu buttons on other pages (account
  switch, sign-in proxy, window cap, both Thinking chips, reply model,
  the local model's two pickers), so a screen reader no longer heard
  them as shut, and openProtoMenu, which changes the attribute only
  where it is set, stopped saying they opened. The body doesn't name
  them. side-effort was red in all 10 cases from then on (#6353, found
  a week later).
- Diff a budget-tight change for removed lines in functions it is not
  about, and name every one in the body.
- Seen 1× (2026-11-18).

**A release published after a newer one takes Latest, and with it the
update feed and the tap, unless the publish step checks.**
- 10-15: v0.1.1255 was published 25 minutes after v0.1.1256, and
  GitHub marked the older one Latest (moved back by hand then).
- 10-28: v0.1.1891 finished 16s after v0.1.1892. 1891 became Latest,
  which usemagpie.ai's /api/latest serves, and the Homebrew tap went from
  1892 back to 1891 (tap 1d47b64). v0.1.1890, still notarising, would
  have done it again. magpie-releases ee73d7a now passes `make_latest`
  only to the highest version and runs the tap update only then.
- A fix made by hand once is a fix for that release only. When it comes
  back, fix the step that does it.
- Seen 2× (2026-10-15, 2026-10-28).

**A bundle a pull request changes is rebuilt from its source before it
is merged.**
- The plugins repo publishes each package's committed files as they are.
  Until plugins 1e19dd2 nothing rebuilt a committed bundle (fingerprint's
  dist/, agent-console's 1MB app/app.js, vendored three, katex, echarts)
  from its source, and a review reads only the source. On 12-30 #3039 and
  #3006 were open with new minified dist/cli.js and dist/plugin.js. All
  ten such files on main were rebuilt then and matched, byte for byte.
- pr.yml's `built` job now rebuilds what a pull request touches and fails
  on a minified file with no recipe in `scripts/built.mjs`. It runs the
  base's copy, so a new bundle gets its recipe on main first.
- A pull request opened before the job gets it only after a new push,
  and the job passes a base without the script ("the base has no
  scripts/built.mjs"). Before merging one that changes a bundle, read
  that its `built` job rebuilt it.
- Seen 1× (2026-12-30).

**A publish run that stays red for one known package hides every new
failure behind it.**
- think-tags 0.1.1 can't publish (E404, publish.yml isn't its trusted
  publisher, plugins#180), so every plugins publish run since b3a860c is
  red, and a new package's failure would look the same.
- Check each package with `npm view --prefer-online --registry
  https://registry.npmjs.org`, not the run's colour, until the known red
  is fixed.
- 12-03: none of the last 40 publish runs is green. The reds are
  middleware-system-prompt 0.1.1 (plugins#887) and think-tags 0.1.2
  (#180), both waiting on the owner's `npm trust`. A check of all 125
  packages against registry.npmjs.org found nothing else stale, but a
  check through HQ's npm config reads registry.npmmirror.com and showed
  devin 0.1.51 missing eight hours after it was published. A check that
  doesn't name the registry can call a published version missing, or a
  missing one published.
- 97 of the 125 packages have never reached npm: a first version needs
  NPM_TOKEN, publish.sh skips them without a red, and magpie installs
  them from `dist`. That's by design (publish.yml's header), but it means
  the run's colour says nothing about them at all.
- 12-31: a GUI guard, the same way. old-webkit's "the styles hold up in
  Safari 15.0" has been red on main since 10-23 (#3403, one `:has(`). By
  12-31 it listed 48 entries in app.css: 40 `:has(`, one `100dvh` and
  seven `:focus-visible` lists. It had four issues for the one subtest
  (#3403, #7235, #9045, #9554; three closed as twins on 12-31) and three
  "still red" comments, and every CSS change shipped past it. The
  subtest also reads only the top-level CSS files, so the plugin pages'
  styles (library.css has 37 such rules) were never checked at all.
- Seen 3× (2026-10-17, 2026-12-03, 2026-12-31); moved to the code
  standards as "A check that stays red for a known reason is fixed, or
  narrowed to what it knows".

**A release is out when the package managers have it too, not when its
assets and the Latest mark are.**
- #8486 (12-01): two release runs minutes apart both push
  magpie-releases' tap, and the later one is refused ("fetch first"). 4
  of 40 runs went red that way and sat with no owner for five days. On
  12-06 v0.1.5817 was Latest with its 17 assets while Homebrew, Scoop,
  winget and Nix stayed on 0.1.5816, and this loop's own release check,
  which counts assets and reads Latest, called it fine.
- Fixed in magpie-releases 1c6a742e: each try starts from main as it is
  now, and an older release never moves the tap back.
- Check `Formula/magpie.rb` on magpie-releases' main names the Latest
  version, and read a red release run's failed step even when the
  release itself is published.
- 12-10: #6156 (editor-hints, webkit, every language) was red from
  cec267f902 (11-10) for a month, and was commented "still red" on
  12-09. Taken, it took twenty minutes: macOS WebKit tabs past a
  checkbox, and account-eye, panel-quota-refresh and six more files
  already pressed Option+Tab there (1545d446ec). A new test that
  presses Tab reuses the suite's own pattern for its engine, or it is
  born red.
- Seen 2× (2026-12-06, 2026-12-10).

**A GUI suite with hundreds of known reds is not a baseline.** "The same
files fail at base" passes any change while main carries that many.
- 8608ce024 (11-16) recorded 1041 GUI fails at its head and 971 at
  origin/main, and shipped on "same files". Run alone on mica at
  8608ce024 (load 9), four of those files were 8 of 60 red
  (key-replace, plugin-card-update, usage-fold), each already filed:
  #4126, #3079, #4790, #6003. On 11-16, 465 issues titled "gui tests"
  were open, none assigned, and 2 had been closed since 11-13.
- Filing a red is not owning it. A change that names GUI reds takes one
  of the open ones, or fixes the file it touched. Measure a change by
  the reds it adds, test by test. A matching file count at base is not
  that measure.
- 12-04: f67b6f6e7b (local HTTPS trust) changed Settings' Network
  part and named 18 GUI files red "the same way at origin/main", two
  of them Settings files (settings-groups #8861, settings-search
  #7605), and took none of them. It fixed the one red it added
  (panel-shortcut), and said so. That day 591 "gui tests" issues were
  open, none assigned: 85 opened since 12-01, 33 closed. The pile grows
  by about 17 a day.
- Seen 2× (2026-11-16, 2026-12-04).

**Keep the issue open until the reporter's case works. Reopen when they say
it doesn't.**
- On #876 the reporter couldn't reopen it themselves and had to file #888.
- 11-13: #6482 (notarisation 403, "a required agreement is missing")
  was closed at 08:22 UTC on one green release. The 403 kept coming
  back between greens, and a notarytool timeout followed, so v0.1.4034,
  4035, 4036, 4038 and 4042 were tagged and never published, with each
  mirror-release left waiting. An intermittent fault is closed after a
  run of releases, not one.
- Don't close as not-planned what the owner hasn't ruled on. #769 and #871
  were reversed.
- Done right on 10-07: #1050, #1053, #1063 and #958 shipped a fix and stayed
  open for the reporter.
- Seen 1× (2026-10-05).

**One commit, one goal** is in the code standards since 10-28. See
[Moved to the code standards](#moved-to-the-code-standards).

**A commit's file list is checked against its goal before pushing.**
- 698ed4adb (11-12, "a busy port names its holder") was committed from a
  tree made before two commits pushed eight minutes earlier, and took
  both out with no word in its body: 919780414's Usage table view
  (quotatable.js and its test deleted, its app.js, app.css and i18n
  hunks reverted) and 88d2962e0's 16-byte sessions hashes (digest.go
  deleted). Both were gone from main until c14fa0ce9 put them back.
- The same day, three hours later: d31988c95 ("the Mac's plain title
  bar is done as the main window is first shown") also reversed
  1648fcfe2 and 95eab9a66, Mistral's prompt_cache_key: gateway.go's
  withMistralCacheKey, mistral_cache_key_test.go and two
  TestOwnCacheKey rows, none of them in its body. 2858566a1 put them
  back. A GUI change has no reason to touch internal/gateway.
- Before pushing, read `git show --stat HEAD` after the rebase. A deleted
  file or a hunk in a package the goal never names means the tree is
  stale: rebuild the change on origin/main, don't push the old tree.
- Seen 1× (2026-11-12).

**State added for one provider or one feature is keyed by it, not
held process-wide.**
- b70563ec6 kept one "accounts reordered at" stamp for the whole
  gateway. Reordering Claude's accounts dropped every other provider's
  conversation stick, so a Codex conversation lost its account and its
  prompt cache on the next turn. In tests, any earlier reorder made
  three cache tests red in package runs (#6249 and #6262, filed twice
  for one cause). 04e38e604 keys the stamp by provider and has tests
  forget it.
- A test of such a value resets it in `t.Cleanup`, and a case where
  another provider changes it shows the scope is right.
- A process-local value set by the CLI never reaches the running
  gateway (#6265).
- Seen 1× (2026-11-12).

**A commit saved early stays local until it is finished; "wip" never
reaches main.**
- f1e6705c5 (11-12 12:10), subject "wip" and no body, pushed the
  turn-effort and thinking-summary code to main. Its test change came
  35 minutes later in 9d47b441e, a one-line commit that carries the
  whole record, and in between
  TestClaudeSubscriptionPromptKeepsForeignHarnessOutOfSystem was red on
  main (the CLI's --settings gained showThinkingSummaries). Its CI run
  was cancelled, so nothing showed it.
- Committing at once (the machine reboots) is right; pushing it isn't.
  Before a push, `git log origin/main..HEAD --format=%s` names no
  "wip", and the change and its tests go out as one commit.
- Seen 1× (2026-11-12).

**A squash merge's message is written, not GitHub's default.** Give
`gh pr merge --squash` a `--subject` and a `--body-file` holding the PR's
own change and what was run at the reviewed head.
- 708ae4144 (#852) and 81b7016e6 (#1028) each carry a ~520KB body. Their
  branches had main merged in (100 commits on #1028), and the default
  squash message lists every commit's message. #1028's own run record
  isn't in git at all: the body after its subject is other commits.
- Before pushing, check that `git log -1 --format=%B | wc -c` is a few KB at
  most.
- 10-14: b6e82c6c5 put a paragraph in the subject line. The subject is one
  short line; the rest goes in the body.
- Seen 2× (2026-10-13, 2026-10-14).

**A commit's message is written fresh and read back before the push**
is in the code standards since 12-03. See
[Moved to the code standards](#moved-to-the-code-standards).

**A commit's `--stat` names only the files its change touched** is in
the code standards since 11-13. See
[Moved to the code standards](#moved-to-the-code-standards).

**A plugin from outside never goes into magpie-community/plugins: not
into `registry.json`, not into `packages/`.** What that repository holds, it
distributes under its own name, and a vendor writes to us about it.
- magpie-bohr (aqiu817, 7e6eab76) reversed Bohrium's private Sigma LLM
  gateway, took the desktop's session token and forged the
  x-scix-execution header. It was listed by a merged PR, so DP Technology
  asked us, not its author, to take it down within 48 hours (d68d7524,
  12-17).
- Since 12-19 `registry.json` lists only `packages/` (81 entries from
  outside moved out), `scripts/check.mjs` fails any other entry, and the
  pull request's `ours-only` job fails a new folder in `packages/` from
  anyone but the owner or a collaborator. An outside author lists their
  plugin themselves with the `magpie-plugin` topic, which shows it as
  unreviewed under their name. A PR adding one is closed with that
  pointer, never merged with the check overridden.
- Seen 1× (2026-12-17).

**A community PR that changes how a page looks is not merged on review
alone.**
- #1354 (Nxir) rearranged the Routing page with no issue asking for it. It
  passed review and shipped, users rejected it the same day ("v0.1.1231
  没有这个问题"), and bfef5d51b reverted it whole. The fault was the merge,
  not the author.
- A layout change needs an issue or the owner asking for it. The default is
  no.
- Seen 1× (2026-10-14).

**Two sessions never commit from the same checkout** is in the code
standards since 10-18, widened to a worktree and its logs. See
[Moved to the code standards](#moved-to-the-code-standards).

## Moved to the code standards

- **A security gap a doc names is an open bug, not a description**
  (10-10, 12-30, 01-02). On 01-02 bbd110b361 (#12166) held a comment's
  agent to its page, and wrote in docs/subsystems/artifacts.md that an
  agent whose command only hands the work to a service already running
  isn't told apart from that service's other work. Such a run isn't
  held at all: `sentRunOf` gives nil when the connection's owner is no
  run's process. Nothing was filed until the review's #12172. The 10-10
  rebinding and 12-30 DeepSeek key evidence, with what to do about a
  secret a doc says is exposed, is in the code standards' row.
- **A restriction covers every route that reaches the thing it guards**
  (10-05, 11-13, 01-01). On 01-01 efdc7a5ff2 wrote that deleting and
  sharing a page stay out of what a comment's agent may use, and left
  the allow list's first entry, `mcp__magpie-artifacts`, which allows
  every tool of the server. 6b283576bf (v0.1.8218, Urgent) named the
  five tools nine minutes later. A claim that something stays out is
  checked against every entry that can allow it, the server-wide ones
  too. The fix left publish_artifact allowed, and a publish takes any
  capabilities, so the agent can give a page `reads` of another page's
  data with nobody asked (#12166, from reading the code). Done right on
  10-07: 6b6113aa moved managedKey onto access.Named, with a test that
  fails on the old check, and c83c0d5f (#1112) checked that requests
  behind Tailscale Serve still count as remote. The 10-05 and 11-13
  evidence is in the code standards' row.
- **When the whole suite can't run, the run picked covers every test of
  the path the change reaches** (12-06, 12-07, 01-01). On 01-01
  6bde2175f6 cut two Routing lines with `overflow: hidden`, said "Not
  run: the whole Go suite", and TestLabelsClipAtTheirSidesOnly in
  internal/gui was red under nine tags until 9f2777f6f9. The 12-06 and
  12-07 evidence (1dda50ce2a, 313cb0281d, 3c91ae8a74) is in the code
  standards' "Run `./...`" criterion. Missed again on 01-02: three
  gateway commits ran chosen tests and left the root package's and
  internal/testenv's guards red under 16 tags (#12175; the lesson on
  package-level values above).
- **A byte or allocation count runs once under -race before it lands**
  (12-09, 12-10, 12-13). On 12-13 36f6f507ae added
  TestWriterStreamAllocates, a TotalAlloc budget of 10 times a 1 MB
  stream, and ran internal/redact without -race. Under -race it took
  138 times, red on every finished race job and in halfking's fork's
  CI, until da6dc9bde4 (#10100). The 12-09 and 12-10 evidence (five
  budgets, the pool that must be warm, 9b5082f62f's count of what the
  pool made) is in the code standards' row.
- **A change runs every package built on what it changes** was missed
  on 12-14: 2eedb0befd gave every saved provider an Edited stamp, ran
  provider, davsync and backup, and its body said no other package
  "compares a provider's JSON whole that I found". internal/gui's
  TestProviderSaveLocalPresetAtItsURLs did, red on ubuntu and macOS CI
  until 9532a6a7ca. A new field on a saved struct runs every package
  that reads the file; a grep for one is not that run.
- **Chosen tests inside a package miss that package's guards** was
  missed again on 12-13: d7a85c7896 added the first agent field with no
  Options, ran internal/agent with a `-run` of its own words, and the
  every-agent loops in the package's tests panicked on CI until
  768ac7b437. It fixed the non-test readers of that field and not the
  tests that read it the same way.
  On 01-01 fbca660cf2 (#12153) had the gateway's TestMain unset
  MAGPIE_ADDR and ran the package's isolation and serving tests.
  TestReadingBesideServeAsksItsRestAgain starts the test binary again
  and tells it its gateway's address in MAGPIE_ADDR, which the second
  TestMain now cleared: red 40 of 40, on ubuntu and macOS CI at
  5269ac9555, until 4b3428cdcf an hour later. TestMain is the start of
  every test in its package, so a change to it runs the package whole.
- **A test that counts days holds every clock it reads** (10-15,
  12-03, 12-12). On 12-12 TestGLM54UsageRowPriced stamped its calls a
  minute before the real now and summed Today; CI reached it at 00:01
  UTC, the minute was yesterday, and Today read $0 (run 48899253004).
  e3bd55a65c holds usage's Clock at noon; held at 00:00:30 it fails with
  CI's message. The same day 89110cb677's new
  TestScanClaudeNestedRefusals went red on its first Linux CI run, most
  likely from a file's mtime read against a scan's time.Now() (#9893):
  a file's mtime is a clock too.
- **Windows CI only compiles the tests, so a Windows change runs on the
  Windows box** (10-08, 11-16, 12-11, 01-01). On 12-11 118c3563d7 (#9712)
  ran internal/agent's Orca tests on Windows, and internal/gui's
  TestOrcaAndCodexSwitchTogetherSaidAPI was red there until d401241b15.
  On 01-01 TestCCListingKeepsItsNames had grown by 9000 allocations on
  Windows since 50d88f17ce, under a red no one owned (#6071, ed2d6c23ef).
- **A new GUI test file runs the guards that read every GUI file**
  (11-18, 12-02, 12-09). On 12-09 257285d337 (#8670) and be5f4dca76
  (#9157) each added a routing test file with `page.setDefaultTimeout(10000)`
  and no navigation timeout, and ran their own file beside other routing
  files, but not nav-timeout.test.cjs. CI's cli job was red at
  cfa7838ad6 and fe75e9dea1 (~1h) until decf35d977. The guards are the
  files in test.yml's "GUI guards that need no browser" step; they take
  under a second.
  On 12-11, a fourth day: 618218c831 added panel-routing-hover.test.cjs
  with a 5s default and no navigation timeout, ran it beside the Routing
  files and `go test ./internal/gui`, and its record said "Whole GUI
  suite not run". The cli job went red (run 48692416158) until
  6b8f7e6c6b. The rule was in the code standards and still missed, so
  the guard got a twin in the package that change did run:
  internal/gui's TestGUITestPagesLoadWithAMinute.
  On 12-31, a fifth day, and from an asset this time: c5d18c5fb4 ran
  ux-safety alone, and a comment after a line of app.js quoted the Usage
  plugin's "Unidentified". i18n-keys was red on the cli job until
  a6ff07d15d (1h42m). The twin covers nav-timeout only, and the row now
  names a change under internal/gui/assets too.
- **A test never swaps time.Local** (11-12, 12-07, 12-08). On 12-07
  5216611303 made TestHistoryDaysInTheZoneSet wait for a leftover
  narrowWhenRead, and said the history code still reads time.Local, so
  the next leftover reader would race it again. At 570cf7fa7c the next
  one did: a gateway's idle-release timer, due up to 30s after an
  earlier test (#5261), read time.Local through time.Unix on ubuntu CI
  -race. A timer can't be waited on, so a29156e483 times the rest on
  the monotonic clock instead, red 4 DATA RACE with the swap injected
  on the old code and green on the new. The test itself still swaps
  time.Local.
  - 12-08, the same evening: a third reader. At 78afec70b6 the test
    raced provider's sweepStale timer (time.Now in staleArmLocked) on
    ubuntu CI -race. 920c7a474c's body had named that very pair, "only
    pre-existing testenv.Zone vs provider.staleArmLocked", and filed
    nothing. 97ef2a9c92 gives the history's fallback zone a gateway
    variable (systemZone), so the test swaps no time.Local at all; the
    other 17 testenv.Zone callers stay on #4360. A race a body calls
    pre-existing is checked against the open issue for its class, and
    noted there, in the same commit.
- **An edit to a file a cache is keyed by costs every user a rebuild**
  (11-27, 12-06, 12-08). On 12-08 570cf7fa7c, a 9,187-line perf commit,
  unrolled rowChunk's 38 string slots in request_page.go, a rowSource
  file. The body lists its benchmarks and runs but not the rebuild, and
  it shipped in v0.1.5915, so every upgrader read every call shard again.
  Putting it back now would cost them a second rebuild, so it stays.
  TestRowSourceKeyMovesOnPurpose now pins requestDiskBinary's key: an
  edit to a rowSource file is red until the key is set again, and its
  message asks for the line in the body.
- **A bound on process-wide bytes measures the call alone** (12-02,
  12-04, 12-06). On 12-06 #7032 came back on macOS CI at 34d882f53d
  after 8c00b130f5 took the least of five polls: the extra bytes were
  in every round, from os.Environ() copying ~25,000 slots earlier tests
  left. A profile of the full package run against a lone run found it;
  00bf1c0852 compacts the environment first. On 12-14 97c235af37's
  TestCapturedBodyGrowsToTheLimit read TotalAlloc once, beside the
  package's own allocBytes (least of three runs), and was 1480 bytes
  over on macOS CI (#10143, 40eab4564f). Grep the package for its
  helper before writing a MemStats pair.
- **A path or rule that differs by OS is tested on each OS** (10-11,
  12-04, 12-05). On 12-05 32a6edd7ae's TestCindyOffReadsNoneOfItsAgyOrCodex
  placed Cindy's files under CindyDirs() and then set XDG_CONFIG_HOME.
  On Linux os.UserConfigDir() follows it, so the files were left in a
  folder no longer Cindy's and the test was red on ubuntu CI (#9038,
  d1a35a8f89). Its body said xiaomi-gpu was unreachable "so no
  wsl-run", and was pushed without a Linux run: an honest record of a
  check that should have waited or gone to CI first.
- **Nothing a review found is merged as is** (10-05, 11-15, 12-04).
  #885 and #826 merged with their own new test failing, #846 with four
  known-wrong translations. On 11-15 plugins#1183 merged 38 minutes after
  a harm scan asked for a tool-loop test, without one. On 12-04
  plugins#1949 (06ecc9ae) merged with "Left as is" for a header comment
  that said the fetch rewrites fields the code sends as given; fixed in
  plugins 39cb7b7b (subq 0.1.1).
- **Work on a path every request or poll takes is costed at that rate
  and its largest input** (10-14, 10-18, 12-02). On 12-02 ggbdpq's #8491
  patch read and parsed every synced day of every other computer since a
  balance was typed, on each ask, and /api/providers and the Usage
  page's cards ask on every poll. Caught at the port: 1cdf1dac0 keeps the
  sum with the days' path, size and time written, and its test is red on
  the patch alone (5 reads for 5 asks).
- **A record is written once its run has ended** (10-17, 10-28,
  11-18). On 11-18 97e0ecdaa was pushed with the GUI suite at 3736
  tests and 127 red, "the rest" of them left to another session.
  f4b202030 (11-18) said "running on mica at push time; result goes on
  #6034", and v0.1.4408 was tagged on it. The result came 40 minutes
  later with internal/dirent (#7031) and an internal/gui test (#7032)
  red, both "pass alone": the tag shipped past two reds no one had
  looked at.
  On 12-05 7a7a01a0c4 recorded its full suite as "queued on mote …
  not finished at push", the third day (12-02, 12-04) a run left for
  after the push wrote no result anywhere. A new lesson is first
  checked against this list: the 12-02 entry restated this rule.
  On 01-02 three security fixes, two marked Urgent, were pushed and
  tagged with their own package "still going": a6fc2dade7
  (internal/gateway), 2450dfc9f9 (internal/agent, library, provider)
  and df0faa27b3 (internal/agent, v0.1.8267).
  df0faa27b3 quoted the key in every launch line and ran the launch,
  agy, Cursor and key tests by name. TestWSLAgyPick, in the same
  package, pinned the unquoted line and was red on main until
  931db161e4, when the author's whole run ended. An Urgent trailer
  doesn't make a package's run optional: it is minutes, and a test
  named for another thing (TestWSL*) that pins the changed text is
  found by grepping the tests for that text, not by its name.
- **One full suite runs on a machine at a time** (10-16, 10-17, 11-16).
  On 11-16 64c426158 ran the GUI suite on mica beside another session's
  full suite, was pushed with it still running, and named its 90 reds by
  page, not by issue.
  On 12-02 the lock itself stalled WSL. One `make test-ui` had held it
  for 8h45m, because its last file had been hung for 6h and node --test
  has no timeout. Seven suites were queued behind it, and two commits
  (2d0d63b2d, 5bcdf706d) shipped without the full suite. be477b9c4
  (#8534) gave test-ui a timeout and force-exit. A lock everyone waits
  on needs every run under it to end, so anything taking the lock gets
  a time limit.
- **A check that a value is gone looks past text magpie or the test
  made up** (10-10, 11-10, 11-15). On 11-15 TestMoreKinds checked that
  the user name "ops" was gone, and the made-up name for it, eight
  letters from a key new each run, was zpxopsat: ubuntu CI red at
  500f39886. #4345 had the same red on mote on 11-12, filed as "passes
  on rerun" with its output lost. A probe that searched for a key whose
  made-up name spells "ops" (key 2207: dopsubnz) made it red every run.
- **A commit's message is written fresh and read back against its diff
  before the push** (10-15, 11-12, 12-02). On 12-02 72e2e694e (site
  email sign-in) shipped under 292f599e9's gateway message, and its
  correction 456e96082 lost its body to a failed shell step; 25136e869
  holds the record. Three commits for one change, and `git log` on the
  gateway names a commit that never touched it.
- **A commit's `--stat` names only the files its change touched; any
  other file is a stale tree** (11-11, 11-12, 11-13). On 11-13 8c7328f3a
  (remote quotas) wrote 21 files back to 35aaaa4b9^ and took out three
  commits; 926b1e7df put them back.
  Again later on 11-13: 1f05c311d (memory tab) was a `git reset
  --soft` of an older worktree onto fresh origin/main, and undid 45
  files from 610ae1f54..c1312ac15 (49 in its --stat for a 4-file fix).
  c2fd48782 restored them a minute later, byte for byte (`git diff
  --stat c1312ac15 c2fd48782` is the fix's 4 files), before any tag.
  Never `reset --soft` onto a newer base; rebase the commit instead.
- **A red's issue is read to its last comment, and a patch on it is
  taken first** (10-12, 10-17, 10-27, 10-28). On 10-28 JoeyWu-tech's
  #3568 patch sat three days until CI went red on it again (11c427eaa).
  On 12-05 #7605 (settings-search, both engines) got "Seen again …, not
  taking it" at c7e0c7fa84, after 12-04's f67b6f6e7b had named it red
  and taken none; nobody owns it.
- **A mover's min is npm's version when the change lands** (10-16,
  10-18, 10-24). On 10-16 19e9fc47f raised Cursor's min a version behind
  npm, and 53009f81a left Factory one behind (#2557). On 10-18 zed 0.1.9
  was published with no min raised until the review's ccb2eea15.
  On 10-24 factory 0.1.38 (plugins #349, an option a user asked for)
  was published and the min stayed 0.1.37 for four days, until
  490c0a4ad. The rule now also says a plugin version raises the min the
  same day.
These were seen on three or more days. The rules and their evidence are in
[docs/code-standards.md](docs/code-standards.md); a review still checks
each one.

- **One commit, one goal** (10-05, 10-06, 10-28). On 10-28 6e080ca04
  answered psikent (/v1/models says every model takes tools) and windy
  (a group's Context hint names the member a longer conversation skips)
  under one subject that names only the first.
- **A size budget is met, not raised** (10-17, 11-10, 11-12). On 11-12
  coreScriptBudget rose four times in one afternoon (d96403141,
  05cadcafd, 4519eea71, 09e2eef0d), 1,089 bytes, with nothing moved out.
- **Never let magpie's default override a value the user set themselves**
  (10-05, 10-10, 10-17). On 10-17 5a2414acd brought every plugins.yml
  without `settled` up once, Essentials to All. A user who had run
  `magpie plugin preset essentials` themselves wrote the same file, and
  the body doesn't name them (#2749).
- **A checkout, worktree or log belongs to the session that made it**
  (10-09, 10-12, 10-17). On 10-17 another session checked out
  origin/main in 7660399a1's worktree mid-run, and another deleted the
  first part of 17557132c's GUI log.

- **A fix reaches every sibling of the bug** (10-05, 10-06, 10-07). Seen
  six times on 10-05. On 10-07 cd8d64a9's sub2api balance URL was left out
  of the hint shown after a failed read.
  On 12-09 a92ae5902c (#8278) gave TestCodexKeptSocketGoneWhileKeptIsLetGo
  a second for a loaded runner's late pong and left its sibling
  TestCodexSocketThinkingIsNotDead at 200ms. That one went red on macOS
  CI at f6b8c4b240 until bffa0e1308. When a timing bound is widened,
  grep the other tests that use the same fake for that bound.
  On 12-30 885ede2bd4 stopped a sync from writing over the settings a
  user had set on a model in Alma, and named neither #11168 nor
  CodeArts: the same loss in codearts.json, open since 12-22 with two
  contributors' patches on it. Before fixing what a sync writes over in
  one agent's file, search the issues for the other agents it writes.
  The empty logins.json.lock, left by the look at the sign-ins every 30
  seconds, was excused in one test at a time: internal/cli's homeFiles
  (5571d8bc6f, 12-23), then TestSecondSyncWritesNothing (d01dda16af,
  12-27, whose body names the first as a sibling), then
  TestGenerateIsTheAdapters after it went red on CI on 12-30 (#11970,
  c67a343c95). When a test excuses a file that something in the
  background writes, grep every test that walks the same folder and fix
  them in the same commit. c67a343c95, whose lesson this is, didn't:
  internal/cli's `tree` (TestKnownFlagNeverSavedAsValue) needed the
  same skip four hours later (63d85fd091). The grep that finds them is
  every `_test.go` that walks a folder and fails on a file written, in
  a package that imports internal/provider. On 12-31 it found four more
  without the skip (library's instr_pack, mcp_check and tool_skills,
  gui's providers_detect_draft); none of them calls the look's callers
  (provider.Accounts, renewLogins) directly.
  On 01-01 c36aa8f11c made the end-of-test pictures in two GUI files
  (claude-subagent-tag, tray-logos) skip a page a subtest had closed:
  a closed page throws, browser.close() is skipped and node runs on
  until its bar whenever ARTIFACT_DIR is set. #11532 (12-26) had named
  those two among thirteen files with the loop, and #11658 (12-27) two
  more; a grep found 49 such loops in 48 files. It cited neither
  issue, and the other 47 loops waited for 30a1bcc24c. CI never sets
  ARTIFACT_DIR, so nothing showed the 46 files left. When a fix is a
  line repeated across files, grep for the line and search the issues
  for it before committing, then fix every copy or name what is left.
  On 12-31 ac3863be26 (#12015, gaudimla) read a tool written in Chat's
  nested shape on /v1/responses. A client that writes its tools that way
  writes its tool_choice that way too, and the translation still read
  only the flat name, so the choice was dropped without a word and the
  model picked freely; a nested name in allowed_tools left the list
  empty. 70065bb8a1 read both the next day. When a fix reads a new shape
  of one field, look for every field the same client writes in that
  shape.
- **A change re-derives everything built on what it changes** (10-05,
  10-06, 10-07). On 10-07: click-scroll red since 5d871723, four GUI tests
  left red by page-only test runs, and ee2588c2's test race (3e38bd76).
- **A test that fails on main is a bug to fix now** (10-05, 10-06, 10-07).
  On 10-07 dcbae2ef, 76d82528, b2345078, 07e246e5 and e95852e3 each shipped
  past "fails the same on origin/main".
  On 12-05 #7605, red since 11-24 and passed by as "the same on main"
  for 11 days, was two real bugs: e5c2eb9415's /api/page count went
  through the write path and dropped every held list on each Plugins
  opening (a602dee47f), and the search's "near" fallback found "up"
  and "on" inside other words (dadd8531a4). The test was right both
  times; each took under an hour once someone owned it.
- **Merge only the reviewed head, and write what was run before the merge**
  (10-05, 10-06, 10-07). On 10-07 #1037 merged with no record.
- **Real use before building on it, or telling users it works** (10-05,
  10-07, 10-08). Acceptance criterion 5. On 10-08 bbf99143 "not tried on
  Linux" broke Linux vet with the WSL2 distro there, and #1185 was reviewed
  on macOS only.
- **GUI tests in both engines, at narrow widths, in every language**
  (10-05, 10-06, 10-08). Acceptance criterion 4. On 10-08 aff4f9f2's zh-TW
  missed later strings, and usage-ledger was red ~7h after 586f2bce.
  On 12-05 01189746be put the risk mark inside the Claude editor's row
  name and ran ~60 GUI files "that touch the Claude editor", but not
  settings-groups, which reads those names: red in en and zh on both
  engines for 12 hours, unfiled, until #9107 (20ac676105). Its body
  left the whole GUI suite to a run "after this push", whose result is
  nowhere. Grep the tests for the selector a change writes into, not
  only for the page's name.
- **Whatever a test starts ends when the test does** (10-06, 10-08,
  10-11). On 10-11 a CLI-identity ask outliving its test wrote into the
  next test's folder (#1524). 4ee3a76b fixed it in the gateway's TestMain
  only; 9c377231 fixed it for every binary through testenv's marker, but
  the gateway isolates itself without testenv and never set the marker, so
  #1524 came back on CI (a349de82). A guard test now fails if the gateway's
  TestMain doesn't set it.
  On 12-05 three hooks in internal/library started `go Sync()` with
  nothing waiting, and TestHubFollowsAgentsMovedInWSL went red on macOS
  CI when one still wrote while its folder was removed (#9117). Steps
  that ran after the test ended ran under TestMain's HOME, and their
  read of runOn raced the restore. bd9c3a06d3 sends all three through
  one counted resync that the sandbox waits out. A goroutine a hook
  starts is counted where it starts, so a test can wait it out.
- **A timing test leaves room on both sides** (10-08, 10-09, 10-11). On
  10-10 8424a004 assumed two concurrent handlers let go in order
  (3a1ade97). On 10-11 TestMaxRPM and the queued-stream tests (above).
- **A failed read, parse or hash means "unknown"** (10-05, 10-11, 10-12,
  10-13). On 10-12 7a9490638's IP allow list let every address in when
  settings.json couldn't be read (7d9382db2). On 10-13 #2017's patch read an
  unreadable codex-autoreset.json as "no reset spent" (e297a8ab2). When a
  shared reader is wrong, fix it, not a strict copy beside it.
  - 12-05: keeping the last reading is right, but saying a new one came
    back isn't. ReadUsageNow answered ok after a failed read, and the
    near-cap gate counted the turns out on the account as in the kept
    reading, so they had spent nothing; a turn also claimed the reading
    before its reply told it. Turns went past a 90% cap to 92-96% on
    ubuntu CI's race job (#9137). A caller that acts on "read again"
    asks whether the read failed.
  - 12-10: 8eba3ccf41 moves one-computer sign-ins off in an export and
    lists their tokens in plugin-auth.moved.json so nothing here spends
    them. Both readers take a file that doesn't parse as an empty list.
    host.js then lets the moved tokens through. readMoved has the next
    move write the list over, so earlier moves are forgotten (#9744).
    A guard list is read most strictly of all: on a parse failure, keep
    the last good list, and fail the write.
- **Nothing that can block runs under a lock its reader needs** (10-06,
  10-08, 10-11, 10-13). 7cba316b9's timer went red under -race
  (a2afc1828); a fake Codex appended from two goroutines (a75de4c21).
- **Another app's values come from that app** (10-05, 10-06, 10-13).
  accc8c090 sent 127.0.0.1 where Claude Code sends localhost (e0ecf0161).
- **A test named for a guarantee fails when it breaks** (10-08, 10-12,
  10-13). bbe8825c0 (9dd5917a4) and ggbdpq's 44b5b2b96 and e21b1dbc1
  (cc93b566e) passed on the old code. Break it by hand, watch it go red.
- **A test never reaches the network** (10-08, 10-11, 10-13). TestPiPackage
  tested npm's latest pi (f230fa23b); tests waited 30s on models.dev
  (bde11c778).
- **A tag waits for a green run, and a tag is not a release** (10-05,
  10-08, 10-12, 10-13). v0.1.1192/1193 tagged one commit; v0.1.1213 and
  v0.1.1218 never published (#1846). `npm view --prefer-online` a plugin
  version before naming it.
  - Missed from 12-14 to 12-30. Of 1,680 tags, 25 never published.
    Eight, v0.1.7811 to 7818, were held back on purpose because they
    carried #11664's broken New group, and the issue says so: done
    right. The other 17 have no issue: v0.1.7221 to 7227 (the Android
    link, under Red tests and releases), 8042 (mac intel build), 8043
    (arm64 notarising), 7421 and 7631 (mac intel), 7243 (cancelled),
    and 6484, 6506, 6605, 6655 and 6672, not looked into. Seven more
    published on magpie-releases and were never copied to this repo,
    four on an upload GitHub dropped (d22ad0ebcb tries again).
  - From 12-23 to 12-30, 786 of main's 997 Test runs were cancelled by
    the next push (115 green, 96 red). The Android cli job went red
    first at 036eace11d (27515d9fa6 says so); the pushes before it had
    cancelled theirs. A tag waits for a run of its own commit, or a
    later one, that finished.
- **A large commit has a body with what was run** (10-08, 10-12, 10-13).
  ea3d480ed and 1cd814004 (community, no record); 3ccbe6bc1's "push notes"
  hid two red GUI tests (2dcc51417, ba0712888).
  - 12-30: 608cb77dcc added Dynamic routing (36 files, +4324) with a
    body of feature bullets and no record of a run. The next push
    cancelled its own CI run, and it went out in v0.1.8066. It added
    `dynamic` to GROUP_ROUTE_OPTS, a list two tests hold copies of.
    The first run to cover it (bb9b333216) was red in
    site/groups.test.mjs, so a shared Dynamic group's page said
    "Another way" (#11961, d8dc40ff92). routing-group-strategy, a GUI
    file CI never runs, was red in 14 of 18 cases (#11962). A value
    added to a list the app shows: grep the tests and site/ for the
    list's last entry, and run each file that has it.
  - 12-31, the same work a day later: 95ace455ce (31 files, +1007,
    v0.1.8079) had no body at all, and four goals in one commit: an
    all-models default for Dynamic groups, a model blocklist
    (Group.Exclude), New group as a menu, and docs examples. New
    group's click opened a menu instead of the editor. The commit
    fixed the four GUI files it ran and left five red that click New
    group and wait for the editor (#11983, d1fd78e080). `grep -l
    rt-gnew internal/gui/tests` lists them all. When a control's click
    starts doing something else, run every test that clicks it.
- **What the daily logs taught, kept short.** From 10-08 to 11-15 this
  section kept a log of each day's misses and wins. The rules above
  hold most of it; what they don't say is below, one line each, with
  one commit to look up. The whole log is in history:
  `git show dfaca4f2c:LESSONS.md`.
  - What a change runs, besides its own package whole (a `-run` of
    its new tests is not a run of the package, d50ae6fcb):
    - a route: internal/cli and internal/gateway whole. It meets the
      CLI's parity test, the one-port page's list, the read-only key
      and the key slot, and a fix for one reads the others (4623f5419,
      6bdeedc6f);
    - a label or word: internal/tui too (0b8c4bfc3);
    - a package-level value: `go test .`, or lazyre.New for a
      regexp; testenv's eagerHere checks the 65 packages that use
      testenv (8f3f7a46a);
    - a value in a list that tests loop over: grep the tests for the
      list's name (`access.Periods`) and run each package that has
      one (6256d9956);
    - the GUI's scripts: TestCoreScriptBudget at the pushed head
      before the push, again after a rebase (92e760f3d, 5a0e0378c);
    - GUI files picked by grepping the tests for the selectors and
      words the change touches, not by file name; a layout change runs
      every file of its page (2bb201162, 57246b381). A control taken
      out is grepped for by each thing a test finds it by: 2108baf380
      (01-02) took the add sheet's "More in Plugins" tile out of a
      search and mended the three files that name `.more-plugins`,
      while plugin-pick-sub found it as `.tile[data-pick="plugins"]`
      and was red in 22 tests until 3df3d7c1ef;
    - a new API the page calls: menu-scroll.test.cjs, whose fixture
      throws on any path it doesn't list, and every test that counts
      the page's requests. 95c893afd's /api/groups/savings left
      group-share and menu-scroll red for a day (ddd56dbd1,
      a17eb70d5); the fix for #8263 mended the group-* fixtures and
      missed menu-scroll, whose /api/page-away red (#7661) had sat 6
      days;
    - a vendored tree: which guards it answers to is decided once, in
      its MAGPIE.md (0caa09b3d);
    - the updater: a full run, on the Windows or Linux box if the Macs
      are busy, since a broken updater can only be left by hand
      (14807bcf2).
  - Records: a pointer ("see push notes") is not a record (2f34649a6).
    Grep the bodies for a template's placeholder before pushing
    (SUITE_LINE, 728cb2d29). A `--stat` with files the change never
    touched is a stale index: stop (85e6ec540). A suite pushed past
    "at the coordinator's ask" has its result put where the commit
    points (32c830fc1).
  - CI: a cancelled run tests nothing, and on 11-14 57 runs in a row
    were (63c91cae5 to 07a62b373). Read `attempt` before calling a
    run green (a1f7b8c13). Publish in tag order, or pass `--latest`
    (v0.1.1255).
  - Reds: `git bisect` a red on main before shipping past it
    (2bb201162, two runs). Read the issue's last comment before
    starting, port a patch already on it (yinwu01's 86e12bbd), and
    close it in the fix (`Fixes #N`, #6677). A guard red the same
    way again and again gets its measure fixed, not another cut
    (#5918, 6cc182339).
  - Tests: find a labelled row by its label, not a word in it
    (07af9f86a). Count the work, not runtime.MemStats (efdca11be). A
    margin under a deadline that also covers starting something
    starts it first (86825005e). A time set from the clock, then read
    again, allows the time between (e730a14dc). A Windows rule judges
    each test of that agent for its system (6e2aa8e32).
  - Size budget: a move out of the core checks every caller of what
    it moves (287a1ffa2), and joining lines or dropping a feature to
    fit is not meeting it (e4ea31321, 23457a51f).
  - A plugin for a vendor the maintainer declined: search the closed
    issues and PRs and docs/contributors.md for the vendor's name
    before reading the diff (plugins#601).
