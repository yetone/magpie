// riskmark.js: what magpie says can get a vendor's account suspended, and
// the quiet mark that says so where it is listed (MichaelRyanWX on X: 哪些
// 功能可能被封号，醒目标注). A mark goes only where magpie's own words
// already warn: the subscriptions whose first sign-in says so first (SUBS'
// risk, startSignIn's risk step) and the Settings rows whose line says so
// (riskRow). No mark is no promise: what a vendor acts on is its call.
// Imported with advgroups.js (advMod) before the Providers page and its
// Add sheet draw, with the Plugins page's Discover and its sheets
// (pluginRisk; pluginpartners.js, pluginlink.js), by Settings
// (renderReplies), and by the sheets that say a note in full
// (signsheets.js, acctimport.js, agymove.js).

// the notes, by subscription; the CLI says Claude's, WorkBuddy's, ZCode's,
// Antigravity's, TeleAgent's and Xingchi's too (provider.ClaudeRisk,
// WorkBuddyRisk, ZCodeRisk, AntigravityRisk, TeleAgentRisk, XingchiRisk)
// NancyTom on X, 11-04
const WORKBUDDY_RISK = "Tencent may suspend a WorkBuddy account it sees used outside WorkBuddy. Accounts of the international build, WorkBuddy AI, have been banned after use through other agents (DeepSeek Harness among them), and changing an agent's prompt doesn't prevent it. Use an account you can afford to lose.";
// a Start Plan used through magpie was suspended with Zhipu's own 405,
// code 3012 (12-19: three accounts on one machine, a couple of messages;
// cxzlw on Discord asked for the warning)
const ZCODE_RISK = "Zhipu may suspend a ZCode Start Plan it sees used outside the ZCode app: accounts have been suspended (405, code 3012) after use through magpie. Use an account you can afford to lose.";
// a plugin's subscription, whose packages declare no risk of their own
// (qtwaiter on X, 12-24: 检测到您的账户存在异常行为（如反代API等），已被封禁)
const TELEAGENT_RISK = "TeleAgent has banned an account used through a plugin, naming API proxying as the reason. Use an account you can afford to lose.";
// every plugin for Xingchi (星驰): its site's own notice names magpie among
// the local gateways it advises against (chen on Discord, 12-26)
const XINGCHI_RISK = "Xingchi's own notice advises against connecting through a local gateway such as magpie, and says converting between protocols, rotating keys or leaving out session ids gets an account banned automatically. Use an account you can afford to lose.";
const QODER_RISK = "Qoder has no public API for this; magpie signs requests as its desktop client would, which Qoder may treat as third-party use and act on. Use an account you can afford to lose.";
const NOTES = {
  // Anthropic has banned accounts it saw used from other tools
  claude: "Anthropic may suspend or ban a Claude account it sees used outside its own apps. magpie sends requests through Claude Code, but Anthropic may still act on them; you use it at your own risk. Use an account you can afford to lose.",
  workbuddy: WORKBUDDY_RISK,
  "workbuddy-ai": WORKBUDDY_RISK,
  zcode: ZCODE_RISK,
  teleagent: TELEAGENT_RISK,
  xingchi: XINGCHI_RISK,
  "commandcode-plan": "A Go plan account is used through Command Code's private interface, which Command Code may treat as a breach of its terms and ban the account for. Pro, Max and the other plans use its Provider API. Use a Go account you can afford to lose.",
  qoder: QODER_RISK,
  "qoder-cn": QODER_RISK,
  zed: "Zed serves these models to its own editor; magpie signs requests as the editor would, which Zed may treat as third-party use and act on. Use an account you can afford to lose.",
  factory: "Factory serves these models to its own Droid CLI; magpie signs requests as Droid would, which Factory may treat as third-party use and act on. Use an account you can afford to lose.",
  "mimo-app": "Xiaomi serves these models to its own MiMo app; magpie signs requests as the app would, which Xiaomi may treat as third-party use and act on. Use an account you can afford to lose.",
};
// PLUGIN_OF: the plugins that sign in to a subscription magpie has a note
// for, known before one is installed: TeleAgent's and Xingchi's
// (provider.riskyPackages) and magpie's own (TestOwnPluginsMarkedBeforeInstall)
const PLUGIN_OF = {
  "opencode-teleagent-auth": "teleagent",
  "@johorion/magpie-teleagent": "teleagent",
  "magpie-plugin-freemodel": "xingchi",
  "magpie-plugin-gateways": "xingchi",
  "magpie-plugin-juhe": "xingchi",
  "magpie-plugin-xin-om": "xingchi",
  "@magpie-community/opencode-agy-cli-auth": "agy-cli",
  "@magpie-community/opencode-agy-tui-auth": "agy-tui",
  "@magpie-community/opencode-commandcode-auth": "commandcode-plan",
  "@magpie-community/opencode-factory-auth": "factory",
  "@magpie-community/opencode-mimo-auth": "mimo-app",
  "@magpie-community/opencode-qoder-auth": "qoder",
  "@magpie-community/opencode-workbuddy-auth": "workbuddy",
  "@magpie-community/opencode-zcode-auth": "zcode",
  "@magpie-community/opencode-zed-auth": "zed",
};
// AGY_RISK: said before a first Antigravity account is used, the built-in's
// or agy-cli's (WdBlink_ on X: an agy-cli account was suspended after use
// from Claude Code); the CLI says provider.AntigravityRisk
window.AGY_RISK = "Google may suspend an Antigravity account it sees used from another agent. Use one you can afford to lose.";

