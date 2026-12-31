// Caller keys use the same account list and edit controls as provider keys.
let gatewayKeys = null, gatewayKeyDraft = null, gatewayKeysBusy = false;
// gatewayOwnDraft is the value typed for a new key of the user's own (one
// its clients already send, love1sbug on X); "" lets magpie make one
let gatewayOwnDraft = "";
// gatewayAccountNames maps a key's stored account entry ("<provider>/<id>",
// #905) to how it is shown; what no provider has now is shown as it is kept
let gatewayAccountNames = {};
// the account groups a key's accounts may name, "@<id>" or "!@<id>"
// (LeiWang_2000 on X), for the badges' words
let gatewayAccountGroups = [];
let gatewayKeysRead = 0;
// gatewayKeysLoading is the read of a load on its way, 0 when none is
let gatewayKeysLoading = 0;
// gatewayUsageHidden: the header's Hide usage was clicked, so the keys'
// usage lines (today, this month, in all) are left off and the list reads
// clean (chen on Discord). Kept in settings.json (gateway-key-usage), so
// it holds over restarts, updates and a Docker image pulled again, and in
// every browser; the list's read says it.
let gatewayUsageHidden = false;
// gatewayKeysErr is why the list couldn't be read, said in its place until
// a read works: a redraw of the page (the providers' poll) keeps it
let gatewayKeysErr = "";
// gatewayLimit is the key whose limit editor is open, and its draft
// (#585): what is picked in it is sent only by its Save.
let gatewayLimit = null;
let connectURL = "", connectKeyID = "", connectSecret = null;
// connectWant and connectKeyWant are the address and gateway key picked in
// Gateway's Connect, kept across reloads, restarts and updates (coeo91 on
// Discord: the LAN address went back to 127.0.0.1); "" for a key is This
// computer
let connectWant = "", connectKeyWant = "";
try {
  connectWant = localStorage.getItem("magpie.connectAddress") || "";
  connectKeyWant = localStorage.getItem("magpie.connectKey") || "";
} catch {}
function keepPick(name, v) {
  try { localStorage.setItem(name, v); } catch {}
}

function connectPick(id, label, text, options, value, choose) {
  const b = el("button", "val");
  b.id = id;
  b.type = "button";
  b.setAttribute("aria-label", t(label));
  b.append(el("code", "", text), svg(CHEV, 11, 1.6));
  b.onclick = () => {
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, options, value, choose, label);
  };
  return b;
}

async function selectConnectKey(id) {
  connectKeyID = id;
  connectSecret = null;
  renderConnect();
  if (!id || !providers?.gateway.lan) return;
  const key = gatewayKeys?.find((k) => k.id === id && !k.off);
  if (!key) return;
  try {
    const out = await api("caller-keys/copy-key", { key: id });
    // by its mask: a refresh meanwhile reads the same key into a new list
    if (connectKeyID !== id || gatewayKeys?.find((k) => k.id === id)?.masked !== key.masked) return;
    connectSecret = { id, secret: out.secret };
    if (view === "gateway") renderConnect();
  } catch (e) { status(t(e.message), "err"); }
}
// gatewayHeld: while the mouse or a finger is down on the page, what would
// draw it again (draw) waits until it is let go. A press and a lift on two
// different buttons are no click: a list drawn between them, by the window
// coming back, the providers' poll or what a key has spent, took the click
// with it, and now and then a key's models menu didn't open (isaac on
// Discord). A finger's click comes a while after its lift; a press never
// let go (dragged out of the window) holds nothing for long.
let gatewayPress = 0;
const gatewayLater = new Set();
const gatewayHeld = (draw) => performance.now() - gatewayPress < 5e3 && !!gatewayPress && !!gatewayLater.add(draw);
document.addEventListener("pointerdown", (e) => {
  if (e.button === 0 && !e.ctrlKey && e.target.closest?.("#view-gateway")) gatewayPress = performance.now();
}, true);
for (const up of ["pointerup", "pointercancel"]) document.addEventListener(up, (e) => {
  const press = gatewayPress;
  if (press) setTimeout(() => {
    if (gatewayPress !== press) return;
    gatewayPress = 0;
    const later = [...gatewayLater];
    gatewayLater.clear();
    if (view === "gateway" && providers) for (const draw of later) draw();
  }, e.pointerType === "mouse" ? 0 : 350);
}, true);

async function loadGatewayKeys(moved) {
  const read = gatewayKeysLoading = ++gatewayKeysRead;
  try {
    const out = await api("caller-keys");
    if (read !== gatewayKeysRead) return;
    // A fresh list also refreshes a selected credential, which may have rotated.
    connectSecret = null;
    // the same list as is drawn stays, unless its rows were moved by hand:
    // the page opened again drew every key anew, which nothing had changed
    const said = () => JSON.stringify([gatewayKeys, gatewayAccountNames, gatewayAccountGroups, gatewayUsageHidden, gatewaySkydiveOn, gatewayKeysErr]);
    const was = said();
    gatewayKeys = out.keys || [];
    gatewayAccountNames = out.accountNames || gatewayAccountNames;
    gatewayAccountGroups = out.accountGroups || gatewayAccountGroups;
    gatewayUsageHidden = !!out.usageHidden;
    gatewaySkydiveOn = !!out.skydive;
    gatewayKeysErr = "";
    if (moved === true || said() !== was) renderGatewayKeys();
    if (view === "gateway" && providers) selectConnectKey(connectKeyID);
  } catch (e) {
    if (read !== gatewayKeysRead) return;
    // a list read before stays: only one never read is said unreadable
    if (gatewayKeys !== null) return status(t(e.message), "err");
    gatewayKeysErr = e.message;
    renderGatewayKeys();
  } finally {
    if (gatewayKeysLoading === read) gatewayKeysLoading = 0;
  }
}

// refreshGatewayKeys reads the keys again for what each has used, of its
// limits and in all, which only a visit to the page read before: left
// open, a reset key's line said $0.00 however much was spent after it
// (Young on Discord).
// It runs as the page is drawn again (the window back, a Refresh) and on
// a timer while the page is in sight; the list is drawn again only when
// it changed, and not while a key is being added, renamed or its limit
// edited, nor while an action is on its way. Nor is it read while a load
// is: the page opened reads the keys, and is drawn as its providers come
// in, whose refresh took the load's place, so a list neither could read
// was said nowhere (#4383).
async function refreshGatewayKeys() {
  if (gatewayKeys === null || gatewayKeysBusy || gatewayKeysLoading) return;
  const read = ++gatewayKeysRead;
  let out;
  try { out = await api("caller-keys"); } catch { return; }
  if (read !== gatewayKeysRead || gatewayKeysBusy) return;
  const keys = out.keys || [];
  const names = out.accountNames || gatewayAccountNames;
  const groups = out.accountGroups || gatewayAccountGroups;
  const hidden = !!out.usageHidden;
  if (
    JSON.stringify(keys) === JSON.stringify(gatewayKeys) &&
    JSON.stringify(names) === JSON.stringify(gatewayAccountNames) &&
    JSON.stringify(groups) === JSON.stringify(gatewayAccountGroups) &&
    hidden === gatewayUsageHidden
  ) return;
  if (gatewayKeyDraft !== null || gatewayLimit !== null || $("#gatewayKeys .rename-in")) return;
  if (gatewayHeld(refreshGatewayKeys)) return;
  // Connect's key given a new secret, renamed, switched off or removed
  // elsewhere (another window, the command line) is read again (#11684)
  const connect = (list) => { const k = list.find((k) => k.id === connectKeyID); return k && !k.off ? k.name + " " + k.masked : ""; };
  const moved = connect(keys) !== connect(gatewayKeys);
  gatewayKeys = keys;
  gatewayAccountNames = names;
  gatewayAccountGroups = groups;
  gatewayUsageHidden = hidden;
  renderGatewayKeys();
  if (moved && view === "gateway" && providers) selectConnectKey(connectKeyID);
}
// the timer: only while the Gateway page is in sight, as a look with
// nothing to do wakes the web content process all the same (#3185), and
// while a key is on, as each on key's spend line can change
let gatewayKeysTick = 0;
function gatewayKeysTicks() {
  const page = $("#view-gateway");
  if (!page || page.hidden || document.hidden) { clearInterval(gatewayKeysTick); gatewayKeysTick = 0; return; }
  gatewayKeysTick ||= setInterval(() => {
    if ($("#view-gateway").hidden || document.hidden) return gatewayKeysTicks();
    if (view === "gateway" && gatewayKeys?.some((k) => !k.off)) refreshGatewayKeys();
  }, 15e3);
}

// gatewayKeyAction's quiet(e) says the caller handles e itself, which is
// then not said in the status line.
async function gatewayKeyAction(action, body, quiet) {
  if (gatewayKeysBusy) return null;
  gatewayKeysBusy = true;
  gatewayKeysRead++;
  try {
    const out = await api("caller-keys/" + action, body);
    gatewayKeysRead++;
    connectSecret = null;
    gatewayKeys = out.keys || [];
    gatewayAccountNames = out.accountNames || gatewayAccountNames;
    gatewayAccountGroups = out.accountGroups || gatewayAccountGroups;
    // a key being named stays through what is done to another
    if (action === "add-key") gatewayKeyDraft = null;
    if (action === "limit-key" || !gatewayKeys.some((k) => k.id === gatewayLimit?.id)) gatewayLimit = null;
    renderGatewayKeys();
    if (view === "gateway" && providers) selectConnectKey(connectKeyID);
    return out;
  } catch (e) {
    if (!quiet?.(e)) status(t(e.message), "err");
    return null;
  } finally {
    gatewayKeysBusy = false;
  }
}

// gatewayOwnKeyAction is gatewayKeyAction for a value of the user's own,
// which the gateway refuses when it is one of their providers' API keys
// (access.ErrUpstreamKey) until they say it is meant (cxzlw on Discord:
// dsh sends one key both to magpie and to DeepSeek, whose web search,
// fetch and voice it reaches straight).
const UPSTREAM_KEY_REFUSAL = "This is one of your providers' API keys: give the gateway key a value of its own";
async function gatewayOwnKeyAction(action, body) {
  let upstream = false;
  const out = await gatewayKeyAction(action, body, (e) => (upstream = e.message === UPSTREAM_KEY_REFUSAL));
  if (out || !upstream) return out;
  if (!(await confirmAction(t("Use a provider's API key?"), t("This is one of your providers' API keys. Anyone you give this gateway key to can also use that provider's account directly, without magpie."), t("Use it")))) return null;
  return gatewayKeyAction(action, { ...body, upstream: true });
}

function gatewayRename(k) {
  // the key's name is the user's own label (own-name): Hide accounts
  // hides an address in it only, not a name that reads as an account's
  // login (0xBCD18E on X)
  const b = el("button", "n rename own-name", k.name);
  b.title = t("Rename");
  b.onclick = () => {
    const i = input(k.name, t("Name"));
    i.className = "rename-in";
    i.setAttribute("aria-label", t("Name"));
    let finished = false;
    const done = async (save) => {
      if (finished) return;
      finished = true;
      // Keep the other controls in place when blur precedes their click.
      i.replaceWith(b);
      if (save && i.value.trim() !== k.name) await gatewayKeyAction("rename-key", { key: k.id, name: i.value });
    };
    i.onkeydown = boxKeys(done);
    i.onblur = () => done(true);
    b.replaceWith(i);
    i.focus({ preventScroll: true });
  };
  return b;
}

// gatewaySeen: all of x is in sight on the Gateway page
const gatewaySeen = (x) => {
  const r = x.getBoundingClientRect(), v = $("#view-gateway").getBoundingClientRect();
  return r.top >= v.top && r.bottom <= v.bottom;
};

function gatewayKeyForm() {
  const box = el("div", "acc adding");
  const name = input(gatewayKeyDraft, t("Key name, e.g. Laptop"));
  name.setAttribute("aria-label", t("Gateway key name"));
  name.oninput = () => { gatewayKeyDraft = name.value; };
  const own = input(gatewayOwnDraft, t("Your own key (optional)"), "password");
  own.setAttribute("aria-label", t("Gateway key value"));
  own.title = t("Leave empty and magpie makes a key. Or enter one your clients already send, from another gateway, so they keep working.");
  own.autocomplete = "off";
  own.oninput = () => { gatewayOwnDraft = own.value; };
  const add = el("button", "text primary", t("Create"));
  const go = async (e) => {
    add.disabled = true;
    // the key made goes after the last: from a list ending out of sight,
    // the press that made it takes the reader to its row, for the Copy the
    // toast tells of
    const until = !gatewaySeen(box.parentElement.lastElementChild) && scrollOnPurpose(e, 3000) ? performance.now() + 3000 : 0;
    const had = new Set(gatewayKeys.map((k) => k.id));
    const mine = own.value.trim() !== "";
    const body = mine ? { name: name.value, secret: own.value } : { name: name.value };
    if (gatewayGroupDraft) body.group = gatewayGroupDraft;
    const out = await (mine ? gatewayOwnKeyAction : gatewayKeyAction)("add-key", body);
    if (!out) {
      add.disabled = false;
      if (until) arrived($("#view-gateway"));
      return;
    }
    gatewayOwnDraft = "";
    gatewayGroupDraft = "";
    status(t(mine ? "Gateway key created. Clients that send this key reach magpie now." : "Gateway key created. Use Copy on its row to connect a client."), "ok");
    // asked first whether a provider's key is meant, the press is long past
    if (performance.now() >= until) return;
    const made = [...$("#gatewayKeys").querySelectorAll(".acc[data-key]")].find((r) => !had.has(r.dataset.key));
    if (made && !gatewaySeen(made)) made.scrollIntoView({ block: "center" });
    arrived($("#view-gateway"));
  };
  add.onclick = go;
  const cancelled = () => { gatewayKeyDraft = null; gatewayOwnDraft = ""; gatewayGroupDraft = ""; renderGatewayKeys(); };
  for (const i of [name, own]) i.onkeydown = (e) => {
    e.stopPropagation();
    if (e.key === "Enter" && !add.disabled) go(e);
    else if (e.key === "Escape") cancelled();
  };
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = cancelled;
  const fields = el("div", "kf");
  fields.append(name, own);
  const bar = el("div", "kb");
  bar.append(...gatewayGroupDraftPick(), el("span", "grow"), cancel, add);
  box.append(fields, bar);
  return box;
}

// addGatewayKey opens the form at the top of the list, right under the
// button: after the keys, it opened out of sight below a long list, and the
// button seemed to do nothing (Yi_timeL on X). The page stays where it is,
// but for a button at the window's foot, whose form is brought up whole.
function addGatewayKey(e) {
  gatewayKeyDraft ??= "";
  renderGatewayKeys();
  const form = $("#gatewayKeys .adding");
  if (!form) return;
  form.querySelector("input").focus({ preventScroll: true });
  if (gatewaySeen(form) || !scrollOnPurpose(e, 400)) return;
  form.scrollIntoView({ block: "nearest" });
  arrived($("#view-gateway"));
}

function copyCallerKeyBtn(k) {
  const cp = copyBtn("", t("Gateway key"));
  cp.setAttribute("aria-label", t("Copy gateway key"));
  cp.onclick = async () => {
    try {
      const out = await api("caller-keys/copy-key", { key: k.id });
      await copy(out.secret, t("Gateway key"), cp);
    } catch (e) { status(t(e.message), "err"); }
  };
  return cp;
}

