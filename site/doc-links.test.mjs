// A link from one docs page to another opens a page: /docs/zh/sync, not
// /zh/docs/sync, which answered 404 (v0.1.7657). /docs alone is the worker's.
import assert from "node:assert/strict";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { test } from "node:test";

const pub = new URL("./public/", import.meta.url);

test("every docs link in the docs opens a page", () => {
  const dead = [];
  let seen = 0;
  for (const dir of ["docs/", "docs/zh/", "docs/ja/"]) {
    for (const f of readdirSync(new URL(dir, pub)).filter((f) => f.endsWith(".html"))) {
      for (const [, to] of readFileSync(new URL(dir + f, pub), "utf8").matchAll(/href="\/((?:(?:zh|ja)\/)?docs\/[^"#?]+)/g)) {
        seen++;
        const p = to.replace(/\/$/, "");
        if (![p, `${p}.html`, `${p}/index.html`].some((x) => /\.\w+$/.test(x) && existsSync(new URL(x, pub)))) dead.push(`${dir}${f}: /${to}`);
      }
    }
  }
  assert.ok(seen > 100, `the docs' links were found: ${seen}`);
  assert.deepEqual([...new Set(dead)], []);
});
