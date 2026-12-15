// The sessions plugin's part of Settings: General's Session terminal and
// Privacy's Agents' session history. Run after app.js, whose helpers it
// shares (el, segs, svg, api, writingPrefs, savePrefs, openProtoMenu,
// status), and before start.js draws Settings; drawn whether the plugin is
// on or off.

// a Mac's, and Windows' and Linux's when a terminal is found there; the
// Sessions page's Settings › asks it too
window.sessionTerminalShows = (s) => !web && (document.body.classList.contains("mac") || !!s?.terminalApps?.length);

function renderSessionTerminal(s, keep) {
  const row = $("#sessionTerminalRow");
  const mac = document.body.classList.contains("mac");
  const apps = [...(s.terminalApps || [])];
  row.hidden = !sessionTerminalShows(s);
  if (row.hidden) return;
  const select = $("#sessionTerminalSelect");
  if (mac && !apps.some((app) => app.id === "com.apple.Terminal")) apps.unshift({ id: "com.apple.Terminal", name: "Terminal" });
  const chosen = s.sessionTerminal || "system";
  // a default that is not a terminal opens Terminal, as the server does
  const defaultApp = apps.find((app) => app.id === s.terminalDefault) || apps.find((app) => app.id === "com.apple.Terminal") || apps[0];
  const options = [{ id: "system", name: t("System default ({name})", { name: defaultApp.name }) }];
  for (const app of apps) {
    if (app.id === defaultApp.id && app.id !== chosen) continue;
    options.push({ id: app.id, name: app.id === defaultApp.id ? t("{name} (fixed)", { name: app.name }) : app.name });
  }
  if (!options.some((app) => app.id === chosen)) {
    options.push({ id: chosen, name: t("Unavailable app ({id})", { id: chosen }) });
  }
  // the app's own menu, not a native select
  select.dataset.value = chosen;
  select.replaceChildren(el("span", "", options.find((app) => app.id === chosen).name), svg(CHEV, 11, 1.6));
  select.onclick = (e) => {
    e.stopPropagation();
    if (select.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(select, options.map((app) => ({ v: app.id, name: app.name, note: "", literalName: true })), chosen, (v) => {
      if (v === chosen) return;
      // drawn at once; the save draws it again with what was kept
      select.dataset.value = v;
      select.firstChild.textContent = options.find((app) => app.id === v).name;
      savePrefs({ ...keep, sessionTerminal: v === "system" ? "" : v });
    }, "Session terminal", "sess-menu");
  };
}

// renderSessionReads: which agents' own session history magpie reads
// (RustCats on X: a new install showed every agent's sessions before
// anyone agreed). The Sessions page asks once; here it changes later.
// "Agents found later" is whether an agent with no row of its own is
// read, and drawn from the settings at once; each agent found on this
// computer has a row of its own, read from /api/sessions/reads when the
// Privacy part is shown (loadSessionReads).
let sessionReads = null; // /api/sessions/reads, as last read
let sessionReadsSeq = 0;
function renderSessionReads(s) {
  const box = $("#sessionReadsList");
  const r = sessionReads || { asked: !!s?.sessionReads?.asked, all: !!s?.sessionReads?.all, found: [] };
  // gateway mode reads no agent's session history here, whatever these
  // say (ownSessionsOff), so they are left out
  const gw = !!(s?.gatewayOn || r.gateway);
  box.hidden = gw;
  box.previousElementSibling.hidden = gw;
  if (gw) return;
  const save = (body) => {
    const n = ++sessionReadsSeq;
    writingPrefs(api("sessions/reads", body))
      .then((got) => { if (n === sessionReadsSeq) { sessionReads = got; renderSessionReads(prefs); } })
      .catch((e) => { status(t(e.message), "err"); renderSessionReads(prefs); });
  };
  const row = (name, sub, on, fn) => {
    const rw = el("div", "row pref");
    const who = el("div", "who");
    who.append(el("div", "name", name));
    if (sub) who.append(el("div", "sub", sub));
    const val = el("div", "val");
    val.append(segs([["off", t("Off")], ["on", t("On")]], on ? "on" : "off", (v) => {
      if ((v === "on") !== on) fn(v === "on");
    }));
    rw.append(who, val);
    return rw;
  };
  const rows = [row(t("Agents found later"), t("Read the session history of an agent with no row here, one installed later too. Off, magpie reads only the agents turned on below; what its gateway served is counted either way"),
    r.asked && r.all, (on) => {
      // the agents with a row keep what their rows show
      const agents = {};
      for (const a of r.found || []) agents[a.agent] = !!a.on;
      save(Object.keys(agents).length ? { all: on, agents } : { all: on });
    })];
  for (const a of r.found || []) {
    const rw = row(a.name, "", a.on, (on) => save({ agents: { [a.agent]: on } }));
    rw.dataset.agent = a.agent;
    rows.push(rw);
  }
  // a row lit by a link (openSettingsAt) keeps its light through the read
  const lit = [...box.children].findIndex((e) => e.classList.contains("flash"));
  box.replaceChildren(...rows);
  if (lit >= 0) rows[lit]?.classList.add("flash");
}
function loadSessionReads() {
  const n = ++sessionReadsSeq;
  api("sessions/reads").then((got) => {
    if (n !== sessionReadsSeq) return;
    sessionReads = got;
    renderSessionReads(prefs);
  }).catch(() => {}); // the row drawn from the settings stays
}

// renderGatewayKeep: how long, and how much of the disk, the gateway
// conversations magpie records are kept (wangdepan on X). Privacy's
// Advanced, open when either isn't the default; 0 is the default (7 days,
// 256 MiB), -1 keeps for ever or has no limit. A value set some other way
// (magpie settings set) is in its menu too. The Sessions page words its
// recording card and trash note from the same (gatewayKeepWords).
const gatewayKeepDays = (s) => s?.gatewayKeepDays || 7;
const gatewayKeepMB = (s) => s?.gatewayKeepMB || 256;
const gatewayDaysName = (n) => n < 0 ? t("Forever") : n === 1 ? t("1 day") : t("{n} days", { n });
const gatewaySizeName = (n) => n < 0 ? t("No limit") : n >= 1024 && n % 1024 === 0 ? n / 1024 + " GiB" : n + " MiB";
window.gatewayKeepWords = (s) => {
  const d = gatewayKeepDays(s), m = gatewayKeepMB(s);
  const days = gatewayDaysName(d), size = gatewaySizeName(m);
  return d < 0 ? (m < 0 ? t("with no time or size limit") : t("with no time limit, up to {size}", { size }))
    : m < 0 ? t("for up to {days}, with no size limit", { days }) : t("for up to {days} ({size})", { days, size });
};
// the days the trash keeps them too, or 0 for ever
window.gatewayKeepDaysOf = (s) => Math.max(gatewayKeepDays(s), 0);
function renderGatewayKeep(s, keep) {
  // none while Sessions is off; its rows leave with it if turned off after
  if (featuresOff.has("sessions")) return void privacyFold("keep", []);
  const pick = (id, name, now, list, word, save) => {
    const rw = el("div", "row pref");
    rw.id = id;
    const who = el("div", "who");
    const nm = el("div", "name", t(name));
    nm.dataset.en = name; // found by its English name too (finder.js)
    who.append(nm);
    const b = el("button", "sess-pick pref-pick");
    b.type = "button";
    b.setAttribute("aria-label", t(name));
    menuOpener(b);
    b.append(el("span", "", word(now)), svg(CHEV, 11, 1.6));
    const opts = [...new Set([...list, now])].sort((a, c) => (a < 0) - (c < 0) || a - c);
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(b, opts.map((v) => ({ v, name: word(v), note: "", literalName: true })), now, (v) => {
        if (v === now) return;
        b.firstChild.textContent = word(v);
        save(v);
      }, name, "sess-menu");
    };
    const val = el("div", "val");
    val.append(b);
    rw.append(who, val);
    return rw;
  };
  const rows = [
    pick("gatewayKeepDaysRow", "Keep recorded gateway conversations", gatewayKeepDays(s), [1, 3, 7, 14, 30, 90, 365, -1], gatewayDaysName,
      (v) => savePrefs({ ...keep, gatewayKeepDays: v })),
    pick("gatewayKeepMBRow", "Disk space for recorded gateway conversations", gatewayKeepMB(s), [64, 256, 1024, 4096, 16384, -1], gatewaySizeName,
      (v) => savePrefs({ ...keep, gatewayKeepMB: v }))];
  for (const r of rows) r.dataset.feature = "sessions";
  privacyFold("keep", rows, !!(s?.gatewayKeepDays || s?.gatewayKeepMB));
}
