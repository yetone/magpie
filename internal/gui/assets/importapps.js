// The Import from other apps dialog (renderImportApps) and its rows
// (importAppRow): a provider another app has, its tick, and when magpie has
// one by that name already, how it comes in. openImportApps imports this
// before the dialog opens, so it weighs nothing on the core.
window.importAppRow = function importAppRow(ia, s, it, recount, boxes) {
  const p = it.provider;
  const pick = ia.picks[s.id + "\n" + it.ref];
  const row = el("label", "approw" + (pick ? "" : " dim"));
  const box = el("input");
  box.type = "checkbox";
  box.checked = !!pick?.on;
  box.disabled = !pick;
  box.onchange = () => { pick.on = box.checked; recount(); };
  if (pick) boxes.push(box);
  const who = el("div", "appwho");
  const name = el("div", "name");
  name.append(el("span", "", p.name || it.ref));
  if (it.from) name.append(el("span", "from", it.from));
  who.append(name);
  const bits = [];
  const host = hostOf(p.anthropic || p.chat || p.responses || "");
  if (it.skip) bits.push(t(it.skip));
  else {
    if (host) bits.push(host);
    if (p.key) bits.push(p.key);
    if (p.models?.length) bits.push(t(p.models.length === 1 ? "1 model" : "{n} models", { n: p.models.length }));
  }
  who.append(el("div", "sub", bits.join(" · ")));
  if (pick && it.off) who.append(el("div", "sub", t(it.off)));
  if (pick && (it.keyOf || it.status === "taken")) {
    const renamed = () => !!pick.name?.trim() && pick.name.trim() !== p.name;
    const choices = () => {
      const opts = [];
      if (it.keyOf) opts.push(["key", t("Add as another key")]);
      opts.push(["add", t(it.status === "taken" && !it.reserved && !renamed() ? "Keep both" : "Add as a new provider")]);
      // a subscription is never replaced by a provider of keys, nor is
      // anything by one the user gave a name of its own (#1487)
      if (it.status === "taken" && !it.reserved && !renamed()) opts.push(["replace", t("Replace it")]);
      // one way in alone needs no choice
      if (opts.length === 1) { pick.mode = opts[0][0]; const none = el("span"); none.hidden = true; return none; }
      const sg = segs(opts, pick.mode, (m) => { pick.mode = m; if (!pick.on) { pick.on = box.checked = true; recount(); } });
      sg.onclick = (e) => e.preventDefault(); // a click on a choice is not a click on the checkbox
      return sg;
    };
    who.append(el("div", "sub", t(it.reserved ? "{name} is a subscription in magpie; this one comes in beside it as a provider of its own" : "magpie has {name} already", { name: it.existing })));
    let sg = choices();
    if (it.status === "taken") {
      // a name that collides can be changed right here (#1487)
      const nm = input(pick.name ?? p.name, t("e.g. My Relay"));
      nm.className = "appname";
      nm.setAttribute("aria-label", t("Name"));
      nm.onclick = (e) => e.preventDefault(); // typing in it never ticks the row
      nm.oninput = () => {
        pick.name = nm.value;
        if (renamed() && pick.mode === "replace") pick.mode = "add";
        const next = choices();
        sg.replaceWith(next);
        sg = next;
        if (renamed() && !pick.on) { pick.on = box.checked = true; recount(); }
      };
      who.append(nm);
    }
    who.append(sg);
  }
  let tag = null;
  // which provider holds it, so the user can find it (#1486)
  if (it.status === "same" && it.existing) who.append(el("div", "sub", t("magpie has {name} already", { name: it.existing })));
  if (it.status === "same") tag = el("span", "apptag", t("Already added"));
  else if (it.skip) tag = el("span", "apptag", t("Can't import"));
  else if (it.status === "taken") tag = el("span", "apptag", t("Name in use"));
  else if (it.keyOf) tag = el("span", "apptag", t("Same vendor"));
  row.append(box, icon(p.icon || "generic"), who);
  if (tag) row.append(tag);
  return row;
};

// appIcon is an import source's logo; Claude Code, Codex, OpenCode and
// Antigravity's CLI have their marks among the vendor icons rather than an
// app tile of their own.
const appIcon = (id) => "icons/" + ({ "claude-code": "claudecode-color.svg", codex: "codex-color.svg", opencode: "opencode.svg", agy: "antigravity-color.svg" }[id] || `app-${id}.png`);

