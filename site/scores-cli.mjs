// Writes the model scores magpie ships with (scores.mjs):
//
//   node site/scores-cli.mjs internal/catalog/bundled/scores.json
import { writeFileSync } from "node:fs";
import { build, fetchRows, patient } from "./scores.mjs";

const to = process.argv[2];
if (!to) {
  console.error("usage: node site/scores-cli.mjs <file>");
  process.exit(2);
}
const t = build(await fetchRows(patient(fetch)));
// a model a line, so a refresh reads as a diff
const { models, ...head } = t;
const lines = Object.entries(models).map(([n, m]) => `  ${JSON.stringify(n)}: ${JSON.stringify(m)}`);
writeFileSync(to, JSON.stringify(head, null, 1).replace(/\n}$/, "") + `,\n "models": {\n${lines.join(",\n")}\n }\n}\n`);
console.log(`${lines.length} models, published ${t.published}`, JSON.stringify(t.lines));
