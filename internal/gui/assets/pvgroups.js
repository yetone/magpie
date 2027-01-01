// The user's own groups on the Providers page (#7230): a header over the
// providers in each, folded or open as it was left on any browser (kept
// in settings.json through POST /api/providers/groups and its /fold).
// The groups come in the order the user puts them in (the first made at
// the top, a new one last), and the providers in no group under an
// Ungrouped header of their own among them, last until the user drags it
// elsewhere (kept with the groups) and not drawn while it has nobody; the
// ones turned off in no group come last (chen on Discord). Ungrouped is
// no group: it can't be renamed or deleted, a row let go in it leaves its
// group, and no group takes its name. With no groups there is no header,
// the list as it always was. They change how the list is shown and nothing else:
// routing, the providers' ids and the order they are tried in never read
// them. A provider switched off stays in its group, dimmed, after the
// ones on there, so a provider is always where it was put; it is dragged
// among the ones off, into a group or out of one (chen on Discord), to
// the ones turned off in no group. A group's grip
// or its name drags it, or Alt+↑/↓ moves it, among the groups; a row's logo drags it
// anywhere in the list, into another group, out of one, or onto a folded
// group's header, and the place it is let go sets the one order every
// provider is tried in, as before (Alt+↑/↓ moves it among its own
// group's rows). A group's rule (KaCli on Discord) collects the providers
// in no group whose name or id it finds, one added later too: a regular
// expression, any case, found anywhere in either. A provider put
// somewhere by hand stays there: moved into a group, it is that group's
// member, and taken out to no group, it is in the out list of every group
// whose rule finds it. The rows' right-click menu lives here too. app.js
// imports this when the list has groups or a row's menu is first opened,
// so neither weighs on the core.

// Move to Top and Move to Bottom: the arrow to a bar (a provider row's menu)
const MOVE_TOP = "M8 13v-7.5M4.5 9l3.5-3.5 3.5 3.5M3.5 2.75h9", MOVE_BOTTOM = "M8 3v7.5M4.5 7l3.5 3.5 3.5-3.5M3.5 13.25h9";

