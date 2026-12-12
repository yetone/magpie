// indexnow.mjs tells Bing (and the other IndexNow engines: Yandex, Naver,
// Seznam) which pages changed, so they crawl them within hours instead of
// whenever they next read the sitemap. Bing is the site's largest search
// source, cn.bing.com most of all. Run it after `npx wrangler deploy`:
//
//   node indexnow.mjs              pages whose lastmod is today (UTC)
//   node indexnow.mjs 2026-12-01   pages changed on or after that day
//   node indexnow.mjs --all        every page in the sitemap
//
// The home pages carry no lastmod, so they go with --all only. The key is
// public/<key>.txt, which IndexNow fetches to check the site is ours.
import { readFile, readdir } from "node:fs/promises";
import { isMain } from "./entry.mjs";

const pub = new URL("./public/", import.meta.url);

export async function key() {
  const k = (await readdir(pub)).filter((f) => /^[0-9a-f]{32}\.txt$/.test(f));
  if (k.length !== 1) throw new Error(`want one IndexNow key file in public/, found ${k.length}`);
  return k[0].slice(0, -4);
}

// urls picks the sitemap's pages changed on or after since ("all": every one)
export function urls(xml, since) {
  const out = [];
  for (const [, loc, day] of xml.matchAll(/<loc>([^<]+)<\/loc>(?:<lastmod>([^<]+)<\/lastmod>)?/g))
    if (since === "all" || (day && day >= since)) out.push(loc);
  return out;
}

export function body(k, list) {
  return { host: "usemagpie.ai", key: k, keyLocation: `https://usemagpie.ai/${k}.txt`, urlList: list };
}

if (isMain(import.meta.url)) {
  const arg = process.argv[2];
  if (arg && arg !== "--all" && !/^\d{4}-\d{2}-\d{2}$/.test(arg)) {
    console.error("usage: node indexnow.mjs [YYYY-MM-DD | --all]");
    process.exit(2);
  }
  const since = arg === "--all" ? "all" : arg || new Date().toISOString().slice(0, 10);
  const list = urls(await readFile(new URL("sitemap.xml", pub), "utf8"), since);
  if (!list.length) {
    console.log(`nothing changed since ${since}`);
  } else {
    const res = await fetch("https://api.indexnow.org/indexnow", {
      method: "POST",
      headers: { "Content-Type": "application/json; charset=utf-8" },
      body: JSON.stringify(body(await key(), list)),
    });
    // 200 and 202 are both taken; anything else says why in its body
    console.log(`${res.status} for ${list.length} pages: ${(await res.text()).slice(0, 300)}`);
    if (res.status !== 200 && res.status !== 202) process.exitCode = 1;
  }
}
