// An agent's Long conversations, one row in its sheet (molianyin4227 on
// Discord: models differ, so one size for every agent fits none; the owner,
// 11-12: two rows for one thing, every agent's above this agent's, read as
// the same setting twice). It shows what this agent does, its own value
// else every agent's, and a change is its own (settings.AgentCompacts);
// every agent's row stays in Settings for when no agent holds it. app.js
// imports this when an agent's sheet holds Long conversations, so it weighs
// nothing on the core.
import "./agentwindow.js";
const compactFill = function (list, a) {
  const kind = kindOf(a);
  const row = el("div", "row pref agent-compact");
  row.dataset.agent = kind;
  const who = el("div", "who"), box = el("div");
  // Grok Build compacts at a percent of the window of its own, and with no
  // size typed for it or for every agent, that is where it compacts
  // (settings.ForAgent: @taktoshilite on X, a 1M model compacted at 27%)
  const sub = kind === "grok"
    ? t("Grok Build compacts at 85% of the window, or at the size picked; a smaller size is faster and cheaper. magpie's models only: a subscription's own models keep their own.")
    : t("{agent} compacts at 272K or the size picked; the full window is slower and costlier. magpie's models only: a subscription's own models keep their own.", { agent: a.name });
  who.append(el("div", "name", t("Long conversations")), el("div", "sub", sub));
  row.append(who, box);
  // what Codex's own config holds back, said under the row (renderAgentPrefs)
  const held = el("div", "compact-helds");
  let drawn;
  const draw = () => {
    if (kind === "codex") held.replaceChildren(...list.querySelectorAll("#fullContextSegs .compact-held"));
    // the opened row is built before the settings are read; drawn again then,
    // and only when its values changed, so the page under it holds still
    const s = prefs || {}, own = (s.agentCompacts || {})[kind];
    const key = JSON.stringify([own, s.compactAt, s.fullContext, s.defaultWindow]);
    if (key === drawn) return;
    drawn = key;
    // Grok Build by magpie's default runs each model's listed window
    // (settings.ForAgent), not the most it takes (FullWindowChosen)
    const mode = own ? (own.full ? (own.default ? "default" : "full") : "at")
      : s.fullContext ? (s.defaultWindow ? "default" : "full") : kind === "grok" && !s.compactAt ? "default" : "at";
    const full = mode !== "at";
    const at = own ? own.at || 0 : s.compactAt || 0;
    const set = (body) => writingPrefs(api("settings/agent-compact", { agent: kind, own: true, ...body }))
      .then((ns) => { prefs = ns; renderSettings(); if (row.isConnected) draw(); }).catch(settingsErr);
    const size = contextsText({ "*": at || 272000 });
    const sg = segs([["at", t("Compact at {n}", { n: size.toUpperCase() })], ["default", t("Default window")], ["full", t("Full window")]], mode,
      (v) => set({ full: v !== "at", at, ...(v === "default" ? { default: true } : {}) }));
    const num = input(at ? size : "", "272k");
    num.className = "words compact-num";
    num.hidden = full;
    num.title = t("Compact at");
    num.setAttribute("aria-label", t("Compact at"));
    num.onchange = () => {
      const r = parseContexts(num.value);
      if (r.error || Object.keys(r.map).some((k) => k !== "*")) return status(t("Compact at: {v} is not a number of tokens like 272k", { v: num.value.trim() }), "err");
      set({ full: false, at: r.map["*"] || 0 });
    };
    const line = el("div", "compact-at window-at");
    line.append(sg, num);
    box.replaceChildren(line, held);
  };
  draw();
  list.querySelector(".agent-compact")?.remove();
  list.querySelectorAll(".claude-cache, .claude-attribution").forEach((r) => r.remove());
  // every agent's row gives its place to this one (app.css .own-compact)
  list.classList.add("own-compact");
  const above = list.querySelector("#fullContextRow");
  above ? above.after(row) : list.append(row);
  if (kind === "claude") {
    const options = claudeOptions(list, a);
    row.after(...claudeCacheRows(options), claudeAttributionRow(options));
  }
  // every agent's values, and Codex's hints, change when that row is drawn
  const seen = new MutationObserver(() => row.isConnected ? draw() : seen.disconnect());
  // Details can build this list before attaching it to the page.
  const segsBox = list.querySelector("#fullContextSegs");
  if (segsBox) seen.observe(segsBox, { childList: true });
};

