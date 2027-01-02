// Agent introductions, official website links (with magpie's referral params),
// and the uninstalled agents sections (#agentsInstall and #agentsCatalog) on
// the Agents page. app.js imports this lazily on window Agents renders and on
// Details open, so it weighs nothing on the core script budget.

let installsOpen = null; // null: as the list has it (open with no agents)
let installExpanded = null;
let installExpandReq = 0;
let catalogOpen = false;
let catalogExpanded = null;
let catalogExpandReq = 0;
let catalogQuery = "";

const VIA = { script: "Installer", powershell: "PowerShell", brew: "Homebrew", npm: "npm" };
// the VIA values a Node.js package manager gives, whose commands need one here
const PM_VIAS = ["npm", "pnpm", "yarn", "bun"];

function agentDesc(a) {
  if (!a) return "";
  if (a.descriptions) {
    if (a.descriptions[locale]) return a.descriptions[locale];
    const base = locale.split("-")[0];
    if (a.descriptions[base]) return a.descriptions[base];
  }
  return a.description ? t(a.description) : "";
}

function siteLabel(raw) {
  try {
    const u = new URL(raw);
    const host = u.host.replace(/^www\./i, "");
    const p = u.pathname.replace(/\/+$/, "");
    return p && p.length <= 42 ? host + p : host;
  } catch {
    return raw;
  }
}

const safeSite = (u) => typeof u === "string" && /^https?:\/\//i.test(u.trim()) ? u.trim() : "";

function siteLink(a, url) {
  const link = el("a", "link site ag-site", siteLabel(url) + " ↗");
  link.href = url;
  link.target = "_blank";
  link.rel = "noopener noreferrer";
  link.dataset.url = url;
  link.title = url;
  link.setAttribute("aria-label", t("Open {agent} website", { agent: a.name }));
  link.onclick = (ev) => {
    ev.preventDefault();
    ev.stopPropagation();
    api("open", { url }).catch(statusErr);
  };
  return link;
}

window.agentAboutRows = function (a, kv, line) {
  const desc = agentDesc(a);
  if (desc) kv(t("About"), el("p", "ag-about-desc", desc));
  const url = safeSite(a.website);
  if (url) kv(t("Website"), line(siteLink(a, url)));
};

// agentMenuRows: where the models picked here show in the agent, and that a
// change waits for its next start, unless it reads the list as it runs
// (agent.MenuLive, Pi Roam)
window.agentMenuRows = function (a, kv, line) {
  const p = [line(t(a.menuLive ? "The models picked here show in {agent}'s model menu; switch among them there."
    : "{agent}'s model menu lists the models picked here; switch among them there. It reads the list as it starts: quit and reopen it after a change.", { agent: a.name }))];
  // its 3p window has no Chinese (GZXYMH on X)
  if (a.id === "claude-desktop" && /^zh/.test(locale)) p.push(el("div", "ag-vl ag-warn ag-desktop-lang")), p[1].append(el("span", "ag-dot"), el("span", "", t("On magpie, Desktop shows Anthropic's gateway window, which has no Chinese; disconnect it for Chinese.")));
  kv(t("In {agent}", { agent: a.name }), ...p);
};

