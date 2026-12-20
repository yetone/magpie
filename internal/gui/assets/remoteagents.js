// Agents on other computers (#8318, phase 1): who called this gateway from
// another computer in the last 30 days, by device, each agent under its
// gateway key with the model it last used and when it was last seen
// (/api/agents/remote, from the usage log). A caller that is no agent (a
// script, a service) is read-only. Nothing here changes anything on
// another computer. Phase 2: a computer whose magpie reports its agents
// here (devices) is a card of its own, each connected agent with the
// model it is set to there beside the one its calls last used, and the
// callers the gateway folded into it (reported). On the Agents page they
// are its second tab, Other computers, beside This computer's list
// (AGI_on_the_way on X: under the list, and shown only once a computer
// had called, they weren't found); with none yet the tab says how to
// pair one. app.js imports this once the Agents page is drawn in the
// window or a browser (remoteAgentsAt), and the Gateway page when a
// gateway with no agents of its own hides the Agents page, where it is a
// section that shows once a computer has called; it weighs nothing on
// the core.

let remoteSeen = null, remoteAt = 0, remoteAsk = null;
const REMOTE_EVERY = 30e3;

// the section after anchor: drawn from the last answer, asked again at
// most every 30s; none while no other computer has called. It is found
// among anchor's siblings, not as the one right after it: the Agents
// page puts its Install and catalog sections right after the list too
// (agentabout.js), and a second section, with a head of its own, was
// drawn under them on the next render.
window.remoteAgents = function (anchor) {
  if (!anchor?.isConnected) return;
  let sec = anchor.parentElement.querySelector(":scope > .remote-agents");
  if (!sec) {
    sec = el("section", "remote-agents");
    sec._tabbed = anchor.id === "agents";
    sec.hidden = !sec._tabbed;
    anchor.after(sec);
  } else if (sec.previousElementSibling !== anchor) anchor.after(sec);
  if (anchor.id === "agents") agentTabs(anchor.parentElement);
  if (remoteSeen) paintRemote(sec, remoteSeen);
  if (remoteAsk || Date.now() - remoteAt < REMOTE_EVERY) return;
  remoteAt = Date.now();
  remoteAsk = api("agents/remote")
    .then((r) => { remoteSeen = r && typeof r === "object" ? r : {}; }, () => {})
    .finally(() => {
      remoteAsk = null;
      if (remoteSeen) for (const s of document.querySelectorAll(".remote-agents")) paintRemote(s, remoteSeen);
    });
};

// the computer a caller is on, as its calls say: another magpie's name, a
// client a proxy here passed on, else the name found for its address
const remoteDevice = (c) => c.via ? c.via : c.fwd ? t("{client} via {proxy}", { client: c.fwd, proxy: c.addr }) : c.device || c.addr;

// The Agents page's tabs: This computer, its own list, and Other
// computers, with how many there are. The tab picked is kept; beside the
// sidebar the tabs are its rows under Agents (app.js navSubs), drawn again
// here as they change: app.js watches only the pages it knew at start.
NAV_SUBS.agents = () => $("#view-agents .ra-head > .lib-tabs");
let raTab = "here";
try { if (localStorage.getItem("magpie.agentsTab") === "others") raTab = "others"; } catch {}
function agentTabs(page) {
  // in the page's head (#agHead), the search at its end (app.js agentsBox)
  let head = page.querySelector(".ra-head");
  if (!head) {
    head = el("div", "ra-head");
    (page.querySelector(":scope > .ag-head") || page).prepend(head);
    self.agentsBox?.();
  }
  const n = page.querySelector(":scope > .remote-agents")?._count || 0;
  const words = [t("This computer"), n ? t("Other computers") + " · " + n : t("Other computers")];
  if (head._words !== words.join("\n")) {
    head._words = words.join("\n");
    const tabs = segs([["here", words[0]], ["others", words[1]]], raTab, (id) => {
      raTab = id;
      try { localStorage.setItem("magpie.agentsTab", id); } catch {}
      page.classList.toggle("ra-others", id === "others");
      remoteAgents($("#agents"));
    });
    tabs.classList.add("lib-tabs");
    head.replaceChildren(tabs);
  }
  page.classList.toggle("ra-others", raTab === "others");
  navSubs();
}