window.renderImportApps = function renderImportApps(ia) {
  const ed = el("div", "editor new importapps");
  ed.onclick = (e) => e.stopPropagation();
  const h = el("div", "ehead");
  h.append(el("b", "", t("Import from other apps")));
  ed.append(h);
  const bar = el("div", "bar");
  const count = el("span", "note grow");
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = cancelEdit;
  const go = el("button", "text primary", t("Import"));
  const recount = () => {
    const n = Object.values(ia.picks).filter((x) => x.on).length;
    count.textContent = n ? t("{n} selected", { n }) : "";
    go.disabled = !n;
  };
  bar.append(count, cancel, go);
  if (ia.loading) {
    ed.append(el("div", "appnote", t("Reading other apps…")), bar);
    go.disabled = true;
    return ed;
  }
  if (ia.error) {
    ed.append(el("div", "warnbox", ia.error), bar);
    go.disabled = true;
    return ed;
  }
  ed.append(el("div", "appnote", t("magpie reads these apps' settings and changes nothing in them. Pick the providers to bring over.")));
  // one tab per app magpie can import from, so which ones it can is plain
  // at a glance; each shows how many providers it has to bring over
  const tabs = el("div", "apptabs");
  tabs.setAttribute("role", "tablist");
  const list = el("div", "applist");
  const secs = {};
  const pickable = (s) => s.items.some((it) => ia.picks[s.id + "\n" + it.ref]);
  if (!ia.sources.some((s) => s.id === ia.tab)) {
    ia.tab = (ia.sources.find(pickable) || ia.sources.find((s) => s.found) || ia.sources[0])?.id;
  }
  const showTab = (id) => {
    ia.tab = id;
    for (const [sid, [tab, sec]] of Object.entries(secs)) {
      tab.classList.toggle("on", sid === id);
      tab.setAttribute("aria-selected", String(sid === id));
      sec.hidden = sid !== id;
    }
    list.scrollTop = 0;
  };
  for (const s of ia.sources) {
    const sec = el("div", "appsrc");
    const tab = el("button", "apptab" + (s.found && !s.error ? "" : " missing"));
    tab.setAttribute("role", "tab");
    const tlogo = el("img", "applogo");
    tlogo.src = appIcon(s.id);
    tlogo.alt = "";
    tlogo.draggable = false;
    const n = s.items.filter((it) => ia.picks[s.id + "\n" + it.ref]).length;
    tab.append(tlogo, el("span", "", s.name), el("span", "count", s.found && !s.error ? String(n) : "–"));
    tab.title = s.found ? (s.error || t(n === 1 ? "1 provider to bring over" : "{n} providers to bring over", { n })) : t("Not found on this computer");
    tab.onclick = () => showTab(s.id);
    tabs.append(tab);
    secs[s.id] = [tab, sec];
    const sh = el("div", "apphead");
    const logo = el("img", "applogo");
    logo.src = appIcon(s.id);
    logo.alt = "";
    logo.draggable = false;
    sh.append(logo, el("b", "", s.name), el("code", "", s.path.replace(/^\/Users\/[^/]+|^\/home\/[^/]+/, "~")));
    sec.append(sh);
    if (!s.found) sec.append(el("div", "appempty", t("Not found on this computer")));
    else if (s.error) sec.append(el("div", "appempty", s.error));
    else if (!s.items.length) sec.append(el("div", "appempty", t("No providers in it")));
    // everything this app has that can come over, on or off at once
    const mine = s.items.map((it) => ia.picks[s.id + "\n" + it.ref]).filter(Boolean);
    const boxes = [];
    const all = el("input");
    all.type = "checkbox";
    const allState = () => {
      const n = mine.filter((x) => x.on).length;
      all.checked = n > 0 && n === mine.length;
      all.indeterminate = n > 0 && n < mine.length;
    };
    const tick = () => { allState(); recount(); };
    for (const it of s.items) sec.append(importAppRow(ia, s, it, tick, boxes));
    if (mine.length) {
      const lab = el("label", "appall");
      all.onchange = () => {
        for (const x of mine) x.on = all.checked;
        for (const b of boxes) b.checked = all.checked;
        tick();
      };
      lab.append(all, el("span", "", t("Select all")));
      sh.append(lab);
      allState();
    }
    list.append(sec);
  }
  ed.append(tabs, list);
  showTab(ia.tab);
  go.onclick = async () => {
    const picks = [];
    for (const [k, v] of Object.entries(ia.picks)) {
      if (!v.on) continue;
      const [source, ref] = k.split("\n");
      picks.push({ source, ref, mode: v.mode, ...(v.name?.trim() ? { name: v.name.trim() } : {}) });
    }
    go.classList.add("busy");
    try {
      const was = pvIds();
      const r = await api("importapps", { picks });
      providers = r.state;
      importingApps = null;
      adding = false;
      editing = null;
      draft = null;
      providerDiscovery = [];
      discoveryAt = 0;
      discoveryRun++;
      discoveryPending = false;
      renderProviders();
      pvMarkAdded(was);
      discoverLocalProviders(true);
      state = await api("state");
      renderAgents();
      status(t("Imported {n}: {names}", { n: r.added.length, names: r.added.join(", ") }), "ok");
    } catch (e) {
      go.classList.remove("busy");
      if (!editorError(e.message, "err")) statusErr(e);
    }
  };
  ed.append(bar);
  recount();
  return ed;
};
