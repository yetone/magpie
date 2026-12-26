// Back and Forward: the header's Back, and the mouse's side buttons and
// their keys through magpie's sub-pages, as a browser's go (xMopf7RF on X:
// Usage › Requests › a request, whose "‹ Requests" the Back button didn't
// take). Command-[ and Command-] on the Mac, Alt+Left and Alt+Right
// elsewhere, do the same.
//
// The app keeps no history (app.js only replaces the address; a browser's
// own Back, in magpie web, is webback.js's), so Back here is the back
// control the open page shows: the one marked data-back in sight, else the
// header's Back to the page a settings link came from (#navBack, app.js
// jumpFrom). Its own click handler runs with the reader's event, so a page
// that asks before leaving unsaved work asks the same (show's guards), and
// a list's place comes back as it does on a click (scrollOnPurpose).
//
// Forward opens again what Back closed, while the page is where Back left
// it: a control's forward() gives, before it runs, how to open it again.
//
// Each engine hands the buttons over differently: Chromium (WebView2 and a
// browser tab) and WebKit (the Mac) as button 3 and 4; WebKitGTK as button
// 0 for both, with an auxclick, and the window (titlebar_gtk3.go) says
// which in window.magpieSide as it is pressed. app.js imports this at the
// start; the tray panel has no sub-pages.
(() => {
  const ahead = []; // what Back closed, the last one first: { at, go }
  let busy = false;
  const shown = (b) => b.getClientRects().length > 0 && !b.disabled;
  // the back control: a sub-page's, else the header's
  const backCtl = () => {
    const all = [...document.querySelectorAll("[data-back]")].filter(shown);
    return all.find((b) => b.id !== "navBack") || all[0] || null;
  };
  // where the page stands, as far as Back and Forward tell
  const here = () => { const b = backCtl(); return view + "|" + (b ? b.id || b.className : ""); };
  // a dialog, a menu or a pick list over the page takes nothing
  const covered = () => !$("#modal").hidden || !!document.querySelector("dialog[open], .proto-menu");

  // what each way would do now, decided before anything runs
  function plan(dir) {
    if (busy || covered()) return null;
    if (dir < 0) {
      const b = backCtl();
      if (!b) return null;
      return async (e) => {
        const from = here(), go = b.forward?.();
        window.wentBack?.();
        await (b.onclick ? b.onclick(e) : b.click());
        const at = here();
        // a page that asked and was kept stays where it was
        if (go && at !== from) ahead.push({ at, go });
      };
    }
    const next = ahead[ahead.length - 1];
    if (!next) return null;
    if (next.at !== here()) { ahead.length = 0; return null; }
    return async (e) => { ahead.pop(); await next.go(e); };
  }
  async function run(act, e) {
    busy = true;
    try { await act(e); } catch (err) { console.warn("magpie: back/forward", err); } finally { busy = false; }
  }

  // the header's Back, to the page a settings link came from; Forward goes
  // to the page it came back from, Back shown there again
  const nb = $("#navBack");
  nb.onclick = async () => {
    const b = backTo;
    if (!b) return;
    if (b.edit) await openProvider(b.edit);
    else if (!await show(b.view)) return;
    if (!b.tab) return;
    setSetTab(b.tab);
    if (b.q) { $("#setQ").value = b.q; searchSettings(b.q); }
  };
  nb.forward = () => {
    const p = { v: view, edit: view === "providers" && typeof editing == "string" ? editing : null,
      tab: view === "settings" ? setShown : null, q: view === "settings" ? $("#setQ").value : "" };
    return async () => {
      jumpFrom(p.v);
      if (p.edit) await openProvider(p.edit);
      else if (!await show(p.v)) return;
      if (!p.tab) return;
      setSetTab(p.tab);
      if (p.q) { $("#setQ").value = p.q; searchSettings(p.q); }
    };
  };

  const web = document.body.classList.contains("web");
  if (web) import("./webback.js").catch((err) => console.warn("magpie: back", err));
  const SIDE = { 3: -1, 4: 1 };
  // which side button an event is of; WebKitGTK's is told by the window
  function side(e) {
    if (SIDE[e.button]) return SIDE[e.button];
    const h = window.magpieSide;
    if (e.type !== "auxclick" || e.button !== 0 || !h) return 0;
    window.magpieSide = null;
    return e.timeStamp - h.at < 10000 ? SIDE[h.b] || 0 : 0;
  }
  // Chromium goes back in the webview's own history on these buttons, and a
  // browser tab leaves magpie: the app keeps them, a tab only when they act
  const keep = (e, act) => { if (act || !web) e.preventDefault(); };
  // (not pointerdown: a kept one would take the mouseup away)
  addEventListener("mousedown", (e) => { if (SIDE[e.button]) keep(e, plan(SIDE[e.button])); }, true);
  // the press done: mouseup in Chromium and WebKit, auxclick in WebKitGTK
  // (its mouseup says button 0, as a left one's does)
  const onUp = (e) => {
    const dir = side(e);
    if (!dir) return;
    if (e.type === "auxclick" && SIDE[e.button]) return void keep(e, false);
    const act = plan(dir);
    keep(e, act);
    if (act) run(act, e);
  };
  addEventListener("mouseup", (e) => { if (SIDE[e.button]) onUp(e); }, true);
  addEventListener("auxclick", onUp, true);

  addEventListener("keydown", (e) => {
    if (e.defaultPrevented || e.repeat || e.shiftKey || e.ctrlKey) return;
    const dir = MAC ? e.metaKey && !e.altKey && { "[": -1, "]": 1 }[e.key]
      : e.altKey && !e.metaKey && { ArrowLeft: -1, ArrowRight: 1 }[e.key];
    if (!dir || e.target.closest?.("input, textarea, select, [contenteditable]")) return;
    const act = plan(dir);
    if (!act) return;
    e.preventDefault();
    run(act, e);
  });
})();
