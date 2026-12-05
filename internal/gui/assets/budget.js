// A provider's budgets (#1410): how much magpie may spend on a provider of
// API keys a day, a week and a month, every key and model of it together,
// as the Usage page prices this computer's calls to it. Each is a budget of
// its own; past any one, routing passes the provider over until that period
// renews (gateway/provider_budget.go). app.js imports this when the
// editor's Advanced draws its Budget row (budgetRow) and when the Providers
// list draws a row with a budget (budgetBadge), so it weighs nothing on the
// core.
const BUDGET_PERIODS = ["day", "week", "month"];
const budgetMoney = (v, cny) => (cny ? "¥" : "$") + Math.max(v, 0).toFixed(2);
// a budget's figures in its own currency: one typed in yuan tells what was
// spent in yuan at the rate it was set at
const budgetFigures = (b) => {
  const cny = b.cny != null, spent = cny ? (b.spent || 0) * (b.rate || 0) : b.spent || 0, cap = cny ? b.cny : b.usd;
  return { cny, spent: budgetMoney(spent, cny), cap: budgetMoney(cap, cny), left: budgetMoney(cap - spent, cny), ratio: cap > 0 ? spent / cap : 0 };
};
const BUDGET_TEXT = {
  day: ["{spent} of {cap} today · {left} left", "{spent} of {cap} today · back {in}", "{cap} a day · spend unknown"],
  week: ["{spent} of {cap} this week · {left} left", "{spent} of {cap} this week · back {in}", "{cap} a week · spend unknown"],
  month: ["{spent} of {cap} this month · {left} left", "{spent} of {cap} this month · back {in}", "{cap} a month · spend unknown"],
};
// budgetText: used and left, or when a budget spent renews
function budgetText(b) {
  const f = budgetFigures(b), [left, back, unknown] = BUDGET_TEXT[b.period] || BUDGET_TEXT.day;
  if (b.unknown) return t(unknown, f);
  return b.held ? t(back, { ...f, in: b.reset ? untilText(new Date(b.reset)) : "…" }) : t(left, f);
}
const budgetNote = () => t("A local estimate: what this computer sent the provider, at the Usage page's prices. The vendor's bill may differ");
function budgetTip(b) {
  const lines = [b.unknown ? t("magpie's usage can't be read right now, so the provider is held rather than spend past its budget") : b.held ? t("Spent: magpie passes this provider over, to a group's other providers and the fallbacks, until the budget renews") : ""];
  if (b.reset && !b.unknown) lines.push(resetTip(new Date(b.reset)));
  return lines.filter(Boolean).concat(budgetNote()).join("\n");
}

// budgetBadge: a Providers row's used/limit, of the budget nearest spent;
// red once one is spent (or can't be read)
window.budgetBadge = function (p) {
  const bs = p.budgets || [];
  if (!bs.length) return "";
  const held = bs.filter((b) => b.held), worst = (held.length ? held : bs).reduce((a, b) => budgetFigures(b).ratio > budgetFigures(a).ratio ? b : a);
  const f = budgetFigures(worst);
  const s = el("span", "badge budget" + (held.length ? " held" : ""), worst.unknown ? "?/" + f.cap : f.spent + "/" + f.cap);
  s.title = bs.map(budgetText).join("\n") + "\n" + (held.length ? budgetTip(held[0]) : budgetNote());
  return s;
};

// budgetFill draws the editor's Budget row into box: a pill a budget set,
// and one to set another
window.budgetFill = function (p, box) {
  const bs = p.budgets || [];
  const set = (per, n, unit) => {
    const spend = n ? (unit === "cny" ? { cny: n } : { usd: n }) : null, money = budgetMoney(n, unit === "cny");
    const say = { day: "{name} stops at {usd} a day", week: "{name} stops at {usd} a week", month: "{name} stops at {usd} a month" }[per];
    const off = { day: "{name} has no daily budget", week: "{name} has no weekly budget", month: "{name} has no monthly budget" }[per];
    accountAction("provider/budget", { id: p.id, period: per, spend }, t(n ? say : off, { name: p.name, usd: money }));
  };
  // the amount typed in place of the pill: a bare number in the budget's
  // own currency, else Settings' one; ¥ or $ typed says which
  const type = (pill, per, b) => {
    let unit = b ? (b.cny != null ? "cny" : "usd") : currency === "cny" ? "cny" : "usd";
    const amount = (s) => {
      let a = s.trim().toLowerCase(), c = unit;
      const yuan = /^(¥|￥|cny|rmb)\s*|\s*(元|cny|rmb|yuan)$/g, usd = /^\$\s*|\s*usd$/g;
      if (yuan.test(a)) { a = a.replace(yuan, ""); c = "cny"; }
      else if (usd.test(a)) { a = a.replace(usd, ""); c = "usd"; }
      a = a.replace(/,/g, "").trim();
      const n = Number(a);
      if (!(a && n > 0 && n <= 1e6)) return null;
      unit = c;
      return n;
    };
    const own = b ? (b.cny != null ? b.cny : b.usd) : NaN;
    pillNumber(pill, b ? String(own) : "", unit === "cny" ? "¥" : "$", "budget-in", t(unit === "cny" ? "Budget, in CNY" : "Budget, in USD"), amount,
      t("A budget is an amount in USD or in yuan (¥) above 0, up to 1,000,000"), NaN,
      (n) => b && n === own && unit === (b.cny != null ? "cny" : "usd") ? renderProviders() : set(per, n, unit));
  };
  const pills = bs.map((b) => {
    const pill = el("button", "rt-cond on budget-pill set" + (b.held ? " held" : ""), budgetText(b));
    pill.type = "button";
    pill.title = budgetTip(b);
    pill.setAttribute("aria-haspopup", "menu");
    pill.setAttribute("aria-expanded", "false");
    pill.onclick = (e) => {
      e.preventDefault();
      e.stopPropagation();
      if (pill.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(pill, [{ v: "edit", name: "Change…", note: "" }, { v: "off", name: "Remove", note: "" }], "", (v) => v === "off" ? set(b.period) : type(pill, b.period, b), "Budget", "sess-menu");
    };
    return pill;
  });
  const free = BUDGET_PERIODS.filter((per) => !bs.some((b) => b.period === per));
  if (free.length) {
    const add = el("button", "rt-cond budget-add", t(bs.length ? "Add" : "No budget"));
    add.type = "button";
    add.title = bs.length ? "" : t("No budget: magpie sends this provider requests whatever they cost. Click to set how much it may spend a day, a week or a month, every key and model of it together");
    add.setAttribute("aria-haspopup", "menu");
    add.setAttribute("aria-expanded", "false");
    const NAMES = { day: ["Per day…", "Counts again each day"], week: ["Per week…", "Counts again each Monday"], month: ["Per month…", "Counts again each month"] };
    add.onclick = (e) => {
      e.preventDefault();
      e.stopPropagation();
      if (add.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(add, free.map((v) => ({ v, name: NAMES[v][0], note: NAMES[v][1] })), "", (per) => type(add, per, null), "Budget", "sess-menu");
    };
    pills.push(add);
  }
  box.replaceChildren(...pills);
};
