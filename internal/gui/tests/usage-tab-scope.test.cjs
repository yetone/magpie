// Run with Node's test runner and Playwright on the module path; see README.md.
// The Usage page's three tabs count differently, by design: the Overview
// the calls through magpie (and those apps reported to it), the Requests
// those and the agents' own calls not through magpie, the Sessions the
// agents' own sessions, through magpie or not. A reader comparing them took
// it for a bug (Langanpaibian on X). Each tab now says what it counts at
// the top, in the words the Requests' cells use, and the Overview's line
// opens the calls it leaves out: the Requests not through magpie, a filter
// lent, so it is gone when the reader comes back to the Requests later.
// In every language, Chromium and WebKit, wide and narrow; no backend, the
// API is faked. MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const tot = (calls, tokens, cost) => ({ calls, errors: 0, input: tokens * 0.2, output: tokens * 0.1, cache_write: 0, cache_read: tokens * 0.7, cost });

function ledger(q) {
  return {
    period: q.get("period") || "today", rows: [], offset: 0, total: 0, ...tot(25, 1e7, 10), reasoning: 0, unpriced: 0,
    bucket: "hour", series: [], by: { provider: [], agent: [], model: [] }, agents: [], providers: [],
    through: tot(13, 4e6, 4), direct: tot(12, 6e6, 6),
  };
}

function server(lang, width, asked, usageAsked, { calls = 13, allCalls = calls + 12 } = {}) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${width < 600 ? "dark" : "light"}",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang }, fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/usage/requests") { asked.push(url.searchParams); return json(ledger(url.searchParams)); }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") {
      usageAsked.push(url.searchParams);
      const n = url.searchParams.get("via") === "all" ? allCalls : calls;
      return json({ ...tot(n, n * 3e5, n * 0.3), reasoning: 0, unpriced: 0, bucket: "hour", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    }
    if (url.pathname === "/api/sessions/progress") return json({ indexing: false });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: ["/test/sessions"] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], keys: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

