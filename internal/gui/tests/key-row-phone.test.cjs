// A provider key's row on a phone and on an unfolded foldable (jimlee0824v2
// on X): the usage-cap pill was there but invisible, so the pills had a hole;
// the copy button took 44px among icons of 22; "In use" went to a line of its
// own with room beside it; wrapped lines began under the tick; and the
// windows' meters began each at its own x.
const assert = require("node:assert/strict");
const test = require("node:test");
const fs = require("node:fs/promises");
const path = require("node:path");
const playwright = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const only = process.env.BROWSER;
const later = h => new Date(Date.now() + h * 36e5).toISOString();
const base = {
  icon: "generic", preset: "fireworks-nexus", host: "nexus.example.com",
  chat: "https://nexus.example.com/v1", responses: "https://nexus.example.com/v1", anthropic: "https://nexus.example.com",
  catalog: "", models: [{ id: "auto", name: "Auto", on: true }], agents: [], fallback: [], fallbackDefault: [],
};
const makeProviders = () => ({
  providers: [
    { ...base, id: "one", name: "Solo", key: { set: true, masked: "fw_D…y92U" },
      keyList: [{ id: "k", masked: "fw_D…y92U", active: true, on: true, usageCap: true }] },
    { ...base, id: "three", name: "Three", key: { set: true, masked: "fw_D…y92U" },
      keyList: [
        { id: "a", name: "Main", masked: "fw_D…y92U", active: true, on: true, usageCap: true },
        { id: "b", masked: "fw_E…a11b", on: true, usageCap: true },
        { id: "c", name: "Spare", masked: "fw_F…c22d", on: false },
      ] },
  ],
  presets: [],
});
const windows = () => [
  { name: "5 hours", used: .7, resetsAt: later(4), capped: true, capId: "5 hours" },
  { name: "Month", used: 28.3, resetsAt: later(24 * 24), capped: true, capId: "month" },
  { name: "Extra usage", balance: 0, unit: "USD", aside: true },
];
const makeQuotas = () => [
  { provider: "one", name: "Solo", windows: windows(), plan: "Pro" },
  { provider: "three", name: "Three", key: "a", user: "Main", windows: windows() },
];
const types = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" };

async function open(browser, engine, { width, lang, web }, name) {
  const context = await browser.newContext({
    viewport: { width, height: 900 }, reducedMotion: "reduce",
    ...(web ? { hasTouch: true, ...(engine === "chromium" ? { isMobile: true } : {}) } : {}),
  });
  const page = await context.newPage();
  await page.route("**/*", async route => {
    const url = new URL(route.request().url()), json = data => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:"dark",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "dark", quotaLeft: true } });
    if (url.pathname === "/api/providers") return json(makeProviders());
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json(makeQuotas());
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const body = await fs.readFile(file).catch(() => null);
    return body ? route.fulfill({ body, contentType: types[path.extname(file)] || "application/octet-stream" }) : route.fulfill({ status: 404, body: "" });
  });
  await page.goto("http://magpie.test/?view=providers");
  await page.locator(".row.provider", { hasText: name }).first().click();
  const list = page.locator(".editor .accts.keys");
  await list.locator(".acc .aq .aq-track").first().waitFor();
  await page.waitForFunction(() => document.querySelector(".editor .accts.keys").getAnimations({ subtree: true }).every(a => a.playState !== "running"));
  return { page, list, context };
}

// what a row draws: its children in the order they stand, the pills' words
// without their padding, and the last pieces of the row one by one
const readRows = list => list.evaluate(box => [...box.querySelectorAll(".acc[data-account-id]")].map(row => {
  const r = row.getBoundingClientRect(), px = v => parseFloat(v) || 0;
  const drawn = e => {
    const q = e.getBoundingClientRect(), s = getComputedStyle(e);
    const bare = s.boxShadow === "none" && s.backgroundColor === "rgba(0, 0, 0, 0)" && s.borderTopWidth === "0px";
    const l = bare ? px(s.paddingLeft) : 0, rr = bare ? px(s.paddingRight) : 0;
    return { cls: e.className, left: q.left - r.left + l, right: q.right - r.left - rr, top: q.top - r.top, bottom: q.bottom - r.top,
      width: q.width, height: q.height, seen: s.opacity !== "0" && s.visibility !== "hidden" };
  };
  const shown = [...row.children].filter(e => e.getClientRects().length && !e.matches(".grow"));
  const line = shown.filter(e => !e.matches(".aq, .key-rest-line, .acct-models, .key-bal-auth, .key-access-key, .key-qianfan"));
  return {
    id: row.dataset.accountId, width: r.width, height: r.height, padRight: px(getComputedStyle(row).paddingRight),
    line: line.map(drawn), acts: [...row.querySelectorAll(".key-acts > *")].filter(e => e.getClientRects().length).map(drawn),
    tracks: [...row.querySelectorAll(".aq-w > .aq-track")].map(drawn),
    windows: [...row.querySelectorAll(".aq-w")].map(drawn),
  };
}));
const lines = parts => {
  const out = [];
  for (const p of parts) {
    const mid = (p.top + p.bottom) / 2, last = out[out.length - 1];
    if (last && Math.abs(last.mid - mid) < 8) last.parts.push(p);
    else out.push({ mid, parts: [p] });
  }
  return out;
};

