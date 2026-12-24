// The provider editor's models by maker, the newest first (WJaunita45604
// on X: 供应商的模型里面应该支持默认按厂商分类，并且按模型里的数字从大到小排序).
// Each maker's models stand under its name, a plain small label, makers in
// the order below; one whose maker magpie doesn't know goes under Other,
// last, by the name shown (quentin_hsu on X: 其他里的模型按名称统一排序，上游
// 返回的顺序很乱不好找), as a list is read: case aside, numbers as
// numbers (model-9 before model-10), in the reader's language's
// collation. A list of no maker magpie knows has no Other to read: it
// keeps its day, else the vendor's order (Trae's and Cline's lists put
// theirs first). The maker is the server's (modelJSON.Maker: agent.ModelIcon, the
// logo the agents' pickers draw beside it). A list of one maker has no
// labels. Within a maker the day it came out decides (modelJSON.Released,
// elis_pina on X: 根据模型的推出时间进行排序), the newest first and an
// undated one after every dated one; then the version its name holds,
// compared number by number (5.10 over 5.9, 5 over 4.8): a higher version
// first, a release before its preview, the alias before its dated
// snapshots, a later snapshot first; then the vendor's order. Only the order drawn
// changes: the 24 a vendor's list serves with none picked are still its
// first 24.
// advgroups.js imports it as the Providers page first draws, which an
// editor waits for, and app.js when it draws a provider's models without
// it (they show in the vendor's order for that moment), and an agent's
// model list as it opens (makerGroups); it weighs nothing on the core.
// It also holds a model chip's right-click items (modelActs): its API
// menu (modelAPIPick) and its proxy (modelProxyPick), with its tag, and
// Model settings… on it alone (modelsheet.js).

// proxyName
import "./signsheets.js";

// the makers, in the order their groups go, by the logo the server names
const MAKERS = {
  "claude-color": "Anthropic", openai: "OpenAI", "gemini-color": "Google", "deepseek-color": "DeepSeek", xai: "xAI",
  "qwen-color": "Qwen", kimi: "Moonshot AI", "zhipu-color": "Zhipu", "minimax-color": "MiniMax", "mistral-color": "Mistral",
  mimocode: "Xiaomi", stepfun: "StepFun",
};
const RANK = Object.keys(MAKERS);

// versionOf reads what catalog.FamilyOf reads off a name: its version
// numbers, its snapshot (a date or revision after them) and whether it is
// a preview. A size (70b, a22b, 32k) is no version.
const NUM = /^\d+(?:\.\d+)*$/, TAIL = /^([a-z][a-z.]*?[a-z])(\d+(?:\.\d+)*)$|^([a-z])(\d+(?:\.\d+)*)$/, HEAD = /^(\d+(?:\.\d+)*)([a-z]+)$/;
const SIZE = /^(?:[a-z]?\d+(?:\.\d+)?|\d+x\d+(?:\.\d+)?)[bmkte]$/, PREVIEW = new Set(["preview", "exp", "experimental", "beta", "alpha"]);
const versions = new Map();
function versionOf(name) {
  let f = versions.get(name);
  if (f) return f;
  const w = name.toLowerCase().trim().split(/[-_/:@[\]\s]+/), snap = [];
  f = { v: [], snap: "", pre: false };
  w.forEach((x, i) => { if (/^\d+$/.test(x) && (x.length >= 4 || (x.length >= 2 && x[0] === "0"))) snap[i] = true; });
  // the day after a month (05-20), the month before a year (12-2024)
  w.forEach((x, i) => { if (!snap[i] && /^\d\d$/.test(x) && (snap[i - 1] || /^(?:19|20)\d\d$/.test(w[i + 1] || ""))) snap[i] = true; });
  const add = (s) => f.v.push(...s.split(".").map((n) => parseInt(n, 10) || 0));
  w.forEach((x, i) => {
    let m;
    if (!x || x === "latest") return;
    if (snap[i]) f.snap += (f.snap ? "-" : "") + x;
    else if (PREVIEW.has(x)) f.pre = true;
    else if (NUM.test(x)) add(x);
    else if (SIZE.test(x)) return;
    else if ((m = TAIL.exec(x))) add(m[2] || m[4]);
    else if ((m = HEAD.exec(x))) add(m[1]);
  });
  versions.set(name, f);
  return f;
}

