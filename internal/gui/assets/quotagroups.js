// A custom provider's Quota groups, under its Balance field
// (FrankYa25198244 on X): the allowances its vendor keeps apart under one
// key, a month's total and the overseas models' share of it, each named,
// with where its used and limit are in the reply. magpie reads them beside
// the balance and shows each on the provider's card with its own curve and
// alert (provider/quota_groups.go). Statistics only: shown and kept, never
// stopping the key; without it, a used-up group stops the key for the
// models it counts. What is rarely set (its own URL, reset, credits that
// expire unspent and when, period, models, alert) folds under each group's Advanced.
// app.js imports this as the editor is drawn, with Check balance, which
// lives here too, so neither weighs on the core. The groups go into the
// draft only once changed: a save that leaves them out keeps what was saved.
const PERIODS = [["", "None"], ["day", "Every day"], ["week", "Every week"], ["month", "Every month"]];

window.quotaGroupFields = function (p) {
  const gs = draft.quotaGroups ?? (p?.quotaGroups || []).map((g) => ({ ...g, models: [...(g.models || [])] }));
  const touch = () => { draft.quotaGroups = gs; };
  const box = el("div", "qgs");
  const add = el("button", "text action qg-add", t("Add quota group"));
  add.type = "button";
  const draw = (focus) => {
    box.replaceChildren(...gs.map(card), add);
    add.hidden = gs.length >= 12;
    if (focus != null) box.children[focus]?.querySelector("input")?.focus(NO_SCROLL);
  };
  add.onclick = () => { gs.push({ name: "", used: "", limit: "" }); touch(); draw(gs.length - 1); };
  const text = (g, k, ph, label) => {
    const i = input(g[k], ph);
    i.classList.add("qg-" + k);
    i.oninput = () => { g[k] = i.value; touch(); };
    return label ? field(label, i) : i;
  };
  // an app menu on a pill, as the editor's other picks are
  const pill = (label, now, open) => {
    const b = el("button", "sess-pick");
    b.type = "button";
    b.setAttribute("aria-label", label);
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    const show = () => b.replaceChildren(el("span", "", now()), svg(CHEV, 11, 1.6));
    show();
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeProtoMenu();
      open(b, show);
    };
    return b;
  };
  const card = (g, i) => {
    const c = el("div", "qg");
    c.dataset.name = g.name || "";
    const name = text(g, "name", t("e.g. Overseas models"));
    name.setAttribute("aria-label", t("Name"));
    name.addEventListener("input", () => { c.dataset.name = name.value; });
    const [stats, sc] = tick(t("Statistics only"), !!g.statsOnly);
    stats.classList.add("qg-stats");
    stats.title = t("Shown and kept in history, but never stops the key when used up; without it, a used-up group stops the key for its models");
    sc.onchange = () => { g.statsOnly = sc.checked; touch(); };
    const rm = el("button", "text qg-rm", t("Remove"));
    rm.type = "button";
    rm.onclick = () => { gs.splice(i, 1); touch(); draw(); };
    const top = el("div", "qg-top");
    top.append(name, stats, rm);
    const grid = el("div", "qg-in");
    grid.append(...text(g, "used", "$data.month.used", t("Used")), ...text(g, "limit", "100", t("Limit")));
    const [fold, inner] = advFold({ cls: "qg-adv", inner: "qg-in" });
    const method = segs([["", "GET"], ["POST", "POST"]], g.method === "POST" ? "POST" : "", (v) => { g.method = v; touch(); });
    method.setAttribute("role", "group");
    method.setAttribute("aria-label", t("Request method"));
    const url = text(g, "url", t("Same as the Balance URL"));
    url.type = "url";
    const ask = el("div", "pair bal-ask");
    ask.append(method, url);
    const period = pill(t("Period"), () => t(PERIODS.find(([v]) => v === (g.period || ""))?.[1] || "None"), (b, show) =>
      openProtoMenu(b, PERIODS.map(([v, name]) => ({ v, name, note: "" })), g.period || "", (v) => { g.period = v; touch(); show(); }, "Period", "sess-menu"));
    const ids = () => [...new Set([...(p?.models || []).map((m) => m.id), ...(g.models || [])])];
    const models = pill(t("Models"), () => !g.models?.length ? t("All models") : g.models.length === 1 ? g.models[0] : t("{n} models", { n: g.models.length }), (b, show) =>
      openProtoMenu(b, [{ v: "", name: "All models", note: "" }, ...ids().map((id) => ({ v: id, name: id, literalName: true, note: "" }))], g.models || [], (v) => { g.models = v; touch(); show(); }, "Models", "sess-menu", "left", true, ids().length > 8 ? "Search models" : ""));
    models.disabled = !ids().length;
    const alert = text(g, "alert", t("As in Settings"));
    alert.inputMode = "numeric";
    alert.value = g.alert || "";
    alert.oninput = () => { const n = parseInt(alert.value, 10); g.alert = n > 0 ? Math.min(n, 100) : 0; touch(); };
    const pct = el("div", "pair qg-alert");
    pct.append(alert, el("span", "qg-pct", "%"));
    inner.append(...field(t("URL"), ask), ...text(g, "reset", "data.month.resets_at", t("Resets at")), ...text(g, "runsOut", "sum(data.batches.*.left)", t("Expiring")), ...text(g, "runsOutAt", "data.batches.*.expires_at", t("Expires at")), ...field(t("Period"), period), ...field(t("Models"), models), ...field(t("Alert at"), pct));
    c.append(top, grid, el("div", "bal-res qg-res"), fold);
    return c;
  };
  // a Check balance's reading, by each group's name
  box.read = (groups, err) => {
    for (const c of box.querySelectorAll(".qg")) {
      const res = c.querySelector(".qg-res"), name = c.dataset.name.trim().toLowerCase();
      const w = (groups || []).find((w) => w.name.toLowerCase() === name);
      const bad = name && err?.toLowerCase().startsWith(name + ": ");
      res.className = "bal-res qg-res" + (bad ? " bad" : w ? " ok" : "");
      const count = w?.limit > 0 ? countFormat.format(Math.max(0, w.amount || 0)) + " / " + countFormat.format(w.limit) + (w.unit ? " " + w.unit : "") : "";
      res.textContent = bad ? err.slice(name.length + 2) : !w ? "" : [count, countFormat.format(w.used) + "%"].filter(Boolean).join(" · ");
    }
  };
  draw();
  return field(t("Quota groups"), box, t("Allowances the vendor keeps apart under this key, each shown on the provider's card with its own history and alert; Used and Limit are read as the Balance field is, and a limit can be a number"));
};

