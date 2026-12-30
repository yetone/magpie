// The lines that explain a setting, shown on asking (the owner, 11-02:
// "让整个设计页面看起来很简洁，很有呼吸感"; yujezhang on X, 11-10: "界面只
// 保留完成操作必需的信息"). app.css keeps a row's lines that explain it out
// of sight (--hint: 1 on each); the pointer resting on the row, or a key
// reaching it, shows them here in a card under the row's name, over the
// page, so no row moves. The rows: Settings', a provider editor's fields
// and the Settings rows it holds, and any .hint-row (Routing groups'
// settings). A picker whose options each say what they do (segsSay in
// app.js) has the card say the option pointed at or focused, in place of
// the row's line, which says the picked one's (coldin04 on X). The card
// takes no pointer: a click goes to what is under it.
// It goes when the pointer or focus leaves the row, the page scrolls, a key
// is pressed, the row is drawn again or another tip shows (ownTip). Imported
// by app.js at start.
const ROWS = "#view-settings .row.pref, .editor.roomy .row.pref, .editor.roomy .fld, .hint-row";
const LINES = ":scope > .who > .sub, :scope > .hint, :scope > .txt > .expl";
const card = el("div", "set-hint");
card.setAttribute("aria-hidden", "true"); // a screen reader reads the lines in the row
document.body.append(card);
let row = null, wait = 0, px = -1; // px: the pointer's x, -1 when focus brought the card
// pt: what the pointer is on, for the line of a tall row (lineOf)
let pt = null, py = -1;
// over: a picker's option the pointer is on, whose own words (segsSay)
// the card says in place of its line's, the picked one's (coldin04 on X);
// x0: where the card starts, kept as the pointer moves along the options
let over = null, x0 = -1;

// a line holding a link or a control is one to use, so it stays in sight
const ACTS = ".row.pref > .who > .sub, .fld > .hint.expl";
const act = (s) => s.classList.toggle("acts", !!s.querySelector("a, button, input, select, code, .searcher-failed"));
// before the page is painted again: no frame shows such a line hidden
// (Settings and the editor's dialog; Routing groups' lines hold none, and
// its page is drawn again as each request plays). Asked of the lines that
// came and of the one something came into or left, not of the page's 164
// at each letter of a search; the page drawn again whole changes more
// places than it has lines, and is asked for them all at once
const acts = (recs, root) => {
  if (recs.length > 60) return root.querySelectorAll(ACTS).forEach(act);
  const lines = new Set();
  for (const { target, addedNodes } of recs) {
    const at = target.closest(ACTS);
    if (at) { lines.add(at); continue; }
    for (const n of addedNodes) {
      if (n.nodeType !== 1 || !n.isConnected) continue;
      if (n.matches(ACTS)) lines.add(n);
      for (const s of n.querySelectorAll(ACTS)) lines.add(s);
    }
  }
  lines.forEach(act);
};
for (const root of [document.getElementById("view-settings"), document.getElementById("modal")]) {
  if (!root) continue;
  new MutationObserver((recs) => acts(recs, root)).observe(root, { childList: true, subtree: true });
  root.querySelectorAll(ACTS).forEach(act);
}

const hints = (r) => [...r.querySelectorAll(LINES)]
  .filter((s) => !s.hidden && getComputedStyle(s).getPropertyValue("--hint").trim() === "1" && s.textContent.trim());

