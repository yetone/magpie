// Settings › General's look (CHENGJIAHEGOXIS on X): an accent colour of
// the reader's own and a picture behind the window's pages, beside the
// Colorblind, Reduce motion and Loading bird rows. The stylesheet that
// draws the look is the server's (appearance.go): boot.js puts it in
// before the first paint, and lookPaint takes it again once it changed.
// app.js imports this when Settings draws or the look changed, so it
// weighs nothing on the core.

// the presets: magpie's own first, then a few quiet ones
const ACCENTS = () => [["", t("Default"), "#4f46e5"], ["#2563eb", t("Blue")], ["#0d9488", t("Teal")], ["#16a34a", t("Green")], ["#ea580c", t("Orange")], ["#db2777", t("Pink")], ["#52525b", t("Graphite")]];

let lookVersion = 0;
window.lookPaint = async function () {
  const version = ++lookVersion;
  try {
    const r = await (await fetch("api/appearance/css")).json();
    if (version !== lookVersion) return;
    let st = document.getElementById("lookCSS");
    if (!st) document.head.append((st = Object.assign(document.createElement("style"), { id: "lookCSS" })));
    st.textContent = (r.css || "").replace(/url\("api\/appearance\/wallpaper/g, () => 'url("' + new URL("api/appearance/wallpaper", document.baseURI).href);
    if (r.mark) markApp(r.mark);
    // shown everywhere in one frame (app.js themeSwap), the panel's tint and
    // the title bar too
    window.themeSwap?.();
  } catch { /* the look stays as drawn */ }
};

// the tab's favicon, the home screen's icon and the standalone window's
// colours in the accent (webappmark.go, eachg0 on X), as boot.js puts
// them in: a new address, so the tab draws the new bird at once
function markApp(m) {
  const set = (s, a, v) => { const e = document.head.querySelector(s); if (e && v && e.getAttribute(a) !== v) e.setAttribute(a, v); };
  set('link[rel="icon"]', "href", m.icon);
  set('link[rel="apple-touch-icon"]', "href", m.touch);
  set('meta[name="theme-color"][media*="light"]', "content", m.light);
  set('meta[name="theme-color"][media*="dark"]', "content", m.dark);
}

window.drawLook = function (s, keep) {
  // Increase contrast: left to the system, it shows what the system asks
  // for, and either choice is the user's from then on (usrname1833)
  $("#contrastSegs").title = t("Darker text, clearer edges and selection, as with the system's Increase Contrast");
  $("#contrastSegs").replaceChildren(segsOO(s.contrast === "more" || (!s.contrast && matchMedia("(prefers-contrast: more)").matches), (v) => savePrefs({ ...keep, contrast: v ? "more" : "normal" })));
  $("#colorblindSegs").title = t("Colorblind-safe chart colors, and each allowance window's line in a dash of its own");
  $("#colorblindSegs").replaceChildren(segsOO(s.colorblind, (v) => savePrefs({ ...keep, colorblind: v })));
  $("#reduceMotionSegs").title = t("Animations stand still, as with the system's Reduce Motion, so magpie keeps the computer less busy");
  $("#reduceMotionSegs").replaceChildren(segsOO(s.reduceMotion, (v) => savePrefs({ ...keep, reduceMotion: v })));
  $("#birdSegs").title = t("magpie's bird hops on what is still loading; Off keeps it away, and magpie stops looking for it");
  $("#birdSegs").replaceChildren(segsOO(!s.noBird, (v) => savePrefs({ ...keep, noBird: !v })));
  // Routing savings reads On only while all of it shows: with a small
  // card's × or the groups page's panel's Hide in force it reads Off, as
  // their status line says to pick On here, which brings them back
  // (settingsapi). It read On over a hidden panel, and On, picked
  // already, looked like nothing to do (chen on Discord)
  $("#savingsSegs")?.replaceChildren(segsOO(!s.noSavings && !s.noSavingsCard && !s.noSavingsPanel, (v) => savePrefs({ ...keep, noSavings: !v }).then(() => window.routingSavedShown?.())));
  drawAccent(s, keep);
  drawWallpaper(s);
};

function drawAccent(s, keep) {
  const box = $("#accentPick");
  if (!box) return;
  const now = (s.accent || "").toLowerCase();
  const pick = (v) => savePrefs({ ...keep, accent: v });
  const swatch = (v, name, color) => {
    const b = el("button", "swatch" + (v === now ? " on" : ""));
    b.type = "button";
    b.setAttribute("role", "radio");
    b.setAttribute("aria-checked", String(v === now));
    b.title = name;
    b.setAttribute("aria-label", name);
    b.dataset.accent = v;
    b.style.setProperty("--sw", color || v);
    b.onclick = () => v !== now && pick(v);
    return b;
  };
  const presets = ACCENTS();
  const list = presets.map(([v, name, color]) => swatch(v, name, color));
  // a colour of the reader's own, from magpie's own picker (colorPop)
  const mine = now && !presets.some(([v]) => v === now);
  const own = el("button", "swatch own" + (mine ? " on" : ""));
  own.type = "button";
  own.title = t("Custom color");
  own.setAttribute("aria-label", own.title);
  own.setAttribute("role", "radio");
  own.setAttribute("aria-checked", String(!!mine));
  own.setAttribute("aria-haspopup", "dialog");
  own.setAttribute("aria-expanded", "false");
  if (mine) own.style.setProperty("--sw", now);
  own.onclick = () => protoMenu?.anchor === own ? closeProtoMenu() : colorPop(own, mine ? now : "", (v) => v !== now && pick(v));
  box.replaceChildren(...list, own);
}

// colorPop: a colour of the reader's own, in an app menu rather than the
// system's colour panel (mirror960896 on X): hues in four tones over a row
// of greys, and a hex field for any other. A click on one, or Enter in the
// field, picks it. No transparency: the accent is text and fills, which
// must read on every ground.
// Routing gives it an agent's colour too (window.colorPop).
const HUES = [0, 20, 38, 52, 90, 140, 170, 192, 212, 232, 262, 300, 330];
const TONES = [[80, 74], [72, 58], [70, 44], [62, 32]];
function hsl(h, sat, l) {
  sat /= 100; l /= 100;
  const f = (n) => { const k = (n + h / 30) % 12; return Math.round(255 * (l - sat * Math.min(l, 1 - l) * Math.max(-1, Math.min(k - 3, 9 - k, 1)))); };
  return "#" + [f(0), f(8), f(4)].map((v) => v.toString(16).padStart(2, "0")).join("");
}
function colorPop(anchor, now, pick) {
  closeProtoMenu();
  const box = el("div", "pop color-pop");
  box.setAttribute("role", "dialog");
  box.setAttribute("aria-label", t("Custom color"));
  const cols = HUES.length;
  const colors = [...TONES.flatMap(([sat, l]) => HUES.map((h) => hsl(h, sat, l))), ...HUES.map((_, i) => hsl(0, 0, 96 - i * 88 / (cols - 1)))];
  const grid = el("div", "cp-grid");
  grid.style.setProperty("--cols", cols);
  const done = (v) => { closeProtoMenu(); anchor.focus(); pick(v); };
  const dots = colors.map((c) => {
    const b = el("button", "swatch" + (c === now ? " on" : ""));
    b.type = "button";
    b.style.setProperty("--sw", c);
    b.title = c;
    b.setAttribute("aria-label", c);
    b.onclick = () => done(c);
    return b;
  });
  grid.append(...dots);
  const line = el("label", "cp-hex");
  const seen = el("span", "swatch");
  const hex = el("input");
  hex.type = "text";
  hex.spellcheck = false;
  hex.maxLength = 7;
  hex.value = now || "#";
  hex.setAttribute("aria-label", t("Hex color"));
  const valid = () => /^#[0-9a-f]{6}$/.test(hex.value.trim().toLowerCase().replace(/^([0-9a-f])/, "#$1"));
  const read = () => hex.value.trim().toLowerCase().replace(/^([0-9a-f])/, "#$1");
  const show = () => { seen.style.setProperty("--sw", valid() ? read() : "transparent"); line.classList.toggle("bad", hex.value.length > 1 && !valid()); };
  hex.oninput = show;
  hex.onkeydown = (e) => { if (e.key === "Enter" && valid()) { e.preventDefault(); done(read()); } };
  show();
  line.append(seen, hex);
  box.append(grid, line);
  document.body.append(box);
  placeMenu(box, anchor, "right");
  box.style.setProperty("--ox", Math.max(12, anchor.getBoundingClientRect().left + 9 - box.getBoundingClientRect().left) + "px");
  anchor.classList.add("open");
  anchor.setAttribute("aria-expanded", "true");
  const keys = (e) => {
    const i = dots.indexOf(document.activeElement);
    const to = i < 0 ? -1 : { ArrowLeft: i - 1, ArrowRight: i + 1, ArrowUp: i - cols, ArrowDown: i + cols }[e.key];
    if (to === undefined || to < 0) return;
    e.preventDefault();
    (dots[to] || hex).focus(NO_SCROLL);
  };
  holdMenu(box, anchor, keys, (e) => scrollCloses(box, e) && closeProtoMenu());
  (dots.find((b) => b.classList.contains("on")) || dots[0]).focus(NO_SCROLL);
}
window.colorPop = colorPop;

// wallShow: how much of the picture shows through the page (mirror960896
// on X), a drawn slider as the agents' effort one. Dragged, the page shows
// it at once; let go, it is saved (appearance.go draws it from then on).
// Increase contrast keeps the cards whole, so it rests there.
const SHOWS = [10, 16, 20, 25, 30, 35, 40, 45, 50, 55, 60, 65, 70, 75, 80, 85, 90, 95, 100];
function wallShow(s) {
  const more = s.contrast === "more" || (!s.contrast && matchMedia("(prefers-contrast: more)").matches);
  const off = !!s.wallpaperOff;
  const locked = more || off;
  const track = el("div", "eslide wall-show");
  const name = t("How much of the picture shows through");
  track.setAttribute("role", "slider");
  track.setAttribute("aria-label", name);
  track.setAttribute("aria-valuemin", String(SHOWS[0]));
  track.setAttribute("aria-valuemax", String(SHOWS[SHOWS.length - 1]));
  track.title = off ? t("Background image is hidden") : more ? t("Increase contrast keeps the picture faint") : name;
  if (locked) track.setAttribute("aria-disabled", "true");
  else track.tabIndex = 0;
  const pct = el("span", "wall-show-pct");
  pct.setAttribute("aria-hidden", "true");
  const rail = el("span", "rail");
  rail.append(el("span", "fill"));
  track.append(pct, rail, el("span", "knob"));
  const last = SHOWS.length - 1;
  const cur = s.wallpaperShow || 16;
  let saved = SHOWS.reduce((best, v, i) => (Math.abs(v - cur) < Math.abs(SHOWS[best] - cur) ? i : best), 0), at = saved;
  const body = document.body.style;
  const show = (i) => {
    at = i;
    track.style.setProperty("--p", i / last);
    track.setAttribute("aria-valuenow", String(SHOWS[i]));
    track.setAttribute("aria-valuetext", SHOWS[i] + "%");
    pct.textContent = SHOWS[i] + "%";
  };
  const see = (i) => { show(i); body.setProperty("--wall-veil", `color-mix(in srgb,var(--bg) ${100 - SHOWS[i]}%,transparent)`); };
  let saving = Promise.resolve();
  const commit = () => {
    const i = at;
    if (i === saved) return body.removeProperty("--wall-veil");
    saved = i;
    saving = saving.then(async () => {
      prefs = await writingPrefs(api("appearance/wallpaper", { show: SHOWS[i] }));
      if (state) state.settings = prefs;
      await lookPaint();
    }).catch(statusErr).then(() => at === saved && body.removeProperty("--wall-veil"));
  };
  const stopAt = (x) => {
    const r = rail.getBoundingClientRect();
    return Math.round(Math.max(0, Math.min(1, (x - r.left) / r.width)) * last);
  };
  if (!locked) {
    track.onpointerdown = (e) => {
      track.setPointerCapture(e.pointerId);
      track.classList.toggle("pct-above", track.getBoundingClientRect().left < 52);
      track.classList.add("drag");
      see(stopAt(e.clientX));
    };
    track.onpointermove = (e) => { if (track.classList.contains("drag")) see(stopAt(e.clientX)); };
    track.onpointerup = track.onpointercancel = () => { if (!track.classList.contains("drag")) return; track.classList.remove("drag", "pct-above"); commit(); };
    track.onkeydown = (e) => {
      const to = { ArrowLeft: at - 1, ArrowDown: at - 1, ArrowRight: at + 1, ArrowUp: at + 1, Home: 0, End: last }[e.key];
      if (to === undefined) return;
      e.preventDefault();
      see(Math.max(0, Math.min(last, to)));
      commit();
    };
  }
  show(saved);
  return track;
}

function askWallpaperFolder(s) {
  const ed = el("div", "editor restore-ask wall-dir-ask");
  const head = el("div", "ehead");
  head.append(el("b", "", t("Background image folder")));
  ed.append(head);
  ed.append(el("p", "lib-confirm", t("Pick a folder on the computer or container running magpie. Each time magpie opens, a random PNG, JPEG, GIF or WebP image from it is used as the background.")));
  const inp = input(s.wallpaperDir || "", "/wallpapers");
  const err = el("p", "editor-error", "");
  ed.append(...field(t("Folder path"), inp), err);
  const bar = el("div", "bar");
  const go = el("button", "text primary", t("Save"));
  go.type = "button";
  const submit = async () => {
    const dir = inp.value.trim();
    if (!dir) {
      err.textContent = t("Enter a folder path");
      inp.focus();
      return;
    }
    go.disabled = true;
    go.classList.add("busy");
    err.textContent = "";
    try {
      prefs = await writingPrefs(api("appearance/wallpaper", { dir }));
      if (state) state.settings = prefs;
      closeConfirmAsk();
      applyPrefs(prefs);
      renderSettings();
    } catch (x) {
      go.disabled = false;
      go.classList.remove("busy");
      err.textContent = x.message;
    }
  };
  go.onclick = (e) => { e.stopPropagation(); submit(); };
  inp.onkeydown = (e) => {
    e.stopPropagation();
    if (e.key === "Enter") { e.preventDefault(); submit(); }
    else if (e.key === "Escape") cancelAsk();
  };
  const cancel = el("button", "text", t("Cancel"));
  cancel.type = "button";
  cancel.onclick = cancelAsk;
  bar.append(el("span", "grow"), cancel, go);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  inp.focus(NO_SCROLL);
  inp.select();
}

function drawWallpaper(s) {
  const box = $("#wallpaperPick");
  if (!box) return;
  const who = $("#wallpaperRow .who");
  if (who) {
    who.querySelector(".wall-dir")?.remove();
    if (s.wallpaperDir) {
      const sub = el("div", "sub wall-dir", s.wallpaperDir);
      sub.title = s.wallpaperDir;
      who.append(sub);
    }
  }
  const file = el("input");
  file.type = "file";
  file.accept = "image/png,image/jpeg,image/gif,image/webp";
  file.hidden = true;
  const send = async (body) => {
    try {
      prefs = await writingPrefs(api("appearance/wallpaper", body));
      if (state) state.settings = prefs;
      applyPrefs(prefs);
      renderSettings();
      return true;
    } catch (e) { statusErr(e); return false; }
  };
  file.onchange = async () => {
    const f = file.files[0];
    if (!f) return;
    if (f.size > 16 << 20) { statusErr(new Error(t("A background image is 16 MB at most"))); return; }
    // as base64 in JSON: the app's web view drops a File sent as the body
    const bytes = new Uint8Array(await f.arrayBuffer());
    let bin = "";
    for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
    send({ data: btoa(bin) });
  };
  const folder = el("button", "text", t("Choose folder"));
  folder.type = "button";
  folder.onclick = () => (window.bootPrefs?.web ? askWallpaperFolder(s) : send({ chooseFolder: true }));
  const choose = el("button", "text", t("Choose image"));
  choose.type = "button";
  choose.onclick = () => file.click();
  if (!s.wallpaper) { box.replaceChildren(folder, choose, file); return; }
  const off = !!s.wallpaperOff;
  const wrap = el("span", "wall-thumb-wrap" + (off ? " off" : ""));
  wrap.setAttribute("role", "button");
  wrap.tabIndex = 0;
  wrap.setAttribute("aria-pressed", String(off));
  const tip = t(off ? "Click to enable background image" : "Click to hide background image");
  wrap.title = tip;
  wrap.setAttribute("aria-label", tip);
  const thumb = el("img", "wall-thumb");
  thumb.alt = "";
  thumb.src = "api/appearance/wallpaper?v=" + s.wallpaper;
  thumb.onerror = () => wrap.remove(); // a stamp whose file is gone (another computer's settings)
  wrap.append(thumb);
  if (off) {
    const x = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    x.setAttribute("class", "wall-thumb-x");
    x.setAttribute("viewBox", "0 0 40 26");
    x.setAttribute("aria-hidden", "true");
    // Dark halo under vivid yellow diagonal X so muted state reads clearly on any image (chen B15)
    x.innerHTML = '<path class="halo" d="M3 3L37 23M37 3L3 23"/><path class="mark" d="M3 3L37 23M37 3L3 23"/>';
    wrap.append(x);
  }
  let toggling = false;
  const toggleOff = async () => {
    if (toggling) return;
    toggling = true;
    try {
      const nextOff = !off;
      if (await send({ off: nextOff })) {
        status(t(nextOff ? "Background image hidden" : "Background image enabled"), "ok", 5000);
      }
    } finally {
      toggling = false;
    }
  };
  wrap.onclick = toggleOff;
  wrap.onkeydown = (e) => {
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      toggleOff();
    }
  };
  const remove = el("button", "text", t("Remove"));
  remove.type = "button";
  remove.onclick = () => send({ remove: true });
  box.replaceChildren(wallShow(s), wrap, folder, choose, remove, file);
}