function renderGatewayKeys() {
  // a drag in progress keeps its rows: the list is drawn when it ends
  if (gatewayKeysArranging) { gatewayKeysRenderPending = true; return; }
  const box = $("#gatewayKeys");
  $("#gatewayKeysBlock").hidden = !gwKeysShown();
  $("#gatewayKeysOff").hidden = gwKeysShown();
  // where the reader is on the page and in the form of a key being added,
  // kept as the list is drawn again: WebKit lays the page out as the box
  // with the focus goes, the list empty, and is at the top
  const v = $("#view-gateway"), at = v.scrollTop;
  const f = document.activeElement, field = [...box.querySelectorAll(".adding input")].indexOf(f);
  const caret = field < 0 ? [] : [f.selectionStart, f.selectionEnd];
  const over = box.querySelector(".acc:hover")?.dataset.key;
  box.replaceChildren();
  $("#addGatewayKey").onclick = addGatewayKey;
  $("#accountGroups").onclick = () => gatewayAccountGroupsEditor();
  gatewayUsageButton();
  // keys: a badge left unset folds away until the row is pointed at, as
  // on a provider's keys, so nothing invisible holds a place in the row
  const list = el("div", "accts gw-keys");
  if (gatewayKeys === null) {
    if (gatewayKeysErr) list.append(el("div", "none", t(gatewayKeysErr))), box.append(list);
    return;
  }
  if (gatewayKeyDraft !== null) list.append(gatewayKeyForm());
  else if (!gatewayKeys.length) list.append(el("div", "none", t("No gateway keys yet")));
  const rows = [];
  // a key's icon (chen on Discord): once one key has one, a key without
  // shows the plain box, so the names stay in line; till then no row does
  const icons = gatewayKeys.some((k) => k.icon);
  for (const k of gatewayKeys) {
    const row = el("div", "acc" + (k.off ? " off" : " in-use"));
    rows.push(row);
    row.dataset.key = k.id;
    const tick = el("button", "dot tick");
    tick.title = t(k.off ? "Enable key" : "Disable key");
    tick.setAttribute("aria-label", tick.title);
    if (!k.off) tick.append(svg(CHECK, 10, 2.2));
    tick.onclick = () => gatewayKeyAction(k.off ? "on-key" : "off-key", { key: k.id });
    // the copy sits by the key it copies (the owner: stranded among the
    // badges it read as nobody's); Rotate and Remove wait in the row's menu
    row.append(tick, ...(icons ? [icon(k.icon || "generic")] : []), gatewayRename(k), el("span", "plan mono", k.masked), copyCallerKeyBtn(k), el("span", "grow"), ...gatewayGroupBadge(k), ...(k.browser ? [gatewayBrowserTag()] : k.readOnly ? [gatewayReadOnlyTag()] : k.admin && gatewayKeyCanAdmin(k) ? [gatewayAdminTag(k)] : []), ...(k.memory && gatewayKeyCanAdmin(k) ? [gatewayMemoryTag()] : []), ...(k.library && gatewayKeyCanAdmin(k) ? [gatewayLibraryTag(k)] : []), ...(k.usage && gatewayKeyCanAdmin(k) ? [gatewayUsageTag()] : []), gatewayModelsBadge(k), ...gatewayKeptOutBadge(k), ...gatewayMCPBadge(k), gatewayQuotasBadge(k), ...(k.browser || k.readOnly ? [] : [gatewayConcurrencyBadge(k), ...gatewaySessionsBadge(k), ...gatewaySkydiveBadge(k), ...gatewayLevelsBadge(k), gatewayTierBadge(k), gatewayRoutingBadge(k), gatewayRedactBadge(k)]), gatewayLimitBadge(k), gatewayKeyMore(k));
    const under = gatewayLimit?.id === k.id ? [gatewayLimitEditor(k)] : [...keyUsed(k).map((u) => gatewayLimitLine(k, u)), ...(gatewayUsageHidden ? [] : gatewaySpendLine(k))];
    if (under.length) row.classList.add("with-limit"), row.append(...under);
    row.onpointerenter = () => gatewayKeyFit(row);
    list.append(row);
  }
  box.append(list);
  gatewayKeysArrange(list, rows);
  const page = gatewayKeyPage();
  if (page) box.append(page);
  if (v.scrollTop !== at) v.scrollTop = at;
  // drawn again under a pointer that stays still, a row keeps its badges
  const under = rows.find((r) => r.dataset.key === over);
  if (under) gatewayKeyFit(under);
  // nor when the list gets another width there (the window put to the side
  // by a shortcut, the sidebar folded)
  new ResizeObserver(() => requestAnimationFrame(() => { const r = list.querySelector(".acc[data-key]:hover"); if (r) gatewayKeyFit(r); })).observe(list);
  const back = field < 0 ? null : list.querySelectorAll(".adding input")[field];
  back?.focus({ preventScroll: true });
  back?.setSelectionRange(...caret);
}

// gatewayUsageButton: Hide usage, or Show usage while hidden, beside
// Account groups; there only while a key has a usage line to hide. Its
// English is kept in data-en, so a change of language words it right.
function gatewayUsageButton() {
  const b = $("#gatewayKeysUsage");
  b.dataset.en = gatewayUsageHidden ? "Show usage" : "Hide usage";
  b.textContent = t(b.dataset.en);
  b.hidden = !gatewayKeys?.some((k) => k.spend?.total?.calls);
  b.onclick = async () => {
    const was = gatewayUsageHidden;
    gatewayUsageHidden = !was;
    renderGatewayKeys();
    try { gatewayUsageHidden = !!(await api("settings/gateway-key-usage", { hidden: !was })).usageHidden; }
    catch (e) { gatewayUsageHidden = was; status(t(e.message), "err"); }
    renderGatewayKeys();
  };
}

// gatewayKeysArrange: the keys are listed in the order the user puts them
// in (alextjy on Discord), dragged by a row anywhere off its buttons, or
// moved with Alt+↑/↓ on it, as the search APIs are (searchArrange); the
// grip that says so shows on the row under the pointer. The order is kept
// with the keys (move-key), so `magpie gateway-key list`, Connect's key
// picker and the Requests page's key filter list them the same way. The
// new order shows at once, and the list is read again when it can't be
// saved.
let gatewayKeysArranging = false, gatewayKeysRenderPending = false;
function gatewayKeysArranged() {
  gatewayKeysArranging = false;
  if (gatewayKeysRenderPending) { gatewayKeysRenderPending = false; renderGatewayKeys(); }
}
function gatewayKeysArrange(list, rows) {
  if (rows.length < 2) return;
  list.classList.add("reorderable");
  const move = async (row, to) => {
    const from = rows.indexOf(row);
    if (gatewayKeysBusy || to < 0 || to >= rows.length || to === from) return;
    const id = row.dataset.key, focus = document.activeElement === row;
    const next = [...gatewayKeys];
    next.splice(to, 0, ...next.splice(from, 1));
    gatewayKeys = next;
    renderGatewayKeys();
    const refocus = () => { if (focus) $(`#gatewayKeys .acc[data-key="${CSS.escape(id)}"]`)?.focus({ preventScroll: true }); };
    refocus();
    if (await gatewayKeyAction("move-key", { key: id, index: to })) status(t("Gateway key order saved"), "ok");
    else await loadGatewayKeys(true); // not saved: the order as it is kept
    refocus();
  };
  for (const row of rows) {
    const name = row.querySelector(".n")?.textContent || "";
    row.tabIndex = 0;
    row.setAttribute("role", "group");
    row.setAttribute("aria-label", name + " · " + t("Drag to reorder · Alt+↑/↓ to move"));
    row.title = t("Drag to reorder · Alt+↑/↓ to move");
    row.prepend(el("span", "grip"));
    row.addEventListener("click", (e) => {
      if (row.dataset.dragged) { e.preventDefault(); e.stopImmediatePropagation(); }
    }, true);
    row.onkeydown = (e) => {
      if (e.target !== row || !e.altKey || !["ArrowUp", "ArrowDown"].includes(e.key) || gatewayKeysArranging) return;
      e.preventDefault(); e.stopPropagation();
      move(row, rows.indexOf(row) + (e.key === "ArrowUp" ? -1 : 1));
    };
    row.onpointerdown = (e) => {
      if (gatewayKeysArranging || gatewayKeysBusy || e.target.closest("input, textarea, select, a, button, .key-limit-ed")) return;
      gatewayKeysArranging = dragRows(e, row, row, list, rows, (to) => move(row, to), () => { closeProtoMenu(); closeAgentMenu(); },
        gatewayKeysArranged);
    };
  }
}

// the key page (the gateway's /me): where a key's holder, with their key
// alone, sees what it has used and may use and the setup for their agents
// (zytszone on X: a department shares one magpie, whose app its people
// can't be given). Its address is one other people's computers open
// (lanFar); with none known, in a container opened as localhost, the line
// says the path and whose address it is at, with nothing to copy.
function gatewayKeyPage() {
  const g = providers?.gateway, lan = lanFar(gwLAN(g), g?.container);
  const at = g?.publicURL || (lan.includes(connectURL) ? connectURL : lan[0]);
  if (!at && !(g?.lan && g.container) || !gatewayKeys?.length) return null;
  const url = (at || "").replace(/\/+$/, "") + "/me";
  const p = el("div", "usage-note gw-key-page");
  p.append(el("span", "", t("Key holders see their usage and setup at")), " ", el("code", "", url),
    at ? copyBtn(url, t("Key page")) : el("span", "", " · " + t("Other devices open it at the host’s own address, which MAGPIE_PUBLIC_URL puts here")));
  return p;
}

const ROTATE_GLYPH = "M13.5 8a5.5 5.5 0 1 1-1.6-3.9M13.5 2.5v3.25h-3.25";
const REMOVE_GLYPH = "M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5M7 7v4M9 7v4";
const KEEP_OUT_GLYPH = "M8 1.8a6.2 6.2 0 1 0 0 12.4A6.2 6.2 0 0 0 8 1.8zM3.6 3.6l8.8 8.8";
const ICON_GLYPH = "M2.5 3.5h11v9h-11z M2.5 10.8l3-3 2.4 2.4 1.9-1.9 3.7 3.7 M10.3 6.3h.01";
const MCP_GLYPH = "M6 2.5v3M10 2.5v3M4.5 5.5h7V8a3.5 3.5 0 0 1-7 0zM8 11.5v2";
const POWER_GLYPH = "M8 2.5v5M4.8 4.6a4.75 4.75 0 1 0 6.4 0";
// gatewayKeyFit: a setting that isn't set shows its badge on the row under
// the pointer, and only whole: each, in the row's order, that fits in the
// gap before the badges, or past the end of a limit's or the usage's text.
// It gives back the others, which the row's menu has.
function gatewayKeyFit(row) {
  const bs = [...row.querySelectorAll(":scope > .amodels:not(.set)")];
  for (const b of bs) b.classList.remove("fits");
  const box = (e) => e.getBoundingClientRect(), z = box(row).width / row.offsetWidth || 1, gap = 9 * z;
  const words = (e) => { const r = document.createRange(); r.selectNodeContents(e); return r; };
  // the room each takes whole, and has already: its menu is open, or the
  // keyboard is on it
  const all = bs.map((b) => ({ b, whole: box(words(b)).width + 15 * z + gap, has: box(b).width && box(b).width + gap }));
  const text = row.lastElementChild;
  let room;
  if (text.matches(".key-limit, .key-spend")) {
    const rs = [...words(text).getClientRects()], end = Math.max(...rs.map((r) => r.bottom)) - 4 * z;
    room = box(row.querySelector(".gw-key-more")).left - gap - Math.max(...rs.filter((r) => r.bottom > end).map((r) => r.right));
  } else {
    // no gap where the set badges take a second line, over the limit's editor
    const line = box(row.querySelector(".tick")).bottom, wraps = [...row.querySelectorAll(":scope > .amodels.set")].some((b) => box(b).top > line);
    room = wraps ? 0 : box(row.querySelector(":scope > .grow")).width;
    if (room) for (const o of all) room += o.has;
  }
  // a menu the keyboard opened has them all: none is shown on the row
  const off = !row.matches(":hover");
  return all.filter((o) => {
    const fits = o.whole <= room;
    if (fits) room -= o.whole, o.b.classList.add("fits");
    return !o.has && (off || !fits);
  }).map((o) => o.b);
}
// gatewayKeyLeft: those as the row's menu has them, in their own words and
// with their own pickers, which open from the badge, shown while they do
function gatewayKeyLeft(row) {
  const icons = { "key-models": LIST_GLYPH, limit: LIMIT_GLYPH, "key-quotas": QUOTAS_GLYPH, "key-conc": AT_ONCE_GLYPH, "key-tier": BOLT, "key-routing": ROUTES_GLYPH, "key-redact": SHIELD };
  return gatewayKeyFit(row).map((b, i) => ({ name: b.textContent, literal: true, tip: b.title, icon: icons[b.classList[1]], sep: !i, run: async (e) => {
    b.classList.add("asked");
    try { await b.onclick(e); } finally { b.classList.remove("asked"); }
  } }));
}
const LIMIT_GLYPH = "M2.6 11.5a6 6 0 1 1 10.8 0M8 9.5l2.75-3";
const QUOTAS_GLYPH = "M2.5 5.5h11M2.5 10.5h11M9.5 3.5v4M5.5 8.5v4";
const AT_ONCE_GLYPH = "M2.5 4.5h9M9.5 2.5l2 2-2 2M2.5 11.5h9M9.5 9.5l2 2-2 2";
const ROUTES_GLYPH = "M2.5 8h3.5l3.5-4h4M6 8l3.5 4h4M11.75 2.25 13.5 4l-1.75 1.75M11.75 10.25 13.5 12l-1.75 1.75";
function gatewayKeyMore(k) {
  const more = el("button", "copy gw-key-more");
  more.type = "button";
  more.title = t("Key actions");
  more.setAttribute("aria-label", t("Key actions"));
  more.setAttribute("aria-haspopup", "menu");
  more.append(svg(DOTS, 14, 2));
  more.onclick = (e) => {
    e.stopPropagation();
    if (more.classList.contains("open")) return closeAgentMenu();
    // off and on again here too, by name, beside Remove (wei_VC on X:
    // the tick alone wasn't seen as a switch, so a key was removed and
    // added again)
    openRowMenu(more, [
      { name: k.off ? "Enable key" : "Disable key", icon: POWER_GLYPH, run: () => gatewayKeyAction(k.off ? "on-key" : "off-key", { key: k.id }) },
      // read-only (Steven on Discord: a desk display's key reads quotas
      // and usage, and uses nothing); the sharing key is given to agents.
      // Magpie Browser's key connects the extension alone, and stays so:
      // it is in a zip in Downloads
      ...(k.browser ? [] : [k.readOnly
        ? { name: "Give full access", icon: EYE_GLYPH, run: () => gatewayKeyAccess(k, false) }
        : { name: "Make read-only", icon: EYE_GLYPH, run: () => gatewayKeyAccess(k, true), off: k.lan, why: k.lan ? t("The sharing key is given to agents, so it can't be read-only") : "" }]),
      { name: "Icon", icon: ICON_GLYPH, run: () => gatewayIconAsk(k) },
      // the MCP servers and tools it may use (wakaka on Discord); the
      // Browser key connects the extension alone
      ...(k.browser ? [] : [{ name: "MCP servers", icon: MCP_GLYPH, run: () => gatewayMCPPick(k, more) }]),
      // every account but some, those signed in later too (LeiWang_2000
      // on X); the Browser key uses no account
      // a name of the key's own for a model it may use (tsingchao on X)
      ...(k.browser || k.readOnly ? [] : [{ name: "Model names", icon: MCP_GLYPH, run: () => gatewayAliasesAsk(k) }]),
      ...(k.browser ? [] : [{ name: "Keep accounts out", icon: KEEP_OUT_GLYPH, run: () => gatewayKeptOutPick(k, more) }]),
      // conversations at once (gakiclin1 on X): seldom set, so its badge
      // shows only once it is
      ...(k.browser || k.readOnly ? [] : [{ name: "Sessions at once", icon: SESSIONS_GLYPH, run: () => gatewaySessionsPick(k, more) }]),
      // one setting for a key per person (Firefox on Discord)
      ...(gatewayKeyCanGroup(k) ? [{ name: "Key group", icon: GROUP_GLYPH, run: () => gatewayGroupPick(k, more) }] : []),
      { name: "Rotate key", icon: ROTATE_GLYPH, run: () => askGatewayKey(k, true) },
      // the management API (#6307, ljayic on X), Magpie Memory from
      // other computers (Niapyaya on X) and the kinds of model the key's
      // /v1/models lists (hanzai on Discord), seldom set, so under
      // Advanced; only a key the user made can hold the first two
      // (access's adminOf, memoryOf). The sharing key is the one this
      // computer's own agents are given, whose chat pickers offer every
      // model listed, so it lists chat models alone; its Advanced has
      // Effort, and Magpie Memory off, with why, as that is where it is looked for
      // (Kautism on Discord found it on one key only, and no reason)
      ...(gatewayKeyCanList(k) || k.lan ? [{ name: "Advanced", icon: ADVANCED_GLYPH, run: () => gatewayAdvanced(k, more) }] : []),
      ...gatewayKeyLeft(more.closest(".acc")),
      { name: "Remove", icon: REMOVE_GLYPH, sep: true, run: () => askGatewayKey(k, false) },
    ]);
  };
  return more;
}