// The Balance URL's GET or POST (provider.BalanceMethod), before it: POST
// with no body for a vendor that answers only a POST. app.js imports this
// with the editor, so it weighs nothing on the core.
window.balanceMethodSeg = function (draft, bal) {
  const method = segs([["", "GET"], ["POST", "POST"]], draft.balanceMethod === "POST" ? "POST" : "", (v) => { draft.balanceMethod = v; });
  method.classList.add("bal-method");
  method.setAttribute("role", "group");
  method.setAttribute("aria-label", t("Balance request method"));
  method.title = t("How the Balance URL is asked: GET, or POST with no body for a vendor that answers only a POST");
  bal.before(method);
};

// Read balance every, under the Balance field: the least time between two
// reads of a key's balance (provider.BalanceEvery), for a relay that
// limits its balance query (cxzlw on Discord); magpie's own pace is a
// minute. It goes before at. The draft holds it from here on, so a Save
// sends it; one never drawn is left out, which keeps the saved one.
window.balanceEveryRow = function (draft, p, at) {
  const evs = [["", t("{n} min", { n: 1 })], ...[5, 15, 30].map((n) => [String(n), t("{n} min", { n })]), ["60", t("{n} h", { n: 1 })]];
  // the draft has it only once picked: written on open, an editor left
  // alone would ask to throw away a change on Cancel
  const now = draft.balanceEvery ?? p?.balanceEvery ?? 0;
  const ev = now > 0 ? String(now) : "";
  if (ev && !evs.some(([id]) => id === ev)) evs.push([ev, t("{n} min", { n: ev })]); // set by hand
  const seg = segs(evs, ev, (v) => { draft.balanceEvery = v ? Number(v) : 0; });
  seg.classList.add("balance-every");
  at.before(...field(t("Read balance every"), seg, t("After the site answers a 429, at least every 10 min for a day. Asking a card again reads it at once.")));
};

// Check balance, beside the Balance field: the Balance URL and the groups
// asked now, as the form has them, before a Save; what the Usage page
// would show.
window.balanceCheck = function (p, pair) {
  const side = el("div", "side");
  const check = el("button", "text action bal-check", t("Check balance"));
  check.title = t("Ask the Balance URL now, as the form has it");
  side.append(check);
  const res = el("div", "bal-res");
  check.onclick = () => checkBalance(p, check, res);
  pair.append(side, res);
  pair.classList.add("wrap");
  // a balance typed for a key, listed with Remove after the Balance field:
  // a read magpie found or a Balance URL hides the key row's pill, and the
  // typed one came back stale when the read stopped (HuAustin, #9603)
  if (p.keyList?.some((k) => k.balance)) import("./keybalance.js").then(() => pair.isConnected && pair.closest(".bal-slot")?.after(...typedBalances(p)), statusErr);
};
const checkBalance = async function (p, check, res) {
  check.classList.add("busy");
  res.className = "bal-res wait"; res.textContent = "…"; res.title = "";
  const body = { id: p.id, balanceURL: (draft.balanceURL || "").trim(), balancePath: (draft.balancePath || "").trim(), balanceMethod: draft.balanceMethod || "", noBalanceProbe: !!draft.noBalanceProbe, headers: headersOf(draft.headers) };
  if (draft.balanceToken) body.balanceToken = draft.balanceToken;
  else if (draft.clearBalanceToken) body.clearBalanceToken = true;
  if (draft.quotaGroups) body.quotaGroups = draft.quotaGroups;
  const groups = check.closest(".editor")?.querySelector(".qgs");
  try {
    const r = await api("provider/balance", body);
    res.className = "bal-res " + (r.error ? "bad" : r.ok ? "ok" : "");
    res.textContent = r.error ? balanceError(r.error) || r.error : r.ok ? r.amount ? t("Balance") + " " + r.amount : "" : t(r.looked ? "No balance at /v1/usage or /api/usage/token" : "No Balance URL to ask");
    if (r.looked) window.balFoundShow?.(r);
    res.title = r.error || "";
    groups?.read(r.groups, r.error);
  } catch (e) { res.className = "bal-res bad"; res.textContent = e.message; groups?.read(); }
  check.classList.remove("busy");
};
