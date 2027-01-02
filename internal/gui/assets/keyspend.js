// A key's spend cap (sparkling_lemur_62868 on Discord: a team's OpenAI
// key, with credits other services spend from too): how much magpie may
// spend on it, in USD at the Usage page's prices, a day, a month or in
// all. Past it the gateway passes the key over, as a usage cap holds an
// account (provider/key_spend.go). It may be typed in yuan like a key's
// balance (keybalance.js): the amount and a currency button beside the
// field, the cap held at the rate magpie last learned. app.js imports this
// when the provider editor draws a key's row (keySpend), so it weighs
// nothing on the core.
import "./logunread.js";
import "./capheld.js";
const spendMoney = (v, cny) => (v < 0 ? "-" : "") + (cny ? "¥" : "$") + Math.abs(v).toFixed(2);
const SPEND_PERIODS = { day: "a day", month: "a month", total: "in all" };
const spendClock = (r) => String(r.hour || 0).padStart(2, "0") + ":" + String(r.minute || 0).padStart(2, "0");
// in the cap's own zone; one this browser doesn't know (Intl throws) in its
// own, never a row that fails to draw
const spendNext = (sc) => {
  if (!sc?.reset) return "";
  const at = new Date(sc.reset), o = { dateStyle: "medium", timeStyle: "short" };
  try { return at.toLocaleString(intlLang(), sc.monthly?.zone ? { ...o, timeZone: sc.monthly.zone } : o); } catch { return at.toLocaleString(intlLang(), o); }
};
function keySpendPill(p, k) {
  const sc = k.spend, name = keyShown(k), cny = sc?.cny != null;
  const pill = el("button", "aspend" + (sc ? " set" : "") + (sc?.held ? " at-cap" : ""));
  pill.type = "button";
  // spent is USD at the Usage page's prices; a cap typed in yuan tells it in
  // yuan at the rate the cap was set at
  const v = sc && {
    spent: spendMoney(cny ? (sc.spent || 0) * (sc.rate || 0) : sc.spent || 0, cny),
    cap: spendMoney(cny ? sc.cny : sc.usd, cny),
  };
  pill.textContent = !sc ? t("No spend cap")
    : sc.unknown ? t(sc.period === "month" ? "{cap} a month · spend unknown" : sc.period === "total" ? "{cap} in all · spend unknown" : "{cap} a day · spend unknown", v)
    : t(sc.period === "month" ? "{spent} of {cap} this month" : sc.period === "total" ? "{spent} of {cap} in all" : "{spent} of {cap} today", v);
  const schedule = sc?.monthly ? "\n" + t("Renews on day {day} at {time} ({zone}). Next reset: {next}", {
    day: sc.monthly.day, time: spendClock(sc.monthly), zone: sc.monthly.zone || t("the magpie time zone"), next: spendNext(sc) || "…",
  }) : "";
  pill.title = sc ? t("Stops at {cap} {period}, counted at the prices the Usage page shows for the calls magpie sends on this key. Past it, magpie goes on to the provider's other keys and its fallbacks. Requests under way still finish, so it can go a little past the cap, and a model with no known price counts nothing. Click to change", { cap: v.cap, period: t(SPEND_PERIODS[sc.period] || "a day") }) + schedule
    : t("No spend cap: magpie sends this key requests whatever they cost. Click to set how much it may spend, a day, a month or in all; past it, magpie goes on to the provider's other keys and its fallbacks");
  pill.setAttribute("aria-haspopup", "menu");
  pill.setAttribute("aria-expanded", "false");
  // a bare number is in the currency the button beside the field shows: the
  // cap's own, else Settings' one, until the user picks the other there; a
  // sign typed in the field says its currency, and the button follows
  let unit = sc ? (cny ? "cny" : "usd") : currency === "cny" ? "cny" : "usd";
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
  const set = (n, per, monthly) => {
    const spend = n ? (unit === "cny" ? { cny: n, period: per } : { usd: n, period: per }) : null;
    if (spend && monthly) spend.monthly = monthly;
    const money = spendMoney(n, unit === "cny");
    accountAction("provider/keyspendcap", { id: p.id, account: k.id, spend },
      !n ? t("{who} has no spend cap", { who: name })
        : monthly ? t("{who} stops at {usd} each month, renewing on day {day} at {time} ({zone})", { who: name, usd: money, day: monthly.day, time: spendClock(monthly), zone: monthly.zone || t("the magpie time zone") })
          : t(per === "month" ? "{who} stops at {usd} a month" : per === "total" ? "{who} stops at {usd} in all" : "{who} stops at {usd} a day", { who: name, usd: money }));
  };
  // the amount typed in place, with the currency button beside it
  const type = (per) => {
    const at = pill.parentNode;
    pillNumber(pill, sc ? String(cny ? sc.cny : sc.usd) : "", "", "aspend-in", t(unit === "cny" ? "Spend cap, in CNY" : "Spend cap, in USD"), amount, t("A spend cap is an amount in USD or in yuan (¥) above 0, up to 1,000,000"), NaN,
      // pillNumber compares the amount alone, so own is NaN and the same
      // amount in another period or currency, or with a custom reset
      // dropped, is still saved
      (n) => sc != null && sc.period === per && !sc.monthly && unit === (cny ? "cny" : "usd") && n === (cny ? sc.cny : sc.usd) ? renderProviders() : set(n, per));
    const i = at?.querySelector(":scope > .aspend-in");
    if (!i) return;
    const cur = el("button", "aspend-cur"), save = i.onblur;
    cur.type = "button";
    cur.setAttribute("aria-haspopup", "menu");
    cur.setAttribute("aria-expanded", "false");
    let picking = false;
    const show = () => {
      cur.replaceChildren(unit.toUpperCase(), svg(CHEV, 12, 1.6));
      cur.setAttribute("aria-label", t("Currency"));
      i.setAttribute("aria-label", t(unit === "cny" ? "Spend cap, in CNY" : "Spend cap, in USD"));
    };
    i.oninput = () => { if (amount(i.value) != null) show(); };
    // the field saves as it is left, but not for its currency's menu
    i.onblur = (e) => { if (!picking && e.relatedTarget !== cur) save(); };
    cur.onblur = (e) => { if (!picking && e.relatedTarget !== i) save(); };
    cur.onmousedown = (e) => e.preventDefault();
    cur.onkeydown = (e) => e.stopPropagation();
    cur.onclick = (e) => {
      e.stopPropagation();
      if (cur.classList.contains("open")) return closeProtoMenu();
      picking = true;
      openProtoMenu(cur, CURRENCIES.filter(([v]) => v === "usd" || v === "cny").map(([v, name]) => ({ v, name, literalName: true, note: "" })), unit, (v) => {
        unit = v;
        i.value = i.value.trim().replace(/^(\$|¥|￥|cny|rmb|usd)\s*|\s*(元|cny|rmb|yuan|usd)$/gi, "");
        show();
      }, "Currency", "sess-menu");
      protoMenu.done = () => { picking = false; i.focus(NO_SCROLL); };
    };
    show();
    i.after(cur);
  };
  const monthlyReset = () => {
    const head = t("Custom monthly reset"), own = sc?.monthly;
    const box = el("div", "pop abal-form spend-reset-form");
    box.setAttribute("role", "dialog");
    box.setAttribute("aria-label", head);
    const value = el("input", "abal-f-n"), day = el("input", "abal-f-d"), clock = el("input", "abal-f-d spend-reset-clock"),
      zone = el("input", "abal-f-d spend-reset-zone"), save = el("button", "text primary", t("Save"));
    value.type = "text";
    value.inputMode = "decimal";
    value.placeholder = "0.00";
    value.value = sc ? String(cny ? sc.cny : sc.usd) : "";
    day.type = "text";
    day.inputMode = "numeric";
    day.placeholder = "1–31";
    day.value = String(own?.day || 1);
    day.setAttribute("aria-label", t("Reset day of the month"));
    clock.type = "time";
    clock.value = own ? spendClock(own) : "00:00";
    clock.setAttribute("aria-label", t("Reset time"));
    zone.type = "text";
    zone.autocomplete = "off";
    zone.placeholder = "Asia/Shanghai";
    zone.value = own?.zone || Intl.DateTimeFormat().resolvedOptions().timeZone || "";
    zone.setAttribute("aria-label", t("Time zone"));
    const money = el("span", "abal-f-m"), cur = el("button", "aspend-cur");
    cur.type = "button";
    cur.setAttribute("aria-haspopup", "menu");
    cur.setAttribute("aria-expanded", "false");
    const show = () => {
      cur.replaceChildren(unit.toUpperCase(), svg(CHEV, 12, 1.6));
      cur.setAttribute("aria-label", t("Currency"));
      value.setAttribute("aria-label", t(unit === "cny" ? "Spend cap, in CNY" : "Spend cap, in USD"));
    };
    value.oninput = () => { if (amount(value.value) != null) show(); };
    cur.onmousedown = (e) => e.preventDefault();
    cur.onkeydown = (e) => e.stopPropagation();
    cur.onclick = (e) => {
      e.stopPropagation();
      if (cur.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(pill, CURRENCIES.filter(([v]) => v === "usd" || v === "cny").map(([v, name]) => ({ v, name, literalName: true, note: "" })), unit, (v) => {
        unit = v;
        value.value = value.value.trim().replace(/^(\$|¥|￥|cny|rmb|usd)\s*|\s*(元|cny|rmb|yuan|usd)$/gi, "");
        show();
      }, "Currency", "sess-menu");
      protoMenu.done = showForm;
    };
    show();
    money.append(value, cur);
    const field = (label, ...kids) => { const f = el("label", "abal-f"); f.append(el("span", "abal-f-l", label), ...kids); return f; };
    const bar = el("div", "abal-f-bar");
    bar.append(save);
    box.append(el("div", "abal-f-h", head), field(t("Amount"), money), field(t("Day"), day), field(t("Time"), clock),
      field(t("Time zone"), zone), el("p", "spend-reset-note", t("Days 29–31 use the month's last day. An empty time zone follows magpie's time zone")), bar);
    const validZone = (z) => {
      if (!z) return true;
      try { new Intl.DateTimeFormat("en", { timeZone: z }); return true; } catch { return false; }
    };
    const submit = () => {
      const n = amount(value.value), d = Number(day.value.trim()), clockPart = clock.value.match(/^([01]\d|2[0-3]):([0-5]\d)$/),
        z = zone.value.trim();
      value.toggleAttribute("aria-invalid", n == null);
      money.classList.toggle("bad", n == null);
      day.toggleAttribute("aria-invalid", !(Number.isInteger(d) && d >= 1 && d <= 31));
      clock.toggleAttribute("aria-invalid", !clockPart);
      zone.toggleAttribute("aria-invalid", !validZone(z));
      if (n == null) { status(t("A spend cap is an amount in USD or in yuan (¥) above 0, up to 1,000,000"), "err"); return value.focus(NO_SCROLL); }
      if (!(Number.isInteger(d) && d >= 1 && d <= 31)) { status(t("A reset day is a whole number from 1 to 31"), "err"); return day.focus(NO_SCROLL); }
      if (!clockPart) { status(t("The reset time is a 24-hour time"), "err"); return clock.focus(NO_SCROLL); }
      if (!validZone(z)) { status(t("The time zone is an IANA name such as Asia/Shanghai"), "err"); return zone.focus(NO_SCROLL); }
      closeProtoMenu();
      set(n, "month", { day: d, hour: Number(clockPart[1]), minute: Number(clockPart[2]), zone: z });
    };
    save.onclick = (e) => { e.stopPropagation(); submit(); };
    box.onclick = (e) => e.stopPropagation();
    const showForm = () => {
      document.body.append(box);
      placeMenu(box, pill);
      pill.classList.add("open");
      pill.setAttribute("aria-expanded", "true");
      holdMenu(box, pill, (e) => {
        if (e.key === "Enter" && box.contains(e.target) && e.target !== save) { e.preventDefault(); e.stopPropagation(); submit(); }
      }, (e) => { if (scrollCloses(box, e)) closeProtoMenu(); });
      value.focus(NO_SCROLL);
    };
    showForm();
  };
  pill.onclick = (e) => {
    e.stopPropagation();
    if (pill.classList.contains("open")) return closeProtoMenu();
    const opts = [
      { v: "off", name: "No spend cap", note: "Spend as much as the key has" },
      { v: "day", name: "Per day…", note: "Counts again each day" },
      { v: "month", name: "Per month…", note: "Counts again each month" },
      { v: "monthly-reset", name: "Per month with a custom reset…", note: "Choose the day, time and time zone" },
      { v: "total", name: "In all…", note: "Counted from when it is set" },
    ];
    openProtoMenu(pill, opts, sc?.monthly ? "monthly-reset" : sc?.period || "off", (per) => {
      if (per === "off") return sc && set(0);
      if (per === "monthly-reset") return monthlyReset();
      type(per);
    }, "Spend cap", "sess-menu");
  };
  return pill;
}
// keySpendLine: a key held at its spend cap, on a line under its row
function keySpendLine(k) {
  const sc = k.spend;
  if (!sc?.held && !sc?.monthly) return null;
  const next = spendNext(sc), zone = sc.monthly?.zone || t("the magpie time zone");
  const s = el("span", "key-rest" + (sc.held ? "" : " key-spend-next"),
    sc.unknown ? t("Held until magpie's usage can be read") : sc.held ? (sc.reset ? t("At its spend cap · back {in}", { in: untilText(new Date(sc.reset)) }) : t("At its spend cap · until it is raised"))
      : t("Next reset {when} ({zone})", { when: next, zone }));
  s.title = (sc.unknown ? t("magpie's usage can't be read right now, so the key is held rather than spend past its cap") : sc.held ? t("This key has spent its cap, so the gateway passes it over and tries the next key or a fallback. With none, requests are refused with a spend-cap error") : "")
    + (sc.unreadFile ? "\n" + logUnreadTip(sc.unreadFile) : "")
    + (sc.monthly ? "\n" + t("Renews on day {day} at {time} ({zone}). Next reset: {next}", { day: sc.monthly.day, time: spendClock(sc.monthly), zone, next: next || "…" }) : "")
    + (sc.reset ? "\n" + resetTip(new Date(sc.reset)) : "");
  const line = el("div", "key-rest-line key-spend-line");
  line.append(s);
  return line;
}

// A key's plan allowance from Usage/Routing's shared quotas array (OpenCode Go,
// GLM Coding Plan, Kimi Code, MiniMax, etc., #10768): drawn with the same
// accountQuota() meters, per-window cap picker, and refresh button that Codex
// and Claude account rows use.
const keyQuotaWatched = new WeakSet();
function keyQuotaCard(p, k) {
  if (featuresOff.has("usage") || !Array.isArray(quotas)) return null;
  const mine = quotas.filter((q) => !q.from && q.provider === p.id && (!q.kind || q.kind === "plan")
    && (q.windows?.length || (k.usageCap && q.error && !q.balance && !q.balanceParts?.length)));
  if (!mine.length) return null;
  const pick = (list) => list.find((q) => q.windows?.length) || list[0] || null;
  const byKey = mine.filter((q) => q.key === k.id);
  if (byKey.length) return pick(byKey);
  const shown = keyShown(k);
  const byUser = mine.filter((q) => !q.key && q.user && q.user === shown);
  if (byUser.length && (p.keyList || []).filter((x) => keyShown(x) === shown).length === 1) return pick(byUser);
  const unnamed = mine.filter((q) => !q.key && !q.user);
  if (unnamed.length && (p.keyList?.length === 1 || (k.on && (p.keyList || []).filter((x) => x.on).length === 1))) return pick(unnamed);
  return null;
}
function keyQuotaNorm(card, usageCap) {
  if (!usageCap || !card?.windows?.length || !card.windows.some((w) => w.capped == null && w.capId == null)) return card;
  return {
    ...card,
    windows: card.windows.map((w) => {
      if (w.capped != null || w.capId != null) return w;
      const capped = !w.aside && !w.unlimited;
      const ownCap = !!(w.aside && !w.unlimited && !w.text);
      const capId = (capped || ownCap) && w.name ? String(w.name).trim().toLowerCase() : "";
      return { ...w, capped: capped || ownCap, ownCap, capId };
    }),
  };
}
function keyQuotaRefreshTarget(p, k, card) {
  const active = (p.keyList || []).filter((x) => x.on).length;
  if (card) {
    if (card.key) return { provider: card.provider, user: active > 1 ? keyShown(k) : "" };
    return { provider: card.provider, user: card.user || "" };
  }
  return { provider: p.id, user: active > 1 ? keyShown(k) : "" };
}
function keyQuotaPaint(row, p, k) {
  if (featuresOff.has("usage")) {
    row.querySelector(":scope > .quota-refresh")?.remove();
    row.querySelector(":scope > .aq")?.remove();
    row.classList.remove("with-aq");
    return false;
  }
  const loading = quotas === null && !!quotasLoading;
  if (loading && !keyQuotaWatched.has(quotasLoading)) {
    keyQuotaWatched.add(quotasLoading);
    quotasLoading.then(() => globalThis.markKeyQuotas?.(), () => {});
  }
  const card = keyQuotaCard(p, k);
  const canRefresh = !p.off && k.on && (card || (k.usageCap && Array.isArray(quotas)));
  const oldBtn = row.querySelector(":scope > .quota-refresh");
  if (canRefresh) {
    const target = keyQuotaRefreshTarget(p, k, card), key = usageAcctKey(target);
    if (!oldBtn || oldBtn.dataset.key !== key) {
      oldBtn?.remove();
      const b = quotaRefresh(target, () => {
        if (card?.key && Array.isArray(quotas)) {
          quotas = quotas.filter((x) => !(x.provider === p.id && x.key === k.id && usageAcctKey(x) !== key));
        }
        globalThis.markKeyQuotas?.();
      });
      b.classList.remove("reading");
      b.title = t("Read this card again");
      const anchor = row.querySelector(":scope > .key-edit") || row.querySelector(":scope > .copy") || row.querySelector(":scope > .n");
      anchor ? anchor.after(b) : row.prepend(b);
    }
  } else {
    oldBtn?.remove();
  }
  const hasMeters = !!(card && !card.error && card.windows?.length);
  if (row.querySelector(":scope > .aq .aq-set.open")) return hasMeters;
  row.querySelector(":scope > .aq")?.remove();
  if (loading && k.usageCap && k.on && !p.off) {
    const aq = accountQuota(null, k.id);
    const acts = row.querySelector(":scope > .key-acts");
    acts ? acts.after(aq) : row.append(aq);
    row.classList.add("with-aq");
    return false;
  }
  if (!card) {
    row.classList.remove("with-aq");
    return false;
  }
  const norm = keyQuotaNorm(card, k.usageCap);
  const aq = accountQuota({ [k.id]: norm }, k.id,
    k.usageCap ? (w) => windowCapOf(p, k.id, w) : () => 0,
    k.usageCap ? (m, w) => windowCapMeter(m, p, k.id, w) : null, p.id);
  if (card.until && !card.error) aq.append(Object.assign(planSpan({ until: card.until }), { className: "aq-until" }));
  const acts = row.querySelector(":scope > .key-acts");
  acts ? acts.after(aq) : row.append(aq);
  row.classList.add("with-aq");
  return hasMeters;
}
window.markKeyQuotas = function () {
  for (const list of document.querySelectorAll(".editor .accts.keys[data-provider]")) {
    const p = provById(list.dataset.provider);
    if (!p) continue;
    for (const row of list.querySelectorAll(":scope > .acc[data-account-id], .keys-rows > .acc[data-account-id]")) {
      const k = keyOf(p, row.dataset.accountId);
      if (!k) continue;
      const hasMeters = keyQuotaPaint(row, p, k);
      const cap = k.usageCap && row.querySelector(":scope > .acap");
      if (cap) cap.title = accountCapPill(p, k.id, accountCapOf(p, k.id), "", !hasMeters).title;
    }
  }
};

// keySpendFill puts key k's spend cap pill in its row, before the gap, and
// its held line under the row's other lines
window.keySpendFill = function (row, p, k) {
  // and its typed balance, in keybalance.js, for a provider that takes one
  if (window.keyBalanceFill) keyBalanceFill(row, p, k);
  else if (p.takesOwnBalance) import("./keybalance.js").then(() => keyBalanceFill(row, p, k), () => {});
  row.querySelector(":scope > .aspend")?.remove();
  row.querySelector(":scope > .acap")?.remove();
  row.querySelector(":scope > .key-cap-line")?.remove();
  row.querySelector(":scope > .key-spend-line")?.remove();
  row.querySelectorAll(":scope > .key-model-rest").forEach((x) => x.remove());
  const hasMeters = keyQuotaPaint(row, p, k);
  const pill = keySpendPill(p, k), gap = row.querySelector(":scope > .grow");
  gap ? gap.before(pill) : row.append(pill);
  const afterMain = () => row.querySelector(":scope > .key-rest-line") || row.querySelector(":scope > .aq") || row.querySelector(":scope > .key-acts");
  // a key whose usage windows magpie reads takes the usage cap an account
  // does (@wanggenjidev on X): the same pill, the same note when held
  if (k.usageCap) {
    const cp = accountCapPill(p, k.id, accountCapOf(p, k.id), "", !hasMeters);
    pill.before(cp);
    if (k.capHeld) {
      const h = k.capHeld, back = h.back ? Date.parse(h.back) : 0;
      // the cap holds its paid models alone: OpenCode Go's free ones,
      // which no window counts, still go to it (xzhih on X, #7773)
      // or the models chosen for it alone (h.stops, qzcn2 on X), or a
      // window's own (h.some: OpenRouter's free models, #12243)
      const several = p.keyList?.filter((x) => x.on).length > 1;
      const n = h.stops ? capHeldNote({ pace: h.pace, name: winWord(h.window || ""), used: h.used, cap: h.cap, back, some: h.stops, stops: h.stops }, h.cap, several, "", 0, p)
        : h.some ? capHeldNote({ pace: h.pace, name: winWord(h.some), used: h.used, cap: h.cap, back, some: [winWord(h.some)] }, h.cap, several, "")
        : h.pace ? capHeldNote({ pace: 1, name: winWord(h.window), used: h.used, cap: h.cap, back, all: !h.free?.length, some: [t("Paid models")] }, h.cap, several, "")
        : h.free?.length ? el("span", "using acap-held", back ? t("Paid models at its cap · back {in}", { in: untilText(back) }) : t("Paid models at its cap"))
        : capHeldNote({ used: h.used, cap: h.cap, back, all: true, some: [] }, h.cap, several, "");
      if (h.free?.length && !h.pace) n.title = t("A usage window is at {n}%, past this key's {cap}% cap, so magpie sends its paid models' requests to the next key or a fallback until it renews. Its free models still use this key: {models}", { n: Math.round(h.used), cap: h.cap, models: h.free.join(", ") });
      const cl = el("div", "key-rest-line key-cap-line");
      cl.append(n);
      const at = afterMain();
      at ? at.after(cl) : row.append(cl);
      if (!h.free?.length && !h.stops && !h.some) row.classList.add("resting");
    }
  }
  const line = keySpendLine(k);
  if (line) {
    const at = afterMain();
    at ? at.after(line) : row.append(line);
    if (k.spend?.held) row.classList.add("resting");
  }
  // its models' own rests and notices, the key serving its others: no
  // dimmed row (xzhih on X, #7773)
  const rs = (k.rests || []).filter(restShown);
  if (!rs.length) return;
  const lines = rs.map((r) => {
    const l = restLineOf(r, r.model, t("Until then {model} goes to the next key or a fallback; this key's other models are used as before", { model: r.model }), r.model + " · " + keyShown(k), () => { k.rests = k.rests.filter((x) => x !== r); });
    l.classList.add("key-model-rest");
    return l;
  });
  const ls = row.querySelectorAll(":scope > .key-rest-line"), at = ls[ls.length - 1] || row.querySelector(":scope > .aq") || row.querySelector(":scope > .key-acts");
  at ? at.after(...lines) : row.append(...lines);
};
