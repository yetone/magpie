// Settings' rows of the menu bar: what shows beside magpie's icon, how often
// it is read, its windows, logos and cost, and Windows' Tray icon number.
// app.js imports this when Settings draws its usage prefs in the app
// (renderTrayUsage), so it weighs nothing on the core.

const TRAY_EVERY = [1, 3, 5, 10, 30];
// the totals the menu bar can show beside the allowances (gui.trayTotal)
const TRAY_TOTALS = [["usage:today", "Tokens and cost today"], ["usage:7d", "Tokens and cost, last 7 days"]];

// the menu bar's menu waiting on the allowances: the pill drawn last opens
// it, with what that drawing keeps. Opened at the pill a redraw took away
// (another setting saved meanwhile), it came up in the window's corner and
// saved the other setting back as it was.
let trayUsageLoading = null;
window.drawTrayUsage = function drawTrayUsage(s, keep) {
  const mac = document.body.classList.contains("mac");
  $("#trayUsageSub").textContent = mac ? t("Show your subscriptions' allowances, or the tokens and cost of today or the last 7 days, beside magpie's icon in the menu bar, side by side, refreshed every few minutes")
    : t("Show your subscriptions' allowances, or the tokens and cost of today or the last 7 days, when pointing at magpie's tray icon, refreshed every few minutes");
  let ids = s.trayUsages || (s.trayUsage ? [s.trayUsage] : []);
  // its menu open on the pill drawn before: that pill stays, told what is
  // saved now, so the ticks go on in the same menu
  const held = protoMenu?.anchor.parentNode === $("#trayUsagePick") ? protoMenu.anchor : null;
  held?.trayAgain(ids, keep);
  const pill = held || el("button", "proto pick");
  pill.type = "button";
  const paint = () => {
    pill.classList.toggle("set", !!ids.length);
    const card = (quotas || []).find((q) => trayCardID(q) === ids[0] || q.provider + IN_USE === ids[0]);
    const total = TRAY_TOTALS.find(([v]) => v === ids[0]);
    pill.replaceChildren(el("span", "", !ids.length ? t("Off")
      : ids.length > 1 ? ids.some((id) => /^(usage|spend):/.test(id)) ? t("{n} shown", { n: ids.length }) : t("{n} subscriptions", { n: ids.length })
      : total ? t(total[1]) : card ? card.name : window.spendCaps?.find((c) => c.id === ids[0])?.name || ids[0].replace("spend:", "").split("|")[0]), svg(CHEV, 11, 1.6));
  };
  paint();
  if (ids.length === 1 && !quotas) loadQuotas().then(paint);
  const open = () => {
    pill.classList.remove("busy");
    paint();
    if (!pill.isConnected) return;
    // its rows: the subscriptions, the spend caps and budgets, and magpie's
    // own totals
    trayUsageOpts(ids).then((opts) => pill.isConnected && !pill.classList.contains("open") && openProtoMenu(pill, opts, ids, (trayUsages) => {
      savePrefs({ ...keep, trayUsages });
      drawTrayUsage({ ...s, trayUsages }, keep);
    }, "Shown beside the icon", "", "left", true), statusErr);
  };
  if (!held) pill.trayAgain = (now, k) => { ids = now; keep = k; paint(); };
  if (!held) pill.onclick = async (e) => {
    e.stopPropagation();
    if (pill.classList.contains("open")) return closeProtoMenu();
    if (quotas) return open();
    const loading = trayUsageLoading = { open };
    pill.classList.add("busy");
    await loadQuotas();
    if (trayUsageLoading !== loading) return;
    trayUsageLoading = null;
    loading.open();
  };
  if (trayUsageLoading) { trayUsageLoading.open = open; pill.classList.add("busy"); }
  if (!held) $("#trayUsagePick").replaceChildren(pill);
  // how often it is asked for again, and whether it reads as used or left —
  // the Usage page's choice too (#122); none when allowances are read only
  // when asked and no total is shown: the cards then keep the last reading
  $("#trayEveryRow").hidden = !ids.length || s.quotaReads === "asked" && !ids.some((id) => /^(usage|spend):/.test(id));
  $("#trayEverySegs").replaceChildren(segs(TRAY_EVERY.map((m) => [m, t("{n} min", { n: m })]), s.trayUsageEvery || 3,
    (trayUsageEvery) => savePrefs({ ...keep, trayUsageEvery })));
  // only the Mac's menu bar draws the cards, with their logos or without
  $("#trayLogosRow").hidden = !ids.length || !mac;
  $("#trayLogosSegs").replaceChildren(segsOO(!s.trayNoLogos, (on) => savePrefs({ ...keep, trayNoLogos: !on })));
  // and beside magpie's icon or alone
  $("#trayBirdRow").hidden = !ids.length || !mac;
  $("#trayBirdSegs").replaceChildren(segsOO(!s.trayNoBird, (on) => savePrefs({ ...keep, trayNoBird: !on })));
  // and each window's Pace number beside its figure (fflake33), off unless
  // asked for, as it widens every card; not where the tray shows no text
  $("#trayPaceRow").hidden = !ids.length || document.documentElement.classList.contains("win");
  $("#trayPaceSegs").replaceChildren(segsOO(s.trayPace, (on) => savePrefs({ ...keep, trayPace: on })));
  // a card's windows, Windows' figure and Claude's logo, each gone with no card
  trayWindowsRow(s, keep, ids, mac);
  // and the cost beside magpie's own totals, in their cards and the
  // tooltip, which every OS shows with or without cards (BussanQ)
  $("#trayCostSegs").replaceChildren(segsOO(!s.trayNoCost, (on) => savePrefs({ ...keep, trayNoCost: !on })));
};

