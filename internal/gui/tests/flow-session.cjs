// A session of a dynamic routing group, made up, for the Model flow sheet's
// tests (routing-flow.test.cjs): five tasks over an afternoon, on five
// models, with a failed try, a loop, subagents, a compaction and one request
// still under way.
const fs = require("node:fs/promises");
const path = require("node:path");

const MODELS = {
  flash: { provider: "google", name: "Google", model: "gemini-3.5-flash", icon: "gemini-color", tier: "fast" },
  kimi: { provider: "kimi", name: "Kimi Code", model: "kimi-k3", icon: "kimi", tier: "workhorse" },
  sonnet: { provider: "claude", name: "Claude", model: "claude-sonnet-5-6", icon: "claude-color", tier: "workhorse" },
  opus: { provider: "claude", name: "Claude", model: "claude-opus-5-6", icon: "claude-color", tier: "frontier" },
  gpt: { provider: "codex", name: "ChatGPT", model: "gpt-6.3-astra", icon: "openai", tier: "frontier" },
};
const GROUP = { id: "auto", ref: "group/autopilot", name: "Autopilot", routing: "dynamic", members: [] };
const seat = (k) => ({ id: MODELS[k].provider, provider: MODELS[k].provider, name: MODELS[k].name, icon: MODELS[k].icon, who: "dev@example.com", kind: "account", model: MODELS[k].model });

// what a turn's pick won against, as its decision keeps it: the model and its
// scores, best first
const cand = (k, total, quality, speed, cost, health = .9, cache = 0) => ({ model: MODELS[k].provider + "/" + MODELS[k].model, tier: MODELS[k].tier, total, quality, speed, cost, health, cache });

// session makes its requests, the last of them begun seconds ago
function session(now, { turns = 5, live = true, id = "s-1", first = 1, title = "Fix the flaky upload queue" } = {}) {
  const out = [];
  let at = 0, turn = 0, was = "";
  const put = (k, ms, o = {}) => {
    const m = MODELS[k], ttft = o.ttft ?? Math.min(ms * .3, 1400), text = o.text ?? ttft + (o.think || 0);
    const tries = [];
    let from = at;
    if (o.fail) {
      const f = MODELS[o.fail.on];
      tries.push({ id: f.provider, model: f.model, start: from, ms: o.fail.ms, done: true, status: 429, fail: "rate" });
      from += o.fail.ms + 60;
    }
    const open = o.live;
    tries.push({ id: m.provider, model: m.model, effort: o.effort || "", start: from, ms: open ? 0 : ms, done: !open, status: open ? 0 : 200, ttft: open && !o.ttft ? 0 : ttft, firstText: open ? 0 : text, firstReasoning: o.think ? ttft : 0, served: "" });
    const side = o.phase && o.phase.startsWith("offload_");
    const r = {
      id: first + out.length, time: at, agent: "codex", session: id, sessionTitle: title, model: GROUP.ref, group: GROUP, provider: m.provider, kind: o.kind || "",
      sub: o.sub || "", subagentId: o.sub || "", done: !open, status: open ? 0 : 200, ms: open ? 0 : from - at + ms, ttft: from - at + ttft,
      tokens: o.tokens || Math.round(9000 + at / 900), out: Math.round(ms / 9), reasoning: o.think ? Math.round(o.think / 11) : 0,
      usage: open ? null : [{ provider: m.provider, model: m.model, in: 1200, cache_read: Math.round(7000 + at / 900), cache_write: 300, out: Math.round(ms / 9) }],
      cost: open ? 0 : ms * (m.tier === "frontier" ? .000012 : m.tier === "workhorse" ? .000004 : .0000008), priced: !open, unpriced: 0,
      order: [seat(k), ...(o.fail ? [seat(o.fail.on)] : [])], tries,
      affinity: { mode: "turn", turn: "t" + turn, within: !o.begins },
      dynamic: { goal: "balanced", floor: "fast", phase: o.phase || (o.begins ? "main" : "within_turn"), task: o.task || "", difficulty: o.difficulty || 0, targetTier: m.tier, pickedTier: m.tier, pickedModel: m.provider + "/" + m.model, pickedEffort: o.effort || "", escalated: !!o.up, escalateWhy: o.up || "", classifierBy: o.begins ? "google/gemini-3.5-flash" : "", classifierMs: o.begins ? 180 : 0, top: o.top || [], ...o.says },
    };
    if (!side) r.moved = was && was !== k ? { to: m.provider, why: "dynamic" } : undefined;
    if (!side) was = k;
    out.push(r);
    // one beside the conversation doesn't hold it up
    if (!side) at = from + ms + (o.then ?? 700);
    return r;
  };
  const begin = () => turn++;
  const TASKS = [
    () => { begin(); put("flash", 3200, { begins: true, task: "qa", difficulty: .4, top: [cand("flash", .88, .9, .95, .9), cand("kimi", .79, .88, .7, .6), cand("opus", .61, .7, .5, .1)] }); at += 84e3; },
    () => {
      begin();
      put("sonnet", 9200, { begins: true, task: "debug", difficulty: 1.6, effort: "medium", think: 2600, top: [cand("sonnet", .81, .95, .6, .5), cand("kimi", .8, .9, .6, .7)] });
      put("sonnet", 6400, { think: 900 });
      put("flash", 5200, { phase: "offload_subagent", sub: "explore-1" });
      put("flash", 7400, { phase: "offload_subagent", sub: "explore-2" });
      put("sonnet", 8800, { think: 1800 });
      put("sonnet", 5100);
      put("opus", 21000, { up: "loop", task: "debug", difficulty: 2.4, effort: "high", think: 9800 });
      put("opus", 12400, { effort: "high", think: 3100 });
      put("opus", 9000, { effort: "high" });
      at += 43 * 60e3;
    },
    () => {
      begin();
      put("kimi", 8200, { begins: true, task: "coding", difficulty: 1.3, think: 1200, top: [cand("kimi", .84, .9, .6, .7), cand("sonnet", .84, .91, .61, .69)] });
      put("kimi", 11600, { think: 2200 });
      put("kimi", 7900);
      put("flash", 9800, { phase: "offload_compact", kind: "compaction" });
      put("kimi", 13400, { think: 2900 });
      at += 6 * 60e3;
    },
    () => {
      begin();
      put("gpt", 26000, { begins: true, task: "architecture", difficulty: 2.8, effort: "xhigh", think: 12600, fail: { on: "opus", ms: 1900 }, top: [cand("opus", .78, .97, .5, .1), cand("gpt", .74, .95, .4, .2)], says: { pickedModel: "claude/claude-opus-5-6" } });
      put("gpt", 14800, { effort: "xhigh", think: 5200 });
      put("gpt", 9100, { effort: "xhigh" });
      at += 2.4 * 3600e3;
    },
    () => {
      begin();
      put("sonnet", 7600, { begins: true, task: "refactor", difficulty: 1.5, think: 1500 });
      put("sonnet", 9900, { think: 2400 });
      if (live) put("sonnet", 0, { live: true, ttft: 1100, think: 1 });
    },
  ];
  for (let i = 0; i < turns; i++) TASKS[i % TASKS.length]();
  // on the wall clock: the last one began 6 seconds ago, or a minute ago
  const last = out[out.length - 1].time, zero = now - last - (live ? 6000 : 60e3), iso = (n) => new Date(zero + n).toISOString();
  for (const r of out) {
    r.time = iso(r.time);
    for (const tr of r.tries) tr.start = iso(tr.start);
  }
  return out;
}

