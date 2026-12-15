// The privacy notice (coldin04, Lovislexus and niyezaimenglima on X): once,
// to every user, a quiet card at the window's corner says what magpie
// sends about this computer, with Settings › Privacy's two switches
// (noStats, noUsageStats) in it, the same settings. It never changes what
// is sent. app.js imports this when /api/state says privacyNotice: a
// release that sends something, not dismissed yet (privacynotice.go). The
// window only: the panel is a tray popover, and the window is where its
// user sees it. Got it, or the way to Privacy, dismisses it for good
// (settings' privacyNoticeSeen); a restart doesn't bring it back.
(() => {
  if (mode !== "window" || $(".pnote")) return;
  const css = el("style");
  css.textContent = `
.pnote { position: fixed; z-index: 19; right: 16px; bottom: calc(var(--tabbar, 0px) + 16px); width: min(360px, calc(100vw - 32px)); max-height: calc(100vh - var(--tabbar, 0px) - 32px); max-height: calc(100dvh - var(--tabbar, 0px) - 32px); overflow: auto; box-sizing: border-box; padding: 14px 14px 12px; border-radius: 12px; background: var(--card); color: var(--fg); box-shadow: var(--shadow); opacity: 0; transform: translateY(8px) scale(.97); transform-origin: bottom right; transition: opacity .24s var(--ease-out), transform .24s var(--ease-out); }
.pnote.in { opacity: 1; transform: none; }
.pnote.out { opacity: 0; transform: translateY(6px) scale(.98); transition-duration: .16s; }
.pnote h3 { margin: 0 0 4px; font-size: 13px; font-weight: calc(600 + var(--ui-shift, 0)); }
.pnote .pn-row { display: flex; align-items: flex-start; gap: 12px; padding: 9px 0; border-bottom: 1px solid var(--line); }
.pnote .pn-row > div { flex: 1; min-width: 0; }
.pnote .pn-name { font-size: 12.5px; }
.pnote .pn-sub { margin-top: 2px; font-size: 11.5px; line-height: 1.4; color: var(--muted); }
.pnote .segs { flex: none; }
.pnote .pn-never { margin: 10px 0 0; font-size: 12px; color: var(--fg-2); }
.pnote .pn-bar { display: flex; align-items: center; gap: 8px; margin-top: 12px; }
.pnote .pn-bar .link { margin-right: auto; padding-left: 0; }
@media (prefers-reduced-motion: reduce) { .pnote, .pnote.out { transform: none; } }
html[data-motion="reduce"] .pnote, html[data-motion="reduce"] .pnote.out { transform: none; }`;
  const card = el("section", "pnote");
  card.setAttribute("role", "region");
  const head = el("h3", "", t("What magpie sends"));
  head.id = "pnoteHead";
  card.setAttribute("aria-labelledby", head.id);
  const rows = el("div");
  const s = () => state?.settings || {};
  // a switch saved by itself, the way Privacy's rows save it; the page,
  // when it was read, takes the new value as its own
  const save = async (body) => {
    try {
      const r = await api("settings/privacy-notice", body);
      for (const o of [state?.settings, prefs]) if (o) Object.assign(o, r);
      if (prefs) renderSettings();
      status(t("Saved"), "ok", 1500);
    } catch (e) {
      statusErr(e);
    }
    draw();
  };
  const row = (name, sub, tool) => {
    const r = el("div", "pn-row"), who = el("div");
    who.append(el("div", "pn-name", name), el("div", "pn-sub", sub));
    r.append(who, tool);
    return r;
  };
  const draw = () => {
    rows.replaceChildren(row(t("Count me as a user"), t("Once a day, a random id for this computer with magpie's version and system"),
      segsOO(!s().noStats, (on) => save({ noStats: !on }))));
    // as on Privacy: what goes with the event is asked only while it goes
    if (!s().noStats) rows.append(row(t("Share the agents, providers, models and plugins I use"), t("With it, by magpie's own ids: which and how many (your own provider is “custom”), and Plugins page and partner counts. To usemagpie.ai: which of Discover's plugins and market MCP servers are here, and shared groups, rules and instructions you imported. No names, addresses, accounts, keys or usage"),
      segsOO(!s().noUsageStats, (on) => save({ noUsageStats: !on }))));
  };
  draw();
  const bar = el("div", "pn-bar");
  const more = el("button", "link", t("Privacy settings"));
  const ok = el("button", "text primary", t("Got it"));
  more.type = ok.type = "button";
  let gone = false;
  const close = () => {
    if (gone) return;
    gone = true;
    clearInterval(watch);
    api("settings/privacy-notice", { seen: true }).then((r) => { for (const o of [state?.settings, prefs]) if (o) Object.assign(o, r); }, () => {});
    card.classList.replace("in", "out");
    setTimeout(() => { card.remove(); css.remove(); }, calm() ? 0 : 170);
  };
  ok.onclick = close;
  // Privacy, at its Count me as a user, lit: the row has no id of its
  // own (the core's budget), so it is found by its name once drawn
  more.onclick = async (e) => {
    close();
    await openSettingsAt(e, "privacy");
    const name = t("Count me as a user");
    const r = await settingsLoad.then(() => modDrawing).then(() => [...$$("#shareList .row")].find((x) => x.querySelector(".name")?.textContent === name), () => null);
    if (r) openSettingsAt(e, "privacy", r);
  };
  bar.append(more, ok);
  card.append(head, rows, el("p", "pn-never", t("Your conversations, keys and accounts are never sent.")), bar);
  document.head.append(css);
  document.body.append(card);
  // dismissed in another window of this magpie (magpie web in a browser):
  // its next read of the state says so, and this one goes too. Not
  // privacyNotice itself, which a switch turned off here clears as well
  const watch = setInterval(() => {
    if (!gone && state?.settings?.privacyNoticeSeen) { gone = true; clearInterval(watch); card.remove(); css.remove(); }
  }, 2000);
  requestAnimationFrame(() => requestAnimationFrame(() => card.classList.add("in")));
})();
