// Run with Node's test runner and Playwright on the module path; see README.md.
// keshen754041 on X (Windows, Agents, dark): switching Antigravity CLI on
// said six lines in the status line, "is connected to magpie · on GPT-6.3
// Astra through magpie: magpie doesn't serve the model it was on. Type agy
// in a new terminal: magpie added it to C:\…\PowerShell\…profile.ps1,
// C:\…\WindowsPowerShell\…profile.ps1, … (in a terminal open now:
// $env:GEMINI_API_KEY=…; agy --settings '…' --model '…')", and it was gone
// before it was read. A change says one short line now: what it was
// connected on or set to, and how to start it (type agy in a new
// terminal), with Details. Details opens the agent's own Details, where
// why it is on that model, the profiles and the command for a terminal open
// now stay, to read, select and copy. Here for agy on Windows, connected
// and then set to another model, and for Qwen Code with fish's and zsh's
// profiles; a change whose words fit a short line says them whole, with no
// Details. In the window at a wide and a narrow width and in the tray panel,
// every language, Chromium and WebKit. No backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { value: "magpie/codex/gpt-6.3-astra", label: "GPT-6.3 Astra", ref: "codex/gpt-6.3-astra" },
  { value: "magpie/deepseek/pro", label: "DeepSeek Pro", ref: "deepseek/pro" },
];
const AGY_CMD = (m) => `$env:GEMINI_API_KEY="magpie-agy"; $env:GOOGLE_GEMINI_BASE_URL="http://127.0.0.1:3425"; agy --settings 'C:\\Users\\me\\.gemini\\antigravity-cli\\magpie-settings.json' --model '${m}'`;
const AGY_PROFILES = "C:\\Users\\me\\Documents\\PowerShell\\Microsoft.PowerShell_profile.ps1, C:\\Users\\me\\Documents\\WindowsPowerShell\\Microsoft.PowerShell_profile.ps1";
const agyNotice = (m) => `Type agy in a new terminal: magpie added it to ${AGY_PROFILES}, to start agy on magpie's gateway and model (in a terminal open now: ${AGY_CMD(m)}).`;
const QWEN_CMD = "OPENAI_API_KEY=magpie-qwen OPENAI_BASE_URL=http://127.0.0.1:3425/v1 qwen --model 'magpie/deepseek/pro'";
const QWEN_PROFILES = "~/.zshrc, ~/.config/fish/config.fish";
const QWEN_NOTICE = `Type qwen in a new terminal: magpie added it to ${QWEN_PROFILES}, to start Qwen Code on magpie's gateway and model (in a terminal open now: ${QWEN_CMD}).`;

function server(lang) {
  const on = { claude: true, agy: false, qwen: false, crush: false };
  const model = { claude: "magpie/deepseek/pro", agy: "magpie/codex/gpt-6.3-astra", qwen: "magpie/deepseek/pro", crush: "magpie/deepseek/pro" };
  const agent = (id, name, bin) => ({
    id, name, icon: "generic", path: "/test/" + id, wired: on[id],
    ...(bin && on[id] ? { launch: id === "agy" ? AGY_CMD(model[id]) : QWEN_CMD, typed: bin } : {}),
    fields: [{ key: "model", label: "model", value: on[id] ? model[id] : "", options: models }],
  });
  const st = () => ({ agents: [agent("claude", "Claude Code"), agent("agy", "Antigravity CLI", "agy"), agent("qwen", "Qwen Code", "qwen"), agent("crush", "Crush")], profiles: [], settings: { lang, theme: "dark" } });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"dark",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: st() });
    const id = url.pathname.match(/^\/api\/agents\/connect\/(\w+)$/)?.[1];
    if (id) {
      on[id] = true;
      const notice = { agy: agyNotice(model.agy), qwen: QWEN_NOTICE }[id];
      return route.fulfill({ json: { ...st(), connected: { how: id === "crush" ? "magpie" : "first", field: "model", value: model[id] }, ...(notice ? { notice } : {}) } });
    }
    if (url.pathname === "/api/set") {
      const b = req.postDataJSON();
      model[b.agent] = b.value;
      return route.fulfill({ json: { ...st(), notice: agyNotice(b.value) } });
    }
    if (url.pathname === "/api/copy") return route.fulfill({ json: {} });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const row = (id) => `.row.agent[data-id="${id}"]`;
// the status line's words, its Details button left out
const words = (page) => page.evaluate(() => document.querySelector("#status").firstChild?.textContent.trim() || "");
const toastSaid = (page) => page.waitForFunction(() => document.querySelector("#status")?.textContent.trim(), null, { timeout: 30000 });
const wired = (page, id) => page.waitForFunction((r) => document.querySelector(r + " .ag-conn")?.getAttribute("aria-checked") === "true", row(id), { timeout: 30000 });

// short: one line a reader takes in, the reporter's paths and command not in it
async function isShort(page, said) {
  for (const s of ["PowerShell", "$env:", "--settings", "config.fish", ".zshrc", "OPENAI_API_KEY"]) assert.ok(!said.includes(s), said);
  const weight = [...said].reduce((n, c) => n + (c.codePointAt(0) > 0x2e7f ? 2 : 1), 0);
  assert.ok(weight <= 100, `${weight}: ${said}`);
  assert.equal(await page.locator("#status .status-act").textContent(), await page.evaluate(() => t("Details")));
}

