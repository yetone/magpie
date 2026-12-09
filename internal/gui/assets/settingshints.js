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
// is pressed or the row is drawn again. Imported by app.js at start.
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
const acts = (root) => {
  for (const s of root.querySelectorAll(".row.pref > .who > .sub, .fld > .hint.expl")) s.classList.toggle("acts", !!s.querySelector("a, button, input, select, code, .searcher-failed"));
};
// before the page is painted again: no frame shows such a line hidden
// (Settings and the editor's dialog; Routing groups' lines hold none, and
// its page is drawn again as each request plays)
for (const root of [document.getElementById("view-settings"), document.getElementById("modal")]) {
  if (!root) continue;
  new MutationObserver(() => acts(root)).observe(root, { childList: true, subtree: true });
  acts(root);
}

const hints = (r) => [...r.querySelectorAll(LINES)]
  .filter((s) => !s.hidden && getComputedStyle(s).getPropertyValue("--hint").trim() === "1" && s.textContent.trim());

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
  let a = n;
  if (a === r || a.getBoundingClientRect().height > LINE) return y >= 0 ? { top: y - 10, bottom: y + 14 } : a.getBoundingClientRect();
  while (a.parentElement && a.parentElement !== r && a.parentElement.getBoundingClientRect().height <= LINE) a = a.parentElement;
  return a.getBoundingClientRect();
}
function show(r, ptr, again) {
  const subs = r.isConnected && !r.closest("[hidden]") ? hints(r) : [];
  if (!subs.length) return hide();
  // an option's own words (segsSay) in place of the row's line, the
  // picked one's; one with none leaves the line out
  const o = ptr ? over : document.activeElement?.closest?.(".opt[data-say]");
  const says = subs.map((s, i) => !i && o && r.contains(o) ? o.dataset.say : s.textContent.trim()).filter(Boolean);
  if (!says.length) return hide();
  card.replaceChildren(...says.map((s) => el("p", "", s)));
  card.hidden = false;
  // a .who the editor lays out as display: contents has no box of its own: its name's stands for it
  const lead = r.querySelector(":scope > .who, :scope > .txt") || r;
  const at = getComputedStyle(lead).display === "contents" ? lead.querySelector(".name") || r : lead;
  const who = at.getBoundingClientRect(), box = lineOf(r, ptr ? pt : document.activeElement, ptr ? py : -1);
  const w = card.offsetWidth, h = card.offsetHeight;
  // the card's text, not its edge, lines up with the name
  const pad = at === r ? 0 : parseFloat(getComputedStyle(card).paddingLeft) || 0;
  // asked by the pointer, it starts there
  if (!again) x0 = ptr && px >= 0 ? px : -1;
  const left = Math.max(16, Math.min(x0 >= 0 ? x0 - 12 : who.left - pad, innerWidth - 16 - w));
  // under the row, or over it where the window ends first, never under the
  // window's own chrome (popTop)
  const top = box.bottom + 4 + h <= innerHeight - 8 ? box.bottom + 4 : Math.max(popTop(8), box.top - 4 - h);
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
  // the card up already says the option now pointed at
  if (r && r === row && over !== was && !card.hidden) show(r, true, true);
  // along a tall row to another line: the card follows, under it
  else if (r && r === row && line && was0 !== pt && lineOf(r, pt, py).top !== line.top) show(r, true);
  else point(r);
});
// the pointer gone from the window
document.addEventListener("pointerout", (e) => !e.relatedTarget && hide());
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
