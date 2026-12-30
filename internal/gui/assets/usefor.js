// What the user does with magpie (usefor.go): a sheet of picks asked once
// of a new user, offered on the Agents page to one from before with what
// they use ticked already, and changed later from Settings › General. A
// pick adds its pages to the window; the ones no pick needs wait under
// More features, a click from coming back: at the sidebar's foot, at the
// end of the header's tabs, in a phone's More (phonetabs.js). The server
// says which pages go (useForHidden), app.js leaves them out (navHides,
// setPanelTab); this draws the rest, and the change. app.js imports it
// after each load and with each settings read, so it weighs nothing on the
// core.

const GOALS = [
  { id: "own", title: "Your data is yours, not tied to an agent", say: "Memory, conversations, MCP and Skills, for every agent" },
  { id: "sub", title: "Use the subscriptions you already pay for", say: "Claude, ChatGPT and Copilot plans, for any agent" },
  { id: "pool", title: "Use several accounts together", say: "When one runs out, the next takes over" },
  { id: "route", title: "Give each task the right model", say: "Hard work to a strong model, easy work to a cheap one, another when one fails" },
  { id: "usage", title: "See usage and spending", say: "What is left of each plan, and what each agent and model cost" },
  { id: "mask", title: "Keep secrets from vendors", say: "Passwords and personal data too, set up under Masking" },
  { id: "share", title: "Use it from other devices or people", say: "They need an address and a key, and you can limit each one's usage" },
];
const BASE = ["Change an agent's model", "Add model sources", "Add plugins"];
const FRESH = ["own", "sub", "pool"]; // a new user's picks to start from
let asked = false, moreOpen = false, readAt = 0, backTold = new Set();

// the picks as the last state read says them, the pages as the server
// said last: a Settings read, else boot's
const said = () => ({ ...prefs, ...state?.settings, useForHidden: prefs?.useForHidden ?? window.bootPrefs?.useForHidden, useForBack: prefs?.useForBack ?? window.bootPrefs?.useForBack });
const picksOf = (s) => s.useForChosen ? s.useFor || [] : [];
const navTab = (v) => $("#nav").querySelector(`:scope > button[data-view="${v}"]`);
const pageName = (v) => {
  const b = navTab(v);
  return (b?.querySelector(":scope > span[data-t]") || b?.querySelector(":scope > span"))?.textContent || v;
};

async function post(path, body) {
  const s = await writingPrefs(api(path, body));
  prefs = s;
  if (state) state.settings = { ...state.settings, useFor: s.useFor, useForChosen: s.useForChosen, useForShown: s.useForShown, useForHintOff: s.useForHintOff };
  window.bootPrefs = { ...window.bootPrefs, useForAsk: false, useForHidden: s.useForHidden, useForBack: s.useForBack };
  self.useForSet(s);
  useForDrawn();
  hint(false);
  // Get started's first step and its last ones follow the picks
  if ($("#view-agents .guide")) renderAgents();
  return s;
}

// ---------- the sheet ----------

// what this user uses already, by pick: the reason it is ticked
async function inUse() {
  const why = {};
  let s = said();
  if (!s.builtins) s = await api("settings").catch(() => ({}));
  const b = (id) => (s.builtins || []).find((f) => f.id === id && f.on && f.inUse > 0);
  const use = (f) => f && t(f.use, { n: f.inUse });
  why.own = use(b("library")) || use(b("sessions"));
  why.route = use(b("groups")) || use(b("routing"));
  why.mask = use(b("redact"));
  why.share = use(b("gateway"));
  const ps = (providers || await api("providers").catch(() => null))?.providers || [];
  const subs = ps.filter((p) => p.account && (p.account.logins?.length || p.account.user));
  if (subs.length) why.sub = t(subs.length === 1 ? "1 subscription signed in" : "{n} subscriptions signed in", { n: subs.length });
  const many = ps.filter((p) => (p.account?.logins?.length || 0) > 1 || (p.keyList?.length || 0) > 1);
  why.pool = use(b("warmups")) || use(b("rotation")) || (many.length ? t("Several accounts on {name}", { name: many[0].name }) : "");
  return why;
}

