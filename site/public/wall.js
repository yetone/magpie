// The contributors page's virtualized table, finder and row links.
// credits.mjs renderWallHead puts the finder (hidden) and the first 30 rows
// in the page's HTML; this shows the finder, fetches /contributors/wall.json
// and upgrades .cw-wrap into an O(1)-DOM windowed table (~25 visible rows
// mounted at a time instead of ~82,000 DOM nodes) with Fenwick-tree variable
// row heights, zero-jump upward scroll anchoring, <2ms filtering and lazy
// <details> expansion via /contributors/c/<id>.json.
//
// When the page carries the full static table (?all=1, or without wall.json),
// the same finder and hash rules run against the static rows.
//
// A link to a row (#lijiho96940561) lands on it; one written in another
// case or to an X/Discord account of a row filed under its GitHub login is
// sent to that row's own id.
(function () {
  function norm(s) {
    return String(s == null ? "" : s).normalize("NFKC").trim().replace(/^@+/, "").trim().toLowerCase();
  }
  // keys are what a row is found by, normalised; q as typed
  function matches(keys, q) {
    q = norm(q);
    if (!q) return true;
    for (const k of keys) if (k.includes(q)) return true;
    return false;
  }
  function rowKeys(name, also) {
    return [norm(name)].concat(String(also || "").split(/\s+/).filter(Boolean).map(norm));
  }
  if (typeof module === "object" && module.exports) module.exports = { norm, matches, rowKeys };
  if (typeof document === "undefined") return;

  const box = document.querySelector(".cw-find");
  const wrap = document.querySelector(".cw-wrap");
  if (!box || !wrap) return;
  const input = box.querySelector("input");
  const count = box.querySelector(".cw-n");

  const LANG = (wrap.dataset.lang || document.documentElement.lang || "en").slice(0, 2);
  const CARD = { zh: "贡献卡", ja: "カード" }[LANG] || "Card";
  const BIRD = { zh: "鸟里的位置", ja: "鳥の中の位置" }[LANG] || "In the bird";
  const MORE_TPL = wrap.dataset.more || ({ zh: "还有 {n} 项", ja: "ほか {n} 件" }[LANG] || "{n} more");
  const COUNT_ONE = wrap.dataset.c1 || ({ zh: "1 项改动", ja: "1 件の変更" }[LANG] || "1 change");
  const COUNT_MANY = wrap.dataset.cm || ({ zh: "{n} 项改动", ja: "{n} 件の変更" }[LANG] || "{n} changes");
  const NPM_NAME = /^(?:@[a-z0-9][\w.-]*\/)?[a-z0-9][\w.-]*$/;
  const initial = (name) => (String(name).match(/[\p{L}\p{N}]/u) || ["?"])[0].toUpperCase();
  const scrollPad = () => parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 84;

  // Remember broken avatar URLs so scrolling back never re-fetches 404s.
  const badPics = new Set();
  document.addEventListener("error", (e) => {
    const t = e.target;
    if (t instanceof HTMLImageElement && t.classList.contains("cw-av") && t.src) badPics.add(t.src);
  }, true);

  // withBird: a row a search narrowed to or a link landed on, which gets
  // "In the bird" too (a row pointed at gets the card only, so it keeps its height)
  function card(tr, withBird) {
    if (!tr || !tr.id) return;
    const via = tr.querySelector(".cw-via");
    if (via && !tr.dataset.card) {
      tr.dataset.card = "1";
      const a = document.createElement("a");
      a.className = "cw-card";
      a.href = "/c/" + encodeURIComponent(tr.id);
      a.textContent = CARD;
      via.after(a);
    }
    if (withBird) { tr.dataset.bird = "1"; inBird(tr); }
  }
  // "In the bird": the replay above (contributors-replay.js, window.magpieBird)
  // jumps to its end and makes the row's face glow; a click on the row's
  // empty space does the same once a name has been searched for
  const bird = () => (window.magpieBird && typeof window.magpieBird.has === "function" ? window.magpieBird : null);
  function inBird(tr) {
    if (tr.querySelector(".cw-bird") || !bird() || !bird().has(tr.id)) return;
    const b = document.createElement("button");
    b.type = "button";
    b.className = "cw-bird";
    b.textContent = BIRD;
    const a = tr.querySelector(".cw-card") || tr.querySelector(".cw-via");
    if (a) { a.after(b); return; }
    // a row with no platform line has no card link either: its own line
    const info = tr.querySelector(".cw-who > div");
    if (!info) return;
    b.classList.add("cw-alone");
    info.append(document.createElement("br"), b);
  }
  // the replay can be ready after the rows that want it were drawn
  document.addEventListener("magpie:bird", () => wrap.querySelectorAll("tr[data-bird]").forEach((tr) => {
    inBird(tr);
    if (onRowHeightChange) onRowHeightChange(tr);
  }));
  wrap.addEventListener("click", (e) => {
    const tr = rowOf(e);
    if (!tr || !tr.id || !bird()) return;
    if (e.target.closest(".cw-bird")) { bird().show(tr.id); return; }
    if (!norm(input.value) || e.target.closest("a, button, summary, details, input")) return;
    const sel = getSelection();
    if (sel && !sel.isCollapsed) return;
    if (bird().has(tr.id)) bird().show(tr.id);
  });
  const rowOf = (e) => e.target && e.target.closest && e.target.closest(".cw-wrap tbody tr");
  wrap.addEventListener("pointerover", (e) => card(rowOf(e)));
  wrap.addEventListener("focusin", (e) => card(rowOf(e)));

  // Lazy-load collapsed <details> items from /contributors/c/<id>.json on toggle.
  const moreCache = new Map();
  const expanded = new Set();
  let onRowHeightChange = null;

  function buildLineLi(href, codeText, text) {
    const li = document.createElement("li");
    const a = document.createElement("a");
    a.href = href;
    const code = document.createElement("code");
    code.textContent = codeText;
    a.append(code);
    li.append(a, " " + text);
    return li;
  }

  function populateDetails(details, id, lines) {
    const ns = details.querySelector("noscript");
    if (ns) ns.remove();
    const old = details.querySelector("ul, .cw-more-link");
    if (old) old.remove();
    if (lines && lines.length) {
      const ul = document.createElement("ul");
      const frag = document.createDocumentFragment();
      for (const l of lines) frag.append(buildLineLi(l.href, l.v, l.t));
      ul.append(frag);
      details.append(ul);
    } else {
      const p = document.createElement("p");
      p.className = "cw-more-link";
      const a = document.createElement("a");
      a.href = "/c/" + encodeURIComponent(id);
      a.textContent = CARD + " →";
      p.append(a);
      details.append(p);
    }
    details.dataset.loaded = "1";
  }

  function loadMore(details, tr) {
    const id = tr && tr.id;
    if (!id || details.dataset.loaded || details.dataset.loading) return;
    const cached = moreCache.get(id);
    if (Array.isArray(cached)) {
      populateDetails(details, id, cached);
      if (onRowHeightChange) onRowHeightChange(tr);
      return;
    }
    details.dataset.loading = "1";
    const req = cached || fetch("/contributors/c/" + encodeURIComponent(id) + ".json")
      .then((r) => (r.ok ? r.json() : null))
      .then((c) => (c && Array.isArray(c.lines) ? c.lines.slice(3) : null))
      .catch(() => null);
    moreCache.set(id, req);
    req.then((lines) => {
      if (lines) moreCache.set(id, lines);
      else moreCache.delete(id);
      delete details.dataset.loading;
      if (!details.isConnected) return;
      populateDetails(details, id, lines);
      if (onRowHeightChange) onRowHeightChange(tr);
    });
  }

  wrap.addEventListener("toggle", (e) => {
    const d = e.target;
    if (!(d instanceof HTMLDetailsElement)) return;
    const tr = d.closest("tr");
    if (!tr || !tr.id) return;
    if (d.open) {
      expanded.add(tr.id);
      if (d.dataset.more) loadMore(d, tr);
    } else {
      expanded.delete(tr.id);
    }
    if (onRowHeightChange) onRowHeightChange(tr);
  }, true);

  function avatar48(gh, xpic) {
    if (gh) return "https://avatars.githubusercontent.com/" + encodeURIComponent(gh) + "?s=48";
    if (xpic) return "https://pbs.twimg.com/profile_images/" + xpic.split("/").map(encodeURIComponent).join("/");
    return "";
  }

  function markRelease(v, plugins) {
    const m = String(v).match(/^([A-Za-z0-9][\w.-]*)@(\d[\w.+-]*)$/);
    if (!m) return { href: "https://github.com/yetone/magpie-releases/releases/tag/v" + encodeURIComponent(v), text: "v" + v };
    const p = m[1], ver = m[2];
    const npm = plugins && Object.prototype.hasOwnProperty.call(plugins, p) && NPM_NAME.test(plugins[p]) ? plugins[p] : "";
    const href = npm
      ? "https://www.npmjs.com/package/" + npm + "/v/" + encodeURIComponent(ver)
      : "https://github.com/magpie-community/plugins/tree/main/packages/" + encodeURIComponent(p);
    return { href, text: p + " " + ver };
  }

  // --- Virtualized mode (default, backed by /contributors/wall.json) ---
  function startVirtual(data) {
    const rows = data.r || [];
    const N = rows.length;
    if (!N) return false;
    const plugins = data.p || {};
    const vias = data.v || [""];
    const langIdx = LANG === "zh" ? 1 : LANG === "ja" ? 2 : 0;
    const titles = (data.t && (data.t[langIdx] || data.t[0])) || [];

    const idToIdx = new Map();
    const exactKeyToIdx = new Map();
    const keyList = new Array(N);
    const allIndices = new Int32Array(N);
    for (let i = 0; i < N; i++) {
      const r = rows[i];
      const id = r[0];
      allIndices[i] = i;
      idToIdx.set(id, i);
      const ks = rowKeys(r[1], r[8]);
      keyList[i] = ks;
      for (const k of ks) if (k && !exactKeyToIdx.has(k)) exactKeyToIdx.set(k, i);
      if (!exactKeyToIdx.has(id)) exactKeyToIdx.set(id, i);
    }

    // Grab the existing header cells before replacing .cw-wrap's contents
    const origThs = wrap.querySelectorAll("thead th");
    const th0 = origThs[0] ? origThs[0].textContent : "";
    const th1 = origThs[1] ? origThs[1].textContent : "";

    wrap.classList.add("cw-virt");
    wrap.textContent = "";

    const headTable = document.createElement("table");
    headTable.className = "cw cw-head";
    headTable.innerHTML = '<colgroup><col class="cw-c1"><col></colgroup><thead><tr><th></th><th></th></tr></thead>';
    headTable.querySelectorAll("th")[0].textContent = th0;
    headTable.querySelectorAll("th")[1].textContent = th1;

    const stage = document.createElement("div");
    stage.className = "cw-stage";

    const listTable = document.createElement("table");
    listTable.className = "cw cw-list";
    listTable.innerHTML = '<colgroup><col class="cw-c1"><col></colgroup><tbody></tbody>';
    const tbody = listTable.tBodies[0];

    stage.append(listTable);
    wrap.append(headTable, stage);

    let view = allIndices;
    let M = N;
    let narrow = wrap.clientWidth > 0 && wrap.clientWidth <= 600;
    let curW = wrap.clientWidth || 0;
    let headH = headTable.offsetHeight || 42;
    const heights = new Float32Array(N); // 0 = unmeasured at curW
    const dirtyRows = new Set();

    // Visual width in approximate ASCII columns (CJK/wide glyphs count ~1.8x)
    const visCols = (s) => {
      let w = 0;
      for (let i = 0; i < s.length; i++) w += s.charCodeAt(i) > 0x2e7f ? 1.8 : 1;
      return w;
    };
    const estH = (rowIdx) => {
      const r = rows[rowIdx];
      const name = r[1] || "", viaIdx = r[5], n = r[6], ti = r[7], items = r[9] || [];
      const title = ti >= 0 ? (titles[ti] || "") : "";
      const w = curW || (narrow ? 360 : 820);
      // Left column (.cw-c1: 13em desktop, 9.5em mobile) minus avatar + padding
      const leftCols = narrow ? 10 : 16;
      let leftLines = Math.max(1, Math.ceil((visCols(name) + (n ? String(n).length + 2 : 0)) / leftCols));
      if (title) leftLines += Math.max(1, Math.ceil(visCols(title) / (leftCols + 2)));
      const leftH = leftLines * 21 + (viaIdx > 0 ? 20 : 0);
      // Right column: remaining table width minus cell padding
      const rightPx = Math.max(140, w - (narrow ? 148 : 206));
      const rightCols = Math.max(16, rightPx / 7.6);
      let rightH = 0;
      for (let j = 0; j < items.length; j++) {
        const ver = items[j][0] || "", txt = items[j][1] || "";
        const lines = Math.max(1, Math.ceil((ver.length + 3 + visCols(txt)) / rightCols));
        rightH += lines * 21 + (j + 1 < items.length ? 4 : 0);
      }
      if (n > items.length) rightH += 24;
      return Math.round(21 + Math.max(leftH, rightH));
    };
    const rowH = (rowIdx) => heights[rowIdx] || estH(rowIdx);

    // Fenwick tree over view[0..M-1]
    let bit = new Float64Array(N + 1);
    let totalH = 0;
    function rebuildBit() {
      if (bit.length < M + 1) bit = new Float64Array(M + 1);
      else bit.fill(0, 0, M + 1);
      totalH = 0;
      for (let i = 1; i <= M; i++) {
        const h = rowH(view[i - 1]);
        totalH += h;
        bit[i] += h;
        const j = i + (i & -i);
        if (j <= M) bit[j] += bit[i];
      }
    }
    function addBit(idx0, delta) {
      totalH += delta;
      for (let i = idx0 + 1; i <= M; i += i & -i) bit[i] += delta;
    }
    function prefixBit(cnt) {
      let s = 0;
      for (let i = Math.min(cnt, M); i > 0; i -= i & -i) s += bit[i];
      return s;
    }
    function findBit(y) {
      if (y <= 0 || M === 0) return 0;
      let idx = 0, acc = 0;
      let step = 1;
      while ((step << 1) <= M) step <<= 1;
      for (; step > 0; step >>= 1) {
        const next = idx + step;
        if (next <= M && acc + bit[next] <= y) {
          idx = next;
          acc += bit[next];
        }
      }
      return idx;
    }

    let targetId = "";
    let mounted = new Map(); // viewPos -> tr
    let curStart = 0, curEnd = 0;
    let mountedTop = 0, mountedBot = 0;
    let stageHPx = -1, listTopPx = -1;
    let lastEl = null;

    // Exact-pixel stage sizing: scrollHeight equals stageH regardless of whether
    // currently mounted rows differ from estimates (zero drift during drag).
    function setStage(stageH, topH) {
      const h = Math.max(0, Math.round(stageH));
      const t = Math.max(0, Math.round(topH));
      if (h !== stageHPx) { stageHPx = h; stage.style.height = h + "px"; }
      if (t !== listTopPx) { listTopPx = t; listTable.style.top = t + "px"; }
    }

    function buildTr(rowIdx, isLast, showCard) {
      const r = rows[rowIdx];
      const id = r[0], name = r[1], gh = r[2], x = r[3], xpic = r[4], viaIdx = r[5], n = r[6], ti = r[7], keys = r[8], items = r[9];
      const tr = document.createElement("tr");
      tr.id = id;
      if (keys) tr.dataset.k = keys;
      if (isLast) tr.classList.add("cw-last");
      if (id === targetId) tr.classList.add("cw-target");

      const td0 = document.createElement("td");
      const who = document.createElement("div");
      who.className = "cw-who";
      const src = avatar48(gh, xpic);
      let pic;
      if (src && !badPics.has(src)) {
        pic = document.createElement("img");
        pic.className = "cw-av";
        pic.src = src;
        pic.alt = "";
        pic.width = 24;
        pic.height = 24;
        pic.loading = "lazy";
        pic.decoding = "async";
        pic.referrerPolicy = "no-referrer";
        pic.dataset.i = initial(name);
      } else {
        pic = document.createElement("span");
        pic.className = "cw-av";
        pic.setAttribute("aria-hidden", "true");
        pic.textContent = initial(name);
      }

      const info = document.createElement("div");
      const b = document.createElement("b");
      if (gh || x) {
        const a = document.createElement("a");
        a.href = gh ? "https://github.com/" + encodeURIComponent(gh) : "https://x.com/" + encodeURIComponent(x);
        a.textContent = name;
        b.append(a);
      } else {
        b.textContent = name;
      }
      info.append(b);
      if (n) {
        const sp = document.createElement("span");
        sp.className = "cw-count";
        sp.title = n === 1 ? COUNT_ONE : COUNT_MANY.replace("{n}", String(n));
        sp.textContent = String(n);
        info.append(" ", sp);
      }
      const title = ti >= 0 ? titles[ti] : "";
      if (title) {
        const st = document.createElement("span");
        st.className = "cw-t";
        st.textContent = title;
        info.append(document.createElement("br"), st);
      }
      const viaText = vias[viaIdx] || "";
      if (viaText) {
        const sv = document.createElement("span");
        sv.className = "cw-via";
        sv.textContent = viaText;
        info.append(document.createElement("br"), sv);
      }
      who.append(pic, info);
      td0.append(who);

      const td1 = document.createElement("td");
      const ul = document.createElement("ul");
      for (let j = 0; j < items.length; j++) {
        const mk = markRelease(items[j][0], plugins);
        ul.append(buildLineLi(mk.href, mk.text, items[j][1]));
      }
      td1.append(ul);
      if (n > items.length) {
        const restN = n - items.length;
        const det = document.createElement("details");
        det.dataset.more = String(restN);
        const sum = document.createElement("summary");
        sum.textContent = MORE_TPL.replace("{n}", String(restN));
        det.append(sum);
        if (expanded.has(id)) {
          det.open = true;
          const cached = moreCache.get(id);
          if (Array.isArray(cached)) populateDetails(det, id, cached);
          else loadMore(det, tr);
        }
        td1.append(det);
      }

      tr.append(td0, td1);
      if (showCard || id === targetId) card(tr, true);
      return tr;
    }

    function clearMounted() {
      tbody.textContent = "";
      mounted.clear();
      curStart = 0;
      curEnd = 0;
      mountedTop = 0;
      mountedBot = 0;
      lastEl = null;
    }

    // The scroll bar's thumb held (chen on Discord B8 + B19-4: dragging a
    // short thumb on a ~450,000px list drifted off the pointer whenever
    // scrollHeight changed mid-drag, especially on macOS overlay scrollbars
    // where clientWidth === innerWidth and a 250ms idle timer or 400ms wheel
    // lockout dropped the height lock). While held:
    // - stage.style.height is locked to exact pixel `held` (0px drift);
    // - row offsetHeight measurements & Fenwick mutations are skipped (120fps);
    // - scroll position maps proportionally across totalH so 0%..100% covers
    //   every row without leaving blank space at the bottom;
    // - held stays locked across pauses while dragging, releasing only on
    //   pointerup/mouseup/blur, pointermove with no button held, or a new
    //   wheel/touch/key gesture, anchoring the visible top row on release.
    let held = null;
    const curStageH = () => (held === null ? totalH : held);
    const take = () => {
      if (held === null) {
        held = totalH;
        stage.classList.add("cw-dragging");
      }
    };
    const letGo = () => {
      if (held === null) return;
      const y0 = scrollPad();
      let anchorTr = null, anchorBefore = 0;
      for (let k = curStart; k < curEnd; k++) {
        const tr = mounted.get(k);
        if (!tr) continue;
        const r = tr.getBoundingClientRect();
        if (r.bottom > y0) { anchorTr = tr; anchorBefore = r.top; break; }
      }
      held = null;
      stage.classList.remove("cw-dragging");
      sync(false);
      if (anchorTr && anchorTr.isConnected) {
        const wantTop = Math.round(anchorBefore);
        const step = Math.round(anchorTr.getBoundingClientRect().top) - wantTop;
        if (step !== 0) {
          ownAt = performance.now();
          window.scrollBy(0, step);
          lastScrollY = window.scrollY;
          sync(false);
          if (anchorTr.isConnected) {
            const step2 = Math.round(anchorTr.getBoundingClientRect().top) - wantTop;
            if (step2 !== 0) {
              ownAt = performance.now();
              window.scrollBy(0, step2);
              lastScrollY = window.scrollY;
            }
          }
        }
      }
    };
    const doc = document.documentElement;
    let ownAt = -1e9, pressed = false;
    let lastWheelAt = -1e9, lastWheelDelta = 0, lastScrollY = window.scrollY;
    // Detect both classic scrollbars (clientX >= clientWidth) and macOS
    // overlay scrollbars (right ~20px edge).
    addEventListener("pointerdown", (e) => {
      if (e.target === doc && (e.clientX >= doc.clientWidth || e.clientY >= doc.clientHeight || window.innerWidth - e.clientX <= 20)) {
        pressed = true;
        take();
      }
    }, { capture: true, passive: true });
    for (const ev of ["pointerup", "mouseup", "pointercancel", "blur"]) addEventListener(ev, () => {
      if (pressed || held !== null) {
        pressed = false;
        letGo();
      }
    }, { capture: true, passive: true });
    // WebKit synthesizes stationary pointermove events (~100ms after scroll) to
    // update :hover; require actual pointer coordinates movement inside the
    // viewport so pausing mid-drag on a WebKit/macOS overlay scrollbar never
    // drops the height lock.
    let lastPtrX = NaN, lastPtrY = NaN;
    addEventListener("pointermove", (e) => {
      const moved = !Number.isNaN(lastPtrX) && (e.clientX !== lastPtrX || e.clientY !== lastPtrY);
      lastPtrX = e.clientX;
      lastPtrY = e.clientY;
      if (!pressed && held !== null && (e.buttons & 1) === 0 && moved && e.clientX < doc.clientWidth - 20) letGo();
    }, { capture: true, passive: true });

    function sync(allowAnchor, forceCenterIdx) {
      if (wrap.hidden || M === 0) {
        clearMounted();
        setStage(0, 0);
        return;
      }
      const stageRect = stage.getBoundingClientRect();
      const vh = window.innerHeight || 800;
      const y0 = scrollPad();
      const overscan = held !== null ? Math.max(400, Math.round(vh * 0.6)) : Math.max(900, Math.round(vh * 1.1));
      const stageH = curStageH();
      let start, end;
      let atDragBottom = false;
      if (forceCenterIdx != null) {
        start = Math.max(0, forceCenterIdx - 8);
        end = Math.min(M, forceCenterIdx + 18);
      } else {
        const relTop = -stageRect.top;
        const relBot = relTop + vh;
        const mapTop = held !== null && stageH > vh && totalH > vh
          ? Math.max(0, Math.min(1, relTop / (stageH - vh))) * (totalH - vh)
          : relTop;
        const mapBot = mapTop + vh;
        atDragBottom = held !== null && relBot >= stageH - 2;
        start = Math.max(0, Math.min(M - 1, findBit(Math.max(0, mapTop - overscan))));
        end = Math.min(M, findBit(Math.max(0, mapBot + overscan)) + 1);
        if (mapBot + overscan >= totalH || atDragBottom) {
          end = M;
          if (start > M - 12) start = Math.max(0, M - 12);
        }
        if (end <= start) end = Math.min(M, start + 1);
      }

      // Capture an already-mounted visible row before mutating DOM so
      // upward wheel scroll height refinements keep the exact pixel on screen
      // in both Chromium and WebKit without double-correcting.
      let anchorTr = null, anchorBefore = 0;
      if (allowAnchor && !window.__magpieScrollingTop && held === null && curEnd > curStart) {
        const lo = Math.max(start, curStart), hi = Math.min(end, curEnd);
        for (let k = lo; k < hi; k++) {
          const tr = mounted.get(k);
          if (!tr) continue;
          const r = tr.getBoundingClientRect();
          if (r.bottom > y0) { anchorTr = tr; anchorBefore = r.top; break; }
        }
      }

      const showCards = M <= 50 && !!norm(input.value);
      if (curEnd <= curStart || curEnd <= start || curStart >= end) {
        clearMounted();
        const frag = document.createDocumentFragment();
        for (let k = start; k < end; k++) {
          const tr = buildTr(view[k], k === M - 1, showCards);
          mounted.set(k, tr);
          frag.append(tr);
        }
        tbody.append(frag);
      } else {
        for (let k = curStart; k < start; k++) {
          const tr = mounted.get(k);
          if (tr) { tr.remove(); mounted.delete(k); }
        }
        for (let k = end; k < curEnd; k++) {
          const tr = mounted.get(k);
          if (tr) { tr.remove(); mounted.delete(k); }
        }
        if (start < curStart) {
          const frag = document.createDocumentFragment();
          for (let k = start; k < curStart; k++) {
            const tr = buildTr(view[k], k === M - 1, showCards);
            mounted.set(k, tr);
            frag.append(tr);
          }
          tbody.insertBefore(frag, tbody.firstChild);
        }
        if (end > curEnd) {
          const frag = document.createDocumentFragment();
          for (let k = curEnd; k < end; k++) {
            const tr = buildTr(view[k], k === M - 1, showCards);
            mounted.set(k, tr);
            frag.append(tr);
          }
          tbody.append(frag);
        }
      }
      curStart = start;
      curEnd = end;

      const wantLast = mounted.get(M - 1) || null;
      if (lastEl !== wantLast) {
        if (lastEl) lastEl.classList.remove("cw-last");
        if (wantLast) wantLast.classList.add("cw-last");
        lastEl = wantLast;
      }

      const rawTop = prefixBit(start);
      const rawEnd = prefixBit(end);
      if (held !== null) {
        const relTop = -stageRect.top;
        let topPx;
        if (atDragBottom) {
          topPx = Math.max(0, stageH - (rawEnd - rawTop));
        } else if (stageH > vh && totalH > vh) {
          const ratio = Math.max(0, Math.min(1, relTop / (stageH - vh)));
          const mapTop = ratio * (totalH - vh);
          topPx = Math.max(0, Math.min(Math.max(0, stageH - vh), relTop - (mapTop - rawTop)));
        } else {
          topPx = rawTop;
        }
        mountedTop = topPx;
        mountedBot = topPx + (rawEnd - rawTop);
        setStage(stageH, topPx);
        return;
      }

      mountedTop = rawTop;
      mountedBot = rawEnd;
      setStage(totalH, rawTop);

      // Single batched height read pass for newly mounted / dirty rows
      let changed = false;
      for (let k = start; k < end; k++) {
        const ri = view[k];
        if (heights[ri] && !dirtyRows.has(ri)) continue;
        const tr = mounted.get(k);
        if (!tr) continue;
        const measured = tr.offsetHeight;
        if (measured > 0) {
          const prev = heights[ri] || estH(ri);
          heights[ri] = measured;
          dirtyRows.delete(ri);
          const diff = measured - prev;
          if (Math.abs(diff) >= 0.5) {
            addBit(k, diff);
            changed = true;
          }
        }
      }
      if (changed) {
        mountedTop = prefixBit(start);
        mountedBot = prefixBit(end);
        setStage(totalH, mountedTop);
      }
      if (anchorTr && anchorTr.isConnected) {
        const delta = anchorTr.getBoundingClientRect().top - anchorBefore;
        if (Math.abs(delta) >= 0.5) {
          const step = Math.round(delta);
          window.__magpieAnchorDelta = (window.__magpieAnchorDelta || 0) + step;
          ownAt = performance.now();
          window.scrollBy(0, step);
          lastScrollY = window.scrollY;
        }
      }
    }

    const applyRowHeight = (tr) => {
      if (!tr || !tr.id || !tr.isConnected) return;
      const ri = idToIdx.get(tr.id);
      if (ri === undefined) return;
      const vp = view === allIndices ? ri : view.indexOf(ri);
      if (vp < 0) return;
      const measured = tr.offsetHeight;
      if (measured > 0) {
        const prev = heights[ri] || estH(ri);
        heights[ri] = measured;
        dirtyRows.delete(ri);
        const diff = measured - prev;
        if (Math.abs(diff) >= 0.5) {
          addBit(vp, diff);
          mountedTop = prefixBit(curStart);
          mountedBot = prefixBit(curEnd);
          setStage(curStageH(), mountedTop);
        }
      }
    };

    onRowHeightChange = (tr) => {
      if (!tr || !tr.id) return;
      const ri = idToIdx.get(tr.id);
      if (ri === undefined) return;
      dirtyRows.add(ri);
      applyRowHeight(tr);
      sync(false);
      requestAnimationFrame(() => {
        if (tr.isConnected) {
          applyRowHeight(tr);
          sync(false);
        } else if (dirtyRows.has(ri)) {
          // Row scrolled out before rAF after collapsing <details>: restore estimate
          const prev = heights[ri] || estH(ri);
          const next = estH(ri);
          heights[ri] = 0;
          dirtyRows.delete(ri);
          const vp = view === allIndices ? ri : view.indexOf(ri);
          if (vp >= 0 && Math.abs(next - prev) >= 0.5) {
            addBit(vp, next - prev);
            mountedTop = prefixBit(curStart);
            mountedBot = prefixBit(curEnd);
            setStage(curStageH(), mountedTop);
            sync(false);
          }
        }
      });
    };

    function run() {
      const q = norm(input.value);
      if (!q) {
        view = allIndices;
      } else {
        const out = [];
        for (let i = 0; i < N; i++) if (matches(keyList[i], q)) out.push(i);
        view = out;
      }
      M = view.length;
      wrap.hidden = M === 0;
      count.textContent = q ? (M === 1 ? box.dataset.one : box.dataset.many.replace("{n}", String(M))) : "";
      held = null;
      stage.classList.remove("cw-dragging");
      clearMounted();
      rebuildBit();
      sync(false);
    }

    // Upward scroll anchoring keeps wheel/touch/keyboard scrolling rock-steady
    // when unmeasured rows above the viewport resolve, but never runs during a
    // scrollbar thumb drag.
    const markGesture = (delta) => {
      lastWheelAt = performance.now();
      lastWheelDelta = Math.max(0, Math.abs(delta || 0));
      if (!pressed && held !== null) letGo();
    };
    addEventListener("wheel", (e) => markGesture(e.deltaY), { passive: true });
    addEventListener("touchstart", () => markGesture(120), { passive: true });
    addEventListener("touchmove", () => markGesture(120), { passive: true });
    addEventListener("keydown", (e) => {
      if (e.key === "ArrowUp" || e.key === "ArrowDown" || e.key === "PageUp" || e.key === "PageDown" || e.key === "Home" || e.key === "End" || e.key === " ") {
        markGesture(300);
      }
    }, { passive: true });

    let raf = 0;
    const flushScroll = (allowAnchor) => {
      raf = 0;
      sync(allowAnchor);
    };
    const onScroll = () => {
      if (wrap.hidden || M === 0) return;
      const now = performance.now();
      const y = window.scrollY;
      const deltaY = Math.abs(y - lastScrollY);
      lastScrollY = y;
      const isWheelGesture = now - lastWheelAt < 140 && deltaY <= Math.max(360, lastWheelDelta * 3);
      if (!pressed && !window.__magpieScrollingTop && now - ownAt >= 100 && !isWheelGesture) {
        take();
      }
      const stageRect = stage.getBoundingClientRect();
      const vh = window.innerHeight || 800;
      const relTop = -stageRect.top;
      const relBot = relTop + vh;
      // When a fast scrollbar thumb drag jumps outside the mounted band,
      // sync immediately before paint so rows appear with zero blank flash.
      if (curEnd <= curStart || relTop < mountedTop || relBot > mountedBot) {
        if (raf) { cancelAnimationFrame(raf); raf = 0; }
        flushScroll(isWheelGesture && held === null);
        return;
      }
      if (!raf) raf = requestAnimationFrame(() => flushScroll(isWheelGesture && held === null));
    };
    addEventListener("scroll", onScroll, { passive: true });
    if (window.ResizeObserver) {
      new ResizeObserver(() => {
        const w = wrap.clientWidth;
        if (!w || Math.abs(w - curW) < 1) return;
        curW = w;
        narrow = w <= 600;
        headH = headTable.offsetHeight || 42;
        heights.fill(0);
        rebuildBit();
        sync(true);
      }).observe(wrap);
    }

    let prevTarget = null;
    function markTarget(id) {
      targetId = id;
      if (prevTarget && prevTarget.isConnected) prevTarget.classList.remove("cw-target");
      const el = id ? document.getElementById(id) : null;
      if (el && el.closest(".cw-wrap") === wrap) {
        el.classList.add("cw-target");
        card(el, true);
        prevTarget = el;
      } else {
        prevTarget = null;
      }
      return el;
    }

    function land() {
      let h;
      try { h = decodeURIComponent(location.hash.slice(1)); } catch { return; }
      if (h === "_cw_") return;
      if (!h) { markTarget(""); return; }
      let idx = idToIdx.get(h);
      if (idx === undefined) {
        const hit = exactKeyToIdx.get(norm(h));
        if (hit !== undefined) {
          const canon = rows[hit][0];
          if (canon !== h) { location.replace("#" + encodeURIComponent(canon)); return; }
          idx = hit;
        } else {
          return;
        }
      }
      // If a filter hid the row, restore the whole list (and blur the input so
      // WebKit doesn't scroll the focused field back into view after layout).
      let viewPos = view === allIndices ? idx : view.indexOf(idx);
      if (viewPos < 0) {
        input.value = "";
        if (document.activeElement === input) input.blur();
        run();
        viewPos = idx;
      }
      const id = rows[idx][0];
      targetId = id;
      if (held !== null) letGo();
      const pad = scrollPad();
      sync(false, viewPos);
      const el = markTarget(id);
      if (el) {
        // Flush layout after unhiding .cw-wrap / updating spacers so WebKit
        // doesn't clamp scrollTo to the previous shorter scrollHeight.
        void document.documentElement.scrollHeight;
        // Ensure CSS :target matches dynamically mounted rows in WebKit/Chromium
        // without scrolling to top (#_cw_ is non-existent, so no jump).
        if (!el.matches(":target")) {
          const enc = "#" + encodeURIComponent(id);
          location.replace("#_cw_");
          location.replace(enc);
        }
        ownAt = performance.now();
        el.scrollIntoView({ block: "start", behavior: "instant" });
        const d = el.getBoundingClientRect().top - pad;
        if (Math.abs(d) >= 1) window.scrollBy(0, d);
      }
    }

    input.oninput = run;
    input.onkeydown = (e) => {
      if (e.key === "Escape" && input.value) { e.preventDefault(); input.value = ""; run(); }
    };
    addEventListener("hashchange", land);
    rebuildBit();
    if (input.value) run();
    else sync(false);
    if (location.hash) land();
    return true;
  }

  // --- Static fallback mode (?all=1 or when wall.json isn't available) ---
  function startStatic() {
    const partEls = wrap.querySelectorAll(".cw-part");
    const parts = partEls.length
      ? Array.from(partEls, (el) => ({ el, n: 0, all: 0 }))
      : [{ el: wrap, n: 0, all: 0 }];
    const rows = [];
    for (const part of parts) {
      const tb = part.el.querySelector("table") && part.el.querySelector("table").tBodies[0];
      if (!tb) continue;
      for (const el of tb.rows) {
        const b = el.cells[0] && el.cells[0].querySelector("b");
        rows.push({ el, part, keys: rowKeys(b ? b.textContent : "", el.dataset.k) });
        part.all++;
      }
    }
    let lastRow = null;
    function run() {
      const q = input.value;
      const qn = norm(q);
      let n = 0, last = null;
      for (const p of parts) p.n = 0;
      for (const r of rows) {
        const on = matches(r.keys, q);
        if (r.el.hidden === on) r.el.hidden = !on;
        if (on) { n++; last = r.el; r.part.n++; }
      }
      if (partEls.length) {
        for (const p of parts) {
          if (p.el.hidden === p.n > 0) p.el.hidden = !p.n;
          // Only drop content-visibility when narrowed to a few matches so
          // broad queries ("a") don't force layout of all 88 tables at once.
          p.el.classList.toggle("cw-drawn", n > 0 && n <= 50 && p.n > 0 && p.n < p.all);
        }
      }
      if (lastRow !== last) {
        if (lastRow) lastRow.classList.remove("cw-last");
        if (last) last.classList.add("cw-last");
        lastRow = last;
      }
      wrap.hidden = n === 0;
      count.textContent = qn ? (n === 1 ? box.dataset.one : box.dataset.many.replace("{n}", String(n))) : "";
      if (qn && n > 0 && n <= 50) {
        for (const r of rows) if (!r.el.hidden) card(r.el, true);
      }
    }
    input.oninput = run;
    input.onkeydown = (e) => {
      if (e.key === "Escape" && input.value) { e.preventDefault(); input.value = ""; run(); }
    };
    if (input.value) run();

    function land() {
      let h;
      try { h = decodeURIComponent(location.hash.slice(1)); } catch { return; }
      if (!h) return;
      const el = document.getElementById(h);
      if (el) {
        if (el.closest(".cw-wrap") === wrap) {
          if (el.hidden) { input.value = ""; run(); }
          card(el, true);
          el.scrollIntoView();
        }
        return;
      }
      const want = norm(h);
      const hit = rows.find((r) => r.keys.includes(want)) || rows.find((r) => r.el.id === want);
      if (hit) location.replace("#" + encodeURIComponent(hit.el.id));
    }
    addEventListener("hashchange", land);
    land();
  }

  // Show the finder immediately; fetch wall.json when in lean head mode.
  box.hidden = false;
  const wallUrl = wrap.dataset.wall;
  if (wallUrl && window.fetch) {
    // Handle Escape / initial hash gracefully while wall.json is in flight
    let upgraded = false;
    input.onkeydown = (e) => { if (e.key === "Escape" && input.value) { e.preventDefault(); input.value = ""; } };
    fetch(wallUrl)
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (d && Array.isArray(d.r) && d.r.length) {
          upgraded = startVirtual(d);
        }
        if (!upgraded) startStatic();
      })
      .catch(() => { if (!upgraded) startStatic(); });
  } else {
    startStatic();
  }
})();
