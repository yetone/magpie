// Installed font choices reach both webviews before their first paint.
// Keep --font and --code as the platform/theme fallbacks: an explicit
// choice is a separate variable, including on Omarchy's body. The CSS
// writes each weight it gives as calc(N + var(--ui-shift, 0)), or
// --code-shift where the text is drawn in the code font. A browser
// tab's choice is its own (it may be on another computer), from the
// families it draws (webfonts.js).
window.desktopFonts = (() => {
  let catalogue = null, held = null;
  const web = window.bootPrefs?.web, KEY = "magpie.fonts";
  const own = () => { try { return JSON.parse(localStorage[KEY]); } catch { return held; } };
  function keep(key, v) {
    held = { ...own(), [key]: v };
    try { localStorage[KEY] = JSON.stringify(held); } catch {}
    apply();
  }
  const same = (a, b) => !!a && !!b && ["family", "name", "weight", "style", "stretch"].every((k) => a[k] === b[k]);
  const available = (face) => !face || catalogue === null || catalogue.some((f) => f.styles.some((s) => same(s, face)));
  const quoted = (s) => '"' + s.replace(/[\\"\x00-\x1f\x7f]/g, (c) => "\\" + c.charCodeAt(0).toString(16) + " ") + '"';
  function apply(s) {
    const root = document.documentElement;
    let active = false;
    // the fallback font (Settings › General › Advanced) draws what the
    // chosen face lacks, a Nerd Font's icons, before the platform's stack
    // gives the rest (CJK in its own font); with no face chosen, the
    // platform's stack is the face and the fallback follows it
    const extra = (web ? own() : s)?.fallbackFont;
    const after = typeof extra === "string" && extra.trim() ? ", " + quoted(extra) : "";
    for (const [key, prefix, fallback] of [["uiFont", "ui", "font"], ["codeFont", "code", "code"]]) {
      const f = (web ? own() : s)?.[key];
      const valid = f && typeof f.family === "string" && f.family && ["normal", "italic", "oblique"].includes(f.style)
        && Number.isFinite(f.weight) && f.weight >= 1 && f.weight <= 1000 && Number.isFinite(f.stretch) && f.stretch >= 0;
      // shift: how far the chosen face is from Regular; every authored
      // weight (a label's 500, a title's 600) moves with it, so a Bold or
      // ExtraLight face keeps the page's emphasis instead of turning it
      // over (Yi_timeL on X: the sidebar Bold, its pages' labels 500)
      const values = valid && available(f) ? {
        font: quoted(f.family) + after + ", var(--" + fallback + ")", weight: f.weight, style: f.style, stretch: f.stretch + "%", shift: f.weight - 400,
      } : after ? { font: "var(--" + fallback + ")" + after } : {};
      if (values.weight) active = true;
      for (const part of ["font", "weight", "style", "stretch", "shift"]) {
        const name = "--" + prefix + "-" + part;
        if (values[part] !== undefined) root.style.setProperty(name, values[part]);
        else root.style.removeProperty(name);
      }
    }
    if (active) root.setAttribute("data-fonts", "");
    else root.removeAttribute("data-fonts");
    // a wider font widens the tabs too: the header is fitted again (kiwiflysky on X)
    window.fitTop?.();
  }
  return { apply, available, same, own, keep, quoted, catalogue: (list) => { catalogue = list; } };
})();
window.desktopFonts.apply(window.bootPrefs);
