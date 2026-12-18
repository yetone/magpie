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

const refold = () => document.querySelectorAll(".acct-fold").forEach((f) => f.refold?.());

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
// the lines folded over eight. Here, not in the core: an editor waits for
// this file (advMod) before it draws.
const ACCOUNT_PROXY_HINT = "Each account can go through a proxy of its own; Provider's proxy is the one above";
window.accountProxyPicker = function (a, p) {
  const ls = [...(a?.logins || [])];
  ls.sort((x, y) => (y.active ? 1 : 0) - (x.active ? 1 : 0));
  const b = proxyLines(ls.map((l) => ({ k: l.user.toLowerCase(), name: accountShownOf(p, l.user), user: l.user })), ACCOUNT_PROXY_HINT);
  if (b) acctFoldRows([...b.querySelectorAll(":scope > .acct-proxy")], "proxy");
  return b;
};