const ADVANCED_GLYPH = "M2.5 4.5h6M11.5 4.5h2M2.5 11.5h2M7.5 11.5h6M10 3v3M6 10v3";
// gatewayKeyCanAdmin: a key the management API may be given, as access's
// adminOf holds it: not the sharing key, a read-only or Browser key, nor
// an issued or expiring one
function gatewayKeyCanAdmin(k) {
  return !k.lan && !k.browser && !k.readOnly && !k.issuer && !k.expires;
}
// gatewayAdvanced is a key's seldom-set grants, each its own pick. Magpie
// Memory is shown off, with why, on a key that can't hold it but uses
// models: the sharing key, an issued or expiring one
function gatewayAdvanced(k, anchor) {
  openRowMenu(anchor, [
    ...(!gatewayKeyCanList(k) ? [] : [{ name: "Models listed", icon: LIST_GLYPH, run: () => gatewayKindsPick(k, anchor) }]),
    ...(k.browser || k.readOnly ? [] : [{ name: "Effort", icon: LEVELS_GLYPH, run: () => gatewayLevelsAsk(k) }]),
    ...(k.browser || k.readOnly || !(gatewaySkydiveOn || k.skydiveMinutes) ? [] : [{ name: "Skydive", icon: SKYDIVE_GLYPH, run: () => gatewaySkydivePick(k, anchor) }]),
    ...(gatewayKeyCanAdmin(k) ? [{ name: "Management API", icon: ADVANCED_GLYPH, run: () => gatewayAdminPick(k, anchor) }] : []),
    ...(gatewayKeyCanAdmin(k) ? [{ name: "Library API", icon: LIBRARY_GLYPH, run: () => gatewayLibraryPick(k, anchor) }] : []),
    ...(gatewayKeyCanAdmin(k) ? [{ name: "This computer's usage", icon: USAGE_GLYPH, run: () => gatewayUsagePick(k, anchor) }] : []),
    { name: "Magpie Memory", icon: MEMORY_GLYPH, run: () => gatewayMemoryPick(k, anchor), off: !gatewayKeyCanAdmin(k), why: gatewayMemoryWhyNot(k) },
  ]);
}
// gatewayMemoryWhyNot is why k can't use Magpie Memory from other
// computers, as access's memory-key refuses it, "" when it can
function gatewayMemoryWhyNot(k) {
  if (gatewayKeyCanAdmin(k)) return "";
  return t(k.lan ? "The sharing key is given to agents, so it can't use memory from other computers: add a key for that" : "An issued or expiring key can't use memory from other computers: add a key of your own for that");
}
// gatewayKeyCanList: a key whose /v1/models may list more than chat
// models: one that uses models, not the sharing key (gatewayKindsPick).
// Every key gatewayKeyCanAdmin passes passes it too.
function gatewayKeyCanList(k) {
  return !k.lan && !k.browser && !k.readOnly;
}
const LIST_GLYPH = "M3 4.5h10M3 8h10M3 11.5h6";
// gatewayKindsPick sets which models the key's /v1/models lists: chat
// models alone, as for every client, or its image, video, embedding and
// rerank models too, as for Cherry Studio, for an app that tells them
// apart and can't ask for them with ?kind= (hanzai on Discord). Only
// models the key may use are listed either way.
function gatewayKindsPick(k, anchor) {
  const opts = [
    { v: "", name: "Chat models" },
    { v: "all", name: "Image and video models too" },
  ];
  openProtoMenu(anchor, opts, k.kinds ? "all" : "", async (v) => {
    if (v === (k.kinds ? "all" : "")) return;
    const out = await gatewayKeyAction("kinds-key", { key: k.id, kinds: v === "all" });
    if (out) status(t(v ? "{name} lists image and video models too" : "{name} lists chat models", { name: k.name }), "ok");
  }, "Models listed", "sess-menu");
}
// the efforts a key's requests may use (Yi_timeL on X), the lowest and the
// highest, either open: seldom set, so under Advanced, and its badge
// shows once it is. The menus have the levels between the two ends, and one
// set elsewhere (magpie gateway-key levels) that isn't among KEY_LEVELS.
const LEVELS_GLYPH = "M3.5 13V9.5M8 13V6.5M12.5 13V3";
const KEY_LEVELS = ["low", "medium", "high", "xhigh", "max"];
const LEVELS_RANK = ["minimal", ...KEY_LEVELS, "ultra"];
const levelName = (v) => effortName({ value: v });
function gatewayLevelsSaid(k) {
  const from = k.effortMin, to = k.effortMax;
  if (!from && !to) return "";
  if (!from) return t("Effort: up to {to}", { to: levelName(to) });
  if (!to) return t("Effort: {from} or higher", { from: levelName(from) });
  if (from === to) return t("Effort: {to}", { to: levelName(to) });
  return t("Effort: {from} to {to}", { from: levelName(from), to: levelName(to) });
}
function gatewayLevelsBadge(k) {
  const said = gatewayLevelsSaid(k);
  if (!said) return [];
  const b = el("button", "amodels key-sessions key-levels set", said);
  b.type = "button";
  b.setAttribute("aria-haspopup", "dialog");
  b.onclick = (e) => { e.stopPropagation(); gatewayLevelsAsk(k); };
  return [b];
}
function gatewayLevelsAsk(k) {
  const range = [k.effortMin || "", k.effortMax || ""];
  const ed = el("div", "editor levels-ask");
  const head = el("div", "ehead");
  head.append(el("b", "", t("Effort")));
  const line = el("div", "key-range");
  ["Lowest", "Highest"].forEach((word, i) => {
    const b = el("button", "sess-pick");
    b.type = "button";
    b.setAttribute("aria-label", t(word));
    menuOpener(b);
    const draw = () => {
      b.classList.toggle("set", !!range[i]);
      b.replaceChildren(el("span", "", range[i] ? levelName(range[i]) : t("Any")), svg(CHEV, 11, 1.6));
    };
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeProtoMenu();
      const rank = (v) => LEVELS_RANK.indexOf(v), other = range[1 - i];
      const levels = LEVELS_RANK.filter((v) => (KEY_LEVELS.includes(v) || v === range[i]) && (!other || (i ? rank(v) >= rank(other) : rank(v) <= rank(other))));
      openProtoMenu(b, [{ v: "", name: "Any" }, ...levels.map((v) => ({ v, name: levelName(v), literalName: true }))], range[i], (v) => { range[i] = v; draw(); }, word, "sess-menu");
    };
    draw();
    line.append(el("span", "", t(word)), b);
  });
  const bar = el("div", "bar");
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = (e) => { e.stopPropagation(); closeConfirmAsk(); };
  const go = el("button", "text primary", t("Save"));
  go.onclick = async (e) => {
    e.stopPropagation();
    if (go.disabled) return;
    go.disabled = true;
    const out = await gatewayKeyAction("efforts-key", { key: k.id, effortMin: range[0], effortMax: range[1] });
    go.disabled = false;
    if (!out) return;
    closeConfirmAsk();
    status(t("Effort saved"), "ok");
  };
  bar.append(el("span", "grow"), cancel, go);
  ed.append(head, line, bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  line.querySelector("button").focus({ preventScroll: true });
}
const MEMORY_GLYPH = "M3 3.5h10v9H3zM5.5 6h5M5.5 8h5M5.5 10h3";
// gatewayMemoryPick sets whether the key's agents on other computers may
// read and save Magpie Memory (/mcp/magpie/memory and the hub's
// magpie-memory, Niapyaya on X). This computer's agents always may.
function gatewayMemoryPick(k, anchor) {
  const opts = [
    { v: "", name: "From this computer" },
    { v: "any", name: "From any computer" },
  ];
  openProtoMenu(anchor, opts, k.memory ? "any" : "", async (v) => {
    if (v === (k.memory ? "any" : "")) return;
    const out = await gatewayKeyAction("memory-key", { key: k.id, memory: v === "any" });
    if (out) status(t(v ? "{name} can read and save Magpie Memory from any computer" : "{name} uses Magpie Memory from this computer only", { name: k.name }), "ok");
  }, "Magpie Memory", "sess-menu");
}
// a key whose agents elsewhere read and save Magpie Memory says so in its
// row, always: what it saves goes into every agent's instructions here
function gatewayMemoryTag() {
  const tag = el("span", "amodels key-readonly key-memory set", t("Memory from any computer"));
  tag.title = t("This key's agents on other computers can read and save Magpie Memory, and are given the Library's skills, while magpie is shared");
  return tag;
}
// gatewayAdminPick sets how the key may use the management API
// (/v1/magpie/admin/): not at all, from this computer, or from any
async function gatewayAdminPick(k, anchor) {
  const opts = [
    { v: "", name: "Off" },
    { v: "local", name: "From this computer" },
    { v: "any", name: "From any computer" },
  ];
  openProtoMenu(anchor, opts, k.admin || "", async (v) => {
    if (v === (k.admin || "")) return;
    const out = await gatewayKeyAction("admin-key", { key: k.id, admin: v });
    if (out) status(t(v === "any" ? "{name} can manage magpie from any computer" : v ? "{name} can manage magpie from this computer" : "{name} can't manage magpie", { name: k.name }), "ok");
  }, "Management API", "sess-menu");
}
const LIBRARY_GLYPH = "M3 3h3v10H3zM7 3h3v10H7zM11 4.2l2-.5 2 8.3-2 .5z";
// gatewayLibraryPick sets how the key may write the Library's instructions
// and skills through the management API's /library/ routes, and nothing
// else there (new_niu_ma on X): not at all, from this computer, or from any
function gatewayLibraryPick(k, anchor) {
  const opts = [
    { v: "", name: "Off" },
    { v: "local", name: "From this computer" },
    { v: "any", name: "From any computer" },
  ];
  openProtoMenu(anchor, opts, k.library || "", async (v) => {
    if (v === (k.library || "")) return;
    const out = await gatewayKeyAction("library-key", { key: k.id, library: v });
    if (out) status(t(v === "any" ? "{name} can write the Library's instructions and skills from any computer" : v ? "{name} can write the Library's instructions and skills from this computer" : "{name} can't write the Library", { name: k.name }), "ok");
  }, "Library API", "sess-menu");
}
const USAGE_GLYPH = "M3 13.5V8.5M8 13.5v-11M13 13.5v-8";
// gatewayUsagePick sets whether the key may see every request of this
// computer, whoever made it, as a Remote magpie on another computer shows
// them on its Usage page (#6211)
function gatewayUsagePick(k, anchor) {
  const opts = [
    { v: "", name: "Off" },
    { v: "on", name: "On", note: "Every request here: agent, model, tokens and cost, never its text" },
  ];
  openProtoMenu(anchor, opts, k.usage ? "on" : "", async (v) => {
    if (v === (k.usage ? "on" : "")) return;
    const out = await gatewayKeyAction("usage-key", { key: k.id, usage: v === "on" });
    if (out) status(t(v ? "{name} can see this computer's usage" : "{name} can't see this computer's usage", { name: k.name }), "ok");
  }, "This computer's usage"); // its line wraps, where a sess-menu's is cut
}
// a key that sees everybody's requests says so in its row, always
function gatewayUsageTag() {
  const tag = el("span", "amodels key-readonly key-usage set", t("Sees this computer's usage"));
  tag.title = t("Every request here: agent, model, tokens and cost, never its text");
  return tag;
}
// a key that can write the Library says so in its row, always: what it
// writes goes into every agent's instructions and skills here
function gatewayLibraryTag(k) {
  const tag = el("span", "amodels key-readonly key-library set", t("Writes the Library"));
  tag.title = t(k.library === "any" ? "This key can change the Library's instructions and skills through the management API, from any computer" : "This key can change the Library's instructions and skills through the management API, from this computer");
  return tag;
}
// a key that can manage magpie says so in its row, always
function gatewayAdminTag(k) {
  const tag = el("span", "amodels key-readonly key-admin set", t("Manages magpie"));
  tag.title = t(k.admin === "any" ? "This key can change magpie's providers, keys and routing groups, from any computer" : "This key can change magpie's providers, keys and routing groups, from this computer");
  return tag;
}

const EYE_GLYPH = "M1.5 8S4 3.5 8 3.5 14.5 8 14.5 8 12 12.5 8 12.5 1.5 8 1.5 8zM8 9.9a1.9 1.9 0 1 0 0-3.8 1.9 1.9 0 0 0 0 3.8z";
async function gatewayKeyAccess(k, readOnly) {
  const out = await gatewayKeyAction("access-key", { key: k.id, readOnly });
  if (out) status(t(readOnly ? "{name} is read-only" : "{name} has full access", { name: k.name }), "ok");
}
// a read-only key says so in its row, always: it reads quotas and usage
// and uses no model
function gatewayReadOnlyTag() {
  const tag = el("span", "amodels key-readonly set", t("Read only"));
  tag.title = t("This key only reads quotas and usage. It can't use models or MCP servers, or change anything.");
  return tag;
}

// Magpie Browser's key (the one the extension's zip was given) says so in
// its row: it connects the extension and nothing else
function gatewayBrowserTag() {
  const tag = el("span", "amodels key-readonly key-browser set", t("Browser only"));
  tag.title = t("This key connects the Magpie Browser extension and nothing else. It can't use models, MCP servers or stats.");
  return tag;
}

