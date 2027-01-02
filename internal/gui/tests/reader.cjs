// The app deliberately undoes unsolicited scrollIntoView (including Playwright's
// automatic scroll). Bring a control into sight with real wheel input first.
// Wholly in sight: one cut off by a fraction of a pixel at the view's foot
// was scrolled the rest of the way by Playwright's click itself, before the
// app saw the click, and the page moved 1px under it (860 to 861 on the
// Usage page's Fetch from archive, once the archive switch in its header
// had moved the rows 4px down).
async function inView(page, locator) {
  await locator.waitFor({state:"visible"});
  if (await locator.evaluate(e => !e.closest("#view-usage"))) return;
  const view = page.locator("#view-usage");
  const v = await view.boundingBox();
  await page.mouse.move(v.x + v.width / 2, v.y + v.height / 2);
  for (let i = 0; i < 80; i++) {
    const b = await locator.boundingBox();
    if (!b) { await page.waitForTimeout(40); continue; }
    // one taller than the view: its top in sight
    if (b.y >= v.y && (b.y + b.height <= v.y + v.height || (b.height > v.height && b.y < v.y + v.height))) {
      await page.waitForTimeout(300);
      return;
    }
    const delta = b.y < v.y ? -20 : 20;
    await page.mouse.wheel(0, delta);
    await page.waitForTimeout(40);
  }
  throw new Error("control did not come into sight: " + JSON.stringify({view:v,target:await locator.boundingBox(),scroll:await view.evaluate(e=>e.scrollTop)}));
}

// reach is inView for any page: the reader wheels the view the control is
// in (its .view) until the control is wholly in that view and nothing drawn
// over it (a sticky bar, the window's foot) takes the point Playwright will
// press. Playwright's own scroll is put back by the app, as any scroll that
// isn't the reader's, and one partly in sight it doesn't scroll at all, so
// its press can wait on a control out of sight or under a bar till it times
// out (in WebKit; Chromium gets through some of these by a few pixels).
// Each wheel step waits for its scroll to land before the control is
// looked at again: a wheel's scroll reaches the page a frame or more after
// it is sent, and on a busy machine a fixed pause read where the control
// was before it. The next step was sent on that stale reading, the view
// went past the control, under the header, and the click that followed
// was on a control out of sight (#2370).
async function reach(page, locator) {
  await locator.waitFor({ state: "visible" });
  const id = await viewOf(page, locator);
  if (!id) return;
  const v = await page.locator("#" + id).boundingBox();
  await page.mouse.move(v.x + v.width / 2, v.y + v.height / 2);
  let stalls = 0, lists = true;
  const position = () => locator.evaluateAll((es, lists) => {
    const e = es.length === 1 ? es[0] : null, view = e?.closest(".view");
    if (!view) return null;
    const b = e.getBoundingClientRect(), v = view.getBoundingClientRect();
    const sticky = [...view.querySelectorAll("*")].filter((n) => {
      const r = n.getBoundingClientRect();
      // a held head stops under the view's top padding, 3px (--ring-room)
      return getComputedStyle(n).position === "sticky" && r.top <= v.top + 4 && r.bottom > v.top;
    });
    const top = Math.max(v.top, ...sticky.map((n) => n.getBoundingClientRect().bottom));
    const x = b.left + b.width / 2, y = b.top + b.height / 2;
    const inside = b.top >= top && b.bottom <= v.bottom, hit = document.elementFromPoint(x, y);
    const at = { clear: inside && !!hit && (e === hit || e.contains(hit)), down: y > v.top + v.height / 2 };
    if (at.clear || !lists) return at;
    // cut off by a list that scrolls by itself, as a request past the rows
    // Routing's list has room for (6ef79817fc): the page's wheel never
    // brings it out, so the reader wheels over what shows of the list
    for (let l = e.parentElement; l && l !== view; l = l.parentElement) {
      if (l.scrollHeight <= l.clientHeight || !/auto|scroll/.test(getComputedStyle(l).overflowY)) continue;
      const r = l.getBoundingClientRect(), from = Math.max(r.top, top), to = Math.min(r.bottom, v.bottom);
      if (b.height > r.height || (b.top >= r.top && b.bottom <= r.bottom)) continue;
      if (to - from < 8) return { clear: false, down: r.top > v.top + v.height / 2 };
      return { clear: false, down: b.bottom > r.bottom, list: { x: r.left + r.width / 2, y: (from + to) / 2, top: b.top } };
    }
    return at;
  }, lists);
  // 20px a wheel: 120 of them reached only 2,400px down, and once Settings'
  // lines wrapped whole (arculongus on Discord) Allowances' last account
  // was further than that at 420px. The view's end stops it sooner.
  for (let i = 0; i < 400; i++) {
    // found and read in one call (evaluateAll): locator.evaluate finds the
    // control in one call and reads it in the next, and a part the page
    // draws again in between (Routing's account rows, a row whose numbers
    // moved) hands it the element just replaced, out of the page, a box of
    // zeros at the window's top that reads as in sight (#2658)
    let at = await position();
    // drawn again between two looks, or not drawn yet: look again
    if (!at) { await page.waitForTimeout(40); continue; }
    if (at.clear) {
      await page.waitForTimeout(300);
      at = await position();
      if (at?.clear) return;
      if (!at) { await page.waitForTimeout(40); continue; }
    }
    if (at.list) {
      await page.mouse.move(at.list.x, at.list.y);
      await page.mouse.wheel(0, at.down ? 20 : -20);
      // a list that doesn't take the wheel is left be: the page's turn
      let moved = false;
      for (let j = 0; j < 25 && !moved; j++) {
        await page.waitForTimeout(40);
        moved = await locator.evaluateAll((es, was) => es.length === 1 && Math.abs(es[0].getBoundingClientRect().top - was) > 0.5, at.list.top);
      }
      if (!moved) lists = false;
      continue;
    }
    // landed, or the view is at its end and the wheel moves nothing: three
    // of those in turn and the control can't be brought clear
    stalls = (await wheeled(page, id, at.down ? 20 : -20)) ? 0 : stalls + 1;
    if (stalls >= 3) break;
  }
  throw new Error("control did not come clear into sight: " + JSON.stringify({ view: v, target: await locator.boundingBox() }));
}

