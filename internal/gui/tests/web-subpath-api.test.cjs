const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const http = require('node:http');

// Run the shipped API function against a proxy that only serves its mount
// An origin-root fetch reaches another application's 404
const source = fs.readFileSync(path.join(__dirname, '../assets/app.js'), 'utf8');
const api = source.slice(source.indexOf('async function api('), source.indexOf('\nfunction notJSON('));

for (const mount of ['/', '/magpie/']) test(`API stays under ${mount}`, async (t) => {
  const server = http.createServer((req, res) => {
    res.setHeader('Content-Type', 'application/json');
    res.statusCode = req.url === mount + 'api/state' ? 200 : 404;
    res.end(JSON.stringify({ mount: req.url }));
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  t.after(() => new Promise((resolve) => server.close(resolve)));
  const base = `http://127.0.0.1:${server.address().port}${mount}`;
  const context = vm.createContext({
    web: true, sameReads: new Map(), readTags: new WeakMap(),
    readsSame: () => false, readKey: (path) => path, skelHold: async () => {}, noteAccounts: () => {},
    fetch: (url, options) => fetch(new URL(url, base), options),
  });
  vm.runInContext(api, context);
  const result = await context.api('state');
  assert.equal(result.mount, mount + 'api/state');
});
