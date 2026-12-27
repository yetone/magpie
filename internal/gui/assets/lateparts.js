// What a page was served without is read here once it is wanted after all.
// panel_page.go names those scripts as type="late" and those stylesheets as
// rel="late", each in its place, and adds this file before the one that says
// when: panelparts.js in the tray panel's page, windowparts.js in the
// window's. What fails to come is asked for again the next time.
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
    // For no medium till it is here: while a stylesheet the page wears is on
    // its way, WebKit answers getComputedStyle with the styles from before
    // (phonetabs.js saw room for every tab, and the bar moved under a click).
    come.media = "not all";
    come.onload = () => { come.sheet.media.mediaText = "all"; link.remove(); ok(); };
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
    if (css || !js) await styles(css);
    if (!late('script[type="late"]', js).length) return;
    await scripts(js);
    window.translateStatic?.();
  };
  window.lateParts = { late, styles, read };
})();