window.agentAboutPanel = function (a) {
  const box = el("div", "ag-exp ag-exp-about");
  const settings = el("div", "ag-settings");
  box.append(settings);
  box.onclick = (e) => e.stopPropagation();
  const kv = (k, ...v) => {
    const r = el("div", "ag-kv");
    const val = el("div", "ag-v");
    val.append(...v);
    r.append(el("div", "ag-k", k), val);
    settings.append(r);
    return val;
  };
  const line = (...parts) => {
    const l = el("div", "ag-vl");
    l.append(...parts);
    return l;
  };
  // Link-imported agent with a gateway-backed model list (Cindy, #10918):
  // show the same Model list chips + Pick button as OpenBot / Codex once added,
  // plus the re-import link so the user can re-send the updated endpoint anytime.
  if (a.import && a.added && listsMenu(a) && a.models) {
    const chips = line();
    chips.classList.add("ag-chips");
    for (const g of a.models.by || []) {
      const c = el("span", "ag-chip");
      if (g.icons?.length) c.append(optionIcon({ icons: g.icons }));
      else if (g.icon) c.append(icon(g.icon));
      c.append(el("span", "", g.name === ROUTING_GROUPS ? t(g.name) : g.name), el("span", "n", String(g.n)));
      chips.append(c);
    }
    const hidden = a.models.listed - a.models.shown;
    if (hidden > 0) chips.append(el("span", "ag-hint", t("{n} hidden", { n: hidden })));
    const pick = el("button", "ag-quiet");
    pick.type = "button";
    pick.append(el("span", "", t("Pick")), el("span", "chev", svg(CHEV_R, 10, 1.6)));
    pick.onclick = (ev) => openAgentModels(a, pick, ev);
    holdAgentModels(a, pick);
    chips.append(pick);
    kv(t("Model list"), chips);
    if (!a.noNames) {
      const v = kv(t("Provider in model names")), put = () => v.append(line(agentSuffixPick(a)));
      window.agentSuffixPick ? put() : import("./agentsuffix.js").then(put, () => {});
    }
    kv(t("Import link"), line(importButton(a)));
  }
  window.agentAboutRows(a, kv, line);
  // Claude Desktop's sessions, kept the same while it is off magpie too
  window.deskSessions?.(a, kv); // desktopsessions.js
  return box;
};

function disclosureBtn(open, onToggle) {
  const b = el("button", "ag-link" + (open ? " open" : ""));
  b.type = "button";
  b.setAttribute("aria-expanded", String(open));
  b.append(el("span", "", open ? t("Collapse") : t("Details")));
  if (!open) b.append(el("span", "chev", svg(CHEV_R, 10, 1.6)));
  b.onclick = (e) => {
    e.stopPropagation();
    onToggle();
  };
  return b;
}

function rowDisclose(row, link) {
  row.onclick = (ev) => {
    if (ev.target.closest("button, a, input, label, code, [role], .ag-exp")) return;
    if (!getSelection()?.isCollapsed) return;
    link.click();
  };
}

// installNote: what the commands want. With no Node.js package manager here
// the npm commands can't run until Node.js is installed, and the note says
// to get it from nodejs.org (Sun1090: "curl xxx && npm xxxx").
function installNote(items) {
  // npm's global folder is Node.js's own under Program Files (新v学员 on
  // Discord): npm install -g there wants a terminal opened as administrator
  const admin = items.flatMap((x) => x.commands).find((c) => c.admin)?.admin;
  const note = installNoteFor(items);
  return admin ? note + " " + t("npm installs into {prefix} here, which only an administrator can change: run the npm commands in a terminal opened as administrator, or first move npm's global folder to one of your own (npm config set prefix \"%APPDATA%\\npm\").", { prefix: admin }) : note;
}

function installNoteFor(items) {
  const after = t("Run a command in a terminal, then come back: magpie lists the agent here once it is installed.");
  const npm = items.some((x) => x.commands.some((c) => PM_VIAS.includes(c.via)));
  if (!npm || installPM) return after;
  return t("No Node.js was found here, and no npm, pnpm, yarn or bun either: install Node.js from nodejs.org (npm comes with it), then run one of the commands below in a terminal: magpie lists the agent here once it is installed.");
}

function pluginAgentsRow() {
  const r = el("button", "ag-install-row ag-install-plugins");
  r.type = "button";
  const who = el("div", "ag-install-who");
  const ic = el("span", "puzzle");
  ic.append(svg(PUZZLE, 15, 1.4));
  const name = el("span", "ag-install-name");
  name.append(el("b", "", t("More in Plugins")));
  who.append(ic, name);
  const names = el("span", "ag-install-pnames", pluginAgents.join(t(", ")));
  r.append(who, names, el("span", "chev", svg(CHEV_R, 11, 1.6)));
  r.title = t("Agents magpie has no setup of its own for: install a plugin for one in the Plugins tab, and it is listed here");
  r.onclick = (e) => openPluginAgents(e);
  return r;
}