// viewOf: the id of the view the control is in ("" for none), read once
// it is in the page: an element just drawn again over is out of it, and in
// no view (#2658). With inView it also looks again while the control is in
// the page but in no view: wheelTo needs a view, and once read a row in
// none and asked for the view "#" (privacy-model, #5292). reach takes ""
// as a control outside every view, as in a dialog, and returns.
async function viewOf(page, locator, inView = false) {
  for (let i = 0; i < 50; i++) {
    const id = await locator.evaluateAll((es) => es.length === 1 ? es[0].closest(".view")?.id || "" : null);
    if (id || (id === "" && !inView)) return id;
    await page.waitForTimeout(40);
  }
  throw new Error((inView ? "control not in a view: " : "control not in the page: ") + locator);
}

// wheeled sends one wheel over the view and waits for its scroll to land;
// false when the view didn't move in a second (it is at its end). The
// wheel is sent over a point of the view with no box of its own that
// scrolls under it: one under the pointer takes the wheel first, as
// Routing's steps did once they scrolled in 200px (ca9b5048e), and the
// view never moved.
async function wheeled(page, id, dy) {
  const { was, x, y } = await page.locator("#" + id).evaluate((v) => {
    const r = v.getBoundingClientRect();
    const scrolls = (e) => e.scrollHeight > e.clientHeight && /auto|scroll/.test(getComputedStyle(e).overflowY);
    for (let fy = 0.5; fy < 1; fy += 0.1) for (const fx of [0.5, 0.15, 0.85, 0.02]) for (const s of [1, -1]) {
      const x = r.left + r.width * fx, y = r.top + r.height * (s > 0 ? fy : 1 - fy);
      let e = document.elementFromPoint(x, y);
      if (!e || !v.contains(e)) continue;
      while (e !== v && !scrolls(e)) e = e.parentElement;
      if (e === v) return { was: v.scrollTop, x, y };
    }
    return { was: v.scrollTop, x: r.left + r.width / 2, y: r.top + r.height / 2 };
  });
  await page.mouse.move(x, y);
  await page.mouse.wheel(0, dy);
  return page.waitForFunction(([id, was]) => document.getElementById(id).scrollTop !== was, [id, was], { timeout: 1000 }).then(() => true, () => false);
}

