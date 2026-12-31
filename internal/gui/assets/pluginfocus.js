// The keyboard's place on the Plugins page. A draw makes its cards and rows
// anew, and a button pressed by keyboard goes with the old ones: the focus
// fell to the top of the page, and the next Tab began there. Once drawn, the
// same plugin's button has it again. While that one can't be pressed, or
// is gone, its card or row has it; with the plugin gone too, the next one.
// Never once the reader has gone elsewhere, and the page never scrolls. A
// focus that shows no ring (a mouse's) is left as it was. The plugin's own
// sheet is kept the same way. plugingrid.js imports this, so it weighs
// nothing on the core; bring(pkg) puts a long list's card in the page.
const BOX = "[data-pkg], [data-spec], [data-leftover]"; // a card, or a row
const CAN = "button, input, textarea, select, a[href], [tabindex]";
const FIELD = "input, textarea";
const OVER = "#modal:not([hidden]), dialog[open], .pop:not([hidden])";
// what a class says of how a thing is, not of which it is
const STATE = /^(text|quiet|primary|danger|get|go|done|bad|move|busy|on|open|stuck|enter|have|pm-(up|rest|held))$/;

const shown = (n) => n.getClientRects().length > 0;
const plain = (n) => [...(n?.classList || [])].filter((c) => !STATE.test(c)).join(".");
const nameOf = (part) => part.dataset.kind || plain(part);
const kindOf = (c) => plain(c.parentElement).split(".")[0] + " " + c.tagName + "." + plain(c);
const boxesIn = (part) => [part, ...part.querySelectorAll(BOX)].filter((b) => b.matches(BOX) && shown(b));
const keyOf = (box) => ["pkg", "spec", "leftover"].map((k) => box.dataset[k] ?? "").join("\n");
// a card's or a row's own controls, or those of a part outside any
const controls = (home) => [...home.querySelectorAll(CAN)].filter((c) => shown(c) && (c.closest(BOX) || home) === home);
// Safari before 15.4 has no :focus-visible
const ringed = (n) => { try { return n.matches(":focus-visible"); } catch { return false; } };

// What a key's press moves the focus to, app.js brings into sight when it is
// cut off (keyboardFocus, within two frames): a card partly below the
// window's edge has the focus after those, or the page would move.
const frames = (n, f) => requestAnimationFrame(() => n > 1 ? frames(n - 1, f) : f());

// the key held down when the focus was given back: what has it now isn't
// what was pressed, so the key's repeats are not for it
let handed = false;

