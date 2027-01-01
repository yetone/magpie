// The Gateway page (plugins/gateway): the gateway's state and its keys
// (keys.js), how to connect a client, its models and its recent calls. It
// is a page the plugin adds to the window (kernel.js): its markup is the
// html below, and the shell draws it through its hooks — loading before
// the state is in, draft from the state kept, render with the new one —
// behind the kernel's error boundary.
//
// Classic script, loaded before app.js: what runs as it loads touches
// neither the page nor app.js; mount, at magpie.start, wires the page.

// the gateway tab's choices, kept per machine
const gwParams = new URLSearchParams(location.search);
let flavor = gwParams.get("flavor") || localStorage.getItem("magpie.flavor") || "openai"; // which API the snippets speak
let lang = gwParams.get("lang") || localStorage.getItem("magpie.lang") || "shell";        // which snippet
let snipOS = localStorage.getItem("magpie.snipOS") || "";                               // the shell the Shell and curl snippets are for (#1514)
let exampleModel = localStorage.getItem("magpie.model") || "";  // the model picked for the snippets, "" none
let decideModel = localStorage.getItem("magpie.decideModel") || ""; // the System One snippets' decision model
// Connect folded away under its heading: folded until it is opened, as it
// is set up once and seldom read again (the owner)
let connectFolded = true;
try { connectFolded = localStorage.getItem("magpie.gwConnectFolded") !== "0"; } catch {}
if (gwParams.get("connect") === "1") connectFolded = false;
const expandedCalls = new Set(); // recent-call ids whose wire bodies are open
const callBodies = new Map(); // callRow → its bodies, read when it is opened (#1521)
// Show request content as the bodies were read (llxth1 on X): switched
// in Settings › Privacy & Security, the bodies read before go; null, read before
// the settings were, which go once they are (it was on in gateway mode)
let hidRead = prefs ? !!prefs.requestTextHidden : null;
const wireOpen = new Set(); // recent-call ids whose HTTP headers are open
// recent calls drawn a page at a time, as many as the plugin's setting
// says (callsPage)
let callsPage = 20;
let callsShown = callsPage;

// What the page was last drawn from. A change made on another page (a
// provider's models, on Providers) puts its own reply in providers before
// the reader is back here, so the list a read replaces no longer says what
// this page shows (iola1999, #11509).
let drawnFrom = null; // { list, says, hid }
// what it says beside the list: in which language, and with the keys or not
const pageSays = () => locale + (gwKeysShown() ? " keys" : "");

function renderGatewayLoading() {
  drawnFrom = null;
  const page = $("#view-gateway");
  page.classList.add("loading");
  page.setAttribute("aria-busy", "true");
  $("#connectNote").textContent = "";
  $("#callsNote").textContent = "";
  $("#copyModels").hidden = $("#agentsFor").hidden = true;

  const gateway = $("#gateway");
  gateway.replaceChildren();
  const mark = el("span", "skeleton gw-sk-dot");
  const who = el("div", "who gw-sk-who");
  who.append(el("span", "skeleton gw-sk-title"), el("span", "skeleton gw-sk-sub"));
  gateway.append(mark, who, el("span", "skeleton gw-sk-url"));

  const connect = $("#connect");
  connect.replaceChildren();
  connect.hidden = connectFolded;
  for (let i = 0; i < 4; i++) {
    connect.append(el("span", "skeleton gw-sk-label"));
    const value = el("div", "gw-sk-field");
    value.append(el("span", "skeleton"), el("span", "skeleton short"));
    connect.append(value);
  }

  const models = $("#gwModels");
  models.replaceChildren();
  for (let i = 0; i < 4; i++) {
    const row = el("div", "row model gw-sk-row");
    row.append(el("span", "skeleton gw-sk-model"), el("span", "grow"), el("span", "skeleton gw-sk-provider"));
    models.append(row);
  }

  const activity = $("#activity");
  activity.replaceChildren();
  for (let i = 0; i < 4; i++) {
    const row = el("div", "call gw-sk-call");
    row.append(el("span", "skeleton time"), el("span", "skeleton agent"), el("span", "skeleton model"), el("span", "grow"), el("span", "skeleton result"));
    activity.append(row);
  }
}

function renderGatewayView() {
  if (gatewayHeld(renderGatewayView)) return;
  const page = $("#view-gateway");
  page.classList.remove("loading");
  page.removeAttribute("aria-busy");
  renderGateway();
  renderGatewayPrefs();
  renderConnect();
  renderGatewayModels();
  readAgentsOff();
  drawnFrom = providers && { list: providers, says: pageSays(), hid: !!prefs?.requestTextHidden };
}

// renderGatewayPrefs draws what on the page the settings change: all but
// Connect and the models, which are most of it. The settings read after the
// page was drawn drew all of it a second time.
function renderGatewayPrefs() {
  if (gatewayHeld(renderGatewayPrefs)) return;
  renderGatewayLan();
  renderGatewayOwn();
  const shown = gwKeysShown();
  $("#gatewayKeysBlock").hidden = !shown;
  // with no use for them, the keys are left out; this line says where
  // they come from, as a tunnel to loopback is refused until sharing is
  // on (DD on Discord)
  $("#gatewayKeysOff").hidden = shown;
  if (!shown) gatewayKeyDraft = null;
  if (gatewayKeyDraft === null && gatewayLimit === null && !$("#gatewayKeys .rename-in")) renderGatewayKeys();
  renderActivity();
  // a gateway that hides the Agents page (a container, --gateway, On)
  // lists other computers' agents here, under the keys they call with
  if (gatewayHides("agents")) remoteAgentsAt($("#gatewayKeysBlock"));
  if (drawnFrom) Object.assign(drawnFrom, { says: pageSays(), hid: !!prefs?.requestTextHidden });
}

// alike tells whether two answers of the server say the same but for when a
// thing was last seen. It goes through them side by side: to write two
// lists of some hundred models out as text and compare that was ten times
// the work.
function alike(a, b) {
  if (!a || !b || typeof a !== "object" || typeof b !== "object" || Array.isArray(a) !== Array.isArray(b)) return false;
  if (Array.isArray(a)) return a.length === b.length && a.every((x, i) => x === b[i] || alike(x, b[i]));
  for (const k in a) if (a[k] !== b[k] && k !== "seen" && !alike(a[k], b[k])) return false;
  for (const k in b) if (!(k in a) && k !== "seen") return false;
  return true;
}

// followGateway draws the page again when something on it changed since it
// was drawn, and when only the calls did, only them (an account's last
// sign-in check isn't on it). It says whether all of it was drawn.
function followGateway() {
  const was = drawnFrom;
  const rest = (p) => ({ ...p, gateway: { ...p.gateway, calls: 0 } });
  if (!was || was.says !== pageSays() || was.list !== providers && !alike(rest(was.list), rest(providers))) {
    renderGatewayView();
    return true;
  }
  const hid = !!prefs?.requestTextHidden;
  const calls = was.hid !== hid || was.list.gateway.calls !== providers.gateway.calls && !alike(was.list.gateway.calls, providers.gateway.calls);
  drawnFrom = { ...was, list: providers, hid };
  if (calls && !gatewayHeld(renderActivity)) renderActivity();
  return false;
}

// Gateway keys are wanted while shared, and by a web page listed in
// Settings, which is refused without one, shared or not: such a page's
// user was sent here for a key and found none
function gwKeysShown() {
  return !!(providers?.gateway.lan || prefs?.corsOrigins?.length);
}

// The page's own settings, under the calls they are about (Recent calls at
// a time, drawn from the plugin's schema), and where the gateway's port,
// allow list and model ids are set: the switch, settings and page of one
// feature lead to each other (netube99 on X)
function renderGatewayOwn() {
  const box = $("#gwOwn");
  if (!box) return; // the page isn't drawn (yet, or any more)
  const f = prefs?.builtins?.find((x) => x.id === "gateway");
  // a section of its own, not a second card against the calls' (the
  // owner, 11-09)
  $("#gwOwnHead").hidden = !f;
  if (!f) {
    box.replaceChildren();
    if (!prefs) loadPrefs().then(() => view === "gateway" && providers && box.isConnected && renderGatewayPrefs(), () => {});
    return;
  }
  const rows = f.schema ? magpie.ui.form(f.schema, f.config, async (change) => {
    try {
      applyFeatures(prefs.builtins = state.settings.builtins = await api("plugins/builtin", { id: "gateway", config: change }));
      status(t("Saved"), "ok", 1500);
    } catch (err) { status(t(err.message), "err"); }
    renderGatewayOwn();
  }) : [];
  const r = el("div", "row pref"), go = el("button", "text", t("Settings") + " › " + $("#setTab-network").textContent);
  go.type = "button";
  go.onclick = (e) => openSettingsAt(e, "network", "#portList .row");
  r.append(go);
  box.replaceChildren(...rows, r);
}

// The status card's button (leslie_luo on Discord: told to quit the older
// magpie serving the gateway, with no way to tell which one it was): with
// an older magpie on the port it quits that one, checked to be magpie by
// its process, and this one serves the gateway at once; otherwise it
// restarts the gateway this one serves, or starts it. A magpie of this
// version or newer serving it gets none: that one is not to be quit here.
// What stood in the way stays under it until the gateway's state changes.
let gatewayFix = { busy: false, err: "", when: "" };
const gatewayFixWhen = (g) => [g.running, g.mine, g.version || ""].join("|");
function gatewayFixButton(g, older) {
  // paused (gatewaypause.go): resumed, its agents connected again
  if (g.paused) {
    const b = el("button", "text action gw-fix", t("Resume gateway"));
    b.disabled = gatewayFix.busy;
    b.onclick = async () => {
      gatewayFix = { busy: true, err: "", when: gatewayFixWhen(g) };
      b.disabled = true;
      await setGatewayPaused(false);
      gatewayFix = { busy: false, err: "", when: "" };
      renderGateway();
    };
    return b;
  }
  if (g.running && !g.mine && !older) return null;
  // bordered: a plain text button read as words on the card in dark mode
  const b = el("button", "text action gw-fix");
  b.textContent = gatewayFix.busy
    ? (older ? t("Quitting magpie {v}…", { v: g.version }) : t(g.running ? "Restarting the gateway…" : "Starting the gateway…"))
    : (older ? t("Quit magpie {v} and take over", { v: g.version }) : t(g.running ? "Restart gateway" : "Start gateway"));
  b.disabled = gatewayFix.busy;
  b.onclick = async () => {
    const when = gatewayFixWhen(g);
    gatewayFix = { busy: true, err: "", when };
    renderGateway();
    let out;
    try { out = await api(older ? "gateway/take-over" : "gateway/restart", {}); } catch (e) { out = { reason: "error", error: e.message }; }
    gatewayFix = { busy: false, err: out?.ok ? "" : gatewayFixSays(out || {}), when };
    try { await loadProviders(); } catch {}
    renderGateway();
  };
  return b;
}
// gatewayFixSays is why a take-over or a restart didn't go, in the page's
// language, naming the process it was
function gatewayFixSays(o) {
  const p = { port: o.port || "", pid: o.pid || "", path: o.path || "", v: o.version || "", error: o.error || "", name: o.name || "", alt: o.alt || "8443" };
  switch (o.reason) {
    case "not-magpie": return t("Port {port} is held by {path} (pid {pid}), which isn't magpie, so magpie leaves it alone. Quit it yourself, or move the gateway to another port in Settings.", p);
    // leslie_luo on Discord: an old magpie in OrbStack, its helper named
    // as the program to quit
    case "container": return t("Port {port} is forwarded by {path} (pid {pid}) to a container or a VM: the magpie {v} answering there runs inside it, out of this magpie's reach. Stop that container (docker ps lists it, docker stop <name> stops it, or stop it in OrbStack or Docker Desktop), or move this magpie's gateway to another port in Settings.", p);
    case "unseen": return t("magpie can't see which process holds port {port}: it runs as another user or as administrator. Quit it there.", p);
    case "denied": return t("magpie {v} (pid {pid}, {path}) runs as another user or as administrator, so this magpie can't quit it. Quit it there.", p);
    case "stuck": return t("magpie {v} (pid {pid}) didn't quit. End it in your system's process list (Activity Monitor, Task Manager).", p);
    case "respawned": return t("Something started magpie on port {port} again at once ({path}, pid {pid}): a login item or a service keeps it running (a LaunchAgent, a systemd unit, a scheduled task). Remove that, then try again.", p);
    // Shen Bao on Discord: Windows keeps the port for Hyper-V, WSL or
    // Docker, and no program has it for netstat to show
    case "reserved": return t("Windows reserves port {port} for Hyper-V, WSL or Docker. Move the gateway to another port in Settings, or as administrator run net stop winnat, then net start winnat. To check: netsh interface ipv4 show excludedportrange protocol=tcp", p);
    // pluoki on X: Tailscale's serve on the gateway's port number, found
    // only by trial and error; the program is named when it can be read
    case "taken": return o.reserved
      ? gatewayFixSays({ ...o, reason: "reserved" })
      : o.tailscale
      ? t("Tailscale's serve or funnel has port {port}. Point it at magpie from another port: tailscale serve --https={alt} http://127.0.0.1:{port} (or move the gateway to another port in Settings).", p)
      : p.name && !p.path
      ? t("Port {port} is in use by {name} (pid {pid}): quit it, or move the gateway to another port in Settings.", p)
      : p.pid
      ? t("Port {port} is in use by {path} (pid {pid}): quit it, or move the gateway to another port in Settings.", p)
      : t("Port {port} is in use by another program: quit it, or move the gateway to another port in Settings.", p);
    case "other": return t("magpie {v} serves the gateway, and it isn't older than this one: quit it there to serve the gateway here.", p);
  }
  return t("The gateway couldn't be served here: {error}", p);
}

