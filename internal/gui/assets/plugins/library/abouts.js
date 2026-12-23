// The market's descriptions in the GUI's language (Yi_timeL on X):
// skills.sh's, the MCP registry's, npm's and GitHub's are English. aboutIn
// shows a description as it is and, in any other language, asks magpie
// for its translation once the reader can see it, a few at a time
// (/api/library/market/translate, library.TranslateAbouts). The
// translation takes the original's place when it comes; until then, and
// when there is none (no model, a failed ask), the original stays. Only
// the text changes: the card's clamp keeps its height. With nothing picked
// in Settings › Models › Advanced › Translation, magpie asks first
// (freefcw on X: "不要擅自发起请求"): the route translates nothing and names
// the model it would use, and the page's translateAskLine says so with
// Translate (settings.TranslateOK) and Keep as written (Off).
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
  // the model the route would translate with while the user hasn't
  // answered, the paragraphs held for the answer, and the pages' lines
  let asking = null;
  const held = new Set();
  const lines = new Map();
  let answering = false;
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
    if (asking) { hold(p); return p; }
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
        if (r?.ask?.model) {
          // not answered: shown as written, asked again once it is
          for (const it of part) {
            const k = lang + "\0" + it.text;
            asked.delete(k);
            for (const p of waiting.get(k) || []) hold(p);
          }
          if (asking?.model !== r.ask.model) { asking = { model: r.ask.model }; drawLines(); }
          return;
        }
        // unanswered: these are in this language already, so there is
        // nothing to ask for them, and what others ask still stands
        if (asking && !r?.unanswered) { asking = null; drawLines(); }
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

  function hold(p) {
    if (held.size > 400) for (const x of held) if (!x.isConnected) held.delete(x);
    held.add(p);
  }

  // asked again: what was held waits no more (an answer given here, or a
  // pick in Settings)
  function again() {
    asking = null;
    drawLines();
    const ps = [...held];
    held.clear();
    for (const p of ps) {
      const s = shown.get(p);
      if (!fresh(p, s)) continue;
      asked.delete(s.lang + "\0" + s.text);
      want(p);
    }
  }

  async function answer(yes) {
    if (answering) return;
    answering = true;
    drawLines();
    try {
      if (!prefs) await loadSettings();
      await savePrefs({ ...(yes ? { translateOK: true } : { translate: "off" }) });
    } catch {}
    answering = false;
    if (yes ? prefs?.translateOK : prefs?.translate === "off") again();
    else drawLines();
  }

  // the line a page puts by its listings, one for each place (key): drawn
  // again each time it is asked for, hidden while nothing is asked
  function translateAskLine(key) {
    let l = lines.get(key);
    if (!l) lines.set(key, (l = el("div", "tr-ask")));
    drawLine(l);
    return l;
  }
  function drawLines() {
    for (const l of lines.values()) drawLine(l);
  }
  function drawLine(l) {
    l.hidden = !asking || locale === "en";
    if (l.hidden) return l.replaceChildren();
    const m = asking.model.split("/").slice(1).join("/") || asking.model;
    const b = (name, yes) => {
      const x = el("button", "link", t(name));
      x.type = "button";
      x.disabled = answering;
      x.onclick = () => answer(yes);
      return x;
    };
    l.replaceChildren(el("span", "tr-ask-q", t("Translate the descriptions into this language with {model}?", { model: m })), b("Translate", true), b("Keep as written", false));
  }

  window.aboutIn = aboutIn;
  window.translateAskLine = translateAskLine;
  window.translateAgain = again;
})();
