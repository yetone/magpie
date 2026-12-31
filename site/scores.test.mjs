// node --test site/: the model scores made from Arena's boards. Hugging
// Face, the KV namespace and the edge cache are stood in for.
import { test } from "node:test";
import assert from "node:assert/strict";
import { build, fetchRows, keep, line, modelName, patient, table } from "./scores.mjs";
import worker from "./worker.js";

const DAY = "2026-12-29", HOUR = 3600e3;
// n models a board, "Model i" at i on each: 300 on the text board, the last
// 100 of them on the web-dev board too, the last 50 on the agent board
const row = (model_name, category, field, v) => ({ model_name, category, [field]: v, leaderboard_publish_date: DAY });
const from = (at) => Array.from({ length: 300 - at }, (_, i) => at + i);
const boards = () => ({
  agent: ["overall", "code", "chat"].flatMap((c) => from(250).map((i) => row(`Model ${i}`, c, "index_score", 4 * i))),
  webdev: from(200).map((i) => row(`Model ${i}`, "webdev", "rating", 1000 + 2 * i)),
  text: ["coding", "overall"].flatMap((c) => from(0).map((i) => row(`Model ${i}`, c, "rating", 1000 + i))),
});

test("scores: a model's name is without what it was run with", () => {
  assert.equal(modelName("Claude Opus 4.5 (High, 32K, 20251101)"), "Claude Opus 4.5");
  assert.equal(modelName("GPT-6 Sol (xhigh) (codex)"), "GPT-6 Sol");
  assert.equal(modelName("DeepSeek-V4-Pro"), "DeepSeek-V4-Pro");
});

test("scores: each model from the best board that has it, all on the agent board's scale", () => {
  const rows = boards();
  // two efforts of one model: its best is what it can do
  rows.agent.push(row("Model 299 (High)", "code", "index_score", 1300));
  const t = build(rows);
  assert.equal(t.published, DAY);
  assert.match(t.license, /CC BY 4\.0/);
  assert.deepEqual(t.models["Model 299"], { overall: 1196, code: 1300, chat: 1196 });
  // 4 a point of i on the agent board, so 2 a point of web-dev rating and 4
  // of text: the same model scores what the agent board would have given it
  assert.equal(t.models["Model 210"].by, "webdev");
  assert.equal(t.models["Model 210"].overall, 840);
  assert.equal(t.models["Model 160"].by, "text");
  assert.equal(t.models["Model 160"].overall, 640);
  // never further under the agent board's worst than 400
  assert.equal(t.models["Model 0"].overall, 600);
  assert.equal(t.lines.webdev.overall.models, 50);
});

test("scores: boards that don't agree, or came back short, are not used", () => {
  const x = new Map(from(200).map((i) => [`Model ${i}`, i]));
  assert.equal(line(x, new Map([...x].map(([n, v]) => [n, -v]))), null, "the other way round");
  assert.equal(line(x, new Map([...x].slice(0, 20))), null, "20 models in common");
  const cut = boards();
  cut.text = cut.text.slice(0, 100);
  assert.throws(() => build(cut), /text\/coding has 100 models/);
});

// hf answers the pages of rows as Hugging Face's datasets server does.
const hf = (rows, broken = () => false) => async (u) => {
  const q = new URL(u).searchParams;
  const board = { agent_capability: "agent", webdev: "webdev", text_style_control: "text" }[q.get("config")];
  const all = rows[board].filter((r) => q.get("where") === `"category"='${r.category}'`);
  const at = +q.get("offset");
  if (broken(board, at)) return new Response("busy", { status: 429 });
  return Response.json({ rows: all.slice(at, at + +q.get("length")).map((r) => ({ row: r })), num_rows_total: all.length, partial: false });
};

test("scores: every page is read, and one that fails fails the whole", async () => {
  const rows = boards();
  const got = await fetchRows(hf(rows));
  for (const b of Object.keys(rows)) assert.equal(got[b].length, rows[b].length, b);
  await assert.rejects(fetchRows(hf(rows, (b, at) => b === "text" && at === 200)), /text_style_control\/coding at 200: 429/);
});

test("scores: a busy server is asked again, five times at most", async () => {
  let asked = 0;
  const twice = patient(async () => new Response("", { status: ++asked < 3 ? 429 : 200 }), 0);
  assert.equal((await twice("u")).status, 200);
  assert.equal(asked, 3);
  asked = 0;
  assert.equal((await patient(async () => (asked++, new Response("", { status: 503 })), 0)("u")).status, 503);
  assert.equal(asked, 6);
});

const kv = (o = {}) => ({ o, get: async (k) => (o[k] ? JSON.parse(o[k]) : null), put: async (k, v) => void (o[k] = v) });

test("scores: made once a day; a failure keeps the table and is tried again in an hour", async () => {
  const env = { LEDGER: kv() }, t0 = Date.parse("2026-12-30T00:00:00Z");
  assert.equal(await table(env), null);
  assert.equal(await keep(env, t0, hf(boards())), true);
  const first = await table(env);
  assert.equal(Object.keys(first.models).length, 300);
  const never = async () => assert.fail("asked");
  assert.equal(await keep(env, t0 + 23 * HOUR, never), false);
  await assert.rejects(keep(env, t0 + 24 * HOUR, hf(boards(), () => true)), /429/);
  assert.deepEqual(await table(env), first, "the table before stands");
  assert.equal(await keep(env, t0 + 24.5 * HOUR, never), false);
  assert.equal(await keep(env, t0 + 25 * HOUR, hf(boards())), true);
});

test("/api/scores: the table the quarter-hour cron made, 503 before it", async () => {
  const was = globalThis.fetch, ask = hf(boards());
  globalThis.fetch = async (u) => (String(u).startsWith("https://datasets-server.huggingface.co/") ? ask(u) : new Response("", { status: 404 }));
  try {
    const env = { LEDGER: kv() }, pending = [];
    const ctx = { waitUntil: (p) => void pending.push(Promise.resolve(p).catch(() => {})) };
    const get = () => worker.fetch(new Request("https://usemagpie.ai/api/scores"), env, ctx);
    const none = await get();
    assert.equal(none.status, 503);
    assert.equal(none.headers.get("Cache-Control"), "no-store");
    await worker.scheduled({ cron: "*/15 * * * *" }, env, ctx).catch(() => {});
    await Promise.all(pending);
    const res = await get();
    assert.equal(res.status, 200);
    assert.equal(res.headers.get("Cache-Control"), "public, max-age=3600");
    assert.equal((await res.json()).models["Model 299"].overall, 1196);
  } finally {
    globalThis.fetch = was;
  }
});
