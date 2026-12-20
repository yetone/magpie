// Installed narrowed as Discover is (WJaunita45604 on X): the same strip of
// kinds and the same Origin menu, over what is installed. Each plugin is
// put where Discover puts it: its card's kind and origin (kindOf, srcOf),
// and for one the market doesn't list, the same read from what it is: its
// chips' kind, a git one on GitHub, a @magpie-community package the
// community's, else another author's. plugins.js imports this when its
// page is first drawn, so it weighs nothing on the core; until then the
// list is drawn whole. st holds the picks; the strip and the menu show
// only where there are two or more to pick from.
window.pmInstalled = function ({ es, st, everything, entryOf, kindOf, srcOf, name, isGit, ORDER, SOURCES, kindStrip, originButton, drawBody }) {
  const card = new Map();
  for (const l of everything(() => true)) { const e = entryOf(l.package); if (e && !card.has(e)) card.set(e, l); }
  const sorted = es.map((e) => {
    const l = card.get(e);
    if (l) return { e, kind: kindOf(l), src: srcOf(l) };
    const kind = e.middleware || e.isMiddleware || e.gateway || e.isGateway ? "mw" : e.isPrivacy ? "pm" : e.agent || e.isAgent ? "ag" : e.tools?.length && !e.providers?.length ? "tl" : e.page && !e.providers?.length ? "pg" : "pv";
    return { e, kind, src: isGit(e.spec) ? "gh" : name(e.spec).startsWith("@magpie-community/") ? "ours" : "third" };
  });
  const kinds = ORDER.filter((k) => sorted.some((x) => x.kind === k));
  const srcs = SOURCES.map(([v]) => v).filter((v) => v && sorted.some((x) => x.src === v));
  if (!kinds.includes(st.kind) || kinds.length < 2) st.kind = "";
  if (!srcs.includes(st.src) || srcs.length < 2) st.src = "";
  const base = sorted.filter((x) => !st.src || x.src === st.src);
  const shown = base.filter((x) => !st.kind || x.kind === st.kind).map((x) => x.e);
  let none = null;
  if (!shown.length) {
    // a pick that leaves nothing says so, with the way back
    none = el("div", "pm-ghnone");
    const every = el("button", "text", t("Show all"));
    every.type = "button";
    every.onclick = () => { st.kind = st.src = ""; drawBody(); };
    none.append(el("span", "", t("No plugin matches")), every);
  }
  const counts = kinds.length > 1 ? ["", ...kinds].map((k) => base.filter((x) => !k || x.kind === k).length) : [];
  return {
    shown, none,
    sig: JSON.stringify([kinds, counts, st.kind, srcs, st.src]),
    makeStrip: () => kinds.length > 1 ? kindStrip(kinds, (k) => base.filter((x) => !k || x.kind === k).length, st.kind, (k) => { st.kind = k; drawBody(); }) : null,
    makePop: () => srcs.length > 1 ? originButton(st.src, null, (v) => { st.src = v; drawBody(); }) : null,
  };
};

