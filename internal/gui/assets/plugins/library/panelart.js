// The tray panel's newest artifacts (docs/subsystems/artifacts.md, Asked
// on X by @WJaunita45604): the panel's Artifacts tab, beside Agents (moved
// out of the Agents tab's list for Phoen1xCode on Discord), the five pages
// agents made last, each opened in the browser as Work › Artifacts opens
// it, and Open Artifacts for the rest in the window. With none, or with
// the Library turned off, the tab isn't there. Read each time the panel is
// shown (at most once in two seconds), and only the five
// (/api/artifacts?recent=5): what it shows is what the page shows, read
// from this computer.
//
// Shown by default, and a user who would rather not have it hides it from
// its own menu, a right-click on the tab (or on the list's head): Hide in
// panel saves panelArtHidden (POST /api/settings/panel-art), and nothing
// is read while it is set. Settings › General brings it back with a row
// beside the tray's options, there only while it is hidden (panelArtBack
// below, drawn with Get started's by navpages.js).
(() => {
  // the window's Settings › General row
  window.panelArtBack = function () {
    const row = $("#panelArtRow");
    if (!row) return;
    row.hidden = gatewayMode || !(prefs || state?.settings)?.panelArtHidden;
    if (row.hidden || row.querySelector("button")) return;
    const b = el("button", "text", t("Show"));
    b.type = "button";
    b.onclick = async () => {
      b.disabled = true;
      try {
        prefs = await writingPrefs(api("settings/panel-art", { hidden: false }));
        state.settings = prefs;
        status(t("Artifacts are back in the panel"), "ok");
      } catch (err) {
        statusTErr(err);
      }
      b.disabled = false;
      window.panelArtBack();
    };
    row.append(b);
  };
  if (mode !== "panel") return;
  const box = $("#panelArt");
  if (!box) return;
  const N = 5, DOC = "M4.5 2.5h5l3 3v8h-8zM9.5 2.5v3h3M6.5 8.5h4M6.5 11h3";
  const list = box.querySelector(".list");
  let readAt = -1e9, arts = [], ready = false;
  box.querySelector(".pa-all").onclick = (e) => { api("window/main?view=artifacts", {}); e.currentTarget.blur(); };
  const open = (url) => api("open", { url }).catch(statusErr);
  const off = () => featuresOff.has("library") || !!state?.settings?.panelArtHidden;
  const tab = $('#ptabs [data-ptab="art"]');
  tab.oncontextmenu = box.querySelector(".row-head").oncontextmenu = (ev) => {
    ev.preventDefault();
    openRowMenu(ev.currentTarget, [{ name: "Hide in panel", icon: EYE_OFF, run: hide }], { x: ev.clientX, y: ev.clientY });
  };
  // gone at the click and said so, not once the setting is written, which
  // took seconds (chen on Discord, 12-18, of the Routing panel's Hide); a
  // write that fails brings the tab back and says why
  async function hide() {
    const was = state.settings?.panelArtHidden;
    state.settings = { ...state.settings, panelArtHidden: true };
    draw();
    status(t("Artifacts hidden; Settings › General brings them back"), "ok");
    try {
      prefs = await writingPrefs(api("settings/panel-art", { hidden: true }));
      state.settings = prefs;
      arts = [];
    } catch (err) {
      state.settings = { ...state.settings, panelArtHidden: was };
      draw();
      statusTErr(err);
    }
  }

  function row(a) {
    const r = el("div", "row art-row pa-row");
    r.dataset.id = a.id;
    r.tabIndex = 0;
    r.setAttribute("role", "link");
    r.title = a.description || a.title;
    const ic = el("span", "art-ic");
    ic.append(svg(DOC, 16, 1.4));
    r.append(ic, el("span", "name", a.title), el("span", "pa-ago", ago(a.updated)));
    r.onclick = () => open(a.url);
    r.onkeydown = (e) => { if (e.key === "Enter" && e.target === r) open(a.url); };
    return r;
  }

  // none, or hidden: no tab, and a panel on it goes to Agents, as the
  // Allowances tab does with no plan (renderPanelQuota)
  function draw() {
    const none = !arts.length || off(), was = box.hidden;
    box.hidden = none;
    list.replaceChildren(...(none ? [] : arts.map(row)));
    if (tab.hidden !== none) {
      tab.hidden = none;
      if (!(none && panelTab === "art")) slide($("#ptabs"), "ptabs");
    }
    if (none && panelTab === "art") setPanelTab("agents");
    else if (!(was && none)) fit();
  }

  async function read() {
    // the settings first: hidden, nothing is read (load() calls this once
    // they are there, the kept ones and then the fresh)
    if (!ready) return;
    if (off()) { arts = []; return draw(); }
    if (performance.now() - readAt < 2000) return draw(); // "just now" moves on
    readAt = performance.now();
    try {
      const r = await api("artifacts?recent=" + N);
      arts = (r?.artifacts || []).slice(0, N);
    } catch { return arts.length || draw(); } // one not read keeps what is shown, and none shown no tab
    draw();
  }

  window.panelArt = () => { ready = true; read(); };
  document.addEventListener("visibilitychange", () => { if (!document.hidden) read(); });
  addEventListener("focus", read);
})();

