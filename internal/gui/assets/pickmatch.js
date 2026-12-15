// A provider's models picked by pattern (abcd___1 on Discord: every GLM
// OpenCode lists, those it lists later too; provider.Provider.Match). The
// patterns are a routing group's, typed as its editor takes them (the
// Routing page's pattern box): a glob with *, re: before a regular
// expression, free: before either, each with how many models of the list
// it matches now, and the one its writer most likely meant when it
// matches none. What they match is the gateway's word (groups/patterns,
// asked with this provider's list), kept in draft.matched, which app.js's
// renderModels draws picked and tagged "by pattern". Shown under Picked
// only. app.js loads this with the editor; it weighs nothing on the core.
//
// pickPatterns fills holder, under p's model chips, and redraw draws the
// chips again once what the patterns match has changed.
window.pickPatterns = function (holder, p, redraw) {
  const d = draft;
  d.match = d.match || [];
  if (holder.pm?.d !== d || holder.pm.p !== p) {
    const list = el("div", "fbl");
    const pin = input("", t("e.g. *glm* or re:…"));
    const add = el("button", "text", t("Add pattern"));
    const row = el("div", "rt-patadd");
    row.append(pin, add);
    holder.className = "fallback rt-pats mpats";
    holder.replaceChildren(list, row);
    // per pattern, the gateway's word on it over this list: {models, meant}
    holder.pm = { d, p, list, pin, said: new Map() };
    const models = () => p.models.map((m) => ({ id: m.id, free: !!m.free }));
    const ask = async (ps) => {
      const r = await api("groups/patterns", { patterns: ps, provider: p.id, models: models() });
      return Array.isArray(r?.patterns) ? r.patterns : [];
    };
    // what every pattern matches now, in the list's order
    const rematch = async () => {
      const ps = d.match.filter((x) => !holder.pm.said.has(x));
      if (ps.length) for (const a of await ask(ps).catch(() => [])) holder.pm.said.set(a.pattern, { models: a.models || [], meant: a.meant || "" });
      if (draft !== d) return;
      const on = new Set(d.match.flatMap((x) => holder.pm.said.get(x)?.models || []));
      d.matched = p.models.map((m) => m.id).filter((id) => on.has(id));
      redraw();
    };
    holder.pm.set = (match) => {
      d.match = [...new Set(match)];
      if (d.match[0]) { d.none = true; d.picking = d.best = d.free = false; }
      else d.picking = !d.chosen[0];
      rematch();
    };
    const take = async () => {
      const typed = pin.value.trim();
      if (!typed) return;
      const [a] = await ask([typed]).catch((e) => (statusErr(e), []));
      if (!a || draft !== d) return;
      if (a.refused) return status(a.refused === "id" ? t("A pattern has a * in it, or starts with re:") : t("{pattern} is not a regular expression magpie can read", { pattern: a.clean || typed }), "warn");
      // one that matches none: the one its writer most likely meant, as
      // a routing group's editor takes it
      const kept = !a.models?.length && a.meant ? a.meant : a.clean;
      if (kept !== a.clean) status(t("Patterns match the whole provider/model id, so {typed} matched nothing; added as {kept}", { typed: a.clean, kept }), "ok", 6000);
      holder.pm.said.set(kept, { models: kept === a.clean ? a.models || [] : a.meantModels || [], meant: "" });
      pin.value = "";
      holder.pm.set([...d.match, kept]);
    };
    add.onclick = take;
    pin.onkeydown = (e) => {
      e.stopPropagation();
      if (e.key === "Enter") take();
      else if (e.key === "Escape") cancelEdit();
    };
    // the saved ones, read over the list this editor has
    if (d.match[0]) rematch();
  }
  const { list, said, set } = holder.pm;
  holder.hidden = !(d.chosen[0] || d.picking || d.match[0]);
  list.replaceChildren(...d.match.map((x) => {
    // its count once the gateway has said it
    const row = el("div", "fbrow"), s = said.get(x), n = s?.models.length;
    const c = el("span", "n");
    c.append(el("code", "", x), el("small", "", !s ? "" : n ? t(n === 1 ? "1 model" : "{n} models", { n }) : t("matches nothing now")));
    if (s && !n) row.classList.add("none");
    row.append(c, el("span", "grow"));
    if (!n && s?.meant) {
      const use = el("button", "text", t("Use {value}", { value: s.meant }));
      use.onclick = () => set(d.match.map((y) => y === x ? s.meant : y));
      row.append(use);
    }
    const rm = el("button", "text", t("Remove"));
    rm.onclick = () => set(d.match.filter((y) => y !== x));
    row.append(rm);
    return row;
  }));
};
