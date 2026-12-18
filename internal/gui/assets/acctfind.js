// Many accounts in one subscription's editor (zaizai on Discord, 400+
// ChatGPT accounts): a search over its Accounts box, by name, email, seat
// or plan, with a plan menu while the accounts have more than one plan;
// and every list with a line per account (Resets, Warm up, Proxy) folded
// under its count, opened by a click, the search narrowing it too.
// advgroups.js and autoresetown.js import this, so it is here before an
// editor or those lists draw; it weighs nothing on the core.

const FIND_OVER = 9; // the search Select shows too (accountsbox.js)
const FOLD_OVER = 8; // as a provider's keys fold (KEYS_FOLD)

// each editor's search, kept while it is open: p.id → { editor, q, plan }
const finds = new Map();
// the folds opened, by list, for as long as the window is open
const opened = new Set();

function findOf(id) {
  let s = finds.get(id);
  if (!s || s.editor !== draft) finds.set(id, s = { editor: draft, q: "", plan: "" });
  return s;
}

const planOf = (a, l) => accountPlan({ ...l, agent: a.agent, builtin: a.builtin }) || "";

// keeps(p, s): which accounts the search s lets through, by user; null when
// it lets every one through
function keeps(p, s) {
  const words = s.q.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length && !s.plan) return null;
  const a = p.account || {}, by = new Map();
  for (const l of a.logins || []) {
    const u = String(l.user), plan = planOf(a, l);
    const text = [accountShownOf(p, u), accountUserOf(p, u), u, accountSeatOf(p, u), plan].filter(Boolean).join(" ").toLowerCase();
    by.set(u.toLowerCase(), (!s.plan || plan === s.plan) && words.every((w) => text.includes(w)));
  }
  return (user) => !!by.get(String(user).toLowerCase());
}

// the search of the editor a list sits in, if it narrows anything; one
// not in the page yet is being drawn for the editor
function keepsAt(node) {
  if (!editing || (node.isConnected && !node.closest(".editor"))) return null;
  const s = finds.get(editing), p = provList()?.find((x) => x.id === editing);
  return s && p && s.editor === draft ? keeps(p, s) : null;
}

// every fold drawn again, and the proxies' Select's ticks with them
const refold = () => {
  document.querySelectorAll(".acct-fold").forEach((f) => f.refold?.());
  bulkOf?.sync?.();
};

window.acctFind = function (list, p, logins, a) {
  if (!p || editing !== p.id || logins.length <= FIND_OVER) return;
  const s = findOf(p.id);
  const plans = new Map();
  for (const l of logins) { const n = planOf(a, l); if (n) plans.set(n, (plans.get(n) || 0) + 1); }
  if (!plans.has(s.plan)) s.plan = "";
  const rows = [...list.children].filter((r) => r.dataset.accountId);
  if (!rows.length) return;
  const bar = el("div", "login-pick-bar login-pick-find acct-find");
  const q = input(s.q, t("Find an account"), "search");
  q.setAttribute("aria-label", t("Find an account"));
  bar.append(q);
  let menu = null;
  if (plans.size > 1) {
    menu = el("button", "sess-pick login-pick-filter");
    menu.type = "button";
    menu.setAttribute("aria-label", t("Plan"));
    menuOf(menu);
    menu.append(el("span", "", s.plan || t("All plans")), svg(CHEV, 11, 1.6));
    menu.onclick = (e) => {
      e.stopPropagation();
      if (menu.classList.contains("open")) return closeProtoMenu();
      const opts = [{ v: "", name: t("All plans"), note: "" }, ...[...plans].map(([v, n]) => ({ v, name: v, note: String(n) }))];
      openProtoMenu(menu, opts, s.plan, (v) => {
        s.plan = v;
        menu.firstChild.textContent = v || t("All plans");
        apply();
      }, "Plan", "sess-menu", "right");
    };
  }
  if (menu) bar.append(menu);
  // Select goes at the end of the same bar
  const start = list.querySelector(":scope > .login-pick-start");
  if (start) bar.append(start);
  list.prepend(bar);
  const none = el("div", "hint login-pick-none acct-find-none", t("No account matches"));
  rows.at(-1).after(none);
  // an order is changed with every account in sight: a hidden one would
  // take a place the reader didn't see
  for (const r of rows) {
    const down = r.onpointerdown, key = r.onkeydown;
    if (down) r.onpointerdown = (e) => { if (!list.classList.contains("finding")) down.call(r, e); };
    if (key) r.onkeydown = (e) => { if (!list.classList.contains("finding")) key.call(r, e); };
  }
  function apply() {
    const keep = keeps(p, s);
    let first = null;
    for (const r of rows) {
      r.hidden = !!keep && !keep(r.dataset.accountId);
      r.classList.remove("acct-first");
      if (!r.hidden && !first) first = r;
    }
    first?.classList.add("acct-first");
    none.hidden = !!first;
    list.classList.toggle("finding", !!keep);
    menu?.classList.toggle("set", !!s.plan);
    refold();
  }
  q.oninput = () => { s.q = q.value; apply(); };
  // Escape clears the search first, then closes the editor
  q.onkeydown = (e) => {
    if (e.key === "Escape" && !q.value) return;
    e.stopPropagation();
    if (e.key === "Escape") { e.preventDefault(); q.value = ""; q.oninput(); }
  };
  apply();
};

