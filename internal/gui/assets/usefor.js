// What the user does with magpie (usefor.go): a sheet of picks asked once
// of a new user, offered on the Agents page to one from before with what
// they use ticked already, and changed later from Settings › General. A
// pick adds its pages to the sidebar; the ones no pick needs wait under
// "More" at the sidebar's foot, a click from coming back. The server says
// which pages go (useForHidden), app.js leaves them out (navHides,
// setPanelTab); this draws the rest, and the change. app.js imports it
// after each load and with each settings read, so it weighs nothing on the
// core.

const GOALS = [
  { id: "own", title: "Your data is yours, not tied to an agent", say: "Memory, conversations, instructions, MCP and Skills stay with you. A preference you told Claude Code is still known in Codex." },
  { id: "sub", title: "Use the subscriptions you already pay for", say: "Claude, ChatGPT and Copilot plans, for any agent" },
  { id: "pool", title: "Use several accounts together", say: "When one runs out the next takes over, and warm-ups start on time" },
  { id: "route", title: "Give each task the right model", say: "Hard work to a strong model, easy work to a cheap one, another when one fails" },
  { id: "usage", title: "See usage and spending", say: "Allowances, tokens and spending, by agent, model and account" },
  { id: "mask", title: "Keep secrets from vendors", say: "Keys, passwords and emails become placeholders before a request leaves" },
  { id: "share", title: "Use it from other devices or people", say: "Over the LAN, remotely or in Docker, with a limit for each key" },
];
const BASE = ["Change an agent's model", "Add model sources", "Add plugins"];
const FRESH = ["own", "sub", "pool"]; // a new user's picks to start from
let asked = false, moreOpen = false, readAt = 0, backTold = new Set();

// the picks as the last state read says them, the pages as the server
// said last: a Settings read, else boot's
const said = () => ({ ...prefs, ...state?.settings, useForHidden: prefs?.useForHidden ?? window.bootPrefs?.useForHidden, useForBack: prefs?.useForBack ?? window.bootPrefs?.useForBack });
const picksOf = (s) => s.useForChosen ? s.useFor || [] : [];
const pageName = (v) => {
  const b = $(`#nav button[data-view="${v}"]`);
  return (b?.querySelector("span[data-t]") || b?.querySelector("span"))?.textContent || v;
};

