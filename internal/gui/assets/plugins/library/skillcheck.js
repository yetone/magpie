// Library's skill check (狮子座 on Discord): what a skill's files tell an
// agent to do that its user would want to know before installing or
// keeping it, as library.ScanSkill reads them on this computer
// (internal/skillscan, docs/subsystems/library.md). Each finding shows its
// file, line and words; the user decides, and nothing here changes the
// skill. client.js imports this when Skills first draws, or a skill's
// sheet first opens, so it weighs nothing on the page until then.
(() => {
  const KINDS = {
    promo: () => t("Ads or promotion"),
    telemetry: () => t("Sends data out"),
    download: () => t("Downloads and runs code"),
    credentials: () => t("Reads credentials"),
    hidden: () => t("Hidden text"),
    network: () => t("Uses the network"),
    program: () => t("Program file"),
    secret: () => t("Reads a secret"),
  };
  const kindName = (k) => (KINDS[k] ? KINDS[k]() : k);
  const findings = (r) => (Array.isArray(r?.findings) ? r.findings : []);
  const warns = (r) => findings(r).filter((f) => f.level === "warn");
  const kindsOf = (fs) => [...new Set(fs.map((f) => f.kind))];

  // a tag that opens something, by click or key
  function opener(text, cls, title, open) {
    const b = el("span", "lib-tag warn link lib-scantag " + cls, text);
    b.title = title;
    b.setAttribute("role", "button");
    b.tabIndex = 0;
    b.onclick = (e) => { e.preventDefault(); e.stopPropagation(); open(b); };
    b.onkeydown = (e) => {
      if (e.key !== "Enter" && e.key !== " ") return;
      e.preventDefault(); e.stopPropagation(); open(b);
    };
    return b;
  }
  const tagText = (fs) => kindName(fs[0].kind);
  const tagTitle = (fs) => t("Found in its files: {kinds}. Click to see where.", { kinds: kindsOf(fs).map(kindName).join(", ") });

  // each finding: what it is, where (a click opens that file when open is
  // given), and its words as the file has them
  function items(fs, open) {
    const list = el("div", "lib-scanlist");
    for (const f of fs) {
      const row = el("div", "lib-scanitem" + (f.level === "warn" ? " warn" : ""));
      const head = el("div", "lib-scanhead");
      const kind = el("span", "lib-scankind", kindName(f.kind));
      const at = f.file + (f.line ? ":" + f.line : "");
      let where;
      if (open) {
        where = el("button", "lib-scanat mono", at);
        where.type = "button";
        where.onclick = (e) => { e.stopPropagation(); open(f.file); };
      } else where = el("span", "lib-scanat mono", at);
      head.append(kind, where);
      row.append(head);
      if (f.text && f.text !== at) row.append(el("code", "lib-scantext", f.text));
      list.append(row);
    }
    return list;
  }

  // the findings of one skill: its warnings, then what is only of note,
  // folded; nothing when nothing was found
  function section(r, { open, remove } = {}) {
    const all = findings(r);
    if (!all.length) return null;
    const ws = all.filter((f) => f.level === "warn"), notes = all.filter((f) => f.level !== "warn");
    const box = el("div", "lib-scan");
    if (ws.length) {
      const head = el("div", "lib-scantitle");
      const h = el("b", "", t("Found in its files"));
      h.title = t("Read on this computer, nothing sent. Each is a thing to look at, not a verdict.");
      head.append(h, el("span", "grow"));
      if (remove) {
        const b = el("button", "text danger lib-scanremove", t("Remove…"));
        b.type = "button";
        b.onclick = (e) => { e.stopPropagation(); remove(); };
        head.append(b);
      }
      box.append(head, items(ws, open));
    }
    if (notes.length) {
      const more = el("button", "lib-scannotes");
      more.type = "button";
      const chev = el("span", "chev");
      chev.append(svg(CHEV, 10, 1.8));
      more.append(el("span", "", t("Of note ({n})", { n: notes.length })), chev);
      more.setAttribute("aria-expanded", "false");
      const list = items(notes, open);
      list.hidden = true;
      more.onclick = (e) => {
        e.stopPropagation();
        list.hidden = !list.hidden;
        more.classList.toggle("open", !list.hidden);
        more.setAttribute("aria-expanded", String(!list.hidden));
      };
      box.append(more, list);
    }
    if (r.more > 0) box.append(el("div", "note lib-scanmore", t("And {n} more", { n: r.more })));
    return box;
  }

  // the library's skills with warnings, by name, read again whenever the
  // page reads the library again (lib is a new object then)
  let forLib = null, summary = null;
  function summaryFor(lib) {
    if (lib !== forLib || !summary) {
      forLib = lib;
      summary = api("library/check/skills").then((m) => (m && typeof m === "object" ? m : {}), () => ({}));
    }
    return summary;
  }

  window.skillCheck = {
    // a library skill's row: a tag when its files have warnings
    rowTag(s, lib, nm, open) {
      summaryFor(lib).then((m) => {
        const x = m[s.name];
        if (!x?.warns || nm.querySelector(".lib-scantag")) return;
        const kinds = Array.isArray(x.kinds) ? x.kinds : [];
        const fs = kinds.map((kind) => ({ kind }));
        if (!fs.length) return;
        nm.append(opener(tagText(fs), "lib-scanrow", tagTitle(fs), open));
      });
    },
    // the skill's sheet: its findings over its files
    viewSection(name, box, how) {
      api("library/check/skills?name=" + encodeURIComponent(name)).then((r) => {
        const s = section(r, how);
        if (s && box.isConnected) box.replaceChildren(s);
      }, () => {});
    },
    // a skill a source offers: a tag, and its findings under the row when
    // the tag is clicked
    pickTag(r, row) {
      const ws = warns(r);
      if (!ws.length || row.querySelector(".lib-scantag")) return;
      let list = null;
      row.append(opener(tagText(ws), "lib-scanpick", tagTitle(ws), (b) => {
        if (list) { list.remove(); list = null; b.classList.remove("open"); return; }
        list = section(r);
        list.classList.add("lib-scanunder");
        row.after(list);
        b.classList.add("open");
      }));
    },
    // a market skill, before it is added: its files fetched as adding it
    // would, and read here
    market: (x) => api("library/check/market", { source: x.source, id: x.skillId }),
    warns: (r) => warns(r).length,
    marketSection(x, box) {
      box.replaceChildren(el("div", "note lib-scanwait", t("Checking its files…")));
      this.market(x).then((r) => {
        if (!box.isConnected) return;
        const s = section(r);
        if (s) return box.replaceChildren(s);
        const ok = el("div", "note lib-scanclean");
        ok.append(el("span", "", t("Nothing of note found in its files")));
        box.replaceChildren(ok);
      }, (e) => {
        if (box.isConnected) box.replaceChildren(el("div", "note lib-scanerr", t("Couldn't check its files: {error}", { error: e.message })));
      });
    },
  };
})();
