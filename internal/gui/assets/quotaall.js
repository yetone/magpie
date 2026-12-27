// A provider's accounts together (CryptoSarom on X: how much of a model is
// left matters more than which account it is on). app.js imports this once
// some provider has two accounts (quotaAllJS), and the Routing page once a
// group's row says what its accounts have left, so it weighs nothing on
// the core.
//
// mergeQuotas: one provider's accounts as one figure a window. Only what
// reads alike is put together: a counted window (WorkBuddy's credits) adds
// its amounts and limits, a wallet its balances, each in one unit; a window
// said only as a share is averaged, and only over accounts on one plan,
// whose windows are the same size, so the mean is the share of their
// allowance together. A share is never added to a count. An account whose
// reading failed is not 0 but unknown: it is left out and counted as that;
// so is a window an earlier reading (asOf) stands in for whose reset has
// passed. A window only the vendor's text says has nothing to add up and is
// left out. A window the account can't spend, held by another used up that
// starts again after it (heldBy: 0% of 7 days left, 100% of 5 hours), has
// nothing left to count: it adds its whole as used (#4791). Unlimited only where every account read says so, and one
// account's window alone is that account's, already below: only what two
// or more have goes together (a Plus and a Pro account have no 5 hours in
// common). With accounts on several plans each plan's share is a row of
// its own, named with its plan, never added to another's (a Max is 5x or
// 20x a Pro); a window two of one plan have brings every other plan's
// of it along, one account's too, so the strip never says a window for
// some plans while leaving out another that has it (HuanCheng Bai on
// Discord: "All 3 accounts · 5 hours · pro 100% used" read as all of
// them used up, while the Max's 5 hours had 78% left). The windows keep their family and pool, so familyWindows folds
// them as an account's. A window an account serves none of the models of,
// which the Overview and the tray panel leave out (withoutModelsOff), is
// that account's in common all the same (Axel Burks on Discord: five
// accounts' week, four of them set off its models): it adds nothing, and
// the one account still serving it is the window's figure, off saying how
// many more have it. accounts: those with a reading; unknown: those
// without. A counted window or a wallet also adds up what its accounts
// lose within a week, as magpie calls soon (expiresIn), apart from the
// reset (runsOut, 煮酒 on Discord): runsOut, and runsOutAt the first of
// them. Each account says only its soonest batch (runsOutAt), so that is
// the least of it. A window of some models only (forModels) that other
// accounts of its plans serve those models without reporting is the
// figure of those that report it, and says how many have no data for it
// (without, which see): they are left out, never counted as none left or
// as full (#10123). So is an account whose reading told nothing at all,
// in each window's: read, so none of the unknown (BKDL888 on X). One window the vendor's card names two ways, a
// refusal on some accounts and an estimate on others, is one (sameWindow).
//
// quotaAll: the strip of them under a Usage card's or the tray panel's
// head: "All 3 accounts", each window's figure and a thin bar, and how many
// couldn't be read. An account turned off or paused (off) is left out, and
// the head then says "2 accounts in use". Nothing when fewer than two
// accounts read, or nothing of theirs adds up. Cut to max rows (the tray
// panel's three), each plan keeps its first. No account is named in it
// (Hide accounts). A click on it, or its chevron, folds the accounts under it away (justfreefall on X),
// remembered by provider for the window and the panel alike
// (magpie.usageAllFolded): quotaAllFolded says whether a provider's are.
const WEEK = 7 * 864e5;
// windowSpan: how long a window runs by its name ("5 hours", "Gemini · 7
// days", "Weekly"), in ms; 0 when the name doesn't say
function windowSpan(name) {
  const m = /(?:^|\s)(?:(\d+)\s*)?(hour|day|week)(?:s|ly)?$/i.exec(name || "");
  return m ? (m[1] || 1) * { hour: 36e5, day: 864e5, week: WEEK }[m[2].toLowerCase()] : 0;
}
const ONE_BALANCE = /^([^\d-]*)(-?\d[\d,]*(?:\.\d+)?)(\D*)$/;
function mergeQuotas(subs, now = Date.now()) {
  // the keys of one account are one here too, its balance counted once
  subs = globalThis.sharedBalances?.(subs) ?? subs;
  // an account with only windows it serves none of the models of has them
  // in common, off, and no figure (told); one with none at all is blank
  const told = (q) => q.windows?.length || q.balance, good = subs.filter((q) => !q.error);
  const named = sameWindow(good.filter((q) => told(q) || q.modelsOffWindows?.length));
  const read = named.filter(told), blank = good.filter((q) => !told(q) && !q.modelsOffWindows?.length);
  // not asked yet isn't a reading that failed: magpie reads agy's usage
  // only when the user refreshes the account (agy_asked.go)
  const unread = subs.filter((q) => /^not read yet: magpie reads allowances only when you ask/.test(q.error || "")).length;
  const unknown = subs.length - good.length - unread;
  const plans = new Set(read.map((q) => q.plan || ""));
  const by = new Map();
  // the window whatever its kind: who reports a figure of it (has)
  const idOf = (w) => JSON.stringify([w.name, w.family || "", w.pool || "", w.unit || ""]);
  const has = new Map();
  const entry = (q, w) => {
    if (w.text) return null;
    const kind = w.unlimited ? "u" : w.limit > 0 ? "c" : w.balance != null ? "b" : w.used != null ? "p:" + (q.plan || "") : "";
    if (!kind) return null;
    const k = JSON.stringify([w.name, w.family || "", w.pool || "", w.unit || "", kind]);
    let m = by.get(k);
    // g: the window whatever the plan, which its plans' rows share
    if (!m) by.set(k, (m = { w, kind, id: idOf(w), g: kind[0] === "p" ? JSON.stringify([w.name, w.family || "", w.pool || "", w.unit || "", "p"]) : k, plan: q.plan || "", plans: new Set(), models: new Set(), n: 0, off: 0, stale: 0, held: 0, amount: 0, limit: 0, balance: 0, used: 0, soon: null, out: 0, outAt: null }));
    m.plans.add(q.plan || "");
    // the models a window of some models only counts (forModels,
    // provider.WithModelScope)
    for (const x of w.forModels || []) m.models.add(String(x).toLowerCase());
    return m;
  };
  for (const q of named) {
    // an account with a figure of it: a text row says none
    for (const w of [...(q.windows || []), ...(q.modelsOffWindows || [])].filter((w) => !w.text)) {
      const k = idOf(w);
      if (!has.has(k)) has.set(k, new Set());
      has.get(k).add(q);
    }
    for (const w of q.modelsOffWindows || []) {
      const m = entry(q, w);
      if (m) m.off++;
    }
    for (const w of q.windows || []) {
      const m = entry(q, w);
      if (!m) continue;
      const { kind } = m;
      // a kept window that has reset since it was read (notReadSince) is
      // not known to be full: counted out, as stale (plugins#1923)
      // nor is one with no reset told, kept for longer than it runs: agy
      // tells none for a window nothing was spent of, so accounts last read
      // two weeks ago read "100% left" of their 5 hours
      const span = q.asOf && !w.resetsAt && kind[0] === "p" ? windowSpan(w.name) : 0;
      if (w.notReadSince || q.asOf && w.resetsAt && Date.parse(w.resetsAt) <= now || span && now - Date.parse(q.asOf) >= span) { m.stale++; continue; }
      m.n++;
      const held = w.heldBy && kind !== "u" && kind !== "b";
      if (held) m.held++;
      if (kind === "c") { m.amount += held ? w.limit : Math.max(0, w.amount || 0); m.limit += w.limit; }
      else if (kind === "b") m.balance += w.balance;
      else if (kind !== "u") m.used += held ? 100 : to100(w.used);
      const at = w.resetsAt && Date.parse(w.resetsAt);
      if (at > now && (m.soon == null || at < m.soon)) m.soon = at;
      const lost = (kind === "c" || kind === "b") && w.runsOut > 0 && w.runsOutAt && Date.parse(w.runsOutAt);
      if (lost > now && lost <= now + WEEK) {
        m.out += w.runsOut;
        if (m.outAt == null || lost < m.outAt) m.outAt = lost;
      }
    }
  }
  const windows = [];
  // what is left on the accounts besides their windows, added up: their
  // balances ("1,200 credits", "$12.50") of one unit, which no window
  // stands for (CryptoSarom on X: two MiniMax Code accounts' credits read
  // as one account's, the strip adding their windows and none of their
  // balances, the panel showing one account under it). A balance a window
  // of its card tells (withoutRepeat's repeats) counts all the same, so the
  // sum is every account's, not only those whose window says another
  // figure; one of them alone, or one every account's window tells
  // already, is none. Accounts whose balance is one workspace's credits
  // (creditsPool: ChatGPT Team seats) count it once, as last read: two
  // seats telling the workspace's 16,723.7 read 33,447.4. Keys that may be
  // of one account and can't be told (maybeShared, #4413) add up to nothing:
  // the sum might count the same money twice
  const bals = new Map();
  for (const q of read) {
    const s = q.balance || q.repeats, m = !q.balanceParts?.length && String(s || "").match(ONE_BALANCE);
    if (!m || /^\s*[kmb万亿]/i.test(m[3])) continue;
    const k = m[1] + "|" + m[3];
    if (!bals.has(k)) bals.set(k, { s, n: 0, total: 0, told: 0, pools: new Map() });
    const b = bals.get(k);
    b.n++;
    b.unsure ||= q.maybeShared;
    const amount = Number(m[2].replace(/,/g, ""));
    if (q.creditsPool) {
      const id = JSON.stringify([q.from || "", q.creditsPool]), at = Date.parse(q.readAt || q.asOf) || 0;
      const p = b.pools.get(id);
      if (!p) b.pools.set(id, { n: 1, at, amount });
      else {
        p.n++;
        if (at > p.at) Object.assign(p, { at, amount });
      }
    } else b.total += amount;
    if (!q.balance || globalThis.balanceRepeated?.(q)) b.told++;
  }
  // the windows two or more accounts of a plan have (or serve none of
  // its models); a plan's of the same window goes beside them even when
  // only one account has it, so no plan read is left out of a window the
  // strip shows (HuanCheng Bai on Discord: a Max's 5 hours with most of
  // it left went unsaid beside two Pros' used up)
  const shared = new Set([...by.values()].filter((m) => m.n >= 1 && m.n + m.off >= 2).map((m) => m.g));
  // without: how many accounts of a window's plans don't report it, when
  // it counts some models only (forModels) and they serve one of them. Such
  // a window can be there only while it holds the account or something was
  // spent of it: WorkBuddy AI's deepseek-v4.1-flash tokens are a card once
  // WorkBuddy refused the model or the ledger has a day's spending, Google
  // AI Studio's model a window while it cools down. Nothing says what the
  // others have left of it, so the figure is of the accounts that report
  // it, and the others are said as having no data for it: never counted
  // as none left, which took the row to 0% (ywxzm03 on X, #10123: "0%
  // left" over eight accounts while one still had 99,952,114 of
  // 100,000,000), nor as full. An account whose models are listed (models)
  // and serve none of its models is none of them. A blank account, its plan
  // often not told either, is one of any window's its plan can have.
  const without = (m) => {
    const holders = has.get(m.id), share = m.kind[0] === "p";
    const serves = (q) => !m.models.size || !q.models?.length || q.models.some((x) => m.models.has(String(x).toLowerCase()));
    return (m.models.size ? named.filter((q) => !holders.has(q) && (share ? (q.plan || "") === m.plan : m.plans.has(q.plan || "")) && serves(q)).length : 0)
      + blank.filter((q) => (!share || !q.plan || q.plan === m.plan) && serves(q)).length;
  };
  // each window's plans side by side, in the order first read
  const rows = new Map();
  for (const m of by.values()) {
    // one account's is already below, unless others have it and serve
    // none of its models, or another plan's of it is in the strip
    if (m.n < 1 || !shared.has(m.g)) continue;
    if (m.kind === "u" && m.n + m.off < named.length) continue;
    const { w } = m;
    const out = { name: w.name, family: w.family, pool: w.pool, unit: w.unit, accounts: m.n, unknown: m.stale, held: m.held, how: m.kind[0] };
    if (m.off) out.off = m.off;
    const lack = without(m);
    if (lack) out.without = lack;
    if (m.kind === "u") out.unlimited = true;
    else if (m.kind === "c") Object.assign(out, { amount: m.amount, limit: m.limit, used: (100 * m.amount) / m.limit });
    else if (m.kind === "b") out.balance = m.balance;
    else {
      out.used = Math.round((10 * m.used) / m.n) / 10;
      if (plans.size > 1) out.plan = m.plan;
    }
    if (m.soon) out.firstReset = new Date(m.soon).toISOString();
    if (m.out > 0) Object.assign(out, { runsOut: m.out, runsOutAt: new Date(m.outAt).toISOString() });
    if (!rows.has(m.g)) rows.set(m.g, []);
    rows.get(m.g).push(out);
  }
  for (const r of rows.values()) windows.push(...r);
  for (const [k, b] of bals) {
    if (b.n < 2 || b.told === b.n || b.unsure) continue;
    const pools = [...b.pools.values()], seats = pools.filter((p) => p.n > 1).reduce((n, p) => n + p.n, 0);
    const [pre, unit] = k.split("|"), total = Math.round(pools.reduce((n, p) => n + p.amount, b.total) * 100) / 100;
    // a word after the amount is its unit ("credits"); a sign before it,
    // money, written as the balances are ("$1,650.50")
    windows.push({ name: "Balance", balance: total, ...(pre.trim() ? { shown: balanceAmount({ balance: b.s }, total) } : { unit: unit.trim() }),
      accounts: b.n, unknown: 0, held: 0, how: "b", sum: true,
      // seats: how many of them tell a workspace's credits another tells
      // too; one: that is all of them, in one workspace, so nothing is added up
      ...(seats && { seats, one: pools.length === 1 && seats === b.n }) });
  }
  return { accounts: read.length, unknown, ...(unread && { unread }), windows };
}
// sameWindow: read with one window the vendor names two ways given one
// name. WorkBuddy AI's deepseek-v4.1-flash day is "deepseek-v4.1-flash
// tokens" on an account WorkBuddy refused it (100% used, no count) and
// "deepseek-v4.1-flash tokens (est.)" on one the ledger counts (ywxzm03
// on X, #10123): apart, the refused accounts' row read 0% left over the
// accounts and the estimate's account was one with no data for it. Windows
// are one when they count the same models (forModels), run as long
// (period) and are of one family and pool, and no account has two of
// them. A counted name is kept (the estimate's), and where shares and
// counts meet, each is its share (a count's amount of its limit), so the
// row is their mean as any share's is, never a refusal added to a count.
// The cards are copies; read itself is left as it is.
function sameWindow(read) {
  const keyOf = (w) => w.text || !(w.period > 0) || !w.forModels?.length ? ""
    : JSON.stringify([[...new Set(w.forModels.map((x) => String(x).toLowerCase()))].sort(), w.family || "", w.pool || "", w.period]);
  const sets = new Map();
  for (const q of read) {
    for (const w of [...(q.windows || []), ...(q.modelsOffWindows || [])]) {
      const k = keyOf(w);
      if (!k) continue;
      if (!sets.has(k)) sets.set(k, { names: new Map(), of: new Map(), twice: false });
      const s = sets.get(k);
      if (!s.names.has(w.name)) s.names.set(w.name, false);
      if (w.limit > 0) s.names.set(w.name, true);
      if (s.of.has(q) && s.of.get(q) !== w.name) s.twice = true;
      s.of.set(q, w.name);
    }
  }
  const one = new Map();
  for (const [k, s] of sets) {
    if (s.names.size < 2 || s.twice) continue;
    const counts = [...s.names.values()];
    one.set(k, { name: [...s.names].find(([, c]) => c)?.[0] ?? [...s.names.keys()][0], share: counts.includes(true) && counts.includes(false) });
  }
  if (!one.size) return read;
  const as = (w) => {
    const o = one.get(keyOf(w));
    if (!o) return w;
    if (!o.share || !(w.limit > 0)) return { ...w, name: o.name };
    const { amount, limit, ...x } = w;
    return { ...x, name: o.name, used: w.used != null ? w.used : (100 * Math.max(0, amount || 0)) / limit };
  };
  return read.map((q) => ({ ...q, windows: q.windows?.map(as), modelsOffWindows: q.modelsOffWindows?.map(as) }));
}
// quotaAll: the strip (above)
function quotaAll(cards, cls = "", max = Infinity) {
  // an account turned off or paused (off, provider.WithAccountsOff) is
  // none of what is left: the strip is of the others (蛋仔 on Discord)
  const subs = cards.filter((q) => !q.off), offs = cards.length - subs.length;
  if (subs.length < 2) return null;
  const all = mergeQuotas(subs);
  if (all.accounts < 2 || !all.windows.length) return null;
  const box = el("div", "quota-all" + (cls ? " " + cls : ""));
  const lead = el("span", "quota-all-head", t(offs ? "{n} accounts in use" : "All {n} accounts", { n: subs.length }));
  lead.title = tipLines(t("These accounts' windows together: amounts of one unit are added up; a window said only as a share is the mean of the accounts on one plan, which have the same allowance. Each account is below."),
    offs && t("{n} turned off: left out", { n: offs }));
  const p = subs[0].provider, open = !quotaAllFolded(p);
  const fold = el("button", "quota-acct-fold quota-all-fold");
  fold.type = "button";
  fold.append(svg(CHEV, 11, 1.6));
  fold.setAttribute("aria-expanded", String(open));
  fold.title = t(open ? "Fold" : "Unfold");
  box.dataset.fold = p;
  box.append(lead, fold);
  box.onclick = () => {
    // text being selected in it is not a click on it
    if (String(getSelection()).trim() && box.contains(getSelection().anchorNode)) return;
    const had = document.activeElement === fold;
    setQuotaAllFolded(p, open);
    if (had) document.querySelector(`.quota-all[data-fold="${CSS.escape(p)}"] .quota-all-fold`)?.focus(NO_SCROLL);
    if (mode !== "panel") backToReader($("#view-usage"));
  };
  // the balances added up stay when the windows are cut to max (the
  // panel's three: an M Plan's 5 hours, week and credits), and so does
  // each plan's first row, the rest following in order: a plan with
  // room left is never cut away from beside one used up
  const ws = familyWindows(all.windows), sums = ws.filter((w) => w.sum), rows = ws.filter((w) => !w.sum);
  const room = Math.max(0, max - sums.length), kept = new Set(), planKept = new Set();
  for (const w of rows) if (w.plan != null && !planKept.has(w.plan) && kept.size < room) { planKept.add(w.plan); kept.add(w); }
  for (const w of rows) if (kept.size < room) kept.add(w);
  for (const w of [...rows.filter((w) => kept.has(w)), ...sums.slice(0, max)]) {
    const item = el("span", "quota-all-w");
    const name = winName(w) + (w.plan ? " · " + planName(w.plan) : "");
    item.append(el("span", "quota-all-name", name), el("span", "quota-all-n", quotaText(w)));
    if (!w.unlimited && !quotaNoShare(w)) {
      const bar = el("span", "quota-all-bar" + (to100(w.used) >= 90 ? " full" : ""));
      const fill = el("i");
      fill.style.width = quotaFill(w) + "%";
      bar.append(fill);
      item.append(bar);
    }
    if (w.runsOut) item.append(el("span", "quota-all-out", t("{n} expire within 7 days", { n: countFormat.format(w.runsOut) + (w.unit ? " " + t(w.unit) : "") })));
    item.title = tipLines(
      name + " · " + quotaText(w),
      w.one ? "" : w.accounts > 1 ? t(w.how === "p" ? "The mean of {n} accounts on one plan" : w.how === "u" ? "Unlimited on each of {n} accounts" : "Added up over {n} accounts", { n: w.accounts }) : t("One account's alone"),
      w.without && t("{n} more have no data for it: left out", { n: w.without }),
      w.seats && t("{n} accounts in a shared workspace: its credits are counted once", { n: w.seats }),
      w.off && t("{n} more serve none of its models: left out", { n: w.off }),
      w.unknown && t("{n} more read before it started again: left out", { n: w.unknown }),
      w.held && t("{n} of them can't spend theirs before a longer window used up starts again: counted as none left", { n: w.held }),
      w.firstReset && t("The first of them starts again {when}", { when: resetClock(new Date(w.firstReset)) }),
      w.runsOut && t("The first of them expires {when}", { when: resetClock(new Date(w.runsOutAt)) }),
      w.runsOut && t("Each account says only its soonest batch; later ones within the week aren't counted, so at least this much expires"),
      w.tiers && "\n" + tiersText(w));
    box.append(item);
  }
  if (all.unknown) {
    const u = el("span", "quota-all-unknown", t("{n} couldn't be read", { n: all.unknown }));
    u.title = t("An account whose reading failed isn't counted as empty or full: it is left out of these figures");
    box.append(u);
  }
  if (all.unread) {
    const u = el("span", "quota-all-unknown", t("{n} accounts not read yet", { n: all.unread }));
    u.title = t("magpie reads these accounts only when you refresh them; until then they are left out of these figures");
    box.append(u);
  }
  return box;
}
// read on first use: loading this file touches nothing of app.js's
let allFolded;
const allFolds = () => (allFolded ||= new Set(kept("usageAllFolded", [])));
globalThis.addEventListener?.("storage", (e) => { if (e.key === "magpie.usageAllFolded") { allFolded = null; renderQuotas(); } });
const quotaAllFolded = (p) => allFolds().has(p);
// setQuotaAllFolded: one provider's, or several's; true when any changed
function setQuotaAllFolded(p, fold) {
  const ps = [p].flat().filter((x) => fold !== allFolds().has(x));
  if (!ps.length) return false;
  for (const x of ps) if (fold) allFolded.add(x); else allFolded.delete(x);
  keep("usageAllFolded", [...allFolded]);
  renderQuotas();
  return true;
}
window.mergeQuotas = mergeQuotas;
window.quotaAllFolded = quotaAllFolded;
window.setQuotaAllFolded = setQuotaAllFolded;
window.quotaAll = quotaAll;
