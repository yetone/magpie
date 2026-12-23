// The spend caps set on API keys and the providers' budgets on the tray
// panel's Allowances tab, beside the subscriptions' allowances (Goodwu on
// Discord): what magpie counted spent of each, of how much, in what period
// and when it renews, the Providers page's figures (keyspend.js, budget.js)
// from /api/usage/spendcaps. Settings' menu bar picks list them too
// (traywindows.js). app.js imports this when the panel draws its
// Allowances tab, so it weighs nothing on the core.

import "./logunread.js";

// what was read last; null until the first answer
window.spendCaps = null;
let spendAt = 0, spendReading = null;
// spendCapsLoad reads them again, at most once at a time; true when they
// changed
window.spendCapsLoad = function () {
  return spendReading ||= api("usage/spendcaps").then((caps) => {
    spendAt = Date.now();
    caps = Array.isArray(caps) ? caps : [];
    const changed = JSON.stringify(caps) !== JSON.stringify(window.spendCaps);
    window.spendCaps = caps;
    return changed;
  }, () => {
    // a first read that failed is none set, so the tab isn't held for it
    const first = !window.spendCaps;
    window.spendCaps ||= [];
    return first;
  }).finally(() => spendReading = null);
};
// spendCapsNow is what was read last, read again behind it when that is
// half a minute old: the panel's Allowances tab is drawn again then
window.spendCapsNow = function () {
  if (!spendReading && Date.now() - spendAt > 30e3) spendCapsLoad().then((changed) => changed && renderPanelQuota());
  return window.spendCaps || [];
};

// a cap's figures in its own currency: one typed in yuan tells what was
// spent in yuan at the rate it was set at (budgetFigures, keySpendPill)
const capMoney = (v, cny) => (v < 0 ? "-" : "") + (cny ? "¥" : "$") + Math.abs(v).toFixed(2);
const capTokens = (n) => {
  const [d, u] = n >= 1e12 ? [1e12, "T"] : n >= 1e9 ? [1e9, "B"] : n >= 1e6 ? [1e6, "M"] : n >= 1e3 ? [1e3, "K"] : [1, ""];
  const v = n / d;
  return (d === 1 ? String(Math.max(n, 0)) : (v >= 100 ? v.toFixed(0) : v.toFixed(1)).replace(/\.0$/, "")) + u;
};
function capFigures(c) {
  // a budget of tokens: its tokens used of how many (spendcaps.go)
  if (c.tokens) return { spent: capTokens(c.used || 0), cap: capTokens(c.tokens), left: capTokens(Math.max(c.tokens - (c.used || 0), 0)), ratio: (c.used || 0) / c.tokens };
  const cny = c.cny != null, spent = cny ? (c.spent || 0) * (c.rate || 0) : c.spent || 0, cap = cny ? c.cny : c.usd;
  return { spent: capMoney(spent, cny), cap: capMoney(cap, cny), left: capMoney(Math.max(cap - spent, 0), cny), ratio: cap > 0 ? spent / cap : 0 };
}
const CAP_PERIOD = { day: "Today", week: "This week", month: "This month", total: "In all" };
// the line the Providers page's pill says it in: a key's cap as its row's
// pill (keyspend.js), a budget as the editor's (budget.js)
function capLine(c) {
  const f = capFigures(c);
  if (c.key && !c.unknown) return t(c.period === "month" ? "{spent} of {cap} this month" : c.period === "total" ? "{spent} of {cap} in all" : "{spent} of {cap} today", f);
  if (c.tokens) {
    if (c.unknown) return t({ week: "{cap} tokens a week · use unknown", month: "{cap} tokens a month · use unknown" }[c.period] || "{cap} tokens a day · use unknown", f);
    return t({ week: "{spent} of {cap} tokens this week · {left} left", month: "{spent} of {cap} tokens this month · {left} left" }[c.period] || "{spent} of {cap} tokens today · {left} left", f);
  }
  if (c.unknown) return t({ week: "{cap} a week · spend unknown", month: "{cap} a month · spend unknown", total: "{cap} in all · spend unknown" }[c.period] || "{cap} a day · spend unknown", f);
  return t({ week: "{spent} of {cap} this week · {left} left", month: "{spent} of {cap} this month · {left} left" }[c.period] || "{spent} of {cap} today · {left} left", f);
}
// the note a Settings menu bar pick has under its name
window.spendCapNote = (c) => [t(c.key ? "Spend cap" : "Budget"), capLine(c)].join(" · ");
window.spendCapName = (c) => c.key ? c.name + " · " + c.key : c.name;

// panelSpend draws them into box, after the subscriptions: the budgets
// under "Budget", the keys' caps under "Spend cap", each a figure as a
// balance is, "used / limit", a meter of the share spent, its period and
// when it renews
window.panelSpend = function (box, caps) {
  for (const [head, of] of [["Budget", caps.filter((c) => !c.key)], ["Spend cap", caps.filter((c) => c.key)]]) {
    if (!of.length) continue;
    const g = el("div", "pq-group pq-spend");
    const h = el("div", "pq-gh");
    h.append(el("span", "pq-gn", t(head)));
    g.append(h);
    const grid = el("div", "pq-bals");
    for (const c of of) {
      const f = capFigures(c), card = el("div", "pq-card bal");
      card.dataset.card = c.id;
      const reset = c.reset && new Date(c.reset);
      card.title = [spendCapName(c), capLine(c), c.unreadFile ? logUnreadTip(c.unreadFile) : "", reset ? resetTip(reset) : ""].filter(Boolean).join("\n");
      const who = el("span", "pq-sub pq-bn");
      who.append(icon(c.icon || "generic"), el("span", "", spendCapName(c)));
      const lead = el("span", "pq-lead");
      lead.append(el("b", "pq-amt", c.unknown ? "—" : f.spent), el("span", "", "/ " + f.cap + (c.tokens ? " " + t("tokens") : "")));
      const when = el("span", "pq-sub pq-bp" + (c.held ? " soon" : ""));
      when.append(el("span", "", t(CAP_PERIOD[c.period] || "Today")), el("b", "", reset ? resetInText(reset) : ""));
      card.append(who, lead, balanceMeter(c.unknown ? 0 : Math.min(f.ratio, 1) * 100), when);
      grid.append(card);
    }
    g.append(grid);
    // this computer's, before a Remote magpie's sections (panelFrom)
    box.insertBefore(g, box.querySelector(":scope > .pq-remote"));
  }
};

// the first read, for the tab drawn before it lands
spendCapsLoad().then((changed) => changed && mode === "panel" && renderPanelQuota());
