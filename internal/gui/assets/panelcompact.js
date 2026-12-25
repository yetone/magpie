// The tray panel's Allowances tab, account by account: app.js's
// renderPanelQuota loads this before it draws the tab, and draws each
// account with panelCard. Off, that is panelQuotaCard, the card in full;
// on (the foot's Minimal, Axel Burks on Discord), a card with the
// account's name and one line a window: its name and span, a meter with
// the window's time gone by on it, the share and when it starts again.
// The panel's alone: the Usage page has its own cards and table.

window.panelCompact = kept("panelCompact", false);

window.panelCard = (q, first) => (panelCompact ? compactCard(q, first) : panelQuotaCard(q, first));

// compactToggle is the foot's pill that turns it on and off, kept for the
// next time the panel opens. Like the rings' Used/Left, it names the way
// the cards are drawn now and its tip says what a click does (zyh6036 on
// X: grey or black text alone didn't say whether it was on)
window.compactToggle = () => {
  const b = el("button", "pq-more pq-compact", t(panelCompact ? "Minimal" : "Detailed"));
  b.type = "button";
  b.title = t(panelCompact ? "Show the details of each window" : "Show each window on one line");
  b.onclick = () => {
    panelCompact = !panelCompact;
    keep("panelCompact", panelCompact);
    renderPanelQuota();
    $("#panelQuota .pq-compact")?.focus(NO_SCROLL);
  };
  return b;
};

// a window's length said short ("5h", "7d"), from what magpie knows it
// runs (period, in seconds); "" when not known
function spanOf(s) {
  const h = s / 3600;
  return !(h > 0) ? "" : h < 24 ? Math.round(h) + "h" : h % 168 === 0 && h < 672 ? h / 168 + "w" : Math.round(h / 24) + "d";
}
const SPAN = /^(\d+)\s*(minute|hour|day|week|month)s?$/i;
const SPAN_SHORT = /^(\d+)\s*(m|min|h|hr|d|w|wk|mo)$/i;
const SPAN_WORD = { daily: "1d", day: "1d", today: "1d", weekly: "7d", week: "7d", "this week": "7d", monthly: "1mo", month: "1mo", "this month": "1mo" };
const SHORT = { m: "m", min: "m", h: "h", hr: "h", d: "d", w: "w", wk: "w", mo: "mo" };

// spanName: a part of a window's name that is its span, said short ("5h",
// "7d"), read before anything is translated: "1 day", "1d" and "Daily"
// are each "1d"; "" for any other part
function spanName(p) {
  p = String(p ?? "").trim();
  if (SPAN.test(p)) return shortWindow(p);
  const m = SPAN_SHORT.exec(p);
  return m ? m[1] + SHORT[m[2].toLowerCase()] : SPAN_WORD[p.toLowerCase()] || "";
}

// compactName: the window's own name, then its span once: "Opus · 7d" for
// "7 days · Opus", "5h", a pool's "Gemini · 5h", a model's window
// "Gemini 3 Flash · 5h", "gpt-5.6-sol · 1d" for "gpt-5.6-sol · Daily",
// "· 1d" or "· 1 day" in every language (Axel Burks on Discord: the span
// was looked for in the translated name, so 每日版 and "1d" got a second
// "1d", and "Daily" read as the update channel)
function compactName(w) {
  if (w.group) return w.name;
  const parts = w.window ? [w.pool, w.window] : String(w.name || "").split(" · ");
  const spans = parts.map(spanName).filter(Boolean);
  const rest = parts.filter((p) => !spanName(p)).map(winWord);
  if (!spans.length && spanOf(w.period)) spans.push(spanOf(w.period));
  return [...rest, ...spans].join(" · ") || winName(w);
}

// idle: a window not started yet, whose reset says nothing. A ChatGPT
// (Codex) window starts at the account's first request, and until then
// the backend gives as its reset a whole window from the reading, which
// moves on with every read (idle in provider/codex_warmup.go); Claude's
// gives none at all. Any other window at 0 used, a month's or a day's
// that resets on a date of its own, tells its reset, as the full card's
// rings, the Usage page and the menu bar do (Axel Burks on Discord).
function idle(w, q) {
  const from = Date.parse(q.readAt || q.asOf) || Date.now();
  return !(w.used > 0) && w.period > 0 && Math.abs(Date.parse(w.resetsAt) - from - w.period * 1000) < 600e3;
}