function claudeOptions(list, a) {
  const remote = a.id.startsWith("claude@wsl:");
  const draws = [];
  let current = null;
  const refresh = (next) => {
    current = next;
    draws.forEach((draw) => draw());
  };
  const report = (err) => { if (list.isConnected) settingsErr(err); };
  if (remote) api("settings/claude-options/" + encodeURIComponent(a.id)).then(refresh, report);
  return {
    get: () => remote ? current : prefs || {},
    watch: (row, draw) => {
      if (remote) draws.push(() => { if (row.isConnected) draw(); });
      else {
        const seen = new MutationObserver(() => row.isConnected ? draw() : seen.disconnect());
        const box = list.querySelector("#fullContextSegs");
        if (box) seen.observe(box, { childList: true });
      }
    },
    set: (path, body, draw) => {
      if (remote) api(path, { agent: a.id, ...body }).then(refresh, report);
      else writingPrefs(api(path, body)).then((ns) => {
        prefs = ns;
        renderSettings();
        draw();
      }).catch(settingsErr);
    },
  };
}

// Claude Code's prompt cache, beside its compaction (Linka on Discord: the
// Usage card offers no way to change one that is already the cheapest):
// the main conversation's and the subagents', each 5 min, 1 hour or
// Claude Code's own default, which takes the key out of its settings.json
// (agent.ClaudeCacheSet). One a variable sets shows it, unchangeable here.
function claudeCacheRows(options) {
  const KNOBS = [["cache_ttl", "Prompt cache · main conversation"], ["subagent_cache_ttl", "Prompt cache · subagents"]];
  const OPTS = [["", "Claude Code's default"], ["5m", "5 min"], ["1h", "1 hour"]];
  return KNOBS.map(([knob, label]) => {
    const row = el("div", "row pref claude-cache");
    row.dataset.knob = knob;
    const who = el("div", "who"), val = el("div", "val");
    who.append(el("div", "name", t(label)));
    row.append(who, val);
    let drawn;
    const draw = () => {
      const own = options.get();
      const c = (own?.claudeCache || []).find((x) => x.knob === knob) || {};
      const key = JSON.stringify([!!own, c]);
      if (key === drawn) return;
      drawn = key;
      const cur = c.value || "", known = OPTS.find(([v]) => v === cur);
      const b = el("button", "sess-pick");
      b.type = "button";
      b.setAttribute("aria-label", t(label));
      b.setAttribute("aria-haspopup", "menu");
      b.setAttribute("aria-expanded", "false");
      b.append(el("span", "", own ? (known ? t(known[1]) : cur) : "—"), svg(CHEV, 11, 1.6));
      b.disabled = !own || !!c.locked;
      b.onclick = (e) => {
        e.stopPropagation();
        if (b.classList.contains("open")) return closeProtoMenu();
        openProtoMenu(b, OPTS.map(([v, name]) => ({ v, name, note: "" })), cur, (v) => {
          if (v === cur) return;
          options.set("settings/claude-cache", { knob, value: v }, () => { if (row.isConnected) draw(); });
        }, label, "sess-menu", "right");
      };
      val.replaceChildren(b);
      who.querySelector(".sub")?.remove();
      if (c.locked) who.append(el("div", "sub", t("{name} is set and comes first", { name: c.locked })));
    };
    draw();
    options.watch(row, draw);
    return row;
  });
}