// newer: below 0 when a goes before b
function newer(a, b) {
  for (let i = 0; i < Math.min(a.v.length, b.v.length); i++) if (a.v[i] !== b.v[i]) return b.v[i] - a.v[i];
  if (a.v.length !== b.v.length) return b.v.length - a.v.length;
  if (a.pre !== b.pre) return a.pre ? 1 : -1;
  if (!a.snap !== !b.snap) return a.snap ? 1 : -1;
  return a.snap === b.snap ? 0 : a.snap > b.snap ? -1 : 1;
}

const makerOf = (m) => (RANK.includes(m.maker) ? m.maker : "");

// released: below 0 when a came out after b, one with no day last
const released = (a, b) => (b.released || "").localeCompare(a.released || "");

// byMaker: models by maker, then the newest first; kept, in the order
// they come in (an order the user dragged, which is theirs); Other, when
// labelled, by name
function byMaker(models, kept, labelled) {
  const rank = (m) => (makerOf(m) ? RANK.indexOf(m.maker) : RANK.length);
  // the name shown, else its id, where it says a version
  const ver = (m) => { const a = versionOf(m.name || m.id); return a.v.length || !m.name ? a : versionOf(m.id); };
  // Other's models are different makers': no day or version of one is
  // comparable to another's, so under its label they go by the name shown
  const named = labelled && new Intl.Collator(intlLang(), { numeric: true, sensitivity: "base" });
  const other = (a, b) => (named ? named.compare(a.name || a.id, b.name || b.id) : released(a, b));
  return models.map((m, i) => [m, rank(m), makerOf(m) && ver(m), i]).sort((a, b) => a[1] - b[1] ||
    (kept ? 0 : a[2] ? released(a[0], b[0]) || newer(a[2], b[2]) : other(a[0], b[0])) || a[3] - b[3]).map((x) => x[0]);
}

// newestFirst: models sorted in place, the newest release first, the
// undated after in the order they came (an agent's list by provider)
const newestFirst = (models) => models.sort(released);

// modelOrder: models in the order drawn, and put(chip, model), which
// appends a chip to chips under its maker's label. A Remote magpie's
// routing groups (m.route, as its list said) go first, under Routing
// groups, as its list has them: a group has no maker, and one named like
// a model went under that model's maker (maohy915 on X). Then those a
// server on that computer runs (m.local: its Ollama's), under the
// server's name (m.by), newest first, as the agents' lists draw them.
window.modelOrder = function (models, chips) {
  const key = (m) => (m.route ? "\0" : m.local ? "\x01" + m.by : makerOf(m));
  const many = new Set(models.map(key)).size > 1;
  const run = models.filter((m) => m.local && !m.route).sort((a, b) => (a.by > b.by) - (a.by < b.by) || released(a, b));
  const list = [...models.filter((m) => m.route), ...run, ...byMaker(models.filter((m) => !m.route && !m.local), false, many)];
  let last;
  return {
    list,
    put(c, m) {
      // The compact badge marks large windows; every known window has a tip
      // (the whole window, and the prompt's share when smaller: plugins#2380)
      if (m.context > 0) c.title = [c.title, windowWords(m.whole || m.context, m.context)].filter(Boolean).join("\n");
      const k = key(m);
      if (many && k !== last) chips.append(el("div", "mmaker", k === "\0" ? t(ROUTING_GROUPS) : k[0] === "\x01" ? k.slice(1) : k ? t(MAKERS[k]) : t("Other")));
      last = k;
      chips.append(c);
    },
  };
};

