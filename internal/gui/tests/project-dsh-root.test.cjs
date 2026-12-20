// #5172: a repository subfolder's skill chip must explain dsh's root-only
// lookup, while Codex, global dsh skills and repository-root projects work
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const path = require('node:path');
const { test } = require('node:test');
const { chromium, webkit } = require('playwright');
const assets = path.resolve(__dirname, '../assets');
const HOME = '/Users/emo', ROOT = HOME + '/repo', SUB = ROOT + '/app';
const words = {
  en: 'DeepSeek Harness reads project skills at {root}, not in this subfolder',
  zh: 'DeepSeek Harness 从 {root} 读取项目技能，不读取这个子文件夹',
  'zh-TW': 'DeepSeek Harness 從 {root} 讀取專案技能，不讀取這個子資料夾',
  ja: 'DeepSeek Harness はこのサブフォルダーではなく {root} からプロジェクトのスキルを読み込みます',
  de: 'DeepSeek Harness liest Projekt-Skills unter {root}, nicht in diesem Unterordner',
};
async function wheelTo(page, target) {
  const { width, height } = page.viewportSize();
  const top = width < 600 ? 165 : 65, bottom = height - (width < 600 ? 170 : 65);
  for (let i = 0; i <= 8; i++) {
    const box = await target.boundingBox();
    const center = box && box.y + box.height / 2;
    if (box && center >= top && center <= bottom && await target.evaluate((node) => {
      const rect = node.getBoundingClientRect();
      const hit = document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2);
      return hit === node || node.contains(hit);
    })) return;
    if (i === 8) assert.fail('the project control is reachable after scrolling: ' + JSON.stringify(box));
    await page.mouse.move(width - 30, height / 2);
    await page.mouse.wheel(0, center < top ? -300 : 300);
    await page.waitForTimeout(150);
  }
}
async function clickSaved(page, target) {
  await wheelTo(page, target);
  const old = await target.elementHandle();
  const saved = page.waitForResponse((r) => r.url().includes('/api/library/projects/') && r.request().method() === 'POST');
  await target.click();
  assert((await saved).ok());
  assert(await old.evaluate((node) => node.isConnected), 'saving keeps the button under the pointer');
  await old.dispose();
}
function server(lang, posts) {
  const state = { [SUB]: { pdf: ['codex', 'dsh'], global: ['codex'] }, [ROOT]: { pdf: ['dsh'] } };
  const plugins = { [SUB]: { 'saved-kit': ['codex', 'dsh'] }, [ROOT]: {} };
  const lib = () => ({
    dir: HOME + '/.magpie/library', backups: HOME + '/backups', home: HOME,
    agents: ['codex', 'dsh'].map((id) => ({ id, name: id === 'dsh' ? 'DeepSeek Harness' : 'Codex', icon: '', skills: HOME + '/.' + id + '/skills', projectSkills: '.agents/skills' })),
    instructions: { agents: [] }, servers: [], foundSkills: [], foundServers: [],
    skills: ['pdf', 'global', 'extra'].map((name) => ({ name, description: name, agents: name === 'global' ? ['dsh'] : [] })),
    plugins: ['pdf-kit', 'saved-kit'].map((name) => ({ name, version: '1.0.0', agents: [], skills: ['pdf'], mcp: [], hooks: [], subagents: [] })),
    projects: Object.entries(state).map(([dir, skills]) => ({ dir, name: path.basename(dir), copy: false, skills, plugins: plugins[dir], placed: [], servers: {}, wrote: {}, ...(dir === SUB ? { dshRoot: ROOT } : {}) })),
  });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === '/boot.js') return route.fulfill({ contentType: 'text/javascript', body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:'light',web:true};` });
    if (url.pathname === '/wails/runtime.js') return route.fulfill({ contentType: 'text/javascript', body: 'export const Window = {};' });
    if (url.pathname === '/api/state') return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: 'light' } } });
    if (url.pathname === '/api/library') return route.fulfill({ json: lib() });
    if (url.pathname.startsWith('/api/library/projects/')) {
      const body = req.postDataJSON();
      posts.push({ path: url.pathname, ...body });
      if (posts.hold) await posts.hold;
      const target = url.pathname.endsWith('/plugin') ? plugins : state;
      for (const name of body.names || [body.name]) target[body.dir][name] = body.agents;
      return route.fulfill({ json: { ...lib(), result: { changed: [], problems: [] } } });
    }
    if (url.pathname.startsWith('/api/')) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === '/' ? 'index.html' : url.pathname);
    const contentType = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.png': 'image/png' }[path.extname(file)];
    await route.fulfill({ contentType, body: await fs.readFile(file) });
  };
}
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ['chromium', 'webkit'])) {
  test(engine + ': dsh project skills explain the repository root boundary', async (t) => {
    assert.ok(['chromium', 'webkit'].includes(engine));
    const browser = await (engine === 'webkit' ? webkit.launch() : chromium.launch({ channel: 'chromium' }));
    t.after(() => browser.close());
    for (const lang of Object.keys(words)) for (const width of [1180, 420]) await t.test(lang + '/' + width, async () => {
      const posts = [], errors = [];
      const ctx = await browser.newContext({ viewport: { width, height: 1100 } });
      try {
        await ctx.addInitScript(() => {
          if (!localStorage.getItem('magpie.libTab')) localStorage.setItem('magpie.libTab', 'skills');
          // Skills' projects are in its In the library part
          if (!localStorage.getItem('magpie.skillPart')) localStorage.setItem('magpie.skillPart', 'library');
        });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on('pageerror', (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.message); });
        await page.route('**/*', server(lang, posts));
        await page.goto('http://magpie.test/');
        await page.locator('button[data-view="library"]').click();
        const card = page.locator('#view-library .lib-project').filter({ has: page.locator('.lib-projhead .lib-src', { hasText: /^~\/repo\/app$/ }) });
        await wheelTo(page, card.locator('.lib-projhead'));
        await card.locator('.lib-projhead').click();
        const row = (name) => card.locator('.lib-projskill').filter({ has: page.locator('.who > .name', { hasText: new RegExp('^' + name + '$') }) });
        const dsh = row('pdf').locator('.lib-ag[data-agent="dsh"]');
        await dsh.waitFor();
        assert.equal(await dsh.getAttribute('aria-disabled'), null, 'a saved unreachable choice can still be removed');
        assert.match(await dsh.getAttribute('class'), /\bblocked\b/);
        assert.ok((await dsh.getAttribute('title')).startsWith(words[lang].replace('{root}', ROOT)));
        await wheelTo(page, card.locator('.lib-projdsh'));
        if (process.env.MAGPIE_QA_DIR && lang === 'en') {
          await page.screenshot({ path: path.join(process.env.MAGPIE_QA_DIR, `5172-${engine}-${width}-note.png`) });
          await wheelTo(page, row('pdf'));
          await page.screenshot({ path: path.join(process.env.MAGPIE_QA_DIR, `5172-${engine}-${width}.png`) });
        }
        assert.equal(await row('pdf').locator('.lib-ag[data-agent="codex"]').getAttribute('aria-disabled'), null);
        const global = row('global').locator('.lib-ag[data-agent="dsh"]');
        assert.match(await global.getAttribute('class'), /\balways\b/);
        assert.ok(!(await global.getAttribute('title')).includes(ROOT), 'user-wide skills still reach dsh');
        await card.locator('.lib-projpick').click();
        const menu = page.locator('.proto-menu');
        await menu.locator('.pm-item', { hasText: /^extra$/ }).click();
        await page.keyboard.press('Escape');
        await page.waitForFunction(() => document.querySelector('#status').textContent.includes('extra'));
        assert.deepEqual(posts.map((x) => x.agents), [['codex']], 'bulk selection leaves dsh out of a subfolder');
        await clickSaved(page, row('pdf').locator('.lib-ag[data-agent="codex"]'));
        await page.waitForFunction(() => !document.querySelector('.lib-projskill .lib-ag[data-agent="codex"]')?.classList.contains('on'));
        assert.deepEqual(posts.at(-1).agents, ['dsh'], 'Codex can change its own project skill while the saved dsh choice stays');
        await clickSaved(page, dsh);
        await page.waitForFunction(() => [...document.querySelectorAll('.lib-project')].some((p) => p.querySelector('.lib-src')?.textContent === '~/repo/app' && p.querySelector('.lib-projskill .lib-ag[data-agent="dsh"]')?.getAttribute('aria-pressed') === 'false'));
        assert.deepEqual(posts.at(-1).agents, [], 'the saved unreachable dsh choice can be removed');
        assert.equal(await dsh.getAttribute('aria-disabled'), 'true');
        assert.equal(await dsh.getAttribute('title'), words[lang].replace('{root}', ROOT));
        const countAfterRemoval = posts.length;
        // aria-disabled is explanatory, so a real pointer can still ask why
        const box = await dsh.boundingBox();
        await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
        assert.equal(posts.length, countAfterRemoval, 'the unavailable chip cannot add dsh back');
        const root = page.locator('#view-library .lib-project').filter({ has: page.locator('.lib-projhead .lib-src', { hasText: /^~\/repo$/ }) });
        await wheelTo(page, card.locator('.lib-projhead'));
        await card.locator('.lib-projhead').click();
        await wheelTo(page, root.locator('.lib-projhead'));
        await root.locator('.lib-projhead').click();
        const rootDsh = root.locator('.lib-projskill .lib-ag[data-agent="dsh"]');
        assert.equal(await rootDsh.getAttribute('aria-disabled'), null, 'dsh works at a repository root');
        await clickSaved(page, rootDsh);
        await page.waitForFunction(() => [...document.querySelectorAll('.lib-project')].some((p) => p.querySelector('.lib-src')?.textContent === '~/repo' && p.querySelector('.lib-ag[data-agent="dsh"]')?.getAttribute('aria-pressed') === 'false'));
        assert.deepEqual(posts.at(-1).agents, [], 'the repository root dsh toggle sends its change');
        await page.evaluate(() => localStorage.setItem('magpie.libTab', 'plugins'));
        await page.reload();
        await page.locator('button[data-view="library"]').click();
        await wheelTo(page, card.locator('.lib-projhead'));
        await card.locator('.lib-projhead').click();
        const pluginRow = (p, name) => p.locator('.lib-projplugin').filter({ has: page.locator('.who > .name', { hasText: new RegExp('^' + name + '$') }) });
        const pluginDsh = pluginRow(card, 'pdf-kit').locator('.lib-ag[data-agent="dsh"]');
        await pluginDsh.waitFor();
        assert.equal(await pluginDsh.getAttribute('aria-disabled'), 'true', 'a plugin cannot add unreachable project skills either');
        assert.equal(await pluginDsh.getAttribute('title'), words[lang].replace('{root}', ROOT));
        const count = posts.length;
        await wheelTo(page, pluginDsh);
        const pluginBox = await pluginDsh.boundingBox();
        await page.mouse.click(pluginBox.x + pluginBox.width / 2, pluginBox.y + pluginBox.height / 2);
        assert.equal(posts.length, count, 'the unavailable plugin chip only explains the root');
        await clickSaved(page, pluginRow(card, 'pdf-kit').locator('.lib-ag[data-agent="codex"]'));
        await page.waitForFunction(() => [...document.querySelectorAll('.lib-project')].some((p) => p.querySelector('.lib-src')?.textContent === '~/repo/app' && p.querySelector('.lib-projplugin .lib-ag[data-agent="codex"]')?.getAttribute('aria-pressed') === 'true'));
        assert.equal(posts.at(-1).path, '/api/library/projects/plugin');
        assert.deepEqual(posts.at(-1).agents, ['codex'], 'Codex can receive the same plugin in a subfolder');
        const saved = pluginRow(card, 'saved-kit');
        await clickSaved(page, saved.locator('.lib-ag[data-agent="codex"]'));
        await page.waitForFunction(() => [...document.querySelectorAll('.lib-projplugin')].some((p) => p.querySelector('.name')?.textContent === 'saved-kit' && p.querySelector('.lib-ag[data-agent="codex"]')?.getAttribute('aria-pressed') === 'false'));
        assert.deepEqual(posts.at(-1).agents, ['dsh'], 'another plugin chip preserves the old dsh choice');
        const savedDsh = saved.locator('.lib-ag[data-agent="dsh"]');
        assert.equal(await savedDsh.getAttribute('aria-disabled'), null);
        assert.match(await savedDsh.getAttribute('class'), /\bblocked\b/);
        let release;
        await wheelTo(page, savedDsh);
        const oldSaved = await savedDsh.elementHandle();
        posts.hold = new Promise((resolve) => { release = resolve; });
        const answered = page.waitForResponse((r) => r.url().endsWith('/api/library/projects/plugin') && r.request().postDataJSON().name === 'saved-kit');
        try {
          await savedDsh.click();
          await page.waitForFunction(() => [...document.querySelectorAll('.lib-projplugin')].some((p) => p.querySelector('.name')?.textContent === 'saved-kit' && p.querySelector('.lib-ag[data-agent="dsh"]')?.getAttribute('aria-pressed') === 'false'));
          assert.deepEqual(posts.at(-1).agents, [], 'a saved unreachable plugin choice can be removed');
          assert.equal(await savedDsh.getAttribute('aria-disabled'), 'true', 'removal blocks a new add before the save answers');
          const countAfterPluginRemoval = posts.length;
          const savedBox = await savedDsh.boundingBox();
          await page.mouse.click(savedBox.x + savedBox.width / 2, savedBox.y + savedBox.height / 2);
          assert.equal(posts.length, countAfterPluginRemoval, 'the removed plugin choice cannot be added back');
        } finally {
          posts.hold = null; release(); await answered;
          assert(await oldSaved.evaluate((node) => node.isConnected), 'saving keeps the removed choice in place');
          await oldSaved.dispose();
        }
        await wheelTo(page, card.locator('.lib-projhead'));
        await card.locator('.lib-projhead').click();
        await wheelTo(page, root.locator('.lib-projhead'));
        await root.locator('.lib-projhead').click();
        const rootPlugin = pluginRow(root, 'pdf-kit').locator('.lib-ag[data-agent="dsh"]');
        assert.equal(await rootPlugin.getAttribute('aria-disabled'), null);
        await clickSaved(page, rootPlugin);
        await page.waitForFunction(() => [...document.querySelectorAll('.lib-project')].some((p) => p.querySelector('.lib-src')?.textContent === '~/repo' && p.querySelector('.lib-projplugin .lib-ag[data-agent="dsh"]')?.getAttribute('aria-pressed') === 'true'));
        assert.deepEqual(posts.at(-1).agents, ['dsh'], 'dsh can receive the plugin at the repository root');
        assert.deepEqual(errors, []);
      } finally { await ctx.close(); }
    });
  });
}