// gatewaySkewLine: a magpie of another version serves the gateway in this
// one's place (gui/gateway_older.go). matrix0487 on Discord: the app wrote pi
// a model its older gateway didn't know, pi said 404 "add a provider in
// magpie first", and only the Gateway page told of the older magpie. Said
// over the Agents list, in the panel and the window, until it is gone: an
// older copy of the app is taken over by itself once idle; any other is
// the user's to update or quit, here with the Gateway page's own button.
let gwSkewFix = { busy: false, err: "", pid: 0 };
function gatewaySkewLine(list) {
  let box = $("#gwSkew");
  const o = state.gatewayOther;
  if (!o || !o.version) {
    if (box) box.hidden = true;
    return;
  }
  if (!box) {
    box = el("div", "gw-skew");
    box.id = "gwSkew";
    ($("#agentsLead") || list).before(box);
  }
  box.hidden = false;
  if (gwSkewFix.pid !== (o.pid || 0)) gwSkewFix = { busy: false, err: "", pid: o.pid || 0 };
  const p = { v: o.version, mine: o.mine, n: o.busy || 0 };
  let head, why, quit = false;
  if (o.replacing) {
    head = t("magpie {v}, an older copy of this app, still serves the gateway", p);
    why = o.busy > 0
      ? t(o.busy === 1 ? "This magpie ({mine}) takes it over once its {n} request in flight finishes; until then agents' requests go through magpie {v}." : "This magpie ({mine}) takes it over once its {n} requests in flight finish; until then agents' requests go through magpie {v}.", p)
      : o.busy < 0
        ? t("This magpie ({mine}) takes it over once it has no request in flight; until then agents' requests go through magpie {v}.", p)
        : t("This magpie ({mine}) takes it over in a moment.", p);
  } else if (o.older) {
    head = t("The gateway is served by magpie {v}, older than this app ({mine})", p);
    why = o.serves === "serve"
      ? t("It runs as magpie serve, in a terminal or as the service. Agents' requests go through it without this version's fixes, and models set up here may not reach them. Update that magpie and start it again (magpie daemon restart, for the service), or quit it here and this app serves the gateway.", p)
      : t("Agents' requests go through it without this version's fixes, and models set up here may not reach them. Quit it here and this app serves the gateway at once.", p);
    quit = true;
  } else if (o.newer) {
    head = t("The gateway is served by magpie {v}, newer than this app ({mine})", p);
    why = t("Agents' requests go through it, and what this app writes for them may not match it. Update this magpie, or quit the newer one there.", p);
  } else {
    head = t("The gateway is served by magpie {v}, a different build from this app ({mine})", p);
    why = t("Agents' requests go through it, and what this app writes for them may not match it. Quit it there for this app to serve the gateway.", p);
  }
  const card = el("div", "deprecation");
  card.setAttribute("role", "note");
  const body = el("div", "dep-body");
  body.append(el("div", "dep-head", head), el("p", "dep-why", why));
  if (gwSkewFix.err) body.append(el("p", "dep-why gw-skew-err", gwSkewFix.err));
  card.append(el("span", "dep-dot"), body);
  if (quit) {
    const acts = el("div", "dep-acts");
    const b = el("button", "text action", gwSkewFix.busy ? t("Quitting magpie {v}…", p) : t("Quit magpie {v} and take over", p));
    b.disabled = b.classList.toggle("busy", gwSkewFix.busy);
    b.onclick = async () => {
      gwSkewFix = { busy: true, err: "", pid: o.pid || 0 };
      gatewaySkewLine(list);
      let out;
      try { out = await api("gateway/take-over", {}); } catch (e) { out = { reason: "error", error: e.message }; }
      gwSkewFix = { busy: false, err: out?.ok ? "" : gatewayFixSays(out || {}), pid: o.pid || 0 };
      try { state = await api("state"); } catch {}
      renderAgents();
    };
    acts.append(b);
    card.append(acts);
  }
  box.replaceChildren(card);
}

// openChatPage opens the gateway's chat page in the browser of whoever
// looks at this page. On a page another computer opened (remotePage: the
// app's Browser access, magpie web, the Docker image), 127.0.0.1 is that
// computer's own, which has no magpie (GeorgeGogoC on X). Shared, the page
// opens at the address this one was opened at (gwShown: pageAt), whose
// port hands the chat page to the gateway, which asks a gateway key there.
// Not shared, no address of magpie's answers that computer's browser, so
// nothing opens and the line says to share it, on the switch below.
function openChatPage(g) {
  if (remotePage && !g.lan) return status(t("Another computer opens the chat page only while magpie is shared: choose Local network below"), "err");
  return api("open", { url: gwShown(g) + "/deepseek-chat/" }).catch(statusErr);
}

// The status card: the gateway's mark, its state and what it does, and the
// button that fixes what stands in its way.
const GW_GLYPH = '<svg viewBox="0 0 20 20" width="16" height="16" aria-hidden="true"><g fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="14" height="5" rx="1.5"/><rect x="3" y="11" width="14" height="5" rx="1.5"/></g><circle class="led" cx="6.2" cy="6.5" r="1.1"/><circle class="led" cx="6.2" cy="13.5" r="1.1"/></svg>';
function renderGateway() {
  const g = providers.gateway;
  const box = $("#gateway");
  box.replaceChildren();
  // an older magpie keeping the port sends every agent's request its own
  // way, without this version's fixes (#506): said in place of the counts
  const older = g.running && !g.mine && g.older;
  // the sidebar's mark, its lights the state: green running, amber not
  const mark = el("span", "gw-mark " + (older ? "old" : g.running ? "on" : ""));
  mark.innerHTML = GW_GLYPH;
  const who = el("div", "who");
  const name = el("div", "name", t("Gateway"));
  name.append(el("span", "state", older
    ? t("running · served by magpie {v}, older than this one", { v: g.version })
    : g.paused ? t("paused")
    : t(g.running ? (g.mine ? "running" : "running · served by another magpie") : "not running")));
  const routed = new Set();
  for (const p of providers.providers) for (const a of p.agents) if (a.current) routed.add(a.id);
  const n = routed.size;
  if (older) {
    who.append(name, el("div", "sub old", t("Agents' requests go through magpie {v} and are sent as it sends them, without this version's fixes. Quit it here and this one serves the gateway at once.", { v: g.version })));
  } else if (g.paused) {
    who.append(name, el("div", "sub", t("Paused, agents are disconnected and use their own settings")));
  } else if (!g.running && state.gatewayHeld?.own) {
    // magpie's own service (magpie daemon), starting after an update or a
    // restart: it serves the gateway in a moment, nothing to quit or move
    who.append(name, el("div", "sub", t("Starting the gateway…")));
  } else if (!g.running && state.gatewayHeld) {
    // the gateway couldn't listen: what has the port, as far as it is read
    who.append(name, el("div", "sub old err", gatewayFixSays({ reason: "taken", ...state.gatewayHeld })));
  } else who.append(name, el("div", "sub", g.running
    ? [t(g.models === 1 ? "{n} model" : "{n} models", { n: g.models }), n ? t(n === 1 ? "{n} agent routed through it" : "{n} agents routed through it", { n }) : t("no agent routed through it yet"), t("five APIs, one URL")].join(" · ")
    : t("start it with magpie serve, or open magpie at login")));
  if (gatewayFix.err && gatewayFix.when === gatewayFixWhen(g)) who.append(el("div", "sub old err", gatewayFix.err));
  box.append(mark, who);
  // DeepSeek's chat page, served by the gateway with its models, search
  // and link reading (chatpage.go)
  const fix = gatewayFixButton(g, older);
  if (g.running && !older && !g.paused) {
    const chat = el("button", "text action gw-chat", t("Chat page"));
    chat.onclick = () => openChatPage(g);
    // the two together, so a narrow card wraps them as one
    const acts = el("span", "gw-acts");
    acts.append(chat);
    if (fix) acts.append(fix);
    box.append(acts);
  } else if (fix) box.append(fix);
}

// Share on local network, set on the page that hands out its keys (the
// owner): the same setting as Settings › Network and sharing, and every
// address the gateway answers on, each to copy.
let gatewayLanBusy = false;
// GW_URLS_SHOWN: how many local network addresses the list shows before
// Show all; gatewayUrlsAll: it was opened, for the page's next draws
const GW_URLS_SHOWN = 3;
let gatewayUrlsAll = false;
function renderGatewayLan() {
  const g = providers.gateway;
  const box = $("#gatewayLan");
  box.replaceChildren();
  const head = el("div", "row gw-share");
  const choice = segs([["off", t("This computer")], ["on", t("Local network")]], g.lan ? "on" : "off", (v) => {
    if (gatewayLanBusy || (v === "on") === !!g.lan) return;
    gatewayLanBusy = true;
    writingPrefs(api("settings/lan", { on: v === "on" }))
      .then((ns) => { prefs = ns; if (ns.rekeyed) status(ns.rekeyed, "err"); })
      .catch((e) => status(t(e.message), "err"))
      .then(() => loadProviders().catch(() => {}))
      .finally(() => {
        gatewayLanBusy = false;
        if (view !== "gateway" || !providers) return;
        renderGatewayView();
        if (providers.gateway.lan) loadGatewayKeys();
      });
  });
  choice.setAttribute("role", "group");
  choice.setAttribute("aria-label", t("Share on local network"));
  head.append(el("div", "name grow", t("Share on local network")), choice);
  // on by MAGPIE_ADDR, not by this switch: held, as Settings holds it
  // and says why, which a finger can't hover for: a tap says it at the foot
  if (prefs?.onNetwork && !prefs.lan) {
    head.title = lanHeld(prefs, choice);
    head.onpointerup = (e) => { if (e.pointerType === "touch") status(head.title); };
  }
  box.append(head);
  const list = el("div", "gw-urls");
  const line = (label, url) => {
    const r = el("div", "gw-url");
    const val = el("span", "gw-url-val");
    val.append(el("code", "", url), copyBtn(url, t("Gateway URL")));
    r.append(el("span", "gw-url-label", label), val);
    list.append(r);
  };
  // served to other machines' browsers (magpie web), the address shown is
  // the one they reach, MAGPIE_PUBLIC_URL's (#1551) or the page's own
  // (pageAt), not this computer's loopback
  const shown = gwShown(g);
  const { urls, others, sub } = gwLAN(g);
  line(addrWho(g, shown, others), shown);
  if (g.lan) {
    // each address named as Connect's menu names it (addrWho): this
    // network's first, then the one other containers on this host use
    // (the host's Docker bridge address), then one on the internet (an
    // ISP's static one); a name said once for the lines it heads
    const said = [addrWho(g, shown, others)], rest = urls.filter((u) => u !== shown);
    const order = [t("Local network"), t("Public address"), t("LazyCat client"), t("Other containers on this host"), t("On the internet")];
    const lines = rest.map((u) => [addrWho(g, u, others), u]).sort((a, b) => order.indexOf(a[0]) - order.indexOf(b[0]));
    // a computer on many networks (a VPN's, a VM's) lists many local
    // ones: past the first few they fold under Show all (rgb_cn on X: 25
    // and the page couldn't fold them). Only those fold: one of any other
    // kind, an internet address above all, is always in sight.
    const near = lines.filter(([who]) => who === t("Local network")).length, fold = near > GW_URLS_SHOWN + 1;
    lines.forEach(([who, u], i) => {
      if (!fold || gatewayUrlsAll || who !== t("Local network") || i < GW_URLS_SHOWN) { line(said.at(-1) === who ? "" : who, u); said.push(who); }
      if (fold && i === near - 1) {
        const more = el("button", "text gw-urls-more", gatewayUrlsAll ? t("Show fewer") : t("Show all {n}", { n: near }));
        more.type = "button";
        more.setAttribute("aria-expanded", String(gatewayUrlsAll));
        more.onclick = () => { gatewayUrlsAll = !gatewayUrlsAll; renderGatewayLan(); $("#gatewayLan .gw-urls-more")?.focus(); };
        list.append(more);
      }
    });
    if (!urls.length) list.append(el("div", "gw-url-none", t("This computer has no local network address right now")));
    if (sub) list.append(el("div", "gw-url-none", sub));
  }
  box.append(list);
}