// modelAPIPick: the API a model is asked on (01huadalang), picked from a
// chip's right-click and staged as Model settings stages it
window.modelAPIPick = function (c, p, id, apis, apiNow, draw) {
  const m = p.models.find((x) => x.id === id) || { id };
  const auto = (m.auto || []).map(apiLabel).join(" · ");
  const opts = [{ v: "", name: "Auto", note: auto ? t("As its vendor's list says: {apis}", { apis: auto }) : "Each API the provider has, as it answers" },
    ...apis.map(([k, l, hint]) => ({ v: k, name: l, note: hint }))];
  openProtoMenu(c, opts, apiNow(id), (v) => {
    if (v === apiNow(id)) return;
    const prefs = draft.modelPrefs = draft.modelPrefs || {};
    prefs[id] = prefs[id] || {};
    if (v === (m.api || "")) delete prefs[id].api; else prefs[id].api = v;
    if (!Object.keys(prefs[id]).length) delete prefs[id];
    draw();
    status(v ? t("{model} is asked on {api} once saved", { model: id, api: apiLabel(v) }) : t("{model} is asked as its vendor's list says once saved", { model: id }), "ok");
  }, "API this model is asked on", "model-api-menu");
};

// makerGroups: an agent's model list by maker, as the editor has a
// provider's (elis_pina on X: 给Agent配置模型的那里也加一个分类): a group
// a maker, in the editor's order, named and drawn by its logo, its models
// the newest first, each provider's together where they tie. A group's
// name is its key, apart from any provider's.
function makerGroups(models, kept) {
  const out = [];
  for (const m of byMaker(models, kept, true)) {
    const k = makerOf(m);
    if (out.at(-1)?.key !== k) out.push({ key: k, name: "\0" + k, label: k ? t(MAKERS[k]) : t("Other"), icon: k, models: [] });
    out.at(-1).models.push(m);
  }
  return out;
}
window.makerGroups = makerGroups;

// agentGroups: an agent's model list's groups, the routing groups first:
// by provider, as the list comes (its order), or by maker (makerGroups),
// each group's models the newest first (elis_pina on X), unless ordered:
// orderJoin is an agent's models after a drag in its Order view: the shown
// as dragged, and each of the rest (hidden) right after the last shown of
// its provider (its group: the routing groups as one), else after them
// all, in the order they come, as provider.InOrder lists them once the
// drag is saved. A model ticked next stands where the agent will list it.
window.orderJoin = function (shown, rest) {
  const last = new Map(shown.map((m, i) => [m.group, i])), at = shown.map((m) => [m]), end = [];
  for (const m of rest) (last.has(m.group) ? at[last.get(m.group)] : end).push(m);
  return [...at.flat(), ...end];
};