// gatewayIconAsk: the icon a key's row shows before its name: one of
// magpie's own, or a picture of the user's (chen on Discord). A pick is
// saved at once and closes it.
async function gatewayIconAsk(k) {
  let more = [];
  try { more = (await import("../../providericons.js")).MORE_ICONS; } catch (e) { return statusErr(e); }
  const ed = el("div", "editor alias-ask key-icon");
  const head = el("div", "ehead");
  head.append(icon(k.icon || "generic"), el("b", "", t("Icon")));
  const save = async (v) => { if (await gatewayKeyAction("icon-key", { key: k.id, icon: v })) closeConfirmAsk(); };
  const box = el("div", "icon-pick");
  const find = input("", t("Find an icon…"));
  find.setAttribute("aria-label", t("Find an icon…"));
  const grid = el("div", "icon-grid");
  const bare = (n) => n.replace(/-color$/, "");
  // the agents' own too: a key is often an agent's
  const names = [...new Set([...(state.agents || []).map((a) => a.icon), ...(providers?.presets || []).map((p) => p.icon), ...more])].filter((n) => n && n !== "generic")
    .sort((a, b) => bare(a).localeCompare(bare(b)));
  for (const n of names) {
    const b = el("button", n === k.icon ? "on" : "");
    b.type = "button";
    b.title = bare(n);
    b.setAttribute("aria-label", b.title);
    b.append(icon(n));
    b.onclick = (e) => { e.stopPropagation(); save(n); };
    grid.append(b);
  }
  find.oninput = () => {
    const f = find.value.trim().toLowerCase();
    for (const b of grid.children) b.hidden = !!f && !b.title.toLowerCase().includes(f);
  };
  find.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Escape") closeConfirmAsk(); };
  const file = el("input");
  file.type = "file";
  file.accept = "image/png,image/jpeg,image/gif,image/webp,image/x-icon,image/svg+xml,.ico,.svg";
  file.hidden = true;
  file.onchange = async () => {
    const f = file.files[0];
    if (!f) return;
    try {
      // as base64 in JSON: the app's web view drops a File sent as the body
      const bytes = new Uint8Array(await f.arrayBuffer());
      let bin = "";
      for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
      await save((await api("icons", { data: btoa(bin) })).icon);
    } catch (e) { statusErr(e); }
    file.value = "";
  };
  const bar = el("div", "bar");
  const button = (text, run) => {
    const b = el("button", "text", t(text));
    b.type = "button";
    b.onclick = (e) => { e.stopPropagation(); run(); };
    return b;
  };
  bar.append(button("Choose a picture…", () => file.click()));
  if (k.icon) bar.append(button("Default", () => save("")));
  bar.append(el("span", "grow"), button("Cancel", closeConfirmAsk));
  box.append(find, grid, file);
  ed.append(head, box, bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  find.focus({ preventScroll: true });
}

// gatewayAliasesAsk edits the names a key gives its models: a row each, the
// name typed and the model picked in the model picker. /v1/models lists the
// name in the model's place and a request by it goes to the model.
// The picker offers the models the key may use, and each model picked for
// the key one by one has a row already, its name left to type (hanzai on
// Discord: the key's models were picked a second time here); such a row
// with no name typed is left out.
function gatewayAliasesAsk(k) {
  const ed = el("div", "editor alias-ask");
  const head = el("div", "ehead");
  head.append(el("b", "", t("Model names")));
  const rows = Object.entries(k.aliases || {});
  // the key's own picks, by their ids: no pattern, provider's every model
  // or "No model", and none a name already stands for
  for (const m of k.models || []) {
    if (!m.includes("/") || m.includes("*") || /^re:/i.test(m)) continue;
    if (rows.some((r) => r[1].toLowerCase() === m.toLowerCase())) continue;
    const row = ["", m];
    row.seed = true;
    rows.push(row);
  }
  let models = null;  // the models a row may pick
  const box = el("div", "headers aliases");
  const bar = el("div", "bar");
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = (e) => { e.stopPropagation(); closeConfirmAsk(); };
  const go = el("button", "text primary", t("Save"));
  // a row with a name and no model, or a model and no name, isn't one yet;
  // a row with neither is left out, as is one the key's models started
  // with and no name was typed in
  const half = () => rows.some((r) => !!r[0].trim() !== !!r[1] && !r.seed);
  const check = () => { go.disabled = half(); };
  // the models a row may pick, in the model picker: those this key may
  // use, not its accounts and keys; read once the editor opens
  const loaded = api("caller-keys/models?key=" + encodeURIComponent(k.id)).then((r) => { models = (r.models || []).filter((m) => !m.account && !m.key); }, (err) => status(t(err.message), "err"));
  const pick = (row) => ({ value: row[1], models: models || [], name: row[1] ? "" : t("Pick a model"), onPick: (v) => { row[1] = v; row.seed = false; draw(rows.indexOf(row)); check(); } });
  const draw = (at = -1) => {
    box.replaceChildren();
    rows.forEach((row, i) => {
      const line = el("div", "pair");
      const name = input(row[0], "gpt-4");
      name.spellcheck = false;
      name.setAttribute("aria-label", t("Model names"));
      name.oninput = () => { row[0] = name.value; check(); };
      name.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Escape") closeConfirmAsk(); };
      const b = modelButton("alias-pick" + (row[1] ? " set" : ""), pick(row));
      b.setAttribute("aria-label", t("Pick a model"));
      b.title = row[1];
      b.onclick = async (e) => {
        e.preventDefault();
        e.stopPropagation();
        await loaded;
        if (b.isConnected) openModelPicker(b, e, pick(row));
      };
      const del = el("button", "text danger", "\u00d7");
      del.type = "button";
      del.title = t("Remove");
      del.setAttribute("aria-label", t("Remove"));
      del.onclick = (e) => { e.stopPropagation(); rows.splice(i, 1); draw(); check(); };
      const side = el("div", "side");
      side.append(del);
      line.append(name, b, side);
      box.append(line);
    });
    const add = el("button", "text", t("Add a name"));
    add.type = "button";
    add.onclick = (e) => { e.stopPropagation(); rows.push(["", ""]); draw(); check(); [...box.querySelectorAll(".pair input")].at(-1)?.focus({ preventScroll: true }); };
    const adds = el("div", "hadds");
    adds.append(add);
    box.append(adds);
    if (at >= 0) box.querySelectorAll(".pair")[at]?.querySelector(".alias-pick")?.focus({ preventScroll: true });
  };
  go.onclick = async (e) => {
    e.stopPropagation();
    if (go.disabled) return;
    const aliases = {};
    for (const [n, m] of rows) if (n.trim() && m) aliases[n.trim()] = m;
    go.disabled = true;
    const out = await gatewayKeyAction("aliases-key", { key: k.id, aliases });
    if (!out) { check(); return; }
    closeConfirmAsk();
    status(t("Model names saved"), "ok");
  };
  bar.append(el("span", "grow"), cancel, go);
  ed.append(head, box, bar);
  if (!rows.length) rows.push(["", ""]);
  draw();
  // read: each row's model by its logo and name, the focus where it was
  loaded.then(() => box.querySelectorAll(".alias-pick").forEach((b, i) => rows[i] && b.replaceChildren(...modelButton("", pick(rows[i])).childNodes)));
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  box.querySelector("input")?.focus({ preventScroll: true });
}

function askGatewayKey(k, rotate) {
  const ed = el("div", "editor");
  const head = el("div", "ehead");
  head.append(el("b", "", t(rotate ? "Rotate gateway key?" : "Remove gateway key?")));
  ed.append(head, el("p", "lib-confirm", t(rotate
    ? "Clients using {name} will need the new key. Its name and usage history stay the same."
    : "Clients using {name} will lose access from other computers. Its usage history is kept.", { name: k.name })));
  // a value of one's own in place of the one magpie makes (isaac_bai on
  // Discord: one easy to remember and pass on)
  let own = null;
  if (rotate) {
    own = input("", t("Your own key (optional)"), "password");
    own.setAttribute("aria-label", t("Gateway key value"));
    own.title = t("Leave empty and magpie makes a key. Or enter one your clients already send, from another gateway, so they keep working.");
    own.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") go.click(); else if (e.key === "Escape") closeConfirmAsk(); };
    ed.append(el("label", "", t("Gateway key")), own);
  }
  const bar = el("div", "bar");
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = (e) => { e.stopPropagation(); closeConfirmAsk(); };
  const go = el("button", "text primary", t(rotate ? "Rotate key" : "Remove"));
  go.onclick = async (e) => {
    e.stopPropagation();
    if (go.disabled) return;
    go.disabled = true;
    const mine = !!own?.value.trim();
    const out = await (mine ? gatewayOwnKeyAction("rotate-key", { key: k.id, secret: own.value }) : gatewayKeyAction(rotate ? "rotate-key" : "remove-key", { key: k.id }));
    if (!out) { go.disabled = false; return; }
    closeConfirmAsk();
    if (rotate) status(t(mine ? "Gateway key changed. Clients that send this key reach magpie now." : "Gateway key rotated. Update clients on other computers."), "ok");
  };
  bar.append(el("span", "grow"), cancel, go);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  cancel.focus({ preventScroll: true });
}

// ---- account groups (LeiWang_2000 on X) ----

// gatewayAccountGroupsEditor lists the account groups, named sets of
// accounts of any providers that a key's accounts may name (to use, in
// the models badge's menu; to keep out, in "Keep accounts out"): each
// renamed in place, its accounts picked in the app's menu, removed unless
// a key names it. A change reaches every key naming the group at once.
async function gatewayAccountGroupsEditor() {
  let accounts = [], groups = [];
  try { ({ accounts, groups } = await api("caller-keys/models")); } catch (err) { status(t(err.message), "err"); return; }
  groups ||= [];
  const ed = el("div", "editor acct-groups");
  const head = el("div", "ehead");
  head.append(el("b", "", t("Account groups")));
  const list = el("div", "accts agp-list");
  // one change at a time, in the order made: a rename typed while a pick
  // is still being saved waits for it, and is made to the group as that
  // save left it (body is a function of the groups then)
  let queue = Promise.resolve();
  const send = (action, body) => (queue = queue.then(async () => {
    try {
      const out = await api("account-groups/" + action, typeof body === "function" ? body(groups) : body);
      groups = out.groups || [];
      gatewayAccountGroups = groups;
      draw();
      renderGatewayKeys();
      return true;
    } catch (err) {
      status(t(err.message), "err");
      draw();
      return false;
    }
  }));
  // a group's change, made to it as it is when the change is sent
  const change = (id, patch) => (gs) => ({ ...gs.find((g) => g.id === id), ...patch });
  const draw = () => {
    // a name being typed when a save comes back keeps its words and focus
    const typing = list.contains(document.activeElement) && document.activeElement.classList.contains("agp-name")
      ? { id: document.activeElement.closest(".agp-row").dataset.group, value: document.activeElement.value } : null;
    list.replaceChildren();
    for (const g of groups) {
      const row = el("div", "acc agp-row");
      row.dataset.group = g.id;
      const name = input(g.name, t("Name"));
      name.className = "agp-name";
      name.setAttribute("aria-label", t("Account group name"));
      const rename = () => { const v = name.value.trim(); if (v && v !== g.name) send("save", change(g.id, { name: v })); else name.value = g.name; };
      // a redraw takes the input away: no rename from that
      name.onblur = () => { if (name.isConnected) rename(); };
      name.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") name.blur(); else if (e.key === "Escape") { name.value = g.name; name.blur(); } };
      const pick = el("button", "amodels agp-accounts" + (g.accounts.length ? " set" : ""));
      pick.type = "button";
      pick.textContent = !g.accounts.length ? t("No accounts") : g.accounts.length === 1 ? accountShown(g.accounts[0]) : t("{n} accounts", { n: g.accounts.length });
      pick.title = g.accounts.map(accountShown).join(", ");
      pick.setAttribute("aria-label", t("Accounts in this group"));
      pick.setAttribute("aria-haspopup", "menu");
      pick.setAttribute("aria-expanded", "false");
      pick.onclick = (e) => {
        e.preventDefault();
        e.stopPropagation();
        if (pick.classList.contains("open")) return closeProtoMenu();
        // a Remote magpie's own accounts hold a key, not a group
        const opts = (accounts || []).filter((a) => !a.remote).map((a) => ({ v: a.id, name: a.name, note: a.plan ? a.providerName + " · " + planName(a.plan) : a.providerName, literalName: true }));
        // one signed out since stays, matching nothing, until it is unticked
        for (const v of g.accounts) if (!opts.some((o) => o.v.toLowerCase() === v.toLowerCase())) opts.push({ v, name: v, note: "Not signed in now", literalName: true });
        openProtoMenu(pick, opts, [...g.accounts], (picked) => {
          if (picked.length === g.accounts.length && picked.every((v) => g.accounts.includes(v))) return;
          send("save", change(g.id, { accounts: picked }));
        }, "Accounts in this group", "sess-menu", "right");
      };
      const rm = el("button", "copy agp-remove");
      rm.type = "button";
      rm.title = t("Remove group");
      rm.setAttribute("aria-label", rm.title);
      rm.append(svg(REMOVE_GLYPH, 14, 1.6));
      rm.onclick = (e) => { e.stopPropagation(); send("remove", { id: g.id }); };
      row.append(name, el("span", "grow"), pick, rm);
      list.append(row);
      if (typing?.id === g.id) {
        name.value = typing.value;
        name.focus({ preventScroll: true });
      }
    }
    if (!groups.length) list.append(el("div", "none", t("No account groups yet")));
  };
  draw();
  const add = el("div", "agp-add");
  const fresh = input("", t("New account group name"));
  fresh.setAttribute("aria-label", t("New account group name"));
  const addBtn = el("button", "text", t("Add group"));
  addBtn.type = "button";
  addBtn.onclick = async (e) => {
    e.stopPropagation();
    const v = fresh.value.trim();
    if (!v) return fresh.focus({ preventScroll: true });
    if (await send("save", { name: v, accounts: [] })) fresh.value = "";
  };
  fresh.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") addBtn.click(); else if (e.key === "Escape") closeConfirmAsk(); };
  add.append(fresh, addBtn);
  const bar = el("div", "bar");
  const done = el("button", "text primary", t("Done"));
  done.type = "button";
  done.onclick = (e) => { e.stopPropagation(); closeConfirmAsk(); };
  bar.append(el("span", "grow"), done);
  ed.append(head, list, add, bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  (groups.length ? done : fresh).focus({ preventScroll: true });
}

// ---- the models a gateway key may use (#882), and the accounts (#905) ----

// accountShown is a stored account entry ("<provider>/<id>", #905) as the
// badge says it: by who is signed in, the id itself when no provider has it.
// A group the list names, "@<id>", is said by its name.
const accountShown = (a) => a.startsWith("@") ? groupShown(a) : gatewayAccountNames[a] || a;
const groupShown = (a) => gatewayAccountGroups.find((g) => "@" + g.id === a)?.name || a;
// groupOptions are the account groups as a menu's options: "@<id>" to use
// one's accounts, or "!@<id>" (out) to keep them out
const groupOptions = (groups, out) => (groups || []).map((g) => ({ v: (out ? "!@" : "@") + g.id, name: g.name, literalName: true,
  note: t("Account group") + " · " + (g.accounts.length === 1 ? accountShown(g.accounts[0]) : t("{n} accounts", { n: g.accounts.length })) }));

// the key whose models menu waits on its list: the badge drawn last opens
// it, so a redraw of the keys while it loads (a rename's reply, the
// providers' poll) doesn't drop the click
let keyModelsLoading = null;

// foldMenu folds the open menu's models unticked in their provider's
// editor (o.folded, the provider) behind that provider's Show all row
// (o.unfolds): a click shows them in place, the focus on the first, and a
// search finds them, the Show all rows gone while it searches (ati121 on
// GitHub, #10932). openProtoMenu draws a .pm-item per option, in order,
// and its own search shows what matches first.
function foldMenu(opts) {
  const box = document.querySelector(".proto-menu"), q = box?.querySelector(".sc-q");
  if (!box || !opts.some((o) => o.folded)) return;
  const items = [...box.querySelectorAll(".pm-item")], opened = new Set();
  const show = () => items.forEach((b, i) => {
    const o = opts[i], s = q?.value.trim();
    if (o.unfolds) b.hidden = !!s || opened.has(o.unfolds);
    else if (o.folded && !s) b.hidden = !opened.has(o.folded);
  });
  items.forEach((b, i) => {
    const o = opts[i];
    if (!o.unfolds) return;
    b.setAttribute("role", "menuitem");
    b.setAttribute("aria-expanded", "false");
    b.addEventListener("click", () => {
      b.setAttribute("aria-expanded", "true");
      opened.add(o.unfolds);
      show();
      items.find((m, j) => opts[j].folded === o.unfolds)?.focus({ preventScroll: true });
    });
  });
  q?.addEventListener("input", show);
  show();
}

// gatewayModelsBadge picks the models and the accounts a key may use, in
// the app's menu: "All models" on hover when it may use any, else which
// it may, always shown. A pick is sent when the menu closes.
function gatewayModelsBadge(k) {
  const ms = k.models || [];
  // the accounts kept out are gatewayKeptOutPick's, sent back as they are
  const keptOut = (k.accounts || []).filter(isKeptOut);
  const as = (k.accounts || []).filter((a) => !isKeptOut(a));
  const b = el("button", "amodels key-models" + (ms.length || as.length ? " set" : ""));
  b.type = "button";
  // a key held to no model (access.NoModels, "-") is for MCP servers
  // only (ifitscolorful on X)
  const none = ms[0] === "-";
  b.textContent = none ? t("No model") : !ms.length && !as.length ? t("All models")
    : ms.length ? (ms.length === 1 && !as.length ? ms[0] : t("{n} models", { n: ms.length }))
      : (as.length === 1 ? accountShown(as[0]) : t("{n} accounts", { n: as.length }));
  // an account picked and no model holds the key to the accounts'
  // providers' models (access.HeldModels, Linka on Discord): it is not
  // let off to every other provider's
  b.title = none ? t("This key may use no model, only MCP servers") : (ms.length ? t("Only these models: {list}", { list: ms.join(", ") }) : t("Pick the models this key may use"))
    + (as.length ? "\n" + t("Only these accounts: {list}", { list: as.map(accountShown).join(", ") })
      + "\n" + (ms.length ? t("A provider with no account picked is used on every account; to keep the key off it, pick only other providers' models")
        : t("No model is picked, so this key may use only the picked accounts' providers' models")) : "");
  b.setAttribute("aria-label", t("Models this key may use"));
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-expanded", "false");
  const open = (models, accounts, groups, bare) => {
    if (!b.isConnected) return;
    const opts = [{ v: "", name: "All models", note: "Any model and any account, now and later" }, { v: "-", name: "No model", note: "MCP servers only" }];
    const seen = new Set();
    // the accounts and keys the key may be held to (#905), each right
    // after its provider's models, not one block at the end: an account
    // by who is signed in, a key by its fingerprint
    const accountsSet = new Set();
    const ofProvider = new Map();
    // the list holds the key only to the accounts of the providers it
    // names (#905): a provider none of whose accounts is picked is used on
    // every one, and its unticked accounts say so (#2077: unticking all of
    // Codex's left Codex's models served)
    // (a Remote magpie's own account, "<remote>/<provider>/<id>", names
    // "<remote>/<provider>")
    const named = new Set(as.flatMap((v) => v.startsWith("@") ? (groups || []).find((g) => "@" + g.id === v)?.accounts || [] : [v]).map((v) => v.slice(0, v.lastIndexOf("/")).toLowerCase()));
    // a provider the key's models leave out is used on none of its
    // accounts: with no model picked, every provider no account is
    // picked of (access.HeldModels)
    const modelsReach = (pid) => ms.some((m) => {
      const l = m.toLowerCase(), head = l.split("/")[0];
      return l.startsWith(pid + "/") || head.includes("*") || pid.startsWith(head + "/") && l === head + "/*";
    });
    for (const a of accounts || []) {
      accountsSet.add(a.id);
      const pid = String(a.provider).toLowerCase();
      const note = as.length && !named.has(pid)
        ? (ms.length && modelsReach(pid)
          ? t("Used: no {provider} account is picked", { provider: a.providerName })
          : t("Not used: no {provider} model or account is picked", { provider: a.providerName }))
        : a.plan ? a.providerName + " · " + planName(a.plan) : a.providerName;
      const o = { v: a.id, name: a.name, note, literalName: true };
      // a Remote magpie's own accounts after that remote's models
      const under = a.remote || a.provider;
      ofProvider.set(under, [...(ofProvider.get(under) || []), o]);
    }
    let listed = "";  // the provider whose models the list is in
    // a model unticked in its provider's editor folds away behind a Show
    // all row after the provider's models, unless the key has it
    // (ati121 on GitHub, #10932); a search finds it all the same
    let folded = 0;
    const endBlock = () => {
      if (folded) opts.push({ v: "\x00", unfolds: listed, name: "Show all", note: t(folded === 1 ? "{n} model" : "{n} models", { n: folded }) });
      folded = 0;
      for (const o of ofProvider.get(listed) || []) opts.push(o);
      ofProvider.delete(listed);
      listed = "";
    };
    for (const m of models || []) {
      // a routing group the key names is its with every member in it
      // (Magic_zero on Discord); the groups come first
      if (m.group) {
        endBlock();
        if (!seen.has("group")) {
          seen.add("group");
          opts.push({ v: "group/*", name: "Every routing group", note: "group/*" });
        }
        opts.push({ v: m.id, name: m.name, note: m.id, literalName: true });
        continue;
      }
      if (m.provider !== listed) {
        endBlock();
        listed = m.provider;
      }
      if (!seen.has(m.provider)) {
        seen.add(m.provider);
        opts.push({ v: m.provider + "/*", find: m.provider + "/*", name: t("Every {provider} model", { provider: m.providerName }), note: m.provider + "/*", literalName: true });
      }
      // a decision model (Jev, Clef…) no agent lists: a routing group
      // asks it whatever the key may use, and the key may ask it itself
      // (/v1/systemone, another magpie's list) only when it is picked
      // (Kautism on Discord)
      const fold = m.unticked && !ms.some((v) => v.toLowerCase() === m.id.toLowerCase());
      if (fold) folded++;
      opts.push({ v: m.id, find: m.id, name: m.name, note: m.decides ? m.id + " · " + t("Decision model: a routing group asks it whatever this key may use; pick it so the key may ask it itself") : m.id, literalName: true, folded: fold ? m.provider : undefined });
    }
    endBlock();
    // a provider serving no model now can still be allowed whole, for the
    // models it serves later, its accounts after it
    for (const m of bare || []) {
      if (seen.has(m.provider)) continue;
      seen.add(m.provider);
      opts.push({ v: m.provider + "/*", find: m.provider + "/*", name: t("Every {provider} model", { provider: m.providerName }), note: m.provider + "/*", literalName: true });
      for (const o of ofProvider.get(m.provider) || []) opts.push(o);
      ofProvider.delete(m.provider);
    }
    // a provider with accounts and no model in the list (one kept
    // unlisted, or serving none now) keeps its accounts after the models
    for (const os of ofProvider.values()) opts.push(...os);
    // the account groups, each its accounts as they are now (LeiWang_2000
    // on X): after every account
    for (const o of groupOptions(groups)) accountsSet.add(o.v), opts.push(o);
    // what the CLI kept that the list hasn't, a pattern, a model gone or
    // an account signed out: behind every live entry, a model gone
    // before an account signed out
    for (const v of ms) if (!opts.some((o) => o.v === v)) opts.push({ v, name: v, note: /^re:/i.test(v) ? "Pattern: models whose name it matches" : "Not served now", literalName: true });
    for (const v of as) if (!accountsSet.has(v)) { accountsSet.add(v); opts.push({ v, name: v, note: v.startsWith("@") ? "Account group removed" : "Not signed in now", literalName: true }); }
    openProtoMenu(b, opts, [...ms, ...as], (picked) => {
      // one action at a time: gatewayKeyAction is busy while one is sent.
      // The accounts are sent only when they changed: a model picked says
      // nothing of the key's accounts.
      (async () => {
        let pickedModels = picked.filter((v) => !accountsSet.has(v));
        const pickedAccounts = picked.filter((v) => accountsSet.has(v));
        // "No model" just ticked is none; left ticked beside a model
        // ticked since, the model (as gatewayMCPPick's "No MCP server")
        if (pickedModels.includes("-")) pickedModels = !none ? ["-"] : pickedModels.length > 1 ? pickedModels.filter((v) => v !== "-") : pickedModels;
        const out = await gatewayKeyAction("models-key", { key: k.id, models: pickedModels });
        if (out) {
          status(t(pickedModels[0] === "-" ? "{name} may use no model, only MCP servers" : pickedModels.length ? "{name} may use only the models picked"
            : pickedAccounts.length ? "{name} may use only the picked accounts' models" : "{name} may use every model", { name: k.name }), "ok");
        }
        if (pickedAccounts.length !== as.length || pickedAccounts.some((v) => !as.includes(v))) {
          // an account picked is kept out no longer
          const out = keptOut.filter((v) => !pickedAccounts.some((a) => a.toLowerCase() === keptIn(v).toLowerCase()));
          await gatewayKeyAction("accounts-key", { key: k.id, accounts: [...pickedAccounts, ...out] });
        }
      })();
    }, "Models this key may use", "sess-menu", "right", false, "Search models, or type re: and a pattern");
    foldMenu(opts);
    // "re:^gpt-" and Enter adds the pattern (a regular expression the
    // gateway checks every model id against); the server refuses a bad one
    const q = document.querySelector(".proto-menu .sc-q");
    if (q) q.addEventListener("keydown", (e) => {
      const v = q.value.trim();
      if (e.key !== "Enter" || !/^re:./i.test(v)) return;
      e.preventDefault(); e.stopPropagation();
      closeProtoMenu();
      if (!ms.includes(v)) gatewayKeyAction("models-key", { key: k.id, models: [...ms, v] });
    }, true);
  };
  b.onclick = async (e) => {
    e.preventDefault();
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    // clicked again while its list is on the way: the first answer opens it
    const loading = keyModelsLoading?.id === k.id ? keyModelsLoading : (keyModelsLoading = { id: k.id, open });
    let models = [], accounts = [], groups = [], bare = [];
    try { ({ models, accounts, groups, providers: bare } = await api("caller-keys/models")); } catch (err) {
      if (keyModelsLoading === loading) keyModelsLoading = null;
      status(t(err.message), "err");
      return;
    }
    if (keyModelsLoading !== loading) return;
    keyModelsLoading = null;
    loading.open(models, accounts, groups, bare);
  };
  if (keyModelsLoading?.id === k.id) keyModelsLoading.open = open;
  return b;
}

// ---- the accounts a gateway key keeps out (LeiWang_2000 on X) ----

// isKeptOut: an account entry "<provider>/!<id>" keeps that account out
// (access.ExcludeMark): the key uses every other, those signed in later too
// (and "<remote>/<provider>/!<id>", one of a Remote magpie's own)
const isKeptOut = (a) => /^[^/]+(\/[^/!][^/]*)?\/!./.test(a) || a.startsWith("!@");
// keptIn is the account a kept-out entry names, "<provider>/<id>"
const keptIn = (a) => a.startsWith("!@") ? a.slice(1) : a.replace("/!", "/");

// gatewayKeptOutPick picks the accounts a key keeps out, in the app's
// menu, from the row's menu and from the key's badge once it keeps some
// out. An account picked to use (gatewayModelsBadge) and kept out here is
// kept out: it is taken off the picked ones.
async function gatewayKeptOutPick(k, anchor) {
  const as = k.accounts || [];
  const out = as.filter(isKeptOut);
  let accounts = [], groups = [];
  try { ({ accounts, groups } = await api("caller-keys/models")); } catch (err) { status(t(err.message), "err"); return; }
  if (!anchor.isConnected) return;
  const opts = [{ v: "", name: "No account kept out", note: "" }];
  for (const a of accounts || []) {
    const slash = a.id.lastIndexOf("/");
    opts.push({ v: a.id.slice(0, slash) + "/!" + a.id.slice(slash + 1), name: a.name, note: a.plan ? a.providerName + " · " + planName(a.plan) : a.providerName, literalName: true });
  }
  // a group kept out, each of its accounts as they are now (LeiWang_2000 on X)
  opts.push(...groupOptions(groups, true));
  // one kept out and signed out since stays kept out, as the CLI kept it
  for (const v of out) if (!opts.some((o) => o.v === v)) opts.push({ v, name: keptIn(v), note: v.startsWith("!@") ? "Account group removed" : "Not signed in now", literalName: true });
  openProtoMenu(anchor, opts, [...out], (picked) => {
    if (picked.length === out.length && picked.every((v) => out.includes(v))) return;
    const used = as.filter((a) => !isKeptOut(a) && !picked.some((v) => keptIn(v).toLowerCase() === a.toLowerCase()));
    (async () => {
      const done = await gatewayKeyAction("accounts-key", { key: k.id, accounts: [...used, ...picked] });
      if (done) status(t(picked.length ? "{name} may use every account but those kept out" : "{name} keeps no account out", { name: k.name }), "ok");
    })();
  }, "Accounts this key keeps out", "sess-menu", "right");
}

// gatewayKeptOutBadge says which accounts a key keeps out; a key that
// keeps none out has none (the row's menu sets it)
function gatewayKeptOutBadge(k) {
  const out = (k.accounts || []).filter(isKeptOut);
  if (!out.length) return [];
  const b = el("button", "amodels key-out set");
  b.type = "button";
  b.textContent = out.length === 1 ? t("Not {name}", { name: accountShown(keptIn(out[0])) }) : t("{n} accounts kept out", { n: out.length });
  b.title = t("Every account but: {list}", { list: out.map((v) => accountShown(keptIn(v))).join(", ") });
  b.setAttribute("aria-label", t("Accounts this key keeps out"));
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-expanded", "false");
  b.onclick = (e) => {
    e.preventDefault();
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    gatewayKeptOutPick(k, b);
  };
  return [b];
}

// gatewayMCPPick picks the MCP servers and tools a key may use (wakaka
// on Discord), as gatewayModelsBadge picks its models: a server whole, or
// some of its tools, or none. It opens from the row's menu, and from the
// key's MCP badge once it holds some.
async function gatewayMCPPick(k, anchor) {
  const ms = k.mcp || [];
  let list = [];
  try { ({ servers: list } = await api("caller-keys/mcp")); } catch (err) { status(t(err.message), "err"); return; }
  if (!anchor.isConnected) return;
  const opts = [{ v: "", name: "All MCP servers", note: "" }, { v: "-", name: "No MCP server", note: "" }];
  for (const sv of list || []) {
    opts.push({ v: sv.name, name: sv.title || sv.name, note: sv.title && sv.title !== sv.name ? sv.name : "", literalName: true });
    for (const tool of sv.tools || []) opts.push({ v: sv.name + "/" + tool, name: tool, note: sv.name + "/" + tool, literalName: true });
  }
  // what the CLI kept that the list hasn't: a server gone, or a tool it
  // no longer lists
  for (const v of ms) if (!opts.some((o) => o.v === v)) opts.push({ v, name: v, note: /^re:/i.test(v) ? "Pattern: models whose name it matches" : "Not served now", literalName: true });
  openProtoMenu(anchor, opts, [...ms], (picked) => {
    // "No MCP server" just ticked is none; left ticked beside a server
    // ticked since, the server
    const mcp = picked.includes("-") && !ms.includes("-") ? ["-"] : picked.length > 1 ? picked.filter((v) => v !== "-") : picked;
    (async () => {
      const out = await gatewayKeyAction("mcp-key", { key: k.id, mcp });
      if (out) status(t(!mcp.length ? "{name} may use every MCP server" : mcp[0] === "-" ? "{name} may use no MCP server" : "{name} may use only the MCP servers and tools picked", { name: k.name }), "ok");
    })();
  }, "MCP servers this key may use", "sess-menu", "right");
}

// gatewayMCPBadge says which MCP servers a key held to some may use; a
// key that may use any has none (the row's menu sets it)
function gatewayMCPBadge(k) {
  const ms = k.mcp || [];
  if (!ms.length) return [];
  const b = el("button", "amodels key-mcp set");
  b.type = "button";
  const servers = new Set(ms.map((v) => v.split("/")[0]));
  b.textContent = ms[0] === "-" ? t("No MCP server") : ms.length === 1 ? ms[0] : t("{n} MCP servers", { n: servers.size });
  b.title = ms[0] === "-" ? t("No MCP server") : t("Only these MCP servers and tools: {list}", { list: ms.join(", ") });
  b.setAttribute("aria-label", t("MCP servers this key may use"));
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-expanded", "false");
  b.onclick = (e) => {
    e.preventDefault();
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    gatewayMCPPick(k, b);
  };
  return [b];
}

// ---- the quotas a gateway key is told (#2216) ----

// gatewayQuotasBadge turns on or off a key's being told the quotas of what
// it may use: a key held to a budget, models or accounts is told none of
// this magpie's quotas (#1981) unless it is on, and then only the cards of
// the providers whose every model it may use, of the accounts it may use.
// "Quotas" on hover when off, "Quotas shown" always when on.
function gatewayQuotasBadge(k) {
  const b = el("button", "amodels key-quotas" + (k.quotas ? " set" : ""));
  b.type = "button";
  b.textContent = t(k.quotas ? "Quotas shown" : "Quotas");
  b.title = t(k.quotas
    ? "This key is told the quotas of the providers whose every model it may use, and of the accounts it may use, account names included. Click to stop."
    : "A key held to a budget, models or accounts is told no quotas. Click to tell it the quotas of the providers whose every model it may use, and of the accounts it may use, account names included.");
  b.setAttribute("aria-label", t("Show this key its quotas"));
  b.setAttribute("aria-pressed", k.quotas ? "true" : "false");
  b.onclick = async (e) => {
    e.preventDefault();
    const out = await gatewayKeyAction("quotas-key", { key: k.id, quotas: !k.quotas });
    if (out) status(t(k.quotas ? "{name} is told no quotas" : "{name} is told the quotas of what it may use", { name: k.name }), "ok");
  };
  return b;
}

// a key's requests at once (young02036 on Discord), as an account's are
// set on the Providers page: the app's menu, no limit, a number, or the
// user's own; more wait in a queue and go in order
const KEY_CONC = [1, 2, 3, 5, 10];
function gatewayConcurrencyBadge(k) {
  const own = k.maxConcurrency || 0, none = !!(own && k.noQueue);
  const b = el("button", "amodels key-conc" + (own ? " set" : ""));
  b.type = "button";
  b.textContent = own ? t("{n} at once", { n: own }) : t("No limit at once");
  b.title = none ? t("At most {n} requests of this key at once; one more is turned away at once", { n: own })
    : own ? t("At most {n} requests of this key at once; more wait in a queue and go in order", { n: own }) : t("No limit on this key's requests at once");
  b.setAttribute("aria-label", t("Requests at once"));
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-expanded", "false");
  const set = async (v) => {
    const out = await gatewayKeyAction("concurrency-key", { key: k.id, maxConcurrency: v });
    if (out) status(v ? t("{who}: at most {n} requests at once", { who: k.name, n: v }) : t("{who}: no limit on requests at once", { who: k.name }), "ok");
  };
  const queueNone = async (on) => {
    const out = await gatewayKeyAction("concurrency-key", { key: k.id, maxConcurrency: own, noQueue: on });
    if (out) status(on ? t("{who}: one more past the limit is turned away at once", { who: k.name }) : t("{who}: more past the limit wait in a queue", { who: k.name }), "ok");
  };
  // Other…: a number of the user's own, in the badge's place
  const other = () => {
    const i = input(own ? String(own) : "", "1–1000", "text");
    i.className = "rename-in alane-in";
    i.inputMode = "numeric";
    i.setAttribute("aria-label", t("Requests at once"));
    let done = false;
    const finish = (save) => {
      if (done) return;
      done = true;
      const s = i.value.trim();
      const v = /^\d+$/.test(s) && +s <= 1000 ? +s : null;
      if (save && s && v == null) { status(t("Requests at once: a whole number from 0 to 1000"), "err"); return renderGatewayKeys(); }
      if (save && s && v !== own) set(v);
      else renderGatewayKeys();
    };
    i.onkeydown = boxKeys(finish);
    i.onblur = () => finish(true);
    b.replaceWith(i);
    i.focus({ preventScroll: true });
  };
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    const nums = !own || KEY_CONC.includes(own) ? KEY_CONC : [...KEY_CONC, own].sort((x, y) => x - y);
    const opts = [{ v: 0, name: "No limit", note: "Any number at once" }, ...nums.map((n) => ({ v: n, name: String(n), note: "", literalName: true })),
      { v: -1, name: "Other…", note: "A number of your own, up to 1000" }];
    // beside the number, once there is one: none waits past it
    // (hxy920830 on X: an agent's limit without the queue)
    if (own) opts.push({ v: -2, name: "No queue", note: "One more is turned away at once", ticked: none });
    openProtoMenu(b, opts, own, (v) => {
      if (v === -1) return other();
      if (v === -2) return queueNone(!none);
      if (v !== own) set(v);
    }, "Requests at once", "sess-menu");
  };
  return b;
}

// a key's conversations at once (gakiclin1 on X): one of a conversation
// active on the key goes on, one more past them is turned away until one
// has been idle 30 minutes. Its badge shows once it is set, and is the
// pick then; the row's menu sets it before
const SESSIONS_GLYPH = "M2.5 3.5h7v5h-4l-2 2v-2h-1zM11.5 6.5h2v5h-1v2l-2-2h-3.5v-1";
let gatewaySessionsTyping = null;
function gatewaySessionsBadge(k) {
  const own = k.maxSessions || 0;
  if (gatewaySessionsTyping === k.id) {
    // Other…: a number of the user's own, where the badge goes
    const i = input(own ? String(own) : "", "1–1000", "text");
    i.className = "rename-in alane-in key-sessions-in";
    i.inputMode = "numeric";
    i.setAttribute("aria-label", t("Sessions at once"));
    let done = false;
    const finish = (save) => {
      if (done) return;
      done = true;
      gatewaySessionsTyping = null;
      const s = i.value.trim();
      const v = /^\d+$/.test(s) && +s <= 1000 ? +s : null;
      if (save && s && v == null) { status(t("Sessions at once: a whole number from 0 to 1000"), "err"); return renderGatewayKeys(); }
      if (save && s && v !== own) gatewaySessionsSet(k, v);
      else renderGatewayKeys();
    };
    i.onkeydown = boxKeys(finish);
    i.onblur = () => finish(true);
    requestAnimationFrame(() => i.isConnected && i.focus({ preventScroll: true }));
    return [i];
  }
  if (!own) return [];
  const b = el("button", "amodels key-sessions set");
  b.type = "button";
  b.textContent = t("{n} sessions at once", { n: own });
  b.title = t("At most {n} conversations of this key at once; a new one past them is turned away until one has been idle 30 minutes", { n: own });
  b.setAttribute("aria-label", t("Sessions at once"));
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-expanded", "false");
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    gatewaySessionsPick(k, b);
  };
  return [b];
}
async function gatewaySessionsSet(k, v) {
  const out = await gatewayKeyAction("sessions-key", { key: k.id, maxSessions: v });
  if (out) status(v ? t("{who}: at most {n} sessions at once", { who: k.name, n: v }) : t("{who}: no limit on sessions at once", { who: k.name }), "ok");
}
function gatewaySessionsPick(k, anchor) {
  const own = k.maxSessions || 0;
  const nums = !own || KEY_CONC.includes(own) ? KEY_CONC : [...KEY_CONC, own].sort((x, y) => x - y);
  const opts = [{ v: 0, name: "No limit", note: "" }, ...nums.map((n) => ({ v: n, name: String(n), note: "", literalName: true })),
    { v: -1, name: "Other…", note: "A number of your own, up to 1000" }];
  openProtoMenu(anchor, opts, own, (v) => {
    if (v === -1) {
      gatewaySessionsTyping = k.id;
      return renderGatewayKeys();
    }
    if (v !== own) gatewaySessionsSet(k, v);
  }, "Sessions at once", "sess-menu");
}

