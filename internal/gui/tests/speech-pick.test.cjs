// Run with Node's test runner and Playwright on the module path; see README.md.
// Hank on Discord: speech to text and text to speech should be picked like
// the image model. Settings › Models has a Speech section under Images with
// a Speech to text and a Text to speech row: Automatic names the model it
// takes, the picker lists each API's models with Automatic and Off first,
// picking one saves speechToText or textToSpeech, Off saves "off", and a
// pick magpie can't find any more says so, with what serves in its place.
// A model OpenAI stops serving has the day in its row. Every language; wide
// and at a phone's width; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { pickItem } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

function settingsPayload(lang, over) {
  return {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", textSize: 100,
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], workbuddyCheckins: [], lanURLs: [],
    imageGenAuto: "openai/gpt-image-2",
    imageGenModels: [{ id: "openai/gpt-image-2", name: "gpt-image-2", provider: "openai", providerName: "OpenAI", icon: "openai" }],
    speechToText: "", textToSpeech: "",
    speechToTextAuto: "openai/whisper-1",
    speechToTextModels: [
      { id: "openai/whisper-1", name: "whisper-1", provider: "openai", providerName: "OpenAI", icon: "openai" },
      { id: "volc/doubao-seed-asr-2.0", name: "doubao-seed-asr-2.0", provider: "volc", providerName: "Volcengine", icon: "" },
    ],
    textToSpeechAuto: "openai/tts-1",
    textToSpeechModels: [
      { id: "openai/tts-1", name: "tts-1", provider: "openai", providerName: "OpenAI", icon: "openai" },
      { id: "volc/doubao-seed-tts-2.0", name: "doubao-seed-tts-2.0", provider: "volc", providerName: "Volcengine", icon: "" },
    ],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    ...over,
  };
}