// an order the user dragged stays theirs, in every group. By maker, a
// server of the user's own (Ollama, another magpie: m.server) keeps its
// models under its name, after the routing groups (maohy915 on X). A
// Remote magpie's routing groups (m.route) are a group of their own in
// both views, named Routing groups · its name, right after the user's own
// routing groups: with the groups, as asked, and named, as they are that
// magpie's groups, its members and rules there, not editable here, and
// two magpies' groups can share a name (maohy915 on X: 我添加远程
// magpie，路由组是混在各模型厂家里的). A group's routes marks it either way.
//
// A Remote magpie's models a server on that computer runs (m.runBy: its
// Ollama's) are a group of their own too, in both views, named the
// server · the Remote's name, as its routing groups are, with the
// server's logo: right after the user's own local servers' groups (the
// last placed of them), else right after that Remote's (maohy915 on X:
// 远程magpie中Ollama的还没有单独列出).
window.agentGroups = function (models, maker, ordered) {
  const groups = [];
  const routes = (m) => m.group === ROUTING_GROUPS || m.route;
  const own = (m) => routes(m) || m.server;
  for (const m of models) {
    if (maker && !own(m)) continue;
    const far = !m.route && m.local && m.runBy;
    const name = m.route ? t(ROUTING_GROUPS) + " · " + m.group : far ? m.runBy + " · " + m.group : m.group;
    let g = groups.find((x) => x.name === name);
    if (!g) groups.push(g = { name, icon: far ? m.runIcon : m.icon, routes: routes(m), local: !!m.local, far: far ? m.group : "", models: [] });
    g.models.push(m);
  }
  const rank = (g) => (g.name === ROUTING_GROUPS ? 0 : g.routes ? 1 : 2);
  groups.sort((x, y) => rank(x) - rank(y));
  const mine = groups.some((g) => g.local && !g.far), put = new Set();
  for (const g of groups.filter((x) => x.far)) {
    groups.splice(groups.indexOf(g), 1);
    const at = groups.findLastIndex((x) => (mine ? x.local && (!x.far || put.has(x)) : x.name === g.far || (x.far === g.far && put.has(x))));
    groups.splice(at < 0 ? groups.length : at + 1, 0, g);
    put.add(g);
  }
  if (!ordered) for (const g of groups) if (!g.routes) newestFirst(g.models);
  if (maker) groups.push(...makerGroups(models.filter((m) => !own(m)), ordered));
  return groups;
};

// modelActs: a model chip's right-click items after Copy model ID, which
// the editor's menu takes from here as it opens (it weighs nothing on the
// core): its full id, the API it is asked on, its image input, its kind,
// and its proxy.
window.modelActs = function (c, p, id, { apis, apiNow, draw, setImages }) {
  const acts = [], decides = decidesModel(p, id), m = p.models.find((x) => x.id === id) || {};
  // the id the gateway takes for it, its provider's id before it, for an
  // agent or app that asks magpie by provider/model (ywxzm03 on X, #9993)
  const full = p.id + "/" + id;
  acts.push({ name: "Copy full ID", icon: COPY_ICON, tip: full, run: () => copy(full, full, null, t("Full ID {model} copied", { model: full })) });
  if (groupsOn()) acts.push(groupAct(c, p, id, draw));
  if (apis.length && (!decides || apiNow(id) === "decide")) {
    const now = apiNow(id);
    acts.push({ name: now ? t("Asked on {api}…", { api: apiLabel(now) }) : t("Asked on: Auto…"), icon: "M2.5 5h11M2.5 11h11M10.5 2.5 13.5 5l-3 2.5M5.5 8.5 2.5 11l3 2.5", tip: t("Pick the API this model is asked on"), run: () => modelAPIPick(c, p, id, apis, apiNow, draw) });
  }
  if (!decides) {
    const x = draft.modelPrefs?.[id];
    const on = x?.ownImages ? !!m.ownImages : x?.images ?? !!m.images;
    acts.push({ name: on ? "Turn off image input" : "Turn on image input", icon: "M2.5 3.5h11v9h-11zM2.5 10.5l3-3 2.5 2.5 2-2 3 3", tip: t("Whether agents are told {id} can see images", { id }), run: () => setImages(id, m, !on) });
  }
  if (p.marksKinds && !decides) acts.push(kindAct(c, p, id, draw));
  const now = modelProxyNow(p, id);
  acts.push({ name: t("Proxy: {proxy}", { proxy: now ? modelProxyName(now) : t("Provider's proxy") }) + "…", icon: "M8 1.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13zM1.5 8h13M8 1.5c-2 2-2 11 0 13M8 1.5c2 2 2 11 0 13", tip: t("Where this model's requests go out, whatever the provider's other models do"), run: () => modelProxyPick(c, p, id, draw) });
  // its own row of Model settings, in their sheet (jwaitq on Discord)
  acts.push({ name: "Model settings…", icon: "M2.5 4.5h11M2.5 11.5h11M5.5 2.5v4M10.5 9.5v4", run: () => editorModels.open(c, id).catch(statusErr) });
  return acts;
};