// a key's minutes of Skydive a day, which its sessions share and are ended
// by: ChatGPT doesn't say what one spends, so a key with a limit of tokens
// or cost has no Skydive until it is given some. Seldom set, so under
// Advanced, and its badge shows once it is
const SKYDIVE_GLYPH = "M8 13.5V9M2.5 7.5a5.5 5.5 0 0 1 11 0zM2.5 7.5 8 13.5l5.5-6";
const SKYDIVE_MINUTES = [15, 30, 60, 120, 240];
let gatewaySkydiveOn = false, gatewaySkydiveTyping = null;
function gatewaySkydiveBadge(k) {
  const own = k.skydiveMinutes || 0;
  if (gatewaySkydiveTyping === k.id) {
    // Other…: a number of the user's own, where the badge goes
    const i = input(own ? String(own) : "", "1–1440", "text");
    i.className = "rename-in alane-in key-sessions-in";
    i.inputMode = "numeric";
    i.setAttribute("aria-label", t("Skydive minutes a day"));
    let done = false;
    const finish = (save) => {
      if (done) return;
      done = true;
      gatewaySkydiveTyping = null;
      const s = i.value.trim();
      const v = /^\d+$/.test(s) && +s <= 1440 ? +s : null;
      if (save && s && v == null) { status(t("Skydive a day: a whole number of minutes from 0 to 1440"), "err"); return renderGatewayKeys(); }
      if (save && s && v !== own) gatewaySkydiveSet(k, v);
      else renderGatewayKeys();
    };
    i.onkeydown = boxKeys(finish);
    i.onblur = () => finish(true);
    requestAnimationFrame(() => i.isConnected && i.focus({ preventScroll: true }));
    return [i];
  }
  if (!own) return [];
  const b = el("button", "amodels key-sessions key-skydive set");
  b.type = "button";
  b.textContent = t("Skydive {n} min a day", { n: own });
  b.title = k.skydiveUsed == null ? "" : t("{n} min used today", { n: Math.floor(k.skydiveUsed / 60) });
  b.setAttribute("aria-label", t("Skydive minutes a day"));
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-expanded", "false");
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    gatewaySkydivePick(k, b);
  };
  return [b];
}
async function gatewaySkydiveSet(k, v) {
  const out = await gatewayKeyAction("skydive-key", { key: k.id, skydiveMinutes: v });
  if (out) status(v ? t("{who}: {n} min of Skydive a day", { who: k.name, n: v }) : gatewaySkydiveNone(k) ? t("{who}: no Skydive", { who: k.name }) : t("{who}: no limit on Skydive", { who: k.name }), "ok");
}
// gatewaySkydiveNone: no minutes is no Skydive at all, not no limit
function gatewaySkydiveNone(k) {
  return !!(k.limit || k.moreLimits?.length);
}
function gatewaySkydivePick(k, anchor) {
  const own = k.skydiveMinutes || 0;
  const nums = !own || SKYDIVE_MINUTES.includes(own) ? SKYDIVE_MINUTES : [...SKYDIVE_MINUTES, own].sort((x, y) => x - y);
  const opts = [gatewaySkydiveNone(k) ? { v: 0, name: "No Skydive", note: "This key's limit can't count what Skydive uses" } : { v: 0, name: "No limit", note: "" },
    ...nums.map((n) => ({ v: n, name: t("{n} min", { n }), note: "", literalName: true })),
    { v: -1, name: "Other…", note: "Up to 1440 minutes" }];
  openProtoMenu(anchor, opts, own, (v) => {
    if (v === -1) {
      gatewaySkydiveTyping = k.id;
      return renderGatewayKeys();
    }
    if (v !== own) gatewaySkydiveSet(k, v);
  }, "Skydive minutes a day", "sess-menu");
}

