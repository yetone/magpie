// The background image folder's dialog (chen on Discord): the folder's
// pictures as thumbnails, one of them put behind the pages, renamed or
// deleted, several deleted at once, more brought in, and whether the next
// one is a random one or the next by name. Every change is one request
// (wallpaperdir.go) and answers with the folder as it now is, so what is
// drawn is always what is on the disk. appearance.js imports this when the
// folder's button is pressed, so it weighs nothing on the core.

const PICTURE = "M2.5 3.5h11v9h-11zM2.5 10.5l3-3 2.5 2.5 2-2 3.5 3.5M10.6 6.2h.01";
const BIN = "M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.5 9h6l.5-9";

// what the server turned down, in the reader's language
function wallSaid(m) {
  let q;
  if ((q = /^there is a file called "(.*)" already$/s.exec(m))) return t('There is a file called "{name}" already', { name: q[1] });
  if ((q = /^"(.*)" isn't a picture in that folder$/s.exec(m))) return t('"{name}" isn\'t in the folder any more', { name: q[1] });
  if (m === "that folder isn't there") return t("That folder isn't there");
  if (m === "that path isn't a folder") return t("That path isn't a folder");
  if (m.startsWith("a picture's name isn't empty")) return t('A name can\'t be empty, start with a dot or have / \\ : * ? " < > | in it');
  if (m.startsWith("a background image is a PNG")) return t("Only PNG, JPEG, GIF and WebP images of 16 MB at most");
  return m;
}

// wallpaperFolderSheet opens the dialog on folder, the answer to
// GET /api/appearance/folder.
window.wallpaperFolderSheet = function (folder) {
  const ed = el("div", "editor roomy wall-folder");
  const head = el("div", "ehead");
  head.append(el("b", "", t("Background image folder")));

  const err = el("p", "editor-error", "");
  const oops = (e, name) => { err.textContent = (name ? name + ": " : "") + wallSaid(e.message); };

  // ---- the folder ----
  const path = input(folder.dir, "/wallpapers");
  path.classList.add("wf-path");
  path.setAttribute("aria-label", t("Folder path"));
  path.spellcheck = false;
  const refresh = el("button", "text", t("Refresh"));
  refresh.type = "button";
  const where = el("div", "wf-where");
  where.append(path, refresh);
  if (!window.bootPrefs?.web) {
    const pick = el("button", "text", t("Choose folder"));
    pick.type = "button";
    pick.onclick = () => busy(pick, () => change({ choose: true }));
    where.append(pick);
  }
  const about = el("p", "lib-confirm wf-about", t("Type a folder on the computer or container running magpie. Its PNG, JPEG, GIF and WebP images become the background in turn, a new one each time magpie opens."));

  // ---- its pictures ----
  const count = el("span", "wf-count"); // how many there are, or how many are picked
  count.setAttribute("role", "status");
  const next = el("span", "wf-next", t("Next image"));
  next.id = "wfNext";
  next.title = t("Which image from this folder is the background the next time magpie opens");
  const order = segs([["", t("Random")], ["name", t("By name")]], folder.order || "", (id) => change({ order: id }).catch(oops));
  order.setAttribute("role", "group");
  order.setAttribute("aria-labelledby", next.id);
  const add = el("button", "text", t("Import images"));
  add.type = "button";
  const files = el("input");
  files.type = "file";
  files.multiple = true;
  files.accept = "image/png,image/jpeg,image/gif,image/webp";
  files.hidden = true;
  add.onclick = () => files.click();
  files.onchange = () => { const fs = [...files.files]; files.value = ""; busy(add, () => bringIn(fs)); };
  const tools = el("div", "wf-tools");
  const turn = el("span", "wf-order");
  turn.append(next, order);
  tools.append(count, turn, add, files);
  const grid = el("div", "wf-grid");
  grid.setAttribute("role", "group");
  grid.setAttribute("aria-label", t("Background image folder"));
  const none = el("p", "wf-none", t("No images in this folder yet"));

  // ---- what is picked, and Done ----
  const bar = el("div", "bar");
  const all = el("button", "text", t("Select all"));
  const ren = el("button", "text", t("Rename"));
  const del = el("button", "text danger", t("Delete"));
  const done = el("button", "text primary", t("Done"));
  for (const b of [all, ren, del, done]) b.type = "button";
  bar.append(all, ren, del, el("span", "grow"), done);
  done.onclick = cancelAsk;
  all.onclick = () => { for (const f of folder.files) picked.add(f.name); marks(); };
  ren.onclick = () => rename([...picked][0]);
  del.onclick = () => remove([...picked]);

  const picked = new Set();
  let tiles = new Map(); // a picture's tile, by its name and stamp: kept through a redraw
  let from = null; // where a Shift-click's run starts
  let at = null; // the tile Tab reaches
  let editing = null; // the rename under way: gives it up

  const change = async (body) => {
    const r = await writingPrefs(api("appearance/folder", body));
    folder = r.folder;
    prefs = r.settings;
    if (state) state.settings = prefs;
    applyPrefs(prefs);
    renderSettings();
    err.textContent = "";
    draw();
    return r;
  };
  const busy = async (b, run) => {
    if (b.disabled) return;
    b.disabled = true;
    b.classList.add("busy");
    try { await run(); } catch (e) { oops(e); } finally {
      b.disabled = false;
      b.classList.remove("busy");
    }
  };

  const look = async () => {
    const dir = path.value.trim();
    if (!dir) { err.textContent = t("Enter a folder path"); path.focus(NO_SCROLL); return; }
    if (dir !== folder.dir) { await change({ open: dir }); path.value = folder.dir; return; }
    folder = await api("appearance/folder");
    err.textContent = "";
    draw();
  };
  refresh.onclick = () => busy(refresh, look);
  path.onkeydown = (e) => {
    if (e.key !== "Enter" || e.isComposing) return;
    e.preventDefault();
    e.stopPropagation();
    busy(refresh, look);
  };

  // one after another: each is a request of its own, and shows as it lands
  const bringIn = async (list) => {
    let bad = null;
    for (const f of list) {
      try {
        if (f.size > 16 << 20) throw new Error(t("A background image is 16 MB at most"));
        await change({ add: { name: f.name, data: await wallBase64(f) } });
      } catch (e) { bad ||= [e, f.name]; }
    }
    if (bad) oops(...bad);
  };

  const use = async (name) => {
    const was = folder.now;
    folder.now = name; // the ring moves at once
    marks();
    try { await change({ use: name }); } catch (e) { folder.now = was; marks(); oops(e); }
  };

  const remove = async (names, forever) => {
    if (!names.length) return;
    const gone = forever || !folder.trash;
    const title = names.length === 1 ? t('Delete "{name}"?', { name: names[0] }) : t("Delete {n} images?", { n: names.length });
    if (!(await confirmAction(title, gone ? t("Deleted for good: this can't be undone.") : t("Deleted images go to the Trash."), t("Delete")))) return;
    const i = folder.files.findIndex((f) => names.includes(f.name));
    try {
      const r = await change({ remove: names, forever: !!forever });
      for (const n of names) if (!r.left?.includes(n)) picked.delete(n);
      marks();
      if (r.left?.length) return await stuck(r.left, r.said);
      focusTile(folder.files[Math.min(i, folder.files.length - 1)]?.name);
    } catch (e) { oops(e); }
  };
  // the Trash didn't take them (a network folder has none): asked again,
  // since for good is another thing than what was agreed to
  const stuck = async (names, said) => {
    if (!(await confirmAction(t("The Trash didn't take them"), said + "\n" + t("Delete for good instead? This can't be undone."), t("Delete for good")))) return;
    try {
      await change({ remove: names, forever: true });
      for (const n of names) picked.delete(n);
      marks();
    } catch (e) { oops(e); }
  };

  const rename = (name) => {
    const tile = tileOf(name);
    if (!tile) return;
    editing?.();
    const dot = name.lastIndexOf("."), stem = dot > 0 ? name.slice(0, dot) : name;
    const label = tile.querySelector(".wf-name");
    const row = el("span", "wf-rename");
    const inp = input(stem, "");
    inp.setAttribute("aria-label", t("Rename"));
    inp.spellcheck = false;
    row.append(inp, el("span", "wf-ext", dot > 0 ? name.slice(dot) : ""));
    let over = false;
    const stop = () => { if (over) return; over = true; editing = null; row.replaceWith(label); };
    const save = async (leaving) => {
      if (over || inp.disabled) return;
      const to = inp.value.trim();
      if (to === stem || (leaving && !to)) { stop(); if (!leaving) focusTile(name); return; }
      inp.disabled = true;
      try {
        const r = await writingPrefs(api("appearance/folder", { rename: name, to }));
        stop();
        if (picked.delete(name)) picked.add(r.name);
        if (at === name) at = r.name;
        folder = r.folder;
        prefs = r.settings;
        if (state) state.settings = prefs;
        renderSettings();
        err.textContent = "";
        draw();
        if (!leaving) focusTile(r.name);
      } catch (e) {
        oops(e);
        inp.disabled = false;
        if (leaving) stop(); else { inp.focus(NO_SCROLL); inp.select(); }
      }
    };
    inp.onkeydown = (e) => {
      e.stopPropagation();
      if (e.key === "Enter" && !e.isComposing) { e.preventDefault(); save(); }
    };
    inp.onblur = () => save(true);
    label.replaceWith(row);
    editing = () => { stop(); focusTile(name); };
    inp.focus(NO_SCROLL);
    inp.select();
  };

  // ---- drawing ----
  const tileOf = (name) => [...tiles.values()].find((n) => n.dataset.name === name);
  const focusTile = (name) => tileOf(name)?.querySelector(".wf-pic").focus(NO_SCROLL);
  const toggle = (name, run) => {
    const names = folder.files.map((f) => f.name);
    if (run && from !== null && names.includes(from)) {
      const [a, b] = [names.indexOf(from), names.indexOf(name)].sort((x, y) => x - y);
      for (const n of names.slice(a, b + 1)) picked.add(n);
    } else {
      if (!picked.delete(name)) picked.add(name);
      from = name;
    }
    marks();
  };
  const menu = (pic, name, e) => {
    const several = picked.has(name) && picked.size > 1;
    openRowMenu(pic, several
      ? [{ name: t("Delete {n} images", { n: picked.size }), literal: true, icon: BIN, run: () => remove([...picked]) }]
      : [
        { name: "Use as background", icon: PICTURE, off: name === folder.now, run: () => use(name) },
        { name: "Rename", icon: PENCIL, key: "F2", run: () => rename(name) },
        { name: "Delete", icon: BIN, sep: true, run: () => remove([name]) },
      ], { x: e.clientX, y: e.clientY });
  };
  const make = (f) => {
    const name = f.name;
    const tile = el("div", "wf-tile");
    tile.dataset.name = name;
    const pic = el("button", "wf-pic");
    pic.type = "button";
    pic.title = name;
    pic.setAttribute("aria-label", name);
    const img = el("img");
    img.alt = "";
    img.loading = "lazy";
    img.decoding = "async";
    img.draggable = false;
    img.onload = () => img.classList.add("in");
    img.src = "api/appearance/folder/thumb?name=" + encodeURIComponent(name) + "&v=" + f.mod + "-" + f.size;
    pic.append(img);
    // a click puts it behind the pages; while some are picked, picks
    pic.onclick = (e) => (e.shiftKey || e.metaKey || e.ctrlKey || picked.size ? toggle(name, e.shiftKey) : use(name));
    const tick = el("button", "wf-tick");
    tick.type = "button";
    tick.tabIndex = -1;
    tick.setAttribute("role", "checkbox");
    tick.setAttribute("aria-label", t("Select {name}", { name }));
    tick.append(svg("M4 8.4l2.7 2.7L12 5.4", 12, 2));
    tick.onclick = (e) => toggle(name, e.shiftKey);
    const label = el("span", "wf-name", name);
    label.title = name;
    tile.append(pic, tick, label);
    tile.oncontextmenu = (e) => {
      if (e.target.closest(".wf-rename")) return; // the field's own menu
      e.preventDefault();
      e.stopPropagation();
      menu(pic, name, e);
    };
    return tile;
  };
  // which is behind the pages, which are picked, and the bar for them
  const marks = () => {
    const names = folder.files.map((f) => f.name);
    if (!names.includes(at)) at = names.includes(folder.now) ? folder.now : names[0];
    for (const n of tiles.values()) {
      const name = n.dataset.name, on = picked.has(name), now = name === folder.now;
      n.classList.toggle("on", on);
      n.classList.toggle("now", now);
      const pic = n.querySelector(".wf-pic");
      pic.tabIndex = name === at ? 0 : -1;
      if (now) pic.setAttribute("aria-current", "true"); else pic.removeAttribute("aria-current");
      n.querySelector(".wf-tick").setAttribute("aria-checked", String(on));
    }
    grid.classList.toggle("picking", picked.size > 0);
    count.textContent = picked.size ? t("{n} selected", { n: picked.size }) : names.length === 1 ? t("1 image") : t("{n} images", { n: names.length });
    del.hidden = !picked.size;
    all.hidden = !picked.size || picked.size === names.length;
    ren.hidden = picked.size !== 1;
  };
  const draw = () => {
    editing?.();
    const has = new Set(folder.files.map((f) => f.name));
    for (const n of picked) if (!has.has(n)) picked.delete(n);
    const kept = new Map();
    for (const f of folder.files) {
      const key = f.name + "\n" + f.mod + "\n" + f.size;
      kept.set(key, tiles.get(key) || make(f));
    }
    tiles = kept;
    const nodes = [...kept.values()];
    // moved only when they changed, so a redraw takes neither the focus nor
    // the place scrolled to
    if (nodes.length !== grid.children.length || nodes.some((n, i) => n !== grid.children[i])) {
      const was = grid.contains(document.activeElement) ? document.activeElement : null;
      grid.replaceChildren(...nodes);
      if (was?.isConnected) was.focus(NO_SCROLL);
    }
    const n = folder.files.length;
    about.hidden = !!folder.dir;
    tools.hidden = !folder.dir || !!folder.error;
    grid.hidden = !n;
    none.hidden = !!n || tools.hidden;
    if (folder.error) oops(new Error(folder.error));
    marks();
  };

  grid.addEventListener("focusin", (e) => {
    const name = e.target.closest(".wf-tile")?.dataset.name;
    if (!name || name === at) return;
    at = name;
    for (const n of tiles.values()) n.querySelector(".wf-pic").tabIndex = n.dataset.name === at ? 0 : -1;
  });
  // a click beside the pictures lets go of what was picked
  grid.onclick = (e) => { if (e.target === grid && picked.size) { picked.clear(); marks(); } };
  grid.onkeydown = (e) => {
    const pic = e.target.closest(".wf-pic");
    if (!pic) return;
    const name = pic.parentNode.dataset.name;
    const all = [...grid.children], i = all.indexOf(pic.parentNode);
    if (e.key === "F2") { e.preventDefault(); rename(name); return; }
    if (e.key === "Delete" || (e.key === "Backspace" && e.metaKey)) { e.preventDefault(); remove(picked.size ? [...picked] : [name]); return; }
    if (e.key === " ") { e.preventDefault(); toggle(name, e.shiftKey); return; }
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "a") { e.preventDefault(); for (const f of folder.files) picked.add(f.name); marks(); return; }
    const row = all.filter((n) => n.offsetTop === all[0].offsetTop).length;
    const step = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -row, ArrowDown: row }[e.key];
    if (!step || e.metaKey || e.ctrlKey || e.altKey) return;
    e.preventDefault();
    all[i + step]?.querySelector(".wf-pic").focus(); // the arrows bring the next one into view
  };
  // Space picks: the click a button makes of it on the way up is not one
  grid.onkeyup = (e) => { if (e.key === " " && e.target.closest(".wf-pic")) e.preventDefault(); };
  // Escape ends what is nearest: a menu (menuEscape in app.js, which has had
  // the key by now), a rename, what is picked, then the dialog
  const back = (e) => {
    if (!ed.isConnected) { removeEventListener("keydown", back, true); return; }
    if (e.key !== "Escape" || e.defaultPrevented || confirmationPending || confirmAsk !== ed) return;
    if (editing) editing();
    else if (picked.size) { picked.clear(); marks(); }
    else return;
    e.preventDefault();
    e.stopImmediatePropagation();
  };
  addEventListener("keydown", back, true);

  // the folder and the tools hold still, and what went wrong is seen
  // wherever the pictures are scrolled to
  const top = el("div", "wf-top"), body = el("div", "ebody");
  top.append(where, about, tools);
  body.append(grid, none);
  ed.append(head, top, body, err, bar);
  ed.classList.add("framed");
  draw();
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  if (folder.dir) done.focus(NO_SCROLL);
  else path.focus(NO_SCROLL);
};
