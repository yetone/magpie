// A plugin magpie carries itself that isn't there until the user installs
// it (Optional in pluginrt's Manifest: Skydive). On the Plugins page it is
// what any plugin is: a card in Discover to install, a sheet that says what
// it does, and a row in Installed to open or remove. There is nothing to
// download, npm knows nothing of it, and its switch is plugins.yml's
// (POST plugins/builtin, on is installed), so it has none of the other
// cards' versions, counts and checks.
//
// plugins.js imports this when its page is first drawn and hands it what it
// draws with (use). list gives the listings, one per Optional built-in this
// window has a page for: the button in the sidebar says so, as Skydive's is
// only in the Mac app's window.

let kit = null, sheet = null;
let of = null, words = "", cards = [];
const working = new Map(); // id → "add" or "remove"

const navOf = (f) => document.querySelector(`#nav [data-view="${f.page || f.opens}"]`);

// its page's icon in the sidebar
function logo(l, big) {
  const box = kit.logo("", big, "pg"), was = box.querySelector("svg"), icon = navOf(l.builtin)?.querySelector("svg")?.cloneNode(true);
  if (was && icon) {
    icon.removeAttribute("class"); // .nav-ic isn't drawn in a narrow window
    for (const k of ["width", "height"]) icon.setAttribute(k, was.getAttribute(k));
    was.replaceWith(icon);
  }
  return box;
}

// the listing and, installed, its entry stay the same objects until the
// built-ins are read again: Installed keeps its filters by them
function list(builtins) {
  const now = document.documentElement.lang || "en";
  if (builtins === of && now === words) return cards;
  of = builtins;
  words = now;
  cards = (Array.isArray(builtins) ? builtins : []).filter((f) => f.optional && navOf(f)).map((f) => {
    const l = { package: "magpie:" + f.id, builtin: f, name: t(f.name), kind: "page", community: true, tip: "Adds a page of its own to the sidebar", summary: { [now.slice(0, 2)]: t(f.sub) } };
    if (f.on) l.entry = { spec: l.package, builtin: l, ownName: l.name, page: true, providers: [] };
    return l;
  });
  return cards;
}

async function turn(l, on) {
  const f = l.builtin;
  if (working.has(f.id)) return;
  working.set(f.id, on ? "add" : "remove");
  redraw();
  try {
    const next = await api("plugins/builtin", { id: f.id, on });
    if (state.settings) state.settings.builtins = next;
    if (prefs) prefs.builtins = next;
    kit.builtins(next);
    applyFeatures(next);
    status(on ? t("{name} is installed", { name: l.name }) : t("{name} removed", { name: l.name }), "ok");
  } catch (err) {
    status(t(err.message), "err");
  }
  working.delete(f.id);
  redraw();
}
function redraw() {
  kit.draw();
  sheet?.();
}

// to its page, as a click in the sidebar goes there
function open(l) {
  const nav = navOf(l.builtin);
  if (!nav || nav.hidden) return;
  if (sheet) closeConfirmAsk();
  jumpFrom(nav.dataset.view);
  nav.click();
}
const openButton = (l, b = el("button", "pm-act")) => {
  b.textContent = t("Open");
  b.onclick = (ev) => { ev.stopPropagation(); open(l); };
  return b;
};

// a card's one button, and its sheet's: Install, then Open
function action(b, l) {
  if (working.has(l.builtin.id)) {
    b.classList.add("busy");
    b.append(el("span", "spin"), el("span", "", t(l.entry ? "Removing…" : "Installing…")));
    b.disabled = true;
    return b;
  }
  if (l.entry) return openButton(l, b);
  b.classList.add("get");
  b.append(kit.dlGlyph(), t("Install"));
  b.onclick = (ev) => { ev.stopPropagation(); turn(l, true); };
  return b;
}

// its row in Installed
function row(e) {
  const l = e.builtin, f = l.builtin, off = working.has(f.id);
  const r = el("div", "row pm-row"), who = el("div", "who"), nm = el("div", "name"), val = el("div", "val");
  r.dataset.spec = e.spec;
  nm.append(el("span", "", l.name), kit.kindChip("pg", "", l.tip));
  who.append(nm, el("div", "sub", t(f.sub)));
  const go = openButton(l, el("button", "text"));
  const rm = el("button", "text quiet", off ? t("Removing…") : t("Remove"));
  go.disabled = rm.disabled = off;
  rm.onclick = async () => {
    if (await confirmRemoval(l.name, t("It leaves the sidebar and is switched off. Its settings are kept for when you install it again."))) turn(l, false);
  };
  val.append(go, rm);
  r.append(logo(l), who, val);
  r.onclick = (ev) => { if (!ev.target.closest("button")) detail(l); };
  return r;
}

// what it does, before it is installed
function detail(l) {
  const ed = el("div", "editor pm-detail pm-own"), hd = el("div", "ehead pm-dhead"), who = el("div", "pm-who"), nm = el("div", "pm-name");
  nm.append(el("b", "", l.name));
  who.append(nm, kit.byline(l));
  const act = el("div", "pm-dact");
  // the listing as it is now: a new object once it is installed
  const say = () => act.replaceChildren(kit.actionFor(l.package, l.name, cards.find((x) => x.package === l.package) || l));
  say();
  hd.append(logo(l, true), who, el("span", "grow"), act);
  const main = el("div", "pm-dbody");
  main.append(el("p", "pm-dsum", t(l.builtin.sub)));
  if (l.builtin.about) main.append(el("p", "pm-note", t(l.builtin.about)));
  const bar = el("div", "bar"), close = el("button", "text", t("Close"));
  close.onclick = () => closeConfirmAsk();
  bar.append(el("span", "grow"), close);
  ed.append(hd, main, bar);
  sheet = () => { if (ed.isConnected) say(); else sheet = null; };
  confirmAsk = ed;
  openModal(ed);
}

window.pmOwn = { use(k) { kit = k; }, list, logo, action, row, detail };