// wheelTo scrolls the page the way a reader does, down till the control's
// top is at y or above, so a click that moved the page would show; then
// reach makes sure it is clear in sight. Each wheel lands before the
// control is looked at again (#2370).
async function wheelTo(page, locator, y) {
  await locator.waitFor({ state: "visible" });
  const id = await viewOf(page, locator, true);
  const v = await page.locator("#" + id).boundingBox();
  await page.mouse.move(v.x + v.width / 2, v.y + v.height / 2);
  for (let i = 0; i < 80; i++) {
    const top = await locator.evaluateAll((es) => es.length === 1 && es[0].closest(".view") ? es[0].getBoundingClientRect().top : null);
    if (top == null) { await page.waitForTimeout(40); continue; }
    if (top <= y) break;
    if (!(await wheeled(page, id, 50))) break;
  }
  await reach(page, locator);
}

// press clicks a control where a reader would: wheeled into sight first, in
// an editor (inEditor) or on a page (reach). The app undoes Playwright's own
// scroll before a click. In an editor that is while a typed field has the
// focus, from 400ms after the last press on: a quick machine's click got in
// before that, and a busy one's was put back at every try till it timed out
// (mcp-oauth-app's Save and sign in, WebKit, 390px).
async function press(page, locator) {
  await locator.waitFor({ state: "visible" });
  if (await locator.evaluate((e) => !!e.closest("#modal .ebody"))) await inEditor(page, locator);
  else await reach(page, locator);
  await locator.click();
}

async function click(page, locator) {
  await inView(page, locator);
  await locator.click();
}

// Settings is drawn from each read of the settings, and opening the page
// reads them twice: the page's own read, then the window's load() once the
// state is in. Every row is replaced by the second draw, so a row found
// after the first is detached under whatever the test does to it next
// (#1653: scrollIntoViewIfNeeded in WebKit on a busy machine). Call
// watchSettingsReads before page.goto; settingsDrawn then waits until load()
// has asked for its read and every read asked for has been drawn. A page is
// watched once however many times it is opened.
const watched = new WeakSet();
async function watchSettingsReads(page, also = []) {
  if (watched.has(page)) return;
  watched.add(page);
  await page.addInitScript((also) => {
    const reads = window.__settingsReads = { asked: 0, drawn: 0 };
    const fetch0 = window.fetch;
    window.fetch = function (input, init) {
      const p = fetch0.apply(this, arguments);
      const url = new URL(typeof input === "string" ? input : input.url, location.href);
      if ((url.pathname !== "/api/settings" && !also.includes(url.pathname)) || (init?.method || "GET") !== "GET") return p;
      reads.asked++;
      // drawn a task after its body is in: loadSettings draws in the
      // microtasks that follow
      const drawn = () => setTimeout(() => reads.drawn++);
      return p.then((res) => {
        const text = res.text;
        res.text = function () { return text.call(this).finally(drawn); };
        return res;
      }, (e) => { drawn(); throw e; });
    };
  }, also);
}

// load.done is set in the same run of load() that then asks for the
// settings, with no wait between, so once it is set the read is counted.
// Until the rows' own modules are in, the open page keeps its place unseen
// (.set-wait): a row read then is there but not visible. The tabs out of
// sight are drawn a moment after the one shown (setDue, which older assets
// haven't).
const settingsDrawn = (page) => page.waitForFunction(() => load.done && __settingsReads.asked === __settingsReads.drawn
  && !(view === "settings" && document.querySelector("#view-settings.set-wait"))
  && (typeof setDue === "undefined" || !setDue.length));