// One entry per API the gateway serves: where each SDK's base URL points,
// the env vars the usual tools read, and a request in four dialects.
const FLAVORS = {
  openai: {
    name: "OpenAI", base: (u) => u + "/v1", baseEnv: "OPENAI_BASE_URL", keyEnv: "OPENAI_API_KEY",
    note: "Chat Completions, the API most tools speak. Anything with an OpenAI base-URL setting works.",
    curl: (b, m, k = "magpie") => ({ url: `${b}/chat/completions`, headers: [`Authorization: Bearer ${k}`],
      body: `{"model": "${m}",\n "messages": [{"role": "user", "content": "hi"}]}` }),
    python: (b, m, k = "magpie") => `from openai import OpenAI

client = OpenAI(base_url="${b}", api_key="${k}")
r = client.chat.completions.create(
    model="${m}",
    messages=[{"role": "user", "content": "hi"}],
)
print(r.choices[0].message.content)`,
    node: (b, m, k = "magpie") => `import OpenAI from "openai";

const client = new OpenAI({ baseURL: "${b}", apiKey: "${k}" });
const r = await client.chat.completions.create({
  model: "${m}",
  messages: [{ role: "user", content: "hi" }],
});
console.log(r.choices[0].message.content);`,
  },
  responses: {
    name: "Responses", base: (u) => u + "/v1", baseEnv: "OPENAI_BASE_URL", keyEnv: "OPENAI_API_KEY",
    note: "OpenAI's newer API: reasoning, built-in tool items, encrypted reasoning. Codex speaks this.",
    curl: (b, m, k = "magpie") => ({ url: `${b}/responses`, headers: [`Authorization: Bearer ${k}`],
      body: `{"model": "${m}", "input": "hi"}` }),
    python: (b, m, k = "magpie") => `from openai import OpenAI

client = OpenAI(base_url="${b}", api_key="${k}")
r = client.responses.create(model="${m}", input="hi")
print(r.output_text)`,
    node: (b, m, k = "magpie") => `import OpenAI from "openai";

const client = new OpenAI({ baseURL: "${b}", apiKey: "${k}" });
const r = await client.responses.create({ model: "${m}", input: "hi" });
console.log(r.output_text);`,
  },
  anthropic: {
    name: "Anthropic", base: (u) => u, baseEnv: "ANTHROPIC_BASE_URL", keyEnv: "ANTHROPIC_API_KEY",
    note: "Messages API. Claude Code reads ANTHROPIC_AUTH_TOKEN instead of the key; the Agents tab sets that for you.",
    curl: (b, m, k = "magpie") => ({ url: `${b}/v1/messages`, headers: [`x-api-key: ${k}`, "anthropic-version: 2023-06-01"],
      body: `{"model": "${m}", "max_tokens": 1024,\n "messages": [{"role": "user", "content": "hi"}]}` }),
    python: (b, m, k = "magpie") => `import anthropic

client = anthropic.Anthropic(
    base_url="${b}", api_key="${k}",
)
m = client.messages.create(
    model="${m}",
    max_tokens=1024,
    messages=[{"role": "user", "content": "hi"}],
)
print(m.content[0].text)`,
    node: (b, m, k = "magpie") => `import Anthropic from "@anthropic-ai/sdk";

const client = new Anthropic({ baseURL: "${b}", apiKey: "${k}" });
const m = await client.messages.create({
  model: "${m}",
  max_tokens: 1024,
  messages: [{ role: "user", content: "hi" }],
});
console.log(m.content[0].text);`,
  },
  gemini: {
    name: "Gemini", base: (u) => u, baseEnv: "GOOGLE_GEMINI_BASE_URL", keyEnv: "GEMINI_API_KEY",
    note: "Google's generateContent API, v1beta. Gemini CLI and the google-genai SDKs speak this.",
    curl: (b, m, k = "magpie") => ({ url: `${b}/v1beta/models/${m}:generateContent`, headers: [`x-goog-api-key: ${k}`],
      body: `{"contents": [{"parts": [{"text": "hi"}]}]}` }),
    python: (b, m, k = "magpie") => `from google import genai

client = genai.Client(api_key="${k}", http_options={"base_url": "${b}"})
r = client.models.generate_content(model="${m}", contents="hi")
print(r.text)`,
    node: (b, m, k = "magpie") => `import { GoogleGenAI } from "@google/genai";

const ai = new GoogleGenAI({
  apiKey: "${k}",
  httpOptions: { baseUrl: "${b}" },
});
const r = await ai.models.generateContent({ model: "${m}", contents: "hi" });
console.log(r.text);`,
  },
  // magpie's own System One API (ARNO on Discord: gateway添加system one
  // api 有想法吗): a decision model — Jev, Clef, Bailian's — answers typed
  // questions about a state; no SDK speaks it, so no shell variables
  systemone: {
    name: "System One", base: (u) => u + "/v1", decide: true,
    note: "TypeSafe's decision API: a Jev or Clef model answers typed questions (choice, noul, score) about a state, with how sure it is. Clef also reads images: add \"images\": [\"data:image/png;base64,…\"].",
    curl: (b, m, k = "magpie") => ({ url: `${b}/systemone`, headers: [`Authorization: Bearer ${k}`],
      body: `{"model": "${m}",\n "state": {"message": "My order never arrived, refund it"},\n "questions": {"team": {"type": "choice",\n   "instructions": "Which team should answer the message?",\n   "criteria": {"billing": "Payments and refunds", "shipping": "Deliveries", "other": "Anything else"}}}}` }),
    python: (b, m, k = "magpie") => `import requests

r = requests.post("${b}/systemone",
    headers={"Authorization": "Bearer ${k}"},
    json={
        "model": "${m}",
        "state": {"message": "My order never arrived, refund it"},
        "questions": {"team": {
            "type": "choice",
            "instructions": "Which team should answer the message?",
            "criteria": {"billing": "Payments and refunds", "shipping": "Deliveries", "other": "Anything else"},
        }},
    })
a = r.json()["answers"]["team"]
print(a["choice"], a["confidence"])`,
    node: (b, m, k = "magpie") => `const r = await fetch("${b}/systemone", {
  method: "POST",
  headers: { Authorization: "Bearer ${k}", "Content-Type": "application/json" },
  body: JSON.stringify({
    model: "${m}",
    state: { message: "My order never arrived, refund it" },
    questions: { team: {
      type: "choice",
      instructions: "Which team should answer the message?",
      criteria: { billing: "Payments and refunds", shipping: "Deliveries", other: "Anything else" },
    } },
  }),
});
const a = (await r.json()).answers.team;
console.log(a.choice, a.confidence);`,
  },
};
// The Shell and curl snippets are written for one shell: PowerShell on
// Windows ($env: in place of export, and the curl.exe that ships with it,
// as plain curl there is Invoke-WebRequest; the body goes in on stdin,
// since Windows PowerShell drops the quotes inside an argument), or a POSIX
// shell (bash, zsh) on macOS and Linux. They start as the shell of the
// machine magpie runs on, and can be switched to the other: a Windows
// desktop's user often runs them on a Linux server over ssh (FourLeafTec,
// #1514). The choice is kept with the snippet language.
const WIN = /^Win/.test(navigator.platform);
const SNIP_OSES = [["windows", "Windows"], ["unix", "macOS · Linux"]];
const snipWin = () => (SNIP_OSES.some(([id]) => id === snipOS) ? snipOS : WIN ? "windows" : "unix") === "windows";
const langs4 = () => [["shell", snipWin() ? "PowerShell" : "Shell"], ["curl", "curl"], ["python", "Python"], ["node", "Node"]];

// A word each shell takes as it is, quoted only where it has to be: a key
// of the user's own can hold any ASCII symbol (", $, `, ', !), and a model
// id brackets ([1m]) that zsh would glob; a comma would make PowerShell
// pass a list.
const plainWord = /^[\w%+=:./-]+$/;
// in '…' fish takes \' for a quote and \\ for one \, where sh doesn't: such a \
// goes outside the quotes, as every ' does
const shIn = (s) => s.replace(/'|\\(?=['\\]|$)/g, "'\\$&'");
const shQuote = (s) => (plainWord.test(s) ? s : `'${shIn(s)}'`);
// in "…" for a header's spaces, unless it holds what bash expands there
const shHeader = (s) => (/[$`"\\!]/.test(s) ? `'${shIn(s)}'` : `"${s}"`);
const psQuote = (s) => (plainWord.test(s) ? s : `'${s.replace(/['‘’‚‛]/g, "$&$&")}'`);
// "…" as the C runtime splits a command line: \" for a quote, and the
// backslashes before one doubled
const winArg = (s) => (plainWord.test(s) ? s : `"${s.replace(/(\\*)"/g, '$1$1\\"').replace(/(\\+)$/, "$1$1")}"`);
const psHeader = (s) => (/[$`"“”„]/.test(s) ? `'${s.replace(/['‘’‚‛]/g, "$&$&")}'` : `"${s}"`);

function curlSnippet({ url, headers, body }) {
  headers = [...headers, "Content-Type: application/json"];
  // curl reads [ ] { } in a URL as a range unless told not to
  const g = /[[\]{}]/.test(url) ? " -g" : "";
  // A " inside an argument reaches curl.exe differently from Windows
  // PowerShell 5.1 and from PowerShell 7, and whole from neither as
  // written; after --% the line goes to curl.exe as it stands, on one line,
  // quoted as the C runtime reads a command line. (A %NAME% of a variable
  // the shell has is still put in there; a key would have to hold both.)
  if (snipWin() && headers.some((h) => h.includes('"'))) return `@'\n${body}\n'@ | curl.exe --%${g} ${winArg(url)} ${headers.map((h) => `-H ${winArg(h)}`).join(" ")} --data-binary "@-"`;
  if (snipWin()) return `@'\n${body}\n'@ | curl.exe${g} ${psQuote(url)} \`\n${headers.map((h) => `  -H ${psHeader(h)} \``).join("\n")}\n  --data-binary "@-"`;
  return `curl${g} ${shQuote(url)} \\\n${headers.map((h) => `  -H ${shHeader(h)} \\`).join("\n")}\n  -d '${shIn(body).replaceAll("\n", "\n      ")}'`;
}

function envSnippet(vars) {
  return vars.map(([k, v]) => (snipWin() ? `$env:${k}=${psHeader(v)}` : `export ${k}=${shQuote(v)}`)).join("\n");
}

// every exposed model, as the ids agents use
function gatewayModels() {
  // the routing groups first, as the agents' pickers list them
  // a group's lists may come as null (#1585): one such group mustn't take
  // every model off the list
  const out = (providers.gateway.groups || []).filter((g) => g && typeof g.id === "string").map((g) => ({ id: g.id, name: g.name || g.id, icons: g.icons || [], group: true,
    provider: { name: [t("routing group"), (g.providers || []).join(", ")].filter(Boolean).join(" · ") },
    efforts: g.efforts || [], shared: g.shared || [], named: !!g.named, images: !!g.images, inputs: g.inputs || [], context: g.context, follows: g.follows, output: g.output, members: g.members || [] }));
  // then the groups of decision models, which only System One asks: no
  // agent is offered one, but the gateway serves it (KaCli on Discord)
  for (const g of providers.gateway.decisionGroups || []) if (g && typeof g.id === "string") out.push({ id: g.id, name: g.name || g.id, icons: g.icons || [], group: true, decides: true,
    provider: { name: [t("routing group"), (g.providers || []).join(", ")].filter(Boolean).join(" · ") }, efforts: [], inputs: [], members: g.members || [] });
  // a provider switched off is skipped: the gateway refuses its models, so
  // they are not ids an agent can use, and listing them here would show a
  // model the picker's own list, the Gateway count and the Connect example
  // all say works but a request to it turns away (the same off gate the
  // backend's providerEntries and the fallback picker already honour).
  // the levels agents are offered: those kept, else all it has; one whose
  // levels aren't known (given) offers only those it was given; one sent
  // no reasoning field (reasonless) offers none
  const offered = (m) => m.reasonless ? [] : m.kept?.length || m.given ? m.kept || [] : m.efforts || [];
  // a provider kept only for routing groups (p.unlisted) and a model kept
  // out of standalone lists by a group listing alone (p.keptBy) or left by
  // its provider to the groups it is in (p.leftTo) aren't
  // listed standalone by /v1/models either (akic404 on Discord)
  for (const p of providers.providers) {
    if (p.off || p.unlisted) continue;
    const keptBy = p.keptBy || {}, leftTo = p.leftTo || {};
    for (const m of p.models) if (m.on && !keptBy[m.id]?.length && !leftTo[m.id]) out.push({ id: `${p.id}/${m.id}`, name: m.name, provider: p, context: m.context, output: m.output, efforts: offered(m), images: !!m.images, inputs: m.inputs || [] });
  }
  return out;
}

// the decision models System One's snippets offer: the exposed ones listed
// below, then every other one a routing group's pickers offer
// (providers.deciders, provider.PickerDeciders), such as a gateway's Jev
// served beside its chat models, which no provider lists (#9034)
function connectDeciders() {
  const out = gatewayModels().filter(decideEntry), have = new Set(out.map((m) => m.id));
  for (const d of providers.deciders || []) {
    if (typeof d?.id !== "string" || !d.provider || have.has(d.id)) continue;
    have.add(d.id);
    out.push({ id: d.id, name: d.name || d.id, provider: { id: d.provider, name: d.providerName || d.provider, icon: d.icon } });
  }
  return out;
}

// A small highlighter for the four snippet dialects: strings, comments,
// keywords, numbers, calls, and the env vars and flags shells care about.
const KEYWORDS = {
  python: /^(from|import|def|return|await|async|for|in|if|else|None|True|False)$/,
  node: /^(import|from|const|let|await|async|new|return|function|export|default)$/,
  shell: /^(export|curl)$/,
  curl: /^(curl|curl\.exe)$/,
};
function highlight(code, lang) {
  const re = lang === "node"
    ? /("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|`(?:[^`\\]|\\.)*`)|(\/\/.*)|(\b\d+(?:\.\d+)?\b)|([A-Za-z_$][\w$]*)(?=\s*\()|([A-Za-z_$][\w$]*)|(\s+|.)/g
    : /("(?:[^"\\]|\\.)*"|'[^']*')|(#.*)|(\b\d+(?:\.\d+)?\b(?=[,\s\]}]))|(-{1,2}[A-Za-z][\w-]*)|([A-Z][A-Z0-9_]+)(?==)|([A-Za-z_][\w.]*)(?=\s*\()|([A-Za-z_][\w.]*)|(\\\n|`\n)|(\s+|.)/g;
  const out = document.createDocumentFragment();
  const kw = KEYWORDS[lang] || KEYWORDS.shell;
  let m;
  while ((m = re.exec(code))) {
    // an unquoted value after "=" is a string too; found here, as a
    // lookbehind in the pattern is a syntax error before Safari 16.4 (#220)
    if (lang !== "node" && !m[1] && code[m.index - 1] === "=") {
      const v = /\S+/y;
      v.lastIndex = m.index;
      const s = v.exec(code);
      if (s) {
        out.append(el("span", "tk-s", s[0]));
        re.lastIndex = m.index + s[0].length;
        continue;
      }
    }
    let cls = "";
    if (lang === "node") {
      if (m[1]) cls = "s"; else if (m[2]) cls = "c"; else if (m[3]) cls = "n";
      else if (m[4]) cls = kw.test(m[4]) ? "k" : "f"; else if (m[5] && kw.test(m[5])) cls = "k";
    } else {
      if (m[1]) cls = "s"; else if (m[2]) cls = "c"; else if (m[3]) cls = "n"; else if (m[4]) cls = "o";
      else if (m[5]) cls = "v"; else if (m[6]) cls = kw.test(m[6]) ? "k" : "f"; else if (m[7] && kw.test(m[7])) cls = "k";
      else if (m[9]) cls = "o";
    }
    if (cls) out.append(el("span", "tk-" + cls, m[0]));
    else out.append(m[0]);
  }
  return out;
}