// agentEnvActs: an agent row's menu item on the Agents page (app.js
// openAgentMenu) that adds a variable for that agent alone (SecSummers on
// X), for an agent magpie can give one (agentJSON.Env); with its settings,
// as one more of its own. Kept here and not with the Library page's code,
// which the tray panel, whose agents have the item too, reads late
// (panelparts.js)
window.agentEnvActs = (a) => a.env && !gatewayMode && !featuresOff.has("library")
  ? [{ name: t("Add environment variable"), literal: true, icon: "M5.5 3.5h-1.5v9h1.5 M10.5 3.5h1.5v9h-1.5 M6.5 8h3", sep: !agentPrefsOf(a) && !a.fields.length, run: async () => { if (await show("library") !== false) magpie.call("library", "env", a.id); } }]
  : [];

// libWay: a row's way to give agents magpie's own server name in the
// Library, or to turn it on; none in gateway mode (#2091, matrix0487).
// Settings' rows draw it (app.js, plugins/search), at render time, once
// app.js is up. Here, not in client.js: the tray panel's page starts
// without that one, and an agent's settings open in the panel too.
function libWay(name, label, cls) {
  if (gatewayMode) return [];
  const libOff = featuresOff.has("library");
  const go = el("button", "link " + cls, libOff ? t("Turn on the Library") : label);
  go.type = "button";
  go.onclick = async () => {
    if (!libOff) {
      if (await show("library") !== false) magpie.call("library", "server", name);
      return;
    }
    go.disabled = true;
    try {
      const next = await api("plugins/builtin", { id: "library", on: true });
      if (state.settings) state.settings.builtins = next;
      applyFeatures(next);
      status(t("The Library is on"), "ok", 1500);
      renderSettings();
    } catch (err) {
      go.disabled = false;
      status(t(err.message), "err");
    }
  };
  const line = el("div", "sub lib-way");
  line.append(go);
  return [line];
}

// libHidden: an entry is hidden on the Library's pages with the plugin's
// agent it covers, the same client (TRAE CN with trae-local,
// one_client.go), with every detected host app that shares its folder
// when the CLI itself isn't here (GitHub Copilot with VS Code /
// Copilot (JetBrains), #10798), as with its own id
function libHidden(a) {
  return isHidden(a)
    || !!a.covers?.some((id) => isHidden({ id }))
    || !!(a.sharedBy?.length && a.sharedBy.every((id) => isHidden({ id })));
}

// libTabs: the Library's tabs, [id, name]: the few that need no agent on
// this computer, or every one; n is what follows a name that is counted,
// more what only some have. Here, as the window's sidebar lists them
// before the Library's own script is read (windowparts.js).
function libTabs(few, n = () => "", more = []) {
  const all = [
    ["instructions", t("Instructions")],
    ["memory", t("Memory")],
    ["mcp", t("MCP servers") + n("mcp")],
    ["skills", t("Skills") + n("skills")],
  ];
  return few ? all : [
    ...all,
    ["hooks", t("Hooks") + n("hooks")],
    ["env", t("Environment variables") + n("env")],
    ["subagents", t("Subagents") + n("subagents")],
    ["commands", t("Slash commands") + n("commands")],
    ["rules", t("Rules") + n("rules")],
    ["plugins", t("Claude plugins") + n("plugins")],
    ["rtk", "RTK"],
    ["bili", "billion-context"],
    ["ctxmode", "context-mode"],
    ...more,
  ];
}