// openPart opens a part of Settings (a tab, or its entry in the sidebar's
// strip) the way the keyboard does. A click waits for the tab to hold still
// over two animation frames, and on a loaded machine WebKit draws no frames
// for seconds while the page itself runs on, so the click can sit out the
// test's whole timeout over a tab that isn't moving (#2150). Enter on the
// focused button clicks it with no frame to wait for. In magpie web on a
// phone the tabs are one menu at the page's top (phonetabs.js, efdc4c158),
// and the part is picked there, from the keyboard too.
async function openPart(page, id) {
  const name = await subName(page, "#setTabs", { id: "setTab-" + id });
  if (name === null) return page.locator(`:is(#setTab-${id}, .nav-s[data-of=setTab-${id}]):visible`).press("Enter");
  await subPick(page, page.locator("#view-settings .sub-menu"), name);
}
// openLibTab opens a tab of the Library by its words (its count after
// " · " left out): its strip's tab, the sidebar's at a wide window, or, in
// magpie web on a phone, the pick in the tab menu the strip is past five
// tabs (phonetabs.js). It presses Enter, as openPart does. The strip is
// drawn again as the Library's lists come in, so it waits for the tab or
// the menu first, and then for the strip to have the tab: the menu can
// show before the Library's list is in, and so before a tab the list
// brings (Pi's, with a Pi).
async function openLibTab(page, name) {
  const words = name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  // the strip's "MCP servers · 3"; the sidebar's name in a span, its count beside it
  const strip = new RegExp(`^\\s*${words}( · .*)?\\s*$`);
  const tab = page.locator("#view-library .lib-tabs > button:visible").filter({ hasText: strip })
    .or(page.locator(".nav-s:visible").filter({ has: page.locator("span").filter({ hasText: new RegExp(`^\\s*${words}\\s*$`) }) })).first();
  const menu = page.locator("#view-library .sub-menu:visible");
  await tab.or(menu).first().waitFor();
  await page.locator("#view-library .lib-tabs > button").filter({ hasText: strip }).first().waitFor({ state: "attached" });
  const said = await subName(page, "#view-library .lib-tabs", { name });
  if (said === null) return tab.press("Enter");
  await subPick(page, menu, said);
}
// subName says whether a page's tab strip is a menu on a phone, as
// phonetabs.js decides it: null when it isn't (not a phone, or five shown
// tabs or fewer). When it is, it gives the words of the tab (by its id, or
// its words, with any count after " · ") that the menu lists it by, the
// count left out.
async function subName(page, strip, by) {
  await page.locator(strip).waitFor({ state: "attached" });
  return page.locator(strip).evaluate((s, by) => {
    const tabs = [...s.querySelectorAll(":scope > button")].filter((b) => !b.hidden);
    if (!(typeof phoneWeb === "function" && phoneWeb() && !document.body.classList.contains("panel") && tabs.length > 5)) return null;
    const said = (b) => b.textContent.trim().replace(/ · .*$/, "");
    const tab = tabs.find((b) => by.id ? b.id === by.id : said(b) === by.name);
    if (!tab) throw new Error("no such tab: " + JSON.stringify(by));
    return said(tab);
  }, by);
}
// subPick opens a page's tab menu on a phone and picks a tab there by its
// words and any count, never by its place: the menu lists the strip's
// tabs as they are when it opens, so a tab drawn in before it would put
// another tab at a place read earlier (7c06821d8 picks a tab the same
// way). It presses Enter on both, as openPart presses a tab, and waits for
// the list to close.
async function subPick(page, menu, name) {
  await menu.press("Enter");
  const pop = page.locator(".sub-menu-pop");
  await pop.waitFor();
  const words = name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const item = pop.locator(".pm-item", { has: page.locator(".pm-name", { hasText: new RegExp(`^\\s*${words}( · .*)?\\s*$`) }) });
  const n = await item.count();
  if (n !== 1) throw new Error(`the tab menu has ${n} of ${JSON.stringify(name)}: ` + (await pop.locator(".pm-name").allTextContents()).join(" | "));
  await item.press("Enter");
  await pop.waitFor({ state: "detached" });
}

// agentRow is a connected agent as /api/state lists it, opened by its
// Details; openAgentSettings opens it on the Agents page, where its own
// settings are (Settings had them till the owner, 10-20), and waits till
// they are read and drawn. Watch the settings reads first.
const agentRow = (id, name) => ({ id, name, icon: id, wired: true, fields: [{ key: "model", label: "model", value: "relay/m1", options: [{ value: "relay/m1", label: "m1", ref: "relay/m1" }] }] });
async function openAgentSettings(page, id = "codex") {
  const link = page.locator(`.row.agent[data-id="${id}"] .ag-link`);
  await reach(page, link);
  await link.click();
  await page.locator(`.row.agent[data-id="${id}"] .ag-prefs`).waitFor();
  await page.waitForFunction(() => __settingsReads.asked > 0 && __settingsReads.asked === __settingsReads.drawn);
}

// settled waits for the page's motion to end: a routing group opening
// into its editor moves its height and parts for ~700ms (91b0be836), and
// where a control will be is read once that has stopped. Two frames pass
// first: WebKit lists an animation a click started only a frame later, so
// a look right after the click found none and went on.
async function settled(page) {
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  await page.waitForFunction(() => !document.getAnimations().some((a) => a.playState === "running" && Number.isFinite(a.effect?.getComputedTiming().endTime)));
}