// groupAct: a model chip's Add to routing group… (Echio233 on X: from the
// provider's list, rather than finding the model again in Routing's
// picker). It lists the routing groups of the user's that can take the
// model (routingGroupsFor, the Routing page's own reading), those that
// have it ticked and off; a pick saves that group as Routing saves an
// added model (routingAddMember), and New routing group… opens Routing's
// editor with it, as Make a routing group of it does. Off while Routing
// or its groups are switched off (Plugins › Built-in).
const GROUP_ICON = "M2.5 2.5h4v4h-4zM9.5 2.5h4v4h-4zM2.5 9.5h4v4h-4zM11.5 9.5v4M9.5 11.5h4";
const groupsOn = () => !!window.routingAddMember && !featuresOff.has("routing") && !featuresOff.has("groups");
function groupAct(c, p, id, draw) {
  const full = p.id + "/" + id;
  return { name: "Add to routing group…", icon: GROUP_ICON, run: () => addToGroup(c, p, id, full, draw).catch(statusErr) };
}
async function addToGroup(c, p, id, full, draw) {
  const got = await window.routingGroupsFor(full);
  if (!got) return status(t("Couldn't read the routing groups"), "err");
  if (!got.offered) return status(t("Pick {model} and save first, then add it to a routing group", { model: id }), "warn");
  const NEW = "\x01new";
  const opts = [...got.groups.map((g) => ({ v: g.id, name: g.name, literalName: true, ticked: g.has, off: g.has })),
    { v: NEW, name: "New routing group…" }];
  // anchored on the chip whose menu it came from, as Asked on… is
  if (!c.isConnected) return;
  openProtoMenu(c, opts, null, async (v, ev) => {
    if (v === NEW) {
      if (mode !== "window") api("window/main?view=groups&newgroup=" + encodeURIComponent(full), {}).catch(statusErr);
      else window.newGroupWith?.(full, "", ev);
      return;
    }
    const g = got.groups.find((x) => x.id === v);
    if (!g || g.has) return;
    if (!(await window.routingAddMember(v, full, t("{model} added to {group}", { model: id, group: g.name })))) return;
    // the editor's own word on groups (In no routing group…) until the
    // providers are read again
    const gs = (p.groups ||= {})[id] ||= [];
    if (!gs.includes("group/" + v)) gs.push("group/" + v);
    draw();
  }, "Add to routing group", "model-group-menu");
}

// modelProxyPick: the way one model's requests go out (rigentei on X: a
// vendor's model only some regions are served), over its provider's:
// the provider's, direct, the proxy in Settings, or a saved proxy; staged
// as Model settings stages it.
function modelProxyPick(c, p, id, draw) {
  const m = p.models.find((x) => x.id === id) || {}, now = modelProxyNow(p, id);
  // what the provider's is, unless its keys or accounts have their own
  const opts = [{ v: "", name: "Provider's proxy", note: Object.keys(p.accountProxies || {}).length ? "" : proxyName(p.proxy || "") },
    { v: "direct", name: "Direct", note: "Through no proxy" },
    { v: "global", name: "Global proxy", note: "Follows the proxy in Settings" },
    ...savedProxyList().map((x) => ({ v: "@" + x.id, name: x.name, literalName: true, note: "" }))];
  if (now && !opts.some((o) => o.v === now)) opts.push({ v: now, name: modelProxyName(now), literalName: true, note: "" });
  openProtoMenu(c, opts, now, (v) => {
    if (v === now) return;
    const prefs = draft.modelPrefs = draft.modelPrefs || {}, x = prefs[id] = prefs[id] || {};
    if (v === (m.proxy || "")) delete x.proxy; else x.proxy = v;
    if (!Object.keys(x).length) delete prefs[id];
    draw();
    draft.onModelPrefs?.();
    status(t("{model} goes through {proxy} once saved", { model: id, proxy: v ? modelProxyName(v) : t("Provider's proxy") }), "ok");
  }, "Proxy", "model-proxy-menu");
}

