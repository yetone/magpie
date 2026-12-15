const assert = require("node:assert/strict");
const { EventEmitter } = require("node:events");
const { test } = require("node:test");
const { recordNavigationErrors } = require("./reader.cjs");

for (const engine of ["webkit", "chromium"]) {
  test(`${engine}: WebKit cut-off API pageerrors are filtered only in WebKit`, () => {
    const page = new EventEmitter();
    const errors = [];
    recordNavigationErrors(page, engine, errors);

    page.emit("pageerror", { message: "Fetch API cannot load http://magpie.test/api/settings due to access control checks" });
    page.emit("pageerror", { message: "Fetch API cannot load http://magpie.test/api/settings: failed" });
    const external = "Fetch API cannot load https://other.test/api/settings due to access control checks.";
    page.emit("pageerror", { message: external });
    page.emit("pageerror", { message: "/magpie.test/api/groups/saved?period=30d due to access control checks." });

    const cutOff = "Fetch API cannot load http://magpie.test/api/settings due to access control checks";
    const failed = "Fetch API cannot load http://magpie.test/api/settings: failed";
    const saved = "/magpie.test/api/groups/saved?period=30d due to access control checks.";
    assert.deepEqual(errors, engine === "webkit" ? [failed, external] : [cutOff, failed, external, saved]);
  });

  // Playwright's WebKit can carry the text past the message's start, or in
  // the stack alone (#8866)
  test(`${engine}: the text is found anywhere in the message or the stack`, () => {
    const page = new EventEmitter();
    const errors = [];
    recordNavigationErrors(page, engine, errors);
    page.emit("pageerror", { message: "TypeError: Fetch API cannot load http://magpie.test/api/groups/savings due to access control checks." });
    page.emit("pageerror", { message: "TypeError: Load failed", stack: "Fetch API cannot load http://magpie.test/api/groups/savings due to access control checks." });
    assert.equal(errors.length, engine === "webkit" ? 0 : 2);
  });
}
