// A browser's own Back in magpie web: a phone's back button or gesture, the
// browser's arrow, a swipe on iOS (jimlee0824v2 on X: on Android the back
// gesture closed the web app at once). It closes what is open on top, a
// menu, a dialog, a session, a page's sub-page, then goes to the page
// before, and only on the first page leaves. Imported by backforward.js in
// a browser; the app's windows have no such button.
//
// The browser takes Back itself and only tells the page where it landed, so
// there are entries of the page's own under it while Back has something to
// do, and none once it hasn't: then the next one leaves. An entry says how
// far it is from the first (mp) and the pages before this one, which a
// reload finds again. Whatever the browser skipped (Chrome, Safari and
// Firefox pass over entries added without a touch), one Back is one step.
(() => {
  // entries over what is open, so two Backs with no touch between them that
  // each open or refuse something (unsaved changes ask) stay in magpie
  const SPARE = 2, PAGES = 20;
  // open in the page itself, each with the button that closes it. The data-back
  // ones left out go to another page, which is the page before's business.
  // Then a routing group's editor; its Import and Smart create; picking
  // several, on Routing, Sessions, Library and Providers; a market; a profile
  const SHUT = [
    "[data-back]:not(#navBack, .rt-gback, .rt-gal-up)",
    ".rt-gedit > .view-foot > .grow + button",
    ".rt-gimportbtn[aria-expanded=true]", ".rt-gsmart .grow + button",
    ".rt-gsel > button:last-child", ".sm-select.on", ".lib-pickdone", "#pvSel .pv-done",
    ".lib-mktback", "#profiles .pd-close",
  ].join(", ");
  const mine = (s) => (typeof s?.mp == "number" ? s : null);
  let at = mine(history.state)?.mp || 0;
  let pages = mine(history.state)?.pages || [];
  let cur = view, url = location.href;
  let touched = false; // the reader has touched the page: before, a page change is magpie starting
  let pressed = false; // a Back came since the last touch
  let backed = false; // the last touch was on a back control of the page's
  let going = false, moving = 0, rest = 0, due = 0;

  // Escape, as the reader's own goes to a menu or a dialog: what asks before
  // it loses changes asks the same. From the body, so no field takes it first
  const escape = () => document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", code: "Escape", bubbles: true, cancelable: true }));
  const cancel = (d) => { if (d.dispatchEvent(new Event("cancel", { cancelable: true }))) d.close(); };
  // what is open, the top one last, each as what closes it
  function layers() {
    const open = [...document.querySelectorAll(SHUT)].filter((b) => b.getClientRects().length && !b.disabled).map((b) => (e) => (b.onclick ? b.onclick(e) : b.click()));
    const m = $("#modal");
    if (!m.hidden && !m.classList.contains("out")) open.push(escape);
    for (const d of document.querySelectorAll("dialog[open]")) open.push(() => cancel(d));
    for (const x of [agentModels, agentMenu, protoMenu, pick]) if (x) open.push(escape);
    return open;
  }

  const steps = () => pages.length + layers().length;
  const state = () => ({ mp: at, pages });
  const kept = () => { const s = mine(history.state); return s?.mp === at && s.pages + "" === pages + "" && location.href === url; };
  // Safari refuses more than 100 of these in 30 seconds: the next one mends it
  const save = () => { try { if (!kept()) history.replaceState(state(), "", url); } catch { /* the next */ } };
  // magpie's own move through its entries; the browser tells of it as of a Back
  function move(n) {
    clearTimeout(moving);
    moving = setTimeout(() => { moving = 0; if (steps()) soon(); }, 500); // it told of nothing: a frame's own entry
    history.go(n);
  }

  // sync: the page before noted, and as many entries as Back has steps
  function sync() {
    due = 0;
    if (!going && view !== cur) {
      if (backed && pages.at(-1) === view) pages = pages.slice(0, -1);
      else if (touched) pages = [...pages, cur].slice(-PAGES);
      cur = view;
      backed = false;
    }
    if (moving) return;
    url = location.href;
    clearTimeout(rest);
    const want = steps();
    save();
    if (want) {
      // after a Back only when none is left: one added without a touch is
      // one the browser may skip
      try { for (const n = pressed ? 1 : want + SPARE; at < n;) { at++; history.pushState(state(), "", url); } } catch { at = mine(history.state)?.mp || 0; }
    } else if (at) {
      // closed by the page's own buttons: what opens next may be a moment away
      rest = setTimeout(() => { if (!steps()) move(-at); }, pressed ? 0 : 300);
    }
  }
  const soon = () => { due ||= requestAnimationFrame(sync); };

  // the page before, one the reader can still open, as the header's Back
  // goes there when it came from a settings link
  const opens = (v) => (magpie.replacing?.(v) || (gatewayHides(v) ? "providers" : offView(v)));
  async function before(e) {
    const from = view, had = pages;
    let to;
    do to = pages.at(-1), pages = pages.slice(0, -1); while (to && opens(to) === from);
    if (!to) return;
    going = true;
    try { await (backTo?.view === to ? $("#navBack").onclick(e) : show(to)); }
    catch (err) { console.warn("magpie: back", err); }
    going = false;
    if (view === from) pages = had; // unsaved changes, kept
    cur = view;
    soon();
  }
  function step(e) {
    const top = layers().at(-1);
    if (top) top(e);
    else if (!going) before(e); // one on its way is the step
  }

  addEventListener("popstate", (e) => {
    const s = mine(e.state);
    // a link to a place in the page (#…) is an entry more, not a Back
    if (!s && location.hash !== new URL(url).hash) { at++; url = location.href; save(); return; }
    const p = s ? s.mp : Math.max(0, at - 1), own = moving;
    if (!own && p > at) return move(at - p); // Forward: nothing is kept to open again
    clearTimeout(moving);
    moving = 0;
    at = p;
    save(); // the address stays the open page's, not the entry's
    if (!own) { pressed = true; step(e); }
    soon();
  });
  const touch = (e) => {
    if (!e.isTrusted) return;
    touched = true; pressed = false;
    if (!e.target.closest?.("#modal, dialog")) backed = false;
  };
  addEventListener("pointerdown", touch, true);
  addEventListener("keydown", touch, true);
  addEventListener("click", (e) => { if (e.target.closest?.("[data-back]")) backed = true; }, true);
  window.wentBack = () => { backed = true; }; // backforward.js, by a key or the mouse's button
  new MutationObserver(soon).observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ["hidden", "open"] });
  history.scrollRestoration = "manual"; // a page keeps its own place (app.js)
  sync();
})();
