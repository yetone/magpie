// The market's descriptions in the GUI's language (Yi_timeL on X):
// skills.sh's, the MCP registry's, npm's and GitHub's are English. aboutIn
// shows a description as it is and, in any other language, asks magpie
// for its translation once the reader can see it, a few at a time
// (/api/library/market/translate, library.TranslateAbouts). The
// translation takes the original's place when it comes; until then, and
// when there is none (no model, a failed ask), the original stays. Only
// the text changes: the card's clamp keeps its height.
(() => {
  const ASK_AGAIN = 10 * 60e3;
  const BATCH = 20;
  // by locale: the translations had, and when each text was last asked
  const had = new Map();
  const asked = new Map();
  // the paragraphs showing a text whose translation is on its way
  const waiting = new Map();
  // what each paragraph was told to show
  const shown = new WeakMap();
  let queue = [];
  let timer = 0;
  let io = null;

  const known = (lang) => { let m = had.get(lang); if (!m) had.set(lang, (m = new Map())); return m; };
  // a translated one says so on hover, and where it is turned off: a
  // model translates them (freefcw on X found a translation under Magpie's
  // own requests and no setting for it)
  const said = () => t("Translated by a model. {where} turns it off.", { where: [t("Settings"), t("Models"), t("Advanced"), t("Translation")].join(" › ") });
  const put = (p, s) => {
    p.textContent = s;
    p.dataset.translated = "";
    p.title = shown.get(p)?.title ? s + "\n\n" + said() : said();
  };
  const fresh = (p, s) => s && s.lang === locale && p.isConnected && p.textContent === s.text;
  const rested = (lang, text) => Date.now() - (asked.get(lang + "\0" + text) || 0) < ASK_AGAIN;

  function watch() {
    if (io || !("IntersectionObserver" in window)) return io;
    io = new IntersectionObserver((es) => {
      for (const e of es) if (e.isIntersecting) { io.unobserve(e.target); want(e.target); }
    }, { rootMargin: "200px 0px" });
    return io;
  }

  // p shows text, the description of name; title: p's tooltip says it too
  function aboutIn(p, name, text, title) {
    text = (text || "").trim();
    shown.set(p, { name: name || "", text, title: !!title, lang: locale });
    if (title) p.title = text;
    else if ("translated" in p.dataset) p.removeAttribute("title");
    delete p.dataset.translated;
    p.textContent = text;
    if (locale === "en" || !text) return p;
    const tr = known(locale).get(text);
    if (tr) { put(p, tr); return p; }
    if (rested(locale, text) && !waiting.has(locale + "\0" + text)) return p;
    const o = watch();
    if (o) o.observe(p);
    else setTimeout(() => want(p));
    return p;
  }

  function want(p) {
    const s = shown.get(p);
    if (!fresh(p, s)) return;
    const tr = known(s.lang).get(s.text);
    if (tr) { put(p, tr); return; }
    queue.push(p);
    clearTimeout(timer);
    timer = setTimeout(send, 150);
  }

  function send() {
    const lang = locale;
    const items = [];
    for (const p of queue.splice(0)) {
      const s = shown.get(p);
      if (!fresh(p, s) || s.lang !== lang) continue;
      const k = lang + "\0" + s.text;
      const w = waiting.get(k);
      if (w) { w.add(p); continue; }
      if (rested(lang, s.text)) continue;
      asked.set(k, Date.now());
      waiting.set(k, new Set([p]));
      items.push({ name: s.name, text: s.text });
    }
    for (let i = 0; i < items.length; i += BATCH) {
      const part = items.slice(i, i + BATCH);
      api("library/market/translate", { lang, items: part }).then((r) => {
        const texts = Array.isArray(r?.texts) ? r.texts : [];
        part.forEach((it, j) => { if (typeof texts[j] === "string" && texts[j].trim()) known(lang).set(it.text, texts[j].trim()); });
      }).catch(() => {}).finally(() => {
        for (const it of part) {
          const k = lang + "\0" + it.text;
          const tr = known(lang).get(it.text);
          for (const p of waiting.get(k) || []) if (tr && lang === locale && fresh(p, shown.get(p))) put(p, tr);
          waiting.delete(k);
        }
      });
    }
  }

  window.aboutIn = aboutIn;
})();
