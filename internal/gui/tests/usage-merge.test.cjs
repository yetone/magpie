// A provider's accounts together (CryptoSarom on X: how much of a model is
// left matters more than which account holds it). mergeQuotas, the shipped
// function, puts together only what reads alike: counted windows of one
// name and unit add their amounts and limits, wallets their balances, and a
// window said only as a share is the mean of accounts on one plan. A share
// is never added to a count, two units never meet, two plans' shares
// never meet (each plan's is a row of its own, one account's too, once
// another plan's of that window is shared), and an account whose reading
// failed is unknown, not 0 or
// 100. A window an earlier reading stands in for, past its reset, is left
// out and counted. Needs no browser.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const { test } = require("node:test");

const source = fs.readFileSync(process.env.MAGPIE_APP_JS || path.resolve(__dirname, "../assets/app.js"), "utf8").replace(/\r\n/g, "\n");
function section(start, end) {
  const a = source.indexOf(start), b = source.indexOf(end, a);
  assert(a >= 0 && b > a, `missing ${start}`);
  return source.slice(a, b);
}
// quotaall.js, which app.js loads once a provider has two accounts
const merging = fs.readFileSync(path.resolve(__dirname, "../assets/quotaall.js"), "utf8").replace(/\r\n/g, "\n");
// the keys of one account are one here as on the Usage page, whose own
// function (plugins/usage/page.js, there before anything merges) says so
const usagePage = fs.readFileSync(path.resolve(__dirname, "../assets/plugins/usage/page.js"), "utf8").replace(/\r\n/g, "\n");
const folding = usagePage.slice(usagePage.indexOf("function sharedBalances("), usagePage.indexOf("\n}\n", usagePage.indexOf("function sharedBalances(")) + 3);
const ctx = vm.createContext({});
ctx.window = ctx;
vm.runInContext(`
  ${section("function to100(", "\n")}
  const intlLang = () => "en-US";
  ${section("function balanceAmount(", "\n}\n")}
  }
  ${merging}
  ${folding}
`, ctx);
const merge = (subs, now) => JSON.parse(JSON.stringify(ctx.mergeQuotas(JSON.parse(JSON.stringify(subs)), now)));
const H = 3600e3, now = Date.parse("2026-11-01T12:00:00Z");
const iso = (ms) => new Date(ms).toISOString();
const acct = (user, windows, extra) => ({ provider: "workbuddy-ai", name: "WorkBuddy AI", user, plan: "Pro", windows, ...extra });
const by = (r, name) => r.windows.filter((w) => w.name === name);

test("counted windows of one unit add up; the share is of the sum", () => {
  const r = merge([
    acct("a", [{ name: "Credits", amount: 100, limit: 500, unit: "credits", used: 20 }]),
    acct("b", [{ name: "Credits", amount: 250, limit: 500, unit: "credits", used: 50 }]),
    acct("c", [{ name: "Credits", amount: 5, limit: 500, unit: "credits", used: 1 }]),
  ], now);
  assert.equal(r.accounts, 3);
  assert.equal(r.unknown, 0);
  const [w] = by(r, "Credits");
  assert.equal(w.amount, 355);
  assert.equal(w.limit, 1500);
  assert.ok(Math.abs(w.used - (100 * 355) / 1500) < 1e-9);
  assert.equal(w.accounts, 3);
  assert.equal(w.how, "c");
});

test("a share is never added to a count, nor one unit to another", () => {
  const r = merge([
    acct("a", [{ name: "Monthly", amount: 100, limit: 500, unit: "credits" }, { name: "Tokens", amount: 1, limit: 10, unit: "M tokens" }]),
    acct("b", [{ name: "Monthly", used: 40 }, { name: "Tokens", amount: 3, limit: 10, unit: "requests" }]),
  ], now);
  // each kind has one account only: nothing goes together
  assert.deepEqual(r.windows, []);
});

test("an account whose reading failed is unknown, left out of the figure", () => {
  const r = merge([
    acct("a", [{ name: "5 hours", used: 20, resetsAt: iso(now + H) }]),
    acct("b", [{ name: "5 hours", used: 60, resetsAt: iso(now + 2 * H) }]),
    acct("c", [], { error: "401 Unauthorized" }),
  ], now);
  assert.equal(r.accounts, 2);
  assert.equal(r.unknown, 1);
  const [w] = by(r, "5 hours");
  assert.equal(w.used, 40, "the mean of the two read, the failed one neither 0 nor 100");
  assert.equal(w.accounts, 2);
  assert.equal(w.firstReset, iso(now + H));
  assert.equal(w.resetsAt, undefined, "no single reset is claimed for the whole");
});