// what Details keeps: the why, the profiles and the command, in the
// reader's language, selectable
async function kept(page, id, want) {
  const note = page.locator(`${row(id)} .ag-said`);
  await note.locator("p").first().waitFor({ timeout: 10000 });
  const text = (await note.locator("p").allTextContents()).join("\n");
  for (const w of want) assert.ok(text.includes(w), `${w}\n---\n${text}`);
  assert.equal(await note.evaluate((n) => getComputedStyle(n).userSelect || getComputedStyle(n).webkitUserSelect), "text");
  assert.equal(await note.locator("button").count(), 1, "a Copy beside it");
  return text;
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a connect or a switch says one short line, the rest in Details", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} in the window at ${width}px`, async () => {
          const page = await (await browser.newContext({ viewport: { width, height: 900 } })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang));
          await page.goto("http://magpie.test/?view=agents");
          await page.locator(".agent-more").click();

          // Antigravity CLI on Windows, connected
          await page.locator(`${row("agy")} .ag-conn`).click();
          await wired(page, "agy");
          await toastSaid(page);
          const tr = await page.evaluate(() => ({
            on: t("{agent} is connected to magpie · on {model}", { agent: "Antigravity CLI", model: "GPT-6.3 Astra" }),
            type: t("type {bin} in a new terminal", { bin: "agy" }),
            why: t("{agent} is connected to magpie · on {model} through magpie: magpie doesn't serve the model it was on", { agent: "Antigravity CLI", model: "GPT-6.3 Astra" }),
            set: "Antigravity CLI → DeepSeek Pro · " + t("type {bin} in a new terminal", { bin: "agy" }),
          }));
          const said = await words(page);
          assert.equal(said, tr.on + " · " + tr.type);
          await isShort(page, said);
          assert.ok((await page.locator("#status").getAttribute("class")).split(" ").includes("warn"), "a notice is still a warning");
          assert.equal(await page.locator(`${row("agy")} .ag-said`).count(), 0, "Details stays shut until asked");
          await page.locator("#status .status-act").click();
          const agyNote = await page.evaluate((n) => tNotice(n), agyNotice("magpie/codex/gpt-6.3-astra"));
          await kept(page, "agy", [tr.why, agyNote, "Microsoft.PowerShell_profile.ps1", "WindowsPowerShell", '$env:GEMINI_API_KEY="magpie-agy"']);
          assert.equal(await page.locator(`${row("agy")} .ag-link`).getAttribute("aria-expanded"), "true");
          // Copy takes the words whole
          await page.locator(`${row("agy")} .ag-said button`).click();
          await page.waitForFunction(() => /copied|复制|複製|コピー|kopiert/i.test(document.querySelector("#status").textContent));

          // set to another model: the same short line, with the notice of
          // this change, the connect's why gone from Details
          await page.locator(`${row("agy")} > .field.ag-start`).click();
          await page.locator("#pop #list li", { hasText: "DeepSeek Pro" }).first().click();
          await page.waitForFunction(() => document.querySelector("#status .status-act") && document.querySelector("#status").textContent.includes("DeepSeek Pro"), null, { timeout: 30000 });
          const set = await words(page);
          assert.equal(set, tr.set);
          await isShort(page, set);
          const note2 = await kept(page, "agy", [await page.evaluate((n) => tNotice(n), agyNotice("magpie/deepseek/pro"))]);
          assert.ok(!note2.includes(tr.why), note2);

          // Qwen Code, its function in zsh's and fish's profiles
          await page.locator(`${row("qwen")} .ag-conn`).click();
          await wired(page, "qwen");
          await page.waitForFunction(() => document.querySelector("#status").textContent.includes("Qwen Code"), null, { timeout: 30000 });
          const q = await words(page);
          assert.equal(q, await page.evaluate(() => t("{agent} is connected to magpie · on {model}", { agent: "Qwen Code", model: "DeepSeek Pro" }) + " · " + t("type {bin} in a new terminal", { bin: "qwen" })));
          await isShort(page, q);
          await page.locator("#status .status-act").click();
          await kept(page, "qwen", ["~/.zshrc", "~/.config/fish/config.fish", "OPENAI_API_KEY=magpie-qwen"]);

          // a change that fits a short line is said whole, with no Details
          await page.locator(`${row("crush")} .ag-conn`).click();
          await wired(page, "crush");
          await page.waitForFunction(() => document.querySelector("#status").textContent.includes("Crush"), null, { timeout: 30000 });
          assert.equal((await page.locator("#status").textContent()).trim(), await page.evaluate(() => t("{agent} is connected to magpie", { agent: "Crush" })));
          assert.equal(await page.locator("#status .status-act").count(), 0);

          assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), "the status runs past the window");
          await page.context().close();
        });
      }
      await t.test(`${lang} in the tray panel`, async () => {
        const page = await (await browser.newContext({ viewport: { width: 380, height: 700 } })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang));
        await page.goto("http://magpie.test/?mode=panel");
        const r = page.locator(row("agy"));
        await page.locator(`${row("claude")} .ag-sum`).waitFor();
        if (await page.locator(".agent-more[aria-expanded=false]").count()) await page.locator(".agent-more").click();
        await r.locator(".ag-sum").click();
        await r.locator(".ag-conn").click();
        await wired(page, "agy");
        await toastSaid(page);
        await isShort(page, await words(page));
        // shut, Details opens it in place with the words kept
        await page.locator(`${row("agy")} .ag-sum`).click();
        await page.waitForFunction((s) => !document.querySelector(s).classList.contains("open"), row("agy"));
        await page.locator("#status .status-act").click();
        await page.waitForFunction((s) => document.querySelector(s).classList.contains("open"), row("agy"));
        await kept(page, "agy", ["Microsoft.PowerShell_profile.ps1", '$env:GEMINI_API_KEY="magpie-agy"']);
        await page.context().close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
