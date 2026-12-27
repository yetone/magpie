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
//
// The skills installed in the Library (GoldenLoaf12h on X) are asked about
// apart, over their own list (skillAskLine): one can be the user's private
// skill, so the listings' yes says nothing of them, nor theirs of the
// listings (settings.TranslateSkills). Their yes is for the provider the
// question named: when they would go to another, what was translated stays
// and the question comes again, naming it. skillAbouts asks for a whole
// list's descriptions, not only those in sight, so the list's search finds
// each by its translation too.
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
  // answered, the paragraphs as written until an answer or a pick in
  // Settings asks for them again, and the pages' lines
  let asking = null;
  // weakly: a redraw leaves its old ones behind, and one kept would keep the
  // whole list it was drawn in
  const held = new Set();
  const refs = new WeakMap();
  let room = 400, sweep = 0;
  // Off picked in this page, and how often anything was
  let off = false, picks = 0;
  const lines = new Map();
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

  // p as written
  const plain = (p, s) => {
    if (s.title) p.title = s.text;
    else if ("translated" in p.dataset) p.removeAttribute("title");
    delete p.dataset.translated;
    p.textContent = s.text;
  };

  // p shows text, the description of name; title: p's tooltip says it too
  function aboutIn(p, name, text, title) {
    text = (text || "").trim();
    const s = { name: name || "", text, title: !!title, lang: locale };
    shown.set(p, s);
    plain(p, s);
    if (locale === "en" || !text) return p;
    const tr = known(locale).get(text);
    if (tr) { put(p, tr); return p; }
    if (asking || (rested(locale, text) && !waiting.has(locale + "\0" + text))) { hold(p); return p; }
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
      if (rested(lang, s.text)) { hold(p); continue; }
      asked.set(k, Date.now());
      waiting.set(k, new Set([p]));
      items.push({ name: s.name, text: s.text });
    }
    for (let i = 0; i < items.length; i += BATCH) {
      const part = items.slice(i, i + BATCH), was = picks;
      api("library/market/translate", { lang, items: part }).then((r) => {
        const texts = Array.isArray(r?.texts) ? r.texts : [];
        if (was !== picks && (off || !texts.some(Boolean))) {
          // asked before a pick in Settings: Off shows none of it, and
          // what came with nothing is asked for again
          if (!off) for (const it of part) for (const p of waiting.get(lang + "\0" + it.text) || []) want(p);
          return;
        }
        if (r?.ask?.model) {
          // not answered: shown as written, asked again once it is
          for (const it of part) asked.delete(lang + "\0" + it.text);
          if (asking?.model !== r.ask.model) { asking = { model: r.ask.model }; drawLines(); }
          return;
        }
        // unanswered: these are in this language already, so there is
        // nothing to ask for them, and what others ask still stands
        if (asking && !r?.unanswered) { asking = null; drawLines(); }
        part.forEach((it, j) => { if (typeof texts[j] === "string" && texts[j].trim()) known(lang).set(it.text, texts[j].trim()); });
      }).catch(() => {}).finally(() => {
        for (const it of part) {
          const k = lang + "\0" + it.text;
          const tr = known(lang).get(it.text);
          for (const p of waiting.get(k) || []) {
            if (!tr) hold(p);
            else if (lang === locale && fresh(p, shown.get(p))) put(p, tr);
          }
          waiting.delete(k);
        }
      });
    }
  }

  function hold(p) {
    let r = refs.get(p);
    if (!r) refs.set(p, (r = new WeakRef(p)));
    held.add(r);
    // those a redraw left behind go, once what is being drawn is in the page
    if (held.size > room && !sweep) sweep = setTimeout(() => {
      sweep = 0;
      for (const x of held) if (!x.deref()?.isConnected) held.delete(x);
      room = Math.max(400, held.size * 2);
    });
  }

  // asked again: what was held waits no more (an answer given here, or a
  // pick in Settings). Off: what was translated is as written again, and
  // waits with the rest for a pick that turns it on
  function again() {
    asking = null;
    off = prefs?.translate === "off";
    picks++;
    asked.clear();
    drawLines();
    if (off) {
      had.clear();
      for (const p of document.querySelectorAll("[data-translated]")) {
        const s = shown.get(p);
        if (s) { plain(p, s); hold(p); }
      }
      return;
    }
    const ps = [...held].map((r) => r.deref()).filter(Boolean);
    held.clear();
    for (const p of ps) want(p);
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
  const listings = {
    q: () => asking && t("Translate the descriptions into this language with {model}?", { model: asking.model.split("/").slice(1).join("/") || asking.model }),
    said: (yes) => yes ? { translateOK: true } : { translate: "off" },
    redraw: drawLines,
    // Keep as written turns Translation off, the skills' too
    again: () => { again(); if (prefs?.translate === "off") skills.again(); },
  };
  const drawLine = (l) => question(l, listings);

  // saved is whether the settings now say what an answer said, the ones
  // kept by provider too
  const saved = (said, now) => Object.entries(said).every(([k, v]) => v && typeof v === "object" ? saved(v, now?.[k]) : now?.[k] === v);

  // question draws w's question into the line l: q, its words, or nothing
  // while there is nothing to ask; said, the setting an answer saves.
  // Both answers wait while one is being saved, and one that couldn't be
  // saved leaves the question there
  function question(l, w) {
    const q = locale !== "en" && w.q();
    l.hidden = !q;
    if (!q) return l.replaceChildren();
    const b = (name, yes) => {
      const x = el("button", "link", t(name));
      x.type = "button";
      x.disabled = !!w.answering;
      x.onclick = async () => {
        if (w.answering) return;
        w.answering = true;
        w.redraw();
        const said = w.said(yes);
        try {
          if (!prefs) await loadSettings();
          await savePrefs(said);
        } catch {}
        w.answering = false;
        if (saved(said, prefs)) w.again();
        else w.redraw();
      };
      return x;
    };
    l.replaceChildren(el("span", "tr-ask-q", q), b("Translate", true), b("Keep as written", false));
  }

  // ---------- the installed skills' ----------

  const skills = (() => {
    // by locale, apart from the listings': a translation the listings'
    // yes brought isn't shown here before this question's own
    let had = new Map();
    // when each text came back without one, and until when the list rests
    // after an ask that failed
    const missed = new Map();
    let restUntil = 0;
    // the list's descriptions, in its order; come: told when translations
    // came or went
    let list = [], come = null, running = false, wanted = false;
    // counts the answers: what was asked before one says nothing after it
    let turn = 0;
    // by text, each place showing it and how it is drawn there
    const places = new Map();
    const textOf = new WeakMap();
    // the question: the model and provider it names; kept, what another
    // provider translated is shown beside it
    let asking = null;
    let line = null;
    const known = () => { let m = had.get(locale); if (!m) had.set(locale, (m = new Map())); return m; };
    const of = (text) => locale === "en" ? "" : known().get((text || "").trim()) || "";
    const due = (text) => !of(text) && !(Date.now() - (missed.get(locale + "\0" + text) || 0) < ASK_AGAIN);

    const paint = (text) => {
      const s = places.get(text);
      if (!s) return;
      const tr = of(text);
      for (const [p, draw] of s) draw(p, tr);
    };
    // p shows text through draw(p, translation or ""), again when it comes
    // or goes
    function place(p, text, draw) {
      text = (text || "").trim();
      places.get(textOf.get(p))?.delete(p);
      textOf.set(p, text);
      if (text) {
        let s = places.get(text);
        if (!s) places.set(text, (s = new Map()));
        s.set(p, draw);
      }
      draw(p, of(text));
      return p;
    }

    // texts are the list's descriptions: those not translated yet are
    // asked for in its order, a batch after another, behind the page.
    // Nothing is asked again while a first question stands, nor for a
    // while after an ask that failed
    function all(texts, onCome) {
      for (const [text, s] of places) {
        for (const p of s.keys()) if (!p.isConnected) s.delete(p);
        if (!s.size) places.delete(text);
      }
      list = [...new Set(texts.map((x) => (x || "").trim()).filter(Boolean))];
      come = onCome;
      run();
    }
    async function run() {
      wanted = true;
      if (running) return;
      running = true;
      try {
        while (wanted) {
          wanted = false;
          await pass();
        }
      } finally { running = false; }
    }
    async function pass() {
      while (locale !== "en" && !(asking && !asking.kept) && Date.now() >= restUntil && !wanted) {
        const lang = locale, was = turn, part = list.filter(due).slice(0, BATCH);
        if (!part.length) return;
        let r = null;
        try { r = await api("library/market/translate", { lang, installed: true, items: part.map((text) => ({ text })) }); } catch {}
        // answered, or Translation changed, while it was asked
        if (was !== turn) continue;
        if (r?.ask?.model) {
          const a = { ...r.ask, kept: !!r.kept };
          if (asking?.model !== a.model || asking.kept !== a.kept) { asking = a; redraw(); }
          if (!a.kept) { if (known().size) forget(); return; }
        } else if (asking && r && !r.unanswered) { asking = null; redraw(); }
        const m = had.get(lang) || had.set(lang, new Map()).get(lang);
        let n = 0;
        part.forEach((text, i) => {
          const tr = typeof r?.texts?.[i] === "string" ? r.texts[i].trim() : "";
          if (tr) { m.set(text, tr); n++; }
          else missed.set(lang + "\0" + text, Date.now());
        });
        if (r?.off) forget();
        if (!r || r.off || r.failed) restUntil = Date.now() + ASK_AGAIN;
        if (n && lang === locale) {
          part.forEach(paint);
          come?.();
        }
      }
    }
    // back to as written
    function forget() {
      had = new Map();
      for (const text of places.keys()) paint(text);
      come?.();
    }
    // the answer, or Translation's pick, changed: asked anew. stay: what is
    // shown stays meanwhile
    function again(stay) {
      turn++;
      asking = null;
      restUntil = 0;
      missed.clear();
      redraw();
      if (!stay) forget();
      run();
    }
    const w = {
      q: () => asking && t("Translate these skills' descriptions into this language? Only the descriptions are sent, to {model}.", { model: [asking.name || asking.model, asking.provider].filter(Boolean).join(" · ") }),
      said: (yes) => ({ translateSkills: { [asking.to]: yes ? "yes" : "no" } }),
      redraw: () => redraw(),
      again: () => again(true),
    };
    function redraw() { if (line) question(line, w); }
    return { of, place, all, again, line: () => { line ||= el("div", "tr-ask"); redraw(); return line; } };
  })();

  window.aboutIn = aboutIn;
  window.translateAskLine = translateAskLine;
  window.translateAgain = () => { again(); skills.again(); };
  window.translateSaid = said;
  // an installed skill's description: skillAbouts(texts, came) the list's,
  // skillAboutPut(p, text, draw) one place of it, skillAboutOf(text) its
  // translation or "", skillAskLine() the question, skillAboutsAgain once
  // the answer changed in Settings
  window.skillAbouts = skills.all;
  window.skillAboutPut = skills.place;
  window.skillAboutOf = skills.of;
  window.skillAskLine = skills.line;
  window.skillAboutsAgain = () => skills.again();
})();