// scrollStill waits for a view's scroll to stop: ten frames with no
// change, or about five seconds. WebKit on Linux works a wheel off over
// several frames, and wheels sent meanwhile add up, so a box read before
// then is where the page was on its way, not where it lands (#9272).
async function scrollStill(view) {
  await view.evaluate((v) => new Promise((done) => {
    let last = v.scrollTop, still = 0, n = 0;
    const look = () => {
      if (v.scrollTop !== last) { last = v.scrollTop; still = 0; } else still++;
      if (still >= 10 || ++n > 300) done(); else requestAnimationFrame(look);
    };
    requestAnimationFrame(look);
  }));
}

// pickItem presses an item of an open picker where the reader sees it.
// A model picker is drawn again when its first read of /api/model-speeds
// answers (readSpeeds, once a minute and after every load), so an item
// found before that is detached by the time its box is asked for, and
// Playwright gives null (#4274: searcher-pick's Automatic after a reload).
// The item is found again each frame until its box is the same twice.
async function pickItem(page, locator) {
  let last = "";
  for (let i = 0; i < 200; i++) {
    const b = await locator.boundingBox().catch(() => null);
    const now = JSON.stringify(b);
    if (b && now === last) {
      await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
      return;
    }
    last = now;
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  }
  throw new Error("the picker's item never settled: " + last);
}


