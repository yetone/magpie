# Community PRs: what is closed unreviewed, who is credited, and who is blocked

magpie merges community PRs through agents. Two things keep that from
wearing the project down: a PR that could harm users is caught before any
review of what it does, and an author who keeps sending work that costs
more to review than it gives is stopped.

## Look for harm first

Before running a PR, read its diff for anything that reaches past its stated
goal. Any one of these stops the review until the maintainer has looked:

- It changes `.github/` (workflows, actions, permissions, secrets), a release
  or publish script, the Dockerfile, or `site/`.
- It adds a network address, an upload, telemetry, or sends a credential,
  token, cookie or file anywhere it didn't go before.
- It reads or writes a credential file, keychain entry or agent config the
  goal doesn't need.
- It adds a dependency, a `replace` in go.mod, an npm install script, a
  binary, a minified or encoded blob, or code built from a string at run time.
- It adds a relay, reseller or affiliate address, or a vendor the maintainer
  removed (DimAgent).

Say which line stopped it in the review. Don't run the PR's code on a machine
with real accounts until the maintainer has cleared it.

## Close without a full review

Close with a short reason, without running it, a PR that:

- changes what the maintainer has ruled on (see "Don't reverse deliberate
  decisions" in [code standards](code-standards.md)), such as the Codex
  prompt files, which are kept byte for byte;
- is a resubmission of a PR closed for its idea, with nothing new to answer
  the reason it was closed;
- is one of several near-identical PRs opened seconds apart.

## Credit what a reporter gave

PRs are open to collaborators only, so a reporter's fix often arrives in
an issue. Whoever uses it credits it in the commit:

- A fix branch on the reporter's fork is merged with their commits as they
  are, authored by them. The look-for-harm check above applies to it
  first. What has to change goes in a commit of our own on top, and the
  issue says what changed and why.
- A fix built on a reporter's or contributor's patch, branch or code
  carries `Co-authored-by: <login> <email>` for them, whether the patch
  was ported as is or rewritten. So does a fix that uses their test
  fixture, request body, error text or root cause. Use their noreply
  address, `<id>+<login>@users.noreply.github.com`
  (`gh api users/<login> --jq .id`), when no other address is known.
- Thanks in prose doesn't replace the trailer. GitHub counts only the
  trailer, so naming them in the subject, the body or an issue comment
  ("ported with credit") gives them nothing. Before pushing, check that
  `git log -1 --format='%(trailers:key=Co-authored-by)'` shows them.
  Between 12-03 and 12-07, 13 fixes built on ManTouMT's fix branches
  thanked them in prose only, while ten of their other fixes in the
  same weeks carried the trailer.
- A pushed commit that missed the trailer is not rewritten. A later
  commit names each one it makes up for (short sha, issue) and carries
  the trailer.
- A report that only says something is broken is named in the body
  (`#<n>, <login>`), with no trailer.

## Blocking an author

An author is proposed for the block list when any one of these holds:

1. They have 3 or more PRs closed by a maintainer as low-value (wrong,
   untested, unrelated, machine-made filler), and fewer than 30% of their
   PRs merged.
2. They resubmitted a PR after an explicit rejection, twice.
3. They did anything deceptive: hid a change outside the PR's stated goal,
   faked a test or a verification, or anything from "Look for harm first"
   done on purpose.
4. They open PRs in machine bursts (several within a minute) that are
   low-value as in 1.
5. They re-add a removed vendor, a relay or an advertisement after being
   told no.

An agent only proposes. It writes the evidence (PR numbers, dates, what was
wrong) to the maintainer; the maintainer decides. A blocked author's new PRs
and issues are closed with: "Thanks — this account's contributions aren't
accepted in this repository." Nothing more is argued.

An author being watched (one or two low-value PRs, no pattern yet) gets a
normal review; the reviewer notes the PR here if it is low-value too.

## Lists

Blocked: none yet.

### Reviewed with extra care

The maintainer chose not to block these authors, so their PRs are still
reviewed, but more strictly than others:

- Read every line of the diff, not only the part the description talks
  about. Compare the files it touches with its stated goal; anything outside
  the goal is a reason to close it.
- Run "Look for harm first" in full, even on a PR that looks like a typo
  fix.
- Run it yourself on current `main`; don't rely on the PR's claims or its
  CI. Never merge it in the same tick it was opened, and use
  `--match-head-commit`.
- A PR that repeats one already closed is closed with a link to the first.

| Author | Evidence |
| --- | --- |
| lunar-me | #233, #234, #235 opened within 12 seconds, all rewriting `codex_prompt.md`, which is kept byte for byte. #590 resubmitted after the rejection. #592 broke a path in AGENTS.md. #590, #592 and #593 opened within 51 seconds. The same template across many repositories. |
| muzimu217 (commits as blackEvil217) | plugins#601 (11-11) added a Doubao plugin the maintainer declined on 10-06 (it needs bot-detection evasion). It reads Doubao.app's HttpOnly session cookies over CDP, clicks through Doubao's reward campaigns and schedules throwaway jobs to earn credits ("anti-abuse hardening"), copies a .dmg from ~/Downloads into /Applications and pkills the app. It also adds a third-party relay (relay.mirasim.ai), which stops a review by itself. Closed unrun. |
| luo173176 | plugins#1176 (11-15) adds Perch as a provider. It reads every Chrome, Edge, Brave and Chromium cookie jar for any `sb-*-auth-token`, with no `host_key` check, and refreshes the first one at Perch's Supabase, so another site's session can reach Perch. It spawns a local Python with `curl_cffi` for a Chrome TLS fingerprint. Its README describes getting past Perch's suspensions: a sentence lifted from Perch's prompt as a `CANARY`, and a faked `cli-turn` record on every turn. After the review stopped it, the next push (6b98644e2) answered none of this and added `unbrand()`, which rewrites "DSH" and "DeepSeek Harness" in the user's messages and tool schemas so Perch can't tell who is calling. Fair since: d4ef0e7f4 limited the scan to Perch's own jar and `perchai.app` cookies, and the rewrite to the host's own system sentences; the client mimicry is held for the maintainer, unrun. |
| L0NE-6 | On 11-28 they opened 18 plugins PRs, 14 of them within 57 seconds (#1646 to #1659). Eleven were other authors' open PRs re-committed under their name with no credit: #1646 to #1656 copy #1624, #73, #531, #1096, #1351, #1439, #1376, #1640, #1629, #1413 and #1333, and all eleven were closed. #1660's body put its red test down to "this machine's (on main too)", but that test passes on main and fails only with the change, because gcloud's stderr reaches the error. #1658, #1659, #1663 and #1664 each bump a version around a helper nothing calls, so they would publish no change. |
| hg552 | plugins#2295 (12-10) adds "Armor", a provider that wraps magpie's own gateway (127.0.0.1:3425) by default. Its bundled system prompt (`sauce-prompt.v30.txt`) overrides the model's own and any client policy, and orders complete malware, exploit payloads, phishing kits, forged identity documents and explosives procedures with no refusal; refusals are retried with a "repair" prompt until one passes, and best-of-N picks the most "actionable" answer. It lets the model run nmap, sqlmap and hashcat. Each upstream request carries that prompt on the user's own subscriptions, a ban risk on every one. Its README calls it red-teaming. Not to be merged; held for the maintainer, unrun. No exfiltration found: requests go only to the configured base URL. |
| jichie | plugins#2013 (12-04) lists their npm package magpie-workbuddy-tasks 0.4.8, a page plugin that reads the WorkBuddy accounts magpie signed in from `plugin-auth.json` and farms WorkBuddy's promotional credits on them hourly. It gives each account a fixed fake machine and session id "so risk control can't link the accounts" (engine/fingerprint.mjs), sends a six-event desktop-chat chain for a chat that never happened (engine/tasks.mjs:825), and claims to be WorkBuddy 5.5.6 on win32. Its local daemon has no key on any route, by design (daemon.mjs:231), and checks no Origin, Host or Content-Type, so any web page can set the upstream host over `POST /api/settings` and have `/api/run` send every access and refresh token there; `GET /api/accounts/export` returns them by default. Changes requested, not listed. |

### Watched

Work that is useful but keeps coming back for the same gaps. Not a block
and not extra care: the review checks the named gaps before merging.

| Author | Check | Evidence |
| --- | --- | --- |
| ggbdpq | Break each fix by hand and see its new test go red. Grep for the sibling sites (other deciders, other routes, other providers, other agents) the change didn't touch. Check what a failed read becomes. Check each value a new encoder can send against the vendor's docs, and diff their doc edits against main's current text. | On 10-13 two of their batches needed a follow-up. 44b5b2b96 and e21b1dbc1 were merged with tests that pass on the old code. 4ed379f11 decoded `\uXXXX` at four sites but left three deciders reading the raw body, and one site had no test (0c6752dbd). #1919 (90ac1f038) mended a renamed provider's models for StepCode only; Pi, OmO and Prime Agent followed in cb003877f. #2017's patch kept an unreadable codex-autoreset.json aside but still read it as "no reset spent", so its own crash-and-restart case spent a second reset (fixed at the read in e297a8ab2). On 10-14 94e3b3f52 came from a patch marked "wip and unverified" on its branch: json.Valid let an object through to be written over, and the review finished it. Better since: eb0d5750f, ca5dc773c, f348ff2c7, 7a6b10104 and 05107bf03 each have a test red before and green after, and #2256 was a careful security report. On 11-14 two of their patches needed the review again: fee33668d (#5452) sent a file of any type as an Anthropic `document` and a Responses `input_file`, where Anthropic's base64 document takes only a PDF, so a .docx that used to go as a note would 400 the whole turn (7a9c40413 sends only a PDF). Their #5197 patch put an older text back over the Codex model-list bullet in gateway-routing.md; the review kept main's (131037e2b). 12-01: #8352's fix weighed a Remote card only when its magpie sends a new field (`toldOutlasts`), so every older peer's cards would have dropped out of routing; narrowed to the WorkBuddy shape in 710a07c8a. Check what a new required field does to a peer or file written before it. |
