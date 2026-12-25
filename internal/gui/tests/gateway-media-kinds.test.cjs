// Run with Node's test runner and Playwright on the module path; see README.md.
// The Gateway page lists the models agents don't chat with under the chat
// models, by kind, each kind with the route the gateway serves it on
// (SeraphHsing and tmr11235 on X: an embedding model's route was only in a
// tooltip in its provider's editor). A kind of more than six starts folded
// and keeps the fold the user sets; the search finds a model of any kind,
// by its id, name, provider or kind, folded or not. An OpenAI key's Decisions
// models are a kind (new_niu_ma on X: gpt-6-luna, ticked on a provider
// named "OpenAI Decisions API", was found nowhere here): one that chats too
// is among the chat models as well, and counted once.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const R = { image: "/v1/images/generations", video: "/v1/videos", embedding: "/v1/embeddings", rerank: "/v1/rerank", transcription: "/v1/audio/transcriptions", speech: "/v1/audio/speech", decision: "/v1/decisions" };
const media = [
  { kind: "image", id: "acme/gpt-image-2", name: "GPT Image 2", provider: "acme", path: R.image },
  { kind: "image", id: "ark/seedream-4", provider: "ark", path: R.image },
  { kind: "video", id: "ark/seedance-2", name: "Seedance 2", provider: "ark", path: R.video },
  ...Array.from({ length: 8 }, (_, i) => ({ kind: "embedding", id: `qwen/text-embedding-v${i + 1}`, provider: "qwen", path: R.embedding })),
  { kind: "rerank", id: "qwen/gte-rerank-v2", provider: "qwen", path: R.rerank },
  { kind: "transcription", id: "acme/whisper-1", name: "Whisper", provider: "acme", path: R.transcription },
  { kind: "speech", id: "acme/gpt-4o-mini-tts", provider: "acme", path: R.speech },
  { kind: "decision", id: "acme/gpt-5.5", provider: "acme", path: R.decision },
  { kind: "decision", id: "oai-decisions-api/gpt-6-luna", provider: "oai-decisions-api", path: R.decision },
];
const providers = {
  providers: [
    { id: "acme", name: "Acme", icon: "generic", agents: [], chat: "https://acme.test/v1", models: [
      { id: "gpt-5.5", name: "GPT-5.5", on: true, context: 400000 },
      { id: "glm-5", name: "GLM-5", on: true, context: 200000 },
    ] },
    { id: "ark", name: "Volcengine Ark", icon: "generic", agents: [], chat: "https://ark.test/v1", models: [] },
    { id: "qwen", name: "Qwen (China)", icon: "generic", agents: [], chat: "https://qwen.test/v1", models: [] },
    { id: "oai-decisions-api", name: "OpenAI Decisions API", icon: "openai", agents: [], chat: "https://api.openai.com/v1", noModels: true, models: [] },
  ],
  deciders: [],
  gateway: { running: true, window: true, mine: true, url: "http://127.0.0.1:3999", models: 2, calls: [], groups: [], decisionGroups: [], media },
};

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/agents-off") return json({ off: [], keep: {} });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the kinds' heads, in each language's words (i18n.js), and a word of the
// rerank kind's to search by
const words = {
  en: { all: "All", chat: "Chat models", heads: ["Image models", "Video models", "Embedding models", "Rerank models", "Speech to text", "Text to speech", "Decisions models"], rerank: "rerank models", none: "No models match “zzz”" },
  zh: { all: "全部", chat: "对话模型", heads: ["图像模型", "视频模型", "嵌入模型", "重排序模型", "语音转文字", "文字转语音", "Decisions 模型"], rerank: "重排序", none: "没有和「zzz」匹配的模型" },
  "zh-TW": { all: "全部", chat: "對話模型", heads: ["影像模型", "影片模型", "嵌入模型", "重排序模型", "語音轉文字", "文字轉語音", "Decisions 模型"], rerank: "重排序", none: "沒有和「zzz」匹配的模型" },
  ja: { all: "すべて", chat: "チャットモデル", heads: ["画像モデル", "動画モデル", "埋め込みモデル", "リランクモデル", "音声からテキスト", "テキストから音声", "Decisions モデル"], rerank: "リランク", none: "「zzz」に一致するモデルはありません" },
  de: { all: "Alle", chat: "Chat-Modelle", heads: ["Bildmodelle", "Videomodelle", "Embedding-Modelle", "Rerank-Modelle", "Sprache zu Text", "Text zu Sprache", "Decisions-Modelle"], rerank: "rerank-modelle", none: "Keine Modelle passen zu „zzz“" },
  ko: { all: "전체", chat: "채팅 모델", heads: ["이미지 모델", "동영상 모델", "임베딩 모델", "리랭크 모델", "음성 텍스트 변환", "텍스트 음성 변환", "Decisions 모델"], rerank: "리랭크", none: "“zzz”에 맞는 모델이 없어요" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [900, 420]) {
    for (const lang of Object.keys(words)) {
      test(`${engine} ${width} ${lang}: the Gateway page lists each kind of model with its route`, async (t) => {
        assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
        const w = words[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        const context = await browser.newContext({ viewport: { width, height: 1000 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-gateway-media-kinds.png`), fullPage: true });
          }
          await browser.close();
        });

        await page.goto("http://magpie.test/?view=gateway&lang=curl");
        await page.locator("#gwMedia .gw-kind").first().waitFor();
        const heads = page.locator("#gwMedia .gw-kind");
        assert.deepEqual(await heads.locator(".fold .label").allTextContents(), w.heads);
        assert.deepEqual(await heads.locator(".gw-route").allTextContents(), Object.values(R).map((r) => "POST " + r));
        assert.deepEqual(await heads.locator(".fold .note").allTextContents(), ["2", "1", "8", "1", "1", "1", "2"]);
        // the chat models stay as they were: two, the one that decides too
        // among them; the Models head counts every model once, as All does
        assert.equal(await page.locator("#modelsCount").textContent(), "17");
        assert.equal(await page.locator("#gwModels .row.model").count(), 2);

        // eight embedding models start folded, the rest open
        const kind = (k) => page.locator(`#gwMedia .gw-kind[data-kind="${k}"]`);
        const listOf = (k) => page.locator(`#gwKind-${k}`);
        assert.equal(await kind("embedding").locator(".fold").getAttribute("aria-expanded"), "false");
        assert(await listOf("embedding").isHidden(), "eight embedding models start folded");
        assert(await listOf("image").isVisible());
        assert.deepEqual(await listOf("image").locator(".row.model .name").allTextContents(), ["acme/gpt-image-2", "ark/seedream-4"]);
        assert.deepEqual(await listOf("image").locator(".row.model .sub").allTextContents(), ["GPT Image 2 · Acme", "Volcengine Ark"]);

        // the fold the user sets is kept. The page draws its lists again as
        // its first reads come in, and a mouse press on a head that is
        // replaced before the release clicks nothing: these three, right
        // after a load, are pressed in one go
        const press = (k) => kind(k).locator(".fold").dispatchEvent("click");
        await press("embedding");
        assert.equal(await listOf("embedding").locator(".row.model").count(), 8);
        assert(await listOf("embedding").isVisible());
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.gwKindsFolded")), JSON.stringify({ embedding: false }));
        await press("image");
        assert(await listOf("image").isHidden());
        await page.reload();
        await page.locator("#gwMedia .gw-kind").first().waitFor();
        assert(await listOf("image").isHidden(), "the image kind stays folded");
        assert(await listOf("embedding").isVisible(), "the embedding kind stays open");
        await press("embedding");
        assert(await listOf("embedding").isHidden());

        // a search finds a model folded away, and the chat list gives way
        const find = page.locator("#findModel");
        assert(await find.isVisible(), "17 models: the search is offered");
        await find.fill("embedding-v7");
        await listOf("embedding").locator(".row.model").first().waitFor();
        assert.deepEqual(await page.locator("#gwMedia .row.model .name").allTextContents(), ["qwen/text-embedding-v7"]);
        assert.deepEqual(await heads.locator(".fold .label").allTextContents(), [w.heads[2]]);
        assert(await page.locator("#gwModels").isHidden(), "no chat model matches, and no line says none does");
        assert(await page.locator("#copyModels").isVisible());
        // a search by the kind's name, and by a provider's
        await find.fill(w.rerank);
        await listOf("rerank").waitFor();
        assert.deepEqual(await page.locator("#gwMedia .row.model .name").allTextContents(), ["qwen/gte-rerank-v2"]);
        await find.fill("acme");
        await page.locator("#gwModels .row.model").first().waitFor();
        assert.equal(await page.locator("#gwModels .row.model").count(), 2);
        assert.deepEqual(await page.locator("#gwMedia .row.model .name").allTextContents(), ["acme/gpt-image-2", "acme/whisper-1", "acme/gpt-4o-mini-tts", "acme/gpt-5.5"]);
        // the reporter's searches: the kind's name, the provider's, the id
        for (const [q, found] of [["decision", ["acme/gpt-5.5", "oai-decisions-api/gpt-6-luna"]], ["openai decisions", ["oai-decisions-api/gpt-6-luna"]], ["gpt-6-luna", ["oai-decisions-api/gpt-6-luna"]]]) {
          await find.fill(q);
          await kind("image").waitFor({ state: "detached" });
          assert.deepEqual(await page.locator("#gwMedia .row.model .name").allTextContents(), found, q);
          assert(await page.locator("#gwModels").isHidden(), q + ": no chat model matches");
        }
        await find.fill("zzz");
        await page.locator("#gwModels .none").waitFor();
        assert.equal(await page.locator("#gwModels .none").textContent(), w.none);
        assert.equal(await page.locator("#gwMedia .gw-kind").count(), 0);
        await find.fill("");
        await listOf("speech").waitFor();

        // kind filter strip above the chat list jumps straight to any kind
        const strip = page.locator("#gwKinds");
        assert(await strip.isVisible(), "kind filter strip shows when multiple kinds exist");
        const tab = (k) => strip.locator(`.opt[data-seg="${k}"]`);
        assert.deepEqual(await strip.locator(".opt").evaluateAll((bs) => bs.map((b) => b.firstChild.textContent)), [w.all, w.chat, ...w.heads]);
        assert.deepEqual(await strip.locator(".opt em").allTextContents(), ["17", "2", "2", "1", "8", "1", "1", "1", "2"]);
        assert.equal(await tab("").getAttribute("aria-pressed"), "true");

        // picking Text to speech hides chat models and other kinds, showing speech right under the strip
        await tab("speech").click();
        assert.equal(await tab("speech").getAttribute("aria-pressed"), "true");
        assert(await page.locator("#gwModels").isHidden(), "chat list hides when filtering to speech");
        assert.deepEqual(await heads.locator(".fold .label").allTextContents(), [w.heads[5]]);
        assert.deepEqual(await page.locator("#gwMedia .row.model .name").allTextContents(), ["acme/gpt-4o-mini-tts"]);

        // Decisions models: the two, one of them still a chat model
        await tab("decision").click();
        assert.deepEqual(await page.locator("#gwMedia .row.model .name").allTextContents(), ["acme/gpt-5.5", "oai-decisions-api/gpt-6-luna"]);
        assert(await page.locator("#gwModels").isHidden());
        await tab("chat").click();
        assert.deepEqual(await page.locator("#gwModels .row.model .name").allTextContents(), ["acme/gpt-5.5", "acme/glm-5"]);

        // picking Embedding models (currently folded) opens all 8 immediately without changing saved fold
        await tab("embedding").click();
        assert(await listOf("embedding").isVisible(), "picking a folded kind shows its models open");
        assert.equal(await listOf("embedding").locator(".row.model").count(), 8);
        assert.equal(await kind("embedding").locator(".fold").isDisabled(), true);

        // combining kind filter + search narrows within that kind and updates counts across all tabs
        await find.fill("gpt");
        assert.deepEqual(await strip.locator(".opt em").allTextContents(), ["4", "1", "1", "0", "0", "0", "0", "1", "2"]);
        await page.locator("#gwModels .none").waitFor();
        assert.equal(await page.locator("#gwMedia .gw-kind").count(), 0);
        await tab("speech").click();
        assert(await page.locator("#gwModels").isHidden());
        assert.deepEqual(await page.locator("#gwMedia .row.model .name").allTextContents(), ["acme/gpt-4o-mini-tts"]);
        await find.fill("");

        // picking Chat models hides #gwMedia and shows chat models alone
        await tab("chat").click();
        assert(await page.locator("#gwModels").isVisible());
        assert.equal(await page.locator("#gwModels .row.model").count(), 2);
        assert(await page.locator("#gwMedia").isHidden());

        // returning to All restores every kind and keeps embedding folded as saved
        await tab("").click();
        assert(await page.locator("#gwMedia").isVisible());
        assert.equal(await heads.count(), 7);
        assert(await listOf("embedding").isHidden(), "saved fold stays when back on All");

        // folding Models folds the strip and kinds with it
        await page.locator("#foldModels").click();
        assert(await strip.isHidden());
        assert(await page.locator("#gwMedia").isHidden());
        await page.locator("#foldModels").click();
        assert(await strip.isVisible());
        assert(await page.locator("#gwMedia").isVisible());

        // nothing runs past the page's edge (strip scrolls inside itself on narrow widths)
        const over = await page.evaluate(() => [...document.querySelectorAll("#gwKinds, #gwKinds .segs, #gwMedia .gw-kind, #gwMedia .row.model")].filter((e) => e.getBoundingClientRect().right > document.documentElement.clientWidth + 0.5).map((e) => e.textContent));
        assert.deepEqual(over, []);
        assert.deepEqual(errors, []);
      });
    }
  }

  test(`${engine}: kind filter strip stays hidden with chat models alone`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const context = await browser.newContext({ viewport: { width: 900, height: 800 }, reducedMotion: "reduce" });
    const page = await context.newPage();
    page.setDefaultTimeout(5000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const chatOnly = { ...providers, gateway: { ...providers.gateway, media: [] } };
    await page.route("**/*", async (route) => {
      const url = new URL(route.request().url());
      if (url.pathname === "/api/providers") return route.fulfill({ json: chatOnly });
      return serve("en")(route);
    });
    t.after(() => browser.close());
    await page.goto("http://magpie.test/?view=gateway&lang=curl");
    await page.locator("#gwModels .row.model").first().waitFor();
    assert(await page.locator("#gwKinds").isHidden(), "no kind strip when only chat models exist");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: no Decisions tab without a Decisions model`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 900, height: 800 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    const none = { ...providers, gateway: { ...providers.gateway, media: media.filter((m) => m.kind !== "decision") } };
    await page.route("**/*", async (route) => new URL(route.request().url()).pathname === "/api/providers" ? route.fulfill({ json: none }) : serve("en")(route));
    await page.goto("http://magpie.test/?view=gateway&lang=curl");
    await page.locator('#gwKinds .opt[data-seg="speech"]').waitFor();
    assert.equal(await page.locator('#gwKinds .opt[data-seg="decision"]').count(), 0);
    assert.equal(await page.locator("#modelsCount").textContent(), "16");
  });
}
