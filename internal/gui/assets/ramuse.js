// Settings › About › Memory in use: what this magpie holds in memory and
// where (windy on Discord: 2.5 GB in Activity Monitor and climbing, and
// which part of magpie is it). magpie itself, its window's web processes
// and the plugin host are rows of their own in Activity Monitor (Task
// Manager), so each is named here with what it holds, and magpie's own
// heap by the part of magpie that holds it. /api/ram is read when About
// is shown or on Refresh, never on a poll. app.js imports this when
// Settings is drawn, so it weighs nothing on the core.

let ramLast = null;
let ramAsking = null;

// magpie's packages, by the page or feature they are known as; the
// others go by their own name
const RAM_PKG = {
  sessions: "Sessions", usage: "Usage", usageapi: "Usage", gateway: "Gateway", plugin: "Plugins", pluginrt: "Plugins",
  catalog: "Models", provider: "Providers", agent: "Agents", redact: "Privacy", pii: "Privacy", masking: "Privacy",
  maskrec: "Privacy", library: "Library", memory: "Library", memdistill: "Library", memembed: "Library",
};

function ramName(p) {
  switch (p.kind) {
    case "app": return "magpie";
    case "window": return t("App window");
    case "plugins": return t("Plugins");
    case "rest": return t("Other");
    case "pkg": {
      const k = RAM_PKG[p.name.split("/")[0]];
      return k ? t(k) : p.name;
    }
  }
  return p.name;
}

// ramList is parts as "name size · …", those of one name together, the
// biggest first and the rest last
function ramList(parts) {
  const by = new Map();
  for (const p of parts || []) {
    const name = ramName(p), rest = p.kind === "rest";
    const had = by.get(name) || { name, bytes: 0, rest };
    had.bytes += p.bytes || 0;
    by.set(name, had);
  }
  return [...by.values()].filter((p) => p.bytes > 0)
    .sort((a, b) => a.rest - b.rest || b.bytes - a.bytes)
    .map((p) => p.name + " " + fmtBytes(p.bytes)).join(" · ");
}

function ramPaint() {
  const r = $("#ramRow");
  if (!r) return;
  const u = ramLast;
  r.hidden = !(u?.total > 0 && u.parts?.length);
  if (r.hidden) return;
  const who = el("div", "who");
  who.append(el("div", "name", t("Memory in use")), el("div", "sub ram-parts", ramList(u.parts)));
  if (u.uses?.length) who.append(el("div", "sub ram-uses", t("Inside magpie: {list}", { list: ramList(u.uses) })));
  const again = el("button", "text", t("Refresh"));
  again.disabled = !!ramAsking;
  again.onclick = () => loadRam();
  const val = el("div", "val");
  val.append(el("code", "", fmtBytes(u.total)), again);
  r.replaceChildren(who, val);
}

// drawRam: the row, as last read (renderSettings draws About again on
// each change of a setting, which reads nothing)
window.drawRam = function drawRam() {
  ramPaint();
};

// loadRam reads it again, once at a time
window.loadRam = function loadRam() {
  if (ramAsking) return ramAsking;
  ramAsking = api("ram").then((u) => { ramLast = u; }, () => {}).finally(() => {
    ramAsking = null;
    ramPaint();
  });
  const b = $("#ramRow button.text");
  if (b) b.disabled = true;
  return ramAsking;
};
