// A page's voice call whose voice goes away (Chromium + WebKit). When the model
// hangs up or the network drops, the call goes on in typed turns: what was typed
// and not answered yet is asked there, each once and in order, until one fails.
// A viewer who hangs up is asked for nothing more. The microphone is let go in
// all three. A call that can't hear the viewer says why, whichever of the
// microphone and the voice it lacks.
const assert = require("node:assert/strict");
const crypto = require("node:crypto");
const fs = require("node:fs");
const http = require("node:http");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { overSockets } = require("./artifact-streams.cjs");

const artDir = path.resolve(__dirname, "../../artifact");
const read = (f) => fs.readFileSync(path.join(artDir, f), "utf8");
const shellJS = read("shell.js"), shellCSS = read("shell.css"), runtimeJS = read("runtime.js");
const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`a voice call whose voice goes away (${engine})`, async (t) => {
    const api = "/a/call/_api";
    let turns = [], heard = [], voice = null; // voice: the call's open socket
    let calls = 0, ended = [], posts = [];
    let refuse = null, held = null; // what a turn is refused with, and waits for
    let noDial = false; // the voice isn't opened
    let micRate; // what the model listens at, when the gateway says
    const server = http.createServer((req, res) => {
      const url = new URL(req.url, "http://127.0.0.1");
      const send = (code, type, body, more) => { res.writeHead(code, { "Content-Type": type, "Access-Control-Allow-Origin": "*", ...more }); res.end(body); };
      if (req.method === "GET" && url.pathname === "/a/call/") {
        const cfg = { api, id: "call", origin: "http://" + req.headers.host, version: 1, title: "Tutor", lang: "en", theme: "light", base: "/a/" };
        if (req.headers["sec-fetch-dest"] === "document") {
          return send(200, "text/html; charset=utf-8", `<!doctype html><html><head><meta charset="utf-8"><style>${shellCSS}</style></head><body><iframe id="page" title="Tutor"></iframe><div id="ui"></div><script>${shellJS}(${JSON.stringify({ ...cfg, token: "stok", src: "/a/call/" })});</script></body></html>`);
        }
        return send(200, "text/html; charset=utf-8", `<!doctype html><html><head><meta charset="utf-8"><script>(${runtimeJS})(${JSON.stringify({ ...cfg, token: "ptok", caps: { call: {} } })});</script></head><body><canvas width="8" height="8"></canvas><script>
          window.log = [];
          window.go = async () => {
            const c = await claude.use("call");
            if (!window.told) {
              window.told = true;
              c.onReply((e) => window.log.push("reply " + e.text));
              c.onReplyText((e) => e.delta && window.log.push("saying " + e.text));
              c.onSwitch((e) => { window.log.push("switch " + e.mode); window.switched = [e.code, e.message]; });
              c.onError((e) => window.log.push("error " + e.code + " " + e.message));
            }
            await c.start({ prompt: "p" });
          };
          window.call = async (verb, arg) => { await (await claude.use("call"))[verb](arg); };
          window.show = () => window.call("share", document.querySelector("canvas"));
        </script></body></html>`, { "Content-Security-Policy": "sandbox allow-scripts" });
      }
      if (req.method === "GET") { res.writeHead(200, { "Content-Type": "text/event-stream", "Access-Control-Allow-Origin": "*" }); res.write(": ok\n\n"); return; }
      let raw = "";
      req.on("data", (c) => (raw += c));
      req.on("end", async () => {
        const json = (o, code) => send(code || 200, "application/json", JSON.stringify(o));
        const b = raw ? JSON.parse(raw) : {};
        posts.push([url.pathname, b]);
        if (url.pathname === api + "/call") {
          if (b.op === "start") return json({ callId: "c" + ++calls, mode: "realtime", wsPath: api + "/call/ws", micRate });
          if (b.op === "end") ended.push(b.callId);
          if (b.op !== "turn") return json({ ended: true });
          turns.push([b.note ? "note" : "type", b.text, !!b.frameBase64]);
          if (held) await held.p;
          if (refuse) return json({ error: { code: refuse, message: "why not" } }, 429);
          return json(b.note ? { noted: true } : { userText: b.text, replyText: "typed: " + b.text });
        }
        if (url.pathname === api + "/comments") return json({ threads: [], version: 1, versions: [{ n: 1, at: new Date().toISOString() }], agent: { can: "no_session" }, me: "me" });
        json({ ok: true });
      });
    });
    // the voice side: it hears what the shell sends, and the test says the rest
    server.on("upgrade", (req, sock) => {
      if (!req.url.startsWith(api + "/call/ws")) return; // the events' (overSockets)
      if (noDial) return sock.end("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n");
      const accept = crypto.createHash("sha1").update(req.headers["sec-websocket-key"] + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest("base64");
      sock.write(`HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: ${accept}\r\n\r\n`);
      sock.on("error", () => {});
      const frame = (op, body) => sock.write(Buffer.concat([Buffer.from([0x80 | op, body.length]), body]));
      voice = { say: (o) => frame(1, Buffer.from(JSON.stringify(o))), hangUp: () => frame(8, Buffer.from([3, 232])), drop: () => sock.destroy(), gone: new Promise((r) => sock.on("close", r)) };
      let buf = Buffer.alloc(0);
      sock.on("data", (d) => {
        buf = Buffer.concat([buf, d]);
        while (buf.length >= 2) {
          let len = buf[1] & 127, at = 2;
          if (len === 126) { if (buf.length < 4) return; len = buf.readUInt16BE(2); at = 4; }
          if (buf.length < at + 4 + len) return;
          const op = buf[0] & 15, mask = buf.subarray(at, at + 4), body = Buffer.from(buf.subarray(at + 4, at + 4 + len));
          for (let i = 0; i < body.length; i++) body[i] ^= mask[i & 3];
          buf = buf.subarray(at + 4 + len);
          if (op === 8) return sock.end();
          if (op === 1) heard.push(JSON.parse(body.toString()));
        }
      });
    });
    overSockets(server);
    const base = await new Promise((r) => server.listen(0, "127.0.0.1", () => r("http://127.0.0.1:" + server.address().port)));
    t.after(() => { server.closeAllConnections(); server.close(); });
    const browser = await launch(engine);
    t.after(() => browser.close());

    const page = await browser.newPage();
    page.setDefaultTimeout(20000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    // a microphone the viewer allowed the call, given when the test says so
    await page.addInitScript(() => {
      try { localStorage.setItem("magpie.artifact.call.call", "granted"); } catch {} // the page's frame has none
      window.mics = [];
      const later = window.setTimeout; // the line stays while the test reads it
      window.setTimeout = (fn, ms, ...more) => later(fn, ms === 12000 ? 600000 : ms, ...more);
      // on the prototype: WebKit hands out a new wrapper of mediaDevices
      const md = window.MediaDevices ? MediaDevices.prototype : {};
      if (!navigator.mediaDevices) Object.defineProperty(navigator, "mediaDevices", { value: md });
      const ask = () => new Promise((res, rej) => {
        const stream = new AudioContext().createMediaStreamDestination().stream;
        window.mics.push({ give: () => res(stream), refuse: (name) => rej(new DOMException("no mic", name)), track: stream.getAudioTracks()[0] });
      });
      Object.defineProperty(md, "getUserMedia", { get: () => (window.noMic ? undefined : ask) });
    });
    await page.goto(base + "/a/call/");
    await page.waitForFunction(() => document.querySelector("#page").getAttribute("src"));
    const frame = await (await page.locator("#page").elementHandle()).contentFrame();
    await frame.waitForFunction(() => window.go && window.claude);
    const until = async (what, ok) => {
      for (const end = Date.now() + 20000; !ok(); await new Promise((r) => setTimeout(r, 20))) assert.ok(Date.now() < end, `never ${what}: ${JSON.stringify({ heard, turns })}`);
    };
    const open = async (give) => {
      turns = []; heard = []; ended = []; voice = null; refuse = held = null;
      const n = await page.evaluate(() => window.mics.length);
      await frame.evaluate(() => { window.log = []; return window.go(); });
      await until("opened its voice", () => voice);
      await page.waitForFunction((n) => window.mics.length > n, n);
      if (give) {
        await page.evaluate(() => window.mics.at(-1).give());
        await page.waitForFunction(() => window.mics.at(-1).track.readyState === "live");
      }
    };
    const call = (verb, arg) => frame.evaluate(([verb, arg]) => window.call(verb, arg), [verb, arg]);
    const type = async (...texts) => { // over the voice
      const n = heard.filter((m) => m.type === "text").length;
      for (const x of texts) await call("type", x);
      await until("heard " + texts, () => heard.filter((m) => m.type === "text").length === n + texts.length);
    };
    const log = (...want) => frame.waitForFunction((want) => JSON.stringify(window.log) === want, JSON.stringify(want)).catch(async () => assert.deepEqual(await frame.evaluate(() => window.log), want));
    const asked = async (...want) => {
      await until("asked " + JSON.stringify(want), () => turns.length >= want.length);
      assert.deepEqual(turns.map((x) => x[1]), want);
    };
    const reads = (sel, want) => page.waitForFunction(([s, w]) => (document.querySelector(s)?.textContent ?? "") === w, [sel, want]).catch(async () => assert.equal(await page.evaluate((s) => document.querySelector(s)?.textContent ?? "", sel), want));
    const deaf = async (why) => { await reads(".call-why", "Can't hear you: " + why); await reads(".call-bar .what", "Can't hear you"); };
    const micOff = () => page.waitForFunction(() => window.mics.at(-1).track.readyState === "ended");
    const hold = () => { held = {}; held.p = new Promise((r) => (held.go = r)); return held; };

    for (const [how, away] of [["the model hangs up", "hangUp"], ["the network drops", "drop"]]) {
      await t.test(how + " before a word of an answer: each is asked once, in order", async () => {
        await open(true);
        await frame.evaluate(() => window.show());
        await until("saw the page", () => heard.some((m) => m.type === "frame"));
        await call("note", "slide 2");
        await call("type", "What is this?");
        await call("type", "And that?");
        await until("heard them", () => heard.filter((m) => m.type === "text").length === 3);
        voice[away]();
        await log("switch pipeline", "reply typed: What is this?", "reply typed: And that?");
        await micOff();
        await call("share", null);
        await call("type", "And now?");
        await log("switch pipeline", "reply typed: What is this?", "reply typed: And that?", "reply typed: And now?");
        assert.deepEqual(turns.map((x) => x.slice(0, 2)), [["note", "slide 2"], ["type", "What is this?"], ["type", "And that?"], ["type", "And now?"]]);
        assert.deepEqual(turns.slice(0, 3).map((x) => x[2]), [false, true, true], "what the page showed");
        await call("end");
      });
      await t.test(how + ": what an answer had begun for isn't asked again", async () => {
        await open(true);
        await type("one");
        voice.say({ type: "replyDelta", text: "sp", delta: "sp" });
        await log("saying sp");
        await type("two"); // while the first is being answered
        voice.say({ type: "replyDelta", text: "spoken", delta: "oken" });
        await log("saying sp", "saying spoken");
        voice[away]();
        await log("saying sp", "saying spoken", "switch pipeline", "reply typed: two");
        await micOff();
        await asked("two");
        await call("end");
      });
    }

    await t.test("the next answer covers what was typed during the last", async () => {
      await open(true);
      await type("one");
      voice.say({ type: "reply", text: "first" });
      await log("reply first");
      await type("two");
      voice.say({ type: "state", state: "listening" });
      voice.say({ type: "reply", text: "second" });
      await log("reply first", "reply second");
      voice.hangUp();
      await log("reply first", "reply second", "switch pipeline");
      await call("type", "later");
      await asked("later");
      await call("end");
    });

    await t.test("one that fails is not tried again, and ends it", async () => {
      await open(true);
      await type("one", "two", "three");
      refuse = "rate_limited";
      voice.hangUp();
      await log("switch pipeline", "error rate_limited why not");
      refuse = null;
      await call("type", "later");
      await log("switch pipeline", "error rate_limited why not", "reply typed: later");
      await asked("one", "later");
      await micOff();
      await call("end");
    });

    await t.test("what the viewer stopped isn't asked", async () => {
      await open(true);
      await type("one");
      await call("interrupt");
      voice.hangUp();
      await log("switch pipeline");
      await call("type", "later");
      await asked("later");
      await call("end");

      await open(true);
      await type("one", "two");
      const h = hold();
      voice.hangUp();
      await asked("one");
      await call("interrupt");
      h.go();
      await log("switch pipeline", "reply typed: one");
      await call("type", "later");
      await asked("one", "later");
      await call("end");
    });

    await t.test("nor is what magpie wouldn't send", async () => {
      await open(true);
      await type("one");
      voice.say({ type: "error", code: "not_granted", message: "no" });
      voice.hangUp();
      await log("error not_granted no", "switch pipeline");
      await call("type", "later");
      await asked("later");
      await call("end");
    });

    await t.test("the viewer hangs up: nothing more is asked", async () => {
      for (const end of [() => page.locator(".call-bar button.primary").click(), () => call("end")]) {
        await open(true);
        const id = "c" + calls;
        await type("one", "two");
        await end();
        await micOff();
        await until("ended", () => ended.includes(id));
        await voice.gone;
        await call("mute", true); // to the shell and back
        assert.deepEqual(turns, []);
        assert.deepEqual(await frame.evaluate(() => window.log), []);
      }
    });

    await t.test("nor is an answer still on its way given to the next call", async () => {
      await open(true);
      voice.hangUp();
      await log("switch pipeline");
      const h = hold();
      const late = frame.evaluate(() => window.call("type", "slow"));
      await asked("slow");
      await call("end");
      await open(true);
      h.go();
      await late;
      assert.deepEqual(await frame.evaluate(() => window.log), []);
      await call("end");
    });

    await t.test("a microphone allowed too late is let go", async () => {
      await open(false);
      voice.hangUp();
      await log("switch pipeline");
      await page.evaluate(() => window.mics.at(-1).give());
      await micOff();
      await call("end");

      await open(false); // the viewer hangs up, and calls again
      await call("end");
      await open(true);
      await page.evaluate(() => window.mics.at(-2).give());
      await page.waitForFunction(() => window.mics.at(-2).track.readyState === "ended");
      assert.equal(await page.evaluate(() => window.mics.at(-1).track.readyState), "live");
      await call("end");
      await micOff();
    });

    await t.test("a microphone that doesn't open says why, and the voice goes on", async () => {
      for (const [name, code, why] of [["NotAllowedError", "not_granted", "the microphone isn't allowed"], ["NotFoundError", "upstream_error", "no microphone was found"], ["NotReadableError", "upstream_error", "the microphone didn't open"]]) {
        await open(false);
        await reads(".call-why", "");
        await page.evaluate((n) => window.mics.at(-1).refuse(n), name);
        await log(`error ${code} ${why}: no mic`);
        await deaf(why);
        await type("one");
        voice.say({ type: "reply", text: "spoken" });
        voice.say({ type: "state", state: "listening" });
        await log(`error ${code} ${why}: no mic`, "reply spoken");
        await deaf(why);
        await call("end");
        await reads(".call-why", "");
      }

      await open(true); // unplugged
      await page.waitForFunction(() => window.mics.at(-1).track.onended);
      await page.evaluate(() => window.mics.at(-1).track.dispatchEvent(new Event("ended")));
      await log("error upstream_error the microphone stopped");
      await deaf("the microphone stopped");
      await micOff();
      await call("end");

      await page.evaluate(() => { window.noMic = true; });
      await frame.evaluate(() => { window.log = []; return window.go(); });
      await log("error unavailable this browser can't use a microphone");
      await deaf("this browser can't use a microphone");
      await call("end");
      await page.evaluate(() => { window.noMic = false; });
    });

    await t.test("the microphone is sent at the rate the model listens at", async () => {
      await open(false);
      await page.locator(".call-bar .what").click(); // sound runs once the page is touched
      await call("end");
      const from = await page.evaluate(() => new AudioContext().sampleRate);
      for (micRate of [16000, undefined]) {
        await open(true);
        await until("heard sound", () => heard.some((m) => m.type === "audio"));
        const n = Buffer.from(heard.find((m) => m.type === "audio").data, "base64").length / 2;
        const want = [2048, 4096].map((k) => Math.floor(k / (from / (micRate || 24000)))); // a worklet's, a script's
        assert.ok(want.includes(n), `at ${micRate}: ${n} samples a piece, not ${want}`);
        await call("end");
      }
    });

    await t.test("Unmute tries the microphone again, and the call hears once it opens", async () => {
      const unmute = async () => {
        await reads(".call-bar button", "Unmute");
        const n = await page.evaluate(() => window.mics.length);
        await page.locator(".call-bar button").first().click();
        await page.waitForFunction((n) => window.mics.length === n + 1, n);
      };
      await open(false);
      await page.evaluate(() => window.mics.at(-1).refuse("NotReadableError"));
      await deaf("the microphone didn't open");
      await page.evaluate(() => document.querySelector(".call-why").remove()); // it has gone by itself
      await unmute();
      await page.evaluate(() => window.mics.at(-1).refuse("NotReadableError"));
      await deaf("the microphone didn't open"); // told again
      await unmute();
      await page.evaluate(() => window.mics.at(-1).give());
      await reads(".call-bar .what", "Voice call");
      await reads(".call-why", "");
      await reads(".call-bar button", "Mute");
      voice.hangUp();
      await deaf("the voice connection ended");
      await micOff();
      await call("end");
    });

    await t.test("a voice that isn't there says why", async () => {
      const switched = async (...want) => assert.deepEqual(await frame.evaluate(() => window.switched), want);
      await open(false);
      voice.hangUp();
      await log("switch pipeline");
      await switched("upstream_error", "the voice connection ended");
      await deaf("the voice connection ended");
      await page.evaluate(() => window.mics.at(-1).refuse("NotAllowedError")); // asked for nothing by now
      await call("type", "later");
      await log("switch pipeline", "reply typed: later");
      await deaf("the voice connection ended");
      await call("end");

      await open(true); // its last word is why
      voice.say({ type: "error", code: "rate_limited", message: "out of it" });
      voice.hangUp();
      await log("error rate_limited out of it", "switch pipeline");
      await switched("rate_limited", "out of it");
      await deaf("out of it");
      await call("end");

      await open(true); // what it got over isn't
      voice.say({ type: "error", code: "upstream_error", message: "a hiccup" });
      voice.say({ type: "reply", text: "spoken" });
      await log("error upstream_error a hiccup", "reply spoken");
      await reads(".call-why", "");
      voice.hangUp();
      await deaf("the voice connection ended");
      await call("end");

      await open(true); // an answer that failed, on a call that goes on
      voice.say({ type: "error", code: "upstream_error", message: "no answer", unanswered: true });
      await log("error upstream_error no answer");
      await reads(".call-why", "no answer");
      await reads(".call-bar .what", "Voice call");
      await call("end");

      noDial = true;
      turns = [];
      await frame.evaluate(() => { window.log = []; return window.go(); });
      await log("switch pipeline");
      await switched("upstream_error", "the voice model didn't connect");
      await deaf("the voice model didn't connect");
      await call("type", "one");
      await log("switch pipeline", "reply typed: one");
      await asked("one");
      await call("end");
      noDial = false;
    });

    await t.test("it is asked as any typed turn is, with the viewer's token", async () => {
      await open(true);
      await type("same");
      posts = [];
      voice.hangUp();
      await log("switch pipeline", "reply typed: same");
      await call("type", "same");
      await log("switch pipeline", "reply typed: same", "reply typed: same");
      assert.equal(posts.length, 2);
      assert.deepEqual(posts[0], posts[1]);
      assert.equal(posts[0][0], api + "/call");
      assert.equal(posts[0][1].t, "stok");
      assert.equal(posts[0][1].callId, "c" + calls);
      await call("end");
    });
    assert.deepEqual(errors, []);
  });
}