// One tip at a time (chen on Discord: an account's meter showed its reset
// in the browser's tooltip while the Accounts field's card stayed up, one
// over the other). The pointer on something with a tooltip of its own, a
// title (the browser's) or data-own-tip (one the app draws), has the card
// go and stay away until the pointer is off it; one of the app's tips
// (role="tooltip") coming up takes the card away too, and while one is up
// the card doesn't show. A title on a box holding things of its own, an
// account's line ("Drag to reorder"), is the box's: there the card shows,
// says it as its last line, and the title is held off (held) while the
// pointer is in the box, so the browser's tooltip doesn't come up beside
// the card (the owner, 12-05, wants the card at an account's line).
const CTRL = "button, [role=button], a[href], input, select, textarea";
const holds = (t) => !t.matches(CTRL) && !!t.querySelector(CTRL);
const titled = (n) => n instanceof Element ? n.closest("[title], [data-held-title]") : null;
const ownTip = (n) => {
  if (!(n instanceof Element)) return false;
  if (n.closest("[data-own-tip]")) return true;
  const t = titled(n);
  return !!t?.getAttribute("title") && !holds(t);
};
let held = null;
function hold(t) {
  if (t === held) return;
  if (held) {
    if (held.dataset.heldTitle) held.title = held.dataset.heldTitle;
    delete held.dataset.heldTitle;
  }
  held = t;
  if (t) { t.dataset.heldTitle = t.title; t.removeAttribute("title"); }
}
const tipUp = () => [...document.querySelectorAll("body > [role=tooltip]")].some((x) => {
  const s = getComputedStyle(x);
  return !x.hidden && s.display !== "none" && s.visibility !== "hidden" && +s.opacity > 0;
});
// Text cut short in a row the card explains gets no title of its whole
// text (app.js, #721): the card says it, over the row's lines, so one tip
// says both. cutOf: that text, the pointer on it; "" when it fits.
const cutOf = (n, r) => {
  for (let i = 0; n instanceof Element && i < 4 && rowOf(n) === r; i++, n = n.parentElement)
    if (getComputedStyle(n).textOverflow === "ellipsis") return n.scrollWidth > n.clientWidth ? n.textContent.replace(/\s+/g, " ").trim() : "";
  return "";
};
// Text cut short says its whole self on hover (#721), measured then; a
// title the app wrote itself is never touched (data-full-tip). Where the
// app draws a tip of its own (data-own-tip: the context map's tiles say
// their whole names in theirs) a title would show one over it, and a row
// the card explains says the whole text in its card (cutOf). Cut short in
// a model's chip, whose title is its id, it says both, that title alone
// where it has the text already; any other row's title stays out of it.
// Here, not in app.js, to keep the core's code in its budget.
document.addEventListener("mouseover", (e) => {
  let n = e.target instanceof Element && !e.target.closest("[data-own-tip]") ? e.target : null;
  for (let i = 0; n && i < 4 && getComputedStyle(n).textOverflow !== "ellipsis"; i++) n = n.parentElement;
  if (!n || getComputedStyle(n).textOverflow !== "ellipsis") return;
  const ours = n.hasAttribute("title") && n.getAttribute("title") === n.dataset.fullTip;
  if (n.hasAttribute("title") && !ours) return;
  const text = n.textContent.replace(/\s+/g, " ").trim(), r = rowOf(n);
  const more = n.parentElement?.closest(".mchip")?.title || "";
  const full = !more ? text : more.includes(text) ? "" : text + "\n" + more;
  if (n.scrollWidth > n.clientWidth && full && (more || !(r && hints(r).length))) {
    n.title = full;
    n.dataset.fullTip = full;
  } else if (ours) {
    n.removeAttribute("title");
    n.removeAttribute("data-full-tip");
  }
}, { passive: true });
new MutationObserver((ms) => ms.some((m) => [...m.addedNodes].some((n) => n.getAttribute?.("role") === "tooltip")) && hide())
  .observe(document.body, { childList: true });