// Connect is set up once and seldom looked at again, so it folds away under
// its heading, the base URL and key left beside it; the fold is remembered
// (connectFolded, with the tab's other choices at the top).

function renderConnect() {
  const g = providers.gateway;
  const box = $("#connect");
  if (!box) return; // the page couldn't be drawn, and says so
  box.replaceChildren();
  const f = FLAVORS[flavor] || FLAVORS.openai;
  // System One's snippets take a decision model, the others any other
  const models = f.decide ? connectDeciders() : gatewayModels().filter((m) => !decideEntry(m));
  // none picked, or the pick isn't served now: the first stands in here,
  // and isn't taken for a pick, which lit its row below (chen on Discord)
  const picked = f.decide ? decideModel : exampleModel;
  const model = models.some((m) => m.id === picked) ? picked : models[0]?.id || (f.decide ? "provider/jev-latest" : "provider/model");
  // no SDK speaks System One, so it has no shell variables to set
  const langs = f.baseEnv ? langs4() : langs4().filter(([id]) => id !== "shell");
  const snipLang = langs.some(([id]) => id === lang) ? lang : "curl";
  const urls = [g.url, ...gwLAN(g).urls];
  // the address picked is kept (coeo91): an address not offered right now
  // (the network not up yet after a start) shows this computer's, and the
  // pick comes back with it. With none picked, MAGPIE_PUBLIC_URL is where
  // it starts: it says the address other machines use (#1551); else, on a
  // page another computer opened, where that one reaches the gateway
  const first = g.publicURL && urls.includes(g.publicURL) ? g.publicURL : gwLAN(g).here || g.url;
  connectURL = urls.includes(connectWant) ? connectWant : first;
  // a gateway MAGPIE_ADDR puts on the network (a Docker image's, whose
  // host is another machine to it) is shown with a gateway key everywhere
  const remote = connectURL !== g.url || !!g.onNetwork;
  const keys = g.lan ? (gatewayKeys || []).filter((k) => !k.off) : [];
  if (!keys.some((k) => k.id === connectKeyID)) {
    connectKeyID = "";
    connectSecret = null;
  }
  if (!connectKeyID && connectKeyWant && keys.some((k) => k.id === connectKeyWant)) {
    queueMicrotask(() => selectConnectKey(connectKeyWant));
  } else if (remote && !connectKeyID && keys.length) {
    queueMicrotask(() => selectConnectKey(keys[0].id));
  }
  const key = keys.find((k) => k.id === connectKeyID);
  const secret = key ? (connectSecret?.id === key.id ? connectSecret.secret : "") : remote ? "" : "magpie";
  const base = f.base(connectURL);
  const fold = $("#foldConnect");
  fold.setAttribute("aria-expanded", String(!connectFolded));
  fold.title = t(connectFolded ? "Show how to connect" : "Fold Connect away");
  box.hidden = connectFolded;
  // folded, the head keeps what a client is set up with: the address, and
  // on this computer the key, magpie's own (canlee886 on X looked for the
  // key behind the fold). A gateway key, or another computer's address,
  // is chosen in the fields, so only the address is shown for them.
  const note = $("#connectNote");
  note.replaceChildren();
  note.classList.toggle("brief", connectFolded);
  if (connectFolded) {
    note.append(el("code", "", base), copyBtn(base, "Base URL"));
    if (secret === "magpie") note.append(el("span", "cn-key-label", t("API key")), el("code", "cn-key", secret), copyBtn(secret, t("Key")));
  }
  else note.textContent = t(remote ? "Local network · an enabled gateway key is required" : g.lan && gatewayKeys?.length ? "Use a gateway key to track usage" : "Loopback only · the key can be anything");

  // System One has a pick of its own, so the list below lights another row
  box.append(...field("API", segs(Object.entries(FLAVORS).map(([k, v]) => [k, v.name]), flavor, (id) => { flavor = id; localStorage.setItem("magpie.flavor", id); renderConnect(); renderGatewayModels(); }), t(f.note)));

  const b = el("div", "val");
  if (urls.length > 1) b.append(connectPick("connectAddress", "Address", base,
    urls.map((u) => ({ v: u, name: f.base(u), note: addrWho(g, u, gwLAN(g).others) })), connectURL,
    (u) => { connectWant = u; keepPick("magpie.connectAddress", u); renderConnect(); }));
  else b.append(el("code", "", base));
  b.append(copyBtn(base, "Base URL"));
  box.append(...field("Base URL", b, f.baseEnv ? t("What {env} takes.", { env: f.baseEnv }) : t("Requests go to POST {url}.", { url: base + "/systemone" })));

  const k = el("div", "val");
  const options = keys.map((k) => ({ v: k.id, name: k.name, literalName: true, note: k.masked }));
  if (!remote) options.unshift({ v: "", name: "This computer", note: t("Any key · no key attribution") });
  const keyLabel = remote || key ? "Gateway key" : "API key";
  if (!g.lan) k.append(el("code", "", "magpie"));
  else if (options.length) k.append(connectPick("connectKey", keyLabel, key ? key.name : remote ? t("Choose a gateway key") : t("This computer"),
    options, connectKeyID, (id) => { connectKeyWant = id; keepPick("magpie.connectKey", id); selectConnectKey(id); }));
  else k.append(el("code", "", t("Create a gateway key above to connect")));
  if (key) k.append(copyCallerKeyBtn(key));
  else if (!remote) k.append(copyBtn("magpie", t("Key")));
  box.append(...field(t(keyLabel), k, !f.keyEnv ? t(g.lan && (remote || gatewayKeys?.length)
    ? "Choose a gateway key to send as Authorization: Bearer; usage is tracked by key."
    : "Sent as Authorization: Bearer. The gateway trusts everything on loopback, so any value works.") : t(g.lan && (remote || gatewayKeys?.length)
    ? "Choose a gateway key to use as {env}; usage is tracked by key."
    : "{env}=magpie. The gateway trusts everything on loopback, so any value works.", { env: f.keyEnv })));

  // the snippets' model is picked right here, in the one model picker
  // (aiandcloud on X): the list below can be folded or far down, and a
  // routing group made on the Routing page is among its rows
  const m = el("div", "val");
  if (models.length) {
    const b = modelButton("val connect-model", { value: model, name: model, models: models.map(exampleRef), any: false, onPick: (id) => useExampleModel(id, !!f.decide) });
    b.id = "connectModel";
    b.title = model;
    b.setAttribute("aria-label", t("Model"));
    // the id as the other values here are shown: what the client sends
    b.children[1].replaceWith(el("code", "", model));
    m.append(b);
  } else m.append(el("code", "", model));
  m.append(copyBtn(model, t("Model id")));
  box.append(...field(t("Model"), m, f.decide
    ? t(models.length ? "A decision model (Jev, Clef), as listed below. Click one there to put it in the snippets." : "No decision models yet. Add a System One, Jev or Workers AI provider.")
    : t(models.length ? "provider/model, as listed below. Click a model there to put it in the snippets." : "No models yet. Add a provider, or sign in to Codex or Copilot.")));

  const ex = el("div", "stack");
  const tabs = el("div", "snip-tabs");
  tabs.append(segs(langs, snipLang, (id) => { lang = id; localStorage.setItem("magpie.lang", id); renderConnect(); }));
  // the shell the Shell and curl snippets are for; Python and Node read the same everywhere
  if (snipLang === "shell" || snipLang === "curl") {
    const os = segs(SNIP_OSES.map(([id, name]) => [id, t(name)]), snipWin() ? "windows" : "unix", (id) => {
      snipOS = id;
      try { localStorage.setItem("magpie.snipOS", id); } catch {}
      renderConnect();
    });
    os.classList.add("snip-os");
    os.setAttribute("role", "group");
    os.setAttribute("aria-label", t("Where the snippet runs"));
    os.title = t("Where the snippet runs");
    tabs.append(os);
  }
  ex.append(tabs);
  const code = !secret ? t(key ? "Loading gateway key…" : "Create a gateway key above to connect")
    : snipLang === "shell" ? envSnippet([[f.baseEnv, base], [f.keyEnv, secret]])
    : snipLang === "curl" ? curlSnippet(f.curl(base, model, secret))
    : f[snipLang](base, model, secret);
  const pre = el("pre", "snip");
  const c = el("code");
  c.append(highlight(code, snipLang));
  pre.append(c);
  // the button sits outside the scrolling box, so a long line doesn't carry it off
  const wrap = el("div", "snip-wrap");
  wrap.append(pre);
  if (secret) wrap.append(copyBtn(code, t("Snippet")));
  ex.append(wrap);
  box.append(...field(t("Example"), ex, snipLang === "shell" ? t("Put these in the shell (or the tool's settings) and the tool talks to magpie instead of the vendor.") : ""));
}

// exampleRef is a Gateway model as the model picker takes one (modelRef):
// a routing group has no provider, so the picker lists it with the groups
const exampleRef = (m) => ({ id: m.id, name: m.name, providerName: m.provider.name, provider: m.group ? "" : m.provider.id,
  icon: m.group ? "" : m.provider.icon || "generic", icons: m.icons, context: m.context });

// useExampleModel puts a model in the snippets: a decision model in System
// One's, any other in the other APIs'; kept, and lit in the list below
function useExampleModel(id, so) {
  if (so) { decideModel = id; localStorage.setItem("magpie.decideModel", id); }
  else { exampleModel = id; localStorage.setItem("magpie.model", id); }
  renderConnect(); renderGatewayModels();
}

