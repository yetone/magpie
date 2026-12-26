// Run with Node's test runner and Playwright on the module path; see README.md.
// The failed check-in alert (join_xin on X): Settings › Usage's Alerts has
// one switch for it, On until turned off, after the reset reminder; Off
// saves checkinAlertOff, another setting saved later keeps it, On saves
// false, and no click moves the page. Every language, wide and narrow; the
// API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

function server(lang, posts, start) {
  const fixed = {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", dock: false, dockWindow: false, proxy: "",
    redact: false, redactPersonal: false, redactWords: [], codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "",
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "", version: "0.1.900", dir: "~/.config/magpie",
    gateway: "http://127.0.0.1:3425", proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false }, turnDoneAlert: 0, ...start,
  };
  let cur = fixed;
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: fixed.fx });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const body = req.postDataJSON();
        posts.push(body);
        cur = { ...fixed, ...body };
      }
      return json(cur);
    }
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
  en: { name: "Failed check-in alert", off: "Off", on: "On", denied: "Notifications are turned off for magpie in the system's settings",
    sub: "A notification when an account's automatic check-in keeps failing or needs you to do something" },
  zh: { name: "签到失败提醒", off: "关闭", on: "开启", denied: "系统设置里关闭了 magpie 的通知",
    sub: "账号的自动签到多次失败，或需要你操作时通知" },
  "zh-TW": { name: "簽到失敗提醒", sub: "帳號的自動簽到多次失敗，或需要你操作時通知" },
  ja: { name: "チェックイン失敗通知", sub: "アカウントの自動チェックインが失敗し続けたとき、または操作が必要なときに通知" },
  de: { name: "Warnung bei Check-in-Fehlern",
    sub: "Eine Benachrichtigung, wenn der automatische Check-in eines Kontos wiederholt fehlschlägt oder eine Aktion von Ihnen erfordert" },
  ko: { name: "출석체크 실패 알림", sub: "자동 출석체크가 계속 실패하거나 직접 처리해야 하는 계정이 있을 때 알림" },
};

async function load(page, handler) {
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  await page.route("**/*", handler);
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/?view=settings&tab=usage");
  await settingsDrawn(page); // rows found are the ones that stay (#1659)
  await page.locator("#checkinAlertSegs .opt").first().waitFor();
}

async function open(t, engine, lang, width, posts, start) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await load(page, server(lang, posts, start));
  return { browser, page, errors };
}

// pictures are of the group as it opens, at the two widths it is looked at
async function pictures(browser, engine, lang, dir) {
  await fs.mkdir(dir, { recursive: true });
  for (const width of [980, 420]) {
    const page = await (await browser.newContext({ viewport: { width, height: 1200 }, reducedMotion: "reduce" })).newPage();
    await load(page, server(lang, [], {}));
    await page.waitForTimeout(400);
    await page.locator("#alertHead").evaluate((e) => e.scrollIntoView({ block: "start" }));
    const [a, b] = [await page.locator("#alertHead").boundingBox(), await page.locator("#alertList").boundingBox()];
    await page.screenshot({ path: path.join(dir, `${engine}-${lang}-${width}-checkin-alert.png`),
      clip: { x: 0, y: a.y, width, height: Math.min(1200, b.y + b.height + 12) - a.y } });
    await page.context().close();
  }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const width of [980, 380]) {
      test(`${engine} ${lang} ${width}px: the failed check-in alert is on until turned off`, async (t) => {
        const posts = [], w = words[lang];
        const { browser, page, errors } = await open(t, engine, lang, width, posts, {});
        if (process.env.ARTIFACT_DIR && width > 900) await pictures(browser, engine, lang, process.env.ARTIFACT_DIR);
        const posted = async (n) => { for (let i = 0; i < 100 && posts.length < n; i++) await page.waitForTimeout(20); assert.equal(posts.length, n, "posts"); return posts[n - 1]; };
        const opts = page.locator("#checkinAlertSegs .opt"), on = page.locator("#checkinAlertSegs .opt.on");

        assert.equal((await page.locator("#checkinAlertRow .name").textContent()).trim(), w.name);
        assert.equal((await page.locator("#checkinAlertSub").textContent()).trim(), w.sub);
        assert.equal(await opts.count(), 2, "Off and On, nothing else to set");
        assert.equal(await page.locator("#checkinAlertRow :is(select, input)").count(), 0);
        if (w.on) assert.deepEqual(await opts.allTextContents(), [w.off, w.on]);
        assert.equal(await opts.nth(1).evaluate((e) => e.classList.contains("on")), true, "on until turned off");
        assert.deepEqual(await page.locator("#alertList > .row").evaluateAll((rs) => rs.slice(0, 5).map((r) => r.id)),
          ["usageAlertRow", "balanceAlertRow", "resetReminderRow", "checkinAlertRow", "turnDoneRow"]);
        // nothing of the row runs past the page's edge
        const over = await page.evaluate(() => {
          const row = document.querySelector("#checkinAlertRow").getBoundingClientRect();
          return [...document.querySelectorAll("#checkinAlertRow *")].filter((e) => e.getBoundingClientRect().right > Math.min(row.right, innerWidth) + 1).map((e) => e.className || e.id);
        });
        assert.deepEqual(over, [], "nothing past the edge");

        const scrolled = () => page.locator("#view-settings").evaluate((v) => v.scrollTop);
        const click = async (l) => {
          await reach(page, l);
          const top = await scrolled();
          await l.click();
          return top;
        };
        let top = await click(opts.nth(0));
        assert.equal((await posted(1)).checkinAlertOff, true, "Off saves it off");
        await page.waitForTimeout(300);
        assert.equal(await on.textContent(), await opts.nth(0).textContent());
        assert.equal(await scrolled(), top, "the click moved the page");

        // another setting saved later keeps it
        top = await click(page.locator("#turnDoneSegs .opt").nth(1));
        const next = await posted(2);
        assert.equal(next.checkinAlertOff, true, "kept by another save");
        assert.equal(next.turnDoneAlert, 60);
        await page.waitForTimeout(300);
        assert.equal(await scrolled(), top, "no click moved the page");

        await click(opts.nth(1));
        assert.equal((await posted(3)).checkinAlertOff, false, "On saves it on");
        assert.deepEqual(errors, []);
      });
    }
  }
  test(`${engine}: turned off it shows so, and says when the system shows no notification`, async (t) => {
    const { page, errors } = await open(t, engine, "zh", 980, [], { checkinAlertOff: true, notifyProblem: "denied" });
    assert.equal(await page.locator("#checkinAlertSegs .opt.on").textContent(), words.zh.off);
    assert.equal(await page.locator("#checkinAlertSub .warn").textContent(), words.zh.denied);
    assert.deepEqual(errors, []);
  });
}
