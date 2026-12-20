// Manage agents lists the agents not hidden first, then the hidden ones, each
// group in the page's order, with a line over the hidden group (xMopf7RF on
// X: 已隐藏和未隐藏混排在一起看着费劲). Rows never move while the reader
// selects or another window refreshes the state; a save here regroups them.
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const path = require('node:path');
const { test } = require('node:test');
const { chromium, webkit } = require('playwright');
const assets = path.resolve(__dirname, '../assets');
const words = {
  en: ['Manage agents', 'Hide selected', 'Unhide selected', 'Hidden', 'Not hidden'],
  zh: ['批量管理', '隐藏所选', '取消隐藏所选', '已隐藏', '未隐藏'],
  'zh-TW': ['批次管理', '隱藏所選項目', '取消隱藏所選項目'],
  ja: ['エージェントを一括管理', '選択項目を非表示', '選択項目の非表示を解除'],
  de: ['Agents verwalten', 'Auswahl ausblenden', 'Auswahl einblenden'],
};
const ids = ['Codex', 'AgyCli', 'Agy', 'VSCode', 'CopilotJB', 'Air', 'AirIDE', 'DeepSeek', 'Raycast', 'Copilot', 'Pi', 'Zed'];
const hiddenAtStart = ['VSCode', 'CopilotJB', 'Air', 'AirIDE', 'Raycast', 'Copilot'];
for (const engine of process.env.BROWSER ? [process.env.BROWSER] : ['chromium', 'webkit']) {
  for (const lang of Object.keys(words)) {
    for (const width of [1100, 390]) {
      test(`${engine} ${lang} ${width}: not hidden first, hidden after, rows steady while selecting`, async (t) => {
        const browser = await (engine === 'webkit' ? webkit.launch() : chromium.launch({ channel: 'chromium' }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 560 }, reducedMotion: 'reduce' });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const agent = (id) => ({ id, name: id, icon: 'generic', wired: false, fields: [] });
        const theme = 'light';
        const state = { agents: ids.map(agent), profiles: [], settings: { lang, theme, agentOrder: ids, agentsHidden: [...hiddenAtStart] } };
        const errors = [];
        page.on('pageerror', (e) => errors.push(e.message));
        await page.route('**/*', async (route) => {
          const req = route.request(), url = new URL(req.url());
          const json = (data) => route.fulfill({ json: data });
          if (url.pathname === '/boot.js') return route.fulfill({ contentType: 'text/javascript', body: `window.bootPrefs = ${JSON.stringify({ lang, theme, web: true })};` });
          if (url.pathname === '/wails/runtime.js') return route.fulfill({ contentType: 'text/javascript', body: 'export const Window = {};' });
          if (url.pathname === '/api/state') return json(state);
          if (url.pathname === '/api/agents/arrange') {
            const b = req.postDataJSON();
            Object.assign(state.settings, { agentOrder: b.order, agentsHidden: b.hidden, agentsShown: b.shown });
            return json(state.settings);
          }
          if (url.pathname === '/api/library') return json({ agents: [] });
          if (url.pathname === '/api/plugins') return json({ plugins: [] });
          if (url.pathname === '/api/usage/quotas') return json([]);
          if (url.pathname === '/api/groups') return json({ groups: [] });
          if (url.pathname === '/api/agents/cli') return json({ agents: {}, pending: false });
          if (url.pathname === '/api/providers') return json({ providers: [], presets: [], gateway: { running: true } });
          if (url.pathname.startsWith('/api/')) return json({});
          const file = path.join(assets, url.pathname === '/' ? 'index.html' : url.pathname);
          try { return await route.fulfill({ body: await fs.readFile(file), contentType: { '.js': 'text/javascript', '.css': 'text/css', '.html': 'text/html', '.svg': 'image/svg+xml' }[path.extname(file)] }); }
          catch { return route.fulfill({ status: 404, body: '' }); }
        });
        await page.goto('http://magpie.test/');
        const [manage, hide, show, hiddenWord, shownWord] = words[lang];
        await page.locator('#agents > .ag-manage-bar').waitFor();
        await page.getByRole('button', { name: manage, exact: true }).click();
        const dialog = page.getByRole('dialog'), search = dialog.locator('input[type=search]');
        const button = (name) => dialog.getByRole('button', { name, exact: true });
        await dialog.getByRole('checkbox').first().waitFor();
        const order = () => dialog.locator('.ag-manage-row').evaluateAll((rs) => rs.map((r) => r.dataset.id));
        const split = () => dialog.locator('.ag-manage-row.ag-manage-split').evaluateAll((rs) => rs.map((r) => r.dataset.id));
        const shown = (hidden) => ids.filter((id) => !hidden.includes(id));
        const grouped = (hidden) => [...shown(hidden), ...ids.filter((id) => hidden.includes(id))];

        assert.deepEqual(await order(), grouped(hiddenAtStart), 'not hidden first, then hidden, each in the page order');
        assert.deepEqual(await split(), ['VSCode'], 'one line, over the first hidden row');
        if (hiddenWord) {
          const states = await dialog.locator('.ag-manage-state').allTextContents();
          assert.deepEqual(states, grouped(hiddenAtStart).map((id) => hiddenAtStart.includes(id) ? hiddenWord : shownWord));
        }
        // the line is a line, not a gap the reader has to read: it spans the row
        const line = await dialog.locator('.ag-manage-split').evaluate((r) => {
          const s = getComputedStyle(r), b = r.getBoundingClientRect(), list = r.parentElement.getBoundingClientRect();
          return { border: s.borderTopWidth, style: s.borderTopStyle, width: Math.round(b.width), list: Math.round(list.width) };
        });
        assert.equal(line.style, 'solid');
        assert.equal(line.border, '1px');
        assert.equal(line.width, line.list, 'the line spans the list');
        assert(await dialog.evaluate((d) => d.scrollWidth <= d.clientWidth), 'the dialog does not overflow');
        if (process.env.ROW_SHOT) {
          await search.evaluate((e) => e.blur());
          await dialog.locator('.ag-manage-split').evaluate((r) => r.scrollIntoView({ block: 'center' }));
          await page.waitForTimeout(600);
          await dialog.screenshot({ path: `${process.env.ROW_SHOT}-${engine}-${lang}-${width}.png` });
        }

        // search keeps the grouping: "Co" matches Codex, CopilotJB and Copilot
        await search.fill('co');
        assert.deepEqual(await order(), ['Codex', 'VSCode', 'CopilotJB', 'Copilot']);
        assert.deepEqual(await split(), ['VSCode']);
        // a search of hidden ones only has nothing above them to divide
        await search.fill('air');
        assert.deepEqual(await order(), ['Air', 'AirIDE']);
        assert.deepEqual(await split(), []);
        await search.fill('');

        // selecting never moves a row, nor the list's scroll
        // the reader left the search: a scroll with a typed field focused is
        // the field's pin's (keepPin in app.js), not the reader's
        await search.evaluate((e) => e.blur());
        const scroller = await page.evaluate(() => {
          let n = document.querySelector('.ag-manage-rows');
          while (n && n.scrollHeight <= n.clientHeight + 1) n = n.parentElement;
          if (!n) return '';
          n.dataset.scrollTest = '1';
          n.scrollTop = 120;
          return n.className || n.id || n.tagName;
        });
        const top = () => page.evaluate(() => document.querySelector('[data-scroll-test]')?.scrollTop ?? 0);
        const before = await top();
        // a click in the page's own script: Playwright's click scrolls the row into view itself
        for (const id of ['DeepSeek', 'Raycast', 'Pi']) await dialog.getByRole('checkbox', { name: id, exact: true }).evaluate((c) => c.click());
        assert.deepEqual(await order(), grouped(hiddenAtStart), 'selecting leaves the order');
        if (scroller) assert.equal(await top(), before, `selecting leaves ${scroller}'s scroll`);

        // another window hides Codex: its label says so, its row stays where it is
        state.settings = { ...state.settings, agentsHidden: [...hiddenAtStart, 'Codex'] };
        await page.evaluate(() => load());
        if (hiddenWord) await page.waitForFunction((w) => document.querySelector('.ag-manage-row[data-id="Codex"] .ag-manage-state')?.textContent === w, hiddenWord);
        else await page.waitForFunction(() => hiddenIds().includes('Codex'));
        assert.deepEqual(await order(), grouped(hiddenAtStart), 'a refresh from elsewhere moves no row');
        // nor does the next search's redraw: groups change by a save here, or opening again
        await search.fill('d');
        await search.fill('');
        assert.deepEqual(await order(), grouped(hiddenAtStart), 'a search after a refresh keeps the groups');
        assert.deepEqual(await dialog.locator('input:checked').evaluateAll((cs) => cs.map((c) => c.closest('.ag-manage-row').dataset.id)), ['DeepSeek', 'Pi', 'Raycast'], 'and keeps the selection');

        // a save here regroups: DeepSeek and Pi go into the hidden group
        await button(hide).click();
        let hidden = [...hiddenAtStart, 'Codex', 'DeepSeek', 'Pi'];
        await page.waitForFunction(() => document.querySelectorAll('.ag-manage-row input:checked').length === 0);
        assert.deepEqual(new Set(state.settings.agentsHidden), new Set(hidden));
        assert.deepEqual(await order(), grouped(hidden), 'a save here puts each row in its group');
        assert.deepEqual(await split(), ['Codex']);

        // unhiding brings rows back up, in the page order
        await dialog.getByRole('checkbox', { name: 'Raycast', exact: true }).check();
        await dialog.getByRole('checkbox', { name: 'Codex', exact: true }).check();
        await button(show).click();
        hidden = hidden.filter((id) => id !== 'Raycast' && id !== 'Codex');
        await page.waitForFunction(() => document.querySelectorAll('.ag-manage-row input:checked').length === 0);
        assert.deepEqual(new Set(state.settings.agentsHidden), new Set(hidden));
        assert.deepEqual(await order(), grouped(hidden));
        assert.deepEqual(await split(), ['VSCode']);
        assert.deepEqual(errors, []);
      });
    }
  }
}