// provPrefsProviders: /api/providers with a signed-in subscription for each
// id, so its editor holds its warm-ups, check-in and resets (PROV_PREFS);
// an id with no built-in row comes from a plugin of that name
const BUILTIN_SUBS = new Set(["codex", "claude", "workbuddy", "qoder", "qoder-cn"]);
function provPrefsProviders(ids, names = {}) {
  const base = { icon: "generic", chat: "https://example.invalid/v1", models: [], agents: [], fallback: [], headers: {}, keyList: [], routing: "" };
  return {
    providers: ids.map((id) => ({ ...base, id, name: names[id] || id, account: { agent: id, agentName: names[id] || id, user: "ann@example.test", logins: [{ agent: id, user: "ann@example.test", plan: "Pro", active: true, on: true }] } })),
    plugins: ids.filter((id) => !BUILTIN_SUBS.has(id)).map((id) => ({ id, pid: id, name: names[id] || id, spec: "fixture-" + id, methods: [] })),
    presets: [], excluded: [], gateway: { running: true, window: true },
  };
}
// openProvPrefs: the provider's editor, its Advanced opened on its own
// settings (fields there since the owner's 11-09)
async function openProvPrefs(page, id) {
  await page.goto(`http://magpie.test/?view=providers&edit=${encodeURIComponent(id)}`);
  const adv = page.locator(".editor details.advanced");
  await adv.waitFor({ timeout: 60000 });
  if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
  await page.locator(".editor .prov-prefs .row").filter({ visible: true }).first().waitFor({ timeout: 60000 });
  // and the editor at rest: with a warm-up or check-in on, Advanced opens
  // on its own, so no click waits out the modal's opening and a row read
  // now is read mid-scale (warm-at-times, WebKit 900px, 0.66px over)
  await page.waitForFunction(() => !document.querySelector("#modal").getAnimations({ subtree: true })
    .some((a) => a.playState === "running" && a.effect?.getComputedTiming().endTime !== Infinity), null, { timeout: 60000 });
}
// inEditor brings a control in a provider's editor into sight. The editor
// is in the modal, whose body isn't a view, so the app lets the scroll
// stand; then it waits till no box has scrolled for ten frames, so a check
// that a click left the page where it was reads it at rest. Model settings
// lies over the editor in a sheet that scrolls on its own (modelsheet.js):
// a control in it is brought into the sheet's sight, not the body's under it.
const editorScroller = ".msheet > .mnames, .ebody";
async function inEditor(page, locator) {
  // a code scroll is put back (gui-shell.md, "A click never moves"): the
  // wheel over the editor's body, as a reader, till the element is inside
  // it, clear of the bar under it; a save draws the lists again, so the
  // element is found again each time
  for (let round = 0; round < 5; round++) {
  await locator.waitFor({ state: "visible" });
  let inside = false;
  for (let i = 0; i < 200; i++) {
    const at = await locator.evaluateAll((es, scroller) => {
      const e = es.length === 1 ? es[0] : null, body = e?.closest(scroller);
      if (!e || !e.isConnected) return null;
      if (!body) return { none: true };
      const r = e.getBoundingClientRect(), v = body.getBoundingClientRect();
      // a point whose nearest box that can scroll is the body: one inside
      // it (a list of its own) takes the wheel first, even with nothing
      // to scroll in Chromium, and the body never moves
      const scrolls = (n) => /auto|scroll/.test(getComputedStyle(n).overflowY);
      let px = v.left + v.width / 2, py = (v.top + v.bottom) / 2;
      find: for (let fy = 0.5; fy < 1; fy += 0.1) for (const fx of [0.5, 0.15, 0.85, 0.02]) for (const s of [1, -1]) {
        const x = v.left + v.width * fx, y = v.top + v.height * (s > 0 ? fy : 1 - fy);
        let n = document.elementFromPoint(x, y);
        if (!n || !body.contains(n)) continue;
        while (n !== body && !scrolls(n)) n = n.parentElement;
        if (n === body) { px = x; py = y; break find; }
      }
      // and nothing lies over it (a bar held at the editor's foot): a
      // click there would be scrolled to by Playwright first
      const h = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
      const over = !!h && h !== e && !e.contains(h);
      return { top: r.top, bottom: r.bottom, vt: v.top, vb: v.bottom, px, py, over, low: r.top > (v.top + v.bottom) / 2 };
    }, editorScroller);
    if (!at) { await page.waitForTimeout(40); continue; }
    if (at.none) { await locator.scrollIntoViewIfNeeded(); inside = true; break; }
    if (at.top >= at.vt + 8 && at.bottom <= at.vb - 8 && !at.over) { inside = true; break; }
    await page.mouse.move(at.px, at.py);
    const up = at.top < at.vt + 8 || at.over && !at.low;
    // far off, half the way left at a time, and that scroll at rest before
    // the next: 40px a wheel took a minute a case over 400 accounts' lines
    // (account-find), and most of it was the wheel
    const left = up ? at.vt + 8 - at.top : at.bottom - (at.vb - 8), far = left > 400;
    const by = far ? Math.min(left / 2, 1200) : 40;
    await page.mouse.wheel(0, up ? -by : by);
    await page.waitForTimeout(30);
    if (far) await locator.evaluateAll((es, scroller) => new Promise((done) => {
      const body = es[0]?.closest(scroller), end = performance.now() + 1000;
      let last = body?.scrollTop, same = 0;
      const f = () => { const now = body?.scrollTop; same = now === last ? same + 1 : 0; last = now; if (same >= 3 || performance.now() > end) done(); else requestAnimationFrame(f); };
      requestAnimationFrame(f);
    }), editorScroller);
  }
  await page.evaluate(() => new Promise((done) => {
    let last = "", same = 0;
    const at = () => [scrollY, ...[...document.querySelectorAll("*")].map((e) => e.scrollTop)].join(",");
    const f = () => { const now = at(); same = now === last ? same + 1 : 0; last = now; if (same >= 10) done(); else requestAnimationFrame(f); };
    requestAnimationFrame(f);
  }));
  // the editor drawn again meanwhile (a load come in) starts at its top:
  // reached again
  if (inside && await locator.evaluateAll((es, scroller) => {
    const e = es.length === 1 ? es[0] : null, body = e?.closest(scroller);
    if (!e || !body) return !!e;
    const r = e.getBoundingClientRect(), v = body.getBoundingClientRect();
    return r.top >= v.top && r.bottom <= v.bottom;
  }, editorScroller)) return;
  }
  throw new Error("not brought into the editor's sight: " + locator);
}

// The Usage page's Requests: a row's click opens that one request on a page
// of its own (#ledReqPane, geesehowardt7 on X), and Requests ‹ goes back to
// the list where it was left. openRequest gives the page's .led-detail.
async function openRequest(page, row) {
  await row.click();
  const d = page.locator("#ledReqPane .led-detail");
  await d.waitFor();
  return d;
}
async function closeRequest(page) {
  await page.locator("#ledReqPane .led-req-back").click();
  await page.locator("#ledReqPane").waitFor({ state: "hidden" });
}

// openPage opens a page from the navigation as the reader does: its tab, or,
// on a phone's tab bar where it is past the fifth, More and then its row in
// More's menu (phonetabs.js).
async function openPage(page, view) {
  const tab = page.locator(`#nav button[data-view="${view}"]`);
  if (await tab.isVisible()) await tab.click();
  else {
    await page.locator("#nav .nav-more").click();
    const name = (await tab.textContent()).trim();
    await page.locator(".nav-more-menu .pm-item", { hasText: name }).first().click();
  }
  await page.locator(`#view-${view}`).waitFor();
}

