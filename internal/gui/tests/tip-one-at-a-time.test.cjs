// Run with Node's test runner and Playwright on the module path; see README.md.
// One tip at a time (chen on Discord, v0.1.6707: in a provider editor's
// Accounts, an account's meter showed its reset in the browser's tooltip
// while the field's card, "…moves on to the next when one is out of quota
// or fails", stayed up beside it, one over the other; the same on its Cap
// pill). In both engines, narrow and wide, in every language:
// - resting on the Accounts field's name shows its card (settingshints.js);
// - the pointer on to a meter or the Cap pill, each with a title of its
//   own, takes the card away, and resting there doesn't bring it back;
// - off them, on the name again, it comes back;
// - on an account's line, whose title ("Drag to reorder") is the line's,
//   the card shows (the owner, 12-05) and says it, and the line holds no
//   title while the pointer is on it; off it, the title is back;
// - one of the app's own tips (role="tooltip") coming up takes it away,
//   and while one is up the card doesn't show;
// - text cut short in a place that draws a tip of its own (data-own-tip)
//   gets no title of its whole text; elsewhere it still does (#721); in a
//   row the card explains, the card says the whole text over its line.
// The browser's own tooltip isn't in the page, so what is checked is the
// card giving way to whatever brings one up.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const inHours = (h) => new Date(Date.now() + h * 3600e3 + 60e3).toISOString();
const codex = () => ({
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "", on: true }],
  agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: {
    agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS",
    logins: [
      { user: "me@example.com", plan: "PLUS", active: true, on: true },
      { user: "friend@example.com", plan: "PLUS", on: true },
    ],
  },
  accountCaps: { "me@example.com": 90 },
});
const win = (name, used, h) => ({ name, capId: name.toLowerCase(), used, resetsAt: inHours(h), capped: true });
const usage = () => ({
  "me@example.com": { provider: "codex", windows: [win("5 hours", 59, 4), win("Weekly", 10, 100)] },
  "friend@example.com": { provider: "codex", windows: [win("5 hours", 20, 4), win("Weekly", 30, 100)] },
});