// Claude Code's Co-Authored-By trailer on the commits it makes (9_bishi on
// X): On is Claude Code's own default, Off writes attribution.commit = "" in
// its settings.json (agent.ClaudeAttributionSet). The user's own trailer
// text is shown as it is and not changed here.
function claudeAttributionRow(options) {
  const label = "Commit signature (Co-Authored-By)";
  const row = el("div", "row pref claude-attribution");
  const who = el("div", "who"), val = el("div", "val");
  who.append(el("div", "name", t(label)));
  row.append(who, val);
  let drawn;
  const draw = () => {
    const own = options.get();
    const cur = own ? own.claudeAttribution || "on" : "";
    if (cur === drawn) return;
    drawn = cur;
    const b = el("button", "sess-pick");
    b.type = "button";
    b.setAttribute("aria-label", t(label));
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    b.append(el("span", "", cur ? t(cur === "off" ? "Off" : cur === "custom" ? "Your own text" : "On") : "—"), svg(CHEV, 11, 1.6));
    b.disabled = !cur || cur === "custom";
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(b, [["on", "On"], ["off", "Off"]].map(([v, name]) => ({ v, name, note: "" })), cur, (v) => {
        if (v === cur) return;
        options.set("settings/claude-attribution", { on: v === "on" }, () => { if (row.isConnected) draw(); });
      }, label, "sess-menu", "right");
    };
    val.replaceChildren(b);
  };
  draw();
  options.watch(row, draw);
  return row;
}

// Where in its window the agent compacts, a percent (moooyo on Discord:
// compact once 65% of the context is used), for the agents with a knob of
// their own for it (settings.CompactPctAgents). The window is the one Long
// conversations gives the agent; Default leaves the agent's own. Seldom
// changed, so it sits under Advanced.
const PCT_AGENTS = ["codex", "claude", "grok", "qwen"];
const PCTS = [50, 60, 65, 70, 75, 80, 85, 90];
function compactPctRow(a) {
  const kind = kindOf(a);
  if (!PCT_AGENTS.includes(kind)) return null;
  const label = "Compact at";
  const row = el("div", "row pref compact-pct");
  row.dataset.agent = kind;
  const who = el("div", "who"), val = el("div", "val");
  who.append(el("div", "name", t(label)));
  row.append(who, val);
  const name = (p) => p ? t("{n}% of the window", { n: p }) : t("Default");
  let drawn;
  const draw = () => {
    const cur = prefs ? (prefs.agentCompactPcts || {})[kind] || 0 : -1;
    if (cur === drawn) return;
    drawn = cur;
    const b = el("button", "sess-pick");
    b.type = "button";
    b.setAttribute("aria-label", t(label));
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    b.append(el("span", "", cur < 0 ? "—" : name(cur)), svg(CHEV, 11, 1.6));
    b.disabled = cur < 0;
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeProtoMenu();
      const ps = cur && !PCTS.includes(cur) ? [...PCTS, cur].sort((x, y) => x - y) : PCTS;
      openProtoMenu(b, [0, ...ps].map((p) => ({ v: String(p), name: name(p), note: "" })), String(cur), (v) => {
        if (Number(v) === cur) return;
        writingPrefs(api("settings/agent-compact-pct", { agent: kind, pct: Number(v) })).then((ns) => {
          prefs = ns;
          renderSettings();
          if (row.isConnected) draw();
        }).catch(settingsErr);
      }, label, "sess-menu", "right");
    };
    val.replaceChildren(b);
  };
  draw();
  // drawn again with the settings, each time they are (renderAgentPrefs)
  const box = document.getElementById("fullContextSegs");
  let placed = false;
  const seen = new MutationObserver(() => {
    if (!row.isConnected && placed) return seen.disconnect();
    placed ||= row.isConnected;
    draw();
  });
  if (box) seen.observe(box, { childList: true });
  return row;
}

// magpie's own rows of an agent's that are seldom changed, under its
// sheet's Advanced (ownFieldsFold), open while set away from their default
const AGENT_PREFS_FOLDED = { codexImagesRow: (s) => !!s.codexImages };