test("shares are averaged within a plan only", () => {
  const r = merge([
    acct("a", [{ name: "5 hours", used: 10 }], { plan: "Plus" }),
    acct("b", [{ name: "5 hours", used: 30 }], { plan: "Plus" }),
    acct("c", [{ name: "5 hours", used: 90 }], { plan: "Pro" }),
  ], now);
  const ws = by(r, "5 hours");
  assert.deepEqual(ws.map((w) => [w.plan, w.used, w.accounts]), [["Plus", 20, 2], ["Pro", 90, 1]],
    "the Pro account alone is not merged into the Plus mean, nor left out beside it; each named with its plan");
  const one = merge([acct("a", [{ name: "5 hours", used: 10 }], { plan: "Plus" }), acct("b", [{ name: "5 hours", used: 30 }], { plan: "Pro" })], now);
  assert.deepEqual(one.windows, []);
});

test("a stale window past its reset is left out and counted", () => {
  const r = merge([
    acct("a", [{ name: "Daily", used: 10, resetsAt: iso(now + H) }]),
    acct("b", [{ name: "Daily", used: 50, resetsAt: iso(now + H) }]),
    acct("c", [{ name: "Daily", used: 99, resetsAt: iso(now - H) }], { asOf: iso(now - 3 * H) }),
  ], now);
  const [w] = by(r, "Daily");
  assert.equal(w.used, 30);
  assert.equal(w.unknown, 1);
});

test("balances add up; unlimited only when every account is; text is left out", () => {
  const r = merge([
    acct("a", [{ name: "Wallet", balance: 12.5, unit: "USD" }, { name: "Chat", unlimited: true }, { name: "Overages", text: true, used: 100 }]),
    acct("b", [{ name: "Wallet", balance: 7.5, unit: "USD" }, { name: "Chat", unlimited: true }, { name: "Overages", text: true, used: 100 }]),
    acct("c", [{ name: "Wallet", balance: 1, unit: "credits" }, { name: "Chat", used: 30 }]),
  ], now);
  assert.deepEqual(by(r, "Wallet").map((w) => [w.balance, w.unit]), [[20, "USD"]]);
  assert.deepEqual(by(r, "Chat").filter((w) => w.unlimited), [], "one account has a limit");
  assert.deepEqual(by(r, "Overages"), []);
});

test("windows keep their family and pool, apart by them", () => {
  const r = merge([
    acct("a", [{ name: "5 hours", pool: "Gemini", used: 10 }, { name: "5 hours", pool: "Claude & GPT", used: 70 }]),
    acct("b", [{ name: "5 hours", pool: "Gemini", used: 30 }, { name: "5 hours", pool: "Claude & GPT", used: 90 }]),
  ], now);
  assert.deepEqual(r.windows.map((w) => [w.pool, w.used]), [["Gemini", 20], ["Claude & GPT", 80]]);
});

// #4791 (hayden4608 on Discord, handong66): three accounts with 100% of 5
// hours left and 0% of 7 days, one with 0% of 5 hours and 22% of 7 days.
// The three can't spend their 5 hours before their week starts again: the
// server marks those windows heldBy "7 days", and the strip read 75% of 5
// hours left in all. Held, they count as used up: 0% left; the week's
// figure is the mean as before, 5.5% left.
test("a window held by a longer one used up counts as nothing left", () => {
  const codex = (user, five, week, fiveHeld) => ({ provider: "codex", name: "Codex", user, plan: "plus", windows: [
    { name: "5 hours", used: five, resetsAt: iso(now + 5 * H), ...(fiveHeld ? { heldBy: "7 days" } : {}) },
    { name: "7 days", used: week, resetsAt: iso(now + 72 * H) },
  ] });
  const r = merge([codex("a", 0, 100, true), codex("b", 0, 100, true), codex("c", 0, 100, true), codex("d", 100, 78, false)], now);
  const [five] = by(r, "5 hours"), [week] = by(r, "7 days");
  assert.equal(five.used, 100, "no 5 hours to spend in all, not 75% left");
  assert.equal(five.held, 3);
  assert.equal(five.accounts, 4);
  assert.equal(week.used, 94.5, "5.5% of the week left, as before");
  assert.equal(week.held, 0);
  // a counted window held so adds its whole as used
  const c = merge([
    acct("a", [{ name: "Credits", amount: 0, limit: 500, unit: "credits", heldBy: "Monthly" }]),
    acct("b", [{ name: "Credits", amount: 100, limit: 500, unit: "credits" }]),
  ], now);
  assert.deepEqual(by(c, "Credits").map((w) => [w.amount, w.limit, w.held]), [[600, 1000, 1]]);
});

