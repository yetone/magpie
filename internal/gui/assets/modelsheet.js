// Model settings in a sheet of its own over the provider editor (jwaitq on
// Discord: 这个模型设置的内嵌式列表UI感觉不好用…可以改成弹窗的吗). The
// editor's Model settings button opens it with every model it serves, a
// model chip's right-click (Model settings…) with that model alone and no
// search (sheetOpen). It is the list drawNames draws,
// left where it was in the editor (its .editor rules and lookups hold)
// and laid over the window, the rest of the editor inert till it closes:
// its fields stage into the editor's draft as they did, closing it keeps
// what they staged, and the editor's Save saves it. Escape, Done and a
// click beside it close the sheet alone, never the editor. app.js imports
// this as either opens it; it weighs nothing on the core.
import "./modelfind.js";

const EASE = "cubic-bezier(.23, 1, .32, 1)";
// focus: the one model a right-click opened it on; back: what had the
// focus, given it again once it closes; stilled: the editor's parts it made
// inert; held: the card's top, from the sheet's, once the reader has
// pressed or typed in it (the jwaitq report: a top kept from the start left
// a short card high in the window)
let focus = null, back = null, entering = false, stilled = [], held = null;
const sheet = () => document.querySelector("#modal .msheet");

// The focus goes to the search, or to the card itself: a field holding it
// as the sheet opens reads as one being edited
window.sheetOpen = (trigger, redraw, pid, id) => {
  back = trigger;
  focus = id ? { pid, id } : null;
  entering = !sheet();
  if (entering) held = null;
  naming = pid;
  redraw();
  const s = sheet();
  (!id && s?.querySelector(".mfind") || s?.querySelector(".mnames"))?.focus(NO_SCROLL);
};

// Centred (app.css) till the reader presses or types in it, then held at
// that top, as the editor under it is (holdModal): what it shows changing
// grows or shrinks it below, never moving what was pressed; held, it is
// cut at the window's foot and scrolls. A resized window centres it again
function place(s) {
  const names = s.firstElementChild;
  s.classList.toggle("held", held != null);
  names.style.marginTop = held == null ? "" : held + "px";
  names.style.maxHeight = held == null ? "" : `calc(100% - ${held}px)`;
}
function hold() {
  const s = sheet();
  if (!s || held != null || s.closing) return;
  // centred, its top can fall between pixels, which offsetTop rounds; its
  // box, unless it is still rising in (transformed), keeps the fraction
  const names = s.firstElementChild;
  const top = names.getAnimations().length ? names.offsetTop : names.getBoundingClientRect().top - s.getBoundingClientRect().top;
  held = Math.max(0, top - parseFloat(getComputedStyle(s).paddingTop));
  place(s);
}
addEventListener("resize", () => {
  const s = sheet();
  if (!s || held == null) return;
  held = null;
  place(s);
});

// the editor round it inert, so a click, Tab or a screen reader stays in
// the sheet; done again at each redraw, the editor's own too, which draws
// it before the dialog holds it
function still(s) {
  for (const x of stilled) x.inert = false;
  stilled = [];
  const d = $("#modal").firstElementChild;
  for (let x = s; x.parentElement && x !== d; x = x.parentElement) {
    for (const y of x.parentElement.children) if (y !== x && !y.inert) { y.inert = true; stilled.push(y); }
  }
}

// called by each drawNames while it is open: names into its sheet, its
// title and Done at its top; the ids to draw, or the right-clicked one
// alone, which the editor's list may not serve
window.modelSheet = (names, pid, ids, redraw) => {
  let s = names.parentElement;
  if (!s?.classList.contains("msheet")) {
    s = el("div", "msheet");
    names.replaceWith(s);
    s.append(names);
    const beside = backdropClick(s);
    s.onclick = (e) => { if (beside(e)) close(); };
    names.addEventListener("pointerdown", hold, true);
    names.addEventListener("keydown", hold, true);
  }
  s.redraw = redraw;
  place(s);
  still(s);
  names.setAttribute("role", "dialog");
  names.setAttribute("aria-modal", "true");
  names.setAttribute("aria-labelledby", "msheetTitle");
  names.tabIndex = -1;
  const head = el("div", "mnhead");
  const title = el("b", "", t("Model settings"));
  title.id = "msheetTitle";
  const done = el("button", "text action", t("Done"));
  done.type = "button";
  done.onclick = (e) => { e.stopPropagation(); close(); };
  head.append(title, done);
  names.append(head);
  if (entering) {
    entering = false;
    s.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 200, easing: EASE });
    if (!calm()) names.animate([{ transform: "translateY(8px) scale(.96)" }, { transform: "none" }], { duration: 240, easing: EASE });
  }
  return [head, focus?.pid === pid ? [focus.id] : ids];
};

// at the end of each drawNames: the search, for a long list; a
// right-clicked model is shown alone, with none (one holding its id read
// as a field to clear)
window.sheetFind = (names, head, ids) => {
  if (ids.length <= 5 || focus?.pid === names.dataset.provider) return;
  // the editor drawn again draws it before the dialog holds it, and the
  // search is put in once it does
  if (!head.isConnected) return void queueMicrotask(() => head.isConnected && sheetFind(names, head, ids));
  modelFind(names, head);
};

function close() {
  const s = sheet();
  if (!s || s.closing) return;
  s.closing = true;
  // a field being typed in is staged as leaving it stages it
  if (s.contains(document.activeElement)) document.activeElement.blur();
  const names = s.firstElementChild;
  const out = [s.animate([{ opacity: 0 }], { duration: 150, easing: EASE, fill: "forwards" })];
  if (!calm()) out.push(names.animate([{ transform: "scale(.97)" }], { duration: 150, easing: EASE, fill: "forwards" }));
  const end = () => {
    for (const x of stilled) x.inert = false;
    stilled = [];
    focus = held = null;
    naming = null;
    s.replaceWith(names);
    names.style.marginTop = names.style.maxHeight = "";
    for (const a of names.getAnimations()) a.cancel();
    for (const a of ["role", "aria-modal", "aria-labelledby", "tabindex"]) names.removeAttribute(a);
    s.redraw();
    // its trigger, or the copy of it a redraw put in its place
    const b = back?.isConnected ? back : back && [...document.querySelectorAll(`#modal ${back.tagName}.${back.classList[0]}`)].find((x) => x.textContent === back.textContent);
    back = null;
    (b || document.querySelector("#modal .dialog"))?.focus(NO_SCROLL);
  };
  Promise.all(out.map((a) => a.finished)).then(end, end);
}

// what a field held as it took the focus, for an Escape to put back
let typed = null;
document.addEventListener("focusin", (e) => {
  typed = e.target.closest?.(".msheet") && /^(INPUT|TEXTAREA)$/.test(e.target.tagName) ? [e.target, e.target.value] : null;
}, true);
// Escape in a field being typed in puts back what it had, as a field's
// Escape did, and leaves the sheet open; else it closes the sheet alone.
// An open menu in it closes first on its own, and the search's text is
// cleared before (modelfind.js)
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape" || e.isComposing || !sheet() || pick || protoMenu || agentMenu || confirmationPending) return;
  if (e.target.matches?.(".mfind") && e.target.value) return;
  e.preventDefault();
  e.stopImmediatePropagation();
  const [f, was] = typed || [];
  if (f !== document.activeElement || f.value === was) return void close();
  f.value = was;
  f.dispatchEvent(new Event("input", { bubbles: true }));
  sheet().firstElementChild.focus(NO_SCROLL);
}, true);
