// Agents on other computers (#8318, phase 1): who called this gateway from
// another computer in the last 30 days, by device, each agent under its
// gateway key with the model it last used and when it was last seen
// (/api/agents/remote, from the usage log). A caller that is no agent (a
// script, a service) is read-only. Nothing here changes anything on
// another computer. app.js imports this once the Agents page is drawn in
// the window or a browser (remoteAgentsAt), and the Gateway page when a
// gateway with no agents of its own hides the Agents page; it weighs
// nothing on the core.

let remoteSeen = null, remoteAt = 0, remoteAsk = null;
const REMOTE_EVERY = 30e3;

// the section after anchor: drawn from the last answer, asked again at
// most every 30s; none while no other computer has called
window.remoteAgents = function (anchor) {
  if (!anchor?.isConnected) return;
  let sec = anchor.nextElementSibling;
  if (!sec?.classList.contains("remote-agents")) {
    sec = el("section", "remote-agents");
    sec.hidden = true;
    anchor.after(sec);
  }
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

function paintRemote(sec, r) {
  const list = Array.isArray(r.agents) ? r.agents : [];
  // the words change with the language and the minute, the rows with the answer
  const said = JSON.stringify([intlLang(), Math.floor(Date.now() / 60e3), r.unknown || "", list]);
  if (sec._said === said) return;
  sec._said = said;
  sec.hidden = !list.length && !r.unknown;
  if (sec.hidden) { sec.replaceChildren(); return; }
  const head = el("div", "row-head");
  head.append(el("span", "label", t("Other computers")));
  const out = [head];
  if (r.unknown) {
    out.push(el("p", "usage-note", t("Couldn't read the usage log")));
    sec.replaceChildren(...out);
    return;
  }
  // by device, the one called from last first; each its own card
  const devices = new Map();
  for (const c of list) {
    const d = remoteDevice(c);
    if (!devices.has(d)) devices.set(d, []);
    devices.get(d).push(c);
  }
  for (const [name, rows] of devices) {
    const dev = el("div", "ra-device");
    const h = el("div", "ra-device-name", name);
    if (rows[0].addr && rows[0].addr !== name) h.title = rows[0].addr;
    const card = el("div", "list");
    for (const c of rows) card.append(remoteRow(c));
    dev.append(h, card);
    out.push(dev);
  }
  sec.replaceChildren(...out);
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
