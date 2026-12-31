// Library's skill check (狮子座 on Discord): what a skill's files tell an
// agent to do that its user would want to know before installing or
// keeping it, as library.ScanSkill reads them on this computer
// (internal/skillscan, docs/subsystems/library.md). Each finding shows its
// file, line and words; the user decides, and nothing here changes the
// skill. MCP servers have the same check (library.ScanServer): their
// settings, and the code they run where it is on this computer. The
// Plugins page's plugins have it too (gandli on X), read over their
// package as installed (library.ScanPackage).
// client.js imports this when Skills or MCP first draws, or a sheet first
// opens, so it weighs nothing on the page until then.
(() => {
  const KINDS = {
    promo: () => t("Ads or promotion"),
    telemetry: () => t("Sends data out"),
    download: () => t("Downloads and runs code"),
    credentials: () => t("Reads credentials"),
    startup: () => t("Runs again on its own"),
    overrides: () => t("Drops rules or hides things"),
    guard: () => t("Skips approval or edits agent settings"),
    mining: () => t("Mines cryptocurrency"),
    packages: () => t("Packages from another source"),
    hidden: () => t("Hidden text"),
    network: () => t("Uses the network"),
    program: () => t("Program file"),
    secret: () => t("Reads a secret"),
    plain: () => t("Not encrypted"),
    unpinned: () => t("Version not pinned"),
    unread: () => t("Not fully checked"),
  };
  // where a finding in a server's settings is
  const AT = { command: () => t("Command"), url: () => "URL", env: () => t("Environment"), headers: () => t("Headers") };
  // the same of another agent's server by its name: "Cursor: env"
  const atOf = (f) => String(f.file).replace(/^(.+: )?(command|url|env|headers)$/, (_, who, k) => (who || "") + AT[k]()) + (f.line ? ":" + f.line : "");
  // a secret in a server's settings is one it is given, not one it reads
  const labelOf = (f) => (f.kind === "secret" && /^(.+: )?(env|headers)$/.test(f.file) ? t("Given a secret") : kindName(f.kind));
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
  const ISSUE_URL = "https://github.com/yetone/magpie/issues/new";
  // Local rule checks can produce false positives: say so plainly and link to
  // GitHub Issues so users can report them (POM_JUMPING on X).
  function hint(text, cls = "") {
    const box = el("div", "note lib-scanhint" + (cls ? " " + cls : ""));
    const a = el("a", "lib-scanreport", t("Report a false positive on GitHub"));
    a.href = ISSUE_URL;
    a.onclick = (e) => { e.preventDefault(); e.stopPropagation(); api("open", { url: ISSUE_URL }).catch(() => {}); };
    box.append(el("span", "", text), " ", a);
    return box;
  }
  const tagHintText = () => t("Warning tags are from a local rule check and may be false positives. Click a tag to inspect the matches.");
  const tagText = (fs) => kindName(fs[0].kind);
  const tagTitle = (fs) => t("Found in its files: {kinds}. Click to see where.", { kinds: kindsOf(fs).map(kindName).join(", ") });
  const serverTitle = (fs) => t("Found in it: {kinds}. Click to see where.", { kinds: kindsOf(fs).map(kindName).join(", ") });

  // each finding: what it is, where (a click opens that file when open is
  // given), and its words as the file has them
  function items(fs, open) {
    const list = el("div", "lib-scanlist");
    for (const f of fs) {
      const row = el("div", "lib-scanitem" + (f.level === "warn" ? " warn" : ""));
      const head = el("div", "lib-scanhead");
      const kind = el("span", "lib-scankind", labelOf(f));
      const at = atOf(f);
      let where;
      // a folder that wasn't read ("node_modules/") is no file to open
      if (open && !String(f.file).endsWith("/")) {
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
  // plain: under another section of the same sheet, which said the check
  // can be wrong
  function section(r, { open, remove, title, plain } = {}) {
    const all = findings(r);
    if (!all.length) return null;
    const ws = all.filter((f) => f.level === "warn"), notes = all.filter((f) => f.level !== "warn");
    const box = el("div", "lib-scan");
    if (ws.length) {
      const head = el("div", "lib-scantitle");
      const h = el("b", "", title || t("Found in its files"));
      h.title = t("Read on this computer, nothing sent.");
      head.append(h, el("span", "grow"));
      if (remove) {
        const b = el("button", "text danger lib-scanremove", t("Remove…"));
        b.type = "button";
        b.onclick = (e) => { e.stopPropagation(); remove(); };
        head.append(b);
      }
      // the check matches local rules, so say plainly false positives can
      // happen and link to GitHub Issues to report them
      box.append(head, ...(plain ? [] : [hint(t("Local rule check — false positives can happen. Review each match."))]), items(ws, open));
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

  // what a route found, by name, the ones with nothing found left out:
  // read again whenever key, the page's state the rows are drawn from, is a
  // new object. Until it answers, and when it can't, soon draws what it said
  // last, so a list drawn again has its tags at once and no row moves.
  const forgets = []; // each one's way to forget what it read (forget, below)
  function answers(route) {
    let forKey = null, sum = null, last = null;
    // whether it had a warning when the app was last open: its list's
    // reminder is over the rows from the first draw, not put there later
    const kept = "magpie.warned:" + route;
    const warned = (on) => {
      try {
        if (on === undefined) return !last && localStorage.getItem(kept) === "1";
        if (on) localStorage.setItem(kept, "1"); else localStorage.removeItem(kept);
      } catch {}
    };
    forgets.push(() => { sum = last = null; warned(false); });
    const of = (key) => {
      if (key !== forKey || !sum) {
        forKey = key;
        const asked = sum = api(route).then((m) => {
          const got = m && typeof m === "object" ? m : {};
          if (asked === sum) last = got;
          return got;
        }, () => (asked === sum && last) || {});
      }
      return sum;
    };
    return { of, warned, soon(key, draw) { if (last) draw(last); return of(key).then(draw); } };
  }

  // a row's tag, when what it stands for has warnings
  function tagRow(from, key, name, nm, title, open) {
    let b = null;
    return from.soon(key, (m) => {
      const x = m[name];
      const fs = (x?.warns && Array.isArray(x.kinds) ? x.kinds : []).map((kind) => ({ kind }));
      if (b ? fs.length && b.title === title(fs) : nm.querySelector(".lib-scantag")) return b;
      const next = fs.length ? opener(tagText(fs), "lib-scanrow", title(fs), open) : null;
      if (b) b.replaceWith(...[next].filter(Boolean));
      else if (next) nm.append(next);
      return (b = next);
    });
  }

  // a list's reminder that the check can be wrong, once, when any of names
  // has a tag (POM_JUMPING on X)
  function hintFor(from, key, box, names) {
    const say = (on) => {
      if (on === !!box.firstChild) return;
      const list = box.isConnected && box.nextElementSibling, view = box.closest(".view");
      const was = list && list.getBoundingClientRect().top;
      box.replaceChildren(...(on ? [hint(tagHintText(), "lib-scanlisthint")] : []));
      box.hidden = !on;
      // over what is being read: that stays where it is
      const v = view?.getBoundingClientRect();
      if (!list || !v || was >= v.top) return;
      view.scrollTop += (list.getBoundingClientRect().top - was) * view.offsetHeight / v.height;
      readerLeaves(view);
    };
    say(from.warned());
    from.soon(key, (m) => {
      const on = names.some((n) => m[n]?.warns);
      from.warned(on);
      say(on);
    });
  }

  const skills = answers("library/check/skills"), servers = answers("library/check/servers");
  const serverHow = (how) => ({ ...how, title: t("Found in its settings and code") });

  const server = {
    // a library server's row: a tag when it has warnings
    rowTag: (s, lib, nm, open) => tagRow(servers, lib, s.name, nm, serverTitle, open),
    listHint: (lib, box, names) => hintFor(servers, lib, box, names),
    // the server's editor: its findings under its name
    viewSection(name, box, how) {
      api("library/check/servers?name=" + encodeURIComponent(name)).then((r) => {
        const s = section(r, serverHow(how));
        if (s && box.isConnected) box.replaceChildren(s);
      }, () => {});
    },
    // a market server, before it is added, filled in with values: its
    // package is read where a runner keeps it already, nothing fetched
    market: (x, values) => api("library/check/market-server", { id: x.id, values: values || {} }),
    warns: (r) => warns(r).length,
    // its sheet: the findings, or nothing when there are none; r is a
    // check made already (the card's Add)
    marketSection(x, box, r) {
      const draw = (r) => box.replaceChildren(...[section(r, serverHow())].filter(Boolean));
      // given a check, the sheet is drawn before it is opened
      if (r) { draw(r); return Promise.resolve(r); }
      return this.market(x).then((r) => { if (box.isConnected) draw(r); return r; }, (e) => {
        if (box.isConnected) box.replaceChildren(el("div", "note lib-scanerr", t("Couldn't check it: {error}", { error: e.message })));
        return null;
      });
    },
  };

  // a kind read whole by route: each one's summary by name, the ones
  // with nothing found left out, or one's findings with ?param=name. key
  // is the page's state the rows are drawn from: a new one reads again.
  function kind(route, param, title = tagTitle) {
    const from = answers(route);
    return {
      // a row: a tag when it has warnings. open is what the tag does, or
      // the row the tag opens as a click on it would, with the reminder
      // over its list once (the Plugins page's, which has no listHint)
      rowTag(name, key, nm, open) {
        const row = typeof open !== "function" && open;
        tagRow(from, key, name, nm, title, row ? () => row.click() : open).then((b) => {
          const ls = b && row && nm.closest(".list");
          if (ls && !ls.previousElementSibling?.matches(".lib-scanlisthint")) ls.before(hint(tagHintText(), "lib-scanlisthint"));
        });
      },
      // one row that stands for several: a tag when any of names warns,
      // with their kinds. open gets the ones that warn; without it the tag
      // only says so, and a click on it is the row's (a folded list's)
      anyTag(names, key, box, open) {
        from.of(key).then((m) => {
          const hit = names.filter((n) => m[n]?.warns);
          const fs = [...new Set(hit.flatMap((n) => (Array.isArray(m[n].kinds) ? m[n].kinds : [])))].map((kind) => ({ kind }));
          if (!fs.length || box.querySelector(".lib-scantag")) return;
          if (open) return box.append(opener(tagText(fs), "lib-scanrow", tagTitle(fs), () => open(hit)));
          const b = el("span", "lib-tag warn lib-scantag", tagText(fs));
          b.title = tagTitle(fs);
          box.append(b);
        });
      },
      listHint: (key, box, names) => hintFor(from, key, box, names),
      // its sheet: the findings, or nothing when there are none
      viewSection(name, box, how) {
        return api(route + "?" + param + "=" + encodeURIComponent(name)).then((r) => {
          const s = section(r, how);
          if (s && box.isConnected) box.replaceChildren(s);
          return r;
        }, () => null);
      },
      // what an install was held back on, by what was asked to be
      // installed (the Plugins page)
      held: new Map(),
      // the warnings the user saw of the one held back, for Install past
      // them; Install takes it back. Nothing held: nothing to send
      seen(spec) {
        if (!this.held.has(spec)) return undefined;
        const n = warns(this.held.get(spec)).length;
        this.held.delete(spec);
        return n;
      },
      // the sheet of one installed (its entry), else of what an install
      // of spec was held back on
      sheet(e, spec, box) {
        if (e) return this.viewSection(e.spec, box);
        const s = section(this.held.get(spec));
        if (s) box.replaceChildren(s);
      },
      section: (r, how) => section(r, how),
      warns: (r) => warns(r).length,
    };
  }

  window.skillCheck = {
    server,
    // the check was turned on or off (Settings › Privacy & Security ›
    // Advanced, skillcheckpref.js): every list is read again when next
    // drawn, not kept from before
    forget() {
      for (const f of forgets) f();
    },
    // OpenCode plugins and pi packages on the Plugins page, by spec
    // (library.ScanPackage): their package as installed here
    packages: kind("plugins/scan", "spec"),
    // the library's Claude Code plugins, by name (library.ScanPlugin):
    // the files they were installed with
    plugins: kind("library/check/plugins", "name"),
    // the library's subagents and slash commands, by name
    // (library.ScanSubagent, ScanCommand): their prompts, with the text
    // rules a skill's get
    subagents: kind("library/check/subagents", "name"),
    commands: kind("library/check/commands", "name"),
    // the skills outside the library (library.ScanFoundSkill; Hexguu on
    // X): a found one by its name, a same-name one by its path, a
    // project's own by the project's folder and its place there
    found: kind("library/check/found-skills", "name"),
    // the MCP servers outside it (library.ScanFoundServer), by name
    foundServers: kind("library/check/found-servers", "name", serverTitle),
    // the plugins the agents installed themselves (library.ScanFoundPlugin),
    // by the agent and the plugin's name there
    foundPlugins: kind("library/check/found-plugins", "name"),
    // a library skill's row: a tag when its files have warnings
    rowTag: (s, lib, nm, open) => tagRow(skills, lib, s.name, nm, tagTitle, open),
    listHint: (lib, box, names) => hintFor(skills, lib, box, names),
    // the skill's sheet: its findings over its files
    viewSection(name, box, how) {
      api("library/check/skills?name=" + encodeURIComponent(name)).then((r) => {
        const s = section(r, how);
        if (s && box.isConnected) box.replaceChildren(s);
      }, () => {});
    },
    // a skill a source offers: a tag, and its findings under the row when
    // the tag is clicked
    // the findings open under `under`, the row itself unless the tag
    // sits in a part of it (a Pi package's name)
    pickTag(r, row, under = row) {
      const ws = warns(r);
      if (!ws.length || row.querySelector(".lib-scantag")) return;
      let list = null;
      row.append(opener(tagText(ws), "lib-scanpick", tagTitle(ws), (b) => {
        if (list) { list.remove(); list = null; b.classList.remove("open"); return; }
        list = section(r);
        list.classList.add("lib-scanunder");
        under.after(list);
        b.classList.add("open");
      }));
    },
    // what a change left for its new warnings (library.Result.Warned):
    // updates by name, and a new skill not added with what was found
    heldSaid(warned) {
      const ups = warned.filter((h) => !h.id).map((h) => h.name), parts = [];
      if (ups.length) parts.push(t("Not updated, the update has new warnings: {names}. Update each from its row to see them.", { names: ups.join(", ") }));
      for (const h of warned) if (h.id) parts.push(t("{name} skipped: {error}", { name: h.name, error: kindsOf(warns(h.report)).map(kindName).join(", ") }));
      return parts.join(" · ");
    },
    // a picker whose rows carry warning tags (repoSheet, probeResult): show
    // the false-positive reminder and GitHub link once above the list before
    // the user clicks any tag (POM_JUMPING on X)
    pickHint(box, scans) {
      if (!scans.some((r) => warns(r).length)) { box.replaceChildren(); box.hidden = true; return; }
      box.replaceChildren(hint(tagHintText(), "lib-scanpickhint"));
      box.hidden = false;
    },
    // a market skill, before it is added: its files fetched as adding it
    // would, and read here
    // job names its download, for the page to watch and stop (download.go)
    market: (x, job) => api("library/check/market", { source: x.source, id: x.skillId, job }),
    warns: (r) => warns(r).length,
    // a report given with what it is of (a shared rule's or set's
    // text, libshare.Item.Check): its findings, or nothing
    section: (r, how) => section(r, how),
    // download, when given, shows the files coming, with × and Try again
    // (client.js); stopped, the box is left empty. checked is a check made
    // already (the card's Add), drawn before the sheet opens without fetching
    // the skill a second time (#10234).
    marketSection(x, box, download, checked) {
      const draw = (r) => {
        // off: the user turned the check off, so nothing was read, not
        // "nothing found" (Settings › Privacy & Security › Advanced)
        if (!r || r.off) return box.replaceChildren();
        const s = section(r);
        if (s) return box.replaceChildren(s);
        const ok = el("div", "note lib-scanclean");
        ok.append(el("span", "", t("Nothing of note found in its files")));
        box.replaceChildren(ok);
      };
      if (checked) { draw(checked); return Promise.resolve(checked); }
      const show = (r) => { if (box.isConnected) draw(r); };
      if (download) return download(box, (job) => this.market(x, job)).then(show);
      box.replaceChildren(el("div", "note lib-scanwait", t("Checking its files…")));
      this.market(x).then(show, (e) => {
        if (box.isConnected) box.replaceChildren(el("div", "note lib-scanerr", t("Couldn't check its files: {error}", { error: e.message })));
      });
    },
  };
})();