let modelQuery = "";
// The models turned off for agents (辰林鸭~ on Discord): left out of every
// agent's model list, still served through a routing group made of them
// and to a request that names them. off is their ids, keep the agent set
// to a model, which keeps it listed (as its own list does); null until
// read, so no switch shows a state it doesn't know.
let agentsOff = null;
function readAgentsOff() {
  api("agents-off").then((r) => {
    // the same again: the list stays as it is drawn
    if (JSON.stringify(r) === JSON.stringify(agentsOff)) return;
    agentsOff = r;
    if (view === "gateway" && drawnFrom) renderAgentsOff();
  }).catch(() => {});
}
async function setAgentsOff(ids, off) {
  if (!ids.length) return;
  try { agentsOff = await api("agents-off", { ids, off }); } catch (e) { statusErr(e); }
  renderAgentsOff();
}
// The model list can be folded away, so Recent calls sits under Connect;
// the fold is remembered.
let modelsFolded = false;
try { modelsFolded = localStorage.getItem("magpie.gwModelsFolded") === "1"; } catch {}

// The kinds of model agents don't chat with, under the chat models, in the
// provider editor's order and words, each with the route the gateway serves
// it on (SeraphHsing and tmr11235 on X: an embedding model's route was only
// in a tooltip in its provider's editor). A kind of more than six starts
// folded; a fold the user set is kept. An OpenAI key's Decisions models are
// one (new_niu_ma on X: gpt-6-luna, ticked as one, was found nowhere here);
// one that chats too is among the chat models as well.
const MEDIA_KINDS = [["image", "Image models"], ["video", "Video models"], ["embedding", "Embedding models"], ["rerank", "Rerank models"], ["transcription", "Speech to text"], ["speech", "Text to speech"], ["decision", "Decisions models"]];
let kindsFolded = {};
try { kindsFolded = JSON.parse(localStorage.getItem("magpie.gwKindsFolded") || "{}") || {}; } catch {}
let modelKind = "";

function gatewayMedia() {
  const byId = new Map(providers.providers.map((p) => [p.id, p]));
  return (providers.gateway?.media || []).map((m) => ({ ...m, provider: byId.get(m.provider) || { id: m.provider, name: m.provider } }));
}

// how many models the lists hold: one in two of them (gpt-6-luna, a chat
// and a Decisions model) is one model
const distinct = (...lists) => new Set(lists.flat().map((m) => m.id)).size;

const mediaMatch = (m, words) => {
  const hay = `${m.id} ${m.name || ""} ${m.provider.name} ${t(MEDIA_KINDS.find(([k]) => k === m.kind)?.[1] || "")}`.toLowerCase();
  return words.every((w) => hay.includes(w));
};

function renderGatewayMedia(media, words, hidden, onlyKind = "") {
  const box = $("#gwMedia");
  box.replaceChildren();
  box.hidden = hidden;
  if (hidden) return;
  for (const [kind, label] of MEDIA_KINDS) {
    if (onlyKind && kind !== onlyKind) continue;
    const all = media.filter((m) => m.kind === kind);
    const shown = all.filter((m) => mediaMatch(m, words));
    if (!shown.length) continue;
    // a search or a picked kind shows its models open, folded or not
    const open = words.length > 0 || onlyKind === kind;
    const folded = !open && (kindsFolded[kind] ?? all.length > 6);
    const head = el("div", "row-head gw-kind");
    head.dataset.kind = kind;
    const fold = el("button", "fold");
    fold.setAttribute("aria-expanded", String(!folded));
    fold.setAttribute("aria-controls", "gwKind-" + kind);
    fold.disabled = open;
    fold.title = t(folded ? "Show the models" : "Fold the models away");
    fold.append(el("span", "label", t(label)), el("span", "note", String(shown.length)), svg(CHEV_R, 11, 1.6));
    fold.onclick = () => {
      kindsFolded[kind] = !folded;
      try { localStorage.setItem("magpie.gwKindsFolded", JSON.stringify(kindsFolded)); } catch {}
      renderGatewayModels();
      backToReader($("#view-gateway"));
    };
    const path = all[0].path;
    head.append(fold, el("code", "gw-route", "POST " + path), copyBtn(path, t("Path")));
    const list = el("div", "list gw-kind-list");
    list.id = "gwKind-" + kind;
    list.hidden = folded;
    for (const m of shown) {
      const row = el("div", "row model");
      const who = el("div", "who");
      who.append(el("div", "name", m.id), el("div", "sub", m.name && m.name !== m.id.slice(m.provider.id.length + 1) ? `${m.name} · ${m.provider.name}` : m.provider.name));
      row.append(icon(m.provider.icon || "generic"), who, copyBtn(m.id, t("Model id")));
      list.append(row);
    }
    box.append(head, list);
  }
}

function renderGatewayModels() {
  const list = $("#gwModels");
  list.replaceChildren();
  const all = gatewayModels();
  const media = gatewayMedia();
  const fold = $("#foldModels");
  fold.setAttribute("aria-expanded", String(!modelsFolded));
  fold.title = t(modelsFolded ? "Show the models" : "Fold the models away");
  $("#modelsCount").textContent = String(distinct(all, media) || "");
  const foldedAll = modelsFolded && all.length + media.length > 0;
  list.hidden = foldedAll;
  // the search sits in the section head, beside Copy all ids; typing
  // redraws only the list, so it keeps its focus
  let q = $("#findModel");
  if (!q) {
    q = input(modelQuery, t("Find a model…"));
    q.id = "findModel";
    q.className = "find";
    q.oninput = () => { modelQuery = q.value; renderGatewayModels(); };
    q.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Escape" && q.value) { q.value = modelQuery = ""; renderGatewayModels(); } };
    $("#agentsFor").before(q);
  }
  q.hidden = all.length + media.length < 5 || foldedAll;
  q.title = t("Words match a model's id, name, provider or a group's models");
  const words = q.hidden ? [] : modelQuery.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const kinds = [
    ...(all.length ? [["chat", "Chat models"]] : []),
    ...MEDIA_KINDS.filter(([k]) => media.some((m) => m.kind === k)),
  ];
  if (modelKind && !kinds.some(([k]) => k === modelKind)) modelKind = "";
  const chatMatched = !words.length ? all : all.filter((m) => {
    const hay = `${m.id} ${m.name || ""} ${m.provider.name} ${(m.members || []).join(" ")}`.toLowerCase();
    return words.every((w) => hay.includes(w));
  });
  const mediaMatched = !words.length ? media : media.filter((m) => mediaMatch(m, words));
  // filter strip by kind, above the chat list, so speech/image/video/embedding
  // models are one click away without scrolling past chat models
  const bar = $("#gwKinds");
  if (bar) {
    const showBar = !foldedAll && kinds.length > 1;
    bar.hidden = !showBar;
    if (showBar) {
      const prevScroll = bar.firstElementChild?.scrollLeft || 0;
      const focused = bar.contains(document.activeElement) ? document.activeElement.dataset?.seg : null;
      const items = [["", t("All")], ...kinds.map(([k, label]) => [k, t(label)])];
      const counts = new Map([["", distinct(chatMatched, mediaMatched)], ["chat", chatMatched.length]]);
      for (const m of mediaMatched) counts.set(m.kind, (counts.get(m.kind) || 0) + 1);
      const pick = segs(items, modelKind, (k) => { modelKind = k; renderGatewayModels(); });
      pick.setAttribute("role", "group");
      pick.setAttribute("aria-label", t("Models"));
      [...pick.querySelectorAll(".opt")].forEach((b, i) => b.append(el("em", "", String(counts.get(items[i][0]) || 0))));
      bar.replaceChildren(pick);
      if (prevScroll) pick.scrollLeft = prevScroll;
      if (focused != null) pick.querySelector(`.opt[data-seg="${CSS.escape(focused)}"]`)?.focus({ preventScroll: true });
    } else bar.replaceChildren();
  }
  renderGatewayMedia(media, words, foldedAll || modelKind === "chat", modelKind === "chat" ? "" : modelKind);
  const models = !modelKind || modelKind === "chat" ? chatMatched : [];
  // every id the page shows, the kinds' too, folded or not
  const mediaShown = modelKind === "chat" ? [] : modelKind ? mediaMatched.filter((m) => m.kind === modelKind) : mediaMatched;
  const ids = [...new Set([...models, ...MEDIA_KINDS.flatMap(([k]) => mediaShown.filter((m) => m.kind === k))].map((m) => m.id))];
  $("#copyModels").hidden = !ids.length || foldedAll;
  $("#copyModels").onclick = () => copy(ids.join("\n"), t("Model ids"));
  modelsDrawn = { all, own: foldedAll ? [] : models.filter((m) => !m.group), rows: new Map() };
  if (!all.length && !media.length) {
    const empty = el("div", "empty-state", "");
    empty.append(el("b", "", t("No models exposed yet")), t("Add a provider, or sign in to Codex or Copilot; their models show up here for every agent."));
    list.append(empty);
    return renderAgentsOff();
  }
  if (!models.length) {
    // the kinds below may have what was looked for
    if (!ids.length) list.append(el("div", "none", t("No models match “{q}”", { q: modelQuery.trim() })));
    else list.hidden = true;
    return renderAgentsOff();
  }
  for (const m of models) {
    const row = el("div", "row model" + (m.id === (FLAVORS[flavor]?.decide ? decideModel : exampleModel) ? " selected" : ""));
    const who = el("div", "who");
    const name = el("div", "name", m.id);
    if (namedFree(m.id, m.name)) name.append(freeBadge(false));
    who.append(name, el("div", "sub", m.name && m.name !== m.id.split("/")[1] ? `${m.name} · ${m.provider.name}` : m.provider.name));
    row.append(m.group ? stackIcon(m.icons) : icon(m.provider.icon || "generic"), who, modelInfo(m));
    row.append(copyBtn(m.id, t("Model id")));
    row.title = t("Use this model in the snippets");
    // a decision model is put in System One's snippets, any other in the
    // other APIs'; the API follows the model clicked
    row.onclick = () => {
      const selection = window.getSelection();
      if (selection && !selection.isCollapsed && row.contains(selection.anchorNode)) return;
      const so = decideEntry(m);
      if (so !== !!FLAVORS[flavor]?.decide) { flavor = so ? "systemone" : "openai"; localStorage.setItem("magpie.flavor", flavor); }
      useExampleModel(m.id, so);
    };
    if (!m.group) modelsDrawn.rows.set(m, { row });
    list.append(row);
  }
  renderAgentsOff();
}

// renderAgentsOff draws what of the models' list the ones turned off for
// agents change: a row's switch, only where it differs, and the menu in the
// head. Read after the list is drawn, it drew every row a second time.
let modelsDrawn = null; // as last listed: { all, own (the shown ones no group), rows: model → { row, sw, was } }
function renderAgentsOff() {
  if (!modelsDrawn) return;
  const { all, own, rows } = modelsDrawn;
  // a provider's models are turned off for agents, or on, several at once:
  // those the list shows (narrowed by the search), or every model in a
  // routing group, so agents see the group alone
  const offs = new Set(agentsOff?.off || []);
  const keeps = agentsOff?.keep || {};
  const canOff = (ms) => ms.filter((m) => !offs.has(m.id) && !keeps[m.id]).map((m) => m.id);
  const inGroups = canOff(all.filter((m) => !m.group && all.some((g) => g.group && !g.decides && g.members.includes(m.id))));
  const shownOff = canOff(own), shownOn = own.filter((m) => offs.has(m.id)).map((m) => m.id);
  const fa = $("#agentsFor");
  fa.hidden = !agentsOff || !own.length || !shownOff.length && !shownOn.length && !inGroups.length;
  fa.onclick = () => openProtoMenu(fa, [
    ...inGroups.length ? [{ v: "groups", name: t("Turn off the {n} in routing groups", { n: inGroups.length }), literalName: true }] : [],
    { v: "off", name: t("Turn off the {n} shown", { n: shownOff.length }), literalName: true },
    { v: "on", name: t("Turn on the {n} shown", { n: shownOn.length }), literalName: true },
  ].filter((o) => o.v === "groups" || (o.v === "off" ? shownOff : shownOn).length), "", (v) => setAgentsOff(v === "groups" ? inGroups : v === "off" ? shownOff : shownOn, v !== "on"), "For agents", "", "right");
  if (!agentsOff) return;
  // listed for agents, or not: a group is what they keep seeing
  for (const [m, r] of rows) {
    const off = offs.has(m.id), keep = !off && keeps[m.id] || "", now = off + keep;
    if (r.was === now) continue;
    r.was = now;
    r.row.classList.toggle("agents-off", off);
    const sw = libSwitch("gw-agents", !off, t("Listed for agents"));
    sw.title = keep ? t("{agent} is set to it, so it stays", { agent: keep }) : t(off ? "Off for agents · still served through routing groups and requests that name it" : "Listed for agents");
    if (keep) sw.setAttribute("aria-disabled", "true");
    sw.onclick = (e) => { e.stopPropagation(); if (!keep) setAgentsOff([m.id], !off); };
    if (r.sw) r.sw.replaceWith(sw); else r.row.lastChild.before(sw);
    r.sw = sw;
  }
}