window.useForSheet = async function (from) {
  // a new user is asked what they do; one who has magpie already, what shows
  const s = said(), before = from === "before", fresh = from === "new";
  const why = before ? await inUse() : {};
  const had = picksOf(s);
  const on = new Set(had.includes("all") ? GOALS.map((g) => g.id) : had.length ? had : before ? GOALS.filter((g) => why[g.id]).map((g) => g.id) : FRESH);
  let answered = false;
  const ed = el("div", "editor uf-sheet");
  const head = el("div", "ehead");
  head.append(el("b", "", t(fresh ? "What do you want to do with magpie?" : "Choose which pages to show")));
  ed.append(head);
  ed.append(el("p", "uf-sub", t("What you tick keeps its pages in view; the rest move under “More features”. This only changes what shows: it turns nothing on or off.")));
  const base = el("div", "uf-base");
  base.append(el("span", "uf-base-h", t("Always shown:")));
  for (const w of BASE) base.append(el("span", "uf-chip", t(w)));
  ed.append(base);
  const list = el("div", "uf-goals");
  list.setAttribute("role", "group");
  for (const g of GOALS) {
    const r = el("button", "uf-goal" + (g.id === "own" ? " uf-own" : ""));
    r.type = "button";
    r.dataset.goal = g.id;
    const tick = el("span", "uf-tick");
    tick.setAttribute("aria-hidden", "true");
    const words = el("span", "uf-words");
    words.append(el("b", "", t(g.title)), el("span", "uf-say", t(g.say)));
    if (why[g.id]) words.append(el("span", "uf-why", t("In use · {why}", { why: why[g.id] })));
    r.append(tick, words);
    const draw = () => {
      const x = on.has(g.id);
      r.classList.toggle("on", x);
      r.setAttribute("aria-pressed", String(x));
      tick.replaceChildren(...(x ? [svg(CHECK, 11, 2.1)] : []));
    };
    r.onclick = () => { on.has(g.id) ? on.delete(g.id) : on.add(g.id); draw(); };
    draw();
    list.append(r);
  }
  ed.append(list);
  const bar = el("div", "bar");
  const all = el("button", "text", t(fresh ? "Show everything, I'll look around" : "Show every page"));
  const ok = el("button", "text primary", t(fresh ? "Start using magpie" : "Done"));
  all.type = ok.type = "button";
  const send = async (goals, b) => {
    answered = true;
    all.disabled = ok.disabled = true;
    b.classList.add("busy");
    try {
      await post("usefor", { goals });
      if (confirmAsk === ed) closeConfirmAsk();
    } catch (err) {
      answered = false;
      statusErr(err);
    }
    all.disabled = ok.disabled = false;
    b.classList.remove("busy");
  };
  all.onclick = () => send(["all"], all);
  ok.onclick = () => send(GOALS.map((g) => g.id).filter((id) => on.has(id)), ok);
  bar.append(el("span", "grow"), all, ok);
  ed.append(bar);
  // Give this sheet the backdrop and Escape. Otherwise a click outside
  // cancels a provider edit even when Providers has never opened.
  confirmAsk = ed;
  openModal(ed);
  ok.focus(NO_SCROLL);
  // closed without an answer: a new user isn't asked again (Settings ›
  // General has it); a user from before keeps the offer until its ×
  const seen = new MutationObserver(() => {
    if (ed.isConnected && !$("#modal").hidden && !$("#modal").classList.contains("out")) return;
    seen.disconnect();
    if (!answered && from === "new") post("usefor/hint", {}).catch(() => {});
  });
  seen.observe($("#modal"), { attributes: true, childList: true, subtree: true });
};

// ---------- the offer on the Agents page, to a user from before ----------

function hint(show) {
  const page = $("#view-agents");
  let h = page?.querySelector(":scope > .uf-hint");
  if (!show) return h?.remove();
  if (h || !page) return;
  h = el("div", "uf-hint");
  h.setAttribute("role", "note");
  const go = el("button", "text primary", t("Try it")), x = el("button", "uf-x");
  go.type = x.type = "button";
  x.title = t("Not now");
  x.setAttribute("aria-label", x.title);
  x.append(svg("M4.5 4.5l7 7M11.5 4.5l-7 7", 12, 1.6));
  go.onclick = () => window.useForSheet("before");
  x.onclick = () => { h.remove(); post("usefor/hint", {}).catch(statusErr); };
  h.append(el("span", "uf-hint-t", t("magpie can now show only the pages you use.")), go, x);
  page.prepend(h);
}

// ---------- More features: the pages left out ----------

// left are the pages the picks leave out, in the sidebar's own order. Not
// one the reader hid in Settings › Sidebar pages, which is where it comes
// back, nor one whose built-in is off
const left = () => [...$("#nav").querySelectorAll(":scope > button[data-view]")].map((b) => b.dataset.view)
  .filter((v) => useForOff.has(v) && !featureHides(navTab(v)) && !gatewayHides(v) && !navMine().includes(v));
