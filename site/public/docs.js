// Code colour: each <pre> is coloured by the language its label names (a file
// name, "Shell", "Terminal"…), or, with a label that names none, by what it
// holds. The text is read whole and painted again, so the copy buttons, which
// read textContent, copy the same bytes.
(() => {
  const sticky = (src) => new RegExp(src, "y");
  const words = (list) => sticky("(?:" + list.split(" ").join("|") + ")(?![\\w$])");
  const STR = String.raw`"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'`;
  const NUM = sticky(String.raw`-?(?:0x[\da-fA-F]+|\d[\d_]*(?:\.\d+)?(?:[eE][+-]?\d+)?)(?![\w.])`);

  // a rule: [class, sticky regex, when(state)?, then(state, text)?]; the
  // first that matches at the cursor wins, else one character goes plain
  const JS = [
    ["c", sticky(String.raw`\/\/[^\n]*|\/\*[\s\S]*?\*\/`)],
    ["p", sticky(`(?:${STR})(?=\\s*:)`)],
    ["s", sticky(`${STR}|\`(?:[^\`\\\\]|\\\\.)*\``)],
    ["k", words("async await break case catch class const continue default delete do else export extends finally for from function if import in instanceof let new of return static super switch this throw try typeof var void while yield")],
    ["n", words("true false null undefined NaN Infinity")],
    ["n", NUM],
    ["f", sticky(String.raw`[A-Za-z_$][\w$]*(?=\s*\()`)],
    ["p", sticky(String.raw`[A-Za-z_$][\w$]*(?=\s*:(?!:))`)],
    [null, sticky(String.raw`[A-Za-z_$][\w$]*`)],
  ];
  const PY = [
    ["c", sticky("#[^\\n]*")],
    ["p", sticky(`(?:${STR})(?=\\s*:)`)],
    ["s", sticky(`[rbfRBF]{0,2}(?:"""[\\s\\S]*?"""|${STR})`)],
    ["k", words("and as assert async await break class continue def del elif else except finally for from global if import in is lambda not or pass raise return try while with yield")],
    ["n", words("True False None")],
    ["n", NUM],
    ["f", sticky(String.raw`[A-Za-z_]\w*(?=\()`)],
    [null, sticky(String.raw`[A-Za-z_]\w*`)],
  ];
  const cmdAgain = (st) => { st.cmd = true; };
  const SH = [
    ["c", sticky("#[^\\n]*")],
    ["s", sticky(STR)],
    [null, sticky(String.raw`\$\(|[|;(){}]|&&`), null, cmdAgain],
    ["n", sticky(String.raw`\$(?:\{[^}\n]*\}|[A-Za-z_]\w*|[@*#?$!0-9])`)],
    ["k", words("if then else elif fi for while until do done case esac in function export local return sudo"), (st) => st.cmd],
    ["p", sticky(String.raw`[A-Za-z_][\w-]*=`)],
    ["f", sticky(String.raw`[^\s"'$|;&(){}<>\\#=][^\s"'$|;&(){}<>\\]*`), (st) => st.cmd],
    ["p", sticky(String.raw`--?[A-Za-z][\w-]*`)],
    [null, sticky(String.raw`[^\s"'$|;&(){}<>\\]+`)],
  ];
  const YAML = [
    ["c", sticky("#[^\\n]*")],
    ["p", sticky(String.raw`[\w.\/-]+(?=:(?:[ \t\n]|$))`), (st) => st.lineStart],
    ["s", sticky(STR)],
    ["n", sticky(String.raw`(?:true|false|null|yes|no|~|-?\d+(?:\.\d+)?)(?=[ \t]*(?:\n|$|[#,\]}]))`)],
    [null, sticky(String.raw`[^\s#,\[\]{}"']+`)],
  ];
  const TOML = [
    ["c", sticky("#[^\\n]*")],
    ["t", sticky(String.raw`\[\[?[^\]\n]*\]\]?`), (st) => st.lineStart],
    ["p", sticky(String.raw`[\w."-]+(?=\s*=)`), (st) => st.lineStart],
    ["s", sticky(`"""[\\s\\S]*?"""|${STR}`)],
    ["n", words("true false")],
    ["n", NUM],
    [null, sticky(String.raw`\w+`)],
  ];
  const inTag = (st) => st.tag, outTag = (st) => !st.tag;
  const HTML = [
    ["c", sticky("<!--[\\s\\S]*?-->"), outTag],
    ["t", sticky(String.raw`<[!\/]?[A-Za-z][\w-]*`), outTag, (st) => { st.tag = true; }],
    ["t", sticky(String.raw`\/?>`), inTag, (st) => { st.tag = false; }],
    ["p", sticky(String.raw`[^\s"'=<>\/]+`), inTag],
    ["s", sticky(STR), inTag],
  ];
  const MD = [
    ["c", sticky("<!--[\\s\\S]*?-->")],
    ["k", sticky(String.raw`#{1,6} [^\n]*`), (st) => st.lineStart],
    ["s", sticky(String.raw`(?<=\]\()[^)\s]+`)],
    ["s", sticky(String.raw`\x60[^\x60\n]+\x60`)],
  ];

  const byLabel = (label) => {
    const l = label.trim().toLowerCase();
    if (/^(shell|terminal|bash|zsh|sh|终端|ターミナル)$/.test(l)) return SH;
    if (l === "yaml" || /\.ya?ml$/.test(l)) return YAML;
    if (l === "toml" || /\.toml$/.test(l)) return TOML;
    if (l === "html" || /\.html?$/.test(l)) return HTML;
    if (l === "python" || /\.py$/.test(l)) return PY;
    if (l === "markdown" || /\.md\b/.test(l)) return MD;
    if (/^(javascript|typescript|json)$/.test(l) || /\.(m?js|cjs|ts|json)$/.test(l) || /^(get|post|put|patch|delete) /.test(l)) return JS;
    return null;
  };
  // a label that names no language (a hook's name, "usage result", "Output"):
  // code when it reads as JavaScript or JSON, else the plain text it shows
  const byText = (t) => (/=>|\b(?:const|let|async|await|export|function|return)\b/.test(t) || /^\s*[{[]/.test(t) ? JS : null);

  function paint(pre, rules) {
    const text = pre.textContent;
    const st = { cmd: true, tag: false, lineStart: true };
    const frag = document.createDocumentFragment();
    let plain = "";
    const flush = () => { if (plain) frag.append(plain); plain = ""; };
    for (let i = 0; i < text.length; ) {
      let hit = null;
      for (const r of rules) {
        if (r[2] && !r[2](st)) continue;
        r[1].lastIndex = i;
        const m = r[1].exec(text);
        if (m && m[0]) { hit = [r, m[0]]; break; }
      }
      if (!hit) {
        const ch = text[i++];
        plain += ch;
        if (ch === "\n") {
          st.lineStart = true;
          // a line that ends in a backslash goes on with the same command
          if (!/\\[ \t]*\n$/.test(text.slice(Math.max(0, i - 8), i))) st.cmd = true;
        } else if (!/[ \t-]/.test(ch)) st.lineStart = false; // "- key:" is a key too
        continue;
      }
      const [[cls, , , then], s] = hit;
      if (cls) { flush(); const sp = document.createElement("span"); sp.className = cls; sp.textContent = s; frag.append(sp); }
      else plain += s;
      i += s.length;
      st.lineStart = false;
      if (rules === SH && cls !== "p") st.cmd = false;
      if (then) then(st);
    }
    flush();
    pre.replaceChildren(frag);
  }

  for (const pre of document.querySelectorAll("pre")) {
    const label = pre.parentElement.querySelector(":scope > .lang");
    const rules = (label && byLabel(label.textContent)) || byText(pre.textContent);
    if (rules) paint(pre, rules);
  }
})();

// The docs' contents, language menu, search and reading position, shared by
// every language. Each page's aside.toc lists its own sections; this adds the other
// pages around them, follows the reading position, and on a phone turns the
// list into a menu under a bar that names the section being read.
(() => {
  const lang = (document.documentElement.lang || "en").slice(0, 2);
  const L = {
    en: { docs: "Docs", contents: "Contents", search: "Search", top: "Back to top" },
    zh: { docs: "文档", contents: "目录", search: "搜索", top: "回到顶部" },
    ja: { docs: "ドキュメント", contents: "目次", search: "検索", top: "トップへ戻る" },
  }[lang] || { docs: "Docs", contents: "Contents", search: "Search", top: "Back to top" };
  const clean = (p) => p.replace(/\.html$/, "").replace(/\/+$/, "") || "/";
  const el = (tag, cls, text) => {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text) e.textContent = text;
    return e;
  };

  // language menu
  const langBtn = document.querySelector("nav button.lang");
  const langs = document.getElementById("langs");
  if (langBtn && langs) {
    const langOpen = (on) => { langs.hidden = !on; langBtn.setAttribute("aria-expanded", String(on)); };
    langBtn.addEventListener("click", () => langOpen(langs.hidden));
    langs.querySelectorAll("a").forEach((a) => {
      if (a.hreflang === lang) a.setAttribute("aria-current", "true");
      a.addEventListener("click", () => { document.cookie = "lang=" + a.hreflang + "; path=/; max-age=31536000; samesite=lax"; });
    });
    document.addEventListener("click", (e) => { if (!langBtn.parentNode.contains(e.target)) langOpen(false); });
    document.addEventListener("keydown", (e) => { if (e.key === "Escape" && !e.defaultPrevented && !langs.hidden) { langOpen(false); langBtn.focus(); } });
  }

  // search: docs-search.js (the dialog and the finding) and the index load
  // the first time it is wanted, a pointer over the button already starting
  // them; / or Cmd/Ctrl+K opens it from anywhere but a field
  const mac = /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);
  let engine = null;
  const want = () => engine || (engine = new Promise((ok, no) => {
    const s = document.createElement("script");
    s.src = "/docs-search.js";
    s.onload = () => (window.docsSearch ? ok(window.docsSearch) : no(new Error("docs-search")));
    s.onerror = () => { engine = null; no(new Error("docs-search")); };
    document.head.append(s);
  }));
  const warm = () => want().then((d) => d.load()).catch(() => {});
  const openSearch = (from) => want().then((d) => d.open(from)).catch(() => {});
  const searchBtn = (cls) => {
    const b = el("button", "icon-btn search" + (cls ? " " + cls : ""));
    b.type = "button";
    b.setAttribute("aria-label", L.search);
    b.title = L.search + " (" + (mac ? "⌘K" : "Ctrl+K") + ")";
    b.setAttribute("aria-haspopup", "dialog");
    b.innerHTML = '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" aria-hidden="true"><circle cx="7" cy="7" r="4.75"/><path d="M10.5 10.5 14 14"/></svg>';
    b.addEventListener("click", () => openSearch(b));
    b.addEventListener("pointerenter", warm, { once: true });
    b.addEventListener("focus", warm, { once: true });
    return b;
  };
  const navLangs = document.querySelector("body > nav .langs");
  if (navLangs) navLangs.before(searchBtn("in-nav"));
  document.addEventListener("keydown", (e) => {
    if (e.defaultPrevented || e.isComposing) return;
    const k = e.key.toLowerCase();
    const typing = e.target.closest && e.target.closest("input, textarea, select, [contenteditable]:not([contenteditable=false])");
    if ((k === "k" && (mac ? e.metaKey : e.ctrlKey) && !e.altKey && !e.shiftKey) || (e.key === "/" && !typing && !e.metaKey && !e.ctrlKey && !e.altKey)) {
      e.preventDefault();
      openSearch(document.activeElement);
    }
  });

  // back-to-top button at bottom-right: shown only while scrolling up past
  // the top of the page, hidden while scrolling down or near top (chen on Discord)
  (() => {
    const topBtn = el("button", "back-top");
    topBtn.type = "button";
    topBtn.setAttribute("aria-label", L.top);
    topBtn.title = L.top;
    topBtn.tabIndex = -1;
    topBtn.setAttribute("aria-hidden", "true");
    topBtn.innerHTML = '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3.5 3h9M8 13.5V5.5M4.5 9 8 5.5 11.5 9"/></svg>';
    document.body.append(topBtn);
    let shown = false, prevY = scrollY, raf = 0, animRaf = 0;
    const setShown = (on) => {
      if (on === shown) return;
      shown = on;
      topBtn.classList.toggle("on", on);
      topBtn.tabIndex = on ? 0 : -1;
      topBtn.setAttribute("aria-hidden", String(!on));
    };
    const stopTop = () => {
      if (animRaf) { cancelAnimationFrame(animRaf); animRaf = 0; }
      window.__magpieScrollingTop = false;
    };
    const onUserKey = (e) => {
      if (window.__magpieScrollingTop && ["ArrowUp", "ArrowDown", "PageUp", "PageDown", "Home", "End", " "].includes(e.key)) stopTop();
    };
    for (const ev of ["wheel", "touchstart", "pointerdown"]) addEventListener(ev, stopTop, { passive: true });
    addEventListener("keydown", onUserKey, { passive: true });
    const update = () => {
      const y = scrollY;
      const anchor = window.__magpieAnchorDelta || 0;
      window.__magpieAnchorDelta = 0;
      const dy = y - prevY - anchor;
      prevY = y;
      if (y <= 160) setShown(false);
      else if (window.__magpieScrollingTop) return;
      else if (dy < -4) setShown(true);
      else if (dy > 4) setShown(false);
    };
    addEventListener("scroll", () => { if (!raf) raf = requestAnimationFrame(() => { raf = 0; update(); }); }, { passive: true });
    topBtn.addEventListener("click", () => {
      stopTop();
      const startY = scrollY;
      if (startY <= 0) return;
      const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;
      if (reduced) { scrollTo({ top: 0, behavior: "instant" }); return; }
      // Smooth eased scroll to top bounded well under 3s even on ultra-long
      // virtualized pages like the contributors wall (chen A14 on Discord).
      const dur = Math.min(2200, Math.max(320, Math.round(startY * 0.45)));
      const t0 = performance.now();
      window.__magpieScrollingTop = true;
      const step = (now) => {
        if (!window.__magpieScrollingTop) return;
        const p = Math.min(1, (now - t0) / dur);
        const eased = 1 - Math.pow(1 - p, 3);
        const target = p >= 1 ? 0 : Math.round(startY * (1 - eased));
        scrollTo({ top: target, behavior: "instant" });
        if (p < 1 && scrollY > 0) {
          animRaf = requestAnimationFrame(step);
        } else {
          scrollTo({ top: 0, behavior: "instant" });
          stopTop();
          setShown(false);
        }
      };
      animRaf = requestAnimationFrame(step);
    });
  })();

  // contents: every docs page, this one's sections under it
  const toc = document.querySelector("aside.toc");
  if (!toc) return;
  const title = toc.querySelector("p")?.textContent.trim() || document.title;
  const secs = [...toc.querySelectorAll('a[href^="#"]')];
  const here = clean(location.pathname);
  let pages = [...document.querySelectorAll('nav .links a[href^="/docs/"]')].map((a) => ({ href: a.getAttribute("href"), text: a.textContent.trim() }));
  if (!pages.some((p) => clean(p.href) === here)) pages = [{ href: here, text: title }];

  toc.id = "toc";
  toc.textContent = "";
  toc.setAttribute("aria-label", L.contents);
  toc.append(el("p", "toc-h", L.docs));
  const list = el("ol");
  for (const p of pages) {
    const li = el("li", "pg");
    const a = el("a", "", p.text);
    a.href = p.href;
    li.append(a);
    if (clean(p.href) === here) {
      li.classList.add("cur");
      a.setAttribute("aria-current", "page");
      const sub = el("div", "secs");
      sub.append(...secs);
      li.append(sub);
    }
    list.append(li);
  }
  toc.append(list);

  // the phone's bar: "Contents" and the section being read
  const bar = el("div", "toc-bar");
  bar.innerHTML = '<div class="wrap"><button type="button" aria-expanded="false" aria-controls="toc"><span class="k"></span><span class="t"></span><svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M4 6l4 4 4-4"/></svg></button></div>';
  const btn = bar.querySelector("button");
  const label = bar.querySelector(".t");
  bar.querySelector(".k").textContent = L.contents;
  label.textContent = title;
  const scrim = el("div", "toc-scrim");
  scrim.hidden = true;
  // a phone's nav has no room for another button; its bar does
  bar.querySelector(".wrap").append(searchBtn("in-bar"));
  document.querySelector("body > nav").after(bar);
  document.body.append(scrim);

  const show = (on) => {
    toc.classList.toggle("open", on);
    scrim.hidden = !on;
    btn.setAttribute("aria-expanded", String(on));
    if (on) { const cur = toc.querySelector(".secs a.on"); if (cur) keepInView(cur, true); }
  };
  btn.addEventListener("click", () => show(!toc.classList.contains("open")));
  scrim.addEventListener("click", () => show(false));
  toc.addEventListener("click", (e) => { if (e.target.closest("a")) show(false); });
  document.addEventListener("keydown", (e) => { if (e.key === "Escape" && !e.defaultPrevented && toc.classList.contains("open")) { show(false); btn.focus(); } });
  matchMedia("(min-width: 901px)").addEventListener("change", (m) => { if (m.matches) show(false); });

  // scroll the list itself, never the page, to keep the current section shown
  // (the list is sticky or fixed, so it is each link's offsetParent)
  function keepInView(a, center) {
    if (toc.scrollHeight <= toc.clientHeight) return;
    const top = a.offsetTop, bottom = top + a.offsetHeight;
    if (center) toc.scrollTop = top - toc.clientHeight / 2;
    else if (top < toc.scrollTop + 40) toc.scrollTop = top - 40;
    else if (bottom > toc.scrollTop + toc.clientHeight - 40) toc.scrollTop = bottom - toc.clientHeight + 40;
  }

  // reading position (rAF-throttled; caches metrics so scroll never calls getComputedStyle)
  const heads = secs.map((a) => document.getElementById(decodeURIComponent(a.hash.slice(1))));
  const wide = matchMedia("(min-width: 901px)");
  let pad = parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 84;
  let last = null, spyRaf = 0;
  const spy = () => {
    let i = -1;
    for (let j = 0; j < heads.length; j++) {
      const h = heads[j];
      if (h && h.getBoundingClientRect().top <= pad + 24) i = j;
    }
    if (innerHeight + scrollY >= document.documentElement.scrollHeight - 4) i = heads.length - 1;
    const on = secs[i] || null;
    if (on === last) return;
    last = on;
    for (let j = 0; j < secs.length; j++) secs[j].classList.toggle("on", secs[j] === on);
    label.textContent = on ? on.textContent : title;
    if (on && wide.matches) keepInView(on, false);
  };
  const onScroll = () => { if (!spyRaf) spyRaf = requestAnimationFrame(() => { spyRaf = 0; spy(); }); };
  const onResize = () => { pad = parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 84; onScroll(); };
  addEventListener("scroll", onScroll, { passive: true });
  addEventListener("resize", onResize, { passive: true });
  spy();
})();

// The nav's magpie wags on hover, as on the home page (bird.js).
document.head.append(Object.assign(document.createElement("script"), { src: "/bird.js", defer: true }));
