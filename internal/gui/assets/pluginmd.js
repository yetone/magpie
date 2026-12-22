// A plugin's README on its page (plugins.js's detail), loaded when the
// window has started (plugins.js imports it) rather than with the core;
// the Library's skill files read through it too (window.mdRender).
// markdown: a README as text, links and code — no HTML of its own, no
// pictures (a README's badges and screenshots come from anywhere).
// literal keeps what looks like HTML as the words it is: a shared rule's
// or instructions' "<Button>" is part of what they say, not markup.
// Math ($…$ and $$…$$, KaCli on Discord) is drawn by mdmath.js, loaded
// only when a text has some; it is the source as written until then, and
// stays so where it can't be drawn. A literal text has none: a rule's or
// instructions' "$HOME/$USER" is a shell's.
// A ```mermaid block is drawn the same way, by mdmermaid.js, as a picture;
// a literal text keeps it as written.
window.pluginMarkdown = function markdown(src, { literal = false } = {}) {
  const root = el("div", "pm-md");
  const math = !literal;
  // The text is anyone's (a README, a shared rule), so no pattern here
  // looks further than a bounded way from where it starts: unbounded, a
  // heading of "# a" and 30K spaces held the window for minutes, and a
  // line of "**a " or "<a " for seconds. A span (bold, a link's HTML) is
  // at most 1000 long, a link's parts stop at a bracket, and what is cut
  // (comments, scripts) is found with indexOf, once.
  let text = src.replace(/\r\n?/g, "\n");
  if (!literal) text = stripOutsideFences(text);
  const lines = text.split("\n");
  // a link: to the web, opened outside; to a heading of the README
  // ("#-quick-start"), there, as the reader asked
  const link = (href, text, into) => {
    const a = el("a", "", "");
    a.href = href;
    spans(text.replace(/!\[[^\]]*\]\([^)]*\)/g, "").trim() || href, a);
    a.onclick = (ev) => {
      ev.preventDefault();
      if (href[0] !== "#") return api("open", { url: href }).catch(() => {});
      const to = root.querySelector(`[data-slug="${CSS.escape(decodeURIComponent(href.slice(1)).toLowerCase())}"]`);
      if (to && window.scrollOnPurpose?.(ev)) to.scrollIntoView({ block: "start", behavior: "smooth" });
    };
    into.append(a);
  };
  // Math is taken out of a line before its emphasis and links are read, so
  // a "*" or "__" in it (x^*, a__b) can't pair with one outside; what it
  // leaves is a mark, \uE000n\uE001, that put() turns back into the
  // math's element. A code span is read first where it starts first, and
  // is never math. Inline math is GitHub's and pandoc's: no space after
  // the opening $, none before the closing one, no digit after it, so
  // "$5 and $10" stays words; "\$" is a $. Each is at most 1000 long
  // (display, $$…$$, 4000) and can't cross a line or another $.
  const held = [];
  const MATH = /(`[^`]+`)|(\\\$)|\$\$([^$]{1,4000}?)\$\$|\$([^\s$](?:[^$\n]{0,998}[^\s$\\])?)\$(?!\d)/g;
  const hold = (text) => !math || text.indexOf("$") < 0 ? text : text.replace(MATH, (m, code, esc, block, tex) => {
    if (code) return m;
    held.push(esc ? "$" : mathEl(block || tex, !!block, m));
    return "\uE000" + (held.length - 1) + "\uE001";
  });
  const put = (into, s) => {
    if (!held.length || s.indexOf("\uE000") < 0) { into.append(s); return; }
    // words go in as one piece between math: WebKit takes ~2s to put
    // 50K pieces of text in one element
    const re = /\uE000(\d+)\uE001/g;
    let at = 0, m, words = "";
    while ((m = re.exec(s))) {
      const h = held[m[1]];
      if (h === undefined) continue;
      words += s.slice(at, m.index);
      at = re.lastIndex;
      if (typeof h === "string") { words += h; continue; }
      if (words) into.append(words);
      words = "";
      into.append(h.parentNode ? h.cloneNode(true) : h);
    }
    words += s.slice(at);
    if (words) into.append(words);
  };
  // what was written, where a mark can't stand: an address, a code span
  const unhold = (s) => !held.length ? s : s.replace(/\uE000(\d+)\uE001/g, (m, n) => held[n] === undefined ? m : typeof held[n] === "string" ? "\\$" : held[n].dataset.src);
  const inline = (text, into) => spans(hold(text), into);
  const spans = (text, into) => {
    const re = /(`[^`]+`)|\*\*(.{1,1000}?)\*\*|__(.{1,1000}?)__|\*([^*\s][^*]*)\*|!\[[^[\]]*\]\([^()[\]]*\)|\[([^[\]]+)\]\(([^()[\]\s]+)[^()[\]]*\)|<(https?:\/\/[^<>\s]+)>|<a\s[^<>]*?href\s*=\s*["']([^"'<>]+)["'][^<>]*>([\s\S]{0,1000}?)<\/a\s*>|<\/?[a-zA-Z][^<>]*>/g;
    let at = 0, m;
    while ((m = re.exec(text))) {
      if (m.index > at) put(into, text.slice(at, m.index));
      if (m[1]) into.append(el("code", "", unhold(m[1].slice(1, -1))));
      else if (m[2] || m[3]) { const b = el("strong"); spans(m[2] || m[3], b); into.append(b); }
      else if (m[4]) { const e = el("em"); spans(m[4], e); into.append(e); }
      else if (literal && m[0][0] === "<" && !m[7]) into.append(m[0]);
      else if (m[5] || m[8]) {
        const href = unhold(m[6] || m[8]), text = m[5] || m[9].replace(/<[^>]*>/g, "");
        if (/^https?:\/\//.test(href) || /^#./.test(href)) link(href, text, into);
        else spans(text, into);
      } else if (m[7]) { const href = unhold(m[7]); link(href, href, into); }
      at = re.lastIndex;
    }
    if (at < text.length) put(into, text.slice(at));
  };
  // GitHub's anchor for a heading: lower case, its punctuation and
  // emoji gone, spaces as dashes ("💡 Philosophy" is "-philosophy")
  const slug = (s) => s.trim().toLowerCase().replace(/[^\p{L}\p{N}\s_-]/gu, "").replace(/\s/g, "-");
  let i = 0, list = null, para = null;
  const flush = () => { list = null; para = null; };
  // a $$ that opens a block is closed on its own line or on the next line
  // with a $$, before a blank line or a fence; a look stops at the first
  // line with a $$, so no line is looked at twice
  while (i < lines.length) {
    const line = lines[i];
    if (math && /^\s*\$\$/.test(line)) {
      const first = line.trim().slice(2);
      let tex = null, end = i;
      if (first.length > 2 && first.endsWith("$$") && !first.slice(0, -2).includes("$$")) tex = first.slice(0, -2);
      else if (!first.includes("$$")) {
        let j = i + 1;
        while (j < lines.length && lines[j].trim() && !lines[j].includes("$$") && !/^\s*(```|~~~)/.test(lines[j])) j++;
        if (j < lines.length && lines[j].trimEnd().endsWith("$$") && lines[j].indexOf("$$") === lines[j].trimEnd().length - 2) {
          tex = [first, ...lines.slice(i + 1, j), lines[j].trimEnd().slice(0, -2)].join("\n");
          end = j;
        }
      }
      if (tex !== null && tex.trim() && tex.length <= 4000) {
        flush();
        root.append(mathEl(tex, true, lines.slice(i, end + 1).join("\n")));
        i = end + 1;
        continue;
      }
    }
    const fence = openFenceLine(line);
    if (fence) {
      flush();
      const code = [];
      i++;
      while (i < lines.length && !isClosingFenceLine(lines[i], fence.ch, fence.len)) code.push(lines[i++]);
      i++;
      const pre = el("pre", "", "");
      pre.append(el("code", "", code.join("\n")));
      // a diagram (```mermaid) is its source until mdmermaid.js draws it
      if (math && /^\s*(`{3,}|~{3,})\s*mermaid\s*$/i.test(line) && code.join("").trim()) pre.className = "pm-mermaid";
      root.append(pre);
      continue;
    }
    const h = line.match(/^(#{1,6})\s+(.*)$/s);
    if (h) {
      flush();
      const e = el("h" + Math.min(6, h[1].length + 2));
      inline(closing(h[2]), e);
      e.dataset.slug = slug(e.textContent);
      if (e.textContent.trim()) root.append(e);
      i++;
      continue;
    }
    if (/^\s*\|.*\|\s*$/s.test(line) && /^\|?\s*:?-{2,}/.test((lines[i + 1] || "").trimStart())) {
      flush();
      const cells = (s) => s.trim().replace(/^\||\|$/g, "").split("|").map((c) => c.trim());
      const wrap = el("div", "pm-table");
      const table = el("table");
      const tr = el("tr");
      for (const c of cells(line)) { const th = el("th"); inline(c, th); tr.append(th); }
      table.append(tr);
      i += 2;
      while (i < lines.length && /^\s*\|.*\|\s*$/s.test(lines[i])) {
        const r = el("tr");
        for (const c of cells(lines[i])) { const td = el("td"); inline(c, td); r.append(td); }
        table.append(r);
        i++;
      }
      wrap.append(table);
      root.append(wrap);
      continue;
    }
    const li = line.match(/^\s*([-*+]|\d+[.)])\s+(.*)$/s);
    if (li) {
      para = null;
      const ordered = /\d/.test(li[1]);
      if (!list || list.tagName !== (ordered ? "OL" : "UL")) { list = el(ordered ? "ol" : "ul"); root.append(list); }
      const item = el("li");
      inline(li[2].replace(/^\[( |x)\]\s*/i, (s, x) => x.trim() ? "✓ " : "☐ "), item);
      list.append(item);
      i++;
      continue;
    }
    const q = line.match(/^\s*>\s?(.*)$/s);
    if (q) {
      flush();
      const bq = el("blockquote");
      const parts = [];
      while (i < lines.length && /^\s*>/.test(lines[i])) parts.push(lines[i++].replace(/^\s*>\s?/, ""));
      inline(parts.join(" ").replace(/^\[!(\w+)\]\s*/, (s, k) => k.toUpperCase() + ": "), bq);
      root.append(bq);
      continue;
    }
    if (/^\s*([-*_])\s*\1\s*\1[\s\1]*$/.test(line)) { flush(); root.append(el("hr")); i++; continue; }
    if (!line.trim()) { flush(); i++; continue; }
    if (list && /^\s{2,}\S/.test(line)) { const last = list.lastElementChild; last.append(" "); inline(line.trim(), last); i++; continue; }
    // a paragraph left with nothing to show (a comment alone) goes; only a
    // new one is looked at, as one that shows something always will, and
    // reading a long one's text a line at a time is quadratic
    const fresh = !para;
    // a line of its own stays one where what was written is kept (literal)
    if (!para) { para = el("p"); root.append(para); list = null; } else para.append(literal ? el("br") : " ");
    inline(line.trim(), para);
    if (fresh && !para.textContent.trim() && !para.children.length) { para.remove(); para = null; }
    i++;
  }
  for (const p of root.querySelectorAll("p")) if (!p.textContent.trim()) p.remove();
  if (math && root.querySelector(".pm-math")) import("./mdmath.js").then(() => window.mdMath(root)).catch(() => {});
  if (math && root.querySelector(".pm-mermaid")) import("./mdmermaid.js").then(() => window.mdMermaid(root)).catch(() => {});
  return root;
};

// mathEl is a piece of math as written (src), until mdmath.js draws tex
function mathEl(tex, display, src) {
  const e = el("span", display ? "pm-math display" : "pm-math", src);
  e.dataset.tex = tex;
  e.dataset.src = src;
  return e;
}

function openFenceLine(line) {
  let j = 0;
  while (j < line.length && (line[j] === " " || line[j] === "\t")) j++;
  const ch = line[j];
  if (ch !== "`" && ch !== "~") return null;
  let k = j;
  while (k < line.length && line[k] === ch) k++;
  const len = k - j;
  if (len < 3) return null;
  if (ch === "`" && line.indexOf("`", k) >= 0) return null;
  return { ch, len };
}

function isClosingFenceLine(line, ch, len) {
  let j = 0;
  while (j < line.length && (line[j] === " " || line[j] === "\t")) j++;
  let k = j;
  while (k < line.length && line[k] === ch) k++;
  if (k - j < len) return false;
  while (k < line.length && (line[k] === " " || line[k] === "\t")) k++;
  return k === line.length;
}

// findNextFence finds the next fenced code block starting at or after from,
// scanning only around literal ``` / ~~~ markers so long whitespace stays O(n).
function findNextFence(text, from) {
  let search = from;
  for (;;) {
    const a = text.indexOf("```", search);
    const b = text.indexOf("~~~", search);
    let idx = -1;
    if (a >= 0 && (b < 0 || a < b)) idx = a;
    else if (b >= 0) idx = b;
    if (idx < 0) return null;
    const lineStart = text.lastIndexOf("\n", idx - 1) + 1;
    const nl = text.indexOf("\n", idx);
    const lineEnd = nl < 0 ? text.length : nl;
    if (lineStart >= from) {
      const f = openFenceLine(text.slice(lineStart, lineEnd));
      if (f) return { start: lineStart, lineEnd, ch: f.ch, len: f.len };
    }
    search = lineEnd + 1;
    if (search >= text.length) return null;
  }
}

function findFenceEnd(text, afterOpenLine, ch, len) {
  let pos = afterOpenLine;
  while (pos < text.length) {
    const nl = text.indexOf("\n", pos);
    const lineEnd = nl < 0 ? text.length : nl;
    if (isClosingFenceLine(text.slice(pos, lineEnd), ch, len)) {
      return nl < 0 ? text.length : nl + 1;
    }
    if (nl < 0) break;
    pos = nl + 1;
  }
  return text.length;
}

const BADGE_RE = /\[\s*!\[[^[\]]*\]\([^()[\]]*\)\s*\]\([^()[\]]*\)/g;

// stripOutsideFences removes closed HTML comments, <script>/<style> blocks,
// and badge links from prose in a single O(n) forward scan while leaving
// fenced code blocks verbatim (#10223).
function stripOutsideFences(text) {
  const openTagRe = /<(script|style)\b/gi;
  const closeScriptRe = /<\/script\s*>/gi;
  const closeStyleRe = /<\/style\s*>/gi;
  const noTag = { script: false, style: false };
  let noComment = false;

  let nextComment = -1;
  let nextTag = null; // { index, tag } | false
  let nextFence = undefined; // { start, lineEnd, ch, len } | null

  const peekComment = (pos) => {
    if (noComment) return Infinity;
    if (nextComment < pos) {
      const idx = text.indexOf("<!--", pos);
      if (idx < 0) { noComment = true; nextComment = Infinity; }
      else nextComment = idx;
    }
    return nextComment;
  };
  const peekTag = (pos) => {
    if (noTag.script && noTag.style) return null;
    if (nextTag === false) return null;
    if (nextTag && nextTag.index >= pos && !noTag[nextTag.tag]) return nextTag;
    openTagRe.lastIndex = pos;
    let m;
    while ((m = openTagRe.exec(text))) {
      const tag = m[1].toLowerCase();
      if (!noTag[tag]) {
        nextTag = { index: m.index, tag };
        return nextTag;
      }
    }
    nextTag = false;
    return null;
  };
  const peekFence = (pos) => {
    if (nextFence === null) return null;
    if (nextFence === undefined || nextFence.start < pos) {
      nextFence = findNextFence(text, pos);
    }
    return nextFence;
  };

  let out = "";
  let prose = "";
  let pos = 0;
  const flushProse = () => {
    if (!prose) return;
    out += prose.replace(BADGE_RE, "");
    prose = "";
  };

  while (pos < text.length) {
    const cAt = peekComment(pos);
    const tHit = peekTag(pos);
    const tAt = tHit ? tHit.index : Infinity;
    const fHit = peekFence(pos);
    const fAt = fHit ? fHit.start : Infinity;
    const minAt = Math.min(cAt, tAt, fAt);
    if (minAt === Infinity) {
      prose += text.slice(pos);
      break;
    }
    if (fAt <= cAt && fAt <= tAt) {
      prose += text.slice(pos, fHit.start);
      flushProse();
      const afterOpen = fHit.lineEnd < text.length ? fHit.lineEnd + 1 : text.length;
      const end = findFenceEnd(text, afterOpen, fHit.ch, fHit.len);
      out += text.slice(fHit.start, end);
      pos = end;
      continue;
    }
    if (cAt <= tAt) {
      const end = text.indexOf("-->", cAt + 4);
      if (end < 0) {
        noComment = true;
        nextComment = Infinity;
        continue;
      }
      prose += text.slice(pos, cAt);
      pos = end + 3;
      continue;
    }
    const closeRe = tHit.tag === "script" ? closeScriptRe : closeStyleRe;
    closeRe.lastIndex = tHit.index;
    const closed = closeRe.exec(text);
    if (!closed) {
      noTag[tHit.tag] = true;
      nextTag = null;
      continue;
    }
    prose += text.slice(pos, tHit.index);
    pos = closed.index + closed[0].length;
  }
  flushProse();
  return out;
}

// closing is a heading's words without the #s and spaces that close it
// ("A ##" is "A"), read from the end once
function closing(s) {
  let t = s.trimEnd(), e = t.length;
  while (e > 0 && t[e - 1] === "#") e--;
  return t.slice(0, e).trimEnd();
}