// A recent call's bodies, which /api/providers leaves out: forty calls'
// bodies made every refresh of it 20 MB (#1521).
function loadCallBodies(c, id) {
  const pending = { busy: true };
  callBodies.set(id, pending);
  api(`gateway/call?id=${encodeURIComponent(c.id)}`)
    .then((body) => { if (callBodies.get(id) === pending) callBodies.set(id, body); })
    .catch((e) => { if (callBodies.get(id) === pending) callBodies.set(id, { error: t(e.message) }); })
    .finally(() => { if (view === "gateway" && providers) renderActivity(); });
}

// a recent call's row: by the gateway's number for it, as two calls of
// one agent to one model can come in the same instant
const callRow = (c) => (c.id ? `#${c.id}` : `${c.time}|${c.agent}|${c.model}`);

// paceOffAt is what a row shows to turn Keep pace off when it has no meter:
// its reading failed, or it is a key and Usage is switched off. Then its
// usage cap's menu does it (accountCapMenu), "" when the meter is there.
function paceOffAt(h) {
  const key = h.kind !== "account", own = (v) => String(v || "").trim().toLowerCase();
  const failed = (q) => !q.from && q.error && (q.provider === h.provider || q.provider === h.agent)
    && (q.key ? h.id === h.provider + "#" + q.key : !q.user || own(q.user) === own(h.user || h.who));
  if (!(key && featuresOff.has("usage") || Array.isArray(quotas) && quotas.some(failed))) return "";
  const p = provById(h.provider), at = String(h.id || "").lastIndexOf("#");
  const cap = accountCapOf(p, !key ? h.user || h.who : at >= 0 ? h.id.slice(at + 1) : p?.keyList?.[0]?.id);
  return cap ? t("Cap {n}%", { n: capNum(cap) }) : t("Caps by window");
}

// capSomeWord: after why a cap holds an account, that it stops the models
// chosen for it alone (Weighed.CapSome, the Routing page's too)
const capSomeWord = (h) => h.capSome ? (/^(zh|ja)/.test(locale) ? "" : " ") + t("The cap stops only the models chosen for it: this account's other models go on.") : "";

// capHeldSaid (the Routing page's too): why magpie's own 429 held one
// account at the cap the user set (a route's or call's capHeld, the gateway's capHeldOne), in the
// reader's words: short for a request's row, which window, its use and the
// cap, the part a cut row keeps; long for its story (title, a line each),
// with who,
// that credits or extra usage it is set to spend come only past 100% so
// the cap holds it before them, and where that cap is changed (zwm_vincent
// on X: "every account at its usage cap" at 98% of a 99% cap said none).
// One held as its window is kept to its pace (capPace) has the share of
// the share of the window free so far for its cap
function capHeldSaid(h, who) {
  if (!h?.capped) return null;
  const cap = h.capShare || h.capped, whole = Number.isInteger(cap);
  const used = whole ? Math.floor(h.used || 0) : Math.floor((h.used || 0) * 10) / 10;
  const v = { window: h.capWindow ? winWord(h.capWindow) : t("A usage window"), used, cap: capNum(cap) };
  const short = t(h.capPace ? "{window} at {used}%, past its pace: {cap}% free so far" : h.capTurn > 0 && (h.used || 0) < cap ? "{window} at {used}%, its next turn would pass the {cap}% cap you set" : "{window} at {used}%, reached the {cap}% cap you set", v);
  const lines = [who ? t("{who} is held: {why}.", { who, why: short }) : short];
  if (h.capSpends === "credits") lines.push(t("Its credits are spent only past 100%, so this cap holds it before any are used."));
  else if (h.capSpends === "extra usage") lines.push(t("Its extra usage is spent only past 100%, so this cap holds it before any is used."));
  else if (h.capSpends === "wallet balance") lines.push(t("Its wallet balance is spent only past 100%, so this cap holds it before any is used."));
  if (h.capSome) lines.push(capSomeWord(h).trim());
  const pill = h.capPace && paceOffAt(h);
  lines.push(pill ? t("It goes on once more of it is free. To use it now, turn off Keep pace: Providers → the account's “{pill}”", { pill })
    : h.capPace ? t("It goes on once more of it is free. To use it now, turn off Keep pace: Providers → the account → click its “{window}” meter", v) : h.capOwn && h.capWindow
    ? t("To use it now, raise or lift the cap: Providers → the account → click its “{window}” meter", v)
    : t("To use it now, raise or lift the cap: Providers → the account's “{pill}”", { pill: t("Cap {n}%", { n: capNum(cap) }) }));
  return { short, long: lines.join(" "), title: lines.join("\n") };
}

function renderActivity() {
  const g = providers.gateway;
  if (prefs && !!prefs.requestTextHidden !== hidRead) { hidRead = !!prefs.requestTextHidden; callBodies.clear(); }
  // what calls left the ring keep, they let go of
  const ids = new Set(g.calls.map(callRow));
  for (const id of callBodies.keys()) if (!ids.has(id)) callBodies.delete(id);
  for (const id of expandedCalls) if (!ids.has(id)) expandedCalls.delete(id);
  for (const id of wireOpen) if (!ids.has(id)) wireOpen.delete(id);
  const box = $("#activity");
  // a body being read keeps its place as new calls come in
  const kept = new Map();
  for (const item of box.querySelectorAll(".call-item[data-id]")) kept.set(item.dataset.id, [...item.querySelectorAll("pre")].map((p) => p.scrollTop));
  box.replaceChildren();
  $("#callsNote").textContent = g.running && !g.mine ? t("shown by the magpie that serves the gateway") : "";
  const calls = g.calls.slice(0, callsShown);
  if (!calls.length) { box.append(el("div", "none", t("No requests yet. Point an agent at a model, or run the example above; every call shows up here as it happens."))); return; }
  for (const c of calls) {
    const id = callRow(c);
    const open = expandedCalls.has(id);
    // a call its agent canceled (c.canceled) saw no error: told in the
    // muted colour, neither failed nor answered
    const item = el("div", "call-item" + (open ? " open" : "") + (c.status >= 400 ? (c.canceled ? " gone" : " bad") : ""));
    const r = el("div", "call");
    r.setAttribute("role", "button");
    r.setAttribute("tabindex", "0");
    r.setAttribute("aria-expanded", String(open));
    const chev = el("span", "call-chev");
    chev.append(svg(CHEV_R, 11, 1.6));
    r.append(chev);
    r.append(el("span", "when", new Date(c.time).toLocaleTimeString(intlLang(), { hour: "2-digit", minute: "2-digit", second: "2-digit" })));
    r.append(el("span", "a", c.agent || "—"));
    r.append(el("span", "m", c.model));
    r.append(el("span", "p", c.from === c.to ? c.from : `${c.from} → ${c.to}`));
    // what masking kept from the vendor, its record a click away
    if (c.masked?.n || c.masked?.warned || c.masked?.unread) r.append(maskedBadge(c.masked));
    r.append(el("span", "grow"));
    // magpie's own 429 at the cap the user set says which window, its use
    // and the cap (zwm_vincent on X), the rest of why in its title
    const held = capHeldSaid(c.capHeld);
    const st = el("span", "st", c.error ? `${c.status} ${held ? held.short : c.error}` : `${c.status} · ${ledTook(c.ms)}` + (c.ttft ? " · " + t("TTFT {ms}", { ms: ledTook(c.ttft) }) : ""));
    if (held) st.title = held.title;
    r.append(st);
    r.title = open ? t("Hide request and response bodies") : t("Show request and response bodies");
    const toggle = () => {
      if (expandedCalls.has(id)) expandedCalls.delete(id); else expandedCalls.add(id);
      renderActivity();
    };
    r.onclick = toggle;
    r.onkeydown = (ev) => {
      if (ev.key === "Enter" || ev.key === " ") { ev.preventDefault(); toggle(); }
    };
    item.append(r);
    if (open) {
      if (!callBodies.has(id)) loadCallBodies(c, id);
      const body = callBodies.get(id);
      const details = el("div", body.busy || body.error || body.hidden ? "" : "call-details");
      if (body.busy) details.append(el("div", "none", t("Fetching…")));
      else if (body.error) {
        details.append(el("div", "call-archive-err", body.error));
        const retry = el("button", "text", t("Try again"));
        retry.onclick = () => { loadCallBodies(c, id); renderActivity(); };
        details.append(retry);
      } else if (body.hidden) details.append(hiddenContentNote());
      else details.append(
        callBodyPanel("Request Body", body.requestBody, body.requestTruncated, undefined, id + "|req"),
        callBodyPanel("Response Body", body.responseBody, body.responseTruncated, id),
      );
      item.dataset.id = id;
      item.append(details);
      // the headers both ways, folded (wireHeadersView, usage/page.js)
      if (body.headers) item.append(wireHeadersView(body.headers, wireOpen.has(id), () => {
        if (wireOpen.has(id)) wireOpen.delete(id); else wireOpen.add(id);
        renderActivity();
      }));
    }
    box.append(item);
  }
  if (g.calls.length > calls.length) {
    const more = el("button", "text activity-more");
    more.textContent = t("Show {n} more", { n: Math.min(callsPage, g.calls.length - calls.length) });
    more.onclick = () => {
      callsShown = Math.min(g.calls.length, callsShown + callsPage);
      renderActivity();
    };
    box.append(more);
  }
  for (const item of box.querySelectorAll(".call-item[data-id]")) {
    const tops = kept.get(item.dataset.id) || [];
    item.querySelectorAll("pre").forEach((p, i) => { if (tops[i]) p.scrollTop = tops[i]; });
  }
}