// drawCodexImages: where Codex's own image tool draws (kaitalinq on
// Discord): the ChatGPT accounts, the conversation's provider, or an
// image model; drawn with drawCodexAsync, which app.js imports this for
function drawCodexImages(s) {
  const who = $("#codexImagesRow .who");
  for (const x of who.querySelectorAll(".sub")) x.remove();
  if (s.codexNoDraw) return drawCodexNoTool(s, who);
  who.title = t("Where Codex’s image tool draws; same as the session, on the conversation’s provider when it has an image model, sent as Codex sends it, else on the ChatGPT accounts");
  codexPick(s, "codexImages", "Codex image generation", "codex-images", [
    { value: "", label: t("ChatGPT accounts"), icon: "openai", reset: true },
    { value: "session", label: t(SAME_SESSION), icon: "generic" }], s.imageGenModels || []);
}

// drawCodexNoTool: the row while Codex is signed in to a Free ChatGPT
// account (xiaoxiaofeihh on X). Codex has no image tool there for the pick
// above to steer, so the row says so and offers Magpie Image instead; with
// it on, the row names it and leads to the model it draws with. Turned on
// by this click alone, once the user picked that model: a picture costs
// money (the owner, 12-25).
function drawCodexNoTool(s, who) {
  who.removeAttribute("title");
  const val = $("#codexImagesPick"), libOff = featuresOff.has("library");
  const model = (e) => openSettingsAt(e, "models", "#imageGenRow");
  const button = (name, click, ...parts) => {
    const b = condButton(name);
    b.append(...parts, el("span", "", t(name)));
    b.onclick = click;
    val.replaceChildren(b);
    return b;
  };
  if (s.codexNoDraw === "on") return button("Magpie Image", model, icon("magpie"));
  who.append(el("div", "sub", t("Codex has no image tool of its own on a Free account")));
  // the way to the Library's own switch, or to the Library turned off
  if (libOff || s.codexNoDraw === "off") {
    who.append(...libWay("magpie-image", t("Turn on Magpie Image"), "codex-no-draw"));
    return val.replaceChildren();
  }
  const set = s.imageGen && s.imageGen !== "off" && s.imageGen !== s.imageGenMissing;
  if (!set) return button("Choose an image model…", model);
  const b = button("Turn on Magpie Image", () => {
    b.disabled = true;
    writingPrefs(api("settings/codex-draw", {})).then((ns) => {
      prefs = ns;
      renderSettings();
      status(t("Codex has Magpie Image in new sessions"), "ok", 4000);
    }).catch((err) => { b.disabled = false; settingsErr(err); });
  });
}

