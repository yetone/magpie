// The Usage page's code (client.js has its markup and hooks): run after
// app.js, whose helpers and state it shares, and before start.js shows the
// first page.
let usageHidOpen = false; // the hidden agents shown under their line

// the Codexes here before 0.163 or of no known version, said on the Context
// tab (context.js) and over an agent's compacting (agentcompact.js): here,
// as the tray panel has the second without the first's script
window.codexHeld = (held) => t("{who}: the share needs Codex 0.163 or later; until it's updated magpie writes only async_compaction = true, at 65%", { who: held.map((r) => t({ app: "Codex app", ide: "Codex editor extension", wsl: "Codex in WSL" }[r.kind] || "Codex CLI") + (r.version ? " " + r.version : "")).join(", ") });

// What was read back from the archive, by "<date>/<id>": the archive's
// copy, or {busy} while it is read, or {error}.
const archivedCalls = new Map();

function headersPanel(label, first, headers) {
  const panel = el("section", "call-body");
  const head = el("div", "call-body-head");
  const lines = [first, ...Object.keys(headers || {}).sort().flatMap((k) => headers[k].map((v) => `${k}: ${v}`))].filter(Boolean);
  head.append(el("span", "call-body-label", label), el("span", "grow"), copyBtn(lines.join("\n"), label));
  const pre = el("pre");
  pre.append(el("code", "", lines.join("\n")));
  panel.append(head, pre);
  return panel;
}

// A call's HTTP headers both ways (usrname1833 on Discord: 查看原始请求和
// 原始响应的http头, to debug what a capture would show), as the gateway
// read them out, secrets taken out: the client's, then each request magpie
// sent upstream for it and the head of its answer. Folded under the bodies
// on the Gateway page's recent calls and on Routing; open when open is.
// h is /api/gateway/call's headers, or the archive's upstream ones.
function wireHeadersView(h, open, toggle) {
  const box = el("section", "call-wire" + (open ? " open" : ""));
  const b = el("button", "text call-wire-toggle");
  b.setAttribute("aria-expanded", String(open));
  const chev = el("span", "call-chev");
  chev.append(svg(CHEV_R, 11, 1.6));
  b.append(el("span", "", t("HTTP headers")), chev);
  b.onclick = (ev) => { ev.stopPropagation(); toggle(); };
  box.append(b);
  if (!open) return box;
  box.append(wireHeadersGrid(h, true));
  return box;
}

// the panels: the client's request (when withClient), and each upstream
// request with its answer
function wireHeadersGrid(h, withClient) {
  const grid = el("div", "call-details call-wire-grid");
  if (withClient) {
    const client = headersPanel(t("From the client"), "", h.request);
    client.classList.add("call-wire-wide");
    grid.append(client);
  }
  const ups = h.upstream || [];
  if (!ups.length) grid.append(el("p", "call-wire-note", t("No request went upstream.")));
  let plugin = false;
  for (const u of ups) {
    plugin ||= !!u.plugin;
    grid.append(
      headersPanel(u.plugin ? t("Handed to plugin {name}", { name: u.plugin }) : t("Sent upstream"), `${u.method} ${u.url}`, u.request),
      headersPanel(t("Upstream response"), u.error ? u.error : `${u.proto || "HTTP"} ${u.status} · ${ledTook(u.ms)}`, u.response),
    );
  }
  if (h.more) grid.append(el("p", "call-wire-note", t("{n} more requests upstream, not kept", { n: h.more })));
  if (plugin) grid.append(el("p", "call-wire-note", t("A plugin sends a request on to its vendor with headers of its own, which magpie doesn't see.")));
  return grid;
}

// The archived file, whole, however large: to the browser in magpie web,
// to Downloads in the app (#447).
async function downloadArchive(name, b) {
  const [date, aid] = name.split("/");
  const q = `date=${encodeURIComponent(date)}&id=${encodeURIComponent(aid)}`;
  if (web) {
    const a = el("a");
    a.href = "api/archive/file?" + q;
    a.download = "";
    a.click();
    return;
  }
  b.classList.add("busy");
  b.disabled = true;
  try {
    const r = await api("archive/export?" + q, {});
    status(t("Saved to {path}", { path: r.path }), "ok");
  } catch (e) {
    status(t(e.message), "err");
  } finally {
    b.classList.remove("busy");
    b.disabled = false;
  }
}

// one body read back from the archive: shown, or, past 256 KB, only its
// size — the server leaves it out — for the file to be downloaded whole
function archiveBodyPanel(label, part, id, key = id) {
  if (part.omitted) {
    const panel = el("section", "call-body");
    const head = el("div", "call-body-head");
    head.append(el("span", "call-body-label", t(label)), el("span", "call-body-count", fmtBytes(part.size)));
    panel.append(head, el("p", "call-archive-big", t("Too long to show here. Download the archive to read it whole.")));
    return panel;
  }
  // cut where the archive stops: its limit, or 256 KB in one from before #447
  const cut = part.truncated && (part.size ? t("first {n} of {size}", { n: fmtBytes(new Blob([part.body]).size), size: fmtBytes(part.size) }) : true);
  return callBodyPanel(label, part.body, cut, id, key);
}

// A call the archive kept, by "<date>/<id>": read back when asked, and its
// file downloaded, drawn again by redraw as it is read — under a request's
// row on the Usage page, and under a Routing trace's (plugins/routing draws
// it once this file has loaded; the Gateway page's recent calls show their
// own bodies, and no longer the archive's copy as well).
function archivePanel(name, id, redraw) {
  const box = el("section", "call-archive");
  const [date, aid] = name.split("/");
  const got = archivedCalls.get(name);
  const head = el("div", "call-body-head");
  head.append(el("span", "call-body-label", t("Request archive")), el("code", "call-archive-id", name), el("span", "grow"));
  box.append(head);
  const dl = el("button", "text call-archive-dl", t("Download"));
  dl.onclick = (ev) => { ev.stopPropagation(); downloadArchive(name, dl); };
  if (!got || got.busy || got.error) {
    const b = el("button", "text", t(got?.busy ? "Fetching…" : "Fetch from archive"));
    b.disabled = !!got?.busy;
    b.onclick = (ev) => {
      ev.stopPropagation();
      archivedCalls.set(name, { busy: true });
      redraw();
      api(`archive?date=${encodeURIComponent(date)}&id=${encodeURIComponent(aid)}`)
        .then((a) => archivedCalls.set(name, a))
        .catch((e) => archivedCalls.set(name, { error: t(e.message) }))
        .finally(redraw);
    };
    head.append(b);
    if (got?.error) box.append(el("div", "call-archive-err", got.error));
    else head.append(dl); // one not in the bucket has nothing to download
    return box;
  }
  head.append(el("span", "call-body-truncated call-archive-note", t("Secrets taken out")), dl);
  if (got.large) {
    box.append(el("p", "call-archive-big", t("This archive is {size}, too large to show here. Download it to read it.", { size: got.bytes > 0 ? fmtBytes(got.bytes) : t("very large") })));
    return box;
  }
  const grid = el("div", "call-details");
  grid.append(
    headersPanel(t("Request Headers"), `${got.request.method || ""} ${got.request.path || ""}`.trim(), got.request.headers),
    headersPanel(t("Response Headers"), got.response.status ? `HTTP ${got.response.status}` : "", got.response.headers),
    archiveBodyPanel("Request Body", got.request, undefined, id + "|archive|req"),
    archiveBodyPanel("Response Body", got.response, id + "|archive"),
  );
  box.append(grid);
  // what magpie sent upstream for it, and the heads that came back
  if (got.upstream?.length) box.append(wireHeadersGrid({ upstream: got.upstream, more: got.upstreamMore }, false));
  return box;
}

// "24 hours" is the day up to now rather than since midnight (mahiro233 on
// Discord), the server's rolling window (#2075). The reader's pick of these
// is kept for the next time the page opens; picked days are not, as they
// go stale.
const PERIODS = [["today", "Today"], ["last:24h", "24 hours"], ["7d", "7 days"], ["30d", "30 days"], ["all", "All"]];
// Hours of the reader's own (eachg0 on X): the last N hours, up to now, so
// yesterday needn't be dug out of the calendar each time the date rolls
// over. The range menu sets N; the pick and N are kept on this device.
const HOURS_MAX = 720;
function periodHours(p) {
  const m = /^last:(\d+)h$/.exec(p || "");
  const n = m ? +m[1] : 0;
  return n >= 1 && n <= HOURS_MAX ? n : 0;
}
const keptPeriod = (id) => PERIODS.some(([p]) => p === id) || periodHours(id) > 0 || usagePins.includes(id);
// The Custom menu's spans, each of which can be shown as a tab beside the
// presets (iXerol on X), kept on this device. A span's days are counted
// each time it is read: a tab of This month is the month it is then, not
// the one it was pinned in. periodPin is the span the period is, while
// period is still the days it was read as (periodPinned); a period set
// any other way (a route from Routing, the tray's link) leaves it.
const PIN_TAB = "M6 2.5h4M7 2.5v4.2L5 9.5h6L9 6.7V2.5M8 9.5v4";
const QUICKS = [["yesterday", "Yesterday"], ["month", "This month"], ["lastmonth", "Last month"], ["90d", "90 days"]];
let usagePins = [], periodPin = "", periodPinned = "";
try { const v = JSON.parse(localStorage.getItem("magpie.usagePins") || "[]"); usagePins = QUICKS.map(([id]) => id).filter((id) => v.includes(id)); } catch {}
const pinOn = () => !!periodPin && period === periodPinned;
const hoursName = (n) => (n === 1 ? t("Last hour") : t("Last {n} hours", { n }));
try { const v = localStorage.getItem("magpie.usagePeriod"); if (keptPeriod(v)) period = v; } catch {}

// The reader's time zone, which magpie reads the period's days, the chart's
// hours and a picked day in: magpie web may be read from another zone than
// the computer's, whose days put a call at 9:00 in UTC+8 under 1:00 (Outvi V
// on Discord). None, and magpie reads its own.
function usageZone() {
  try { return Intl.DateTimeFormat().resolvedOptions().timeZone || ""; } catch { return ""; }
}
const usageZoneQ = () => (usageZone() ? "&tz=" + encodeURIComponent(usageZone()) : "");
// Whether the Overview counts local agents' own session-file calls (not through
// magpie) beside gateway calls, aligning with the Requests tab (ming_li52905 on X).
const USAGE_VIAS = [["all", "All"], ["through", "Through magpie"]];
let usageVia = "all";
try { const v = localStorage.getItem("magpie.usageVia"); if (v === "all" || v === "through") usageVia = v; } catch {}
// Neither opening nor refreshing the Overview uses per-session rows.
const usageViaQ = () => (usageVia === "all" ? "&via=all" : "") + "&sessions=0";

// rangeSignal is the signal of the reads made for a range or period that
// kind's page shows. The page's pickers stay live while it loads, and a
// pick of another stops what was read for the one before: over a long
// history a first All took minutes, its range picker waited for it, and
// the reads of a range left behind still held the browser's few calls to
// magpie and magpie's turns at the history (Norethcy on X).
const rangeCtls = {};
function rangeSignal(kind, key) {
  const was = rangeCtls[kind];
  if (was?.key === key) return was.ctl.signal;
  was?.ctl.abort();
  const ctl = new AbortController();
  rangeCtls[kind] = { key, ctl };
  return ctl.signal;
}

// asked: the reader opened the page, so a Claude account's usage is read
// at once, by running Claude Code's own /usage, rather than when its last
// reading is due (every 5 to 15 minutes, at random, once Claude Code was used).
// The Overview's reads share one count: only the newest draws, and only for the
// period and tab the page is on, whether a pick or the timer asked for it.
let usageRead = 0;
async function loadUsage(asked, range) {
  pinNow();
  renderUsageTab();
  renderUsageEvery(); // the refresh's tooltip says what it reads on this tab
  // only the Overview shows the allowances: the page opened on another
  // tab asks no vendor, nor reads their history, beside its own read and
  // the page's way in (#4064)
  if (asked && usageTab === "usage") quotasOpened();
  // the Requests' read waiting left for another tab: the head's sum is that tab's
  if (usageTab !== "requests") ledPending(false);
  if (usageTab === "sessions") return loadSessions();
  if (usageTab === "requests") return loadLedger(asked && ledger && ledgerWant === ledParams({ offset: ledOffset, limit: LED_PAGE }) ? "open" : false);
  if (usageTab === "context") return window.loadContext?.();
  // the figures on hand are this period's: opened again (its tab pressed
  // while on it, the Overview's tab) they stay, and are read again behind
  // them as the timer reads them, so the page neither empties nor moves
  // (jiabubu on Discord)
  if (asked && usage && usageFor === usageKey() && !$("#view-usage").classList.contains("loading")) return refreshUsage();
  renderUsageLoading();
  // a range picked reads its own figures alone: the allowances go by
  // each provider's own periods
  if (!asked && !(range && quotas)) loadQuotas();
  const p = period, v = usageVia, k = usageKey(), read = ++usageRead;
  let next;
  try {
    next = await readOnce("usage?period=" + encodeURIComponent(p) + usageViaQ() + usageZoneQ(), rangeSignal("usage", k));
  } catch (e) {
    if (ledAborted(e)) return; // another period was picked: its read draws
    throw e;
  }
  if (read !== usageRead || view !== "usage" || usageTab !== "usage" || period !== p || usageVia !== v) return;
  usage = next; usageFor = k;
  renderUsage();
}
// usageFor: the period, scope and zone the figures on hand (usage) were read for
let usageFor = "";
const usageKey = () => period + usageViaQ() + usageZoneQ();
// A read past a moment shows as one: the refresh turns (on the Overview each
// card's with it), and nothing on the page is taken out (jiabubu on Discord)
const readingN = new WeakMap();
function usageReading(p, box) {
  let on = false;
  const tm = setTimeout(() => { on = true; readingN.set(box, (readingN.get(box) || 0) + 1); box.classList.add("reading"); }, 200);
  const done = () => {
    clearTimeout(tm);
    if (!on) return;
    const n = readingN.get(box) - 1;
    readingN.set(box, n);
    if (!n) box.classList.remove("reading");
  };
  p.then(done, done);
}
// the allowances' whole read (loadQuotas, app.js)
function quotaReading(p) {
  const b = $("#subscriptionUsage");
  if (b) usageReading(p.asked ? quotasIn(p) : p, b);
}
// The accounts are read one after another (X-Magpie-Reading, asked again by
// loadQuotas): a read the reader asked for is over once they are all in.
async function quotasIn(p) {
  await p;
  while (quotasReading) await (quotasLoading || new Promise((r) => setTimeout(r, 100)));
}
const quotasAll = () => quotasIn(loadQuotas("all"));

// Each account's allowance in a provider's editor (app.js) loads on its own
// and fills the rows in, those not in use after the others: drawn as they
// come, and not held for the loading bird, which has the bars left.
const loginUsage = {}; // agent → { at, data: { user: quota }, loading }
function loginUsageOf(agent) {
  const u = (loginUsage[agent] ||= {});
  if (!u.loading && !(Date.now() - (u.at || 0) < 60000)) {
    u.loading = (async () => {
      // the note of an account at its cap, drawn with the readings
      const note = import(new URL("capheld.js", document.baseURI).href).catch(() => {});
      // one dropped on the way (signed out, signed in anew) is asked no more
      for (let n = 0, more = true; more && n < 20 && loginUsage[agent] === u; n++) {
        more = false;
        try { u.data = await api("login/usage?agent=" + agent, undefined, (h) => more = h.get("X-Magpie-Reading")) || {}; } catch { u.data ||= {}; }
        await note;
        if (more) { redrawAccounts(agent); await new Promise((r) => setTimeout(r, 1500)); }
      }
      u.at = Date.now(); u.loading = null;
      redrawAccounts(agent);
    })();
  }
  return u.data;
}

// the readings in: the open editor's accounts drawn again, not the page
// and the editor around them (#5310); the focus kept on the same control
// of the same account (by its first class: a refresh pressed is busy), as
// the readings add controls before it. A question asked over the editor
// (confirmAsk: Codex's Sign out, a reset) is left up: both ways out of it
// draw the editor, with the readings, again (#3943)
function redrawAccounts(agent) {
  const p = provById(editing);
  if (p?.account?.agent !== agent || confirmAsk?.isConnected || $(".editor .rename-in, .editor input:focus, .signing.import textarea:focus")) return;
  const old = !accountArranging && !providerArranging && $("#modal:not(.out) .editor .accts:not(.keys)");
  if (!old) return renderProviders(true);
  const f = document.activeElement, id = old.contains(f) && f.closest(".acc")?.dataset.accountId;
  const same = (l) => [...(l.querySelector(`[data-account-id="${CSS.escape(id)}"]`)?.getElementsByTagName(f.tagName) || [])].filter((x) => x.classList[0] == f.classList[0]);
  const at = id ? same(old).indexOf(f) : -1, list = renderAccounts(p.account, p), body = old.closest(".ebody"), top = body?.scrollTop;
  // one still to come keeps its bars: the loading bird may be on them
  window.skelKeep?.(old, list);
  old.replaceWith(list);
  // the place kept, as a full draw keeps it: the focus taken out moved it (scroll anchoring)
  if (body) body.scrollTop = top;
  fieldInputs(list.parentElement.previousElementSibling, list);
  // given back, not pressed: what was pressed stays held where it was
  modalRefocus = true;
  same(list)[at]?.focus(NO_SCROLL);
  modalRefocus = false;
  holdModal();
}

// the period picker, in the page's head, for the Overview and Requests;
// live while the page loads: a pick stops the read of the period before
// (rangeSignal, ledRead)
function renderPeriod() {
  const seg = $("#period");
  seg.replaceChildren();
  // the spans shown as tabs go before All; a right-click on the strip
  // picks them, as the Custom menu's pin does
  const on = pinOn() ? periodPin : period;
  for (const [id, name] of [...PERIODS.slice(0, -1), ...QUICKS.filter(([id]) => usagePins.includes(id)), PERIODS.at(-1)]) {
    const b = el("button", "opt" + (id === on ? " on" : ""), t(name));
    if (quickSpan(id)) b.title = rangeName(quickSpan(id));
    b.onclick = () => { for (const x of seg.querySelectorAll(".opt")) x.classList.toggle("on", x === b); slide(seg, "period"); pickPeriod(id); };
    seg.append(b);
  }
  seg.oncontextmenu = (e) => { e.preventDefault(); openPins(e.target.closest(".opt") || seg); };
  // days of the reader's own (#1492): the last opt names them once picked,
  // and opens the range menu to pick them, or others
  const days = periodDays(period), range = pinOn() ? null : days;
  // hours other than the 24 the preset has name the same chip
  const hours = PERIODS.some(([id]) => id === period) ? 0 : periodHours(period);
  const b = el("button", "opt range-opt" + (range || hours ? " on" : ""));
  b.type = "button";
  b.setAttribute("aria-haspopup", "dialog");
  b.setAttribute("aria-expanded", "false");
  b.setAttribute("aria-label", hours ? t("Hours picked: {hours}", { hours: hoursName(hours) }) : range ? t("Days picked: {days}", { days: rangeName(range) }) : t("Pick days"));
  b.append(svg("M3 4.5h10v8.5H3zM3 7h10M5.5 3v3M10.5 3v3", 12, 1.4), el("span", "", hours ? hoursName(hours) : range ? rangeName(range) : t("Custom")));
  if (range) b.title = t("Days picked: {days}", { days: rangeName(range) });
  b.onclick = () => {
    if (b.classList.contains("open")) return closeProtoMenu();
    // on a phone the strip is hidden behind the head's menu, which opens it
    const at = b.offsetParent ? b : $("#usageRangeMenu");
    openRangeMenu(at, days, hours, (from, to, id) => {
      if (usagePins.includes(id)) return pickPeriod(id);
      const picked = periodDays(from + ".." + to);
      for (const x of seg.querySelectorAll(".opt")) x.classList.toggle("on", x === b);
      b.lastChild.textContent = rangeName(picked);
      b.title = t("Days picked: {days}", { days: rangeName(picked) });
      b.setAttribute("aria-label", b.title);
      slide(seg, "period");
      pickPeriod(from + ".." + to);
    }, (n) => {
      for (const x of seg.querySelectorAll(".opt")) x.classList.toggle("on", x === b);
      b.lastChild.textContent = hoursName(n);
      slide(seg, "period");
      pickPeriod("last:" + n + "h");
    }, () => openPins(at));
  };
  seg.append(b);
  slide(seg, "period");
}

// On a phone the head's period, Sessions' range and Context's days are
// one menu, "7 days ⌄", over whichever of them the tab shows, so the tabs
// are the head's one strip there (app.css hides the strips). It follows
// that strip as each tab redraws its own, and a pick clicks the strip's
// option, so every choice keeps the one handler it has.
{
  const b = $("#usageRangeMenu");
  const strips = ["#period", "#sessRange", "#ctxRange"].map((q) => $(q));
  const shown = () => {
    const box = strips.find((x) => !x.hidden);
    const seg = box && (box.matches(".segs") ? box : box.querySelector(".segs"));
    return seg ? [...seg.querySelectorAll(":scope > .opt")] : [];
  };
  const draw = () => {
    const opts = shown();
    b.hidden = !opts.length;
    if (!opts.length) return;
    const on = opts.find((o) => o.classList.contains("on")) || opts[0];
    b.disabled = opts.every((o) => o.disabled);
    b.replaceChildren(el("span", "", on.textContent.trim()), svg(CHEV, 11, 1.8));
  };
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    const opts = shown();
    const on = opts.findIndex((o) => o.classList.contains("on"));
    openProtoMenu(b, opts.map((o, i) => ({ v: String(i), name: o.textContent.trim(), literalName: true, note: "" })), String(on), (v) => opts[+v]?.click(), "Time range", "sess-menu");
  };
  const watch = new MutationObserver(draw);
  for (const x of strips) watch.observe(x, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ["class", "hidden", "disabled"] });
  draw();
}

function pickPeriod(id) {
  period = periodOf(id); ledDay = ""; ledOffset = 0;
  if (keptPeriod(id)) try { localStorage.setItem("magpie.usagePeriod", id); } catch {}
  // the allowances aren't read again for a range (loadUsage), but their
  // credits a day are drawn for it: drawn again now (#8876)
  if (quotas) renderQuotas(true);
  loadUsage(false, true).catch((e) => status(e.message, "err"));
}

const dayKeyOf = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
// rangeName says picked days short: "Oct 1 – Oct 7", the year only when it
// isn't this one, one day alone as itself, and the minutes an end names
// after its day: "Oct 1 09:30 – 18:00" within one day
function rangeName({ from, to, fromAt = "", toAt = "" }) {
  const year = new Date().getFullYear();
  const name = (k) => dayOfKey(k).toLocaleDateString(intlLang(), { month: "short", day: "numeric", ...(dayOfKey(k).getFullYear() !== year ? { year: "numeric" } : {}) });
  if (!fromAt && !toAt) return from === to ? name(from) : name(from) + " – " + name(to);
  const end = from === to ? toAt || "24:00" : name(to) + (toAt ? " " + toAt : "");
  return name(from) + " " + (fromAt || "00:00") + " – " + end;
}
// quickSpan: a span of the Custom menu's, as days counted now
function quickSpan(id) {
  const now = new Date();
  now.setHours(12, 0, 0, 0);
  const back = (n) => { const d = new Date(now); d.setDate(d.getDate() - n); return d; };
  const s = {
    yesterday: [back(1), back(1)],
    month: [new Date(now.getFullYear(), now.getMonth(), 1, 12), now],
    lastmonth: [new Date(now.getFullYear(), now.getMonth() - 1, 1, 12), new Date(now.getFullYear(), now.getMonth(), 0, 12)],
    "90d": [back(89), now],
  }[id];
  return s ? { from: dayKeyOf(s[0]), to: dayKeyOf(s[1]) } : null;
}
// periodOf: the period id stands for, a span shown as a tab as its days
function periodOf(id) {
  const r = usagePins.includes(id) && quickSpan(id);
  periodPin = r ? id : "";
  return (periodPinned = r ? r.from + ".." + r.to : id);
}
// pinNow: a span shown as a tab read again has its days counted again,
// a day or a month having turned over since
function pinNow() {
  if (!pinOn() || !usagePins.includes(periodPin)) return;
  const p = periodOf(periodPin);
  if (p !== period) { period = p; ledDay = ""; ledOffset = 0; }
}
if (usagePins.includes(period)) period = periodOf(period);
// openPins: which of the Custom menu's spans are tabs too. Pinning the
// span the page is on lights its tab.
function openPins(anchor) {
  openProtoMenu(anchor, QUICKS.map(([v, name]) => ({ v, name, note: "" })), [...usagePins], (ids) => {
    usagePins = ids;
    try { localStorage.setItem("magpie.usagePins", JSON.stringify(ids)); } catch {}
    if (!ids.includes(periodPin)) periodPin = "";
    const hit = !pinOn() && ids.find((id) => { const r = quickSpan(id); return period === r.from + ".." + r.to; });
    if (hit) {
      periodOf(hit);
      try { localStorage.setItem("magpie.usagePeriod", hit); } catch {}
    }
    renderPeriod();
  }, "Show as tabs");
}
// typedTime reads a time typed into the range menu, "9:30", "0930" or "09:30",
// as "09:30"; "" when empty, null when it isn't one. The end's "24:00" is
// its day's end, which is no minute of its own.
function typedTime(v, end) {
  v = v.trim();
  if (!v || (end && /^24:?00$/.test(v))) return "";
  const m = /^([01]?\d|2[0-3]):?([0-5]\d)$/.exec(v);
  return m ? m[1].padStart(2, "0") + ":" + m[2] : null;
}
// readsNote: on an empty page, whether magpie is not yet allowed to read the
// agents' session files, the only reason Claude Code's and Codex's own calls
// (tokens, time, speed) are missing with no provider set up (simonzyzy on X).
// It asks once what the Sessions page's consent knows, and says so with the
// one button that grants it for the agents found.
async function readsNote(host) {
  let r;
  try { r = await api("sessions/reads"); } catch { return; }
  if (!r || r.asked || r.gateway || !r.found?.length || !host.isConnected) return;
  const box = el("div", "reads-note");
  const names = r.found.map((x) => x.name).join(t(", "));
  box.append(el("p", "", t("magpie reads no agent's session files until you allow it, so {names} calls aren't counted yet.", { names })));
  const go = el("button", "text primary", t("Count {names}", { names }));
  go.type = "button";
  go.onclick = async () => {
    go.disabled = true;
    const agents = {};
    for (const x of r.found) agents[x.agent] = true;
    try {
      await api("sessions/reads", { all: false, agents });
      await loadUsage();
    } catch (e) { status(e.message, "err"); go.disabled = false; }
  };
  box.append(go);
  host.append(box);
}

// readsLater: the agents found here whose session files magpie doesn't
// read, and which were never turned off on their own (reads.found[].new):
// one installed after "allow selected", or left off in its list
// (baysonfox on X: Antigravity 2.0 beside agy CLI, whose calls made
// without magpie were counted nowhere). Requests says so above its rows
// and asks once: Count reads them, Don't count keeps them off and the line
// is gone for good. sessions/reads is read again at most once a minute.
let readsLaterAt = 0, readsLaterGot = null, readsLaterKey = "";
async function readsLater() {
  const box = $("#ledReads");
  if (!box) return;
  if (Date.now() - readsLaterAt > 60e3) {
    readsLaterAt = Date.now();
    try { readsLaterGot = await api("sessions/reads"); } catch { readsLaterGot = null; }
  }
  const r = readsLaterGot;
  const found = r?.asked && !r.gateway ? (r.found || []).filter((x) => x.new) : [];
  const key = found.map((x) => x.agent).join(",") + "|" + locale;
  if (key === readsLaterKey && box.childElementCount === (found.length ? 2 : 0)) return;
  readsLaterKey = key;
  box.hidden = !found.length;
  if (!found.length) { box.replaceChildren(); return; }
  const names = found.map((x) => x.name).join(t(", "));
  const p = el("p", "", t("magpie doesn't read the session files of {names}, so their calls that didn't go through magpie aren't counted here.", { names }));
  p.id = "ledReadsWhy";
  box.setAttribute("aria-labelledby", p.id);
  const acts = el("div", "reads-later-acts");
  const answer = async (on) => {
    for (const b of acts.children) b.disabled = true;
    const agents = {};
    for (const x of found) agents[x.agent] = on;
    try {
      readsLaterGot = await api("sessions/reads", { agents });
      readsLaterAt = Date.now();
      readsLater();
      if (on) await loadLedger();
    } catch (e) {
      status(e.message, "err");
      for (const b of acts.children) b.disabled = false;
    }
  };
  const off = el("button", "text", t("Don't count"));
  off.type = "button";
  off.onclick = () => answer(false);
  const go = el("button", "text primary", t("Count {names}", { names }));
  go.type = "button";
  go.onclick = () => answer(true);
  acts.append(off, go);
  box.replaceChildren(p, acts);
}

// noCallsIn is what an empty page says of the period it is on
function noCallsIn(p) {
  if (periodDays(p)) return "No calls on the days picked.";
  if (periodHours(p) && p !== "last:24h") return periodHours(p) === 1 ? "No calls in the last hour." : "No calls in the last {n} hours.";
  return { today: "No calls today.", "last:24h": "No calls in the last 24 hours.", "7d": "No calls in the last 7 days.", "30d": "No calls in the last 30 days.", all: "No calls yet." }[p] || "No calls yet.";
}

// logUnread is what the page says while magpie can't read its log to the
// end (another program holds the file, #11204): calls may be missing, not
// that there were none.
function logUnread(file) {
  return t("Couldn't read {file}, so calls may be missing here. magpie keeps trying.", { file });
}

// openRangeMenu is the app's own menu for picking days (#1492): a few
// spans a click away, and a month to pick the first day on, then the last.
// Days after today can't be picked. choose gets the two days, in order.
// hours is the last N hours the page is on, 0 when it is not; chooseHours
// gets N from the row at the menu's top; pins, the pin at the spans' end,
// which of them are tabs.
function openRangeMenu(anchor, current, hours, choose, chooseHours, pins) {
  closeProtoMenu();
  const today = dayKeyOf(new Date());
  let start = null; // the first day clicked, waiting for the last
  let shown = dayOfKey(current?.to || today);
  shown = new Date(shown.getFullYear(), shown.getMonth(), 1, 12);
  const box = el("div", "pop proto-menu range-menu");
  box.setAttribute("role", "dialog");
  box.setAttribute("aria-label", t("Pick days"));
  const head = el("div", "pm-head");
  const quick = el("div", "rm-quick");
  for (const [id, name] of QUICKS) {
    const r = quickSpan(id);
    const b = el("button", "rm-span" + (current && !current.fromAt && !current.toAt && current.from === r.from && current.to === r.to ? " on" : ""), t(name));
    b.type = "button";
    b.title = rangeName(r);
    b.onclick = (e) => { e.stopPropagation(); closeProtoMenu(); choose(r.from, r.to, id); };
    quick.append(b);
  }
  if (pins) {
    const pin = el("button", "rm-pin" + (usagePins.length ? " on" : ""));
    pin.type = "button";
    pin.setAttribute("aria-label", t("Show as tabs"));
    pin.setAttribute("aria-haspopup", "menu");
    pin.dataset.tt = t("Show as tabs");
    pin.append(svg(PIN_TAB, 12, 1.4));
    pin.onclick = (e) => { e.stopPropagation(); pins(); };
    quick.append(pin);
  }
  // the last N hours, up to now: N is kept on this device
  const lastH = el("label", "rm-times rm-hours");
  const hin = el("input", "rm-time");
  let keptH = 0;
  try { keptH = periodHours("last:" + localStorage.getItem("magpie.usageHours") + "h"); } catch {}
  Object.assign(hin, { type: "text", inputMode: "numeric", maxLength: 3, placeholder: "24", value: String(hours || keptH || ""), spellcheck: false, autocomplete: "off" });
  hin.setAttribute("aria-label", t("hours back"));
  hin.oninput = () => hin.removeAttribute("aria-invalid");
  hin.onkeydown = (e) => {
    if (e.key !== "Enter") return;
    e.preventDefault();
    e.stopPropagation();
    const n = periodHours("last:" + hin.value.trim() + "h");
    if (!n) return hin.setAttribute("aria-invalid", "true");
    try { localStorage.setItem("magpie.usageHours", String(n)); } catch {}
    closeProtoMenu();
    chooseHours(n);
  };
  lastH.append(svg("M8 2.5a5.5 5.5 0 1 0 0 11 5.5 5.5 0 0 0 0-11zM8 5v3.2l2 1.3", 12, 1.4), hin, el("span", "rm-dash", t("hours back")));
  const nav = el("div", "rm-nav");
  const prev = el("button", "rm-step"), next = el("button", "rm-step"), month = el("span", "rm-month");
  prev.type = next.type = "button";
  prev.setAttribute("aria-label", t("Previous month"));
  next.setAttribute("aria-label", t("Next month"));
  prev.append(svg("M10 4 6 8l4 4", 12, 1.6));
  next.append(svg("m6 4 4 4-4 4", 12, 1.6));
  nav.append(prev, month, next);
  const grid = el("div", "rm-grid");
  grid.setAttribute("role", "grid");
  // the minutes the first day begins at and the last ends at, a whole day
  // each when left empty; Enter applies them to the days already picked
  const times = el("div", "rm-times");
  const timeIn = (v, hint, label) => {
    const i = el("input", "rm-time");
    Object.assign(i, { type: "text", inputMode: "numeric", maxLength: 5, placeholder: hint, value: v || "", spellcheck: false, autocomplete: "off" });
    i.setAttribute("aria-label", t(label));
    i.oninput = () => i.removeAttribute("aria-invalid");
    i.onkeydown = (e) => {
      if (e.key !== "Enter") return;
      e.preventDefault();
      const r = start ? null : current;
      if (r) withTimes(r.from, r.to);
    };
    return i;
  };
  const fromT = timeIn(current?.fromAt, "00:00", "Start time"), toT = timeIn(current?.toAt, "24:00", "End time");
  times.append(svg("M8 2.5a5.5 5.5 0 1 0 0 11 5.5 5.5 0 0 0 0-11zM8 5v3.2l2 1.3", 12, 1.4), fromT, el("span", "rm-dash", "–"), toT);
  // the two days with the minutes typed, chosen; false when a time isn't
  // one or the range would end before it begins
  const withTimes = (fromDay, toDay) => {
    const a = typedTime(fromT.value, false), z = typedTime(toT.value, true);
    if (a == null) fromT.setAttribute("aria-invalid", "true");
    if (z == null) toT.setAttribute("aria-invalid", "true");
    if (a == null || z == null) return false;
    if (fromDay === toDay && z && (a || "00:00") >= z) { toT.setAttribute("aria-invalid", "true"); return false; }
    closeProtoMenu();
    choose(fromDay + (a ? "T" + a : ""), toDay + (z ? "T" + z : ""));
    return true;
  };
  box.append(head, quick, nav, grid, times);
  if (chooseHours) head.after(lastH);
  const draw = (focusDay) => {
    head.textContent = start ? t("Now the last day") : t("Pick the first day, then the last");
    month.textContent = shown.toLocaleDateString(intlLang(), { year: "numeric", month: "long" });
    next.disabled = dayKeyOf(new Date(shown.getFullYear(), shown.getMonth() + 1, 1, 12)) > today;
    const cells = [];
    // the weekdays, Monday first, as the app's weeks are
    for (let i = 0; i < 7; i++) cells.push(el("span", "rm-wd", new Date(2024, 0, 1 + i, 12).toLocaleDateString(intlLang(), { weekday: "narrow" })));
    const first = new Date(shown);
    const lead = (first.getDay() + 6) % 7;
    for (let i = 0; i < lead; i++) cells.push(el("span", "rm-pad"));
    const lo = start || current?.from, hi = start ? null : current?.to;
    for (let d = new Date(first); d.getMonth() === shown.getMonth(); d.setDate(d.getDate() + 1)) {
      const k = dayKeyOf(d);
      const b = el("button", "rm-day", String(d.getDate()));
      b.type = "button";
      b.dataset.day = k;
      b.setAttribute("aria-label", d.toLocaleDateString(intlLang(), { year: "numeric", month: "long", day: "numeric" }));
      if (k === today) b.classList.add("today");
      if (lo && (k === lo || k === hi)) b.classList.add("end");
      if (lo && hi && k > lo && k < hi) b.classList.add("in");
      b.disabled = k > today;
      b.onclick = (e) => {
        e.stopPropagation();
        if (!start) { start = k; draw(k); return; }
        const [from, to] = start <= k ? [start, k] : [k, start];
        if (!withTimes(from, to)) { start = null; draw(); }
      };
      cells.push(b);
    }
    grid.replaceChildren(...cells);
    (focusDay && grid.querySelector(`[data-day="${focusDay}"]`))?.focus({ preventScroll: true });
  };
  const turn = (by) => (e) => { e.stopPropagation(); shown = new Date(shown.getFullYear(), shown.getMonth() + by, 1, 12); draw(); };
  prev.onclick = turn(-1);
  next.onclick = turn(1);
  draw();
  document.body.append(box);
  placeMenu(box, anchor);
  anchor.classList.add("open");
  anchor.setAttribute("aria-expanded", "true");
  const scroll = (e) => { if (scrollCloses(box, e)) closeProtoMenu(); };
  // Escape closes (holdMenu); arrows walk the days, a week up or down
  const keys = (e) => {
    const at = document.activeElement?.dataset?.day;
    const by = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 }[e.key];
    if (!at || !by || !box.contains(document.activeElement)) return;
    e.preventDefault(); e.stopPropagation();
    const d = dayOfKey(at);
    d.setDate(d.getDate() + by);
    const k = dayKeyOf(d);
    if (k > today) return;
    if (d.getMonth() !== shown.getMonth() || d.getFullYear() !== shown.getFullYear()) shown = new Date(d.getFullYear(), d.getMonth(), 1, 12);
    draw(k);
  };
  // the hours and the times typed in bring a phone's keyboard up: holdMenu
  // keeps the menu open for it
  holdMenu(box, anchor, keys, scroll);
  (grid.querySelector(".rm-day.end") || grid.querySelector(".rm-day.today") || quick.firstChild).focus({ preventScroll: true });
}

function renderUsageLoading() {
  const view = $("#view-usage");
  view.classList.add("loading");
  view.setAttribute("aria-busy", "true");
  renderPeriod();
  $("#usageCost").replaceChildren(el("span", "skeleton sk-cost"));
  // cards drawn already stay as they are: the read of the allowances that
  // goes with every load (loadQuotas) draws them again once it answers.
  // Drawn here as well, every card and curve was built twice, the first
  // time inside the click that opened the page, so its motion stuttered
  // (_hii11 on Discord)
  if (!quotas || !$("#subscriptionUsage").hasChildNodes()) renderQuotas();
  const stats = $("#stats");
  stats.classList.remove("empty");
  stats.replaceChildren();
  for (let i = 0; i < 4; i++) {
    const tile = el("div", "kpi loading-kpi");
    tile.append(el("span", "skeleton sk-number"), el("span", "skeleton sk-label"));
    stats.append(tile);
  }
  $("#chart").hidden = true;
  for (const id of ["usageAgents", "usageAgentsHid", "usageModels", "usageKeys"]) $("#" + id).hidden = true;
  // the allowances' head is renderQuotas' alone: the quotas it heads are
  // still there while the period loads (#809, Hu9956: 用量界面红框这行会延迟几秒才会出现)
  for (const h of $$("#view-usage .row-head:not(#quotaHead, .plugin-panel > .row-head)")) h.hidden = true;
  $("#usageNote").textContent = "";
  $("#usageClear").hidden = true;
}

// costHead is the Usage head's sum: the cost at effective prices, or, when
// some of what it sums has no known price, how many beside it (#1856) — a
// total never reads as if those cost nothing — and with none priced, the
// count alone. note is that count in words ("" when everything was
// priced), title the tooltip.
// models, those it couldn't price ([{model, n}]), makes the note a way to
// price them (unpricedPick)
function costHead(c, note, title, models) {
  const cost = $("#usageCost");
  cost.replaceChildren();
  cost.title = "";
  if (!c && !note) return;
  if (c) cost.append(el("b", "", c));
  const s = el("span", note ? "unpriced" : "", note || t("effective prices"));
  if (note && models?.length) {
    s.classList.add("pick");
    s.setAttribute("role", "button");
    s.tabIndex = 0;
    unpricedPick(s, models);
    s.onkeydown = (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); s.click(); } };
  }
  cost.append(s);
  cost.title = title;
}
// costUnread: the figure of calls that couldn't be read is not known, not $0
function costUnread(file) {
  costHead("—", "", logUnread(file));
  $("#usageCost span").remove();
}
// a request magpie sent a provider by itself to test it (SourceProbe)
const probeWhy = () => t("magpie sent this itself to test the provider (Test, Detect APIs or a model list), not for an agent. It is not counted in any total.");
const unpricedCalls = (n) => t(n === 1 ? "{n} call unpriced" : "{n} calls unpriced", { n: ledNum(n) });
const unpricedCallsWhy = (n) => n ? t(n === 1 ? "{n} call had no known price and is not counted" : "{n} calls had no known price and are not counted", { n }) : t("Estimated at effective model prices. A model's price at one provider is set in that provider's Model settings and counts over its list price");
// renderCosts redraws whatever on the Usage page shows a cost, once the
// currency changes — the numbers alone, not the page around them, so a
// click on the setting never moves anything it isn't showing (#212)
function renderCosts() {
  if (usage) renderUsage();
  if (ledger && usageTab === "requests") renderLedger();
  if (sessions) renderSessions();
  document.dispatchEvent(new Event("magpie-costs-changed"));
}
// sharedBalances (keyCards): the keys magpie found to read one account's
// balance (sharedBalance, the first one's name) as one card, the first's,
// with the keys it stands for (sharedKeys): mimi on Discord, a site's three
// keys each showing the account's $8.39 and its curve. The balance is as
// the last of them read it. Keys that read their own, or another account's,
// stay each its own.
function sharedBalances(list) {
  if (!list.some((q) => q.sharedBalance)) return list;
  const same = (a, b) => a.provider === b.provider && (a.from || "") === (b.from || "") && a.sharedBalance === b.sharedBalance;
  // one read now before one kept from earlier (asOf), then the later
  const at = (q) => Date.parse(q.readAt || q.asOf) || 0;
  const newer = (a, b) => !a.asOf === !b.asOf ? at(a) > at(b) : !a.asOf;
  const out = [];
  for (const q of list) {
    if (!q.sharedBalance) { out.push(q); continue; }
    const of = list.filter((x) => x.sharedBalance && same(x, q));
    if (of[0] !== q) continue;
    const { balance, balanceSplit, balanceTrend, asOf, readAt, readError, readDeferred, readWhenAsked } = of.reduce((a, b) => newer(b, a) ? b : a);
    out.push(of.length > 1 ? { ...q, balance, balanceSplit, balanceTrend, asOf, readAt, readError, readDeferred, readWhenAsked, sharedKeys: of.map((x) => x.user) } : q);
  }
  return out;
}
// balanceRepeated: q's balance is what one of these windows has left, the
// same money told twice (FrankYa25198244 on X: a relay's balance beside
// its monthly quota group's left, each with a curve; Copilot's premium
// requests, a GCP promo's credits): a window's limit less its amount, or
// a wallet window's own, at the balance's decimals and in its currency
// when both name one. One told apart (a ChatGPT account's credits, a
// ClinePass or Devin account's beside percentage limits) is no window's.
const SIGN_UNIT = { $: "USD", "¥": "CNY", "€": "EUR", "£": "GBP" };
function balanceRepeated(q, ws = q.windows) {
  const m = !q.error && !q.balanceParts?.length && (q.balance || "").match(/^([^\d-]*)(-?\d[\d,]*)(?:\.(\d+))?(\D*)$/);
  if (!m || /^\s*[kmb万亿]/i.test(m[4])) return false;
  const n = Number(m[2].replace(/,/g, "") + "." + (m[3] || 0)), near = 0.5 / 10 ** (m[3]?.length || 0) + 1e-9;
  const cur = SIGN_UNIT[(m[1] + m[4]).trim()], money = Object.values(SIGN_UNIT);
  return (ws || []).some((w) => {
    // requests left are never money (OpenRouter's free models, #4599)
    if (cur && w.unit === "requests") return false;
    // other money in the same currency: Vercel's Token Pass beside its
    // AI Gateway credits (QuotaWindow.Apart)
    if (w.apart) return false;
    const left = w.balance ?? (w.limit > 0 && !w.text && !w.unlimited ? w.limit - (w.amount || 0) : NaN);
    return Math.abs(left - n) <= near && (!cur || !money.includes(w.unit) || w.unit === cur);
  });
}
// withoutRepeat: the card as drawn less such a balance, its row and its
// curve, its windows saying it; the Overview's, the panel's and the
// table's alike. Only what is shown: routing, keys' sums on Providers and
// the balance's history keep it. repeats keeps the card's kind for its
// hide menu (cardHideKind)
const withoutRepeat = (q, ws) => balanceRepeated(q, ws)
  ? { ...q, windows: q.windows || [], balance: "", balanceSplit: null, balanceTrend: null, repeats: q.balance } : q;
// skydiveLine: the Skydive allowance of the ChatGPT account user, whose
// Codex reading q is, a line of its own while Skydive is on (#11412)
function skydiveLine(q, user, brief) {
  if (!user || !state?.settings?.skydive) return [];
  const at = new Comment();
  let line = at;
  modDraw("skydiveLeft", () => import(new URL("skydiveleft.js", document.baseURI).href), () => {
    line = skydiveLeft(user, q.readAt, brief);
    at.replaceWith(line);
  });
  return [line];
}
// aqBalance: the Agents page's account line's balance (accountQuota),
// none when one of its windows tells it as its left; and with it a Codex
// account's Skydive allowance, which goes under its windows
function aqBalance(q) {
  const sky = skydiveLine(q, Object.entries(loginUsage.codex?.data || {}).find((e) => e[1] === q)?.[0]);
  if (!q.balance || balanceRepeated(q)) return sky;
  const balance = el("span", "aq-w aq-balance");
  balance.title = t("What is left on the account besides its windows");
  balance.append(el("span", "aq-n", t("Balance")), el("b", "", q.balance));
  return [balance, ...sky];
}
// keyCards (renderQuotas, the panel's and the table's) puts a key's balance on its plan's card (#1658); a failed one
// keeps its own. balanceCard is its id, for the menu bar.
function keyCards(list) {
  list = sharedBalances(list);
  const plan = (q) => q.windows?.length && !q.balance && !q.error;
  const bal = (q) => q.balance && !q.windows?.length && !q.plan;
  const merged = new Map(), gone = new Set();
  for (const p of list) {
    if (!plan(p)) continue;
    const of = list.filter((b) => b.provider === p.provider && (b.from || "") === (p.from || "") && bal(b));
    // a key's by its fingerprint: two keys can be named alike (#9103)
    const b = of.find((x) => p.user && (p.key && x.key ? x.key === p.key : x.user === p.user))
      || (!p.user && of.length === 1 && list.filter((x) => x.provider === p.provider && plan(x)).length === 1 ? of[0] : null);
    if (!b || b.error || b.asOf || gone.has(b)) continue;
    gone.add(b);
    merged.set(p, { ...p, balance: b.balance, balanceParts: b.balanceParts, balanceSplit: b.balanceSplit, balanceTrend: b.balanceTrend, balanceCard: trayCardID(b) });
  }
  return (gone.size ? list.filter((q) => !gone.has(q)).map((q) => merged.get(q) || q) : list).map((q) => withoutRepeat(q));
}
// beside such a card's key, how many more keys its balance is for, and on
// hover which
function sharedKeysNote(q) {
  const n = q.sharedKeys.length - 1;
  const s = el("span", "quota-of quota-shared", t(n === 1 ? "+1 key" : "+{n} keys", { n }));
  s.title = t("One balance for the account these keys share: {keys}", { keys: q.sharedKeys.join(", ") });
  return s;
}
// keysSum: the keys' balances added up, written as theirs are ("$12.50"),
// when each is one amount in the same currency; "" otherwise, and when two
// may be one account's and nothing tells yet (maybeShared, #4413): no sum
// rather than one that may count the same money twice
function keysSum(subs) {
  if (subs.some((q) => q.maybeShared)) return "";
  let total = 0, unit = null;
  for (const q of subs) {
    const m = !q.error && !q.balanceParts?.length && (q.balance || "").match(/^([^\d-]*)(-?\d[\d,]*(?:\.\d+)?)(\D*)$/);
    if (!m) return "";
    const u = m[1] + "|" + m[3];
    if (unit != null && u !== unit) return "";
    unit = u;
    total += Number(m[2].replace(/,/g, ""));
  }
  return balanceAmount(subs[0], total);
}
// A key's balance, as Usage last read it, beside the row's models (lyj1115
// on X: found, but shown on Usage only); several keys' added up as Usage's
// card adds them, else the key in use's.
function rowBalance(p) {
  if (p.account || featuresOff.has("usage")) return "";
  const read = (quotas || []).filter((q) => q.provider === p.id && !q.from && q.balance && !q.error), cards = sharedBalances(read);
  if (cards.length < 2) return cards[0]?.balance || "";
  const on = p.keyList?.find((k) => k.active), own = on && read.find((q) => q.key ? q.key === on.id : q.user === keyShown(on));
  return keysSum(cards) || own?.balance || "";
}
// markBalances puts it on the rows drawn, after the list or a read of
// Usage's (app.js)
function markBalances() {
  const byId = new Map((providers?.providers || []).map((p) => [p.id, p]));
  for (const row of document.querySelectorAll(PV_ROWS + "[data-id]")) {
    const sub = row.querySelector(".who > .sub"), p = byId.get(row.dataset.id);
    if (!sub || !p) continue;
    const amount = rowBalance(p), had = sub.querySelector(":scope > .pv-bal");
    if (had?.dataset.amount === amount) continue;
    had?.remove();
    if (!amount) continue;
    const b = el("span", "pv-bal", " · " + amount);
    b.title = t("Balance") + " " + amount;
    b.dataset.amount = amount;
    sub.append(b);
  }
  globalThis.markKeyQuotas?.();
}

// the keys' sum's tooltip: an account several keys share counted once
function keysSumTip(subs) {
  return subs.some((q) => q.sharedKeys) ? t("The balances added up, each account's once") : t("The {n} keys' balances added up", { n: subs.length });
}
// quotaWho is how an account's card names it (#1515): by the name the user
// gave it, the account beside it, else the account; and the key plan it
// stands in for (seat) when that isn't already its name. A team's GLM
// seats read as the user tells them apart, not as 31****36@qq.com.
function quotaWho(q) {
  const out = [];
  // a key's card: the key as it is shown now (its name, the user's own,
  // else its mask), a rename since the card was read too
  const ks = q.key && !q.from ? quotaShown(q) : null;
  if (ks && (ks.own || !q.alias)) {
    const u = el("span", "user" + (ks.own ? " own-name" : ""), ks.text);
    u.title = ks.text;
    out.push(u);
  } else if (q.alias) {
    const a = el("span", "user quota-alias" + (q.named ? " own-name" : q.alias !== q.seat ? " acct-raw" : ""), q.alias);
    a.title = q.user ? q.alias + " · " + q.user : q.alias;
    out.push(a);
    if (q.user) {
      const u = el("span", "quota-of acct-raw", q.user);
      u.title = q.user;
      out.push(u);
    }
  } else if (q.user) {
    const u = el("span", "user" + (q.user !== q.name ? " acct-raw" : ""), q.user);
    u.title = q.user;
    out.push(u);
  }
  if (q.seat && q.seat !== q.alias) {
    const s = el("span", "quota-seat", "≡ " + q.seat);
    s.title = t("The same seat as the key plan {name}, shown once, on this account's card", { name: q.seat });
    out.push(s);
  } else if (q.seat) out[0].title += "\n" + t("The same seat as the key plan {name}, shown once, on this account's card", { name: q.seat });
  if (q.sharedKeys) out.push(sharedKeysNote(q));
  // a key's own name hides nothing to show
  if ((q.user || q.alias) && !(ks?.own && ks.text !== q.alias)) out.push(hideAccounts.eye(q.user || q.alias, q.provider));
  return out;
}

// quotaWarm is Warm up on the card of a Codex or Claude account whose
// 5-hour window isn't running (01huadalang on Discord, who looked here, not
// in Settings): the request Settings › Usage's Warm up now sends (POST
// /api/warm-now {agent, user}), for this account. Idle is as the
// warm-up tells it (idle in codex_warmup.go): nothing used and its reset a
// whole window away, or gone by; or not read at all, which a Claude account
// never read is, while an account read with no 5-hour window (a Codex
// plan's, a Claude Ultra's, shangyuan0818 on X) has none to start. One just warmed reads the
// same for warmSlack, so it waits that out.
const quotaWarmed = new Map();
function quotaWarm(q) {
  const agent = q.provider, user = q.user, key = agent + "\n" + user?.toLowerCase();
  if (!user || q.error || !(state.settings?.[agent + "Users"] || []).some((u) => u.toLowerCase() === user.toLowerCase())) return null;
  const w = q.windows?.find((x) => x.name === "5 hours"), now = Date.now(), at = w?.resetsAt ? Date.parse(w.resetsAt) : 0;
  if (w ? !(at && at <= now) && (w.used > 0 || at && at - now < 5 * 3600e3 - 600e3) : agent !== "claude" || q.windows?.length) return null;
  const busy = quotaWarmed.get(key);
  if (busy && busy !== true && now - busy < 600e3) return null;
  const b = el("button", "text acct-warm" + (busy === true ? " busy" : ""), t("Warm up"));
  b.type = "button";
  b.disabled = busy === true;
  b.title = t("The 5-hour window hasn't started: one tiny request starts it now");
  b.onclick = async (e) => {
    e.stopPropagation();
    quotaWarmed.set(key, true);
    renderQuotas();
    try {
      await api("warm-now", { agent, user });
      quotaWarmed.set(key, Date.now());
      status(t("Warmed up {who}", { who: user }), "ok");
    } catch (err) {
      quotaWarmed.delete(key);
      status(t("Couldn't warm up {who}: {why}", { who: user, why: err.message }), "err");
    }
    renderQuotas();
    loadQuotas(); // the window it started
  };
  return b;
}

function ownCalls(n) {
  return t("{n} by magpie itself", { n: fmtN(n) });
}
// quotaReadings: a line's last eight readings, newest first, each what was
// left and when it was read (#802), a line each, ↻ where the window
// started again; for its legend key's title
function quotaReadings(l, now) {
  const pts = l.points.slice(-8);
  return pts.map((p, i) => (i > 0 && quotaCycleBreak(pts[i - 1], p) ? "↻ " : "") + Math.round(p.left) + "% · " + quotaTimeText(p.at, now)).reverse();
}
// Keep the last date and as many earlier dates as fit, without clipping their
// text. Visibility keeps each label aligned to its bar; resizing restores them.
function fitChartLabels() {
  const narrow = web && matchMedia("(max-width: 760px), (pointer: coarse) and (max-width: 1024px)").matches;
  for (const labels of document.querySelectorAll(".chart .labels")) {
    const spans = [...labels.children];
    for (const span of spans) span.style.visibility = "";
    if (!narrow || !labels.offsetWidth) continue;
    const box = labels.getBoundingClientRect();
    let right = box.right + 8;
    for (const span of spans.reverse()) {
      if (!span.textContent) continue;
      const range = document.createRange();
      range.selectNodeContents(span);
      const r = range.getBoundingClientRect();
      if (r.right + 8 > right + 1 || r.left < box.left - 1) span.style.visibility = "hidden";
      else right = r.left;
    }
  }
}
new ResizeObserver(fitChartLabels).observe($("#view-usage"));

// The allowances' cards come in at different times, each vendor's read
// and the curves' history apart, and each one drawn grows the page above
// what's below it (liuzhengdong99 on X: 滑到上面看某张卡片，视图会被拽回下面).
// The Overview keeps where the reader is on what they read: the card, or
// the part of the page under the cards, nearest the view's top, found again
// by its data-key once the cards are drawn anew (keepInView in app.js). At
// the page's top, while the cards are arranged by hand (unpin in app.js),
// or on another tab, nothing is kept and the browser's own anchoring is
// left as it was.
keepInView($("#view-usage"), () => {
  const v = $("#view-usage"), pane = $("#usagePane");
  if (pane.hidden || !pane.offsetParent || usageArranging) return null;
  // the highest that starts in sight, else the one cut by the view's top
  const top = v.getBoundingClientRect().top, foot = top + v.clientHeight;
  let best = null, at = Infinity, cut = null;
  for (const n of [...$("#subscriptionUsage").children, ...[...pane.children].filter((c) => c.id !== "subscriptionUsage")]) {
    if (!n.offsetParent) continue;
    const r = n.getBoundingClientRect();
    if (r.bottom <= top + 1 || !r.height || r.top >= foot) continue;
    if (r.top >= top - 0.5) { if (r.top < at) { at = r.top; best = n; } } else if (!cut || r.top > cut.getBoundingClientRect().top) cut = n;
  }
  return best || cut;
}, true);

// The Overview's lists — Agents, Models, Accounts, Gateway keys — each fold
// away under their heading (#2378: 日常看账号维度较多，都要拉到最底下), and
// stay folded across a reload (magpie.usageFolded, the folded ones' names).
let usageFolded = new Set();
try { usageFolded = new Set(JSON.parse(localStorage.getItem("magpie.usageFolded") || "[]")); } catch {}
const USAGE_FOLDS = { agents: ["usageAgents", "usageAgentsHid"], models: ["usageModels"], accounts: ["usageAccounts"], keys: ["usageKeys"] };
const USAGE_FOLD_TITLES = {
  agents: ["Show the agents", "Fold the agents away"],
  models: ["Show the models", "Fold the models away"],
  accounts: ["Show the accounts", "Fold the accounts away"],
  keys: ["Show the gateway keys", "Fold the gateway keys away"],
};
function mountUsageFolds() {
  // how the allowances are shown, and their alerts, are set in
  // Settings › Allowances
  const toSet = $("#usageToSet");
  if (toSet) toSet.onclick = (e) => openSettingsAt(e, "usage", "#quotaLeftRow");
  for (const b of $$("#usagePane .row-head .fold[data-fold]")) {
    b.append(svg(CHEV_R, 11, 1.6));
    b.after(el("span", "grow us-sort-gap"), usageSortPick(b.dataset.fold));
    b.onclick = () => {
      const id = b.dataset.fold;
      if (usageFolded.has(id)) usageFolded.delete(id); else usageFolded.add(id);
      try { localStorage.setItem("magpie.usageFolded", JSON.stringify([...usageFolded])); } catch {}
      showUsageFolds();
      backToReader($("#view-usage"));
    };
  }
  showUsageFolds();
}
// a folded list is out of sight by its class, so the page's own hidden
// (no calls, no accounts) is left as it is
function showUsageFolds() {
  for (const b of $$("#usagePane .row-head .fold[data-fold]")) {
    const id = b.dataset.fold, folded = usageFolded.has(id);
    b.setAttribute("aria-expanded", String(!folded));
    b.title = t(USAGE_FOLD_TITLES[id][folded ? 0 : 1]);
    // a folded list has nothing to order
    const pick = b.parentElement.querySelector(".us-sort");
    if (pick) pick.hidden = folded;
    for (const box of USAGE_FOLDS[id]) $("#" + box)?.classList.toggle("folded", folded);
  }
}

// The Overview's lists are a ranking (onducoder on X: 能为 agent、模型、
// 网关密钥、账号的消耗量增加一个排序): most tokens first, as the server
// sends them, or by cost, by calls or by name, a pick at the right of each
// list's heading, kept across a reload (magpie.usageSort, a list's name to
// its order). Tokens count as the tokens tile counts them, the cache in or
// out; an unpriced row's cost is unknown and goes last by cost.
const USAGE_SORTS = [["tokens", "Tokens"], ["cost", "Cost"], ["calls", "Calls"], ["name", "Name"]];
let usageSort = {};
try { usageSort = JSON.parse(localStorage.getItem("magpie.usageSort") || "{}") || {}; } catch {}
const usageSortOf = (id) => USAGE_SORTS.some(([v]) => v === usageSort[id]) ? usageSort[id] : "tokens";
function usageSorted(groups, id) {
  const by = usageSortOf(id);
  // the server sends each list most tokens first (cache left out)
  if (by === "tokens" && !usageWithCache) return groups;
  const name =(g) => g.name || g.id || "";
  const cost = (g) => typeof g.cost === "number" && !(g.unpriced && !g.cost) ? g.cost : -1;
  const key = { tokens: (g) => usageTokens(g), cost, calls: (g) => g.calls || 0 }[by];
  return [...groups].sort((a, b) => {
    if (by === "name") return !a.name - !b.name || byWords(name(a), name(b), { numeric: true, sensitivity: "base" });
    return key(b) - key(a) || usageTokens(b) - usageTokens(a) || (b.calls || 0) - (a.calls || 0);
  });
}
function usageSortPick(id) {
  const b = el("button", "us-sort");
  b.type = "button";
  b.dataset.sort = id;
  b.setAttribute("aria-haspopup", "menu");
  const paint = () => {
    const by = usageSortOf(id);
    b.replaceChildren(el("span", "", t(USAGE_SORTS.find(([v]) => v === by)[1])), svg(CHEV, 10, 1.6));
  };
  paint();
  b.title = t("Order this list");
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, USAGE_SORTS.map(([v, name]) => ({ v, name, note: "" })), usageSortOf(id), (v) => {
      if (v === "tokens") delete usageSort[id]; else usageSort[id] = v;
      try { localStorage.setItem("magpie.usageSort", JSON.stringify(usageSort)); } catch {}
      paint();
      if (usage) renderUsage();
    }, "Order by", "sess-menu", "right");
  };
  return b;
}

// usageParts: a line of counts, each kept whole in a span of its own and
// " · " between them, where the line may wrap ("{a} in · {b} out" is two)
function usageParts(texts) {
  const out = [];
  for (const x of texts.flatMap((s) => s.split(" · "))) out.push(...(out.length ? [" · "] : []), el("span", "", x));
  return out;
}

// The Usage pages' token totals count what went in and out; the cache's
// tokens, read and written, can be counted in them too (#2378), as the
// Requests tab's total always has them — the Overview's tiles, chart and
// lists and, since #2591, the Sessions tab's alike. Kept as the reader
// left it (magpie.usageWithCache).
let usageWithCache = false;
try { usageWithCache = localStorage.getItem("magpie.usageWithCache") === "1"; } catch {}
const cacheOf = (x) => (x.cache_read || 0) + (x.cache_write || 0);
const usageTokens = (x) => tokensOf(x) + (usageWithCache ? cacheOf(x) : 0);
// the tokens tile's label: a pop-up of the two ways to count
function usageTokensPick() {
  const b = el("button", "kpi-pick");
  b.type = "button";
  b.setAttribute("aria-haspopup", "menu");
  b.append(el("span", "", t(usageWithCache ? "tokens with cache" : "tokens")), svg(CHEV, 10, 1.6));
  b.title = t("Count the cache's tokens in the totals, or leave them out");
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, [
      { v: "", name: "Without cache", note: "Input and output" },
      { v: "1", name: "With cache", note: "Cache read and written counted too" },
    ], usageWithCache ? "1" : "", (v) => {
      usageWithCache = v === "1";
      try { localStorage.setItem("magpie.usageWithCache", usageWithCache ? "1" : "0"); } catch {}
      // the tab it was picked on follows; the pick lives on the Overview's
      // and the Sessions tab's tokens tiles (#2591)
      (usageTab === "sessions" ? renderSessions : renderUsage)();
      // and the account cards' whole-window estimates (holdsLine)
      if (usageTab !== "sessions" && quotas) renderQuotas();
    }, "Token totals", "sess-menu");
  };
  return b;
}

// holdsLine: a window's whole (WindowHolds), how in its tooltip. With a
// baseCost (#5861, no long-context premium) its figure switches every card.
let holdsBase = kept("holdsBase", false);
// an estimate's cost, whole from 100 up: its cents would claim a precision
// the estimate hasn't
const wholeCost = (c, prov) => fmtCost({ cost: c }, prov).replace(/\d{3,}\.\d+/, (n) => Math.round(n));
function holdsCostText(h, prov) {
  const c = wholeCost(holdsBase ? h.baseCost : h.cost, prov);
  return holdsBase ? t("≈ {cost} base", { cost: c }) : t("≈ {cost} API", { cost: c });
}
function holdsLine(h, prov) {
  const cost = (c) => wholeCost(c, prov);
  const line = el("span", "quota-holds");
  // its API price, unless Settings' card details leave it off (cardHide);
  // the tooltip still says it
  const priced = h.priced && !cardHide.includes("cost");
  const r = h.routed || {};
  // with the tokens tiles' "with cache" pick, the cache's tokens, read and
  // written, scaled by the same share used (Anotiaww on X)
  const cache = usageWithCache && h.used > 0 ? Math.round(((r.cacheRead || 0) + (r.cacheWrite || 0)) * 100 / h.used) : 0;
  const tokens = fmtN(h.tokens + cache);
  line.append(el("span", "", t(usageWithCache ? "Whole ≈ {n} tokens with cache" : "Whole ≈ {n} tokens", { n: tokens }) + (priced ? " ·" : "")));
  const two = priced && h.baseCost > 0;
  if (two) {
    const b = el("button", "quota-holds-cost", holdsCostText(h, prov));
    b.type = "button";
    b._holds = h;
    b._prov = prov;
    b.onclick = (e) => {
      e.preventDefault();
      e.stopPropagation();
      holdsBase = !holdsBase;
      keep("holdsBase", holdsBase);
      for (const o of document.querySelectorAll(".quota-holds-cost")) if (o._holds) o.textContent = holdsCostText(o._holds, o._prov);
    };
    line.append(" ", b);
  } else if (priced) line.append(" ", el("span", "", "≈ " + cost(h.cost)));
  // the last figure told before the window ran out, kept once its calls
  // may have been paid from credits or a bonus instead (Norethcy on X),
  // says when it was reckoned
  if (h.asOf) {
    const last = line.lastChild;
    if (last.nodeType === 1 && last.tagName === "SPAN") last.textContent += " ·";
    else line.append(" ·");
    line.append(" ", el("span", "", t("as of {at}", { at: quotaCycleDate(h.asOf) })));
  }
  line.title = [
    ...(h.asOf ? [t("Reckoned {at}, before the window ran out: calls since may have been paid from credits, a bonus or extra usage, so they aren't in it", { at: quotaCycleDate(h.asOf) })] : []),
    usageWithCache ? (h.priced ? t("The whole window ≈ {tokens} tokens, cache read and written included, ≈ {cost} at API list prices", { tokens, cost: cost(h.cost) })
      : t("The whole window ≈ {tokens} tokens, cache read and written included; some of its models have no API price", { tokens }))
      : h.priced ? t("The whole window ≈ {tokens} tokens of input and output, ≈ {cost} at API list prices", { tokens, cost: cost(h.cost) })
      : t("The whole window ≈ {tokens} tokens of input and output; some of its models have no API price", { tokens }),
    ...(two ? [
      t("≈ {cost} at base rates, without long-context premiums: for comparing cycles", { cost: cost(h.baseCost) }),
      t("Neither is an official dollar allowance or a fixed quota; click the figure to switch"),
    ] : []),
    t("Reckoned from what magpie routed through this account in this window: {tokens} tokens in {calls} calls, {cache} cache reads, over the {used} the vendor says is used", { tokens: fmtN(r.tokens || 0), calls: r.calls || 0, cache: fmtN(r.cacheRead || 0), used: Math.round(h.used) + "%" }),
    t("Only magpie's calls are counted: if this account is also used elsewhere, this reads low"),
    t("A heavier model fills a window sooner: this holds for the models used so far"),
  ].join("\n");
  return line;
}

// holdsWhy: why a whole isn't told (provider.Holds*); one not listed says nothing.
const holdsWhy = {
  low: () => t("Under {n}% of it is used: a rounded share that small is too coarse to scale up", { n: 5 }),
  clock: () => t("Its reset time isn't known, so neither is when it began"),
  span: () => t("How long it runs isn't known, so neither is when it began"),
  log: () => t("It began before magpie's request log, so some of its calls weren't seen"),
  none: () => t("magpie hasn't routed a call through this account in it yet"),
  credits: () => t("A call in it may have been paid from credits or extra usage, not from the window"),
};
// holdsUnknownLine: a window whose whole the server couldn't reckon
// (#2045): "not enough data", muted, and why in its tooltip, where it said
// nothing before and a reader couldn't tell a gap from a fault.
function holdsUnknownLine(why) {
  const line = el("span", "quota-holds-why", t("Whole: not enough data"));
  line.title = t("The whole window can't be estimated from magpie's calls yet") + "\n" + holdsWhy[why]();
  return line;
}

// magpie's own requests (#1839): the ones it made by itself, not an agent —
// a routing group's classifier, a web search, an image description — which
// go to the same keys and accounts as the agents' and count against them,
// told apart wherever usage is shown: a mark on magpie's rows, and how many
// of a model's, a key's or an account's calls were its own. Only usage
// says them (here and ownline.js), and this file is loaded beside app.js in
// every window, so they live with it, out of the core's budget.
function ownWhy() {
  return t("Requests magpie made by itself, not an agent: a routing group's classifier, a web search, an image description, or the Plugins page's and the Library's listings translated. They count against the key or account like any other request.");
}
// ownAsk: what one of magpie's own requests was for, and the setting that
// picks its model or turns it off, null for an agent's. freefcw on X saw a
// request under Magpie's own requests translating the listings and asked
// what it was and where to turn it off: Settings › Models › Advanced ›
// Translation, which nothing on it named. r is a route or a ledger row:
// its kind is the one callKind tagged it with (the magpie-*/1
// User-Agents), and Magpie Memory's requests are agent "memory"'s.
// [Settings' tab, its row, the words after Settings › Models]
const OWN_ASKS = {
  translate: ["models", "#translateRow", "Advanced", "Translation"],
  group_draft: ["models", "#groupDraftRow", "Advanced", "Group drafting"],
  vision: ["models", "#visionRow", "Image recognition"],
  web_search: ["models", "#searcherRow", "Web search"],
  web_fetch: ["models", "#searchReaderRow", "Advanced", "Read pages with"],
};
function ownAsk(r) {
  // a page whose feature is switched off has no link
  const page = (v, name, then) => {
    const nav = $(`#nav button[data-view="${v}"]`);
    return nav && !featureHides(nav) ? { name, where: [nav.textContent.trim()], go: async () => { jumpFrom(v); if (await show(v) !== false) then?.(); } } : { name, where: [] };
  };
  // Magpie Memory's own: its name stands for the agent's id
  if (r?.agent === "memory") return { ...page("library", t("Memory"), () => magpie.call("library", "memory")), agent: true };
  if (!r?.kind || !/^magpie($|-)/.test(r.agent || "")) return null;
  const name = Object.hasOwn(REQUEST_KINDS, r.kind) ? t(REQUEST_KINDS[r.kind].name) : r.kind;
  // a group's classifier and review are set in its editor
  if (r.kind === "routing" || r.kind === "group_review") return page("groups", name);
  const a = OWN_ASKS[r.kind];
  return a ? { name, where: [t("Settings"), t("Models"), ...a.slice(2).map((w) => t(w))], go: (e) => openSettingsAt(e, a[0], a[1]) } : { name, where: [] };
}
// ownAskLink: the link to that setting, or null
function ownAskLink(own, cls) {
  if (!own?.where.length) return null;
  const b = el("button", "link " + (cls || ""), own.where.join(" › "));
  b.type = "button";
  b.title = t("Where its model is picked or it is turned off");
  b.onclick = (e) => { e.stopPropagation(); own.go(e); };
  return b;
}
// ownFoot: the context window's foot for one of magpie's own requests, null
// for an agent's: its feature's name put into the crumbs cr (for Magpie
// Memory's, in place of the agent), and the link to its setting
function ownFoot(r, cr) {
  const own = ownAsk(r);
  if (!own) return null;
  if (own.agent) cr[0] = own.name;
  else if (!cr.includes(own.name)) cr.splice(1, 0, own.name);
  return { link: ownAskLink(own, "ctx-own") };
}
window.ownAsk = ownAsk;
window.ownAskLink = ownAskLink;
window.ownFoot = ownFoot;
function ownBadge() {
  const b = el("span", "own-badge", t("magpie's own"));
  b.title = ownWhy();
  return b;
}

// The Agents list folds the clients that are small and idle into one
// Other row (WJaunita45604 on X: dozens of randomly named test clients of
// ~10K tokens each, every one a row laid out again at each refresh, slowed
// the page down). A client folds when it is past the 5 with the most
// tokens, under 1% of the period's tokens, and either has made no call in
// the last 3 days or is past the top 20; two or more fold, or none do.
// Their sum is the Other row's, so every total stays exact.
const USAGE_FOLD_TOP = 5, USAGE_FOLD_LONG = 20, USAGE_FOLD_SHARE = 0.01, USAGE_FOLD_IDLE = 3 * 864e5;
const USAGE_OTHER_PAGE = 100;
let usageOtherOpen = false, usageOtherShown = USAGE_OTHER_PAGE;
function usageFoldAgents(groups, total, now = Date.now()) {
  const rank = new Map([...groups].sort((a, b) => usageTokens(b) - usageTokens(a)).map((g, i) => [g, i]));
  const idle = (g) => {
    const at = Date.parse(g.last || "");
    return at > 0 && now - at >= USAGE_FOLD_IDLE;
  };
  const folds = (g) => {
    const i = rank.get(g);
    return i >= USAGE_FOLD_TOP && usageTokens(g) < USAGE_FOLD_SHARE * total && (i >= USAGE_FOLD_LONG || idle(g));
  };
  const folded = groups.filter(folds);
  if (folded.length < 2) return { kept: groups, folded: [] };
  return { kept: groups.filter((g) => !folds(g)), folded };
}
// a sum's histograms of its replies' own speeds and floors (usage.Rates)
// with another's counted in, for a row that adds rows up
function ledRatesPlus(a = {}, b) {
  const out = { s: { ...a.s }, f: { ...a.f } };
  for (const k in out) for (const bin in b[k]) out[k][bin] = (out[k][bin] || 0) + b[k][bin];
  return out;
}
// usageSum adds groups' counts up, as one group
function usageSum(groups) {
  const add = (s, g) => {
    for (const [k, v] of Object.entries(g)) {
      if (typeof v === "number") s[k] = (s[k] || 0) + v;
      else if (k === "own" && v) s.own = add(s.own || {}, v);
      // the speeds' histograms too: Other's speed is the median of all its
      // replies, not of their medians (#8806)
      else if (k === "rates" && v) s.rates = ledRatesPlus(s.rates, v);
    }
    return s;
  };
  return groups.reduce(add, {});
}

function renderUsage() {
  const u = usage;
  const view = $("#view-usage");
  redrawSpendCards();
  showUsageFolds();
  view.classList.remove("loading");
  view.removeAttribute("aria-busy");
  renderPeriod();
  if (!u.calls && u.unread) costUnread(u.unread);
  else costHead(fmtCost(u), u.unpriced ? unpricedCalls(u.unpriced) : "", unpricedCallsWhy(u.unpriced), (u.models || []).filter((g) => g.unpriced && (g.asked || g.model)).map((g) => ({ model: g.asked || g.model, n: usageTokens(g) })));

  const stats = $("#stats");
  stats.replaceChildren();
  const empty = !u.calls;
  // an empty period says the same itself, beside why it is empty; keep the
  // scope toggle visible when narrowed to "Through magpie" so the reader can
  // switch back to All even with 0 gateway calls
  $("#usageScopeBar").hidden = empty && usageVia === "all";
  placeUsageYear();
  $("#usageScope").hidden = empty;
  $("#chart").hidden = empty;
  for (const id of ["usageAgents", "usageModels"]) $("#" + id).hidden = empty;
  if (empty) $("#usageAgentsHid").hidden = true;
  for (const h of $$("#view-usage .row-head:not(#quotaHead, .plugin-panel > .row-head)")) h.hidden = empty;
  $("#usageKeysHead").hidden = $("#usageKeys").hidden = empty || !u.callerKeys?.length;
  // each subscription account's share, by the account that answered (#557)
  $("#usageAccountsHead").hidden = $("#usageAccounts").hidden = empty || !u.accounts?.length;
  if (empty) {
    stats.classList.add("empty");
    const none = noCallsIn(period);
    const why = usageVia === "all"
      ? t("Calls through magpie and agents' own session files are counted here.")
      : t("Calls through magpie are counted here. Agents' own calls are under Requests › not through magpie.");
    stats.append(el("div", "none", u.unread ? logUnread(u.unread) : t(none, { n: periodHours(period) }) + " " + why));
    if (!u.unread) readsNote(stats);
    $("#usageNote").textContent = "";
    $("#usageClear").hidden = true;
    $("#usageRecap").hidden = true;
    return;
  }
  stats.classList.remove("empty");
  recapButton();
  const tile = (n, label, sub, title) => {
    const t = el("div", "kpi");
    if (title) t.title = title;
    t.append(el("b", "", n), typeof label === "string" ? el("span", "", label) : label);
    // a line in parts keeps each whole, wrapping between them rather than
    // cutting the last off
    if (Array.isArray(sub)) {
      const s = el("small", "parts");
      s.append(...usageParts(sub));
      t.append(s);
    } else if (sub) t.append(el("small", "", sub));
    stats.append(t);
  };
  tile(fmtN(usageTokens(u)), usageTokensPick(), [t("{a} in · {b} out", { a: fmtN(u.input), b: fmtN(u.output) }), ...(usageWithCache && cacheOf(u) ? [t("{a} cache", { a: fmtN(cacheOf(u)) })] : [])]);
  // cache reads are billed at a fraction of input, so how much of the prompt
  // came from cache is the number that explains the bill; input here already
  // excludes the cached tokens, read and written (the gateway subtracts
  // them), so what was written counts in the prompt too: left out, a prompt
  // written to the cache again at every turn showed a rate near 100%. The
  // written count is secondary and only fits in the tooltip.
  // a vendor that counts no cache (cache_unknown) is left out (#3464)
  const hitRate = cacheHitOf(u);
  const hit = u.cache_read && hitRate !== null ? t("hit rate {p}", { p: hitPct(hitRate) }) : "";
  tile(fmtN(u.cache_read), t("cache read"), hit, tipOf(hit && cacheHitTip(u), u.cache_write ? t("{n} written", { n: fmtN(u.cache_write) }) + cacheTTLs(u, fmtN) : ""));
  tile(fmtN(u.reasoning), t("reasoning"), t("inside output"));
  tile(String(u.calls), t(u.calls === 1 ? "call" : "calls"), [u.credited ? ledCredits(u).textContent : "", u.errors ? t("{n} failed", { n: u.errors }) : "", u.retried ? t("{n} answered on a retry", { n: u.retried }) : "", u.canceled ? t("{n} canceled", { n: u.canceled }) : "", u.unpriced ? unpricedCalls(u.unpriced) : ""].filter(Boolean).join(" · "), u.unpriced ? unpricedCallsWhy(u.unpriced) : "");

  // the timeline: one bar per hour, day or week; output sits on top of input
  const chart = $("#chart");
  chart.replaceChildren();
  const bars = el("div", "bars");
  const peak = Math.max(1, ...u.series.map(usageTokens));
  const labels = el("div", "labels");
  const n = u.series.length;
  const every = n <= 8 ? 1 : n <= 31 ? Math.ceil(n / 6) : Math.ceil(n / 5);
  // the day in the reader's language (the label comes as "Sep 5" in every one)
  const dayOf = (p) => u.bucket === "hour" || !p.time ? p.label : new Date(p.time).toLocaleDateString(intlLang(), { month: "short", day: "numeric" });
  u.series.forEach((p, i) => {
    const b = el("div", "bar");
    const inp = el("i", "in"), out = el("i", "out");
    // counted with the cache, its tokens are in the prompt's part
    inp.style.height = (100 * (usageTokens(p) - p.output) / peak).toFixed(1) + "%";
    out.style.height = (100 * p.output / peak).toFixed(1) + "%";
    b.append(out, inp);
    const when = u.bucket === "hour" ? `${p.label}:00` : u.bucket === "week" ? t("week of {label}", { label: dayOf(p) }) : dayOf(p);
    b.title = p.calls ? t(p.calls === 1 ? "{when} · {tokens} tokens · {n} call" : "{when} · {tokens} tokens · {n} calls", { when, tokens: fmtN(usageTokens(p)), n: p.calls }) + (fmtCost(p) ? " · " + fmtCost(p) : "") : t("{when} · nothing", { when });
    bars.append(b);
    const last = i === n - 1 && (n - 1) % every >= every / 2;
    labels.append(el("span", "", i % every === 0 || last ? dayOf(p) : ""));
  });
  chart.append(el("div", "peak", fmtN(peak)), bars, labels);
  fitChartLabels();

  const total = Math.max(1, usageTokens(u));
  // list draws a list's rows anew; more adds what follows them while the
  // logos drawn before are still kept
  const list = (id, groups, act, more) => {
    const box = typeof id === "string" ? $("#" + id) : id;
    keepIcons(box); // a logo made again blinks (keepIcons)
    box.replaceChildren();
    for (const g of groups) box.append(row(id, g, act));
    if (more) more(box);
    keptIcons = null;
    return box;
  };
  // a model's or an account's cache read for under half of its prompt,
  // over five calls or more, is drawn red (KaCli on Discord): a provider
  // whose cache works reads most of an agent's prompt back, so under half
  // is a cache that isn't working, and the prompt is billed in full. Fewer
  // calls are a conversation's first turns, which only write it. A
  // decision model's (System One's) short asks are left out: they are
  // meant to be cached little
  const lowHit = (id, g, h) => {
    if (h >= 0.5 || g.calls < 5 || id !== "usageModels" && id !== "usageAccounts") return false;
    const p = provById(g.provider);
    return !p || !(decideOnly(p) || g.model && decidesModel(p, g.model));
  };
  const row = (id, g, act) => {
    const r = el("div", "row stat us-bars");
    r.dataset.id = g.id || "";
    r.append(icon(g.icon || "generic"));
    const who = el("div", "who");
    // a gateway key's name is the user's own label (own-name), not an
    // account Hide accounts hides
    // so is the name the user gave an account (Name is AccountShownOf)
    const own = id === "usageKeys" || id === "usageAccounts" && !!g.account && !!accountNameOf(provById(g.provider), g.account);
    who.append(el("div", "name" + (g.name ? own ? " own-name" : id === "usageAccounts" && g.account ? " acct-raw" : "" : " faint"), g.name || t("account not recorded")));
    const sub = [];
    if (g.sub) sub.push(g.provider === "session-unknown" && g.sub === "Local session" ? t("Local session") : g.sub);
    sub.push(t(g.calls === 1 ? "{n} call" : "{n} calls", { n: g.calls }));
    // what the calls cost in their plan's credits, as the replies said
    // (WorkBuddy's 积分): an account's, a model's, an agent's (lcyksp
    // on Discord), not only their tokens
    if (g.credited) sub.push(ledCredits(g).textContent);
    // magpie's own calls apart from the agents' (#1839): magpie's row
    // says it is, and a model's, a key's or an account's how many of
    // its calls were
    if (id === "usageAgents" && g.id === "magpie") who.firstChild.append(ownBadge());
    else if (g.own?.calls) sub.push(ownCalls(g.own.calls));
    if (g.errors) sub.push(t("{n} failed", { n: g.errors }));
    // of those, the replies magpie ended stuck in a loop (#1858)
    if (g.loops) sub.push(t("{n} looped", { n: g.loops }));
    if (g.retried) sub.push(t("{n} answered on a retry", { n: g.retried }));
    // how long the streamed replies took to begin, and how fast they
    // wrote after (#196)
    if (g.timed) {
      sub.push(t("TTFT {ms}", { ms: ledTook(Math.round(g.ttft_ms / g.timed)) }));
    }
    const gs = ledGroupSpeed(g);
    if (gs) sub.push(gs.text);
    const subLine = el("div", "sub", sub.join(" · "));
    if (g.own?.calls) subLine.title = ownWhy();
    who.append(subLine);
    r.append(who);
    const share = el("div", "share");
    const fill = el("i");
    fill.style.width = Math.max(1.5, 100 * usageTokens(g) / total).toFixed(1) + "%";
    share.append(fill);
    share.title = t("{n}% of tokens", { n: Math.round(100 * usageTokens(g) / total) });
    r.append(share);
    const num = el("div", "num");
    // how much of its prompt came from the cache, counted as the cache
    // read tile counts it (#925)
    const hitRate = cacheHitOf(g);
    const hit = g.cache_read && hitRate !== null ? t("hit rate {p}", { p: hitPct(hitRate) }) : "";
    const small = el("small", "", t("{a} in · {b} out", { a: fmtN(g.input), b: fmtN(g.output) }) + (g.cache_read ? " · " + t("{n} cached", { n: fmtN(g.cache_read) }) : ""));
    if (hit) small.append(" · ", el("span", lowHit(id, g, hitRate) ? "us-hit-low" : "", hit));
    num.append(el("b", "", fmtN(usageTokens(g))), Object.assign(small, { title: hit && cacheHitTip(g) }));
    r.append(num);
    r.append(el("div", "cost", fmtCost(g, g.provider) || ""));
    if (act) act(r, g);
    return r;
  };
  // a client hidden from the Agents list (ikunbots on X: curl,
  // Go-http-client, python-httpx beside the agents in use) is left out of
  // it, and only of it: the totals, the chart and every share above still
  // count its calls. One line under the list says how many, and opens them.
  const hid = new Set(state.settings?.usageAgentsHidden || []);
  const agents = usageSorted(u.agents, "agents");
  const hidden = agents.filter((g) => hid.has(g.id));
  const agentAct = (r, g) => {
    r.classList.add("acts");
    const b = el("button", "icon us-more");
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-label", t("Actions for {name}", { name: g.name || g.id }));
    b.append(svg(DOTS, 14, 2.2));
    // a client magpie doesn't know can be counted as one of the agents
    // it does (#1958, NorethSea): a bridge that starts Codex under a name
    // of its own; the agent counting one has it put back on its own
    const counted = Object.entries(state.settings?.clientAgents || {}).filter(([, as]) => as === g.id).map(([c]) => c);
    const menu = () => {
      const again = agentMenu?.anchor === b;
      closeAgentMenu();
      if (again) return;
      openRowMenu(b, [
        ...(countable(g.id) ? [{ name: "Count as an agent…", icon: COUNT_AS, run: () => pickCountAs(b, g) }] : []),
        ...counted.map((c) => ({ name: t("Count {client} on its own", { client: c }), icon: COUNT_BACK, run: () => countClientAs(c, "") })),
        { name: "Hide from this list", icon: EYE_OFF, sep: countable(g.id) || counted.length > 0, run: () => hideUsageAgent(g.id, true) },
        ...(hidden.length ? [{ name: t("Show {n} Hidden", { n: hidden.length }), literal: true, icon: EYE, sep: true, run: (e) => openHidden(e, "usageAgentsHid", () => { usageHidOpen = true; renderUsage(); }) }] : []),
      ]);
    };
    if (counted.length) {
      const sub = r.querySelector(".who .sub");
      sub.textContent = t("with {clients}", { clients: counted.join(", ") }) + " · " + sub.textContent;
    }
    b.onclick = (e) => { e.stopPropagation(); menu(); };
    r.oncontextmenu = (e) => { e.preventDefault(); menu(); };
    r.querySelector(".share").after(b);
  };
  // the small clients idle for days fold into one Other row at the
  // list's foot (usageFoldAgents), drawn only while it is open
  const { kept, folded } = usageFoldAgents(agents.filter((g) => !hid.has(g.id)), total);
  if (!folded.length) usageOtherOpen = false;
  list("usageAgents", kept, agentAct, (box) => {
    if (!folded.length) return;
    // a page at a time: every row drawn is laid out again at each refresh.
    // The folded rows are made before the Other row, so their logos are
    // the ones kept from the last draw
    let inner = null;
    if (usageOtherOpen) {
      const shown = folded.slice(0, usageOtherShown);
      inner = el("div", "us-folded");
      for (const g of shown) inner.append(row("usageAgents", g, agentAct));
      if (folded.length > shown.length) {
        const more = el("button", "text us-folded-more", t("Show {n} more", { n: folded.length - shown.length }));
        more.type = "button";
        more.onclick = (e) => { e.stopPropagation(); usageOtherShown += USAGE_OTHER_PAGE; renderUsage(); };
        inner.append(more);
      }
    }
    const other = row("usageAgents", { ...usageSum(folded), id: "", name: t("Other"), sub: t(folded.length === 1 ? "{n} client" : "{n} clients", { n: folded.length }), icon: "generic" });
    other.classList.add("us-other");
    const chev = el("span", "us-other-chev");
    chev.append(svg(CHEV_R, 11, 1.6));
    other.firstChild.replaceWith(chev);
    other.tabIndex = 0;
    other.setAttribute("role", "button");
    other.setAttribute("aria-expanded", String(usageOtherOpen));
    other.title = t("Clients under 1% of the tokens, idle for 3 days or past the top 20. Their calls still count in every total.");
    const flip = () => {
      usageOtherOpen = !usageOtherOpen;
      usageOtherShown = USAGE_OTHER_PAGE;
      renderUsage();
      $("#usageAgents .us-other")?.focus({ preventScroll: true });
    };
    other.onclick = flip;
    other.onkeydown = (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); flip(); } };
    box.append(other);
    if (inner) box.append(inner);
  });
  const hb = $("#usageAgentsHid");
  hb.hidden = !hidden.length;
  if (!hidden.length) usageHidOpen = false;
  const line = hb.querySelector(".us-hidline"), hl = hb.querySelector(".list");
  line.replaceChildren(el("span", "", t("{n} hidden", { n: hidden.length })), svg(CHEV, 11, 1.6));
  line.title = t("Hidden from this list only: their calls still count in the totals and the chart. Click to see them.");
  line.setAttribute("aria-expanded", String(usageHidOpen));
  line.onclick = () => { usageHidOpen = !usageHidOpen; renderUsage(); };
  hl.hidden = !usageHidOpen;
  list(hl, usageHidOpen ? hidden : [], (r, g) => {
    r.classList.add("hid", "acts");
    const b = el("button", "text us-unhide", t("Unhide"));
    b.type = "button";
    b.onclick = (e) => { e.stopPropagation(); hideUsageAgent(g.id, false); };
    r.append(b);
  });
  // a model's usage cleared (CrazyMouse_TT on X: a local model deployed
  // again, its requests, speed and cache wanted from nothing)
  list("usageModels", usageSorted(u.models, "models"), (r, g) => {
    if (!g.model) return;
    r.classList.add("acts");
    const b = el("button", "icon us-more");
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-label", t("Actions for {name}", { name: g.name || g.model }));
    b.append(svg(DOTS, 14, 2.2));
    const menu = () => {
      const again = agentMenu?.anchor === b;
      closeAgentMenu();
      if (again) return;
      // a router's row (auto → the model it picked) prices and clears
      // the router's calls: they were made, and are priced, under it
      const asked = g.asked ? { ...g, model: g.asked, name: g.asked } : g;
      openRowMenu(b, [{ name: "Set price…", icon: PRICE_TAG, run: () => setModelPrice(asked.model) }, { name: "Clear usage…", icon: USAGE_CLEAR, run: () => clearUsage(asked) }]);
    };
    b.onclick = (e) => { e.stopPropagation(); menu(); };
    r.oncontextmenu = (e) => { e.preventDefault(); menu(); };
    r.querySelector(".share").after(b);
  });
  list("usageAccounts", usageSorted(u.accounts || [], "accounts"));
  list("usageKeys", usageSorted(u.callerKeys || [], "keys"));
  usageLineUp();
  $("#usageNote").textContent = (u.unread ? logUnread(u.unread) + " " : "") + t(usageVia === "all"
    ? "Counted from gateway usage reports and agents' own session files · {path}"
    : "Counted from the providers' own usage reports on every call through the gateway · {path}", { path: u.path });
  const clear = $("#usageClear");
  clear.hidden = false;
  clear.onclick = () => clearUsage();
  // the account cards say how many of this period's requests were
  // magpie's own (ownLine), which they could only once the summary came
  if (quotas && (u.accounts?.some((g) => g.own?.calls) || $("#subscriptionUsage .quota-own"))) renderQuotas();
}

// The entry does not depend on the selected period. Nothing in the
// player, including the year-long read, is loaded on an Overview poll.
function usageReviewYear(d = new Date()) {
  return d.getFullYear() - (d.getMonth() === 0 ? 1 : 0);
}

let usageStoryRun, usageReviewAsked = false;
function closeUsageStory() {
  usageStoryRun?.abort();
  usageStoryRun = null;
  $("#usageStory")?.classList.remove("busy");
}

async function playUsageYear(year) {
  if (usageStoryRun) return;
  const run = usageStoryRun = new AbortController();
  const b = $("#usageStory");
  b.classList.add("busy");
  try {
    const story = await import(new URL("plugins/usage/annual/open.js", document.baseURI).href);
    if (run.signal.aborted) return;
    b.classList.remove("busy");
    await story.open(year, run.signal, (shown, summary) => {
      if (shown === usageReviewYear()) b.querySelector("small").textContent = summary;
    });
  } catch (err) {
    if (!run.signal.aborted) statusErr(err);
  } finally {
    if (usageStoryRun === run) closeUsageStory();
  }
}

// Keep the link outside the scope bar when the current period is empty.
function placeUsageYear() {
  const strip = $("#usageYear"), bar = $("#usageScopeBar");
  if (strip.classList.contains("small") && !bar.hidden) {
    if (strip.parentNode !== bar) bar.insertBefore(strip, $("#usageVia"));
  } else if (strip.parentNode === bar) $("#usagePane").prepend(strip);
}

function renderUsageYear() {
  const strip = $("#usageYear"), play = $("#usageStory"), fold = $("#usageYearFold");
  const year = usageReviewYear();
  strip.hidden = false;
  strip.classList.toggle("small", kept("usageYearFold", 0) === year);
  placeUsageYear();
  if (strip.dataset.year !== String(year)) play.querySelector("small").textContent = "";
  strip.dataset.year = year;
  const title = t("{year} in review", { year });
  play.querySelector("b").textContent = title;
  play.ariaLabel = title + " · " + t("Play recap");
  play.onclick = () => playUsageYear();
  fold.title = fold.ariaLabel = t("Collapse the recap");
  fold.onclick = () => {
    keep("usageYearFold", year);
    strip.classList.add("small");
    placeUsageYear();
    play.focus({ preventScroll: true });
  };
}

// recapButton shows the Overview's way to its year in review (0x0717_ on
// X), the sheet recap.js draws, imported the first time it is pressed
let recapAsked = null;
function recapButton() {
  const b = $("#usageRecap");
  const title = t("{year} in review", { year: usageReviewYear() });
  b.title = b.ariaLabel = title + " · " + t("View yearly totals");
  b.hidden = false;
  b.onclick = (e) => {
    e.stopPropagation();
    recapAsked ||= import(new URL("plugins/usage/recap.js", document.baseURI).href).catch((err) => { recapAsked = null; throw err; });
    recapAsked.then(() => window.usageRecap.open(b), statusErr);
  };
}

// clearUsage clears the Usage page's figures, after the reader confirms:
// one model's (g, from the Models list) or everything's (no g). The calls
// up to now stop being counted on the usage pages, here and on the
// computers this one syncs with; the request log keeps them, so a key's
// spending limit and the allowances still count them
// (settings.UsageCleared).
const USAGE_CLEAR = "M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5M7 7v3.5M9 7v3.5";
async function clearUsage(g) {
  const ok = await confirmAction(
    g ? t("Clear the usage of {model}?", { model: g.name || g.model }) : t("Clear all usage?"),
    (g
      ? t("Every call to {model} at {provider} so far stops being counted on the Usage page: its requests, tokens, cost, speed and cache, in every period, on this computer and those it syncs with.", { model: g.name || g.model, provider: ((g.provider === "session-unknown" && g.sub === "Local session" ? t("Local session") : g.sub) || g.provider || "").split(" · ")[0] })
      : t("Every call so far stops being counted on the Usage page: the requests, tokens, cost, speed and cache of every agent and model, in every period, on this computer and those it syncs with."))
      + " " + t("Gateway keys' spending limits and the allowances still count these calls. This can't be undone."),
    t("Clear"),
  );
  if (!ok) return;
  try {
    await api("usage/clear", g ? { provider: g.provider || "", model: g.model } : {});
    status(g ? t("The usage of {model} is cleared", { model: g.name || g.model }) : t("All usage is cleared"), "ok");
    ledger = null;
    await loadUsage();
  } catch (e) {
    status(e.message, "err");
  }
}

// setModelPrice: a model's price from any provider (*/model), from its row
// on the Usage page (soilzhu80 on X): a model an agent ran is often in no
// provider's list, so no provider's Model settings can price it. Empty
// boxes take the maker's list price, shown greyed; Restore default takes
// the set price away. The pages count past calls at it too.
const PRICE_TAG = "M8.5 2.5H13.5V7.5L7.5 13.5L2.5 8.5ZM10.8 5.2h.01";
async function setModelPrice(model) {
  let now;
  try { now = await api("model-price?model=" + encodeURIComponent(model)); } catch (e) { return status(e.message, "err"); }
  const shown = (n) => String(Math.round(n * 1e6) / 1e6);
  const ed = el("div", "editor price-ask");
  const head = el("div", "ehead");
  head.append(el("b", "", t("Price of {model}", { model })));
  ed.append(head, el("p", "lib-confirm", t("What {model} costs from every provider that has no price of its own for it. The Usage and Sessions pages count its calls at it, past ones too.", { model })));
  const box = el("div", "price-ask-parts");
  box.append(el("span", "price-ask-unit", t("Price, $ / 1M tokens")));
  // what an empty box counts at, shown greyed: the maker's list price,
  // else the price of the model it is counted like, its cache read and
  // write too (StudyingPython on X)
  const base = now.maker || now.like?.price || null;
  const cells = [["input", "Input"], ["output", "Output"], ["cache_read", "Cache read"], ["cache_write", "Cache write"]].map(([k, l]) => {
    const part = el("label", "mpart");
    const i = input(now.price ? shown(now.price[k]) : "", base ? shown(base[k] || 0) : "");
    i.inputMode = "decimal";
    i.dataset.part = k;
    part.append(el("span", "", t(l)), i);
    box.append(part);
    return i;
  });
  const bad = el("p", "hint price-ask-bad");
  bad.hidden = true;
  const send = async (price, said, like) => {
    try {
      await api("model-price", like === undefined ? { model, price } : { model, like });
      closeConfirmAsk();
      status(said, "ok");
      ledger = null;
      loadUsage();
    } catch (e) { bad.textContent = e.message; bad.hidden = false; }
  };
  // a model no list prices, often a relay's renaming of a known one
  // (Kelen_Yc on X: gemini-4-neon-cc-format), can be counted at a known
  // model's price: the likeliest one offered, any other searched for
  const likeRow = priceLikeRow(model, now, shown, (like) => send(undefined, t("{model} is counted at the price of {like}", { model, like }), like));
  ed.append(...(likeRow ? [likeRow] : []), box, bad);
  const go = el("button", "text primary", t("Save"));
  go.onclick = (e) => {
    e.stopPropagation();
    const typed = cells.map((i) => i.value.trim());
    if (typed.every((v) => !v)) return now.price ? send(null, t("{model} is counted at its list price again", { model })) : closeConfirmAsk();
    const price = {};
    for (const [n, i] of cells.entries()) {
      const k = i.dataset.part, v = typed[n] ? decimalOf(typed[n]) : base ? base[k] || 0 : n < 2 ? NaN : 0;
      if (!(v >= 0)) {
        bad.textContent = typed[n] || base ? t("A price is a number of dollars, 0 or more") : t("{id} has no list price: give its input and output prices", { id: model });
        bad.hidden = false;
        return i.focus(NO_SCROLL);
      }
      price[k] = v;
    }
    // a cache write taken from it takes its hour-long one with it
    if (!typed[3] && base?.cache_write_1h) price.cache_write_1h = base.cache_write_1h;
    send(price, t("{model} is counted at the price you set", { model }));
  };
  for (const i of cells) i.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") go.click(); else if (e.key === "Escape") closeConfirmAsk(); };
  const bar = el("div", "bar");
  if (now.price || now.like) {
    const back = el("button", "text", t("Restore default"));
    back.onclick = (e) => { e.stopPropagation(); send(null, t("{model} is counted at its list price again", { model })); };
    bar.append(back);
  }
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = (e) => { e.stopPropagation(); closeConfirmAsk(); };
  bar.append(el("span", "grow"), cancel, go);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  cells[0].focus(NO_SCROLL);
}

// priceLikeRow: the Set price sheet's way to count a model at a known
// model's price (provider.SetPriceLike): the model it is priced like now,
// or, while it has no price at all, the one it most likely is, a click
// away; Other model… searches every model its maker prices. null when the
// model has a price of its own or a list's.
let pricedModels = null;
function priceLikeRow(model, now, shown, link) {
  if (!now.like && (now.price || now.maker)) return null;
  const per = (p) => p ? "$" + shown(p.input) + " / $" + shown(p.output) : "";
  const row = el("div", "price-like");
  if (now.like) {
    row.append(el("span", "price-like-now", t("Counted at the price of {model}", { model: now.like.model })), el("span", "price-like-per", per(now.like.price)));
  } else if (now.likely) {
    const use = el("button", "text price-like-use", t("Use the price of {model}", { model: now.likely.model }));
    use.type = "button";
    use.append(el("span", "price-like-per", per(now.likely.price)));
    use.onclick = (e) => { e.stopPropagation(); link(now.likely.model); };
    row.append(use);
  }
  const other = el("button", "text price-like-other", t("Other model…"));
  other.type = "button";
  other.setAttribute("aria-haspopup", "menu");
  other.onclick = async (e) => {
    e.stopPropagation();
    if (other.classList.contains("open")) return closeProtoMenu();
    if (!pricedModels) {
      try {
        const got = await api("model-price/models");
        if (Array.isArray(got) && got.length) pricedModels = got;
      } catch {}
    }
    if (!pricedModels) return status(t("models.dev's list could not be read"), "warn");
    openProtoMenu(other, pricedModels.map((m) => ({ v: m.model, name: m.model, literalName: true, note: per(m.price), find: m.name || "" })),
      now.like?.model || "", (v) => link(v), "Count it at the price of", "sess-menu price-like-menu", "left", false, "Search models");
  };
  row.append(el("span", "grow"), other);
  return row;
}

// unpricedPick: the "N models unpriced" under a cost, a way to price them
// (oTcqqywFcEVlCqT on X: 31 of them, and only a right-click on a Models
// bar, for the six bars shown, could). models is [{model, n}], most tokens
// first: one opens its price, more a list of them to pick from, each to
// Set price… Each is priced at the id it is given, the one its page looks
// the price up by: the Overview's a model's own, namespace and all
// (qa-a/paperclip-qa, #9116), the Sessions page's the id after its last
// "/". The same id twice, the same model from two providers, is one.
function unpricedPick(b, models) {
  const byId = new Map();
  for (const m of models) {
    const id = m.model;
    if (id) byId.set(id, (byId.get(id) || 0) + (m.n || 0));
  }
  const list = [...byId].sort((x, y) => y[1] - x[1]);
  if (!list.length) return;
  b.setAttribute("aria-haspopup", list.length > 1 ? "menu" : "dialog");
  b.onclick = (e) => {
    e.stopPropagation();
    if (list.length === 1) return setModelPrice(list[0][0]);
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, list.map(([id, n]) => ({ v: id, name: id, literalName: true, note: n ? t("{n} tokens", { n: fmtN(n) }) : "" })), "",
      (id) => setModelPrice(id), "Set a price", "sess-menu", "left", false, list.length > 8 ? "Search models" : "");
  };
}

// countable is whether the Usage page's Agents list offers to count a
// client as an agent: one magpie doesn't know, not magpie's own (#1839)
// nor the calls that named no client.
const COUNT_AS = "M3 3v3.5A3.5 3.5 0 0 0 6.5 10H13M10 7l3 3-3 3";
// the same arrow turned back: a client counted as itself again
const COUNT_BACK = "M13 13V9.5A3.5 3.5 0 0 0 9.5 6H3M6 9 3 6l3-3";
function countable(id) {
  return !!id && id !== "other" && !/^magpie/i.test(id) && !(state.clients || []).some((a) => a.id === id);
}
// nameable is whether a request's caller can be given a name and an icon
// (settings.clientLooks): a client magpie doesn't know, "other" too (every
// caller magpie couldn't tell apart, TJHHHH on Discord), not one counted
// as an agent (r.client), whose agent's name stands
const nameable = (r) => !r.client && r.source !== "log" && (r.agent === "other" || countable(r.agent));
// lookEditor is the Agent row of a request's details while its caller is
// named: its icon, which opens the ways to pick one, its name, and Save.
// An empty name gives the caller back its own; Escape leaves it as it was.
function lookEditor(r, done) {
  const look = state.settings?.clientLooks?.[r.agent] || {};
  let pic = look.icon || "";
  const box = el("span", "who-edit");
  const face = el("button", "who-face");
  face.type = "button";
  face.title = t("Icon");
  face.setAttribute("aria-label", t("Icon"));
  const draw = () => face.replaceChildren(icon(pic || "generic"));
  draw();
  const name = el("input", "words");
  name.value = look.name || "";
  name.placeholder = r.agent;
  name.maxLength = 48;
  name.setAttribute("aria-label", t("Name"));
  const file = el("input");
  file.type = "file";
  file.accept = "image/png,image/jpeg,image/gif,image/webp,image/x-icon,image/svg+xml,.ico,.svg";
  file.hidden = true;
  file.onchange = async () => {
    const f = file.files[0];
    if (!f) return;
    try {
      // as base64 in JSON: the app's web view drops a File sent as the body
      const bytes = new Uint8Array(await f.arrayBuffer());
      let bin = "";
      for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
      pic = (await api("icons", { data: btoa(bin) })).icon;
      draw();
    } catch (e) {
      status(e.message, "err");
    }
  };
  face.onclick = (e) => {
    e.stopPropagation();
    openProtoMenu(face, [
      { v: "letter", name: "Letter icon", note: "The name's first letters on a coloured tile" },
      { v: "file", name: "Choose a picture…", note: "" },
      { v: "", name: "Default", note: "" },
    ], pic ? "\x01" : "", async (v) => {
      if (v === "file") return file.click();
      if (v !== "letter") return (pic = "", draw());
      try {
        pic = (await api("icons/url", { url: "", name: name.value.trim() || r.agent, base: "" })).icon;
        draw();
      } catch (err) {
        status(err.message, "err");
      }
    }, "Icon");
  };
  const save = el("button", "text action", t("Save"));
  save.type = "button";
  save.onclick = async (e) => {
    e?.stopPropagation();
    save.disabled = true;
    try {
      const s = await writingPrefs(api("usage/arrange", { look: { client: r.agent, name: name.value, icon: pic } }));
      state.settings = { ...state.settings, clientLooks: s.clientLooks || {} };
      const now = s.clientLooks?.[r.agent];
      r.agentName = now?.name || r.agent;
      r.icon = now?.icon || "generic";
      renderLedReq();
      loadUsage();
    } catch (err) {
      save.disabled = false;
      status(err.message, "err");
    }
  };
  name.onkeydown = (e) => {
    if (e.key === "Enter" && !e.isComposing) save.onclick(e);
    else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      done();
    }
  };
  box.append(face, name, save, file);
  requestAnimationFrame(() => name.focus());
  return box;
}
// pickCountAs opens the agents a client can be counted as, under its menu
// button.
function pickCountAs(anchor, g) {
  const opts = (state.clients || []).filter((a) => a.id !== "magpie").map((a) => ({ v: a.id, name: a.name, literalName: true, note: "" }));
  openProtoMenu(anchor, opts, "", (v) => countClientAs(g.id, v), "Count this client's calls as", "", "left", false, opts.length > 8 ? "Search agents…" : "");
}
// countClientAs counts a client's calls as an agent's on the Usage and
// Sessions pages, or on its own again (as ""), and draws the page again
// from the ledger read anew: the history is counted the new way too.
async function countClientAs(client, as) {
  try {
    const s = await writingPrefs(api("usage/arrange", { count: { client, as } }));
    state.settings = { ...state.settings, clientAgents: s.clientAgents || {} };
    status(as ? t("{client} is counted as {agent}", { client, agent: (state.clients || []).find((a) => a.id === as)?.name || as }) : t("{client} is counted on its own", { client }), "ok");
    await loadUsage();
  } catch (e) {
    status(e.message, "err");
  }
}

// openHidden opens a list's hidden ones from a row's menu (yuu003348 on
// Discord: 从概览中隐藏 后 无法取消隐藏): the line under the list, opened, with
// the keyboard on it, brought into sight when the menu's click asks
function openHidden(e, id, open) {
  open();
  const line = $("#" + id + " .us-hidline");
  if (!line || line.closest("[hidden]")) return;
  line.focus({ preventScroll: true });
  const box = $("#" + id), v = $("#view-usage"), r = box.getBoundingClientRect(), b = v.getBoundingClientRect();
  if ((r.top < b.top || r.bottom > b.bottom) && scrollOnPurpose(e, 400)) box.scrollIntoView({ block: "nearest" });
}

// hideUsageAgent takes a client out of the Usage page's Agents list, or
// puts it back: drawn at once, put back if the save fails. Its calls stay
// in the ledger and in every total.
async function hideUsageAgent(id, hide) {
  const prev = state.settings || {};
  const cur = (prev.usageAgentsHidden || []).filter((k) => k !== id);
  const agentsHidden = hide ? [...cur, id] : cur;
  state.settings = { ...prev, usageAgentsHidden: agentsHidden };
  const again = () => {
    if (!usage) return;
    renderUsage();
    // the focus stays on the list: the row put back, else the hidden line
    const to = hide ? $("#usageAgentsHid .us-hidline") : $(`#usageAgents .row.stat[data-id="${CSS.escape(id)}"] .us-more`);
    (to && !to.closest("[hidden]") ? to : null)?.focus({ preventScroll: true });
  };
  again();
  try {
    const s = await writingPrefs(api("usage/arrange", { agentsHidden }));
    state.settings = { ...state.settings, usageAgentsHidden: s.usageAgentsHidden || [] };
  } catch (e) {
    state.settings = prev;
    again();
    status(e.message, "err");
  }
}

// ---------- allowance cards hidden from the Overview ----------
//
// An allowance card can be hidden from the Overview (whqtian_07012 on
// Discord: StepFun's plan card wanted, its balance card not), from the
// card's own menu (quotaCardMenus). Only from what is shown: routing, caps
// and the counting never hear of it; the tray panel's Allowances tab
// (panelPageCut) and the menu bar (trayShown, onkashiko on X) leave it out
// too. Each is kept by its tray card id (a key's by its fingerprint,
// #9103) and its kind (cardHideKey), in magpie's settings (usageCardsHidden), so every window
// and magpie web agree; one line at the section's end says how many, and
// has them back.
let quotaHidOpen = false; // the hidden cards listed under their line
let usagePeek = ""; // a card a menu bar cell asked for, shown though hidden
new MutationObserver(() => { if ($("#view-usage").hidden) usagePeek = ""; }).observe($("#view-usage"), { attributes: true, attributeFilter: ["hidden"] });
const cardHideKind = (q) => q.spend ? "spend" : (q.balance || q.repeats) && !q.windows?.length && !q.plan ? "balance" : "plan";
const cardHideKey = (q) => trayCardID(q) + "|" + cardHideKind(q);
// the keys a card as drawn stands for: a plan's card carrying its key's
// balance (keyCards) hides both
const cardHideKeys = (q) => [cardHideKey(q), ...(q.balanceCard ? [q.balanceCard + "|balance"] : [])];
// trayCardWas: a key's card as a magpie before kept it, by the key's name
// (provider.QuotaCardWas, #9103)
const trayCardWas = (q) => q.key && q.user ? q.provider + "|" + q.user : "";
// the keys kept, a key's card kept by its name before read as its
// fingerprint's too; was gets those names
function hiddenCards(was) {
  const hid = new Set(state.settings?.usageCardsHidden || []);
  if (hid.size) for (const q of quotas || []) for (const kind of ["plan", "balance"]) {
    const w = trayCardWas(q) && trayCardWas(q) + "|" + kind;
    if (w && hid.has(w)) { hid.add(trayCardID(q) + "|" + kind); was?.add(w); }
  }
  return hid;
}
const cardPeeked = (q) => !!usagePeek && (trayCardID(q) === usagePeek || q.provider === usagePeek);
// spendCards: a card for each provider the period's calls went to that
// has none of its own, no balance or plan to read (Puremilk_chun on X: a
// pay-as-you-go DashScope key had no card at all): what magpie counted of
// it, from the summary (usage.providers). One with no call in the period
// has nothing to say, as in the Models list.
function spendCards(list) {
  const has = new Set(list.map((q) => q.provider));
  return (usage?.providers || []).filter((g) => g.calls && !has.has(g.id))
    .map((g) => ({ provider: g.id, name: g.name, icon: g.icon, windows: [], spend: g }));
}
const withSpendCards = (list) => list && [...list, ...spendCards(list)];
// spendRow: such a card's figures, laid out as a balance's: what the calls
// cost (their count when no price is known), then the calls and tokens
function spendRow(sub) {
  const g = sub.spend, cost = fmtCost(g, sub.provider), tokens = usageTokens(g);
  const b = el("div", "quota-balance quota-spend");
  b.title = t("Calls through magpie in this period: the provider tells no balance magpie can read");
  b.append(el("span", "", t(cost ? "Cost" : "Requests")), el("b", "", cost || (!g.calls && usage?.unread ? "—" : fmtN(g.calls))));
  const line = [cost && spendCalls(g), tokens && t("{n} tokens", { n: fmtN(tokens) })].filter(Boolean);
  if (line.length) b.append(el("div", "quota-read", line.join(" · ")));
  return b;
}
const spendCalls = (g) => t(g.calls === 1 ? "{n} call" : "{n} calls", { n: fmtN(g.calls) });
// spendText: the same in one line, for the table
const spendText = (sub) => [fmtCost(sub.spend, sub.provider), spendCalls(sub.spend)].filter(Boolean).join(" · ");
// the cards follow the summary: drawn again when its providers' figures
// change, a period picked or a call made
let spendDrawn = "";
function redrawSpendCards() {
  const now = JSON.stringify(usage?.providers || []);
  if (now === spendDrawn) return;
  spendDrawn = now;
  if (quotas) renderQuotas();
}
// overviewCards: the cards the Overview draws (withSpendCards), a
// provider's keys sharing one balance already one card (sharedBalances),
// the hidden left out, then the accounts left with no window that stand
// beside no other of their provider (besideShown)
function overviewCards(list) {
  const hid = hiddenCards();
  list = sharedBalances(list);
  list = hid.size ? list.filter((q) => !hid.has(cardHideKey(q)) || cardPeeked(q)) : list;
  return besideShown(list, modelsAllOff, (q) => !quotaSilent(q)).map(withoutHiddenRows);
}
// A provider's cards can be shown inside another's on the Overview
// (FrankYa25198244 on X: a relay's own quota source, a custom provider
// kept for its numbers, on the card of the provider it pays for; 长安 on
// Discord: a provider's spend too, and a card that holds others, which go
// along), from the card's menu (Merge into…), kept in magpie's settings
// (usageBound, from's provider id to the one whose card takes it). Only
// what the Overview draws: routing, keys, alerts and the quota history keep each apart, and
// the table, the tray panel and the menu bar draw them apart. Each keeps
// its own rows, resets and curves in a box of its own under the card's;
// the card adds what magpie counted of its provider in the period, which a
// range picked draws again while the allowances stay as read.
// knownProviders: the providers magpie has, the Providers page's list or
// the one read in the background since the start (prefetchProviders), the
// page not opened yet; null until one is in
const knownProviders = () => (providers || providersEarly?.got)?.providers || null;
// usageBoundTo: the provider q's card goes on, or "": one bound to itself,
// to one bound on, or to one magpie no longer has is shown on its own
function usageBoundTo(q) {
  const on = state.settings?.usageBound || {}, to = on[q.provider], list = knownProviders();
  return to && to !== q.provider && !on[to] && (!list || list.some((p) => p.id === to) || quotas?.some((x) => x.provider === to)) ? to : "";
}
// boundCards: the Overview's cards in order, each bound provider's on the
// first card of the one it is bound to, as bound (a list a provider);
// that one hidden, they go with it; with no card of its own, one is made
// for it where the first of them was (made: its Hide hides theirs)
function boundCards(list, all) {
  if (!list.some(usageBoundTo)) return remoteGroups(list);
  const by = new Map();
  for (const q of list) {
    const to = usageBoundTo(q);
    if (!to) continue;
    const of = by.get(to) || by.set(to, new Map()).get(to);
    of.set(q.provider, [...(of.get(q.provider) || []), q]);
  }
  const out = [], done = new Set();
  for (const q of list) {
    let to = usageBoundTo(q), host = q;
    if (to) {
      if (done.has(to) || list.some((x) => x.provider === to) || all?.some((x) => x.provider === to)) continue;
      const p = knownProviders()?.find((x) => x.id === to) || quotas?.find((x) => x.provider === to) || {};
      host = { provider: to, name: p.name || to, icon: p.icon || "generic", windows: [], made: true };
    } else to = !done.has(q.provider) && by.has(q.provider) && q.provider;
    if (to) {
      done.add(to);
      const bound = [...by.get(to).values()];
      host = { ...host, bound };
      // a provider's balance one bound into it tells as a group's left: the
      // groups say it, the card not again (one of several keys keeps it,
      // for their sum)
      if (list.filter((x) => x.provider === to).length < 2) host = withoutRepeat(host, bound.flat().flatMap((s) => s.windows || []));
    }
    out.push(host);
  }
  return remoteGroups(out);
}
// remoteGroups: a Remote magpie's cards of several providers on one card
// of its own, named for that computer, each provider in a box there as a
// bound one is (huige545 on X: they stood among this computer's). Where
// its first card was, so the order the user dragged holds (byUsageOrder
// ranks them by the computer's id once the card is dragged). The remote's
// own card, saying why nothing was read, never comes with others
// (remoteCards). A card the user merged into another, or with others
// merged into it, stays as they put it.
function remoteGroups(list) {
  const rid = (q) => q.from && q.provider.includes("/") && !q.bound && !usageBoundTo(q) && q.provider.split("/")[0];
  if (!list.some(rid)) return list;
  const out = [], by = new Map();
  for (const q of list) {
    const r = rid(q);
    if (!r) { out.push(q); continue; }
    if (!by.has(r)) by.set(r, out.push({ provider: r, name: q.from, icon: "magpie", windows: [], made: true, bare: true, remote: true, of: new Map() }) - 1);
    const of = out[by.get(r)].of;
    of.set(q.provider, [...(of.get(q.provider) || []), q]);
  }
  for (const i of by.values()) { out[i].bound = [...out[i].of.values()]; delete out[i].of; }
  // a computer with one provider's cards: its card, named for both already
  // ("Codex · Office"), the one it would hold
  return out.flatMap((q) => q.remote && q.bound.length < 2 ? q.bound[0] : [q]);
}
// fromName: a remote's card named on its computer's card, less that
// computer's name, which the card's head says ("Codex · magpie1" of
// "Codex · magpie1 · magpie2" on magpie2's); any other, quotaName's
function fromName(q) {
  if (!q.from) return quotaName(q);
  if (isKeyCard(q)) return t("Gateway keys");
  if (/\/~groups$/.test(q.provider || "")) return t("Routing groups");
  const end = " · " + q.from;
  return q.name.endsWith(end) ? q.name.slice(0, -end.length) : q.name;
}
// drawBound: under the card's own (renderQuotas' part), each bound
// provider in a box named in its head, drawn as its own card would be,
// folded with the card; then the card's provider's cost, calls and tokens
// through magpie in the period, once the period is read
function drawBound(card, first, part) {
  if (first.remote) {
    card.classList.add("subscription-remote");
    card.style.setProperty("--remote-providers", first.bound.length);
  }
  for (const subs of first.bound) {
    const q = subs[0];
    const box = card.appendChild(el("div", "subscription-acct subscription-bound"));
    box.dataset.bound = q.provider;
    const head = el("div", "subscription-account");
    const name = el("b", "", first.remote ? fromName(q) : quotaName(q));
    name.title = name.textContent;
    head.append(first.remote ? remoteUsageHandle(q, box, card) : icon(q.icon), name);
    if (!q.user && (q.plan || q.until)) head.append(planSpan(q));
    box.append(head);
    for (const s of subs) part(s, subs, box, !!card.dataset.folded || !usageAcctOpen(s, subs));
  }
  // a remote's card: its accounts' figures alone
  if (!usage || first.remote) return;
  card.querySelector(":scope > .quota-spend")?.remove();
  const row = spendRow({ provider: first.provider, spend: usage.providers?.find((g) => g.id === first.provider) || { calls: 0 } });
  row.title = t("Calls through magpie in this period");
  card.append(row);
}
// remoteUsageHandle: a provider's logo on a remote's card is its handle,
// as a card's is (usageHandle): it moves among that remote's providers
// only, the card's heading staying where it is
const remoteUsageBoxes = (card) => [...card.querySelectorAll(":scope > .subscription-bound")];
function remoteUsageHandle(q, box, card) {
  const b = el("button", "ag-handle us-handle");
  b.type = "button";
  b.setAttribute("aria-label", t("Arrange {agent}", { agent: fromName(q) }));
  b.title = t("Drag to reorder · Alt+arrow keys to move");
  b.append(icon(q.icon));
  const focus = () => $(`#subscriptionUsage [data-bound="${CSS.escape(q.provider)}"] .us-handle`)?.focus(NO_SCROLL);
  b.onkeydown = (e) => {
    const step = { ArrowUp: -1, ArrowLeft: -1, ArrowDown: 1, ArrowRight: 1 }[e.key];
    if (!e.altKey || !step || usageArranging) return;
    e.preventDefault();
    const keys = remoteUsageBoxes(card).map((c) => c.dataset.bound);
    const saved = moveRemoteUsage(keys, q.provider, keys.indexOf(q.provider) + step);
    // drawn anew, and again should the save fail: the keyboard stays here
    focus();
    saved.then(() => { if (document.activeElement === document.body) focus(); });
  };
  b.onpointerdown = (e) => {
    if (usageArranging) return;
    const boxes = remoteUsageBoxes(card), keys = boxes.map((c) => c.dataset.bound);
    const gap = parseFloat(getComputedStyle(card).rowGap) || 0;
    usageArranging = dragCards(e, b, box, card, boxes, (to) => moveRemoteUsage(keys, q.provider, to), () => {
      usageArranging = false;
      if (usageRenderPending) { usageRenderPending = false; renderQuotas(); }
    }, (rects) => remoteUsageLayout(rects, gap));
    if (usageArranging) unpin($("#view-usage"));
  };
  return b;
}
// remoteUsageLayout: dragCards' layout for a remote's providers, a grid
// row as tall as its tallest box in the order tried
function remoteUsageLayout(rects, gap) {
  const left = [...new Set(rects.map((r) => r.left))];
  return (order) => {
    const at = [];
    let top = rects[0].top;
    for (let i = 0; i < order.length; i += left.length) {
      const row = order.slice(i, i + left.length);
      row.forEach((k, col) => { at[k] = { left: left[col], top }; });
      top += Math.max(...row.map((k) => rects[k].height)) + gap;
    }
    return at;
  };
}
// moveRemoteUsage is moveUsage for a remote's providers: saved after the
// cards on the page, so the remote's card keeps its place (byUsageOrder),
// what isn't on the page after them. Put back if the save fails.
async function moveRemoteUsage(keys, key, to) {
  const from = keys.indexOf(key);
  if (from < 0 || to < 0 || to >= keys.length || from === to) return;
  keys = [...keys];
  keys.splice(to, 0, ...keys.splice(from, 1));
  const prev = state.settings.usageOrder || [], shown = [...usageKeys(), ...keys];
  const order = [...shown, ...prev.filter((k) => !shown.includes(k))];
  state.settings = { ...state.settings, usageOrder: order };
  unpin($("#view-usage"));
  renderQuotas();
  try {
    const s = await writingPrefs(api("usage/arrange", { order }));
    state.settings = { ...state.settings, usageOrder: s.usageOrder || [] };
  } catch (e) {
    state.settings = { ...state.settings, usageOrder: prev };
    renderQuotas();
    statusErr(e);
  }
}
// A card's quota rows can be hidden one by one (wangshaowei39 on X:
// Antigravity's Claude & GPT rows unwanted), by provider and row group, a
// pool's or family's name else the window's (windowGroup), in
// settings.usageWindowsHidden, every account of the provider alike. Only
// the Overview's copy loses them; a card is never left with none.
const windowGroup = (w) => w.pool || w.family || w.name;
const windowHideKey = (q, g) => q.provider + "|" + g;
const hiddenRows = () => new Set(state.settings?.usageWindowsHidden || []);
function withoutHiddenRows(q) {
  q = withoutModelsOff(q);
  const hid = hiddenRows();
  if (!hid.size || q.error || !q.windows?.length) return q;
  const gone = (w) => hid.has(windowHideKey(q, windowGroup(w)));
  const ws = q.windows.filter((w) => !gone(w));
  if (!ws.length || ws.length === q.windows.length) return q;
  // a window's credits a day go with its row (Will on Discord: Kiro's
  // us-east-1 rows hidden, their days still drawn)
  const pools = [q.daily, ...(q.moreDaily || [])].filter((d) => d && !q.windows.some((w) => w.name === d.window && gone(w)));
  return { ...q, windows: ws, daily: pools[0], moreDaily: pools.slice(1) };
}
// withoutModelsOff: q less the windows that count only models its account
// was set not to serve (modelsOff, provider.WithModelsOff; Axel Burks on
// Discord), on the Overview and in the tray panel alone. Unlike a row the
// user hid, these go even when none is left (modelsAllOff): the account
// serves none of what they count, and its card says No allowance reported
// beside its provider's others (besideShown). Never a provider's every
// card: the server leaves those unmarked (keepEachProvider). The windows
// gone stay with it (modelsOffWindows), for a provider's accounts together
// to know who else has them (mergeQuotas).
const modelsAllOff = (q) => quotaSilent(q) && q.windows?.length > 0;
// quotaSilent: an account with no figure to draw and no error: its reading
// told no window and no balance, or only windows left out (modelsOff)
const quotaSilent = (q) => !q.error && !q.balance && !q.spend && (q.windows || []).every((w) => w.modelsOff);
// besideShown: list less its silent accounts with no other account of
// their provider in it that is told. Beside one, every account keeps its
// line, one with nothing to show too (BKDL888 on X: three WorkBuddy AI
// accounts, two on the Overview, the third gone with its Credits, which
// count none of the free models he picked, while the others had the free
// model's own window; nothing said so, and refreshing brought nothing
// back). Alone, or beside accounts the user hid, it brings no card. A key
// whose balance is a card of its own has its line there.
function besideShown(list, silent, told) {
  const same = (q, x) => x.provider === q.provider;
  const own = (q, x) => x.balance && (q.key && x.key ? q.key === x.key : q.user === x.user);
  return list.filter((q) => !silent(q) || list.some((x) => same(q, x) && told(x)) && !list.some((x) => same(q, x) && own(q, x)));
}
function withoutModelsOff(q) {
  if (!q.windows?.some((w) => w.modelsOff)) return q;
  const ws = q.windows.filter((w) => !w.modelsOff);
  // a window's credits a day go with it, as with a row hidden
  const pools = [q.daily, ...(q.moreDaily || [])].filter((d) => d && (ws.some((w) => w.name === d.window) || !q.windows.some((w) => w.name === d.window)));
  return { ...q, windows: ws, modelsOffWindows: q.windows.filter((w) => w.modelsOff), daily: pools[0], moreDaily: pools.slice(1) };
}
// hiddenRowList: the rows the Overview leaves out, one a provider and group,
// those of a card with every row named showing again excepted
function hiddenRowList() {
  const hid = hiddenRows(), out = [], seen = new Set();
  if (!hid.size) return out;
  for (const raw of quotas || []) {
    const q = withoutModelsOff(raw);
    if (q.error || !q.windows?.length) continue;
    const gone = q.windows.filter((w) => hid.has(windowHideKey(q, windowGroup(w))));
    if (gone.length === q.windows.length) continue;
    for (const w of gone) {
      const key = windowHideKey(q, windowGroup(w));
      if (!seen.has(key)) { seen.add(key); out.push({ key, q, group: windowGroup(w) }); }
    }
  }
  return out;
}
// quotaRowMenuItems: Hide for the row under the pointer, else for each row
// of the card, when it has more than one
function quotaRowMenuItems(card, target, of) {
  const q = of[0];
  const groups = [...new Set((q.windows || []).map(windowGroup))];
  if (q.error || groups.length < 2) return [];
  // the row under the pointer, told by its name: a pool's window is named
  // "Pool · 5 hours", a family's and a model's by their own
  const row = target?.closest?.(".quota");
  const name = row && card.contains(row) && row.querySelector(".quota-name")?.textContent;
  const own = name && [...familyWindows(q.windows), ...q.windows].find((w) => winName(w) === name);
  const pick = own ? [windowGroup(own)] : groups;
  return pick.map((g, i) => ({ name: t("Hide {name} from Overview", { name: t(g) }), literal: true, icon: EYE_OFF, sep: i === 0, run: () => hideQuotaRows([windowHideKey(q, g)], true) }));
}
// quotaCardMenus gives a card its menu: a right-click, the keyboard's menu
// key on its handle, or on a touch screen a long press (iOS Safari sends
// no contextmenu for one), for the account whose section it was on, or
// the whole card from its head
// when a long press last opened a card's menu; never, at first (from 0, a
// menu opened in the page's first second ate every click outside it)
let quotaPressed = -Infinity;
// the mouse events a phone makes up once the finger lifts don't close it,
// nor press what the finger was on
const quotaPressing = () => !!agentMenu && performance.now() - quotaPressed < 1000;
for (const k of ["mousedown", "click"]) addEventListener(k, (e) => { if (quotaPressing() && !e.target.closest?.(".row-menu")) { e.stopImmediatePropagation(); e.preventDefault(); } }, true);
function quotaCardMenus(card, subs) {
  foldCards.push([card, subs]);
  let press = null;
  card.oncontextmenu = (e) => {
    if (e.target.closest("input, textarea")) return;
    e.preventDefault();
    // Android sends one after the long press that opened it already
    if (quotaPressing()) return;
    quotaCardMenu(e.target, card, subs);
  };
  const stop = () => { clearTimeout(press?.timer); press = null; };
  card.addEventListener("pointerdown", (e) => {
    stop();
    if (e.pointerType !== "touch" || usageArranging || e.target.closest(".us-handle, .us-more, input, textarea")) return;
    const at = e.target;
    press = { x: e.clientX, y: e.clientY, timer: setTimeout(() => { press = null; quotaPressed = performance.now(); quotaCardMenu(at, card, subs); }, 550) };
  });
  card.addEventListener("pointermove", (e) => { if (press && Math.hypot(e.clientX - press.x, e.clientY - press.y) > 8) stop(); });
  for (const k of ["pointerup", "pointercancel", "pointerleave"]) card.addEventListener(k, stop);
}
// quotaCardMore: the card's ⋯ at its head's end, the same menu where it
// is seen (jen_celeus on X: OpenCode Zen's card, with no usage to show,
// wanted hiding, and a right-click is nowhere to be seen); shown as the
// card is hovered, as an Agents row's is, and always where nothing hovers
function quotaCardMore(card, subs) {
  const b = el("button", "icon us-more");
  b.type = "button";
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-label", t("Actions for {name}", { name: quotaName(subs[0]) }));
  b.title = b.getAttribute("aria-label");
  b.append(svg(DOTS, 14, 2.2));
  b.onclick = (e) => { e.stopPropagation(); quotaCardMenu(b, card, subs, b); };
  return b;
}
function quotaCardMenu(target, card, subs, from) {
  // a provider bound into the card: its own menu, from its box
  const box = target.closest?.(".subscription-bound");
  const bound = box && subs[0].bound?.find((g) => g[0].provider === box.dataset.bound);
  if (bound) {
    const anchor = from || box.firstElementChild, again = agentMenu?.anchor === anchor;
    closeAgentMenu();
    if (!again) openRowMenu(anchor, [
      // a remote's card holds its own (remoteGroups), never another's
      ...(subs[0].remote ? [] : [{ name: "Show on its own", icon: MOVE_UP, run: () => bindQuotaCard(box.dataset.bound, "") }]),
      { name: "Hide from Overview", icon: EYE_OFF, run: () => hideQuotaCards(bound.flatMap(cardHideKeys), true) },
    ]);
    return;
  }
  let part = [...card.children].find((c) => c.contains(target));
  // an account's own card in the provider's: its first row names it
  if (part?.classList.contains("subscription-acct")) part = part.firstElementChild;
  while (part && !part.classList.contains("subscription-account") && !part.classList.contains("subscription-head")) part = part.previousElementSibling;
  const who = part?.classList.contains("subscription-account") && subs.find((q) => trayCardID(q) === part.dataset.card);
  const of = who ? [who] : subs;
  const anchor = from || card.querySelector(":scope > .subscription-head .us-handle") || card.querySelector(".subscription-head");
  const again = agentMenu?.anchor === anchor;
  closeAgentMenu();
  if (again) return;
  const one = of.length === 1 && of[0];
  // a card shown though hidden, a menu bar cell having asked for it
  // (usagePeek): its way back, not Hide again
  const hid = hiddenCards(), peeked = of.flatMap(cardHideKeys).filter((k) => hid.has(k));
  const others = hiddenQuotas().length + hiddenRowList().length;
  const rows = peeked.length ? [] : quotaRowMenuItems(card, target, of);
  openRowMenu(anchor, [
    ...(peeked.length ? [{ name: "Show in Overview", icon: EYE, run: () => hideQuotaCards(peeked, false) }]
      : [{ name: who && subs.length > 1 ? "Hide this account from Overview" : "Hide from Overview", icon: EYE_OFF, run: () => hideQuotaCards((one?.made ? one.bound.flat() : of).flatMap(cardHideKeys), true) }]),
    // a plan's card showing its key's balance: the balance alone
    ...(one?.balanceCard && !peeked.length ? [{ name: "Hide its balance from Overview", icon: EYE_OFF, run: () => hideQuotaCards([one.balanceCard + "|balance"], true) }] : []),
    ...rows,
    // a card shown inside another's, or the ones shown inside this one
    // their way back (boundCards)
    ...(subs[0].remote ? [] : subs[0].bound || []).map((g, i) => ({ name: t("Show {name} on its own", { name: quotaName(g[0]) }), literal: true, icon: MOVE_UP, sep: !i, run: () => bindQuotaCard(g[0].provider, "") })),
    ...(subs[0].made || subs[0].remote || who || peeked.length ? [] : [{ name: "Merge into…", icon: MERGE_INTO, sep: true, run: () => pickBound(anchor, subs[0]) }]),
    // the ones hidden already, from the menu that hid them
    ...(others ? [{ name: t("Show {n} Hidden", { n: others }), literal: true, icon: EYE, sep: true, run: (e) => openHidden(e, "quotaHid", () => { quotaHidOpen = true; renderQuotaHid(); }) }] : []),
  ]);
}
// keysMore: a provider's card of many keys, the rest behind "Show {n}
// more keys" (usageKeysAll, kept in app.js beside keysFolded)
function keysMore(provider, n) {
  const b = el("button", "text quota-keys-more", n ? t("Show {n} more keys", { n }) : t("Show fewer keys"));
  b.type = "button";
  b.setAttribute("aria-expanded", String(!n));
  b.onclick = () => {
    if (n) usageKeysAll.add(provider); else usageKeysAll.delete(provider);
    keep("usageKeysAll", [...usageKeysAll]);
    renderQuotas();
    backToReader($("#view-usage"));
  };
  return b;
}
// hiddenQuotas: the cards the Overview leaves out, those the line lists
function hiddenQuotas() {
  const hid = hiddenCards();
  return quotas && hid.size ? sharedBalances(withSpendCards(quotas)).filter((q) => hid.has(cardHideKey(q)) && !cardPeeked(q)) : [];
}
// renderQuotaHid: the line under the cards saying how many are hidden,
// opening them, each with Unhide, and Show all
function renderQuotaHid() {
  foldCards = [];
  if (quotaView === "table") drawFoldAll();
  renderQuotaOff();
  const hb = $("#quotaHid");
  const cards = hiddenQuotas(), rowList = hiddenRowList();
  const hidden = [...cards, ...rowList];
  hb.hidden = !hidden.length;
  if (!hidden.length) { quotaHidOpen = false; return; }
  const line = hb.querySelector(".us-hidline"), hl = hb.querySelector(".list");
  let all = hb.querySelector(".us-showall");
  if (!all) {
    all = el("button", "text us-showall", t("Show all"));
    all.type = "button";
    hb.append(all);
  }
  all.textContent = t("Show all");
  all.hidden = !quotaHidOpen || hidden.length < 2;
  all.onclick = () => { if (cards.length) hideQuotaCards(cards.map(cardHideKey), false); if (rowList.length) hideQuotaRows(rowList.map((r) => r.key), false); };
  line.replaceChildren(el("span", "", t("{n} hidden", { n: hidden.length })), svg(CHEV, 11, 1.6));
  line.title = t("Hidden from the Overview only: they are still used and counted. Click to see them.");
  line.setAttribute("aria-expanded", String(quotaHidOpen));
  line.onclick = () => { quotaHidOpen = !quotaHidOpen; renderQuotaHid(); };
  hl.hidden = !quotaHidOpen;
  hl.replaceChildren();
  if (!quotaHidOpen) return;
  for (const q of cards) {
    const r = el("div", "row stat hid acts");
    r.dataset.id = cardHideKey(q);
    r.append(icon(q.icon));
    const who = el("div", "who");
    who.append(el("div", "name", quotaName(q)), el("div", "sub", [quotaShown(q).text, t({ balance: "Balance", spend: "Cost" }[cardHideKind(q)] || "Plan")].filter(Boolean).join(" · ")));
    const b = el("button", "text us-unhide", t("Unhide"));
    b.type = "button";
    b.onclick = (e) => { e.stopPropagation(); hideQuotaCards([cardHideKey(q)], false); };
    r.append(who, b);
    hl.append(r);
  }
  for (const { key, q, group } of rowList) {
    const r = el("div", "row stat hid acts");
    r.dataset.id = key;
    r.append(icon(q.icon));
    const who = el("div", "who");
    who.append(el("div", "name", quotaName(q)), el("div", "sub", t(group)));
    const b = el("button", "text us-unhide", t("Unhide"));
    b.type = "button";
    b.onclick = (e) => { e.stopPropagation(); hideQuotaRows([key], false); };
    r.append(who, b);
    hl.append(r);
  }
}
// The switched-off providers' accounts a daily check-in reaches, in a
// folded line at the cards' end (wxkwxk666 on X: 禁用的供应商也要能签到):
// the page leaves their cards out and the daily check-in leaves them
// alone, so each is checked in here by hand, which switches nothing on.
// Asked again whenever the cards come in.
let offCards = [], offFor = null, offOpen = false, ciAllAt = "";
function loadOffCards() {
  return api("usage/checkins/off").then((qs) => { offCards = Array.isArray(qs) ? qs : []; renderQuotaOff(); }, () => {});
}
// offSay: an off account's check-in, never saying the daily check-in
// will ask again, which it doesn't for a switched-off provider
function offSay(q) {
  // an action_required says what the user is to do, though a press may
  // ask again (#9960)
  if (!checkinDue({ ...q, checkinOff: false }) || q.checkin?.day === wbToday() && q.checkin.outcome === "action_required") return checkinRow(q, false, offCards);
  const r = q.checkin, bad = r?.day === wbToday() && r.outcome === "failed";
  const row = el("div", "wb-checkin"), say = el("span", "ci-say");
  say.append(el("i", "ci-dot" + (bad ? " bad" : "")), el("span", "", t(bad ? "Check-in failed" : "Not checked in yet today") + (bad && r.msg ? " · " + r.msg : "")));
  row.append(say);
  return row;
}
function renderQuotaOff() {
  if (quotas && quotas !== offFor) { offFor = quotas; loadOffCards(); }
  const hb = $("#quotaOff");
  hb.hidden = !offCards.length;
  if (offCards.length) $("#quotaHead").hidden = false;
  renderCheckinAll();
  if (!offCards.length) return;
  const line = hb.querySelector(".us-hidline"), hl = hb.querySelector(".list");
  line.replaceChildren(el("span", "", t("Switched off · {n}", { n: offCards.length })), svg(CHEV, 11, 1.6));
  line.title = t("Providers you switched off: magpie doesn't check them in by itself. Checking in here leaves them off.");
  line.setAttribute("aria-expanded", String(offOpen));
  line.onclick = () => { offOpen = !offOpen; renderQuotaOff(); };
  hl.hidden = !offOpen;
  hl.replaceChildren();
  if (!offOpen) return;
  for (const q of offCards) {
    const r = el("div", "row stat acts us-offrow");
    r.dataset.key = q.checkinKey;
    r.append(icon(q.icon));
    const who = el("div", "who");
    who.append(el("div", "name", quotaName(q)), shownEl("div", "sub", quotaShown(q)), offSay(q));
    r.append(who);
    if (checkinDue({ ...q, checkinOff: false })) {
      const b = el("button", "text ci-acct", t("Check in"));
      b.type = "button";
      b.onclick = async (e) => {
        e.stopPropagation();
        try { window.ciNowSend || await import(new URL("checkinnow.js", document.baseURI).href); } catch (err) { return statusErr(err); }
        ciNowSend({ key: q.checkinKey, user: q.user, name: quotaShown(q).text }, q.checkinBy || "", (o) => {
          b.disabled = !!o.busy;
          b.classList.toggle("busy", !!o.busy);
          if (!o.busy) loadOffCards();
        });
      };
      r.append(b);
    }
    hl.append(r);
  }
}
// renderCheckinAll: Check in all at the allowances' head, for every
// account any check-in reaches, a switched-off provider's too; it shows
// how far a press has got
function renderCheckinAll() {
  const b = $("#usageCheckinAll");
  b.hidden = ![...(quotas || []), ...offCards].some((q) => q.checkins && !q.from);
  b.textContent = ciAllAt || t("Check in all");
  b.disabled = !!ciAllAt;
  b.classList.toggle("busy", !!ciAllAt);
  b.title = t("Check in every account not checked in today, those of switched-off providers too; no provider is switched on");
  b.onclick = (e) => { e.stopPropagation(); checkinAll(); };
}
// checkinPressSaid: what a press came to, a count per kind (#3326), for
// this page's Check in all and a card's Check in now (app.js)
function checkinPressSaid(rs) {
  const n = {};
  let cr = 0;
  for (const r of rs || []) {
    const o = r.outcome, k = r.again || o === "inactive" || o === "ineligible" ? "Not available yet: {n}"
      : o === "claimed" && r.asked ? "Claimed: {n}"
      : o === "claimed" || o === "done" ? "Already checked in today: {n}"
      : o === "captcha" || o === "own-app" ? "Check in in its own app: {n}"
      : o === "action_required" ? "Needs your action: {n}" : "Check-in failed for {n} account(s)";
    n[k] = (n[k] || 0) + 1;
    if (r.asked && o === "claimed") cr += r.credit || 0;
  }
  const bad = n["Check-in failed for {n} account(s)"] || 0;
  return { bad, text: Object.keys(n).map((k) => t(k === "Claimed: {n}" && cr ? "Claimed: {n} (+{credits} credits)" : k, { n: n[k], credits: Math.round(cr * 100) / 100 })).join(" · ") || t("Check-in status refreshed") };
}

// checkinAll checks in, three at a time, each account not checked in
// today, once each, leaving every switch as it is; what came of it is
// said once all have answered
async function checkinAll() {
  if (ciAllAt) return;
  const seen = new Set(), due = [], s = state.settings || {};
  // a vendor or an account the user left out of Check in all (#9907,
  // wxkwxk666 on X: 参与一键签到; ciAllFill in checkinnow.js), which its
  // own Check in now still checks in
  const out = (q) => (s.checkinAllOffBy || []).includes(q.checkinBy || "workbuddy") || (s.checkinAllOff || []).includes(q.checkinKey);
  let skipped = 0;
  for (const q of [...(quotas || []), ...offCards]) {
    const k = (q.checkinBy || "") + "\0" + q.checkinKey;
    if (q.from || !q.checkinKey || seen.has(k) || !checkinDue({ ...q, checkinOff: false })) continue;
    seen.add(k);
    if (out(q)) skipped++;
    else due.push(q);
  }
  if (!due.length) return status(t(skipped ? "Every account left in Check in all is checked in today" : "Every account is checked in today"), "ok");
  const rs = [];
  let n = 0;
  const step = () => { ciAllAt = t("Checking in {i}/{n}…", { i: rs.length, n: due.length }); renderCheckinAll(); };
  step();
  const next = async () => {
    while (n < due.length) {
      const q = due[n++];
      try { rs.push(await api("usage/checkin-account", { by: q.checkinBy || "", key: q.checkinKey })); } catch { rs.push({ outcome: "failed" }); }
      step();
    }
  };
  await Promise.all([next(), next(), next()]);
  ciAllAt = "";
  const said = checkinPressSaid(rs);
  status(said.text, said.bad ? "err" : "ok");
  renderCheckinAll();
  loadQuotas();
  loadOffCards();
}
// hideQuotaRows hides a card's rows from the Overview, or has them back:
// drawn at once, put back if the save fails
async function hideQuotaRows(keys, hide) {
  const prev = state.settings || {};
  const cur = (prev.usageWindowsHidden || []).filter((k) => !keys.includes(k));
  const windowsHidden = hide ? [...cur, ...keys] : cur;
  state.settings = { ...prev, usageWindowsHidden: windowsHidden };
  const again = () => {
    renderQuotas();
    const to = $("#quotaHid .us-hidline");
    (hide && to && !to.closest("[hidden]") ? to : null)?.focus({ preventScroll: true });
  };
  again();
  try {
    const s = await writingPrefs(api("usage/arrange", { windowsHidden }));
    state.settings = { ...state.settings, usageWindowsHidden: s.usageWindowsHidden || [] };
  } catch (e) {
    state.settings = prev;
    again();
    status(e.message, "err");
  }
}
// hideQuotaCards hides cards from the Overview, or has them back: drawn at
// once, put back if the save fails
async function hideQuotaCards(keys, hide) {
  const prev = state.settings || {}, was = new Set();
  // a key's card kept by its name is kept by its fingerprint from now on,
  // so Unhide has it back and another key of that name keeps its own
  const cur = [...hiddenCards(was)].filter((k) => !was.has(k) && !keys.includes(k));
  const cardsHidden = hide ? [...cur, ...keys] : cur;
  usagePeek = "";
  state.settings = { ...prev, usageCardsHidden: cardsHidden };
  const again = () => {
    renderQuotas();
    // the keyboard stays near: on the hidden line, or the card put back
    const to = $("#quotaHid .us-hidline");
    (hide && to && !to.closest("[hidden]") ? to : null)?.focus({ preventScroll: true });
  };
  again();
  try {
    const s = await writingPrefs(api("usage/arrange", { cardsHidden }));
    state.settings = { ...state.settings, usageCardsHidden: s.usageCardsHidden || [] };
  } catch (e) {
    state.settings = prev;
    again();
    status(e.message, "err");
  }
}

// pickBound: the providers q's card can go inside, from the provider
// picker; one shown inside another, or this one, isn't offered
const MERGE_INTO = "M3 3h4v4H3zM9 9h4v4H9zM5 7v3a1 1 0 0 0 1 1h3";
async function pickBound(anchor, q) {
  const on = state.settings?.usageBound || {}, seen = new Set([q.provider]);
  const list = knownProviders() || (await (providersEarly?.read || api("providers")).catch(() => null))?.providers || [];
  const items = [...list.map((p) => ({ id: p.id, name: p.name, icon: p.icon })), ...(quotas || []).map((x) => ({ id: x.provider, name: x.name, icon: x.icon }))]
    .filter((x) => !seen.has(x.id) && !on[x.id] && seen.add(x.id))
    .map((x) => ({ ...x, note: x.name === x.id ? "" : x.id }));
  provCombo("provPop", anchor, { items, head: "Merge into", pick: (to) => bindQuotaCard(q.provider, to) });
}
// bindQuotaCard shows from's cards inside to's on the Overview, the ones
// inside its own with them, or on their own again (to ""): drawn at once,
// put back if the save fails
async function bindQuotaCard(from, to) {
  const prev = state.settings || {}, usageBound = { ...prev.usageBound };
  if (to) for (const k in usageBound) if (usageBound[k] === from) usageBound[k] = to;
  if (to) usageBound[from] = to; else delete usageBound[from];
  state.settings = { ...prev, usageBound };
  renderQuotas();
  try {
    const s = await writingPrefs(api("usage/arrange", { bound: { from, to } }));
    state.settings = { ...state.settings, usageBound: s.usageBound || {} };
  } catch (e) {
    state.settings = prev;
    status(e.message, "err");
  }
  renderQuotas();
}

// ---------- requests ----------
//
// The ledger: every request of the period, one row each, newest first —
// what the agent asked for, where it went, the model sent and the one the
// reply says answered, the tokens, what they cost at effective prices, how long
// it took and how it ended — to set beside a vendor's own bill. The
// server pages it (/api/usage/requests) and saves it whole as CSV.

let ledger = null; // the page shown: { rows, offset, total, agents, …totals }
let ledgerWant = ""; // the ledParams it was read with
let ledLabel = ""; // the label its session is under
let ledOffset = 0, ledPurpose = "", ledAgent = "", ledProvider = "", ledAccount = "", ledCallerKey = "", ledFailed = false, ledRetried = false, ledQuery = "", ledModel = "", ledRoute = 0, ledComputer = "", ledDay = "", ledVia = "";

const LED_PAGE = 100;
// Remember the chart metric; start each app load split by model.
let ledMetric = "tokens", ledSplit = "model";
try {
  const m = localStorage.getItem("magpie.ledMetric");
  if (["tokens", "cost", "calls", "speed", "ttft", "traffic"].includes(m)) ledMetric = m;
} catch {}
// Columns or lines (molvqingtai on Discord), kept per viewer as the metric
// is; anything but "line", or a read that fails, is columns.
let ledLine = false;
try { ledLine = localStorage.getItem("magpie.ledChart") === "line"; } catch {}

// The filters a click set for the reader rather than one they picked in a
// filter's menu: someone in the chart's ranking or a day of its columns
// ("a click lists only theirs"), or a way in from elsewhere (the tray
// panel's Open Usage, a route Routing sent here). They last while the
// Requests are looked at, and go when the reader leaves them, for another
// tab or page (TJHHHH on Discord: a click on Codex in the ranking had
// every later visit list only Codex's requests). A filter picked in its
// menu stays, as one picked in a Mac app's does.
const ledLent = new Set();
const LED_UNLEND = {
  agent: () => { ledAgent = ""; },
  provider: () => { ledProvider = ""; },
  model: () => { ledModel = ""; ledQuery = ""; $("#ledQ").value = ""; },
  callerKey: () => { ledCallerKey = ""; },
  day: () => { ledDay = ""; },
  purpose: () => { ledPurpose = ""; },
  computer: () => { ledComputer = ""; },
  via: () => { ledVia = ""; },
};
// the reader picked this filter themselves: it stays
const ledOwn = (k) => ledLent.delete(k);

let ledRouteInfo = null, ledBeforeRoute = null;
window.openUsageRoute = (route) => {
  if (!ledBeforeRoute) ledBeforeRoute = { period, ledOffset, ledLabel, ledPurpose, ledAgent, ledProvider, ledAccount, ledCallerKey, ledFailed, ledRetried, ledQuery, ledModel, ledComputer, ledDay, ledVia, lent: [...ledLent] };
  ledRoute = route.id;
  ledRouteInfo = route;
  ledReq = null;
  ledOffset = 0; ledLabel = ""; ledPurpose = ""; ledAgent = ""; ledProvider = ""; ledAccount = ""; ledCallerKey = ""; ledFailed = false; ledRetried = false; ledQuery = ""; ledModel = ""; ledComputer = ""; ledVia = "";
  ledDay = "";
  ledLent.clear();
  $("#ledQ").value = "";
  period = "all";
  usageTab = "requests";
  ledger = null;
  show("usage");
};
// Routing's account list sends its reader to each account's
// allowances in full: the Overview, its tab not kept as the reader's own
window.openUsageOverview = () => {
  if (usageTab === "requests") ledLeave();
  usageTab = "usage";
  show("usage");
};
// the Library's MCP activity sends its reader to the calls themselves:
// the Requests of MCP tool calls over its period, the filter lent, so it
// goes once the Requests are left (the owner, 11-27)
window.openUsageMCP = (p) => {
  if (ledRoute) ledRouteOff();
  if (usageTab === "requests") ledLeave();
  ledReq = null;
  ledOffset = 0;
  ledPurpose = "kind:mcp";
  ledLent.add("purpose");
  period = p === "24h" ? "last:24h" : p === "30d" ? "30d" : "7d";
  usageTab = "requests";
  ledger = null;
  show("usage");
};
// the one request a route from Routing listed gives way to the list as it
// was before it
function ledRouteOff() {
  ledRoute = 0; ledRouteInfo = null;
  if (ledBeforeRoute) {
    ({ period, ledOffset, ledLabel = "", ledPurpose = "", ledAgent, ledProvider, ledAccount = "", ledCallerKey, ledFailed, ledRetried = false, ledQuery, ledModel, ledComputer = "", ledDay = "", ledVia = "" } = ledBeforeRoute);
    ledLent.clear();
    for (const k of ledBeforeRoute.lent || []) ledLent.add(k);
  }
  ledBeforeRoute = null;
  $("#ledQ").value = ledQuery;
}
// ledLeave: the reader leaves the Requests; what a click lent them goes
// (the rows drawn for them aren't shown again on the way back)
function ledLeave(away) {
  // a request's own page goes with the list it was opened from; leaving
  // the page, the list keeps its place for the way back (Routing's View
  // usage)
  if (ledReq) {
    ledReq = null;
    $("#ledReqPane").replaceChildren();
    ledReqShown();
    if (away) { const v = $("#view-usage"); v.scrollTop = ledReqAt; window.arrived?.(v); }
  }
  const routed = !!ledRoute;
  if (routed) ledRouteOff();
  if (!ledLent.size && !routed) return;
  for (const k of ledLent) LED_UNLEND[k]();
  ledLent.clear();
  ledOffset = 0;
  ledger = null;
}

function ledParams(extra) {
  const q = new URLSearchParams({ period });
  if (usageZone()) q.set("tz", usageZone());
  if (ledDay) q.set("day", ledDay);
  if (ledAgent) q.set("agent", ledAgent);
  if (ledPurpose) q.set("purpose", ledPurpose);
  if (ledLabel) q.set("label", ledLabel);
  if (ledProvider) q.set("provider", ledProvider);
  if (ledAccount) q.set("account", ledAccount);
  if (ledComputer) q.set("computer", ledComputer);
  if (ledCallerKey) q.set("callerKey", ledCallerKey);
  if (ledVia) q.set("via", ledVia);
  if (ledRoute) q.set("route", ledRoute);
  if (ledFailed) q.set("failed", "1");
  if (ledRetried) q.set("retried", "1");
  if (ledModel) q.set("model", ledModel);
  else if (ledQuery.trim()) q.set("q", ledQuery.trim());
  if (extra) for (const k in extra) q.set(k, extra[k]);
  return q.toString();
}

// One read of the ledger at a time (Vantiboo1ean, ~750k requests): the page
// asked again while it is read (the refresh button, the timer) waits for
// that read, and another page or filter cancels it. Each pick and press
// used to send one more, and a long history's reads, all still running,
// took the browser's few connections to magpie, so the page never came.
// flight: { want, ctl, p }
const ledFlights = { page: null, heat: null };
function ledRead(kind, path, want, light) {
  const was = ledFlights[kind];
  if (was?.want === want) return was.p;
  was?.ctl.abort();
  const ctl = new AbortController();
  const f = { want, ctl, p: api(path + want + (light ? "&chart=0" : ""), undefined, undefined, ctl.signal) };
  if (light) f.p = f.p.then(light);
  ledFlights[kind] = f;
  const done = () => { if (ledFlights[kind] === f) ledFlights[kind] = null; };
  f.p.then(done, done);
  return f.p;
}
const ledAborted = (e) => e?.name === "AbortError";

// quiet: a refresh while it's looked at, redrawn only on a change.
// "open": the page opened again on the rows it showed (#4064, xisdumpling):
// they stay as they are while read, are drawn again only on a change, and
// that redraw (a hundred rows, their chart and heatmap) waits for the
// sidebar to settle on the page, not stopping it halfway
async function loadLedger(quiet) {
  if (!ledger && !quiet) renderLedgerLoading();
  // a pick over rows shown: they stay, dimmed, till its answer comes, so
  // the pick is seen taken (#1990, overstarry: over a long history the
  // read takes seconds, and the table sat as it was, as if the pick
  // hadn't been)
  else if (!quiet) ledPending(true);
  loadLedHeat().catch(() => {});
  const want = ledParams({ offset: ledOffset, limit: LED_PAGE });
  // another page of the same calls: the chart and the rankings stay, and
  // aren't sent again (#11900, zhdovelie: 90% of each page's reply)
  const was = ledger, rest = (w) => w.replace(/offset=\d+/, "");
  const light = was && want !== ledgerWant && rest(want) === rest(ledgerWant);
  const read = ledRead("page", "usage/requests?", want, light && ((l) => {
    l.series ??= was.series;
    l.by ??= was.by;
    return l;
  }));
  // a pick, or the page opened, read past a moment turns the refresh, as
  // the timer's read does (a timer's own read is turned by refreshUsage)
  if (quiet !== true) usageReading(read, $("#usageReload"));
  let l;
  try { l = await read; } catch (e) {
    if (ledAborted(e)) return; // another page or filter was picked, and is read instead
    ledPending(false);
    throw e;
  }
  if (want !== ledParams({ offset: ledOffset, limit: LED_PAGE })) return; // another page or filter was picked meanwhile
  ledPending(false);
  if (quiet && JSON.stringify(l) === JSON.stringify(ledger)) return;
  if (quiet === "open") {
    const was = ledger;
    await navSettled();
    if (ledger !== was || want !== ledParams({ offset: ledOffset, limit: LED_PAGE })) return; // read again or drawn meanwhile
  }
  ledger = l;
  ledgerWant = want;
  if (view === "usage" && usageTab === "requests") renderLedger();
}
// navSettled: the sidebar's move to a page opened (navTopStep's spring,
// navSubEnter's tabs coming in) has run its course, or 700ms have passed
function navSettled() {
  const until = performance.now() + 700;
  return new Promise((done) => {
    const look = () => performance.now() < until && (window.navTop?.raf || document.querySelector("#nav .nav-sub.moving")) ? requestAnimationFrame(look) : done();
    look();
  });
}

// The figures of the range on hand wait dimmed too, the sum in the head
// with them: a 7 days' were left as they were while the 30 days' took a
// minute to read, as if the pick hadn't been (@xiaoyuZorro on X). The
// heatmap stays: it is the year's, whatever the range.
function ledPending(on) {
  const wrap = $("#ledWrap");
  for (const e of [wrap, $("#ledDash"), $("#ledSum"), $("#ledVia"), $("#usageCost")]) e.classList.toggle("led-pending", on);
  if (on) wrap.setAttribute("aria-busy", "true");
  else wrap.removeAttribute("aria-busy");
}

function renderLedgerLoading() {
  const view = $("#view-usage");
  view.classList.add("loading");
  view.setAttribute("aria-busy", "true");
  renderPeriod();
  $("#usageCost").replaceChildren(el("span", "skeleton sk-cost"));
  $("#ledSum").textContent = "";
  $("#ledPager").hidden = true;
  const wrap = $("#ledWrap");
  wrap.classList.remove("none");
  wrap.replaceChildren();
  $("#ledHScroll").hidden = true;
  for (let i = 0; i < 5; i++) {
    const r = el("div", "led-sk");
    r.append(el("span", "skeleton sk-line"));
    wrap.append(r);
  }
}

// callerLine: a request's agent (as at says it), then its gateway key's
// name in a span of its own: the name is the user's own label (own-name),
// so Hide accounts doesn't hide it as an account of the same text
// (0xBCD18E on X)
function callerLine(r, at) {
  const s = el("span", "", r.via ? t("{agent} · via {host}", { agent: at, host: r.via }) : at);
  const key = r.callerKeyLabel || r.callerKeyName;
  if (key) s.append(s.textContent ? " · " : "", el("span", "own-name", key));
  return s;
}

function ledTime(when) {
  const d = new Date(when), now = new Date();
  const opts = { hour: "2-digit", minute: "2-digit", second: "2-digit", ...hourClock() };
  if (d.toDateString() !== now.toDateString()) Object.assign(opts, { month: "short", day: "numeric" });
  return d.toLocaleString(intlLang(), opts);
}
// a model id of the row as the Providers page names the model (its
// model_name), when it is the row's model; the id itself otherwise
const ledNamed = (r, id) => (r.model_name && id && String(id).toLowerCase() === String(r.model || "").toLowerCase() ? r.model_name : id);
// the model the reply named: amber, as the Routing page's tag, when it is
// another than the one sent; plain when it is that one under a dated name,
// or the member a remote magpie's routing group sent it to, said in its title,
// by the name the Providers page shows when it is the model sent, its id on hover
function ledServed(r) {
  if (!r.served) return el("span", "faint", "—");
  if (r.routed && !r.swapped) {
    const k = el("span", "muted model-value routed", r.served);
    k.title = window.routedWhy ? window.routedWhy({ model: r.model, served: r.served }) : "";
    return k;
  }
  if (!r.swapped) {
    const k = el("span", "model-value", ledNamed(r, r.served));
    if (k.textContent !== r.served) k.title = r.served;
    return k;
  }
  const k = el("span", "swap", r.served);
  k.title = window.swapWhy ? window.swapWhy({ model: r.model, served: r.served }) : "";
  return k;
}

// the protocol a request was sent upstream in, told by the path it went
// out on, and the one its agent spoke when that was another: the
// endpoint reads "/v1/chat/completions → /v1/messages" for a request
// translated, the agent's own path alone for one sent as it came (蓝猫 on
// Discord). null for a request with no path kept, a session file's. Gemini's
// is generateContent, or streamGenerateContent streamed (Gemini CLI's,
// Vertex AI's).
const ledProtoOf = (path) => /\/messages\b/.test(path) ? "Anthropic" : /\/responses\b/.test(path) ? "Responses"
  : /\/chat\/completions\b/.test(path) ? "Chat" : /[gG]enerateContent|\/generate\b/.test(path) ? "Gemini" : "";
function ledProtos(r) {
  if (!r.ep || r.source === "log") return null;
  const [a, b] = String(r.ep).split(" → ");
  const from = ledProtoOf(a), to = b ? ledProtoOf(b) : from;
  if (!to) return null;
  return { from: from || to, to };
}
function ledProtoBadge(r) {
  const p = ledProtos(r);
  if (!p) return null;
  // "· WS" for one that went over the Responses WebSocket (matrix0487)
  const k = el("span", "src proto proto-" + p.to.toLowerCase(), (p.from !== p.to ? p.from + " → " + p.to : p.to) + (r.ws ? " · WS" : ""));
  k.title = p.from !== p.to ? t("The agent spoke {from}; sent upstream as {to}", p) : t("Sent upstream as {to}, as the agent spoke it", p);
  return k;
}

// a request that failed: told by its status, or, for one read from a
// session file, which records none, by the error that ended it. One its
// agent canceled (r.canceled: a reply stopped, or the next message sent
// while it came) saw no error, and is no failure
const ledFailed_ = (r) => !r.canceled && (r.status >= 400 || !!r.err);
const ledKey = (r) => [r.t, r.agent, r.model, r.rid, r.session, r.computer || ""].join("|");
// the address a request came from, as the gateway's connection gave it:
// loopback is this computer
const ledFromHere = (ip) => /^(127\.|::1$|::ffff:127\.)/.test(ip);
const ledSource = (ip) => ledFromHere(ip) ? t("This computer") + " · " + ip : ip;

// One request on a page of its own (geesehowardt7 on X: a click on a
// request took them to Routing, which wasn't what they asked; they wanted
// that request's own record, and where it came from). A row's click or
// Enter pushes the page over the list, as a Mac app's list pushes an
// item's, with Requests ‹ (or Escape) back to the list where it was left.
// Routing is a link inside it. It lasts across a refresh, and goes with
// the Requests (ledLeave).
let ledReq = null; // { key, r }
let ledReqAt = 0; // where the page was scrolled in the list
function ledReqShown() {
  const on = usageTab === "requests" && !!ledReq;
  $("#ledgerPane").hidden = usageTab !== "requests" || on;
  $("#ledReqPane").hidden = !on;
  $("#view-usage").classList.toggle("led-req-on", on);
  if (usageTab === "requests") $("#period").hidden = on;
  // the list's sideways scrollbar at once, not a frame later: the room
  // it takes is in the place the list goes back to
  if (usageTab === "requests" && !on) ledHScroll();
}
function ledReqOpen(r, e) {
  const v = $("#view-usage");
  ledReqAt = v.scrollTop;
  ledReq = { key: ledKey(r), r };
  renderLedReq();
  ledReqShown();
  // the page starts at its top, the list's place kept for the way back
  if (window.scrollOnPurpose?.(e)) { v.scrollTop = 0; window.arrived?.(v); }
  $("#ledReqPane .led-req-back")?.focus({ preventScroll: true });
}
function ledReqClose(e) {
  if (!ledReq) return;
  const key = ledReq.key;
  ledReq = null;
  $("#ledReqPane").replaceChildren();
  ledReqShown();
  const v = $("#view-usage");
  if (e && window.scrollOnPurpose?.(e)) {
    v.scrollTop = ledReqAt;
    window.arrived?.(v);
  }
  // the row it was opened from has the keyboard again
  const row = [...document.querySelectorAll("#ledWrap .led-row")].find((x) => x.dataset.key === key);
  row?.focus({ preventScroll: true });
}
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape" || e.defaultPrevented || e.repeat || !ledReq || $("#view-usage").hidden || $("#ledReqPane").hidden) return;
  // a menu, a dialog or a field takes its own Escape first
  if (document.querySelector(".proto-menu, dialog[open]") || e.target.closest?.("input, textarea, [contenteditable]")) return;
  e.preventDefault();
  ledReqClose(e);
});
function renderLedReq() {
  const pane = $("#ledReqPane");
  if (!pane || !ledReq) return;
  const r = ledReq.r;
  const bar = el("div", "led-req-bar");
  const back = el("button", "text led-req-back");
  back.type = "button";
  back.append(svg("m9.5 3.5-4.5 4.5 4.5 4.5", 12, 1.7), el("span", "", t("Requests")));
  back.onclick = (e) => ledReqClose(e);
  // the mouse's Back takes it, and Forward opens it again (backforward.js)
  back.dataset.back = "";
  back.forward = () => (e) => ledReqOpen(r, e);
  bar.append(back);
  const head = el("div", "led-req-head");
  const title = el("h2", "led-req-title", ledNamed(r, r.served || r.model) || r.req_name || r.req || t(r.agentName || r.agent || "—"));
  const bad = ledFailed_(r);
  head.classList.toggle("bad", bad);
  head.classList.toggle("gone", !bad && !!r.canceled);
  const st = el("span", "st");
  st.append(el("i", "dot"), document.createTextNode(r.status ? String(r.status) : bad ? t("Failed") : t("Succeeded")));
  head.append(title, st);
  pane.replaceChildren(bar, head, ledDetail(r));
}

// the service tier of a request (OpenAI's words: priority, flex, default…):
// what the client asked for, what went out to the vendor when that differs
// (a fast pick, a plan without Ultrafast), and what the vendor's reply said
// it ran at. Each is told only when the row has it: a tier the reply never
// named is not said to have been served.
function ledTierText(r) {
  const parts = [];
  if (r.tier_asked) parts.push(t("asked {tier}", { tier: r.tier_asked }));
  if (r.tier_sent && r.tier_sent !== r.tier_asked) parts.push(t("sent {tier}", { tier: r.tier_sent }));
  // a fast tier that went out without it: the upstream turned it away and
  // it was asked again at the usual speed (#8107), or its provider isn't
  // sent tiers
  else if (!r.tier_sent && ["priority", "ultrafast", "fast"].includes(r.tier_asked)) parts.push(t("not sent fast"));
  if (r.tier_served) parts.push(t("answered {tier}", { tier: r.tier_served }));
  return parts.join(" · ");
}

// ledFast: "ultra" for a call that went out Ultrafast, "fast" for one sent
// Fast (OpenAI's priority, Claude's speed fast), by its tier sent or the
// one its reply named; "" otherwise. A fast tier only asked for is not
// one sent: the upstream turned it away (#8107)
const LED_FAST = { priority: "fast", fast: "fast", ultrafast: "ultra" };
const ledFast = (r) => [r.tier_sent, r.tier_served].includes("ultrafast") ? "ultra" : LED_FAST[r.tier_sent] || LED_FAST[r.tier_served] || "";
// ledFastAfter: a request row's model with the bolt after it (fastTag,
// app.js) for a call sent fast, two for Ultrafast (Moer on Discord); the
// name gives way to an ellipsis, never the bolt. cls marks the copy that
// shows only while its column stands in for the Sent one
function ledFastAfter(model, fast, cls = "") {
  if (!fast) return model;
  const box = el("span", "led-fast" + cls);
  box.append(typeof model === "string" ? el("span", "led-fast-m", model) : model, fastTag(fast === "ultra"));
  return box;
}

// ledShown: the account or key a request went out on, by the name it has
// now (shownOf, app.js): a row keeps the vendor's user, or the key's id
// and its name then; agy's own call by the sign-in magpie switched it to
const ledShown = (r) => r.signed_in ? shownOf(r.signed_in.id, r.session_account)
  : shownOf(r.provider, r.providerAccount, !r.providerAccount && r.providerKeyId, r.providerKeyName);
// ledLocal: a session file's account, by the name the user gave it in
// magpie when it is one of magpie's
const ledLocal = (r) => r.signed_in ? ledShown(r).text : agentShown(r.agent, r.session_account);
// ledHost: where it went, its account by that name: chatgpt.com as Work
function ledHost(r) {
  const a = r.providerAccount, h = r.host || "", i = h.toLowerCase().lastIndexOf(" as ");
  return a && i >= 0 && h.slice(i + 4).toLowerCase() === a.toLowerCase() ? h.slice(0, i + 4) + ledShown(r).text : h;
}

// the reasoning a request went at, after the one its client asked for
// when magpie sent another (#10920, Arobotmaster): a model's nearest
// level, Codex's Ultra as max, Persistent as disabled, a rule's or a
// group's own. Its words are the service tier's (ledTierText)
function ledAskedOther(r) {
  const asked = r.asked_effort || "";
  return asked && r.effort && asked.toLowerCase() !== r.effort.toLowerCase() ? asked : "";
}
function ledEffort(r) {
  const asked = ledAskedOther(r);
  return asked ? asked + " → " + r.effort : r.effort || "";
}
function ledEffortText(r) {
  const asked = ledAskedOther(r);
  return asked ? [t("asked {tier}", { tier: asked }), t("sent {tier}", { tier: r.effort })].join(" · ") : r.effort || "";
}

// what is known of one request: when, who sent it and from where, what
// it asked for and what answered, what it cost and took, the id its
// vendor gave it, the path it went to, and, if it failed, what the vendor
// said
function ledDetail(r) {
  const dl = el("dl", "led-dl");
  const add = (name, value, cls, title) => {
    if (value === "" || value == null) return;
    dl.append(el("dt", "", t(name)), Object.assign(el("dd", cls || "", value), { title: title || "" }));
  };
  add("Time", new Date(r.t).toLocaleString(intlLang(), { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit", ...hourClock() }), "led-when");
  {
    const name = r.agentName || r.agent;
    const at = r.computerName ? t("{agent} · on {computer}", { agent: name, computer: r.computerName }) : name;
    const who = el("span", "who");
    who.append(icon(r.icon || "generic"), callerLine(r, at));
    add("Agent", who);
    // a caller magpie doesn't know is given a name and an icon here
    // (TJHHHH on Discord: an Edge extension's and an app's calls were
    // "other"), which Usage, Requests, Sessions and Routing then show
    if (nameable(r)) {
      const dd = dl.lastElementChild;
      const go = el("button", "text led-name", t("Rename…"));
      go.type = "button";
      go.onclick = (e) => {
        e.stopPropagation();
        dd.replaceChildren(lookEditor(r, () => dd.replaceChildren(who, " ", go)));
      };
      dd.append(" ", go);
    }
  }
  // where it came from: kept by the gateway since this version; a row from
  // before, or one read from a session file or reported, has none
  // behind a proxy, the client it says it passed on, by the proxy's
  // address, and that it is the proxy's word under the pointer. Another
  // computer's address is hidden with the accounts, as on Routing
  window.noteAccounts?.({ account: r.client_ip && !ledFromHere(r.client_ip) ? r.client_ip : "", user: r.client_fwd });
  if (r.client_fwd && r.client_ip) add("Source IP", t("{client} via {proxy}", { client: r.client_fwd, proxy: ledSource(r.client_ip) }), "led-ip", t("{client}, as the proxy at {proxy} reported it", { client: r.client_fwd, proxy: r.client_ip }));
  else if (r.client_ip) add("Source IP", ledSource(r.client_ip), "led-ip");
  else if (!r.source && !r.computer && !r.via && r.agent !== "magpie") add("Source IP", t("Not recorded"), "muted led-ip");
  add("Requested", r.req_name || r.req, "", r.req_name ? r.req : "");
  {
    const local = r.source === "log";
    // agy's own call on the sign-in magpie switched it to: the account
    // and provider are magpie's record, not the file's
    const where = r.signed_in ? t(r.signed_in.name)
      : local ? (ledLocal(r) || r.session_provider || t("Local session"))
      : [r.providerName && t(r.providerName), ledHost(r)].filter(Boolean).join(" · ");
    add("Provider", where);
  }
  // the subscription account that answered, or the key it was sent with,
  // by its name now
  if (r.source !== "log" || r.signed_in) {
    const s = ledShown(r);
    if (s.text) dl.append(el("dt", "", t("Account")), shownEl("dd", "", s));
  }
  // the id it went out under, when another than the model's (a variant a
  // plugin picked for the effort, a name set upstream): the model's on hover
  add("Sent", r.wire || ledNamed(r, r.model), r.wire ? "led-wire" : "", r.wire ? r.model + " → " + r.wire : r.model_name ? r.model : "");
  if (r.served) add("Served", ledServed(r));
  // the model the vendor's usage said it was counted against (WorkBuddy's
  // usage.quota.model), which only its route keeps: told when another
  // than the one that answered (suspen on Discord: Flash served, counted
  // as deepseek-v4.1-flash-economy)
  if (r.route_id && !r.computer && window.routeOf) {
    const after = dl.lastElementChild;
    window.routeOf(r.route_id, r.t).then((route) => {
      const counted = typeof route?.counted === "string" ? route.counted : "";
      if (!counted || counted.toLowerCase() === String(r.served || r.wire || r.model || "").toLowerCase() || after.parentNode !== dl) return;
      after.after(el("dt", "", t("Quota model")), el("dd", "led-counted", counted));
    });
  }
  add("Effort", ledEffortText(r));
  add("Service tier", ledTierText(r));
  if (ledFailed_(r)) {
    add("Status", r.status ? String(r.status) : "—", "bad");
    add("Error type", r.err_type, "bad");
    add(r.source === "log" ? "Error" : "Upstream said", t(r.err || ""), "said");
  } else {
    // how it went, here as well as in the row's last column, which a narrow
    // window leaves out of sight (#799)
    add("Status", r.canceled ? `${r.status} · ${t("canceled")}` : r.status ? String(r.status) : r.source === "log" ? t("Succeeded") : "");
  }
  if (Number.isFinite(r.ms) && r.ms > 0) add("Duration", (r.source === "log" ? "≈" : "") + ledTook(r.ms));
  // the way it was routed, the one link to Routing a request has
  // (with the Routing page switched off there is nowhere to see it)
  if (r.route_id && !featuresOff.has("routing")) {
    const go = el("button", "text led-route-link", t("View routing"));
    go.onclick = (e) => { e.stopPropagation(); window.openRoute(r.route_id, r.t).catch((err) => status(err.message, "err")); };
    const dd = el("dd");
    dd.append(go);
    dl.append(el("dt", "", t("Routing")), dd);
  }
  // sent as written while the rest is masked, for the project it was made
  // in (Projects not masked, #10565), which only its route keeps
  if (r.route_id && !r.computer && window.routeOf) {
    const after = dl.lastElementChild;
    window.routeOf(r.route_id, r.t).then((route) => {
      if (typeof route?.unmasked !== "string" || !route.unmasked || after.parentNode !== dl) return;
      after.after(el("dt", "", t("Masking")), el("dd", "led-unmasked", t("Off for the project {project}", { project: route.unmasked })));
    });
  }
  if (r.computerName) add("Computer", r.computerName);
  // the client's own name, for one the user counts as an agent (#1958)
  add("Client", r.client);
  add("Cache hit rate", ledHitText(ledCacheHit(r)), "", ledCacheHit(r) === null ? "" : ledHitTip(r));
  // its tokens at every width, the cache's beside in and out: a prompt read
  // from the cache is told from one that missed it, whose input is the
  // whole of it, where the row's cache columns are out of sight (#1839).
  // In leaves the cache out, as Anthropic counts it.
  if (r.usage_unknown) add("Tokens", t("The reply didn't say how many tokens it used"), "led-tokens");
  else if (r.in || r.out || r.cache_read || r.cache_write || !ledFailed_(r)) {
    add("Tokens", t("{i} in · {o} out · {r} cache read · {w} cache creation", { i: ledNum(r.in || 0), o: ledNum(r.out || 0), r: ledNum(r.cache_read || 0), w: ledNum(r.cache_write || 0) }) + cacheTTLs(r, ledNum) + (r.cache_unknown ? " · " + t("No cache is counted for this request") : ""), "led-tokens");
  }
  if (r.priced) add("Cost", fmtCost({ cost: r.cost, unpriced: 0 }, r.provider));
  if (r.credits != null) add("Credits", ledCredits({ credits: r.credits, credited: 1 }).textContent);
  if (ledRowSpeed(r)) add("Speed", [t("{n} tok/s", { n: ledNum(Math.round(ledRowSpeed(r))) }), ledWholeSpeed(r)].filter(Boolean).join(" · "));
  else if (ledFloorSpeed(r)) add("Speed", "≥" + t("{n} tok/s", { n: ledNum(Math.round(ledFloorSpeed(r))) }));
  // none, and why in words, for a reader who can't hover the dash (ohblue
  // on X: "why do some show no speed?")
  else if (!ledFailed_(r) && !r.canceled) add("Speed", "— " + ledNoSpeed_(r), "led-nospeed");
  // what went up to the vendor and came back, its tries summed, and what
  // DeepSeek's image files kept out of it (#5407); a row from before has
  // none of them, and says nothing
  if (r.up_bytes > 0) add("Sent upstream", fmtBytes(r.up_bytes));
  // and what it was made of, for a row whose body magpie read
  if (r.up_bytes > 0 && r.up_parts) {
    const p = ledUpParts({ up_bytes: r.up_bytes, up_measured: r.up_bytes, up_system: r.up_parts.system, up_tools: r.up_parts.tools, up_images: r.up_parts.images });
    add("Made of", LED_UP_PARTS.filter(([k]) => p[k] > 0).map(([k, label]) => t(label) + " " + fmtBytes(p[k])).join(" · "));
  }
  if (r.down_bytes > 0) add("Received", fmtBytes(r.down_bytes));
  // and how many images they were, for a row that kept it (matrix0487)
  if (r.image_files_saved > 0) add("Saved by image files", r.image_files > 0 ? t(r.image_files === 1 ? "{size} ({n} image)" : "{size} ({n} images)", { size: fmtBytes(r.image_files_saved), n: ledNum(r.image_files) }) : fmtBytes(r.image_files_saved));
  add("Request ID", r.rid);
  add("Endpoint", r.ep);
  const protos = ledProtos(r);
  // and the Responses WebSocket it went over, whose Sent upstream is then
  // what the socket was sent: a kept one's new input (matrix0487)
  const proto = protos ? (protos.from !== protos.to ? protos.from + " → " + protos.to : protos.to) : "";
  if (proto || r.ws) add("Protocol", proto && r.ws ? proto + " · WebSocket" : proto || "WebSocket");
  // why the upstream said its reply ended, in its own words: a reply that
  // ended too soon is told apart by it (蓝猫 on Discord)
  add("Upstream stop reason", r.stop);
  // the provider an aggregator (OpenRouter …) said answered behind it
  add("Upstream provider", r.upstream);
  add("Title", r.title);
  add("Labels", (r.labels || []).join(" · "));
  add("Session ID", r.session);
  // a call that isn't a turn of the conversation says what it was for, as
  // the agent named it: a subagent's, a title, an approval check… — a
  // model the conversation never picked reads as what it is (#714)
  if (r.kind) add("Called for", window.kindName ? window.kindName(r.kind) : r.kind);
  // one magpie made by itself names the setting that picks its model or
  // turns it off, a click away (freefcw on X)
  add("Set in", ownAskLink(ownAsk(r), "led-own"));
  if (r.ttft_ms) add("First token", ledTook(r.ttft_ms));
  // of it, what came before the request went to the vendor, and the
  // vendor's wait from then to its first token. Before it, magpie's own
  // time is told apart from the tries that failed first, a wait for a
  // slot and connecting and sending the body (#1532: a vendor that held a
  // try ~100 s before its 503 read as 104 s in magpie); a record from
  // before they were kept has only the whole
  if (r.ttft_ms && r.sent_ms) {
    const split = r.own_ms != null;
    // of magpie's own, what went on masking it (Settings → Privacy & Security)
    const masking = split && r.masking_ms > 0 ? Math.min(r.masking_ms, r.own_ms) : 0;
    if (masking) add("Masking", ledTook(masking));
    add("In magpie", ledTook((split ? r.own_ms : r.sent_ms) - masking));
    // and of it, what a group's classifier kept it waiting, which only its
    // route has (the ledger keeps no field for it): asked for a group's
    // call that spent long enough in magpie to have asked one
    if (split && r.route_id && window.routeDeciding && /^(group|auto)\//.test(r.req || "") && r.own_ms - masking >= 50) {
      const own = dl.lastElementChild, ownDt = own.previousElementSibling;
      window.routeDeciding(r.route_id, r.t).then((ms) => {
        const dec = Math.min(Math.round(ms), r.own_ms - masking);
        if (!(dec > 0) || own.parentNode !== dl) return;
        dl.insertBefore(el("dt", "", t("Classifier")), ownDt);
        dl.insertBefore(Object.assign(el("dd", "led-deciding", ledTook(dec)), { title: t("How long the routing group's classifier took to say which member this turn goes to") }), ownDt);
        own.textContent = ledTook(r.own_ms - masking - dec);
      });
    }
    if (split) {
      if (r.retried_ms > 0) add("Tries that failed first", ledTook(r.retried_ms));
      if (r.queued_ms > 0) add("Waiting for a slot", ledTook(r.queued_ms));
      const sending = r.sent_ms - r.own_ms - (r.retried_ms || 0) - (r.queued_ms || 0);
      if (sending > 0) add("Connecting and sending", ledTook(sending));
    }
    add("Vendor's first token", ledTook(Math.max(0, r.ttft_ms - r.sent_ms)));
  }
  if (r.reasoning) add("Reasoning tokens", ledNum(r.reasoning));
  if (r.session_provider) add("Recorded provider ID", r.session_provider);
  if (r.session_account && !r.signed_in) add("Session account", ledLocal(r));
  if (r.source === "log" && r.session_account && r.session_official_login) add("Login method", t("Official login"));
  if (r.pricing_model) add("API price reference", r.pricing_model);
  // with the archive on, a request it has no copy of says so: from before
  // it was on, or not through the gateway
  if (!r.archive && !r.computer && (providers?.gateway?.archive?.on ?? state.settings?.requestArchive)) add("Request archive", t("Not archived"), "muted");
  if (r.source === "log") add("Data source", t(r.signed_in ? "Read from the agent's session file. The account is the one magpie had signed agy in to when the call was made; the call went straight to Google, not through magpie." : "Read from the agent's session file. The account is shown only when local metadata identifies it; no service provider is inferred."), "muted");
  const detail = el("div", "led-detail");
  const box = el("div", "led-box");
  box.append(dl.childElementCount ? dl : el("span", "faint", t("Nothing more was kept of this request")));
  // the call as the request archive kept it, when it was on (#447)
  if (r.archive) {
    const ab = el("div", "led-archive");
    const draw = () => ab.replaceChildren(archivePanel(r.archive, "led|" + ledKey(r), draw));
    draw();
    box.append(ab);
  }
  // what was said: read from the agent's session file, when the row is
  // opened; one made on another computer has its files there, and sync
  // brings none of what was said
  const cx = el("div", "led-cx");
  if (r.computer) {
    cx.append(el("p", "cx-none", t("What was said stays on {computer}.", { computer: r.computerName || r.computer })));
  } else {
    cx.append(el("p", "cx-none", t("Loading…")));
    ledLoadContent(r).then((c) => {
      if (!cx.isConnected) return;
      cx.replaceChildren(ledContentBox(c));
      // the conversation an agy request the gateway logged was found in:
      // agy sends no session header (wodtroz on X)
      if (c.session && !r.session) add("Session ID", c.session);
    });
  }
  box.append(cx);
  detail.append(box);
  return detail;
}

// What was said in a request — what its agent was given, and what came back —
// is in the agent's own session file, and read from it when a row is opened
// (the server finds the call by its session and time); magpie keeps no copy.
// What came is kept here while the list is looked at, so a row opened again, or
// drawn again as the list is read anew, doesn't ask again.
const ledContent = new Map();
function ledLoadContent(r) {
  const key = ledKey(r);
  if (!ledContent.has(key)) {
    if (ledContent.size > 60) ledContent.delete(ledContent.keys().next().value);
    const t0 = new Date(r.t).getTime();
    // a call of a session file is at its own time; a request the gateway logged began
    // a little before the file wrote it, and the call is in the span it took
    const [a, b] = r.source === "log" ? [t0 - 1, t0 + 1] : [t0 - 5e3, t0 + (r.ms || 0) + 30e3];
    // the window can hold the next calls of a quick tool loop too: the one that
    // ended nearest the request's own end is its call
    const at = r.source === "log" ? t0 : t0 + (r.ms || 0);
    const session = r.native_session || r.session || "";
    const q = new URLSearchParams({ agent: r.agent, session, from: new Date(a).toISOString(), to: new Date(b).toISOString(), at: new Date(at).toISOString() });
    // a request the gateway logged with no session (agy sends none) is
    // found by its counts, as Usage pairs it with the agent's own step
    if (!session && r.source !== "log") for (const k of ["in", "out", "cache_read", "cache_write"]) if (r[k]) q.set(k, r[k]);
    const pending = api("usage/requests/content?" + q).catch(() => ({ found: false, why: "read" })).then((c) => {
      if (!c.found && ledContent.get(key) === pending) ledContent.delete(key);
      return c;
    });
    ledContent.set(key, pending);
  }
  return ledContent.get(key);
}
const LED_WHY = {
  session: "No session was named with this request, so its session file can't be found",
  // the agents whose files say what was said in each request, as the server names them
  agent: "magpie reads what was said in a request from the session files of {agents}",
  off: "Reading this agent's session files is turned off in Settings › Privacy & Security",
  missing: "This request isn't in the agent's session files: they may be deleted, moved, or not written yet",
  read: "The session file couldn't be read",
};
function ledContentBox(c) {
  const box = el("div", "cx");
  if (!c.found) {
    const agents = listNames(c.readers || []);
    box.append(el("p", "cx-none", t(LED_WHY[c.why] || LED_WHY.read, { agents })));
    // its whole conversations are read, on the Sessions page
    if (c.why === "agent" && c.sessions) box.append(el("p", "cx-none", t("This agent's conversations are on the Sessions page")));
    return box;
  }
  for (const [name, parts] of [["Input", c.input || []], ["Output", c.output || []]]) {
    const sec = el("section", "cx-sec");
    sec.append(el("h4", "", t(name)));
    if (!parts.length) sec.append(el("p", "cx-none", t("Nothing was said here")));
    for (const p of parts) sec.append(ledSaid(p));
    box.append(sec);
  }
  if (c.cut) box.append(el("p", "cx-none", t("There was more than is shown here")));
  box.append(el("p", "cx-src", t("Read from the agent's session file; magpie keeps no copy")));
  return box;
}

// ---- the totals and the trend over the requests listed
//
// A strip of four totals, then the trend of one metric — tokens, cost or
// requests — as columns by the hour, day or week, each told apart by provider,
// agent or model, beside a ranking of the same: which is the chart's legend
// and a way in (a click on a provider or agent lists only its requests). The
// server sums it all (the ledger's "series" and "by"); the tray panel's Usage
// tab draws the same from the same answer.

// the window's chart can also say how fast the replies came (#860), how
// long they took to begin (GoForceX on X), and how many bytes went up to
// the vendors and came back (songlairui on X: a lot of calls with base64
// images weigh on the network)
const LED_TREND = [...LED_METRICS, ["speed", "Speed"], ["ttft", "First token"], ["traffic", "Traffic"]];
// "modelAt" is a model at the provider it went to, so one model's speed at
// each provider is ranked side by side (inaction on Discord); "callerKey"
// the gateway key that made it, "none" for calls with none, offered while
// the period has a key's calls (#2521)
const LED_SPLITS = [["model", "Model"], ["modelAt", "Model · provider"], ["provider", "Provider"], ["agent", "Agent"], ["callerKey", "Gateway key"]];
// a count said short (fmtN: 1.2M, 35K, 12.3 万) with its exact value for a
// tooltip, nothing when the two read the same (skyhuang1994 on Discord:
// "看这么长串的数字有点懵逼")
const exactN = (n) => fmtN(n ||= 0) == String(n) ? "" : ledNum(n);
const tipOf = (...lines) => lines.filter(Boolean).join("\n");
// cacheTTLs: a call's cache writes split by how long they are kept, where
// some were for an hour (Anthropic bills those at 2× input, 5 minutes'
// at 1.25×); nothing when none were
function cacheTTLs(x, fmt) {
  const h = Math.min(x.cache_write_1h || 0, x.cache_write || 0);
  return h ? " · " + t("{m} for 5 minutes, {h} for an hour", { m: fmt(x.cache_write - h), h: fmt(h) }) : "";
}
// the rail's thumb drags the ranking; a click on the rail takes it there
function ledRail(rail, box) {
  box.rail = rail;
  rail.onpointerdown = (e) => {
    if (e.button !== 0) return;
    e.preventDefault();
    const end = box.scrollHeight - box.clientHeight, thumb = rail.firstChild.offsetHeight, room = rail.clientHeight - thumb;
    if (end <= 0 || room <= 0) return;
    if (e.target !== rail.firstChild) {
      // the thumb's middle to where the rail was clicked
      const y = e.clientY - rail.getBoundingClientRect().top - thumb / 2;
      box.scrollTop = (Math.max(0, Math.min(room, y)) / room) * end;
    }
    const y0 = e.clientY, top0 = box.scrollTop;
    rail.setPointerCapture(e.pointerId);
    rail.classList.add("drag");
    rail.onpointermove = (m) => { box.scrollTop = top0 + ((m.clientY - y0) / room) * end; };
    rail.onpointerup = rail.onpointercancel = () => {
      rail.classList.remove("drag");
      rail.onpointermove = rail.onpointerup = rail.onpointercancel = null;
    };
  };
}

// the request list's status filter: "" for all, "failed" or "retried"
const ledStatusOf = () => ledFailed ? "failed" : ledRetried ? "retried" : "";
function ledShowStatus(to) {
  if (to === ledStatusOf()) return;
  ledFailed = to === "failed";
  ledRetried = to === "retried";
  ledOffset = 0;
  loadLedger().catch((e) => status(e.message, "err"));
}

// ---------- model speed ranking ----------
//
// Each model's median speed, first-token wait and whole request's time
// (Jiabubu on Discord) over the period's
// requests (@flying_crp on X: how slow is gpt, really), counted by the
// ledger with the page (usage.ModelSpeed): failed, canceled and short
// replies are left out. Sortable by any column; the fastest first.
let ledSpeedSort = { key: "tps", dir: -1 };
// by model, or each model on each provider it went to (skingstyle48487 on
// X, with a dozen relays: which one is slow, which one fails, which one
// answers with another model), kept as left
let ledSpeedBy = "model";
try { ledSpeedBy = localStorage.getItem("magpie.ledSpeedBy") === "provider" ? "provider" : "model"; } catch {}
const LED_SPEED_COLS = [
  { key: "name", label: "Model", dir: 1 },
  { key: "tps", label: "Speed", dir: -1 },
  { key: "ttft_ms", label: "First token", dir: 1 },
  { key: "ms", label: "Duration", dir: 1 },
  { key: "requests", label: "Requests", dir: -1 },
];
// a provider's row counts its tries, and how many failed or were answered
// by another model, beside the speed of those answered
const LED_PROV_COLS = [
  { key: "name", label: "Model", dir: 1 },
  { key: "tps", label: "Speed", dir: -1 },
  { key: "ttft_ms", label: "First token", dir: 1 },
  { key: "ms", label: "Duration", dir: 1 },
  { key: "tries", label: "Requests", dir: -1 },
  { key: "fail", label: "Failed", dir: -1 },
  { key: "swapped", label: "Other model", dir: -1 },
  { key: "right", label: "Answers", dir: -1 },
  { key: "tools", label: "Tool calls", dir: -1 },
];
const ledFail = (x) => x.tries ? (x.failed || 0) / x.tries : 0;
// the last check of each model on each provider (relaycheck.js relayKeep):
// its right answers and right tool calls, set beside the other providers'
function ledChecks() {
  try { return JSON.parse(localStorage.getItem("magpie.relayChecks") || "{}") || {}; } catch { return {}; }
}
const ledCheckShare = (x, key) => {
  const c = x.check, of = c && (key === "tools" ? c.tools_of : c.of);
  return of ? (key === "tools" ? c.tools : c.right) / of : -1;
};
let ledSpeedLast;
window.addEventListener("magpie-relay-checked", () => { if (ledSpeedLast && $("#ledSpeed")) drawLedSpeed(ledSpeedLast); });
function ledSpeedOrder(list) {
  const { key, dir } = ledSpeedSort;
  const nm = (x) => (x.name || x.model) + (x.provider_name ? "\u0000" + x.provider_name : "");
  return [...list].sort((a, b) => {
    // a model with nothing measured goes last, whichever way it is sorted
    if (key === "tps" || key === "ttft_ms" || key === "ms") {
      const x = a[key] || 0, y = b[key] || 0;
      if (!x !== !y) return x ? -1 : 1;
      if (x !== y) return dir * (x - y);
    } else if (key === "name") {
      const c = nm(a).localeCompare(nm(b));
      if (c) return dir * c;
    } else if (key === "fail") {
      const c = ledFail(a) - ledFail(b);
      if (c) return dir * c;
    } else if (key === "right" || key === "tools") {
      // a provider not checked goes last, whichever way it is sorted
      const x = ledCheckShare(a, key), y = ledCheckShare(b, key);
      if ((x < 0) !== (y < 0)) return x < 0 ? 1 : -1;
      if (x !== y) return dir * (x - y);
    } else if ((a[key] || 0) !== (b[key] || 0)) return dir * ((a[key] || 0) - (b[key] || 0));
    return (b.requests ?? b.tries) - (a.requests ?? a.tries) || nm(a).localeCompare(nm(b));
  });
}
function drawLedSpeed(l) {
  const box = $("#ledSpeed");
  ledSpeedLast = l;
  const byProv = ledSpeedBy === "provider";
  const checks = byProv ? ledChecks() : {};
  // a row of a model a router picked is checked as the router: the model
  // the check can ask for, as the Models list's actions act on it
  const list = ((byProv ? l.provider_speeds : l.speeds) || []).map((x) => byProv ? { ...x, check: checks[x.provider + "\u0000" + (x.asked || x.model)] } : x);
  box.hidden = !(l.speeds?.length || l.provider_speeds?.length);
  box.replaceChildren();
  if (box.hidden) return;
  const head = el("div", "led-bar");
  const title = el("b", "led-spd-t", t("Model speed"));
  title.title = t("Medians of the answered requests that wrote {n} tokens or more", { n: l.speed_min || 100 });
  const by = sessSegs([["model", "Models"], ["provider", "Providers"]], ledSpeedBy, (to) => {
    ledSpeedBy = to;
    try { localStorage.setItem("magpie.ledSpeedBy", to); } catch {}
    if (!LED_SPEED_COLS.concat(to === "provider" ? LED_PROV_COLS : []).some((c) => c.key === ledSpeedSort.key)) ledSpeedSort = { key: "tps", dir: -1 };
    drawLedSpeed(l);
    $("#ledSpeed .segs .opt.on")?.focus({ preventScroll: true });
  });
  by.classList.add("led-spd-by");
  head.append(title, el("span", "grow"), by);
  // Other model shows once a reply named another model than the one asked
  // for, and Answers and Tool calls once a provider was checked; nothing
  // to say before
  const checked = list.some((x) => x.check);
  const cols = byProv ? LED_PROV_COLS.filter((c) => (c.key !== "swapped" || list.some((x) => x.swapped)) && (!["right", "tools"].includes(c.key) || checked)) : LED_SPEED_COLS;
  if (!cols.some((c) => c.key === ledSpeedSort.key)) ledSpeedSort = { key: "tps", dir: -1 };
  const table = el("table", "led-spd" + (byProv ? " by-prov" : ""));
  const hr = el("tr");
  for (const c of cols) {
    const th = el("th", c.key === "name" ? "nm" : "n");
    const on = ledSpeedSort.key === c.key;
    th.setAttribute("aria-sort", on ? (ledSpeedSort.dir > 0 ? "ascending" : "descending") : "none");
    const b = el("button", "led-spd-h" + (on ? " on" : ""), t(c.label));
    b.type = "button";
    if (c.key === "fail") b.title = t("Tries that failed, those handed on to another provider too");
    if (c.key === "swapped") b.title = t("Replies that named another model than the one asked for");
    if (c.key === "right") b.title = t("Right answers in the last check of the model on this provider");
    if (c.key === "tools") b.title = t("Right tool calls in the last check of the model on this provider");
    b.onclick = () => {
      ledSpeedSort = on ? { key: c.key, dir: -ledSpeedSort.dir } : { key: c.key, dir: c.dir };
      drawLedSpeed(l);
      $("#ledSpeed .led-spd-h.on")?.focus({ preventScroll: true });
    };
    th.append(b);
    hr.append(th);
  }
  if (byProv) hr.append(el("th", "act"));
  const thead = el("thead");
  thead.append(hr);
  const body = el("tbody");
  for (const x of ledSpeedOrder(list)) {
    const tr = el("tr");
    const name = el("td", "nm", x.name || x.model);
    name.title = x.name || x.model;
    if (byProv) {
      const sub = el("div", "led-spd-prov", x.provider_name || x.provider);
      name.title += " · " + sub.textContent;
      name.append(sub);
    }
    tr.append(name,
      el("td", "n" + (x.tps ? "" : " faint"), x.tps ? t("{n} tok/s", { n: ledNum(Math.round(x.tps)) }) : "—"),
      el("td", "n" + (x.ttft_ms ? "" : " faint"), x.ttft_ms ? ledTook(x.ttft_ms) : "—"),
      el("td", "n" + (x.ms ? "" : " faint"), x.ms ? ledTook(x.ms) : "—"));
    if (!byProv) {
      tr.append(el("td", "n", ledNum(x.requests)));
      body.append(tr);
      continue;
    }
    const f = ledFail(x);
    const fail = el("td", "n" + (x.failed ? "" : " faint"), x.failed ? (f < 0.001 ? "<0.1%" : (f * 100).toFixed(f < 0.1 ? 1 : 0) + "%") : "0");
    fail.title = t("{n} of {m} failed", { n: ledNum(x.failed || 0), m: ledNum(x.tries) });
    tr.append(el("td", "n", ledNum(x.tries)), fail);
    if (cols.some((c) => c.key === "swapped")) {
      const sw = el("td", "n" + (x.swapped ? "" : " faint"), ledNum(x.swapped || 0));
      sw.title = t("{n} of {m} replies named another model", { n: ledNum(x.swapped || 0), m: ledNum(x.tries) });
      tr.append(sw);
    }
    for (const key of checked ? ["right", "tools"] : []) {
      const c = x.check, of = c && (key === "tools" ? c.tools_of : c.of), n = c && (key === "tools" ? c.tools : c.right);
      const td = el("td", "n" + (!of ? " faint" : n < of ? " off" : ""), of ? n + "/" + of : "—");
      if (of) td.title = t("{n} of {m} right, checked {when}", { n, m: of, when: ago(c.at) });
      tr.append(td);
    }
    // a check of this model on this provider: a few small real calls, made
    // only on the press (relaycheck.js)
    const act = el("td", "act");
    const go = el("button", "text led-spd-check", t("Check…"));
    go.type = "button";
    const checkName = x.asked ? (x.name || "").split(" \u2192 ")[0] || x.asked : x.name || x.model;
    go.title = t("Check {model} on {provider} with a few small real calls", { model: checkName, provider: x.provider_name || x.provider });
    go.onclick = async () => {
      try { window.relayCheck || await import(new URL("relaycheck.js", document.baseURI).href); } catch (err) { return status(err.message, "err"); }
      relayCheck(x.provider, x.asked || x.model, x.provider_name || x.provider, checkName);
    };
    act.append(go);
    tr.append(act);
    body.append(tr);
  }
  table.append(thead, body);
  const scroll = el("div", "led-spd-scroll");
  scroll.append(table);
  box.append(head, scroll);
}

// each MCP tool's calls in the period, while the purpose picks the tool
// calls (tomtanir and lyl50478600 on X): how many, how often, how many
// failed, the most called first (usage.ToolCalls). Their rows are below.
function drawLedTools(l) {
  const box = $("#ledTools");
  const list = l.tools || [];
  box.hidden = !list.length;
  box.replaceChildren();
  if (box.hidden) return;
  const head = el("div", "led-bar");
  head.append(el("b", "led-spd-t", t("Tool calls")), el("span", "grow"));
  // how each server and tool is doing, in the Library's MCP calls view
  // (the owner, 11-29), on this period where it has one
  if (!featuresOff.has("library")) {
    const more = el("button", "text led-tools-more", t("MCP calls"));
    more.type = "button";
    more.append(el("span", "led-tools-chev", "›"));
    more.onclick = async () => {
      const p = period === "last:24h" || period === "today" ? "24h" : period === "30d" ? "30d" : "7d";
      if (await window.show("library") !== false) magpie.call("library", "mcpCalls", p);
    };
    head.append(more);
  }
  const table = el("table", "led-spd led-tools by-prov");
  const hr = el("tr");
  for (const [label, cls] of [["Tool", "nm"], ["Calls", "n"], ["Per day", "n"], ["Failed", "n"]]) hr.append(el("th", cls, t(label)));
  const thead = el("thead");
  thead.append(hr);
  const body = el("tbody");
  const rate = (n) => n.toLocaleString(intlLang(), { maximumFractionDigits: n < 10 ? 1 : 0 });
  for (const x of list) {
    const tr = el("tr");
    const name = el("td", "nm", x.tool || "—");
    const server = el("div", "led-spd-prov", x.server || "magpie");
    name.append(server);
    name.title = (x.tool || "—") + " · " + server.textContent;
    const fail = el("td", "n" + (x.failed ? " off" : " faint"), ledNum(x.failed || 0));
    fail.title = t("{n} of {m} failed", { n: ledNum(x.failed || 0), m: ledNum(x.calls) });
    tr.append(name, el("td", "n", ledNum(x.calls)), el("td", "n", rate(x.per_day || 0)), fail);
    body.append(tr);
  }
  table.append(thead, body);
  const scroll = el("div", "led-spd-scroll");
  scroll.append(table);
  box.append(head, scroll);
}

// ---- what the bytes sent upstream were made of (theforeveriris on X:
// "8.6 GB up from plain-text projects?"). Every request sends the whole
// conversation again, so a request's bytes are about its context; the
// card says so, splits the bytes of the requests whose body magpie read
// into the system prompt, the tools' definitions, images and the
// conversation, and lists them by agent and by model, each with its bytes
// a request. Opened from the ↑ on the Requests card, kept open as left.
let ledUpOpen = false;
try { ledUpOpen = localStorage.getItem("magpie.ledUp") === "1"; } catch {}
const LED_UP_PARTS = [
  ["conv", "Conversation", "c1"],
  ["tools", "Tool definitions", "c2"],
  ["system", "System prompt", "c3"],
  ["images", "Images", "c4"],
  ["rest", "Not measured", ""],
];
function ledUpParts(x) {
  const sys = x.up_system || 0, tools = x.up_tools || 0, images = x.up_images || 0;
  const measured = Math.min(x.up_measured || 0, x.up_bytes || 0);
  return { conv: Math.max(0, measured - sys - tools - images), tools, system: sys, images, rest: Math.max(0, (x.up_bytes || 0) - measured) };
}
const ledUpEach = (x) => (x.up_calls > 0 ? (x.up_bytes || 0) / x.up_calls : 0);
function drawLedUp(l, entering) {
  const box = $("#ledUp");
  box.hidden = !ledUpOpen || !(l.up_bytes > 0);
  box.replaceChildren();
  if (box.hidden) return;
  const head = el("div", "led-bar");
  head.append(el("b", "led-spd-t", t("Sent upstream")), el("span", "grow"));
  const each = ledUpEach(l);
  if (each) head.append(el("span", "led-up-each", t("≈ {size} a request", { size: fmtBytes(each) })));
  const close = el("button", "text led-up-x", "×");
  close.type = "button";
  close.setAttribute("aria-label", t("Close"));
  close.onclick = () => ledUpToggle(false);
  head.append(close);
  const note = el("p", "led-up-note", t("Each request sends the whole conversation again, with the system prompt and the tools' definitions, so a request's bytes grow with its context."));
  const parts = ledUpParts(l);
  const bar = el("div", "led-up-bar");
  bar.setAttribute("role", "img");
  const legend = el("div", "led-up-legend");
  const said = [];
  for (const [key, label, c] of LED_UP_PARTS) {
    const n = parts[key];
    if (!(n > 0)) continue;
    const share = n / l.up_bytes;
    const seg = el("i", "led-up-seg " + key);
    if (c) seg.style.background = "var(--" + c + ")";
    seg.style.flexGrow = String(share);
    seg.title = t(label) + ": " + fmtBytes(n) + " (" + (100 * share).toFixed(1) + "%)";
    bar.append(seg);
    const item = el("span", "led-up-key " + key);
    const dot = el("i", "dot");
    if (c) dot.style.background = "var(--" + c + ")";
    item.append(dot, el("span", "", t(label)), el("b", "", fmtBytes(n)), el("span", "pc", (100 * share < 1 ? "<1" : Math.round(100 * share)) + "%"));
    if (key === "rest") item.title = t("Requests whose body magpie didn't read: a Responses WebSocket's turns, and bodies it couldn't take apart");
    legend.append(item);
    said.push(t(label) + " " + fmtBytes(n));
  }
  bar.setAttribute("aria-label", said.join(", "));
  const lists = el("div", "led-up-lists");
  for (const [dim, title] of [["agent", "Agent"], ["model", "Model"]]) {
    const rows = (l.by?.[dim] || []).filter((s) => s.up_bytes > 0).sort((a, b) => b.up_bytes - a.up_bytes);
    if (!rows.length) continue;
    const table = el("table", "led-spd led-up-by");
    const hr = el("tr");
    hr.append(el("th", "nm", t(title)), el("th", "n", t("Bytes sent")), el("th", "n", t("Per request")));
    const thead = el("thead");
    thead.append(hr);
    const body = el("tbody");
    const top = rows[0].up_bytes;
    for (const s of rows.slice(0, 8)) {
      const tr = el("tr");
      const nm = el("td", "nm");
      const name = s.name || s.id || "—";
      nm.append(el("span", "", dim === "agent" ? t(name) : name));
      nm.title = name;
      const meter = el("i", "led-up-meter");
      meter.style.width = (100 * s.up_bytes / top).toFixed(1) + "%";
      nm.append(meter);
      tr.append(nm, el("td", "", fmtBytes(s.up_bytes)), el("td", ledUpEach(s) ? "" : "faint", ledUpEach(s) ? fmtBytes(ledUpEach(s)) : "—"));
      body.append(tr);
    }
    table.append(thead, body);
    lists.append(table);
  }
  box.append(head, note, bar, legend, lists);
  if (entering && box.animate) {
    const still = calm();
    box.animate([{ opacity: 0, transform: still ? "none" : "translateY(-4px)" }, { opacity: 1, transform: "none" }], { duration: 200, easing: "cubic-bezier(.23, 1, .32, 1)" });
  }
}
let ledUpLast = null;
function ledUpToggle(open) {
  ledUpOpen = open;
  try { localStorage.setItem("magpie.ledUp", open ? "1" : "0"); } catch {}
  for (const b of document.querySelectorAll("#ledKpi .led-up-open")) b.setAttribute("aria-expanded", String(open));
  if (ledUpLast) drawLedUp(ledUpLast, open);
  if (!open) $("#ledKpi .led-up-open")?.focus({ preventScroll: true });
}

function renderLedgerDash(l) {
  const dash = $("#ledDash");
  dash.hidden = !l.total && !l.day;
  if (dash.hidden) return;
  drawLedSpeed(l);
  drawLedTools(l);
  ledUpLast = l;
  drawLedUp(l);
  const total = allTokens(l);
  // of the calls whose vendor counted the cache: none when no call's was (#3464)
  const rate = cacheHitOf(l);
  const strip = $("#ledKpi");
  strip.replaceChildren();
  const block = (label, value, sub, cls, title) => {
    const b = el("div", "blk");
    if (title) b.title = title;
    // a value in parts (an array) keeps each whole, wrapping between them
    const v = el("span", "v" + (cls ? " " + cls : "") + (Array.isArray(value) ? " parts" : ""), Array.isArray(value) ? undefined : value);
    // (a space between two stays out of them: one leading a part is dropped)
    if (Array.isArray(value)) value.forEach((x, i) => v.append(...(i && /^\s/.test(x) ? [" "] : []), el("span", "", x.trim())));
    b.append(el("span", "k", t(label)), v);
    if (sub) b.append(sub);
    strip.append(b);
    return b;
  };
  const line = (...parts) => { const s = el("span", "sub"); s.append(...parts); return s; };
  // a line holding a count's button wraps rather than cut the button off
  // (German's "nach erneutem Versuch beantwortet" runs past a narrow card)
  const jumps = (...parts) => { const s = line(...parts); s.classList.add("jumps"); return s; };
  // its parts kept whole, the cache's going under in a card too narrow for
  // all three rather than cut (#2378: 缓存 879… in a wide window's five cards)
  const tokParts = line(...usageParts([t("{a} in · {b} out", { a: fmtN(l.input), b: fmtN(l.output) }), t("{a} cache", { a: fmtN(l.cache_read + l.cache_write) })]));
  tokParts.classList.add("parts");
  block("Tokens", fmtN(total), tokParts, "", ledNum(total));
  // a request is counted once, by how it ended: one a later try answered
  // is not a failure, and is counted beside them as answered on a retry
  // (小一 on Discord). Each count is a button for its requests in the list.
  const jump = (text, to, title) => {
    const b = el("button", "led-jump" + (to === "failed" ? " led-failed" : "") + (ledStatusOf() === to ? " on" : ""), text);
    b.type = "button";
    b.title = title;
    b.setAttribute("aria-pressed", ledStatusOf() === to ? "true" : "false");
    b.onclick = () => ledShowStatus(ledStatusOf() === to ? "" : to);
    return b;
  };
  // the share that succeeded is of the requests that ended in an answer or
  // an error: not those their agent canceled, which are counted apart
  const settled = l.calls - (l.canceled || 0);
  block("Requests", fmtN(l.calls), l.errors
    ? jumps(jump(t("{n} failed", { n: fmtN(l.errors) }), "failed", t("Show the requests a try failed on, with those a later try answered")), " · " + t("{p} succeeded", { p: (100 * (1 - l.errors / settled)).toFixed(1) + "%" }))
    : line(t("none failed")), "", exactN(l.calls));
  if (l.retried) strip.lastChild.append(jumps(jump(t("{n} answered on a retry", { n: fmtN(l.retried) }), "retried", t("Show only the requests answered on a retry"))));
  if (l.canceled) {
    const c = line(t("{n} canceled", { n: fmtN(l.canceled) }));
    c.title = t("Canceled by the agent before an answer came: a reply stopped, or a message sent while it was coming. Not counted as failed.");
    strip.lastChild.append(c);
  }
  // the period's traffic, of the requests that kept it: up and down, and
  // what DeepSeek's image files saved on the way up. Its parts kept whole,
  // the saving going under in a card too narrow for all three rather than
  // cut (matrix0487 on Discord: "图片文件省下 44…")
  if (l.up_bytes > 0 || l.down_bytes > 0) {
    const io = line(...usageParts(["↑ " + fmtBytes(l.up_bytes || 0), "↓ " + fmtBytes(l.down_bytes || 0), ...(l.image_files_saved > 0 ? [t("{n} saved by image files", { n: fmtBytes(l.image_files_saved) })] : [])]));
    io.classList.add("parts", "led-io");
    io.title = t("Sent upstream") + ": " + ledNum(l.up_bytes || 0) + " B\n" + t("Received") + ": " + ledNum(l.down_bytes || 0) + " B";
    // the ↑ opens what those bytes were made of (drawLedUp)
    if (l.up_bytes > 0) {
      const up = io.firstElementChild;
      const b = el("button", "led-jump led-up-open", up.textContent);
      b.type = "button";
      b.title = t("What the bytes sent upstream were made of");
      b.setAttribute("aria-controls", "ledUp");
      b.setAttribute("aria-expanded", String(ledUpOpen));
      b.onclick = () => ledUpToggle(!ledUpOpen);
      up.replaceChildren(b);
    }
    strip.lastChild.append(io);
  }
  // and how fast it flows now, while requests are in flight (ledFlow)
  strip.lastChild.append(ledFlowLine());
  const c = fmtCost(l, l.provider);
  // the count in the words the quick panel uses too, the whole sentence on
  // hover (tenacious_eagle on Discord)
  block("Cost", c || "—", line(l.unpriced ? unpricedCalls(l.unpriced) : t("effective prices")), c ? "cost" : "", l.unpriced ? unpricedCallsWhy(l.unpriced) : "");
  const hit = block("Cache hit rate", rate === null ? "—" : hitPct(rate), cacheLeftOut(l) ? line(cacheLeftOut(l)) : null, "", tipOf(t("The share of the prompt read from the cache"), rate === null ? "" : cacheHitTip(l)));
  const meter = el("div", "meter"), fill = el("i");
  fill.style.width = (100 * (rate || 0)).toFixed(1) + "%";
  meter.append(fill);
  hit.append(meter);
  // how fast the streamed replies wrote, and how long they took to begin (#860):
  // the figure of more replies, its count beside it; the other under it; the
  // wait for the first token on a line of its own, with how many it is of
  // (Fallmonkey on Discord)
  const gs = ledGroupSpeed(l);
  const ttft = ledTTFT(l) ? t("first token in {ms} on average", { ms: ledTook(ledTTFT(l)) }) + " · " + t(l.timed === 1 ? "{k} timed reply" : "{k} timed replies", { k: ledNum(l.timed) }) : t("no streamed replies timed");
  const speedCard = block("Output speed", gs ? gs.mainParts : "—", gs?.other ? line(gs.other) : null,
    "", [gs?.title, t("All output tokens the vendor counted, reasoning and tool calls included, a second from the first output to the end, over the streamed replies") + ". " + t("A reply whose stream didn't show its reasoning being written is timed from when its request went out")].filter(Boolean).join("\n"));
  speedCard.append(Object.assign(line(ttft), { className: "sub ttft" }));
  drawLedTrend();
}

// ---- how fast the gateway's traffic flows now
//
// Under the period's "↑ up · ↓ down", while requests are in flight: the
// bytes the gateway's requests sent up and read back in the last few
// seconds, a second apart, as "↑ 1.2 MB/s · ↓ 40 KB/s" (songlairui on X).
// The gateway counts them as they go (/api/usage/traffic), a stream's
// reply as it comes, so nothing waits for a request to end. Read only
// while the Requests are looked at; nothing shown when another magpie
// serves the gateway, or when nothing is in flight and nothing flowed.
const LED_FLOW_EVERY = 1000, LED_FLOW_SPAN = 3000;
const ledFlow = { samples: [], timer: 0, text: "", reading: false };
function ledFlowLine() {
  const s = el("span", "sub led-rate");
  s.hidden = !ledFlow.text;
  s.textContent = ledFlow.text;
  ledFlowStart();
  return s;
}
function ledFlowShow(text) {
  ledFlow.text = text;
  for (const s of document.querySelectorAll("#ledKpi .led-rate")) {
    if (s.textContent !== text) s.textContent = text;
    s.hidden = !text;
  }
}
const ledFlowOn = () => view === "usage" && usageTab === "requests" && !document.hidden;
function ledFlowStart() {
  if (ledFlow.timer || !ledFlowOn()) return;
  ledFlow.timer = setInterval(ledFlowTick, LED_FLOW_EVERY);
  ledFlowTick();
}
function ledFlowStop() {
  clearInterval(ledFlow.timer);
  ledFlow.timer = 0;
  ledFlow.samples = [];
  ledFlowShow("");
}
async function ledFlowTick() {
  if (!ledFlowOn()) return ledFlowStop();
  if (ledFlow.reading) return;
  ledFlow.reading = true;
  let x;
  try { x = await api("usage/traffic"); } catch { x = null; } finally { ledFlow.reading = false; }
  if (!ledFlow.timer) return;
  if (!(x?.up >= 0 && x?.down >= 0)) { ledFlow.samples = []; return ledFlowShow(""); }
  // Measure between counter reads, including when the replies arrive unevenly
  const stamped = Number.isFinite(x.sampled_ms);
  const now = stamped ? x.sampled_ms : performance.now(), ss = ledFlow.samples;
  if (ss.length && (ss.at(-1).stamped !== stamped || now <= ss.at(-1).at)) ss.length = 0;
  // a gateway started again counts from 0: what came before is gone
  if (ss.length && (x.up < ss.at(-1).up || x.down < ss.at(-1).down)) ss.length = 0;
  ss.push({ at: now, stamped, up: x.up, down: x.down });
  while (ss.length > 2 && now - ss[1].at >= LED_FLOW_SPAN) ss.shift();
  const a = ss[0], dt = (now - a.at) / 1000;
  const up = dt > 0 ? (x.up - a.up) / dt : 0, down = dt > 0 ? (x.down - a.down) / dt : 0;
  if (!(x.requests > 0) && !(up > 0) && !(down > 0)) return ledFlowShow("");
  const rate = (v) => t("{n}/s", { n: fmtBytes(Math.round(v)) });
  ledFlowShow(dt > 0 ? "↑ " + rate(up) + " · ↓ " + rate(down) : "");
}
document.addEventListener("visibilitychange", () => { if (document.hidden) ledFlowStop(); else if ($("#ledKpi .led-rate")) ledFlowStart(); });

// the chart's two looks, as a pair of icons beside the metrics: columns
// (the default) or lines
const LED_STYLES = [["bars", "Bar chart", "M3.5 13V8.5M8 13V3.5M12.5 13V6.5"], ["line", "Line chart", "M2.5 11.5 6 7.5l3 2.5 4.5-6"]];
function ledStyle(host) {
  const cur = ledLine ? "line" : "bars";
  host.setAttribute("role", "group");
  host.setAttribute("aria-label", t("Chart style"));
  host.replaceChildren();
  for (const [id, name, d] of LED_STYLES) {
    const b = el("button", "opt" + (id === cur ? " on" : ""));
    b.type = "button";
    b.dataset.style = id;
    b.title = t(name);
    b.setAttribute("aria-label", t(name));
    b.setAttribute("aria-pressed", id === cur ? "true" : "false");
    b.append(svg(d, 14, 1.7));
    b.onclick = () => {
      if (id === cur) return;
      ledLine = id === "line";
      try { localStorage.setItem("magpie.ledChart", id); } catch {}
      drawLedTrend();
    };
    host.append(b);
  }
  slide(host, "ledStyle");
}

// The chart as lines (drawLedColumns' box.drawn): the columns drawn on its
// axis are taken away and each one told apart becomes a line through its
// points. Tokens, cost and requests use each series' own value, with its
// band softly filled down to zero; speeds don't add up, so each
// model's line is at its own speed, broken where it had none, over the
// point's own speed dashed, and so is a first token's wait. The tooltip, the hover, a day's pick and the
// ranking's emphasis are drawLedColumns' own, over the same slots.
// A smooth line through points [x, y], as d3's curveMonotoneX draws it
// (Fritsch–Carlson): it bends between points but never past one, so a
// quiet hour isn't drawn dipping under zero or a peak over its value.
// "from" starts it ("M", or "L" to go on from where a path is).
function ledCurve(ps, from = "M") {
  const n = ps.length, f = (v) => v.toFixed(1);
  if (!n) return "";
  let d = from + f(ps[0][0]) + " " + f(ps[0][1]);
  if (n === 1) return d;
  const s = [], m = [];
  for (let i = 0; i < n - 1; i++) s.push((ps[i + 1][1] - ps[i][1]) / (ps[i + 1][0] - ps[i][0]));
  for (let i = 1; i < n - 1; i++) {
    const h0 = ps[i][0] - ps[i - 1][0], h1 = ps[i + 1][0] - ps[i][0], p = (s[i - 1] * h1 + s[i] * h0) / (h0 + h1);
    m[i] = s[i - 1] * s[i] <= 0 ? 0 : (Math.sign(s[i - 1]) + Math.sign(s[i])) * Math.min(Math.abs(s[i - 1]), Math.abs(s[i]), Math.abs(p) / 2);
  }
  m[0] = n > 2 ? (3 * s[0] - m[1]) / 2 : s[0];
  m[n - 1] = n > 2 ? (3 * s[n - 2] - m[n - 2]) / 2 : s[0];
  for (let i = 0; i < n - 1; i++) {
    const [xa, ya] = ps[i], [xb, yb] = ps[i + 1], dx = (xb - xa) / 3;
    d += "C" + f(xa + dx) + " " + f(ya + dx * m[i]) + " " + f(xb - dx) + " " + f(yb - dx * m[i + 1]) + " " + f(xb) + " " + f(yb);
  }
  return d;
}

function ledLines(g, Y, x0, slot, segs) {
  const l = ledger, pts = l?.series || [], metric = ledMetric, split = ledSplit;
  for (const r of segs) r.remove();
  segs.length = 0;
  if (!l) return;
  const speed = ledMean(metric);
  const { top, list } = ledCategories(l.chartBy ? { by: l.chartBy } : l, split, metric, true);
  const X = (i) => x0 + slot * i, dot = slot >= 12 ? 4.5 : 3;
  const at = (i, v) => [X(i), Y(v)];
  // each one goes under those before it, so a band never covers
  // the line under it
  let head = null;
  const totals = pts.map((p) => ledValue(metric, p));
  // one series: its line, the dots at its points and the band under it
  const series = (key, color, vals, base, dashed) => {
    const s = sv("g", { class: "col ln", "data-k": key, "data-day": l.day || "", "data-color": color }, { stroke: color });
    // each unbroken run is one smooth curve; a point alone in its run has
    // no line to sit on, so it is a dot
    let line = "", dots = "", run = [];
    const end = () => {
      if (run.length === 1 && !dashed) dots += "M" + run[0][0].toFixed(1) + " " + run[0][1].toFixed(1) + "h0";
      line += ledCurve(run);
      run = [];
    };
    vals.forEach((v, i) => { if (v == null) end(); else run.push(at(i, v)); });
    end();
    if (!line) return;
    if (base) {
      const up = ledCurve(vals.map((v, i) => at(i, v)));
      const down = ledCurve(base.map((v, i) => at(i, v)).reverse(), "L");
      s.append(sv("path", { d: up + down + "Z", class: "band" }, { fill: color }));
    }
    s.append(sv("path", { d: line, class: "line" + (dashed ? " all" : "") }));
    if (dots) s.append(sv("path", { d: dots, class: "dots" }, { strokeWidth: dot }));
    head = g.insertBefore(s, speed ? null : head);
    segs.push(s);
  };
  if (speed) {
    series("\0all", "var(--muted)", totals.map((v) => (v > 0 ? v : null)), null, true);
    const rest = new Map(pts.flatMap((p) => ledOthers(p.by?.[split] || {}, top, list, metric)).map((c) => [c.id, c]));
    for (const c of [...top, ...rest.values()]) series(c.id, c.color, pts.map((p) => ledPart(metric, p.by?.[split]?.[c.id] || {}) || null));
    return;
  }
  const under = pts.map(() => 0);
  const parts = top.map((c) => [c.id, c.color, pts.map((p) => ledPart(metric, p.by?.[split]?.[c.id] || {}))]);
  parts.push(["\0other", "var(--faint)", pts.map((p, i) => Math.max(0, totals[i] - parts.reduce((a, x) => a + x[2][i], 0)))]);
  for (const [key, color, vs] of parts) {
    if (vs.some((v) => v > 0)) series(key, color, vs, under);
  }
  // one folded into Other, while the ranking has it stand out. The one drawn
  // before it is gone, so it goes under the last of the chart's own
  const last = head;
  return (k) => { head = last; series(k, "var(--faint)", pts.map((p) => ledPart(metric, p.by?.[split]?.[k] || {})), under); };
}

function drawLedTrend() {
  const l = ledger;
  if (!l || $("#ledDash").hidden) return;
  // the two switches
  const pill = (host, key, opts, cur, pick) => {
    host.replaceChildren();
    for (const [id, name] of opts) {
      const b = el("button", "opt" + (id === cur ? " on" : ""), t(name));
      b.onclick = () => { if (id !== cur) pick(id); };
      host.append(b);
    }
    slide(host, key);
  };
  pill($("#ledMetric"), "ledMetric", LED_TREND, ledMetric, (id) => { ledMetric = id; try { localStorage.setItem("magpie.ledMetric", id); } catch {} drawLedTrend(); });
  ledStyle($("#ledStyle"));
  const keyed = (l.callerKeys || []).length > 0;
  if (ledSplit === "callerKey" && !keyed) ledSplit = "model";
  pill($("#ledSplit"), "ledSplit", LED_SPLITS.filter(([id]) => id !== "callerKey" || keyed), ledSplit, (id) => { ledSplit = id; drawLedTrend(); });
  const chart = $("#ledChart"), rank = $("#ledRank");
  chart.drawn = ledLine ? ledLines : null;
  drawLedColumns(chart, l, ledSplit, ledMetric, false, (day) => {
    ledDay = ledDay === day ? "" : day;
    ledLent.add("day");
    ledOffset = 0;
    loadLedger().catch((e) => status(e.message, "err"));
  });
  rank.chart = chart;
  if (!rank.rail) ledRail($("#ledRail"), rank);
  const picked = ledSplit === "provider" ? ledProvider : ledSplit === "agent" ? ledAgent : ledSplit === "callerKey" ? ledCallerKey
    : ledSplit === "modelAt" ? (ledProvider && ledModel && !(ledProvider + ledModel).includes("\n") ? ledProvider + "/" + ledModel : "") : ledModel;
  drawLedRank(rank, l, ledSplit, ledMetric, picked, (x) => {
    // a click lists only that one's requests; on the one listed, all again
    if (ledSplit === "modelAt") {
      // provider/model: both filters, the provider's id has no "/"
      const q = $("#ledQ"), cut = x.id.indexOf("/"), off = picked === x.id;
      const prov = x.id.slice(0, cut), mod = x.id.slice(cut + 1);
      const keepProv = !!ledProvider && !ledLent.has("provider") && ledProvider === prov;
      const keepModel = !!ledModel && !ledLent.has("model") && ledModel === mod;
      if (keepProv && keepModel) return;
      if (!keepProv) {
        ledProvider = off ? "" : prov;
        ledLent.add("provider");
      }
      if (!keepModel) {
        ledModel = off ? "" : mod;
        ledQuery = ledModel; q.value = ledQuery;
        ledLent.add("model");
      }
    } else if (ledSplit === "provider") { ledProvider = ledProvider === x.id ? "" : x.id; ledLent.add("provider"); }
    else if (ledSplit === "agent") { ledAgent = ledAgent === x.id ? "" : x.id; ledLent.add("agent"); }
    else if (ledSplit === "callerKey") { ledCallerKey = ledCallerKey === x.id ? "" : x.id; ledLent.add("callerKey"); }
    else { const q = $("#ledQ"); ledModel = ledModel === x.id ? "" : x.id; ledQuery = ledModel; q.value = ledQuery; ledLent.add("model"); }
    ledOffset = 0;
    loadLedger().catch((e) => status(e.message, "err"));
  }, false);
}
// ---------- the heatmap (#1369) ----------
//
// The last 53 weeks a day each, Monday on top, as a calendar of
// contributions lays them out: each day as dark as it is busy among the
// others, by tokens, requests or cost. It is of the requests the filters
// above keep, whatever the period (the server's /api/usage/heatmap, read
// from the same index as the page), its days in the gateway's time zone. A
// narrow window scrolls it sideways inside its card, the newest week in
// sight; the pointer on a day says its date and what it had.
let ledHeat = null, ledHeatWant = "", ledHeatMetric = "tokens";
try {
  const m = localStorage.getItem("magpie.ledHeatMetric");
  if (["tokens", "calls", "cost"].includes(m)) ledHeatMetric = m;
} catch {}
const LED_HEAT = [["tokens", "Tokens"], ["calls", "Requests"], ["cost", "Cost"]];
function ledHeatParams() {
  const q = new URLSearchParams(ledParams());
  q.delete("period");
  q.delete("day");
  return q.toString();
}
async function loadLedHeat() {
  const want = ledHeatParams();
  ledHeatWant = want;
  const h = await ledRead("heat", "usage/heatmap?", want).catch((e) => { if (ledAborted(e)) return ledAborted; throw e; });
  if (h === ledAborted) return;
  if (want !== ledHeatWant) return; // another filter was picked meanwhile
  if (ledHeat && ledHeat.want === want && JSON.stringify(ledHeat.data) === JSON.stringify(h)) return;
  ledHeat = { want, data: h };
  if (view === "usage" && usageTab === "requests") drawLedHeat();
}
const ledHeatDate = (s) => { const [y, m, d] = String(s).split("-").map(Number); return new Date(y, m - 1, d); };
// metric: what the heatmap is coloured by, shown first; provider: the one
// the heatmap is of, whose currency its costs are in, or none
function ledHeatTip(x, metric = ledHeatMetric, provider = new URLSearchParams(ledHeat?.want).get("provider") || "") {
  const loc = intlLang();
  const tip = el("div");
  tip.append(el("b", "", x.day.toLocaleDateString(loc, { year: "numeric", month: "short", day: "numeric", weekday: "short" })));
  if (!x.calls) {
    tip.append(el("span", "", t("No requests")));
    return tip;
  }
  const parts = [t("{n} tokens", { n: fmtN(x.tokens) }), t(x.calls === 1 ? "{n} request" : "{n} requests", { n: ledNum(x.calls) })];
  // of one provider's calls, while the filters keep only its
  const c = fmtCost(x, provider);
  if (c) parts.push(c);
  const order = { tokens: 0, calls: 1, cost: 2 }[metric];
  if (order && parts[order]) parts.unshift(...parts.splice(order, 1)); // the metric shown first
  tip.append(el("span", "", parts.join(" · ")));
  return tip;
}
function drawLedHeat() {
  const box = $("#ledHeat"), h = ledHeat?.data;
  const at = new Map((h?.days || []).map((d) => [d.date, d]));
  box.hidden = !h?.from || !h?.to || ![...at.values()].some((d) => d.calls > 0);
  if (box.hidden) return;
  const first = ledHeatDate(h.from), last = ledHeatDate(h.to);
  const days = [];
  for (const d = new Date(first); d <= last; d.setDate(d.getDate() + 1)) {
    const x = at.get(sessISO(d)) || { calls: 0, tokens: 0, cost: 0 };
    days.push({ ...x, day: new Date(d) });
  }
  const value = (x) => ledHeatMetric === "cost" ? x.cost : ledHeatMetric === "calls" ? x.calls : x.tokens;
  const lv = sessLevels(days.map(value));
  const seg = $("#ledHeatMetric");
  seg.replaceChildren();
  for (const [id, name] of LED_HEAT) {
    const b = el("button", "opt" + (id === ledHeatMetric ? " on" : ""), t(name));
    b.type = "button";
    b.onclick = () => {
      if (id === ledHeatMetric) return;
      ledHeatMetric = id;
      try { localStorage.setItem("magpie.ledHeatMetric", id); } catch {}
      drawLedHeat();
    };
    seg.append(b);
  }
  slide(seg, "ledHeatMetric");
  const scroll = $("#ledHeatScroll");
  // the same days in the same language keep their cells, coloured again, so
  // a refresh moves nothing and the scroll stays where the reader left it
  const shape = [h.from, h.to, locale].join("|");
  let grid = scroll.querySelector(".heat-grid");
  if (!grid || grid.dataset.shape !== shape) {
    grid = heatGridOf(days);
    grid.dataset.shape = shape;
    grid.onpointerover = (e) => { if (e.target.dataset?.date) ledHeatShow(e.target); };
    grid.onpointerleave = () => { $("#ledHeatTip").hidden = true; };
    scroll.replaceChildren(grid);
    if (!scroll.onscroll) {
      // the newest week in sight, by the card's own scroll, never the page's:
      // kept there as the card is laid out or resized, until the reader
      // scrolls it back, and again once they scroll to the end
      scroll.onscroll = () => {
        $("#ledHeatTip").hidden = true;
        // its own scroll to the end, seen after the card narrowed, is not the reader's
        if (scroll.clientWidth && scroll.scrollLeft !== ledHeatSetAt) ledHeatAtEnd = scroll.scrollLeft >= scroll.scrollWidth - scroll.clientWidth - 2;
      };
    }
    ledHeatSized.disconnect();
    ledHeatSized.observe(scroll);
    ledHeatSized.observe(grid);
    ledHeatKeepEnd();
  }
  grid.setAttribute("aria-label", t("Usage heatmap"));
  const cells = grid.querySelectorAll("i");
  days.forEach((x, i) => {
    const c = cells[i];
    c.className = "l" + lv(value(x));
    c.day = x;
  });
  const legend = box.querySelector(".heat-foot");
  legend.replaceChildren(sessLegend());
  const tip = $("#ledHeatTip");
  if (!tip.hidden && tip.cell?.isConnected) ledHeatShow(tip.cell);
  else tip.hidden = true;
}
// heatGridOf lays days, a Monday first, out as weeks of days, Monday on
// top: the weekdays named every other row at the edge, a month over the
// week it begins in, and a cell a day (its date in data-date), to colour
const heatGridOf = (days) => {
  const grid = el("div", "heat-grid");
  grid.setAttribute("role", "img");
  const names = sessWeekdays();
  // every row has its place at the edge, named every other day
  for (let i = 0; i < 7; i++) {
    const l = el("span", "wd", i % 2 ? "" : names[i]);
    l.style.gridArea = `${i + 2} / 1`;
    grid.append(l);
  }
  const loc = intlLang();
  const weeks = Math.ceil(days.length / 7), labels = [];
  grid.style.setProperty("--wk", weeks);
  let month = -1;
  days.forEach((x, i) => {
    const w = Math.floor(i / 7), wd = i % 7;
    if (wd === 0 && x.day.getMonth() !== month) {
      month = x.day.getMonth();
      // a month mostly gone in the first week is left unnamed, so as not
      // to crowd out the next one's name, and so is one begun in the last
      // week, with no room for its name
      if ((!labels.length || w - labels.at(-1).w >= 3) && !(w === 0 && x.day.getDate() > 14) && w < weeks - 1) {
        const m = el("span", "mo", x.day.toLocaleDateString(loc, { month: "short" }));
        labels.push({ m, w });
        grid.append(m);
      }
    }
    const c = el("i");
    c.dataset.date = sessISO(x.day);
    c.style.gridArea = `${wd + 2} / ${w + 2}`;
    grid.append(c);
  });
  // a month's name spans its weeks up to the next name, cut there, so a
  // long one never widens the grid past its last week
  labels.forEach(({ m, w }, i) => { m.style.gridArea = `1 / ${w + 2} / 2 / ${(labels[i + 1]?.w ?? weeks) + 2}`; });
  return grid;
};

// ---------- the tray panel's heatmap ----------
//
// The panel's Usage tab ends in the heatmap's recent weeks (eiyuuzaki2333 on
// X: a heatmap like GitHub's, "also in the tray form"): as many weeks as its
// card has room for, Monday on top, of the provider and computer picked
// above, coloured by the tab's own Tokens / Cost / Requests switch, the days
// graded among the ones shown. It is /api/usage/heatmap, the Requests tab's,
// read when a pick changes and otherwise at most once a minute; the tab's
// own reads every 10s don't wait for it. No calls in its weeks, no card.
let panelHeat = null, panelHeatAt = 0, panelHeatFlight = null; // flight: the picks being read
const PANEL_HEAT_EVERY = 60e3;
function panelHeatWant() {
  const q = new URLSearchParams();
  if (panelUseProvider) q.set("provider", panelUseProvider);
  if (panelUseComputer) q.set("computer", panelUseComputer);
  return q.toString();
}
function panelHeatLoad() {
  const want = panelHeatWant();
  if (panelHeatFlight === want) return;
  if (panelHeat?.want === want && performance.now() - panelHeatAt < PANEL_HEAT_EVERY) return;
  panelHeatFlight = want;
  api("usage/heatmap?" + want).then((h) => {
    if (panelHeatWant() !== want) return; // another pick meanwhile: its own read is on its way
    panelHeatAt = performance.now();
    const same = panelHeat?.want === want && JSON.stringify(panelHeat.data) === JSON.stringify(h);
    panelHeat = { want, data: h };
    const card = $("#panelUsage .pu-heat");
    if (same || !card) return;
    card.replaceWith(panelHeatCard());
    fit();
  }).catch(() => {}).finally(() => { if (panelHeatFlight === want) panelHeatFlight = null; });
}

// The short invitation belongs to the year, not to the panel's period,
// computer or provider. Dismissing it leaves Overview's entry alone.
function panelYearCard() {
  const d = new Date(), year = usageReviewYear(d);
  if (d.getMonth() !== 0 && !(d.getMonth() === 11 && d.getDate() >= 21)) return;
  if (kept("panelYearDismissed", 0) === year) return;
  const card = el("div", "pu-year");
  const open = el("button", "pu-review"), dismiss = el("button", "pu-dismiss", "×");
  open.dataset.feature = "usage";
  open.type = dismiss.type = "button";
  open.append(el("b", "", t("{year} in review", { year })), el("span", "", t("Open recap") + " ›"));
  open.onclick = () => api("window/main?view=usage&tab=usage&recap=1", {}).catch(statusErr);
  dismiss.title = dismiss.ariaLabel = t("Dismiss this year's reminder");
  dismiss.onclick = () => {
    keep("panelYearDismissed", year);
    card.remove();
  };
  card.append(open, dismiss);
  return card;
}

// The card, drawn from what was read for the picks shown (nothing yet, or
// another pick's: hidden), and a read asked for when that is old.
function panelHeatCard() {
  const card = el("div", "pu-heat");
  card.hidden = true;
  panelHeatLoad();
  const h = panelHeat?.want === panelHeatWant() ? panelHeat.data : null;
  const at = new Map((h?.days || []).map((d) => [d.date, d]));
  if (!h?.to || ![...at.values()].some((d) => d.calls > 0)) return card;
  // the weeks the panel has room for: the card's content width less the
  // days' names, at a cell of at least 11px and a 3px gap
  const room = ($("#panelUsage")?.clientWidth || 400) - 2 * 10 - 30;
  const weeks = Math.max(8, Math.min(53, Math.floor((room + 3) / 14)));
  const last = ledHeatDate(h.to), first = new Date(last);
  first.setDate(first.getDate() - ((last.getDay() + 6) % 7) - 7 * (weeks - 1)); // a Monday
  const days = [];
  for (const d = new Date(first); d <= last; d.setDate(d.getDate() + 1)) {
    const x = at.get(sessISO(d)) || { calls: 0, tokens: 0, cost: 0 };
    days.push({ ...x, day: new Date(d) });
  }
  if (!days.some((x) => x.calls > 0)) return card;
  const metric = panelUseMetric;
  const value = (x) => metric === "cost" ? x.cost : metric === "calls" ? x.calls : x.tokens;
  const lv = sessLevels(days.map(value));
  const grid = heatGridOf(days);
  grid.setAttribute("aria-label", t("Usage heatmap"));
  grid.querySelectorAll("i").forEach((c, i) => {
    c.className = "l" + lv(value(days[i]));
    c.day = days[i];
  });
  const tip = el("div", "heat-tip");
  tip.hidden = true;
  grid.onpointerover = (e) => {
    const c = e.target;
    if (!c.day) return;
    tip.replaceChildren(...ledHeatTip(c.day, metric, panelUseProvider).children);
    tip.hidden = false;
    const b = card.getBoundingClientRect(), r = c.getBoundingClientRect();
    const w = tip.offsetWidth, hgt = tip.offsetHeight;
    tip.style.left = Math.max(6, Math.min(b.width - w - 6, r.left - b.left + r.width / 2 - w / 2)) + "px";
    let top = r.top - b.top - hgt - 6;
    if (top < 4) top = r.bottom - b.top + 6;
    tip.style.top = top + "px";
  };
  grid.onpointerleave = () => { tip.hidden = true; };
  const head = el("div", "pu-heat-head");
  head.append(el("b", "", t("Usage heatmap")), sessLegend());
  card.append(head, grid, tip);
  card.hidden = false;
  return card;
}
// the tab drawn before this script ran is drawn again, with the card
if (mode === "panel" && panelUse && panelTab === "stats") renderPanelUse();
let ledHeatAtEnd = true, ledHeatSetAt = -1;
const ledHeatSized = new ResizeObserver(() => ledHeatKeepEnd());
function ledHeatKeepEnd() {
  const scroll = $("#ledHeatScroll");
  if (!ledHeatAtEnd || !scroll.clientWidth || scroll.scrollWidth <= scroll.clientWidth) return;
  scroll.scrollLeft = scroll.scrollWidth;
  ledHeatSetAt = scroll.scrollLeft;
}
// the tip over a day, above it, kept inside the card
function ledHeatShow(cell) {
  const box = $("#ledHeat"), tip = $("#ledHeatTip");
  if (!cell.day) return;
  tip.replaceChildren(...ledHeatTip(cell.day).children); // the date over the figures
  tip.cell = cell;
  tip.hidden = false;
  const b = box.getBoundingClientRect(), c = cell.getBoundingClientRect();
  const w = tip.offsetWidth, hgt = tip.offsetHeight;
  const left = Math.max(6, Math.min(b.width - w - 6, c.left - b.left + c.width / 2 - w / 2));
  let top = c.top - b.top - hgt - 6;
  if (top < 4) top = c.bottom - b.top + 6;
  tip.style.left = left + "px";
  tip.style.top = top + "px";
}
// Each follows the other, and the scroll a follow sets off is its own echo,
// never a move to pass back: WebKit tells it a frame later, and on a phone
// the finger has moved the table on by then, so the bar's echo wrote the
// table back a frame, every other frame of a swipe (Pluviophile on
// Discord: 左右滑动震颤, 粘滞卡顿)
const ledEcho = new WeakMap();
function ledFollow(to, from) {
  const was = to.scrollLeft;
  if (was === from.scrollLeft) return;
  to.scrollLeft = from.scrollLeft;
  // one held where it was (no room yet) tells no scroll
  if (to.scrollLeft !== was) ledEcho.set(to, to.scrollLeft);
}
function ledFollowed(e, other) {
  const box = e.currentTarget, echo = ledEcho.get(box);
  ledEcho.delete(box);
  if (box.scrollLeft !== echo) ledFollow(other(), box);
}
// the table's scrollbar, kept in view at the window's foot (#799): as wide
// as the table can go sideways, and moving it as the table moves it. A
// finger moves the table itself, and a touch screen draws no bar in the
// box, so there it stood as an empty band at the screen's foot (#4943)
const ledTouch = matchMedia("(hover: none) and (pointer: coarse)");
function ledHScroll() {
  const wrap = $("#ledWrap"), bar = $("#ledHScroll");
  const over = !!wrap.querySelector("table") && wrap.scrollWidth > wrap.clientWidth + 1 && !ledTouch.matches;
  bar.hidden = !over;
  if (!over) return;
  bar.firstElementChild.style.width = wrap.scrollWidth - wrap.clientWidth + bar.clientWidth + "px";
  ledFollow(bar, wrap);
  // a sticky box keeps clear of its scroller's padding, so at bottom 0 it
  // stood the view's bottom padding above the window's foot, the table
  // showing through the strip under it: it goes down over that padding
  const view = bar.closest(".view");
  const pad = view ? parseFloat(getComputedStyle(view).paddingBottom) || 0 : 0;
  bar.style.bottom = -pad + "px";
}
$("#ledWrap").addEventListener("scroll", (e) => ledFollowed(e, () => $("#ledHScroll")), { passive: true });
$("#ledHScroll").addEventListener("scroll", (e) => ledFollowed(e, () => $("#ledWrap")), { passive: true });
// a window that changes size redraws the chart at its new width
// a new width fits the table again, on the next frame, and so does the
// scrollbar: each changes the table's or the wrap's height, which this
// would be told of in its own call, and WebKit reports that as a
// ResizeObserver loop (number-units' page error). The width it was fit at
// is data-fit-w, which no style reads: a custom property set on the wrap
// (--ledw, read by nothing since 98c4b2e81) restyled every row of the table
// at each step of a window being dragged (Jiabubu on Discord: the page
// redraws slowly as the window is resized)
let ledFitW = 0, ledFitFrame = 0;
new ResizeObserver(() => {
  if (ledFitFrame) return;
  ledFitFrame = requestAnimationFrame(() => {
    ledFitFrame = 0;
    const wrap = $("#ledWrap");
    // out of sight it has no width: what was fit stays, so the page shown
    // again at the width it had fits nothing again (#4064: each fit of a
    // hundred rows restyles them twice and lays them out)
    if (!wrap.clientWidth) return;
    if (wrap.clientWidth !== ledFitW || ledgerWant !== ledFitWant) { ledFitW = wrap.clientWidth; ledFit(true); }
    wrap.dataset.fitW = wrap.clientWidth;
    ledHScroll();
  });
}).observe($("#ledWrap"));
// a table that grows past the window when its width didn't change (a font
// arriving, a redraw while out of sight) leaves its columns out then too;
// and its scrollbar goes once a table left without them has come to fit,
// rather than staying under a table with nothing to scroll
let ledGrowFrame = 0;
const ledGrow = new ResizeObserver(() => {
  if (ledGrowFrame) return;
  ledGrowFrame = requestAnimationFrame(() => {
    ledGrowFrame = 0;
    const wrap = $("#ledWrap"), table = wrap.querySelector("table.led");
    if (table && !table.classList.contains("tight2") && wrap.clientWidth && wrap.scrollWidth > wrap.clientWidth + 1) ledFit();
    ledHScroll();
  });
});
new ResizeObserver(() => {
  if (!ledger || usageTab !== "requests" || view !== "usage" || $("#ledDash").hidden) return;
  drawLedColumns($("#ledChart"), ledger, ledSplit, ledMetric, false);
  ledRankEdges($("#ledRank"));
}).observe($("#ledChart"));

// the third: a column a narrow window leaves out, its value in the row's
// details (#860), 2 for one left out only when that isn't enough; the
// fourth, the header's tooltip
// a request's cache hit rate, as the Routing page's request list says it
// (teenux on Discord): what was read from the cache over its whole
// prompt, writes included; null for a vendor that counts no cache
// (#3464) or a request with no prompt counted
const ledCacheHit = (r) => r.cache_unknown ? null : cacheHitOf({ input: r.in, cache_read: r.cache_read, cache_write: r.cache_write });
const ledHitText = (h) => h === null ? "" : hitPct(h);
// its exact rate, on hover
const ledHitTip = (r) => cacheHitTip({ input: r.in, cache_read: r.cache_read, cache_write: r.cache_write });
const LED_COLS = [
  ["Time"], ["Agent"], ["Requested"], ["Provider · account"], ["Sent", "", true], ["Served"], ["Effort", "", true],
  ["In", "n", 0, "Input not read from or written to the cache. Where the cache columns are left out, the whole prompt"], ["Out", "n"], ["Cache write", "n", true], ["Cache read", "n", true], ["Cache hit rate", "n", 2, "The share of the prompt read from the cache"], ["Cost", "n"], ["TTFT", "n", 2, "Time to first token"], ["Duration", "n"], ["Speed", "n", 0, "Output tokens a second after the first, over the streamed replies"], ["Status"],
];

// a window under a second after a wait over four times longer: the reply came
// whole in a moment after a long silence, and what it was written over isn't
// seen (pluviophile714 on Discord: gpt-6.1-sol, 392 tokens 0.25 s after an
// 8.2 s first token, read 1,539 tok/s; usage.HeldWindowMs)
const ledHeldShort_ = (w, from) => w < 1000 && from > 4 * w;
// what a reply's speed counts, as usage.DecodeOf and routing/client.js's
// decodeOf count it: all its output tokens, reasoning and tool calls
// included (Archivemylife on X), from its first output of any kind, its
// first content or its first sign of reasoning, to its end (start); one
// that reasoned with no sign of when counts its answer from its first text
// (answer, tony on Discord), and none with no text. from is where the
// answer the burst is judged on starts. null when it counts none.
const ledSpan_ = (r) => {
  const think = r.reasoning > 0 ? r.reasoning : 0, fr = r.first_reasoning_ms > 0 ? r.first_reasoning_ms : 0, ft = r.first_text_ms > 0 ? r.first_text_ms : 0;
  const from = think && ft ? ft : r.ttft_ms;
  if (think && !fr) return ft ? { n: r.out - think, start: ft, from, think, answer: true } : null;
  if (think > r.out) return null;
  return { n: r.out, start: fr && fr < r.ttft_ms ? fr : r.ttft_ms, from, think };
};
// A reply held back and let go in a burst at its end tells none (John on
// Discord): its answer's content came in under a quarter of its window
// (flow_ms), or its answer at over 20 times the pace its reasoning came
// before it, or it came in under a second after a wait four times longer
// (ledHeldShort_)
const ledDecode = (r) => {
  if (ledFailed_(r) || r.canceled || r.reasoning_hidden && !(r.first_text_ms > 0) && !(r.first_reasoning_ms > 0) || !(r.ttft_ms > 0)) return null;
  const s = ledSpan_(r);
  if (!s) return null;
  const n = s.n, w = r.ms - s.start, tail = r.ms - s.from;
  if (!(n > 0 && w >= 100 && n * 1000 <= 10000 * w)) return null;
  if (r.flow_ms > 0 && r.flow_ms * 4 < tail) return null;
  if (ledHeldShort_(w, s.start)) return null;
  if (s.think && r.first_text_ms > 0 && (r.out - s.think) * (r.first_text_ms - r.ttft_ms) > 20 * s.think * tail) return null;
  if (ledCodexTurn(r) && (w < LED_CODEX_WINDOW_MS || n < LED_CODEX_BODY)) return null;
  return { n, w, answer: !!s.answer };
};
// a Codex turn of one call read from its session file, its first token
// known: its window after the first token can be one network push, not the
// writing (Fallmonkey on Discord: a first token at 6.8 s, the rest 0.2 s
// later), so it tells a speed only over a second or more and 100 tokens or
// more (usage.CodexWindowMs, CodexBodyTokens); else ledFloor_ tells the
// least it wrote at over the whole turn
const LED_CODEX_WINDOW_MS = 1000, LED_CODEX_BODY = 100;
const ledCodexTurn = (r) => r.source === "log" && r.agent === "codex" && r.ttft_ms > 0;
// how fast a reply wrote, in tokens a second: 0 when it can't tell
const ledRowSpeed = (r) => { const d = ledDecode(r); return d ? d.n / (d.w / 1000) : 0; };
// its output over the whole request, the wait for the first token counted
// too, beside a speed that leaves it out (renguangqian on Discord); said
// where the speed is, in its tooltip and the row's details
const ledWholeSpeed = (r) => ledRowSpeed(r) && r.out > 0 && r.ms > 0 ? t("{n} tok/s counting the wait for the first token", { n: ledNum(Math.round(r.out / (r.ms / 1000))) }) : "";
// the least a reply read from a session file wrote at, in tokens a second:
// the file has no first token, only when the line that asked for it and its
// last line were written (Claude Code's are each block's end), so its tokens
// over that whole time, the wait for the first one in it, are a floor the
// speed after the first token can't be under. Against Claude Code's own
// stream it read 2–5% under for a reply of 1,400 tokens or more, 11–33% for
// a shorter one or one asked with a tool's result, so only a reply of 1,000
// or more is told. 0 when it tells none, and a call magpie timed tells its
// own (ledDecode). Only the row's: the period's speed counts timed calls
// and session files' floors (usage.Row.Floor), not a gateway row's below.
// Claude Code's, Claude Desktop's and Codex's files only (usage.FloorAgents):
// a call's time is from what asked for it, never from inside it. OpenCode's
// isn't checked against real sessions, and tells none.
// A Codex turn of one call that reasoned has its first token but not its
// first text (Fallmonkey on Discord): its answer, its output less the
// reasoning, all came after the first token, so the answer over the time
// after it is a floor of the answer's speed, when that time is a second or
// more and the answer 100 tokens or more, as a measured one is. A Codex turn
// of one call that tells neither tells its output over the whole turn, the
// wait in it, by the same 1,000-token rule as any whole-time floor (Fallmonkey
// on Discord: 11 tokens in 2.75 s read ≥4 tok/s).
// A gateway call that tells no speed of its own (夜松云 on Discord: the
// Requests tab's speed was blank for some rows) has the same two floors, as
// its time is from when it came to its last token: one that reasoned with no
// first text recorded (a tool call after hidden reasoning), its answer after
// the first token, unless its content came in a burst; else one not streamed,
// or not timed, its output over its whole time, by the 1,000-token rule.
// ledFloor_ says the tokens, the ms, and which it is (answer, turn, gateway).
const LED_FLOOR_AGENTS = new Set(["claude", "claude-desktop", "codex"]);
const ledWhole_ = (r) => r.out >= 1000 && r.ms >= 1000 && r.out * 1000 <= 10000 * r.ms;
const ledFloor_ = (r) => {
  if (ledFailed_(r) || r.canceled || ledRowSpeed(r)) return null;
  if (r.source !== "log") {
    const n = r.out - (r.reasoning || 0), w = r.ms - r.ttft_ms;
    if (r.ttft_ms > 0 && r.reasoning > 0 && !(r.first_text_ms > 0) && n >= LED_CODEX_BODY && w >= LED_CODEX_WINDOW_MS && n * 1000 <= 10000 * w && !(r.flow_ms > 0 && r.flow_ms * 4 < w)) return { n, w, answer: true, gateway: true };
    return ledWhole_(r) ? { n: r.out, w: r.ms, gateway: true } : null;
  }
  if (!LED_FLOOR_AGENTS.has(r.agent)) return null;
  if (ledCodexTurn(r)) {
    const n = r.out - (r.reasoning || 0), w = r.ms - r.ttft_ms;
    if (r.reasoning > 0 && n >= LED_CODEX_BODY && w >= LED_CODEX_WINDOW_MS && n * 1000 <= 10000 * w) return { n, w, answer: true };
    return ledWhole_(r) ? { n: r.out, w: r.ms, turn: true } : null;
  }
  return ledWhole_(r) ? { n: r.out, w: r.ms } : null;
};
// why a row tells no speed of its own, in words for its tooltip, so a dash
// is never left unexplained: ledDecode's reasons, in its order
const ledNoSpeed_ = (r) => {
  if (ledFailed_(r)) return t("A failed request tells no speed");
  if (r.canceled) return t("A canceled request tells no speed");
  if (!(r.ms > 0)) return t("No duration was recorded to time a speed from");
  if (!(r.out > 0)) return t("No output tokens to time a speed from");
  if (!(r.ttft_ms > 0)) return r.source === "log" ? t("The session file has no first token to time a speed from") : t("Not streamed: no first token to time a speed from");
  // a reply that reasoned with no sign of when and no text counts none:
  // why is said of its answer, all after its first token
  const s = ledSpan_(r) || { n: r.out - (r.reasoning || 0), start: r.ttft_ms, from: r.ttft_ms, think: r.reasoning || 0 }, n = s.n;
  if (!(n > 0)) return t("All its output was reasoning: no answer after it to time a speed from");
  const from = s.start, w = r.ms - from, tail = r.ms - s.from, burst = r.flow_ms > 0 && r.flow_ms * 4 < tail;
  const little = t("Too little came after the first token to time a speed by: {n} tokens in {ms}", { n: ledNum(n), ms: ledTook(Math.max(0, w)) });
  if (w < 100) return little;
  if (ledHeldShort_(w, from) && !(n * 1000 > 10000 * w || burst)) return t("It came in under a second after a wait of {wait}: it may have been written during the wait and let go at once, so how fast it was written isn't seen", { wait: ledTook(from) });
  if (n * 1000 > 10000 * w || burst || s.think && r.first_text_ms > 0 && (r.out - s.think) * (r.first_text_ms - r.ttft_ms) > 20 * s.think * tail) return t("It came in one burst at its end, not as it was written, so how fast it was written isn't seen");
  return little;
};
const ledFloorSpeed = (r) => { const f = ledFloor_(r); return f ? f.n / (f.w / 1000) : 0; };

// the table as wide as the window, when leaving out what the row's details
// say anyway makes it so: else it scrolls sideways (#799). The width and
// query decide it: fresh (a new width) or a new filter/page (ledgerWant
// changed, #10764) fits it from the start; a refresh of the same query at
// the same width leaves out no less than it did, so a timer refresh only
// ever takes a step further and never puts the cache columns back under
// the reader (supermc5657 on Discord: In and the cache apart, a refresh
// later together)
let ledFitLevel = 0, ledFitAt = 0, ledFitWant = "";
const LED_FIT_STEPS = ["tight", "tighter", "tight2"];
function ledFit(fresh) {
  const wrap = $("#ledWrap"), table = wrap.querySelector("table.led");
  let hint = $("#ledTight");
  if (!table) { if (hint) hint.hidden = true; return; }
  const over = () => wrap.scrollWidth > wrap.clientWidth + 1;
  // In says the whole prompt where the cache columns are left out, and its
  // header says so too, so one word never means two numbers (supermc5657)
  const inHead = table.tHead.querySelector("th.in-all");
  const step = (n) => {
    LED_FIT_STEPS.forEach((c, i) => table.classList.toggle(c, i < n));
    const head = t(n ? "In + cache" : "In");
    if (inHead && inHead.textContent !== head) inHead.textContent = head;
  };
  const w = wrap.clientWidth;
  // out of sight it has no width to fit by: it keeps what it had
  let n = !w || (!fresh && w === ledFitAt && ledgerWant === ledFitWant) ? ledFitLevel : 0;
  // each step this table was too wide at, and the width it took there,
  // which a window's width doesn't change: a new width passes those still
  // too wide without restyling the hundred rows at each and laying them
  // out (Jiabubu on Discord: every frame of a window being dragged went
  // through each step from the first). A table told it grew (ledGrow)
  // measures them again.
  const need = !fresh || !table.fitNeed ? (table.fitNeed = []) : table.fitNeed;
  if (w) while (n < LED_FIT_STEPS.length && need[n] > w + 1) n++;
  step(n);
  // still too wide (#860: a Windows window at 175%, its wider fonts): the
  // price reference line goes too, in the cost's tooltip and the details
  // as well, names are cut shorter, whole in their tooltips, and headers
  // wrap. Only when that is still too wide does the first token's column
  // go (#2522), its value under the duration: a column is the larger loss,
  // and two Windows windows a little apart in width showed it on one and
  // not the other (unscientific9 on Discord)
  if (w) {
    while (n < LED_FIT_STEPS.length && over()) { need[n] = wrap.scrollWidth; step(++n); }
    ledFitLevel = n;
    ledFitAt = w;
    ledFitWant = ledgerWant;
  }
  const tight = n > 0;
  if (!hint) {
    hint = el("span", "led-tight");
    hint.id = "ledTight";
    $("#ledSum").after(hint);
  }
  // the first token's column, left out, reads under each duration
  hint.textContent = hint.title = t("Sent, Effort and the cache are in each row's details");
  hint.hidden = !tight;
}

// ledPicks is a filter's picks: Agent, Provider and Model keep several, a
// line break apart, as the server reads them (usage.PickSep)
function ledPicks(v) {
  return v ? v.split("\n") : [];
}
// ledProviderMore is the menu beside the Provider filter while a deleted
// provider is picked in it (CyberCaius on Discord): its requests merged
// into a provider there is now, or shown by a name of the reader's. With
// a provider picked that has deleted ones merged in, it parts each again.
// Nothing in the log is rewritten (POST /api/usage/deleted), and a merged
// request costs what it did.
function ledProviderMore(p) {
  const b = $("#ledProviderMore");
  const merged = p?.merged || [];
  b.hidden = !p || (!p.deleted && !merged.length);
  if (b.hidden) return;
  b.replaceChildren(svg(DOTS, 14, 2));
  const tip = t(p.deleted ? "Merge or rename this deleted provider" : "Providers merged into this one");
  b.title = tip;
  b.setAttribute("aria-label", tip);
  const reload = () => { ledOffset = 0; return loadLedger(); };
  const send = (body) => api("usage/deleted", Object.assign({ id: p.id }, body));
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    if (!p.deleted) {
      provCombo("provPop", b, { items: merged.map((m) => ({ id: m.id, name: t("Separate {name}", { name: m.name }), note: t("List its requests on their own again") })), head: "Merged providers", align: "right", pick: async (id) => {
        const m = merged.find((x) => x.id === id);
        try {
          await api("usage/deleted", { id, into: "" });
          ledProvider = id;
          ledOwn("provider");
          await reload();
          status(t("{name}'s requests are listed on their own again", { name: m.name }));
        } catch (err) { status(err.message, "err"); }
      } });
      return;
    }
    openProtoMenu(b, [
      { v: "merge", name: "Merge into…", note: "List its requests under a provider you have" },
      { v: "rename", name: "Rename…", note: "The name this page shows it by" },
    ], "", (v) => (v === "merge" ? mergeInto() : renameDeleted()), "Deleted provider", "sess-menu", "right");
  };
  // a provider there is now, picked from a menu of them
  const mergeInto = async () => {
    let into;
    try { into = await api("usage/deleted/into"); } catch (err) { return status(err.message, "err"); }
    const items = into.map((x) => ({ id: x.id, name: x.name, icon: x.icon, note: x.name === x.id ? "" : x.id }));
    if (!items.length) return status(t("No provider to merge into"), "err");
    provCombo("provPop", b, { items, head: "Merge into", align: "right", pick: async (id) => {
      const to = items.find((x) => x.id === id);
      try {
        await send({ into: id });
        ledProvider = id;
        ledOwn("provider");
        await reload();
        status(t("{from}'s requests are listed under {to} now", { from: p.name, to: to.name }));
      } catch (err) { status(err.message, "err"); }
    } });
  };
  // the filter's own button takes the name, as a key's row does
  const renameDeleted = () => {
    const pick = $("#ledProvider");
    const i = input(p.name, t("Name"));
    i.className = "rename-in led-rename";
    i.setAttribute("aria-label", t("Rename"));
    let over = false;
    const done = async (save) => {
      if (over) return;
      over = true;
      i.remove();
      pick.hidden = false;
      b.hidden = false;
      if (!save || i.value.trim() === p.name) return;
      try {
        await send({ name: i.value });
        await reload();
      } catch (err) { status(err.message, "err"); }
    };
    i.onkeydown = boxKeys(done);
    i.onblur = () => done(true);
    pick.hidden = true;
    b.hidden = true;
    pick.after(i);
    i.focus();
    i.select();
  };
}

// ledComputers are the Computer filter's choices, a Remote magpie whose
// key may not see its usage there among them (#6211): picking it says where
// that is turned on (ledUntold)
function ledComputers(l) {
  const off = (l.remotes || []).filter((r) => r.state === "off").map((r) => ({ v: "remote:" + r.provider, name: r.name, note: "" }));
  const opts = computerOpts(l.computers, l.remotes);
  return off.length && !opts.length ? [{ v: "this", name: t("This computer"), note: "" }, ...off] : opts.concat(off);
}
const ledUntold = (r) => t("{name} doesn't show its usage here yet. Turn it on there: {where}", { name: r.name, where: [t("Gateway"), t("Gateway keys"), r.key, t("Advanced"), t("This computer's usage")].filter(Boolean).join(" › ") });
// A Remote magpie's older days come in behind the page: it is read again
// as they do, while it is looked at.
let ledMore = 0;
function ledReadMore(l) {
  clearTimeout(ledMore);
  if (l.remotes?.some((r) => r.reading)) ledMore = setTimeout(() => {
    if (!document.hidden && view === "usage" && usageTab === "requests" && ledger === l) loadLedger(true).then(() => { if (ledger === l) ledReadMore(l); }, () => {});
  }, 1500);
}

// ledPages draws the ledger's pager, a page at a time, the newest first:
// the page either side and, between them, the requests shown, which opens
// a list of every page to go straight to one (cxzlw on Discord, 100 pages
// down). Its buttons outlive a redraw: the list may be open on one while
// the ledger reads itself again.
function ledPages(l) {
  const pager = $("#ledPager");
  pager.hidden = l.total <= LED_PAGE;
  const open = pager.querySelector(".led-at.open");
  if (pager.hidden) {
    if (open) closeProtoMenu();
    return pager.replaceChildren();
  }
  const go = (offset) => { ledOffset = offset; loadLedger().catch((e) => status(e.message, "err")); };
  if (!pager.firstChild) {
    const at = el("button", "text led-at");
    at.setAttribute("aria-haspopup", "menu");
    at.setAttribute("aria-expanded", "false");
    at.append(el("span"), svg(CHEV, 11, 1.8));
    pager.append(el("button", "text"), at, el("button", "text"));
    for (const b of pager.children) b.type = "button";
  }
  const [prev, at, next] = pager.children;
  prev.textContent = t("Newer");
  next.textContent = t("Older");
  prev.disabled = l.offset <= 0;
  next.disabled = l.offset + l.rows.length >= l.total;
  prev.onclick = () => go(Math.max(0, l.offset - LED_PAGE));
  next.onclick = () => go(l.offset + LED_PAGE);
  at.firstChild.textContent = t("{a}–{b} of {n}", { a: ledNum(l.offset + 1), b: ledNum(l.offset + l.rows.length), n: ledNum(l.total) });
  at.title = t("Go to page");
  at.onclick = (e) => {
    e.stopPropagation();
    if (at.classList.contains("open")) return closeProtoMenu();
    const pages = Array.from({ length: Math.ceil(l.total / LED_PAGE) }, (_, i) => ({ v: String(i), name: t("Page {n}", { n: i + 1 }), literalName: true, note: "" }));
    openProtoMenu(at, pages, String(Math.floor(l.offset / LED_PAGE)), (v) => go(+v * LED_PAGE), "Go to page", "sess-menu led-pages", "left", false, pages.length > 8 ? "Page number…" : "");
    // the page shown, in the middle of a long list
    const box = document.querySelector(".led-pages"), on = box?.querySelector(".pm-item.on");
    if (on) box.scrollTop = on.offsetTop - (box.clientHeight - on.offsetHeight) / 2;
  };
}

function renderLedger() {
  const l = ledger;
  ledReadMore(l);
  readsLater();
  const callers = l.callerKeys || [];
  const providers = l.providers || [];
  // Agent, Provider and Model pick several, a line break apart (yapechan
  // on Discord); a pick the period doesn't have goes, the others stay
  const keptAgents = ledPicks(ledAgent).filter((v) => l.agents.some((a) => a.id === v));
  const keptProviders = ledPicks(ledProvider).filter((v) => providers.some((p) => p.id === v));
  const missingAgent = keptAgents.length < ledPicks(ledAgent).length;
  const missingProvider = keptProviders.length < ledPicks(ledProvider).length;
  const accounts = l.accounts || [];
  const missingAccount = ledAccount && !accounts.some((a) => a.id === ledAccount);
  // "none": the calls no gateway key made, a choice beside the keys when
  // there are such calls, so one key's are told from the rest (#2521)
  const noKey = callers.length > 0 && (ledCallerKey === "none" || (l.by?.callerKey || []).some((s) => s.id === "none"));
  const missingCaller = ledCallerKey && ledCallerKey !== "none" && !callers.some((k) => k.id === ledCallerKey);
  const computers = ledComputers(l);
  const missingComputer = ledComputer && !computers.some((c) => c.v === ledComputer);
  if (missingAgent || missingProvider || missingAccount || missingCaller || missingComputer) {
    // one picked before its usage was here stays picked once it is
    if (missingComputer) ledComputer = l.remotes?.find((r) => "remote:" + r.provider === ledComputer && computers.some((c) => c.v === r.computer))?.computer || "";
    if (missingAccount) ledAccount = "";
    if (missingAgent) ledAgent = keptAgents.join("\n");
    if (missingProvider) ledProvider = keptProviders.join("\n");
    if (missingCaller) ledCallerKey = "";
    ledOffset = 0;
    // Reload the rows too: this response still belongs to the missing filters.
    loadLedger().catch((e) => status(e.message, "err"));
    return;
  }
  const view = $("#view-usage");
  view.classList.remove("loading");
  view.removeAttribute("aria-busy");
  renderPeriod();
  renderArchive();

  const untold = l.remotes?.find((r) => "remote:" + r.provider === ledComputer);
  const unknown = untold || !l.total && l.unread; // none read, not none made (#11204)
  if (untold) costHead("—", "", ledUntold(untold));
  else if (unknown) costUnread(l.unread);
  else costHead(fmtCost(l, l.provider), l.unpriced ? unpricedCalls(l.unpriced) : "", unpricedCallsWhy(l.unpriced));

  // the filters: choices seen in the period, and failures alone
  sessPick($("#ledPurpose"), "All purposes", ledPurpose, purposeOptions(l.purposes || [], ledPurpose), "Purpose", (v) => { ledPurpose = v; ledOwn("purpose"); ledOffset = 0; loadLedger().catch((e) => status(e.message, "err")); });
  $("#ledPurpose").title = t("Purpose");
  sessPick($("#ledComputer"), "All computers", ledComputer, computers, "Computer", (v) => { ledComputer = v; ledOwn("computer"); ledOffset = 0; loadLedger().catch((e) => status(e.message, "err")); });
  sessPick($("#ledAgent"), "All agents", ledPicks(ledAgent), l.agents.map((a) => ({ v: a.id, name: a.name, note: "", icon: a.icon || "generic" })), "Agent", (v) => { ledAgent = v.join("\n"); ledOwn("agent"); ledOffset = 0; loadLedger().catch((e) => status(e.message, "err")); });
  provCombo("provPick", $("#ledProvider"), { items: providers.map((p) => ({ id: p.id, name: t(p.name), icon: p.icon, note: p.deleted ? t("Deleted {date}", { date: new Date(p.deleted).toLocaleDateString(intlLang(), { year: "numeric", month: "short", day: "numeric" }) }) : "" })), value: ledPicks(ledProvider), all: "All providers", head: "Provider", pick: (v) => { ledProvider = v.join("\n"); ledOwn("provider"); ledOffset = 0; loadLedger().catch((e) => status(e.message, "err")); } });
  ledProviderMore(providers.find((p) => p.id === ledProvider));
  // a model beside the provider (OHHHHHH05 on X): the models the other filters keep, by tokens;
  // the page's totals, cells and chart are then that model's, gateway and session-log calls alike
  sessPick($("#ledModel"), "All models", ledPicks(ledModel), (l.by?.model || []).filter((s) => s.id).map((s) => ({ v: s.id, name: s.name || s.id, note: t("{n} tokens", { n: fmtN(allTokens(s)) }) })), "Model", (v) => { ledModel = v.join("\n"); ledQuery = ""; $("#ledQ").value = ""; ledOwn("model"); ledOffset = 0; loadLedger().catch((e) => status(e.message, "err")); });
  sessPick($("#ledAccount"), "All accounts", ledAccount, accounts.map((a) => ({ v: a.id, name: a.name || a.id, note: [a.name && a.id, ...(a.providers || []).map((p) => t(p))].filter(Boolean).join(" · ") })), "Account", (v) => { ledAccount = v; ledOffset = 0; loadLedger().catch((e) => status(e.message, "err")); });
  sessPick($("#ledKey"), "All gateway keys", ledCallerKey, callers.map((k) => ({
    v: k.id, name: k.name, note: "",
  })).concat(noKey ? [{ v: "none", name: t("No gateway key"), note: "" }] : []), "Gateway keys", (v) => { ledCallerKey = v; ledOwn("callerKey"); ledOffset = 0; loadLedger().catch((e) => status(e.message, "err")); });
  labelPick($("#ledLabel"), l.labels, ledLabel, (v) => { ledLabel = v; ledOffset = 0; loadLedger().catch((e) => status(e.message, "err")); });
  const seg = $("#ledStatus");
  seg.replaceChildren();
  // every request, those the agent got an error for, and those answered
  // after a try that failed first
  const shown = ledStatusOf();
  for (const [on, name] of [["", "All"], ["failed", "Failed"], ["retried", "Retried"]]) {
    const b = el("button", "opt" + (on === shown ? " on" : ""), t(name));
    if (on === "retried") b.title = t("Show only the requests answered on a retry");
    // a request a later try answered is still one a try failed on, as
    // Routing shows it (maohy915 on X)
    if (on === "failed") b.title = t("Show the requests a try failed on, with those a later try answered");
    b.onclick = () => {
      if (on === ledStatusOf()) return;
      for (const x of seg.querySelectorAll(".opt")) x.classList.toggle("on", x === b);
      slide(seg, "ledStatus");
      ledShowStatus(on);
    };
    seg.append(b);
  }
  slide(seg, "ledStatus");
  $("#ledExport").disabled = !l.total;

  // each count short, and exact in the line's tooltip
  const sum = [], exact = [];
  const say = (k, n) => { sum.push(t(k, { n: fmtN(n || 0) })); exact.push(t(k, { n: ledNum(n) })); };
  if (unknown) sum.push(t("{n} requests", { n: "—" }));
  else say(l.total === 1 ? "{n} request" : "{n} requests", l.total);
  if (l.total) {
    say("{n} in", l.input); say("{n} out", l.output); say("{n} cache write", l.cache_write); say("{n} cache read", l.cache_read);
    if (l.errors) say("{n} failed", l.errors);
    if (l.retried) say("{n} answered on a retry", l.retried);
    if (l.canceled) say("{n} canceled", l.canceled);
  }
  $("#ledSum").textContent = sum.join(" · ");
  // the request that wrote the most to the cache, one click from its detail (recih on X, #6199)
  const big = l.big_write;
  if (l.total && big?.route) {
    const jump = el("button", "text", t("{n} largest write", { n: fmtN(big.n) }));
    jump.onclick = () => window.openUsageRoute({ id: big.route, time: big.at, model: big.model });
    $("#ledSum").append(" · ", jump);
  }
  $("#ledSum").title = unknown || sum.join() == exact.join() ? "" : exact.join(" · ");
  // what is here of a Remote magpie not reached now is as it last was
  for (const r of l.remotes || []) {
    if (r.at && (!ledComputer || ledComputer === "others" || ledComputer === r.computer)) $("#ledSum").append(" · " + t("{label}: {value}", { label: r.name, value: asOf(r.at) }));
  }
  // the two sources and their total, in the same block of cells as the totals
  // above them: what magpie carried, what it only read about in the agents'
  // own session files, and the two together. Each is a filter: picking one
  // lists only its requests, and the total is the way back. Its own numbers
  // are counted with the pick cleared (usage.RequestPage), so all three stay
  // switchable whichever is on.
  const via = $("#ledVia");
  const thru = l.through || { calls: 0 }, dir = l.direct || { calls: 0 }, rep = l.reported || { calls: 0 };
  if (thru.calls + dir.calls + rep.calls > 0) {
    // the total is the two sources added up, not the page's own totals: those
    // are the rows the filter keeps, so with one source picked the total cell
    // would read that one's figures under the whole period's count
    const all = {};
    for (const k of ["calls", "errors", "input", "output", "cache_read", "cache_write", "cache_unknown", "cache_unknown_calls", "cost", "timed", "ttft_ms", "decode_ms", "decode_out"]) {
      all[k] = (thru[k] || 0) + (dir[k] || 0) + (rep[k] || 0);
    }
    const tile = (b, label, calls, tot, pick) => {
      const on = ledVia === pick;
      b.className = "blk" + (on ? " on" : "");
      b.type = "button";
      b.setAttribute("aria-pressed", on ? "true" : "false");
      b.title = pick ? t("Show only these requests") : t("Show every request again");
      const v = el("span", "v", fmtN(calls));
      if (exactN(calls)) v.title = exactN(calls);
      // the unit, so a bare number isn't read as the tokens below it
      v.append(el("em", "", t(calls === 1 ? "request" : "requests")));
      b.replaceChildren(el("span", "k", t(label)), v,
        el("span", "sub", t("{n} tokens", { n: fmtN(allTokens(tot)) })));
      b.onclick = () => {
        const next = ledVia === pick ? "" : pick;
        if (next === ledVia) return;
        ledVia = next;
        ledOwn("via");
        ledOffset = 0;
        loadLedger().catch((e) => status(e.message, "err"));
      };
      return b;
    };
    // the calls apps reported themselves (#1874) are a fourth cell, once
    // there are some, or while they are the ones picked
    const n = rep.calls > 0 || ledVia === "reported" ? 4 : 3;
    // the cells are the same elements from one redraw to the next, so
    // one being pressed or focused is never swapped out from under a reader
    let cells = [...via.children];
    if (cells.length !== n) {
      cells = cells.slice(0, n);
      while (cells.length < n) cells.push(el("button"));
      via.replaceChildren(...cells);
    }
    via.style.setProperty("--vias", String(n));
    tile(cells[0], "all requests", thru.calls + dir.calls + rep.calls, all, "");
    tile(cells[1], "through magpie", thru.calls, thru, "through");
    tile(cells[2], "not through magpie", dir.calls, dir, "direct");
    if (n === 4) tile(cells[3], "reported by apps", rep.calls, rep, "reported");
    via.hidden = false;
  } else {
    via.replaceChildren();
    via.hidden = true;
  }
  const routeFilter = $("#ledRoute");
  routeFilter.hidden = !ledRoute;
  $("#ledRouteLabel").textContent = ledRouteInfo ? t("Request: {what}", { what: new Date(ledRouteInfo.time).toLocaleString(intlLang()) + " · " + ledRouteInfo.model }) : "";
  $("#ledRouteClear").title = t("Clear filter");
  $("#ledRouteClear").setAttribute("aria-label", t("Clear filter"));
  $("#ledRouteClear").onclick = () => {
    ledRouteOff();
    loadLedger().catch((e) => status(e.message, "err"));
  };
  renderLedgerDash(l);
  drawLedHeat();

  const wrap = $("#ledWrap");
  const pager = $("#ledPager");
  if (!l.total) {
    wrap.classList.add("none");
    const filtered = ledLabel || ledPurpose || ledDay || ledRoute || ledAgent || ledProvider || ledAccount || ledComputer || ledCallerKey || ledModel || ledVia || ledFailed || ledRetried || ledQuery.trim();
    const none = noCallsIn(period);
    wrap.replaceChildren(el("div", "led-none", untold ? ledUntold(untold) : l.unread ? logUnread(l.unread) : filtered ? t("No requests match these filters.") : t(none, { n: periodHours(period) })));
    if (!filtered && !l.unread) readsNote(wrap.firstChild);
    ledFit();
    ledHScroll();
    pager.hidden = true;
    $("#ledNote").textContent = "";
    return;
  }
  wrap.classList.remove("none");
  const table = el("table", "led");
  const head = el("tr");
  const optCls = (opt) => opt === 2 ? " lc-opt2" : opt ? " lc-opt" : "";
  const uncachedIn = !!state.settings?.inUncached;
  for (const [name, cls, opt, tip] of LED_COLS) {
    // In as the whole prompt is In + cache (ledFit); as the vendor's in, In
    const th = el("th", (cls || "") + optCls(opt) + (name === "In" && !uncachedIn ? " in-all" : ""), t(name));
    if (tip) th.title = t(uncachedIn && name === "In" ? "Input not read from or written to the cache" : tip);
    head.append(th);
  }
  table.append(el("thead"), el("tbody"));
  table.tHead.append(head);
  for (const r of l.rows) {
    const bad = ledFailed_(r);
    const key = ledKey(r);
    // one its agent canceled is neither: muted, not the answered green
    const tr = el("tr", "led-row" + (bad ? " bad" : r.canceled ? " gone" : ""));
    tr.tabIndex = 0;
    tr.dataset.key = key;
    const td = (child, cls, title) => {
      const c = el("td", (cls || "") + optCls(LED_COLS[tr.childElementCount]?.[2]));
      if (typeof child === "string") c.textContent = child; else c.append(child);
      if (title) c.title = title;
      tr.append(c);
      return c;
    };
    // the time is the row's like every cell: a click opens the request
    // (it opened Routing, which the reader hadn't asked for: geesehowardt7)
    td(ledTime(r.t), "when", new Date(r.t).toLocaleString(intlLang()));
    const who = el("span", "who");
    // an agent on another computer, whose magpie passed the request on
    const name = r.agentName || r.agent;
    // one made on another computer, whose usage sync brought (#542)
    const at = r.computerName ? t("{agent} · on {computer}", { agent: name, computer: r.computerName }) : name;
    who.append(icon(r.icon || "generic"), callerLine(r, at));
    // a request magpie made by itself, apart from the agents' own (#1839);
    // one that tested the provider (the editor's Test, Detect APIs, a model
    // list) is counted nowhere, and says so (neiko on Discord)
    const probe = r.source === "probe";
    // an agent's call to a tool of magpie's MCP servers (ferock on Discord)
    const mcp = r.source === "mcp";
    // magpie's ask of a search API, for a search an agent's model made (cybercaius on Discord)
    const search = r.source === "search";
    if (r.agent === "magpie") {
      const own = ownBadge();
      if (probe) own.title = probeWhy();
      who.append(own);
    }
    td(who, "", [r.kind, r.session && t("session {id}", { id: r.session })].filter(Boolean).join(" · "));
    td(r.req_name || r.req || "—", "model" + (r.req ? "" : " faint"), r.req || (probe ? "" : t("Not kept for requests before this version")));
    const local = r.source === "log";
    // A session file names the provider it was set up to call, which is
    // where a call that went straight to a vendor went: nothing stood
    // between the agent and it. It is the file's own record and not a route
    // magpie saw, so the id the file carries is shown as it is — never
    // resolved to a provider's name, which would promote an unknown request
    // to an official provider — and the row keeps saying it is a local
    // session. A row whose file names none says only that.
    const where = local ? (ledLocal(r) || r.session_provider || t("Local session"))
      : mcp ? [r.providerName && t(r.providerName), r.host].filter(Boolean).join(" · ") || "—"
      : search ? [r.providerName && t(r.providerName), r.host, r.providerKeyName].filter(Boolean).join(" · ") || "—"
      : t(r.providerName) + (r.host ? " · " + ledHost(r) : "");
    // the provider's logo before its name, as on the Routing page (Jiabubu
    // on Discord); a session file's record names none for sure, but
    // agy's own call on the sign-in magpie switched it to is that
    // provider's (signed_in)
    const face = r.signed_in || (!local && providers.find((p) => p.id === r.provider));
    const line = el("div", "where-line");
    line.append(...(face ? [icon(face.icon || "generic")] : []), el("div", "where-name", where));
    const wc = td(line, "where", r.signed_in ? t(r.signed_in.name) + " · " + where : where);
    const badges = el("div", "source-badges");
    if (local && r.session_account && r.session_official_login) {
      const badge = el("span", "src official", t("OFFICIAL"));
      badge.title = t("Official login confirmed for this account by local login metadata. This does not establish the route or authentication used for this request.");
      badges.append(badge);
    }
    let access = "";
    if (!local && r.access === "subscription") access = "Subscription";
    else if (!local && r.access === "api") access = "API";
    if (access) {
      const badge = el("span", "src access access-" + r.access, t(access));
      badge.title = t(access);
      badges.append(badge);
    }
    const proto = ledProtoBadge(r);
    if (proto) badges.append(proto);
    // the badge says where the row came from, beside a name that is not
    // that: a row whose name already says it has nothing to add
    if (local && (r.session_account || r.session_provider)) {
      const k = el("span", "src local", t("Local session"));
      k.title = r.signed_in ? t("Read from the agent's session file. The account is the one magpie had signed agy in to when the call was made; the call went straight to Google, not through magpie.")
        : r.session_provider
        ? t("Read from the agent's session file, which names the provider it was set up to call. The name shown is that record, not a route magpie saw.")
        : t("Read from the agent's session file. The account is shown only when local metadata identifies it; no service provider is inferred.");
      badges.append(k);
    }
    // a call an app reported itself (#1874): it went straight to its vendor
    if (r.source === "reported") {
      const k = el("span", "src reported", t("Reported"));
      k.title = t("Reported by the app that made it, through POST /v1/magpie/usage/requests: the call went straight to its vendor, not through magpie.");
      badges.append(k);
    }
    if (probe) {
      const k = el("span", "src probe", window.kindName ? window.kindName(r.kind) : r.kind);
      k.title = probeWhy();
      badges.append(k);
    }
    if (mcp) {
      const k = el("span", "src mcp", "MCP");
      k.title = t("{agent} called the tool {tool} of magpie's MCP server {server}. Its arguments are not kept, and it is not counted in any total: the model requests it made are rows of their own.", { agent: name, tool: r.req || "—", server: r.host || "magpie" });
      badges.append(k);
    }
    if (search) {
      // a search API's, or a plan's own search service's (r.provider)
      const k = el("span", "src search", t(r.provider ? "Web search" : "Search API"));
      k.title = t("magpie asked {api} to search the web for {agent}. The query is not kept, and it is not counted in any total.", { api: r.req || "—", agent: name });
      badges.append(k);
    }
    // a badge too long for the capped cell ends in an ellipsis inside it
    // (@moonnoon94237 on X: the cell's edge cut one mid-letter): its words
    // go in a box of their own, which text-overflow reaches and a flex
    // box's own words it doesn't, and its tooltip starts with them whole.
    // Only a long one gives way: a short one cut down to its floor showed
    // half a letter and no ellipsis, so it stays whole (a wide character
    // counts an em, any other about six tenths)
    for (const b of badges.children) {
      const words = b.textContent;
      b.replaceChildren(el("span", "src-t", words));
      if ([...words].reduce((n, c) => n + (c >= "\u2e80" && c <= "\uffef" ? 1 : 0.6), 0) > 3) b.classList.add("src-long");
      b.title = b.title && b.title !== words ? words + "\n" + b.title : words;
    }
    if (badges.childElementCount) wc.append(badges);
    // the model sent is what the gateway sent the vendor: a session file has none
    // The log names a model, but does not capture the outbound HTTP request.
    const fast = ledFast(r);
    td(ledFastAfter(r.wire || ledNamed(r, r.model) || "—", fast), "model " + (r.model ? "model-value" : "faint"), r.source === "log" && r.model ? t("Model recorded in the local session log; the outbound HTTP request was not captured.") : r.wire ? r.model + " → " + r.wire : r.model);
    // where a narrow window leaves the Sent column out, the bolt goes
    // after the model served instead (app.css)
    td(ledFastAfter(ledServed(r), fast, " led-fast-alt"), "model");
    td(ledEffort(r) || "—", r.effort ? "" : "faint", ledAskedOther(r) ? ledEffortText(r) : "");
    // Claude Code's in is what its prompt cache didn't hold, often 2 or 4
    // tokens of a long prompt; where a narrow window leaves the cache
    // columns out, the cell says the whole prompt instead, so a turn of a
    // long message doesn't read as 2 (shangyuan0818 on X)
    // Settings › Usage › In without cache keeps it the vendor's in
    // everywhere, as it was before (JonahFu on X)
    const cachedIn = r.cache_unknown || uncachedIn ? 0 : (r.cache_read || 0) + (r.cache_write || 0);
    // a reply that counted nothing used tokens we don't know of, not none (#6060)
    const unknownUse = r.usage_unknown ? t("The reply didn't say how many tokens it used") : "";
    if (unknownUse) for (let i = 0; i < 2; i++) td("—", "n faint", unknownUse);
    else if (cachedIn > 0) {
      const whole = (r.in || 0) + cachedIn;
      // the whole is drawn from data-all (app.css), so the cell's text
      // stays the vendor's in, as every other count's does
      const c = td(el("span", "in-own", fmtN(r.in || 0)), "n in-split", tipOf(ledNum(r.in || 0), t("Prompt {all}: {in} new · {read} cache read · {write} cache write", { all: ledNum(whole), in: ledNum(r.in || 0), read: ledNum(r.cache_read || 0), write: ledNum(r.cache_write || 0) })));
      c.dataset.all = fmtN(whole);
    } else td(fmtN(r.in || 0), "n", exactN(r.in));
    if (!unknownUse) td(fmtN(r.out || 0), "n", tipOf(exactN(r.out), r.reasoning ? t("{n} reasoning, inside output", { n: ledNum(r.reasoning) }) : ""));
    // a vendor that counts no cache wrote and read none we know of, not 0 (#3464)
    if (r.cache_unknown || unknownUse) for (let i = 0; i < 2; i++) td("—", "n faint", unknownUse || t("No cache is counted for this request"));
    else {
      td(fmtN(r.cache_write || 0), "n" + (r.cache_write ? "" : " faint"), tipOf(exactN(r.cache_write), cacheTTLs(r, ledNum).replace(/^ · /, "")));
      td(fmtN(r.cache_read || 0), "n" + (r.cache_read ? "" : " faint"), exactN(r.cache_read));
    }
    const hit = ledHitText(ledCacheHit(r));
    td(hit || "—", "n cache-hit" + (hit ? "" : " faint"), r.cache_unknown ? t("No cache is counted for this request") : tipOf(hit && ledHitTip(r), t("Cache hit rate") + ": " + t("The share of the prompt read from the cache")));
    // what the reply said it cost in its plan's credits (WorkBuddy's
    // usage.credit, #2512), on its own row as on the ranking's line
    // (jiabubu on Discord): in place of the dash a plan's model has for a
    // price, or under the price; a reply that said none says nothing
    const credits = r.credits != null ? ledCredits({ credits: r.credits, credited: 1 }).textContent : "";
    const cost = td(r.priced ? fmtCost({ cost: r.cost, unpriced: 0 }, r.provider) : credits || "—", "n cost" + (r.priced || credits ? "" : " faint"), r.priced ? (r.pricing_model ? t("API price reference") + ": " + r.pricing_model : "") : credits ? t("What it cost in its plan's credits, as the reply said") : t("No known price for this model"));
    if (r.priced && r.pricing_model) {
      const reference = el("div", "price-reference", t("Price reference: {model}", { model: r.pricing_model }));
      reference.title = t("Model used for the API price estimate; this is not an observed model forwarding event.");
      cost.append(reference);
    }
    if (r.priced && credits) {
      const said = el("div", "row-credits", credits);
      said.title = t("What it cost in its plan's credits, as the reply said");
      cost.append(said);
    }
    // a session file has the times of its lines: a call took about from the line that
    // asked for it to its last; some have none, and are dashes, not 0 ms
    const timed = r.source === "log";
    const untimed = !Number.isFinite(r.ms) || r.ms <= 0;
    // the wait for its first token, in a column of its own to compare down
    // the list: the duration holds it and the writing after it (#2522).
    // One not streamed, or that failed before any, has none
    td(r.ttft_ms > 0 ? (timed ? "≈" : "") + ledTook(r.ttft_ms) : "—", "n ttft" + (r.ttft_ms > 0 ? "" : " faint"),
      r.ttft_ms > 0 ? [t("{n} ms", { n: ledNum(r.ttft_ms) }), timed ? t("About: told from the session file's times, a little more or less than it took") : ""].filter(Boolean).join(" · ") : "");
    const durationBand = untimed ? "" : r.ms <= 10000 ? "fast" : r.ms <= 30000 ? "slow" : "long";
    const dur = td(untimed ? "—" : (timed ? "≈" : "") + ledTook(r.ms), "n duration " + (untimed ? "faint" : "duration-" + durationBand),
      [!untimed ? t("{n} ms", { n: ledNum(r.ms) }) : "", !untimed ? t("Duration colors: ≤10 s green · 10–30 s amber · >30 s red") : "", timed && !untimed ? t("About: told from the session file's times, a little more or less than it took") : "", r.ttft_ms ? t("TTFT {ms}", { ms: ledTook(r.ttft_ms) }) : ""].filter(Boolean).join(" · "));
    // where a narrow window leaves the first token's column out, it reads
    // under the duration it is part of, small, rather than only in the
    // details (unscientific9 on Discord); a row with none has no line.
    // Drawn by app.css from the attribute, out of the cell's text
    if (r.ttft_ms > 0) dur.dataset.ttft = t("TTFT {ms}", { ms: (timed ? "≈" : "") + ledTook(r.ttft_ms) });
    // how fast it wrote once it began, as CC Switch's log has it (#860)
    const v = ledRowSpeed(r), floor = ledFloorSpeed(r), f = ledFloor_(r);
    const ttft = r.ttft_ms > 0 ? " · " + t("TTFT {ms}", { ms: ledTook(r.ttft_ms) }) : "";
    td(v ? t("{n} tok/s", { n: ledNum(Math.round(v)) }) : floor ? "≥" + t("{n} tok/s", { n: ledNum(Math.round(floor)) }) : "—", "n speed" + (v || floor ? "" : " faint"),
      v ? (ledDecode(r).answer ? t("{n} answer tokens in {ms} after the first text, the {r} reasoning tokens before it left out", { n: ledNum(ledDecode(r).n), ms: ledTook(ledDecode(r).w), r: ledNum(r.reasoning) })
        : t("{n} output tokens in {ms} after the first", { n: ledNum(ledDecode(r).n), ms: ledTook(ledDecode(r).w) })) + ttft + (ledWholeSpeed(r) && " · " + ledWholeSpeed(r))
        : floor && f.gateway && f.answer ? t("At least: {n} answer tokens in {ms} after the first token, the {r} reasoning tokens left out. No first text was recorded, so reasoning after the first token is counted too", { n: ledNum(f.n), ms: ledTook(f.w), r: ledNum(r.reasoning) }) + ttft
        : floor && f.gateway ? t("At least: {n} output tokens in {ms}, from the request to its last token, the wait for the first one counted too", { n: ledNum(r.out), ms: ledTook(r.ms) }) + ". " + ledNoSpeed_(r) + ttft
        : floor && f.answer ? t("At least: {n} answer tokens in {ms} after the first token, the {r} reasoning tokens left out. The session file has no first text, so reasoning after the first token is counted too", { n: ledNum(f.n), ms: ledTook(f.w), r: ledNum(r.reasoning) }) + ttft
        : floor && f.turn ? t("At least: {n} output tokens in {ms}, the whole turn. What came after the first token ({after}) is too little to time a speed by: under a second or under 100 tokens, so the wait for it is counted too", { n: ledNum(r.out), ms: ledTook(r.ms), after: ledTook(r.ms - r.ttft_ms) }) + ttft
        : floor ? t("At least: {n} output tokens in {ms}, from the line that asked for it to its last. The session file has no first token, so the wait for it is counted too", { n: ledNum(r.out), ms: ledTook(r.ms) })
        : ledNoSpeed_(r));
    const st = el("span", "st");
    // a status when the gateway logged the call; a session file has none,
    // and says only whether it went well
    let word = r.status ? String(r.status) : r.source === "log" || mcp || search ? (bad ? r.err_type || t("Failed") : t("Succeeded")) : "—";
    if (r.status && bad && r.err_type) word += " · " + r.err_type;
    if (r.canceled) word += " · " + t("canceled");
    if (r.handed_on) word += " · " + t("handed on");
    else if (r.tries > 1) word += " · " + t("{n} tries", { n: r.tries });
    st.append(el("i", "dot"), document.createTextNode(word));
    td(st, "", [r.handed_on && t("This try failed and the request was handed on to the next: the request is counted by how it ended, not by this try"),
      r.canceled && t("Canceled by the agent before an answer came: a reply stopped, or a message sent while it was coming. Not counted as failed."),
      bad ? (t(r.err || "") || t("Failed: the agent was answered {status}", { status: r.status })) : ""].filter(Boolean).join("\n"));
    // a click that ends a text selection is the reader copying, not asking
    tr.onclick = (e) => { if (!String(getSelection() || "")) ledReqOpen(r, e); };
    tr.onkeydown = (e) => { if (e.target === tr && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); ledReqOpen(r, e); } };
    table.tBodies[0].append(tr);
  }
  wrap.replaceChildren(table);
  ledFit();
  ledHScroll();
  ledGrow.disconnect();
  ledGrow.observe(table);

  ledPages(l);
  $("#ledNote").textContent = (l.unread ? logUnread(l.unread) + " " : "") + t("Each request's tokens as its provider reported them; the cost estimated using effective model prices, including custom prices. Export CSV saves every page.");
}

{
  // read once typing pauses, at Enter, and never while an input method is
  // still composing its words (suetfungsit on X)
  let typing = 0, composing = false;
  const ledBy = () => { clearTimeout(typing); ledOffset = 0; loadLedger().catch((err) => status(err.message, "err")); };
  const ledTyped = () => { ledQuery = $("#ledQ").value; ledModel = ""; ledOwn("model"); };
  const later = () => { ledTyped(); clearTimeout(typing); typing = setTimeout(ledBy, 250); };
  $("#ledQ").oninput = (e) => { if (e.isComposing || composing) clearTimeout(typing); else later(); };
  $("#ledQ").addEventListener("compositionstart", () => { composing = true; clearTimeout(typing); });
  $("#ledQ").addEventListener("compositionend", () => { composing = false; later(); });
  $("#ledQ").onkeydown = (e) => {
    if (e.isComposing || e.keyCode === 229) return; // the input method's own Enter or Escape
    if (e.key === "Enter") { ledTyped(); ledBy(); }
    else if (e.key === "Escape" && e.target.value) { e.stopPropagation(); e.target.value = ""; ledQuery = ""; ledModel = ""; ledOwn("model"); ledBy(); }
  };
  $("#ledExport").onclick = async () => {
    const b = $("#ledExport");
    // in a browser the file comes to it; in the app it goes to Downloads
    if (web) {
      const a = el("a");
      a.href = "api/usage/requests.csv?" + ledParams();
      a.download = "";
      a.click();
      return;
    }
    b.classList.add("busy");
    try {
      const r = await api("usage/requests/export?" + ledParams(), {});
      status(t(r.rows === 1 ? "Saved {n} request to {path}" : "Saved {n} requests to {path}", { n: ledNum(r.rows), path: r.path }), "ok");
    } catch (e) {
      status(e.message, "err");
    } finally {
      b.classList.remove("busy");
    }
  };
}

// ---------- sessions ----------
//
// The agents' own sessions, read from their session files: what each cost,
// and the command that picks it up again. A segment of the Usage page.

// A session's row and details, as this list and the Sessions page's
// (plugins/sessions/client.js) both draw them.

// sessModelNames lists models for a cost note, one an agent recorded no
// name for told as such: joined bare, the note read "Not counted: , with
// no known price" (tony, Discord)
const sessModelNames = (models) => [...new Set(models.map((m) => m || t("a model with no name")))].join(", ");

// wslBadge marks a session an agent ran in a WSL distro, read through
// \\wsl.localhost; its resume command runs it there through wsl.exe
function wslBadge(s) {
  const b = el("span", "badge wsl", "WSL " + s.wsl);
  b.title = t("In WSL {distro}: resumed there through wsl.exe", { distro: s.wsl });
  return b;
}

// sessModelsText: a session's models, the first two and how many more, and
// where magpie's gateway sent its calls, the most first: a routing group's
// member and the reasoning it was asked for
function sessModelsText(s) {
  const via = s.via?.length ? "→ " + [s.via[0].model, s.via[0].effort].filter(Boolean).join(" · ") + (s.via.length > 1 ? " +" + (s.via.length - 1) : "") : "";
  return sessModelNames(s.models.slice(0, 2).map((m) => m.model)) + (s.models.length > 2 ? " +" + (s.models.length - 2) : "") + (via ? " " + via : "");
}

// A session's line in its details, on the Sessions page and in the Usage
// page's Sessions list (liang_yongxiang on Discord: Routing tells how full
// one request's window was, the Sessions page told it of no turn): its
// prompts request by request against its window, drawn as the Context tab
// draws its sessions (context.js), and the fullest one's share. A point
// opens its request in Routing, with its card. Asked of the server for a
// session the gateway sent calls of (s.via) when its details are drawn,
// kept a while so a redraw draws it at once; shown(false) when the gateway
// kept none of its prompts.
const sessCtxLines = new Map(); // agent/id -> { at, c, wait }
const SESS_CTX_AGAIN = 30000;
function sessCtxLine(s, shown) {
  const box = el("span", "ctx-line");
  const k = s.agent + "/" + s.id;
  const draw = (c) => {
    if (!c?.points?.length) { shown(false); return; }
    const fmtK = window.ctxFmt, fill = c.window ? c.peak / c.window : 0;
    const [tone] = window.ctxHealth(fill);
    const peak = el("span", "ctx-sess-peak " + tone, c.window ? Math.round(fill * 100) + "%" : fmtK(c.peak));
    peak.dataset.tt = t("Its largest prompt: {tokens} of {window}", { tokens: fmtK(c.peak), window: fmtK(c.window) });
    box.replaceChildren(window.ctxSpark(c.points, c.latestId, c.window, (pt) => {
      if (!featuresOff.has("routing")) window.openRoute(pt.id, pt.time, { context: true }).catch(statusErr);
    }), peak);
    shown(true);
  };
  let got = sessCtxLines.get(k);
  if (got?.c !== undefined) draw(got.c);
  else shown(false);
  if (!got || (!got.wait && Date.now() - got.at > SESS_CTX_AGAIN)) {
    got = { at: Date.now(), c: got?.c, wait: null };
    const q = new URLSearchParams({ agent: s.agent, id: s.id, from: s.start || s.last || "", to: s.last || "" });
    got.wait = api("context/session?" + q).then((d) => { got.c = d?.session || null; }, () => {}).finally(() => { got.wait = null; got.at = Date.now(); });
    sessCtxLines.set(k, got);
  }
  got.wait?.then(() => { if (box.isConnected) draw(got.c); });
  return box;
}

// sessWorkLines adds what a session did to its details (cheez_ai on X): how
// many requests it made, and its tool calls by tool, the most called first.
// Asked of the server when the details are drawn, and again once the session
// went on; what was answered before is drawn at once. A line with nothing
// to say isn't shown: a session only the gateway saw has no tools, and
// some agents' files don't say each request.
const sessWorks = new Map(); // agent/id -> { at, w, wait }
const SESS_TOOLS = 8; // named in the line; every one is in its title
function sessWorkLines(d, s) {
  const row = (label) => {
    const l = el("div", "sess-line sess-work");
    l.append(el("span", "k", label), el("span", "v"));
    l.hidden = true;
    d.append(l);
    return (text, title) => { l.hidden = !text; l.lastChild.textContent = text; l.lastChild.title = title; };
  };
  const requests = row(t("Requests")), tools = row(t("Tool calls"));
  const draw = (w) => {
    requests(w.requests ? ledNum(w.requests) : "", "");
    const all = (w.tools || []).map((x) => x.name + " " + ledNum(x.calls));
    const more = all.length > SESS_TOOLS + 1 ? all.length - SESS_TOOLS : 0;
    const named = more ? [...all.slice(0, SESS_TOOLS), t("+{n} more", { n: more })] : all;
    tools(all.length ? ledNum(w.tool_calls) + " · " + named.join(", ") : "", more ? all.join(", ") : "");
  };
  const k = s.agent + "/" + s.id, via = (s.via || []).reduce((n, v) => n + v.calls, 0), at = s.last + "|" + via;
  let got = sessWorks.get(k);
  if (got?.w) draw(got.w);
  if (got?.at !== at) {
    const ask = got = { at, w: got?.w, wait: null };
    ask.wait = api("sessions/work?" + new URLSearchParams({ agent: s.agent, id: s.id, via })).then((w) => { ask.w = w; }, () => { ask.at = ""; });
    sessWorks.set(k, ask);
  }
  got.wait.then(() => { if (got.w) draw(got.w); });
}

// sessUsageDetail adds to a session's details what it spent by model, and
// what the gateway sent its calls to, at what reasoning; line(label, value)
// adds a line of the details
function sessUsageDetail(d, s, line) {
  // a conversation with subagents of its own sessions: the row's whole,
  // then the session's own share, whose models follow
  if (s.whole) {
    const spent = (x) => [t("{n} tokens", { n: fmtN(usageTokens(x)) }), x.cache_read ? t("{n} cached", { n: fmtN(x.cache_read) }) : "", sessCost(x)].filter(Boolean).join(" · ");
    line(t("Total"), spent(s.whole));
    line(t(s.role === "subagent" ? "Subagent" : "Main agent"), spent(s));
  }
  if (s.models?.length) {
    const m = el("div", "sess-models");
    for (const x of s.models) {
      m.append(el("span", "model", x.model || t("a model with no name")),
        el("span", "n", t("{a} in · {b} out", { a: fmtN(x.input), b: fmtN(x.output) }) + (x.cache_read ? " · " + t("{n} cached", { n: fmtN(x.cache_read) }) : "") + (x.cache_write ? " · " + t("{n} written", { n: fmtN(x.cache_write) }) : "")),
        el("span", "c" + (x.priced ? "" : " none"), x.priced ? fmtCost({ cost: x.cost }) : "—"));
    }
    d.append(m);
  }
  (s.via || []).forEach((v, i) => line(i ? "" : t("Routed"), viaText(v) + " · " + t("{n} tokens", { n: fmtN(v.tokens) }) + (v.credited ? " · " + ledCredits(v).textContent : "")));
  sessWorkLines(d, s);
  // how full its context was, request by request
  if (s.via?.length && window.ctxSpark) {
    const l = el("div", "sess-line sess-ctx");
    l.append(el("span", "k", t("Context")), sessCtxLine(s, (on) => { l.hidden = !on; }));
    d.append(l);
  }
}

// one place a session's calls went through magpie, in words
function viaText(v) {
  return `${v.provider}/${v.model}` + (v.effort ? " · " + v.effort : "") + " · " + t("{n} calls", { n: v.calls });
}

const ledExpanded = new WeakSet();
const LED_KINDS = { tool_use: "Tool call", tool_result: "Tool result", thinking: "Thinking", context: "Context", image: "Image" };
const LED_ROLES = { user: "You", assistant: "Assistant", tool: "Tool" };

// one thing said: who said it, and its words in a box; long ones show a part and
// unroll, and reasoning and what the agent put in itself are folded; model,
// when given, is said muted after it (a session's reader names the model
// of each reply, #2253)
function ledSaid(p, model) {
  const head = el("div", "cx-h");
  head.append(el("span", "cx-role " + p.role, t(LED_KINDS[p.kind] || LED_ROLES[p.role] || p.role)));
  if (p.name) head.append(el("code", "cx-name", p.name));
  if (model) {
    const m = el("span", "cx-model", model);
    m.title = t("Model") + ": " + model;
    head.append(m);
  }
  const words = el("pre", "cx-t", p.text);
  if (p.cut) words.append(el("em", "cx-cut", "\n" + t("… {n} more characters not shown", { n: ledNum(p.cut) })));
  if (p.kind === "thinking" || p.kind === "context") {
    const d = el("details", "cx-part fold");
    const sum = el("summary");
    sum.append(head);
    d.append(sum, words);
    return d;
  }
  const part = el("div", "cx-part");
  part.append(head, words);
  if (p.text.length > 700 || p.text.split("\n").length > 9) {
    part.classList.toggle("clamp", !ledExpanded.has(p));
    const more = el("button", "text cx-more", t(ledExpanded.has(p) ? "Collapse content" : "Show full content"));
    more.type = "button";
    more.onclick = () => {
      const clamped = part.classList.toggle("clamp");
      if (clamped) ledExpanded.delete(p); else ledExpanded.add(p);
      more.textContent = t(clamped ? "Show full content" : "Collapse content");
    };
    part.append(more);
  }
  return part;
}

const USAGE_TABS = [["usage", "Overview"], ["requests", "Requests"], ["sessions", "Sessions"], ["context", "Context"]];
let usageTab = "usage";
try { const k = localStorage.getItem("magpie.usageTab"); if (USAGE_TABS.some(([id]) => id === k)) usageTab = k; } catch {}
let sessAgent = "all";
let sessQuery = "";
// The list is drawn in pages: every session is read (so the count beside it
// and the list agree), but a filter click or a keystroke in Search draws
// SESS_PAGE rows and no more, and "Show N more" appends the next page. A
// history of thousands rebuilt whole on every keystroke took ~300ms a
// keystroke on a fast Mac (yetone, #1019). sessShown resets to one page
// whenever the filters change, so what is drawn never grows with the history.
const SESS_PAGE = 200;
let sessShown = SESS_PAGE;
// What the last draw put in the list, for the note under it to say: drawn is
// the rows drawn and total the rows the filters kept — the same list, so a
// search that matches one session says "1 session", never "1 of 2600" (the
// note is about the list, not about every session on the computer).
let sessDrawn = null, sessTotal = null;
// what the drawn list was filtered by, so a redraw from the same filters
// keeps the pages opened and a changed one starts again at the first
let sessListKey = null;
// The totals and the chart are every session's, by day, over a range; the
// list is the latest sessions within it. [id, name, days (0: all)]
const SESS_RANGES = [["today", "Today", 1], ["7d", "7 days", 7], ["30d", "30 days", 30], ["90d", "90 days", 90], ["all", "All", 0]];
let sessRange = "30d";
// what the activity chart counts each day
const SESS_METRICS = [["tokens", "Tokens"], ["output", "Output tokens"], ["messages", "Messages"], ["sessions", "Sessions"], ["cost", "Cost"], ["active", "Active"]];
let sessMetric = "tokens";
// what the top sessions are the top by
const SESS_TOPS = [["tokens", "Tokens"], ["cost", "Cost"], ["active", "Active"]];
let sessTopBy = "tokens";
try {
  const r = localStorage.getItem("magpie.sessRange");
  if (SESS_RANGES.some(([id]) => id === r)) sessRange = r;
  const m = localStorage.getItem("magpie.sessMetric");
  if (SESS_METRICS.some(([id]) => id === m)) sessMetric = m;
  const b = localStorage.getItem("magpie.sessTop");
  if (SESS_TOPS.some(([id]) => id === b)) sessTopBy = b;
} catch {}
let sessStats = null; // { from, to, days: [{ date, usage, active }], agents } for sessRange
let sessModel = ""; // "" for every model
let sessFolder = ""; // "" for every folder; a folder's place (sessPlace)
let sessLabel = ""; // "" for every session; a label of the user's own, which the server sums by
// the repository (host/owner/name) each folder seen is in: a session counts
// under it, whichever clone or worktree of it it ran in (cheez_ai on X). The
// range's stats say it of the folders in them (st.repos).
const sessRepos = new Map();
let sessReposOf = null; // the stats sessRepos has taken in
const sessPlace = (x) => sessRepos.get(x.cwd) || x.cwd;
const sessIsRepo = (v) => [...sessRepos.values()].includes(v);
function takeSessRepos(st) {
  if (st === sessReposOf) return;
  sessReposOf = st;
  for (const d of st.days) for (const x of [...d.usage, ...d.active]) if (!st.repos?.[x.cwd]) sessRepos.delete(x.cwd);
  for (const [d, k] of Object.entries(st.repos || {})) sessRepos.set(d, k);
  // the folder picked turned out to be in a repository, or another of its
  // clones spells it another way
  if (!sessFolder) return;
  const low = sessFolder.toLowerCase();
  sessFolder = sessRepos.get(sessFolder) || Object.values(st.repos || {}).find((k) => k.toLowerCase() === low) || sessFolder;
}
// sessPlaces is what each place is called and where it is. A repository goes
// by its own name, with as much of its owner and host before it as tells it
// from another of that name; where is its address and the folders of the
// range that are of it, a line each. A folder goes by its last part.
const SESS_DIRS = 6;
function sessPlaces(st) {
  const names = new Map(), dirs = new Map();
  let left = [...new Set([...sessRepos.values(), ...(st.others || []).map((x) => x.repo)])];
  for (let n = 1; left.length; n++) {
    const tail = (k) => k.split("/").slice(-n).join("/");
    const times = new Map();
    for (const k of left) times.set(tail(k).toLowerCase(), (times.get(tail(k).toLowerCase()) || 0) + 1);
    left = left.filter((k) => {
      if (tail(k) !== k && times.get(tail(k).toLowerCase()) > 1) return true;
      names.set(k, tail(k));
      return false;
    });
  }
  for (const [d, k] of Object.entries(st.repos || {})) dirs.set(k, [...(dirs.get(k) || []), d]);
  return {
    name: (v) => names.get(v) || baseName(v),
    tip: (v) => {
      const of = (dirs.get(v) || []).sort();
      return [v, ...of.slice(0, SESS_DIRS), of.length > SESS_DIRS ? t("+{n} more", { n: of.length - SESS_DIRS }) : ""].filter(Boolean).join("\n");
    },
  };
}
// the sessions of the range summed up under the filters, by the server:
// { count, median, p90, days, top: { tokens, cost, active } }, and the
// query it answers
let sessOver = null;
let sessOverAt = "";
let sessOverLoading = "";
let sessTopOpen = ""; // the top session opened to its details
let sessListOpen = ""; // with the Sessions page switched off, the listed session opened here to its details (#2311)
const sessFull = new Map(); // a top session's key → the session read whole, or "…" while it is read

// What the Overview counts, said where its figures begin, with a switch
// between all calls (including local agents' own session files, matching
// Requests: ming_li52905 on X) and calls through magpie alone (Langanpaibian on X)
function renderUsageScope() {
  const scope = $("#usageScope");
  if (usageVia === "all") {
    scope.textContent = t("Calls through magpie or not; local rejections excluded from totals.");
  } else {
    const [pre, post] = t("Calls through magpie, and those reported by apps. Agents' own calls are under {link}. Local rejections are excluded from totals.").split("{link}");
    const go = el("button", "link", t("Requests") + " › " + t("not through magpie"));
    go.type = "button";
    go.onclick = openNotThrough;
    scope.replaceChildren(pre, go, post || "");
  }
  const seg = $("#usageVia");
  if (!seg) return;
  seg.replaceChildren();
  for (const [id, name] of USAGE_VIAS) {
    const b = el("button", "opt" + (id === usageVia ? " on" : ""), t(name));
    b.type = "button";
    b.dataset.seg = id;
    b.onclick = () => {
      if (id === usageVia) return;
      usageVia = id;
      try { localStorage.setItem("magpie.usageVia", id); } catch {}
      renderUsageScope();
      loadUsage(false, true).catch((e) => status(e.message, "err"));
    };
    seg.append(b);
  }
  slide(seg, "usageVia");
}
// the Requests not through magpie over the same period, the filter lent
// so it goes once the Requests are left, as a click in their chart's does
function openNotThrough() {
  if (ledRoute) ledRouteOff();
  ledReq = null;
  ledOffset = 0;
  ledVia = "direct";
  ledLent.add("via");
  usageTab = "requests";
  ledger = null;
  $("#usageCost").replaceChildren();
  loadUsage().catch((e) => status(e.message, "err"));
}

function renderUsageTab() {
  renderUsageScope();
  const seg = $("#usageTab");
  seg.replaceChildren();
  for (const [id, name] of USAGE_TABS) {
    const b = el("button", "opt" + (id === usageTab ? " on" : ""), t(name));
    b.dataset.seg = id;
    b.onclick = () => {
      if (id === usageTab) return;
      if (usageTab === "requests") ledLeave();
      usageTab = id;
      try { localStorage.setItem("magpie.usageTab", id); } catch {}
      $("#usageCost").replaceChildren();
      // to the Overview is to the allowances (#1588)
      loadUsage(id === "usage").catch((e) => status(e.message, "err"));
    };
    seg.append(b);
  }
  slide(seg, "usageTab");
  const on = usageTab === "sessions";
  // the Context tab has its own range, in its pane
  $("#period").hidden = on || usageTab === "context";
  $("#sessRange").hidden = !on;
  $("#ctxRange").hidden = usageTab !== "context";
  $("#usagePane").hidden = usageTab !== "usage";
  if (usageTab === "usage") {
    renderUsageYear();
    if (usageReviewAsked) {
      usageReviewAsked = false;
      playUsageYear();
    }
  }
  $("#ledgerPane").hidden = usageTab !== "requests";
  $("#sessionsPane").hidden = !on;
  ledReqShown();
  $("#contextPane").hidden = usageTab !== "context";
}

const sessDays = () => SESS_RANGES.find(([id]) => id === sessRange)[2];
// loadSessions reads the Sessions afresh. A first read under way for the
// same range and filters is joined, not asked again: the page's open and
// the window's first refresh each began one, five long reads and two
// watches of the indexing beside the page's other calls, and a browser
// sends six at a time to one address, so the watch's next look waited
// behind them and its hero sat on its last figures (yyhhyyyyyy on X)
let sessFirstRead = null;
function loadSessions() {
  if (sessions && sessStats) return readSessions();
  const key = sessRange + "?" + sessOverQ();
  if (sessFirstRead?.key === key) return sessFirstRead.read;
  const read = readSessions().finally(() => { if (sessFirstRead?.read === read) sessFirstRead = null; });
  sessFirstRead = { key, read };
  return read;
}
async function readSessions() {
  const first = !sessions || !sessStats;
  if (first) renderSessionsLoading();
  const range = sessRange, label = sessLabel, q = sessOverQ();
  const stop = first ? sessWatchIndex() : () => {};
  // the list is every range's; the stats and overview are this range's,
  // and a range picked meanwhile stops them (rangeSignal)
  const signal = rangeSignal("sessions", range);
  let s, st, o;
  try {
    [s, st, o] = await Promise.all([readOnce("sessions?effort=0"), readOnce("sessions/stats?days=" + sessDays() + (label && "&label=" + encodeURIComponent(label)), signal), sessOverview(q, signal)]);
  } catch (e) {
    if (range !== sessRange || label !== sessLabel || ledAborted(e)) return;
    throw e;
  } finally { stop(); }
  if (range !== sessRange || label !== sessLabel) return; // another range or label was picked meanwhile; its load draws
  const fresh = q === sessOverQ(); // no filter changed meanwhile
  // an answer the same as the last is the object read then (api's sameReads)
  if (sessions && sessStats && sameRead(s, sessions) && sameRead(st, sessStats) &&
    (!fresh || JSON.stringify(o) === JSON.stringify(sessOver))) return;
  sessions = s;
  sessStats = st;
  if (fresh) { sessOver = o; sessOverAt = q; }
  if (view === "usage" && usageTab === "sessions") renderSessions();
}

// readOnce reads path, once while a read of it is under way: each asker
// gets that read's answer. Over a long history each read is a long one,
// and every one held another of the six calls a browser sends to one
// address at a time.
// signal, when given, stops the read; a read stopped is no longer one
// to join, from the moment it is stopped.
const pageReads = new Map();
function readOnce(path, signal) {
  let read = pageReads.get(path);
  if (!read) {
    const gone = () => { if (pageReads.get(path) === read) pageReads.delete(path); };
    read = api(path, undefined, undefined, signal).finally(gone);
    pageReads.set(path, read);
    signal?.addEventListener("abort", gone, { once: true });
  }
  return read;
}
// sessOverview reads a query's overview, once while a read of it is under
// way: the page's reload, a filter's and a range's each asked for their
// own (#2278)
const sessOverview = (q, signal) => readOnce("sessions/overview?" + q + "&effort=0", signal);

// the overview's query: the range and the filters
const sessOverQ = () => new URLSearchParams({ days: sessDays(), agent: sessAgent === "all" ? "" : sessAgent, model: sessModel, [sessIsRepo(sessFolder) ? "repo" : "cwd"]: sessFolder, ...(sessLabel && { label: sessLabel }) }).toString();
// loadSessOverview reads the overview again when a filter changes, and draws
// the page once it is in; one read at a time for a query
function loadSessOverview() {
  const q = sessOverQ();
  if (sessOverLoading === q) return;
  sessOverLoading = q;
  const done = () => { if (sessOverLoading === q) sessOverLoading = ""; };
  sessOverview(q, rangeSignal("sessions", sessRange)).then((o) => {
    done();
    if (q !== sessOverQ()) return;
    sessOver = o;
    sessOverAt = q;
    if (view === "usage" && usageTab === "sessions" && sessions && sessStats) renderSessions();
  }, (e) => { done(); if (!ledAborted(e)) status(e.message, "err"); });
}

function renderSessionsLoading() {
  const view = $("#view-usage");
  view.classList.add("loading");
  view.setAttribute("aria-busy", "true");
  $("#usageCost").replaceChildren(el("span", "skeleton sk-cost"));
  renderSessRange();
  $("#sessAgent").hidden = $("#sessModel").hidden = $("#sessFolder").hidden = true;
  // a label's totals are a pass of their own: it can be let go of meanwhile
  $("#sessLabel").hidden = !sessions?.labels?.length;
  $("#sessChart").hidden = true;
  $("#sessGrid").hidden = true;
  $("#sessListHead").hidden = true;
  const stats = $("#sessStats");
  stats.classList.remove("empty");
  stats.classList.add("six");
  stats.replaceChildren();
  for (let i = 0; i < 6; i++) {
    const tile = el("div", "kpi loading-kpi");
    tile.append(el("span", "skeleton sk-number"), el("span", "skeleton sk-label"));
    stats.append(tile);
  }
  const list = $("#sessList");
  list.hidden = false;
  list.replaceChildren();
  for (let i = 0; i < 4; i++) {
    const r = el("div", "row sess-sk");
    r.append(el("span", "skeleton sk-title"), el("span", "skeleton sk-line short"));
    list.append(r);
  }
  $("#sessNote").textContent = t("Reading the agents' session files…");
}

const SESS_INDEX_SHOW = 700;

// sessWatchIndex asks how far the reading of the session files has got
// while the page waits on it; a read of the kept index, over in a moment,
// shows the skeleton alone, and one that takes a while the indexing show.
// It returns the stop.
function sessWatchIndex() {
  let on = true, timer = 0, shown = false, since = 0;
  const tick = async () => {
    if (!on) return;
    let p = null;
    try { p = await api("sessions/progress"); } catch {}
    if (!on) return;
    // only a real indexing run is shown: a read of the kept index, however
    // long, keeps the skeleton, and so does the catch-up read of the few
    // files the agents wrote to since (every reload has some, while an agent
    // is at work), over well before SESS_INDEX_SHOW; the show would play
    // again from nought for it
    since = p?.indexing ? since || Date.now() : 0;
    const long = since && Date.now() - since >= SESS_INDEX_SHOW;
    if (p && (long || shown) && view === "usage" && usageTab === "sessions") {
      const stats = $("#sessStats");
      let hero = stats.querySelector(".sess-indexing");
      if (!hero) {
        hero = sessIndexHero();
        stats.replaceChildren(hero);
      }
      // an earlier watch's stop may have taken the class off the hero kept
      stats.classList.add("indexing");
      shown = true;
      hero.update(p);
    }
    timer = setTimeout(tick, 350);
  };
  timer = setTimeout(tick, 150);
  return () => {
    on = false;
    clearTimeout(timer);
    if (shown) $("#sessStats").classList.remove("indexing");
  };
}

// sessIndexHero is the show put on while the session files are read: the
// words and how far it has got on the left, on the right a field of dots, the
// heatmap's cells, that light up as the files land, a wave running through
// them. Still with reduced motion.
const SESS_TIPS = [
  "Read once, kept: after this the page opens from the index in a blink",
  "Every session is read on this computer; nothing leaves it",
];
function sessIndexHero() {
  const hero = el("div", "sess-indexing");
  hero.setAttribute("role", "status");
  const field = el("div", "si-field");
  const cv = el("canvas", "si-canvas");
  cv.setAttribute("aria-hidden", "true");
  field.append(cv);
  const words = el("div", "si-words");
  const head = el("div", "si-head");
  head.append(el("i", "si-spin"), el("span", "si-title", t("Indexing your sessions")));
  const pct = el("div", "si-pct");
  const num = el("b", "", "");
  pct.append(num, el("span", "", "%"));
  const line = el("div", "si-line", t("Looking for session files…"));
  const tip = el("div", "si-tip", t(SESS_TIPS[0]));
  words.append(head, pct, line, tip);
  hero.append(words, field);

  const reduced = calm();
  let frac = 0, shown = 0, known = false, tipAt = Date.now(), tipI = 0, rate = 0, last = null;
  let done = false;
  hero.update = (p) => {
    if (!(p.indexing && p.bytes > 0) && known) {
      // the run is over while the page is put together: held full, never
      // back to the unknown state or a second run from nought
      if (!done) {
        done = true;
        frac = 1;
        hero.classList.add("done");
        line.textContent = t("Indexed · putting the page together…");
      }
      return;
    }
    if (done) return;
    known = !!p.indexing && p.bytes > 0;
    const f = known ? Math.min(1, p.read / p.bytes) : 0;
    // a steady speed, for the time left
    if (known && last && p.read > last.read) {
      const r = (p.read - last.read) / ((Date.now() - last.at) / 1000);
      rate = rate ? rate * 0.8 + r * 0.2 : r;
    }
    if (known) last = { read: p.read, at: Date.now() };
    frac = Math.max(frac, f);
    hero.classList.toggle("known", known);
    if (known) {
      line.textContent = t("{done} of {files} files · {read} of {bytes}", { done: fmtN(p.done), files: fmtN(p.files), read: fmtBytes(p.read), bytes: fmtBytes(p.bytes) });
      const left = rate > 0 ? (p.bytes - p.read) / rate : 0;
      if (left > 3) line.textContent += " · " + t("about {t} left", { t: left < 60 ? t("{n}s", { n: Math.ceil(left) }) : t("{n} min", { n: Math.ceil(left / 60) }) });
    } else line.textContent = t("Reading the kept index…");
    if (Date.now() - tipAt > 4500) {
      tipAt = Date.now();
      tipI = (tipI + 1) % SESS_TIPS.length;
      tip.classList.remove("in");
      void tip.offsetWidth;
      tip.textContent = t(SESS_TIPS[tipI]);
      tip.classList.add("in");
    }
    if (reduced) paint(0);
  };

  // the drawing: each dot has its turn, mostly left to right, a little
  // scattered, so the edge of what is read is ragged like rain landing
  const ctx = cv.getContext("2d");
  const GAP = 14;
  let W = 0, H = 0, dpr = 1, dots = [], ink = "#1c1c21", accent = "#4f46e5", frame = 0;
  const colours = () => {
    const c = getComputedStyle(hero);
    ink = c.getPropertyValue("--fg").trim() || ink;
    accent = c.getPropertyValue("--accent").trim() || accent;
  };
  const size = () => {
    dpr = devicePixelRatio || 1;
    const r = cv.getBoundingClientRect();
    if (!r.width || !r.height) return false;
    if (r.width !== W || r.height !== H) {
      W = r.width; H = r.height;
      cv.width = Math.round(W * dpr); cv.height = Math.round(H * dpr);
      const cols = Math.max(1, Math.floor((W - 4) / GAP)), rows = Math.max(1, Math.floor((H - 4) / GAP));
      const ox = (W - (cols - 1) * GAP) / 2, oy = (H - (rows - 1) * GAP) / 2;
      dots = [];
      for (let j = 0; j < rows; j++) for (let i = 0; i < cols; i++) {
        const seed = Math.random();
        dots.push({ x: ox + i * GAP, y: oy + j * GAP, nx: cols > 1 ? i / (cols - 1) : 0, ny: rows > 1 ? j / (rows - 1) : 0, seed, turn: (cols > 1 ? i / (cols - 1) : 0) * 0.86 + seed * 0.14 });
      }
    }
    return true;
  };
  function paint(now) {
    if (!size()) return;
    if (frame++ % 30 === 0) colours();
    const T = now / 1000;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, W, H);
    shown += (frac - shown) * (reduced ? 1 : 0.06);
    // unknown: a band of light sweeps across and on again
    const scan = ((T * 0.32) % 1.4) - 0.2;
    // a faint glow where the reading is
    const gx = (known ? shown * 0.86 + 0.07 : scan) * W;
    const glow = ctx.createRadialGradient(gx, H / 2, 0, gx, H / 2, H * 0.9);
    glow.addColorStop(0, hexA(accent, reduced ? 0.06 : 0.1));
    glow.addColorStop(1, hexA(accent, 0));
    ctx.fillStyle = glow;
    ctx.fillRect(0, 0, W, H);
    for (const d of dots) {
      const wave = reduced ? 0.5 : 0.5 + 0.5 * Math.sin(d.nx * 7 + d.ny * 2.4 - T * 1.5 + d.seed * 0.8);
      let a = 0.08 + 0.05 * wave, r = 1.05 + 0.2 * wave, c = ink;
      if (known) {
        const since = shown - d.turn;
        if (since >= 0) {
          // read: resting in the accent, just landed brighter and bigger
          const fresh = Math.max(0, 1 - since / 0.07);
          c = accent;
          a = 0.4 + 0.32 * wave * (0.3 + d.seed) + 0.5 * fresh;
          r = 1.25 + 0.25 * wave + 1.1 * fresh * fresh;
        } else if (since > -0.035 && !reduced) {
          // about to land: a flicker
          const near = 1 + since / 0.035;
          if (Math.sin(T * 9 + d.seed * 40) > 0.3) { c = accent; a = 0.1 + 0.35 * near; }
        }
      } else if (!reduced) {
        const g = Math.exp(-(((d.nx - scan) / 0.07) ** 2));
        if (g > 0.02) { c = accent; a = Math.max(a, 0.9 * g * (0.55 + 0.45 * d.seed)); r += 1 * g; }
      }
      ctx.globalAlpha = Math.min(1, a);
      ctx.fillStyle = c;
      ctx.beginPath();
      ctx.arc(d.x, d.y, r, 0, Math.PI * 2);
      ctx.fill();
    }
    ctx.globalAlpha = 1;
    num.textContent = known ? String(Math.floor(shown * 100)) : "";
  }
  // it runs while it is in sight
  let raf = 0;
  const loop = (now) => { paint(now); raf = requestAnimationFrame(loop); };
  if (reduced) requestAnimationFrame(() => paint(0));
  else onSight(hero, (on) => {
    cancelAnimationFrame(raf);
    if (on) raf = requestAnimationFrame(loop);
  });
  return hero;
}
// hexA is a #rrggbb colour at an alpha
function hexA(hex, a) {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex.trim());
  if (!m) return `rgba(79,70,229,${a})`;
  const n = parseInt(m[1], 16);
  return `rgba(${n >> 16},${(n >> 8) & 255},${n & 255},${a})`;
}
const sessKey = (s) => s.agent + ":" + s.id;
// what a row shows a session spent: the whole conversation, its subagents
// that are sessions of their own (Codex's threads) summed in (s.whole,
// shangyuan0818 on X), else its own. The page's totals never add rows up:
// they are the stats' calls, each spent once.
const sessWhole = (s) => s.whole || s;
// sessConversations is the conversations of list: a subagent that is a
// session of its own (Codex's threads) is in the row of the conversation
// over it, which shows it summed in (sessWhole), when that one is listed
// too, so the rows and the count beside them are conversations, as the
// stats count them and as Claude Code's are (shangyuan0818 on X: a
// conversation with 86 subagents was 87 sessions). One found alone, its
// conversation filtered out, stays; a chain that loops stays on top.
function sessConversations(list) {
  const byKey = new Map(list.map((s) => [sessKey(s), s]));
  return list.filter((s) => {
    const seen = new Set([s]);
    for (let p = s; p.role === "subagent" && p.parent_session;) {
      const up = byKey.get(p.agent + ":" + p.parent_session);
      if (!up) return p === s;
      if (seen.has(up) || seen.size > 64) return true;
      seen.add(up);
      p = up;
    }
    return seen.size === 1;
  });
}
// counted the way the tokens tiles count, cache and all when the reader
// asked for it (#2591); both lists' rows spend it (sessSpent), the whole
// conversation's
const sessTokens = (s) => usageTokens(sessWhole(s));
// a session's cost: "—" when none of its models has a known price
function sessCost(s) {
  if (!s.models.some((m) => m.priced && (m.input || m.output || m.cache_read || m.cache_write))) return "—";
  return fmtCost({ cost: s.cost, unpriced: s.unpriced });
}
// the range picker, in the page's head where the Overview's period is;
// live while the page loads (rangeSignal)
function renderSessRange() {
  const seg = $("#sessRange");
  seg.replaceChildren();
  for (const [id, name] of SESS_RANGES) {
    const b = el("button", "opt" + (id === sessRange ? " on" : ""), t(name));
    b.onclick = () => {
      if (id === sessRange) return;
      sessRange = id;
      try { localStorage.setItem("magpie.sessRange", id); } catch {}
      sessStats = null;
      loadSessions().catch((e) => status(e.message, "err"));
    };
    seg.append(b);
  }
  slide(seg, "sessRange");
}

// a "YYYY-MM-DD" as a local date, and back
const sessDate = (d) => { const [y, m, day] = d.split("-").map(Number); return new Date(y, m - 1, day); };
const sessISO = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
const sessDay = (d) => d.toLocaleDateString(intlLang(), { month: "short", day: "numeric" });
// a length of time, as hours and minutes
function fmtDur(sec) {
  const m = Math.round(sec / 60);
  if (!sec) return "0";
  if (m < 1) return t("<1m");
  if (m < 60) return t("{m}m", { m });
  return t("{h}h {m}m", { h: Math.floor(m / 60), m: m % 60 });
}

// labelPick: the filter by a label the user put on sessions, there once one
// has any
function labelPick(b, labels, value, choose) {
  labels ||= [];
  sessPick(b, "All labels", value, labels.map((l) => ({ v: l.name, name: l.name, note: t(l.n === 1 ? "{n} session" : "{n} sessions", { n: l.n }) })), "Labels", choose);
  b.hidden = !labels.length && !value;
}

function renderSessions() {
  const view = $("#view-usage");
  view.classList.remove("loading");
  view.removeAttribute("aria-busy");
  renderSessRange();
  const all = sessions?.sessions || [];
  const st = sessStats || { from: "", to: "", days: [], agents: {} };
  takeSessRepos(st);
  const rows = st.days.flatMap((d) => d.usage.map((u) => ({ ...u, date: d.date, place: sessPlace(u) })));
  const acts = st.days.flatMap((d) => d.active.map((a) => ({ ...a, date: d.date })));
  const places = sessPlaces(st);

  // the agent filter is a menu, as the model and folder ones beside it: a
  // strip of a segment per agent ran past the window with a dozen of them
  // in range, and scrolled sideways to reach the last
  // a session is under the agent it ran in: s.app, when its files are
  // another's (Claude Desktop's Code tab's, in Claude Code's folder)
  const agents = [...new Map([...all.map((s) => [s.app || s.agent, s.name]), ...Object.entries(st.agents || {})]).entries()];
  if (sessAgent !== "all" && !agents.some(([id]) => id === sessAgent)) sessAgent = "all";

  // the model and folder filters offer what the range has, under the other filters
  const byAgent = (x) => sessAgent === "all" || (x.app || x.agent) === sessAgent;
  const byModel = (x) => !sessModel || x.model === sessModel;
  const byFolder = (x) => !sessFolder || sessPlace(x) === sessFolder;
  const spent = (list, key) => {
    const m = new Map();
    for (const r of list) if (r[key]) m.set(r[key], (m.get(r[key]) || 0) + usageTokens(r));
    return [...m.entries()].sort((a, b) => b[1] - a[1]);
  };
  const models = spent(rows.filter((r) => byAgent(r) && byFolder(r)), "model").map(([v, n]) => ({ v, name: v, note: t("{n} tokens", { n: fmtN(n) }) }));
  const folders = spent(rows.filter((r) => byAgent(r) && byModel(r)), "place").map(([v, n]) => ({ v, name: places.name(v), title: places.tip(v), note: v + " · " + t("{n} tokens", { n: fmtN(n) }) }));
  const agentSpent = new Map(spent(rows.filter((r) => byModel(r) && byFolder(r)), "agent"));
  const agentIcons = new Map(all.map((s) => [s.app || s.agent, s.icon]));
  const agentOpts = agents.map(([v, name]) => ({ v, name: name || v, note: agentSpent.has(v) ? t("{n} tokens", { n: fmtN(agentSpent.get(v)) }) : "", icon: agentIcons.get(v) || (state.agents || []).find((a) => a.id === v)?.icon || "generic" }))
    .sort((a, b) => (agentSpent.get(b.v) || 0) - (agentSpent.get(a.v) || 0));
  sessPick($("#sessAgent"), "All agents", sessAgent === "all" ? "" : sessAgent, agentOpts, "Agent", (v) => { sessAgent = v || "all"; renderSessions(); });
  sessPick($("#sessModel"), "All models", sessModel, models, "Model", (v) => { sessModel = v; renderSessions(); });
  sessPick($("#sessFolder"), "All folders", sessFolder, folders, "Folder", (v) => { sessFolder = v; renderSessions(); });
  if (sessFolder) $("#sessFolder").title = places.tip(sessFolder);
  labelPick($("#sessLabel"), sessions?.labels, sessLabel, (v) => {
    sessLabel = v;
    sessStats = null;
    loadSessions().catch((e) => status(e.message, "err"));
  });

  // the list: the sessions at work in the range, under every filter. Which
  // ones were at work is the range's own answer (st.keys, the sessions
  // stats counted), not a guess from s.last: a session's file goes on being
  // written after its last call — a fork's seed, a setting — so one whose
  // last line falls in the range spent nothing in it, and it was listed but
  // not counted, the note beside the list saying more than the KPI above it.
  const inRange = st.keys ? new Set(st.keys) : null;
  const from = !inRange && sessDays() && st.from ? sessDate(st.from) : null;
  const q = sessQuery.trim().toLowerCase();
  const list = sessConversations(all.filter((s) => byAgent(s) && byFolder(s) && (!sessLabel || s.labels?.includes(sessLabel)) &&
    (!sessModel || s.models.some((m) => m.model === sessModel)) &&
    (inRange ? inRange.has(s.agent + ":" + s.id) : !from || new Date(s.last) >= from) &&
    (!q || [s.title, s.cwd, s.id, s.name, ...s.models.map((m) => m.model), ...(s.labels || [])].some((x) => (x || "").toLowerCase().includes(q)))));

  // the range's totals, of every session under the filters
  const used = rows.filter((r) => byAgent(r) && byModel(r) && byFolder(r));
  const tot = { input: 0, output: 0, cache_read: 0, cache_write: 0, cost: 0, unpriced: 0 };
  const unpriced = new Map();
  for (const r of used) {
    for (const k of ["input", "output", "cache_read", "cache_write", "cost"]) tot[k] += r[k];
    if (!r.priced) unpriced.set(r.model, (unpriced.get(r.model) || 0) + usageTokens(r));
  }
  tot.unpriced = unpriced.size;
  // priced from any provider by the id after its last "/", as a session's
  // model is looked up (sessions' priceOf) and the bars' Set price… is
  const unpricedList = [...unpriced].map(([model, n]) => ({ model: model.slice(model.lastIndexOf("/") + 1), n }));
  // active time isn't told apart by model
  const active = sessModel ? null : acts.filter((a) => byAgent(a) && byFolder(a)).reduce((n, a) => n + a.seconds, 0);

  const c = tot.cost ? fmtCost(tot) : "";
  const unpricedNote = tot.unpriced ? t("Not counted: {models}, with no known price", { models: sessModelNames([...unpriced.keys()]) }) : t("Estimated at effective model prices. A model's price at one provider is set in that provider's Model settings and counts over its list price");
  // a session's models are counted, not its calls: the agents' files price by model
  const unpricedModels = tot.unpriced ? t(tot.unpriced === 1 ? "{n} model unpriced" : "{n} models unpriced", { n: tot.unpriced }) : "";
  costHead(c, unpricedModels, unpricedNote, unpricedList);

  // the overview is read again for the filters as they are now; until it is
  // in, the last one stands, dimmed
  if (sessOverAt !== sessOverQ()) loadSessOverview();
  const ov = sessOver || {};
  const stale = sessOverAt !== sessOverQ();

  const stats = $("#sessStats");
  stats.replaceChildren();
  const box = $("#sessList");
  box.replaceChildren();
  const chart = $("#sessChart");
  const grid = $("#sessGrid");
  const head = $("#sessListHead");
  if (!used.length && !list.length) {
    stats.classList.remove("six");
    stats.classList.add("empty");
    const filtered = sessAgent !== "all" || sessModel || sessFolder || sessLabel || q;
    stats.append(el("div", "none", !all.length && !rows.length ? t("No sessions yet. Claude Code's, Codex's, Hermes, OpenCode's and Pi's sessions on this computer show up here, with what each cost and the command that resumes it.") : filtered ? t("No session matches.") : t("Nothing in this range.")));
    if (from && all.some((s) => byAgent(s) && byFolder(s) && (!sessLabel || s.labels?.includes(sessLabel)) &&
      (!sessModel || s.models.some((m) => m.model === sessModel)) &&
      (!q || [s.title, s.cwd, s.id, s.name, ...s.models.map((m) => m.model)].some((x) => (x || "").toLowerCase().includes(q))))) {
      stats.firstChild.textContent = t("No sessions in this range");
      const history = el("button", "text sess-show-history", t("All sessions"));
      history.onclick = () => {
        sessRange = "all";
        try { localStorage.setItem("magpie.sessRange", sessRange); } catch {}
        sessStats = null;
        loadSessions().catch((e) => status(e.message, "err"));
      };
      stats.append(history);
    }
    box.hidden = true;
    chart.hidden = true;
    grid.hidden = true;
    sessDrawn = 0;
    sessTotal = 0;
    // the search stays where it was typed, to be cleared
    head.hidden = !q;
  } else {
    stats.classList.remove("empty");
    stats.classList.add("six");
    const tile = (n, label, sub, title, cls) => {
      const e = el("div", "kpi" + (cls ? " " + cls : ""));
      if (title) e.title = title;
      // a figure never wraps: a tile a line taller moves the page when a
      // filter shortens it; a time's units step down, as the Health app's do
      const b = el("b", "");
      if (cls?.includes("dur")) for (const part of n.split(/(\d+)/)) part && b.append(/^\d+$/.test(part) ? part : el("i", "u", part.trim()));
      else b.textContent = n;
      b.title = n;
      e.append(b, typeof label === "string" ? el("span", "", label) : label);
      // a line in parts keeps each whole, wrapping between them rather
      // than cutting the last off, as the Overview's tiles do
      if (Array.isArray(sub)) {
        const s = el("small", "parts");
        s.append(...usageParts(sub));
        e.append(s);
      } else if (sub instanceof Node) {
        const s = el("small", "");
        s.append(sub);
        e.append(s);
      } else if (sub) e.append(el("small", "", sub));
      stats.append(e);
    };
    const days = new Set(used.map((r) => r.date)).size;
    // how many sessions, and what the middle one and the one in ten spent
    tile(ov.count == null ? "—" : fmtN(ov.count), t("sessions"), ov.count ? t("median {m} · p90 {p}", { m: fmtN(ov.median), p: fmtN(ov.p90) }) : "",
      t("Tokens in and out per session: the middle session's, and what nine in ten stay under"), stale ? "stale" : "");
    // counted as the Overview's tokens tile is, by the same pick (#2591)
    tile(fmtN(usageTokens(tot)), usageTokensPick(), [t("{a} in · {b} out", { a: fmtN(tot.input), b: fmtN(tot.output) }), ...(usageWithCache && cacheOf(tot) ? [t("{a} cache", { a: fmtN(cacheOf(tot)) })] : [])]);
    // the models it couldn't price, each to set a price for
    let priceThem = "";
    if (unpricedModels) {
      priceThem = el("button", "kpi-unpriced", unpricedModels);
      priceThem.type = "button";
      unpricedPick(priceThem, unpricedList);
    }
    tile(c || "—", t("cost"), priceThem || t("at effective prices"), unpricedNote);
    // input leaves out what was read from the cache and written to it
    const prompt = tot.input + tot.cache_read + tot.cache_write;
    tile(fmtN(tot.cache_read), t("cache read"), tot.cache_read && prompt ? t("hit rate {p}", { p: hitPct(tot.cache_read / prompt) }) : "", tipOf(tot.cache_read && hitTip(tot.cache_read, prompt), tot.cache_write ? t("{n} written", { n: fmtN(tot.cache_write) }) : ""));
    tile(active == null ? "—" : fmtDur(active), t("active"), active == null ? t("not kept by model") : t(days === 1 ? "on {n} day" : "on {n} days", { n: days }),
      t("The time the sessions were at work: the pauses between one message and the next, each under five minutes"), "dur");
    // how many repositories, and folders in none, and how much of it the
    // first took; this computer's, as every other tile
    const byPlace = sessSums(used, "place");
    const lead = byPlace[0], spentAll = byPlace.reduce((n, f) => n + f.n, 0);
    tile(String(byPlace.length), t("projects"), !lead ? "" : byPlace.length > 1 && spentAll ? t("{p} in {name}", { p: Math.round(100 * lead.n / spentAll) + "%", name: places.name(lead.v) }) : places.name(lead.v), lead ? places.tip(lead.v) : "");

    const actsIn = sessModel ? null : acts.filter((a) => byAgent(a) && byFolder(a));
    renderSessChart(chart, st, used, ov, actsIn);
    grid.hidden = false;
    // the folders and models to pick from, as the pickers offer them
    const projects = sessProjects(rows.filter((r) => byAgent(r) && byModel(r)), (st.others || []).filter((x) => byAgent(x) && (!sessModel || x.model === sessModel.toLowerCase())));
    sessBars($("#sessProjects"), "Projects", projects.items, sessFolder, (v) => { sessFolder = v; renderSessions(); }, { ...places, of: projects.all && "All computers" });
    sessBars($("#sessModels"), "Models", sessSums(rows.filter((r) => byAgent(r) && byFolder(r)), "model"), sessModel, (v) => { sessModel = v; renderSessions(); }, { menu: (r, v) => openRowMenu(r, [{ name: "Set price…", icon: PRICE_TAG, run: () => setModelPrice(v.slice(v.lastIndexOf("/") + 1)) }]) });
    renderSessHours($("#sessHours"), actsIn);
    renderSessTop();
    renderSessShape();
    renderSessTools();
    renderSessSkills();
    head.hidden = !list.length && !q;
    box.hidden = !list.length && !q;
    // a page of the list, not all of it: the same filters keep the pages
    // opened, a changed one starts at the first (see sessListKey)
    const key = [sessAgent, sessModel, sessFolder, sessLabel, sessRange, q].join("\0");
    if (key !== sessListKey) { sessListKey = key; sessShown = SESS_PAGE; }
    const page = list.slice(0, sessShown);
    sessDrawn = page.length;
    sessTotal = list.length;
    for (const s of page) box.append(sessionItem(s));
    if (list.length > page.length) {
      const more = el("button", "text sess-page-more");
      more.textContent = t("Show {n} more", { n: Math.min(SESS_PAGE, list.length - page.length) });
      more.onclick = () => { sessShown += SESS_PAGE; renderSessions(); };
      box.append(more);
    }
    if (!list.length && q) box.append(el("div", "empty-state", t("No session matches.")));
  }
  const dirs = (sessions?.dirs || []).join(" · ");
  // The list is every session the filters keep, drawn in pages, so the note
  // counts that list and not every session on the computer: a search that
  // matches one session says "1 session", not "1 of 2600", which read as if
  // the rest were behind a "Show more" that isn't there (yetone, #1019).
  // Nothing left to draw, the note is just the list's length, in words a
  // reader uses: one session is a session, not "1 sessions". What the
  // totals count is said over them (#sessScope), as each tab says its own.
  const parts = [];
  if (sessDrawn !== null) {
    parts.push(sessDrawn < sessTotal
      ? t("showing {drawn} of {n}", { drawn: sessDrawn, n: sessTotal })
      : t(sessTotal === 1 ? "{n} session" : "{n} sessions", { n: sessTotal }));
  }
  if (dirs) parts.push(dirs);
  $("#sessNote").textContent = parts.join(" · ");
}

// sessProjects is what each place took, this computer's rows (here) and what
// the other computers spent in each repository (away): of one they had a
// part in, the tip says each computer's; one only they had is away. all is
// whether they had any.
function sessProjects(here, away) {
  const items = sessSums([...here, ...away.map((x) => ({ ...x, place: x.repo }))], "place");
  if (!away.length) return { items, all: false };
  const ours = new Map(sessSums(here, "place").map((x) => [x.v, x.n]));
  const theirs = new Map();
  for (const x of away) {
    const m = theirs.get(x.repo) || new Map();
    m.set(x.computer, (m.get(x.computer) || 0) + usageTokens(x));
    theirs.set(x.repo, m);
  }
  for (const x of items) {
    const m = theirs.get(x.v);
    if (!m) continue;
    x.away = !ours.has(x.v);
    x.on = [...(x.away ? [] : [[t("This computer"), ours.get(x.v)]]), ...[...m].sort((a, b) => b[1] - a[1])];
  }
  return { items, all: true };
}

// sessSums adds up usage rows by one of their fields, the most tokens first
function sessSums(list, key) {
  const m = new Map();
  for (const r of list) {
    if (!r[key]) continue;
    const s = m.get(r[key]) || { v: r[key], n: 0, cost: 0, unpriced: 0 };
    s.n += usageTokens(r);
    s.cost += r.cost;
    if (!r.priced) s.unpriced++;
    m.set(r[key], s);
  }
  return [...m.values()].sort((a, b) => b.n - a.n);
}

// sessLevels grades values 0 (none) to 4 by the quartiles of those above 0,
// as a calendar of contributions does. Under eight such values a quartile
// is one value or none, so two days 2% apart could be two shades apart and
// one twice another the same (#1921): a few are graded by their share of the
// busiest instead.
function sessLevels(values) {
  const nz = values.filter((v) => v > 0).sort((a, b) => a - b);
  if (!nz.length) return () => 0;
  if (nz.length < 8) {
    const most = nz[nz.length - 1];
    return (v) => v <= 0 ? 0 : Math.min(4, Math.max(1, Math.ceil(4 * v / most - 1e-9)));
  }
  const q = (p) => nz[Math.min(nz.length - 1, Math.floor(p * nz.length))];
  const [a, b, c, top] = [q(0.25), q(0.5), q(0.75), nz[nz.length - 1]];
  return (v) => v <= 0 ? 0 : v >= top ? 4 : v <= a ? 1 : v <= b ? 2 : v <= c ? 3 : 4;
}
function sessLegend() {
  const l = el("span", "sess-legend");
  l.append(el("span", "", t("Less")));
  for (let i = 0; i <= 4; i++) l.append(el("i", "l" + i));
  l.append(el("span", "", t("More")));
  return l;
}
// the short names of the days of the week, Monday first
function sessWeekdays() {
  const loc = intlLang();
  return Array.from({ length: 7 }, (_, i) => new Date(2024, 0, 1 + i).toLocaleDateString(loc, { weekday: "short" }));
}
function sessCardHead(title, of) {
  const h = el("div", "sess-card-head");
  h.append(el("span", "label", t(title) + (of ? " · " + t(of) : "")));
  return h;
}
function sessSegs(opts, cur, choose) {
  const seg = el("div", "segs");
  for (const [id, name, off] of opts) {
    const b = el("button", "opt" + (id === cur ? " on" : ""), t(name));
    if (off) { b.disabled = true; b.title = off; }
    b.onclick = () => { if (id !== cur) choose(id); };
    seg.append(b);
  }
  return seg;
}

// renderSessChart draws the range's activity: day by day as bars up to a
// hundred days, as a calendar up to a year, week by week past that. It counts
// tokens (output on top of input, as on the Overview), output tokens alone,
// messages, sessions at work, cost or active time.
function renderSessChart(chart, st, used, ov, acts) {
  const perDay = ov.days, msgs = ov.messages;
  const first = sessDate(st.from), last = sessDate(st.to);
  const n = Math.round((last - first) / 864e5) + 1;
  chart.hidden = !(n >= 2);
  if (chart.hidden) { chart.dataset.drawn = ""; return; }
  const days = [], at = new Map();
  for (let i = 0, d = new Date(first); i < n; i++, d.setDate(d.getDate() + 1)) {
    const x = { day: new Date(d), input: 0, output: 0, cache_read: 0, cache_write: 0, cost: 0, unpriced: 0, sessions: perDay?.length === n ? perDay[i] : 0,
      messages: msgs?.length === n ? msgs[i] : 0, active: 0 };
    days.push(x);
    at.set(sessISO(d), x);
  }
  for (const r of used) {
    const x = at.get(r.date);
    if (!x) continue;
    x.input += r.input; x.output += r.output; x.cost += r.cost;
    x.cache_read += r.cache_read || 0; x.cache_write += r.cache_write || 0;
    if (!r.priced) x.unpriced++;
  }
  for (const a of acts || []) { const x = at.get(a.date); if (x) x.active += a.seconds; }
  const off = { sessions: perDay?.length === n ? "" : t("Still counting"), messages: msgs?.length === n ? "" : t("Still counting"), active: acts ? "" : t("not kept by model") };
  const metric = off[sessMetric] ? "tokens" : sessMetric;
  const value = (x) => metric === "cost" ? x.cost : metric === "sessions" ? x.sessions : metric === "messages" ? x.messages :
    metric === "active" ? x.active : metric === "output" ? x.output : usageTokens(x);
  const show = (v) => metric === "cost" ? fmtCost({ cost: v }) : metric === "active" ? fmtDur(v) : fmtN(v);
  const tip = (x, when) => {
    const parts = [usageTokens(x) ? t("{n} tokens", { n: fmtN(usageTokens(x)) }) : "", x.cost && fmtCost(x) || "",
      x.messages ? t(x.messages === 1 ? "{n} message" : "{n} messages", { n: fmtN(x.messages) }) : "",
      x.sessions ? t(x.sessions === 1 ? "{n} session" : "{n} sessions", { n: x.sessions }) : "", x.active ? t("{d} active", { d: fmtDur(x.active) }) : ""].filter(Boolean);
    return parts.length ? when + " · " + parts.join(" · ") : t("{when} · nothing", { when });
  };
  const shape = n <= 100 ? "day" : n <= 371 ? "calendar" : "week";
  // the page reads the sessions again every few seconds, and while an agent
  // is at work today's numbers change each time: the same days by the same
  // metric keep their bars, filled in again where they are, so the one under
  // the pointer — today's, as often as not — keeps its tooltip (#309)
  const drawn = [shape, metric, st.from, n, locale, ...Object.values(off).map(Boolean)].join("|");
  const same = chart.dataset.drawn === drawn;
  chart.dataset.drawn = drawn;
  chart.redraw = () => renderSessChart(chart, st, used, ov, acts); // the metrics kept draw what is in now

  if (same && shape === "calendar") {
    const lv = sessLevels(days.map(value));
    chart.querySelectorAll(".sess-cal > i").forEach((c, i) => {
      c.className = "l" + lv(value(days[i]));
      c.title = tip(days[i], sessDay(days[i].day));
    });
    chart.querySelector(".sess-cal-side").replaceWith(sessCalSide(days, value, show));
    chart.fitCal = () => sessCalFit(chart, days, value, tip);
    return;
  }
  chart.fitCal = null;
  if (shape === "calendar") {
    chart.replaceChildren();
    chart.classList.add("cal");
    drawHead();
    const wrap = el("div", "sess-cal-wrap");
    wrap.append(sessCalendar(days, value, tip), sessCalSide(days, value, show));
    chart.append(wrap);
    chart.querySelector(".sess-chart-head").append(sessLegend());
    chart.fitCal = () => sessCalFit(chart, days, value, tip);
    chart.fitCal();
    sessCalWidth.observe(chart);
    return;
  }

  // bars: a day each, or a week
  const step = shape === "week" ? 7 : 1;
  const buckets = [];
  for (let i = 0; i < n; i += step) {
    const b = { day: days[i].day, input: 0, output: 0, cache_read: 0, cache_write: 0, cost: 0, unpriced: 0, sessions: 0, messages: 0, active: 0 };
    for (const x of days.slice(i, i + step)) for (const k of ["input", "output", "cache_read", "cache_write", "cost", "unpriced", "sessions", "messages", "active"]) b[k] += x[k];
    buckets.push(b);
  }
  const peak = Math.max(metric === "cost" ? 0.001 : 1, ...buckets.map(value));
  const fill = (bar, b) => {
    const [top, low] = bar.children;
    if (metric === "tokens") {
      top.style.height = (100 * b.output / peak).toFixed(1) + "%";
      // the input's bar carries the cache's tokens too, as the Overview's
      // chart does (#2591)
      low.style.height = (100 * (usageTokens(b) - b.output) / peak).toFixed(1) + "%";
    } else top.style.height = (100 * value(b) / peak).toFixed(1) + "%";
    const label = sessDay(b.day);
    bar.title = tip(b, step === 7 ? t("week of {label}", { label }) : label);
  };
  if (same) {
    chart.querySelector(".sess-chart-head .peak").textContent = show(peak);
    const bars = chart.querySelectorAll(".bars > .bar");
    buckets.forEach((b, i) => fill(bars[i], b));
    return;
  }
  chart.replaceChildren();
  chart.classList.remove("cal");
  drawHead().append(el("span", "peak", show(peak)));
  const bars = el("div", "bars");
  const labels = el("div", "labels");
  const k = buckets.length;
  const every = k <= 8 ? 1 : k <= 31 ? Math.ceil(k / 6) : Math.ceil(k / 5);
  buckets.forEach((b, i) => {
    const bar = el("div", "bar");
    if (metric === "tokens") bar.append(el("i", "out"), el("i", "in"));
    else bar.append(el("i", "out"));
    fill(bar, b);
    bars.append(bar);
    const label = sessDay(b.day);
    const end = i === k - 1 && (k - 1) % every >= every / 2;
    labels.append(el("span", "", i % every === 0 || end ? label : ""));
  });
  chart.append(bars, labels);
  fitChartLabels();

  function drawHead() {
    const head = el("div", "sess-chart-head");
    const seg = sessSegs(SESS_METRICS.map(([id, name]) => [id, name, off[id]]), metric, (id) => {
      sessMetric = id;
      try { localStorage.setItem("magpie.sessMetric", id); } catch {}
      chart.redraw();
    });
    head.append(el("span", "label", t(shape === "week" ? "By week" : shape === "day" ? "By day" : "Activity")), seg, el("span", "grow"));
    chart.append(head);
    slide(seg, "sessMetric");
    return head;
  }
}

// a week's column in the calendar, cell and gap: as wide as weeks are counted
// by, and as wide as one may grow to take what is left over
const SESS_WEEK = 20, SESS_WEEK_MAX = 24;

// sessCalFit lays the calendar across its card (John on Discord: 这个活跃度怎么
// 没有铺满全部宽度呢？): a range of a few months took a few hundred pixels of a
// wide card and left the rest empty. The weeks before the range come in as
// empty cells, GitHub's way, up to a year in all, and the cells grow a little
// to take what is left; a narrow card gets none and its cells shrink.
// It fits on the next frame: a calendar put again changes the card's height,
// which this would be told of in the same call, a ResizeObserver loop.
const sessCalWidth = new ResizeObserver((es) => {
  for (const { target: chart } of es) {
    if (!chart.fitFrame) chart.fitFrame = requestAnimationFrame(() => { chart.fitFrame = 0; chart.fitCal?.(); });
  }
});
function sessCalFit(chart, days, value, tip) {
  const wrap = chart.querySelector(".sess-cal-wrap"), cal = wrap?.querySelector(".sess-cal");
  if (!cal || !wrap.clientWidth) return;
  const ws = getComputedStyle(wrap), side = wrap.querySelector(".sess-cal-side");
  const wd = Math.max(0, ...[...cal.querySelectorAll(".wd")].map((l) => l.getBoundingClientRect().width));
  const room = wrap.clientWidth - wd - (ws.flexDirection === "row" ? side.getBoundingClientRect().width + (parseFloat(ws.columnGap) || 0) : 0);
  const weeks = Math.ceil(((days[0].day.getDay() + 6) % 7 + days.length) / 7);
  const pad = Math.max(0, Math.min(53, Math.floor(room / SESS_WEEK)) - weeks);
  if (String(pad) !== cal.dataset.pad) cal.replaceWith(sessCalendar(days, value, tip, pad));
}

// sessCalendar is the range as weeks of days, Monday on top, each day as
// dark as it is busy among the others, after pad empty weeks before it
function sessCalendar(days, value, tip, pad = 0) {
  const lv = sessLevels(days.map(value));
  const lead = (days[0].day.getDay() + 6) % 7 + 7 * pad;
  const weeks = Math.ceil((lead + days.length) / 7);
  const cal = el("div", "sess-cal");
  cal.dataset.pad = pad;
  cal.style.gridTemplateColumns = `auto repeat(${weeks}, minmax(0, 1fr))`;
  cal.style.maxWidth = `calc(2.6em + ${weeks * (pad ? SESS_WEEK_MAX : SESS_WEEK)}px)`;
  const names = sessWeekdays();
  for (const i of [0, 2, 4]) {
    const l = el("span", "wd", names[i]);
    l.style.gridArea = `${i + 2} / 1`;
    cal.append(l);
  }
  const loc = intlLang();
  let month = -1, labelAt = -9;
  // the days before the range, from the Monday it is laid out from: their
  // months named as the range's are, the days themselves left blank
  const before = Array.from({ length: pad ? lead : 0 }, (_, i) => {
    const d = new Date(days[0].day);
    d.setDate(d.getDate() - lead + i);
    return { day: d, before: true };
  });
  [...before, ...days].forEach((x, i) => {
    const k = (pad ? 0 : lead) + i, w = Math.floor(k / 7), wd = k % 7;
    if ((wd === 0 || i === 0) && x.day.getMonth() !== month) {
      month = x.day.getMonth();
      // a month mostly gone when the weeks before begin is left unnamed, so
      // as not to crowd out the next one's name
      if (w - labelAt >= 3 && !(x.before && x.day.getDate() > 14)) {
        const m = el("span", "mo", x.day.toLocaleDateString(loc, month === 0 && weeks > 20 ? { month: "short", year: "numeric" } : { month: "short" }));
        m.style.gridArea = `1 / ${w + 2}`;
        cal.append(m);
        labelAt = w;
      }
    }
    const c = x.before ? el("s") : el("i", "l" + lv(value(x)));
    c.style.gridArea = `${wd + 2} / ${w + 2}`;
    if (!x.before) c.title = tip(x, sessDay(x.day));
    cal.append(c);
  });
  return cal;
}

// beside the calendar: the days at work, the longest run of them, the busiest
function sessCalSide(days, value, show) {
  const side = el("div", "sess-cal-side");
  const fact = (label, v, sub) => {
    const f = el("div", "fact");
    f.append(el("b", "", v), el("span", "", label));
    if (sub) f.append(el("small", "", sub));
    side.append(f);
  };
  const busy = (x) => usageTokens(x) || x.active || x.sessions;
  let run = 0, streak = 0, best = null;
  for (const x of days) {
    run = busy(x) ? run + 1 : 0;
    streak = Math.max(streak, run);
    if (value(x) > 0 && (!best || value(x) > value(best))) best = x;
  }
  fact(t("days at work"), `${days.filter(busy).length} / ${days.length}`);
  fact(t("longest streak"), t(streak === 1 ? "{n} day" : "{n} days", { n: streak }));
  if (best) fact(t("busiest day"), sessDay(best.day), show(value(best)));
  return side;
}

// renderSessHours lays the range's active time out by day of the week and
// hour of the day, in this computer's time zone
function renderSessHours(box, acts) {
  box.replaceChildren();
  const head = sessCardHead("By hour");
  const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || "";
  head.append(el("span", "grow"), el("span", "tz", tz));
  box.append(head);
  if (!acts) return box.append(el("div", "sess-none", t("Active time isn't kept by model.")));
  const grid = Array.from({ length: 7 }, () => new Array(24).fill(0));
  let total = 0;
  for (const a of acts) {
    if (!a.hours) continue;
    const wd = (sessDate(a.date).getDay() + 6) % 7;
    a.hours.forEach((s, h) => { grid[wd][h] += s; total += s; });
  }
  if (!total) return box.append(el("div", "sess-none", t("No active time in this range.")));
  const lv = sessLevels(grid.flat());
  const names = sessWeekdays();
  const hh = (h) => String(h).padStart(2, "0") + ":00";
  const map = el("div", "sess-hours");
  let best = [0, 0];
  grid.forEach((row, wd) => {
    map.append(el("span", "wd", names[wd]));
    row.forEach((s, h) => {
      const c = el("i", "l" + lv(s));
      c.title = `${names[wd]} ${hh(h)} · ` + (s ? fmtDur(s) : t("nothing"));
      if (s > grid[best[0]][best[1]]) best = [wd, h];
      map.append(c);
    });
  });
  map.append(el("span", ""));
  for (let h = 0; h < 24; h++) map.append(el("span", "hr", h % 6 === 0 ? String(h) : ""));
  box.append(map);
  const foot = el("div", "sess-card-foot");
  foot.append(el("span", "", t("Busiest at {when}", { when: `${names[best[0]]} ${hh(best[1])}` })), el("span", "grow"), sessLegend());
  box.append(foot);
}

// renderSessTop lists the sessions that spent the most in the range, under
// the filters; a click opens one to its details, read whole from its files
function renderSessTop() {
  const box = $("#sessTop");
  const ov = sessOver || {};
  box.replaceChildren();
  box.classList.toggle("stale", sessOverAt !== sessOverQ());
  const head = sessCardHead("Top sessions");
  const seg = sessSegs(SESS_TOPS, sessTopBy, (id) => {
    sessTopBy = id;
    try { localStorage.setItem("magpie.sessTop", id); } catch {}
    renderSessTop();
  });
  head.append(el("span", "grow"), seg);
  box.append(head);
  slide(seg, "sessTop");
  let list = ov.top?.[sessTopBy] || [];
  if (sessTopBy === "tokens" && usageWithCache) {
    // Only older servers need the best-effort reordering of the first eight.
    list = ov.top?.tokens_with_cache ?? [...list].sort((a, b) => usageTokens(b) - usageTokens(a));
  }
  const body = el("div", "sess-tops");
  if (!list.length) body.append(el("div", "sess-none", ov.top ? t("Nothing in this range.") : "…"));
  const icons = new Map((sessions?.sessions || []).map((s) => [s.app || s.agent, s.icon]));
  const names = sessStats?.agents || {};
  for (const s of list) {
    const open = sessTopOpen === s.key;
    const item = el("div", "sess-item" + (open ? " open" : ""));
    const r = el("div", "row sess sess-top");
    r.append(icon(icons.get(s.agent) || "generic"));
    const who = el("div", "who");
    // a session magpie saw only through the gateway (#2285: a Pi
    // subagent's, its file in a temp folder) has no folder and no prompt
    // unless gateway conversations are recorded: say so, not "(no prompt)"
    who.append(el("div", "name", s.title || t(s.gateway ? "(prompt not recorded)" : "(no prompt)")));
    const sub = el("div", "sub", [s.cwd ? baseName(s.cwd) : s.gateway ? t("Gateway session") : "", names[s.agent] || s.agent, s.models?.[0], ago(s.last)].filter(Boolean).join(" · "));
    sub.title = s.cwd || (s.gateway ? t("Seen only through the gateway: the agent kept no session file magpie can read. Turn on Record gateway conversations in Sessions to keep its prompts.") : "");
    who.append(sub);
    r.append(who);
    const fc = fmtCost({ cost: s.cost, unpriced: !s.priced });
    const v = sessTopBy === "cost" ? (fc || "—") : sessTopBy === "active" ? fmtDur(s.active) : fmtN(usageTokens(s));
    r.append(el("div", "v", v));
    r.onclick = () => {
      if (window.getSelection()?.toString()) return;
      sessTopOpen = open ? "" : s.key;
      const had = sessFull.get(s.key);
      if (!open && (!had || had.error)) {
        sessFull.set(s.key, "…");
        api("sessions/one?key=" + encodeURIComponent(s.key) + "&effort=0").then((full) => sessFull.set(s.key, full), (e) => sessFull.set(s.key, { error: e.message }))
          .then(() => { if (sessTopOpen === s.key && view === "usage" && usageTab === "sessions") renderSessTop(); });
      }
      renderSessTop();
    };
    item.append(r);
    if (open) {
      const full = sessFull.get(s.key);
      item.append(!full || full === "…" ? el("div", "sess-detail sess-wait", t("Reading the session…")) : full.error ? el("div", "sess-detail sess-wait", full.error) : sessionDetail(full));
    }
    body.append(item);
  }
  box.append(body);
}

// the ways a session's shape is told, and the one shown
const SESS_SHAPES = [["messages", "Messages"], ["minutes", "Length"], ["autonomy", "Tool calls"]];
let sessShapeBy = "messages";
try { const v = localStorage.getItem("magpie.sessShape"); if (SESS_SHAPES.some(([id]) => id === v)) sessShapeBy = v; } catch {}

// renderSessShape counts the range's sessions by how long they ran: by
// messages, by minutes at work, or by tool calls a prompt
function renderSessShape() {
  const box = $("#sessShape");
  const ov = sessOver || {};
  box.replaceChildren();
  box.classList.toggle("stale", sessOverAt !== sessOverQ());
  const sh = ov.shape?.[sessShapeBy];
  const head = sessCardHead("Session shape");
  const seg = sessSegs(SESS_SHAPES, sessShapeBy, (id) => {
    sessShapeBy = id;
    try { localStorage.setItem("magpie.sessShape", id); } catch {}
    renderSessShape();
  });
  head.append(seg, el("span", "grow"), el("span", "tz", sh ? t(sh.total === 1 ? "{n} session" : "{n} sessions", { n: fmtN(sh.total) }) : ""));
  box.append(head);
  slide(seg, "sessShape");
  if (!sh?.total) return box.append(el("div", "sess-none", ov.shape ? t("Nothing in this range.") : "…"));
  const label = (i) => {
    const lo = sh.edges[i], hi = sh.edges[i + 1];
    if (sessShapeBy === "autonomy" && lo === 0) return "<1";
    const r = hi == null ? lo + "+" : hi - 1 === lo ? String(lo) : `${lo}–${hi - 1}`;
    return sessShapeBy === "minutes" ? t("{r}m", { r }) : r;
  };
  const what = { messages: "{r} messages", minutes: "{r} minutes at work", autonomy: "{r} tool calls a prompt" }[sessShapeBy];
  const peak = Math.max(1, ...sh.counts);
  const bars = el("div", "sess-shape");
  sh.counts.forEach((c, i) => {
    const col = el("div", "col");
    const pct = Math.round(100 * c / sh.total);
    col.title = t(what, { r: label(i) }) + " · " + t(c === 1 ? "{n} session" : "{n} sessions", { n: fmtN(c) }) + ` (${pct}%)`;
    // a bar as tall as its share of the busiest bin, on a baseline; an
    // empty bin a stub, so no grey column reads as a bar of its own
    const plot = el("div", "plot");
    const fill = el("i", c ? "" : "none");
    fill.style.height = c ? `max(4px, calc((100% - 20px) * ${(c / peak).toFixed(3)}))` : "";
    plot.append(el("b", c ? "" : "zero", fmtN(c)), fill);
    // the busiest bin in full, when one is busiest
    col.classList.toggle("peak", c === peak && c > 0 && sh.counts.filter((n) => n === peak).length === 1);
    col.append(plot, el("span", "", label(i)));
    bars.append(col);
  });
  box.append(bars);
  // what the two axes are, said plainly
  const axis = { messages: "messages in a session, prompts and replies", minutes: "minutes a session was at work", autonomy: "tool calls the agent made on its own for each prompt" }[sessShapeBy];
  const foot = el("div", "sess-card-foot");
  foot.append(el("span", "", t("Across: {axis} · Height: sessions", { axis: t(axis) })));
  box.append(foot);
}

// the colours of the kinds of tool, as the calls are told apart
const TOOL_CATS = { Bash: "#e0823d", Edit: "#4f8cf0", Read: "#2fb087", Write: "#9b6cf0", Grep: "#e0608f", Glob: "#d4a72c", Task: "#35a9c7", Tool: "#7c83f2", Other: "#9aa0a8" };
const toolColor = (c) => TOOL_CATS[c] || TOOL_CATS.Other;
// a kind's name, as its tools are named, "Other" aside
const toolKind = (c) => c === "Other" ? t("Other") : c;
function toolDot(c) {
  const d = el("i", "dot");
  d.style.background = toolColor(c);
  return d;
}

// renderSessTools is what the sessions called their tools for: the most
// called, by kind, and week by week
function renderSessTools() {
  const box = $("#sessTools");
  const tu = sessOver?.tools;
  box.replaceChildren();
  box.classList.toggle("stale", sessOverAt !== sessOverQ());
  const head = sessCardHead("Tool use");
  head.append(el("span", "grow"));
  if (tu?.calls) head.append(el("span", "tz", t("{n} calls", { n: fmtN(tu.calls) }) + " · " + t(tu.sessions === 1 ? "{n} session" : "{n} sessions", { n: fmtN(tu.sessions) })));
  box.append(head);
  if (!tu?.calls) return box.append(el("div", "sess-none", tu ? t("No tool calls in this range.") : "…"));
  const cols = el("div", "sess-tools-cols");

  // the most called, each with its kind's dot, calls, sessions and share
  const top = el("div", "sess-bars tools");
  const peak = Math.max(1, ...tu.top.map((x) => x.calls));
  for (const x of tu.top) {
    const r = el("div", "sess-bar tool");
    r.title = `${x.name} · ${toolKind(x.category)}`;
    const n = el("span", "n");
    n.append(toolDot(x.category), el("span", "", x.name));
    const track = el("span", "track");
    const fill = el("i");
    fill.style.width = Math.max(1.5, 100 * x.calls / peak).toFixed(1) + "%";
    fill.style.background = toolColor(x.category);
    track.append(fill);
    r.append(n, track, el("span", "v", fmtN(x.calls)), el("span", "s", t(x.sessions === 1 ? "{n} session" : "{n} sessions", { n: fmtN(x.sessions) })),
      el("span", "p", Math.round(100 * x.calls / tu.calls) + "%"));
    top.append(r);
  }
  cols.append(top);
  queueMicrotask(() => sessLineUp(top));

  const side = el("div", "sess-tools-side");
  // by kind: one bar of every call, and each kind's count
  const mix = el("div", "sess-mix");
  const kinds = el("div", "sess-kinds");
  for (const c of tu.categories) {
    const seg = el("i");
    seg.style.flexGrow = c.calls;
    seg.style.background = toolColor(c.name);
    seg.title = `${toolKind(c.name)} · ${t("{n} calls", { n: fmtN(c.calls) })} (${Math.round(100 * c.calls / tu.calls)}%)`;
    mix.append(seg);
    const k = el("span", "kind");
    k.title = seg.title;
    k.append(toolDot(c.name), el("span", "", toolKind(c.name)), el("b", "", fmtN(c.calls)));
    kinds.append(k);
  }
  side.append(mix, kinds);

  // week by week, the last sixteen, each kind stacked
  const weeks = tu.weeks.slice(-16);
  if (weeks.length > 1) {
    side.append(el("div", "sess-sub", t("By week")));
    const order = tu.categories.map((c) => c.name);
    const total = (w) => Object.values(w.calls).reduce((a, b) => a + b, 0);
    const wpeak = Math.max(1, ...weeks.map(total));
    const bars = el("div", "sess-weeks");
    for (const w of weeks) {
      const bar = el("div", "bar");
      const n = total(w);
      bar.title = t("week of {label}", { label: sessDay(sessDate(w.start)) }) + " · " + t("{n} calls", { n: fmtN(n) });
      const stack = el("div", "stack");
      stack.style.height = (n ? Math.max(2, 100 * n / wpeak) : 0).toFixed(1) + "%";
      for (const c of order) {
        if (!w.calls[c]) continue;
        const part = el("i");
        part.style.flexGrow = w.calls[c];
        part.style.background = toolColor(c);
        stack.append(part);
      }
      bar.append(stack);
      bars.append(bar);
    }
    const labels = el("div", "sess-weeks-labels");
    labels.append(el("span", "", sessDay(sessDate(weeks[0].start))), el("span", "", sessDay(sessDate(weeks[weeks.length - 1].start))));
    side.append(bars, labels);
  }
  cols.append(side);
  box.append(cols);
}

// renderSessSkills lists the skills the sessions called up, the most first
function renderSessSkills() {
  const box = $("#sessSkills");
  const su = sessOver?.skills;
  box.replaceChildren();
  box.classList.toggle("stale", sessOverAt !== sessOverQ());
  const head = sessCardHead("Top skills");
  head.append(el("span", "grow"));
  if (su?.calls) head.append(el("span", "tz", t("{n} calls", { n: fmtN(su.calls) }) + " · " + t(su.count === 1 ? "{n} skill" : "{n} skills", { n: fmtN(su.count) })));
  box.append(head);
  if (!su?.calls) return box.append(el("div", "sess-none", su ? t("No skill was called up in this range.") : "…"));
  const names = sessStats?.agents || {};
  const peak = Math.max(1, ...su.top.map((x) => x.calls));
  const body = el("div", "sess-skills");
  for (const x of su.top) {
    const r = el("div", "sess-skill");
    const line = el("div", "line");
    const track = el("span", "track");
    const fill = el("i");
    fill.style.width = Math.max(1.5, 100 * x.calls / peak).toFixed(1) + "%";
    track.append(fill);
    line.append(el("span", "n", x.name), track, el("span", "v", fmtN(x.calls)));
    const agents = Object.entries(x.agents || {}).sort((a, b) => b[1] - a[1]);
    const share = agents.map(([a, c]) => `${names[a] || a} ${Math.round(100 * c / x.calls)}%`).join(" · ");
    const where = (x.projects || []).map((p) => baseName(p.name)).join(", ");
    const sub = el("div", "sub", [t(x.sessions === 1 ? "{n} session" : "{n} sessions", { n: fmtN(x.sessions) }),
      x.last ? t("last {when}", { when: sessDay(sessDate(x.last)) }) : "", share, where].filter(Boolean).join(" · "));
    sub.title = (x.projects || []).map((p) => `${p.name} · ${t("{n} calls", { n: fmtN(p.calls) })}`).join("\n");
    r.append(line, sub);
    body.append(r);
  }
  if (su.count > su.top.length) body.append(el("div", "sess-more", t("+{n} more", { n: su.count - su.top.length })));
  box.append(body);
  sessLineUp(body);
}

// every bar of a Usage list starts at one place and is one width, as a bar
// chart's do (Guanran928 on X). A row is a grid of its own (.us-bars): the
// logo, the name's column, the bar, the figures, the cost and the actions.
// Laid out one by one, each row's bar ended where its own figures began,
// so a long "… cached · hit rate" line had a short bar. The figures' columns
// are now as wide as the list's widest (--us-num, --us-cost, --us-act),
// measured here once the rows are drawn and again when the list's width
// changes; the Agents list and the hidden ones opened under it are one.
// A list with no room for the name's column, a bar of 5em and the figures
// in one line, and magpie web on a phone, puts the figures and the bar
// under the name (.us-stack): there each bar is the row's width
const USAGE_BAR_LISTS = [["#usageAgents", "#usageAgentsHid .list"], ["#usageModels"], ["#usageAccounts"], ["#usageKeys"]];
const USAGE_PHONE = "(max-width: 760px), (pointer: coarse) and (max-width: 1024px)";
// A list out of sight has no width: it stays lined up, and comes back so in
// the page's first picture, unless the page is written another way since
// (usageLook: the font, the text size, the language). Its width with its
// border, as usW is: without it every word from here was a new width.
let usageLined = "";
const usageLook = () => document.documentElement.lang + document.documentElement.style.cssText;
const usageBarsResized = new ResizeObserver((es) => {
  const seen = es.filter((e) => e.contentRect.width);
  if (seen.some(({ target: b, borderBoxSize: [box] }) => Math.abs(box.inlineSize - (b.usW || 0)) > 0.5) || seen.length && usageLined !== usageLook()) usageLineUp();
});
function usageLineUp() {
  usageLined = usageLook();
  const groups = USAGE_BAR_LISTS.map((g) => g.map((s) => $(s)).filter((b) => b?.isConnected));
  for (const b of groups.flat()) usageBarsResized.observe(b);
  lineUpBars(groups);
}
// lineUpBars lines up each group of lists as one, the Overview's and the
// year in review's (recap.js)
function lineUpBars(groups) {
  // every list's columns unset, then all read, then all set: a layout or
  // two for all of them, not one for each row
  for (const b of groups.flat()) {
    b.classList.remove("us-stack", "us-under");
    for (const v of ["--us-num", "--us-cost", "--us-act"]) b.style.removeProperty(v);
  }
  const phone = document.body.classList.contains("web") && matchMedia(USAGE_PHONE).matches;
  const set = groups.map((boxes) => {
    const w = { num: 0, cost: 0, act: 0 }, rows = [];
    let act = Infinity; // the first list's own, with another under it
    for (const b of boxes) {
      if (b === boxes[1]) act = w.act;
      b.usW = b.offsetWidth;
      if (!b.usW) continue;
      const own = [...b.querySelectorAll(".row.us-bars")];
      rows.push(...own.slice(0, 1));
      for (const r of own) {
        for (const c of r.children) {
          const k = c.classList.contains("num") ? "num" : c.classList.contains("cost") ? "cost" : getComputedStyle(c).gridColumnStart === "6" ? "act" : "";
          if (k) w[k] = Math.max(w[k], c.getBoundingClientRect().width);
        }
      }
    }
    return { boxes, w, rows, act };
  }).filter((g) => g.rows.length);
  for (const { boxes, w } of set) for (const b of boxes) for (const k in w) b.style.setProperty("--us-" + k, Math.ceil(w[k]) + "px");
  // a row wider than its list has no room for its bar's 5em
  const over = ({ rows }) => rows.some((r) => r.scrollWidth > r.clientWidth + 0.5);
  for (const g of set) {
    // the hidden rows opened under the Agents list bring a wide Unhide: where
    // only that has no room it goes under their names, so opening them
    // doesn't make each row above it taller (#2276)
    if (!phone && g.act < g.w.act && over(g)) for (const b of g.boxes) {
      b.style.setProperty("--us-act", Math.ceil(g.act) + "px");
      b.classList.add("us-under");
    }
    if (phone || over(g)) for (const b of g.boxes) {
      b.classList.remove("us-under");
      b.classList.add("us-stack");
    }
  }
}

// sessLineUp gives every row of a card of bars the columns of the widest:
// each row is a grid of its own (#3955), so each column's width is read
// with the rows at their natural width and set on the card as --sb<i>. The
// widths don't change with the window's, so a card is measured once, when
// it is first shown
const sessSeen = new ResizeObserver((es) => es.forEach((e) => { if (e.contentRect.width) { sessSeen.unobserve(e.target); sessLineUp(e.target); } }));
function sessLineUp(box) {
  if (!box.isConnected) return;
  if (!box.offsetWidth) return sessSeen.observe(box);
  const rows = [...box.querySelectorAll(box.classList.contains("sess-skills") ? ":scope > .sess-skill > .line" : ":scope > .sess-bar")];
  for (const p of [...box.style]) if (p.startsWith("--sb")) box.style.removeProperty(p);
  box.classList.add("fit");
  const w = [];
  for (const r of rows) [...r.children].forEach((c, i) => { w[i] = Math.max(w[i] || 0, c.getBoundingClientRect().width); });
  box.classList.remove("fit");
  w.forEach((x, i) => box.style.setProperty("--sb" + i, Math.ceil(x) + "px"));
}

// sessBars is a card of projects or models as bars of the tokens each took;
// a click shows that one alone, and a click on it again every one. A project
// only the other computers had (away) has no sessions here to show.
const SESS_BARS = 6;
function sessBars(box, title, items, cur, choose, { name = (v) => v, tip = name, menu, of }) {
  box.replaceChildren();
  box.append(sessCardHead(title, of));
  let shown = items.slice(0, SESS_BARS);
  const picked = cur && items.find((x) => x.v === cur);
  if (picked && !shown.includes(picked)) shown = [...shown.slice(0, SESS_BARS - 1), picked];
  // no column for costs when none of these has one
  const costs = shown.some((x) => x.cost && fmtCost(x));
  const body = el("div", "sess-bars" + (costs ? "" : " no-cost"));
  const peak = Math.max(1, ...items.map((x) => x.n));
  for (const x of shown) {
    const r = el(x.away ? "div" : "button", "sess-bar" + (x.v === cur ? " on" : "") + (x.away ? " away" : ""));
    if (!x.away) r.type = "button";
    r.title = [name(x.v) !== tip(x.v) ? tip(x.v) : "", ...(x.on || []).map(([who, n]) => who + " · " + t("{n} tokens", { n: fmtN(n) })),
      x.away ? "" : x.v === cur ? t("Click again to show every one") : t("Click to show only this")].filter(Boolean).join("\n");
    const track = el("span", "track");
    const fill = el("i");
    fill.style.width = Math.max(1.5, 100 * x.n / peak).toFixed(1) + "%";
    track.append(fill);
    const fc = x.cost ? fmtCost(x) : "";
    r.append(el("span", "n", name(x.v)), track, el("span", "v", fmtN(x.n)));
    if (costs) r.append(el("span", "c", fc || ""));
    if (!x.away) r.onclick = () => choose(x.v === cur ? "" : x.v);
    // a model's bar: its price, on a right-click
    if (menu) r.oncontextmenu = (e) => { e.preventDefault(); menu(r, x.v); };
    body.append(r);
  }
  if (!items.length) body.append(el("div", "sess-none", t("Nothing in this range.")));
  if (items.length > shown.length) body.append(el("div", "sess-more", t("+{n} more", { n: items.length - shown.length })));
  box.append(body);
  sessLineUp(body);
}

// sessSpent is a session's tokens and cost, as the two right-hand columns
// of its row: the Usage page's list and the Sessions page's (#752)
function sessSpent(s) {
  const tokens = sessTokens(s);
  const w = sessWhole(s);
  const num = el("div", "num" + (tokens ? "" : " none"));
  num.append(el("b", "", tokens ? fmtN(tokens) : "—"));
  if (tokens) num.append(el("small", "", t("{a} in · {b} out", { a: fmtN(w.input), b: fmtN(w.output) }) + (w.cache_read ? " · " + t("{n} cached", { n: fmtN(w.cache_read) }) : "")));
  const sc = sessCost(w);
  const cost = el("div", "cost" + (sc === "—" ? " none" : ""), sc);
  if (sc === "—") cost.title = t("No known price for {models}", { models: sessModelNames(w.models.map((m) => m.model)) || "—" });
  else if (w.unpriced) cost.title = t("Not counted: {models}, with no known price", { models: sessModelNames(w.models.filter((m) => !m.priced).map((m) => m.model)) });
  return [num, cost];
}

// A row of the Usage page's list: what the session spent. It opens on the
// Sessions page, where it is resumed, read in full and deleted (#752: the
// two lists were one done twice, each lacking half).
// A row opens its session on the Sessions page. With that page switched off
// (Plugins › Built-in) there is nowhere to open it, so the row unfolds the
// session's details in place, as a top session's do, instead of looking like
// a link and doing nothing when clicked (#2311, betacatZ).
function sessionItem(s) {
  const item = el("div", "sess-item");
  item.sess = s;
  const r = el("div", "row sess sess-link");
  const key = s.agent + ":" + s.id;
  const here = featuresOff.has("sessions");
  const unfolded = here && sessListOpen === key;
  r.tabIndex = 0;
  if (here) {
    r.setAttribute("role", "button");
    r.setAttribute("aria-expanded", String(unfolded));
  } else {
    r.setAttribute("role", "link");
    r.title = t("Open in Sessions");
  }
  r.append(icon(s.icon || "generic"));
  const who = el("div", "who");
  who.append(el("div", "name", s.title || t("(no prompt)")));
  const sub = el("div", "sub", [s.cwd ? baseName(s.cwd) : "", sessModelsText(s), ago(s.last)].filter(Boolean).join(" · "));
  sub.title = [s.cwd, ...(s.via || []).map(viaText)].filter(Boolean).join("\n");
  if (s.wsl) sub.prepend(wslBadge(s), " ");
  for (const l of [...(s.labels || [])].reverse()) sub.prepend(el("span", "sm-label", l), " ");
  who.append(sub);
  r.append(who, ...sessSpent(s));
  const go = el("span", "sess-go");
  go.append(svg(here ? CHEV : CHEV_R, 12, 1.6));
  if (unfolded) go.classList.add("up");
  r.append(go);
  const open = (e) => {
    if (window.getSelection()?.toString()) return;
    if (!featuresOff.has("sessions")) return magpie.call("sessions", "reveal", s, e);
    // Sessions is switched off: there is no page to open it on
    sessListOpen = sessListOpen === key ? "" : key;
    // one open at a time: the one that was folds
    for (const o of item.parentElement?.querySelectorAll(":scope > .sess-item.open") || []) if (o !== item) o.replaceWith(sessionItem(o.sess));
    const next = sessionItem(s);
    item.replaceWith(next);
    next.querySelector(".row.sess").focus({ preventScroll: true });
  };
  r.onclick = open;
  r.onkeydown = (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); open(e); } };
  item.append(r);
  if (unfolded) {
    item.classList.add("open");
    item.append(sessionDetail(s));
  }
  return item;
}

function sessionDetail(s) {
  const d = el("div", "sess-detail");
  const line = (label, value, extra) => {
    const l = el("div", "sess-line");
    l.append(el("span", "k", label));
    const v = el("span", "v", value);
    l.append(v);
    if (extra) l.append(extra);
    d.append(l);
  };
  line(t("Time"), stamp(s.start) + " – " + stamp(s.last));
  if (s.wsl) line("WSL", s.wsl);
  if (s.cwd) line(t("Folder"), s.cwd);
  line(t("Session ID"), s.id, copyBtn(s.id, t("Session id")));
  if (s.resume) {
    const code = el("code", "", s.resume);
    const l = el("div", "sess-line");
    l.append(el("span", "k", t("Resume")), code, copyBtn(s.resume, t("Resume command")));
    d.append(l);
  }
  sessUsageDetail(d, s, line);
  if (s.path) line(t("File"), s.path);
  return d;
}

// All sessions: the Sessions page, on the agent picked here if one is
$("#sessAll").onclick = (e) => magpie.call("sessions", "reveal", sessAgent === "all" ? {} : { agent: sessAgent }, e);
// Search filters once typing pauses, at Enter, and never while an input
// method is still composing its words (suetfungsit on X: pinyin filtered
// a long history before its characters were picked)
{
  const q = $("#sessQ");
  let typing = 0, composing = false;
  const by = () => { clearTimeout(typing); if (sessQuery === q.value) return; sessQuery = q.value; if (sessions) renderSessions(); };
  const later = () => { clearTimeout(typing); typing = setTimeout(by, 200); };
  q.oninput = (e) => { if (e.isComposing || composing) clearTimeout(typing); else later(); };
  q.addEventListener("compositionstart", () => { composing = true; clearTimeout(typing); });
  q.addEventListener("compositionend", () => { composing = false; later(); });
  q.onkeydown = (e) => {
    if (e.isComposing || e.keyCode === 229) return; // the input method's own Enter or Escape
    if (e.key === "Enter") by();
    else if (e.key === "Escape" && q.value) { e.stopPropagation(); q.value = ""; by(); }
  };
}

// ---------- settings ----------
//
// Three choices (palette, language, what the tray icon opens) and the facts
// people come looking for:
// the version, where magpie keeps its files, the gateway's address.

// The Usage page reads its numbers again while it is looked at, as often as
// the reader says — off, or every 5 s to half an hour (a request through the
// gateway shows within that; the subscriptions' windows each minute at most, the
// vendors' answers being cached behind them, and the sessions each 15 s) —
// redrawn only on a change. The button beside it reads them now. The longer
// ones are for a page left open all day (114514 on Discord).
const USAGE_EVERY = [[0, "Off"], [5, "5 s"], [10, "10 s"], [30, "30 s"], [60, "1 min"], [300, "5 min"], [900, "15 min"], [1800, "30 min"]];
let usageEvery = 5; // seconds; 0 is off
try {
  const v = localStorage.getItem("magpie.usageEvery");
  if (USAGE_EVERY.some(([n]) => String(n) === v)) usageEvery = Number(v);
} catch {}
let usageLast = 0, usageReadAt = 0, sessionsAt = 0, quotasAsked = 0;

function renderUsageEvery() {
  const cur = USAGE_EVERY.find(([n]) => n === usageEvery);
  const b = $("#usageEvery");
  b.replaceChildren(el("span", "", t(cur[1])), svg(CHEV, 11, 1.6));
  b.classList.toggle("live", usageEvery > 0); // a phone's dot: it reads again by itself
  b.title = t("Refresh every");
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, USAGE_EVERY.map(([n, name]) => ({ v: String(n), name: t(name), note: "" })), String(usageEvery), (v) => {
      usageEvery = Number(v);
      try { localStorage.setItem("magpie.usageEvery", v); } catch {}
      usageLast = performance.now();
      renderUsageEvery();
    }, "Refresh every", "sess-menu");
  };
  const r = $("#usageReload");
  // on the Overview it reads the allowances again too (#486: they had a
  // Refresh of their own beside it)
  const what = usageTab === "usage" ? t("Refresh now, the allowances too; a Claude account's is read by running Claude Code's own /usage") : t("Refresh now");
  r.title = usageReadAt ? what + " · " + t("Updated {time}", { time: new Date(usageReadAt).toLocaleTimeString(intlLang(), { ...hourClock() }) }) : what;
  r.setAttribute("aria-label", t("Refresh now"));
  r.onclick = async () => {
    r.classList.add("busy");
    try { await refreshUsage(true); } finally { r.classList.remove("busy"); r.blur(); }
  };
}

// refreshUsage reads what the tab shown draws; now is the reader asking, which
// reads the page it is on too, and the sessions and the allowances.
// A read that outlives its interval must not have another started behind it:
// one is in flight at a time, and a read asked for while one is (the timer, or
// the reader's button, which may not be swallowed) is served when it is done,
// the reader's own if either asked for it. The promise covers that second read
// too, so the button turns while the reader's own is still to come.
let usageFlight = null, usageQueued = false, usageQueuedNow = false;
// usageDrawn: the tab shown has its figures on the page already, which a
// quiet read (refreshUsage) only replaces when they changed
function usageDrawn() {
  if (usageTab === "sessions") return !!(sessions && sessStats);
  if (usageTab === "requests") return !!ledger;
  if (usageTab === "context") return true; // loadContext keeps what it drew when nothing changed
  return !!usage && !$("#view-usage").classList.contains("loading");
}
function refreshUsage(now = false) {
  usageLast = performance.now();
  if (usageFlight) {
    usageQueued = true;
    usageQueuedNow = usageQueuedNow || now;
    return usageFlight; // this promise includes the queued read
  }
  const run = async (want) => {
    try {
      pinNow();
      if (usageTab === "sessions") {
        if (sessions && (want || performance.now() - sessionsAt > 15e3)) { sessionsAt = performance.now(); await loadSessions(); }
        // a first read that failed is read again, by the timer or the
        // reload: nothing else asked again, and the page stayed on its
        // skeleton until it was opened anew
        else if (!sessions || !sessStats) await loadSessions();
      } else if (usageTab === "requests") {
        // the newest page takes the requests as they come; an older one stays put
        if (ledger && (want || !ledOffset)) await loadLedger(true);
      } else if (usageTab === "context") {
        await window.loadContext?.();
      } else {
        // the reader asking reads the allowances afresh, a Claude account's by
        // running Claude Code's own /usage (the backend runs it at most once in 30s)
        let q = null;
        if (want) { quotasAsked = performance.now(); q = quotasAll(); }
        else if (usage && performance.now() - quotasAsked > 60e3) { quotasAsked = performance.now(); loadQuotas(); }
        if (usage) {
          const p = period, v = usageVia, k = usageKey(), read = ++usageRead;
          const u = await readOnce("usage?period=" + encodeURIComponent(p) + usageViaQ() + usageZoneQ());
          if (read === usageRead && view === "usage" && usageTab === "usage" && p === period && v === usageVia) {
            usageFor = k;
            if (JSON.stringify(u) !== JSON.stringify(usage)) { usage = u; renderUsage(); }
            // this read claimed the newest one: a pick it superseded had put the
            // skeleton up, and the figures on hand are what ends it
            else if ($("#view-usage").classList.contains("loading")) renderUsage();
          }
        }
        await q;
      }
      usageReadAt = Date.now();
      renderUsageEvery();
    } catch {}
  };
  const flight = Promise.resolve().then(() => run(now)).then(() => {
    if (usageFlight !== flight) return;
    usageFlight = null;
    if (!usageQueued) return;
    const want = usageQueuedNow;
    usageQueued = usageQueuedNow = false;
    // one more read, the reader's own if either asked for it
    return refreshUsage(want);
  });
  usageFlight = flight;
  usageReading(flight, $("#usageReload"));
  return flight;
}
renderUsageEvery();
// the refresh is looked at each second only while the page is in sight: a
// look with nothing to do wakes the web content process all the same
// (#3185), so out of sight there is none until it is shown again
let usageSecond = 0;
function usageTicks() {
  if ($("#view-usage").hidden || document.hidden) { clearInterval(usageSecond); usageSecond = 0; return; }
  usageSecond ||= setInterval(() => {
    if ($("#view-usage").hidden || document.hidden) return usageTicks();
    if (!usageEvery || view !== "usage" || document.querySelector(".pop:not([hidden])")) return;
    if (performance.now() - usageLast >= usageEvery * 1000) refreshUsage();
  }, 1000);
}
new MutationObserver(usageTicks).observe($("#view-usage"), { attributes: true, attributeFilter: ["hidden"] });
document.addEventListener("visibilitychange", usageTicks);
window.addEventListener("focus", usageTicks);
usageTicks();
// opened from the tray panel's Usage tab: on the Requests of one provider or agent
if (mode === "window" && params.get("view") === "usage") {
  // An explicit destination takes precedence over the remembered tab.
  const tab = params.get("tab");
  if (tab === "requests" || tab === "usage") usageTab = tab;
  usageReviewAsked = tab === "usage" && params.get("recap") === "1";
  // a total in the menu bar opens the Overview at its period
  const per = params.get("period");
  if (keptPeriod(per)) period = per;
  quotaFocus = usageTab === "usage" ? (params.get("card") || params.get("provider") || "") : "";
  usagePeek = quotaFocus;
  quotaFocusUntil = performance.now() + 5000;
  ledProvider = params.get("provider") || "";
  ledAgent = params.get("agent") || "";
  ledPurpose = params.get("purpose") || "";
  ledComputer = params.get("computer") || "";
  const v = params.get("via") || "";
  ledVia = v === "through" || v === "direct" || v === "reported" ? v : "";
  // a way in, not the reader's pick: they go once the Requests are left
  for (const [k, x] of [["provider", ledProvider], ["agent", ledAgent], ["purpose", ledPurpose], ["computer", ledComputer], ["via", ledVia]]) if (x) ledLent.add(k);
  const u = new URL(location.href);
  for (const k of ["tab", "provider", "agent", "computer", "card", "purpose", "via", "period", "recap"]) u.searchParams.delete(k);
  history.replaceState(null, "", u);
}

// The tray panel's Allowances tab leaves out what this page hides
// (onkashiko on X): cards are the ones it draws from list (the quotas as
// read), in this page's order, the cards hidden left out before a key's
// balance is put on its plan's card (keyCards), as the Overview has it, so
// a plan hidden leaves its balance and a balance hidden leaves its plan's
// card without it, and their hidden rows gone, but for what peek asks for;
// gone says whether this page hides a vendor's every card, which the
// panel's Arrange calls hidden, for list as read or as keyCards puts it
// (never one it has no card of);
// away is the vendors the panel leaves out, those and the ones its own
// Arrange hid (hidden). An account with nothing to show (quotaSilent) is a
// card only beside another of its provider that the tab draws as one: not
// a balance, drawn as a line, nor one turned off. Here, not in the core,
// as page.js is in every window.
function panelPageCut(list, peek = () => false, hidden = new Set()) {
  const hid = hiddenCards();
  const every = sharedBalances(list || []);
  list = every.filter((q) => !quotaSilent(q));
  // only what this page hid: a vendor left with no card for another reason
  // isn't, as Show could bring nothing back (FakeshadowzZ on X)
  const gone = (p) => list.some((q) => q.provider === p) && list.every((q) => q.provider !== p || cardHideKeys(q).every((k) => hid.has(k)));
  const kept = besideShown(every.filter((q) => !hid.has(cardHideKey(q)) || peek(q)), quotaSilent, (q) => !q.off && (q.windows?.some((w) => !w.modelsOff) || q.error && !q.balance));
  // a row hidden first: a balance it repeated is the card's to tell then
  const cards = byUsageOrder(keyCards(kept.map(withoutHiddenRows))).sort(remoteLast);
  const peeked = (p) => list.some((q) => q.provider === p && peek(q));
  const away = new Set(list.map((q) => q.provider).filter((p) => (hidden.has(p) || gone(p)) && !peeked(p)));
  return { gone, away, cards };
}

// remoteLast: the Allowances tab's order: this computer's cards, then
// those of a Remote magpie that couldn't be read (its own card, why), then
// each read one's, under its name (panelFrom)
const fromRank = (q) => !q.from ? 0 : q.provider.includes("/") ? 2 : 1;
const remoteLast = (a, b) => fromRank(a) - fromRank(b);
// panelFrom: where the Allowances tab puts a card's group or balance: a
// Remote magpie's in a section of that computer's, under its name
// (huige545 on X), its groups named as on its Usage card (fromName); the
// remote's own card, saying why nothing was read, is named for it already
function panelFrom(box, q) {
  const r = q.from && q.provider.includes("/") && q.provider.split("/")[0];
  if (!r) return box;
  let sec = [...box.children].find((c) => c.dataset.from === r);
  if (!sec) {
    sec = box.appendChild(el("div", "pq-remote"));
    sec.dataset.from = r;
    const head = el("div", "pq-gh pq-rh");
    head.append(icon("magpie"), el("span", "pq-gn", q.from));
    sec.append(head);
  }
  return sec;
}

// usageCardsHidden with a vendor's every card shown again, for the panel's
// Arrange showing one this page hid
function cardsShownFor(p) {
  return (state.settings.usageCardsHidden || []).filter((k) => k.split("|")[0] !== p);
}

// The Usage cards' packing, moved from app.js (its renderQuotas calls
// packUsageNow once this file has run)
// packUsage lays the Usage cards in 260px columns, each card to the column
// that ends highest (#860), as tall as what it holds (jen_celeus on X).
// USAGE_NARROW: the narrowest a card is read at, in the columns Settings
// asks for.
const USAGE_MIN = 260, USAGE_NARROW = 125, USAGE_GAP = 7;
// usagePacked: how the cards stand: n columns, of the most and least that fit
// the width, for these keys; set: Settings' own number; hs: the heights they
// are packed at; from: the width and the heights n was chosen by, before a
// card was opened or folded (null while cards were still to come); tall:
// each card's height as packed, and each part's of a card held taller than
// it is; away: the page has been out of sight since.
let usagePacked = null, usagePackFrame = 0;
// to the 1/64px both engines lay out in: a box's place on the screen puts
// 95.00003 for 95 in WebKit, and a card gained a row
const usageTallOf = (e) => Math.round(e.getBoundingClientRect().height * 64) / 64;
// usageTall: each card's height as last drawn in full, by its key, kept
// for the next start (magpie.usageCardTall). A card still
// waiting on its read or its curve (usageWaiting) is packed and
// held at least that tall, so the cards come in without the page around
// them moving (liuzhengdong99 on X: 先按固定高度占位、数据回来再填内容).
let usageTall = {}, usageTallSave = 0;
try { usageTall = JSON.parse(localStorage.getItem("magpie.usageCardTall") || "{}") || {}; } catch {}
for (const k in usageTall) if (!(usageTall[k] > 0)) delete usageTall[k];
// still to come for a card: an account the gateway is reading yet
// (X-Magpie-Reading, asked again), or its curve before the history's
// first answer (quotasReading, quotaHistV in app.js; history that never
// comes leaves the card as tall as it was)
function usageWaiting(k) {
  const subs = (quotas || []).filter((q) => q.provider === k);
  return quotasReading && subs.some((q) => q.error) || !quotaHistV && quotaRange !== "off" && subs.some((q) => !q.error && q.windows?.length);
}
function usageWaits(cards, hs) {
  const held = cards.map(() => false);
  let moved = false;
  cards.forEach((c, i) => {
    const k = c.dataset.key, was = usageTall[k];
    if (!k) return;
    if (usageWaiting(k)) {
      if (was > hs[i]) { hs[i] = was; held[i] = true; }
    } else if (was !== Math.ceil(hs[i])) {
      usageTall[k] = Math.ceil(hs[i]);
      moved = true;
    }
  });
  if (moved) usageTallKeep();
  return held;
}
function usageTallKeep() {
  if (!usageTallSave) usageTallSave = setTimeout(() => {
    usageTallSave = 0;
    const keys = Object.keys(usageTall);
    for (const k of keys.slice(0, Math.max(0, keys.length - 200))) delete usageTall[k];
    try { localStorage.setItem("magpie.usageCardTall", JSON.stringify(usageTall)); } catch {}
  }, 1000);
}
function packUsage() {
  const list = $("#subscriptionUsage");
  if (usagePackFrame) { cancelAnimationFrame(usagePackFrame); usagePackFrame = 0; }
  if (!list || list.classList.contains("sorting")) return;
  const cards = [...list.children], width = list.clientWidth;
  if (!width || !cards.length) {
    // out of sight: the grid as it is without packing, packed once it shows
    list.classList.remove("packed", "slim");
    list.style.gridTemplateColumns = "";
    for (const c of cards) { c.style.gridArea = ""; c.style.minHeight = ""; }
    usagePacked = null;
    return;
  }
  // sorted: a drag keeps the columns it was shown in
  const keys = cards.map((c) => c.dataset.key || "").sort().join();
  // as many columns as Settings asks for (cardColumns), narrow ones too, or
  // as many as fit whole; one fewer where a tall card leaves the others'
  // empty, but two that fit stay two (VIDDsys39 on X)
  const min = cardColumns ? USAGE_NARROW : USAGE_MIN;
  const most = Math.max(1, Math.min(cards.length, cardColumns || cards.length, Math.floor((width + USAGE_GAP) / (min + USAGE_GAP))));
  const least = cardColumns || most < 3 ? most : most - 1;
  const place = (n, hs) => {
    const { at, ends } = usagePlace(n, hs);
    const tall = Math.max(...ends) - USAGE_GAP;
    // what stands empty under the columns' ends, by the columns' width
    const empty = ends.reduce((s, e) => s + tall - (e - USAGE_GAP), 0) * (width - (n - 1) * USAGE_GAP) / n;
    return { n, at, tall, empty };
  };
  let held = [], own = [], stood = 0;
  const heights = (n) => {
    for (const c of cards) if (c.style.minHeight) c.style.minHeight = "";
    fitQuota([...list.querySelectorAll(".quota-windows")]);
    own = cards.map(usageTallOf);
    const hs = [...own];
    held = usageWaits(cards, hs);
    stood = n;
    return foldedHeights(cards, hs, n);
  };
  const columns = (n) => {
    list.style.gridTemplateColumns = `repeat(${n}, minmax(0, 1fr))`;
    list.classList.toggle("slim", !!cardColumns && n > 1 && (width + USAGE_GAP) / n - USAGE_GAP < USAGE_MIN);
  };
  const was = usagePacked && usagePacked.most === most && usagePacked.least === least && usagePacked.keys === keys && list.classList.contains("packed") ? usagePacked : null;
  const high = (p) => p.at.map(([, , h]) => h).join();
  const tried = new Map();
  let best, from = was?.from || null;
  if (was && (!was.away || from?.width === width)) {
    // the same cards, as many columns fitting: the columns as they are, a
    // fixed number's narrower or wider with the window
    if (cardColumns) columns(was.n);
    best = place(was.n, heights(was.n));
    // back on the page the number is chosen anew, unless the cards are as
    // tall as when it was: the same would come out
    if (was.away && from.hs !== high(best)) { tried.set(was.n, best); best = null; }
  }
  if (!best) {
    list.classList.remove("packed");
    for (const c of cards) if (c.style.gridArea) c.style.gridArea = "";
    // while cards are still to come, the columns they were last seen
    // whole in ("#" + how many fit): the heights kept are that width's
    const waits = cards.some((c) => usageWaiting(c.dataset.key)), kept = usageTall["#" + most];
    const by = [];
    for (let n = most; n >= least; n--) if (!(waits && kept && n !== kept && kept >= least && kept <= most)) by.push(n);
    // the number they were last seen in is measured last: chosen again, as
    // it mostly is, the cards stand in it already
    const last = was?.n || kept;
    for (const n of [...by].sort((a, b) => (a === last) - (b === last))) {
      if (tried.has(n)) continue;
      columns(n);
      tried.set(n, place(n, heights(n)));
    }
    for (const n of by) {
      const p = tried.get(n);
      if (!best || p.tall <= best.tall * 1.3 && p.empty < best.empty * 0.6) best = p;
    }
    // measured again if they stand in another: a count beside its name or
    // under it is the width's
    if (stood !== best.n) {
      columns(best.n);
      best = place(best.n, heights(best.n));
    }
    from = waits ? null : { width, hs: high(best) };
  }
  if (!cardColumns && !held.some(Boolean) && !cards.some((c) => usageWaiting(c.dataset.key)) && usageTall["#" + most] !== best.n) { usageTall["#" + most] = best.n; usageTallKeep(); }
  const shut = usageShut(cards), tall = new Map(), stands = cards.map((c, i) => c.dataset.folded == 1 || shut || held[i]);
  cards.forEach((c, i) => {
    tall.set(c, stands[i] ? best.at[i][2] : own[i]);
    if (stands[i]) for (const part of c.children) tall.set(part, usageTallOf(part));
  });
  usagePacked = { most, least, keys, n: best.n, set: cardColumns, width, hs: high(best), from, tall };
  list.classList.add("packed");
  best.at.forEach(([c, top, h], i) => {
    const area = `${top + 1} / ${c + 1} / span ${Math.max(1, h)} / span 1`;
    if (cards[i].style.gridArea !== area) cards[i].style.gridArea = area;
    const min = stands[i] ? h + "px" : "";
    if (cards[i].style.minHeight !== min) cards[i].style.minHeight = min;
  });
  // the cards drawn anew or moved to another column: the one being read
  // stays where it was on the screen
  followPin($("#view-usage"));
}
// foldedHeights: in columns a folded card as tall as the tallest folded one
// of one account, or whole rows of it when none is open (usageShut) so the
// grid lines up; one column has nothing to line up. An open card (or
// multi-account card with All N accounts open or in a mixed grid, #10797)
// stays as tall as itself (jen_celeus on X)
function foldedHeights(cards, hs, n) {
  if (n === 1) return hs;
  const row = Math.max(0, ...hs.filter((h, i) => cards[i].dataset.folded == 1)) + USAGE_GAP;
  const shut = usageShut(cards);
  return hs.map((h, i) => shut || cards[i].dataset.folded == 1 ? Math.ceil((h + USAGE_GAP) / row - .01) * row - USAGE_GAP : h);
}
// usageShut: whether some card is folded to a row and none is open; one with
// nothing to fold (a plan alone, an error, keys) isn't open
function usageShut(cards) {
  return cards.some((c) => c.dataset.folded == 1) && cards.every((c) => c.dataset.folded || !c.querySelector('.quota-acct-fold[aria-expanded="true"]'));
}
// usagePlace packs heights hs into n columns: [column, top, height] each
function usagePlace(n, hs) {
  const ends = Array(n).fill(0), at = [];
  for (const h of hs.map(Math.ceil)) {
    // the leftmost of those ending within a pixel of the highest
    const low = Math.min(...ends), c = ends.findIndex((e) => e <= low + 1);
    at.push([c, ends[c], h]);
    ends[c] += h + USAGE_GAP;
  }
  return { at, ends };
}
// usageLayout: dragCards' layout for the packed Usage cards
function usageLayout(rects) {
  const list = $("#subscriptionUsage");
  const n = usagePacked?.n;
  if (!n || !list?.classList.contains("packed")) return null;
  const hs = rects.map((r) => r.height), now = usagePlace(n, hs).at;
  const left = [];
  now.forEach(([c], i) => { left[c] ??= rects[i].left; });
  if (left.length < n || left.includes(undefined)) return null;
  const top0 = rects[0].top - now[0][1];
  return (order) => {
    const at = [];
    usagePlace(n, order.map((i) => hs[i])).at.forEach(([c, top], k) => { at[order[k]] = { left: left[c], top: top0 + top }; });
    return at;
  };
}

// creditDays: what a window used each day of the period, from magpie's
// readings of the meter (a day before the first is unknown, not nothing).
// named: the window's name by the head, for a card with several.
function creditDays(daily, named) {
  const box = el("div", "credit-days");
  const { since, days, window: pool, unit } = daily;
  const by = new Map(days.map((d) => [d.day, d.used]));
  const key = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
  const today = new Date();
  today.setHours(12, 0, 0, 0);
  // the period's days, the first from when counting began for All, a
  // picked range's own (#1492), its last 120 at most
  const range = periodDays(period);
  const last = range ? dayOfKey(range.to) : today;
  let n = range ? Math.round((last - dayOfKey(range.from)) / 864e5) + 1 : { today: 1, "last:24h": 2, "7d": 7, "30d": 30 }[period] || (/^last:(\d+)h$/.test(period) ? Math.ceil(+period.slice(5, -1) / 24) + 1 : 0);
  if (!n) n = Math.round((today - new Date(since + "T12:00:00")) / 864e5) + 1;
  n = Math.min(120, Math.max(1, n));
  const list = [];
  for (let i = n - 1; i >= 0; i--) {
    const d = new Date(last);
    d.setDate(d.getDate() - i);
    list.push({ day: key(d), date: d, used: by.get(key(d)) || 0, known: key(d) >= since });
  }
  const num = (v) => { try { if (unit) return new Intl.NumberFormat(intlLang(), { style: "currency", currency: unit.toUpperCase() }).format(v); } catch {} return (Math.round(v * 100) / 100).toLocaleString(intlLang()); };
  const dayName = (d) => d.toLocaleDateString(intlLang(), { month: "short", day: "numeric" });
  const sum = list.reduce((a, d) => a + d.used, 0);
  const head = el("div", "cd-head");
  const name = el("span", "", t(unit ? "Spent per day" : "Credits used per day") + (named && pool ? " · " + t(pool) : ""));
  name.title = t("Counted from magpie's readings of the vendor's meter, since {date}: what is used while magpie isn't reading it is counted on the day it next does", { date: dayName(new Date(since + "T12:00:00")) });
  head.append(name, el("b", "", n > 1 ? t("{n} in {days} days", { n: num(sum), days: n }) : range && range.to !== key(today) ? t("{n} on {date}", { n: num(sum), date: dayName(last) }) : t("{n} today", { n: num(sum) })));
  box.append(head);
  if (n > 1) {
    const bars = el("div", "cd-bars");
    const peak = Math.max(...list.map((d) => d.used), 0);
    for (const d of list) {
      const b = el("span", "cd-day" + (d.known ? "" : " unknown"));
      const fill = el("i");
      fill.style.height = d.known && peak ? Math.max(d.used ? 6 : 0, 100 * d.used / peak).toFixed(1) + "%" : "0%";
      b.append(fill);
      b.title = d.known ? t(unit ? "{date}: {n} spent" : "{date}: {n} credits", { date: dayName(d.date), n: num(d.used) }) : t("{date}: not counted — magpie began counting on {since}", { date: dayName(d.date), since: dayName(new Date(since + "T12:00:00")) });
      bars.append(b);
    }
    box.append(bars);
  }
  if (since > list[0].day) box.append(el("div", "cd-note", t("Counted since {date}", { date: dayName(new Date(since + "T12:00:00")) })));
  return box;
}

// a card's height or the page's width moved: packed on the next frame (in
// the observer's call WebKit reports a ResizeObserver loop). What is in a
// card is watched too, so one that only shrinks is packed again (#2059).
// Sizes as they were packed ask for nothing: the first word on cards just
// drawn, or a page back in sight. One gone out of sight stays packed, so it
// comes back as it was.
const usagePack = new ResizeObserver((told) => {
  if (usagePackFrame) return;
  const p = usagePacked, list = $("#subscriptionUsage"), width = list?.clientWidth;
  if (!width) { if (p) p.away = true; return; }
  const as = ({ target: e, borderBoxSize: [box] }) => {
    if (e === list) return true;
    const h = p.tall.get(e);
    // a part of a card as tall as itself: the card's own height tells
    if (h === undefined) return p.tall.has(e.parentNode) && !e.parentNode.style.minHeight;
    return Math.abs(box.blockSize - h) < 1 / 32;
  };
  // (back in sight after a card was opened or folded, the number of columns
  // is chosen anew)
  if (p && p.width === width && p.set === cardColumns && (!p.away || p.from?.width === width && p.from.hs === p.hs) && told.every(as)) { p.away = false; return; }
  usagePackFrame = requestAnimationFrame(packUsage);
});
// A late module can grow a card between frames. ResizeObserver runs
// after layout, too late for the first frame with the new lines. Pack
// when that module finishes drawing the last account, once per draw. Of
// several on their way the last one packs for all, or the next frame does.
const packedDraws = new WeakSet();
let packsLate = 0;
function packUsageNow(list) {
  drawFoldAll();
  packUsage();
  for (const name of ["creditsHeldSay", "keyLimitLine", "ownLine"]) {
    const draw = modWait[name];
    if (!draw || packedDraws.has(draw)) continue;
    packedDraws.add(draw);
    packsLate++;
    draw.finally(() => { if (--packsLate) usagePackFrame ||= requestAnimationFrame(packUsage); else packUsage(); });
  }
  usagePack.disconnect();
  usagePack.observe(list);
  for (const card of list.children) {
    usagePack.observe(card);
    for (const part of card.children) usagePack.observe(part);
  }
}

// The allowances' one button that folds every card, or opens every one when
// all are folded (lyj1115 on X), as Routing's sessions have. foldCards: the
// cards as drawn, each with its accounts (quotaCardMenus). It turns the same
// folds the cards have: All N accounts' (quotaall.js), or each account's own.
// Opened, a card's accounts are as they come: the last to answer in full.
let foldCards = [];
const foldStrip = ([card]) => card.querySelector(":scope > .quota-all");
function drawFoldAll() {
  const b = $("#usageFoldAll");
  if (!b) return;
  // one account with no figures has nothing to fold
  const cards = foldCards.filter(([card, subs]) => subs.length > 1 || card.querySelector(":scope > .subscription-head > .quota-acct-fold"));
  b.hidden = cards.length < 2;
  if (b.hidden) return;
  const strips = cards.filter(foldStrip).map(([, subs]) => subs[0].provider);
  const rest = cards.filter((c) => !foldStrip(c)).map(([, subs]) => subs);
  const open = strips.some((p) => !quotaAllFolded(p)) || rest.some((subs) => subs.some((q) => usageAcctOpen(q, subs)));
  const name = t(open ? "Collapse all" : "Expand all");
  b.title = name;
  b.setAttribute("aria-label", name);
  if (b.dataset.on !== String(open)) {
    b.dataset.on = open;
    b.replaceChildren(svg(open ? "m5 3 3 3 3-3M5 13l3-3 3 3" : "m5 6 3-3 3 3M5 10l3 3 3-3", 13, 1.6));
  }
  b.onclick = () => {
    if (rest.length) setUsageAccts(rest.flat(), open ? false : () => undefined);
    if (strips.length) setQuotaAllFolded(strips, open);
    backToReader($("#view-usage"));
  };
}

// The allowances' trend pick in the page's head, and what a curve under a
// card reads out on a hover; app.js draws the curves.
const QUOTA_RANGES = [["off", "Off", "No curves on the cards"], ["2d", "2 days", "The last two days"], ["cycle", "Cycle", "The current cycle, from the window's start to its reset"], ["7d", "7 days", ""], ["30d", "30 days", ""]];
// renderQuotaTrend: the allowances' head's pick of the curves' range, there
// once some account has readings to draw
function renderQuotaTrend() {
  globalThis.markKeyQuotas?.();
  const b = $("#quotaTrend");
  if (!b || b.nextElementSibling?.classList.contains("qt-days")) return;
  b.hidden = !quotas?.some((q) => !q.error && (quotaLines(q).length || q.balanceTrend?.points?.length > 1));
  if (b.hidden) return;
  b.classList.toggle("set", quotaRange !== "off");
  b.replaceChildren(el("span", "", t("Trends: {range}", { range: quotaRangeName(quotaRange) })), svg(CHEV, 11, 1.6));
  b.title = t("What was left over time, under each account's meters");
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    const opts = QUOTA_RANGES.map(([v, name, note]) => ({ v, name, note }));
    // a number of days typed before is listed beside the presets
    if (!opts.some((o) => o.v === quotaRange)) opts.push({ v: quotaRange, name: quotaRangeName(quotaRange), literalName: true, note: "" });
    opts.push({ v: "days", name: "Other number of days…", note: "" });
    openProtoMenu(b, opts, quotaRange, (v) => v === "days" ? quotaDaysField(b) : setQuotaRange(v), "Left over time", "sess-menu");
  };
}

// setQuotaRange: the trend's range, kept; only this page picks one, so it
// lives here and not in app.js
function setQuotaRange(id) {
  if (id === quotaRange) return;
  quotaRange = id;
  try { localStorage.setItem("magpie.quotaRange", id); } catch {}
  // A range also restores today's meters when leaving a historical cycle.
  renderQuotas();
}
// quotaDaysField: the trend head's button as a field for a number of days,
// 1 to 45; Enter picks it, Escape or a bad number leaves the range as it was
function quotaDaysField(b) {
  const i = input(quotaDays(quotaRange) ? String(quotaDays(quotaRange)) : "", "1–" + QUOTA_DAYS_MAX, "text");
  i.className = "rename-in qt-days";
  i.inputMode = "numeric";
  i.setAttribute("aria-label", t("Days back, 1 to {n}", { n: QUOTA_DAYS_MAX }));
  let done = false;
  const finish = (save) => {
    if (done) return;
    done = true;
    const s = i.value.trim(), n = Number(s);
    i.remove();
    b.hidden = false;
    if (save && s && !(Number.isInteger(n) && n >= 1 && n <= QUOTA_DAYS_MAX)) status(t("A number of days from 1 to {n}", { n: QUOTA_DAYS_MAX }), "err");
    else if (save && s) setQuotaRange(n + "d");
    b.focus(NO_SCROLL);
  };
  // the Enter is used up here: let through, it would press the button that
  // focus goes back to and open its menu again
  i.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter" || e.key === "Escape") { e.preventDefault(); finish(e.key === "Enter"); } };
  i.onblur = () => finish(true);
  b.hidden = true;
  b.after(i);
  i.focus(NO_SCROLL);
  i.select();
}

// an account's stretches with no new reading, and why (quota_misses.go),
// as numbers, read once for each read of the history
const quotaMissesRead = new WeakMap();
function quotaMisses(h) {
  let ms = quotaMissesRead.get(h);
  if (!ms) quotaMissesRead.set(h, ms = (h.misses || []).map((m) => ({
    from: Date.parse(m.from), to: Date.parse(m.to), why: m.why || "", held: m.held ? Date.parse(m.held) : null,
  })));
  return ms;
}
// quotaGaps: the stretches of [x0, x1] the lines leave empty, as {from,
// to}: between a cycle's last reading and the next cycle's first, far
// apart, where the line breaks, and, live, since the last reading. Two
// readings of one cycle are joined by a line, so nothing is left to say.
const QUOTA_GAP = 10 * 60e3;
function quotaGaps(lines, x0, x1, now, live) {
  const holes = [];
  for (const l of lines) {
    const pts = l.points;
    for (let i = 1; i < pts.length; i++) {
      const a = pts[i - 1], b = pts[i];
      if (b.at - a.at >= QUOTA_GAP && quotaCycleBreak(a, b)) holes.push([a.at, b.at]);
    }
    const last = pts[pts.length - 1];
    if (live && last && now - last.at >= QUOTA_GAP) holes.push([last.at, now]);
  }
  holes.sort((a, b) => a[0] - b[0]);
  const out = [];
  for (const [f, e] of holes) {
    const from = Math.max(f, x0), to = Math.min(e, x1);
    if (to - from <= 0) continue;
    const prev = out[out.length - 1];
    if (prev && from <= prev.to) prev.to = Math.max(prev.to, to);
    else out.push({ from, to });
  }
  return out;
}
// quotaGapWhy: what is known of a gap, a line each: each read that failed
// over it, in its own words, a reading that stood in for new ones, and,
// where nothing was noted, that magpie made no reading
function quotaGapWhy(gap, misses) {
  const out = [], over = [];
  for (const m of misses || []) {
    if (m.to < gap.from || m.from > gap.to) continue;
    over.push([Math.max(m.from, gap.from), Math.min(m.to, gap.to)]);
    const s = m.why ? t("Couldn't be read: {why}", { why: m.why })
      : m.held != null ? t("The reading from {when} stood; it wasn't read again", { when: quotaCycleDate(m.held) }) : "";
    if (s && !out.includes(s)) out.push(s);
  }
  let seen = 0, end = -Infinity;
  for (const [f, to] of over.sort((a, b) => a[0] - b[0])) {
    if (to > end) { seen += to - Math.max(f, end); end = to; }
  }
  if (gap.to - gap.from - seen >= QUOTA_GAP) out.push(t("magpie made no reading: it wasn't running, the computer slept, or nothing asked for one (Background refresh off)"));
  return out.length > 4 ? [...out.slice(0, 3), out[out.length - 1]] : out;
}
// quotaGapBands: shades a quota curve's stretches with no readings on g,
// each with what is known of why (h, the account's history), and gives them
// for the hover to name
function quotaGapBands(g, lines, x0, x1, W, H, now, live, h) {
  const gaps = quotaGaps(lines, x0, x1, now, live), misses = h && quotaMisses(h);
  for (const gp of gaps) gp.why = quotaGapWhy(gp, misses);
  g.prepend(...gaps.map((gp) => sv("rect", { x: ((gp.from - x0) / (x1 - x0)) * W, width: Math.max(0.5, ((gp.to - gp.from) / (x1 - x0)) * W), y: 0, height: H, class: "qc-gap" })));
  return gaps;
}

// A cycle that is over, picked in a card's curve (quotaCyclePicks): its
// meters and its lines, all from what history kept. Only this page picks
// one, so it lives here and not in app.js, which calls it as it draws.

// lineLength: how long a recorded window runs, 0 when its readings don't say
const lineLength = (l) => Math.max(...l.points.map((p) => p.reset != null && p.start != null ? p.reset - p.start : 0));
// The longest recorded window owns the cycle picker (usually a week).
// Shorter windows still draw, with their own reset breaks, in that range.
function quotaPastCycles(lines, now) {
  const longest = lines.reduce((a, b) => lineLength(b) > lineLength(a) ? b : a);
  return { line: longest, cycles: quotaRecordedCycles(longest).filter((c, i, all) => i < all.length - 1 || c.end <= now).reverse() };
}
function quotaCycleHoldsOf(sub, picked) {
  if (!sub.user || sub.from) return { windows: [], pending: false };
  const key = usageAcctKey(sub) + "\0" + picked.id + "\0" + picked.end;
  if (!quotaCycleHolds.has(key)) {
    const entry = { windows: [], pending: true };
    quotaCycleHolds.set(key, entry);
    const args = new URLSearchParams({ provider: sub.provider, user: sub.user || "", from: new Date(picked.start).toISOString(), to: new Date(picked.end).toISOString() });
    api("usage/quotas/history/holds?" + args).then((cards) => {
      if (quotaCycleHolds.get(key) !== entry || !Array.isArray(cards)) return;
      entry.windows = cards.flatMap((q) => q.windows || []);
    }).catch(() => {}).finally(() => {
      if (quotaCycleHolds.get(key) !== entry) return;
      entry.pending = false;
      if (quotaCyclePicks.get(usageAcctKey(sub)) === picked.id && quotaRange === "cycle") renderQuotas();
    });
  }
  return quotaCycleHolds.get(key);
}
// lineName: the name history keeps a window's readings under, its pool's
// with its own; a pool's row is named "Gemini · 5 hours" already
// (poolWindows), its own name kept as window: looked for as "Gemini ·
// Gemini · 5 hours", it said no reading in a cycle the curve drew
// (tmr11235 on X)
const lineName = (w) => w.pool ? w.pool + " · " + (w.window ?? w.name) : w.name;
// spanless: a name without its words for a length: "Weekly" and "7 days" are
// one window named two ways, "7 days · Opus" another
const spanless = (name) => name.toLowerCase().replace(/\b\d+[ -]*(h|hr|hour|d|day|w|wk|week|month)s?\b|\b(hour|dai|week|month)ly\b|\b(hour|day|week|month|limit)\b/g, "").replace(/[^\p{L}\p{N}]+/gu, " ").trim();
// quotaWindowsThen: the windows of a picked cycle, as the card would have
// listed them then. Today's plan doesn't decide it: ChatGPT gone from Plus
// to Pro lost its 5 hours from every cycle before, though their readings
// are kept (Norethcy on X). So a recorded window the account no longer has
// is listed in the cycles it was read in, in its place by length, and one
// it has only since is left out of those before its first reading. A row
// the user hid stays hidden, and a window the vendor only named anew is one
// row, under its new name.
function quotaWindowsThen(sub, lines, picked) {
  const card = quotas?.find((q) => q.windows && q.provider === sub.provider && q.user === sub.user && q.from === sub.from) || sub;
  const hid = hiddenRows(), pools = card.windows.filter(isPool).map((w) => w.pool);
  const all = lines.map((l) => ({ ...l }));
  // on the account's card and not in sub: hidden, or its models are off
  for (const l of quotaLines(card)) if (!all.some((x) => x.name === l.name)) all.push({ ...l, away: true });
  for (const h of quotaHistOf(sub)?.lines || []) {
    if (!h.points?.length || all.some((x) => x.name === h.name)) continue;
    const group = /^(.+) · \d+ \w+$/.exec(h.name)?.[1];
    const pool = pools.find((p) => h.name.startsWith(p + " · ")) || (pools.length && group) || "";
    const w = { name: pool ? h.name.slice(pool.length + 3) : h.name, pool };
    all.push({ name: h.name, label: pool ? pool + " · " + winName(w) : winName(w), window: w, points: quotaPoints(h), gone: true,
      away: [h.name, pool || group].some((g) => hid.has(windowHideKey(sub, g))) || card.windows.some((x) => x.modelsOff && lineName(x) === h.name) });
  }
  // the old name's readings end before the new one's begin
  const byStart = [...all].sort((a, b) => a.points[0].at - b.points[0].at);
  for (const l of byStart) {
    const len = lineLength(l);
    const old = byStart.find((o) => o !== l && o.gone && !o.renamed && len && o.points.at(-1).at < l.points[0].at
      && Math.abs(lineLength(o) - len) < len / 10 && spanless(o.name) === spanless(l.name));
    if (old) { old.renamed = true; l.before = [...(old.before || []), ...old.points]; }
  }
  const was = all.filter((l) => !l.renamed && !l.away && (l.before || l.points)[0].at < picked.end && (!l.gone || l.points.at(-1).at >= picked.start));
  const lineFor = (w) => was.find((l) => !w.family && l.name === lineName(w));
  const windows = sub.windows.filter((w) => lineFor(w) || !lines.some((l) => !w.family && l.name === lineName(w)));
  for (const l of was) {
    if (!l.gone) continue;
    // without a limit today, it has its row still
    const now = windows.findIndex((w) => !w.family && lineName(w) === l.name);
    if (now >= 0) { windows[now] = l.window; continue; }
    const beside = (w) => !w.family && (w.pool || "") === l.window.pool;
    let i = windows.findIndex((w) => beside(w) && lineFor(w) && lineLength(lineFor(w)) > lineLength(l));
    if (i < 0) i = windows.findLastIndex(beside) + 1 || windows.length;
    windows.splice(i, 0, l.window);
  }
  return { windows, lines: [...new Set(windows.map(lineFor))].filter(Boolean) };
}
// One selection drives both the meters and the curve. A snapshot contains
// only the fields history actually kept, never today's counts or holds.
function quotaHistoryView(sub, lines = quotaLines(sub), now = Date.now()) {
  if (quotaRange !== "cycle" || sub.error || !lines.length) return null;
  const past = quotaPastCycles(lines, now);
  const picked = past.cycles.find((c) => c.id === quotaCyclePicks.get(usageAcctKey(sub)));
  if (!picked) return null;
  const then = quotaWindowsThen(sub, lines, picked);
  const shown = then.lines.map((l) => {
    const owner = l.name === past.line.name, inside = (p) => p.at >= picked.start && p.at < picked.end;
    const points = [...(l.before || []).filter(inside), ...(owner ? picked.points : l.points.filter(inside))];
    const last = points.at(-1);
    return { ...l, points, cycle: owner ? { start: picked.start, reset: picked.end } : last ? { start: last.start ?? points[0].at, reset: last.reset } : {} };
  });
  return { picked, shown, windows: then.windows };
}
function quotaHistoryCard(sub, { picked, shown, windows: then }) {
  const estimates = quotaCycleHoldsOf(sub, picked);
  const windows = familyWindows(then).map((w) => {
    const line = shown.find((l) => l.name === lineName(w)), last = line?.points.at(-1);
    const base = { name: w.name, pool: w.pool, historyMissing: !last };
    if (!last) return base;
    // the server reckons a past whole for an account's own windows only,
    // and none for a window it no longer has
    const est = w.pool || w.family ? null : estimates.windows.find((x) => x.name === w.name);
    return { ...base, used: 100 - last.left, recordedAt: last.at,
      ...(line.gone ? {} : { holds: est?.holds, holdsWhy: est?.holdsWhy, holdsPending: estimates.pending }),
      resetsAt: new Date(Math.min(last.reset ?? picked.end, picked.end)).toISOString() };
  });
  const at = Math.max(...windows.filter((w) => !w.historyMissing).map((w) => w.recordedAt));
  return { ...sub, windows, history: true, asOf: null, readAt: Number.isFinite(at) ? new Date(at).toISOString() : null };
}
function quotaCycleLength(c) {
  let minutes = Math.max(1, Math.round((c.end - c.start) / 60e3));
  const days = Math.floor(minutes / 1440); minutes %= 1440;
  const hours = Math.floor(minutes / 60); minutes %= 60;
  return [[days, "day"], [hours, "hour"], [minutes, "minute"]].filter(([n]) => n).map(([n, unit]) =>
    new Intl.NumberFormat(intlLang(), { style: "unit", unit, unitDisplay: "short" }).format(n)).join(" ");
}

// curveHover: a curve's readings nearest the pointer, each line's with its
// figure and when it was read (shangyuan0818 on X), from what box.hover says
// was drawn last; a mouse's alone, a touch is the click that zooms
function curveHover(box, g, W, H) {
  const tip = el("div", "qc-tip");
  tip.hidden = true;
  const hot = sv("line", { y1: 0, y2: H, class: "qc-hot" });
  box.append(tip);
  // the curve's own tooltip (what the dashes mean) waits while it is read
  let title = null;
  const hide = () => {
    tip.hidden = true;
    hot.remove();
    if (title != null && !box.title) box.title = title;
    title = null;
  };
  g.addEventListener("pointerleave", hide);
  g.addEventListener("pointermove", (e) => {
    const h = box.hover;
    if (e.pointerType === "touch" || !h) return hide();
    const r = g.getBoundingClientRect();
    const at = h.x0 + ((e.clientX - r.left) / r.width) * (h.x1 - h.x0);
    // each line's reading nearest the pointer, of those drawn
    const near = h.lines.map((l) => {
      let best = null;
      for (const p of l.points) if (p.at >= h.x0 && p.at <= h.x1 && (!best || Math.abs(p.at - at) < Math.abs(best.at - at))) best = p;
      return best && { l, p: best };
    }).filter(Boolean);
    // a stretch with no readings says so, and why, over its whole width
    const gap = h.gaps?.find((gp) => at >= gp.from && at <= gp.to);
    if (!near.length && !gap) return hide();
    const first = gap ? { p: { at } } : near.reduce((a, b) => Math.abs(b.p.at - at) < Math.abs(a.p.at - at) ? b : a);
    const x = ((first.p.at - h.x0) / (h.x1 - h.x0)) * W;
    hot.setAttribute("x1", x);
    hot.setAttribute("x2", x);
    if (!hot.isConnected) g.append(hot);
    tip.replaceChildren(el("b", "", gap ? t("No readings, {from} – {to}", { from: quotaCycleDate(gap.from), to: quotaCycleDate(gap.to) }) : quotaCycleDate(first.p.at)));
    if (gap) for (const w of gap.why || []) tip.append(el("p", "qc-why", w));
    else for (const { l, p } of near) {
      const row = el("div"), sw = el("i");
      sw.style.background = l.color;
      row.append(sw, el("span", "", l.label), el("em", "", l.text(p)));
      tip.append(row);
    }
    tip.hidden = false;
    if (box.title) { title = box.title; box.removeAttribute("title"); }
    // beside the pointer, on whichever side has room
    const bx = box.getBoundingClientRect(), px = r.left - bx.left + (x / W) * r.width, w = tip.offsetWidth;
    tip.style.left = Math.max(0, px + 12 + w > bx.width ? px - w - 12 : px + 12) + "px";
    tip.style.top = r.top - bx.top + "px";
  });
}
