// node --test site/: every KindLocal preset in internal/provider/presets.go
// appears in the local models docs page's server table (en, zh, ja) with its
// default address and APIs, and any local preset that requires a key is named
// in the page's key guidance (#10947).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const read = (p) => readFileSync(new URL(p, import.meta.url), "utf8");

// localPresets parses every KindLocal PresetDef literal from presets.go.
function localPresets() {
  const src = read("../internal/provider/presets.go");
  const start = src.indexOf("var presets = []PresetDef{");
  assert.notEqual(start, -1, "presets slice not found in presets.go");
  const out = [];
  let depth = 0;
  let itemStart = -1;
  let inStr = false;
  let esc = false;
  let inLineComment = false;
  for (let i = src.indexOf("{", start); i < src.length; i++) {
    const ch = src[i];
    if (inLineComment) {
      if (ch === "\n") inLineComment = false;
      continue;
    }
    if (inStr) {
      if (esc) esc = false;
      else if (ch === "\\") esc = true;
      else if (ch === '"') inStr = false;
      continue;
    }
    if (ch === "/" && src[i + 1] === "/") {
      inLineComment = true;
      i++;
      continue;
    }
    if (ch === '"') {
      inStr = true;
      continue;
    }
    if (ch === "{") {
      depth++;
      if (depth === 2) itemStart = i;
    } else if (ch === "}") {
      if (depth === 2 && itemStart !== -1) {
        const block = src.slice(itemStart, i + 1);
        if (/\bKind:\s*KindLocal\b/.test(block)) {
          const str = (k) => block.match(new RegExp(`\\b${k}:\\s*"([^"]+)"`))?.[1] || "";
          const name = str("Name");
          const chat = str("Chat");
          const responses = str("Responses");
          const anthropic = str("Anthropic");
          const noKey = /\bNoKey:\s*true\b/.test(block);
          assert.ok(name && chat, "KindLocal preset missing Name or Chat: " + block);
          const apis = [];
          if (chat) apis.push("Chat Completions");
          if (responses) apis.push("Responses");
          if (anthropic) apis.push("Anthropic Messages");
          out.push({ name, address: new URL(chat).origin, apis, noKey });
        }
        itemStart = -1;
      }
      depth--;
      if (depth === 0) break;
    }
  }
  assert.ok(out.length >= 6, `expected local presets in presets.go, got ${out.length}`);
  return out;
}

// serverRows extracts the Supported servers table rows from a local-models doc.
function serverRows(page) {
  const html = read(page);
  const m = html.match(/id="servers"[\s\S]*?<table[^>]*>([\s\S]*?)<\/table>/);
  assert.ok(m, page + ": no #servers table");
  const rows = [];
  for (const tr of m[1].matchAll(/<tr>([\s\S]*?)<\/tr>/g)) {
    const tds = [...tr[1].matchAll(/<td>([\s\S]*?)<\/td>/g)].map((c) => c[1].replace(/<[^>]+>/g, "").trim());
    if (tds.length === 3) {
      const [name, address, apiText] = tds;
      const apis = apiText.split(/,\s*|、/).map((s) => s.trim()).filter(Boolean);
      rows.push({ name, address, apis });
    }
  }
  return rows;
}

const pages = [
  "./public/docs/local-models.html",
  "./public/docs/zh/local-models.html",
  "./public/docs/ja/local-models.html",
];

test("every KindLocal preset has a matching row in en, zh and ja local-models docs", () => {
  const want = localPresets();
  for (const page of pages) {
    const rows = serverRows(page);
    const byName = new Map(rows.map((r) => [r.name, r]));
    assert.equal(byName.size, rows.length, `${page}: duplicate server rows`);
    for (const p of want) {
      const r = byName.get(p.name);
      assert.ok(r, `${page}: missing local preset row for ${p.name}`);
      assert.equal(r.address, p.address, `${page}: ${p.name} default address`);
      assert.deepEqual(r.apis, p.apis, `${page}: ${p.name} APIs`);
    }
    assert.equal(rows.length, want.length, `${page}: server table rows differ from KindLocal presets`);
  }
});

test("local-models docs note any KindLocal preset that requires an API key", () => {
  const keyed = localPresets().filter((p) => !p.noKey);
  assert.ok(keyed.length > 0, "expected GPUStack as a keyed local preset");
  for (const page of pages) {
    const html = read(page);
    const serversSection = html.match(/id="servers"[\s\S]*?id="setup"/)?.[0] || "";
    const faqSection = html.match(/id="faq"[\s\S]*?<\/article>/)?.[0] || "";
    for (const p of keyed) {
      assert.ok(serversSection.includes(p.name), `${page}: #servers does not mention ${p.name}`);
      assert.ok(faqSection.includes(p.name), `${page}: #faq does not mention keyed local preset ${p.name}`);
    }
  }
});
