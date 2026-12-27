// A call's reply that can't be heard says why (Chromium + WebKit): the page
// is told (onError), the viewer reads it over the call's bar, once for each
// reason, in every language and at narrow widths. A reply that was stopped,
// or that plays, says nothing. So does a call that can't hear the viewer.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const http = require("node:http");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { overSockets } = require("./artifact-streams.cjs");

const artDir = path.resolve(__dirname, "../../artifact");
const read = (f) => fs.readFileSync(path.join(artDir, f), "utf8");
const shellJS = read("shell.js"), shellCSS = read("shell.css"), runtimeJS = read("runtime.js");

const ENDED = "OpenAI ended gpt-4o-mini-tts on 2027-01-06. magpie has no other text-to-speech model set up: add a provider that has one, such as Gemini or DeepSeek. (The model `gpt-4o-mini-tts` has been deprecated, learn more here: https://platform.openai.com/docs/deprecations)";
const PICKED = "OpenAI ended tts-1 on 2027-01-06. Pick another text-to-speech model in magpie's Settings › Models › Speech. (The model `tts-1` has been deprecated)";
const NONE = "OpenAI ended its text-to-speech models on 2027-01-06. Add another provider that has one, such as Gemini or DeepSeek.";
// the same as the viewer reads it: what to do, without OpenAI's answer
const SHORT = {
  en: ["OpenAI ended gpt-4o-mini-tts on 2027-01-06. Add another provider, such as Gemini or DeepSeek.", "OpenAI ended tts-1 on 2027-01-06. Pick another model in Settings.", NONE],
  zh: ["OpenAI 已于 2027-01-06 停用 gpt-4o-mini-tts。请添加另一个供应商，例如 Gemini 或 DeepSeek。", "OpenAI 已于 2027-01-06 停用 tts-1。请在设置里另选一个模型。", "OpenAI 已于 2027-01-06 停用它的文字转语音模型。请添加另一个供应商，例如 Gemini 或 DeepSeek。"],
  "zh-TW": ["OpenAI 已於 2027-01-06 停用 gpt-4o-mini-tts。請新增另一個供應商，例如 Gemini 或 DeepSeek。", "OpenAI 已於 2027-01-06 停用 tts-1。請在設定裡另選一個模型。", "OpenAI 已於 2027-01-06 停用它的文字轉語音模型。請新增另一個供應商，例如 Gemini 或 DeepSeek。"],
  ja: ["OpenAI は 2027-01-06 に gpt-4o-mini-tts の提供を終了しました。Gemini や DeepSeek など、別のプロバイダを追加してください。", "OpenAI は 2027-01-06 に tts-1 の提供を終了しました。設定で別のモデルを選んでください。", "OpenAI は 2027-01-06 にテキストから音声のモデルの提供を終了しました。Gemini や DeepSeek など、別のプロバイダを追加してください。"],
  de: ["OpenAI hat gpt-4o-mini-tts am 2027-01-06 eingestellt. Füge einen anderen Anbieter hinzu, z. B. Gemini oder DeepSeek.", "OpenAI hat tts-1 am 2027-01-06 eingestellt. Wähle in den Einstellungen ein anderes Modell.", "OpenAI hat seine Modelle für Text zu Sprache am 2027-01-06 eingestellt. Füge einen anderen Anbieter hinzu, z. B. Gemini oder DeepSeek."],
  ko: ["OpenAI가 2027-01-06에 gpt-4o-mini-tts 제공을 종료했어요. Gemini나 DeepSeek 같은 다른 provider를 추가하세요.", "OpenAI가 2027-01-06에 tts-1 제공을 종료했어요. 설정에서 다른 모델을 고르세요.", "OpenAI가 2027-01-06에 텍스트 음성 변환 모델 제공을 종료했어요. Gemini나 DeepSeek 같은 다른 provider를 추가하세요."],
};
// any other reason is the vendor's own words
const VENDORS = "OpenAI no longer serves tts-1. magpie has no other text-to-speech model set up: add a provider that has one, such as Gemini or DeepSeek. (gone)";
const OUT = "the voice's account is out of credit (insufficient_quota)";
const SAID = {
  en: ["No voice", "No voice: ", "Voice call", "the browser didn't play the reply", "Can't hear you", "Can't hear you: ", "the voice model didn't connect"],
  zh: ["没有声音", "没有声音：", "语音通话", "浏览器没有播放这段回复", "听不到你", "听不到你说话：", "语音模型没有连上"],
  "zh-TW": ["沒有聲音", "沒有聲音：", "語音通話", "瀏覽器沒有播放這段回覆", "聽不到你", "聽不到你說話：", "語音模型沒有連上"],
  ja: ["音声なし", "音声なし：", "音声通話", "ブラウザーが返答を再生しませんでした", "声が届いていません", "声が届いていません：", "音声モデルに接続できませんでした"],
  de: ["Kein Ton", "Kein Ton: ", "Sprachanruf", "Der Browser hat die Antwort nicht abgespielt", "Nicht zu hören", "Nicht zu hören: ", "Das Sprachmodell hat sich nicht verbunden"],
  ko: ["소리 없음", "소리 없음: ", "음성 통화", "브라우저가 답변을 재생하지 않았어요", "목소리가 안 들려요", "목소리가 안 들려요: ", "음성 모델에 연결하지 못했어요"],
};