// Draw Installed's body keeping the sticky filter bar (.pm-listhead.pm-bar)
// in place across redraws while its pills/counts haven't changed, so
// switching to Plugins never flashes the top bar (chen on Discord).
let instBar = null, instBarKey = "", instFill = () => {};
window.pmDrawInstalled = function (ctx) {
  const { body, mine, failed, busy, checking, checked, checkedAt, upProg, idleAsk, setIdleAsk, inst, everything, entryOf, kindOf, srcOf, name, onNPM, isGit, newer, gitBehind, shownName, installedRow, ORDER, SOURCES, kindStrip, originButton, logo, act, checkUpdates, cload, drawBody, skeleton, lang, toDiscover } = ctx;
  const out = [];
  const sink = { append(...xs) { out.push(...xs); } };
  if (failed && !mine) {
    out.push(el("p", "pm-empty", t("Couldn't load the plugins: {error}", { error: failed })));
    pmLeftovers(sink, mine, logo, act, busy);
    replaceKeeping(body, out);
    return;
  }
  if (!mine) {
    out.push(skeleton(2));
    pmLeftovers(sink, mine, logo, act, busy);
    replaceKeeping(body, out);
    return;
  }
  const es = mine.plugins || [];
  if (!es.length) {
    const none = el("div", "pm-none");
    none.append(logo("", true), el("b", "", t("No plugins yet")), el("p", "", t("Install a subscription or a middleware from Discover; a subscription signs in from here.")));
    const b = el("button", "pm-act get", t("Discover plugins"));
    b.onclick = toDiscover;
    none.append(b);
    out.push(none);
    pmLeftovers(sink, mine, logo, act, busy);
    replaceKeeping(body, out);
    return;
  }
  const outdated = es.filter((e) => (e.latest && e.version && newer(e.latest, e.version)) || (gitBehind(e) && !e.off));
  pmUpdates(sink, { outdated, shownName, busy, checking, act, upProg, onNPM, name, cload, drawBody });
  pmIdle(sink, { es, shownName, busy, checking, idleAsk, setIdleAsk, act, SUBS });
  const f = pmInstalled({ es, st: inst, everything, entryOf, kindOf, srcOf, name, isGit, ORDER, SOURCES, kindStrip, originButton, drawBody });
  const list = el("div", "list pm-list");
  const fill = () => list.replaceChildren(...[...f.shown].sort(byName(sortOf("plugins"), shownName)).map(installedRow));
  instFill = fill;
  if (es.length > 1) {
    const barKey = JSON.stringify([lang(), f.sig || "", sortOf("plugins")]);
    let h;
    if (instBar && instBar.isConnected && instBarKey === barKey) {
      h = instBar;
    } else {
      h = el("div", "row-head pm-listhead");
      const strip = f.makeStrip(), pop = f.makePop();
      h.append(...[strip, el("span", "grow"), pop, sortBy("plugins", NAME_SORTS, () => instFill())].filter(Boolean));
      h.classList.toggle("pm-bar", !!(strip || pop));
      instBar = h;
      instBarKey = barKey;
    }
    out.push(h);
  }
  fill();
  out.push(list);
  if (f.none) out.push(f.none);
  const foot = el("div", "pm-foot");
  foot.append(el("span", "", mine.bun ? t("Plugins run on Bun {v}", { v: mine.bunVersion }) : ""), el("span", "grow"));
  if (es.some((e) => onNPM(e.spec) || isGit(e.spec))) {
    const all = checking === true;
    const c = el("button", "text pm-check" + (all ? " busy" : ""));
    if (all) c.append(el("span", "spin"));
    c.append(el("span", "", all ? t("Checking…") : t("Check for updates")));
    c.title = t("Ask npm now for each plugin's newest version") + (checked ? "\n" + t("Last checked {time}", { time: checkedAt() }) : "");
    c.disabled = checking || busy.size > 0;
    c.onclick = () => checkUpdates();
    foot.append(c);
  }
  out.push(foot);
  pmLeftovers(sink, mine, logo, act, busy);
  replaceKeeping(body, out);
};

