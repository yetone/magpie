// A rule with a :has() on an :is() that holds another :has(), like
// :is(.row.stat, .row:has(> .sub)):has(> .ic) > .who, makes WebKit (the Mac
// app, and WebKitGTK on Linux) slow at putting anything large on the page,
// whatever the rule matches: a list of 5,000 rows took 1.8 s, and 0.4 s with
// the second :has() inside each branch. No stylesheet of the app has one.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");

const assets = path.resolve(__dirname, "../assets");
const sheets = [assets, ...fs.readdirSync(path.join(assets, "plugins")).map((d) => path.join(assets, "plugins", d))]
  .filter((d) => fs.statSync(d).isDirectory())
  .flatMap((d) => fs.readdirSync(d).filter((f) => f.endsWith(".css")).map((f) => path.join(d, f)));

// the compounds of a selector at every depth, each with its own arguments:
// [":is", ".row.stat, .row:has(> .sub)"], [":has", "> .ic"]
function compounds(sel) {
  const out = [];
  let own = [], depth = 0, from = 0, name = "", quote = "";
  for (let i = 0; i < sel.length; i++) {
    const c = sel[i];
    if (quote) { if (c === quote) quote = ""; continue; }
    if (c === '"' || c === "'") { quote = c; continue; }
    if (c === "(") { if (!depth++) { name = sel.slice(0, i).match(/:[\w-]+$/)?.[0] ?? ""; from = i + 1; } continue; }
    if (c === ")") { if (!--depth) { const arg = sel.slice(from, i); own.push([name, arg]); out.push(...compounds(arg)); } continue; }
    if (!depth && /[\s>+~,]/.test(c)) { out.push(own); own = []; }
  }
  out.push(own);
  return out;
}
const nested = (sel) => compounds(sel).some((own) => own.some(([n]) => n === ":has") && own.some(([n, arg]) => n !== ":has" && arg.includes(":has(")));

test("no rule puts :has() on an :is() that holds another", () => {
  assert.ok(nested(":is(.row.stat, .row:has(> .sub)):has(> .ic) > .who"));
  assert.ok(nested("a, .x :not(.b:has(i)):has(> .ic)"));
  assert.ok(!nested(":is(.row.stat:has(> .ic), .row:has(> .sub):has(> .ic)) > .who"));
  assert.ok(!nested(":is(.a:has(b)) > .c:has(d)"));
  assert.ok(sheets.length > 5, "the stylesheets were not found");
  const found = [];
  for (const file of sheets) {
    const css = fs.readFileSync(file, "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
    for (const m of css.matchAll(/(?:^|[{};])([^{};]*:has\([^{};]*)\{/g)) if (nested(m[1].trim())) found.push(path.basename(file) + ": " + m[1].trim());
  }
  assert.deepEqual(found, []);
});