test("a Mistral Studio month never adds up with a Vibe month (dhanyqaz on Discord)", () => {
  // the two keys of one Student organization, as magpie reads them: the
  // Vibe key's vibe_budget and the Studio key's api_budget, both in USD
  const mistral = (user, w) => ({ provider: "mistral", name: "Mistral", user, plan: "Student", windows: [w] });
  const r = merge([
    mistral("Vibe", { name: "Month", amount: 0.64, limit: 150, unit: "USD", used: 0.43 }),
    mistral("Studio", { name: "API · Month", amount: 3, limit: 15, unit: "USD", used: 20 }),
  ], now);
  assert.deepEqual(r.windows, [], "no 'All 2 accounts' figure of 165 USD");
  const two = merge([
    mistral("Vibe", { name: "Month", amount: 0.64, limit: 150, unit: "USD", used: 0.43 }),
    mistral("Vibe 2", { name: "Month", amount: 15, limit: 150, unit: "USD", used: 10 }),
  ], now);
  assert.equal(by(two, "Month")[0].limit, 300, "two Vibe months still add up");
});

test("a window of some models only is the figure of the accounts that report it, and says how many have no data for it (ywxzm03 on X, #10123)", () => {
  // WorkBuddy AI's eight accounts as the plugin reads them: two refused
  // deepseek-v4.1-flash (its refusal card, 100% used and no count), one
  // with the ledger's estimate under another name, five with no card (the
  // window lapsed, or nothing in the ledger). Both cards are the one day
  // (period) of the same models.
  const flash = ["deepseek-v4.1-flash", "deepseek-v4.1-flash-sg"];
  const credits = { name: "Credits", used: 10 };
  const refused = { name: "deepseek-v4.1-flash tokens", used: 100, display: "", resetsAt: iso(now + 5 * H), period: 86400, forModels: flash };
  const est = { name: "deepseek-v4.1-flash tokens (est.)", used: 0.05, amount: 47886, limit: 1e8, display: "47.9K / ~100M", resetsAt: iso(now + 9 * H), period: 86400, aside: true, forModels: flash };
  const m = { models: [...flash, "glm-5.1"] };
  const five = ["d", "e", "f", "g", "h"].map((u) => acct(u, [credits], m));
  const three = [acct("a", [credits, refused], m), acct("b", [credits, refused], m), acct("c", [credits, est], m)];
  const r = merge([...three, ...five], now);
  assert.deepEqual(r.windows.filter((w) => w.name.startsWith("deepseek")).map((w) => w.name), ["deepseek-v4.1-flash tokens (est.)"], "one row, by the estimate's name");
  const [w] = by(r, "deepseek-v4.1-flash tokens (est.)");
  assert.equal(w.text, undefined, "a figure, not Unknown");
  assert.equal(w.display, undefined);
  // the mean of the three that report it: 100, 100 and 0.05
  assert.equal(w.used, 66.7);
  assert.equal(w.accounts, 3);
  assert.equal(w.how, "p");
  assert.equal(w.without, 5, "the five with no card are said");
  assert.equal(w.firstReset, iso(now + 5 * H));
  // the five are left out: neither none left ((200.05 + 500) / 8) nor
  // full (200.05 / 8), the same figure as without them
  assert.notEqual(w.used, 87.5);
  assert.notEqual(w.used, 25);
  assert.equal(by(merge(three, now), "deepseek-v4.1-flash tokens (est.)")[0].used, 66.7);
  // what every account reports still goes together
  assert.equal(by(r, "Credits")[0].used, 10);
  assert.equal(by(r, "Credits")[0].without, undefined);
  // those the window holds alone are their figure, saying the six others
  // have no data for it, never 100% used over all eight (88c5c9f317)
  const held = merge([acct("a", [credits, refused], m), acct("b", [credits, refused], m), ...five, acct("c", [credits], m)], now);
  assert.deepEqual(by(held, "deepseek-v4.1-flash tokens").map((x) => [x.used, x.accounts, x.without]), [[100, 2, 6]]);
  // an account whose card has no figure of it ("?", the ledger unread)
  // has no data for it either
  const unread = { name: "deepseek-v4.1-flash tokens (est.)", display: "?", text: true, period: 86400, aside: true, forModels: flash };
  assert.equal(by(merge([...three, acct("d", [credits, unread], m)], now), "deepseek-v4.1-flash tokens (est.)")[0].without, 1);
  // once each of them reports it, it is their mean, with no one left out
  const all = merge([acct("a", [refused], m), acct("b", [{ ...refused, used: 40 }], m)], now);
  assert.deepEqual(by(all, "deepseek-v4.1-flash tokens").map((x) => [x.used, x.without]), [[70, undefined]]);
  // an account whose models are none of the window's, or on another plan,
  // isn't one that should report it
  const none = merge([acct("a", [refused], m), acct("b", [refused], m), acct("c", [credits], { models: ["glm-5.1"] }), acct("d", [credits], { ...m, plan: "Free" })], now);
  assert.deepEqual(by(none, "deepseek-v4.1-flash tokens").map((x) => [x.used, x.without]), [[100, undefined]]);
  // a window of every model (no forModels) is the mean of those that have
  // it, as before
  const every = merge([acct("a", [{ name: "Daily", used: 100 }]), acct("b", [{ name: "Daily", used: 100 }]), acct("c", [credits])], now);
  assert.equal(by(every, "Daily")[0].used, 100);
  // counted on every account that reports it: their amounts added up, the
  // one with no card said
  const counted = merge([acct("a", [est], m), acct("b", [est], m), acct("c", [credits], m)], now);
  assert.deepEqual(by(counted, "deepseek-v4.1-flash tokens (est.)").map((x) => [x.amount, x.limit, x.without]), [[95772, 2e8, 1]]);
  // two names are one window only when no account has both, and they run
  // as long: else each is its own
  const both = merge([acct("a", [refused, est], m), acct("b", [refused], m), acct("c", [est], m)], now);
  assert.deepEqual(both.windows.filter((x) => x.name.startsWith("deepseek")).map((x) => x.name).sort(), ["deepseek-v4.1-flash tokens", "deepseek-v4.1-flash tokens (est.)"]);
  const week = merge([acct("a", [refused], m), acct("b", [refused], m), acct("c", [{ ...est, period: 7 * 86400 }], m), acct("d", [{ ...est, period: 7 * 86400 }], m)], now);
  assert.deepEqual(week.windows.filter((x) => x.name.startsWith("deepseek")).map((x) => [x.name, x.without]), [["deepseek-v4.1-flash tokens", 2], ["deepseek-v4.1-flash tokens (est.)", 2]]);
});

