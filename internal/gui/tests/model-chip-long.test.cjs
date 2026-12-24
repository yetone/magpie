// Run with Node's test runner and Playwright on the module path; see README.md.
// A model's chip is one line: a long id or name is cut with an ellipsis in
// the chip, which stays inside its form, and the tooltip has it whole
// (#10361's pictures: accounts/fireworks/models/…-long-context broke over
// two lines and ran out of its chip in a small window). What stands beside
// it, a tag, a tick, how a test went, is never cut for it. Each place a chip
// is drawn: a provider's picks and those added by hand, its image and
// embedding models, an account's models, Fallback's suggestions, the add
// form's fetched models, and an import link's. No backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { inEditor } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const LONG = "accounts/fireworks/models/llama-v3p1-405b-instruct-long-context-for-a-narrow-window";
const NAMED = "vendor/named-model", NAME = "A model whose vendor gave it a very long name to be read in a narrow window";
const HAND = "typed/by-hand/a-model-id-that-is-as-long-as-the-one-the-vendor-lists-here";
const DRAWN = "images/a-drawing-model-with-an-id-as-long-as-the-chat-model-above-it";
const EMBED = "embeddings/a-model-with-an-id-as-long-as-the-chat-model-above-it-too";

const relay = {
  id: "relay", name: "Relay", icon: "generic", ready: true, chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: LONG, name: "", on: true, free: true, context: 1e6, rate: 0.25 }, { id: NAMED, name: NAME, on: true }], agents: [], fallback: [], headers: {},
  drawIds: [DRAWN], embedIds: [EMBED], apiModels: true,
  key: { set: true, masked: "sk-…one" }, balanceToken: { takes: false, set: false }, proxy: "",
  keyList: [{ id: "aaaaaaaaaa", name: "Team", masked: "sk-…one", on: true, active: true }, { id: "bbbbbbbbbb", name: "", masked: "sk-…two", on: true }],
  accountModels: { aaaaaaaaaa: [LONG] },
};
const other = { ...relay, id: "other", name: "Other", keyList: [], accountModels: {}, drawIds: [], embedIds: [], apiModels: false };

