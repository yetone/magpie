// magpie web on a phone (app.js phoneWeb): the pages are a tab bar at the
// window's foot, as an iPhone app's (app.css). Five fit; with more, the
// fifth is More, a menu of the rest, marked while one of them is open
// (geraldpppppp on X: Agents and the Library were past the edge of a
// strip that scrolled sideways, and nothing said it did). The pages the
// picks left out (usefor.js) are in More too, which is there for them
// alone when five fit. Imported by layoutNav the first time the page is a
// phone's.
const nav = $("#nav");
const more = el("button", "nav-more");
more.type = "button";
more.setAttribute("aria-haspopup", "menu");
more.setAttribute("aria-expanded", "false");
more.innerHTML = '<svg class="nav-ic" viewBox="0 0 20 20" width="16" height="16" aria-hidden="true"><g fill="currentColor"><circle cx="4.5" cy="10" r="1.5"/><circle cx="10" cy="10" r="1.5"/><circle cx="15.5" cy="10" r="1.5"/></g></svg>';
const word = el("span");
more.append(word);
let over = [];
// the pages left out by what the user does with magpie (usefor.js, which
// calls phoneMore as they change)
const left = () => phoneWeb() && self.useForLeft?.() || [];
self.phoneMore = fit;

function fit() {
  for (const b of nav.querySelectorAll(".tb-over")) b.classList.remove("tb-over");
  // what the bar has: the pages shown, gateway mode's, a plugin's and
  // the switched-off ones left out (app.js navHides, app.css)
  const pages = phoneWeb() ? [...nav.querySelectorAll(":scope > button[data-view]")].filter((b) => getComputedStyle(b).display !== "none") : [];
  const kept = left().length > 0;
  over = pages.length + kept > 5 ? pages.slice(4) : [];
  for (const b of over) b.classList.add("tb-over");
  if (!over.length && !kept) more.remove();
  else if (nav.lastElementChild !== more) nav.append(more);
  // "More" alone is the heatmap's 多; the tab's is its own word
  const said = t("More pages");
  word.textContent = said === "More pages" ? "More" : said;
  more.setAttribute("aria-label", said);
  const open = over.find((b) => b.classList.contains("on"));
  more.classList.toggle("on", !!open);
  if (open) more.setAttribute("aria-current", "page"); else more.removeAttribute("aria-current");
  more.classList.toggle("has-dot", over.some((b) => b.classList.contains("has-dot")));
  watch.takeRecords(); // its own changes aren't news
}
const watch = new MutationObserver(fit);
// a page shown or left out, the one open, a dot, a language's words
watch.observe(nav, { childList: true, attributes: true, subtree: true, attributeFilter: ["class", "hidden", "data-replaced"] });
matchMedia(PHONE_NAV).addEventListener?.("change", fit);