// what the server says of a reply that failed, and of the voice's end
const SERVER = ["the voice model answered with an error (out_of_credit)", "the voice model ended the call; Magpie's Usage says why", "Magpie ended the call: something in it may not be sent"];
const SERVED = {
  en: SERVER,
  zh: ["语音模型返回了错误 (out_of_credit)", "语音模型结束了通话，原因见 magpie 的用量", "magpie 断开了语音：里面有不允许发出的内容"],
  "zh-TW": ["語音模型傳回了錯誤 (out_of_credit)", "語音模型結束了通話，原因見 magpie 的用量", "magpie 中斷了語音：裡面有不允許送出的內容"],
  ja: ["音声モデルがエラーを返しました (out_of_credit)", "音声モデルが通話を終えました。理由は Magpie の使用量にあります", "Magpie が音声を切りました：送信できない内容がありました"],
  de: ["Das Sprachmodell hat mit einem Fehler geantwortet (out_of_credit)", "Das Sprachmodell hat den Anruf beendet; den Grund zeigt Magpie unter Nutzung", "Magpie hat die Sprachverbindung beendet: etwas darin darf nicht gesendet werden"],
  ko: ["음성 모델이 오류로 답했어요 (out_of_credit)", "음성 모델이 통화를 끝냈어요. 이유는 Magpie의 사용량에 있어요", "Magpie가 음성을 끊었어요: 보낼 수 없는 내용이 있었어요"],
};

