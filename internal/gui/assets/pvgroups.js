// The user's own groups on the Providers page (#7230): a header over the
// providers in each, folded or open as it was left on any browser (kept
// in settings.json through POST /api/providers/groups and its /fold).
// The groups come first, in the order the user puts them in (the first
// made at the top, a new one last), then the providers in no group, a
// line's room below them, and the ones turned off in no group last (chen
// on Discord). They change how the list is shown and nothing else:
// routing, the providers' ids and the order they are tried in never read
// them. A provider switched off stays in its group, dimmed, after the
// ones on there, so a provider is always where it was put. A group's grip
// drags it, or Alt+↑/↓ moves it, among the groups; a row's logo drags it
// anywhere in the list, into another group, out of one, or onto a folded
// group's header, and the place it is let go sets the one order every
// provider is tried in, as before (Alt+↑/↓ moves it among its own
// group's rows). The rows' right-click menu lives here too. app.js
// imports this when the list has groups or a row's menu is first opened,
// so neither weighs on the core.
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
    const h = el("div", "row-head off-head pv-ghead"), b = el("button", "fold"), more = el("button", "pv-gmore"), grip = el("button", "pv-ggrip");
    h.dataset.group = g.id;
    b.type = more.type = grip.type = "button";
    // its grip, in the margin, drawn with the pointer on the header (always
    // on a touch screen), as a row's is
    grip.setAttribute("aria-label", t("Arrange {agent}", { agent: g.name }));
    grip.title = t("Drag to reorder · Alt+↑/↓ to move");
    grip.onpointerdown = (e) => liftGroup(e, grip, h);
    grip.onkeydown = (e) => {
      if (!e.altKey || (e.key !== "ArrowUp" && e.key !== "ArrowDown")) return;
      e.preventDefault();
      e.stopPropagation();
      const gs = [...groups()], i = gs.findIndex((x) => x.id === g.id), j = i + (e.key === "ArrowUp" ? -1 : 1);
      if (i < 0 || j < 0 || j >= gs.length) return;
      gs.splice(j, 0, ...gs.splice(i, 1));
      saveGroups(gs);
      $(`.pv-ghead[data-group="${CSS.escape(g.id)}"] .pv-ggrip`)?.focus(NO_SCROLL);
    };
    h.append(grip);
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
  // the box the groups are drawn in, over the providers in none
  const box = () => {
    let b = $("#pvGroups");
    if (!b) { b = el("div"); b.id = "pvGroups"; $("#providers").before(b); }
    return b;
  };

  // pvGroups, after renderProviders drew every row in the list's order:
  // each group's rows, the ones on first, under its header; with no
  // groups, the page as it always was
  window.pvGroups = function () {
    const gs = groups();
    if (!gs.length) return void ($("#pvGroups")?.remove(), $("#providers").classList.remove("pv-below"));
    const rows = [...document.querySelectorAll("#providers > .row.provider, #offProviders > .row.provider")];
    box().replaceChildren(...gs.flatMap((g) => {
      const list = el("div", "list pv-glist");
      list.dataset.group = g.id;
      list.append(...rows.filter((r) => (g.members || []).includes(r.dataset.id)));
      return [head(g), list];
    }));
    // a row's logo drags it anywhere in the list, not only among its own
    for (const r of rows) {
      const h = r.querySelector(".pv-handle");
      if (h) h.onpointerdown = (e) => liftRow(e, h, r);
    }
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
    // the ones in no group a line below the groups shown
    $("#providers").classList.toggle("pv-below", !!document.querySelector("#pvGroups > .pv-ghead:not([hidden])"));
  };

  // lift takes it (a row, or a group's header) up from the page: it stays
  // under the pointer, and a slot of its height stands where it would go,
  // which aim(y) says each frame, so the edge's scroll and a wheel turned
  // while it is held (chen on Discord) move what it is over. Letting go
  // hands drop where the slot is, and what drop gives back runs once the
  // page is put back; Escape, a blur or a resize only put it back. tuck is
  // hidden while it is held (a group's rows).
  function lift(e, handle, it, aim, drop, tuck) {
    if (providerArranging || e.button !== 0 || e.isPrimary === false) return;
    const view = $("#view-providers"), x0 = e.clientX, y0 = e.clientY, t0 = performance.now(), pointer = e.pointerId;
    const slot = el("div", (it.matches(".pv-ghead") ? "row-head off-head" : "row") + " pv-slot"), undo = [];
    let on = false, ended = false, y = y0, frame = 0, last = 0, grab = 0, sc, at = null;
    const show = (x) => { if (x?.hidden) { x.hidden = false; undo.push(() => (x.hidden = true)); } };
    const same = (to) => to.head === at?.head && to.list === at?.list && to.before === at?.before;
    const place = (to) => {
      $(".pv-drop")?.classList.remove("pv-drop");
      if (to.head) { slot.remove(); to.head.classList.add("pv-drop"); } else { show(to.list); to.list.insertBefore(slot, to.before); }
      at = to;
    };
    const paint = (time) => {
      frame = 0;
      if (!on || ended) return;
      if (!it.isConnected) return finish(false);
      const dt = Math.min(32, last ? time - last : 16), speed = sc.speedAt(y);
      last = time;
      if (speed) sc.scroll.scrollTop += speed * dt * .6;
      it.style.top = y - grab + "px";
      const to = aim(y, slot);
      if (to && !same(to)) slide(() => place(to), it);
      frame = requestAnimationFrame(paint);
    };
    // a wheel over what is held scrolls the page under it
    const wheel = (ev) => {
      ev.preventDefault();
      sc.scroll.scrollTop += ev.deltaY * (ev.deltaMode === 1 ? 16 : ev.deltaMode === 2 ? sc.scroll.clientHeight : 1);
    };
    const move = (ev) => {
      if (ev.pointerId !== pointer) return;
      if (!it.isConnected || !handle.isConnected) return finish(false, ev);
      y = ev.clientY;
      if (!on) {
        if (Math.abs(y - y0) < 4) return;
        on = true;
        providerArranging = true;
        handle.dataset.dragged = "1";
        closeProtoMenu();
        closeAgentMenu();
        getSelection()?.removeAllRanges();
        for (const x of tuck || []) if (!x.hidden) { x.hidden = true; undo.push(() => (x.hidden = false)); }
        const r = it.getBoundingClientRect();
        grab = y0 - r.top;
        slot.style.height = r.height + "px";
        it.before(slot);
        at = { list: slot.parentElement, before: it };
        Object.assign(it.style, { position: "fixed", zIndex: 20, left: r.left + "px", top: r.top + "px", width: r.width + "px", margin: 0 });
        it.classList.add("dragging");
        view.classList.add("pv-lifting");
        it.addEventListener("wheel", wheel, { passive: false });
        sc = dragScroll(slot.parentElement);
        handle.setPointerCapture(pointer);
      }
      ev.preventDefault();
      if (!frame) frame = requestAnimationFrame(paint);
    };
    const finish = (save, ev) => {
      if (ended || (ev?.pointerId != null && ev.pointerId !== pointer)) return;
      if (save && on && tapLike(t0, x0, y0, ev)) { save = false; delete handle.dataset.dragged; }
      // it goes where it is let go, even between two frames
      if (save && on && ev?.clientY != null && it.isConnected) {
        const to = aim(ev.clientY);
        if (to && !same(to)) place(to);
      }
      ended = true;
      cancelAnimationFrame(frame);
      off();
      if (handle.hasPointerCapture(pointer)) handle.releasePointerCapture(pointer);
      // what the slot says is read before it goes
      const then = save && on && at ? drop(at, slot) : null;
      if (on) {
        it.removeEventListener("wheel", wheel);
        slot.remove();
        $(".pv-drop")?.classList.remove("pv-drop");
        for (const x of view.querySelectorAll("[style*=transform]")) x.style.transform = x.style.transition = "";
        for (const k of ["position", "zIndex", "left", "top", "width", "margin"]) it.style[k] = "";
        it.classList.remove("dragging");
        view.classList.remove("pv-lifting");
        undo.reverse().forEach((f) => f());
      }
      providerArranging = false;
      then?.();
      if (accountRenderPending && !accountArranging) { accountRenderPending = false; renderProviders(); }
      setTimeout(() => delete handle.dataset.dragged, 0);
    };
    const off = dragListen(handle, move, finish);
  }
  // where an element is laid out, without the slides it is in the middle of
  const lay = (x) => {
    const r = x.getBoundingClientRect();
    let d = 0;
    for (let p = x; p && p.id !== "view-providers"; p = p.parentElement) {
      const m = getComputedStyle(p).transform;
      if (m !== "none") d += new DOMMatrix(m).m42;
    }
    return { top: r.top - d, bottom: r.bottom - d, mid: (r.top + r.bottom) / 2 - d };
  };
  // slide: what the slot's move moves slides there from where it was
  // (none with reduced motion); never what holds the lifted one, which a
  // transform would make the box it is placed in
  function slide(change, it) {
    const els = matchMedia("(prefers-reduced-motion: reduce)").matches ? [] : [...document.querySelectorAll("#pvGroups > :not(.pv-slot), #providers, #offHead, #offProviders, :is(.pv-glist, #providers) > .row.provider")].filter((x) => !x.contains(it));
    const was = els.map((x) => x.getBoundingClientRect().top);
    change();
    for (const x of els) x.style.transition = x.style.transform = "none";
    const by = new Map();
    els.forEach((x, i) => {
      const d = was[i] - x.getBoundingClientRect().top;
      by.set(x, d);
      x.style.transform = `translateY(${d - (by.get(x.parentElement) || 0)}px)`;
    });
    void document.body.offsetHeight;
    for (const x of els) { x.style.transition = ""; x.style.transform = ""; }
  }

  // a row: in the group, or the list, the pointer is over, before the
  // first of its rows on whose middle is under the pointer; on a folded
  // group, its header. A group with nobody shown, and no group when every
  // provider is in one, open a place for it when the pointer reaches them.
  function liftRow(e, handle, row) {
    lift(e, handle, row, (y) => {
      const zones = [];
      for (const h of document.querySelectorAll("#pvGroups > .pv-ghead")) {
        if (h.hidden) continue;
        const g = groups().find((x) => x.id === h.dataset.group), list = h.nextElementSibling, b = lay(list.hidden ? h : list);
        zones.push({ top: lay(h).top, bottom: b.bottom, ...g?.folded && !pvQuery ? { head: h } : { list } });
      }
      const none = $("#providers"), end = zones.at(-1)?.bottom ?? 0;
      zones.push(none.hidden ? { top: end + 26, bottom: end + 26, list: none } : { ...lay(none), list: none });
      const z = zones.find((z, i) => i === zones.length - 1 || y < (z.bottom + zones[i + 1].top) / 2);
      if (z.head) return z;
      const rows = [...z.list.children].filter((r) => r.matches(".row.provider:not(.dragging, [hidden])"));
      const next = rows.find((r) => r.matches(".off") || y < lay(r).mid);
      return { list: z.list, before: next || null };
    }, (to, slot) => {
      const id = row.dataset.id, g = to.head ? to.head.dataset.group : to.list.dataset.group || "";
      const before = to.head ? null : [...to.list.children].slice([...to.list.children].indexOf(slot) + 1).find((r) => r.matches(".row.provider:not(.off, .dragging)"))?.dataset.id;
      const was = onProviderIds(), on = was.filter((x) => x !== id);
      // let go after the last of the group's own, or where it was in a group with none
      const mine = on.filter((x) => (g ? (groups().find((y) => y.id === g)?.members || []).includes(x) : !groupOf(x)));
      const i = before ? on.indexOf(before) : mine.length ? on.indexOf(mine.at(-1)) + 1 : was.indexOf(id);
      on.splice(i, 0, id);
      return () => dropRow(id, g, on);
    });
  }
  // dropRow draws the provider in group g (or none) at its place in the
  // one order at once, then saves the group, then the order; one that
  // fails puts back what was, and a later move has the last word
  async function dropRow(id, g, on) {
    const prev = providers, was = groups(), moved = g !== groupOf(id), arranged = on.join() !== onProviderIds().join();
    if (!moved && !arranged) return;
    let k = 0;
    const order = prev.providers.map((p) => (p.off ? p.id : on[k++])), byId = new Map(prev.providers.map((p) => [p.id, p]));
    const gs = moved ? was.map((x) => ({ ...x, members: (x.members || []).filter((m) => m !== id).concat(x.id === g ? [id] : []) })) : was;
    providers = { ...prev, providers: order.map((x) => byId.get(x)), providerGroups: gs };
    renderProviders();
    const mine = ++providerArrangeSeq;
    seq++;
    try {
      if (moved) await api("providers/groups", { groups: gs });
      const next = arranged && await api("providers/arrange", { order });
      if (mine !== providerArrangeSeq) return;
      if (next) { providers = next; renderProviders(); }
      if (moved && g) status(t("Moved to {group}", { group: gs.find((x) => x.id === g).name }), "ok");
      else if (arranged) status(t("Provider order saved"), "ok");
    } catch (err) {
      if (mine === providerArrangeSeq) { providers = prev; renderProviders(); }
      statusErr(err);
    }
  }
  // a group: its rows tucked away while its header is held, before the
  // first other header whose middle is under the pointer, or last
  function liftGroup(e, grip, h) {
    const box = $("#pvGroups");
    lift(e, grip, h, (y) => ({ list: box, before: [...box.children].find((x) => x !== h && x.matches(".pv-ghead:not([hidden])") && y < lay(x).mid) || null }), (_, slot) => {
      const ids = [...box.children].filter((x) => x === slot || x !== h && x.matches(".pv-ghead")).map((x) => (x === slot ? h.dataset.group : x.dataset.group));
      return () => ids.join() !== groups().map((x) => x.id).join() && saveGroups(ids.map((id) => groups().find((x) => x.id === id)));
    }, [h.nextElementSibling]);
  }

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
