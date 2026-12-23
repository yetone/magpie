// Two parts of the provider editor's Accounts box, drawn by app.js's
// renderAccounts through the window hooks below. advgroups.js imports this,
// and an editor waits for advgroups.js, so it is here before an editor
// draws; it weighs nothing on the core.
//
// accountPoolEnds: how a pool ends at its caps (plugins#349).
//
// Select (StringKe on X: dozens of Kiro accounts, some kept and the rest
// cleared without a Remove each): a box of three accounts or more has
// Select at its head, which turns the box into a list of ticks, until Done
// or Escape. A search shows over nine accounts, and a status menu while
// some are switched off or need signing in again. Remove asks once, naming
// each ticked account, and posts them to login/forget-many, which removes
// each as its own Remove would (provider.ForgetSelectedLogins). One that
// wasn't removed stays ticked under its reason, to be tried again.

window.accountPoolEnds = function (p, logins, isOn) {
  const capped = (l) => accountCapOf(p, l.user) || windowCapsOf(p, l.user);
  // near a share or an amount alone: a window kept to its pace is told
  // free by the time, not by a new reading
  const near = (l) => { const k = l.user.toLowerCase(); return accountCapOf(p, l.user) || Object.keys({ ...p.accountWindowCaps?.[k], ...p.accountWindowAmounts?.[k] }).length; };
  if (!(logins.some(capped) || p.capStop || p.capCareful)) return null;
  const box = el("div", "pool-ends");
  for (const [k, say, tip] of [["capStop", "Don't go to fallbacks when every account is at its cap", "Off: once every account in use is at its cap, requests go on to this provider's fallbacks (other providers or keys). On: they get 429 and nothing else is tried."],
    ["capCareful", "Check usage again near a cap", "On: an account near its cap has its usage read again before a request. One whose usage can't be read is held."]]) {
    if (k === "capCareful" && !p[k] && !logins.some(near)) continue;
    const [l, c] = tick(t(say), !!p[k]);
    l.title = t(tip);
    c.onchange = () => accountAction("provider/" + k.toLowerCase(), { id: p.id, [k]: c.checked }, t("Saved"));
    box.append(l);
  }
  const open = logins.filter((l) => isOn(l) && !capped(l)).map((l) => shownText(p, l.user));
  if (open.length) box.append(el("span", "note", t("No cap on {users}: used to 100% of each window", { users: open.join(", ") })));
  return box;
};

const STATUSES = [["", "All accounts"], ["off", "Switched off"], ["out", "Sign-in required"]];
// the Select mode of the editor it was started in, else null
let picking = null;

// Select at the box's head, for three accounts or more: two are removed as
// quickly one by one
window.loginPickStart = function (list, p, logins) {
  if (logins.length < 3) return;
  const b = el("button", "text login-pick-start", t("Select"));
  b.type = "button";
  b.onclick = () => {
    if (editing !== p.id) return;
    picking = { editor: draft, selected: new Set(), query: "", filter: "", failures: [], busy: false, focus: true };
    renderProviders();
  };
  list.append(b);
};

