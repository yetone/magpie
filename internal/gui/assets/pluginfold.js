// The sidebar's Plugins group, the plugins' own pages, folds under its
// heading (chen on Discord, 12-05), as a Mac sidebar's section does: open
// by default with nothing after the heading, a chevron after it only while
// folded. It is kept in settings.json (POST /api/plugin-pages/fold), so a
// new version, a Docker image pulled again on the same /config, or another
// browser finds it as it was; boot.js says it before the first paint, where
// pluginpages.js puts #nav.pp-shut on. pluginpages.js imports this once the
// heading is there, so a window with no plugin page loads none of it.
{
  const nav = $("#nav");
  // what was asked last: the class follows once the rows are away
  let folded = nav.classList.contains("pp-shut");
  const rows = () => [...nav.querySelectorAll(":scope > button[data-grouped]")].filter((r) => !r.hidden);
  const mine = (a) => a.id === "pp-fold";
  // the rows fade and rise as they go, and come down as they come back;
  // a press while they move turns them where they are
  let turn = 0;
  const move = (to) => {
    const n = ++turn, rs = rows();
    const end = () => {
      if (n !== turn) return;
      nav.classList.toggle("pp-shut", to);
      for (const r of rs) for (const a of r.getAnimations()) if (mine(a)) a.cancel();
      navTopGo(navTopOn());
    };
    const live = rs.flatMap((r) => r.getAnimations().filter((a) => mine(a) && a.playState === "running"));
    if (live.length) {
      for (const a of live) a.reverse();
      Promise.all(live.map((a) => a.finished)).then(end, () => {});
      return;
    }
    if (!rs.length) { end(); return; }
    // reduced motion keeps the fade, without the movement
    const dy = calm() ? "none" : "translateY(-4px)";
    const away = { opacity: 0, transform: dy }, here = { opacity: 1, transform: "none" };
    if (!to) nav.classList.remove("pp-shut");
    const anims = rs.map((r) => r.animate(to ? [here, away] : [away, here], { id: "pp-fold", duration: to ? 150 : 200, easing: "cubic-bezier(.23, 1, .32, 1)", fill: "both" }));
    Promise.all(anims.map((a) => a.finished)).then(end, () => {});
  };
  const draw = (b) => b.setAttribute("aria-expanded", String(!folded));
  window.pluginFold = (head) => {
    let b = head.querySelector(":scope > .nav-gl-fold");
    if (!b) {
      b = el("button", "nav-gl-fold");
      b.type = "button";
      const s = el("span", "", t("Plugins")), m = el("i", "nav-gl-chev");
      s.dataset.en = "Plugins";
      s.setAttribute("data-t", "");
      m.setAttribute("aria-hidden", "true");
      m.append(svg("m6.5 4.5 3.5 3.5-3.5 3.5", 10, 1.6));
      b.append(s, m);
      head.removeAttribute("data-t");
      head.replaceChildren(b);
      const go = (to) => { folded = to; move(to); draw(b); };
      b.onclick = () => {
        const to = !folded;
        go(to);
        api("plugin-pages/fold", { folded: to }).catch((err) => { statusErr(err); if (folded === to) go(!to); });
      };
    }
    draw(b);
  };
}
