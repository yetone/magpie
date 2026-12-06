// Run with Node's test runner; see README.md.
// #8483: a plugin that answers inactive with an until (raccoon: the daily
// credit hasn't landed in the bills yet) is asked again at that time, so
// its card shows the plugin's own message rather than "No check-in event
// now", and keeps Check in now after noon while that ask is pending. No
// browser: checkinRow runs in a VM with stand-ins for what it draws.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { test } = require('node:test');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '../assets/app.js'), 'utf8');
const start = source.indexOf('function checkinRow(');
const end = source.indexOf('function checkinVendorName(', start);
const today = '2026-11-30';
const until = '2026-11-30T08:00:00Z';
const pending = { day: today, outcome: 'inactive', until, msg: 'Daily credit is pending' };

function render(checkin, extra = {}) {
  const q = { checkins: true, checkinBy: 'plugin:example', checkin, ...extra };
  const el = (tag, cls, text) => ({ cls, text, dataset: {}, children: [],
    append(...children) { this.children.push(...children); }, setAttribute() {} });
  const row = vm.runInNewContext(source.slice(start, end) + '\ncheckinRow(q, true, [q])', {
    q, el, wbToday: () => today, pluginCheckin: id => ({ plugin: id }), pluginCheckinOn: () => true,
    t: key => key, state: {},
  });
  return { text: row.children[0].children[1].text, manual: row.children.some(c => c.cls === 'text ci-now') };
}

test('an inactive plugin with a retry time shows its message', () => {
  assert.equal(render(pending).text, pending.msg);
  assert.equal(render({ ...pending, again: true }).text, pending.msg);
  assert.equal(render({ ...pending, until: undefined }).text, 'No check-in event now · ' + pending.msg);
});

test('a pending plugin check-in can be requested after noon', () => {
  assert.equal(render(pending).manual, true);
  assert.equal(render(pending, { checkinOff: true }).manual, false);
  assert.equal(render({ ...pending, outcome: 'done' }).manual, false);
  assert.equal(render({ ...pending, until: undefined }).manual, false);
});
