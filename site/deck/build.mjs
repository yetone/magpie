// Bundles the deck (deck/main.js and the three it imports) into
// public/deck.js, minified, under a line naming the hash of what it was
// built from: deck.test.mjs fails when deck/ or three changed since.
//   cd site && npm ci && bun deck/build.mjs
import { createHash } from "node:crypto";
import { readFileSync, readdirSync, writeFileSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
export function sourceHash() {
  const h = createHash("sha256");
  for (const f of readdirSync(here).filter((f) => f.endsWith(".js")).sort()) h.update(f + "\n" + readFileSync(join(here, f)) + "\n");
  h.update("three@" + JSON.parse(readFileSync(join(here, "../package.json"))).devDependencies.three);
  return h.digest("hex").slice(0, 16);
}

if (import.meta.main) {
  const got = await Bun.build({ entrypoints: [join(here, "main.js")], minify: true, target: "browser", format: "esm" });
  if (!got.success) { for (const m of got.logs) console.error(m); process.exit(1); }
  const code = await got.outputs[0].text();
  const out = `// usemagpie.ai/cards, built by site/deck/build.mjs from deck/ (source ${sourceHash()}); three.js, MIT, (c) 2010-2026 three.js authors\n${code}`;
  writeFileSync(join(here, "../public/deck.js"), out);
  console.log("public/deck.js", out.length, "bytes");
}
