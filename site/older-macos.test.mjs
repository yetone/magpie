// node --test site/: a release whose magpie.app needs a newer macOS says so
// in SHA256SUMS, and the feed gives whoever can't run it the last one before.
// GitHub, the edge cache and R2 are stood in for.
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";
import worker, { macOSNeed } from "./worker.js";
import { bucket, sha } from "./r2stub.mjs";

const line = (least, last) => `# magpie.app needs macOS ${least} or newer; the last for an older macOS is ${last}\n`;
const file = (v) => "magpie-linux-amd64 of " + v;
// what GitHub has, newest first, each with the comment its SHA256SUMS ends in
let GITHUB = [], apiDown = false, gone = new Set();
const store = new Map();
globalThis.caches = {
  default: {
    match: async (req) => (store.has(req.url) ? new Response(store.get(req.url)) : undefined),
    put: async (req, res) => void store.set(req.url, await res.text()),
  },
};
const SIG = "OT7nCVnsnONdQsBC4rfHcpqouwWLfavkbv3FCdPOBjGTBdHTefDVHQdZe8w1T5nOwlvA/S5a2EiI9zC9yOOcBQ==";
const DL = "https://github.com/yetone/magpie-releases/releases/download/";
const gh = (r) => ({ tag_name: "v" + r.v, body: "- notes of " + r.v, html_url: "https://github.com/r/v" + r.v, published_at: "2026-12-30T00:00:00Z", draft: false, prerelease: false, assets: [{ name: "magpie-linux-amd64", size: 7, browser_download_url: DL + `v${r.v}/magpie-linux-amd64` }] });
globalThis.fetch = async (u) => {
  u = String(u);
  const at = u.match(/\/v(\d+\.\d+\.\d+)(\/|$)/);
  const r = at && GITHUB.find((r) => r.v === at[1] && !gone.has(r.v));
  if (u.startsWith("https://api.github.com/")) {
    if (apiDown) return new Response("{}", { status: 403 });
    if (u.endsWith("/releases/latest")) return Response.json(gh(GITHUB[0]));
    if (u.includes("/releases/tags/")) return r ? Response.json(gh(r)) : new Response("{}", { status: 404 });
    return new Response("{}", { status: 404 });
  }
  if (u.startsWith(DL) && r) {
    if (u.endsWith("/SHA256SUMS")) return new Response(`${sha(file(r.v))}  magpie-linux-amd64\n${r.needs || ""}`);
    if (u.endsWith("/SHA256SUMS.sig")) return new Response(SIG + "\n");
    if (u.endsWith("/magpie-linux-amd64")) return new Response(file(r.v));
  }
  if (u.endsWith("/releases/latest")) return new Response(null, { status: 302, headers: { Location: "https://github.com/yetone/magpie-releases/releases/tag/v" + GITHUB[0].v } });
  return new Response("not found", { status: 404 });
};
const ctx = { waitUntil: (p) => p };
const OLD = "Go-http-client/2.0"; // a magpie from before the line was heeded
const NEW = "magpie";
const ask = async (q, agent, env = {}) => {
  const res = await worker.fetch(new Request("https://usemagpie.ai/api/latest" + q, agent ? { headers: { "User-Agent": agent } } : {}), env, ctx);
  return { status: res.status, headers: res.headers, body: await res.json() };
};
const version = async (...a) => (await ask(...a)).body.version;

beforeEach(() => {
  store.clear();
  apiDown = false;
  gone = new Set();
  GITHUB = [{ v: "0.1.30", needs: line("13.0", "0.1.20") }, { v: "0.1.20" }, { v: "0.1.10" }];
});

test("macOSNeed: the line the release run writes, and null for any other", () => {
  const of = (sums) => macOSNeed({ signed: { sums } });
  assert.deepEqual(of("ab  magpie-linux-amd64\n" + line("13.0", "0.1.20")), { least: "13.0", last: "0.1.20" });
  assert.deepEqual(of(line("14", "0.1.20").trim() + "\r\n"), { least: "14", last: "0.1.20" });
  for (const sums of ["", "ab  magpie-linux-amd64\n", line("soon", "0.1.20"), line("13", "the last"), line("13", "0.1.20").replace("# ", ""), "x " + line("13", "0.1.20")]) assert.equal(of(sums), null, sums);
  assert.equal(macOSNeed({}), null);
  assert.equal(macOSNeed(null), null);
});