(() => {
  const FOLDER = "M2.5 4.5v8h11v-6.5H8L6.5 3.5h-4z";
  const groups = () => providers?.providerGroups || [];
  // a group's rule, or null for none or one that isn't a regular expression
  const ruleOf = (g) => { try { return g.match ? new RegExp(g.match, "i") : null; } catch { return null; } };
  const nameOf = (id) => providers?.providers?.find((p) => p.id === id)?.name || "";
  // finds: the group's rule finds the provider, by its name or its id
  const finds = (g, id, r = ruleOf(g)) => !!r && (r.test(id) || r.test(nameOf(id)));
  // homes: each provider's group, by id: the group it was put in by hand,
  // or else the first whose rule finds it and that it wasn't taken out of;
  // worked out again only when the list or the groups change
  let homeFor = [], home;
  const homes = () => {
    const now = [providers?.providers, providers?.providerGroups];
    if (now.every((x, i) => x === homeFor[i])) return home;
    const gs = groups(), m = new Map(), rules = gs.map((g) => [g, ruleOf(g)]).filter(([, r]) => r);
    for (const g of gs) for (const x of g.members || []) if (!m.has(x)) m.set(x, g.id);
    for (const p of providers?.providers || []) {
      if (m.has(p.id)) continue;
      const g = rules.find(([g, r]) => !(g.out || []).includes(p.id) && finds(g, p.id, r))?.[0];
      if (g) m.set(p.id, g.id);
    }
    homeFor = now;
    return (home = m);
  };
  // the group a provider is in, or "" for none
  const groupOf = (id) => homes().get(id) || "";
  // regroup: the groups with the providers moved into g, or by hand into
  // none, out of every group whose rule finds them; an empty rule or out
  // list isn't sent
  const regroup = (gs, ids, g) => gs.map((x) => {
    const out = (x.out || []).filter((m) => !ids.includes(m)).concat(g ? [] : ids.filter((m) => finds(x, m)));
    const y = { ...x, members: (x.members || []).filter((m) => !ids.includes(m)).concat(x.id === g?.id ? ids : []), out };
    if (!y.out.length || !y.match) delete y.out;
    if (!y.match) delete y.match;
    return y;
  });
  const newId = () => "g-" + Math.random().toString(36).slice(2, 12);
  // where the providers in none go among n groups: after that many, or
  // null for after them all, which is kept so a group made later goes
  // above them
  const putAt = (a, n) => (a == null || a < 0 || a >= n ? null : a);
  const uAt = () => putAt(providers?.providerUngroupedAt, groups().length) ?? groups().length;
  // the headers' order, with "" for the providers in none
  const order = () => { const ids = groups().map((g) => g.id); ids.splice(uAt(), 0, ""); return ids; };
  // after the same groups as before, as magpie keeps it when not told
  const kept = (was, at, gs) => {
    if (at == null) return null;
    const above = new Set(was.slice(0, Math.max(at, 0)).map((g) => g.id));
    return putAt(gs.filter((g) => above.has(g.id)).length, gs.length);
  };

  // saveGroups draws the list with the groups at once, then saves them: a
  // save that fails puts back what was, and a later save has the last word.
  // A provider no longer in the list leaves its group.
  // at, when given, is where the providers in none go now.
  let seq = 0;
  async function saveGroups(gs, say, at) {
    const live = new Set(providers.providers.map((p) => p.id));
    gs = gs.map((g) => { const y = { ...g, members: (g.members || []).filter((m) => live.has(m)) }; if (y.out) y.out = y.out.filter((m) => live.has(m)); return y; });
    const was = { providerGroups: groups(), providerUngroupedAt: providers.providerUngroupedAt }, mine = ++seq;
    const put = at === undefined ? kept(was.providerGroups, was.providerUngroupedAt, gs) : putAt(at, gs.length);
    const now = { providerGroups: gs, providerUngroupedAt: put }, same = (r) => JSON.stringify([r.providerGroups, r.providerUngroupedAt ?? null]);
    providers = { ...providers, ...now };
    renderProviders();
    try {
      const r = await api("providers/groups", at === undefined ? { groups: gs } : { groups: gs, ungroupedAt: put });
      if (mine === seq && same(r) !== same(providers)) {
        providers = { ...providers, providerGroups: r.providerGroups, providerUngroupedAt: r.providerUngroupedAt };
        renderProviders();
      }
      if (say) status(say, "ok");
    } catch (e) {
      if (mine === seq) { providers = { ...providers, ...was }; renderProviders(); }
      statusErr(e);
    }
  }
  // arrange puts the headers in this order ("" the providers in none)
  const arrange = (ids) => saveGroups(ids.filter(Boolean).map((id) => groups().find((x) => x.id === id)), undefined, ids.indexOf(""));
  // moveTo puts the providers into group g (one made now, if it isn't
  // there yet), or into none
  function moveTo(ids, g) {
    const gs = groups().some((x) => x.id === g?.id) || !g ? groups() : [...groups(), { id: g.id, name: g.name, members: [] }];
    saveGroups(regroup(gs, ids, g), g && t("Moved to {group}", { group: g.name }));
  }
  // fold: the group ("" the providers in none) folded under its header,
  // or open, at once; saved for every browser, and put back if the save
  // fails
  async function fold(id) {
    const g = id ? groups().find((x) => x.id === id) : { folded: !!providers.providerUngroupedFolded };
    if (!g) return;
    const set = (v) => {
      providers = id ? { ...providers, providerGroups: groups().map((x) => (x.id === id ? { ...x, folded: v } : x)) } : { ...providers, providerUngroupedFolded: v };
      pvGroupHeads();
      self.pvSelSync?.();
    };
    set(!g.folded);
    try { await api("providers/groups/fold", id ? { id, folded: !g.folded } : { ungrouped: true, folded: !g.folded }); } catch (e) { set(g.folded); statusErr(e); }
  }
  window.pvUnfoldGroup = (id) => {
    const g = id ? groups().find((x) => x.id === id) : { folded: !!providers.providerUngroupedFolded };
    if (g?.folded) fold(id);
  };
  // named: a group's name box (renameIn's) refuses the name the providers
  // in none go by, in this language or English, and says why: Enter keeps
  // the box open, a blur leaves the name as it was. A group that already
  // has that name keeps it.
  const reserved = (v) => [t("Ungrouped"), "Ungrouped"].some((w) => w.toLowerCase() === v.trim().toLowerCase());
  // guard: a box (renameIn's) that refuses what wrong says why it is
  // wrong about
  function guard(i, wrong, most) {
    const key = i.onkeydown, blur = i.onblur;
    const bad = () => { const w = wrong(i.value); return !!w && (i.setAttribute("aria-invalid", "true"), status(w, "err"), !0); };
    i.onkeydown = (e) => (e.key === "Enter" && bad() ? (e.preventDefault(), e.stopPropagation()) : key(e));
    i.onblur = () => (bad() ? key({ key: "Escape", stopPropagation() {} }) : blur());
    i.oninput = () => i.removeAttribute("aria-invalid");
    i.maxLength = most;
  }
  const named = (i, own) => guard(i, (v) => reserved(v) && v.trim() !== own && t("{name} is the name of the list of providers in no group", { name: t("Ungrouped") }), 64);
  // ruled: a rule's box refuses what isn't a regular expression
  const ruled = (i) => guard(i, (v) => { try { new RegExp(v.trim(), "i"); } catch { return t("That isn't a regular expression"); } }, 200);

  // head: a group's header, or with none the one over the providers in
  // no group, which has no ⋯ (it can't be renamed or deleted)
  function head(g) {
    const id = g?.id || "", name = g ? g.name : t("Ungrouped");
    const h = el("div", "row-head off-head pv-ghead" + (g ? "" : " pv-gnone")), b = el("button", "fold"), more = el("button", "pv-gmore"), grip = el("button", "pv-ggrip");
    h.dataset.group = id;
    b.type = more.type = grip.type = "button";
    // its grip, in the margin, drawn with the pointer on the header (always
    // on a touch screen), as a row's is
    grip.setAttribute("aria-label", t("Arrange {agent}", { agent: name }));
    grip.title = t("Drag to reorder · Alt+↑/↓ to move");
    grip.onpointerdown = (e) => liftGroup(e, grip, h);
    grip.onkeydown = (e) => {
      if (!e.altKey || (e.key !== "ArrowUp" && e.key !== "ArrowDown")) return;
      e.preventDefault();
      e.stopPropagation();
      const ids = order(), i = ids.indexOf(id), d = e.key === "ArrowUp" ? -1 : 1;
      let j = i + d;
      // past the providers in none while they aren't drawn
      if (ids[j] === "" && $("#pvGroups > .pv-gnone")?.hidden) j += d;
      if (i < 0 || j < 0 || j >= ids.length) return;
      ids.splice(j, 0, ...ids.splice(i, 1));
      arrange(ids);
      $(`.pv-ghead[data-group="${CSS.escape(id)}"] .pv-ggrip`)?.focus(NO_SCROLL);
    };
    h.append(grip);
    b.append(el("span", "label", name), el("span", "note"), svg(CHEV_R, 11, 1.6));
    // its name drags it too (chen on Discord: the grip is a few pixels
    // wide), from a mouse or pen once it has moved 4px, so a click still
    // folds it and a finger still scrolls the page; not while picking,
    // which hides the grip, nor while searching, which disables the fold
    b.onpointerdown = (e) => {
      if (e.pointerType !== "touch" && !b.disabled && !$("#view-providers.pv-picking")) liftGroup(e, b, h);
    };
    b.onclick = () => { if (!b.dataset.dragged) fold(id); };
    if (!g) return h.append(b), h;
    if (g.match) b.title = t("Collects providers whose name or id matches {rule}", { rule: g.match });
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
        named(renameIn(anchor.parentElement.querySelector(".fold"), g.name, t("Name the group"),
          (v) => ((v = v.trim()) ? saveGroups(groups().map((x) => (x.id === g.id ? { ...x, name: v } : x))) : renderProviders())), g.name);
      } },
      // the rule, in the header's place as a name is; an empty one takes
      // it away, and the providers it collected go back to the list
      { name: "Collect by name…", icon: "", run: () => {
        ruled(renameIn(anchor.parentElement.querySelector(".fold"), g.match || "", t("Name or id, as a regular expression"),
          (v) => saveGroups(groups().map((x) => {
            if (x.id !== g.id) return x;
            const y = { ...x, match: v.trim() }, r = ruleOf(y);
            // taken out by hand stays out only while the rule finds it
            y.out = (x.out || []).filter((m) => r && finds(y, m, r));
            if (!y.out.length) delete y.out;
            if (!y.match) delete y.match;
            return y;
          }))));
      } },
      // its providers go back to the list, none removed
      { name: "Delete", icon: CROSS, sep: !0, run: () => saveGroups(groups().filter((x) => x.id !== g.id), t("Deleted group {name}", { name: g.name })) },
    ], at);
  }
  // the box the groups are drawn in, the providers in none among them
  const box = () => {
    let b = $("#pvGroups");
    if (!b) { b = el("div"); b.id = "pvGroups"; $("#providers").before(b); }
    return b;
  };

  // pvGroups, after renderProviders drew every row in the list's order:
  // each group's rows, the ones on first, under its header, and the list
  // of the ones on in none under Ungrouped at its place; with no groups,
  // the page as it always was
  window.pvGroups = function () {
    const gs = groups(), none = $("#providers"), was = $("#pvGroups");
    if (!gs.length) return void (was?.after(none), was?.remove());
    const rows = [...document.querySelectorAll("#providers > .row.provider, #offProviders > .row.provider")];
    const parts = gs.map((g) => {
      const list = el("div", "list pv-glist");
      list.dataset.group = g.id;
      list.append(...rows.filter((r) => groupOf(r.dataset.id) === g.id));
      return [head(g), list];
    });
    parts.splice(uAt(), 0, [head(null), none]);
    // a grip with the focus keeps it, drawn again (Alt+↑/↓ twice)
    const f = document.activeElement?.matches(".pv-ggrip") ? document.activeElement.parentElement.dataset.group : null;
    box().replaceChildren(...parts.flat());
    if (f != null) $(`.pv-ghead[data-group="${CSS.escape(f)}"] .pv-ggrip`)?.focus(NO_SCROLL);
    // a row's logo drags it anywhere in the list, not only among its own
    for (const r of rows) {
      const h = r.querySelector(".pv-handle");
      if (h) h.onpointerdown = (e) => liftRow(e, h, r);
    }
  };
  // pvGroupHeads, after the search hid or showed the rows: each header
  // counts its rows, and its rows show unless it is folded; while
  // searching, a header shows only over rows that match, open whatever its
  // fold says, which is kept as it was. Ungrouped shows only over rows.
  window.pvGroupHeads = function () {
    for (const h of document.querySelectorAll("#pvGroups > .pv-ghead")) {
      const id = h.dataset.group, list = h.nextElementSibling, b = h.querySelector(".fold");
      const folded = id ? !!groups().find((x) => x.id === id)?.folded : !!providers.providerUngroupedFolded;
      const n = [...list.children].filter((r) => !r.hidden).length;
      h.hidden = !n && (!!pvQuery || !id);
      list.hidden = !n || !pvQuery && folded;
      b.disabled = !!pvQuery;
      b.setAttribute("aria-expanded", String(!!pvQuery || !folded));
      h.querySelector(".note").textContent = n || "";
    }
  };

  // lift takes it (a row, or a group's header) up from the page: it stays
  // under the pointer, and a slot of its height stands where it would go,
  // which aim(y) says each frame, so the edge's scroll and a wheel turned
  // while it is held (chen on Discord) move what it is over. Letting go
  // hands drop where the slot is, and what drop gives back runs once the
  // page is put back; Escape, a blur or a resize only put it back. tuck is
  // hidden while it is held (a group's rows), and bare shown (Ungrouped
  // with nobody, to be let go in).
  function lift(e, handle, it, aim, drop, tuck, bare) {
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
      if (speed) sc.by(speed * dt * .6);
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
        if (bare?.some((x) => x.hidden)) slide(() => bare.forEach(show), it);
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
      // what waited for the drag is drawn with it, where the page was let go
      const done = () => {
        then?.();
        if (accountRenderPending && !accountArranging) { accountRenderPending = false; renderProviders(); }
      };
      if (on) sc.drop(done); else done();
      dragDone(handle, ev);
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
  // transform would make the box it is placed in, nor what change shows:
  // hidden, it was nowhere, and would fly in from the page's top
  function slide(change, it) {
    const els = matchMedia("(prefers-reduced-motion: reduce)").matches ? [] : [...document.querySelectorAll("#pvGroups > :not(.pv-slot), #providers, #offHead, #offProviders, :is(.pv-glist, #providers) > .row.provider")].filter((x) => !x.contains(it) && x.getClientRects().length);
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

  // a row: in the group, or Ungrouped, the pointer is over, before the
  // first of its rows on whose middle is under the pointer; on a folded
  // one, its header. One with nobody shown opens a place for it when the
  // pointer reaches it, and Ungrouped with nobody is drawn while a row is
  // held. One switched off goes among the ones off there, and in no group
  // it is under Turned off, not Ungrouped.
  function liftRow(e, handle, row) {
    const off = row.matches(".off"), gone = $(off ? "#offHead" : "#pvGroups > .pv-gnone");
    const own = (r) => r.matches(".off") === off;
    lift(e, handle, row, (y) => {
      const zones = [];
      for (const h of document.querySelectorAll(off ? "#pvGroups > .pv-ghead:not(.pv-gnone), #offHead" : "#pvGroups > .pv-ghead")) {
        if (h.hidden) continue;
        const id = h.dataset.group, list = h.nextElementSibling, b = lay(list.hidden ? h : list);
        const folded = id ? groups().find((x) => x.id === id)?.folded : off ? offFolded : providers.providerUngroupedFolded;
        zones.push({ top: lay(h).top, bottom: b.bottom, ...folded && !pvQuery ? { head: h } : { list } });
      }
      const z = zones.find((z, i) => i === zones.length - 1 || y < (z.bottom + zones[i + 1].top) / 2);
      if (z.head) return z;
      const rows = [...z.list.children].filter((r) => r.matches(".row.provider:not(.dragging, [hidden])"));
      const next = rows.find((r) => (own(r) ? y < lay(r).mid : !off));
      return { list: z.list, before: next || null };
    }, (to, slot) => {
      const id = row.dataset.id, g = (to.head || to.list).dataset.group || "";
      const before = to.head ? null : [...to.list.children].slice([...to.list.children].indexOf(slot) + 1).find((r) => r.matches(".row.provider:not(.dragging)") && own(r))?.dataset.id;
      const was = onProviderIds(off), on = was.filter((x) => x !== id);
      // let go after the last of the group's own, or where it was in a group with none
      const mine = on.filter((x) => groupOf(x) === g);
      const i = before ? on.indexOf(before) : mine.length ? on.indexOf(mine.at(-1)) + 1 : was.indexOf(id);
      on.splice(i, 0, id);
      return () => dropRow(id, g, on, off);
    }, null, gone?.hidden ? [gone] : null);
  }
  // dropRow draws the provider in group g (or none) at its place in the
  // one order at once, then saves the group, then the order; one that
  // fails puts back what was, and a later move has the last word
  async function dropRow(id, g, on, off) {
    const prev = providers, was = groups(), moved = g !== groupOf(id), arranged = on.join() !== onProviderIds(off).join();
    if (!moved && !arranged) return;
    let k = 0;
    const order = prev.providers.map((p) => (!p.off === !off ? on[k++] : p.id)), byId = new Map(prev.providers.map((p) => [p.id, p]));
    const gs = moved ? regroup(was, [id], g ? { id: g } : null) : was;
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
  // a group, or Ungrouped: its rows tucked away while its header is held,
  // before the first other header whose middle is under the pointer, or
  // last
  function liftGroup(e, handle, h) {
    const box = $("#pvGroups");
    lift(e, handle, h, (y) => ({ list: box, before: [...box.children].find((x) => x !== h && x.matches(".pv-ghead:not([hidden])") && y < lay(x).mid) || null }), (_, slot) => {
      const ids = [...box.children].filter((x) => x === slot || x !== h && x.matches(".pv-ghead")).map((x) => (x === slot ? h : x).dataset.group);
      return () => ids.join() !== order().join() && arrange(ids);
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
  // newGroup names a group where it will be drawn, after the last group
  // (over Ungrouped while that is last); Escape or no name leaves the list
  // as it was
  function newGroup(go) {
    const h = el("div", "row-head off-head pv-ghead"), n = el("span"), u = $("#pvGroups > .pv-gnone");
    h.append(n);
    box().insertBefore(h, u && uAt() === groups().length ? u : null);
    named(renameIn(n, "", t("Name the group"), (v) => go({ id: newId(), name: v.trim() })), "");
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