// root() is what the focus is kept in, parts() what it is drawn in, one
// after another, and rest(part) what has the focus when nothing in it can
function keeper(root, parts, over, rest, bring) {
  let last = null; // { node, spot, waits }

  // where a control is, in words that hold once it is drawn again
  function spotOf(n) {
    const all = parts(), at = all.findIndex((p) => p.contains(n)), part = all[at];
    if (!part) return null;
    const box = n.closest(BOX), home = box || part;
    const s = { at, part: nameOf(part), nth: all.slice(0, at).filter((p) => nameOf(p) === nameOf(part)).length };
    if (box) Object.assign(s, { key: keyOf(box), row: box.dataset.spec !== undefined, i: boxesIn(part).indexOf(box) });
    if (n === home) return Object.assign(s, { self: true });
    const mine = controls(home), beside = mine.filter((c) => c.parentElement === n.parentElement);
    return Object.assign(s, {
      kind: kindOf(n), like: mine.filter((c) => kindOf(c) === kindOf(n)).indexOf(n), seg: n.dataset.seg,
      text: n.matches(FIELD) ? "" : n.textContent, beside: plain(n.parentElement), end: beside.length - beside.indexOf(n),
      ask: askIn(home)?.at(-1).textContent, edit: !!n.closest(".pm-opts"),
    });
  }
  // a row's question: its No and its Yes are the row's last two buttons
  const askIn = (row) => row.querySelector(".sub.ask") && [...row.querySelectorAll(".val button")].slice(-2);

  // A row's buttons come and go, and each does another thing: the one that
  // says the same, or its other half. One in its place only when it can't
  // be pressed ("Updating…").
  function inRow(row, s) {
    const all = controls(row), asked = askIn(row), flip = [t("Switch on"), t("Switch off")];
    if (asked && !s.ask) return asked[0];
    const field = !s.text && inPart(row, s);
    if (field) return field;
    const want = s.ask && !asked ? s.ask : s.edit && !row.querySelector(".pm-opts") ? t("Options") : s.text;
    const says = (...w) => all.find((c) => c.textContent && w.includes(c.textContent));
    const beside = all.filter((c) => plain(c.parentElement) === s.beside), there = beside[beside.length - s.end];
    return says(want) || (flip.includes(want) && says(...flip)) || (there?.disabled ? there : null);
  }
  const inPart = (home, s) => {
    const like = controls(home).filter((c) => kindOf(c) === s.kind);
    return s.seg === undefined ? like[s.like] : like.find((c) => c.dataset.seg === s.seg);
  };

  // what has the focus now, and whether it only waits for the button
  function place(s) {
    const all = parts(), same = all.filter((p) => nameOf(p) === s.part), part = same[s.nth] || same[0];
    const near = () => [...all.slice(s.at), ...all.slice(0, s.at).reverse()].map((p) => boxesIn(p)[0]).find(Boolean)
      || all.slice(s.at).flatMap(controls).find((c) => !c.disabled);
    let home = part;
    if (s.key !== undefined) {
      const mine = (p) => boxesIn(p).find((b) => keyOf(b) === s.key);
      home = part && mine(part);
      if (!home) { bring?.(s.key.split("\n")[0]); home = (part && mine(part)) || all.map(mine).find(Boolean); }
      if (!home) { const r = part ? boxesIn(part) : []; return [r[Math.min(s.i, r.length - 1)] || near()]; }
    }
    if (!home) return [near()];
    if (s.self) return [home];
    const c = s.row ? inRow(home, s) : inPart(home, s);
    if (c && !c.disabled) return [c];
    return [s.key !== undefined ? home : (!c && boxesIn(home)[0]) || rest(home), !!c && !c.classList.contains("done")];
  }

  function hold(n) { const spot = spotOf(n); last = spot && { node: n, spot }; }
  document.addEventListener("focusin", (e) => {
    const n = e.target, r = root();
    if (n === last?.node || n === r) return;
    if (r?.contains(n)) ringed(n) ? hold(n) : (last = null);
    else if (!n.closest?.("#modal, dialog, .pop")) last = null;
  });
  document.addEventListener("keydown", (e) => {
    const n = e.target, r = root();
    if (e.repeat || !r?.contains(n) || /^(Shift|Control|Alt|Meta)$/.test(e.key)) return;
    // a key pressed where it waits: the reader is there now
    if (n === r) { if (n === last?.node) last = null; return; }
    if (last?.waits || (n !== last?.node && (e.key === "Enter" || e.key === " "))) hold(n);
    // Tab past the last control leaves the page, with nothing told
    if (e.key === "Tab" || e.code === "Tab") setTimeout(() => { if (last?.node.isConnected && document.activeElement !== last.node) last = null; });
  }, true);
  document.addEventListener("pointerdown", (e) => {
    if (!last?.node.matches(FIELD) || !last.node.contains(e.target)) last = null;
  }, true);

  return function back(late) {
    if (!last) return;
    const on = document.activeElement, r = root(), old = last.node;
    if (old.isConnected ? !last.waits || on !== old : on && on !== document.body && on !== r) return;
    if (document.querySelector(over)) return;
    const [n, waits] = r && shown(r) ? place(last.spot) : [];
    if (n === old) return;
    if (!n) { last = null; return; }
    if (!late && r.matches(".view") && cutOff(n, r)) return frames(3, () => back(true));
    last = { node: n, spot: waits ? last.spot : spotOf(n), waits };
    if (!last.spot) last = null;
    if (!n.matches(CAN)) { n.tabIndex = -1; n.classList.add("pm-rest"); }
    handed = true;
    n.focus({ preventScroll: true, focusVisible: true });
    // a field drawn again: the caret where it was
    if (n.tagName === old.tagName && old.selectionStart != null) n.setSelectionRange(old.selectionStart, old.selectionEnd);
  };
}

window.pmKeepFocus = function (page, bring) {
  const modal = document.querySelector("#modal");
  const sheet = () => modal.querySelector(".pm-detail");
  const backs = [
    keeper(() => page, () => [...page.children].flatMap((c) => c.classList.contains("pm-body") ? [...c.children] : [c]).filter(shown), OVER, (part) => part, bring),
    keeper(() => modal.hidden ? null : sheet()?.parentElement, () => [...(sheet()?.children || [])].filter(shown), "dialog[open], .pop:not([hidden])", () => sheet().parentElement),
  ];
  for (const up of ["keydown", "keyup"]) document.addEventListener(up, (e) => {
    if (!e.repeat) handed = false;
    else if (handed && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); e.stopPropagation(); }
  }, true);
  // drawn again, or a dialog or a menu over it gone
  const seen = new MutationObserver(() => { for (const back of backs) back(); });
  seen.observe(page, { childList: true, subtree: true });
  seen.observe(document.body, { childList: true });
  seen.observe(modal, { childList: true, subtree: true, attributes: true, attributeFilter: ["hidden"] });
};