// openPluginAgents: the Plugins tab, at its Agents
async function openPluginAgents(e) {
  if (mode !== "window") { api("window/main?view=plugins", {}).catch(() => {}); return; }
  if (!await show("plugins")) return;
  window.pluginAgentsTo?.(e);
}

function toggleInstallDetail(id) {
  const req = ++installExpandReq;
  const want = installExpanded === id ? null : id;
  const shut = document.querySelector("#agentsInstall .ag-install-row.expanded > .ag-exp");
  installExpanded = want;
  sheet(shut, false, () => {
    if (req !== installExpandReq || installExpanded !== want) return;
    window.paintAgentInstalls();
    if (want) sheet(document.querySelector(`#agentsInstall .ag-install-row[data-id="${CSS.escape(want)}"] > .ag-exp`), true);
  });
}

function drawCatalogList(listEl, catalog) {
  const q = catalogQuery.trim().toLowerCase();
  const matches = q
    ? catalog.filter((x) => [x.name, x.id, agentDesc(x), x.website || ""].join(" ").toLowerCase().includes(q))
    : catalog;
  if (!matches.length) {
    listEl.replaceChildren(el("div", "ag-catalog-empty", t("No matches.")));
    return;
  }
  const list = el("div", "list ag-catalog-rows");
  for (const x of matches) {
    const abt = hasAgentAbout(x);
    const isOpen = abt && catalogExpanded === x.id;
    const r = el("div", "row ag-cat-row" + (isOpen ? " expanded" : ""));
    r.dataset.id = x.id;
    const who = el("div", "who");
    who.append(el("div", "name", x.name));
    const desc = agentDesc(x);
    if (desc) who.append(el("div", "sub ag-cat-sub", desc));
    r.append(icon(x.icon || x.id), who);
    if (abt) {
      const link = disclosureBtn(isOpen, () => toggleCatalogDetail(x.id, listEl, catalog));
      rowDisclose(r, link);
      r.append(link);
      if (isOpen) r.append(window.agentAboutPanel(x));
    }
    list.append(r);
  }
  listEl.replaceChildren(list);
}

function toggleCatalogDetail(id, listEl, catalog) {
  const req = ++catalogExpandReq;
  const want = catalogExpanded === id ? null : id;
  const shut = listEl.querySelector(".ag-cat-row.expanded > .ag-exp");
  catalogExpanded = want;
  sheet(shut, false, () => {
    if (req !== catalogExpandReq || catalogExpanded !== want || !listEl.isConnected) return;
    drawCatalogList(listEl, catalog);
    if (want) sheet(listEl.querySelector(`.ag-cat-row[data-id="${CSS.escape(want)}"] > .ag-exp`), true);
  });
}

function paintCatalog(anchor, catalog) {
  let cat = $("#agentsCatalog");
  if (!catalog.length) { cat?.remove(); return; }
  if (!cat) {
    cat = el("section", "ag-install ag-catalog");
    cat.id = "agentsCatalog";
    anchor.after(cat);
  } else if (cat.previousElementSibling !== anchor) {
    anchor.after(cat);
  }
  let head = cat.querySelector(":scope > .ag-catalog-head");
  if (!head) {
    head = el("button", "ag-install-head ag-catalog-head");
    head.type = "button";
    head.dataset.unrolls = "";
    cat.prepend(head);
  }
  head.setAttribute("aria-expanded", String(catalogOpen));
  head.replaceChildren(el("span", "", t("More supported agents ({n})", { n: catalog.length })), el("span", "chev", svg(CHEV, 10, 1.8)));
  head.onclick = (e) => {
    e.stopPropagation();
    catalogOpen = !catalogOpen;
    if (!catalogOpen) catalogExpanded = null;
    paintCatalog(anchor, catalog);
    $("#agentsCatalog .ag-catalog-head")?.focus(NO_SCROLL);
  };
  let body = cat.querySelector(":scope > .ag-catalog-body");
  if (!catalogOpen) {
    body?.remove();
    return;
  }
  if (!body) {
    body = el("div", "ag-catalog-body");
    const q = el("input", "words ag-catalog-filter");
    q.type = "search";
    q.value = catalogQuery;
    const listEl = el("div", "ag-catalog-list");
    body.append(q, listEl);
    cat.append(body);
  }
  const q = body.querySelector(":scope > .ag-catalog-filter");
  const listEl = body.querySelector(":scope > .ag-catalog-list");
  q.placeholder = t("Filter agents…");
  q.setAttribute("aria-label", t("Filter agents…"));
  if (q.value !== catalogQuery) q.value = catalogQuery;
  q.oninput = () => {
    catalogQuery = q.value;
    drawCatalogList(listEl, catalog);
  };
  drawCatalogList(listEl, catalog);
}

