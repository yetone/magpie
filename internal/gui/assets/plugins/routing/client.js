// Routing, live: the gateway's own trace of each request, played as it
// happens. A magpie carries each request from its agent through magpie to
// the account routing put first; another brings the answer back — or,
// from one that can't answer, the failure back to magpie, and the first
// takes the request on to the next. Every agent sending at once plays at
// once, each from its own place on the left. Every row, number and sentence comes from what the gateway
// recorded while deciding (see internal/gateway/trace.go) — the order it
// weighed the accounts in, what it weighed them by, what each answered,
// how long a failed one rests. Nothing here is worked out again or made up.
//
// A page the Routing plugin adds to the window (kernel.js), its words in
// i18n.js beside this file. Classic script, loaded before app.js: what
// runs as it loads touches neither the page nor app.js. Its markup is the
// html below; mount, at magpie.start, draws the stage and starts reading
// the gateway's trace, and from then on the page keeps itself (it watches
// its own hidden, the language and the window). dirty and discard are a
// routing group being edited, asked of it before the reader leaves.
magpie.plugin("routing", (ctx) => {
  ctx.slots.add("page", {
    key: "routing",
    title: "Routing",
    html: `
    <div class="row-head"><button class="fold" type="button" id="rtFold" aria-expanded="true" aria-controls="rt"><span class="label" data-t>Routing</span></button><span class="rt-livedot" aria-hidden="true"></span><span class="note" data-t>live, as the gateway decides</span><span class="grow"></span>
      <button class="text rt-togroups" type="button" id="rtToGroups" data-feature="groups"><span data-t>Routing groups</span> ›</button>
      <button class="text rt-toset" type="button" id="rtToSet"><span data-t>Settings</span> ›</button>
      <button class="text rt-mask" id="rtMask" aria-pressed="false" data-tt="Mask the accounts on every page — email addresses, account names, and the names and addresses you gave providers — for a screenshot to share"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9.9 4.2A10.4 10.4 0 0 1 12 4c6.5 0 10 8 10 8a17.6 17.6 0 0 1-2.2 3.2M6.6 6.6C3.9 8.4 2 12 2 12s3.5 8 10 8a9.7 9.7 0 0 0 5.4-1.6M9.9 9.9a3 3 0 0 0 4.2 4.2M2 2l20 20"/></svg><span data-t>Hide accounts</span></button></div>
    <section class="rt" id="rt"></section>
    <div class="rt-more" id="rtMore"></div>
`,
    // once the window's scripts have all run: the page it opens on is
    // shown by then, so the first draw is of a page in sight (WebKit
    // opened the first request a draw late), and context.js's ctxCard,
    // which draws the context window's card, is there for it
    mount() {
      const ready = document.readyState === "loading" ? new Promise((go) => document.addEventListener("DOMContentLoaded", go, { once: true })) : Promise.resolve();
      return ready.then(() => routingPage(this));
    },
  });
  // Routing groups, a page of their own beside Routing (11-06): under the
  // stage and every request they were a long scroll down, and New group
  // with them. The same script draws them (routingPage), into this page.
  ctx.slots.add("page", {
    key: "groups",
    title: "Routing groups",
    html: `<div class="rt-gpage" id="rtGroups"></div>`,
    // Try again filled the page with its markup anew: the groups go back in
    mount(main) { window.routingGroupsHome?.(main); },
  });
  // The groups others shared on usemagpie.ai, a page of their own (11-30):
  // inside the groups page's Import they went unseen, and a box there had
  // no room to look one over. The same script draws it (galSec). It has no
  // tab: it is opened beside Import on the groups page, whose tab stays
  // lit (under), and its toolbar leads back there (chen on Discord).
  ctx.slots.add("page", {
    key: "gallery",
    title: "Group gallery",
    under: "groups",
    loads: "providers",
    html: `<div class="rt-galpage" id="rtGallery"></div>`,
    mount(main) { window.routingGalleryHome?.(main); },
    open() { return window.routingGalleryOpen?.(); },
  });
});

// The page, drawn once app.js is set up; part is its part, given the hooks
// app.js calls
// toProvider: a provider's editor on Providers, opened from a Routing
// page, with the way back to it (chen on Discord: a provider's name led to
// Providers and nothing led back). jumpFrom (app.js) gives the header its
// Back, and the editor leads there too while it covers the header.
function toProvider(id, o) {
  jumpFrom("providers");
  return openProvider(id, o);
}
// editorBack: the editor's head (app.js drawEditor) leads back to the
// Routing page it was opened from, as the header's Back does: the sheet
// covers the header. It asks first about changes, as leaving the page
// does (show)
window.editorBack = (h) => {
  const from = backTo?.view;
  if (from === view || (from !== "routing" && from !== "groups")) return;
  const page = t(pageName(from)), b = el("button", "text eback", "‹ " + page);
  b.type = "button";
  b.title = t("Back to {page}", { page });
  b.setAttribute("aria-label", b.title);
  b.onclick = () => $("#navBack").click();
  h.append(b);
};

function routingPage(part) {
  const box = $("#rt");
  if (!box) return;
  // the groups' way in where the header's row has no tab for them (markNav)
  const toGroups = $("#rtToGroups");
  if (toGroups) toGroups.onclick = async () => { if (await window.show("groups")) openedFrom(toGroups); };
  // what routing does when an account refuses or every one rests, and a
  // busy model's place, are set in Settings › Models › Routing
  const toSet = $("#rtToSet");
  if (toSet) toSet.onclick = (e) => openSettingsAt(e, "models", "#routeList .row");
  const NS = "http://www.w3.org/2000/svg";
  const still = calm;
  const shown = () => !$("#view-routing").hidden && !document.hidden;
  // the Routing groups page, which this script draws too (gsec)
  const gView = () => $("#view-groups");
  const gShown = () => !gView().hidden && !document.hidden;
  // steady redraws a part of the page where the reader is: WebKit has no
  // scroll anchoring, and a part emptied and filled again, measured between,
  // pulls the page up to what was left of it for that moment
  function steady(fn, v = $("#view-routing")) {
    const top = v.scrollTop;
    try { return fn(); } finally { if (v.scrollTop !== top) v.scrollTop = top; }
  }

  // ---------- the stage ----------

  const top = el("div", "rt-top");
  const what = el("div", "rt-what");
  const mode = el("p", "rt-mode");
  // how far the stage opens (openTo), picked at the head's end
  const depthPick = el("button", "text rt-depth"), depthWord = el("span", "", t("Expand"));
  depthPick.type = "button";
  depthPick.id = "rtDepth";
  depthPick.setAttribute("aria-haspopup", "menu");
  depthPick.setAttribute("aria-expanded", "false");
  depthWord.dataset.t = "";
  depthWord.dataset.en = "Expand";
  depthPick.dataset.tt = "Expand routes to";
  depthPick.title = t("Expand routes to");
  depthPick.innerHTML = '<svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m5 6 3-3 3 3M5 10l3 3 3-3"/></svg>';
  depthPick.append(depthWord);
  const topRow = el("div", "rt-toprow");
  topRow.append(what, depthPick);
  top.append(topRow, mode);
  const stage = el("div", "rt-stage");
  const wires = document.createElementNS(NS, "svg");
  wires.setAttribute("class", "rt-wires");
  wires.setAttribute("aria-hidden", "true");
  // the wires flowing, drawn over the rest in an svg of their own (flowNear)
  const flows = document.createElementNS(NS, "svg");
  flows.setAttribute("class", "rt-flows");
  flows.setAttribute("aria-hidden", "true");
  const srcs = el("div", "rt-srcs"); // an agent's node each
  const hub = el("div", "rt-node rt-hub");
  const logo = document.createElementNS(NS, "svg");
  logo.setAttribute("viewBox", "0 0 44 44");
  logo.setAttribute("class", "rt-bird");
  logo.innerHTML = '<use href="#bird"/>';
  const hubSub = el("small"), chip = el("i");
  hub.append(logo, el("b", "", "magpie"), hubSub, chip);
  const list = el("ol", "rt-accts");
  const listHold = { key: "", hs: [], t: 0, f: 0, on: false, ways: "", wayAt: 0, go: 0 }; // its room held (holdList)
  // the magpies fly over the nodes, the wires run under them
  const sky = document.createElementNS(NS, "svg");
  sky.setAttribute("class", "rt-sky");
  sky.setAttribute("aria-hidden", "true");
  stage.append(wires, flows, srcs, hub, list, sky);
  // the dots held at their accounts, faded together (slowTick)
  const heldG = document.createElementNS(NS, "g");
  heldG.setAttribute("class", "rt-held");
  sky.appendChild(heldG);
  const foot = el("div", "rt-foot");
  const cap = el("p", "rt-cap");
  cap.setAttribute("aria-live", "polite");
  const stats = el("div", "rt-stats");
  const statB = [];
  for (const k of ["requests", "rerouted", "errors your agent saw"]) {
    const s = el("span"), b = el("b", "", "0");
    s.append(b, el("span", "", k));
    s.dataset.label = k;
    if (k === "errors your agent saw") {
      // the newest request whose agent got an error, to see what it got
      s.classList.add("rt-errs");
      s.title = t("Show the latest request that failed");
      s.addEventListener("click", () => {
        const r = listed().find(failedRoute);
        if (r) pick(r);
      });
    }
    statB.push(b);
    stats.append(s);
  }
  foot.append(cap, stats);
  const log = el("div", "rt-log");
  const logHead = el("div", "rt-log-head");
  const steps = el("ol", "rt-steps");
  // what the request's prompt held: its context window (context.js)
  const ctxBox = el("div", "rt-ctx");
  // each session's context window, under the card, while several send at
  // once: under it, so the strip coming or going never moves the card
  const ctxSess = el("div", "rt-ctx-sess");
  ctxSess.hidden = true;
  // the request's own request and response, opened from its head
  const bodies = el("div", "rt-bodies");
  bodies.hidden = true;
  log.append(logHead, steps, bodies, ctxBox, ctxSess);
  const off = el("div", "none rt-off");
  // over the stage while a replay plays: the time it is replaying, which
  // requests are in flight then, and where it is among them
  const rbar = el("div", "rt-replay");
  const rTop = el("div", "rp-top"), rClock = el("b", "rp-clock"), rDay = el("small", "rp-day"), rSkip = el("span", "rp-skip");
  const rSpeed = el("button", "text"), rStop = el("button", "text");
  rTop.append(el("span", "rp-tag"), rClock, rDay, rSkip, el("span", "grow"), rSpeed, rStop);
  const rWhat = el("div", "rp-what");
  const rTrack = el("div", "rp-track"), rHead = el("i", "rp-head");
  rTrack.append(rHead);
  rbar.append(rTop, rWhat, rTrack);
  rbar.hidden = true;
  box.append(top, rbar, stage, foot, log, off);

  // under the stage: every request the gateway keeps, and each account or
  // key as those requests found it
  const more = $("#rtMore");
  const reqHead = el("div", "row-head rt-req-head"), reqNote = el("span", "note");
  const reqs = el("div", "list rt-reqs");
  // the days the history keeps on disk, to look back at one: see listed
  const dayBar = el("div", "rt-days");
  // the days past the bar's width go under one more pill, whose menu lists
  // them (#961): the bar scrolled with its scrollbar hidden, so they were cut
  // off and out of reach of a mouse wheel. The day looked at stays in
  // sight: when it is one of them, the pill is named by it
  const moreDays = el("button", "rt-day rt-day-more");
  moreDays.type = "button";
  moreDays.setAttribute("aria-haspopup", "menu");
  moreDays.setAttribute("aria-expanded", "false");
  let unseenDays = [];
  moreDays.onclick = (e) => {
    e.stopPropagation();
    if (moreDays.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(moreDays, unseenDays.map((d) => ({ v: d.day, name: dayName(d.day), literalName: true, note: fmtN(d.requests) })),
      day, (v) => { if (v !== day) lookAt(v); }, "Earlier days", "rt-days-menu");
  };
  function nameMoreDays() {
    const picked = unseenDays.find((d) => d.day === day);
    moreDays.classList.toggle("on", !!picked);
    moreDays.setAttribute("aria-pressed", String(!!picked));
    moreDays.replaceChildren(el("span", "", picked ? dayName(picked.day) : t("Earlier days")),
      ...(picked ? [count(picked.requests)] : []), svg(CHEV, 10, 1.6));
  }
  function fitDays() {
    if (!dayBar.clientWidth) return; // out of sight: fitted when it shows
    const pills = [...dayBar.children].filter((x) => x !== moreDays);
    for (const x of pills) x.hidden = false;
    unseenDays = [];
    if (dayBar.scrollWidth <= dayBar.clientWidth + 1) { moreDays.remove(); return; }
    dayBar.append(moreDays);
    // pills[0] is Live, pills[i] days[i - 1], newest first: the oldest go
    for (let i = pills.length - 1; i >= 1; i--) {
      pills[i].hidden = true;
      unseenDays.unshift(days[i - 1]);
      nameMoreDays();
      if (dayBar.scrollWidth <= dayBar.clientWidth + 1) break;
    }
  }
  new ResizeObserver(() => fitDays()).observe(dayBar);
  // the list by request, by session, or by the gateway key each came
  // with, as the Usage page splits it (acezan on Discord): By key only
  // once there is a key (callerKeys, from Gateway keys)
  const groupBar = el("div", "rt-group-by");
  let groupBy = "request", callerKeys = [];
  try { groupBy = localStorage.getItem("magpie.routingGroupBy") === "key" ? "key" : localStorage.getItem("magpie.routingBySession") === "1" ? "session" : "request"; } catch {}
  const groupButtons = [["request", "By request"], ["session", "By session"], ["key", "By key"]].map(([on, label]) => {
    const b = el("button", "rt-day");
    b.dataset.label = label;
    b.dataset.by = on;
    b.onclick = () => {
      groupBy = on;
      try { localStorage.setItem("magpie.routingBySession", on === "session" ? "1" : "0"); localStorage.setItem("magpie.routingGroupBy", on); } catch {}
      steady(renderHist);
    };
    groupBar.append(b);
    return b;
  });
  const actHead = el("div", "row-head"), actNote = el("span", "note");
  const acts = el("div", "list rt-acts");
  const actLabel = el("span", "label");
  // the accounts' allowances read again, by hand only (#1834): an asked
  // read, as the Usage page's Refresh now is, never on a timer; it turns
  // while the read is on its way, and the windows each account shows
  // (winsOf) are drawn again from what comes back
  const actRead = el("button", "rt-read");
  actRead.type = "button";
  actRead.id = "rtReadAllowances";
  actRead.hidden = true;
  actRead.innerHTML = '<svg viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M13.5 8a5.5 5.5 0 1 1-1.6-3.9M13.5 2.5v3h-3"/></svg>';
  actRead.onclick = async () => {
    if (actRead.classList.contains("busy")) return;
    actRead.classList.add("busy");
    actRead.setAttribute("aria-busy", "true");
    try { await loadQuotas("all"); } finally {
      actRead.classList.remove("busy");
      actRead.removeAttribute("aria-busy");
      steady(() => renderActs(listed()));
      render();
    }
  };
  actHead.append(actLabel, actRead, el("span", "grow"), actNote);
  // under the list: the rest of a long one, behind Show N more (kept
  // across a reload, magpie.routingActsAll), and the way to each
  // account's allowances in full, the Usage page's Overview
  // (ferock4669, iyou00 on Discord: many keys ran the list on and on)
  const actFoot = el("div", "rt-acts-foot");
  const actMore = el("button", "text rt-acts-more");
  actMore.type = "button";
  let actsAll = false;
  try { actsAll = localStorage.getItem("magpie.routingActsAll") === "1"; } catch {}
  actMore.onclick = () => {
    actsAll = !actsAll;
    try { localStorage.setItem("magpie.routingActsAll", actsAll ? "1" : "0"); } catch {}
    // the button clicked stays where it is on the screen, the rows coming
    // in (or going) above it: neither engine's scroll anchoring does it
    // for every place the page can be scrolled to
    const v = $("#view-routing"), y = actMore.getBoundingClientRect().top;
    steady(() => renderActs(listed()));
    const moved = actMore.getBoundingClientRect().top - y;
    if (moved) v.scrollTop += moved;
  };
  const actUsage = el("button", "text rt-acts-usage");
  actUsage.type = "button";
  actUsage.dataset.feature = "usage"; // it opens on the Usage page
  actUsage.onclick = () => window.openUsageOverview();
  actFoot.append(actMore, el("span", "grow"), actUsage);
  const hist = el("div", "rt-cols");
  const colA = el("div", "rt-col"), colB = el("div", "rt-col");
  const filters = el("div", "rt-filters");
  const purposeTools = el("div", "rt-purpose-tools");
  const purposePick = el("button", "text rt-purpose"), purposeLabel = el("span");
  purposePick.type = "button";
  purposePick.id = "rtPurpose";
  purposePick.setAttribute("aria-haspopup", "menu");
  purposePick.setAttribute("aria-expanded", "false");
  purposePick.append(purposeLabel, svg(CHEV, 11, 1.6));
  const purposeClear = el("button", "text rt-purpose-clear");
  purposeClear.type = "button";
  purposeClear.id = "rtPurposeClear";
  purposeClear.append(svg(CROSS, 11, 1.6));
  purposeTools.append(purposePick, purposeClear);
  const metricOptions = [["duration", "Duration"], ["ttft", "First token"], ["tokens", "Tokens"],
    ["cache", "Cache hit rate"], ["speed", "Output speed"], ["cost", "Cost"]];
  let visibleMetrics = metricOptions.map(([key]) => key);
  try {
    const saved = JSON.parse(localStorage.getItem("magpie.routingMetrics"));
    if (Array.isArray(saved)) visibleMetrics = metricOptions.map(([key]) => key).filter((key) => saved.includes(key));
  } catch {}
  const metricPick = el("button", "text rt-metric-pick"), metricLabel = el("span");
  metricPick.type = "button";
  metricPick.id = "rtMetrics";
  metricPick.setAttribute("aria-haspopup", "menu");
  metricPick.setAttribute("aria-expanded", "false");
  metricPick.append(metricLabel, svg(CHEV, 11, 1.6));
  metricPick.onclick = (e) => {
    e.stopPropagation();
    if (metricPick.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(metricPick, metricOptions.map(([v, name]) => ({ v, name, note: "" })), visibleMetrics, (keys) => {
      visibleMetrics = keys;
      try { localStorage.setItem("magpie.routingMetrics", JSON.stringify(keys)); } catch {}
      steady(renderHist);
    }, "Metrics to show", "rt-metric-menu", "right", true);
  };
  let purpose = [];
  purposeClear.onclick = () => {
    closeProtoMenu();
    purpose = [];
    steady(followListed);
    purposePick.focus({ preventScroll: true });
  };
  filters.append(dayBar, groupBar);
  colA.append(reqHead, filters, reqs);
  colB.append(actHead, acts, actFoot);
  hist.append(colA, colB);
  more.append(hist);
  // the narrow and wide layouts go by a box's own width, as container
  // queries would, set here as a class (max560: 560px wide or less). Not
  // by container queries: with query containers in it, WebKit pulled the
  // scrolling view back from its end a frame after each scroll there, so
  // the page couldn't be scrolled to its bottom (#1249). Set on the next
  // frame: a class changed in the observer's own call changes the box's
  // height, which WebKit reports as a ResizeObserver loop (see quotaFit).
  // Out of sight a box is 0 wide: it keeps the layout it had, or coming
  // back laid out narrow and then, a frame later, wide again (#4652)
  const mark = (node, marks, w) => { for (const [cls, fits] of Object.entries(marks)) node.classList.toggle(cls, fits(w)); };
  const byWidth = (node, marks) => new ResizeObserver(([e]) => {
    const w = e.contentRect.width;
    if (!w) return;
    requestAnimationFrame(() => mark(node, marks, w));
  }).observe(node);
  // marked now, not a frame later, where a row's height is read before
  // the first frame (measureTall)
  const markNow = (node, marks) => { const w = node.clientWidth; if (w) mark(node, marks, w); };
  const boxMarks = { max560: (w) => w <= 560, max720: (w) => w <= 720 };
  const listMarks = { max460: (w) => w <= 460, max560: (w) => w <= 560 };
  byWidth(box, boxMarks);
  // rows too narrow for a window's bar beside what is used and its name
  // (the accounts' list in columns a phone's width shares): measured on
  // a row, when the list's size changes, never as it ticks
  new ResizeObserver(() => {
    const r = acts.querySelector(".rt-act");
    if (r && r.clientWidth) requestAnimationFrame(() => acts.classList.toggle("slim", r.clientWidth < 215));
  }).observe(acts);
  byWidth(list, listMarks);
  byWidth(more, { max520: (w) => w <= 520 });
  for (const col of [colA, colB]) byWidth(col, { max440: (w) => w <= 440, max760: (w) => w <= 760 });
  // A request's numbers on a line of their own, under where it went, where
  // they no longer fit their column on one line (#2288): a list of about
  // 800px, as beside the accounts on a laptop's screen, cut where the request
  // went to "Op… · deepseek-v4.1-fla…" and broke its numbers over two lines.
  // Measured on one line each time, the mark taken off and put back before
  // the frame is drawn: measured under, they can fit their column's share
  // and still wrap beside a wide model, and the row would flip each frame.
  // The rows are shorter on one line, so what scrolls keeps its place.
  const metaWraps = () => [...reqs.querySelectorAll(".rt-req .meta:not([hidden])")].some((m) => {
    const k = m.children;
    return k.length > 1 && k[k.length - 1].getBoundingClientRect().top - k[0].getBoundingClientRect().top > 2;
  });
  let metaFitting = 0;
  const metaFit = () => { if (!metaFitting) metaFitting = requestAnimationFrame(() => {
    metaFitting = 0;
    if (colA.classList.contains("max760") || !reqs.offsetParent) return;
    const kept = [], under = colA.classList.contains("meta-under");
    for (let p = reqs; p; p = p.parentElement) if (p.scrollTop) kept.push([p, p.scrollTop]);
    colA.classList.remove("meta-under");
    inMetaFit = true;
    fitCols(); // the rows' columns for the layout measured, not the one before
    const wraps = metaWraps();
    colA.classList.toggle("meta-under", wraps);
    fitCols();
    inMetaFit = false;
    for (const [p, top] of kept) if (p.scrollTop !== top) p.scrollTop = top;
    if (colA.classList.contains("meta-under") !== under) { redrawList(); fitSoon(); } // the rows' heights changed
  }); };
  // only a new width can make the numbers wrap or fit: measured on its
  // height too, the mark it sets made the rows taller and measured them
  // again, flipping back and forth (#2524: 8 times in 8s, ~200ms each).
  // Out of sight (0 wide) is no new width: back, nothing is measured (#4652)
  let metaW = -1;
  new ResizeObserver(() => { const w = colA.clientWidth; if (w && w !== metaW) { metaW = w; metaFit(); } }).observe(colA);
  // The accounts beside the requests (min1150) only where the requests
  // still keep each on one line there: put beside by the page's width
  // alone (1150px), a page kept to 1200px left the requests ~850px, and a
  // wider window showed each request on two lines where a narrower one,
  // the accounts under the requests, showed it on one (normalcoder_ on X).
  // Tried beside and measured before the frame is drawn, as metaFit does;
  // again when the page's width or the rows' shapes change.
  let sideFitting = 0;
  const sideFit = () => { if (!sideFitting) sideFitting = requestAnimationFrame(() => {
    sideFitting = 0;
    const w = more.clientWidth;
    if (!w) return; // out of sight: the layout it had (#4652)
    const was = more.classList.contains("min1150");
    let side = w >= 1150;
    if (side && reqs.offsetParent && !hist.classList.contains("solo") && reqs.querySelector(".rt-req")) {
      const narrow = colA.classList.contains("max760"), under = colA.classList.contains("meta-under"), kept = [];
      for (let p = reqs; p; p = p.parentElement) if (p.scrollTop) kept.push([p, p.scrollTop]);
      more.classList.add("min1150");
      inMetaFit = true;
      colA.classList.toggle("max760", colA.clientWidth <= 760);
      colA.classList.remove("meta-under");
      fitCols();
      side = !colA.classList.contains("max760") && !metaWraps();
      colA.classList.toggle("max760", narrow);
      colA.classList.toggle("meta-under", under);
      more.classList.toggle("min1150", was);
      fitCols();
      inMetaFit = false;
      for (const [p, top] of kept) if (p.scrollTop !== top) p.scrollTop = top;
    }
    if (side !== was) { more.classList.toggle("min1150", side); packActs(); fitSoon(); }
  }); };
  let sideW = -1;
  new ResizeObserver(() => { const w = more.clientWidth; if (w && w !== sideW) { sideW = w; sideFit(); } }).observe(more);
  // The accounts and keys in columns (under the requests, or alone):
  // each provider's box placed in its column here, in order down one
  // column and on into the next, the columns' ends as near level as they
  // go, as CSS columns placed them. CSS columns balanced every row of the
  // list again on each layout, ~24ms in WebKit for a hundred rows and
  // several layouts a frame, so dragging the window's edge stuttered
  // (lexrus on X); placed boxes are laid out as one column's rows are.
  // A provider's rows long enough to run on into the next column (.long)
  // go on there as they did, its heading never last in a column: the box
  // is where its first rows are, and its rows past them are placed from
  // it. Placed before the frame is laid out (on the window's resize,
  // after a drawing), so the frame drawn has them where they go; a box
  // that only changed its height is placed on the next frame.
  const placed = new WeakMap();
  const placeAt = (e, left, top) => {
    const spot = left + "|" + top;
    if (placed.get(e) === spot) return;
    placed.set(e, spot);
    e.style.setProperty("--px", left); e.style.setProperty("--py", top); // read only while placed: a row is position: relative
  };
  let packCols = 0, packing = 0;
  const packActs = () => {
    if (packing) { cancelAnimationFrame(packing); packing = 0; }
    const kids = [...acts.children];
    const inCols = !more.classList.contains("min1150") || hist.classList.contains("solo");
    if (!inCols || !kids.length) {
      if (acts.classList.contains("packed")) acts.classList.remove("packed");
      packCols = 0;
      return;
    }
    const w = acts.clientWidth;
    if (!w) return; // out of sight: placed as it was
    // as many as CSS columns of min(240px, 40vw) fit
    const n = Math.max(1, Math.floor(w / Math.min(240, innerWidth * .4)));
    if (!acts.classList.contains("packed")) acts.classList.add("packed");
    if (n !== packCols) { packCols = n; acts.style.setProperty("--acols", String(n)); }
    // what goes in a column whole: a box, or a long box's rows one by one
    // (its heading with the row under it), the first with the box's top
    const units = [];
    for (const g of kids) {
      if (!g.classList.contains("long") || !g.children.length) { units.push({ g, es: [], h: g.getBoundingClientRect().height }); continue; }
      const pad = parseFloat(getComputedStyle(g).paddingTop) || 0;
      let u = null;
      for (const e of g.children) {
        const h = e.getBoundingClientRect().height;
        if (!u) units.push(u = { g, es: [e], hs: [h], h: pad + h, pad });
        else if (u.es.length === 1 && u.es[0].classList.contains("rt-prov") && u.g === g) { u.es.push(e); u.hs.push(h); u.h += h; }
        else units.push(u = { g, es: [e], hs: [h], h, pad: 0 });
      }
    }
    const hs = units.map((u) => u.h);
    // each column filled to at most cap: the least cap that takes n columns
    const fill = (cap) => {
      let c = 0, y = 0;
      const at = hs.map((h) => { if (y > 0 && y + h > cap + .5) { c++; y = 0; } const p = [c, y]; y += h; return p; });
      return { at, cols: c + 1 };
    };
    let lo = Math.max(...hs), hi = hs.reduce((a, b) => a + b, 0);
    while (hi - lo > .5) { const mid = (lo + hi) / 2; if (fill(mid).cols <= n) hi = mid; else lo = mid; }
    const { at } = fill(fill(lo).cols <= n ? lo : hi);
    const top = parseFloat(getComputedStyle(acts).paddingTop) || 0;
    let tall = 0, from = null; // from: the long box's own column and top
    at.forEach(([c, y], i) => {
      const u = units[i];
      tall = Math.max(tall, y + u.h);
      if (!u.es.length) { placeAt(u.g, c * 100 / n + "%", top + y + "px"); return; }
      if (!from || from.g !== u.g) {
        from = { g: u.g, c, y };
        placeAt(u.g, c * 100 / n + "%", top + y + "px");
      }
      // the box is as tall as its rows in its own column
      if (c === from.c) u.g.style.setProperty("--part-h", y + u.h - from.y + "px");
      let ey = y + u.pad - from.y;
      u.es.forEach((e, j) => { placeAt(e, (c - from.c) * 100 + "%", ey + "px"); ey += u.hs[j]; });
    });
    if (acts.style.getPropertyValue("--acts-h") !== tall + "px") acts.style.setProperty("--acts-h", tall + "px");
  };
  // on the next frame: placed in the observer's call, the list's new
  // height is one WebKit reports as a ResizeObserver loop
  const packSoon = () => { if (!packing) packing = requestAnimationFrame(packActs); };
  const packSeen = new ResizeObserver(packSoon);
  packSeen.observe(actHead);
  addEventListener("resize", () => { if (shown()) packActs(); });

  const path = () => { const p = document.createElementNS(NS, "path"); wires.appendChild(p); return p; };
  const setText = (e, s) => { if (e.textContent !== s) e.textContent = s; };
  // setAttr: an attribute written only when it changes, as setText: the
  // list's head is told again on every trace answer (#3731)
  const setAttr = (e, k, v) => { if (e.getAttribute(k) !== v) e.setAttribute(k, v); };
  // rerun: a class's animation played again from its start. Taking the
  // class off and reading offsetWidth to start it again laid the whole page
  // out, three or four times a request (gpboyer2, #3731). The class comes
  // off when its animation ends, or is cut short, so putting it on again
  // starts it with nothing read. One still playing plays on: rewinding it
  // asked the element for its animations, which works every style on the
  // page out first, a few times a request, and with many accounts open and
  // requests coming several a second that was the page's biggest cost
  // (@shittosurunano on X: 账号很多且展开，高并发时很卡顿)
  const replaying = new WeakMap(); // element → the animations rerun plays on it
  const rerun = (e, cls, name) => {
    let names = replaying.get(e);
    if (!names) replaying.set(e, names = new Set());
    if (!names.has(name)) {
      names.add(name);
      const off = (ev) => { if (ev.target === e && ev.animationName === name) e.classList.remove(cls); };
      e.addEventListener("animationend", off);
      e.addEventListener("animationcancel", off);
    }
    e.classList.add(cls);
  };
  const tick = (e) => rerun(e, "tick", "rttick");
  const tagFor = new WeakMap(); // a row's failure tag: the timer that takes it down
  // a row its tag lifted (routing.css .lift) is skipped again only once
  // it is out of sight: one in sight went back to content-visibility: auto
  // and, until the browser found it near the view, was painted for a frame
  // with nothing in it, so the card blinked as the tag went (unscientific-9
  // on Discord, a 429 every few requests)
  const unlift = typeof IntersectionObserver === "function" ? new IntersectionObserver((es) => {
    for (const e of es) if (!e.isIntersecting && !e.target.classList.contains("tagged")) { e.target.classList.remove("lift"); unlift.unobserve(e.target); }
  }) : null;

  // ---------- words ----------

  let skew = 0; // the gateway's clock less this page's
  // now is the gateway's time — or, in a replay, the time it is replaying
  const now = () => rp ? rp.real : Date.now() + skew;
  // the times the trace says, each read once: every route names each of
  // its keys' rest and try times, and a provider of hundreds of keys
  // (#3164) had the stage, the story and the lists parse ~1M of them a
  // second, more than a third of the page's time
  const atOf = new Map();
  const at = (s) => {
    if (typeof s !== "string") return new Date(s).getTime();
    let v = atOf.get(s);
    if (v === undefined) {
      if (atOf.size > 50000) atOf.clear();
      atOf.set(s, v = new Date(s).getTime());
    }
    return v;
  };
  // when each rest was lifted by hand, by the key it rests by (#1869), on
  // the gateway's clock: here, or anywhere else the trace tells of
  // (d.lifted: the provider's editor's Try now, a key's new value)
  const liftedAt = new Map();
  function noteLifted(m) {
    for (const [k, v] of Object.entries(m || {})) if (at(v) > (liftedAt.get(k) || 0)) liftedAt.set(k, at(v));
  }
  // lifted: the rest by key, found at found, was lifted since — by the
  // time shown, so a replay of a request before the lift shows its rest
  const lifted = (key, found) => { const l = liftedAt.get(key) || 0; return !!key && l >= found && l <= now(); };
  // sunkKey is what a row sank by, as its rest's key is (restKey): an
  // account by its provider and user, a key by its own id
  const sunkKey = (w) => w.kind === "account" && w.who ? w.provider + "@" + w.who.toLowerCase() : w.id;
  const known0 = (s) => s && !s.startsWith("0001-");
  function dur(ms) {
    const s = Math.max(1, Math.round(ms / 1000));
    if (s < 60) return t("{n} s", { n: s });
    const m = Math.round(s / 60);
    if (m < 60) return t("{n} min", { n: m });
    const h = Math.floor(m / 60), mm = m % 60;
    if (h < 10 && mm) return t("{h} h {m} min", { h, m: mm });
    if (h < 48) return t("{n} h", { n: Math.round(m / 60) });
    return t("{n} d", { n: Math.round(m / 1440) });
  }
  const took = (ms = 0) => ms < 1000 ? t("{n} ms", { n: ms }) : t("{n} s", { n: (ms / 1000).toFixed(ms < 10e3 ? 1 : 0) });
  // A reply in flight (#4951): the bytes the agent has had, what the content
  // is worth in tokens, and how long ago content last came. For requests
  // still out only: an ended row has its own metrics, which say more.
  const liveSize = (n) => n >= 1048576 ? (n / 1048576).toFixed(1) + " MiB"
    : n >= 1024 ? (n / 1024).toFixed(1) + " KiB" : Math.round(n || 0) + " B";
  // an estimate always carries ≈, and with no rate learned yet there is none
  const liveTokens = (r) => r.estTok ? t("≈ {n} tokens", { n: tokens(r.estTok) }) : "";
  // quiet is not failed: the row says how long ago, and its dot stops
  // pulsing after liveQuietMs with no content
  const liveQuietMs = 15e3;
  const liveSince = (r, now = Date.now()) => r.contentAt ? t("{d} ago", { d: dur(Math.max(0, now - r.contentAt)) }) : "";
  // liveSpeed: how fast a reply in flight writes so far (a309871271 on X:
  // 最好可以看到实时的token速度), its estimated tokens over the ms from its
  // first content to its last (the gateway's liveMs), as the account
  // answering it says it; an estimate, so with ≈. None before its content
  // has come over liveSpeedMs, a second or two of chunks reading as any
  // pace, nor at one no stream writes at (decodeOf's 10,000 tok/s). An
  // average from the first content, as the speed the request settles on
  // is, so it steadies as it goes and doesn't jump with each chunk
  const liveSpeedMs = 2000;
  const liveSpeed = (r) => r.done || !(r.estTok > 0) || !(r.liveMs >= liveSpeedMs) || r.estTok * 1000 > 10000 * r.liveMs ? ""
    : t("≈ {n} tok/s", { n: Math.round(r.estTok * 1000 / r.liveMs) });
  // (the formats made once: made for each call, they were much of what the
  // accounts' countdowns cost), made again when the GUI's language changes
  let fmtLang = null, HM, WD;
  function clock(s) {
    const d = new Date(s), n = new Date();
    if (fmtLang !== intlLang()) {
      fmtLang = intlLang();
      HM = new Intl.DateTimeFormat(fmtLang, { hour: "2-digit", minute: "2-digit" });
      WD = new Intl.DateTimeFormat(fmtLang, { weekday: "short" });
    }
    const hm = HM.format(d);
    return d.toDateString() === n.toDateString() ? hm : WD.format(d) + " " + hm;
  }
  // how long a reply took to begin, and how fast it wrote after (#196):
  // none for one whose window from its first content to its end is under
  // 100 ms or would have it write over 10,000 tok/s, as it came in one
  // burst at its end (usage.DecodeWindow, #731: a whole Gemini tool call,
  // 8264 tokens 1 ms before the end, read 8,264,000 tok/s)
  // A reply counts all its output, reasoning and tool calls included,
  // from its first output of any kind, its first content or its first
  // sign of reasoning (usage.DecodeOf, Archivemylife on X: reasoning and
  // tools are tokens too). One that reasoned with no sign of when in its
  // stream counts its answer, its output less the reasoning, from its
  // first text (tony on Discord), and none with no text. The reply's
  // reasoning is its served try's.
  // A reply held back and let go in a burst at its end tells no speed
  // (usage.DecodeOf, John on Discord: Kimi Code at 2,237 tok/s): its
  // answer's content came in under a quarter of its tail (flow), or its
  // answer at over 20 times the pace its reasoning came before its first
  // text, or it came in under a second after a wait four times longer
  // (pluviophile714 on Discord: gpt-6.1-sol, 392 tokens 0.25 s after an
  // 8.2 s first token, read 1,539 tok/s; usage.HeldWindowMs).
  function decodeOf(r, ms, ttft, firstText, flow = r.flow, firstReasoning = r.firstReasoning, reasoningHidden = r.reasoningHidden) {
    if (reasoningHidden && !(firstText > 0) && !(firstReasoning > 0)) return null;
    if (!(ttft > 0)) return null;
    const think = reasoningOf(r) > 0 ? reasoningOf(r) : 0, fr = firstReasoning > 0 ? firstReasoning : 0, ft = firstText > 0 ? firstText : 0;
    const from = think && ft ? ft : ttft, tail = ms - from;
    let n = r.out, start = ttft;
    if (think && !fr) {
      if (!ft) return null;
      n = r.out - think, start = ft;
    } else if (think > r.out) return null;
    else if (fr && fr < ttft) start = fr;
    const w = ms - start;
    if (!(n > 0 && w >= 100 && n * 1000 <= 10000 * w)) return null;
    if (flow > 0 && flow * 4 < tail) return null;
    if (w < 1000 && start > 4 * w) return null;
    if (think && ft && (r.out - think) * (ft - ttft) > 20 * think * tail) return null;
    return { n, w };
  }
  const reasoningOf = (r) => r.reasoning ?? (r.usage?.length ? r.usage[r.usage.length - 1].reasoning || 0 : 0);
  const speedOf = (r, ms = r.ms, ttft = r.ttft, firstText = r.firstText, flow = r.flow, firstReasoning = r.firstReasoning, reasoningHidden = r.reasoningHidden) => {
    const d = decodeOf(r, ms, ttft, firstText, flow, firstReasoning, reasoningHidden);
    return d ? d.n / (d.w / 1000) : 0;
  };
  // floorOf is the least a request that tells no speed of its own wrote
  // at, as the Usage page's Requests tab tells it for a gateway call
  // (usage/page.js's ledFloor_, zzzkl3994 on Discord: Routing left the speed
  // out of rows the Requests tab gave one): one that reasoned with no first
  // text recorded, its answer over the time after its first token, unless
  // its content came in a burst; else its output over its whole time, from
  // the request to its last token, when that is 1,000 tokens or more over a
  // second or more. answer says which. null when it tells none.
  function floorOf(r) {
    if (speedOf(r)) return null;
    const out = r.out || 0, ms = r.ms || 0, ttft = r.ttft || 0, think = reasoningOf(r);
    const n = out - think, w = ms - ttft;
    if (ttft > 0 && think > 0 && !(r.firstText > 0) && n >= 100 && w >= 1000 && n * 1000 <= 10000 * w && !(r.flow > 0 && r.flow * 4 < w)) return { n, w, answer: true };
    return out >= 1000 && ms >= 1000 && out * 1000 <= 10000 * ms ? { n: out, w: ms } : null;
  }
  // rowSpeed is a done request's speed as its row says it: measured, else
  // floorOf's "≥", with what it was told from. null for none
  function rowSpeed(r, how) {
    if (!r.done || noAnswer(how) || r.status >= 400) return null;
    const v = speedOf(r);
    if (v) return { v, text: t("{n} tok/s", { n: Math.round(v) }) };
    const f = floorOf(r);
    if (!f) return null;
    return {
      v: f.n * 1000 / f.w, text: "≥" + t("{n} tok/s", { n: Math.round(f.n * 1000 / f.w) }),
      title: f.answer ? t("At least: {n} answer tokens in {ms} after the first token, the {r} reasoning tokens left out. No first text was recorded, so reasoning after the first token is counted too", { n: ledNum(f.n), ms: took(f.w), r: ledNum(reasoningOf(r)) })
        : t("At least: {n} output tokens in {ms}, from the request to its last token, the wait for the first one counted too", { n: ledNum(f.n), ms: took(f.w) }),
    };
  }
  function promptOf(r) {
    let prompt = 0, read = 0;
    // Input excludes both cache tiers. Include writes in the denominator,
    // and every billable try, as the request's cost does. Older history
    // without the tiers cannot tell a hit rate, even when it has tokens.
    // A vendor that counts no cache tokens (cache_unknown: Kiro tells
    // credits only) has no hit rate, not 0%.
    for (const u of r.usage || []) {
      if (u.cache_unknown) continue;
      read += u.cache_read || 0;
      prompt += (u.in || 0) + (u.cache_read || 0) + (u.cache_write || 0);
    }
    return { prompt, read };
  }
  function tokenBreakdown(rs) {
    let input = 0, output = 0, read = 0, write = 0, recorded = 0;
    for (const r of rs) {
      if (!r.usage?.length) continue;
      recorded++;
      for (const u of r.usage) {
        input += u.in || 0; output += u.out || 0;
        read += u.cache_read || 0; write += u.cache_write || 0;
      }
    }
    if (!recorded) return t("No token breakdown was recorded");
    // The recorded tiers are disjoint: cached input is not counted again
    // as uncached input, nor is reasoning counted again outside output.
    const lines = [t("Token breakdown"), ...[["Input (uncached)", input], ["Output", output], ["Cache read", read], ["Cache write", write]]
      .map(([label, n]) => t(label) + ": " + ledNum(n))];
    if (rs.some((r) => r.tries.length > 1)) lines.push(t("Includes token usage from billable retries; the row totals show the final attempts"));
    if (recorded < rs.length) lines.push(t("Breakdown available for {n} of {total} requests", { n: recorded, total: rs.length }));
    return lines.join("\n");
  }
  function requestMetrics(r, how) {
    const { prompt, read } = r.done ? promptOf(r) : { prompt: 0, read: 0 };
    // Both times start at the request, so subtracting them leaves the
    // reply's decode window even after a retry. Output is the reply's,
    // not the prompt or the output of earlier billable tries.
    const speed = rowSpeed(r, how);
    const values = {
      duration: ["duration", "Duration", r.done && r.ms ? took(r.ms) : "—", ""],
      ttft: ["ttft", "First token", r.done && r.ttft ? took(r.ttft) : "—", t("First token")],
      tokens: ["tokens", "Tokens", r.tokens ? tokens(r.tokens) : "—", tokenBreakdown([r])],
      cache: ["cache-hit", "Cache", prompt ? hitPct(read / prompt) : "—",
        tipLines(hitTip(read, prompt), t("Cache hit rate") + ": " + t("The share of the prompt read from the cache"))],
      speed: ["speed", "Speed", speed ? speed.text : "—", speed?.title ||
        t("All output tokens the vendor counted, reasoning and tool calls included, a second from the first output to the end, over the streamed replies") + ". " + t("A reply whose stream didn't show its reasoning being written is timed from when its request went out")],
      cost: ["cost", "Cost", routeCost(r), [r.priced ? costNote() : routeCredits([r]) ? "" : t("No known price or token counts for this request"), routeCredits([r]) ? creditsNote() : ""].filter(Boolean).join("\n")],
    };
    return visibleMetrics.map((key) => values[key]).filter((metric) => metric[2] !== "—");
  }
  function metricElement([cls, label, value, help], compact = false) {
    const metric = el("span", "rt-metric " + (cls === "cost" ? "cost-metric" : cls));
    if (!compact || cls === "ttft" || cls === "cache-hit") metric.append(el("span", "k", t(label)));
    metric.append(el("span", "v" + (cls === "cost" ? " cost" : ""), value));
    if (compact && cls === "tokens") metric.append(el("span", "k", t("{n} tokens", { n: "" }).trim()));
    metric.title = help || t(label);
    return metric;
  }
  function firstNote(r, tr) {
    let s = tr.ttft ? " · " + t("first token in {ms}", { ms: took(tr.ttft) }) : "";
    if (tr.ttft && tr.firstText > tr.ttft) s += " · " + t("first text in {ms}", { ms: took(tr.firstText) });
    const v = speedOf(r, tr.ms, tr.ttft, tr.firstText, tr.flow, tr.firstReasoning || 0, tr.reasoningHidden || false);
    if (v) s += " · " + t("{n} tok/s", { n: Math.round(v) });
    const { prompt, read } = promptOf(r);
    if (prompt) s += " · " + t("request cache hit rate {p}", { p: hitPct(read / prompt) });
    return s;
  }
  // a count short (fmtN: 12.3K, 1.2 万), exact on hover when they differ
  // (skyhuang1994 on Discord: "看这么长串的数字有点懵逼")
  const exactN = (n) => fmtN(n) == String(n) ? "" : ledNum(n);
  const count = (n) => Object.assign(el("small", "", fmtN(n)), { title: exactN(n) });
  const tokens = (n) => n >= 1e6 ? (n / 1e6).toFixed(1) + "M" : n >= 1e3 ? (n / 1e3).toFixed(1) + "k" : String(Math.round(n));
  // usd is an estimate, read in US dollars and said in Settings' currency
  // as a sum across providers is (costInYuan with none: a group's calls,
  // or staying against moving, span providers): cents for a whole one or
  // more, else to the tenth of a cent
  const usd = (v) => {
    const y = costInYuan(), n = y ? v * fx.rate : v;
    return (y ? "¥" : "$") + (n >= 1 ? n.toFixed(2) : n.toFixed(3));
  };
  const pct = (n) => Math.round(n) + "%";
  // an account's window as Settings' allowance display has it, how much is
  // used or how much is left, the bar filling with the same (#602)
  const share = (w) => quotaLeft ? 100 - Math.max(0, Math.min(100, w.used)) : w.used;
  // the account's own count before it, when its vendor counts in amounts
  // (WorkBuddy's credits, #659): "355 / 500 credits · 71% used"
  // a prepaid wallet tells what it has left in its unit, no share (#3950):
  // "6,291 points left", whichever way the meters read
  const balText = (w) => (countFormat.format(w.balance) + " " + t(w.unit || "")).trim();
  // and what of it is lost first, as the Usage card says it from the
  // wallet's window (runsOutText): "6,291 points left · 185 points expire
  // 23:59", the day's batch otherwise unseen beside the total (#3964).
  // Live only, as winsOf: a kept day's figure was read long ago
  const lapses = (w) => {
    const ws = day ? [] : (cardOf(w)?.windows || []).filter((x) => x.balance != null && (x.unit || "") === (w.unit || ""));
    const x = ws.find((x) => x.balance === w.balance) || (ws.length === 1 ? ws[0] : null);
    const out = x ? runsOutText(x) : "";
    return out ? " · " + out : "";
  };
  // the window the share is of before it, when the account has more than
  // one (Weighed.UsedWindow): its fullest, which sets it aside under every
  // routing, In turn's too: "7d 41% used", not a bare 41% read as its
  // five hours (Wing8Aqua on X). model: the model the row's chip names,
  // which the window's name doesn't say again (modelLed)
  const quota = (w, used, left, vars, model = "") => w.balance != null ? t(left, { n: balText(w), ...vars }) + lapses(w)
    : (w.usedWindow ? usedShort(w, model) + " " : "") + (w.limit > 0 ? quotaCount(w) + " · " : "") + t(quotaLeft ? left : used, { n: pct(share(w)), ...vars });
  const fill = (w) => Math.max(0, Math.min(100, share(w))) + "%";
  const FAIL = { rate: "rate limited", credit: "out of credit", quota: "quota used up", other: "failed", auth: "sign-in required", canceled: "canceled", foreign: "another account's reasoning", floor: "reply too short", verify: "needs verification", refused: "refused (safety filter)", shape: "request not understood", sight: "images not taken", proxy: "proxy not reachable", unreached: "no reply from its host", offline: "network down", overloaded: "servers overloaded", local_capacity: "local plugin capacity", effort: "reasoning effort not in its plan", overflow: "too long for its model", room: "reply asked past the window left", slow: "slow to start", prompt: "agent's prompt turned away", restricted: "account restricted by the vendor", suspended: "suspended by the vendor" };
  // a refusal the vendor called a rate limit, resting as out of quota
  // until the time it named (Rest.Rate), says rate limited: WorkBuddy's
  // per-model "频率限制" read as the account's quota used up, its credits
  // left (taoxiaoxin on Discord)
  // and a rest the vendor's overload set (Rest.By "overloaded") says
  // servers overloaded, not "529 · failed" (DongMou85990 on X)
  const failWord = (why, rest) => t(why === "quota" && rest?.rate ? FAIL.rate : why === "other" && rest?.by === "overloaded" ? FAIL.overloaded : FAIL[why] || "failed");
  // a resting row: a failure that names no kind says the status it
  // answered, and the vendor's own words are over it (restTip), as
  // "failed · back in 16s" alone said nothing of why (GanHei37443 on X)
  const restSay = (rest) => `${!FAIL[rest.why] || rest.why === "other" ? (rest.status ? rest.status + " · " : "") : ""}${failWord(rest.why, rest)} · ${restWhen(rest)}`;
  const restTip = (rest) => (typeof rest.error === "string" && rest.error) || "";
  // a try that answered: one whose reply broke off after it began (its 200
  // sent, then the vendor's error, #733) didn't, and has a fail
  const tryOk = (tr) => tr.status < 400 && !tr.fail;
  // what the vendor said, word for word, without the hint magpie put after
  // it (HINTS): the steps' "It said", and the row of a try gone on from
  const saidOf = (tr) => {
    const e = typeof tr.error === "string" ? tr.error : "", hint = e && HINTS.find((h) => e.endsWith(" — " + h));
    return { said: hint ? e.slice(0, -(hint.length + 3)) : e, hint };
  };
  // a row the request went on from: its status, magpie's reading of the
  // failure when it has a kind (a proxy down, a rate limit) and the vendor's
  // own words (Dazzle_sys on X), cut short on the row and read whole over it
  const wentSay = (tr) => {
    const { said } = saidOf(tr), status = tr.status, fail = failWord(tr.fail, tr.rest);
    if (!said) return t("{status} · {fail} · went on to the next", { status, fail });
    const error = said.length > 600 ? said.slice(0, 600) + "…" : said;
    return FAIL[tr.fail] && tr.fail !== "other" ? t("{status} · {fail} · went on to the next · {error}", { status, fail, error })
      : t("{status} · went on to the next · {error}", { status, error });
  };
  // a row a new conversation passed over: a session kept whole went to the
  // one fewer sessions are on (Affinity.Spread), and this one, ahead of it,
  // holds more
  const spreadPast = (r, w) => {
    const a = r.affinity, i = a?.why === "first" && a.spread > 0 ? r.order.findIndex((y) => seat(y) === seat(w)) : -1;
    return i >= 1 && i <= a.spread;
  };
  const API = { anthropic: "Anthropic", chat: "OpenAI", responses: "OpenAI Responses", gemini: "Gemini" };
  const MODES = {
    "": ["Quota first", "Quota first: of the accounts with quota to spare, the one whose allowance renews soonest goes first — what it has left would be lost at the reset. The week decides; an account with five hours and no week goes by its five hours, and one whose month its weeks can no longer use up before it renews by its week. One at 90% or more waits until the others can't answer; one resting after a failure goes last."],
    order: ["In order", "In order: the first answers everything until it can't; then the next."],
    drain: ["Until used up", "Until used up: one answers everything until its quota is used up; then the next, which keeps them even after the one before renews."],
    // guhailin3 on X (routes.PaceDrain)
    "pace-drain": ["Before expiry, one by one", "Before expiry, one by one: the account with the most left per hour until it is lost is picked, as Use before expiry picks, and takes every request until it is used up or fails; then the next is picked the same way."],
    // the unit that goes round is the user's message (Wing8Aqua on X)
    rotate: ["In turn", "In turn: each message you send goes to the next account, round the list; the agent's tool calls for it stay on the same one. With Stays on Session, a whole conversation stays on one instead."],
    usage: ["Least used first", "Least used first: the account with the most of its allowance left goes first; a key by the tokens magpie sent it lately."],
    pace: ["Use before expiry", "Use before expiry: the account with the most left per hour until it is lost goes first — at its reset, or, when credits in it expire sooner, by those that expire first; an account with five hours and no week by what its five hours have left per hour. One at 90% or more waits until the others can't answer; a key by the tokens magpie sent it lately."],
    manual: ["Manual", "Manual: every request goes to the model picked on the group's card, over its own accounts or keys."],
    // a provider's keys or a subscription's accounts by weight (#841,
    // rubbzha on X); both strings as the provider editor's routing options
    // say them (app.js ROUTINGS), so every language is already spoken
    weight: ["By weight", "Requests spread over the keys or accounts by the weight set beside each: one weighing 3 takes three requests for every one weighing 1 takes, evenly over a few requests. One that fails is passed over while it rests, and the others share its requests; a conversation stays with it as Stays says."],
    free: ["Free first", "Requests go to what costs nothing first: the models their vendor serves at no cost to this subscription's allowance or credits, in their listed order, and only when those can't answer to one that spends them. Nothing that cost nothing is left unused."],
    cheap: ["Cheapest first", "Requests go to the member whose model costs least now, by its price a million tokens in and out at this hour — a vendor's peak hours count double where it bills them so, as DeepSeek and Ollama Cloud do — and the cheaper cache read when two cost the same; those that cost the same keep their listed order, and one with no known price goes last."],
    expiring: ["Free quota by expiry", "Free quota by expiry: the accounts on a free plan, or whose model costs nothing there, go first, the one whose free quota is lost soonest first — at its next reset, or when its credits expire if sooner; once it is used up, the next. A paid one takes requests only when no free one has quota left, the paid as Quota first orders them."],
    // free quota by expiry, then the paid by price (routes.FreeCheapest,
    // aaron0x10 on X)
    "free-cheap": ["Free, then cheapest", "Free, then cheapest: the accounts on a free plan, or whose model costs nothing there, go first, the one whose free quota is lost soonest first. Once no free one has quota left, the member whose model costs least now, by its price a million tokens in and out at this hour; of those that cost the same, the one whose quota renews or expires soonest. One with no known price goes after those that have one."],
    fit: ["Small context first", "Small context first: each request goes to the member with the smallest context window that holds it, so the big ones are kept for long requests; one whose window it is longer than is left out."],
    fast: ["Speed first", "Requests go to the one that has answered this model fastest lately, by its time to the first token and how fast it writes; those within a tenth of each other keep their listed order. One not measured lately gets one request in five, so it is measured again, and one that fails is passed over while it rests."],
  };
  // modeOf: a routing's name and what it does, a JS gateway plugin's
  // ("<plugin>/<name>", app.js jsRoutings) as it is named, served or not
  const modeOf = (r) => MODES[r] || (r && jsRoutings(r).find(([id]) => id === r)?.slice(1, 3)) || MODES[""];
  // withJS: routing options and the JS gateway plugins' after them, with
  // saved when none serves it now; one of opts' own (a group's Manual) is
  // not a plugin's
  const withJS = (opts, saved) => [...opts, ...jsRoutings(saved || "").filter(([id]) => !opts.some(([o]) => o === id)).map(([id, n, , js]) => [id, n, js])];
  const GROUP_ORDER = "In order: member by member, the first model the group names until it can't answer, each over its own accounts or keys as its provider routes them.";
  // a group routed by weight (#1910): its members, not its keys
  const GROUP_WEIGHT = "By weight: each model takes its share of the requests by the weight set beside it — one weighing 3 three for every one a model weighing 1 takes, spread out rather than in bursts. One resting after a failure leaves the round and the others share its requests; the next model is the fallback when one fails.";
  const KEYS_SMART = "Quota first: keys that suit the request go first — one made for the model's own API — then in their order. One resting after a failure goes last.";
  // MODE_SAYS: what a routing does in one short line, under the stage's
  // head beside its name (Dark_Modest on Discord: the line read as a
  // paragraph). The whole of it is the line's title; "keys" is Quota first
  // over a provider's keys (KEYS_SMART). A JS plugin's routing says its own
  const MODE_SAYS = {
    "": "The account whose quota renews soonest goes first.",
    order: "The first one answers until it can't, then the next.",
    drain: "One takes every request until its quota runs out, then the next.",
    "pace-drain": "The one whose quota would be lost soonest is used up first, then the next.",
    rotate: "Each message you send goes to the next account.",
    usage: "The account with the most quota left goes first.",
    pace: "Quota that would be lost soonest is used first.",
    manual: "Every request goes to the model you picked.",
    weight: "Requests are shared by the weight set beside each.",
    free: "What costs nothing goes first.",
    cheap: "The model that costs least right now goes first.",
    expiring: "Free quota that expires soonest goes first; paid only once it runs out.",
    "free-cheap": "Free quota first, then the cheapest paid model.",
    fit: "Each request goes to the smallest context window that holds it.",
    fast: "The one that answered fastest lately goes first.",
    keys: "Keys that suit the request go first, then in their order.",
  };
  const LONE = "Only one account or key is on for this, so routing has nothing to choose between. Turn on a second in the provider's editor, and how it routes is set under Several accounts or keys below.";

  // a client the user named on the Requests page (settings.clientLooks)
  // after the agents magpie knows, which it never stands over
  // In a list of agents (a rule's, its editor's picker) magpie's own
  // requests go by what they are (app.js's ownAgentName), not as an agent
  // named "magpie" (eiyuuzaki2333 on X). The stage and the rows keep
  // "magpie": there it is the caller, and a row's tag says what it asked.
  const ownNamed = (a) => a && ownAgentName(a.id) ? { ...a, name: ownAgentName(a.id) } : a;
  const agentOf = (id) => (state.clients || state.agents).find((a) => a.id === id)
    || (state.settings?.clientLooks?.[id] && { id, name: state.settings.clientLooks[id].name, icon: state.settings.clientLooks[id].icon || "generic" });
  // uaName is a client as the gateway names one it doesn't know
  // (usage.AgentOf): its User-Agent's product name, before the first / or
  // space, in lower case as a rule keeps it. "SillyTavern/1.12" is
  // sillytavern; a comma would part it in two (ParseRule)
  const uaName = (s) => String(s || "").trim().split(/[\/\s,]/)[0].toLowerCase();
  const agentName = (id) => agentOf(id)?.name || (id && id !== "other" ? id : t("your agent"));
  // callerName is who sent a request, as the stage and the lists name it:
  // the gateway key it came with, by the key's name now, else the name it
  // had then; a request with no named key, its agent (acezan on Discord:
  // a script's key read "Python-urllib"). srcOf is the stage's node for
  // it: each key's its own, two keys' scripts saying one User-Agent too.
  // Never the key's secret: a route carries its id and name alone.
  // An agent magpie knows keeps its name beside the key's, as Usage's
  // rows read ("DimCode · Server"): DimCode calling a Docker magpie by a
  // key named "Magpie" read as that alone (Yayoi_no_yume on X).
  // A request from another computer names it after (r.client, its name
  // when the gateway has learnt it, else its address): agents on two
  // computers sharing this one's gateway both read "DeepSeek Harness",
  // as one node, with nothing to say which asked (jzing.draw on Discord).
  // The stage's nodes say the computer on their small line (whoName,
  // computerOf), where a narrow node's cut name can't lose it.
  // A Codex turn another app ran (r.agentHost: T3 Code, Claude Code's
  // Codex plugin) is named by both, "T3 Code · Codex", and is a node apart
  // from Codex run on its own (#8590).
  function whoName(r) {
    const k = r.callerKey && (callerKeys.find((x) => x.id === r.callerKey)?.name || r.callerKeyName);
    const ag = r.agentHost ? `${agentName(r.agentHost)} · ${agentName(r.agent)}` : agentOf(r.agent)?.name;
    if (!k) return ag || agentName(r.agent);
    return ag && ag !== k ? `${ag} · ${k}` : k;
  }
  // A request a proxy passed on (r.clientFwd: magpie in a cluster behind
  // an ingress, which every client reached it through, named by the
  // cluster's DNS: justforlxz on X) is named by the client the proxy says
  // it came from, by the proxy's address, and told apart by it. That
  // address is the proxy's word, which the gateway judges nothing by: it
  // is shown as such under the pointer (proxyReported).
  const computerOf = (r) => r.clientFwd ? t("{client} via {proxy}", { client: r.clientFwd, proxy: r.client })
    : r.client ? r.clientName || r.client : "";
  // a node's small line has room for the client alone: the proxy is under
  // the pointer, and in the rows and the panel's rows
  const nodeComputer = (r) => r.clientFwd || computerOf(r);
  const proxyReported = (r) => t("{client}, as the proxy at {proxy} reported it", { client: r.clientFwd, proxy: r.clientName ? `${r.clientName} (${r.client})` : r.client });
  const callerName = (r) => [whoName(r), computerOf(r)].filter(Boolean).join(" · ");
  // whoText: whoName's words (and a tail after them: the computer's), the
  // gateway key's name in a span of its own. A key's name is the user's
  // own label (own-name), which Hide accounts doesn't hide as an account
  // of the same text (0xBCD18E on X).
  function whoText(r, tail = "") {
    const f = document.createDocumentFragment(), s = whoName(r);
    const k = r.callerKey && (callerKeys.find((x) => x.id === r.callerKey)?.name || r.callerKeyName);
    if (k && (s === k || s.endsWith(" · " + k))) f.append(s.slice(0, s.length - k.length), el("span", "own-name", k));
    else f.append(s);
    if (tail) f.append(" · " + tail);
    return f;
  }
  // setWho: e says whoText(r), written only when its words change, as
  // setText
  const setWho = (e, r) => { if (e.textContent !== whoName(r)) e.replaceChildren(whoText(r)); };
  // callerLines head a caller's tooltip: its name, then its agent's when
  // the name doesn't say it already, then its computer's address when the
  // name gives the computer's name, or what the proxy reported
  const callerLines = (r) => {
    const c = callerName(r), a = agentName(r.agent);
    return [...(r.agentHost || c === a || c.startsWith(a + " · ") ? [c] : [c, a]), ...(r.clientFwd ? [proxyReported(r)] : r.client && r.clientName ? [r.client] : [])];
  };
  // one proxy's clients each their own; a proxy's word never joins a
  // computer that reached magpie itself (the "\u0003")
  const srcOf = (r) => (r.callerKey ? r.agent + "\u0001" + r.callerKey : r.agent) + (r.client ? "\u0002" + (r.clientFwd ? "\u0003" + r.clientFwd : r.client) : "") + (r.agentHost ? "\u0004" + r.agentHost : "");
  // userShown is an account of provider as the user named it in magpie
  // (provider.AccountNames, #1515), else as its plugin's usage names it
  // (accountUsers, #4416), else as its vendor names it. The name
  // is looked up as the page is drawn, by the account a request kept (its
  // vendor's name, which the user's name is kept by), so every request
  // reads by the name the account has now, one from before a rename too
  // (plugins#310: a renamed Kiro account kept its old name on requests
  // made after). Requests are still told apart by that vendor's name.
  const userShown = (provider, user) => user && shownText(provider, user) || user;
  // keyRef is the key a weighed key is (its id is provider#key, a
  // provider's only key its id alone)
  const keyRef = (w) => { const i = String(w.id || "").lastIndexOf("#"), ks = provById(w.provider)?.keyList; return i >= 0 ? w.id.slice(i + 1) : ks?.length === 1 ? ks[0].id : ""; };
  // whoShown is the account or key a weighed one is, as the user named it
  // now (shownOf): a key by its name, which a rename after the request
  // changes too, else by what the trace kept (the name then, or the mask)
  const whoShown = (w) => w.kind === "account" ? userShown(w.provider, w.who) : w.kind === "key" ? shownText(w.provider, "", keyRef(w), w.who) || w.who : w.who;
  // idShown names what a rest or a try kept by id alone (provider@user,
  // provider#key, provider) as whoShown would
  // (RestParts in internal/provider: the first mark ends the provider's id,
  // the first "/" after it the account or key, a model after that)
  const idShown = (id) => {
    const s = String(id || ""), m = s.search(/[@#/]/);
    if (m <= 0) return provById(s)?.name || s;
    const pid = s.slice(0, m), [who, ...model] = s.slice(m + 1).split("/"), md = model.length ? " · " + model.join("/") : "";
    if (s[m] === "@") return userShown(pid, who) + md;
    if (s[m] === "#") return (shownText(pid, "", who) || who) + md;
    return (provById(pid)?.name || pid) + " · " + s.slice(m + 1);
  };
  // whoOnly names a seat under a heading that already names its provider
  const whoOnly = (w) => w.kind === "provider" ? w.name : whoShown(w);
  // whoOwn: the seat goes by the name the user gave it (an account's, a
  // key's), which Hide accounts leaves in sight (.own-name)
  const whoOwn = (w) => w.kind === "account" ? !!(w.who && accountNameOf(provById(w.provider), w.who))
    : w.kind === "key" && !!keyOf(provById(w.provider), keyRef(w))?.name;
  // where names one as a place a request went: the provider, and the
  // account or key when it has one and it isn't named as the provider
  const where = (w) => { const n = w.name || w.provider, s = w.kind !== "provider" && w.who && whoShown(w); return s && s !== n ? `${n} · ${s}` : n; };
  // who names one in a sentence: a key by its provider too, as its name
  // or mask alone can't say which provider it is (#6982)
  const who = (w) => w.kind === "key" ? where(w) : whoOnly(w);
  // why one is left out: an account's plan lacks the model; a key's list
  // from its vendor does — relays list each key its own group's models
  // or the user set the account or key to serve other models only (#474)
  // or it is held at the usage cap the user set on the account. Signed
  // out, it says so, as its row under Providers does; held as what it
  // has left can't be read (Unread), it says that is unknown, never that
  // it is at its cap (chen on Discord: a Raccoon account whose sign-in
  // its vendor refused read "held at its 90% usage cap")
  const unlistedWord = (w) => w.heldOwn ? t("another account is named for this model in {group}", { group: w.heldBy }) : w.heldBy ? t("not an account {group} may use", { group: w.heldBy }) : w.held ? t("not an account the gateway key may use") : (w.capped || w.noCredits) && signedOut(w) ? t("Sign-in required") : w.noCredits ? t("held: its allowance used up, set not to spend credits") : w.capped && w.unread && !cardOf(w) ? (cardError(w) ? t("Allowance unavailable — hover for why") : t("what's left not known yet")) : w.capped ? t("held at its {cap}% usage cap", { cap: w.capped }) : w.standIn ? t("set never to be another model's fallback") : w.barred ? t("set to serve other models, not {model}", { model: w.model }) : w.kind === "key" ? t("{name}'s list for this key has no {model}", { name: w.name, model: w.model }) : t("its plan doesn't list {model}", { model: w.model });
  // noURLWord: its keys are all set to a protocol its provider has no URL
  // for, so it went out on the URLs it has (#1702)
  const noURLWord = (w) => t("key set to {api} only, no {api} URL · sent on the others", { api: API[w.noURL] || w.noURL });
  // group is the tier Smart and Use before expiry put one in: 90% of a
  // week alone (weekLow) is kept with those that have room, as what it
  // has left is lost at its reset (ysicing_01858 on Discord)
  const group = (w) => w.used >= 98 ? "spent" : w.used >= 90 && !w.weekLow ? "low" : "fine";
  // tiered: its routing holds one running low back (routes.seatTier)
  const tiered = (w) => !w.routing || w.routing === "pace";
  const renews = (w) => (w.renews || []).map((s) => known0(s) ? at(s) : 0);
  // usedRenews is when the window w.used is the share of renews: a row
  // says the two together, so they are of one window, a Factory account's
  // 32% of its week renewing with the week, not with its month (#1778).
  // Without it (a route from before the gateway said so) only an account
  // of one window says when.
  const usedRenews = (w) => known0(w.usedRenews) ? at(w.usedRenews) : (w.renews || []).length === 1 ? renews(w)[0] : 0;
  // renewsBy is renews as Smart ranks them, the gateway's own key (soon,
  // Allowance.Renewal): a credit pack ending before its window resets
  // renews then (#5646), an auto-used Codex reset that starts the windows
  // again sooner (restarts) too (#718), and the biggest windows that
  // can't be used up before they renew any more (unreached: a month its
  // weeks can't carry) rank it no more (#5639). A route from before the
  // gateway told soon is read from renews and restarts.
  const renewsBy = (w) => {
    if (w.soon) return w.soon.slice(w.unreached || 0).map((s) => known0(s) ? at(s) : 0);
    const rs = known0(w.restarts) ? at(w.restarts) : 0;
    return renews(w).slice(w.unreached || 0).map((x) => rs && (!x || rs < x) ? rs : x);
  };
  // lapseOf: when the soonest of its credits left are lost (Seat.Lapse),
  // 0 when not told; expiresAt: its k-th window as ranked is that end
  // rather than its reset, as its credits run out first
  const lapseOf = (w) => known0(w.lapse) ? at(w.lapse) : 0;
  const expiresAt = (w, k) => {
    const H = 3600e3, x = renewsBy(w)[k], l = lapseOf(w);
    return !!x && !!l && Math.floor(x / H) === Math.floor(l / H) && !known0(w.restarts);
  };

  // cmpRenews orders two accounts as Smart does: their windows, the
  // biggest first, to the hour, one not known after those known; then,
  // renewing in the same hours, the one whose credits lapse first, one
  // telling none after (routes.Smart). It says which window decided, k,
  // or that the lapse did.
  function cmpRenews(a, b) {
    const ra = renewsBy(a), rb = renewsBy(b), H = 3600e3;
    for (let k = 0; k < ra.length || k < rb.length; k++) {
      const x = ra[k] ? Math.floor(ra[k] / H) : 0, y = rb[k] ? Math.floor(rb[k] / H) : 0;
      if (x === y) continue;
      if (!x || !y) return { c: x ? -1 : 1, k };
      return { c: x < y ? -1 : 1, k };
    }
    const x = Math.floor(lapseOf(a) / H), y = Math.floor(lapseOf(b) / H);
    if (x !== y) return { c: !x || !y ? (x ? -1 : 1) : x < y ? -1 : 1, k: -1, lapse: true };
    return { c: 0, k: -1 };
  }

  // restModel is the one model a rest is for, "" when it is the account's
  // or key's as a whole (#1960): an account out of a pool that counts some
  // models only (Antigravity's Claude & GPT) still answers its others
  // (gemini-3.8-flash, in a pool of its own). The gateway names it; a kept
  // request from before it did has it on the end of the key it rests by,
  // after the model of the seat that carried it.
  const restModel = (rest, m) => rest.model || (m && rest.key?.endsWith("/" + m) ? m : "");
  // how long a rest is from a moment: now for a row, the moment it was
  // decided for the story of a request
  function restWhen(rest, from = now()) {
    const left = at(rest.until) - from;
    return left < 3600e3 ? t("back in {d}", { d: dur(left) }) : t("back at {time} · in {d}", { time: clock(rest.until), d: dur(left) });
  }
  // restHow says how long a failed account sits out, and what said so.
  function restHow(rest, from) {
    const d = dur(at(rest.until) - from), time = clock(rest.until);
    switch (rest.by) {
      case "retry-after": return t("It rests {d}, as the vendor's Retry-After says", { d });
      case "credit": return t("It sits out half an hour, until someone tops it up");
      case "window": return t("Its allowance is used up: it rests until that renews, at {time}", { time });
      case "resets": return t("It rests until {time}, when the vendor says the limit resets", { time });
      case "quota": return t("It rests 15 minutes: out of quota, with no word of when it resets");
      // a Codex account that holds credits, refused again once asked
      // again onto them: not benched until its window renews
      case "credits": return t("It holds credits, so it rests only {d} and its usage is read again, not until its allowance renews", { d });
      case "verify": return t("The vendor wants the account verified first: it rests half an hour, or until you say it's verified");
      // its provider set never to rest after an unknown failure
      // (`magpie provider rest-cap <id> off`): asked again next time
      case "off": return t("It doesn't rest: its provider is set to ask it again after an error like this");
      // the vendor restricted the account itself (#1849): only its lifting,
      // which the vendor's appeal asks for, brings it back
      case "restricted": return t("The vendor restricted the account: it rests {d}, as only the vendor lifting the restriction brings it back. Appeal with the vendor; once it's lifted, try it again here", { d });
      // disabled for the vendor's terms (Google's ToS suspension): out
      // until the user tries it again or removes it, no time to wait out
      case "disabled": return t("{vendor} disabled the account for its terms: it stays out until you try it again here or remove it. Appeal with {vendor} first", { vendor: rest.vendor || t("the vendor") });
      // an Azure key that answered before, refused 401: its subscription
      // disabled till its credit renews, asked in the background
      case "suspended": return t("Its key answered before, so the vendor has most likely suspended it (an Azure subscription out of credit): checked in the background, back as soon as it answers");
      case "backoff": return rest.why === "rate"
        ? t("It was rate limited again as soon as it was back ({n} times in a row): it rests {d}, longer each time until it answers", { n: rest.failures, d })
        : (rest.failures > 1
          ? t("It has failed {n} times in a row: it rests {d}, longer each time", { n: rest.failures, d })
          : t("It rests {d}, longer if it fails again", { d }))
          // asked in the background meanwhile, and back once it answers
          + (rest.probed ? " · " + t("checked in the background, back as soon as it answers") : "");
      case "cooldown": return rest.why === "rate"
        ? t("It cools down {d}: the vendor didn't say for how long", { d })
        : t("It rests {d}", { d });
      default: return t("It rests {d}", { d });
    }
  }

  // the model a request went on: the one asked for, or the one set for
  // an agent's subagents that magpie put a subagent on in its place
  const wentOn = (r) => (r.subagent && !r.subagent.kept ? r.subagent.to : r.model);

  // the routing of the group x's place is in: the innermost group in the
  // group (via), else the group asked for; "" when no group was
  const placeRouting = (r, x) => {
    const via = x.via || [];
    return via.length ? r.group?.subs?.find((s) => s.id === via[via.length - 1])?.routing || "" : r.group?.routing || "";
  };
  // a group routed in order or by weight tries each member whole, in its
  // place, over its own accounts or keys as its provider routes them
  // (planLevel): its members aren't weighed against each other
  const wholeMembers = (r, x) => !!r.group && ["order", "weight"].includes(placeRouting(r, x));
  // weighedWith is the rows x was weighed against, x among them: in a
  // group routed in order or by weight, its own member's; else every one
  // in its place (the group's own, or one group in it). A fallback is
  // weighed with its own provider's alone (plan). bitssly on X: an In
  // order group said its later members, whose allowance isn't known, went
  // after the first because the first's was
  function weighedWith(r, x) {
    const whole = wholeMembers(r, x);
    return r.order.filter((y) => !!y.fallback === !!x.fallback && viaKey(y) === viaKey(x) && (!(x.fallback || whole) || oneMember(r, x, y)));
  }
  const viaKey = (y) => (y.via || []).join(">");
  // oneMember: y is of x's member of its group, in the same place: the
  // same model on two pinned accounts is two members (#9671)
  const oneMember = (r, x, y) => viaKey(y) === viaKey(x) && y.provider === x.provider && y.model === x.model && (y.fixed || "") === (x.fixed || "") && !!y.fast === !!x.fast && pinOf(r, y) === pinOf(r, x);
  // pinOf: the account w's member of r's group is pinned to, as the seat's
  // stable accountId has it, "" when its member serves every account
  function pinOf(r, w) {
    const own = String(w.accountId || "").toLowerCase();
    if (!own) return "";
    const id = w.provider + "/" + w.model + (w.fixed ? ":" + w.fixed : "");
    return (r.group?.members || []).some((x) => {
      const [model, level, acct] = splitMember(x);
      return acct.toLowerCase() === own && model + (level ? ":" + level : "") === id;
    }) ? own : "";
  }

  // walletWhy: f, a prepaid wallet, goes before the next of its
  // provider's in its unit as it has more left (routes.byLeft, #3950)
  function walletWhy(r, f) {
    const o = r.order.find((x) => x !== f && !x.fallback && !x.rest && x.balance != null && x.provider === f.provider && x.unit === f.unit);
    return f.balance != null && o && f.balance > o.balance
      ? t("{who} goes first: of those alike, its wallet has the most left — {n}, where {other} has {m}.", { who: who(f), n: balText(f), other: who(o), m: balText(o) }) : null;
  }

  // why a request has no one weighed for it: magpie holds it before
  // routing (masking it, or still reading it), or nothing took it
  function noneWhy(r) {
    if (!r.done) return r.phase === "redact"
      ? t("magpie is masking this request before routing it (Settings › Privacy & Security), so who takes it isn't picked yet.")
      : r.phase === "queue"
      ? t("This request waits for the turn before it on an account near its usage cap, so it goes out when that one is done.")
      : t("magpie hasn't routed this request yet, so who takes it isn't picked yet.");
    const held = capHeldSaid(r.capHeld, r.capHeld && who(r.capHeld));
    if (held) return held.long;
    if (r.error) return t("Nothing took this request: {error}", { error: r.error });
    return t("Nothing could take {model}.", { model: r.model });
  }

  // why routing put the first where it did
  function firstWhy(r) {
    const f = r.order[0];
    if (!f) return noneWhy(r);
    const w = who(f);
    if (r.sealedTask && r.leadAccount === f.id) return t("{who} goes first: it answered the parent agent and may be needed to read this encrypted task.", { who: w });
    if (r.compaction && r.order.length === 1) return t("{who} compacted this conversation natively, and only it can read that compaction, so the conversation stays on it: other accounts aren't asked. Start a new conversation to use them.", { who: w });
    if (r.order.length === 1) {
      if (f.rest) return t("{who} is the only one, so it's tried though it is resting.", { who: w });
      return f.kind === "account" ? t("{who} is the only account on for {model} — nothing to choose between.", { who: w, model: wentOn(r) })
        : t("{name} has one key on — nothing to choose between.", { name: f.name });
    }
    if (f.rest) return t("Every one is resting after a failure, so {who}, first in line, is tried all the same.", { who: w });
    if (f.creditsLast) return t("Every one here has used up its allowance and goes on on its credits, set to spend them only after everything else, so {who}, first in line, goes first.", { who: w });
    if (f.fallback) {
      const name = r.order.find((x) => !x.fallback)?.name || r.provider;
      return t("{name} is resting, so its fallback {fb} goes first.", { name, fb: `${f.provider}/${f.model}` });
    }
    if (wholeMembers(r, f)) {
      // first as the group's member: by its place, or the round's pick;
      // weighed only against its own member's others, if any
      const own = weighedWith(r, f);
      if (own.length > 1) return firstWhy({ ...r, order: own, group: null });
      if (placeRouting(r, f) === "weight") return t("By weight: it's {who}'s share — each model takes requests as the weight set beside it says.", { who: w });
      const ahead = r.order.filter((x) => x !== f && x.rest).map(who);
      return ahead.length
        ? t("In order: with {rested} resting after a failure, {who} is the first that can answer.", { rested: ahead.join(", "), who: w })
        : t("In order: {who} is first, and answers everything while it can.", { who: w });
    }
    const peers = r.order.filter((x) => x !== f && !x.fallback && !x.rest);
    const someKnown = r.order.some((x) => x.known);
    const rested = r.order.filter((x) => x !== f && !x.fallback && x.rest).map(who);
    const restedTo = (s) => rested.length ? t("With {rested} resting after a failure, {who} goes first: ", { rested: rested.join(", "), who: w }) + s : null;
    switch (f.routing) {
      case "order": return rested.length
        ? t("In order: with {rested} resting after a failure, {who} is the first that can answer.", { rested: rested.join(", "), who: w })
        : t("In order: {who} is first, and answers everything while it can.", { who: w });
      case "drain": return t("Until used up: {who} is the one in use, and answers everything until it is used up.", { who: w });
      case "pace-drain": return t("Before expiry, one by one: {who} is the one in use, picked for the most left per hour until it is lost, and answers everything until it is used up.", { who: w });
      case "rotate": return t("In turn: it's {who}'s turn — each request starts one further along.", { who: w });
      case "weight": return t(f.kind === "account" ? "By weight: it's {who}'s share — each account takes requests as its weight says." : "By weight: it's {who}'s share — each key takes requests as its weight says.", { who: w });
      case "free":
        if (f.free) return restedTo(t("it costs nothing there, so it's spent first."))
          || t("Free first: {model} costs nothing on {who}, so it's tried before any that spends the allowance.", { model: f.model, who: w });
        return t("Free first: every one that costs nothing is spent or resting, so {model} on {who}, which spends the allowance, is next.", { model: f.model, who: w });
      case "expiring": {
        // Free quota by expiry (routes.FreeExpiring): when a free one's
        // quota is first lost, as the gateway read it (Weighed.expires)
        const left = f.expires && at(f.expires) - at(r.time);
        if (f.free && left > 0) return restedTo(t("its free quota is lost soonest, in {d}.", { d: dur(left) }))
          || t("Free quota by expiry: {who}'s free quota is lost soonest, in {d}, so it's spent first.", { who: w, d: dur(left) });
        if (f.free) return restedTo(t("it has free quota left, so it's spent before any paid one."))
          || t("Free quota by expiry: {who} has free quota left, so it's spent before any paid one.", { who: w });
        return t("Free quota by expiry: no free one has quota left, so {who}, which is paid for, is next.", { who: w });
      }
      case "free-cheap": {
        // Free, then cheapest (routes.FreeCheapest): the free as Free
        // quota by expiry says them, then the paid by price (Weighed.price),
        // of those alike by when their quota is lost (Weighed.expires)
        const left = f.expires && at(f.expires) - at(r.time), p = f.price;
        if (f.free && left > 0) return restedTo(t("its free quota is lost soonest, in {d}.", { d: dur(left) }))
          || t("Free, then cheapest: {who}'s free quota is lost soonest, in {d}, so it's spent first.", { who: w, d: dur(left) });
        if (f.free) return restedTo(t("it has free quota left, so it's spent before any paid one."))
          || t("Free, then cheapest: {who} has free quota left, so it's spent before any paid one.", { who: w });
        if (!p) return t("Free, then cheapest: no free one has quota left, and no price is known for {model} on {who}, so it goes after every one that has a price.", { model: f.model, who: w });
        const price = t("{in} in, {out} out a million tokens", { in: fmtCost({ cost: p.input }, f.provider), out: fmtCost({ cost: p.output }, f.provider) });
        if (left > 0 && peers.some((x) => !x.free && x.price?.input === p.input && x.price?.output === p.output))
          return restedTo(t("it costs least now — {price} — and of those that cost as much its quota is lost soonest, in {d}.", { price, d: dur(left) }))
            || t("Free, then cheapest: no free one has quota left; {model} costs least on {who} now — {price} — and of those that cost as much its quota is lost soonest, in {d}.", { model: f.model, who: w, price, d: dur(left) });
        return restedTo(t("it costs least now — {price}.", { price }))
          || t("Free, then cheapest: no free one has quota left, so {model} on {who}, which costs least now, is next — {price}.", { model: f.model, who: w, price });
      }
      case "fit":
        // Small context first (routes.SmallFirst): its model's window, as
        // the gateway read it for this request (Weighed.context)
        if (f.context) return restedTo(t("its {n} context window is the smallest that holds this request.", { n: ctxShort(f.context) }))
          || t("Small context first: {who}'s {n} context window is the smallest that holds this request.", { who: w, n: ctxShort(f.context) });
        return t("Small context first: no member with a known context window can take this request, so {who} is next.", { who: w });
      case "cheap": {
        // Cheapest first (routes.Cheapest): its price now, as the gateway
        // read it for this request (Weighed.price)
        const p = f.price;
        if (p) {
          const price = t("{in} in, {out} out a million tokens", { in: fmtCost({ cost: p.input }, f.provider), out: fmtCost({ cost: p.output }, f.provider) });
          if (p.peak) return restedTo(t("it costs least now, even at its peak price — {price}.", { price }))
            || t("Cheapest first: {model} costs least on {who} now, even at its peak price — {price}.", { model: f.model, who: w, price });
          return restedTo(t("it costs least now — {price}.", { price }))
            || t("Cheapest first: {model} costs least on {who} now — {price}.", { model: f.model, who: w, price });
        }
        return t("Cheapest first: no price is known for {model} on {who}, so it goes in its listed place after every one that has a price.", { model: f.model, who: w });
      }
      case "fast": {
        // Speed first (routes.Fastest): its time to the first token and
        // pace lately, as the gateway measured them (Weighed.lateTtft)
        if (f.lateTtft) {
          const secs = (f.lateTtft / 1000).toFixed(1);
          const pace = f.lateTps ? t("first token in {s}s, {n} tokens a second", { s: secs, n: Math.round(f.lateTps) })
            : t("first token in {s}s", { s: secs });
          return restedTo(t("it answered fastest lately — {pace}.", { pace }))
            || t("Speed first: {who} answered {model} fastest lately — {pace}.", { who: w, model: f.model, pace });
        }
        if (r.order.some((x) => x !== f && !x.fallback && !x.rest && x.lateTtft))
          return t("Speed first: {who} hasn't answered {model} lately, so it takes this request to be measured — one request in five goes to one not measured.", { who: w, model: f.model });
        return t("Speed first: none has answered {model} lately, so {who}, first in the list, goes first and its answer measures it.", { who: w, model: f.model });
      }
      case "usage":
        if (f.balance != null) return walletWhy(r, f) || t("{who} goes first.", { who: w });
        if (f.known) return t("Least used first: {who} has the most of its allowance left — {n} used.", { who: w, n: pct(f.used) });
        if (f.kind === "key" && !someKnown) return t("Least used first: {who} served the fewest tokens lately — {n}.", { who: w, n: tokens(f.tokens || 0) });
        return t("Least used first: {who} goes first.", { who: w });
      case "pace":
        if (f.balance != null) return walletWhy(r, f) || t("{who} goes first.", { who: w });
        if (f.known) {
          // The allowance window used for pace, which may be shorter than a week.
          const left = known0(f.due) ? Math.min(100, Math.round((f.pace || 0) * Math.max(1, (at(f.due) - at(r.time)) / 36e5))) : null;
          if (left !== null && f.dueBy === "expiry") return t("Use before expiry: {who} has the most credits expiring per hour until they expire — {n} of its allowance expires in {d}.", { who: w, n: pct(left), d: dur(at(f.due) - at(r.time)) });
          // its short window (the five hours) caps what of its week it can spend before it renews
          if (known0(f.due) && f.dueBy === "short") return t("Use before expiry: {who} has the most it can still use per hour, its short window counted — {n} of that window left, resets in {d}.", { who: w, n: pct(f.dueLeft || 0), d: dur(at(f.due) - at(r.time)) });
          if (left !== null && f.dueBy === "reset") return t("Use before expiry: {who} has the most remaining allowance per hour until one of its Codex resets about to run out is used by itself — {n} left, used in {d}.", { who: w, n: pct(left), d: dur(at(f.due) - at(r.time)) });
          return left !== null
            ? t("Use before expiry: {who} has the most remaining allowance per hour until reset — {n} left, resets in {d}.", { who: w, n: pct(left), d: dur(at(f.due) - at(r.time)) })
            : t("Use before expiry: {who} has the most remaining allowance per hour until reset — {n} used.", { who: w, n: pct(f.used) });
        }
        if (f.kind === "key" && !someKnown) return t("Use before expiry: {who} served the fewest tokens lately — {n}.", { who: w, n: tokens(f.tokens || 0) });
        return t("Use before expiry: {who} goes first.", { who: w });
    }
    // its provider set to be used first (Provider.UseFirst, routes.Seat.Lead):
    // Smart puts it ahead of the others it weighs it with, whatever they
    // have left (hzh_1119 on Discord)
    if (f.useFirst && peers.some((p) => !p.useFirst)) return restedTo(t("its provider is set to be used first."))
      || t("{who} goes first: its provider is set to be used first.", { who: w });
    // keys that read their own windows (a sub2api key's limits) are
    // weighed by them, as accounts are, and one not read yet beside them
    // too: told below as one
    if (f.kind === "key" && !someKnown) {
      if (!f.fit && peers.some((p) => p.fit > 0)) return t("{who} goes first: it's made for {api}, the API {model} is at home in, so nothing is translated.", { who: w, api: API[f.speaks] || f.speaks, model: f.model });
      return restedTo(t("the others go in their order.")) || t("{who} goes first: keys go in their order, those that suit the request first.", { who: w });
    }
    if (f.kind !== "account" && !f.known) return t("{who} goes first.", { who: w });
    if (f.learns && peers.some((p) => p.known)) return t("{who} goes first: what it has left isn't known yet, and its answer tells — kept behind those known, it would never answer and never be known.", { who: w });
    if (!f.known && !peers.some((p) => p.known)) return t("The vendor hasn't said yet what these accounts have left, so they go in their order: {who} first.", { who: w });
    if (group(f) === "spent" && f.credits) return t("Every account is all but used up, so {who} goes first: it goes on on its credits, which the vendor spends once its allowance is used up.", { who: w });
    if (group(f) !== "fine") return r.order.some((x) => x.kind !== "account" && x.known)
      ? t("Every key and account here is at 90% or more of its allowance, so the one with the most left goes first: {who}, at {n}.", { who: w, n: pct(f.used) })
      : t("Every account is at 90% or more of its allowance, so the one with the most left goes first: {who}, at {n}.", { who: w, n: pct(f.used) });
    const next = peers.find((p) => p.known && group(p) === "fine");
    const soon = renewsBy(f).find(Boolean);
    if (!next) return t("{who} goes first: it has quota to spare, and the others are kept for last.", { who: w });
    const { c, k, lapse } = cmpRenews(f, next);
    if (c < 0 && k === 0 && known0(f.restarts)) return t("{who} goes first: of those with quota to spare, its allowance starts again soonest — one of its Codex resets about to run out is used by itself in {d}, and what it has left then is lost. {other} renews later and keeps its own.", { who: w, d: dur(at(f.restarts) - at(r.time)), other: who(next) });
    // its credits run out before its window renews, and before the next
    // one's does: Smart ranked it by that end (#5646)
    if (c < 0 && k >= 0 && expiresAt(f, k)) return t("{who} goes first: its credits expire in {d}, before {other} renews, and what is left of them then is lost — so they're used first.", { who: w, d: dur(renewsBy(f)[k] - at(r.time)), other: who(next) });
    if (c < 0 && k === 0 && f.unreached) return t("{who} goes first: its longer window has more left than its shorter one can still let through before it renews, so the shorter one decides — it renews soonest, in {d}, and what it has left then is lost. {other} renews later and keeps its own.", { who: w, d: dur(renewsBy(f)[0] - at(r.time)), other: who(next) });
    if (c < 0 && k === 0) return t("{who} goes first: of those with quota to spare, its allowance renews soonest — in {d} — and what it has left then is lost. {other} renews later and keeps its own.", { who: w, d: dur(renewsBy(f)[0] - at(r.time)), other: who(next) });
    if (c < 0 && k > 0) return t("{who} goes first: its allowance renews in the same hour as {other}'s, and its shorter one sooner — in {d}.", { who: w, other: who(next), d: dur(renewsBy(f)[k] - at(r.time)) });
    // renewing in the same hour, its credits lapse first (Seat.Lapse)
    if (c < 0 && lapse) return t("{who} goes first: it renews within the same hour as {other}, but its credits expire sooner — in {d} — so they're used first.", { who: w, other: who(next), d: dur(lapseOf(f) - at(r.time)) });
    if (c === 0 && walletWhy(r, f)) return walletWhy(r, f);
    // the order given stands only where every key Smart sorts by ties
    if (c === 0 && soon) return t("{who} and {other} renew within the same hour, so the order given stays — and the vendor's prompt cache stays warm.", { who: w, other: who(next) });
    if (c === 0) return t("{who} goes first, in the order given: when its allowance renews isn't known.", { who: w });
    return t("{who} goes first.", { who: w });
  }

  // behindWhy is why an account Smart weighed, with quota to spare, isn't
  // the one tried first for the request it was weighed for, when its row
  // would otherwise say only what it has left and read as passed over
  // (demonyins on X: a Design Plan at 75% left, behind a Claude Max whose
  // week renewed sooner, read as paused): "kept" when the conversation
  // stays on the one that answered it, "sooner" when the first's allowance
  // renews sooner (cmpRenews, as the gateway ranks them), "expires" when
  // the first's credits expire sooner, the key Smart went by (#5646). null when it is
  // first, or behind for what the row or another reason says already.
  // A conversation kept on one Smart puts first anyway says "sooner" or
  // "expires", not "kept": a new conversation goes there too, and "kept"
  // read as every conversation stuck to one account (YsiCing on X: three
  // Codex accounts, two at 0% "conversation kept on another").
  // "own" when its provider, routed its own way in the group (the
  // gateway's ownRouting), put the first, an account of its own, ahead
  // (#9388, Kevin8 on Discord: WorkBuddy on Least used first in a group
  // on Free quota by expiry, the account that expired first said nothing)
  function behindWhy(r, w) {
    // the row's own seat: two members on one account (a model each) are
    // two rows of one id
    const f = r.order[0], x = r.order.find((y) => seat(y) === seat(w)) || r.order.find((y) => y.id === w.id);
    if (!f || !x || x === f || f.rest || f.fallback || x.fallback) return null;
    const kept = ["session", "turn", "cache"].includes(r.affinity?.why) ? "kept" : null;
    if (r.group && x.routing && x.routing !== placeRouting(r, x) && oneMember(r, x, f)) return r.sealedTask ? kept : kept || "own";
    if (x.routing || !x.known || group(x) !== "fine") return null;
    if (!weighedWith(r, x).includes(f) || memberSplit(r, f, x)) return null;
    if (r.sealedTask || ruleWhy(r, true) || f.learns || !f.known || group(f) !== "fine" || f.useFirst && !x.useFirst) return kept;
    const { c, k, lapse } = cmpRenews(f, x);
    return c >= 0 ? kept : lapse || expiresAt(f, k) ? "expires" : "sooner";
  }

  // memberSplit: the group that put x behind f, when it is one that takes
  // its members whole (by weight, in order) and f and x are of different
  // members of it — with the names of those members and the group; null
  // when they are of one member, or of a group that pools its members'
  // accounts (Smart and the rest), where what x has left is why
  function memberSplit(r, f, x) {
    if (!r.group) return null;
    const fv = f.via || [], xv = x.via || [];
    const subOf = (id) => r.group.subs?.find((s) => s.id === id);
    const at = (w, v, i) => i < v.length ? "group/" + v[i] : `${w.provider}/${w.model}${w.fixed ? ":" + w.fixed : ""}#${pinOf(r, w)}`;
    // a member pinned to an account is said with it: ChatGPT (a@x)
    const named = (w, v, i) => i < v.length ? subOf(v[i])?.name || v[i] : (w.name || w.provider) + (pinOf(r, w) && w.who ? ` (${w.who})` : "");
    let g = r.group;
    for (let i = 0; i <= Math.max(fv.length, xv.length); i++) {
      const a = at(f, fv, i), b = at(x, xv, i);
      if (a !== b) {
        const routing = g?.routing || "";
        if (routing !== "weight" && routing !== "order") return null;
        // the first there by the round's pick, or by the order, not kept
        // on for its conversation or sent there by a rule
        if (routing === "weight" ? !f.turn : r.affinity?.kept || r.rule && !r.rule.bare) return null;
        return { routing, member: named(x, xv, i), first: named(f, fv, i), group: g.name || g.id };
      }
      if (i >= fv.length || i >= xv.length) return null; // one member
      g = subOf(fv[i]);
    }
    return null;
  }

  // leftWhy is why a member was skipped before it was tried (r.left)
  const leftWhy = (x) => x.heldOwn
    ? t("{who} is left out: {group} names another account for this model.", { who: who(x), group: x.heldBy })
    : x.heldBy
    ? t("{who} is left out: the routing group {group} is held to other accounts of its provider.", { who: who(x), group: x.heldBy })
    : x.held
    ? t("{who} is left out: the gateway key asking may not use its account.", { who: who(x) })
    : x.window
    ? t("{who} is left out: this request is longer than its {n} context window, so it would only refuse it. It's asked only once every one with room is out of its allowance.", { who: who(x), n: ctxShort(x.window) })
    : (x.capped || x.noCredits) && signedOut(x)
    ? t("{who} is left out: it is signed out, so what it has left can't be read. Choose Sign in again on this account under Providers.", { who: who(x) })
    : x.noCredits
    ? t("{who} is left out: a usage window is used up, and the account is set not to spend its credits, so it counts as used up until that window renews.", { who: who(x) })
    : x.capped && x.unread && !cardOf(x)
    ? t("{who} is left out: a usage cap is set on it and what it has left can't be read, so it isn't asked until a reading shows it has room.", { who: who(x) })
    : x.capped
    ? t("{who} is left out: a usage window is at {n}, past the {cap}% cap set on the account, so it counts as used up until that window renews.", { who: who(x), n: pct(x.used), cap: x.capped })
    : x.standIn
    ? t("{who} is left out: it is set never to be a fallback for another model.", { who: who(x) })
    : x.barred
    ? t("{who} is left out: it is set to serve other models, not {model}.", { who: who(x), model: x.model })
    : x.kind === "key"
    ? t("{who} is left out: {name} lists {model} to its other keys, not this one.", { who: who(x), name: x.name, model: x.model })
    : t("{who} is left out: its plan doesn't list {model}.", { who: who(x), model: x.model });

  // asides: the others' places, where they say something
  // Each line about one member says which (out.about): its logo is that
  // member's, not another's of the same name (tmr11235 on X: a ChatGPT API
  // account's "not known yet" line wore its Codex twin's logo, so the
  // Codex row read as known above and unknown below).
  function asides(r) {
    const out = [];
    out.about = []; // by the line's place: two may say the same words
    const of = (x, s) => { out.about[out.length] = x; out.push(s); };
    const told = new Set(); // the members told as behind by weight or order
    const aff = affWhy(r, true) ? null : affWhy(r, false);
    if (aff) out.push(aff);
    const cls = classWhy(r.rule);
    if (cls) out.push(cls);
    for (const n of r.nested || []) {
      const c = classWhy(n.rule);
      if (c) out.push(t("In {group}: {text}", { group: n.name || n.group, text: c }));
    }
    const rule = ruleWhy(r, false);
    if (rule) out.push(rule);
    // a member a pause rule holds for now is out of the group: not tried,
    // not a fallback
    for (const p of r.group?.paused || []) {
      const when = (p.when || []).map(condText).join(", ");
      out.push(p.group
        ? t("{model} is paused by rule {n} of {group} ({when}), so it is left out until that ends.", { model: p.member, n: p.rule, group: r.group?.subs?.find((s) => s.id === p.group)?.name || p.group, when })
        : t("{model} is paused by rule {n} ({when}), so it is left out until that ends.", { model: p.member, n: p.rule, when }));
      // a pause by folder (#1606) says the folder it read, or that none was said
      if (p.byFolder) out[out.length - 1] += " " + (p.folder ? t("The agent works in {folder}.", { folder: p.folder }) : t("The agent didn't say which folder it works in."));
    }
    const smart = (x) => !x.routing && (x.kind === "account" || x.known);
    // weighed with one known: its place among them is what Smart says
    const someKnown = (x) => weighedWith(r, x).some((y) => y !== x && y.known);
    const f0 = r.order[0];
    for (const x of r.order.slice(1)) {
      // behind the first by a group's weights or its order, which take
      // each member whole: not by what x has left (Creat.wu: a group in
      // a group by weight, its accounts at 91%, read as passed over)
      if (x.creditsLast && f0 && !f0.creditsLast) {
        // behind everything not on its credits, as the user set it
        of(x, t("{who} has used up its allowance and goes on on its credits, which it is set to spend only after everything else: it is tried after every other account, key and fallback.", { who: who(x) }));
        continue;
      }
      const by = !x.rest && !x.sunk && !x.planPeak && f0 ? memberSplit(r, f0, x) : null;
      if (by && smart(x) && (x.known ? group(x) === "low" : someKnown(x))) {
        if (!told.has(by.member)) {
          told.add(by.member);
          out.push(by.routing === "weight"
            ? t("{member} isn't passed over for being near its limit: by weight this request was {first}'s share, and {member} takes its own share of the requests while it can answer.", { member: by.member, first: by.first })
            : t("{member} isn't passed over for being near its limit: it comes after {first} in {group}'s order.", { member: by.member, first: by.first, group: by.group }));
        }
        continue;
      }
      // in its plan's peak hours, behind the same model on another plan
      // (gateway's peak.go)
      if (x.planPeak && !x.rest && !x.sunk) of(x, t("{who} is in its plan's peak hours until {time}, when each call uses more of its allowance, so the same model on another plan goes first.", { who: who(x), time: clock(x.planPeak) }));
      else if (x.sunk && !x.rest) of(x, t("{who} was rate limited at {time} while it had quota left, so it went to the back: it comes round again once those ahead of it are rate limited in turn.", { who: who(x), time: clock(x.sunk) }));
      else if (x.rest) of(x, t("{who} is resting — {why}, {when} — so it waits at the back.", { who: who(x), why: `${x.rest.status} · ${failWord(x.rest.why, x.rest)}`, when: restWhen(x.rest, at(r.time)) }));
      else if (smart(x) && x.known && group(x) === "spent" && x.credits) of(x, t("{who} is at {n} of its allowance but goes on on its credits — ahead of those used up with nothing to go on with, after those with allowance left.", { who: who(x), n: pct(x.used) }));
      else if (smart(x) && x.known && group(x) === "spent" && weighedWith(r, x).length > 1) of(x, t("{who} is at {n} — all but used up, it answers only when nothing else can.", { who: who(x), n: pct(x.used) }));
      else if (smart(x) && x.known && group(x) === "low" && weighedWith(r, x).length > 1) of(x, t("{who} is at {n} — kept for when the others can't.", { who: who(x), n: pct(x.used) }));
      else if (smart(x) && x.learns && someKnown(x)) of(x, t("{who}: what it has left isn't known yet, and its answer tells, so it goes before those known.", { who: who(x) }));
      else if (smart(x) && !x.known && someKnown(x)) of(x, t("{who}: what it has left isn't known yet, so it goes after those known.", { who: who(x) }));
    }
    // past the cap set on it, which doesn't hold the auto mode check
    // (maoye_eth on X)
    for (const x of r.order.filter((x) => x.pastCap)) of(x, t("{who} is past the usage cap set on it, but a cap doesn't hold Claude Code's auto mode check: the check uses the room the cap keeps.", { who: who(x) }));
    const pooled = r.order.find((x) => !x.aside && x.kind === "key");
    // held back, the provider's accounts at once taken by those before it
    // in the list (01huadalang on Discord, ZCode)
    for (const x of r.order.filter((x) => x.reserve)) of(x, t("{who} is in reserve: {n} of its provider's accounts or keys take requests at once, the first in the list, so it's tried only once they have all failed.", { who: who(x), n: x.reserve }));
    for (const x of r.order.filter((x) => x.aside && !x.reserve)) of(x, t("{who} is made for {api}, not {other} as the keys routed over are, so it isn't one of them: it's tried after them.", { who: who(x), api: API[x.speaks] || x.speaks || t("any API"), other: API[pooled?.speaks] || pooled?.speaks || t("any API") }));
    for (const x of r.left || []) of(x, leftWhy(x));
    return out;
  }

  // affWhy tells whether a request stayed with who answered its
  // conversation last, and why — as the gateway decided it. With lead, only
  // when that is what put the first where it is.
  function affWhy(r, lead) {
    const a = r.affinity;
    if (!a) return null;
    const lw = r.order.find((x) => x.id === a.last), last = lw ? who(lw) : idShown(a.last);
    const routing = r.group ? r.group.routing : r.order[0]?.routing;
    const ago = known0(a.at) ? dur(at(r.time) - at(a.at)) : "";
    // kept where its cache is, though the turn's rule names another
    // model: the rule's story tells both (ruleWhy)
    if (r.rule?.stay && (a.why === "session" || a.why === "cache")) return null;
    switch (a.why) {
      case "session": return t("Kept on {who}: it answered this conversation before, and affinity keeps a session with one account.", { who: last });
      case "turn": return t("Kept on {who}: {agent} is handing back tool results within turn {n}, and moving now would lose what the vendor cached of it.", { who: last, agent: agentName(r.agent), n: a.turn });
      case "cache": return t("Kept on {who}: {d} ago the vendor read {r} tokens of this conversation from its cache and wrote {w} to it; anyone else would be sent them afresh and paid in full.", { who: last, r: tokens(a.cacheRead || 0), w: tokens(a.cacheWrite || 0), d: ago });
      case "lead": return t("Put on {first}, where this session's {model} is: one session goes on one account.", { first: who(r.order[0]), model: a.leadModel || "" });
      case "strict": return a.main ? t("{who}, a fallback, answered this conversation last. The provider's own {first} is ready again, but Stays is Strict, which never moves a conversation, so it stays on the fallback; new conversations go to {first}.", { who: last, first: who(a.main) }) : null;
      case "new-turn": return routing === "rotate"
        ? t("Turn {n} begins: in turn, it goes to the one after {who}, which answered the last turn — {next}.", { n: a.turn, who: last, next: who(r.order[0]) })
        : lead ? null : t("Turn {n} begins: affinity keeps a conversation only within a turn, so routing decides afresh.", { n: a.turn });
    }
    if (lead) return null;
    switch (a.why) {
      case "resting": return t("{who} answered this conversation last, but it is resting, so the conversation moves.", { who: last });
      case "spent": return t("{who} answered this conversation last, but its allowance is all but used up, so the conversation moves.", { who: last });
      case "reserve": return t("{who} answered this conversation last, but it is in reserve while those before it in the list can take requests, so the conversation moves back to them.", { who: last });
      case "credits": return t("{who} answered this conversation last, but it is on its credits now, set to spend them only after everything else, so the conversation moves to {first}.", { who: last, first: who(r.order[0]) });
      case "gone": return t("{who} answered this conversation last, but it is no longer one to route to.", { who: last });
      case "order": return r.group
        ? t("{who} answered this conversation last, but the group goes in order and {first}, ahead of it, is ready again, so turn {n} goes back to {first}.", { who: last, first: who(r.order[0]), n: a.turn })
        : t("{who} answered this conversation last, but the provider goes in order and {first}, ahead of it, is ready again, so turn {n} goes back to {first}.", { who: last, first: who(r.order[0]), n: a.turn });
      case "main": return t("{who}, a fallback, answered this conversation last, but the provider's own {first} is ready again, so turn {n} goes back to it.", { who: last, first: who(r.order[0]), n: a.turn });
      case "back": return t("{who} took this conversation while {first}, listed ahead of it in the group, couldn't; {first} is ready again, so turn {n} goes back to it.", { who: last, first: who(r.order[0]), n: a.turn });
      // Speed first's probe moved the conversation at a new turn, and the
      // turn after the probe's goes back to the fastest
      case "probe": return t("{who} answered this conversation last, but Speed first gives one request in five to one not measured lately, and this new turn is it: turn {n} goes to {first}, which is sent the conversation afresh.", { who: last, first: who(r.order[0]), n: a.turn });
      case "measured": return t("{who} answered the last turn as Speed first's try of it, and is measured now, so turn {n} goes back to the fastest, {first}.", { who: last, first: who(r.order[0]), n: a.turn });
      case "hours": return t("{who} answered this conversation last, by rule {rule}, but the rule's hours are over, so turn {n} goes where the group routes it.", { who: last, rule: r.rule?.ended, n: a.turn });
      case "no-cache": return t("{who} answered this conversation last, but the vendor then read only {r} tokens of it from its cache and wrote {w} — not worth staying for.", { who: last, r: tokens(a.cacheRead || 0), w: tokens(a.cacheWrite || 0) });
      case "cold": return t("{who} answered this conversation {d} ago, longer than the 5 minutes a vendor keeps a prompt cached — so routing decides afresh.", { who: last, d: ago });
      case "off": return t("Affinity is off: each request is routed afresh, whoever answered its conversation before.");
      case "rule": {
        // the group's rule, or that of a group in it, that moved it
        const x = r.nested?.findLast((n) => n.rule?.use && !n.rule.unready && !n.rule.held)?.rule || r.rule;
        if (x?.step) return t("{who} answered this conversation last, but its tool rounds in turn {n} {why}, so the group's rule {m} moves the rest of the turn to {use}.", { who: last, n: x.turn, why: stuckText(x.step), m: x.n, use: useName(r, x.use) });
        if (x?.down) return t("{who} answered this conversation last, but its tool rounds in turn {n} changed files with nothing failing, so the group's rule {m} moves the rest of the turn to {use}, which costs less.", { who: last, n: x.turn, m: x.n, use: useName(r, x.use) });
        if (x?.grown) return t("{who} answered this conversation last, but within turn {n} the conversation grew past what it takes, so the group's rule {m} moves it to {use}.", { who: last, n: x.turn, m: x.n, use: useName(r, x.use) });
        return t("{who} answered this conversation last, but a new turn begins and the group's rule {n} puts {use} first.", { who: last, n: x?.n, use: useName(r, x?.instead && !x.unready ? x.instead : x?.use) });
      }
    }
    return null;
  }

  // ruleWhy tells what the group's rules did with a request. With lead,
  // only when a rule put the first where it is.
  function ruleWhy(r, lead) {
    if (!r.rule || r.rule.bare) return null;
    const x = { ...r.rule, use: useName(r, r.rule.use) };
    const when = (x.when || []).map(condText).join(", ");
    // the folder the agent said it works in, when a rule asks for one
    const dir = x.folder ? " " + t("The agent works in {folder}.", { folder: x.folder }) : "";
    if (x.use && !x.unready) {
      // the rule's first had none to take it, and its next went first
      const first = x.use;
      if (x.instead) x.use = useName(r, x.instead);
      const held = t("Rule {n} ({when}) sent turn {turn} to {use} as it began; the turn stays with whoever took it then.", { n: x.n, when, turn: x.turn, use: x.use });
      if (x.compact) {
        if (!lead) return null;
        const passed = x.small?.length ? " " + t("Passed over, as the conversation is longer than they take: {models}.", { models: x.small.map((id) => useName(r, id)).join(", ") }) : "";
        // the summary written where the conversation is cached, for less
        if (x.stay) return t("The agent is compacting the conversation. Rule {m} sends the summary to {other}, but the conversation is cached on {use} (about {tokens} tokens), and writing the summary there costs about {stay} against {move} on {other}, so it stays on {use}.", { m: x.stay.n, other: useName(r, x.stay.use), use: x.use, tokens: tokens(x.stay.tokens), stay: usd(x.stay.cost?.stay || 0), move: usd(x.stay.cost?.move || 0) }) + passed;
        return t("The agent is compacting the conversation, so rule {n} sends the summary to {use}; the conversation stays on the model it was on.", { n: x.n, use: x.use }) +
          (x.left ? " " + t("Writing it where the conversation is cached would cost about {stay}, against {move} here.", { stay: usd(x.left.stay), move: usd(x.left.move) }) : "") + passed;
      }
      // stepped up within the turn: its tool rounds were stuck (stepsOf)
      const step = x.step && t("Within turn {turn} the tool rounds on {from} {why}, so rule {n} ({when}) moves the rest of the turn to {use}.", { turn: x.turn, from: useName(r, x.step.from), why: stuckText(x.step), n: x.n, when, use: x.use });
      // stepped down within the turn: its tool rounds changed files with
      // nothing failing, and the rest of it costs less there (stepDown);
      // a step up after it says the step up
      const down = !x.step && x.down && t("Within turn {turn} the tool rounds on {from} changed files with nothing failing, so rule {n} ({when}) moves the rest of the turn to {use}, which costs less.", { turn: x.turn, from: useName(r, x.down.from), n: x.n, when, use: x.use }) + costText(x.down.cost);
      if (x.held && x.step) return lead || affWhy(r, true) ? step : null;
      if (x.held && down) return lead || affWhy(r, true) ? down : null;
      if (x.held) return lead || affWhy(r, true) ? held : null;
      if (x.step) return lead ? step : null;
      if (down) return lead ? down : null;
      if (x.grown) return lead ? t("Within turn {turn} the conversation grew to about {tokens} tokens, more than the model it was on takes, so rule {n} ({when}) moves it to {use}.", { turn: x.turn, tokens: tokens(x.tokens), n: x.n, when, use: x.use }) : null;
      if (!lead) return null;
      if (x.instead) return t("Rule {n} matches, but {use} has no account or key that can take this request, so {instead}, which the rule names after it, goes first.", { n: x.n, use: first, instead: x.use }) + dir;
      // the turn's own rule names a model no step up from the one the
      // conversation's cache is warm on: it stays there
      if (x.stay) return t("Turn {turn} matches rule {m}, which sends it to {other}, but the conversation is cached on {use} (about {tokens} tokens) and {other} is no step up from it, so it stays on {use} instead of reading it all again uncached.", { turn: x.turn, m: x.stay.n, other: useName(r, x.stay.use), use: x.use, tokens: tokens(x.stay.tokens) }) + costText(x.stay.cost) + dir;
      // the conversation was cached on another model, but moving costs less
      if (x.left) return t("Turn {turn} begins and rule {n} matches — {when} — so {use} goes first. The conversation is cached on another model, but over the about {steps} requests a turn takes here, moving costs about {move} against {stay} for staying.", { turn: x.turn, n: x.n, when, use: x.use, steps: Math.round(x.left.steps), move: usd(x.left.move), stay: usd(x.left.stay) }) + dir;
      // it left a warm cache for what the turn asks: what that cost
      const sw = x.switch ? " " + t("The conversation was cached on {from}: moving is reckoned at about {move} for the turn, against {stay} for staying.", { from: useName(r, x.switch.from), move: usd(x.switch.move), stay: usd(x.switch.stay) }) : "";
      if (x.more?.length) return t("Turn {turn} begins and rule {n} matches — {when} — so {use} goes first, then {more}, which the rule names after it; the later rules' and the group's others stay behind them.", { turn: x.turn, n: x.n, when, use: x.use, more: x.more.map((id) => useName(r, id)).join(", ") }) + sw + dir;
      if (x.then?.length) return t("Turn {turn} begins and rule {n} matches — {when} — so {use} goes first; if it fails, {then}, which the rules after it that match too name, then the group's others.", { turn: x.turn, n: x.n, when, use: x.use, then: x.then.map((id) => useName(r, id)).join(", ") }) + sw + dir;
      return t("Turn {turn} begins and rule {n} matches — {when} — so {use} goes first; the group's others stay behind it if it fails.", { turn: x.turn, n: x.n, when, use: x.use }) + sw + dir;
    }
    if (x.use && x.instead) return lead ? t("Rule {n} matches, but {use} has no account or key that can take this request, so a later matching rule puts {instead} first.", { n: x.n, use: x.use, instead: useName(r, x.instead) }) : null;
    if (lead) return null;
    if (x.use) return t("Rule {n} matches, but {use} has no account or key that can take this request, so the group's order stands.", { n: x.n, use: x.use });
    if (x.waits) return t("This turn began before magpie saw it, so the rules wait for the next one.");
    if (x.held) return null;
    return t("No rule matches turn {turn} (about {n} tokens{img}).", { turn: x.turn, n: tokens(x.tokens), img: x.images ? t(", with an image") : "" }) + dir;
  }
  // stuckText is why a turn's tool rounds were taken to be stuck
  function stuckText(st) {
    switch (st.why) {
      case "repeated": return t("failed the same way twice");
      case "critical": return t("hit a failure a retry won't get past");
      default: return t("were still failing {depth} messages in, with no file changed", { depth: st.depth });
    }
  }
  // costText is what staying and moving were reckoned to cost the turn
  const costText = (c) => c ? " " + t("Staying is reckoned at about {stay} for the turn, moving at {move}.", { stay: usd(c.stay), move: usd(c.move) }) : "";
  // treeText is a group's models, those of a group in it in brackets after
  // its name: a/m, Fast [b/m, c/m]; a member pinned to an account has the
  // account's name after it, a/m (Work), not its stable id (#9671)
  function treeText(g) {
    const name = (id) => g.subs?.find((s) => s.id === id)?.name || id;
    let out = "";
    const open = [];
    (g.members || []).forEach((m, i) => {
      const via = (g.via?.[i] || "").split(">").filter(Boolean);
      let k = 0;
      while (k < open.length && k < via.length && open[k] === via[k]) k++;
      while (open.length > k) { out += "]"; open.pop(); }
      if (out && !out.endsWith("[")) out += ", ";
      while (open.length < via.length) { const v = via[open.length]; out += name(v) + " ["; open.push(v); }
      const acct = memberAccount(m);
      out += acct ? `${splitMember(m)[0]}${splitMember(m)[1] ? ":" + splitMember(m)[1] : ""} (${acct.name})` : m;
    });
    return out + "]".repeat(open.length);
  }
  // rUses is the models a rule sends to, in order: its use, then its
  // more; setUses writes them back, each once, the first as its use (a
  // rule of one model has no more, as one saved before it)
  const rUses = (r) => [r.use, ...(r.more || [])].filter(Boolean);
  const setUses = (r, ids) => { const u = [...new Set(ids.filter(Boolean))]; r.use = u[0] || ""; if (u.length > 1) r.more = u.slice(1); else delete r.more; };
  // clsOf is a group's classifiers, in order: its classifier, then its
  // classifierMore, each asked when the one before can't answer
  // (qinzhidaoa on X); setCls writes them back the same way, a lone one
  // with no classifierMore, as a group has always been saved
  const clsOf = (g) => [g.classifier, ...(g.classifierMore || [])].filter(Boolean);
  const setCls = (g, ids) => { const u = [...new Set(ids.filter(Boolean))]; g.classifier = u[0] || ""; g.classifierMore = u.slice(1); };
  // useName is what a rule sends to: a model, or a group in the group
  // a group magpie found goes by the id agents pick it by (auto/<model>), not its internal group/auto-…
  const useName = (r, id) => {
    if (!id?.startsWith("group/")) return id;
    const s = r.group?.subs?.find((s) => "group/" + s.id === id);
    return t("the group {name}", { name: s?.name || (s?.ref && !s.ref.startsWith("group/") ? s.ref : id.slice(6)) });
  };
  // nestedWhy tells, for each group in the group down to the one that
  // went first, what its own rules did — and which group it came through
  function nestedWhy(r) {
    const out = [];
    for (const n of r.nested || []) {
      const x = n.rule, g = n.name || n.group;
      if (!x) continue;
      const when = (x.when || []).map(condText).join(", ");
      if (x.use && x.instead && !x.unready && !x.held) out.push(t("In {group}, rule {n} matches, but {use} has no account or key that can take this request, so {instead}, which the rule names after it, goes first there.", { group: g, n: x.n, use: x.use, instead: x.instead }));
      else if (x.use && x.instead && x.unready) out.push(t("In {group}, rule {n} matches, but {use} has no account or key that can take this request, so a later matching rule puts {instead} first.", { group: g, n: x.n, use: x.use, instead: x.instead }));
      else if (x.use && x.unready) out.push(t("In {group}, rule {n} matches, but {use} has no account or key that can take this request, so {group}'s order stands.", { group: g, n: x.n, use: x.use }));
      else if (x.use && x.step) out.push(t("In {group}, within turn {turn} the tool rounds on {from} {why}, so rule {n} moves the rest of the turn to {use}.", { group: g, turn: x.turn, from: x.step.from, why: stuckText(x.step), n: x.n, use: x.instead || x.use }));
      else if (x.use && x.down) out.push(t("In {group}, within turn {turn} the tool rounds on {from} changed files with nothing failing, so rule {n} moves the rest of the turn to {use}, which costs less.", { group: g, turn: x.turn, from: x.down.from, n: x.n, use: x.instead || x.use }));
      else if (x.use && x.held) out.push(t("In {group}, rule {n} ({when}) sent turn {turn} to {use} as it began; the turn stays with whoever took it then.", { group: g, n: x.n, when, turn: x.turn, use: x.instead || x.use }));
      else if (x.use && x.stay) out.push(t("In {group}, turn {turn} matches rule {m}, which sends it to {other}, but the conversation is cached on {use} and {other} is no step up from it, so it stays on {use}.", { group: g, turn: x.turn, m: x.stay.n, other: x.stay.use, use: x.use }));
      else if (x.use) out.push(t("In {group}, rule {n} matches — {when} — so {use} goes first there.", { group: g, n: x.n, when, use: x.use }));
      else if (!x.waits) out.push(t("In {group}, no rule matches.", { group: g }));
    }
    const f = r.order[0];
    if (f?.via?.length && r.group) {
      const names = f.via.map((id) => r.group.subs?.find((s) => s.id === id)?.name || id);
      const inner = r.group.subs?.find((s) => s.id === f.via[f.via.length - 1]);
      out.push(t("{who} is one of {path}, a group in {name}; that group routes {mode}.", { who: who(f), path: names.join(" › "), name: r.group.name, mode: t(modeOf(inner?.routing || "")[0]).toLowerCase() }));
    }
    return out;
  }
  // classWhy tells what a group's classifier said of the turn's message,
  // for its rule step x
  function classWhy(x) {
    const said = classSaid(x), c = x?.classified;
    if (!c?.tried?.length) return said;
    // the group's classifiers asked before the one that answered, or the
    // last asked, and why each couldn't (qinzhidaoa on X)
    const tried = c.tried.map((f, i) => t("{by} couldn't answer — {err} — so {next} was asked.", { by: f.by, err: f.error, next: c.tried[i + 1]?.by || c.by }));
    return [...tried, said].filter(Boolean).join(" ");
  }
  function classSaid(x) {
    const c = x?.classified;
    if (!c) return x?.pick ? t("Turn {turn} reasons at {level}, as the classifier picked when it began.", { turn: x.turn, level: x.pick }) : null;
    const r = { rule: x };
    const by = c.by || t("the classifier"), kinds = (c.intents || []).map((x) => `“${x}”`).join(", ");
    // a group above picked the turn's reasoning, so this one's classifier
    // wasn't asked for it (#4358): the turn reasons at that pick
    const above = c.above ? t("{by} wasn't asked how hard turn {turn} is: the group above picked {level} reasoning for it.", { by, turn: r.rule.turn, level: c.above }) : "";
    if (above && !c.intents?.length) return above;
    const when = c.cached ? t("said before, for the same message") : t("in {ms}", { ms: took(c.ms) });
    const told = c.after ? " " + t("It was told turn {prev} was “{after}”, which a message that only carries on from it is too.", { prev: r.rule.turn - 1, after: c.after }) : "";
    // the agent's latest tool calls and what they gave back, which it
    // was shown beside the turn before: "fix it" after a failed build
    const shown = c.tools > 0 ? " " + (c.tools === 1
      ? t("It was shown the agent's latest tool call and what it gave back.")
      : t("It was shown the agent's latest {n} tool calls and what each gave back.", { n: c.tools })) : "";
    const toldEffort = c.afterEffort ? " " + t("It was told turn {prev} reasoned at {level}, which a message that only carries on from it needs too.", { prev: r.rule.turn - 1, level: c.afterEffort }) : "";
    const effort = c.effort ? t("{by} rated turn {turn} {score} of 3, so it picks {level} reasoning for the turn — each model gets the level it has nearest.", { by, turn: r.rule.turn, score: (c.score || 0).toFixed(1), level: c.effort }) + toldEffort : "";
    // the effort a decision model rated though it declined the intent
    // (zyh6036 on X): said beside why no intent came of the turn
    const rated = effort ? " " + effort : above ? " " + above : "";
    // it couldn't say, and the turn keeps the intent the turn before had
    // (#1826), rather than going with none
    if (c.error && c.fallback === "previous" && c.intent) return t("{by} was to tell which of {kinds} turn {turn} is, but couldn't — {err} — so the turn keeps “{intent}”, as turn {prev} was.", { by, kinds, turn: r.rule.turn, err: c.error, intent: c.intent, prev: r.rule.turn - 1 }) + rated;
    if (c.error) return c.intents?.length
      ? t("{by} was to tell which of {kinds} turn {turn} is, but couldn't — {err} — so no rule with an intent matches it.", { by, kinds, turn: r.rule.turn, err: c.error }) + rated
      : t("{by} was to rate how hard turn {turn} is, but couldn't — {err} — so it reasons as the agent asked.", { by, turn: r.rule.turn, err: c.error });
    if (!c.intents?.length) return effort ? `${effort} (${when})` : null;
    const sure = c.sure ? t(", {n} sure", { n: Math.round(c.sure * 100) + "%" }) : "";
    // c.said is the answer as it was said (#4598): a chat model's 0 is
    // none, but a decision model can name a choice no intent came of (a
    // kind under the sure-enough bar, its own "none of these")
    const answered = !c.intent && c.said && c.said !== "0" ? c.said : "";
    const said = (!c.intent
      ? answered
        ? t("{by} was asked which of {kinds} turn {turn} is, and answered “{said}”, which is no rule's intent ({took}).", { by, kinds, turn: r.rule.turn, said: answered, took: when + sure })
        : t("{by} was asked which of {kinds} turn {turn} is, and said none ({took}).", { by, kinds, turn: r.rule.turn, took: when + sure })
      : t("{by} was asked which of {kinds} turn {turn} is, and said “{intent}” ({took}).", { by, kinds, turn: r.rule.turn, intent: c.intent, took: when + sure })) + told + shown;
    // the intent was told, the effort, asked apart, wasn't: the turn
    // reasons as the agent asked (@zyh6036 on X)
    const effortFailed = c.effortError ? t("{by} was to rate how hard turn {turn} is, but couldn't — {err} — so it reasons as the agent asked.", { by, turn: r.rule.turn, err: c.effortError }) : "";
    return effort ? `${said} ${effort}` : above ? `${said} ${above}` : effortFailed ? `${said} ${effortFailed}` : said;
  }
  // intentOf is the intent a rule's condition asks for, as the gateway
  // writes it (intent "…"); undefined for another condition
  const intentOf = (c) => /^intent "(.*)"$/.exec(c)?.[1].replace(/\\"/g, '"').replace(/\\\\/g, "\\");
  // smartFor is the intent the decision model said the turn is, when a
  // rule by that intent put the request's first where it is, in the group
  // or a group in it: the row routing chose says it where an account's
  // allowance goes (joey_xue on Discord)
  function smartFor(r) {
    const got = [];
    for (const x of [r.rule, ...(r.nested || []).map((n) => n.rule)]) {
      if (!x?.use || x.unready) continue;
      for (const c of x.when || []) { const m = intentOf(c); if (m) { got.push(m); break; } }
    }
    return got.join(" › ");
  }
  // a rule's condition as the gateway writes it, in the page's words
  function condText(c) {
    let m;
    if ((m = intentOf(c)) != null) return t("asks for “{intent}”", { intent: m });
    // a condition in the rule's where, as provider.Cond's Text writes it
    if ((m = /^tokens ([><≤]) (\d+)$/.exec(c))) return whereText({ field: "tokens", op: { ">": "gt", "<": "lt", "≤": "lte" }[m[1]], value: m[2] });
    if ((m = /^effort (is not|is|≤) (\w+)$/.exec(c))) return whereText({ field: "effort", op: { "is not": "not", is: "is", "≤": "lte" }[m[1]], value: m[2] });
    if ((m = /^agent (is not|is) (.+)$/.exec(c))) return whereText({ field: "agent", op: m[1] === "is" ? "is" : "not", value: m[2].split("|").join(",") });
    if (c === "subagent" || c === "not subagent") return whereText({ field: "subagent", op: c === "subagent" ? "is" : "not" });
    if ((m = /^(message|system|last) (contains|doesn't contain|starts with|matches) (".*")$/.exec(c))) {
      let v = m[3];
      try { v = JSON.parse(v); } catch { v = v.slice(1, -1); }
      return whereText({ field: m[1], op: { contains: "contains", "doesn't contain": "excludes", "starts with": "starts", matches: "matches" }[m[2]], value: v });
    }
    if ((m = /^tokens ≥ (\d+)$/.exec(c))) return t("≥ {n} tokens", { n: Number(m[1]).toLocaleString(intlLang()) });
    if (c === "images") return t("has an image");
    if (c === "reasoning") return t("reasoning on");
    if (c === "compacting") return t("compacting");
    if ((m = /^effort ≥ (\w+)$/.exec(c))) return t("reasoning ≥ {level}", { level: m[1] });
    if ((m = /^agent (.+)$/.exec(c))) return m[1].split("|").map(agentName).join(" / ");
    if ((m = /^not folder (.+)$/.exec(c))) return t("not in {folders}", { folders: m[1].split("|").join(" / ") });
    if ((m = /^folder (.+)$/.exec(c))) return t("in {folders}", { folders: m[1].split("|").join(" / ") });
    if ((m = /^time (all day|(\d\d:\d\d)–(\d\d:\d\d))(?: ([^ (]+))?(?: \(([^)]+)\))?$/.exec(c))) {
      // the days as the gateway writes them: Mon–Fri, Sat,Sun, Mon,Wed–Fri;
      // the zone the hours are in after them, in brackets, when they have one
      const days = [];
      for (const part of (m[4] || "").split(",").filter(Boolean)) {
        const [a, b] = part.split("–").map((d) => WEEK.indexOf(d.toLowerCase()));
        for (let i = a; i >= 0 && i <= (b >= 0 ? b : a); i++) days.push(WEEK[i]);
      }
      return timeText({ from: m[2] || "00:00", to: m[3] || "00:00", days, zone: m[5] || "" });
    }
    return c;
  }
  // a rule's hours (provider.TimeWindow): local time, past midnight when
  // they end before they begin, on the days named or every day
  const WEEK = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];
  const DAY_NAMES = { mon: "Mon", tue: "Tue", wed: "Wed", thu: "Thu", fri: "Fri", sat: "Sat", sun: "Sun" };
  function daysText(days) {
    const on = WEEK.map((d) => (days || []).includes(d)), out = [];
    for (let i = 0; i < 7; i++) {
      if (!on[i]) continue;
      let j = i;
      while (j + 1 < 7 && on[j + 1]) j++;
      if (j - i >= 2) out.push(t("{from}–{to}", { from: t(DAY_NAMES[WEEK[i]]), to: t(DAY_NAMES[WEEK[j]]) }));
      else for (let k = i; k <= j; k++) out.push(t(DAY_NAMES[WEEK[k]]));
      i = j;
    }
    return out.length === 7 || !out.length ? "" : out.join(t(", "));
  }
  function timeText(w) {
    const hours = w.from === w.to ? t("all day") : t("{from}–{to}", { from: w.from, to: w.to });
    const days = daysText(w.days);
    const text = days ? t("{hours} {days}", { hours, days }) : hours;
    const zone = zoneNote(w);
    return zone ? t("{hours} ({zone})", { hours: text, zone }) : text;
  }
  // A rule's hours are in the zone they were set in (provider.TimeWindow
  // Zone): the browser's, saved with them. magpie on a server in another
  // zone (gaubeebangeel on X: a cloud box in UTC, its user in Beijing)
  // reads them there, and the zone is told beside them; hours set before
  // zones were kept are on the server's clock, told with its offset. When
  // the clocks agree nothing is added.
  const browserZone = () => { try { return Intl.DateTimeFormat().resolvedOptions().timeZone || ""; } catch { return ""; } };
  // zoneOffset is how far zone is ahead of UTC now, in minutes; null when
  // this browser doesn't know it
  function zoneOffset(zone, at = new Date()) {
    try {
      const p = Object.fromEntries(new Intl.DateTimeFormat("en-US", { timeZone: zone, ...hourClock(), year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit" })
        .formatToParts(at).map((x) => [x.type, x.value]));
      return Math.round((Date.UTC(+p.year, +p.month - 1, +p.day, +p.hour % 24, +p.minute, +p.second) - Math.floor(at.getTime() / 1000) * 1000) / 60000);
    } catch { return null; }
  }
  const utcText = (min) => "UTC" + (min < 0 ? "−" : "+") + Math.floor(Math.abs(min) / 60) + (Math.abs(min) % 60 ? ":" + String(Math.abs(min) % 60).padStart(2, "0") : "");
  function zoneNote(w) {
    let clock;
    try { clock = groups?.clock; } catch { return ""; } // before the groups are in
    if (!clock || typeof clock.offset !== "number") return "";
    const server = Math.round(clock.offset / 60);
    if (w.zone) {
      const off = zoneOffset(w.zone);
      return off === server ? "" : t("{zone} time", { zone: w.zone });
    }
    return -new Date().getTimezoneOffset() === server ? "" : t("server time, {offset}", { offset: utcText(server) });
  }
  // "9:5" is no time; "9:05" is 09:05. What a phone's number pad or a
  // Chinese keyboard types counts too (MinglunZhu on X): "22", "2200",
  // "930", "22：00", "22.00", "22点", "22点30".
  const clockOf = (s) => {
    const v = String(s || "").replace(/[\uff10-\uff19]/g, (d) => String.fromCharCode(d.charCodeAt(0) - 0xfee0)).trim();
    const m = /^(\d{1,2})(?:[:：.．h時时点點]\s*(\d{2})?分?)?$/i.exec(v) || /^(\d{1,2})(\d{2})$/.exec(v);
    const h = m?.[1], mm = m?.[2] ?? "00";
    return m && +h < 24 && +mm < 60 ? h.padStart(2, "0") + ":" + mm : "";
  };

  // how the reasoning a try was sent at came to be
  function effortNote(r, tr) {
    const agent = agentName(r.agent);
    // a group's member fixed at an effort is sent it whatever was asked
    if (tr.fixed) return r.effort && r.effort !== tr.effort
      ? t("{level} reasoning, fixed on this model in the group; {agent} asked for {asked}", { level: tr.effort, agent, asked: r.effort })
      : t("{level} reasoning, fixed on this model in the group", { level: tr.effort });
    // the rule that sent the turn here asks its model for one (#2633)
    if (tr.ruleEffort) return r.effort && r.effort !== tr.effort
      ? t("{level} reasoning, set by the rule; {agent} asked for {asked}", { level: tr.effort, agent, asked: r.effort })
      : t("{level} reasoning, set by the rule", { level: tr.effort });
    if (tr.picked) return r.effort && r.effort !== tr.effort
      ? t("{level} reasoning, picked for the turn; {agent} asked for {asked}", { level: tr.effort, agent, asked: r.effort })
      : t("{level} reasoning, picked for the turn", { level: tr.effort });
    return r.effort && r.effort !== tr.effort
      ? t("{level} reasoning: the model's nearest to the {asked} {agent} asked for", { level: tr.effort, agent, asked: r.effort })
      : t("{level} reasoning, as {agent} asked", { level: tr.effort, agent });
  }

  // a try in words, and how its reasoning came to differ from the agent's
  // answered: what the caption shows of a try that answered, its
  // figures each in a place of its own (Puremilk_chun on X: a sentence
  // whose length and line breaks moved with every value had the reader
  // look for each one again): who, on which model and at what effort over
  // the time it took, its tokens, its first token, its speed and how much
  // of its prompt the cache held. A figure not told is a dash in its place,
  // so the others stay where they are. The sentence is on hover, and in
  // the list of steps below.
  function answered(r, i) {
    const tr = r.tries[i], w = tried(r, tr), text = tryWhy(r, i);
    const card = () => {
      const box = el("div", "rt-done");
      const model = w ? (tr.auto?.length ? `${w.model} → ${tr.auto[tr.auto.length - 1].model}` : w.model) : tr.model || "";
      box.append(el("b", "who", w ? who(w) : idShown(tr.id)), el("span", "mdl", model || ""), el("span", "effort-of", tr.effort || ""));
      const v = speedOf(r, tr.ms, tr.ttft, tr.firstText, tr.flow, tr.firstReasoning || 0, tr.reasoningHidden || false);
      const { prompt, read } = promptOf(r);
      for (const [value, label] of [
        [tr.ms ? took(tr.ms) : "", "Duration"],
        [r.tokens ? tokens(r.tokens) : "", "Tokens"],
        [tr.ttft ? took(tr.ttft) : "", "First token"],
        [v ? t("{n} tok/s", { n: Math.round(v) }) : "", "Speed"],
        [prompt ? hitPct(read / prompt) : "", "Cache"],
      ]) {
        const f = el("span", "fig" + (value ? "" : " none"));
        // the number large, its unit beside it small: "40 tok/s"
        const b = el("b"), m = value && /^([\d.,]+) (\S.*)$/.exec(value);
        if (m) b.append(m[1], el("small", "", " " + m[2]));
        else b.textContent = value || "—";
        // a hit rate's exact share on hover
        if (value && label === "Cache") f.title = hitTip(read, prompt);
        f.append(b, el("span", "", t(label)));
        box.append(f);
      }
      return box;
    };
    return { text, card };
  }
  function tryWhy(r, i) {
    const tr = r.tries[i], said = trySaid(r, i);
    // a prompt turned away is turned away at every level: the level is no part of it
    if (!tr.effort || !r.effort || r.effort === tr.effort || tr.fail === "prompt") return said;
    const agent = agentName(r.agent);
    return said + (/[。！？]$/.test(said) ? "" : " ") + (tr.fixed
      ? t("The group fixes this model at {fixed} reasoning, in place of the {asked} {agent} asked for.", { fixed: tr.fixed, asked: r.effort, agent })
      : tr.ruleEffort
      ? t("The rule asks this model for {level} reasoning, in place of the {asked} {agent} asked for.", { level: tr.effort, asked: r.effort, agent })
      : tr.picked
      ? t("The turn's pick replaced the {asked} {agent} asked for.", { asked: r.effort, agent })
      : t("{level} is the model's nearest to the {asked} {agent} asked for.", { level: tr.effort, asked: r.effort, agent }));
  }

  // where a try's time went (gateway.TryNet, Discord Magic_zero: the
  // gateway looked slow): magpie's own, the network's on the way out, and
  // the vendor's, from the try's start to its end, the parts that took
  // none left out. Only a try whose request magpie sent itself has it: one
  // that went out some other way (a plugin's own fetch), or a trace from
  // before magpie measured it, says nothing more than the time it took.
  const ms1 = (n) => n < 10 ? t("{n} ms", { n: (Math.round(n * 10) / 10).toString() }) : took(Math.round(n));
  function timeParts(tr) {
    const n = tr.net, out = [], add = (who, label, v) => { if (v >= 0.1) out.push({ who, label, v }); };
    // the request's masking, before its first try (Route.masking)
    add("magpie", "Masking", tr.masking || 0);
    // and the turn's classifiers, asked before it too (deciding)
    add("magpie", "Classifier", tr.deciding || 0);
    if (!n) return out;
    add("magpie", "Waiting for a slot", tr.queued || 0);
    add("magpie", "In magpie", n.own || 0);
    add("net", "Requests before it", n.before || 0);
    // what's left of the pool's wait once a dial is out is a rounding
    if ((n.pool || 0) >= 1) add("net", "Waiting for a connection", n.pool);
    add("net", "DNS", n.dns || 0);
    add("net", "Connecting", n.connect || 0);
    add("net", "TLS", n.tls || 0);
    add("net", "Sending", n.send || 0);
    add("vendor", "Vendor (first byte)", n.wait || 0);
    const head = n.head || 0;
    if (tr.ttft > 0) {
      add("vendor", "First token", tr.ttft - head);
      add("vendor", "Streaming", (tr.ms || 0) - tr.ttft);
    } else add("vendor", "Reading the reply", (tr.ms || 0) - head);
    return out;
  }
  // deciding: the ms a request waited on its group's classifier, and on
  // those of the groups in it, before its first try; an answer given
  // before for the same message took no asking (Classified.cached)
  function deciding(r) {
    let ms = 0;
    for (const x of [r.rule, ...(r.nested || []).map((n) => n.rule)]) {
      const c = x?.classified;
      if (c && !c.cached && c.ms > 0) ms += c.ms;
    }
    return ms;
  }
  // why a run was claude -p, by gateway.claudePrint's code
  const ENTRY_WHY = {
    off: "the interactive mode is turned off",
    os: "this system can't run the interactive mode",
    "no-shim": "this system can't run the interactive mode",
    missing: "Claude Code isn't installed on this computer",
    image: "the request has an image known by its URL, which only claude -p takes",
    "third-party": "the interactive mode was turned away over this agent's system prompt",
    unpasted: "the interactive mode here didn't take the message, or an image pasted into it; the plan counts claude -p at about twice the interactive mode's, and it starts without the interactive run's cache",
    "cache-marks": "the client's cache marks keep history that a fresh interactive run would write again",
  };
  // entryNote: what a try's entry point chip says (Try.Entry)
  function entryNote(tr) {
    if (tr.entry === "tui") return t("Claude Code ran this request in its interactive mode (TUI)");
    const why = ENTRY_WHY[tr.entryWhy];
    return t("Claude Code ran this request as claude -p") + (why ? ": " + t(why) : "");
  }
  const WHO = { magpie: "magpie {ms}", net: "network {ms}", vendor: "vendor {ms}" };
  // why a try that went out some other way has no split (gateway.sentBy)
  const SENT_BY = {
    plugin: "Its plugin sent this request itself, so magpie can't split its time",
    claude: "Claude Code sent this request itself, so magpie can't split its time",
  };
  function timeSaid(tr) {
    const parts = timeParts(tr);
    if (!parts.length) return "";
    const sum = {};
    for (const p of parts) sum[p.who] = (sum[p.who] || 0) + p.v;
    const whose = Object.keys(WHO).filter((k) => sum[k] > 0).map((k) => t(WHO[k], { ms: ms1(sum[k]) }));
    return [t("Where the time went"), whose.join(" · "), parts.map((p) => t(p.label) + " " + ms1(p.v)).join(" · ")].filter(Boolean).join(": ");
  }
  function timeElement(tr) {
    const parts = timeParts(tr), total = parts.reduce((a, p) => a + p.v, 0) || 1;
    const box = el("div", "rt-time");
    const head = el("div", "rt-time-head", t("Where the time went"));
    const sum = {};
    for (const p of parts) sum[p.who] = (sum[p.who] || 0) + p.v;
    for (const k of Object.keys(WHO)) if (sum[k] > 0) head.append(el("span", "rt-time-who " + k, t(WHO[k], { ms: ms1(sum[k]) })));
    const bar = el("div", "rt-time-bar");
    bar.setAttribute("aria-hidden", "true");
    const list = el("ul", "rt-time-parts");
    for (const p of parts) {
      const seg = el("span", p.who);
      seg.style.flexGrow = String(p.v / total);
      seg.title = t(p.label) + " " + ms1(p.v);
      bar.append(seg);
      const li = el("li", p.who);
      li.append(el("span", "k", t(p.label)), el("span", "v", ms1(p.v)));
      list.append(li);
    }
    box.append(head, bar, list);
    return box;
  }

  // what the gateway adds to WorkBuddy's "unapproved channel" refusal
  // (provider.WBRefusedHint, #182): the agent gets it in English, the page
  // says it apart from the vendor's words, in its own language
  const WB_REFUSED = "WorkBuddy refuses chats from Codex and Claude Code (their system prompt); use it from Hermes, OpenCode or Pi, or add another provider to this group";
  // what it adds to a vendor's edge firewall's block page (provider.BlockedHint)
  const BLOCKED = "the provider's network firewall blocked requests from this IP; wait a while, or switch to another network or proxy";
  // what the ZCode plugin adds to the Start Plan's 405 code 3012, an
  // account ZCode's risk control blocked (provider.ZCodeRestrictedHint,
  // plugins#348)
  const ZCODE_BLOCKED = "ZCode's risk control blocked this account for unusual activity (code 3012); it rests, and the group's other providers are used. If the ZCode app fails on this account too, only ZCode support can lift the block";
  // what it adds to Antigravity's 429 for Claude Code's and the Agent SDK's
  // system prompt (antigravityTurnedAwayHint, #666, #1425)
  const AG_TURNED_AWAY = "Antigravity answers this 429 to the system prompt of Claude Code and the Claude Agent SDK (Claude Desktop's chats) whatever quota is left, so it is not a quota and waiting won't help; use another provider for these chats, or put one after Antigravity in a routing group";
  // what it adds to the same 429 for Codex's own GPT-5 system prompt, which
  // a thread begun on a GPT model keeps after a switch (antigravityCodexHint)
  const AG_CODEX = "Antigravity answers this 429 to Codex's own system prompt for GPT-5 models whatever quota is left, so it is not a quota and waiting won't help; a Codex chat begun on a GPT model keeps that prompt after a model switch or a fork, so start a new chat on this model";
  // what it adds to the same 429 for Hermes Agent's persona, today's or the
  // earlier one (antigravityHermesHint)
  const AG_HERMES = "Antigravity answers this 429 to Hermes Agent's default persona (\"You are Hermes Agent, …\" in its SOUL.md), the current one and the earlier one alike, whatever quota is left, so it is not a quota and waiting won't help; magpie sends it as \"You're Hermes Agent, …\", which goes through, so start SOUL.md another way, or use another provider for these chats";
  // ... for OpenCode's prompts (antigravityOpenCodeHint)
  const AG_OPENCODE = "Antigravity answers this 429 to OpenCode's system prompt (\"You are OpenCode, …\") whatever quota is left, so it is not a quota and waiting won't help; magpie sends that line as \"You're OpenCode, …\", which goes through, so use another provider for these chats, or put one after Antigravity in a routing group";
  // ... for Codex's prompt for a model it has none of its own for
  // (antigravityCodexCLIHint)
  const AG_CODEX_CLI = "Antigravity answers this 429 to Codex's prompt for a model it has none of its own for (\"You are a coding agent running in the Codex CLI\") whatever quota is left, so it is not a quota and waiting won't help; magpie sends that line as \"You're …\", which goes through, so use another provider for these chats, or put one after Antigravity in a routing group";
  // ... for pi's default prompt (antigravityPiHint)
  const AG_PI = "Antigravity answers this 429 to pi's default system prompt (\"You are a coding assistant running inside pi\") whatever quota is left, so it is not a quota and waiting won't help; magpie sends that line as \"running within pi\", which goes through, so give pi a system prompt of your own (--system-prompt) or use another provider for these chats";
  // what it adds to the same 429 for oh-my-pi's RFC 2119 line
  // (antigravityRFCHint)
  const AG_RFC = "Antigravity answers this 429 to the line \"RFC 2119 keywords: MUST, REQUIRED, SHOULD, RECOMMENDED, MAY, OPTIONAL.\" that starts oh-my-pi (omp)'s system prompt, and to any prompt that has it, whatever quota is left, so it is not a quota and waiting won't help; magpie sends that line as \"RFC 2119 key words: …\", which goes through, so this one came from a copy of it that was worded another way";
  // what it adds to WorkBuddy's 403 11140 for an account it restricted
  // (provider.WBRestrictedHint, #1849)
  const WB_RESTRICTED = "WorkBuddy restricted this account for unusual activity; it stays out until WorkBuddy lifts that, which an appeal (Submit feedback in WorkBuddy) asks for";
  // what it adds to GitHub's refusal of a Copilot account under its terms
  // (provider.CopilotToSHint)
  const COPILOT_TOS = "GitHub turned this account's Copilot requests away under its Terms of Service (its limits on automated and heavy use), not for its sign-in, so signing in again doesn't help; the account rests, and other accounts and providers are used. If it lasts, look for mail from GitHub about the account, or ask GitHub Support";
  // what it adds to the Cline API's 401 for a ClinePass key it doesn't
  // take, whose own words tell the user to update Cline
  // (provider.ClineKeyHint)
  const CLINE_KEY = "Cline didn't take this provider's API key: it is mistyped, deleted, or not a Cline API key. Its advice to update applies to Cline's own app, not to magpie; make a key at app.cline.bot under Settings › API Keys and paste it into this provider";
  const HINTS = [WB_REFUSED, BLOCKED, ZCODE_BLOCKED, AG_TURNED_AWAY, AG_CODEX, AG_HERMES, AG_OPENCODE, AG_CODEX_CLI, AG_PI, AG_RFC, WB_RESTRICTED, COPILOT_TOS, CLINE_KEY];

  function trySaid(r, i) {
    const tr = r.tries[i], w = tried(r, tr), agent = agentName(r.agent);
    let name = w ? `${who(w)} (${w.model})` : idShown(tr.id);
    // Copilot's Auto: the model it picked last, which this try went as
    if (w && tr.auto?.length) name = `${who(w)} (${w.model} → ${tr.auto[tr.auto.length - 1].model})`;
    if (tr.effort && tr.fail !== "prompt") name += " " + t("at {level} reasoning", { level: tr.effort });
    if (!tr.done) return t("{who} is answering…", { who: name });
    // what came of a try is what the gateway did next, never guessed from
    // where it stood in the order: a later try is the request going on,
    // as the gateway appends one only as it asks it, and with none the
    // error ended the request, the agent's once the route is done (#2281)
    const next = r.tries[i + 1], nw = next && tried(r, next);
    // a Codex reset spent by itself: with Codex's own sign-in the one try
    // it was spent for is the one that then answered
    const spent = tr.reset && tr.status < 400
      ? t("Its week was used up, so one of {account}'s Codex resets was used by itself first.", { account: userShown(w?.provider, tr.reset.who) }) + " "
      // Codex's own sign-in asked again onto its credits: the one try
      : tr.credits && tr.status < 400
      ? t("Its allowance had just run out and it was refused, so it was asked again at once to spend its credits.") + " "
      : "";
    if (tr.status < 400 && tr.fail)
      return tr.rest
        ? t("{who} began answering, then broke off · {fail}. {agent} got what was said before the error; {how}, so {agent}'s next request goes to another first.",
          { who: name, fail: failWord(tr.fail, tr.rest), how: restHow(tr.rest, at(tr.start) + (tr.ms || 0)), agent })
        : t("{who} began answering, then broke off. {agent} got what was said before the error; the conversation isn't kept on {who} for its next request.", { who: name, agent });
    if (tr.status < 400) {
      const tk = (r.tokens ? " · " + t("{n} tokens", { n: tokens(r.tokens) }) : "") + firstNote(r, tr);
      return spent + (i > 0
        ? t("{who} answered in {ms}{tk}. {agent} got one clean reply and never saw the {n} that failed first.", { who: name, ms: took(tr.ms), tk, agent, n: i })
        : t("{who} answered in {ms}{tk}.", { who: name, ms: took(tr.ms), tk }));
    }
    if (tr.reset)
      return t("{who} answered {status}: its week is used up and nobody else could take the request, so one of {account}'s Codex resets was used by itself and the request is asked again, before any of the reply reaches {agent}.",
        { who: name, status: tr.status, account: userShown(w?.provider, tr.reset.who), agent });
    // a Codex account that holds credits, refused as its allowance ran
    // out: asked again at once, for the vendor to spend its credits
    if (tr.credits)
      return t("{who} answered {status}: its allowance had just run out, but the account holds credits, which the vendor spends once the allowance is used up, so it is asked again at once, before any of the reply reaches {agent}.",
        { who: name, status: tr.status, agent });
    if (tr.fail === "canceled")
      return t("{agent} canceled the request while {who} was answering: nobody failed, so nobody rests and nobody else is asked.", { who: name, agent });
    if (tr.fail === "auth")
      return next
        ? t("{who} could not authenticate. Sign in again in magpie; this login is not retried. The request went to {next}.", { who: name, next: nw ? who(nw) : t("the next") })
        : t("{who} could not authenticate. Sign in again in magpie; this login is not retried. No other account could answer.", { who: name });
    if (tr.fail === "foreign")
      return t("{who} couldn't read the reasoning another account wrote earlier in this conversation, so it is asked again without it, before any of the reply reaches {agent}.", { who: name, agent });
    if (tr.fail === "floor")
      return t("{who} takes no request for a reply as short as this one asked for, so it is asked again for the shortest it gives, before any of the reply reaches {agent}.", { who: name, agent });
    if (tr.fail === "update")
      return t("{who} turned away the reasoning effort changed mid-conversation as an update that keeps its cache, so it is asked again at the new effort the usual way, before any of the reply reaches {agent}.", { who: name, agent });
    if (tr.fail === "verify" && !r.tries[i + 1])
      return t("{who} answered {status}: the vendor wants the account verified before it serves it again, and nobody is left to try, so {agent} gets the error with how to verify it. For a minute {agent}'s retries get the same answer without asking the vendor.", { who: name, status: tr.status, agent });
    if (tr.fail === "refused")
      return r.tries[i + 1]
        ? t("{who}'s safety filter refused the request before saying anything, so it goes on to the next before any of the reply reaches {agent}. Nothing is wrong with {who}, so it doesn't rest.", { who: name, agent })
        : t("{who}'s safety filter refused the request before saying anything, and nobody is left to try, so {agent} gets an error saying so, not an empty reply to ask again for.", { who: name, agent });
    if (tr.fail === "prompt")
      return r.tries[i + 1]
        ? t("{who} answered {status}: the vendor turns away {agent}'s system prompt whichever account it goes to, so it goes on to the next before any of the reply reaches {agent}. Nothing is wrong with {who}, so it doesn't rest.", { who: name, status: tr.status, agent })
        : t("{who} answered {status}: the vendor turns away {agent}'s system prompt whichever account it goes to, and nobody else is left to try, so {agent} gets the error. Nothing is wrong with {who}, so it doesn't rest.", { who: name, status: tr.status, agent });
    if (tr.fail === "sight")
      return t("{who} answered {status}: it takes no images, so it is asked again with the images described by the image recognition model, before any of the reply reaches {agent}. Later requests to it are described first. Nothing is wrong with {who}, so it doesn't rest.", { who: name, status: tr.status, agent });
    if (tr.fail === "toolimages")
      return t("{who} answered {status}: it takes no image in a tool's result, so it is asked again with the tool's images in a message after the result, before any of the reply reaches {agent}. Later requests to it are sent the same way. Nothing is wrong with {who}, so it doesn't rest.", { who: name, status: tr.status, agent });
    if (tr.fail === "shape")
      return t("{who} answered {status}: its API couldn't read something in the request that another's may, so it goes on to the next before any of the reply reaches {agent}. Nothing is wrong with {who}, so it doesn't rest.", { who: name, status: tr.status, agent });
    if (tr.fail === "effort")
      return r.tries[i + 1]
        ? t("{who} answered {status}: its plan doesn't take the reasoning effort asked for, so another account goes on with it before any of the reply reaches {agent}. {who} serves other efforts, so it doesn't rest.", { who: name, status: tr.status, agent })
        : t("{who} answered {status}: its plan doesn't take the reasoning effort asked for, and no account left that does could answer, so {agent} gets an error saying so.", { who: name, status: tr.status, agent });
    if (tr.fail === "slow")
      // the last one left, let go once at FirstToken and asked again on a
      // new connection (lastCut, uk.jent on Discord)
      return next && next.id === tr.id && next.model === tr.model
        ? t("{who} hadn't begun answering after {ms}, so it was asked again once, on a new connection, before any of it reached {agent}, and then waited for. Nothing is wrong with {who}, so it doesn't rest.", { who: name, ms: took(tr.ms), agent })
        : !next && r.done
        ? t("{who} hadn't begun answering after {ms}, and nobody is left to try, so {agent} gets the error.", { who: name, ms: took(tr.ms), agent })
        // slow again and again on this account: its model rests here
        : tr.rest
        ? t("{who} hadn't begun answering after {ms}, {n} times in a row, so the request went on to the next before any of it reached {agent}. It rests {d} for {model} alone, longer each time it is slow again; its other models answer as before.",
          { who: name, ms: took(tr.ms), n: tr.rest.failures, model: tr.rest.model || tr.model, d: dur(at(tr.rest.until) - at(tr.start) - (tr.ms || 0)), agent })
        : t("{who} hadn't begun answering after {ms}, so the request went on to the next before any of it reached {agent}. Nothing is wrong with {who}, so it doesn't rest.", { who: name, ms: took(tr.ms), agent });
    // this computer had no network (usrname1833 on Discord)
    if (tr.fail === "offline")
      return r.tries[i + 1]
        ? t("{who}: this computer had no network, so the request never reached the vendor and goes on to the next. Nothing is wrong with {who}, so it doesn't rest: once the network is back it is asked first again.", { who: name })
        : t("{who}: this computer had no network, so the request never reached the vendor, and nobody is left to try: {agent} gets the error. Nothing is wrong with {who}, so it doesn't rest.", { who: name, agent });
    // the connection to a subscription's host broke or was never made
    // (Conan on Discord): the way there, not the account
    if (tr.fail === "unreached")
      return r.tries[i + 1]
        ? t("{who} got no reply: the connection to its host broke or couldn't be made, so the request is asked again. Nothing is wrong with {who}'s account, so it doesn't rest.", { who: name })
        : t("{who} got no reply: the connection to its host broke or couldn't be made, and nobody left goes another way: {agent} gets the error. Nothing is wrong with {who}'s account, so it doesn't rest. Check the network or proxy to that host.", { who: name, agent });
    if (tr.fail === "proxy")
      return r.tries[i + 1]
        ? t("{who}: the proxy magpie goes through didn't take the connection, so the request never reached the vendor and goes on to the next. Nothing is wrong with {who}, so it doesn't rest: once the proxy is up it is asked first again.", { who: name })
        : t("{who}: the proxy magpie goes through didn't take the connection, so the request never reached the vendor, and nobody is left to try: {agent} gets the error. Start the proxy, or change it in Settings.", { who: name, agent });
    if (tr.fail === "local_capacity")
      return r.tries[i + 1]
        ? t("{who}: magpie's local plugin host had no free call slot, so the request never reached the vendor and moves to a non-plugin candidate. Nothing is wrong with {who}, so it doesn't rest.", { who: name })
        : t("{who}: magpie's local plugin host had no free call slot, so the request never reached the vendor, and {agent} gets the local capacity error. Nothing is wrong with {who}, so it doesn't rest.", { who: name, agent });
    // the agent left while magpie waited to ask again (#1894): the
    // story ends there, not on a retry that never came
    if (tr.gone)
      return t("{who} answered {status} · {fail}, and was to be asked again in {d}, but {agent} canceled the request before then, so nobody is asked again.",
        { who: name, status: tr.status, fail: failWord(tr.fail, tr.rest), d: took(tr.again), agent });
    if (tr.replan)
      return t("{who} answered {status} · {fail}, and every member had failed with an error that may pass, so after {d} the {n} of them are asked again, in turn, before any of the reply reaches {agent}. The group waits up to {p} for one to answer.",
        { who: name, status: tr.status, fail: failWord(tr.fail, tr.rest), d: took(tr.again), n: tr.replan, p: took((tr.patience || 0) * 1000), agent });
    // kept on it for its cache, so asked once more before it moves (jiabubu)
    if (tr.again && tr.kept)
      return t("{who} answered {status} · {fail}, a failure that may pass. The conversation is kept on {who} for what its vendor cached of it, so it is asked once more in {d} before the request moves to another.",
        { who: name, status: tr.status, fail: failWord(tr.fail, tr.rest), d: took(tr.again) });
    if (tr.again)
      return t("{who} answered {status} · {fail}, and nobody else is left to ask — a failure that may pass, so it is tried again in {d}, before any of the reply reaches {agent}.",
        { who: name, status: tr.status, fail: failWord(tr.fail, tr.rest), d: took(tr.again), agent });
    // the last one left out of its allowance, after another failed
    // otherwise: the agent was told that one's error (Try.Earlier)
    if (tr.earlier && !next)
      return t("{who} answered {status} and nobody is left to try. {agent} gets the error an earlier try gave, not this used-up allowance, so it doesn't stop as if every account were out.", { who: name, status: tr.status, agent });
    // its provider passes errors on as they come (Try.Passed): the
    // setting stopped it here, not the error (Boss_Xiaoyin on X)
    if (tr.passed && !next)
      return t("{who} answered {status}. Its provider's Errors is set to Pass through, so {agent} gets the error as it came: no other account is asked, and nobody rests.",
        { who: name, status: tr.status, agent });
    // the error came, and nothing after it is known yet
    if (!next && !r.done) return t("{who} answered {status}.", { who: name, status: tr.status });
    const how = tr.rest && restHow(tr.rest, at(tr.start) + (tr.ms || 0));
    if (next)
      return tr.rest
        ? t("{who} answered {status} · {fail}. {how}; the request goes on to {next} before any of the reply reaches {agent}.",
          { who: name, status: tr.status, fail: failWord(tr.fail, tr.rest), how, next: nw ? who(nw) : t("the next"), agent })
        : t("{who} answered {status}, and the request goes on to {next} before any of the reply reaches {agent}. {who} doesn't rest for it.",
          { who: name, status: tr.status, next: nw ? who(nw) : t("the next"), agent });
    if (tr.rest)
      return t("{who} answered {status} · {fail}. {how}; nobody is left to try, so {agent} gets the error.",
        { who: name, status: tr.status, fail: failWord(tr.fail, tr.rest), how, agent });
    // the gateway stopped here with accounts left in the order: one it
    // would not go on from (the same history refused on every account of
    // a vendor, with no other vendor left)
    return i >= r.order.length - 1
      ? t("{who} answered {status} and nobody is left to try, so {agent} gets the error.", { who: name, status: tr.status, agent })
      : t("{who} answered {status} — an error another account wouldn't fix, so {agent} gets it.", { who: name, status: tr.status, agent });
  }

  // ---------- state ----------

  const routes = new Map(); // id → the latest of each route
  let seq = 0, mine = true, loaded = false, daysAt = 0, by = null;
  // the sessions' listing the routes here were named by (the trace's
  // owners): sent back, so a listing that came after them sends them all
  // again, named — the gateway never holds the trace for it (yyhhyyyyyy on X)
  let owners = null;
  let traceTotals = { requests: 0, rerouted: 0, errors: 0 };
  let offMsg = ""; // why the trace can't be watched here, when it can't
  // the request the window was opened on (?req=), from the tray panel
  let wanted = document.body.classList.contains("window") && Number(params.get("req")) || 0;
  let cur = null;           // the route the header and the log tell of: the newest played
  let pinned = null;        // a past route picked from the strip
  let rows = new Map();     // id → { li, wire, st, bi, tg, w, rid, up }
  // a request's session, and what its agent's own files name it: the
  // list's session heads and the stage's rows read them, the stage from
  // its first pass, so they are made here
  const groupSession = (r) => r.parentSession || r.session || "";
  const sessionKey = (r) => groupSession(r) ? JSON.stringify([r.agent || "other", groupSession(r)]) : "";
  // Other agents' sessions are named from their own files, by the id the
  // agent gave (magpie's X-Magpie-Session can stand in front of it), so a
  // Claude Code session heads its group with its title, not its UUID
  // (#1293). Kept here by agent:id, as each trace update brings its rows
  // anew; a key not asked about yet is asked about at once. Codex's are
  // kept by its thread id, from its own name index, for the same reason.
  const ownSession = (r) => r.native_session || r.session || "";
  const ownKey = (r) => r.agent && r.agent !== "codex" && ownSession(r) ? r.agent + ":" + ownSession(r) : "";
  const otherTitles = new Map(), askedTitles = new Set(), codexNames = new Map(), codexAsked = new Set();
  let namesBusy = false, askSoon = 0;
  const namesDue = new Set(); // asked about, not yet read by a pass
  // the title of the session a request is of, as its agent named it, or
  // nothing: never one matched to it by its prompt (parentMatched), which
  // the list's head says is a guess (connor_yang on Discord)
  const titleOf = (r) => oneLine(!r || r.parentMatched ? "" : r.agent === "codex" ? codexNames.get(groupSession(r)) || "" : otherTitles.get(ownKey(r)) || "");
  // sessionName is what a request's session is called where it has a
  // name: its agent's title for it (the trace's, or one read since), else
  // nothing
  const sessionName = (r) => oneLine(r.sessionTitle) || titleOf(r);
  // oneLine is a title as one line. A title is often its session's first
  // prompt, and WebKit breaks a line at U+2028/U+2029 even under nowrap, so
  // a session's block meant for one line of it stacked every line of the
  // prompt (tz_188 on Discord)
  function oneLine(s) { return s ? String(s).replace(/[\s\u0085]+/g, " ").trim() : ""; }
  const subs = new Map();   // a group in the group's way down → its heading { li, wire, key, up }
  // A provider's keys serving one model, FOLD_AT or more of them side by
  // side, fold into one row that tells of them all (#1319: 53 keys for one
  // model were 53 rows alike); opened, it heads them as a group in the
  // group does. Which are open is remembered by provider and model.
  // A provider's accounts for one model fold the same way, and so does a
  // group in the group, from its heading (Aiirobyte on Discord: a group of
  // many accounts pushed the groups to edit far down the page). Keys start
  // folded; accounts and a group in the group start folded when LONG or
  // more of them, else open. Which the reader opened or folded is kept, by
  // provider and model, or "group/<id>", whatever the default.
  const FOLD_AT = 3, LONG = 6;
  // a route alone on the stage folds under its heading when it has this
  // many rows or more and they run past the window's foot: the long lists
  // asked about (13 and 20 providers), not a stage of six or eight that
  // runs a row past it (skingstyle48487 on X named nine)
  const TALL = 9;
  // Accounts and keys shows this many rows of a longer list, and every
  // one needing the reader, the rest behind Show N more
  const ACTS_SHOWN = 8;
  const folds = new Map();  // foldKey → { li, wire, st, tg, n, w, ids, up, open, pk }
  let keysOpen = new Set(), keysShut = new Set();
  try { keysOpen = new Set(JSON.parse(localStorage.getItem("magpie.routingKeysOpen") || "[]")); } catch {}
  try { keysShut = new Set(JSON.parse(localStorage.getItem("magpie.routingFolded") || "[]")); } catch {}
  const isOpen = (k, dflt) => keysShut.has(k) ? false : keysOpen.has(k) ? true : dflt;
  function keepOpen(k, open) {
    // the reader's own fold: the list's held room goes (holdList)
    listHold.hs = [];
    list.style.minHeight = "";
    if (open) { keysOpen.add(k); keysShut.delete(k); } else { keysOpen.delete(k); keysShut.add(k); }
    keepFolds();
  }
  function keepFolds() {
    try {
      localStorage.setItem("magpie.routingKeysOpen", JSON.stringify([...keysOpen]));
      localStorage.setItem("magpie.routingFolded", JSON.stringify([...keysShut]));
    } catch {}
  }
  // How far the stage opens (ipsikent on X: often only which model a
  // route uses matters, not which provider's account): "" as above, long
  // lists folded; "models" folds every provider's accounts and keys, two
  // or more, into their one row; "accounts" opens each. Both open every
  // group in the group. Picked from the
  // stage head's Expand, kept in localStorage magpie.routingDepth. Picking
  // one forgets what the reader opened or folded on the stage, so every
  // row follows it at once; a row clicked after is kept as before.
  const DEPTHS = [["", "Automatic", "Long lists start folded, short ones open"],
    ["models", "Models", "A row for each provider's model, its accounts and keys folded into it"],
    ["accounts", "Accounts", "A row for each account and key"]];
  let openTo = "";
  try { openTo = localStorage.getItem("magpie.routingDepth") || ""; } catch {}
  if (!DEPTHS.some(([v]) => v === openTo)) openTo = "";
  // a member's bar is its plan's shortest window, not its longest
  // (barWindow), ticked in the same menu, kept in localStorage
  // magpie.routingBarWindow; the groups page's lines follow it
  let barShort = false;
  try { barShort = localStorage.getItem("magpie.routingBarWindow") === "short"; } catch {}
  const BAR_SHORT = "\u0001short";
  // From how many accounts a provider's accounts for one model start
  // folded under Automatic (enocxzlw on X: with many providers, even two
  // accounts read cleaner folded): LONG unless the reader picked 2 to 5 or
  // never in Expand's Fold accounts from, kept in localStorage
  // magpie.routingFoldAt; Accounts and keys folds by it too. Picking one
  // sets Automatic, which it is a part of. Unpicked it is LONG, as before;
  // nothing writes it but the pick, which is kept as picked, LONG too.
  const FOLD_ATS = ["2", "3", "4", "5", String(LONG), "never"], FOLD_AT_PICK = "\u0001foldAt";
  let acctsAt = "";
  try { acctsAt = localStorage.getItem("magpie.routingFoldAt") || ""; } catch {}
  if (!FOLD_ATS.includes(acctsAt)) acctsAt = "";
  const acctsLong = () => acctsAt === "never" ? Infinity : +acctsAt || LONG;
  const acctsAtName = (v) => v === "never" ? t("Never") : t("{n} accounts", { n: +v || LONG });
  // from how many a provider's accounts (acct) or keys start folded. Keys
  // start folded from FOLD_AT, or from fewer when the reader picked fewer:
  // a key is often an account of its own (cxzlw on Discord: 2 picked,
  // Baidu Qianfan's two keys, each a Baidu account, stayed two rows). A
  // pick never opens keys that started folded before it.
  const foldLong = (acct) => acct ? acctsLong() : Math.min(FOLD_AT, acctsLong());
  // a stage fold of n accounts (acct) or keys starts open?
  const foldStartsOpen = (acct, n) => openTo === "accounts" || !openTo && n < foldLong(acct);
  // how many side by side fold: two already when only models are shown,
  // or when the reader folds accounts from two
  const foldAt = (acct) => openTo === "models" ? 2 : !openTo ? Math.min(FOLD_AT, foldLong(acct)) : FOLD_AT;
  {
    depthPick.onclick = (e) => {
      e.stopPropagation();
      if (depthPick.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(depthPick, [...DEPTHS.map(([v, name, title]) => ({ v, name, note: "", title: t(title) })),
        { v: BAR_SHORT, name: "Bars show the shortest window", note: "", ticked: barShort, title: t("An account's bar is its 5 hours, not its week, month or credits") },
        { v: FOLD_AT_PICK, name: "Fold accounts from", note: acctsAtName(acctsAt) }], openTo, (v) => {
        if (v === FOLD_AT_PICK) return pickFoldAt();
        if (v === BAR_SHORT) {
          barShort = !barShort;
          try { if (barShort) localStorage.setItem("magpie.routingBarWindow", "short"); else localStorage.removeItem("magpie.routingBarWindow"); } catch {}
          groupsQuotas = null; // the groups page's lines, drawn again when next read
          render();
          return;
        }
        setDepth(v);
        // the stage's own: Accounts and keys' sums (provider/@, provider/*) stay
        refold((k) => !/\/[@*]$/.test(k));
      }, "Expand routes to", "rt-depth-menu", "right");
      depthMenuOpener();
    };
  }
  function setDepth(v) {
    openTo = v;
    try { if (v) localStorage.setItem("magpie.routingDepth", v); else localStorage.removeItem("magpie.routingDepth"); } catch {}
  }
  // refold forgets what the reader opened or folded on the stage of the
  // folds own(k) says, so they follow the pick at once, and lays it out
  function refold(own) {
    keysOpen = new Set([...keysOpen].filter((k) => !own(k)));
    keysShut = new Set([...keysShut].filter((k) => !own(k)));
    keepFolds();
    const rs = staged();
    if (rs.length) steady(() => rebuild(rs, false));
    render();
    steady(() => renderActs(listed()));
  }
  // Fold accounts from opens its own menu, as a submenu does
  function depthMenuOpener() {
    const b = [...document.querySelectorAll(".rt-depth-menu .pm-item")].at(-1);
    if (!b) return;
    b.setAttribute("role", "menuitem");
    b.removeAttribute("aria-checked");
    b.setAttribute("aria-haspopup", "menu");
    b.classList.add("rt-foldat");
  }
  function pickFoldAt() {
    openProtoMenu(depthPick, FOLD_ATS.map((v) => ({ v, name: acctsAtName(v), literalName: true, note: "" })), acctsAt || String(LONG), (v) => {
      acctsAt = v;
      try { localStorage.setItem("magpie.routingFoldAt", v); } catch {}
      setDepth("");
      // every fold of accounts, on the stage (provider/model@) and in
      // Accounts and keys (provider/@)
      refold((k) => /@$/.test(k));
    }, "Fold accounts from", "rt-depth-menu rt-foldat-menu", "right");
  }
  const agents = new Map(); // agent → { node, ic, name, sub, wire }
  let sets = [];            // the account sets on the stage, in the order they came
  const playing = new Map(); // the routes being played → the gen playing each
  let rp = null;            // a replay playing: see replay
  let day = "", days = [], past = [], pastCut = false; // a kept day looked at ("" for live), the days kept, its routes
  let tallies = null; // today's counts per account or key, from the history read (#3351); live only
  const src = () => rp ? rp.routes : routes; // the routes the stage plays from
  // LINGER is how long an agent's last request on a route stays on the
  // stage once it ends. Agents send the next request of a turn as soon as
  // its tools have run: over a week of one machine's 21k model calls, the
  // gap from one request's end to the same agent's next on the same model
  // was under 1s for 37%, under 5s for 57% and under 12s for 65%, against
  // 72% under a minute; past 12s the gaps are thin (a long tool run, or
  // the person's own turn), so a route idle longer is no longer in use
  const LINGER = 12e3;
  let gen = 0, trips = [], waiters = [];
  // a dot let go at an account waits there while it answers (held: it
  // fades, slowTick), and between flights a dot waits where the last one
  // ended: at magpie for routing to pick, or for the next try after one
  // failed, or at the account for the reply's tokens. Wherever it waits it
  // stays at the end of the wires it waits by as the stage is laid out
  // again, another agent coming onto it, the window resized or the view
  // coming back narrow then wide (#1859: posed once, it stayed where the
  // account had been). Only a held dot followed, so one back at magpie
  // for a try a minute later stayed where magpie had been, floating off
  // every wire (@shittosurunano on X, 12-02). The wires are looked up
  // each time: a stage built again has new ones.
  const holds = new Set(); // packets held at the row that answers
  const rests = new Map(); // packet → the legs it waits at the end of, as they are now
  function holdAll() {
    for (const [dot, legs] of rests) pose({ dot, legs: legs() }, 1);
  }
  const rest = (dot, legs) => { rests.set(dot, legs); pose({ dot, legs: legs() }, 1); };
  let capQ = [], capAt = -1e9, capLo = false, sliding = false;
  const capHold = { w: 0, h: 0, t: 0 }; // the caption's height held (show)
  // the frame loop's own state; see frame below
  let seen = false, lastFrame = 0, ticking = 0, capTimer = 0;
  // moving: something on the stage still moves — a flight, rows sliding to
  // their new places. Only then does the loop ask for frames; an idle stage
  // asks for none (#2827: a frame every vsync, nothing drawn, cost a
  // renderer without a GPU a core and more). A caption waiting its turn
  // (up to 1.7s, and three may wait) is not motion: a timer wakes the loop
  // when it is due (capLater). Asking for a frame every vsync until then
  // kept the Routing page busy with motion reduced, where nothing flies
  // (氘氚 on Discord)
  const moving = () => trips.length > 0 || slides.size > 0 || sliding;
  const capGap = () => capLo && !capQ[0].lo ? 500 : 1700;
  function capLater() {
    clearTimeout(capTimer);
    capTimer = setTimeout(() => { capTimer = 0; kick(); }, Math.max(0, capAt + capGap() - performance.now()) + 8);
  }
  // kick wakes the loop for new motion. Waking from idle is not a gap in
  // the frames — the page was in sight and still — so the gap resume()
  // looks for counts from now
  function kick() {
    if (ticking || !shown()) return;
    if (seen) lastFrame = performance.now();
    ticking = requestAnimationFrame(frame);
  }

  // fly carries a dot along paths one after another, as one flight — and
  // the magpie holding it in its beak, if there is one
  const fly = (dot, bird, legs, ms) => new Promise((res) => {
    rests.delete(dot); // it waits no more: it flies
    if (!shown()) { res(); return; } // no hidden frame is needed to finish it
    const tr = { dot, bird, legs, t0: performance.now(), ms: still() ? 0 : ms, res, g: gen };
    pose(tr, 0);
    trips.push(tr);
    kick();
  }).finally(() => { for (const l of legs) if (l.j) l.p.remove(); });

  // measured is a path's length, and the tips of it flights met, for the d
  // it had: measured again only when its d changes. Every frame poses
  // every flight, and measured each leg and each wire end anew — with
  // three agents sending at once, ~10 s of a 40 s look at the page went to
  // getTotalLength and getPointAtLength alone, and the page lagged
  // (yg6888 on X: "打开页面很卡").
  // Neither is asked of the browser for a d of magpie's own: its length is
  // that of its points (flat) and the wire ends a flight meets are read
  // from it (wireEnds). While rows slide every wire's d is new each frame,
  // and getTotalLength on each was a quarter of a busy page's time
  // (#3813).
  const measured = new WeakMap(); // path → { d, L, tips, pts, flat, ends }
  // p is undefined for a row with no wire yet: a folded group in a group
  // while the stage is rebuilt (#8767)
  function measure(p) {
    const d = p?.isConnected && p.getAttribute("d");
    if (!d) return null;
    let m = measured.get(p);
    if (!m || m.d !== d) measured.set(p, m = { d, tips: [], pts: [] });
    return m;
  }
  const lengthOf = (p, m) => {
    if (m.L === undefined) {
      if (m.flat === undefined) m.flat = flat(m.d);
      m.L = m.flat ? m.flat.len[m.flat.len.length - 1] : p.getTotalLength?.() || 0;
    }
    return m.L;
  };
  const pathLength = (p) => { const m = measure(p); return m ? lengthOf(p, m) : 0; };
  // pointAt is the point s along p, read between the points measured every
  // ptStep along it, each measured once for its d: every flight asked
  // getPointAtLength three times a frame, and the flights on one wire asked
  // for the same points again. Between two points 8 px apart, a wire's
  // curve is off its chord by a fraction of a pixel.
  const ptStep = 8;
  // flat is a d as points close together, with the length along it to
  // each, read once for its d: getPointAtLength walks the path from its
  // start on each call, and in WebKit the flights along wires to keys
  // hundreds of rows down spent a sixth of the page's time in it (#3164).
  // Only what the stage draws with, an absolute M then L, Q and C; any
  // other d is read from the browser, a point every ptStep
  function flat(d) {
    const n = d.match(/[A-Za-z]|-?(?:\d+\.?\d*|\.\d+)(?:e[-+]?\d+)?/gi) || [], k = { M: 2, L: 2, Q: 4, C: 6 };
    const xs = [], ys = [], len = [];
    const to = (x, y) => {
      const j = xs.length - 1;
      len.push(j < 0 ? 0 : len[j] + Math.hypot(x - xs[j], y - ys[j]));
      xs.push(x); ys.push(y);
    };
    let c = "";
    for (let i = 0; i < n.length;) {
      if (/[A-Za-z]/.test(n[i])) { c = n[i++]; continue; }
      if (!k[c] || (c === "M" && xs.length)) return null;
      const a = n.slice(i, i += k[c]).map(Number);
      if (a.length < k[c] || a.some(isNaN)) return null;
      if (c === "M") { to(a[0], a[1]); c = "L"; continue; }
      if (!xs.length) return null;
      const P = [xs[xs.length - 1], ys[ys.length - 1], ...a];
      if (c === "L") { to(a[0], a[1]); continue; }
      // pieces no longer than 2 px along the curve's control points
      let hull = 0;
      for (let j = 2; j < P.length; j += 2) hull += Math.hypot(P[j] - P[j - 2], P[j + 1] - P[j - 1]);
      const steps = Math.max(1, Math.ceil(hull / 2));
      for (let j = 1; j <= steps; j++) {
        const t = j / steps, u = 1 - t;
        const w = c === "Q" ? [u * u, 2 * u * t, t * t] : [u * u * u, 3 * u * u * t, 3 * u * t * t, t * t * t];
        let x = 0, y = 0;
        w.forEach((wi, q) => { x += wi * P[2 * q]; y += wi * P[2 * q + 1]; });
        to(x, y);
      }
    }
    return xs.length > 1 && len[len.length - 1] > 0 ? { xs, ys, len } : null;
  }
  function pointAt(p, s) {
    const m = measure(p);
    if (!m || !lengthOf(p, m)) return p.getPointAtLength(s);
    s = Math.max(0, Math.min(m.L, s));
    if (m.flat) {
      const { xs, ys, len } = m.flat, u = s;
      let lo = 0, hi = len.length - 1;
      while (hi - lo > 1) { const mid = (lo + hi) >> 1; if (len[mid] <= u) lo = mid; else hi = mid; }
      const f = len[hi] > len[lo] ? (u - len[lo]) / (len[hi] - len[lo]) : 0;
      return { x: xs[lo] + (xs[hi] - xs[lo]) * f, y: ys[lo] + (ys[hi] - ys[lo]) * f };
    }
    const k = Math.floor(s / ptStep), s0 = k * ptStep, s1 = Math.min(m.L, s0 + ptStep);
    const at = (i, si) => m.pts[i] || (m.pts[i] = p.getPointAtLength(si));
    const a = at(k, s0);
    if (s === s0 || s1 <= s0) return a;
    const b = at(k + 1, s1), f = (s - s0) / (s1 - s0);
    return { x: a.x + (b.x - a.x) * f, y: a.y + (b.y - a.y) * f };
  }

  // tip is where a flight meets a wire's end or start, and which way it
  // heads there: along the wire, or back along it
  const tip = (p, atEnd, back) => () => {
    const m = measure(p);
    if (!m) return null; // not laid out: nowhere to meet it yet
    const key = (atEnd ? 2 : 0) + (back ? 1 : 0);
    if (m.tips[key]) return m.tips[key];
    if (m.ends === undefined) m.ends = wireEnds(m.d);
    let a, tx, ty;
    if (m.ends) {
      const e = m.ends[atEnd ? 1 : 0];
      a = e; tx = e.tx; ty = e.ty;
    } else {
      const L = lengthOf(p, m);
      if (!L) return null;
      a = p.getPointAtLength(atEnd ? L : 0);
      const b = p.getPointAtLength(atEnd ? Math.max(0, L - 2) : Math.min(L, 2));
      tx = atEnd ? a.x - b.x : b.x - a.x; ty = atEnd ? a.y - b.y : b.y - a.y;
    }
    if (back) { tx = -tx; ty = -ty; }
    const n = Math.hypot(tx, ty) || 1;
    return m.tips[key] = { x: a.x, y: a.y, tx: tx / n, ty: ty / n };
  };
  // wireEnds are a d's start and end, each with the way it heads there (along
  // the path at its end, into it at its start), read off its first and
  // last pieces: the line or control point next to each end that isn't
  // the end itself. Only for magpie's own absolute M, L, Q and C, and
  // null for any other d, or one with no way at all, which the browser
  // measures instead.
  function wireEnds(d) {
    const n = d.match(/[A-Za-z]|-?(?:\d+\.?\d*|\.\d+)(?:e[-+]?\d+)?/gi) || [], k = { M: 2, L: 2, Q: 4, C: 6 };
    const pts = []; // [x, y], each point the d names in turn
    let c = "";
    for (let i = 0; i < n.length;) {
      if (/[A-Za-z]/.test(n[i])) { c = n[i++]; continue; }
      if (!k[c] || (c === "M" && pts.length)) return null;
      const a = n.slice(i, i += k[c]).map(Number);
      if (a.length < k[c] || a.some(isNaN)) return null;
      for (let j = 0; j < a.length; j += 2) pts.push([a[j], a[j + 1]]);
      if (c === "M") c = "L";
    }
    if (pts.length < 2) return null;
    const way = (from, step) => {
      const [x, y] = pts[from];
      for (let j = from + step; j >= 0 && j < pts.length; j += step) {
        const tx = (pts[j][0] - x) * step, ty = (pts[j][1] - y) * step, h = Math.hypot(tx, ty);
        if (h > 1e-9) return { x, y, tx: tx / h, ty: ty / h };
      }
      return null;
    };
    // at its start, from the start to what comes next; at its end, from
    // what came before to the end
    const s = way(0, 1), e = way(pts.length - 1, -1);
    return s && e ? [s, e] : null;
  }
  // via is the way through magpie from one wire to the next: an arc along
  // its edge, carrying on the way the flight came in and leaving the way
  // the next wire goes — or, out the side it came in, a loop round inside.
  // It follows the wires as they move.
  function via(from, to) {
    const p = document.createElementNS(NS, "path");
    p.setAttribute("class", "via");
    sky.appendChild(p);
    // j runs each frame a flight is on it: the arc is laid again only when
    // a wire's end moved, not made anew sixty times a second (#1481)
    let ax = NaN, ay = NaN, atx = NaN, aty = NaN, bx = NaN, by = NaN, btx = NaN, bty = NaN;
    const j = () => {
      const a = from(), b = to();
      if (!a || !b) { p.removeAttribute("d"); ax = NaN; return; }
      if (a.x === ax && a.y === ay && a.tx === atx && a.ty === aty && b.x === bx && b.y === by && b.tx === btx && b.ty === bty) return;
      ax = a.x; ay = a.y; atx = a.tx; aty = a.ty; bx = b.x; by = b.y; btx = b.tx; bty = b.ty;
      const dx = b.x - a.x, dy = b.y - a.y, dist = Math.hypot(dx, dy);
      let c1, c2;
      if (dist < 4) {
        const h = hub.getBoundingClientRect(), k = Math.min(h.width, h.height) * .42, m = k * .6;
        const nx = a.ty, ny = -a.tx;
        c1 = [a.x + a.tx * k - nx * m, a.y + a.ty * k - ny * m];
        c2 = [b.x - b.tx * k + nx * m, b.y - b.ty * k + ny * m];
      } else {
        // the sky is over the cards (the owner, 11-09): a magpie crossing
        // magpie's box keeps to its edge, off its name and address. Side
        // to side it goes along the top edge; round a corner, by it.
        // the box layout read with the wires, not read again: a read here
        // laid the stage out again mid-flight
        const h = hubBox || { l: 0, t: 0, r: 0, b: 0 }, L = h.l, T = h.t, R = h.r, B = h.b, wide = R > L;
        const side = (p) => { const e = [Math.abs(p.x - L), Math.abs(p.y - T), Math.abs(p.x - R), Math.abs(p.y - B)]; return e.indexOf(Math.min(...e)); }; // left, top, right, bottom
        const sa = side(a), sb = side(b);
        if (wide && sa % 2 === 0 && sb % 2 === 0 && sa !== sb) {
          // up the side it came in, over the top a little above the edge
          // ((a.y + 3cy + 3cy + b.y) / 8 = T - 8) and down the side it
          // leaves by: the magpie trails its dot, and anywhere lower its
          // tail swept the name
          const cy = (8 * (T - 8) - a.y - b.y) / 6;
          c1 = [a.x, cy];
          c2 = [b.x, cy];
        } else if (wide && sa % 2 !== sb % 2) {
          const x = sa % 2 === 0 ? a.x : b.x, y = sa % 2 === 1 ? a.y : b.y;
          c1 = [x, y];
          c2 = [x, y];
        } else {
          const k = dist * .38, l = Math.min(16, dist * .12), nx = dy / dist, ny = -dx / dist;
          c1 = [a.x + a.tx * k + nx * l, a.y + a.ty * k + ny * l];
          c2 = [b.x - b.tx * k + nx * l, b.y - b.ty * k + ny * l];
        }
      }
      // set only when it moved: a new d is measured again (measure)
      const d = `M${a.x} ${a.y} C${c1[0]} ${c1[1]} ${c2[0]} ${c2[1]} ${b.x} ${b.y}`;
      if (p.getAttribute("d") !== d) p.setAttribute("d", d);
    };
    j();
    return { p, j };
  }
  const until = (f) => f() ? Promise.resolve() : new Promise((res) => waiters.push({ f, res }));
  const wake = () => { const w = waiters; waiters = []; for (const x of w) if (x.f()) x.res(); else waiters.push(x); };
  function say(s, lo) {
    if (!s) return;
    if (!shown()) { capQ = []; show({ s, lo }); return; }
    if (lo && capQ.length) return;
    if (!lo) capQ = capQ.filter((c) => !c.lo);
    capQ.push({ s, lo });
    if (capQ.length > 3) capQ.shift();
    kick();
  }
  // a caption is words, or a try's answer laid out (answered), its words
  // on hover
  function show(c) {
    capLo = !!c.lo;
    if (c.s.card) { cap.replaceChildren(c.s.card()); cap.title = c.s.text; }
    else { cap.textContent = c.s; cap.removeAttribute("title"); }
    rerun(cap, "in", "rtin"); capAt = performance.now();
    if (capHold.h) capHeld();
  }
  // the caption keeps its tallest at this width while captions come, and
  // for a minute (MODE_HELD) after the last, as the accounts' list keeps
  // its tallest (holdList). A try's answer (answered) is a line of names
  // over a line of figures, and under 720px four lines, 55px taller than
  // a line of words: each time an answer and words took turns, what is
  // under the stage went down 55px and up again (#9509, WebKit at 560px,
  // requests coming late and bunched on a busy machine). Read in its
  // ResizeObserver, after the layout it needs anyway, and written in the
  // next frame (a size written in its own observer's callback is a loop
  // WebKit reports): a caption that shrinks is held at its height and isn't
  // reported; one that grows is, and becomes the height held
  new ResizeObserver(([e]) => {
    const w = Math.round(e.contentRect.width), h = e.borderBoxSize?.[0]?.blockSize ?? cap.offsetHeight;
    if (!w) return;
    if (w !== capHold.w) {
      capHold.w = w; capHold.h = 0;
      // a new width lays the caption out anew: its height there, unheld,
      // is the first held (a resize that keeps it isn't reported)
      if (cap.style.minHeight) { requestAnimationFrame(() => { if (!capHold.h && capHold.w === w) { cap.style.minHeight = ""; capHold.h = cap.getBoundingClientRect().height; cap.style.minHeight = capHold.h + "px"; capHeld(); } }); return; }
    }
    if (h <= capHold.h + 0.5) return;
    capHold.h = h;
    requestAnimationFrame(() => { if (capHold.h === h) cap.style.minHeight = h + "px"; });
    capHeld();
  }).observe(cap);
  function capHeld() {
    clearTimeout(capHold.t);
    capHold.t = setTimeout(() => { capHold.h = 0; cap.style.minHeight = ""; }, MODE_HELD);
  }

  // curve is a wire's S from (x0, y0) to (x3, y3), its bends at mx: one
  // cubic, cut into exact pieces of it about 1000 px tall (the middle ones
  // up to 1.5 times that). WebKit dashes a cubic at a cost that grows faster
  // than its length, and a key's fold hundreds of rows from magpie (#3164)
  // had its flowing wire as one 18,000 px cubic: ~75 ms of each frame. The
  // pieces trace the same curve.
  function curve(x0, y0, mx, x3, y3) {
    let a = [x0, y0], b = [mx, y0], c = [mx, y3];
    const d = [x3, y3], lerp = (p, q, t) => [p[0] + (q[0] - p[0]) * t, p[1] + (q[1] - p[1]) * t];
    let s = `M${x0} ${y0}`;
    for (let n = Math.min(64, Math.ceil(Math.abs(y3 - y0) / 1000)); n > 1; n--) {
      const t = 1 / n, ab = lerp(a, b, t), bc = lerp(b, c, t), cd = lerp(c, d, t), abc = lerp(ab, bc, t), bcd = lerp(bc, cd, t), m = lerp(abc, bcd, t);
      s += ` C${ab[0]} ${ab[1]} ${abc[0]} ${abc[1]} ${m[0]} ${m[1]}`;
      a = m; b = bcd; c = cd;
    }
    return s + ` C${b[0]} ${b[1]} ${c[0]} ${c[1]} ${x3} ${y3}`;
  }

  // a flowing wire is dashed only near what is in sight (#3164): one to a
  // key hundreds of rows down is tens of thousands of pixels long, and
  // WebKit stroked every dash of it again on each frame it flowed, under
  // 50 fps with two groups open. Its dashes from a screen above to a screen
  // below what is in sight are kept, from a multiple of their 8px so they
  // stay in step with the whole wire's; the rest of it is a gap, out of
  // sight (dashFor). Nothing is laid out for it: where the
  // stage and what is in sight were is kept by layout, which reads them
  // anyway (sight), and the view's scroll since by its scroll events.
  // Reading them here laid the stage out again after each update.
  // Each is drawn by a copy in flows, a layer of its own, and itself hidden:
  // in the svg of every wire, Chromium (WebView2) drew all 800 again on the
  // GPU each frame one flowed, 31 fps with both groups open (#3164)
  const flowing = new Map();
  let flowAsked = 0, sight = null, scrolled = 0;
  // The copies' dashes move 8px each .7s (--rt-dash on flows), and a dot
  // held at an account while it answers fades to .45 and back each 1.2s
  // (the opacity of the group they are in), both set from a timer 15
  // times a second, not by CSS animations: Chromium draws an animated
  // dash offset, or an SVG dot's opacity under its drop shadow, on the
  // main thread every frame, and each flowing wire spans the stage. With
  // five requests in flight the Routing page took a quarter of a core and
  // more in WebView2 (chenxiang, #5467). The timer runs only while a wire
  // flows or a dot is held and in sight.
  // With motion reduced (the system's or Settings') it doesn't run at all:
  // a request in flight shows as it stands, its wire dashed in its agent's
  // colour (one over is whole, or grey) and its dot held at the account
  // answering, and its magpie fades in and out (bird). The wires and the
  // dot fading in a loop instead (50eec4994, vantiboolean) kept the timer
  // going 15 times a second with "Reduce motion" on: 氘氚 on Discord turned
  // animations off and the Routing page still moved and kept the CPU busy.
  const SLOW_EVERY = 1000 / 15;
  let slowTimer = 0;
  const slowNeeded = () => (flowing.size > 0 || holds.size > 0) && shown() && !still();
  function slowTick() {
    if (!slowNeeded()) {
      // stopped where it was, a dot held on would stay faded and still
      clearInterval(slowTimer); slowTimer = 0;
      flows.style.removeProperty("--rt-dash");
      heldG.style.removeProperty("opacity");
      return;
    }
    const now_ = performance.now(), fade = (1 - .55 * (1 - Math.cos(2 * Math.PI * (now_ % 1200) / 1200)) / 2).toFixed(3);
    // a fade is the opacity of the one group it fades: a custom property
    // set on the layer is inherited, and Chromium worked out the style of
    // every wire and dot under it again 15 times a second, a cost that
    // grew with the requests in flight (9Unscientific on X)
    if (flowing.size) flows.style.setProperty("--rt-dash", (-(now_ % 700) / 700 * 8).toFixed(2) + "px");
    if (holds.size) heldG.style.opacity = fade;
    else heldG.style.removeProperty("opacity");
  }
  function slowMove() {
    if (slowTimer || !slowNeeded()) return;
    slowTick();
    slowTimer = setInterval(slowTick, SLOW_EVERY);
  }
  const flowSoon = () => { if (!flowAsked) flowAsked = requestAnimationFrame(() => { flowAsked = 0; flowNear(); }); };
  function flowNear() {
    const live = new Set([...wires.querySelectorAll("path.live[d]")].filter((p) => !p.classList.contains("rest")));
    for (const [p, f] of flowing) if (!live.has(p)) { f.copy.remove(); p.classList.remove("flown"); flowing.delete(p); }
    if (!live.size || !sight) return;
    // in the stage's own terms, a screen more each way, in steps of 200px
    // so a scroll redashes a wire only now and then
    const at = sight.at - (scrolled - sight.scroll), m = Math.max(sight.hi - sight.lo, 200);
    const top = Math.floor((sight.lo - m - at) / 200) * 200, bottom = Math.ceil((sight.hi + m - at) / 200) * 200;
    for (const p of live) {
      // the same wire with the same in sight is dashed as it was: this is
      // asked after every update
      const d = p.getAttribute("d"), hue = p.style.getPropertyValue("--agent"), key = `${d}|${hue}|${top}|${bottom}`;
      let f = flowing.get(p);
      if (f?.key === key) continue;
      if (!f) { f = { copy: document.createElementNS(NS, "path"), dash: "" }; flows.appendChild(f.copy); flowing.set(p, f); p.classList.add("flown"); }
      f.key = key;
      if (f.copy.getAttribute("d") !== d) f.copy.setAttribute("d", d);
      if (hue) f.copy.style.setProperty("--agent", hue); else f.copy.style.removeProperty("--agent");
      const dash = dashFor(d, top, bottom);
      if (f.dash === dash) continue;
      f.dash = dash;
      if (dash) f.copy.style.setProperty("stroke-dasharray", dash);
      else f.copy.style.removeProperty("stroke-dasharray");
    }
    slowMove();
  }
  // dashFor is a wire's dashes from top to bottom, measured from its d,
  // which is magpie's own M, L, Q and C: WebKit's getPointAtLength took
  // milliseconds a wire, and a wire's d changes with most updates. Each
  // bend is walked in 16 straight steps, a little shorter than the bend,
  // so its ends are moved out by 64px each way, more than that is off
  const dashFor = (d, top, bottom) => {
    const n = (d.match(/-?[\d.]+(?:e-?\d+)?/g) || []).map(Number), cmd = d.match(/[MLQC]/g) || [];
    let x = n[0], y = n[1], k = 2, len = 0, s0 = Infinity, s1 = -Infinity;
    const mark = (l) => { s0 = Math.min(s0, l); s1 = Math.max(s1, l); };
    if (y >= top && y <= bottom) mark(0);
    for (const c of cmd.slice(1)) {
      const q = c === "L" ? 2 : c === "Q" ? 4 : 6, v = n.slice(k, k += q), steps = c === "L" ? 1 : 16;
      for (let i = 1; i <= steps; i++) {
        const t = i / steps, u = 1 - t;
        const [px, py] = c === "L" ? [v[0], v[1]]
          : c === "Q" ? [u * u * x + 2 * u * t * v[0] + t * t * v[2], u * u * y + 2 * u * t * v[1] + t * t * v[3]]
          : [u * u * u * x + 3 * u * u * t * v[0] + 3 * u * t * t * v[2] + t * t * t * v[4], u * u * u * y + 3 * u * u * t * v[1] + 3 * u * t * t * v[3] + t * t * t * v[5]];
        // where a step crosses an edge of the band, a straight one
        // thousands of pixels long too
        const l = Math.hypot(px - x, py - y);
        for (const e of [top, bottom]) if (py !== y && (y - e) * (py - e) <= 0) mark(len + l * (e - y) / (py - y));
        len += l; x = px; y = py;
        if (y >= top && y <= bottom) mark(len);
      }
    }
    if (s0 === Infinity) return `0 ${Math.ceil(len) + 64}`;
    const a = Math.max(0, Math.floor(s0 / 8) * 8 - 64), z = Math.ceil(s1 / 8) * 8 + 64;
    return a <= 0 && z >= len ? "" : `0 ${a} ${"3 5 ".repeat((z - a) / 8)}0 ${Math.ceil(len) + 64}`;
  };
  let scrollAt = -1e9; // when the reader last scrolled the page or its list (bird)
  $("#view-routing").addEventListener("scroll", (e) => { scrolled = e.currentTarget.scrollTop; scrollAt = performance.now(); tuck(); flowSoon(); if (win) placeSoon(); }, { passive: true });

  // with hundreds of keys open (#3164) only the keys near sight are in the
  // list: a run of the others is one gap as tall as they are, and a key in
  // it has the box it would have there, so its wire is drawn as before.
  // Each update laid out, read and moved every key, in WebKit longer than
  // a frame. Scrolled half a screen on, the list is made again around it.
  const VIRT_AT = 200;
  let gapOf = new Map(), win = null, laid = [], listAt = 0, viewH = 0, listGap = 7, placeAsked = 0;
  const laidHs = new WeakMap(), usual = new Map(); // a li → { h, nobar } as last laid out; nobar → a key's height
  const isKey = (e) => !e.classList.contains("rt-fold") && !e.classList.contains("rt-sub");
  // saying: a card shows what it did for the last request (its .pick, the
  // last of its parts, has words) or still holds the room for it (li.hold,
  // lineMoved), a line taller than when it doesn't
  const saying = (e) => { const p = e.lastElementChild; return !!(p?.classList.contains("pick") && (p.firstChild || e.classList.contains("hold"))); };
  const heightOf = (e) => {
    const nobar = e.classList.contains("nobar"), m = laidHs.get(e);
    return m && m.nobar === nobar ? m.h : usual.get(nobar) ?? usual.get(!nobar) ?? 38;
  };
  function place(els) {
    laid = els;
    gapOf = new Map();
    win = null;
    let n = 0;
    for (const e of els) if (isKey(e)) n++;
    if (n < VIRT_AT) return els;
    const m = viewH || innerHeight, lo = scrolled - listAt - m, hi = scrolled - listAt + (viewH || innerHeight) + m;
    win = { lo, hi };
    const out = [];
    let y = 0, run = null;
    // a gap is new each time, never one used for other rows: app.js's
    // click hold may keep a clicked row's neighbour where it was, and a
    // gap standing for other rows would take the view with it
    const end = () => {
      if (!run) return;
      const g = el("li", "rt-gap");
      g.setAttribute("aria-hidden", "true");
      g.style.height = Math.max(0, run.h - listGap) + "px";
      run.g = g;
      out.push(g);
      run = null;
    };
    for (const e of els) {
      const h = heightOf(e);
      if (isKey(e) && (y + h < lo || y > hi)) {
        if (!run) run = { g: null, h: 0 };
        gapOf.set(e, { run, off: run.h, h });
        run.h += h + listGap;
      } else { end(); out.push(e); }
      y += h + listGap;
    }
    end();
    return out;
  }
  // put puts what is to be in the list there, moving only the nodes out of
  // order: moving a node restarts what it plays, and the list made again
  // around a scroll put every key back, a fold held where it was clicked
  // moving again with them
  function put(out) {
    const mine = new Set(out);
    for (const li of [...list.children]) if (!mine.has(li)) li.remove();
    let at = list.firstElementChild;
    for (const e of out) {
      if (e === at) at = at.nextElementSibling;
      else list.insertBefore(e, at);
    }
  }
  const placeSoon = () => { if (!placeAsked) placeAsked = requestAnimationFrame(() => {
    placeAsked = 0;
    if (!win || !list.isConnected) return;
    // read again: a fold opened is held where it was by a scrollTop set
    // after the layout that asked, and the scroll event of it can come a
    // frame after this one, the list left around where the view was
    scrolled = $("#view-routing").scrollTop;
    const m = (viewH || innerHeight) / 2, lo = scrolled - listAt;
    if (lo - m >= win.lo && lo + viewH + m <= win.hi) return;
    // what is in sight stays where it is, the gaps above it as tall as
    // they guess or not
    const vt = $("#view-routing").getBoundingClientRect().top;
    const anchor = [...list.children].find((e) => !e.classList.contains("rt-gap") && e.getBoundingClientRect().bottom > vt);
    const was = anchor?.getBoundingClientRect().top;
    put(place(laid));
    if (anchor?.isConnected) {
      const d = anchor.getBoundingClientRect().top - was;
      if (Math.abs(d) >= 1) $("#view-routing").scrollTop += d;
    }
    layout();
  }); };

  // hubBox is magpie's box as layout last read it, on the stage, for via
  let hubBox = null;
  // slides: the rows sliding to their new places (rebuild's FLIP), each
  // li → its animation and how far from its place it set off; slid is
  // how far it is from it now, by the animation's own progress, which the
  // browser answers without laying the page out
  const slides = new Map();
  const slid = (s) => s.dy * (1 - (s.a.effect.getComputedTiming().progress ?? 1));
  const shifted = (v, d) => d ? { ...v, t: v.t + d, b: v.b + d, cy: v.cy + d } : v;
  // lastRead is what the last full layout read, a sliding row where it
  // slides to: { w, h, boxes: element → box }
  let lastRead = null;
  const unread = {};
  // layout(sliding), each frame while rows slide, reads nothing: the
  // stage, cards and rows are where the last full layout read them, each
  // sliding row moved by slid. Reading them again there, after the
  // frame's flights had moved, laid the page out twice a frame: with a
  // request every 0.4s, 137 layouts a second for 60 frames, now 85
  // (justforlxz on X).
  // A box it has no reading of has it lay the stage out as before
  function layout(sliding) {
    if (sliding && lastRead) try { return drawWires(sliding); } catch (e) { if (e !== unread) throw e; }
    return drawWires(false);
  }
  function drawWires(quick) {
    const r = quick ? { width: lastRead.w, height: lastRead.h } : stage.getBoundingClientRect();
    if (!r.width) return;
    // every box is read before any wire is drawn, each once: a wire drawn
    // between two reads had the next read lay the stage out again, and
    // hundreds of keys open (#3164) laid it out once a row, seconds a time
    const boxes = new Map(), sets = [], read = quick ? null : new Map();
    const b = (e) => {
      let v = boxes.get(e);
      if (v) return v;
      const at = !e.isConnected && gapOf.get(e), s = slides.get(e);
      if (at) { // a key in a gap: where it would be in it
        const g = b(at.run.g), l = g.l + (parseFloat(e.style.getPropertyValue("--depth")) || 0) * 18, t = g.t + at.off;
        v = { l, r: g.r, t, b: t + at.h, cx: (l + g.r) / 2, cy: t + at.h / 2 };
      } else if (quick) {
        v = lastRead.boxes.get(e);
        if (!v) throw unread;
        if (s) v = shifted(v, slid(s));
      } else {
        // a row shaking (.hit's translate, routing.css) is read where it
        // rests: a wire drawn mid-shake stayed a few pixels off its row
        // until the next layout, and nothing may come for a while
        const x = e.getBoundingClientRect(), sh = e.classList.contains("hit") && parseFloat(getComputedStyle(e).translate) || 0, L = x.left - r.left - sh;
        v = { l: L, r: L + x.width, t: x.top - r.top, b: x.bottom - r.top, cx: L + x.width / 2, cy: (x.top + x.bottom) / 2 - r.top };
        read.set(e, s ? shifted(v, -slid(s)) : v);
      }
      boxes.set(e, v);
      return v;
    };
    const h = hubBox = b(hub), low = b(srcs).b;
    // a key off screen is not drawn, and its content is as tall as a drawn
    // key's (routing.css, #3164); a slide changes no height
    // (one saying what it did for the last request is a line taller
    // than the rest: .pick, nudge)
    let row = !quick && list.firstElementChild;
    while (row && (row.matches(".rt-fold, .rt-sub, .idle") || saying(row) || !row.firstElementChild?.checkVisibility?.({ contentVisibilityAuto: true }))) row = row.nextElementSibling;
    const pad = row && getComputedStyle(row), rowH = row && Math.round((b(row).b - b(row).t - parseFloat(pad.paddingTop) - parseFloat(pad.paddingBottom) - parseFloat(pad.borderTopWidth) - parseFloat(pad.borderBottomWidth)) * 100) / 100;
    for (const a of agents.values()) {
      const s = b(a.node), mx = (s.r + h.l) / 2;
      sets.push([a.wire, h.l > s.r ? curve(s.r, s.cy, mx, h.l, h.cy) : `M${s.cx} ${s.b} L${h.cx} ${h.t}`]);
    }
    const fromHub = (a) => {
      if (a.l > h.r) {
        const mx = (h.r + a.l) / 2;
        return curve(h.r, h.cy, mx, a.l, a.cy);
      }
      // the accounts sit under magpie: a lane down their left, from below the agents too
      const x = a.l - 12, y = Math.max(h.b, low - 8);
      return `M${h.cx} ${h.b} L${h.cx} ${y} C${h.cx} ${y + 22} ${x} ${y + 2} ${x} ${y + 24} L${x} ${a.cy - 10} Q${x} ${a.cy} ${a.l} ${a.cy}`;
    };
    // a group in the group: its models hang from its heading, a lane down
    // from where the wire to it ends (under the heading) to each
    const fromSub = (s, a) => {
      const p = b(s.li), x = p.l + 9;
      return `M${p.l} ${p.cy} Q${x} ${p.cy} ${x} ${p.cy + 9} L${x} ${a.cy - 9} Q${x} ${a.cy} ${a.l} ${a.cy}`;
    };
    for (const s of subs.values()) {
      const up = s.up && subs.get(s.up);
      sets.push([s.wire, up ? fromSub(up, b(s.li)) : fromHub(b(s.li))]);
    }
    for (const f of folds.values()) {
      if (!f.li.isConnected) { sets.push([f.wire, null]); continue; }
      const up = f.up && subs.get(f.up);
      sets.push([f.wire, up ? fromSub(up, b(f.li)) : fromHub(b(f.li))]);
    }
    for (const row of rows.values()) {
      // a key folded away has no wire: its fold's is the way to it
      if (!row.li.isConnected && !gapOf.has(row.li)) { sets.push([row.wire, null]); continue; }
      const f = row.fold && folds.get(row.fold);
      const up = f?.open ? f : row.up && subs.get(row.up), a = b(row.li);
      sets.push([row.wire, up ? fromSub(up, a) : fromHub(a)]);
    }
    // set after this frame: the keys not drawn changing size resize the
    // stage, which in its own ResizeObserver WebKit reports as a loop
    if (rowH && list.style.getPropertyValue("--rt-row") !== rowH + "px") requestAnimationFrame(() => list.style.setProperty("--rt-row", rowH + "px"));
    // read before the wires are set, which lays the stage out again; the
    // view and the rows' heights stay as they were while rows slide
    if (!quick) {
      const view = $("#view-routing"), v = view.getBoundingClientRect();
      scrolled = view.scrollTop;
      // what place() lays the next list out by: the list's top in the view's
      // content, and each li's height as it is now
      listAt = b(list).t + r.top - v.top + scrolled;
      viewH = v.height;
      listGap = parseFloat(getComputedStyle(list).rowGap) || 0;
      for (const e of list.children) {
        if (e.classList.contains("rt-gap") || e.classList.contains("idle")) continue;
        const x = b(e), nobar = e.classList.contains("nobar");
        laidHs.set(e, { h: x.b - x.t, nobar });
        if (isKey(e) && !saying(e) && e.firstElementChild?.checkVisibility?.({ contentVisibilityAuto: true })) usual.set(nobar, x.b - x.t);
      }
      sight = { at: r.top, scroll: scrolled, lo: Math.max(0, v.top), hi: Math.min(innerHeight, v.bottom) };
      lastRead = { w: r.width, h: r.height, boxes: read };
    }
    const box = `0 0 ${r.width} ${r.height}`;
    for (const svg of [wires, flows, sky]) if (svg.getAttribute("viewBox") !== box) svg.setAttribute("viewBox", box);
    for (const [p, d] of sets) {
      if (d === null) { if (p.hasAttribute("d")) p.removeAttribute("d"); }
      else if (p.getAttribute("d") !== d) p.setAttribute("d", d);
    }
    flowSoon();
    // the view moved by more than a scroll told of (a row held in place,
    // the stage grown under it): the list made again around where it is
    if (win && !quick) placeSoon();
    holdAll();
    return true;
  }

  // rankOf is an account's or key's place in its provider's own list, the
  // order its page shows and a drag sets (#217): the list as it is now, so
  // a drag moves it at once; else as the request found it
  function rankOf(w) {
    const p = providers?.providers?.find((x) => x.id === w.provider);
    let i = -1;
    if (p?.account && w.kind === "account") {
      const user = (w.who || "").toLowerCase();
      i = loginsInOrder(p.account, p).findIndex((l) => (l.user || "").toLowerCase() === user);
    } else if (p && w.kind === "key") i = keyRank(p, w.id);
    return i >= 0 ? i : (p ? 1000 : 0) + (w.rank || 0);
  }
  // keyRank is where a key is in its provider's list, by an index made
  // once for the list: a sort of a route's hundreds of keys asked it for
  // each comparison, and each looked through every key (#3164). An index
  // the list has moved under (a drag reorders it in place) is made again.
  const keyRanks = new WeakMap(); // keyList → { n, at: key id → place }
  function keyRank(p, id) {
    const ks = p.keyList || [], pre = p.id + "#";
    if (!id.startsWith(pre)) return -1;
    const kid = id.slice(pre.length);
    let x = keyRanks.get(ks), i = x?.n === ks.length ? x.at.get(kid) : undefined;
    if (!x || x.n !== ks.length || (i !== undefined && ks[i]?.id !== kid)) {
      keyRanks.set(ks, x = { n: ks.length, at: new Map(ks.map((k, j) => [k.id, j])) });
      i = x.at.get(kid);
    }
    return i ?? -1;
  }

  // seated: a route's accounts and keys each in a place of its own, not in
  // the order routing weighed them this time — the group's members in the
  // group's order, a provider's fallbacks after its own, then each
  // provider's in its own order — so the column holds still while the one
  // put first moves.
  // One whose vendor doesn't list the model to it is never asked, so it
  // isn't drawn — only told of, among why it went where it did. One held
  // at its usage cap, or used up and set not to spend credits, is drawn,
  // faded and saying so, as a resting one is: it is the user's own and
  // comes back when its window renews, and a group member held so would
  // otherwise vanish from the stage (#2129, wyq0x55: d-task's gpt-sol-6.1,
  // used up, wasn't shown while a used-up Claude was).
  // window: passed over as the request is longer than its model's
  // context window (#3749), a row of its own as one at a cap is
  const heldOut = (w) => !w.held && !!(w.capped || w.noCredits || w.window);
  function seated(r) {
    const members = r.group?.members || [];
    const key = (w) => {
      const id = w.provider + "/" + w.model + (w.fixed ? ":" + w.fixed : "");
      const same = (x) => {
        const [model, level] = splitMember(x);
        return model + (level ? ":" + level : "") === id;
      };
      // a pinned member is the same model on one stable account, not the
      // first member of its provider (#9671): that pin's place, else the
      // member that serves every account
      // and of the group it is reached through: two groups in the group
      // with the same model on accounts of their own are two members, and
      // each one's accounts sit at its own (abcd___1 on Discord)
      const pin = pinOf(r, w), vias = r.group?.via || [], wv = viaKey(w);
      const at = (ok) => {
        const i = members.findIndex((x, j) => ok(x) && (vias[j] || "") === wv);
        return i < 0 ? members.findIndex(ok) : i;
      };
      let m = at((x) => same(x) && splitMember(x)[2].toLowerCase() === pin);
      if (m < 0) m = at((x) => x.startsWith(w.provider + "/"));
      return [w.fallback ? 1 : 0, m < 0 ? members.length : m, w.name || w.provider, w.aside ? 1 : 0, rankOf(w), w.who || "", w.id];
    };
    const cmp = (x, y) => {
      for (let i = 0; i < x.length; i++) if (x[i] !== y[i]) return typeof x[i] === "number" ? x[i] - y[i] : String(x[i]).localeCompare(String(y[i]));
      return 0;
    };
    const on = new Set(r.order.map(seat));
    // each one's key made once, not at each comparison (#3164)
    return [...r.order, ...(r.left || []).filter((w) => heldOut(w) && !on.has(seat(w)))]
      .map((w) => [key(w), w]).sort((a, b) => cmp(a[0], b[0])).map(([, w]) => w);
  }

  // a seat is one of a route's keys or accounts for one model: two of a
  // group's models on one provider go over the same keys, and are two seats
  // — as is one model a group has twice, each at an effort of its own
  const seat = (x) => x.id + "\u0000" + (x.model || "") + (x.fixed ? ":" + x.fixed : "");
  // seatRow is the stage's row for a seat on a route's way (wayOf): two
  // routing groups that share a member each have it under their own
  // heading. Keyed by the seat alone, the member was one row, under the
  // heading of the first group to have it, and the second group's heading
  // went without it (Norethcy on X: groups A and B both had P's model a,
  // and with both in use, B showed no a)
  const seatRow = (r, x) => wayOf(r) + "\u0004" + seat(x);
  // tried is the seat a try went to. A try's fixed is the effort it was
  // sent at by force — the member's own, or one its agent asked in the
  // model's id (a Claude Code tier at high) — where its seat's is the
  // member's own only, so a member following the group's effort is found by
  // its key and model (#865)
  const tried = (r, tr) => r.order.find((x) => seat(x) === seat(tr))
    || r.order.find((x) => x.id === tr.id && (x.model || "") === (tr.model || ""))
    || r.order.find((x) => x.id === tr.id);
  // tryseat is the row a try went to, on its route's way (seatRow)
  const tryseat = (r, tr) => seatRow(r, tried(r, tr) || tr);
  // made once for each route's list, which a trace update replaces whole
  const setsOf = new WeakMap();
  const setOf = (r) => {
    let s = setsOf.get(r.order);
    if (s === undefined) setsOf.set(r.order, s = r.order.map(seat).sort().join("\n"));
    return s;
  };
  // whole fills in the lists a route's JSON can leave null: a route the
  // gateway weighed no seats for has "order": null, and the page reads
  // r.order, r.tries and r.left as lists everywhere — one null threw in
  // pick, and clicking such a request (a refused one) opened nothing
  const whole = (r) => {
    if (r) { r.order ||= []; r.tries ||= []; r.left ||= []; }
    return r;
  };
  // liveOnly: b is a, sent again with only its reply's running numbers
  // moved (the gateway's liveBytes): what a reply under way has had, when
  // it last wrote and what that is worth. A stream's every write sends it
  // again, so with requests under way each trace answer is mostly these
  const LIVE_KEYS = new Set(["seq", "bytes", "contentAt", "estTok", "liveMs"]);
  function liveOnly(a, b) {
    if (!a || !b || a.done || b.done) return false;
    let n = 0;
    for (const k in b) {
      if (!Object.hasOwn(b, k) || LIVE_KEYS.has(k)) continue;
      n++;
      const x = a[k], y = b[k];
      if (x === y) continue;
      if (!x || !y || typeof x !== "object" || typeof y !== "object" || JSON.stringify(x) !== JSON.stringify(y)) return false;
    }
    for (const k in a) if (Object.hasOwn(a, k) && !LIVE_KEYS.has(k)) n--;
    return n === 0;
  }
  const liveShape = (r) => digits(liveParts(probeOf(r)).map((p) => p[0]).join("|"));

  // wayOf is the route a request went by, as the stage heads it: its
  // routing group, or the provider its model is of. A key of its own, no
  // ">" in it, as a group in the group's way down is joined by them.
  const wayOf = (r) => "\u0002" + (r.group ? "g:" + r.group.id : "p:" + r.provider).replace(/>/g, "\u0003");
  let ways = null; // with more than one route on the stage, or one too tall for it, each one's heading: way → info
  // A route whose rows, open, are LONG or more and run past the foot of
  // the window gets its heading, folded, alone on the stage too
  // (skingstyle48487 on X: a group of 13 providers, and of 20, took more
  // than a screen, its wires with it). Measured once, the first time its
  // rows are drawn open (tallSoon, render), and kept while the page is
  // open: a request, an account coming or the window resized never folds
  // or opens it under the reader. What the reader picks on its heading is
  // kept as any heading's is; Expand's Models and Accounts open it.
  const tallOf = new Map(); // way → too tall for the window, open
  let tallSoon = null; // the stage's rows, each with its route, while a route waits to be measured
  // wayInfos tells of each route on the stage as its latest request found
  // it, and of the agents sending to it, by name
  function wayInfos(rs) {
    const out = new Map();
    for (const r of rs) {
      const key = wayOf(r), g = r.group, f = r.order.find((x) => !x.fallback) || r.order[0];
      const agents = [...new Set([...(out.get(key)?.agents || []), callerName(r)])];
      out.set(key, g ? { id: key, route: true, gid: g.id, pk: "route/group/" + g.id, name: g.name, ref: g.ref || "group/" + g.id, routing: g.routing || "", agents }
        : { id: key, route: true, pk: "route/" + r.provider, prov: f ? ownOf(f) : "", name: f?.name || r.provider, ref: r.model, routing: f?.routing || "", icon: f ? f.icon || f.preset || "generic" : "",
          lone: r.order.filter((x) => !x.fallback).length <= 1, agents });
    }
    return out;
  }

  // staged: the routes the stage shows — a picked one alone; else those
  // playing, and each agent's latest on each route (wayOf) while it
  // lingers, a few agents at most. Each route, not only the agent's
  // newest: an agent on two groups at once (its main model and a small
  // one) had the group whose reply ended first leave the stage at once,
  // its request no longer playing nor the agent's newest, and come back
  // with its next request a second later, dozens of times in half an
  // hour (chen on Discord). Now it stays LINGER after its last request
  // ends, as an agent's last route always did.
  function staged() {
    if (pinned) return [pinned];
    if (day && !rp) return [];
    const n = now(), last = new Map(), map = src();
    const rs = [...map.values()].filter(matchesPurpose).sort((a, b) => a.id - b.id);
    const lastKey = (r) => srcOf(r) + "\u0005" + wayOf(r);
    for (const r of rs) last.set(lastKey(r), r);
    const out = rs.filter((r) => playing.has(r.id) || (last.get(lastKey(r)) === r && (!r.done || at(r.time) + (r.ms || 0) > n - LINGER)));
    const c = cur && map.get(cur.id);
    if (c && !out.includes(c)) out.push(c);
    const ags = [...new Set(out.map(srcOf))].slice(-4);
    return out.filter((r) => ags.includes(srcOf(r))).sort((a, b) => a.id - b.id);
  }

  // hueOf is the colour an agent's requests and answers fly in, and it is
  // marked with. PALETTE is twelve quiet colours of one lightness and
  // chroma around the wheel, Claude's clay first; an agent asks for its
  // maker's (HUES, a place in it) or one by its id, and is given the first
  // from there no other agent has had, kept for as long as the page is
  // open. Picked by id alone, 49 of 59 agents shared 8 colours and two
  // on the stage at once were often marked alike (Pkh on Discord). The
  // agents shown together (hues) are kept apart when more than twelve
  // have come. None is red: red on this page is a failure, and an agent
  // marked in it read as one (zhouatie on X: "openai" drew rose).
  // routing-agent-hue-not-red.test.cjs holds every colour here away from it.
  const PALETTE = ["#d97757", "#bd8638", "#a59234", "#849e4a", "#5aa66c", "#25a98f", "#00a6b0", "#2e9fc9", "#5e95d7", "#858ad7", "#a47fca", "#bb77b1"];
  const HUES = {
    claude: 0, codex: 9, gemini: 7, copilot: 10, cursor: 5, opencode: 2, crush: 11, goose: 3, pi: 4, omp: 11, omo: 10, dsh: 6,
    commandcode: 1, mimocode: 8, deveco: 7,
  };
  const given = new Map(); // agent → its colour
  function hueOf(id, near) {
    let c = given.get(id);
    if (c && !near?.has(c)) return c;
    let h = HUES[id];
    if (h == null) { h = 0; for (const ch of String(id || "")) h = (h * 31 + ch.charCodeAt(0)) >>> 0; }
    const had = new Set(given.values()), from = (k) => PALETTE[(h + k) % PALETTE.length];
    const ks = [...PALETTE.keys()];
    c = from(ks.find((k) => !had.has(from(k)) && !near?.has(from(k))) ?? ks.find((k) => !near?.has(from(k))) ?? 0);
    given.set(id, c);
    return c;
  }
  // hues: the agents shown together, each its own colour
  function hues(ids) {
    const near = new Set();
    for (const id of ids) near.add(hueOf(id, near));
  }

  // foldersOf: the folders routes say, each once, in their order;
  // lastLevel, a folder's last level ("workspace/magpie" → "magpie")
  const foldersOf = (rs) => [...new Set(rs.map((r) => r.folder).filter(Boolean))];
  const lastLevel = (f) => f.split("/").pop();
  function agentNode(id) {
    let a = agents.get(id);
    if (a) return a;
    // its small line: the model, and the effort it went at, which the
    // model's ellipsis never cuts (aodlaodl261224 on X)
    const node = el("div", "rt-node rt-src"), ic = el("span", "rt-ic"), name = el("b"), sub = el("small"), mdl = el("span", "m"), ef = el("span", "ef");
    sub.append(mdl, ef);
    node.append(ic, name, sub);
    a = { node, ic, name, sub, mdl, ef, wire: path() };
    node.style.setProperty("--agent", hueOf(id));
    a.wire.style.setProperty("--agent", hueOf(id));
    agents.set(id, a);
    return a;
  }

  // subNode is the heading of a group in the group, key its way down
  // ("fast>cheap"), at depth d
  // It folds from its heading: what it routes to is then the heading's,
  // which says what they do together, as a fold of keys does.
  function subNode(key, info, d) {
    let s = subs.get(key);
    if (!s) {
      const li = el("li", "rt-sub"), name = el("b"), id = el("code", "mdl"), mode = el("i"), n = el("span", "n"), chev = el("span", "chev");
      const st = el("em"), tg = el("span", "tag");
      chev.append(svg(CHEV, 12, 1.7));
      cutTip(st);
      // a route's heading has its provider's logo, a group's the fan
      li.append(info.route && info.icon ? icon(info.icon) : svg(FAN, 14, 1.5), name, id, n, mode, chev, st, tg);
      li.classList.toggle("rt-route", !!info.route);
      li.tabIndex = 0;
      li.setAttribute("role", "button");
      s = { li, name, id, mode, n, st, tg, wire: path(), key, sub: true };
      // its name opens the group's editor instead, or its provider's (leads)
      li.onclick = (e) => { if (!e.target.closest?.(".rt-open")) toggleSub(s); };
      li.onkeydown = (e) => { if ((e.key === "Enter" || e.key === " ") && !e.target.closest?.(".rt-open")) { e.preventDefault(); toggleSub(s); } };
      subs.set(key, s);
    }
    s.up = d ? key.slice(0, key.lastIndexOf(">")) : null;
    s.pk = info.route ? info.pk : "group/" + info.id;
    s.li.style.setProperty("--depth", d);
    setText(s.name, info.name || info.id);
    setText(s.id, info.ref || "group/" + info.id);
    // a group's name on the stage opens its editor, as the agent's node
    // and the head do (KaCli on Discord); a route's, its provider's while
    // it is in the list. A heading nothing found (no info) stays plain.
    const gid = info.route ? info.gid || "" : info.known ? info.id : "";
    const pid = !gid && info.route && info.prov && providers?.providers?.some((x) => x.id === info.prov) ? info.prov : "";
    const nm = info.name || info.id;
    if (gid) leads(s.name, "group", gid, t("Edit routing group {name}", { name: nm }));
    else leads(s.name, "provider", pid, pid ? t("Open {name} in Providers", { name: nm }) : "");
    // a provider with one key on routes nothing: no way to name
    setText(s.mode, info.lone ? "" : t(modeOf(info.routing || "")[0]));
    s.rules = info.route ? t("Sent by {agents}", { agents: info.agents.join(", ") })
      : info.rules ? t(info.rules === 1 ? "1 rule" : "{n} rules", { n: info.rules }) : "";
    return s;
  }
  // shut marks a heading or a fold open or folded, as the reader sees it
  function shut(f, open, folded, opened) {
    f.open = open;
    f.li.classList.toggle("open", open);
    f.li.setAttribute("aria-expanded", String(open));
    const tip = t(open ? folded : opened);
    f.li.title = f.rules ? f.rules + "\n" + tip : tip;
  }
  function toggleSub(s) {
    keepOpen(s.pk, !s.open);
    const rs = staged();
    if (rs.length) steady(() => rebuild(rs, false));
    render();
  }
  // wiresTo is the way from magpie to a row: through the headings of the
  // groups it is in, then its own wire
  function wiresTo(row) {
    const out = [];
    if (row.sub) { // a group in the group folded: the way down to its heading
      const via = row.key.split(">");
      for (let d = 1; d <= via.length; d++) { const s = subs.get(via.slice(0, d).join(">")); if (s) out.push(s.wire); }
      return out;
    }
    const via = row.path || [];
    for (let d = 1; d <= via.length; d++) { const s = subs.get(via.slice(0, d).join(">")); if (s) out.push(s.wire); }
    const f = row.fold && folds.get(row.fold);
    if (f?.open) out.push(f.wire);
    return [...out, row.wire];
  }
  // shownRow is where a seat is on the stage: its own row, the fold it is
  // folded into, or the heading of the group in the group folded over it —
  // where a request to it flies, and its failure is tagged
  function shownRow(id) {
    const row = rows.get(id);
    if (row?.shut && subs.has(row.shut)) return subs.get(row.shut);
    const f = row?.fold && folds.get(row.fold);
    return f && !f.open ? f : row;
  }

  // foldKey: keys or accounts side by side that fold together — one
  // provider's, for one model at one effort, on one way down a group, all
  // fallbacks or none
  const foldKey = (w, path = w.via || []) => [path.join(">"), w.kind, w.provider, w.model || "", w.fixed || "", w.fallback ? 1 : 0, w.aside ? 1 : 0].join("\u0000");
  const folding = (w) => w.kind === "key" || w.kind === "account";
  // what is remembered open: the provider and model, whichever request
  const openKey = (w) => w.provider + "/" + (w.model || "") + (w.fixed ? ":" + w.fixed : "");
  function foldNode(key, w) {
    let f = folds.get(key);
    if (!f) {
      const li = el("li", "rt-fold"), b = el("b"), st = el("em"), tg = el("span", "tag");
      const n = el("span", "n"), chev = el("span", "chev"), bar = el("div", "bar quota-track"), bi = el("i");
      chev.append(svg(CHEV, 12, 1.7));
      cutTip(st);
      bar.append(bi);
      // the lines a row has under its bar: its windows, then what the one
      // picked did for the request (render's together)
      const wn = el("div", "wins"), pk = el("div", "pick"), dot = el("i", "dot");
      li.append(dot, b, st, chev, bar, tg, wn, pk);
      li.classList.add("nobar");
      li.tabIndex = 0;
      li.setAttribute("role", "button");
      // its provider's name opens the provider instead (leads), and its circle
      // pins the folded parent group (jumpMarks) without toggling the fold
      li.onclick = (e) => { if (!e.target.closest?.(".rt-open, .dot.pin")) toggleFold(f); };
      li.onkeydown = (e) => { if ((e.key === "Enter" || e.key === " ") && !e.target.closest?.(".rt-open, .dot.pin")) { e.preventDefault(); toggleFold(f); } };
      f = { li, dot, b, st, tg, n, bi, wn, pick: pk, wire: path(), key };
      folds.set(key, f);
    }
    f.w = w;
    f.pk = openKey(w) + (w.kind === "account" ? "@" : "");
    const name = w.fallback ? w.name : w.name || w.provider;
    const head = [icon(w.icon || (w.preset ? w.preset : "generic")), el("span", "who", name), " ", f.n,
      el("code", "mdl", w.fixed ? `${w.model}:${w.fixed}` : w.model)];
    if (w.fallback) head.push(el("small", "fb", t("fallback")));
    if (f.b.dataset.head !== openKey(w) + (w.fallback ? "|fb" : "")) { f.b.replaceChildren(...head); f.b.dataset.head = openKey(w) + (w.fallback ? "|fb" : ""); }
    return f;
  }
  // toggleFold opens a fold's keys in place, or folds them again: the row
  // clicked stays where it is (app.js holds it under the pointer)
  function toggleFold(f) {
    keepOpen(f.pk, !f.open);
    const rs = staged();
    if (rs.length) steady(() => rebuild(rs, false));
    render();
  }

  // what a row says, cut short on its one line (routing.css), is read
  // whole over it (yi_time on Discord). Measured as the pointer comes, not
  // on each render: hundreds of rows (#3164)
  function cutTip(st) {
    st.onpointerenter = () => {
      const cut = st.scrollWidth > st.clientWidth + 1;
      if (cut) st.dataset.cut = "1"; else delete st.dataset.cut;
      if (cut && !st.title) st.title = st.textContent;
    };
    st.onpointerleave = () => delete st.dataset.cut;
  }
  // An account put first in a routing group (Group.First, xiaoyumuxi on
  // Discord): a click on the circle at the start of its row, on the stage
  // under a group's request or in the editor's plan, pins it ahead of the
  // group's own order, and on the one pinned already lets that order go
  // first again (jumpInGroup). Only the circle pins: a click anywhere on
  // the row did, so selecting its text or a stray click pinned it (chen on
  // Discord). Pinned, the circle shows a pin.
  // planAccount: the account or key a row goes out on, as Group.First
  // names it ("<provider>/<account id>"), "" for none.
  // foldMember: a folded parent member group ("member:<provider>/<model>" or
  // with ":<effort>", chen on Discord), mutually exclusive with an account pin
  // in Group.First.
  const FIRST_GROUP = "member:";
  function isGroupPin(v) { return typeof v === "string" && v.toLowerCase().startsWith(FIRST_GROUP); }
  function planAccount(w) { return w.accountId && w.provider ? w.provider + "/" + w.accountId : ""; }
  function foldMember(w) { return w.provider && w.model ? FIRST_GROUP + openKey(w) : ""; }
  function sameAccount(a, b) { return !!a && !!b && a.toLowerCase() === b.toLowerCase(); }
  // the pin: a filled pushpin leaning as 📌 does, head up and right, in
  // the text's colour (chen on Discord: an outline as small as the
  // circles was easy to miss). Drawn upright, turned 45° about its middle.
  const PIN = "M5.45 1.2H10.55a.85.85 0 0 1 0 1.7H10.2V6.6L12.6 9.4V10.3H8.7V14.6L8 15.6L7.3 14.6V10.3H3.4V9.4L5.8 6.6V2.9H5.45a.85.85 0 0 1 0-1.7Z";
  function pinGlyph(size) {
    const s = svg("", size), p = s.firstChild;
    p.setAttribute("d", PIN);
    p.setAttribute("fill", "currentColor");
    p.setAttribute("stroke", "none");
    p.setAttribute("transform", "translate(6.92 9.08) rotate(45) scale(1.05) translate(-8 -8.4)");
    return s;
  }
  // pinDot makes a row's or fold's circle the pin for it, pinned or not (first);
  // can: the click is offered (a group of the user's, an account or folded
  // member group of its own), else it is only the mark, or the plain circle
  function pinDot(dot, can, first, onPin, group = false) {
    dot.classList.toggle("pinned", first);
    if (first && !dot.firstChild) dot.append(pinGlyph(14));
    else if (!first && dot.firstChild) dot.replaceChildren();
    dot.classList.toggle("pin", can);
    const ask = group ? "Pin this group to use it first" : "Pin to use this one first";
    const back = group ? "Pinned group, used first. Click to unpin" : "Pinned, used first. Click to unpin";
    const marked = group ? "Pinned group, used first" : "Pinned, used first";
    if (can) {
      dot.tabIndex = 0;
      dot.setAttribute("role", "button");
      dot.setAttribute("aria-label", t(ask));
      dot.setAttribute("aria-pressed", String(first));
      dot.title = t(first ? back : ask);
      dot.onclick = (e) => { e.stopPropagation(); onPin(); };
      dot.onkeydown = (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); e.stopPropagation(); onPin(); } };
    } else {
      for (const a of ["tabindex", "role", "aria-pressed", "title"]) dot.removeAttribute(a);
      if (first) { dot.setAttribute("role", "img"); dot.setAttribute("aria-label", t(marked)); } else dot.removeAttribute("aria-label");
      dot.onclick = dot.onkeydown = null;
    }
  }
  // pinnedNote: the head of a request to a group of the user's says, by
  // the pin its circle shows, that an account ("Pinned first") or a folded
  // parent group ("Pinned group") in it is pinned first, so a folded stage
  // or a long one still tells it (chen on Discord); none pinned, nothing is said
  function pinnedNote() {
    const gid = headOf?.[0]?.group?.id || "";
    const first = gid ? groups?.groups.find((x) => x.id === gid && !x.auto)?.first || "" : "";
    const kind = !first ? "" : isGroupPin(first) ? "group" : "account";
    let n = what.querySelector(".rt-pinned");
    if (!kind) { n?.remove(); return; }
    if (n && n.dataset.kind === kind) return;
    if (!n) {
      n = el("span", "rt-pinned");
      n.append(pinGlyph(12), el("span"));
      what.append(n);
    }
    n.dataset.kind = kind;
    n.title = t(kind === "group" ? "A provider group in this group is pinned and used first" : "An account in this group is pinned and used first");
    n.lastChild.textContent = t(kind === "group" ? "Pinned group" : "Pinned first");
  }
  // jumpInGroup puts acct (an account or "member:<provider>/<model>[:<effort>]")
  // first in group gid, or, first there already, lets the group's order go
  // first again; true once saved
  async function jumpInGroup(gid, acct, who) {
    const g = groups?.groups.find((x) => x.id === gid);
    if (!g || g.auto || !acct) return false;
    const to = sameAccount(acct, g.first) ? "" : acct;
    try {
      groups = groupsFrom(await api("groups/first", { id: gid, first: to }));
    } catch (e) { status(e.message, "err"); return false; }
    status(to ? t("{name} uses {who} first", { name: g.name, who }) : t("{name} follows its own order again", { name: g.name }), "ok");
    jumpMarks();
    firstMarks(); // the groups page's card shows the pin (unpinFirst)
    return true;
  }
  // jumpMarks: each row and each folded parent group on the stage of a
  // request to a group of the user's can be pinned in it from its circle,
  // which shows the pin when it is (mutually exclusive via Group.First)
  function jumpMarks() {
    const all = src();
    for (const row of rows.values()) {
      const gid = row.gid || all?.get?.(row.rid)?.group?.id || "";
      const g = gid && !row.w.fallback ? groups?.groups.find((x) => x.id === gid && !x.auto) : null;
      const acct = g ? planAccount(row.w) : "", first = !!acct && !isGroupPin(g.first) && sameAccount(acct, g.first);
      row.jump = acct ? { gid, acct } : null;
      if (row.pinWas === (acct ? acct + (first ? "!" : "") : "")) continue;
      row.pinWas = acct ? acct + (first ? "!" : "") : "";
      pinDot(row.dot, !!acct, first, () => jumpRow(row));
    }
    for (const f of folds.values()) {
      const r0 = f.ids?.length ? rows.get(f.ids[0]) : null;
      const gid = r0 ? r0.gid || all?.get?.(r0.rid)?.group?.id || "" : "";
      const g = gid && !f.w.fallback ? groups?.groups.find((x) => x.id === gid && !x.auto) : null;
      const mem = g ? foldMember(f.w) : "", first = !!mem && sameAccount(mem, g.first);
      f.jump = mem ? { gid, acct: mem } : null;
      if (f.pinWas === (mem ? mem + (first ? "!" : "") : "")) continue;
      f.pinWas = mem ? mem + (first ? "!" : "") : "";
      pinDot(f.dot, !!mem, first, () => jumpFold(f), true);
    }
    pinnedNote();
  }
  async function jumpRow(row) {
    if (!row.jump || row.busy) return;
    row.busy = true;
    try { await jumpInGroup(row.jump.gid, row.jump.acct, whoOnly(row.w) || row.w.name || row.w.provider); } finally { row.busy = false; }
  }
  async function jumpFold(f) {
    if (!f.jump || f.busy) return;
    f.busy = true;
    try { await jumpInGroup(f.jump.gid, f.jump.acct, (f.w.name || f.w.provider) + (f.w.model ? " · " + f.w.model : "")); } finally { f.busy = false; }
  }
  function makeRow(w) {
    const li = el("li"), b = el("b");
    b.append(icon(w.icon || (w.preset ? w.preset : "generic")));
    // a key's row is headed by its provider's name (prov), set in rebuild
    const prov = el("span", "prov", ""), name = el("span", "who" + (whoOwn(w) ? " own-name" : ""), whoOnly(w));
    // the provider's name heads the card; a row names what differs
    const sub = el("span", "", rowSub(w, false, false));
    b.append(prov, name, " ", sub, el("code", "mdl", w.fixed ? `${w.model}:${w.fixed}` : w.model));
    if (w.fixed) b.title = t("{level} reasoning, fixed on this model in the group", { level: w.fixed });
    if (w.fast) {
      // the group sends this member in its vendor's fast mode
      const f = el("small", "fb", t(w.ultra ? "Ultrafast" : "fast"));
      f.title = t(w.ultra ? "Sent Ultrafast where the account offers it, as the group says" : "Sent in its vendor's fast mode, as the group says");
      b.append(f);
    }
    if (w.fallback) b.append(el("small", "fb", t("fallback")));
    // its bar is Usage's .quota-track, coloured alike (normalcoder_ on X)
    const st = el("em"), bar = el("div", "bar quota-track"), bi = el("i"), tg = el("span", "tag");
    bar.append(bi);
    cutTip(st);
    // every window the account has, as Usage reads them (the seat's windows
    // line), then what it did for the request it was picked for (render)
    const wn = el("div", "wins"), pk = el("div", "pick");
    const dot = el("i", "dot");
    li.append(dot, b, st, bar, tg, wn, pk);
    li.title = w.id;
    // its circle pins it in its group (jumpMarks), the row itself doesn't
    return { li, dot, wire: path(), st, bi, tg, wn, pick: pk, w, provEl: prov, subEl: sub, nameEl: name, nameWas: name.textContent };
  }
  // keyLed: a key's row is headed by its provider's name, the key's
  // after it, muted: a key's name is often only its masked secret
  // ("sk-4…ab10"), which says nothing of whose it is, so two relays' keys
  // each serving one model read alike (iamleehom on X). Under a fold,
  // whose heading names the provider, the key's name leads the row.
  const keyLed = (w, folded) => w.kind === "key" && !folded;
  // rowSub is what a row says after the name: a fallback's provider, an
  // account's plan; and the provider of an account (or a folded key) named
  // as one of another provider's on the stage is (twin), so two
  // providers' Key-01 rows, each of the same model, are told apart
  // (iamleehom on Discord); a key-led row says its provider before it
  const rowSub = (w, twin, folded) => keyLed(w, folded) ? planName(w.plan) || ""
    : w.fallback ? w.name : w.kind === "provider" ? "" : twin ? [w.name || w.provider, planName(w.plan)].filter(Boolean).join(" · ") : planName(w.plan) || "";

  // sync puts the staged routes on the stage: each agent on the left, and
  // the accounts they weighed, each route's in the order it weighed them —
  // a new order of the same accounts moves them to their places, so it
  // shows. Accounts and agents stay where they are while they stay.
  // Out of sight none of the stage is drawn: resume() draws it as it is
  // when the page comes back. Built while hidden, every trace update put
  // new agents, rows and wires in, and their entrance and live animations,
  // held by a timeline that doesn't run while the window is hidden, kept
  // each replaced node alive (#2515, #2513). Back in sight with the stage
  // built from what it would be built from now ("back"), it is brought up
  // to date as in sight, not taken down and built again: the same agents,
  // accounts and wires made anew each time the page was picked (#4652)
  let builtFrom = [];
  function sync(force) {
    if (!shown()) return;
    const rs = staged();
    if (!rs.length) return;
    const from = () => [cur, pinned, day, rp, purpose.join(), document.documentElement.lang, ...rs,
      ...rs.flatMap((r) => [...r.order, ...(r.left || [])].map(who))];
    const now = from(), same = now.length === builtFrom.length && now.every((x, i) => x === builtFrom[i]);
    if (force === "back" ? !same : force) steady(() => rebuild(rs, true));
    else rebuild(rs, false);
    builtFrom = from(); // as built: rebuild takes cur from the routes
  }
  function rebuild(rs, force) {
    // live, the request the card tells of stays (told), not the newest staged
    const stay = pinned || (!rp && !day && cur && src().get(cur.id)) || rs[rs.length - 1];
    cur = src().get(stay.id) || stay;
    if (force) {
      for (const row of rows.values()) row.wire.remove();
      rows = new Map();
      for (const s of subs.values()) s.wire.remove();
      subs.clear();
      for (const f of folds.values()) f.wire.remove();
      folds.clear();
      list.replaceChildren();
      for (const a of agents.values()) a.wire.remove();
      agents.clear();
      srcs.replaceChildren();
    }
    // agents
    const ags = [...new Set(rs.map(srcOf))];
    for (const [id, a] of agents) if (!ags.includes(id)) { a.node.remove(); a.wire.remove(); agents.delete(id); }
    const keep = [...agents.keys()];
    const nodes = [...keep, ...ags.filter((a) => !keep.includes(a))].map((id) => agentNode(id).node);
    if (nodes.some((x, i) => srcs.children[i] !== x) || srcs.children.length !== nodes.length) srcs.replaceChildren(...nodes);
    srcs.classList.toggle("many", ags.length > 1);
    hues(ags);
    for (const id of ags) {
      const a = agents.get(id), r = rs.filter((x) => srcOf(x) === id).pop(), ag = agentOf(r.agent);
      for (const n of [a.node, a.wire]) n.style.setProperty("--agent", hueOf(id));
      if (a.icon !== (ag?.icon || "generic")) { a.icon = ag?.icon || "generic"; a.ic.replaceChildren(icon(a.icon)); }
      setWho(a.name, r);
      // one agent working in more than one folder at once: which, by
      // their last level (#1068). The stage holds an agent's latest
      // request alone, so its others still going, or just done, count too.
      const n = now(), going = pinned ? [] : [...src().values()].filter((x) => srcOf(x) === id && (!x.done || at(x.time) + (x.ms || 0) > n - LINGER));
      const fs = foldersOf([...new Set([...going, ...rs.filter((x) => srcOf(x) === id)])].sort((x, y) => x.id - y.id));
      // told again every second (countdown): only what changed is written
      const pc = nodeComputer(r), many = fs.length > 1;
      setText(a.mdl, pc || (many ? fs.map(lastLevel).join(", ") : r.model));
      // the effort the last try was sent at, else the one asked; how it
      // came to be on hover
      const tr = r.tries?.at(-1)?.effort ? r.tries.at(-1) : r.effort ? { effort: r.effort } : null;
      setText(a.ef, pc || many || !tr ? "" : tr.effort);
      // the group it asked for opens the group's editor (KaCli on Discord)
      const grp = !pc && !many && r.group ? r.group : null;
      leads(a.mdl, "group", grp?.id || "", grp ? t("Edit routing group {name}", { name: grp.name || grp.id }) : "");
      const tip = [...callerLines(r), r.model, ...(tr ? [effortNote(r, tr)] : []), ...fs.map((f) => t("Folder") + ": " + f)].join("\n");
      if (a.node.title !== tip) a.node.title = tip;
    }
    // the account sets, the latest of each
    const latest = new Map();
    for (const r of rs) latest.set(setOf(r), r);
    sets = [...sets.filter((k) => latest.has(k)), ...[...latest.keys()].filter((k) => !sets.includes(k))];
    // a Set beside the list: hundreds of keys looked each other up (#3164)
    const ids = [], has = new Set(), wOf = new Map(), rOf = new Map(), gOf = new Map();
    // the routes the sets are of, each its sets together. With more than
    // one on the stage, each route's rows hang under a heading naming it:
    // under a header naming one route, the rows of the other agents'
    // routes read as that one's (hoobnn on Discord: a group "3 on" over
    // five rows, Pi's zcode and OpenCode's Kimi Code among them)
    const byWay = new Map();
    for (const k of sets) { const w = wayOf(latest.get(k)); byWay.has(w) ? byWay.get(w).push(k) : byWay.set(w, [k]); }
    const tallNow = (w) => !openTo && !!tallOf.get(w);
    ways = byWay.size > 1 || [...byWay.keys()].some(tallNow) ? wayInfos(rs) : null;
    const wayAt = new Map();
    for (const [w, ks] of byWay) for (const k of ks) {
      for (const x of seated(latest.get(k))) { const id = seatRow(latest.get(k), x); if (!has.has(id)) { has.add(id); ids.push(id); wayAt.set(id, w); } }
    }
    // each row is the one seated drew: in order, else left as itself, never
    // the same account left again as held by another group in the group,
    // whose via names that group (abcd___1 on Discord: A组, B组 and C组
    // in one group each had their account under the last group's heading)
    for (const r of rs) {
      const mine = new Map(), left = r.left || [];
      for (const w of [...r.order, ...left.filter((x) => !x.held), ...left.filter((x) => x.held)]) if (!mine.has(seatRow(r, w))) mine.set(seatRow(r, w), w);
      for (const [id, w] of mine) { wOf.set(id, w); rOf.set(id, r.id); gOf.set(id, r.group?.id || ""); }
    }
    // where each was, of those on the stage: a key folded away was nowhere
    const before = new Map([...[...rows].map(([id, row]) => [id, row.li]), ...[...folds].map(([k, f]) => ["\u0001" + k, f.li])]
      .filter(([, li]) => li.isConnected).map(([id, li]) => [id, li.getBoundingClientRect().top]));
    for (const [id, row] of rows) if (!has.has(id)) { row.li.remove(); row.wire.remove(); rows.delete(id); }
    if (list.querySelector(".idle")) list.replaceChildren();
    for (const id of ids) {
      let row = rows.get(id);
      if (!row) {
        row = makeRow(wOf.get(id));
        rows.set(id, row);
        if (before.size && !still()) row.li.classList.add("new");
      }
      row.w = wOf.get(id);
      row.rid = rOf.get(id);
      row.gid = gOf.get(id) || "";
      // its way down: its route's heading, then the groups in the group
      row.path = ways ? [wayAt.get(id), ...(row.w.via || [])] : row.w.via || [];
    }
    // A rule can choose a shared member's later place while the stage's
    // original member order still puts that model after another sibling.
    // Keep each path together so every model stands under its own heading.
    const together = (xs, depth = 0) => {
      const at = new Map();
      for (const id of xs) {
        const key = rows.get(id).path[depth] ?? Symbol();
        if (!at.has(key)) at.set(key, []);
        at.get(key).push(id);
      }
      return [...at.values()].flatMap((run) => run.length > 1 ? together(run, depth + 1) : run);
    };
    together(ids).forEach((id, i) => { ids[i] = id; });
    // a group in the group heads its models, which it routes by its own
    // routing, set in under it
    // keys or accounts side by side that fold together, FOLD_AT or more
    const foldOf = new Map();
    let run = [];
    const flush = () => {
      if (run.length && run.length >= foldAt(rows.get(run[0]).w.kind === "account")) {
        const w = rows.get(run[0]).w, f = foldNode(foldKey(w, rows.get(run[0]).path), w), acct = w.kind === "account";
        f.ids = run;
        shut(f, isOpen(f.pk, foldStartsOpen(acct, run.length)),
          acct ? "Fold these accounts into one row" : "Fold these keys into one row", acct ? "Show each account" : "Show each key");
        for (const id of run) foldOf.set(id, f);
      }
      run = [];
    };
    for (const id of ids) {
      const w = rows.get(id).w;
      if (folding(w) && run.length && foldKey(rows.get(run[0]).w, rows.get(run[0]).path) === foldKey(w, rows.get(id).path)) run.push(id);
      else { flush(); if (folding(w)) run = [id]; }
    }
    flush();
    // a row's name and what it says after it: a key named by its provider,
    // unless a fold over it names that; and a name more than one
    // provider's rows go by says the provider too
    const provsOf = new Map();
    for (const id of ids) {
      const w = rows.get(id).w;
      if (w.kind !== "provider" && !keyLed(w, foldOf.has(id))) { const n = whoOnly(w); provsOf.set(n, (provsOf.get(n) || new Set()).add(w.provider)); }
    }
    for (const id of ids) {
      const row = rows.get(id), folded = foldOf.has(id), led = keyLed(row.w, folded);
      setText(row.provEl, led ? row.w.name || row.w.provider : "");
      // the name as it is now: a rename after the row was made shows.
      // Written only when it changed, as Hide accounts masks what is in
      // the element and an unchanged write would undo its mask
      const nm = whoOnly(row.w);
      if (nm !== row.nameWas) row.nameEl.textContent = row.nameWas = nm;
      row.nameEl.classList.toggle("own-name", whoOwn(row.w));
      setText(row.subEl, rowSub(row.w, !led && provsOf.get(whoOnly(row.w))?.size > 1, folded));
      row.li.classList.toggle("keyled", led);
    }
    // how many each group in the group routes to, which folds it when LONG
    const under = new Map();
    for (const id of ids) {
      const via = rows.get(id).path;
      for (let d = 1; d <= via.length; d++) { const k = via.slice(0, d).join(">"); under.set(k, (under.get(k) || 0) + 1); }
    }
    const els = [], want = new Set(), infos = rs.flatMap((r) => r.group?.subs || []);
    const elWay = []; // the route each of els is under, null for a route's own heading
    const add = (e, w) => { els.push(e); elWay.push(w); };
    for (const id of ids) {
      const row = rows.get(id), via = row.path, f = foldOf.get(id);
      row.fold = f ? f.key : null;
      const depth = String(via.length + (f ? 1 : 0));
      if (row.li.style.getPropertyValue("--depth") !== depth) row.li.style.setProperty("--depth", depth);
      row.up = via.length ? via.join(">") : null;
      row.shut = null;
      for (let d = 0; d < via.length; d++) {
        const key = via.slice(0, d + 1).join(">");
        if (!want.has(key)) {
          want.add(key);
          const way = !d && ways?.get(via[0]);
          const sub = !way && infos.find((x) => x.id === via[d]);
          const s = subNode(key, way || (sub ? { ...sub, known: true } : { id: via[d], name: via[d] }), d);
          // a route's heading starts open, whatever its length (a second
          // agent coming shouldn't fold the first's rows away), unless its
          // rows were measured too tall for the window (tallOf)
          if (way) shut(s, isOpen(s.pk, !tallNow(via[0])), "Fold this route into one row", "Show where this route goes");
          else shut(s, isOpen(s.pk, openTo ? true : under.get(key) < LONG), "Fold this group into one row", "Show what this group routes to");
          add(s.li, way ? null : wayAt.get(id));
        }
        // folded: what it routes to is its heading's
        if (!subs.get(key).open) { row.shut = key; break; }
      }
      if (row.shut) continue;
      if (f) {
        if (!want.has("\u0001" + f.key)) {
          want.add("\u0001" + f.key);
          f.up = row.up;
          f.li.style.setProperty("--depth", via.length);
          add(f.li, wayAt.get(id));
        }
        if (!f.open) continue;
      }
      add(row.li, wayAt.get(id));
    }
    for (const [k, s] of subs) if (!want.has(k)) { s.li.remove(); s.wire.remove(); subs.delete(k); }
    for (const [k, f] of folds) if (!want.has("\u0001" + k)) { f.li.remove(); f.wire.remove(); folds.delete(k); }
    jumpMarks();
    put(place(els));
    // FLIP: from where each was to its new place
    let moved = false;
    const placed = [...[...rows].map(([id, row]) => [id, row.li]), ...[...folds].map(([k, f]) => ["\u0001" + k, f.li])].filter(([, li]) => li.isConnected);
    // each row's place read before any is moved: a row moved between two
    // reads laid the stage out again, once a row of hundreds (#3164)
    // (a row still sliding from the last move is read where it slides to)
    const dys = still() ? [] : placed.map(([id, li]) => before.has(id) ? before.get(id) - li.getBoundingClientRect().top + (slides.has(li) ? slid(slides.get(li)) : 0) : 0);
    // a route gone from the stage took its rows with it: the list keeps its
    // room, read with the rows just read, before anything is moved (once
    // what it reads is there: storyW is declared further down)
    const room = [listHold.key, listHold.hs];
    if (listHold.on) holdList();
    // each slides from there by its transform's transition (routing.css),
    // which says how far it has come (slid) without the page being laid
    // out to read it. A slide made with li.animate() instead painted the
    // rows again each frame of it, which cost the GPU process more than
    // the layouts saved
    const go = [];
    placed.forEach(([, li], i) => {
      if (!dys[i]) return;
      moved = true;
      li.style.transition = "none";
      li.style.transform = `translateY(${dys[i]}px)`;
      go.push([li, dys[i]]);
    });
    if (moved) {
      void list.offsetWidth;
      for (const [, li] of placed) { li.style.transition = ""; li.style.transform = ""; }
      for (const [li, dy] of go) {
        const a = li.getAnimations().find((x) => x.transitionProperty === "transform");
        if (!a) { slides.delete(li); continue; }
        const s = { a, dy };
        slides.set(li, s);
        const end = () => { if (slides.get(li) === s) slides.delete(li); };
        a.addEventListener("finish", end);
        a.addEventListener("cancel", end);
      }
      kick();
    }
    header(cur, ags.length);
    layout();
    // a route the reader folded is measured once they open it
    tallSoon = !openTo && [...byWay.keys()].some((w) => !tallOf.has(w) && (!ways || subs.get(w)?.open)) ? { rs, els, elWay, room } : null;
  }
  // after render has filled the rows in (a row is drawn empty first, and
  // its words decide its height): each route not measured yet and shown
  // open, how tall it is as if alone on the stage. One too tall is built
  // again under its heading, folded, in the same task, so the frame
  // painted never has it open
  function measureTall() {
    const m = tallSoon;
    tallSoon = null;
    if (!m || openTo || !shown()) return;
    // laid out as the first frame will be: marked for the width it is
    // now, and every row drawn, for this one reading (a row
    // content-visibility hasn't drawn yet is only its guessed height)
    markNow(box, boxMarks);
    markNow(list, listMarks);
    if (!layout()) return;
    let again = false;
    // a fold or group in the group the reader opened stays in sight: its
    // route isn't folded away over it
    const mine = new Set([...folds.values(), ...subs.values()].filter((x) => keysOpen.has(x.pk)).map((x) => x.li));
    for (const e of m.els) e.style.contentVisibility = "visible";
    // a card's line for the last request's words (.pick, routing.css),
    // on the cards picked only, is left out: which card says it changes
    // request by request, and a route folds or not by its rows alone
    const held = (e) => {
      const p = e.isConnected && e.querySelector(":scope > .pick");
      const r = p && p.getBoundingClientRect().height;
      return r ? r + (parseFloat(getComputedStyle(e).rowGap) || 0) : 0;
    };
    const hs = m.els.map((e) => e.isConnected ? e.getBoundingClientRect().height - held(e) : heightOf(e));
    for (const e of m.els) e.style.contentVisibility = "";
    for (const w of new Set(m.elWay)) {
      if (w == null || tallOf.has(w) || (ways && !subs.get(w)?.open)) continue;
      let n = 0, h = -listGap, opened = false;
      m.els.forEach((e, i) => { if (m.elWay[i] === w) { n++; h += hs[i] + listGap; opened ||= mine.has(e); } });
      const tall = !opened && n >= TALL && listAt + h > viewH;
      tallOf.set(w, tall);
      again ||= tall;
    }
    // the room the list held is put back as it was before these rows,
    // which are never painted: holdList read them open, and kept the
    // stage that tall for a minute with the route folded (#9527: it
    // reads them once the stage's width is known, which a trace
    // answering late, on a loaded machine, lets come first)
    if (again) {
      listHold.hs = listHold.key === m.room[0] ? m.room[1] : [];
      list.style.minHeight = "";
      steady(() => rebuild(m.rs, false));
      render();
    }
  }

  // header tells of the route the log tells of: its provider or group,
  // and how it routes
  // It names how the route routes where that can be changed, and takes
  // the reader to where it is (xczzhh on X: it said Smart, and nothing
  // changed it); a provider with only one account or key on has nothing
  // to route, and says so instead.
  let headOf = null; // what the head tells of, told again once the pools are in
  function header(r, many) {
    headOf = [r, many];
    const f = r.order.find((x) => !x.fallback) || r.order[0];
    const g = r.group;
    const routing = g ? g.routing || "" : f?.routing || "";
    const m = modeOf(routing);
    // a group is said by its members on as the request came (GroupRef's
    // members, those ready), not by who this request was weighed among:
    // a conversation held to one member (native compaction, Strict, a
    // sealed task, a key's models) read as the group having one on
    // (adorable_piglet on Discord: three of five on, "1 on"); why it went
    // to that one alone is the first line's to say
    const on = g?.members?.length || r.order.filter((x) => !x.fallback).length;
    const pool = !g && f ? poolOf(f.provider) : null;
    // none weighed: a request magpie holds before routing it (masked
    // first, or still read), or one nothing took. It says so, not "0 on"
    // over the one-account hint (Jason on Discord: a held Codex turn read
    // "magpie · 0 on" and "only one account is on")
    const none = !r.order.length;
    const lone = !g && on === 1 && !pool;
    // the head is told again every second: a chip whose text node is
    // swapped while it is pressed gets no click in WebKit (#2151), so
    // only what changed is written
    setText(chip, t(m[0]));
    chip.hidden = lone || (none && !g);
    goTo(chip, g ? "group:" + g.id : pool ? "pool:" + f.provider : "", g ? g.name : f?.name || r.provider);
    hubText();
    const name = g ? g.name : f?.name || r.provider, tail = (g ? " · " + t("routing group") : "")
      + (none ? (r.done ? "" : " · " + waitWord(r)) : " · " + t(on === 1 ? "one on" : "{n} on", { n: on }))
      + (many > 1 ? " · " + t("{n} agents at once", { n: many }) : "");
    // its name opens its settings (KaCli Core H on Discord): a group's
    // editor, or its provider's
    const pid = !g && f && providers?.providers?.some((x) => x.id === ownOf(f)) ? ownOf(f) : "";
    const open = g ? "group\u0000" + g.id : pid ? "provider\u0000" + pid : "";
    if (what.childElementCount < 2 || what.children[0].textContent !== name || what.children[1].textContent !== tail || (what.children[0].dataset.to || "") !== open) {
      const b = el("b", "", name);
      if (g) opens(b, "group", g.id, t("Edit routing group {name}", { name }));
      else if (pid) opens(b, "provider", pid, t("Open {name} in Providers", { name }));
      what.replaceChildren(b, el("span", "", tail));
    }
    pinnedNote();
    // keys that read their own windows are weighed as accounts are
    const keys = !routing && f?.kind === "key" && !r.order.some((x) => x.known) && !g;
    const said = none ? noneWhy(r) : lone ? t(LONE) : g && routing === "order" ? t(GROUP_ORDER) : g && routing === "weight" ? t(GROUP_WEIGHT) : t(keys ? KEYS_SMART : m[1]);
    const sk = keys ? "keys" : m === MODES[routing] ? routing : m === MODES[""] ? "" : null;
    const short = !none && !lone && sk !== null && MODE_SAYS[sk];
    setText(mode, short ? t(short) : said);
    if (mode.title !== (short ? said : "")) mode.title = short ? said : "";
    holdMode();
  }
  // holdMode keeps the line under the head, live, as tall as the tallest
  // of the lines it said in the last minute: it sits over the list, so a
  // request picked whose line is shorter (one nothing took says so in a
  // line, where one account on gave three) pulled the list up under the
  // reader's click. Held by the words and when they were last said, not
  // by the last few requests: with several providers and groups the line
  // takes turns between one line and three, and the last three alone let
  // it shrink and grow again, moving the whole stage 36px each time
  // (unscientific-9 on Discord: the page jumped up and down). A layout is
  // read only when new words or a new width come (#3164)
  const MODE_HELD = 6e4;
  let modeHold = { key: "", told: new Map() };
  function holdMode() {
    const w = storyW;
    if (rp || day || !w) {
      if (mode.style.minHeight) mode.style.minHeight = "";
      modeHold = { key: "", told: new Map() };
      return;
    }
    const key = JSON.stringify([w, document.documentElement.lang]);
    if (key !== modeHold.key) modeHold = { key, told: new Map() };
    const at = performance.now();
    let own = modeHold.told.get(mode.textContent);
    if (!own) {
      mode.style.minHeight = "";
      modeHold.told.set(mode.textContent, own = [mode.getBoundingClientRect().height, at]);
    }
    own[1] = at;
    let held = 0;
    for (const [words, h] of modeHold.told) {
      if (at - h[1] > MODE_HELD) modeHold.told.delete(words);
      else held = Math.max(held, h[0]);
    }
    const min = held > own[0] ? held + "px" : "";
    if (mode.style.minHeight !== min) mode.style.minHeight = min;
  }
  // goTo makes what names a routing a way to where it is set: a provider's
  // own under Several accounts or keys, a group's its card
  function goTo(e, go, name) {
    e.classList.toggle("rt-go", !!go);
    if (go) {
      const title = t("Change how {name} routes", { name });
      if (e.dataset.go !== go) e.dataset.go = go;
      if (e.tabIndex !== 0) e.tabIndex = 0;
      if (e.getAttribute("role") !== "button") e.setAttribute("role", "button");
      if (e.title !== title) e.title = title;
    } else for (const a of ["data-go", "tabindex", "role", "title"]) e.removeAttribute(a);
  }
  async function goRouting(e, go) {
    const i = go.indexOf(":"), kind = go.slice(0, i), id = CSS.escape(go.slice(i + 1));
    const row = kind === "group" ? gList.querySelector(`.rt-group[data-id="${id}"]`) : pList.querySelector(`.rt-pool[data-provider="${id}"]`);
    if (!row || featureHides(row)) return;
    // they are on the Routing groups page (on Routing with the groups
    // off: groupsHome): it opens, and the row comes
    // into sight as the reader's click asked. A page just opened is at the
    // row at once, and that is where the reader is in it (arrived): else
    // the page put itself back where the reader last left it
    const home = gsec.closest("main") || gView();
    const asked = window.scrollOnPurpose?.(e), opens = home.hidden;
    if (opens && !(await window.show(home.id.slice("view-".length)))) return;
    // from Routing: its toolbar leads back to the request (gBack)
    if (opens && home === gView() && e.target.closest?.("#view-routing")) openedFrom(e.target.closest(".rt-go"));
    if (asked) {
      readerScrolls(1000);
      row.scrollIntoView({ block: "center", behavior: opens || still() ? "auto" : "smooth" });
      if (opens) window.arrived?.(home);
    }
    row.classList.remove("rt-found");
    void row.offsetWidth;
    row.classList.add("rt-found");
    // unlit once it has faded, and the lines between rows come back
    row.onanimationend = (ev) => {
      if (ev.target !== row || ev.animationName !== "pm-lit") return;
      row.classList.remove("rt-found");
      row.onanimationend = null;
    };
    row.querySelector(".segs .opt.on")?.focus({ preventScroll: true });
  }
  // Settings › General › Advanced › Names open their settings Off (chen
  // on Discord, 12-15; settings.NoNameLinks, the root marked by saved.js):
  // every name opens marks is plain words, no underline, no hover, and a
  // click on it does what a click on the words around it does. Each keeps
  // where it leads (data-to, data-to-title) for when it is On again.
  const linksOff = () => document.documentElement.dataset.nameLinks === "off";
  // dress: a name a way to its settings (.rt-open, a button with its
  // title) while it leads somewhere and the names are links; plain words
  // otherwise
  function dress(e) {
    const on = !!e.dataset.to && !linksOff();
    e.classList.toggle("rt-open", on);
    if (on) {
      e.tabIndex = 0;
      e.setAttribute("role", "button");
      e.title = e.dataset.toTitle || "";
    } else {
      e.removeAttribute("tabindex");
      e.removeAttribute("role");
      e.removeAttribute("title");
    }
  }
  // opens makes a name a way to its settings (openNamed): a group's
  // editor, a provider's, or a model lit among its provider's
  function opens(e, kind, id, title, model = "") {
    e.dataset.to = kind + "\u0000" + id;
    e.dataset.toTitle = title;
    if (model) e.dataset.model = model;
    dress(e);
  }
  // leads keeps a name on the stage a way to its settings while id is
  // known, and plain words when it isn't (its provider not in the list):
  // written only when it changes, as the stage is told again each second
  function leads(e, kind, id, title) {
    const to = id ? kind + "\u0000" + id : "";
    if ((e.dataset.to || "") === to && (!to || e.dataset.toTitle === title) && e.classList.contains("rt-open") === (!!to && !linksOff())) return;
    if (to) return opens(e, kind, id, title);
    delete e.dataset.to;
    delete e.dataset.toTitle;
    dress(e);
  }
  // routingNameLinks: every name dressed again once the root's mark
  // changed (saved.js's sync), those on the pages and the provider
  // headings kept to be drawn again (provHeads)
  window.routingNameLinks = () => {
    for (const e of document.querySelectorAll("[data-to-title]")) dress(e);
    for (const { h } of provHeads.values()) h.querySelectorAll("[data-to-title]").forEach(dress);
  };
  // ownOf: the provider a seat's settings are under; Codex's own sign-in
  // (relayed as Codex sent it) is the codex provider's, as signInAgain has
  function ownOf(w) { return w.provider === "openai" && w.agent === "codex" ? "codex" : w.provider; }
  // openNamed opens what b names: a group's editor, or a provider's (a
  // modal) with the model's chip lit. The chip is moved into sight only
  // as the reader's click asked (scrollOnPurpose), else lit where it is.
  async function openNamed(e, b) {
    const [kind, id] = b.dataset.to.split("\u0000"), model = b.dataset.model;
    const asked = window.scrollOnPurpose?.(e, 3000);
    if (kind === "group") return window.routingOpenGroup?.(id, null, asked);
    await toProvider(id);
    // the editor is drawn, and again as the list comes in: lit once the
    // same one is there a moment later (as finder.js has it). A chip in a
    // list filtered or cut short (#685) is filtered to.
    const ed = () => (editing === id ? $("#modal:not(.out) .editor") : null);
    const at = () => (model && ed()?.querySelector(`.mchip[data-model="${CSS.escape(model)}"]`)) || ed();
    let n = null, asks = 0;
    for (let i = 0; i < 40; i++) {
      const m = at();
      if (m && m === n && (!model || m.matches(".mchip") || asks > 4)) break;
      if (model && m && !m.matches(".mchip") && m === n && !asks++) {
        const q = m.querySelector(".models input");
        if (q) { q.value = model; q.dispatchEvent(new Event("input")); }
      } else if (asks) asks++;
      n = m;
      await new Promise((r) => setTimeout(r, 100));
    }
    // only the model's chip is lit: the editor itself opens as it does
    // from Providers, never tinted green (enocxzlw on X)
    if (!n || n !== at() || !n.matches(".mchip")) return;
    if (asked) {
      n.scrollIntoView({ block: "center" });
      window.arrived?.($("#modal .ebody") || $("#modal"));
    }
    n.classList.remove("find-lit");
    void n.offsetWidth;
    n.classList.add("find-lit");
  }
  // on Routing, and a provider named on a group's card (connor_yang on
  // Discord: Routing's names opened their provider, a group's didn't)
  for (const v of [$("#view-routing"), gView()]) {
    v?.addEventListener("click", (e) => {
      const b = e.target.closest?.(".rt-open[data-to]");
      if (b) { e.stopPropagation(); openNamed(e, b); }
    });
    v?.addEventListener("keydown", (e) => {
      const b = (e.key === "Enter" || e.key === " ") && e.target.closest?.(".rt-open[data-to]");
      if (!b) return;
      e.preventDefault();
      openNamed(e, b);
    });
  }
  // on both pages: a request's group, and a group or provider named in
  // another group's card
  for (const v of [$("#view-routing"), gView()]) {
    v?.addEventListener("click", (e) => {
      const g = e.target.closest(".rt-go[data-go]");
      if (g) goRouting(e, g.dataset.go);
    });
    v?.addEventListener("keydown", (e) => {
      const g = (e.key === "Enter" || e.key === " ") && e.target.closest?.(".rt-go[data-go]");
      if (!g) return;
      e.preventDefault();
      goRouting(e, g.dataset.go);
    });
  }

  // lightRow lights a row and its wire: on for the one answering or that
  // answered the request shown, now and a flowing wire only while a
  // request is with it (#2386)
  // tint: a fold's or a group's wire in the colour of the row lit under
  // it, or in none
  function tint(wire, from) {
    const c = from?.style.getPropertyValue("--agent");
    if (c) wire.style.setProperty("--agent", c); else wire.style.removeProperty("--agent");
  }
  function lightRow(li, wire, on, now) {
    li.classList.toggle("on", on);
    li.classList.toggle("now", on && now);
    wire.classList.toggle("live", on && now);
    wire.classList.toggle("lit", on && !now);
  }

  // what a row says now: resting, answering, or what routing weighed it by
  function render() {
    if (!cur) return;
    hubText();
    const n = now(), rs = staged();
    const trying = new Map(), busy = new Set(); // a seat → the request it answers now
    for (const r of rs) for (const tr of r.tries) if (!tr.done) { trying.set(tryseat(r, tr), r); busy.add(srcOf(r)); }
    askUnnamed(rs);
    const onWire = new Map(); // a seat → the agent whose magpie is at it
    for (const f of flying.values()) { onWire.set(f.id, f.agent); busy.add(f.agent); }
    // what each request found, read once a pass: hundreds of a route's
    // keys each read their route's whole list again (#3164)
    const found = new Map();
    // the providers in the list: a row's name opens its provider's editor
    // only while it is there, so it never leads nowhere (KaCli on Discord)
    const provIds = new Set((providers?.providers || []).map((x) => x.id));
    const leadTo = (e, w, on) => {
      const own = on && provIds.has(ownOf(w)) ? ownOf(w) : "";
      leads(e, "provider", own, own ? t("Open {name} in Providers", { name: w.name || w.provider }) : "");
    };
    for (const fo of folds.values()) { const who = fo.b.querySelector(".who"); if (who && fo.w) leadTo(who, fo.w, true); }
    // the cards whose last request's line (.pick) came or went this pass:
    // only those change height, and nudge slides the cards under them
    const grew = [];
    let lineGone = false, lineCame = false;
    // a line that came takes a line's room, unless its card still holds
    // it; one another card took over leaves its room held (li.hold) until
    // the lines have been still a while (unhold): with requests coming
    // every few hundred ms the line moves card to card on each, and the
    // cards stay where they are instead of sliding with every one (chen:
    // 鸟多的时候). A fold opened gives its line's room back at once.
    const lineMoved = (li, had, has, now) => {
      if (had === has) return;
      if (has) { if (li.classList.contains("hold")) li.classList.remove("hold"); else { grew.push(li); lineCame = true; } }
      else if (now) grew.push(li);
      else { li.classList.add("hold"); lineGone = true; }
    };
    const findings = (r) => {
      let f = found.get(r);
      if (f) return f;
      const answered = new Set(), rests = new Map(), gave = new Map(), went = new Map();
      // a rest lifted since it was found (#1869), here or in the
      // provider's editor, is over: the row doesn't say it until the next
      // request is refused again (zoecats on Discord)
      const restAt = (id, m, rest, since) => {
        if (lifted(rest.key, since)) return;
        const rm = restModel(rest, m); rests.set(rm ? id + "\u0000" + rm : id, rest);
      };
      const modelOf = (tr) => tried(r, tr)?.model || tr.model || "";
      for (const w of r.order) if (w.rest) restAt(w.id, w.model, w.rest, at(r.time));
      for (const tr of r.tries) {
        if (tr.done && tryOk(tr)) answered.add(tryseat(r, tr));
        // the error the agent got: the last try's, once the request is
        // done, not one the gateway went on from (#2281)
        else if (tr.done && !tr.rest && !tr.again && !tr.earlier && r.done && tr === r.tries[r.tries.length - 1]) gave.set(tryseat(r, tr), tr);
        // one the gateway went on from says what it answered, and that the
        // request went on, not that the agent got it: one that rested too,
        // whose rest the next on its account lifted by answering (Dazzle_sys
        // on X: GPT-6.2 Sol failed, GPT-6 Luna on the same Codex account
        // answered, and Sol's row said nothing of why); while it still
        // rests, the row says so instead
        else if (tr.done && !tr.again && !tr.credits && tr !== r.tries[r.tries.length - 1]) went.set(tryseat(r, tr), tr);
        if (tr.rest) restAt(tr.id, modelOf(tr), tr.rest, at(tr.start) + (tr.ms || 0));
      }
      // it answered: whatever rest it began in is over
      for (const tr of r.tries) if (tr.done && tryOk(tr)) { rests.delete(tr.id); rests.delete(tr.id + "\u0000" + modelOf(tr)); }
      found.set(r, f = { answered, rests, gave, went });
      return f;
    };
    for (const [id, row] of rows) {
      // each row as the latest staged request that weighed it found it
      // rests by key or account, and by key or account and model for a
      // rest of one model only: the account's other models' rows don't
      // rest with it (#1960)
      const r = src().get(row.rid) || pinned || cur, { answered, rests, gave, went } = findings(r);
      const active = trying.get(id);
      const w = row.w, rest = rests.get(w.id) || rests.get(w.id + "\u0000" + (w.model || "")), resting = rest && at(rest.until) > n;
      // its figure's window named without the model its chip names (chen
      // on Discord: "deepseek-v4.1-flash" beside "deepseek-v4.1-flash
      // tokens (est.)"), as every window on the row (modelLed)
      const rowQuota = (x, used, left, vars) => quota(x, used, left, vars, w.model);
      // v: w as its bar says it, the plan's window (planSeat); f: the
      // window its words say, v but where routing held it back by its own
      leadTo(row.nameEl, w, true);
      leadTo(row.provEl, w, !!row.provEl.textContent);
      const v = planSeat(w);
      let f = v;
      // its account's card, the windows of the model it was weighed for
      const card = day ? null : seatCard(w);
      const smart = r.order[0] && id === seatRow(r, r.order[0]) && smartFor(r), said = smart ? t("picked for “{intent}”", { intent: smart }) : "";
      // the session it answers or answered, by its title, so which one
      // has the account shows (connor_yang on Discord): the request's
      // own, not each request's words
      // p: what the row did for the request it was picked for, on a line
      // of its own under its windows (chen on Discord: beside the row's
      // figure it ran to two lines on a fold of accounts); the row's own
      // status stays what it has left, as on a row not picked
      let s, b, p = "", named = "", figure = null, far = [];
      if (!w.unlisted && !resting && !w.window) {
        // a row another request weighed, answering that one: the header
        // tells of this request, so it says the answer is not this one's
        if (active) {
          // this request's progress beside the account answering it, its
          // speed so far first, where the speed it ends at goes; not when
          // the account answers another request, whose numbers they are
          const live = active.id === cur.id ? [liveSpeed(active), ...liveParts(active).map(([value]) => value)].filter(Boolean).join(" · ") : "";
          // gone quiet, it says the numbers only: "answering…" would read as
          // the vendor still writing
          const hushed = live && active.contentAt && Date.now() - active.contentAt >= liveQuietMs;
          p = hushed ? live
            : (active.id !== cur.id && agents.size <= 1 ? t("answering another request…") : t("answering…")) + (said && " · " + said) + (live ? " · " + live : "");
          named = titleOf(active);
        } else if (answered.has(id)) {
          // and how fast it wrote, as the request's row in the list says
          // it (a309871271 on X: 路由界面能否显示token的速度): on the row
          // whose try answered, none when it can't be told. Its try done
          // and the request not yet, the speed it wrote at so far stays
          // until the request's own takes its place
          const [, how, ok] = outcome(r), sp = !ok || tryseat(r, ok) !== id ? ""
            : r.done ? rowSpeed(r, how)?.text || "" : ok.done && tryOk(ok) ? liveSpeed(r) : "";
          p = (agents.size > 1 ? t("answered {agent}", { agent: agentName(r.agent) }) : t("answered this request")) + (said && " · " + said) + (sp ? " · " + sp : "");
          named = titleOf(r);
        }
      }
      // mine: the row says its own words, unless this request has it say
      // what it did instead (a failure, the intent, spread past)
      const sunkNow = w.sunk && !lifted(sunkKey(w), at(w.sunk));
      const mine = !w.unlisted && !resting && !w.window && !w.noURL && !w.reserve && !sunkNow && !w.free;
      // out: signed out, its vendor refused its sign-in (signedOut), so
      // what it has left isn't known and its bar is empty (chen on Discord)
      const out = !day && signedOut(w);
      if (w.unlisted) s = unlistedWord(w);
      else if (resting) s = restSay(rest);
      else if (w.window) s = t("request longer than its {n} window · passed over", { n: ctxShort(w.window) });
      else if (!p && out) s = t("Sign-in required");
      // picked, it says its figure: what it tried before it answered is
      // the log's, the intent is on its line (p)
      else if (!p && gave.has(id)) s = t("{status} · {fail} · passed to {agent}", { status: gave.get(id).status, fail: failWord(gave.get(id).fail, gave.get(id).rest), agent: agentName(r.agent) });
      else if (!p && went.has(id)) s = wentSay(went.get(id));
      else if (!p && spreadPast(r, w)) s = w.known ? (figure = v, rowQuota(v, "{n} used · other sessions on it · a new one went to one with fewer", "{n} left · other sessions on it · a new one went to one with fewer")) : t("other sessions on it · a new one went to one with fewer");
      else if (w.noURL) s = noURLWord(w);
      else if (w.reserve) s = t("in reserve · {n} at once", { n: w.reserve });
      else if (sunkNow) s = t("rate limited at {time} · at the back", { time: clock(w.sunk) });
      // in its plan's peak hours, behind the same model on another plan
      else if (w.planPeak && !p) s = w.known ? (figure = v, rowQuota(v, "{n} used · peak hours till {time}", "{n} left · peak hours till {time}", { time: clock(w.planPeak) })) : t("peak hours till {time} · after the others", { time: clock(w.planPeak) });
      // the row smart routing's intent put first says the intent instead
      else if (!p && said) s = said;
      // a model its vendor serves at no cost is no share of the account's
      // allowance: the windows are what the rest of it costs, so "100%
      // used" and its bar said the seat that always can answer was spent
      // (#3763). The gateway says .free under a routing that weighs by it.
      else if (w.free) s = t("free · costs nothing");
      // its figure is the plan's window, as its bar (v), but where the
      // words are why routing held it back, of the window it went by: the
      // row names that one ("5h 2% left · all but used up"), as a resting
      // row says its own in red
      else if (w.known) {
        if ((w.creditsLast && !r.order[0]?.creditsLast) || (tiered(w) && group(w) !== "fine")) f = w;
        figure = f;
        const soon = usedRenews(f);
        s = w.creditsLast && !r.order[0]?.creditsLast ? rowQuota(f, "{n} used · on credits · after the others", "{n} left · on credits · after the others")
          : tiered(w) && group(w) === "spent" && w.credits ? rowQuota(f, "{n} used · on credits", "{n} left · on credits")
          : tiered(w) && group(w) === "spent" ? rowQuota(f, "{n} used · all but used up", "{n} left · all but used up")
          : tiered(w) && group(w) === "low" ? rowQuota(f, "{n} used · kept for last", "{n} left · kept for last")
          : (b = behindWhy(r, w)) === "kept" ? rowQuota(f, "{n} used · conversation kept on another", "{n} left · conversation kept on another")
          : b === "sooner" && soon ? rowQuota(f, "{n} used · renews in {d} · one renewing sooner goes first", "{n} left · renews in {d} · one renewing sooner goes first", { d: dur(soon - n) })
          : b === "expires" && soon ? rowQuota(f, "{n} used · renews in {d} · one whose credits expire sooner goes first", "{n} left · renews in {d} · one whose credits expire sooner goes first", { d: dur(soon - n) })
          : b === "sooner" ? rowQuota(f, "{n} used · one renewing sooner goes first", "{n} left · one renewing sooner goes first")
          : b === "own" ? rowQuota(f, "{n} used · behind by its provider's own routing ({mode})", "{n} left · behind by its provider's own routing ({mode})", { mode: t(modeOf(w.routing)[0]) })
          : soon ? rowQuota(f, "{n} used · renews in {d}", "{n} left · renews in {d}", { d: dur(soon - n) }) : rowQuota(f, "{n} used", "{n} left");
      } else if (w.kind === "account") s = (!day && (winParts(w, card, w.model)[0]?.line || cardBalance(w) && t("{n} left", { n: cardBalance(w) }))) || (!day && cardError(w) ? t("Allowance unavailable — hover for why") : !day && !card && seatFreeModel(w) ? t("free · costs nothing") : t("what's left not known yet"));
      // another computer's magpie not weighed here: its card as the Usage
      // page read it from there, or why it couldn't (Yi_timeL on X: its
      // ChatGPT said "one key" under a Claude with its week)
      else if (!day && (far = remoteWinsOf(w, w.model)).length) s = far[0].text;
      else if (w.routing === "usage") s = t("{n} tokens lately", { n: tokens(w.tokens || 0) });
      else if (w.aside) s = t("{api} only · after the others", { api: API[w.speaks] || w.speaks || t("any API") });
      else if (w.speaks) s = t("{api} only", { api: API[w.speaks] || w.speaks });
      else s = w.kind === "key" ? t("API key") : t("one key");
      // when a known allowance renews stays on its row whatever the row is
      // doing (dzxx0496 on Discord): answering, kept for last, passed over.
      // A resting row says when it is back instead, a free one has nothing
      // to renew, and a row that says it already isn't told twice.
      // A window of its card used up while its bar is a longer one is
      // named, with when it is back (chen on Discord: the bar is the
      // month's, the 5 hours used up holds it now), and not listed again
      const cw = !resting && !w.unlisted && w.known && !w.free && card ? familyWindows(stopping(card).windows) || [] : [];
      const said1 = f.usedWindow || barWindow(cw)?.name, gone = cw.filter((x) => usedUp(x) && x.name !== said1);
      if (gone.length) s += " · " + gone.map((x) => spentSay(x, w.model)).join(" · ");
      if (!resting && !w.unlisted && w.known && !w.free) {
        const soon = usedRenews(f), renew = soon > n ? t("renews in {d}", { d: dur(soon - n) }) : "";
        if (renew && !s.includes(renew)) s += " · " + renew;
      }
      setText(row.st, s);
      // the intent and a session's title are the user's own words, of any
      // length: cut short on the row (routing.css), read whole over it
      const full = out && s === t("Sign-in required") ? t("Signed out — choose Sign in again on this account under Providers") : said && s.includes(said) ? s : resting && !w.unlisted ? restTip(rest) : row.st.dataset.cut ? s : "";
      if (row.st.title !== full) { if (full) row.st.title = full; else row.st.removeAttribute("title"); } // an empty title would hide the row's own
      // what it did for the request, the session's title in a span of its
      // own, the line cut short (routing.css .pick); empty, it is not shown
      const line = p + (named ? " · " : "");
      if (row.pick.textContent !== line + named) {
        const had = !!row.pick.firstChild;
        if (named) row.pick.replaceChildren(line, el("span", "ses", named)); else row.pick.textContent = p;
        lineMoved(row.li, had, !!row.pick.firstChild);
      }
      const pfull = said && p.includes(said) || named ? line + named : "";
      if (row.pick.title !== pfull) { if (pfull) row.pick.title = pfull; else row.pick.removeAttribute("title"); }
      // an account's windows each, with when they reset, in its tooltip
      // (#1835), as the windows line under the bar says them. Live only, as
      // the list's are (winsOf).
      const tip = [w.id, ...(day ? [] : [...winsOf(w, card), cardError(w), ...far.map((x) => x.title || x.tip || x.text)].filter(Boolean))].join("\n");
      if (row.li.title !== tip) row.li.title = tip;
      // every window the account has, each with what it has left (or used,
      // as the Usage page's setting says) and when it starts again, in the
      // seat itself, not only on hover (YujunT46308 on X: a bar alone isn't
      // what they read the Usage page for). The one the row's status already
      // says is not told twice; a wallet's balance is its status; an account
      // not read says so there, not here. Live only, as winsOf.
      // The window its figure is of (figure: the plan's, or the one routing
      // went by) is that one, by name or as the card's only window: chen
      // on Discord, a month said on both lines of one card
      // Which windows are left out goes by the row's own words, not by what
      // a request has it say in their place: with a failure said there, the
      // figure's window came onto this line and went again, request by
      // request, and the card grew and shrank (unscientific-9 on Discord)
      const all = day || w.balance != null ? [] : winParts(w, card, w.model);
      const fig = figure || (mine && w.known ? v : null);
      const told = fig && (fig.usedWindow || (all.length === 1 ? all[0].x.name : ""));
      const lead = mine && !out && !w.known && w.kind === "account" && !day;
      const wp = all.slice(lead ? 1 : 0).filter((pt) => !gone.some((x) => x.name === pt.x.name) && pt.x.name !== told);
      const sig = wp.map((p) => p.k + "\u0000" + p.v + "\u0000" + p.r).join("\u0001");
      if (row.wn.dataset.sig !== sig) {
        row.wn.dataset.sig = sig;
        row.wn.replaceChildren(...wp.map((p) => {
          const e = el("span", "", "");
          e.append(el("span", "k", p.k), " ", ...(quotaNoShare(p.x) ? [] : [winBar(p.x), " "]), el("b", "", p.v), ...(p.r ? [" ", el("span", "r", p.r)] : []));
          e.title = p.tip;
          return e;
        }));
      }
      // each window's tick where its time has got to, moved in place
      for (const [i, e] of [...row.wn.children].entries()) { const b = e.querySelector(":scope > .wb"); if (b) paceAt(b, wp[i]?.x, 0.5); }
      // one held at the usage cap set on it keeps its bar, of what its
      // plan has left (v), its words saying it is held (chen on Discord:
      // at 90% the bar went, with 8.4% of the credits still there). One
      // with nothing left, its wallet at 0 or its card's balance alone
      // and that at 0 (quotaAtZero: a Command Code account on no plan, out
      // of credit), has an empty bar, not none, so its fold's rows still
      // read alike (chen on Discord)
      // One signed out, or held as what it has left can't be read
      // (Unread), has an empty track: not known, so neither full nor used
      // (chen on Discord: a Raccoon account refused at its token's
      // refresh had a full bar, its used 0 read as all of it left)
      const blank = out || !day && !!w.unread && !card;
      const empty = !day && !w.free && (w.balance != null ? !(w.balance > 0) : !w.known && !card && !!cardBalance(w) && !!globalThis.quotaAtZero?.(cardFor(w)));
      const cardBar = !day && !w.free && !w.unlisted && w.kind === "account" && w.balance == null && !!card && !!barWindow(familyWindows(stopping(card).windows) || []);
      const bar = blank || empty || (w.known || cardBar || (w.capped > 0 && w.used != null)) && !w.free && w.balance == null;
      row.li.classList.toggle("nobar", !bar);
      row.bi.style.width = !bar || blank ? "0" : empty ? fill({ used: 100 }) : fill(v);
      // and the tick of how much of its window's time has gone by: the
      // window its bar is (planSeat), of its card, as the Providers page
      // marks it (LongC24 on Discord)
      const cws = bar && !blank && !empty && card ? familyWindows(stopping(card).windows) || [] : [];
      paceAt(row.bi.parentNode, v.usedWindow ? cws.find((x) => x.name === v.usedWindow) : cws.length === 1 ? cws[0] : null, 0.1);
      // on: the row answers or answered the request shown; flying: a
      // request is with it now. Only that moves (the dot's pulse, the
      // wire's flow): an answer that is over stays lit, still, or a
      // finished request reads as one still being called (#2386)
      const flying = !resting && (trying.has(id) || onWire.has(id));
      const on = flying || (!resting && answered.has(id));
      lightRow(row.li, row.wire, on, flying);
      // quiet: the reply is still out but no content came for liveQuietMs;
      // the dot stops pulsing, as it has not failed
      const quiet = flying && (active || r).id === cur.id && !cur.done && cur.contentAt && Date.now() - cur.contentAt >= liveQuietMs;
      row.li.classList.toggle("quiet", !!quiet);
      row.li.classList.toggle("low", !!(tiered(w) && w.known && group(w) !== "fine"));
      row.li.classList.toggle("rest", !!resting || gave.has(id));
      row.li.classList.toggle("left", !!w.unlisted || !!w.window);
      // in the colour of the agent whose request is on it: the one it
      // answers now, the one whose magpie is at it, else the request it
      // answered, and none once it is off, so a row kept from before
      // never shows the last agent's colour (Pkh on Discord)
      const by = trying.has(id) ? srcOf(trying.get(id)) : onWire.get(id) ?? srcOf(r);
      if (on) row.wire.style.setProperty("--agent", hueOf(by)); else row.wire.style.removeProperty("--agent");
      row.wire.classList.toggle("rest", !!resting || !!w.unlisted || !!w.window);
    }
    // a fold tells of its keys together: what they have left (sum), then
    // how many are there to route to and how many rest, and the one
    // answering or that answered, by name, with what it did. A fold of
    // accounts is a row as one account's is (chen on Discord): its figure
    // as its status, its other windows and the counts on the line under
    // its bar, and what the one picked did on a line under that, shown
    // while folded (open, that one's own row says it). A group in the
    // group heading them (no lines of its own) says it all in one.
    const together = (f, ms, sum) => {
      const has = (m, c) => m.li.classList.contains(c);
      const on = ms.find((m) => has(m, "now")) || ms.find((m) => has(m, "on")), resting = ms.filter((m) => has(m, "rest")).length;
      const held = ms.filter((m) => !has(m, "rest") && has(m, "left")).length; // at a cap, or used up (#2129)
      const counts = [];
      // a fold's head says how many it has: "4 available" beside "4
      // accounts" says it again, so it counts them only when some can't
      // take requests
      if (resting + held < ms.length && (!f.wn || resting + held)) counts.push(t("{n} available", { n: ms.length - resting - held }));
      if (resting) counts.push(t("{n} resting", { n: resting }));
      if (held) counts.push(t("{n} held", { n: held }));
      const did = on ? on.pick?.textContent || (f.wn ? "" : on.st.textContent) : "";
      const picked = on ? (did ? `${f.w ? whoOnly(on.w) : who(on.w)}: ${did}` : f.w ? whoOnly(on.w) : who(on.w)) : "";
      if (f.wn) {
        setText(f.st, sum ? sum.head : counts.join(" · "));
        const ws = sum ? [...sum.wins, ...counts.map((c) => ({ k: "", v: "", r: c }))] : [];
        const sig = ws.map((p) => p.k + "\u0000" + p.v + "\u0000" + p.r).join("\u0001");
        if (f.wn.dataset.sig !== sig) {
          f.wn.dataset.sig = sig;
          f.wn.replaceChildren(...ws.map((p) => {
            const e = el("span", "", "");
            if (p.k) e.append(el("span", "k", p.k), " ", ...(p.x && !quotaNoShare(p.x) ? [winBar(p.x), " "] : []), el("b", "", p.v), ...(p.r ? [" ", el("span", "r", p.r)] : []));
            else e.append(p.r);
            if (p.tip) e.title = p.tip;
            return e;
          }));
        }
        const had = !!f.pick.firstChild;
        setText(f.pick, f.open ? "" : picked);
        lineMoved(f.li, had, !!f.pick.firstChild, f.open);
        // a title or an intent the row cut short is read whole over the fold too
        const ptip = !f.open && on?.pick?.title ? f.pick.textContent : "";
        if (f.pick.title !== ptip) { if (ptip) f.pick.title = ptip; else f.pick.removeAttribute("title"); }
        const tip = sum?.tip || (f.st.dataset.cut ? f.st.textContent : "");
        if (f.st.title !== tip) { if (tip) f.st.title = tip; else f.st.removeAttribute("title"); }
      } else {
        setText(f.st, [picked, ...counts].filter(Boolean).join(" · "));
        const tip = on?.pick?.title || on?.st.title || f.st.dataset.cut ? f.st.textContent : "";
        if (f.st.title !== tip) { if (tip) f.st.title = tip; else f.st.removeAttribute("title"); }
      }
      lightRow(f.li, f.wire, !!on, ms.some((m) => has(m, "now")));
      tint(f.wire, on?.wire);
      return !!ms.length && resting + held === ms.length;
    };
    for (const f of folds.values()) {
      const ms = (f.ids || []).map((id) => rows.get(id)).filter(Boolean);
      setText(f.n, t(f.w.kind === "account" ? "{n} accounts" : "{n} keys", { n: ms.length }));
      // folded, a fold of accounts on one plan says what they have left
      // together, and its bar shows it (chen2652 on Discord); open, each
      // account's own row does, and the fold says nothing of it
      const sum = f.w.kind === "account" && !f.open && !day ? foldQuota(ms, f.w.model) : null;
      f.li.classList.toggle("nobar", !sum?.bar);
      const fill = sum?.bar ? quotaFill(sum.bar) + "%" : "0";
      if (f.bi.style.width !== fill) f.bi.style.width = fill;
      const all = together(f, ms, sum);
      f.li.classList.toggle("rest", all);
      f.wire.classList.toggle("rest", all);
    }
    // a group in the group lights while one it routes to answers; folded,
    // it tells of them together, as a fold does
    for (const s of subs.values()) {
      const ms = [...rows.values()].filter((row) => row.up === s.key || row.up?.startsWith(s.key + ">"));
      if (!s.open) {
        setText(s.n, t(ms.length === 1 ? "one on" : "{n} on", { n: ms.length }));
        const all = together(s, ms);
        s.li.classList.toggle("rest", all);
        continue;
      }
      setText(s.n, "");
      setText(s.st, "");
      s.li.classList.remove("rest");
      const lit = ms.find((row) => row.li.classList.contains("now")) || ms.find((row) => row.li.classList.contains("on"));
      lightRow(s.li, s.wire, !!lit, ms.some((row) => row.li.classList.contains("now")));
      tint(s.wire, lit?.wire);
    }
    for (const [id, a] of agents) a.wire.classList.toggle("live", busy.has(id));
    // a line come to a card holding no room for it while requests are
    // under way: every card takes a line's room with it, at once. Held
    // card by card, each card the requests reached first grew under the
    // reader, and with 20 accounts and a few requests at once the list
    // grew by a line, then another, and gave them all back in the next
    // pause: the cards slid up and down all the time (unscientific-9 on
    // Discord: the page jumps up and down). One request at a time, the
    // others keep no empty line (chen, routing-card-rows). Past VIRT_AT
    // the rows out of sight are measured by those without a line (usual),
    // so there it stays card by card.
    answering = trying.size;
    if (lineCame && answering && !win) {
      for (const li of list.children) {
        if (li.classList.contains("hold") || li.classList.contains("rt-fold") && li.classList.contains("open")) continue;
        const p = li.lastElementChild;
        if (!p?.classList.contains("pick") || p.firstChild) continue;
        li.classList.add("hold");
        grew.push(li);
        lineGone = true;
      }
    }
    if (grew.length) nudge(grew);
    if (lineGone) { clearTimeout(unholdT); unholdT = setTimeout(unhold, HOLD); }
    flowSoon();
    if (tallSoon) measureTall();
    if (!listHold.f) listHold.f = requestAnimationFrame(holdList);
  }
  // holdList keeps the accounts' list, live, as tall as it was at its
  // tallest in the last minute, the cards at its top. The list has a
  // section for each route the agents on the stage last asked (staged), and
  // with several providers and models in use, about five requests at once,
  // the routes come and go with the requests: each time one went, the list
  // shrank by its fold and its cards, and the agents, magpie and the
  // requests under the stage went up with it, then down again with the
  // next, 100 to 400px a few times a minute (unscientific-9 on Discord,
  // Windows, 3-4 providers and 20+ accounts: the page jumps up and down).
  // The tallest is kept as long as the head's line is (holdMode, MODE_HELD)
  // and let go when it lapses, or sooner once the routes on the stage
  // have stayed the same for ROOM_QUIET: a conversation that ended took
  // its route away, and nothing came in its place (Kevin8 on Discord: the
  // page stayed stretched with blank room under the list until another
  // page and back). Routes coming and going with the requests keep it.
  // The room left then slides shut (letRoomGo); a fold the reader opens or shuts (keepOpen)
  // lets it go at once, so what they shut gives its room back. Read as
  // rebuild puts the rows in, where they are read anyway (read in the next
  // frame instead, WebKit painted the list shrunk for a frame first), and
  // in the frame after a render, whose lines change the cards' heights
  function holdList() {
    clearTimeout(listHold.t);
    listHold.f = 0;
    if (!list.isConnected || !list.offsetParent) return;
    if (!cur || rp || day || win || !storyW) {
      if (list.style.minHeight) list.style.minHeight = "";
      listHold.hs = [];
      return;
    }
    const key = JSON.stringify([storyW, document.documentElement.lang, openTo]);
    if (key !== listHold.key) { listHold.key = key; listHold.hs = []; }
    const last = list.lastElementChild, own = last ? last.offsetTop + last.offsetHeight : 0;
    const at = performance.now();
    // the routes on the stage, and since when they are these
    const ways = [...subs.keys()].sort().join("\u0000");
    if (ways !== listHold.ways) { listHold.ways = ways; listHold.wayAt = at; }
    const quiet = at - listHold.wayAt >= ROOM_QUIET;
    // the heights still held, tallest first: one as tall or less than the
    // one now is let go after it, so it need not be kept
    const hs = listHold.hs = quiet ? [] : listHold.hs.filter((h) => h[0] > own && at - h[1] < MODE_HELD);
    hs.push([own, at]);
    const min = hs[0][0] > own + .5 ? hs[0][0] + "px" : "";
    if (quiet && parseFloat(list.style.minHeight) > own + .5) letRoomGo(own);
    else if (list.style.minHeight !== min && !listHold.go) list.style.minHeight = min;
    // let go when it lapses or the routes stay, even if nothing is drawn
    // until then
    if (min) listHold.t = setTimeout(holdList, Math.min(hs[0][1] + MODE_HELD, listHold.wayAt + ROOM_QUIET) - at + 50);
  }
  const ROOM_QUIET = 8e3;
  // letRoomGo: the list's held room slides shut to the list as it is,
  // ease-out, then is left to the list; at once with reduced motion
  function letRoomGo(own) {
    clearTimeout(listHold.go);
    listHold.go = 0;
    if (matchMedia("(prefers-reduced-motion: reduce)").matches) { list.style.minHeight = ""; return; }
    list.style.transition = "min-height .24s cubic-bezier(.23, 1, .32, 1)";
    list.style.minHeight = own + "px";
    listHold.go = setTimeout(() => {
      listHold.go = 0;
      list.style.transition = "";
      list.style.minHeight = "";
    }, 260);
  }
  // the room held for lines gone, given back together once no line has
  // moved for HOLD ms and no request is under way: one slide when the
  // requests stop, none while they come. A pause between an agent's
  // requests, others still answering, gave it back and the next request
  // took it again (unscientific-9)
  const HOLD = 1500;
  let unholdT = 0, answering = 0;
  function unhold() {
    if (answering) { unholdT = setTimeout(unhold, HOLD); return; }
    const back = [];
    for (const li of list.querySelectorAll(":scope > li.hold")) {
      li.classList.remove("hold");
      if (!li.querySelector(":scope > .pick")?.firstChild) back.push(li);
    }
    if (back.length) nudge(back);
  }
  // nudge: a card whose last request's line came or went (render) is a
  // line taller or shorter at once, and each card under it slides from
  // where it was to where it is now, by transform alone (li.nudge,
  // routing.css), as rebuild's rows slide: the wires follow by slid(), and
  // nothing is laid out again each frame. Only a card that had no line and
  // has one, or the other way round, is measured; a new request to a card
  // already saying something changes its words, not its size
  function nudge(changed) {
    const was = changed.filter((li) => li.isConnected && laidHs.has(li)).map((li) => [li, laidHs.get(li).h]);
    if (!was.length || still() || !shown()) { layout(); return; }
    const by = new Map();
    for (const [li, h] of was) {
      const d = li.getBoundingClientRect().height - h; // laid out once, here
      if (Math.abs(d) >= 0.5) by.set(li, d);
    }
    if (!by.size) { layout(); return; }
    let off = 0;
    const go = [];
    for (const li of list.children) {
      if (off && !li.classList.contains("rt-gap")) {
        const s = slides.get(li), dy = -off + (s ? slid(s) : 0);
        li.classList.add("nudge");
        li.style.transition = "none";
        li.style.transform = `translateY(${dy}px)`;
        go.push([li, dy]);
      }
      off += by.get(li) || 0;
    }
    if (!go.length) { layout(); return; }
    void list.offsetWidth;
    for (const [li] of go) { li.style.transition = ""; li.style.transform = ""; }
    for (const [li, dy] of go) {
      const a = li.getAnimations().find((x) => x.transitionProperty === "transform");
      if (!a) { slides.delete(li); li.classList.remove("nudge"); continue; }
      const s = { a, dy };
      slides.set(li, s);
      const end = () => { if (slides.get(li) === s) { slides.delete(li); li.classList.remove("nudge"); } };
      a.addEventListener("finish", end);
      a.addEventListener("cancel", end);
    }
    layout();
    kick();
  }

  // ---------- the log: how one request was routed ----------

  // the log is drawn again only when what it says changes: it is asked to
  // on every trace update (#308)
  let logR = null, headKey = "", stepsKey = "", stepsFor = "";
  let bodiesFor = 0, bodiesKey = ""; // the request opened to its bodies (renderBodies)
  function renderLog() {
    const r = logR = pinned || cur;
    log.hidden = !r;
    if (!r) return;
    const on = () => listed().filter((x) => x.id >= logR.id);
    const head = JSON.stringify([document.documentElement.lang, !!rp, pinned?.id, r.id, r.time, r.done, !!pinned && on().length > 1, bodiesFor === r.id, r.masked?.key, r.masked?.n]);
    if (headKey !== head) {
      headKey = head;
      logHead.replaceChildren(
        el("span", "", rp ? t("How the request at {time} was routed", { time: clock(r.time) })
          : pinned ? t("How the request at {time} was routed", { time: clock(r.time) }) : t("How the last request was routed")));
      // what masking kept from the vendor, its record a click away
      if ((r.masked?.n || r.masked?.warned || r.masked?.unread) && !rp) logHead.append(maskedBadge(r.masked));
      logHead.append(el("span", "grow"));
      if (!rp && r.done) {
        const usage = el("button", "text", t("View usage"));
        usage.dataset.feature = "usage"; // it opens on the Usage page
        usage.onclick = () => window.openUsageRoute(logR);
        const open = bodiesFor === r.id;
        const wire = el("button", "text rt-bodies-b", t(open ? "Hide request and response" : "Request and response"));
        wire.setAttribute("aria-expanded", String(open));
        wire.onclick = () => { bodiesFor = bodiesFor === logR.id ? 0 : logR.id; renderLog(); };
        logHead.append(wire, usage);
        const again = el("button", "text", t("Replay"));
        again.onclick = () => replay([logR], pinned);
        logHead.append(again);
        // and on from it: the requests listed after it, as they came
        if (pinned && on().length > 1) {
          const from = el("button", "text", t("Replay from here"));
          from.onclick = () => replay(on(), pinned);
          logHead.append(from);
        }
      }
      if (pinned && !rp) {
        const live = el("button", "text", t("Back to live"));
        live.onclick = () => { if (day) lookAt(""); else { pinned = null; followListed(); } };
        logHead.append(live);
      }
    }
    renderSteps(r);
    holdStory();
    renderBodies(r);
    renderCtx(r);
    renderCtxSessions();
  }
  // A request's request and response (Fate on Discord: a request on this
  // page, a Codex prediction say, couldn't be opened to what was sent and
  // what came back). The gateway's recent calls keep the last 40 calls'
  // bodies, cut at 256 KB and in memory only, read when asked as the
  // Gateway page's are (#1521); once they have let the request go, the
  // request archive's copy, when it was on. Nothing more is recorded for
  // it: without the archive an older request says how to keep them.
  const bodiesGot = new Map(); // route id → { busy } | its bodies | { gone } | { error }
  // Show request content as the bodies were read (llxth1 on X): switched
  // in Settings › Privacy & Security, the bodies read before go; null, read before
  // the settings were, which go once they are (it was on in gateway mode)
  let hidRead = prefs ? !!prefs.requestTextHidden : null;
  const wireOpen = new Set(); // route ids whose HTTP headers are open
  async function loadBodies(id) {
    const pending = { busy: true };
    bodiesGot.set(id, pending);
    let got;
    try {
      const res = await fetch("api/gateway/call?route=" + encodeURIComponent(id), { cache: "no-store" });
      if (res.status === 404) got = { gone: true };
      else if (!res.ok) got = { error: (await res.json().catch(() => null))?.error || res.statusText || String(res.status) };
      else got = await res.json();
    } catch (e) {
      got = { error: e.message };
    }
    if (bodiesGot.get(id) !== pending) return;
    bodiesGot.set(id, got);
    bodiesKey = "";
    if (logR) renderBodies(logR);
  }
  function renderBodies(r) {
    const open = !rp && r.done && bodiesFor === r.id;
    bodies.hidden = !open;
    if (!open) {
      if (bodiesKey) { bodiesKey = ""; bodies.replaceChildren(); }
      return;
    }
    if (prefs && !!prefs.requestTextHidden !== hidRead) { hidRead = !!prefs.requestTextHidden; bodiesGot.clear(); bodiesKey = ""; }
    if (!bodiesGot.has(r.id)) loadBodies(r.id);
    const got = bodiesGot.get(r.id);
    const key = JSON.stringify([document.documentElement.lang, r.id, r.archive || "", !!providers?.gateway?.archive?.on, got.busy ? "busy" : got.gone ? "gone" : got.error ? "error" : got.hidden ? "hidden" : "in", wireOpen.has(r.id)]);
    if (key === bodiesKey) return;
    bodiesKey = key;
    if (got.busy) { bodies.replaceChildren(el("div", "none", t("Fetching…"))); return; }
    if (got.error) {
      const again = el("button", "text", t("Try again"));
      again.onclick = () => { bodiesGot.delete(r.id); bodiesKey = ""; renderBodies(logR); };
      bodies.replaceChildren(el("div", "call-archive-err", t(got.error)), again);
      return;
    }
    if (got.gone) {
      if (r.archive) {
        const draw = () => { if (bodiesFor === r.id) bodies.replaceChildren(archivePanel(r.archive, "rt|" + r.id, draw)); };
        draw();
        return;
      }
      // with the archive on, the request is one it didn't keep (made while
      // it was off, or not saved): saying to turn it on read as if it were
      // off (wangb on Discord). In gateway mode the requests are other
      // people's, and nothing asks to keep more of them (TuChuan9527 on X)
      bodies.replaceChildren(el("p", "rt-bodies-gone", providers?.gateway?.archive?.on
        ? t("magpie keeps the request and response of only the last 40 requests, until it quits. Request archive is on, but this request isn't in it: it was made while the archive was off, or it couldn't be saved.")
        : gatewayMode ? t("magpie keeps the request and response of only the last 40 requests, until it quits.")
          : t("magpie keeps the request and response of only the last 40 requests, until it quits. To keep every request's, turn on Request archive at the top of Usage › Requests.")));
      return;
    }
    // Show request content off (llxth1 on X): no bodies, the headers kept
    if (got.hidden) bodies.replaceChildren(hiddenContentNote());
    else {
      const grid = el("div", "call-details");
      grid.append(
        callBodyPanel("Request Body", got.requestBody, got.requestTruncated, undefined, "rt|" + r.id + "|req"),
        callBodyPanel("Response Body", got.responseBody, got.responseTruncated, "rt|" + r.id),
      );
      bodies.replaceChildren(grid);
    }
    // the headers both ways, folded (wireHeadersView, usage/page.js)
    if (got.headers) bodies.append(wireHeadersView(got.headers, wireOpen.has(r.id), () => {
      if (wireOpen.has(r.id)) wireOpen.delete(r.id); else wireOpen.add(r.id);
      bodiesKey = "";
      renderBodies(logR);
    }));
  }
  // holdStory keeps the story of the live request, its head and its lines,
  // as tall as the tallest of the last few requests told, at this
  // width: a request under way is told in fewer lines than one answered
  // ("is answering…", then "answered in 4.0 s…" over two lines at a
  // phone's width), and its head gets View usage and Replay, taller than
  // the words, once it is done. So each new request moved the context
  // window under it up and back down (dumplings on Discord: the card
  // jittered on every request). Only the last STORY_HELD told count: one
  // told in many lines (a request handed on from member to member) no
  // longer holds the box that tall for good, and it shrinks back once
  // that many shorter ones have come after it (夜松云 on Discord: the box
  // grew and never shrank back). Each request told counts, answered or
  // under way, at the height it has now: on a busy gateway a request is
  // answered as the next starts, the two come in one trace, and the
  // newest is always under way, so counting only those told answered
  // held the long one for good (shensmart on Discord, a remote magpie in
  // a local browser: the room grew with use). A request picked, a replay
  // or a past day is drawn at its own height. A change of width measures it again at
  // once, as it is then (the list coming in under it can take a
  // scrollbar's width off it before the first live request)
  const STORY_HELD = 3;
  let storyHold = { key: "", told: new Map() }, storyDrawn = "", storyW = 0;
  listHold.on = true;
  function holdStory() {
    const follow = !pinned && !rp && !day;
    // the width as the observer below last found it: read here, it laid
    // the whole page out again on each of the story's ten draws a second,
    // half of what the story took with two folds open in WebKit (#3164)
    const w = storyW;
    const key = JSON.stringify([follow, w, document.documentElement.lang]);
    if (key === storyHold.key && storyDrawn === headKey + stepsKey) return;
    if (key !== storyHold.key) storyHold = { key, told: new Map() };
    storyDrawn = headKey + stepsKey;
    [logHead, steps].forEach((e) => { e.style.minHeight = ""; });
    if (!follow || !w || !logR) return;
    const hs = [logHead, steps].map((e) => e.getBoundingClientRect().height);
    // a request's own height as told now, kept by its id: the last few only
    storyHold.told.set(logR.id, hs);
    const ids = [...storyHold.told.keys()].sort((x, y) => y - x);
    for (const id of ids.slice(STORY_HELD)) storyHold.told.delete(id);
    [logHead, steps].forEach((e, i) => {
      const held = Math.max(0, ...[...storyHold.told.values()].map((h) => h[i]));
      if (held > hs[i]) e.style.minHeight = held + "px";
    });
  }
  // grown since it was measured (a font come in): measured again as it is
  // and the head's line told again, so it is held from the first width
  // on, not from the second's next telling (a pick before it isn't held).
  // On the next frame: holdStory sets the story's min-height, which in its
  // own ResizeObserver WebKit reports as a loop (as #5586; a Smart header
  // wrapping to more lines at 420px, #5639)
  let storySeen = 0;
  new ResizeObserver(() => {
    if (storySeen) return;
    storySeen = requestAnimationFrame(() => { storySeen = 0; storyW = steps.clientWidth; storyDrawn = ""; holdStory(); if (headOf) header(...headOf); });
  }).observe(steps);
  // renderCtx draws the request's context window under its story, with
  // its session's prompts request by request; drawn again only when what
  // it shows changes. Live, the next request is patched into the card
  // that is there, so only what changed changes and nothing under it moves
  // (Zhenzhen on Discord: each new request flashed the whole card, and its
  // grid went and came back); a request the reader picks comes in afresh,
  // its cells one after another
  //
  // ctxFor is a request opened to see its context window (the Usage
  // page's Context tab): its card shows unfolded, it alone, whatever the
  // reader keeps folded
  let ctxKey = "", ctxShown = 0, ctxTab = "all", ctxFor = 0;
  function renderCtx(r) {
    if (!r.prompt || !window.ctxCard) {
      // a live request whose prompt the gateway is still reading keeps
      // the card in its place until it has it, rather than the card
      // going and coming back a moment later
      if (!r.prompt && !r.done && !pinned && ctxBox.firstElementChild?.ctxUpdate) return;
      if (ctxKey) { ctxKey = ""; ctxBox.replaceChildren(); }
      return;
    }
    const sk = sessionKey(r);
    // the session's requests, as the session's line draws them (the Usage
    // page's Context tab, contextOfRecs): the conversation's turns alone —
    // a subagent's prompt is its own conversation's, so its line is drawn
    // under its own sub, and in a session whose turns carry tools a
    // tool-less call is the agent's side call under its session id (a
    // classifier, a title), whose tokens cannot stand for the
    // conversation's — not a swing in it (#5561: a lead at 96K–108K read
    // as swings to 298K and back)
    const inSession = (x) => x.prompt && x.agent === r.agent && !x.kind && (sk ? sessionKey(x) === sk : r.conv && x.conv === r.conv);
    const withTools = (x) => (x.prompt?.parts || []).some((p) => p.kind === "tools" && p.tokens > 0);
    const sessionReqs = listed().filter(inSession);
    const tooled = sessionReqs.some((x) => !x.sub && withTools(x));
    const same = (x) => (x.sub || "") === (r.sub || "") && (!tooled || withTools(x));
    const series = (sk || r.conv) && !r.kind ? sessionReqs.filter(same).sort((a, b) => a.id - b.id)
      .map((x) => ({ id: x.id, tokens: x.prompt.tokens, time: x.time })) : null;
    // the request itself joins its line while the line is its to be on; a
    // side call in a tool-carrying session reads its session's line without
    // a point of its own, as Usage's Context tab draws it
    if (series && !series.some((x) => x.id === r.id) && (!tooled || withTools(r))) series.push({ id: r.id, tokens: r.prompt.tokens, time: r.time });
    if (ctxFor && ctxFor !== r.id) ctxFor = 0;
    // the session by its name where it has one (tjhhhh), else its id
    const named = sessionName(r), sess = named || groupSession(r) || r.conv || "";
    const cut = named ? 28 : 14;
    const key = JSON.stringify([document.documentElement.lang, ctxFor, r.id, r.done, r.prompt.tokens, r.prompt.counted, r.prompt.window, r.usage?.length, series?.map((x) => x.id + ":" + x.tokens).join(), sess]);
    if (key === ctxKey) return;
    ctxKey = key;
    const still = ctxShown === r.id;
    ctxShown = r.id;
    const card = ctxBox.firstElementChild;
    const draw = card?.ctxUpdate && (still || !pinned) ? card.ctxUpdate : (r, o) => ctxBox.replaceChildren(window.ctxCard(r, o));
    // the session's last answered request before this one, with usage:
    // its cache stands for a request under way's till that one is read
    const prev = !r.done && series ? sessionReqs.filter((x) => same(x) && x.done && x.id < r.id && x.usage?.length).sort((a, b) => b.id - a.id)[0] : null;
    draw(r, {
      still, series, tab: ctxTab, place: "routing", foldable: true,
      session: sk || r.conv || series?.[0]?.id, prev,
      open: ctxFor === r.id, onFold: () => { ctxFor = 0; },
      onTab: (id) => { ctxTab = id; },
      crumbs: [agentName(r.agent), sess && (sess.length > cut ? sess.slice(0, cut - 2) + "…" : sess), "#" + r.id],
      onPoint: (pt) => {
        const x = routes.get(pt.id) || listed().find((y) => y.id === pt.id);
        if (x) pick(x);
      },
    });
  }
  // renderCtxSessions: each session sending now, its own small block with
  // its newest context reading, named as its agent named it (tjhhhh on
  // Discord: with several sessions through magpie at once the card went
  // from one's context to the other's, and which was which couldn't be
  // told). A reading is kept by the session the request is of, as the
  // card's own line of prompts is (renderCtx's same). A session is live
  // while it has a request under way or one within CTX_LIVE of the newest
  // request; the newest session comes first and each keeps its place while
  // the sessions take turns, as a block that moved on every request would
  // be the card's jumping again. One session alone is the card's own: none
  // are shown then, nor for a past day or a replay. A block clicked tells
  // of that session's newest request.
  const CTX_LIVE = 15 * 60e3, CTX_SESS_MAX = 6;
  const ctxSessBlocks = new Map(); // session → { b, name, sub, bar }
  const ctxSessionOf = (r) => !r.prompt || r.kind ? "" : sessionKey(r) || (r.conv ? JSON.stringify([r.agent || "other", "conv", r.conv]) : "");
  function renderCtxSessions() {
    const rs = day || rp ? [] : listed();
    const at = Math.max(0, ...rs.map((r) => Date.parse(r.time) || 0));
    const sessions = new Map(); // session → { last, first, rows }, rs newest first
    for (const r of rs) {
      const k = ctxSessionOf(r);
      if (!k) continue;
      const g = sessions.get(k);
      if (g) { g.first = r; g.rows.push(r); } else sessions.set(k, { key: k, last: r, first: r, rows: [r] });
    }
    const live = [...sessions.values()]
      .filter((g) => g.rows.some((r) => !r.done) || at - (Date.parse(g.last.time) || 0) <= CTX_LIVE)
      .sort((a, b) => b.first.id - a.first.id).slice(0, CTX_SESS_MAX);
    const showing = live.length > 1 && !!window.ctxStack;
    ctxSess.hidden = !showing;
    if (!showing) { if (ctxSess.firstChild) { ctxSess.replaceChildren(); ctxSessBlocks.clear(); } return; }
    setAttr(ctxSess, "aria-label", t("Each session's context window"));
    const on = logR && ctxSessionOf(logR);
    const els = live.map((g) => {
      let x = ctxSessBlocks.get(g.key);
      if (!x) {
        const b = el("button", "rt-ctx-s"), name = el("span", "nm"), sub = el("span", "sub");
        b.type = "button";
        b.append(name, sub);
        x = { b, name, sub, bar: null };
        ctxSessBlocks.set(g.key, x);
      }
      // the session's own reading, its newest turn of the conversation —
      // a subagent's prompt is its own conversation's, and a tool-less
      // call in a session whose turns carry tools is the agent's side
      // call — not whatever asked last (#5561: a subagent's 298K read as
      // the session's)
      const withTools = (x) => (x.prompt?.parts || []).some((p) => p.kind === "tools" && p.tokens > 0);
      const r = g.rows.find((x) => !x.sub && (!g.rows.some((y) => !y.sub && withTools(y)) || withTools(x))) || g.last, p = r.prompt, w = p.window || 0;
      const folder = g.rows.find((y) => y.folder)?.folder || "";
      const title = g.rows.map(sessionName).find(Boolean) || "";
      const id = groupSession(r) || r.conv || "";
      setText(x.name, title || (folder ? lastLevel(folder) : "") || id.slice(0, 8) || agentName(r.agent));
      setText(x.sub, agentName(r.agent) + " · " + window.ctxFmt(p.tokens) + (w ? " / " + window.ctxFmt(w) + " · " + Math.round(p.tokens / w * 100) + "%" : ""));
      const bar = window.ctxStack(p);
      if (!x.bar) { x.bar = bar; x.b.append(bar); }
      else {
        setAttr(x.bar, "aria-label", bar.getAttribute("aria-label"));
        [...bar.children].forEach((i, n) => { const o = x.bar.children[n]; if (o && o.style.width !== i.style.width) o.style.width = i.style.width; });
      }
      setAttr(x.b, "title", [title, folder && t("Folder") + ": " + folder, id && t("Session id") + ": " + id, t("Show this session's newest request")].filter(Boolean).join("\n"));
      setAttr(x.b, "aria-pressed", String(g.key === on));
      x.b.onclick = () => { const n = listed().find((y) => ctxSessionOf(y) === g.key); if (n) pick(n); };
      return x.b;
    });
    for (const k of [...ctxSessBlocks.keys()]) if (!live.some((g) => g.key === k)) ctxSessBlocks.delete(k);
    if (els.length !== ctxSess.children.length || els.some((e, i) => ctxSess.children[i] !== e)) ctxSess.replaceChildren(...els);
  }
  // logoed puts the provider's logo before the first account, key or
  // provider a line of the story names, so who it is about reads at a
  // glance (the owner: 这里在前面显示对应的 provider 图标会不会更直观一点)
  const logoOf = (w) => w.icon || w.preset || "generic";
  // A line names an order member, one skipped before it was tried (r.left,
  // #3953: a skipped OpenCode Zen Free's line had no logo, or another
  // member's), or both. Where two share the name at the same place (a key
  // called "API key" on two providers), the member the line is about wins,
  // then an order member over a skipped one. A line naming two that share
  // the name (two accounts of one nickname on two providers: "A and A
  // renew…", #5646) gives each further time it says that name the next
  // of them, each with its own logo, so it doesn't read as one.
  function logoed(s, r, about) {
    const word = /[A-Za-z0-9_]/;
    const apart = (i, n) => !word.test(s[i - 1] || "") && !word.test(s[i + n.length] || "");
    const members = [...new Set([about, ...r.order, ...(r.left || [])].filter(Boolean))];
    let hit = null;
    for (const w of members) {
      for (const n of new Set([who(w), w.name].filter(Boolean))) {
        for (let i = s.indexOf(n); i >= 0; i = s.indexOf(n, i + 1)) {
          if (!apart(i, n)) continue;
          if (!hit || i < hit.i || (i === hit.i && n.length > hit.n.length)) hit = { i, n, w };
          break;
        }
      }
    }
    if (!hit) return [s];
    const hits = [hit], seen = new Set([hit.w.id]);
    const alike = members.filter((w) => !seen.has(w.id) && who(w) === hit.n && (seen.add(w.id), true));
    for (let i = s.indexOf(hit.n, hit.i + hit.n.length); i >= 0 && alike.length; i = s.indexOf(hit.n, i + hit.n.length)) {
      if (apart(i, hit.n)) hits.push({ i, n: hit.n, w: alike.shift() });
    }
    const out = [];
    let from = 0;
    for (const h of hits) {
      const name = el("span", "rt-named");
      name.append(icon(logoOf(h.w)), h.n);
      out.push(s.slice(from, h.i), name);
      from = h.i + h.n.length;
    }
    out.push(s.slice(from));
    return out.filter((x) => x !== "");
  }

  function renderSteps(r) {
    const items = [];
    const main = r.order.find((x) => !x.fallback);
    items.push([r.group
      ? t("{agent} asked for the routing group {name}: {members}", { agent: agentName(r.agent), name: r.group.name, members: treeText(r.group) })
      : main && main.model !== r.model && wentOn(r) === r.model
      ? t("{agent} asked for {model}: {name} serves it, and the vendor is asked for {sent}", { agent: agentName(r.agent), model: r.model, name: main.name, sent: main.model })
      : t("{agent} asked for {model}", { agent: agentName(r.agent), model: r.model }) + " → " + (main?.name || r.provider), ""]);
    if (tagKind(r)) items.push([kindWhy(r), "aside kind"]);
    else if (r.subagent) items.push([subagentWhy(r), "aside"]);
    if (movedSays(r)) items.push([movedWhy(r), tagKind(r) ? "aside" : "aside stood"]);
    if (r.subagentEffort) items.push([t("The subagent effort set in magpie is {effort}; the model's supported levels and a routing group's fixed member effort still apply.", { effort: t(r.subagentEffort) }), "aside"]);
    if (r.sealedTask) items.push([t(r.group
      ? "This subagent task is encrypted. Only ChatGPT accounts can read it; other providers (such as Claude) are excluded regardless of quota."
      : "This subagent task is encrypted. Only ChatGPT accounts can read it."), "aside"]);
    items.push([affWhy(r, true) || ruleWhy(r, true) || firstWhy(r), "why"]);
    for (const s of nestedWhy(r)) items.push([s, "why"]);
    // the member a line is about, where it is one: a skipped one's line,
    // an order member's, a try's
    const as = asides(r);
    as.forEach((a, i) => items.push([a, "aside", undefined, as.about[i]]));
    r.tries.forEach((tr, i) => {
      items.push([tryWhy(r, i), tr.done ? (tryOk(tr) ? "ok" : "bad") : "wait", undefined, tried(r, tr)]);
      // the id it went out under, when another than its model's: the
      // variant a plugin picked for the effort (Antigravity's …-high), a
      // name set for the model upstream
      if (tr.wire) items.push([t("Sent to the vendor as {model}", { model: tr.wire }), "aside wire-said"]);
      // where its time went, once it is done: the first try's has the
      // request's masking and its classifiers' wait before it
      const dec = i === 0 ? deciding(r) : 0;
      const timed = i === 0 && (r.masking > 0 || dec > 0) ? { ...tr, masking: r.masking, deciding: dec } : tr;
      const when = tr.done && timeSaid(timed);
      if (when) items.push([when, "aside time", timed]);
      // a plugin or Claude Code sent it, out of magpie's sight: said, so
      // its missing split doesn't read as a request that lost it (lute)
      if (tr.done && !tr.net && tryOk(tr) && SENT_BY[tr.sentBy]) items.push([t(SENT_BY[tr.sentBy]), "aside"]);
      // each model Copilot's Auto picked for it, where from, and whether
      // Copilot refused it, on which API and with Auto's session token or
      // without (#256)
      for (const p of tr.auto || []) {
        let s = t("Copilot's Auto picked {model} ({via})", { model: p.model, via: p.via === "fallback" ? t("the model the account may pick by hand") : p.via });
        if (p.skipped) s += " · " + t("not from /auto: {why}", { why: p.skipped });
        if (p.api) s += " · " + t(p.session ? "sent to {api} with Auto's session token" : "sent to {api}", { api: p.api });
        if (p.refused) s += " · " + t("Copilot refused it: {error}", { error: p.refused });
        items.push([s, "aside"]);
      }
      // what the vendor said, word for word: the why above is magpie's reading of it
      if (tr.done && !tryOk(tr) && tr.error) {
        const { said, hint } = saidOf(tr);
        items.push([t("It said: {error}", { error: said.length > 600 ? said.slice(0, 600) + "…" : said }), "aside said"]);
        if (hint) items.push([t(hint), "aside"]);
      }
      // the reply said another model answered it
      if (tr.done && tryOk(tr) && tr.swapped) items.push([swapWhy(tr), "swap", tr]);
      // another magpie's routing group named the member it routed to
      else if (tr.done && tryOk(tr) && tr.routed) items.push([routedWhy(tr), "aside", tr]);
      if (tr.done && tryOk(tr) && tr.upstream) items.push([upstreamWhy(tr), "aside upstream-said", tr]);
      // a Remote magpie took it: the member there, and its own routing of
      // it, read from that magpie when opened (thereFold; enocxzlw on X)
      if (tr.done && tr.remote) items.push([thereWhy(r, tr), "aside there", thereOf(r, tr), tried(r, tr)]);
    });
    // the request ended on a provider's refusal with nothing set to take
    // over: said where it ended, with the way to set something
    const lone = fallbackWanted(r);
    if (lone) items.push([t("{name} has no fallback, so nothing took over.", { name: lone.name }), "aside fallback-none", { model: lone.id }, lone.w]);
    const heldSaid = r.done && !r.tries.length && capHeldSaid(r.capHeld, r.capHeld && who(r.capHeld));
    if (heldSaid) items.push([heldSaid.long, "bad"]);
    else if (r.done && !r.tries.length) items.push([t("Nothing was tried: {error}", { error: r.error || r.status }), "bad"]);
    // one magpie held too long before routing it was stopped, and what
    // held it saved to a report (the app's log goes only to stderr, which
    // its user can't reach): its line copies it. Its name rides as the
    // line's model, so another held request's line is drawn anew.
    if (r.done && r.held) items.push([t("magpie saved a report of where it held this request. If it keeps happening, send the report with yours."), "aside held", { model: r.held }]);
    const aboutKey = (w) => w ? seat(w) : "";
    const logos = [...r.order, ...(r.left || [])].map(logoOf);
    const key = JSON.stringify([tagKind(r), items.map(([s, c, tr, w]) => [s, c, tr?.model, tr?.served, aboutKey(w)]), logos]);
    // a different request starts its steps at the top, even when they say
    // what the last one's said (the box is routing.css's, #3764); the same
    // request keeps its scroll while its steps grow
    if (stepsFor !== r.id) { steps.scrollTop = 0; stepsFor = r.id; }
    if (stepsKey === key) return;
    stepsKey = key;
    // A line that says the same stays the very node it was, and a new line
    // takes its logo from one going: a logo made afresh loads its picture
    // again and, in WebKit, blinks out for a frame, and the story is drawn
    // again on every request that comes in and at each of its steps, so
    // with an agent at work every logo in it blinked on and off
    const was = new Map([...steps.children].map((li) => [li.dataset.k, li]));
    const lis = items.map(([s, c, tr, w]) => {
      const k = JSON.stringify([tagKind(r), s, c, tr?.model, tr?.served, aboutKey(w), logos]);
      const old = was.get(k);
      if (old) { was.delete(k); return { li: old }; }
      return { k, s, c, tr, w };
    });
    keepIcons(...was.values());
    replaceKeeping(steps, lis.map((x) => {
      if (x.li) return x.li;
      const { k, s, c, tr, w } = x;
      const li = el("li", c);
      li.dataset.k = k;
      li.append(...(/^(why|ok|bad|wait|aside)$/.test(c) ? logoed(s, r, w) : [s]));
      if (c === "aside kind") li.prepend(kindTag(r), " ");
      if (c === "aside stood") li.prepend(movedTag(r), " ");
      if (c === "swap") li.prepend(swapTag(tr), " ");
      if (c === "aside time") li.replaceChildren(timeElement(tr));
      if (c === "aside held") li.append(" ", ...heldActions(tr.model));
      if (c === "aside fallback-none") li.append(" ", fallbackAction(tr.model));
      if (c === "aside there" && tr.there) thereFold(li, tr.there);
      return li;
    }));
    keptIcons = null;
  }

  // The routing behind a try a Remote magpie took (remote_route.go): its
  // reply named the member that answered there, or the last it tried, and
  // the id of its own route, which that magpie tells by GET
  // /v1/magpie/route?id= to the key the try went with. A magpie before
  // route ids names the member only, and the line has no fold.
  function thereWhy(r, tr) {
    const name = tried(r, tr)?.name || r.provider, model = tr.remote.model;
    if (!model) return t("{name} routed it", { name });
    return t(tryOk(tr) ? "{name} answered it with {model}" : "{name} last tried {model}", { name, model });
  }
  // the line's tr: its model the step's key, and what to ask for
  function thereOf(r, tr) {
    const x = tr.remote, provider = tried(r, tr)?.provider || "";
    const there = x.route && x.key && provider ? { provider, key: x.key, route: x.route, at: at(r.time) || 0 } : null;
    return { model: "there\n" + provider + "\n" + (x.model || "") + "\n" + (x.route || ""), there };
  }
  // what was read of each, by provider and route: a redraw of the steps
  // keeps one open, and a read still going draws into the line there now
  const thereRead = new Map(), thereDraw = new Map();
  function thereFold(li, x) {
    const k = x.provider + "\n" + x.route;
    const b = el("button", "link", t("Routing there"));
    const box = el("ul", "rt-there");
    const draw = () => {
      const s = thereRead.get(k);
      b.setAttribute("aria-expanded", s?.open ? "true" : "false");
      box.hidden = !s?.open;
      if (s?.open) box.replaceChildren(...thereLines(s));
    };
    thereDraw.set(k, draw);
    b.onclick = () => {
      let s = thereRead.get(k);
      if (!s) thereRead.set(k, s = { open: false });
      s.open = !s.open;
      // read again after an error; a route read stays as it was read
      if (s.open && !s.route && !s.reading) {
        s.reading = true;
        s.error = "";
        api("gateway/remote-route?" + new URLSearchParams({ provider: x.provider, key: x.key, route: String(x.route), at: String(x.at || "") }))
          .then((j) => { if (j?.route) s.route = j.route; else s.error = j?.error || "nothing read"; })
          .catch((e) => { s.error = String(e?.message || e); })
          .finally(() => { s.reading = false; thereDraw.get(k)?.(); });
      }
      draw();
    };
    draw();
    li.append(" ", b, box);
  }
  // a failed read says why, never an empty routing
  function thereLines(s) {
    if (s.reading) return [el("li", "aside", t("Reading…"))];
    if (s.error) return [el("li", "bad", thereErr(s.error))];
    const r = s.route, out = [], mode = MODES[r.routing || ""]?.[0];
    if (r.group_name) out.push(el("li", "aside", t("Routing group {name}", { name: r.group_name }) + (r.routing && mode ? " · " + t(mode) : "")));
    else if (mode) out.push(el("li", "aside", t(mode)));
    for (const x of r.tries || []) {
      const ok = x.done && x.status < 400 && !x.fail;
      const said = !x.done ? t("answering…") : ok ? t("answered this request") : (x.status ? x.status + " · " : "") + failWord(x.fail || "other");
      out.push(el("li", !x.done ? "wait" : ok ? "ok" : "bad", (x.model || "") + (x.who ? " (" + x.who + ")" : "") + " · " + said));
    }
    if (!r.tries?.length) out.push(el("li", "aside", t("Nothing was tried there")));
    return out;
  }
  const thereErr = (e) => /^the remote magpie no longer has/.test(e) ? t("That magpie no longer has this request's routing, or is too old to tell it")
    : /^the gateway key this request was sent with/.test(e) ? t("The gateway key this request went with is no longer in this provider")
    : /^remote magpie isn't shared/.test(e) ? t("That computer's magpie isn't shared — turn on Settings › Network and sharing › Share on local network there")
    : /^remote magpie didn't take this key/.test(e) ? t("That computer's magpie didn't take this key — use one of its gateway keys in this provider")
    : /^couldn't reach the remote magpie/.test(e) ? t("Couldn't reach that computer's magpie — check that it is running and its address")
    : t("Couldn't read the routing there: {error}", { error: e });

  // fallbackWanted is the provider a request ended on, when it ended on
  // an error a fallback takes — rate limited, out of quota or credit,
  // overloaded, down, slow — with no fallback set for it, the agent having
  // asked for its model, not a group: null otherwise. jimlee0824v2 on X:
  // OpenCode Zen Free's DeepSeek ran out after a few requests, the agent
  // stopped on the 429, and the backup they asked for, a group to go on
  // to, is the provider's Fallback, under Advanced, where they didn't
  // find it.
  const FALLS_OVER = new Set(["rate", "quota", "credit", "overloaded", "slow"]);
  function fallbackWanted(r) {
    const tr = r.tries.at(-1);
    if (!r.done || r.group || !tr?.done || tryOk(tr) || tr.gone) return null;
    if (!(tr.status === 429 || tr.status >= 500 || FALLS_OVER.has(tr.fail))) return null;
    if ([...r.order, ...(r.left || [])].some((x) => x.fallback)) return null;
    const w = tried(r, tr);
    if (!w || w.fallback || !w.provider) return null;
    // as the provider is now: one given a fallback since asks for none
    const p = providers?.providers?.find((x) => x.id === w.provider);
    if (providers && (!p || p.fallback?.length || decideOnly(p))) return null;
    return { id: w.provider, name: p?.name || w.name || w.provider, w };
  }
  // fallbackAction opens the provider's editor at its Fallback, Advanced
  // open, where a model or a routing group is picked
  function fallbackAction(id) {
    const b = el("button", "link", t("Set a fallback"));
    b.onclick = async () => {
      advanced = { of: id, open: true };
      await toProvider(id);
      // an editor first drawn waits for advgroups.js (app.js advMod)
      await advMod();
      if (editing !== id) return;
      const q = document.querySelector(".editor .fallback input");
      q?.scrollIntoView({ block: "center" });
      q?.focus(NO_SCROLL);
    };
    return b;
  }

  // heldActions are a held request's report's buttons: Copy Report, and
  // the folder it is kept in, on this computer only
  function heldActions(name) {
    const cp = el("button", "link", t("Copy Report"));
    cp.onclick = async () => {
      try {
        const got = await api("gateway/held/" + encodeURIComponent(name));
        await copy(got.text, "", cp, t("Report copied"));
      } catch (e) {
        status(t("Couldn't read the report: {error}", { error: t(e.message) }), "err");
      }
    };
    if (window.bootPrefs?.web) return [cp];
    const open = el("button", "link", t("Open Folder"));
    open.onclick = () => api("gateway/held/reveal", {}).catch((e) => status(e.message, "err"));
    return [cp, " ", open];
  }

  // pick sets the stage to a past request, or back to live with the newest.
  // The page stays where it is: a request clicked in the list stays under
  // the pointer, and the stage and its story change above it (it used to
  // go up to the stage, which read as the page jumping to its top)
  function pick(r) {
    pinned = !day && r.id === newest()?.id ? null : r;
    awayAt = 0;
    if (rp) { rp = null; rbar.hidden = true; }
    stopPlays();
    cur = r;
    sync(true); renderAll();
    say(affWhy(r, true) || ruleWhy(r, true) || firstWhy(r));
  }

  // o.context: opened to see its context window (the Usage page's
  // Context tab), which shows unfolded for it
  // routeDeciding: how long a request waited on its groups' classifiers,
  // for the Usage page's details, which split it out of "In magpie": its
  // route read once, from this window's routes or the routing history
  // routeOf: a request's route, for the Usage page's details, read once,
  // from this window's routes or the routing history (null when neither
  // has it): what a group's classifiers took, and the model its usage said
  // it was counted against (counted), are kept there and not in the ledger
  const read = new Map();
  window.routeOf = (id, time) => {
    const r = routes.get(id);
    if (r) return Promise.resolve(r);
    if (!read.has(id)) {
      read.set(id, fetch("api/gateway/route?id=" + encodeURIComponent(id) + "&day=" + encodeURIComponent(String(time).slice(0, 10)))
        .then((res) => res.ok ? res.json() : null).catch(() => null));
    }
    return read.get(id);
  };
  window.routeDeciding = (id, time) => window.routeOf(id, time).then((x) => x ? deciding(x) : 0);
  window.openRoute = async (id, time, o = {}) => {
    let r = routes.get(id);
    if (!r) {
      const res = await fetch("api/gateway/route?id=" + encodeURIComponent(id) + "&day=" + encodeURIComponent(time.slice(0, 10)));
      if (res.status === 404) throw new Error(t("Routing history for this request is no longer available."));
      if (!res.ok) throw new Error(await res.text());
      r = whole(await res.json());
      noteAccounts(r);
    }
    day = routes.has(id) ? "" : r.time.slice(0, 10);
    if (day) {
      await loadDays(day);
      if (!past.some((x) => x.id === id)) past.push(r);
    }
    if (!matchesPurpose(r)) purpose = [];
    offline("");
    window.show("routing");
    if (o.context) ctxFor = r.id;
    pick(r);
  };

  // what a call was for when it isn't a turn of the conversation, as
  // Codex names it (x-openai-subagent): its own guardian review of an
  // approval, a thread's title, memories… — each on the model Codex picks
  // for it, so a list of Luna calls under a Sol composer reads as it is.
  // A web search is magpie's own, run for a model that can't search on the
  // model it searches with (a DeepSeek chat showing GPT calls, #314)
  const knownKind = (k) => Object.hasOwn(REQUEST_KINDS, k) ? REQUEST_KINDS[k] : null;
  const kindName = (k) => knownKind(k) ? t(knownKind(k).name) : k;
  window.kindName = kindName; // the Usage page's Requests say it too (#714)
  // The catalog is generated from usage.PurposeKinds; unknown names stay literal.
  const purposeOf = (kind) => !kind ? "unmarked" : knownKind(kind)?.purpose || "kind:" + kind;
  const purposeOptions = (ids, selected) => [...new Set([...ids, ...(selected ? [selected] : [])])].sort().map((id) => {
    const kind = id.slice(5);
    return { v: id, name: id === "unmarked" ? t("Unmarked") : kindName(kind), note: id === "unmarked"
      ? t("No purpose was recorded; this may be a conversation turn or an older record.")
      : knownKind(kind) ? "" : t("Unrecognized request purpose") };
  });
  window.purposeOf = purposeOf;
  window.purposeOptions = purposeOptions;
  // a Claude Code subagent's turn, Desktop's or a terminal's, names no kind
  // (Route.SubagentID): it is tagged and told as Codex's subagents are, its
  // purpose left unmarked as the ledger keeps it
  const tagKind = (r) => r.kind || (r.subagentId ? "collab_spawn" : "");
  function kindTag(r) {
    const k = el("span", "kind", kindName(tagKind(r)));
    k.title = kindWhy(r);
    return k;
  }
  // a try whose reply said another model answered than the one it asked
  // for: a vendor serving a cheaper model in its place, which only the
  // reply's model field tells (its dated name is the same model)
  function swapTag(tr, short) {
    const k = el("span", "swap", short ? t("served {served}", { served: tr.served })
      : t("requested {sent} · served {served}", { sent: tr.model, served: tr.served }));
    k.title = swapWhy(tr);
    return k;
  }
  // ClinePass names a reply by its virtual model config
  // (vmc/cw-glm-53-fallbacks, vmc/deepseek-v4p1-flash-1017-contributor-
  // fallbacks): usage.ClineServing reads the model asked for in it, so a
  // ClinePass reply marked swapped named another model's config and is said
  // as any swap is, here and on the Usage page's Requests (leon38998 on
  // Discord, 12-03); who answered is its Upstream tag
  function swapWhy(tr) {
    return t("The vendor was asked for {sent}, but its reply says {served} answered: likely another model. The same model under a dated name or spelled otherwise isn't marked.", { sent: tr.model, served: tr.served });
  }
  window.swapWhy = swapWhy; // the Usage page's Requests say it too
  // a try that asked a remote magpie for one of its routing groups: the
  // reply names the member the group routed to, which is the group
  // picking, not a swap — shown plain, as a model that answered
  function routedTag(tr) {
    const k = el("span", "routed", t("served {served}", { served: tr.served }));
    k.title = routedWhy(tr);
    return k;
  }
  const routedWhy = (tr) => t("{sent} is a routing group of the remote magpie, and it routed the request to {served}: the group picking one of its models, not the vendor swapping the model.", { sent: tr.model, served: tr.served });
  window.routedWhy = routedWhy;
  // the provider an aggregator (OpenRouter …) said answered behind it:
  // DeepInfra, Novita… (leslie_luo on Discord)
  function upstreamTag(tr) {
    const k = el("span", "upstream", t("Upstream: {upstream}", { upstream: tr.upstream }));
    k.title = upstreamWhy(tr);
    return k;
  }
  const upstreamWhy = (tr) => t("The aggregator passed the request on to {upstream}, as its reply says: the provider that actually answered it.", { upstream: tr.upstream });
  // the model set for an agent's subagents in place of the lead's pick,
  // or why the lead's pick stood
  function subagentWhy(r) {
    const agent = agentName(r.agent);
    const said = { agent, model: r.subagent.asked, to: r.subagent.to, why: r.subagent.kept ? t(r.subagent.kept) : "" };
    // set to follow the lead (cleverpigo on X): To is the lead's model
    if (r.subagent.lead) return r.subagent.kept
      ? t("{agent} requested a subagent on {model} and it stayed there: its subagents follow their lead, on {to}, but {why}.", said)
      : t("{agent} requested a subagent on {model}; magpie put it on {to}, the model its lead is on.", said);
    return r.subagent.kept
      ? t("{agent} requested a subagent on {model} and it stayed there: its subagents are set to {to}, but {why}.", said)
      : t("{agent} requested a subagent on {model}; magpie put it on {to}, the model set for its subagents.", said);
  }
  // a request a stand-in of magpie's put on another model than it named
  // (Route.Moved): why, on its row's tag, its title and its story. Neo on
  // Discord read "chatflowsai/claude-opus-5-5 → AgentRouter · gpt-6.1-sol"
  // as magpie swapping the model, where it was Claude Desktop's title, on
  // a model Desktop picked itself, kept on the chat's model
  // Desktop's connection check says where it went in its own story
  // (kindWhy), so its move isn't said again
  function movedSays(r) { return !!r.moved && r.kind !== "connection_check"; }
  function movedWhy(r) {
    const agent = agentName(r.agent), v = { agent, model: r.model, to: r.moved.to };
    switch (r.moved.why) {
      case "desktop-title": return t("{agent} picked {model} by itself for a short request without tools, such as a chat's title; magpie served it on {to}, the model of its latest chat turn, so it stays with the provider the chat is on.", v);
      case "desktop-title-first": return t("{agent} picked {model} by itself for a short request without tools, such as a chat's title; magpie served it on {to}, the first model it lists, as it has had no chat turn yet.", v);
      case "desktop-gone": return t("{agent} asked for {model}, which magpie doesn't serve; magpie served it on {to}, the model of its latest chat turn.", v);
      case "desktop-gone-first": return t("{agent} asked for {model}, which magpie doesn't serve; magpie served it on {to}, the first model it lists.", v);
      case "desktop-tier": return t("Claude Code in {agent} asked for {model}, its own id for a Claude tier; magpie served it on {to}, the model picked for that tier.", v);
      case "desktop-search": return t("Claude Code in {agent} asked for {model} for WebSearch; magpie served it on {to}, the model picked for haiku.", v);
      case "desktop-beside": return t("Claude Code in {agent} asked for {model} for a call of its own; magpie served it on {to}, that tier's model on the provider the chat is on.", v);
      case "desktop-aside": return t("Claude Code in {agent} asked for {model} for a call of its own; magpie served it on {to}, the chat's model, so it stays with the provider the chat is on.", v);
      case "t3-thread": return t("{agent} in T3 Code made a call of its own for a thread; magpie served it on {to}, the thread's model, so it stays with the provider the thread is on.", v);
      case "classifier": return t("{agent}'s auto mode classifier asked for {model}; magpie served it on {to}, the model /model moved its tier to.", v);
      case "claude-tier": return t("{agent} asked for {model} by Claude's full id; magpie served it on {to}, the model set for that tier.", v);
      case "stand-in": return t("{agent} asked for {model}, which magpie doesn't serve; magpie served it on {to}, the model its config names.", v);
      case "codex-turn": return t("{agent} asked for {model} for a call of its own, which magpie doesn't serve; magpie served it on {to}, the model its last turn was answered on.", v);
      case "codex-follow": return t("{agent} asked for {model}, one of its own default models, for its memories, and its config names no model for them; magpie served it on {to}, the model of its conversation.", v);
      case "codex-suggestions": return t("{agent} asked for {model} to suggest prompts for its home page; magpie served it on {to}, the model set for Codex’s prompt suggestions.", v);
      case "dsh-compact": case "codex-compact": return t("{agent} asked for {model} to compact its conversation; magpie served it on {to}, the model set for its compaction.", v);
      case "dsh-compact-rested": return t("{agent} asked for {model} to compact its conversation, and its provider is out of its limit; magpie served it on {to}, the same model from another provider.", v);
      case "dsh-compact-fits": return t("{agent} asked for {model} to compact its conversation, and its provider is out of its limit; magpie served it on {to}, a model of its list from another provider whose window holds the conversation.", v);
      case "privacy": return t("Masking would have changed this request, so magpie sent it as written to {to}, the model set for that in Settings › Privacy & Security.", v);
      default: return t("magpie served it on {to} in place of {model}.", v);
    }
  }
  function movedTag(r) {
    const why = r.moved.why;
    const k = el("span", "kind stood", /^desktop-title/.test(why) ? kindName("title") : t("Stand-in"));
    k.title = movedWhy(r);
    return k;
  }
  // the tag a request's row has: what the call was for, else why magpie
  // put it on another model
  const rowTags = (r) => tagKind(r) ? [kindTag(r)] : movedSays(r) ? [movedTag(r)] : [];
  function kindWhy(r) {
    const agent = agentName(r.agent);
    if (purposeOf(tagKind(r)) === "kind:collab_spawn" && r.subagent) return subagentWhy(r);
    if (purposeOf(tagKind(r)) === "kind:collab_spawn") return r.group
      ? t("{agent} requested a subagent; magpie selects its model within this routing group.", { agent })
      : t("{agent} requested a subagent on {model}.", { agent, model: r.model });
    if (purposeOf(r.kind) === "kind:ambient_suggestions") return t("{agent} drafted the suggested prompts on its home page by itself, in the background, searching the project's files and connected apps, and checked them for safety. Not a turn of the conversation; Codex prompt suggestions, under Settings in Codex's row on the Agents page, picks its model, and Codex's Settings › Configuration › Homepage suggestions turns it off.", { agent });
    if (purposeOf(r.kind) === "kind:composer_predictions") return t("{agent} guessed your next message for its composer by itself, reading the whole conversation again. Not a turn of the conversation; Codex composer predictions, under Settings in Codex's row on the Agents page, picks its model, and Codex's Settings › General › Show predictions turns it off.", { agent });
    // Claude Desktop's check that magpie answers names its model itself
    // (cybercaius on Discord: "Desktop requested deepseek-flash" while
    // the chat was on another model)
    if (r.kind === "connection_check") return t("{agent} checked that magpie answers, as it does when it starts and from its Test connection. It names this check's model itself, from the names in its model list ({model}), not the model chosen in the conversation, and only reads whether an answer comes back; magpie sends it to the model chosen in {agent}'s model menu, or to its first listed model when none is. Not a turn of the conversation.", { agent, model: r.model });
    if (r.kind === "luna_reserve") return t("{agent} sent this turn on Luna Reserve, which it turns to once the plan's own allowance is used up; it picks the model itself.", { agent });
    // the searcher asked first failed or found nothing, and this one
    // searched in its place: say which and why, not just who searched
    // (Gearclickist on Discord: Grok picked, Codex's model searched)
    if (r.kind === "web_search" && r.for?.instead) {
      const f = r.for;
      const whom = f.mcp ? t("{agent}'s call to magpie's web_search MCP tool", { agent: agentName(f.agent) })
        : f.model ? t("{agent}'s {model}", { agent: agentName(f.agent), model: f.model })
        : t("a model that can't search the web by itself");
      const why = f.notSearched ? t("it answered without searching the web, so its account or plan may not offer web search") : f.nothingFound ? t("its reply named no page it found") : f.why || t("it failed");
      return f.picked
        ? t("{failed}, the searcher picked in Settings › Models › Web search, didn't search for {whom}: {why}. So magpie had {searcher}, the next searcher it can use, search in its place. Not a turn of the conversation.", { failed: f.instead, whom, why, searcher: r.model })
        : t("{failed}, the searcher magpie picked, didn't search for {whom}: {why}. So magpie had {searcher}, the next searcher it can use, search in its place. Not a turn of the conversation.", { failed: f.instead, whom, why, searcher: r.model });
    }
    // the reader picked in Settings read a page for web_fetch or the chat
    // page's read_url (iwinux on Discord), in magpie's own fetch's place
    if (r.kind === "web_fetch") return r.for?.mcp
      ? t("{agent} called magpie's web_fetch MCP tool: {reader}, picked under Read pages with in Settings › Models › Web search, read the page for it. Not a turn of the conversation.", { agent: agentName(r.for.agent), reader: r.model })
      : t("{reader}, picked under Read pages with in Settings › Models › Web search, read a page for magpie. Not a turn of the conversation.", { reader: r.model });
    // the agent called magpie's web search MCP server itself, for no model
    if (r.kind === "web_search" && r.for?.mcp) return t("{agent} called magpie's web_search MCP tool: {searcher} searched for it. Not a turn of the conversation.", { agent: agentName(r.for.agent), searcher: r.model });
    if (r.kind === "web_search") return r.for
      ? t("magpie ran this web search for {agent}'s {model}, which can't search the web by itself: {searcher} searched, and {model} goes on answering once it has what was found. Not a turn of the conversation.", { agent: agentName(r.for.agent), model: r.for.model, searcher: r.model })
      : t("magpie ran this web search for a model that can't search the web by itself: {searcher} searched, and that model goes on answering once it has what was found. Not a turn of the conversation.", { searcher: r.model });
    // why the model was counted as unable to see, and where the user says
    // otherwise or picks the describer (#1287: a DeepSeek model's images
    // went to Codex's GPT, and nothing said why or where to change it)
    // the Image recognition model the user picked is missing: the one
    // magpie picks described in its place, and the row says so
    // the model asked first couldn't describe the image, and this one
    // did in its place: say which and why (kelvinjason11 on X: one
    // describer failing failed every turn with an image)
    if (r.kind === "vision" && r.for?.instead) {
      const f = r.for;
      const whom = f.mcp ? t("{agent}'s call to magpie's analyze_image MCP tool", { agent: agentName(f.agent) })
        : f.model ? t("{agent}'s {model}", { agent: agentName(f.agent), model: f.model })
        : t("a model that can't see images");
      const why = f.why || t("it failed");
      return f.picked
        ? t("{failed}, the Image recognition model picked in Settings › Models, couldn't describe an image for {whom}: {why}. So magpie had {describer}, the next model it can use that sees, describe it in its place. Not a turn of the conversation.", { failed: f.instead, whom, why, describer: r.model })
        : t("{failed}, the model magpie picked to describe images, couldn't describe an image for {whom}: {why}. So magpie had {describer}, the next model it can use that sees, describe it in its place. Not a turn of the conversation.", { failed: f.instead, whom, why, describer: r.model });
    }
    // the agent called magpie's image recognition MCP server itself
    if (r.kind === "vision" && r.for?.mcp) return t("{agent} called magpie's analyze_image MCP tool: {describer} looked at the image for it. Not a turn of the conversation.", { agent: agentName(r.for.agent), describer: r.model });
    if (r.kind === "vision" && r.for?.missing) return t("{picked}, the Image recognition model picked in Settings, isn't set up any more, so magpie had {describer}, its automatic choice, describe an image for {agent}'s {model} in its place. Pick another in Settings › Models › Image recognition. Not a turn of the conversation.", { picked: r.for.missing, agent: agentName(r.for.agent), model: r.for.model, describer: r.model });
    if (r.kind === "vision" && r.for?.unknown) return t("magpie had {describer} describe an image for {agent}'s {model}: nothing magpie knows says {model} can see images, so it is counted as text-only and given the description in the image's place. If it does see them, tick “Accepts images” for it in its provider's models. Settings › Models › Image recognition picks the model that describes. Not a turn of the conversation.", { agent: agentName(r.for.agent), model: r.for.model, describer: r.model });
    if (r.kind === "vision") return r.for
      ? t("magpie had {describer} describe an image for {agent}'s {model}, which its provider's list or its own setting says takes text only: {model} is given the description in the image's place. Settings › Models › Image recognition picks the model that describes. Not a turn of the conversation.", { agent: agentName(r.for.agent), model: r.for.model, describer: r.model })
      : t("magpie had {describer} describe an image for a model that can't see images, which is given the description in the image's place. Not a turn of the conversation.", { describer: r.model });
    // magpie's own (a translation of the listings, a group drafted, a
    // routing group's classifier): it picks the model, not the agent, and
    // the row says where (freefcw on X found no setting for a translation)
    const own = window.ownAsk?.(r);
    if (own?.where.length) return t("magpie made this call by itself, for {feature}. Not a turn of the conversation; {where} picks its model or turns it off.", { feature: own.name, where: own.where.join(" › ") });
    return t("{agent} made this call itself ({kind}), not as a turn of the conversation, and picks its model itself.", { agent, kind: kindName(r.kind) });
  }

  // how a request that wasn't answered ended: its status and its last
  // try's failure, or that its agent left in the pause before the next
  // try (#1894). When the agent was told an earlier try's failure in the
  // last one's place, the route says that one's kind (fail): an
  // earlier 529 overload read "529 · quota used up" beside the last
  // account's usage limit (danzi002 on Discord)
  const endWord = (r, last) => `${r.status} · ${failWord(last.gone ? "canceled" : r.fail || last.fail, (!r.fail || r.fail === last.fail) && last.rest)}`;

  // what a request not yet out at a vendor is doing: being masked
  // (Settings → Privacy & Security, the gateway's "redact" phase), or being routed
  // (fremontdango on Discord: a long request read as routing while it
  // was masked)
  const waitWord = (r) => t(r.phase === "redact" ? "masking…" : r.phase === "queue" ? "queued…" : "routing…");

  // who answered a request, or what its agent got
  function outcome(r) {
    if (!r.done) {
      const tr = r.tries[r.tries.length - 1], w = tr && tried(r, tr);
      return [w ? t("{who} is answering…", { who: `${who(w)} · ${w.model}` }) : waitWord(r), "wait", tr];
    }
    const ok = r.tries.find((tr) => tr.done && tryOk(tr)), w = ok && tried(r, ok);
    // a 200 whose error is a note of its own — Codex's titles off in
    // Settings, a reply with no title in it — answered: its try has no
    // fail. Bad is a reply that broke off, or every try failing
    if (r.status < 400 && (ok || !r.tries.length)) return [w ? `${who(w)} · ${w.model}` : r.provider, r.tries.length > 1 ? "moved" : "ok", ok];
    const last = r.tries[r.tries.length - 1];
    // one its agent canceled (a person stopped it, or sent the next message
    // while it came) was no error it saw: told, but not as a failure
    if (r.canceled) return [last ? endWord(r, last) : `${r.status} · ${failWord("canceled")}`, "gone"];
    // magpie's own 429 at the cap the user set: which window, its use and
    // the cap, first, as a cut row keeps them (zwm_vincent on X)
    const held = !last && capHeldSaid(r.capHeld);
    return [last ? endWord(r, last) : `${r.status || ""} ${held ? held.short : r.error || ""}`.trim(), "bad"];
  }

  // a request that ended with no answer: it failed, or its agent canceled
  // it (a declaration, as rowSpeed, above, reads it)
  function noAnswer(how) {
    return how === "bad" || how === "gone";
  }

  // a request's row's title: the way it went, to the one that took it
  // once it was rerouted — not the provider it resolved to first, which
  // the row no longer says (#337)
  function reqTitle(r, how, tr) {
    const head = `${agentName(r.agent)} · ${r.model} → `;
    // the folder its agent works in, the last two levels of it (#1068),
    // and why it went on another model than it named
    const folder = (movedSays(r) ? "\n" + movedWhy(r) : "") + (r.folder ? "\n" + t("Folder") + ": " + r.folder : "")
      + (r.callerKey ? "\n" + t("Gateway key") + ": " + keyName(r) : "")
      + (r.client ? "\n" + t("Computer") + ": " + (r.clientFwd ? proxyReported(r) : r.clientName ? `${r.clientName} (${r.client})` : r.client) : "");
    const w = !noAnswer(how) && r.tries.length > 1 && tr && tried(r, tr);
    if (!w) return head + r.provider + folder;
    const first = r.tries[0], f = tried(r, first);
    const from = f && seat(f) !== seat(w) ? "\n" + t("rerouted from {from}", { from: `${where(f)} · ${first.model || f.model}` }) : "";
    return head + `${where(w)} · ${tr.model || w.model}` + from + folder;
  }

  // the requests the gateway keeps, newest first: pick one to see how it was routed
  // listed: the requests the list shows, newest first — the gateway's last
  // few, or a day the history keeps
  const allListed = () => (day ? past : [...routes.values()]).slice().sort((a, b) => b.id - a.id);
  // a request's gateway key by its name now, else the one it had then
  const keyName = (r) => !r.callerKey ? t("No gateway key") : callerKeys.find((k) => k.id === r.callerKey)?.name || r.callerKeyName || r.callerKey;
  // the gateway keys, read as the page is shown: By key is offered once
  // there is one
  async function loadCallerKeys() {
    try {
      const res = await fetch("api/caller-keys");
      if (!res.ok) return;
      const ks = ((await res.json()).keys || []).map((k) => ({ id: k.id, name: k.name }));
      if (JSON.stringify(ks) === JSON.stringify(callerKeys)) return;
      callerKeys = ks;
      steady(renderHist);
    } catch {}
  }
  const matchesPurpose = (r) => !purpose.length || purpose.includes(purposeOf(r.kind));
  const listed = () => allListed().filter(matchesPurpose);
  // Match the rows and story: a broken-off 200 fails, an informational note
  // on an answered request (such as Codex titles being off) does not.
  const failedRoute = (r) => r.done && outcome(r)[1] === "bad";
  function renderStats(rs) {
    const scoped = !!(day || purpose.length), done = rs.filter((r) => r.done);
    const counts = scoped ? {
      requests: done.length,
      rerouted: done.reduce((n, r) => n + r.tries.filter((tr, i) => tr.rest && i < r.tries.length - 1).length, 0),
      errors: done.filter(failedRoute).length,
    } : traceTotals;
    [counts.requests, counts.rerouted, counts.errors].forEach((n, i) => { setText(statB[i], fmtN(n)); setAttr(statB[i], "title", exactN(n)); });
    setAttr(stats, "title", t(scoped ? "Counts for the requests in this list" : "Counts since the gateway started"));
    const failed = rs.some(failedRoute), btn = statB[2].parentElement;
    setAttr(btn, "aria-disabled", String(!failed));
    setAttr(btn, "title", t(failed ? "Show the latest request that failed" : "No failed request in this list"));
  }
  // Follow the newest matching request unless the reader picked one still in
  // this list. Stop old flights before the scope changes, including replays.
  function followListed() {
    if (rp) endReplay(true);
    stopPlays();
    if (pinned && !listed().some((r) => r.id === pinned.id)) pinned = null;
    cur = pinned || newest();
    if (day) pinned = cur;
    capQ = [];
    if (cur) { sync(true); say(affWhy(cur, true) || ruleWhy(cur, true) || firstWhy(cur)); }
    else empty();
    renderAll();
  }
  const dayName = (d) => {
    const x = new Date(d + "T12:00:00"), n = new Date(), y = new Date(n.getTime() - 864e5);
    return x.toDateString() === n.toDateString() ? t("today") : x.toDateString() === y.toDateString() ? t("yesterday")
      : x.toLocaleDateString(intlLang(), { month: "short", day: "numeric", weekday: "short" });
  };
  async function loadDays(d) {
    try {
      const got = await fetch("api/gateway/history?day=" + encodeURIComponent(d || ""));
      await window.skelHold?.();
      const res = await got.json();
      days = res.days || [];
      noteAccounts(res.routes);
      if (d && d === day) { past = (res.routes || []).map(whole); pastCut = !!res.cut; }
      else if (!d) { tallies = res.tallies || null; actsFold = { rs: [], by: null }; } // the fold memo holds the pre-tallies list: drop it, the next fold seeds from the day (#3351)
    } catch {}
    renderHist(); // shown once there are days, though none are live
  }
  async function lookAt(d) {
    if (rp) endReplay(true);
    day = d;
    past = [];
    if (d) await loadDays(d);
    pinned = null;
    followListed();
  }
  function renderDays() {
    const b = (d, label, n) => {
      const x = el("button", "rt-day" + (d === day ? " on" : ""));
      x.append(el("span", "", label), ...(n != null ? [count(n)] : []));
      x.setAttribute("aria-pressed", String(d === day));
      x.onclick = () => { if (d !== day) lookAt(d); };
      return x;
    };
    const key = day + "|" + days.map((d) => d.day + ":" + d.requests).join(",");
    if (dayBar.dataset.key === key) return;
    dayBar.dataset.key = key;
    dayBar.replaceChildren(b("", t("Live")), ...days.map((d) => b(d.day, dayName(d.day), d.requests)));
    dayBar.hidden = !days.length && !day;
    fitDays();
  }
  // the list's head, made once: a trace update redraws the list, and a
  // button made again each time is one WebKit may drop a click on
  const reqLabel = el("span", "label"), replayAll = el("button", "text");
  replayAll.onclick = () => replay(listed(), pinned);
  // every group folded or opened at once (zzzkl on Discord): folds them
  // all while any is open
  const foldAll = el("button", "text rt-fold-all");
  foldAll.type = "button";
  foldAll.onclick = () => {
    if ([...sessionRows.keys()].some((k) => !closedSessions.has(k))) for (const k of sessionRows.keys()) closedSessions.add(k);
    else closedSessions.clear();
    steady(renderHist);
  };
  reqHead.append(reqLabel, el("span", "grow"), reqNote, purposeTools, metricPick, foldAll, replayAll);
  // each request's row, kept while what it says is the same: the list
  // is redrawn on every trace update, and made again whole each time it
  // was most of what a busy gateway cost the page (#308)
  const reqRows = new Map(); // id → { b, sig, r }
  const sessionRows = new Map(); // agent + session → persistent heading
  const closedSessions = new Set();
  // asked about once each: one the list doesn't hold isn't fetched, and
  // asking again for it on every pass would be a fetch a second
  function askUnnamed(rs) {
    if (askSoon) return;
    let ask = false;
    for (const r of rs) {
      const k = ownKey(r), id = !k && r.agent === "codex" && !r.parentMatched ? groupSession(r) : "";
      if (k && !askedTitles.has(k)) { askedTitles.add(k); namesDue.add(k); ask = true; }
      if (id && !codexAsked.has(id)) { codexAsked.add(id); namesDue.add("codex\u0000" + id); ask = true; }
    }
    // one asked while names are being read waits for that read to end,
    // and none is made when a read since (the page's first) took them all
    const go = () => { askSoon = namesBusy ? setTimeout(go, 300) : 0; if (!askSoon && namesDue.size) { namesDue.clear(); refreshSessionNames(); } };
    if (ask) askSoon = setTimeout(go, 300);
  }
  async function refreshOtherNames() {
    const keys = [...new Set(listed().map(ownKey).filter(Boolean))].slice(0, 2000);
    if (!keys.length) return false;
    for (const k of keys) { askedTitles.add(k); namesDue.delete(k); }
    const res = await fetch("api/gateway/session-titles", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ ids: [], routeIds: [], sessions: keys }) });
    if (!res.ok) return false;
    const titles = (await res.json()).titles || {};
    let changed = false;
    for (const k of keys) {
      const name = typeof titles[k] === "string" ? titles[k] : "";
      // an answer without a name is a read that failed or ran late, not a
      // session that lost its name: the one the page has stays (#5365)
      if (name && otherTitles.get(k) !== name) { otherTitles.set(k, name); changed = true; }
    }
    return changed;
  }
  async function refreshSessionNames() {
    if (namesBusy || !shown()) return;
    namesBusy = true;
    let others = false;
    try { others = await refreshOtherNames(); } catch {} finally { namesBusy = false; }
    if (others) { steady(renderHist); render(); renderLog(); }
    if (namesBusy || !shown()) return;
    const rs = listed().filter((r) => r.agent === "codex"), sourceDay = day, routeIDs = new Set(rs.map((r) => r.id));
    if (!rs.some(groupSession)) return;
    namesBusy = true;
    try {
      const result = { names: {}, parents: {}, matched: {}, resetInferred: false };
      // A full history day plus an individually opened older request can exceed
      // the API's 2,000-row limit. Only Codex rows need names or associations.
      for (let i = 0; i < rs.length; i += 2000) {
        const batch = rs.slice(i, i + 2000), ids = [...new Set(batch.map(groupSession).filter(Boolean))];
        for (const id of ids) namesDue.delete("codex\u0000" + id);
        const res = await fetch("api/gateway/session-titles", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ ids, groups: true, routeIds: batch.map((r) => r.id), day: sourceDay }) });
        if (!res.ok) return;
        const part = await res.json();
        if (day !== sourceDay) return;
        Object.assign(result.names, part.names || part);
        Object.assign(result.parents, part.parents);
        Object.assign(result.matched, part.matched);
        result.resetInferred ||= !!part.resetInferred;
      }
      const names = result.names;
      if (day !== sourceDay) return;
      let changed = false;
      for (const r of listed()) {
        if (r.agent !== "codex" || !routeIDs.has(r.id)) continue;
        if (result.resetInferred && r.parentMatched) {
          r.parentSession = ""; r.parentMatched = false; changed = true;
        }
        if (result.parents && Object.hasOwn(result.parents, r.id)) {
          const parent = result.parents[r.id] || "", matched = !!result.matched?.[r.id];
          if ((r.parentSession || "") !== parent || !!r.parentMatched !== matched) {
            r.parentSession = parent; r.parentMatched = matched; changed = true;
          }
        }
        // a reply silent on a session says nothing of it: the title the
        // trace brought stays (an ask for a new row lands between updates)
        const id = groupSession(r);
        if (!id || !Object.hasOwn(names, id)) continue;
        const name = typeof names[id] === "string" ? names[id] : "";
        if ((r.sessionTitle || "") !== name) { r.sessionTitle = name; changed = true; }
        if (!r.parentMatched && (codexNames.get(id) || "") !== name) { if (name) codexNames.set(id, name); else codexNames.delete(id); changed = true; }
      }
      if (changed) { steady(renderHist); render(); renderLog(); }
    } catch {} finally { namesBusy = false; }
  }
  setInterval(refreshSessionNames, 15000);
  window.addEventListener("focus", refreshSessionNames);
  const costNote = () => t("Estimated at effective model prices, including cache reads and writes; subscription billing may differ. Totals cover only the requests listed here.");
  // what the requests cost in their plan's credits, as their replies said
  // (WorkBuddy's usage.credit, as the Usage page says it; jiabubu on
  // Discord): "" when no reply said any
  function routeCredits(rs) {
    let n = 0, said = 0;
    for (const r of rs) for (const u of r.usage || []) if (u.credits != null) { n += u.credits; said++; }
    return said ? ledCredits({ credits: n, credited: said }).textContent : "";
  }
  const creditsNote = () => t("What it cost in its plan's credits, as the reply said");
  // the one provider a request's cost is of, for Settings' currency "By
  // provider": none (a sum, in the totals' currency) when its tries went to
  // more than one
  function routeProvider(r) {
    const ids = new Set((r.tries || []).map((tr) => tr.id).filter(Boolean));
    return ids.size === 1 ? [...ids][0] : !ids.size && !r.group ? r.provider : "";
  }
  function routeCost(r) {
    const credits = routeCredits([r]);
    if (!r.priced) return credits || "—";
    return fmtCost({ cost: r.cost || 0, unpriced: 0 }, routeProvider(r)) + (r.unpriced ? "+" : "") + (credits ? " · " + credits : "");
  }
  // byKey: grouped by the gateway key each came with, one sent with none
  // (from this computer, or kept before routes named their key) a group of
  // its own; else by session
  function groupedRows(rs, rowEls, byKey) {
    if (!byKey) askUnnamed(rs);
    const groups = new Map();
    rs.forEach((r, i) => {
      const key = byKey ? "key:" + (r.callerKey || "") : sessionKey(r);
      if (!groups.has(key)) groups.set(key, { key, r, rows: [], els: [] });
      const g = groups.get(key);
      g.rows.push(r); g.els.push(rowEls[i]);
    });
    const els = [];
    for (const g of groups.values()) {
      let x = sessionRows.get(g.key);
      if (!x) {
        const b = el("button", "rt-session"), name = el("span", "nm"), dir = el("span", "dir"), meta = el("span", "summary"), cost = el("span", "cost"), arrow = el("span", "arrow");
        b.append(arrow, name, dir, meta, cost);
        x = { b, name, dir, meta, cost, arrow };
        b.onclick = () => {
          if (closedSessions.has(g.key)) closedSessions.delete(g.key); else closedSessions.add(g.key);
          steady(renderHist);
        };
        sessionRows.set(g.key, x);
      }
      const open = !closedSessions.has(g.key);
      const total = g.rows.reduce((s, r) => {
        s.tokens += r.tokens || 0;
        if (r.priced) { s.cost += r.cost || 0; s.priced++; }
        if (!r.priced || r.unpriced) s.unpriced++;
        if (!r.done) s.running++;
        else {
          s.completed++;
          const { prompt, read } = promptOf(r);
          if (prompt) { s.prompt += prompt; s.read += read; s.cached++; }
          const d = !noAnswer(outcome(r)[1]) && decodeOf(r, r.ms, r.ttft, r.firstText);
          // the same replies over their whole time too, the wait for the
          // first token and the reasoning in: what a tool that times the
          // whole request reads (@verymoes on X: CC Switch's ≈77 and
          // opencode's 76.7 beside this 142)
          if (d) { s.decodeMs += d.w; s.decodeOut += d.n; s.timed++; s.wholeMs += r.ms; s.wholeOut += r.out; }
        }
        return s;
      }, { cost: 0, tokens: 0, priced: 0, unpriced: 0, running: 0, completed: 0, prompt: 0, read: 0, cached: 0, decodeMs: 0, decodeOut: 0, timed: 0, wholeMs: 0, wholeOut: 0 });
      setText(x.arrow, open ? "▾" : "▸");
      // Background workers have their own IDs. Label groups made entirely
      // for one purpose without renaming a chat that also made helper calls.
      const memory = !byKey && g.r.agent === "codex" && g.rows.every((r) => purposeOf(r.kind) === "kind:memory_consolidation");
      const suggestions = !byKey && g.r.agent === "codex" && g.rows.every((r) => purposeOf(r.kind) === "kind:ambient_suggestions");
      // its title: the agent's own, else its first prompt, on one line
      // (flandern1211_58540 on Discord: a folder and an id told nothing)
      const name = (g.rows.find((r) => r.sessionTitle)?.sessionTitle || otherTitles.get(ownKey(g.r)) || (memory ? t("Background memory task") : suggestions ? t("Background prompt suggestions") : "")).replace(/\s+/g, " ").trim();
      // the folder the session works in, as its latest request said it
      // (#1068): it tells two runs of one agent apart before their titles
      const folder = g.key ? g.rows.find((r) => r.folder)?.folder || "" : "";
      // the title first; the folder after it, quieter, or in its place
      // when there is no title; the id only when there is neither
      // a key's name is the user's own label (own-name), not an account
      // Hide accounts hides (0xBCD18E on X)
      if (x.name.classList.contains("own-name") !== (byKey && !!g.r.callerKey)) x.name.classList.toggle("own-name");
      if (byKey) {
        // the key's name, its agents dim beside it
        const ags = [...new Set(g.rows.map((r) => agentName(r.agent)))].join(", ");
        setText(x.name, keyName(g.r));
        setText(x.dir, ags);
        if (x.dir.hidden) x.dir.hidden = false;
        x.name.title = g.r.callerKey ? t("Gateway key") + ": " + keyName(g.r) + "\n" + ags
          : t("These requests came with no gateway key: from this computer, or from before magpie noted the key.") + "\n" + ags;
      } else {
      setText(x.name, g.key ? [agentName(g.r.agent), name || folder || groupSession(g.r)].filter(Boolean).join(" · ") : t("No session ID"));
      setText(x.dir, name && folder ? folder : "");
      if (x.dir.hidden !== !(name && folder)) x.dir.hidden = !(name && folder);
      const purpose = memory ? t("Codex is organizing memories from earlier chats in the background. This can continue after a chat finishes.") + "\n"
        : suggestions ? kindWhy(g.r) + "\n"
        : g.rows.some((r) => r.parentMatched) ? t("Title requests were automatically matched using the prompt and the applied chat title.") + "\n" : "";
      x.name.title = g.key ? (name ? name + "\n" : "") + purpose + (folder ? t("Folder") + ": " + folder + "\n" : "") + t("Session id") + ": " + groupSession(g.r) : t("These requests did not provide a session ID; they are not treated as one conversation.");
      }
      const bits = [t(g.rows.length === 1 ? "{n} request" : "{n} requests", { n: g.rows.length })];
      if (visibleMetrics.includes("tokens") && total.tokens) bits.push(t("{n} tokens", { n: tokens(total.tokens) }));
      if (total.running) bits.push(t("{n} in progress", { n: total.running }));
      const count = el("span", "session-count", bits[0]), tokenHelp = visibleMetrics.includes("tokens") && total.tokens ? tokenBreakdown(g.rows) : "";
      if (tokenHelp) {
        const amount = el("span", "rt-token-total", bits[1]);
        amount.title = tokenHelp;
        count.append(" · ", amount);
      }
      if (total.running) count.append(" · " + bits[bits.length - 1]);
      const meta = [count];
      const coverage = (n) => t("Based on {n} of {total} completed requests", { n, total: total.completed });
      if (g.key && visibleMetrics.includes("cache") && total.prompt) meta.push(metricElement(["cache-hit", "Avg. cache", hitPct(total.read / total.prompt),
        tipLines(hitTip(total.read, total.prompt), t("Total cache reads divided by total prompt tokens; larger prompts carry more weight"), coverage(total.cached))]));
      if (g.key && visibleMetrics.includes("speed") && total.decodeMs) meta.push(metricElement(["speed", "Avg. speed", t("{n} tok/s", { n: Math.round(total.decodeOut * 1000 / total.decodeMs) }),
        tipLines(t("Total output tokens divided by the time from each reply's first token to its end; the wait for the first token, and replies without usable timing, are left out") + ". " + t("Reasoning and tool calls count too, from the first output; a reply whose stream didn't show its reasoning being written is timed from when its request went out"),
          total.wholeMs ? t("Over each request's whole time, the wait for the first token and the reasoning counted: {n} tok/s", { n: Math.round(total.wholeOut * 1000 / total.wholeMs) }) : "", coverage(total.timed))]));
      const metaSig = JSON.stringify([bits, tokenHelp, meta.map((e) => [e.textContent, e.title])]);
      if (x.meta.dataset.sig !== metaSig) { x.meta.replaceChildren(...meta); x.meta.dataset.sig = metaSig; }
      const credits = routeCredits(g.rows);
      setText(x.cost, [total.priced ? fmtCost({ cost: total.cost, unpriced: 0 }) + (total.unpriced ? "+" : "") : "", credits].filter(Boolean).join(" · "));
      x.cost.hidden = !visibleMetrics.includes("cost") || !total.priced && !credits;
      x.cost.title = [total.priced ? costNote() : "", credits ? t("What {n} of these requests cost in their plan's credits, as the replies said", { n: g.rows.filter((r) => routeCredits([r])).length }) : ""].filter(Boolean).join("\n");
      x.b.setAttribute("aria-expanded", String(open));
      els.push(x.b);
      if (open) els.push(...g.els);
    }
    for (const key of sessionRows.keys()) if (!groups.has(key)) { sessionRows.delete(key); closedSessions.delete(key); }
    return els;
  }
  function renderHist() {
    if (!shown()) return; // drawn by resume()'s renderAll, as the stage
    const rs = listed();
    renderStats(rs);
    const all = allListed();
    hist.hidden = !all.length && !day && !days.length && !purpose.length;
    const opts = purposeOptions([...all.map((r) => purposeOf(r.kind)), ...purpose]);
    const selected = opts.filter((o) => purpose.includes(o.v));
    purposeTools.hidden = opts.length < 2 && !purpose.length;
    purposeTools.classList.toggle("set", !!purpose.length);
    purposeClear.hidden = !purpose.length;
    setAttr(purposeClear, "title", t("Clear filter"));
    setAttr(purposeClear, "aria-label", t("Clear filter"));
    const label = purpose.length ? t("Purpose: {name}", { name: selected.map((o) => o.name).join(", ") }) : t("Purpose filter");
    setText(purposeLabel, label);
    setAttr(purposePick, "aria-label", label);
    setAttr(purposePick, "title", t("Filter routing by purpose") + (purpose.length ? "\n" + label : ""));
    setText(metricLabel, t("Metrics"));
    setAttr(metricPick, "title", t("Metrics to show"));
    purposePick.onclick = (e) => {
      e.stopPropagation();
      if (purposePick.classList.contains("open")) return closeProtoMenu();
      // Tick several purposes without closing the menu; an empty list shows all.
      openProtoMenu(purposePick, [{ v: "", name: t("All purposes"), note: "" }, ...opts].map((o) => ({
        ...o, literalName: true, title: o.note || o.v, note: "",
      })), purpose, (keys) => {
        purpose = keys;
        steady(followListed);
        if (!purpose.length) purposePick.focus({ preventScroll: true });
      }, "Purpose", "rt-purpose-menu", "right", true);
    };
    setText(reqLabel, t("Requests"));
    setText(replayAll, t("Replay them all"));
    replayAll.hidden = !(rs.filter((r) => r.done).length > 1 && !rp);
    setText(reqNote, day ? t(pastCut ? "the last {n} of {day}" : "{n} on {day}", { n: rs.length, day: dayName(day) })
      : t("the last {n} the gateway keeps", { n: rs.length }));
    renderDays();
    const by = groupBy === "key" && !callerKeys.length ? "request" : groupBy;
    groupButtons.forEach((b) => {
      setText(b, t(b.dataset.label));
      b.classList.toggle("on", by === b.dataset.by);
      setAttr(b, "aria-pressed", String(by === b.dataset.by));
      if (b.dataset.by === "key") b.hidden = !callerKeys.length;
    });
    groupBar.hidden = !rs.length;
    if (!reqs.style.maxHeight) requestAnimationFrame(fitReqs); // first shown
    // none yet: what the list is for in its place, and no accounts column
    // to tally nothing
    const none = !rs.length;
    reqNote.hidden = none;
    reqs.classList.toggle("none", none);
    colB.hidden = none;
    hist.classList.toggle("solo", none);
    if (none) {
      const p = el("div", "empty-state");
      p.append(el("b", "", purpose.length ? t("No requests match these filters.") : day ? t("Nothing on {day}", { day: dayName(day) }) : t("No requests since magpie started")),
        t("Each request an agent sends through magpie shows up here: who answered it, why, and each try."));
      if (!day && days.length) p.append(" " + t("Earlier ones are kept by day, in the bar above."));
      reqs.replaceChildren(p);
      reqs.classList.remove("win");
      listItems = [];
      probes.clear();
      reqRows.clear();
      sessionRows.clear();
      closedSessions.clear();
      foldAll.hidden = true;
      renderActs(rs);
      return;
    }
    const ids = new Set(rs.map((r) => r.id));
    for (const id of reqRows.keys()) if (!ids.has(id)) reqRows.delete(id);
    // the requests, with their sessions' heads between them when grouped:
    // a request's row is made only when it is drawn
    const grouped = by === "key" || by === "session" && rs.some((r) => r.session);
    listItems = by === "key" ? groupedRows(rs, rs, true) : grouped ? groupedRows(rs, rs) : rs;
    const folds = grouped && [...sessionRows.keys()].some((k) => !closedSessions.has(k)), fold = t(folds ? "Collapse all" : "Expand all");
    foldAll.hidden = !grouped || sessionRows.size < 2;
    setAttr(foldAll, "title", fold);
    setAttr(foldAll, "aria-label", fold);
    if (foldAll.dataset.on !== String(folds)) { foldAll.dataset.on = folds; foldAll.replaceChildren(svg(folds ? "m5 3 3 3 3-3M5 13l3-3 3 3" : "m5 6 3-3 3 3M5 10l3 3 3-3", 13, 1.6)); }
    rowsMoved = false;
    drawList();
    // measuring the rows' lines forces a layout: only when a row was made
    // anew or the rows moved (a resize measures them through the
    // ResizeObserver)
    if (rowsMoved) { metaFit(); fitSoon(); }
    renderActs(rs);
  }
  // rowSays: what a request's row says, worked out once for each route the
  // trace sends. A trace update replaces only the routes that changed
  // (poll's routes.set), yet every update worked out again every row in
  // sight: its outcome, metrics, token breakdown, title and a JSON
  // signature, ~150 MB of garbage a minute at a request a second, which
  // WebKit let pile up to a gigabyte while the window sat on Routing
  // (#1481). Kept by the route object, it is worked out again only for a
  // new route, or when the language, the metrics shown, the agent's name
  // or icon, or the cost's wording changes.
  const rowSaid = new WeakMap(); // route → { lang, shows, name, icon, cost, said, how, tr, ag, meta, metrics, title, sig }
  function rowSays(r) {
    const lang = document.documentElement.lang, shows = visibleMetrics.join();
    const ag = agentOf(r.agent), name = agentName(r.agent), icon = ag?.icon, cost = routeCost(r);
    let s = rowSaid.get(r);
    if (s && s.lang === lang && s.shows === shows && s.name === name && s.icon === icon && s.cost === cost) { s.ag = ag; return s; }
    const [said, how, tr] = outcome(r);
    const meta = [];
    if (r.tries.length > 1) meta.push(t("{n} tries", { n: r.tries.length }));
    const metrics = requestMetrics(r, how);
    // all the row says, and its titles
    const title = reqTitle(r, how, tr);
    const sig = JSON.stringify([lang, said, how, title, r.time, r.agent, name, ag?.icon, r.model, r.provider, tagKind(r), r.effort,
      tr?.effort, tr?.picked, tr?.fixed, tr?.fast, r.tier, tr?.tier, tr?.tierServed, tr?.done, tr?.entry, tr?.entryWhy, tr?.swapped && tr.done && tryOk(tr) ? [tr.model, tr.served] : 0, tr?.routed && tr.done && tryOk(tr) ? tr.served : 0, tr?.done && tryOk(tr) ? tr.upstream : 0, meta, metrics, cost]);
    s = { lang, shows, name, icon, cost, said, how, tr, ag, meta, metrics, title, sig };
    rowSaid.set(r, s);
    return s;
  }
  // rowOf: a request's row, kept while what it says is the same
  function rowOf(r) {
    const sel = String(pinned ? pinned.id === r.id : cur?.id === r.id);
    const { said, how, tr, ag, meta, metrics, title, sig } = rowSays(r);
    let x = reqRows.get(r.id);
    if (!x) {
      const row = x = { sig, b: reqRow(r, said, how, tr, ag, meta, metrics, title) };
      row.b.onclick = () => pick(row.r); // the request as it is when clicked
      reqRows.set(r.id, x);
      rowsMoved = true;
    } else if (x.sig !== sig) {
      // a request still going says something new on each trace answer,
      // 4 to 8 a second under traffic: its row made again each time put
      // its pulse in afresh, so the list flashed and jumped as long as
      // requests came (#3731, gpboyer2). Patched in place, as Context's
      // card is, only what it says changes.
      x.sig = sig;
      const neu = reqRow(r, said, how, tr, ag, meta, metrics, title);
      neu.setAttribute("aria-pressed", sel);
      morphRow(x.b, neu);
      rowsMoved = true;
    }
    x.r = r;
    // a row is built again only when what it says changes (#3731); the live
    // numbers aren't in its sig, so they are changed in place
    paintLive(x.b, r);
    if (x.b.getAttribute("aria-pressed") !== sel) x.b.setAttribute("aria-pressed", sel);
    return x.b;
  }
  // liveParts: a request in flight's numbers, [value, help], for its row and
  // for the account answering it
  function liveParts(r, now = Date.now()) {
    if (r.done || !r.bytes) return [];
    const parts = [[liveSize(r.bytes), t("How much of this reply has reached the client, framing included")]];
    if (r.estTok) parts.push([liveTokens(r), t("What the words written so far are worth in output tokens, learned per provider and model")]);
    if (r.contentAt) parts.push([liveSince(r, now), t("How long ago the model last wrote something. A quiet reply is not a failed one")]);
    return parts;
  }
  // liveCells: those numbers as the row's cells, unlabelled (each value
  // carries its unit), found again by paintLive by their .recv class
  function liveCells(r, now = Date.now()) {
    return liveParts(r, now).map(([value, help]) => ["recv", "", value, help]);
  }
  // paintLive changes the cells in place, or adds or removes them all when
  // their count changed (a new number, or the request ended)
  function paintLive(button, r) {
    const meta = button.querySelector(".meta");
    if (!meta) return;
    const cells = liveCells(r);
    const had = [...meta.querySelectorAll(".rt-metric.recv")];
    if (had.length !== cells.length) {
      had.forEach((c) => c.remove());
      cells.forEach((c) => meta.append(metricElement(c, true)));
      meta.hidden = !meta.children.length;
      return;
    }
    cells.forEach(([cls, label, value, help], i) => {
      const cell = had[i];
      const v = cell.querySelector(".v");
      if (v && v.textContent !== value) v.textContent = value;
      if (cell.title !== help) cell.title = help;
    });
  }
  // with nothing written, no poll answers and "ago" would stand still: the
  // page's second paints the rows in flight again
  function livePaint() {
    for (const x of reqRows.values()) if (x.r && !x.r.done && x.r.bytes) paintLive(x.b, x.r);
  }
  // A day of history is up to 2,000 requests, and a row is ~20 elements:
  // all of them in the list, a day picked took the page 0.4–0.7s here and
  // seconds on Windows, and the old rows stayed in while the new ones went
  // in among them, twice the rows at once (#2524, UNscientific-9). A list
  // that long draws only the rows in and near its sight, between two gaps
  // as tall as the rows above and below; scrolled, it draws the next ones.
  // A row's height is measured once it was drawn, and one not yet drawn is
  // taken as tall as the average drawn.
  //
  // The columns are as wide as the widest of all the requests, drawn or
  // not: one row of each shape — its time's, model's, kind's and numbers' —
  // is in a hidden grid at the list's foot (a probe in the sizer), which
  // sizes its columns by them, and every row takes the widths it found
  // (fitCols). Digits are as wide as each other there (tabular-nums), so a
  // probe stands for every row of its shape. The rows were a subgrid of
  // the list once, and Safari 16 crashed sizing them (#3731).
  //
  // From 100 rows: at 300, a day of 180 to 298 kept every row in, and
  // each pick of the page laid them all out (#4652). The live list keeps
  // 60, so it is never windowed.
  const WIN_MIN = 100;
  let listItems = [], winKey = "", winAvg = 0, winSoon = 0, rowsMoved = false;
  const heights = new Map(); // a request's id, or a session's head → its height
  const gapAbove = el("div", "rt-gap"), gapBelow = el("div", "rt-gap");
  for (const g of [gapAbove, gapBelow]) g.setAttribute("aria-hidden", "true");
  const probes = new Map(), probeShapes = new WeakMap();
  const sizer = el("div", "rt-sizer");
  sizer.setAttribute("aria-hidden", "true");
  sizer.inert = true;
  // fitCols: the sizer's columns, measured, for the rows to take; each
  // fixed but the one taking what is left (the third of four, else the
  // last), which stays a share so a pixel rounded over never pushes a row
  // wider. Told whenever a probe's cell changes size, as a column moving
  // does: a new width, another layout, a font come in.
  let colsAt = "", inMetaFit = false;
  const fitCols = () => {
    if (!reqs.offsetWidth) return; // out of sight: left as it is, the list untouched
    const c = getComputedStyle(sizer).gridTemplateColumns;
    if (c === colsAt) return;
    colsAt = c;
    const w = c.split(" ");
    if (!w.every((x) => /^[\d.]+px$/.test(x))) reqs.style.removeProperty("--rt-cols"); // no probe: unsized
    else {
      // up to the layout's 1/64px: the width read back is rounded, and a
      // hair narrower than its numbers wraps them (meta-under)
      const px = w.map((x) => Math.ceil(parseFloat(x) * 64) / 64 + "px");
      px[w.length === 4 ? 2 : w.length - 1] = "minmax(0, 1fr)";
      reqs.style.setProperty("--rt-cols", px.join(" "));
    }
    redrawList(); // the rows' heights measured in the columns before are dropped (listKey)
    if (!inMetaFit) { metaFit(); sideFit(); fitSoon(); } // new columns, not metaFit's own: whether the numbers fit asked again
  };
  // told a frame later: the rows taking their columns can move the list's
  // scrollbar and with it the probes, which within the observer's own turn
  // is a loop WebKit reports
  let colsSoon = 0;
  const colsSeen = new ResizeObserver(() => { if (!colsSoon) colsSoon = requestAnimationFrame(() => { colsSoon = 0; fitCols(); }); });
  const isHead = (x) => x instanceof Element;
  const itemKey = (x) => isHead(x) ? x : x.id;
  const itemEl = (x) => isHead(x) ? x : rowOf(x);
  const digits = (s) => String(s).replace(/\d/g, "0");
  let clockFmt = null, clockLang = "";
  const rowClock = (time) => {
    if (clockLang !== intlLang()) { clockLang = intlLang(); clockFmt = new Intl.DateTimeFormat(clockLang, { hour: "2-digit", minute: "2-digit", second: "2-digit" }); }
    // a time not known (none yet, or not a date) reads as none: format
    // throws on it, where toLocaleTimeString said "Invalid Date"
    const d = new Date(time);
    return isNaN(d) ? "" : clockFmt.format(d);
  };
  // what decides a row's width in each column sized by its content: its
  // time, what was asked for, its numbers
  function shapes(r, key) {
    const was = probeShapes.get(r);
    if (was && was.key === key) return was.s;
    const how = outcome(r)[1], meta = r.tries.length > 1 ? t("{n} tries", { n: r.tries.length }) : "";
    // a request in flight's numbers too (60 B, ≈ tokens, ago): measured
    // without them, its column was as wide as no numbers, and they were
    // drawn past the list's edge, cut off (normalcoder_ on X)
    const s = ["t" + digits(rowClock(r.time)), "a" + JSON.stringify([r.model, tagKind(r) ? kindName(tagKind(r)) : ""]),
      "m" + digits(JSON.stringify([meta, requestMetrics(r, how).map((m) => [m[0], m[2]]), liveParts(probeOf(r)).map((p) => p[0])]))];
    probeShapes.set(r, { key, s });
    return s;
  }
  // fillSizer: a probe of each shape the rows have, in the sizer
  // probeOf: a request in flight measured as quiet for 59 min, the widest
  // its "ago" says in the hour: measured as it was then ("3 s ago"), the
  // row's numbers wrapped a line once it said "13 s ago", between two of
  // the gateway's answers, and stayed two lines at any width
  const probeOf = (r) => r.done || !r.contentAt ? r : { ...r, contentAt: Date.now() - 3540e3 };
  function fillSizer(rs) {
    const key = document.documentElement.lang + "|" + visibleMetrics.join(), seen = new Set(), want = new Map();
    for (const r of rs) {
      const s = shapes(r, key);
      if (s.every((x) => seen.has(x))) continue;
      s.forEach((x) => seen.add(x));
      const id = key + JSON.stringify(s);
      if (!want.has(id)) want.set(id, r);
    }
    for (const id of probes.keys()) if (!want.has(id)) probes.delete(id);
    const els = [...want].map(([id, r]) => {
      let p = probes.get(id);
      if (!p) {
        const [said, how, tr] = outcome(r), meta = r.tries.length > 1 ? [t("{n} tries", { n: r.tries.length })] : [];
        const b = reqRow(probeOf(r), said, how, tr, agentOf(r.agent), meta, requestMetrics(r, how), "");
        p = el("div", b.className.replace(/^rt-req /, "rt-probe ") + " probe"); // not a row to anything that asks for one
        p.append(...b.childNodes);
        probes.set(id, p);
      }
      return p;
    });
    // only the probes come and go: their order measures nothing, and the
    // rest are kept in place for a request going on (its numbers' shape
    // changing) not to put every probe in again on each update
    const keep = new Set(els);
    for (const k of [...sizer.children]) if (!keep.has(k)) { for (const c of k.children) colsSeen.unobserve(c); k.remove(); }
    for (const p of els) if (p.parentNode !== sizer) { sizer.append(p); for (const c of p.children) colsSeen.observe(c); }
  }
  // placeRows puts the list's children in order, moving only those out of
  // place: the list scrolls on its own, and WebKit, a row taken out for a
  // moment, would send it back to its top from under the row just picked.
  // A list made mostly anew (another day) is put in at once, not row by
  // row among the old ones. A row going (one made again, its request having
  // moved on) is taken out first: left where it was, every row after it was
  // put in again in front of it, ~40 rows moved and laid out on each of the
  // updates a busy gateway sends a second (#3164).
  //
  // The row the reader is at stays where it is on the screen: a request
  // come in above it (one each time a magpie sets off) moves the rows
  // above, not the one read. Put back to where the list was scrolled, a
  // row the browser's own anchoring had kept still was pushed down one
  // row's height each request, and scrolling the list down through them
  // the rows jumped back against the scroll (@shittosurunano on X: 喜鹊飞
  // 的时候上下滚动，页面来回上下闪烁抽搐). At its top, the list stays at
  // its top, the newest coming in there. A windowed list keeps its own
  // (drawList), measured before its gaps change.
  function placeRows(els, keepRead) {
    const kids = reqs.children;
    if (kids.length === els.length && els.every((e, i) => kids[i] === e)) return;
    rowsMoved = true;
    const listTop = reqs.scrollTop, want = new Set(els);
    let anchor = null, anchorAt = 0;
    if (keepRead && listTop >= 1) {
      const top = reqs.getBoundingClientRect().top;
      for (const e of kids) {
        if (!want.has(e) || e === sizer || e.classList.contains("rt-gap")) continue;
        const r = e.getBoundingClientRect();
        if (r.bottom > top) { anchor = e; anchorAt = r.top; break; }
      }
    }
    let kept = 0;
    for (const e of els) if (e.parentNode === reqs) kept++;
    if (kept * 2 < els.length) reqs.replaceChildren(...els);
    else {
      for (const e of [...kids]) if (!want.has(e)) e.remove();
      let at = reqs.firstElementChild;
      for (const e of els) {
        if (e === at) { at = at.nextElementSibling; continue; }
        reqs.insertBefore(e, at);
      }
      while (at) { const n = at.nextElementSibling; at.remove(); at = n; }
    }
    // written only when the browser hasn't kept it there itself: a write
    // while the reader's scroll plays on fights it
    if (anchor) {
      const by = anchor.getBoundingClientRect().top - anchorAt;
      if (Math.abs(by) >= 0.5) reqs.scrollTop += by;
    } else if (reqs.scrollTop !== listTop) reqs.scrollTop = listTop;
  }
  function drawList() {
    const n = listItems.length;
    fillSizer(listItems.filter((x) => !isHead(x)));
    if (n < WIN_MIN) {
      reqs.classList.remove("win");
      return placeRows([...listItems.map(itemEl), sizer], true);
    }
    reqs.classList.add("win");
    // out of sight (another view, the window hidden) nothing has a height:
    // drawn as last measured, and measured once in sight again. A list
    // already windowed keeps the rows it has: drawn for a 0-high sight
    // they were fewer, and coming back put the rest in and measured every
    // row's numbers again (#4652). In sight, the list's observer draws it
    const live = !!reqs.offsetParent;
    if (!live && winKey && reqs.contains(gapAbove)) return;
    const listKey = [colA.className, reqs.clientWidth, reqs.style.getPropertyValue("--rt-cols"), document.documentElement.lang, visibleMetrics.join()].join("|");
    // other columns (a wider probe come in): the heights measured in the
    // old ones dropped, their average kept for the rows not drawn again
    if (live && listKey !== winKey) { if (winKey.split("|").filter((x, i) => i !== 2).join() !== listKey.split("|").filter((x, i) => i !== 2).join()) winAvg = 0; winKey = listKey; heights.clear(); }
    const pad = parseFloat(getComputedStyle(reqs).paddingTop) || 0;
    // the first row in sight, and where: it stays there
    const box = reqs.getBoundingClientRect();
    let anchor = null, anchorAt = 0;
    for (const e of reqs.children) {
      if (e.classList.contains("rt-gap") || e === sizer) continue;
      const r = e.getBoundingClientRect();
      if (r.bottom > box.top) { anchor = e; anchorAt = r.top - box.top; break; }
    }
    let est = winAvg || 31;
    const off = new Float64Array(n + 1);
    const sum = () => { for (let i = 0; i < n; i++) off[i + 1] = off[i] + (heights.get(itemKey(listItems[i])) ?? est); };
    sum();
    const view = reqs.clientHeight, over = Math.max(view, 300), y = reqs.scrollTop - pad;
    let i0 = 0, i1 = n;
    while (i0 < n - 1 && off[i0 + 1] <= y - over) i0++;
    for (let i = i0; i < n; i++) if (off[i] >= y + view + over) { i1 = i; break; }
    const drawn = listItems.slice(i0, i1).map(itemEl);
    gapAbove.style.height = off[i0] + "px";
    gapBelow.style.height = off[n] - off[i1] + "px";
    placeRows([gapAbove, ...drawn, gapBelow, sizer]);
    if (!live) return;
    // measured as drawn: each one's slot in the grid, its margins with it
    drawn.forEach((e, i) => {
      const s = getComputedStyle(e);
      heights.set(itemKey(listItems[i0 + i]), e.getBoundingClientRect().height + parseFloat(s.marginTop) + parseFloat(s.marginBottom));
    });
    let total = 0;
    // the rows gone from the list leave the average: kept, every row ever
    // measured was summed again on each draw (gpboyer2, #3731)
    if (heights.size > n) { const keep = new Set(listItems.map(itemKey)); for (const k of heights.keys()) if (!keep.has(k)) heights.delete(k); }
    for (const h of heights.values()) total += h;
    winAvg = heights.size ? total / heights.size : 0;
    est = winAvg || 31; // the rows not drawn as tall as those just measured, not as the average before
    sum();
    const above = off[i0] + "px", below = off[n] - off[i1] + "px";
    if (gapAbove.style.height !== above) gapAbove.style.height = above;
    if (gapBelow.style.height !== below) gapBelow.style.height = below;
    if (anchor?.parentNode === reqs) {
      const moved = anchor.getBoundingClientRect().top - reqs.getBoundingClientRect().top - anchorAt;
      if (Math.abs(moved) >= 0.5) reqs.scrollTop += moved;
    }
  }
  // scrolled or resized: the rows now in sight drawn, once a frame
  const redrawList = () => {
    if (winSoon || !reqs.classList.contains("win")) return;
    winSoon = requestAnimationFrame(() => { winSoon = 0; if (reqs.classList.contains("win")) drawList(); });
  };
  reqs.addEventListener("scroll", () => { scrollAt = performance.now(); tuck(); redrawList(); }, { passive: true });
  new ResizeObserver(redrawList).observe(reqs);
  // morphRow makes old what neu is, keeping old's nodes wherever they are
  // of the same kind (context.js's morph); a row's handler is its own,
  // set once on old
  function morphRow(old, neu) {
    if (old.nodeName !== neu.nodeName || (old.nodeType !== 1 && old.nodeType !== 3)) { old.replaceWith(neu); return; }
    if (old.nodeType === 3) { if (old.data !== neu.data) old.data = neu.data; return; }
    for (const a of [...old.attributes]) if (!neu.hasAttribute(a.name)) old.removeAttribute(a.name);
    for (const a of neu.attributes) if (old.getAttribute(a.name) !== a.value) old.setAttribute(a.name, a.value);
    const was = [...old.childNodes], kids = [...neu.childNodes];
    kids.forEach((k, i) => { if (i < was.length) morphRow(was[i], k); else old.append(k); });
    for (let i = kids.length; i < was.length; i++) was[i].remove();
  }
  // rowTier: the service tier a request's row says it went at, in the
  // words its tag takes ("fast", "ultrafast", "flex"), "" for the usual
  // one. The try's own tier once it has gone out (what was sent, a tier
  // its provider drops included), the one asked for while it is on its way.
  const TIER_TAG = { priority: "fast", fast: "fast", ultrafast: "ultrafast", flex: "flex" };
  function rowTier(r, tr) {
    const v = tr?.tier || (tr?.done ? "" : r.tier) || "";
    return TIER_TAG[String(v).toLowerCase()] || "";
  }
  // tierAsked: the tag of the tier the request asked for, once it went
  // out at another (Codex's Ultrafast sent fast, on an account whose plan
  // has no Ultrafast on the model: YsiCing on X, 已经开启了超快，但是
  // magpie 看到还是快速), "" when it went as asked
  function tierAsked(r, tr, tier) {
    const asked = TIER_TAG[String(r.tier || "").toLowerCase()] || "";
    return tr?.done && tier && asked && asked !== tier ? asked : "";
  }
  const tierWord = (tag) => tag === "ultrafast" ? t("Ultrafast") : tag === "flex" ? t("flex") : t("fast");
  function tierNote(r, tr, tier) {
    const word = tr?.tier || r.tier;
    const asked = tierAsked(r, tr, tier);
    const said = asked === "ultrafast" && tier === "fast"
      ? t("Asked for Ultrafast, sent fast (service tier {tier}): the account it went on has no Ultrafast on this model in its plan", { tier: word })
      : tr?.fast ? t(tier === "ultrafast" ? "Sent Ultrafast where the account offers it, as the group says" : "Sent in its vendor's fast mode, as the group says")
      : tier === "flex" ? t("Sent at its vendor's flex tier (service tier {tier}): slower, at a lower price", { tier: word })
      : t("Sent in its vendor's fast mode (service tier {tier}): quicker, at a higher price", { tier: word });
    const served = tr?.tierServed && tr.tierServed !== tr.tier ? t("Its reply said it ran at {tier}.", { tier: tr.tierServed }) : "";
    return served ? `${said}\n${served}` : said;
  }
  function reqRow(r, said, how, tr, ag, meta, metrics, title) {
    const b = el("button", "rt-req " + how);
    const when = el("span", "at", rowClock(r.time));
    const asked = el("span", "asked");
    const sw = el("i", "ag");
    sw.style.setProperty("--agent", hueOf(srcOf(r)));
    asked.append(sw, icon(ag?.icon || "generic"), el("span", "m", r.model));
    const tags = rowTags(r);
    if (tags.length) { asked.classList.add("kinded"); asked.append(...tags); }
    // the reasoning the model was sent at — the turn's pick, or the
    // agent's fitted to the model's levels — after the one the agent
    // asked for when that was another (xhigh → max), so a level the
    // agent didn't pick reads as the agent's or as magpie's at a glance
    // (呆滞 on X: Pi 里面选择是 xhigh 但是 magpie 里面显示的是 max);
    // how it came to be is in its title and the request's story. Short of
    // room, where it went gives way first, then the level asked for, then
    // the one sent, each cut with an ellipsis in its own box (#435,
    // azir12345: 文字重叠 — "medium → low" was drawn over the numbers)
    const to = el("span", "to");
    // who answered, then its model: short of room the account gives way
    // first, so the model that answered stays readable (#1926,
    // hibaliqya-yonma: "ZCode …" was all the row had left of it)
    const sd = el("span", "said"), cut = how === "ok" || how === "moved" ? said.lastIndexOf(" · ") : -1;
    if (cut > 0) sd.classList.add("split"), sd.append(el("span", "who", said.slice(0, cut)), el("span", "mdl", said.slice(cut)));
    else sd.textContent = said;
    // the logo of who answered before its name, as the request's story
    // has it (Jiabubu on Discord)
    const by = tr && tried(r, tr);
    to.append(el("i"), ...(by ? [icon(logoOf(by))] : []), sd);
    if (tr?.effort) {
      const ef = el("span", "ef" + (tr.picked ? " picked" : ""));
      const was = r.effort && r.effort !== tr.effort;
      if (was) ef.append(el("span", "was", r.effort));
      ef.append(el("span", "now", (was ? " → " : "") + tr.effort));
      ef.title = effortNote(r, tr);
      to.append(ef);
    }
    const tier = rowTier(r, tr);
    if (tr?.fast || tier) {
      // sent in its vendor's fast mode, as the group's member is, or at
      // the service tier the request went out at: Codex's /fast asks
      // for priority (Anotiaww on X), Claude's for speed "fast"
      // and, when it went at another than it asked, the one asked for
      // before it, as the effort beside it does (Ultrafast → fast)
      const ft = el("span", "ef tier"), asked = tierAsked(r, tr, tier);
      if (asked) ft.append(el("span", "was", tierWord(asked)), el("span", "now", " → " + tierWord(tier || "fast")));
      else ft.textContent = tierWord(tier || "fast");
      ft.title = tierNote(r, tr, tier);
      to.append(ft);
    }
    if (tr?.entry) {
      // how Claude Code ran it, whose cost to the plan differs (Anotiaww on X)
      const en = el("span", "ef", tr.entry === "tui" ? "TUI" : "-p");
      en.title = entryNote(tr);
      to.append(en);
    }
    if (tr?.swapped && tr.done && tryOk(tr)) to.append(swapTag(tr, true)); // beside the model asked for
    else if (tr?.routed && tr.done && tryOk(tr)) to.append(routedTag(tr));
    if (tr?.upstream && tr.done && tryOk(tr)) { to.append(upstreamTag(tr)); to.classList.add("upstreamed"); }
    const info = el("span", "meta");
    if (meta.length) info.append(el("span", "retry-count", meta.join(" · ")));
    info.append(...metrics.map((m) => metricElement(m, true)));
    // a request in flight: its progress where an ended row's metrics go
    const live = liveCells(r);
    for (const cell of live) info.append(metricElement(cell, true));
    info.hidden = !metrics.length && !meta.length && !live.length;
    b.append(when, asked, to, info);

    b.title = title;
    return b;
  }

  // cardOf: the Usage page's reading of a subscription account the stage
  // or the list shows (#1833): its card by the agent it is signed in to
  // (a plugin's by its provider) and its user, this computer's own; null
  // when there is none, or it holds no windows. Nothing is read for it:
  // the readings are app.js's quotas, as the Usage page has them.
  function cardOf(w) {
    const q = cardFor(w);
    return q && !q.error && q.windows?.length ? q : null;
  }
  // seatCard: cardOf(w) for a seat weighed for its model, with only the
  // windows that count that model and the account's own (chen on
  // Discord: a WorkBuddy AI seat routed minimax-m4 said the
  // deepseek-v4.1-flash day's tokens, which only that model draws on).
  // The card says which of its models (models) each window counts
  // (forModels); one that says none, or a model the card doesn't list,
  // is not known, and shows. Null when no window counts it. The accounts'
  // list, the groups, the Usage page and the provider's editor show
  // every window.
  function seatCard(w) {
    const q = cardOf(w), id = String(w.model || "").toLowerCase(), has = (ks) => ks.some((k) => String(k).toLowerCase() === id);
    if (!q || !id || !q.models?.length || !has(q.models)) return q;
    const ws = q.windows.filter((x) => !x.forModels || has(x.forModels));
    return ws.length === q.windows.length ? q : ws.length ? { ...q, windows: ws } : null;
  }
  // seatFreeModel: w's model costs nothing on its provider, as its card's
  // freeModels (WithModelScope) or /api/groups' model list says. Used when
  // no stopping window counts the model and its card has no window for it
  // either (chen on Discord: WorkBuddy AI's deepseek-v4.1-flash at x0.00
  // before any day's tokens were spent): the seat and its collapsed fold
  // say "free · costs nothing" with no bar instead of a fake 100% left or
  // "what's left not known yet".
  function seatFreeModel(w) {
    const id = String(w.model || "").toLowerCase();
    if (!id) return false;
    const q = cardFor(w);
    if (q?.freeModels?.some((k) => String(k).toLowerCase() === id)) return true;
    const m = w.provider ? modelOf(w.provider + "/" + w.model) : null;
    return !!m?.free;
  }
  function cardFor(w) {
    if (!Array.isArray(quotas)) return null;
    // a key's plan (PlanQuotas: an OpenCode Go or Coding Plan key) by its
    // provider and the key's name as saved, or the one card with no name,
    // as keyBalanceCard finds a key's balance (chen on Discord: an
    // OpenCode Go key's bar was its 5 hours used up, its 7 days and month
    // with plenty left)
    if (w.kind === "key" || w.kind === "provider") {
      const mine = quotas.filter((q) => !q.from && !q.kind && q.provider === w.provider && (q.windows?.length || q.error));
      // by the key's fingerprint where the card has it (a rename leaves the
      // card's user and the trace's who apart), else by the name
      const kr = keyRef(w), same = mine.filter((q) => q.key && kr ? q.key === kr : (q.user || "") === (w.who || ""));
      return same.length === 1 ? same[0] : mine.length === 1 && !mine[0].user ? mine[0] : null;
    }
    if (w.kind !== "account") return null;
    // a seat named for what it is (Codex's own sign-in) by whose it is
    // (kdEdw5K1b842289 on X: "what's left not known yet" on Routing, the
    // week's window on Usage)
    const user = (w.user || w.who || "").trim().toLowerCase();
    // this computer's own account cards have no key fingerprint (q.key);
    // their kind may be "" or a plugin's declared "balance"/"plan" (#10794)
    const mine = quotas.filter((q) => !q.from && !q.key && (q.provider === w.agent || q.provider === w.provider));
    return mine.find((q) => (q.user || "").trim().toLowerCase() === user) || (mine.length === 1 && !mine[0].user ? mine[0] : null);
  }
  // cardError: why the Usage page could not read the account, when its
  // card says so (iamforu_ on X: an antigravity-bridge account whose
  // plugin failed to read its usage read "not known yet" on Routing,
  // with no word of why, while Usage had the reason)
  function cardError(w) {
    const q = cardFor(w);
    return q && !cardOf(w) && q.error ? String(q.error) : "";
  }
  // signedOut: an account whose sign-in its vendor refused, as its row
  // under Providers tells it (renderAccounts' unusable and signedOut):
  // a plugin's or Claude's or Copilot's marked lapsed, a plugin's whose
  // card says the sign-in is gone, another's whose mark says so. What it
  // has left can't be read, so its row says sign in again, not a figure
  // (chen on Discord: a Raccoon account refused at its token's refresh)
  function signedOut(w) {
    if (w.kind !== "account") return false;
    const a = providers?.providers?.find((x) => x.id === w.provider)?.account;
    const user = (w.user || w.who || "").trim().toLowerCase();
    const l = a?.logins?.find((l) => String(l.user || "").trim().toLowerCase() === user);
    if (!l) return false;
    const plugin = !!subOf(a.agent)?.plugin;
    if (plugin || a.agent === "claude" || a.agent === "copilot") return !!l.lapsed || plugin && SIGN_IN_GONE.test(cardFor(w)?.error || "");
    return SIGN_IN_GONE.test(l.lapsed || "");
  }
  // cardBalance: the balance an account's card tells with no window to
  // go with it, "" else: a Command Code account on no plan has "$0.00"
  // and nothing more, which is what is left, not "not known yet"
  function cardBalance(w) {
    const q = cardFor(w);
    return q && !q.error && !q.windows?.length && q.balance ? String(q.balance) : "";
  }
  function keyBalanceCard(entry, byProvider) {
    if (entry.kind !== "key" && entry.kind !== "provider") return null;
    const cards = byProvider.get(entry.provider);
    if (!cards) return null;
    // Both names come from the provider's key label or masked key as saved
    // Case and punctuation distinguish keys, unlike subscription emails
    const same = cards.filter((card) => (card.user || "") === (entry.who || ""));
    if (same.length === 1) return same[0];
    return cards.length === 1 && !cards[0].user ? cards[0] : null;
  }
  function keyBalanceLine(card) {
    if (!card.balance && !card.balanceParts?.length && card.error) {
      const line = el("div", "st left", t("Allowance unavailable — hover for why"));
      line.title = card.error;
      return line;
    }
    const parts = balanceShown(card) || [{ text: card.balance }];
    const amounts = parts.map((part) => [part.label || t("Balance"), balanceText(part)].filter(Boolean).join(" "));
    const line = el("div", "st left", [amounts[0], card.asOf && asOfText(card, true)].filter(Boolean).join(" · "));
    line.title = tipLines(...parts.map((part, index) => tipLines(amounts[index], part.error)), card.error,
      card.asOf ? asOfText(card) : card.readAt && t("as of {time}", { time: clock(at(card.readAt)) }));
    return line;
  }
  // plansHidden: the groups page's Hide plans was clicked (kept in
  // localStorage, so the groups page opens as it was left)
  function plansHidden() {
    try { return localStorage.getItem("magpie.routingGroupPlans") === "hidden"; } catch { return false; }
  }
  // stopping is q with only the windows that stop its account, as routing
  // goes by them: not one the plugin sets aside, as WorkBuddy does its
  // plan's and extra credits beside the Total credits (chen on Discord:
  // the plan's 0 / 1,000 left was the bar, empty over accounts with 72.1%
  // of their credits left); a pool's window (Antigravity's) stands for its
  // models', which do. q as it is when none of those says how much is
  // left: a share used, or an amount of a limit (a card's credits carry
  // no share until mergeQuotas works one out)
  function stopping(q) {
    const ws = (q.windows || []).filter((w) => !w.aside || isPool(w));
    return ws.some((w) => !w.unlimited && !w.text && (w.limit > 0 || w.used != null)) ? { ...q, windows: ws } : q;
  }
  // planWindow: the window a plan's bar is, of ws that say a share: the
  // longest-running (windowHours: credits, a month, a week), the tightest
  // of those as long. Not a short one used up: chen on Discord, a Command
  // Code account's 5 hours used up left its bar empty over 35.9% of its
  // credits and 39.1% of its week, while its row said in red that it
  // was used up and when it is back. Null with none
  function planWindow(ws) {
    const has = ws.filter((w) => !w.unlimited && !quotaNoShare(w));
    return has.length ? has.reduce((a, b) => {
      const ha = windowHours(a), hb = windowHours(b);
      return hb > ha || (hb === ha && b.used > a.used) ? b : a;
    }) : null;
  }
  // barWindow: the window a member's bar is, planWindow's (its longest)
  // unless the reader picked the shortest in the stage head's Expand menu
  // (barShort): ferock on X (v0.1.5620), a bar went from its 5 hours
  // to its week, which hardly moves a request to the next, while the 5
  // hours had all of it left. The longest stays the
  // default, as the owner decided for chen (one kind of bar a group).
  // The shortest of those that say a share, the fuller of two alike
  function barWindow(ws) {
    if (!barShort) return planWindow(ws);
    const has = ws.filter((w) => !w.unlimited && !quotaNoShare(w));
    return has.length ? has.reduce((a, b) => {
      const ha = windowHours(a), hb = windowHours(b);
      return hb < ha || (hb === ha && b.used > a.used) ? b : a;
    }) : null;
  }
  // leftOf: the share of w left, 0 to 1, of its credits when it has a
  // limit; usedUp: a window with a share that has none left
  function leftOf(w) { return w.limit > 0 ? Math.max(0, w.limit - Math.max(0, w.amount || 0)) / w.limit : 1 - to100(w.used) / 100; }
  function usedUp(w) { return !w.unlimited && !w.text && w.balance == null && (w.limit > 0 || w.used != null) && leftOf(w) <= 0; }
  // spentSay: a window used up, named with when it is back ("5h used up
  // · back in 3 h"), where the bar is the plan's longer window: the bar
  // alone would hide what holds the member now (chen on Discord)
  function spentSay(w, model = "") {
    const at = Date.parse(w.resetsAt || w.firstReset || ""), n = now();
    return shortWindow(modelLed(w.name, w, model) || w.name) + " " + t("used up") + (at > n ? " · " + t("back in {d}", { d: dur(at - n) }) : "");
  }
  // winsSay: windows in one short run, the shortest first, the word said
  // once ("5h 80% · 7d 55% · Month 64% left", chen on Discord): a share
  // as a percentage, credits as an amount of their limit
  function winsSay(ws, left = true) {
    const parts = [...ws].sort((a, b) => windowHours(a) - windowHours(b)).map((w) => {
      if (w.limit > 0) {
        const a = left ? w.limit - Math.max(0, w.amount || 0) : w.amount || 0;
        return (windowHours(w) < Infinity ? shortWindow(w.name) + " " : "") + countFormat.format(Math.max(0, a)) + " / " + countFormat.format(w.limit) + (w.unit ? " " + t(w.unit) : "");
      }
      const p = left ? 100 - to100(w.used) : to100(w.used);
      return shortWindow(w.name) + " " + (Number.isInteger(p) ? p : p.toFixed(1)) + "%";
    });
    return parts.length ? t(left ? "{n} left" : "{n} used", { n: parts.join(" · ") }) : "";
  }
  // planSeat: w as its row's bar and figure say it, the plan's window
  // (planWindow) of what the Usage page read for the account or key that
  // stops it, in place of the fullest one routing weighed it by, so the row's
  // words name the window its bar is. w itself on a kept day, with no card
  // or when the two are one window; routing's tiers and order still go by w
  function planSeat(w) {
    const q = day || w.free || w.balance != null ? null : seatCard(w);
    const ws = q ? familyWindows(stopping(q).windows) || [] : [];
    const x = barWindow(ws);
    if (!x || (w.known && x.name === (w.usedWindow || (ws.length === 1 ? x.name : "")))) return w;
    const count = x.limit > 0 ? { amount: x.amount, limit: x.limit, unit: x.unit } : { amount: undefined, limit: undefined, unit: undefined };
    return { ...w, used: x.used, usedWindow: (familyWindows(q.windows) || []).length > 1 ? x.name : "", ...count, usedRenews: x.resetsAt || "", renews: [] };
  }
  // foldQuota: what a fold's accounts have left together, from the Usage
  // page's readings (mergeQuotas), as its strip of all of a provider's
  // accounts says it: a window only some of them have is left out
  // (mergeQuotas). An account whose reading failed or isn't in yet is
  // unknown, and one with no window of the model (a Command Code account
  // on no plan, its $0.00 balance all it has) adds none: both are left
  // out and said on hover, as the strip says them, so long as two are
  // read (chen on Discord: one account out of credit, on no plan, took
  // the bar of the other two away). Accounts on different plans have
  // only their counted windows put together, the credits of each, as a
  // share of one plan's window isn't one of another's. The figure and
  // the bar are the plan's window (planWindow) of those that say a share
  // and stop the accounts (stopping), as each account's row has it; the
  // rest, and when the first of them starts again, are on hover. Null
  // when nothing adds up. Hide plans on the groups page
  // (magpie.routingGroupPlans) is that page's own and leaves this alone
  // (#6861, chen2652: clicked once, it took every fold's bar away here
  // for good, with no word of why)
  function foldQuota(ms, model = "") {
    if (ms.length < 2) return null;
    if (ms.every((m) => m.w.free)) return { head: t("free · costs nothing"), wins: [], bar: null, tip: "" };
    if (ms.some((m) => m.w.free)) return null;
    const all = ms.map((m) => cardFor(m.w)).filter(Boolean);
    if (new Set(all).size !== all.length) return null;
    // each as its seat has it, its model's windows (seatCard)
    const cards = [];
    let unknown = 0, bare = 0;
    for (const m of ms) {
      const q = cardFor(m.w), s = cardOf(m.w) && seatCard(m.w);
      if (s) cards.push(s);
      else if (!q || q.error || !q.windows?.length && !q.balance && !q.balanceParts?.length) unknown++;
      else bare++;
    }
    if (cards.length < 2) {
      if (ms.every((m) => !m.w.known && !signedOut(m.w) && !cardError(m.w) && seatFreeModel(m.w))) {
        return { head: t("free · costs nothing"), wins: [], bar: null, tip: "" };
      }
      return null;
    }
    const mixed = new Set(cards.map((q) => q.plan || "")).size > 1;
    if (!window.mergeQuotas) { quotaAllJS().then(renderAll); return null; }
    const alike = (w) => !mixed || w.how === "c";
    const ws = (familyWindows(mergeQuotas(cards).windows) || []).filter(alike);
    if (!ws.length) return null;
    const hasShare = (w) => !w.unlimited && !quotaNoShare(w), shares = ws.filter(hasShare);
    // an account with only its plan's credits (WorkBuddy AI's with no extra
    // ones) has them stop it; with fewer than two such, they aren't added up
    // a window some accounts have no data for (without) is not one that
    // stops them: with what is set aside gone, it is the figure of those
    // it holds alone (WorkBuddy AI's refused deepseek day, #10123); its
    // figure with the estimate's accounts is in ws, and said with them
    const stops = (familyWindows(mergeQuotas(cards.map(stopping)).windows) || []).filter((w) => hasShare(w) && alike(w) && !w.without);
    // the bar is the plan's window of them (planWindow), its credits added
    // up over the accounts, not a 5 hours one of them used up (chen)
    // (nor is the bar one some accounts have no data for)
    const bar = barWindow(stops.length ? stops : shares.filter((w) => !w.without));
    const top = bar || ws[0];
    const same = (w) => w.name === top.name && (w.pool || "") === (top.pool || "");
    // (its figure by the window's short name, as every row: winLine; its
    // whole name on hover)
    const line = (w) => winName(w) + " " + quotaText(w) + noData(w), said = (w) => winShort(w, model) + " " + quotaText(w);
    const soon = ws.map((w) => w.firstReset).filter(Boolean).sort()[0];
    // when the figure's window starts again, the soonest of the accounts',
    // as an account's own row says it
    const back = top.firstReset ? Date.parse(top.firstReset) - now() : 0;
    // the figure used up, a window with some left is said beside it: Kiro's
    // trial credits after its month, which the accounts go on on
    const more = to100(top.used) >= 100 ? shares.filter((w) => !same(w) && to100(w.used) < 100) : [];
    // and the plan's other windows in a short run after it, one used up
    // named with when it is back, as the groups page says them (chen)
    const others = more.length ? [] : (stops.length ? stops : shares).filter((w) => !same(w));
    const gone = others.filter(usedUp);
    // the figure is the fold's status (head), the rest its windows line,
    // laid out as an account's own (winParts): one used up with when it
    // is back, the shortest first (chen on Discord: all of it beside the
    // figure ran to two lines)
    const head = said(top) + (back > 0 ? " · " + t("renews in {d}", { d: dur(back) }) : "");
    const part = (w) => {
      const at = Date.parse(w.firstReset || w.resetsAt || ""), up = usedUp(w), v = up ? t("used up") : quotaText(w);
      const r = !(at > now()) ? "" : up ? t("back in {d}", { d: dur(at - now()) }) : resetInText(new Date(at));
      return { x: w, k: winShort(w, model), v, r, tip: tipLines(winName(w) + " " + v + (r ? " · " + r : ""), w.accounts > 1 && t(w.how === "p" ? "The mean of {n} accounts on one plan" : w.how === "u" ? "Unlimited on each of {n} accounts" : "Added up over {n} accounts", { n: w.accounts }),
        w.without && t("{n} more have no data for it: left out", { n: w.without })) };
    };
    const wins = [...gone, ...more, ...others.filter((w) => !gone.includes(w))].sort((x, y) => windowHours(x) - windowHours(y)).map(part);
    return {
      head, wins, bar,
      tip: tipLines(...ws.map(line),
        t(top.how === "p" ? "The mean of {n} accounts on one plan" : top.how === "u" ? "Unlimited on each of {n} accounts" : "Added up over {n} accounts", { n: top.accounts }),
        soon && t("The first of them starts again {when}", { when: resetClock(new Date(soon)) }),
        bare && t("{n} more have none of these windows: left out", { n: bare }),
        unknown && t("{n} couldn't be read", { n: unknown })),
    };
  }
  // noData: a window's figure some accounts have no data for, as the
  // accounts' strip says it (mergeQuotas, #10123): " · 5 more have no data
  // for it: left out"
  function noData(w) { return w.without ? " · " + t("{n} more have no data for it: left out", { n: w.without }) : ""; }
  // winsOf: each of an account's windows, as the Usage page's card names
  // it, for a tooltip: "5 hours 40% used · resets in 2h"
  function winsOf(w, q) {
    return winParts(w, q).map((p) => p.text);
  }
  // winShort: a window's short name, the one every row on the page names it
  // by (5h, 7d, 7d · Opus), as a weighed row's figure and the windows line
  // under the bar do: a pool's by the pool and its span ("Gemini · 5h"),
  // a group's as the user named it, never shortened or translated (winName).
  // model: the model the row's chip names, left out of the name (modelLed)
  function winShort(x, model = "") {
    if (x.group) return x.name;
    if (x.pool && x.window) return x.pool + " · " + shortWindow(x.window);
    return shortWindow(modelLed(x.name, x, model) || x.name);
  }
  // modelLed: a window's name less the model it starts with, when the row
  // it is said on names that model already in its chip, "" else. chen on
  // Discord: WorkBuddy AI's fold of deepseek-v4.1-flash read
  // "deepseek-v4.1-flash" and then "deepseek-v4.1-flash tokens (est.) …",
  // the model twice on one row; it says "tokens (est.) …" now. A model the
  // window counts (forModels) is the row's too when the row's model is one
  // of them, so a row of its alias (deepseek-v4.1-flash-sg) is the same.
  // The accounts' list, the groups page and the Usage page name no model
  // beside the window, and keep its whole name; so does every hover
  function modelLed(name, x, model) {
    const s = String(name || ""), sp = s.indexOf(" ");
    if (!model || sp <= 0) return "";
    const lc = (v) => String(v || "").toLowerCase(), m = lc(model), lead = lc(s.slice(0, sp));
    const counts = (k) => (x?.forModels || []).some((f) => lc(f) === k);
    if (lead !== m && !(counts(m) && counts(lead))) return "";
    return s.slice(sp + 1).replace(/^[\s·:]+/, "");
  }
  // usedShort: the short name of the window a row's figure is of
  // (Weighed.UsedWindow), less the model its chip names: the card's
  // window of that name says which models it counts
  function usedShort(w, model) {
    const x = model ? (cardOf(w)?.windows || []).find((y) => y.name === w.usedWindow) : null;
    return shortWindow(modelLed(w.usedWindow, x, model) || w.usedWindow);
  }
  // winLine: one window of a card in parts: its short name (k), what is
  // used or left (v), when it resets (r); line as a row says it ("7d 40%
  // used · resets in 2h"; Yi_timeL on X: a remote's ChatGPT said "7 天"
  // under a Claude that said "7d"), text and tip by its whole name, for
  // hover
  function winLine(x, model = "") {
    const at = x.resetsAt ? new Date(x.resetsAt) : null, v = quotaText(x), k = winShort(x, model), r = at ? resetInText(at) : "";
    return { x, k, v, r, line: k + " " + v + (r ? " · " + r : ""),
      text: winName(x) + " " + v + (r ? " · " + r : ""),
      tip: winName(x) + " " + v + (at ? " · " + resetText(at) : "") };
  }
  // winParts: the same windows in parts, for the accounts' list to lay out
  // alike on every row (zwm_vincent on X: one row said its 5 hours, the
  // next its week). q: the card, cardOf(w) unless a seat's (seatCard);
  // model: the one the row's chip names (winShort)
  function winParts(w, q = cardOf(w), model = "") {
    return q ? (familyWindows(q.windows) || []).map((x) => ({ ...winLine(x, model), q })) : [];
  }
  // paceAt: the Usage and Providers pages' tick of how much of a window's
  // time has gone by (app.js elapsedMark, fysly on X) on one of the
  // page's bars, so what is used reads against an even pace (LongC24 on
  // Discord). Kept to a step of the bar: the list is drawn again each
  // second and a row the same as before is kept (patch), and a stage
  // bar is set in place; a tick moved by a hair would draw them anew.
  // None for a window whose start isn't known, as there
  function paceAt(track, w, step) {
    const g = w ? quotaElapsed(w) : null;
    let m = track.querySelector(":scope > .q-elapsed");
    if (g == null) { m?.remove(); track.classList.remove("elapsed"); return; }
    if (!m) { elapsedMark(track, w); m = track.querySelector(":scope > .q-elapsed"); }
    const e = String(+(Math.round((quotaLeft ? 100 - g : g) / step) * step).toFixed(1));
    if (m && m.style.getPropertyValue("--e") !== e) m.style.setProperty("--e", e);
  }
  // winBar: a window's own short bar on a line of windows, as the
  // accounts list's (.wq .b): with two or more, each has one, not only
  // the window the row's bar is (LongC24 on Discord: a ChatGPT Plus
  // seat's week had a bar, its 5 hours only words)
  function winBar(x) {
    const b = el("span", "wb quota-track" + (to100(x.used) >= 90 ? " full" : "")), fi = el("i");
    fi.style.width = quotaFill(x) + "%";
    b.append(fi);
    return b;
  }

  // remoteWinsOf: the windows of the accounts signed in on another
  // computer's magpie (a Remote magpie provider, joined over the network),
  // as the Usage page has read them from there: its cards are app.js's
  // quotas with `from`, their provider id the remote's, a slash, and the
  // card's. The computer that holds the account tells its usage, and the
  // row says which account when the remote has more than one. A model is
  // told the cards of the provider serving it there, by its id's path as
  // routing weighs it (RemoteSeat): "codex/gpt-6.2-sol" ChatGPT's,
  // "relay/strata/m" relay/strata's, else relay's; any subscription,
  // plan or key with windows, a Gemini's, a Kimi's or a GLM's as well as
  // Claude's (Yi_timeL on X: a ChatGPT row said "one key"). A model with
  // no path goes by its name. A remote whose read failed says it is
  // unknown, never 0 or nothing.
  const REMOTE_FAMILY = [[/^claude/i, "claude"], [/^(gpt|codex|o\d)/i, "codex"]];
  function remoteFamily(w, mine) {
    const m = String(w.model || "");
    let i = m.lastIndexOf("/");
    if (i <= 0) {
      const fam = REMOTE_FAMILY.find(([re]) => re.test(m))?.[1];
      return fam ? w.provider + "/" + fam : "";
    }
    const own = w.provider + "/" + m.slice(0, i);
    for (; i > 0; i = m.lastIndexOf("/", i - 1)) {
      const id = w.provider + "/" + m.slice(0, i);
      if (mine.some((q) => q.provider === id)) return id;
    }
    return own;
  }
  function remoteWinsOf(w, model = "") {
    if (w.preset !== "remote-magpie" || w.kind === "account" || !Array.isArray(quotas)) return [];
    const mine = quotas.filter((q) => q.from && (q.provider === w.provider || q.provider.startsWith(w.provider + "/")));
    const fam = remoteFamily(w, mine), ofFam = (q) => q.provider !== w.provider && (fam ? q.provider === fam : q.kind === "subscription");
    const cards = mine.filter((q) => ofFam(q) && !q.error && q.windows?.length);
    if (!cards.length) {
      // the remote's own card, saying why nothing was read from it, or
      // the account's card there saying its read failed (Usage shows it)
      const bad = mine.find((q) => q.provider === w.provider && q.error)
        || mine.find((q) => ofFam(q) && q.error);
      return bad ? [{ text: t("Allowance unavailable — hover for why"), title: bad.error }] : [];
    }
    const out = [];
    for (const q of cards) {
      const who = cards.length > 1 && q.user ? quotaShown(q).text + ": " : "";
      for (const x of familyWindows(q.windows) || []) {
        const p = winLine(x, model);
        out.push({ text: who + p.line, tip: who + p.text });
      }
    }
    return out;
  }

  // modelRest keeps the latest word of one of an account's models resting
  // alone (#1960)
  function modelRest(a, m, rest, when) {
    if ((a.mrests.get(m)?.at || 0) <= when) a.mrests.set(m, { rest, at: when });
  }
  // each account or key the kept requests weighed: how often it was
  // tried, answered and failed in them, and how the latest found it.
  // Folded again only when a request listed is new or has changed: the
  // list is drawn ten times a second, and each fold went through every
  // kept request's hundreds of keys, a few ms each time (#3164)
  let actsFold = { rs: [], by: null };
  function foldActs(rs) {
    if (actsFold.by && actsFold.rs.length === rs.length && rs.every((r, i) => r === actsFold.rs[i])) return actsFold.by;
    const by = new Map();
    // The agent's current sign-in uses its provider's ID; after switching,
    // that same account uses provider@user and the base ID names another.
    // Group accounts by their identity, resolving each try in its own route.
    const keyOf = (w) => w.kind === "account" && w.who
      ? JSON.stringify(w.plan && String(w.plan).trim()
        ? [w.provider, w.who.trim().toLowerCase(), String(w.plan).trim().toLowerCase()] : [w.provider, w.who.trim().toLowerCase()]) : w.id;
    // Live: the day's counts come with the history read the page already
    // asks for (#3351) — the Usage page's own reading of the day, not the
    // last few requests the gateway keeps. What that read cannot say (the
    // readings its latest request was weighed by, one model resting alone)
    // the kept requests below still do. A day looked at, or a purpose
    // picked, counts its own list as before.
    const seed = !day && !purpose.length && tallies && Object.keys(tallies).length ? tallies : null;
    if (seed) for (const [k, x] of Object.entries(seed)) {
      by.set(k, { w: x, tried: x.tried, ok: x.ok, fails: { ...x.fails }, last: x.last || 0, authAt: x.authAt || 0,
        rest: x.rest || null, restAt: x.restAt || 0, seen: 0, pos: 0, at: 0, models: new Set(x.models || []), mrests: new Map() });
    }
    for (const r of [...rs].reverse()) { // oldest first, so the latest wins
      const candidates = new Map();
      r.order.forEach((w, i) => {
        const key = keyOf(w);
        const a = by.get(key) || { w, tried: 0, ok: 0, fails: {}, last: 0, authAt: 0, rest: null, restAt: 0, seen: 0, pos: 0, models: new Set(), mrests: new Map() };
        a.w = w; a.seen++; a.pos = i; a.at = r.time;
        // a later request found it resting, or not: the account as a
        // whole, or one of its models alone (#1960), which leaves the
        // account and its other models as they are
        const rm = w.rest ? restModel(w.rest, w.model) : "", T = at(r.time);
        if (rm) modelRest(a, rm, w.rest, T);
        else if (T >= a.restAt) { a.rest = w.rest || null; a.restAt = T; }
        if (!w.rest && w.model && (a.mrests.get(w.model)?.at || 0) <= T) a.mrests.delete(w.model);
        by.set(key, a);
        candidates.set(w.id, a);
      });
      for (const tr of r.tries) {
        const a = candidates.get(tr.id);
        if (!a || !tr.done || tr.fail === "canceled") continue; // the agent's doing, not its
        const end = at(tr.start) + (tr.ms || 0);
        // refused for its sign-in: asked to sign in again until it answers
        // after that (adorable_piglet on Discord)
        if (tr.fail === "auth" && !tryOk(tr)) a.authAt = Math.max(a.authAt, end);
        if (seed) { // counted from the day already; when it last answered is news all the same
          if (tryOk(tr)) a.last = Math.max(a.last, end);
        } else {
          a.tried++;
          if (tryOk(tr)) { a.ok++; a.last = Math.max(a.last, end); const m = tr.model || r.order.find((x) => x.id === tr.id)?.model; if (m) a.models.add(m); }
          else { const k = tr.fail === "quota" && tr.rest?.rate ? "rate" : tr.fail || "other"; a.fails[k] = (a.fails[k] || 0) + 1; }
        }
        const rm = tr.rest ? restModel(tr.rest, tr.model || r.order.find((x) => x.id === tr.id)?.model) : "";
        if (rm) modelRest(a, rm, tr.rest, end);
        else if (tr.rest && end >= a.restAt) { a.rest = tr.rest; a.restAt = end; }
      }
    }
    actsFold = { rs: [...rs], by };
    return by;
  }
  const provBoxes = new Map(); // a provider → its box in the accounts' list (renderActs)
  const provHeads = new Map(); // a provider → its heading there, and what it said (renderActs)
  function renderActs(rs) {
    // a rest lifted by hand since the request that found it (#1869): the
    // kept requests still say it, until the next one asks it again. By the
    // time shown, which a replay takes back, so the fold is left as it is
    const list = [...foldActs(rs).values()].map((a) => {
      const rest = a.rest && lifted(a.rest.key, a.restAt) ? null : a.rest;
      const mrests = [...a.mrests.values()].some((x) => lifted(x.rest.key, x.at))
        ? new Map([...a.mrests].filter(([, x]) => !lifted(x.rest.key, x.at))) : a.mrests;
      return rest === a.rest && mrests === a.mrests ? a : { ...a, rest, mrests };
    }).sort((x, y) => (x.w.name || "").localeCompare(y.w.name || "") || x.w.provider.localeCompare(y.w.provider) || rankOf(x.w) - rankOf(y.w) || x.pos - y.pos);
    setText(actLabel, t("Accounts and keys"));
    setText(actNote, t(!day && tallies && Object.keys(tallies).length ? "over today's requests" : "over those requests"));
    const balanceCards = new Map();
    if (!day && Array.isArray(quotas)) {
      for (const card of quotas) {
        if (card.from || (card.kind && card.kind !== "balance")) continue;
        if (!(card.balance || card.balanceParts?.length || (card.error && !card.plan && !card.windows?.length))) continue;
        if (!balanceCards.has(card.provider)) balanceCards.set(card.provider, []);
        balanceCards.get(card.provider).push(card);
      }
    }
    actRead.hidden = !!day || !list.some(({ w: entry }) => entry.kind === "account" || keyBalanceCard(entry, balanceCards));
    if (actRead.title !== t("Read the accounts' allowances again")) {
      actRead.title = t("Read the accounts' allowances again");
      actRead.setAttribute("aria-label", t("Refresh now"));
    }
    const n = now();
    let prov = "";
    const out = [], lead = [];
    // a heading, and a fold that is open, go in one block with the row
    // after them: laid out in columns, a heading at a column's foot over
    // nothing, its accounts at the next one's top, WebKit having no
    // break-after: avoid (Jiabubu on Discord)
    // each block put, with its provider and whether it is kept in sight:
    // one needing the reader (an error, a rest, a sign-in), or under a
    // fold the reader opened themselves. Show N more never hides those
    const meta = new Map();
    const put = (e, leads, keep = false) => {
      if (leads) return lead.push(e);
      // a block is its nodes in a list, never a box they are moved
      // into: a heading or a keys' row kept from the last drawing stays
      // where it is in the page until patch finds it in place
      const b = [...lead.splice(0), e];
      out.push(b);
      meta.set(b, { prov, keep, head: b[0].classList.contains("rt-prov"), n: b.length === 1 ? 1 : b.reduce((n, x) => n + x.matches(".rt-act") + x.querySelectorAll(".rt-act").length, 0) });
    };
    // refused for its sign-in, and not answered since
    const needsSignIn = (a) => a.w.kind === "account" && a.authAt > a.last;
    // each provider's keys and accounts, gathered once: each of hundreds
    // of keys looked through the whole list for its own (#3164)
    const kin = new Map(), kinOf = (w) => w.provider + "\u0000" + w.kind;
    for (const a of list) { const k = kinOf(a.w); kin.has(k) ? kin.get(k).push(a) : kin.set(k, [a]); }
    // the one in use, a dot of its own: of each provider's not resting,
    // the one that answered last (danzi002 on Discord: which account is
    // in use, which are out and when each is back, at a glance)
    const inUse = new Map();
    for (const a of list) {
      if (!a.last || (a.rest && at(a.rest.until) > n)) continue;
      const u = inUse.get(a.w.provider);
      if (!u || a.last > u.last) inUse.set(a.w.provider, a);
    }
    // each account or key's windows, laid out alike on every row
    // of its provider (zwm_vincent on X): the short names' column as wide
    // as the widest, so what is left and when it resets start at one place
    // down its rows. A provider's own: as wide as the widest of the whole
    // list, WorkBuddy's "deepseek-v4.1-flash tokens (est.)" made every
    // window of every provider wider than a column, and the resets ran
    // over the column beside (lexrus on X). A wallet keeps its one line,
    // with what of it lapses first
    const winsBy = new Map(), chw = (s) => [...s].reduce((n, c) => n + (c.charCodeAt(0) > 0x2e7f ? 2 : 1), 0);
    const widths = new Map(); // a provider → its windows' widest parts, in ch
    for (const a of list) {
      if (day || a.w.balance != null) continue;
      const ps = winParts(a.w);
      if (!ps.length) continue;
      winsBy.set(a, ps);
      const m = widths.get(a.w.provider) || { k: 0, v: 0, r: 0 };
      for (const p of ps) { m.k = Math.max(m.k, chw(p.k)); m.v = Math.max(m.v, chw(p.v)); m.r = Math.max(m.r, chw(p.r)); }
      widths.set(a.w.provider, m);
    }
    for (const a of list) {
      const w = a.w;
      let opened = false;
      if (w.provider !== prov) {
        prov = w.provider;
        // how it routes, only where it routes over several, and a way to
        // where that is set
        const ic = w.icon || w.preset || "generic", nm = w.name || w.provider;
        const mode = poolOf(prov) ? t(w.kind === "key" && !w.routing ? "Quota first" : modeOf(list.find((x) => x.w.provider === prov && !x.w.fallback)?.w.routing || "")[0]) : null;
        // kept from one drawing to the next while it says the same: this
        // runs each second (countdown), and a new heading's <img> asks
        // for its icon again whether or not patch keeps the old one, five
        // icons a second over the app's asset server, each a new SVG
        // document in the webview (freefcw on X, 11-09)
        // its name opens its editor, and it can be switched off for a
        // while from here (KaCli Core H on Discord): once its provider is
        // in the list, so neither is a way to nothing
        const own = ownOf(w), has = !!providers?.providers?.some((x) => x.id === own);
        const key = [ic, nm, mode, has].join("\u0000");
        let h = provHeads.get(prov)?.key === key ? provHeads.get(prov).h : null;
        if (!h) {
          h = el("div", "rt-prov");
          const b = el("b", "", nm);
          h.append(icon(ic), b);
          if (has) {
            opens(b, "provider", own, t("Open {name} in Providers", { name: nm }));
            const off = el("button", "text quiet rt-off", t("Switch off"));
            off.type = "button";
            off.title = t("Stop using this provider");
            off.onclick = (e) => {
              const p = providers?.providers?.find((x) => x.id === own);
              if (p && !p.off) providerOffFor(e, off, p);
            };
            h.append(off);
          }
          if (mode !== null) {
            const s = el("span", "", mode);
            goTo(s, "pool:" + prov, nm);
            h.append(s);
          }
          provHeads.set(prov, { key, h });
        }
        put(h, true);
      }
      // a provider's keys, FOLD_AT or more, under one row that sums them
      // up (#1319), opened to each in place; its accounts too, folded
      // from Fold accounts from's count (LONG unless picked), its keys
      // from it too when fewer than FOLD_AT (foldLong)
      if (folding(w)) {
        const ks = kin.get(kinOf(w)), acct = w.kind === "account";
        if (ks.length >= Math.min(FOLD_AT, foldLong(acct))) {
          const pk = w.provider + (acct ? "/@" : "/*"), open = isOpen(pk, ks.length < foldLong(acct));
          // folded, an account to sign in again is still drawn under it:
          // what the reader has to fix is never folded away
          const signIns = !open && ks.some(needsSignIn);
          opened = open && keysOpen.has(pk);
          if (ks[0] === a) put(keysRow(ks, pk, open, n, w.kind), open || signIns, ks.some((k) => needsSignIn(k) || (k.rest && at(k.rest.until) > n)));
          if (!open && !needsSignIn(a)) continue;
        }
      }
      const row = el("div", "rt-act");
      const name = el("div", "nm");
      // a provider's own row: its model, the provider's name is the heading
      if (w.kind === "provider") {
        const b = el("b", "", w.model || w.name);
        if (w.model && providers?.providers?.some((x) => x.id === w.provider)) opens(b, "model", w.provider, t("Show {model} in {name}'s models", { model: w.model, name: w.name || w.provider }), w.model);
        name.append(b);
      }
      else name.append(el("b", "", whoOnly(w)), el("span", "", planName(w.plan) || (w.kind === "key" ? t("API key") : "")));
      let st, cls = "", asOf = "", carded = false, readError = "";
      const resting = a.rest && at(a.rest.until) > n, grid = winsBy.get(a);
      // its models resting alone, while the account answers its others:
      // a line of their own, naming them, under what the account has left
      const parts = resting ? [] : [...a.mrests].filter(([, x]) => at(x.rest.until) > n)
        .sort(([m, x], [l, y]) => at(x.rest.until) - at(y.rest.until) || m.localeCompare(l));
      if (resting) { st = restSay(a.rest); cls = "rest"; }
      else if (w.unlisted) { st = unlistedWord(w); cls = "left"; }
      // signed out (signedOut): to sign in again, as under Providers
      else if (!day && signedOut(w)) { st = t("Sign-in required"); readError = t("Signed out — choose Sign in again on this account under Providers"); }
      else if (w.noURL) st = noURLWord(w);
      // its windows each, below, say what the one figure would
      else if (grid) { st = ""; if (w.known) asOf = t("as of {time}", { time: clock(a.at) }); }
      else if (w.known) {
        const soon = usedRenews(w);
        st = soon && soon <= n ? quota(w, "{n} used at {time}; it has renewed since", "{n} left at {time}; it has renewed since", { time: clock(a.at) })
          : (soon ? quota(w, "{n} used · renews in {d}", "{n} left · renews in {d}", { d: dur(soon - n) }) : quota(w, "{n} used", "{n} left"));
        // when it was read is on hover: the line says what is left and
        // when it renews, on one line in every language (danzi002)
        if (!(soon && soon <= n)) asOf = t("as of {time}", { time: clock(a.at) });
      } else if (w.kind === "account") {
        // routing weighs no figure for it (every window of its card is set
        // aside, as a plugin's pooled Cursor plan is), but the Usage page
        // read what it has left: that is said, not "not known" (X)
        const card = day ? [] : winParts(w);
        if (card.length) { st = card[0].line; carded = true; }
        else if (!day && (readError = cardError(w))) st = t("Allowance unavailable — hover for why");
        else st = t("what's left not known yet");
      } else st = "";
      const tally = el("div", "tally");
      // refused for its sign-in, and not answered since: it is to be signed
      // in again, here where the card says so. Answered since, the
      // refusals are the day's past, not what it needs now (adorable_piglet
      // on Discord: "2 需要重新登录" on an account the editor showed in use)
      const signIn = needsSignIn(a);
      const fails = Object.entries(a.fails).map(([k, v]) => `${v} ${k === "auth" && a.authAt && !signIn ? t("sign-in refused (answered since)") : failWord(k)}`);
      tally.append(
        el("span", "", t("tried {n}", { n: a.tried })),
        el("span", "ok", t("answered {n}", { n: a.ok })),
        ...(fails.length ? [el("span", "bad", fails.join(", "))] : []),
        ...(a.last ? [el("span", "", t("last answered {time}", { time: clock(a.last) }))] : []));
      const stEl = el("div", "st " + cls, st);
      // a subscription account's windows each, with when they reset, as
      // the Usage page read them (#1833): the figure is the one window
      // routing went by, the others on hover and on the Usage page. Live
      // only: a kept day's requests were weighed by readings long gone.
      // (each by its short name, its whole name on hover: tip; a title is
      // why a remote's read failed)
      const ws = day ? [] : [...(grid ? [] : winParts(w).map((p) => ({ text: p.line, tip: p.text }))), ...remoteWinsOf(w)];
      const figure = !!st && (resting || w.known || w.unlisted || w.noURL || carded);
      if (resting && restTip(a.rest)) stEl.title = restTip(a.rest);
      else if (figure && (ws.length || asOf)) stEl.title = [...ws.map((x) => x.tip || x.text), asOf].filter(Boolean).join("\n");
      else if (readError) stEl.title = readError;
      row.append(name, stEl);
      const balance = keyBalanceCard(w, balanceCards);
      if (balance) row.append(keyBalanceLine(balance));
      if (grid) {
        // one line a window: its short name, a bar, what is used or left,
        // when it resets; each as wide as the widest down the list, so
        // they start (and the reset ends) at one place on every row, kept
        // there when a window has no bar or no reset. Where the row is too
        // narrow for the reset, it goes under, on every row alike. Each in
        // full on hover, with the day and time it resets
        const box = el("div", "wq"), wd = widths.get(w.provider);
        box.style.setProperty("--wk", wd.k + 1 + "ch");
        box.style.setProperty("--wv", wd.v + "ch");
        box.style.setProperty("--wr", wd.r + "ch");
        for (const p of grid) {
          const line = el("div");
          let bar = el("span", "b");
          if (!quotaNoShare(p.x)) {
            bar = el("span", "b quota-track" + (p.x.used >= 90 ? " full" : ""));
            const fi = el("i");
            fi.style.width = quotaFill(p.x) + "%";
            bar.append(fi);
            // how much of its time has gone by, as on Providers (LongC24)
            paceAt(bar, p.x, 1);
          }
          line.append(el("span", "k", p.k), bar, el("span", "v", p.v), el("span", "r", p.r));
          box.append(line);
        }
        box.title = [...grid.map((p) => p.tip), grid[0].q.asOf ? asOfText(grid[0].q) : asOf].filter(Boolean).join("\n");
        row.append(box);
      }
      if (parts.length) {
        const r0 = parts[0][1].rest;
        const part = el("div", "st rest part", `${parts.map(([m]) => m).join(", ")} · ${restSay(r0)}`);
        if (restTip(r0)) part.title = restTip(r0);
        row.append(part);
      }
      // with no figure of its own (a remote's row, an account not read
      // yet), its windows are its one line of what is left, the rest of
      // the line on hover
      if (ws.length && !figure) {
        const line = el("div", "wins");
        line.append(...ws.map((x) => { const e = el("span", "", x.text); if (x.title || x.tip) e.title = x.title || x.tip; return e; }));
        if (ws.length > 1) line.title = ws.map((x) => x.tip || x.text).join("\n");
        row.append(line);
      }
      row.append(tally);
      // the models it answered on hover, with its id: a card says its name,
      // what is left and how it fares (ferock4669, iyou00 on Discord); a
      // provider's one model is already its name
      const mdls = [...a.models].filter((m) => !(w.kind === "provider" && m === w.model));
      const remoteBad = ws.some((x) => x.title);
      const lifts = resting ? (a.rest.key ? [a.rest] : []) : parts.map(([, x]) => x.rest).filter((x) => x.key);
      if (lifts.length) {
        // any rest can be lifted by hand (#1869): a quota, a backoff, a
        // Retry-After, a network blip read as down. It only ends the rest;
        // the vendor refusing again rests it again as before. The vendor
        // wants the account verified (#152), or restricted it until an
        // appeal lifts it (#1849): where, and the way to stop its rest
        // once it is
        const fix = el("div", "fix"), rest = lifts[0];
        if (rest.link) { const b = el("button", "link", t("Verify the account ↗")); b.onclick = () => api("open", { url: rest.link }).catch(() => {}); fix.append(b); }
        const go = el("button", "link", t(rest.why === "restricted" ? "The restriction is lifted — try it again"
          : rest.why === "verify" ? "It's verified — try it again" : "Try now"));
        if (rest.why !== "restricted" && rest.why !== "verify") go.title = t("Ends the rest: the next request asks it again. Refused again, it rests again.");
        go.onclick = async () => {
          try {
            for (const x of lifts) { await api("gateway/unrest", { key: x.key }); liftedAt.set(x.key, Date.now() + skew); }
            render();
          } catch (e) { go.textContent = e.message; }
        };
        fix.append(go);
        row.append(fix);
      }
      if (signIn && !day) {
        let fix = row.querySelector(".fix");
        if (!fix) row.append(fix = el("div", "fix"));
        const again = el("button", "link rt-signin", t("Sign in again"));
        again.onclick = () => signInAgain(w);
        fix.append(again);
      }
      if (w.known && w.balance == null && !grid) {
        const bar = el("div", "bar quota-track"), bi = el("i");
        bi.style.width = fill(w);
        bar.append(bi);
        row.append(bar);
      }
      // one cell each, alike (danzi002 on Discord: "显示的好乱"): its
      // name and a dot for how it is, then one line, what is left or when
      // it is back, in a quiet colour. Red is for what the reader has to
      // do: sign in again, a vendor's restriction or verification, a key
      // failing with no answer. How it fares is that line where it has no
      // other, and on hover, unless it is the reader's to fix.
      const act = signIn || (!a.ok && fails.length > 0) || (resting && (a.rest.why === "restricted" || a.rest.why === "verify"));
      const said = !!st || !!grid || (ws.length > 0 && !figure);
      row.classList.toggle("act", act);
      row.classList.toggle("rest", !act && !!resting);
      row.classList.toggle("on", !act && inUse.get(w.provider) === a);
      row.classList.toggle("said", said && !act);
      name.prepend(el("i", "dot"));
      row.title = w.id + (mdls.length ? "\n" + mdls.join(", ") : "") + (said && !act ? "\n" + [...tally.children].map((e) => e.textContent).join(" · ") : "");
      put(row, false, opened || signIn || resting || parts.length > 0 || remoteBad || (!a.ok && Object.keys(a.fails).length > 0));
    }
    // a long list shows its first ACTS_SHOWN rows and every one kept in
    // sight, with its provider's heading; the rest behind Show N more.
    // A few more alone aren't folded: the button would take their room
    const hide = new Set(), seen = new Set();
    let shown = 0, hidden = 0;
    for (const b of out) {
      const m = meta.get(b);
      if (m.keep) seen.add(m.prov);
      else if (shown < ACTS_SHOWN) { shown += m.n; seen.add(m.prov); } else hide.add(b);
    }
    // a provider's heading, in one block with its first row, goes with
    // the rows of it shown
    for (const b of out) if (hide.has(b) && seen.has(meta.get(b).prov) && meta.get(b).head) hide.delete(b);
    for (const b of hide) hidden += meta.get(b).n;
    if (hidden <= 2) hide.clear();
    // written only when changed: a redraw with nothing new writes nothing
    const unhide = (e, h) => { if (e.hidden !== h) e.hidden = h; };
    unhide(actMore, !hide.size);
    setText(actMore, actsAll ? t("Show fewer") : t("Show {n} more", { n: hidden }));
    setAttr(actMore, "aria-expanded", String(actsAll));
    setText(actUsage, t("View usage"));
    unhide(actUsage, !list.length);
    unhide(actFoot, actMore.hidden && actUsage.hidden);
    // each provider's blocks in one box of its own: in columns, a
    // provider's accounts ran on into the next column under no heading,
    // and the line between providers stood over a column's top (the
    // owner, 11-07: "布局直接崩坏了"). Kept per provider, so a redraw
    // with nothing new moves nothing
    const runs = [];
    for (const b of actsAll ? out : out.filter((b) => !hide.has(b))) {
      const p = meta.get(b).prov, last = runs.at(-1);
      if (last && last.p === p) last.bs.push(b); else runs.push({ p, bs: [b] });
    }
    const boxes = runs.map(({ p, bs }) => {
      let g = provBoxes.get(p);
      if (!g) provBoxes.set(p, (g = el("div", "rt-pgrp")));
      // its heading's block opened into it: each row no deeper than before
      patch(g, bs.flat());
      // hundreds of keys opened (#3164) in one unbroken box would be one
      // column as long as all of them: a long one breaks between its rows
      const long = bs.reduce((x, b) => x + meta.get(b).n, 0) > 12;
      if (g.classList.contains("long") !== long) g.classList.toggle("long", long);
      return g;
    });
    patch(acts, boxes);
    for (const g of boxes) { packSeen.observe(g); if (g.classList.contains("long")) for (const e of g.children) packSeen.observe(e); }
    packActs();
  }

  // signInAgain signs the account of seat w in again, in its provider's
  // editor on the Providers page, where the sign-in's steps are drawn: as
  // the editor's own Sign in again does. Codex's own sign-in (relayed as
  // Codex sent it) is Codex's provider's, its account the one signed in.
  async function signInAgain(w) {
    const own = w.provider === "openai" && w.agent === "codex";
    await toProvider(own ? "codex" : w.provider);
    startSignIn(own ? "codex" : w.agent || w.provider, false, undefined, own ? {} : { user: w.who });
  }

  // keysRow sums a provider's keys up over the requests listed: how many,
  // how many rest now, and what they were tried and answered together
  // The row is kept from one drawing to the next, as the one clicked is
  // held where it is on the screen (app.js) while what's under it opens.
  const keysRows = new Map(); // provider/* (its keys) or provider/@ (its accounts) → its row
  function keysRow(ks, pk, open, n, kind) {
    let row = keysRows.get(pk);
    if (!row) {
      row = el("div", "rt-act rt-keys");
      row.tabIndex = 0;
      row.setAttribute("role", "button");
      const flip = () => {
        keepOpen(pk, row.getAttribute("aria-expanded") !== "true");
        steady(() => renderActs(listed()));
      };
      row.onclick = flip;
      row.onkeydown = (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); flip(); } };
      keysRows.set(pk, row);
    }
    row.classList.toggle("open", open);
    row.setAttribute("aria-expanded", String(open));
    const acct = kind === "account";
    row.title = t(open ? (acct ? "Fold these accounts into one row" : "Fold these keys into one row") : (acct ? "Show each account" : "Show each key"));
    const chev = el("span", "chev");
    chev.append(svg(CHEV, 12, 1.7));
    const name = el("div", "nm");
    name.append(el("b", "", t(acct ? "{n} accounts" : "{n} keys", { n: ks.length })), chev);
    const resting = ks.filter((a) => a.rest && at(a.rest.until) > n).length;
    const st = [];
    if (resting < ks.length) st.push(t("{n} available", { n: ks.length - resting }));
    if (resting) st.push(t("{n} resting", { n: resting }));
    const sum = (f) => ks.reduce((x, a) => x + f(a), 0), fails = {};
    for (const a of ks) for (const [k, v] of Object.entries(a.fails)) fails[k] = (fails[k] || 0) + v;
    const last = Math.max(0, ...ks.map((a) => a.last));
    const tally = el("div", "tally");
    const bad = Object.entries(fails).map(([k, v]) => `${v} ${failWord(k)}`);
    tally.append(
      el("span", "", t("tried {n}", { n: sum((a) => a.tried) })),
      el("span", "ok", t("answered {n}", { n: sum((a) => a.ok) })),
      ...(bad.length ? [el("span", "bad", bad.join(", "))] : []),
      ...(last ? [el("span", "", t("last answered {time}", { time: clock(last) }))] : []));
    // the models they answered are each one's, opened. A cell like each
    // account's: its name, then how many are available and resting; how
    // they fared together is each one's, on hover
    row.classList.toggle("said", true);
    const kids = [name, el("div", "st" + (resting === ks.length ? " rest" : ""), st.join(" · ")), tally];
    // drawn again only when what it says changes
    if (kids.length !== row.children.length || kids.some((k, i) => !k.isEqualNode(row.children[i]))) row.replaceChildren(...kids);
    return row;
  }

  // patch puts a list's new rows in, keeping each old one that is the same
  // (and has no button, whose handler is the new one's): the accounts list
  // emptied and filled again each second (its countdowns) had WebKit scroll
  // the page, a frame at a time, as if the list had been shorter
  function patch(box, rows) {
    const old = [...box.children];
    const same = (r, o) => o && !r.querySelector("button") && r.isEqualNode(o);
    if (old.length === rows.length && rows.every((r, i) => same(r, old[i]))) return;
    rows = rows.map((r, i) => (same(r, old[i]) ? old[i] : r));
    rows.forEach((r, i) => { if (box.children[i] !== r) box.insertBefore(r, box.children[i] || null); });
    while (box.children.length > rows.length) box.lastElementChild.remove();
  }

  // renderAll redraws once a frame, however many trace updates and plays
  // asked for it in between (#308), and not at all while nobody sees the
  // page: coming back into sight redraws it (see resume). A draw the
  // gateway's answers ask for (paced) waits, after one that took long,
  // twice as long as it took, so they never take more than a third of the
  // page's time: with many accounts open and requests several a second,
  // every frame drew the whole page again, and scrolling it stuttered
  // (@shittosurunano on X). Any other draw (the reader's, a quota come
  // in) is the next frame's, a paced one waiting included.
  let drawing = 0, painting = 0, pacing = 0, drawnAt = -1e9, drawCost = 0;
  // settling: the draw that brings the page back in sight is on its way, and
  // the wires are to be drawn as they are, not glided to from what they
  // were out of sight (#9455). settleDone ends it, whatever became of that
  // draw.
  let settling = false;
  const settleDone = () => { settling = false; wires.classList.remove("settle"); };
  function renderAll(paced) {
    if (drawing) return;
    const wait = paced ? Math.min(250, drawnAt + 3 * drawCost - performance.now()) : 0;
    if (wait > 8) { if (!pacing) pacing = setTimeout(() => { pacing = 0; renderAll(); }, wait); return; }
    clearTimeout(pacing); pacing = 0;
    drawing = requestAnimationFrame(drawAll);
  }
  // paintNumbers: a reply's running numbers, in its row and on the stage,
  // once a frame; a whole draw on its way paints them too
  function paintNumbers() {
    if (painting || drawing) return;
    painting = requestAnimationFrame(() => {
      painting = 0;
      if (drawing || !shown()) return;
      render();
      // a row holds its route as last drawn: the one sent since, numbers
      // and all, is the one painted (and picked, clicked)
      if (!day) for (const [id, x] of reqRows) { const r = routes.get(id); if (r && x.r && !x.r.done) x.r = r; }
      livePaint();
    });
  }
  function drawAll() {
    drawing = 0;
    if (!shown()) { settleDone(); return; }
    const t0 = performance.now();
    render(); renderLog(); renderHist();
    drawnAt = performance.now();
    drawCost = drawnAt - t0;
    // resume()'s draw is done. The class stays on through this frame — it is
    // what the frame's own style is worked out with — and comes off in the
    // next one, by which the wires are already drawn as they are and only
    // their next change glides.
    if (settling) requestAnimationFrame(settleDone);
  }
  const newest = () => (day ? past : [...routes.values()]).filter(matchesPurpose).reduce((a, b) => (!a || b.id > a.id ? b : a), null);
  // told: the request the live card tells of. Following the newest, with
  // several agents or conversations sending at once, the card jumped from
  // one to the next on every update, and to "not routed yet" for each new
  // one (qiang2040 on Discord: "狂闪"). It stays on the request it tells
  // of until that one is done, and a newer one routing hasn't picked for
  // yet doesn't take it from one that was routed.
  function told() {
    const n = newest(), c = cur && !day && routes.get(cur.id);
    if (!c || !n || c.id === n.id || !matchesPurpose(c)) return n;
    if (!c.done) return c;
    return n.done || n.tries.length || !c.tries.length ? n : c;
  }

  // ---------- playing a request ----------

  const flying = new Map(); // packet → { id: the row it is at, agent }

  // A magpie, drawn to fly: facing right, the dot it carries at the tip
  // of its beak where the flight puts it; its wings beat from the shoulder.
  const FLIER = '<g class="rt-lift"><g transform="scale(1.2) translate(-6.5 3.2)">'
    + '<path class="wing far" d="M-14.5 -3.4C-16.5 -9.5 -14.2 -15 -8.6 -18.6C-9.4 -12.6 -9.6 -7.4 -9.2 -3.2Z"/>'
    + '<path class="tail" d="M-31.5 3.1L-18.6 -1.8L-17.4 1.2L-30.8 4.6Z"/>'
    + '<ellipse class="body" cx="-12.2" cy="-1.4" rx="7.6" ry="3.9"/>'
    + '<ellipse class="belly" cx="-12.8" cy="0.4" rx="4.3" ry="1.6"/>'
    + '<circle class="body" cx="-4.9" cy="-3.7" r="3.1"/>'
    + '<path class="body" d="M-2.3 -4.8L1.4 -3.3L-2.3 -2.2Z"/>'
    + '<g class="wing near"><path d="M-15.6 -3.2C-17.8 -10.2 -15.2 -16.4 -8.4 -20.4C-9.3 -13.6 -9.4 -7.8 -8.8 -2.8Z"/>'
    + '<path class="bar" d="M-14.6 -5.6C-15.4 -10.4 -13.8 -14.4 -10.4 -17.2"/></g>'
    + "</g></g>";

  // While the reader scrolls, the magpies are tucked away (not drawn,
  // their wings still) and fly on with their dots once the scroll stops:
  // with dozens of requests under way, each one's magpie beat its wings in
  // every frame, and scrolling through the accounts the page stuttered
  // and flashed (@shittosurunano on X: 喜鹊飞出的时候 页面来回闪烁). A
  // request made then gets its magpie all the same: left out, two in three
  // requests made while scrolling never got one (unscientific-9 on
  // Discord: 发出了请求但是没有喜鹊飞出). Tucking only the ones made during
  // the scroll left the ones already up drawn, three times as many with
  // every request given one, and in Edge on Windows the frames over 33ms
  // while scrolling went from 16 and 39 to 127 and 116 (of ~870).
  // With the sky full, the newest request's magpie flies all the same,
  // and the one longest in the air lets go of its dot and flies off: left
  // out, the newest went without, and with requests coming every 90ms
  // the magpies looked to vanish at random (unscientific-9 on Discord).
  // One flying off has let go: it isn't counted.
  const ALOFT = 8, SCROLLED = 300;
  const aloft = new Set(); // the magpies carrying, the oldest first
  function bird(kind) {
    if (!shown()) return null;
    for (const b of aloft) if (!b.isConnected) aloft.delete(b);
    if (aloft.size >= ALOFT) away(aloft.values().next().value, true);
    const g = document.createElementNS(NS, "g");
    // with motion reduced the magpie doesn't fly or beat its wings: it fades
    // in where the dot is put and fades out (routing.css .calm)
    g.setAttribute("class", "rt-flier " + kind + (still() ? " calm" : ""));
    g.innerHTML = FLIER;
    sky.appendChild(g);
    aloft.add(g);
    return g;
  }
  // tuck hides the magpies as a scroll starts; untuck draws them again
  // once it has stopped for SCROLLED
  let untuckAt = 0;
  function tuck() {
    if (untuckAt) return;
    sky.classList.add("tucked");
    untuckAt = setTimeout(untuck, SCROLLED);
  }
  function untuck() {
    const left = SCROLLED - (performance.now() - scrollAt);
    if (left > 0) { untuckAt = setTimeout(untuck, left); return; }
    untuckAt = 0;
    sky.classList.remove("tucked");
  }
  // off it goes, up and away, once it has let go of the dot
  // (now: making room for a newer one, it goes at once)
  function away(b, now) {
    if (!b || b._off) return; // on its way already
    b._off = true;
    aloft.delete(b);
    // a calm one has been put down, not flown: it stays a while to be seen
    // one not kept is away at once: with its class a frame late, a frame
    // could show more than ALOFT carrying, the ones let go among them
    const wait = b.classList.contains("calm") && !now ? 700 : 0;
    if (wait) setTimeout(() => b.classList.add("away"), wait);
    else b.classList.add("away");
    setTimeout(() => b.remove(), wait + 450);
  }
  // coin: what a route of a routing group saved, floating up from its
  // agent as the answer comes home (the owner, 12-04: 一旦检测到这个路由行为
  // 导致省钱了，就会有一个金钱飘出来): its cost against the same calls on the
  // group's priciest member (r.alone, the gateway's routeAlone). Nothing
  // for a route that saved nothing, or isn't priced whole.
  function coin(r, A) {
    const saved = r.priced && r.alone > 0 ? r.alone - (r.cost || 0) : 0;
    if (!(saved >= 1e-4) || !A || !shown()) return null;
    const at = tip(A.wire, false)();
    if (!at) return null;
    const g = document.createElementNS(NS, "g");
    g.setAttribute("class", "rt-coin" + (still() ? " calm" : ""));
    g.setAttribute("transform", `translate(${at.x.toFixed(1)} ${(at.y - 10).toFixed(1)})`);
    const up = document.createElementNS(NS, "g");
    up.setAttribute("class", "rt-coin-up");
    const face = document.createElementNS(NS, "g");
    face.setAttribute("class", "face");
    face.innerHTML = '<circle r="7.5"/><circle class="rim" r="5.6"/><text class="sign" y="3.2">$</text>';
    const say = document.createElementNS(NS, "text");
    say.setAttribute("class", "amt");
    say.setAttribute("x", 12);
    say.setAttribute("y", 3.8);
    say.textContent = t("Saved {cost}", { cost: fmtCost({ cost: saved, unpriced: 0 }, routeProvider(r)) });
    up.append(face, say);
    g.append(up);
    sky.appendChild(g);
    setTimeout(() => g.remove(), 1900);
    return g;
  }
  function packet() {
    const dot = document.createElementNS(NS, "circle");
    dot.setAttribute("r", 4.5);
    dot.setAttribute("class", "pkt");
    dot.setAttribute("visibility", "hidden"); // until a flight puts it somewhere
    sky.appendChild(dot);
    return dot;
  }

  // play: one magpie carries the request from the agent through magpie to
  // who routing put first, and lets it go there while it answers; another
  // picks up the answer and brings it back — a failure only as far as
  // magpie, where the first takes the request on to the next.
  async function play(id, synced) {
    const routes = src(); // a replay's, if it is one
    let r = routes.get(id);
    const g = gen;
    if (!r) { if (playing.get(id) === g) playing.delete(id); return; } // let go of already
    playing.set(id, g);
    // live, it flies, and the card stays on the request it tells of
    cur = rp ? r : told() || r;
    if (!synced) sync();
    if (cur.id === r.id) {
      say(affWhy(r, true) || ruleWhy(r, true) || firstWhy(r));
      const aside = asides(r).find((s) => s);
      if (aside) say(aside, true);
    }
    renderAll(true);
    const who = srcOf(r);
    let A = agents.get(who);
    // an agent past the stage's four (staged) isn't drawn: its request is
    // listed, not flown
    if (!A) {
      if (playing.get(id) === g) playing.delete(id);
      return;
    }
    const dot = packet();
    dot.style.setProperty("--agent", hueOf(srcOf(r)));
    // from: where in magpie the dot is, once it is — the way it came in
    let carrier = bird("req"), from = null, back = null;
    // rt: the route as the gateway has it now — or, dropped from what it
    // keeps, as it was last, over
    const rt = () => routes.get(id) || { ...r, done: true, tries: r.tries.map((x) => ({ ...x, done: true })) };
    // the agent's node, the seat's row and the wires to them as the stage
    // has them now: one built again (a request picked) has new ones
    const agentNow = () => agents.get(who) || A;
    const legsIn = () => { const a = agents.get(who); return a ? [{ p: a.wire }] : []; };
    const wiresNow = (seat) => { const w = shownRow(seat); return w ? wiresTo(w) : []; };
    try {
      tick(A.node);
      if (!r.tries.length) { // routing hasn't picked yet: to magpie, to wait there
        await fly(dot, carrier, [{ p: A.wire }], 620);
        rest(dot, legsIn);
        from = () => { const a = agents.get(who); return a ? tip(a.wire, true)() : null; };
        tick(hub);
      }
      for (let i = 0; g === gen; ) {
        r = rt();
        if (!routes.has(id)) break;
        A = agentNow();
        if (i >= r.tries.length) {
          if (r.done) break;
          await until(() => g !== gen || rt().tries.length > i || rt().done);
          continue;
        }
        const seat = tryseat(r, r.tries[i]);
        let row = shownRow(seat); // a folded key's fold
        if (!row) { i++; continue; }
        flying.set(dot, { id: seat, agent: srcOf(r) });
        if (!carrier) carrier = bird("req");
        if (from) tick(hub);
        const ws = wiresTo(row);
        const out = [via(from || tip(A.wire, true), tip(ws[0], false)), ...ws.map((p) => ({ p }))];
        await fly(dot, carrier, from ? out : [{ p: A.wire }, ...out], from ? 900 : 1400);
        if (g !== gen) break;
        // let go at the account: it waits there while it answers
        away(carrier);
        carrier = null;
        dot.classList.add("held");
        heldG.appendChild(dot);
        holds.add(dot);
        rest(dot, () => wiresNow(seat).map((p) => ({ p })));
        slowMove();
        await until(() => g !== gen || rt().tries[i].done);
        holds.delete(dot);
        sky.appendChild(dot);
        if (g !== gen) break;
        r = rt();
        if (!routes.has(id)) break;
        const tr = r.tries[i];
        dot.classList.remove("held");
        row = shownRow(seat) || row;
        A = agentNow();
        if (tryOk(tr)) {
          // the reply's tokens are counted once the route is done
          await until(() => g !== gen || rt().done);
          if (g !== gen) break;
          r = rt();
          say(answered(r, i), true);
          renderAll(true);
          dot.classList.add("back");
          dot.setAttribute("r", 4);
          back = bird("res");
          row = shownRow(seat) || row; A = agentNow();
          await fly(dot, back, home(row, A), 1400);
          flying.delete(dot);
          away(back);
          tick(A.node);
          if (g === gen) coin(rt(), agentNow());
          break;
        }
        // the tag stands over the row's top edge, so the row is drawn whole
        // (lift, routing.css) while it shows and as it fades: the shake's
        // .hit ends at .45s, and with it the tag's top was cut for the rest
        // of its 1.8s (yuancjun on Discord). A failure again on the row
        // starts the 1.8s over
        rerun(row.li, "hit", "rthit"); row.li.classList.add("tagged", "lift");
        row.tg.textContent = `${tr.status} · ${failWord(tr.fail, tr.rest)}`;
        clearTimeout(tagFor.get(row.li));
        tagFor.set(row.li, setTimeout(() => {
          row.li.classList.remove("tagged");
          tagFor.set(row.li, setTimeout(() => { if (!unlift) return row.li.classList.remove("lift"); unlift.unobserve(row.li); unlift.observe(row.li); }, 300));
        }, 1800));
        say(tryWhy(r, i));
        renderAll(true);
        dot.classList.add("back", "err");
        back = bird("res");
        if (!tr.rest && !tr.credits && (!tr.again || tr.gone)) { // that was the answer: the agent gets the error, or has gone
          await fly(dot, back, home(row, A), 1350);
          flying.delete(dot);
          away(back);
          tick(A.node);
          break;
        }
        // back to magpie, which hands the request on to the next: it waits
        // there for it, a minute when the try is put off that long
        await fly(dot, back, [...wiresTo(row)].reverse().map((p) => ({ p, rev: true })), 620);
        flying.delete(dot);
        away(back);
        dot.classList.remove("back", "err");
        rest(dot, () => [...wiresNow(seat)].reverse().map((p) => ({ p, rev: true })));
        from = () => { const w = wiresNow(seat)[0]; return w ? tip(w, false, true)() : null; };
        i++;
      }
    } finally { // however it ended, nothing of it stays behind
      away(carrier);
      away(back);
      flying.delete(dot);
      holds.delete(dot);
      rests.delete(dot);
      dot.remove();
      if (playing.get(id) === g) playing.delete(id);
      renderAll(true);
    }
  }

  // home: from an account back through magpie to the agent
  const home = (row, A) => {
    const ws = wiresTo(row);
    return [...[...ws].reverse().map((p) => ({ p, rev: true })), via(tip(ws[0], false, true), tip(A.wire, true, true)), { p: A.wire, rev: true }];
  };

  // stopPlays ends whatever is flying: each play sees its gen gone and
  // clears up after itself
  function stopPlays() {
    gen++; flying.clear(); holds.clear(); rests.clear(); playing.clear();
    for (const p of sky.querySelectorAll(".pkt, .rt-flier, .rt-coin")) p.remove();
    wake();
  }

  // ---------- replay ----------

  // replay plays kept requests again as they happened, from the trace the
  // gateway kept: each at its time, each try as long as it took, and the
  // stage — every agent, account, rest and sentence — as it was then. A
  // wait longer than GAP is cut to GAP, so a minute's answer or a quiet
  // hour doesn't hold it up; the clock over the stage still tells the time
  // it is replaying, running fast through what was cut.
  const GAP = 1800, LEAD = 500;
  const ends = (r) => Math.max(at(r.time) + (r.ms || 0), ...r.tries.map((tr) => at(tr.start) + (tr.ms || 0)));
  function replay(list, back) {
    list = list.filter((r) => r.done).sort((a, b) => a.id - b.id);
    if (!list.length) return;
    const all = [];
    for (const r of list) { all.push(at(r.time), ends(r)); for (const tr of r.tries) all.push(at(tr.start), at(tr.start) + (tr.ms || 0)); }
    const ts = [...new Set(all)].sort((a, b) => a - b), vs = [];
    let v = 0;
    ts.forEach((x, i) => { if (i) v += Math.min(x - ts[i - 1], GAP); vs.push(v); });
    const vOf = (x) => vs[ts.indexOf(x)];
    const plan = list.map((r, i) => ({ r, n: i + 1, s: vOf(at(r.time)), e: vOf(ends(r)),
      tries: r.tries.map((tr) => ({ s: vOf(at(tr.start)), e: vOf(at(tr.start) + (tr.ms || 0)) })) }));
    const speed = rp?.speed || 1;
    rp = null; // the old one, if one was playing, stops here
    stopPlays();
    pinned = null;
    rp = { routes: new Map(), plan, ts, vs, v: -LEAD, total: v, speed, back: back || null, t: performance.now(), real: ts[0] - LEAD };
    rTrack.replaceChildren(rHead, ...plan.map((g) => {
      const m = el("i", "rp-mark");
      m.style.left = (g.s / (v || 1)) * 100 + "%";
      m.style.setProperty("--agent", hueOf(srcOf(g.r)));
      m.title = `${clock(g.r.time)} · ${callerName(g.r)} · ${g.r.model}`;
      g.mark = m;
      return m;
    }));
    rbar.hidden = false;
    renderAll();
    requestAnimationFrame(step);
  }
  // ghost is a request as it was v into the replay
  function ghost(g, v) {
    const tries = [];
    g.r.tries.forEach((tr, i) => {
      const x = g.tries[i];
      if (x.s <= v) tries.push(x.e <= v ? tr : { ...tr, done: false, status: 0, rest: null, again: false });
    });
    return { ...g.r, tries, done: g.e <= v };
  }
  // realAt is the time it was v into the replay, and how much faster than
  // time it runs there
  function realAt(p, v) {
    const { ts, vs } = p;
    if (v <= 0) return [ts[0] + v, 1];
    for (let k = 1; k < ts.length; k++) {
      if (v > vs[k]) continue;
      const dv = vs[k] - vs[k - 1], dt = ts[k] - ts[k - 1];
      return [dv ? ts[k - 1] + (v - vs[k - 1]) * dt / dv : ts[k], dv ? dt / dv : 1];
    }
    return [ts[ts.length - 1], 1];
  }
  const same = (a, b) => a.done === b.done && a.tries.length === b.tries.length && a.tries.every((x, i) => x.done === b.tries[i].done);
  function step(ts) {
    const p = rp;
    if (!p) return;
    p.v += Math.min(ts - p.t, 250) * p.speed; // a replay out of sight waits
    p.t = ts;
    let fast;
    [p.real, fast] = realAt(p, p.v);
    let moved = false;
    for (const g of p.plan) {
      if (g.s > p.v) continue;
      const was = p.routes.get(g.r.id), is = ghost(g, p.v);
      if (was && same(was, is)) continue;
      p.routes.set(g.r.id, is);
      moved = true;
      if (!was) play(g.r.id);
    }
    wake();
    // as the gateway's own trace would: a try begun or ended shows at once
    if (moved) { if (cur && p.routes.has(cur.id)) cur = p.routes.get(cur.id); renderAll(); }
    replayBar(p, fast);
    if (p.v > p.total && !playing.size) { endReplay(); return; }
    requestAnimationFrame(step);
  }
  function replayBar(p, fast) {
    const d = new Date(p.real);
    rClock.textContent = d.toLocaleTimeString(intlLang(), { hour: "2-digit", minute: "2-digit", second: "2-digit", ...hourClock() }) + "." + Math.floor(d.getMilliseconds() / 100);
    const day = d.toDateString() === new Date().toDateString() ? t("today") : d.toLocaleDateString(intlLang(), { weekday: "short", month: "short", day: "numeric" });
    setText(rDay, day);
    // a quiet stretch cut short: the clock runs fast through it, whatever
    // the speed picked
    const skip = fast > 1.5 ? t("skipping a quiet stretch · clock {n}×", { n: Math.round(fast) }) : "";
    // written only when it changes: WebKit sends no click to a button whose
    // text was replaced between the press and the release, and this runs
    // every frame, so Stop and the speed did nothing when clicked
    setText(rSkip, skip);
    setText(rSpeed, t("{n}× speed", { n: p.speed }));
    setText(rStop, t("Stop replay"));
    setText(rTop.firstChild, t("Replaying"));
    rHead.style.left = Math.max(0, Math.min(100, (p.v / (p.total || 1)) * 100)) + "%";
    // the requests in flight at this moment of the replay, else the last one
    const on = p.plan.filter((g) => playing.has(g.r.id) || (p.routes.has(g.r.id) && !p.routes.get(g.r.id).done));
    const shown_ = on.length ? on : p.plan.filter((g) => p.routes.has(g.r.id)).slice(-1);
    for (const g of p.plan) g.mark.classList.toggle("on", on.includes(g));
    const key = shown_.map((g) => g.r.id + ":" + p.routes.get(g.r.id)?.tries.length + ":" + p.routes.get(g.r.id)?.done).join(",") + (shown_.length ? "" : "-");
    if (rWhat.dataset.key === key) return;
    rWhat.dataset.key = key;
    rWhat.replaceChildren(...(shown_.length ? shown_.map((g) => {
      const r = p.routes.get(g.r.id) || g.r, row = el("div", "rp-req" + (on.includes(g) ? " on" : ""));
      const sw = el("i", "ag");
      sw.style.setProperty("--agent", hueOf(srcOf(r)));
      const [said] = outcome(r);
      row.append(el("span", "rp-n", t("request {i} of {n}", { i: g.n, n: p.plan.length })), sw,
        el("b", "", whoText(r, computerOf(r))), el("code", "mdl", r.model), ...rowTags(r), el("span", "rp-to", "→ " + said),
        el("span", "rp-at", t("sent {time}", { time: new Date(r.time).toLocaleTimeString(intlLang(), { hour: "2-digit", minute: "2-digit", second: "2-digit", ...hourClock() }) })));
      row.onclick = () => { cur = r; renderLog(); };
      return row;
    }) : [el("span", "rp-wait", t("starting…"))]));
  }
  // seek plays the replay on from where on its track was clicked
  function seek(frac) {
    const p = rp;
    if (!p) return;
    const v = Math.max(0, Math.min(1, frac)) * p.total;
    stopPlays(); // the flights end; the replay goes on
    p.v = v; p.t = performance.now(); p.routes.clear();
    for (const g of p.plan) if (g.s <= v) p.routes.set(g.r.id, ghost(g, v));
    // one in flight there flies on from where it was; the rest are done
    for (const g of p.plan) if (p.routes.has(g.r.id) && !p.routes.get(g.r.id).done) play(g.r.id);
    const last = [...p.routes.values()].pop();
    if (last) { cur = last; sync(true); }
    rWhat.dataset.key = "";
    renderAll();
  }
  function endReplay(stop) {
    const p = rp;
    if (!p) return;
    rp = null;
    rbar.hidden = true;
    if (stop) stopPlays();
    const b = p.back && (routes.get(p.back.id) || (day && past.find((x) => x.id === p.back.id)));
    pinned = b || null;
    cur = b || newest();
    if (cur) { sync(true); renderAll(); }
    else empty();
  }
  rSpeed.onclick = () => { if (rp) { rp.speed = rp.speed >= 8 ? 1 : rp.speed * 2; replayBar(rp, 1); } };
  rStop.onclick = () => endReplay(true);
  rTrack.onclick = (e) => { const b = rTrack.getBoundingClientRect(); seek((e.clientX - b.left) / b.width); };

  // ---------- the loop ----------

  // pose puts a flight's dot e of the way along, and its magpie with it,
  // heading the way it flies — turned about to fly left, tilted no more
  // than a bird banks
  function pose(tr, e) {
    for (const l of tr.legs) if (l.j) l.j();
    const lens = tr.legs.map((l) => pathLength(l.p));
    const total = lens.reduce((a, b) => a + b, 0);
    const point = (d) => {
      d = Math.max(0, Math.min(total, d));
      let i = 0;
      // a leg not laid out has nowhere to be on: passed over
      while (i < lens.length - 1 && (d > lens[i] || !lens[i])) { d -= lens[i]; i++; }
      const l = tr.legs[i];
      return pointAt(l.p, l.rev ? lens[i] - d : d);
    };
    // nowhere to be (its wires gone from the stage, or not laid out yet):
    // not drawn, rather than left where they were
    if (!total) {
      setAttr(tr.dot, "visibility", "hidden");
      if (tr.bird) setAttr(tr.bird, "visibility", "hidden");
      return;
    }
    // every wire ends at a card, and the sky is under the cards: a flight
    // starts and ends a dot clear of them, so a dot held at its seat or
    // waiting at magpie is seen whole
    const edge = Math.min(6, total / 4), d = edge + e * (total - 2 * edge), pt = point(d);
    setAttr(tr.dot, "cx", String(pt.x));
    setAttr(tr.dot, "cy", String(pt.y));
    tr.dot.removeAttribute("visibility");
    const b = tr.bird;
    if (!b) return;
    b.removeAttribute("visibility");
    const p0 = point(d - 3), p1 = point(d + 3);
    let vx = p1.x - p0.x, vy = p1.y - p0.y;
    if (Math.abs(vx) + Math.abs(vy) < .01) { vx = b._vx ?? (tr.legs[0].rev ? -1 : 1); vy = 0; }
    b._vx = vx;
    const aim = Math.max(-24, Math.min(24, Math.atan2(vy, Math.abs(vx)) * 180 / Math.PI));
    b._a = b._a === undefined || b._flip !== (vx < 0) ? aim : b._a + (aim - b._a) * .12;
    b._flip = vx < 0;
    b.setAttribute("transform", `translate(${pt.x.toFixed(1)} ${pt.y.toFixed(1)}) scale(${b._flip ? -1 : 1} 1) rotate(${b._a.toFixed(1)})`);
  }

  // resume: the page back in sight — another tab left, the window shown
  // again, or frames not drawn for a while (a hidden or covered window
  // draws none, and may not say it is hidden). What was flying then is
  // stale: it ends, the stage is drawn as it is now, and only the requests
  // still under way fly (#302).
  const LIVE = 4;
  const underWay = () => pinned || day ? [] : [...src().values()].filter((r) => !r.done && matchesPurpose(r)).sort((a, b) => a.id - b.id).slice(-LIVE);
  function resume() {
    stopPlays();
    if (!loaded) return;
    if (!pinned && !rp) cur = told();
    // The wires are drawn as they are now, not as they were when the page
    // went out of sight. A wire's rest ends by its time alone and render()
    // runs only in sight, so a rest that ran out meanwhile took its wire's
    // .45 away in the very draw that showed the page again: the wire was
    // painted faded and glided up to full, as if routing had just lit it
    // (#9455: a group's edge faint, then more visible, on each switch to
    // Routing). This draw sets no transition (routing.css .settle) and the
    // class is off again once it is drawn (drawAll), so a change made while
    // the page is in sight still glides.
    settling = true;
    wires.classList.add("settle");
    if (cur) sync("back");
    else empty();
    for (const r of underWay()) play(r.id);
    renderAll();
  }
  // the loop runs only while the page is the one in sight: out of sight it
  // is not scheduled at all, so a hidden Routing page — the window hidden,
  // another view picked, another tab open — asks for no frames forever
  // (#302's other half). Shown again, start() resumes it, and resume()
  // draws the page as it is now. The requests that came meanwhile are
  // listed by the poll, which never stops. In sight, it runs only while
  // the stage is busy, and kick() wakes it (#2827).
  function frame(ts) {
    ticking = 0;
    const vis = shown();
    if (vis && (!seen || ts - lastFrame > 1000)) resume();
    seen = vis;
    lastFrame = ts;
    if (vis) {
      const now_ = trips; trips = [];
      for (const tr of now_) {
        if (tr.g !== gen) { tr.res(); continue; }
        const k = tr.ms ? Math.min(1, Math.max(0, (ts - tr.t0) / tr.ms)) : 1;
        // the sky tucked away while the page scrolls: nothing is drawn, so
        // nothing is measured along the wires either; it flies on in time
        // and is posed where it is by then once the page stops
        if (untuckAt && k < 1) { trips.push(tr); continue; }
        try {
          pose(tr, (1 - Math.cos(Math.PI * k)) / 2); // eased in and out, as a bird glides to land
        } catch { tr.res(); continue; } // one that can't be flown ends, and the rest fly on
        if (k >= 1) tr.res(); else trips.push(tr);
      }
      // rows sliding: the wires follow them by slid(); once they are all
      // where they go, laid out once more for real
      if (slides.size) {
        sliding = true;
        layout(true);
      } else if (sliding) { sliding = false; layout(); }
      if (capQ.length && ts - capAt > capGap()) show(capQ.shift());
    } else pause();
    if (vis && !ticking) {
      if (moving()) ticking = requestAnimationFrame(frame);
      else if (capQ.length) capLater();
    }
  }
  function pause() {
    if (ticking) cancelAnimationFrame(ticking);
    ticking = 0;
    clearTimeout(capTimer); capTimer = 0;
    seen = false;
    endReplay(true);
    leftPick();
    for (const tr of trips) tr.res();
    trips = [];
    // a slide out of sight is over: resume() lays the rows out as they are
    for (const s of [...slides.values()]) s.a.finish();
    slides.clear();
    sliding = false;
    wake();
    if (capQ.length) { show(capQ[capQ.length - 1]); capQ = []; }
  }
  // Visibility events can arrive after the browser has suspended frames, so
  // finish hidden work here too. The first visible frame alone owns resume.
  function start() {
    slowMove();
    const waking = !!sightWait; // the poll waited: it reads what came meanwhile
    inSightAgain();
    countdown();
    if (!shown()) { pause(); return; }
    loadCallerKeys();
    backToPick(!waking);
    kick();
  }
  // A pick holds the stage while the reader is with it (and #1389 lets it
  // go once it has left the list). Gone from the page — another app,
  // another page, the window hidden — and back to requests that came
  // meanwhile, the reader comes back to live, not to a pick they may well
  // have forgotten: a 16:36 request the agent had canceled held the stage
  // at 17:09 while the list under it filled with newer ones (未寒 on
  // Discord, 10-28). Back to none, the pick stays.
  let awayAt = 0, blurred = false; // the newest request when the reader left a pick; 0 while with it
  function leftPick() {
    if (pinned && !day && !rp && !awayAt) awayAt = newest()?.id || 1;
  }
  // backToPick: the reader is back; done, it was the last word on this
  // time away (the poll may still be reading what came meanwhile)
  function backToPick(done) {
    if (!awayAt || blurred || !shown() || !loaded) return;
    const was = awayAt;
    if (done) awayAt = 0;
    if (!pinned || day || rp || !((newest()?.id || 0) > was)) return;
    awayAt = 0;
    pinned = null;
    followListed();
  }
  // in sight again: the view picked, the window shown, another tab left,
  // the window covered and drawing frames once more
  new MutationObserver(start).observe($("#view-routing"), { attributes: true, attributeFilter: ["hidden"] });
  document.addEventListener("visibilitychange", start);
  window.addEventListener("blur", () => { blurred = true; leftPick(); });
  window.addEventListener("focus", () => { blurred = false; start(); });
  // countdowns tick once a second, only while the page is in sight: a
  // tick with nothing to draw wakes the web content process all the same
  // (#3185), so out of sight there is none until start() sees it again
  let second = 0;
  function countdown() {
    if (!shown()) { clearInterval(second); second = 0; return; }
    second ||= setInterval(() => { if (!shown()) return countdown(); if (!pinned && loaded && cur) sync(); render(); renderActs(listed()); groupsReadAgain(); livePaint(); }, 1000);
  }
  countdown();

  function offline(msg) {
    off.textContent = msg;
    off.hidden = !msg;
    for (const e of [top, stage, foot, log]) e.hidden = !!msg;
    more.hidden = !!msg;
  }

  function empty() {
    if (!shown()) return; // resume() empties it in sight, as sync
    offline("");
    what.replaceChildren(el("b", "", t(purpose.length || day ? "No requests match these filters." : "Waiting for a request")));
    mode.textContent = t("Send one from any agent routed through magpie and it plays here as it happens: who routing put first and why, each try, and what each answered.");
    for (const a of agents.values()) a.wire.remove();
    agents.clear();
    const a = agentNode("");
    a.ic.replaceChildren(icon("generic"));
    a.name.textContent = t("your agent");
    a.sub.textContent = "";
    srcs.replaceChildren(a.node);
    for (const row of rows.values()) row.wire.remove();
    rows = new Map();
    for (const s of subs.values()) s.wire.remove();
    subs.clear();
    for (const f of folds.values()) f.wire.remove();
    folds.clear();
    builtFrom = [];
    chip.hidden = true;
    headOf = null;
    hubText();
    win = null; laid = []; gapOf = new Map();
    list.replaceChildren(el("li", "idle", t(purpose.length || day ? "No requests match these filters." : "No request yet")));
    // the mode line above already says what plays here; a caption saying
    // it again was one more line to read (yujezhang on X, 11-10)
    capQ = [];
    cap.textContent = ""; cap.removeAttribute("title");
    log.hidden = true;
    renderHist(); // none live, but the days the history keeps are still there to look at
    layout();
  }

  // the live dots beside "Routing" pulse while a request is under way,
  // and rest when none is: an endless pulse repainted the head every
  // frame, which without a GPU is a renderer's whole core (#2827)
  const anyLive = () => loaded && mine && [...routes.values()].some((r) => !r.done);
  function liveDots() {
    const on = anyLive();
    for (const d of document.querySelectorAll(".rt-livedot")) d.classList.toggle("on", on);
  }

  // the trace is asked for only while the page or the tray panel's Routing
  // tab is in sight: a hidden page held a long-poll open and was answered
  // on every change, 4 to 8 times a second under traffic, for nothing it
  // drew. Out of sight it asks nothing; in sight again it asks once for all
  // that changed meanwhile, and plays only the requests still under way
  const inSight = () => !document.hidden && (shown() || !!(pBox && pShown()));
  let heard = false, sightWait = null, caught = false, restSaid = "";
  function inSightAgain() {
    if (sightWait && inSight()) { const go = sightWait; sightWait = null; go(); }
  }
  async function poll() {
    for (;;) {
      if (heard && !inSight()) {
        await new Promise((r) => { sightWait = r; });
        caught = true;
      }
      try {
        const res = await fetch(`api/gateway/trace?after=${seq}${loaded ? "&wait=1" : ""}${owners === null ? "" : "&owners=" + owners}`);
        const d = await res.json();
        heard = true;
        owners = d.owners ?? null;
        noteAccounts(d);
        noteLifted(d.lifted);
        skew = at(d.now) - Date.now();
        mine = d.mine;
        // another magpie took the gateway over (#2606): its routes and seq
        // are its own, so the page starts again from its whole trace
        const fromOther = loaded && (d.by?.pid || 0) !== (by?.pid || 0);
        by = d.by || null;
        if (fromOther) { routes.clear(); seq = 0; loaded = false; hubText(); continue; }
        hubText();
        traceTotals = d.totals || traceTotals;
        if (!mine) {
          const gw = providers?.gateway;
          offMsg = !gw?.running ? "The gateway isn't running, so nothing is routed."
            : gw.window ? "Another magpie serves the gateway; its routing plays live in that magpie's window."
            // magpie serve: its routing isn't shown anywhere
            : "The gateway is served by a magpie without a window (magpie serve), so its routing can't be watched. Stop it and let this magpie serve the gateway to see routing live.";
          offline(pinned ? "" : t(offMsg));
          loaded = false;
          renderPanel();
          liveDots();
          await new Promise((r) => setTimeout(r, 5000));
          continue;
        }
        if (d.seq < seq) routes.clear(); // the gateway started over
        // routes sent again (named by a listing come since) are not new
        const was = d.seq < seq ? 0 : seq;
        seq = d.seq;
        const first = !loaded;
        let fresh = [];
        // only the numbers of replies under way moved (liveOnly): what is
        // drawn of them is painted in place, not the page again
        const rest = JSON.stringify([d.totals ?? null, d.lifted ?? null, d.by ?? null]);
        let numbers = !first && !caught && rest === restSaid;
        restSaid = rest;
        const had = routes.size, moved = [];
        for (const r of d.routes) {
          const old = routes.get(r.id);
          if (!old && !first && r.seq > was) fresh.push(r.id);
          routes.set(r.id, whole(r));
          // numbers grown a digit or a unit (999 B, 1.0 KiB) can want their
          // column wider (shapes): the list is measured and drawn again
          if (numbers && (!liveOnly(old, r) || liveShape(old) !== liveShape(r))) moved.push(r.id);
        }
        // one heard of as under way that the gateway has let go of since
        // (finished and trimmed while the page was out of sight) is not
        // under way forever: the gateway lists every id it still keeps
        if (Array.isArray(d.ids)) {
          const kept = new Set(d.ids);
          for (const [id, r] of routes) if (!r.done && !kept.has(id)) routes.delete(id);
        }
        for (const id of [...routes.keys()].sort((a, b) => a - b).slice(0, -60)) routes.delete(id);
        // with more than 60 under way, the oldest are sent again each time
        // and let go of again here at once: neither new nor moved
        fresh = fresh.filter((id) => routes.has(id));
        if (moved.some((id) => routes.has(id))) numbers = false;
        if (routes.size !== had) numbers = false; // one gone: the list is another
        const back = caught;
        caught = false;
        loaded = true;
        offMsg = "";
        renderPanel(first || d.routes.some((r) => r.done));
        liveDots();
        // a request done is a day's count grown: heard of now and then
        if (first || (d.routes.some((r) => r.done) && performance.now() - daysAt > 15e3)) { daysAt = performance.now(); loadDays(); }
        if (first) {
          offline("");
          // the agents' names come with the app's state, which may not be here yet
          for (let i = 0; i < 30 && !state.agents.length; i++) await new Promise((res) => setTimeout(res, 100));
          renderPanel();
          // the window opened from the tray panel's Routing tab on a request
          const asked = wanted && routes.get(wanted), r = pinned || asked || newest();
          if (wanted) { wanted = 0; params.delete("req"); history.replaceState(null, "", params.size ? "?" + params : location.pathname); }
          if (asked && asked.id !== newest().id) pinned = asked;
          if (r) { cur = r; sync(true); say(affWhy(r, true) || ruleWhy(r, true) || firstWhy(r)); renderAll(); } else empty();
          // the page's first frame came before the trace did, and found
          // nothing to fly: the requests under way fly now, not never
          if (seen && shown()) for (const u of underWay()) if (!playing.has(u.id)) play(u.id);
        } else {
          if (cur && routes.has(cur.id) && !rp) cur = routes.get(cur.id);
          if (pinned && routes.has(pinned.id)) pinned = routes.get(pinned.id);
          // a request picked (in the list, or the tray panel's row that
          // opened the window) goes back to live once it has left the list,
          // as a filter that leaves it out does: the stage stayed on one
          // provider's request for hours while every request since went to
          // another (#1389, Creat55)
          else if (pinned && !day) {
            pinned = null;
            cur = newest();
            if (cur) { sync(true); say(affWhy(cur, true) || ruleWhy(cur, true) || firstWhy(cur)); }
          }
          // only replies' numbers moved: those numbers are painted where
          // they are shown, and nothing else is drawn again. With requests
          // under way the gateway answers with every one of them 4 times a
          // second, and the whole page drawn again for each answer grew with
          // how many were going at once (9Unscientific on X: 并发上来卡的要命)
          if (numbers && !back) { wake(); paintNumbers(); continue; }
          // back in sight to requests that came while away: live again
          if (back) backToPick(true);
          // played only in sight: coming back into it plays those still
          // under way, not all that came meanwhile (#302)
          const go = !back && !pinned && !rp && !day && shown() ? fresh.filter((id) => matchesPurpose(routes.get(id))) : [];
          // the stage once for them all (#308), and once an answer: built
          // for the card's request and again for those to fly, each of the
          // gateway's answers read and moved every row twice
          for (const id of go) playing.set(id, gen);
          let synced = false;
          if (!pinned && !rp) {
            cur = told();
            if (cur) { sync(); synced = true; }
            else empty();
          }
          if (go.length && !synced) sync();
          for (const id of go) play(id, true);
          // back in sight, those still under way fly, not all that came
          for (const id of (back ? fresh.filter((id) => !routes.get(id).done) : fresh).slice(-4)) pPlay(id);
          if (back && seen && shown()) for (const u of underWay()) if (!playing.has(u.id)) play(u.id);
          wake();
          renderAll(true);
        }
      } catch {
        await new Promise((r) => setTimeout(r, 3000));
      }
    }
  }

  function hubText() {
    const g = providers?.gateway;
    // which magpie is routing, when it isn't this one (#2606): this page plays
    // that magpie's routing, and its window is the other place it shows. It
    // is named by the trace the page plays, so it goes with a takeover at once
    const who = mine && by?.serves
      ? t("{serves} (pid {pid}) is routing", { serves: by.serves, pid: by.pid }) + " · "
      : "";
    // the address the page's browser reaches it at (gwShown), as Gateway shows it
    setText(hubSub, who + ((g?.url && self.gwShown?.(g) || g?.url || "").replace(/^https?:\/\//, "") || t("gateway")));
    setAttr(hubSub, "title", who ? hubSub.textContent : ""); // whole, where the node cuts it short
  }

  // labels in the page's language, and again when it changes
  function words() {
    for (const s of stats.children) s.lastChild.textContent = t(s.dataset.label);
    hubText();
    // the caption said before, said again in these words: it was set as text
    if (loaded) { if (cur) { sync(true); renderAll(); capQ = []; say(affWhy(cur, true) || ruleWhy(cur, true) || firstWhy(cur)); } else empty(); }
    renderGroups();
    renderPanel();
  }
  new MutationObserver(words).observe(document.documentElement, { attributes: true, attributeFilter: ["lang"] });
  // a count follows Settings' number units, the panel's "today" with it;
  // a group's week (savingLine) follows its currency, drawn again as
  // askSavings draws it: not under an open editor or a field in use
  document.addEventListener("magpie-costs-changed", () => {
    steady(renderHist);
    renderPanel();
    if (!drawGroupsFree()) gPlanRefresh?.();
  });

  // ---------- routing groups ----------
  // The groups agents can pick as one model (group/<id>): the user's, and
  // those magpie found — one model several providers serve. Each is made,
  // changed or removed here; changing one magpie found makes it the user's.
  // Below them, each provider with several keys or accounts on, which
  // routes over them already: how, and how long a conversation stays.
  const gsec = el("div", "rt-gsec");
  // drawGroupsFree: the groups drawn again for a reading that came in
  // (the week's savings, the tokens, the allowances, the groups), unless
  // they are under the reader's hands: an editor open, or a field or
  // button of theirs in use, which a redraw would take away. Then the
  // draw is owed (gOwed) and made once focus leaves them or a draw comes
  // anyway. It was dropped: a reading that landed while a button the
  // reader had clicked kept focus was never drawn, and the next one,
  // the same, drew nothing either, so no card had its saving line with
  // Savings on group cards On (chen on Discord). False while held
  let gOwed = false;
  const cardRows = new WeakMap(); // a card's row → its group, drawn by groupRow (placeLines)
  const gHeld = () => !!gEdit || gsec.contains(document.activeElement);
  function drawGroupsFree() {
    if (gHeld()) { gOwed = true; return false; }
    renderGroups();
    return true;
  }
  gsec.addEventListener("focusout", (e) => {
    if (gOwed && !gsec.contains(e.relatedTarget)) setTimeout(() => { if (gOwed && !gHeld()) drawGroupsFree(); });
  });
  const gHead = el("div", "row-head"), gList = el("div", "list rt-groups");
  const pHead = el("div", "row-head"), pList = el("div", "list rt-pools");
  // the way back up to Routing, at the toolbar's leading edge as a Mac
  // app's back button (unscientific9 on Discord: a request's group opened
  // this page and nothing led back). Shown where the page was opened from
  // Routing (gFrom: a request's group, Routing's own "Routing groups ›"),
  // and always where the header has no tab of its own for it, Routing's
  // tab standing for both (markNav); beside the sidebar, opened from its
  // own tab, it is a page of its own and has none (routing.css). Escape
  // does the same while nothing on the page is open to take it
  let gFrom = null;
  const gBack = el("button", "text rt-gback");
  gBack.type = "button";
  gBack.append("‹ ", el("span", "", t("Routing")));
  gBack.onclick = () => groupsBack();
  // the mouse's Back takes it, and Forward comes back (backforward.js)
  gBack.dataset.back = "";
  gBack.forward = () => { const from = gFrom; return async () => { if (await window.show("groups")) openedFrom(from); }; };
  gHead.append(gBack);
  async function groupsBack() {
    const from = gFrom;
    if (!(await window.show("routing"))) return;
    // the request the reader came from, still on the page, has the keyboard
    if (from?.isConnected) from.focus({ preventScroll: true });
  }
  const openedFrom = (from) => { gFrom = from || true; gView()?.classList.add("rt-gfrom"); };
  new MutationObserver(() => {
    if (!gView().hidden) return;
    gFrom = null;
    gView().classList.remove("rt-gfrom");
    stopSlotMorphs();
  }).observe(gView(), { attributes: true, attributeFilter: ["hidden"] });
  document.addEventListener("visibilitychange", () => { if (document.hidden) stopSlotMorphs(); });
  document.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || e.defaultPrevented || e.repeat || !gShown() || !gBack.getClientRects().length) return;
    if (gEdit || gImport || gSel || !$("#modal")?.hidden || e.target.closest?.("input, textarea, select, [contenteditable]")) return;
    e.preventDefault();
    groupsBack();
  });
  // whether magpie finds groups on its own, by the list it fills (蓝猫 on
  // Discord: they could only be removed one at a time)
  const gFound = el("div", "rt-gfound hint-row");
  // how the agents' lists name every group, one setting for them all (and
  // for the providers' models), so it sits over the groups rather than in
  // one group's editor (PAMI on Discord)
  const gNames = el("div", "rt-gnames hint-row");
  // what every group does that sets none of its own when one is rate
  // limited, slow to start, or every member is busy (jiezhengj on Discord:
  // set once rather than in each group); a group's editor sets its own
  // (each a .hint-row: its line that explains it rests out of sight, shown
  // in the hover card, settingshints.js)
  const gDefs = [el("div", "rt-gdef rt-gdef-sink hint-row"), el("div", "rt-gdef rt-gdef-first hint-row"), el("div", "rt-gdef rt-gdef-patience hint-row")];
  // the groups go with the routing groups built-in plugin; the pools stay
  for (const n of [gHead, gFound, gNames, ...gDefs, gList]) n.dataset.feature = "groups";
  // and off (the Essentials preset leaves it off), where they were
  // the page says so and turns it on (bigbenniu on X: past the requests
  // there was nothing, and no word of where New group had gone). The
  // groups magpie finds route all the same.
  const gOff = el("div", "rt-goff");
  gOff.dataset.featureOff = "groups";
  const gOn = el("button", "text rt-goffon", t("Turn on routing groups"));
  gOn.type = "button";
  gOn.onclick = async () => {
    gOn.disabled = true;
    try {
      const next = await api("plugins/builtin", { id: "groups", on: true });
      if (state.settings) state.settings.builtins = next;
      applyFeatures(next);
      status(t("Routing groups are on"), "ok", 1500);
      loadGroups();
      // the note was on Routing (groupsHome): the groups are on their page
      if (!$("#view-routing").hidden && document.body.classList.contains("window")) window.show("groups");
    } catch (err) {
      status(t(err.message), "err");
    } finally {
      gOn.disabled = false;
    }
  };
  const gOffBox = el("div", "list rt-goffbox");
  gOffBox.append(el("div", "rt-goffwhy", t("Routing groups are off in Plugins › Built-in: the groups magpie finds, one model several providers serve, still route, but your own can't be made or changed here.")), gOn);
  // on Routing then (groupsHome), under its requests, named as before 11-06
  gOff.append(el("div", "row-head", el("span", "label", t("Routing groups"))), gOffBox);
  // the settings that hold for every group, under the list (11-06)
  const sHead = el("div", "row-head rt-gset-head");
  sHead.dataset.feature = "groups";
  sHead.append(el("span", "label", t("Settings")));
  const gSet = el("div", "list rt-gset");
  gSet.dataset.feature = "groups";
  gSet.append(gFound, gNames, ...gDefs);
  // what few change, folded under Advanced below them: whether a model one
  // provider alone serves is a found group too (realLemonawa on X), shown
  // while found groups are on
  const gOne = el("div", "rt-gone hint-row");
  const [gMore, gMoreList] = advFold({ cls: "rt-gmore", inner: "list rt-gset" });
  gMore.dataset.feature = "groups";
  gMoreList.append(gOne);
  // the page shown is marked for its width at once. The observer's mark
  // (byWidth, below) comes a frame later, and that frame was drawn in the
  // layout the page had when last seen, or the wide one if never seen: a
  // narrow window entering it from another page had its buttons and the
  // saved card's sum past its edge (hh0592821 on Discord). Made before the
  // saved card's own observer (saved.js), which measures it as it draws
  const gMarks = { max520: (w) => w <= 520, max720: (w) => w <= 720 };
  if (gView()) new MutationObserver(() => { if (!gView().hidden && gHome()) markNow(gHome(), gMarks); }).observe(gView(), { attributes: true, attributeFilter: ["hidden"] });
  // what the groups saved, over them in large type (saved.js)
  const savedHero = window.routingSavedHero?.();
  gsec.append(gHead, ...(savedHero ? [savedHero] : []), gList, gOff, sHead, gSet, gMore, pHead, pList);
  // on the Routing groups page, a page of their own; Try again on it puts
  // them back in its markup made anew. With the groups off, that page's
  // tab leaves the sidebar (yyddbds on Discord: it stayed), and what is
  // left of it, the note that turns them on and the providers' own
  // accounts, goes under Routing's requests, where it was before 11-06.
  // app.js asks again when a built-in is switched (applyFeatures).
  const gHome = () => $("#rtGroups");
  window.routingGroupsHome = (main) => {
    const to = featuresOff.has("groups") ? more : main?.querySelector("#rtGroups") || gHome();
    if (to && gsec.parentElement !== to) to.append(gsec);
  };
  window.routingGroupsHome();
  if (gHome()) byWidth(gHome(), gMarks);
  // the toolbar's buttons once the page has scrolled them away (chen on
  // Discord): beside the sidebar they show in the title bar, between the
  // page's name and its icons, as the Add sheet's tools do (addfloat.js);
  // a narrow window has no room there, so its toolbar is held at the top
  // instead (routing.css). The same buttons moved, never copies, so what
  // they say and do stays one. The head is watched, not measured on
  // every scroll
  const gActs = el("span", "rt-gacts");
  let gDocked = false, gSeen = false;
  const gv = gView();
  if (gv && typeof IntersectionObserver === "function") {
    new IntersectionObserver((es) => {
      const e = es[es.length - 1], seen = !gv.hidden;
      const up = seen && !!e.rootBounds && document.body.classList.contains("side-nav") && gv.contains(gHead) && !e.isIntersecting && e.boundingClientRect.bottom <= e.rootBounds.top + 2;
      const moved = seen && gSeen;
      gSeen = seen;
      if (up === gDocked) return;
      gDocked = up;
      // the row keeps its height while what was in it is up in the bar:
      // shorter, the page under it would move, and its scroll anchoring
      // bring the row back into sight and send the filter down again
      gHead.style.minHeight = up ? gHead.offsetHeight + "px" : "";
      gActs.classList.toggle("afloat", up);
      gQTo(up);
      self.sideTools?.();
      // into the bar from a little below, back into the row from a little
      // above; reduced motion keeps the fade. Not as the page comes or goes
      // (each button: in its row the group draws no box of its own)
      if (moved) for (const b of gActs.children) b.animate(still() ? [{ opacity: 0 }, { opacity: 1 }] : [{ opacity: 0, transform: `translateY(${up ? 4 : -4}px)` }, { opacity: 1, transform: "none" }], { duration: up ? 200 : 150, easing: "cubic-bezier(.23, 1, .32, 1)" });
    }, { root: gv }).observe(gHead);
    // held at the top of a narrow window, the toolbar is frosted once the
    // groups pass under it
    gv.addEventListener("scroll", () => gHead.classList.toggle("stuck", gv.scrollTop > 6), { passive: true });
    // and Select's bar is held under it, however tall it wraps
    new ResizeObserver(([e]) => gv.style.setProperty("--rt-ghead", Math.ceil(e.borderBoxSize?.[0]?.blockSize ?? gHead.offsetHeight) + "px")).observe(gHead);
  }
  // gQTo: the filter goes up into the title bar with the buttons, at
  // their left, and back into its row with them (the owner, 12-19: the
  // search should float at the top too), the same box, so what is typed
  // in it stays and so does the focus while it moves
  function gQTo(up) {
    const into = up ? gActs : gHead;
    if (!gQ.isConnected || gQ.parentNode === into) return;
    const had = document.activeElement === gQ, from = gQ.selectionStart, to = gQ.selectionEnd;
    if (up) gActs.prepend(gQ);
    else gHead.insertBefore(gQ, gBack.parentNode === gHead ? gBack.nextSibling : gHead.firstChild);
    if (!had) return;
    gQ.focus({ preventScroll: true });
    try { gQ.setSelectionRange(from, to); } catch {}
  }
  // typed into up there, or into the toolbar held at a narrow page's top,
  // the groups that match are shown from the first: the page goes up till
  // the list's top meets the title bar, or the held toolbar, so the filter
  // stays where it is being typed into
  function gQToList() {
    const v = gView();
    if (!v || !gAway()) return;
    const top = gDocked ? v.getBoundingClientRect().top + v.clientTop : gHead.getBoundingClientRect().bottom;
    const d = gList.getBoundingClientRect().top - top;
    if (d < -1) v.scrollTop += d;
  }
  // what a button opens at the list's top, from the title bar or the held
  // toolbar, is brought into sight
  const gAway = () => gDocked || (!document.body.classList.contains("side-nav") && gHead.classList.contains("stuck"));
  // The box opens as the page goes up to it, and WebKit's scroll anchoring
  // held the groups under it in place: the page stopped short of the top,
  // further down than it started, the box out of sight (#9385). Anchoring
  // is off till the page is at its top or the reader takes the scroll.
  let gRevealDone = null;
  const gReveal = (e) => {
    if (!gAway() || !window.scrollOnPurpose?.(e)) return;
    gRevealDone?.();
    const v = gView(), was = v.style.overflowAnchor, took = ["wheel", "pointerdown", "keydown", "touchstart"];
    const done = () => {
      if (gRevealDone === done) gRevealDone = null;
      v.style.overflowAnchor = was;
      v.removeEventListener("scroll", atTop);
      for (const k of took) v.removeEventListener(k, done);
    };
    const atTop = () => { if (v.scrollTop <= 0) done(); };
    gRevealDone = done;
    v.style.overflowAnchor = "none";
    v.addEventListener("scroll", atTop, { passive: true });
    for (const k of took) v.addEventListener(k, done, { passive: true });
    v.scrollTo({ top: 0, behavior: still() ? "auto" : "smooth" });
  };
  const SPARK = "M7 2.5l1.2 3.3 3.3 1.2-3.3 1.2L7 11.5 5.8 8.2 2.5 7l3.3-1.2zM12.5 10v4M10.5 12h4";
  const GLOBE = "M13.5 8a5.5 5.5 0 1 1-11 0a5.5 5.5 0 1 1 11 0M2.5 8h11M8 2.5c1.5 1.6 2.2 3.4 2.2 5.5S9.5 11.9 8 13.5M8 2.5C6.5 4.1 5.8 5.9 5.8 8s.7 3.9 2.2 5.5";
  const ROUTE_OPTS = [["", "Quota first"], ["order", "In order"], ["drain", "Until used up"], ["pace-drain", "Before expiry, one by one"], ["rotate", "In turn"], ["usage", "Least used first"], ["pace", "Use before expiry"], ["free", "Free first"], ["fast", "Speed first"]];
  // a group may also be routed by hand: every request to the member the
  // user picks on its card (provider.Manual, #317) — a provider's keys can't
  // and by its members' weights, as a provider's keys are (#1910)
  const GROUP_ROUTE_OPTS = [...ROUTE_OPTS, ["cheap", "Cheapest first"], ["expiring", "Free quota by expiry"], ["free-cheap", "Free, then cheapest"], ["fit", "Small context first"], ["weight", "By weight"], ["manual", "Manual"]];
  // the group's own built-in plugin rotation routings (app.js ROTATION)
  for (const id of ["cheap", "expiring", "free-cheap", "fit"]) ROTATION.add(id);
  const AFF_OPTS = [["", "Auto"], ["session", "Session"], ["turn", "Within a turn"], ["off", "Off"], ["strict", "Strict"]];
  // what one rate limited with quota left does then (provider.Sink), as in
  // a provider's editor (app.js SINKS)
  const SINK_OPTS = [["", "Keeps its place"], ["sink", "Goes to the back"]];
  // whether agents' model lists show the group's models too (#1783)
  const LIST_OPTS = [["", "Its models too"], ["unlists", "The group alone"]];
  const LIST_HINT = {
    "": "Agents' model lists and the gateway's /v1/models show the group and each of its models.",
    unlists: "Agents' model lists and the gateway's /v1/models show the group, not the models it names or its patterns match: they are used through it. Codex keeps its ChatGPT sign-in's own models. A request naming one is still answered.",
  };
  const SINK_HINT = {
    "": "One rate limited while it still has quota rests as long as the vendor asks, then takes its place in the order again.",
    sink: "One rate limited (429) while it still has quota goes to the back of the order, behind every one not rate limited since, and comes round again once those ahead of it are rate limited in turn — so the load goes round rather than back to the first each time. Out of quota, it rests as usual. Kept until magpie restarts.",
  };
  // in turn goes round already, and a manual group sends to one member
  // how long a group's member may take to its first token, as the default
  // for every group has it (settings' groupFirstToken: 0 waits)
  const FIRST_OPTS = [[0, "Wait"], [30, "30 s"], [60, "1 min"], [120, "2 min"]];
  // how long a request waits for a group whose every member is busy, as
  // the default for every group has it (settings' groupPatience: 0 is the
  // 60s default, -1 off)
  const PATIENCE_OPTS = [[-1, "Off"], [0, "1 min"], [120, "2 min"], [240, "4 min"]];
  // a group's own (provider.Group): 0 follows the default for every group,
  // so Wait is -1 (FirstTokenWait), 1 min a Patience of 60, and Keeps its
  // place NoSink (jiezhengj on Discord: set once, not in each group)
  const G_FIRST_OPTS = [[0, "Default"], [-1, "Wait"], ...FIRST_OPTS.slice(1)];
  const G_PATIENCE_OPTS = [[0, "Default"], [-1, "Off"], [60, "1 min"], ...PATIENCE_OPTS.slice(2)];
  const G_SINK_OPTS = [["def", "Default"], ...SINK_OPTS];
  const sinkModeOf = (g) => g.sink ? "sink" : g.noSink ? "" : "def";
  // the default for every group (groups.defaults), each value checked
  const groupDefaults = () => {
    const d = groups?.defaults || {};
    return { sink: d.sink === true, firstToken: Number.isInteger(d.firstToken) && d.firstToken > 0 ? d.firstToken : 0,
      patience: Number.isInteger(d.patience) && d.patience >= -1 ? d.patience : 0 };
  };
  const patienceWord = (n) => {
    if (n === 60) n = 0;
    const o = PATIENCE_OPTS.find(([v]) => v === (n || 0));
    return o ? t(o[1]) : took(n * 1000);
  };
  const firstWord = (n) => {
    const o = FIRST_OPTS.find(([v]) => v === Math.max(n || 0, 0));
    return o ? t(o[1]) : took(n * 1000);
  };
  const sinkable = (routing) => routing !== "rotate" && routing !== "weight" && routing !== "manual";
  const AFF_HINT = {
    "": "A conversation stays with the account or key that answered it while what the vendor cached of it is worth keeping — within a turn always, across turns while it's fresh.",
    session: "A conversation stays with the account or key that answered it for the whole session, while it can answer.",
    turn: "A conversation stays put within a turn, while the agent sends tool results back; when you speak again, routing decides afresh.",
    off: "Every request is routed afresh, whoever answered its conversation before.",
    strict: "A conversation stays with the account or key that answered it and never moves to another, even past its usage cap: when that one is rate limited or out of quota, the error goes to the agent. New conversations are routed as usual.",
  };
  const GROUP_HINT = {
    "": "Quota first, over the members' accounts and keys together: of the subscriptions with quota to spare, the one whose allowance renews soonest goes first — the week decides, and an account with five hours and no week (Claude Enterprise) goes by its five hours, so ahead of every week renewing later, and one whose month its weeks can no longer use up before it renews by its week; one resting after a failure goes last.",
    order: "In order: the first model until it can't answer, then the next — each over its own accounts or keys as its provider routes them.",
    drain: "Until used up: one account or key, across the members, takes every request until it is used up; then the next in the list, which keeps them even after an earlier one renews. One rate limited or failing is passed over only while it rests.",
    "pace-drain": MODES["pace-drain"][1],
    rotate: "In turn: each message you send goes to the next member's account or key, round the list; the agent's tool calls for it stay on the same one. A move costs some prompt cache; with Stays on Session, a whole conversation stays on one instead.",
    usage: "Least used first: the account or key with the most of its allowance left goes first.",
    pace: "Use before expiry: the account with the most left per hour until it is lost goes first — its week at its reset, or credits in it that expire sooner — so less of each member's allowance is lost; an account with five hours and no week (Claude Enterprise) by what its five hours have left per hour until they renew, so almost always first; a key by the tokens magpie sent it lately.",
    weight: GROUP_WEIGHT,
    free: "Free first: the members whose model its vendor serves at no cost to the subscription's allowance or credits go first, then the rest — each whole, over its own accounts or keys as its provider routes them. The free ones are tried before any that spends, so nothing that costs nothing is left unused.",
    fast: "Speed first: the member that answered fastest lately goes first, by its time to the first token and how fast it writes, each of its accounts or keys weighed on its own; those within a tenth keep their listed order, and one not measured lately gets one request in five, so it is measured again.",
    cheap: "Cheapest first: the member whose model costs least now goes first, by its price a million tokens in and out at this hour — so a model billed double in its vendor's peak hours, as DeepSeek's own API and Ollama Cloud's DeepSeek models are, goes behind a provider charging less then, and ahead of it off-peak. Those that cost the same keep their listed order; one with no known price goes last.",
    expiring: "Free quota by expiry: the accounts on a free plan, or whose model costs nothing there, go first, the one whose free quota is lost soonest first — at its next reset, or when its credits expire if sooner; once it is used up, the next. A paid one takes requests only when no free one has quota left, the paid as Quota first orders them.",
    "free-cheap": MODES["free-cheap"][1],
    fit: "Small context first: each request goes to the member with the smallest context window that holds it, so the big ones are kept for long requests; a member whose window the request is longer than is left out. Members of one size go as Quota first orders them, and one whose window isn't known goes last.",
    manual: "Manual: every request goes to the model you pick on the group's card, over its own accounts or keys; the others, and the rules, wait until you pick another — none takes over when it fails.",
  };
  // a group in the group, and a provider set to route other than Smart, is
  // routed by its own routing, whatever this one's (planLevel, #576,
  // ownRouting); a group in it left on Smart takes this one's where this
  // one pools (provider.Group.Within, #3847)
  const GROUP_NEST = "A group among the models, and a model whose provider routes its accounts or keys other than Quota first, keeps its own routing: this group only picks between it and the others, weighing it by the account or key it would try first, then tries it whole in its own order. A group among the models left on Quota first is routed as this group is, unless this one goes In order, By weight or Manual.";
  const EFFORTS = ["low", "medium", "high", "xhigh", "max"]; // provider.Efforts
  // what a rule matches, in words
  function ruleText(r) {
    const bits = [];
    if (r.tokens) bits.push(t("≥ {n} tokens", { n: r.tokens.toLocaleString(intlLang()) }));
    if (r.images) bits.push(t("has an image"));
    if (r.effort) bits.push(r.effort === "on" ? t("reasoning on") : t("reasoning ≥ {level}", { level: r.effort }));
    if (r.agents?.length) bits.push(r.agents.map((id) => ownNamed((state.clients || state.agents || []).find((a) => a.id === id))?.name || id).join(" / "));
    if (r.intent) bits.push(t("asks for “{intent}”", { intent: r.intent }));
    if (r.compact) bits.push(t("compacting"));
    if (r.time) bits.push(timeText(r.time));
    if (r.folders?.length) bits.push(t("in {folders}", { folders: r.folders.join(" / ") }));
    if (r.exceptFolders?.length) bits.push(t("not in {folders}", { folders: r.exceptFolders.join(" / ") }));
    for (const c of r.where || []) bits.push(whereText(c));
    return bits.join(" · ");
  }
  // a rule in a line: what it matches → the models it sends to, each
  // named by label; the groups page's tag and the gallery say it so
  const ruleLine = (r, label) => `${ruleText(r)} → ${r.pause ? t("pause") + " " : ""}${rUses(r).map(label).join(", ")}${r.useEffort ? " · " + t("{level} reasoning", { level: r.useEffort }) : ""}`;
  // a rule's conditions as a field, a way to compare and a value
  // (aipha2025 on X: provider.Cond), beside the rule's own fields, which
  // keep meaning what they did. The editor shows a field's first in its
  // pill; any more (typed in the CLI) in pills of their own
  const whereOf = (r, f) => (r.where || []).find((c) => c.field === f);
  const setWhere = (r, f, c) => {
    const w = [...(r.where || [])], at = w.findIndex((x) => x.field === f);
    if (!c) { if (at >= 0) w.splice(at, 1); } else if (at >= 0) w[at] = { field: f, ...c }; else w.push({ field: f, ...c });
    r.where = w;
  };
  const TOKEN_OPS = { gte: "≥", gt: ">", lt: "<", lte: "≤" };
  // the conditions that look for words in a text of the request
  const TEXT_FIELDS = ["message", "system", "last"];
  const MESSAGE_OPS = { contains: "has the words", excludes: "doesn't have the words", starts: "starts with the words", matches: "matches the expression" };
  function whereText(c) {
    const v = String(c.value ?? "");
    switch (c.field) {
      case "tokens": return t("{op} {n} tokens", { op: TOKEN_OPS[c.op] || c.op, n: (+v || 0).toLocaleString(intlLang()) });
      case "effort":
        if (c.op === "gte") return t("reasoning ≥ {level}", { level: v });
        if (c.op === "lte") return t("reasoning ≤ {level}", { level: v });
        if (v === "off" || v === "on") return (c.op === "not") === (v === "on") ? t("reasoning is off") : t("reasoning on");
        return t(c.op === "not" ? "reasoning is not {level}" : "reasoning is {level}", { level: v });
      case "agent": {
        const agents = v.split(",").filter(Boolean).map(agentName).join(" / ");
        return c.op === "not" ? t("not {agents}", { agents }) : agents;
      }
      case "subagent": return c.op === "not" ? t("not sent by a subagent") : t("sent by a subagent");
      case "message": return t("message {op} “{text}”", { op: t(MESSAGE_OPS[c.op] || c.op), text: v });
      case "system": return t("system prompt {op} “{text}”", { op: t(MESSAGE_OPS[c.op] || c.op), text: v });
      case "last": return t("last user message {op} “{text}”", { op: t(MESSAGE_OPS[c.op] || c.op), text: v });
    }
    return [c.field, c.op, v].filter(Boolean).join(" ");
  }
  const slug = (s) => String(s || "").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
  let groups = null, gEdit = null, gPlanRefresh = null; // gEdit: { id: "" for a new one, draft }
  // Built on first lookup, shared by the stage and the groups page. Maps
  // point at the current response's objects; they never copy model data.
  let groupIndex = null, groupIndexTimer = 0;
  let groupRows = new Map(), groupRowsFor = null, groupRowsLocale = "", groupImportRow = null;
  const GROUP_CACHE_KEEP = 5 * 60 * 1000;
  const firstBy = (xs, key = (x) => x.id) => {
    const map = new Map();
    for (const x of xs || []) { const k = key(x); if (!map.has(k)) map.set(k, x); }
    return map;
  };
  function dropGroupCaches() {
    groupIndex = null;
    tellsFor = tellsOf = null;
    groupRows.clear();
    groupRowsFor = groupImportRow = null;
    groupIndexTimer = 0;
  }
  function keepGroupCaches() {
    if (shown() || gShown()) {
      clearTimeout(groupIndexTimer);
      groupIndexTimer = 0;
    } else if ((groupIndex || groupRows.size) && !groupIndexTimer) groupIndexTimer = setTimeout(dropGroupCaches, GROUP_CACHE_KEEP);
  }
  function groupIndexOf() {
    if (!groupIndex || groupIndex.source !== groups) {
      const off = new Map();
      for (const g of groups?.groups || []) for (const i of g.memberInfo || []) {
        if (i.providerOff && !off.has(i.id)) off.set(i.id, i);
      }
      groupIndex = { source: groups, models: firstBy(groups?.models), deciders: firstBy(groups?.deciders),
        drawers: firstBy(groups?.drawers), groups: firstBy((groups?.groups || []).filter((g) => !g.hidden), (g) => "group/" + g.id),
        accounts: new Map(Object.entries(groups?.accounts || {}).map(([pid, xs]) => [pid, firstBy(xs)])),
        off, members: new Map(), info: new WeakMap(), search: new WeakMap(), searchLocale: locale };
      keepGroupCaches();
    }
    return groupIndex;
  }
  function memberInfoOf(g, id) {
    const ix = groupIndexOf();
    if (!ix.info.has(g)) ix.info.set(g, firstBy(g.memberInfo));
    return ix.info.get(g).get(id);
  }
  // poolOf is the provider's own routing over several accounts or keys,
  // none while it has one on (or before the groups are in)
  function poolOf(id) {
    try { return groups?.pools?.find((p) => p.provider === id) || null; } catch { return null; }
  }
  // groupsFrom: /api/groups as the page draws it (#1585, dbydd). A group of
  // patterns that match nothing now — a plugin behind on updates lists none
  // of its models — came with its members as null, and that one group threw
  // out every group's card while each still routed. Every list is a list
  // here, and an entry that isn't a group at all is left out.
  function groupsFrom(x) {
    x = x && typeof x === "object" ? x : {};
    // the routings JS gateway plugins serve now, read with the groups: one
    // installed since the state was read is in the pickers at once (app.js
    // jsRoutings)
    if (Array.isArray(x.jsRoutings)) state.jsRoutings = x.jsRoutings;
    const objs = (v) => Array.isArray(v) ? v.filter((o) => o && typeof o === "object") : [];
    const ids = (v) => Array.isArray(v) ? v.filter((s) => typeof s === "string") : [];
    // the lists Go leaves out when empty stay out; null or a non-list is none
    const opt = (v, f) => v === undefined ? v : f(v);
    // a member's weight is a whole number; anything else is none
    const weightsOf = (v) => Object.fromEntries(Object.entries(v && typeof v === "object" && !Array.isArray(v) ? v : {}).filter(([, n]) => Number.isInteger(n)));
    // a member's effort map is levels to levels (provider.Group.EffortMaps)
    const isObj = (v) => v && typeof v === "object" && !Array.isArray(v);
    const words = ["none", "minimal", "low", "medium", "high", "xhigh", "max"]; // provider.MemberEfforts
    const effortMapsOf = (v) => Object.fromEntries(Object.entries(isObj(v) ? v : {}).filter(([, m]) => isObj(m))
      .map(([id, m]) => [id, Object.fromEntries(Object.entries(m).filter(([a, b]) => words.includes(a) && words.includes(b)))]));
    const group = (g) => ({ ...g, id: String(g.id ?? ""), name: typeof g.name === "string" && g.name ? g.name : String(g.id ?? ""), first: typeof g.first === "string" ? g.first : "",
      members: ids(g.members), memberInfo: objs(g.memberInfo), holds: ids(g.holds), offers: ids(g.offers), shared: ids(g.shared), patterns: objs(g.patterns),
      match: opt(g.match, ids), matched: opt(g.matched, ids), off: opt(g.off, ids), fast: opt(g.fast, ids), ultra: opt(g.ultra, ids), standard: opt(g.standard, ids), levels: opt(g.levels, ids), weights: opt(g.weights, weightsOf), caps: opt(g.caps, weightsOf), effortMaps: opt(g.effortMaps, effortMapsOf), keys: opt(g.keys, ids),
      rules: opt(g.rules, (rs) => objs(rs).map((r) => ({ ...r, agents: opt(r.agents, ids), folders: opt(r.folders, ids), exceptFolders: opt(r.exceptFolders, ids), where: opt(r.where, objs) }))) });
    const refs = (v) => objs(v).filter((m) => typeof m.id === "string");
    return { ...x, groups: objs(x.groups).filter((g) => typeof g.id === "string" && g.id).map(group),
      models: refs(x.models), deciders: refs(x.deciders), pools: objs(x.pools), gatewayKeys: x.gatewayKeys == null ? null : refs(x.gatewayKeys),
      templates: objs(x.templates).filter((tp) => tp.group && typeof tp.group === "object").map((tp) => ({ ...tp, group: group(tp.group) })) };
  }
  // quiet: the window focused again; the same groups aren't drawn again
  async function loadGroups(quiet) {
    // the groups page's first draw waits a moment for what its plan lines
    // are made of: the allowances' read that went out with it, and
    // quotaall.js, which adds a provider's accounts up (groupQuota). So
    // the lines and Hide plans are in that draw, not in one a moment later
    // that moves the page down (chen on Discord); a slow read is not
    // waited for
    const first = !groups && view === "groups", merge = first && !window.mergeQuotas && quotaAllJS();
    let next;
    try { next = groupsFrom(await api("groups")); } catch { return; }
    const wait = first && !groups ? [merge, quotas == null && quotasLoading].filter(Boolean) : [];
    if (wait.length) await Promise.race([Promise.all(wait), new Promise((ok) => setTimeout(ok, 400))]);
    if (quiet === true && groups && JSON.stringify(next) === JSON.stringify(groups)) return;
    groups = next;
    jumpMarks(); // the stage's rows say which account each group puts first
    galShareShow(); // after the await, so the gallery's head is made
    if (pBox) renderPanel();
    if (headOf) header(...headOf);
    // laid out for its width in that first draw too, not a frame later
    // (byWidth), which moved a narrow page's list up in WebKit
    if (first && gHome()) markNow(gHome(), gMarks);
    drawGroupsFree(); // not under someone's hands
  }
  const groupDirty = () => !!gEdit && gEdit.was !== undefined &&
    (JSON.stringify(gEdit.draft) !== gEdit.was || !!(gEdit.patDraft || gsec.querySelector(".rt-patadd input")?.value || "").trim());
  async function cancelGroup() {
    if (groupDirty() && !(await confirmDiscard())) return false;
    gEdit = null;
    renderGroups();
    return true;
  }
  // what app.js asks before the reader leaves the page
  part.dirty = groupDirty;
  part.discard = () => { gEdit = null; renderGroups(); };
  async function groupAction(action, body, ok, { keepEdit = false } = {}) {
    if (action === "delete" && !await confirmRemoval(groups?.groups.find((g) => g.id === body.id)?.name || body.id,
      "This routing group will no longer be available to agents.")) return;
    const editBefore = gEdit;
    // an editor or Smart create's box folding into the row it saved
    const folds = action === "save" && !keepEdit && ((!!gEdit && (gEdit.id || "") === (body.from || "")) || !!gSmart?.saving);
    try {
      groups = groupsFrom(await api("groups/" + action, body));
      if (action === "save" && !keepEdit && gEdit && gEdit === editBefore) { gMorph = [gEdit.id, body.id]; gSaved = body.id; }
      // Smart create's Allow and create: its box folds into the new row
      if (action === "save" && !keepEdit && gSmart?.saving) { gMorph = [SMART_SLOT, body.id]; gSaved = body.id; gSmart = null; gSmartFlow = null; gSmartAbort = null; }
      if ((!keepEdit && gEdit === editBefore) || (gEdit && (gEdit.id === body.id || gEdit.id === body.from))) gEdit = null;
      renderGroups();
      // The editor closed on its Save, and the page is shorter by its height: the
      // click-hold then has nothing of the editor left to hold, and left to the
      // browser's own clamp the reader lands at the foot of the list — rows away
      // from the group saved, which was where they clicked. Its row comes back
      // into sight, as the reader's own scroll — and only when it really is out
      // of sight: readerScrolls lets go of the held element for a second, so
      // calling it on a row already in view would drop the hold the next editor
      // opens under (backToReader, app.js, guards the same way). Only then:
      // a row a switch, a menu or its routing tag changed is not followed
      // to where it went, as no click moves the page (Jiabubu on Discord).
      const saved = folds && (body.id || body.from || "");
      const row = saved && gList.querySelector(`.rt-group[data-id="${CSS.escape(saved)}"]`);
      const view = row && gFolded !== saved && gView();
      if (view) {
        const rr = row.getBoundingClientRect(), vb = view.getBoundingClientRect();
        if (rr.bottom > vb.bottom || rr.top < vb.top) { readerScrolls(1000); row.scrollIntoView({ block: "nearest" }); }
      }
      if (ok) status(ok, "ok");
      load(); // the gateway's model list, the agents' pickers
    } catch (e) { status(e.message, "err"); }
  }
  // a member may be a model at an effort of its own, "provider/model:low" —
  // unless the whole is a model's own id (a :free, a :7b); see
  // provider.MemberEffort. Several levels joined by "+" ("…:low+high",
  // Garydesu on X) are those the agent picks among (provider.MemberLevels),
  // kept each once, lowest first
  const LEVELS = ["none", "minimal", "low", "medium", "high", "xhigh", "max"]; // provider.MemberEfforts
  // and on one account or key of its provider of its own, last,
  // "provider/model:high#<account>" (EastonXvii on X, provider.MemberAccount):
  // the same model on two accounts is two members, tried in the group's order.
  // splitMember's third is that account's id, "" for every account
  function splitMember(id) {
    id = id || "";
    const ix = groupIndexOf();
    if (ix.members.has(id)) return ix.members.get(id);
    const original = id;
    let acct = "", level = "";
    const a = id.startsWith("group/") ? null : /^(.+)#([^#/]+)$/.exec(id);
    if (a && a[2].trim()) { id = a[1]; acct = a[2].trim(); }
    if (!id.startsWith("group/") && !ix.models.has(id) && !ix.drawers.has(id)) {
      const m = /^(.+):((?:none|minimal|low|medium|high|xhigh|max)(?:\+(?:none|minimal|low|medium|high|xhigh|max))*)$/i.exec(id);
      if (m) { id = m[1]; const parts = m[2].toLowerCase().split("+"); level = LEVELS.filter((v) => parts.includes(v)).join("+"); }
    }
    const parts = [id, level, acct];
    ix.members.set(original, parts);
    return parts;
  }
  // a member's id from its model, reasoning and account
  const memberId = (model, level, acct) => (level ? `${model}:${level}` : model) + (acct ? "#" + acct : "");
  // the account a member is sent on: {id: "provider/<id>", name}, or null
  // for any the group allows
  const memberAccount = (id) => {
    const [model, , acct] = splitMember(id);
    if (!acct || subOf(id)) return null;
    const pid = modelOf(id)?.provider || model.split("/")[0];
    const full = pid + "/" + acct;
    const a = groupIndexOf().accounts.get(pid)?.get(full);
    return { id: full, name: a?.name || acct, plan: a?.plan || "" };
  };
  // groupAllows: a group's accounts (Group.Accounts) allow the account a,
  // "<provider>/<id>", by the gateway's rule (access.AllowsAccount, which
  // groupHeld asks): a provider the list names no account of may use each
  // of its accounts, one it names only those, in any case, and one kept
  // out ("<provider>/!<id>") never. A member pinned to an account the
  // group leaves out is never sent (JJasonsun on Discord)
  const groupAllows = (accounts, a) => {
    const lc = (x) => String(x || "").trim().toLowerCase();
    const key = lc(a), pid = key.slice(0, key.indexOf("/") + 1);
    let named = false;
    for (const x of (accounts || []).map(lc)) {
      if (!x.startsWith(pid)) continue;
      const ref = x.slice(pid.length);
      if (ref.startsWith("!")) { if (pid + ref.slice(1) === key) return false; continue; }
      if (x === key) return true;
      named = true;
    }
    return !named;
  };
  // memberOut: the account member id is pinned to, when the group's
  // accounts leave it out; null when it names none or one they allow
  const memberOut = (accounts, id) => { const a = memberAccount(id); return a && !groupAllows(accounts, a.id) ? a : null; };
  // a decision model (Jev) is a member of a group of decision models only,
  // asked at /v1/systemone (provider/decide_group.go): it is in
  // groups.deciders, not groups.models; memberInfo.decides keeps it
  // recognised when its provider is off or the model is unexposed (#10483)
  const deciderOf = (id, g) => (g && memberInfoOf(g, id)?.decides) || groupIndexOf().deciders.get(splitMember(id)[0]);
  // an image model (jzw690 on X) is in groups.drawers: a group holding it
  // draws on it at the images API, and it takes no reasoning
  const drawerOf = (id) => groupIndexOf().drawers.get(id);
  // makesOf: "image" or "video" for a model that makes those and answers
  // no chat (provider.MakesOnly), as the gateway decides it: a group's
  // chats never go to it, only its image and video tools do (Sun QAQ on
  // Discord: a chat handed on to Hy-Image-3.5-preview and seedance-2-5)
  const makesOf = (id, g) => (g && memberInfoOf(g, id)?.makes) || groupIndexOf().models.get(id)?.makes || (drawerOf(id) ? "image" : "");
  const makesWord = (k) => k === "video" ? t("Video model") : k === "image" ? t("Image model") : "";
  // skipsChat: a member that makes images or videos in a group that chats
  // too, which a chat sent to the group passes over
  const skipsChat = (members, id, g) => !!makesOf(id, g) && members.some((x) => !subOf(x) && !makesOf(x, g)) && !subOf(id);
  const skipsChatWords = () => t("It makes images or videos and answers no chat, so a chat sent to this group goes on past it. magpie's image and video tools still use it");
  const modelOf = (id) => {
    const ix = groupIndexOf(), exact = ix.models.get(id);
    if (exact) return exact;
    const base = splitMember(id)[0];
    return ix.models.get(base) || ix.deciders.get(base) || ix.drawers.get(id);
  };
  // a group's patterns (#766, provider.IsPattern): a glob, * any run of
  // characters over the provider/model id, or re:<regexp> over the whole
  // id, both in any case (provider.compilePattern). The group keeps them,
  // and the models they match now follow those it names, in the catalog's
  // order (Group.Matched)
  // A free: rule (provider.FreePrefix, #5903) keeps, of the models the
  // rest of it matches, those the last catalog marks free (m.free): never
  // a $0 price (m.zero), a rate or an id that says free
  const isPattern = (s) => s.startsWith("re:") || s.startsWith("free:") || s.includes("*");
  function patternRe(p) {
    try {
      if (p.startsWith("re:")) return goRe(p.slice(3));
      return new RegExp("^" + p.split("*").map((s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join(".*") + "$", "i");
    } catch { return null; }
  }
  // cleanPattern is a pattern as provider.CleanPattern keeps it: trimmed,
  // a "magpie/" an agent lists the id under taken off
  const cleanPattern = (p) => {
    p = p.trim().replace(/^magpie\//, "");
    return p.startsWith("free:") ? "free:" + p.slice(5).trim().replace(/^magpie\//, "") : p;
  };
  // what the gateway makes of a pattern (groups/patterns): its form as
  // kept, refused ("id" or "regexp"), or the models it matches now. JS's
  // RegExp reads some of Go's syntax otherwise ((?P<n>…), a (?i) past the
  // start, [[:alpha:]], \pL, \A…\z), so its word stands over this file's
  // own reading, which is only a first answer until it comes. Asked again
  // over a new model list, the last word standing meanwhile.
  const patSaid = new Map();
  const patternSaid = (p) => patSaid.get(p);
  // true when the gateway said something new
  async function askPatterns(ps) {
    const over = groups, want = [...new Set(ps)].filter((p) => p && patSaid.get(p)?.over !== over);
    if (!want.length) return false;
    let res;
    try { res = await api("groups/patterns", { patterns: want }); } catch { return false; }
    let got = false;
    for (const a of Array.isArray(res?.patterns) ? res.patterns : []) {
      if (!a || typeof a.pattern !== "string" || !want.includes(a.pattern) || !a.refused && typeof a.clean !== "string") continue;
      const said = { refused: a.refused || "", clean: a.clean || "", models: new Set(Array.isArray(a.models) ? a.models : []), meant: typeof a.meant === "string" ? a.meant : "", meantModels: new Set(Array.isArray(a.meantModels) ? a.meantModels : []), over };
      patSaid.set(a.pattern, said);
      if (said.clean) patSaid.set(said.clean, said);
      if (said.meant) patSaid.set(said.meant, { refused: "", clean: said.meant, models: said.meantModels, meant: "", meantModels: new Set(), over });
      got = true;
    }
    return got;
  }
  // patternTest is the models a pattern takes, as provider.compileRule
  // reads it; null when it is one magpie can't read
  function patternTest(p) {
    const said = patternSaid(p);
    if (said) return said.refused ? null : (m) => said.models.has(m.id);
    const free = p.startsWith("free:"), scope = free ? p.slice(5).trim() : p;
    if (free && (!scope || scope.startsWith("free:"))) return null;
    const r = patternRe(scope);
    return r && ((m) => (!free || m.free === true) && r.test(m.id));
  }
  // goRe is a re: pattern's regexp as Go reads it, in any case: Go's
  // leading flag group, "(?-i)" to make case matter, is JS's flags (U,
  // ungreedy, changes no whole-id match). null when it has none or JS
  // can't read it.
  function goRe(src) {
    if (!src.trim()) return null;
    const flags = new Set(["i"]);
    const lead = /^\(\?([imsU]*)(?:-([imsU]*))?\)/.exec(src);
    if (lead) {
      if (!lead[1] && !lead[2]) return null;
      for (const f of lead[1]) if (f !== "U") flags.add(f);
      for (const f of lead[2] || "") flags.delete(f);
      src = src.slice(lead[0].length);
    }
    return new RegExp("^(?:" + src + ")$", [...flags].join(""));
  }
  // the models served now the patterns match, but those the group names
  // (at any reasoning): as provider.matchesIn finds them
  function matchedBy(patterns, named) {
    const res = patterns.map(patternTest).filter(Boolean);
    const own = new Set(named.map((id) => splitMember(id)[0]));
    return (groups?.models || []).filter((m) => !own.has(m.id) && res.some((r) => r(m))).map((m) => m.id);
  }
  const patternCount = (p) => { const r = patternTest(p); return r ? (groups?.models || []).filter(r).length : 0; };
  const patternWords = (n) => n ? t(n === 1 ? "1 model" : "{n} models", { n }) : t("matches nothing now");
  // what a group keeps of its members: those it names, not those its
  // patterns matched when it was read — they are found again each time
  const namedOf = (g) => (g.members || []).filter((x) => !(g.matched || []).includes(x));
  // savedOf: a group as groups/save takes it, as it is now: what a change
  // made outside the editor spreads its own over
  const savedOf = (g) => ({ id: g.id, name: g.name, note: g.note || "", members: namedOf(g), match: g.match || [], routing: g.routing || "", pick: g.pick || "", review: g.review || "", affinity: g.affinity || "", noReroute: !!g.noReroute, sink: !!g.sink, noSink: !!g.noSink, waitFull: !!g.waitFull, firstToken: g.firstToken || 0, patience: g.patience || 0, rules: g.rules || [], effort: g.effort || "", classifier: g.classifier || "", classifierMore: g.classifierMore || [], intentSure: g.intentSure ?? null, classifyPrompt: g.classifyPrompt || "", classifyImage: !!g.classifyImage, context: g.context || 0, compact: g.compact || 0, output: g.output || 0, levels: g.levels || [], family: g.family || "", fast: g.fast || [], ultra: g.ultra || [], speed: g.speed || "", standard: g.standard || [], off: g.off || [], weights: g.weights || {}, caps: g.caps || {}, effortMaps: g.effortMaps || {}, accounts: g.accounts || [], unlists: !!g.unlists, listedAs: g.listedAs || "" });
  const fixedOf = (id) => subOf(id) ? "" : splitMember(id)[1];
  const fixedWords = (level) => t("{level} reasoning", { level: level.split("+").join(" / ") });
  // a routing group among a group's members: group/<id>
  const subOf = (id) => id?.startsWith("group/") ? groupIndexOf().groups.get(id) : null;
  // a group's editor, its draft being the group as it is now. The group's own
  // card opens it, and so does a group that is a member of another: such a
  // member takes no reasoning of its own (provider.SaveGroup refuses
  // "group/x:high"), so its row says where its reasoning is set and goes
  // there, rather than leaving the slot empty.
  const openGroupEditor = async (g) => {
    if (groupDirty() && !(await confirmDiscard())) return false;
    gEdit = { id: g.id, draft: editDraftOf(g) };
    if (g.auto) gFoundOpen = true; // not kept: the reader didn't unfold it
    renderGroups();
    return true;
  };
  // editDraftOf: the editor's draft of g as it is now
  const editDraftOf = (g) => ({ name: g.name, note: g.note || "", listedAs: g.listedAs || "", members: [...g.members], match: [...(g.match || [])], matched: [...(g.matched || [])], fast: [...(g.fast || [])], ultra: [...(g.ultra || [])], speed: g.speed || "", standard: [...(g.standard || [])], off: [...(g.off || [])], weights: { ...(g.weights || {}) }, caps: { ...(g.caps || {}) }, effortMaps: Object.fromEntries(Object.entries(g.effortMaps || {}).map(([id, m]) => [id, { ...m }])), accounts: [...(g.accounts || [])], keys: [...(g.keys || [])], redact: g.redact || "", routing: g.routing || "", pick: g.pick || "", review: g.review || "", affinity: g.affinity || "", noReroute: !!g.noReroute, sink: sinkModeOf(g), waitFull: !!g.waitFull, unlists: !!g.unlists, firstToken: g.firstToken || 0, patience: g.patience || 0, context: g.context || 0, compact: g.compact || 0, output: g.output || 0, classifier: g.classifier || "", classifierMore: [...(g.classifierMore || [])], intentSure: g.intentSure ?? null, classifyPrompt: g.classifyPrompt || "", classifyImage: !!g.classifyImage, effort: g.effort || "", levels: [...(g.levels || [])], rules: (g.rules || []).map((r) => ({ ...r, ...(r.more?.length ? { more: [...r.more] } : {}), intent: r.intent || "", agents: [...(r.agents || [])], folders: [...(r.folders || [])], exceptFolders: [...(r.exceptFolders || [])], where: (r.where || []).map((c) => ({ ...c })), time: r.time ? { ...r.time, days: [...(r.time.days || [])] } : null })) });
  // offIn: the members of a group magpie found whose provider is switched
  // off (XYenon on Discord). magpie keeps them in the group so agents on it
  // aren't moved while one is off (#2671), but the gateway skips them, so a
  // found group's card and logos leave them out, as every model list leaves
  // a provider switched off out, and say how many in a tag; the editor still
  // has them, greyed with why. A group of the user's lists what they put in.
  const offIn = (g) => g.auto ? (g.memberInfo || []).filter((i) => i.providerOff && g.members.includes(i.id)) : [];
  const shownMembers = (g) => { const off = offIn(g).map((i) => i.id); const left = g.members.filter((id) => !off.includes(id)); return left.length ? left : g.members; };
  // routedMembers: the members the gateway sends the group's requests to
  // (provider.Group.routes): a manual group's pick alone, else every one
  // the group hasn't switched off, none when every one is. What a group's
  // plans hold is told over these, as /api/usage/groups prices them (chen
  // on Discord, v0.1.5987: a group's members switched off were counted,
  // 4 of 22 accounts when none it sends through could be)
  const routedMembers = (g) => g.routing === "manual" ? [g.members.includes(g.pick) ? g.pick : g.members[0]].filter(Boolean)
    : g.members.filter((id) => !(g.off || []).includes(id));
  // barMember: whether i, a member of g, is one whose plan the group
  // can use: one it sends to (routedMembers), not a group, its provider
  // known and on and the member not switched off in the group. The
  // Tokens row (planTokens) and the plan bars (groupQuota) both count
  // these, so the bars say no provider the row leaves out (chen on
  // Discord, v0.1.6001: DeepSeek V4.1 Flash cc's bars listed Opencode,
  // Command Code, WorkBuddy and WorkBuddy AI, each switched off in the
  // group, as what it can use, over a Tokens row of 0/9)
  const barMember = (g, i, routed = routedMembers(g)) => g.members.includes(i.id) && !i.group && !!i.provider && !i.providerOff
    && !(g.off || []).includes(i.id) && routed.includes(i.id);
  // newestFirst: a copy of models as a picker offers them (elis_pina on
  // X: 根据模型的推出时间进行排序), each provider's together where its first
  // stands, the newest release first, the undated after in the provider's
  // own order. A copy: groups.models' own order is the catalog's, which patterns
  // match members in
  const newestFirst = (ms) => {
    const at = new Map();
    for (const m of ms) if (!at.has(m.provider ?? m.providerName)) at.set(m.provider ?? m.providerName, at.size);
    return ms.map((m, i) => [m, at.get(m.provider ?? m.providerName), i]).sort(([a, x, i], [b, y, j]) => x - y || (b.released || "").localeCompare(a.released || "") || i - j).map(([m]) => m);
  };
  const groupIcons = (g) => { const shown = shownMembers(g); return [...new Map((g.memberInfo || []).filter((i) => i.icon && shown.includes(i.id)).map((i) => [i.provider || i.icon, i.icon])).values()]; };
  // classifierOptions: what a group's classifier is picked from: Jev, the
  // routing groups but the group itself (it would ask itself), then the
  // models; classifierName says one as a picked chip does
  const classifierOptions = (self) => {
    const opt = (x) => ({ value: x.id, label: x.name || x.id, note: x.providerName, icon: x.icon, group: x.providerName, ref: x.id, context: x.context, free: x.free, zero: x.zero });
    const subs = (groups?.groups || []).filter((x) => !x.hidden && x.id !== self)
      .map((x) => ({ value: "group/" + x.id, label: x.name, note: "group/" + x.id, icons: groupIcons(x), group: ROUTING_GROUPS, ref: "group/" + x.id }));
    return [...newestFirst(groups?.deciders || []).map(opt), ...subs, ...newestFirst(groups?.models || []).map(opt)];
  };
  const classifierName = (id) => {
    const s = subOf(id), x = [...(groups?.deciders || []), ...(groups?.models || [])].find((y) => y.id === id);
    return s ? `${s.name} · ${t("routing group")}` : x ? `${x.name || x.id} · ${x.providerName}` : id;
  };
  // offOf: a member whose provider takes no request (groupsState's
  // providerOff), said by its provider's name and model rather than a bare
  // id: the group skips it until the provider does. offShort and offWords
  // say why (its offWhy) and what puts it back: an Antigravity CLI kept to
  // agy's own sign-in was said as switched off while its switch in
  // Providers was on (Kelen_Yc on X)
  const offOf = (id) => groupIndexOf().off.get(id);
  const offShort = (i) => i.offWhy === "kept" ? t("only switching {agent}'s sign-in", { agent: i.keptTo })
    : i.offWhy === "unready" ? t("setup isn't finished") : i.offWhy === "self" ? t("it is this same magpie") : t("switched off");
  const offWords = (i) => i.offWhy === "kept" ? t("{name} only switches {agent}'s sign-in, so no request goes to it through magpie and the group skips it. To use it here, untick Only switch {agent}'s sign-in under its accounts in Providers", { name: i.name, agent: i.keptTo })
    : i.offWhy === "unready" ? t("{name} isn't set up, so the group skips it: finish setting it up in Providers", { name: i.name })
      : i.offWhy === "self" ? t("{name} is this magpie itself, so the group skips it: tick Use it anyway on it in Providers to send to it", { name: i.name })
        : t("{name} is switched off: the group skips it until it is on again", { name: i.name });
  const memberIcon = (id) => { const s = subOf(id); return s ? stackIcon(groupIcons(s)) : icon(modelOf(id)?.icon || offOf(id)?.icon || "generic"); };
  // models of one provider that would read alike (several "DeepSeek-V4.1-Flash"
  // of a plugin's sources) are said with what tells them apart (app.js's
  // modelTells), worked out once for each list the groups' state brings
  let tellsFor = null, tellsOf = null;
  const tellOf = (m) => {
    if (!m) return "";
    if (tellsFor !== groups?.models) { tellsFor = groups?.models; tellsOf = modelTells(tellsFor || [], (x) => x.name || x.id, (x) => x.id, (x) => x.provider || x.providerName || ""); }
    return tellsOf.get(m.id) || "";
  };
  const modelName = (m) => { const tell = tellOf(m); return (m.name || m.id) + (tell ? " · " + tell : ""); };
  const memberName = (id) => { const s = subOf(id), m = modelOf(id), o = !m && offOf(id); return s ? s.name : m ? modelName(m) : o ? o.model : id; };
  const memberNote = (id, g) => { const o = !subOf(id) && !modelOf(id) && offOf(id); return subOf(id) ? t("routing group") : [modelOf(id)?.providerName || o && `${o.name} · ${offShort(o)}`, memberAccount(id)?.name, makesWord(makesOf(id, g)), fixedOf(id) && fixedWords(fixedOf(id))].filter(Boolean).join(" · "); };
  // a member the group sends in its vendor's fast mode: of its own
  // (Group.Fast), or at the group's speed where its model has one and it
  // isn't held at the usual (Group.Speed, provider.MemberSpeed)
  const ownFastIn = (g, id) => !!g?.fast?.includes(id);
  const fastIn = (g, id) => !subOf(id) && (ownFastIn(g, id) || !!g?.speed && !g.standard?.includes(id) && !!(memberInfoOf(g, id) || modelOf(id))?.canFast);
  // the word for a member's speed where it is said in a line: Ultrafast
  // where the group sends it so and an account offers it (memberJSON.Ultra,
  // as its button in the editor says), else fast (OoopsHh on X: a list
  // card said fast of an Ultrafast member)
  const speedIn = (g, id) => fastIn(g, id) && t((ownFastIn(g, id) ? memberInfoOf(g, id)?.ultra : g.speed === "ultrafast" && (memberInfoOf(g, id) || modelOf(id))?.ultraOK) ? "Ultrafast" : "fast");
  // a member Free first and Cheapest first count as costing nothing: its
  // provider is Free for me, or its vendor serves it free (memberJSON.Free),
  // said whatever the group's routing, so it shows before Free first is
  // picked (jiabubu on Discord)
  const freeIn = (g, id) => !!(g && memberInfoOf(g, id)?.free);
  // memberParts: a member as who serves it (pv), its model (mn) and what
  // is said after it (at), for memberLabel's one line of text and
  // memberLine's card
  function memberParts(g, id) {
    const i = memberInfoOf(g, id), m = modelOf(id), s = subOf(id), f = fixedOf(id);
    if (s) return { pv: t("routing group"), mn: s.name, at: "" };
    const acct = memberAccount(id);
    const at = (acct ? ` · ${acct.name}` + (memberOut(g?.accounts, id) ? ` (${t("not allowed in this group")})` : "") : "") + (f ? ` · ${fixedWords(f)}` : "") + (fastIn(g, id) ? ` · ${speedIn(g, id)}` : "") + (freeIn(g, id) ? ` · ${t("free")}` : "");
    // pid: the provider, which a card's line opens (memberLine)
    const pid = m?.provider || i?.provider || "";
    if (m) return { pv: m.providerName, mn: modelName(m), at, pid };
    if (i?.providerOff) return { pv: i.name, mn: i.model, at: `${at} (${offShort(i)})`, pid };
    return i?.name ? { pv: i.name, mn: i.model, at, pid } : { pv: "", mn: id, at: "" };
  }
  function memberLabel(g, id) {
    const p = memberParts(g, id);
    return (p.pv ? p.pv + " · " : "") + p.mn + p.at;
  }
  // memberJoin: what goes between a group's members said in a line: an
  // arrow in order, else the list comma, never the " · " that parts a
  // member's provider from its model (tmr11235 on X: "Kimi Code · K3.1 Pro
  // · OpenCode Go · Kimi K3.1 Pro" read as one run of names)
  const memberJoin = (g) => g?.routing === "order" ? " → " : t(", ");
  // providerNote: a member row's note in the group's editor, its provider
  // first, a way to the provider's editor as on the card (memberLine;
  // connor_yang on Discord), then the rest as plain words
  function providerNote(pid, name, rest) {
    const sm = el("small"), more = rest.filter(Boolean);
    if (!name) return sm.append(more.join(" · ")), sm;
    const pv = el("span", "", name);
    if (pid) opens(pv, "provider", pid, t("Open {name} in Providers", { name }));
    sm.append(pv, ...more.map((x) => " · " + x));
    return sm;
  }
  // memberLine: the members on a group's card, each one piece — its
  // provider quiet, its model after — parted by memberJoin. On a card
  // (named), the provider's name opens its editor, as Routing's names do
  // (opens); a picking row's is plain words
  function memberLine(g, ids, offs, named) {
    const line = el("div", "mem");
    ids.forEach((id, n) => {
      if (n) line.append(el("span", "sep", memberJoin(g)));
      const p = memberParts(g, id), b = el("span", "mbr");
      if (p.pv) {
        const pv = el("span", "pv", p.pv);
        if (named && p.pid) opens(pv, "provider", p.pid, t("Open {name} in Providers", { name: p.pv }));
        b.append(pv, " ");
      }
      b.append(el("span", "mn", p.mn));
      const at = p.at + (offs && g.off?.includes(id) ? ` (${t("off")})` : "");
      if (at) b.append(at);
      line.append(b);
    });
    return line;
  }
  // groupBand: where a group is listed on the page, each band in the order
  // the user arranged: pinned (on, then off), the user's own (on, then
  // off), then the ones magpie found. The page's order alone: agents'
  // pickers and the groups a request falls back to follow the arranged
  // order (provider.PinGroup)
  const groupBand = (g, off = g.disabled) => (g.auto ? 4 : g.pinned ? 0 : 2) + (off ? 1 : 0);
  // gStay: a group switched on or off while the reader is on the page keeps
  // its place in the list, listed as on or off as it was before the switch,
  // until they leave the page (Jiabubu on Discord: the row went to the other
  // part of the list and the page followed it there, so which switch was
  // clicked was lost). listBand is the band it is listed in now.
  const gStay = new Map();
  const listBand = (g) => groupBand(g, gStay.has(g.id) ? gStay.get(g.id) : g.disabled);
  // foundApart: the found groups are a section of their own, under the
  // user's, when there are both
  const foundApart = () => {
    const l = groups.groups.filter((g) => !g.hidden);
    return l.some((g) => g.auto) && l.some((g) => !g.auto);
  };
  // gFoundOpen: that section unfolded, as the reader left it (folded at
  // first: the groups they made are what they come here to change)
  let gFoundOpen = false;
  try { gFoundOpen = localStorage.getItem("magpie.routingFoundOpen") === "1"; } catch {}
  const gFoundHead = el("div", "rt-gfoundfold");
  const gFoundBtn = el("button", "");
  gFoundBtn.type = "button";
  gFoundBtn.onclick = async () => {
    // a found group's editor folds away with them, its changes asked first
    const ed = gEdit?.id && groups.groups.find((g) => g.id === gEdit.id);
    if (gFoundOpen && ed?.auto) {
      if (groupDirty() && !(await confirmDiscard())) return;
      gEdit = null;
    }
    gFoundOpen = !gFoundOpen;
    try { localStorage.setItem("magpie.routingFoundOpen", gFoundOpen ? "1" : "0"); } catch {}
    renderGroups();
    gFoundBtn.focus({ preventScroll: true });
  };
  gFoundHead.append(gFoundBtn);
  function foundFold(n, open, held) {
    gFoundBtn.replaceChildren(el("span", "", t("Found by magpie")), el("span", "note", String(n)));
    gFoundBtn.setAttribute("aria-expanded", open ? "true" : "false");
    gFoundBtn.disabled = held;
    gFoundHead.classList.toggle("open", open);
    return gFoundHead;
  }
  function renderGroups(filterOnly = false) {
    if (!groups) return;
    // not under a row being dragged: it is drawn when let go
    if (groupArranging) { groupRenderPending = true; return; }
    steady(() => drawGroups(filterOnly), gView());
  }
  // gSel: the groups picked to be removed together, while picking (lc on
  // Discord: they could only be removed one at a time); null otherwise
  let gSel = null;
  // gQ: the groups filtered by name and by the models in them, as many
  // as there may be (PAMI on Discord); kept across redraws, never taken
  // out of the page while it is there
  const gQ = el("input", "sess-filter rt-gfilter");
  gQ.type = "search";
  gQ.spellcheck = false;
  gQ.autocomplete = "off";
  // typed into up in the bar (or the held row), the page goes where the
  // matches put it, the reader's own move: a click's hold on the filter
  // (app.js) took its move between the bar and its row, as the list grew
  // too short to scroll, for the page's and pulled the page down after it,
  // off the matches, the filter flapping up and down (scrollOnPurpose)
  gQ.oninput = (e) => { if (gAway()) window.scrollOnPurpose?.(e, 400); renderGroups(true); gQToList(); };
  gQ.onkeydown = (e) => { if (e.key === "Escape" && gQ.value) { e.stopPropagation(); gQ.value = ""; renderGroups(true); } };
  // gImport: Import a group's box (laincatx on X): the text pasted, kept
  // in the page across redraws as gQ is, and what the import added and
  // left out once it has; null while closed
  let gImport = null;
  let gSmart = null; // smart create's state (smartBox)
  const gImportText = el("textarea", "rt-gimport-text");
  gImportText.spellcheck = false;
  gImportText.rows = 4;
  gImportText.onkeydown = (e) => { if (e.key === "Escape") { e.stopPropagation(); closeImport(); } };
  // groupMatches: every word of the filter in the group's name, id, or a
  // member's id or label (its provider and model names)
  function groupMatches(g, words) {
    try { return hayMatches(g, words); } catch { return true; } // a group that can't be read is shown, flagged
  }
  function hayMatches(g, words) {
    const ix = groupIndexOf();
    if (ix.searchLocale !== locale) { ix.searchLocale = locale; ix.search = new WeakMap(); }
    let hay = ix.search.get(g);
    if (hay === undefined) {
      hay = [g.name, g.id, "group/" + g.id, g.ref || "", ...g.members.flatMap((id) => [id, memberLabel(g, id)]), ...(g.patterns || []).map((p) => p.pattern)].join("\n").toLowerCase();
      ix.search.set(g, hay);
    }
    return words.every((w) => hay.includes(w));
  }
  // rowOrFlag: a group's row, or when drawing it fails, a row that says so
  // with its name, while every other group is drawn as ever (#1585)
  function rowOrFlag(g, draw) {
    try { return draw(); } catch (e) {
      console.error("routing group", g.id, e);
      const row = el("div", "rt-group off rt-gbad");
      row.dataset.id = g.id;
      const main = el("div", "main"), nm = el("div", "nm");
      nm.append(el("b", "", String(g.name || g.id)), el("code", "mdl", g.ref || "group/" + g.id));
      main.append(nm, el("div", "mem", t("This group can't be shown: {error}", { error: e?.message || String(e) })));
      row.append(el("span", "ics"), main);
      return row;
    }
  }
  // the groups' rows say what is left of their accounts (groupQuota):
  // drawn again when the Usage page's readings are new, unless a group is
  // under the reader's hands
  let groupsQuotas;
  function groupsReadAgain() {
    if (groups && typeof quotas !== "undefined" && quotas !== groupsQuotas) drawGroupsFree();
  }
  // groupQuota: a line a provider of the group's members, what is left of
  // the accounts the group can send it through, together (CryptoSarom on
  // X), as one figure (chen2652 on Discord: a wall of every window's
  // numbers, to add up by hand): the provider's name, a bar as long as
  // what is left (empty when used up) and "1,145 / 1,500 credits left" or
  // "7d 62% left", each part in a column of its own the same on every
  // row, so the bars line up under each other whatever the names' widths
  // (planFigure picks the window). Every window, and how many accounts, on
  // hover. From the Usage page's readings (mergeQuotas over two or more
  // accounts, one account's own), nothing read for it; a member that is a
  // group, whose provider is off, or that the group doesn't send to
  // (barMember: switched off in it, not a manual group's pick) has none,
  // as the Tokens row counts none of its accounts. Each account's own is
  // on the Usage page.
  // A member a Remote magpie serves has the remote's cards of the
  // provider serving it there (memberCards; baranwang on X: a remote's
  // subscriptions count as this computer's own), named as the Usage page
  // names them ("ChatGPT · Office"). Its accounts' names stay off the line
  // and its hover, as a local provider's do.
  function groupQuota(g) {
    if (!Array.isArray(quotas)) return [];
    const routed = routedMembers(g), seen = new Set(), lines = [];
    for (const i of g.memberInfo || []) {
      if (!barMember(g, i, routed)) continue;
      const { key, subs } = memberCards(i, g);
      if (seen.has(key)) continue;
      seen.add(key);
      if (!subs.length) continue;
      const pv = i.cards ? subs[0].name || key : i.name || i.provider;
      // an account with a balance alone is read (memberCards), its
      // balance added up with the others' (mergeQuotas)
      const read = subs.filter((q) => !q.error && (q.windows?.length || q.balance));
      // the figure is of the windows that stop the accounts (stopping):
      // a window a plugin sets aside (WorkBuddy's plan and extra credits,
      // beside the Total credits) is on hover only
      let ws, stops, unknown;
      if (read.length === 1) [ws, stops, unknown] = [read[0].windows || [], stopping(read[0]).windows || [], subs.length - 1];
      else {
        // mergeQuotas is quotaall.js's: once it is in, the groups are drawn again
        if (!window.mergeQuotas) { quotaAllJS().then(() => { groupsQuotas = null; }); return []; }
        // accounts on several plans have no share in common: each plan's
        // is a row of its own there (plan), which one figure would say for
        // all of them (HuanCheng Bai on Discord: two Pros' 5 hours used up
        // read as a Max's too), so only what adds up whatever the plan is
        // said, as a fold says it (foldQuota)
        const all = mergeQuotas(subs), alike = (w) => w.plan === undefined;
        // a window some accounts have no data for is none that stops them
        // (foldQuota's stops)
        [ws, stops, unknown] = [all.windows.filter(alike), mergeQuotas(subs.map(stopping)).windows.filter((w) => alike(w) && !w.without), all.unknown + (all.unread || 0)];
      }
      ws = familyWindows(ws) || [];
      if (!ws.length) continue;
      const fig = planFigure(familyWindows(stops) || []) || planFigure(ws.filter((w) => !w.without));
      if (!fig) continue;
      const line = el("div", "mem rt-gquota rt-gplan");
      const name = el("span", "pv");
      name.append(el("span", "n", pv));
      const bar = el("span", "rt-pbar" + (fig.fill == null ? " none" : "")), bi = el("i");
      bi.style.width = (fig.fill || 0) + "%";
      bar.append(bi);
      const said = el("span", "fig");
      said.append(el("span", "", fig.text));
      if (unknown) said.append(el("span", "unk", " · " + t("{n} couldn't be read", { n: unknown })));
      line.append(name, bar, said);
      line.dataset.provider = key;
      line.title = tipLines(pv, subs.length > 1 && t("{n} accounts", { n: subs.length }),
        ...ws.map((w) => winName(w) + (w.plan ? " · " + planName(w.plan) : "") + " " + quotaText(w) + noData(w)),
        unknown && t("{n} couldn't be read", { n: unknown }),
        t("What is left of this provider's accounts the group can use, together: amounts of one unit added up, a share the mean of the accounts on one plan. Each account is on the Usage page."));
      lines.push(line);
    }
    return lines;
  }
  // planRest: the members of g shown on its card that no bar of bars
  // (groupQuota's, one a provider) stands for: a member that is a group,
  // whose provider is off or has no plan read, or one switched off in the
  // group (said "(off)"), whose provider's bar is the members' on. Null when no member has a
  // bar, so the card's line is the same with the plans shown or hidden
  function planRest(g, bars) {
    if (!bars.length) return null;
    const barred = new Set(bars.map((l) => l.dataset.provider));
    const routed = routedMembers(g);
    const has = (id) => { const i = memberInfoOf(g, id); return !!i && barMember(g, i, routed) && barred.has(memberCards(i).key); };
    const shown = shownMembers(g);
    return shown.some(has) ? shown.filter((id) => !has(id)) : null;
  }
  // memberCards: the Usage page's cards a member's bar is drawn from,
  // and what they are kept by: its provider's own, or, for a member a
  // Remote magpie serves (i.cards, provider.RemoteCardOf), the cards that
  // magpie told of the provider serving it there, at its path or the
  // nearest parent that has any ("office/relay" for "office/relay/strata"),
  // never the card standing for the remote itself
  // An account with a balance and no window beside ones with windows (a
  // MiniMax Code account with no credits batch live, CryptoSarom on X) is
  // one of them all the same, its balance added up with theirs; keys with
  // balances alone have no bar
  // With g, a local provider's cards are those of the accounts g may send
  // it through (heldCards)
  function memberCards(i, g) {
    const read = (q) => q.error || q.windows?.length;
    // an account turned off or paused (off) is none the group can use (蛋仔 on Discord)
    const of = (list) => list.some(read) ? list.filter((q) => !q.off && (read(q) || q.balance)) : [];
    if (!i.cards) return { key: i.provider, subs: of(heldCards(g, i.provider, quotas.filter((q) => !q.from && q.provider === i.provider))) };
    for (let k = i.cards; k.length > i.provider.length && k.includes("/"); k = k.slice(0, k.lastIndexOf("/"))) {
      const subs = of(quotas.filter((q) => q.from && q.provider === k));
      if (subs.length) return { key: k, subs };
    }
    return { key: i.cards, subs: [] };
  }
  // heldCards: of cards, provider pid's, those of the accounts g may
  // send it through, as the gateway holds it (abcd___1 on Discord: a group
  // held to one of a provider's accounts had a bar of all of them): one
  // its accounts allow (groupAllows), and, when each member of pid it
  // sends to is pinned to an account (memberAccount), one of those. A
  // card tied to no account groups.accounts lists stays: which it is
  // isn't known
  function heldCards(g, pid, cards) {
    const list = g && groups?.accounts?.[pid];
    if (!list?.length) return cards;
    const lc = (x) => String(x || "").trim().toLowerCase();
    const pins = routedMembers(g).filter((id) => memberInfoOf(g, id)?.provider === pid).map(memberAccount);
    const only = pins.length && pins.every(Boolean) ? new Set(pins.map((a) => lc(a.id))) : null;
    const idOf = (q) => (q.key && list.find((a) => a.key && lc(a.id) === lc(pid + "/" + q.key)) || q.user && list.find((a) => !a.key && lc(a.user) === lc(q.user)))?.id;
    return cards.filter((q) => { const a = idOf(q); return !a || groupAllows(g.accounts, a) && (!only || only.has(lc(a))); });
  }
  // windowHours: how long a window runs, from its name ("5 hours", "7
  // days · Opus", "Weekly", "Month"); Infinity when it doesn't say (a
  // plan's credits)
  function windowHours(w) {
    const hours = { minute: 1 / 60, hour: 1, day: 24, week: 168, month: 720 };
    const m = /^(\d+)\s*(minute|hour|day|week|month)s?\b/i.exec(w.name || "");
    if (m) return m[1] * hours[m[2].toLowerCase()];
    const k = /^(minute|hour|da(?=y|ily)|week|month)/i.exec(w.name || "")?.[1].toLowerCase();
    return k ? hours[k === "da" ? "day" : k] : Infinity;
  }
  // planFigure: a provider's figure on a group's row (groupQuota), as
  // the Routing page has its accounts: the bar is the plan's window
  // (planWindow: its credits, else its longest), and the words are every
  // window in one short run (winsSay), one used up named after them with
  // when it is back (chen on Discord: "5h 0% left" beside "Weekly 9.1%
  // left" and "10,201.61 / 13,630 credits left", a different window each
  // row). What is left, the number the bar shows, comes first, as the
  // Routing page's rows and folds say it (chen in #help, v0.1.5692:
  // "5h used up · Weekly used up · back in 3 d" read ahead of "3.94 / 20
  // credits left"); the bar's own window used up is its empty bar and its
  // figure. A wallet says its balance with no bar. Null with nothing to
  // say.
  function planFigure(ws) {
    const has = ws.filter((w) => !w.text && !w.unlimited && (w.limit > 0 || w.used != null));
    if (has.length) {
      // planWindow's pick, credits read with no share yet (one account's)
      // counted by their limit
      // (or the shortest, barShort, as barWindow)
      const w = has.reduce((a, b) => { const ha = windowHours(a), hb = windowHours(b); return (barShort ? hb < ha : hb > ha) || (hb === ha && leftOf(b) < leftOf(a)) ? b : a; });
      const out = has.filter((x) => x !== w && usedUp(x));
      const text = [winsSay(has.filter((x) => !out.includes(x))), ...out.map(spentSay)].filter(Boolean).join(" · ");
      return { w, fill: Math.round(100 * leftOf(w)), text };
    }
    const bal = ws.find((w) => w.balance != null);
    if (bal) return { w: bal, fill: null, text: quotaText(bal) };
    if (ws.some((w) => w.unlimited)) return { w: ws.find((w) => w.unlimited), fill: 100, text: t("Unlimited") };
    return null;
  }
  // savingLine: what the group's calls of the last 7 days cost, and how
  // much less than the same calls on its priciest member alone
  // (/api/groups/savings: list prices, a plan's calls too), so routing's
  // worth is seen where it is set (Ramp's router.com shows the same sum)
  // savingsAway: each group's line is put away by its own switch,
  // Settings › General › Advanced's Savings on group cards (noGroupSavings,
  // its line's Hide this line; chen, 12-07), or by Routing savings Off
  // (noSavings), which hides all of it. Not by the page's panel's Hide
  // (noSavingsPanel): since the lines have their own switch, a hidden panel
  // left them hidden under a switch that said On (chen, 12-16); routing.css
  // hides a line drawn before, at once
  const savingsAway = () => { const d = document.documentElement.dataset; return d.savings === "off" || d.groupSavings === "off"; };
  new MutationObserver(() => { if (!savingsAway()) askSavings(); }).observe(document.documentElement, { attributes: true, attributeFilter: ["data-savings", "data-group-savings"] });
  // hideSavingLines: a line's right-click menu, Hide this line, puts every
  // group's line away (settings.NoGroupSavings), the panel and the small
  // cards kept; the status line says where it comes back. Not the card's
  // own menu: the line is what is pointed at
  function savingLineMenu(e) {
    e.preventDefault();
    e.stopPropagation();
    const again = agentMenu?.anchor === e.currentTarget;
    closeAgentMenu();
    if (again) return;
    openRowMenu(e.currentTarget, [{ name: "Hide this line", icon: EYE_OFF, run: hideSavingLines }], { x: e.clientX, y: e.clientY });
  }
  async function hideSavingLines() {
    const root = document.documentElement.dataset, was = state.settings?.noGroupSavings;
    root.groupSavings = "off";
    // said with the lines gone, not once the write lands (chen, 12-18),
    // and marked in state.settings at once: a state read or saved.js's
    // sync() while the write is out would draw them again from the old
    // settings (app.js keeps state.settings while a write overlaps)
    state.settings = { ...state.settings, noGroupSavings: true };
    status(t("Line hidden; Savings on group cards in Settings › General › Advanced brings it back"), "ok", 6000);
    try {
      prefs = await writingPrefs(api("settings/savings", { groups: false }));
      state.settings = prefs;
    } catch (err) {
      state.settings = { ...state.settings, noGroupSavings: was };
      delete root.groupSavings;
      statusTErr(err);
      return;
    }
    window.routingSavedShown?.();
  }
  // Once the week is read, every group that could route between two or
  // more members has a line, while the switch says On: one that saved
  // nothing says so, $0 (chen, 12-16: the switch was On and no card had a
  // line). A group the answer leaves out, or with no call, says $0 saved
  // and why on hover: no call of a known price this week, or fewer than
  // two members of a known price. No line while the week is unknown
  // (gSavings null: not read, or the read failed)
  function savingLine(g) {
    if (!gSavings || shownMembers(g).length < 2) return null;
    const s = gSavings[g.id], nil = (costInYuan() ? "¥" : "$") + "0";
    const unpriced = s?.unpriced > 0 ? " " + t(s.unpriced === 1 ? "{n} call had no known price and is not counted" : "{n} calls had no known price and are not counted", { n: s.unpriced }) + "." : "";
    let line;
    if (s && s.calls > 0 && s.member) {
      const model = memberLabel(g, s.member), saved = s.alone - s.cost;
      line = el("div", "mem rt-gsave", t("{cost} in 7 days, {saved} less than on {model} alone", { cost: usd(s.cost), saved: saved >= 0.01 ? usd(saved) : nil, model }));
      line.title = t("What the group's calls of the last 7 days cost at list prices, a plan's calls too, against {alone} for the same calls on {model}, its priciest member.", { alone: usd(s.alone), model }) + unpriced;
    } else {
      line = el("div", "mem rt-gsave", t("{saved} saved in 7 days", { saved: nil }));
      line.title = t("Saved against the group's priciest member, from its calls of the last 7 days at list prices: none yet with a known price, or fewer than two members with a known price.") + unpriced;
    }
    line.oncontextmenu = savingLineMenu;
    return line;
  }
  // creditParts: the windows set aside that w, a whole counted in
  // credits, adds up (WorkBuddy's Credits and Extra credits under its
  // Total credits): those that renew with it, by a reset of their own,
  // and those that don't, each package ending on its own day. Null
  // unless both kinds are there and their limits make w's
  function creditParts(q, w) {
    const ps = (q?.windows || []).filter((x) => x.aside && x.limit > 0 && !x.text && x.unit === w.unit);
    const sum = ps.reduce((a, x) => a + x.limit, 0);
    if (!(Math.abs(sum - w.limit) <= 0.005 * w.limit)) return null;
    const renew = ps.filter((x) => x.resetsAt), keep = ps.filter((x) => !x.resetsAt);
    return renew.length && keep.length ? { renew, keep } : null;
  }
  // wholeCredits: what w holds this window, in its credits: the limit
  // of what renews with it, and of what doesn't only what is left. An
  // extra pool's limit is every package it was ever given, not this
  // month's (chen in #help: "13M / 36M" had the extra credits' whole
  // history in it)
  function wholeCredits(q, w) {
    const p = creditParts(q, w);
    if (!p) return w.limit;
    return p.renew.reduce((a, x) => a + x.limit, 0) + p.keep.reduce((a, x) => a + Math.max(0, x.limit - Math.max(0, x.amount || 0)), 0);
  }
  // lapsing: what of left ends before w starts again, in tokens at per
  // a unit, and when the first of it does (runsOutAt, runsOut: WorkBuddy's
  // extra credits come in packages that each end on their own day). Only
  // the soonest batch is told, so it is at least that (chen in #help)
  function lapsing(w, left, per) {
    const at = w.runsOutAt ? Date.parse(w.runsOutAt) : 0, end = w.resetsAt ? Date.parse(w.resetsAt) : 0;
    if (!(at > Date.now() && end > at && w.runsOut > 0 && left > 0)) return {};
    return { lapse: Math.round(Math.min(w.runsOut, left) * per), lapseAt: at };
  }
  // windowTokens: what an account's window holds in tokens, whole and
  // left, and how that was told (how): its own count when the vendor
  // counts in tokens (a Marvis key's 10,000,000 token); in a window
  // counted in credits, its credits over what a token of the group's
  // models costs there (rate: /api/usage/groups' rates, from what the
  // calls said they cost), so a group of a dear model is told fewer
  // tokens than one of a cheap model on the same accounts (chen on
  // Discord); in a window whose vendor tells only a share used, its
  // whole in money (spend: what magpie spent through it at API prices
  // over how far the share fell, chen on Discord again) over what a
  // million of the group's tokens cost there at those prices (cost:
  // /api/usage/groups' costs, else the account's own calls'); else its
  // whole as the Usage page reckons it (WindowHolds: what magpie routed
  // through the account in it, over the share used) times the share
  // left. Null when none is known: under 5% used, no reset clock,
  // nothing routed in it yet, readings that don't bear it out
  const CREDIT_UNIT = /credit|积分|^pts$|^points?$/i;
  function windowTokens(w, rate, cost, q) {
    if (!w || w.notReadSince) return null;
    const unit = String(w.unit || "").trim(), used = Math.max(0, w.amount || 0);
    if (w.limit > 0 && /^tokens?$/i.test(unit)) { const left = Math.max(0, w.limit - used); return { whole: w.limit, left, how: "tokens", ...lapsing(w, left, 1) }; }
    if (w.limit > 0 && rate?.perM > 0 && CREDIT_UNIT.test(unit)) {
      const per = 1e6 / rate.perM, left = Math.max(0, w.limit - used), whole = wholeCredits(q, w);
      return { whole: Math.round(Math.max(left, whole) * per), left: Math.round(left * per), how: "credits", split: whole !== w.limit, ...lapsing(w, left, per) };
    }
    // a provider whose calls price themselves in credits is told by them
    // or not at all: what magpie routed leaves use outside magpie out
    if (rate && w.limit > 0 && CREDIT_UNIT.test(unit)) return null;
    const perM = cost?.perM > 0 ? cost.perM : w.spend?.perM;
    if (w.spend?.cost > 0 && perM > 0) {
      const per = 1e6 / perM;
      return { whole: Math.round(w.spend.cost * per), left: Math.round(w.spend.cost * leftOf(w) * per), how: "spend" };
    }
    const whole = w.holds?.tokens;
    return whole > 0 ? { whole, left: Math.round(whole * leftOf(w)), how: "holds" } : null;
  }
  // notCounted: why an account's window holds no figure, in a few words,
  // each of the Usage page's reasons (holdsWhy) its own, and first why
  // its spend against its share used (spendWhy) bore none out. A balance
  // beside its plan (paidApart in usage) is said as what it is: which of
  // the two paid magpie's calls isn't known, not that the balance did
  // (chen on Discord, v0.1.5987)
  function notCounted(q, w, rate) {
    if (q.error) return t("magpie couldn't read its usage");
    if (!w) return t("its vendor tells no share used");
    if (w.notReadSince) return t("not read since its window started again");
    if (rate && !(rate.perM > 0) && CREDIT_UNIT.test(String(w.unit || "").trim())) return t("too few calls here said what they cost to price its tokens ({calls} of {need})", { calls: rate.calls || 0, need: 3 }); // priceCalls in group_tokens.go
    const spendWhy = {
      short: t("its window starts again every few hours, too soon to reckon from"),
      few: t("too few readings of its share used to reckon from"),
      still: t("its share used has moved too little to reckon from"),
      outside: t("too much of it was used outside magpie to reckon from"),
      unsteady: t("its share used doesn't follow magpie's spend closely enough"),
      unpriced: t("some of magpie's calls through it have no known price"),
      none: t("magpie sent nothing through it in this window"),
      balance: t("it has a balance beside its plan, so which of them paid for magpie's calls isn't known"),
    }[w.spendWhy];
    const holdsWhy = {
      low: t("under 5% used, too little to reckon from"),
      clock: t("its vendor tells no reset time"),
      span: t("its vendor doesn't tell how long its window runs"),
      log: t("its window began before magpie's log"),
      none: t("magpie sent nothing through it in this window"),
      credits: t("its calls may have been paid from credits"),
      balance: t("it has a balance beside its plan, so which of them paid for magpie's calls isn't known"),
    }[w.holdsWhy];
    if (spendWhy) return spendWhy;
    return holdsWhy || (q.from ? t("its calls go through another magpie, whose log this one doesn't have")
      : w.family ? t("its window counts only some models' calls")
      : w.pool ? t("the models sharing its window aren't known")
      : w.aside ? t("using its window up doesn't stop the account")
      // planSpends: a card naming no account is told only as its
      // provider's one card, whose every call is its own
      : !q.user && quotas.filter((x) => !x.from && x.provider === q.provider).length > 1 ? t("it names no account, so which of its provider's calls are its own isn't known")
      : t("not reckoned yet"));
  }
  // tokenWindows: a card's windows in the order its tokens are tried:
  // the one its bar is (barWindow), then the others, longest first
  function tokenWindows(ws) {
    const bar = barWindow(ws);
    if (!bar) return [];
    const rest = ws.filter((w) => w !== bar && !w.unlimited && !quotaNoShare(w));
    rest.sort((a, b) => windowHours(b) - windowHours(a) || (b.used || 0) - (a.used || 0)); // NaN, two endless, is a tie
    return [bar, ...rest];
  }
  // binds: whether a window holds an account's tokens for planTokens:
  // one of a day or longer (budgetSpan), credits that don't say too
  function binds(w) { return !((w.period > 0 ? w.period / 3600 : windowHours(w)) < 24); }
  // planTokens: the tokens the group's members' plans hold and have
  // left, together: each account by its window with the fewest tokens
  // left, as windowTokens has them (tokenWindows: its bar first, a tie
  // to it), since routing stops an account when any of its windows runs
  // out (Allowance.Full). chen on Discord (v0.1.5805): Command Code's
  // Credits told 2.7M left while its Weekly, used up, held every card,
  // and OpenCode's Month 4.1M while its 7 days had 1.7M. Windows of a
  // day or longer only (budgetSpan): a few hours' window is back before
  // long, and its bar says so in red. One of those used up and telling
  // no figure leaves the account at none left, out of the count with
  // when it is back. Added up over the accounts the group can send
  // through (routedMembers: a member switched off in the group, or whose
  // provider is, is none of them, an account of its provider counted only
  // through a member on), a provider once (as groupQuota's bars).
  // Pay-as-you-go members hold no figure. Each provider keeps how many
  // of its accounts were counted (n of all), each one left out with why
  // (out), the windows counted (ws) and how they were told (how); off
  // names the members switched off, said apart
  function planTokens(g) {
    const out = { whole: 0, left: 0, n: 0, all: 0, by: [], keys: [], off: [] };
    if (!Array.isArray(quotas) || g.decides) return out;
    const routed = routedMembers(g), seen = new Set();
    for (const i of g.memberInfo || []) {
      if (!g.members.includes(i.id) || i.group || !i.provider) continue;
      if (i.providerOff || (g.off || []).includes(i.id)) { if (g.routing !== "manual") out.off.push(i); continue; }
      if (!barMember(g, i, routed)) continue;
      const { key, subs } = memberCards(i, g);
      if (seen.has(key) || !subs.length) continue;
      seen.add(key);
      const rate = gTokens?.rates?.[g.id]?.[i.provider], cost = gTokens?.costs?.[g.id]?.[i.provider];
      const p = { name: i.cards ? subs[0].name || key : i.name || i.provider, whole: 0, left: 0, n: 0, all: 0, out: [], ws: [], how: new Set(), rate, cost };
      const cards = [];
      for (const q of subs) {
        // its windows as its plan bar has them: a model family's one
        // window (familyWindows), a balance alone no plan
        const ws = (familyWindows(stopping(q).windows || []) || []).filter((w) => !w.text);
        if (!q.error && !ws.length) continue;
        if (!q.error && ws.every((w) => w.unlimited)) continue; // nothing to count
        p.all++;
        const tries = (q.error ? [] : tokenWindows(ws)).map((w) => ({ w, got: windowTokens(w, rate, cost, q) }));
        cards.push({ q, tries });
      }
      for (const { q, tries } of cards) {
        const long = tries.filter((x) => binds(x.w)), spent = long.find((x) => usedUp(x.w) && !x.w.notReadSince && !(Date.parse(x.w.resetsAt) <= now()));
        const told = (long.some((x) => x.got) ? long : tries).filter((x) => x.got);
        const pick = spent?.got ? spent : spent ? null : told.reduce((a, x) => (!a || x.got.left < a.got.left ? x : a), null);
        // used up with no figure: none left, and why its whole isn't
        // told beside it (chen on Discord: Meoo's four accounts each said
        // only "Credits used up", which reads as the reason)
        if (spent && !spent.got) { p.out.push({ who: q.user ? accountShownOf(provById(q.provider), q.user) : q.name || key, why: spentSay(spent.w) + " · " + notCounted(q, spent.w, rate) }); continue; }
        if (told.length > 1 || spent) p.tight = true; // the tooltip says how the window was chosen
        const got = pick?.got, w = pick?.w;
        if (got) { p.whole += got.whole; p.left += got.left; p.n++; p.ws.push(w); p.how.add(got.how); if (got.split) p.split = true;
          if (got.lapse) { p.lapse = (p.lapse || 0) + got.lapse; p.lapseAt = Math.min(p.lapseAt || Infinity, got.lapseAt); } }
        else p.out.push({ who: q.user ? accountShownOf(provById(q.provider), q.user) : q.name || key, why: notCounted(q, tries[0]?.w || null, rate) });
      }
      if (!p.all) continue;
      out.whole += p.whole;
      out.left += p.left;
      out.n += p.n;
      out.all += p.all;
      out.by.push(p);
      out.keys.push(key);
    }
    return out;
  }
  // windowSpan: how long a window runs, to tell windows of different
  // lengths apart: its period when magpie knows it, else what its name
  // says (windowHours), else its name
  function windowSpan(w) {
    if (w.period > 0) return w.period / 3600;
    const h = windowHours(w);
    return Number.isFinite(h) ? h : "name:" + (w.name || "");
  }
  // sinceText: the earliest since of xs (WindowSpend's, WindowHolds'), a
  // date and time; "" with none
  function sinceText(xs) {
    const at = Math.min(...xs.map((x) => Date.parse(x.since || "")).filter((n) => n > 0));
    return Number.isFinite(at) ? dateFmt({ month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", ...hourClock() }).format(new Date(at)) : "";
  }
  // sharedWith: how many other groups send through the accounts this
  // one counts, by the members each sends to (routedMembers): what is
  // left is theirs as much as its own
  function sharedWith(g, keys) {
    if (!keys.length) return 0;
    return (groups?.groups || []).filter((x) => x.id !== g.id && !x.hidden && !x.decides && !x.disabled
      && (x.memberInfo || []).some((i) => !i.group && !i.providerOff && i.provider && routedMembers(x).includes(i.id) && keys.includes(memberCards(i).key))).length;
  }
  // tokenTip: the row's tooltip. What is left comes first and alone:
  // plan accounts only, for each provider its window, the figure, n of
  // its accounts and how it was reckoned, each account left out with
  // why; windows of different lengths, and accounts other groups share,
  // said. Then what the group's calls took, which is every member's,
  // plans or not, and not drawn from what is left
  function tokenTip(g, est, week, prev) {
    const lines = [], week7 = [];
    if (est.all) {
      lines.push(t("Left now in its members' plans, pay-as-you-go aside: {n} of {total} accounts counted", { n: est.n, total: est.all }));
      if (!est.whole) lines.push(t("None of them can be reckoned yet, so the total isn't known. That doesn't mean none is left."));
      for (const p of est.by) {
        const names = [...new Set(p.ws.map((w) => winName(w)))].join(", ");
        const soon = p.ws.map((w) => w.resetsAt && new Date(w.resetsAt)).filter((d) => d > Date.now()).sort((a, b) => a - b)[0];
        lines.push("• " + p.name + (names ? " · " + names : "") + (soon ? " · " + resetInText(soon) : "") + ": "
          + (p.whole ? t("≈ {n} of {whole} tokens left", { n: fmtN(p.left), whole: fmtN(p.whole) }) : t("not reckoned yet"))
          + " · " + t("{n} of {total} accounts", { n: p.n, total: p.all }));
        if (p.how.has("credits")) lines.push("   " + t(p.rate.average ? "at ≈ {n} credits per 1M tokens, what every call here cost together, as no call of {models} said its cost ({calls} calls)"
          : p.rate.byUse ? "at ≈ {n} credits per 1M tokens, what {models} cost here, weighed by the group's own use ({calls} calls)"
          : "at ≈ {n} credits per 1M tokens, what {models} cost here, each alike ({calls} calls)",
        { n: fmtN(Math.round(p.rate.perM)), models: (p.rate.models || []).join(", "), calls: p.rate.calls }));
        // groupRate.fit: each model priced at the group's own input, output and cache reads
        if (p.how.has("credits") && p.rate.fit) lines.push("   " + t("priced by the group's own mix of input, output and cache reads"));
        if (p.split) lines.push("   " + t("extra credits don't start again with the plan's, so they count by what is left of them"));
        if (p.how.has("spend")) {
          // the whole in money, from magpie's spend against the share's
          // fall, and what a million of the group's tokens cost there
          const sp = p.ws.filter((w) => w.spend?.cost > 0).map((w) => w.spend);
          const whole = sp.reduce((a, x) => a + x.cost, 0);
          lines.push("   " + t(sp.every((x) => x.sure === "measured") ? "≈ {cost} a window at API prices: what magpie spent through it until it ran out"
            : sp.some((x) => x.sure === "medium") ? "≈ {cost} a window at API prices, a rough fit of magpie's spend through it against its share used"
              : "≈ {cost} a window at API prices, from magpie's spend through it against its share used", { cost: usd(whole) }));
          // groupRate.average: none of the group's models priced on this
          // provider, so the price is every call's here together (chen)
          lines.push("   " + (p.cost?.perM > 0 ? t(p.cost.average ? "at ≈ {n} per 1M tokens, what every call here cost together at API prices, as no call of {models} was priced here ({calls} calls)"
            : "at ≈ {n} per 1M tokens, what {models} cost at API prices", { n: usd(p.cost.perM), models: (p.cost.models || []).join(", "), calls: p.cost.calls })
            : t("at ≈ {n} per 1M tokens, what its calls cost at API prices", { n: usd(sp[0].perM) })));
          // how sure: the readings the fit stands on, since when, and its
          // worst fit (chen: 13 readings since Dec 4 told a month's whole)
          const reads = sp.reduce((a, x) => a + (x.readings || 0), 0);
          if (reads > 0 && sinceText(sp)) lines.push("   " + t("from {n} readings since {when}, r² {r2}", { n: reads, when: sinceText(sp), r2: Math.min(...sp.map((x) => x.r2 ?? 1)).toFixed(3) }));
          // the vendor's own count beside it: the dollars are no price of
          // its credits (chen: "6.06 / 10 credits" was nowhere)
          const counted = p.ws.filter((w) => w.spend?.cost > 0 && w.limit > 0);
          if (counted.length) {
            const limit = counted.reduce((a, w) => a + w.limit, 0), left = counted.reduce((a, w) => a + Math.max(0, w.limit - Math.max(0, w.amount || 0)), 0);
            lines.push("   " + t("{count} left by its vendor's own count. The dollars are magpie's calls at API prices, not a price of its credits.",
              { count: (countFormat.format(left) + " / " + countFormat.format(limit) + (counted[0].unit ? " " + t(counted[0].unit) : "")).trim() }));
          }
        }
        if (p.lapse) lines.push("   " + t("at least {n} of the tokens left run out before it starts again, the first {when}", { n: fmtN(p.lapse), when: resetClock(new Date(p.lapseAt)) }));
        if (p.how.has("holds")) {
          lines.push("   " + t("from the tokens magpie sent through it over the share used: use outside magpie makes it low"));
          const hs = p.ws.filter((w) => !(w.spend?.cost > 0) && w.holds?.tokens > 0).map((w) => w.holds), calls = hs.reduce((a, x) => a + (x.routed?.calls || 0), 0);
          if (calls > 0 && sinceText(hs)) lines.push("   " + t(calls === 1 ? "from 1 call since {when}" : "from {n} calls since {when}", { n: calls, when: sinceText(hs) }));
        }
        if (p.how.has("tokens")) lines.push("   " + t("counted in tokens by its vendor"));
        for (const o of p.out) lines.push("   " + o.who + ": " + o.why);
      }
      if (est.by.some((p) => p.tight)) lines.push(t("Each account is counted by its window with the fewest tokens left, of those a day or longer: routing stops it when any runs out."));
      const spans = new Set(est.by.flatMap((p) => p.ws.map(windowSpan)));
      if (spans.size > 1) lines.push(t("The windows run for different lengths: the sum is what each has left now, before it starts again."));
      const others = sharedWith(g, est.keys);
      if (others) lines.push(t(others === 1 ? "Another group sends through these accounts too, so what is left is shared with it." : "{n} other groups send through these accounts too, so what is left is shared with them.", { n: others }));
    }
    // the members switched off, by name: their accounts are in no count above
    if (est.off.length && (est.all || week)) {
      const names = [...new Set(est.off.map((i) => i.name || (groups?.models || []).find((m) => m.id === i.id)?.providerName || i.provider))];
      lines.push(t("Switched off in this group, so not counted: {names}", { names: names.join(", ") }));
    }
    if (week) {
      week7.push(prev ? t("The group's calls took {n} tokens in the last 7 days, {prev} in the 7 before", { n: fmtN(week), prev: fmtN(prev) })
        : t("The group's calls took {n} tokens in the last 7 days", { n: fmtN(week) }));
      week7.push(t("That is every member's, plans or not, and isn't taken from what is left."));
    }
    // the two apart, a blank line between
    return [tipLines(...lines), tipLines(...week7)].filter(Boolean).join("\n\n");
  }
  // tokenLine: the group's tokens at a glance, under its plans' bars:
  // what its plans are reckoned to hold and have left (planTokens), with
  // a bar as long as what is left and how many of their accounts it
  // counts when not all, then what the group's own calls took in the
  // last 7 days, up or down on the 7 before, and a small chart of each
  // of the 14 days (/api/usage/groups). Tokens are input and output, as
  // the Usage page counts them. Null with neither
  function tokenLine(g) {
    const est = planTokens(g);
    const use = gTokens?.groups?.[g.id], days = gTokens?.days;
    const daily = Array.isArray(use) && Array.isArray(days) && use.length === days.length && use.length >= 14 ? use : null;
    const sum = (xs) => xs.reduce((a, b) => a + (Number(b) || 0), 0);
    const week = daily ? sum(daily.slice(-7)) : 0, prev = daily ? sum(daily.slice(-14, -7)) : 0;
    if (!est.whole && !est.all && !week) return null;
    const line = el("div", "mem rt-gplan rt-gtok");
    const name = el("span", "pv");
    name.append(el("span", "n", t("Tokens")));
    const bar = el("span", "rt-pbar" + (est.whole ? "" : " none")), bi = el("i");
    bi.style.width = (est.whole ? Math.round(100 * est.left / est.whole) : 0) + "%";
    bar.append(bi);
    const fig = el("span", "fig"), say = el("span", "say");
    // each part whole on its line when a narrow card wraps them
    if (est.whole) {
      // what is left, as the bar and the plan rows over it say, whichever
      // way Usage's meters read: "used 332K / 332K" beside an empty bar
      // under rows saying "left" read as nothing used (the owner, 12-09)
      const part = el("span", "part left", t("≈ {n} / {whole} left", { n: fmtN(est.left), whole: fmtN(est.whole) }));
      say.append(part);
      // accounts left out are not dropped without a word: a part of its
      // own, in the line's grey, so a narrow card wraps it whole
      if (est.n < est.all) say.append(" ", el("span", "part of", t("{n}/{total} accounts", { n: est.n, total: est.all })));
    } else if (est.all) {
      // plan accounts, none reckoned: the total isn't known, which is not
      // none left (chen on Discord: a row of 0 of 9 said nothing at all)
      say.append(el("span", "part left unknown", t("total unknown")), " ", el("span", "part of", t("{n}/{total} accounts", { n: 0, total: est.all })));
    }
    if (week) {
      const part = el("span", "part week", t("{n} in 7 days", { n: fmtN(week) }));
      // up or down on the 7 days before, whole percents; none from nothing
      const change = prev > 0 ? Math.round(100 * (week - prev) / prev) : 0;
      if (change) part.append(" ", el("span", "trend " + (change > 0 ? "up" : "down"), (change > 0 ? "↑" : "↓") + Math.abs(change) + "%"));
      say.append(...(say.childNodes.length ? [" ", part] : [part])); // a space to break at
    }
    fig.append(say);
    if (daily && sum(daily) > 0) fig.append(tokenChart(daily.slice(-14), days.slice(-14)));
    line.append(name, bar, fig);
    line.title = tokenTip(g, est, week, prev);
    line.oncontextmenu = tokenLineMenu;
    return line;
  }
  // tokenLineMenu: a Tokens row's right-click menu, Hide this line, puts
  // every group's row away (settings.NoGroupTokens; chen on Discord,
  // 12-09), the plan bars kept; the status line says where it comes
  // back. Not the card's own menu: the row is what is pointed at
  function tokenLineMenu(e) {
    e.preventDefault();
    e.stopPropagation();
    const again = agentMenu?.anchor === e.currentTarget;
    closeAgentMenu();
    if (again) return;
    openRowMenu(e.currentTarget, [{ name: "Hide this line", icon: EYE_OFF, run: hideTokenLines }], { x: e.clientX, y: e.clientY });
  }
  async function hideTokenLines() {
    const root = document.documentElement.dataset, was = state.settings?.noGroupTokens;
    root.groupTokens = "off";
    // said with the rows gone and marked at once, as hideSavingLines'
    state.settings = { ...state.settings, noGroupTokens: true };
    status(t("Tokens hidden; Tokens on group cards in Settings › General › Advanced brings them back"), "ok", 5000);
    try {
      prefs = await writingPrefs(api("settings/group-tokens", { on: false }));
      state.settings = prefs;
    } catch (err) {
      state.settings = { ...state.settings, noGroupTokens: was };
      delete root.groupTokens;
      statusTErr(err);
    }
  }
  // tokenChart: a group's tokens a day, a bar each, the last 7 days
  // darker than the 7 before; each day's figure on hover
  function tokenChart(daily, days) {
    const W = 4, GAP = 1.5, H = 12, top = Math.max(...daily, 1);
    const s = document.createElementNS(NS, "svg");
    s.setAttribute("class", "rt-gspark");
    s.setAttribute("viewBox", `0 0 ${daily.length * (W + GAP) - GAP} ${H}`);
    s.setAttribute("aria-hidden", "true");
    daily.forEach((n, k) => {
      const h = n > 0 ? Math.max(1, H * n / top) : 0.5;
      const r = document.createElementNS(NS, "rect");
      r.setAttribute("x", k * (W + GAP));
      r.setAttribute("y", H - h);
      r.setAttribute("width", W);
      r.setAttribute("height", h);
      r.setAttribute("rx", 1);
      if (k >= daily.length - 7) r.setAttribute("class", "now");
      const tip = document.createElementNS(NS, "title");
      tip.textContent = dayName(days[k]) + " · " + t("{n} tokens", { n: fmtN(n) });
      r.append(tip);
      s.append(r);
    });
    return s;
  }
  // askTokens: the groups' tokens a day and what a token of each costs
  // in credits, asked again at most once a minute as the groups are
  // drawn, as askSavings is. The groups are drawn again only when a
  // group's days or rates changed: an answer with neither, as before
  // it, moves nothing
  let gTokens = null, gTokensAt = 0, gTokensSaid = "[{},{},{}]";
  async function askTokens() {
    if (!groups || document.body.classList.contains("panel") || Date.now() - gTokensAt < 60000) return;
    gTokensAt = Date.now();
    let got;
    // a failed read asked again in 10s, as askSavings does
    try { got = await api("usage/groups"); } catch { gTokensAt = Date.now() - 51000; setTimeout(askTokens, 10000); return; }
    const ok = got && Array.isArray(got.days) && got.groups && typeof got.groups === "object" && !Array.isArray(got.groups);
    const said = JSON.stringify(ok ? [got.groups, got.rates || {}, got.costs || {}] : [{}, {}, {}]);
    gTokens = ok ? got : null;
    if (said === gTokensSaid) return;
    gTokensSaid = said;
    if (!drawGroupsFree()) placeLines();
  }
  // decidingLine: how long the group's classifier kept its turns waiting
  // in the last 7 days (groupJSON.deciding), so what routing costs in
  // time is seen beside what it saves
  function decidingLine(g) {
    const d = g.deciding;
    if (!(d?.turns > 0)) return null;
    const line = el("div", "mem rt-gwait", t("Classifier wait {median}, p95 {p95}", { median: took(d.median), p95: took(d.p95) }));
    line.title = d.turns === 1 ? t("How long the classifier kept the one turn it was asked for in the last 7 days waiting before its first request went out")
      : t("How long the classifier kept a turn waiting before its first request went out: the median and the slowest 5% of {n} turns in the last 7 days", { n: d.turns });
    return line;
  }
  // correctionLine: how often each member's answers were corrected in the
  // week (groupJSON.corrections), beside what routing saved: a cheaper
  // member that saves by being corrected more often is seen to. Said by
  // model name, its whole label in the hover
  function correctionLine(g) {
    const cs = (g.corrections || []).filter((c) => c?.member && c.turns > 0);
    if (!cs.length) return null;
    const list = cs.map((c) => t("{model} {n} of {turns}", { model: memberParts(g, c.member).mn, n: c.corrected || 0, turns: c.turns })).join(t(", "));
    const line = el("div", "mem rt-gcorr", t("Corrected: {list}", { list }));
    line.title = t("Of the turns each member answered in the last 7 days, how many your next message said went wrong or asked again, read from its words: {list}", {
      list: cs.map((c) => t("{model} {n} of {turns}", { model: memberLabel(g, c.member), n: c.corrected || 0, turns: c.turns })).join(t(", ")),
    });
    return line;
  }
  // moveLine: how the group's turns moved between its members within the
  // turn in the week (groupJSON.moves): how many moved up to the strong
  // rule and for how many requests, how many down, so whether a move up
  // hands back soon or holds the strong price for the rest of the turn is
  // seen beside what routing saved
  function moveLine(g) {
    const m = g.moves;
    if (!(m?.turns > 0) || !(m.up > 0 || m.down > 0)) return null;
    const v = { up: m.up, down: m.down, turns: m.turns, n: m.upFor || 0, p95: m.upP95 || 0, back: m.back || 0 };
    const text = !(m.up > 0) ? t("Moved down in {down} of {turns} turns", v)
      : m.down > 0 ? t(v.n === 1 ? "Moved up in {up} of {turns} turns, for 1 request, down in {down}" : "Moved up in {up} of {turns} turns, for {n} requests, down in {down}", v)
      : t(v.n === 1 ? "Moved up in {up} of {turns} turns, for 1 request" : "Moved up in {up} of {turns} turns, for {n} requests", v);
    const line = el("div", "mem rt-gmove", text);
    line.title = m.up > 0
      ? t("Of {turns} turns in the last 7 days, {up} moved up to the hard rule's model within the turn and {down} moved down to the easy rule's once their tools settled. A turn that moved up stayed there for {n} requests at the median and {p95} at the 95th percentile, and {back} of them came back down before the turn ended.", v)
      : t("Of {turns} turns in the last 7 days, {down} moved down to the easy rule's model within the turn once their tools settled.", v);
    return line;
  }
  // askSavings: the groups' week, asked again at most once a minute as
  // the groups are drawn; drawn again only when it changed, and, as new
  // quotas are, not under an open editor or a field in use: kept for the
  // next draw. The tray panel draws no cards, so never asks; nor does a
  // page whose savings are put away (savingsAway), and it asks as soon as
  // they come back
  let gSavings = null, gSavingsAt = 0, gSavingsSaid = "";
  async function askSavings() {
    if (!groups || document.body.classList.contains("panel") || savingsAway() || Date.now() - gSavingsAt < 60000) return;
    gSavingsAt = Date.now();
    let got;
    // a read that failed is asked again in 10s, not only at a draw a
    // minute on: till then the week is unknown and no card has its line
    try { got = await api("groups/savings"); } catch { gSavingsAt = Date.now() - 51000; setTimeout(askSavings, 10000); return; }
    const said = JSON.stringify(got ?? null);
    if (said === gSavingsSaid) return;
    gSavingsSaid = said;
    gSavings = got && typeof got === "object" ? got : null;
    if (!drawGroupsFree()) placeLines();
  }
  // placeLines: each card's Tokens row and saving line, as the readings
  // now say, put into the cards drawn, in place, while a redraw waits for
  // a field or button of the reader's in the groups (drawGroupsFree):
  // neither line takes focus, so the week read is on the cards at once,
  // not once focus leaves them, and what has focus stays where it was on
  // screen. Each goes where groupRow puts it: the Tokens row after the
  // plan bars, the saving line after it, both before the lines that
  // follow. Not under an open editor: the cards are drawn when it closes
  function placeLines() {
    if (gEdit) return;
    const v = gView(), held = gsec.contains(document.activeElement) ? document.activeElement : null;
    const was = held?.getBoundingClientRect().top;
    for (const row of groupRows.values()) {
      const g = cardRows.get(row), main = row.querySelector(":scope > .main");
      if (!g || !main || g.decides) continue;
      try {
        placeLine(main, ".rt-gsave", savingLine(g), ".rt-gcorr, .rt-gmove, .rt-gwait, .pat, .clsfail");
        placeLine(main, ".rt-gtok", tokenLine(g), ".rt-gsave, .rt-gcorr, .rt-gmove, .rt-gwait, .pat, .clsfail");
      } catch (e) { console.error("routing group", g.id, e); }
    }
    const moved = held ? held.getBoundingClientRect().top - was : 0;
    if (moved) v.scrollTop += moved;
  }
  function placeLine(main, sel, line, after) {
    const was = main.querySelector(`:scope > :is(${sel})`);
    if (was && line) was.replaceWith(line);
    else if (was) was.remove();
    else if (line) main.insertBefore(line, main.querySelector(`:scope > :is(${after})`));
  }
  // the quota lines folded away from every group, as kept in this window
  // (Sdsi134a on X: with many plans the list grew long); shown, as before,
  // until the toolbar's Hide plans is clicked
  let gPlansHid = plansHidden();
  function plansButton() {
    const b = el("button", "text rt-gplans", t(gPlansHid ? "Show plans" : "Hide plans"));
    b.type = "button";
    b.title = t("What is left of each provider's accounts, under every group");
    b.onclick = () => {
      gPlansHid = !gPlansHid;
      try { localStorage.setItem("magpie.routingGroupPlans", gPlansHid ? "hidden" : "shown"); } catch {}
      b.textContent = t(gPlansHid ? "Show plans" : "Hide plans");
      gList.classList.toggle("rt-noplans", gPlansHid);
      if (gDocked) self.sideTools?.();
    };
    return b;
  }
  function drawGroups(filterOnly = false) {
    // Only input uses this path. Data, language, settings and quota redraws
    // replace the row cache, so its event handlers always use current data.
    filterOnly = filterOnly && groupRowsFor === groups && groupRowsLocale === locale;
    if (!filterOnly) {
      groupRows = new Map();
      groupRowsFor = groups;
      groupRowsLocale = locale;
      groupImportRow = null;
      gOwed = false; // the draw a reading was owed (drawGroupsFree)
    }
    if (!filterOnly) { groupsQuotas = typeof quotas === "undefined" ? undefined : quotas; queueMicrotask(askUpdates); queueMicrotask(askSavings); queueMicrotask(askTokens); }
    // the ones switched off are listed after the ones on, each part in the
    // order the user set (justacati on X); moving one still moves it in
    // that order, which is the one agents' pickers show. The ones pinned
    // come first and the ones magpie found last (groupBand), so the groups
    // the user changes aren't lost among what magpie finds (an X user)
    const listed = groups.groups.filter((g) => !g.hidden);
    const all = listed.slice().sort((a, b) => listBand(a) - listBand(b)), hidden = groups.groups.filter((g) => g.hidden);
    const words = gQ.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
    // the group being changed stays, whatever the filter
    const shown = words.length ? all.filter((g) => gEdit?.id === g.id || gSmart?.of?.id === g.id || groupMatches(g, words)) : all;
    if (gSel) gSel = new Set([...gSel].filter((id) => shown.some((g) => g.id === id)));
    if (gSel && !all.length) gSel = null;
    const own = all.some((g) => !g.auto), tpls = groups.templates || [];
    if (!filterOnly) {
      // the page's toolbar (11-06): the filter and how many there are on the
      // left, what makes or picks groups on the right, New group the one
      // filled button
      const newBtn = el("button", "text primary rt-gnew");
      newBtn.type = "button";
      newBtn.dataset.feature = "groups"; // off with them, as the note says
      newBtn.append(svg(PLUS, 11, 1.8), el("span", "", t("New group")));
      newBtn.title = t("Make a routing group of any models you like — agents pick it as one model");
      newBtn.onclick = (e) => newGroup(gAway() ? e : undefined);
      gBack.lastChild.textContent = t("Routing"); // in the language now
      const head = [gBack];
      const withQ = all.length > 1 || !!gQ.value;
      if (withQ) {
        gQ.placeholder = t("Filter groups and models");
        gQ.setAttribute("aria-label", gQ.placeholder);
        if (!gDocked) head.push(gQ);
      }
      if (all.length) head.push(el("span", "note rt-gcount", t("{n} groups · {m} on", { n: all.length, m: all.filter((g) => !g.disabled).length })));
      head.push(el("span", "grow"));
      // the buttons on the right are one group (gActs), which follows the
      // reader down into the title bar
      const acts = [];
      // up in the title bar, the filter goes first among them (gQTo)
      if (withQ && gDocked) acts.push(gQ);
      if (!gSel) acts.push(plansButton());
      // templates: a group for a common need made of the user's own models
      // in a click (provider.Templates). Cards while the user has no group of
      // their own, a menu by New group after
      if (!gSel) {
        if (own && tpls.length) acts.push(templateButton(tpls));
        // the groups others shared, on their own page (galSec), beside
        // Import (a globe alone where the toolbar is tight: max720)
        const gal = el("button", "text rt-togallery", "");
        gal.type = "button";
        gal.title = t("Group gallery");
        gal.setAttribute("aria-label", gal.title);
        gal.append(svg(GLOBE, 13, 1.5), el("span", "", gal.title));
        gal.onclick = () => window.show("gallery");
        acts.push(gal);
        const imp = el("button", "text rt-gimportbtn", t("Import"));
        imp.type = "button";
        imp.title = t("Add a routing group someone shared from their magpie");
        imp.setAttribute("aria-expanded", gImport ? "true" : "false");
        imp.onclick = (e) => gImport ? closeImport() : openImport().then(() => gImport && gReveal(e));
        acts.push(imp);
        // smart create: a group from what the user says they want
        const smart = el("button", "text rt-gsmartbtn");
        smart.type = "button";
        smart.dataset.feature = "groups";
        smart.append(svg(SPARK, 13, 1.4), el("span", "", t("Smart create")));
        smart.title = t("Say what you want and magpie drafts the group from your models");
        smart.setAttribute("aria-label", t("Smart create"));
        smart.setAttribute("aria-expanded", gSmart && !gSmart.of ? "true" : "false");
        smart.onclick = (e) => gSmart && !gSmart.of ? closeSmart() : openSmart().then(() => gSmart && gReveal(e));
        acts.push(smart);
        // several removed at once: pick them, then Remove
        if (all.length > 1) {
          const pick = el("button", "text rt-gselect", t("Select"));
          pick.title = t("Pick several groups to remove together");
          pick.onclick = async () => {
            if (groupDirty() && !(await confirmDiscard())) return;
            gEdit = null; gSel = new Set(); renderGroups();
          };
          acts.push(pick);
        }
        acts.push(newBtn);
      }
      replaceKeeping(gActs, acts);
      if (acts.length) head.push(gActs);
      // the filter stays in the page as the rest of the row is drawn again,
      // so the key being typed into it lands once (#1055)
      replaceKeeping(gHead, head);
      if (gDocked) self.sideTools?.();
      drawFound();
      drawOne();
      drawNames();
      drawDefaults();
    }
    const rows = [];
    if (!gSel && !own && !words.length && tpls.length) rows.push(templateCards(tpls));
    if (gSel) rows.push(selectBar(shown));
    if (gImport && !gSel) { groupImportRow ||= importBox(); rows.push(groupImportRow); }
    if (gSmart && !gSmart.of && !gSel) rows.push(smartBox());
    const rowFor = (id, draw) => {
      if (!groupRows.has(id)) groupRows.set(id, draw());
      return groupRows.get(id);
    };
    if (gEdit && !gEdit.id) rows.push(rowFor("", () => groupEditor(null)));
    // the groups magpie found, under the user's own, fold under one line
    // (foundFold); a filter, Select, or one of them being changed holds
    // them open
    const apart = foundApart(), found = shown.filter((g) => g.auto);
    const held = !!(words.length || gSel || found.some((g) => gEdit?.id === g.id || gSmart?.of?.id === g.id));
    const open = !apart || gFoundOpen || held;
    // Smart edit's box stands in the row of the group it changes
    for (const g of shown) {
      if (apart && g === found[0]) rows.push(foundFold(found.length, open, held));
      if (g.auto && !open) continue;
      rows.push(!gSel && gSmart?.of?.id === g.id ? smartBox() : rowFor(g.id, () => rowOrFlag(g, () => gSel ? pickedRow(g) : gEdit?.id === g.id ? groupEditor(g) : groupRow(g))));
    }
    if (!rows.length && all.length) rows.push(el("div", "none rt-gnone", t("No group or model matches “{q}”", { q: gQ.value.trim() })));
    if (!rows.length) rows.push(el("div", "none rt-gnone", groups.found === false
      ? t("No group yet. New group makes one of any models you like.")
      : t("No group yet. A model two of your providers serve becomes one on its own; New group makes one of any models you like.")));
    // the found groups removed stay removed, magpie doesn't make them
    // again: not listed, one line under the list says how many, and its
    // menu brings one back. With found groups off, none would be anyway.
    if (hidden.length && groups.found !== false && (open || !found.length)) {
      const h = el("div", "rt-ghidden");
      const b = el("button", "text rt-gremoved");
      b.type = "button";
      b.setAttribute("aria-haspopup", "menu");
      b.append(el("span", "", t(hidden.length === 1 ? "1 found group removed" : "{n} found groups removed", { n: hidden.length })), svg(CHEV, 11, 1.6));
      b.title = t("magpie doesn't make them again. Click to bring one back.");
      b.onclick = (e) => {
        e.stopPropagation();
        const again = agentMenu?.anchor === b;
        closeAgentMenu();
        if (again) return;
        openRowMenu(b, hidden.map((g) => ({ name: g.id.replace(/^auto-/, ""), icon: REAPPLY, tip: t("Bring it back"),
          run: () => groupAction("show", { id: g.id }, t("{name} is back", { name: g.id }), { keepEdit: true }) })));
      };
      h.append(b);
      rows.push(h);
    }
    // the import box's text stays in the page as the list is drawn again
    const plans = gHead.querySelector(".rt-gplans");
    if (plans) plans.hidden = !rows.some((r) => r.querySelector?.(".rt-gquota"));
    gList.classList.toggle("rt-noplans", gPlansHid);
    const was = filterOnly ? null : slotsOf();
    replaceKeeping(gList, rows);
    logoCell(all);
    gStuck();
    if (!filterOnly) { morphSlots(was); renderPools(); }
  }
  // logoCell: the rows' logo cell as wide as the widest stack in the list,
  // not the widest there could be: one logo a row leaves no blank before
  // the names (the owner, 12-04: 这里的空白是什么意思？). A disc is 20px,
  // each next one 16px on, a lone logo 16px; stackIcon draws three discs
  // at most and a "+N" one. Counted over every group listed, the ones the
  // Found by magpie fold or the filter leave out too, so no name moves
  // sideways as the fold opens or closes or the filter narrows (chen,
  // 12-16: the names jumped as the fold was clicked)
  function logoCell(list) {
    let w = 16;
    for (const g of list) {
      const k = groupIcons(g).length;
      if (k > 1) w = Math.max(w, 20 + 16 * (Math.min(k, 3) + (k > 3) - 1));
    }
    gList.style.setProperty("--rt-glogos", w + "px");
  }
  // A group's row opens into its editor and folds back into it, as a cell
  // does on iOS (the owner, 10-23): its slot goes from the height it had to
  // its new one, on a spring as it opens and on iOS's ease as it folds, the
  // list below moving with it, and what is in it comes in as it does. A
  // group saved shows it with a check by its name.
  // gMorph: the editor's slot to the group's row after a Save, which may
  // name the group anew (a new group, an id changed); gSaved: the group just
  // saved
  // gFolded: the slot whose fold keeps itself in sight, as groupAction
  // would after a Save
  let gMorph = null, gSaved = null, gFolded = null;
  // gFoldTo: a group folded from its heading held at the window's top,
  // and where its row's top goes in the view ({id, at}); morphSlots takes
  // it, or foldTo once nothing morphs
  let gFoldTo = null;
  // headLift: how far an open group's heading is held below its place, 0
  // where it is (routing.css)
  function headLift(h) {
    const ed = h.parentElement;
    return h.getBoundingClientRect().top - ed.getBoundingClientRect().top - ed.clientTop - (parseFloat(getComputedStyle(ed).paddingTop) || 0);
  }
  function foldTo(f) {
    const row = gList.querySelector(`:scope > [data-gslot="${CSS.escape(f.id)}"]`), v = row?.closest(".view");
    if (v) v.scrollTop += row.getBoundingClientRect().top - v.getBoundingClientRect().top - f.at;
  }
  // gStuck: held, the heading's ground is square at the top, rounded as
  // the ring is where it is in its place
  function gStuck() {
    const h = gList.querySelector(":scope > .rt-gedit > .ehead");
    if (h) h.classList.toggle("stuck", headLift(h) > 0.5);
  }
  document.addEventListener("scroll", gStuck, { capture: true, passive: true });
  // active slotMorph animations and their clipped slots, cancelled if the
  // Routing groups view hides mid-morph so returning never sees a paused
  // height animation holding the list at the editor's height (#10485)
  const gMorphAnims = new Set(), gMorphNodes = new Set();
  function trackSlotMorph(a, n) {
    gMorphAnims.add(a);
    if (n) gMorphNodes.add(n);
    const done = () => { gMorphAnims.delete(a); if (n) { gMorphNodes.delete(n); n.style.overflow = ""; } };
    a.finished.then(done, done);
  }
  function stopSlotMorphs() {
    for (const a of [...gMorphAnims]) a.cancel();
    gMorphAnims.clear();
    for (const n of gMorphNodes) n.style.overflow = "";
    gMorphNodes.clear();
  }
  const slotKey = (n) => n.dataset?.gslot;
  function slotsOf() {
    const m = new Map(), vt = gView().getBoundingClientRect().top;
    for (const n of gList.children) {
      const k = slotKey(n);
      if (k === undefined) continue;
      const b = n.getBoundingClientRect();
      // Smart create's box opens and folds as an editor does
      const smart = n === gSmartBox;
      m.set(k, { n, h: b.height, top: b.top - vt, ed: smart || n.classList.contains("rt-gedit"), smart });
    }
    return m;
  }
  function morphSlots(was) {
    const alias = gMorph, saved = gSaved, fold = gFoldTo;
    gMorph = gSaved = gFolded = null;
    if (still() || !gShown()) return;
    gFoldTo = null;
    for (const n of gList.children) {
      const k = slotKey(n);
      if (k === undefined) continue;
      const ed = n === gSmartBox || n.classList.contains("rt-gedit");
      const old = was.get(k) || (alias && alias[1] === k ? was.get(alias[0]) : undefined);
      if (old?.n === n) continue;
      // a new group's editor, and Smart create's box, grow out of nothing
      // at the list's top; the box turns into the editor of its draft
      // (Edit) or folds into the group it saved; Smart edit's box opens
      // out of the group's row or editor and folds back into its row
      const from = old ? (old.ed === ed && !old.smart && n !== gSmartBox ? null : old.h) : ed && (k === "" || k === SMART_SLOT) ? 0 : null;
      // opening in place of the row clicked, it is held where that was
      if (from != null && ed && old) heldOpens(n, old.top);
      if (from != null) slotMorph(n, from, ed, old?.top, fold?.id === k ? fold.at : 0);
      if (!ed && saved === k) savedMark(n);
    }
  }
  // heldOpens: a part drawn in place of what was clicked, a row opening into
  // its editor, is what the click holds (app.js hold), where the row was: it
  // opens down from there. Else, every row about it drawn anew too, the hold
  // fell to a part under it that stays (the groups magpie found, folded
  // under the last of the reader's own), and the editor opened upward, off
  // the top (chen on Discord; routing-group-opens-down.test.cjs)
  function heldOpens(n, top) {
    const v = n.closest(".view");
    if (!held || held.v !== v) return;
    held.chain.unshift([n, top, pathIn(v, n)]);
    held.lay = null;
    hold(held);
  }
  function slotMorph(n, from, opening, top, at = 0) {
    const to = n.getBoundingClientRect().height;
    if (Math.abs(to - from) < 1) return false;
    const shape = opening ? { duration: 570, easing: SPRING } : { duration: 420, easing: IOS_EASE };
    // clipped, but no box that scrolls (clip, not hidden): an editor
    // taller than the window keeps its Save and Cancel at the window's
    // foot as it opens, as it does once open (chen on Discord: they came
    // in at the foot about a second late)
    n.style.overflow = CSS.supports("overflow", "clip") ? "clip" : "hidden";
    const grow = n.animate([{ height: from + "px" }, { height: to + "px" }], shape);
    trackSlotMorph(grow, n);
    if (!opening && top - at < 0) foldInSight(n, grow, from, to, top - at);
    if (opening) {
      // its parts come in from just above, one after another; those past
      // the first dozen together. Save and Cancel held at the window's
      // foot are there at once: with its foot out of sight they are no
      // part coming in
      const vb = gView().getBoundingClientRect(), pinned = n.getBoundingClientRect().top + to > vb.bottom;
      let i = 0;
      for (const c of n.children) {
        if (pinned && c.classList.contains("bar")) continue;
        trackSlotMorph(c.animate([{ opacity: 0, transform: "translateY(-6px)" }, { opacity: 1, transform: "none" }],
          { duration: 420, delay: 40 + Math.min(i++, 12) * 18, easing: IOS_EASE, fill: "backwards" }));
      }
    } else {
      for (const c of n.children) trackSlotMorph(c.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 300, delay: 90, easing: "ease-out", fill: "backwards" }));
    }
  }
  // foldInSight: an editor folded from its foot (Save and Cancel are there)
  // would leave the page shorter under the reader, and the browser's clamp
  // would land them at the list's foot with the row above the window. The
  // page goes up with the fold instead, step for step with the slot's
  // height, until the row's top is the window's — as the reader's own
  // scroll, since it answers their click. top is how far the editor's top
  // was above the window's; the page's scroll is read once the redraw
  // has put it back (steady).
  function foldInSight(n, grow, from, to, top) {
    const view = gView();
    readerScrolls(1000);
    let s0, target;
    const step = () => {
      if (s0 === undefined) { s0 = view.scrollTop; target = s0 + top; }
      if (!n.isConnected || !gShown() || grow.playState === "idle") return;
      const p = grow.playState === "finished" ? 1 : Math.min(1, Math.max(0, (from - n.getBoundingClientRect().height) / (from - to)));
      view.scrollTop = s0 + (target - s0) * p;
      if (p < 1 && grow.playState === "running") requestAnimationFrame(step);
    };
    requestAnimationFrame(step);
    gFolded = n.dataset.gslot;
  }
  // savedMark: the row of the group just saved lights up and a check pops
  // in by its name, then both go
  function savedMark(row) {
    row.animate([{ backgroundColor: "color-mix(in srgb, var(--accent) 16%, transparent)" }, { backgroundColor: "color-mix(in srgb, var(--accent) 16%, transparent)", offset: 0.35 }, { backgroundColor: "transparent" }],
      { duration: 1400, easing: "ease-out" });
    const nm = row.querySelector(".nm");
    if (!nm) return;
    const ok = el("span", "rt-gsaved");
    ok.setAttribute("aria-hidden", "true");
    ok.append(svg(CHECK, 11, 2));
    nm.append(ok);
    ok.animate([{ opacity: 0, transform: "scale(.4)" }, { opacity: 1, transform: "none" }], { duration: 570, easing: SPRING });
    const path = ok.querySelector("path");
    const len = path.getTotalLength?.() || 14;
    path.animate([{ strokeDasharray: len, strokeDashoffset: len }, { strokeDasharray: len, strokeDashoffset: 0 }], { duration: 360, delay: 120, easing: IOS_EASE, fill: "backwards" });
    ok.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 400, delay: 1500, easing: "ease-in", fill: "forwards" })
      .finished.then(() => ok.remove(), () => ok.remove());
  }
  // copyAsText: the group as text, its models, routing and rules and no
  // key (provider.ShareGroup), to paste into another magpie's Import with
  // nothing sent to usemagpie.ai (laincatx on X)
  async function copyAsText(g, btn) {
    try {
      const st = await api("groups/share", { id: g.id });
      await copy(st.shared, g.name, btn, t("{name} copied: paste it into Import on another magpie's Routing page", { name: g.name }));
    } catch (e) { status(e.message, "err"); }
  }
  // shareSheet: Share… on a group's menu (earayu on X): the group at a
  // link on usemagpie.ai, in its gallery or only for who has the link.
  // Shared, the sheet has the link, Update for the group as it is now, and
  // Stop sharing. What goes out is under Advanced: never a key, and a
  // provider the user added is named custom (provider.PublicGroup).
  function shareSheet(g) {
    const mine = groups.links?.[g.id];
    const ed = el("div", "editor rt-gshare");
    const head = el("div", "ehead");
    head.append(el("b", "", t(mine ? "{name} is shared" : "Share {name}", { name: g.name })));
    ed.append(head);
    const title = el("input");
    title.value = mine?.title || g.name;
    title.maxLength = 80;
    const about = el("textarea");
    about.rows = 3;
    about.maxLength = 500;
    about.value = mine?.description || "";
    about.placeholder = t("What it is for, and how it routes");
    const by = el("input");
    by.maxLength = 40;
    by.value = mine?.author || "";
    by.placeholder = t("Anonymous");
    const [ptk, pcb] = window.tick(t("List it on usemagpie.ai/groups"), mine ? !!mine.public : true);
    ed.append(...field(t("Title"), title), ...field(t("Description"), about), ...field(t("By"), by), ...field(t("Gallery"), ptk));
    if (mine) {
      const link = el("div", "rt-gshare-link");
      link.append(el("code", "", mine.url), copyBtn(mine.url, t("Link")));
      ed.append(...field(t("Link"), link));
    }
    // what goes out, read from magpie as Share would send it
    const [adv, inner] = advFold({ cls: "advanced", editor: true });
    const out = el("pre", "rt-gshare-json");
    const asText = el("button", "text", t("Copy as text"));
    asText.type = "button";
    asText.title = t("{name} as text to paste into another magpie: its models, routing and rules, no key", { name: g.name });
    asText.onclick = (e) => { e.stopPropagation(); copyAsText(g, null); };
    inner.append(el("div", "hint expl", t("What goes to usemagpie.ai: no key or account, and a provider you added yourself is named custom.")), out, asText);
    adv.ontoggle = async () => {
      if (!adv.open || out.textContent) return;
      try { out.textContent = JSON.stringify((await api("groups/public", { id: g.id })).shared.group, null, 2); }
      catch (e) { out.textContent = e.message; }
    };
    ed.append(adv);
    const bar = el("div", "bar");
    const go = el("button", "text primary rt-gshare-go", t(mine ? "Update" : "Share"));
    go.type = "button";
    go.onclick = async (e) => {
      e.stopPropagation();
      go.disabled = true;
      go.classList.add("busy");
      try {
        const st = await api("groups/publish", { id: g.id, meta: { title: title.value.trim() || g.name, description: about.value.trim(), author: by.value.trim(), public: pcb.checked } });
        groups = groupsFrom(st);
        renderGroups();
        galAgain();
        const url = st.published.url;
        if (mine) status(t("{name} updated at {url}", { name: g.name, url }), "ok");
        else await copy(url, g.name, null, t("{name} is shared: its link is copied", { name: g.name }));
        shareSheet(groups.groups.find((x) => x.id === g.id) || g);
      } catch (err) {
        go.disabled = false;
        go.classList.remove("busy");
        status(err.message, "err");
      }
    };
    const cancel = el("button", "text", t(mine ? "Done" : "Cancel"));
    cancel.type = "button";
    cancel.onclick = cancelAsk;
    bar.append(el("span", "grow"));
    if (mine) {
      const stop = el("button", "text danger rt-gshare-stop", t("Stop sharing"));
      stop.type = "button";
      stop.title = t("Its link stops opening and it leaves the gallery; groups others imported from it stay theirs");
      stop.onclick = async (e) => {
        e.stopPropagation();
        stop.disabled = true;
        try {
          groups = groupsFrom(await api("groups/unpublish", { id: g.id }));
          renderGroups();
          galAgain();
          status(t("{name} is no longer shared", { name: g.name }), "ok");
          closeConfirmAsk();
        } catch (err) { stop.disabled = false; status(err.message, "err"); }
      };
      bar.append(stop);
    }
    bar.append(cancel, go);
    ed.append(bar);
    confirmAsk = ed;
    openModal(ed, !!mine && !$("#modal").hidden);
    $("#modal").classList.add("lib");
  }
  // History: each version of a group magpie kept as it was saved
  // (provider.GroupHistory), newest first, as git keeps a file's. The one
  // picked is told apart from another field by field — from Now, or from
  // the version before it when it is Now, or from any picked under
  // Compare — and Restore saves it as a new version, so going back can be
  // undone too.
  const HIST_ICON = "M2.6 8a5.4 5.4 0 1 0 1.6-3.8M2.6 2.6v2.6h2.6M8 5.2v3l2 1.3";
  // a pushpin: its head, its rim and its point
  const PIN_ICON = "M6 2.5h4M6.8 2.5v3.8L4.5 9.5h7L9.2 6.3V2.5M8 9.5v4";
  const HIST_KIND = { before: "Before the first change", created: "Created", changed: "Changed", renamed: "Renamed", restored: "Restored v{n}", removed: "Removed", found: "Restored magpie's auto-discovered group" };
  // each field as the editor labels it; a list is told apart item by item
  const HIST_FIELDS = [["name", "Name"], ["note", "Note"], ["listedAs", "Listed as"], ["members", "Models", "list"], ["match", "Patterns", "list"], ["rules", "Rules", "list"],
    ["routing", "Routing"], ["affinity", "Stays"], ["noReroute", "Account gone"], ["unlists", "Model lists"], ["sink", "Rate limited"], ["waitFull", "Member at its limit"], ["firstToken", "Slow to start"], ["patience", "Every member busy"],
    ["context", "Context window"], ["compact", "Compact at"], ["effort", "Effort"], ["levels", "Levels", "list"], ["classifier", "Classifier"], ["classifierMore", "Classifier", "list"],
    ["classifyPrompt", "Classifier prompt"], ["classifyImage", "Images"], ["review", "Review"], ["accounts", "Accounts", "list"], ["keys", "Gateway keys", "list"],
    ["redact", "Masking"], ["fast", "Fast", "list"], ["ultra", "Ultra", "list"], ["off", "Turned off", "list"], ["weights", "Weights"], ["caps", "Requests at once", "list"], ["effortMaps", "Reasoning maps"],
    ["family", "Family"], ["template", "Template"]];
  // a field of a version as words; "" is not set. A list is a list of
  // words, [] when not set: a version comes from groups/history as Go
  // wrote it, not through groupsFrom, so a list Go leaves out when empty
  // (omitempty: match, levels, accounts, keys…) is missing, and a
  // version that adds or removes one is told apart item by item too
  // (#9083, ManTouMT)
  function histVal(g, k, list) {
    const v = g[k], xs = Array.isArray(v) ? v : [];
    // a member by its provider and model, its own reasoning and account
    // too: the same model on two accounts is two members
    const ml = (id) => memberLabel({}, id);
    if (k === "members" || k === "off" || k === "fast" || k === "ultra" || k === "classifierMore") return xs.map(ml);
    if (k === "classifier") return v ? ml(v) : "";
    if (k === "rules") return xs.filter((r) => r && typeof r === "object").map((r) => ruleLine(r, ml));
    // a member's cap on requests at once, by the member: one item each
    if (k === "caps") return Object.entries(v && typeof v === "object" ? v : {}).filter(([, n]) => n > 0).map(([id, n]) => ml(id) + " · " + t("{n} at once", { n }));
    if (list) return xs.map(String);
    if (k === "routing") return t((GROUP_ROUTE_OPTS.find(([id]) => id === (v || "")) || ["", v])[1]);
    if (k === "affinity") return t((AFF_OPTS.find(([id]) => id === (v || "")) || ["", v])[1]);
    if (k === "sink") return g.sink ? t("On") : g.noSink ? t("Off") : "";
    if (k === "unlists" || k === "classifyImage") return v ? t("On") : "";
    if (k === "waitFull") return v ? t("Waits for it") : "";
    if (k === "noReroute") return v ? t("Refuse it") : "";
    if (Array.isArray(v)) return v.map(String);
    if (v && typeof v === "object") return Object.keys(v).length ? JSON.stringify(v) : "";
    return v ? String(v) : "";
  }
  // what changed from a to b: [{label, before, after} | {label, added, removed, moved}]
  function histDiff(a, b) {
    const out = [];
    for (const [k, label, list] of HIST_FIELDS) {
      const x = histVal(a, k, list), y = histVal(b, k, list);
      if (JSON.stringify(x) === JSON.stringify(y)) continue;
      if (list) {
        const added = y.filter((v) => !x.includes(v)), removed = x.filter((v) => !y.includes(v));
        const kept = y.filter((v) => x.includes(v));
        const moved = !added.length && !removed.length || kept.join("\n") !== x.filter((v) => y.includes(v)).join("\n");
        out.push({ label: t(label), k, added, removed, moved: moved ? y : null });
      } else out.push({ label: t(label), k, before: x, after: y });
    }
    return out;
  }
  const histKind = (v) => t(HIST_KIND[v.kind] || v.kind, { n: v.from });
  function historySheet(g, vs, pick, against) {
    const ed = el("div", "editor rt-ghist wide");
    const head = el("div", "ehead");
    head.append(el("b", "", t("History of {name}", { name: g.name })));
    ed.append(head);
    const bar = el("div", "bar");
    bar.append(el("span", "grow"));
    const done = el("button", "text", t("Done"));
    done.type = "button";
    done.onclick = cancelAsk;
    if (!vs.length) {
      ed.append(el("div", "hint expl rt-ghist-none", t("Nothing changed yet. From now on each save of {name} is kept here, to compare and go back to.", { name: g.name })));
      bar.append(done);
      ed.append(bar);
      confirmAsk = ed;
      openModal(ed);
      $("#modal").classList.add("lib");
      return;
    }
    const newest = vs.length - 1;
    let at = pick ?? newest, vsOther = against;
    const body = el("div", "rt-ghist-body");
    const list = el("ol", "rt-ghist-list");
    const pane = el("div", "rt-ghist-diff");
    body.append(list, pane);
    ed.append(body);
    const restore = el("button", "text primary rt-ghist-go");
    restore.type = "button";
    // the other side: Now, or the version before Now
    const otherOf = () => vsOther ?? (at === newest ? newest - 1 : newest);
    const vName = (i) => i === newest ? t("Now") : "v" + vs[i].v;
    const draw = () => {
      list.textContent = "";
      for (let i = newest; i >= 0; i--) {
        const v = vs[i], li = el("li"), b = el("button", "rt-ghist-v" + (i === at ? " on" : ""));
        b.type = "button";
        b.setAttribute("aria-pressed", String(i === at));
        const top = el("span", "rt-ghist-top");
        top.append(el("b", "", histKind(v)), el("span", "n", "v" + v.v + (i === newest ? " · " + t("Now") : "")));
        const when = el("small", "", ago(v.at));
        when.title = new Date(v.at).toLocaleString(intlLang());
        b.append(top, when);
        const what = i > 0 && histDiff(vs[i - 1].group, v.group).map((r) => r.label);
        if (what?.length) b.append(el("small", "what", [...new Set(what)].join(t(", "))));
        b.onclick = (e) => { e.stopPropagation(); at = i; vsOther = undefined; draw(); };
        li.append(b);
        list.append(li);
      }
      const o = otherOf();
      pane.textContent = "";
      const ph = el("div", "rt-ghist-head");
      ph.append(el("span", "", o < 0 ? vName(at) : t("{from} → {to}", { from: vName(o), to: vName(at) })));
      if (vs.length > 1) {
        const cmp = el("button", "text rt-ghist-cmp", t("Compare with…"));
        cmp.type = "button";
        cmp.onclick = (e) => {
          e.stopPropagation();
          openRowMenu(cmp, vs.map((v, i) => i).reverse().filter((i) => i !== at).map((i) => ({
            name: vName(i) + " · " + histKind(vs[i]), literal: true, icon: i === o ? CHECK : "", run: () => { vsOther = i; draw(); },
          })));
        };
        ph.append(cmp);
      }
      pane.append(ph);
      const rows = o < 0 ? [] : histDiff(vs[o].group, vs[at].group);
      if (o < 0) pane.append(el("div", "hint", t("The first version kept")));
      else if (!rows.length) pane.append(el("div", "hint", t("The same as {v}", { v: vName(o) })));
      for (const r of rows) {
        const row = el("div", "rt-ghist-row");
        row.append(el("span", "k", r.label));
        const val = el("div", "val");
        if (r.added) {
          for (const x of r.removed) val.append(el("div", "minus", "− " + x));
          for (const x of r.added) val.append(el("div", "plus", "+ " + x));
          if (r.moved) val.append(el("div", "moved", t("Order: {list}", { list: r.moved.join(t(", ")) })));
        } else {
          val.append(el("span", "minus", r.before || t("not set")), el("span", "arrow", " → "), el("span", "plus", r.after || t("not set")));
        }
        row.append(val);
        pane.append(row);
      }
      restore.textContent = at === newest ? t("Restore") : t("Restore {v}", { v: vName(at) });
      restore.disabled = at === newest;
      restore.title = at === newest ? t("This is {name} now", { name: g.name }) : t("{name} goes back to {v}, saved as a new version you can undo", { name: g.name, v: vName(at) });
    };
    restore.onclick = async (e) => {
      e.stopPropagation();
      if (groupDirty() && !await confirmDiscard()) return;
      restore.disabled = true;
      restore.classList.add("busy");
      const v = vs[at];
      try {
        groups = groupsFrom(await api("groups/restore", { group: { id: g.id }, version: v.v }));
        gEdit = null;
        renderGroups();
        status(t("{name} is back to v{n}", { name: g.name, n: v.v }), "ok");
        load();
        const now = await api("groups/history", { group: { id: g.id } });
        historySheet(groups.groups.find((x) => x.id === g.id) || g, now.versions || []);
      } catch (err) {
        restore.disabled = false;
        restore.classList.remove("busy");
        status(err.message, "err");
      }
    };
    bar.append(done, restore);
    ed.append(bar);
    draw();
    confirmAsk = ed;
    openModal(ed, !$("#modal").hidden);
    $("#modal").classList.add("lib");
  }
  async function openHistory(g) {
    try {
      const r = await api("groups/history", { group: { id: g.id } });
      historySheet(g, r.versions || []);
    } catch (e) { status(e.message, "err"); }
  }
  // openImport: Import's box, empty, or the preview of a group shared on
  // usemagpie.ai (from: { source, into }: a magpie://group link, a card
  // of the gallery, or a newer version of a group imported from it). From
  // the gallery (from.gallery), the preview's Back goes back to it
  // Smart create: the user says what the group is for, in their words; a
  // model drafts it from their own models (POST groups/draft,
  // provider.DraftGroup), checked as a save would check it and saved
  // nowhere. The draft is shown as the gallery plays a group (flowOf):
  // how a turn goes through it, its members and what each is there for,
  // and what the models can't do. A change is asked in words again, with
  // the draft along. Only Create saves it (groups/save); Edit opens it in
  // the editor first.
  let gSmartBox = null, gSmartFlow = null, gSmartAbort = null;
  // the box's slot in the list (slotsOf): no group's id has a "*"
  const SMART_SLOT = "*smart";
  const smartText = el("textarea", "rt-gimport-text rt-gsmart-text");
  smartText.rows = 3;
  const smartMore = el("input", "rt-gsmart-more");
  smartMore.type = "text";
  // what the box can be asked, shown in it one after another while it is
  // empty (smartEg): a rule of agents, of hours, of images, of compacting
  // and of reasoning, so the words a group can be made from are seen
  const SMART_EXAMPLES = [
    "Hard coding work to the strongest model, quick questions to a cheap one, and another when one is rate limited",
    "Claude Code gets the strongest model, every other agent a cheap one",
    "The strongest model in working hours, a cheap one at night and on weekends",
    "Requests with images go to a model that can see them",
    "Compact long conversations with the cheapest model",
    "Deep thinking goes to the best reasoning model, the rest to a fast one",
  ];
  const smartField = el("div", "rt-gsmart-field");
  const smartEg = el("div", "rt-gsmart-eg");
  smartEg.setAttribute("aria-hidden", "true");
  smartEg.k = el("span", "k");
  smartEg.x = el("span", "x");
  smartEg.append(smartEg.k, smartEg.x);
  // a placeholder of one space: :placeholder-shown hides the example
  // under the first key typed, no listener needed
  smartText.placeholder = " ";
  smartField.append(smartText, smartEg);
  let smartEgAt = 0, smartEgTimer = 0, smartEgTurn = null;
  const smartEgSay = () => t("“{x}”", { x: t(SMART_EXAMPLES[smartEgAt]) });
  // smartEgNext: the next example rises in as the one shown leaves
  function smartEgNext() {
    smartEgAt = (smartEgAt + 1) % SMART_EXAMPLES.length;
    const x = smartEg.x, say = smartEgSay();
    smartEgTurn?.cancel();
    if (!gShown()) { x.textContent = say; return; }
    const calmNow = still();
    const out = x.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: calmNow ? "none" : "translateY(-5px)" }], { duration: 160, easing: ENTER, fill: "forwards" });
    smartEgTurn = out;
    out.finished.then(() => {
      x.textContent = say;
      out.cancel();
      smartEgTurn = x.animate([{ opacity: 0, transform: calmNow ? "none" : "translateY(6px)" }, { opacity: 1, transform: "none" }], { duration: 280, easing: ENTER });
    }, () => {});
  }
  // runs while the box is in the page, and turns only while it is empty
  function smartEgRun() {
    if (smartEgTimer) return;
    smartEgTimer = setInterval(() => {
      if (!smartField.isConnected) { clearInterval(smartEgTimer); smartEgTimer = 0; return; }
      if (smartText.value || smartText.disabled || document.hidden) return;
      smartEgNext();
    }, 3600);
  }
  // asks a click drafts at once, in the reader's words
  const SMART_IDEAS = [
    "Hard coding work to the strongest model, quick questions to a cheap one",
    "The cheapest first, another when one is rate limited",
    "Take turns across my models so none runs out",
  ];
  // changes asked of a group as it is: a click drafts one at once
  const SMART_EDIT_IDEAS = [
    "Make it cheaper",
    "Add a model that can see images",
    "A cheap model at night and on weekends",
  ];
  // smartOf: what a draft is told of a saved group, as the model answers
  // one (provider.draftOf); the rest of the group stays as it is
  const smartOf = (g) => ({ id: g.id, name: g.name, members: [...g.members], routing: g.routing || "", weights: { ...(g.weights || {}) }, rules: g.rules || [], classifier: g.classifier || "" });
  // the box grows out of the toolbar (morphSlots), and folds away. Given
  // a group (of), it is Smart edit: the box opens out of that group's row
  // with the group as it is, playing, and a change in words drafts it
  async function openSmart(of) {
    if (groupDirty() && !(await confirmDiscard())) return;
    gEdit = null; gSel = null; gImport = null;
    gSmartAbort?.abort();
    gSmartAbort = null;
    gSmartFlow = null;
    if (gSmartBox) { gSmartBox.closing = null; gSmartBox.inert = false; gSmartBox.style.overflow = ""; for (const a of gSmartBox.folds || []) a.cancel(); gSmartBox.folds = []; gSmartBox.d = null; gSmartBox.drawn = null; }
    gTry = null;
    gSmart = of ? { of, draft: { group: smartOf(of), current: true } } : {};
    smartText.value = "";
    smartMore.value = "";
    smartEgAt = 0;
    renderGroups();
    (of ? smartMore : smartText).focus({ preventScroll: true });
  }
  function closeSmart() {
    gTry = null;
    gSmartAbort?.abort();
    gSmartAbort = null;
    if (gSmart?.of) {
      // Smart edit folds back into its group's row (morphSlots)
      const id = gSmart.of.id;
      gSmart = null;
      gSmartFlow = null;
      renderGroups();
      gList.querySelector(`.rt-group[data-id="${CSS.escape(id)}"]`)?.focus?.({ preventScroll: true });
      return;
    }
    const box = gSmartBox, done = () => {
      if (box && box.closing !== token) return; // opened again meanwhile
      // the fold's held end let go of while the box is still in the page,
      // in the same task as its leaving (no frame between): a detached
      // element's animations aren't listed, and would hold it at no height
      // when it opens again
      if (box) { box.closing = null; box.inert = false; box.style.overflow = ""; for (const a of box.folds || []) a.cancel(); box.folds = []; }
      gSmart = null;
      gSmartFlow = null;
      renderGroups();
    };
    const token = {};
    if (box?.closing) return;
    if (box) box.closing = token;
    if (!box?.isConnected || still() || !gShown()) return done();
    // folding, quicker than it opened; the list below rises with it
    const h = box.getBoundingClientRect().height;
    box.inert = true;
    box.style.overflow = "hidden";
    box.folds = [...box.children].map((c) => c.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 140, easing: "ease-out", fill: "forwards" }));
    const fold = box.animate([{ height: h + "px" }, { height: "0px", paddingTop: "0px", paddingBottom: "0px", borderBottomWidth: "0px" }], { duration: 260, easing: IOS_EASE, fill: "forwards" });
    box.folds.push(fold);
    fold.finished.then(done, done);
  }
  // askSmart: a draft of what the user said, or of their change to the
  // draft shown (before). Its job's steps are polled while it runs: the
  // model asked, and whether it is asked again (GET groups/draft?job=)
  let gSmartStep = null, gSmartT0 = 0;
  async function askSmart(text, before) {
    text = text.trim();
    if (!text || gSmart?.busy) return;
    const was = gSmart;
    const ctl = new AbortController();
    const job = Date.now().toString(36) + Math.random().toString(36).slice(2, 10);
    gSmartAbort = ctl;
    gSmartStep = null;
    gSmartT0 = performance.now();
    gSmart = { ...was, busy: true };
    renderGroups();
    const tick = async () => {
      if (gSmartAbort !== ctl) return;
      try {
        const r = await fetch("api/groups/draft?job=" + job, { signal: ctl.signal });
        if (r.status === 200 && gSmartAbort === ctl) gSmartStep = await r.json();
      } catch { /* the draft's own request says what went wrong */ }
      if (gSmartAbort !== ctl) return;
      paintSmartBusy();
      setTimeout(tick, 500);
    };
    setTimeout(tick, 150);
    try {
      const d = await api("groups/draft", { text, lang: locale, zone: Intl.DateTimeFormat().resolvedOptions().timeZone || "", job, ...(before ? { before } : {}) }, null, ctl.signal);
      if (gSmartAbort !== ctl) return; // cancelled or closed meanwhile
      // again: the ask a model picked in the draft's Drafted by asks again
      gSmart = { ...(was.of ? { of: was.of } : {}), draft: d, asked: before ? was.asked : text, again: { text, before } };
      smartMore.value = "";
    } catch (e) {
      if (gSmartAbort !== ctl) return;
      gSmart = { ...was, busy: false };
      status(e.message, "err");
    }
    gSmartAbort = null;
    renderGroups();
    // one key from here: Enter creates it
    if (gSmart?.draft) gSmartBox?.querySelector(".rt-gsmart-ok")?.focus({ preventScroll: true });
    else smartText.focus({ preventScroll: true });
  }
  // paintSmartBusy: what the draft under way is doing, and for how long,
  // said in place (no redraw)
  function paintSmartBusy() {
    const p = gSmartBox?.prog;
    if (!p?.isConnected) return;
    const st = gSmartStep, m = st?.model ? memberLabel({}, st.model) : "";
    const say = !m ? t("Drafting…") : st.try > 1 ? t("{m}'s answer didn't pass magpie's checks; asking it again…", { m }) : t("{m} is drafting…", { m });
    if (p.say.textContent !== say) {
      p.say.textContent = say;
      if (!still()) p.say.animate([{ opacity: 0, transform: "translateY(3px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: "cubic-bezier(.23, 1, .32, 1)" });
    }
    const n = Math.floor((performance.now() - gSmartT0) / 1000);
    p.sec.textContent = n >= 2 ? t("{n}s", { n }) : "";
  }
  function stopSmart() {
    gSmartAbort?.abort();
    gSmartAbort = null;
    gSmart = { ...gSmart, busy: false };
    renderGroups();
    (gSmart.draft ? smartMore : smartText).focus({ preventScroll: true });
  }
  // an id no group has now: another window may have taken the draft's
  const freeId = (id) => {
    const has = (x) => groups.groups.some((g) => g.id === x);
    if (!has(id)) return id;
    let n = 2;
    while (has(`${id}-${n}`)) n++;
    return `${id}-${n}`;
  };
  // createSmart: saved, and the box folds into the new group's row
  // (groupAction hands its slot over, morphSlots folds it)
  async function createSmart() {
    const s = gSmart, g = s?.draft?.group;
    if (!g || s.saving) return;
    s.saving = true;
    for (const b of gSmartBox?.querySelectorAll("button, input") || []) b.disabled = true;
    if (s.of) await groupAction("save", smartSaved(s.of, g), t("{name} saved", { name: g.name }));
    else await groupAction("save", { ...g, id: freeId(g.id) }, t("{name} added", { name: g.name }));
    if (gSmart === s) { // not saved: the box as it was
      s.saving = false;
      gSmartBox.drawn = null;
      renderGroups();
    }
  }
  // smartSaved: the group of, as the change drafted (g) has it: its name,
  // members, routing, weights, rules and classifier from the draft, the
  // rest as it was, and what was set per member kept for those still in
  function smartSaved(of, g) {
    const has = (x) => g.members.includes(x), keep = (o) => Object.fromEntries(Object.entries(o || {}).filter(([x]) => has(x)));
    const routing = g.routing || "", classifier = g.classifier || "";
    return { ...savedOf(of), name: g.name || of.name, members: g.members.filter((x) => !(of.matched || []).includes(x)), placed: g.members,
      routing, pick: routing === "manual" && has(of.pick) ? of.pick : "", review: has(of.review) ? of.review : "", sink: !!of.sink && sinkable(routing),
      rules: g.rules || [], classifier, classifierMore: classifier === (of.classifier || "") ? of.classifierMore || [] : [],
      fast: (of.fast || []).filter(has), ultra: (of.ultra || []).filter(has), standard: (of.standard || []).filter(has), off: (of.off || []).filter(has), weights: keep(g.weights), caps: keep(of.caps), effortMaps: keep(of.effortMaps) };
  }
  // editSmart: the draft in the editor, to change by hand before it is
  // saved; the box turns into it
  async function editSmart(ev) {
    const g = gSmart?.draft?.group, of = gSmart?.of;
    if (!g) return;
    if (of) {
      // the group's own editor, the change in it unsaved
      const b = smartSaved(of, g);
      gSmart = null;
      gSmartFlow = null;
      gEdit = { id: of.id, was: "", draft: { ...editDraftOf(of), name: b.name, members: [...g.members], routing: b.routing, pick: b.pick, review: b.review, fast: b.fast, ultra: b.ultra, standard: b.standard, off: b.off, weights: b.weights, caps: b.caps, effortMaps: b.effortMaps, classifier: b.classifier, classifierMore: [...b.classifierMore], rules: editDraftOf({ ...of, rules: b.rules }).rules } };
      renderGroups();
      gList.querySelector(".rt-gedit input")?.focus({ preventScroll: true });
      return;
    }
    gSmart = null;
    gSmartFlow = null;
    gMorph = [SMART_SLOT, ""];
    gEdit = { id: "", draft: { name: g.name, slug: freeId(g.id), members: [...g.members], match: [], matched: [], fast: [], ultra: [], off: [], weights: { ...(g.weights || {}) }, routing: g.routing || "", affinity: "", rules: (g.rules || []).map((r) => ({ ...r, ...(r.more?.length ? { more: [...r.more] } : {}), intent: r.intent || "", agents: [...(r.agents || [])], folders: [...(r.folders || [])], exceptFolders: [...(r.exceptFolders || [])], where: (r.where || []).map((c) => ({ ...c })), time: r.time ? { ...r.time, days: [...(r.time.days || [])] } : null })), classifier: g.classifier || "", classifierMore: [...(g.classifierMore || [])], effort: "", levels: [] } };
    renderGroups();
    const ed = gList.querySelector(".rt-gedit");
    if (ed && window.scrollOnPurpose?.(ev)) ed.scrollIntoView({ block: "start", behavior: "smooth" });
    ed?.querySelector("input")?.focus({ preventScroll: true });
  }
  // the draft played: every id it names is the user's own, so each is here
  function smartFlow(d) {
    if (gSmartFlow?.d === d && !gSmartFlow.node?.dataset.gone) return gSmartFlow.node;
    const g = d.group, ids = new Set([...(g.members || []), ...(g.rules || []).flatMap(rUses), g.classifier].filter(Boolean));
    gSmartFlow = { d, node: flowOf(g, { members: [...ids].map((id) => ({ shared: id, here: id })) }) };
    return gSmartFlow.node;
  }
  // smartSettle: the box redrawn in place goes from the height it had to
  // its new one (a spring as it grows, iOS's ease as it shrinks). A new
  // draft's parts come in one after another; a changed draft's members
  // that stay slide to their new places, those added light up, those
  // dropped fade where they were. Under reduced motion, fades alone.
  const ENTER = "cubic-bezier(.23, 1, .32, 1)", MOVE = "cubic-bezier(.77, 0, .175, 1)";
  function smartSettle(box, from, had, kind) {
    if (!box.isConnected || !gShown()) return;
    const calmNow = still();
    const fade = (n, delay = 0, dur = 220) => n.animate([{ opacity: 0 }, { opacity: 1 }], { duration: dur, delay, easing: "ease-out", fill: "backwards" });
    const rise = (n, delay) => calmNow ? fade(n, delay)
      : n.animate([{ opacity: 0, transform: "translateY(8px)" }, { opacity: 1, transform: "none" }], { duration: 320, delay, easing: ENTER, fill: "backwards" });
    if (!calmNow) {
      const to = box.getBoundingClientRect().height;
      if (Math.abs(to - from) >= 1) {
        box.style.overflow = "hidden";
        const grow = box.animate([{ height: from + "px" }, { height: to + "px" }], to > from ? { duration: 570, easing: SPRING } : { duration: 380, easing: IOS_EASE });
        const free = () => { if (!box.closing) box.style.overflow = ""; };
        grow.finished.then(free, free);
      }
    }
    if (kind === "draft") {
      // its parts, and each member, one after another (a dozen at most)
      let i = 0;
      for (const c of box.children) {
        if (c.classList.contains("rt-gsmart-mem")) for (const li of c.children) rise(li, 40 + Math.min(i++, 12) * 24);
        else rise(c, 40 + Math.min(i++, 12) * 24);
      }
    } else if (kind === "changed") {
      const bt = box.getBoundingClientRect().top;
      for (const c of box.children) {
        if (c.classList.contains("rt-gsmart-mem")) continue;
        if (c.classList.contains("rt-gsmart-change") || c.classList.contains("acts")) continue;
        if (had.text.get(c.className) !== c.textContent || c.classList.contains("rt-gf")) fade(c, 60, 260);
        else c.animate([{ opacity: 0.45 }, { opacity: 1 }], { duration: 220, easing: "ease-out" });
      }
      const kept = new Set();
      for (const li of box.querySelectorAll(".rt-gsmart-mem > li")) {
        const id = li.dataset.id, old = had.mem.get(id);
        if (!old) {
          // a member the change added
          rise(li, 120);
          li.animate([{ backgroundColor: "color-mix(in srgb, var(--accent) 16%, transparent)" }, { backgroundColor: "color-mix(in srgb, var(--accent) 16%, transparent)", offset: 0.4 }, { backgroundColor: "transparent" }], { duration: 1400, easing: "ease-out" });
          continue;
        }
        kept.add(id);
        const dy = old.top - (li.getBoundingClientRect().top - bt);
        li.animate([{ opacity: 0.45, transform: calmNow ? "none" : `translateY(${dy}px)` }, { opacity: 1, transform: "none" }], { duration: 300, easing: MOVE });
      }
      // a member the change dropped fades where it was
      for (const [id, old] of had.mem) {
        if (kept.has(id)) continue;
        const ghost = old.n;
        ghost.classList.add("rt-gsmart-ghost");
        ghost.setAttribute("aria-hidden", "true");
        Object.assign(ghost.style, { top: old.top + "px", left: old.left + "px", width: old.w + "px" });
        box.append(ghost);
        ghost.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: calmNow ? "none" : "translateX(-10px)" }], { duration: 220, easing: ENTER, fill: "forwards" })
          .finished.then(() => ghost.remove(), () => ghost.remove());
      }
    } else if (kind === "busy-draft") {
      // the draft being changed steps back while it is redrawn
      for (const c of box.children) if (!c.matches(".rt-gsmart-change, .acts")) box.dims.push(c.animate([{ opacity: had.dim ? 0.45 : 1 }, { opacity: 0.45 }], { duration: 200, easing: "ease-out", fill: "forwards" }));
    } else if (kind === "undim") {
      // Stop: the draft as it was comes forward again
      for (const c of box.children) if (!c.matches(".rt-gsmart-change, .acts")) c.animate([{ opacity: 0.45 }, { opacity: 1 }], { duration: 200, easing: "ease-out" });
    } else {
      for (const c of box.children) if (!had.kept.has(c)) fade(c, 40);
    }
  }
  // groupPlanBox: a group editor's preview of where requests would go
  // now under the routing picked (humorce on Discord), as the homepage's
  // routing diagram draws it: each key or account in the order the
  // gateway's own plan tries them (POST groups/plan: dry, no request
  // sent, no turn moved), with the one thing that put it there. Asked
  // again, debounced, when what the draft would send changes
  // jump, for a group saved: put the account of a row first in the group
  // (groups/first), or the group's own order again for the one first
  // (xiaoyumuxi on Discord); a row with no account of its own has none
  function groupPlanBox(body, jump) {
    const box = el("div", "rt-gplan");
    box.hidden = true;
    let sent = "", timer = 0, seq = 0, askedAt = 0, held = "", busy = false;
    const onRow = jump && (async (r, li) => {
      if (busy) return;
      busy = true;
      // the keyboard stays on the row after the list is drawn again
      held = li.contains(document.activeElement) ? li.dataset.k : "";
      try { if (await jump(r)) refresh(); } finally { busy = false; }
    });
    const show = (g, res) => {
      const rows = res?.rows || [];
      if (!rows.length && !res?.out?.length) { box.hidden = true; box.replaceChildren(); return; }
      const before = new Map([...box.querySelectorAll("li[data-k]")].map((li) => [li.dataset.k, li.getBoundingClientRect().top]));
      const list = el("ol", "rt-gplan-list");
      const routing = res.routing || "";
      // a member's share said once, on its first key or account
      const said = new Set();
      rows.forEach((r, i) => { list.append(planRow(g, said.has(r.member) ? { ...r, share: 0 } : r, i, routing, false, onRow)); said.add(r.member); });
      for (const r of res.out || []) list.append(planRow(g, r, -1, routing, true, onRow));
      const kids = [list];
      if (res.depends) kids.push(el("div", "hint", t(PLAN_DEPENDS[res.depends])));
      const was = !box.hidden;
      box.hidden = false;
      box.replaceChildren(...kids);
      if (held) { list.querySelector(`li[data-k="${CSS.escape(held)}"] > .dot.pin`)?.focus({ preventScroll: true }); held = ""; }
      if (still()) return;
      if (!was) { box.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 160, easing: ENTER }); return; }
      // a row that moved slides from where it was
      for (const li of list.querySelectorAll("li[data-k]")) {
        const y = before.get(li.dataset.k);
        if (y === undefined) { li.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 160, easing: ENTER }); continue; }
        const dy = y - li.getBoundingClientRect().top;
        if (Math.abs(dy) > 1) li.animate([{ transform: `translateY(${dy}px)` }, { transform: "none" }], { duration: 220, easing: MOVE });
      }
    };
    const ask = async () => {
      // under a closed Advanced nothing is planned: a plan can read an
      // account's allowance, as routing does
      if (!box.parentElement?.getClientRects().length) return;
      const g = body(), key = JSON.stringify(g);
      if (key === sent) return;
      sent = key;
      askedAt = performance.now();
      const n = ++seq;
      if (!g.members.length && !g.match.length) return show(g, null);
      let res = null;
      try {
        res = await api("groups/plan", { group: g });
      } catch {
        // a pause rule half typed: the preview without the pauses
        if (g.rules.length) try { res = await api("groups/plan", { group: { ...g, rules: [] } }); } catch {}
      }
      if (n === seq) show(g, res);
    };
    const soon = () => { clearTimeout(timer); timer = setTimeout(ask, 180); };
    // refresh: a provider's rate windows, prices or the clock may have
    // changed while the editor stayed open (enocxzlw on X), so drop the
    // memoized draft key and ask the gateway again; quiet skips a focus
    // right after the editor asked.
    const refresh = (quiet = false) => {
      if (!box.isConnected) return;
      if (quiet && askedAt && performance.now() - askedAt < 1000) return;
      sent = "";
      clearTimeout(timer);
      ask();
    };
    soon();
    return { box, soon, refresh };
  }
  const PLAN_DEPENDS = {
    fit: "The request's length decides: the smallest window that holds it goes first.",
    manual: "Every request goes to the member picked.",
    plugin: "The plugin orders each request as it comes.",
  };
  function planRow(g, r, i, routing, out, onRow) {
    const acct = planAccount(r), first = !isGroupPin(g.first) && sameAccount(acct, g.first);
    const li = el("li", (i === 0 ? "on" : "") + (out || r.rest || r.paused ? " off" : ""));
    li.dataset.k = (out ? "out:" : "") + (r.id || r.member + "|" + r.provider + "|" + (r.who || ""));
    // who serves it and its model; the account or key it goes out on
    const p = memberParts(g, r.member);
    // a group in the group: which of its own channels the row is, its
    // provider and model, so one of them resting reads as that one and
    // not the whole group (zysicyj on X: "路由组 · low" said resting while
    // only its first channel was)
    const inner = subOf(r.member) && r.provider ? " · " + (r.name || r.provider) + " · " + (modelOf(r.provider + "/" + r.model) ? modelName(modelOf(r.provider + "/" + r.model)) : r.model) : "";
    const text = (p.pv ? p.pv + " · " : "") + p.mn + inner + (r.kind !== "provider" && r.who ? " · " + whoOnly(r) : "");
    const name = el("span", "mn", text);
    name.title = text;
    const dot = el("span", "dot");
    li.append(dot, memberIcon(r.member), name);
    // signed out (signedOut), what it has left isn't known: no bar
    const used = r.known && r.used >= 0 && !r.rest && !r.paused && !out && !signedOut(r) && ["", "pace", "pace-drain", "usage", "drain"].includes(routing);
    if (used) {
      const bar = el("span", "bar"), fill = el("i");
      fill.style.width = Math.min(100, Math.max(0, r.used)) + "%";
      bar.append(fill);
      li.append(bar);
    }
    const fact = planFact(r, i, routing, out);
    if (fact) li.append(el("em", "", fact));
    // its circle pins its account first in the group, or, pinned already,
    // lets the group's own order go first again; the row itself doesn't
    pinDot(dot, !!(onRow && acct), first, () => onRow(r, li));
    return li;
  }
  // planFact: the one thing that put r where it is in the preview
  function planFact(r, i, routing, out) {
    const now = Date.now(), inD = (s) => s && known0(s) && Date.parse(s) > now ? dur(Date.parse(s) - now) : "";
    if (r.paused) return t("paused");
    if (r.rest) {
      const d = inD(r.rest.until);
      return r.rest.why === "rate" ? (d ? t("rate limited · back in {d}", { d }) : t("rate limited")) : (d ? t("resting · back in {d}", { d }) : t("resting"));
    }
    // signed out, it says so, as under Providers; held as what it has
    // left can't be read (Unread), that it isn't known, not at its cap
    if (signedOut(r)) return t("Sign-in required");
    if (out) return r.capped && !r.unread || r.pastCap ? t("at its usage cap") : r.unread ? t("usage not known") : t("can't take it now");
    const used = () => {
      if (!r.known) return r.kind === "key" && r.tokens ? t("{n} tokens lately", { n: tokens(r.tokens) }) : r.kind === "account" && !seatCard(r) && seatFreeModel(r) ? t("free · costs nothing") : t("usage not known");
      const d = inD(r.renews?.[0]);
      return d ? t("{n} used · renews in {d}", { n: pct(r.used), d }) : t("{n} used", { n: pct(r.used) });
    };
    const price = () => r.price ? t("{in} in, {out} out a million tokens", { in: fmtCost({ cost: r.price.input }, r.provider), out: fmtCost({ cost: r.price.output }, r.provider) }) : t("no price known");
    switch (routing) {
      case "order": case "manual": return "";
      case "rotate": return i === 0 ? t("next turn") : "";
      case "weight": return r.share ? t("{n} of requests", { n: pct(r.share * 100) }) : "";
      case "free": return r.free ? t("free") : t("paid");
      case "fast": return r.lateTtft ? (r.lateTps ? t("first token {s}s · {n} tokens/s", { s: (r.lateTtft / 1000).toFixed(1), n: Math.round(r.lateTps) }) : t("first token {s}s", { s: (r.lateTtft / 1000).toFixed(1) })) : t("not measured yet");
      case "cheap": return price();
      case "drain": case "pace-drain": return i === 0 ? t("in use") : used();
      case "expiring": { const d = r.free && inD(r.expires); return d ? t("free quota lost in {d}", { d }) : used(); }
      case "free-cheap": { const d = r.free && inD(r.expires); return d ? t("free quota lost in {d}", { d }) : r.free ? t("free") : price(); }
      case "fit": { const w = r.window || r.context; return w ? t("{n} context", { n: ctxShort(w) }) : ""; }
      case "": case "pace": case "usage": return used();
      default: return "";
    }
  }
  // smartTry: "Try on recent requests" — the draft run over the
  // requests the routing history kept (POST groups/replay, the gateway's
  // own rule code, no model asked): where each would go, which no rule
  // takes, which wait on the classifier or on words magpie doesn't keep
  // (sunruichao on X). Asked once, a changed draft is tried again. Filled
  // in place, as drafterPick, so the box isn't drawn again for it
  let gTry = null;
  function smartTry(g, d, of) {
    const at = el("div", "rt-gsmart-try");
    if (gTry && gTry.d !== d && gTry.on) tryRun(g, d, of, true);
    at.fill = () => tryFill(at, g, d, of);
    at.fill();
    return at;
  }
  async function tryRun(g, d, of, drawing) {
    const run = { d, on: true, busy: true, open: gTry?.open || false };
    gTry = run;
    if (!drawing) tryAgain();
    try {
      run.res = await api("groups/replay", { group: g, of: of || "" });
    } catch (e) {
      run.err = e.message;
    }
    run.busy = false;
    if (gTry === run) tryAgain();
  }
  function tryAgain() {
    const at = gSmartBox?.querySelector(".rt-gsmart-try");
    if (!at?.fill) return;
    const box = gSmartBox, from = box.getBoundingClientRect().height;
    at.fill();
    const to = box.getBoundingClientRect().height;
    if (still() || Math.abs(to - from) < 1 || !box.isConnected) return;
    box.style.overflow = "hidden";
    const a = box.animate([{ height: from + "px" }, { height: to + "px" }], { duration: 240, easing: ENTER });
    const free = () => { if (!box.closing) box.style.overflow = ""; };
    a.finished.then(free, free);
  }
  function tryFill(at, g, d, of) {
    const run = gTry?.d === d ? gTry : null, res = run?.res;
    const kids = [];
    if (!run || run.busy && !res) {
      const b = el("button", "text rt-gtry-go", t(run?.busy ? "Trying…" : "Try on recent requests"));
      b.type = "button";
      b.disabled = !!run?.busy;
      b.onclick = () => tryRun(g, d, of);
      kids.push(b);
    } else if (run.err) {
      kids.push(el("div", "note err", run.err));
    } else if (!res.requests) {
      kids.push(el("div", "note", t("No recent requests to try it on")));
    } else {
      kids.push(el("div", "rt-gtry-hd", t(res.scope === "group" ? "This group's last {n} requests" : "Your last {n} requests", { n: fmtN(res.requests) })));
      const list = el("ul", "rt-gtry-sum");
      const pct = (n) => Math.max(1, Math.round((n / res.requests) * 100)) + "%";
      const line = (lead, label, n, cls) => {
        const li = el("li", cls || "");
        if (lead) li.append(lead);
        li.append(el("span", "mn", label), el("span", "n", fmtN(n)), el("span", "pc", pct(n)));
        list.append(li);
      };
      for (const m of res.members || []) line(memberIcon(m.member), memberLabel(g, m.member), m.n);
      if (res.fallback) {
        const route = GROUP_ROUTE_OPTS.find(([id]) => id === (res.routing || ""));
        line(res.fallbackTo ? memberIcon(res.fallbackTo) : null,
          res.fallbackTo ? t("No rule: {m}", { m: memberLabel(g, res.fallbackTo) }) : t("No rule: {routing}, as requests come", { routing: route ? t(route[1]) : res.routing }), res.fallback, "fb");
      }
      if (res.decided) line(null, t("{m} decides as each request comes", { m: memberLabel(g, res.classifier) }), res.decided, "un");
      if (res.unsure) line(null, t("Depends on words or folders magpie doesn't keep"), res.unsure, "un");
      if (res.paused) line(null, t("Every member paused"), res.paused, "un");
      kids.push(list);
      const foot = el("div", "rt-gtry-foot");
      const show = el("button", "text rt-gtry-show", t(run.open ? "Hide requests" : "Show requests"));
      show.type = "button";
      show.setAttribute("aria-expanded", String(!!run.open));
      show.onclick = () => { run.open = !run.open; tryAgain(); if (run.open) at.querySelector(".rt-gtry-rows")?.animate([{ opacity: 0, transform: still() ? "none" : "translateY(-4px)" }, { opacity: 1, transform: "none" }], { duration: 180, easing: ENTER }); };
      foot.append(show, el("span", "note", t("Limits, rests and the cache can still move a request.")));
      kids.push(foot);
      if (run.open) kids.push(tryRows(g, res.rows || []));
    }
    at.replaceChildren(...kids);
  }
  // tryRows: each request tried, newest first: when, which agent, how
  // long, then where it would go or what it waits on
  function tryRows(g, rows) {
    const ul = el("ul", "rt-gtry-rows");
    const today = new Date().toDateString();
    for (const r of rows) {
      const li = el("li");
      const at = new Date(r.time);
      const when = at.toLocaleTimeString(intlLang(), { hour: "2-digit", minute: "2-digit", ...hourClock() });
      li.append(el("span", "at", at.toDateString() === today ? when : at.toLocaleDateString(intlLang(), { month: "numeric", day: "numeric" }) + " " + when));
      const what = [r.agent, fmtN(r.tokens || 0)];
      if (r.effort) what.push(r.effort === "on" ? t("reasoning") : r.effort);
      if (r.images) what.push(t("images"));
      if (r.compact) what.push(t("compacting"));
      if (r.sub) what.push(t("subagent"));
      li.append(el("span", "what", what.join(" · ")));
      const to = el("span", "to");
      const why = [];
      if (r.paused) why.push(t("every member paused"));
      else if (r.unsure === "intent") why.push(t("{m} decides", { m: memberLabel(g, r.by) }));
      else if (r.unsure === "words") why.push(t("rule {n} depends on the words", { n: r.rule }));
      else if (r.unsure === "folder") why.push(t("depends on the folder"));
      else if (r.use) {
        to.append(memberIcon(r.use), el("span", "mn", memberLabel(g, r.use)));
        why.push(r.held ? t("held in its turn") : t("rule {n}", { n: r.rule }));
        if (r.said) why.push(t("{m} said then", { m: memberLabel(g, r.by) }));
        if (r.named) why.push(t("{m} unavailable", { m: memberLabel(g, r.named) }));
      } else if (r.named) why.push(t("rule {n}", { n: r.rule }), t("{m} unavailable", { m: memberLabel(g, r.named) })); // no member it names is served: the group's routing takes it
      else why.push(t("no rule")); // held or not, the turn's first had none
      to.append(el("span", "why", why.join(" · ")));
      li.append(to);
      ul.append(li);
    }
    return ul;
  }
  function smartBox() {
    gSmartBox ||= el("div", "rt-gimport rt-gsmart");
    const box = gSmartBox, s = gSmart, d = s.draft;
    // Smart edit's box has its group's slot (morphSlots)
    box.dataset.gslot = s.of ? s.of.id : SMART_SLOT;
    // drawn again only when its state changed: a quota or filter redraw
    // leaves the draft playing as it is
    if (box.drawn === s && box.lang === locale) return box;
    const prevD = box.d, prevBusy = box.busy;
    box.drawn = s;
    box.lang = locale;
    box.d = d;
    box.busy = !!s.busy;
    box.prog = null;
    // what the box was, for smartSettle: its height, its members' places
    // and its parts' words
    const live = box.isConnected && box.closing == null;
    const from = live ? box.getBoundingClientRect().height : 0;
    const had = { mem: new Map(), text: new Map(), kept: new Set(), dim: prevBusy && !!prevD };
    if (live) {
      const b = box.getBoundingClientRect();
      for (const li of box.querySelectorAll(".rt-gsmart-mem > li")) {
        const r = li.getBoundingClientRect();
        had.mem.set(li.dataset.id, { n: li, top: r.top - b.top, left: r.left - b.left, w: r.width });
      }
      for (const c of box.children) had.text.set(c.className, c.textContent);
    }
    // its height's morph, and the step back of a draft being changed
    // (the stage is kept: its play runs on)
    for (const a of [...box.getAnimations(), ...(box.dims || [])]) a.cancel();
    box.dims = [];
    box.querySelectorAll(".rt-gsmart-ghost").forEach((n) => n.remove());
    const button = (name, cls, run) => {
      const b = el("button", "text" + (cls ? " " + cls : ""), t(name));
      b.type = "button";
      b.onclick = run;
      return b;
    };
    const busyLine = () => {
      const p = el("span", "rt-gsmart-busy");
      p.say = el("span", "", t("Drafting…"));
      p.sec = el("span", "sec");
      p.append(p.say, p.sec);
      box.prog = p;
      queueMicrotask(paintSmartBusy);
      return p;
    };
    const acts = el("div", "acts");
    const parts = [];
    if (!d) {
      gTry = null;
      smartText.setAttribute("aria-label", t("Smart create"));
      smartText.setAttribute("aria-placeholder", t("Say what you want, e.g.") + " " + t(SMART_EXAMPLES[0]));
      smartEg.k.textContent = t("Say what you want, e.g.");
      smartEgTurn?.cancel();
      smartEg.x.textContent = smartEgSay();
      smartEgRun();
      smartText.disabled = !!s.busy;
      smartText.onkeydown = (e) => {
        // Enter drafts; Shift+Enter is a new line, and an IME's Enter
        // picks its words
        if (e.key === "Enter" && !e.shiftKey && !e.isComposing && e.keyCode !== 229) { e.preventDefault(); askSmart(smartText.value); }
        else if (e.key === "Escape") { e.preventDefault(); s.busy ? stopSmart() : closeSmart(); }
      };
      parts.push(smartField);
      if (s.busy) {
        acts.append(busyLine(), el("span", "grow"), button("Stop", "", stopSmart));
        parts.push(acts);
        // the preview's shape, waiting for it
        const sk = el("div", "rt-gsmart-skel");
        sk.setAttribute("aria-hidden", "true");
        ["hd", "l1", "l2", "fl", "m", "m", "m"].forEach((k, i) => { const b = el("i", k); b.style.setProperty("--i", i); sk.append(b); });
        parts.push(sk);
      } else {
        const ideas = el("div", "rt-gsmart-ideas");
        for (const idea of SMART_IDEAS) {
          const b = el("button", "rt-gsmart-idea", t(idea));
          b.type = "button";
          b.onclick = () => { smartText.value = t(idea); askSmart(smartText.value); };
          ideas.append(b);
        }
        parts.push(ideas);
        acts.append(drafterPick(), el("span", "grow"), button("Cancel", "", closeSmart), button("Draft it", "primary", () => askSmart(smartText.value)));
        parts.push(acts);
      }
      for (const p of parts) if (box.contains(p)) had.kept.add(p);
      box.replaceChildren(...parts);
      if (live) queueMicrotask(() => smartSettle(box, from, had, "busy"));
      return box;
    }
    const g = d.group;
    const hd = el("div", "rt-gsmart-hd");
    hd.append(el("b", "", g.name));
    const route = GROUP_ROUTE_OPTS.find(([id]) => id === (g.routing || ""));
    if (!(g.rules || []).length && route) hd.append(el("span", "note", t(route[1])));
    parts.push(hd);
    if (d.summary && !d.current) parts.push(el("p", "rt-gsmart-sum", d.summary));
    const flow = smartFlow(d);
    if (flow) parts.push(flow);
    // each member, and what it is there for
    // A Smart edit's change says what it does to the group: a member it
    // adds is marked, one it drops stays in the list, struck through
    const mem = el("ul", "rt-gsmart-mem");
    const was = s.of && !d.current ? s.of.members || [] : null;
    for (const id of g.members || []) {
      const li = el("li");
      li.dataset.id = id;
      const add = was && !was.includes(id);
      if (add) li.classList.add("add");
      li.append(memberIcon(id), el(add ? "ins" : "span", "mn", memberLabel(g, id)));
      if (d.roles?.[id]) li.append(el("span", "role", d.roles[id]));
      mem.append(li);
    }
    for (const id of was || []) {
      if ((g.members || []).includes(id)) continue;
      const li = el("li", "gone");
      li.dataset.id = id;
      li.append(memberIcon(id), el("del", "mn", memberLabel(s.of, id)));
      mem.append(li);
    }
    parts.push(mem);
    if (d.unmet?.length) {
      const un = el("ul", "rt-gsmart-unmet");
      for (const u of d.unmet) un.append(el("li", "", u));
      parts.push(un);
    }
    parts.push(smartTry(g, d, s.of?.id));
    // a change, in words: the draft goes along (Smart edit's first, the
    // group as it is)
    const more = el("div", "rt-gsmart-change");
    smartMore.placeholder = t(d.current ? "Say what to change" : "Change something, e.g. cheaper, or add Kimi");
    smartMore.setAttribute("aria-label", smartMore.placeholder);
    smartMore.disabled = !!s.busy;
    smartMore.onkeydown = (e) => {
      if (e.key === "Enter" && !e.isComposing && e.keyCode !== 229) { e.preventDefault(); askSmart(smartMore.value, g); }
      else if (e.key === "Escape") { e.preventDefault(); s.busy ? stopSmart() : closeSmart(); }
    };
    more.append(smartMore);
    if (s.busy) more.append(busyLine(), button("Stop", "", stopSmart));
    else more.append(button("Change", "", () => askSmart(smartMore.value, g)));
    parts.push(more);
    if (d.current && !s.busy) {
      const ideas = el("div", "rt-gsmart-ideas");
      for (const idea of SMART_EDIT_IDEAS) {
        const b = el("button", "rt-gsmart-idea", t(idea));
        b.type = "button";
        b.onclick = () => { smartMore.value = t(idea); askSmart(smartMore.value, g); };
        ideas.append(b);
      }
      parts.push(ideas);
    }
    // the model it was drafted with, else (Smart edit's group as it is) the one that will draft it
    acts.append(d.model ? draftBy(g, d) : drafterPick(), el("span", "grow"), button("Cancel", "", closeSmart));
    // the group as it is has nothing to allow yet
    if (!d.current) acts.append(button("Edit", "", editSmart), button(s.of ? "Allow and save" : "Allow and create", "primary rt-gsmart-ok", createSmart));
    if (d.model && d.missing && !s.busy) parts.push(el("div", "note err rt-gsmart-missing", t("{model}, picked to draft groups, isn't set up any more: its provider was removed or turned off, or no longer has it. {auto}, the automatic choice, drafted this one. Pick another model below.", { model: d.picked, auto: memberLabel(g, d.model) })));
    parts.push(acts);
    box.replaceChildren(...parts);
    const kind = s.busy ? "busy-draft" : prevD && prevD !== d ? "changed" : prevD === d && prevBusy ? "undim" : prevD === d ? "busy" : "draft";
    if (live) queueMicrotask(() => smartSettle(box, from, had, kind));
    return box;
  }
  // draftBy: the model a draft was made with, which a click changes
  // (YALLFM on X: Image recognition's pick drafted every group, with no
  // way to ask a stronger one). The pick is Settings › Models ›
  // Advanced's Group drafting (settings.GroupDraft), kept for every draft
  // after, and the last ask is drafted again with it
  function draftBy(g, d) {
    return drafterButton(t("Drafted by {m}", { m: memberLabel(g, d.model) }), d.missing ? "" : d.picked || "", d.auto, (v) => pickDrafter(v, d));
  }
  // drafterPick: before anything is drafted, the model that will draft
  // it, which the same picker changes (YALLFM on X: Drafted by showed
  // only once a first draft was in). It is read from Settings
  // (groupDraft, else Automatic's translateAuto, as draftModel chooses),
  // so it comes into its place once they are read; nothing to draft
  // with, nothing shown. Its holder (no box of its own) is filled again
  // in place: the box isn't drawn again, which would take the focus
  // from the words being typed
  let gDrafterRead = null;
  function drafterPick() {
    const at = el("span", "rt-gsmart-pick");
    at.style.display = "contents";
    if (!prefs) {
      gDrafterRead ||= loadSettings().catch(() => {}).finally(() => {
        gDrafterRead = null;
        drafterAgain();
      });
      return at;
    }
    const pick = prefs.groupDraft || "", gone = !!pick && pick === prefs.groupDraftMissing, auto = prefs.translateAuto || "";
    const m = pick && !gone ? pick : auto;
    if (m) at.append(drafterButton(t("Drafts with {m}", { m: memberLabel({}, m) }), gone ? "" : pick, auto, (v) => pickDrafter(v, null)));
    return at;
  }
  function drafterAgain() {
    const at = prefs && gSmartBox?.querySelector(".acts > .rt-gsmart-pick");
    if (!at) return;
    const had = at.contains(document.activeElement), now = drafterPick();
    at.replaceWith(now);
    if (had) now.querySelector("button")?.focus({ preventScroll: true });
  }
  function drafterButton(label, value, auto, onPick) {
    const b = el("button", "text rt-gsmart-by");
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.append(el("span", "", label), svg(CHEV, 11, 1.6));
    const opt = (x) => ({ value: x.id, label: x.name || x.id, note: x.providerName, icon: x.icon, group: x.providerName, ref: x.id, context: x.context, free: x.free, zero: x.zero });
    const subs = groups.groups.filter((x) => !x.hidden)
      .map((x) => ({ value: "group/" + x.id, label: x.name, note: "group/" + x.id, icons: groupIcons(x), group: ROUTING_GROUPS, ref: "group/" + x.id }));
    b.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key: "groupDraft", label: "model", value,
      options: [{ value: "", label: t("Automatic"), note: auto ? memberLabel({}, auto) : "", reset: true }, ...subs, ...newestFirst(groups.models).map(opt)],
      onPick }, b, ev);
    return b;
  }
  // pickDrafter saves a pick (settings.GroupDraft). Made in a draft (d),
  // the last ask is drafted again with it; made before one, the box says
  // the model the first draft will be made with
  async function pickDrafter(v, d) {
    if (d ? v === (d.picked || "") && !d.missing : prefs && v === (prefs.groupDraft || "") && prefs.groupDraft !== prefs.groupDraftMissing) return;
    try { if (!prefs) await loadSettings(); } catch (e) { return status(e.message, "err"); }
    await savePrefs({ ...prefsKeep(prefs), groupDraft: v });
    if ((prefs.groupDraft || "") !== v) return; // the save failed, and said so
    if (!d) return drafterAgain();
    // drafted again with it, if nothing else was asked meanwhile
    const again = gSmart?.draft === d && !gSmart.busy ? gSmart.again : null;
    if (again) askSmart(again.text, again.before);
  }
  async function openImport(from) {
    if (groupDirty() && !(await confirmDiscard())) return;
    gEdit = null; gSel = null; gSmart = null; gSmartFlow = null;
    gImport = from?.gallery ? { gallery: true } : {};
    gImportText.value = "";
    renderGroups();
    if (from) return previewImport({ source: from.source, into: from.into, use: from.use });
    gImportText.focus({ preventScroll: true });
  }
  function closeImport() {
    gImport = null;
    gImportText.value = "";
    renderGroups();
  }
  // importOver: the group of the user's own that pasted text would replace,
  // by the id it carries (provider.ImportGroupOver): not one magpie found
  function importOver(text) {
    const a = text.indexOf("{"), b = text.lastIndexOf("}");
    if (a < 0 || b < a) return null;
    let x;
    try { x = JSON.parse(text.slice(a, b + 1)); } catch { return null; }
    const id = typeof x?.group?.id === "string" ? x.group.id.trim().toLowerCase() : "";
    if (x?.magpie !== "routing-group" || !id) return null;
    return groups.groups.find((g) => g.id === id && !g.auto && !g.hidden) || null;
  }
  // previewImport: what importing would make here, saving nothing
  // (provider.PlanImport): a link's group fetched, or the text read; the
  // members the user sent elsewhere (use) go along, so the plan is the
  // import's own
  async function previewImport(at) {
    const was = gImport;
    const body = { use: at.use || {} };
    if (at.source) body.source = at.source;
    else body.text = at.text;
    if (at.into) body.into = at.into;
    else if (at.text && importOver(at.text)) body.replace = true;
    gImport = { ...(was || {}), busy: true };
    renderGroups();
    try {
      const p = await api("groups/preview", body);
      if (gImport === null) return; // closed meanwhile
      gImport = { pv: p, at: { ...at, source: p.source?.id || at.source, use: body.use }, gallery: was?.gallery };
    } catch (e) {
      if (gImport === null) return;
      gImport = { ...(was || {}), busy: false };
      status(e.message, "err");
    }
    renderGroups();
  }
  // importBox: a link or a group as text, then its preview: each member as
  // it would be here, sent to another provider's same model or left out by
  // a click; Import adds it; then what was added, until Done. Under the box,
  // while nothing is pasted, the groups others shared on usemagpie.ai.
  let gImportBox = null;
  function importBox() {
    gImportBox ||= el("div", "rt-gimport");
    const box = gImportBox, res = gImport.res, pv = gImport.pv;
    const parts = [];
    const acts = el("div", "acts");
    const button = (name, cls, run) => {
      const b = el("button", "text" + (cls ? " " + cls : ""), t(name));
      b.type = "button";
      b.onclick = run;
      return b;
    };
    if (res) {
      parts.push(el("div", "rt-gimport-done", t(res.replaced ? "Replaced {name}" : "Added {name}", { name: res.name })));
      if (res.missing?.length) parts.push(el("div", "rt-gimport-missing", t("Not in your magpie, left out: {models}", { models: res.missing.join(", ") })));
      if (res.instead?.length) parts.push(el("div", "rt-gimport-note", t("The same model from your own provider: {models}", { models: res.instead.join(", ") })));
      if (res.other?.length) parts.push(el("div", "rt-gimport-note", t("Sent to another of your models: {models}", { models: res.other.join(", ") })));
      if (res.rules) parts.push(el("div", "rt-gimport-note", t(res.rules === 1 ? "1 rule left out with them" : "{n} rules left out with them", { n: res.rules })));
      acts.append(button("Done", "", closeImport));
      parts.push(acts);
    } else if (pv) {
      parts.push(...previewParts(pv, gImport.at));
    } else {
      gImportText.placeholder = t("Paste a usemagpie.ai/g/… link, or a group copied as text");
      gImportText.setAttribute("aria-label", t("A routing group shared from magpie"));
      const go = button("Preview", "primary rt-gimport-go", () => {
        const text = gImportText.value.trim();
        if (!text) { gImportText.focus({ preventScroll: true }); return; }
        previewImport({ text });
      });
      go.disabled = !!gImport.busy;
      acts.append(go, button("Cancel", "", closeImport));
      parts.push(el("div", "rt-gtpl-head", t("A routing group someone shared: its models, routing and rules come with it, never a key")), gImportText, acts);
    }
    replaceKeeping(box, parts);
    return box;
  }
  // previewParts: the shared group as importing it would make it here
  function previewParts(pv, at) {
    const plan = pv.plan, src = pv.source, out = [];
    const hd = el("div", "rt-gimp-hd");
    hd.append(el("b", "", src?.title || plan.name));
    if (src?.author) hd.append(el("span", "note", t("by {name}", { name: src.author })));
    if (src?.url) {
      const page = el("a", "rt-gimp-page", t("Its page"));
      page.href = src.url;
      page.onclick = (e) => { e.preventDefault(); api("open", { url: src.url }).catch(() => {}); };
      hd.append(el("span", "grow"), page);
    }
    out.push(hd);
    const about = src?.description || plan.note;
    if (about) out.push(el("div", "rt-gimport-note rt-gimp-about", about));
    const list = el("div", "rt-gimp-list");
    for (const m of plan.members) list.append(planMember(m, at, plan.replaces || ""));
    out.push(list);
    if (plan.asks) out.push(...planClassifier(pv, at));
    const lost = plan.members.filter((m) => !m.here).length;
    if (plan.dropped) out.push(el("div", "rt-gimport-note", t(plan.dropped === 1 ? "1 rule left out with them" : "{n} rules left out with them", { n: plan.dropped })));
    const over = plan.replaces && groups.groups.find((g) => g.id === plan.replaces);
    if (over) out.push(el("div", "rt-gimport-note rt-gimport-over", t("{name} has the same id: its models, routing and rules are replaced by this group's; its accounts and folder rules stay", { name: over.name })));
    if (plan.empty) out.push(el("div", "rt-gimport-missing", t("None of its models is in your magpie: add a provider that serves one first")));
    else if (lost) out.push(el("div", "rt-gimport-note", t(lost === 1 ? "1 model left out: not in your magpie" : "{n} models left out: not in your magpie", { n: lost })));
    const acts = el("div", "acts");
    const go = el("button", "text primary rt-gimport-go", over ? t("Replace {name}", { name: over.name }) : t("Import"));
    go.type = "button";
    go.disabled = !!plan.empty || !!gImport.busy;
    go.onclick = async () => {
      go.disabled = true;
      const body = { use: at.use || {} };
      if (at.source) body.source = at.source;
      else { body.text = pv.text; if (plan.replaces) body.replace = true; }
      if (at.into) body.into = at.into;
      try {
        groups = groupsFrom(await api("groups/import", body));
        if (gUpdates && at.into) delete gUpdates[at.into];
        gImport = { res: groups.imported };
        gImportText.value = "";
        status(t(groups.imported.replaced ? "Replaced {name}" : "Added {name}", { name: groups.imported.name }), "ok");
        renderGroups();
        load(); // the gateway's model list, the agents' pickers
      } catch (e) { go.disabled = false; status(e.message, "err"); }
    };
    const back = el("button", "text", t("Back"));
    back.type = "button";
    back.onclick = () => {
      if (!gImport.gallery) { gImport = {}; renderGroups(); return; }
      closeImport();
      window.show("gallery");
    };
    const no = el("button", "text", t("Cancel"));
    no.type = "button";
    no.onclick = closeImport;
    acts.append(go, back, no);
    out.push(acts);
    return out;
  }
  // planClassifier: the model that tells a turn's intent, or rates how
  // hard it is, as importing makes it here: the shared one when it can be
  // asked, else magpie's pick; a click picks another (kawa_tsura on X: the
  // gallery's group named one this magpie couldn't ask, with no way to
  // change it, and its import failed)
  function planClassifier(pv, at) {
    const row = classifierRow(pv.plan, (v) => previewImport({ ...at, use: { ...(at.use || {}), classifier: v } }));
    row.prepend(el("i", "dot"));
    return [el("div", "rt-gal-sub rt-gimp-sub", classifierSays(pv.shared?.group)), row];
  }
  // classifierRow: the plan's classifier said as a member is: the shared
  // one → what it is here, a click picks another or none (onPick), and
  // "picked by magpie" while magpie's pick stands in for one it can't ask.
  // The import's preview and a gallery group's own view both show it
  // (canlee886 on X: the gallery showed it only on the group's web page)
  const classifierSays = (g) => t((Array.isArray(g?.rules) ? g.rules : []).some((r) => typeof r?.intent === "string" && r.intent.trim()) ? "Intent told by" : "Decided by");
  function classifierRow(plan, onPick) {
    const row = el("div", "rt-gimp-m rt-gimp-cls" + (plan.classifier ? "" : " out"));
    if (plan.classifierShared && plan.classifierShared !== plan.classifier) row.append(el("code", "from", plan.classifierShared), el("span", "to-arrow", "→"));
    const b = el("button", "text rt-gimp-pick", "");
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.append(el("span", "", plan.classifier ? classifierName(plan.classifier) : t("Left out")), svg(CHEV, 11, 1.6));
    b.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key: "classifier", label: "model", value: plan.classifier || "",
      options: [{ value: "", label: t("Leave out"), reset: true }, ...classifierOptions(plan.replaces || "")],
      onPick }, b, ev);
    row.append(b);
    if (plan.classifierPicked) row.append(el("span", "note", t("picked by magpie")));
    return row;
  }
  // planMember: one member of the shared group, and what it is here: a
  // click picks another provider's same model, or leaves it out. One this
  // magpie has none of is sent to the nearest model of its family here
  // (provider.WithNear), said picked by magpie, and a click picks any of
  // the user's models for it, or leaves it out (an X user: the gallery's
  // deepseek-v4.1-flash was left out, with its rules, while V4 was here)
  const planGroup = {}; // no group of the user's: a member as magpie names it
  function planMember(m, at, self) {
    const row = el("div", "rt-gimp-m" + (m.here ? "" : " out"));
    row.dataset.shared = m.shared;
    const from = el("code", "from", m.shared);
    from.title = m.shared;
    row.append(el("i", "dot"), from, el("span", "to-arrow", "→"));
    const picks = [...new Set([m.here, ...(m.same || [])].filter(Boolean))];
    const wanted = at.use && m.shared in at.use;
    const said = m.here ? memberLabel(planGroup, m.here) : t(wanted ? "Left out" : "Not in your magpie");
    const set = (to) => previewImport({ ...at, use: { ...(at.use || {}), [m.shared]: to } });
    const b = el("button", "text rt-gimp-pick", "");
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.append(el("span", "", said), svg(CHEV, 11, 1.6));
    if (!m.same?.length && m.here !== m.shared) {
      // none of its model here: any of the user's
      b.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key: "member", label: "model", value: m.here || "", options: planOptions(m, self), onPick: set }, b, ev);
      row.append(b);
      if (m.near && m.here === m.near && !wanted) row.append(el("span", "note", t("picked by magpie")));
      return row;
    }
    if (!picks.length && !wanted) { row.append(el("span", "to none", said)); return row; }
    b.onclick = (e) => {
      e.stopPropagation();
      const again = agentMenu?.anchor === b;
      closeAgentMenu();
      if (again) return;
      // what it would be with no pick of the user's: the same model here
      const all = [...new Set([...picks, ...(m.same || [])])];
      openRowMenu(b, [
        ...all.map((id) => ({ name: memberLabel(planGroup, id), literal: true, icon: id === m.here ? CHECK : "", run: () => set(id) })),
        { name: "Leave out", icon: m.here ? "" : CHECK, sep: all.length > 0, run: () => set("") },
      ]);
    };
    row.append(b);
    return row;
  }
  // planOptions: what a shared member none of whose model is here may be
  // sent to: the user's routing groups, but the one importing replaces
  // (self), then their models, as a group's own picker offers them; the
  // one it goes to now among them, at its effort
  function planOptions(m, self) {
    const opt = (x) => ({ value: x.id, label: x.name || x.id, note: x.providerName, icon: x.icon, group: x.providerName, ref: x.id, context: x.context, free: x.free, zero: x.zero });
    const subs = groups.groups.filter((x) => !x.hidden && x.id !== self)
      .map((x) => ({ value: "group/" + x.id, label: x.name, note: "group/" + x.id, icons: groupIcons(x), group: ROUTING_GROUPS, ref: "group/" + x.id }));
    const out = [{ value: "", label: t("Leave out"), reset: true }, ...subs, ...newestFirst(groups.models).map(opt)];
    if (m.here && !out.some((o) => o.value === m.here)) {
      const x = modelOf(m.here);
      out.splice(1, 0, { value: m.here, label: memberParts(planGroup, m.here).mn + memberParts(planGroup, m.here).at, note: x?.providerName, icon: x?.icon, group: x?.providerName, ref: m.here });
    }
    return out;
  }
  // ---------- the gallery page ----------
  // The groups others shared on usemagpie.ai (groupshare.List), on a page
  // of their own: searched, the most used or the newest first, a card each.
  // A card opens the group: what it is, and each of its models as it would
  // be here (provider.PlanImport, saving nothing); Import takes it to the
  // groups page's preview, where it is added.
  const galSec = el("div", "rt-gal");
  const galHead = el("div", "row-head rt-gal-head"), galBody = el("div", "rt-gal-body");
  galSec.append(galHead, galBody);
  const gComm = { sort: "top", q: "", page: 0, list: null, more: false, busy: null, err: "", at: 0 };
  let galShown = null, galPlan = null, galGroup = null, galTop = 0, galModels = false; // the group opened, its plan and the group itself, where the list was, the models shown
  let galUse = {}, galAsk = null; // the user's picks for the group opened (its classifier), and the plan asked last
  const galView = () => $("#view-gallery");
  const galQ = el("input", "sess-filter rt-gal-q");
  galQ.type = "search";
  galQ.placeholder = t("Search shared groups");
  galQ.setAttribute("aria-label", galQ.placeholder);
  let galTimer = 0;
  galQ.oninput = () => { clearTimeout(galTimer); galTimer = setTimeout(() => { gComm.q = galQ.value.trim(); askGallery(0); }, 300); };
  // the gallery's orders, site/groups.js's: the most used this week, the
  // most new users and likes this week, the most liked, the newest
  const GAL_SORTS = [["top", "Most used"], ["hot", "Most popular"], ["liked", "Most liked"], ["new", "Newest"]];
  // galSort is the gallery's order, picked from a menu as the Plugins
  // page's Sort is: four don't fit a narrow window side by side
  const galSort = el("button", "pm-pop mk-sort");
  galSort.type = "button";
  galSort.setAttribute("aria-haspopup", "menu");
  galSort.setAttribute("aria-expanded", "false");
  const galSortNow = el("b");
  const galSortShow = () => {
    galSortNow.textContent = t((GAL_SORTS.find(([v]) => v === gComm.sort) || GAL_SORTS[0])[1]);
    galSort.setAttribute("aria-label", t("Sort") + ": " + galSortNow.textContent);
  };
  galSort.append(galSortNow, svg(CHEV, 10, 1.8));
  galSort.onclick = (e) => {
    e.stopPropagation();
    openProtoMenu(galSort, GAL_SORTS.map(([v, name]) => ({ v, name, note: "" })), gComm.sort, (v) => {
      if (v === gComm.sort) return;
      gComm.sort = v;
      askGallery(0);
    }, "Sort", "pm-sortmenu", "right");
  };
  // galShare is Share… in the gallery's head: a menu of the user's own
  // groups, each one's share sheet (shareSheet) as its menu's Share…
  // opens it; hidden when there is none (one magpie found is changed
  // first to be shared)
  const galShare = el("button", "pm-pop rt-gal-share", t("Share…"));
  galShare.type = "button";
  galShare.setAttribute("aria-haspopup", "menu");
  galShare.setAttribute("aria-expanded", "false");
  // in the page's order (groupBand), the pinned first
  const shareable = () => (groups?.groups || []).filter((g) => !g.auto && !g.hidden).sort((a, b) => groupBand(a) - groupBand(b));
  // galShareShow: Share… there only while the user has a group to share
  function galShareShow() {
    galShare.textContent = t("Share…");
    galShare.hidden = !shareable().length;
  }
  galShare.onclick = (e) => {
    e.stopPropagation();
    const mine = shareable();
    openProtoMenu(galShare, mine.map((g) => {
      return { v: g.id, name: g.name, literalName: true, note: groups?.links?.[g.id] ? t("Shared") : "" };
    }), null, (id) => {
      const g = mine.find((x) => x.id === id);
      if (g) shareSheet(g);
    }, "Share", "rt-sharemenu", "right");
  };
  // galHeadFloat: keep the gallery's head (Back, Search, Sort, Share…) pinned
  // at the top of #view-gallery with a frosted band once scrolled (chen on
  // Discord), measuring the view's padding so the band never overflows sideways
  let galHeadWired = null, galHeadRO = null, galHeadRaf = 0;
  function galHeadMeasure() {
    const v = galView();
    if (!v) return;
    const cs = getComputedStyle(v);
    for (const [k, val] of [["pt", cs.paddingTop], ["pl", cs.paddingLeft], ["pr", cs.paddingRight]]) {
      if (v.style.getPropertyValue("--gal-" + k) !== val) v.style.setProperty("--gal-" + k, val);
    }
    const h = galHead.offsetHeight;
    if (h) {
      const hv = h + "px";
      if (v.style.getPropertyValue("--gal-head-h") !== hv) v.style.setProperty("--gal-head-h", hv);
    }
  }
  function galHeadFloat() {
    const v = galView();
    if (!v) return;
    galHead.classList.toggle("stuck", !v.hidden && !galShown && v.scrollTop > 2);
  }
  function galHeadWire() {
    const v = galView();
    if (!v || galHeadWired === v) return;
    galHeadWired = v;
    v.addEventListener("scroll", galHeadFloat, { passive: true });
    addEventListener("resize", () => { galHeadMeasure(); galHeadFloat(); });
    if (typeof ResizeObserver === "function") {
      galHeadRO?.disconnect();
      galHeadRO = new ResizeObserver(() => {
        if (galHeadRaf) return;
        galHeadRaf = requestAnimationFrame(() => { galHeadRaf = 0; galHeadMeasure(); galHeadFloat(); });
      });
      galHeadRO.observe(v);
      galHeadRO.observe(galHead);
    }
    galHeadMeasure();
    galHeadFloat();
  }
  window.routingGalleryHome = (main) => {
    const to = main?.querySelector("#rtGallery") || $("#rtGallery");
    if (to && galSec.parentElement !== to) to.append(galSec);
    galHeadWire();
  };
  window.routingGalleryHome();
  if ($("#rtGallery")) byWidth($("#rtGallery"), { max520: (w) => w <= 520 });
  // preview cache for opened gallery groups, keyed by source + imported + local model set
  const galPreviewCache = new Map();
  let galOpenSeq = 0;
  const galModelsKey = () => (groups?.models || []).map((m) => m.id).join("\n");
  const galCacheKey = (c) => `${c.id}\n${c.imported || ""}`;
  // opened: the list read again when it is a minute old, kept on the page
  // meanwhile; a group still open stays open
  // galAgain: a group shared or taken down here is in the gallery, or
  // gone from it, at once when it is open, else when it is next opened
  function galAgain() {
    gComm.at = 0;
    galPreviewCache.clear();
    if (view === "gallery" && !galShown) askGallery(0);
  }
  window.routingGalleryOpen = () => {
    renderGallery();
    if (!gComm.busy && (!gComm.list || Date.now() - gComm.at > 60e3)) return askGallery(0);
  };
  async function askGallery(page) {
    const ask = { sort: gComm.sort, q: gComm.q, page };
    gComm.busy = ask;
    renderGallery();
    try {
      const r = await api("groups/community", ask);
      if (gComm.busy !== ask) return; // a newer search went out
      // a later page read at another time can repeat a group the
      // ones before moved down: shown once
      const had = new Set(page ? (gComm.list || []).map((c) => c.id) : []);
      gComm.list = [...(page ? gComm.list || [] : []), ...(r.groups || []).filter((c) => !had.has(c.id))];
      gComm.more = !!r.more;
      gComm.page = page;
      gComm.of = ask.sort + "\n" + ask.q;
      gComm.err = "";
      gComm.at = Date.now();
    } catch (e) {
      if (gComm.busy !== ask) return;
      gComm.err = e.message;
      // a search's first page that failed: the groups shown are another
      // search's, and its error is said in their place (ManTouMT, #9122),
      // not their cards or "No shared group matches"; the same search
      // read again keeps what it had
      if (!page && gComm.of !== ask.sort + "\n" + ask.q) {
        gComm.list = null;
        gComm.at = 0;
      }
    }
    gComm.busy = null;
    renderGallery();
  }
  // the next page (ApocalypseYun on X: "More", 多 in Chinese, read as
  // nothing to press): asked for when its button is pressed or scrolled
  // near; after a failed one, only a press asks again
  const galCards = el("div", "rt-gal-cards"), galCardOf = new WeakMap();
  const galMore = el("button", "text rt-gal-more");
  galMore.type = "button";
  galMore.dataset.unrolls = ""; // it goes down with the groups it brings in
  const nextPage = () => { if (!gComm.busy && gComm.more && gComm.list) askGallery(gComm.page + 1); };
  galMore.onclick = nextPage;
  // made once the page is there, its scrolling the root the margin is in
  let galNear = null;
  const nearOf = () => {
    const root = galView();
    if (!root || typeof IntersectionObserver !== "function") return null;
    if (galNear?.root !== root) {
      galNear?.disconnect();
      galNear = new IntersectionObserver((seen) => {
        if (seen.some((e) => e.isIntersecting) && !gComm.err && !galShown) nextPage();
      }, { root, rootMargin: "0px 0px 120px 0px" });
    }
    return galNear;
  };
  // the way back to the groups, at the toolbar's leading edge as gBack is
  // on theirs; Escape and the mouse's Back take it too
  const galUp = el("button", "text rt-gal-back rt-gal-up");
  galUp.type = "button";
  galUp.append("‹ ", el("span", "", t("Routing groups")));
  galUp.onclick = () => window.show("groups");
  galUp.dataset.back = "";
  galUp.forward = () => () => window.show("gallery");
  function renderGallery() {
    galSec.classList.toggle("open", !!galShown);
    if (galShown) return replaceKeeping(galBody, galDetail(galShown));
    galUp.lastChild.textContent = t("Routing groups"); // in the language now
    // the search first, as the groups page's filter; the page's title names it
    if (!galHead.firstChild) galHead.append(galUp, galQ, el("span", "grow"), galSort, galShare);
    galSortShow();
    galShareShow();
    const parts = [];
    const none = (s) => el("div", "note rt-gal-none", s);
    if (gComm.err && !gComm.list) parts.push(none(t("Couldn't reach usemagpie.ai: {error}", { error: gComm.err })));
    else if (!gComm.list) parts.push(galSkeleton());
    else if (!gComm.list.length) parts.push(none(t(gComm.q ? "No shared group matches" : "No group is shared yet")));
    else {
      // each card drawn once and kept, so a page coming in adds below the
      // ones read and the reader stays where they are
      replaceKeeping(galCards, gComm.list.map((c) => {
        if (!galCardOf.has(c)) galCardOf.set(c, galleryCard(c));
        return galCardOf.get(c);
      }));
      parts.push(galCards);
    }
    const later = !!gComm.busy?.page;
    if (gComm.list?.length && gComm.more) {
      if (gComm.err && !later) parts.push(none(t("Couldn't reach usemagpie.ai: {error}", { error: gComm.err })));
      galMore.textContent = later ? t("Loading…") : t("Load more");
      galMore.classList.toggle("busy", later);
      galMore.setAttribute("aria-disabled", String(!!gComm.busy));
      parts.push(galMore);
    }
    galBody.classList.toggle("busy", !!gComm.busy && !later && !!gComm.list);
    replaceKeeping(galBody, parts);
    galHeadWire();
    galHeadMeasure();
    galHeadFloat();
    // watched again on each draw, so a button still in view once a page
    // is in asks for the next
    const near = nearOf();
    if (near) {
      near.disconnect();
      if (galMore.isConnected && !gComm.busy) near.observe(galMore);
    }
  }
  // galSkeleton: the cards' shapes while the first page is on its way,
  // each part where a card puts it, so the list takes their place
  // without the page jumping
  function galSkeleton() {
    const box = el("div", "rt-gal-cards rt-gal-sk");
    box.setAttribute("role", "status");
    box.setAttribute("aria-busy", "true");
    box.setAttribute("aria-label", t("Loading…"));
    const bar = (cls) => el("span", "skeleton " + cls);
    for (let i = 0; i < 8; i++) {
      const card = el("div", "rt-gal-skcard");
      card.setAttribute("aria-hidden", "true");
      const hd = el("div", "hd");
      hd.append(bar("sk-title"), bar("sk-like"));
      card.append(hd, bar("sk-by"), bar("sk-line"), bar("sk-line short"), bar("sk-facts"));
      box.append(card);
    }
    return box;
  }
  // likeButton: ♥ and how many like it; a click likes or unlikes it
  function likeButton(c) {
    const like = el("button", "rt-gal-like" + (c.liked ? " on" : ""));
    like.type = "button";
    like.setAttribute("aria-pressed", String(!!c.liked));
    like.setAttribute("aria-label", t("Like"));
    like.append(svg(HEART, 12, 1.5), el("span", "", String(c.likes || 0)));
    like.onclick = async (e) => {
      e.stopPropagation();
      like.disabled = true;
      try {
        const r = await api("groups/like", { source: c.id, on: !c.liked });
        c.liked = !c.liked;
        c.likes = r.likes;
        like.classList.toggle("on", c.liked);
        like.setAttribute("aria-pressed", String(c.liked));
        like.lastChild.textContent = String(c.likes || 0);
      } catch (err) { status(err.message, "err"); }
      like.disabled = false;
    };
    return like;
  }
  // a member as the group shared it: its model, the provider's id quiet
  const sharedModel = (m) => m.split("/").slice(1).join("/") || m;
  // galFacts: who shared it and how many use it, one quiet line
  function galFacts(c) {
    const line = el("div", "rt-gal-facts");
    const n = c.members?.length || 0;
    const here = el("span", "here" + (c.here ? c.here === n ? " all" : " some" : ""));
    here.append(el("i", "dot"), t("{here} of {n} models in your magpie", { here: c.here || 0, n }));
    line.append(here);
    if (c.uses) line.append(el("span", "", t(c.uses === 1 ? "used by 1" : "used by {n}", { n: c.uses })));
    if (c.mine) line.append(el("span", "tag", t("Yours")));
    else if (c.imported) line.append(el("span", "tag", t("Imported")));
    return line;
  }
  function galleryCard(c) {
    const card = el("div", "rt-gal-card" + (c.here ? "" : " none"));
    card.dataset.id = c.id;
    card.tabIndex = 0;
    card.setAttribute("role", "button");
    const hd = el("div", "hd");
    hd.append(el("b", "", c.title), likeButton(c));
    card.append(hd);
    if (c.author) card.append(el("div", "by", t("by {name}", { name: c.author })));
    if (c.description) card.append(el("div", "about", c.description));
    card.append(el("div", "mem", (c.members || []).map(sharedModel).join(memberJoin(c))));
    card.append(galFacts(c));
    card.onclick = () => openShared(c, card);
    card.onkeydown = (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); openShared(c, card); } };
    return card;
  }
  function animateGalOpen(from) {
    const dhead = galBody.querySelector(".rt-gal-dhead");
    const detail = galBody.querySelector(".rt-gal-detail");
    if (!detail) return;
    if (still()) {
      detail.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 150, easing: "ease-out" });
      dhead?.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 150, easing: "ease-out" });
      return;
    }
    dhead?.animate(
      [{ opacity: 0, transform: "translateY(-4px)" }, { opacity: 1, transform: "none" }],
      { duration: 220, easing: ENTER },
    );
    const to = detail.getBoundingClientRect();
    if (from && from.width > 0 && from.height > 0 && to.width > 0 && to.height > 0) {
      const s = Math.max(0.62, Math.min(1, from.width / to.width));
      const dx = from.left - to.left;
      const dy = from.top - to.top;
      const w = Math.min(to.width, from.width / s);
      const h = Math.min(to.height, from.height / s);
      const right = Math.max(0, to.width - w);
      const bottom = Math.max(0, to.height - h);
      const r = Math.min(12, from.height / 2) / s;
      detail.animate([
        { transformOrigin: "0 0", transform: `translate(${dx}px, ${dy}px) scale(${s})`, clipPath: `inset(0px ${right}px ${bottom}px 0px round ${r}px)`, opacity: 0.75 },
        { transformOrigin: "0 0", transform: "none", clipPath: "inset(0px round 12px)", opacity: 1 },
      ], { duration: 280, easing: ENTER });
    } else {
      detail.animate(
        [{ opacity: 0, transform: "translateY(10px) scale(.985)" }, { opacity: 1, transform: "none" }],
        { duration: 240, easing: ENTER },
      );
    }
  }
  // openShared: a group's own view on the page, its plan asked for; the
  // list's place kept for Back. Waits a brief beat for groups/preview before
  // morphing from the clicked card so fast replies land directly on the
  // complete stage without flashing an intermediate model list (chen on Discord).
  async function openShared(c, cardEl) {
    const seq = ++galOpenSeq;
    const srcEl = cardEl || galBody.querySelector(`.rt-gal-card[data-id="${CSS.escape(c.id)}"]`);
    const fromRect = srcEl?.isConnected ? srcEl.getBoundingClientRect() : null;
    galTop = galView()?.scrollTop || 0;
    galModels = false;
    galUse = {};
    const hit = galPreviewCache.get(galCacheKey(c));
    const warm = hit && hit.modelsKey === galModelsKey() && Date.now() - hit.at < 60e3;
    if (warm) {
      galShown = c;
      galPlan = hit.plan;
      galGroup = hit.group;
      renderGallery();
      if (galView()) galView().scrollTop = 0;
      galSec.querySelector(".rt-gal-back")?.focus({ preventScroll: true });
      animateGalOpen(fromRect);
      return;
    }
    galPlan = null;
    galGroup = null;
    const ask = galAsk = {};
    const pending = api("groups/preview", { source: c.id, into: c.imported || "", use: galUse }).then(
      (p) => {
        galPreviewCache.set(galCacheKey(c), { plan: p.plan, group: p.shared?.group || null, modelsKey: galModelsKey(), at: Date.now() });
        return { ok: true, p };
      },
      (e) => ({ ok: false, e }),
    );
    const early = await Promise.race([
      pending,
      new Promise((r) => setTimeout(() => r(null), 180)),
    ]);
    if (seq !== galOpenSeq || galAsk !== ask) return;
    if (galView()?.hidden) return;
    galShown = c;
    if (early) {
      if (early.ok) {
        galPlan = early.p.plan;
        galGroup = early.p.shared?.group || null;
      } else {
        galPlan = { err: early.e.message };
      }
    }
    renderGallery();
    if (galView()) galView().scrollTop = 0;
    galSec.querySelector(".rt-gal-back")?.focus({ preventScroll: true });
    animateGalOpen(fromRect);
    if (early) return;
    const res = await pending;
    if (seq !== galOpenSeq || galShown !== c || galAsk !== ask) return;
    const hadSkel = !!galBody.querySelector(".rt-gal-skflow");
    if (res.ok) {
      galPlan = res.p.plan;
      galGroup = res.p.shared?.group || null;
    } else {
      galPlan = { err: res.e.message };
    }
    renderGallery();
    if (hadSkel) {
      const flowEl = galBody.querySelector(".rt-gal-detail .rt-gf");
      flowEl?.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 200, easing: "ease-out" });
    }
  }
  // askShared: the opened group's plan with the user's picks; the last
  // asked is the one shown
  async function askShared(c) {
    const ask = galAsk = {};
    try {
      const p = await api("groups/preview", { source: c.id, into: c.imported || "", use: galUse });
      if (!Object.keys(galUse).length) {
        galPreviewCache.set(galCacheKey(c), { plan: p.plan, group: p.shared?.group || null, modelsKey: galModelsKey(), at: Date.now() });
      }
      if (galShown === c && galAsk === ask) { galPlan = p.plan; galGroup = p.shared?.group || null; renderGallery(); }
    } catch (e) {
      if (galShown !== c || galAsk !== ask) return;
      if (galPlan?.members) status(e.message, "err"); // a pick's plan: the one shown stays
      else { galPlan = { err: e.message }; renderGallery(); }
    }
  }
  function closeShared() {
    galOpenSeq++;
    const id = galShown?.id;
    galShown = null;
    renderGallery();
    if (galView()) galView().scrollTop = galTop;
    galHeadFloat();
    if (galCards.isConnected) {
      galCards.animate(
        still() ? [{ opacity: 0 }, { opacity: 1 }] : [{ opacity: 0, transform: "scale(.985)" }, { opacity: 1, transform: "none" }],
        { duration: 180, easing: ENTER },
      );
    }
    galBody.querySelector(`.rt-gal-card[data-id="${CSS.escape(id || "")}"]`)?.focus({ preventScroll: true });
  }
  // galFlow: a shared group played as the Routing page plays a request,
  // as its page on usemagpie.ai plays it (site/groups.js STAGE), with each
  // model as it would be here. A magpie carries each turn from the agent
  // to magpie, which checks the rules from the top and sends it on to the
  // first that matches; another brings the answer back, and the turn's
  // tool round stays on that model. A group with no rules sends requests
  // as its routing does: one rate limited passes the request on, one used
  // up hands over. It rests out of sight and stops once the page lets it
  // go; a rule clicked opens, and is played next. Kept while the same
  // group and its members here are open: drawn again, it would start over.
  let galFlowKept = null;
  function galFlow(c, g, plan) {
    // a classifier picked asks the plan again, its members as they were
    const here = JSON.stringify(plan.members.map((m) => m.here || ""));
    if (galFlowKept?.c !== c || galFlowKept.here !== here || galFlowKept.node?.dataset.gone) galFlowKept = { c, here, node: flowOf(g, plan) };
    return galFlowKept.node;
  }
  // a rule's intent as its first sentence
  const gistOf = (s) => s.match(/^(.+?[.。!?！？])(\s|$)/s)?.[1].replace(/[.。]$/, "") || s;
  const AGENT_MARK = '<rect x="3" y="4.5" width="18" height="15" rx="3"/><path d="M7.5 10l3 2.5-3 2.5M12.5 15h4"/>';
  const FLOW_SIM = 5; // a group without rules: its first models, played
  function flowOf(g, plan) {
    const rules = (Array.isArray(g.rules) ? g.rules : []).filter((r) => r && typeof r === "object");
    const members = (Array.isArray(g.members) ? g.members : []).filter((m) => typeof m === "string");
    const sim = !rules.length, mode = typeof g.routing === "string" ? g.routing : "";
    if (sim && Math.min(members.length, FLOW_SIM) < 2) return null;
    const route = GROUP_ROUTE_OPTS.find(([id]) => id === mode);
    const how = t(route ? route[1] : mode);
    const hereOf = (s) => plan?.members?.find((m) => m.shared === s)?.here || "";
    const nameOf = (s) => { const h = hereOf(s); return h ? memberParts(planGroup, h).mn : sharedModel(s); };
    const labelOf = (s) => { const h = hereOf(s); return h ? memberLabel(planGroup, h) : sharedModel(s); };
    // a model as a chip: its logo and name here, or the name it was
    // shared by, dashed, when this magpie has none
    const chipOf = (s, eff) => {
      const h = hereOf(s), mc = el("span", "rt-gf-mc" + (h ? "" : " none"));
      mc.title = h ? memberLabel(planGroup, h) : `${sharedModel(s)} · ${t("Not in your magpie")}`;
      mc.append(h ? memberIcon(h) : icon("generic"), el("span", "mn", h ? memberParts(planGroup, h).mn : sharedModel(s)));
      if (eff) mc.append(el("span", "rt-gf-ef", eff));
      return mc;
    };
    const S = el("section", "rt-gf" + (sim ? " sim" : ""));
    const stage = el("div", "rt-gf-stage");
    const sv = (cls) => { const e = document.createElementNS(NS, "svg"); e.setAttribute("class", cls); e.setAttribute("aria-hidden", "true"); return e; };
    const wires = sv("rt-wires"), sky = sv("rt-sky"), ag = sv("rt-gf-ag"), logo = sv("rt-bird");
    ag.setAttribute("viewBox", "0 0 24 24");
    ag.innerHTML = AGENT_MARK;
    logo.setAttribute("viewBox", "0 0 44 44");
    logo.innerHTML = '<use href="#bird"/>';
    const match = (Array.isArray(g.match) ? g.match : []).filter((x) => typeof x === "string");
    const src = el("div", "rt-node rt-src rt-gf-src"), who = el("small", "", match.length ? match[0] + (match.length > 1 ? " …" : "") : "");
    src.append(ag, el("b", "", t("Your agent")), who);
    const hub = el("div", "rt-node rt-hub"), pill = el("i", "", sim ? how : t("Rules"));
    hub.append(logo, el("b", "", "magpie"), pill);
    const list = el("ol", "rt-gf-rows");
    const row = (no, lead, end) => {
      const li = el("li");
      li.append(el("i", "no", no), lead, el("em", "", ...(end ? [end] : [])));
      return li;
    };
    const rows = [];
    if (!sim) {
      rules.forEach((r, i) => {
        const intent = typeof r.intent === "string" ? r.intent.trim() : "";
        const said = [intent ? gistOf(intent) : "", ruleText({ ...r, intent: "" })].filter(Boolean).join(" · ");
        const use = rUses(r).filter((m) => typeof m === "string");
        const li = row(String(i + 1), el("b", "", said || t("Any other turn")), use.length ? chipOf(use[0], typeof r.useEffort === "string" ? r.useEffort : "") : null);
        li.append(el("small", "", ruleLine(r, labelOf)));
        Object.assign(li.dataset, { k: !said ? "always" : intent ? "intent" : "when" });
        Object.assign(li, { turn: said || t("Any other turn"), m: use.length ? nameOf(use[0]) : "", miss: !!use.length && !hereOf(use[0]) });
        rows.push(li);
      });
      if (!rows.some((x) => x.dataset.k === "always")) {
        const mc = el("span", "rt-gf-mc bare");
        mc.append(el("span", "mn", how), el("span", "rt-gf-ef", t("{n} models", { n: members.length })));
        const li = row("·", el("b", "", t("Any other turn")), mc);
        li.dataset.k = "rest";
        Object.assign(li, { turn: t("Any other turn"), m: how });
        rows.push(li);
      }
      // a rule opens to say all of it, and is played next
      rows.forEach((li, j) => {
        li.tabIndex = 0;
        li.setAttribute("role", "button");
        li.setAttribute("aria-expanded", "false");
        const open = () => { li.setAttribute("aria-expanded", String(li.classList.toggle("open"))); cue = j; };
        li.onclick = open;
        li.onkeydown = (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); open(); } };
      });
    } else {
      for (const m of members.slice(0, FLOW_SIM)) {
        const li = row(String(rows.length + 1), chipOf(m, ""), null);
        const bar = el("i", "bar");
        bar.append(el("i"));
        li.append(bar);
        li.m = nameOf(m);
        li.w = Math.max(1, Number.isInteger(g.weights?.[m]) ? g.weights[m] : 1);
        li.pick = g.pick === m;
        rows.push(li);
      }
    }
    for (const li of rows) li.append(el("span", "tag"));
    list.append(...rows);
    stage.append(wires, src, hub, list, sky);
    const cap = el("p", "rt-gf-cap");
    cap.setAttribute("aria-live", "polite");
    S.append(stage, cap);

    // what it says as it plays
    const say = {
      intro: sim ? t("Your agent sends each request to magpie.") : t("Your agent sends each turn to magpie. magpie checks the rules from the top, and the first that matches picks the model."),
      rest: t("No rule matches, so “{mode}” picks from all {count} models.", { mode: how, count: members.length }),
      newTurn: (s) => t("A new turn: {s}", { s }),
      rule: (n) => t("Rule {n}", { n }),
      matched: (n, m) => t("Rule {n} matches, so {m} answers. The rest of the group waits behind it in case it fails.", { n, m }),
      missing: (n, m) => t("Rule {n} matches, but {m} isn't in your magpie yet.", { n, m }),
      stay: (m) => t("The turn's tool round stays on {m}; the rules aren't checked again.", { m }),
      req: (k) => t("Request {k}", { k }),
      goes: (k, m) => t("Request {k} goes to {m}.", { k, m }),
      limitedCap: (m) => t("{m} is rate limited. magpie passes the request on; your agent never sees the error.", { m }),
      usedUpCap: (m) => t("{m} is used up, so the next request goes to the next model.", { m }),
    };
    const said = sim ? [say.intro, ...rows.flatMap((r) => [say.goes(999, r.m), say.limitedCap(r.m), say.usedUpCap(r.m)])]
      : [say.intro, say.rest, ...rows.flatMap((r, i) => [say.newTurn(r.turn), say.matched(i + 1, r.m), say.missing(i + 1, r.m), say.stay(r.m)])];
    const cls = !sim && typeof g.classifier === "string" && !!g.classifier && rules.some((r) => typeof r.intent === "string" && r.intent);
    const stays = g.affinity !== "off";

    // the clock: it runs while the stage is in sight
    let clock = 0, trips = [], seen = false, cue = -1, gone = false, was = false;
    const wSrc = document.createElementNS(NS, "path");
    wires.append(wSrc);
    for (const r of rows) { r.wire = document.createElementNS(NS, "path"); wires.append(r.wire); }
    const again = (e, c) => { e.classList.remove(c); void e.offsetWidth; e.classList.add(c); };
    const wait = (ms) => new Promise((res) => trips.push({ t0: clock, dur: ms, res }));
    const fly = (c, p, rev, ms) => new Promise((res) => trips.push({ c, p, rev, t0: clock, dur: still() ? 0 : ms, res }));
    function layout() {
      const r = stage.getBoundingClientRect();
      const sw = stage.offsetWidth, sh = stage.offsetHeight;
      if (!r.width || !sw || !sh) return;
      const sx = r.width / sw, sy = r.height / sh;
      const box = (e) => { const b = e.getBoundingClientRect(); return { l: (b.left - r.left) / sx, r: (b.right - r.left) / sx, t: (b.top - r.top) / sy, b: (b.bottom - r.top) / sy, cx: ((b.left + b.right) / 2 - r.left) / sx, cy: ((b.top + b.bottom) / 2 - r.top) / sy }; };
      for (const e of [wires, sky]) e.setAttribute("viewBox", `0 0 ${sw} ${sh}`);
      const s = box(src), h = box(hub);
      wSrc.setAttribute("d", h.l > s.r ? `M${s.r} ${s.cy} L${h.l} ${h.cy}` : `M${s.cx} ${s.b} L${h.cx} ${h.t}`);
      for (const x of rows) {
        const b = box(x);
        if (b.l > h.r) { const m = (h.r + b.l) / 2; x.wire.setAttribute("d", `M${h.r} ${h.cy} C${m} ${h.cy} ${m} ${b.cy} ${b.l} ${b.cy}`); }
        else { const l = b.l - 12; x.wire.setAttribute("d", `M${h.cx} ${h.b} C${h.cx} ${h.b + 24} ${l} ${h.b + 2} ${l} ${h.b + 26} L${l} ${b.cy - 10} Q${l} ${b.cy} ${b.l} ${b.cy}`); }
      }
    }
    function carrier(dot) {
      if (!dot) {
        dot = document.createElementNS(NS, "circle");
        dot.setAttribute("r", 4.5);
        dot.setAttribute("class", "pkt");
        dot.setAttribute("visibility", "hidden");
        sky.append(dot);
      }
      const b = document.createElementNS(NS, "g");
      b.setAttribute("class", "rt-flier" + (still() ? " calm" : ""));
      b.setAttribute("visibility", "hidden");
      b.innerHTML = FLIER;
      sky.append(b);
      return { dot, b };
    }
    function off(c) {
      const b = c.b;
      if (!b) return;
      c.b = null;
      const w = still() ? 500 : 0;
      setTimeout(() => b.classList.add("away"), w);
      setTimeout(() => b.remove(), w + 450);
    }
    function pose(tr, e) {
      const p = tr.p, L = p.getTotalLength();
      if (!L) return;
      const d = (tr.rev ? 1 - e : e) * L, pt = p.getPointAtLength(d), c = tr.c;
      c.dot.setAttribute("cx", pt.x.toFixed(1));
      c.dot.setAttribute("cy", pt.y.toFixed(1));
      c.dot.removeAttribute("visibility");
      const b = c.b;
      if (!b) return;
      const a = p.getPointAtLength(Math.max(0, d - 3)), z = p.getPointAtLength(Math.min(L, d + 3)), sg = tr.rev ? -1 : 1;
      let vx = (z.x - a.x) * sg, vy = (z.y - a.y) * sg;
      if (Math.abs(vx) + Math.abs(vy) < 0.01) { vx = b._vx || sg; vy = 0; }
      b._vx = vx;
      const aim = Math.max(-24, Math.min(24, (Math.atan2(vy, Math.abs(vx)) * 180) / Math.PI)), flip = vx < 0;
      b._a = b._a === undefined || b._flip !== flip ? aim : b._a + (aim - b._a) * 0.2;
      b._flip = flip;
      b.removeAttribute("visibility");
      b.setAttribute("transform", `translate(${pt.x.toFixed(1)} ${pt.y.toFixed(1)}) scale(${flip ? -1 : 1} 1) rotate(${b._a.toFixed(1)})`);
    }
    const show = (s) => { cap.textContent = s; again(cap, "in"); };
    // the caption keeps the height of the longest it can say at this width,
    // so what is under it holds still while it plays
    let fitW = -1;
    function fit() {
      const w = cap.offsetWidth;
      if (!w || w === fitW) return;
      fitW = w;
      const z = cap.cloneNode();
      z.removeAttribute("aria-live");
      z.style.cssText = `position:absolute;visibility:hidden;left:0;top:0;min-height:0;width:${w}px`;
      S.append(z);
      let h = 0;
      for (const s of said) { z.textContent = s; h = Math.max(h, z.offsetHeight); }
      z.remove();
      cap.style.minHeight = Math.ceil(h) + "px";
    }
    const lit = (r) => { for (const x of rows) { x.classList.toggle("on", x === r); x.wire.classList.toggle("live", x === r); } wSrc.classList.toggle("live", !!r); };
    const tag = (r, s) => { r.querySelector(".tag").textContent = s; r.classList.add("tagged"); setTimeout(() => r.classList.remove("tagged"), 1600); };
    async function home(c, r) {
      off(c);
      again(r, "land");
      await wait(450);
      const d = carrier(c.dot);
      d.dot.classList.add("back");
      d.dot.setAttribute("r", 4);
      await fly(d, r.wire, true, 380);
      await fly(d, wSrc, true, 340);
      off(d);
      d.dot.remove();
    }
    async function trip(r, at) {
      const c = carrier();
      again(src, "tick");
      await fly(c, wSrc, false, 420);
      again(hub, "tick");
      if (at) await at();
      lit(r);
      await fly(c, r.wire, false, 460);
      await home(c, r);
    }
    const who0 = who.textContent, pill0 = pill.textContent;
    const last = rows.findIndex((r) => r.dataset.k === "always");
    async function turn(i) {
      const r = rows[i], k = r.dataset.k, n = i + 1;
      who.textContent = who0;
      pill.textContent = pill0;
      lit(null);
      show(say.newTurn(r.turn));
      await wait(900);
      await trip(r, async () => {
        if (k === "intent" && cls) { pill.textContent = t("Classifying…"); await wait(900); }
        for (let j = 0; j < i && !still(); j++) { rows[j].classList.add("scan"); await wait(110); rows[j].classList.remove("scan"); }
        pill.textContent = k === "rest" ? r.m : say.rule(n);
        tag(r, k === "rest" ? r.m : "✓ " + say.rule(n));
        show(k === "rest" ? say.rest : r.miss ? say.missing(n, r.m) : say.matched(n, r.m));
      });
      if (k !== "rest" && stays) {
        await wait(1100);
        who.textContent = t("Tool result");
        pill.textContent = t("Same turn");
        show(say.stay(r.m));
        await trip(r);
      }
      await wait(1900);
    }
    async function byRules() {
      show(say.intro);
      await wait(2600);
      for (let i = 0; !gone;) {
        if (cue >= 0) { i = cue; cue = -1; }
        await turn(i);
        i = last >= 0 && i >= last ? 0 : (i + 1) % rows.length;
      }
    }
    // no rules: requests spread as the routing does
    const n = rows.length, U = [0.5, 0.2, 0.35, 0.1, 0.42], left = rows.map((_, j) => 1 - j * 0.15), used = rows.map((_, j) => U[j % U.length]);
    const down = rows.map(() => 0), hits = rows.map(() => 0), cw = rows.map(() => 0);
    const bars = sim && ["", "drain", "pace", "pace-drain", "usage"].includes(mode);
    S.classList.toggle("bars", bars);
    const bar = (j) => { const b = rows[j].querySelector(".bar > i"); if (b) b.style.transform = `scaleX(${Math.max(0, Math.min(1, mode === "usage" ? used[j] : left[j])).toFixed(3)})`; };
    const st = (j, s) => { rows[j].querySelector("em").textContent = s || ""; };
    const most = (a) => { let x = -1; a.forEach((v, j) => { if (!down[j] && (x < 0 || v > a[x])) x = j; }); return x < 0 ? 0 : x; };
    let k = 0;
    function target() {
      if (mode === "rotate") { for (let j = 0; j < n; j++) { const x = (k + j) % n; if (!down[x]) return x; } return k % n; }
      if (mode === "usage") return most(used.map((u) => -u));
      if (mode === "weight") { const tot = rows.reduce((a, r) => a + r.w, 0); rows.forEach((r, j) => { cw[j] += r.w; }); const x = most(cw); cw[x] -= tot; return x; }
      if (mode === "manual") return Math.max(0, rows.findIndex((r) => r.pick));
      if (mode === "pace") return most(left);
      const lim = mode === "drain" || mode === "pace-drain" ? 0.05 : mode ? -1 : 0.3;
      const x = left.findIndex((v, j) => !down[j] && v > lim);
      return x < 0 ? most(left) : x;
    }
    async function req() {
      k++;
      down.forEach((d, j) => { if (d && !--down[j]) { rows[j].classList.remove("rest"); rows[j].wire.classList.remove("rest"); st(j, ""); } });
      if (bars && mode !== "usage" && Math.max(...left) < 0.2) left.forEach((_, j) => { left[j] = 1 - j * 0.15; bar(j); st(j, ""); });
      if (mode === "usage" && Math.min(...used) > 0.85) used.forEach((_, j) => { used[j] = U[j % U.length]; bar(j); });
      let x = target();
      const c = carrier();
      who.textContent = say.req(k);
      again(src, "tick");
      await fly(c, wSrc, false, 380);
      again(hub, "tick");
      for (let tries = 0; tries < n; tries++) {
        const r = rows[x];
        lit(r);
        if (!tries) show(say.goes(k, r.m));
        await fly(c, r.wire, false, 420);
        if (mode === "order" && n > 1 && ++hits[x] % 3 === 0) {
          again(r, "hit");
          tag(r, t("429 · rate limited"));
          down[x] = 3;
          r.classList.add("rest");
          r.wire.classList.add("rest");
          st(x, t("rate limited"));
          show(say.limitedCap(r.m));
          c.dot.classList.add("back");
          await fly(c, r.wire, true, 320);
          c.dot.classList.remove("back");
          lit(null);
          await wait(700);
          x = target();
          continue;
        }
        if (mode === "usage") used[x] += 0.14;
        else left[x] = Math.max(0, left[x] - 0.16);
        bar(x);
        if (left[x] <= 0.05 && (mode === "drain" || mode === "pace-drain")) { st(x, t("used up")); show(say.usedUpCap(r.m)); }
        await home(c, r);
        return;
      }
    }
    async function bySpread() {
      show(say.intro);
      await wait(2200);
      while (!gone) { await req(); await wait(still() ? 900 : 600); }
    }
    rows.forEach((_, j) => bar(j));
    function step() {
      const now = trips;
      trips = [];
      for (const tr of now) {
        const e = tr.dur ? Math.min(1, (clock - tr.t0) / tr.dur) : 1;
        if (tr.c) pose(tr, e < 0.5 ? 2 * e * e : 1 - Math.pow(-2 * e + 2, 2) / 2);
        if (e >= 1) tr.res(); else trips.push(tr);
      }
    }
    // let go: the page drew another group, or none
    const io = new IntersectionObserver((es) => { seen = es.some((e) => e.isIntersecting); });
    io.observe(stage);
    const ro = new ResizeObserver(() => {
      const w = S.clientWidth;
      if (!w) return;
      // set on the next frame, as byWidth does
      requestAnimationFrame(() => { S.classList.toggle("narrow", w <= 560); layout(); fit(); });
    });
    ro.observe(S);
    let prev = 0;
    function frame(now) {
      if (S.isConnected) was = true;
      else if (was) { gone = true; S.dataset.gone = "1"; io.disconnect(); ro.disconnect(); return; }
      const dt = Math.min(now - (prev || now), 50);
      prev = now;
      if (seen && !document.hidden) { clock += dt; step(); }
      requestAnimationFrame(frame);
    }
    document.fonts?.ready.then(() => { fitW = -1; fit(); });
    (sim ? bySpread : byRules)();
    requestAnimationFrame(frame);
    return S;
  }
  function galDetail(c) {
    const back = el("button", "text rt-gal-back");
    back.type = "button";
    back.append("‹ ", el("span", "", t("Group gallery")));
    back.onclick = closeShared;
    // the mouse's Back takes it, and Forward opens it again (backforward.js)
    back.dataset.back = "";
    back.forward = () => () => openShared(c);
    const top = el("div", "rt-gal-dhead");
    top.append(back);
    const card = el("div", "list rt-gal-detail");
    const hd = el("div", "hd");
    hd.append(el("h2", "", c.title), likeButton(c));
    card.append(hd);
    const who = [];
    if (c.author) who.push(t("by {name}", { name: c.author }));
    if (c.updated) who.push(t("Updated {when}", { when: ago(c.updated) }));
    if (who.length) card.append(el("div", "by", who.join(" · ")));
    if (c.description) card.append(el("div", "about", c.description));
    card.append(galFacts(c));
    // how it routes, and its rules, which aren't brought along
    const how = el("dl", "rt-gal-how");
    const route = GROUP_ROUTE_OPTS.find(([id]) => id === (c.routing || ""));
    how.append(el("dt", "", t("Routing")), el("dd", "", t(route ? route[1] : c.routing)));
    // its rules counted; once the group is read, each is played below
    // (ApocalypseYun on X: seen only on its page before)
    if (c.rules) how.append(el("dt", "", t("Rules")), el("dd", "", t(c.rules === 1 ? "1 rule" : "{n} rules", { n: c.rules })));
    const plan = galPlan?.members ? galPlan : null;
    // the model that tells a turn's intent, as importing makes it here,
    // picked again before Import takes it along
    if (plan?.asks) {
      const dd = el("dd");
      dd.append(classifierRow(plan, (v) => { galUse = { ...galUse, classifier: v }; askShared(c); }));
      how.append(el("dt", "", classifierSays(galGroup)), dd);
    }
    card.append(how);
    const flow = plan && galGroup ? galFlow(c, galGroup, plan) : null;
    const waitingFlow = !galPlan && !!(c.rules || (c.members?.length || 0) >= 2);
    if (flow) card.append(flow);
    else if (waitingFlow) {
      const sk = el("div", "rt-gal-skflow");
      sk.setAttribute("role", "status");
      sk.setAttribute("aria-busy", "true");
      sk.setAttribute("aria-label", t("Loading…"));
      const stage = el("div", "rt-gal-skflow-stage");
      const rows = el("div", "rt-gal-skflow-rows");
      const nRows = Math.max(2, Math.min(c.rules ? c.rules + 1 : (c.members?.length || 3), FLOW_SIM));
      for (let i = 0; i < nRows; i++) rows.append(el("span", "skeleton rt-gal-skflow-row"));
      stage.append(el("span", "skeleton rt-gal-skflow-node"), el("span", "skeleton rt-gal-skflow-node"), rows);
      sk.append(stage, el("span", "skeleton rt-gal-skflow-cap"));
      card.append(sk);
    }
    // its models, each as it would be here once the plan is in; under the
    // stage, which shows them, folded
    const list = el("div", "rt-gimp-list rt-gal-models");
    for (const m of plan ? plan.members : (c.members || []).map((shared) => ({ shared, wait: true }))) {
      const row = el("div", "rt-gimp-m" + (m.wait ? " wait" : m.here ? "" : " out"));
      row.append(el("i", "dot"), el("code", "from", m.shared));
      if (!m.wait) row.append(el("span", "to-arrow", "→"), el("span", "to" + (m.here ? "" : " none"), m.here ? memberLabel(planGroup, m.here) : t("Not in your magpie")));
      if (!m.wait && m.near && m.here === m.near) row.append(el("span", "note", t("picked by magpie")));
      list.append(row);
    }
    if (flow || waitingFlow) {
      const fold = el("button", "rt-gal-sub");
      fold.type = "button";
      fold.append(t("Models"), svg("m6.8 5.5 2.5 2.5-2.5 2.5", 12, 1.8));
      fold.setAttribute("aria-expanded", String(galModels));
      list.hidden = !galModels;
      fold.onclick = () => { galModels = !galModels; fold.setAttribute("aria-expanded", String(galModels)); list.hidden = !galModels; };
      card.append(fold, list);
    } else card.append(el("div", "rt-gal-sub", t("Models")), list);
    if (galPlan?.err) card.append(el("div", "note", t(galPlan.err)));
    const acts = el("div", "acts");
    const go = el("button", "text primary rt-gal-import", t("Import"));
    go.type = "button";
    go.disabled = !!plan?.empty;
    go.onclick = async () => {
      jumpFrom("groups");
      if (await window.show("groups")) openImport({ source: c.id, into: c.imported || "", gallery: true, use: galUse });
    };
    acts.append(go);
    if (c.url) {
      const page = el("a", "text rt-gal-page", t("Its page"));
      page.href = c.url;
      page.onclick = (e) => { e.preventDefault(); api("open", { url: c.url }).catch(() => {}); };
      acts.append(page);
    }
    card.append(acts);
    if (plan?.empty) card.append(el("div", "rt-gimport-missing", t("None of its models is in your magpie: add a provider that serves one first")));
    return [top, card];
  }
  // Escape on an open group goes back to the list, and on the list to
  // the groups, as long as the search isn't taking it
  document.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || !galView() || galView().hidden || e.defaultPrevented || e.repeat) return;
    if (!$("#modal").hidden || agentMenu) return;
    if (!galShown && e.target.closest?.("input, textarea, [contenteditable]")) return;
    e.preventDefault();
    galShown ? closeShared() : galUp.click();
  });
  // the window opened on it: shown before this script ran
  if (galView() && !galView().hidden) window.routingGalleryOpen();
  // askUpdates: once a page load, which groups imported from usemagpie.ai
  // have a newer version there (groupshare.Updates, kept an hour)
  let gUpdates = null, gUpdatesAsked = false;
  async function askUpdates() {
    if (gUpdatesAsked || !groups || !Object.keys(groups.from || {}).length) return;
    gUpdatesAsked = true;
    try { gUpdates = (await api("groups/updates", {})).updates || {}; } catch { return; }
    if (Object.keys(gUpdates).length) renderGroups();
  }
  // updateLine: under a group imported from usemagpie.ai whose author
  // shared a newer version: Review previews it over this group, Not now
  // leaves this version be
  function updateLine(g, up) {
    const line = el("div", "mem rt-gupdate");
    // the dot rides in the words, so a line they wrap onto never starts bare
    const says = el("span");
    says.append(el("i", "dot"), t("Its author shared a newer version"));
    line.append(says);
    const review = el("button", "text rt-gupdate-review", t("Review"));
    review.type = "button";
    review.onclick = (e) => { e.stopPropagation(); openImport({ source: up.id, into: g.id }); };
    const later = el("button", "text rt-gupdate-later", t("Not now"));
    later.type = "button";
    later.onclick = async (e) => {
      e.stopPropagation();
      later.disabled = true;
      try {
        groups = groupsFrom(await api("groups/passover", { id: g.id, version: up.version }));
        delete gUpdates[g.id];
        renderGroups();
      } catch (err) { later.disabled = false; status(err.message, "err"); }
    };
    const acts = el("span", "acts");
    acts.append(review, later);
    line.append(acts);
    return line;
  }
  // a template's name and what it does, in the user's language
  // (provider.TemplateNames)
  const TPL = {
    smart: ["Hard to strong, easy to cheap", "A hard task goes to the strongest model, an easy one and compaction to a cheap one"],
    thrifty: ["Cheap first", "A cheap model first; the strongest for high reasoning, or when the cheap ones fail"],
    steady: ["Never stuck", "The strongest model of each provider, each behind the other: one down doesn't stop the agent"],
    plan: ["Plan first", "Subscriptions and token plans first, pay-as-you-go keys only after them"],
    fast: ["Fastest first", "Whichever provider has answered fastest lately goes first"],
    even: ["Spread evenly", "The strongest model, taken in turn over every provider and account that serves it"],
  };
  const tplName = (tp) => t(TPL[tp.kind]?.[0] || tp.group.name);
  // what a template that can't be made is missing (provider.Need*)
  const tplNeed = (tp) => tp.need === "providers" ? t("Needs models from two providers: {name} is the only one", { name: tp.of })
    : tp.need === "cheap" ? t("Needs a model cheap beside {name}", { name: tp.of })
    : tp.need === "plan" ? t("Needs a subscription or token plan")
    : tp.need ? t("Add a provider first") : "";
  const tplMembers = (tp) => tp.group.members.map((id) => memberName(id)).join(" → ");
  async function addTemplate(tp) {
    if (groupDirty() && !(await confirmDiscard())) return;
    const name = tplName(tp);
    groupAction("template", { kind: tp.kind, name }, t("Added {name}", { name }));
  }
  // editTemplate: the template in the editor, filled in, to change before
  // it is saved, brought into view: the groups can sit well below the
  // click that asked for it. Its top, name first: the editor is taller
  // than the window, and centred it opens halfway down the form
  async function editTemplate(tp, ev) {
    if (groupDirty() && !(await confirmDiscard())) return;
    const g = tp.group;
    gSel = null;
    gEdit = { id: "", draft: { name: tplName(tp), slug: g.id, members: [...g.members], match: [], matched: [], fast: [], ultra: [], off: [], routing: g.routing || "", affinity: "", rules: (g.rules || []).map((r) => ({ ...r, ...(r.more?.length ? { more: [...r.more] } : {}), intent: r.intent || "", agents: [...(r.agents || [])], folders: [], exceptFolders: [], where: (r.where || []).map((c) => ({ ...c })), time: null })), classifier: g.classifier || "", classifierMore: [...(g.classifierMore || [])], effort: "", levels: [], template: tp.kind } };
    renderGroups();
    const ed = gList.querySelector(".rt-gedit");
    if (ed && window.scrollOnPurpose?.(ev)) ed.scrollIntoView({ block: "start", behavior: "smooth" });
    ed?.querySelector("input")?.focus({ preventScroll: true });
  }
  function templateCards(tpls) {
    const box = el("div", "rt-gtpl");
    box.append(el("div", "rt-gtpl-head", t("Start from a template: made of your own models, added in a click")));
    const cards = el("div", "rt-gtpl-cards");
    for (const tp of tpls) {
      const c = el("div", "rt-gtpl-card" + (tp.need ? " off" : ""));
      c.dataset.kind = tp.kind;
      const hd = el("div", "hd");
      hd.append(el("b", "", tplName(tp)));
      if (!tp.need) hd.append(stackIcon([...new Set(tp.group.members.map((id) => modelOf(id)?.icon).filter(Boolean))]));
      c.append(hd, el("div", "desc", t(TPL[tp.kind]?.[1] || "")));
      if (tp.need) c.append(el("div", "mem why", tplNeed(tp)));
      else {
        const mem = el("div", "mem", tplMembers(tp));
        mem.title = tp.group.members.map((id) => memberLabel(tp.group, id)).join("\n");
        const acts = el("div", "acts");
        const add = el("button", "text primary rt-gtpl-add", t("Add"));
        add.type = "button";
        add.onclick = () => addTemplate(tp);
        const edit = el("button", "text rt-gtpl-edit", t("Edit first"));
        edit.type = "button";
        edit.onclick = (e) => editTemplate(tp, e);
        acts.append(add, edit);
        c.append(mem, acts);
      }
      cards.append(c);
    }
    box.append(cards);
    return box;
  }
  // templateButton: the templates as a menu by New group, once the user
  // has groups of their own. A pick opens the template filled in, in the
  // editor and in view, rather than adding a group out of sight (owner,
  // 10-14: a group added somewhere below left the user lost)
  function templateButton(tpls) {
    const b = el("button", "text rt-gtplbtn");
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.append(el("span", "", t("Templates")), svg(CHEV, 11, 1.6));
    b.onclick = (e) => {
      e.stopPropagation();
      const again = agentMenu?.anchor === b;
      closeAgentMenu();
      if (again) return;
      openRowMenu(b, tpls.map((tp) => tp.need
        ? { name: tplName(tp), icon: PLUS, off: true, why: tplNeed(tp), run: () => {} }
        : { name: tplName(tp), icon: PLUS, tip: t(TPL[tp.kind]?.[1] || "") + "\n" + tplMembers(tp), run: (e) => editTemplate(tp, e) }));
    };
    return b;
  }
  // selectBar: over the groups while picking: all or none, how many are
  // picked, Remove them after confirmation, and Done
  function selectBar(shown) {
    const bar = el("div", "rt-gsel");
    const all = el("input");
    all.type = "checkbox";
    all.setAttribute("aria-label", t("Select every group"));
    const n = el("span", "note");
    const rm = el("button", "text danger rt-gremove");
    rm.type = "button";
    const done = el("button", "text", t("Done"));
    done.type = "button";
    done.onclick = () => { gSel = null; renderGroups(); };
    const sync = () => {
      const k = gSel.size;
      all.checked = k > 0 && k === shown.length;
      all.indeterminate = k > 0 && k < shown.length;
      n.textContent = k ? t("{n} selected", { n: k }) : t("Pick the groups to remove");
      rm.disabled = !k;
      rm.textContent = t("Remove");
      for (const r of gList.querySelectorAll(".rt-gpick")) {
        const on = gSel.has(r.dataset.id);
        r.classList.toggle("on", on);
        r.querySelector("input").checked = on;
      }
    };
    bar.sync = sync;
    all.onchange = () => { gSel = new Set(all.checked ? shown.map((g) => g.id) : []); sync(); };
    rm.onclick = async () => {
      if (!gSel.size) return;
      const ids = shown.map((g) => g.id).filter((id) => gSel.has(id));
      if (!await confirmRemoval(shown.filter((g) => ids.includes(g.id)).map((g) => g.name).join(t(", ")), "These routing groups will no longer be available to agents.")) return;
      rm.disabled = true;
      try {
        groups = groupsFrom(await api("groups/delete", { ids }));
        gSel = null;
        renderGroups();
        status(ids.length === 1 ? t("{name} removed", { name: ids[0] }) : t("{n} groups removed", { n: ids.length }), "ok");
        load(); // the gateway's model list, the agents' pickers
      } catch (e) {
        sync();
        status(e.message, "err");
      }
    };
    bar.append(all, n, el("span", "grow"), rm, done);
    queueMicrotask(sync);
    return bar;
  }
  // pickedRow: a group while picking: its box, logos and name; a click
  // anywhere on it picks it or lets it go
  function pickedRow(g) {
    const row = el("label", "rt-group rt-gpick" + groupLook(g));
    row.dataset.id = g.id;
    const cb = el("input");
    cb.type = "checkbox";
    cb.checked = gSel.has(g.id);
    cb.setAttribute("aria-label", g.name);
    cb.onchange = () => {
      cb.checked ? gSel.add(g.id) : gSel.delete(g.id);
      gList.querySelector(".rt-gsel")?.sync();
    };
    const ics = el("span", "ics");
    ics.append(stackIcon(groupIcons(g)));
    const main = el("div", "main"), nm = el("div", "nm");
    nm.append(el("b", "", g.name), el("code", "mdl", g.ref || "group/" + g.id));
    if (g.auto) { if (!foundApart()) nm.append(el("small", "auto", t("found by magpie"))); }
    else if (g.template) nm.append(pickedTag());
    main.append(nm, memberLine(g, shownMembers(g)));
    row.append(cb, ics, main);
    const said = stateTag(g);
    if (said) {
      const tags = el("span", "tags");
      tags.append(said);
      row.append(tags);
    }
    return row;
  }
  // drawFound: the switch for the groups magpie finds on its own — a
  // model two or more providers serve, as auto-<model> — all at once.
  // Off, none is listed or served: the groups the user made or changed
  // stay, and an agent set to a found one is moved to its model from one
  // provider (agent.Reseat), as a request still naming one goes there.
  function drawFound() {
    const on = groups.found !== false;
    const s = el("button", "lib-switch" + (on ? " on" : ""));
    s.type = "button";
    s.setAttribute("role", "switch");
    s.setAttribute("aria-checked", String(on));
    s.setAttribute("aria-label", t("Find groups on their own"));
    s.append(el("i"));
    s.onclick = (e) => { e.stopPropagation(); setFound(!on, s); };
    const txt = el("div", "txt");
    txt.append(el("b", "", t("Find groups on their own")), el("small", "expl", on
      ? t("A model two or more of your providers serve becomes a group of them (auto/…). Switch it off to list and serve only the groups you made or changed.")
      : t("Off: only the groups you made or changed are listed and served. An agent set to a found group is moved to its model from one provider, and a request still naming one goes there too.")));
    if (on) txt.append(skipPick());
    gFound.replaceChildren(txt, s);
  }
  // drawOne: the switch under Advanced for a group of a model one provider
  // alone serves (provider.SetAutoGroupsOfOne): on, auto/<model> is there
  // before a second provider lists the model and stays when one goes
  // (#5799). Off by default; the groups the user made or changed stay as
  // they are either way. Open at first when it is on.
  function drawOne() {
    const on = groups.ofOne === true;
    gMore.hidden = groups.found === false;
    if (!gMore.dataset.drawn) {
      gMore.dataset.drawn = "1";
      gMore.open = on;
    }
    const s = el("button", "lib-switch" + (on ? " on" : ""));
    s.type = "button";
    s.setAttribute("role", "switch");
    s.setAttribute("aria-checked", String(on));
    s.setAttribute("aria-label", t("Groups of one provider"));
    s.append(el("i"));
    s.onclick = (e) => { e.stopPropagation(); setOne(!on, s); };
    const txt = el("div", "txt");
    txt.append(el("b", "", t("Groups of one provider")), el("small", "expl", t("A model only one of your providers serves becomes a group too (auto/…), so agents keep that name when a second provider comes or one goes.")));
    gOne.replaceChildren(txt, s);
  }
  async function setOne(on, s) {
    if (groupDirty() && !(await confirmDiscard())) return;
    s.classList.toggle("on", on);
    s.setAttribute("aria-checked", String(on));
    try {
      groups = groupsFrom(await api("groups/ofone", { on }));
      gEdit = null;
      renderGroups();
      saidMoved(t("Found groups changed"), groups.moved);
      load(); // the gateway's model list, the agents' pickers
    } catch (e) {
      s.classList.toggle("on", !on);
      s.setAttribute("aria-checked", String(!on));
      status(e.message, "err");
    }
  }
  // skipPick: the providers kept out of found groups (chenxiang0010 on
  // Discord), picked in the provider field and saved as its list closes:
  // their models join none, and the groups the user made or changed keep
  // them (provider.SetAutoGroupSkip). The field stays across draws, so
  // what is typed in it does too.
  let skipBox;
  function skipPick() {
    const row = el("label", "rt-skip");
    skipBox ||= el("div", "rt-skip-pick");
    provCombo("provField", skipBox, {
      items: (Array.isArray(groups.skippable) ? groups.skippable : []).filter((p) => p && typeof p.id === "string"),
      value: Array.isArray(groups.skip) ? groups.skip : [],
      label: "Leave out of found groups", placeholder: "Leave out a provider…", pick: setSkip,
    });
    const say = el("span", "", t("Leave out of found groups"));
    say.dataset.tt = "Their models join no found group; the groups you made or changed keep them";
    row.append(say, skipBox);
    return row;
  }
  async function setSkip(ids) {
    if (groupDirty() && !(await confirmDiscard())) return drawFound();
    try {
      groups = groupsFrom(await api("groups/skip", { skip: ids }));
      gEdit = null;
      renderGroups();
      saidMoved(t("Found groups changed"), groups.moved);
      load(); // the gateway's model list, the agents' pickers
    } catch (e) {
      status(e.message, "err");
      drawFound();
    }
  }
  function drawNames() {
    const txt = el("div", "txt");
    txt.append(el("b", "", t("Names in agents’ lists")), el("small", "expl", t("Whether “· routing group” follows a group’s name in the agents’ lists: one setting for every group, and for the provider after each model’s name, as on Settings.")));
    // an agent the setting can't reach is named, not left to seem broken
    txt.append(noNamesLine("small", ""));
    // an open editor says what its group will be called: drawn again with it
    gNames.replaceChildren(txt, suffixSegs(() => renderGroups()));
  }
  // drawDefaults: the default for every group that sets none of its own,
  // saved at once as it is picked (settings' groupSink, groupFirstToken,
  // groupPatience)
  function drawDefaults() {
    const def = groupDefaults();
    // say(v): what option v does, the picked one's in the line; the
    // card on the row says the one pointed at (coldin04 on X)
    const row = (box, label, say, opts, cur, key) => {
      const txt = el("div", "txt");
      txt.append(el("b", "", t(label)), el("small", "expl", say(cur)));
      // a value set elsewhere (magpie settings set) that no option names
      if (!opts.some(([v]) => v === cur)) opts = [...opts, [cur, key === "firstToken" ? firstWord(cur) : patienceWord(cur)]];
      const pick = segs(opts.map(([v, n]) => [v, t(n)]), cur, (v) => setDefaults({ ...def, [key]: v }));
      pick.setAttribute("aria-label", t(label));
      segsSay(pick, opts.map(([v]) => say(v)));
      box.replaceChildren(txt, pick);
    };
    row(gDefs[0], "Rate limited", (v) => t(SINK_HINT[v ? "sink" : ""]), SINK_OPTS, def.sink ? "sink" : "", "sink");
    row(gDefs[1], "Slow to start", (v) => v > 0
      ? t("A member that hasn't begun answering after {n} — no text, reasoning or tool call yet — is let go and the next one asked, before any of it reaches the agent. Let go once, it doesn't rest; let go twice in a row, its model rests on that account, a minute and longer each time, until it answers again. The last one left is asked again once, on a new connection, then waited for. Only for streamed requests.", { n: took(v * 1000) })
      : t("Every member is waited for, however long it takes to begin answering."), FIRST_OPTS, def.firstToken, "firstToken");
    row(gDefs[2], "Every member busy", (v) => v < 0
      ? t("When every member has failed, the agent gets the last one's error at once.")
      : t("When every member has failed with an error that may pass — overloaded, unavailable, rate limited for a moment — and nothing of the reply has reached the agent, each is asked again after a pause, longer each time and never shorter than the vendor asks, for up to {n} more. A streaming agent is kept waiting meanwhile.", { n: patienceWord(v) }),
      PATIENCE_OPTS, def.patience === 60 ? 0 : def.patience, "patience");
  }
  async function setDefaults(d) {
    try {
      const next = groupsFrom(await api("groups/defaults", { sink: d.sink === true || d.sink === "sink", firstToken: d.firstToken, patience: d.patience }));
      groups.defaults = next.defaults;
      drawDefaults();
      // an open editor's Default rows say the value they follow
      if (gEdit) renderGroups();
    } catch (e) {
      status(e.message, "err");
      drawDefaults();
    }
  }
  async function setFound(on, s) {
    if (groupDirty() && !(await confirmDiscard())) return;
    s.classList.toggle("on", on);
    s.setAttribute("aria-checked", String(on));
    try {
      groups = groupsFrom(await api("groups/found", { on }));
      gEdit = null;
      renderGroups();
      saidMoved(on ? t("Found groups are on") : t("Found groups are off: only yours are listed and served"), groups.moved);
      load(); // the gateway's model list, the agents' pickers
    } catch (e) {
      s.classList.toggle("on", !on);
      s.setAttribute("aria-checked", String(!on));
      status(e.message, "err");
    }
  }
  // billTag: the group's members' billing summed up, quiet, each member's
  // on hover; null while one of them is unknown or a group
  function billTag(g) {
    const kinds = new Set(), lines = [];
    for (const id of shownMembers(g)) {
      if (g.off?.includes(id)) continue;
      const kind = g.memberInfo?.find((x) => x.id === id)?.billing;
      if (!kind) return null;
      for (const k of kind === "mixed" ? ["plan", "payg"] : [kind]) kinds.add(k);
      lines.push(`${memberLabel(g, id)}: ${billingWord(kind)}`);
    }
    if (!kinds.size) return null;
    const k = el("span", "tag bill", billingWord(kinds.size > 1 ? "mixed" : [...kinds][0]));
    k.title = lines.join("\n");
    return k;
  }
  // pickedTag: a group added from a template whose models magpie picks
  // from the user's own and keeps picking as they change
  // (provider.Group.Template; AlanWang1027713 on X), until the user picks
  // one themselves
  function pickedTag() {
    const k = el("small", "auto", t("picked by magpie"));
    k.title = t("picked by magpie from your models as they change — changing a pick makes it yours");
    return k;
  }
  // groupLook: how a group's row says it is switched off or has no member
  // ready, the same on its card and while picking (Jiabubu on Discord:
  // picking, both were the same grey), its tag saying which
  const groupLook = (g) => (g.ready ? "" : " off") + (g.disabled ? " disabled" : "");
  function stateTag(g) {
    if (g.disabled) return el("span", "tag idle", t("switched off"));
    if (!g.ready) return el("span", "tag bad", t("no member ready"));
    return null;
  }
  function groupRow(g) {
    const row = el("div", "rt-group" + groupLook(g));
    row.dataset.id = row.dataset.gslot = g.id;
    const ics = groupHandle(g, row);
    const main = el("div", "main");
    const nm = el("div", "nm");
    nm.append(el("b", "", g.name));
    if (!g.auto && g.first) nm.append(firstMark(g));
    if (g.pinned && !g.auto) nm.append(pinMark());
    nm.append(el("code", "mdl", g.ref || "group/" + g.id));
    // under the Found by magpie line, the line says it
    if (g.auto) { if (!foundApart()) nm.append(el("small", "auto", t("found by magpie"))); }
    else if (g.template) nm.append(pickedTag());
    main.append(nm);
    // the user's own word on it (ConatusMoon2222 on X), one quiet line,
    // only when there is one; the whole of it on hover
    if (g.note) {
      const note = el("div", "rt-gnote", g.note);
      note.title = g.note;
      main.append(note);
    }
    const up = gUpdates?.[g.id];
    if (up) main.append(updateLine(g, up));
    const manual = g.routing === "manual";
    const bars = g.decides ? [] : groupQuota(g);
    const mem = manual ? pickRow(g) : memberLine(g, shownMembers(g), true, true);
    main.append(mem);
    // with the plans shown, the members a bar of their provider's already
    // stands for are not said again (chen on Discord): the line lists the
    // rest (planRest), and none when every member has its bar; with the
    // plans hidden (rt-noplans) the whole line, as ever
    const rest = !manual && planRest(g, bars);
    if (rest) {
      mem.classList.add("rt-gall");
      if (rest.length) { const line = memberLine(g, rest, true, true); line.classList.add("rt-grest"); main.append(line); }
    }
    main.append(...bars);
    const tokens = !g.decides && tokenLine(g);
    if (tokens) main.append(tokens);
    const saved = !g.decides && savingLine(g);
    if (saved) main.append(saved);
    const corrected = !g.decides && correctionLine(g);
    if (corrected) main.append(corrected);
    const moved = !g.decides && moveLine(g);
    if (moved) main.append(moved);
    const waited = decidingLine(g);
    if (waited) main.append(waited);
    for (const p of g.patterns || []) {
      const line = el("div", "mem pat" + (p.models ? "" : " none"));
      line.append(el("code", "", p.pattern), document.createTextNode(" · " + patternWords(p.models)));
      line.title = p.models ? t("Every model this pattern matches is in the group, as providers list them") : t("No model magpie serves matches this pattern now");
      main.append(line);
    }
    // its classifier couldn't say the last time it was asked (#1929,
    // versun): said here, not only in each request's details, since its
    // rules with an intent match nothing until it answers
    const cf = g.classifierFailed;
    if (cf && typeof cf.error === "string" && cf.error) {
      const line = el("div", "mem clsfail");
      line.append(el("i", "dot"), el("span", "", t("Classifier failed {when}: {error}", { when: ago(cf.at), error: cf.error })));
      line.title = t("{by} couldn't say which intent or effort a turn is the last time it was asked: {error}. Until it answers, no rule with an intent matches and turns reason as the agent asked. Each request's details say what it was asked.", { by: clsOf(g).join(", ") || t("the classifier"), error: cf.error });
      main.append(line);
    }
    const m = withJS(GROUP_ROUTE_OPTS, g.routing).find(([id]) => id === (g.routing || "")) || ROUTE_OPTS[0];
    const tags = el("span", "tags");
    tags.append(routeTag(g, m));
    if (g.affinity) tags.append(el("span", "tag", t(AFF_OPTS.find(([id]) => id === g.affinity)?.[1] || "")));
    if (g.sink && sinkable(g.routing || "")) {
      const k = el("span", "tag sink", t("Rate limited to the back"));
      k.title = t(SINK_HINT.sink);
      tags.append(k);
    }
    if (g.waitFull && !manual) {
      const k = el("span", "tag waitfull", t("Waits for a full member"));
      k.title = t("When a member's requests at once are all out, the request waits for it, within its queue size and queue wait. The next member is asked once those run out, or once the member fails or rests.");
      tags.append(k);
    }
    if (g.unlists) {
      const k = el("span", "tag unlists", t("Its models unlisted"));
      k.title = t(LIST_HINT.unlists);
      tags.append(k);
    }
    // on a plan, pay as you go or both, as its members' providers bill
    // (EV_John_Liu on X); said only when magpie knows of every one
    const bill = billTag(g);
    if (bill) tags.append(bill);
    if (g.firstToken > 0 && !manual) tags.append(el("span", "tag", t("Next after {n} without a first token", { n: took(g.firstToken * 1000) })));
    if (g.rules?.length) {
      const r = el("span", "tag" + (manual ? " idle" : ""), t(g.rules.length === 1 ? "1 rule" : "{n} rules", { n: g.rules.length }));
      r.title = (manual ? t("The rules wait while you pick the model by hand.") + "\n" : "") + g.rules.map((x, i) => `${i + 1}. ${ruleLine(x, (u) => memberLabel(g, u))}`).join("\n");
      tags.append(r);
    }
    const offs = manual ? [] : offIn(g);
    if (offs.length && shownMembers(g).length < g.members.length) {
      // switched off, every one; otherwise skipped, each with why on hover
      const k = el("span", "tag idle rt-goff", t(offs.every((i) => (i.offWhy || "off") === "off") ? "{n} switched off" : "{n} skipped", { n: offs.length }));
      k.title = offs.map(offWords).join("\n");
      tags.append(k);
    }
    const said = stateTag(g);
    if (said) tags.append(said);
    const edit = el("button", "text", t("Edit"));
    edit.onclick = (e) => { e.stopPropagation(); open(); };
    const open = () => openGroupEditor(g);
    // words dragged across on the card are being selected to copy
    // (jiabubu on Discord), not a click that opens the editor; a click
    // with something else selected still opens it
    let selAtDown = "";
    row.onpointerdown = () => { selAtDown = String(getSelection() || ""); };
    row.onclick = (e) => {
      // a provider's name opens the provider, not the group (memberLine)
      if (e.target.closest?.(".rt-open[data-to]")) return;
      const s = getSelection();
      if (s && !s.isCollapsed && row.contains(s.focusNode) && String(s) !== selAtDown) return;
      open();
    };
    row.oncontextmenu = (e) => { e.preventDefault(); groupMenu(ics, g, { x: e.clientX, y: e.clientY }); };
    row.append(ics, main, tags, edit);
    cardRows.set(row, g); // its lines put in place as their readings land (placeLines)
    // a group of the user's switches off as a whole, kept as it is (PAMI
    // on Discord); one magpie found is removed rather (provider.SwitchGroup)
    if (!g.auto) {
      const sw = el("button", "lib-switch rt-gon" + (g.disabled ? "" : " on"));
      sw.type = "button";
      sw.setAttribute("role", "switch");
      sw.setAttribute("aria-checked", String(!g.disabled));
      sw.setAttribute("aria-label", g.name);
      sw.title = g.disabled ? t("Off: agents aren't offered {name} and a request to it is turned away. Click to switch it on", { name: g.name })
        : t("On: agents may pick {name}. Click to switch it off and keep it as it is", { name: g.name });
      sw.append(el("i"));
      sw.onclick = async (e) => {
        e.stopPropagation(); // the card opens the editor; this switches
        const held = document.activeElement === sw;
        // listed where it is till the reader leaves the page (gStay)
        if (!gStay.has(g.id)) gStay.set(g.id, !!g.disabled);
        await groupAction("switch", { id: g.id, on: !!g.disabled }, t(g.disabled ? "{name} switched on" : "{name} switched off", { name: g.name }), { keepEdit: true });
        if (held) gList.querySelector(`.rt-group[data-id="${CSS.escape(g.id)}"] .rt-gon`)?.focus({ preventScroll: true });
      };
      row.append(sw);
    }
    return row;
  }
  // routeTag: a group's routing on its row, a button that opens the
  // routings the editor offers, the current one checked (MoChou, #3450).
  // Picking one saves the group as the editor's Save would with only its
  // routing changed: Manual keeps the pick it had, the gateway's first
  // member when it had none (provider.cleanGroup), as the editor does.
  function routeTag(g, m) {
    const cur = g.routing || "";
    const b = el("button", "tag rt-groute");
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    b.setAttribute("aria-label", t("Routing") + " · " + g.name + " · " + t(m[1]));
    b.title = t("How {name} routes: click to change it", { name: g.name });
    b.append(el("span", "", t(m[1])), svg(CHEV, 10, 1.8));
    b.onclick = (e) => {
      e.stopPropagation(); // the card opens the editor; this its routing
      if (b.classList.contains("open")) return closeProtoMenu();
      const opts = withJS(GROUP_ROUTE_OPTS, cur);
      openProtoMenu(b, opts.map(([id, n]) => ({ v: id, name: n, note: "", title: GROUP_HINT[id] ? t(GROUP_HINT[id]) : modeOf(id)[1] })), cur, async (v) => {
        closeProtoMenu();
        if (v === cur || (groupDirty() && !(await confirmDiscard()))) return b.focus({ preventScroll: true });
        const n = opts.find(([id]) => id === v)?.[1] || v;
        await groupAction("save", { ...savedOf(g), routing: v, sink: !!g.sink && sinkable(v) },
          t("{name}: {routing}", { name: g.name, routing: t(n) }));
        // the rows were drawn anew: the keyboard stays on this one's routing
        gList.querySelector(`.rt-group[data-id="${CSS.escape(g.id)}"] .rt-groute`)?.focus({ preventScroll: true });
      }, "Routing", "", "right");
    };
    return b;
  }
  // groupHandle is a group row's logos, which are also its handle, as an
  // agent row's logo is (#779): drag it to move the row, click it (or
  // right-click the row) for Move up and Move down, and Alt+↑/↓ moves it
  // from the keyboard. The grip that says so is drawn in the row's margin
  // only on hover (routing.css), as on the Agents page. The order is the
  // one /v1/models lists the groups in too, which agents' pickers show.
  let groupArranging = false, groupRenderPending = false, groupArrangeSeq = 0;
  // a drag let go: the groups drawn as they came in under it
  const arranged = () => {
    groupArranging = false;
    if (groupRenderPending) { groupRenderPending = false; renderGroups(); }
  };
  const shownGroups = () => groups.groups.filter((g) => !g.hidden).map((g) => g.id);
  function groupHandle(g, row) {
    const b = el("button", "ics ag-handle rt-ghandle");
    b.type = "button";
    b.setAttribute("aria-label", t("Arrange {agent}", { agent: g.name }));
    b.setAttribute("aria-haspopup", "menu");
    b.title = t("Drag to reorder — agents' model lists show the groups in this order · Alt+↑/↓ to move");
    b.append(stackIcon(groupIcons(g)));
    b.onkeydown = (e) => {
      if (!e.altKey || (e.key !== "ArrowUp" && e.key !== "ArrowDown")) return;
      e.preventDefault();
      e.stopPropagation();
      moveGroup(g.id, nextTo(g.id, e.key === "ArrowUp" ? -1 : 1), true);
    };
    // the card opens the editor; the handle its menu, but not for the
    // click that ends a drag
    b.onclick = (e) => { e.stopPropagation(); if (!b.dataset.dragged) groupMenu(b, g); delete b.dataset.dragged; };
    b.onpointerdown = (e) => {
      if (groupArranging) return;
      // an editor open in the list is no row to move past: the rows
      // dragged among are the cards, and where one is let go is named by
      // the card it lands on
      const band = listBand(g), rows = [...gList.children].filter((r) => r.classList.contains("rt-group") && bandOf(r.dataset.id) === band);
      groupArranging = dragRows(e, b, row, gList, rows, (to) => moveGroup(g.id, shownGroups().indexOf(rows[to].dataset.id)), closeAgentMenu, arranged);
    };
    return b;
  }
  function groupMenu(anchor, g, at) {
    const again = agentMenu?.anchor === anchor;
    closeAgentMenu();
    if (again) return;
    const up = nextTo(g.id, -1), down = nextTo(g.id, 1);
    openRowMenu(anchor, [
      { name: "Smart edit", icon: SPARK, tip: t("Say what to change and magpie drafts it from your models"), run: () => openSmart(g) },
      // each version kept, to compare and go back to
      { name: "History…", icon: HIST_ICON, tip: t("Each version of {name} saved, to compare and go back to", { name: g.name }), run: () => openHistory(g) },
      // a found group the user changed, magpie's again; their version
      // stays in its history (chen on Discord)
      ...g.refind ? [{ name: "Restore magpie's auto-discovered group", icon: "M3 8a5 5 0 1 0 1.5-3.6M3 2.5V5h2.5",
        run: async () => {
          if (!await confirmAction(t("Restore {name} to magpie's auto-discovered group?", { name: g.name }),
            t("Your changes are replaced by the group magpie finds now, which follows what it finds again. History keeps your version to go back to."), t("Restore"))) return;
          groupAction("refind", { id: g.id }, t("{name} is magpie's auto-discovered group again", { name: g.name }), { keepEdit: true });
        } }] : [],
      // held at the top of this list (an X user: the ones they change
      // were lost among the ones magpie found); a found one is magpie's
      // until changed, as Share says
      { name: g.pinned ? "Unpin" : "Pin to top", icon: PIN_ICON, sep: true, off: !!g.auto, why: g.auto ? t("Found by magpie: change it first to make it yours") : "",
        run: () => pinGroup(g, !g.pinned) },
      { name: "Move up", icon: MOVE_UP, key: ALT + "↑", off: up < 0, run: () => moveGroup(g.id, up, true) },
      { name: "Move down", icon: MOVE_DOWN, key: ALT + "↓", off: down < 0, run: () => moveGroup(g.id, down, true) },
      // the group as it is, models, routing and rules, listed after it, to
      // change without touching the one agents use (lc on Discord)
      { name: "Duplicate", icon: COPY_ICON, sep: true, tip: t("A copy of {name} with its models, routing and rules, listed after it", { name: g.name }),
        run: async () => { if (!groupDirty() || await confirmDiscard()) groupAction("copy", { id: g.id, name: t("{name} copy", { name: g.name }) }, t("Duplicated {name}", { name: g.name })); } },
      // the group at a link on usemagpie.ai (earayu on X); as text, under
      // the sheet's Advanced (laincatx on X)
      { name: groups.links?.[g.id] ? "Shared…" : "Share…", icon: OUT, off: !!g.auto, why: g.auto ? t("Found by magpie: change it first to make it yours") : "",
        tip: t("A link anyone can import {name} from: its models, routing and rules, never a key", { name: g.name }),
        run: () => shareSheet(g) },
      // the card's own Remove, with its own question first (jimlee0824v2 on X)
      { name: "Remove", icon: "M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5M7 7v4M9 7v4", sep: true,
        run: () => groupAction("delete", { id: g.id }, t("{name} removed", { name: g.name }), { keepEdit: true }) },
    ], at);
  }
  // nextTo: where a group moved one up (-1) or down goes, among them all:
  // the place of the card listed next to it, so a filtered list moves it
  // past the one the reader sees; -1 at either end
  const bandOf = (id) => { const g = groups.groups.find((x) => x.id === id); return g ? listBand(g) : -1; };
  function nextTo(id, by) {
    // within its band (groupBand): on and off, pinned, the user's and the
    // found ones are listed apart
    const band = bandOf(id);
    const seen = [...gList.querySelectorAll(".rt-group[data-id]")].filter((r) => bandOf(r.dataset.id) === band).map((r) => r.dataset.id);
    const n = seen[seen.indexOf(id) + by];
    return n === undefined || !seen.includes(id) ? -1 : shownGroups().indexOf(n);
  }
  // pinGroup: a group held at the top of the page's list, or let go. An
  // editor open on another group stays open, its draft as it was
  async function pinGroup(g, on) {
    try {
      groups = groupsFrom(await api("groups/pin", { id: g.id, on }));
      renderGroups();
      status(t(on ? "{name} pinned" : "{name} unpinned", { name: g.name }), "ok");
      load(); // the tray panel lists the pinned manual groups first
    } catch (e) { status(e.message, "err"); }
  }
  // pinMark: the pin by a pinned group's name
  function pinMark() {
    const m = el("span", "rt-gpin");
    m.title = t("Pinned");
    m.setAttribute("role", "img");
    m.setAttribute("aria-label", m.title);
    m.append(svg(PIN_ICON, 11, 1.5));
    return m;
  }
  // firstMark: the hollow pin after a group's name while the Routing page
  // has an account, a sub-model or a provider group pinned first in it
  // (Group.First, jumpInGroup), so a pin made on the stage is seen here
  // too; a click unpins it, with Undo for five seconds (chen on Discord,
  // B18). The Routing page's circles follow (jumpMarks).
  function firstMark(g) {
    const b = el("button", "rt-gfirst");
    b.type = "button";
    b.title = t(isGroupPin(g.first) ? "A provider group in this group is pinned on Routing and used first. Click to unpin" : "An account in this group is pinned on Routing and used first. Click to unpin");
    b.setAttribute("aria-label", b.title);
    const s = svg(PIN, 13, 1.3);
    s.firstChild.setAttribute("transform", "translate(6.92 9.08) rotate(45) scale(1.05) translate(-8 -8.4)");
    b.append(s);
    // the card opens the editor; this unpins
    b.onclick = (e) => { e.stopPropagation(); unpinFirst(g.id); };
    return b;
  }
  // placeFirst: the name's pin as the group's First is now
  function placeFirst(nm, g) {
    const was = nm.querySelector(":scope > .rt-gfirst");
    const want = !g.auto && g.first ? firstMark(g) : null;
    if (was && want && was.title === want.title) return;
    if (want) nm.querySelector(":scope > b").after(want);
    was?.remove();
  }
  // firstMarks: every card's pin as the groups say, in place, so an open
  // editor and the focus in it stay as they are
  function firstMarks() {
    for (const row of gList.querySelectorAll(".rt-group[data-id]")) {
      const g = cardRows.get(row), nm = row.querySelector(":scope > .main > .nm");
      const now = g && groups?.groups.find((x) => x.id === g.id);
      if (now && nm) placeFirst(nm, now);
    }
  }
  // unpinFirst lets the group's own order go first again, and says so at
  // the window's foot with Undo, which puts the same pin back
  async function unpinFirst(gid) {
    const g = groups?.groups.find((x) => x.id === gid);
    const was = g && !g.auto ? g.first : "";
    if (!was) return;
    const set = async (first) => {
      try {
        groups = groupsFrom(await api("groups/first", { id: gid, first }));
      } catch (e) { status(e.message, "err"); return false; }
      jumpMarks();
      firstMarks();
      return true;
    };
    if (!(await set(""))) return;
    const undo = el("button", "status-act", t("Undo"));
    undo.type = "button";
    undo.onclick = async () => {
      status("");
      await set(was);
    };
    status(t("Pinned route unlocked"), "ok", 5000, undo);
  }
  // moveGroup puts the group at index `to` among the ones listed; the
  // removed ones keep their places after them. The list is drawn in its new
  // order at once and put back if the save fails.
  async function moveGroup(id, to, keep) {
    const prev = groups;
    const ids = shownGroups();
    const from = ids.indexOf(id);
    if (from < 0 || to < 0 || to >= ids.length || to === from) return;
    ids.splice(to, 0, ...ids.splice(from, 1));
    const order = [...ids, ...prev.groups.filter((g) => g.hidden).map((g) => g.id)];
    const byId = new Map(prev.groups.map((g) => [g.id, g]));
    const handle = () => gList.querySelector(`.rt-group[data-id="${CSS.escape(id)}"] .rt-ghandle`);
    groups = { ...prev, groups: order.map((x) => byId.get(x)) };
    renderGroups();
    // the rows were drawn anew: keep the keyboard on this one
    if (keep) handle()?.focus({ preventScroll: true });
    const seq = ++groupArrangeSeq;
    let next;
    try {
      next = groupsFrom(await api("groups/arrange", { order }));
      status(t("Group order saved"), "ok");
    } catch (e) {
      next = prev;
      status(e.message, "err");
    }
    // a later move, made while this one was saved, has the last word
    if (seq !== groupArrangeSeq) return;
    const held = document.activeElement === handle();
    groups = next;
    renderGroups();
    if (held) handle()?.focus({ preventScroll: true });
    load(); // the gateway's model list, the agents' pickers
  }
  // pickRow: a manual group's members on its card, the one every request
  // goes to marked; clicking another sends them there from the next
  // request on (#317), as CC Switch switches a provider
  function pickRow(g) {
    const picked = g.picked || (g.members.includes(g.pick) ? g.pick : g.members[0]);
    const box = el("div", "rt-picks");
    box.setAttribute("role", "radiogroup");
    box.setAttribute("aria-label", t("Model every request goes to"));
    for (const id of g.members) {
      const info = g.memberInfo?.find((x) => x.id === id);
      const on = id === picked;
      // a member no provider serves now stays picked till another is; it
      // says so in words and a strike-through, not a fainter chip alone (#7337)
      const unavailable = !!info && !info.ready;
      const skips = skipsChat(g.members, id, g);
      const b = el("button", "rt-pick" + (on ? " on" : "") + (unavailable || skips ? " off" : ""));
      b.type = "button";
      b.setAttribute("role", "radio");
      b.setAttribute("aria-checked", String(on));
      b.dataset.member = id;
      b.append(el("span", "dot"), memberIcon(id), el("span", "n", memberName(id)));
      const note = [memberNote(id, g), speedIn(g, id), freeIn(g, id) && t("free")].filter(Boolean).join(" · ");
      if (note) b.append(el("small", "", note));
      // a provider switched off is said by its note already
      if (unavailable && !info.providerOff) b.append(el("small", "rt-pick-unavailable", t("no provider serves it now")));
      else if (skips) b.append(el("small", "rt-pick-unavailable", t("chats skip it")));
      const why = info?.providerOff ? offWords(info) : unavailable ? t("No provider serves {id} now; it is skipped", { id }) : skips ? skipsChatWords() : "";
      const action = on ? t("Every request goes to {name}", { name: memberLabel(g, id) })
        : t("Send every request to {name}", { name: memberLabel(g, id) });
      b.title = [why, action].filter(Boolean).join("\n");
      b.onclick = (e) => {
        e.stopPropagation(); // the card opens the editor; this picks
        if (on) return;
        groupAction("save", { ...savedOf(g), routing: "manual", pick: id },
          t("{name}: every request to {model}", { name: g.name, model: memberName(id) }), { keepEdit: true });
      };
      box.append(b);
    }
    return box;
  }
  function groupEditor(g) {
    const d = gEdit.draft;
    // whoever opened it, a draft has what the editor and Add read: a group
    // made from a model (newGroupWith) had no fast, and Add threw on it
    // and did nothing (悠悠哥 on Discord)
    for (const k of ["members", "match", "matched", "fast", "ultra", "standard", "off", "rules", "accounts", "keys"]) if (!Array.isArray(d[k])) d[k] = [];
    if (typeof d.speed !== "string") d.speed = "";
    if (!d.weights || typeof d.weights !== "object") d.weights = {};
    if (!d.caps || typeof d.caps !== "object") d.caps = {};
    if (!d.effortMaps || typeof d.effortMaps !== "object") d.effortMaps = {};
    const ed = el("div", "editor rt-gedit");
    ed.dataset.gslot = g ? g.id : "";
    const h = el("div", "ehead");
    h.append(el("b", "", g ? g.name : t("New group")));
    if (g?.auto) h.append(el("span", "note", t("found by magpie — saving a change makes it yours")));
    else if (g?.template) h.append(el("span", "note", t("picked by magpie from your models as they change — changing a pick makes it yours")));
    ed.append(h);
    const keys = (i) => { i.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Escape") { cancelGroup(); } else if (e.key === "Enter" && (i === name || i === noteIn)) saveBtn.onclick(); }; return i; };
    const name = keys(input(d.name, t("e.g. Opus anywhere")));
    const idHint = el("div", "hint");
    // an existing group's id can change (an auto- one found by magpie too);
    // a new one's is made from its name
    if (g && d.id === undefined) d.id = g.id;
    // an open group folds back into its row from its heading, as it opened
    // from the row (ARNO on Discord) — only while nothing in it has
    // changed, so a stray click never throws an edit away; Cancel does that.
    // Its own class, not .fold: that is the Models head's chip, whose
    // padding and corners made the heading's line curve at its ends and
    // its space above differ from below (the owner, 10-21)
    if (g) {
      h.classList.add("folds");
      h.setAttribute("role", "button");
      h.tabIndex = 0;
      h.setAttribute("aria-expanded", "true");
      h.title = t("Click to fold it");
      // held at the window's top (routing.css), it folds the group into
      // its row where the heading was: the row's top comes to where the
      // editor's would be with the heading in its place, not left above
      // the window with the groups under it in its place (chen on Discord)
      const fold = (e) => {
        if (JSON.stringify(d) !== gEdit.was) return status(t("Save or Cancel your changes first"), "warn");
        const v = ed.closest(".view"), lift = headLift(h);
        gFoldTo = lift > 0.5 && v && window.scrollOnPurpose?.(e)
          ? { id: g.id, at: ed.getBoundingClientRect().top + lift - v.getBoundingClientRect().top } : null;
        gEdit = null;
        renderGroups();
        if (gFoldTo) foldTo(gFoldTo); // not morphed (reduced motion, or the list not on its own page)
        gFoldTo = null;
      };
      h.onclick = fold;
      h.onkeydown = (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); fold(e); } };
      // Smart edit: the group changed in words, the editor turning into
      // its box
      const smart = el("button", "text rt-gsmartbtn rt-gsmartedit");
      smart.type = "button";
      smart.append(svg(SPARK, 13, 1.4), el("span", "", t("Smart edit")));
      smart.title = t("Say what to change and magpie drafts it from your models");
      smart.setAttribute("aria-label", t("Smart edit"));
      smart.onclick = (e) => { e.stopPropagation(); openSmart(g); };
      smart.onkeydown = (e) => e.stopPropagation();
      // History: the versions kept, to compare and go back to
      const hist = el("button", "text rt-gsmartbtn rt-ghistbtn");
      hist.type = "button";
      hist.append(svg(HIST_ICON, 13, 1.4), el("span", "", t("History")));
      hist.title = t("Each version of {name} saved, to compare and go back to", { name: g.name });
      hist.onclick = (e) => { e.stopPropagation(); openHistory(g); };
      hist.onkeydown = (e) => e.stopPropagation();
      h.append(hist, smart);
    }
    const idIn = g ? keys(input(d.id, g.id)) : null;
    const idOf = () => {
      if (g) return groupSlug(d.id) || g.id;
      // a template's draft: its own id when the name makes none (a name
      // in Chinese)
      let id = groupSlug(d.name) || d.slug || "group", n = 1;
      const base = id;
      while (groups.groups.some((x) => x.id === id)) id = `${base}-${++n}`;
      return id;
    };
    // what agents are given for it: the name it is listed as
    // (provider.Group.ListedAs), a found group's auto/<model>, or its id
    const listedOf = () => (d.listedAs || "").trim();
    const refOf = () => listedOf() && listedOf() !== idOf() ? "group/" + listedOf() : g?.ref?.startsWith("auto/") && idOf() === g.id ? g.ref : "group/" + idOf();
    const showId = () => {
      idHint.textContent = t("Agents pick it as {id}", { id: refOf() }) +
        (g && idOf() !== g.id ? " · " + t("an agent set to {id} needs setting again", { id: g.ref || "group/" + g.id }) : "");
    };
    // what the agents' lists will call it (#868: an agent's narrow menu
    // cut it to "· rou…"); whether "· routing group" follows the name is
    // one setting for every group, over the list (drawNames), not one in
    // here (PAMI on Discord); a group saved here is one the user made
    const sfxSaid = el("span", "hint");
    // what else the lists call so (provider.LabelsFor): a group named as
    // a model they show, or as another group, keeps "· routing group"
    // under Off too, to be told apart (an X user: this line said "GPT 6.1
    // Sol" while the agents showed "GPT 6.1 Sol · routing group"). The
    // group's own models leave the lists, or come back, as Model lists is
    // changed here.
    const twinOf = (gname) => {
      const k = gname.toLowerCase(), n = groups?.names?.[k] || {};
      const mine = [...new Set([...d.members, ...(d.matched || [])])].filter((id) => !id.startsWith("group/") && (modelOf(id)?.name || "").toLowerCase() === k).length;
      const models = (n.models || 0) + (!!d.unlists === !!g?.unlists ? 0 : d.unlists ? -mine : mine);
      const others = (n.groups || 0) - (g?.ready && g.name.toLowerCase() === k ? 1 : 0);
      return models > 0 ? (mine >= models && !d.unlists ? "member" : "model") : others > 0 ? "group" : "";
    };
    const TWIN_SAY = {
      member: "A model of the group is listed by this name too, so “· routing group” tells them apart: rename the group, or set Model lists under Advanced to The group alone",
      model: "A model is listed by this name too, so “· routing group” tells them apart: rename the group to drop it",
      group: "Another routing group has this name, so “· routing group” tells them apart: rename one of them",
    };
    const sayLabel = () => {
      // Model IDs as names (#8645): its id, as a model's
      const mode = suffixMode();
      const gname = d.name.trim() || t("New group");
      // Not on names I set leaves a group magpie found as it is (Entry.Named)
      const twin = mode === "off" || mode === "own" && !g?.auto ? twinOf(gname) : "";
      const alone = !twin && (mode === "off" || mode === "own" && !g?.auto);
      sfxSaid.textContent = t("Agents’ lists show “{label}”", { label: mode === "id" ? refOf() : mode === "first" ? "Routing group · " + gname : gname + (alone ? "" : " · routing group") }) +
        " · " + t(TWIN_SAY[twin] || "“· routing group” is set for every group, under the list");
    };
    name.oninput = () => { d.name = name.value; showId(); sayLabel(); };
    const nw = el("div");
    nw.append(name);
    if (!g) nw.append(idHint);
    ed.append(el("label", "", t("Name")), nw);
    // the user's own word on the group, shown under its name in the list
    const noteIn = keys(input(d.note || "", t("Optional, e.g. for the work key")));
    noteIn.classList.add("rt-gnote-in");
    noteIn.maxLength = 200; // provider.NoteLongest
    noteIn.oninput = () => { d.note = noteIn.value; };
    ed.append(el("label", "", t("Note")), noteIn);
    const sw = el("div", "gsuffix");
    sw.append(sfxSaid);
    sayLabel();
    ed.append(el("label", "", t("In agents’ lists")), sw);
    if (idIn) {
      idIn.oninput = () => { d.id = idIn.value; showId(); sayLabel(); };
      idIn.onblur = () => { d.id = idIn.value = idOf(); showId(); sayLabel(); };
      const iw = el("div");
      iw.append(idIn, idHint);
      ed.append(el("label", "", t("ID")), iw);
    }
    showId();

    // members, in order: the first is what an agent is told the model can do.
    // More are picked with the model picker the agents use.
    const infoOf = (id) => g?.memberInfo?.find((x) => x.id === id);
    const pickFrom = (label, anchor, ev, options, onPick, value = "") => openPicker({ id: "", name: "", fields: [] }, { key: "rule", label, value, menu: true, options, onPick }, anchor, ev);
    // the agents magpie heard from in the last 30 days that it doesn't
    // know, by the names the gateway gave them (usage.AgentOf), asked for
    // once while the editor is open; none when usage can't be read
    let heardFrom = null;
    const heard = () => heardFrom || (heardFrom = api("usage?period=30d")
      .then((u) => (u?.agents || []).map((a) => uaName(a.id)).filter((id) => id && id !== "other" && id !== "magpie"))
      .catch(() => []));
    const box = el("div", "fallback");
    const list = el("div", "fbl");
    const addBtn = el("button", "rt-gadd");
    addBtn.append(svg(PLUS, 11, 1.8), el("span", "", t("Add a model")));
    // By weight, the named members put heaviest first once (Norcleeh on
    // Discord): the order is the fallback's, so it is written, not a mode.
    // Shown only while it would move something; equal weights keep theirs
    const sortBtn = el("button", "text rt-wsort", t("Sort by weight"));
    sortBtn.type = "button";
    sortBtn.title = t("Heaviest first. When a model fails, the next one in this order takes over");
    const byWeight = () => d.members.map((id, i) => [id, i]).sort(([a, i], [b, j]) => Math.max(d.weights[b] || 0, 1) - Math.max(d.weights[a] || 0, 1) || i - j).map(([id]) => id);
    sortBtn.onclick = () => { d.members = byWeight(); draw(); };
    // moveMember puts the member at `from` at `to`, a pattern's as well as
    // one named (usrname1833 on Discord: provider.Group.Placed), and keeps
    // the keyboard on its handle when it was there
    const moveMember = (from, to, keep) => {
      if (to < 0 || to >= d.members.length || to === from) return;
      d.members.splice(to, 0, d.members.splice(from, 1)[0]);
      draw();
      if (keep) list.querySelector(`.rt-mhandle[data-at="${to}"]`)?.focus({ preventScroll: true });
    };
    // memberHandle is a member's place in the order, which is also
    // its handle (PAMI on Discord: only Up, one step a click): drag it or
    // the row to move the model, or Alt+↑/↓ from the keyboard (Guanran928
    // on X: with a drag handle, Up and Down buttons beside it were noise).
    // The grip that says so shows only on hover, as on the groups' cards.
    const memberHandle = (id, i, row) => {
      const b = el("button", "i ag-handle rt-mhandle", String(i + 1));
      b.type = "button";
      b.dataset.at = i;
      b.setAttribute("aria-label", t("Move {name}", { name: memberName(id) }));
      b.title = t("Drag to reorder · Alt+↑/↓ to move");
      b.onkeydown = (e) => {
        if (!e.altKey || (e.key !== "ArrowUp" && e.key !== "ArrowDown")) return;
        e.preventDefault();
        e.stopPropagation();
        moveMember(i, i + (e.key === "ArrowUp" ? -1 : 1), true);
      };
      b.onclick = (e) => { e.stopPropagation(); delete b.dataset.dragged; };
      b.onpointerdown = (e) => {
        // the groups aren't drawn again under it, the editor with them (yuancjun)
        if (groupArranging) return;
        const rows = [...list.children].filter((r) => r.querySelector(".rt-mhandle"));
        groupArranging = dragRows(e, b, row, list, rows, (to) => moveMember(i, to), () => {}, arranged);
      };
      return b;
    };
    // a member's weight under By weight, and its share of the requests
    // among those on, as a provider's keys show theirs (app.js keyWeight)
    const weightOf = (id) => Math.max(d.weights[id] || 0, 1);
    const memberWeight = (id, off) => {
      const w = weightOf(id), total = d.members.filter((x) => !d.off.includes(x)).reduce((n, x) => n + weightOf(x), 0);
      const b = el("button", "rt-cond rt-fixed rt-weight" + (w > 1 ? " on" : ""), off ? t("Weight {n}", { n: w }) : t("Weight {n} · {share}%", { n: w, share: Math.round(100 * w / (total || 1)) }));
      b.type = "button";
      b.title = t("Its share of the requests: a model weighing 3 takes three for every one a model weighing 1 takes");
      b.onclick = () => {
        const i = input(String(w), "1");
        i.type = "number";
        i.min = "1";
        i.max = "1000";
        i.className = "rt-weight-in";
        i.setAttribute("aria-label", t("Weight of {name}", { name: memberName(id) }));
        i.title = b.title;
        let done = false;
        const keep = (yes) => {
          if (done) return;
          done = true;
          const n = Math.round(Number(i.value));
          if (yes && n >= 1 && n <= 1000) { if (n > 1) d.weights[id] = n; else delete d.weights[id]; }
          else if (yes && i.value.trim()) status(t("A weight is 1 to 1000"), "warn");
          draw();
        };
        i.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") keep(true); else if (e.key === "Escape") keep(false); };
        i.onblur = () => keep(true);
        b.replaceWith(i);
        i.focus({ preventScroll: true });
        i.select();
      };
      return b;
    };
    // a member's cap on the group's requests at once (Group.Caps), edited
    // in place as its weight is; empty or 0 takes it off. capAsked is the
    // member Advanced's Requests at once picked, its field open there
    let capAsked = "";
    const capInput = (id) => {
      const n = d.caps[id] || 0;
      const i = input(n ? String(n) : "", t("No limit"));
      i.type = "number";
      i.min = "0";
      i.max = "1000";
      i.className = "rt-weight-in rt-cap-in";
      i.setAttribute("aria-label", t("Requests at once for {name}", { name: memberName(id) }));
      let done = false;
      const keep = (yes) => {
        if (done) return;
        done = true;
        if (capAsked === id) capAsked = "";
        const v = i.value.trim(), k = Math.round(Number(v));
        if (yes && (!v || k >= 0 && k <= 1000)) { if (v && k > 0) d.caps[id] = k; else delete d.caps[id]; }
        else if (yes) status(t("Requests at once is 1 to 1000, or empty for no limit"), "warn");
        draw();
      };
      i.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") keep(true); else if (e.key === "Escape") keep(false); };
      i.onblur = () => keep(true);
      return i;
    };
    const memberCap = (id) => {
      const n = d.caps[id];
      const b = el("button", "rt-cond rt-fixed rt-mcap on", t("{n} at once", { n }));
      b.type = "button";
      b.title = t("At most {n} of this group's requests at once", { n });
      b.onclick = () => {
        const i = capInput(id);
        b.replaceWith(i);
        i.focus({ preventScroll: true });
        i.select();
      };
      return b;
    };
    // the Accounts section below, drawn again as members come and go
    let drawAccounts = () => {};
    // the Review row under Advanced, drawn again as members come and go
    let drawReview = () => {};
    // Requests at once under Advanced, likewise
    let drawCaps = () => {};
    // the Context window's hint, drawn again with the members (drawCtx)
    let drawCtx = () => {};
    // what each member answered its own tiny request (#4540), by its model
    // and account (the reasoning it is fixed at aside): null while asked,
    // then the result. Kept while this group's editor is open, so a
    // reordering or a redraw keeps the answers, and dropped with it, so
    // none is read as this minute's when it isn't.
    if (!gEdit.tests) gEdit.tests = {};
    const memberTests = gEdit.tests;
    const testKey = (id) => { const [model, , acct] = splitMember(id); return acct ? model + "#" + acct : model; };
    // testAs: what a member is tested as — its provider, the model the
    // vendor is asked for and the account it alone is sent on — and why it
    // can't be when it can't. A group in the group is tested on its own
    // card; a provider that tests its models as one endpoint says so
    // (provider.ModelTest), in the words the Providers page says it. A
    // member of a group not saved yet has no memberInfo, so its model's
    // ref in groups.models answers.
    const testAs = (id) => {
      const info = infoOf(id), m = modelOf(id), s = subOf(id);
      if (s) return { why: t("A group in the group: open {name}'s card to test its models there", { name: s.name }) };
      const provider = info?.provider || m?.provider || "";
      const model = info?.model || (provider && m?.id?.startsWith(provider + "/") ? m.id.slice(provider.length + 1) : "");
      if (!provider || !model) return { why: t("No provider serves {id} now; it is skipped", { id }) };
      const why = info ? info.modelTest : m?.modelTest;
      if (why) return { why: modelTestWhy({ modelTest: why, name: info?.name || m?.providerName || provider }) };
      return { provider, model, account: splitMember(id)[2] || "" };
    };
    // testMember: the smallest request a model can be sent, through the
    // provider magpie has saved (POST provider/test, the Providers page's
    // own) and not through the group, so a member the group has passed
    // over (resting, paused, or not first) can be judged here. It changes
    // nothing in the group and rests no key, member or group.
    const testMember = async (id) => {
      const at = testAs(id), key = testKey(id);
      if (at.why) return status(at.why, "warn");
      if (memberTests[key] === null) return; // asked already
      memberTests[key] = null;
      redrawKeeping(key);
      try {
        const r = await api("provider/test", { id: at.provider, test: [at.model], ...(at.account ? { account: at.account } : {}) });
        if (gEdit?.draft !== d) return; // the editor closed or moved on
        const x = r?.results?.[0] || { ok: false, error: t("No answer came back") };
        memberTests[key] = x;
        const model = memberName(id), via = x.protocol ? apiLabel(x.protocol) : "", took = ledTook(x.ms), error = (x.status ? x.status + " · " : "") + x.error;
        status(x.queued ? model + ": " + queuedSaid(x) : x.ok
          ? via ? t("{model} answered via {api} in {took}", { model, api: via, took }) : t("{model} answered in {took}", { model, took })
          : via ? t("{model} didn't answer via {api}: {error}", { model, api: via, error }) : t("{model} didn't answer: {error}", { model, error }), x.queued ? "" : x.ok ? "ok" : "err");
      } catch (e) {
        if (gEdit?.draft !== d) return;
        delete memberTests[key];
        status(e.message, "err");
      }
      redrawKeeping(key);
    };
    // a redraw takes the row's Test with it: the keyboard stays on it
    const redrawKeeping = (key) => {
      const had = document.activeElement?.closest?.(".rt-mtest")?.dataset.test === key;
      draw();
      if (had) list.querySelector(`.rt-mtest[data-test="${CSS.escape(key)}"]`)?.focus({ preventScroll: true });
    };
    // its row's Test: a dot after the word says what the last test came to,
    // as a model chip's on the Providers page does (green it answered, a
    // red cross it didn't, amber queued), and its title gives the timing or
    // the error; a click asks again. The word never changes, so the row's
    // other controls stay where they are. Where the model can't be tested
    // one by one, its title and a click say why.
    const testButton = (id) => {
      const at = testAs(id), key = testKey(id), res = at.why ? undefined : memberTests[key];
      const b = el("button", "text rt-mtest");
      b.type = "button";
      b.dataset.test = key;
      b.setAttribute("aria-label", t("Test {name}", { name: memberName(id) }));
      b.append(el("span", "", t("Test")));
      b.onclick = () => testMember(id);
      if (at.why) { b.title = at.why; return b; }
      if (res === null) {
        b.append(el("span", "tdot wait"));
        b.setAttribute("aria-busy", "true");
        b.setAttribute("aria-disabled", "true");
        b.title = t("Testing…");
        return b;
      }
      if (!res) { b.title = t("Test this model"); return b; }
      b.append(el("span", "tdot " + (res.queued ? "queued" : res.ok ? "ok" : "bad")));
      const via = res.protocol ? apiLabel(res.protocol) : "";
      b.title = t("Test this model") + "\n" + (res.queued ? queuedSaid(res) : res.ok
        ? via ? t("Answered via {api} in {took}", { api: via, took: ledTook(res.ms) }) : t("Answered in {took}", { took: ledTook(res.ms) })
        : (via ? via + " · " : "") + (res.status ? res.status + " · " : "") + res.error);
      return b;
    };
    // the routing preview's refresh (groupPlanBox), once it is made
    let planSoon = () => {};
    const draw = () => {
      planSoon();
      drawAccounts();
      drawReview();
      drawCaps();
      drawCtx();
      list.replaceChildren();
      // a member that is a group of several providers draws a stack of
      // logos: then every member's logo gets the widest stack's room, so
      // the names line up, as on the groups' cards (#4549)
      list.classList.toggle("rt-mstacks", d.members.some((id) => { const s = subOf(id); return s && groupIcons(s).length > 1; }));
      d.members.forEach((id, i) => {
        const m = modelOf(id), s = subOf(id);
        // a member that is itself a group is in none of groups.models
        // (groupsState leaves groups out of it), so it is read from its own
        // memberInfo instead: without this its row carried no chips at all,
        // and a group inside a group said nothing of what it takes
        const info = infoOf(id);
        const chips = m || (s ? info : undefined);
        const row = el("div", "fbrow");
        const n = el("span", "n");
        // its whole name on hover, which a tight row ellipsizes
        const nm = el("span", "", memberName(id));
        nm.title = memberName(id);
        n.append(nm);
        const out = m && !s && memberOut(d.accounts, id);
        if (m || s) n.append(subOf(id) || makesOf(id, g) ? el("small", "", memberNote(id, g)) : providerNote(m.provider, m.providerName, [memberAccount(id)?.name, out && t("not allowed in this group")]));
        else if (info?.providerOff) n.append(providerNote(info.provider, info.name, [offShort(info)]));
        if (info?.free && !s) {
          const fr = el("small", "rt-free", t("free"));
          fr.title = t("Free first uses it before paid ones, and Cheapest first counts it as costing nothing");
          n.append(fr);
        }
        const matched = d.matched.includes(id);
        if (matched) n.append(el("small", "", t("by pattern")));
        // switched off, it keeps its place and its rules but is sent
        // nothing: trying the group without it takes no removing and
        // adding back (Group.Off)
        const off = d.off.includes(id);
        const sw = el("button", "lib-switch rt-mon" + (off ? "" : " on"));
        sw.type = "button";
        sw.setAttribute("role", "switch");
        sw.setAttribute("aria-checked", String(!off));
        sw.setAttribute("aria-label", memberName(id));
        sw.title = off ? t("Off: kept in its place, sent nothing. Click to switch it on") : t("On: requests may go to it. Click to switch it off and keep its place");
        sw.append(el("i"));
        sw.onclick = () => { d.off = off ? d.off.filter((x) => x !== id) : [...d.off, id]; draw(); };
        if (off) row.classList.add("muted");
        const lg = el("span", "lg");
        lg.append(memberIcon(id));
        row.append(sw, memberHandle(id, i, row), lg, n, el("span", "grow"));
        // the row drags too, from its logo and the room around its words
        // (NovaStudiosss on X: the number alone went unfound, so Up and
        // Down were all there was). Its words still select, as the
        // accounts' rows do, and its controls stay controls.
        row.classList.add("rt-mrow");
        row.onpointerdown = (e) => {
          if (groupArranging || e.target.closest("button, input, textarea, a, [contenteditable=true], .n > *")) return;
          const rows = [...list.children].filter((r) => r.querySelector(".rt-mhandle"));
          groupArranging = dragRows(e, row, row, list, rows, (to) => moveMember(i, to), () => {}, arranged);
        };
        // what the model is, in the same chips the Gateway page's list says it
        // in (modelInfo): its reasoning levels, whether it sees images, video
        // and audio, and the window it holds. A group mixing members that see
        // images with ones that don't had nothing here to tell one from
        // another, and which member a picture would reach was only found out
        // by sending one.
        // A member whose list says nothing of images is marked unknown rather
        // than text-only: magpie counts it text-only for a describer
        // (gateway.blindTo), which is not the same as its list saying so.
        if (chips) row.append(modelInfo({ ...chips, group: !!s, follows: s && (s.context === -1 ? "smallest" : s.context > 0 ? "own" : ""), images: info?.images ?? chips.images, imagesUnknown: info?.imagesUnknown ?? chips.imagesUnknown, inputs: info?.inputs ?? chips.inputs }));
        // the reasoning the model is sent at in this group: the group's
        // (blank), or one of its own whatever the agent asks. A group in
        // it reasons as it says.
        // a decision model reasons at no level of the group's or its own
        if (!s && !deciderOf(id, g) && !makesOf(id, g)) {
          const [model, fixed, acct] = splitMember(id);
          // the member at a level ("" the group's), on its own account still
          const at = (v) => memberId(model, v, acct);
          const base = at("");
          const several = fixed.includes("+");
          // the levels it sends in place of those asked (LuckymanJC on
          // Discord: one vendor's high is another's xhigh), for one that
          // follows the group (provider.Group.EffortMaps)
          const map = !fixed && d.effortMaps[id] && Object.keys(d.effortMaps[id]).length ? d.effortMaps[id] : null;
          const pairs = map ? LEVELS.filter((v) => map[v]).map((v) => `${v} → ${map[v]}`).join(", ") : "";
          const fx = el("button", "rt-cond rt-fixed" + (fixed || map ? " on" : ""), fixed ? fixedWords(fixed) : map ? t("Mapped reasoning") : t("Group's reasoning"));
          fx.title = several ? t("The agent picks among {levels} reasoning, each sent at the model's nearest level", { levels: fixed.split("+").join(" / ") })
            : fixed ? t("Sent at {level} reasoning whatever the agent asks, at the model's nearest level", { level: fixed })
            : map ? t("Sent {pairs}; other levels as asked", { pairs }) : t("Reasons as the group's effort says");
          const levels = m?.efforts?.length ? m.efforts.filter((v) => LEVELS.includes(v)) : LEVELS.filter((v) => v !== "none" && v !== "minimal");
          // the member under another id: its rules, fast, off, weight and
          // pick go with it
          const moveTo = (to) => {
            const from = d.members[i];
            if (to === from) return true;
            if (d.members.includes(to)) { status(t(splitMember(to)[2] !== splitMember(from)[2] ? "{name} on that account is in the group already" : "{name} at that reasoning is in the group already", { name: memberName(from) }), "err"); return false; }
            d.members[i] = to;
            d.matched = d.matched.filter((x) => x !== from); // named now, at its own reasoning
            for (const r of d.rules) setUses(r, rUses(r).map((x) => x === from ? to : x));
            d.fast = d.fast.map((x) => x === from ? to : x);
            d.ultra = d.ultra.map((x) => x === from ? to : x);
            d.standard = d.standard.map((x) => x === from ? to : x);
            d.off = d.off.map((x) => x === from ? to : x);
            if (d.weights[from]) { d.weights[to] = d.weights[from]; delete d.weights[from]; }
            if (d.caps[from]) { d.caps[to] = d.caps[from]; delete d.caps[from]; }
            // a map goes with it while it follows the group; one fixed at
            // a level, or among several, sends those
            if (d.effortMaps[from]) { if (!splitMember(to)[1]) d.effortMaps[to] = d.effortMaps[from]; delete d.effortMaps[from]; }
            if (d.pick === from) d.pick = to;
            if (d.review === from) d.review = to;
            return true;
          };
          // several levels the agent picks among (provider.MemberLevels): a
          // menu that stays open, each level ticked or not; one left is a
          // fixed effort again, none follows the group
          const pickSeveral = (ev) => {
            let have = fixed ? fixed.split("+") : [];
            openPicker({ id: "", name: "", fields: [] }, { key: "rule", label: "reasoning", value: "", menu: true, multi: true,
              options: levels.map((v) => ({ value: v, label: v })), picked: (v) => have.includes(v), onPick: (v) => {
                const next = have.includes(v) ? have.filter((x) => x !== v) : LEVELS.filter((x) => x === v || have.includes(x));
                if (!moveTo(at(next.join("+")))) return;
                have = next;
                draw(); drawRules();
              } }, fx, ev);
          };
          // a level asked, then the one sent for it: the model's own
          // levels, or as asked; a member fixed at a level follows the
          // group again once a level is mapped
          const pickMap = (ev) => {
            const have = (!fixed && d.effortMaps[id]) || {};
            pickFrom("reasoning", fx, ev, LEVELS.map((v) => ({ value: v, label: v, note: have[v] ? `→ ${have[v]}` : t("As asked") })), (from) => {
              pickFrom("reasoning", fx, ev, [{ value: "", label: t("As asked") }, ...levels.filter((v) => v !== from).map((v) => ({ value: v, label: v }))], (to) => {
                if (fixed && !moveTo(base)) return;
                if (fixed) drawRules();
                const next = { ...(d.effortMaps[base] || {}) };
                if (to && to !== from) next[from] = to; else delete next[from];
                if (Object.keys(next).length) d.effortMaps[base] = next; else delete d.effortMaps[base];
                draw();
              }, have[from] || "");
            });
          };
          fx.onclick = (ev) => pickFrom("reasoning", fx, ev, [
            { value: "", label: t("Follow the group"), note: t("as the group's effort says") },
            ...levels.map((v) => ({ value: v, label: fixedWords(v), note: t("whatever the agent asks") })),
            ...(levels.length > 1 ? [{ value: "+", label: t("Several levels…"), note: t("the agent picks among them") }] : []),
            ...(levels.length > 1 ? [{ value: "=", label: t("Map levels…"), note: t("a level in place of the one asked") }] : []),
          ], (v) => {
            if (v === "+") { pickSeveral(ev); return; }
            if (v === "=") { pickMap(ev); return; }
            if (!v && !fixed) { delete d.effortMaps[id]; draw(); return; } // the group's, as asked
            if (moveTo(at(v))) { draw(); drawRules(); }
          }, several ? "+" : map ? "=" : fixed);
          row.append(fx);
          // its vendor's fast mode, where the model has one: priority
          // processing, Claude's fast mode (provider.CanFast)
          if (m?.canFast) {
            // a menu of its speeds, as the reasoning beside it: the usual,
            // fast, and Ultrafast where an account offers it on the model
            // (YsiCing on X: a button that stepped through them read as
            // "只有标准和快速两档")
            const on = d.fast.includes(id);
            const ultra = on && !!m.ultraOK && d.ultra.includes(id);
            // with a speed of the group's (Group.Speed), one of its own
            // or held at the usual is its own, as a fixed reasoning is
            const held = !!d.speed && d.standard.includes(id), follows = !!d.speed && !on && !held;
            const fb = el("button", "rt-cond rt-fixed rt-fast" + (on || held ? " on" : ""), t(ultra ? "Ultrafast" : on ? "Fast" : follows ? "Group's speed" : "Standard speed"));
            fb.type = "button";
            fb.setAttribute("aria-haspopup", "menu");
            // on a provider the user added (provider.OwnFast, #1615) it is
            // only asked for: magpie can't know the provider serves it
            fb.title = ultra ? t(m.ownFast ? "Asked for service_tier \"ultrafast\" whatever the agent asks, where your provider serves it. One that turns it away is asked without it" : "Sent Ultrafast where the account offers it, and fast where it doesn't, whatever the agent asks")
              : follows ? t("Sent at the group's speed whatever the agent asks")
              : m.ownFast
              ? (on ? t("Asked for OpenAI's fast mode (service_tier \"priority\") whatever the agent asks: quicker, at a higher price, where your provider serves it. One that turns it away is asked without it") : t("Sent as the agent asks"))
              : (on ? t("Sent in its vendor's fast mode whatever the agent asks: quicker, at a higher price") : t("Sent at its vendor's usual speed"));
            fb.onclick = (ev) => pickFrom(t("Speed"), fb, ev, [
              ...(d.speed ? [{ value: "", label: t("Follow the group"), note: t("the group's speed") }, { value: "standard", label: t("Standard speed"), note: t("as the agent asks") }]
                : [{ value: "", label: t("Standard speed"), note: t("as the agent asks") }]),
              { value: "fast", label: t("Fast"), note: t("quicker, at a higher price") },
              // Ultrafast where an account offers it; else its row, dimmed,
              // says why. Said on Fast's row, it read as Fast turned away
              // (an X report: "无法打开fast模式, 提示这里没有账号…提供极速")
              ...(m.ultraOK ? [{ value: "ultra", label: t("Ultrafast"), note: t("where the account offers it, Fast where it doesn't") }]
                : m.ownFast ? [] : [{ value: "ultra", label: t("Ultrafast"), note: t("No account here offers Ultrafast on this model"), unserved: true }]),
            ], (next) => {
              d.fast = d.fast.filter((x) => x !== id);
              d.ultra = d.ultra.filter((x) => x !== id);
              d.standard = d.standard.filter((x) => x !== id);
              if (next === "standard") d.standard = [...d.standard, id];
              else if (next) d.fast = [...d.fast, id];
              if (next === "ultra") d.ultra = [...d.ultra, id];
              draw();
            }, ultra ? "ultra" : on ? "fast" : held ? "standard" : "");
            row.append(fb);
          }
          // the one account or key it is sent on (EastonXvii on X: account
          // A, then B, then another model on C), for a provider with more
          // than one: the same model on another account is a member of its
          // own, added after this one and tried in the group's order
          const accts = groups.accounts?.[m?.provider] || [];
          if (accts.length) {
            const mine = memberAccount(id);
            // only an account the group's Accounts allow can be picked:
            // the gateway never sends a member on another (planLevel's
            // groupHeld). One picked before the group left it out stays
            // on the row, said, until another is picked
            const allows = (a) => groupAllows(d.accounts, a);
            const ab = el("button", "rt-cond rt-fixed rt-macct" + (mine ? " on" : "") + (out ? " bad" : ""));
            ab.type = "button";
            ab.append(el("span", "", mine ? mine.name : t("Any account")));
            ab.title = out ? t("{account} is not an account this group may use, so this model is never used. Pick one the group allows, or Any account", { account: mine.name })
              : mine ? t("Sent on {account} alone; when it can't answer, the next model in the group is tried", { account: mine.name }) : t("Sent on any account the group allows");
            ab.setAttribute("aria-label", `${memberName(id)}: ${ab.textContent}` + (out ? ` (${t("not allowed in this group")})` : ""));
            const bare = (a) => a.slice(m.provider.length + 1);
            const used = (a) => d.members.some((x) => x !== id && splitMember(x)[0] === model && splitMember(x)[2] === bare(a));
            // the accounts it isn't on yet, here or in another row, that
            // the group allows
            const free = accts.filter((a) => !used(a.id) && a.id !== mine?.id && allows(a.id));
            ab.onclick = (ev) => pickFrom("account", ab, ev, [
              { value: "", label: t("Any account"), note: t("any the group allows") },
              ...accts.map((a) => ({ value: a.id, label: a.name, unserved: !allows(a.id), note: [planName(a.plan), !allows(a.id) ? t("not allowed in this group") : used(a.id) && t("in the group already")].filter(Boolean).join(" · ") })),
              ...(free.length ? [{ value: "+", label: t("Also on another account…"), note: t("a member of its own, tried after this one") }] : []),
            ], (v) => {
              if (v === "+") {
                pickFrom("account", ab, ev, free.map((a) => ({ value: a.id, label: a.name, note: planName(a.plan) || "" })), (a) => {
                  if (!a) return;
                  d.members.splice(i + 1, 0, memberId(model, fixed, bare(a)));
                  rematch(); draw(); drawRules();
                });
                return;
              }
              if (moveTo(memberId(model, fixed, v && bare(v)))) { draw(); drawRules(); }
            }, mine?.id || "");
            row.append(ab);
          }
        } else if (s) {
          // a group in the group takes no reasoning of its own: its models
          // reason as it says (provider.SaveGroup refuses "group/x:high", and
          // the gateway has nowhere to put one). So the slot a model's own
          // picker sits in says where it is set instead, and goes there.
          const hx = el("button", "rt-cond rt-fixed rt-inner");
          hx.type = "button";
          // in a span, so a long group's name ellipsizes instead of widening
          // the row: the desktop app's member row doesn't wrap
          hx.append(el("span", "", t("Follows {name}", { name: s.name })));
          hx.title = t("Its models reason as {name} says: set that up on {name}'s own card, not here", { name: s.name });
          hx.onclick = async (ev) => {
            if (!(await openGroupEditor(s))) return;
            const ed = gList.querySelector(".rt-gedit");
            if (ed && window.scrollOnPurpose?.(ev)) ed.scrollIntoView({ block: "center", behavior: "smooth" });
          };
          row.append(hx);
        }
        // its share by weight (#1910): a click edits it in place, Enter
        // or leaving it keeps it, Escape puts it back
        if (d.routing === "weight") row.append(memberWeight(id, off));
        // its cap on requests at once in this group, once one is set or
        // asked for from Advanced (sloceanxc on X)
        if (d.caps[id] > 0) row.append(memberCap(id));
        // tested from its row, where the reader sees the group the model is
        // in and the members it is passed over for (#4540)
        row.append(testButton(id));
        if (s) row.title = s.members.map((x) => memberLabel(s, x)).join(memberJoin(s));
        if (!m && !s) { row.classList.add("off"); row.title = info?.providerOff ? offWords(info) : t("No provider serves {id} now; it is skipped", { id }); }
        else if (skipsChat(d.members, id, g)) {
          row.classList.add("nochat");
          row.title = skipsChatWords();
          n.append(el("small", "rt-nochat", t("chats skip it")));
        }
        if (matched) {
          // a pattern's: it follows the catalog, so it is switched off
          // rather than taken out — the pattern would find it again
          row.title = t("In the group by a pattern: switch it off to send it nothing");
          list.append(row);
          return;
        }
        const rm = el("button", "text", t("Remove"));
        rm.onclick = () => { d.members.splice(i, 1); rematch(); draw(); drawRules(); };
        row.append(rm);
        list.append(row);
      });
      addBtn.querySelector("span").textContent = t(d.members.length ? "Add another model" : "Add a model");
      sortBtn.hidden = d.routing !== "weight" || byWeight().every((id, i) => d.members[i] === id);
    };
    // the picker stays open for as many models as are wanted, each ticked
    // once in, and says which other groups a model is in already (PAMI on
    // Discord: a group was made one model at a time, blind)
    const inGroups = (id) => groups.groups.filter((x) => !x.hidden && x.id !== g?.id && x.members.some((m) => m === id || splitMember(m)[0] === id)).map((x) => x.name);
    const noted = (note, id) => {
      const gs = inGroups(id);
      return gs.length ? [note, t("in {groups}", { groups: gs.join(", ") })].filter(Boolean).join(" · ") : note;
    };
    addBtn.onclick = (ev) => {
      // a group in it may be any other, but never one it is in already:
      // that would put it in itself
      // a group is of decision models only, or of models that hold
      // conversations (provider.cleanDecisionGroup): one holding either
      // is offered more of the same, an empty one both. A group of
      // decision models is never in another: it holds no conversation
      const decides = d.members.some((m) => !subOf(m) && deciderOf(m, g)), chats = d.members.some((m) => subOf(m) || !deciderOf(m, g));
      const subs = decides ? [] : groups.groups.filter((x) => !x.hidden && !x.decides && x.id !== g?.id && !(g && x.holds?.includes(g.id)))
        .map((x) => ({ value: "group/" + x.id, label: x.name, note: noted("group/" + x.id, "group/" + x.id), icons: groupIcons(x), group: ROUTING_GROUPS, ref: "group/" + x.id }));
      // free: the vendor's word, zero: listed at $0 there (jiangguochao666 on X)
      const ref = (x) => ({ value: x.id, label: x.name || x.id, note: noted(x.providerName, x.id), icon: x.icon, group: x.providerName, ref: x.id, context: x.context, free: x.free, zero: x.zero });
      // the image models after them, said as such (jzw690 on X): a group
      // of them is picked in Settings › Models › Images, or named at the images API
      const drawRef = (x) => ({ ...ref(x), note: noted(`${x.providerName} · ${t("Image model")}`, x.id) });
      // a model in the group with its reasoning fixed (deepseek/x:max) or
      // on one account is a row of its own, ticked, its level or account
      // in its note, and a click takes that member out (#907); the model's
      // own row under it adds it again, to be fixed at another level
      // (visamzh on X: gpt-6.2-sol at high and at xhigh, #189)
      const withHeld = (mk) => (x) => [...d.members.filter((m) => m !== x.id && !subOf(m) && splitMember(m)[0] === x.id)
        .map((m) => { const o = mk(x); return { ...o, value: m, note: [fixedOf(m) && fixedWords(fixedOf(m)), memberAccount(m)?.name, o.note].filter(Boolean).join(" · ") }; }), mk(x)];
      const options = [...subs, ...(decides ? [] : newestFirst(groups.models).flatMap(withHeld(ref))), ...(decides ? [] : newestFirst(groups.drawers || []).flatMap(withHeld(drawRef))), ...(chats ? [] : newestFirst(groups.deciders || []).flatMap(withHeld(ref)))];
      openPicker({ id: "", name: "", fields: [] }, { key: "member", label: "model", value: "", options, multi: true, picked: (id) => d.members.includes(id), onPick: (id) => {
        if (!id) return;
        if (!d.members.includes(id)) d.members.splice(d.members.findLastIndex((x) => !d.matched.includes(x)) + 1, 0, id); // after the last named
        else if (d.matched.includes(id)) return status(t("In the group by a pattern: switch it off to send it nothing"), "warn");
        else { d.members.splice(d.members.indexOf(id), 1); rematch(); }
        draw(); drawRules();
      } }, addBtn, ev);
    };
    const adds = el("div", "rt-madds");
    adds.append(addBtn, sortBtn);
    box.append(list, adds);
    draw();
    const mw = el("div");
    mw.append(box, el("div", "hint", t("The first answers for what the model can do. In order, they are tried top first.")));
    ed.append(el("label", "", t("Models")), mw);

    // accounts (duanckham on X): a provider with several accounts, a
    // personal one and a company one, can be held to some of them in this
    // group, so a task on it never spends the others (Group.Accounts, the
    // same rule as a gateway key's accounts). A provider left on all of
    // them uses each, as before; the section shows only for a member's
    // provider with more than one account
    const accLabel = el("label", "rt-gacc", t("Accounts")), accBox = el("div", "rt-gacc"), accList = el("div", "rt-gaccts");
    accBox.append(accList, el("div", "hint", t("Requests to this group's models spend only the accounts picked here. A provider left on any of its accounts uses them all.")));
    ed.append(accLabel, accBox);
    const accountsOf = (pid) => groups.accounts?.[pid] || [];
    const accountPids = () => [...new Set(d.members.map((id) => modelOf(id)?.provider).filter((pid) => pid && accountsOf(pid).length))];
    drawAccounts = () => {
      const pids = accountPids();
      accLabel.hidden = accBox.hidden = !pids.length;
      accList.replaceChildren();
      for (const pid of pids) {
        const all = accountsOf(pid), on = d.accounts.filter((a) => a.startsWith(pid + "/"));
        const nameOf = (a) => all.find((x) => x.id === a)?.name || a.slice(pid.length + 1);
        const pname = all[0]?.providerName || pid;
        const row = el("div", "fbrow");
        const icon = d.members.find((id) => modelOf(id)?.provider === pid);
        const n = el("span", "n");
        n.append(el("span", "", pname));
        row.append(memberIcon(icon), n, el("span", "grow"));
        const b = el("button", "rt-cond rt-fixed rt-gacct" + (on.length ? " on" : ""));
        b.type = "button";
        // in a span, so a long account name ellipsizes in the row
        b.append(el("span", "", on.length === 1 ? nameOf(on[0]) : on.length ? t("{n} of its accounts", { n: on.length }) : t("Any of its accounts")));
        b.title = on.length ? t("This group spends only {accounts} of {provider}", { accounts: on.map(nameOf).join(", "), provider: pname }) : t("This group may spend every account of {provider}", { provider: pname });
        b.setAttribute("aria-label", `${pname}: ${b.textContent}`);
        b.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key: "account", label: "account", value: "", menu: true, multi: true,
          options: all.map((a) => ({ value: a.id, label: a.name, note: planName(a.plan) || "" })), picked: (v) => d.accounts.includes(v), onPick: (v) => {
            if (!v) return;
            d.accounts = d.accounts.includes(v) ? d.accounts.filter((x) => x !== v) : [...d.accounts, v];
            draw(); // a member's account the group now leaves out says so
          } }, b, ev);
        row.append(b);
        accList.append(row);
      }
    };
    drawAccounts();

    // how a part works, said under an ⓘ beside it rather than in a
    // paragraph under it: on hover, and read out with focus
    const infoTip = (text) => {
      const s = el("span", "rt-info");
      s.tabIndex = 0;
      s.setAttribute("role", "img");
      const set = (v) => { s.title = v; s.setAttribute("aria-label", v); };
      set(text);
      s.set = set;
      s.append(svg(INFO_I, 14, 1.5));
      return s;
    };

    // gateway keys (Xerxes754 on X): a group bound to some keys is theirs
    // alone; any other key neither lists it nor reaches it (Group.Keys,
    // groupBarred). Left on any key, every key may use it, as before. The
    // row shows once there is a key to bind, or the group is bound already
    const keysLabel = el("label", "rt-gkeys", t("Gateway keys")), keysBox = el("div", "rt-gkeys");
    const drawKeys = () => {
      const all = groups.gatewayKeys || [];
      keysLabel.hidden = keysBox.hidden = !all.length && !d.keys.length;
      const nameOf = (id) => all.find((k) => k.id === id)?.name || id;
      const b = el("button", "rt-cond rt-gkey" + (d.keys.length ? " on" : ""));
      b.type = "button";
      b.append(el("span", "", d.keys.length === 1 ? nameOf(d.keys[0]) : d.keys.length ? t("{n} gateway keys", { n: d.keys.length }) : t("Any gateway key")));
      b.title = d.keys.length ? t("Only {keys} may see and use this group", { keys: d.keys.map(nameOf).join(", ") }) : t("Every gateway key may use this group");
      b.setAttribute("aria-label", `${t("Gateway keys")}: ${b.textContent}`);
      // a key bound, then deleted, stays listed until it is unpicked; when
      // the keys couldn't be read (null), it is only not known
      const gone = d.keys.filter((id) => !all.some((k) => k.id === id)).map((id) => ({ value: id, label: id, note: groups.gatewayKeys ? t("key deleted") : "" }));
      b.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key: "gatewayKey", label: "gateway key", value: "", menu: true, multi: true,
        options: [...all.map((k) => ({ value: k.id, label: k.name, note: k.off ? t("off") : k.masked || "" })), ...gone], picked: (v) => d.keys.includes(v), onPick: (v) => {
          if (!v) return;
          d.keys = d.keys.includes(v) ? d.keys.filter((x) => x !== v) : [...d.keys, v];
          drawKeys();
        } }, b, ev);
      const row = el("div", "rt-pickrow");
      row.append(b, infoTip(t("Bound to some keys, the group is theirs alone: any other gateway key neither sees it in its model list nor can use it. A request from this computer without a key still can.")));
      keysBox.replaceChildren(row);
    };
    drawKeys();

    // masking (1dwsdqwd2 on X): the group follows each member's provider
    // ("Send requests unmasked") and Settings, or is masked as Settings say
    // whichever provider it has, or is sent as written (Group.Redact)
    const redactLabel = el("label", "rt-gredact", t("Masking")), redactBox = el("div", "rt-gredact");
    const REDACT = { "": "Follow providers", on: "Always masked", off: "Sent as written" };
    const drawRedact = () => {
      const b = el("button", "rt-cond rt-gredact-b" + (d.redact ? " on" : ""));
      b.type = "button";
      b.append(el("span", "", t(REDACT[d.redact] || REDACT[""])));
      b.setAttribute("aria-label", `${t("Masking")}: ${b.textContent}`);
      b.onclick = (ev) => pickFrom("masking", b, ev, Object.entries(REDACT).map(([value, label]) => ({ value, label: t(label), note: d.redact === value ? "✓" : "" })), (v) => {
        d.redact = v === "on" || v === "off" ? v : "";
        drawRedact();
      }, d.redact);
      const row = el("div", "rt-pickrow");
      row.append(b, infoTip(t("Whether requests through this group are masked. Follow providers: each model's own setting, Send requests unmasked, decides. Always masked: as Settings say, even to a provider set to go unmasked. Sent as written: not masked, to every model in it. Masking turned off in Settings masks nothing.")));
      redactBox.replaceChildren(row);
    };
    drawRedact();

    // patterns: models found by their ids, now and as providers list new
    // ones (#766): after the models named, in the catalog's order, until
    // the user puts them in another; then each keeps its place, one gone
    // drops out and one new goes last
    function rematch() {
      const named = d.members.filter((x) => !d.matched.includes(x)), was = [...named, ...d.matched];
      const placed = d.members.some((x, i) => x !== was[i]);
      d.matched = matchedBy(d.match, named);
      d.members = placed ? [...d.members.filter((x) => named.includes(x) || d.matched.includes(x)), ...d.matched.filter((x) => !d.members.includes(x))] : [...named, ...d.matched];
      // a rule keeps the models still here; it goes with its last
      d.rules = d.rules.filter((r) => { setUses(r, rUses(r).filter((x) => d.members.includes(x))); return !!r.use; });
      d.fast = d.fast.filter((x) => d.members.includes(x));
      d.ultra = d.ultra.filter((x) => d.fast.includes(x));
      d.standard = d.standard.filter((x) => d.members.includes(x));
      d.off = d.off.filter((x) => d.members.includes(x));
    }
    const pbox = el("div", "fallback rt-pats");
    const plist = el("div", "fbl");
    const pin = keys(input(gEdit.patDraft || "", t("e.g. openrouter/*:free or re:…")));
    pin.oninput = () => { if (gEdit) gEdit.patDraft = pin.value; };
    const pAdd = el("button", "text", t("Add pattern"));
    const drawPats = () => {
      plist.replaceChildren(...d.match.map((p) => {
        const row = el("div", "fbrow"), n = patternCount(p);
        const c = el("span", "n");
        c.append(el("code", "", p), el("small", "", patternWords(n)));
        if (!n) row.classList.add("none");
        const rm = el("button", "text", t("Remove"));
        rm.onclick = () => { d.match = d.match.filter((x) => x !== p); rematch(); drawPats(); draw(); drawRules(); };
        row.append(c, el("span", "grow"));
        // one that matches nothing: the one its writer most likely meant
        // (provider.PatternMeant), in its place at a click
        const meant = !n && patternSaid(p)?.meant;
        if (meant) {
          const use = el("button", "text", t("Use {value}", { value: meant }));
          use.onclick = () => { d.match = [...new Set(d.match.map((x) => x === p ? meant : x))]; redrawPats(); };
          row.append(use);
        }
        row.append(rm);
        return row;
      }));
    };
    const meantWords = (typed, kept) => t("Patterns match the whole provider/model id, so {typed} matched nothing; added as {kept}", { typed, kept });
    const refusal = (p, why) => why === "id" ? t("A pattern has a * in it, or starts with re:") : t("{pattern} is not a regular expression magpie can read", { pattern: p });
    const redrawPats = () => { rematch(); drawPats(); draw(); drawRules(); };
    // what was typed, as a pattern the group keeps; "" when it was taken
    // or there was none, an error said where it is seen otherwise. The
    // gateway's word on it (askPatterns) decides: one this file reads is
    // taken at once and set right when it comes, one it can't waits for
    // it (null meanwhile), and then runs after, once it is taken.
    const addPattern = (after) => {
      const typed = pin.value.trim();
      if (!typed) return "";
      const said = patternSaid(typed);
      if (said?.refused) return status(refusal(cleanPattern(typed), said.refused), "warn"), null;
      if (said?.meant) status(meantWords(said.clean, said.meant), "ok", 6000);
      const p = said ? said.meant || said.clean : cleanPattern(typed);
      if (!said) {
        const local = !isPattern(p) ? "id" : !patternTest(p) ? "regexp" : "";
        askPatterns([typed]).then(() => {
          if (gEdit?.draft !== d) return;
          const s = patternSaid(typed);
          if (!local) { // taken as p: the gateway's models, its form or its refusal
            if (!s || !d.match.includes(p)) return;
            d.match = s.refused ? d.match.filter((x) => x !== p) : [...new Set(d.match.map((x) => x === p ? s.meant || s.clean : x))];
            if (s.meant) status(meantWords(s.clean, s.meant), "ok", 6000);
            if (s.refused) {
              status(refusal(p, s.refused), "warn");
              if (!pin.value.trim()) pin.value = typed, gEdit.patDraft = typed; // back in the box, to be set right
            }
            return redrawPats();
          }
          if (pin.value.trim() !== typed) return;
          if (!s) return status(refusal(p, local), "warn"); // no word from it: this file's stands
          if (addPattern() === "") after?.();
        });
        if (local) return null;
      }
      if (p && !d.match.includes(p)) d.match.push(p);
      if (gEdit) gEdit.patDraft = "";
      pin.value = "";
      redrawPats();
      return "";
    };
    pAdd.onclick = () => { addPattern(); };
    pin.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") addPattern(); else if (e.key === "Escape") cancelGroup(); };
    // the patterns it has, as the gateway reads them: a count and models
    // this file's RegExp reads otherwise are set right
    askPatterns(d.match).then((got) => { if (got && gEdit?.draft === d) redrawPats(); });
    const padd = el("div", "rt-patadd");
    padd.append(pin, pAdd);
    pbox.append(plist, padd);
    drawPats();
    const pw = el("div");
    pw.append(pbox, el("div", "hint", t("Every model a pattern matches is in the group, now and as providers list new ones, after the models above: * is any run of characters in provider/model, re: starts a regular expression.")),
      el("div", "hint", t("free: before a pattern keeps the models the last catalog marked free, as in free:workbuddy/*. It is the catalog's flag, not a promise of no charge.")));
    // what few change — patterns, the lists, routing, the waits, the
    // window, how long a conversation stays, reasoning — folded under
    // Advanced below the rules, as a provider's editor folds its own (the
    // owner: the form was too much at once). Open when one of them is set,
    // or as it was left while this group is being edited
    const advOf = gEdit;
    const [adv, advIn] = advFold({ cls: "advanced rt-gadv", editor: true, keep: (open) => { advOf.adv = open; }, open: gEdit.adv ?? !!(listedOf() || d.match.length || d.unlists || d.routing || d.sink === "sink" || d.sink === "" || d.waitFull || d.firstToken || d.patience || Object.keys(d.caps).length || d.context || d.compact || d.output || d.affinity || d.review || d.effort || d.speed || d.classifyPrompt || d.classifyImage || d.levels?.length || d.keys.length || d.redact) });
    // the id agents are given for it in a case of the user's own
    // (煮酒 on Discord: GLM-5.3-Flash for glm-5.3-flash), as a model's
    // Listed as is in its settings; a group magpie found is listed by
    // its model's id
    if (!g?.auto && !(g?.id || "").startsWith("auto-")) {
      const listedIn = keys(input(d.listedAs || "", idOf()));
      listedIn.classList.add("rt-glisted");
      listedIn.spellcheck = false;
      listedIn.maxLength = 100; // provider.listedLongest
      listedIn.oninput = () => { d.listedAs = listedIn.value; showId(); sayLabel(); };
      advIn.append(el("label", "", t("Listed as")), listedIn);
    }
    advIn.append(el("label", "", t("Patterns")), pw);
    // its models in the lists agents see too, or the group alone (#1783)
    const listHint = el("div", "hint", t(LIST_HINT[d.unlists ? "unlists" : ""])), listW = el("div");
    const listPick = segs(LIST_OPTS.map(([id, n]) => [id, t(n)]), d.unlists ? "unlists" : "", (v) => { d.unlists = v === "unlists"; listHint.textContent = t(LIST_HINT[v]); sayLabel(); });
    listPick.classList.add("list-pick");
    listW.append(listPick, listHint);
    advIn.append(el("label", "", t("Model lists")), listW);

    const gHint = (v) => GROUP_HINT[v] ? t(GROUP_HINT[v]) : MODES[v] || !v ? t(GROUP_HINT[""]) : modeOf(v)[1];
    const rHint = el("div", "hint", gHint(d.routing));
    // In turn drawn under its words, as Stays has it (app.js drawRotFig)
    const rFig = el("div", "rot-wrap");
    const drawFig = () => drawRotFig(rFig, d.routing === "rotate", d.affinity || "");
    drawFig();
    const rw = el("div");
    // where requests would go now, by the routing picked (humorce on
    // Discord): the gateway's own plan of the draft, dry (groups/plan)
    // the account put first in the saved group (Group.First): a click on
    // a row of the plan puts its account there, and on that one again
    // lets the group's order go first (jumpInGroup). Saved at once, apart
    // from the draft, as a Manual group's pick is on its card
    const firstNow = () => (g && !g.auto && groups?.groups.find((x) => x.id === g.id)?.first) || "";
    const jumpTo = g && !g.auto ? (r) => jumpInGroup(g.id, planAccount(r), (r.kind !== "provider" && r.who ? whoOnly(r) : "") || r.name || r.provider) : null;
    const gPlan = groupPlanBox(() => ({ id: idOf(), name: d.name.trim() || idOf(), members: namedOf(d), placed: d.members, match: d.match, routing: d.routing, pick: d.pick || "", first: firstNow(), off: d.off.filter((x) => d.members.includes(x)), fast: d.fast.filter((x) => d.members.includes(x)), speed: d.speed, standard: d.standard, weights: Object.fromEntries(Object.entries(d.weights).filter(([x, n]) => d.members.includes(x) && n > 1)), accounts: d.accounts.filter((a) => accountPids().includes(a.slice(0, a.indexOf("/")))), rules: d.rules.filter((r) => r.pause && !bareRule(r)) }), jumpTo);
    planSoon = gPlan.soon;
    gPlanRefresh = gPlan.refresh;
    rw.append(routingSegs(withJS(GROUP_ROUTE_OPTS, d.routing).map(([id, n, js]) => [id, t(n), , js]), d.routing, (v) => { d.routing = v; rHint.textContent = gHint(v); drawFig(); draw(); drawRules(); drawSink(); drawWaitFull(); }), rHint, rFig, gPlan.box);
    rw.append(el("div", "hint", t(GROUP_NEST)));
    advIn.append(el("label", "", t("Routing")), rw);
    // one rate limited with quota left: its place, or the back
    const kHint = el("div", "hint"), kw = el("div", "sink-wrap"), kLab = el("label", "", t("Rate limited"));
    // Default follows the setting for every group, under the list
    const drawSink = () => {
      const mode = d.sink ?? "def", def = mode === "def";
      const sinks = def ? groupDefaults().sink : mode === "sink";
      kHint.textContent = (def ? t("As set for every group under the list: {v}.", { v: t(SINK_OPTS[sinks ? 1 : 0][1]) }) + " " : "") + t(SINK_HINT[sinks ? "sink" : ""]);
      kLab.hidden = kw.hidden = !sinkable(d.routing);
    };
    const kPick = segs(G_SINK_OPTS.map(([id, n]) => [id, t(n)]), d.sink ?? "def", (v) => { d.sink = v; drawSink(); });
    kPick.classList.add("sink-pick");
    kw.append(kPick, kHint);
    advIn.append(kLab, kw);
    drawSink();
    // a member only at its requests at once: the next member asked, or
    // the request waits for it within its queue (Goodwu on Discord: the
    // next member's quota kept for other work). Manual has one member
    const wHint = el("div", "hint"), ww = el("div"), wLab = el("label", "", t("Member at its limit"));
    const drawWaitFull = () => {
      wHint.textContent = t(d.waitFull
        ? "When a member's requests at once are all out, the request waits for it, within its queue size and queue wait. The next member is asked once those run out, or once the member fails or rests."
        : "When a member's requests at once are all out, the request goes to the next member with room.");
      wLab.hidden = ww.hidden = d.routing === "manual";
    };
    ww.append(segs([["", t("Next member")], ["wait", t("Waits for it")]], d.waitFull ? "wait" : "", (v) => { d.waitFull = v === "wait"; drawWaitFull(); }), wHint);
    advIn.append(wLab, ww);
    drawWaitFull();
    // a member slow to begin its answer: waited for, or the next asked
    // or after as many minutes as the user types (Kismet Alan on Discord)
    const fHint = el("div", "hint"), fw = el("div", "ctx-wrap first-wrap");
    const firstIn = keys(input("", t("e.g. 5")));
    firstIn.classList.add("ctx-in", "first-in");
    firstIn.inputMode = "decimal";
    firstIn.setAttribute("aria-label", t("Minutes"));
    fHint.id = "groupFirstHint";
    firstIn.setAttribute("aria-describedby", fHint.id);
    const firstUnit = el("span", "first-unit", t("min"));
    const firstMins = (s) => String(+(s / 60).toFixed(2));
    let firstMode = G_FIRST_OPTS.some(([n]) => n === (d.firstToken || 0)) ? d.firstToken || 0 : "custom";
    if (firstMode === "custom") firstIn.value = firstMins(d.firstToken);
    let firstErr = "";
    const drawFirst = () => {
      firstIn.hidden = firstUnit.hidden = firstMode !== "custom";
      firstIn.setAttribute("aria-invalid", String(!!firstErr));
      const own = d.firstToken || 0, first = own || groupDefaults().firstToken;
      fHint.textContent = firstErr || (own ? "" : t("As set for every group under the list: {v}.", { v: firstWord(first) }) + " ") + (first > 0
        ? t("A member that hasn't begun answering after {n} — no text, reasoning or tool call yet — is let go and the next one asked, before any of it reaches the agent. Let go once, it doesn't rest; let go twice in a row, its model rests on that account, a minute and longer each time, until it answers again. The last one left is asked again once, on a new connection, then waited for. Only for streamed requests.", { n: took(first * 1000) })
        : t("Every member is waited for, however long it takes to begin answering."));
    };
    fw.append(segs([...G_FIRST_OPTS.map(([n, l]) => [n, t(l)]), ["custom", t("Custom")]], firstMode, (v) => {
      firstErr = "";
      firstMode = v;
      if (v !== "custom") d.firstToken = +v;
      else {
        // starts from what was picked, or 5 minutes from Wait
        d.firstToken = d.firstToken > 0 ? d.firstToken : 300;
        firstIn.value = firstMins(d.firstToken);
      }
      drawFirst();
      if (v === "custom") firstIn.focus();
    }), firstIn, firstUnit, fHint);
    firstIn.oninput = () => {
      const v = firstIn.value.trim().replace(",", ".");
      const n = /^\d+(?:\.\d+)?$/.test(v) ? Math.round(+v * 60) : 0;
      firstErr = n > 0 ? "" : t("{v} is not a number of minutes", { v: firstIn.value.trim() });
      if (n > 0) d.firstToken = n;
      drawFirst();
    };
    advIn.append(el("label", "", t("Slow to start")), fw);
    drawFirst();
    // every member busy at once: the agent told, or the members asked
    // again within a budget (#1418)
    const patHint = el("div", "hint"), patW = el("div");
    const drawPatience = () => {
      const own = d.patience || 0, pat = own || groupDefaults().patience;
      patHint.textContent = (own ? "" : t("As set for every group under the list: {v}.", { v: patienceWord(pat) }) + " ") + (pat < 0
      ? t("When every member has failed, the agent gets the last one's error at once.")
      : t("When every member has failed with an error that may pass — overloaded, unavailable, rate limited for a moment — and nothing of the reply has reached the agent, each is asked again after a pause, longer each time and never shorter than the vendor asks, for up to {n} more. A streaming agent is kept waiting meanwhile.", { n: patienceWord(pat) }));
    };
    patW.append(segs(G_PATIENCE_OPTS.map(([n, l]) => [n, t(l)]), d.patience || 0, (v) => { d.patience = +v; drawPatience(); }), patHint);
    advIn.append(el("label", "", t("Every member busy")), patW);
    drawPatience();
    // a model held to some of the group's requests at once (Group.Caps,
    // sloceanxc on X): picked here, its number set on its row
    const capsBox = el("div", "rt-greview rt-gcaps");
    drawCaps = () => {
      const capped = d.members.filter((id) => d.caps[id] > 0);
      const row = el("div", "rt-pickrow");
      if (capAsked && d.members.includes(capAsked)) {
        // the member picked, its number asked here, where the reader is
        const i = capInput(capAsked);
        row.append(el("span", "rt-gcaps-n", memberName(capAsked)), i);
        requestAnimationFrame(() => { if (i.isConnected) { i.focus({ preventScroll: true }); i.select(); } });
      } else {
        const b = el("button", "rt-cond rt-greview-b rt-gcaps-b" + (capped.length ? " on" : ""));
        b.type = "button";
        b.append(el("span", "", capped.length ? t(capped.length === 1 ? "1 model limited" : "{n} models limited", { n: capped.length }) : t("No limit")));
        b.setAttribute("aria-label", `${t("Requests at once")}: ${b.textContent}`);
        b.onclick = (ev) => pickFrom(t("Requests at once"), b, ev, d.members.map((id) => ({ value: id, label: memberName(id), note: d.caps[id] > 0 ? t("{n} at once", { n: d.caps[id] }) : t("No limit") })), (v) => {
          if (!d.members.includes(v)) return;
          capAsked = v;
          drawCaps();
        }, "");
        row.append(b);
      }
      row.append(infoTip(t("A model at its limit is full: as Member at its limit says, the request goes to the next model with room or waits for it. With every model at its limit, the request waits as for a full account.")));
      capsBox.replaceChildren(row);
    };
    drawCaps();
    advIn.append(el("label", "", t("Requests at once")), capsBox);
    // the window agents are told: the largest member's, the smallest's, or
    // one the user names (Mikan on Discord)
    const ctxHint = el("div", "hint"), ctxW = el("div", "ctx-wrap");
    const ctxIn = keys(input(d.context > 0 ? ctxShort(d.context).toLowerCase() : "", t("e.g. 200k")));
    ctxIn.classList.add("ctx-in");
    ctxIn.setAttribute("aria-label", t("Context window"));
    ctxHint.id = "groupContextHint";
    ctxIn.setAttribute("aria-describedby", ctxHint.id);
    const ctxOf = (id) => groups.models.find((x) => x.id === id)?.context || infoOf(id)?.context || 0;
    // the windows the gateway counts (provider.membersIn): a manual
    // group's pick alone, else every member not switched off, and a group
    // in it by every model it reaches (its windows). A switched-off 128K
    // member was still the smallest said here while agents were told the
    // 256K of the smallest one on (GokoShiki on Discord)
    const reached = () => d.routing === "manual" ? [d.members.includes(d.pick) ? d.pick : d.members[0]].filter(Boolean) : d.members.filter((id) => !d.off.includes(id));
    const winsOf = (id) => subOf(id) ? subOf(id).windows || [] : makesOf(id, g) ? [] : [ctxOf(id)];
    const ctxs = () => reached().flatMap(winsOf).filter((n) => n > 0);
    const ctxMode = () => d.context === -1 ? "smallest" : d.context > 0 ? "custom" : "largest";
    let ctxErr = "";
    drawCtx = () => {
      const ns = ctxs(), mode = ctxMode();
      ctxIn.hidden = mode !== "custom";
      ctxIn.setAttribute("aria-invalid", String(!!ctxErr));
      const big = ns.length ? Math.max(...ns) : 0, small = ns.length ? Math.min(...ns) : 0;
      ctxHint.textContent = ctxErr || (mode === "custom"
        ? t("Agents are told the group takes {n} tokens; a longer conversation still goes on to a member with room for it.", { n: (d.context || 0).toLocaleString(intlLang()) })
        : mode === "smallest"
          ? (small ? t("Agents are told {n} tokens, its smallest model's, so they compact before any member would turn the conversation away.", { n: small.toLocaleString(intlLang()) }) : t("Agents are told its smallest model's window, so they compact before any member would turn the conversation away."))
          // members whose windows differ (windy on Discord: a 1M group
          // with a 128K member) are named with the length that skips them,
          // by provider too, as one model's members differ by it alone
          : small && small < big ? t("Agents are told {n} tokens, its largest model's; a conversation longer than {m} skips {who} for a member with room for it.", { n: big.toLocaleString(intlLang()), m: small.toLocaleString(intlLang()), who: reached().filter((id) => winsOf(id).includes(small)).map((id) => memberLabel(g || {}, id)).join(", ") })
          : (big ? t("Agents are told {n} tokens, its largest model's; a conversation too long for one member goes on to one with room for it.", { n: big.toLocaleString(intlLang()) }) : t("Agents are told its largest model's window; a conversation too long for one member goes on to one with room for it.")));
    };
    const CTX_OPTS = [["largest", "Largest model's"], ["smallest", "Smallest model's"], ["custom", "Custom"]];
    ctxW.append(segs(CTX_OPTS.map(([id, n]) => [id, t(n)]), ctxMode(), (v) => {
      ctxErr = "";
      if (v === "largest") d.context = 0;
      else if (v === "smallest") d.context = -1;
      else { const ns = ctxs(); d.context = d.context > 0 ? d.context : (ns.length ? Math.min(...ns) : 200000); ctxIn.value = ctxShort(d.context).toLowerCase(); }
      drawCtx();
      if (v === "custom") ctxIn.focus();
    }), ctxIn, ctxHint);
    ctxIn.oninput = () => {
      const m = ctxIn.value.trim().toLowerCase().replace(/_/g, "").match(/^(\d+(?:\.\d+)?)\s*([km]?)$/);
      const n = m ? Math.round(+m[1] * (m[2] === "k" ? 1e3 : m[2] === "m" ? 1e6 : 1)) : 0;
      ctxErr = n > 0 ? "" : t("{v} is not a length of tokens like 200k or 1m", { v: ctxIn.value.trim() });
      if (n > 0) d.context = n;
      drawCtx();
    };
    advIn.append(el("label", "", t("Context window")), ctxW);
    drawCtx();
    // where agents compact in this group (NovaStudiosss on X): the size
    // here, else the smallest member's, as a provider's model sets it
    const cmpIn = keys(input(d.compact > 0 ? ctxShort(d.compact).toLowerCase() : "", t("Default")));
    cmpIn.classList.add("cmp-in");
    cmpIn.setAttribute("aria-label", t("Compact at"));
    const cmpHint = el("div", "hint"), cmpNote = el("div", "hint"), cmpW = el("div");
    cmpHint.id = "groupCompactHint";
    cmpHint.hidden = true;
    cmpNote.id = "groupCompactNote";
    cmpIn.setAttribute("aria-describedby", cmpHint.id);
    let cmpErr = "";
    const drawCmp = () => {
      if (cmpErr || d.compact > 0) { cmpNote.hidden = true; cmpNote.textContent = ""; return; }
      const codexOwn = prefs?.agentCompacts?.codex;
      const fixed = codexOwn ? (!codexOwn.full ? (codexOwn.at || 272000) : 0) : (!prefs?.fullContext && prefs?.compactAt > 0 ? prefs.compactAt : 0);
      if (fixed > 0) {
        cmpNote.textContent = t("Default currently follows Long conversations ({n}); enter a size here to override it for this group.", { n: fixed.toLocaleString(intlLang()) });
      } else if (d.context > 0) {
        cmpNote.textContent = t("Default follows this group's Context window ({n}), unless a member sets a lower Compact at.", { n: d.context.toLocaleString(intlLang()) });
      } else {
        cmpNote.textContent = t("Default uses the smallest member's Compact at, else Long conversations; enter a size here to override both.");
      }
      cmpNote.hidden = false;
    };
    const prevDrawCtx = drawCtx;
    drawCtx = () => { prevDrawCtx(); drawCmp(); };
    cmpIn.oninput = () => {
      const v = cmpIn.value.trim().toLowerCase().replace(/_/g, ""), m = v.match(/^(\d+(?:\.\d+)?)\s*([km]?)$/);
      const n = m ? Math.round(+m[1] * (m[2] === "k" ? 1e3 : m[2] === "m" ? 1e6 : 1)) : 0;
      cmpErr = !v || n > 0 ? "" : t("{v} is not a length of tokens like 200k or 1m", { v: cmpIn.value.trim() });
      cmpIn.setAttribute("aria-invalid", String(!!cmpErr));
      cmpHint.textContent = cmpErr;
      cmpHint.hidden = !cmpErr;
      if (!v) d.compact = 0;
      else if (n > 0) d.compact = n;
      drawCmp();
    };
    drawCmp();
    cmpW.append(cmpIn, cmpHint, cmpNote);
    advIn.append(el("label", "", t("Compact at")), cmpW);
    // the reply limit agents are told (Group.Output): its members' longest,
    // read beside the window, else the one the user names (辰林鸭 on
    // Discord: Antigravity's swarm needs it under the window)
    const outIn = keys(input(d.output > 0 ? ctxShort(d.output).toLowerCase() : "", t("Default")));
    outIn.classList.add("out-in");
    outIn.setAttribute("aria-label", t("Max output"));
    const outHint = el("div", "hint"), outW = el("div");
    outHint.id = "groupOutputHint";
    outHint.hidden = true;
    outIn.setAttribute("aria-describedby", outHint.id);
    let outErr = "";
    outIn.oninput = () => {
      const v = outIn.value.trim().toLowerCase().replace(/_/g, ""), m = v.match(/^(\d+(?:\.\d+)?)\s*([km]?)$/);
      const n = m ? Math.round(+m[1] * (m[2] === "k" ? 1e3 : m[2] === "m" ? 1e6 : 1)) : 0;
      outErr = !v || n > 0 ? "" : t("{v} is not a length of tokens like 200k or 1m", { v: outIn.value.trim() });
      outIn.setAttribute("aria-invalid", String(!!outErr));
      outHint.textContent = outErr;
      outHint.hidden = !outErr;
      if (!v) d.output = 0;
      else if (n > 0) d.output = n;
    };
    outW.append(outIn, outHint);
    advIn.append(el("label", "", t("Max output")), outW);
    const aHint = el("div", "hint", t(AFF_HINT[d.affinity] || AFF_HINT[""]));
    const aw = el("div");
    // a strict conversation whose key or account has left the group:
    // routed anew, or refused for the agent to start a new one
    // (Group.NoReroute, Anifalak on Discord). Strict's alone
    const goneLab = el("label", "", t("Account gone")), goneW = el("div");
    goneW.append(segs([["", t("Route anew")], ["refuse", t("Refuse it")]], d.noReroute ? "refuse" : "", (v) => { d.noReroute = v === "refuse"; }));
    const drawGone = () => { goneLab.hidden = goneW.hidden = d.affinity !== "strict"; };
    drawGone();
    aw.append(segs(AFF_OPTS.map(([id, n]) => [id, t(n)]), d.affinity, (v) => { d.affinity = v; aHint.textContent = t(AFF_HINT[v] || AFF_HINT[""]); drawGone(); drawFig(); }), aHint);
    advIn.append(el("label", "", t("Stays")), aw, goneLab, goneW);
    // the member that reviews the others' final answers before the agent
    // has them (Group.Review): for a group of weak models, off unless
    // picked, since a reviewed answer can't stream
    const reviewBox = el("div", "rt-greview");
    drawReview = () => {
      const on = d.members.length > 1 && d.members.includes(d.review) ? d.review : "";
      const b = el("button", "rt-cond rt-greview-b" + (on ? " on" : ""));
      b.type = "button";
      if (on) b.append(memberIcon(on));
      b.append(el("span", "", on ? memberName(on) : t("Off")));
      b.setAttribute("aria-label", `${t("Review")}: ${b.textContent}`);
      b.onclick = (ev) => pickFrom("review", b, ev, [{ value: "", label: t("Off"), note: on ? "" : "✓" }, ...d.members.map((id) => ({ value: id, label: memberName(id), note: on === id ? "✓" : "" }))], (v) => {
        d.review = d.members.includes(v) ? v : "";
        drawReview();
      }, on);
      const row = el("div", "rt-pickrow");
      row.append(b, infoTip(t("When another member ends a turn of work, three or more tool calls, with its answer, this model checks the answer before the agent has it, once a turn, and answers again itself if it finds it wrong or unfinished. A turn that runs to thirty steps is also checked once for going in circles, and taken over the same way. Those answers don't stream, so it is for a group of weaker models.")));
      reviewBox.replaceChildren(row);
    };
    drawReview();
    advIn.append(el("label", "rt-greview", t("Review")), reviewBox);
    // which gateway keys may use it, and masking: set by few, so under
    // Advanced with the rest (the owner, 11-12)
    advIn.append(keysLabel, keysBox, redactLabel, redactBox);

    // rules: which member a turn goes to first, by what the request shows.
    // A rule reads as one line, a sentence: the conditions it has, then →
    // and the model. A condition that isn't set isn't drawn at all; the
    // quiet + beside them adds one from the app's menu, and a set one is
    // taken off with its ×. A new rule starts as an intent, the common case
    // (the owner, 10-14: every rule showed all ten conditions, empty —
    // "用户要输入、填写这么多东西，太恐怖了"; CherryL1quor on X took Jev for
    // the effort alone while the intent sat among the others).
    const RULE_PAUSE = "M6 4.5v7M10 4.5v7", RULE_SEND = "M3 8h9M8.5 4.5 12 8l-3.5 3.5", RULE_EFFORT = "M3 11.5a5 5 0 0 1 10 0M8 11.5l2.5-3.5";
    const rbox = el("div", "fallback rt-rules");
    const rlist = el("div", "fbl");
    const rAdd = el("button", "rt-gadd");
    rAdd.append(svg(PLUS, 11, 1.8), el("span", "", t("Add a rule")));
    const RULES_TIP = "Checked top first when you send a message: the first that matches sends that turn to its model first; the rest stay behind it if it fails. A turn under way is never moved.";
    const rTip = infoTip(t(RULES_TIP));
    // with no rule yet, an example of the split asked for most (mr_coffee0083:
    // one model to think, others to write code), added as a rule to edit
    const rTry = el("button", "text rt-try", t("Add an example rule"));
    rTry.type = "button";
    const rAdds = el("div", "rt-gadds");
    rAdds.append(rAdd, rTip, rTry);
    const rHint2 = el("div", "hint");
    // the conditions opened on each rule while the editor is open: one just
    // added, or emptied while typing, stays in its place until it is taken
    // off, rather than vanishing under the cursor
    const opened = new WeakMap();
    const openedOf = (r) => { let s = opened.get(r); if (!s) opened.set(r, s = new Set()); return s; };
    // the condition to open once the rules are drawn: {r, k}
    let focusCond = null;
    // a rule with nothing to match by can't be saved (provider.cleanRules
    // refuses it too): one Save refused for it says so under it, with the
    // way out, until it has a condition or is removed
    const bareRule = (r) => r.pause ? !condSet(r, "time") && !condSet(r, "agents") && !r.folders?.length && !r.exceptFolders?.length
      : !COND_KINDS.some(([k]) => condSet(r, k));
    const refused = new WeakSet();
    // what a rule can hold, in the order a rule reads: [kind, its name in
    // the menu, whether a pause takes it]. A pause holds by hours, days,
    // agents and folders only: the others are about a request, and a pause
    // keeps the model out of every one.
    const COND_KINDS = [
      ["intent", "asks for", false],
      ["message", "Message text", false],
      ["system", "System prompt text", false],
      ["last", "Last user message", false],
      ["tokens", "Conversation length", false],
      ["images", "has an image", false],
      ["effort", "Reasoning level", false],
      ["compact", "compacting", false],
      ["agents", "Agents", true],
      ["subagent", "Subagent", false],
      ["folders", "in folder", true],
      ["exceptFolders", "not in folder", true],
      ["time", "Hours and days", true],
    ];
    // the field of a kind's conditions in the rule's where
    const KIND_FIELD = { tokens: "tokens", effort: "effort", agents: "agent", subagent: "subagent", message: "message", system: "system", last: "last" };
    const keepWhere = (c) => c.field === "subagent" || (String(c.value ?? "").trim() && !(c.field === "tokens" && !(+c.value > 0)));
    const condSet = (r, k) => {
      const c = KIND_FIELD[k] && whereOf(r, KIND_FIELD[k]);
      if (c && keepWhere(c)) return true;
      return k === "time" ? !!(r.time && (r.time.from || r.time.to || r.time.days?.length))
        : !(k in condNone) ? false : Array.isArray(r[k]) ? r[k].length > 0 : !!r[k];
    };
    // a condition taken off is the value saved for none, as before
    const condNone = { intent: "", tokens: 0, images: false, effort: "", compact: false, agents: [], folders: [], exceptFolders: [], time: null };
    const addCond = (r, k) => {
      // a new rule's intent box left empty gives way to the condition
      // picked instead (MinglunZhu on X: hours took an × and a +)
      if (k !== "intent" && !r.intent?.trim()) openedOf(r).delete("intent");
      openedOf(r).add(k);
      if (k === "images" || k === "compact") r[k] = true;
      if (k === "subagent") setWhere(r, "subagent", { op: "is" });
      if (TEXT_FIELDS.includes(k) && !whereOf(r, k)) setWhere(r, k, { op: "contains", value: "" });
      if (k === "intent" && !d.classifier && deciders.length) d.classifier = deciders[0].id;
      focusCond = { r, k };
      drawRules();
    };
    const dropCond = (r, k) => {
      openedOf(r).delete(k);
      // the pill's own: the rule's field when it is set, else the field's
      // first condition (one more, from the CLI, keeps its own pill)
      const own = k in condNone && (Array.isArray(r[k]) ? r[k].length > 0 : !!r[k]);
      if (k in condNone) r[k] = Array.isArray(condNone[k]) ? [] : condNone[k];
      if (KIND_FIELD[k] && !own) setWhere(r, KIND_FIELD[k], null);
      focusCond = { r, k: "+" };
      drawRules();
    };
    // a text box as wide as what is in it (or its placeholder), measured
    // in the box's own font (a phone's page sets inputs at 16px), between
    // 6 and 44 columns; a box not yet on the page is measured once it is
    const fitCanvas = document.createElement("canvas").getContext("2d");
    const fitBox = (b) => {
      const s = b.value || b.placeholder || "";
      const cs = getComputedStyle(b.isConnected ? b : document.body);
      fitCanvas.font = `${b.isConnected ? cs.fontSize : "12px"} ${cs.fontFamily}`;
      const w = Math.ceil(fitCanvas.measureText(s).width) + 8; // its 2px sides, and room for the caret so the text never scrolls in its box
      b.style.width = `clamp(6ch, ${w}px, 44ch)`;
      if (!b.isConnected) requestAnimationFrame(() => { if (b.isConnected) fitBox(b); });
    };
    // moveRule puts the rule at `from` at `to` and keeps the keyboard on
    // the same control of the moved rule (its handle, or its ⋯)
    const moveRule = (from, to, keep) => {
      if (to < 0 || to >= d.rules.length || to === from) return;
      d.rules.splice(to, 0, d.rules.splice(from, 1)[0]);
      drawRules();
      if (keep) rlist.querySelectorAll(keep)[to]?.focus({ preventScroll: true });
    };
    // ruleHandle is a rule's number, which is also its handle (monkeyin_92
    // on X): drag it to move the rule, or Alt+↑/↓ from the keyboard, as a
    // model's number does; Move up and down stay under ⋯. The grip shows
    // only on hover.
    const ruleHandle = (i, row) => {
      const b = el("button", "i ag-handle rt-rhandle", String(i + 1));
      b.type = "button";
      b.dataset.at = i;
      b.setAttribute("aria-label", t("Move rule {n}", { n: i + 1 }));
      b.title = t("Drag to reorder · Alt+↑/↓ to move");
      b.onkeydown = (e) => {
        if (!e.altKey || (e.key !== "ArrowUp" && e.key !== "ArrowDown")) return;
        e.preventDefault();
        e.stopPropagation();
        moveRule(i, i + (e.key === "ArrowUp" ? -1 : 1), ".rt-rhandle");
      };
      b.onclick = (e) => { e.stopPropagation(); delete b.dataset.dragged; };
      b.onpointerdown = (e) => {
        if (groupArranging) return;
        const rows = [...rlist.children].filter((r) => r.classList.contains("rt-rule"));
        groupArranging = dragRows(e, b, row, rlist, rows, (to) => moveRule(i, to), () => {}, arranged);
      };
      return b;
    };
    // fitConds: the widest rule's conditions, measured, as every rule's
    // (--rt-condw), so each rule's → starts at one x. Measured each under
    // its own fit-content(50%), with the width before taken off; told a
    // frame after a rule's conditions or the list change size, or a
    // condition is typed into (narrower, a rule held at the width before
    // tells nothing)
    let condsSoon = 0;
    const fitConds = () => {
      condsSoon = 0;
      if (!rlist.offsetWidth) return;
      rlist.style.removeProperty("--rt-condw");
      const w = Math.max(0, ...[...rlist.querySelectorAll(":scope > .rt-rule > .rt-line.when")].map((x) => x.getBoundingClientRect().width));
      // up to the layout's 1/64px, so the widest rule's conditions don't wrap
      if (w) rlist.style.setProperty("--rt-condw", Math.ceil(w * 64) / 64 + "px");
    };
    const fitCondsSoon = () => { if (!condsSoon) condsSoon = requestAnimationFrame(fitConds); };
    const condsSeen = new ResizeObserver(fitCondsSoon);
    rlist.addEventListener("input", fitCondsSoon);
    const drawRules = () => {
      drawCtx(); // the members' windows changed with them
      rlist.replaceChildren();
      // the rules drawn before are let go, not watched on while unseen
      condsSeen.disconnect();
      condsSeen.observe(rlist);
      rAdd.hidden = rTip.hidden = d.members.length < 2;
      const none = d.members.length > 1 && d.routing !== "manual" && !d.rules.length;
      rTry.hidden = !none;
      // only what holds the rules back is said in a line: how they work is
      // under the ⓘ beside Add a rule
      rHint2.textContent = d.members.length < 2 ? t("With two models or more, a rule can send some turns to one of them first.")
        : d.routing === "manual" ? t("The rules wait while you pick the model by hand.")
        : none ? (d.routing ? t("No rules: the members go by the routing set under Advanced, {mode}; if one fails, the next takes over.", { mode: t((GROUP_ROUTE_OPTS.find((o) => o[0] === d.routing) || ["", d.routing])[1]) })
          : t("No rules: Quota first, which doesn't judge how hard a task is. The member whose allowance renews soonest goes first, ties in the listed order; if it fails, the next takes over.")) : "";
      rHint2.hidden = !rHint2.textContent;
      let focus = null;
      d.rules.forEach((r, i) => {
        const row = el("div", "rt-rule" + (r.pause ? " pause" : ""));
        const line = el("div", "rt-line when");
        const shown = (k, pauses) => (pauses || !r.pause) && (condSet(r, k) || openedOf(r).has(k));
        const kinds = COND_KINDS.filter(([k, , p]) => shown(k, p)).map(([k]) => k);
        const mine = focusCond?.r === r ? focusCond.k : null;
        // the where conditions a pill shows; any other is drawn on its own
        const inPill = new Set();
        // how a pill compares (aipha2025 on X), picked in the app's menu
        const opBtn = (text, options, value, onPick) => {
          const b = el("button", "rt-op", text);
          b.type = "button";
          b.setAttribute("aria-haspopup", "menu");
          b.onclick = (ev) => { ev.stopPropagation(); pickFrom("rule-op", b, ev, options, onPick, value()); };
          return b;
        };
        // a set condition in its pill, and the × that takes it off
        const wrap = (k, ...els) => {
          openedOf(r).add(k); // emptied, it stays until its × takes it off
          const w = el("span", "rt-c");
          w.dataset.k = k;
          const x = el("button", "rt-cx");
          x.type = "button";
          x.title = t("Remove condition");
          x.setAttribute("aria-label", x.title);
          x.append(svg(CROSS, 8, 2));
          x.onclick = (e) => { e.stopPropagation(); dropCond(r, k); };
          w.append(...els, x);
          line.append(w);
        };
        // intent: what the message asks for, as the classifier judges it.
        // Told in a sentence, so it is shown whole: the box is as wide as
        // what is in it and wraps onto more lines where the line ends
        // (a hidden copy of the text sizes it), never cut off
        if (kinds.includes("intent")) {
          const it = el("span", "rt-cond in" + (r.intent ? " on" : ""));
          it.onclick = (e) => { if (e.target === it || e.target.tagName === "SPAN") ii.focus(); };
          const grow = el("span", "rt-grow");
          const ii = el("textarea");
          ii.rows = 1; ii.cols = 1; // sized by the copy of its words, not by columns
          ii.value = r.intent || "";
          ii.placeholder = t("what it asks for, e.g. writing tests");
          ii.spellcheck = false;
          ii.autocomplete = "off";
          ii.maxLength = 200;
          const size = () => { grow.dataset.v = ii.value || ii.placeholder; };
          ii.oninput = () => {
            // one line of words: a pasted line break is a space
            if (/[\r\n]/.test(ii.value)) { const at = ii.selectionStart; ii.value = ii.value.replace(/\r?\n|\r/g, " "); ii.setSelectionRange(at, at); }
            r.intent = ii.value; it.classList.toggle("on", !!r.intent.trim());
            size(); warn();
            // Jev, when there is one, as the effort picked per turn takes it
            if (r.intent.trim() && !d.classifier && deciders.length) d.classifier = deciders[0].id;
            drawClassifier();
          };
          ii.onkeydown = (e) => {
            e.stopPropagation();
            if (e.key === "Enter") e.preventDefault(); // nothing to break the line for
          };
          size();
          grow.append(ii);
          it.append(el("span", "", t("asks for")), grow);
          wrap("intent", it);
          if (mine === "intent") focus = () => ii.focus({ preventScroll: true });
        }
        // the message's own words, as the user wrote them when the turn
        // began: contains, doesn't contain, starts with, or a pattern
        // a text of the request: the user's words as the turn began; or,
        // as the agent sent them (SucroseMoE on X: a harness's title or
        // compaction call told by its prompt, no model asked), a block of
        // its system prompt, or a text of its last user message
        for (const [k, cls, name, tip, eg, egRe] of [
          ["message", "ms", "Message text", "The words the user wrote as the turn began, without what the agent adds to them; not case-sensitive", "e.g. run the tests", "^translate\\b"],
          ["system", "sy", "System prompt text", "Any block of the system prompt, as the agent sent it; not case-sensitive", "e.g. title", "^You are"],
          ["last", "lu", "Last user message", "Any text of the request's last user message, as the agent sent it, what the agent adds included; not case-sensitive", "e.g. summarize", "^Summarize"],
        ]) {
          if (!kinds.includes(k)) continue;
          const mc = whereOf(r, k) || (setWhere(r, k, { op: "contains", value: "" }), whereOf(r, k));
          inPill.add(mc);
          const ms = el("span", "rt-cond rt-tx " + cls);
          ms.onclick = (e) => { if (e.target === ms || e.target.tagName === "SPAN") mi.focus(); };
          ms.title = t(tip);
          const mi = input(mc.value || "", "");
          mi.maxLength = 500; // provider.MaxCondText
          const bad = () => { if (mc.op !== "matches") return false; try { new RegExp(mc.value); return false; } catch { return true; } };
          const look = () => {
            ms.classList.toggle("on", !!mc.value.trim());
            ms.classList.toggle("bad", bad());
            mi.placeholder = mc.op === "matches" ? egRe : t(eg);
            fitBox(mi);
          };
          const mo = opBtn(t(MESSAGE_OPS[mc.op] || mc.op), Object.entries(MESSAGE_OPS).map(([v, w]) => ({ value: v, label: t(w), note: v === "matches" ? t("regular expression, any case") : "" })), () => mc.op,
            (v) => { mc.op = v; mo.textContent = t(MESSAGE_OPS[v]); look(); warn(); });
          mi.oninput = () => { mc.value = mi.value; look(); warn(); };
          mi.onkeydown = (e) => e.stopPropagation();
          ms.append(el("span", "", t(name)), mo, mi);
          look();
          wrap(k, ms);
          if (mine === k) focus = () => mi.focus({ preventScroll: true });
        }
        // tokens: at least this long
        if (kinds.includes("tokens")) {
          // ≥ is the rule's own tokens, as before; >, < and ≤ a condition
          let tw = !r.tokens ? whereOf(r, "tokens") || null : null;
          if (tw) inPill.add(tw);
          const n = () => tw ? +tw.value || 0 : r.tokens;
          const tk = el("span", "rt-cond tk" + (n() ? " on" : ""));
          tk.onclick = (e) => { if (e.target === tk || e.target.tagName === "SPAN") ti.focus(); };
          const ti = input(n() ? String(n()) : "", "", "number");
          ti.min = "0"; ti.step = "1000";
          const setN = (v) => { if (tw) tw.value = v ? String(v) : ""; else r.tokens = v; tk.classList.toggle("on", !!v); };
          ti.oninput = () => { setN(Math.max(0, parseInt(ti.value, 10) || 0)); warn(); };
          ti.onkeydown = (e) => e.stopPropagation();
          const to = opBtn(TOKEN_OPS[tw?.op || "gte"], [
            { value: "gte", label: "≥" }, { value: "gt", label: ">" }, { value: "lt", label: "<" }, { value: "lte", label: "≤" },
          ], () => tw?.op || "gte", (op) => {
            const v = n();
            if (tw) r.where = r.where.filter((c) => c !== tw);
            tw = null;
            r.tokens = 0;
            if (op === "gte") r.tokens = v;
            else { tw = { field: "tokens", op, value: v ? String(v) : "" }; r.where = [...(r.where || []), tw]; inPill.add(tw); }
            to.textContent = TOKEN_OPS[op];
            warn();
          });
          tk.append(to, ti, el("span", "", t("tokens")));
          wrap("tokens", tk);
          if (mine === "tokens") focus = () => ti.focus({ preventScroll: true });
        }
        // images
        if (kinds.includes("images")) {
          const im = el("button", "rt-cond" + (r.images ? " on" : ""), t("has an image"));
          im.onclick = () => { r.images = !r.images; im.classList.toggle("on", r.images); warn(); };
          wrap("images", im);
          if (mine === "images") focus = () => im.focus({ preventScroll: true });
        }
        // reasoning
        if (kinds.includes("effort")) {
          // ≥ a level and "is on" are the rule's own effort, as before;
          // ≤, is and is not (off, on or a level) a condition
          let ew = !r.effort ? whereOf(r, "effort") || null : null;
          if (ew) inPill.add(ew);
          const cur = () => ew ? [ew.op, ew.value || ""] : r.effort === "on" ? ["is", "on"] : ["gte", r.effort || ""];
          const OPS = { gte: "≥", lte: "≤", is: "=", not: "≠" };
          const valName = (v) => v === "off" ? t("off") : v === "on" ? t("on") : v || t("any reasoning");
          const ef = el("span", "rt-cond ef");
          const set = (op, v) => {
            if (ew) r.where = r.where.filter((c) => c !== ew);
            ew = null;
            r.effort = "";
            if (v && op === "gte") r.effort = v;
            else if (v === "on" && op === "is") r.effort = "on";
            else if (v) { ew = { field: "effort", op, value: v }; r.where = [...(r.where || []), ew]; inPill.add(ew); }
            eo.textContent = OPS[op];
            ev.textContent = valName(v);
            ef.classList.toggle("on", !!v);
            warn();
          };
          const eo = opBtn(OPS[cur()[0]], [
            { value: "gte", label: "≥" }, { value: "lte", label: "≤" }, { value: "is", label: "=" }, { value: "not", label: "≠" },
          ], () => cur()[0], (op) => { const v = cur()[1]; set(op, (op === "gte" || op === "lte") && !EFFORTS.includes(v) ? "" : v); });
          const ev = opBtn(valName(cur()[1]), [], () => cur()[1], () => {});
          ev.onclick = (e) => {
            e.stopPropagation();
            const [op, v] = cur();
            pickFrom("reasoning", ev, e, [
              { value: "", label: t("any reasoning"), note: t("not a condition") },
              ...(op === "is" || op === "not" ? [{ value: "off", label: t("off"), note: t("reasoning off, or not asked for") }, { value: "on", label: t("on"), note: t("thinking or any effort level") }] : []),
              ...EFFORTS.map((x) => ({ value: x, label: x })),
            ], (x) => set(op, x), v);
          };
          ef.classList.toggle("on", !!cur()[1]);
          ef.append(el("span", "", t("reasoning")), eo, ev);
          wrap("effort", ef);
          if (mine === "effort") focus = () => { ev.focus({ preventScroll: true }); ev.onclick({ stopPropagation() {} }); };
        }
        // compacting: the agent summarizing its conversation (/compact),
        // which a cheaper, faster model can do
        if (kinds.includes("compact")) {
          const cp = el("button", "rt-cond" + (r.compact ? " on" : ""), t("compacting"));
          cp.title = t("The agent summarizes the conversation to go on in less room (Claude Code's /compact, Codex, OpenCode…): a cheaper, faster model can do it");
          cp.onclick = () => { r.compact = !r.compact; cp.classList.toggle("on", r.compact); warn(); };
          wrap("compact", cp);
          if (mine === "compact") focus = () => cp.focus({ preventScroll: true });
        }
        // agents: the ones magpie knows, the others it has heard from, and
        // any typed by the name the gateway gives a client it doesn't know
        // (raikyou on Discord: SillyTavern, one's own app)
        if (kinds.includes("agents")) {
          const clients = (state.clients || state.agents || []).map(ownNamed);
          // is one of them: the rule's own agents, as before; is none of
          // them: a condition, which a pause takes too
          let aw = !r.agents.length ? whereOf(r, "agent") || null : null;
          if (aw) inPill.add(aw);
          const listed = () => aw ? String(aw.value || "").split(",").filter(Boolean) : r.agents;
          const setListed = (xs) => { if (aw) aw.value = xs.join(","); else r.agents = xs; };
          const agentsName = () => listed().length ? listed().map((id) => clients.find((a) => a.id === id)?.name || id).join(", ") : t("any agent");
          const ag = el("button", "rt-cond" + (listed().length ? " on" : ""), agentsName());
          const notOf = () => aw?.op === "not" ? "not" : "is";
          const ao = el("button", "rt-cond on rt-aop", t(notOf() === "not" ? "agent is none of" : "agent is one of"));
          ao.type = "button";
          ao.setAttribute("aria-haspopup", "menu");
          ao.onclick = (ev) => { ev.stopPropagation(); pickFrom("rule-op", ao, ev, [
            { value: "is", label: t("agent is one of") }, { value: "not", label: t("agent is none of") },
          ], (op) => {
            const xs = [...listed()];
            if (aw) r.where = r.where.filter((c) => c !== aw);
            aw = null;
            r.agents = [];
            if (op === "is") r.agents = xs;
            else { aw = { field: "agent", op: "not", value: xs.join(",") }; r.where = [...(r.where || []), aw]; inPill.add(aw); }
            ao.textContent = t(op === "not" ? "agent is none of" : "agent is one of");
            warn();
          }, notOf()); };
          heard();
          ag.onclick = async (ev) => {
            ev.stopPropagation();
            const known = new Set(clients.map((a) => a.id));
            const others = [...(await heard()), ...listed()].filter((id, i, all) => !known.has(id) && all.indexOf(id) === i);
            const tick = (id) => listed().includes(id) ? "✓" : "";
            openPicker({ id: "", name: "", fields: [] }, { key: "rule", label: "agent", value: "", menu: true,
              placeholder: t("Filter, or type an agent's name…"),
              typed: (s) => { const id = uaName(s); return id && { value: id, label: id, note: t("the name its User-Agent begins with") }; },
              options: [
                { value: "", label: t("any agent"), note: t("not a condition") },
                ...clients.map((a) => ({ value: a.id, label: a.name, icon: a.icon, note: tick(a.id) })),
                ...others.map((id) => ({ value: id, label: id, icon: "generic", note: tick(id) || t("heard from in the last 30 days") })),
              ], onPick: (v) => {
                const xs = listed();
                setListed(!v ? [] : xs.includes(v) ? xs.filter((x) => x !== v) : [...xs, v]);
                ag.textContent = agentsName(); ag.classList.toggle("on", listed().length > 0); warn();
              } }, ag, ev);
          };
          // the way to compare sits apart from the agents' own button
          const aoBox = el("span", "rt-aopw");
          aoBox.append(ao);
          wrap("agents", aoBox, ag);
          if (mine === "agents") focus = () => { ag.focus({ preventScroll: true }); ag.onclick({ stopPropagation() {} }); };
        }
        // a subagent's turn, or the lead's: Claude Code and Codex say which
        // their requests are; any other agent's count as not a subagent's
        if (kinds.includes("subagent")) {
          const sc = whereOf(r, "subagent") || (setWhere(r, "subagent", { op: "is" }), whereOf(r, "subagent"));
          inPill.add(sc);
          const name = () => sc.op === "not" ? t("not sent by a subagent") : t("sent by a subagent");
          const sb = el("button", "rt-cond on rt-sub", name());
          sb.type = "button";
          sb.title = t("Claude Code and Codex say when a subagent sends a turn; any other agent's turns count as not a subagent's");
          sb.onclick = (ev) => pickFrom("rule-op", sb, ev, [
            { value: "is", label: t("sent by a subagent") }, { value: "not", label: t("not sent by a subagent"), note: t("the lead, or an agent that doesn't say") },
          ], (v) => { sc.op = v; sb.textContent = name(); warn(); }, sc.op);
          wrap("subagent", sb);
          if (mine === "subagent") focus = () => sb.focus({ preventScroll: true });
        }
        // folders: the project the agent works in, as it tells its model
        // (Cario0x on X), typed comma separated; a folder inside one counts
        if (kinds.includes("folders")) {
          const fd = el("span", "rt-cond fd" + (r.folders?.length ? " on" : ""));
          fd.onclick = (e) => { if (e.target === fd || e.target.tagName === "SPAN") fi.focus(); };
          const fi = input((r.folders || []).join(", "), "~/work/acme, ~/oss");
          fd.title = t("The agent works in one of these folders or a folder inside one, as it tells the model (Claude Code, Codex, OpenCode, Pi); an agent that doesn't say isn't matched");
          fi.oninput = () => { r.folders = fi.value.split(",").map((x) => x.trim()).filter(Boolean); fd.classList.toggle("on", r.folders.length > 0); fitBox(fi); warn(); };
          fi.onkeydown = (e) => e.stopPropagation();
          fitBox(fi);
          fd.append(el("span", "", t("in folder")), fi);
          wrap("folders", fd);
          if (mine === "folders") focus = () => fi.focus({ preventScroll: true });
        }
        // outside folders (#1606, Ti800): a model kept for the task in one
        // folder is paused for every other; an agent that doesn't say its
        // folder isn't known to be in one, so it counts as outside
        if (kinds.includes("exceptFolders")) {
          const xf = el("span", "rt-cond xf" + (r.exceptFolders?.length ? " on" : ""));
          xf.onclick = (e) => { if (e.target === xf || e.target.tagName === "SPAN") xi.focus(); };
          const xi = input((r.exceptFolders || []).join(", "), "~/big-task");
          xf.title = t("The agent works in none of these folders, nor a folder inside one, as it tells the model; an agent that doesn't say counts as outside them");
          xi.oninput = () => { r.exceptFolders = xi.value.split(",").map((x) => x.trim()).filter(Boolean); xf.classList.toggle("on", r.exceptFolders.length > 0); fitBox(xi); warn(); };
          xi.onkeydown = (e) => e.stopPropagation();
          fitBox(xi);
          xf.append(el("span", "", t("not in folder")), xi);
          wrap("exceptFolders", xf);
          if (mine === "exceptFolders") focus = () => xi.focus({ preventScroll: true });
        }
        // hours of the day, in the browser's time zone (a vendor's peak
        // hours, say): typed as 09:00 and 18:00, past midnight when the
        // second comes first; the days are picked like the agents, and
        // days alone are all day. Hours changed here are in this browser's
        // zone, saved with them; hours left alone keep theirs
        if (kinds.includes("time")) {
          const tm = el("span", "rt-cond tm");
          const tw = () => r.time || (r.time = { from: "", to: "", days: [] });
          // a change to the hours or days: they are now in this browser's zone
          const zoned = () => { const w = tw(), z = browserZone(); if (z) w.zone = z; return w; };
          const tFrom = input(r.time?.from || "", "09:00"), tTo = input(r.time?.to || "", "18:00");
          tm.title = t("The turn begins within these hours, in your time zone — a provider's peak-price hours sent to another, say");
          const zoneTag = el("span", "rt-zone");
          tm.onclick = (e) => { if (e.target === tm || e.target.tagName === "SPAN") (tFrom.value ? tTo : tFrom).focus({ preventScroll: true }); };
          const dayBtn = el("button", "rt-cond");
          const drawTime = () => {
            const w = r.time, from = clockOf(w?.from), to = clockOf(w?.to);
            tm.classList.toggle("on", !!(from && to));
            // a time typed that isn't one, once its field is left
            tm.classList.toggle("bad", [[tFrom, w?.from], [tTo, w?.to]].some(([b, v]) => v && !clockOf(v) && document.activeElement !== b));
            dayBtn.textContent = daysText(w?.days) || t("every day");
            dayBtn.classList.toggle("on", !!daysText(w?.days));
            // the zone the hours are in, when the server's clock is another
            zoneTag.textContent = w && (w.from || w.to || w.days?.length) ? zoneNote(w) : "";
            zoneTag.hidden = !zoneTag.textContent;
            zoneTag.title = zoneTag.textContent;
          };
          for (const [box, key] of [[tFrom, "from"], [tTo, "to"]]) {
            box.className = "clock";
            box.maxLength = 5;
            box.inputMode = "numeric";
            box.oninput = () => { zoned()[key] = box.value.trim(); drawTime(); warn(); };
            box.onblur = () => { const v = clockOf(box.value); if (v) { box.value = v; if (tw()[key] !== v) zoned()[key] = v; } drawTime(); warn(); };
            box.onkeydown = (e) => e.stopPropagation();
          }
          tm.append(el("span", "", t("from")), tFrom, el("span", "", t("to")), tTo);
          const presets = [["", "every day", []], ["weekdays", "weekdays", WEEK.slice(0, 5)], ["weekends", "weekends", WEEK.slice(5)]];
          dayBtn.onclick = (ev) => pickFrom("days", dayBtn, ev, [
            ...presets.map(([v, label, ds]) => ({ value: "=" + v, label: t(label), note: ds.length ? daysText(ds) : t("not a condition") })),
            ...WEEK.map((d) => ({ value: d, label: t(DAY_NAMES[d]), note: r.time?.days?.includes(d) ? "✓" : "" })),
          ], (v) => {
            const w = zoned();
            if (v.startsWith("=")) w.days = [...presets.find(([id]) => "=" + id === v)[2]];
            else w.days = w.days.includes(v) ? w.days.filter((x) => x !== v) : WEEK.filter((x) => x === v || w.days.includes(x));
            if (w.days.length === 7) w.days = [];
            drawTime(); warn();
          });
          drawTime();
          wrap("time", tm, dayBtn, zoneTag);
          if (mine === "time") focus = () => tFrom.focus({ preventScroll: true });
        }
        // a condition no pill shows (a second on one field, typed in the
        // CLI): said in words, and taken off by its ×
        for (const c of (r.where || []).filter((c) => !inPill.has(c) && (c.field === "subagent" || String(c.value ?? "").trim()))) {
          const w = el("span", "rt-c");
          const x = el("button", "rt-cx");
          x.type = "button";
          x.title = t("Remove condition");
          x.setAttribute("aria-label", x.title);
          x.append(svg(CROSS, 8, 2));
          x.onclick = (e) => { e.stopPropagation(); r.where = r.where.filter((o) => o !== c); focusCond = { r, k: "+" }; drawRules(); };
          w.append(el("span", "rt-cond on rt-more", whereText(c)), x);
          line.append(w);
        }
        // the quiet + that adds a condition: what the rule doesn't show yet,
        // in the app's menu; said in words while the rule has none
        const free = COND_KINDS.filter(([k, , p]) => (p || !r.pause) && !kinds.includes(k));
        if (free.length) {
          const add = el("button", "rt-addc" + (kinds.length ? "" : " wide"));
          add.type = "button";
          add.setAttribute("aria-haspopup", "menu");
          add.setAttribute("aria-label", t("Add a condition"));
          add.title = t("Add a condition");
          add.append(svg(PLUS, 11, 1.8));
          if (!kinds.length) add.append(el("span", "", t("Add a condition")));
          add.onclick = () => openProtoMenu(add, free.map(([k, name]) => ({ v: k, name, note: "" })), null, (k) => addCond(r, k), "Add a condition");
          line.append(add);
          if (mine === "+") focus = () => add.focus({ preventScroll: true });
        }
        // what it does, in a column of its own so every rule's → and model
        // line up down the list
        const then = el("div", "rt-line rt-then");
        then.append(el("span", "rt-arrow", "→"));
        then.lastChild.setAttribute("aria-hidden", "true");
        // the member it sends to
        // the members it sends to, in order (monkeyin_92 on X: one rule,
        // several models, not a rule each): the first goes first, the
        // next when it fails or rests, then the later rules' and the
        // group's others. A pause names one.
        const ub = el("span", "rt-line rt-uses");
        // moveUse puts the rule's model at `from` at `to`: the order it
        // saves is the order they are tried in. From the keyboard, the
        // keyboard stays on the moved chip.
        const moveUse = (from, to, keep) => {
          const next = rUses(r);
          if (to < 0 || to >= next.length || to === from) return;
          next.splice(to, 0, next.splice(from, 1)[0]);
          setUses(r, next);
          drawUse();
          warn();
          if (keep) ub.querySelectorAll(".rt-model")[to]?.focus({ preventScroll: true });
        };
        // where each chip stands in an order (dragCards' layout): flowed
        // from the line's start at its own width, wrapped where the line
        // ends, as the line lays them out
        const flowUses = (rects) => {
          const box = ub.getBoundingClientRect(), cs = getComputedStyle(ub);
          const gx = parseFloat(cs.columnGap) || 0, gy = parseFloat(cs.rowGap) || 0;
          const x0 = box.left + ub.clientLeft + (parseFloat(cs.paddingLeft) || 0);
          const x1 = box.left + ub.clientLeft + ub.clientWidth - (parseFloat(cs.paddingRight) || 0);
          const y0 = Math.min(...rects.map((q) => q.top));
          return (order) => {
            const at = [];
            let x = x0, y = y0, h = 0;
            for (const i of order) {
              const q = rects[i];
              if (x > x0 && x + q.width > x1 + .5) { x = x0; y += h + gy; h = 0; }
              at[i] = { left: x, top: y };
              x += q.width + gx;
              h = Math.max(h, q.height);
            }
            return at;
          };
        };
        const drawUse = () => {
          const uses = rUses(r);
          ub.replaceChildren();
          uses.forEach((u, k) => {
            const b = el("button", "rt-cond on rt-model");
            b.type = "button";
            const note = memberNote(u);
            b.append(memberIcon(u), el("span", "", note ? `${memberName(u)} · ${note}` : u));
            // another of the group's in its place, none the rule names
            // twice; a drag let go is not a pick
            b.onclick = (ev) => {
              if (b.dataset.dragged) { delete b.dataset.dragged; return; }
              pickFrom("member", b, ev, d.members.filter((id) => id === u || !uses.includes(id)).map((id) => { const s = subOf(id); return { value: id, label: memberName(id), note: memberNote(id), icon: s ? undefined : modelOf(id)?.icon, icons: s ? groupIcons(s) : undefined }; }),
                (v) => { const next = rUses(r); next[k] = v; setUses(r, next); drawUse(); warn(); }, u);
            };
            if (uses.length < 2) { ub.append(b); return; }
            const w = el("span", "rt-c rt-ud");
            // a rule's models are put in order by dragging a chip, or by
            // Alt+arrows from the keyboard (imwritingbugs on X: reordered
            // only by removing them and adding them again), as its rules
            // are by their numbers; the grip shows on hover
            b.title = t("Drag to reorder · Alt+arrow keys to move");
            b.setAttribute("aria-keyshortcuts", "Alt+ArrowLeft Alt+ArrowRight Alt+ArrowUp Alt+ArrowDown");
            b.onkeydown = (e) => {
              const step = { ArrowUp: -1, ArrowLeft: -1, ArrowDown: 1, ArrowRight: 1 }[e.key];
              if (!e.altKey || !step) return;
              e.preventDefault();
              e.stopPropagation();
              moveUse(k, k + step, true);
            };
            b.onpointerdown = (e) => {
              if (groupArranging) return;
              const chips = [...ub.children].filter((c) => c.classList.contains("rt-ud"));
              groupArranging = dragCards(e, b, w, ub, chips, (to) => moveUse(k, to), arranged, flowUses);
            };
            const x = el("button", "rt-cx");
            x.type = "button";
            x.title = t("Remove {name} from this rule", { name: memberName(u) });
            x.setAttribute("aria-label", x.title);
            x.append(svg(CROSS, 8, 2));
            x.onclick = (e) => { e.stopPropagation(); setUses(r, uses.filter((_, j) => j !== k)); drawUse(); warn(); ub.querySelector(".rt-model")?.focus({ preventScroll: true }); };
            w.append(b, x);
            ub.append(w);
          });
          const left = d.members.filter((id) => !uses.includes(id));
          if (r.pause || !left.length) return;
          const add = el("button", "rt-adduse");
          add.type = "button";
          add.setAttribute("aria-haspopup", "menu");
          add.title = t("Add a model it goes to next");
          add.setAttribute("aria-label", add.title);
          add.append(svg(PLUS, 11, 1.8));
          add.onclick = (ev) => pickFrom("member", add, ev, left.map((id) => { const s = subOf(id); return { value: id, label: memberName(id), note: memberNote(id), icon: s ? undefined : modelOf(id)?.icon, icons: s ? groupIcons(s) : undefined }; }),
            (v) => { setUses(r, [...rUses(r), v]); drawUse(); warn(); ub.querySelector(".rt-adduse")?.focus({ preventScroll: true }); });
          ub.append(add);
        };
        drawUse();
        const hint = el("span", "rt-rwarn");
        const need = el("div", "rt-rneed");
        const warn = () => {
          need.hidden = !(refused.has(r) && bareRule(r));
          need.textContent = need.hidden ? "" : t(r.pause ? "A pause needs hours, days, agents or folders. Add one with its +, or remove the rule from its ⋯ menu" : "This rule has no condition. Add one with its +, or remove the rule from its ⋯ menu");
          const bits = [], uses = rUses(r);
          if (r.pause) bits.push(t("left out of the group then: not tried, not a fallback"));
          // each model the rule names, by name when it names more than one
          for (const u of r.pause ? [] : uses) {
            const m = infoOf(u), of = (s) => bits.push(uses.length > 1 ? `${memberName(u)}: ${s}` : s);
            if (r.images && m && m.ready && !m.images) of(t("it doesn't take images"));
            if (r.tokens && m?.context && m.context < r.tokens) of(t("it takes {n} tokens", { n: m.context.toLocaleString(intlLang()) }));
            // a summary longer than it takes goes by the rule's next, the next rule, or the group
            if (r.compact && m?.context && d.members.some((id) => (infoOf(id)?.context || 0) > m.context)) of(t("longer conversations skip it: it takes {n} tokens", { n: m.context.toLocaleString(intlLang()) }));
          }
          const from = clockOf(r.time?.from), to = clockOf(r.time?.to);
          if (from && to && to < from) bits.push(t("runs past midnight, into the next day"));
          hint.textContent = bits.join(" · ");
        };
        warn();
        // what it does: send the turn there first, or keep the model out
        // of the group while the rule holds (John on Discord: a model
        // paused in its vendor's peak hours). Sending is the plain case and
        // goes unsaid; a pause says so before the model, and turns back
        // from there or from the rule's menu.
        const setAct = (v) => {
          r.pause = v === "pause";
          // what a pause doesn't take is cleared, not kept out of sight;
          // it pauses the rule's first model alone
          if (r.pause) {
            delete r.more;
            Object.assign(r, { tokens: 0, images: false, effort: "", intent: "", compact: false, useEffort: "" });
            r.where = (r.where || []).filter((c) => c.field === "agent");
            for (const [k, , p] of COND_KINDS) if (!p) openedOf(r).delete(k);
          }
          drawRules();
        };
        if (r.pause) {
          const act = el("button", "rt-cond rt-act on", t("pause"));
          act.onclick = (ev) => pickFrom("action", act, ev, [
            { value: "send", label: t("send to"), note: t("goes first; the others stay behind it") },
            { value: "pause", label: t("pause"), note: t("left out of the group: not tried, not a fallback") },
          ], setAct, "pause");
          then.append(act);
        }
        then.append(ub);
        // the reasoning the rule asks its model for (#2633): an intent
        // picks the model and its effort as a pair. Unset, the model is
        // asked as the agent asked, and nothing is drawn; it is set from
        // the rule's ⋯ and shown beside the model once it is
        const pickEffort = (anchor, ev) => pickFrom("reasoning", anchor, ev, [
          { value: "", label: t("As the agent asks"), note: t("the rule sets none") },
          ...EFFORTS.map((v) => ({ value: v, label: fixedWords(v), note: t("whatever the agent asks") })),
        ], (v) => { r.useEffort = v; drawRules(); }, r.useEffort || "");
        if (!r.pause && r.useEffort) {
          const eb = el("button", "rt-cond on rt-useeffort", fixedWords(r.useEffort));
          eb.title = t("The rule asks the model for {level} reasoning whatever the agent asks, at the model's nearest level; a model whose levels aren't known is asked as the agent asked", { level: r.useEffort });
          eb.onclick = (ev) => pickEffort(eb, ev);
          then.append(eb);
        }
        then.append(hint);
        // the rule's own acts, under ⋯ as on the groups' cards: its place
        // in the order, sending or pausing, and taking it out
        const more = el("button", "icon rt-rmore");
        more.type = "button";
        more.setAttribute("aria-haspopup", "menu");
        more.setAttribute("aria-label", t("Actions for rule {n}", { n: i + 1 }));
        more.title = t("Actions for rule {n}", { n: i + 1 });
        more.append(svg(DOTS, 14, 2.2));
        const move = (to) => moveRule(i, to, ".rt-rmore");
        more.onclick = () => {
          const again = agentMenu?.anchor === more;
          closeAgentMenu();
          if (again) return;
          openRowMenu(more, [
            { name: "Move up", icon: MOVE_UP, off: i === 0, run: () => move(i - 1) },
            { name: "Move down", icon: MOVE_DOWN, off: i === d.rules.length - 1, run: () => move(i + 1) },
            ...(r.pause ? [] : [{ name: r.useEffort ? "Change its reasoning" : "Set its reasoning", icon: RULE_EFFORT, sep: true, run: (ev) => pickEffort(more, ev) }]),
            r.pause
              ? { name: "Send to the model instead", icon: RULE_SEND, sep: true, run: () => setAct("send") }
              : { name: "Pause the model instead", icon: RULE_PAUSE, sep: true, run: () => setAct("pause") },
            { name: "Remove rule", icon: CROSS, sep: true, run: () => { d.rules.splice(i, 1); drawRules(); } },
          ]);
        };
        row.append(ruleHandle(i, row), line, then, more, need);
        rlist.append(row);
        condsSeen.observe(line);
      });
      fitConds();
      drawClassifier();
      focusCond = null;
      focus?.();
    };
    const newRule = () => ({ use: d.members[d.members.length - 1], pause: false, useEffort: "", tokens: 0, images: false, effort: "", agents: [], intent: "", compact: false, folders: [], exceptFolders: [], where: [], time: null });
    // a new rule asks for an intent first, its box focused and the
    // classifier shown (Jev picked when there is one); any other condition
    // is a + away, and the intent an × away
    const addIntentRule = () => {
      const r = newRule();
      d.rules.push(r);
      addCond(r, "intent");
    };
    rAdd.onclick = addIntentRule;
    // the example: turns asking for planning or hard thinking to the last
    // member, its words in the box to change
    rTry.onclick = () => {
      const r = newRule();
      r.intent = t("planning, design, or a hard problem to think through");
      d.rules.push(r);
      addCond(r, "intent");
    };
    // the classifier, once a rule has an intent or the effort is picked
    // per turn: the model asked which intent a turn's message is and how
    // hard it is. Jev (a decision provider's model) answers both in one
    // call; any other model is asked each in words.
    const cls = el("div", "rt-classifier");
    const clabel = el("label", "");
    // its cell in the editor's grid: hidden with the label, or the rows
    // after it would each slip one cell (Levels' label at the right, its
    // choices under the labels)
    const cw = el("div");
    cw.append(cls);
    // the classifier's instructions, the user's in place of magpie's
    // (sloceanxc on X: magpie's misled theirs): under Advanced, shown once
    // a rule has an intent, as few change them
    const cpLabel = el("label", "", t("Classifier prompt"));
    const cpIn = el("textarea", "rt-cls-prompt");
    cpIn.rows = 3;
    cpIn.maxLength = 4000;
    cpIn.spellcheck = false;
    cpIn.value = d.classifyPrompt || "";
    cpIn.placeholder = t("Empty: magpie's own. The message goes to the intent that fits it best.");
    cpIn.oninput = () => { d.classifyPrompt = cpIn.value; };
    cpIn.onkeydown = (e) => e.stopPropagation();
    const cpW = el("div", "rt-pickrow rt-cls-promptrow");
    cpW.append(cpIn, infoTip(t("Told to the classifier in place of magpie's instructions as each turn begins. The intents are still listed by number, and it still answers with the number alone.")));
    // whether the classifier is shown the message's image, made small, or
    // told how many there are (the default): under Advanced, shown while
    // a classifier is asked, as few change it
    const ciLabel = el("label", "", t("Images"));
    const ciW = el("div", "rt-pickrow rt-cls-imagerow");
    ciW.append(segs([["", t("Count only")], ["thumb", t("A small copy")]], d.classifyImage ? "thumb" : "", (v) => { d.classifyImage = v === "thumb"; }),
      infoTip(t("The classifier is told how many images the message comes with. With a small copy, one that sees images is also shown the first, 384 px on its long side, sent to its provider. Jev is told the count either way.")));
    const deciders = groups.deciders || [];
    const isJev = (id) => deciders.some((x) => x.id === id);
    // the subscription a classifier asks as every turn begins, by its
    // model's name and provider: the model's own, or a group's first
    // member's (the one asked first); "" when it is none
    const classifierSub = (m, sg) => {
      if (sg) {
        const first = sg.members?.[0] || "";
        m = groups.models.find((x) => x.id === first || first.startsWith(x.id + ":"));
      }
      return m?.sub ? `${m.name || m.id} · ${m.providerName}` : "";
    };
    const drawClassifier = () => {
      const auto = d.effort === "auto";
      const intents = d.rules.some((r) => r.intent?.trim() || (!r.pause && opened.get(r)?.has("intent")));
      const on = auto || intents;
      cls.hidden = cw.hidden = clabel.hidden = !on;
      cpLabel.hidden = cpW.hidden = !intents;
      ciLabel.hidden = ciW.hidden = !on;
      if (!on) return;
      clabel.textContent = t(auto && !intents ? "Decided by" : "Intent told by");
      // a model, or another group: its models are asked in turn, failing
      // over as any request to it does (never this group: it would ask
      // itself)
      const m = [...deciders, ...groups.models].find((x) => x.id === d.classifier), sg = subOf(d.classifier);
      const options = classifierOptions(g?.id);
      // the classifiers in order, as a rule's models are: the first asked
      // as each turn begins, the next only when one fails or doesn't
      // answer in time (qinzhidaoa on X: the one picked answered 502).
      // Picking one already in the list trades their places, and
      // Alt+←/→ moves one
      const list = clsOf(d);
      const clsName = classifierName;
      const chip = (id, k) => {
        const b = el("button", "rt-cond rt-cls" + (id ? " on" : ""));
        b.type = "button";
        const s = subOf(id), x = [...deciders, ...groups.models].find((y) => y.id === id);
        if (s) b.append(stackIcon(groupIcons(s)), el("span", "", clsName(id)));
        else if (id) b.append(icon(x?.icon || "generic"), el("span", "", clsName(id)));
        else b.append(el("span", "", t("choose a model")));
        b.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key: "classifier", label: "model", value: id, options,
          onPick: (v) => {
            if (!v) return;
            const next = clsOf(d), j = next.indexOf(v);
            if (j >= 0 && j !== k) next[j] = next[k];
            next[k] = v;
            setCls(d, next);
            drawClassifier();
            cls.querySelectorAll(".rt-cls")[k]?.focus({ preventScroll: true });
          } }, b, ev);
        if (list.length < 2) return b;
        b.onkeydown = (e) => {
          if (!e.altKey || (e.key !== "ArrowLeft" && e.key !== "ArrowRight")) return;
          e.preventDefault();
          e.stopPropagation();
          const to = k + (e.key === "ArrowLeft" ? -1 : 1), next = clsOf(d);
          if (to < 0 || to >= next.length) return;
          next.splice(to, 0, next.splice(k, 1)[0]);
          setCls(d, next);
          drawClassifier();
          cls.querySelectorAll(".rt-cls")[to]?.focus({ preventScroll: true });
        };
        const w = el("span", "rt-c");
        const rm = el("button", "rt-cx");
        rm.type = "button";
        rm.title = t("Remove {name} from the classifiers", { name: clsName(id) });
        rm.setAttribute("aria-label", rm.title);
        rm.append(svg(CROSS, 8, 2));
        rm.onclick = (e) => { e.stopPropagation(); setCls(d, clsOf(d).filter((_, j) => j !== k)); drawClassifier(); cls.querySelector(".rt-cls")?.focus({ preventScroll: true }); };
        w.append(b, rm);
        return w;
      };
      const cb = el("span", "rt-line rt-uses rt-clss");
      (list.length ? list : [""]).forEach((id, k) => cb.append(chip(id, k)));
      const left = options.filter((o) => !list.includes(o.value));
      if (list.length && left.length) {
        const add = el("button", "rt-adduse");
        add.type = "button";
        add.setAttribute("aria-haspopup", "menu");
        add.title = t("Add a model asked if this one fails");
        add.setAttribute("aria-label", add.title);
        add.append(svg(PLUS, 11, 1.8));
        add.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key: "classifier", label: "model", value: "", options: left,
          onPick: (v) => { if (!v) return; setCls(d, [...clsOf(d), v]); drawClassifier(); cls.querySelector(".rt-adduse")?.focus({ preventScroll: true }); } }, add, ev);
        cb.append(add);
      }
      // how it is asked goes under the ⓘ beside it: a paragraph under the
      // pick was most of the editor's words
      const how = [...(sg ? [t("A routing group classifies as any request to it goes: if its first model fails, the next is asked.")] : []),
        ...(list.length > 1 ? [t("If one fails or doesn't answer in time, the next is asked; one that answers but can't say isn't passed over.")] : []),
        t(isJev(d.classifier) && !intents
          ? "Jev is asked once as each turn begins, with the message and what it said of the turn before. Its calls show in the usage as magpie’s own."
          : isJev(d.classifier)
          ? "As a turn begins, Jev is asked once which of the intents the message is, and how hard the turn is when it picks the effort. An intent it isn't sure of matches no rule. Its calls show in the usage as magpie’s own."
          : auto && !intents
          ? "As a turn begins, this model is asked how hard the turn is — once; a small, fast one without reasoning is best. If it fails or can't say, the turn reasons as the agent asked. Its calls show in the usage as magpie’s own."
          : auto
          ? "As a turn begins, this model is asked which of the intents the message is and how hard the turn is, each once; a small, fast one without reasoning is best. If it can't say, no intent matches and the turn reasons as the agent asked. Its calls show in the usage as magpie’s own."
          : "As a turn begins, this model is asked which of the intents the message is — once; a small, fast one without reasoning is best. If it fails or can't say, no intent matches. Its calls show in the usage as magpie’s own.")];
      const pickRow = el("div", "rt-pickrow");
      pickRow.append(cb, infoTip(how.join(" ")));
      cls.replaceChildren(pickRow);
      // a subscription asked as every turn begins spends its allowance
      // on it, beside the agent's own requests (#1839): said beside the
      // pick, once for a model, for a group when the one it asks first is
      const subWarn = classifierSub(m, sg);
      if (subWarn) {
        const two = auto && intents && !isJev(d.classifier);
        cls.append(el("div", "hint rt-cls-sub", t(two
          ? "Every turn starts with two requests to {name}, a subscription: they count against its allowance as the agent's own do. A free model or one on an API key leaves the subscription to the agents."
          : "Every turn starts with a request to {name}, a subscription: it counts against its allowance as the agent's own do. A free model or one on an API key leaves the subscription to the agents.", { name: subWarn })));
      }
      // picking the effort alone, the classifier can pick the model too
      if (!intents && d.members.length > 1) {
        const more = el("button", "text rt-cls-more", t("It can pick the model too: add a rule with an intent"));
        more.onclick = addIntentRule;
        cls.append(more);
      }
    };
    rbox.append(rlist, rAdds);
    const rw2 = el("div");
    rw2.append(rHint2, rbox);
    ed.append(el("label", "", t("Rules")), rw2);
    // the effort: the agent's, or the classifier's pick for each turn
    const eHint = infoTip("");
    const ew = el("div", "rt-pickrow");
    const drawEffort = () => {
      eHint.set(t(d.effort === "auto"
        ? "As a turn begins, the classifier rates how hard it is and the turn's requests ask their model for low, medium, high or xhigh reasoning — the level each model has nearest. Only where the agent asked for reasoning: a request without any (a session title) stays without."
        : "Each request reasons as much as the agent asked."));
    };
    ew.append(segs([["", t("Agent's")], ["auto", t("Picked per turn")]], d.effort, (v) => {
      d.effort = v;
      if (v === "auto" && !d.classifier && deciders.length) d.classifier = deciders[0].id;
      drawEffort(); drawClassifier();
    }), eHint);
    drawEffort();
    advIn.append(el("label", "", t("Effort")), ew, cpLabel, cpW, ciLabel, ciW);
    ed.append(clabel, cw);
    drawRules();
    // the levels agents are offered: those every model has, or ones the
    // group names (#295) — a model without the one asked is sent its
    // nearest, so one with few needn't take the rest from the others
    if (!d.levels) d.levels = [];
    let own = d.levels.length > 0;
    const shared = g && d.members.join() === g.members.join() ? g.shared || [] : null; // as saved
    const lHint = el("div", "hint");
    const chips = el("div", "rt-levels");
    const drawLevels = () => {
      chips.hidden = !own;
      lHint.textContent = own
        ? t("Agents are offered these. A model without the level asked is sent the one it has nearest.")
        : shared?.length ? t("Agents are offered the levels every model has: {levels}.", { levels: shared.join(", ") })
        : t("Agents are offered the levels every model has.");
    };
    for (const v of LEVELS) {
      // a toggle each, said as one (aria-pressed), as the provider
      // editor's model chips are (connor_yang: they read as a radio group)
      const c = el("button", "rt-cond pick", v);
      c.type = "button";
      const show = () => { const on = d.levels.includes(v); c.classList.toggle("on", on); c.setAttribute("aria-pressed", on); };
      c.onclick = () => {
        d.levels = d.levels.includes(v) ? d.levels.filter((x) => x !== v) : LEVELS.filter((x) => x === v || d.levels.includes(x));
        show();
      };
      show();
      chips.append(c);
    }
    const lw = el("div");
    lw.append(segs([["", t("Its models' shared")], ["own", t("Named")]], own ? "own" : "", (v) => {
      own = v === "own";
      if (own && !d.levels.length) {
        d.levels = LEVELS.filter((x) => (shared?.length ? shared : ["low", "medium", "high"]).includes(x));
        for (const c of chips.children) { const on = d.levels.includes(c.textContent); c.classList.toggle("on", on); c.setAttribute("aria-pressed", on); }
      }
      drawLevels();
    }), chips, lHint);
    drawLevels();
    advIn.append(el("label", "", t("Levels")), lw);
    // the group's own speed (connor_yang on Discord: a group of GPT models
    // from several providers was set fast one member at a time), for the
    // members with a fast mode, as Levels is the group's reasoning: a
    // member's own speed, or the usual, is set on its row
    if (d.speed || d.members.some((id) => modelOf(id)?.canFast)) {
      const sw = el("div", "rt-pickrow");
      // Ultrafast where an account offers it on one of them
      const ultraOK = d.speed === "ultrafast" || d.members.some((id) => modelOf(id)?.ultraOK);
      sw.append(segs([["", t("Agent's")], ["priority", t("Fast")], ...(ultraOK ? [["ultrafast", t("Ultrafast")]] : [])], d.speed, (v) => { d.speed = v; draw(); }));
      advIn.append(el("label", "", t("Speed")), sw);
    }
    ed.append(adv);

    const bar = el("div", "bar view-foot");
    if (g) {
      const del = el("button", "text danger", t("Remove"));
      del.onclick = () => groupAction("delete", { id: g.id }, t("{name} removed", { name: g.name }));
      bar.append(del);
    }
    bar.append(el("span", "grow"));
    const cancel = el("button", "text", t("Cancel"));
    cancel.onclick = cancelGroup;
    const saveBtn = el("button", "text primary", t(g ? "Save" : "Add"));
    const save = () => {
      if (addPattern(save) === null) return adv.open = true, pin.focus({ preventScroll: true }); // typed, not added: it is meant
      // a box under Advanced that doesn't read keeps its last good value: never saved as if it did
      const bad = [[firstErr, firstIn], [ctxErr, ctxIn], [cmpErr, cmpIn], [outErr, outIn]].find(([e]) => e);
      if (bad) { adv.open = true; bad[1].focus({ preventScroll: true }); return status(bad[0], "warn"); }
      if (!d.members.length && !d.match.length) { addBtn.focus({ preventScroll: true }); return status(t("A group needs a model in it"), "warn"); }
      d.rules.forEach((r) => { r.intent = (r.intent || "").trim(); });
      // hours: both times, or none and no days; days alone are all day
      const badTime = d.rules.findIndex((r) => {
        const w = r.time;
        if (!w || !w.from && !w.to && !w.days?.length) return r.time = null, false;
        if (!w.from && !w.to) { w.from = w.to = "00:00"; return false; }
        const from = clockOf(w.from), to = clockOf(w.to);
        if (!from || !to) return true;
        w.from = from; w.to = to;
        return from === to && !w.days?.length;
      });
      if (badTime >= 0) {
        const w = d.rules[badTime].time;
        return status(clockOf(w.from) && clockOf(w.from) === clockOf(w.to)
          ? t("Rule {n}: its hours are the whole day — pick days, or other hours", { n: badTime + 1 })
          : t("Rule {n}: the hours are two times like 09:00 and 18:00", { n: badTime + 1 }), "warn");
      }
      // a condition left without its value is none (an emptied box): prune on
      // a shallow copy so failed validation never detaches live rule inputs
      const cleanRules = d.rules.map((r) => {
        if (!r.where) return r;
        const w = r.where.filter(keepWhere);
        if (w.length) return { ...r, where: w };
        const { where: _, ...rest } = r;
        return rest;
      });
      const badRe = cleanRules.findIndex((r) => (r.where || []).some((c) => { if (!TEXT_FIELDS.includes(c.field) || c.op !== "matches") return false; try { new RegExp(c.value); return false; } catch { return true; } }));
      if (badRe >= 0) return status(t("Rule {n}: what it matches isn't a regular expression", { n: badRe + 1 }), "warn");
      // a folder is a whole path (provider.cleanFolder)
      const badDir = cleanRules.findIndex((r) => [...(r.folders || []), ...(r.exceptFolders || [])].some((f) => !/^(~$|~[\\/]|\/|\\\\|[A-Za-z]:([\\/]|$))/.test(f)));
      if (badDir >= 0) return status(t("Rule {n}: a folder is a whole path, like ~/work or /Users/me/work", { n: badDir + 1 }), "warn");
      // a rule with nothing to match by: said under each such rule, with
      // the way out (its + or its ⋯'s Remove rule), and in the status line
      const bares = d.rules.filter(bareRule);
      if (bares.length) {
        for (const r of bares) refused.add(r);
        const n = d.rules.indexOf(bares[0]);
        focusCond = { r: bares[0], k: "+" };
        drawRules();
        return status(t(bares[0].pause ? "Rule {n}: a pause needs hours, days, agents or folders. Add one with its +, or remove the rule from its ⋯ menu" : "Rule {n} has no condition. Add one with its +, or remove the rule from its ⋯ menu", { n: n + 1 }), "warn");
      }
      if (d.rules.some((r) => r.intent) && !d.classifier) return status(t("Choose the model that tells which intent a message is"), "warn");
      if (d.effort === "auto" && !d.classifier) return status(t("Choose the model that rates how hard a turn is"), "warn");
      if (own && !d.levels.length) return status(t("Pick a level to offer, or leave them to its models"), "warn");
      saveBtn.classList.add("busy");
      // refused, Add can be pressed again (busy, it takes no clicks)
      groupAction("save", { id: idOf(), from: g?.id, name: d.name.trim() || idOf(), note: (d.note || "").trim(), listedAs: listedOf(), members: namedOf(d), placed: d.members, match: d.match, routing: d.routing, pick: d.pick || "", review: d.members.length > 1 && d.members.includes(d.review) ? d.review : "", affinity: d.affinity, noReroute: d.affinity === "strict" && !!d.noReroute, sink: d.sink === "sink" && sinkable(d.routing), noSink: d.sink === "", waitFull: !!d.waitFull, firstToken: d.firstToken || 0, patience: d.patience || 0, rules: cleanRules, effort: d.effort, classifier: d.rules.some((r) => r.intent) || d.effort === "auto" ? d.classifier : "", classifierMore: d.rules.some((r) => r.intent) || d.effort === "auto" ? d.classifierMore || [] : [], intentSure: d.intentSure ?? null, classifyPrompt: (d.classifyPrompt || "").trim(), classifyImage: !!d.classifyImage, context: d.context || 0, compact: d.compact || 0, output: d.output || 0, levels: own ? d.levels : [], family: g?.family || "", fast: d.fast.filter((x) => d.members.includes(x)), ultra: d.ultra.filter((x) => d.fast.includes(x) && d.members.includes(x)), speed: d.speed, standard: d.standard.filter((x) => d.members.includes(x) && !d.fast.includes(x)), off: d.off.filter((x) => d.members.includes(x)), weights: Object.fromEntries(Object.entries(d.weights).filter(([x, n]) => d.members.includes(x) && n > 1)), caps: Object.fromEntries(Object.entries(d.caps).filter(([x, n]) => d.members.includes(x) && n > 0)), effortMaps: Object.fromEntries(Object.entries(d.effortMaps).filter(([x, m]) => d.members.includes(x) && Object.keys(m).length)), accounts: d.accounts.filter((a) => accountPids().includes(a.slice(0, a.indexOf("/")))), keys: d.keys, redact: d.redact || "follow", unlists: !!d.unlists, template: d.template || "" }, t(g ? "{name} saved" : "{name} added", { name: d.name.trim() || idOf() }))
        .then(() => saveBtn.classList.remove("busy"));
    };
    // what goes wrong is said where it is seen, never a click that does nothing
    saveBtn.onclick = () => {
      try { save(); } catch (e) { saveBtn.classList.remove("busy"); status(t("Couldn't save the group: {error}", { error: e.message }), "err"); }
    };
    bar.append(cancel, saveBtn);
    ed.append(bar);
    // a weight typed, an account ticked: the preview asks again only
    // when what it would send changed
    for (const k of ["input", "change", "click"]) ed.addEventListener(k, () => planSoon());
    if (!g) setTimeout(() => name.focus({ preventScroll: true }), 0); // WebKit would scroll the page to put it mid-view
    if (gEdit.was == null) gEdit.was = JSON.stringify(d);
    return ed;
  }
  // the providers that route over several accounts or keys of their own
  function renderPools() {
    const ps = groups?.pools || [];
    pHead.hidden = pList.hidden = !ps.length;
    pHead.replaceChildren(el("span", "label", t("Several accounts or keys")), el("span", "grow"), el("span", "note", t("each provider routes over its own")));
    pList.replaceChildren(...ps.map((p, poolIndex) => {
      const row = el("div", "rt-pool");
      row.dataset.provider = p.provider;
      const nm = el("div", "nm");
      nm.append(icon(p.icon || "generic"), el("b", "", p.name), el("span", "", p.protocol
        ? t("{n} keys for {api}", { n: p.who.length, api: API[p.protocol] || p.protocol })
        : t(p.kind === "account" ? "{n} accounts" : "{n} keys", { n: p.who.length })));
      const ctl = el("div", "ctl");
      const set = async (what, body, ok) => {
        try { await api("provider/" + what, body); status(ok, "ok"); groups = groupsFrom(await api("groups")); load(); } catch (e) { status(e.message, "err"); }
      };
      let hintIndex = 0;
      // the settings hint card: an option pointed at or focused is explained, never saved
      const lab = (s, c, words) => {
        const w = el("span", "lab"), hintRow = el("div", "hint-row"), txt = el("div", "txt");
        c.setAttribute("aria-label", s);
        segsSay(c, words);
        txt.append(c);
        const buttons = [...c.querySelectorAll(".opt")];
        const hints = buttons.map((b, i) => {
          const hint = el("small", "expl", words[i]);
          hint.id = "rt-pool-hint-" + poolIndex + "-" + hintIndex++;
          b.setAttribute("aria-describedby", hint.id);
          txt.append(hint);
          return hint;
        });
        const selected = () => buttons.forEach((b, i) => { hints[i].hidden = !b.classList.contains("on"); });
        selected();
        c.addEventListener("click", selected);
        hintRow.append(txt);
        w.append(el("small", "", s), hintRow);
        return w;
      };
      // by weight: each key's or account's share (#841), set beside it in the provider's editor
      const opts = withJS([...ROUTE_OPTS, ["weight", "By weight"]], p.routing);
      const routeWords = new Map(routingsOf(p).map((r) => [r[0], ROUTINGS.includes(r) ? t(r[2]) : r[2]]));
      if (p.kind === "key") routeWords.set("", t(KEYS_SMART));
      ctl.append(
        lab(t("Routing"), routingSegs(opts.map(([id, n, js]) => [id, t(n), , js]), p.routing || "", (v) => set("route", { id: p.provider, routing: v }, t("{name}: {routing}", { name: p.name, routing: t(opts.find(([id]) => id === v)[1]) }))), opts.map(([id]) => routeWords.get(id))),
        lab(t("Stays"), segs(AFF_OPTS.map(([id, n]) => [id, t(n)]), p.affinity || "", (v) => set("affinity", { id: p.provider, affinity: v }, t("{name}: {routing}", { name: p.name, routing: t(AFF_OPTS.find(([id]) => id === v)[1]) }))), AFF_OPTS.map(([id]) => t(AFF_HINT[id]))));
      if (sinkable(p.routing || "")) {
        const k = lab(t("Rate limited"), segs(SINK_OPTS.map(([id, n]) => [id, t(n)]), p.sink ? "sink" : "", (v) => set("sink", { id: p.provider, sink: v === "sink" }, t("{name}: {routing}", { name: p.name, routing: t(SINK_OPTS.find(([id]) => id === v)[1]) }))), SINK_OPTS.map(([id]) => t(SINK_HINT[id])));
        k.classList.add("sink-pick");
        ctl.append(k);
      }
      row.append(nm, ctl);
      // the accounts this provider routes over are what nm says: on the
      // whole row, the Routing and Stays buttons inherited the list as
      // their own tip (#3785)
      nm.title = p.who.join(", ");
      return row;
    }));
  }
  // loaded when the view is shown, and again when the window comes back
  // back on the page, the same groups aren't drawn again either (#4652)
  // on either page: Routing names the groups too (its stage, the story)
  for (const v of [$("#view-routing"), gView()]) {
    let was = v.hidden;
    new MutationObserver(() => {
      const hidden = v.hidden;
      if (was && !hidden) {
        loadGroups(true);
        gPlanRefresh?.();
      }
      was = hidden;
    }).observe(v, { attributes: true, attributeFilter: ["hidden"] });
  }
  // the page left, the groups switched while on it go to their own part
  // of the list (gStay), drawn so before the reader comes back
  new MutationObserver(() => { if (gView().hidden && gStay.size) { gStay.clear(); renderGroups(); } }).observe(gView(), { attributes: true, attributeFilter: ["hidden"] });
  window.addEventListener("focus", () => { if (shown() || gShown()) { loadGroups(true); gPlanRefresh?.(true); } });
  for (const v of [$("#view-routing"), gView()]) new MutationObserver(keepGroupCaches).observe(v, { attributes: true, attributeFilter: ["hidden"] });
  document.addEventListener("visibilitychange", () => {
    keepGroupCaches();
    if (!document.hidden && (shown() || gShown())) gPlanRefresh?.(true);
  });
  // the groups' rows say what is left of their accounts, drawn again when
  // the Usage page's readings come while the page is open (Routing's own
  // second does it there); the page may be open already, from ?view=groups
  let gTick = 0;
  const gTicks = () => {
    clearInterval(gTick);
    gTick = gView().hidden ? 0 : setInterval(() => { if (gShown()) groupsReadAgain(); }, 1000);
  };
  gTicks();
  new MutationObserver(gTicks).observe(gView(), { attributes: true, attributeFilter: ["hidden"] });
  // Settings' search (app.js finder.js, canlee886 on X): the groups by name,
  // and what a group's editor sets, each with the words it is found by in
  // English and the reader's language: a group's strategy is its Routing
  const G_FIELDS = [["Name"], ["Note"], ["In agents’ lists", "hidden show"], ["Models", "members model"], ["Accounts", "keys"], ["Gateway keys"],
    ["Masking", "redact"], ["Listed as", "id case uppercase"], ["Patterns", "match"], ["Model lists"], ["Routing", "strategy order turn", "Routing strategies", ...GROUP_ROUTE_OPTS.map((x) => x[1])],
    ["Rate limited", "429"], ["Slow to start", "first token timeout"], ["Every member busy"], ["Context", "window"], ["Compact at", "compaction"], ["Stays", "affinity session sticky"]];
  window.routingFind = () => featuresOff.has("groups") || !groups ? null : {
    groups: groups.groups.filter((g) => !g.hidden).map((g) => ({ id: g.id, name: g.name || g.id, note: g.note || "" })),
    fields: G_FIELDS.map(([f, more = "", ...also]) => [f, t(f), [f, t(f), more, ...also.flatMap((x) => [x, t(x)])].join(" ").toLowerCase()]),
  };
  // routingOpenGroup: the group's editor, at field (its label, in English)
  // when given, in sight when the reader's click asked (go) and lit (a
  // field only)
  window.routingOpenGroup = async (id, field, go) => {
    if (gView().hidden && !(await window.show("groups"))) return;
    if (!groups) await loadGroups();
    const g = groups?.groups.find((x) => x.id === id);
    if (!g || (gEdit?.id !== id && !(await openGroupEditor(g)))) return;
    const ed = gList.querySelector(".rt-gedit");
    if (!ed) return;
    const l = field && [...ed.querySelectorAll("label")].find((x) => x.textContent.trim() === t(field));
    if (l?.closest("details")) l.closest("details").open = true;
    const at = l || ed;
    if (go) { at.scrollIntoView({ block: "center" }); window.arrived?.(gView()); }
    // a field is lit; the editor itself opens as Groups opens it, never
    // tinted green (enocxzlw on X)
    if (!l) return;
    l.classList.remove("find-lit");
    void l.offsetWidth;
    l.classList.add("find-lit");
  };
  // newGroupWith: a new group's editor, opened with the model in it — a
  // model of a provider kept for routing groups that no group has, which
  // agents can reach no other way. The picker and the provider's editor
  // ask it (and the tray panel, by ?newgroup= on the window it opens).
  window.newGroupWith = async (id, name, ev) => {
    // app.js's show, the page's: this one's own show is the stage's caption
    if (document.body.classList.contains("window") && gView().hidden && !(await window.show("groups"))) return;
    if (!groups) await loadGroups();
    if (!groups) return;
    if (groupDirty() && !(await confirmDiscard())) return;
    gEdit = { id: "", draft: { name: name || modelOf(id)?.name || id.split("/").pop(), members: [id], fast: [], ultra: [], routing: "", affinity: "", rules: [] } };
    renderGroups();
    const ed = gList.querySelector(".rt-gedit");
    if (ed && window.scrollOnPurpose?.(ev)) ed.scrollIntoView({ block: "center", behavior: "smooth" });
    ed?.querySelector("input")?.focus({ preventScroll: true });
  };
  // newGroup: an empty new group's editor, at the list's top
  async function newGroup(ev) {
    if (groupDirty() && !(await confirmDiscard())) return;
    gSel = null;
    if (gSmart) { gSmartAbort?.abort(); gSmartAbort = null; gSmart = null; gSmartFlow = null; gMorph = [SMART_SLOT, ""]; }
    gEdit = { id: "", draft: { name: "", members: [], match: [], matched: [], fast: [], ultra: [], off: [], routing: "", affinity: "", rules: [] } };
    renderGroups();
    if (!ev) return;
    const ed = gList.querySelector(".rt-gedit");
    if (ed && window.scrollOnPurpose?.(ev)) ed.scrollIntoView({ block: "center", behavior: "smooth" });
    ed?.querySelector("input")?.focus({ preventScroll: true });
  }
  const askedGroup = document.body.classList.contains("window") && params.get("newgroup");
  // a magpie://group link (groupView): the shared group's preview, once
  const askedShare = document.body.classList.contains("window") && params.get("shared");
  if (askedShare) { params.delete("shared"); history.replaceState(null, "", "?" + params); }
  if (askedGroup) loadGroups().then(() => window.newGroupWith(askedGroup, ""));
  else if (askedShare) loadGroups().then(() => openImport({ source: askedShare }));
  else loadGroups();

  // ---------- where the reader is, as requests come ----------
  // Every request redraws what is above the lists: the stage gains or
  // loses a row, the story a line. The view keeps the lists where they are
  // on the screen while they are in its upper half (keepInView in app.js);
  // with the stage in sight at the top, the view stays as it is. The
  // routing groups sat below them until they had a page of their own.
  const rv = $("#view-routing");
  const reading = () => {
    const mid = rv.getBoundingClientRect().top + rv.clientHeight / 2;
    return hist.offsetParent && hist.getBoundingClientRect().top <= mid ? hist : null;
  };
  keepInView(rv, reading);
  // Kept there, scrolled down to the lists, the page still jumped and
  // flickered (Jiabubu on Discord): each change of height above them moved
  // the scroll to keep them in place, a frame late in WebKit, and at the
  // page's end a list shrinking for a moment pulled the page up to its new
  // end. While the reader is down at the lists, what is above them and the
  // lists' own room are held at the tallest they reach, so nothing on the
  // page moves; they are given back once what is above the lists is out of
  // sight below (scrolled up to the stage), where it shrinks unseen. What
  // the reader does to the lists themselves (a filter, Show more, a fold)
  // takes the room it takes.
  let roomHeld = false;
  const roomOf = (e) => {
    if (e.hidden || !e.offsetParent) return;
    // min-height is the border box's, as every box's size is here
    // (box-sizing: border-box), else the content's
    const cs = getComputedStyle(e);
    let h = e.getBoundingClientRect().height;
    if (cs.boxSizing !== "border-box") {
      h -= (parseFloat(cs.paddingTop) || 0) + (parseFloat(cs.paddingBottom) || 0) + (parseFloat(cs.borderTopWidth) || 0) + (parseFloat(cs.borderBottomWidth) || 0);
    }
    if (h > (parseFloat(e.style.minHeight) || 0) + .5) e.style.minHeight = h + "px";
  };
  const giveRoom = (e) => { if (e.style.minHeight) e.style.minHeight = ""; };
  const holdRoom = () => {
    if (!shown()) return;
    if (!roomHeld && reading()) roomHeld = true;
    else if (roomHeld && more.getBoundingClientRect().top >= rv.getBoundingClientRect().bottom) { roomHeld = false; giveRoom(box); giveRoom(more); }
    if (roomHeld) { roomOf(box); roomOf(more); }
  };
  rv.addEventListener("scroll", holdRoom, { passive: true });
  // grown, the room held grows with it: read after the layout, before the
  // paint, so a part shrinking after never shows
  const grown = new ResizeObserver(() => { if (roomHeld) holdRoom(); });
  grown.observe(box);
  grown.observe(more);
  addEventListener("resize", () => { if (roomHeld) { giveRoom(box); giveRoom(more); holdRoom(); } });
  const readerMade = () => {
    if (!roomHeld) return;
    giveRoom(more);
    requestAnimationFrame(() => requestAnimationFrame(holdRoom));
  };
  for (const k of ["click", "input", "change", "keydown"]) more.addEventListener(k, readerMade, { passive: true });

  // Routing's head folds the stage, its story and figures away, to read
  // the requests alone (Jiabubu on Discord), and it stays folded as the
  // reader left it
  const foldRt = $("#rtFold");
  let rtFolded = false;
  try { rtFolded = localStorage.getItem("magpie.routingStageFolded") === "1"; } catch {}
  const showFold = () => {
    if (box.hidden !== rtFolded) box.hidden = rtFolded;
    foldRt.setAttribute("aria-expanded", String(!rtFolded));
    const say = rtFolded ? "Show the live routing" : "Fold the live routing away";
    foldRt.dataset.tt = foldRt.dataset.enTitle = say;
    foldRt.title = t(say);
  };
  if (foldRt) {
    foldRt.append(svg(CHEV_R, 11, 1.6));
    showFold();
    foldRt.onclick = () => {
      rtFolded = !rtFolded;
      try { localStorage.setItem("magpie.routingStageFolded", rtFolded ? "1" : "0"); } catch {}
      roomHeld = false;
      giveRoom(box); giveRoom(more);
      showFold();
      if (!rtFolded) renderAll();
      backToReader(rv);
    };
  }

  // ---------- the tray panel's Routing tab ----------
  // The gateway's latest requests, as they come, from the same trace the
  // page above plays: who sent each, the model asked for, the provider and
  // account it went to, the model that answered (marked when the reply
  // names another), how it ended and when; today's calls and tokens over
  // them, from the Usage page's count, and between the two a small stage:
  // the agents that asked lately, magpie, and where their requests went,
  // each new request a dot flying there and back. A click opens the
  // window's Routing page on that request; nothing here moves the panel's
  // scroll.
  const pBox = document.body.classList.contains("panel") ? $("#panelRouting") : null;
  if (pBox) pBox.hidden = false;
  const P_ROWS = 6;
  let today = null, todayAt = 0;
  const pShown = () => pBox && document.body.dataset.ptab === "routing";
  let pStale = false; // a draw skipped while the panel was hidden
  if (pBox) document.addEventListener("visibilitychange", () => { if (pStale && !document.hidden) renderPanel(); });
  async function loadToday() {
    todayAt = performance.now();
    try { today = await api("usage?period=today"); } catch { return; }
    renderPanel();
  }
  window.panelRoutingShown = () => {
    inSightAgain();
    if (pShown() && performance.now() - todayAt > 5e3) loadToday();
    // a group switched on the Routing page or by `magpie group pick`
    // since: the tab shows the model it goes to now
    if (pShown()) loadGroups(true);
    pDraw();
  };

  // ---- the stage: agents → magpie → providers ----
  // Three a side at most, each kept where it is while it stays: one that
  // comes takes the place of the one heard of longest ago. On the right a
  // place is a provider, naming the account its latest try went to: a place
  // an account let one provider, its requests trying account after account,
  // fill all three, and the providers other sessions used were left off
  // (#1389, Creat55). A request plays as a dot in its agent's colour: to
  // magpie, on to the provider it was routed to, waiting there while that
  // answers; a try that failed turns red and comes back for the next, and
  // the answer flies home green (red when nobody could answer). Still,
  // with reduced motion or the tab hidden.
  const P_SIDE = 3;
  const pStage = el("div", "pr-stage");
  const pWires = document.createElementNS(NS, "svg"), pSky = document.createElementNS(NS, "svg");
  pWires.setAttribute("class", "ps-wires");
  pSky.setAttribute("class", "ps-sky");
  const pFrom = el("div", "ps-col ps-from"), pTo = el("div", "ps-col ps-to"), pHub = el("div", "ps-hub");
  pHub.innerHTML = '<svg viewBox="0 0 44 44" aria-hidden="true"><use href="#bird"/></svg>';
  pStage.append(pWires, pFrom, pHub, pTo, pSky);
  pStage.setAttribute("aria-hidden", "true");
  let pAg = [], pDst = [];          // the keys on the stage, in their places
  const pNodes = new Map();         // "a:<agent>" / "d:<provider>" → { node, wire }
  const pPlays = new Set();         // the requests flying
  let pTrips = [], pWait = [], pRaf = 0;
  // pAt: where each dot waits between flights, the wire its last one was
  // on and which end: the stage laid out again (another agent or provider
  // taking a place) puts it at that end as it is now, as the Routing
  // page's rests do
  const pAt = new Map(); // dot → { n, back }
  // pSeat is where a try went: its place, the provider, and the account
  // or key there
  function pSeat(r, tr) {
    const w = tr && tried(r, tr);
    if (!w) return { key: r.provider || "?", name: r.provider || "?", sub: "" };
    const sub = w.kind === "provider" ? "" : whoShown(w) || "";
    return { key: w.provider || r.provider || "?", name: w.name || w.provider, sub };
  }
  // pPlace keeps those on the stage that are still wanted where they are,
  // the newcomers taking the free places
  function pPlace(had, want) {
    const out = had.map((k) => want.includes(k) ? k : null);
    for (const k of want) if (!out.includes(k)) { const i = out.indexOf(null); if (i >= 0) out[i] = k; else out.push(k); }
    return out.filter(Boolean).slice(0, P_SIDE);
  }
  function pDraw() {
    if (!pBox || !pStage.isConnected) return;
    if (document.hidden) { pStale = true; return; }
    const recent = [...routes.values()].sort((a, b) => b.id - a.id);
    const flying = recent.filter((r) => pPlays.has(r.id));
    const ags = [], dst = new Map(); // seat key → { name, sub, how }
    const byOf = new Map(); // a caller (srcOf) → its latest request
    for (const r of recent) if (!byOf.has(srcOf(r))) byOf.set(srcOf(r), r);
    for (const r of flying) {
      if (!ags.includes(srcOf(r))) ags.push(srcOf(r));
      for (const tr of r.tries) { const s = pSeat(r, tr); if (!dst.has(s.key)) dst.set(s.key, s); }
    }
    for (const r of recent) {
      if (ags.length < P_SIDE && !ags.includes(srcOf(r))) ags.push(srcOf(r));
      const tr = r.tries[r.tries.length - 1];
      if (tr) { const s = pSeat(r, tr); if (!dst.has(s.key) && dst.size < P_SIDE) dst.set(s.key, s); }
    }
    // each provider on the stage names the account its latest try went
    // to, and says how that went
    for (const r of recent) {
      for (const x of r.tries.slice().reverse()) {
        const s = pSeat(r, x), d = dst.get(s.key);
        if (d && !d.how) { d.how = !x.done ? "wait" : tryOk(x) ? "ok" : "bad"; d.sub = s.sub; }
      }
    }
    pAg = pPlace(pAg, ags.slice(0, P_SIDE));
    hues(pAg);
    pDst = pPlace(pDst, [...dst.keys()].slice(0, P_SIDE));
    const keep = new Set();
    // the places and what they say are put in only where they changed, as
    // the tab's rows are (prKids): a name under the pointer keeps its tooltip
    const fill = (node, kids) => { if (kids.length !== node.childNodes.length || kids.some((k, i) => !k.isEqualNode(node.childNodes[i]))) node.replaceChildren(...kids); };
    prKids(pFrom, pAg.map((id) => {
      const n = pNode("a:" + id);
      keep.add("a:" + id);
      const r = byOf.get(id), ag = agentOf(r.agent);
      n.node.className = "ps-node ps-ag";
      n.node.style.setProperty("--agent", hueOf(id));
      n.wire.style.setProperty("--agent", hueOf(id));
      const nm = el("span", "ps-name", whoText(r));
      if (nodeComputer(r)) nm.append(el("small", "", nodeComputer(r)));
      fill(n.node, [icon(ag?.icon || "generic"), nm]);
      setAttr(n.node, "title", [...callerLines(r), ...foldersOf(recent.filter((x) => srcOf(x) === id).slice(0, 20).reverse()).map((f) => t("Folder") + ": " + f)].join("\n"));
      return n.node;
    }));
    prKids(pTo, pDst.map((k) => {
      const n = pNode("d:" + k), d = dst.get(k);
      keep.add("d:" + k);
      n.node.className = "ps-node ps-dst " + (d.how || "ok");
      // the provider's own name (with its computer, a Remote magpie's) is
      // kept whole; only the account after it gives way (Will, #feedback)
      const name = el("span", "ps-name");
      name.append(el("span", "ps-of", d.name));
      if (d.sub) name.append(el("small", "", d.sub));
      fill(n.node, [el("i"), name]);
      setAttr(n.node, "title", d.sub ? `${d.name} · ${d.sub}` : d.name);
      return n.node;
    }));
    for (const [k, n] of pNodes) if (!keep.has(k)) { n.wire.remove(); pNodes.delete(k); }
    pHub.classList.toggle("busy", pPlays.size > 0);
    pLayout();
  }
  function pNode(k) {
    let n = pNodes.get(k);
    if (!n) {
      const wire = document.createElementNS(NS, "path");
      wire.setAttribute("class", k[0] === "a" ? "ps-wire" : "ps-wire ps-out");
      pWires.appendChild(wire);
      n = { node: el("div"), wire, lit: 0 };
      pNodes.set(k, n);
    }
    return n;
  }
  // the wires from each agent into magpie, and out of it to each account
  function pLayout() {
    const r = pStage.getBoundingClientRect();
    if (!r.width) return;
    for (const svg of [pWires, pSky]) svg.setAttribute("viewBox", `0 0 ${r.width} ${r.height}`);
    const h = pHub.getBoundingClientRect(), hy = (h.top + h.bottom) / 2 - r.top;
    for (const [k, n] of pNodes) {
      const b = n.node.getBoundingClientRect();
      if (!b.width) continue;
      const y = (b.top + b.bottom) / 2 - r.top;
      const [x1, y1, x2, y2] = k[0] === "a" ? [b.right - r.left + 3, y, h.left - r.left - 2, hy] : [h.right - r.left + 2, hy, b.left - r.left - 3, y];
      const mx = (x1 + x2) / 2;
      n.wire.setAttribute("d", `M${x1} ${y1} C${mx} ${y1} ${mx} ${y2} ${x2} ${y2}`);
    }
    for (const [dot, at] of pAt) pPut(dot, at.n, at.back ? 0 : 1);
  }
  // pPut puts a dot e of the way along n's wire; with no wire to be on
  // (its place gone from the stage), it isn't drawn
  function pPut(dot, n, e) {
    const L = pathLength(n.wire);
    if (!L) { dot.setAttribute("visibility", "hidden"); return; }
    const pt = pointAt(n.wire, e * L);
    dot.setAttribute("cx", pt.x);
    dot.setAttribute("cy", pt.y);
    dot.removeAttribute("visibility");
  }
  new ResizeObserver(pLayout).observe(pStage);
  // pFly carries a dot along a wire (back: from its end), lighting the wire
  function pFly(dot, n, back, ms) {
    if (!n) return Promise.resolve();
    n.lit++;
    if (n.wire.classList.contains("ps-out")) n.wire.style.setProperty("--agent", dot.style.getPropertyValue("--agent"));
    n.wire.classList.add("on");
    pAt.delete(dot);
    return new Promise((res) => {
      pTrips.push({ dot, n, back, t0: performance.now(), ms, res });
      if (!pRaf) pRaf = requestAnimationFrame(pTick);
    }).finally(() => { if (!--n.lit) { n.wire.classList.remove("on"); if (n.wire.classList.contains("ps-out")) n.wire.style.removeProperty("--agent"); } });
  }
  function pTick(ts) {
    pRaf = 0;
    const going = [];
    for (const tr of pTrips) {
      const k = pShown() && !still() ? Math.min(1, Math.max(0, (ts - tr.t0) / tr.ms)) : 1;
      const e = k < .5 ? 2 * k * k : 1 - (-2 * k + 2) ** 2 / 2;
      pPut(tr.dot, tr.n, tr.back ? 1 - e : e);
      if (k >= 1) { pAt.set(tr.dot, tr); tr.res(); } else going.push(tr);
    }
    pTrips = going;
    if (pTrips.length) pRaf = requestAnimationFrame(pTick);
  }
  // pUntil waits for the trace to say so (checked at each of its updates)
  const pUntil = (f) => f() ? Promise.resolve() : new Promise((res) => pWait.push({ f, res, by: performance.now() + 180e3 }));
  function pWake() {
    const w = pWait;
    pWait = [];
    for (const x of w) if (x.f() || performance.now() > x.by) x.res(); else pWait.push(x);
  }
  const pRest = (ms) => new Promise((res) => setTimeout(res, pShown() && !still() ? ms : 0));
  async function pPlay(id) {
    if (!pBox || !pShown() || document.hidden || still() || pPlays.has(id) || pPlays.size >= 4) return;
    let r = routes.get(id);
    if (!r) return;
    pPlays.add(id);
    pDraw();
    const dot = document.createElementNS(NS, "circle");
    dot.setAttribute("r", 3.5);
    dot.setAttribute("class", "ps-dot");
    dot.setAttribute("visibility", "hidden");
    dot.style.setProperty("--agent", hueOf(srcOf(r)));
    pSky.appendChild(dot);
    const home = () => pNodes.get("a:" + srcOf(r));
    // rt: the route as the gateway has it now — or, dropped from the 60
    // kept while it flew, over: its dot goes, as nothing more will be heard
    // of it. Waiting on it held the dot and its place for three minutes
    const rt = () => routes.get(id) || { ...r, done: true, gone: true };
    try {
      await pFly(dot, home(), false, 420);
      for (let i = 0; ; i++) {
        await pUntil(() => { r = rt(); return r.tries.length > i || r.done; });
        if (r.gone) break;
        const tr = r.tries[i];
        if (!tr) break;
        const k = "d:" + pSeat(r, tr).key;
        pDraw();
        const n = pNodes.get(k);
        await pFly(dot, n, false, 460);
        // it waits at the account while that answers
        if (n) n.lit++;
        dot.classList.add("wait");
        await pUntil(() => { r = rt(); return r.tries[i]?.done || r.done; });
        dot.classList.remove("wait");
        if (n && !--n.lit) n.wire.classList.remove("on");
        if (r.gone) break;
        const t2 = r.tries[i];
        if (t2 && !tryOk(t2)) {
          dot.classList.add("bad");
          await pRest(260);
          await pFly(dot, n, true, 360);
          await pUntil(() => { r = rt(); return r.tries.length > i + 1 || r.done; });
          if (r.gone) break;
          if (r.tries.length > i + 1) { dot.classList.remove("bad"); continue; }
          await pFly(dot, home(), true, 420); // nobody left: the error goes home
          break;
        }
        dot.classList.add("ok");
        await pFly(dot, n, true, 420);
        await pFly(dot, home(), true, 420);
        break;
      }
    } finally {
      pAt.delete(dot);
      dot.classList.add("gone");
      setTimeout(() => dot.remove(), 300);
      pPlays.delete(id);
      pDraw();
    }
  }
  // renderPanel draws the tab; counted is a request just done, for today's
  // totals to be read again (now and then).
  // While the panel is hidden, which is most of the time, it is drawn
  // again only when its shape changes (what the panel's height is fitted
  // to, every tab measured), and in full once it shows (#2515). A hidden
  // page draws no frames, so the infinite CSS animations on what a draw
  // replaces (the live dot, a waiting row's arrow, a waiting provider's
  // mark) stay on the document's timeline, each holding its old tab, rows
  // and all. On Windows, where a hidden WebView2 says so, the panel grew
  // ~20 MB a minute under 1 request a second, 265k nodes in 11 minutes,
  // and GBs over a day.
  let pShape = "";
  // What the tab shows is kept from one draw to the next and made what the
  // new draw says in place (morphRow): its head, the requests' list, each
  // request's row (by its id) and the group pickers while they say the same.
  // With a request under way the trace answers about four times a second,
  // and the tab drawn from new nodes for each answer put a new row under a
  // still pointer every time, its hover shade gone and back and its tooltip
  // closed (windy on Discord: 光标悬浮在会话队列那里，会有闪烁)
  let prHead = null, prPicks = null;
  const prList = el("div", "pr-list"), prRows = new Map(); // request id → its row
  // prKids puts nodes in box in this order, moving only those out of place:
  // replaceChildren takes every child out and puts it back, the one under
  // the pointer too
  function prKids(box, nodes) {
    nodes.forEach((n, i) => { if (box.childNodes[i] !== n) box.insertBefore(n, box.childNodes[i] || null); });
    while (box.childNodes.length > nodes.length) box.lastChild.remove();
  }
  function renderPanel(counted) {
    if (!pBox) return;
    if (counted && (!todayAt || performance.now() - todayAt > 5e3)) loadToday();
    let picks = panelPicks();
    const rs = [...routes.values()].sort((a, b) => b.id - a.id).slice(0, P_ROWS);
    const shape = [offMsg, loaded, rs.length, picks?.childElementCount || 0, !!today].join("|");
    if (document.hidden && shape === pShape) { pStale = true; return; }
    pStale = false;
    pShape = shape;
    const v = $("#view-agents"), keep = v.scrollTop;
    const head = el("div", "pr-head");
    const sum = el("span", "pr-today");
    if (today) {
      sum.append(el("span", "", t("today")), " ",
        el("b", "", String(today.calls || 0)), " ", t(today.calls === 1 ? "call" : "calls"), " · ",
        el("b", "", fmtN(tokensOf(today) || 0)), " ", t("tokens"));
    } else sum.append(el("span", "skeleton pr-sk"));
    const open = el("button", "text", t("Open Routing"));
    open.type = "button";
    open.onclick = (e) => { api("window/main?view=routing", {}); e.currentTarget.blur(); };
    head.append(el("span", anyLive() ? "rt-livedot on" : "rt-livedot"), sum, el("span", "grow"), open);
    // Open Routing's handler is the same in every draw: the first one's stays
    if (prHead) morphRow(prHead, head); else prHead = head;
    const out = [prHead];
    // a picker's button reads its group's latest options (prPickOf), so one
    // that says the same is kept as it is
    if (picks && prPicks?.isEqualNode(picks)) picks = prPicks;
    prPicks = picks;
    if (picks) out.push(picks);
    if (!offMsg && loaded && rs.length) out.push(pStage);
    if (offMsg) out.push(el("p", "pr-none", t(offMsg)));
    else if (!loaded) out.push(...pGhost());
    else if (!rs.length) {
      const p = el("div", "pr-none");
      p.append(el("b", "", t("No request yet")), t("Every request an agent sends to magpie shows up here, routed for real."));
      out.push(p);
    } else {
      // a row's handler opens its request, the same in every draw
      prKids(prList, rs.map((r) => {
        const neu = panelRow(r), old = prRows.get(r.id);
        if (!old) { prRows.set(r.id, neu); return neu; }
        morphRow(old, neu);
        return old;
      }));
      out.push(prList);
    }
    for (const id of prRows.keys()) if (!rs.some((r) => r.id === id)) prRows.delete(id);
    prKids(pBox, out);
    if (v.scrollTop !== keep) v.scrollTop = keep;
    pDraw();
    pWake();
    fit();
  }
  // pGhost holds the tab's place while the trace is on its way: the stage
  // and P_ROWS requests, laid out as they will be and drawn as skeletons,
  // so the panel, fitted to its tallest tab, doesn't grow when they come
  // (CyberCaius on Discord). A shorter skeleton had the panel grow on the
  // first open, and a scrollbar show till it did.
  function pGhost() {
    const stage = el("div", "skeleton pr-ghost");
    stage.append(el("div", "pr-stage"));
    const list = el("div", "pr-list");
    for (let i = 0; i < P_ROWS; i++) {
      const row = el("span", "pr-req");
      const asked = el("span", "pr-a");
      asked.append(el("span", "pr-who", "\u00a0"), el("code", "m", "\u00a0"));
      const line = el("span", "pr-line");
      line.append(el("span", "pr-to", "\u00a0"), el("span", "meta", "\u00a0"));
      row.append(asked, el("span", "at", "\u00a0"), line);
      list.append(row);
    }
    const rows = el("div", "skeleton pr-ghost");
    rows.append(list);
    return [stage, rows];
  }
  // a Manual group's model, switched here as its card's radios do (#2489,
  // Jerell.OvO on Discord): CC Switch's one provider on at a time, from
  // the tray. A row a group of two or more that is on, its picked
  // member a button that opens the members as a menu.
  const prPickOf = new Map(); // group id → its picker's latest options
  function panelPicks() {
    // the ones pinned on the Routing page first
    const gs = (groups?.groups || []).filter((g) => g.routing === "manual" && !g.hidden && !g.disabled && g.members.length > 1).sort((a, b) => !!b.pinned - !!a.pinned);
    if (!gs.length) return null;
    const box = el("div", "pr-picks");
    for (const g of gs) {
      const picked = g.picked || (g.members.includes(g.pick) ? g.pick : g.members[0]);
      const row = el("div", "pr-pick");
      row.dataset.id = g.id;
      // the members, in the model picker: each under its provider, a
      // group among the routing groups, none typed in
      const options = g.members.map((id) => {
        const info = memberInfoOf(g, id), m = modelOf(id), s = subOf(id);
        const note = [memberNote(id), speedIn(g, id), info && !info.ready && t("no provider serves it now")].filter(Boolean).join(" · ");
        return { value: id, label: memberName(id), note, icon: m?.icon || offOf(id)?.icon || info?.icon, icons: s && groupIcons(s), free: freeIn(g, id), group: s || info?.group ? ROUTING_GROUPS : m?.providerName || info?.name || "", ref: m?.id };
      });
      const o = { value: picked, options, any: false, onPick: async (id) => {
        if (id === picked) return;
        try {
          groups = groupsFrom(await api("groups/pick", { id: g.id, pick: id }));
          renderPanel();
          load(); // the gateway's model list, the agents' pickers
        } catch (err) { status(err.message, "err"); }
      } };
      prPickOf.set(g.id, o);
      const b = modelButton("set", o);
      b.onclick = (ev) => openModelPicker(b, ev, prPickOf.get(g.id));
      b.setAttribute("aria-label", t("Model every request goes to") + " · " + g.name);
      b.title = t("Every request goes to {name}", { name: memberLabel(g, picked) });
      row.append(el("span", "pr-gname", g.name), b);
      box.append(row);
    }
    return box;
  }
  function panelRow(r) {
    const [, how, tr] = outcome(r);
    const w = tr && tried(r, tr);
    const b = el("button", "pr-req " + how);
    b.type = "button";
    const ag = agentOf(r.agent);
    const asked = el("span", "pr-a");
    asked.append(icon(ag?.icon || "generic"), el("span", "pr-who", whoText(r, computerOf(r))), el("code", "m", r.model));
    asked.append(...rowTags(r));
    const when = el("span", "at", new Date(r.time).toLocaleTimeString(intlLang(), { hour: "2-digit", minute: "2-digit", second: "2-digit", ...hourClock() }));
    // where it went: the provider, the account or key, and the model that
    // answered — marked when the reply names another than the one sent
    const to = el("span", "pr-to");
    to.append(el("i", "", "→"));
    const place = w ? where(w) : r.provider;
    if (!r.done) to.append(el("span", "pr-where", w ? t("{who} is answering…", { who: place }) : waitWord(r)));
    else if (noAnswer(how)) {
      const last = r.tries[r.tries.length - 1];
      to.append(el("span", "pr-where", last ? endWord(r, last) : `${r.status || ""} ${r.error || ""}`.trim()));
    } else {
      to.append(el("span", "pr-where", place));
      const model = tr?.model || w?.model;
      if (model) to.append(el("span", "pr-m", model));
      if (tr?.swapped && tr.done) to.append(swapTag(tr, true));
      else if (tr?.routed && tr.done) to.append(routedTag(tr));
      if (tr?.upstream && tr.done) to.append(upstreamTag(tr));
    }
    const meta = [];
    if (r.tries.length > 1) meta.push(t("{n} tries", { n: r.tries.length }));
    if (r.tokens) meta.push(t("{n} tokens", { n: tokens(r.tokens) }));
    if (r.done && r.ms) meta.push(took(r.ms));
    // and how fast it wrote, as the Routing page's row tells it (#2050):
    // none for one that failed or whose speed can't be told
    const speed = rowSpeed(r, how);
    if (speed) meta.push(speed.text);
    // where it went and its totals share a line, and the totals, longer
    // with the speed, go under it, at the right, when both don't fit: the
    // panel is narrow, and neither the "served …" mark nor the speed is cut
    const line = el("span", "pr-line");
    line.append(to, el("span", "meta", meta.join(" · ")));
    b.append(asked, when, line);
    b.title = reqTitle(r, how, tr);
    b.onclick = (e) => { api("window/main?view=routing&req=" + r.id, {}); e.currentTarget.blur(); };
    return b;
  }

  // laid out in the next frame, not inside this round of the observers:
  // layout() reads the rows, and with hundreds of keys the rows coming into
  // sight change #rt's height a fraction of a pixel, which WebKit reports
  // as a ResizeObserver loop (#3164)
  let stageAsked = 0;
  // The agents' and magpie's columns are as wide as their words (routing.css),
  // so a new name or address can move the cards while the stage keeps its size
  const stageSeen = new ResizeObserver(() => { if (!stageAsked) stageAsked = requestAnimationFrame(() => { stageAsked = 0; layout(); }); });
  for (const e of [stage, srcs, hub]) stageSeen.observe(e);
  // the list is as tall as leaves the stage in sight above it: the reader
  // scrolls the list, not the page, and a request picked plays in view.
  // Its top stays where it is as it is sized, so a row just clicked does too.
  // With the accounts beside it, both go on down to the window's foot, so a
  // taller window shows more of each (KaCli on Discord: an account to try
  // again was hard to find in a list kept to 420px); with them under it,
  // no more than 420px, so they still come into sight below
  function fitReqs() {
    const v = $("#view-routing");
    if (v.hidden || !reqs.offsetParent) return;
    const above = reqs.getBoundingClientRect().top - box.getBoundingClientRect().top;
    const room = v.clientHeight - above - 28;
    const side = more.classList.contains("min1150") && !hist.classList.contains("solo");
    const most = side ? Infinity : 420;
    const budget = Math.round(Math.max(216, Math.min(most, room)));
    let target = budget;
    // At the top of an overflowing list, snap the height to the seam between
    // two whole rows so the next row's text never peeks out clipped at the
    // bottom edge (chen on Discord).
    if (!reqs.classList.contains("none") && reqs.scrollTop < 1) {
      const cs = getComputedStyle(reqs);
      const bt = parseFloat(cs.borderTopWidth) || 0, bb = parseFloat(cs.borderBottomWidth) || 0;
      if (reqs.scrollHeight > budget - bt - bb + 1) {
        const base = reqs.getBoundingClientRect().top;
        const floor = side ? Math.max(216, 216 + (actFoot.offsetHeight || 0)) : 0;
        const items = [];
        for (const e of reqs.children) {
          if (e === sizer || e.classList.contains("rt-gap")) continue;
          items.push(e);
        }
        const needMore = reqs.classList.contains("win") && gapBelow.offsetHeight > 0 &&
          items.length > 0 && items[items.length - 1].getBoundingClientRect().bottom - base + bb < budget;
        if (needMore) {
          // Windowed list hasn't mounted rows up to the grown budget yet: let
          // it expand once so drawList mounts them, then snap on the next frame.
          fitSoon();
        } else if (items.length >= 2) {
          let best = 0, firstAfterFloor = 0;
          for (let i = 0; i < items.length - 1; i++) {
            const cut = Math.floor(items[i + 1].getBoundingClientRect().top - base) + bb;
            if (cut <= budget) best = cut;
            if (!firstAfterFloor && cut >= floor) firstAfterFloor = cut;
            if (cut > budget && (!floor || firstAfterFloor)) break;
          }
          if (best >= floor && best > 0) target = best;
          else if (firstAfterFloor > 0 && firstAfterFloor <= most) target = firstAfterFloor;
        }
      }
    }
    const h = target + "px";
    if (reqs.style.maxHeight !== h) reqs.style.maxHeight = h;
  }
  // the accounts beside the requests end where they do, so a new height
  // resizes what the other observers have just been told of: size the
  // list in the next frame, not inside this round of them
  let fitting = 0;
  const fitSoon = () => { if (!fitting) fitting = requestAnimationFrame(() => { fitting = 0; fitReqs(); }); };
  new ResizeObserver(fitSoon).observe($("#view-routing"));
  new ResizeObserver(fitSoon).observe(box);
  words();
  start();
  // the tray panel's line of today's totals is asked for at once, not
  // after the trace's first answer, which it doesn't need (CyberCaius)
  if (pBox) loadToday();
  poll();
}