// which of a subscription's windows its menu bar card shows, by kind
// (settings.TrayWindows, StrikingRaw on X): a pill each for those ticked
// with two or more, every window unless some are picked. A window the card shows only when picked
// (trayExtra: money aside, one model's, Cursor's Grok Bot, CrazyJal on X)
// is offered too; its usual windows ticked alone are no pick at all.
window.trayWindowsRow = function trayWindowsRow(s, keep, ids, mac) {
  // a menu bar is the Mac's: Windows and Linux call it the tray
  if (!mac) for (const e of document.querySelectorAll("#setPage-usage [data-t]")) {
    const w = TRAY_WORDS[e.dataset.en];
    if (w) { e.dataset.en = w; e.textContent = t(w); }
  }
  // Windows' tray shows no text: the first card's figure is its icon, or
  // the bird (Benjaminliang_1 on X)
  $("#trayNumberRow").hidden = !ids.length || !document.documentElement.classList.contains("win");
  $("#trayNumberSegs").replaceChildren(segs([["off", t("Off")], ["on", t("On")]], s.trayNoNumber ? "off" : "on",
    (v) => savePrefs({ ...keep, trayNoNumber: v === "off" })));
  trayClaudeRow(s, keep, ids, mac);
  const pick = s.trayWindows || {}, box = $("#trayWindowsPick"), subs = [];
  for (const pid of new Set(ids.filter((id) => trayVendor(id)).map((id) => id.split("|")[0]))) {
    const ws = [], q = (quotas || []).find((q) => q.provider === pid);
    // a pool's window is named with its pool, as the menu bar names it
    // (gui.trayShared): Antigravity's two pools each have a 7 days and a
    // 5 hours (Goodwu on Discord)
    for (const w of q?.windows || []) if (w.trayKind && !ws.some((x) => x.v === w.trayKind))
      ws.push({ v: w.trayKind, raw: w.name, name: w.pool && !w.family ? w.pool + " · " + t(w.name) : w.name, literalName: !!w.pool && !w.family, note: "", extra: !!w.trayExtra });
    // those the card shows unpicked first, as trayChoices orders them
    ws.sort((a, b) => a.extra - b.extra);
    if (ws.length > 1) subs.push([pid, q.name, ws]);
  }
  // Windows' tray icon draws the first one's figure (traynumber.go), so
  // which window it is matters there too
  $("#trayWindowsRow").hidden = !subs.length;
  if ((!quotas || quotasKept) && ids.some((id) => trayVendor(id))) loadQuotas().then(() => box.isConnected && trayWindowsRow(s, keep, ids, mac));
  box.replaceChildren(...subs.map(([pid, name, ws]) => {
    // a pick saved by name while the window's span wasn't told
    // ("name:month") is that window's kind now (gui.trayKindsNow, #8594)
    const kindNow = (k) => ws.some((w) => w.v === k) ? k : ws.find((w) => k === "name:" + String(w.raw).trim().toLowerCase())?.v;
    const on = (pick[pid] || []).map(kindNow).filter(Boolean), b = el("button", "proto pick" + (on.length ? " set" : ""));
    b.type = "button";
    b.append(el("span", "", name + " · " + (on.length ? on.map((k) => { const w = ws.find((w) => w.v === k); return w.literalName ? w.name : t(w.name); }).join(" · ") : t("All windows"))), svg(CHEV, 11, 1.6));
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(b, [{ v: "", name: "All windows", note: "" }, ...ws], on, (v) => {
        const next = { ...pick };
        const usual = ws.filter((w) => !w.extra);
        if (v.length && !(v.length === usual.length && usual.every((w) => v.includes(w.v)))) next[pid] = v; else delete next[pid];
        savePrefs({ ...keep, trayWindows: next });
      }, mac ? "Shown in the menu bar" : "Shown in the tray");
    };
    return b;
  }));
};

// trayVendor: a menu bar pick a vendor is asked for, not one of magpie's
// own totals ("usage:") or a spend cap or budget ("spend:", spendcaps.go)
const trayVendor = (id) => !/^(usage|spend):/.test(id);

