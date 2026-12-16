// Run with Node's test runner and Playwright on the module path; see README.md.
// 1. Plugin subscription accounts (such as Antigravity (agy TUI)) show their
//    plan chip on the provider row and each account row, and pick up a plan
//    reported by /api/login/usage on refresh (falling back to "signed in"
//    when unknown).
// 2. Clicking "Finish sign-in" while the callback request is in flight shows
//    the .saving spinner and "Signing in…" ("正在登录…") with aria-busy="true",
//    restores "Finish sign-in" on error so the user can retry, and keeps
//    spinning after 204 until the sign-in flow completes.
// English and Chinese, wide (1100px) and narrow (420px), Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

const W = {
  en: {
    signedIn: "signed in",
    addAnother: "Add another Antigravity (agy TUI) account",
    code: "Code",
    finish: "Finish sign-in",
    signingIn: "Signing in…",
  },
  zh: {
    signedIn: "已登录",
    addAnother: "添加另一个 Antigravity (agy TUI) 账号",
    code: "验证码",
    finish: "完成登录",
    signingIn: "正在登录…",
  },
};

function makeProviders(logins) {
  return {
    providers: [{
      id: "agy-tui",
      name: "Antigravity (agy TUI)",
      icon: "generic",
      chat: "plugin://agy-tui/v1",
      models: [{ id: "gemini-4-neon", name: "Gemini 4 Neon", on: true }],
      agents: [],
      fallback: [],
      headers: {},
      keyList: [],
      key: {},
      account: {
        agent: "agy-tui",
        agentName: "Antigravity (agy TUI)",
        agentIcon: "generic",
        builtin: "agy-tui",
        user: logins[0].user,
        plan: logins[0].plan,
        logins,
      },
    }],
    presets: [],
    excluded: [],
    gateway: { running: true, window: true },
    plugins: [{
      id: "agy-tui",
      pid: "agy-tui",
      name: "Antigravity (agy TUI)",
      icon: "generic",
      spec: "@magpie-community/opencode-agy-tui-auth",
      signedIn: true,
      models: 1,
      methods: [{ type: "oauth", label: "Sign in with Google", labels: { zh: "使用 Google 登录" } }],
    }],
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: agy-tui shows subscription plans and Finish sign-in shows loading animation`, async (t) => {
        const w = W[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));

        let logins = [
          { user: "pro@example.com", plan: "Google AI Pro", active: true, on: true },
          { user: "ultra@example.com", plan: "", active: false, on: true },
          { user: "plain@example.com", plan: "", active: false, on: true },
        ];
        const usage = {
          "pro@example.com": { plan: "Google AI Pro", windows: [{ name: "5 hours", used: 10 }] },
          // ultra@example.com has no saved plan yet, but usage reports Google AI Ultra
          "ultra@example.com": { plan: "Google AI Ultra", windows: [{ name: "5 hours", used: 5 }] },
          "plain@example.com": { windows: [{ name: "5 hours", used: 0 }] },
        };
        let signState = { id: "ag1", agent: "agy-tui", state: "waiting", url: "https://accounts.google.com/o/oauth2/auth?state=s", pasteCode: true };
        let cbAttempt = 0;
        let releaseCb = null;
        let cbHeld = null;

        await page.route("**/*", async (route) => {
          const req = route.request();
          const url = new URL(req.url());
          const json = (data, status = 200) => route.fulfill({ status, json: data });
          if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
          if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
          if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
          if (url.pathname === "/api/providers") return json(makeProviders(logins));
          if (url.pathname === "/api/plugins") return json({ plugins: [] });
          if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
          if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
          if (url.pathname === "/api/usage/quotas") return json([]);
          if (url.pathname === "/api/login/usage") return json(usage);
          if (url.pathname === "/api/plugin-signin/prompt") return json({ prompt: null, inputs: {} });
          if (url.pathname === "/api/plugin-signin") return json(signState);
          if (url.pathname === "/api/signin/ag1") return json(signState);
          if (url.pathname === "/api/signin/ag1/callback") {
            cbAttempt++;
            const attempt = cbAttempt;
            await new Promise((resolve) => {
              releaseCb = resolve;
              if (cbHeld) { const fn = cbHeld; cbHeld = null; fn(); }
            });
            if (attempt === 1) return json({ error: "invalid auth code" }, 400);
            logins = [...logins, { user: "new@example.com", plan: "Google AI Ultra", active: false, on: true }];
            signState = { ...signState, state: "done", user: "new@example.com" };
            return route.fulfill({ status: 204, body: "" });
          }
          if (url.pathname.startsWith("/api/")) return json({});
          const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
          const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
          try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
        });

        await page.goto("http://magpie.test/?view=providers");
        const provRow = page.locator(".row.provider", { hasText: "Antigravity (agy TUI)" }).first();
        await provRow.waitFor();
        assert.equal((await provRow.locator(".acct-plan").textContent()).trim(), "Google AI Pro");

        // Open editor: saved plan, usage-updated plan, and fallback "signed in"
        await provRow.click();
        const modal = page.locator("#modal .editor");
        const rowOf = (email) => modal.locator(`.accts .acc[data-account-id="${email}"]`);
        await rowOf("pro@example.com").waitFor();
        await page.waitForFunction(() => document.querySelector('#modal .editor .accts .acc[data-account-id="ultra@example.com"] .plan')?.textContent?.trim() === "Google AI Ultra");
        assert.equal((await rowOf("pro@example.com").locator(".acc-line > .plan").textContent()).trim(), "Google AI Pro");
        assert.equal((await rowOf("ultra@example.com").locator(".acc-line > .plan").textContent()).trim(), "Google AI Ultra");
        assert.equal((await rowOf("plain@example.com").locator(".acc-line > .plan").textContent()).trim(), w.signedIn);

        // Start adding another account -> pasteCode sign-in box
        await modal.getByRole("button", { name: w.addAnother }).click();
        const box = modal.locator(".signing");
        const codeInput = box.getByRole("textbox", { name: w.code });
        const submit = box.locator(".callback-form button[type=submit]");
        await codeInput.waitFor();
        assert.equal((await submit.textContent()).trim(), w.finish);
        assert(await submit.isDisabled());

        // Attempt 1: error -> shows loading spinner while pending, then restores button and error
        await codeInput.fill("bad-code");
        const held1 = new Promise((r) => { cbHeld = r; });
        await submit.click();
        await held1;
        assert.equal(await submit.getAttribute("aria-busy"), "true");
        assert(await submit.evaluate((b) => b.classList.contains("saving")));
        assert.equal(await submit.locator("svg").count(), 1);
        assert.equal((await submit.textContent()).trim(), w.signingIn);
        assert(await submit.isDisabled());
        assert(await codeInput.isDisabled());
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, "no horizontal scroll while loading");

        releaseCb();
        await box.locator(".why", { hasText: "invalid auth code" }).waitFor();
        assert.equal(await submit.getAttribute("aria-busy"), null);
        assert.equal(await submit.locator("svg").count(), 0);
        assert.equal((await submit.textContent()).trim(), w.finish);
        assert(await submit.isEnabled());
        assert(await codeInput.isEnabled());

        // Attempt 2: success -> shows loading spinner while pending, completes sign-in and displays new account's plan
        await codeInput.fill("good-code");
        const held2 = new Promise((r) => { cbHeld = r; });
        await submit.click();
        await held2;
        assert.equal(await submit.getAttribute("aria-busy"), "true");
        assert.equal(await submit.locator("svg").count(), 1);
        assert.equal((await submit.textContent()).trim(), w.signingIn);

        releaseCb();
        await rowOf("new@example.com").waitFor();
        assert.equal((await rowOf("new@example.com").locator(".acc-line > .plan").textContent()).trim(), "Google AI Ultra");
        assert.deepEqual(errors, []);
      });
    }
  }
}