// what a failed install left in plugins/ that no plugin is installed as:
// Bun installs each again with every plugin, and one it can't install
// failed them all (agency-agents, CHENGJIAHEGOXIS on X). Each can be
// removed here, below Installed's list, empty or not.
window.pmLeftovers = function (body, mine, logo, act, busy) {
  const ls = mine?.leftovers || [];
  if (!ls.length) return;
  const box = el("section", "pm-sec pm-leftovers");
  const h = el("div", "pm-sechead");
  h.append(el("h3", "", t("Not used by any plugin")));
  const list = el("div", "list pm-list");
  for (const x of ls) {
    const r = el("div", "row pm-row");
    r.dataset.leftover = x.name;
    const who = el("div", "who");
    const nm = el("div", "name");
    nm.append(el("span", "", x.name));
    if (x.version) nm.append(el("span", "pm-ver", "v" + x.version));
    who.append(nm);
    const val = el("div", "val");
    const key = "leftover:" + x.name;
    const rm = el("button", "text quiet", busy.get(key) === "leftover" ? t("Removing…") : t("Remove"));
    rm.title = x.spec;
    rm.disabled = busy.size > 0;
    rm.onclick = () => act(key, "leftover", { spec: x.name });
    val.append(rm);
    r.append(logo("", false), who, val);
    list.append(r);
  }
  box.append(h, list);
  body.append(box);
};

// provider plugins with no sign-in or calls for 30+ days (gandli on X):
// one banner above Installed's list to batch disable or batch remove them,
// with a per-plugin checklist confirmation before acting.
window.pmIdle = function (body, { es, shownName, busy, checking, idleAsk, setIdleAsk, act, SUBS }) {
  const idle = es.filter((e) => e.idle);
  if (!idle.length) return;
  const idleOn = idle.filter((e) => !e.off);
  const bar = el("div", "pm-idle");
  const top = el("div", "pm-idle-top");
  top.append(
    el("span", "pm-dot"),
    el("span", "grow", idle.length === 1
      ? t("{name} hasn't been signed in or used for 30+ days", { name: shownName(idle[0]) })
      : t("{n} plugins haven't been signed in or used for 30+ days", { n: idle.length })),
  );
  const acts = el("div", "pm-idle-acts");
  const openAsk = (op) => {
    if (idleAsk?.op === op) { setIdleAsk(null); return; }
    const pool = op === "off" ? idleOn : idle;
    setIdleAsk({ op, pick: new Set(pool.map((e) => e.spec)) });
  };
  if (idleOn.length) {
    const b = el("button", "pm-act pm-idle-off", busy.get("*") === "batch-off" ? t("Switching off…") : t("Disable unused ({n})", { n: idleOn.length }));
    b.type = "button";
    b.disabled = busy.size > 0 || checking;
    b.onclick = () => openAsk("off");
    acts.append(b);
  }
  const rm = el("button", "pm-act pm-idle-rm danger", busy.get("*") === "batch-remove" ? t("Removing…") : t("Remove unused ({n})", { n: idle.length }));
  rm.type = "button";
  rm.disabled = busy.size > 0 || checking;
  rm.onclick = () => openAsk("remove");
  acts.append(rm);
  top.append(acts);
  bar.append(top);

  if (idleAsk && !busy.size) {
    const pool = idleAsk.op === "off" ? idleOn : idle;
    if (pool.length) {
      const specs = new Set(pool.map((e) => e.spec));
      for (const s of [...idleAsk.pick]) if (!specs.has(s)) idleAsk.pick.delete(s);
      const panel = el("div", "pm-idle-ask");
      const list = el("div", "pm-idle-list");
      for (const e of pool) {
        const row = el("label", "pm-idle-item");
        const cb = el("input");
        cb.type = "checkbox";
        cb.checked = idleAsk.pick.has(e.spec);
        cb.onchange = () => { if (cb.checked) idleAsk.pick.add(e.spec); else idleAsk.pick.delete(e.spec); syncGo(); };
        const info = el("span", "pm-idle-who");
        info.append(el("span", "pm-idle-name", shownName(e)));
        const meta = [e.idle.reason === "unsigned" ? t("Not signed in · {n}d", { n: e.idle.days }) : t("Unused · {n}d", { n: e.idle.days })];
        if (e.off) meta.push(t("Off"));
        const moved = (e.moved || []).map((id) => SUBS.find((x) => x.agent === id)?.name || id);
        if (moved.length) meta.push(t("Serves {names}", { names: moved.join(t(", ")) }));
        info.append(el("span", "pm-idle-meta", meta.join(" · ")));
        // what a built-in moved onto it loses, as the row's own ask says
        if (moved.length) {
          info.append(el("span", "pm-idle-meta pm-idle-loses", t(idleAsk.op === "remove"
            ? "{names} stops working until the plugin is installed again. Its accounts are kept."
            : "{names} stops working while the plugin is off. Its accounts are kept.", { names: moved.join(t(", ")) })));
        }
        row.append(cb, info);
        list.append(row);
      }
      const foot = el("div", "pm-idle-foot");
      const cancel = el("button", "text", t("Cancel"));
      cancel.type = "button";
      cancel.onclick = () => setIdleAsk(null);
      const go = el("button", "pm-act" + (idleAsk.op === "remove" ? " danger" : ""), "");
      go.type = "button";
      const syncGo = () => {
        const n = idleAsk.pick.size;
        go.disabled = n === 0 || busy.size > 0;
        go.textContent = idleAsk.op === "off"
          ? (n === 1 ? t("Disable 1 plugin") : t("Disable {n} plugins", { n }))
          : (n === 1 ? t("Remove 1 plugin") : t("Remove {n} plugins", { n }));
      };
      syncGo();
      go.onclick = () => {
        const chosen = pool.filter((e) => idleAsk.pick.has(e.spec)).map((e) => e.spec);
        if (!chosen.length) return;
        const op = idleAsk.op === "off" ? "batch-off" : "batch-remove";
        const okMsg = idleAsk.op === "off"
          ? (chosen.length === 1 ? t("1 plugin switched off") : t("{n} plugins switched off", { n: chosen.length }))
          : (chosen.length === 1 ? t("1 plugin removed") : t("{n} plugins removed", { n: chosen.length }));
        setIdleAsk(null);
        act("*", op, { specs: chosen }, () => status(okMsg, "ok"));
      };
      foot.append(el("span", "grow"), cancel, go);
      panel.append(list, foot);
      bar.append(panel);
    }
  }
  body.append(bar);
};