window.paintAgentInstalls = function () {
  const list = $("#agents");
  if (mode === "panel" || !list) return;
  let box = $("#agentsInstall");
  const here = new Set((state?.agents || []).map((a) => a.id));
  // one listed above by its settings alone, its CLI gone (#843), is
  // offered again too
  const items = installInfo.filter((x) => x.missing || !here.has(x.id));
  const instIDs = new Set(items.map((x) => x.id));
  const catalog = (installCatalog || []).filter((x) => !here.has(x.id) && !instIDs.has(x.id));
  if (!items.length && !pluginAgents.length) {
    box?.remove();
    box = null;
  } else {
    if (!box) {
      box = el("section", "ag-install");
      box.id = "agentsInstall";
      list.after(box);
    }
    const open = installsOpen ?? !(state?.agents || []).length;
    const head = el("button", "ag-install-head");
    head.type = "button";
    head.setAttribute("aria-expanded", String(open));
    head.dataset.unrolls = ""; // it stays put, and its commands open beneath it
    head.append(el("span", "", t("Install another agent ({n})", { n: items.length })), el("span", "chev", svg(CHEV, 10, 1.8)));
    head.onclick = (e) => {
      e.stopPropagation();
      installsOpen = !open;
      window.paintAgentInstalls();
      $("#agentsInstall .ag-install-head")?.focus(NO_SCROLL);
    };
    const parts = items.length ? [head] : [];
    if (open) {
      if (items.length) parts.push(el("p", "ag-install-note", installNote(items)));
      for (const x of items) {
        const abt = hasAgentAbout(x);
        const isOpen = abt && installExpanded === x.id;
        const r = el("div", "ag-install-row" + (abt ? " has-about" : "") + (isOpen ? " expanded" : ""));
        r.dataset.id = x.id;
        const who = el("div", "ag-install-who");
        // one whose settings are left (#843) says so under its name
        const name = el("span", "ag-install-name");
        name.append(el("b", "", x.name));
        if (x.missing) {
          const m = el("span", "ag-install-missing", t("CLI not found"));
          m.title = t("{agent}'s settings are still here, but its command-line program isn't found", { agent: x.name });
          name.append(m);
        }
        who.append(icon(x.icon || x.id), name);
        const cmds = el("div", "ag-install-cmds");
        for (const c of x.commands) {
          const line = el("div", "ag-install-cmd");
          line.append(el("span", "ag-install-via", t(VIA[c.via] || c.via)), el("code", "", c.command), copyBtn(c.command, t("{agent}'s install command", { agent: x.name })));
          cmds.append(line);
        }
        r.append(who, cmds);
        if (abt) {
          const link = disclosureBtn(isOpen, () => toggleInstallDetail(x.id));
          rowDisclose(r, link);
          r.append(link);
          if (isOpen) r.append(window.agentAboutPanel(x));
        }
        parts.push(r);
      }
    }
    // the agents plugins add, installed from Plugins as every plugin is: in
    // sight with the commands folded (the owner: not folded away with them)
    if (pluginAgents.length) parts.push(pluginAgentsRow());
    box.replaceChildren(...parts);
  }
  paintCatalog(box || list, catalog);
};