// PLUGIN_RISK: said for a plugin's provider whose package.json declares
// magpie.providers.<id>.risk true, with no note of its own (#9171: the
// plugin's author is the one who finds out, TeleAgent and Floatboat); the
// CLI says provider.PluginRiskNote
const PLUGIN_RISK = "This plugin's author warns that its vendor may suspend or ban an account it sees used outside the vendor's own apps. Use an account you can afford to lose.";

// noteKey: a subscription's in NOTES. Xingchi's plugins each name their
// provider their own way (xingchi, xingchiapi, xingchi-pro), so it is every
// id that starts with its name (provider.pluginRiskOf)
const noteKey = (agent) => /^xingchi/.test(agent) ? "xingchi" : agent;
// riskyPackage: PLUGIN_OF's, and every package or repository named after
// Xingchi, as new ones keep coming (provider.riskyPackage)
const riskyPackage = (name) => /xingchi/i.test(name) ? "xingchi" : PLUGIN_OF[name];
// ownRisk: a subscription magpie itself warns about, whose words stand
// whatever its plugin declares: a plugin adds a warning, never changes or
// takes away magpie's
const ownRisk = (agent) => Object.hasOwn(NOTES, noteKey(agent)) || /^agy-(cli|tui)$/.test(agent) || !!SUBS.find((x) => x.agent === agent)?.risk;

// riskNoteOf: what is said before agent's first account is signed in;
// a plugin's own note is its words as plain text, never translated
window.riskNoteOf = (agent) => {
  if (!ownRisk(agent)) {
    const pl = subOf(agent)?.plugin;
    if (pl?.risk) return pl.riskNote || t(PLUGIN_RISK);
  }
  return t(NOTES[noteKey(agent)] || AGY_RISK);
};

// the mark: a caution, not a state. "Account risk" beside "Smart" read as
// "my account is flagged" (ggbr on Discord: 是表示我现在账号已经被封控了吗),
// so it says what may happen, and a click or tap says why in the app's own
// popover (holdMenu: Escape, a click outside or a scroll closes it), not a
// native title a tap never shows. Its click is its own: the row or tile it
// sits in doesn't open, a Settings row's switch doesn't turn.
const riskTag = (why) => {
  const b = el("span", "badge risk", t("Ban risk"));
  b.tabIndex = 0;
  b.setAttribute("role", "button");
  b.setAttribute("aria-haspopup", "dialog");
  b.setAttribute("aria-expanded", "false");
  const show = (e) => {
    e.preventDefault();
    e.stopPropagation();
    const again = protoMenu?.anchor === b;
    closeProtoMenu();
    if (again) return;
    const box = el("div", "pop risk-note");
    box.setAttribute("role", "dialog");
    box.setAttribute("aria-label", b.textContent);
    const lead = t("Reminder:");
    const p = el("p");
    p.append(el("strong", "risk-lead", lead), lead.endsWith("：") ? "" : " ", why);
    box.append(p);
    box.onclick = (ev) => ev.stopPropagation();
    document.body.append(box);
    placeMenu(box, b);
    // it grows out of the mark
    const r = b.getBoundingClientRect(), x = box.getBoundingClientRect().left;
    box.style.setProperty("--ox", Math.max(12, r.left + r.width / 2 - x) + "px");
    b.classList.add("open");
    b.setAttribute("aria-expanded", "true");
    holdMenu(box, b, () => {}, (ev) => { if (scrollCloses(box, ev)) closeProtoMenu(); });
  };
  b.onclick = show;
  b.onkeydown = (e) => { if (e.key === "Enter" || e.key === " ") show(e); };
  return b;
};

// riskMark: into gets the mark when agent's subscription is one magpie
// warns about; none for a provider whose accounts magpie only signs its
// agent in to (keptTo), as no request goes through magpie
window.riskMark = (into, agent) => {
  if (agent && subOf(agent)?.risk) into.append(riskTag(riskNoteOf(agent)));
};

// pluginRisk: into gets the mark of a plugin on the Plugins page's
// Discover, installed or not (qtwaiter on X: his account was banned, and
// nothing said so before he added the plugin): magpie's note for one it
// knows, else what its package.json declares, as npm's copy or its tagged
// repository has it (plugin.BanRisk)
window.pluginRisk = (into, l) => {
  const said = [l.github, l.npm].find((x) => x?.risk);
  const id = riskyPackage(l.package) || riskyPackage(l.github?.package) || said?.riskOf;
  if (id && ownRisk(id)) into.append(riskTag(t(NOTES[noteKey(id)] || AGY_RISK)));
  else if (said) into.append(riskTag(said.riskNote || t(PLUGIN_RISK)));
};

// riskRow: a Settings row whose own line says it puts the account more at
// risk (Short Claude system prompt); the line is the mark's why
window.riskRow = (r) => r.querySelector(".name").append(riskTag(r.querySelector(".sub").textContent));

// a Providers list drawn before this loaded (its row pickers came first,
// so renderProviders didn't wait on advMod) is marked now
for (const r of document.querySelectorAll(PV_ROWS + "[data-id]")) {
  const p = providers?.providers?.find((x) => x.id === r.dataset.id);
  if (p && !r.querySelector(".badge.risk")) riskMark(r.querySelector(".name"), !p.keptTo && p.account?.agent);
}