// trayUsageOpts are Settings' menu bar picks: the Usage page's cards
// (keyCards, #1658), one row an id, not one whose windows are all text,
// with no figure to draw (LuckymanJC); the spend caps and budgets set
// (spendcaps.js, Goodwu on Discord); magpie's own totals; and one ticked
// that isn't there now, to be unticked
window.trayUsageOpts = async function trayUsageOpts(ids) {
  const cards = keyCards((quotas || []).filter((q) => !q.error && (q.windows?.some((w) => !w.text) || q.balance)))
    .filter((q, i, all) => all.findIndex((c) => trayCardID(c) === trayCardID(q)) === i);
  const opts = [{ v: "", name: "Off", note: "" }];
  for (const q of cards) {
    // a subscription with several accounts: the one in use, whichever
    // it is now, before each by name
    if (q.user && !opts.some((o) => o.v === q.provider + IN_USE) && cards.filter((c) => c.provider === q.provider).length > 1)
      opts.push({ v: q.provider + IN_USE, name: q.name, note: "Account in use" });
    opts.push({ v: trayCardID(q), name: q.name, note: [planName(q.plan), ...new Set([quotaShown(q).text, q.alias, q.user])].filter(Boolean).join(" · ") });
  }
  await import("./spendcaps.js");
  await spendCapsLoad();
  for (const c of spendCaps || []) opts.push({ v: c.id, name: spendCapName(c), literalName: true, note: spendCapNote(c) });
  // magpie's own count of every agent's requests, as the Usage page's
  // Overview has it: tokens over cost (#1984)
  for (const [v, name] of TRAY_TOTALS) opts.push({ v, name, note: "Calls through magpie or not, as Usage › Requests counts them" });
  for (const id of ids) if (!opts.some((o) => o.v === id)) {
    const q = (quotas || []).find((q) => trayCardID(q) === id || q.provider + IN_USE === id);
    opts.push({ v: id, name: q?.name || id.replace(/^spend:/, "").split("|")[0], note: id.endsWith(IN_USE) ? "Account in use" : id.startsWith("spend:") ? "" : id.split("|")[1] || "" });
  }
  if (!cards.length && !spendCaps?.length) opts.push({ v: "\x00", name: "No subscriptions yet", note: "Sign in to one, or add a plan's key, and it shows on the Usage page" });
  return opts;
};

// the logos of Claude's cards (gui.trayClaudeLogos)
const TRAY_CLAUDE_LOGOS = ["claude-color", "claudecode-color"];

// Claude's cards in the Mac's menu bar with Claude's logo or Anthropic's
// A\ (settings.TrayAnthropicMark, qingnianxiaozhe on X): asked only where a
// ticked card is Claude's and the logos are shown. Until the cards are read,
// a Claude Code one goes by its id.
function trayClaudeRow(s, keep, ids, mac) {
  const claude = ids.some((id) => {
    const q = (quotas || []).find((q) => trayCardID(q) === id || q.provider + IN_USE === id);
    return q ? TRAY_CLAUDE_LOGOS.includes(q.icon) : id.split("|")[0] === "claude";
  });
  $("#trayClaudeRow").hidden = !mac || !!s.trayNoLogos || !claude;
  const opt = (logo, name) => {
    logo.setAttribute("role", "img");
    logo.setAttribute("aria-label", name);
    return logo;
  };
  $("#trayClaudeSegs").replaceChildren(segs([["claude", opt(icon("claude-color"), "Claude")], ["anthropic", opt(anthropicMark(), "Anthropic")]],
    s.trayAnthropicMark ? "anthropic" : "claude", (v) => savePrefs({ ...keep, trayAnthropicMark: v === "anthropic" })));
}

// Anthropic's A\ as the menu bar draws it (gui.trayAnthropicMark)
function anthropicMark() {
  const e = el("span", "ic anthropic-mark");
  e.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" fill-rule="evenodd" d="M0.6 20 6.84 4h3.6l6.24 16h-3.4l-1.4-3.6H5.4L4 20Zm6.05-6.8h3.98L8.64 8.1Z"/><path fill="currentColor" d="M12.84 4h3.4l6.24 16h-3.4Z"/></svg>';
  return e;
}

const TRAY_WORDS = {
  "Allowances in the menu bar": "Allowances in the tray",
  "Menu bar windows": "Tray windows",
  "Menu bar allowance reads": "Tray allowance reads",
  "Menu bar Claude logo": "Tray Claude logo",
  "Menu bar pace": "Tray pace",
  "Menu bar cost": "Tray cost",
  "Menu bar currency": "Tray currency",
  "What magpie's requests cost, beside their tokens in the menu bar and its tooltip; off, the tokens alone": "What magpie's requests cost, beside their tokens in the tray and its tooltip; off, the tokens alone",
  "How much of each window is used, or how much is left, on the Usage page, the panel and the menu bar": "How much of each window is used, or how much is left, on the Usage page, the panel and the tray",
  "When I ask: opening or refreshing the Usage page or the menu bar panel's allowances, a card's refresh, and magpie quota or accounts read them; routing, the menu bar and alerts go by the last reading till then. An account a vendor turns away for its quota is still read.": "When I ask: opening or refreshing the Usage page or the tray panel's allowances, a card's refresh, and magpie quota or accounts read them; routing, the tray and alerts go by the last reading till then. An account a vendor turns away for its quota is still read.",
};