function hide() {
  clearTimeout(wait);
  row = null;
  card.classList.remove("on");
  card.hidden = true;
}
// lineOf: the box the card goes under. A row a few lines tall is one
// thing, and the card goes under it; a taller one (an editor's Accounts,
// its accounts, sign-in links and switches in one field) put it under
// its last line, half a window from what the pointer was on (the owner,
// 12-05: "为什么它在这么远的地方突然出现"). There the card goes under the
// line pointed at or focused: the biggest box around it still a line or
// two high, the field's name when that is what's pointed at; on a gap
// in it, the pointer's own height (y).
const TALL = 96, LINE = 72;
function lineOf(r, n, y) {
  const box = r.getBoundingClientRect();
  if (box.height <= TALL || !(n instanceof Element) || !n.isConnected) return box;
  if (!r.contains(n)) return n.getBoundingClientRect(); // the field's name, beside it
  // an option of a picker: the whole picker, however many lines it wraps
  // to, so the card covers none of the options the pointer moves along
  // (LShayc1owN on X: under the line pointed at, a picker of three or
  // more lines had the card over the rest of it)
  const segs = n.closest(".segs");
  if (segs && r.contains(segs)) return segs.getBoundingClientRect();
  let a = n;
  if (a === r || a.getBoundingClientRect().height > LINE) return y >= 0 ? { top: y - 10, bottom: y + 14 } : a.getBoundingClientRect();
  while (a.parentElement && a.parentElement !== r && a.parentElement.getBoundingClientRect().height <= LINE) a = a.parentElement;
  return a.getBoundingClientRect();
}
function show(r, ptr, again) {
  if (ptr && ownTip(pt) || tipUp()) return hide();
  const subs = r.isConnected && !r.closest("[hidden]") ? hints(r) : [];
  if (!subs.length) return hide();
  // an option's own words (segsSay) in place of the row's line, the
  // picked one's; one with none leaves the line out
  const o = ptr ? over : document.activeElement?.closest?.(".opt[data-say]");
  const says = subs.map((s, i) => !i && o && r.contains(o) ? o.dataset.say : s.textContent.trim()).filter(Boolean);
  if (!says.length) return hide();
  const whole = ptr && pt ? cutOf(pt, r) : "";
  const box0 = held?.isConnected && r.contains(held) ? held.dataset.heldTitle : "";
  card.replaceChildren(...(whole ? [el("p", "whole", whole)] : []), ...says.map((s) => el("p", "", s)), ...(box0 ? [el("p", "", box0)] : []));
  card.hidden = false;
  card.style.maxWidth = "";
  // a .who the editor lays out as display: contents has no box of its own: its name's stands for it
  const lead = r.querySelector(":scope > .who, :scope > .txt") || r;
  const at = getComputedStyle(lead).display === "contents" ? lead.querySelector(".name") || r : lead;
  const who = at.getBoundingClientRect();
  let box = lineOf(r, ptr ? pt : document.activeElement, ptr ? py : -1);
  // the room under the row and over it, inside the window and never
  // under the window's own chrome (popTop)
  const head = popTop(8);
  let under = innerHeight - 8 - (box.bottom + 4), above = box.top - 4 - head;
  let w = card.offsetWidth, h = card.offsetHeight;
  // fitting neither, the card takes the window's width, so its words
  // take fewer lines (LShayc1owN on X: Use before expiry's, in Chinese,
  // in a short window, was put over the options it was about); still
  // fitting neither beside a whole picker, it goes beside the option
  // pointed at, over the picker's other lines but never that option's
  if (h > under && h > above) {
    card.style.maxWidth = Math.max(0, Math.min(640, innerWidth - 32)) + "px";
    w = card.offsetWidth;
    h = card.offsetHeight;
    const ob = o && r.contains(o) && o.getBoundingClientRect();
    if (h > under && h > above && ob && ob.top >= box.top && ob.bottom <= box.bottom) {
      box = ob;
      under = innerHeight - 8 - (box.bottom + 4);
      above = box.top - 4 - head;
    }
  }
  // the card's text, not its edge, lines up with the name
  const pad = at === r ? 0 : parseFloat(getComputedStyle(card).paddingLeft) || 0;
  // asked by the pointer, it starts there
  if (!again) x0 = ptr && px >= 0 ? px : -1;
  const left = Math.max(16, Math.min(x0 >= 0 ? x0 - 12 : who.left - pad, innerWidth - 16 - w));
  // under the row, or over it where the window ends first; a window too
  // short for it on either side has it on the side with more room, held
  // inside the window: its words whole, over the row rather than cut
  const below = h <= under || h > above && under >= above;
  const top = Math.max(head, below ? Math.min(box.bottom + 4, innerHeight - 8 - h) : box.top - 4 - h);
  card.style.left = left + "px";
  card.style.top = top + "px";
  card.style.transformOrigin = (top < box.top ? "bottom " : "top ") + Math.round(Math.min(Math.max((x0 >= 0 ? x0 : who.left) - left, 0), w)) + "px";
  requestAnimationFrame(() => row === r && card.classList.add("on"));
}
function point(r, now) {
  if (r === row) return;
  hide();
  if (!r) return;
  row = r;
  // a pointer passing over rows on its way shows nothing; resting does
  wait = setTimeout(() => show(r, !now), now ? 0 : 450);
}
// rowOf: the row a node is in; an editor field's name, beside it in the
// grid, is the field's too
function rowOf(n) {
  if (!(n instanceof Element)) return null;
  const l = n.closest(".editor.roomy label");
  if (l?.nextElementSibling?.matches(".fld")) return l.nextElementSibling;
  return n.closest(ROWS);
}
document.addEventListener("pointermove", (e) => { px = e.clientX; py = e.clientY; }, { passive: true });
document.addEventListener("pointerover", (e) => {
  if (e.pointerType === "touch") return;
  const line = row && !card.hidden && lineOf(row, pt, py), was0 = pt;
  px = e.clientX;
  py = e.clientY;
  pt = e.target;
  // between two options, on their picker's own edge, the last one holds
  const was = over, r = rowOf(e.target), o = e.target.closest?.(".opt[data-say]");
  if (o || !e.target.closest?.(".segs")) over = o || null;
  // a box's title in the row is held off while the card can show
  const t = r ? titled(e.target) : null;
  hold(t && r.contains(t) && t.title && holds(t) ? t : t === held ? t : null);
  // its own tooltip comes up there: the card gives way
  if (r && ownTip(e.target)) return hide();
  // the card up already says the option now pointed at
  if (r && r === row && over !== was && !card.hidden) show(r, true, true);
  // along a tall row to another line: the card follows, under it
  else if (r && r === row && line && was0 !== pt && lineOf(r, pt, py).top !== line.top) show(r, true);
  else point(r);
});
// the pointer gone from the window
document.addEventListener("pointerout", (e) => { if (!e.relatedTarget) { hide(); hold(null); } });
document.addEventListener("pointerdown", () => hide(), true);
document.addEventListener("focusin", (e) => {
  let key = true;
  try { key = e.target.matches(":focus-visible"); } catch {} // Safari before 15.4
  if (!key) return;
  px = -1;
  // along a picker's options by key, the card says each one's words
  const r = rowOf(e.target);
  if (r && r === row && !card.hidden) show(r, false, true);
  else point(r, true);
});
document.addEventListener("focusout", (e) => {
  if (!rowOf(e.relatedTarget) || rowOf(e.relatedTarget) !== row) hide();
});
// a scroll takes the pointer's card away; focus's follows its row, which
// a key moving focus scrolls into sight
document.addEventListener("scroll", () => row?.contains(document.activeElement) ? show(row) : hide(), { passive: true, capture: true });
addEventListener("keydown", (e) => !/^(Tab|Shift|Alt|Meta|Control)$/.test(e.key) && hide(), true);
addEventListener("resize", hide);
hide();
// the Automatic updates row's lines on why an update can be trusted
import("./updatetrust.js").catch(() => {});
// the pointer already on a row, or focus, as the import came
{
  const on = [...document.querySelectorAll(ROWS)].findLast?.((r) => r.matches(":hover")) || rowOf(document.activeElement);
  if (on) point(on);
}
