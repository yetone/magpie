// riskmark.js: what magpie says can get a vendor's account suspended, and
// the quiet mark that says so where it is listed (MichaelRyanWX on X: 哪些
// 功能可能被封号，醒目标注). A mark goes only where magpie's own words
// already warn: the subscriptions whose first sign-in says so first (SUBS'
// risk, startSignIn's risk step) and the Settings rows whose line says so
// (riskRow). No mark is no promise: what a vendor acts on is its call.
// Imported with advgroups.js (advMod) before the Providers page and its
// Add sheet draw, by Settings (renderReplies), and by the sheets that say a
// note in full (signsheets.js, acctimport.js, agymove.js).

// the notes, by subscription; the CLI says Claude's, WorkBuddy's and
// Antigravity's too (provider.ClaudeRisk, WorkBuddyRisk, AntigravityRisk)
// NancyTom on X, 11-04
const WORKBUDDY_RISK = "Tencent may suspend a WorkBuddy account it sees used outside WorkBuddy. Accounts of the international build, WorkBuddy AI, have been banned after use through other agents (DeepSeek Harness among them), and changing an agent's prompt doesn't prevent it. Use an account you can afford to lose.";
const QODER_RISK = "Qoder has no public API for this; magpie signs requests as its desktop client would, which Qoder may treat as third-party use and act on. Use an account you can afford to lose.";
const NOTES = {
  // Anthropic has banned accounts it saw used from other tools
  claude: "Anthropic may suspend or ban a Claude account it sees used outside its own apps. magpie sends requests through Claude Code, but Anthropic may still act on them; you use it at your own risk. Use an account you can afford to lose.",
  workbuddy: WORKBUDDY_RISK,
  "workbuddy-ai": WORKBUDDY_RISK,
  "commandcode-plan": "A Go plan account is used through Command Code's private interface, which Command Code may treat as a breach of its terms and ban the account for. Pro, Max and the other plans use its Provider API. Use a Go account you can afford to lose.",
  qoder: QODER_RISK,
  "qoder-cn": QODER_RISK,
  zed: "Zed serves these models to its own editor; magpie signs requests as the editor would, which Zed may treat as third-party use and act on. Use an account you can afford to lose.",
  factory: "Factory serves these models to its own Droid CLI; magpie signs requests as Droid would, which Factory may treat as third-party use and act on. Use an account you can afford to lose.",
  "mimo-app": "Xiaomi serves these models to its own MiMo app; magpie signs requests as the app would, which Xiaomi may treat as third-party use and act on. Use an account you can afford to lose.",
};
// AGY_RISK: said before a first Antigravity account is used, the built-in's
// or agy-cli's (WdBlink_ on X: an agy-cli account was suspended after use
// from Claude Code); the CLI says provider.AntigravityRisk
window.AGY_RISK = "Google may suspend an Antigravity account it sees used from another agent. Use one you can afford to lose.";

// riskNoteOf: what is said before agent's first account is signed in
window.riskNoteOf = (agent) => t(NOTES[agent] || AGY_RISK);

// the mark: a word, its why on hover
const riskTag = (why) => Object.assign(el("span", "badge risk", t("Account risk")), { title: why });

// riskMark: into gets the mark when agent's subscription is one magpie
// warns about; none for a provider whose accounts magpie only signs its
// agent in to (keptTo), as no request goes through magpie
window.riskMark = (into, agent) => {
  if (agent && subOf(agent)?.risk) into.append(riskTag(riskNoteOf(agent)));
};

// riskRow: a Settings row whose own line says it puts the account more at
// risk (Short Claude system prompt); the line is the mark's why
window.riskRow = (r) => r.querySelector(".name").append(riskTag(r.querySelector(".sub").textContent));

// a Providers list drawn before this loaded (its row pickers came first,
// so renderProviders didn't wait on advMod) is marked now
for (const r of document.querySelectorAll("#providers .row.provider[data-id], #offProviders .row.provider[data-id]")) {
  const p = providers?.providers?.find((x) => x.id === r.dataset.id);
  if (p && !r.querySelector(".badge.risk")) riskMark(r.querySelector(".name"), !p.keptTo && p.account?.agent);
}