// acctFoldRows: rows, one per account (data-user), folded under one line
// saying how many, over eight of them; key names the list, so a fold
// opened stays open as the list is drawn again. In a .list of .row.pref
// rows the line is a row too; elsewhere (the proxies' box) a button.
window.acctFoldRows = function (rows, key) {
  const at = rows[0]?.parentElement;
  at?.querySelector(`:scope > .acct-fold[data-fold="${key}"]`)?.remove();
  if (rows.length <= FOLD_OVER) return;
  const b = el("button", "acct-fold-btn");
  b.type = "button";
  const head = rows[0].classList.contains("pref") ? el("div", "row pref acct-fold") : b;
  if (head !== b) {
    const who = el("div", "who");
    who.append(b);
    head.append(who);
  }
  head.classList.add("acct-fold");
  head.dataset.fold = key;
  b.onclick = () => {
    opened.has(key) ? opened.delete(key) : opened.add(key);
    head.refold();
  };
  head.refold = () => {
    const keep = keepsAt(head), open = opened.has(key);
    let n = 0;
    for (const r of rows) {
      const ok = !keep || keep(r.dataset.user);
      if (ok) n++;
      r.hidden = !open || !ok;
    }
    b.textContent = keep ? t("{n} of {m} accounts", { n, m: rows.length }) : t("{n} accounts", { n: rows.length });
    b.setAttribute("aria-expanded", open);
  };
  rows[0].before(head);
  head.refold();
};

// accountProxyPicker: one proxy per account of a subscription holding
// several (gakki: one Codex account through one proxy, another through
// another) — the provider's own (the row above), none, or its own address;
// the lines folded over eight, with a Select (acctProxies). Here, not in
// the core: an editor waits for this file (advMod) before it draws.
const ACCOUNT_PROXY_HINT = "Each account can go through a proxy of its own; Provider's proxy is the one above";
window.accountProxyPicker = function (a, p) {
  const ls = [...(a?.logins || [])];
  ls.sort((x, y) => (y.active ? 1 : 0) - (x.active ? 1 : 0));
  const b = proxyLines(ls.map((l) => ({ k: l.user.toLowerCase(), name: accountShownOf(p, l.user), user: l.user })), ACCOUNT_PROXY_HINT);
  if (b) acctProxies(b);
  return b;
};