// what each tab says it counts, and the way the Overview's line names
const L = {
  en: {
    usage: "Calls through magpie, and those reported by apps. Agents' own calls are under Requests › not through magpie. Local rejections are excluded from totals.",
    link: "Requests › not through magpie",
    requests: "Calls through magpie or not; local rejections excluded from totals.",
    sessions: "The agents' own sessions, through magpie or not, and calls through magpie that carry a session ID.",
    direct: "not through magpie",
  },
  zh: {
    usage: "统计经过 magpie 和由应用上报的调用；agent 自己发出的调用在 请求 › 不经过 magpie 里。本地拒绝的请求不计入汇总。",
    link: "请求 › 不经过 magpie",
    requests: "统计经过与不经过 magpie 的调用；本地拒绝的请求不计入汇总。",
    sessions: "统计各 agent 自己的会话（经过或不经过 magpie），以及经过 magpie、带有会话 ID 的调用。",
    direct: "不经过 magpie",
  },
  "zh-TW": {
    usage: "統計經過 magpie 和由應用程式回報的呼叫；agent 自己發出的呼叫在 請求 › 不經過 magpie 裡。本地拒絕的請求不計入彙總。",
    link: "請求 › 不經過 magpie",
    requests: "統計經過與不經過 magpie 的呼叫；本地拒絕的請求不計入彙總。",
    sessions: "統計各 agent 自己的會話（經過或不經過 magpie），以及經過 magpie、帶有會話 ID 的呼叫。",
    direct: "不經過 magpie",
  },
  ja: {
    usage: "magpie を経由した呼び出しとアプリから報告された呼び出しを集計します。エージェント自身の呼び出しは リクエスト › magpie を経由しない にあります。ローカルで拒否されたものは合計に含みません。",
    link: "リクエスト › magpie を経由しない",
    requests: "magpie を経由した呼び出しと経由しない呼び出し。ローカルで拒否されたものは合計に含みません。",
    sessions: "各エージェント自身のセッション（magpie 経由かどうかを問わず）と、セッション ID のある magpie 経由の呼び出しを集計します。",
    direct: "magpie を経由しない",
  },
  de: {
    usage: "Aufrufe über magpie und von Apps gemeldete. Die eigenen Aufrufe der Agenten stehen unter Anfragen › nicht über magpie. Lokale Ablehnungen sind nicht in den Summen enthalten.",
    link: "Anfragen › nicht über magpie",
    requests: "Aufrufe über magpie und nicht über magpie; lokale Ablehnungen nicht in den Summen enthalten.",
    sessions: "Die eigenen Sitzungen der Agenten, ob über magpie oder nicht, und Aufrufe über magpie mit Sitzungs-ID.",
    direct: "nicht über magpie",
  },
};
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(L);
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1180, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": each Usage tab says what it counts", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const shots = process.env.ARTIFACT_DIR;
    if (shots) await fs.mkdir(shots, { recursive: true });

    const open = async (lang, width, opts) => {
      const errors = [], asked = [], usageAsked = [];
      const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
      t.after(() => context.close());
      const p = await context.newPage();
      p.setDefaultTimeout(5000);
      p.setDefaultNavigationTimeout(60000);
      p.on("pageerror", (e) => errors.push(e.message));
      await p.route("**/*", server(lang, width, asked, usageAsked, opts));
      await p.goto("http://magpie.test/");
      await p.locator('[data-view="usage"]').first().click();
      await p.locator("#usagePane:not([hidden]) #stats .kpi:not(.loading-kpi), #usagePane:not([hidden]) #stats.empty").first().waitFor();
      return { p, errors, asked, usageAsked };
    };
    const tab = (p, n) => p.locator(":is(#usageTab .opt, .nav-s):visible").nth(n).click();
    const text = (p, sel) => p.locator(sel).evaluate((e) => e.textContent.replace(/\s+/g, " ").trim());
    const fits = (p, sel) => p.locator(sel).evaluate((e) => {
      const r = e.getBoundingClientRect();
      return document.documentElement.scrollWidth <= innerWidth + 1 && r.left >= -1 && r.right <= innerWidth + 1 && e.scrollWidth <= e.clientWidth + 1;
    });
    const lastAsked = async (asked, want) => {
      for (let i = 0; i < 75 && !(asked.length && want(asked.at(-1))); i++) await new Promise((r) => setTimeout(r, 40));
      assert(asked.length && want(asked.at(-1)), "asked: " + (asked.at(-1) || ""));
    };

    for (const lang of LANGS) {
      const w = L[lang];
      for (const width of WIDTHS) {
        await t.test(`${lang} at ${width}`, async () => {
          const { p, errors, asked, usageAsked } = await open(lang, width);

          // the Overview defaults to All (unified with Requests: via=all)
          const scope = p.locator("#usageScope");
          await scope.waitFor();
          await lastAsked(usageAsked, (q) => q.get("via") === "all");
          assert.equal(await text(p, "#usageScope"), w.requests);
          assert.equal(await p.locator("#usageVia .opt.on").evaluate((b) => b.dataset.seg), "all");
          assert(await fits(p, "#usageScopeBar"), "the scope bar fits inside the window");
          const before = await scope.evaluate((s) => s.compareDocumentPosition(document.querySelector("#stats")) & Node.DOCUMENT_POSITION_FOLLOWING);
          assert(before, "said over the figures");

          // switching to "Through magpie" drops via=all and shows the link to excluded calls
          const prevN = usageAsked.length;
          await p.locator('#usageVia .opt[data-seg="through"]').click();
          await lastAsked(usageAsked, (q) => usageAsked.length > prevN && !q.has("via"));
          await p.locator("#usageScope button").waitFor();
          assert.equal(await text(p, "#usageScope"), w.usage);
          const link = scope.locator("button");
          assert.equal(await link.count(), 1, "one way to the calls it leaves out");
          assert.equal(await link.textContent(), w.link);
          // read as part of the sentence: the note's own size, no padding of a button
          const [noteSize, linkSize, pad] = await link.evaluate((b) => [getComputedStyle(b.parentElement).fontSize, getComputedStyle(b).fontSize, getComputedStyle(b).paddingLeft]);
          assert.equal(linkSize, noteSize);
          assert.equal(pad, "0px");
          assert(await fits(p, "#usageScope"), "the note wraps inside the window");
          if (shots) await p.screenshot({ clip: await p.locator("#usagePane").boundingBox().then((b) => ({ ...b, height: Math.min(b.height, 320) })), path: path.join(shots, `scope-usage-${engine}-${lang}-${width}.png`) });

          // it opens the Requests not through magpie, that cell picked
          await link.click();
          await lastAsked(asked, (q) => q.get("via") === "direct");
          await p.locator("#ledgerPane:not([hidden])").waitFor();
          await p.locator("#ledVia .blk:nth-child(3).on[aria-pressed=true]").waitFor();
          assert.equal(await p.locator("#ledVia .blk.on .k").textContent(), w.direct);
          assert.equal(await p.locator("#usageTab .opt.on").evaluate((b) => b.dataset.seg), "requests");

          // the Requests say what they count
          assert.equal(await text(p, "#ledScope"), w.requests);
          assert(await fits(p, "#ledScope"));
          if (shots) await p.screenshot({ path: path.join(shots, `scope-requests-${engine}-${lang}-${width}.png`) });

          // the filter was lent: left and come back to, the Requests are all of them
          await tab(p, 0);
          await p.locator("#usagePane:not([hidden])").waitFor();
          const n = asked.length;
          await tab(p, 1);
          await lastAsked(asked, (q) => asked.length > n && !q.has("via"));
          await p.locator("#ledVia .blk:nth-child(1).on").waitFor();

          // the Sessions say it at their top, and the foot no longer does
          await tab(p, 2);
          const sess = p.locator("#sessionsPane:not([hidden]) #sessScope");
          await sess.waitFor();
          assert.equal(await text(p, "#sessScope"), w.sessions);
          assert(await fits(p, "#sessScope"));
          const top = await sess.evaluate((s) => s.compareDocumentPosition(document.querySelector("#sessStats")) & Node.DOCUMENT_POSITION_FOLLOWING);
          assert(top, "said over the figures");
          assert(!(await text(p, "#sessNote")).includes(w.sessions));
          if (shots) await p.screenshot({ path: path.join(shots, `scope-sessions-${engine}-${lang}-${width}.png`) });
          assert.deepEqual(errors, []);
        });
      }
    }

    await t.test("an empty Overview says it once, beside why it is empty", async () => {
      const { p, errors } = await open("en", 1180, { calls: 0, allCalls: 0 });
      await p.locator("#stats.empty").waitFor();
      assert.equal(await p.locator("#usageScope").isVisible(), false);
      assert.equal(await p.locator("#usageScopeBar").isVisible(), false);
      assert.deepEqual(errors, []);
    });

    await t.test("empty Through magpie keeps the scope toggle visible to switch back to All", async () => {
      const { p, errors, usageAsked } = await open("en", 1180, { calls: 0, allCalls: 12 });
      await p.locator('#usageVia .opt[data-seg="through"]').click();
      await p.locator("#stats.empty").waitFor();
      assert.equal(await p.locator("#usageScope").isVisible(), false);
      assert.equal(await p.locator("#usageVia").isVisible(), true);
      const n = usageAsked.length;
      await p.locator('#usageVia .opt[data-seg="all"]').click();
      await lastAsked(usageAsked, (q) => usageAsked.length > n && q.get("via") === "all");
      await p.locator("#stats .kpi:not(.loading-kpi)").first().waitFor();
      assert.deepEqual(errors, []);
    });
  });
}