// the header's tabs have none for these: their page's head is the way
// there (app.js markNav), so they are listed only while that page is too
const UNDER = { groups: "routing", artifacts: "library" };

// keep shows pages again, at once, and has the server keep them
async function keep(pages) {
  const was = useForOff;
  useForOff = new Set([...was].filter((v) => !pages.includes(v)));
  redraw();
  try {
    await post("usefor/show", { pages });
  } catch (err) {
    useForOff = was;
    redraw();
    throw err;
  }
}
function redraw() {
  navHides();
  navSubsAt = "";
  navSubs();
  useForDrawn();
}
// bring opens a page left out, back among the others: with its page's tab
// where it has none of its own
async function bring(v) {
  try {
    await keep([v, ...(!sideNav() && useForOff.has(UNDER[v]) ? [UNDER[v]] : [])]);
    show(v);
  } catch (err) {
    statusErr(err);
  }
}
// Settings › Sidebar pages (navpages.js) shows one again too, and the
// phone's More (phonetabs.js) lists them
self.useForKeep = keep;
self.useForLeft = left;
self.useForBring = bring;

// more draws the way back to them wherever the pages' tabs are, and takes
// it away once there is none
function more() {
  const off = left();
  foot(sideNav() ? off : []);
  strip(sideNav() || phoneWeb() ? [] : off.filter((v) => !UNDER[v] || off.includes(UNDER[v])));
  self.phoneMore?.();
  watch.takeRecords(); // its own changes aren't news
}

// at the sidebar's foot: a list that folds
let footSaid = "";
function foot(off) {
  const nav = $("#nav");
  let box = document.querySelector(".uf-more");
  if (!off.length) return box?.remove();
  if (!box) {
    footSaid = "";
    box = el("div", "uf-more");
    const h = el("button", "uf-more-h");
    h.type = "button";
    h.onclick = () => { moreOpen = !moreOpen; more(); };
    box.append(h, el("div", "uf-more-list"));
  }
  if (box.previousElementSibling !== nav) nav.after(box);
  const names = off.map(pageName), now = JSON.stringify([t("More features"), names, moreOpen, gatewayMode]);
  if (now === footSaid) return; // a row pressed or focused stays
  footSaid = now;
  const h = box.firstElementChild, list = box.lastElementChild;
  h.replaceChildren(el("span", "", t("More features")), el("em", "", String(off.length)), svg("M6 4.5 9.5 8 6 11.5", 10, 1.6));
  h.setAttribute("aria-expanded", String(moreOpen));
  list.hidden = !moreOpen;
  const rows = off.map((v, i) => {
    const r = el("div", "uf-more-row"), ic = navTab(v).querySelector(".nav-ic")?.cloneNode(true);
    r.dataset.view = v;
    const open = el("button", "text", t("Open"));
    open.type = "button";
    open.onclick = () => bring(v);
    r.append(...(ic ? [ic] : []), el("span", "uf-more-n page-name", names[i]), open);
    return r;
  });
  list.replaceChildren(...rows, ...adjust());
}
// not in gateway mode, whose pages aren't picked (useForRowDraw)
function adjust() {
  if (gatewayMode) return [];
  const b = el("button", "uf-more-adjust", t("Change how I use magpie…"));
  b.type = "button";
  b.onclick = () => window.useForSheet();
  return [b];
}