magpie.plugin("gateway", (ctx) => {
  const configured = () => {
    callsPage = ctx.config.callsPage || 20;
    callsShown = callsPage;
  };
  configured();
  // what holds the port, as the last state read the held hook was asked on
  let heldSeen = "null";
  ctx.onConfig(() => {
    configured();
    magpie.call("gateway", "calls");
  });
  ctx.slots.add("page", {
    key: "gateway",
    title: "Gateway",
    // what the page draws from: the shell reads /api/providers for it
    loads: "providers",
    html: `
<div class="list gwcard">
  <div class="row gw" id="gateway"></div>
  <div id="gatewayLan"></div>
</div>
<section id="gatewayKeysBlock" hidden>
  <div class="row-head"><span class="label" data-t>Gateway keys</span><span class="grow"></span><button class="text" id="gatewayKeysUsage" hidden data-t>Hide usage</button><button class="text" id="accountGroups" data-t>Account groups</button><button class="text" id="addGatewayKey" data-t>Add gateway key</button></div>
  <p class="usage-note" data-t>Create a gateway key for each client. Usage is counted separately for each key.</p>
  <section id="gatewayKeys"></section>
</section>
<p class="usage-note gw-keys-off" id="gatewayKeysOff" hidden data-t>Gateway keys are for other computers, a tunnel to this one such as Cloudflare Tunnel, and web pages: they are added here once Share on local network is on, or a web page is listed in Settings. Agents on this computer need none.</p>
<div class="row-head"><button class="fold" id="foldConnect" aria-expanded="true" aria-controls="connect"><span class="label" data-t>Connect</span></button><span class="grow"></span><span class="note" id="connectNote"></span></div>
<section class="list connect" id="connect"></section>
<div class="row-head"><button class="fold" id="foldModels" aria-expanded="true" aria-controls="gwModels"><span class="label" data-t>Models</span><span class="note" id="modelsCount"></span></button><span class="grow"></span><button class="text" id="agentsFor" hidden data-t>For agents</button><button class="text" id="copyModels" data-t>Copy all ids</button></div>
<div class="gw-kinds-bar" id="gwKinds" hidden></div>
<div class="list" id="gwModels"></div>
<div id="gwMedia"></div>
<div class="row-head"><span class="label" data-t>Recent calls</span><span class="grow"></span><span class="note" id="callsNote"></span></div>
<div class="list activity" id="activity"></div>
<div class="row-head" id="gwOwnHead" hidden><span class="label" data-t>Settings</span></div>
<div class="list prefs gw-own" id="gwOwn"></div>
`,
    mount() {
      $("#foldConnect").append(svg(CHEV_R, 11, 1.6));
      $("#foldConnect").onclick = () => {
        connectFolded = !connectFolded;
        try { localStorage.setItem("magpie.gwConnectFolded", connectFolded ? "1" : "0"); } catch {}
        renderConnect();
        backToReader($("#view-gateway"));
      };
      menuOf($("#agentsFor"));
      $("#foldModels").append(svg(CHEV_R, 11, 1.6));
      $("#foldModels").onclick = () => {
        modelsFolded = !modelsFolded;
        try { localStorage.setItem("magpie.gwModelsFolded", modelsFolded ? "1" : "0"); } catch {}
        renderGatewayModels();
        backToReader($("#view-gateway"));
      };
      new MutationObserver(gatewayKeysTicks).observe($("#view-gateway"), { attributes: true, attributeFilter: ["hidden"] });
      document.addEventListener("visibilitychange", gatewayKeysTicks);
      gatewayKeysTicks();
      // the way here pressed for the first time: the keys are asked for as
      // the button goes down, so the page is drawn with them, not with an
      // empty list till they are in
      addEventListener("pointerdown", (e) => {
        if (!e.button && gatewayKeys === null && !gatewayKeysLoading && e.target.closest?.('#nav [data-view="gateway"], #sideGw')) loadGatewayKeys();
      }, true);
    },
    // nothing read yet: the page's skeleton (#123)
    loading: renderGatewayLoading,
    // the state came after the providers, with what holds the port: the
    // card says so (#8728). Asked on every state read the page shows; one
    // with the same holder as the last draws nothing, so a window's focus
    // doesn't redraw the card.
    held() {
      const h = JSON.stringify(state.gatewayHeld ?? null);
      if (h === heldSeen) return;
      heldSeen = h;
      if (providers && !$("#view-gateway").classList.contains("loading")) renderGateway();
    },
    // opened from another page that had the list: drawn from it at once,
    // not left as empty cards until the new one is in (#123)
    // One drawn before follows what other pages changed since: the models
    // of a provider, and an agent's picked model, which holds its switch
    draft() {
      if (!followGateway()) readAgentsOff();
    },
    // the page is looked at and left open: coming back to the window
    // redraws only what changed
    render() {
      followGateway();
      // other computers' agents are asked again when drawn the same too
      if (gatewayHides("agents")) remoteAgentsAt($("#gatewayKeysBlock"));
      // and what each key has used of its limits, read on open only before
      refreshGatewayKeys();
    },
    // the language changed while the page is open
    relang() {
      if (providers && drawnFrom) renderGatewayView();
    },
    // the recent calls again, a page of them (the setting changed)
    calls() {
      if (view === "gateway" && providers && !$("#view-gateway").classList.contains("loading")) renderActivity();
    },
    // a first read still on its way is the one asked for at the press
    open() { if (gatewayKeys !== null || !gatewayKeysLoading) return loadGatewayKeys(); },
    // Get started's step 2 (gandli on X): show the gateway URL and local
    // key right beside the agent chips, and land on Gateway with Connect
    // open so a new user sees snippets and gateway keys at once.
    openConnect() {
      connectFolded = false;
      if (view !== "gateway") show("gateway");
      if (providers && !$("#view-gateway").classList.contains("loading")) renderConnect();
    },
    guide(body, hasAgents) {
      const raw = (state?.gateway || state?.settings?.gateway || "").replace(/\/+$/, "");
      if (!raw) return;
      const base = raw + "/v1";
      const remote = !!state?.settings?.onNetwork;
      const wrap = el("div", "guide-gw");
      wrap.dataset.feature = "gateway";
      wrap.append(el("span", "guide-say guide-gw-say",
        t(hasAgents ? "Or point any app or SDK at this gateway:" : "Or use the gateway directly in any app or SDK:")));
      const box = el("div", "guide-gw-box");
      const urlRow = el("div", "guide-gw-row");
      urlRow.append(
        el("span", "guide-gw-k", t("Base URL")),
        el("code", "guide-gw-v", base),
        copyBtn(base, t("Base URL")),
      );
      box.append(urlRow);
      const keyRow = el("div", "guide-gw-row");
      keyRow.append(el("span", "guide-gw-k", t(remote ? "Gateway key" : "API key")));
      if (remote) {
        keyRow.append(el("span", "guide-gw-note", t("Create a gateway key on the Gateway page")));
      } else {
        keyRow.append(
          el("code", "guide-gw-v guide-gw-key", "magpie"),
          copyBtn("magpie", t("Key")),
        );
      }
      box.append(keyRow);
      wrap.append(box);
      const acts = el("div", "guide-acts");
      const open = el("button", "text guide-open guide-gw-open", t("Open Gateway"));
      open.type = "button";
      open.onclick = (e) => {
        e.stopPropagation();
        if (mode === "window") magpie.call("gateway", "openConnect");
        else api("window/main?view=gateway&connect=1", {}).catch(statusErr);
      };
      acts.append(open);
      wrap.append(acts);
      body.append(wrap);
    },
  });
});

// A recorded call's request and response bodies, drawn here for the
// recent calls and shared with Usage's ledger and Routing's trace, which
// read the same calls (callBodyPanel); moved out of app.js, the core.
// a streamed reply's body is read as its reply, its events or as it came;
// the pick is one for every call and kept, the events drawn per call
let sseView = "events";
try { sseView = localStorage.getItem("magpie.sseView") || "events"; } catch {}
const sseShown = new Map(); // call id → how many events are drawn

function formatWireBody(raw) {
  if (!raw) return "";
  try { return JSON.stringify(JSON.parse(raw), null, 2); } catch { return raw; }
}

// A JSON body as a tree: each object and array folds at its bracket, its
// parts in the snippets' colours; the copy button a line shows on hover
// copies its value, and a click on a key copies the key. The text is the
// JSON pretty-printed, as before, so what is selected and copied by hand
// still reads as JSON. What is folded is kept by the body's key and the
// node's path, across the redraws a new call brings.
const jsonFolds = new Set();
function jsonTree(v, key) {
  const code = el("code", "jt");
  code.append(jtNode(v, undefined, "", key + "|", ""));
  return code;
}
function jtNode(v, k, indent, path, comma) {
  const f = document.createDocumentFragment();
  const head = el("span", "jt-head");
  f.append(indent, head);
  if (k !== undefined) {
    const ks = el("span", "jt-key", JSON.stringify(k));
    ks.title = t("Click to copy the key");
    // a click copies; a drag selects, as in any text
    ks.onclick = (ev) => {
      ev.stopPropagation();
      if (!String(getSelection())) copy(String(k), String(k), null);
    };
    head.append(ks, ": ");
  }
  const copyV = el("button", "jt-copy");
  copyV.type = "button";
  copyV.title = t("Copy value");
  copyV.append(svg(COPY_ICON, 11, 1.5));
  // a string's value is its text, not the JSON that quotes it
  copyV.onclick = (ev) => {
    ev.stopPropagation();
    copy(typeof v === "string" ? v : JSON.stringify(v, null, 2), k !== undefined ? String(k) : t("Value"), copyV);
  };
  if (v === null || typeof v !== "object") {
    head.append(el("span", typeof v === "string" ? "tk-s" : typeof v === "number" ? "tk-n" : "tk-k", JSON.stringify(v)), copyV);
    f.append(comma);
    return f;
  }
  const arr = Array.isArray(v);
  const keys = arr ? v.map((_, i) => i) : Object.keys(v);
  const [o, c] = arr ? ["[", "]"] : ["{", "}"];
  if (!keys.length) {
    head.append(o + c, copyV);
    f.append(comma);
    return f;
  }
  const tog = el("button", "jt-fold");
  tog.type = "button";
  tog.append(svg(CHEV_R, 10, 1.6));
  const kids = el("span", "jt-kids");
  const sum = el("button", "jt-sum", "…");
  sum.type = "button";
  sum.title = t("Unfold");
  sum.dataset.n = t(keys.length === 1 ? "1 item" : "{n} items", { n: keys.length });
  // the summary is on the head's line: what a click on it holds in place is
  // then its neighbours there, not the line after, which the unfolding pushes down
  head.prepend(tog);
  head.append(o, sum, copyV);
  f.append(kids, c, comma);
  let built = false;
  const set = (folded) => {
    if (!folded && !built) { // its insides are drawn the first time it opens
      built = true;
      keys.forEach((kk, i) => kids.append("\n", jtNode(v[kk], arr ? undefined : kk, indent + "  ", path + "/" + kk, i < keys.length - 1 ? "," : "")));
      kids.append("\n" + indent);
    }
    kids.hidden = folded;
    sum.hidden = !folded;
    tog.classList.toggle("open", !folded);
    tog.setAttribute("aria-expanded", String(!folded));
    tog.title = t(folded ? "Unfold" : "Fold");
    if (folded) jsonFolds.add(path); else jsonFolds.delete(path);
  };
  // the box keeps its height across a fold, so what is below it, and the
  // page, stay where they are
  const keep = () => { const pre = tog.closest("pre"); if (pre) pre.style.minHeight = pre.offsetHeight + "px"; };
  tog.onclick = (ev) => { ev.stopPropagation(); keep(); set(!kids.hidden); };
  sum.onclick = (ev) => { ev.stopPropagation(); keep(); set(false); };
  set(jsonFolds.has(path));
  return f;
}

// A streamed body (server-sent events) as its events: each one's name and
// its data, the data lines joined. Anything else is not one: null.
function parseSSE(raw) {
  if (!raw || !/^\s*(?::[^\n]*\n\s*)*(event|data|id|retry):/.test(raw)) return null;
  const events = [];
  let ev = null;
  const done = () => { if (ev && ev.data.length) events.push({ event: ev.event, data: ev.data.join("\n") }); ev = null; };
  for (const line of raw.split(/\r?\n/)) {
    if (line === "") { done(); continue; }
    if (line[0] === ":") continue; // a comment, a keep-alive
    const i = line.indexOf(":");
    const field = i < 0 ? line : line.slice(0, i);
    let value = i < 0 ? "" : line.slice(i + 1);
    if (value[0] === " ") value = value.slice(1);
    ev = ev || { event: "", data: [] };
    if (field === "event") ev.event = value;
    else if (field === "data") ev.data.push(value);
  }
  done();
  return events.length ? events : null;
}

const jsonOr = (s) => { try { return JSON.parse(s); } catch { return undefined; } };

// What a stream adds up to — its text, reasoning and tool calls, how it
// stopped and what it used — for the Anthropic Messages, OpenAI Responses,
// Chat Completions and Gemini streams; null for one it can't read.
function sseReply(events) {
  const out = {};
  const blocks = [];      // Anthropic content blocks, Chat tool calls, Responses items, in order
  const byKey = new Map();
  const block = (key, init) => { let b = byKey.get(key); if (!b) { b = { ...init }; byKey.set(key, b); blocks.push(b); } return b; };
  let kind = "";
  for (const e of events) {
    const d = jsonOr(e.data);
    if (!d || typeof d !== "object") continue;
    const type = d.type || e.event || "";
    if (d.error) { out.error = d.error; continue; }
    if (type === "message_start" && d.message) {
      kind = "anthropic";
      out.id = d.message.id; out.model = d.message.model;
      if (d.message.usage) out.usage = { ...d.message.usage };
    } else if (type === "content_block_start" && d.content_block) {
      kind = "anthropic";
      const cb = d.content_block;
      const b = block("a" + d.index, { type: cb.type });
      if (cb.type === "tool_use" || cb.type === "server_tool_use") { b.id = cb.id; b.name = cb.name; b.input = ""; }
      else if (cb.type === "text") b.text = cb.text || "";
      else if (cb.type === "thinking") b.thinking = cb.thinking || "";
      else Object.assign(b, cb);
    } else if (type === "content_block_delta" && d.delta) {
      const b = block("a" + d.index, { type: "text" });
      const x = d.delta;
      if (x.type === "text_delta") b.text = (b.text || "") + x.text;
      else if (x.type === "thinking_delta") b.thinking = (b.thinking || "") + x.thinking;
      else if (x.type === "input_json_delta") b.input = (b.input || "") + x.partial_json;
    } else if (type === "message_delta") {
      if (d.delta?.stop_reason) out.stop_reason = d.delta.stop_reason;
      if (d.usage) out.usage = { ...out.usage, ...d.usage };
    } else if (type.startsWith("response.")) {
      kind = "responses";
      if (d.response) {
        out.id = d.response.id; out.model = d.response.model; out.status = d.response.status;
        if (d.response.usage) out.usage = d.response.usage;
        if (d.response.error) out.error = d.response.error;
        if (d.response.incomplete_details) out.incomplete = d.response.incomplete_details;
        if (type === "response.completed" && d.response.output?.length) out.output = d.response.output;
      }
      const key = "r" + (d.item_id || d.item?.id || d.output_index);
      if (type === "response.output_item.added" || type === "response.output_item.done") {
        const it = d.item || {};
        const b = block(key, { type: it.type });
        if (it.type === "function_call" || it.type === "custom_tool_call") { b.call_id = it.call_id; b.name = it.name; }
        if (type === "response.output_item.done") {
          if (it.arguments !== undefined) b.arguments = it.arguments;
          if (it.input !== undefined) b.input = it.input;
          const text = (it.content || []).map((c) => c.text || c.refusal || "").join("");
          if (text) b.text = text;
          const sum = (it.summary || []).map((c) => c.text || "").join("\n\n");
          if (sum) b.summary = sum;
        }
      } else if (type === "response.output_text.delta" || type === "response.refusal.delta") {
        const b = block(key, { type: "message" }); b.text = (b.text || "") + d.delta;
      } else if (type === "response.reasoning_summary_text.delta" || type === "response.reasoning_summary.delta") {
        const b = block(key, { type: "reasoning" }); b.summary = (b.summary || "") + d.delta;
      } else if (type === "response.reasoning_text.delta" || type === "response.reasoning.delta") {
        const b = block(key, { type: "reasoning" }); b.text = (b.text || "") + d.delta;
      } else if (type === "response.function_call_arguments.delta") {
        const b = block(key, { type: "function_call" }); b.arguments = (b.arguments || "") + d.delta;
      } else if (type === "response.custom_tool_call_input.delta") {
        const b = block(key, { type: "custom_tool_call" }); b.input = (b.input || "") + d.delta;
      }
    } else if (Array.isArray(d.choices)) {
      kind = "chat";
      if (d.id) out.id = d.id;
      if (d.model) out.model = d.model;
      if (d.usage) out.usage = d.usage;
      for (const c of d.choices) {
        const x = c.delta || c.message || {};
        const msg = block("c" + (c.index || 0), { type: "message" });
        if (typeof x.content === "string") msg.content = (msg.content || "") + x.content;
        const r = x.reasoning_content ?? x.reasoning;
        if (typeof r === "string") msg.reasoning = (msg.reasoning || "") + r;
        for (const tc of x.tool_calls || []) {
          const b = block("c" + (c.index || 0) + ":" + (tc.index ?? tc.id), { type: "tool_call" });
          if (tc.id) b.id = tc.id;
          if (tc.function?.name) b.name = (b.name || "") + tc.function.name;
          if (tc.function?.arguments) b.arguments = (b.arguments || "") + tc.function.arguments;
        }
        if (c.finish_reason) out.finish_reason = c.finish_reason;
      }
    } else if (Array.isArray(d.candidates)) {
      kind = "gemini";
      if (d.modelVersion) out.model = d.modelVersion;
      if (d.usageMetadata) out.usage = d.usageMetadata;
      for (const c of d.candidates) {
        for (const p of c.content?.parts || []) {
          if (typeof p.text === "string") {
            const b = block("g" + (c.index || 0) + (p.thought ? "t" : ""), { type: p.thought ? "thought" : "text" });
            b.text = (b.text || "") + p.text;
          } else if (p.functionCall) blocks.push({ type: "functionCall", ...p.functionCall });
        }
        if (c.finishReason) out.finishReason = c.finishReason;
      }
    }
  }
  if (!kind && !out.error) return null;
  // the Responses API's own finished output is the reply, when it came
  const content = (out.output || blocks).filter((b) => !(kind === "chat" && b.type === "message" && !b.content && !b.reasoning));
  // a tool's arguments read as the object they spell, when they are whole
  for (const b of content) {
    for (const k of ["input", "arguments"]) {
      if (typeof b[k] !== "string") continue;
      const v = b[k] === "" && k === "input" ? {} : jsonOr(b[k]);
      if (v !== undefined) b[k] = v;
    }
  }
  const reply = {};
  for (const k of ["id", "model", "status"]) if (out[k] !== undefined) reply[k] = out[k];
  if (content.length) reply[{ anthropic: "content", responses: "output", gemini: "parts" }[kind] || "choices"] = content;
  for (const k of ["stop_reason", "finish_reason", "finishReason", "incomplete", "usage", "error"]) if (out[k] !== undefined) reply[k] = out[k];
  return reply;
}