// recordNavigationErrors lists a page's errors, for a test that reloads its
// page or goes to another. The reads WebKit refuses as the page goes aren't
// among them, here or in a listener of a test's own (page-going.cjs).
function recordNavigationErrors(page, engine, errors, onError = (e) => errors.push(e.message)) {
  page.on("pageerror", onError);
}

// saidWhole: what a change to agent id said: the status line's own words,
// and past a short line the rest, kept in the agent's Details and opened
// from the status line's Details (agentnote.js; keshen754041 on X).
async function saidWhole(page, id) {
  await page.waitForFunction(() => document.querySelector("#status")?.textContent.trim());
  const line = await page.evaluate(() => [...document.querySelector("#status").childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join("").trim());
  const more = page.locator("#status .status-act");
  if (!(await more.count())) return line;
  await more.click();
  const note = page.locator(`.row.agent[data-id="${id}"] .ag-said p`);
  await note.first().waitFor();
  return line + " " + (await note.allTextContents()).join(" ");
}

// The status timer clears the text but leaves the title behind.
async function expectStatus(page, want, { timeout, trim = false, posts } = {}) {
  try {
    await page.waitForFunction(({ want, trim }) => {
      const text = document.querySelector("#status")?.textContent;
      return (trim ? text?.trim() : text) === want;
    }, { want, trim }, { timeout });
  } catch (error) {
    if (error.name !== "TimeoutError") throw error;
    const status = await page.evaluate(() => {
      const line = document.querySelector("#status");
      return line && { text: line.textContent, title: line.title };
    });
    throw new Error(`Waiting for #status ${JSON.stringify({ want, status, posts })}`, { cause: error });
  }
}

// leftStill opens the box a chip on a group member's row is edited in, with
// the page wheeled to its end, and leaves it with the list laid out while it
// is emptied, as WebKit now and then does: how far that moved the page. A
// press on Save leaves the box too, and missed Save when it moved.
async function leftStill(page, chip) {
  const size = page.viewportSize();
  await page.setViewportSize({ width: size.width, height: 480 });
  await reach(page, chip);
  const id = await viewOf(page, chip);
  while (await wheeled(page, id, 400));
  const moved = await chip.evaluate((b) => {
    const v = b.closest(".view"), list = b.closest(".fbrow").parentElement;
    b.click();
    const box = document.activeElement, end = v.scrollTop;
    if (box.tagName !== "INPUT") return "no box";
    if (end + v.clientHeight < v.scrollHeight - 2) return "not at the page's end";
    let pulled = 0;
    list.replaceChildren = function (...a) { Element.prototype.replaceChildren.apply(this, a); pulled = end - v.scrollTop; };
    box.blur();
    delete list.replaceChildren;
    return pulled > 0 ? end - v.scrollTop : "emptying the list didn't pull the page";
  });
  await page.setViewportSize(size);
  return moved;
}

// intoSight is scrollIntoViewIfNeeded for a control in a list that is drawn
// again as the page's answers come in: the element found before such a draw
// is gone by the scroll ("not attached"), so it is found again. What isn't
// there at all still fails, as it did.
async function intoSight(locator) {
  for (let i = 0; ; i++) {
    try { return await locator.scrollIntoViewIfNeeded(); }
    catch (e) { if (i > 8 || !/not attached/.test(e.message)) throw e; }
  }
}

// openAdd opens the add sheet, for a test about what is in it. The Providers
// page's own button glides to the same catalog under the list instead
// (add-glide.test.cjs); Agents' and Routing's Add a provider open the sheet.
async function openAdd(page, { timeout } = {}) {
  // ready as for a press: the page is there and at rest
  await page.locator("#addProvider").click({ trial: true, timeout });
  await page.evaluate(() => openAddSheet());
}

module.exports = { openAdd, intoSight, press, saidWhole, openPage, openRequest, closeRequest, provPrefsProviders, openProvPrefs, inEditor, settled, scrollStill, inView, reach, wheelTo, click, openPart, openLibTab, watchSettingsReads, settingsDrawn, agentRow, openAgentSettings, pickItem, recordNavigationErrors, expectStatus, leftStill };