// at the end of the header's tabs: three dots, and the same list as a menu.
// The header had none, so a page left out was gone for good there
// (chaine_ye and tongxiaotuo on X)
function strip(off) {
  const nav = $("#nav");
  let b = nav.querySelector(":scope > .uf-strip");
  if (!off.length) {
    if (!b) return;
    if (b.classList.contains("open")) closeProtoMenu();
    b.remove();
  } else {
    const made = !b;
    if (made) {
      b = el("button", "uf-strip");
      b.type = "button";
      menuOpener(b);
      b.append(svg(DOTS, 14, 2));
      b.onclick = () => b.classList.contains("open") ? closeProtoMenu() : stripMenu(b);
    }
    b.title = t("More features");
    b.setAttribute("aria-label", b.title);
    b.off = off;
    if (nav.lastElementChild !== b) nav.append(b);
    if (!made) return;
  }
  // the header fitted to it, as to a page come or gone (app.js navHides)
  fitTop();
  slide(nav, "nav");
}
function stripMenu(b) {
  const items = b.off.map((v) => ({ v, name: pageName(v), literalName: true }));
  if (!gatewayMode) items.push({ v: "", name: "Change how I use magpie…" });
  openProtoMenu(b, items, null, (v) => v ? bring(v) : window.useForSheet(), "More features", "uf-menu", "right");
  const box = document.querySelector(".uf-menu");
  box.setAttribute("aria-label", t("More features"));
  [...box.querySelectorAll(".pm-item")].forEach((r, i) => {
    // each opens something: there is nothing to tick
    r.setAttribute("role", "menuitem");
    r.removeAttribute("aria-checked");
    const v = items[i].v;
    if (!v) {
      const gap = el("div", "uf-gap");
      gap.setAttribute("role", "separator");
      return r.before(gap);
    }
    r.dataset.view = v;
    r.querySelector(".pm-name").classList.add("page-name");
    const ic = navTab(v).querySelector(".nav-ic")?.cloneNode(true);
    if (ic) r.querySelector(".pm-words").before(ic);
  });
}

// a page shown or left out, its name in another language, a plugin's tab
// come after the dots; the tabs gone to the sidebar or back; a browser as
// narrow as a phone
const watch = new MutationObserver(more);
if (mode === "window") {
  watch.observe($("#nav"), { childList: true, subtree: true, attributes: true, attributeFilter: ["hidden"] });
  watch.observe($("#side .side-scroll"), { childList: true });
  matchMedia(PHONE_NAV).addEventListener?.("change", more);
}

// ---------- Settings › General ----------

window.useForRowDraw = function () {
  const row = $("#useForRow");
  if (!row) return;
  row.hidden = mode !== "window" || gatewayMode;
  if (row.hidden) return;
  const picks = picksOf(said());
  const words = picks.includes("all") || !picks.length ? t("Everything") : GOALS.filter((g) => picks.includes(g.id)).map((g) => t(g.title)).join(" · ");
  let sub = row.querySelector(".sub");
  if (!sub) row.querySelector(".who").append(sub = el("div", "sub"));
  sub.textContent = words;
  if (row.querySelector("button")) return;
  const b = el("button", "text", t("Change"));
  b.type = "button";
  b.onclick = () => window.useForSheet();
  row.append(b);
};

// ---------- Get started ----------

// the steps the picks add after the first two; each opens where it is done
const STEPS = {
  pool: ["Add another account", "When one runs out, the next takes over", "providers"],
  own: ["Bring in what you already have", "Memory, instructions, MCP and Skills from your agents", "library"],
  mask: ["Turn masking on", "Keys and passwords are swapped for stand-ins before a request leaves, and put back in the reply", "masking"],
};
// step 1's words: a subscription first when that is what the user came for
self.useForSource = () => picksOf(said()).includes("sub") ? ["Sign in to a subscription you pay for", "Once signed in, every agent can use the plan's models"] : null;
// the steps the picks add from step n. At step 3 (first), whether the
// picks left routing out: then these take its place, and the card ends
self.useForSteps = function (list, n, first) {
  const picks = picksOf(said());
  list.dataset.uf = "";
  if (first && (!picks.length || picks.includes("route") || picks.includes("all"))) return false;
  for (const id of ["pool", "own", "mask"]) {
    if (!picks.includes(id)) continue;
    const [title, say, v] = STEPS[id];
    const s = guideStep(n++, false, t(title), t(say));
    s.li.dataset.step = id;
    s.li.classList.add("optional");
    const open = el("button", "text guide-open", t("Open"));
    open.type = "button";
    open.onclick = (e) => { e.stopPropagation(); show(v); };
    s.body.append(open);
    list.append(s.li);
  }
  return true;
};

// ---------- after each load ----------

// a built-in turned on brings its pages back (usefor.go ShowBuiltinPages):
// at once, as app.js applyFeatures is told of it, and then as the server
// has them
self.useForCame = function (list) {
  if (mode !== "window") return;
  const back = list.filter((f) => f.on && featuresOff.has(f.id)).flatMap((f) => f.pages || []);
  if (!back.some((v) => useForOff.has(v))) return;
  useForOff = new Set([...useForOff].filter((v) => !back.includes(v)));
  navSubsAt = "";
  api("settings").then(self.useForSet, () => {});
};