// More is the whole map, as the sidebar is: every page in the sidebar's
// groups, the bar's four too, and each page's own tabs under it, so the
// Library's Skills or Settings' Network is one tap from anywhere
// (gaubeebangeel on X). It scrolls when it is taller than the window.
import("./navicons.js").catch(() => {}); // the tabs' marks (navSubIc)
import("./phonetop.js").catch(() => {}); // the header's pills
const STRIPS = { agents: "#view-agents .ra-head > .lib-tabs", library: "#view-library .lib-tabs", usage: "#usageTab", plugins: "#view-plugins .lib-tabs", settings: "#setTabs" };
const subKey = (v) => (v === "settings" ? "set" : "seg");
// a page's tabs, [id, name, open]: its strip's as drawn, or, for a page not
// opened yet, the ones it would draw (its tabs hook); counts are left off
function subsOf(v) {
  const drawn = navSubItems(v); // app.js
  if (drawn.length) return drawn.map((b) => [b.dataset[subKey(v)] || "", b.textContent.trim().split(" · ")[0], b.classList.contains("on")]).filter(([id]) => id);
  const list = v === "plugins" ? window.pmTabs?.() : magpie.call(v, "tabs");
  return Array.isArray(list) ? list.map(([id, name]) => [id, name.split(" · ")[0], false]) : [];
}
// every row: a group's name, a page, a page's tab
function rows() {
  const out = [];
  let group = "";
  for (const n of nav.children) {
    if (n.matches(".nav-gl")) { group = n.textContent.trim(); continue; }
    if (!n.matches("button[data-view]") || n.hidden || n.dataset.replaced) continue;
    if (group) { out.push({ head: group }); group = ""; }
    const v = n.dataset.view;
    out.push({ v, name: (n.querySelector(":scope > span[data-t]") || n.querySelector(":scope > span") || n).textContent.trim(), ic: n.querySelector(".nav-ic") });
    for (const [id, name, on] of subsOf(v)) out.push({ v, sub: id, name, on });
  }
  const off = left();
  if (off.length) {
    out.push({ head: t("More features") });
    for (const v of off) {
      const b = nav.querySelector(`:scope > button[data-view="${v}"]`);
      out.push({ v, off: true, name: b.querySelector(":scope > span").textContent.trim(), ic: b.querySelector(".nav-ic") });
    }
    if (!gatewayMode) out.push({ v: "adjust", name: t("Change how I use magpie…") });
  }
  const prefs = $("#prefs");
  if (prefs && !prefs.hidden) {
    out.push({ head: "" });
    out.push({ v: "settings", name: t("Settings"), ic: prefs.querySelector("svg") });
    for (const [id, name, on] of subsOf("settings")) out.push({ v: "settings", sub: id, name, on });
  }
  return out;
}
// a tab of a page shown a moment ago is drawn once the page is (a plugin
// page's strip, as finder.js drawn waits for it)
async function toSub(v, id) {
  const sel = `${STRIPS[v]} > button[data-${subKey(v)}="${CSS.escape(id)}"]`;
  for (let i = 0; i < 60 && view === v; i++) {
    const b = document.querySelector(sel);
    if (b && !b.hidden) { if (!b.classList.contains("on")) b.click(); return; }
    await new Promise((r) => setTimeout(r, 50));
  }
}
function go(v, sub) {
  if (view !== v) (v === "settings" ? openSettings() : nav.querySelector(`:scope > button[data-view="${CSS.escape(v)}"]`)?.click());
  if (sub) toSub(v, sub);
}
more.onclick = () => {
  if (more.classList.contains("open")) return closeProtoMenu();
  const all = rows(), items = all.filter((r) => r.head === undefined);
  const key = (r) => r.v + (r.sub ? ":" + r.sub : "");
  // where the reader is: the open page's open tab, or the page
  const cur = items.find((r) => r.v === view && r.on) || items.find((r) => r.v === view && !r.sub);
  openProtoMenu(more, items.map((r) => ({ v: key(r), name: r.name, literalName: true })), "",
    (k) => { const r = items.find((x) => key(x) === k); if (r) r.v === "adjust" ? window.useForSheet() : r.off ? self.useForBring(r.v) : go(r.v, r.sub); }, "More pages", "nav-more-menu", "right");
  const box = document.querySelector(".nav-more-menu");
  if (!box) return;
  // A scroll behind the fixed bar cannot move More. Keep the menu
  // under the finger until the touch ends or is cancelled.
  const touch = (e) => { box.touching = Array.from(e.touches).some((t) => box.contains(t.target)); };
  for (const type of ["touchstart", "touchend", "touchcancel"]) box.addEventListener(type, touch, { capture: true, passive: true });
  const els = [...box.querySelectorAll(".pm-item")];
  let i = 0;
  for (const r of all) {
    if (r.head !== undefined) {
      const h = el("div", r.head ? "nm-head" : "nm-gap", r.head);
      h.setAttribute("aria-hidden", "true");
      els[i]?.before(h);
      continue;
    }
    const item = els[i++];
    if (!item) break;
    item.dataset.v = key(r);
    const words = item.querySelector(".pm-words");
    if (r.off) words.querySelector(".pm-name").classList.add("page-name");
    if (r.sub) {
      item.classList.add("nm-sub");
      const ic = window.navSubIc?.(r.v, { dataset: { [subKey(r.v)]: r.sub } });
      words.before(ic || el("i", "nav-s-ic"));
    } else if (r.ic) {
      const ic = r.ic.cloneNode(true);
      ic.classList.add("nav-ic");
      ic.removeAttribute("width"); ic.removeAttribute("height");
      words.before(ic);
    }
    if (r === cur) { item.classList.add("cur"); item.setAttribute("aria-current", "page"); }
  }
  // placed again at its full height, and the reader's place in sight
  box.placed?.();
  const at = els[items.indexOf(cur)];
  if (at) {
    at.focus({ preventScroll: true });
    if (at.offsetTop + at.offsetHeight > box.clientHeight) box.scrollTop = at.offsetTop - (box.clientHeight - at.offsetHeight) / 2;
  }
};
fit();

