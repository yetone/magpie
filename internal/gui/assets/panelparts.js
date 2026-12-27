// The tray panel's page comes without what only the window's pages need:
// panel_page.go serves those scripts as type="late" and those stylesheets as
// rel="late", each in its place, and adds this one after app.js. Here they
// are read when the panel wants them after all: the Routing page's script
// and styles as the pointer comes over the Routing tab or as the tab is
// opened (by a key, or because it was the one left open), its styles alone
// for what the groups saved (saved.js), and every one of them, in the
// page's order, before a page of the window's opens in the panel, as the
// Library does for an agent's Add environment variable. What fails to come
// is asked for again the next time.
(() => {
  const late = (kind, name) => [...document.querySelectorAll(kind)].filter((e) => !name || (e.getAttribute("src") || e.getAttribute("href")).split("?")[0] === name);
  const coming = new Map(); // what is being read, by its tag
  const once = (e, start) => {
    let got = coming.get(e);
    if (!got) {
      got = new Promise((ok, no) => start(ok, () => no(new Error(t("This page stopped working")))));
      coming.set(e, got);
      got.catch(() => {}).then(() => coming.delete(e));
    }
    return got;
  };
  const styles = (name) => Promise.all(late('link[rel="late"]', name).map((link) => once(link, (ok, no) => {
    const come = link.cloneNode();
    come.rel = "stylesheet";
    come.onload = () => { link.remove(); ok(); };
    come.onerror = () => { come.remove(); no(); };
    link.after(come);
  })));
  // async = false: they run in the order they were put in, as the parser's
  const scripts = (name) => Promise.all(late('script[type="late"]', name).map((tag) => once(tag, (ok, no) => {
    const come = document.createElement("script");
    come.async = false;
    come.src = tag.getAttribute("src");
    come.onload = () => { tag.remove(); ok(); };
    come.onerror = () => { come.remove(); no(); };
    tag.after(come);
  })));
  const read = async (js, css) => {
    await styles(css);
    if (!late('script[type="late"]', js).length) return;
    await scripts(js);
    window.translateStatic?.();
  };

  // panelStyle: null once the stylesheet is in, or its coming in
  window.panelStyle = (name) => (late('link[rel="late"]', name).length ? styles(name) : null);

  const page = window.show;
  window.show = async (v) => {
    if (v !== "agents") await read();
    return page(v);
  };

  const routing = () => read("plugins/routing/client.js", "plugins/routing/routing.css");
  // The tab is empty until its script has drawn it: the panel keeps its height
  // meanwhile, or it would shrink to nothing and grow back. The glide of the
  // tab picked is kept for then, and for what the tab shows first: a skeleton
  // gives way to its answers (HOLD ms at most) before the panel moves once.
  const HOLD = 300;
  const drawn = () => new Promise((ok) => {
    const until = performance.now() + HOLD;
    const look = () => {
      if (performance.now() < until && $("#panelRouting .skeleton")) setTimeout(look, 16);
      else ok();
    };
    look();
  });
  const size = window.fit;
  let held;
  window.fit = (...how) => {
    if (!held || document.body.dataset.ptab !== "routing") size(...how);
    else if (how[1]) held = how;
  };
  window.fit.last = size.last; // the height asked for last, which app.js keeps on it
  // app.js says each tab as it is opened. The page's script puts its own in
  // this one's place, and reads all it shows as it starts.
  const opened = window.panelRoutingShown = () => {
    if (document.body.dataset.ptab !== "routing") return;
    held = held || [];
    routing().then(drawn, statusErr).then(() => {
      const how = held;
      held = null;
      if (how) fit(...how);
    });
  };
  $('#ptabs button[data-ptab="routing"]')?.addEventListener("pointerenter", () => { routing().catch(() => {}); });
  opened();
})();