// The data of each event, as JSON where it is JSON, under its name.
function sseEventNode(e, key) {
  const box = el("span", "sse-ev");
  if (e.event) box.append(el("span", "sse-name", "event: " + e.event + "\n"));
  const d = jsonOr(e.data);
  box.append(d !== null && typeof d === "object" ? jtNode(d, undefined, "", key + "|", "") : e.data); // [DONE] as it is
  return box;
}
function sseData(data) {
  const d = jsonOr(data);
  return d !== null && typeof d === "object" ? JSON.stringify(d, null, 2) : data; // [DONE] as it is
}
const SSE_PAGE = 200; // events drawn at a time: a long stream stays quick to open

function sseBodyPanel(label, raw, truncated, id) {
  const events = parseSSE(raw);
  if (!events) return null;
  const reply = sseReply(events);
  const panel = el("section", "call-body sse");
  const head = el("div", "call-body-head");
  head.append(el("span", "call-body-label", t(label)));
  if (truncated) head.append(el("span", "call-body-truncated", typeof truncated === "string" ? truncated : t("first 256 KB")));
  const views = [["reply", t("Reply")], ["events", t("Events")], ["raw", t("Raw")]].filter(([v]) => v !== "reply" || reply);
  let view = views.some(([v]) => v === sseView) ? sseView : "events";
  const count = el("span", "call-body-count", t(events.length === 1 ? "1 event" : "{n} events", { n: events.length }));
  const pick = segs(views, view, (v) => { view = sseView = v; try { localStorage.setItem("magpie.sseView", v); } catch {} draw(); });
  pick.classList.add("sse-views");
  const copyB = copyBtn("", t(label)); // what it copies is set below
  head.append(count, el("span", "grow"), pick, copyB);
  panel.append(head);
  const pre = el("pre");
  // a long stream's events come a page at a time; what draws more sits
  // under the box, where it stays as they come in rather than at the end
  // of what is drawn
  const foot = el("div", "call-body-foot");
  const shownNote = el("span");
  const moreB = el("button", "link", "");
  foot.append(shownNote, el("span", "grow"), moreB);
  panel.append(pre, foot);
  let code = null, shown = 0;
  const more = () => {
    const upto = Math.min(events.length, Math.max(sseShown.get(id) || 0, shown + SSE_PAGE));
    for (; shown < upto; shown++) code.append(sseEventNode(events[shown], id + "|ev" + shown));
    if (shown > SSE_PAGE) sseShown.set(id, shown);
    foot.hidden = view !== "events" || shown >= events.length;
    shownNote.textContent = t("{n} of {total} events shown", { n: shown, total: events.length });
    moreB.textContent = t("Show {n} more events", { n: Math.min(SSE_PAGE, events.length - shown) });
  };
  moreB.onclick = (ev) => { ev.stopPropagation(); more(); };
  const draw = () => {
    // the box keeps its height across a switch, so what is below it, and
    // the page, stay where they are
    if (pre.isConnected) pre.style.minHeight = pre.offsetHeight + "px";
    code = view === "reply" ? jsonTree(reply, id + "|reply") : el("code", view === "events" ? "jt" : "");
    pre.replaceChildren(code);
    pre.scrollTop = 0;
    shown = 0;
    if (view === "raw") code.textContent = raw;
    if (view === "events") more(); else foot.hidden = true;
  };
  // what is copied is what is shown: the reply, every event, or the body
  copyB.onclick = (ev) => {
    ev.stopPropagation();
    const text = view === "reply" ? JSON.stringify(reply, null, 2) : view === "raw" ? raw
      : events.map((e) => (e.event ? "event: " + e.event + "\n" : "") + sseData(e.data)).join("\n\n");
    copy(text, t(label), copyB);
  };
  draw();
  return panel;
}

// hiddenContentNote: a call's bodies with Show request content off
// (llxth1 on X), which the gateway didn't keep; the way to the switch,
// but in gateway mode, where they are other people's (TuChuan9527 on X)
function hiddenContentNote() {
  if (gatewayMode) return el("div", "none call-hidden", t("magpie keeps none of what requests said"));
  const p = el("div", "none call-hidden", t("Show request content is off in Settings › Privacy & Security: magpie keeps none of what requests said"));
  const go = el("button", "text", t("Settings › Privacy & Security"));
  go.type = "button";
  go.onclick = (e) => { e.stopPropagation(); openSettingsAt(e, "privacy", "#hideRequestTextRow"); };
  p.append(" ", go);
  return p;
}

// id, given, is a response's, whose stream reads as its events; key names
// the body for what is folded in it
function callBodyPanel(label, raw, truncated, id, key = id) {
  if (id) {
    const sse = sseBodyPanel(label, raw, truncated, id);
    if (sse) return sse;
  }
  const panel = el("section", "call-body");
  const head = el("div", "call-body-head");
  head.append(el("span", "call-body-label", t(label)));
  if (truncated) head.append(el("span", "call-body-truncated", typeof truncated === "string" ? truncated : t("first 256 KB")));
  const formatted = formatWireBody(raw);
  if (formatted) head.append(el("span", "grow"), copyBtn(raw, t(label)));
  panel.append(head);
  const pre = el("pre");
  const v = formatted ? jsonOr(raw) : undefined;
  if (v !== null && typeof v === "object") pre.append(jsonTree(v, key));
  else {
    const code = el("code", "", formatted || t("No body captured"));
    if (!formatted) code.classList.add("empty");
    pre.append(code);
  }
  panel.append(pre);
  return panel;
}

// modelInfo is the Gateway plugin's (out of the core script); the Routing
// plugin's group members call it too, once both have loaded.
// What agents are told of a model on the Gateway list (ARNO on Discord:
// 支持显示模型或者模型组更多的信息) and on a routing group's members: its
// reasoning levels, whether it takes images, video and audio, and the
// context it holds, as small chips at the row's end, and in full in their
// tooltip; a group's are what its members all have (its images, video and
// audio any one of its models'), and the tooltip names its models. Video
// and audio are said when its source listed them (`inputs`, pingqipai3 and
// ZtqLoXBN9yuE on X).
const IMAGE_GLYPH = "M2.5 3.5h11v9h-11zM2.5 10.5l3.25-3.25 3 3 2-2 2.75 2.75M10.25 6.75a.75.75 0 1 0 0-.01";
const MEDIA_GLYPH = { video: "M2 4.5h8.5v7H2zM10.5 7l3.5-2v6l-3.5-2", audio: "M3 6.5v3M5.5 4.5v7M8 2.5v11M10.5 4.5v7M13 6.5v3" };
function effortSpan(levels) {
  const say = levels.map((l) => t(l));
  return say.length > 2 ? `${say[0]}–${say[say.length - 1]}` : say.join(" / ");
}
function modelInfo(m) {
  const box = el("span", "minfo");
  const lines = [];
  // a group left to its models' levels says the ones they share; Codex's
  // Persistent and Ultra, offered beside them, are said apart (codex)
  const all = m.efforts || [];
  const levels = m.group && !m.named && m.shared?.length ? all.filter((l) => m.shared.includes(l)) : all;
  const codex = all.filter((l) => !levels.includes(l));
  // a decision model answers a routing group's questions, it doesn't reason
  if (decideEntry(m)) lines.push(t(m.group ? "Decision group: System One and routing groups ask it, agents never see it" : "Decision model: routing groups ask it, agents never see it"));
  else if (levels.length) {
    box.append(el("span", "badge mi-effort", effortSpan(levels)));
    // a group's levels are not its own: they are the ones every model in it
    // has, as its images are whichever member's and its window the largest's,
    // or the ones the user named on it. Codex's Persistent and Ultra, offered
    // beside the shared ones, are said apart: a member without one is sent
    // its strongest (zyh6036 on X read Persistent as one every model has)
    const say = (ls) => ls.map((l) => t(l)).join(", ");
    if (m.group && m.named) lines.push(t("Reasoning: {levels} (the levels named on the group)", { levels: say(levels) }));
    else if (m.group) {
      lines.push(t("Reasoning: {levels} (the levels every model in it has)", { levels: say(levels) }));
      if (codex.length) lines.push(t("Codex also: {levels} (sent as each model's strongest)", { levels: say(codex) }));
    } else lines.push(t("Reasoning: {levels}", { levels: say(levels) }));
  } else lines.push(t("Reasoning levels: none known"));
  // nothing read of its images either way: magpie counts it text-only for a
  // describer (gateway.blindTo), which is not the same as its list saying so,
  // so it is not called text-only here either. Only a model that carries the
  // flag is unknown; one magpie has an answer for carries no such key at all.
  const imgUnknown = m.imagesUnknown === true;
  if (m.images) {
    const c = el("span", "badge mi-img");
    c.append(svg(IMAGE_GLYPH, 11, 1.4));
    box.append(c);
  }
  lines.push(t(imgUnknown ? "Images: not known" : m.images ? (m.group ? "Accepts images (one of its models does)" : "Accepts images") : "Text only"));
  for (const k of ["video", "audio"]) if (m.inputs?.includes(k)) {
    const c = el("span", "badge mi-media mi-" + k);
    c.append(svg(MEDIA_GLYPH[k], 11, 1.4));
    box.append(c);
    lines.push(t(k === "video" ? (m.group ? "Accepts video (one of its models does)" : "Accepts video") : m.group ? "Accepts audio (one of its models does)" : "Accepts audio"));
  }
  if (m.context) {
    box.append(el("span", "badge mi-ctx", ctxShort(m.context)));
    // a group's is its largest model's unless it follows its smallest
    // (follows "smallest") or the user named one ("own")
    lines.push(t(!m.group || m.follows === "own" ? "Context: {n} tokens" : m.follows === "smallest" ? "Context: {n} tokens (the smallest of its models')" : "Context: {n} tokens (the largest of its models')", { n: m.context.toLocaleString(intlLang()) }));
  }
  if (m.output) lines.push(t("Output: up to {n} tokens", { n: m.output.toLocaleString(intlLang()) }));
  if (m.group && m.members?.length) lines.push(t("Models: {models}", { models: m.members.join(", ") }));
  box.title = lines.join("\n");
  return box;
}