// The user's own settings of the agent's (agent.Field.Own: Claude Code's
// permission mode, EricChenChannel on X), seldom changed, so folded under
// Advanced after the sheet's list; written in the agent's own config, never
// taken back when magpie lets go of the agent. The compaction percent
// (compactPctRow) comes first in the same fold.
function ownFieldsFold(list, a) {
  // the action check's switch is in the auto mode model's picker (actioncheck.js)
  const own = (a.own || []).filter((f) => f.key !== "action_check" && (!f.setting || f.setting.advanced));
  const pct = compactPctRow(a);
  // magpie's own rows of the agent's that are seldom changed (Codex's
  // image generation), first in it
  const folded = (agentPrefsOf(a) || []).filter((id) => AGENT_PREFS_FOLDED[id]);
  // its own masking (agentmask.js, rgb_cn on X), which every agent has
  const mask = a.wired && window.agentMaskPref;
  if (!own.length && !pct && !folded.length && !mask) return;
  // built at once where the list is placed already (Details measures its
  // height right after), else once the sheet has placed it
  const build = () => {
    if (!list.parentNode) return;
    // in the list, which may not be in the page yet
    const rows = folded.map((id) => list.querySelector(`:scope > #${id}`) || document.getElementById(id)).filter(Boolean);
    list.parentNode.querySelector(":scope > .own-fields")?.remove();
    const set = !!prefs && folded.some((id) => AGENT_PREFS_FOLDED[id](prefs)) || !!mask && agentMaskSet(a);
    const [fold, inner] = advFold({ cls: "own-fields", inner: "list prefs", open: set });
    inner.append(...rows);
    if (pct) inner.append(pct);
    if (mask) inner.append(agentMaskPref(a));
    for (const f of own) {
      if (f.setting) {
        inner.append(settingRow(a, f));
        continue;
      }
      const label = f.label[0].toUpperCase() + f.label.slice(1);
      const row = el("div", "row pref own-field");
      row.dataset.key = f.key;
      const who = el("div", "who"), val = el("div", "val");
      who.append(el("div", "name", t(label)));
      row.append(who, val);
      const draw = (cur) => {
        // a model (o.ref: Antigravity's flash model) is named as it is
        const opts = [{ v: "", name: "Not set", note: "" }, ...f.options.map((o) => ({ v: o.value, name: o.label || o.value, note: o.note || "", literalName: !!o.ref }))];
        const models = f.options.filter((o) => o.ref).length;
        const known = opts.find((o) => o.v === cur);
        const b = el("button", "sess-pick");
        b.type = "button";
        b.setAttribute("aria-label", t(label));
        b.setAttribute("aria-haspopup", "menu");
        b.setAttribute("aria-expanded", "false");
        b.append(el("span", "", known ? t(known.name) : cur), svg(CHEV, 11, 1.6));
        b.onclick = (e) => {
          e.stopPropagation();
          if (b.classList.contains("open")) return closeProtoMenu();
          openProtoMenu(b, opts, cur, (v) => {
            if (v === cur) return;
            api("set", { agent: a.id, field: f.key, value: v }).then((ns) => {
              state = ns;
              if (row.isConnected) draw(v);
              status(t("Takes effect when {agent} next starts", { agent: a.name }), "ok");
            }, (err) => status(t(err.message), "err"));
          }, label, "sess-menu", "right", false, models > 8 ? "Search models" : "");
        };
        val.replaceChildren(b);
      };
      draw(f.value || "");
      inner.append(row);
    }
    list.after(fold);
  };
  if (list.parentNode) build();
  else queueMicrotask(build);
}

// A setting a plugin's agent declares (agent.settings: FremontDango's
// claude-split, 11-30), drawn as magpie's own rows are: its label and the
// plugin's hint, a toggle or a few choices as segments, more choices in
// the app's menu, text in a field. Nothing in its file shows the default,
// and nothing is written until the user picks.
function settingRow(a, f) {
  const s = f.setting, label = inLang(s.labels, s.label);
  const row = el("div", "row pref ag-setting");
  row.dataset.key = f.key;
  const who = el("div", "who"), val = el("div", "val");
  who.append(el("div", "name", label));
  const hint = inLang(s.hints, s.hint);
  if (hint) who.append(el("div", "sub", hint));
  // one with no file is magpie's own (Orca's Codex as Codex TUI), which
  // the gateway reads on the next request, the agent left running
  if (s.file) who.title = t("Written in {file}: {keys}", { file: s.file, keys: s.path });
  row.append(who, val);
  const write = (v, back) => api("set", { agent: a.id, field: f.key, value: v }).then((ns) => {
    state = ns;
    f.value = v;
    status(s.file ? t("Takes effect when {agent} next starts", { agent: a.name }) : t("Saved"), "ok", s.file ? undefined : 1500);
  }, (err) => { status(t(err.message), "err"); back(); });
  const draw = () => {
    const cur = f.value || s.default;
    const opts = s.type === "toggle" ? [["false", t("Off")], ["true", t("On")]]
      : (s.options || []).map((o) => [o.value, inLang(o.labels, o.label || o.value)]);
    if (s.type === "text") {
      const box = input(f.value || "", s.default);
      box.className = "words";
      box.setAttribute("aria-label", label);
      let was = f.value || "";
      box.onkeydown = (e) => {
        e.stopPropagation();
        if (e.key === "Enter") box.blur();
        else if (e.key === "Escape") { box.value = was; box.blur(); }
      };
      box.onchange = () => {
        const v = box.value.trim();
        if (v === was) return;
        const old = was;
        was = v;
        write(v, () => { was = old; box.value = old; });
      };
      return val.replaceChildren(box);
    }
    // a few short ones side by side, as magpie's own rows have them
    if (opts.length <= 3 && opts.every(([, n]) => n.length <= 16)) {
      const box = segs(opts, cur, (v) => { if (v !== (f.value || s.default)) write(v, draw); });
      box.setAttribute("aria-label", label);
      return val.replaceChildren(box);
    }
    const b = el("button", "sess-pick");
    b.type = "button";
    b.setAttribute("aria-label", label);
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    const known = opts.find(([v]) => v === cur);
    b.append(el("span", "", known ? known[1] : cur), svg(CHEV, 11, 1.6));
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(b, opts.map(([v, name]) => ({ v, name, literalName: true, note: "" })), cur, (v) => {
        if (v === f.value) return;
        write(v, draw).then(() => { if (row.isConnected) draw(); });
      }, label, "sess-menu", "right");
    };
    val.replaceChildren(b);
  };
  draw();
  return row;
}

