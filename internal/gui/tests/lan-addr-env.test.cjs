// Run with Node's test runner and Playwright on the module path; see README.md.
// Share on local network while MAGPIE_ADDR puts the gateway on the network
// (rael_tao on X: the switch said Off and the gateway still listened on
// [::] after a restart). Docker's image and a service that carried
// MAGPIE_ADDR listen on every address whatever the switch says, so the row
// says On, can't be switched, and says what keeps the gateway on this
// computer: in a container, publishing the port on 127.0.0.1; elsewhere,
// MAGPIE_ADDR set to 127.0.0.1 or unset. Off the network, the switch is as
// it was. The rows sharing has follow it there too: the address, and Join
// with a password with its link (corndogjpn2 on X asked how others are let
// in, and a Docker magpie showed neither). No backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

function settingsPayload(over) {
  return {
    theme: "light", lang: "en", tray: "panel", quotaLeft: false, currency: "usd",
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "/config/magpie", gateway: "http://0.0.0.0:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], imageGenModels: [], workbuddyCheckins: [],
    lan: false, lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    ...over,
  };
}

function server(lang, over, posts) {
  const s = settingsPayload({ lang, ...over });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: s.fx });
    if (url.pathname === "/api/settings/lan") { posts.push(route.request().postDataJSON()); return json(s); }
    if (url.pathname === "/api/settings/join") {
      const body = route.request().postDataJSON();
      posts.push(body);
      s.joinOn = !!body.password;
      return json(s);
    }
    if (url.pathname === "/api/settings") return json(s);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: {
    container: "MAGPIE_ADDR=0.0.0.0:3425 listens on every address in this container: publish the port as -p 127.0.0.1:3425:3425 to keep the gateway on this computer",
    service: "MAGPIE_ADDR=0.0.0.0:3999 has the gateway listen on the network whatever is set here: set it to 127.0.0.1:3999, or unset it, and restart magpie to keep the gateway on this computer",
  },
  zh: {
    container: "网关在此容器的所有地址上监听（MAGPIE_ADDR=0.0.0.0:3425）。发布端口时使用 -p 127.0.0.1:3425:3425，则只有这台电脑可以访问",
    service: "MAGPIE_ADDR=0.0.0.0:3999 让网关在网络上监听，与这里的设置无关：把它设为 127.0.0.1:3999 或去掉，再重启 magpie，网关就只在这台电脑上",
  },
  "zh-TW": {}, ja: {}, de: {},
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": MAGPIE_ADDR on the network: Share says On and what turns it off", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (lang, over, width = 900, at = "http://127.0.0.1:3430") => {
      const page = await (await browser.newContext({ viewport: { width, height: 600 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, over, posts));
      await watchSettingsReads(page);
      await page.goto(at + "/?view=settings&tab=network");
      await settingsDrawn(page);
      const row = page.locator("#lanList .row.pref").first();
      await row.waitFor();
      return { page, errors, posts, row };
    };
    const english = {};
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(lang, async () => {
        for (const [kind, over] of [
          ["container", { addrEnv: "0.0.0.0:3425", onNetwork: true, inContainer: true }],
          ["service", { addrEnv: "0.0.0.0:3999", onNetwork: true, port: 3999, gateway: "http://0.0.0.0:3999" }],
        ]) {
          for (const width of [900, 380]) {
            const { page, errors, posts, row } = await open(lang, over, width);
            const sub = (await row.locator(".sub").textContent()).trim();
            if (lang === "en") english[kind] = sub;
            if (words[lang][kind]) assert.equal(sub, words[lang][kind]);
            else {
              assert(sub.includes("MAGPIE_ADDR=" + over.addrEnv), sub);
              assert.notEqual(sub, english[kind], lang + " left in English");
            }
            const opts = row.locator(".segs .opt");
            assert.deepEqual(await opts.evaluateAll((bs) => bs.map((b) => [b.dataset.seg, b.getAttribute("aria-pressed"), b.disabled])),
              [["off", "false", true], ["on", "true", true]]);
            // a click as the reader's would land: a disabled button takes none
            await opts.first().evaluate((b) => b.click());
            for (let i = 0; i < 10; i++) await page.waitForTimeout(20);
            assert.deepEqual(posts, [], "a switch that can't turn it off posted");
            // the row's text stays inside the page
            const box = await row.boundingBox();
            assert(box && box.x >= 0 && box.x + box.width <= width + 1, `row overflows at ${width}: ${JSON.stringify(box)}`);
            assert.deepEqual(errors, []);
            await page.context().close();
          }
        }
        // MAGPIE_ADDR on this computer, or unset: the switch is as it was
        for (const over of [{}, { addrEnv: "127.0.0.1:3426", gateway: "http://127.0.0.1:3426" }]) {
          const { page, errors, posts, row } = await open(lang, over);
          const opts = row.locator(".segs .opt");
          assert.deepEqual(await opts.evaluateAll((bs) => bs.map((b) => [b.dataset.seg, b.getAttribute("aria-pressed"), b.disabled])),
            [["off", "true", false], ["on", "false", false]]);
          // nobody else reaches it, so there is nothing to join
          assert.equal(await page.locator("#lanList .row").count(), 1);
          await opts.nth(1).click();
          for (let i = 0; i < 250 && !posts.length; i++) await page.waitForTimeout(20);
          assert.deepEqual(posts, [{ on: true }]);
          assert.deepEqual(errors, []);
          await page.context().close();
        }
      });

      // the address and the join password under the held switch, as when it
      // is shared: a service on this computer, and Docker's image, whose
      // own 172.17.x address and its bridge's reach nothing from another
      // computer. Opened at the host's address, both rows say that one;
      // opened on the host itself, magpie knows no address others reach,
      // and the link's row offers none (a link to 172.17.0.1 was one a
      // colleague could never open), only where they open it;
      // MAGPIE_PUBLIC_URL is the address wherever the page is opened.
      const docker = { addrEnv: "0.0.0.0:3425", onNetwork: true, inContainer: true, lanURLs: ["http://172.17.0.2:3425"], lanContainer: true, lanContainerHost: "http://172.17.0.1:3425" };
      const named = { ...docker, lanURLs: ["https://magpie.example.com"], publicURL: "https://magpie.example.com", publicKind: "", lanContainer: false };
      await t.test(lang + ": the address and the join password follow", async () => {
        for (const [kind, over, at, base, link, offered] of [
          ["container", docker, "http://192.0.2.20:3425", "http://192.0.2.20:3425", "http://192.0.2.20:3425/join", ["http://192.0.2.20:3425/v1", "http://172.17.0.1:3425/v1"]],
          ["container-localhost", docker, "http://localhost:3425", "http://172.17.0.1:3425", ""],
          ["container-no-bridge", { ...docker, lanContainerHost: "" }, "http://127.0.0.1:3425", "http://172.17.0.2:3425", ""],
          ["public", named, "http://192.0.2.20:3425", "https://magpie.example.com", "https://magpie.example.com/join"],
          ["public-localhost", named, "http://localhost:3425", "https://magpie.example.com", "https://magpie.example.com/join"],
          ["service", { addrEnv: "0.0.0.0:3999", onNetwork: true, port: 3999, gateway: "http://127.0.0.1:3999", lanURLs: ["http://192.0.2.5:3999", "http://192.0.2.6:3999"] }, "http://127.0.0.1:3430", "http://192.0.2.5:3999", "http://192.0.2.5:3999/join", ["http://192.0.2.5:3999/v1", "http://192.0.2.6:3999/v1"]],
        ]) {
          for (const width of [980, 390]) {
            const { page, errors, posts, row } = await open(lang, over, width, at);
            const shot = async (name) => {
              if (!process.env.ARTIFACT_DIR) return;
              await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
              await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${kind}-${width}-${name}.png`) });
            };
            // the switch is still held, and first
            assert.deepEqual(await row.locator(".segs .opt").evaluateAll((bs) => bs.map((b) => [b.getAttribute("aria-pressed"), b.disabled])),
              [["false", true], ["true", true]]);
            const address = page.locator("#lanList .lan-address-text, #lanList .lan-interface .lan-url");
            assert.equal((await address.textContent()).trim(), base + "/v1");
            assert.equal(await page.locator("#lanList .lan-container").count(), over.lanContainer ? 1 : 0);
            if (offered) {
              await page.locator("#lanList .lan-interface").click();
              const names = page.locator(".proto-menu .pm-item .pm-name");
              await names.first().waitFor();
              assert.deepEqual((await names.allTextContents()).map((x) => x.trim()), offered);
              await page.keyboard.press("Escape");
            }
            const join = page.locator("#lanList .join-row"), field = join.locator("input.join-pw");
            assert.equal(await page.locator("#lanList .join-link-row").count(), 0);
            await reach(page, field);
            await field.fill("correct horse");
            const go = join.locator("button").first();
            await reach(page, go);
            await go.click();
            const row2 = page.locator("#lanList .join-link-row");
            await row2.waitFor();
            // what the row offers, and the line in sight, not one a hover brings
            const offers = async () => ({
              link: await row2.locator("code").allTextContents(),
              copy: await row2.locator("button").count(),
              said: await row2.locator(".sub").evaluateAll((els) => els.filter((e) => e.getBoundingClientRect().height > 8).map((e) => e.textContent)),
            });
            const at172 = () => page.evaluate(() => [...document.querySelectorAll("body *")]
              .filter((e) => [e.textContent, ...[...e.attributes].map((a) => a.value)].some((x) => /172\.17[\d.:]*\/join/.test(x))).map((e) => e.className));
            const want = link ? { link: [link], copy: 1, said: [] }
              : { link: [], copy: 0, said: [await page.evaluate((x) => t(x), "Other devices open it at the host’s own address, which MAGPIE_PUBLIC_URL puts here")] };
            assert.deepEqual(await offers(), want, kind);
            assert.deepEqual(await at172(), [], kind);
            if (!link && lang !== "en") assert.doesNotMatch(want.said[0], /Other devices/, lang + " left in English");
            assert.deepEqual(posts, [{ password: "correct horse" }]);
            const bad = await page.evaluate(() => {
              const right = document.querySelector("#lanList").getBoundingClientRect().right + 0.5;
              return [...document.querySelectorAll("#lanList .row *")]
                .filter((e) => e.getBoundingClientRect().right > right && !e.closest("code")).map((e) => e.className)
                .concat(document.documentElement.scrollWidth > innerWidth ? ["page scrolls sideways"] : []);
            });
            assert.deepEqual(bad, [], `${kind} ${width}`);
            assert.deepEqual(errors, []);
            await page.setViewportSize({ width, height: 900 });
            await shot("joined");
            // another address picked: the link goes to it when others reach
            // it, and stays where they do when it is the other containers'
            if (offered) {
              for (const n of [1, 0]) {
                const pick = page.locator("#lanList .lan-interface");
                await reach(page, pick);
                await pick.click();
                await page.locator(".proto-menu .pm-item").nth(n).click();
                assert.equal((await address.textContent()).trim(), offered[n]);
                const to = offered[n].replace(/\/v1$/, "/join");
                assert.deepEqual(await offers(), { ...want, link: [to.includes("//172.17.") ? link : to] }, `${kind} picked ${offered[n]}`);
                assert.deepEqual(await at172(), [], kind);
              }
            }
            assert.deepEqual(errors, []);
            await page.context().close();
          }
        }
      });
    }
  });
}