// acctProxies: the editor's line per account under Proxy, folded over
// eight (acctFoldRows), and then a Select at the fold's end that gives
// one proxy to the ticked accounts at once (zaizai on Discord): a
// line like each account's, for the ones ticked, and Apply puts it on each.
// Like every line it is the draft's until Save; the line itself is kept
// under a key no save reads (not enumerable).
const BULK = "\u0000selected";
let bulkOf = null; // the draft whose Select is open, and its ticks
window.acctProxies = function (box) {
  const rows = [...box.querySelectorAll(":scope > .acct-proxy")];
  acctFoldRows(rows, "proxy");
  if (rows.length <= FOLD_OVER) return;
  const head = el("div", "acct-proxy-head");
  const fold = box.querySelector(":scope > .acct-fold");
  head.append(fold);
  const start = el("button", "text acct-proxy-start", t("Select"));
  start.type = "button";
  head.append(start);
  box.prepend(head);
  const ps = draft.accountProxies;
  const draw = () => {
    const on = bulkOf?.editor === draft;
    start.hidden = on;
    box.querySelector(":scope > .acct-proxy-bulk")?.remove();
    for (const r of rows) tickOf(r, on);
    if (!on) return void (bulkOf = null, delete ps[BULK]);
    if (!Object.hasOwn(ps, BULK)) Object.defineProperty(ps, BULK, { value: { mode: "", url: "" }, writable: true, configurable: true, enumerable: false });
    const bar = el("div", "acct-proxy-bulk");
    const all = Object.assign(el("input"), { type: "checkbox" });
    const allLabel = el("label", "login-pick-all");
    allLabel.append(all, el("span", "", t("Select all")));
    const done = Object.assign(el("button", "text", t("Done")), { type: "button" });
    const top = el("div", "acct-proxy-bulk-top");
    top.append(allLabel, el("span", "grow"), done);
    const line = proxyLine({ k: BULK, name: "" });
    line.classList.add("acct-proxy-for");
    const apply = Object.assign(el("button", "text acct-proxy-apply", t("Apply")), { type: "button" });
    line.querySelector(".proxy-row").append(apply);
    bar.append(top, line);
    head.after(bar);
    // the accounts the search leaves are the ones Select counts and Apply
    // changes: a tick out of sight changes nothing the reader can't see
    const seen = () => { const keep = keepsAt(box); return rows.filter((r) => !keep || keep(r.dataset.user)); };
    const sync = () => {
      const s = seen(), n = s.filter((r) => bulkOf.ticked.has(r.dataset.user)).length;
      all.checked = n > 0 && n === s.length;
      all.indeterminate = n > 0 && n < s.length;
      line.querySelector(".who").textContent = t("{n} selected", { n });
      apply.disabled = !n;
      for (const r of rows) { const c = r.querySelector(".acct-proxy-tick"); if (c) c.checked = bulkOf.ticked.has(r.dataset.user); }
    };
    bulkOf.sync = sync;
    all.onchange = () => {
      for (const r of seen()) all.checked ? bulkOf.ticked.add(r.dataset.user) : bulkOf.ticked.delete(r.dataset.user);
      sync();
    };
    done.onclick = () => { bulkOf = null; draw(); start.focus(NO_SCROLL); };
    apply.onclick = () => {
      const v = ps[BULK];
      for (const r of seen()) {
        if (!bulkOf.ticked.has(r.dataset.user)) continue;
        const k = r.dataset.user.toLowerCase();
        ps[k] = { ...v };
        // the line drawn again in place, the fold's and the search's hold on it kept
        r.replaceChildren(...proxyLine({ k, name: r.querySelector(".who").title, user: r.dataset.user }).childNodes);
        tickOf(r, true);
      }
      sync();
    };
    sync();
  };
  // a tick before each account's name while Select is open
  const tickOf = (r, on) => {
    r.querySelector(".acct-proxy-tick")?.remove();
    if (!on) return;
    const c = Object.assign(el("input", "acct-proxy-tick"), { type: "checkbox" });
    c.setAttribute("aria-label", r.querySelector(".who").title);
    c.onchange = () => { c.checked ? bulkOf.ticked.add(r.dataset.user) : bulkOf.ticked.delete(r.dataset.user); bulkOf.sync?.(); };
    r.querySelector(".who").prepend(c);
  };
  start.onclick = () => {
    bulkOf = { editor: draft, ticked: new Set() };
    // the accounts' lines in sight to tick
    if (!opened.has("proxy")) fold.click();
    draw();
  };
  draw();
};