// A key's group (Firefox on Discord: a key for each person, set up once):
// the keys of a group share what they may use and how, and each counts
// its own usage, as access.shareGroup keeps them. Seldom set, so the
// row's menu sets it and its badge, the group's name, shows once it is.
// A new group's name is typed in place of the badge. The sharing key, a
// read-only or Browser key and an issued one can't be in a group
// (access's groupRefusal).
const GROUP_GLYPH = "M2 4.5a1 1 0 0 1 1-1h3l1.5 1.5H13a1 1 0 0 1 1 1V12a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1z";
let gatewayGroupTyping = null, gatewayGroupDraft = "";
function gatewayKeyCanGroup(k) {
  return !k.lan && !k.browser && !k.readOnly && !k.issuer && !k.expires;
}
function gatewayKeyGroups() {
  return [...new Set((gatewayKeys || []).map((k) => k.group).filter(Boolean))].sort((a, b) => a.localeCompare(b));
}
function gatewayGroupBadge(k) {
  if (gatewayGroupTyping === k.id) {
    const i = input("", t("Group name"), "text");
    i.className = "rename-in alane-in key-group-in";
    i.maxLength = 60;
    i.setAttribute("aria-label", t("Group name"));
    let done = false;
    const finish = (save) => {
      if (done) return;
      done = true;
      gatewayGroupTyping = null;
      const g = i.value.trim();
      if (save && g && g !== (k.group || "")) gatewayGroupSet(k, g);
      else renderGatewayKeys();
    };
    i.onkeydown = boxKeys(finish);
    i.onblur = () => finish(true);
    requestAnimationFrame(() => i.isConnected && i.focus({ preventScroll: true }));
    return [i];
  }
  if (!k.group) return [];
  const b = el("button", "amodels key-group set own-name");
  b.type = "button";
  b.textContent = k.group;
  b.title = t("Shares its models, accounts, MCP servers, limits and request settings with the other keys of this group; each key counts its own usage");
  b.setAttribute("aria-label", t("Key group"));
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-expanded", "false");
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    gatewayGroupPick(k, b);
  };
  return [b];
}
async function gatewayGroupSet(k, g) {
  const out = await gatewayKeyAction("group-key", { key: k.id, group: g });
  if (out) status(g ? t("{who}: in group {group}", { who: k.name, group: g }) : t("{who}: in no group", { who: k.name }), "ok");
}
function gatewayGroupPick(k, anchor) {
  const own = k.group || "";
  const opts = [{ v: "", name: "No group", note: "" },
    ...gatewayKeyGroups().map((g) => ({ v: g, name: g, note: "", literalName: true })),
    { v: -1, name: "New group…", note: "" }];
  openProtoMenu(anchor, opts, own, (v) => {
    if (v === -1) {
      gatewayGroupTyping = k.id;
      return renderGatewayKeys();
    }
    if (v !== own) gatewayGroupSet(k, v);
  }, "Key group", "sess-menu");
}
// gatewayGroupDraftPick: the group a new key is made in, offered once
// there is a group; the key takes the group's settings
function gatewayGroupDraftPick() {
  const groups = gatewayKeyGroups();
  if (!groups.length) return [];
  if (!groups.includes(gatewayGroupDraft)) gatewayGroupDraft = "";
  const b = el("button", "amodels key-group-draft" + (gatewayGroupDraft ? " set own-name" : ""));
  b.type = "button";
  b.textContent = gatewayGroupDraft || t("No group");
  b.setAttribute("aria-label", t("Key group"));
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-expanded", "false");
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, [{ v: "", name: "No group", note: "" }, ...groups.map((g) => ({ v: g, name: g, note: "", literalName: true }))], gatewayGroupDraft, (v) => {
      gatewayGroupDraft = v;
      b.textContent = v || t("No group");
      b.classList.toggle("set", !!v);
      b.classList.toggle("own-name", !!v);
    }, "Key group", "sess-menu");
  };
  return [b];
}

// the service tier a key's requests go at (JackyFill on X): as they ask, or
// standard, Fast or Ultrafast whatever they ask; a provider with no service
// tiers is sent none
const KEY_TIERS = [
  { v: "", name: "As the request asks", note: "" },
  { v: "default", name: "Standard", note: "" },
  { v: "priority", name: "Fast", note: "priority" },
  { v: "ultrafast", name: "Ultrafast", note: "ultrafast" },
];
function gatewayTierBadge(k) {
  const own = k.serviceTier || "";
  const cur = KEY_TIERS.find((o) => o.v === own) || KEY_TIERS[0];
  const b = el("button", "amodels key-tier" + (own ? " set" : ""));
  b.type = "button";
  b.textContent = t(own ? cur.name : "Service tier");
  b.title = t(own ? "This key's requests go at this service tier, whatever they ask" : "This key's requests keep the service tier they ask for");
  b.setAttribute("aria-label", t("Service tier"));
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-expanded", "false");
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, KEY_TIERS, cur.v, async (v) => {
      if (v === cur.v) return;
      const out = await gatewayKeyAction("tier-key", { key: k.id, serviceTier: v });
      if (out) status(t("{who}: service tier {tier}", { who: k.name, tier: t(KEY_TIERS.find((o) => o.v === v).name) }), "ok");
    }, "Service tier", "sess-menu");
  };
  return b;
}

// how a routing group the key asks for routes its requests (justforlxz on
// X): as the group does, or by a routing of the key's own; a Manual group
// still sends to its pick. The built-in rotation's routings leave the menu
// while it is off (ROTATION), one the key has kept.
const KEY_ROUTINGS = [
  ["", "As the group routes"], ["smart", "Quota first"], ["order", "In order"], ["drain", "Until used up"], ["pace-drain", "Before expiry, one by one"],
  ["rotate", "In turn"], ["usage", "Least used first"], ["pace", "Use before expiry"], ["weight", "By weight"],
  ["free", "Free first"], ["fast", "Speed first"], ["cheap", "Cheapest first"], ["expiring", "Free quota by expiry"],
  ["free-cheap", "Free, then cheapest"], ["fit", "Small context first"],
];
function gatewayRoutingBadge(k) {
  const own = k.routing || "";
  const opts = KEY_ROUTINGS.filter(([v]) => v === own || !(ROTATION.has(v) && featuresOff.has("rotation")))
    .map(([v, name]) => ({ v, name }))
    .concat(jsRoutings(own).filter(([v]) => !KEY_ROUTINGS.some(([id]) => id === v)).map(([v, name]) => ({ v, name, literalName: true })));
  const cur = opts.find((o) => o.v === own) || opts[0];
  const word = (o) => o.literalName ? o.name : t(o.name);
  const b = el("button", "amodels key-routing" + (own ? " set" : ""));
  b.type = "button";
  b.textContent = own ? word(cur) : t("Group routing");
  b.title = t(own ? "Routing groups this key asks for route its requests this way, not by their own" : "Routing groups route this key's requests by their own routing");
  b.setAttribute("aria-label", t("Group routing"));
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-expanded", "false");
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, opts, cur.v, async (v) => {
      if (v === cur.v) return;
      const out = await gatewayKeyAction("routing-key", { key: k.id, routing: v });
      if (out) status(t("{who}: group routing {routing}", { who: k.name, routing: word(opts.find((o) => o.v === v)) }), "ok");
    }, "Group routing", "sess-menu");
  };
  return b;
}

// A key's masking (y0ngb1n on X): as Settings › Privacy & Security says, always on, or
// off for a device the user trusts. A request with no key (this
// computer's own) follows the settings. A key that follows them says what
// they do now (CNSA0422 on X: a bare "Masking" read as off, while the
// key's requests were masked), styled as not set; "Masking" only while
// the settings aren't read yet.
const KEY_REDACT = [
  { v: "", name: "Follow Settings", note: "" },
  { v: "on", name: "On", note: "" },
  { v: "off", name: "Off", note: "" },
];
function gatewayRedactBadge(k) {
  const own = k.redact || "";
  const cur = KEY_REDACT.find((o) => o.v === own) || KEY_REDACT[0];
  const b = el("button", "amodels key-redact" + (own ? " set" : ""));
  b.type = "button";
  const s = prefs || state?.settings;
  const now = own || (s ? (!s.maskingOff && (s.redact || s.redactPersonal || s.redactWords?.length) ? "on" : "off") : "");
  b.textContent = t(now === "on" ? "Masking on" : now === "off" ? "Masking off" : "Masking");
  b.title = t(own === "on" ? "This key's requests are always masked" : own === "off" ? "This key's requests are never masked" : "This key's requests are masked as Settings › Privacy & Security says");
  b.setAttribute("aria-label", t("Masking"));
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-expanded", "false");
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, KEY_REDACT, cur.v, async (v) => {
      if (v === cur.v) return;
      const out = await gatewayKeyAction("redact-key", { key: k.id, redact: v });
      if (out) status(t("{who}: masking {mode}", { who: k.name, mode: t(KEY_REDACT.find((o) => o.v === v).name) }), "ok");
    }, "Masking", "sess-menu");
  };
  return b;
}

// ---- a gateway key's own limit (#585) ----

// "days" is every N days from when the limit is set or reset (#1509),
// "hours" every N hours (#2102), a subscription's 5-hour window's pace,
// "account" follows one subscription account's window, its 5 hours or its
// week, and resets when that does (ljayic on X); "total" never resets by
// itself, only by Reset (@Cyrus_4433 on X). "monthly-reset" is the
// editor's own: a month that renews on a day, time and zone of its own
// (OoopsHh on X), kept as "month" with its monthly, as a provider key's
// spend cap with a custom reset is (keyspend.js)
const limitPeriods = ["day", "week", "month", "monthly-reset", "days", "hours", "account", "total"];
const limitPer = { day: "per day", week: "per week", month: "per month", "monthly-reset": "Custom monthly reset", days: "Every N days", hours: "Every N hours", account: "An account's window", total: "in total" };
const limitPerMenu = { "monthly-reset": ["Per month with a custom reset…", "Choose the day, time and time zone"] };
const cyclic = (period) => period === "days" || period === "hours";
// perWords is a limit's window as the badge says it: "per week", "every
// 10 days", "every 5 hours", "5h of codex/Work", "per month from day 15"
const perWords = (period, days, hours, l) => period === "days"
  ? (days === 1 ? t("every 1 day") : t("every {n} days", { n: days }))
  : period === "hours" ? (hours === 1 ? t("every 1 hour") : t("every {n} hours", { n: hours }))
    : period === "account" ? acctWindowWords(l?.account, l?.accountWindow)
      : period === "month" && l?.monthly ? t("per month from day {day}", { day: l.monthly.day })
        : t(limitPer[period] || period);
// limitClock is a monthly reset's time, "09:30"
const limitClock = (r) => String(r?.hour || 0).padStart(2, "0") + ":" + String(r?.minute || 0).padStart(2, "0");
// limitZoneOK: z is a time zone this browser knows, or none (magpie's)
const limitZoneOK = (z) => {
  if (!z) return true;
  try { new Intl.DateTimeFormat("en", { timeZone: z }); return true; } catch { return false; }
};
// limitResetDay reads a reset day: a whole number from 1 to 31, else NaN
const limitResetDay = (v) => {
  const s = String(v ?? "").trim();
  return /^\d{1,2}$/.test(s) && +s >= 1 && +s <= 31 ? +s : NaN;
};
// acctWindowWords names an account's window: "5h of codex/Work"
const acctWindowWords = (account, window) => account && window
  ? t("{window} of {account}", { window, account: accountShown(account) }) : t(limitPer.account);
// limitDays reads a cycle's days: a whole number from 1 to 3650, else NaN
function limitDays(v) {
  const s = String(v ?? "").trim();
  return /^\d{1,4}$/.test(s) && +s >= 1 && +s <= 3650 ? +s : NaN;
}
// limitHours reads a cycle's hours: a whole number from 1 to 8760, else NaN
function limitHours(v) {
  const s = String(v ?? "").trim();
  return /^\d{1,4}$/.test(s) && +s >= 1 && +s <= 8760 ? +s : NaN;
}

// limitTokens reads a count as typed: 2000000, 2,000,000, 500k, 2M, 1.5m,
// 100万, 1亿; "" for none, NaN for what isn't one.
function limitTokens(v) {
  const s = String(v ?? "").trim().toLowerCase().replace(/[,\s_]/g, "");
  if (!s) return 0;
  const m = s.match(/^(\d+(?:\.\d+)?)(k|m|b|万|亿)?$/);
  if (!m) return NaN;
  const mult = { k: 1e3, m: 1e6, b: 1e9, "万": 1e4, "亿": 1e8 }[m[2]] || 1;
  return Math.round(parseFloat(m[1]) * mult);
}
// limitPct reads an account limit's stop: a whole percent from 1 to 100,
// "80" or "80%"; 0 for none, NaN for what isn't one
function limitPct(v) {
  const s = String(v ?? "").trim().replace(/[%％]$/, "").trim();
  if (!s) return 0;
  return /^\d{1,3}$/.test(s) && +s >= 1 && +s <= 100 ? +s : NaN;
}
function limitCost(v) {
  const s = String(v ?? "").trim().replace(/^[$＄]/, "");
  if (!s) return 0;
  return /^\d+(\.\d+)?$/.test(s) ? parseFloat(s) : NaN;
}
const usd = (n) => "$" + (n >= 100 ? n.toFixed(0) : n.toFixed(2));
// limitModels names the models a limit counts (zola_xynb on X), "" when
// it counts every call of the key
const limitModels = (ms) => !ms?.length ? "" : ms.length === 1 ? ms[0] : t("{n} models", { n: ms.length });
const sameModels = (a, b) => (a || []).length === (b || []).length && (a || []).every((m) => (b || []).includes(m));

