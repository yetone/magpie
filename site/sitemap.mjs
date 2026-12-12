// sitemap.mjs builds public/sitemap.xml: the home page in each language
// and every docs page, each docs page with the day it last changed
// (<lastmod>), so Google and Bing go back to the pages that did instead
// of reading all of them again. sitemap-dates.tsv keeps, for each docs
// page, the day and the sha256 it had then; a page whose sha differs gets
// today. docs-index.mjs writes it with the other files built from the
// docs, so `node llms-full.mjs` or `node search-index.mjs` runs it, and a
// test fails while the committed sitemap differs from what this builds.
// The home pages carry no lastmod: they change with index.html and
// i18n.js, which every site change touches, and crawlers read them daily.
import { createHash } from "node:crypto";
import { readFile, readdir } from "node:fs/promises";

const pub = new URL("./public/", import.meta.url);
export const DATES = new URL("./sitemap-dates.tsv", import.meta.url);
const SITE = "https://usemagpie.ai/";

// pages are the docs pages under public/, in the sitemap's order
async function pages() {
  const names = [];
  for (const dir of ["docs/", "docs/zh/", "docs/ja/"]) {
    const files = (await readdir(new URL(dir, pub))).filter((f) => f.endsWith(".html")).sort();
    for (const f of files) names.push(dir + f);
  }
  return names;
}

// readDates is sitemap-dates.tsv as path -> {day, sha}; a missing file is
// none known, so every page starts at today
export async function readDates() {
  let text = "";
  try {
    text = await readFile(DATES, "utf8");
  } catch (e) {
    if (e.code !== "ENOENT") throw e;
  }
  const out = new Map();
  for (const line of text.split("\n")) {
    if (!line) continue;
    const [path, day, sha] = line.split("\t");
    if (!/^\d{4}-\d{2}-\d{2}$/.test(day) || !/^[0-9a-f]{64}$/.test(sha)) throw new Error(`sitemap-dates.tsv: bad line ${JSON.stringify(line)}`);
    out.set(path, { day, sha });
  }
  return out;
}

// build gives the sitemap's XML and the dates file's text. today is the
// day a changed or new page is stamped with (UTC, YYYY-MM-DD).
export async function build(today = new Date().toISOString().slice(0, 10)) {
  const known = await readDates();
  // the home pages are the ones index.html names as its own languages
  // (importing i18n.js for them makes node warn on every run)
  const home = await readFile(new URL("index.html", pub), "utf8");
  const urls = [];
  for (const [, u] of home.matchAll(/<link rel="alternate" hreflang="(?!x-default)[^"]+" href="([^"]+)">/g)) urls.push(`<url><loc>${u}</loc></url>`);
  const dates = [];
  for (const p of await pages()) {
    const sha = createHash("sha256").update(await readFile(new URL(p, pub))).digest("hex");
    const was = known.get(p);
    const day = was && was.sha === sha ? was.day : today;
    dates.push(`${p}\t${day}\t${sha}`);
    urls.push(`<url><loc>${SITE}${p.slice(0, -5)}</loc><lastmod>${day}</lastmod></url>`);
  }
  const xml = `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${urls.join("\n")}\n</urlset>\n`;
  return { xml, dates: dates.join("\n") + "\n" };
}
