import test from "node:test";
import assert from "node:assert/strict";
import { api as shareAPI, content as shareContent, typeOf, CONTENT } from "./shares.js";
import { api as liveAPI, live } from "./live.js";
import { d1 } from "./d1stub.mjs";
import { bucket } from "./r2stub.mjs";
import { namespace } from "./livestub.mjs";

function makeEnv() {
  const env = {
    SHARES_DB: d1(),
    SHARES: bucket(),
    LIVE: namespace(),
    LIVE_KEY: "test-live-secret-key-phase18",
  };
  const waits = [];
  const ctx = { waitUntil: (p) => waits.push(p) };
  return { env, ctx };
}

test("Phase 18: share serves transpiled .tsx/.jsx/.ts and bundled _libs/ with JS MIME type, and reads-only share is live", async () => {
  assert.equal(typeOf("app.tsx"), "text/javascript; charset=utf-8");
  assert.equal(typeOf("comp.jsx"), "text/javascript; charset=utf-8");
  assert.equal(typeOf("util.ts"), "text/javascript; charset=utf-8");
  assert.equal(live({ reads: { sources: { catalog: "abcdefghijklmnop" } } }), true);

  const s = makeEnv();
  const f = new FormData();
  f.set("meta", JSON.stringify({
    title: "Bundled React Share",
    description: "desc",
    files: ["index.html", "app.tsx", "_libs/react.js"],
    capabilities: { reads: { sources: { catalog: "abcdefghijklmnop" } } },
  }));
  f.set("0", new Blob(['<!doctype html><script src="./_libs/react.js"></script><script src="./app.tsx"></script>']));
  f.set("1", new Blob(['console.log("compiled tsx");']));
  f.set("2", new Blob(['window.React = {};']));

  const res = await shareAPI(new Request("https://magpieusercontent.com/api/shares", {
    method: "POST",
    headers: { "CF-Connecting-IP": "198.51.100.18" },
    body: f,
  }), s.env, s.ctx);
  assert.equal(res.status, 201, await res.clone().text());
  const sh = await res.json();

  // Verify bundled _libs/react.js and transpiled app.tsx are served cleanly with JS content-type.
  const rLib = await shareContent(new Request(`https://${CONTENT}/${sh.id}/1/_libs/react.js`, { headers: { "Sec-Fetch-Dest": "script" } }), s.env);
  assert.equal(rLib.status, 200);
  assert.match(rLib.headers.get("Content-Type") || "", /^text\/javascript/);
  assert.match(await rLib.text(), /window\.React/);

  const rTsx = await shareContent(new Request(`https://${CONTENT}/${sh.id}/1/app.tsx`, { headers: { "Sec-Fetch-Dest": "script" } }), s.env);
  assert.equal(rTsx.status, 200);
  assert.match(rTsx.headers.get("Content-Type") || "", /^text\/javascript/);
  assert.match(await rTsx.text(), /compiled tsx/);

  // Verify a reads-only share obtains a live session carrying caps.reads.
  const sessRes = await liveAPI(new Request(`https://magpieusercontent.com/api/shares/${sh.id}/session`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  }), s.env, s.ctx);
  assert.equal(sessRes.status, 200, await sessRes.clone().text());
  const sess = await sessRes.json();
  assert.equal(sess.caps.reads.sources.catalog, "abcdefghijklmnop");
  assert.equal(sess.socket, true);
});