function server(lang, cur, posted) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true,textSize:100};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", textSize: 100 }, fx: cur.fx });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const body = JSON.parse(req.postData() || "{}");
        posted.push(body);
        Object.assign(cur, body);
      }
      return json(cur);
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const want = {
  en: { head: "Speech", stt: "Speech to text", tts: "Text to speech", auto: "Automatic", off: "Off", offNote: "nothing read aloud", none: "no speech-to-text model", missing: "missing", gone: /^volc\/doubao-seed-tts-2\.0, picked here, isn't set up any more[^]*tts-1 · OpenAI, the automatic choice/, goneNone: /No other model serves/ },
  zh: { head: "语音", stt: "语音转文字", tts: "文字转语音", auto: "自动", off: "关闭", offNote: "不朗读", none: "没有语音转文字模型", missing: "已失效", gone: /volc\/doubao-seed-tts-2\.0[^]*tts-1 · OpenAI/, goneNone: /没有其他模型可用/ },
  "zh-TW": { head: "語音", stt: "語音轉文字", tts: "文字轉語音", auto: "自動", off: "關閉", offNote: "不朗讀", none: "沒有語音轉文字模型", missing: "已失效", gone: /volc\/doubao-seed-tts-2\.0[^]*tts-1 · OpenAI/, goneNone: /volc\/doubao-seed-tts-2\.0/ },
  ja: { head: "音声", stt: "音声からテキスト", tts: "テキストから音声", auto: "自動", off: "オフ", offNote: "読み上げない", none: "音声認識モデルがありません", missing: "見つかりません", gone: /volc\/doubao-seed-tts-2\.0[^]*tts-1 · OpenAI/, goneNone: /volc\/doubao-seed-tts-2\.0/ },
  de: { head: "Sprache", stt: "Sprache zu Text", tts: "Text zu Sprache", auto: "Automatisch", off: "Aus", offNote: "kein Vorlesen", none: "kein Spracherkennungsmodell", missing: "fehlt", gone: /volc\/doubao-seed-tts-2\.0[^]*tts-1 · OpenAI/, goneNone: /volc\/doubao-seed-tts-2\.0/ },
};
// a row whose model OpenAI stops serving, by its state's …Ends: a model
// picked, before that day and after; Automatic's, with nothing to take over;
// OpenAI's speech over, with nothing left; and a model picked that ended with
// no other to pick. The last two are Automatic's when it has no other to
// take and there is one to pick (ends.other): before the day, and after
const ends = {
  en: ["OpenAI ends tts-1 on 2027-01-06.", "OpenAI ended tts-1 on 2027-01-06. Pick another model here.", "OpenAI ends tts-1 on 2027-01-06. Add another provider before then, such as Gemini or DeepSeek.", "OpenAI ended its text-to-speech models on 2027-01-06. Add another provider that has one, such as Gemini or DeepSeek.", "OpenAI ended tts-1 on 2027-01-06. Add another provider, such as Gemini or DeepSeek.", "OpenAI ends tts-1 on 2027-01-06. Pick another model here before then.", "OpenAI ended its text-to-speech models on 2027-01-06. Pick another model here."],
  zh: ["OpenAI 将于 2027-01-06 停用 tts-1。", "OpenAI 已于 2027-01-06 停用 tts-1。请在这里另选一个模型。", "OpenAI 将于 2027-01-06 停用 tts-1。请在此之前添加另一个供应商，例如 Gemini 或 DeepSeek。", "OpenAI 已于 2027-01-06 停用它的文字转语音模型。请添加另一个有这类模型的供应商，例如 Gemini 或 DeepSeek。", "OpenAI 已于 2027-01-06 停用 tts-1。请添加另一个供应商，例如 Gemini 或 DeepSeek。", "OpenAI 将于 2027-01-06 停用 tts-1。请在此之前另选一个模型。", "OpenAI 已于 2027-01-06 停用它的文字转语音模型。请在这里另选一个模型。"],
  "zh-TW": ["OpenAI 將於 2027-01-06 停用 tts-1。", "OpenAI 已於 2027-01-06 停用 tts-1。請在這裡另選一個模型。", "OpenAI 將於 2027-01-06 停用 tts-1。請在此之前新增另一個供應商，例如 Gemini 或 DeepSeek。", "OpenAI 已於 2027-01-06 停用它的文字轉語音模型。請新增另一個有這類模型的供應商，例如 Gemini 或 DeepSeek。", "OpenAI 已於 2027-01-06 停用 tts-1。請新增另一個供應商，例如 Gemini 或 DeepSeek。", "OpenAI 將於 2027-01-06 停用 tts-1。請在此之前另選一個模型。", "OpenAI 已於 2027-01-06 停用它的文字轉語音模型。請在這裡另選一個模型。"],
  ja: ["OpenAI は 2027-01-06 に tts-1 の提供を終了します。", "OpenAI は 2027-01-06 に tts-1 の提供を終了しました。ここで別のモデルを選んでください。", "OpenAI は 2027-01-06 に tts-1 の提供を終了します。それまでに、Gemini や DeepSeek など別のプロバイダを追加してください。", "OpenAI は 2027-01-06 にテキストから音声のモデルの提供を終了しました。Gemini や DeepSeek など、このモデルがある別のプロバイダを追加してください。", "OpenAI は 2027-01-06 に tts-1 の提供を終了しました。Gemini や DeepSeek など、別のプロバイダを追加してください。", "OpenAI は 2027-01-06 に tts-1 の提供を終了します。それまでに、ここで別のモデルを選んでください。", "OpenAI は 2027-01-06 にテキストから音声のモデルの提供を終了しました。ここで別のモデルを選んでください。"],
  de: ["OpenAI stellt tts-1 am 2027-01-06 ein.", "OpenAI hat tts-1 am 2027-01-06 eingestellt. Wähle hier ein anderes Modell.", "OpenAI stellt tts-1 am 2027-01-06 ein. Füge vorher einen anderen Anbieter hinzu, etwa Gemini oder DeepSeek.", "OpenAI hat seine Modelle für Text zu Sprache am 2027-01-06 eingestellt. Füge einen anderen Anbieter mit einem solchen Modell hinzu, etwa Gemini oder DeepSeek.", "OpenAI hat tts-1 am 2027-01-06 eingestellt. Füge einen anderen Anbieter hinzu, z. B. Gemini oder DeepSeek.", "OpenAI stellt tts-1 am 2027-01-06 ein. Wähle vorher hier ein anderes Modell.", "OpenAI hat seine Modelle für Text zu Sprache am 2027-01-06 eingestellt. Wähle hier ein anderes Modell."],
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Settings picks the speech-to-text and text-to-speech models", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const shots = [];
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        for (const [name, buf] of shots) await fs.writeFile(path.join(process.env.ARTIFACT_DIR, `${engine}-speech-pick-${name}.png`), buf);
      }
      await browser.close();
    });
    const open = async (lang, cur, width, posted) => {
      const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.errors = [];
      page.on("pageerror", (e) => page.errors.push(e.message));
      await page.route("**/*", server(lang, cur, posted));
      await page.goto("http://magpie.test/?view=settings&tab=models");
      await page.locator("#speechList #textToSpeechRow").waitFor();
      return page;
    };
    const click = (page, loc) => loc.click();
    const fits = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    for (const lang of Object.keys(want)) {
      const w = want[lang];
      for (const width of lang === "en" || lang === "zh" ? [1100, 400] : [1100]) {
        await t.test(`${lang} at ${width}px: Automatic names its model, a model is picked, and Off`, async () => {
          const posted = [];
          const page = await open(lang, settingsPayload(lang, {}), width, posted);
          const head = page.locator("#speechList").locator("xpath=preceding-sibling::div[1]");
          assert.equal((await head.textContent()).trim(), w.head);
          const stt = page.locator("#speechToTextRow"), tts = page.locator("#textToSpeechRow");
          assert.equal((await stt.locator(".name").textContent()).trim(), w.stt);
          assert.equal((await tts.locator(".name").textContent()).trim(), w.tts);
          assert.equal(await page.locator("#speechList .sub").count(), 0, "no description under either row");
          assert.equal((await stt.locator("button.rt-cond").textContent()).trim(), `${w.auto} · whisper-1 · OpenAI`);
          assert.equal((await tts.locator("button.rt-cond").textContent()).trim(), `${w.auto} · tts-1 · OpenAI`);
          assert.equal(await fits(page), 0, "no sideways scroll");
          await tts.scrollIntoViewIfNeeded();
          shots.push([`${lang}-${width}`, await page.screenshot()]);

          // the picker is the app's own, Automatic and Off first, then this API's models only
          await click(page, tts.locator("button.rt-cond"));
          await page.locator("#pop").waitFor({ state: "visible" });
          const items = await page.locator("#list li:not(.group)").allInnerTexts();
          assert.equal(items.length, 4, items.join(" | "));
          assert(items[0].startsWith(w.auto) && items[0].includes("tts-1"), items[0]);
          assert(items[1].startsWith(w.off) && items[1].includes(w.offNote), items[1]);
          assert(items.some((x) => x.includes("doubao-seed-tts-2.0") && x.includes("Volcengine")), items.join(" | "));
          assert(!items.some((x) => x.includes("whisper")), "a speech-to-text model is offered to read aloud");
          await pickItem(page, page.locator("#list li:not(.group)", { hasText: "doubao-seed-tts-2.0" }));
          await page.waitForFunction(() => document.querySelector("#textToSpeechRow button.rt-cond")?.textContent.includes("doubao"));
          assert.equal(posted.length, 1, JSON.stringify(posted));
          assert.equal(posted[0].textToSpeech, "volc/doubao-seed-tts-2.0");
          assert.equal(posted[0].speechToText, "", "the other row is kept as it was");
          assert.equal((await page.locator("#textToSpeechRow button.rt-cond").textContent()).trim(), "doubao-seed-tts-2.0 · Volcengine");

          // Off on speech to text, and back to Automatic
          await click(page, page.locator("#speechToTextRow button.rt-cond"));
          await page.locator("#pop").waitFor({ state: "visible" });
          await pickItem(page, page.locator("#list li:not(.group)", { hasText: w.off }).first());
          await page.waitForFunction((off) => document.querySelector("#speechToTextRow button.rt-cond")?.textContent.trim() === off, w.off);
          assert.equal(posted.at(-1).speechToText, "off");
          assert.equal(posted.at(-1).textToSpeech, "volc/doubao-seed-tts-2.0");
          await click(page, page.locator("#speechToTextRow button.rt-cond"));
          await page.locator("#pop").waitFor({ state: "visible" });
          await pickItem(page, page.locator("#list li:not(.group)", { hasText: w.auto }).first());
          await page.waitForFunction((auto) => document.querySelector("#speechToTextRow button.rt-cond")?.textContent.startsWith(auto), w.auto);
          assert.equal(posted.at(-1).speechToText, "");
          assert.deepEqual(page.errors, []);
          await page.context().close();
        });
        await t.test(`${lang} at ${width}px: a pick magpie can't find says so; with nothing at all Automatic says none`, async () => {
          const posted = [];
          let page = await open(lang, settingsPayload(lang, { textToSpeech: "volc/doubao-seed-tts-2.0", textToSpeechMissing: "volc/doubao-seed-tts-2.0",
            textToSpeechModels: [{ id: "openai/tts-1", name: "tts-1", provider: "openai", providerName: "OpenAI", icon: "openai" }] }), width, posted);
          let row = page.locator("#textToSpeechRow");
          assert.equal((await row.locator("button.rt-cond").textContent()).trim(), `volc/doubao-seed-tts-2.0 · ${w.missing}`);
          const gone = row.locator(".speech-missing");
          assert.match((await gone.textContent()).trim(), w.gone);
          await gone.scrollIntoViewIfNeeded();
          assert.equal(await gone.isVisible(), true, "the error is in sight");
          assert.equal(await page.locator("#speechToTextRow .speech-missing").count(), 0);
          assert.equal(await fits(page), 0);
          shots.push([`${lang}-${width}-missing`, await page.screenshot()]);
          await page.context().close();

          page = await open(lang, settingsPayload(lang, { textToSpeech: "volc/doubao-seed-tts-2.0", textToSpeechMissing: "volc/doubao-seed-tts-2.0",
            textToSpeechAuto: "", textToSpeechModels: [], speechToTextAuto: "", speechToTextModels: [] }), width, posted);
          row = page.locator("#textToSpeechRow");
          assert.match((await row.locator(".speech-missing").textContent()).trim(), w.goneNone);
          assert.equal((await page.locator("#speechToTextRow button.rt-cond").textContent()).trim(), `${w.auto} · ${w.none}`);
          assert.equal(await fits(page), 0);
          assert.deepEqual(posted, []);
          assert.deepEqual(page.errors, []);
          await page.context().close();
        });
      }
      for (const width of [980, 420]) {
        await t.test(`${lang} at ${width}px: a row says the day its model ends, in one line of its own`, async () => {
          const day = { model: "tts-1", day: "2027-01-06" }, none = { textToSpeechAuto: "", textToSpeechModels: [] };
          const own = { id: "deepseek/deepseek-tts", name: "DeepSeek TTS", provider: "deepseek", providerName: "DeepSeek", icon: "deepseek" };
          const left = { textToSpeechAuto: "", textToSpeechModels: [{ id: "openai/tts-1", name: "tts-1", provider: "openai", providerName: "OpenAI", icon: "openai" }, own] };
          for (const [i, [name, state, button, says = i]] of [
            ["picked", { textToSpeech: "openai/tts-1", textToSpeechEnds: day }, "tts-1 · OpenAI"],
            ["picked-ended", { textToSpeech: "openai/tts-1", textToSpeechAuto: "volc/doubao-seed-tts-2.0", textToSpeechEnds: { ...day, past: true } }, "tts-1 · OpenAI"],
            ["automatic", { textToSpeechEnds: day }, `${w.auto} · tts-1 · OpenAI`],
            ["none-left", { ...none, textToSpeechEnds: { day: day.day, past: true } }, null],
            ["picked-ended-alone", { textToSpeech: "openai/tts-1", textToSpeechAuto: "", textToSpeechEnds: { ...day, past: true } }, "tts-1 · OpenAI"],
            ["automatic-pick", { ...left, textToSpeechAuto: "openai/tts-1", textToSpeechEnds: { ...day, other: true } }, `${w.auto} · tts-1 · OpenAI`],
            ["none-left-pick", { ...left, textToSpeechEnds: { day: day.day, past: true, other: true } }, null],
            ["picked-ended-pick", { ...left, textToSpeech: "openai/tts-1", textToSpeechEnds: { ...day, past: true, other: true } }, "tts-1 · OpenAI", 1],
          ].entries()) {
            const posted = [], page = await open(lang, settingsPayload(lang, state), width, posted);
            const row = page.locator("#textToSpeechRow"), line = row.locator(".model-ends");
            assert.equal((await line.textContent()).trim(), ends[lang][says], name);
            assert.equal(await page.locator("#speechList .sub").count(), 1, name + ": the only line of both rows");
            // told at rest and whole, not held for the pointer as a row's
            // explanation is
            const seen = await line.evaluate((e) => ({ h: e.clientHeight, w: e.clientWidth, all: e.scrollWidth, err: e.classList.contains("err") }));
            assert(seen.h >= 12 && seen.w > 60 && seen.all <= seen.w, name + ": " + JSON.stringify(seen));
            assert.equal(seen.err, name.startsWith("picked-ended"), name + ": red only once the pick answers no more");
            if (button) assert.equal((await row.locator("button.rt-cond").textContent()).trim(), button, name);
            assert.equal(await fits(page), 0, name);
            // by the wheel: the page undoes a scroll the reader didn't make
            await page.mouse.move(width / 2, 400);
            await page.mouse.wheel(0, (await row.boundingBox()).y - 380);
            await page.waitForFunction(() => { const r = document.querySelector("#textToSpeechRow").getBoundingClientRect(); return r.top > 0 && r.bottom < innerHeight - 60; });
            shots.push([`${lang}-${width}-ends-${name}`, await page.screenshot()]);
            if (state.textToSpeechEnds.other) {
              // the row's list has the one to pick, by its own name
              await click(page, row.locator("button.rt-cond"));
              await page.locator("#pop").waitFor({ state: "visible" });
              const items = await page.locator("#list li:not(.group)").allInnerTexts();
              assert(items.some((x) => x.includes("DeepSeek TTS")), name + ": " + items.join(" | "));
              await pickItem(page, page.locator("#list li:not(.group)", { hasText: "DeepSeek TTS" }));
              await page.waitForFunction(() => document.querySelector("#textToSpeechRow button.rt-cond")?.textContent.trim() === "DeepSeek TTS · DeepSeek");
              assert.equal(posted.at(-1).textToSpeech, own.id, name);
            }
            assert.deepEqual(page.errors, []);
            await page.context().close();
          }
          // Images' pick says it too; one missing altogether, only that
          const drawn = { model: "gpt-image-2", day: "2027-02-10" };
          for (const [state, i] of [
            [{ imageGen: "openai/gpt-image-2", imageGenEnds: drawn }, 0],
            [{ imageGen: "openai/gpt-image-2", imageGenAuto: "", imageGenEnds: { ...drawn, past: true } }, 4],
            [{ imageGen: "openai/gpt-image-2", imageGenMissing: "openai/gpt-image-2", imageGenEnds: { ...drawn, past: true } }, -1],
          ]) {
            const page = await open(lang, settingsPayload(lang, state), width, []);
            const line = page.locator("#imageGenRow .model-ends");
            assert.equal(await line.count(), i < 0 ? 0 : 1);
            if (i >= 0) assert.equal((await line.textContent()).trim(), ends[lang][i].replace("tts-1", "gpt-image-2").replace("2027-01-06", "2027-02-10"));
            assert.equal(await fits(page), 0);
            await page.context().close();
          }
        });
      }
    }
  });
}
