// Asks OSV (https://osv.dev) whether a JavaScript library magpie ships, the
// Bun it runs plugins with or the Docker image's uv has a published
// advisory, and nodejs.org whether the image's Node has had a security
// release since, and fails when one has. govulncheck reads Go only: lodash
// 4.17.21 and PapaParse 5.5.2 went to pages for weeks after theirs were
// out, and the image kept Node 24.22.3 for weeks after 24.24.0's sixteen.
// Run by .github/workflows/vuln.yml each day:
//
//	node internal/artifact/libvulns.mjs
//
// To mend a red one, take the version it is fixed in (the npm package's own
// minified file, gzipped into libs/, and its version in libs.go and
// THIRD_PARTY_LICENSES.txt), or the one in bun.go (with bunSums) or the
// Dockerfile. ACCEPTED is for an advisory magpie can't meet.
import fs from "node:fs"
import path from "node:path"
import zlib from "node:zlib"
import { fileURLToPath } from "node:url"

const here = path.dirname(fileURLToPath(import.meta.url))
const root = path.resolve(here, "../..")
const read = (f) => fs.readFileSync(path.join(root, f), "utf8")
const lib = (f) => zlib.gunzipSync(fs.readFileSync(path.join(here, "libs", f + ".gz"))).toString("utf8")

// the npm packages in each of libs.go's files; null is no npm package
const NPM = {
  "chart.js": "chart.js", "d3.js": "d3", "grid.js": "gridjs", "grid.css": "gridjs", "jsx.js": "sucrase",
  "katex.js": "katex", "katex.css": "katex", "lucide.js": "lucide", "lodash.js": "lodash", "mermaid.js": "mermaid",
  "pele.js": null, "marked.js": "marked", "papaparse.js": "papaparse", "react.js": "react", "react-dom.js": "react-dom",
  "recharts.js": "recharts", "tailwind.js": "@twind/cdn", three170: "three", three188: "three",
  "fonts.css": null, "inter.woff2": null, "dm-sans.woff2": null, "space-grotesk.woff2": null,
}

const SAFE_FOR_TEMPLATES = "needs SAFE_FOR_TEMPLATES, which Mermaid doesn't set"
const IN_PLACE = "needs IN_PLACE, which Mermaid doesn't set"
// advisory: [package, why magpie can't meet it]
const ACCEPTED = {
  "GHSA-238p-pmpm-9mq7": ["katex", "needs Object.prototype polluted already, by which time the page is lost; 0.18 draws every formula with other markup"],
  "GHSA-hrxw-jjj6-2g2j": ["dompurify", SAFE_FOR_TEMPLATES],
  "GHSA-qm7q-q8h9-jg8q": ["dompurify", SAFE_FOR_TEMPLATES],
  "GHSA-cg2g-xh64-v4q7": ["dompurify", SAFE_FOR_TEMPLATES],
  "GHSA-55q2-fjhq-7xh7": ["dompurify", IN_PLACE],
  "GHSA-6688-9rhm-gjv2": ["dompurify", IN_PLACE],
  "GHSA-mrv2-3pqr-j5jr": ["dompurify", IN_PLACE],
  "GHSA-c6gr-qvv4-5v3f": ["dompurify", "needs PARSER_MEDIA_TYPE application/xhtml+xml, which Mermaid doesn't set"],
}

const one = (what, text, re) => {
  const all = [...new Set([...text.matchAll(re)].map((m) => m[1]))]
  if (all.length !== 1) throw new Error(`${what}: ${all.length} versions found (${all.join(", ")}), want 1`)
  return all[0]
}