const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`a call that can't be heard says why (${engine})`, async (t) => {
    let answers = [];
    const server = http.createServer((req, res) => {
      const url = new URL(req.url, "http://127.0.0.1");
      const origin = "http://" + req.headers.host;
      const lang = url.pathname.split("/")[2];
      const api = `/a/${lang}/_api`;
      const send = (code, type, body, more) => { res.writeHead(code, { "Content-Type": type, "Access-Control-Allow-Origin": "*", ...more }); res.end(body); };
      if (req.method === "GET" && url.pathname === `/a/${lang}/`) {
        const cfg = { api, id: "call", origin, version: 1, title: "Tutor", lang, theme: "light", base: "/a/" };
        if (req.headers["sec-fetch-dest"] === "document") {
          return send(200, "text/html; charset=utf-8", `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><style>${shellCSS}</style></head><body><iframe id="page" title="Tutor"></iframe><div id="ui"></div><script>${shellJS}(${JSON.stringify({ ...cfg, token: "stok", src: `/a/${lang}/` })});</script></body></html>`);
        }
        return send(200, "text/html; charset=utf-8", `<!doctype html><html><head><meta charset="utf-8"><script>(${runtimeJS})(${JSON.stringify({ ...cfg, token: "ptok", caps: { call: {} } })});</script></head><body><h1>Tutor</h1><script>
          window.told = []; window.texts = []; window.states = [];
          window.go = async (opts) => {
            const c = await claude.use("call");
            c.onError((e) => window.told.push(e));
            c.onReplyText((r) => window.texts.push(r.text));
            c.onState((s) => window.states.push(s.state));
            await c.start({ prompt: "p", tools: [{ name: "look", description: "d", execute: () => "seen" }], ...opts });
          };
          window.call = async (verb, arg) => { await (await claude.use("call"))[verb](arg); };
        </script></body></html>`, { "Content-Security-Policy": "sandbox allow-scripts" });
      }
      if (req.method === "GET") { res.writeHead(200, { "Content-Type": "text/event-stream", "Access-Control-Allow-Origin": "*" }); res.write(": ok\n\n"); return; }
      let raw = "";
      req.on("data", (c) => (raw += c));
      req.on("end", () => {
        const json = (o) => send(200, "application/json", JSON.stringify(o));
        const b = raw ? JSON.parse(raw) : {};
        if (url.pathname === api + "/call") {
          if (b.op === "end") return json({ ended: true });
          return json({ ...(b.op === "start" ? { callId: "c1" } : {}), ...(answers.shift() || {}) });
        }
        if (url.pathname === api + "/comments") return json({ threads: [], version: 1, versions: [{ n: 1, at: new Date().toISOString() }], agent: { can: "no_session" }, me: "me" });
        json({ ok: true });
      });
    });
    overSockets(server);
    const base = await new Promise((r) => server.listen(0, "127.0.0.1", () => r("http://127.0.0.1:" + server.address().port)));
    t.after(() => { server.closeAllConnections(); server.close(); });
    const browser = await launch(engine);
    t.after(() => browser.close());

    const open = async (lang, width) => {
      const context = await browser.newContext({ viewport: { width, height: 640 } });
      const page = await context.newPage();
      page.setDefaultTimeout(20000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(String(e)));
      // the shell's player: plays until the test ends it, or won't
      await page.addInitScript(() => {
        // the viewer allowed the microphone, and there is none
        try { localStorage.setItem("magpie.artifact.call.call", "granted"); } catch {} // the page's frame has none
        const md = window.MediaDevices ? MediaDevices.prototype : {};
        if (!navigator.mediaDevices) Object.defineProperty(navigator, "mediaDevices", { value: md });
        md.getUserMedia = async () => { throw new DOMException("no mic", "NotFoundError"); };
        window.players = [];
        const later = window.setTimeout; // the line stays while the test reads it
        window.setTimeout = (fn, ms, ...more) => later(fn, ms === 12000 ? 600000 : ms, ...more);
        window.wontPlay = "";
        window.starts = true;
        window.Audio = class {
          constructor() { window.players.push(this); }
          play() {
            if (window.wontPlay) return Promise.reject(new DOMException("play() needs a click first", window.wontPlay));
            return new Promise((res, rej) => { this.stop = rej; if (window.starts) setTimeout(res, 0); });
          }
          pause() { if (this.stop) this.stop(new DOMException("interrupted by pause()", "AbortError")); }
        };
      });
      // its voice: the server above has none, until the test answers for it
      const voice = { open: false, ws: null };
      await page.routeWebSocket(/\/call\/ws/, (ws) => { if (voice.open) voice.ws = ws; else ws.connectToServer(); });
      await page.goto(`${base}/a/${lang}/`);
      await page.waitForFunction(() => document.querySelector("#page").getAttribute("src"));
      const frame = await (await page.locator("#page").elementHandle()).contentFrame();
      await frame.waitForFunction(() => window.go && window.claude);
      return { context, page, frame, errors, voice, why: page.locator(".call-why"), what: page.locator(".call-bar .what") };
    };

    for (const [lang, [none, lead, on, unplayed, deaf, cant, unconnected]] of Object.entries(SAID)) {
      for (const width of [320, 420, 980]) {
        const { context, page, frame, errors, voice, why, what } = await open(lang, width);
        const at = `${lang} ${width}`, unheard = cant + unconnected;
        const reads = (sel, want) => page.waitForFunction(([s, w]) => document.querySelector(s)?.textContent === w, [sel, want]).catch(async () => assert.equal(await page.locator(sel).textContent().catch(() => null), want, `${at}: ${sel}`));

        const fits = async (at) => {
          const box = await why.boundingBox(), bar = await page.locator(".call-bar").boundingBox();
          assert.ok(box.x >= 8 && box.x + box.width <= width - 8, `${at}: the line runs past the window: ${JSON.stringify(box)}`);
          assert.ok(bar.y - (box.y + box.height) >= 6, `${at}: the line sits ${bar.y - box.y - box.height}px over the bar`);
          assert.ok(bar.height < 40 && bar.x >= 8 && bar.x + bar.width <= width - 8, `${at}: the bar wraps or runs past the window: ${JSON.stringify(bar)}`);
          const own = await page.locator(".bar").boundingBox();
          assert.ok(bar.x + bar.width <= own.x || bar.y + bar.height <= own.y, `${at}: the call's bar covers the viewer's own: ${JSON.stringify([bar, own])}`);
          assert.equal(await why.evaluate((e) => e.scrollHeight - e.clientHeight), 0, `${at}: the line is cut`);
        };

        // its opening, already unheard
        answers = [{ replyText: "Hi!", speechError: { code: "unavailable", message: ENDED } }];
        await frame.evaluate(() => window.go({ opening: "Greet them." }));
        await reads(".call-why", lead + SHORT[lang][0]);
        await reads(".call-bar .what", none);
        assert.equal(await what.getAttribute("title"), SHORT[lang][0]);
        assert.deepEqual(await frame.evaluate(() => [window.told, window.texts]), [[{ code: "unavailable", message: ENDED }], ["Hi!"]], at);
        await fits(at);
        if (process.env.SHOTS) { fs.mkdirSync(process.env.SHOTS, { recursive: true }); await page.screenshot({ path: path.join(process.env.SHOTS, `call-${engine}-${lang}-${width}.png`) }); }

        // the same reason again: the page hears it, the viewer has read it
        await why.evaluate((e) => { e.dataset.first = "1"; });
        answers = [{ replyText: "Again", speechError: { code: "unavailable", message: ENDED } }];
        await frame.evaluate(() => window.call("type", "x"));
        await frame.waitForFunction(() => window.told.length === 2);
        await reads(".call-bar .what", none);
        assert.equal(await why.getAttribute("data-first"), "1", `${at}: told the viewer twice`);

        // it speaks again: the line goes
        answers = [{ replyText: "Heard", audioBase64: "AAAA", audioMime: "audio/mpeg" }];
        await frame.evaluate(() => window.call("type", "x"));
        await why.waitFor({ state: "detached" });
        await page.evaluate(() => window.players.at(-1).onended());
        await reads(".call-bar .what", on);

        // stopped before it began: nothing went wrong
        await page.evaluate(() => { window.starts = false; });
        answers = [{ replyText: "Long", audioBase64: "AAAA" }];
        await frame.evaluate(() => window.call("type", "x"));
        await frame.waitForFunction(() => window.states.at(-1) === "speaking");
        await frame.evaluate(() => window.call("interrupt"));
        await frame.waitForFunction(() => window.states.at(-1) === "listening");
        assert.equal(await frame.evaluate(() => window.told.length), 2, `${at}: a stopped reply was told as an error`);
        assert.equal(await why.count(), 0, at);

        // the browser won't play it
        await page.evaluate(() => { window.starts = true; window.wontPlay = "NotAllowedError"; });
        answers = [{ replyText: "Mute", audioBase64: "AAAA" }];
        await frame.evaluate(() => window.call("type", "x"));
        await reads(".call-why", lead + unplayed);
        await frame.waitForFunction(() => window.states.at(-1) === "listening");
        assert.deepEqual(await frame.evaluate(() => window.told.slice(2)), [{ code: "playback_failed", message: "the browser didn't play the reply: play() needs a click first" }], at);

        // the model fails after a tool: said as it is, not as a voice's
        answers = [{ toolCalls: [{ id: "t1", name: "look", input: {} }] }, { error: { code: "rate_limited", message: "too many requests" } }];
        await frame.evaluate(() => window.call("type", "x"));
        await reads(".call-why", "too many requests");
        await frame.waitForFunction(() => window.told.length === 4); // the page hears by message
        assert.deepEqual(await frame.evaluate(() => window.told.at(-1)), { code: "rate_limited", message: "too many requests" }, at);

        await frame.evaluate(() => window.call("end"));
        await why.waitFor({ state: "detached" });

        // an opening the model didn't answer
        answers = [{ replyError: { code: "upstream_error", message: "the model is out" } }];
        await frame.evaluate(() => window.go({ opening: "Greet them." }));
        await reads(".call-why", "the model is out");
        await reads(".call-bar .what", on);
        await frame.evaluate(() => window.call("end"));

        // what the viewer can do about a voice that ended, and any other
        // reason as it came; the page is told all of it
        await frame.evaluate(() => window.go());
        for (const [message, shown] of [[PICKED, SHORT[lang][1]], [NONE, SHORT[lang][2]], [VENDORS, VENDORS], [OUT, OUT]]) {
          answers = [{ replyText: "Hi", speechError: { code: "unavailable", message } }];
          await frame.evaluate(() => { window.told = []; });
          await frame.evaluate(() => window.call("type", "x"));
          await reads(".call-why", lead + shown);
          await fits(`${at}, ${message}`);
          await frame.waitForFunction(() => window.told.length); // once for each go() so far
          assert.deepEqual(await frame.evaluate(() => [...new Set(window.told.map((e) => e.message))]), [message], at);
          if (message === PICKED && process.env.SHOTS) await page.screenshot({ path: path.join(process.env.SHOTS, `pick-${engine}-${lang}-${width}.png`) });
        }
        await frame.evaluate(() => window.call("end"));

        // the voice model doesn't open the call: said once, and still so after
        // a reply that is read aloud
        await page.evaluate(() => { window.wontPlay = ""; });
        answers = [{ mode: "realtime", wsPath: `/a/${lang}/_api/call/ws` }];
        await frame.evaluate(() => window.go());
        await reads(".call-why", unheard);
        await reads(".call-bar .what", deaf);
        await fits(`${at}, unheard`);
        if (process.env.SHOTS) await page.screenshot({ path: path.join(process.env.SHOTS, `deaf-${engine}-${lang}-${width}.png`) });
        answers = [{ replyText: "Heard", audioBase64: "AAAA" }];
        const played = await page.evaluate(() => window.players.length);
        await frame.evaluate(() => window.call("type", "x"));
        await page.waitForFunction((n) => window.players.length > n, played);
        await page.evaluate(() => new Promise((r) => setTimeout(r, 0))); // it has begun
        await page.evaluate(() => window.players.at(-1).onended());
        await reads(".call-bar .what", deaf);
        assert.equal(await why.textContent(), unheard, at);
        await frame.evaluate(() => window.call("end"));

        // the server's own words, over a voice that opens
        voice.open = true;
        for (const i of [1, 2]) {
          answers = [{ mode: "realtime", wsPath: `/a/${lang}/_api/call/ws` }];
          await frame.evaluate(() => window.go());
          await reads(".call-bar .what", deaf); // no microphone here
          voice.ws.send(JSON.stringify({ type: "error", code: "upstream_error", message: SERVER[0], unanswered: true }));
          await reads(".call-why", SERVED[lang][0]);
          voice.ws.send(JSON.stringify({ type: "error", code: "upstream_error", message: SERVER[i] }));
          await voice.ws.close();
          await reads(".call-why", cant + SERVED[lang][i]);
          await fits(`${at}, ${SERVER[i]}`);
          await frame.evaluate(() => window.call("end"));
        }
        assert.deepEqual(errors, [], at);
        await context.close();
      }
    }
  });
}
