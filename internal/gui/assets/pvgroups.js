// The user's own groups on the Providers page (#7230): a header over the
// providers in each, folded or open as it was left on any browser (kept
// in settings.json through POST /api/providers/groups and its /fold), the
// providers in no group first and the ones turned off in no group last,
// as before. They change how the list is shown and nothing else: routing,
// the providers' ids and the order they are tried in never read them.
// A provider switched off stays in its group, dimmed, after the ones on
// there, so a provider is always where it was put. A row is dragged, and
// Alt+↑/↓ moves it, among its own group's rows; the order it sets is the
// one order every provider is tried in, as before. The rows' right-click
// menu lives here too. app.js imports this when the list has groups or a
// row's menu is first opened, so neither weighs on the core.
(() => {
  const FOLDER = "M2.5 4.5v8h11v-6.5H8L6.5 3.5h-4z";
  const groups = () => providers?.providerGroups || [];
  // the group a provider is in, or "" for none
  const groupOf = (id) => groups().find((g) => (g.members || []).includes(id))?.id || "";
  const newId = () => "g-" + Math.random().toString(36).slice(2, 12);

  // saveGroups draws the list with the groups at once, then saves them: a
  // save that fails puts back what was, and a later save has the last word.
  // A provider no longer in the list leaves its group.
  let seq = 0;
  async function saveGroups(gs, say) {
    const live = new Set(providers.providers.map((p) => p.id));
    gs = gs.map((g) => ({ ...g, members: (g.members || []).filter((m) => live.has(m)) }));
    const was = groups(), mine = ++seq;
    providers = { ...providers, providerGroups: gs };
    renderProviders();
    try {
      const r = await api("providers/groups", { groups: gs });
      if (mine === seq && JSON.stringify(r.providerGroups) !== JSON.stringify(groups())) {
        providers = { ...providers, providerGroups: r.providerGroups };
        renderProviders();
      }
      if (say) status(say, "ok");
    } catch (e) {
      if (mine === seq) { providers = { ...providers, providerGroups: was }; renderProviders(); }
      statusErr(e);
    }
  }
  // moveTo puts the providers into group g (one made now, if it isn't
  // there yet), or into none
  function moveTo(ids, g) {
    const gs = groups().map((x) => ({ ...x, members: (x.members || []).filter((m) => !ids.includes(m)) }));
    if (g && !gs.some((x) => x.id === g.id)) gs.push({ id: g.id, name: g.name, members: [] });
    for (const x of gs) if (x.id === g?.id) x.members.push(...ids);
    saveGroups(gs, g && t("Moved to {group}", { group: g.name }));
  }
  // fold: the group folded under its header, or open, at once; saved for
  // every browser, and put back if the save fails
  async function fold(id) {
    const g = groups().find((x) => x.id === id);
    if (!g) return;
    const set = (v) => {
      providers = { ...providers, providerGroups: groups().map((x) => (x.id === id ? { ...x, folded: v } : x)) };
      pvGroupHeads();
      self.pvSelSync?.();
    };
    set(!g.folded);
    try { await api("providers/groups/fold", { id, folded: !g.folded }); } catch (e) { set(g.folded); statusErr(e); }
  }

  function head(g) {
    const h = el("div", "row-head off-head pv-ghead"), b = el("button", "fold"), more = el("button", "pv-gmore");
    h.dataset.group = g.id;
    b.type = more.type = "button";
    b.append(el("span", "label", g.name), el("span", "note"), svg(CHEV_R, 11, 1.6));
    b.onclick = () => fold(g.id);
    more.append(svg(DOTS, 14, 2.4));
    more.setAttribute("aria-label", t("Rename or delete {name}", { name: g.name }));
    more.setAttribute("aria-haspopup", "menu");
    more.onclick = (e) => { e.stopPropagation(); headMenu(more, g); };
    h.oncontextmenu = (e) => { e.preventDefault(); headMenu(more, g, { x: e.clientX, y: e.clientY }); };
    h.append(b, more);
    return h;
  }
  function headMenu(anchor, g, at) {
    const again = agentMenu?.anchor === anchor;
    closeAgentMenu();
    if (again) return;
    openRowMenu(anchor, [
      { name: "Rename", icon: PENCIL, run: () => {
        renameIn(anchor.parentElement.querySelector(".fold"), g.name, t("Name the group"),
          (v) => ((v = v.trim()) ? saveGroups(groups().map((x) => (x.id === g.id ? { ...x, name: v } : x))) : renderProviders())).maxLength = 64;
      } },
      // its providers go back to the list, none removed
      { name: "Delete", icon: CROSS, sep: !0, run: () => saveGroups(groups().filter((x) => x.id !== g.id), t("Deleted group {name}", { name: g.name })) },
    ], at);
  }
  // the box the groups are drawn in, right after the providers in none
  const box = () => {
    let b = $("#pvGroups");
    if (!b) { b = el("div"); b.id = "pvGroups"; $("#providers").after(b); }
    return b;
  };

  // pvGroups, after renderProviders drew every row in the list's order:
  // each group's rows, the ones on first, under its header; with no
  // groups, the page as it always was
  window.pvGroups = function () {
    const gs = groups();
    if (!gs.length) return void $("#pvGroups")?.remove();
    const rows = [...document.querySelectorAll("#providers > .row.provider, #offProviders > .row.provider")];
    box().replaceChildren(...gs.flatMap((g) => {
      const list = el("div", "list pv-glist");
      list.dataset.group = g.id;
      list.append(...rows.filter((r) => (g.members || []).includes(r.dataset.id)));
      return [head(g), list];
    }));
  };
  // pvGroupHeads, after the search hid or showed the rows: each header
  // counts its rows, and its rows show unless it is folded; while
  // searching, a header shows only over rows that match, open whatever its
  // fold says, which is kept as it was
  window.pvGroupHeads = function () {
    for (const list of document.querySelectorAll("#pvGroups > .pv-glist")) {
      const g = groups().find((x) => x.id === list.dataset.group), h = list.previousElementSibling, b = h.querySelector(".fold");
      const n = [...list.children].filter((r) => !r.hidden).length;
      h.hidden = !!pvQuery && !n;
      list.hidden = !n || !pvQuery && !!g?.folded;
      b.disabled = !!pvQuery;
      b.setAttribute("aria-expanded", String(!!pvQuery || !g?.folded));
      h.querySelector(".note").textContent = n || "";
    }
  };

  // pvMoveMenu: Move to group, for a row or the ones picked (pvpick.js):
  // each group, Add a group… and, for ones in a group, Remove from group.
  // None of them changes the order. done runs once they are moved.
  window.pvMoveMenu = function (anchor, ids, at, done) {
    const gs = groups(), of = ids.map(groupOf), one = of.every((x) => x === of[0]) ? of[0] : null;
    const go = (g) => { done?.(); moveTo(ids, g); };
    openRowMenu(anchor, [
      ...gs.map((g) => ({ name: g.name, literal: !0, icon: one === g.id ? CHECK : "", off: one === g.id, run: () => go(g) })),
      { name: "Add a group…", icon: PLUS, sep: gs.length > 0, run: () => newGroup(go) },
      ...of.some(Boolean) ? [{ name: "Remove from group", icon: CROSS, run: () => go(null) }] : [],
    ], at);
  };
  // newGroup names a group where it will be drawn, last; Escape or no name
  // leaves the list as it was
  function newGroup(go) {
    const h = el("div", "row-head off-head pv-ghead"), n = el("span");
    h.append(n);
    box().append(h);
    renameIn(n, "", t("Name the group"), (v) => go({ id: newId(), name: v.trim() })).maxLength = 64;
  }

  // pvMenu: a row's right-click (#1614): Move to top, up, down, to bottom,
  // Move to group, Use first, Never a fallback, Only on this device; on a
  // provider switched off, Move to group alone. Remove last on both, the
  // editor's own with its question (@Mon01759765219 on X: a key's provider,
  // one turned off too, was removed only from the editor's corner)
  window.pvMenu = function (anchor, p, at) {
    if (!anchor) return;
    const again = agentMenu?.anchor === anchor;
    closeAgentMenu();
    if (again) return;
    const on = onProviderIds(), shown = shownProviderIds(p.id);
    const i = on.indexOf(p.id), k = shown.indexOf(p.id);
    const move = { name: "Move to group", icon: FOLDER, sep: i >= 0, run: () => pvMoveMenu(anchor, [p.id], at) };
    const remove = { name: "Remove", icon: CROSS, sep: !0, run: async () => { if (await leaveDraft()) providerAction("delete", { id: p.id }, t("{name} removed", { name: p.name })); } };
    if (i < 0) return openRowMenu(anchor, [move, remove], at);
    openRowMenu(anchor, [
      { name: "Move to top", icon: MOVE_TOP, key: ALT + SHIFT + "↑", off: i === 0, run: () => arrangeProvider(p.id, 0) },
      { name: "Move up", icon: MOVE_UP, key: ALT + "↑", off: k <= 0, run: () => stepProvider(p.id, -1) },
      { name: "Move down", icon: MOVE_DOWN, key: ALT + "↓", off: k < 0 || k >= shown.length - 1, run: () => stepProvider(p.id, 1) },
      { name: "Move to bottom", icon: MOVE_BOTTOM, key: ALT + SHIFT + "↓", off: i === on.length - 1, run: () => arrangeProvider(p.id, on.length - 1) },
      move,
      { name: "Use first", icon: p.useFirst ? CHECK : "", sep: !0, run: () => accountAction("provider/usefirst", { id: p.id, useFirst: !p.useFirst }, t(p.useFirst ? "{name} takes its turn with the others" : "{name} is used first", { name: p.name })) },
      { name: "Never a fallback", icon: p.noStandIn ? CHECK : "", run: () => accountAction("provider/standin", { id: p.id, noStandIn: !p.noStandIn }, t(p.noStandIn ? "{name} can be a fallback again" : "{name} is never a fallback for another model", { name: p.name })) },
      { name: "Only on this device", icon: p.thisDevice ? CHECK : "", sep: !0, run: () => accountAction("provider/thisdevice", { id: p.id, thisDevice: !p.thisDevice }) },
      ...magpie.actions?.("provider", { provider: { id: p.id, name: p.name } }) || [],
      remove,
    ], at);
  };
})();
