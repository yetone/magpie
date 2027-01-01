// The full-window year in review, opened from the real Usage plugin.
// Only the API is simulated. No file, clipboard or network side effects.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const d = new Date();
// the year the button names: this one, the one just ended in January
const Y = d.getMonth() === 0 ? d.getFullYear() - 1 : d.getFullYear();
const tot = (calls, input, output, cost, unpriced = 0) => ({ calls, errors: 0, input, output, cache_write: 0, cache_read: 0, cost, unpriced });

const twelve = (fn) => Array.from({ length: 12 }, (_, j) => fn(j));
function story(year, mode) {
  if (mode === "routing") {
    const data = story(year, "full");
    // January saved $9 and February cost $0.75 more. The unpriced
    // call is separate and neither price includes it.
    data.routing = {
      0: { calls: 1, cost: 3, alone: 12 },
      1: { calls: 0, unpriced: 1, cost: 0, alone: 0 },
      31: { calls: 2, cost: 4.75, alone: 4 },
    };
    return data;
  }
  if (mode === "search" || mode === "sessions") {
    const data = story(year, "empty");
    if (mode === "search") data.memory = [{ day: data.to, searches: 11 }];
    else {
      data.activity.sessions = 2;
      data.activity.messages[0] = 9;
      data.activity.sessionDays[0] = 2;
    }
    return data;
  }
  const start = Date.UTC(year, 0, 1),
    day = 86400000;
  const n = mode === "one" ? 1 : (Date.UTC(year + 1, 0, 1) - start) / day;
  const date = (i) => new Date(start + i * day).toISOString().slice(0, 10);
  const full = mode === "full",
    any = full || mode === "one";
  const daily = Array.from({ length: n }, (_, i) => {
    const calls = full ? (i % 7 === 6 ? 0 : 1 + (i % 29)) : any ? 1 : 0;
    return {
      calls,
      input: calls * 3000,
      output: calls * 10,
      cacheRead: calls * 2000,
      cacheWrite: calls * 5,
      sources: [0, calls, 0],
      cost: full ? calls / 4 : 0,
      priced: full ? calls : 0,
      unpriced: full ? 0 : calls,
      mcp: full && i % 5 === 0 ? 2 : 0,
    };
  });
  const add = (a) => a.reduce((s, v) => s + v, 0);
  const calls = twelve((j) => add(daily.map((v, i) => (new Date(start + day * i).getUTCMonth() === j ? v.calls : 0))));
  const dimension = (name) => {
    function list(a, annual) {
      const n = add(a),
        fav = name && n ? { name, n, known: n, tied: 1, series: annual ? a : undefined } : undefined;
      const ranks = [3010, 5015].map((k) => (n ? [{ name, n: k * n, byMonth: annual ? a.map((x) => x * k) : undefined }] : null));
      return { count: +!!n, names: +!!fav, ranks, favorite: fav };
    }
    return { ...list(calls, true), months: twelve((j) => list([calls[j]])) };
  };
  const viaMonths = twelve((j) => ({
    calls: add(daily.map((v, i) => (new Date(start + day * i).getUTCMonth() === j ? v.mcp : 0))),
    tools: 2,
    servers: 1,
  }));
  const seq = (f) => daily.map((d, i) => (full ? f(d, i) : 0));
  return {
    year,
    current: Y,
    to: date(n - 1),
    daily,
    models: dimension("GPT-5.5"),
    providers: dimension(full ? "OpenAI" : ""),
    agents: dimension(full ? "Codex" : ""),
    via: { months: viaMonths, tools: 2, servers: 1, calls: add(viaMonths.map((m) => m.calls)), failed: full ? 4 : 0 },
    activity: {
      sessions: full ? 100 : 0,
      toolSessions: full ? 87 : 0,
      toolKinds: full ? 3 : 0,
      skillKinds: full ? 2 : 0,
      categories: { Bash: 300, Edit: 200 },
      tool: seq((d) => d.calls * 2),
      skill: seq((_, i) => i % 3),
      messages: seq((d) => d.calls * 3),
      sessionDays: seq((d) => +!!d.calls),
      hours: twelve(() => Array.from({ length: 24 }, (_, h) => (full ? ([22, 23, 0].includes(h) ? 600 : 30) : 0))),
    },
    memory: full
      ? daily.slice(-12).map((_, i) => ({ day: date(n - 12 + i), created: { agent: i }, recalled: i * 3, searches: i, found: i }))
      : null,
  };
}