function serve(lang, theme, web) {
  const settings = { lang, theme };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme, web })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [relay, other], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/import/long") return json({ provider: { id: "linked", name: "Linked", chat: "https://linked.example/v1", key: "sk-fixture", models: [LONG] } });
    if (url.pathname === "/api/provider/list") return json({ models: [{ id: LONG }, { id: NAMED, name: NAME }], embedIds: [EMBED], apiModels: true });
    if (url.pathname === "/api/provider/test") return json({ results: [{ protocol: "chat", ok: true, ms: 1240, model: route.request().postDataJSON().model || LONG }] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  // each width in both themes
  for (const [i, [web, width]] of [[false, 980], [false, 560], [false, 420], [true, 360]].entries()) for (const [j, lang] of LANGS.entries()) {
    const theme = (i + j) % 2 ? "dark" : "light", where = `${engine} ${web ? "phone" : "window"} ${width} ${lang} ${theme}`;
    test(`${where}: a long model chip is one line, whole in its tooltip`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce", colorScheme: theme })).newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.message); }); // #8283
      await page.route("**/*", serve(lang, theme, web));
      const shot = async (name) => {
        if (!process.env.ARTIFACT_DIR) return;
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${where.replaceAll(" ", "-")}-${name}.png`) });
      };
      // the chip under root whose words are text: one line, inside its form,
      // nothing beside its words cut, and the whole text in the tooltip of
      // where the pointer is
      const held = async (root, text, ...also) => {
        const chip = root.locator(".mchip").filter({ hasText: text }).first();
        await inEditor(page, chip);
        const at = await chip.evaluate((c, text) => {
          const words = [...c.children].find((e) => e.textContent.includes(text)) || c, b = c.getBoundingClientRect(), form = c.closest(".ebody");
          const r = document.createRange();
          r.selectNodeContents(words);
          return {
            lines: new Set([...r.getClientRects()].map((x) => Math.round(x.top))).size,
            out: [...c.querySelectorAll("*")].filter((e) => e.getBoundingClientRect().right > b.right + 0.5).map((e) => e.className || e.tagName),
            cutBeside: [...c.children].filter((e) => e !== words && !e.classList.contains("mtell") && e.scrollWidth > e.clientWidth + 1).map((e) => e.className),
            inside: b.right <= form.getBoundingClientRect().left + form.clientWidth + 0.5,
            high: b.height, words: words.getBoundingClientRect().width, cut: words.scrollWidth > words.clientWidth,
          };
        }, text);
        assert.equal(at.lines, 1, `${text} on one line`);
        assert.deepEqual([at.out, at.cutBeside, at.inside], [[], [], true], `${text} inside its chip and its form`);
        assert.equal(at.high, 24, "a chip's height");
        // German at 420 has the least: beside FREE, 0.25×, 1M and a test's
        // time, 29.5px in WebKit, whose tags are a touch wider
        assert(at.words >= 28, `${at.words}px of ${text} left to read`);
        const words = chip.locator("span").filter({ hasText: text }).first();
        await words.hover({ position: { x: 8, y: 5 } });
        let tip = await words.evaluate((e) => { while (e && !e.title) e = e.parentElement; return e?.title || ""; });
        // in a row the hint card explains, the card says it (settingshints.js)
        // the wheel's last scroll, come after the pointer rests, takes the
        // card away as any scroll does: pointed at again, it shows
        if (at.cut && !tip) {
          const whole = page.locator(".set-hint .whole");
          for (let i = 0; i < 4 && !(await whole.waitFor({ timeout: 2000 }).then(() => true, () => false)); i++) {
            await page.mouse.move(0, 0);
            await words.hover({ position: { x: 8, y: 5 } });
          }
          await whole.waitFor();
          tip = await page.locator(".set-hint").innerText();
        }
        if (at.cut) assert(tip.includes(text), `cut, ${text} is whole in the tooltip: ${JSON.stringify(tip)}`);
        for (const x of also) assert(tip.includes(x), `the tooltip still says ${x}: ${JSON.stringify(tip)}`);
        await page.mouse.move(0, 0);
        return at;
      };
      // its right-click's test: the answer joins the id in the tooltip
      const tested = async (root, text, id) => {
        const chip = root.locator(".mchip").filter({ hasText: text }).first();
        await inEditor(page, chip);
        await chip.click({ button: "right" });
        await page.getByRole("menuitem", { name: await page.evaluate(() => t("Test this model")), exact: true }).click();
        await chip.locator(".tdot.ok").waitFor();
        await held(root, text, id, "1.2");
      };

      await page.goto("http://magpie.test/?view=providers&edit=relay");
      const ed = page.locator("#modal .editor"), picks = ed.locator(".mchips:not(.apimodels)").first();
      await picks.locator(".mchip").first().waitFor();
      await ed.locator("details.advanced").waitFor({ state: "attached" });
      const long = await held(picks, LONG);
      if (width <= 420) assert(long.cut, "the fixture's id is too long for its chip");
      await held(picks, NAME, NAMED);
      await held(ed, DRAWN);
      await held(ed, EMBED);
      // typed by hand, so listed by no vendor
      const type = ed.locator(".mfoot input");
      await inEditor(page, type);
      await type.fill(HAND);
      await type.press("Enter");
      await ed.locator(".mchip.own").waitFor();
      await held(picks, HAND, await page.evaluate(() => t("Added by hand")));
      await shot("picks");
      await tested(picks, LONG, LONG);
      await tested(picks, NAME, NAMED);
      // an account's own picker
      const acct = ed.locator('.accts .acc[data-account-id="aaaaaaaaaa"]');
      await inEditor(page, acct);
      await acct.locator(".amodels").click();
      await acct.locator(".acct-models .mchip").first().waitFor();
      await held(acct.locator(".acct-models"), LONG);
      await held(acct.locator(".acct-models"), NAME, NAMED);
      await tested(acct.locator(".acct-models"), NAME, NAMED);
      await shot("account");
      // Fallback's suggestions, by name, the id in the title Enter takes
      const fall = ed.locator(".fallback:not(.mpats)");
      await ed.locator("details.advanced").evaluate((d) => { d.open = true; });
      await inEditor(page, fall);
      await fall.locator("input").focus();
      await fall.locator(".mchips .mchip").first().waitFor();
      await held(fall, "Other · " + NAME, "other/" + NAMED);
      await shot("fallback");

      await page.goto("http://magpie.test/?view=providers");
      await page.locator("#addProvider").click();
      await page.locator("#addSheet .row-head .custom").click();
      const add = page.locator(".editor.new");
      await add.locator('input[type="url"][placeholder="https://…/v1"]').first().fill("https://relay.example.com/v1");
      const fetch = add.getByRole("button", { name: await page.evaluate(() => t("Fetch models")), exact: true });
      await inEditor(page, fetch);
      await fetch.click();
      await add.locator(".add-models-list .mchip").first().waitFor();
      await held(add.locator(".add-models-list"), LONG);
      await held(add.locator(".add-models-list"), NAME, NAMED);
      await held(add.locator(".add-models-list"), EMBED);
      await tested(add.locator(".add-models-list"), NAME, NAMED);
      await shot("fetched");

      await page.goto("http://magpie.test/?view=providers&import=long");
      const linked = page.locator(".editor.import");
      await linked.locator(".mchip").first().waitFor();
      await held(linked, LONG);
      await shot("link");
      assert.deepEqual(errors, []);
    });
  }
}