async function post(path, body) {
  const s = await api(path, body);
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
  const s = said(), before = from === "before";
  const why = before ? await inUse() : {};
  const had = picksOf(s);
  const on = new Set(had.includes("all") ? GOALS.map((g) => g.id) : had.length ? had : before ? GOALS.filter((g) => why[g.id]).map((g) => g.id) : FRESH);
  let answered = false;
  const ed = el("div", "editor uf-sheet");
  const head = el("div", "ehead");
  head.append(el("b", "", t(before ? "Ticked by how you use magpie now" : "What do you want to do with magpie?")));
  ed.append(head);
  ed.append(el("p", "uf-sub", t(before ? "What you use stays. The rest goes under “More features” in the sidebar, a click from coming back." : "Pick a few, and only what you need stays. You can change it any time.")));
  const base = el("div", "uf-base");
  base.append(el("span", "uf-base-h", t("Everyone gets:")));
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
  const all = el("button", "text", t(before ? "Keep it as it is" : "Show everything, I'll look around"));
  const ok = el("button", "text primary", t(before ? "Done" : "Start using magpie"));
  all.type = ok.type = "button";
  const send = async (goals, b) => {
    answered = true;
    all.disabled = ok.disabled = true;
    b.classList.add("busy");
    try {
      await post("usefor", { goals });
      closeModal();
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
  openModal(ed);
  ok.focus(NO_SCROLL);
  // Escape puts it away, as the scrim does
  const esc = (e) => {
    if (e.key !== "Escape" || e.defaultPrevented || e.isComposing || !ed.isConnected) return;
    e.preventDefault();
    closeModal();
  };
  document.addEventListener("keydown", esc);
  // closed without an answer: a new user isn't asked again (Settings ›
  // General has it); a user from before keeps the offer until its ×
  const seen = new MutationObserver(() => {
    if (ed.isConnected && !$("#modal").hidden && !$("#modal").classList.contains("out")) return;
    seen.disconnect();
    document.removeEventListener("keydown", esc);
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
  h.append(el("span", "uf-hint-t", t("magpie can now trim the sidebar to how you use it.")), go, x);
  page.prepend(h);
}

// ---------- More, at the sidebar's foot ----------

function more() {
  // in the sidebar's own order
  const nav = $("#nav"), off = [...(nav?.querySelectorAll(":scope > button[data-view]") || [])].filter((b) => useForOff.has(b.dataset.view) && !featureHides(b)).map((b) => b.dataset.view);
  let box = document.querySelector(".uf-more");
  if (!sideNav() || !off.length) return box?.remove();
  if (!box) {
    box = el("div", "uf-more");
    const h = el("button", "uf-more-h");
    h.type = "button";
    h.onclick = () => { moreOpen = !moreOpen; more(); };
    box.append(h, el("div", "uf-more-list"));
  }
  if (box.previousElementSibling !== nav) nav.after(box);
  const h = box.firstElementChild, list = box.lastElementChild;
  h.replaceChildren(el("span", "", t("More features")), el("em", "", String(off.length)), svg("M6 4.5 9.5 8 6 11.5", 10, 1.6));
  h.setAttribute("aria-expanded", String(moreOpen));
  list.hidden = !moreOpen;
  const rows = off.map((v) => {
    const r = el("div", "uf-more-row"), b = nav.querySelector(`button[data-view="${v}"]`);
    r.dataset.view = v;
    const ic = b.querySelector(".nav-ic")?.cloneNode(true);
    const open = el("button", "text", t("Open"));
    open.type = "button";
    open.onclick = async () => {
      open.disabled = true;
      try {
        await post("usefor/show", { pages: [v] });
        show(v);
      } catch (err) {
        statusErr(err);
      }
      open.disabled = false;
    };
    r.append(...(ic ? [ic] : []), el("span", "uf-more-n", pageName(v)), open);
    return r;
  });
  const adjust = el("button", "uf-more-adjust", t("Change how I use magpie…"));
  adjust.type = "button";
  adjust.onclick = () => window.useForSheet();
  list.replaceChildren(...rows, adjust);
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
  mask: ["Turn masking on", "Secrets become placeholders before a request leaves", "masking"],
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

// the pages the server says the picks leave out (app.js's useForApply):
// on a change, the sidebar or the panel's tabs drawn again
self.useForSet = function (s) {
  const off = new Set(s?.useForHidden || []);
  if (off.size === useForOff.size && [...off].every((v) => useForOff.has(v))) return;
  useForOff = off;
  if (mode === "panel") {
    for (const b of $("#ptabs").querySelectorAll("button")) b.classList.toggle("uf-off", useForOff.has(USEFOR_TABS[b.dataset.ptab]));
    setPanelTab(panelTab);
  }
  if (mode !== "window") return;
  navHides();
  if (!sideNav()) slide($("#nav"), "nav");
  navSubsAt = "";
  navSubs();
  useForDrawn();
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
  status(t("You use {page} now, so it is back in the sidebar.", { page: pageName(v) }), "ok", 8000, open);
  post("usefor/show", { pages: back }).catch(() => {});
}

self.useForDrawn = function () {
  more();
  if (view === "settings") window.useForRowDraw();
};

let seen; // the picks as the last load read them
self.useForLoad = async function (again) {
  // picks changed in another window: the pages they leave out, read again
  const st = state?.settings, now = st ? JSON.stringify([st.useFor, st.useForShown, st.useForChosen]) : "";
  if (seen !== undefined && now !== seen && view !== "settings") api("settings").then(self.useForSet, () => {});
  seen = now;
  if (mode !== "window") return;
  more();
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
.uf-more-adjust { display: block; padding: 4px 10px; font-size: 12px; color: var(--accent); text-align: left; }
@media (prefers-reduced-motion: reduce) { .uf-goal:active { transform: none; } .uf-more-h svg { transition: none; } }
`;
document.head.append(st);