// the pages the server says the picks leave out (app.js's loadSettings):
// on a change, the sidebar or the panel's tabs drawn again
self.useForSet = function (s) {
  const off = new Set(s?.useForHidden || []);
  if (off.size === useForOff.size && [...off].every((v) => useForOff.has(v))) return;
  useForOff = off;
  if (mode === "panel") {
    for (const b of $("#ptabs").querySelectorAll("button")) b.classList.toggle("uf-off", useForOff.has(USEFOR_TABS[b.dataset.ptab]));
    setPanelTab(panelTab);
  }
  if (mode === "window") redraw();
};

// a page the picks left out that came back by itself, being in use: said
// once, and kept
function backOnce() {
  const back = (said().useForBack || []).filter((v) => !backTold.has(v));
  if (!back.length || !$("#modal").hidden) return;
  for (const v of back) backTold.add(v);
  const v = back[0], open = el("button", "text", t("Open"));
  open.type = "button";
  open.onclick = () => show(v);
  status(t("You use {page} now, so it is shown again.", { page: pageName(v) }), "ok", 8000, open);
  post("usefor/show", { pages: back }).catch(() => {});
}

self.useForDrawn = function () {
  more();
  if (view === "settings") (window.renderNavPages || window.useForRowDraw)(); // the count of pages hidden too
};

let seen; // the picks as the last load read them
self.useForLoad = async function (again) {
  // picks changed in another window: the pages they leave out, read again
  const st = state?.settings, now = st ? JSON.stringify([st.useFor, st.useForShown, st.useForChosen]) : "";
  if (seen !== undefined && now !== seen && view !== "settings") api("settings").then(self.useForSet, () => {});
  seen = now;
  if (mode !== "window") return;
  more();
  // picked before the window was in gateway mode, which asks nothing
  if (gatewayMode) return;
  const s = state?.settings || {};
  if (window.bootPrefs?.useForAsk && !s.useForChosen && !s.useForHintOff) {
    const set = ((state.served || 0) > 0 || anyMagpieModels()) || state.agents.some((a) => a.wired);
    if (!set && !asked && $("#modal").hidden) {
      asked = true;
      window.useForSheet("new");
    } else hint(set);
  } else hint(false);
  if (!s.useForChosen) return;
  // Get started was drawn before this module came: its steps for the picks
  const card = $("#view-agents .guide");
  if (card && !card.querySelector(".guide-steps[data-uf]")) renderAgents();
  // a page in use comes back on its own: the server says so on a fresh
  // read, at most a minute apart while the window comes back
  if (again && performance.now() - readAt > 60_000) {
    readAt = performance.now();
    try { self.useForSet(prefs = await api("settings")); } catch { return; }
  }
  backOnce();
};