function paintRemote(sec, r) {
  const list = Array.isArray(r.agents) ? r.agents : [];
  const devs = Array.isArray(r.devices) ? r.devices : [];
  // on the Agents page, its tab; elsewhere a section with its name
  const tabbed = !!sec._tabbed;
  // the words change with the language and the minute, the rows with the answer
  const said = JSON.stringify([intlLang(), Math.floor(Date.now() / 60e3), r.unknown || "", r.devicesUnknown || "", list, devs]);
  if (sec._said === said) return;
  sec._said = said;
  const none = !list.length && !devs.length && !r.unknown && !r.devicesUnknown;
  sec.hidden = none && !tabbed;
  if (none) {
    // none yet: how to pair one, the switch named as that magpie has it
    sec._count = 0;
    sec.replaceChildren(...(tabbed ? [el("p", "usage-note ra-pair", t("On another computer, add this magpie in Providers as a Remote magpie and tick “{tick}”.", { tick: t("List this computer's agents on this remote") }))] : []));
    if (tabbed) agentTabs(sec.parentElement);
    return;
  }
  const out = [];
  if (!tabbed) {
    const head = el("div", "row-head");
    head.append(el("span", "label", t("Other computers")));
    out.push(head);
  }
  if (r.devicesUnknown) out.push(el("p", "usage-note", t("Couldn't read what other computers reported")));
  // a computer that reports its agents, the one heard from last first;
  // two of one name told apart by the account magpie runs as there
  const named = (f) => devs.reduce((m, d) => m.set(f(d), (m.get(f(d)) || 0) + 1), new Map());
  const byName = named((d) => d.device), byUser = named((d) => d.device + "\n" + d.user);
  for (const d of devs) {
    let name = d.device;
    if (byName.get(d.device) > 1 && d.user) name += " · " + d.user;
    if (byUser.get(d.device + "\n" + d.user) > 1) name += " · " + d.id.slice(0, 6);
    const calls = r.unknown ? [] : list.filter((c) => c.reported === d.id);
    const card = el("div", "list");
    for (const a of d.agents || []) card.append(reportedRow(a, d, calls.find((c) => c.agent === a.agent && !c.readOnly)));
    for (const c of calls) if (!(d.agents || []).some((a) => a.agent === c.agent && !c.readOnly)) card.append(remoteRow(c));
    out.push(deviceCard(name, card, d));
  }
  if (r.unknown) {
    out.push(el("p", "usage-note", t("Couldn't read the usage log")));
    done(sec, out, tabbed);
    return;
  }
  // by device, the one called from last first; each its own card
  const devices = new Map();
  for (const c of list) {
    if (c.reported && devs.some((d) => d.id === c.reported)) continue;
    const d = remoteDevice(c);
    if (!devices.has(d)) devices.set(d, []);
    devices.get(d).push(c);
  }
  for (const [name, rows] of devices) {
    const card = el("div", "list");
    for (const c of rows) card.append(remoteRow(c));
    const dev = deviceCard(name, card);
    if (rows[0].addr && rows[0].addr !== name) dev.firstChild.title = rows[0].addr;
    out.push(dev);
  }
  done(sec, out, tabbed);
}

// the section drawn, and the Agents page's tab counting its computers
function done(sec, out, tabbed) {
  sec._count = out.filter((e) => e.classList.contains("ra-device")).length;
  sec.replaceChildren(...out);
  if (tabbed) agentTabs(sec.parentElement);
}

// a computer's card: its name over its rows, and, for one that reports,
// when it last did
function deviceCard(name, card, d) {
  const dev = el("div", "ra-device");
  const h = el("div", "ra-device-name");
  h.append(el("span", "", name));
  if (d) {
    dev.dataset.reported = d.id;
    const when = el("span", "ra-seen", t("Reported {when}", { when: ago(d.at) }));
    when.title = stamp(d.at);
    h.append(when);
  }
  // a computer with no agent connected says so, not an empty card
  dev.append(h, card.childElementCount ? card : el("p", "usage-note", t("No agents found")));
  return dev;
}

// an agent a computer reported: the model it is set to there, and the
// one its calls here last used, when it has called
function reportedRow(a, d, c) {
  const row = el("div", "row ra-row");
  row.dataset.agent = a.agent;
  row.append(icon(a.icon || "generic"));
  const who = el("div", "who");
  who.append(el("div", "name", a.name || a.agent));
  const set = a.model ? t("Set to {model}", { model: a.effort ? a.model + " · " + a.effort : a.model }) : "";
  const sub = [c?.keyName || d.keyName || "", set, c?.model ? t("Last used {model}", { model: c.model }) : ""].filter(Boolean);
  if (sub.length) {
    const s = el("div", "sub", sub.join(" · "));
    if (c?.model && c.provider) s.title = c.provider + "/" + c.model;
    who.append(s);
  }
  row.append(who);
  if (c) {
    const seen = el("span", "ra-seen", ago(c.last));
    seen.title = stamp(c.last);
    row.append(seen);
  }
  return row;
}

function remoteRow(c) {
  const row = el("div", "row ra-row");
  row.dataset.agent = c.agent || "";
  if (c.readOnly) row.dataset.readonly = "";
  row.append(icon(c.icon || "generic"));
  const who = el("div", "who");
  who.append(el("div", "name", c.name || c.agent));
  const sub = [c.readOnly ? t("Read only") : "", c.keyName || "", c.model || ""].filter(Boolean);
  if (sub.length) {
    const s = el("div", "sub", sub.join(" · "));
    if (c.model && c.provider) s.title = c.provider + "/" + c.model;
    who.append(s);
  }
  const seen = el("span", "ra-seen", ago(c.last));
  seen.title = stamp(c.last);
  row.append(who, seen);
  return row;
}