// compactOwnLines says, under every agent's Long conversations (box), which
// agents have one of their own and so don't follow it, each with a way to
// follow it again. With no Agents page (a gateway in Docker) an agent's own
// row is nowhere to be seen, and Claude Code kept 272K whatever every
// agent's said (zjy040525 on X). Not .compact-held: Codex's own row takes
// those (compactFill).
window.compactOwnLines = function (box, s) {
  box.querySelectorAll(".compact-own").forEach((l) => l.remove());
  for (const [kind, name] of [["codex", "Codex"], ["claude", "Claude Code"], ["grok", "Grok Build CLI"]]) {
    const own = (s.agentCompacts || {})[kind];
    if (!own) continue;
    const what = own.full ? t(own.default ? "Default window" : "Full window") : t("Compact at {n}", { n: contextsText({ "*": own.at || 272000 }).toUpperCase() });
    const line = box.appendChild(el("div", "compact-own", t("{agent} has its own: {what}", { agent: name, what })));
    line.dataset.agent = kind;
    const go = line.appendChild(el("button", "text", t("Follow this one")));
    go.type = "button";
    go.onclick = () => prefWrite(api("settings/agent-compact", { agent: kind, own: false }));
  }
};

// Its own context windows come in the same sheet, last (agentwindow.js),
// drawn with the rest: the sheet is measured right after (#6373).
window.agentCompactFill = function (list, a, ids) {
  if (ids.includes("fullContextRow")) compactFill(list, a);
  if (ids.includes("codexAsyncRow")) asyncAgain();
  for (const f of a.own || []) if (f.setting && !f.setting.advanced) list.append(settingRow(a, f));
  ownFieldsFold(list, a);
  if (a.fields.length) agentWindowFill(list, a);
};