// a window's line: name, meter, share and reset, each its own cell of the
// card's grid, so the meters of every line start and end together
function compactRow(w, q) {
  const cells = [];
  const name = el("span", "pc-name", compactName(w));
  cells.push(name);
  if (w.unlimited || quotaNoShare(w)) {
    cells.push(el("span", "pc-text", w.unlimited ? t("Unlimited") : quotaText(w)));
  } else {
    const at = w.resetsAt && new Date(w.resetsAt);
    const track = el("span", "quota-track pc-track" + (to100(w.used) >= 90 ? " full" : ""));
    const fill = track.appendChild(el("i"));
    fill.style.width = quotaFill(w) + "%";
    elapsedMark(track, w);
    markerMark(track, w);
    const reset = at && !idle(w, q) ? (at <= Date.now() ? t("Reset time passed") : resetClock(at) + " · " + untilText(at)) : at ? "" : noResetText(w);
    cells.push(track, el("b", "pc-pct", quotaFill(w) + "%"), el("span", "pc-reset", reset));
  }
  const tip = winName(w) + " · " + quotaText(w)
    + (w.resetsAt ? "\n" + resetTip(new Date(w.resetsAt)) + (new Date(w.resetsAt) > Date.now() ? " · " + untilText(new Date(w.resetsAt)) : "") : noResetText(w) && "\n" + noResetText(w))
    + (elapsedTip(w) && "\n" + elapsedTip(w))
    + (w.members ? "\n\n" + poolTip(w) : "");
  for (const c of cells) c.title = tip;
  return cells;
}

function compactCard(q, first) {
  const card = el("div", "pq-card pq-compact-card");
  card.dataset.card = trayCardID(q);
  if (q.balanceCard) card.dataset.balCard = q.balanceCard;
  if (first) card.classList.add("first");
  card.title = [q.name, quotaShown(q).own && quotaShown(q).text, planName(q.plan), q.until ? planTerm(q) : ""].filter(Boolean).join(" · ");
  // the account's name, its refresh right after it (open while the card
  // is hovered or the refresh has the keyboard's focus, always on a
  // touch screen), and its eye while Hide accounts is on
  const who = el("span", "pq-who");
  if (first) {
    const tick = el("span", "pq-first");
    tick.append(svg(CHECK, 10, 2.2));
    tick.title = t("First");
    who.append(tick);
  }
  const user = panelWho(q);
  user.title = [q.user, q.seat && q.seat !== q.alias && "≡ " + q.seat, q.asOf && asOfText(q)].filter(Boolean).join(" · ");
  who.append(user, quotaRefresh(q));
  if ((q.user || q.alias) && window.hideAccounts) who.append(hideAccounts.eye(q.user || q.alias, q.provider));
  card.append(who);
  if (q.error) {
    card.classList.add("err");
    const e = el("span", "pq-sub err pc-wide", quotaError(q.error, q));
    e.title = q.error;
    card.append(e);
    // a plan's web sign-in: the words are its button (quotafix.js)
    quotaFixAt(q, e);
    return card;
  }
  // nothing told, or only windows left out (besideShown, page.js)
  if (quotaSilent(q)) {
    card.append(el("span", "pq-sub pc-wide", t("No allowance reported")));
    return card;
  }
  if (q.asOf) card.classList.add("stale");
  // every window the account has, a pool's as one (its models share it),
  // a family's each on its own line
  const shared = q.windows.filter((w) => !w.unlimited && !quotaNoShare(w));
  const ws = (shared.some(isPool) ? poolWindows(shared) : shared).flatMap((w) => w.tiers || [w]);
  for (const w of [...ws, ...q.windows.filter((w) => w.unlimited || quotaNoShare(w))]) card.append(...compactRow(w, q));
  if (q.balance) card.append(balanceRow(q, "What is left on the account besides its windows", false));
  if (q.asOf) card.append(el("span", "pq-sub pq-asof pc-wide", asOfText(q, true)));
  return card;
}