// drawLoginPicks draws the Select mode into list, and says whether it did
window.drawLoginPicks = function (list, p, logins, signedOut, isOn) {
  if (!picking) return false;
  if (picking.editor !== draft) return picking = null, false;
  const pick = picking;
  const rows = logins.map((l) => ({
    id: l.user, name: accountShownOf(p, l.user), user: accountUserOf(p, l.user) || l.user,
    status: signedOut(l) ? "out" : isOn(l) ? "" : "off", active: l.active,
  }));
  const ids = new Set(rows.map((r) => r.id));
  for (const id of pick.selected) if (!ids.has(id)) pick.selected.delete(id);
  const statuses = STATUSES.filter(([v]) => !v || rows.some((r) => r.status === v));
  if (!statuses.some(([v]) => v === pick.filter)) pick.filter = "";

  const bar = el("div", "login-pick-bar");
  const all = Object.assign(el("input"), { type: "checkbox" });
  const allLabel = el("label", "login-pick-all");
  allLabel.append(all, el("span", "", t("Select all")));
  const count = el("span", "note login-pick-count");
  count.setAttribute("role", "status");
  const remove = Object.assign(el("button", "text danger", t("Remove")), { type: "button" });
  const done = Object.assign(el("button", "text", t("Done")), { type: "button" });
  let query = null, menu = null;
  if (rows.length > 9) {
    query = input(pick.query, t("Find an account"), "search");
    query.setAttribute("aria-label", t("Find an account"));
  }
  if (statuses.length > 1) {
    menu = el("button", "sess-pick login-pick-filter");
    menu.type = "button";
    menu.setAttribute("aria-label", t("Account status"));
    menuOf(menu);
    const label = () => t(statuses.find(([v]) => v === pick.filter)[1]);
    menu.append(el("span", "", label()), svg(CHEV, 11, 1.6));
    menu.onclick = (e) => {
      e.stopPropagation();
      if (menu.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(menu, statuses.map(([v, name]) => ({ v, name, note: "" })), pick.filter, (v) => {
        pick.filter = v;
        menu.classList.toggle("set", !!v);
        menu.firstChild.textContent = label();
        draw();
      }, "Account status", "sess-menu", "right");
    };
    menu.classList.toggle("set", !!pick.filter);
  }
  bar.append(allLabel, count, el("span", "grow"), remove, done);
  if (query || menu) {
    const find = el("div", "login-pick-bar login-pick-find");
    find.append(...[query, menu].filter(Boolean));
    list.append(find);
  }
  const failures = el("ul", "login-pick-errors");
  if (pick.failures.length) failures.setAttribute("role", "alert");
  for (const f of pick.failures) failures.append(el("li", "", removalFailure(f)));
  const found = el("div", "login-pick-rows");
  list.append(bar, failures, found);

  let shown = [], checks = new Map();
  const sync = () => {
    const n = shown.filter((r) => pick.selected.has(r.id)).length;
    all.checked = n > 0 && n === shown.length;
    all.indeterminate = n > 0 && n < shown.length;
    all.disabled = pick.busy || !shown.length;
    remove.disabled = pick.busy || !pick.selected.size;
    done.disabled = pick.busy;
    if (query) query.disabled = pick.busy;
    if (menu) menu.disabled = pick.busy;
    count.textContent = pick.selected.size ? t("{n} selected", { n: pick.selected.size }) : "";
    for (const [id, cb] of checks) {
      cb.checked = pick.selected.has(id);
      cb.disabled = pick.busy;
    }
  };
  const draw = () => {
    const words = pick.query.trim().toLowerCase().split(/\s+/).filter(Boolean);
    shown = rows.filter((r) => (!pick.filter || r.status === pick.filter) &&
      words.every((w) => `${r.name} ${r.user} ${r.id}`.toLowerCase().includes(w)));
    checks = new Map();
    found.replaceChildren();
    for (const r of shown) {
      const row = el("label", "acc login-pick-row");
      const cb = Object.assign(el("input"), { type: "checkbox" });
      checks.set(r.id, cb);
      cb.onchange = () => {
        cb.checked ? pick.selected.add(r.id) : pick.selected.delete(r.id);
        sync();
      };
      const who = el("span", "login-pick-who");
      who.append(el("span", "n", r.name));
      if (r.name !== r.user) who.append(el("span", "note", r.user));
      row.append(cb, who);
      const status = r.status ? STATUSES.find(([v]) => v === r.status)[1] : r.active ? "First" : "";
      if (status) row.append(el("span", "note", t(status)));
      found.append(row);
    }
    if (!shown.length) found.append(el("div", "hint login-pick-none", t("No account matches")));
    sync();
  };
  if (query) query.oninput = () => { pick.query = query.value; draw(); };
  all.onchange = () => {
    for (const r of shown) all.checked ? pick.selected.add(r.id) : pick.selected.delete(r.id);
    sync();
  };
  const close = () => {
    picking = null;
    renderProviders();
    document.querySelector(".editor .login-pick-start")?.focus(NO_SCROLL);
  };
  done.onclick = close;
  // Escape leaves Select, not the editor: the search's first clears it
  list.onkeydown = (e) => {
    if (e.key !== "Escape" || document.querySelector(".proto-menu")) return;
    e.preventDefault();
    e.stopPropagation();
    if (pick.busy) return;
    if (e.target === query && query.value) query.oninput(query.value = "");
    else close();
  };
  if (query) query.onkeydown = (e) => { e.stopPropagation(); list.onkeydown(e); };
  remove.onclick = () => removePicked(p, pick, rows.filter((r) => pick.selected.has(r.id)), list, sync);
  if (pick.busy) list.setAttribute("aria-busy", "true");
  draw();
  if (pick.focus) {
    pick.focus = false;
    const first = query || all;
    queueMicrotask(() => first.isConnected && first.focus(NO_SCROLL));
  }
  return true;
};

function removalFailure({ name, error }) {
  return t("{name} wasn't removed: {error}", { name, error: t(error) });
}

async function removePicked(p, pick, rows, list, sync) {
  if (pick.busy || !rows.length) return;
  const names = el("ul", "confirm-names");
  for (const r of rows) names.append(el("li", "", r.name === r.user ? r.name : `${r.name} (${r.user})`));
  const title = rows.length === 1 ? t("Remove {name}?", { name: rows[0].name }) : t("Remove {n} accounts?", { n: rows.length });
  const message = document.createDocumentFragment();
  message.append(t("These accounts will be removed from magpie."));
  const agent = p.account.agent;
  if ((agent === "claude" || agent === "codex") && rows.some((r) => r.active)) {
    message.append(" ", t("Removing the current account may switch the app to another account or sign it out."));
  }
  message.append(names);
  if (!await confirmAction(title, message, t("Remove"))) return;
  if (picking !== pick || draft !== pick.editor) return;
  pick.busy = true;
  list.setAttribute("aria-busy", "true");
  if (list.isConnected) sync();
  else renderProviders();

  let reply;
  try {
    reply = await api("login/forget-many", { agent, users: rows.map((r) => r.id) });
  } catch (e) {
    pick.busy = false;
    // the reply lost after the removals were done: the list as it is now
    try { providers = await api("providers"); } catch { /* the last list */ }
    renderProviders();
    statusErr(e);
    return;
  }
  providers = reply.providers;
  const byId = new Map(rows.map((r) => [r.id.toLowerCase(), r]));
  const failures = reply.results.filter((r) => r.error).map((r) => ({ ...r, name: byId.get(r.user.toLowerCase())?.name || r.user }));
  const n = reply.results.length - failures.length;
  if (picking === pick && draft === pick.editor) {
    pick.busy = false;
    pick.failures = failures;
    pick.selected = new Set(failures.map((r) => byId.get(r.user.toLowerCase())?.id || r.user));
    pick.focus = true;
    if (!failures.length) picking = null;
    if (!providers.providers.some((x) => x.id === p.id)) editing = draft = picking = null;
  }
  renderProviders();
  if (draft === pick.editor && picking !== pick) document.querySelector(".editor .login-pick-start")?.focus(NO_SCROLL);
  if (failures.length && picking !== pick) status(failures.map(removalFailure).join(" · "), "warn");
  else if (n) saidMoved(t(n === 1 ? "1 account removed" : "{n} accounts removed", { n }));
  try { state = await api("state"); renderAgents(); } catch (e) { statusErr(e); }
}