test("an account's balance told by several of its keys counts once, and what may be one account's isn't added up (#4413)", () => {
  const key = (user, balance, extra) => ({ provider: "relay", name: "Relay", user, windows: [], balance, readAt: iso(now), ...extra });
  const bal = (subs) => by(merge(subs, now), "Balance")[0];
  // three keys of one account, one of another
  const mine = { sharedBalance: "k1" };
  let w = bal([key("k1", "$14.74", mine), key("k2", "$14.74", mine), key("k3", "$14.74", mine), key("k4", "$3.00")]);
  assert.deepEqual([w.balance, w.shown, w.accounts], [17.74, "$17.74", 2]);
  // one account alone has no sum of its own
  assert.equal(bal([key("k1", "$14.74", mine), key("k2", "$14.74", mine)]), undefined);
  // the same name on a remote magpie is another account
  assert.equal(bal([key("k1", "$14.74", mine), key("k1", "$14.74", { ...mine, from: "mini" })]).balance, 29.48);
  // two that may be one: nothing, not $29.48, and nothing of the others
  // either, which would read as the whole
  assert.equal(bal([key("k1", "$14.74", { maybeShared: true }), key("k2", "$14.74", { maybeShared: true })]), undefined);
  assert.equal(bal([key("k1", "$14.74", { maybeShared: true }), key("k2", "$14.74", { maybeShared: true }), key("k3", "$1.00")]), undefined);
  // another currency's stand
  const cny = bal([key("k1", "$14.74", { maybeShared: true }), key("k2", "$14.74", { maybeShared: true }), key("k3", "¥1.00"), key("k4", "¥2.00")]);
  assert.equal(cny.balance, 3);
});