window.pmIdleChip = function (idle) {
  const c = el("span", "pm-chip soft pm-idlechip", idle.reason === "unsigned" ? t("Not signed in ({n}d)", { n: idle.days }) : t("Idle {n}d", { n: idle.days }));
  c.title = idle.reason === "unsigned" ? t("Not signed in for {n} days", { n: idle.days }) : t("No calls in the last {n} days", { n: idle.days });
  return c;
};

window.pmUpdates = function (body, { outdated, shownName, busy, checking, act, upProg, onNPM, name, cload, drawBody }) {
  if (!outdated.length) return;
  const bar = el("div", "pm-updates");
  const names = outdated.map(shownName).join(t(", "));
  bar.append(el("span", "pm-dot"), el("span", "grow", outdated.length === 1
    ? t("A newer version of {name} is out", { name: names })
    : t("Newer versions of {n} plugins are out: {names}", { n: outdated.length, names })));
  // only an update says Updating: a batch removal or switch-off holds the
  // button too, and said Updating beside Removing (cxzlw on Discord)
  const up = el("button", "pm-act pm-up", busy.get("*") === "update" ? t("Updating…") : t("Update all ({n})", { n: outdated.length }));
  up.type = "button";
  up.disabled = busy.size > 0 || checking;
  up.onclick = () => act("*", "update", {}, () => status(t("Plugins updated"), "ok"));
  bar.append(up);
  if (busy.get("*") === "update") {
    const prog = el("span", "pm-prog"), f = el("i");
    f.style.transform = `scaleX(${upProg})`;
    prog.append(f);
    bar.append(prog);
  }
  body.append(bar);
  const ns = outdated.filter((e) => onNPM(e.spec)).map((e) => name(e.spec));
  if (ns.length) cload().then(() => window.pmChanges?.ask(ns)).then((f) => f && drawBody());
};
