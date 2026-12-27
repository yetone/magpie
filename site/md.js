// Markdown as a shared rule or set of instructions is written, for the
// pages that show it (libshares.js): mdHTML draws it as HTML, mdPlain reads
// it as words for an excerpt. What the text says stays what it says:
// anything that looks like HTML is escaped as words, and a link is its
// words and address, never a link (a shared item carries no links out).
// The GUI draws the same text with internal/gui/assets/pluginmd.js.

const ESC = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ESC[c]);

// The text is anyone's (a shared item), and the page draws it on every
// view, so no pattern here may take more than a bounded look ahead from
// where it starts: code starts at a whole run of backticks, a code, bold
// or struck span is at most 1000 long, a
// link's words and address stop at a bracket, and a line's leading and
// trailing spaces are read once. Unbounded, a 100 KB line of "**a " or
// "![" took seconds, and "# a" over 30K spaces more than two minutes.
const INLINE = /(?<!`)(`+)(?!`)([\s\S]{0,1000}?[^`])\1(?!`)|\*\*(?=\S)([\s\S]{0,1000}?\S)\*\*|__(?=\S)([\s\S]{0,1000}?\S)__|(?<![\w*])\*(?=[^\s*])([^*]*?[^\s*])\*(?![\w*])|(?<![\p{L}\p{N}_])_(?=[^\s_])([^_]*?[^\s_])_(?![\p{L}\p{N}_])|~~(?=\S)([\s\S]{0,1000}?\S)~~|!?\[([^[\]]*)\]\(\s*<?([^()[\]\s<>]*)>?(?:\s+["'][^()[\]"']*["'])?\s*\)/gu;
// DEPTH is how deep quotes, lists and emphasis nest before the rest is
// words: "> " or "- " 50K times over was as deep a call, and threw
const DEPTH = 16;

// inline is a line's words, its code, emphasis and links drawn
function inline(s, depth = 0) {
  if (depth >= DEPTH) return esc(s);
  const re = new RegExp(INLINE); // its own: inline calls itself
  let out = "", at = 0, m;
  while ((m = re.exec(s))) {
    out += esc(s.slice(at, m.index));
    if (m[1]) out += `<code>${esc(m[2].replace(/^ (.*[^ ].*) $/, "$1"))}</code>`;
    else if (m[3] != null || m[4] != null) out += `<strong>${inline(m[3] ?? m[4], depth + 1)}</strong>`;
    else if (m[5] != null || m[6] != null) out += `<em>${inline(m[5] ?? m[6], depth + 1)}</em>`;
    else if (m[7] != null) out += `<del>${inline(m[7], depth + 1)}</del>`;
    else {
      const words = m[8].trim(), to = m[9];
      // a picture is its words; a link its words and where it goes
      if (m[0][0] === "!") out += esc(words);
      else out += (words ? inline(words, depth + 1) : "") + (to && to !== words ? ` <span class="md-url">${esc(to)}</span>` : "");
    }
    at = re.lastIndex;
  }
  return out + esc(s.slice(at));
}

const FENCE = /^ {0,3}(`{3,}|~{3,})\s*([^`\s]*)/;
// (s: a line may hold U+2028, which "." won't cross, and a line whose
// "(.*)$" fails gave its spaces back one at a time)
const HEADING = /^ {0,3}(#{1,6})(?:\s+(.*)|#*\s*)$/s; // closing() takes its closing #s
const RULE = /^ {0,3}([-*_])(?:\s*\1){2,}\s*$/;
const ITEM = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/s;
const QUOTE = /^ {0,3}>\s?(.*)$/s;
const ROW = /^\s*\|.*\|\s*$/s;
// a cell is one dash or more (":-:"); tested on a trimmed line (divider)
const DIVIDER = /^\|?\s*:?-+:?\s*(?:\|\s*:?-+:?\s*)*\|?$/;
const divider = (s) => DIVIDER.test(s.trim());

// closing is a heading's words without the #s that close it ("A ##" is
// "A"); spaced asks for a space before them, as mdPlain reads any line
function closing(s, spaced) {
  const t = s.trimEnd();
  let e = t.length;
  while (e > 0 && t[e - 1] === "#") e--;
  if (e === t.length || (spaced && !(e > 0 && /\s/.test(t[e - 1])))) return spaced ? s : t;
  return t.slice(0, e).trimEnd();
}

const cells = (s) => s.trim().replace(/^\||\|$/g, "").split("|").map((c) => c.trim());

// mdHTML is markdown as HTML: headings (one level under the page's own),
// paragraphs, lists (nested by their indent), quotes, code, tables and rules
export function mdHTML(src) {
  return blocks(String(src).replace(/\r\n?/g, "\n").split("\n"), 0);
}

function blocks(lines, depth) {
  let out = "", i = 0, para = [];
  const flush = () => { if (para.length) out += `<p>${para.map((l) => inline(l)).join("<br>")}</p>`; para = []; };
  while (i < lines.length) {
    const line = lines[i];
    const fence = line.match(FENCE);
    if (fence) {
      flush();
      const code = [];
      i++;
      while (i < lines.length && !lines[i].trimStart().startsWith(fence[1])) code.push(lines[i++]);
      i++;
      out += `<pre><code>${esc(code.join("\n"))}</code></pre>`;
      continue;
    }
    const h = line.match(HEADING);
    if (h) {
      flush();
      const words = closing(h[2] || "", false);
      if (words.trim()) { const n = Math.min(6, h[1].length + 1); out += `<h${n}>${inline(words)}</h${n}>`; }
      i++;
      continue;
    }
    if (RULE.test(line)) { flush(); out += "<hr>"; i++; continue; }
    if (ROW.test(line) && divider(lines[i + 1] || "")) {
      flush();
      out += `<div class="md-table"><table><thead><tr>${cells(line).map((c) => `<th>${inline(c)}</th>`).join("")}</tr></thead><tbody>`;
      i += 2;
      while (i < lines.length && ROW.test(lines[i])) out += `<tr>${cells(lines[i++]).map((c) => `<td>${inline(c)}</td>`).join("")}</tr>`;
      out += "</tbody></table></div>";
      continue;
    }
    if (depth < DEPTH && QUOTE.test(line)) {
      flush();
      const inner = [];
      while (i < lines.length && QUOTE.test(lines[i])) inner.push(lines[i++].match(QUOTE)[1]);
      out += `<blockquote>${blocks(inner, depth + 1)}</blockquote>`;
      continue;
    }
    if (depth < DEPTH && ITEM.test(line)) {
      flush();
      const [html, next] = list(lines, i, depth);
      out += html;
      i = next;
      continue;
    }
    if (!line.trim()) { flush(); i++; continue; }
    para.push(line.trim());
    i++;
  }
  flush();
  return out;
}

// list is the list starting at lines[i], an item's deeper lines its own
// (a list under it, or more of its words), and where it ends
function list(lines, i, depth) {
  const first = lines[i].match(ITEM);
  const indent = first[1].length, ordered = /\d/.test(first[2]);
  const start = ordered ? parseInt(first[2], 10) : 1;
  let out = ordered ? `<ol${start !== 1 ? ` start="${start}"` : ""}>` : "<ul>";
  while (i < lines.length) {
    const m = lines[i].match(ITEM);
    if (!m || m[1].length !== indent || /\d/.test(m[2]) !== ordered) break;
    const own = [m[3].replace(/^\[([ xX])\]\s+/, (s, x) => (x === " " ? "☐ " : "☑ "))];
    i++;
    // what belongs to it: lines indented past its marker, blank ones
    // between them, and a lazy line of words right under it
    while (i < lines.length) {
      const l = lines[i];
      if (!l.trim()) {
        // a run of blank lines is judged once, by the line after it
        let j = i + 1;
        while (j < lines.length && !lines[j].trim()) j++;
        const n = lines[j];
        if (n !== undefined && n.match(/^\s*/)[0].length > indent && !(ITEM.test(n) && n.match(ITEM)[1].length <= indent)) { while (i < j) { own.push(""); i++; } continue; }
        break;
      }
      const deeper = l.match(/^\s*/)[0].length > indent;
      if (deeper || (!ITEM.test(l) && !FENCE.test(l) && !HEADING.test(l) && !QUOTE.test(l) && !RULE.test(l) && own[own.length - 1] !== "")) { own.push(deeper ? l.slice(Math.min(l.match(/^\s*/)[0].length, indent + 2 + (ordered ? 1 : 0))) : l.trim()); i++; continue; }
      break;
    }
    const body = blocks(own, depth + 1);
    // an item with no blank line in it is words, its first paragraph no block
    out += `<li>${own.includes("") ? body : body.replace(/^<p>([\s\S]*?)<\/p>/, "$1")}</li>`;
  }
  return [out + (ordered ? "</ol>" : "</ul>"), i];
}

// mdPlain is markdown read as words: its marks gone (headings', lists',
// quotes', emphasis, code ticks, a link's address), its lines kept
export function mdPlain(src) {
  const lines = String(src).replace(/\r\n?/g, "\n").split("\n");
  const out = [];
  let inFence = null;
  for (const line of lines) {
    const fence = line.match(FENCE);
    if (fence) { inFence = inFence ? (line.trimStart().startsWith(inFence) ? null : inFence) : fence[1]; continue; }
    if (inFence) { out.push(line); continue; }
    if (RULE.test(line) || divider(line)) continue;
    let s = closing(line, true)
      .replace(/^ {0,3}#{1,6}\s+/, "")
      .replace(/^(\s*>\s?)+/, "")
      .replace(/^\s*[-*+]\s+(\[[ xX]\]\s+)?/, "");
    if (ROW.test(s)) s = cells(s).join("  ");
    // emphasis inside emphasis ("**a *b***") goes a layer a time
    for (let n = 0; n < 3; n++) {
      const was = s;
      s = s.replace(INLINE, (m0, tick, code, b1, b2, i1, i2, del, words) => (tick ? code : b1 ?? b2 ?? i1 ?? i2 ?? del ?? (words || "")));
      if (s === was) break;
    }
    out.push(s);
  }
  return out.join("\n");
}