// beside is another agent's request on a route of its own, under way: with
// two routes on the stage, each has a heading
const beside = (now) => ({
  id: 900, seq: 900, time: new Date(now - 2000).toISOString(), agent: "pi", session: "p-1", sessionTitle: "Say hello", model: "codex/gpt-6.3-astra", provider: "codex", done: false,
  order: [seat("gpt")], tries: [{ id: "codex", model: "gpt-6.3-astra", start: new Date(now - 1990).toISOString(), done: false }],
});

const assets = path.resolve(process.env.ASSET_DIR || path.resolve(__dirname, "../assets"));
const TYPES = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" };

// serve answers the page: live is what the trace has, whole what the
// session-trace of a session is, by its id
function serve({ lang = "en", theme = "light", live, whole, now, asked = [], feed }) {
  const ids = Object.values(MODELS).map((m) => m.provider + "/" + m.model);
  const prov = (k) => ({ id: MODELS[k].provider, name: MODELS[k].name, icon: MODELS[k].icon, chat: "https://" + MODELS[k].provider + ".example.com/v1", responses: "", anthropic: "", catalog: "", models: [], agents: [], fallback: [], headers: {}, routing: "", key: { set: true, masked: "sk-…aaa" }, balanceToken: { takes: false, set: false }, proxy: "" });
  const providers = { providers: ["flash", "kimi", "opus", "gpt"].map(prov), presets: [], excluded: [], gateway: { running: true, window: true } };
  const groups = [{ id: "auto", name: "Autopilot", routing: "dynamic", members: ids, ready: true, memberInfo: ids.map((id) => ({ id, ready: true })), offers: [], shared: [], dynamic: { goal: "balanced", floor: "fast" } }];
  let sent = 0;
  return async (route) => {
    const url = new URL(route.request().url()), json = (data) => route.fulfill({ json: data });
    const p = url.pathname;
    if (p === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (p === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (p === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }, { id: "pi", name: "Pi", path: "/test/pi.json", fields: [] }], profiles: [], settings: { lang, theme } });
    if (p === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) {
        const next = feed && await feed();
        if (!next) return new Promise(() => {}); // nothing more comes
        return json({ mine: true, now: new Date().toISOString(), seq: 1000 + ++sent, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: next });
      }
      return json({ mine: true, now: new Date(now).toISOString(), seq: 1, totals: { requests: live.length, rerouted: 0, errors: 0 }, routes: live });
    }
    if (p === "/api/gateway/session-trace") {
      asked.push(url.search);
      const got = whole[url.searchParams.get("session") || url.searchParams.get("conv")];
      return got ? json({ routes: got, cut: false }) : json({ routes: [], cut: false });
    }
    if (p === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (p === "/api/groups") return json({ models: ids.map((id) => ({ id, name: id.split("/")[1], providerName: id.split("/")[0], icon: "generic" })), groups, pools: [], deciders: [], decisions: [] });
    if (p === "/api/providers") return json(providers);
    if (p === "/api/plugins") return json({ plugins: [] });
    if (p.startsWith("/api/")) return json(route.request().method() === "POST" ? providers : {});
    const file = path.join(assets, p === "/" ? "index.html" : p);
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType: TYPES[path.extname(file)] });
  };
}

module.exports = { MODELS, GROUP, cand, session, beside, serve };
