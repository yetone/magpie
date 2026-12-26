// The release notes' dialogs: What's new (after an update, and Settings'
// row) and the ask before an update is put in. app.js imports this when
// one opens (notesJS), so it weighs nothing on the core.
// wnRange is Settings' pick of which notes (Linka): since the last update,
// or this version and 10, 20, 50 or 100 before it
function wnRange(last) {
  const name = (v) => v ? t("This version and {n} before", { n: v }) : t("Since the last update");
  const b = el("button", "sess-pick wn-range");
  b.type = "button";
  b.setAttribute("aria-haspopup", "menu");
  b.append(el("span", "", name(last)), svg(CHEV, 11, 1.6));
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, ["", "10", "20", "50", "100"].map((v) => ({ v, name: name(v), note: "", literalName: true })), last, (v) => v !== last && openWhatsNew(b, v), "Release notes shown", "sess-menu", "right");
  };
  return b;
}

// What's yours first (neko1990 on X: "the changes to my agents, providers
// and plugins; the ones I don't use shouldn't take my attention"). A line
// that names an agent of yours (connected or set up), a provider you added
// or a subscription with accounts, or a plugin installed and on, comes
// first in its section; a line that names only ones you don't use folds
// under Other changes, closed; a line that names none, a general fix,
// stays where it is. Names are matched as written, whole words, the
// longest first; one shorter than three letters, or one that is also a
// protocol, a model family or a word of magpie's own, ties nothing. With
// nothing of yours set up, or the lists not had in time, the notes are as
// they were.
const WN_LOOSE = new Set(["magpie", "memory", "library", "anthropic", "openai", "claude", "gemini", "google", "chat", "auto", "other", "custom", "global", "china", "relay", "router", "plan", "curl", "aside"]);
async function wnTies() {
  const within = (p) => Promise.race([p.catch(() => null), new Promise((r) => setTimeout(() => r(null), 1500))]);
  const [pv, pl] = await Promise.all([within(providers ? Promise.resolve(providers) : api("providers")), within(api("plugins"))]);
  const used = new Map();
  const put = (name, on) => {
    const n = String(name || "").replace(/\s*\(.*$/, "").split(" · ")[0].trim();
    if (n.length >= 3 && !WN_LOOSE.has(n.toLowerCase())) used.set(n, !!(used.get(n) || on));
  };
  const accts = pv?.providers || [];
  const agents = state?.agents || [];
  const agentOn = (a) => { try { return agentUsed(a); } catch { return false; } };
  for (const a of agents) put(a.name, agentOn(a));
  // a subscription and the agent of the same id are one thing to its user
  // (Codex the agent, ChatGPT the subscription)
  for (const s of typeof SUBS === "undefined" ? [] : SUBS) {
    const a = agents.find((x) => x.id === s.agent);
    const on = accts.some((p) => p.account?.agent === s.agent) || (a && agentOn(a));
    put(s.name, on);
    if (on && a) put(a.name, true);
  }
  for (const pr of pv?.presets || []) put(pr.name, pr.added || accts.some((p) => p.preset === pr.id));
  for (const p of accts) put(p.name, true);
  for (const e of pl?.plugins || []) {
    const on = !e.off && !e.error;
    for (const n of [e.ownName, ...(e.providers || []), ...(e.serves || []), ...(e.moved || []).map((id) => SUBS.find((x) => x.agent === id)?.name)]) put(n, on);
  }
  if (![...used.values()].some(Boolean)) return null;
  const alt = [...used.keys()].sort((a, b) => b.length - a.length).map((n) => n.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|");
  const re = new RegExp("(^|[^A-Za-z0-9_.-])(" + alt + ")(?![A-Za-z0-9_-])", "g");
  return (text) => {
    let named = "", m;
    re.lastIndex = 0;
    while ((m = re.exec(text))) {
      if (used.get(m[2])) return "mine";
      named = "other";
    }
    return named;
  };
}

// wnFocus puts box's lines in that order: in each list a line of yours
// first, a line about only what you don't use moved under Other changes
// (closed), under its heading and its area's, a heading left with nothing
// dropped.
function wnFocus(box, tie) {
  if (!tie) return box;
  const isArea = (h) => h.classList.contains("wn-area");
  const above = (n, area) => {
    while (n && !(n.classList.contains("wn-h") && (area || !isArea(n)))) n = n.previousElementSibling;
    return n;
  };
  const out = new Map(); // heading (or null) → area heading (or null) → its lines that go
  const left = new Set();
  for (const ul of box.querySelectorAll(":scope > ul")) {
    const lis = [...ul.children], kind = new Map(lis.map((li) => [li, tie(li.textContent)]));
    const go = lis.filter((li) => kind.get(li) === "other");
    ul.append(...lis.filter((li) => kind.get(li) === "mine"), ...lis.filter((li) => !kind.get(li)));
    if (!go.length) continue;
    let h = above(ul.previousElementSibling, true), area = null;
    if (h && isArea(h)) area = h, h = above(h.previousElementSibling, false);
    if (!out.has(h)) out.set(h, new Map());
    const of = out.get(h);
    if (!of.has(area)) of.set(area, []);
    of.get(area).push(...go);
    go.forEach((li) => li.remove());
    if (!ul.children.length) ul.remove();
    for (const x of [h, area]) if (x) left.add(x);
  }
  if (!out.size) return box;
  // what is left under a heading: up to the next heading, or for a kind's
  // up to the next that isn't an area's, the area headings not counted
  const kept = (h) => {
    let k = 0;
    for (let n = h.nextElementSibling; n && !(n.classList.contains("wn-h") && (isArea(h) || !isArea(n))); n = n.nextElementSibling) {
      if (!n.classList.contains("wn-h")) k += n.tagName === "UL" ? n.children.length : 1;
    }
    return k;
  };
  for (const [h, k] of [...left].map((h) => [h, kept(h)])) {
    if (!k) h.remove();
    else if (h.querySelector(".wn-n")) h.querySelector(".wn-n").textContent = String(k);
  }
  const [d, body] = advFold({ cls: "wn-other", label: t("Other changes"), inner: box.className });
  let all = 0;
  for (const [h, areas] of out) {
    const n = [...areas.values()].reduce((a, lis) => a + lis.length, 0);
    if (h) {
      const c = h.cloneNode(true);
      c.querySelector(".wn-n")?.replaceChildren(String(n));
      body.append(c);
    }
    for (const [area, lis] of areas) {
      if (area) body.append(area.cloneNode(true));
      const ul = el("ul");
      ul.append(...lis);
      body.append(ul);
    }
    all += n;
  }
  d.querySelector("summary").append(el("span", "wn-n", String(all)));
  box.append(d);
  return box;
}

// wnOutline: long notes get an outline beside them (tw2k on X: 153
// releases' notes, and nothing said which group was being read). Each
// kind (New features, Improvements, …) and, indented under it, its areas;
// a click scrolls the notes to that group, and the group being read is
// marked as they scroll. A sheet too narrow for it (app.css, 640px) has
// no outline: the group being read is pinned at the notes' top instead
// (.wn-pin). Notes with fewer groups or lines than WN_LONG get neither.
// Called before openModal, whose dialog grows by the class it sets; what
// it gives back puts the outline beside the notes once they are framed.
// The headings in the Other changes fold are left out: it is closed.
const WN_LONG = { groups: 6, lines: 15 };
function wnOutline(ed) {
  const hs = [...ed.querySelectorAll(".wn-rel > .wn-notes > .wn-h")];
  if (hs.length < WN_LONG.groups || ed.querySelectorAll(".wn-rel > .wn-notes > ul > li, .wn-rel > .wn-notes > p").length < WN_LONG.lines) return () => {};
  ed.classList.add("wn-outlined");
  const name = (h) => [...h.childNodes].filter((c) => !c.classList?.contains("wn-n")).map((c) => c.textContent).join("").trim();
  // an area (or a ### heading of one release) is under the kind before it
  let kind = null;
  const groups = hs.map((h) => {
    const under = (h.classList.contains("wn-area") || /\bwn-h[34]\b/.test(h.className)) && kind;
    const g = { h, kind: under || null, name: name(h) };
    if (!under) kind = g;
    return g;
  });
  let body = null, aim = null, at, raf = 0;
  const nav = el("nav", "wn-toc");
  for (const g of groups) {
    const b = g.b = el("button", "wn-toc-i" + (g.kind ? " wn-toc-sub" : ""));
    b.type = "button";
    b.append(el("span", "wn-toc-t", g.name));
    const n = g.h.querySelector(".wn-n");
    if (n) b.append(el("span", "wn-n", n.textContent));
    // the reader's click scrolls the notes, on purpose (scrollOnPurpose);
    // the group clicked stays marked while they glide there, and after if
    // the notes end before it reaches the top, until the reader scrolls
    b.onclick = (e) => {
      if (!body || !scrollOnPurpose(e)) return;
      aim = g;
      mark(g);
      body.scrollTo({ top: body.scrollTop + g.h.getBoundingClientRect().top - body.getBoundingClientRect().top - 8, behavior: calm() ? "auto" : "smooth" });
    };
    nav.append(b);
  }
  const pin = el("div", "wn-pin"), pinIn = el("div");
  pin.setAttribute("aria-hidden", "true");
  pin.append(pinIn);
  ed.querySelector(":scope > .ehead")?.after(pin);
  const mark = (g) => {
    if (g === at) return;
    at = g;
    for (const x of groups) {
      x.b.classList.toggle("on", x === g);
      x.b.classList.toggle("wn-in", x === g.kind);
      if (x === g) x.b.setAttribute("aria-current", "location");
      else x.b.removeAttribute("aria-current");
    }
    pinIn.replaceChildren(el("span", "wn-pin-k", (g.kind || g).name), ...(g.kind ? [el("span", "wn-pin-a", g.name)] : []));
    // the item marked kept in the outline's sight, when it scrolls
    const b = g.b;
    if (b.offsetTop < nav.scrollTop) nav.scrollTop = b.offsetTop - 8;
    else if (b.offsetTop + b.offsetHeight > nav.scrollTop + nav.clientHeight) nav.scrollTop = b.offsetTop + b.offsetHeight - nav.clientHeight + 8;
  };
  // the group being read: the last whose heading is at the top (under the
  // pin), the first before any is; scrolled to the end, the last heading
  // in sight, since the last groups may never reach the top
  const read = () => {
    raf = 0;
    if (!body.isConnected) return;
    const r = body.getBoundingClientRect(), line = r.top + 32;
    const end = body.scrollTop > 0 && body.scrollTop + body.clientHeight >= body.scrollHeight - 2;
    let cur = groups[0];
    for (const g of groups) {
      const y = g.h.getBoundingClientRect().top;
      if (y <= line || end && y < r.bottom) cur = g;
      else if (!end) break;
    }
    const k = (cur.kind || cur).h.getBoundingClientRect(), on = k.bottom <= r.top + 1;
    // the pin sticks at the notes' padding; its bar reaches out over it to
    // their edges, by the padding this platform and width give them
    if (on && !pin.classList.contains("on")) {
      const cs = getComputedStyle(body);
      Object.assign(pinIn.style, { top: "-" + cs.paddingTop, left: "-" + cs.paddingLeft, right: "-" + cs.paddingRight, paddingLeft: cs.paddingLeft, paddingRight: cs.paddingRight });
    }
    pin.classList.toggle("on", on);
    mark(aim || cur);
  };
  return () => {
    body = ed.querySelector(":scope > .ebody");
    if (!body) return;
    body.before(nav);
    body.addEventListener("scroll", () => { raf ||= requestAnimationFrame(read); }, { passive: true });
    for (const ev of ["wheel", "touchstart", "pointerdown", "keydown"]) body.addEventListener(ev, () => { aim = null; }, { passive: true });
    read();
  };
}

// auto: shown by itself after an update, with "Don't show again today"
// (#525: releases come many a day); Settings' row opens it without one.
// more (from Settings): failed, the current version's notes couldn't be
// had, retry asks again; current and url, the version and its release
// page, for a dialog with no notes.
async function showWhatsNew(releases, auto, more = {}) {
  const tie = await wnTies().catch(() => null);
  const ed = el("div", "editor whatsnew");
  const head = el("div", "ehead");
  head.append(el("b", "", t("What's new in {v}", { v: "v" + (releases[0]?.version || more.current) })));
  if (!auto) head.append(el("span", "grow"), wnRange(more.last || ""));
  ed.append(head);
  if (releases.length > 1) {
    const sec = el("section", "wn-rel");
    const wait = releases.filter((r) => r.pending);
    if (wait.length) {
      const h = el("div", "wn-ver");
      h.append(el("b", "", "v" + wait.at(-1).version + (wait.length > 1 ? " – v" + wait[0].version : "")), el("span", "badge", t("Not installed yet")));
      sec.append(h);
    }
    sec.append(wnFocus(mergedNotes(releases, more.total), tie));
    ed.append(sec);
  }
  else for (const r of releases) {
    const sec = el("section", "wn-rel");
    const h = el("div", "wn-ver");
    h.append(el("b", "", "v" + r.version));
    if (r.pending) h.append(el("span", "badge", t("Not installed yet")));
    sec.append(h, wnFocus(noteBlocks(r.notes), tie));
    ed.append(sec);
  }
  if (more.failed || !releases.length) {
    const sec = el("section", "wn-rel wn-none" + (more.failed ? " wn-failed" : ""));
    const h = el("div", "wn-ver");
    if (more.current) h.append(el("b", "", "v" + more.current));
    const p = el("p", "wn-msg", more.failed ? t("Couldn't load the release notes") : t("No release notes provided."));
    const acts = el("div", "wn-acts");
    if (more.failed && more.retry) {
      const again = el("button", "text", t("Try again"));
      again.onclick = async (e) => {
        e.stopPropagation();
        again.disabled = true;
        again.classList.add("busy");
        await more.retry();
      };
      acts.append(again);
    }
    if (more.url) acts.append(noteLink(t("Open the release page"), more.url));
    sec.append(h, p, acts);
    head.after(sec); // above the notes kept from before
  }
  const bar = el("div", "bar");
  const ok = el("button", "text primary", t("Close"));
  ok.onclick = cancelAsk;
  if (auto) {
    // told at once, so Escape or a click outside keeps it as well as Close
    const [quiet, box] = tick(t("Don't show again today"), false);
    quiet.classList.add("wn-quiet");
    box.onchange = () => api("whatsnew/today", { on: box.checked }).catch(statusErr);
    bar.append(quiet);
  }
  bar.append(el("span", "grow"), ok);
  ed.append(bar);
  const outline = wnOutline(ed);
  confirmAsk = ed;
  openModal(ed);
  outline();
  $("#modal").classList.add("lib");
  ok.focus(NO_SCROLL);
}

// noteBlocks draws a release's markdown as text: headings (tHeading),
// bullets, paragraphs, tables (noteTable), inline bold, code and links,
// never as HTML; #123 links the issue.
function noteBlocks(md) {
  const box = el("div", "wn-notes");
  box.dataset.noPii = ""; // public: the people named in them are thanked, no account of this user's
  const lines = String(md || "").split(/\r?\n/);
  let list = null;
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const h = /^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$/.exec(line);
    const li = /^\s*[-*+]\s+(.*)$/.exec(line);
    let tb;
    if (h) {
      list = null;
      const area = h[1].length >= 3 && noteArea(h[2]);
      box.append(area ? el("div", "wn-h wn-h3 wn-area", t(area)) : inlineMD(el("div", "wn-h wn-h" + Math.min(h[1].length, 4)), tHeading(h[2])));
    } else if (li) {
      if (!list) box.append(list = el("ul"));
      list.append(inlineMD(el("li"), li[1]));
    } else if (!line.trim()) {
      list = null;
    } else if (list && /^\s{2,}\S/.test(line)) {
      inlineMD(list.lastElementChild, " " + line.trim());
    } else if ((tb = tableAt(lines, i))) {
      list = null;
      box.append(noteTable(tb));
      i = tb.end - 1;
    } else {
      list = null;
      box.append(inlineMD(el("p"), line.trim()));
    }
  }
  return box;
}

// tableAt reads a GitHub table starting at lines[i] (Dark_Modest on
// Discord: the performance releases' before/after numbers came as raw
// "| a | b |" lines): a header row, a delimiter row of as many cells
// (---, :--, --: or :-:), then rows up to a blank line or another block.
// Without a delimiter row that fits, it is null and the lines stay text.
// end: the first line after the table.
function tableAt(lines, i) {
  const head = lines[i], delim = lines[i + 1];
  if (delim === undefined || !head.includes("|") || !delim.includes("|")) return null;
  const cols = tableCells(head), marks = tableCells(delim);
  if (cols.length !== marks.length || !marks.every((c) => /^:?-+:?$/.test(c))) return null;
  const align = marks.map((c) => c.endsWith(":") ? (c.startsWith(":") ? "center" : "right") : c.startsWith(":") ? "left" : "");
  const rows = [];
  let end = i + 2;
  for (; end < lines.length; end++) {
    const l = lines[end];
    if (!l.trim() || /^\s{0,3}(#{1,6}\s|[-*+]\s|>|```|~~~)/.test(l)) break;
    const cells = tableCells(l).slice(0, cols.length);
    while (cells.length < cols.length) cells.push("");
    rows.push(cells);
  }
  return { cols, align, rows, end };
}

// tableCells is a table row's cells, trimmed: split at each "|" not
// escaped, the row's outer pipes dropped, "\|" read as a "|" in its cell.
function tableCells(line) {
  const s = line.trim(), cells = [];
  let c = "";
  for (let k = 0; k < s.length; k++) {
    if (s[k] === "\\" && s[k + 1] === "|") c += s[++k];
    else if (s[k] !== "|") c += s[k];
    else if (k > 0) { cells.push(c.trim()); c = ""; }
  }
  if (c.trim() || !s.endsWith("|") || s.endsWith("\\|")) cells.push(c.trim());
  return cells;
}

// noteTable draws tableAt's table, each cell through inlineMD, aligned as
// its delimiter says, in a box that scrolls sideways when it is wider
// than the dialog.
function noteTable(tb) {
  const wrap = el("div", "wn-tbl");
  const table = el("table");
  const row = (cells, tag) => {
    const tr = el("tr");
    cells.forEach((c, k) => {
      const td = inlineMD(el(tag), c);
      if (tb.align[k]) td.classList.add("wn-al-" + tb.align[k]);
      tr.append(td);
    });
    return tr;
  };
  const thead = el("thead"), tbody = el("tbody");
  thead.append(row(tb.cols, "th"));
  tbody.append(...tb.rows.map((r) => row(r, "td")));
  table.append(thead, tbody);
  wrap.append(table);
  return wrap;
}

// NOTE_ORDER: the merged notes' sections, what's new first
const NOTE_ORDER = ["Features", "Improvements", "Performance Improvements", "Bug Fixes", "Security", "Provider Changes", "Changes", "Documentation"];

// NOTE_AREAS: the areas a section's lines are grouped by (tw2k on X:
// under New features the lines were one heap), magpie's main parts first.
// The release notes name them with ### headings, in English or in the
// GUI's own words (site/notes.mjs AREAS, which has the same keys in the
// same order); a line with none goes under Other, last.
const NOTE_AREAS = ["Routing", "Agents", "Providers", "Plugins", "Usage", "Sessions", "Library", "Masking", "Artifacts", "Settings", "Interface", "Other"];
// NOTE_AREAS_ZH are their names in the notes' Chinese, which a page in
// Traditional Chinese reads too and has no Simplified words for.
const NOTE_AREAS_ZH = ["路由", "Agent", "供应商", "插件", "用量", "会话", "资源库", "脱敏", "Artifacts", "设置", "界面", "其他"];
// noteArea is the area key a heading's text names, in the notes' languages
// or the page's own, or ""
function noteArea(s) {
  const said = String(s).trim().replace(/[:：]$/, "").replace(/\s+/g, " ").toLowerCase();
  const words = Object.values(I18N);
  return NOTE_AREAS.find((k, i) => [k, NOTE_AREAS_ZH[i], ...words.map((d) => d[k])].some((w) => w?.toLowerCase() === said)) || "";
}

// mergedNotes draws many releases' notes as one (the owner: nine releases
// of a line each read as a scattered list): their bullets gathered under
// one heading per kind, New features first, each with the version it came
// in, newest first, and a line that says the range. A line outside a list
// is a bullet of its own; a release with no notes is left out.
// total: how many releases there are in all when the server kept only the
// newest (update.MostNotes), so 156 behind doesn't read "40 releases"
// (sujingshen on X).
function mergedNotes(releases, total = 0) {
  const secs = new Map();
  for (const r of releases) {
    const of = (k) => secs.get(k) || secs.set(k, []).get(k);
    // lead: the paragraph a table may follow, with only blank lines between
    let sec = null, li = null, lead = null, area = "";
    const put = (text) => {
      sec ??= of(t("Changes"));
      li = sec.some((b) => b.text === text) ? null : { text, v: r.version, area };
      if (li) sec.push(li);
    };
    const lines = String(r.notes || "").split(/\r?\n/);
    for (let i = 0; i < lines.length; i++) {
      const line = lines[i];
      const h = /^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$/.exec(line);
      const b = /^\s*[-*+]\s+(.*)$/.exec(line);
      let tb;
      if (h) {
        // an area's heading groups the lines of the section it is in
        const a = h[1].length >= 3 && noteArea(h[2]);
        if (a) area = a;
        else sec = of(tHeading(h[2])), area = "";
        li = lead = null;
      } else if (b) {
        put(b[1]);
        lead = null;
      } else if (!line.trim()) li = null;
      else if (li && /^\s{2,}\S/.test(line)) li.text += " " + line.trim();
      else if ((tb = tableAt(lines, i))) {
        // a table is kept whole, in the item of the paragraph it follows
        // (WeltAn_X on X: the change and its numbers are one change, and
        // the focus mustn't put them apart), else in one of its own
        if (lead && !lead.table) lead.table = tb;
        else {
          put(lines.slice(i, tb.end).join("\n"));
          if (li) li.table = tb, li.alone = true;
        }
        li = lead = null;
        i = tb.end - 1;
      } else {
        put(line.trim());
        lead = li;
      }
    }
  }
  const rank = (k) => { const i = NOTE_ORDER.findIndex((o) => t(o) === k); return i < 0 ? NOTE_ORDER.length : i; };
  const box = el("div", "wn-notes wn-merged");
  box.dataset.noPii = "";
  const vs = releases.map((r) => r.version);
  const span = total > vs.length
    ? t("{n} releases · the newest {m} shown, {from} – {to}", { n: total, m: vs.length, from: "v" + vs.at(-1), to: "v" + vs[0] })
    : t("{n} releases · {from} – {to}", { n: vs.length, from: "v" + vs.at(-1), to: "v" + vs[0] });
  box.append(el("div", "wn-span", span));
  for (const [k, items] of [...secs].filter(([, x]) => x.length).sort((a, b) => rank(a[0]) - rank(b[0]))) {
    const h = el("div", "wn-h wn-h2");
    h.append(k, el("span", "wn-n", String(items.length)));
    box.append(h);
    // by area when a release named them, in NOTE_AREAS' order, a line
    // with none under Other; as one list when none did (an older release)
    const grouped = items.some((it) => it.area);
    for (const a of grouped ? NOTE_AREAS : [""]) {
      const here = grouped ? items.filter((it) => (it.area || "Other") === a) : items;
      if (!here.length) continue;
      if (a) box.append(el("div", "wn-h wn-h3 wn-area", t(a)));
      const list = el("ul");
      for (const it of here) {
        const e = it.alone ? el("li", "wn-tli") : inlineMD(el("li"), it.text);
        // the version after the paragraph, as on every other line; a table
        // alone has it under the table
        if (!it.alone) e.append(el("span", "wn-v", "v" + it.v));
        if (it.table) e.append(noteTable(it.table));
        if (it.alone) e.append(el("span", "wn-v", "v" + it.v));
        list.append(e);
      }
      box.append(list);
    }
  }
  return box;
}

// inlineMD appends text to e with **bold**, `code`, [links](https://…),
// bare https:// links and #123 issue links; only http(s) addresses link.
function inlineMD(e, s) {
  const re = /\*\*(.+?)\*\*|`([^`]+)`|\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)|(https?:\/\/[^\s<>)]+)|(^|[\s(\[])#(\d+)\b/g;
  let at = 0, m;
  while ((m = re.exec(s))) {
    if (m.index > at) e.append(s.slice(at, m.index));
    if (m[1] !== undefined) e.append(inlineMD(el("b"), m[1]));
    else if (m[2] !== undefined) e.append(el("code", "", m[2]));
    else if (m[3] !== undefined) e.append(noteLink(m[3], m[4]));
    else if (m[5] !== undefined) e.append(noteLink(m[5], m[5]));
    else e.append(m[6], noteLink("#" + m[7], ISSUES + m[7]));
    at = re.lastIndex;
  }
  if (at < s.length) e.append(s.slice(at));
  return e;
}

// a link in the notes opens in the browser, as the app's other links do
function noteLink(text, url) {
  const a = el("a", "wn-link", text);
  a.href = url;
  a.target = "_blank";
  a.rel = "noopener";
  a.onclick = (e) => { e.preventDefault(); e.stopPropagation(); api("open", { url }).catch(() => {}); };
  return a;
}

// confirmUpdate shows what changed before an update downloaded is put in
// (Hu9956, #844: every update came unseen, its notes three clicks away in
// Settings › About): every release's notes after this one up to it, newest
// first, with Restart to update and Later. go restarts; for one only
// found, it downloads it and then restarts, so nothing is downloaded
// before the ask (噜噜噜~ on Discord). The tray's panel,
// with no room for a dialog, restarts as before.
// The sheet opens once, with the whole list. It used to open on the
// update's own notes and swap in the releases between seconds later, which
// read as a one-line changelog that then jumped to the real one. b, the
// button clicked, made busy by app.js, stays so until the list is in; past
// WN_WAIT the update's own notes are shown.
const WN_WAIT = 15000;
let wnAsking = false;
// wnWhen: Settings' When to show what's new (humorce on Discord), as the
// server's Settings.WhatsNewWhen reads it: not chosen, the old switch
// off (noWhatsNew) is Off, and anything else Before updating
const wnWhen = (s) => ["off", "before", "after"].includes(s?.whatsNew) ? s.whatsNew : s?.noWhatsNew ? "off" : "before";

// Settings' When to show what's new, under the What's new row: Off, they
// wait there (Alex on Discord); Before updating, the default, in the ask
// before a restart to update, and the restart's first start keeps quiet;
// After updating, no ask, and the update's first start shows them
window.wnWhenPick = function wnWhenPick(b, s, keep) {
  const when = wnWhen(s), names = { off: "Off", before: "Before updating", after: "After updating" };
  b.type = "button";
  b.dataset.value = when;
  b.setAttribute("aria-label", t("When to show what's new"));
  b.replaceChildren(el("span", "", t(names[when])), svg(CHEV, 11, 1.6));
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, Object.entries(names).map(([v, name]) => ({ v, name, note: "" })), when, (v) => v !== when && savePrefs({ ...keep, whatsNew: v }), "When to show what's new", "sess-menu", "right");
  };
};

async function confirmUpdate(u, go, b) {
  // the notes come before the restart on Before updating alone; Off and
  // After updating restart at once
  if (wnWhen(prefs || state?.settings) !== "before") {
    b?.classList.remove("busy");
    return go();
  }
  if (wnAsking) return b?.classList.remove("busy");
  // the panel has no room for it: the window comes up and asks
  // (updateask.go); a page with no window restarts
  if (mode === "panel") {
    b?.classList.remove("busy");
    return api("window/askupdate", {}).then((a) => a?.asked || go(), go);
  }
  wnAsking = true;
  // the notes' answer asks the feed again first, and names a release out
  // since the one downloaded (#910), which the restart then waits for
  let w, tie;
  try {
    [w, tie] = await Promise.all([Promise.race([
      api(updatePath("update/notes")).catch(() => null),
      new Promise((r) => setTimeout(() => r(null), WN_WAIT)),
    ]), wnTies().catch(() => null)]);
  } finally {
    wnAsking = false;
    b?.classList.remove("busy");
  }
  if (!$("#modal").hidden) return; // another dialog took the screen meanwhile
  const releases = w?.releases?.length ? w.releases : u.notes ? [{ version: u.latest, notes: u.notes }] : [];
  const ed = el("div", "editor whatsnew update-ask");
  const head = el("div", "ehead");
  head.append(el("b", "", t("Update to {v}", { v: "v" + (w?.latest || u.latest) })));
  if (u.current) head.append(el("span", "wn-since", t("What changed since {v}", { v: "v" + u.current })));
  const box = el("div", "wn-list");
  if (releases.length > 1) {
    const sec = el("section", "wn-rel");
    sec.append(wnFocus(mergedNotes(releases, w?.total), tie));
    box.append(sec);
  }
  else for (const r of releases) {
    const sec = el("section", "wn-rel");
    const h = el("div", "wn-ver");
    h.append(el("b", "", "v" + r.version));
    sec.append(h, wnFocus(noteBlocks(r.notes), tie));
    box.append(sec);
  }
  if (!releases.length) {
    const sec = el("section", "wn-rel wn-none");
    sec.append(el("p", "wn-msg", t("No release notes provided.")));
    if (u.url) sec.append(noteLink(t("Open the release page"), u.url));
    box.append(sec);
  }
  const bar = el("div", "bar");
  const later = el("button", "text", t("Later"));
  later.onclick = cancelAsk;
  const ok = el("button", "text primary", t("Restart to update"));
  ok.onclick = (e) => { e.stopPropagation(); closeConfirmAsk(); go(); };
  bar.append(el("span", "grow"), later, ok);
  ed.append(head, box, bar);
  const outline = wnOutline(ed);
  confirmAsk = ed;
  openModal(ed);
  outline();
  $("#modal").classList.add("lib");
  ok.focus(NO_SCROLL);
}

// wnOpen: Settings' way back to the notes, up to the waiting update;
// last: the range picked (wnRange); a failed ask keeps the last shown
let wnKept = null;
async function wnOpen(b, last = "") {
  if (b) { b.disabled = true; b.classList.add("busy"); }
  const w = await api(updatePath("whatsnew?all=1" + (last && "&last=" + last))).catch(() => null);
  if (b) { b.disabled = false; b.classList.remove("busy"); }
  let list = w?.releases || [], failed = !w || !!w.error;
  if (!failed) wnKept = list;
  else if (!list.length && wnKept) list = wnKept;
  if (!list.length && !w?.current) return status(t("Couldn't load the release notes"), "err");
  showWhatsNew(list, false, { failed, current: w?.current, url: w?.url, last, retry: () => wnOpen(null, last) });
}

window.wnShow = showWhatsNew;
window.wnOpen = wnOpen;
window.wnConfirm = confirmUpdate;