// keyLimits are a key's limits, its first and the rest (#2227), and
// keyUsed what it has used of each, in the same order.
const keyLimits = (k) => k.limit ? [k.limit, ...(k.moreLimits || [])] : [];
const keyUsed = (k) => k.usedAll || (k.used ? [k.used] : []);
// limitDraft is the editor's draft of a key's nth limit, or of a new one
// at n past the last.
function limitDraft(k, n) {
  const l = keyLimits(k)[n] || {};
  const taken = keyLimits(k).map((x) => x.period);
  // a new one in a window the key has no limit in yet: a week beside 5 hours
  const period = l.monthly ? "monthly-reset" : l.period || (n ? ["week", "hours", "day", "month"].find((p) => !taken.includes(p)) || "days" : "day");
  // a month of its own: the day it renews on, its time and zone, at first
  // the 1st at midnight in this browser's zone, as a provider key's cap
  const r = l.monthly;
  const reset = { resetDay: String(r?.day || 1), resetAt: r ? limitClock(r) : "00:00", resetZone: r ? r.zone || "" : Intl.DateTimeFormat().resolvedOptions().timeZone || "" };
  return { id: k.id, n, period, ...reset, days: l.days ? String(l.days) : "", hours: l.hours ? String(l.hours) : (n && period === "hours" ? "5" : ""), tokens: l.tokens ? String(l.tokens) : "", cost: l.cost ? String(l.cost) : "", cacheReads: !!l.cacheReads, models: [...(l.models || [])], account: l.account || "", accountWindow: l.accountWindow || "", usedPct: l.usedPct ? String(l.usedPct) : "" };
}
// bindingUsed is the limit holding a key most: of those spent, the one
// that resets last, as it is refused until then (one whose reset isn't
// known now after every other); else one that can't be checked, which
// refuses it too; else the first
function bindingUsed(k) {
  const all = keyUsed(k), spent = all.filter((u) => u.spent);
  const later = (a, b) => a.resetUnknown || b.resetUnknown ? !!b.resetUnknown && !a.resetUnknown : new Date(b.reset) > new Date(a.reset);
  return spent.length ? spent.reduce((a, b) => (later(a, b) ? b : a)) : all.find((u) => u.unread) || all[0];
}

// gatewayLimitBadge opens a key's limit editor: "Limit" on hover when it
// has none, else what it has used, "1.2M / 2M · day", always shown; with
// several limits, the one holding it most and how many more there are.
function gatewayLimitBadge(k) {
  const u = bindingUsed(k), more = keyUsed(k).length - 1;
  const b = el("button", "amodels limit" + (u ? " set" : "") + (u?.spent || u?.unread ? " spent" : "") + (gatewayLimit?.id === k.id ? " open" : ""));
  b.type = "button";
  if (!u) b.textContent = t("Limit");
  else {
    const parts = [];
    if (u.tokenLimit) parts.push((u.unread ? "?" : fmtN(u.tokens)) + " / " + fmtN(u.tokenLimit));
    if (u.costLimit) parts.push((u.unread ? "?" : usd(u.cost)) + " / " + usd(u.costLimit));
    if (u.usedPct) parts.push((u.accountUsedUnknown ? "?" : Math.round(u.accountUsed || 0) + "%") + " / " + u.usedPct + "%");
    b.textContent = (u.spent ? t("Spent") + " · " : "") + parts.join(" · ") + " · " + perWords(u.period, u.days, u.hours, u)
      + (u.models?.length ? " · " + limitModels(u.models) : "")
      + (more > 0 ? " · " + t(more === 1 ? "+1 limit" : "+{n} limits", { n: more }) : "");
  }
  b.title = t(u ? "Change this key's limit" : "Set a limit for this key");
  b.setAttribute("aria-label", b.title);
  b.setAttribute("aria-expanded", gatewayLimit?.id === k.id ? "true" : "false");
  b.onclick = (e) => {
    e.preventDefault();
    if (gatewayLimit?.id === k.id) gatewayLimit = null;
    else gatewayLimit = limitDraft(k, Math.max(0, keyUsed(k).indexOf(u)));
    renderGatewayKeys();
  };
  return b;
}

// gatewayLimitLine says what a limited key has used of a limit u, has
// left and when it resets, under its row; with several, each says its
// window first.
function gatewayLimitLine(k, u) {
  const line = el("div", "key-limit" + (u.spent || u.unread ? " spent" : ""));
  const parts = [];
  if (keyUsed(k).length > 1) parts.push(perWords(u.period, u.days, u.hours, u));
  if (u.models?.length) parts.push(limitModels(u.models));
  // the usage log is there and can't be read: what it has used isn't
  // known, and the key is refused until it is (#11204)
  if (u.unread && u.tokenLimit) parts.push(t("{limit} tokens · use unknown", { limit: fmtN(u.tokenLimit) }));
  else if (u.tokenLimit) parts.push(t("{used} of {limit} tokens · {left} left", { used: fmtN(u.tokens), limit: fmtN(u.tokenLimit), left: fmtN(u.tokensLeft) }));
  if (u.unread && u.costLimit) parts.push(t("{limit} estimated · use unknown", { limit: usd(u.costLimit) }));
  else if (u.costLimit) parts.push(t("{used} of {limit} estimated · {left} left", { used: usd(u.cost), limit: usd(u.costLimit), left: usd(u.costLeft) }));
  // an account limit's stop (pppuuu on Discord): the account's window's
  // share as last read; one that can't be read holds the key
  if (u.usedPct) parts.push(u.accountUsedUnknown ? t("stops at {pct}% of the account · its use can't be read now", { pct: u.usedPct })
    : t("stops at {pct}% of the account · {used}% used", { pct: u.usedPct, used: Math.round(u.accountUsed || 0) }));
  const at = new Date(u.reset);
  // an account's window whose reset can't be read now: the key is held
  // to what it spent since the earliest the window can have begun
  if (u.unread && !u.spent) parts.push(t("refused until magpie's usage can be read"));
  else if (u.stopped && u.accountUsedUnknown) parts.push(t("refused until the account's use can be read"));
  else if (u.resetUnknown) parts.push(t(u.spent ? "refused until the account's window resets" : "resets with the account's window"));
  else if (u.period !== "total") parts.push(t(u.spent ? "refused until {when}" : "resets {when}", { when: resetClock(at) }));
  else if (u.spent) parts.push(t("refused until reset"));
  if (u.inFlight) parts.push(t(u.inFlight === 1 ? "1 in flight" : "{n} in flight", { n: u.inFlight }));
  line.textContent = parts.join(" · ");
  line.title = (u.models?.length ? u.models.join(", ") + "\n" : "")
    + (u.resetUnknown
      ? t("Counted from {start}; the account's window can't be read now, so when it resets isn't known", { start: new Date(u.start).toLocaleString(intlLang()) })
      : u.period === "total"
      ? t("Counted from {start}", { start: new Date(u.start).toLocaleString(intlLang()) })
      : t("Counted from {start}; resets {when}", { start: new Date(u.start).toLocaleString(intlLang()), when: at.toLocaleString(intlLang()) }))
    + (u.monthly ? "\n" + t("Renews on day {day} at {time} ({zone}). Next reset: {next}", { day: u.monthly.day, time: limitClock(u.monthly), zone: u.monthly.zone || t("the magpie time zone"), next: limitZoned(at, u.monthly.zone) }) : "")
    + (u.unpriced ? "\n" + t("{n} calls without a known price aren't in the cost", { n: u.unpriced }) : "");
  if (u.unreadFile) import(new URL("logunread.js", document.baseURI).href).then(() => { line.title += "\n" + logUnreadTip(u.unreadFile); }, () => {});
  return line;
}

// limitZoned is a reset's time in the limit's own zone, as a provider
// key's cap tells it (keyspend.js); in this browser's when it doesn't
// know that zone
function limitZoned(at, zone) {
  const o = { dateStyle: "medium", timeStyle: "short" };
  try { return at.toLocaleString(intlLang(), zone ? { ...o, timeZone: zone } : o); } catch { return at.toLocaleString(intlLang(), o); }
}

// gatewaySpendLine says what a key has used today, this month and in
// all, limited or not (CorrectRoad on X: each key's spend in dollars, as
// sub2api shows it): its tokens as a limit counts them, and their cost at
// the Usage page's prices, in its currency. A key never used says nothing.
const SPEND_WINDOWS = [["today", "Today"], ["month", "This month"], ["total", "In all"]];
function gatewaySpendLine(k) {
  if (!k.spend?.total?.calls) return [];
  const line = el("div", "key-spend");
  for (const [w, name] of SPEND_WINDOWS) {
    const x = k.spend[w] || {}, cost = x.calls ? fmtCost(x) : "";
    const seg = el("span", "", el("span", "ks-when", t(name)));
    seg.append(" " + (x.calls ? t("{n} tokens", { n: fmtN(x.tokens) }) + (cost ? " · " + cost : "") : "—"));
    seg.title = t(x.calls === 1 ? "{n} call" : "{n} calls", { n: x.calls || 0 })
      + (x.unpriced ? "\n" + t("{n} calls without a known price aren't in the cost", { n: x.unpriced }) : "");
    line.append(seg);
  }
  return [line];
}