// asyncAtLine: where the background compaction and the normal one start on
// the model Codex runs now (agent.CodexAsyncPointsNow, zhDoveLie on X: at
// 65% of a 1M window the background one waited for 650K while the normal one
// ran at 272K, 20 times in a session). When the background one
// is no sooner, the line says so and offers a share that is, written only
// when pressed. The share is one for every model, so where it would have a
// smaller window compact much earlier, that is said under the button.
const asyncAtLine = function (at, setAsync) {
  const line = el("div", "compact-own codex-async-at"), said = [];
  const n = { model: at.model, async: ctxShort(at.async), normal: ctxShort(at.normal) };
  if (at.model) said.push(at.late ? t("{model}: normal compaction comes first, at {normal}; the background one would only start at {async}", n)
    : t("{model}: background compaction at {async}, normal at {normal}", n));
  if (at.own) said.push(t("Background compaction: Codex's config.toml sets {key}, which comes first", { key: at.own }));
  for (const words of said) line.append(el("div", "", words));
  if (!at.use) return line;
  const use = el("button", "text", t("Use {n}%", { n: at.use }));
  use.onclick = () => setAsync({ on: true, percent: at.use });
  line.lastChild.append(use);
  if (at.small) line.append(el("div", "codex-async-small", t("After the change, a model with a {window} window starts at {at}", { window: ctxShort(at.small), at: ctxShort(at.smallAt) })));
  return line;
};
// what the line was worked out from, as far as this page changes it without
// reading the settings again: Codex's model, and the window and the size to
// compact at set on its provider. An answer under another key is read again
// as Codex's row is drawn, once
let asyncFor;
const asyncKey = () => {
  const model = state?.agents?.find((x) => x.id === "codex")?.fields?.find((f) => f.key === "model")?.value || "";
  const p = providers?.providers?.find((x) => model.startsWith(x.id + "/"));
  return JSON.stringify([model, p?.contexts, p?.compacts]);
};
const asyncAgain = () => {
  if (!prefs?.codexAsyncCompact || prefs !== asyncFor?.s || asyncFor.key === asyncKey()) return;
  asyncFor.key = asyncKey();
  loadSettings().catch(() => {});
};

// drawCodexAsync: Codex's background compaction (#2490), Settings' row
// and Codex's sheet's: [features.async_compaction] and its threshold,
// written where magpie routes Codex (codex_async.go). app.js imports this
// when it draws the row, out of the core script.
window.drawCodexAsync = function (s) {
  if (s !== asyncFor?.s) asyncFor = { s, key: asyncKey() };
  drawCodexImages(s);
  const setAsync = (body) => prefWrite(api("settings/codex-async-compact", body));
  const asyncSegs = segs([["off", t("Off")], ["on", t("On")]], s.codexAsyncCompact ? "on" : "off", (v) => setAsync({ on: v === "on" }));
  const asyncNum = input(s.codexAsyncCompactPercent ? s.codexAsyncCompactPercent + "%" : "", "65%");
  asyncNum.className = "words compact-num";
  asyncNum.hidden = !s.codexAsyncCompact;
  asyncNum.title = t("Background compaction at");
  asyncNum.setAttribute("aria-label", t("Background compaction at"));
  asyncNum.onchange = () => {
    const v = asyncNum.value.trim().replace(/\s*%$/, "");
    const n = v === "" ? 0 : Number(v);
    if (!Number.isInteger(n) || n < 0 || n > 100) return status(t("Background compaction at: {v} is not a percent from 1 to 100", { v: asyncNum.value.trim() }), "err");
    setAsync({ on: true, percent: n });
  };
  const asyncRow = el("div", "compact-at");
  asyncRow.append(asyncSegs, asyncNum);
  // a Codex here before 0.163, or of no known version (codexAsyncHeld)
  const held = s.codexAsyncCompact && s.codexAsyncHeld || [], box = el("div");
  box.append(asyncRow);
  if (s.codexAsyncCompact && s.codexAsyncAt) box.append(asyncAtLine(s.codexAsyncAt, setAsync));
  if (held.length) box.append(el("div", "compact-own codex-async-held", codexHeld(held)));
  // the Codex app's own experiment comes before config.toml in its threads
  // (agent.CodexAsyncApp, LemonFish233 on X); the CLI follows the row
  if (s.codexAsyncCompact && s.codexAsyncApp) box.append(el("div", "compact-own codex-async-app", t("The Codex app can turn background compaction off again with an online experiment of its own; Codex CLI follows this setting.")));
  $("#codexAsyncSegs").replaceChildren(box);
};
