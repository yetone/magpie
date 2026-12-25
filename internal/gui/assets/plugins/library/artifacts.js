// Work › Artifacts (docs/subsystems/artifacts.md): the pages agents made
// with Magpie Artifacts (`magpie mcp artifacts`), newest first (pinned
// first). A row opens the page in the browser, at the gateway's address
// for it (or, in a browser on another computer, at the page's own); its
// menu pins, renames, moves to a folder, duplicates, opens an earlier
// version, copies the link, installs it as an app (the page opens with
// #install, which asks the browser), shares it on usemagpie.ai or on the
// local network (or stops sharing it), manages storage & data, archives, or deletes it with every
// version. The library plugin adds the page (client.js), since the library
// is what gives agents the server; this file is loaded before it.
function artifactsPage() {
  let main = null, list = [], q = "", loaded = false, makers = null, types = [], shareSite = "";
  let filter = "all", folderFilter = "", guideOpen = false;
  const DOC = "M4.5 2.5h5l3 3v8h-8zM9.5 2.5v3h3M6.5 8.5h4M6.5 11h3";
  const BIN = "M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5M7 7v4M9 7v4";
  const LINK = "M6.75 9.25l2.5-2.5M7.5 4.5l1-1a2.5 2.5 0 013.5 3.5l-1 1M8.5 11.5l-1 1A2.5 2.5 0 014 9l1-1";
  const UNLINK = LINK + "M3 3l10 10";
  const APP = "M4.5 2.5h7a2 2 0 012 2v7a2 2 0 01-2 2h-7a2 2 0 01-2-2v-7a2 2 0 012-2zM8 5.5v5M6 8.5l2 2 2-2";
  const PIN = "M6 2.5h4l.5 4.5 2 1.5V10H3.5V8.5l2-1.5zM8 10v3.5";
  const EDIT = "M11.2 2.8a1.5 1.5 0 012.1 2.1L5.8 12.4 3 13l.6-2.8z";
  const FOLDER = "M2.5 4.5a1.5 1.5 0 011.5-1.5h2.6l1.4 1.5H12a1.5 1.5 0 011.5 1.5v5.5A1.5 1.5 0 0112 13H4a1.5 1.5 0 01-1.5-1.5z";
  const ARCHIVE = "M2.5 3.5h11v2.5h-11zM3.5 6h9v6.5a1 1 0 01-1 1h-7a1 1 0 01-1-1zM6.5 9h3";
  const DB = "M3.5 4.5c0-1.1 2-2 4.5-2s4.5.9 4.5 2-2 2-4.5 2-4.5-.9-4.5-2zm0 0v7c0 1.1 2 2 4.5 2s4.5-.9 4.5-2v-7M3.5 8c0 1.1 2 2 4.5 2s4.5-.9 4.5-2";
  const open = (url) => api("open", { url }).catch(statusErr);
  // The browser UI on another computer (`magpie web` behind a proxy, in a
  // container) opens a page at its own address: the gateway's is
  // 127.0.0.1 there, and the page's port hands /a/ to the gateway
  // (clientPrefixes in oneport.go), which serves it as a shared copy.
  // A localhost browser may instead have only a forwarded Web port.
  // When the configured artifact base names this origin, use it too;
  // other local browsers keep the gateway's full runtime.
  const at = (u) => {
    if (!web || !u) return u;
    try {
      const base = window.bootPrefs?.artifactWebBase;
      if (!remotePage && (!base || new URL(base).origin !== location.origin)) return u;
      const x = new URL(u); return location.origin + x.pathname + x.search + x.hash;
    } catch { return u; }
  };
  const here = (a) => ({ ...a, url: at(a.url), versions: (a.versions || []).map((v) => ({ ...v, url: at(v.url) })) });
  const fmtBytes = (n) => {
    if (!n || n <= 0) return "";
    const [unit, val] = n < 1024 ? ["byte", n] : n < 1048576 ? ["kilobyte", n / 1024] : ["megabyte", n / 1048576];
    try { return new Intl.NumberFormat(intlLang(), { style: "unit", unit, unitDisplay: "short", maximumFractionDigits: unit === "byte" ? 0 : 1 }).format(val); }
    catch { return Math.round(val) + " " + unit; }
  };

  // a's shared link as it goes to someone: the page's title, then the
  // address, on one line (GeorgeGogoC on X); the address alone for a page
  // without one, which is "Untitled" (store.go). shell.js has the same.
  const titled = (a, url) => {
    const name = String(a.title || "").replace(/\s+/g, " ").trim();
    return name && name !== "Untitled" ? name + " " + url : url;
  };

  // who made a version: its agent, or the page itself (artifact.publish)
  const by = (v) => (v.agent === "page" ? t("Saved from the page") : v.agentName || v.agent);

  // Small native <dialog> helper for Rename, Move to folder, and Storage & data
  function openPromptDialog({ title, placeholder, value, hint, confirmText, onSave }) {
    const dlg = el("dialog", "art-dialog");
    const box = el("form", "art-dbox");
    const inp = el("input", "art-din");
    inp.type = "text";
    inp.value = value || "";
    inp.placeholder = placeholder || "";
    const cancel = el("button", "text", t("Cancel"));
    cancel.type = "button";
    const ok = el("button", "primary", confirmText || t("Save"));
    ok.type = "submit";
    box.append(el("h3", "", title), inp);
    if (hint) box.append(el("p", "art-dhint", hint));
    const acts = el("div", "art-dacts");
    acts.append(cancel, ok);
    box.append(acts);
    dlg.append(box);
    const close = () => { dlg.close(); dlg.remove(); };
    cancel.onclick = close;
    dlg.oncancel = (e) => { e.preventDefault(); close(); };
    box.onsubmit = async (e) => {
      e.preventDefault();
      ok.disabled = true;
      try {
        await onSave(inp.value.trim());
        close();
      } catch (err) {
        ok.disabled = false;
        statusErr(err);
      }
    };
    document.body.append(dlg);
    dlg.showModal();
    inp.focus();
    inp.select();
  }

  function openStorageDialog(a) {
    const dlg = el("dialog", "art-dialog");
    const box = el("div", "art-dbox");
    const body = el("div", "art-srows");
    const close = el("button", "primary", t("Close"));
    close.type = "button";
    const renderBody = () => {
      body.textContent = "";
      const dbMeta = (a.dbDocs || 0) > 0 || (a.dbBytes || 0) > 0
        ? t("{n} documents", { n: a.dbDocs || 0 }) + (a.dbBytes ? " · " + fmtBytes(a.dbBytes) : "")
        : t("No data stored");
      const dbInfo = el("div", "art-sinfo");
      dbInfo.append(el("b", "", t("Stored database")), el("span", "", dbMeta));
      const dbRow = el("div", "art-srow");
      dbRow.append(dbInfo);
      if ((a.dbDocs || 0) > 0 || (a.dbBytes || 0) > 0) {
        const clr = el("button", "text danger", t("Clear stored data"));
        clr.type = "button";
        clr.onclick = async () => {
          clr.disabled = true;
          try {
            const r = await api("artifacts/clear", { id: a.id, what: "db" });
            a.dbDocs = r?.stats?.dbDocs || 0;
            a.dbBytes = r?.stats?.dbBytes || 0;
            a.totalBytes = r?.stats?.totalBytes || 0;
            renderBody();
            draw();
            status(t("Cleared database for {name}", { name: a.title }), "ok");
          } catch (e) { clr.disabled = false; statusErr(e); }
        };
        dbRow.append(clr);
      }
      const asMeta = (a.assetFiles || 0) > 0 || (a.assetBytes || 0) > 0
        ? t("{n} files", { n: a.assetFiles || 0 }) + (a.assetBytes ? " · " + fmtBytes(a.assetBytes) : "")
        : t("No assets stored");
      const asInfo = el("div", "art-sinfo");
      asInfo.append(el("b", "", t("Uploaded assets")), el("span", "", asMeta));
      const asRow = el("div", "art-srow");
      asRow.append(asInfo);
      if ((a.assetFiles || 0) > 0 || (a.assetBytes || 0) > 0) {
        const clr = el("button", "text danger", t("Clear uploaded assets"));
        clr.type = "button";
        clr.onclick = async () => {
          clr.disabled = true;
          try {
            const r = await api("artifacts/clear", { id: a.id, what: "assets" });
            a.assetFiles = r?.stats?.assetFiles || 0;
            a.assetBytes = r?.stats?.assetBytes || 0;
            a.totalBytes = r?.stats?.totalBytes || 0;
            renderBody();
            draw();
            status(t("Cleared assets for {name}", { name: a.title }), "ok");
          } catch (e) { clr.disabled = false; statusErr(e); }
        };
        asRow.append(clr);
      }
      body.append(dbRow, asRow);
    };
    renderBody();
    const done = () => { dlg.close(); dlg.remove(); };
    close.onclick = done;
    dlg.oncancel = (e) => { e.preventDefault(); done(); };
    const footActs = el("div", "art-dacts");
    footActs.append(close);
    box.append(el("h3", "", t("Storage & data") + " · " + a.title), body, footActs);
    dlg.append(box);
    document.body.append(dlg);
    dlg.showModal();
  }

  async function togglePin(a) {
    const next = !a.pinned;
    try {
      await api("artifacts/meta", { id: a.id, pinned: next });
      a.pinned = next;
      draw();
      status(t(next ? "Pinned {name}" : "Unpinned {name}", { name: a.title }), "ok");
    } catch (e) { statusErr(e); }
  }

  async function toggleArchive(a) {
    const next = !a.archived;
    try {
      await api("artifacts/meta", { id: a.id, archived: next });
      a.archived = next;
      draw();
      status(t(next ? "{name} archived" : "{name} restored", { name: a.title }), "ok");
    } catch (e) { statusErr(e); }
  }

  function rename(a) {
    openPromptDialog({
      title: t("Rename"),
      placeholder: t("New title"),
      value: a.title,
      onSave: async (val) => {
        if (!val || val === a.title) return;
        const r = await api("artifacts/meta", { id: a.id, title: val });
        a.title = r?.title || val;
        draw();
        status(t("{name} renamed", { name: a.title }), "ok");
      },
    });
  }

  function moveFolder(a) {
    openPromptDialog({
      title: t("Folder"),
      placeholder: t("Folder"),
      value: a.folder || "",
      hint: t("Leave empty to remove from folder"),
      onSave: async (val) => {
        const r = await api("artifacts/meta", { id: a.id, folder: val });
        a.folder = r?.folder ?? val;
        if (folderFilter && !list.some((x) => x.folder === folderFilter)) folderFilter = "";
        draw();
        status(t("Folder updated"), "ok");
      },
    });
  }

  async function duplicate(a) {
    try {
      const r = await api("artifacts/duplicate", { id: a.id });
      if (r?.artifact) {
        list.unshift(here(r.artifact));
        draw();
      } else {
        await load();
      }
      status(t("Copy created"), "ok");
    } catch (e) { statusErr(e); }
  }

  function row(a) {
    const v = a.versions[0] || {};
    const r = el("div", "row art-row" + (a.pinned ? " pinned" : "") + (a.archived ? " archived" : ""));
    r.dataset.id = a.id;
    r.tabIndex = 0;
    r.setAttribute("role", "link");
    r.title = a.description || a.title;
    const who = el("div", "who");
    // where it is shared first: a narrow row cuts the end
    const sub = [a.shared && t("Shared"), a.lan && t("Shared on local network"), by(v), ago(a.updated)];
    if (a.versions.length > 1) sub.push(t("{n} versions", { n: a.versions.length }));
    const nameRow = el("div", "name", a.title);
    who.append(nameRow, el("div", "sub", sub.filter(Boolean).join(" · ")));
    const ic = el("span", "art-ic");
    ic.append(svg(a.pinned ? PIN : DOC, 16, 1.4));
    const badges = [];
    if (a.folder) badges.push(el("span", "art-tag", a.folder));
    if (a.totalBytes > 0) badges.push(el("span", "art-size", fmtBytes(a.totalBytes)));
    const more = el("button", "copy art-more");
    more.type = "button";
    more.title = t("More");
    more.setAttribute("aria-label", t("More"));
    menuOpener(more);
    more.append(svg(DOTS, 14, 2));
    more.onclick = (e) => {
      e.stopPropagation();
      if (more.classList.contains("open")) return closeAgentMenu();
      const acts = [
        { name: "Copy link", icon: COPY_ICON, run: () => copy(a.url, t("Link")) },
      ];
      if (a.versions.length > 1) acts.push({ name: "Earlier versions", icon: DOC, run: () => versions(a, more) });
      acts.push({ name: "Install as app", icon: APP, run: () => open(a.url + "#install") });
      acts.push(
        { name: a.pinned ? "Unpin" : "Pin", icon: PIN, sep: true, run: () => togglePin(a) },
        { name: "Rename artifact…", icon: EDIT, run: () => rename(a) },
        { name: "Move to folder…", icon: FOLDER, run: () => moveFolder(a) },
        { name: "Duplicate", icon: COPY_ICON, run: () => duplicate(a) },
      );
      acts.push({ name: "Share…", icon: LINK, sep: true, run: () => share(a) });
      if (a.shared) acts.push({ name: "Open shared page", icon: LINK, run: () => openShared(a) }, { name: "Copy shared link", icon: COPY_ICON, run: () => copy(titled(a, a.shared), t("Shared link")) }, { name: "Manage access…", icon: EDIT, run: () => openAccessDialog(a) }, { name: a.lan ? "Stop internet sharing" : "Stop sharing", icon: UNLINK, run: () => unshare(a).catch(statusErr) });
      if (a.lan) acts.push({ name: a.shared ? "Stop local network sharing" : "Stop sharing", icon: UNLINK, run: () => unshareLAN(a).catch(statusErr) });
      acts.push(
        { name: "Storage & data…", icon: DB, sep: true, run: () => openStorageDialog(a) },
        { name: a.archived ? "Unarchive" : "Archive", icon: ARCHIVE, run: () => toggleArchive(a) },
        { name: "Delete", icon: BIN, sep: true, run: () => remove(a) },
      );
      openRowMenu(more, acts);
    };
    r.onclick = () => open(a.url);
    r.onkeydown = (e) => { if (e.key === "Enter" && e.target === r) open(a.url); };
    r.append(ic, who, ...badges, more);
    return r;
  }

  // every version, newest first, each opened at its own address; its size is
  // the page's and its files' together, as the store counts them (skingstyle48487
  // on X), and one without a recorded size says none
  function versions(a, anchor) {
    const opts = a.versions.map((v) => ({ v: v.url, literalName: true, name: t("Version {n}", { n: v.n }) + (v.label ? " · " + v.label : ""), note: [by(v), stamp(v.at), fmtBytes(v.size)].filter(Boolean).join(" · ") }));
    openProtoMenu(anchor, opts, "", (url) => open(url), "Versions", "art-versions");
  }

  // what changed of a: in the list as it is now too, which a reload may
  // have made anew
  function mark(a, now) {
    Object.assign(a, now);
    Object.assign(list.find((x) => x.id === a.id) || a, now);
    draw();
  }

  // Where a page can be shared: on magpieusercontent.com, where anyone with
  // the link opens it, and on the local network, from this computer
  // (internal/artifact/lan.go). Each has a link and a stop of its own, and
  // the agent's next versions show at both.
  async function share(a) {
    const dlg = el("dialog", "art-dialog art-share-dlg"), box = el("div", "art-dbox"), acts = el("div", "art-dacts");
    const title = t("Share {name}", { name: a.title }), site = el("div", "art-shrow"), lan = el("div", "art-shrow");
    const btn = (cls, name, run) => {
      const b = el("button", cls, name);
      b.type = "button";
      b.onclick = async () => {
        b.disabled = true;
        try { await run(); } catch (e) { statusErr(e); }
        b.disabled = false;
      };
      return b;
    };
    // one place: its name and its button, then what sharing there means, or
    // its links once it is shared
    const place = (at, name, b, say, urls) => {
      const top = el("div", "art-shtop"), had = at.contains(document.activeElement);
      top.append(el("b", "", name), b);
      at.replaceChildren(top);
      for (const u of urls || []) {
        const line = el("div", "art-shlink"), c = el("button", "copy");
        c.type = "button";
        c.title = t("Copy link");
        c.setAttribute("aria-label", t("Copy link"));
        c.append(svg(COPY_ICON, 14, 1.4));
        c.onclick = () => copy(titled(a, u), t("Shared link"), c);
        const text = el("span", "", u.replace(/^https?:\/\//, ""));
        text.title = u;
        line.append(text, c);
        at.append(line);
      }
      if (say) at.append(el("p", "art-dhint", say));
      if (had) b.focus(NO_SCROLL);
    };
    const drawSite = () => a.shared
      ? place(site, t("Over the internet"), btn("text", t("Stop sharing"), async () => { if (await unshare(a)) drawSite(); }), "", [a.shared])
      : place(site, t("Over the internet"), btn("art-qbtn", t("Share"), async () => {
        status(t("Sharing {name}…", { name: a.title }));
        const r = await api("artifacts/share", { id: a.id });
        mark(a, { shared: r.url });
        drawSite();
        await copy(titled(a, r.url), t("Shared link"));
      }), t("Anyone with its link can open it, on magpieusercontent.com. Each new version shows there too, until you stop sharing."));
    const drawLAN = (st) => {
      const name = t("Over the local network");
      const share = async () => {
        const r = await api("artifacts/lan", { id: a.id, on: true });
        mark(a, { lan: r.on });
        drawLAN(r);
        if (r.urls) await copy(titled(a, r.urls[0]), t("Shared link"));
      };
      if (st.on) {
        const say = st.cant ? cant(st) : st.away ? t("This computer is on another network now. The link opens again once it's back.") : st.down ? t("Its link can't be opened now. Check that magpie's gateway is running.")
          : st.was ? t("Another program took the port its old link had. Send this link instead.")
          : st.asks ? t("Others can't open it? Allow magpie in this computer's firewall.") : "";
        place(lan, name, btn("text", t("Stop sharing"), async () => { const now = await unshareLAN(a); if (now) drawLAN(now); }), say, st.urls);
        if (st.away && !st.cant) lan.append(btn("art-qbtn", t("Share on this network"), share));
        return;
      }
      const b = btn("art-qbtn", t("Share"), share);
      b.disabled = !!st.cant;
      place(lan, name, b, st.cant ? cant(st) : t("Anyone on your network with its link can open it and comment, each new version too."));
    };
    const cant = (st) => st.cant === "container" ? t("magpie is in a container, which your network can't reach.") : t("This computer isn't on a local network now.");
    drawSite();
    drawLAN({ on: !!a.lan });
    const done = () => { dlg.close(); dlg.remove(); };
    dlg.oncancel = (e) => { e.preventDefault(); done(); };
    dlg.setAttribute("aria-label", title);
    const shut = btn("text", t("Close"), done);
    shut.autofocus = true; // not Share: one Enter too many would share it
    acts.append(shut);
    box.append(el("h3", "", title), site, lan, acts);
    dlg.append(box);
    document.body.append(dlg);
    dlg.showModal();
    try { drawLAN(await api("artifacts/lan", { id: a.id })); } catch (e) { statusErr(e); }
  }

  async function openAccessDialog(a) {
    const dlg = el("dialog", "art-dialog art-access-dlg");
    const box = el("div", "art-dbox");
    const body = el("div", "art-access-body");
    const close = el("button", "text", t("Close"));
    close.type = "button";
    const done = () => { dlg.close(); dlg.remove(); };
    close.onclick = done;
    dlg.oncancel = (e) => { e.preventDefault(); done(); };
    const acts = el("div", "art-dacts");
    acts.append(close);
    box.append(el("h3", "", t("Share access") + " · " + a.title), body, acts);
    dlg.append(box);
    document.body.append(dlg);
    dlg.showModal();

    const ROLES = ["view", "comment", "interact", "edit", "admin"];
    let inviteRole = "interact";

    async function loadAccess() {
      body.textContent = "…";
      try {
        const st = await api("artifacts/share-access", { id: a.id, action: "get" });
        renderAccess(st || { access: "anyone", defaultRole: "interact", acl: [], links: [], requests: [] });
      } catch (e) {
        body.textContent = e?.message || String(e);
      }
    }

    function renderAccess(st) {
      body.textContent = "";
      // Visibility segmented toggle (Anyone with link / Invite only)
      const modeRow = el("div", "art-acc-row");
      const seg = el("div", "segs art-segs");
      for (const [k, lbl] of [["anyone", t("Anyone with link")], ["invited", t("Invite only")]]) {
        const b = el("button", "opt" + ((st.access || "anyone") === k ? " on" : ""), lbl);
        b.type = "button";
        b.onclick = async () => {
          try {
            const next = await api("artifacts/share-access", { id: a.id, action: "set", access: k });
            status(t("Access settings updated"), "ok");
            renderAccess(next);
          } catch (e) { statusErr(e); }
        };
        seg.append(b);
      }
      const roleBtn = el("button", "art-qbtn", t("Default role") + ": " + (st.defaultRole || "interact"));
      roleBtn.type = "button";
      roleBtn.onclick = () => {
        openProtoMenu(roleBtn, ROLES.map((r) => ({ v: r, literalName: true, name: r })), st.defaultRole || "interact", async (picked) => {
          try {
            const next = await api("artifacts/share-access", { id: a.id, action: "set", defaultRole: picked });
            status(t("Access settings updated"), "ok");
            renderAccess(next);
          } catch (e) { statusErr(e); }
        }, t("Default role"));
      };
      modeRow.append(seg, roleBtn);
      body.append(modeRow);

      // Invite by email form
      const invForm = el("form", "art-acc-form");
      const emailIn = el("input");
      emailIn.type = "email";
      emailIn.placeholder = t("Invite by email");
      const pickRole = el("button", "art-qbtn", inviteRole);
      pickRole.type = "button";
      pickRole.onclick = () => {
        openProtoMenu(pickRole, ROLES.map((r) => ({ v: r, literalName: true, name: r })), inviteRole, (picked) => {
          inviteRole = picked;
          pickRole.textContent = picked;
        }, t("Default role"));
      };
      const sendBtn = el("button", "pri", t("Send invite"));
      sendBtn.type = "submit";
      invForm.append(emailIn, pickRole, sendBtn);
      invForm.onsubmit = async (e) => {
        e.preventDefault();
        const em = emailIn.value.trim();
        if (!em) return;
        try {
          const next = await api("artifacts/share-access", { id: a.id, action: "set", inviteEmail: em, inviteRole });
          emailIn.value = "";
          status(t("Access settings updated"), "ok");
          renderAccess(next);
        } catch (err) { statusErr(err); }
      };
      body.append(invForm);

      // Invited people list
      body.append(el("div", "art-acc-sec", t("Invited people")));
      const acl = Array.isArray(st.acl) ? st.acl : [];
      if (!acl.length) {
        body.append(el("div", "art-acc-empty", t("No invited people yet")));
      } else {
        for (const item of acl) {
          const r = el("div", "art-acc-item");
          r.append(el("span", "", (item.label || item.subject) + " · " + t("Role: {role}", { role: item.role })));
          const rm = el("button", "text", t("Remove"));
          rm.type = "button";
          rm.onclick = async () => {
            try {
              const next = await api("artifacts/share-access", { id: a.id, action: "set", remove: item.subject });
              status(t("Access settings updated"), "ok");
              renderAccess(next);
            } catch (e) { statusErr(e); }
          };
          r.append(rm);
          body.append(r);
        }
      }

      // One-time invite links
      const linkHead = el("div", "art-acc-row");
      linkHead.append(el("div", "art-acc-sec", t("One-time invite links")));
      const mkLink = el("button", "art-qbtn", t("Create invite link"));
      mkLink.type = "button";
      mkLink.onclick = async () => {
        try {
          const lk = await api("artifacts/share-access", { id: a.id, action: "invite_link", inviteRole, maxUses: 1 });
          if (lk?.url) await copy(titled(a, lk.url), t("Invite link copied"));
          await loadAccess();
        } catch (e) { statusErr(e); }
      };
      linkHead.append(mkLink);
      body.append(linkHead);
      const links = Array.isArray(st.links) ? st.links : [];
      if (!links.length) {
        body.append(el("div", "art-acc-empty", t("No active invite links")));
      } else {
        for (const lk of links) {
          const r = el("div", "art-acc-item");
          r.append(el("span", "", t("Role: {role}", { role: lk.role }) + " · " + t("Uses: {used}/{max}", { used: lk.uses || 0, max: lk.maxUses || 1 })));
          const rv = el("button", "text", t("Revoke"));
          rv.type = "button";
          rv.onclick = async () => {
            try {
              const next = await api("artifacts/share-access", { id: a.id, action: "revoke_link", linkId: lk.id });
              status(t("Access settings updated"), "ok");
              if (next && next.access) renderAccess(next);
              else await loadAccess();
            } catch (e) { statusErr(e); }
          };
          r.append(rv);
          body.append(r);
        }
      }

      // Pending access requests
      body.append(el("div", "art-acc-sec", t("Pending access requests")));
      const reqs = (Array.isArray(st.requests) ? st.requests : []).filter((x) => x.status === "pending");
      if (!reqs.length) {
        body.append(el("div", "art-acc-empty", t("No pending requests")));
      } else {
        for (const rq of reqs) {
          const r = el("div", "art-acc-item");
          r.append(el("span", "", (rq.name || rq.visitor) + (rq.note ? " — " + rq.note : "")));
          const grp = el("div", "art-acc-btns");
          const okB = el("button", "art-qbtn", t("Approve request"));
          okB.type = "button";
          okB.onclick = async () => {
            try {
              const next = await api("artifacts/share-access", { id: a.id, action: "decide", requestId: rq.id, decision: "approve", inviteRole: st.defaultRole || "interact" });
              status(t("Access settings updated"), "ok");
              if (next && next.access) renderAccess(next);
              else await loadAccess();
            } catch (e) { statusErr(e); }
          };
          const noB = el("button", "text", t("Deny request"));
          noB.type = "button";
          noB.onclick = async () => {
            try {
              const next = await api("artifacts/share-access", { id: a.id, action: "decide", requestId: rq.id, decision: "deny" });
              status(t("Access settings updated"), "ok");
              if (next && next.access) renderAccess(next);
              else await loadAccess();
            } catch (e) { statusErr(e); }
          };
          grp.append(okB, noB);
          r.append(grp);
          body.append(r);
        }
      }
    }

    await loadAccess();
  }

  // the shared page as its owner sees it there: a one-time code that
  // usemagpie.ai trades for a key this browser keeps (site/live.js)
  async function openShared(a) {
    try {
      const r = await api("artifacts/owner-link", { id: a.id });
      await open(r.url);
    } catch (e) { statusErr(e); }
  }

  // each says whether it was stopped; one shared at both says which it is
  async function unshare(a) {
    if (!await confirmAction(t(a.lan ? "Stop sharing {name} on the internet?" : "Stop sharing {name}?", { name: a.title }), t("Its shared link stops working. It stays on this computer."), t("Stop sharing"))) return false;
    await api("artifacts/unshare", { id: a.id });
    mark(a, { shared: "" });
    status(t("{name} isn't shared any more", { name: a.title }), "ok");
    return true;
  }

  async function unshareLAN(a) {
    if (!await confirmAction(t("Stop sharing {name} on the local network?", { name: a.title }), t("Its link there stops working. It stays on this computer."), t("Stop sharing"))) return null;
    const st = await api("artifacts/lan", { id: a.id, on: false });
    mark(a, { lan: false });
    status(t("{name} isn't shared any more", { name: a.title }), "ok");
    return st;
  }

  async function remove(a) {
    const said = a.shared || a.lan ? t("Its link and its shared link stop working, with every version it has.") : t("Its link stops working, with every version it has.");
    if (!await confirmAction(t("Delete {name}?", { name: a.title }), said, t("Delete"))) return;
    try {
      await api("artifacts/delete", { id: a.id });
      list = list.filter((x) => x.id !== a.id);
      draw();
      status(t("{name} deleted", { name: a.title }), "ok");
    } catch (e) { statusErr(e); }
  }

  function drawFilters(hasOrg) {
    const bar = main.querySelector("#artFilters");
    const folders = [...new Set(list.map((a) => a.folder).filter(Boolean))].sort();
    const show = list.length > 0 && (hasOrg || filter !== "all" || folderFilter || list.length >= 8);
    bar.hidden = !show;
    if (!show) { bar.textContent = ""; return; }
    bar.textContent = "";
    const tabs = [["all", t("All")]];
    if (list.some((a) => a.pinned && !a.archived)) tabs.push(["pinned", t("Pinned")]);
    if (list.some((a) => (a.shared || a.lan) && !a.archived)) tabs.push(["shared", t("Shared")]);
    if (list.some((a) => a.archived)) tabs.push(["archived", t("Archived")]);
    const seg = el("div", "segs art-segs");
    for (const [k, label] of tabs) {
      const b = el("button", "opt" + (filter === k && !folderFilter ? " on" : ""), label);
      b.type = "button";
      b.dataset.filter = k;
      b.onclick = () => { filter = k; folderFilter = ""; draw(); };
      seg.append(b);
    }
    bar.append(seg);
    if (folders.length) {
      const fwrap = el("div", "art-folders");
      for (const f of folders) {
        const b = el("button", "art-fchip" + (folderFilter === f ? " on" : ""), f);
        b.type = "button";
        b.onclick = () => { folderFilter = folderFilter === f ? "" : f; if (folderFilter) filter = "all"; draw(); };
        fwrap.append(b);
      }
      bar.append(fwrap);
    }
  }

  function openTemplateDialog() {
    const dlg = el("dialog", "art-dialog");
    const box = el("div", "art-dbox");
    const grid = el("div", "art-tplgrid");
    const close = el("button", "text", t("Close"));
    close.type = "button";
    const done = () => { dlg.close(); dlg.remove(); };
    close.onclick = done;
    dlg.oncancel = (e) => { e.preventDefault(); done(); };
    for (const tp of types) {
      const card = el("button", "art-tpl");
      card.type = "button";
      card.append(el("b", "", tp.name), el("span", "", tp.description));
      card.onclick = async () => {
        card.disabled = true;
        try {
          const r = await api("artifacts/new", { type: tp.id });
          done();
          if (r?.artifact) {
            list.unshift(here(r.artifact));
            draw();
            status(t("Template created"), "ok");
          }
        } catch (err) { card.disabled = false; statusErr(err); }
      };
      grid.append(card);
    }
    const acts = el("div", "art-dacts");
    acts.append(close);
    box.append(el("h3", "", t("Artifact templates")), grid, acts);
    dlg.append(box);
    document.body.append(dlg);
    dlg.showModal();
  }

  function drawQuickBar() {
    const qb = main && main.querySelector("#artQuick");
    if (!qb) return;
    qb.textContent = "";
    if (types.length) {
      const b = el("button", "art-qbtn", t("New from template"));
      b.type = "button";
      b.onclick = openTemplateDialog;
      qb.append(b);
    }
    const imp = el("button", "art-qbtn", t("Import shared URL"));
    imp.type = "button";
    imp.onclick = () => openPromptDialog({
      title: t("Import shared URL"),
      placeholder: "https://magpieusercontent.com/a/...",
      confirmText: t("Import artifact"),
      onSave: async (u) => {
        if (!u) return;
        const r = await api("artifacts/import", { url: u });
        if (r?.artifact) {
          list.unshift(here(r.artifact));
          draw();
          status(t(r.codeStayed ? "Imported artifact {name}. Its server code stays with its author." : "Imported artifact {name}", { name: r.artifact.title }), "ok");
        }
      },
    });
    const srv = el("button", "art-qbtn", t("Share server"));
    srv.type = "button";
    srv.onclick = () => openPromptDialog({
      title: t("Custom share server"),
      value: shareSite || "",
      placeholder: "https://usemagpie.ai",
      hint: t("Leave blank to use usemagpie.ai"),
      onSave: async (u) => {
        const r = await api("artifacts/share-site", { url: u });
        shareSite = r?.url || "";
        status(t("Share server updated"), "ok");
      },
    });
    qb.append(imp, srv);
    qb.hidden = false;
  }

  function draw() {
    if (!main) return;
    const box = main.querySelector("#artList"), find = main.querySelector("#artQ"), foot = main.querySelector("#artFoot");
    const hasOrg = list.some((a) => a.pinned || a.archived || a.folder);
    find.closest(".art-head").hidden = list.length < 8 && !q && !hasOrg;
    drawQuickBar();
    drawFilters(hasOrg);
    const words = q.trim().toLocaleLowerCase();
    let shown = list.filter((a) => {
      if (filter === "archived") return !!a.archived;
      if (a.archived) return false;
      if (filter === "pinned" && !a.pinned) return false;
      if (filter === "shared" && !a.shared && !a.lan) return false;
      if (folderFilter && a.folder !== folderFilter) return false;
      if (words && !(a.title + " " + (a.description || "") + " " + (a.folder || "")).toLocaleLowerCase().includes(words)) return false;
      return true;
    });
    shown = shown.slice().sort((a, b) => (b.pinned ? 1 : 0) - (a.pinned ? 1 : 0));
    if (!loaded) return;
    if (!list.length) {
      foot.hidden = true;
      foot.textContent = "";
      box.replaceChildren(empty());
      return;
    }
    foot.hidden = false;
    foot.textContent = "";
    const gbtn = el("button", "link art-guidebtn", guideOpen ? t("Hide guide") : t("Artifact guide"));
    gbtn.type = "button";
    gbtn.onclick = () => { guideOpen = !guideOpen; draw(); };
    foot.append(gbtn);
    if (guideOpen) foot.append(empty(true));
    if (!shown.length) {
      box.replaceChildren(el("div", "empty-state", t("Nothing matches")));
      return;
    }
    box.replaceChildren(...shown.map(row));
  }

  // With none yet, the page says what one is and how to get one: a few
  // things to ask an agent for, each copied with a click, and which agents
  // can make one, or where to give them the server (the owner, 11-24: the
  // empty page told no one what it was for).
  const ASKS = ["Make a one-page report of this week's git commits, with a chart", "Draw this project's architecture as a diagram", "Make a small Pomodoro timer I can use"];
  function empty(compact) {
    const e = el("div", "empty-state art-empty" + (compact ? " art-guide" : ""));
    if (!compact) e.append(el("b", "", t("No artifacts yet")));
    e.append(el("span", "", t("Ask an agent for a page instead of text: a report, a chart, a prototype or a small tool. It's kept here with every version, to open or share.")));
    const asks = el("div", "art-asks");
    for (const k of ASKS) {
      const b = el("button", "art-ask", t(k));
      b.type = "button";
      b.append(svg(COPY_ICON, 13, 1.4));
      b.title = t("Copy");
      // the glyph alone turns to a check a moment: flashCopied is for a
      // button that is only its glyph, and wiped the words (owner, 11-24)
      b.onclick = async () => {
        await copy(t(k), t("Prompt"));
        b.lastChild.replaceWith(svg(CHECK, 13, 1.7));
        clearTimeout(b.copiedT);
        b.copiedT = setTimeout(() => b.lastChild.replaceWith(svg(COPY_ICON, 13, 1.4)), 1200);
      };
      asks.append(b);
    }
    e.append(asks);
    if (makers) {
      const who = el("div", "art-who");
      const go = el("button", "link", makers.length ? t("Manage") : t("Turn it on in the Library"));
      go.type = "button";
      go.onclick = async () => { if (await window.show("library") !== false) magpie.call("library", "server", "magpie-artifacts"); };
      // a few by name; more as a count, the names on hover (25 filled
      // three lines, owner 11-24)
      if (makers.length > 3) {
        const n = el("span", "", t("{n} agents can make one", { n: makers.length }));
        n.title = listNames(makers);
        who.append(n, " · ");
      } else if (makers.length) who.append(t("Agents that can make one: {names}", { names: listNames(makers) }), " · ");
      else who.append(t("No agent can make one yet."), " ");
      who.append(go);
      e.append(who);
    }
    return e;
  }

  async function load() {
    try {
      const r = await api("artifacts");
      list = (r?.artifacts || []).map(here);
      makers = Array.isArray(r?.agents) ? r.agents : null;
      types = Array.isArray(r?.types) ? r.types : [];
      shareSite = typeof r?.shareSite === "string" ? r.shareSite : "";
      loaded = true;
      draw();
    } catch (e) { statusErr(e); }
  }

  return {
    key: "artifacts",
    title: "Artifacts",
    html: `
  <div class="art-head" hidden><input class="sess-filter" id="artQ" type="search" spellcheck="false" autocomplete="off" placeholder="Find an artifact" aria-label="Find an artifact" data-tp></div>
  <div class="art-quick" id="artQuick" hidden></div>
  <div class="art-filters" id="artFilters" hidden></div>
  <div class="list art-list" id="artList"></div>
  <div class="art-foot" id="artFoot" hidden></div>
`,
    mount(m) {
      main = m;
      main.querySelector("#artQ").oninput = (e) => { q = e.target.value; draw(); };
    },
    open() { return load(); },
    refresh() { return load(); },
    reload() { return load(); },
    relang() { draw(); },
  };
}