function server(lang, width, { asked, hosts, mode, images, movies, empty, reduceMotion }) {
  const theme = width < 600 ? "dark" : "light";
  return async (route) => {
    const url = new URL(route.request().url());
    hosts.add(url.host);
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js")
      return route.fulfill({
        contentType: "text/javascript",
        body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",reduceMotion:${reduceMotion},web:false};`,
      });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme, reduceMotion } });
    if (url.pathname === "/api/usage/recap") {
      asked.push(url.searchParams);
      const year = Number(url.searchParams.get("year"));
      return json(story(year, mode));
    }
    if (url.pathname === "/api/image") {
      images.push(route.request().postDataJSON());
      return json({ path: "~/Downloads/test.png" });
    }
    if (url.pathname === "/api/usage/recap/video") {
      movies.push(route.request().postDataBuffer());
      return json({ path: "~/Downloads/test.mp4" });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage")
      return json({
        ...tot(empty ? 0 : 13, empty ? 0 : 4e6, empty ? 0 : 1e5, empty ? 0 : 4),
        reasoning: 0,
        bucket: "hour",
        series: [],
        agents: [],
        models: [],
        path: "~/.config/magpie/usage.jsonl",
      });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = {
      ".html": "text/html",
      ".js": "text/javascript",
      ".css": "text/css",
      ".svg": "image/svg+xml",
      ".png": "image/png",
      ".mp3": "audio/mpeg",
      ".woff2": "font/woff2",
    }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

for (const engine of process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"]) {
  test(engine + ": yearly playback, privacy, export and teardown", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const shots = process.env.ARTIFACT_DIR;
    if (shots) await fs.mkdir(shots, { recursive: true });
    const open = async (mode, lang, width, height, intercept, reduceMotion = false) => {
      const asked = [],
        images = [],
        movies = [],
        errors = [],
        hosts = new Set();
      const p = await browser.newPage({ viewport: { width, height }, reducedMotion: width < 600 ? "reduce" : "no-preference" });
      p.setDefaultTimeout(8000);
      p.setDefaultNavigationTimeout(60000);
      p.on("pageerror", (e) => errors.push(e.stack || e.message));
      if (shots) {
        p.on("console", (m) => {
          if (m.type() === "warning" || m.type() === "error") console.log(m.text().slice(0, 300));
        });
        p.on("pageerror", (e) => console.error(e.stack));
      }
      await p.route("**/*", server(lang, width, { asked, hosts, images, movies, mode, reduceMotion, empty: mode !== "full" }));
      if (intercept) await p.route("**/api/usage/recap?*", intercept);
      const direct = mode === "search";
      await p.goto("http://magpie.test/" + (direct ? "?view=usage&tab=usage&recap=1" : ""));
      if (!direct) await p.locator('[data-view="usage"]').first().click();
      const entry = p.locator("#usageStory");
      await entry.waitFor();
      if (!direct) assert.equal(asked.length, 0);
      const shot = async (id) => {
        if (!shots) return;
        await p.waitForTimeout(id === "share" ? 1250 : width < 600 ? 60 : 1500);
        await p.screenshot({ path: path.join(shots, [engine, width, lang, mode, id].join("-") + ".png") });
      };
      if (!direct) {
        // The entrance belongs to Overview in both themes. Only the player
        // takes over the window with a black background.
        const look = await p.evaluate(() => {
          const card = (selector) => {
            const { backgroundColor, borderTopColor, borderTopWidth, color } = getComputedStyle(document.querySelector(selector));
            return { backgroundColor, borderTopColor, borderTopWidth, color };
          };
          const title = getComputedStyle(document.querySelector("#usageStory b")).color;
          return { entry: card("#usageYear"), stats: card("#stats"), title, theme: document.documentElement.dataset.theme };
        });
        assert.equal(look.theme, width < 600 ? "dark" : "light");
        assert.deepEqual(look.entry, look.stats, "the recap uses the same surface, edge and ink as the totals");
        assert.equal(look.title, look.stats.color);
        await shot("entry");
        await entry.click();
      }
      const box = p.locator(".us-year-player");
      await box.waitFor();
      if (mode !== "empty" && !intercept) await box.locator("#begin").waitFor();
      return { p, box, asked, images, movies, errors, hosts, shot };
    };
    await t.test("the Mac window keeps the recap controls beside its traffic lights at every text size", async () => {
      const { p, box, shot, errors } = await open("routing", "zh", 1194, 932);
      await box.locator("#toEntry").click();
      await p.evaluate(() => document.body.classList.add("mac"));
      await p.locator("#usageStory").click();
      await box.locator("#manual").click();
      await box.locator('[data-goto="rank"]').click();
      await box.locator('#review[data-page="rank"]').waitFor();
      await shot("mac-header");
      for (const zoom of [1, 1.1, 1.15, 1.2, 1.25, 1.5]) {
        for (const points of [1194, 1061, 801, 560]) {
          const width = Math.round(points / zoom);
          await p.setViewportSize({ width, height: Math.round(932 / zoom) });
          const [back, brand, title, trail, tools] = await box.locator("#shell > header").evaluate((el, z) => {
            document.documentElement.style.setProperty("--zoom", z);
            return ["#toEntry", "#home", ".edition", "#trail", ".toolbox"].map((s) => {
              const r = el.querySelector(s).getBoundingClientRect();
              return { left: r.left * z, right: r.right * z, y: (r.top + r.height / 2) * z };
            });
          }, zoom);
          const where = points + "pt at " + zoom;
          assert.ok(back.left >= 95, where + ": back starts at " + back.left + "pt");
          for (const item of [back, brand, tools]) assert.ok(Math.abs(item.y - 26) < 1, where + ": centre at " + item.y + "pt");
          assert.ok(back.right <= brand.left && brand.right < tools.left && tools.right <= points + 1, where);
          if (Math.abs(trail.y - back.y) < 1) {
            assert.ok(Math.max(brand.right, title.right) < trail.left && trail.right < tools.left, where + ": progress clear of buttons");
          }
        }
      }
      await p.setViewportSize({ width: 520, height: 758 });
      await box.locator('[data-goto="share"]').click();
      await box.locator('#review[data-page="share"]').waitFor();
      const small = await box.locator("#toEntry").boundingBox();
      assert.ok(Math.abs((small.y + small.height / 2) * 1.5 - 26) < 1, "the compact share screen keeps the same title bar");
      await p.setViewportSize({ width: 1194, height: 932 });
      await box.locator("#toEntry").click();
      await p.evaluate(() => {
        document.body.classList.remove("mac");
        document.documentElement.style.setProperty("--zoom", 1);
      });
      await p.locator("#usageStory").click();
      await box.locator("#toEntry").waitFor();
      const back = await box.locator("#toEntry").boundingBox();
      assert.ok(back.x < 60, "other windows keep the usual inset");
      assert.deepEqual(errors, []);
      await p.close();
    });
    await t.test("Enter on a day leaves its calendar open", async () => {
      const { p, box, errors } = await open("full", "en", 1152, 720);
      const at = (s) => box.locator(s);
      await at("#manual").click();
      await at('[data-goto="days"]').click();
      await at("#art").press("ArrowRight");
      await at("#art").press("Enter");
      await at('#month[open] [data-day][aria-pressed="true"]').waitFor({ timeout: 3000 });
      await at("#monthX").click();
      assert.deepEqual(errors, []);
      await p.close();
    });
    await t.test("the preview leaves the entire poster clear", async () => {
      const { p, box, errors } = await open("full", "en", 1152, 720);
      const at = (s) => box.locator(s);
      await at("#manual").click();
      await at('[data-goto="share"]').click();
      await at("#expand").click();
      await at("#enlargement").waitFor();
      for (const [width, height] of [[1152, 720], [390, 844]]) {
        await p.setViewportSize({ width, height });
        const close = await at("#closeLarge").boundingBox();
        const card = await at("#enlargement").boundingBox();
        assert.ok(close.x >= 0 && close.y >= 0 && close.x + close.width <= width && close.y + close.height <= height);
        assert.ok(close.x > card.x + card.width || close.y + close.height < card.y);
      }
      await at("#closeLarge").click();
      assert.deepEqual(errors, []);
      await p.close();
    });
    await t.test("Model Routing uses the net difference, one calendar, and one share choice", async () => {
      const { p, box, shot, errors } = await open("routing", "en", 1152, 720);
      const at = (s) => box.locator(s);
      await at("#manual").click();
      assert.equal(await at('[data-goto="routing"]').count(), 1, "a priced gain has a Model Routing chapter");
      await at('[data-goto="routing"]').click();
      await at('#review[data-page="routing"]').waitFor();
      assert.match(await at("#copy").innerText(), /Model Routing[\s\S]*\$8\.25[\s\S]*Comparable calls 3[\s\S]*51\.56%[\s\S]*1 unpriced/);
      await shot("routing");
      // With focus coming from the chapter controls, the first arrow
      // starts on the first comparable day.
      await at("#art").focus();
      await at("#art").press("ArrowRight");
      assert.match(await at("#art").getAttribute("aria-label"), /\$9\.00/);
      await at("#art").press("Enter");
      await at('#month [data-day="0"][aria-pressed="true"]').waitFor();
      await at("#monthX").click();
      await at('[data-month="1"]').click();
      await at('#month [data-day="31"]').click();
      assert.match(await at(".sheetStats").innerText(), /\$4\.00[\s\S]*\$4\.75[\s\S]*−\$0\.75/);
      assert.match(await at("#dateExtra").textContent(), /\$4\.00 → \$4\.75/);
      await at("#monthX").click();
      await at('[data-goto="share"]').click();
      const caption = () => at("#card").getAttribute("aria-label");
      const toggle = () => at('[data-field="savings"]').click();
      assert.match(await caption(), /Model Routing.*\$8\.25.*51\.56%.*priciest model/);
      await shot("routing-card");
      await toggle();
      assert.doesNotMatch(await caption(), /Routing|8\.25|51\.56%|priciest/);
      await at('[data-val="data"]').click();
      assert.doesNotMatch(await caption(), /Routing|8\.25/);
      await toggle();
      assert.match(await caption(), /Model Routing.*8\.25/);
      await at('[data-val="art"]').click();
      for (const format of ["wide", "square", "story", "portrait"]) {
        await at('[data-val="' + format + '"]').click();
        assert.match(await caption(), /Model Routing.*8\.25/);
      }
      await at("#language").click();
      await at("#languages button[lang=de]").click();
      assert.match(await caption(), /Model Routing.*8,25 \$.*51,56%/);
      await at('[data-field="cost"]').click();
      assert.match(await caption(), /8,25 \$/);
      await toggle();
      assert.doesNotMatch(await caption(), /\$|Model Routing/);
      assert.deepEqual(errors, []);
      await p.close();
    });
    await t.test("no savings claim for an incomplete year, no comparison or a net loss", async () => {
      const data = story(Y, "routing");
      const { p, box, errors } = await open("full", "en", 390, 812, (route) => route.fulfill({ json: data }), true);
      const { routing } = data;
      for (const sample of [
        { partial: true, routing },
        { partial: false, routing: { 31: routing[31] } },
        { partial: false, routing: { 1: routing[1] } },
        { partial: false, routing: { 0: { calls: 1, cost: 2, alone: 2.009 } } },
      ]) {
        Object.assign(data, sample);
        await box.locator("#toEntry").click();
        await p.locator("#usageStory").click();
        await box.locator("#manual").click();
        assert.equal(await box.locator('[data-goto="routing"]').count(), 0);
        await box.locator('[data-goto="share"]').click();
        await box.locator("#card").waitFor();
        assert.doesNotMatch(await box.locator("#card").getAttribute("aria-label"), /Model Routing/);
      }
      assert.deepEqual(errors, []);
      await p.close();
    });
    await t.test("only visible usage shapes the yearly print, down to timing within a month", async () => {
      const data = story(Y, "full");
      const { p, box, errors } = await open("full", "en", 1180, 820, (route) => route.fulfill({ json: data }), true);
      const at = (s) => box.locator(s);
      // Compare the centre alone, without numbers, labels or the four preferences.
      const art = () =>
        at("#card").evaluate((card) => {
          const sample = document.createElement("canvas");
          sample.width = 216;
          sample.height = 100;
          sample.getContext("2d").drawImage(card, 0, 936, 2160, 1000, 0, 0, 216, 100);
          return sample.toDataURL();
        });
      const toggle = (name) => at('[data-field="' + name + '"]').click();
      const compare = async () => {
        await at("#skip").click();
        const both = await art();
        await toggle("tokens");
        const cost = await art();
        await toggle("cost");
        const hidden = await art();
        await toggle("tokens");
        const tokens = await art();
        await toggle("cost");
        assert.ok(both === (await art()), "restoring the fields restores the same print");
        await at("#toEntry").click();
        return { both, cost, hidden, tokens };
      };
      const before = await compare();
      // Same price and token totals for every month. Move a January batch.
      [data.daily[4].input, data.daily[24].input] = [data.daily[24].input, data.daily[4].input];
      await p.locator("#usageStory").click();
      const moved = await compare();
      assert.ok(before.both !== moved.both && before.tokens !== moved.tokens, "day of use affects the print");
      assert.ok(before.cost === moved.cost && before.hidden === moved.hidden, "hidden tokens leave no mark");
      data.daily[2].cost += 55;
      await p.locator("#usageStory").click();
      const dearer = await compare();
      assert.ok(moved.both !== dearer.both && moved.cost !== dearer.cost, "monthly spending changes the folds");
      assert.ok(moved.tokens === dearer.tokens && moved.hidden === dearer.hidden, "hidden cost leaves no mark");
      assert.deepEqual(errors, []);
      await p.close();
    });
    await t.test("cost and tokens lead, preferences, time, tools and memory follow", async () => {
      const { p, box, asked, images, movies, errors, hosts, shot } = await open("full", "zh", 1180, 820);
      const at = (s) => box.locator(s);
      assert.equal(asked.length, 1);
      assert.equal(asked[0].get("story"), "1");
      assert.equal(+asked[0].get("year"), Y);
      // The desktop's font choice must reach the player in its shadow root
      // as well as its entry, without changing the exported artwork.
      const weights = await at("#begin").evaluate((play) => {
        const words = [document.querySelector("#usageStory b"), play.getRootNode().querySelector("#review"), play];
        const before = words.map((el) => +getComputedStyle(el).fontWeight);
        window.desktopFonts.apply({ uiFont: { family: "Recap Test Sans", name: "Medium", weight: 500, style: "normal", stretch: 100 } });
        const result = words.map((el, i) => {
          const s = getComputedStyle(el);
          return [s.fontFamily.includes("Recap Test Sans"), +s.fontWeight - before[i]];
        });
        window.desktopFonts.apply({});
        return result;
      });
      assert.deepEqual(weights, [[true, 100], [true, 100], [true, 100]]);
      await shot("cover");
      await at("#manual").click();
      await shot("ledger");
      for (const id of ["days", "calls", "tokens", "rank", "tools", "memory", "habits"]) {
        await at('[data-goto="' + id + '"]').click();
        await at('#review[data-page="' + id + '"]').waitFor();
        await shot(id);
        if (id === "days") {
          await at('[data-month="0"]').click();
          await at('#month[open] [data-day="0"]').click();
          await at("#monthX").click();
        }
        if (id === "tokens") {
          const before = await at(".big").getAttribute("title");
          await at("#toggleCache").click();
          assert.notEqual(before, await at(".big").getAttribute("title"));
          await at("#toggleCache").click();
        }
        if (id === "tools") {
          await at('[data-log="mcp"]').click();
          await at('[data-detail="mcp"]').click();
          await at("#closeDetail").click();
          await at('[data-log="skill"]').click();
        }
        if (id === "memory") {
          await at('[data-memo="created"]').click();
          await at('[data-detail="memory"]').click();
          await at("#closeDetail").click();
        }
      }
      await at("#next").click();
      await shot("share");
      const caption = () => at("#card").getAttribute("aria-label");
      const first = await caption();
      assert.match(first, /\$[\d,.]+.*Token.*GPT-5.5.*OpenAI.*Codex.*22:00–01:00/);
      await at('[data-field="cost"]').click();
      await at('[data-field="provider"]').click();
      assert.doesNotMatch(await caption(), /\$|OpenAI/);
      await at('[data-val="data"]').click();
      assert.doesNotMatch(await caption(), /\$/);
      await at('[data-val="activity"]').click();
      assert.match(await caption(), /MCP/);
      await shot("activity");
      await at('[data-val="art"]').click();
      await at("#language").click();
      await at("#languages button[lang=en]").click();
      assert.match(await caption(), /Token usage/);
      assert.doesNotMatch(await caption(), /\$|OpenAI/);
      await at('[data-val="light"]').click();
      await at('[data-val="square"]').click();
      assert.deepEqual(
        await at("#card")
          .evaluate((c) => [c.width, c.height, ...c.getContext("2d").getImageData(2, 2, 1, 1).data.slice(0, 3)])
          .then(([w, h, r, g, b]) => [w, h, r > 230 && r === g && g === b]),
        [2160, 2160, true]
      );
      await at("#copyPNG").click();
      await p.waitForFunction(() => document.querySelector(".us-year-player>div").shadowRoot.querySelector("#toast.on") !== null);
      assert.equal(images.at(-1).action, "copy");
      assert.deepEqual(Buffer.from(images.at(-1).png, "base64").subarray(1, 4), Buffer.from("PNG"));
      await at('[data-val="portrait"]').click();
      await Promise.all([p.waitForResponse((r) => r.url().endsWith("/api/image")), at("#savePNG").click()]);
      assert.equal(images.at(-1).action, "save");
      const savedPNG = Buffer.from(images.at(-1).png, "base64");
      assert.deepEqual([savedPNG.readUInt32BE(16), savedPNG.readUInt32BE(20)], [2160, 2700]);
      if (process.env.ANNUAL_VIDEO && (await at("#saveClip").isVisible())) {
        const saved = p.waitForResponse((r) => r.url().includes("/api/usage/recap/video"), { timeout: 30000 });
        await at("#saveClip").click();
        await saved;
        assert.ok(movies.at(-1).length > 10000);
        if (shots) await fs.writeFile(path.join(shots, engine + "-video.bin"), movies.at(-1));
      }
      await at("#toEntry").click();
      await box.waitFor({ state: "detached" });
      assert.match(await p.locator("#usageStory small").textContent(), /^活跃 \d+ 天 · 1 个模型 ID$/);
      await p.locator("#usageYearFold").click();
      await p.locator("#usageScopeBar #usageStory").waitFor();
      assert.equal(asked.length, 1);
      await p.locator("#usageStory").click();
      await at("#begin").waitFor();
      await at("#toEntry").click();
      await box.waitFor({ state: "detached" });
      assert.deepEqual([...hosts], ["magpie.test"]);
      assert.deepEqual(errors, []);
      await p.close();
    });
    await t.test("the year fits above the allowances, including after playback", async () => {
      const p = await browser.newPage({ viewport: { width: 1180, height: 800 }, reducedMotion: "reduce" });
      p.setDefaultTimeout(8000);
      p.setDefaultNavigationTimeout(60000);
      const asked = [];
      await p.route("**/*", server("de", 1180, { asked, hosts: new Set(), mode: "full", reduceMotion: true }));
      await p.route("**/api/usage/quotas*", (r) =>
        r.fulfill({ json: [{ provider: "claude", name: "Claude", kind: "subscription", icon: "generic", windows: [{ name: "Weekly", used: 30 }] }] })
      );
      await p.goto("http://magpie.test/?view=usage");
      await p.locator("#subscriptionUsage [data-provider=claude]").first().waitFor();
      const entry = p.locator("#usageYear");
      const fits = async () => {
        const height = await entry.evaluate((card) => card.getBoundingClientRect().height);
        assert.ok(height > 0 && height <= 36, "the year takes a single row above allowances: " + height);
      };
      assert.equal(asked.length, 0);
      await fits();
      await p.locator("#usageStory").click();
      await p.locator(".us-year-player #begin").waitFor();
      await p.locator(".us-year-player #toEntry").click();
      assert.equal(asked.length, 1);
      await entry.locator("small").waitFor();
      await fits();
      await p.setViewportSize({ width: 390, height: 800 });
      await p.waitForFunction(() => document.querySelector("#usageStory").getBoundingClientRect().height >= 44);
      await p.locator("#usageYearFold").click();
      await p.locator("#usageScopeBar #usageStory").waitFor();
      await p.close();
    });
    await t.test("one unpriced call with an empty Overview, no invented preferences", async () => {
      const { p, box, errors, shot } = await open("one", "en", 390, 844);
      await shot("cover");
      await box.locator("#skip").click();
      const caption = await box.locator("#card").getAttribute("aria-label");
      assert.doesNotMatch(caption, /\$|00:00|undefined|NaN/);
      assert.match(caption, /GPT-5.5/);
      await shot("share");
      await p.keyboard.press("Escape");
      await box.waitFor({ state: "detached" });
      assert.equal(await p.locator("#usageStory small").innerText(), "1 active day · 1 model ID");
      assert.deepEqual(errors, []);
      await p.close();
    });
    await t.test("a menu bar link, memory searches without hits, and a different year", async () => {
      const { p, box, asked, errors } = await open("search", "en", 1040, 735);
      assert.equal(new URL(p.url()).searchParams.has("recap"), false);
      assert.equal(asked.length, 1);
      await box.locator('[data-year="' + (Y - 1) + '"]').click();
      await box.locator('[data-year="' + Y + '"]').waitFor();
      assert.equal(asked.length, 2);
      assert.equal(+asked.at(-1).get("year"), Y - 1);
      await box.locator("#manual").click();
      await box.locator('#review[data-page="memory"]').waitFor();
      assert.match(await box.locator("#copy").textContent(), /Memory searches/);
      assert.equal(await box.locator('[data-goto="tools"]').count(), 0);
      await p.keyboard.press("ArrowRight");
      await box.locator('#review[data-page="share"]').waitFor();
      assert.match(await box.locator("#card").getAttribute("aria-label"), /Memory searches +11/);
      await p.keyboard.press("Home");
      await box.locator("#begin").waitFor();
      await p.keyboard.press("Escape");
      await box.waitFor({ state: "detached" });
      assert.deepEqual(errors, []);
      await p.close();
    });
    await t.test("session counts alone can be shared without cost or usage", async () => {
      const { p, box, errors } = await open("sessions", "en", 900, 715);
      await box.locator("#skip").click();
      const caption = await box.locator("#card").getAttribute("aria-label");
      assert.match(caption, /Sessions +2.*Session messages +9/);
      assert.doesNotMatch(caption, /\$|Token|NaN|undefined/);
      assert.equal(await box.locator("#savePNG").isEnabled(), true);
      await box.locator("#toEntry").click();
      await box.waitFor({ state: "detached" });
      assert.deepEqual(errors, []);
      await p.close();
    });
    await t.test("reduced motion from Settings while reading, closing and retrying", async () => {
      let release, started;
      const held = new Promise((resolve) => {
        release = resolve;
      });
      const first = new Promise((resolve) => {
        started = resolve;
      });
      let requests = 0;
      const intercept = async (route) => {
        requests++;
        if (requests === 1) {
          started();
          await held;
          return route.abort("aborted");
        }
        if (requests === 2) return route.fulfill({ status: 503, body: "usage unavailable" });
        return route.fallback();
      };
      const { p, box, errors, shot } = await open("full", "en", 940, 700, intercept, true);
      await box.locator(".year-folio").waitFor();
      await first;
      assert.equal(await box.locator(".year-folio i").count(), 12);
      assert.equal(await box.locator(".year-folio i").first().evaluate((el) => getComputedStyle(el).animationName), "none");
      await shot("loading");
      await p.keyboard.press("Escape");
      await box.waitFor({ state: "detached" });
      release();
      await p.locator("#usageStory").click();
      const retry = box.getByRole("button", { name: "Try again" });
      await retry.waitFor();
      assert.equal(await box.locator(".year-folio, #skip").count(), 0);
      await retry.click();
      await box.locator("#begin").waitFor();
      assert.equal(requests, 3);
      // The system allows motion on this desktop. Settings can still
      // reduce it, including in a player that is already open.
      const motion = box.locator("#motionOption");
      assert.equal(await motion.getAttribute("aria-checked"), "true");
      await p.evaluate(() => holdStill(false));
      await box.locator('#motionOption[aria-checked="false"]').waitFor({ state: "attached" });
      await p.emulateMedia({ reducedMotion: "reduce" });
      await box.locator('#motionOption[aria-checked="true"]').waitFor({ state: "attached" });
      await p.evaluate(() => holdStill(true));
      await p.emulateMedia({ reducedMotion: "no-preference" });
      await p.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(() => done()))));
      assert.equal(await motion.getAttribute("aria-checked"), "true");
      await p.keyboard.press("Escape");
      await box.waitFor({ state: "detached" });
      assert.deepEqual(errors, []);
      await p.close();
    });
    await t.test("older WebKit opens the year and its calendar without native dialogs or roundRect", async () => {
      const { p, box, errors } = await open("full", "en", 960, 745);
      await box.locator("#toEntry").click();
      await box.waitFor({ state: "detached" });
      await p.evaluate(() => {
        delete HTMLDialogElement.prototype.showModal;
        delete HTMLDialogElement.prototype.close;
        delete CanvasRenderingContext2D.prototype.roundRect;
      });
      await p.locator("#usageStory").press("Enter");
      await box.locator("#manual").click();
      await box.locator('#review[data-page="ledger"]').waitFor();
      await box.locator('[data-goto="days"]').click();
      await box.locator('[data-month="0"]').click();
      await box.locator('#month[open] [data-day="0"]').click();
      await p.keyboard.press("Escape");
      await box.locator("#month").waitFor({ state: "hidden" });
      assert.equal(await box.isVisible(), true);
      await p.keyboard.press("Escape");
      await box.waitFor({ state: "detached" });
      assert.equal(await p.locator("#usageStory").evaluate((el) => document.activeElement === el), true);
      assert.deepEqual(errors, []);
      await p.close();
    });
    await t.test("a long first read says how far it has got", async () => {
      let release;
      const held = new Promise((resolve) => {
        release = resolve;
      });
      const intercept = async (route) => {
        await held;
        return route.fallback();
      };
      const { p, box, errors, shot } = await open("full", "en", 420, 720, intercept);
      let asked = 0;
      await p.route("**/api/sessions/progress", (route) => {
        asked++;
        return route.fulfill({ json: { indexing: true, files: 1200, done: 345, bytes: 2000000000, read: 500000000 } });
      });
      const far = box.locator(".year-read small");
      await far.getByText("345 of 1,200 files", { exact: false }).waitFor();
      assert.equal(await far.getAttribute("aria-hidden"), "true");
      assert.equal(await box.locator(".year-read p").textContent(), "Reading the year’s records…");
      await shot("progress");
      release();
      await box.locator("#begin").waitFor();
      const through = asked;
      await p.waitForTimeout(1600);
      assert.equal(asked, through, "the progress is asked for after the year is in");
      await p.keyboard.press("Escape");
      await box.waitFor({ state: "detached" });
      assert.deepEqual(errors, []);
      await p.close();
    });
    await t.test("sessions still being read are said, never counted as none", async () => {
      const told = "Sessions are still being read. Open this again later to see them.";
      const pending = (route) => {
        const raw = story(Y, "full");
        const none = (xs) => xs.map(() => 0);
        const a = raw.activity;
        Object.assign(a, { sessions: 0, toolSessions: 0, toolKinds: 0, skillKinds: 0, categories: {} });
        for (const k of ["tool", "skill", "messages", "sessionDays"]) a[k] = none(a[k]);
        a.hours = a.hours.map(none);
        return route.fulfill({ json: { ...raw, activityPending: true } });
      };
      const { p, box, errors, shot } = await open("full", "en", 960, 745, pending);
      await box.locator("#begin").waitFor();
      await box.getByText(told, { exact: false }).first().waitFor();
      await shot("pending");
      await box.locator("#manual").click();
      await box.locator('#review[data-page="ledger"]').waitFor();
      await box.locator("#settings").click();
      assert.match(await box.locator("#periodNote").textContent(), /Sessions are still being read/);
      assert.match(await box.locator("#exact").textContent(), /Model calls/);
      assert.doesNotMatch(await box.locator("#exact").textContent(), /Local sessions/);
      await shot("pending-info");
      await box.locator("#closeInfo").click();
      await p.keyboard.press("Escape");
      await box.waitFor({ state: "detached" });
      assert.deepEqual(errors, []);
      await p.close();
    });
    await t.test("a font and an icon that never load don't hold the year back", async () => {
      const stuck = [];
      const { p, box } = await open("full", "en", 940, 700);
      await p.route(/\/(inter[^/]*\.woff2|icons\/[^/]+\.svg)$/, (route) => stuck.push(route.request().url()));
      await p.keyboard.press("Escape");
      await box.waitFor({ state: "detached" });
      await p.goto("http://magpie.test/");
      await p.locator('[data-view="usage"]').first().click();
      await p.locator("#usageStory").click();
      await box.locator("#begin").waitFor({ timeout: 20000 });
      assert.ok(stuck.length, "nothing was held back");
      await p.close();
    });
    await t.test("no records, close without a poster", async () => {
      const { p, box, errors } = await open("empty", "en", 420, 720);
      await box.getByText("No activity recorded", { exact: false }).waitFor();
      assert.equal(await box.locator("#skip").count(), 0);
      await p.keyboard.press("Escape");
      await box.waitFor({ state: "detached" });
      assert.deepEqual(errors, []);
      await p.close();
    });
  });
}
