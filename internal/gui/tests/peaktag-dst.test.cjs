const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const vm = require("node:vm");

const script = fs.readFileSync(path.join(__dirname, "../assets/peaktag.js"), "utf8");
// i18n.js's own listNames, in English
const words = vm.createContext({ window: {}, navigator: { language: "" } });
vm.runInContext(fs.readFileSync(path.join(__dirname, "../assets/i18n.js"), "utf8") + '; locale = "en"', words);
const summer = "21:00–00:00, Sunday to Thursday; 02:00–06:00, Monday to Friday";
const winter = "20:00–23:00, Sunday to Thursday; 01:00–05:00, Monday to Friday";
for (const [zone, day, expected] of [
  ["America/New_York", "2026-03-08", summer],
  ["America/New_York", "2026-11-01", winter],
  ["America/New_York", "2026-03-09", summer],
  ["America/New_York", "2026-10-31", winter],
  ["Asia/Shanghai", "2026-03-08", "09:00–12:00 and 14:00–18:00, Monday to Friday"],
  ["UTC", "2026-03-08", "01:00–04:00 and 06:00–10:00, Monday to Friday"],
]) {
  test(zone + " " + day, (t) => {
    const old = process.env.TZ;
    t.after(() => {
      if (old === undefined) delete process.env.TZ;
      else process.env.TZ = old;
    });
    process.env.TZ = zone;
    const window = {};
    vm.runInNewContext(script, {
      window,
      Date: class extends Date {
        constructor(...args) { super(...(args.length ? args : [day + "T12:00:00Z"])); }
      },
      dateFmt: (options) => new Intl.DateTimeFormat("en-US", options),
      hourClock: () => ({ hourCycle: "h23" }),
      listNames: words.listNames,
      t: (key, { hours }) => key.replace("{hours}", hours),
    });
    const m = { list: { peak: "deepseek" }, peakHours: { hours: [[1, 4], [6, 10]] } };
    assert.equal(window.peakHoursText(m), expected + ", except on Chinese public holidays");
  });
}