// gatewayLimitEditor stages a key's limit: nothing is sent until Save.
function gatewayLimitEditor(k) {
  const d = gatewayLimit;
  const box = el("div", "acct-models key-limit-ed");
  box.onclick = (e) => e.stopPropagation();
  const limits = keyLimits(k), n = d.n || 0, used = keyUsed(k)[n];
  const kept = limits[n] || {};
  const keptPeriod = kept.monthly ? "monthly-reset" : kept.period || "day";
  const changed = () => d.period !== keptPeriod || limitTokens(d.tokens) !== (kept.tokens || 0)
    || (d.period === "monthly-reset" && (limitResetDay(d.resetDay) !== kept.monthly?.day || d.resetAt !== limitClock(kept.monthly) || d.resetZone.trim() !== (kept.monthly?.zone || "")))
    || limitCost(d.cost) !== (kept.cost || 0) || d.cacheReads !== !!kept.cacheReads
    || (d.period === "days" && limitDays(d.days) !== kept.days)
    || (d.period === "hours" && limitHours(d.hours) !== kept.hours)
    || (d.period === "account" && (d.account !== (kept.account || "") || d.accountWindow !== (kept.accountWindow || "") || limitPct(d.usedPct) !== (kept.usedPct || 0)))
    || !sameModels(d.models, kept.models);
  const fields = el("div", "klf");
  // the app's own menu, not a native select
  const period = el("button", "sess-pick klf-period");
  period.type = "button";
  period.setAttribute("aria-label", t("Limit window"));
  period.setAttribute("aria-haspopup", "menu");
  period.setAttribute("aria-expanded", "false");
  const paintPeriod = () => {
    period.dataset.value = d.period;
    period.replaceChildren(el("span", "", t(limitPer[d.period])), svg(CHEV, 11, 1.6));
    fields.classList.toggle("with-days", cyclic(d.period));
    dl.hidden = d.period !== "days";
    hl.hidden = d.period !== "hours";
    al.hidden = d.period !== "account";
    sl.hidden = d.period !== "account";
    rl.hidden = d.period !== "monthly-reset";
  };
  // the days of a cycle, shown for "every N days"
  const days = input(d.days, "10");
  days.setAttribute("aria-label", t("Days in a cycle"));
  days.inputMode = "numeric";
  const dl = el("label", "klf-field klf-days");
  dl.append(el("span", "klf-name", t("Days")), days);
  // the hours of a cycle, shown for "every N hours"
  const hours = input(d.hours, "5");
  hours.setAttribute("aria-label", t("Hours in a cycle"));
  hours.inputMode = "numeric";
  const hl = el("label", "klf-field klf-days klf-hours");
  hl.append(el("span", "klf-name", t("Hours")), hours);
  // the account's window an "account" limit follows (ljayic on X)
  const acct = el("button", "sess-pick klf-pick klf-acct-pick");
  acct.type = "button";
  acct.setAttribute("aria-label", t("Account window"));
  acct.setAttribute("aria-haspopup", "menu");
  acct.setAttribute("aria-expanded", "false");
  const paintAcct = () => {
    acct.title = d.account ? d.account + " · " + d.accountWindow : "";
    acct.replaceChildren(el("span", "", d.account ? acctWindowWords(d.account, d.accountWindow) : t("Pick a window")), svg(CHEV, 11, 1.6));
  };
  paintAcct();
  const al = el("label", "klf-field klf-acct");
  al.append(el("span", "klf-name", t("Account window")), acct);
  // an account limit's stop (pppuuu on Discord): the key is refused once
  // the account's window is that much used, the rest left for its owner
  const pct = input(d.usedPct, t("No stop"));
  pct.setAttribute("aria-label", t("Stop at account use, %"));
  pct.inputMode = "numeric";
  const sl = el("label", "klf-field klf-days klf-stop");
  sl.append(el("span", "klf-name", t("Stop at account use, %")), pct);
  // a month of its own (OoopsHh on X): the day, time and zone it renews
  // at, a row of their own under the caps, shown only for it
  const rDay = input(d.resetDay, "1–31");
  rDay.setAttribute("aria-label", t("Reset day of the month"));
  rDay.inputMode = "numeric";
  const rAt = input(d.resetAt, "00:00", "time");
  rAt.setAttribute("aria-label", t("Reset time"));
  const rZone = input(d.resetZone, "Asia/Shanghai");
  rZone.setAttribute("aria-label", t("Time zone"));
  const rField = (name, i) => { const f = el("label", "klf-field"); f.append(el("span", "klf-name", t(name)), i); return f; };
  const rl = el("div", "klf-renew");
  rl.title = t("Days 29–31 use the month's last day. An empty time zone follows magpie's time zone");
  rl.append(rField("Day", rDay), rField("Time", rAt), rField("Time zone", rZone));
  paintPeriod();
  const tokens = input(d.tokens, t("No token cap"));
  tokens.setAttribute("aria-label", t("Token limit"));
  tokens.inputMode = "decimal";
  const cost = input(d.cost, t("No cost cap"));
  cost.setAttribute("aria-label", t("Estimated cost limit, US$"));
  cost.inputMode = "decimal";
  const tl = el("label", "klf-field");
  tl.append(el("span", "klf-name", t("Tokens")), tokens);
  const cl = el("label", "klf-field");
  cl.append(el("span", "klf-name", t("Estimated cost, US$")), cost);
  const pl = el("label", "klf-field");
  pl.append(el("span", "klf-name", t("Window")), period);
  // the models the limit counts (zola_xynb on X): none picked is every
  // call of the key, as a limit set before there was a pick
  const models = el("button", "sess-pick klf-pick klf-models-pick");
  models.type = "button";
  models.setAttribute("aria-label", t("Models this limit counts"));
  models.setAttribute("aria-haspopup", "menu");
  models.setAttribute("aria-expanded", "false");
  const paintModels = () => {
    models.title = d.models.join(", ");
    models.replaceChildren(el("span", "", limitModels(d.models) || t("All models")), svg(CHEV, 11, 1.6));
  };
  paintModels();
  const ml = el("label", "klf-field klf-models");
  ml.append(el("span", "klf-name", t("Models")), models);
  fields.append(pl, dl, hl, al, tl, cl, sl, rl, ml);
  // a key's limits (#2227), each a tab, when it has more than one or one
  // is being added: the editor is of one at a time
  let which = null;
  if (limits.length > 1 || n >= limits.length && limits.length) {
    which = el("div", "klf-which");
    which.setAttribute("role", "tablist");
    which.setAttribute("aria-label", t("This key's limits"));
    const tabs = limits.map((l, i) => ({ i, name: perWords(l.period, l.days, l.hours, l) + (l.models?.length ? " · " + limitModels(l.models) : "") }));
    if (n >= limits.length) tabs.push({ i: n, name: t("New limit") });
    for (const x of tabs) {
      const tab = el("button", "klf-tab" + (x.i === n ? " on" : ""), x.name);
      tab.type = "button";
      tab.setAttribute("role", "tab");
      tab.setAttribute("aria-selected", String(x.i === n));
      tab.onclick = (e) => {
        e.stopPropagation();
        if (x.i === n) return;
        gatewayLimit = limitDraft(k, x.i);
        renderGatewayKeys();
      };
      which.append(tab);
    }
  }
  const cache = el("label", "klf-check");
  const cb = el("input");
  cb.type = "checkbox";
  cb.checked = d.cacheReads;
  cache.append(cb, el("span", "", t("Count cache reads too")));
  const hint = el("div", "hint", t("Tokens are each call's uncached input, output and cache writes. The cost is an estimate at the Usage page's prices, not a bill. Windows are calendar ones in this computer's time (a week from Monday), or every N days or N hours from when the limit is set or reset. Requests from this computer without a key aren't limited."));
  const err = el("div", "hint klf-err");
  const unsaved = el("span", "hint munsaved", t("unsaved"));
  unsaved.title = t("Made when you Save; Cancel drops it");
  const save = el("button", "text primary", t("Save"));
  const update = () => {
    const bad = d.period === "days" && Number.isNaN(limitDays(d.days)) ? t("Days is a whole number from 1 to 3650")
      : d.period === "hours" && Number.isNaN(limitHours(d.hours)) ? t("Hours is a whole number from 1 to 8760")
      : d.period === "account" && !d.account ? t("Pick an account's window")
      : d.period === "account" && Number.isNaN(limitPct(d.usedPct)) ? t("Stop at is a whole percent from 1 to 100")
      : d.period === "monthly-reset" && Number.isNaN(limitResetDay(d.resetDay)) ? t("A reset day is a whole number from 1 to 31")
      : d.period === "monthly-reset" && !/^([01]\d|2[0-3]):[0-5]\d$/.test(d.resetAt) ? t("The reset time is a 24-hour time")
      : d.period === "monthly-reset" && !limitZoneOK(d.resetZone.trim()) ? t("The time zone is an IANA name such as Asia/Shanghai")
      : Number.isNaN(limitTokens(d.tokens)) ? t("Tokens is a count, like 2000000 or 2M")
        : Number.isNaN(limitCost(d.cost)) ? t("The cost is US dollars, like 5 or 2.50") : "";
    err.textContent = bad;
    err.hidden = !bad;
    unsaved.hidden = !changed();
    // a limit being added has a cap to save
    save.disabled = !!bad || !changed() || (n >= limits.length && !limitTokens(d.tokens) && !limitCost(d.cost) && !(d.period === "account" && limitPct(d.usedPct)));
  };
  period.onclick = (e) => {
    e.preventDefault();
    e.stopPropagation();
    if (period.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(period, limitPeriods.map((p) => ({ v: p, name: t(limitPerMenu[p]?.[0] || limitPer[p]), note: limitPerMenu[p] ? t(limitPerMenu[p][1]) : "", literalName: true })), d.period, (v) => {
      d.period = v;
      paintPeriod();
      update();
      if (v === "days") days.focus({ preventScroll: true });
      if (v === "hours") hours.focus({ preventScroll: true });
      if (v === "monthly-reset") rDay.focus({ preventScroll: true });
    }, "Limit window", "sess-menu");
  };
  acct.onclick = async (e) => {
    e.preventDefault();
    e.stopPropagation();
    if (acct.classList.contains("open")) return closeProtoMenu();
    let list = [];
    try { ({ windows: list } = await api("caller-keys/account-windows")); } catch (err) { status(t(err.message), "err"); return; }
    if (!acct.isConnected || gatewayLimit !== d) return;
    const key = (a, w) => a + "\n" + w;
    const opts = (list || []).map((w) => ({ v: key(w.account, w.window), name: acctWindowWords(w.account, w.window), note: t("resets {when}", { when: resetClock(new Date(w.reset)) }), literalName: true }));
    if (d.account && !opts.some((o) => o.v === key(d.account, d.accountWindow))) {
      opts.push({ v: key(d.account, d.accountWindow), name: acctWindowWords(d.account, d.accountWindow), note: "Not read now", literalName: true });
    }
    if (!opts.length) { status(t("No account's window can be read now"), "err"); return; }
    openProtoMenu(acct, opts, d.account ? key(d.account, d.accountWindow) : "", (v) => {
      [d.account, d.accountWindow] = v.split("\n");
      paintAcct();
      update();
    }, "Account window", "sess-menu");
  };
  models.onclick = async (e) => {
    e.preventDefault();
    e.stopPropagation();
    if (models.classList.contains("open")) return closeProtoMenu();
    let list = [];
    try { ({ models: list } = await api("caller-keys/models")); } catch (err) { status(t(err.message), "err"); return; }
    if (!models.isConnected || gatewayLimit !== d) return;
    const opts = [{ v: "", name: "All models", note: "" }];
    const seen = new Set();
    // a model unticked in its provider's editor folds away as in the key's
    // own list (#10932), unless the limit counts it
    let folded = 0, listed = "";
    const fold = () => {
      if (folded) opts.push({ v: "\x00", unfolds: listed, name: "Show all", note: t(folded === 1 ? "{n} model" : "{n} models", { n: folded }) });
      folded = 0;
    };
    // a routing group isn't one: what it picks is counted by the model
    // that served the call
    for (const m of list || []) {
      if (m.group) continue;
      if (m.provider !== listed) { fold(); listed = m.provider; }
      if (!seen.has(m.provider)) {
        seen.add(m.provider);
        opts.push({ v: m.provider + "/*", find: m.provider + "/*", name: t("Every {provider} model", { provider: m.providerName }), note: m.provider + "/*", literalName: true });
      }
      const away = m.unticked && !d.models.some((v) => v.toLowerCase() === m.id.toLowerCase());
      if (away) folded++;
      opts.push({ v: m.id, find: m.id, name: m.name, note: m.id, literalName: true, folded: away ? m.provider : undefined });
    }
    fold();
    for (const v of d.models) if (!opts.some((o) => o.v === v)) opts.push({ v, name: v, note: "Not served now", literalName: true });
    // a relay's hundreds are narrowed as the key's own list is (Norharbor_
    // on X): by a model's name or its id
    openProtoMenu(models, opts, [...d.models], (picked) => {
      d.models = picked;
      paintModels();
      update();
    }, "Models this limit counts", "sess-menu", "left", false, "Search models");
    foldMenu(opts);
  };
  days.oninput = () => { d.days = days.value; update(); };
  hours.oninput = () => { d.hours = hours.value; update(); };
  tokens.oninput = () => { d.tokens = tokens.value; update(); };
  cost.oninput = () => { d.cost = cost.value; update(); };
  pct.oninput = () => { d.usedPct = pct.value; update(); };
  rDay.oninput = () => { d.resetDay = rDay.value; update(); };
  rAt.oninput = () => { d.resetAt = rAt.value; update(); };
  rZone.oninput = () => { d.resetZone = rZone.value; update(); };
  cb.onchange = () => { d.cacheReads = cb.checked; update(); };
  const close = () => { gatewayLimit = null; renderGatewayKeys(); };
  for (const i of [days, hours, tokens, cost, pct, rDay, rAt, rZone]) i.onkeydown = (e) => {
    e.stopPropagation();
    if (e.key === "Escape") close();
    else if (e.key === "Enter" && !save.disabled) save.click();
  };
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = close;
  save.onclick = async () => {
    if (save.disabled) return;
    save.disabled = true;
    const tk = limitTokens(d.tokens), c = limitCost(d.cost), stop = d.period === "account" ? limitPct(d.usedPct) : 0;
    const own = d.period === "monthly-reset";
    const limit = tk || c || stop ? { period: own ? "month" : d.period, tokens: tk, cost: c, cacheReads: d.cacheReads } : null;
    if (limit && own) {
      const [hour, minute] = d.resetAt.split(":").map(Number);
      limit.monthly = { day: limitResetDay(d.resetDay), hour, minute, zone: d.resetZone.trim() };
    }
    if (limit && stop) limit.usedPct = stop;
    if (limit && d.models.length) limit.models = d.models;
    if (limit && d.period === "days") limit.days = limitDays(d.days);
    if (limit && d.period === "hours") limit.hours = limitHours(d.hours);
    if (limit && d.period === "account") Object.assign(limit, { account: d.account, accountWindow: d.accountWindow });
    // which one only when there are several: one is the key's only limit
    const out = await gatewayKeyAction("limit-key", which ? { key: k.id, limit, index: n } : { key: k.id, limit });
    if (!out) { update(); return; }
    status(t(limit ? "Limit saved for {name}" : "Limit removed for {name}", { name: k.name }), "ok");
  };
  const foot = el("div", "acm-foot");
  foot.append(cache, el("span", "grow"), unsaved);
  if (limits.length && n < limits.length && limits.length < 5) {
    // one more limit in a window of its own (#2227): 5 hours and a week,
    // as a subscription's; a request passes only while all have some left
    const more = el("button", "text", t("Add a limit"));
    more.title = t("Another limit in a window of its own; a request passes only while every limit has something left");
    more.onclick = (e) => { e.stopPropagation(); gatewayLimit = limitDraft(k, limits.length); renderGatewayKeys(); };
    foot.append(more);
  }
  if (n < limits.length) {
    const off = el("button", "text", t(limits.length > 1 ? "Remove this limit" : "No limit"));
    off.title = t("Clears the caps; Save makes it");
    off.onclick = () => { d.tokens = ""; d.cost = ""; d.usedPct = ""; tokens.value = ""; cost.value = ""; pct.value = ""; update(); };
    foot.append(off);
  }
  foot.append(cancel, save);
  if (which) box.append(which);
  // the limits are the Key limits built-in's: off, Save was refused with
  // "turn the plugin on" and nothing here said where (the scattered
  // settings audit after netube99 on X); the line shows only while it is
  // off (data-feature-off) and turns it on in place
  const off = el("div", "klf-off");
  off.dataset.featureOff = "budget";
  const on = el("button", "text", t("Turn on"));
  on.type = "button";
  on.onclick = async (e) => {
    e.stopPropagation();
    on.disabled = true;
    try {
      applyFeatures(prefs.builtins = await api("plugins/builtin", { id: "budget", on: true }));
      status(t("Saved"), "ok", 1500);
    } catch (err) {
      status(t(err.message), "err");
    }
    on.disabled = false;
  };
  off.append(el("span", "", t("Off in Plugins › Built-in")), on);
  box.append(off, fields, hint, err);
  if (used) {
    // count from 0 again, tokens and cost together (#1509)
    const zero = el("button", "text klf-reset", t("Reset usage"));
    zero.title = t("Count this key's use from 0 again, tokens and cost together");
    zero.onclick = (e) => { e.stopPropagation(); askResetLimit(k, n); };
    const line = el("div", "klf-used");
    line.append(gatewayLimitLine(k, used), zero);
    box.append(line);
  }
  box.append(foot);
  update();
  return box;
}

// askResetLimit confirms a key's Reset (#1509): what it has used goes back
// to 0, tokens and cost together; an N-day cycle starts again from now, a
// calendar window keeps its end.
function askResetLimit(k, n) {
  const u = keyUsed(k)[n] || {};
  const ed = el("div", "editor");
  const head = el("div", "ehead");
  head.append(el("b", "", t("Reset {name}'s usage?", { name: k.name })));
  ed.append(head, el("p", "lib-confirm", u.period === "days"
    ? t("The tokens and cost {name} has used go back to 0 together, and a new {n}-day cycle starts now.", { name: k.name, n: u.days })
    : u.period === "hours" ? t("The tokens and cost {name} has used go back to 0 together, and a new {n}-hour cycle starts now.", { name: k.name, n: u.hours })
    : u.period === "total" ? t("The tokens and cost {name} has used go back to 0 together, and counting starts again from now.", { name: k.name })
    : u.resetUnknown ? t("The tokens and cost {name} has used go back to 0 together. Calls so far in this window stop counting; it still resets when the account's window does.", { name: k.name })
    : t("The tokens and cost {name} has used go back to 0 together. Calls so far in this window stop counting; it still resets {when}.", { name: k.name, when: resetClock(new Date(u.reset)) })));
  const bar = el("div", "bar");
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = (e) => { e.stopPropagation(); closeConfirmAsk(); };
  const go = el("button", "text primary", t("Reset usage"));
  go.onclick = async (e) => {
    e.stopPropagation();
    if (go.disabled) return;
    go.disabled = true;
    const out = await gatewayKeyAction("reset-limit-key", keyUsed(k).length > 1 ? { key: k.id, index: n } : { key: k.id });
    if (!out) { go.disabled = false; return; }
    closeConfirmAsk();
    status(t("Usage reset for {name}", { name: k.name }), "ok");
  };
  bar.append(el("span", "grow"), cancel, go);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  cancel.focus({ preventScroll: true });
}

// A rest's line on a key's or an account's row (the providers' editor,
// keyspend.js, gateway keys): the gateway's rests, worded here beside the
// gateway's keys rather than in app.js (its budget, core_budget_test.go).
// restShown: a rest in force, or a rate limit or quota whose rest ended
// before the limit did (r.notice, gateway.LimitNotice, @eachg0 on X):
// shown till the time the vendor named, or, with none, till the gateway
// drops it once the account or key answers again
const restShown = (r) => !!r && (r.notice && !(Date.parse(r.until) > 0) || new Date(r.until) > Date.now());
// a rest's line: why, till when, the vendor's words, Try now (#1869). A
// notice says when the limit resets, or since when, and has no Try now:
// nothing rests. The chip is the line (canlee886 on X, 12-04: agy's
// "Third-party quota reached. Please switch to Gemini models…" beside
// each model's chip made the account's row tall): the vendor's words, what
// the rest means and what Try now does are its .hint lines, which rest
// out of sight where there is hover and settingshints.js shows whole in
// its card (.hint-row); a touch screen keeps the vendor's words in place.
// An account its vendor disabled for its terms (by "disabled", Rest.Vendor)
// says so, with no time: it is out until Check again or Remove (canlee886
// on X: one of two agy accounts banned, and no row said which). A ChatGPT
// API account OpenAI won't let share its plan (by "ineligible") says that
// the same way, with Add as ChatGPT: the way that account works (zyh6036
// on X). One that doesn't rest but refused a conversation, which the gateway
// keeps from it for now (by "conversation", IAn2018cs on X), says till when.
function restLineOf(r, model, title, name, lifted) {
  const e = Date.parse(r.until) > 0, why = (r.status ? r.status + " " : "") + t(keyFail(r)), time = restBack(r.notice && !e ? r.at : r.until), nope = r.by === "ineligible" && !r.notice, off = r.by === "disabled" && !r.notice || nope, conv = r.by === "conversation", many = r.conversations > 1;
  const s = el("span", "key-rest" + (off ? " off" : ""), conv ? t(many ? "{vendor} refused {n} conversations, retry after {time}" : "{vendor} refused a conversation, retry after {time}", { vendor: r.vendor, n: r.conversations, time }) : nope ? t("Not eligible for subscription sharing") : off ? t("Disabled by {vendor}", { vendor: r.vendor || t("the vendor") }) : r.notice ? (model ? model + " " : "") + t(e ? "{why} · resets at {time}" : "{why} since {time}", { why, time }) : (model ? t("{model} resting · {why} · back at {time}", { model, why, time }) : t("Resting · {why} · back at {time}", { why, time })) + (r.probed ? " · " + t("checked in the background, back as soon as it answers") : ""));
  if (off) title = nope ? t("The gateway leaves this account out until you check it again or remove it.") : t("The gateway leaves this account out until you check it again or remove it. Appeal with {vendor} first.", { vendor: r.vendor || t("the vendor") });
  if (conv) title = t(many ? "Until then those conversations go to other accounts and providers. Every other conversation still uses this one." : "Until then that conversation goes to other accounts and providers. Every other conversation still uses this one.");
  const go = el("button", "text key-unrest", t(off ? "Check again" : "Try now"));
  go.onclick = async (e) => {
    e.stopPropagation();
    go.classList.add("busy");
    try {
      await api("gateway/unrest", { key: r.key });
      lifted();
      renderProviders();
      status(t("{key} is asked again from the next request", { key: name }), "ok");
    } catch (err) { go.classList.remove("busy"); statusErr(err); }
  };
  // its .hint lines: .key-rest-said, then .key-rest-why (what the rest
  // means, and what Try now does)
  const line = el("div", "key-rest-line hint-row", s), add = (c, x) => line.append(el("span", "hint key-rest-" + c, x));
  // the vendor's words, magpie's hint after them in the reader's language
  if (r.error) add("said", tHint(r.error));
  add("why", r.notice ? t(e ? "The gateway asks it again; this shows until the limit resets" : "The gateway asks it again; this shows until a request on it is answered") : title);
  // a key reaches the card: a notice has no Try now to stop on
  if (r.notice) s.tabIndex = 0;
  else line.append(go), add("why", t(off ? "The next request asks it again. Refused again, it stays out." : conv ? many ? "Used again from those conversations' next requests" : "Used again from that conversation's next request" : "Ends the rest: the next request asks it again. Refused again, it rests again."));
  if (nope) {
    const as = el("button", "text key-as-chatgpt", t("Add as ChatGPT"));
    as.onclick = (e) => { e.stopPropagation(); pluginSignIn("codex", e); };
    line.append(as);
  }
  return line;
}

const accountRestLines = (p, user) => {
  const u = String(user).toLowerCase(), rs = p.accountRests?.[u] || [];
  return rs.filter(restShown).map((r) => restLineOf(r, r.model, r.model ? t("Until then {model} goes to another account; its other models are used as before", { model: r.model }) : t("The gateway passes this account over until then, and tries the next one"), r.model ? r.model + " · " + shownText(p, user) : shownText(p, user), () => p.accountRests[u] = rs.filter((x) => x !== r)));
};

// accountRestsRead: p's rests again, once user's usage has been read and
// the row says one: a 429 that reading ended goes from the row with it
const accountRestsRead = async (p, user) => {
  if (!p?.accountRests?.[String(user).toLowerCase()]) return;
  const next = (await api("providers").catch(() => null))?.providers?.find((x) => x.id === p.id), shown = next && provById(p.id);
  if (shown) shown.accountRests = next.accountRests;
};

// a key's rest, worded as the Routing page words a failure
const KEY_FAIL = { rate: "rate limited", credit: "out of credit", quota: "quota used up", other: "failed", auth: "sign-in required", verify: "needs verification", refused: "refused (safety filter)", proxy: "proxy not reachable", slow: "slow to start", suspended: "suspended by the vendor", restricted: "restricted by the vendor", overloaded: "servers overloaded" };
// Rest.Rate: the vendor called it a rate limit; Rest.By "overloaded":
// the vendor's servers were too busy, not the account (DongMou85990 on X)
const keyFail = (r) => r.why === "quota" && r.rate ? KEY_FAIL.rate : r.why === "other" && r.by === "overloaded" ? KEY_FAIL.overloaded : KEY_FAIL[r.why] || "failed";
