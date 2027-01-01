// The credits read from commit subjects (credits.mjs). Every subject here is
// one from yetone/magpie's own history, word for word.
import test from "node:test";
import assert from "node:assert/strict";
import { role, parse, parseBody, bodyRefs, commitRefs, credit, everyone, thanks, what, wall, renderWall, renderWallHead, wallData, logins, slug, anchors, PAGE_IDS, checkedX, avatar, replay, cards, deck, unlinked, authorKey } from "./credits.mjs";
import { titleOf } from "./cards.js";
import { authors, commitLogins, excluded, same, xAccounts, profiles, aliases, toLookUp, honoured, discordJoins, xOfLink, discordOfLink } from "./credits-cli.mjs";
import { mkdtempSync, writeFileSync, rmSync, readFileSync, mkdirSync } from "node:fs";
import { execFileSync, spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { fileURLToPath } from "node:url";
import { join, dirname } from "node:path";

const names = (subject, opts) => credit([{ subject, author: "yetone", email: "yetoneful@gmail.com" }], opts)[0].map((p) => p.name);
const via = (subject) => credit([{ subject, author: "yetone", email: "yetoneful@gmail.com" }])[0].map((p) => `${p.name}/${p.via.join("+")}`);

test("a reporter named on Discord or X is credited, with where", () => {
  assert.deepEqual(via("library: an MCP router says which computer it is, so an agent can pick between two (packinggoodsllc_07668 on Discord)"), ["packinggoodsllc_07668/Discord"]);
  assert.deepEqual(via("gateway: a HEIC photo goes to the vendor as JPEG, or PNG with alpha (qikamatata on X)"), ["qikamatata/X"]);
  assert.deepEqual(via("redact: a decimal's digits are not masked as a number of their own (willz, Discord)"), ["willz/Discord"]);
});

// Bodies from yetone/magpie's history, word for word (wrapped as written).
const body = (subject, b, opts) => credit([{ subject, body: b, author: "yetone", email: "yetoneful@gmail.com" }], opts)[0].map((p) => `${p.name}/${p.via.join("+")}`);

test("a reporter a commit's body names is credited, with where", () => {
  // 7f11dfc77 (v0.1.4519)
  assert.deepEqual(body("gateway: a Gemini CLI sign-in goes without Claude Code's billing line, so Gemini's cache reads its prefix",
    "Reported on X by @niyezaimenglima: Claude Code on a Gemini model through\nmagpie showed a cache hit rate of 0.\n\nCause: Claude Code's first system line, x-anthropic-billing-header, carries\na cch= that changes every turn (#1600)."), ["niyezaimenglima/X"]);
  // a1f56720c, 4e7661adc, 225d521cd, cfcd6648f
  assert.deepEqual(parseBody("tail Desktop gives it.\n\nReported by 4 v5 on Discord.\n"), [{ name: "4 v5", via: "Discord", sure: true }]);
  assert.deepEqual(parseBody("Reported by ylorn. on Discord (11-06): choosing apps in Alma, a question\nabout one app was answered with another's facts.").map((n) => n.name), ["ylorn."]);
  assert.deepEqual(parseBody("Reported by 教父 on Discord.").map((n) => `${n.name}/${n.via}`), ["教父/Discord"]);
  assert.deepEqual(parseBody("Reported by MYCF711 (Discord, issue #4420).").map((n) => `${n.name}/${n.via}`), ["MYCF711/Discord"]);
  // 3e3196222: a package in the body's Not changed line is nobody
  assert.deepEqual(body("provider: Request headers to pass, the agent's own values to its provider",
    "  TestSignPassesClientHeaders.\n\nRequested by 3jRzfF52Qx on X.\n\nNot changed: omp (@oh-my-pi/pi-coding-agent 18.10.3) reads only its agent"), ["3jRzfF52Qx/X"]);
  // 5099be8b0: after a semicolon; the branch's porter is not the reporter
  assert.deepEqual(parseBody("Ported from Q呀's (qq01-hub) branch fix/7901-tolerant-model-modalities:\nFiendSaws's fix, with Q呀's shape tests; reported by FiendSaws.").map((n) => n.name), ["FiendSaws"]);
});

test("a Reported-by: trailer credits each name it holds, with where", () => {
  const got = (b) => parseBody(b).map((n) => `${n.name}/${n.via}${n.github ? "/" + n.github : ""}`);
  // fbbdf6e05, c8eb7b387, 48ae0884b
  assert.deepEqual(got("./internal/gateway suite and ./... weren't run here.\n\nReported-by: isjiajia01, sounfury\nCo-authored-by: ggbdpq <ggbdpq@gmail.com>"), ["isjiajia01/null", "sounfury/null"]);
  assert.deepEqual(got("full Go and GUI suites run after the push, under mote's suite lock.\n\nReported-by: 辰林鸭~ (Discord)\n"), ["辰林鸭~/Discord"]);
  assert.deepEqual(got("200 with 0.1.42's code (plugins f2b0dac's record).\n\nReported-by: jihuayu (plugins#461, #4004)"), ["jihuayu/null"]);
  // ff415f39c: a noreply address is the GitHub login, and is never kept
  const ff = "/responses rather than chat is not confirmed.\n\nReported-by: Mmx233 <36563672+Mmx233@users.noreply.github.com>\nReported-by: Edward4226 <Edward4226@users.noreply.github.com>\nReported-by: mahiro233 (Discord)\nCo-authored-by: Mmx233 <36563672+Mmx233@users.noreply.github.com>";
  assert.deepEqual(got(ff), ["Mmx233/GitHub/Mmx233", "Edward4226/GitHub/Edward4226", "mahiro233/Discord"]);
  assert.doesNotMatch(JSON.stringify(credit([{ subject: "x: y", body: ff }])), /@|noreply/);
  // 30a0bfe88, 708ae4144: an alias in the bracket is not a second person
  assert.deepEqual(got("Co-authored-by: mdwsk88 <11055210+mdwsk88@users.noreply.github.com>\nReported-by: mdwsk88 (dawei on Discord)\n"), ["mdwsk88/null"]);
  assert.deepEqual(got("Reported-by: Fallmonkey (GitHub MonkeyLeeT)"), ["Fallmonkey/null"]);
});

test("a body credits only the reporters, not who else it names", () => {
  // a7bd7a0fe: who diagnosed it is not who reported it
  assert.deepEqual(parseBody("Reported by Winnie7572 on X; diagnosed by tkhs101 in #7496.\nCo-authored-by: ggbdpq <ggbdpq@gmail.com>").map((n) => `${n.name}/${n.via}`), ["Winnie7572/X"]);
  // 8b70b7d97: the alias in brackets is the same person, not a second one
  assert.deepEqual(parseBody("Suggested by @faithleysath (matrix0487 on Discord): the usage ledger now\nkeeps what each request received back (down_bytes)").map((n) => n.name), ["faithleysath"]);
  // 72109ea0e, 243594410, a4916aec1: who confirmed, reproduced or filed it is not the reporter
  assert.deepEqual(parseBody("its own means every model, as before. Reported by willywang, confirmed\nagain on v0.1.1320 by LoKi (lokic7123-star).").map((n) => n.name), ["willywang"]);
  assert.deepEqual(parseBody("400 \"invalid tool call arguments\". Reported by xiaobaifly7 and reproduced\nindependently by Shane-Meng (\\n\\n\\n@pytest.mark…).").map((n) => n.name), ["xiaobaifly7"]);
  assert.deepEqual(parseBody("Reported by ChangQiu on Discord and filed as #4853 by ZyphrZero. The\nwithoutLiteMetadata patch and its two tests are ported from").map((n) => `${n.name}/${n.via}`), ["ChangQiu/Discord"]);
  // e50d73aa3, 572a1757c: everyone in the list, nobody after it
  assert.deepEqual(parseBody("Reported by TimWongUp, nativeas, tianhao2316-beep, mxl2498, cunnak and\nTsuki-hash, on Windows and macOS.").map((n) => n.name), ["TimWongUp", "nativeas", "tianhao2316-beep", "mxl2498", "cunnak", "Tsuki-hash"]);
  assert.deepEqual(parseBody("Reported by OldSuns, ggggggggggz and track23; the fix is skygunner's branch fix/3136-agent-magpie-preview-sweep").map((n) => n.name), ["OldSuns", "ggggggggggz", "track23"]);
  // c30d3b7b6, 19f6ce16a, e50d73aa3: the owner, a phrase mid-sentence
  assert.deepEqual(parseBody("couldn't even pause on its own. Asked by the owner: is that by design?\nOnly the lazy first load was."), []);
  assert.deepEqual(parseBody("- TestHubSearchOffGivesToolsOnDemand (gateway, fake hook): hub/claude\n  and hub/claude~<project> list find_tools and call_tool; asked by the\n  bare id; codex keeps every tool;"), []);
  assert.deepEqual(parseBody("cleans it with a bare `defer os.RemoveAll(tmp)` (internal/agent/preview.go).\nTwo consequences reported by OldSuns: when the removal fails"), []);
  // 8031edc78: the maintainer is nobody
  assert.deepEqual(body("agent: AtomCode support — one provider account, one model table per catalog model, as its own sign-in writes (#736)", "Reported by yetone on #736. go vet, builds (darwin, GOOS=linux, GOOS=windows) and go test -tags nogui"), []);
});

test("a body's credit keeps every rule a subject's has", () => {
  const c = { subject: "gateway: a Gemini CLI sign-in goes without Claude Code's billing line, so Gemini's cache reads its prefix", body: "Reported on X by @niyezaimenglima: Claude Code on a Gemini model through\nmagpie showed a cache hit rate of 0.\n", v: "0.1.4519" };
  assert.deepEqual(wall([c]).map((p) => [p.name, p.via, p.releases[0].v]), [["niyezaimenglima", ["X"], "0.1.4519"]]);
  assert.deepEqual(wall([c], { exclude: ["NiYeZaiMengLiMa"] }), []);
  // an X handle a GitHub profile names is that GitHub person, unless two do
  assert.deepEqual(wall([c], { xAccounts: { someone: "niyezaimenglima" } }).map((p) => [p.name, p.github]), [["someone", "someone"]]);
  assert.deepEqual(wall([c], { xAccounts: { someone: "niyezaimenglima", other: "niyezaimenglima" } }).map((p) => p.name), ["niyezaimenglima"]);
  // an agent named as a reporter is still an agent
  assert.deepEqual(body("x: y", "Reported by Codex."), []);
  // a body name lets a lone bracketed subject name be trusted
  assert.deepEqual(credit([{ subject: "routing: the group being edited reads as selected (Jiabubu)" }])[0], []);
  assert.deepEqual(credit([{ subject: "routing: the group being edited reads as selected, its Save in reach (Jiabubu)", body: "Reported by Jiabubu on Discord (#feedback).\n" }])[0].map((p) => `${p.name}/${p.via.join("+")}`), ["Jiabubu/Discord"]);
});

test("several people in one bracket are each credited", () => {
  assert.deepEqual(names("masking: a record names the provider the request went to, not the group's first member (Max You and Linka on Discord)"), ["Max You", "Linka"]);
  // the first is bare, so it needs naming elsewhere: here a commit that
  // credits TJHHHH on Discord
  const commits = [
    { subject: "codex: the restart advice after a model or catalog change names the app-server codex sessions share (\"codex app-server daemon restart\"), on Windows and WSL too (TJHHHH, luci on Discord)" },
    { subject: "codex: a model picked in the Codex app is the one it runs (TJHHHH on Discord)" },
  ];
  assert.deepEqual(credit(commits)[0].map((p) => p.name).sort(), ["TJHHHH", "luci"]);
  assert.deepEqual(credit(commits.slice(0, 1))[0].map((p) => p.name), ["luci"]);
});

test("a lone bracketed handle is credited when shaped like one or named elsewhere", () => {
  assert.deepEqual(names("guard: the local masking model reads text a third faster on amd64 (mrwl666)"), ["mrwl666"]);
  const lone = { subject: "gui: Busy models last takes a custom threshold, 1 to 9999 (axelburks)" };
  assert.deepEqual(credit([lone])[0], []);
  const both = credit([lone, { subject: "search: searchers picked to follow the one named, tried in their order when it fails (axelburks on Discord)" }]);
  assert.deepEqual(both[0].map((p) => p.name), ["axelburks"]);
  // a body that opens with the name, as written, names it (00d8aac59, wowbbs
  // on Discord asked why the wall left them out)
  const opener = { subject: "routing: Free quota by expiry spends the soonest-lapsing free quota first (wowbbs)", body: "wowbbs (and shamen_xiaohong) keep check-in free accounts in one group:\nWorkBuddy CN x2, MiniMax Code" };
  assert.deepEqual(credit([opener])[0].map((p) => p.name), ["wowbbs"]);
  assert.deepEqual(credit([{ ...opener, body: "Wowbbs keeps" }])[0], []);
  assert.deepEqual(credit([{ ...opener, body: "The group keeps wowbbs's accounts" }])[0], []);
  // a commit's hash or a sponsor opening the body is no person
  assert.deepEqual(credit([{ subject: "gui: app.js's budget holds the Add sheet's partner taglines (7d369c217)", body: "7d369c217 put each partner's tagline under its name" }])[0], []);
  assert.deepEqual(credit([{ subject: "gui: Kimi Code's region picker says to pick by the account's region (Kimi)", body: "Kimi (a sponsor) asked for two things on 10-27" }])[0], []);
});

test("a quote after the name is not part of it", () => {
  assert.deepEqual(names("zen: Test with the public key asks each API for a free model Zen serves on it, and leaves out an API no free model is on (z'x on Discord; #2385)"), ["z'x"]);
  assert.deepEqual(parse("zen: Test with the public key asks each API for a free model Zen serves on it, and leaves out an API no free model is on (z'x on Discord; #2385)").refs, [{ repo: "yetone/magpie", n: 2385 }]);
});

test("the maintainer, the owner and descriptions of someone are nobody", () => {
  assert.deepEqual(names("plugins: the GitHub list waits up to 3s for a repository's https icon fetched the first time (yetone: 非官方插件显示不出来 logo)"), []);
  assert.deepEqual(names("tray: with the menu bar's magpie icon off, a click opens the panel on the tab left last, not Allowances (the owner: 每次都会自动跳转到 allowances，我记得之前是可以的)"), []);
  assert.deepEqual(names("gui: a Claude account saved in magpie can be removed while Claude Code is signed out (𝕏 user on Discord: a banned account logged out, and its line in Providers had nothing to remove it with) — saved accounts are listed"), []);
});

test("code, labels and words beside an issue number are not people", () => {
  for (const s of [
    "plugin: gateway key limits are the Key limits plugin on the gateway's budget point (P3)",
    "routing: picking Live or a day keeps the page where it is, and a list with no requests says what it is for (Image #59) — a day or Live picked",
    "gui tests: the Routing page's tests pick a day from the date bar, not the By request button (#860 flake) — remote-group-served's zh case",
    "mcpauth: a sign-in asks for offline_access when the authorization server offers it, so Vercel's MCP stays signed in (#615: \"vercel老是掉\"; Neon, Notion and Supabase stay) — mcp.vercel.com's",
    "codex: a client's access_programs and the account's extraBody reach the ChatGPT backend, and its refusal comes back as it said it (magpie-releases#18)",
    "efd1b697e sessions: a cached file's calls are read into a slice made for them",
  ]) assert.deepEqual(names(s), [], s);
  // a word beside a credit is a person only when named somewhere else
  assert.deepEqual(names("agent: Claude Desktop on magpie keeps the language picked signed in with Anthropic (memory, Osal on Discord)"), ["Osal"]);
});

test("issue and PR numbers are kept for their authors, in either repository", () => {
  assert.deepEqual(parse("redact: a file named like an address (…@2x.jpg) is not masked as an email (#3029)").refs, [{ repo: "yetone/magpie", n: 3029 }]);
  assert.deepEqual(parse("redact: Codex's tool server names, stream_options and snake_case words go as written (#3143, #3144)").refs.map((r) => r.n), [3143, 3144]);
  assert.deepEqual(parse("provider: Devin's plugin min is 0.1.30, its opt-in cache keepalive (plugins#592)").refs, [{ repo: "magpie-community/plugins", n: 592 }]);
  assert.deepEqual(parse("provider: WorkBuddy's mover asks for opencode-workbuddy-auth 0.2.9, whose declared models take images (plugins #572)").refs, [{ repo: "magpie-community/plugins", n: 572 }]);
  const s = "redact: Codex's tool server names, stream_options and snake_case words go as written (#3143, #3144)";
  const issueAuthors = { "yetone/magpie#3143": "hhh2210", "yetone/magpie#3144": "dependabot[bot]" };
  const got = credit([{ subject: s, author: "yetone" }], { issueAuthors })[0];
  assert.deepEqual(got.map((p) => [p.name, p.github]), [["hhh2210", "hhh2210"]]);
  // a name and an issue in one bracket: both
  assert.deepEqual(names("provider: a Max output kept for a model no longer listed doesn't block the editor's Save (#3305, LoKi)", { issueAuthors: { "yetone/magpie#3305": "LoKi" } }), ["LoKi"]);
  assert.deepEqual(names("sessions: Terminal is opened through proc.Command, as every command magpie runs is (spotted by @hezhizhen in #103)"), ["hezhizhen"]);
});

test("an issue a body calls the same report credits its author, and nobody else the sentence names", () => {
  // b10ae36e3 (v0.1.4910), word for word as wrapped
  const b10 = {
    subject: "davsync: an unchanged preview lists its parts as [] (#7855)",
    body: "When nothing changed on either side, syncOnce returns before the plan's\nParts are filled, so Settings > Sync's Preview got {\"parts\": null} and\nsyncfiles.js's plan.parts.filter threw \"Cannot read properties of null\n(reading 'filter')\" instead of showing \"Nothing to sync\".\n\nLanded as qq01-hub wrote it (fix/davsync-preview-empty-parts,\n4eeb0ef30).\n\n#7078 (Caho1, 11-18) is the same report, on S3, and 6westboy9 met it on\nGitHub sync. yhdhaidong's patch there, which ggbdpq verified, took the\nsame server-side direction; this one guards the GUI as well.\n\nFixes #7855. Fixes #7078.\n\nCo-authored-by: hqq-hqq <220284859+hqq-hqq@users.noreply.github.com>\nCo-Authored-By: Claude Code <noreply@anthropic.com>\n",
    author: "Q", email: "3126197382@qq.com", v: "0.1.4910",
  };
  assert.deepEqual(bodyRefs(b10.body), [{ repo: "yetone/magpie", n: 7078 }]);
  assert.deepEqual(commitRefs(b10), [{ repo: "yetone/magpie", n: 7855 }, { repo: "yetone/magpie", n: 7078 }]);
  const issueAuthors = { "yetone/magpie#7855": "qq01-hub", "yetone/magpie#7078": "Caho1" };
  assert.deepEqual(credit([b10], { issueAuthors })[0].map((p) => `${p.name}/${p.via.join("+")}/${p.github}`).sort(), ["Caho1/GitHub/Caho1", "Q/GitHub/", "qq01-hub/GitHub/qq01-hub"]);
  assert.deepEqual(wall([b10], { issueAuthors }).find((p) => p.github === "Caho1").releases, [{ v: "0.1.4910", what: ["davsync: an unchanged preview lists its parts as []"] }]);
  // the bracket's name is how the body wrote the author, not a credit of its
  // own: a lookup that fails names nobody
  assert.deepEqual(credit([b10], { issueAuthors: { "yetone/magpie#7855": "qq01-hub" } })[0].map((p) => p.name).sort(), ["Q", "qq01-hub"]);
  // d0d8e02c2: "The same report is #N"; the fork branch's author is not its reporter
  const d0d = "dolacmeo on X: hiding a sidebar page works when it is set, then the page\nshows again. The same report is #7335 (Beyfish), with eisen0419's fork\nbranch 9997313c.\n\nNot taken from 9997313c: the change to plugin page keys for duplicate\npackages (pluginpage.go), which #7335's reporter asked to keep separate.";
  assert.deepEqual(bodyRefs(d0d), [{ repo: "yetone/magpie", n: 7335 }]);
  assert.deepEqual(credit([{ subject: "gui: a plugin's page left out of the sidebar stays out after a reload (dolacmeo on X)", body: d0d, author: "yetone" }], { issueAuthors: { "yetone/magpie#7335": "Beyfish" } })[0].map((p) => `${p.name}/${p.via.join("+")}`), ["dolacmeo/X", "Beyfish/GitHub"]);
  // 398f8469b, d47c0fea0: a bug or a failure is a report too
  assert.deepEqual(bodyRefs("while Codex pointed straight at the same relay compacted fine, and a new\nconversation worked. #1523 (jswysnemc, anyrouter) is the same failure."), [{ repo: "yetone/magpie", n: 1523 }]);
  assert.deepEqual(bodyRefs("#1513 (sunxwei, native Windows 0.1.1157, CODEX_HOME=F:\\codex-home) is the\nsame bug. Windows has no shell to borrow from"), [{ repo: "yetone/magpie", n: 1513 }]);
  // a plugin commit's bare #N is the plugins repository's
  assert.deepEqual(bodyRefs("#12 and yetone/magpie#34 are the same report.", "magpie-community/plugins"), [{ repo: "magpie-community/plugins", n: 12 }, { repo: "yetone/magpie", n: 34 }]);
  // the same test, class, change or code is no report (0f81c0b35, 2f2a0afa5,
  // e2114780a, d052fec0e, 3b8bcc365, 398f8469b); nor is a number mid-sentence
  for (const t of [
    "it ends the turn. #6100 is the same on a Chat provider: a thread started in Plan keeps Plan in",
    "(TestPluginToldWhereTheAgentWorks red under load; #6423 is the same red)",
    "the gateway reads it now; #2949 and #4360 are the same class.",
    "the same rule. ggbdpq's port on #5542 (0d7e18d1e) is the same change.",
    "the hint is shown. #2973 is the same 401 on the request path.",
    "A pass-through option (#1523) wouldn't help: Codex compacts a custom",
    "which is the same report as #7078.",
  ]) assert.deepEqual(bodyRefs(t), [], t);
});

test("a platform after a \"by @\" handle is where, and none leaves it a GitHub login", () => {
  // 9661b8f30 (v0.1.272): the bracket is after " — ", where an older
  // subject's body went, and still says who reported it
  assert.deepEqual(via("gui(routing): on a wide window the request list and Accounts and keys sit side by side at the same width — they were 1.25fr to 1fr, the left wider than the right (reported by @duanckham on X)"), ["duanckham/X"]);
  // ebdf44821 (v0.1.187)
  const s = "sessions: Terminal is opened through proc.Command, as every command magpie runs is — os/exec there failed TestNoCommandBypassesProc and kept main's CI red since 78fe45d (spotted by @hezhizhen in #103)";
  assert.deepEqual(via(s), ["hezhizhen/GitHub"]);
  assert.deepEqual(parse(s).refs, [{ repo: "yetone/magpie", n: 103 }]);
  // a bracket of this shape with no platform keeps its GitHub login
  assert.deepEqual(via("gui: a thing (by @someone)"), ["someone/GitHub"]);
  assert.deepEqual(via("gui: a thing (reported by @duanckham on X)"), ["duanckham/X"]);
  // 0887a9d7e, its head's own credit left out: "served by" after " — "
  // says what serves it, not who reported it
  assert.deepEqual(via("cursor: a model Cursor serves only in Max Mode is asked for again in Max Mode — the built-in Cursor (deprecated, served by @magpie-community/opencode-cursor-auth once moved; that plugin's 0.1.7, magpie-community/plugins 3ae3e43, carries the same two fixes) asked every model with no max_mode in the Run's ModelDetails (7) or RequestedModel (2)"), []);
  // 044e9bd2d, de487aec5, d20f306fc (v0.1.4834): a name, its platform, an issue
  assert.deepEqual(parse("provider: a key's own model list never bars the vendor's decision model (bunnybit0121 on X, #7788)"), { names: [{ name: "bunnybit0121", via: "X", sure: true }], refs: [{ repo: "yetone/magpie", n: 7788 }] });
});

test("a bracket written in quotes is quoted text, not a credit", () => {
  // 9e9332164 (v0.1.5005) put the form it reads in its own subject
  assert.deepEqual(names('credits: a body paragraph that opens "NAME on X:" credits NAME, as does a bracket of handles "(@A, @B on X)" (ZhouYimingsjtu on X)'), ["ZhouYimingsjtu"]);
  assert.deepEqual(names("credits: “(lc on Discord)” is a form, and 「(lc on Discord)」 too"), []);
  assert.deepEqual(parseBody('the form "(@A, @B on X)" is read'), []);
  // a quote on one side only is no quoting
  assert.deepEqual(names('gui: the title says "Done" (lc on Discord)'), ["lc"]);
  assert.deepEqual(names("gui: the list keeps the order (lc on Discord)'s report asked for"), ["lc"]);
  assert.deepEqual(names("gui: a thing (by @someone)"), ["someone"]);
  // and the row's text keeps it
  assert.equal(what('credits: "(reported by @duanckham on X)" credits an X account, and is read after a subject\'s " — " too'), 'credits: "(reported by @duanckham on X)" credits an X account, and is read after a subject\'s "');
  assert.equal(what('credits: a bracket of handles "(@A, @B on X)" (ZhouYimingsjtu on X)'), 'credits: a bracket of handles "(@A, @B on X)"');
});

test("a body paragraph that opens with who said it, or a bracket of their handles, credits them", () => {
  // be400389b (v0.1.4541)
  assert.deepEqual(body("provider: Antigravity counts Gemini 4 Carbon and Argon at their original price, $4 / $20 / $0.20",
    "ZhouYimingsjtu on X: with an Ultra 20x plan, ~$200 of real use gave\nCarbon:Neon:Hydrogen = 1.64:1:0.39. magpie priced them 2:3:1.5 by input\n(0.67:1:0.5), so Carbon read cheaper than Neon while Antigravity counts it\nabove."), ["ZhouYimingsjtu/X"]);
  // e6e0585bd (v0.1.4177)
  assert.deepEqual(body("antigravity: reword Hermes', OpenCode's, Codex CLI's and pi's identity lines, which Google refuses since 11-14 evening",
    "Since about 18:43 on 11-14 Antigravity answers 429 \"Resource has been\nexhausted\" to a system instruction holding \"You are Hermes Agent\"\n(Hermes' current persona), \"You are OpenCode\", Codex CLI's \"You are a\ncoding agent running in the Codex CLI\" or pi's \"a coding assistant\nrunning inside pi\", whatever quota is left (@ZhouYimingsjtu,\n@Lmohn39 on X). Hermes' earlier persona is still refused as \"You're …\ncreated by\", so it keeps its \"built by\"."), ["ZhouYimingsjtu/X", "Lmohn39/X"]);
  // e1c186cfe, d620ff6b5, a16da55d3, 81a24cf8f (two people; a verb before or after)
  assert.deepEqual(parseBody("zzstar101 and m0eaki on X: after a refresh the GPT-6.2 models never appeared").map((n) => `${n.name}/${n.via}`), ["zzstar101/X", "m0eaki/X"]);
  assert.deepEqual(parseBody("Parry_Moody and Cyrus on Discord: Codex on OpenAI through an API key before magpie").map((n) => n.name), ["Parry_Moody", "Cyrus"]);
  assert.deepEqual(parseBody("Ported for nylesssssssss on X: #5584 (Suge8's interactive effort patch, ae3ba37a9)").map((n) => n.name), ["nylesssssssss"]);
  assert.deepEqual(parseBody("ZeroClover asked on X: Auto Group ids group/auto-<slug> can't be looked up on models.dev.").map((n) => n.name), ["ZeroClover"]);
  // not a platform, not a person, or more in the bracket than handles
  for (const t of [
    "Run on mote: go test ./internal/gateway ok", // 3cee9d4ff
    "An R2 user on X: the sync bucket grew by 18 GB in under a month.", // 9dcec6751
    "A user on Discord: the panel stays.", // e4a90aa62
    "a hang (the same hang as f6c24c680's, @imty42 on X)", // bd60473c5
    "several (gengyubo, Codex; xiaozuoyou, Cindy; @zuoyou_dev on X)", // cb0403c89
    "the editor (the one on X) stays", // a bracket with no handle
    "Tiger and a Windows user on Discord: the panel stays.", // a list with one that isn't a name
  ]) assert.deepEqual(parseBody(t), [], t);
});

test("a body paragraph that names who said it with a bracket, a channel, a comma or a verb credits them", () => {
  const who = (t) => parseBody(t).map((n) => `${n.name}/${n.via}`);
  // a80a920f5 (v0.1.4264): a bracket before the colon
  assert.deepEqual(body("gateway: a turn on a Codex WebSocket says where its time went",
    "buhaodeshiyehao on X (Codex through Lody's ACP): the Routing page's\n\"Where the time went\" showed only the request's masking. Codex's turns\nto the ChatGPT backend, and to a Responses provider with Socket, go over\na WebSocket (codexSocket)."), ["buhaodeshiyehao/X"]);
  // 322ec8b7c: a channel
  assert.deepEqual(who("PaulT on Discord #feedback: an OpenAI API-key provider answering 402 out\nof credit showed \"Resting · 402 out of credit\"."), ["PaulT/Discord"]);
  // e63275fb3: a comma
  assert.deepEqual(who("@tourweint on X, with pi's tool search (Responses tool_search with\nexecution \"client\"): only a Codex account kept the prompt-cache prefix;"), ["tourweint/X"]);
  // 2d7e7bd14, 45de2ddb9: a verb
  assert.deepEqual(who("jinpwng on X (v0.1.4599) sets up three machines from the CLI. The GUI's\nLibrary can turn a plugin on or off for one project."), ["jinpwng/X"]);
  assert.deepEqual(who("jiabubu asked on Discord #help for a way to mark a provider, model or key\nas free, so that Free first routing spends it first."), ["jiabubu/Discord"]);
  // 97e6ac36c: a bracket after the name is an alias; c4d64a70b: an issue's author is on GitHub
  assert.deepEqual(who("elis_pina (LoveEcho1145) on X: some APIs list a model more than once in\ntheir /models, and each copy was a row of its own."), ["elis_pina/X"]);
  assert.deepEqual(who("hatanokokoroyo (#6828) and Nietzsche_Li on X: Codex 0.169 warns on\nevery launch that `disable_response_storage` is ignored."), ["hatanokokoroyo/GitHub", "Nietzsche_Li/X"]);
  // 82afc2e330, a7112d81fb: a slash parts two names, each where its own bracket
  // says; one Discord account's names join its GitHub login on the wall
  // (contributors-aliases.txt), so "cxzlw / cxzlw" is no third person
  assert.deepEqual(who("cxzlw (Discord) / cxzlw on GitHub: Alibaba Cloud Bailian's Token Plan\nshowed no usage unless the account's AccessKey ID and Secret were given."), ["cxzlw/Discord", "cxzlw/GitHub"]);
  assert.deepEqual(who("cxzlw (Discord) / cxzlw on GitHub asked to pin a protocol per routing\ngroup or provider."), ["cxzlw/Discord", "cxzlw/GitHub"]);
  assert.deepEqual(body("usage: Bailian's Beijing Token Plan read as Qwen's", "cxzlw (Discord) / cxzlw on GitHub: Alibaba Cloud Bailian's Token Plan\nshowed no usage."), ["cxzlw/Discord+GitHub"]);
  // 488e20ad9: who asked is in the bracket
  assert.deepEqual(who("Asked on X (@xuanbo1889245): subagents in Library -> Subagents run at\nthe agent's default effort."), ["xuanbo1889245/X"]);
  // 2c5e4e9ee, aa4973c78, 24d315fa8: the platform in a bracket after the name
  assert.deepEqual(who("BigFish (Discord #feedback, 11-27): under heavy use the gateway's CPU sat\nin withoutPassthroughIf."), ["BigFish/Discord"]);
  assert.deepEqual(who("Passings_z (X) reached the MCP router of a Docker magpie from its host\nwith a gateway key that has a model limit."), ["Passings_z/X"]);
  assert.deepEqual(who("acezan (#help on Discord) asked to see API use on the Routing page the way\nit shows each agent's."), ["acezan/Discord"]);
  // 52195b6b0, 9c58c87e8, b437e4adb: "Asked for by", "Thanks to", "Credit:"
  assert.deepEqual(who("They asked for backups made on a schedule.\n\nAsked for by jwaitq on Discord."), ["jwaitq/Discord"]);
  assert.deepEqual(who("Thanks to Milktea on Discord for the report."), ["Milktea/Discord"]);
  assert.deepEqual(who("Credit: 微雨南山 on Discord (#feedback), who asked for macOS-style\naddress / username / password fields."), ["微雨南山/Discord"]);
  // prose that only mentions a platform or a name
  for (const t of [
    "Reports on X under the masking demo (10-28): two people saw names kept.",
    "A user on Discord (#feedback) found the panel blank.",
    "Settings (X, Windows) opens blank.", // a word that is never a name
    "The editor (Discord, X and GitHub links) shows them.",
    "Thanks to the cache, the second read is free.",
    "Thanks to this, the list is shorter.",
    "the request (X) went out",
    "Seen on X (10-28): a blank page.",
  ]) assert.deepEqual(parseBody(t), [], t);
});

test("commit authors and co-authors are credited, agents and machines not, and no email is given", () => {
  const per = credit([
    { subject: "gui: a group's Save no longer leaves the Routing page blank (#884)", author: "wizzy-yang", email: "244719629+wizzy-yang@users.noreply.github.com", coauthors: [{ name: "magpie-fix", email: "fix@localhost" }] },
    { subject: "gateway: count usage from multiline and final SSE events (#94)", author: "Charan Rathore", email: "charan-rathore@users.noreply.github.com", coauthors: [{ name: "Instinct Agent", email: "agent@instinct.com" }, { name: "Claude Opus 5.5", email: "noreply@anthropic.com" }] },
    { subject: "docker: a server image and a multi-arch build workflow (#245)", author: "Shelken", email: "shelken@example.com", coauthors: [{ name: "glm-5.3-flash", email: "hakase@ooooo.space" }, { name: "yetone", email: "yetoneful@gmail.com" }] },
    { subject: "Merge pull request #1 from someone/branch", author: "ggbdpq", email: "x@y", parents: 2 },
  ]);
  assert.deepEqual(per.map((l) => l.map((p) => p.name)), [["wizzy-yang"], ["Charan Rathore"], ["Shelken"], []]);
  assert.equal(per[0][0].github, "wizzy-yang");
  assert.equal(per[2][0].github, "");
  assert.doesNotMatch(JSON.stringify(per), /@/);
});

test("the exclusion list leaves a person out everywhere", () => {
  const s = "library: an MCP router says which computer it is, so an agent can pick between two (packinggoodsllc_07668 on Discord)";
  assert.deepEqual(names(s, { exclude: ["PackingGoodsLLC_07668"] }), []);
  const commits = [{ subject: s, v: "0.1.2569" }];
  assert.deepEqual(wall(commits, { exclude: ["packinggoodsllc_07668"] }), []);
  // the checked-in list reads as names, one a line (not pinned: adding
  // one must not turn this red, #8535)
  for (const n of excluded()) assert.match(n, /^[^\s#]+$/);
  const dir = mkdtempSync(join(tmpdir(), "credits-"));
  try {
    writeFileSync(join(dir, "x.txt"), "# comment\nPackingGoodsLLC_07668  # asked on Discord\n\n");
    assert.deepEqual(names(s, { exclude: excluded(join(dir, "x.txt")) }), []);
  } finally { rmSync(dir, { recursive: true, force: true }); }
});

// One Discord account credited under its display name and its username
// (5666cb049, d29f02d65, 8921ef805, af1d9c456, word for word)
const tree = [
  { subject: "search MCP: web_search takes a count, 6 by default, 1 to 20 (treeman)", v: "0.1.3062" },
  { subject: "agent: omp's image role lists magpie's image models (treeman_26897)", body: "treeman_26897 on Discord: omp's ROLES -> IMAGE offered none of magpie's", v: "0.1.2734" },
  { subject: "provider: the Command Code plan prices DeepSeek V4.1 Flash, with its peak hours (treeman on Discord)", body: "treeman_26897 (#help): in the price editor the Command Code plan's\ndeepseek/deepseek-v4.1-flash showed empty boxes", v: "0.1.2228" },
  { subject: "web: a sign-in page the browser blocked says so, and Open again opens it (treeMan on Discord)", v: "0.1.2044" },
];

test("contributors-same.txt joins the names one Discord account is credited under", () => {
  // without it: two people
  assert.deepEqual(wall(tree).map((p) => p.name).sort(), ["treeman", "treeman_26897"]);
  const dir = mkdtempSync(join(tmpdir(), "credits-"));
  const err = process.stderr.write;
  let warned = "";
  process.stderr.write = (m) => { warned += m; return true; };
  try {
    writeFileSync(join(dir, "s.txt"), "# comment\ntreeMan treeman_26897  # checked\nlonely\nOther treeMan\n\n");
    const sm = same(join(dir, "s.txt"));
    assert.deepEqual(sm, { treeman: "treeMan", treeman_26897: "treeMan", other: "Other" });
    assert.match(warned, /"lonely" names one name/);
    assert.match(warned, /treeMan is on two lines/);
    assert.deepEqual(same(join(dir, "none.txt")), {});
    // one entry, under the first name as written, with every release
    const people = wall(tree, { same: sm });
    assert.deepEqual(people.map((p) => [p.name, p.via]), [["treeMan", ["Discord"]]]);
    assert.deepEqual(people[0].releases.map((r) => r.v), ["0.1.3062", "0.1.2734", "0.1.2228", "0.1.2044"]);
    assert.deepEqual(everyone(credit(tree, { same: sm })).map((p) => p.key), ["treeman"]);
    // a name asked to be left off stays off, either way round
    assert.deepEqual(wall(tree, { same: sm, exclude: ["treeman_26897"] }).map((p) => [p.name, p.releases.length]), [["treeMan", 3]]);
    assert.deepEqual(wall(tree, { same: sm, exclude: ["treeman"] }), []);
    // a GitHub login is never joined by it
    const gh = [{ subject: "x: y", author: "treeman-26897", email: "1+treeman-26897@users.noreply.github.com", v: "0.1.1" }];
    assert.deepEqual(wall(gh, { same: { "treeman-26897": "treeMan" } }).map((p) => p.name), ["treeman-26897"]);
  } finally {
    process.stderr.write = err;
    rmSync(dir, { recursive: true, force: true });
  }
  // the checked-in list joins them
  assert.deepEqual(wall(tree, { same: same() }).map((p) => p.name), ["treeMan"]);
});

test("the release notes' thanks line, in English and Chinese", () => {
  const people = everyone(credit([
    { subject: "library: an MCP router says which computer it is, so an agent can pick between two (packinggoodsllc_07668 on Discord)" },
    { subject: "gateway: a HEIC photo goes to the vendor as JPEG, or PNG with alpha (qikamatata on X)" },
    { subject: "guard: the local masking model reads text a third faster on amd64 (mrwl666)" },
    { subject: "gateway: a HEIC photo is sent once (qikamatata on X)" },
  ]));
  assert.equal(thanks(people, "en"), "Thanks to packinggoodsllc\\_07668, qikamatata and mrwl666, whose reports and code went into this release. Everyone who helped: [contributors](https://usemagpie.ai/docs/contributors).");
  assert.equal(thanks(people, "zh"), "感谢 packinggoodsllc\\_07668、qikamatata 和 mrwl666：这次更新里有你们的反馈与代码。所有贡献者见[贡献墙](https://usemagpie.ai/docs/zh/contributors)。");
  assert.equal(thanks(people.slice(0, 1), "en").startsWith("Thanks to packinggoodsllc\\_07668, whose"), true);
  assert.match(thanks(people.slice(0, 1), "zh"), /里有你的/);
  assert.equal(thanks([], "en"), "");
});

test("the page shows what each person's reports led to, newest first", () => {
  assert.equal(what("redact: a decimal's digits are not masked as a number of their own (willz, Discord)"), "redact: a decimal's digits are not masked as a number of their own");
  assert.equal(what("plugin: gateway key limits are the Key limits plugin on the gateway's budget point (P3)"), "plugin: gateway key limits are the Key limits plugin on the gateway's budget point (P3)");
  const people = wall([
    { subject: "search: searchers picked to follow the one named, tried in their order when it fails (axelburks on Discord)", v: "0.1.2561" },
    { subject: "gui: Busy models last takes a custom threshold, 1 to 9999 (axelburks)", v: "0.1.2564" },
    { subject: "redact: a decimal's digits are not masked as a number of their own (willz, Discord)", v: "0.1.2560" },
  ]);
  assert.deepEqual(people.map((p) => [p.name, p.releases.map((r) => r.v)]), [["axelburks", ["0.1.2564", "0.1.2561"]], ["willz", ["0.1.2560"]]]);
  const html = renderWall({ people: [{ name: "<b>x</b>", via: ["Discord"], github: "x", releases: [{ v: "0.1.1", what: ["a & b"] }] }] }, "zh");
  assert.match(html, /&lt;b&gt;x&lt;\/b&gt;/);
  assert.match(html, /a &amp; b/);
  assert.match(html, /releases\/tag\/v0\.1\.1/);
  assert.match(html, /新的在前/);
  // each row has its card's title under the name, in the page's language
  assert.match(html, /<b><a [^>]+>&lt;b&gt;x&lt;\/b&gt;<\/a><\/b> <span class="cw-count" title="1 项改动">1<\/span><br><span class="cw-t">[^<]+<\/span><br><span class="cw-via">/);
  const gw = { people: [{ name: "g", github: "g", releases: Array.from({ length: 12 }, (_, i) => ({ v: `0.1.${i}`, what: [`gateway: fix ${i}`] })) }] };
  const t = (lang) => renderWall(gw, lang).match(/<span class="cw-t">([^<]+)<\/span>/)[1];
  assert.match(t("en"), /^Chief Gateway /);
  assert.match(t("zh"), /^首席网关/);
  assert.match(t("ja"), /^首席ゲートウェイ/);
  assert.match(renderWall({}, "ja"), /一覧/);
  const many = renderWall({ people: [{ name: "n", releases: [1, 2, 3, 4, 5].map((i) => ({ v: `0.1.${i}`, what: ["w"] })) }] }, "en");
  assert.match(many, /<summary>2 more<\/summary>/);
});

test("a row shows how many changes it lists, and the rows go most first", () => {
  const rel = (n, v) => ({ v, what: Array.from({ length: n }, (_, i) => `w${i}`) });
  // contributors.json's order: the most recently credited first
  const people = [
    { name: "late", releases: [rel(1, "0.1.9")] },
    { name: "many", releases: [rel(2, "0.1.8"), rel(3, "0.1.2")] },
    { name: "tie", releases: [rel(1, "0.1.7")] },
    { name: "two", releases: [rel(2, "0.1.6")] },
  ];
  const ids = anchors(people);
  for (const [lang, one, five] of [["en", "1 change", "5 changes"], ["zh", "1 项改动", "5 项改动"], ["ja", "1 件の変更", "5 件の変更"]]) {
    const html = renderWall({ people }, lang);
    const rows = [...html.matchAll(/<tr id="([^"]+)"><td><div class="cw-who">.*?<b>([^<]+)<\/b> <span class="cw-count" title="([^"]+)">(\d+)<\/span>/g)].map((m) => [m[1], m[2], m[3], m[4]]);
    // most first; as many keep the given order; a row keeps its id
    assert.deepEqual(rows.map((r) => r[1]), ["many", "two", "late", "tie"], lang);
    assert.deepEqual(rows.map((r) => r[3]), ["5", "2", "1", "1"], lang);
    for (const [id, name] of rows) assert.equal(id, ids[people.findIndex((p) => p.name === name)], lang);
    assert.equal(rows[0][2], five, lang);
    assert.equal(rows[2][2], one, lang);
  }
  // the number counts what the row lists: three shown and "2 more"
  assert.match(renderWall({ people }, "en"), /<summary>2 more<\/summary>/);
  // a person with no line has no number
  assert.doesNotMatch(renderWall({ people: [{ name: "none", releases: [{ v: "0.1.1", what: [] }] }] }, "en"), /cw-count/);
});

test("an X name links to its account only when contributors-x.txt has it", () => {
  const checked = checkedX("# a comment\nqikamatata 2048404033933905920/AmUEXX_C_normal.jpg\nJohnRee97129809\nnot-a-handle x/y.jpg\nWing8Aqua ../../evil\n");
  assert.deepEqual([...checked.keys()], ["qikamatata", "johnree97129809", "wing8aqua"]);
  assert.equal(checked.get("wing8aqua").pic, "");
  const commits = [
    // 9b1a3c4d0 (v0.1.2131), a name written as the X handle
    { subject: "gateway: a HEIC photo goes to the vendor as JPEG, or PNG with alpha (qikamatata on X)", v: "0.1.2131" },
    // 6f64956f2: "Chen" is a display name; x.com/Chen is a stranger
    { subject: "sessions: a long title wraps instead of widening the page (Chen on X)", v: "0.1.2200" },
    { subject: "gui: the Add sheet keeps its place (JohnRee97129809 on X)", v: "0.1.2201" },
    { subject: "redact: a decimal's digits are not masked as a number of their own (qikamatata on Discord)", v: "0.1.2202" },
  ];
  const people = wall(commits.slice(0, 3), { checkedX: checked });
  const by = Object.fromEntries(people.map((p) => [p.name, p]));
  assert.equal(by.qikamatata.x, "qikamatata");
  assert.equal(by.qikamatata.xpic, "2048404033933905920/AmUEXX_C_normal.jpg");
  assert.equal(by.Chen.x, undefined);
  assert.equal(by.JohnRee97129809.x, "JohnRee97129809");
  assert.equal(by.JohnRee97129809.xpic, undefined);
  // the same name credited only on Discord is not that X account
  assert.equal(wall(commits.slice(3), { checkedX: checked })[0].x, undefined);
  // without the list, no X name links
  assert.equal(wall(commits.slice(0, 1))[0].x, undefined);

  const html = renderWall({ people }, "en");
  assert.match(html, /<a href="https:\/\/x\.com\/qikamatata">qikamatata<\/a>/);
  assert.match(html, /src="https:\/\/pbs\.twimg\.com\/profile_images\/2048404033933905920\/AmUEXX_C_normal\.jpg"[^>]*referrerpolicy="no-referrer"/);
  // never the replay's picture: each the replay fetched would lay the table out again
  const rp = replay(people, []);
  assert.ok(rp.p.some(([, url]) => url));
  for (const [, url] of rp.p) if (url) assert.ok(!html.includes(`src="${url}"`), url);
  assert.doesNotMatch(html, /x\.com\/Chen/);
  // no picture: the name's first letter
  assert.match(html, /<span class="cw-av" aria-hidden="true">C<\/span><div><b>Chen<\/b>/);
});

test("a picture is the GitHub account's, else the checked X account's", () => {
  assert.equal(avatar({ github: "yetone", xpic: "1/a_normal.jpg" }), "https://avatars.githubusercontent.com/yetone?s=64");
  assert.equal(avatar({ xpic: "1/a_normal.jpg" }, 48), "https://pbs.twimg.com/profile_images/1/a_normal.jpg");
  assert.equal(avatar({ xpic: "1/a_normal.jpg" }, 96), "https://pbs.twimg.com/profile_images/1/a_bigger.jpg");
  // 629409ddd's picture has no extension
  assert.equal(avatar({ xpic: "1725706586/Chi8v4Cc_normal" }, 96), "https://pbs.twimg.com/profile_images/1725706586/Chi8v4Cc_bigger");
  assert.equal(avatar({ name: "Chen" }), "");
});

test("the replay gives each release's time and who it credited", () => {
  const people = [
    { name: "b", releases: [{ v: "0.1.3" }, { v: "0.1.1" }], github: "b" },
    { name: "a", releases: [{ v: "0.1.3" }, { v: "9.9.9" }] },
  ];
  // out of order, a tag twice, one release never tagged
  const r = replay(people, [{ v: "0.1.3", t: 1000 + 7200 }, { v: "0.1.1", t: 1000 }, { v: "0.1.2", t: 1000 + 60 }, { v: "0.1.1", t: 5 }]);
  assert.deepEqual(r.v, ["0.1.1", "0.1.2", "0.1.3"]);
  assert.equal(r.t0, 1000);
  assert.deepEqual(r.t, [0, 1, 120]);
  // each with the id of their row in the table, which a click on them goes to
  assert.deepEqual(r.p, [["b", "https://avatars.githubusercontent.com/b?s=96", "b"], ["a", "", "a"]]);
  assert.deepEqual(r.e, [[0, 0], [2, 0, 1]]);
  assert.deepEqual(replay([], []), { t0: 0, v: [], t: [], p: [], e: [] });
});

test("issue authors GitHub can't give are left out, not guessed", async () => {
  const refs = [{ repo: "yetone/magpie", n: 1 }, { repo: "yetone/magpie", n: 2 }];
  const ok = async () => ({ ok: true, json: async () => ({ data: { repository: { i1: { author: { login: "alice", __typename: "User" } }, i2: { author: { login: "dependabot", __typename: "Bot" } } } } }) });
  assert.deepEqual(await authors(refs, { fetchImpl: ok, tok: "t" }), { "yetone/magpie#1": "alice", "yetone/magpie#2": "dependabot[bot]" });
  const down = async () => ({ ok: false, status: 502 });
  const err = process.stderr.write;
  process.stderr.write = () => true;
  try {
    assert.deepEqual(await authors(refs, { fetchImpl: down, tok: "t" }), {});
    assert.deepEqual(await authors(refs, { fetchImpl: down, tok: "t", known: { "yetone/magpie#1": "alice" } }), { "yetone/magpie#1": "alice" });
    assert.deepEqual(await authors(refs, { fetchImpl: ok, tok: "" }), {});
  } finally { process.stderr.write = err; }
});

// realLemonawa on X is GitHub's Lemonawa: Lemonawa's public profile names
// realLemonawa as its X account (twitter_username).
const lemon = [
  { subject: "gateway: a reported call keeps the model asked for and the one that answered (req, served) (#3534, realLemonawa on X)", v: "0.1.5000" },
  { subject: "gui: an auto restart brings a minimised main window back minimised on Windows (#3495, realLemonawa on X)", v: "0.1.5001" },
  { subject: "groups: a model one provider serves can be a found group too, under Advanced (realLemonawa on X)", v: "0.1.5002" },
];
const lemonAuthors = { "yetone/magpie#3534": "Lemonawa", "yetone/magpie#3495": "Lemonawa" };

test("an X credit is the GitHub person whose public profile names that X account", () => {
  const x = { Lemonawa: "realLemonawa" };
  const people = wall(lemon, { issueAuthors: lemonAuthors, xAccounts: x });
  assert.deepEqual(people.map((p) => [p.name, p.github, p.via]), [["Lemonawa", "Lemonawa", ["X", "GitHub"]]]);
  assert.deepEqual(people[0].releases.map((r) => r.v), ["0.1.5002", "0.1.5001", "0.1.5000"]);
  // the release notes thank them once, by the GitHub name
  const once = everyone(credit(lemon, { issueAuthors: lemonAuthors, xAccounts: x }));
  assert.deepEqual(once.map((p) => p.name), ["Lemonawa"]);
  assert.equal(thanks(once, "en").startsWith("Thanks to Lemonawa, whose"), true);
  // as a Map, and with the handle written "@reallemonawa"
  assert.equal(wall(lemon, { issueAuthors: lemonAuthors, xAccounts: new Map([["Lemonawa", "@reallemonawa"]]) }).length, 1);
  // the logins to look up are the GitHub people credit() found
  assert.deepEqual(logins(credit(lemon, { issueAuthors: lemonAuthors })), ["Lemonawa"]);
});

test("names are never joined by a similar spelling, another platform or a shared claim", () => {
  // nothing names the X account: two people, as credited
  assert.deepEqual(wall(lemon, { issueAuthors: lemonAuthors }).map((p) => p.name).sort(), ["Lemonawa", "realLemonawa"]);
  // a profile naming another X account joins nobody
  assert.equal(wall(lemon, { issueAuthors: lemonAuthors, xAccounts: { Lemonawa: "lemonawa" } }).length, 2);
  // a Discord name isn't an X account
  const discord = [{ subject: "redact: a decimal's digits are not masked as a number of their own (willz, Discord)", v: "0.1.2560" }];
  assert.deepEqual(wall(discord, { xAccounts: { someone: "willz" } }).map((p) => [p.name, p.github]), [["willz", undefined]]);
  // two logins naming one X account: either could have typed it, so neither
  const two = wall(lemon, { issueAuthors: { ...lemonAuthors, "yetone/magpie#3495": "someoneElse" }, xAccounts: { Lemonawa: "realLemonawa", someoneElse: "realLemonawa" } });
  assert.deepEqual(two.map((p) => p.name).sort(), ["Lemonawa", "realLemonawa", "someoneElse"]);
  // an X handle on the exclusion list stays left out
  assert.deepEqual(wall(lemon.slice(2), { xAccounts: { Lemonawa: "realLemonawa" }, exclude: ["realLemonawa"] }), []);
});

test("X accounts GitHub can't give join nobody", async () => {
  const ok = async (_, req) => {
    assert.match(JSON.parse(req.body).query, /u0: user\(login: "Lemonawa"\) \{ login twitterUsername socialAccounts\(first: 20\) \{ nodes \{ url \} \} \}/);
    return { ok: true, json: async () => ({ data: { u0: { login: "Lemonawa", twitterUsername: "realLemonawa" }, u1: { login: "alice", twitterUsername: null }, u2: null } }) };
  };
  assert.deepEqual(await xAccounts(["Lemonawa", "alice", "gone"], { fetchImpl: ok, tok: "t" }), { Lemonawa: "realLemonawa" });
  const down = async () => ({ ok: false, status: 502 });
  const err = process.stderr.write;
  process.stderr.write = () => true;
  try {
    assert.deepEqual(await xAccounts(["Lemonawa"], { fetchImpl: down, tok: "t" }), {});
    // a failed read keeps what the last list knew
    assert.deepEqual(await xAccounts(["Lemonawa", "alice"], { fetchImpl: down, tok: "t", known: { Lemonawa: "realLemonawa" } }), { Lemonawa: "realLemonawa" });
    assert.deepEqual(await xAccounts(["Lemonawa"], { fetchImpl: ok, tok: "" }), {});
    // asked fresh: a profile that dropped its X account no longer joins
    const dropped = async () => ({ ok: true, json: async () => ({ data: { u0: { login: "Lemonawa", twitterUsername: null } } }) });
    assert.deepEqual(await xAccounts(["Lemonawa"], { fetchImpl: dropped, tok: "t", known: { Lemonawa: "realLemonawa" } }), {});
  } finally { process.stderr.write = err; }
});

test("a profile's X link among its social accounts names its X account too", async () => {
  // dou_dev's link as GitHub gives it: https://x.com/dou_dev
  assert.equal(xOfLink("https://x.com/dou_dev"), "dou_dev");
  assert.equal(xOfLink("https://twitter.com/yukaii_h"), "yukaii_h");
  assert.equal(xOfLink("https://www.x.com/@ZhouYimingsjtu/"), "ZhouYimingsjtu");
  for (const u of ["https://x.com/intent", "https://twitter.com/home/", "https://x.com/intent/follow?screen_name=a", "https://x.com/i/status/1", "https://x.com/a/status/1", "https://bsky.app/profile/a", "https://notx.com/a", "https://x.com/"]) assert.equal(xOfLink(u), "", u);
  let asked = "";
  const gh = async (_, req) => {
    asked = JSON.parse(req.body).query;
    return { ok: true, json: async () => ({ data: {
      u0: { login: "isdou", twitterUsername: "dou_dev", socialAccounts: { nodes: [{ url: "https://x.com/dou_dev" }] } },
      u1: { login: "dreamfarer-space", twitterUsername: null, socialAccounts: { nodes: [{ url: "https://x.com/ZhouYimingsjtu" }, { url: "https://github.blog" }] } },
      u2: { login: "two", twitterUsername: "first", socialAccounts: { nodes: [{ url: "https://twitter.com/second" }] } },
      u3: { login: "LoveEcho1145", twitterUsername: null, socialAccounts: { nodes: [] } },
    } }) };
  };
  const x = await xAccounts(["isdou", "dreamfarer-space", "two", "LoveEcho1145"], { fetchImpl: gh, tok: "t" });
  assert.match(asked, /u1: user\(login: "dreamfarer-space"\) \{ login twitterUsername socialAccounts\(first: 20\) \{ nodes \{ url \} \} \}/);
  assert.deepEqual(x, { isdou: "dou_dev", "dreamfarer-space": "ZhouYimingsjtu", two: ["first", "second"] });
  // either of two X accounts joins, and both find the row
  const both = [{ subject: "gui: a thing (second on X)", v: "0.1.2" }, { subject: "gui: another (first on X)", v: "0.1.1" }];
  const people = wall(both, { xAccounts: { two: ["first", "second"] } });
  assert.deepEqual(people.map((p) => [p.name, p.github, p.via]), [["two", "two", ["X", "GitHub"]]]);
  assert.match(renderWall({ people, xAccounts: { two: ["first", "second"] } }, "en"), /<tr id="two" data-k="first second">/);
});

// ZhouYimingsjtu on X says GitHub's dreamfarer-space is theirs; no commit
// credits that login, so only contributors-aliases.txt has its profile read
const zhou = [{
  subject: "provider: Antigravity counts Gemini 4 Carbon and Argon at their original price, $4 / $20 / $0.20",
  body: "ZhouYimingsjtu on X: with an Ultra 20x plan, ~$200 of real use gave\nCarbon:Neon:Hydrogen = 1.64:1:0.39. magpie priced them 2:3:1.5 by input",
  v: "0.1.4541",
}];

test("an alias line joins an X account to a login only while that login's profile names it", () => {
  const dir = mkdtempSync(join(tmpdir(), "credits-"));
  const err = process.stderr.write;
  let warned = "";
  process.stderr.write = (m) => { warned += m; return true; };
  try {
    writeFileSync(join(dir, "a.txt"), "# comment\nZhouYimingsjtu dreamfarer-space  # said on X\n@elis_pina LoveEcho1145\nnot an alias line\ndreamfarer_space x_y\n\n");
    const al = aliases(join(dir, "a.txt"));
    assert.deepEqual(al, [{ x: "ZhouYimingsjtu", login: "dreamfarer-space" }, { x: "elis_pina", login: "LoveEcho1145" }]);
    assert.match(warned, /"not an alias line" is not "x-handle github-login"/);
    assert.match(warned, /"dreamfarer_space x_y"/); // an underscore is no GitHub login
    assert.deepEqual(aliases(join(dir, "none.txt")), []);
    // the alias's login is looked up beside the credited ones, once
    assert.deepEqual(toLookUp(["LoveEcho1145", "isdou"], al), ["LoveEcho1145", "isdou", "dreamfarer-space"]);
    assert.deepEqual(toLookUp(["loveecho1145"], al), ["loveecho1145", "dreamfarer-space"]);

    // the profile names nothing yet: nothing changes
    let x = honoured({}, [], al);
    assert.deepEqual(x, {});
    assert.deepEqual(wall(zhou, { xAccounts: x }).map((p) => [p.name, p.github, p.via]), [["ZhouYimingsjtu", undefined, ["X"]]]);
    // it names that X account: the credit goes under the login
    x = honoured({ "dreamfarer-space": "ZhouYimingsjtu" }, [], al);
    assert.deepEqual(x, { "dreamfarer-space": "ZhouYimingsjtu" });
    const joined = wall(zhou, { xAccounts: x });
    assert.deepEqual(joined.map((p) => [p.name, p.github, p.via]), [["dreamfarer-space", "dreamfarer-space", ["X", "GitHub"]]]);
    assert.match(renderWall({ people: joined, xAccounts: x }, "zh"), /<tr id="dreamfarer-space" data-k="zhouyimingsjtu">/);
    // it names another X account: an uncredited login takes only the line's
    assert.deepEqual(honoured({ "dreamfarer-space": "someone_else" }, [], al), {});
    assert.deepEqual(honoured({ "dreamfarer-space": ["someone_else", "zhouyimingsjtu"] }, [], al), { "dreamfarer-space": "zhouyimingsjtu" });
    // a login with no line and no credit takes nothing
    assert.deepEqual(honoured({ stranger: "ZhouYimingsjtu" }, [], al), {});
    // a credited login keeps every X account its profile names, line or not
    assert.deepEqual(honoured({ LoveEcho1145: ["elis_pina", "other"], isdou: "dou_dev" }, ["LoveEcho1145", "isdou"], al), { LoveEcho1145: ["elis_pina", "other"], isdou: "dou_dev" });
  } finally {
    process.stderr.write = err;
    rmSync(dir, { recursive: true, force: true });
  }
  // the checked-in list: every line reads as an alias, none warned about
  // or left out. Not a copy of the file: a line added there never turns
  // this red (85cdb3bb7, #8535)
  const file = join(dirname(fileURLToPath(import.meta.url)), "contributors-aliases.txt");
  const lines = readFileSync(file, "utf8").split("\n").map((l) => l.replace(/#.*/, "").trim()).filter(Boolean);
  let warnedReal = "";
  process.stderr.write = (m) => { warnedReal += m; return true; };
  let real;
  try { real = aliases(); } finally { process.stderr.write = err; }
  assert.equal(warnedReal, "");
  assert.equal(real.length, lines.length);
  assert(lines.length > 0);
  for (const a of real) assert(a.login && (a.x || (a.discord && a.names.length)), JSON.stringify(a));
});

// nb5p on Discord and nb5p_hQ on X asked to be one card (11-30): the first
// three subjects are 60561129f's, 4464a304f's and 46aa7e6b8's word for
// word; the last two, the GitHub login and the Discord id are made up
const nb5p = [
  { subject: "codexcat: two entries Codex's picker would name the same are told apart by their provider's id (nb5p on Discord)", v: "0.1.1899" },
  { subject: "gui: a model row's image chip is as tall as its other chips (nb5p)", v: "0.1.2515" },
  { subject: "providers: the Codex app's switch notice has a Restart (nb5p_hQ on X)", v: "0.1.2142" },
  { subject: "gui: a thing (nb5p on X)", v: "0.1.2000" },
  { subject: "gui: another (nb5p on V2EX)", v: "0.1.2001" },
];
const NB5P_ID = "712345678901234567";

test("a discord: alias line joins a Discord account's names to a login only while that login's profile lists the account", async () => {
  assert.equal(discordOfLink(`https://discord.com/users/${NB5P_ID}`), NB5P_ID);
  assert.equal(discordOfLink(`https://discordapp.com/users/${NB5P_ID}/`), NB5P_ID);
  for (const u of ["https://discord.gg/vGSnD3ZKQF", "https://discord.com/users/nb5p", "https://discord.com/users/123", `https://notdiscord.com/users/${NB5P_ID}`, `https://discord.com/channels/${NB5P_ID}`, `https://x.com/users/${NB5P_ID}`]) assert.equal(discordOfLink(u), "", u);

  const dir = mkdtempSync(join(tmpdir(), "credits-"));
  const err = process.stderr.write;
  let warned = "";
  process.stderr.write = (m) => { warned += m; return true; };
  try {
    writeFileSync(join(dir, "a.txt"), `nb5p_hQ nb5p-dev  # said on X\ndiscord:${NB5P_ID} nb5p-dev nb5p  # said on Discord\ndiscord:123 nb5p-dev nb5p\ndiscord:${NB5P_ID} nb5p-dev\n`);
    const al = aliases(join(dir, "a.txt"));
    assert.deepEqual(al, [{ x: "nb5p_hQ", login: "nb5p-dev" }, { discord: NB5P_ID, login: "nb5p-dev", names: ["nb5p"] }]);
    assert.match(warned, /"discord:123 nb5p-dev nb5p" is not/); // no Discord id is that short
    assert.match(warned, new RegExp(`"discord:${NB5P_ID} nb5p-dev" is not`)); // no names
    assert.deepEqual(toLookUp([], al), ["nb5p-dev"]);
    // a discord: line is no X alias
    assert.deepEqual(honoured({ "nb5p-dev": ["nb5p_hQ", "nb5p"] }, [], al), { "nb5p-dev": "nb5p_hQ" });

    // without the joins: one name, and the X account apart
    assert.deepEqual(wall(nb5p).map((p) => [p.name, p.via]).sort(), [["nb5p", ["Discord", "X", "V2EX"]], ["nb5p_hQ", ["X"]]]);

    // the profile, as GitHub gives it, names both accounts
    const gh = async () => ({ ok: true, json: async () => ({ data: {
      u0: { login: "nb5p-dev", twitterUsername: null, socialAccounts: { nodes: [{ url: "https://x.com/nb5p_hQ" }, { url: `https://discord.com/users/${NB5P_ID}` }] } },
      u1: { login: "isdou", twitterUsername: "dou_dev", socialAccounts: { nodes: [] } },
    } }) });
    const prof = await profiles(["nb5p-dev", "isdou"], { fetchImpl: gh, tok: "t" });
    assert.deepEqual(prof, { x: { "nb5p-dev": "nb5p_hQ", isdou: "dou_dev" }, discord: { "nb5p-dev": [NB5P_ID] } });
    const dj = discordJoins(prof.discord, al);
    assert.deepEqual(dj, { accounts: { "nb5p-dev": [NB5P_ID] }, names: { "nb5p-dev": ["nb5p"] }, joins: { nb5p: "nb5p-dev" } });
    const x = honoured(prof.x, [], al);
    const people = wall(nb5p, { xAccounts: x, discord: dj.joins });
    // one card under the login: Discord, the bare bracket, and the X
    // account its profile names; an X or V2EX credit under the Discord
    // name may be someone else's, and stays under the name
    assert.deepEqual(people.map((p) => [p.name, p.github, p.via, p.releases.length]).sort(), [["nb5p", undefined, ["X", "V2EX"], 2], ["nb5p-dev", "nb5p-dev", ["Discord", "X", "GitHub"], 3]]);
    assert.match(renderWall({ people, xAccounts: x, discordNames: dj.names }, "en"), /<tr id="nb5p-dev" data-k="nb5p_hq nb5p">/);
    assert.equal(everyone(credit(nb5p, { xAccounts: x, discord: dj.joins })).find((p) => p.github).key, "nb5p-dev");

    // the profile lists no Discord account, or another one: nothing joins
    assert.deepEqual(discordJoins({}, al).joins, {});
    assert.deepEqual(discordJoins({ "nb5p-dev": ["812345678901234567"] }, al).joins, {});
    // a login with no line takes nothing, whatever its profile lists
    assert.deepEqual(discordJoins({ stranger: [NB5P_ID] }, al).joins, {});
    // a name two logins' lines would take is nobody's
    const two = [...al, { discord: "812345678901234567", login: "other", names: ["nb5p"] }];
    assert.deepEqual(discordJoins({ "nb5p-dev": [NB5P_ID], other: ["812345678901234567"] }, two).joins, {});
    // the login's case is GitHub's
    assert.deepEqual(discordJoins({ "NB5P-Dev": [NB5P_ID] }, al).joins, { nb5p: "NB5P-Dev" });
    // a name asked to be left off stays off
    assert.deepEqual(wall(nb5p, { xAccounts: x, discord: dj.joins, exclude: ["nb5p"] }).map((p) => [p.name, p.via]), [["nb5p-dev", ["X", "GitHub"]]]);
    // the names contributors-same.txt puts together join under either
    const tj = discordJoins({ treeman: ["912345678901234567"] }, [{ discord: "912345678901234567", login: "treeman", names: ["treeMan"] }]).joins;
    assert.deepEqual(wall(tree, { same: { treeman: "treeMan", treeman_26897: "treeMan" }, discord: tj }).map((p) => [p.name, p.github, p.releases.length]), [["treeman", "treeman", 4]]);
    // a failed read keeps the last list's Discord accounts
    const down = async () => ({ ok: false, status: 502 });
    assert.deepEqual(await profiles(["nb5p-dev"], { fetchImpl: down, tok: "t", knownDiscord: { "nb5p-dev": [NB5P_ID] } }), { x: {}, discord: { "nb5p-dev": [NB5P_ID] } });
  } finally {
    process.stderr.write = err;
    rmSync(dir, { recursive: true, force: true });
  }
});

// public/wall.js, the page's finder: a classic script that also exports
// its matcher here
const finder = createRequire(import.meta.url)("./public/wall.js");

test("each row has an id a link can land on, kept while the list reorders", () => {
  // lijiho96940561 on X (latest v0.1.3138) couldn't find their row
  assert.equal(slug("lijiho96940561"), "lijiho96940561");
  assert.equal(slug("Benjie Zhou"), "benjie-zhou");
  assert.equal(slug("ylorn."), "ylorn.");
  assert.equal(slug("tjhhhh_84378"), "tjhhhh_84378");
  assert.equal(slug("教父"), "教父");
  assert.equal(slug("辰林鸭~"), "辰林鸭");
  assert.equal(slug("4 v5"), "4-v5");
  assert.equal(slug("ＡＢＣ"), "abc");
  assert.match(slug("~~~"), /^p-[0-9a-z]+$/);
  assert.notEqual(slug("~~~"), slug("!!!"));
  // a GitHub person's id is their login, whatever name the commit gave
  assert.deepEqual(anchors([{ name: "Benjie Zhou", github: "bjz" }, { name: "lijiho96940561" }]), ["bjz", "lijiho96940561"]);
  // the same slug twice, or the page's own id, is told apart in key order,
  // so it doesn't move when the list's order does
  const a = anchors([{ name: "a b" }, { name: "a-b" }, { name: "list" }]);
  const b = anchors([{ name: "list" }, { name: "a-b" }, { name: "a b" }]);
  assert.deepEqual(a, ["a-b-2", "a-b", "list-2"]);
  assert.deepEqual(b, ["list-2", "a-b", "a-b-2"]);
  // charan-rathore (a GitHub login) keeps its own id beside "Charan Rathore"
  assert.deepEqual(anchors([{ name: "charan-rathore", github: "charan-rathore" }, { name: "Charan Rathore" }]), ["charan-rathore", "charan-rathore-2"]);
  assert.deepEqual(anchors([{ name: "x y" }, { name: "x z" }, { name: "x-y" }]), ["x-y-2", "x-z", "x-y"]);
  for (const id of PAGE_IDS) assert.equal(anchors([{ name: id }])[0], `${id}-2`);
  // every id the pages and their scripts use is one rows keep out of
  const used = new Set();
  for (const f of ["docs/contributors.html", "docs/zh/contributors.html", "docs/ja/contributors.html", "docs.js", "docs-search.js"]) {
    const text = readFileSync(new URL(`./public/${f}`, import.meta.url), "utf8");
    for (const m of text.matchAll(/\bid="([^"]+)"|\.id = "([^"]+)"/g)) used.add(m[1] || m[2]);
  }
  used.delete("sx-"); // docs-search.js's results, sx-0, sx-1 …: no key is all that
  for (const id of used) assert.ok(PAGE_IDS.includes(id), `${id} is not in PAGE_IDS`);
});

test("the list carries its finder and each row's id, in each language", () => {
  const data = {
    xAccounts: { Lemonawa: "realLemonawa" },
    people: [
      { name: "lijiho96940561", via: ["X"], releases: [{ v: "0.1.3138", what: ["gateway: Ollama's options reach no Chat upstream"] }] },
      { name: "Lemonawa", via: ["GitHub", "X"], github: "Lemonawa", releases: [{ v: "0.1.5002", what: ["w"] }] },
      { name: "Benjie Zhou", via: ["GitHub"], github: "bjz", releases: [{ v: "0.1.5001", what: ["w"] }] },
    ],
  };
  for (const [lang, ph, many] of [["en", "Find a name", "{n} people"], ["zh", "查找名字", "{n} 人"], ["ja", "名前で探す", "{n} 人"]]) {
    const html = renderWall(data, lang);
    // hidden until the script shows it: with script off the list is whole
    assert.ok(html.startsWith(`<div class="cw-find" hidden data-one="`), lang);
    assert.ok(html.includes(`data-many="${many}"><input id="cw-q" type="search" placeholder="${ph}"`), lang);
    assert.match(html, /<tr id="lijiho96940561"><td><div class="cw-who"><span class="cw-av" aria-hidden="true">L<\/span><div><b>lijiho96940561<\/b>/);
    // what else finds a row: its login when that isn't its name, its X account
    assert.match(html, /<tr id="lemonawa" data-k="reallemonawa">/);
    assert.match(html, /<tr id="bjz" data-k="bjz">/);
  }
});

test("the finder matches a name, login or X account, any case, a leading @ left off", () => {
  const { matches, rowKeys, norm } = finder;
  const lijiho = rowKeys("lijiho96940561", "");
  for (const q of ["lijiho", "LIJIHO", "@lijiho96940561", " @Lijiho ", "96940561", "ｌｉｊｉｈｏ", "＠lijiho", ""]) assert.ok(matches(lijiho, q), q);
  for (const q of ["lijiho9694x", "x@lijiho", "lijiho 9"]) assert.equal(matches(lijiho, q), false, q);
  const lemon = rowKeys("Lemonawa", "reallemonawa");
  assert.ok(matches(lemon, "@realLemonawa"));
  assert.ok(matches(lemon, "lemon"));
  const bjz = rowKeys("Benjie Zhou", "bjz");
  assert.ok(matches(bjz, "benjie zh"));
  assert.ok(matches(bjz, "BJZ"));
  assert.ok(matches(rowKeys("教父", ""), "教"));
  assert.equal(norm("  @@Foo "), "foo");
});

test("renderWallHead caps initial rows and omits collapsed details bodies, while wallData carries every row compactly", () => {
  const people = Array.from({ length: 45 }, (_, i) => ({
    name: i === 0 ? "top-dev" : `dev-${i}`,
    via: i === 0 ? ["GitHub", "WeChat"] : ["Discord"],
    github: i === 0 ? "top-dev" : undefined,
    releases: Array.from({ length: i === 0 ? 6 : 1 }, (_, j) => ({ v: `0.1.${100 + j}`, what: [`gateway: change ${j}`] })),
  }));
  const data = { plugins: { zcode: "@magpie-community/opencode-zcode-auth" }, xAccounts: { "top-dev": "topdevx" }, people };
  for (const [lang, allRe] of [["en", /Show all 45 contributors/], ["zh", /查看全部 45 位贡献者/], ["ja", /全 45 人を表示/]]) {
    const head = renderWallHead(data, lang, 10);
    assert.equal((head.match(/<tr id="/g) || []).length, 10, `${lang} row cap`);
    assert.ok(head.includes('data-wall="/contributors/wall.json"'), lang);
    assert.ok(head.includes('data-total="45"'), lang);
    assert.match(head, /<details data-more="3"><summary>[^<]+<\/summary><noscript>/, `${lang} lazy details`);
    assert.doesNotMatch(head, /change 4/, `${lang} omits collapsed items from initial HTML`);
    assert.match(head, /href="\?all=1"/, `${lang} noscript full link`);
    assert.match(head, allRe, `${lang} noscript count`);
  }
  const wd = wallData(data);
  assert.equal(wd.r.length, 45);
  assert.deepEqual(wd.p, data.plugins);
  assert.ok(wd.v.includes("GitHub · WeChat"), "preserves all platform labels");
  assert.equal(wd.r[0][0], "top-dev");
  assert.equal(wd.r[0][6], 6, "total count kept");
  assert.equal(wd.r[0][8], "topdevx", "search keys preserved");
  assert.equal(wd.r[0][9].length, 3, "only top 3 visible items embedded");
  assert.ok(wd.t[0].length > 0 && wd.t[1].length === wd.t[0].length && wd.t[2].length === wd.t[0].length, "titles aligned across en/zh/ja");
});

// --- the community plugins (magpie-community/plugins) ---
// Subjects from magpie-community/plugins' history, word for word.

test("a plugin's bare #N is the plugins repository's, and yetone/magpie#N stays magpie's", () => {
  const P = "magpie-community/plugins";
  assert.deepEqual(parse("zcode 0.1.74: ask as the installed ZCode, 4.0.0 at the least; an empty 200 is the version refused (#1641)", P).refs, [{ repo: P, n: 1641 }]);
  assert.deepEqual(parse("cursor 0.1.10: far from Cursor a conversation's tool steps add up to what Cursor counted, cache included (yetone/magpie#1053, #33)", P).refs, [{ repo: "yetone/magpie", n: 1053 }, { repo: P, n: 33 }]);
  // magpie's own subjects are as before
  assert.deepEqual(parse("gateway: x (#3110)").refs, [{ repo: "yetone/magpie", n: 3110 }]);
  // credit() reads a commit's repo: the PR's author is the plugins repository's #1627's
  const per = credit([{ repo: P, subject: "qoder 0.2.77: Qoder CN Teams (qoder.com.cn) as a provider, named for its organization (#1627)", author: "yetone", email: "yetoneful@gmail.com" }],
    { issueAuthors: { [`${P}#1627`]: "handsomezhuzhu", "yetone/magpie#1627": "someone-else" } });
  assert.deepEqual(per[0].map((p) => p.github), ["handsomezhuzhu"]);
});

test("a plugin's release shows as its folder and version, linked to npm, and sorts by time beside magpie's", () => {
  const P = "magpie-community/plugins";
  const people = wall([
    { subject: "gateway: a HEIC photo goes to the vendor as JPEG, or PNG with alpha (Linmord on GitHub)", v: "0.1.5000" },
    { repo: P, subject: "zcode 0.1.74: ask as the installed ZCode, 4.0.0 at the least; an empty 200 is the version refused (#1641)", author: "not2bad", email: "160416397+Linmord@users.noreply.github.com", v: "zcode@0.1.74" },
    { repo: P, subject: "agents: add the Eta agent plugin (#845)", author: "ling", email: "1444707851@qq.com", v: "eta@0.1.0" },
  ], { times: { "0.1.5000": 2000, "zcode@0.1.74": 3000, "eta@0.1.0": 1000 } });
  // one card for the GitHub login, newest first by time, not by version
  assert.deepEqual(people.map((p) => [p.name, p.releases.map((r) => r.v)]), [["Linmord", ["zcode@0.1.74", "0.1.5000"]], ["ling", ["eta@0.1.0"]]]);
  // the subject's "zcode 0.1.74: " is what the mark already says; another prefix stays
  assert.deepEqual(people[0].releases[0].what, ["ask as the installed ZCode, 4.0.0 at the least; an empty 200 is the version refused"]);
  assert.deepEqual(people[1].releases[0].what, ["agents: add the Eta agent plugin"]);
  const html = renderWall({ plugins: { zcode: "@magpie-community/opencode-zcode-auth" }, people }, "en");
  assert.match(html, /<a href="https:\/\/www\.npmjs\.com\/package\/@magpie-community\/opencode-zcode-auth\/v\/0\.1\.74"><code>zcode 0\.1\.74<\/code><\/a> ask as/);
  // a folder npm doesn't have links to the folder in the repository
  assert.match(html, /<a href="https:\/\/github\.com\/magpie-community\/plugins\/tree\/main\/packages\/eta"><code>eta 0\.1\.0<\/code><\/a>/);
  // magpie's releases look as before
  assert.match(html, /<a href="https:\/\/github\.com\/yetone\/magpie-releases\/releases\/tag\/v0\.1\.5000"><code>v0\.1\.5000<\/code><\/a>/);
  assert.doesNotMatch(html, /releases\/tag\/vzcode/);
});

test("the replay places a plugin's release at the first magpie release at or after it", () => {
  const people = [
    { name: "a", releases: [{ v: "zcode@0.1.74" }, { v: "zcode@0.1.73" }, { v: "0.1.1" }] },
    { name: "b", releases: [{ v: "eta@0.1.0" }, { v: "nowhen@1.0.0" }] },
  ];
  const tags = [{ v: "0.1.1", t: 1000 }, { v: "0.1.2", t: 2000 }];
  const r = replay(people, tags, { "zcode@0.1.74": 1500, "zcode@0.1.73": 1400, "eta@0.1.0": 9000 });
  // a: 0.1.1 itself, both zcode versions once at 0.1.2; b: after the last
  // release, at the last; a release with no time is left out
  assert.deepEqual(r.e, [[0, 0], [1, 0, 1]]);
  assert.deepEqual(r.v, ["0.1.1", "0.1.2"]);
});

test("each card is numbered by the person's first credited release, and lists every line credited", () => {
  const people = [
    { name: "Late", github: "Late", releases: [{ v: "0.1.3", what: ["c"] }] },
    { name: "never", releases: [{ v: "0.1.9", what: ["no time"] }] },
    { name: "early", x: "early_x", releases: [{ v: "0.1.2", what: ["b"] }, { v: "zcode@0.1.74", what: ["a", "a2"] }] },
    { name: "Bee", releases: [{ v: "0.1.3", what: ["d"] }] },
  ];
  const times = { "0.1.2": 2000, "0.1.3": 3000, "zcode@0.1.74": 1500 };
  const got = cards(people, times, {});
  const by = Object.fromEntries(got.map((c) => [c.name, c]));
  // early's first is the plugin release at 1500; Bee and Late tie on 0.1.3
  // and go by name, any case; a release with no time sorts last
  assert.deepEqual(got.map((c) => [c.name, c.no]), [["Late", 3], ["never", 4], ["early", 1], ["Bee", 2]]);
  assert.ok(got.every((c) => c.of === 4));
  assert.deepEqual(by.early.since, { v: "zcode 0.1.74", t: 1500 });
  assert.deepEqual(by.never.since, { v: "v0.1.9" });
  assert.equal(by.early.n, 2);
  assert.deepEqual(by.early.lines.map((l) => [l.v, l.t]), [["v0.1.2", "b"], ["zcode 0.1.74", "a"], ["zcode 0.1.74", "a2"]]);
  // the id is the row's id on the wall, so a card and its row match
  assert.deepEqual(got.map((c) => c.id), anchors(people));
  assert.equal(by.Late.github, "Late");
  assert.match(by.Late.pic, /^https:\/\/avatars\.githubusercontent\.com\//);
  assert.equal(by.early.x, "early_x");
  assert.equal(by.Bee.pic, undefined);
  // lines that name no part of magpie: a builder
  assert.equal(by.early.role, "builder");
});

test("the deck: every card in numbered order, with what its two sides draw and no more", () => {
  const people = [
    { name: "Late", github: "Late", releases: [{ v: "0.1.3", what: ["c1", "c2", "c3", "c4", "c5", "c6"] }] },
    { name: "early", x: "early_x", xpic: "1/a_normal.jpg", releases: [{ v: "0.1.2", what: ["codex: b"] }] },
    { name: "Bee", releases: [{ v: "0.1.3", what: ["d"] }] },
  ];
  const all = cards(people, { "0.1.2": 2000, "0.1.3": 3000 }, {});
  const got = deck(all);
  assert.deepEqual(got.map((c) => c.no), [1, 2, 3]);
  const by = Object.fromEntries(got.map((c) => [c.name, c]));
  // four lines are what a back shows; count says how many there are
  assert.equal(by.Late.lines.length, 4);
  assert.equal(by.Late.count, 6);
  assert.equal(by.Bee.count, undefined);
  assert.deepEqual(Object.keys(by.Late.lines[0]).sort(), ["t", "v"]);
  // a picture the size a card in the hand shows, from where the card has it
  assert.equal(by.Late.pic, "https://avatars.githubusercontent.com/Late?s=160");
  assert.match(by.early.pic, /^https:\/\/pbs\.twimg\.com\/profile_images\/1\/a_bigger\.jpg$/);
  assert.equal(by.Bee.pic, undefined);
  assert.equal(by.early.x, "early_x");
  assert.equal(by.Late.github, "Late");
  // the title in each language the site has, as the card page says it
  const card = all.find((c) => c.name === "early");
  assert.deepEqual(by.early.t, ["en", "zh", "ja"].map((l) => titleOf(card, l)));
  // nothing the deck doesn't draw: no role, focus, of or link fields
  for (const c of got) for (const k of Object.keys(c)) assert.ok(["id", "name", "no", "n", "github", "x", "pic", "since", "lines", "count", "t"].includes(k), k);
});

test("role: the part of magpie most of a person's lines are about", () => {
  const L = (...t) => t.map((t) => ({ t }));
  assert.deepEqual(role(L("gateway: a", "gateway: b", "gui: c")), { role: "gateway" });
  assert.deepEqual(role(L("GUI: a", "providers: b", "gui tests: c")), { role: "interface" });
  // for agents and providers, the product most of them were for
  assert.deepEqual(role(L("codex: a", "agent: b", "codex: c")), { role: "agents", focus: "Codex" });
  assert.deepEqual(role(L("codex: a", "agent: b", "claude: c")), { role: "agents" });
  assert.deepEqual(role(L("kimi: a", "provider: b")), { role: "providers", focus: "Kimi" });
  // a line with no prefix is read for its words
  assert.deepEqual(role(L("a streamed response keeps its headers")), { role: "gateway" });
  assert.deepEqual(role(L("fix: a masked phone number stays masked")), { role: "privacy" });
  assert.deepEqual(role(L("something else entirely"), []), { role: "builder" });
  assert.deepEqual(role([]), { role: "builder" });
  // spread over four parts or more, none near half: a polymath, at five lines or more
  assert.deepEqual(role(L("gateway: a", "gui: b", "usage: c", "routing: d", "library: e")), { role: "polymath" });
  assert.deepEqual(role(L("gateway: a", "gui: b", "usage: c", "routing: d")), { role: "routing" });
});

test("role: a part's lines about how its page is laid out are interface work (gandli on X)", () => {
  const L = (...t) => t.map((t) => ({ t }));
  // gandli's card, line for line: three "plugins:" lines about the Plugins
  // page's buttons, rows and phone layout made them a Plugin Tailor
  const gandli = L(
    "plugins: every drawn button on the page is the plugin pill",
    "plugins: a narrow row puts its buttons under its words, never a one-character column",
    "library: Magpie Settings, an MCP server that reads how magpie is set up and changes an agent's model or a model setting",
    "plugins: Install stays beside its field in Discover's install box on a phone",
    "gui: an alert's number field stands as tall as the Off/On beside it, in magpie web too",
    "alerts: Telegram and Discord beside Bark, each alert to every one set",
    "library: a skill change reads each agent's folder once, not once a skill",
    "gui: the Skills tab draws the rows about the view before its first frame",
    "gui: on a phone, the Library's and Settings' many tabs are one menu at the top, not a second bar",
  );
  assert.deepEqual(role(gandli), { role: "interface" });
  for (const l of [gandli[0], gandli[1], gandli[3]]) assert.deepEqual(role([l]), { role: "interface" }, l.t);
  // a part's own words, or words a request log, an image model or a quota
  // use too, keep the line its part's
  assert.deepEqual(role(L("plugins: a plugin's button opens its npm page")), { role: "plugins" });
  assert.deepEqual(role(L("usage: a request's row says what went up to the vendor")), { role: "usage" });
  assert.deepEqual(role(L("gateway: Z-Image draws on DashScope's native image API")), { role: "gateway" });
  assert.deepEqual(role(L("provider: levels kept of a model's own narrow only what is offered again")), { role: "providers" });
  assert.deepEqual(role(L("provider: Qoder's mover min is 0.2.50, which names a phone account by its phone")), { role: "providers" });
  // for agents and providers, the product comes from the lines that stay
  assert.deepEqual(role(L("codex: a", "codex: b", "codex: a narrow window keeps its buttons in sight")), { role: "agents", focus: "Codex" });
});

// a git repository shaped like magpie-community/plugins, each commit at a
// time of its own
function pluginsRepo() {
  const dir = mkdtempSync(join(tmpdir(), "credits-plugins-"));
  const run = (args, env = {}) => execFileSync("git", args, { cwd: dir, encoding: "utf8", env: { ...process.env, GIT_CONFIG_GLOBAL: "/dev/null", GIT_CONFIG_NOSYSTEM: "1", ...env } }).trim();
  run(["init", "-q", "-b", "main"]);
  const commit = (t, who, subject, files) => {
    for (const [f, text] of Object.entries(files)) { mkdirSync(join(dir, dirname(f)), { recursive: true }); writeFileSync(join(dir, f), text); }
    run(["add", "-A"]);
    const [name, email] = who.split("|");
    const date = `@${t} +0000`;
    run(["commit", "-q", "-m", subject], { GIT_AUTHOR_NAME: name, GIT_AUTHOR_EMAIL: email, GIT_COMMITTER_NAME: name, GIT_COMMITTER_EMAIL: email, GIT_AUTHOR_DATE: date, GIT_COMMITTER_DATE: date });
    return run(["rev-parse", "HEAD"]);
  };
  const pj = (name, version) => JSON.stringify({ name, version });
  const sha = {};
  sha.c1 = commit(1000, "Ann|123+ann@users.noreply.github.com", "zcode 0.1.1: reads the sign-in (#5)", { "packages/zcode/package.json": pj("@magpie-community/opencode-zcode-auth", "0.1.1"), "packages/zcode/index.js": "1" });
  sha.c2 = commit(2000, "yetone|yetoneful@gmail.com", "catpaw 0.2.1: each pasted token gets its own identity (#7, bob on Discord)", { "packages/catpaw/package.json": pj("@magpie-community/opencode-catpaw-auth", "0.2.1") });
  sha.c3 = commit(3000, "Carl|carl@example.com", "registry: add a listing", { "registry.json": "[]" });
  sha.c3b = commit(3500, "Fay|fay@example.com", "docs: both READMEs", { "packages/zcode/README.md": "z", "packages/catpaw/README.md": "c" });
  sha.c4 = commit(4000, "Dee|456+dee@users.noreply.github.com", "zcode 0.1.2: a shared fix", { "packages/zcode/index.js": "2", "packages/catpaw/index.js": "2", "packages/zcode/package.json": pj("@magpie-community/opencode-zcode-auth", "0.1.2"), "packages/catpaw/package.json": pj("@magpie-community/opencode-catpaw-auth", "0.2.2") });
  sha.c5 = commit(5000, "Eve|eve@example.com", "zcode 0.1.3: not published yet", { "packages/zcode/index.js": "3" });
  // the dist branch: a commit for each publish run, naming the main commit it packed
  run(["checkout", "-q", "--orphan", "dist"]);
  run(["rm", "-rq", "--cached", "."]);
  for (const [t, c] of [[2150, sha.c2], [4150, sha.c4]]) {
    const date = `@${t} +0000`;
    run(["commit", "-q", "--allow-empty", "-m", `dist: ${c.slice(0, 7)}`], { GIT_AUTHOR_NAME: "github-actions[bot]", GIT_AUTHOR_EMAIL: "41898282+github-actions[bot]@users.noreply.github.com", GIT_COMMITTER_NAME: "github-actions[bot]", GIT_COMMITTER_EMAIL: "41898282+github-actions[bot]@users.noreply.github.com", GIT_AUTHOR_DATE: date, GIT_COMMITTER_DATE: date });
  }
  run(["checkout", "-q", "-f", "main"]);
  return { dir, sha };
}

test("a plugin's commit is credited in the first published version made from it or after", async () => {
  const cli = await import("./credits-cli.mjs");
  const { dir, sha } = pluginsRepo();
  const clone = join(mkdtempSync(join(tmpdir(), "credits-clone-")), "plugins.git");
  try {
    // cloned the way the deploy does, from a path here instead of GitHub
    assert.equal(cli.pluginsClone(clone, dir), true);
    // zcode is on npm: 0.1.1 from c1 (gitHead), 0.1.2 with no gitHead, placed
    // by its time; catpaw never was, so its dist versions count
    const versions = async (name) => {
      if (name === "@magpie-community/opencode-zcode-auth") return [{ v: "0.1.1", t: 1100, head: sha.c1 }, { v: "0.1.2", t: 4500, head: "" }];
      return [];
    };
    const dist = async () => ({ packages: { "@magpie-community/opencode-catpaw-auth": { versions: { "0.2.1": { time: new Date(2100e3).toISOString() }, "0.2.2": { time: new Date(4100e3).toISOString() } } } } });
    const got = await cli.pluginCommits(clone, { versions, dist });
    assert.deepEqual(got.commits.map((c) => [c.subject.split(":")[0], c.v, c.repo]), [
      ["zcode 0.1.1", "zcode@0.1.1", "magpie-community/plugins"],
      ["catpaw 0.2.1", "catpaw@0.2.1", "magpie-community/plugins"],
      // two packages, neither named: the first published of them
      ["docs", "catpaw@0.2.2", "magpie-community/plugins"],
      // two packages, one named first: that one's, though catpaw's came out first
      ["zcode 0.1.2", "zcode@0.1.2", "magpie-community/plugins"],
    ]);
    // the registry's commit and the one after the last version are left out
    assert.deepEqual(got.plugins, { zcode: "@magpie-community/opencode-zcode-auth" });
    assert.deepEqual(got.times, { "zcode@0.1.1": 1100, "zcode@0.1.2": 4500, "catpaw@0.2.1": 2100, "catpaw@0.2.2": 4100 });
    const people = wall(got.commits, { issueAuthors: { "magpie-community/plugins#5": "ann", "magpie-community/plugins#7": "kim", "yetone/magpie#7": "nobody" }, times: got.times });
    assert.deepEqual(people.map((p) => p.github || p.name).sort(), ["Fay", "ann", "bob", "dee", "kim"]);
    // npm can't be read for zcode: catpaw is still read
    let asked = 0;
    const noZcode = async (name) => { if (name.includes("zcode")) { asked++; throw new Error("HTTP 503"); } return []; };
    const half = await cli.pluginCommits(clone, { versions: noZcode, dist, pause: 1 });
    assert.deepEqual(half.commits.map((c) => c.v), ["catpaw@0.2.1", "catpaw@0.2.2", "catpaw@0.2.2"]);
    // it was asked again before it was left out, and is named
    assert.equal(asked, 3);
    assert.deepEqual(half.missed, ["@magpie-community/opencode-zcode-auth"]);
    // a repository that can't be cloned is no clone
    assert.equal(cli.pluginsClone(join(clone, "..", "none.git"), join(dir, "missing")), false);
  } finally {
    rmSync(dir, { recursive: true, force: true });
    rmSync(dirname(clone), { recursive: true, force: true });
  }
});

// The wall of 12-26 00:51 went out with none of the plugins' commits: the
// clone it read had lost objects, and 466 people were gone from the page,
// a contributor's count down from over 150 to 130 (chen on Discord).
test("a plugins clone that lost objects is cloned again", async () => {
  const cli = await import("./credits-cli.mjs");
  const { dir, sha } = pluginsRepo();
  const tmp = mkdtempSync(join(tmpdir(), "credits-lost-"));
  const clone = join(tmp, "plugins.git");
  const git = (at, ...a) => execFileSync("git", ["--git-dir", at, ...a], { encoding: "utf8" }).trim();
  const versions = async (name) => (name.includes("zcode") ? [{ v: "0.1.1", t: 1100, head: sha.c1 }, { v: "0.1.2", t: 4500, head: "" }] : []);
  const dist = async () => ({ packages: { "@magpie-community/opencode-catpaw-auth": { versions: { "0.2.1": { time: new Date(2100e3).toISOString() }, "0.2.2": { time: new Date(4100e3).toISOString() } } } } });
  const opts = { src: dir, versions, dist, pause: 1 };
  try {
    const whole = await cli.readPlugins(clone, opts);
    assert.equal(whole.commits.length, 4);
    // main's clone is a whole one, before and after it is fetched again
    await cli.readPlugins(clone, opts);
    assert.doesNotMatch(readFileSync(join(clone, "config"), "utf8"), /promisor|partialclonefilter/i);
    // the objects go, the refs stay
    for (const at of [clone, join(tmp, "plugins-dist.git")]) {
      rmSync(join(at, "objects"), { recursive: true, force: true });
      mkdirSync(join(at, "objects"));
      assert.deepEqual((await cli.readPlugins(clone, opts)).commits, whole.commits);
    }
    // a clone from before, partial for dist's sake, is made whole
    git(clone, "config", "remote.x.partialclonefilter", "tree:0");
    await cli.readPlugins(clone, opts);
    assert.doesNotMatch(readFileSync(join(clone, "config"), "utf8"), /partialclonefilter/i);
    await assert.rejects(cli.readPlugins(clone, { ...opts, versions: async () => { throw new Error("HTTP 503"); } }), (e) => e.stop && /no versions of @magpie-community/.test(e.message));
  } finally {
    rmSync(dir, { recursive: true, force: true });
    rmSync(tmp, { recursive: true, force: true });
  }
});

test("a wall build that can't read the plugins' repository fails, which stops the deploy, and leaves the last list", async () => {
  const { PLUGINS_GIT } = await import("./credits-cli.mjs");
  const tmp = mkdtempSync(join(tmpdir(), "credits-stop-"));
  try {
    const site = join(tmp, "site");
    mkdirSync(site);
    for (const f of ["credits-cli.mjs", "credits.mjs", "entry.mjs", "cards.js", "groups.js", "package.json"]) writeFileSync(join(site, f), readFileSync(new URL(f, import.meta.url)));
    const env = { ...process.env, GH_TOKEN: "none", GITHUB_TOKEN: "none", HTTPS_PROXY: "http://127.0.0.1:9", GIT_AUTHOR_NAME: "a", GIT_AUTHOR_EMAIL: "a@example.com", GIT_COMMITTER_NAME: "a", GIT_COMMITTER_EMAIL: "a@example.com",
      GIT_CONFIG_COUNT: "1", GIT_CONFIG_KEY_0: `url.${join(tmp, "missing")}.insteadOf`, GIT_CONFIG_VALUE_0: PLUGINS_GIT };
    for (const a of [["init", "-q", "-b", "main"], ["add", "."], ["commit", "-q", "-m", "gateway: a fix"], ["tag", "v0.1.1"]]) execFileSync("git", a, { cwd: site, env });
    const out = join(tmp, "contributors.json");
    writeFileSync(out, "{}");
    const ran = spawnSync(process.execPath, [join(site, "credits-cli.mjs"), "wall", out], { cwd: site, env, encoding: "utf8" });
    assert.equal(ran.status, 1, ran.stderr);
    assert.equal(readFileSync(out, "utf8"), "{}");
    assert.match(ran.stderr, /magpie-community\/plugins not read \(no clone\); no list is written/);
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
});

// MiFaZhan on GitHub committed as "如是" with their own address, opened
// issues as MiFaZhan and reported on Discord as 歧路亡羊: three people on
// the wall until GitHub's account for the address and the profile's
// Discord link joined them (12-08).
const MIFA_ID = "1051074665000480848";
const ruShi = [
  { sha: "a1", subject: "provider: a routing group reasons when any member does (#950)", author: "如是", email: "rushi@example.com", v: "0.1.1112" },
  { sha: "a2", subject: "gui: a ZCode account with nothing left says so (#1245)", author: "如是", email: "rushi@example.com", v: "0.1.1113" },
  { sha: "a3", subject: "provider: Sign out… takes every account (歧路亡羊 on Discord)", author: "yetone", email: "yetoneful@gmail.com", v: "0.1.976" },
  { sha: "a4", subject: "gui: plugins narrow by installed", author: "yetone", email: "yetoneful@gmail.com", coauthors: [{ name: "如是", email: "RuShi@Example.com" }, { name: "Claude", email: "noreply@anthropic.com" }], v: "0.1.1258" },
];
const ruShiAuthors = { "yetone/magpie#950": "MiFaZhan", "yetone/magpie#1245": "MiFaZhan" };

test("a commit author's own address is the GitHub account GitHub names for it, and no address is written out", async () => {
  // as before: the name they committed under, apart from the login
  assert.deepEqual(wall(ruShi, { issueAuthors: ruShiAuthors }).map((p) => [p.name, p.github || ""]).sort(), [["MiFaZhan", "MiFaZhan"], ["如是", ""], ["歧路亡羊", ""]]);

  // who GitHub is asked about: not the maintainer, an agent, a noreply
  // address (its login is in it) or a merge's author
  assert.deepEqual(unlinked(ruShi[0]), [{ name: "如是", email: "rushi@example.com" }]);
  assert.deepEqual(unlinked(ruShi[2]), []);
  assert.deepEqual(unlinked(ruShi[3]), [{ name: "如是", email: "RuShi@Example.com" }]);
  assert.deepEqual(unlinked({ author: "Ann", email: "1+ann@users.noreply.github.com" }), []);
  assert.deepEqual(unlinked({ author: "Ann", email: "ann@example.com", parents: 2 }), []);

  // one commit asked about per name and address; GitHub's authors of it
  // matched by address, case aside
  const asked = [];
  const gh = async (url, init) => {
    asked.push(JSON.parse(init.body).query);
    return { ok: true, json: async () => ({ data: { repository: { c0: { authors: { nodes: [{ email: "rushi@example.com", user: { login: "MiFaZhan" } }] } } } } }) };
  };
  const got = await commitLogins(ruShi, { fetchImpl: gh, tok: "t" });
  assert.equal(asked.length, 1);
  assert.match(asked[0], /object\(oid: "a1"\)/);
  assert.doesNotMatch(asked[0], /"a2"|"a4"/);
  assert.equal(got.logins.get(authorKey("如是", "rushi@example.com")), "MiFaZhan");
  // what the next run reads back holds no address
  assert.deepEqual(got.asked, { "yetone/magpie@a1": { 如是: "MiFaZhan" } });
  assert.doesNotMatch(JSON.stringify(got.asked), /example/);

  // with the profile's Discord link and the alias line: one person
  const dj = discordJoins({ MiFaZhan: [MIFA_ID] }, [{ discord: MIFA_ID, login: "MiFaZhan", names: ["歧路亡羊"] }]);
  const people = wall(ruShi, { issueAuthors: ruShiAuthors, commitLogins: got.logins, discord: dj.joins });
  assert.deepEqual(people.map((p) => [p.name, p.github, p.via, p.releases.length]), [["MiFaZhan", "MiFaZhan", ["GitHub", "Discord"], 4]]);
  assert.doesNotMatch(JSON.stringify(people), /example/);
  // the co-author's address in another case is the same one
  assert.equal(everyone(credit([ruShi[3]], { commitLogins: got.logins }))[0].github, "MiFaZhan");
  // and the login is looked up for its profile
  assert.deepEqual(logins(credit(ruShi, { commitLogins: got.logins })), ["MiFaZhan"]);

  // an address GitHub ties to no account stays the name, and is not asked again
  const none = async () => ({ ok: true, json: async () => ({ data: { repository: { c0: { authors: { nodes: [{ email: "rushi@example.com", user: null }] } } } } }) });
  const n = await commitLogins(ruShi, { fetchImpl: none, tok: "t" });
  assert.deepEqual(n.asked, { "yetone/magpie@a1": { 如是: "" } });
  assert.equal(wall(ruShi, { commitLogins: n.logins }).find((p) => p.name === "如是").github, undefined);
  let calls = 0;
  const count = async () => { calls++; return { ok: false, status: 502 }; };
  const again = await commitLogins(ruShi, { fetchImpl: count, tok: "t", known: got.asked });
  assert.equal(calls, 0);
  assert.equal(again.logins.get(authorKey("如是", "rushi@example.com")), "MiFaZhan");

  // a failed read or no token: unknown, the name as written, asked again
  const err = process.stderr.write;
  process.stderr.write = () => true;
  try {
    const down = await commitLogins(ruShi, { fetchImpl: count, tok: "t" });
    assert.equal(calls, 1);
    assert.deepEqual([down.logins.size, down.asked], [0, {}]);
    assert.deepEqual((await commitLogins(ruShi, { fetchImpl: gh, tok: "" })).logins.size, 0);
    // a commit GitHub doesn't have
    const gone = async () => ({ ok: true, json: async () => ({ data: { repository: { c0: null } } }) });
    assert.deepEqual((await commitLogins(ruShi, { fetchImpl: gone, tok: "t" })).asked, {});
  } finally { process.stderr.write = err; }
});

// A commit that records who someone is (an alias line, a "contributors:"
// subject) names that person in its body, and is no change of theirs:
// usemagpie.ai/docs/contributors listed "HeavenZhi on X is HeavenZhi on
// GitHub" as one of HeavenZhi's, and "wxkwxk666 on X is wxk66 on GitHub"
// as one of wxkwxk666's.
test("a commit that only records who someone is credits no one", () => {
  const me = { author: "yetone", email: "yetoneful@gmail.com" };
  const heaven = { ...me, v: "0.1.6511", subject: "contributors: HeavenZhi on X is HeavenZhi on GitHub", files: ["site/contributors-aliases.txt"],
    body: "HeavenZhi asked on X (2132681234140762280, 12-15) for their\ncontributor card to be merged with github.com/HeavenZhi. The GitHub profile's Twitter\nusername is HeavenZhi and its Social accounts list x.com/HeavenZhi, so the\nalias line joins: the contributors page's HeavenZhi entry (credited on X\nfor 15621efac2 and 8b9784a4c3) now links GitHub HeavenZhi." };
  const wxk = { ...me, v: "0.1.6411", subject: "contributors: wxkwxk666 on X is wxk66 on GitHub", files: ["site/contributors-aliases.txt"],
    body: "wxkwxk666 asked on X for the Check in all opt-out that wxk66 filed as\n#9907; the coordinator checked the two are one person. Like every alias\nline it joins nothing by itself: wxk66's profile today has no Twitter\nusername and no Social accounts, so the credits join once the profile\nnames the X account." };
  // a "credits:" subject (59f69678d4's) is known by its files: only the
  // alias list. Its body is written the way a credit is, so only the files
  // keep it off the page.
  const discord = { ...me, v: "0.1.6600", subject: "credits: HeavenZhi on Discord is HeavenZhi on GitHub (said in #general)", files: ["site/contributors-aliases.txt"],
    body: "HeavenZhi on Discord asked in #general (1582240373458079815, 12-15) for their\ncontributor card to go under GitHub login HeavenZhi." };
  const work = { ...me, v: "0.1.5509", subject: "gateway: Codex that Orca, LobeHub or Kettu runs is counted as Codex (HeavenZhi on X)" };
  const wxkWork = { ...me, v: "0.1.6411", subject: "checkin: a provider or an account can be left out of Check in all (#9907, wxkwxk666 on X)" };
  const per = credit([heaven, wxk, discord, work, wxkWork], { issueAuthors: { "yetone/magpie#9907": "wxk66" } });
  assert.deepEqual(per.slice(0, 3), [[], [], []]);
  assert.deepEqual(per[3].map((p) => p.name), ["HeavenZhi"]);
  assert.deepEqual(per[4].map((p) => p.name).sort(), ["wxk66", "wxkwxk666"]);
  const people = wall([heaven, wxk, discord, work, wxkWork], { issueAuthors: { "yetone/magpie#9907": "wxk66" } });
  const rows = Object.fromEntries(people.map((p) => [p.name, p.releases.map((r) => [r.v, r.what])]));
  assert.deepEqual(rows.HeavenZhi, [["0.1.5509", ["gateway: Codex that Orca, LobeHub or Kettu runs is counted as Codex"]]]);
  assert.deepEqual(rows.wxkwxk666, [["0.1.6411", ["checkin: a provider or an account can be left out of Check in all"]]]);
  // nor does it make a lone bracketed name elsewhere trusted
  assert.deepEqual(credit([heaven, { ...me, subject: "gateway: a fix (heavenzhi)" }])[1], []);

  // the alias list beside code is work, and so is a body like it under
  // another subject with no files known
  assert.deepEqual(credit([{ ...discord, files: ["site/contributors-aliases.txt", "site/credits.mjs"] }])[0].map((p) => p.name), ["HeavenZhi"]);
  assert.deepEqual(credit([{ ...discord, files: undefined }])[0].map((p) => p.name), ["HeavenZhi"]);
  // every identity file counts, and only those
  for (const f of ["site/contributors-same.txt", "site/contributors-x.txt", "site/contributors-exclude.txt"]) assert.deepEqual(credit([{ ...discord, files: [f] }])[0], [], f);
  assert.deepEqual(credit([{ ...discord, files: ["docs/contributors.md"] }])[0].map((p) => p.name), ["HeavenZhi"]);
});

test("the CLI's log gives an identity commit its files", async () => {
  const cli = await import("./credits-cli.mjs");
  const dir = mkdtempSync(join(tmpdir(), "credits-ids-"));
  const env = { ...process.env, GIT_CONFIG_GLOBAL: "/dev/null", GIT_CONFIG_NOSYSTEM: "1", GIT_AUTHOR_NAME: "yetone", GIT_AUTHOR_EMAIL: "yetoneful@gmail.com", GIT_COMMITTER_NAME: "yetone", GIT_COMMITTER_EMAIL: "yetoneful@gmail.com" };
  const run = (args) => execFileSync("git", args, { cwd: dir, encoding: "utf8", env }).trim();
  const commit = (subject, files) => {
    for (const [f, text] of Object.entries(files)) { mkdirSync(join(dir, dirname(f)), { recursive: true }); writeFileSync(join(dir, f), text); }
    run(["add", "-A"]);
    run(["commit", "-q", "-m", subject]);
    return run(["rev-parse", "HEAD"]);
  };
  try {
    run(["init", "-q", "-b", "main"]);
    const a = commit("gateway: a fix (Ann on X)", { "internal/x.go": "1", "site/contributors-same.txt": "" });
    const b = commit("credits: Ann on Discord is ann on GitHub\n\nAnn asked in #general for it.", { "site/contributors-aliases.txt": "x" });
    const c = commit("site: a page (Bob on X)", { "site/page.html": "p" });
    const got = cli.log(["--reverse", "main"], join(dir, ".git"));
    assert.deepEqual(got.map((x) => [x.sha, x.files]), [[a, ["internal/x.go", "site/contributors-same.txt"]], [b, ["site/contributors-aliases.txt"]], [c, undefined]]);
    assert.deepEqual(credit(got).map((ps) => ps.map((p) => p.name)), [["Ann"], [], ["Bob"]]);
  } finally { rmSync(dir, { recursive: true, force: true }); }
});

test("the line under a name says the accounts joined to it, credited from or not (gandli on X)", () => {
  const c = [{ subject: "plugins: a thing (gandli on X)", v: "0.1.2" }, { subject: "gui: another (plain on X)", v: "0.1.1" }];
  const opts = { xAccounts: { gandli: "gandli", else: "other" }, discord: { gandli: "gandli" } };
  const people = wall(c, opts);
  assert.deepEqual(people.map((p) => [p.name, p.github || "", p.via]), [["gandli", "gandli", ["X", "GitHub", "Discord"]], ["plain", "", ["X"]]]);
  assert.match(renderWall({ people, ...opts }, "zh"), /<a href="https:\/\/github.com\/gandli">gandli<\/a>.*?<span class="cw-via">X · GitHub · Discord<\/span>/s);
  // credited from GitHub only: the X account their profile names isn't said
  const own = wall([{ subject: "gui: a fix", author: "x", email: "1+dev@users.noreply.github.com", v: "0.1.3" }], { xAccounts: { dev: "dev_x" } });
  assert.deepEqual(own.map((p) => [p.github, p.via]), [["dev", ["GitHub"]]]);
});