for (const engine of ["chromium", "webkit"]) {
  if (only && only !== engine) continue;
  test(`${engine}: a key's row holds together on a phone and unfolded`, async t => {
    const browser = await playwright[engine].launch(engine === "chromium" ? { channel: "chromium" } : {});
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [360, 412, 790]) for (const name of ["Solo", "Three"]) {
      await t.test(`${lang} ${width}px ${name}`, async () => {
        const { page, list, context } = await open(browser, engine, { width, lang, web: true }, name);
        try {
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the page doesn't scroll sideways");
          for (const row of await readRows(list)) {
            const at = `${row.id}: `;
            for (const p of row.line) assert.ok(p.seen, `${at}${p.cls} holds room without being seen`);
            const icons = row.line.filter(p => /\b(copy|key-edit|quota-refresh)\b/.test(p.cls));
            assert.ok(icons.length >= 2);
            for (const p of icons) assert.ok(p.width <= 24, `${at}${p.cls} is ${p.width} wide among icons of 22`);
            const name = row.line[1], ls = lines(row.line);
            for (const l of ls) {
              const rest = l.parts.filter(p => !/\bkey-acts\b/.test(p.cls));
              for (let i = 1; i < rest.length; i++) {
                const gap = rest[i].left - rest[i - 1].right;
                assert.ok(gap >= 5 && gap <= 17, `${at}${gap} between ${rest[i - 1].cls} and ${rest[i].cls}`);
              }
            }
            for (const l of ls.slice(1)) if (!/\bkey-acts\b/.test(l.parts[0].cls)) {
              assert.ok(Math.abs(l.parts[0].left - name.left) <= 1.5, `${at}a wrapped line starts at ${l.parts[0].left}, the name at ${name.left}`);
            }
            // the row's end shares the last pills' line whenever it fits
            const acts = row.line.find(p => /\bkey-acts\b/.test(p.cls)), last = ls[ls.length - 1];
            if (last.parts[0] === acts) {
              const before = ls[ls.length - 2].parts.at(-1);
              assert.ok(before.right + 9 + acts.width > row.width - row.padRight - 20, `${at}the end is on a line of its own with room beside ${before.cls}`);
            }
            assert.ok(Math.abs(acts.right - (row.width - row.padRight)) <= 1.5, `${at}the end stands at the right: ${acts.left}-${acts.right} of ${row.width - row.padRight}`);
            for (let i = 1; i < ls.length; i++) {
              const gap = Math.min(...ls[i].parts.map(p => p.top)) - Math.max(...ls[i - 1].parts.map(p => p.bottom));
              assert.ok(gap >= 0 && gap <= 9, `${at}${gap} between two lines`);
            }
            // windows on lines of their own: their meters start in one column
            if (width <= 412) for (const p of row.tracks) assert.ok(Math.abs(p.left - row.tracks[0].left) <= 1, `${at}a meter at ${p.left}, the first at ${row.tracks[0].left}`);
            for (const p of row.windows) assert.ok(p.left >= name.left - 1.5 && p.right <= row.width + .5);
          }
        } finally { await context.close(); }
      });
    }
    await t.test("a finger still has its 44px", async () => {
      const { list, context } = await open(browser, engine, { width: 412, lang: "zh-TW", web: true }, "Three");
      try {
        const reach = await list.evaluate(box => [...box.querySelectorAll(".acc[data-account-id] > .copy, .acc[data-account-id] > .key-acts > .text")].map(e => {
          e.scrollIntoView({ block: "center" });
          const q = e.getBoundingClientRect(), x = q.left + q.width / 2, y = q.top + q.height / 2;
          // two reaches that meet share the room between them
          let held = 0;
          for (let d = -21.5; d < 22; d++) { const h = document.elementFromPoint(x, y + d); if (h === e || e.contains(h)) held++; }
          const after = getComputedStyle(e, "::after");
          return { cls: e.className, held, tall: parseFloat(after.height) };
        }));
        assert.ok(reach.length >= 5);
        // the reach stops at a pill of the line above: Remove isn't tapped by it
        assert.deepEqual(await list.evaluate(box => [...box.querySelectorAll(".acc[data-account-id] > :is(.amodels, .proto, .alane, .acap, .aspend)")].flatMap(e => {
          const q = e.getBoundingClientRect();
          return [q.top + 2, q.bottom - 2].map(y => document.elementFromPoint(q.left + q.width / 2, y)).filter(h => h !== e && !e.contains(h)).map(h => `${e.className} is under ${h.className}`);
        })), []);
        for (const r of reach) { assert.ok(r.held >= 32, `${r.cls} answers to ${r.held}px`); assert.ok(r.tall >= 43, `${r.cls} takes ${r.tall}px`); }
      } finally { await context.close(); }
    });
    await t.test("a wide window shows every pill it keeps room for", async () => {
      const { list, context } = await open(browser, engine, { width: 1000, lang: "en", web: false }, "Three");
      try {
        for (const row of await readRows(list)) for (const p of row.line) assert.ok(p.seen, `${row.id}: ${p.cls} holds room without being seen`);
      } finally { await context.close(); }
    });
  });
}