// the model's proxy, staged or saved: "" for the provider's
function modelProxyNow(p, id) {
  return draft.modelPrefs?.[id]?.proxy ?? p.models.find((x) => x.id === id)?.proxy ?? "";
}
function modelProxyName(v) {
  return v === "global" ? t("Global proxy") : proxyName(v);
}

// modelProxyTag: a model chip's tag while it has a proxy of its own
window.modelProxyTag = function (c, p, id) {
  const v = modelProxyNow(p, id);
  if (!v) return;
  const tag = el("span", "badge mapi-tag mproxy-tag", modelProxyName(v));
  tag.title = t("Proxy: {proxy}", { proxy: modelProxyName(v) }) + "\n" + t("Right-click to change");
  c.append(tag);
};

// mediaActs: a media chip's right-click, as a chat model's has its
// (JonahFu on X: an embedding, rerank, audio or image model had none, to
// test it or copy its id). Test where the provider's test asks that kind
// as the gateway does (provider.tiny: an image drawn, a text embedded or
// ranked, on a provider not an account); a video or audio model has no
// such test, so none is offered. What an image or video model makes,
// where the provider lets the user say (kindAct).
function mediaActs(c, p, id, kind, tag) {
  const acts = [], ed = editorModels?.of === p.id && editorModels.chips?.isConnected && editorModels;
  if (ed?.test && (kind === "image" || (kind === "embedding" || kind === "rerank") && !p.account)) {
    acts.push(ed.noTest ? { name: "Test this model", icon: PLAY_ICON, off: true, why: ed.noTest, run() {} } : { name: "Test this model", icon: PLAY_ICON, run: () => ed.test(id) });
  }
  acts.push({ name: "Copy model ID", icon: COPY_ICON, tip: id, run: () => copy(id, id, null, t("Model ID {model} copied", { model: id })) });
  // it joins a group as a chat model does: Routing's Add a model offers
  // it beside them (cheez_ai on X). A Decisions model's kind is asked by
  // no group
  if (kind !== "decision" && groupsOn()) acts.push(groupAct(c, p, id, () => ed?.draw?.()));
  if (tag) acts.push(kindAct(c, p, id, tag));
  return acts;
}

// mediaRows: a provider editor's Image models and Video models rows, the
// ones of it there are (axelburks on Discord for video), here with
// mediaChips rather than in the core
window.mediaRows = function (p) {
  const rows = [];
  if (p?.drawIds?.length) rows.push(...field(t("Image models"), mediaChips("mchips drawers", p.drawIds, "hiddenDrawers", p, p.drawNames, "image"), p.drawPicks ? t("ChatGPT's image backend picks the GPT Image version itself and doesn't say which; to choose one, use an OpenAI API key") : t("Settings › Models › Images lists the ticked ones. Agents don't chat with these, so they aren't among its models.")));
  if (p?.filmIds?.length) rows.push(...field(t("Video models"), mediaChips("mchips videomakers", p.filmIds, "hiddenVideomakers", p, p.filmNames, "video"), t("Only the ticked ones are offered when making a video. Agents don't chat with these, so they aren't among its models.")));
  return rows;
};