const st = document.createElement("style");
st.textContent = `
.uf-sheet { grid-template-columns: minmax(0, 1fr); }
.modal .editor.framed.uf-sheet > .ebody { grid-template-columns: minmax(0, 1fr); grid-auto-rows: max-content; align-items: start; gap: 10px; padding-top: 12px; padding-bottom: 14px; }
.uf-sheet .ehead b { font-size: 14px; letter-spacing: -.01em; }
.uf-sheet .uf-sub { margin: 0; font-size: 12.5px; line-height: 1.5; color: var(--fg-2); }
.uf-base { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin: 0 0 4px; font-size: 12px; color: var(--muted); }
.uf-chip { display: inline-flex; align-items: center; padding: 3px 9px; border-radius: 999px; background: var(--pill); color: var(--fg-2); font-size: 11.5px; line-height: 1.35; }
.uf-goals { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(250px, 100%), 1fr)); gap: 8px; }
.uf-goal { display: flex; align-items: flex-start; align-self: stretch; gap: 9px; width: 100%; min-width: 0; padding: 10px 11px; border-radius: 10px; text-align: left; background: var(--card-2); box-shadow: inset 0 0 0 1px var(--line); transition: box-shadow .15s ease, background-color .15s ease; }
.uf-goal.uf-own { grid-column: 1 / -1; }
.uf-goal.on { box-shadow: inset 0 0 0 1px var(--accent); background: var(--accent-soft); }
@supports (color: color-mix(in srgb, red 50%, blue)) {
  .uf-goal.on { box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--accent) 45%, transparent); }
}
.uf-goal:active { transform: scale(.99); }
.uf-tick { flex: none; display: grid; place-items: center; width: 16px; height: 16px; margin-top: 1px; border-radius: 5px; background: var(--card); box-shadow: inset 0 0 0 1px var(--faint); color: var(--accent-fg); transition: background-color .15s ease, box-shadow .15s ease; }
.uf-goal.on .uf-tick { background: var(--accent); box-shadow: none; }
.uf-words { flex: 1; display: flex; flex-direction: column; gap: 3px; min-width: 0; }
.uf-words b { font-size: 13px; line-height: 1.38; font-weight: calc(600 + var(--ui-shift, 0)); color: var(--fg); }
.uf-say { font-size: 11.5px; line-height: 1.45; color: var(--muted); }
.uf-why { display: flex; align-items: flex-start; gap: 6px; margin-top: 3px; font-size: 11.5px; line-height: 1.4; font-weight: calc(500 + var(--ui-shift, 0)); color: var(--green); }
.uf-why::before { content: ""; flex: none; width: 5px; height: 5px; margin-top: 5.5px; border-radius: 50%; background: currentColor; }
@media (hover: hover) and (pointer: fine) {
  .uf-goal:hover { background: var(--pill); }
  .uf-goal:hover .uf-tick { box-shadow: inset 0 0 0 1px var(--muted); }
  .uf-goal.on:hover { background: var(--sel); }
  .uf-goal.on:hover .uf-tick { box-shadow: none; }
}
@supports (color: color-mix(in srgb, red 50%, blue)) {
  @media (hover: hover) and (pointer: fine) {
    .uf-goal.on:hover { box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--accent) 60%, transparent); }
  }
}
.modal .editor.framed.uf-sheet > .bar { min-height: 48px; padding: 8px 18px; gap: 8px; flex-wrap: wrap; justify-content: flex-end; }
.uf-sheet .bar .text { padding: calc(5px + var(--trim, 0px)) 11px; }
.uf-hint { display: flex; align-items: center; gap: 10px; margin: 0 0 12px; padding: 8px 8px 8px 14px; border-radius: 10px; background: var(--card); box-shadow: inset 0 0 0 1px var(--line); }
.uf-hint-t { flex: 1; min-width: 0; color: var(--fg-2); }
.uf-x { display: grid; place-items: center; width: 24px; height: 24px; border-radius: 6px; color: var(--faint); }
@media (hover: hover) and (pointer: fine) { .uf-x:hover { color: var(--fg-2); background: var(--pill-hover); } }
.uf-more { margin: 6px 0 0; }
.uf-more-h { display: flex; align-items: center; gap: 6px; width: 100%; padding: 4px 10px; font-size: 12px; color: var(--muted); }
.uf-more-h em { font-style: normal; color: var(--faint); font-variant-numeric: tabular-nums; }
.uf-more-h svg { transition: transform .2s cubic-bezier(.23, 1, .32, 1); }
.uf-more-h[aria-expanded="true"] svg { transform: rotate(90deg); }
.uf-more-row { display: flex; align-items: center; gap: 8px; padding: 2px 4px 2px 10px; color: var(--muted); }
.uf-more-row .nav-ic { flex: none; opacity: .7; }
.uf-more-n { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.uf-more-row .text { padding: 2px 6px; font-size: 12px; }
/* the header's: a tab's height and ink, the last in the row; once the tabs
   scroll it stays at their end, over the one passing under it */
.top #nav > .uf-strip { display: grid; place-items: center; flex: none; order: 1; width: 26px; padding: 0; }
.uf-strip svg { box-sizing: content-box; padding: 5px 6px; border-radius: 6px; }
.top #nav > .uf-strip.open { color: var(--fg-2); }
.uf-strip.open svg { background: var(--pill); }
.top.packed #nav > .uf-strip { position: sticky; right: -2px; z-index: 2; border-radius: 0; background: var(--ground); }
.pop.proto-menu.uf-menu { width: max-content; min-width: 190px; max-width: min(300px, calc(100vw - 16px)); }
.uf-menu .pm-item { align-items: center; }
.uf-menu .nav-ic { display: block; flex: none; width: 16px; height: 16px; color: var(--muted); }
.uf-menu .uf-gap { margin: 4px 8px; border-top: .5px solid var(--line); }
.uf-more-adjust { display: block; padding: 4px 10px; font-size: 12px; color: var(--accent); text-align: left; }
@media (prefers-reduced-motion: reduce) { .uf-goal:active { transform: none; } .uf-more-h svg { transition: none; } }
`;
document.head.append(st);
// The page applied Reduce motion before this stylesheet arrived.
if (document.documentElement.dataset.motion === "reduce") window.holdStill(true);