// A page's own tabs, past the five an iPhone's segmented control holds, are
// one menu at the page's top on a phone, "Instructions ⌄", as Usage's days
// are (plugins/usage/page.js): the Library's dozen and Settings' eight
// wrapped into a second bar of two or three lines over the tab bar at the
// foot (gandli on X: 同时存在底部和顶部二级导航). The strip stays, hidden
// (app.css .sub-as-menu), and a pick clicks its tab, so every tab keeps its
// one handler; Usage's four and Plugins' three stay as they are.
const SUB_STRIPS = [["#view-library .lib-tabs", "Library"], ["#setTabs", "Settings"]];
const subTabs = (strip) => [...strip.querySelectorAll(":scope > button")].filter((b) => !b.hidden);
function subMenus() {
  const phone = phoneWeb() && !document.body.classList.contains("panel");
  for (const [q, name] of SUB_STRIPS) {
    const strip = document.querySelector(q);
    if (!strip) continue;
    const tabs = subTabs(strip), menu = phone && tabs.length > 5;
    let b = strip.previousElementSibling?.classList.contains("sub-menu") ? strip.previousElementSibling : null;
    if (strip.classList.contains("sub-as-menu") !== menu) strip.classList.toggle("sub-as-menu", menu);
    if (!menu) { b?.remove(); continue; }
    if (!b) {
      b = el("button", "sub-menu");
      b.type = "button";
      b.setAttribute("aria-haspopup", "menu");
      b.onclick = (e) => {
        e.stopPropagation();
        if (b.classList.contains("open")) return closeProtoMenu();
        const all = subTabs(strip);
        const on = all.findIndex((x) => x.classList.contains("on"));
        openProtoMenu(b, all.map((x, i) => ({ v: String(i), name: x.textContent.trim(), literalName: true, note: "" })), String(on), (v) => all[+v]?.click(), name, "sub-menu-pop");
      };
      strip.before(b);
    }
    const on = tabs.find((x) => x.classList.contains("on")) || tabs[0];
    const said = on.textContent.trim();
    if (b.firstChild?.textContent !== said) b.replaceChildren(el("span", "", said), svg(CHEV, 11, 1.8));
    const label = t(name) + ": " + said;
    if (b.getAttribute("aria-label") !== label) b.setAttribute("aria-label", label);
  }
  subWatch.takeRecords(); // its own changes aren't news
}
const subWatch = new MutationObserver(subMenus);
// the Library draws its head again with each render; Settings' tabs come
// and go with plugins and features, and either's words with a language.
// The Library's page is a plugin's, added to the window when it loads.
const subSeen = new WeakSet();
function subPages() {
  for (const page of document.querySelectorAll(":is(#view-library, #view-settings)")) {
    if (subSeen.has(page)) continue;
    subSeen.add(page);
    subWatch.observe(page, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ["class", "hidden"] });
  }
  subMenus();
}
const pageWatch = new MutationObserver(() => {
  const lib = document.querySelector("#view-library");
  if (!lib) return;
  pageWatch.disconnect();
  subPages();
});
if (!document.querySelector("#view-library")) pageWatch.observe(document.body, { childList: true });
matchMedia(PHONE_NAV).addEventListener?.("change", subMenus);
subPages();
