// Run with Node's test runner and Playwright on the module path; see README.md.
// #10221: Gateway populates accountNames on initial load and repaints on
// metadata-only refreshes (without swallowing updates during inline editing).
// #10224: Long composite .limit and .key-out badges shrink and ellipsis on
// narrow key cards instead of overflowing .accts.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: gateway shows accountNames on load, repaints metadata refresh, and fits long badges at 320px/420px`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 420, height: 760 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(6000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));

    let accountNames = {
      "codex/user_opaque_1": "Alice Main Account",
      "codex/user_opaque_2": "Bob Very Long Excluded Account Display Name For Overflow Check",
    };
    const keys = [
      {
        id: "work",
        name: "Work",
        masked: "mgp_...333333",
        accounts: ["codex/user_opaque_1"],
        limit: {
          period: "account",
          account: "codex/user_opaque_1",
          accountWindow: "5h",
          cost: 25,
          models: ["codex/gpt-6.3-astra", "claude/claude-opus-5-5"],
        },
        used: {
          cost: 12.34,
          costLimit: 25,
          costLeft: 12.66,
          spent: true,
          period: "account",
          account: "codex/user_opaque_1",
          accountWindow: "5h",
          models: ["codex/gpt-6.3-astra", "claude/claude-opus-5-5"],
          start: new Date(Date.now() - 3600e3).toISOString(),
          reset: new Date(Date.now() + 3600e3).toISOString(),
        },
      },
      {
        id: "excl",
        name: "Excl",
        masked: "mgp_...444444",
        accounts: ["codex/!user_opaque_2"],
      },
    ];
    const base = fixture("en", "light", [], { lan: true, keys });
    await page.route("**/*", async (route) => {
      const url = new URL(route.request().url());
      if (url.pathname === "/api/caller-keys") {
        return route.fulfill({ json: { keys, accountNames, accountGroups: [] } });
      }
      return base(route);
    });

    await page.goto("http://magpie.test/?view=gateway");
    const row = page.locator('#gatewayKeys .acc[data-key="work"]');
    const exclRow = page.locator('#gatewayKeys .acc[data-key="excl"]');
    await row.waitFor();
    await exclRow.waitFor();

    // #10221 initial load: friendly account names render immediately instead of raw opaque IDs
    const text0 = await row.textContent();
    const exclText0 = await exclRow.textContent();
    assert.ok(text0.includes("Alice Main Account"), `expected Alice Main Account on initial load, got: ${text0}`);
    assert.ok(!text0.includes("user_opaque_1"), `raw ID leaked on initial load: ${text0}`);
    assert.ok(exclText0.includes("Bob Very Long Excluded Account"), `expected excluded account name on initial load, got: ${exclText0}`);
    assert.ok(!exclText0.includes("user_opaque_2"), `raw excluded ID leaked on initial load: ${exclText0}`);

    // #10224 narrow card overflow check at 420px and 320px
    for (const width of [420, 320]) {
      await page.setViewportSize({ width, height: 760 });
      const fit = await page.evaluate(() => {
        const accts = document.querySelector("#gatewayKeys");
        const acctsRect = accts.getBoundingClientRect();
        const checks = [];
        for (const sel of [".amodels.limit", ".amodels.key-out"]) {
          const el = document.querySelector(`#gatewayKeys ${sel}`);
          if (!el) continue;
          const r = el.getBoundingClientRect();
          const st = getComputedStyle(el);
          checks.push({
            sel,
            right: r.right,
            acctsRight: acctsRect.right,
            overflow: st.overflow,
            ellipsis: st.textOverflow,
          });
        }
        return checks;
      });
      assert.ok(fit.length >= 2, `expected both .limit and .key-out badges, got: ${JSON.stringify(fit)}`);
      for (const c of fit) {
        assert.ok(c.right <= c.acctsRight + 1, `${c.sel} overflows #gatewayKeys at ${width}px: ${c.right} > ${c.acctsRight}`);
        assert.equal(c.ellipsis, "ellipsis", `${c.sel} missing text-overflow: ellipsis`);
      }
    }

    // #10221 metadata-only refresh: keys unchanged, accountNames changed
    await page.setViewportSize({ width: 900, height: 760 });
    // Start inline rename so refresh must defer without swallowing the update
    await row.locator(".rename").click();
    await row.locator(".rename-in").waitFor();
    accountNames = {
      "codex/user_opaque_1": "Alice Renamed Live",
      "codex/user_opaque_2": "Bob Renamed Live",
    };
    await page.evaluate(() => refreshGatewayKeys());
    // Still renaming: old text untouched
    await page.keyboard.press("Escape");
    await row.locator(".rename-in").waitFor({ state: "detached" });
    // Next refresh picks up the deferred metadata update
    await page.evaluate(() => refreshGatewayKeys());
    await page.waitForFunction(() => document.querySelector('#gatewayKeys .acc[data-key="work"]')?.textContent?.includes("Alice Renamed Live"));
    assert.deepEqual(errors, []);
  });

  // at the window's least width (560) Work was "W…" beside a whole masked
  // key, and "W." once pointed at: the name gives way last
  test(`${engine}: a gateway key's name is whole at the window's least width, pointed at or not`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 560, height: 760 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(6000);
    page.setDefaultNavigationTimeout(60000);
    const long = "Build server in the cellar of the Hamburg office, second rack";
    await page.route("**/*", fixture("en", "light", [], { lan: true, keyHolds: { work: { maxSessions: 3 }, server: { name: "Build server", effortMax: "medium" }, laptop: { name: long, effortMax: "medium", maxSessions: 3 } } }));
    await page.goto("http://magpie.test/?view=gateway");
    await page.locator('#gatewayKeys .acc[data-key="work"] .key-sessions').waitFor();
    const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
    const look = (id) => row(id).evaluate((r) => {
      const n = r.querySelector(".rename"), right = r.getBoundingClientRect().right;
      return { cut: n.scrollWidth > n.clientWidth, over: [...r.children].some((e) => e.getBoundingClientRect().right > right), key: r.querySelector(".plan").getBoundingClientRect().width };
    });
    for (const width of [560, 980]) {
      await page.setViewportSize({ width, height: 760 });
      for (const id of ["work", "server", "laptop"]) for (const on of [false, true]) {
        await (on ? row(id).hover() : page.mouse.move(5, 5));
        await page.waitForTimeout(250);
        const got = await look(id), at = `${id} at ${width}px${on ? ", pointed at" : ""}`;
        assert.equal(got.over, false, `${at}: the row runs past its card`);
        if (id !== "laptop") assert.equal(got.cut, false, `${at}: the name is cut`);
        else if (!on) assert.ok(got.key > 40, `${at}: a long name leaves the masked key ${got.key}px`);
      }
    }
    // beside a name this long a badge is cut: whole in its tooltip
    await page.setViewportSize({ width: 560, height: 760 });
    const badge = row("laptop").locator(".key-levels");
    await badge.hover();
    assert.ok(await badge.evaluate((e) => e.scrollWidth > e.clientWidth), "no badge is cut beside a 61 letter name");
    await page.waitForFunction((e) => e.title === e.textContent, await badge.elementHandle());
  });

  // "Effort: up to medium" was "Effort: up to m…" beside ~100px held by
  // pills no one could see, and a row with a limit grew a line under the
  // pointer
  test(`${engine}: a badge the user set is whole at rest, and a hover keeps the row in place`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const now = Date.now(), at = (h) => new Date(now + h * 3600e3).toISOString();
    const limit = { limit: { period: "hours", hours: 5, cost: 10, since: at(-2) }, used: { period: "hours", hours: 5, start: at(-2), reset: at(3), calls: 8, tokens: 3e5, cost: 4, costLimit: 10, tokensLeft: 0, costLeft: 6, spent: false } };
    const plain = { work: { maxSessions: 3, redact: "on" }, server: { name: "Build server", effortMax: "medium", group: "Ops" }, laptop: { effortMin: "medium", effortMax: "xhigh", maxSessions: 3 } };
    const w = { calls: 12, tokens: 340000, cost: 1.25 }, spend = { spend: { today: w, month: w, total: w } };
    const spent = { work: { limit: { ...limit.limit, tokens: 5e6 }, used: { ...limit.used, tokens: 12e5, tokenLimit: 5e6, tokensLeft: 38e5 }, maxSessions: 3 }, server: { name: "Build server", ...spend, effortMax: "medium" }, laptop: spend };
    const limited = { work: { ...limit, effortMin: "low", effortMax: "medium", maxSessions: 12, models: ["relay/m"], group: "Night shift" }, server: { ...limit, name: "Build server", effortMax: "medium" }, laptop: { ...limit, models: ["relay/m"] } };
    for (const lang of ["en", "zh", "de"]) for (const [kind, holds] of Object.entries({ "": plain, "limited ": limited, "spent ": spent })) {
      const page = await (await browser.newContext({ viewport: { width: 560, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(6000);
      page.setDefaultNavigationTimeout(60000);
      await page.route("**/*", fixture(lang, "light", [], { lan: true, keyHolds: holds }));
      await page.goto("http://magpie.test/?view=gateway");
      const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
      await row("work").locator(".amodels.set").first().waitFor();
      // a badge is cut when its text is wider than its room by any part of a
      // pixel, which scrollWidth, a whole number, doesn't show
      const look = (id) => row(id).evaluate((r) => {
        const x = r.getBoundingClientRect(), box = (e) => e.getBoundingClientRect(), text = document.createRange();
        const mid = (e) => (box(e).top + box(e).bottom) / 2, under = [...r.querySelectorAll(":scope > :is(.key-limit, .key-spend)")];
        const shown = [...r.children].filter((e) => box(e).width > 1 && getComputedStyle(e).opacity === "1").map(box).sort((a, b) => a.top - b.top);
        const pills = [...r.querySelectorAll(":scope > .amodels:not(.set)")].filter((e) => box(e).width > 1 && getComputedStyle(e).opacity === "1");
        // the letters' own boxes, not those of the elements round them
        const words = (e) => e.nodeType === 3 ? (text.selectNodeContents(e), [...text.getClientRects()].filter((b) => b.width)) : [...e.childNodes].flatMap(words);
        const cut = (e) => { const s = getComputedStyle(e); return words(e)[0].width > box(e).width - parseFloat(s.paddingLeft) - parseFloat(s.paddingRight) + .02; };
        const lines = under.flatMap(words), hit = (b, e) => e.contains(document.elementFromPoint((b.left + b.right) / 2, (b.top + b.bottom) / 2));
        return {
          // how far the ⋯ is from the middle of the first line, and the row's
          // tallest band with nothing in it
          first: Math.abs(mid(r.querySelector(".gw-key-more")) - mid(r.querySelector(".copy"))),
          empty: Math.max(...shown.map((b, i) => b.top - Math.max(x.top, ...shown.slice(0, i).map((a) => a.bottom))), x.bottom - Math.max(...shown.map((b) => b.bottom))),
          pills: pills.length, lines: new Set(pills.map((e) => Math.round(box(e).top))).size,
          pillsCut: pills.filter(cut).map((e) => e.textContent),
          overText: pills.filter((e) => lines.some((b) => b.right > box(e).left && b.left < box(e).right && b.bottom > box(e).top + 1 && b.top < box(e).bottom - 1) || !hit(box(e), e)).map((e) => e.textContent),
          // each part of it that says more in a tooltip can be pointed at
          tips: under.flatMap((u) => [u, ...u.querySelectorAll("[title]")]).filter((e) => e.title && !hit(words(e).at(-1), e)).map((e) => e.textContent),
          textEnds: under.filter((u) => box(u).right < x.right - 9 || words(u).some((b) => b.right > box(u).right + .5)).length,
          height: x.height, copy: box(r.querySelector(".plan")).right - x.left, end: box(r.querySelector(".gw-key-more")).right - x.left,
          // what the row shows at rest, but for the masked key's end
          at: [...r.children].filter((e) => box(e).width > 1 && getComputedStyle(e).opacity === "1" && !e.matches(".grow, .grip, .amodels:not(.set)")).map((e) => `${e.classList[e.classList.length > 1 ? 1 : 0]} ${Math.round(box(e).left - x.left)}`),
          // the widest gap between two set badges on one line
          hole: Math.max(0, ...[...r.querySelectorAll(":scope > :is(.amodels, .limit).set")].map(box).map((b, i, all) => i && Math.abs(b.top - all[i - 1].top) < 4 ? b.left - all[i - 1].right : 0)),
          cut: [...r.querySelectorAll(":scope > .amodels.set")].filter(cut).map((e) => e.textContent),
        };
      });
      for (const width of [560, 760, 980]) {
        await page.setViewportSize({ width, height: 760 });
        for (const id of ["work", "server", "laptop"]) {
          const where = `${lang} ${kind}${id} at ${width}px`;
          await page.mouse.move(5, 5);
          await page.waitForTimeout(200);
          const rest = await look(id);
          await row(id).locator(".rename").hover();
          await page.waitForTimeout(200);
          const on = await look(id);
          if (holds === plain) assert.deepEqual(rest.cut, [], `${where}: a set badge is cut at rest`);
          assert.ok(rest.hole < 12 && on.hole < 12, `${where}: ${rest.hole}px between two set badges, ${on.hole} pointed at`);
          assert.deepEqual(on.at, rest.at, `${where}: something moves under the pointer`);
          assert.ok(rest.first <= 1 && on.first <= 1, `${where}: the ⋯ is ${rest.first}px off the first line, ${on.first} pointed at`);
          assert.ok(rest.empty < 13, `${where}: ${rest.empty}px of the row is empty`);
          assert.equal(rest.textEnds, 0, `${where}: the usage text doesn't have the row's width`);
          assert.deepEqual([on.pillsCut, on.overText, on.tips, on.lines < 2], [[], [], [], true], `${where}: pointed at, unset pills are cut, over the text or its tooltips, or on ${on.lines} lines`);
          assert.equal(on.height, rest.height, `${where}: the row's height changes under the pointer`);
          assert.ok(Math.abs(on.end - rest.end) < 1, `${where}: the row's ⋯ moves from ${rest.end} to ${on.end}`);
          assert.ok(Math.abs(on.copy - rest.copy) < 1, `${where}: the copy button moves from ${rest.copy} to ${on.copy}`);
          assert.deepEqual(on.cut, rest.cut, `${where}: a set badge is cut under the pointer only`);
        }
      }
      await page.context().close();
    }
  });

  // seven pills never fit at 560: those with no room were squeezed to
  // "Q…", which told nobody anything
  test(`${engine}: a setting that isn't set is a whole pill under the pointer, or in the row's ⋯`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const w = { calls: 12, tokens: 340000, cost: 1.25 }, now = Date.now(), at = (h) => new Date(now + h * 3600e3).toISOString();
    const holds = { work: { effortMin: "medium", effortMax: "xhigh", maxSessions: 3 }, server: { name: "Build server", spend: { today: w, month: w, total: w }, effortMax: "medium" }, laptop: { limit: { period: "hours", hours: 5, cost: 10, since: at(-2) }, used: { period: "hours", hours: 5, start: at(-2), reset: at(3), calls: 8, tokens: 3e5, cost: 4, costLimit: 10, tokensLeft: 0, costLeft: 6, spent: false } } };
    let picked = 0, shownAt = {};
    for (const [lang, width] of [["en", 560], ["zh", 560], ["de", 560], ["en", 760], ["en", 1280]]) {
      const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage(), events = [];
      page.setDefaultTimeout(6000);
      page.setDefaultNavigationTimeout(60000);
      await page.route("**/*", fixture(lang, "light", events, { lan: true, keyHolds: holds }));
      await page.goto("http://magpie.test/?view=gateway");
      const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
      await row("laptop").waitFor();
      const pills = (id) => row(id).locator(":scope > .amodels:not(.set)").evaluateAll((all) => all.map((e) => {
        const text = document.createRange(), s = getComputedStyle(e), b = e.getBoundingClientRect();
        text.selectNodeContents(e);
        return { kind: e.classList[1], name: e.textContent, shown: b.width > 1 && s.opacity === "1", whole: text.getBoundingClientRect().width <= b.width - parseFloat(s.paddingLeft) - parseFloat(s.paddingRight) + .02 };
      }));
      const menu = () => page.locator(".proto-menu").evaluate((m) => m.innerText);
      for (const id of ["work", "server", "laptop"]) {
        const where = `${lang} ${id} at ${width}px`, more = row(id).locator(".gw-key-more");
        const open = async () => { await row(id).locator(".rename").hover(); await more.click(); await page.locator(".row-menu").waitFor(); };
        await row(id).locator(".rename").hover();
        await page.waitForTimeout(200);
        const all = await pills(id), shown = all.filter((p) => p.shown), left = all.filter((p) => !p.shown);
        assert.equal(all.length, id === "laptop" ? 6 : 7, `${where}: ${all.map((p) => p.name)}`);
        assert.deepEqual(shown.filter((p) => !p.whole), [], `${where}: a pill is cut`);
        shownAt[width] = (shownAt[width] || 0) + shown.length;
        // the list is drawn again under a pointer that stays still
        await page.evaluate(() => renderGatewayKeys());
        assert.deepEqual(await row(id).locator(":scope > .fits").allTextContents(), shown.map((p) => p.name), `${where}: a refresh changes the pills under the pointer`);
        // the list gets narrower under it, then has its width again
        const narrow = (px) => row(id).evaluate((r, px) => new Promise((done) => {
          document.querySelector("#gatewayKeys").style.width = px;
          requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(() => done(r.scrollWidth - r.clientWidth))));
        }), px);
        for (const px of width > 560 ? ["500px", ""] : []) {
          assert.ok(await narrow(px) <= 0, `${where}: the row runs out of a list made ${px || "wide again"} under the pointer`);
          const now = (await pills(id)).filter((p) => p.shown);
          assert.deepEqual(now.filter((p) => !p.whole), [], `${where}: a pill is cut in a list made ${px || "wide again"} under the pointer`);
          if (!px) assert.deepEqual(now, shown, `${where}: the pills under the pointer in the list made wide again`);
        }
        await open();
        const names = await page.locator(".row-menu .rm-name").allTextContents();
        assert.deepEqual(names.filter((n) => all.some((p) => p.name === n)), left.map((p) => p.name), `${where}: the ⋯ has not the pills left out, or one that is shown`);
        await page.keyboard.press("Escape");
        // opened by the keyboard, no pill on the row, it has them all
        await page.mouse.move(5, 5);
        await more.focus();
        await page.keyboard.press("Enter");
        const every = await page.locator(".row-menu .rm-name").allTextContents();
        assert.deepEqual(every.filter((n) => all.some((p) => p.name === n)), all.map((p) => p.name), `${where}: the ⋯ the keyboard opened`);
        await page.keyboard.press("Escape");
        // the item opens what the pill does, from the pill, shown whole
        const last = (p) => ["key-quotas", "limit"].indexOf(p.kind);
        for (const p of lang === "de" || width > 760 ? [] : left.sort((a, b) => last(a) - last(b))) {
          const pill = row(id).locator(`:scope > .${p.kind}`), item = page.locator(".row-menu .rm-item", { has: page.getByText(p.name, { exact: true }) });
          if (last(p) < 0) {
            await pill.focus();
            await page.keyboard.press("Enter");
            const own = await menu();
            await page.keyboard.press("Escape");
            await page.locator(".proto-menu").waitFor({ state: "detached" });
            await open();
            await item.click();
            assert.equal(await menu(), own, `${where}: ${p.name} in the ⋯ opens another menu than the pill`);
            // it comes up with its menu, a frame later on a busy machine
            await page.waitForFunction((e) => getComputedStyle(e).opacity === "1", await pill.elementHandle());
            const now = (await pills(id)).find((o) => o.kind === p.kind), [a, m] = [await pill.boundingBox(), await page.locator(".proto-menu").boundingBox()];
            assert.deepEqual([now.shown, now.whole], [true, true], `${where}: ${p.name} is not whole while its menu is open`);
            const at = (x) => Math.max(8, Math.min(x, width - m.width - 8)); // placeMenu's own clamp
            assert.ok([a.x, a.x + a.width - m.width].some((x) => Math.abs(m.x - at(x)) < 3) && Math.min(Math.abs(m.y - a.y - a.height), Math.abs(a.y - m.y - m.height)) < 12, `${where}: ${p.name}'s menu is at ${m.x}, ${m.y}, the pill at ${a.x}, ${a.y}`);
            await page.keyboard.press("Escape");
            await page.locator(".proto-menu").waitFor({ state: "detached" });
            await pill.evaluate((e) => e.blur());
            await page.mouse.move(5, 5);
            await page.waitForFunction((e) => e.getBoundingClientRect().width < 1, await pill.elementHandle());
          } else {
            await open();
            await item.click();
            if (p.kind === "limit") await row(id).locator(".key-limit-ed").waitFor();
            else await row(id).locator(".key-quotas.set").waitFor();
          }
          picked++;
        }
      }
      await page.context().close();
    }
    assert.ok(picked > 30, `${picked} settings picked from the ⋯`);
    assert.ok(shownAt[760] > 0 && shownAt[1280] > 14, `pills shown under the pointer: ${JSON.stringify(shownAt)}`);
  });

  // Tab onto "Quotas" in a narrow row showed its edge and no letter
  test(`${engine}: an unset pill the keyboard is on is whole, with its ring`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "de"]) {
      const page = await (await browser.newContext({ viewport: { width: 560, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(6000);
      page.setDefaultNavigationTimeout(60000);
      const w = { calls: 12, tokens: 340000, cost: 1.25 };
      await page.route("**/*", fixture(lang, "light", [], { lan: true, keyHolds: { work: { spend: { today: w, month: w, total: w } }, server: { name: "Build server", effortMax: "medium" }, laptop: { effortMin: "medium", effortMax: "xhigh", maxSessions: 3 } } }));
      await page.goto("http://magpie.test/?view=gateway");
      const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
      await row("work").waitFor();
      for (const id of ["work", "server", "laptop"]) for (const hovered of [false, true]) {
        if (hovered) await row(id).locator(".rename").hover(); else await page.mouse.move(5, 5);
        await row(id).locator(".copy").first().focus();
        const high = (await row(id).boundingBox()).height;
        const pills = [];
        for (let i = 0; i < 12; i++) {
          await page.keyboard.press(engine === "webkit" ? "Alt+Tab" : "Tab");
          await page.waitForTimeout(200);
          const at = await page.evaluate((id) => {
            const e = document.activeElement, r = e.closest("#gatewayKeys .acc"), box = (e) => e.getBoundingClientRect();
            if (r?.dataset.key !== id || e.matches(".gw-key-more")) return null;
            const s = getComputedStyle(e), text = document.createRange();
            text.selectNodeContents(e);
            return {
              text: e.textContent, set: e.classList.contains("set"), ring: s.outlineStyle !== "none" && parseFloat(s.outlineWidth) > 0 && s.opacity === "1",
              whole: box(text).width <= box(e).width - parseFloat(s.paddingLeft) - parseFloat(s.paddingRight) + .02,
              over: [...r.children].some((c) => box(c).right > box(r).right + .5) || box(e).top < box(r).top || box(e).bottom > box(r).bottom,
              high: box(r).height,
              // over the usage text it has a ground: no letters behind its own
              bare: [...r.querySelectorAll(".key-spend span")].some((c) => box(c).right > box(e).left && box(c).left < box(e).right && box(c).bottom > box(e).top + 4 && box(c).top < box(e).bottom - 4) && !/inset.*inset/.test(s.boxShadow),
              under: [3, box(e).width / 2, box(e).width - 3].some((x) => document.elementFromPoint(box(e).left + x, (box(e).top + box(e).bottom) / 2) !== e),
            };
          }, id);
          if (!at) break;
          if (!at.set) pills.push(at);
        }
        const where = `${lang} ${id}${hovered ? ", pointed at" : ""}`;
        assert.ok(pills.length >= 7, `${where}: Tab reached ${pills.map((p) => p.text)}`);
        assert.deepEqual(pills.filter((p) => !p.whole || !p.ring || p.over || p.under || p.bare || p.high !== high), [], `${where}: a focused pill is cut, has no ring, runs out of the row, makes it taller, or has the usage text over or behind it`);
      }
      await page.context().close();
    }
  });

  // the page in a phone's or a tablet's browser shows them all the time
  test(`${engine}: the phone page's unset pills are whole, beside a limit or not`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const w = { calls: 12, tokens: 340000, cost: 1.25 };
    for (const lang of ["en", "zh", "de"]) for (const width of [390, 560, 700]) {
      const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(6000);
      page.setDefaultNavigationTimeout(60000);
      await page.route("**/*", fixture(lang, "light", [], { lan: true, web: true, keyHolds: { server: { name: "Build server", effortMax: "medium" }, laptop: { spend: { today: w, month: w, total: w } } } }));
      await page.goto("http://magpie.test/?view=gateway");
      await page.locator('#gatewayKeys .acc[data-key="laptop"] .key-spend').waitFor();
      const bad = await page.locator("#gatewayKeys .acc[data-key]").evaluateAll((rows) => rows.flatMap((r) => {
        const box = (e) => e.getBoundingClientRect(), text = document.createRange(), line = r.querySelector(".key-spend");
        return [...r.querySelectorAll(":scope > :is(.amodels, .limit):not(.set)")].filter((e) => {
          text.selectNodeContents(e);
          return box(text).width > box(e).width - 13.98 || line && box(e).bottom > box(line).top;
        }).map((e) => `${r.dataset.key} ${e.textContent}`);
      }));
      assert.deepEqual(bad, [], `${lang} at ${width}px: pills cut, or over the usage text`);
      const names = await page.locator('#gatewayKeys .acc[data-key="laptop"] > .amodels:not(.set)').allTextContents();
      await page.locator('#gatewayKeys .acc[data-key="laptop"] .gw-key-more').click();
      const items = await page.locator(".row-menu .rm-name").allTextContents();
      assert.ok(names.length === 7 && items.length && !items.some((n) => names.includes(n)), `${lang} at ${width}px: the ⋯ has a pill the row shows: ${items}`);
      await page.context().close();
    }
  });
}