function shipped() {
  const out = new Map()
  const add = (name, version, where, ecosystem = "npm") => out.set(`${ecosystem} ${name}@${version}`, { name, version, where, ecosystem })
  const meta = read("internal/artifact/libs.go").match(/var bundledLibMeta = [^\n]*\n([\s\S]*?)\n}/)?.[1] ?? ""
  const rows = [...meta.matchAll(/^\t"?([\w.-]+)"?:\s+\{"([\d.]+)"/gm)]
  if (rows.length !== meta.split("\n").length) throw new Error(`libs.go: ${rows.length} of ${meta.split("\n").length} libraries read`)
  for (const [, file, version] of rows) {
    if (!(file in NPM)) throw new Error(`libs.go's ${file} has no npm name in libvulns.mjs`)
    if (NPM[file]) add(NPM[file], version, file)
  }
  add("prop-types", one("prop-types", read("internal/artifact/libs.go"), /PropTypes (\d+\.\d+\.\d+)/g), "recharts.js")
  add("dompurify", one("DOMPurify", lib("mermaid.js"), /\.version="(3\.\d+\.\d+)"/g), "mermaid.js")
  add("temml", one("Temml", read("internal/gui/assets/vendor/temml/temml.min.js"), /version:"(\d+\.\d+\.\d+)"/g), "the window")
  for (const [at, p] of Object.entries(JSON.parse(read("site/package-lock.json")).packages))
    if (at) add(p.name ?? at.split("node_modules/").pop(), p.version, "site")
  add("bun", one("Bun", read("internal/plugin/bun.go"), /^const BunVersion = "(\d+\.\d+\.\d+)"/gm), "plugins")
  add("uv", one("uv", read("Dockerfile"), /^FROM ghcr\.io\/astral-sh\/uv:(\d+\.\d+\.\d+) /gm), "the Docker image", "PyPI")
  return [...out.values()]
}

async function ask(url, body) {
  for (let n = 1; ; n++) {
    try {
      const r = await fetch(url, { ...(body && { method: "POST", body: JSON.stringify(body) }), signal: AbortSignal.timeout(20000) })
      if (!r.ok) throw new Error(`${new URL(url).host}: HTTP ${r.status}`)
      return await r.json()
    } catch (e) {
      if (n === 3) throw e
      await new Promise((ok) => setTimeout(ok, 2000 * n))
    }
  }
}

const osv = (url, body) => ask("https://api.osv.dev/v1/" + url, body)

// OSV has no Node; nodejs.org marks each release that mends one
async function nodeBehind() {
  const have = one("Node", read("Dockerfile"), /^FROM node:(\d+\.\d+\.\d+)-/gm)
  const all = await ask("https://nodejs.org/dist/index.json")
  const at = all.findIndex((r) => r.version === "v" + have)
  if (at < 0) throw new Error(`nodejs.org doesn't list Node ${have}`)
  const line = have.split(".")[0]
  // newest first
  const fix = all.slice(0, at).find((r) => r.security && r.version.startsWith(`v${line}.`))
  if (fix) console.log(`node ${have} (the Docker image): ${fix.version} of ${fix.date} is a security release`)
  return fix ? 1 : 0
}

const libs = shipped()
const { results } = await osv("querybatch", { queries: libs.map(({ name, version, ecosystem }) => ({ package: { name, ecosystem }, version })) })
if (results?.length !== libs.length) throw new Error(`osv.dev answered ${results?.length} of ${libs.length}`)
const met = new Set()
let bad = await nodeBehind()
for (const [i, { name, version, where }] of libs.entries())
  for (const { id } of results[i].vulns ?? []) {
    if (ACCEPTED[id]?.[0] === name) {
      met.add(id)
      continue
    }
    bad++
    const d = await osv("vulns/" + id)
    const fixed = (d.affected ?? []).filter((a) => a.package?.name === name).flatMap((a) => a.ranges ?? []).flatMap((r) => r.events).map((e) => e.fixed).filter(Boolean)
    console.log(`${name} ${version} (${where}): ${id} ${d.summary ?? ""}; fixed in ${[...new Set(fixed)].join(", ") || "no version yet"}`)
  }
for (const id of Object.keys(ACCEPTED)) if (!met.has(id)) console.log(`${id} is no longer met: take it out of ACCEPTED`)
console.log(`${libs.length} libraries and Node asked about, ${bad} to mend, ${met.size} accepted`)
if (bad) process.exitCode = 1
