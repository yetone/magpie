// Run with Node's test runner and Playwright on the module path; see README.md.
// A decision model says so on its chip in a provider's editor, as an image
// or video model does (FremontDango on Discord: among another magpie's many
// models, nothing told which ones decide). The list the provider gives says
// which do, and a name alone doesn't; one set to be asked on System One
// keeps that tag alone; and where every model decides, none is marked.
// Every language, Chromium and WebKit, wide and at a phone's width.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const base = { icon: "generic", catalog: "", responses: "", anthropic: "", gemini: "", agents: [], fallback: [], headers: {}, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ready: true, key: { set: true, masked: "sk-…one" } };
const on = (id, more) => ({ id, name: id, on: true, ...more });
const remote = {
  ...base, id: "home", name: "Home magpie", preset: "remote-magpie", chat: "http://10.0.0.2:3425/v1", decide: "http://10.0.0.2:3425/v1", decideTest: true,
  models: [on("codex/gpt-9"), on("openrouter/typesafe/jev-2"), on("bailian/qwen-decide"), on("mine/jev-chat")],
  deciders: ["openrouter/typesafe/jev-2", "bailian/qwen-decide"],
};
const relay = {
  ...base, id: "relay", name: "Relay", chat: "https://relay.example.com/v1", decide: "https://relay.example.com/v1", decideAPIKind: true, decideTest: true, marksKinds: true,
  models: [on("ep-chat"), on("ep-asked", { api: "decide" }), on("jev-3"), on("pic-9", { kind: "image" })],
};
const only = { ...base, id: "judge", name: "Judge", chat: "", decide: "https://judge.example.com/v1", decideTest: true, marksKinds: true, models: [on("jev-2"), on("jev-mini")] };

function serve(lang) {
  const providers = { providers: [remote, relay, only], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the tag, and what pointing at it says
const words = {
  en: ["decision", "Decision model: routing groups ask it, agents never see it", "image"],
  zh: ["决策", "决策模型：路由组会问它，Agent 看不到它", "图片"],
  "zh-TW": ["決策", "決策模型：路由組會問它，Agent 看不到它", "圖片"],
  ja: ["決定", "決定モデル：ルーティンググループが問い合わせ、エージェントには見えません", "画像"],
  de: ["Entscheidung", "Entscheidungsmodell: Routing-Gruppen fragen es, Agents sehen es nie", "Bild"],
  ko: ["Decision", "Decision model: 라우팅 그룹이 이 모델에 물어보고, 에이전트에는 표시되지 않아요", "이미지"],
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, [tag, title, image]] of Object.entries(words)) {
    for (const width of [900, 420]) {
      test(`${engine} ${lang} ${width}: a decision model is marked among others`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        const shot = async (name) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.locator(".editor .mchips").first().scrollIntoViewIfNeeded();
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-decision-tag-${name}.png`) });
        };
        t.after(() => browser.close());
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        // each chip's name, with its tags
        const tags = async (name) => {
          await page.goto("http://magpie.test/?view=providers");
          await page.locator(".row.provider", { hasText: name }).first().click();
          await page.locator(".editor .mchips .mchip").first().waitFor();
          await shot(name.split(" ")[0]);
          return page.locator(".editor .mchips .mchip").evaluateAll((chips, ids) => {
            const out = {};
            for (const c of chips) {
              const id = ids.find((x) => c.textContent.includes(x));
              if (id) out[id] = [...c.querySelectorAll(".mkind-tag, .mapi-tag")].map((b) => b.textContent);
            }
            return out;
          }, [...remote.models, ...relay.models, ...only.models].map((m) => m.id).sort((a, b) => b.length - a.length));
        };

        assert.deepEqual(await tags("Home magpie"), {
          "codex/gpt-9": [], "openrouter/typesafe/jev-2": [tag], "bailian/qwen-decide": [tag], "mine/jev-chat": [],
        }, "the two on the other magpie's list, and no name taken for one");
        const badge = page.locator(".editor .mchips .mchip", { hasText: "bailian/qwen-decide" }).locator(".mkind-tag");
        assert.equal(await badge.getAttribute("title"), title);
        // whole in its chip, in the window
        const fit = await badge.evaluate((b) => {
          const r = b.getBoundingClientRect(), c = b.closest(".mchip").getBoundingClientRect();
          return { inChip: r.right <= c.right + 0.5 && r.left >= c.left - 0.5, inPage: c.right <= innerWidth + 0.5, cut: b.scrollWidth > b.clientWidth + 1 };
        });
        assert.deepEqual(fit, { inChip: true, inPage: true, cut: false });

        assert.deepEqual(await tags("Relay"), {
          "ep-chat": [], "ep-asked": ["System One"], "jev-3": [tag], "pic-9": [image],
        }, "one asked on System One keeps that tag alone");
        assert.deepEqual(await tags("Judge"), { "jev-2": [], "jev-mini": [] }, "nothing to tell apart where all decide");
        assert.deepEqual(errors, []);
      });
    }
  }
}
