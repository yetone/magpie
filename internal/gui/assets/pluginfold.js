// The sidebar's groups fold under their headings, as a Mac sidebar's
// sections do: My data, My models, Insights and Extend (chen in #help, 12-06),
// and the plugins' own under Plugin pages (chen on Discord, 12-05). Open
// by default; a chevron after the heading's word only while folded, and
// only the word and its chevron fold, not the row's empty width (chen:
// a press beside it folded by mistake). The open page's row stays in its
// folded group, so the sidebar always shows where the reader is.
// Each group's fold is kept in settings.json (POST /api/nav/fold, Plugins'
// as pluginPagesFolded), so a new version, a Docker image pulled again on
// the same /config, or another browser finds it as it was; boot.js says
// it before the first paint, where layout.js puts the folded groups on the
// root's data-nav-shut and app.css keeps their rows away. pluginpages.js
// imports this in the window at start, and the Plugin pages heading takes it
// once it is there.
{
  const nav = $("#nav"), root = document.documentElement;
  const shut = () => new Set((root.dataset.navShut || "").split(" ").filter(Boolean));
  // a group's rows: those after its heading up to the next, the open page's
  // kept (it never folds away), a replaced built-in's and a hidden one's left
  const rows = (head) => {
    const rs = [];
    for (let n = head.nextElementSibling; n && !n.matches(".nav-gl"); n = n.nextElementSibling) if (n.matches("button[data-view]") && !n.hidden && !n.dataset.replaced && !n.classList.contains("on")) rs.push(n);
    return rs;
  };
  const mine = (a) => a.id === "pp-fold";
  // the rows fade and rise as they go, and come down as they come back;
  // a press while they move turns them where they are
  const turns = {};
  const move = (head, g, to) => {
    const n = (turns[g] = (turns[g] || 0) + 1), rs = rows(head);
    const put = () => { const s = shut(); to ? s.add(g) : s.delete(g); root.dataset.navShut = [...s].join(" "); };
    const end = () => {
      if (n !== turns[g]) return;
      put();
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
    const dy = calm() ? "none" : "translateY(-4px)";
    const away = { opacity: 0, transform: dy }, here = { opacity: 1, transform: "none" };
    if (!to) put();
    const anims = rs.map((r) => r.animate(to ? [here, away] : [away, here], { id: "pp-fold", duration: to ? 150 : 200, easing: "cubic-bezier(.23, 1, .32, 1)", fill: "both" }));
    Promise.all(anims.map((a) => a.finished)).then(end, () => {});
  };
  // what was asked last of each group: data-shut follows once the rows are away
  const asked = {};
  const want = (g) => asked[g] ?? shut().has(g);
  // a heading made a button around its word and the chevron; its word
  // keeps data-t, so a change of language says it again
  window.pluginFold = (head) => {
    const g = head.dataset.gl || "plugins";
    let b = head.querySelector(":scope > .nav-gl-fold");
    if (!b) {
      const en = head.dataset.en || head.textContent.trim();
      b = el("button", "nav-gl-fold");
      b.type = "button";
      const s = el("span", "", t(en)), m = el("i", "nav-gl-chev");
      s.dataset.en = en;
      s.setAttribute("data-t", "");
      m.setAttribute("aria-hidden", "true");
      m.append(svg("m6.5 4.5 3.5 3.5-3.5 3.5", 10, 1.6));
      b.append(s, m);
      head.dataset.en = en;
      head.removeAttribute("data-t");
      head.replaceChildren(b);
      const go = (to) => { asked[g] = to; move(head, g, to); b.setAttribute("aria-expanded", String(!to)); };
      b.onclick = () => {
        const to = !want(g);
        go(to);
        api("nav/fold", { group: g, folded: to }).catch((err) => { statusErr(err); if (asked[g] === to) go(!to); });
      };
    }
    b.setAttribute("aria-expanded", String(!want(g)));
  };
  for (const h of nav.querySelectorAll(":scope > .nav-gl[data-gl]")) window.pluginFold(h);
}