test("latest: the line is no file of the release, and is handed on in the signed text", async () => {
  const { body } = await ask("", NEW);
  assert.equal(body.version, "0.1.30");
  assert.deepEqual(Object.keys(body.assets), ["magpie-linux-amd64"]);
  assert.ok(body.signed.sums.endsWith(line("13.0", "0.1.20")));
  // by way of github.com alone, where the files are those SHA256SUMS lists
  store.clear();
  apiDown = true;
  const down = await ask("", NEW);
  assert.equal(down.body.version, "0.1.30");
  assert.deepEqual(Object.keys(down.body.assets), ["magpie-linux-amd64"]);
});

test("latest?older: the last release for the macOS before, a step for each", async () => {
  GITHUB = [{ v: "0.1.40", needs: line("14.0", "0.1.30") }, { v: "0.1.30", needs: line("13.0", "0.1.20") }, { v: "0.1.20" }];
  assert.equal(await version("", NEW), "0.1.40");
  const one = await ask("?older=1", NEW);
  assert.equal(one.body.version, "0.1.30");
  assert.equal(one.body.notes, "- notes of 0.1.30");
  assert.equal(one.body.assets["magpie-linux-amd64"].sha256, sha(file("0.1.30")));
  assert.equal(await version("?older=2", NEW), "0.1.20");
  // no release further back: the last there is
  assert.equal(await version("?older=9", NEW), "0.1.20");
  // anything else is no step
  for (const q of ["?older=", "?older=0", "?older=-1", "?older=x", "?older=11"]) assert.equal(await version(q, NEW), "0.1.40", q);
});

test("latest?older: 503, kept by nobody, while the older release can't be read", async () => {
  gone.add("0.1.20");
  const res = await ask("?older=1", NEW);
  assert.equal(res.status, 503);
  assert.equal(res.headers.get("Cache-Control"), "no-store");
  gone.clear();
  assert.equal(await version("?older=1", NEW), "0.1.20");
});

test("latest: a magpie from before the line was heeded gets the last release for every macOS", async () => {
  GITHUB = [{ v: "0.1.40", needs: line("14.0", "0.1.30") }, { v: "0.1.30", needs: line("13.0", "0.1.20") }, { v: "0.1.20" }];
  assert.equal(await version("", OLD), "0.1.20");
  assert.equal(await version("?lang=zh", "Go-http-client/1.1"), "0.1.20");
  // the installer, a browser, and a magpie since get the newest
  for (const agent of [NEW, "curl/8.7.1", "Mozilla/5.0", ""]) assert.equal(await version("", agent), "0.1.40", agent);
  // nothing between may give one the other's
  for (const agent of [NEW, OLD]) assert.equal((await ask("", agent)).headers.get("Vary"), "User-Agent");
});

test("latest: a release that says nothing, or nothing readable, goes to everyone as before", async () => {
  for (const needs of ["", line("soon", "0.1.20"), "# a note\n"]) {
    store.clear();
    GITHUB = [{ v: "0.1.30", needs }, { v: "0.1.20" }];
    for (const agent of [OLD, NEW]) assert.equal(await version("", agent), "0.1.30", needs);
    assert.equal(await version("?older=1", NEW), "0.1.30", needs);
  }
});

test("latest: a magpie from before gets the newest, as before, while the last one can't be read", async () => {
  gone.add("0.1.20");
  const res = await ask("", OLD);
  assert.equal(res.status, 200);
  assert.equal(res.body.version, "0.1.30");
});

test("latest: the older release is known from its SHA256SUMS while GitHub's API says no", async () => {
  apiDown = true;
  const res = await ask("?older=1", NEW);
  assert.equal(res.body.version, "0.1.20");
  assert.equal(res.body.assets["magpie-linux-amd64"].sha256, sha(file("0.1.20")));
  assert.equal(res.headers.get("Cache-Control"), "public, max-age=60");
});

test("r2: the cron keeps the last release for an older macOS beside the newest", async () => {
  const env = { RELEASES: bucket() };
  const pending = [];
  await worker.scheduled({ cron: "*/5 * * * *" }, env, { waitUntil: (p) => void pending.push(p) });
  await Promise.all(pending);
  for (const v of ["0.1.30", "0.1.20"]) {
    const o = env.RELEASES.objs.get(`v${v}/magpie-linux-amd64`);
    assert.ok(o, v);
    assert.equal(new TextDecoder().decode(o.bytes), file(v));
  }
  assert.ok(!env.RELEASES.objs.has("v0.1.10/magpie-linux-amd64"));
  assert.equal((await ask("?older=1", NEW, env)).body.assets["magpie-linux-amd64"].url, "https://usemagpie.ai/files/v0.1.20/magpie-linux-amd64");
});