function serve(lang) {
  const providers = { providers: [codex()], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/login/usage") return json(url.searchParams.get("agent") === "codex" ? usage() : {});
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

// longer than the card's 450ms wait, and than the browser's own tooltip's
const REST = 900;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of (process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420])) {
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
      const label = `${engine} ${width} ${lang}`;
      const open = async (t, name) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        let page;
        t.after(async () => {
          if (process.env.ARTIFACT_DIR && page) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-${name}-tip-one.png`) });
          }
          await browser.close();
        });
        page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Codex" }).first().click();
        await page.locator(".editor .accts .acc .aq-w").first().waitFor();
        return { page, errors };
      };

      test(`${label}: the Accounts field's card gives way to a meter's and the Cap pill's tooltips`, async (t) => {
        const { page, errors } = await open(t, "accounts");
        const fld = page.locator(".editor.roomy .fld", { has: page.locator(".accts") });
        const name = fld.locator("xpath=preceding-sibling::label[1]");
        const line = (await fld.locator(":scope > .hint.expl").textContent()).trim();
        assert.ok(line.length > 20, "Accounts has its line");
        const acc = page.locator('.editor .accts .acc[data-account-id="me@example.com"]');
        const meter = acc.locator('.aq-set[role="button"]').first();
        const pill = acc.locator(".acap");
        for (const b of [meter, pill]) assert.ok((await b.getAttribute("title"))?.trim(), "the meter and the pill have titles");
        const card = page.locator(".set-hint");
        const up = () => card.evaluate((c) => !c.hidden && c.classList.contains("on"));
        const shows = async () => {
          await page.locator(".set-hint.on").waitFor();
          assert.ok((await card.textContent()).includes(line), "the card says another field's line");
        };
        const stays = async (what) => {
          await page.waitForFunction(() => document.querySelector(".set-hint").hidden);
          await page.waitForTimeout(REST);
          assert.equal(await up(), false, `the card is up beside ${what}`);
        };

        await name.scrollIntoViewIfNeeded();
        await page.mouse.move(1, 1);
        for (const [b, what] of [[meter, "the meter's tooltip"], [pill, "the Cap pill's tooltip"]]) {
          await name.hover();
          await shows();
          await b.scrollIntoViewIfNeeded();
          await b.hover();
          await stays(what);
          // along it, to the text inside it: still away
          const box = await b.boundingBox();
          await page.mouse.move(box.x + box.width * 0.3, box.y + box.height / 2, { steps: 3 });
          await page.waitForTimeout(REST);
          assert.equal(await up(), false, `the card came back over ${what}`);
        }
        // off them, on the field's name: it comes back
        await name.hover();
        await shows();

        // an account's line: its title is the line's, said in the card
        const drag = (await acc.getAttribute("title"))?.trim();
        assert.ok(drag, "the account's line has its title");
        await acc.scrollIntoViewIfNeeded();
        const spot = await acc.evaluate((a) => {
          const b = a.getBoundingClientRect();
          for (let y = b.top + 2; y < b.bottom; y += 4) for (let x = b.left + 2; x < b.right; x += 6) {
            const n = document.elementFromPoint(x, y);
            if (n && a.contains(n) && n.closest("[title]") === a) return { x, y };
          }
          return null;
        });
        assert.ok(spot, "the account has a spot with only its line's title");
        await page.mouse.move(1, 1);
        await page.mouse.move(spot.x, spot.y, { steps: 2 });
        await page.locator(".set-hint.on").waitFor();
        assert.ok((await card.textContent()).includes(drag), "the card doesn't say the line's title");
        assert.equal(await acc.getAttribute("title"), null, "the line's title is up beside the card");
        await page.mouse.move(1, 1);
        await page.waitForFunction((d) => document.querySelector('.editor .accts .acc[data-account-id="me@example.com"]')?.title === d, drag);
        await name.hover();
        await shows();

        // one of the app's own tips coming up takes it away
        await page.evaluate(() => {
          const tip = document.createElement("div");
          tip.className = "test-tip";
          tip.setAttribute("role", "tooltip");
          tip.textContent = "a tip";
          tip.style.cssText = "position:fixed;left:0;top:0";
          document.body.append(tip);
        });
        await stays("one of the app's tips");
        // and while it is up the card doesn't show
        await page.mouse.move(1, 1);
        await name.hover();
        await page.waitForTimeout(REST);
        assert.equal(await up(), false, "the card showed under one of the app's tips");
        await page.evaluate(() => document.querySelector(".test-tip").remove());
        await page.mouse.move(1, 1);
        await name.hover();
        await shows();
        assert.deepEqual(errors, []);
      });

      test(`${label}: text cut short where the app draws its own tip gets no title`, async (t) => {
        const { page, errors } = await open(t, "own-tip");
        await page.evaluate(() => {
          const long = "a name far too long to fit in so narrow a box, cut short";
          const box = (own) => {
            const d = document.createElement("div");
            d.className = own ? "test-own" : "test-plain";
            if (own) d.dataset.ownTip = "";
            d.style.cssText = `position:fixed;left:20px;top:${own ? 200 : 260}px;z-index:99;width:80px;padding:4px;background:#fff`;
            const s = document.createElement("span");
            s.style.cssText = "display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap";
            s.textContent = long;
            d.append(s);
            document.body.append(d);
          };
          box(true);
          box(false);
        });
        await page.locator(".test-plain span").hover();
        await page.waitForFunction(() => document.querySelector(".test-plain span").title);
        await page.locator(".test-own span").hover();
        await page.waitForTimeout(200);
        assert.equal(await page.locator(".test-own span").getAttribute("title"), null, "text in a place with its own tip took a title");

        // in a row the card explains, the card says the whole text over
        // the row's line, and the text takes no title of it
        await page.evaluate(() => {
          const r = document.createElement("div");
          r.className = "hint-row test-row";
          r.style.cssText = "position:fixed;left:20px;top:330px;z-index:99;width:90px;padding:4px;background:#fff";
          const txt = document.createElement("div");
          txt.className = "txt";
          const b = document.createElement("b");
          b.style.cssText = "display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap";
          b.textContent = "a row's name far too long for its narrow box";
          const line = document.createElement("small");
          line.className = "expl";
          line.style.cssText = "--hint:1;position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)";
          line.textContent = "What the row does, said on asking.";
          txt.append(b, line);
          r.append(txt);
          document.body.append(r);
        });
        await page.mouse.move(1, 1);
        await page.locator(".test-row b").hover();
        await page.locator(".set-hint.on").waitFor();
        assert.deepEqual(await page.locator(".set-hint > p").allTextContents(), ["a row's name far too long for its narrow box", "What the row does, said on asking."]);
        await page.waitForTimeout(200);
        assert.equal(await page.locator(".test-row b").getAttribute("title"), null, "the row's name took a title beside its card");
        assert.deepEqual(errors, []);
      });
    }
  }
}