// mediaChips: a provider editor's image or video models (drawIds,
// filmIds), each ticked to be offered, a click unticking it into
// draft[key] (hiddenDrawers, hiddenVideomakers, hiddenApiModels), its
// right-click mediaActs (kind: image, video, embedding, rerank,
// transcription or speech). Here rather than in the
// core: the editor waits for this file (advMod), as for its models' order.
window.mediaChips = function (cls, ids, key, p, names, kind) {
  const chips = el("div", cls);
  draft[key] ||= [...(p[key] || [])];
  const shows = [];
  for (const id of ids) {
    const c = el("button", "mchip pick");
    c.type = "button";
    const n = names?.[id];
    c.append(el("span", "", n || id));
    if (n) c.title = id;
    const show = () => { const on = !draft[key].includes(id); c.classList.toggle("on", on); c.setAttribute("aria-pressed", on); };
    c.onclick = () => {
      draft[key] = draft[key].includes(id) ? draft[key].filter((x) => x !== id) : [...draft[key], id];
      show();
    };
    show();
    shows.push(show);
    // its right-click says what it makes, as a chat model's does: a
    // video model its id doesn't name sat among the image models with
    // no way to move it (iceloon on X)
    const tag = p.marksKinds && (() => kindTag(c, modelKindNow(p, id)));
    if (tag) tag();
    c.oncontextmenu = (e) => {
      e.preventDefault();
      const again = agentMenu?.anchor === c || protoMenu?.anchor === c;
      closeAgentMenu(); closeProtoMenu();
      again || openRowMenu(c, mediaActs(c, p, id, kind, tag), { x: e.clientX, y: e.clientY });
    };
    chips.append(c);
  }
  if (ids.length < 2) return chips;
  // every one ticked or none, as the chat models' (jimlee0824v2 on X:
  // ~35 image models unticked one by one)
  const box = el("div", "models"), bulk = el("div", "mbulk");
  const set = (off) => { draft[key] = [...draft[key].filter((x) => !ids.includes(x)), ...off]; shows.forEach((f) => f()); };
  const allOn = el("button", "text action", t("Select all"));
  allOn.type = "button";
  allOn.onclick = () => set([]);
  const allOff = el("button", "text action", t("Select none"));
  allOff.type = "button";
  allOff.onclick = () => set(ids);
  bulk.append(allOn, allOff);
  box.append(bulk, chips);
  return box;
};

// mediaHidden: what an editor's Save sends of the models unticked in
// mediaChips, each kind as the draft holds it. Here, with mediaChips,
// rather than spelled out in each of the core's two save bodies; and
// the Decisions models added by hand (retrievalrows.js)
window.mediaHidden = (d) => ({ hiddenDrawers: d.hiddenDrawers, hiddenVideomakers: d.hiddenVideomakers, hiddenApiModels: d.hiddenApiModels, decisionIds: d.decisionIds });

// the status said once a kind is staged (kindAct)
const KIND_SAVED = { image: "{model} draws images once saved", video: "{model} makes videos once saved", speech: "{model} speaks once saved", transcription: "{model} transcribes once saved" };

// kindAct: the right-click menu's Makes… for p's model id, staged in
// draft.modelPrefs; redraw shows what was staged
function kindAct(c, p, id, redraw) {
  const k = modelKindNow(p, id);
  return { name: k ? t("Makes: {kind}…", { kind: t(KIND_NAMES[k]) }) : t("Makes: Auto…"), icon: "M2.5 4h11v8h-11zM6.5 6.25v3.5L9.5 8z", tip: t("Say what this model makes, when the provider's model list doesn't"), run: () => openProtoMenu(c, [{ v: "", name: "Auto", note: "As its vendor's model list and its name say" },
    { v: "image", name: "Image model", note: "Draws at the provider's images API (/images/generations), listed under Image generation" },
    { v: "video", name: "Video model", note: "Makes videos at the provider's videos API (POST /videos, then GET /videos/<id>)" },
    { v: "speech", name: "Speech model", note: "Speaks at the provider's /audio/speech API, listed under Text to speech" },
    { v: "transcription", name: "Transcription model", note: "Transcribes at the provider's /audio/transcriptions API, listed under Speech to text" }], k, (v) => {
    if (v == k) return;
    const P = draft.modelPrefs ||= {}, x = P[id] ||= {};
    if (v == savedModelKind(p, id)) delete x.kind; else x.kind = v;
    if (!Object.keys(x).length) delete P[id];
    redraw();
    status(t(KIND_SAVED[v] || "{model} makes what its vendor's list says once saved", { model: id }), "ok");
  }, "What this model makes", "model-kind-menu") };
}