test("one workspace's credits told by several ChatGPT seats count once", () => {
  const seat = (user, balance, extra) => acct(user, [{ name: "5 hours", used: 20 }], { provider: "codex", plan: "team", balance, creditsPool: "a", ...extra });
  const bal = (subs) => by(merge(subs, now), "Balance")[0];
  // five seats, two telling the workspace's: its 16,723.7, not 33,447.4
  let w = bal([seat("a", "16723.7 credits"), seat("b", "16723.7 credits"), ...["c", "d", "e"].map((u) => seat(u, undefined, { creditsPool: undefined }))]);
  assert.deepEqual([w.balance, w.accounts, w.seats, w.one], [16723.7, 2, 2, true]);
  // read a moment apart while it is spent: the newest reading stands
  w = bal([seat("a", "100 credits", { readAt: iso(now - 1000) }), seat("b", "90 credits", { readAt: iso(now) }), seat("c", "95 credits", { readAt: iso(now - 500) })]);
  assert.equal(w.balance, 90);
  // beside another account's own credits: the workspace's once, and those
  w = bal([seat("a", "100 credits"), seat("b", "100 credits"), seat("p", "7.5 credits", { creditsPool: undefined })]);
  assert.deepEqual([w.balance, w.accounts, w.seats, w.one], [107.5, 3, 2, false]);
  // two workspaces, the same amount in each, are two; so is a remote
  // magpie's pool of the same name
  w = bal([seat("a", "100 credits"), seat("b", "100 credits"), seat("c", "100 credits", { creditsPool: "c" }), seat("d", "100 credits", { creditsPool: "c" })]);
  assert.deepEqual([w.balance, w.seats, w.one], [200, 4, false]);
  assert.equal(bal([seat("a", "100 credits"), seat("a", "100 credits", { from: "mini" })]).balance, 200);
  // no pool said: added up as before
  w = bal([seat("a", "100 credits", { creditsPool: undefined }), seat("b", "100 credits", { creditsPool: undefined })]);
  assert.deepEqual([w.balance, w.seats], [200, undefined]);
});

test("agy's accounts: one never asked is not a failed reading, and a reading kept past its window is not what is left", () => {
  const DAY = 24 * H;
  const agy = (user, ago, five, week) => acct(user, [{ name: "Claude & GPT · 5 hours", used: 0, ...five }, { name: "Claude & GPT · 7 days", used: 0, ...week }],
    { provider: "agy-cli", asOf: iso(now - ago) });
  const never = (user) => acct(user, [], { provider: "agy-cli", plan: "Starter", error: "not read yet: magpie reads allowances only when you ask (for agy-cli, refresh the account)" });
  const r = merge([agy("a", 15 * DAY), agy("b", 15 * DAY), agy("c", 2 * DAY, {}, { used: 40, resetsAt: iso(now + DAY) }), agy("d", 3 * DAY), never("e"), never("f"),
    acct("g", [], { provider: "agy-cli", error: "401 Unauthorized" })], now);
  assert.deepEqual([r.accounts, r.unknown, r.unread], [4, 1, 2]);
  assert.deepEqual(by(r, "Claude & GPT · 5 hours"), [], "no account's 5 hours read within 5 hours: nothing is said of them");
  const [week] = by(r, "Claude & GPT · 7 days");
  assert.deepEqual([week.used, week.accounts, week.unknown], [20, 2, 2], "the two read this week, the two older left out");
  // kept for less than it runs, or read just now, it stands
  assert.equal(by(merge([agy("a", 2 * H), agy("b", 4 * H)], now), "Claude & GPT · 5 hours")[0].accounts, 2);
  assert.equal(by(merge(["a", "b"].map((u) => acct(u, [{ name: "5 hours", used: 0 }])), now), "5 hours")[0].accounts, 2);
  // a name with no length says nothing of how old is too old
  assert.equal(by(merge(["a", "b"].map((u) => acct(u, [{ name: "Promo", used: 10 }], { asOf: iso(now - 90 * DAY) })), now), "Promo")[0].accounts, 2);
});
